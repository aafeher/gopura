package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/keycloak"
	"github.com/aafeher/gopura/internal/store"
)

type engine interface {
	AddPerson(ctx context.Context, person keycloak.NewPerson) (id string, added bool, err error)
	AddInvited(ctx context.Context, person keycloak.NewPerson) (string, error)
	SendInvitation(ctx context.Context, id string) error
	ClientSecret(ctx context.Context, id string, renew bool) (config.Secret, error)
}

type demo struct {
	db       *store.Store
	engine   engine
	password config.Secret
	// example is the address of the example application, without a slash at the end.
	example string
	// marker is a file that exists once everything has been added.
	marker string
	// pause is the time between two looks at what the portal has done.
	pause time.Duration
}

// administrator is the first administrator of scripts/dev/portal.sh.
const administrator = "jane"

type person struct {
	username, given, family string
	manager                 string
	status                  string
}

const active = "active"

// Managers come before their people.
var people = []person{
	{"martin", "Martin", "Novák", administrator, active},
	{"anna", "Anna", "Kovács", "martin", active},
	{"ben", "Ben", "Miller", "martin", active},
	{"chloe", "Chloé", "Laurent", "martin", active},
	{"david", "Dávid", "Őry", "martin", store.StatusInvited},
	{"eva", "Éva", "Szabó", "", store.StatusLeft},
}

// The first of the applications.
const exampleKey = "demo"

type role struct {
	key    string
	en, hu string
	// requests are the ones for this role.
	requests []request
	// then decides after the manager. Without a name the manager decides alone.
	then string
}

// What became of a request. An open one waits for whoever has to decide.
const (
	open     = store.RequestPending
	approved = store.RequestApproved
	rejected = store.RequestRejected
)

type request struct {
	by, reason string
	// days is how long the access is for.
	days   int
	status string
}

type application struct {
	key         string
	name        store.Texts
	description store.Texts
	owner       string
	pkce        bool
	algorithm   string
	retired     bool
	// Without an address to return to, somebody sets the access up by hand.
	url, signInURL string
	roles          []role
}

func (d demo) applications() []application {
	return []application{
		{
			key: exampleKey, name: store.Texts{"en": "Example application", "hu": "Példaalkalmazás"},
			description: store.Texts{"en": "Shows who is signed in, and with which roles.", "hu": "Megmutatja, ki van belépve, és milyen szerepkörökkel."},
			owner:       "martin", pkce: true, algorithm: "ES256", url: d.example + "/", signInURL: d.example + "/callback",
			roles: []role{
				{"viewer", "Viewer", "Olvasó", []request{
					{administrator, "I look after it together with Martin.", 180, approved},
					{"anna", "To read the reports.", 180, approved},
					{"chloe", "I need the numbers of the last quarter for my talk.", 30, open},
				}, ""},
				{"editor", "Editor", "Szerkesztő", []request{{"ben", "I write the reports.", 180, approved}}, ""},
			},
		},
		{
			key: "wiki", name: store.Texts{"en": "Wiki"},
			description: store.Texts{"en": "Knowledge of all teams.", "hu": "Minden csapat tudása egy helyen."},
			owner:       "martin", pkce: true, algorithm: "ES256", url: "https://wiki.example.org/", signInURL: "https://wiki.example.org/callback",
			roles: []role{
				{"reader", "Reader", "Olvasó", []request{
					{"ben", "To look things up.", 5, approved},
					{"chloe", "To look things up.", 180, approved},
				}, ""},
				{"writer", "Writer", "Szerkesztő", []request{
					{"anna", "I keep the pages of our team up to date.", 90, approved},
					{"ben", "It could be useful one day.", 365, rejected},
				}, ""},
				{"administrator", "Administrator", "Adminisztrátor", []request{
					{"martin", "Somebody has to tidy up the old pages.", 14, open},
				}, ""},
			},
		},
		{
			// Too old for the safer settings.
			key: "timesheets", name: store.Texts{"en": "Time sheets", "hu": "Munkaidő-nyilvántartás"},
			algorithm: "RS256", url: "https://time.example.org/", signInURL: "https://time.example.org/login",
			roles: []role{{"user", "User", "Felhasználó", []request{
				{"chloe", "To enter my hours.", 365, approved},
				{"ben", "To enter my hours.", 365, open},
			}, administrator}},
		},
		{
			key: "archive", name: store.Texts{"en": "Archive", "hu": "Irattár"},
			description: store.Texts{"en": "Signed contracts. It knows no common sign-in.", "hu": "Aláírt szerződések. Nem ismeri a közös bejelentkezést."},
			owner:       "martin", algorithm: "ES256", url: "https://archive.example.org/",
			roles: []role{{"reader", "Reader", "Olvasó", []request{
				{"anna", "I look for the contracts of our suppliers.", 90, approved},
			}, ""}},
		},
		{
			key: "newsletter", name: store.Texts{"en": "Newsletter", "hu": "Hírlevél"}, retired: true,
			pkce: true, algorithm: "ES256", url: "https://news.example.org/", signInURL: "https://news.example.org/callback",
			roles: []role{{"author", "Author", "Szerző", nil, ""}},
		},
	}
}

// fill adds what is missing, and returns the client secret of the example application. If it stops halfway, the next call
// goes on. Once everything is there, it only corrects the address of the example, so whatever a developer changes stays.
func (d demo) fill(ctx context.Context) (config.Secret, error) {
	var actor string
	// The portal makes the first administrator as soon as the engine answers.
	if err := d.wait(ctx, "the first administrator", func() (bool, error) {
		found, err := d.find(ctx, administrator)
		if found != nil {
			actor = found.ID
		}
		return found != nil, err
	}); err != nil {
		return config.Secret{}, err
	}
	if _, err := os.Stat(d.marker); errors.Is(err, fs.ErrNotExist) {
		if err := d.add(ctx, actor); err != nil {
			return config.Secret{}, err
		}
		if err := os.WriteFile(d.marker, nil, 0o600); err != nil {
			return config.Secret{}, err
		}
	} else if err != nil {
		return config.Secret{}, err
	}
	example, err := d.ready(ctx, exampleKey)
	if err != nil {
		return config.Secret{}, err
	}
	// The environment may run at other ports than the last time.
	wanted := d.applications()[0]
	if example.URL != wanted.url || !slices.Contains(example.RedirectURIs, wanted.signInURL) {
		if err := d.move(ctx, example, wanted, actor); err != nil {
			return config.Secret{}, err
		}
	}
	return d.engine.ClientSecret(ctx, example.ID, false)
}

func (d demo) move(ctx context.Context, example store.ApplicationDetail, wanted application, actor string) error {
	settings := store.ApplicationSettings{
		Name: example.Name, Description: example.Description, URL: wanted.url, RedirectURIs: []string{wanted.signInURL},
		PKCE: example.PKCE, SignatureAlgorithm: example.SignatureAlgorithm,
	}
	if example.Owner != nil {
		settings.OwnerID = &example.Owner.ID
	}
	if err := d.db.EditApplication(ctx, example.ID, example.Version, settings, actor, time.Now()); err != nil {
		return err
	}
	_, err := d.ready(ctx, exampleKey)
	return err
}

func (d demo) add(ctx context.Context, actor string) error {
	for _, p := range people {
		if err := d.addPerson(ctx, p, actor); err != nil {
			return fmt.Errorf("add %s: %w", p.username, err)
		}
	}
	for _, a := range d.applications() {
		if err := d.addApplication(ctx, a, actor); err != nil {
			return fmt.Errorf("add %s: %w", a.key, err)
		}
	}
	return nil
}

// idOf returns the ID of somebody who can be a manager or an owner, or nil.
func (d demo) idOf(ctx context.Context, username string) (*string, error) {
	if username == "" {
		return nil, nil
	}
	found, err := d.find(ctx, username)
	if err != nil || found == nil || found.Status == store.StatusLeft {
		return nil, err
	}
	return &found.ID, nil
}

// find returns the person with exactly this user name, or nil.
func (d demo) find(ctx context.Context, username string) (*store.PersonDetail, error) {
	found, _, err := d.db.People(ctx, username, nil, 100)
	if err != nil {
		return nil, err
	}
	for _, entry := range found {
		if entry.Username == username {
			detail, err := d.db.Person(ctx, entry.ID)
			return &detail, err
		}
	}
	return nil, nil
}

func (d demo) addPerson(ctx context.Context, p person, actor string) error {
	found, err := d.find(ctx, p.username)
	if err != nil {
		return err
	}
	email := p.username + "@example.org"
	if found == nil {
		account := keycloak.NewPerson{Username: p.username, Email: email, GivenName: p.given, FamilyName: p.family, StartPassword: d.password}
		if p.status == store.StatusInvited {
			err = d.invite(ctx, account, actor)
		} else {
			err = d.signIn(ctx, account)
		}
		if err != nil {
			return err
		}
		if found, err = d.find(ctx, p.username); err != nil {
			return err
		}
		if found == nil {
			return errors.New("somebody is missing who was just added")
		}
	}
	if found.Email == nil || *found.Email != email || found.DisplayName != p.given+" "+p.family {
		slog.Info("somebody else has the user name, and stays as they are", "username", p.username)
		return nil
	}
	if found.Status == store.StatusInvited && found.InvitedAt == nil {
		if err := d.engine.SendInvitation(ctx, found.KeycloakUserID); err != nil {
			return err
		}
		if err := d.db.InvitationSent(ctx, found.ID, found.KeycloakUserID, email, time.Now()); err != nil {
			return err
		}
		// Sending is a change too.
		if found, err = d.find(ctx, p.username); err != nil {
			return err
		}
	}
	manager, err := d.idOf(ctx, p.manager)
	if err != nil {
		return err
	}
	if manager != nil && found.Manager == nil && found.Status != store.StatusLeft {
		if err := d.db.EditPerson(ctx, found.ID, store.Edit{
			GivenName: p.given, FamilyName: p.family, Email: &email, ManagerID: manager, Version: found.Version,
		}, actor, time.Now(), func() error { return nil }); err != nil {
			return err
		}
	}
	if p.status == store.StatusLeft {
		return d.db.SetActive(ctx, found.ID, false, actor, time.Now())
	}
	return nil
}

func (d demo) invite(ctx context.Context, account keycloak.NewPerson, actor string) error {
	user, err := d.engine.AddInvited(ctx, account)
	if err != nil {
		return err
	}
	_, err = d.db.AddInvited(ctx, store.Invited{
		KeycloakUserID: user, Username: account.Username, Email: account.Email, GivenName: account.GivenName, FamilyName: account.FamilyName,
	}, actor, time.Now())
	return err
}

// signIn makes somebody active as if they had signed in already: with a session that nobody can use, because it is over and
// nobody knows its number.
func (d demo) signIn(ctx context.Context, account keycloak.NewPerson) error {
	user, _, err := d.engine.AddPerson(ctx, account)
	if err != nil {
		return err
	}
	session := store.NewSession{
		KeycloakSessionID: rand.Text(), TokensEncrypted: []byte{0}, SignedInAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now(),
	}
	if _, err := rand.Read(session.Hash[:]); err != nil {
		return err
	}
	return d.db.StartSession(ctx, store.Person{
		KeycloakUserID: user, Username: account.Username, Email: account.Email, DisplayName: account.GivenName + " " + account.FamilyName,
		GivenName: account.GivenName, FamilyName: account.FamilyName,
	}, session, time.Now())
}

func (d demo) addApplication(ctx context.Context, a application, actor string) error {
	entries, err := d.db.Applications(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(entries, func(entry store.ApplicationEntry) bool { return entry.Key == a.key }) {
		owner, err := d.idOf(ctx, a.owner)
		if err != nil {
			return err
		}
		added := store.NewApplication{Key: a.key, ApplicationSettings: store.ApplicationSettings{
			Name: a.name, Description: a.description, URL: a.url, OwnerID: owner, PKCE: a.pkce, SignatureAlgorithm: a.algorithm,
		}}
		if a.signInURL == "" {
			added.Connection = store.ConnectionManual
		} else {
			added.RedirectURIs = []string{a.signInURL}
		}
		for _, r := range a.roles {
			steps := []store.Step{{Kind: access.ApproverManager}}
			if r.then != "" {
				id, err := d.idOf(ctx, r.then)
				if err != nil {
					return err
				}
				steps = append(steps, store.Step{Kind: access.ApproverPerson, PersonID: id})
			}
			added.Roles = append(added.Roles, store.NewRole{Key: r.key, RoleSettings: store.RoleSettings{
				Name: store.Texts{"en": r.en, "hu": r.hu}, Requestable: true, Steps: steps,
			}})
		}
		if _, err := d.db.AddApplication(ctx, added, actor, time.Now()); err != nil {
			return err
		}
	}
	application, err := d.ready(ctx, a.key)
	if err != nil {
		return err
	}
	if a.key != exampleKey && application.URL != a.url {
		slog.Info("another application has the key, and stays as it is", "key", a.key)
		return nil
	}
	for _, r := range a.roles {
		i := slices.IndexFunc(application.Roles, func(known store.Role) bool { return known.Key == r.key })
		if i < 0 {
			continue // From before the demo data.
		}
		for _, wanted := range r.requests {
			if err := d.request(ctx, application.Roles[i].ID, wanted, actor); err != nil {
				return fmt.Errorf("the request of %s for %s: %w", wanted.by, r.key, err)
			}
		}
	}
	if a.retired {
		return d.db.SetApplicationActive(ctx, application.ID, false, actor, time.Now())
	}
	return nil
}

// request adds a request and decides about it as the person would who has to. The portal does the rest, as always.
func (d demo) request(ctx context.Context, role string, wanted request, actor string) error {
	person, err := d.find(ctx, wanted.by)
	if err != nil || person == nil || person.Status != active {
		return err
	}
	now := time.Now()
	today := access.Today(now, time.Local)
	id, err := d.db.AddAccessRequest(ctx, store.NewAccessRequest{
		SubjectID: person.ID, RoleID: role, Reason: wanted.reason, LastDay: today.AddDate(0, 0, wanted.days),
	}, person.ID, today, now)
	if errors.Is(err, store.ErrAlreadyRequested) || errors.Is(err, store.ErrAlreadyHeld) {
		return nil // From a start that was interrupted. An open request is as good.
	}
	if err != nil || wanted.status == open {
		return err
	}
	added, err := d.db.AccessRequestOf(ctx, person.ID, id)
	if err != nil {
		return err
	}
	for {
		decision := store.Decision{RequestID: id, Step: added.Step, Approve: wanted.status == approved}
		if !decision.Approve {
			decision.Comment = "Please ask again when you need it."
		}
		if err := d.db.Decide(ctx, decision, cmp.Or(added.Decider(), actor), today, now); err != nil {
			return err
		}
		if added, err = d.db.AccessRequestOf(ctx, person.ID, id); err != nil || added.Status != open {
			return err
		}
	}
}

// ready waits until the running portal has set up the application in the engine.
func (d demo) ready(ctx context.Context, key string) (application store.ApplicationDetail, err error) {
	err = d.wait(ctx, "the application "+key, func() (bool, error) {
		entries, err := d.db.Applications(ctx)
		i := slices.IndexFunc(entries, func(entry store.ApplicationEntry) bool { return entry.Key == key })
		if err != nil || i < 0 || !entries[i].Ready {
			return false, err
		}
		application, err = d.db.Application(ctx, entries[i].ID)
		return err == nil, err
	})
	return application, err
}

func (d demo) wait(ctx context.Context, what string, done func() (bool, error)) error {
	for {
		if ok, err := done(); ok || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for %s: %w", what, ctx.Err())
		case <-time.After(cmp.Or(d.pause, time.Second)):
		}
	}
}
