package main

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
	"github.com/aafeher/gopura/internal/store/storetest"
)

// fakeEngine remembers what it was asked. It fails at the call with this number.
type fakeEngine struct {
	calls  int
	failAt int
	mails  []string
}

var errStopped = errors.New("stopped")

func (e *fakeEngine) call() error {
	e.calls++
	if e.calls == e.failAt {
		return errStopped
	}
	return nil
}

func (e *fakeEngine) AddPerson(_ context.Context, person keycloak.NewPerson) (string, bool, error) {
	return "account-of-" + person.Username, true, e.call()
}

func (e *fakeEngine) AddInvited(_ context.Context, person keycloak.NewPerson) (string, error) {
	return "account-of-" + person.Username, e.call()
}

func (e *fakeEngine) SendInvitation(_ context.Context, id string) error {
	err := e.call()
	if err == nil {
		e.mails = append(e.mails, id)
	}
	return err
}

func (e *fakeEngine) ClientSecret(context.Context, string, bool) (config.Secret, error) {
	return config.NewSecret("secret"), e.call()
}

// portal stands in for the running portal: it sets up every application.
func portal(t *testing.T, db *store.Store) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			entries, _ := db.Applications(ctx)
			for _, entry := range entries {
				if detail, err := db.Application(ctx, entry.ID); err == nil && !entry.Ready {
					_ = db.ApplicationIsSetUp(ctx, entry.ID, detail.Version, entry.ID, nil)
				}
			}
			time.Sleep(time.Millisecond)
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
}

func installed(t *testing.T) *store.Store {
	t.Helper()
	database := storetest.New(t)
	if err := store.Migrate(t.Context(), database.Owner, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), database.App)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.AddFirstAdministrator(t.Context(), store.Person{KeycloakUserID: "account-of-jane", Username: "jane"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	portal(t, db)
	return db
}

func check(t *testing.T, d demo) {
	t.Helper()
	for _, p := range people {
		found, err := d.find(t.Context(), p.username)
		if err != nil || found == nil {
			t.Fatalf("%s: %v, %v", p.username, found, err)
		}
		manager := ""
		if found.Manager != nil {
			manager = found.Manager.Username
		}
		if found.Status != p.status || manager != p.manager || found.DisplayName != p.given+" "+p.family {
			t.Errorf("%s is %s, reports to %q, and is called %s", p.username, found.Status, manager, found.DisplayName)
		}
	}
	entries, err := d.db.Applications(t.Context())
	if err != nil || len(entries) != len(d.applications()) {
		t.Fatalf("%d applications, %v", len(entries), err)
	}
	var wanted []string
	for _, a := range d.applications() {
		i := slices.IndexFunc(entries, func(entry store.ApplicationEntry) bool { return entry.Key == a.key })
		if i < 0 || (entries[i].Status == store.ApplicationRetired) != a.retired {
			t.Errorf("%s is missing, or has the wrong status", a.key)
		}
		for _, r := range a.roles {
			for _, one := range r.requests {
				wanted = append(wanted, one.by+" "+a.key+" "+r.en+" "+one.status)
			}
		}
	}
	slices.Sort(wanted)
	if got := requests(t, d); !slices.Equal(got, wanted) {
		t.Errorf("requests = %q, want %q", got, wanted)
	}
}

// requests returns who has asked for what, and what became of it.
func requests(t *testing.T, d demo) (all []string) {
	t.Helper()
	names := map[string]string{}
	entries, err := d.db.Applications(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		names[entry.ID] = entry.Key
	}
	for _, p := range people {
		person, err := d.find(t.Context(), p.username)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, requestsOf(t, d, person, names)...)
	}
	jane, err := d.find(t.Context(), administrator)
	if err != nil {
		t.Fatal(err)
	}
	all = append(all, requestsOf(t, d, jane, names)...)
	slices.Sort(all)
	return all
}

func requestsOf(t *testing.T, d demo, person *store.PersonDetail, names map[string]string) (all []string) {
	t.Helper()
	found, _, err := d.db.AccessRequestsOf(t.Context(), person.ID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range found {
		all = append(all, person.Username+" "+names[one.ApplicationID]+" "+one.RoleName["en"]+" "+one.Status)
	}
	return all
}

func begin(t *testing.T) (demo, *fakeEngine, string) {
	t.Helper()
	e := &fakeEngine{}
	d := demo{db: installed(t), engine: e, example: "http://localhost:9000", marker: filepath.Join(t.TempDir(), "marker"), pause: time.Millisecond}
	jane, err := d.find(t.Context(), administrator)
	if err != nil {
		t.Fatal(err)
	}
	return d, e, jane.ID
}

func fill(t *testing.T, d demo) {
	t.Helper()
	if _, err := d.fill(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestTheDemoDataGoesOnWhereItStopped(t *testing.T) {
	d, e, _ := begin(t)
	// Stopped at every place where the engine is asked, one after the other.
	for e.failAt = 1; ; e.failAt++ {
		e.calls = 0
		secret, err := d.fill(t.Context())
		if err == nil {
			if secret.Reveal() != "secret" {
				t.Error("the client secret is missing")
			}
			break
		}
		if !errors.Is(err, errStopped) || e.failAt > 100 {
			t.Fatal(err)
		}
	}
	check(t, d)
	david, err := d.find(t.Context(), "david")
	if err != nil || david.InvitedAt == nil || !slices.Equal(e.mails, []string{"account-of-david"}) {
		t.Errorf("david was invited at %v, with the e-mails %v: %v", david.InvitedAt, e.mails, err)
	}
}

func TestWhatADeveloperChangesStays(t *testing.T) {
	d, e, jane := begin(t)
	fill(t, d)
	check(t, d)
	for username, active := range map[string]bool{"martin": false, "eva": true} {
		found, err := d.find(t.Context(), username)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.db.SetActive(t.Context(), found.ID, active, jane, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	e.calls = 0
	fill(t, d)
	martin, _ := d.find(t.Context(), "martin")
	eva, _ := d.find(t.Context(), "eva")
	// Only the question for the client secret.
	if martin.Status != store.StatusLeft || eva.Status == store.StatusLeft || e.calls != 1 {
		t.Errorf("after the second start martin is %s, eva is %s, and the engine was asked %d times", martin.Status, eva.Status, e.calls)
	}

	// At another port the example application still works.
	d.example = "http://localhost:9100"
	fill(t, d)
	example, err := d.ready(t.Context(), exampleKey)
	if err != nil || example.URL != "http://localhost:9100/" || !slices.Equal(example.RedirectURIs, []string{"http://localhost:9100/callback"}) {
		t.Errorf("the example is at %s and %v, %v", example.URL, example.RedirectURIs, err)
	}
	if example.Owner == nil || example.Name["hu"] == "" || !example.PKCE {
		t.Errorf("the move has changed more than the address: %+v", example)
	}
}

func TestWhatWasThereBeforeStays(t *testing.T) {
	d, _, jane := begin(t)
	for _, username := range []string{"anna", "eva"} {
		if _, err := d.db.AddInvited(t.Context(), store.Invited{
			KeycloakUserID: "own-" + username, Username: username, Email: username + "@own.test", GivenName: "Own", FamilyName: "Person",
		}, jane, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{exampleKey, "wiki"} {
		if _, err := d.db.AddApplication(t.Context(), store.NewApplication{
			Key: key, ApplicationSettings: store.ApplicationSettings{
				Name: store.Texts{"en": "Own"}, URL: "https://own.test/", RedirectURIs: []string{"https://own.test/in"}, PKCE: true, SignatureAlgorithm: "ES256",
			}, Roles: []store.NewRole{{Key: "reader", RoleSettings: store.RoleSettings{Name: store.Texts{"en": "Own"}, Steps: []store.Step{{Kind: access.ApproverManager}}}}},
		}, jane, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	fill(t, d)
	for _, username := range []string{"anna", "eva"} {
		found, err := d.find(t.Context(), username)
		if err != nil || found.DisplayName != "Own Person" || *found.Email != username+"@own.test" || found.Status != store.StatusInvited || found.Manager != nil {
			t.Errorf("%s was changed: %+v, %v", username, found, err)
		}
	}
	wiki, err := d.ready(t.Context(), "wiki")
	if err != nil || wiki.URL != "https://own.test/" || len(wiki.Roles) != 1 || wiki.Status != store.ApplicationActive {
		t.Errorf("the wiki was changed: %+v, %v", wiki, err)
	}
	for _, request := range requests(t, d) {
		if strings.Contains(request, " wiki ") {
			t.Errorf("somebody has asked for a role in an application of the developer: %s", request)
		}
	}
}
