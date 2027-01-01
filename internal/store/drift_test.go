package store

import (
	"errors"
	"testing"
	"time"
)

const (
	driftState = `select concat_ws(' ', kind, coalesce(p.username, '-'), account_id, role_key, coalesce(resolution, 'open')) from drift d
		left join person p on p.id = d.person_id order by 1`
	driftLog  = "select concat_ws(' ', action, actor_id is not null, after->>'difference', after->>'key') from audit_event where action like 'access.drift%' order by sequence"
	driftJobs = "select kind from river_job where kind in ('application', 'membership', 'drift', 'drift_notice') order by kind"
)

// really returns what the accounts have if everything is as it is approved.
func (x team) really(t *testing.T) []Held {
	t.Helper()
	var all []Held
	for _, name := range []string{"john", "max", "ida"} {
		account := list(t, x.db, "select keycloak_user_id from person where username = $1", name)
		all = append(all, Held{account, name, x.application, list(t, x.db, "select r.key from assignment g join role r on r.id = g.role_id limit 1")})
	}
	return all
}

func (x team) compare(t *testing.T, held []Held) {
	t.Helper()
	_, applications, err := x.s.DriftScope(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Hour)
	if err := x.s.NoteDrift(t.Context(), held, len(held), applications, now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
}

func compared(t *testing.T) team {
	t.Helper()
	x := reviewed(t)
	change(t, x.db, "update application set keycloak_client_id = id::text")
	change(t, x.db, "update assignment set valid_from = now() - interval '1 day'")
	change(t, x.db, "update work_item set status = 'done', done_at = now()")
	change(t, x.db, "delete from river_job")
	return x
}

func TestWhatDiffersIsReportedOnce(t *testing.T) {
	x := compared(t)
	before, err := x.s.Queue(t.Context())
	if err != nil || before.DriftCheck != nil {
		t.Errorf("before the first check: %+v, %v", before, err)
	}
	held := x.really(t)
	x.compare(t, held)
	x.want(t, driftState, "")
	x.want(t, driftJobs, "")

	role := held[0].RoleKey
	differs := append([]Held{}, held[1:]...) // John does not have his role.
	differs = append(differs,
		Held{"engine-stranger", "stranger", x.application, role},
		Held{held[1].AccountID, "max", x.application, "made-by-hand"})
	for range 2 {
		x.compare(t, differs)
	}
	x.want(t, driftState, "extra - engine-stranger "+role+" open;extra max "+held[1].AccountID+" made-by-hand open;missing john "+held[0].AccountID+" "+role+" open")
	x.want(t, driftJobs, "drift_notice") // Jane is the only administrator, and she is told once.
	x.want(t, "select count(*)::text from audit_event where action = 'access.drift_found'", "3")
	// The name of an account that nobody knows is nothing for the log.
	x.want(t, "select count(*)::text from audit_event where after::text like '%stranger%'", "0")
	// Nothing is repaired without a person.
	x.want(t, "select count(*)::text from assignment where ended_at is null", "3")

	found, err := x.s.Drift(t.Context())
	if err != nil || len(found) != 3 {
		t.Fatalf("Drift() = %+v, %v", found, err)
	}
	queue, err := x.s.Queue(t.Context())
	if err != nil || queue.Drift != 3 || queue.DriftCheck == nil {
		t.Errorf("queue = %+v, %v", queue, err)
	}

	x.compare(t, held)
	x.want(t, "select string_agg(distinct resolution, ',') from drift", "gone")
	x.want(t, "select count(*)::text from audit_event where action = 'access.drift_gone' and actor_id is null", "3")
	x.want(t, "select count(*)::text from drift_check", "4")
}

func TestWhatIsStillBeingPassedOnIsNoDifference(t *testing.T) {
	x := compared(t)
	held := x.really(t)
	// The engine does not know it yet.
	change(t, x.db, "update work_item set status = 'open', done_at = null where assignment_id = $1", x.access["john"])
	x.compare(t, held[1:])
	x.want(t, driftState, "")
	// A job passes it on after the account was read.
	change(t, x.db, "update work_item set status = 'done', done_at = now() + interval '2 hours' where assignment_id = $1", x.access["john"])
	x.compare(t, held[1:])
	x.want(t, driftState, "")
	// It ended after the accounts were read.
	change(t, x.db, "update work_item set status = 'done', done_at = now()")
	change(t, x.db, "update assignment set ended_at = now() + interval '2 hours', end_reason = 'expired' where id = $1", x.access["max"])
	x.compare(t, held)
	x.want(t, driftState, "")
	// The same a day later.
	change(t, x.db, "update assignment set ended_at = now(), end_reason = 'expired' where id = $1", x.access["john"])
	x.compare(t, held)
	x.want(t, driftState, "extra john "+held[0].AccountID+" "+held[0].RoleKey+" open")
	// Nobody signs in to a retired application.
	change(t, x.db, "update application set status = 'retired'")
	x.compare(t, nil)
	x.want(t, "select string_agg(resolution, ',') from drift", "gone")
}

func TestADifferenceIsCorrected(t *testing.T) {
	x := compared(t)
	if err := x.s.CorrectDrift(t.Context(), x.application, x.jane, begin); !errors.Is(err, ErrNoDrift) {
		t.Errorf("no such difference: %v", err)
	}
	held := x.really(t)
	correct := func(want, known string) {
		t.Helper()
		change(t, x.db, "delete from river_job")
		id := list(t, x.db, "select id::text from drift where resolved_at is null")
		if err := x.s.CorrectDrift(t.Context(), id, x.jane, begin); err != nil {
			t.Fatal(err)
		}
		if err := x.s.CorrectDrift(t.Context(), id, x.jane, begin); !errors.Is(err, ErrNoDrift) {
			t.Errorf("a second time: %v", err)
		}
		x.want(t, driftJobs, want)
		take, err := x.s.DriftToTake(t.Context(), id)
		if err != nil || (known == "known") != take.Known {
			t.Errorf("%+v, %v, want %s", take, err, known)
		}
		x.want(t, "select string_agg(distinct resolution, ',') from drift where resolved_by_id is not null", "corrected")
	}
	x.compare(t, held[1:])
	correct("application;membership", "known")
	// The account was read before that.
	change(t, x.db, "update drift set resolved_at = now() + interval '2 hours'")
	x.compare(t, held[1:])
	x.want(t, "select count(*)::text from drift where resolved_at is null", "0")
	change(t, x.db, "update drift set resolved_at = now()")
	x.compare(t, append(held, Held{"engine-stranger", "stranger", x.application, held[0].RoleKey}))
	correct("drift", "")
	x.compare(t, append(held, Held{held[0].AccountID, "john", x.application, "made-by-hand"}))
	correct("drift", "known")
	change(t, x.db, "update assignment set ended_at = now(), end_reason = 'expired' where id = $1", x.access["john"])
	x.compare(t, held)
	correct("drift;membership", "known")
	x.want(t, driftLog, "access.drift_found f missing;access.drift_corrected t missing;access.drift_found f extra;access.drift_corrected t extra;"+
		"access.drift_found f extra made-by-hand;access.drift_corrected t extra made-by-hand;access.drift_found f extra;access.drift_corrected t extra")

	// It did not help, so it is found again.
	change(t, x.db, "update drift set resolved_at = now()")
	x.compare(t, held)
	x.want(t, "select count(*)::text from drift where resolved_at is null", "1")
}

func TestOnlyAnAdministratorIsToldWhatDiffers(t *testing.T) {
	x := compared(t)
	change(t, x.db, "update person set email = username || '@example.org'")
	needed := func(person string) bool {
		t.Helper()
		_, needed, err := x.s.DriftNotice(t.Context(), DriftNoticeJob{PersonID: person})
		if err != nil {
			t.Fatal(err)
		}
		return needed
	}
	if needed(x.jane) {
		t.Error("nothing differs, and she gets a message")
	}
	x.compare(t, nil)
	if !needed(x.jane) || needed(x.john) {
		t.Errorf("jane: %t, john: %t", needed(x.jane), needed(x.john))
	}
}
