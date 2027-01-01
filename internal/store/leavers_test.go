package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/storetest"
)

const (
	endedAccess = `select concat_ws(' ', end_reason, (select count(*) from work_item where kind = 'keycloak_remove'),
		(select count(*) from river_job where kind = 'membership')) from assignment`
	lastDays = `select concat_ws(' ', action, actor_id is not null, before::text, after::text)
		from audit_event where action in ('person.last_day_changed', 'person.left', 'access.ended') order by sequence`
)

func TestWhoeverIsDeactivatedLosesEveryAccess(t *testing.T) {
	db, s, jane, john, id := held(t)
	role := list(t, db, "select role_id::text from assignment")
	if err := s.SetActive(t.Context(), john, false, jane, begin); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, endedAccess); got != "left 1 1" {
		t.Errorf("access = %s", got)
	}
	if entry := list(t, db, "select concat_ws(' ', object_id, actor_id, after->>'person_id', after->>'role_id', after->>'reason') from audit_event where action = 'access.ended'"); entry != id+" "+jane+" "+john+" "+role+" left" {
		t.Errorf("log = %s", entry)
	}
	if jobs := list(t, db, "select kind from river_job order by kind"); jobs != "account;membership" {
		t.Errorf("jobs = %s", jobs)
	}
	// The access does not come back together with the person.
	if err := s.SetActive(t.Context(), john, true, jane, begin); err != nil {
		t.Fatal(err)
	}
	if has, err := s.AssignmentsOf(t.Context(), john); err != nil || len(has) != 0 {
		t.Errorf("assignments = %+v, %v", has, err)
	}
	if membership, err := s.Membership(t.Context(), john, role); err != nil || membership.AssignmentID != "" {
		t.Errorf("membership = %+v, %v", membership, err)
	}
}

func TestLastDaysThatCannotBe(t *testing.T) {
	db, s, jane, john := staffed(t)
	day := today.AddDate(0, 0, 3)
	set := func(id, actor string) error { return s.SetLastDay(t.Context(), id, &day, actor, begin) }
	if err := set(jane, jane); !errors.Is(err, ErrOwnAccount) {
		t.Errorf("the own one: %v", err)
	}
	if err := set(jane, john); !errors.Is(err, ErrNotAdministrator) {
		t.Errorf("by somebody else: %v", err)
	}
	if err := set("0194d3a0-0000-7000-8000-000000000000", jane); !errors.Is(err, ErrNoPerson) {
		t.Errorf("nobody: %v", err)
	}
	if err := s.SetLastDay(t.Context(), john, nil, jane, begin); err != nil {
		t.Errorf("none, as before: %v", err)
	}
	if err := s.SetActive(t.Context(), john, false, jane, begin); err != nil {
		t.Fatal(err)
	}
	if err := set(john, jane); !errors.Is(err, ErrLeft) {
		t.Errorf("somebody who has left: %v", err)
	}
	if entries := list(t, db, lastDays); entries != `person.left t {"status": "active"} {"status": "left"}` {
		t.Errorf("log = %s", entries)
	}
}

func TestSomeAdministratorHasNoLeavingDate(t *testing.T) {
	db, s, jane, john := staffed(t)
	day := today.AddDate(0, 0, 3)
	if err := errors.Join(s.SetAdministrator(t.Context(), john, true, jane, begin), s.SetLastDay(t.Context(), john, &day, jane, begin)); err != nil {
		t.Fatal(err)
	}
	// John leaves soon, and would be the only one until then.
	for name, err := range map[string]error{
		"a leaving date": s.SetLastDay(t.Context(), jane, &day, john, begin),
		"deactivated":    s.SetActive(t.Context(), jane, false, john, begin),
		"no role":        s.SetAdministrator(t.Context(), jane, false, john, begin),
	} {
		if !errors.Is(err, ErrLastAdministrator) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if person := personOf(t, s, jane); person.Status != "active" || !person.Administrator || person.LastDay != nil {
		t.Errorf("person = %+v", person)
	}
	change(t, db, "update person set ends_on = null")
	if err := s.SetActive(t.Context(), jane, false, john, begin); err != nil {
		t.Errorf("John stays: %v", err)
	}
}

func TestWhoeverLeavesHasEverythingUntilTheLastDayIsOver(t *testing.T) {
	db, s, jane, john, _ := held(t)
	if err := s.SetAdministrator(t.Context(), john, true, jane, begin); err != nil {
		t.Fatal(err)
	}
	day := today.AddDate(0, 0, 3)
	for range 2 {
		if err := s.SetLastDay(t.Context(), john, &day, jane, begin); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Leave(t.Context(), day, begin); err != nil {
		t.Fatal(err)
	}
	if person := personOf(t, s, john); person.Status != "active" || person.LastDay == nil || !person.LastDay.Equal(day) || !person.Administrator || !isOpen(t, s, "john", begin) {
		t.Errorf("on the last day: %+v", person)
	}
	for range 2 {
		if err := s.Leave(t.Context(), day.AddDate(0, 0, 1), begin); err != nil {
			t.Fatal(err)
		}
	}
	if person := personOf(t, s, john); person.Status != "left" || person.LastDay != nil || person.Administrator || isOpen(t, s, "john", begin) {
		t.Errorf("afterwards: %+v", person)
	}
	if got := list(t, db, endedAccess); got != "left 1 1" {
		t.Errorf("access = %s", got)
	}
	if person := personOf(t, s, jane); person.Status != "active" {
		t.Errorf("somebody else: %+v", person)
	}
	entries := strings.Split(list(t, db, lastDays), ";")
	if len(entries) != 3 || entries[0] != `person.last_day_changed t {"ends_on": null} {"ends_on": "`+day.Format(time.DateOnly)+`"}` ||
		!strings.HasPrefix(entries[1], "access.ended f ") || entries[2] != `person.left f {"status": "active"} {"status": "left"}` {
		t.Errorf("log = %q", entries)
	}
	// Otherwise they would be deactivated again at once.
	if err := s.SetActive(t.Context(), john, true, jane, begin); err != nil {
		t.Fatal(err)
	}
	if err := s.Leave(t.Context(), day.AddDate(0, 0, 1), begin); err != nil {
		t.Fatal(err)
	}
	if person := personOf(t, s, john); person.Status != "active" || person.LastDay != nil {
		t.Errorf("after the return: %+v", person)
	}
}

func TestSomebodyCanStayAfterAll(t *testing.T) {
	db, s, jane, john := staffed(t)
	day := today
	if err := errors.Join(s.SetLastDay(t.Context(), john, &day, jane, begin), s.SetLastDay(t.Context(), john, nil, jane, begin),
		s.Leave(t.Context(), day.AddDate(1, 0, 0), begin)); err != nil {
		t.Fatal(err)
	}
	if person := personOf(t, s, john); person.Status != "active" || person.LastDay != nil {
		t.Errorf("person = %+v", person)
	}
	if got := list(t, db, "select (after->>'ends_on') is null || '' from audit_event where action = 'person.last_day_changed' order by sequence"); got != "false;true" {
		t.Errorf("log = %s", got)
	}
}

// Before this version the access of somebody who was deactivated stayed, and would have come back with them.
func TestAccessFromBeforeEndsToo(t *testing.T) {
	db, s, jane, john, _ := held(t)
	change(t, db, "update person set status = 'left', former_status = 'active' where id = $1", john)
	for range 2 {
		if err := s.Leave(t.Context(), today, begin); err != nil {
			t.Fatal(err)
		}
	}
	if got := list(t, db, endedAccess); got != "left 1 1" {
		t.Errorf("access = %s", got)
	}
	if got := list(t, db, "select action from audit_event where action in ('person.left', 'access.ended')"); got != "access.ended" {
		t.Errorf("log = %s", got)
	}
	if person := personOf(t, s, jane); person.Status != "active" {
		t.Errorf("somebody else: %+v", person)
	}
}

func TestLeavingIsOneTransaction(t *testing.T) {
	db, s, jane, john, _ := held(t)
	day := today
	if err := s.SetLastDay(t.Context(), john, &day, jane, begin); err != nil {
		t.Fatal(err)
	}
	change(t, db, "revoke insert on river_job from gopura_app")
	if err := s.Leave(t.Context(), today.AddDate(0, 0, 1), begin); err == nil {
		t.Error("no error")
	}
	if personOf(t, s, john).Status != "active" || !isOpen(t, s, "john", begin) || list(t, db, "select (ended_at is null)::text from assignment") != "true" ||
		list(t, db, "select action from audit_event where action in ('person.left', 'access.ended')") != "" {
		t.Error("a part of it stayed")
	}
	if _, err := storetest.Connect(t, db.App).Exec(t.Context(), "update person set status = 'left', former_status = 'active'"); err == nil {
		t.Error("somebody has left and is going to leave")
	}
}

func TestWhoeverComesBackBringsNoAccessFromBefore(t *testing.T) {
	db, s, jane, john, _ := held(t)
	change(t, db, "update person set status = 'left', former_status = 'active' where id = $1", john)
	// Leave has not looked yet.
	if err := s.SetActive(t.Context(), john, true, jane, begin); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, endedAccess); got != "left 1 1" {
		t.Errorf("access = %s", got)
	}
}

func TestWhoeverLeavesSoonGetsNoNewDuty(t *testing.T) {
	db, s, jane, john, id := added(t)
	day := today.AddDate(0, 0, 3)
	if err := s.SetLastDay(t.Context(), john, &day, jane, begin); err != nil {
		t.Fatal(err)
	}
	seen := applicationOf(t, s, id)
	owned, role := wiki().ApplicationSettings, seen.Roles[0].RoleSettings
	owned.OwnerID, role.Steps = &john, []Step{{Kind: access.ApproverPerson, PersonID: &john}}
	if err := s.EditApplication(t.Context(), id, seen.Version, owned, jane, begin); !errors.Is(err, ErrNoOwner) {
		t.Errorf("as an owner: %v", err)
	}
	if err := s.EditRole(t.Context(), id, seen.Roles[0].ID, seen.Version, role, jane, begin); !errors.Is(err, ErrNoApprover) {
		t.Errorf("to decide: %v", err)
	}
	if got := list(t, db, "select count(*)::text from approval_step where approver_id is not null"); got != "0" {
		t.Errorf("%s steps", got)
	}
}

func TestLeavingEndsRequestsAndPortalRolesAndNobodyHoldsUpTheOthers(t *testing.T) {
	db, s, jane, john, max, _ := asked(t)
	if err := errors.Join(s.SetAdministrator(t.Context(), john, true, jane, begin), s.SetLastDay(t.Context(), john, &today, jane, begin),
		s.SetLastDay(t.Context(), max, &today, jane, begin)); err != nil {
		t.Fatal(err)
	}
	change(t, db, `create function refuse() returns trigger language plpgsql as $$ begin raise 'no'; end $$`)
	change(t, db, `create trigger refuse before update on person for each row when (old.username = 'max') execute function refuse()`)
	if err := s.Leave(t.Context(), today.AddDate(0, 0, 1), begin); err == nil || !strings.Contains(err.Error(), max) {
		t.Errorf("error = %v, want one about Max", err)
	}
	if personOf(t, s, john).Status != "left" || personOf(t, s, max).Status != "active" {
		t.Error("one of them holds up the other")
	}
	if got := list(t, db, "select action from audit_event where actor_id is null and object_id <> $1 and action in ('request.cancelled', 'portal_role.ended', 'person.left') order by action", jane); got != "person.left;portal_role.ended;request.cancelled" {
		t.Errorf("log = %s", got)
	}
}
