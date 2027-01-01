package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func exclusion(role, other, reason string) string {
	body, err := json.Marshal(map[string]string{"roleId": role, "otherRoleId": other, "reason": reason})
	if err != nil {
		panic(err)
	}
	return string(body)
}

func TestRolesThatExcludeEachOther(t *testing.T) {
	p := administered(t)
	wikiApplication := p.add(wiki)
	blog := p.add(strings.Replace(wiki, `"wiki"`, `"blog"`, 1))
	viewer, editor, foreign := wikiApplication.Roles[0].ID, wikiApplication.Roles[1].ID, blog.Roles[0].ID
	path := "/applications/" + wikiApplication.ID + "/exclusions"
	for body, field := range map[string]string{
		exclusion(foreign, viewer, "x"):                                "body.roleId",
		exclusion(viewer, viewer, "x"):                                 "body.otherRoleId",
		exclusion(viewer, "0194d3a0-0000-7000-8000-000000000000", "x"): "body.otherRoleId",
		exclusion(viewer, foreign, " \n"):                              "body.reason",
		exclusion(viewer, foreign, "a\u0007"):                          "body.reason",
		exclusion(viewer, foreign, strings.Repeat("x", 1001)):          "body.reason",
	} {
		if response := p.send(http.MethodPost, path, body, "Content-Type", "application/json"); response.Code != 422 || !strings.Contains(response.Body.String(), `"`+field+`"`) {
			t.Errorf("%.80s: %d %s, want %s", body, response.Code, response.Body, field)
		}
	}

	added := answered[ApplicationDetails](p, http.MethodPost, path, exclusion(viewer, foreign, " Nobody checks\nthemselves. "), 201)
	if len(added.Exclusions) != 1 {
		t.Fatalf("exclusions = %+v", added.Exclusions)
	}
	one := added.Exclusions[0]
	if one.Role.ID != viewer || one.Other.ID != foreign || one.Other.Application.ID != blog.ID || one.Reason != "Nobody checks\nthemselves." || one.HolderCount != 0 {
		t.Errorf("exclusion = %+v", one)
	}
	// It is the same pair from the other side.
	wantProblem(t, p.send(http.MethodPost, "/applications/"+blog.ID+"/exclusions", exclusion(foreign, viewer, "x"), "Content-Type", "application/json"), 409, codeExclusionExists)
	seen := answered[ApplicationDetails](p, http.MethodGet, "/applications/"+blog.ID, "", 200)
	if len(seen.Exclusions) != 1 || seen.Exclusions[0].Role.ID != foreign || seen.Exclusions[0].Other.ID != viewer {
		t.Errorf("from the other side: %+v", seen.Exclusions)
	}

	// Jane has the role of the blog, so she cannot ask for the one of the wiki, and reads why.
	p.execute(`insert into access_request (requester_id, subject_id, role_id, reason, valid_until, status, closed_at)
		select p.id, p.id, r.id, 'x', '2027-02-01', 'approved', now() from person p, role r where p.username = 'jane' and r.id = '` + foreign + `'`)
	p.execute(`insert into assignment (person_id, role_id, request_id, valid_from, valid_until) select subject_id, role_id, id, now(), valid_until from access_request`)
	p.execute("update role set requestable = true")
	wantProblem(t, p.send(http.MethodPost, "/access-requests", wish(viewer, "Work", "2027-01-31"), "Content-Type", "application/json"), 409, codeExcluded)
	for _, application := range answered[Catalog](p, http.MethodGet, "/requestable-roles", "", 200).Applications {
		for _, role := range application.Roles {
			if want := role.ID == viewer; len(role.ExcludedBy) > 0 != want {
				t.Errorf("%s is excluded by %+v", role.ID, role.ExcludedBy)
			} else if want && (role.ExcludedBy[0].Role.ID != foreign || role.ExcludedBy[0].Role.Application.ID != blog.ID || role.ExcludedBy[0].Reason != one.Reason) {
				t.Errorf("excluded by %+v", role.ExcludedBy)
			}
		}
	}

	// The log names the other role by its key.
	entries := answered[LogPage](p, http.MethodGet, "/log-entries?search=viewer&kind=role", "", 200).Entries
	found := false
	for _, entry := range entries {
		if entry.Action == "role.exclusion_added" {
			details := answered[LogEntryDetails](p, http.MethodGet, "/log-entries/"+entry.ID, "", 200)
			found = len(details.Changes) == 1 && details.Changes[0].Field == "otherRole" && details.Changes[0].After[0] == "blog / "+blog.Roles[0].Key
		}
	}
	if !found {
		t.Errorf("log = %+v", entries)
	}

	// Another application does not have this exclusion. It can be ended from either side, and once.
	third := p.add(strings.Replace(wiki, `"wiki"`, `"shop"`, 1))
	wantProblem(t, p.send(http.MethodDelete, "/applications/"+third.ID+"/exclusions/"+one.ID, ""), 404, codeNotFound)
	if left := answered[ApplicationDetails](p, http.MethodDelete, "/applications/"+blog.ID+"/exclusions/"+one.ID, "", 200); len(left.Exclusions) != 0 {
		t.Errorf("left: %+v", left.Exclusions)
	}
	wantProblem(t, p.send(http.MethodDelete, path+"/"+one.ID, ""), 404, codeNotFound)
	// The same pair can come back, and both roles can belong to one application.
	answered[ApplicationDetails](p, http.MethodPost, path, exclusion(viewer, foreign, "again"), 201)
	if both := answered[ApplicationDetails](p, http.MethodPost, path, exclusion(editor, viewer, "inside"), 201); len(both.Exclusions) != 2 {
		t.Errorf("exclusions = %+v", both.Exclusions)
	}
}
