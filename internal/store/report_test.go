package store

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/access"
)

func reportOf(t *testing.T, s *Store, number int) Report {
	t.Helper()
	report, err := s.Report(t.Context(), day(number), day(number+1))
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// shown is a report in one line.
func shown(report Report) string {
	lines := make([]string, len(report.Access))
	for i, one := range report.Access {
		lines[i] = fmt.Sprintf("%s %s %s %s", one.Person.Username, one.State, one.RoleName["en"], one.EndReason)
		for _, approval := range one.Approvals {
			lines[i] += " by " + approval.By.Username
		}
		if one.Confirmed != nil {
			lines[i] += " confirmed by " + one.Confirmed.By.Username
		}
	}
	return strings.Join(lines, ";")
}

func wantReport(t *testing.T, s *Store, number int, want string) {
	t.Helper()
	if got := shown(reportOf(t, s, number)); got != want {
		t.Errorf("day %d: %q, want %q", number, got, want)
	}
}

func TestTheReportKnowsEveryDay(t *testing.T) {
	db, s, _, john, _ := held(t)
	// Of the engine, so that it can be passed on the same day.
	change(t, db, "update work_item set status = 'done', done_at = $1", begin.Add(time.Minute))
	wantReport(t, s, -1, "")
	wantReport(t, s, 0, "john active Reader  by jane")
	if err := s.Expire(t.Context(), day(31), begin.AddDate(0, 0, 31)); err != nil {
		t.Fatal(err)
	}
	change(t, db, "update work_item set status = 'done', done_at = $1 where status = 'open'", begin.AddDate(0, 0, 33))
	// What comes later is unknown on an earlier day.
	wantReport(t, s, 30, "john active Reader  by jane")
	wantReport(t, s, 31, "john active Reader expired by jane")
	// It has ended, but it is still there.
	wantReport(t, s, 32, "john left Reader expired by jane")
	wantReport(t, s, 33, "john left Reader expired by jane")
	wantReport(t, s, 34, "")

	report := reportOf(t, s, 31)
	one := report.Access[0]
	if one.Person.ID != john || one.EndedAt == nil || !one.Since.Equal(begin) || !one.LastDay.Equal(day(30)) || !one.Approvals[0].At.Equal(begin) ||
		one.ApplicationID != report.Applications[0].ID {
		t.Errorf("access = %+v", one)
	}
}

func TestTheReportSaysWhatWaits(t *testing.T) {
	db, s, _, _, _ := held(t)
	wantReport(t, s, 0, "john waits Reader  by jane")
	change(t, db, "update work_item set status = 'done', done_at = $1", begin.AddDate(0, 0, 2))
	wantReport(t, s, 1, "john waits Reader  by jane")
	wantReport(t, s, 2, "john active Reader  by jane")
}

func TestAnExtensionIsOneAccess(t *testing.T) {
	db, s, jane, john, _ := held(t)
	change(t, db, "update work_item set status = 'done', done_at = $1", begin)
	longer := reader(t, s, list(t, db, "select id::text from application"), john)
	longer.LastDay = day(60)
	later := begin.AddDate(0, 0, 5)
	request, err := s.AddAccessRequest(t.Context(), longer, john, day(5), later)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, day(5), later); err != nil {
		t.Fatal(err)
	}
	// The sign-in engine is told only two days later, but it has known the role all along.
	for number, want := range map[int]string{4: "john active Reader  by jane", 5: "john active Reader  by jane", 6: "john active Reader  by jane"} {
		wantReport(t, s, number, want)
	}
	change(t, db, "update work_item set status = 'done', done_at = $1 where status = 'open'", later.AddDate(0, 0, 2))
	wantReport(t, s, 6, "john active Reader  by jane")
	for number, last := range map[int]int{4: 30, 5: 60, 6: 60} {
		report := reportOf(t, s, number)
		if len(report.Access) != 1 || !report.Access[0].Since.Equal(begin) || !report.Access[0].LastDay.Equal(day(last)) || report.Access[0].EndedAt != nil {
			t.Errorf("day %d: %+v", number, report.Access)
		}
	}
}

// A person says when the access is there, and when it is gone.
func TestTheReportKnowsWhatIsDoneByHand(t *testing.T) {
	db, s, jane, _, max, request := asked(t)
	change(t, db, "update application set connection = 'manual', redirect_uris = '{}', keycloak_client_id = null, owner_id = $1", max)
	at := func(number int) time.Time { return begin.AddDate(0, 0, number) }
	approve := func(number int) {
		t.Helper()
		if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, day(number), at(number)); err != nil {
			t.Fatal(err)
		}
	}
	finish := func(number int) {
		t.Helper()
		if err := s.FinishTask(t.Context(), list(t, db, "select id::text from work_item where status = 'open'"), max, day(number), at(number)); err != nil {
			t.Fatal(err)
		}
	}
	// Nobody gives it, and it ends.
	approve(1)
	if err := s.Expire(t.Context(), day(31), at(31)); err != nil {
		t.Fatal(err)
	}
	wantReport(t, s, 30, "john waits Reader  by jane")
	wantReport(t, s, 31, "john waits Reader expired by jane")
	// Nobody knows whether it is there, so somebody has to look.
	wantReport(t, s, 32, "john left Reader expired by jane")

	// A new approval takes the place of that task. Until somebody does the new one, the old access may still be there.
	again := reader(t, s, list(t, db, "select id::text from application"), list(t, db, "select person_id::text from assignment"))
	again.LastDay = day(60)
	var err error
	if request, err = s.AddAccessRequest(t.Context(), again, again.SubjectID, day(35), at(35)); err != nil {
		t.Fatal(err)
	}
	approve(35)
	finish(37)
	wantReport(t, s, 36, "john left Reader expired by jane;john waits Reader  by jane")
	wantReport(t, s, 38, "john active Reader  by jane")

	// Whoever leaves keeps it until somebody has taken it away.
	if err := s.SetActive(t.Context(), again.SubjectID, false, jane, at(40)); err != nil {
		t.Fatal(err)
	}
	finish(42)
	wantReport(t, s, 40, "john active Reader left by jane")
	wantReport(t, s, 41, "john left Reader left by jane")
	wantReport(t, s, 43, "")
}

func TestTheReportSaysWhoConfirmed(t *testing.T) {
	x := reviewed(t)
	change(t, x.db, "update work_item set status = 'done', done_at = $1", begin)
	change(t, x.db, "update assignment set valid_until = $1", day(200))
	review := x.begin(t)
	if err := x.decide(t, review, "john", ReviewKeep, x.ida); err != nil {
		t.Fatal(err)
	}
	report := reportOf(t, x.s, 1)
	confirmed := 0
	for _, one := range report.Access {
		if one.Confirmed != nil {
			confirmed++
			if one.Person.Username != "john" || one.Confirmed.By.ID != x.ida {
				t.Errorf("access = %+v", one)
			}
		}
	}
	if confirmed != 1 || len(report.Access) != 3 {
		t.Errorf("report = %s", shown(report))
	}
	change(t, x.db, "update review_item set decided_at = $1 where decided_at is not null", begin.AddDate(0, 0, 3))
	if got := shown(reportOf(t, x.s, 2)); strings.Contains(got, "confirmed") {
		t.Errorf("before the review: %s", got)
	}
}

func TestTheReportKnowsApplicationsAndAdministrators(t *testing.T) {
	db, s, admin, _, id := added(t)
	change(t, db, "update application set created_at = $1", begin)
	change(t, db, "alter table portal_role disable trigger user")
	change(t, db, "update portal_role set created_at = $1", begin)
	if err := s.SetApplicationActive(t.Context(), id, false, admin, begin.AddDate(0, 0, 2)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetApplicationActive(t.Context(), id, true, admin, begin.AddDate(0, 0, 4)); err != nil {
		t.Fatal(err)
	}
	for number, want := range map[int]string{-1: " 0", 0: "false 1", 1: "false 1", 2: "true 1", 3: "true 1", 4: "false 1"} {
		report := reportOf(t, s, number)
		got := ""
		for _, one := range report.Applications {
			got += fmt.Sprint(one.Retired)
		}
		if got = fmt.Sprintf("%s %d", got, len(report.PortalRoles)); got != want {
			t.Errorf("day %d: %s, want %s", number, got, want)
		}
	}
	change(t, db, "update portal_role set ended_at = $1", begin.AddDate(0, 0, 3))
	for number, want := range map[int]string{2: "true", 3: "false", 4: ""} {
		got := ""
		for _, one := range reportOf(t, s, number).PortalRoles {
			got += fmt.Sprint(one.EndedAt == nil)
		}
		if got != want {
			t.Errorf("day %d: still a role: %q, want %q", number, got, want)
		}
	}
	// Nobody has looked for differences yet.
	if report := reportOf(t, s, 0); report.DriftCheck != nil || report.Differences != 0 {
		t.Errorf("report = %+v", report)
	}
	change(t, db, "insert into drift_check (started_at, finished_at, accounts) values ($1, $1, 2)", begin.AddDate(0, 0, 1))
	change(t, db, "insert into drift (account_id, account_name, application_id, role_key, kind, detected_at) values ('x', 'x', $1, 'x', 'extra', $2)", id, begin.AddDate(0, 0, 1))
	change(t, db, "update drift set resolved_at = $1, resolution = 'gone'", begin.AddDate(0, 0, 2))
	for number, want := range map[int]int{0: 0, 1: 1, 2: 1, 3: 0} {
		report := reportOf(t, s, number)
		if report.Differences != want || (report.DriftCheck == nil) != (number == 0) {
			t.Errorf("day %d: %d differences, looked at %v", number, report.Differences, report.DriftCheck)
		}
	}
}

func TestWhenADayBegins(t *testing.T) {
	zone, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	// This day has no midnight.
	if got := access.DayStart(time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC), zone).Format(time.RFC3339); got != "2026-09-06T01:00:00-03:00" {
		t.Errorf("the day begins at %s", got)
	}
}
