package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOnlyAdministratorsReadTheLog(t *testing.T) {
	p, _ := employed(t)
	for _, path := range []string{"/log-entries", "/log-entries/1"} {
		wantProblem(t, p.send(http.MethodGet, path, ""), 403, codeNotAllowed)
	}
	clear(p.cookies)
	for _, path := range []string{"/log-entries", "/log-entries/1"} {
		wantProblem(t, p.send(http.MethodGet, path, ""), 401, codeSessionMissing)
	}
}

// Every action and every field that the store writes has to be in the API, or the client cannot show it.
func TestTheAPIKnowsEveryActionAndField(t *testing.T) {
	files, err := filepath.Glob("../store/*.go")
	if err != nil {
		t.Fatal(err)
	}
	contract, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	found, fields := 0, 0
	action := regexp.MustCompile(`"((?:person|portal_role|application|role|request|access)\.[a-z_]+)"`)
	field := regexp.MustCompile(`"([a-z_]+)":`)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		content, err := os.ReadFile(file) //nolint:gosec // Our own source.
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range action.FindAllStringSubmatch(string(content), -1) {
			found++
			if !strings.Contains(string(contract), "- "+match[1]+"\n") {
				t.Errorf("%s: the API does not know %q", filepath.Base(file), match[1])
			}
		}
		for _, match := range field.FindAllStringSubmatch(string(content), -1) {
			fields++
			if _, known := logFields[match[1]]; !known {
				t.Errorf("%s: the API does not know the field %q", filepath.Base(file), match[1])
			}
		}
	}
	if found < 20 || fields < 20 {
		t.Errorf("found only %d actions and %d fields", found, fields)
	}
}

func TestADayBeginsWhereTheOrganizationIs(t *testing.T) {
	tests := []struct {
		zone, day string
		later     int
		want      string
	}{
		{"Europe/Budapest", "2027-03-28", 0, "2027-03-28T00:00:00+01:00"},
		// This day has 23 hours.
		{"Europe/Budapest", "2027-03-28", 1, "2027-03-29T00:00:00+02:00"},
		{"Europe/Budapest", "2027-12-31", 1, "2028-01-01T00:00:00+01:00"},
		// This day has no midnight.
		{"America/Santiago", "2026-09-06", 0, "2026-09-06T01:00:00-03:00"},
		{"America/Santiago", "2026-09-05", 1, "2026-09-06T01:00:00-03:00"},
		{"America/Santiago", "2026-09-06", 1, "2026-09-07T00:00:00-03:00"},
	}
	for _, test := range tests {
		zone, err := time.LoadLocation(test.zone)
		if err != nil {
			t.Fatal(err)
		}
		got, err := NewLog(nil, zone).dayStart(test.day, test.later)
		if err != nil || got.Format(time.RFC3339) != test.want {
			t.Errorf("%s, %s and %d: %v, %v, want %s", test.zone, test.day, test.later, got, err, test.want)
		}
	}
}

func TestReadTheLog(t *testing.T) {
	p, roles := employed(t)
	request := answered[AccessRequest](p, http.MethodPost, "/access-requests", wish(roles[0], "A secret reason", "2027-01-31"), 201)
	p.execute("insert into portal_role (person_id, role) select id, 'administrator' from person where username = 'jane'")
	list := func(query string) []LogEntry {
		t.Helper()
		return answered[LogPage](p, http.MethodGet, "/log-entries"+query, "", 200).Entries
	}
	all := list("")
	if len(all) < 3 || all[0].Action != "request.added" || all[0].Actor.Username != "jane" || all[0].Person.Username != "jane" ||
		all[0].Application.Name["en"] != "Wiki" || all[0].Role.ID != request.Role.ID {
		t.Fatalf("entries = %+v", all)
	}
	for query, want := range map[string]int{
		"?search=jane+WIKI&kind=request": 1, "?search=wiki&kind=person": 0, "?search=nobody": 0, "?kind=request": 1,
		// In every language, without accents, and no sign has a meaning of its own.
		"?search=tudastar+OLVASO&kind=request": 1, "?search=%25": 0, "?search=j_ne": 0,
		// Now it is 2027-01-04, and the zone is two hours ahead.
		"?since=2027-01-04&until=2027-01-04&kind=request": 1, "?since=2027-01-05": 0, "?until=2027-01-03": 0,
	} {
		if got := list(query); len(got) != want {
			t.Errorf("%s: %d entries, want %d", query, len(got), want)
		}
	}
	// Page by page it is the same.
	var paged []LogEntry
	for cursor := ""; ; {
		page := answered[LogPage](p, http.MethodGet, "/log-entries?limit=1"+cursor, "", 200)
		paged = append(paged, page.Entries...)
		if page.Next == "" {
			break
		}
		cursor = "&cursor=" + page.Next
	}
	if len(paged) != len(all) || paged[len(paged)-1].ID != all[len(all)-1].ID {
		t.Errorf("%d entries by page, want %d", len(paged), len(all))
	}
	entry := answered[LogEntryDetails](p, http.MethodGet, "/log-entries/"+all[0].ID, "", 200)
	if entry.Position == nil || len(entry.Hash) != 64 || len(entry.Changes) != 1 || entry.Changes[0].Field != "lastDay" || entry.Changes[0].After[0] != "2027-01-31" {
		t.Errorf("entry = %+v", entry)
	}
	at := slices.IndexFunc(all, func(e LogEntry) bool { return e.Action == "role.added" })
	if role := answered[LogEntryDetails](p, http.MethodGet, "/log-entries/"+all[at].ID, "", 200); role.Role == nil || role.Application == nil || len(role.Changes) < 3 {
		t.Errorf("role.added = %+v", role)
	}
	// People appear by their name.
	p.execute(`insert into audit_event (at, action, object_type, object_id, before, after)
		select now(), 'person.manager_changed', 'person', id, jsonb_build_object('manager_id', null), jsonb_build_object('manager_id', manager_id) from person where username = 'jane'`)
	changed := answered[LogEntryDetails](p, http.MethodGet, "/log-entries/"+list("?kind=person")[0].ID, "", 200)
	if changed.Actor != nil || len(changed.Changes) != 1 || changed.Changes[0].Before == nil || len(changed.Changes[0].Before) != 0 || changed.Changes[0].After[0] != "Max Boss" {
		t.Errorf("manager changed = %+v", changed)
	}
	if body := p.send(http.MethodGet, "/log-entries/"+all[0].ID, "").Body.String() + p.send(http.MethodGet, "/log-entries", "").Body.String(); strings.Contains(body, "secret reason") {
		t.Error("the log shows a reason")
	}
	wantProblem(t, p.send(http.MethodGet, "/log-entries/999999", ""), 404, codeNotFound)
	for _, query := range []string{"?since=x", "?until=2027-02-30", "?kind=x", "?cursor=x", "?search=%00"} {
		if response := p.send(http.MethodGet, "/log-entries"+query, ""); response.Code != 422 && response.Code != 400 {
			t.Errorf("%s: %d %s", query, response.Code, response.Body)
		}
	}
}
