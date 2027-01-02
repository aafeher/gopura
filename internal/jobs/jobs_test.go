package jobs

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/audit"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
	"github.com/aafeher/gopura/internal/store/storetest"
)

// fakeEngine remembers who may sign in, and fails as often as it is told to.
type fakeEngine struct {
	mu       sync.Mutex
	enabled  map[string]bool
	calls    int
	failures []error
	meantime func()
	found    string
	lost     error
	// Set up so far.
	applications []keycloak.Application
	joined, left []string
	taken        []string
	held         []keycloak.Held
	heldFails    error
}

func (f *fakeEngine) JoinRole(ctx context.Context, userID, applicationKey string, role keycloak.Role) error {
	return f.move(ctx, &f.joined, userID+" "+applicationKey+" "+role.ID+" "+role.Key)
}

func (f *fakeEngine) LeaveRole(ctx context.Context, userID, applicationKey string, role keycloak.Role) error {
	return f.move(ctx, &f.left, userID+" "+applicationKey+" "+role.ID+" "+role.Key)
}

func (f *fakeEngine) Held(_ context.Context, expected, applications []string) ([]keycloak.Held, int, error) {
	return f.held, len(expected) + len(applications), f.heldFails
}

func (f *fakeEngine) TakeRole(ctx context.Context, userID, applicationID string, role keycloak.Role, known bool) error {
	return f.move(ctx, &f.taken, fmt.Sprint(userID, " ", applicationID, " ", role.Key, " ", role.ID, " ", known))
}

func (f *fakeEngine) move(ctx context.Context, moves *[]string, who string) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("it could take forever")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.failures) > 0 {
		err := f.failures[0]
		f.failures = f.failures[1:]
		return err
	}
	*moves = append(*moves, who)
	return nil
}

func (f *fakeEngine) SetUpApplication(ctx context.Context, application keycloak.Application) (client string, groups map[string]string, err error) {
	if _, ok := ctx.Deadline(); !ok {
		return "", nil, errors.New("it could take forever")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if len(f.failures) > 0 {
		err := f.failures[0]
		f.failures = f.failures[1:]
		return "", nil, err
	}
	f.applications = append(f.applications, application)
	if meantime := f.meantime; meantime != nil {
		f.meantime = nil
		meantime()
	}
	groups = map[string]string{}
	for _, role := range application.Roles {
		groups[role.ID] = "group-" + role.Key
	}
	return "client-" + application.Key, groups, nil
}

func (f *fakeEngine) FindAccount(context.Context, string, string) (string, error) {
	if f.found == "" {
		return "", cmp.Or(f.lost, keycloak.ErrNoAccount)
	}
	return f.found, nil
}

func (f *fakeEngine) SetEnabled(ctx context.Context, id string, enabled bool) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("it could take forever")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if meantime := f.meantime; meantime != nil {
		f.meantime = nil
		meantime()
	}
	if len(f.failures) > 0 {
		err := f.failures[0]
		f.failures = f.failures[1:]
		return err
	}
	f.enabled[id] = enabled
	return nil
}

func (f *fakeEngine) state(id string) (enabled, known bool, calls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	enabled, known = f.enabled[id]
	return enabled, known, f.calls
}

type locked struct {
	mu sync.Mutex
	bytes.Buffer
}

func (l *locked) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Buffer.Write(p)
}

func (l *locked) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Buffer.String()
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not in time: %s", what)
		}
	}
}

func signedIn(t *testing.T, db *store.Store, name string) string {
	t.Helper()
	err := db.StartSession(t.Context(), store.Person{KeycloakUserID: "engine-" + name, Username: name, Email: name + "@example.org"}, store.NewSession{
		Hash: store.TokenHash{name[0], name[1]}, KeycloakSessionID: name, TokensEncrypted: []byte("sealed"),
		SignedInAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	people, _, err := db.People(t.Context(), name, nil, 2)
	if err != nil || len(people) != 1 {
		t.Fatalf("People() = %v, %v", people, err)
	}
	return people[0].ID
}

func opened(t *testing.T) (storetest.Database, *store.Store) {
	t.Helper()
	base := storetest.New(t)
	if err := store.Migrate(t.Context(), base.Owner, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), base.App)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return base, db
}

// Nothing is lost if the engine is down while somebody adds an application.
func TestAnApplicationIsSetUpWhenTheEngineIsBack(t *testing.T) {
	t.Run("with OIDC", func(t *testing.T) { setUpLater(t, store.ConnectionOIDC, "") })
	t.Run("with SAML", func(t *testing.T) { setUpLater(t, store.ConnectionSAML, "https://wiki.test/metadata") })
}

func setUpLater(t *testing.T, connection, entityID string) {
	t.Helper()
	_, db := opened(t)
	admin := signedIn(t, db, "admin")
	texts := store.Texts{"en": "Wiki"}
	id, err := db.AddApplication(t.Context(), store.NewApplication{
		Key: "wiki", Connection: connection, ApplicationSettings: store.ApplicationSettings{
			Name: texts, EntityID: entityID, URL: "https://wiki.test/", RedirectURIs: []string{"https://wiki.test/callback"}, PKCE: true, SignatureAlgorithm: "ES256",
		},
		Roles: []store.NewRole{
			{Key: "viewer", RoleSettings: store.RoleSettings{Name: texts, Steps: []store.Step{{Kind: access.ApproverManager}}}},
			{Key: "editor", RoleSettings: store.RoleSettings{Name: texts, Steps: []store.Step{{Kind: access.ApproverManager}}}},
		},
	}, admin, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	application := func() store.ApplicationDetail {
		found, err := db.Application(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	before := application()
	if before.Ready {
		t.Error("the application is ready before anybody has set it up")
	}
	var log locked
	engine := &fakeEngine{failures: []error{errors.New("engine is down"), errors.New("engine is down")}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	wait, err := Start(ctx, slog.New(slog.NewTextHandler(&log, nil)), db, engine, &fakeMail{}, signer(t), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the application is ready", func() bool { return application().Ready })
	cancel()
	wait()
	want := []keycloak.Application{{
		ID: id, Key: "wiki", EntityID: entityID, Enabled: true, URL: "https://wiki.test/", RedirectURIs: []string{"https://wiki.test/callback"}, PKCE: true, SignatureAlgorithm: "ES256",
		Roles: []keycloak.Role{{ID: before.Roles[0].ID, Key: "viewer"}, {ID: before.Roles[1].ID, Key: "editor"}},
	}}
	if !reflect.DeepEqual(engine.applications, want) {
		t.Errorf("the engine got %+v, want %+v", engine.applications, want)
	}
	if after := application(); !after.Version.Equal(before.Version) {
		t.Error("setting it up made a new version, so whoever is editing it would be refused")
	}
	if !strings.Contains(log.String(), "engine is down") {
		t.Errorf("the log does not say why a job failed: %s", &log)
	}
}

// Nothing is lost if the engine is down at the moment of an approval.
func TestARoleIsPassedOnWhenTheEngineIsBack(t *testing.T) {
	base, db := opened(t)
	admin, anna := signedIn(t, db, "admin"), signedIn(t, db, "anna")
	id, err := db.AddApplication(t.Context(), store.NewApplication{
		Key: "wiki", ApplicationSettings: store.ApplicationSettings{
			Name: store.Texts{"en": "Wiki"}, URL: "https://wiki.test/", RedirectURIs: []string{"https://wiki.test/callback"}, SignatureAlgorithm: "ES256",
		},
		Roles: []store.NewRole{{Key: "viewer", RoleSettings: store.RoleSettings{
			Name: store.Texts{"en": "Reader"}, Requestable: true, Steps: []store.Step{{Kind: access.ApproverPerson, PersonID: &admin}},
		}}},
	}, admin, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	application, err := db.Application(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	role, today := application.Roles[0].ID, access.Today(time.Now(), time.UTC)
	request, err := db.AddAccessRequest(t.Context(), store.NewAccessRequest{SubjectID: anna, RoleID: role, Reason: "Work", LastDay: today}, anna, today, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Decide(t.Context(), store.Decision{RequestID: request, Step: 1, Approve: true}, admin, today, time.Now()); err != nil {
		t.Fatal(err)
	}
	ready := func() bool {
		held, err := db.AssignmentsOf(t.Context(), anna)
		if err != nil || len(held) != 1 {
			t.Fatalf("assignments = %+v, %v", held, err)
		}
		return held[0].Ready
	}
	if ready() {
		t.Error("ready before the engine knows it")
	}
	var log locked
	down := errors.New("engine is down")
	engine := &fakeEngine{failures: []error{down, down, keycloak.ErrNotSetUp}}
	sender := &fakeMail{failures: []error{errors.New("mail server is down")}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	wait, err := Start(ctx, slog.New(slog.NewTextHandler(&log, nil)), db, engine, sender, signer(t), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the role is passed on", ready)
	// The one for the administrator is no longer needed.
	eventually(t, "anna is told", func() bool { return len(sender.sent()) == 1 && sender.sent()[0].Text == "approved" })
	cancel()
	wait()

	// Days later the portal starts again, and the engine is down once more.
	if _, err := storetest.Connect(t, base.Owner).Exec(t.Context(), "update assignment set valid_until = $1", today.AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	engine.failures = []error{down}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	if wait, err = Start(ctx, slog.New(slog.DiscardHandler), db, engine, sender, signer(t), time.UTC); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the role is taken away", func() bool {
		engine.mu.Lock()
		defer engine.mu.Unlock()
		return len(engine.left) == 1
	})
	cancel()
	wait()
	if held, err := db.AssignmentsOf(t.Context(), anna); err != nil || len(held) != 0 {
		t.Errorf("assignments = %+v, %v", held, err)
	}
	if want := []string{"engine-anna wiki " + role + " viewer"}; !slices.Equal(engine.joined, want) {
		t.Errorf("joined %v, want %v", engine.joined, want)
	}
	if !strings.Contains(log.String(), "engine is down") {
		t.Errorf("the log does not say why a job failed: %s", &log)
	}
}

// fakeMemberships answers one after the other, and then always the same.
type fakeMemberships struct {
	answers []store.Membership
	settled []string
}

func (f *fakeMemberships) Membership(context.Context, string, string) (store.Membership, error) {
	answer := f.answers[0]
	if len(f.answers) > 1 {
		f.answers = f.answers[1:]
	}
	answer.KeycloakUserID, answer.ApplicationKey, answer.RoleKey = "engine-anna", "wiki", "viewer"
	return answer, nil
}

func (f *fakeMemberships) ArePassedOn(_ context.Context, items []string, _ time.Time) error {
	f.settled = append(f.settled, items...)
	return nil
}

func TestTheEngineKnowsWhoHasARole(t *testing.T) {
	const anna = "engine-anna wiki role viewer"
	known := func(assignment string, open ...string) store.Membership {
		return store.Membership{AssignmentID: assignment, OpenItems: open}
	}
	for name, test := range map[string]struct {
		answers               []store.Membership
		failure               error
		joined, left, settled []string
		fails                 bool
	}{
		"somebody has it": {answers: []store.Membership{known("1", "add 1")}, joined: []string{anna}, settled: []string{"add 1"}},
		"it has ended":    {answers: []store.Membership{known("", "remove 1")}, left: []string{anna}, settled: []string{"remove 1"}},
		"it has ended, and somebody has it again":      {answers: []store.Membership{known("2", "remove 1", "add 2")}, joined: []string{anna}, settled: []string{"remove 1", "add 2"}},
		"it ends while somebody joins":                 {answers: []store.Membership{known("1", "add 1"), known("", "add 1", "remove 1")}, joined: []string{anna}, left: []string{anna}, settled: []string{"add 1", "remove 1"}},
		"another job was faster to take it":            {answers: []store.Membership{known("1", "add 1"), known("")}, joined: []string{anna}, left: []string{anna}},
		"an attempt to join was cut off, and it ended": {answers: []store.Membership{known("")}, left: []string{anna}},
		"somebody gets it again while it is taken":     {answers: []store.Membership{known("", "remove 1"), known("2", "remove 1", "add 2")}, joined: []string{anna}, left: []string{anna}, settled: []string{"remove 1", "add 2"}},
		"something new comes up meanwhile":             {answers: []store.Membership{known("", "remove 1"), known("", "remove 1", "remove 2")}, left: []string{anna}, settled: []string{"remove 1"}},
		"nobody has an account to leave with":          {answers: []store.Membership{known("", "remove 1")}, failure: keycloak.ErrNoAccount, settled: []string{"remove 1"}},
		"the engine is down when it ends":              {answers: []store.Membership{known("", "remove 1")}, failure: errors.New("engine is down"), fails: true},
		"nobody has an account to join with":           {answers: []store.Membership{known("1", "add 1")}, failure: keycloak.ErrNoAccount, fails: true},
	} {
		engine, memberships := &fakeEngine{}, &fakeMemberships{answers: test.answers}
		if test.failure != nil {
			engine.failures = []error{test.failure}
		}
		w := &membershipWorker{logger: slog.New(slog.DiscardHandler), memberships: memberships, engine: engine}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		err := w.passOn(ctx, store.MembershipJob{PersonID: "anna", RoleID: "role"})
		cancel()
		if (err != nil) != test.fails || !slices.Equal(engine.joined, test.joined) || !slices.Equal(engine.left, test.left) || !slices.Equal(memberships.settled, test.settled) {
			t.Errorf("%s: joined %q, left %q, noted %q, %v", name, engine.joined, engine.left, memberships.settled, err)
		}
	}
}

// The whole queue, with the rights that the portal has.
func TestAJobWaitsForTheEngine(t *testing.T) {
	base, db := opened(t)
	admin, john := signedIn(t, db, "admin"), signedIn(t, db, "john")
	owner := storetest.Connect(t, base.Owner)
	if _, err := owner.Exec(t.Context(), "insert into portal_role (person_id, role) values ($1, 'administrator')", admin); err != nil {
		t.Fatal(err)
	}

	// Nobody does the job yet: it must not get lost.
	if err := db.SetActive(t.Context(), john, false, admin, time.Now()); err != nil {
		t.Fatal(err)
	}
	var log locked
	engine := &fakeEngine{enabled: map[string]bool{}, failures: []error{errors.New("engine is down")}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	wait, err := Start(ctx, slog.New(slog.NewTextHandler(&log, nil)), db, engine, &fakeMail{}, signer(t), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "John is disabled, after a failure", func() bool {
		enabled, known, calls := engine.state("engine-john")
		return known && !enabled && calls == 2
	})
	if err := db.SetActive(t.Context(), john, true, admin, time.Now()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "John is enabled again", func() bool { enabled, _, _ := engine.state("engine-john"); return enabled })
	eventually(t, "both jobs are done", func() bool {
		var open int
		if err := owner.QueryRow(t.Context(), "select count(*) from river_job where state <> 'completed'").Scan(&open); err != nil {
			t.Fatal(err)
		}
		return open == 0
	})
	cancel()
	wait()
	if strings.Contains(log.String(), "permission denied") || strings.Contains(log.String(), "must be owner") {
		t.Errorf("the queue needs more rights: %s", &log)
	}
	if !strings.Contains(log.String(), "engine is down") {
		t.Errorf("the log does not say why a job failed: %s", &log)
	}
	if strings.Contains(log.String(), "john") {
		t.Errorf("the log contains personal data: %s", &log)
	}
}

// fakePeople holds one person.
type fakePeople struct {
	person store.PersonDetail
	err    error
}

func (f *fakePeople) Person(ctx context.Context, _ string) (store.PersonDetail, error) {
	return f.person, cmp.Or(f.err, ctx.Err())
}

func (f *fakePeople) ChangeAccount(_ context.Context, _, _, next, _ string, _ time.Time) error {
	if f.person.FamilyName != nil { // Somebody who has signed in.
		return store.ErrPersonChanged
	}
	f.person.KeycloakUserID = next
	return store.ErrLeft
}

func work(t *testing.T, people *fakePeople, engine *fakeEngine) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	w := &accountWorker{logger: slog.New(slog.DiscardHandler), people: people, engine: engine}
	return w.Work(ctx, &river.Job[store.AccountJob]{JobRow: &rivertype.JobRow{Attempt: 1}, Args: store.AccountJob{PersonID: "one"}})
}

func personWith(status, account string) store.PersonDetail {
	return store.PersonDetail{PersonEntry: store.PersonEntry{ID: "one", Status: status}, KeycloakUserID: account}
}

func TestOnlyWhoeverHasLeftIsDisabled(t *testing.T) {
	for status, want := range map[string]bool{"left": false, "active": true, "invited": true} {
		engine := &fakeEngine{enabled: map[string]bool{}}
		if err := work(t, &fakePeople{person: personWith(status, "a")}, engine); err != nil || engine.enabled["a"] != want {
			t.Errorf("%s: enabled %v, %v, want %v", status, engine.enabled["a"], err, want)
		}
	}
}

// Another job passed on the newer state while this one was about to write the older one.
func TestTheNewestStateWins(t *testing.T) {
	people := &fakePeople{person: personWith("left", "a")}
	engine := &fakeEngine{enabled: map[string]bool{}, meantime: func() { people.person = personWith("active", "a") }}
	if err := work(t, people, engine); err != nil || !engine.enabled["a"] {
		t.Errorf("enabled %v, %v, want the newer state", engine.enabled, err)
	}
	people.person = personWith("left", "a")
	engine.meantime = func() { people.person = personWith("left", "b") }
	engine.enabled["b"] = true
	if err := work(t, people, engine); err != nil || engine.enabled["b"] {
		t.Errorf("enabled %v, %v, want the newer account disabled", engine.enabled, err)
	}
}

func TestWhichFailuresAreRepeated(t *testing.T) {
	down := errors.New("down")
	one := &fakePeople{person: personWith("left", "a")}
	if err := work(t, one, &fakeEngine{enabled: map[string]bool{}, failures: []error{down}}); !errors.Is(err, down) {
		t.Errorf("the engine is down: %v", err)
	}
	if err := work(t, &fakePeople{err: down}, &fakeEngine{}); !errors.Is(err, down) {
		t.Errorf("the database is down: %v", err)
	}
	// It went down while looking for an account that nobody noted.
	engine := &fakeEngine{enabled: map[string]bool{}, failures: []error{keycloak.ErrNoAccount}, lost: down}
	if err := work(t, one, engine); !errors.Is(err, down) {
		t.Errorf("the search failed: %v", err)
	}
	// Repeating would not bring it back.
	if err := work(t, one, &fakeEngine{enabled: map[string]bool{}, failures: []error{keycloak.ErrNoAccount}}); err != nil {
		t.Errorf("no account: %v", err)
	}
}

// Sending an invitation again stopped after the new account was there.
func TestAnAccountThatNobodyNotedIsDisabledToo(t *testing.T) {
	people := &fakePeople{person: personWith("left", "gone")}
	engine := &fakeEngine{enabled: map[string]bool{"new": true}, failures: []error{keycloak.ErrNoAccount}, found: "new"}
	if err := work(t, people, engine); err != nil || engine.enabled["new"] {
		t.Errorf("enabled %v, %v, want the new account disabled", engine.enabled, err)
	}
	// Another person has the user name by now.
	name := "Roe"
	people.person = personWith("left", "gone")
	people.person.FamilyName = &name
	engine = &fakeEngine{enabled: map[string]bool{"new": true}, failures: []error{keycloak.ErrNoAccount}, found: "new"}
	if err := work(t, people, engine); err != nil || !engine.enabled["new"] {
		t.Errorf("enabled %v, %v, want the account of somebody else untouched", engine.enabled, err)
	}
}

// While an administrator sends an invitation again, the new account is there before it is noted. If the job noted it, the
// administrator would be refused, and no mail would go out.
func TestTheAccountOfSomebodyInvitedIsNotedByWhoeverSendsTheInvitation(t *testing.T) {
	people := &fakePeople{person: personWith("invited", "gone")}
	engine := &fakeEngine{enabled: map[string]bool{}, failures: []error{keycloak.ErrNoAccount}, found: "new"}
	if err := work(t, people, engine); err != nil || people.person.KeycloakUserID != "gone" {
		t.Errorf("the job noted the account %q, %v", people.person.KeycloakUserID, err)
	}
}

func TestThePausesStayShort(t *testing.T) {
	for attempt, want := range map[int]time.Duration{0: time.Second, 1: time.Second, 4: 8 * time.Second, 10: longestPause, 32767: longestPause} {
		if got := pauseAfter(attempt); got != want {
			t.Errorf("pauseAfter(%d) = %s, want %s", attempt, got, want)
		}
	}
	next := (&accountWorker{}).NextRetry(&river.Job[store.AccountJob]{JobRow: &rivertype.JobRow{Attempt: 10}})
	if pause := time.Until(next); pause < longestPause-time.Minute || pause > longestPause {
		t.Errorf("the queue waits %s after the tenth attempt, want %s", pause, longestPause)
	}
}

// fakeApplications holds one application.
type fakeApplications struct {
	application store.ApplicationDetail
	noted       []time.Time
	uncertain   bool
	err         error
}

func (f *fakeApplications) Application(context.Context, string) (store.ApplicationDetail, error) {
	return f.application, nil
}

func (f *fakeApplications) ApplicationIsUncertain(ctx context.Context, _ string) error {
	f.uncertain = ctx.Err() == nil
	return nil
}

func (f *fakeApplications) ApplicationIsSetUp(_ context.Context, _ string, version time.Time, _ string, _ map[string]string) error {
	f.noted = append(f.noted, version)
	return f.err
}

// Somebody retired the application while this job was setting it up, and the job for that was faster.
func TestTheNewestVersionOfAnApplicationWins(t *testing.T) {
	first, second := time.Unix(1, 0), time.Unix(2, 0)
	with := func(status string, version time.Time) store.ApplicationDetail {
		return store.ApplicationDetail{ApplicationEntry: store.ApplicationEntry{ID: "one", Key: "wiki", Status: status}, Version: version}
	}
	applications := &fakeApplications{application: with("active", first)}
	engine := &fakeEngine{meantime: func() { applications.application = with("retired", second) }}
	w := &applicationWorker{logger: slog.New(slog.DiscardHandler), applications: applications, engine: engine}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := w.setUp(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if got := engine.applications; len(got) != 2 || !got[0].Enabled || got[1].Enabled {
		t.Errorf("the engine got %+v, want it disabled in the end", got)
	}
	if !slices.Equal(applications.noted, []time.Time{first, second}) {
		t.Errorf("noted = %v", applications.noted)
	}
	applications.err = errors.New("the database is down")
	if err := w.setUp(ctx, "one"); !errors.Is(err, applications.err) {
		t.Errorf("without the database: %v", err)
	}
	// It stopped halfway, because its time was up. Another job may have noted a version that is overwritten by now.
	cancel()
	engine.failures = []error{context.Canceled}
	if err := w.setUp(ctx, "one"); !errors.Is(err, context.Canceled) || !applications.uncertain {
		t.Errorf("%v, uncertain: %v", err, applications.uncertain)
	}
}

func signer(t *testing.T) *audit.Signer {
	t.Helper()
	s, err := audit.NewSigner(strings.Repeat("5e", 32))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// fakeLog has entries up to an end.
type fakeLog struct {
	end    audit.End
	broken error
	last   audit.Checkpoint
}

func (f *fakeLog) CheckLog(_ context.Context, checkpoint func(audit.Checkpoint) error, _ func(audit.End) error) (audit.End, error) {
	if f.last.Position > 0 {
		if err := checkpoint(f.last); err != nil {
			return audit.End{}, err
		}
	}
	return f.end, f.broken
}

func (f *fakeLog) AddCheckpoint(_ context.Context, c audit.Checkpoint) error {
	f.last = c
	return nil
}

func TestOnlyALogThatIsIntactIsSigned(t *testing.T) {
	end := func(position int64) audit.End { return audit.End{Position: position, Hash: make([]byte, 32)} }
	own := signer(t)
	forged := own.Sign(end(3), time.Now())
	forged.Position = 2
	other, err := audit.NewSigner(strings.Repeat("77", 32))
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		log    fakeLog
		signed int64
		says   string
	}{
		"nothing yet":         {},
		"the first entries":   {log: fakeLog{end: end(3)}, signed: 3, says: "previous=0"},
		"new entries":         {log: fakeLog{last: own.Sign(end(3), time.Now()), end: end(5)}, signed: 5, says: "position=5"},
		"nothing new":         {log: fakeLog{last: own.Sign(end(3), time.Now()), end: end(3)}, signed: 3},
		"a changed entry":     {log: fakeLog{last: own.Sign(end(3), time.Now()), broken: audit.ErrBroken}, signed: 3, says: "was changed"},
		"another key":         {log: fakeLog{last: other.Sign(end(3), time.Now()), end: end(3)}, signed: 3, says: "with another key"},
		"a forged checkpoint": {log: fakeLog{last: forged, end: end(5)}, signed: 2, says: "was changed"},
	} {
		var said strings.Builder
		w := &checkpointWorker{logger: slog.New(slog.NewTextHandler(&said, nil)), log: &test.log, signer: own}
		err := w.Work(t.Context(), &river.Job[store.CheckpointJob]{JobRow: &rivertype.JobRow{Attempt: 1}})
		// The queue keeps it, so that the portal knows what the last check has found.
		if broken := strings.Contains(test.says, "was changed"); broken != errors.Is(err, river.JobCancel(nil)) || !broken && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if test.log.last.Position != test.signed || (test.says == "") != (said.Len() == 0) || !strings.Contains(said.String(), test.says) {
			t.Errorf("%s: signed up to %d, log = %q", name, test.log.last.Position, said.String())
		}
	}
}

type fakeExpiry struct {
	done []string
	days []time.Time
	fail error
}

func (f *fakeExpiry) Leave(_ context.Context, today, _ time.Time) error {
	f.done, f.days = append(f.done, "leave"), append(f.days, today)
	return f.fail
}

func (f *fakeExpiry) Expire(_ context.Context, today, _ time.Time) error {
	f.done, f.days = append(f.done, "expire"), append(f.days, today)
	return nil
}

func TestAFailureWithLeaversDoesNotKeepExpiredAccess(t *testing.T) {
	expiry := &fakeExpiry{fail: errors.New("no")}
	w := &expiryWorker{logger: slog.New(slog.DiscardHandler), access: expiry, zone: time.UTC}
	err := w.Work(t.Context(), &river.Job[store.ExpiryJob]{JobRow: &rivertype.JobRow{Attempt: 1}})
	if !errors.Is(err, expiry.fail) || !slices.Equal(expiry.done, []string{"leave", "expire"}) || !expiry.days[0].Equal(expiry.days[1]) {
		t.Errorf("%v, done %v for %v", err, expiry.done, expiry.days)
	}
}
