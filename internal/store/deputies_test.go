package store

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/access"
)

func day(number int) time.Time { return today.AddDate(0, 0, number) }

// Jane has to decide about the request of John. Max is somebody else.
func TestADeputyDecidesOnlyInTheirTime(t *testing.T) {
	db, s, jane, _, max, request := asked(t)
	decide := func(on time.Time) error {
		return s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, max, on, begin)
	}
	if err := decide(today); !errors.Is(err, ErrNoRequest) {
		t.Errorf("before: %v", err)
	}
	if err := s.SetDeputy(t.Context(), jane, max, day(1), day(3), today, begin); err != nil {
		t.Fatal(err)
	}
	for _, number := range []int{0, 4} {
		if err := decide(day(number)); !errors.Is(err, ErrNoRequest) {
			t.Errorf("day %d: %v", number, err)
		}
		if seen, err := s.Approvals(t.Context(), max, false, day(number)); err != nil || len(seen) != 0 {
			t.Errorf("day %d: sees %+v, %v", number, seen, err)
		}
	}
	for _, number := range []int{1, 3} {
		seen, err := s.Approvals(t.Context(), max, false, day(number))
		if err != nil || len(seen) != 1 || seen[0].As != AsDeputy || seen[0].InPlaceOf == nil || seen[0].InPlaceOf.ID != jane {
			t.Errorf("day %d: sees %+v, %v", number, seen, err)
		}
	}
	if seen, err := s.Approvals(t.Context(), jane, false, day(1)); err != nil || len(seen) != 1 || seen[0].As != "" {
		t.Errorf("Jane sees %+v, %v", seen, err)
	}
	if err := decide(day(3)); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select actor_id::text || ' ' || (after->>'in_place_of') from audit_event where action = 'request.approved'"); got != max+" "+jane {
		t.Errorf("the log says %s, want %s in place of %s", got, max, jane)
	}
}

func TestADeputyNeverDecidesAboutTheirOwnAccess(t *testing.T) {
	_, s, jane, john, _, request := asked(t)
	if err := s.SetDeputy(t.Context(), jane, john, today, today, today, begin); err != nil {
		t.Fatal(err)
	}
	if seen, err := s.Approvals(t.Context(), john, false, today); err != nil || len(seen) != 0 {
		t.Errorf("John sees %+v, %v", seen, err)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, john, today, begin); !errors.Is(err, access.ErrSelfApproval) {
		t.Errorf("John decides: %v, want ErrSelfApproval", err)
	}
}

func TestADeputyOfADeputyDecidesNothing(t *testing.T) {
	_, s, jane, _, max, request := asked(t)
	start(t, s, "ida", "engine-4", Person{KeycloakUserID: "engine-ida", Username: "ida", DisplayName: "Ida Third"})
	ida := idOf(t, s, "ida")
	if err := errors.Join(s.SetDeputy(t.Context(), jane, max, today, today, today, begin), s.SetDeputy(t.Context(), max, ida, today, today, today, begin)); err != nil {
		t.Fatal(err)
	}
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, ida, today, begin); !errors.Is(err, ErrNoRequest) {
		t.Errorf("Ida decides: %v, want ErrNoRequest", err)
	}
}

func TestWhoeverIsNotHereIsNoDeputy(t *testing.T) {
	db, s, jane, _, max, request := asked(t)
	if err := s.SetDeputy(t.Context(), jane, max, today, today, today, begin); err != nil {
		t.Fatal(err)
	}
	change(t, db, "update person set status = 'left', former_status = 'active' where id = $1", max)
	if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, max, today, begin); err == nil {
		t.Error("somebody who has left decides")
	}
	if deputy, err := s.DeputyOf(t.Context(), jane, today); err != nil || deputy == nil || deputy.Active {
		t.Errorf("deputy = %+v, %v", deputy, err)
	}
	if err := s.SetDeputy(t.Context(), jane, max, today, today, today, begin); !errors.Is(err, ErrNoDeputy) {
		t.Errorf("chosen again: %v, want ErrNoDeputy", err)
	}
	if got := list(t, db, "select count(*)::text from deputy where ended_at is null"); got != "1" {
		t.Errorf("%s deputies, the refused change has ended the earlier one", got)
	}
}

func TestANewDeputyEndsTheEarlierOne(t *testing.T) {
	db, s, jane, john, max, _ := asked(t)
	var all sync.WaitGroup
	for i := range 6 {
		all.Go(func() {
			if err := s.SetDeputy(t.Context(), jane, []string{john, max}[i%2], today, day(i), today, begin); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	const counts = `select (select count(*) from deputy where ended_at is null) || ' ' || count(*) filter (where action = 'person.deputy_chosen')
		|| ' ' || count(*) filter (where action = 'person.deputy_ended') from audit_event`
	if got := list(t, db, counts); got != "1 6 5" {
		t.Errorf("open, chosen, ended = %s", got)
	}
	for range 2 {
		if err := s.EndDeputy(t.Context(), jane, today, begin); err != nil {
			t.Fatal(err)
		}
	}
	if got := list(t, db, counts); got != "0 6 6" {
		t.Errorf("open, chosen, ended = %s", got)
	}
}

func TestTheDeputyIsToldToo(t *testing.T) {
	db, s, jane, john, max, request := asked(t)
	change(t, db, "update person set email = username || '@example.org'")
	if err := errors.Join(s.CancelAccessRequest(t.Context(), request, john, begin), s.SetDeputy(t.Context(), jane, max, today, today, today, begin)); err != nil {
		t.Fatal(err)
	}
	request, err := s.AddAccessRequest(t.Context(), reader(t, s, list(t, db, "select id::text from application"), john), john, today, begin)
	if err != nil {
		t.Fatal(err)
	}
	told := strings.Split(list(t, db, notices), ";")
	if len(told) != 2 || !slices.Contains(told, "requested "+request+" "+jane) || !slices.Contains(told, "requested "+request+" "+max) {
		t.Errorf("told %q", told)
	}
	job := NoticeJob{Notice: NoticeRequested, RequestID: request, PersonID: max, Step: 1}
	for on, want := range map[time.Time]bool{today: true, day(1): false} {
		if _, needed, err := s.Notice(t.Context(), job, on); err != nil || needed != want {
			t.Errorf("%v: %v, %v, want %v", on, needed, err, want)
		}
	}
}

func TestAFormerDeputyDecidesNothing(t *testing.T) {
	_, s, jane, _, max, request := asked(t)
	start(t, s, "ida", "engine-4", Person{KeycloakUserID: "engine-ida", Username: "ida", DisplayName: "Ida Third"})
	ida := idOf(t, s, "ida")
	for name, end := range map[string]func() error{
		"ended":    func() error { return s.EndDeputy(t.Context(), jane, today, begin) },
		"replaced": func() error { return s.SetDeputy(t.Context(), jane, ida, today, day(5), today, begin) },
	} {
		if err := errors.Join(s.SetDeputy(t.Context(), jane, max, today, day(5), today, begin), end()); err != nil {
			t.Fatal(err)
		}
		if seen, err := s.Approvals(t.Context(), max, false, today); err != nil || len(seen) != 0 {
			t.Errorf("%s: sees %+v, %v", name, seen, err)
		}
		if err := s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, max, today, begin); !errors.Is(err, ErrNoRequest) {
			t.Errorf("%s: %v, want ErrNoRequest", name, err)
		}
	}
}

func TestNobodyEndsWhatIsOver(t *testing.T) {
	db, s, jane, _, max, _ := asked(t)
	if err := errors.Join(
		s.SetDeputy(t.Context(), jane, max, today, day(5), today, begin),
		s.SetDeputy(t.Context(), jane, max, day(6), day(7), day(6), begin),
		s.EndDeputy(t.Context(), jane, day(8), begin),
	); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select count(*)::text from audit_event where action = 'person.deputy_ended'"); got != "0" {
		t.Errorf("the log says %s times that somebody has ended it", got)
	}
	if got := list(t, db, "select count(*)::text from deputy where ended_at is null"); got != "0" {
		t.Errorf("%s still count", got)
	}
}

func TestTheLogFindsBothSidesOfADeputy(t *testing.T) {
	_, s, jane, _, max, request := asked(t)
	if err := errors.Join(
		s.SetDeputy(t.Context(), jane, max, today, today, today, begin),
		s.Decide(t.Context(), Decision{RequestID: request, Step: 1, Approve: true}, max, today, begin),
		s.EndDeputy(t.Context(), jane, today, begin),
	); err != nil {
		t.Fatal(err)
	}
	for search, want := range map[string][]string{
		"jane": {"person.deputy_chosen", "request.approved", "person.deputy_ended"},
		"max":  {"person.deputy_chosen", "request.approved", "person.deputy_ended"},
	} {
		entries, _, err := s.LogEntries(t.Context(), LogSearch{Text: search}, 50)
		if err != nil {
			t.Fatal(err)
		}
		for _, action := range want {
			if !slices.ContainsFunc(entries, func(entry LogEntry) bool { return entry.Action == action }) {
				t.Errorf("%s does not find %s", search, action)
			}
		}
	}
}

func TestADeputyDoesNotComeBackWithWhoeverLeft(t *testing.T) {
	db, s, jane, _, max, _ := asked(t)
	start(t, s, "ida", "engine-4", Person{KeycloakUserID: "engine-ida", Username: "ida", DisplayName: "Ida Third"})
	ida := idOf(t, s, "ida")
	// One deputy of the person who leaves, and one person whose deputy they are.
	if err := errors.Join(s.SetDeputy(t.Context(), max, ida, today, day(300), today, begin), s.SetDeputy(t.Context(), ida, max, today, day(300), today, begin)); err != nil {
		t.Fatal(err)
	}
	later := begin.Add(time.Hour)
	change(t, db, "insert into portal_role (person_id, role) select $1, 'administrator' where not exists (select from portal_role where person_id = $1 and ended_at is null)", jane)
	if err := s.SetActive(t.Context(), max, false, jane, later); err != nil {
		t.Fatal(err)
	}
	entry := "select actor_id::text || ' ' || object_id || ' ' || (before->>'deputy_id') from audit_event where action = 'person.deputy_ended' order by object_id::text = (select id::text from person where username = 'ida')"
	if got, want := list(t, db, entry), jane+" "+max+" "+ida+";"+jane+" "+ida+" "+max; got != want {
		t.Errorf("the log says %s", got)
	}
	// Their last request was on its way.
	if err := s.SetDeputy(t.Context(), max, ida, today, day(300), today, later); !errors.Is(err, ErrNoDeputy) {
		t.Errorf("whoever has left chooses: %v", err)
	}
	if err := s.SetActive(t.Context(), max, true, jane, later); err != nil {
		t.Fatal(err)
	}
	for _, person := range []string{max, ida} {
		if got, err := s.DeputyOf(t.Context(), person, today); got != nil || err != nil {
			t.Errorf("deputy = %+v, %v", got, err)
		}
	}
}

func TestTheLastDayEndsDeputiesToo(t *testing.T) {
	db, s, jane, john, max, _ := asked(t)
	// The deputy of Max is over with the same day, so only the one of John is ended.
	if err := errors.Join(s.SetDeputy(t.Context(), max, jane, today, today, today, begin), s.SetDeputy(t.Context(), john, max, today, day(9), today, begin)); err != nil {
		t.Fatal(err)
	}
	change(t, db, "update person set ends_on = $2 where id = $1", max, today)
	if err := s.Leave(t.Context(), day(1), begin.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if got := list(t, db, "select (actor_id is null)::text || ' ' || object_id from audit_event where action = 'person.deputy_ended'"); got != "true "+john {
		t.Errorf("the log says %s", got)
	}
	if got := list(t, db, "select count(*)::text from deputy where ended_at is null"); got != "0" {
		t.Errorf("open: %s", got)
	}
}
