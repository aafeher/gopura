package api

import (
	"net/http"
	"strings"
	"testing"
)

const archive = `{"key":"archive","connection":"manual","name":{"hu":"Irattár"},"url":"https://archive.test/",` +
	`"redirectUris":[],"roles":[{"key":"reader","name":{"hu":"Olvasó"},` + decided + `}]}`

func TestTasks(t *testing.T) {
	p := administered(t)
	json := []string{"Content-Type", "application/json"}
	wantProblem(t, p.send(http.MethodPost, "/applications", strings.Replace(archive, `[],"roles"`, `["https://archive.test/in"],"roles"`, 1), json...), 422, codeInvalid)
	wantProblem(t, p.send(http.MethodPost, "/applications", strings.Replace(wiki, `["https://wiki.test/callback"]`, `[]`, 1), json...), 422, codeInvalid)
	wantProblem(t, p.send(http.MethodPost, "/applications", strings.Replace(archive, `"manual"`, `"saml"`, 1), json...), 422, codeInvalid)
	application := p.add(archive)
	if application.Connection != "manual" || !application.Ready {
		t.Errorf("application = %+v", application)
	}
	wantProblem(t, p.send(http.MethodPost, "/applications/"+application.ID+"/client-secret", ""), 404, codeNotFound)
	if found := answered[TaskList](p, http.MethodGet, "/tasks", "", 200); found.Tasks == nil || len(found.Tasks) != 0 {
		t.Errorf("tasks = %+v", found)
	}

	p.execute(`insert into person (keycloak_user_id, username, display_name) values ('engine-john', 'john', 'John Doe')`)
	p.execute(`insert into access_request (requester_id, subject_id, role_id, reason, valid_until, status, closed_at)
		select p.id, p.id, r.id, 'x', current_date + 30, 'approved', now() from person p, role r where p.username = 'john'`)
	p.execute(`insert into assignment (person_id, role_id, request_id, valid_from, valid_until) select subject_id, role_id, id, now(), valid_until from access_request`)
	p.execute(`insert into work_item (assignment_id, kind, created_at) select id, 'manual_add', now() from assignment`)
	found := answered[TaskList](p, http.MethodGet, "/tasks", "", 200).Tasks
	if len(found) != 1 || found[0].Kind != "give" || found[0].Person.Username != "john" || found[0].Application.ID != application.ID ||
		found[0].Role.ID != application.Roles[0].ID || found[0].URL != "https://archive.test/" {
		t.Fatalf("tasks = %+v", found)
	}
	path := "/tasks/" + found[0].ID + "/completion"
	wantProblem(t, p.send(http.MethodPost, "/tasks/"+application.ID+"/completion", ""), 404, codeNotFound)

	// Whoever is no administrator and not the owner sees nothing, and can do nothing.
	p.execute("update portal_role set ended_at = now() where ended_at is null")
	if found := answered[TaskList](p, http.MethodGet, "/tasks", "", 200); len(found.Tasks) != 0 {
		t.Errorf("tasks = %+v", found)
	}
	wantProblem(t, p.send(http.MethodPost, path, ""), 404, codeNotFound)
	p.execute("insert into portal_role (person_id, role) select id, 'administrator' from person where username <> 'john'")

	for range 2 {
		if response := p.send(http.MethodPost, path, ""); response.Code != 204 {
			t.Errorf("done: %d %s", response.Code, response.Body)
		}
	}
	entries := answered[LogPage](p, http.MethodGet, "/log-entries?kind=access", "", 200).Entries
	if len(entries) != 1 || entries[0].Action != "access.given" || entries[0].Person == nil || entries[0].Application == nil {
		t.Errorf("entries = %+v", entries)
	}
	// Somebody else has to say that their own access is gone.
	p.execute(`insert into access_request (requester_id, subject_id, role_id, reason, valid_until, status, closed_at)
		select p.id, p.id, r.id, 'x', current_date + 30, 'approved', now() from person p, role r where p.username <> 'john'`)
	p.execute(`insert into assignment (person_id, role_id, request_id, valid_from, valid_until, ended_at, end_reason)
		select q.subject_id, q.role_id, q.id, now(), q.valid_until, now(), 'expired' from access_request q join person p on p.id = q.subject_id where p.username <> 'john'`)
	p.execute(`insert into work_item (id, assignment_id, kind, created_at)
		select '00000000-0000-4000-8000-000000000001', g.id, 'manual_remove', now() from assignment g where g.ended_at is not null`)
	wantProblem(t, p.send(http.MethodPost, "/tasks/00000000-0000-4000-8000-000000000001/completion", ""), 403, codeSelfApproval)
	if found := answered[TaskList](p, http.MethodGet, "/tasks", "", 200); len(found.Tasks) != 0 {
		t.Errorf("tasks = %+v", found)
	}
	p.execute("update work_item set status = 'replaced', done_by_id = null where kind = 'manual_add'")
	wantProblem(t, p.send(http.MethodPost, path, ""), 409, codeTaskClosed)
}
