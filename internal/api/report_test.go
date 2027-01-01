package api

import (
	"net/http"
	"testing"
	"time"
)

func TestReport(t *testing.T) {
	p := administered(t)
	application := p.add(wiki)
	p.execute(`insert into person (keycloak_user_id, username, display_name) values ('engine-john', 'john', 'John Doe')`)
	p.execute(`insert into access_request (requester_id, subject_id, role_id, reason, valid_until, status, closed_at)
		select p.id, p.id, r.id, 'x', current_date + 30, 'approved', now() from person p, role r where p.username = 'john' and r.key = 'viewer'`)
	p.execute(`insert into request_step (request_id, position, approver_kind) select id, 1, 'application_owner' from access_request`)
	p.execute(`insert into decision (request_id, approver_id, result, decided_at) select q.id, p.id, 'approve', now() from access_request q, person p where p.username <> 'john'`)
	p.execute(`insert into assignment (person_id, role_id, request_id, valid_from, valid_until)
		select subject_id, role_id, id, now() - interval '5 days', valid_until from access_request`)

	now := answered[Report](p, http.MethodGet, "/report", "", 200)
	if now.Day != now.Today || len(now.Applications) != 1 || now.Applications[0].ID != application.ID || len(now.Access) != 1 || len(now.PortalRoles) != 1 || now.CheckedOn != "" {
		t.Fatalf("report = %+v", now)
	}
	one := now.Access[0]
	if one.State != "active" || one.Person.Username != "john" || one.Role.ID != application.Roles[0].ID || len(one.Approvals) != 1 || one.Confirmed != nil || one.EndedOn != "" {
		t.Errorf("access = %+v", one)
	}
	today, err := time.Parse(time.DateOnly, now.Today)
	if err != nil {
		t.Fatal(err)
	}
	earlier := answered[Report](p, http.MethodGet, "/report?day="+today.AddDate(0, 0, -20).Format(time.DateOnly), "", 200)
	if earlier.Access == nil || len(earlier.Access) != 0 || earlier.Applications == nil || earlier.PortalRoles == nil {
		t.Errorf("earlier = %+v", earlier)
	}
	// The zone of the organization is two hours ahead.
	p.execute("update assignment set valid_from = '2027-01-01 23:00Z', ended_at = '2027-01-02 22:30Z', end_reason = 'revoked'")
	for day, want := range map[string]string{"2027-01-01": "", "2027-01-02": "2027-01-02 ", "2027-01-03": "2027-01-02 2027-01-03", "2027-01-04": ""} {
		got := ""
		for _, one := range answered[Report](p, http.MethodGet, "/report?day="+day, "", 200).Access {
			got = one.Since + " " + one.EndedOn
		}
		if got != want {
			t.Errorf("%s: %q, want %q", day, got, want)
		}
	}
	p.execute("alter table portal_role disable trigger user; update portal_role set created_at = '2027-01-01 12:00Z', ended_at = '2027-01-02 22:30Z'")
	p.execute("insert into portal_role (person_id, role, created_at) select id, 'administrator', '2027-01-02 23:00Z' from person where username <> 'john'")
	if roles := answered[Report](p, http.MethodGet, "/report?day=2027-01-03", "", 200).PortalRoles; len(roles) != 2 || roles[0].EndedOn != "2027-01-03" || roles[1].EndedOn != "" {
		t.Errorf("roles = %+v", roles)
	}
	// Nobody knows tomorrow.
	for _, day := range []string{today.AddDate(0, 0, 1).Format(time.DateOnly), "2026-02-30", "x"} {
		wantProblem(t, p.send(http.MethodGet, "/report?day="+day, ""), 422, codeInvalid)
	}

	p.execute("update portal_role set ended_at = now() where ended_at is null")
	wantProblem(t, p.send(http.MethodGet, "/report", ""), 403, codeNotAllowed)
}
