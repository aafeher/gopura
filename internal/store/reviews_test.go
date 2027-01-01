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

const (
	reviewTold = `select concat_ws(' ', args->>'notice', p.username) from river_job join person p on p.id = (args->>'person_id')::uuid
		where kind = 'review_notice' order by 1`
	reviewLog = `select concat_ws(' ', action, actor_id is not null, after->>'reason') from audit_event
		where action like 'application.review%' or action in ('access.confirmed', 'access.ended') order by sequence`
	reviewState = `select concat_ws(' ', (select count(*) from review where closed_at is null), (select count(*) from review where closed_at is not null),
		(select count(*) from review_item where result = 'keep'), (select count(*) from review_item where result = 'remove'),
		(select count(*) from assignment where ended_at is not null), (select count(*) from river_job where kind = 'membership'))`
)

// team is a portal in which John, Max and Ida have the first role of the wiki. Ida owns it, and Jane is the only administrator.
type team struct {
	db                                storetest.Database
	s                                 *Store
	jane, john, max, ida, application string
	// The accesses by user name.
	access map[string]string
}

func reviewed(t *testing.T) team {
	t.Helper()
	db, s, jane, john, id := held(t)
	start(t, s, "ida", "engine-4", Person{KeycloakUserID: "engine-ida", Username: "ida", DisplayName: "Ida Third"})
	x := team{db: db, s: s, jane: jane, john: john, max: idOf(t, s, "max"), ida: idOf(t, s, "ida"), access: map[string]string{"john": id}}
	x.application = list(t, db, "select id::text from application")
	change(t, db, "update application set owner_id = $1", x.ida)
	for name, person := range map[string]string{"max": x.max, "ida": x.ida} {
		x.access[name] = x.give(t, person)
	}
	return x
}

func (x team) give(t *testing.T, person string) string {
	t.Helper()
	change(t, x.db, `insert into access_request (requester_id, subject_id, role_id, reason, valid_until, status, closed_at)
		select $1, $1, role_id, 'x', valid_until, 'approved', now() from assignment order by id limit 1`, person)
	change(t, x.db, `insert into assignment (person_id, role_id, request_id, valid_from, valid_until)
		select subject_id, role_id, id, now(), valid_until from access_request where subject_id = $1 and status = 'approved'`, person)
	return list(t, x.db, "select id::text from assignment where person_id = $1", person)
}

func (x team) begin(t *testing.T) (review string) {
	t.Helper()
	if err := x.s.BeginReview(t.Context(), x.application, x.jane, today, begin); err != nil {
		t.Fatal(err)
	}
	return list(t, x.db, "select id::text from review where closed_at is null")
}

func (x team) decide(t *testing.T, review, name, result, by string) error {
	t.Helper()
	return x.s.DecideReview(t.Context(), review, x.access[name], result, by, today, begin)
}

func (x team) advance(t *testing.T, number int) {
	t.Helper()
	if err := x.s.AdvanceReviews(t.Context(), day(number), begin); err != nil {
		t.Fatal(err)
	}
}

func (x team) want(t *testing.T, query, want string) {
	t.Helper()
	if got := list(t, x.db, query); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestWhoMayNotDecideInAReview(t *testing.T) {
	x := reviewed(t)
	review := x.begin(t)
	before := list(t, x.db, reviewState)
	for name, c := range map[string]struct {
		access, by string
		want       error
	}{
		"the owner about themselves": {"ida", x.ida, access.ErrSelfApproval},
		"somebody else":              {"john", x.max, ErrNoReview},
	} {
		for _, result := range []string{ReviewKeep, ReviewRemove} {
			if err := x.decide(t, review, c.access, result, c.by); !errors.Is(err, c.want) {
				t.Errorf("%s: %v, want %v", name, err, c.want)
			}
		}
	}
	// An administrator cannot decide about themselves either.
	change(t, x.db, "insert into portal_role (person_id, role) values ($1, 'administrator')", x.max)
	if err := x.decide(t, review, "max", ReviewKeep, x.max); !errors.Is(err, access.ErrSelfApproval) {
		t.Errorf("an administrator about themselves: %v", err)
	}
	if err := x.s.DecideReview(t.Context(), review, review, ReviewKeep, x.john, today, begin); !errors.Is(err, ErrNoReview) {
		t.Errorf("an access that is not in the review, for somebody else: %v", err)
	}
	if err := x.s.DecideReview(t.Context(), x.application, x.access["john"], ReviewKeep, x.ida, today, begin); !errors.Is(err, ErrNoReview) {
		t.Errorf("no such review: %v", err)
	}
	if after := list(t, x.db, reviewState); after != before {
		t.Errorf("state = %s, want %s", after, before)
	}
	for who, id := range map[string]string{"john": x.john, "nobody": x.application} {
		if got, err := x.s.Reviews(t.Context(), id, false, today); err != nil || len(got) != 0 {
			t.Errorf("%s sees %+v, %v", who, got, err)
		}
		if _, err := x.s.ReviewOf(t.Context(), id, false, review, today); !errors.Is(err, ErrNoReview) {
			t.Errorf("%s opens it: %v", who, err)
		}
	}
}

func TestKeepAndRemove(t *testing.T) {
	x := reviewed(t)
	review := x.begin(t)
	x.want(t, reviewTold, "review ida;review jane") // Jane because of the access of the owner.
	if err := x.decide(t, review, "john", ReviewKeep, x.ida); err != nil {
		t.Fatal(err)
	}
	if err := x.decide(t, review, "max", ReviewRemove, x.ida); err != nil {
		t.Fatal(err)
	}
	x.want(t, reviewState, "1 0 1 1 1 1")
	for _, name := range []string{"john", "max"} {
		if err := x.decide(t, review, name, ReviewRemove, x.jane); !errors.Is(err, ErrReviewDecided) {
			t.Errorf("%s a second time: %v", name, err)
		}
	}
	got, err := x.s.ReviewOf(t.Context(), x.ida, false, review, today)
	if err != nil || len(got.Items) != 3 || got.Owner.ID != x.ida || !got.LastDay.Equal(day(access.ReviewDays)) {
		t.Fatalf("review = %+v, %v", got, err)
	}
	for i, want := range []string{"Ida Third ", "John Roe keep", "Max Other remove"} {
		if item := got.Items[i]; !strings.HasPrefix(want, item.Person.DisplayName) || !strings.HasSuffix(want, " "+item.Result) {
			t.Errorf("row %d = %+v, want %s", i, item, want)
		}
	}
	// With the last decision the review is closed.
	if err := x.decide(t, review, "ida", ReviewKeep, x.jane); err != nil {
		t.Fatal(err)
	}
	x.want(t, reviewState, "0 1 2 1 1 1")
	x.want(t, reviewLog, "application.review_begun t;access.confirmed t;access.ended t review;access.confirmed t;application.review_closed f")
	x.want(t, "select end_reason from assignment where id = '"+x.access["max"]+"'", "review")
	if open, err := x.s.Reviews(t.Context(), x.ida, false, today); err != nil || len(open) != 0 {
		t.Errorf("open = %+v, %v", open, err)
	}
	if got, err := x.s.ReviewOf(t.Context(), x.ida, false, review, today); err != nil || !got.Closed {
		t.Errorf("the closed review = %+v, %v", got, err)
	}
}

func TestTheLogNamesForWhomSomebodyDecides(t *testing.T) {
	x := reviewed(t)
	review := x.begin(t)
	if err := x.s.SetDeputy(t.Context(), x.ida, x.max, today, day(5), today, begin); err != nil {
		t.Fatal(err)
	}
	if err := x.decide(t, review, "max", ReviewKeep, x.max); !errors.Is(err, access.ErrSelfApproval) {
		t.Errorf("the deputy about themselves: %v", err)
	}
	if err := x.decide(t, review, "john", ReviewKeep, x.max); err != nil {
		t.Errorf("the deputy: %v", err)
	}
	if err := x.decide(t, review, "max", ReviewRemove, x.jane); err != nil {
		t.Errorf("the administrator: %v", err)
	}
	x.want(t, "select concat_ws(' ', action, actor_id, after->>'in_place_of') from audit_event where action in ('access.confirmed', 'access.ended') order by sequence",
		"access.confirmed "+x.max+" "+x.ida+";access.ended "+x.jane+" "+x.ida)
}

func TestWhatNobodyConfirmsEnds(t *testing.T) {
	x := reviewed(t)
	change(t, x.db, "update assignment set valid_until = $1", day(200))
	review := x.begin(t)
	change(t, x.db, "delete from river_job")
	if err := x.decide(t, review, "john", ReviewKeep, x.ida); err != nil {
		t.Fatal(err)
	}
	x.advance(t, 6)
	x.want(t, reviewTold, "")
	for range 2 {
		x.advance(t, 7)
	}
	x.want(t, reviewTold, "review_reminder ida;review_reminder jane")
	change(t, x.db, "delete from river_job")
	for range 2 {
		x.advance(t, 18)
	}
	x.want(t, reviewTold, "review_warning ida;review_warning jane")
	change(t, x.db, "delete from river_job")
	x.advance(t, 21)
	x.want(t, reviewState, "1 0 1 0 0 0")
	for range 2 {
		x.advance(t, 22)
	}
	x.want(t, reviewState, "0 1 1 2 2 2")
	x.want(t, reviewLog, "application.review_begun t;access.confirmed t;access.ended f review;access.ended f review;application.review_closed f")
	x.want(t, "select count(*)::text from review_item where result = 'remove' and reviewer_id is null", "2")
}

func TestNothingEndsWithoutAWarning(t *testing.T) {
	x := reviewed(t)
	change(t, x.db, "update assignment set valid_until = $1", day(200))
	x.begin(t)
	change(t, x.db, "delete from river_job")
	// The portal was off for weeks.
	x.advance(t, 60)
	x.want(t, reviewState, "1 0 0 0 0 0")
	x.want(t, reviewTold, "review_warning ida;review_warning jane")
	x.want(t, "select due_on::text from review", day(63).Format(time.DateOnly))
	x.advance(t, 63)
	x.want(t, reviewState, "1 0 0 0 0 0")
	x.advance(t, 64)
	x.want(t, reviewState, "0 1 0 3 3 3")
}

func TestAccessThatEndsDuringAReviewNeedsNoDecision(t *testing.T) {
	x := reviewed(t)
	review := x.begin(t)
	for _, name := range []string{"john", "max"} {
		change(t, x.db, "update assignment set ended_at = now(), end_reason = 'expired' where id = $1", x.access[name])
	}
	if err := x.decide(t, review, "john", ReviewKeep, x.ida); !errors.Is(err, ErrNoReview) && !errors.Is(err, ErrReviewDecided) {
		t.Errorf("an access that has ended: %v", err)
	}
	if got, err := x.s.ReviewOf(t.Context(), x.jane, true, review, today); err != nil || len(got.Items) != 1 {
		t.Errorf("review = %+v, %v", got, err)
	}
	if err := x.decide(t, review, "ida", ReviewKeep, x.jane); err != nil {
		t.Fatal(err)
	}
	x.want(t, reviewState, "0 1 1 0 2 0")

	// If everything ends by itself, nobody has to close it.
	review = x.begin(t)
	change(t, x.db, "update assignment set ended_at = now(), end_reason = 'expired' where ended_at is null")
	x.advance(t, 1)
	x.want(t, "select (closed_at is not null)::text from review where id = '"+review+"'", "true")
}

func TestTheScheduleOfReviews(t *testing.T) {
	x := reviewed(t)
	change(t, x.db, "update assignment set valid_until = $1", day(900))
	next := "select coalesce(next_review_on::text, 'never') from application"
	x.want(t, next, "never")
	x.advance(t, 400)
	x.want(t, "select count(*)::text from review", "0")

	settings := applicationOf(t, x.s, x.application)
	set := func(months *int32, on time.Time) {
		t.Helper()
		now := applicationOf(t, x.s, x.application)
		if err := x.s.EditApplication(t.Context(), x.application, now.Version, ApplicationSettings{
			Name: settings.Name, Description: settings.Description, URL: settings.URL, OwnerID: &x.ida, RedirectURIs: settings.RedirectURIs,
			PKCE: settings.PKCE, SignatureAlgorithm: settings.SignatureAlgorithm, ReviewMonths: months, Today: on,
		}, x.jane, begin); err != nil {
			t.Fatal(err)
		}
	}
	set(new(int32(3)), today)
	set(new(int32(3)), day(10)) // Nothing new, so the day stays.
	first := today.AddDate(0, 3, 0)
	version := applicationOf(t, x.s, x.application).Version
	x.want(t, next, first.Format(time.DateOnly))
	x.want(t, "select concat_ws(' ', before->>'review_months', after->>'review_months') from audit_event where after ? 'review_months' and action = 'application.changed'", "3")
	advance := func(on time.Time) {
		t.Helper()
		if err := x.s.AdvanceReviews(t.Context(), on, begin); err != nil {
			t.Fatal(err)
		}
	}
	advance(first.AddDate(0, 0, -1))
	x.want(t, "select count(*)::text from review", "0")
	for range 2 {
		advance(first)
	}
	x.want(t, "select count(*)::text from review", "1")
	x.want(t, next, first.AddDate(0, 3, 0).Format(time.DateOnly))
	x.want(t, reviewLog, "application.review_begun f")
	got := applicationOf(t, x.s, x.application)
	if got.OpenReview == nil || !got.ReviewUntil.Equal(first.AddDate(0, 0, access.ReviewDays)) || *got.ReviewMonths != 3 {
		t.Errorf("application = %+v", got)
	}
	if !got.Version.Equal(version) {
		t.Error("the application has another version, so the sign-in engine is told for nothing")
	}
	set(nil, today)
	x.want(t, next, "never")
}

func TestReviewsThatCannotBegin(t *testing.T) {
	x := reviewed(t)
	begins := func(id string) error { return x.s.BeginReview(t.Context(), id, x.jane, today, begin) }
	if err := begins(x.ida); !errors.Is(err, ErrNoApplication) {
		t.Errorf("no such application: %v", err)
	}
	change(t, x.db, "update application set status = 'retired', review_months = 3, next_review_on = $1", today)
	if err := begins(x.application); !errors.Is(err, ErrNothingToReview) {
		t.Errorf("a retired application: %v", err)
	}
	x.advance(t, 1)
	x.want(t, "select count(*)::text from review", "0")
	change(t, x.db, "update application set status = 'active'")
	x.begin(t)
	if err := begins(x.application); !errors.Is(err, ErrReviewOpen) {
		t.Errorf("a second one: %v", err)
	}
	x.want(t, "select count(*)::text from review", "1")

	// Without anybody who has access the schedule goes on.
	change(t, x.db, "update review set closed_at = now()")
	change(t, x.db, "update assignment set ended_at = now(), end_reason = 'expired'")
	if err := begins(x.application); !errors.Is(err, ErrNothingToReview) {
		t.Errorf("nobody has access: %v", err)
	}
	change(t, x.db, "update application set next_review_on = $1", today)
	x.advance(t, 0)
	x.want(t, "select count(*)::text from review", "1")
	x.want(t, "select next_review_on::text from application", today.AddDate(0, 3, 0).Format(time.DateOnly))
}

func TestAReviewDecisionIsOneTransaction(t *testing.T) {
	for _, broken := range []string{"work_item", "river_job", "audit_event"} {
		x := reviewed(t)
		review := x.begin(t)
		before := list(t, x.db, reviewState)
		change(t, x.db, "revoke insert on "+broken+" from gopura_app")
		if err := x.decide(t, review, "john", ReviewRemove, x.ida); err == nil {
			t.Errorf("without %s it works", broken)
		}
		if after := list(t, x.db, reviewState); after != before {
			t.Errorf("without %s: %s, want %s", broken, after, before)
		}
	}
}

func TestTwoReviewDecisionsAtTheSameTime(t *testing.T) {
	x := reviewed(t)
	review := x.begin(t)
	change(t, x.db, "update review set due_on = $1, warned_at = now()", today)
	var wait sync.WaitGroup
	errs := make([]error, 9)
	for i := range errs {
		wait.Go(func() {
			switch i % 3 {
			case 0:
				errs[i] = x.decide(t, review, "john", ReviewKeep, x.ida)
			case 1:
				errs[i] = x.decide(t, review, "john", ReviewRemove, x.jane)
			default:
				if err := x.s.AdvanceReviews(t.Context(), day(1), begin); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wait.Wait()
	worked := 0
	for i, err := range errs {
		if i%3 == 2 {
			continue
		}
		if err == nil {
			worked++
		} else if !errors.Is(err, ErrReviewDecided) {
			t.Error(err)
		}
	}
	if worked > 1 {
		t.Errorf("%d decisions about the same access", worked)
	}
	x.want(t, "select (count(*) filter (where action = 'access.ended') + count(*) filter (where action = 'access.confirmed'))::text from audit_event", "3")
}

func TestAReviewMessageThatIsNoLongerNeeded(t *testing.T) {
	x := reviewed(t)
	review := x.begin(t)
	change(t, x.db, "update person set email = username || '@example.org', locale = 'hu'")
	needed := func(person string) bool {
		t.Helper()
		notice, needed, err := x.s.ReviewNotice(t.Context(), ReviewNoticeJob{Notice: NoticeReview, ReviewID: review, PersonID: person}, today)
		if err != nil {
			t.Fatal(err)
		}
		if needed && (notice.Email == "" || notice.Language != "hu" || notice.Review.ApplicationName["en"] != "Wiki") {
			t.Errorf("notice = %+v", notice)
		}
		return needed
	}
	if !needed(x.ida) || !needed(x.jane) || needed(x.john) {
		t.Error("only the owner and the administrator are told")
	}
	for _, name := range []string{"john", "max"} {
		if err := x.decide(t, review, name, ReviewKeep, x.ida); err != nil {
			t.Fatal(err)
		}
	}
	if needed(x.ida) || !needed(x.jane) {
		t.Error("only the access of the owner is open, and that is not for the owner")
	}
	change(t, x.db, "update review set closed_at = now()")
	if needed(x.jane) {
		t.Error("the review is closed")
	}
}

func TestTheAccessOfTheOnlyAdministratorStays(t *testing.T) {
	x := reviewed(t)
	change(t, x.db, "update application set owner_id = $1", x.jane)
	x.access["jane"] = x.give(t, x.jane)
	change(t, x.db, "update assignment set valid_until = $1", day(200))
	review := x.begin(t)
	// Nobody can confirm it, and nobody is warned.
	if err := x.decide(t, review, "jane", ReviewKeep, x.jane); !errors.Is(err, access.ErrSelfApproval) {
		t.Errorf("her own access: %v", err)
	}
	x.advance(t, 18)
	x.advance(t, 22)
	x.want(t, "select string_agg(person_id::text, ',') from assignment where ended_at is null", x.jane)
	x.want(t, "select concat_ws(' ', (select count(*) from review where closed_at is null), (select count(*) from review_item where result is null))", "0 1")

	// With another administrator, somebody could have.
	change(t, x.db, "insert into portal_role (person_id, role) values ($1, 'administrator')", x.max)
	x.begin(t)
	x.advance(t, 18)
	x.advance(t, 22)
	x.want(t, "select count(*)::text from assignment where ended_at is null", "0")
}

func TestManyAccessesEndInPortions(t *testing.T) {
	x := reviewed(t)
	for _, statement := range []string{
		`insert into person (keycloak_user_id, username, display_name, status) select 'many-' || n, 'many-' || n, 'Many ' || n, 'active' from generate_series(1, 120) n`,
		`insert into access_request (requester_id, subject_id, role_id, reason, valid_until, status, closed_at)
			select p.id, p.id, g.role_id, 'x', g.valid_until, 'approved', now() from person p, (select * from assignment order by id limit 1) g where p.username like 'many-%'`,
		`insert into assignment (person_id, role_id, request_id, valid_from, valid_until)
			select r.subject_id, r.role_id, r.id, now(), r.valid_until from access_request r join person p on p.id = r.subject_id where p.username like 'many-%'`,
	} {
		change(t, x.db, statement)
	}
	change(t, x.db, "update assignment set valid_until = $1", day(200))
	x.begin(t)
	x.advance(t, 18)
	x.advance(t, 22)
	x.want(t, reviewState, "0 1 0 123 123 123")
}

// Whoever leaves while an access is being confirmed has no access afterwards, and the log does not say otherwise.
func TestADecisionWhileTheAccessEnds(t *testing.T) {
	for name, end := range map[string]func(team) error{
		"expired": func(x team) error { return x.s.Expire(t.Context(), day(300), begin) },
		"left":    func(x team) error { return x.s.SetActive(t.Context(), x.john, false, x.jane, begin) },
	} {
		t.Run(name, func(t *testing.T) {
			x := reviewed(t)
			review := x.begin(t)
			var both sync.WaitGroup
			var decided, ended error
			both.Go(func() { decided = x.decide(t, review, "john", ReviewKeep, x.ida) })
			both.Go(func() { ended = end(x) })
			both.Wait()
			if ended != nil || decided != nil && !errors.Is(decided, ErrReviewDecided) && !errors.Is(decided, ErrNoReview) {
				t.Fatalf("decided: %v, ended: %v", decided, ended)
			}
			x.want(t, "select count(*)::text from assignment where ended_at is null and person_id = '"+x.john+"'", "0")
			x.want(t, `select count(*)::text from audit_event c join audit_event e on e.object_id = c.object_id and e.action = 'access.ended'
				where c.action = 'access.confirmed' and c.sequence > e.sequence`, "0")
		})
	}
}
