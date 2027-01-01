package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/access"

	"github.com/aafeher/gopura/internal/store"
)

// wish is a request. began is 2027-01-04.
func wish(role, reason, lastDay string) string {
	body, err := json.Marshal(map[string]string{"roleId": role, "reason": reason, "lastDay": lastDay})
	if err != nil {
		panic(err)
	}
	return string(body)
}

// answered reads a body that has to come with this status.
func answered[T any](p *portal, method, path, body string, status int) (result T) {
	p.Helper()
	response := p.send(method, path, body, "Content-Type", "application/json")
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != status {
		p.Fatalf("%s %s: %d %s, want %d", method, path, response.Code, response.Body, status)
	}
	return result
}

// employed is a portal with the wiki, in which Jane is signed in, no administrator, and has a manager.
func employed(t *testing.T) (p *portal, roles []string) {
	t.Helper()
	p = administered(t)
	for _, role := range p.add(wiki).Roles {
		roles = append(roles, role.ID)
	}
	p.execute(`with boss as (insert into person (username, display_name, status, keycloak_user_id) values ('max', 'Max Boss', 'active', 'engine-max') returning id)
		update person set manager_id = boss.id from boss where username = 'jane'`)
	p.execute("delete from portal_role")
	return p, roles
}

func TestNobodyAsksWithoutASession(t *testing.T) {
	p, roles := employed(t)
	clear(p.cookies)
	const nothing = "/access-requests/0194d3a0-0000-7000-8000-000000000000/cancellation"
	for _, call := range [][3]string{
		{http.MethodGet, "/requestable-roles", ""},
		{http.MethodGet, "/access-requests", ""},
		{http.MethodPost, "/access-requests", wish(roles[0], "Work", "2027-01-31")},
		{http.MethodPost, nothing, ""},
	} {
		wantProblem(t, p.send(call[0], call[1], call[2], "Content-Type", "application/json"), 401, codeSessionMissing)
	}
}

func TestAskForARole(t *testing.T) {
	p, roles := employed(t)
	p.execute("update role set max_days = 30 where key = 'viewer'")
	p.execute("update role set requestable = false where key = 'editor'")

	catalog := answered[Catalog](p, http.MethodGet, "/requestable-roles", "", 200)
	if catalog.Today != "2027-01-04" || len(catalog.Applications) != 1 || len(catalog.Applications[0].Roles) != 1 {
		t.Fatalf("catalog = %+v", catalog)
	}
	if role := catalog.Applications[0].Roles[0]; role.ID != roles[0] || role.LatestDay != "2027-02-03" || role.PendingID != "" || role.Name["hu"] != "Olvasó" {
		t.Errorf("role = %+v", role)
	}

	made := answered[AccessRequest](p, http.MethodPost, "/access-requests", wish(roles[0], "  The report\nfor\tMarch ", "2027-02-03"), 201)
	if made.Status != "pending" || made.Reason != "The report\nfor\tMarch" || made.LastDay != "2027-02-03" || made.Role.ID != roles[0] ||
		made.Application.Name["en"] != "Wiki" || made.WaitsFor == nil || made.WaitsFor.DisplayName != "Max Boss" || made.ClosedAt != nil {
		t.Errorf("made = %+v", made)
	}
	if again := answered[Catalog](p, http.MethodGet, "/requestable-roles", "", 200); again.Applications[0].Roles[0].PendingID != made.ID {
		t.Errorf("catalog = %+v", again)
	}
	wantProblem(t, p.send(http.MethodPost, "/access-requests", wish(roles[0], "Again", "2027-01-04"), "Content-Type", "application/json"), 409, codeAlreadyRequested)
	if page := answered[AccessRequestPage](p, http.MethodGet, "/access-requests", "", 200); len(page.Requests) != 1 || page.Requests[0].ID != made.ID || page.Next != "" {
		t.Errorf("page = %+v", page)
	}

	back := answered[AccessRequest](p, http.MethodPost, "/access-requests/"+made.ID+"/cancellation", "", 200)
	if back.Status != "cancelled" || back.ClosedAt == nil || back.WaitsFor != nil {
		t.Errorf("back = %+v", back)
	}
	answered[AccessRequest](p, http.MethodPost, "/access-requests", wish(roles[0], "Again", "2027-01-04"), 201)
	page := answered[AccessRequestPage](p, http.MethodGet, "/access-requests?limit=1", "", 200)
	if len(page.Requests) != 1 || page.Next != page.Requests[0].ID {
		t.Fatalf("page = %+v", page)
	}
	if rest := answered[AccessRequestPage](p, http.MethodGet, "/access-requests?limit=1&cursor="+page.Next, "", 200); len(rest.Requests) != 1 || rest.Requests[0].ID != made.ID || rest.Next != "" {
		t.Errorf("rest = %+v", rest)
	}
}

func TestRequestsThatCannotBe(t *testing.T) {
	p, roles := employed(t)
	p.execute("update role set requestable = false where key = 'editor'")
	send := func(body string) *problemOf {
		response := p.send(http.MethodPost, "/access-requests", body, "Content-Type", "application/json")
		var problem Problem
		if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
			t.Fatal(err)
		}
		places := make([]string, len(problem.Errors))
		for i, wrong := range problem.Errors {
			places[i] = wrong.Location
		}
		return &problemOf{response.Code, problem.Code, strings.Join(places, " ")}
	}
	for name, test := range map[string]struct {
		body string
		want problemOf
	}{
		"no reason":                       {wish(roles[0], " \n ", "2027-01-31"), problemOf{422, codeInvalid, "body.reason"}},
		"a sign that nobody types":        {wish(roles[0], "a\x07b", "2027-01-31"), problemOf{422, codeInvalid, "body.reason"}},
		"a reason without an end":         {wish(roles[0], strings.Repeat("ű", 1001), "2027-01-31"), problemOf{422, codeInvalid, "body.reason"}},
		"no day":                          {wish(roles[0], "Work", "2027-02-30"), problemOf{422, codeInvalid, "body.lastDay"}},
		"yesterday":                       {wish(roles[0], "Work", "2027-01-03"), problemOf{422, codeInvalid, "body.lastDay"}},
		"in fifty years":                  {wish(roles[0], "Work", "2077-01-04"), problemOf{422, codeInvalid, "body.lastDay"}},
		"a role that cannot be requested": {wish(roles[1], "Work", "2027-01-31"), problemOf{409, codeNotRequestable, ""}},
		"a role that does not exist":      {wish("0194d3a0-0000-7000-8000-000000000000", "Work", "2027-01-31"), problemOf{404, codeNotFound, ""}},
	} {
		if got := send(test.body); *got != test.want {
			t.Errorf("%s: %+v, want %+v", name, *got, test.want)
		}
	}
	// Everybody asks only for themselves: another person in the request is refused, not overlooked.
	other := strings.Replace(wish(roles[0], "Work", "2027-01-31"), "{", `{"subjectId":"0194d3a0-0000-7000-8000-000000000000",`, 1)
	if got := send(other); got.status != 422 {
		t.Errorf("for somebody else: %+v", *got)
	}
	p.execute("update person set manager_id = null")
	if got := send(wish(roles[0], "Work", "2027-01-31")); *got != (problemOf{409, codeNobodyDecides, ""}) {
		t.Errorf("nobody decides: %+v", *got)
	}
}

type problemOf struct {
	status int
	code   Code
	places string
}

func TestARequestOfSomebodyElseIsNotThere(t *testing.T) {
	p, roles := employed(t)
	made := answered[AccessRequest](p, http.MethodPost, "/access-requests", wish(roles[0], "Work", "2027-01-31"), 201)
	path := fmt.Sprintf("/access-requests/%s/cancellation", made.ID)
	p.execute("update access_request set requester_id = p.id, subject_id = p.id from person p where p.username = 'max'")
	wantProblem(t, p.send(http.MethodPost, path, ""), 404, codeNotFound)
	if page := answered[AccessRequestPage](p, http.MethodGet, "/access-requests", "", 200); len(page.Requests) != 0 {
		t.Errorf("page = %+v", page)
	}
	p.execute("update access_request set requester_id = p.id, subject_id = p.id from person p where p.username = 'jane'")
	p.execute("update access_request set status = 'rejected', closed_at = now()")
	wantProblem(t, p.send(http.MethodPost, path, ""), 409, codeRequestClosed)
}

const nobodysRequest = "/access-requests/0194d3a0-0000-7000-8000-000000000000/decision"

func TestNobodyDecidesWithoutASession(t *testing.T) {
	p := newPortal(t)
	for _, call := range [][3]string{{http.MethodGet, "/approvals", ""}, {http.MethodGet, "/assignments", ""}, {http.MethodPost, nobodysRequest, `{"step":1,"result":"approve"}`}} {
		wantProblem(t, p.send(call[0], call[1], call[2], "Content-Type", "application/json"), 401, codeSessionMissing)
	}
}

func TestACriticalRoleNeedsAFreshSignIn(t *testing.T) {
	p, roles := employed(t)
	made := answered[AccessRequest](p, http.MethodPost, "/access-requests", wish(roles[0], "Work", "2027-01-31"), 201)
	path := "/access-requests/" + made.ID + "/decision"
	p.execute("update person set manager_id = null")
	p.execute("update person set manager_id = jane.id from person jane where person.username = 'max' and jane.username = 'jane'")
	p.execute("update access_request set requester_id = p.id, subject_id = p.id from person p where p.username = 'max'")
	needed := func() bool {
		t.Helper()
		waiting := answered[ApprovalList](p, http.MethodGet, "/approvals", "", 200).Approvals
		if len(waiting) != 1 {
			t.Fatalf("approvals = %+v", waiting)
		}
		return waiting[0].SignInAgain
	}
	p.now = began.Add(access.FreshFor + time.Second)
	if needed() {
		t.Error("a usual role needs a fresh sign-in")
	}
	p.execute("update role set critical = true")
	if !needed() {
		t.Error("nobody says that a fresh sign-in is needed")
	}
	wantProblem(t, p.send(http.MethodPost, path, `{"step":1,"result":"approve"}`, "Content-Type", "application/json"), 403, codeNotFresh)
	p.now = began.Add(access.FreshFor)
	if needed() {
		t.Error("a fresh sign-in is not enough")
	}
	if response := p.send(http.MethodPost, path, `{"step":1,"result":"approve"}`, "Content-Type", "application/json"); response.Code != 204 {
		t.Errorf("approve: %d %s", response.Code, response.Body)
	}
}

func TestDecide(t *testing.T) {
	p, roles := employed(t)
	made := answered[AccessRequest](p, http.MethodPost, "/access-requests", wish(roles[0], "Work", "2027-01-31"), 201)
	path := "/access-requests/" + made.ID + "/decision"
	decide := func(body string) int {
		return p.send(http.MethodPost, path, body, "Content-Type", "application/json").Code
	}
	approvals := func() ApprovalList { return answered[ApprovalList](p, http.MethodGet, "/approvals", "", 200) }
	wantProblem(t, p.send(http.MethodPost, path, `{"step":1,"result":"approve"}`, "Content-Type", "application/json"), 403, codeSelfApproval)
	if own := approvals(); len(own.Approvals) != 0 {
		t.Errorf("the own request is offered: %+v", own)
	}

	// From now on Jane is the manager, and it is the request of Max.
	p.execute("update person set manager_id = null")
	p.execute("update person set manager_id = jane.id from person jane where person.username = 'max' and jane.username = 'jane'")
	p.execute("update access_request set requester_id = p.id, subject_id = p.id from person p where p.username = 'max'")
	waiting := approvals()
	if len(waiting.Approvals) != 1 || waiting.Today != "2027-01-04" {
		t.Fatalf("approvals = %+v", waiting)
	}
	if one := waiting.Approvals[0]; one.ID != made.ID || one.Person.DisplayName != "Max Boss" || one.Reason != "Work" || one.LastDay != "2027-01-31" ||
		one.InPlaceOf != nil || one.Role.ID != roles[0] || one.Step != 1 || one.Steps != 1 || len(one.Decisions) != 0 {
		t.Errorf("approval = %+v", one)
	}
	for _, body := range []string{
		`{"step":1,"result":"reject"}`, `{"step":1,"result":"reject","comment":" \n"}`, `{"step":1,"result":"maybe"}`, `{}`, `{"result":"approve"}`, `{"step":0,"result":"approve"}`, `{"step":1,"result":"approve","comment":"a\u0007"}`,
		`{"step":1,"result":"approve","comment":"` + strings.Repeat("x", 1001) + `"}`,
	} {
		if status := decide(body); status != 422 {
			t.Errorf("%.40s: %d", body, status)
		}
	}
	wantProblem(t, p.send(http.MethodPost, nobodysRequest, `{"step":1,"result":"approve"}`, "Content-Type", "application/json"), 404, codeNotFound)
	p.execute("update application set status = 'retired'")
	if again := approvals(); waiting.Approvals[0].Retired || len(again.Approvals) != 1 || !again.Approvals[0].Retired {
		t.Errorf("a retired application: %+v", again)
	}
	wantProblem(t, p.send(http.MethodPost, path, `{"step":1,"result":"approve"}`, "Content-Type", "application/json"), 409, codeNotRequestable)
	p.execute("update application set status = 'active'")
	p.execute("update person set manager_id = null")
	wantProblem(t, p.send(http.MethodPost, path, `{"step":1,"result":"approve"}`, "Content-Type", "application/json"), 404, codeNotFound)
	p.execute("update person set manager_id = jane.id from person jane where person.username = 'max' and jane.username = 'jane'")
	p.execute("update access_request set valid_until = '2027-01-03'")
	wantProblem(t, p.send(http.MethodPost, path, `{"step":1,"result":"approve"}`, "Content-Type", "application/json"), 409, codeOver)
	p.execute("update access_request set valid_until = '2027-01-04'")
	wantProblem(t, p.send(http.MethodPost, path, `{"step":2,"result":"approve"}`, "Content-Type", "application/json"), 409, codeStepDecided)
	if status := decide(`{"step":1,"result":"approve","comment":" Fine "}`); status != 204 {
		t.Fatalf("approve: %d", status)
	}
	wantProblem(t, p.send(http.MethodPost, path, `{"step":1,"result":"approve"}`, "Content-Type", "application/json"), 409, codeRequestClosed)
	if rest := approvals(); len(rest.Approvals) != 0 {
		t.Errorf("approvals = %+v", rest)
	}
	if mine := answered[AssignmentList](p, http.MethodGet, "/assignments", "", 200); len(mine.Assignments) != 0 {
		t.Errorf("the approver has it: %+v", mine)
	}

	p.execute(`with asked as (
		insert into access_request (requester_id, subject_id, role_id, reason, valid_until, status, closed_at)
		select jane.id, jane.id, role_id, 'Work', '2027-01-04', 'approved', now() from access_request, person jane where jane.username = 'jane' limit 1
		returning id, subject_id, role_id, valid_until
	) insert into assignment (person_id, role_id, request_id, valid_from, valid_until) select subject_id, role_id, id, now(), valid_until from asked`)
	mine := answered[AssignmentList](p, http.MethodGet, "/assignments", "", 200)
	if len(mine.Assignments) != 1 || mine.Today != "2027-01-04" || mine.Assignments[0].Status != "settingUp" || mine.Assignments[0].LastDay != "2027-01-04" || mine.Assignments[0].URL != "https://wiki.test/" || !mine.Assignments[0].Extendable {
		t.Errorf("assignments = %+v", mine)
	}
	p.execute("insert into work_item (assignment_id, kind, status, done_at, created_at) select id, 'keycloak_add', 'done', now(), now() from assignment on conflict (assignment_id, kind) do update set status = 'done', done_at = now()")
	for status, want := range map[string]string{"retired": "retired", "active": "active"} {
		p.execute("update application set status = '" + status + "'")
		if mine := answered[AssignmentList](p, http.MethodGet, "/assignments", "", 200); mine.Assignments[0].Status != want || mine.Assignments[0].Extendable != (status == "active") {
			t.Errorf("%s application: %+v", status, mine)
		}
	}
	p.execute("update application set status = 'active'")
	if catalog := answered[Catalog](p, http.MethodGet, "/requestable-roles", "", 200); catalog.Applications[0].Roles[0].HeldUntil != "2027-01-04" || catalog.Applications[0].Roles[0].FirstDay != "2027-01-05" {
		t.Errorf("catalog = %+v", catalog)
	}
	wantProblem(t, p.send(http.MethodPost, "/access-requests", wish(roles[0], "Again", "2027-01-04"), "Content-Type", "application/json"), 409, codeAlreadyHeld)
}

func TestTheRequesterReadsTheDecision(t *testing.T) {
	p, roles := employed(t)
	made := answered[AccessRequest](p, http.MethodPost, "/access-requests", wish(roles[0], "Work", "2027-01-31"), 201)
	p.execute(`insert into decision (request_id, approver_id, result, comment, decided_at) select '` + made.ID + `', id, 'reject', 'Not now', now() from person where username = 'max'`)
	p.execute("update access_request set status = 'rejected', closed_at = now()")
	page := answered[AccessRequestPage](p, http.MethodGet, "/access-requests", "", 200)
	if one := page.Requests[0]; one.Status != "rejected" || len(one.Decisions) != 1 || one.Decisions[0].Comment != "Not now" || one.Decisions[0].Result != "reject" || one.Decisions[0].By.DisplayName != "Max Boss" || one.WaitsFor != nil {
		t.Errorf("request = %+v", one)
	}
}

func TestWhereAnAccessStands(t *testing.T) {
	for want, one := range map[string][]store.Assignment{
		"active":    {{Ready: true}, {Ready: true, Retired: true, Manual: true}},
		"settingUp": {{}, {Retired: true, Manual: true}},
		"retired":   {{Retired: true}, {Ready: true, Retired: true}},
	} {
		for _, assignment := range one {
			if got := assignmentStatus(assignment); got != want {
				t.Errorf("%+v is %s, want %s", assignment, got, want)
			}
		}
	}
}
