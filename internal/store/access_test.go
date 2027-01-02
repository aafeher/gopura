package store

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/storetest"
)

// today is the day of begin.
var today = access.Today(begin, time.UTC)

// reader is a request of John for the first role of the wiki.
func reader(t *testing.T, s *Store, application, person string) NewAccessRequest {
	t.Helper()
	return NewAccessRequest{
		SubjectID: person, RoleID: applicationOf(t, s, application).Roles[0].ID, Reason: "The quarterly report", LastDay: today.AddDate(0, 0, 30),
	}
}

// change does what the portal itself cannot do.
func change(t *testing.T, db storetest.Database, statement string, args ...any) {
	t.Helper()
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), statement, args...); err != nil {
		t.Fatal(err)
	}
}

func TestRequestsThatAreRefusedLeaveNothing(t *testing.T) {
	db, s, admin, other, id := added(t)
	good := reader(t, s, id, other)
	closed := good
	closed.RoleID = applicationOf(t, s, id).Roles[1].ID
	missing := good
	missing.RoleID = "0194d3a0-0000-7000-8000-000000000000"
	early := good
	early.LastDay = today.AddDate(0, 0, -1)
	late := good
	late.LastDay = today.AddDate(0, 0, access.LongestDays+1)
	own := good
	own.SubjectID = admin
	for name, test := range map[string]struct {
		request NewAccessRequest
		by      string
		want    error
	}{
		"a role that cannot be requested": {closed, other, access.ErrNotRequestable},
		"a role that does not exist":      {missing, other, ErrNoRole},
		"a day in the past":               {early, other, access.ErrOver},
		"a day too late":                  {late, other, access.ErrTooLong},
		// Jane is the only administrator, and has no manager.
		"nobody else decides": {own, admin, access.ErrNobodyDecides},
	} {
		if _, err := s.AddAccessRequest(t.Context(), test.request, test.by, today, begin); !errors.Is(err, test.want) {
			t.Errorf("%s: %v, want %v", name, err, test.want)
		}
	}
	change(t, db, "update application set status = 'retired'")
	if _, err := s.AddAccessRequest(t.Context(), good, other, today, begin); !errors.Is(err, access.ErrNotRequestable) {
		t.Errorf("a retired application: %v", err)
	}
	change(t, db, "update application set status = 'active'")
	change(t, db, "update person set status = 'left', former_status = status where id = $1", other)
	if _, err := s.AddAccessRequest(t.Context(), good, other, today, begin); !errors.Is(err, ErrNoRole) {
		t.Errorf("somebody who has left: %v", err)
	}
	if left := list(t, db, "select id::text from access_request"); left != "" {
		t.Errorf("requests = %s", left)
	}
	if entries := list(t, db, "select action from audit_event where object_type = 'access_request'"); entries != "" {
		t.Errorf("log = %s", entries)
	}
}

func TestARequestAndItsEntryBelongTogether(t *testing.T) {
	db, s, _, other, id := added(t)
	wanted := reader(t, s, id, other)
	change(t, db, "revoke insert on audit_event from gopura_app")
	if _, err := s.AddAccessRequest(t.Context(), wanted, other, today, begin); err == nil {
		t.Error("a request without the log")
	}
	change(t, db, "grant insert on audit_event to gopura_app")
	if left := list(t, db, "select id::text from access_request"); left != "" {
		t.Errorf("requests = %s", left)
	}

	request, err := s.AddAccessRequest(t.Context(), wanted, other, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	if entry := list(t, db, lastEntry); !strings.HasPrefix(entry, "request.added access_request "+request+" "+other+" ") ||
		!strings.Contains(entry, `"valid_until": "2027-02-03"`) || !strings.Contains(entry, wanted.RoleID) || strings.Contains(entry, "quarterly") {
		t.Errorf("log = %s", entry)
	}
	change(t, db, "revoke insert on audit_event from gopura_app")
	if err := s.CancelAccessRequest(t.Context(), request, other, begin); err == nil {
		t.Error("cancelled without the log")
	}
	if status := list(t, db, "select status from access_request"); status != RequestPending {
		t.Errorf("status = %s", status)
	}
}

func TestOnlyOneRequestWaitsForARole(t *testing.T) {
	db, s, _, other, id := added(t)
	wanted := reader(t, s, id, other)
	results := make([]error, 5)
	var all sync.WaitGroup
	for i := range results {
		all.Go(func() { _, results[i] = s.AddAccessRequest(t.Context(), wanted, other, today, begin) })
	}
	all.Wait()
	good := 0
	for _, err := range results {
		if err == nil {
			good++
		} else if !errors.Is(err, ErrAlreadyRequested) {
			t.Error(err)
		}
	}
	first := list(t, db, "select id::text from access_request")
	if good != 1 || strings.Contains(first, ";") {
		t.Fatalf("%d accepted, requests %s", good, first)
	}
	if roles, err := s.RequestableRoles(t.Context(), other); err != nil || len(roles) != 1 || roles[0].PendingID != first {
		t.Errorf("roles = %+v, %v", roles, err)
	}
	if err := s.CancelAccessRequest(t.Context(), first, other, begin); err != nil {
		t.Fatal(err)
	}
	if roles, err := s.RequestableRoles(t.Context(), other); err != nil || roles[0].PendingID != "" {
		t.Errorf("after taking it back: %+v, %v", roles, err)
	}
	if _, err := s.AddAccessRequest(t.Context(), wanted, other, today, begin); err != nil {
		t.Errorf("after taking it back: %v", err)
	}
}

func TestOnlyTheOwnRequestIsTakenBackAndOnlyOnce(t *testing.T) {
	db, s, admin, other, id := added(t)
	request, err := s.AddAccessRequest(t.Context(), reader(t, s, id, other), other, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CancelAccessRequest(t.Context(), request, admin, begin); !errors.Is(err, ErrNoRequest) {
		t.Errorf("by somebody else: %v", err)
	}
	if err := s.CancelAccessRequest(t.Context(), id, other, begin); !errors.Is(err, ErrNoRequest) {
		t.Errorf("another ID: %v", err)
	}
	for range 2 {
		if err := s.CancelAccessRequest(t.Context(), request, other, begin); err != nil {
			t.Fatal(err)
		}
	}
	if entries := list(t, db, "select action || ' ' || actor_id from audit_event where action = 'request.cancelled'"); entries != "request.cancelled "+other {
		t.Errorf("log = %s", entries)
	}
	if _, err := storetest.Connect(t, db.App).Exec(t.Context(), "update access_request set status = 'approved'"); err == nil {
		t.Error("a closed request can be approved")
	}

	second, err := s.AddAccessRequest(t.Context(), reader(t, s, id, other), other, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	change(t, db, "update access_request set status = 'rejected', closed_at = now() where id = $1", second)
	if err := s.CancelAccessRequest(t.Context(), second, other, begin); !errors.Is(err, ErrRequestClosed) {
		t.Errorf("after the decision: %v", err)
	}
}

func TestWhoeverIsDeactivatedAsksForNothing(t *testing.T) {
	db, s, admin, other, id := added(t)
	request, err := s.AddAccessRequest(t.Context(), reader(t, s, id, other), other, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetActive(t.Context(), other, false, admin, begin); err != nil {
		t.Fatal(err)
	}
	if status := list(t, db, "select status from access_request"); status != RequestCancelled {
		t.Errorf("status = %s", status)
	}
	if entry := list(t, db, "select concat_ws(' ', object_id, actor_id) from audit_event where action = 'request.cancelled'"); entry != request+" "+admin {
		t.Errorf("log = %s", entry)
	}
}

func TestARequestSaysWhomItWaitsFor(t *testing.T) {
	db, s, admin, other, id := added(t)
	request, err := s.AddAccessRequest(t.Context(), reader(t, s, id, other), other, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	waits := func(want string) {
		t.Helper()
		got, err := s.AccessRequestOf(t.Context(), other, request)
		if err != nil {
			t.Fatal(err)
		}
		name := ""
		if got.WaitsFor != nil {
			name = got.WaitsFor.DisplayName
		}
		if name != want {
			t.Errorf("waits for %q, want %q", name, want)
		}
	}
	waits("")
	change(t, db, "update person set manager_id = $1 where id = $2", admin, other)
	waits("Jane Doe")
	// It is no longer the manager, but the owner, who is the same person as the one who asks.
	change(t, db, "update request_step set approver_kind = 'application_owner'")
	change(t, db, "update application set owner_id = $1", other)
	waits("")
	if _, err := s.AccessRequestOf(t.Context(), admin, request); !errors.Is(err, ErrNoRequest) {
		t.Errorf("somebody else sees it: %v", err)
	}
	if err := s.CancelAccessRequest(t.Context(), request, other, begin); err != nil {
		t.Fatal(err)
	}
	change(t, db, "update application set owner_id = $1", admin)
	waits("")
}

func TestTheOwnRequestsComeInPagesNewestFirst(t *testing.T) {
	db, s, admin, other, id := added(t)
	var made []string
	for range 5 {
		request, err := s.AddAccessRequest(t.Context(), reader(t, s, id, other), other, today, begin)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.CancelAccessRequest(t.Context(), request, other, begin); err != nil {
			t.Fatal(err)
		}
		made = append([]string{request}, made...)
	}
	var seen []string
	for after, more := "", true; more; after = seen[len(seen)-1] {
		var page []AccessRequest
		var err error
		if page, more, err = s.AccessRequestsOf(t.Context(), other, after, 2); err != nil || len(page) == 0 {
			t.Fatalf("page = %+v, %v", page, err)
		}
		for _, request := range page {
			seen = append(seen, request.ID)
		}
	}
	if strings.Join(seen, " ") != strings.Join(made, " ") {
		t.Errorf("seen %v, want %v", seen, made)
	}
	if page, more, err := s.AccessRequestsOf(t.Context(), admin, "", 2); err != nil || more || len(page) != 0 {
		t.Errorf("somebody else sees %+v, %v, %v", page, more, err)
	}
	// Whoever would get the role sees the request too, even if somebody else has made it.
	change(t, db, "insert into access_request (requester_id, subject_id, role_id, reason, valid_until) select $1, $2, id, 'For John', '2027-02-01' from role where key = 'viewer'", admin, other)
	change(t, db, giveSteps)
	if page, _, err := s.AccessRequestsOf(t.Context(), other, "", 1); err != nil || page[0].Reason != "For John" {
		t.Errorf("page = %+v, %v", page, err)
	}
}

// giveSteps gives the requests that a test has added itself the steps of their role.
const giveSteps = `insert into request_step (request_id, position, approver_kind, approver_id)
	select q.id, s.position, s.approver_kind, s.approver_id from access_request q join approval_step s on s.role_id = q.role_id on conflict do nothing`

// asked is a portal with an open request of John for the first role of the wiki. Jane, an administrator, is his manager, and
// Max has nothing to do with it.
func asked(t *testing.T) (db storetest.Database, s *Store, jane, john, max, request string) {
	t.Helper()
	db, s, jane, john, id := added(t)
	start(t, s, "max", "engine-3", Person{KeycloakUserID: "engine-max", Username: "max", DisplayName: "Max Other"})
	max = idOf(t, s, "max")
	change(t, db, "update person set manager_id = $1 where id = $2", jane, john)
	request, err := s.AddAccessRequest(t.Context(), reader(t, s, id, john), john, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	if jobs := list(t, db, notices); jobs != "requested "+request+" "+jane {
		t.Errorf("jobs = %s", jobs)
	}
	change(t, db, "delete from river_job")
	return db, s, jane, john, max, request
}

const notices = `select concat_ws(' ', args->>'notice', args->>'request_id', args->>'person_id') from river_job where kind = 'notice' order by id`

const state = `select concat_ws(' ', (select string_agg(status, ',' order by id) from access_request), (select count(*) from decision),
	(select count(*) from assignment), (select count(*) from work_item), (select count(*) from river_job),
	(select count(*) from audit_event where action in ('request.approved', 'request.rejected', 'access.granted')))`

func TestDecisionsThatAreRefusedChangeNothing(t *testing.T) {
	db, s, jane, john, max, request := asked(t)
	decide := func(by string, day time.Time) error {
		return s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, by, day, begin)
	}
	refused := func(name string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
		if got := list(t, db, state); got != "pending 0 0 0 0 0" {
			t.Errorf("%s: %s", name, got)
		}
	}
	refused("the own request", decide(john, today), access.ErrSelfApproval)
	refused("somebody else", decide(max, today), ErrNoRequest)
	refused("after the last day", decide(jane, today.AddDate(0, 0, 31)), access.ErrOver)
	refused("another request", s.Decide(t.Context(), Decision{RequestID: jane, Step: 1, Approve: true}, jane, today, begin), ErrNoRequest)

	// Not even as an administrator, or as the owner, or as the one who was chosen.
	change(t, db, "insert into portal_role (person_id, role) values ($1, 'administrator')", john)
	change(t, db, "update application set owner_id = $1", john)
	refused("the own request as an administrator and owner", decide(john, today), access.ErrSelfApproval)
	change(t, db, "update request_step set approver_kind = 'person', approver_id = $1", john)
	refused("the own request as the chosen person", decide(john, today), access.ErrSelfApproval)
	change(t, db, "update access_request set requester_id = $1", max)
	refused("a request of somebody else for the own access", decide(john, today), access.ErrSelfApproval)
	change(t, db, "update request_step set approver_id = $1", max)
	refused("a request for somebody else", decide(max, today), access.ErrSelfApproval)

	change(t, db, "update application set status = 'retired'")
	refused("a retired application", decide(jane, today), access.ErrNotRequestable)
	change(t, db, "update application set status = 'active'")
	for _, table := range []string{"audit_event", "work_item", "river_job"} {
		change(t, db, "revoke insert on "+table+" from gopura_app")
		if err := decide(jane, today); err == nil {
			t.Errorf("approved without %s", table)
		}
		refused("without "+table, nil, nil)
		change(t, db, "grant insert on "+table+" to gopura_app")
	}
	if err := decide(jane, today.AddDate(0, 0, 30)); err != nil {
		t.Errorf("on the last day: %v", err)
	}
}

func TestACriticalRoleIsApprovedOnlyAfterAFreshSignIn(t *testing.T) {
	db, s, jane, _, max, request := asked(t)
	change(t, db, "update role set critical = true")
	decide := func(by string, step int32, approve bool, signedInAt time.Time) error {
		return s.Decide(t.Context(), Decision{RequestID: request, Step: step, Approve: approve, Comment: "Why", SignedInAt: signedInAt}, by, today, begin)
	}
	long, moment := begin.Add(-access.FreshFor-time.Second), begin.Add(-access.FreshFor)
	// In a step that is not the last one too: whoever decides there must not learn later that nobody was there.
	steps(t, db, request, max)
	for name, signedInAt := range map[string]time.Time{"nobody knows when": {}, "long ago": long} {
		if err := decide(jane, 1, true, signedInAt); !errors.Is(err, access.ErrNotFresh) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Whoever has nothing to decide does not learn that the role is critical.
	if err := decide(max, 1, true, long); errors.Is(err, access.ErrNotFresh) || err == nil {
		t.Errorf("somebody else: %v", err)
	}
	if got := list(t, db, state); got != "pending 0 0 0 0 0" {
		t.Errorf("after the refusals: %s", got)
	}
	if err := decide(jane, 1, true, moment); err != nil {
		t.Fatalf("after a fresh sign-in: %v", err)
	}
	if err := decide(max, 2, true, long); !errors.Is(err, access.ErrNotFresh) {
		t.Errorf("the last step: %v", err)
	}
	// A rejection gives nobody anything.
	if err := decide(max, 2, false, long); err != nil {
		t.Errorf("a rejection: %v", err)
	}
}

func TestAnApprovalGivesTheRole(t *testing.T) {
	db, s, jane, john, max, request := asked(t)
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true, Comment: "Fine for her"}, jane, today, begin); err != nil {
		t.Fatal(err)
	}
	held, err := s.AssignmentsOf(t.Context(), john)
	if err != nil || len(held) != 1 {
		t.Fatalf("assignments = %+v, %v", held, err)
	}
	if one := held[0]; one.Ready || one.ApplicationName["en"] != "Wiki" || one.RoleName["en"] != "Reader" || one.URL != "https://wiki.test/" ||
		!one.LastDay.Equal(today.AddDate(0, 0, 30)) || !one.Since.Equal(begin) {
		t.Errorf("assignment = %+v", one)
	}
	entries := list(t, db, `select concat_ws(' ', action, object_id, actor_id, after::text) from audit_event
		where action like 'request.approved' or action like 'access.%' order by sequence`)
	for _, part := range []string{"request.approved " + request + " " + jane, ";access.granted " + held[0].ID + " " + jane, `"person_id": "` + john, `"valid_until": "2027-02-03"`} {
		if !strings.Contains(entries, part) {
			t.Errorf("log = %s, want %s", entries, part)
		}
	}
	if strings.Contains(entries, "Fine") || strings.Contains(entries, "in_place_of") {
		t.Errorf("log = %s", entries)
	}
	if jobs := list(t, db, "select concat_ws(' ', kind, args->>'person_id', args->>'role_id') from river_job order by id"); jobs != "notice "+john+";membership "+john+" "+held[0].RoleID {
		t.Errorf("jobs = %s", jobs)
	}

	membership, err := s.Membership(t.Context(), john, held[0].RoleID)
	if err != nil || membership.AssignmentID != held[0].ID || membership.ApplicationKey != "wiki" || membership.RoleKey != "viewer" || membership.KeycloakUserID == "" {
		t.Errorf("membership = %+v, %v", membership, err)
	}
	if none, err := s.Membership(t.Context(), max, held[0].RoleID); err != nil || none.AssignmentID != "" {
		t.Errorf("membership of somebody without the role = %+v, %v", none, err)
	}
	known, err := s.Membership(t.Context(), john, held[0].RoleID)
	if err != nil || len(known.OpenItems) != 1 {
		t.Fatalf("membership = %+v, %v", known, err)
	}
	if err := s.ArePassedOn(t.Context(), known.OpenItems, begin); err != nil {
		t.Fatal(err)
	}
	if held, err := s.AssignmentsOf(t.Context(), john); err != nil || !held[0].Ready {
		t.Errorf("after joining: %+v, %v", held, err)
	}
	if others, err := s.AssignmentsOf(t.Context(), max); err != nil || len(others) != 0 {
		t.Errorf("somebody else has %+v, %v", others, err)
	}

	got, err := s.AccessRequestOf(t.Context(), john, request)
	if err != nil || got.Status != RequestApproved || len(got.Decisions) != 1 || got.Decisions[0].By.ID != jane || !got.Decisions[0].Approve || got.Decisions[0].Comment != "Fine for her" || got.WaitsFor != nil {
		t.Errorf("request = %+v, %v", got, err)
	}
	// Whoever has the role can only ask for more time.
	again := NewAccessRequest{SubjectID: john, RoleID: held[0].RoleID, Reason: "Again", LastDay: today.AddDate(0, 0, 30)}
	if _, err := s.AddAccessRequest(t.Context(), again, john, today, begin); !errors.Is(err, ErrAlreadyHeld) {
		t.Errorf("again: %v", err)
	}
	if roles, err := s.RequestableRoles(t.Context(), john); err != nil || roles[0].HeldUntil == nil || !roles[0].HeldUntil.Equal(today.AddDate(0, 0, 30)) {
		t.Errorf("roles = %+v, %v", roles, err)
	}
	// One that was accepted at the same moment does not give it a second time.
	change(t, db, "insert into access_request (requester_id, subject_id, role_id, reason, valid_until) values ($1, $1, $2, 'Late', $3)", john, held[0].RoleID, today)
	change(t, db, giveSteps)
	late := list(t, db, "select id::text from access_request where status = 'pending'")
	before := list(t, db, state)
	if err := s.Decide(t.Context(), Decision{RequestID: late, Step: 1, Approve: true}, jane, today, begin); !errors.Is(err, ErrAlreadyHeld) {
		t.Errorf("a second time: %v", err)
	}
	if after := list(t, db, state); after != before {
		t.Errorf("a second time: %s, before %s", after, before)
	}
}

func TestARejectionGivesNothing(t *testing.T) {
	db, s, jane, john, _, request := asked(t)
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Comment: "Ask Max instead"}, jane, today.AddDate(1, 0, 0), begin); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, state); got != "rejected 1 0 0 1 1" {
		t.Errorf("state = %s", got)
	}
	if entry := list(t, db, lastEntry); !strings.HasPrefix(entry, "request.rejected access_request "+request+" "+jane) || strings.Contains(entry, "Max") {
		t.Errorf("log = %s", entry)
	}
	if got, err := s.AccessRequestOf(t.Context(), john, request); err != nil || len(got.Decisions) != 1 || got.Decisions[0].Approve || got.Decisions[0].Comment != "Ask Max instead" || got.Status != RequestRejected {
		t.Errorf("request = %+v, %v", got, err)
	}
	for _, approve := range []bool{true, false} {
		if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: approve, Comment: "No"}, jane, today, begin); !errors.Is(err, ErrRequestClosed) {
			t.Errorf("a second decision: %v", err)
		}
	}
}

func TestOnlyOneDecisionCounts(t *testing.T) {
	db, s, jane, john, _, request := asked(t)
	results := make([]error, 6)
	var all sync.WaitGroup
	for i := range results {
		all.Go(func() {
			if i == 0 {
				results[i] = s.CancelAccessRequest(t.Context(), request, john, begin)
				return
			}
			results[i] = s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: i%2 == 0, Comment: "x"}, jane, today, begin)
		})
	}
	all.Wait()
	good := 0
	for _, err := range results {
		if err == nil {
			good++
		} else if !errors.Is(err, ErrRequestClosed) {
			t.Error(err)
		}
	}
	got := list(t, db, state)
	if good != 1 || got != "approved 1 1 1 2 2" && got != "rejected 1 0 0 1 1" && got != "cancelled 0 0 0 0 0" {
		t.Errorf("%d accepted, state %s", good, got)
	}
}

func TestWhoSeesWhatToDecide(t *testing.T) {
	db, s, jane, john, max, request := asked(t)
	sees := func(id string, administrator bool) string {
		t.Helper()
		approvals, err := s.Approvals(t.Context(), id, administrator, today)
		if err != nil {
			t.Fatal(err)
		}
		if len(approvals) == 0 {
			return "nothing"
		}
		if approvals[0].InPlaceOf != nil {
			return "in place of " + approvals[0].InPlaceOf.DisplayName
		}
		return approvals[0].Subject.Username
	}
	for name, test := range map[string]struct {
		id            string
		administrator bool
		want          string
	}{
		"the manager":                            {jane, false, "john"},
		"the own request":                        {john, true, "nothing"},
		"somebody else":                          {max, false, "nothing"},
		"another administrator":                  {max, true, "in place of Jane Doe"},
		"a manager who is also an administrator": {jane, true, "john"},
	} {
		if got := sees(test.id, test.administrator); got != test.want {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
	}
	change(t, db, "insert into portal_role (person_id, role) values ($1, 'administrator')", max)
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, max, today, begin); err != nil {
		t.Fatal(err)
	}
	if entry := list(t, db, "select after->>'in_place_of' from audit_event where action = 'request.approved'"); entry != jane {
		t.Errorf("the log does not say in whose place: %s", entry)
	}
	if got := sees(jane, true); got != "nothing" {
		t.Errorf("after the decision: %s", got)
	}
}

// steps makes the request of asked wait for Jane first, and then for Max.
func steps(t *testing.T, db storetest.Database, request, max string) {
	t.Helper()
	change(t, db, "insert into request_step (request_id, position, approver_kind, approver_id) values ($1, 2, 'person', $2)", request, max)
}

func TestNoStepIsPassedOver(t *testing.T) {
	db, s, jane, john, max, request := asked(t)
	steps(t, db, request, max)
	decide := func(by string, step int32, approve bool) error {
		return s.Decide(t.Context(), Decision{RequestID: request, Step: step, Approve: approve, Comment: "x"}, by, today, begin)
	}
	for name, test := range map[string]struct {
		err, want error
	}{
		"the second before the first":      {decide(max, 1, true), ErrNoRequest},
		"the second step before the first": {decide(jane, 2, true), access.ErrStepDecided},
		"the own request":                  {decide(john, 1, true), access.ErrSelfApproval},
		"a step that the request has not":  {decide(jane, 3, true), access.ErrStepDecided},
	} {
		if !errors.Is(test.err, test.want) {
			t.Errorf("%s: %v, want %v", name, test.err, test.want)
		}
	}
	if got := list(t, db, state); got != "pending 0 0 0 0 0" {
		t.Errorf("state = %s", got)
	}

	if err := decide(jane, 1, true); err != nil {
		t.Fatal(err)
	}
	// Nobody has the role yet, and the next one hears of it.
	if got := list(t, db, state); got != "pending 1 0 0 1 0" {
		t.Errorf("after the first step: %s", got)
	}
	if got, want := list(t, db, notices), "requested "+request+" "+max; got != want {
		t.Errorf("told %q, want %q", got, want)
	}
	if entry := list(t, db, lastEntry); !strings.HasPrefix(entry, "request.step_approved access_request "+request+" "+jane) || !strings.Contains(entry, `"step": 1`) {
		t.Errorf("log = %s", entry)
	}
	got, err := s.AccessRequestOf(t.Context(), john, request)
	if err != nil || got.Step != 2 || got.Steps != 2 || got.WaitsFor == nil || got.WaitsFor.ID != max || len(got.Decisions) != 1 || got.Decisions[0].By.ID != jane {
		t.Errorf("request = %+v, %v", got, err)
	}
	// As an administrator, Jane could decide about the next step too, but only on purpose.
	if err := decide(jane, 1, true); !errors.Is(err, access.ErrStepDecided) {
		t.Errorf("the first one again: %v", err)
	}
	if err := decide(max, 1, true); !errors.Is(err, access.ErrStepDecided) {
		t.Errorf("a decision about the step before: %v", err)
	}
	if waiting, err := s.Approvals(t.Context(), jane, false, today); err != nil || len(waiting) != 0 {
		t.Errorf("the first one still has to decide: %+v, %v", waiting, err)
	}

	if err := decide(max, 2, true); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, state); got != "approved 2 1 1 3 2" {
		t.Errorf("after the last step: %s", got)
	}
	if got, err := s.AccessRequestOf(t.Context(), john, request); err != nil || got.Step != 2 || len(got.Decisions) != 2 || got.Decisions[1].By.ID != max {
		t.Errorf("request = %+v, %v", got, err)
	}
}

func TestWhoeverIsTooLateHearsIt(t *testing.T) {
	db, s, jane, _, max, request := asked(t)
	change(t, db, "insert into portal_role (person_id, role) values ($1, 'administrator')", max)
	change(t, db, "update portal_role set ended_at = now() where person_id = $1", jane)
	start(t, s, "ida", "engine-4", Person{KeycloakUserID: "engine-ida", Username: "ida", DisplayName: "Ida Third"})
	ida := idOf(t, s, "ida")
	steps(t, db, request, max)
	decide := func(by string, step int32, approve bool) error {
		return s.Decide(t.Context(), Decision{RequestID: request, Step: step, Approve: approve, Comment: "x"}, by, today, begin)
	}
	// Max decides as an administrator, while Jane still has the question open.
	if err := decide(max, 1, true); err != nil {
		t.Fatal(err)
	}
	if err := decide(jane, 1, true); !errors.Is(err, access.ErrStepDecided) {
		t.Errorf("Jane: %v, want ErrStepDecided", err)
	}
	if err := decide(ida, 1, true); !errors.Is(err, ErrNoRequest) {
		t.Errorf("somebody else: %v, want ErrNoRequest", err)
	}
	if err := decide(jane, 2, true); !errors.Is(err, ErrNoRequest) {
		t.Errorf("Jane about the next step: %v, want ErrNoRequest", err)
	}
	if err := decide(max, 2, false); err != nil {
		t.Fatal(err)
	}
	if err := decide(jane, 1, true); !errors.Is(err, ErrRequestClosed) {
		t.Errorf("after the end: %v, want ErrRequestClosed", err)
	}
}

func TestARoleAndARequestForItChangeAtTheSameTime(t *testing.T) {
	db, s, jane, john, max, request := asked(t)
	id := list(t, db, "select id::text from application")
	for round := range 10 {
		if err := s.CancelAccessRequest(t.Context(), request, john, begin); err != nil {
			t.Fatal(err)
		}
		before := applicationOf(t, s, id)
		wanted := before.Roles[0].RoleSettings
		wanted.Steps = []Step{{Kind: access.ApproverManager}}
		if round%2 == 0 {
			wanted.Steps = []Step{{Kind: access.ApproverPerson, PersonID: &max}, {Kind: access.ApproverPerson, PersonID: &max}}
		}
		var all sync.WaitGroup
		var changed, added error
		wish := reader(t, s, id, john)
		all.Go(func() {
			changed = s.EditRole(t.Context(), id, before.Roles[0].ID, before.Version, wanted, jane, begin)
		})
		all.Go(func() { request, added = s.AddAccessRequest(t.Context(), wish, john, today, begin) })
		all.Wait()
		if changed != nil || added != nil {
			t.Fatal(changed, added)
		}
		got := list(t, db, "select string_agg(approver_kind, ' ' order by position) from request_step where request_id = $1", request)
		if got != "manager" && got != "person person" {
			t.Fatalf("steps = %q", got)
		}
	}
}

func TestARejectionInALaterStepEndsTheRequest(t *testing.T) {
	db, s, jane, john, max, request := asked(t)
	steps(t, db, request, max)
	for step, by := range []string{jane, max} {
		if err := s.Decide(t.Context(), Decision{RequestID: request, Step: int32(step) + 1, Approve: step == 0, Comment: "x"}, by, today, begin); err != nil {
			t.Fatal(err)
		}
	}
	if got := list(t, db, state); got != "rejected 2 0 0 2 1" {
		t.Errorf("state = %s", got)
	}
	if got, err := s.AccessRequestOf(t.Context(), john, request); err != nil || got.Step != 2 || got.Decisions[1].Approve {
		t.Errorf("request = %+v, %v", got, err)
	}
}

func TestASecondClickDoesNotDecideAboutTheNextStep(t *testing.T) {
	db, s, jane, _, _, request := asked(t)
	steps(t, db, request, jane)
	results := make([]error, 4)
	var all sync.WaitGroup
	for i := range results {
		all.Go(func() {
			results[i] = s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin)
		})
	}
	all.Wait()
	good := 0
	for _, err := range results {
		if err == nil {
			good++
		} else if !errors.Is(err, access.ErrStepDecided) {
			t.Error(err)
		}
	}
	if got := list(t, db, state); good != 1 || got != "pending 1 0 0 1 0" {
		t.Errorf("%d accepted, state %s", good, got)
	}
}

func TestAChangeOfTheRoleCountsForNewRequestsOnly(t *testing.T) {
	db, s, jane, john, max, request := asked(t)
	id := list(t, db, "select id::text from application")
	before := applicationOf(t, s, id)
	wanted := before.Roles[0].RoleSettings
	wanted.Steps = []Step{{Kind: access.ApproverPerson, PersonID: &max}, {Kind: access.ApproverOwner}}
	if err := s.EditRole(t.Context(), id, before.Roles[0].ID, before.Version, wanted, jane, begin); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AccessRequestOf(t.Context(), john, request); err != nil || got.Steps != 1 || got.WaitsFor == nil || got.WaitsFor.ID != jane {
		t.Errorf("the open request = %+v, %v", got, err)
	}
	if err := s.CancelAccessRequest(t.Context(), request, john, begin); err != nil {
		t.Fatal(err)
	}
	next, err := s.AddAccessRequest(t.Context(), reader(t, s, id, john), john, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.AccessRequestOf(t.Context(), john, next); err != nil || got.Steps != 2 || got.Step != 1 || got.WaitsFor == nil || got.WaitsFor.ID != max {
		t.Errorf("a new request = %+v, %v", got, err)
	}
}

func TestThePortalCannotChangeWhatWasDecided(t *testing.T) {
	db, s, jane, _, _, request := asked(t)
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin); err != nil {
		t.Fatal(err)
	}
	conn := storetest.Connect(t, db.App)
	for _, statement := range []string{
		"update decision set result = 'reject'", "delete from decision", "update request_step set position = 9", "delete from request_step", "update assignment set valid_until = valid_until + 1", "delete from assignment",
		"update assignment set role_id = role_id", "delete from access_request", "delete from work_item",
	} {
		if _, err := conn.Exec(t.Context(), statement); err == nil {
			t.Errorf("allowed: %s", statement)
		}
	}
}

func TestWhoeverHasLeftDecidesNothing(t *testing.T) {
	db, s, jane, john, max, request := asked(t)
	change(t, db, "update application set owner_id = $1", max)
	waitsFor := func() string {
		t.Helper()
		got, err := s.AccessRequestOf(t.Context(), john, request)
		if err != nil {
			t.Fatal(err)
		}
		if got.WaitsFor == nil {
			return ""
		}
		return got.WaitsFor.ID
	}
	refused := func(name, by string) {
		t.Helper()
		if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, by, today, begin); !errors.Is(err, ErrNoRequest) {
			t.Errorf("%s decides: %v", name, err)
		}
		if approvals, err := s.Approvals(t.Context(), by, false, today); err != nil || len(approvals) != 0 {
			t.Errorf("%s sees %+v, %v", name, approvals, err)
		}
	}
	if got := waitsFor(); got != jane {
		t.Fatalf("waits for %s", got)
	}
	// Her own portal role ends with it, so afterwards nobody is an administrator.
	const leave = "update person set status = 'left', former_status = status where id = $1"
	change(t, db, leave, jane)
	change(t, db, "update portal_role set ended_at = now()")
	refused("a manager who has left", jane)
	if got := waitsFor(); got != max {
		t.Errorf("without the manager it waits for %s, want the owner", got)
	}
	if approvals, err := s.Approvals(t.Context(), max, false, today); err != nil || len(approvals) != 1 {
		t.Errorf("the owner sees %+v, %v", approvals, err)
	}
	change(t, db, "update request_step set approver_kind = 'person', approver_id = $1", jane)
	refused("a chosen person who has left", jane)
	if got := waitsFor(); got != max {
		t.Errorf("without the chosen person it waits for %s, want the owner", got)
	}
	change(t, db, leave, max)
	refused("an owner who has left", max)
	if got := waitsFor(); got != "" {
		t.Errorf("without anybody it waits for %s", got)
	}
	wanted := reader(t, s, list(t, db, "select id::text from application"), john)
	if _, err := s.AddAccessRequest(t.Context(), wanted, john, today, begin); !errors.Is(err, access.ErrNobodyDecides) {
		t.Errorf("a new request that nobody could decide about: %v", err)
	}
}

func TestAnApprovalAndADeactivationAtTheSameTime(t *testing.T) {
	db, s, jane, john, _, _ := asked(t)
	for range 10 {
		request := list(t, db, "select id::text from access_request where status = 'pending'")
		var approved, left error
		var both sync.WaitGroup
		both.Go(func() {
			approved = s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin)
		})
		both.Go(func() { left = s.SetActive(t.Context(), john, false, jane, begin) })
		both.Wait()
		if left != nil || approved != nil && !errors.Is(approved, ErrRequestClosed) {
			t.Fatalf("approved: %v, deactivated: %v", approved, left)
		}
		want := "cancelled 0"
		if approved == nil {
			want = "approved 1"
		}
		if got := list(t, db, "select concat_ws(' ', status, (select count(*) from assignment where request_id = q.id)) from access_request q where id = '"+request+"'"); got != want {
			t.Errorf("request and assignments = %s, want %s", got, want)
		}
		if open := list(t, db, "select count(*)::text from assignment where ended_at is null"); open != "0" {
			t.Errorf("%s assignments of somebody who has left", open)
		}
		// Once more from the beginning.
		change(t, db, "update assignment set ended_at = now(), end_reason = 'revoked' where ended_at is null")
		change(t, db, "update person set status = former_status, former_status = null where id = $1", john)
		if _, err := s.AddAccessRequest(t.Context(), reader(t, s, list(t, db, "select id::text from application"), john), john, today, begin); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWithoutADeciderEveryOtherAdministratorIsTold(t *testing.T) {
	db, s, jane, john, id := added(t)
	for name, person := range map[string]string{"max": "engine-max", "ida": "engine-ida", "leo": "engine-leo"} {
		start(t, s, name, "engine-"+name+"-s", Person{KeycloakUserID: person, Username: name, DisplayName: name})
		change(t, db, "insert into portal_role (person_id, role) values ($1, 'administrator')", idOf(t, s, name))
	}
	change(t, db, "insert into portal_role (person_id, role) values ($1, 'administrator')", john)
	change(t, db, "update portal_role set ended_at = now() where person_id = $1", idOf(t, s, "ida"))
	change(t, db, "update person set status = 'left', former_status = status where username = 'leo'")
	request, err := s.AddAccessRequest(t.Context(), reader(t, s, id, john), john, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	want := "requested " + request + " " + jane + ";requested " + request + " " + idOf(t, s, "max")
	if got := list(t, db, notices); got != want {
		t.Errorf("told %s, want %s", got, want)
	}
}

func TestNoMessageForWhomItNoLongerConcerns(t *testing.T) {
	db, s, jane, john, max, request := asked(t)
	needed := func(notice, person string) bool {
		t.Helper()
		told, needed, err := s.Notice(t.Context(), NoticeJob{Notice: notice, RequestID: request, PersonID: person}, today)
		if err != nil {
			t.Fatal(err)
		}
		if needed && (told.Email == "" || told.Request.ID != request) {
			t.Errorf("notice = %+v", told)
		}
		return needed
	}
	change(t, db, "update person set email = username || '@example.org'")
	if !needed(NoticeRequested, jane) || !needed(NoticeDecided, john) {
		t.Error("nobody is told")
	}
	if needed(NoticeRequested, max) || needed(NoticeRequested, john) {
		t.Error("somebody who has nothing to decide is told")
	}
	// Max has nothing to decide, so whoever has is told instead, but only once.
	needed(NoticeRequested, max)
	if got, want := list(t, db, notices), "requested "+request+" "+jane; got != want {
		t.Errorf("told %q, want %q", got, want)
	}
	change(t, db, "update person set email = null where id = $1", jane)
	if needed(NoticeRequested, jane) {
		t.Error("told without an address")
	}
	change(t, db, "update person set email = 'jane@example.org', locale = 'hu' where id = $1", jane)
	if told, _, err := s.Notice(t.Context(), NoticeJob{Notice: NoticeRequested, RequestID: request, PersonID: jane}, today); err != nil || told.Language != "hu" {
		t.Errorf("notice = %+v, %v", told, err)
	}
	// The jobs of 0.1.0 do not say which step it is.
	for step, want := range map[int32]bool{0: true, 1: true, 2: false} {
		if _, got, err := s.Notice(t.Context(), NoticeJob{Notice: NoticeRequested, RequestID: request, PersonID: jane, Step: step}, today); err != nil || got != want {
			t.Errorf("step %d: told %v, %v, want %v", step, got, err, want)
		}
	}
	if err := s.CancelAccessRequest(t.Context(), request, john, begin); err != nil {
		t.Fatal(err)
	}
	if needed(NoticeRequested, jane) {
		t.Error("told about a request that was taken back")
	}
	change(t, db, "update person set status = 'left', former_status = status where id = $1", john)
	if needed(NoticeDecided, john) {
		t.Error("somebody who has left is told")
	}
}

// held is asked, with John's request approved: he has the role until today.AddDate(0, 0, 30).
func held(t *testing.T) (db storetest.Database, s *Store, jane, john, assignment string) {
	t.Helper()
	db, s, jane, john, _, request := asked(t)
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin); err != nil {
		t.Fatal(err)
	}
	change(t, db, "delete from river_job")
	return db, s, jane, john, list(t, db, "select id::text from assignment")
}

func TestAnAccessLastsUntilItsLastDayIsOver(t *testing.T) {
	db, s, _, john, id := held(t)
	const ended = `select concat_ws(' ', ended_at is not null, end_reason, (select count(*) from work_item where kind = 'keycloak_remove'),
		(select count(*) from river_job), (select count(*) from audit_event where action = 'access.ended')) from assignment`
	if err := s.Expire(t.Context(), today.AddDate(0, 0, 30), begin); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, ended); got != "f 0 0 0" {
		t.Errorf("on the last day = %s", got)
	}
	for range 2 {
		if err := s.Expire(t.Context(), today.AddDate(0, 0, 31), begin); err != nil {
			t.Fatal(err)
		}
		if got := list(t, db, ended); got != "t expired 1 1 1" {
			t.Errorf("after the last day = %s", got)
		}
	}
	role := list(t, db, "select role_id::text from assignment")
	if entry := list(t, db, lastEntry); !strings.HasPrefix(entry, "access.ended assignment "+id+" {") || !strings.Contains(entry, `"person_id": "`+john) ||
		!strings.Contains(entry, `"reason": "expired"`) {
		t.Errorf("log = %s", entry)
	}
	if job := list(t, db, "select concat_ws(' ', kind, args->>'person_id', args->>'role_id') from river_job"); job != "membership "+john+" "+role {
		t.Errorf("job = %s", job)
	}
	if has, err := s.AssignmentsOf(t.Context(), john); err != nil || len(has) != 0 {
		t.Errorf("assignments = %+v, %v", has, err)
	}
	membership, err := s.Membership(t.Context(), john, role)
	if err != nil || membership.AssignmentID != "" || len(membership.OpenItems) != 2 {
		t.Errorf("membership = %+v, %v", membership, err)
	}
	if err := s.ArePassedOn(t.Context(), membership.OpenItems, begin); err != nil {
		t.Fatal(err)
	}
	if open := list(t, db, "select kind from work_item where status = 'open'"); open != "" {
		t.Errorf("still open: %s", open)
	}
	if _, err := storetest.Connect(t, db.App).Exec(t.Context(), "update assignment set ended_at = null, end_reason = null"); err == nil {
		t.Error("an access that has ended can begin again")
	}
}

func TestTheEndAndItsEntryBelongTogether(t *testing.T) {
	db, s, _, john, _ := held(t)
	for _, table := range []string{"audit_event", "river_job", "work_item"} {
		change(t, db, "revoke insert on "+table+" from gopura_app")
		if err := s.Expire(t.Context(), today.AddDate(1, 0, 0), begin); err == nil {
			t.Errorf("without %s it ends all the same", table)
		}
		change(t, db, "grant insert on "+table+" to gopura_app")
	}
	if has, err := s.AssignmentsOf(t.Context(), john); err != nil || len(has) != 1 {
		t.Errorf("assignments = %+v, %v", has, err)
	}
}

func TestManyCanEndOnOneDay(t *testing.T) {
	db, s, _, _, _ := held(t)
	change(t, db, `with people as (
			insert into person (keycloak_user_id, username, display_name) select 'many-' || n, 'many-' || n, 'Many' from generate_series(1, $1::int) n returning id
		), requests as (
			insert into access_request (requester_id, subject_id, role_id, reason, valid_until, status, closed_at)
			select p.id, p.id, g.role_id, 'Work', g.valid_until, 'approved', now() from people p, assignment g returning *
		)
		insert into assignment (person_id, role_id, request_id, valid_from, valid_until)
		select subject_id, role_id, id, now(), valid_until from requests`, 2*expireAtOnce-1)
	if err := s.Expire(t.Context(), today.AddDate(1, 0, 0), begin); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select count(*)::text from assignment where ended_at is null"); got != "0" {
		t.Errorf("%s are left", got)
	}
}

func TestWhoeverHasARoleCanKeepItForLonger(t *testing.T) {
	db, s, jane, john, first := held(t)
	role := list(t, db, "select role_id::text from assignment")
	passOn := func() {
		t.Helper()
		membership, err := s.Membership(t.Context(), john, role)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ArePassedOn(t.Context(), membership.OpenItems, begin); err != nil {
			t.Fatal(err)
		}
	}
	passOn()
	longer := NewAccessRequest{SubjectID: john, RoleID: role, Reason: "The report is not finished", LastDay: today.AddDate(0, 0, 31)}
	request, err := s.AddAccessRequest(t.Context(), longer, john, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	if waiting, err := s.Approvals(t.Context(), jane, false, today); err != nil || len(waiting) != 1 || waiting[0].HeldUntil == nil || !waiting[0].HeldUntil.Equal(today.AddDate(0, 0, 30)) {
		t.Errorf("approvals = %+v, %v", waiting, err)
	}
	if has, err := s.AssignmentsOf(t.Context(), john); err != nil || len(has) != 1 || has[0].ID != first || !has[0].Pending || !has[0].Requestable {
		t.Errorf("before the decision: %+v, %v", has, err)
	}
	change(t, db, "delete from river_job")
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin); err != nil {
		t.Fatal(err)
	}
	has, err := s.AssignmentsOf(t.Context(), john)
	if err != nil || len(has) != 1 || has[0].ID == first || !has[0].LastDay.Equal(longer.LastDay) || has[0].Pending {
		t.Errorf("afterwards: %+v, %v", has, err)
	}
	// The sign-in engine has known the role all the time.
	if !has[0].Ready {
		t.Error("the access that somebody uses is not ready any more")
	}
	// The end of the earlier one comes too late.
	if err := s.Expire(t.Context(), longer.LastDay, begin); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select concat_ws(' ', id, end_reason) from assignment where ended_at is null or end_reason <> 'extended'"); got != has[0].ID {
		t.Errorf("after the day on which the earlier one would have ended: %s", got)
	}
	if got := list(t, db, "select end_reason from assignment where ended_at is not null"); got != "extended" {
		t.Errorf("the earlier one ended because of %q", got)
	}
	// Nobody takes the role away in between.
	if membership, err := s.Membership(t.Context(), john, role); err != nil || membership.AssignmentID != has[0].ID {
		t.Errorf("membership = %+v, %v", membership, err)
	}
	if entry := list(t, db, "select object_id::text || ' ' || actor_id || ' ' || (after->>'reason') from audit_event where action = 'access.ended'"); entry != first+" "+jane+" extended" {
		t.Errorf("log = %s", entry)
	}
}

func TestAnExtensionThatComesAfterTheEndBeginsAnew(t *testing.T) {
	db, s, jane, john, first := held(t)
	role := list(t, db, "select role_id::text from assignment")
	request, err := s.AddAccessRequest(t.Context(), NewAccessRequest{SubjectID: john, RoleID: role, Reason: "Not finished", LastDay: today.AddDate(0, 0, 60)}, john, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	later, later2 := today.AddDate(0, 0, 31), begin.AddDate(0, 0, 31)
	if err := s.Expire(t.Context(), later, later2); err != nil {
		t.Fatal(err)
	}
	membership, err := s.Membership(t.Context(), john, role)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ArePassedOn(t.Context(), membership.OpenItems, later2); err != nil {
		t.Fatal(err)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, later, later2); err != nil {
		t.Fatal(err)
	}
	has, err := s.AssignmentsOf(t.Context(), john)
	if err != nil || len(has) != 1 || has[0].ID == first || has[0].Ready {
		t.Errorf("assignments = %+v, %v, want one that the sign-in engine does not know yet", has, err)
	}
	if got := list(t, db, "select end_reason from assignment where ended_at is not null"); got != "expired" {
		t.Errorf("the earlier one ended because of %q", got)
	}
}

func TestARequestThatNobodyCanApproveAnyMoreIsClosed(t *testing.T) {
	db, s, _, _, _, request := asked(t)
	if err := s.Expire(t.Context(), today.AddDate(0, 0, 30), begin); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select status from access_request"); got != RequestPending {
		t.Errorf("on the last day it is %s", got)
	}
	if err := s.Expire(t.Context(), today.AddDate(0, 0, 31), begin); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select status from access_request"); got != "cancelled" {
		t.Errorf("afterwards it is %s", got)
	}
	if entry := list(t, db, lastEntry); !strings.HasPrefix(entry, "request.cancelled access_request "+request+" {") {
		t.Errorf("log = %s", entry)
	}
}

func TestExpiryRunsAtEveryQuarterOfAnHour(t *testing.T) {
	for now, want := range map[string]string{"2027-01-04T22:59:59Z": "2027-01-04T23:00:00Z", "2027-01-04T23:00:00Z": "2027-01-04T23:15:00Z"} {
		at, err := time.Parse(time.RFC3339, now)
		if err != nil {
			t.Fatal(err)
		}
		if got := (quarterly{}).Next(at).Format(time.RFC3339); got != want {
			t.Errorf("after %s it is %s, want %s", now, got, want)
		}
	}
}
