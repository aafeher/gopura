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
		if got.Decider != nil {
			name = got.Decider.DisplayName
		}
		if name != want {
			t.Errorf("waits for %q, want %q", name, want)
		}
	}
	waits("")
	change(t, db, "update person set manager_id = $1 where id = $2", admin, other)
	waits("Jane Doe")
	// It is no longer the manager, but the owner, who is the same person as the one who asks.
	change(t, db, "update approval_step set approver_kind = 'application_owner'")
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
	if page, _, err := s.AccessRequestsOf(t.Context(), other, "", 1); err != nil || page[0].Reason != "For John" {
		t.Errorf("page = %+v, %v", page, err)
	}
}
