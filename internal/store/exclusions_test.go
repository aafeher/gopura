package store

import (
	"errors"
	"sync"
	"testing"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/storetest"
)

// both are two requests of John, one for each role of the wiki. Jane has to decide about them.
func both(t *testing.T) (db storetest.Database, s *Store, jane, john, application string, roles, requests [2]string) {
	t.Helper()
	db, s, jane, john, _, first := asked(t)
	change(t, db, "update role set requestable = true")
	application = list(t, db, "select id::text from application")
	for i, role := range applicationOf(t, s, application).Roles {
		roles[i] = role.ID
	}
	wanted := reader(t, s, application, john)
	wanted.RoleID = roles[1]
	second, err := s.AddAccessRequest(t.Context(), wanted, john, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	change(t, db, "delete from river_job")
	return db, s, jane, john, application, roles, [2]string{first, second}
}

func TestNobodyGetsARoleThatAnotherOneExcludes(t *testing.T) {
	db, s, jane, john, application, roles, requests := both(t)
	approve := func(request string) error {
		return s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin)
	}
	if err := errors.Join(s.AddExclusion(t.Context(), application, roles[1], roles[0], "Nobody checks themselves", jane, begin), approve(requests[0])); err != nil {
		t.Fatal(err)
	}
	// The second request was accepted, because nobody knew what would become of the first one.
	before := list(t, db, state)
	waiting, err := s.Approvals(t.Context(), jane, true, today)
	if err != nil || len(waiting) != 1 || len(waiting[0].ExcludedBy) != 1 || waiting[0].ExcludedBy[0].Role.ID != roles[0] || waiting[0].ExcludedBy[0].Reason != "Nobody checks themselves" {
		t.Errorf("approvals = %+v, %v", waiting, err)
	}
	if err := approve(requests[1]); !errors.Is(err, access.ErrExcluded) {
		t.Errorf("approved: %v", err)
	}
	if got := list(t, db, state); got != before {
		t.Errorf("state = %s, was %s", got, before)
	}
	// An earlier step is no access yet, and the next person should know.
	steps(t, db, requests[1], jane)
	if err := approve(requests[1]); err != nil {
		t.Errorf("the first of two steps: %v", err)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: requests[1], Step: 2, Approve: true}, jane, today, begin); !errors.Is(err, access.ErrExcluded) {
		t.Errorf("the last step: %v", err)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: requests[1], Step: 2, Comment: "No"}, jane, today, begin); err != nil {
		t.Errorf("rejected: %v", err)
	}
	wanted := reader(t, s, application, john)
	wanted.RoleID = roles[1]
	if _, err := s.AddAccessRequest(t.Context(), wanted, john, today, begin); !errors.Is(err, access.ErrExcluded) {
		t.Errorf("asked again: %v", err)
	}
	// When the first role has ended, nothing is in the way.
	change(t, db, "update assignment set ended_at = now(), end_reason = 'expired'")
	if _, err := s.AddAccessRequest(t.Context(), wanted, john, today, begin); err != nil {
		t.Errorf("afterwards: %v", err)
	}
}

func TestTwoApprovalsAtTheSameTimeDoNotGiveBothRoles(t *testing.T) {
	for range 5 {
		db, s, jane, _, application, roles, requests := both(t)
		if err := s.AddExclusion(t.Context(), application, roles[0], roles[1], "x", jane, begin); err != nil {
			t.Fatal(err)
		}
		var results [2]error
		var all sync.WaitGroup
		for i, request := range requests {
			all.Go(func() {
				results[i] = s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin)
			})
		}
		all.Wait()
		if (results[0] == nil) == (results[1] == nil) || !errors.Is(errors.Join(results[0], results[1]), access.ErrExcluded) {
			t.Errorf("results = %v", results)
		}
		if got := list(t, db, "select count(*)::text from assignment where ended_at is null"); got != "1" {
			t.Errorf("%s assignments", got)
		}
	}
}

func TestAnExclusionTakesNothingAway(t *testing.T) {
	db, s, jane, john, application, roles, requests := both(t)
	for _, request := range requests {
		if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin); err != nil {
			t.Fatal(err)
		}
	}
	change(t, db, "revoke insert on audit_event from gopura_app")
	if err := s.AddExclusion(t.Context(), application, roles[0], roles[1], "x", jane, begin); err == nil {
		t.Error("an exclusion without the log")
	}
	change(t, db, "grant insert on audit_event to gopura_app")
	if err := s.AddExclusion(t.Context(), application, roles[1], roles[0], "x", jane, begin); err != nil {
		t.Fatal(err)
	}
	if got, want := list(t, db, lastEntry), `role.exclusion_added role `+roles[1]+" "+jane+` {"other_role_id": "`+roles[0]+`"}`; got != want {
		t.Errorf("log = %s, want %s", got, want)
	}
	exclusions, err := s.Exclusions(t.Context(), application)
	if err != nil || len(exclusions) != 1 || len(exclusions[0].Both) != 1 || exclusions[0].Both[0].ID != john {
		t.Fatalf("exclusions = %+v, %v", exclusions, err)
	}
	if got := list(t, db, "select count(*)::text from assignment where ended_at is null"); got != "2" {
		t.Errorf("%s assignments", got)
	}
	// But nobody has both for longer, whether they ask now or have asked before.
	longer := reader(t, s, application, john)
	longer.LastDay = longer.LastDay.AddDate(0, 0, 1)
	if _, err := s.AddAccessRequest(t.Context(), longer, john, today, begin); !errors.Is(err, access.ErrExcluded) {
		t.Errorf("asked for more time: %v", err)
	}
	if held, err := s.AssignmentsOf(t.Context(), john); err != nil || len(held) != 2 || !held[0].Excluded || !held[1].Excluded {
		t.Errorf("held = %+v, %v", held, err)
	}
	change(t, db, "update role_exclusion set ended_at = now()")
	asked, err := s.AddAccessRequest(t.Context(), longer, john, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	change(t, db, "update role_exclusion set ended_at = null")
	if err := s.Decide(t.Context(), Decision{RequestID: asked, Step: 1, Approve: true}, jane, today, begin); !errors.Is(err, access.ErrExcluded) {
		t.Errorf("approved more time: %v", err)
	}
	if err := s.EndExclusion(t.Context(), application, exclusions[0].ID, jane, begin); err != nil {
		t.Fatal(err)
	}
	if got, want := list(t, db, lastEntry), `role.exclusion_ended role `+exclusions[0].RoleID+" "+jane+` {"other_role_id": "`+exclusions[0].Other.ID+`"}`; got != want {
		t.Errorf("log = %s, want %s", got, want)
	}
	if err := s.EndExclusion(t.Context(), application, exclusions[0].ID, jane, begin); !errors.Is(err, ErrNoExclusion) {
		t.Errorf("ended twice: %v", err)
	}
}
