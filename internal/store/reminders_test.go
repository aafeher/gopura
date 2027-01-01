package store

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/store/storetest"
)

// told returns who has to get which message, without the ones about a new request.
func told(t *testing.T, db storetest.Database) string {
	t.Helper()
	got := list(t, db, `select concat_ws(' ', args->>'notice', args->>'step', p.username) from river_job join person p on p.id = (args->>'person_id')::uuid
		where kind = 'notice' and args->>'notice' in ('reminder', 'passed_on') order by 1`)
	return got
}

// Jane has to decide about the request of John, who has asked at begin. Ida owns the application, and Max is an administrator.
func waiting(t *testing.T) (db storetest.Database, s *Store, jane, ida, max, request string) {
	t.Helper()
	db, s, jane, _, max, request = asked(t)
	start(t, s, "ida", "engine-4", Person{KeycloakUserID: "engine-ida", Username: "ida", DisplayName: "Ida Third"})
	ida = idOf(t, s, "ida")
	change(t, db, "update portal_role set ended_at = now()")
	change(t, db, "insert into portal_role (person_id, role) values ($1, 'administrator')", max)
	change(t, db, "update application set owner_id = $1", ida)
	return db, s, jane, ida, max, request
}

func remindAfter(t *testing.T, s *Store, waited time.Duration) {
	t.Helper()
	if err := s.Remind(t.Context(), today, begin.Add(waited)); err != nil {
		t.Fatal(err)
	}
}

func TestWhoeverDoesNotDecideIsRemindedOnce(t *testing.T) {
	db, s, jane, ida, _, request := waiting(t)
	decide := func() error {
		return s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, ida, today, begin.Add(access.PassOnAfter))
	}
	remindAfter(t, s, access.RemindAfter-time.Second)
	if got := told(t, db); got != "" {
		t.Errorf("too early: %s", got)
	}
	for range 2 {
		remindAfter(t, s, access.RemindAfter)
		remindAfter(t, s, access.PassOnAfter-time.Second)
	}
	if got := told(t, db); got != "reminder 1 jane" {
		t.Errorf("told %s", got)
	}
	if err := decide(); !errors.Is(err, ErrNoRequest) {
		t.Errorf("the owner decides too early: %v", err)
	}
	for range 2 {
		remindAfter(t, s, access.PassOnAfter)
	}
	if got := told(t, db); got != "passed_on 1 ida;passed_on 1 max;reminder 1 jane" {
		t.Errorf("told %s", got)
	}
	if got := list(t, db, "select count(*)::text from audit_event where action = 'request.passed_on' and actor_id is null"); got != "1" {
		t.Errorf("%s entries in the log", got)
	}
	if seen, err := s.Approvals(t.Context(), ida, false, today); err != nil || len(seen) != 1 || seen[0].As != AsOwner {
		t.Errorf("the owner sees %+v, %v", seen, err)
	}
	if err := decide(); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select actor_id::text || ' ' || (after->>'in_place_of') from audit_event where action = 'request.approved'"); got != ida+" "+jane {
		t.Errorf("the log says %s, want %s in place of %s", got, ida, jane)
	}
}

func TestTheDeputyIsRemindedAndTheOneOfTheOwnerDecidesNothing(t *testing.T) {
	db, s, jane, ida, max, request := waiting(t)
	change(t, db, "update portal_role set ended_at = now() where ended_at is null")
	start(t, s, "leo", "engine-5", Person{KeycloakUserID: "engine-leo", Username: "leo", DisplayName: "Leo Fourth"})
	leo := idOf(t, s, "leo")
	if err := errors.Join(s.SetDeputy(t.Context(), jane, max, today, today, today, begin), s.SetDeputy(t.Context(), ida, leo, today, today, today, begin)); err != nil {
		t.Fatal(err)
	}
	remindAfter(t, s, access.PassOnAfter)
	if got := told(t, db); got != "passed_on 1 ida;reminder 1 jane;reminder 1 max" {
		t.Errorf("told %s", got)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, leo, today, begin); !errors.Is(err, ErrNoRequest) {
		t.Errorf("the deputy of the owner: %v, want ErrNoRequest", err)
	}
	// Ida has lost the application before the message was sent. Whoever owns it now is told, and Jane not once more.
	change(t, db, "delete from river_job")
	change(t, db, "update application set owner_id = $1", leo)
	job := NoticeJob{Notice: NoticePassedOn, RequestID: request, PersonID: ida, Step: 1}
	if _, needed, err := s.Notice(t.Context(), job, today); err != nil || needed {
		t.Errorf("the former owner: %v, %v", needed, err)
	}
	if got := told(t, db); got != "passed_on 1 leo" {
		t.Errorf("told %s", got)
	}
	// The same for a deputy whose time is over.
	change(t, db, "delete from river_job")
	job = NoticeJob{Notice: NoticeReminder, RequestID: request, PersonID: max, Step: 1}
	if _, needed, err := s.Notice(t.Context(), job, day(1)); err != nil || needed {
		t.Errorf("the former deputy: %v, %v", needed, err)
	}
	if got := told(t, db); got != "reminder 1 jane" {
		t.Errorf("told %s", got)
	}
}

func TestNothingIsPassedOnIfThereIsNobodyElse(t *testing.T) {
	db, s, jane, _, max, _ := waiting(t)
	change(t, db, "update portal_role set ended_at = now() where ended_at is null")
	change(t, db, "update application set owner_id = $1", jane)
	remindAfter(t, s, access.PassOnAfter)
	const passedOn = "select (select count(*) from request_step where passed_on_at is not null) || ' ' || (select count(*) from audit_event where action = 'request.passed_on')"
	if got := told(t, db) + " " + list(t, db, passedOn); got != "reminder 1 jane 0 0" {
		t.Errorf("told and passed on: %s", got)
	}
	// Later there is somebody.
	change(t, db, "update application set owner_id = $1", max)
	remindAfter(t, s, access.PassOnAfter+time.Hour)
	if got := told(t, db) + " " + list(t, db, passedOn); got != "passed_on 1 max;reminder 1 jane 1 1" {
		t.Errorf("told and passed on: %s", got)
	}
}

func TestEachStepHasItsOwnTime(t *testing.T) {
	db, s, jane, ida, max, request := waiting(t)
	steps(t, db, request, max)
	remindAfter(t, s, access.PassOnAfter)
	later := begin.Add(access.PassOnAfter + time.Hour)
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, later); err != nil {
		t.Fatal(err)
	}
	if seen, err := s.Approvals(t.Context(), ida, false, today); err != nil || len(seen) != 0 {
		t.Errorf("the owner sees the next step: %+v, %v", seen, err)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 2, Approve: true}, ida, today, later); !errors.Is(err, ErrNoRequest) {
		t.Errorf("the owner decides about the next step: %v, want ErrNoRequest", err)
	}
	if err := s.Remind(t.Context(), today, later.Add(access.RemindAfter-time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := told(t, db); strings.Contains(got, " 2 ") {
		t.Errorf("too early: %s", got)
	}
	if err := s.Remind(t.Context(), today, later.Add(access.RemindAfter)); err != nil {
		t.Fatal(err)
	}
	if got := told(t, db); !slices.Contains(strings.Split(got, ";"), "reminder 2 max") {
		t.Errorf("told %s", got)
	}
}

func TestWhatIsDecidedOrBelongsToNobodyIsNotPassedOnToTheWrongPeople(t *testing.T) {
	db, s, _, _, max, request := waiting(t)
	// John owns the application and has no manager any more: the administrators have to decide, and nobody else is there.
	change(t, db, "update application set owner_id = (select id from person where username = 'john')")
	change(t, db, "update person set manager_id = null where username = 'john'")
	remindAfter(t, s, access.PassOnAfter)
	if got := told(t, db); got != "reminder 1 max" {
		t.Errorf("told %s", got)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Comment: "No"}, max, today, begin); err != nil {
		t.Fatal(err)
	}
	job := NoticeJob{Notice: NoticePassedOn, RequestID: request, PersonID: max, Step: 1}
	if _, needed, err := s.Notice(t.Context(), job, today); err != nil || needed {
		t.Errorf("told about a closed request: %v, %v", needed, err)
	}
	change(t, db, "update request_step set reminded_at = null, passed_on_at = null")
	change(t, db, "delete from river_job")
	remindAfter(t, s, 100*access.PassOnAfter)
	if got := told(t, db); got != "" {
		t.Errorf("told %s about a closed request", got)
	}
}

func TestADecisionAndAReminderAtTheSameTime(t *testing.T) {
	for range 5 {
		db, s, jane, _, _, request := waiting(t)
		var all sync.WaitGroup
		for range 3 {
			all.Go(func() {
				if err := s.Remind(t.Context(), today, begin.Add(access.PassOnAfter)); err != nil {
					t.Error(err)
				}
			})
		}
		all.Go(func() {
			if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, jane, today, begin); err != nil {
				t.Error(err)
			}
		})
		all.Wait()
		// Either everything or nothing, and everything once.
		got := told(t, db) + " " + list(t, db, "select count(*)::text from audit_event where action = 'request.passed_on'")
		if got != " 0" && got != "passed_on 1 ida;passed_on 1 max;reminder 1 jane 1" {
			t.Errorf("told %s", got)
		}
	}
}
