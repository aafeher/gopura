package store

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/store/storetest"
)

func wiki() NewApplication {
	return NewApplication{
		Key: "wiki", Name: Texts{"en": "Wiki", "hu": "Tudástár"}, Description: Texts{"en": "What we know"}, URL: "https://wiki.test/",
		RedirectURIs: []string{"https://wiki.test/b", "https://wiki.test/a"}, PKCE: true, SignatureAlgorithm: "ES256",
		Roles: []NewRole{{Key: "viewer", Name: Texts{"en": "Reader"}, Description: Texts{"en": "Reads"}}, {Key: "editor", Name: Texts{"en": "Writer"}}},
	}
}

const jobsForApplications = "select kind || ' ' || (args->>'application_id') from river_job order by id"

func TestAnApplicationComesWithItsRolesItsLogAndItsJob(t *testing.T) {
	db, s, admin, other := staffed(t)
	wanted := wiki()
	wanted.OwnerID = &other
	id, err := s.AddApplication(t.Context(), wanted, admin, begin)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Application(t.Context(), id)
	if err != nil || len(got.Roles) != 2 {
		t.Fatalf("Application() = %+v, %v", got, err)
	}
	want := ApplicationDetail{
		ApplicationEntry: ApplicationEntry{ID: id, Key: "wiki", Name: wanted.Name, URL: wanted.URL, Status: "active"},
		Description:      wanted.Description, Owner: got.Owner, RedirectURIs: wanted.RedirectURIs, PKCE: true, SignatureAlgorithm: "ES256",
		Roles: []Role{
			{ID: got.Roles[0].ID, Key: "viewer", Name: Texts{"en": "Reader"}, Description: Texts{"en": "Reads"}},
			{ID: got.Roles[1].ID, Key: "editor", Name: Texts{"en": "Writer"}, Description: Texts{}},
		},
		Version: got.Version,
	}
	if !reflect.DeepEqual(got, want) || got.Owner == nil || got.Owner.ID != other || !got.Version.Equal(begin) {
		t.Errorf("Application() = %+v, want %+v", got, want)
	}
	entries := list(t, db, `select concat_ws(' ', action, object_type, object_id = any($1::uuid[]), actor_id = $2::uuid, after::text)
		from audit_event where action like 'application.%' or action like 'role.%' order by sequence`,
		[]string{id, got.Roles[0].ID, got.Roles[1].ID}, admin)
	for _, part := range []string{"application.added application t t", "role.added role t t", `"key": "wiki"`, `"url": "https://wiki.test/"`, `"https://wiki.test/a"`, `"key": "viewer"`, `"key": "editor"`} {
		if !strings.Contains(entries, part) {
			t.Errorf("log = %s, want it to contain %s", entries, part)
		}
	}
	if jobs := list(t, db, jobsForApplications); jobs != "application "+id {
		t.Errorf("jobs = %s", jobs)
	}

	// Set up only when the engine knows every role too.
	ready := func() bool {
		all, err := s.Applications(t.Context())
		one, again := s.Application(t.Context(), id)
		if err != nil || again != nil || len(all) != 1 || all[0].Ready != one.Ready || !reflect.DeepEqual(all[0].Name, wanted.Name) {
			t.Fatalf("list = %+v, %v, one = %+v, %v", all, err, one, again)
		}
		return one.Ready
	}
	if ready() {
		t.Error("ready before the engine knows it")
	}
	if err := s.ApplicationIsSetUp(t.Context(), id, "client", map[string]string{got.Roles[0].ID: "g1"}); err != nil || ready() {
		t.Errorf("ready without the second group, %v", err)
	}
	if err := s.ApplicationIsSetUp(t.Context(), id, "client", map[string]string{got.Roles[1].ID: "g2"}); err != nil || !ready() {
		t.Errorf("not ready with both groups, %v", err)
	}
}

func TestApplicationsThatCannotBeAdded(t *testing.T) {
	db, s, admin, other := staffed(t)
	if _, err := s.AddApplication(t.Context(), wiki(), admin, begin); err != nil {
		t.Fatal(err)
	}
	if err := s.SetActive(t.Context(), other, false, admin, begin); err != nil {
		t.Fatal(err)
	}
	nobody := "0194d3a0-0000-7000-8000-000000000000"
	before := list(t, db, "select action from audit_event order by sequence")
	for name, test := range map[string]struct {
		change func(*NewApplication)
		want   error // Nil means that the database refuses it.
	}{
		"the same key":           {func(*NewApplication) {}, ErrKeyTaken},
		"an owner who has left":  {func(a *NewApplication) { a.Key, a.OwnerID = "x1", &other }, ErrNoOwner},
		"an owner nobody knows":  {func(a *NewApplication) { a.Key, a.OwnerID = "x1", &nobody }, ErrNoOwner},
		"two roles with one key": {func(a *NewApplication) { a.Key, a.Roles[1].Key = "x1", "Viewer" }, nil},
		"a role with a colon":    {func(a *NewApplication) { a.Key, a.Roles[1].Key = "x1", "a:b" }, nil},
		"a key with a colon":     {func(a *NewApplication) { a.Key = "x:1" }, nil},
		"no name":                {func(a *NewApplication) { a.Key, a.Name = "x1", Texts{} }, nil},
		"no redirect address":    {func(a *NewApplication) { a.Key, a.RedirectURIs = "x1", []string{} }, nil},
		"a weak signature":       {func(a *NewApplication) { a.Key, a.SignatureAlgorithm = "x1", "HS256" }, nil},
	} {
		wanted := wiki()
		test.change(&wanted)
		if _, err := s.AddApplication(t.Context(), wanted, admin, begin); err == nil || test.want != nil && !errors.Is(err, test.want) {
			t.Errorf("%s: %v, want %v", name, err, test.want)
		}
	}
	if all, err := s.Applications(t.Context()); err != nil || len(all) != 1 {
		t.Errorf("applications = %+v, %v, want one", all, err)
	}
	if after := list(t, db, "select action from audit_event order by sequence"); after != before {
		t.Errorf("log = %s, want nothing new", after)
	}
	if _, err := s.Application(t.Context(), nobody); !errors.Is(err, ErrNoApplication) {
		t.Errorf("an application that does not exist: %v", err)
	}
}

func TestWithoutTheLogOrTheJobNoApplicationIsAdded(t *testing.T) {
	for _, table := range []string{"audit_event", "river_job", "role"} {
		db, s, admin, _ := staffed(t)
		if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "revoke insert on "+table+" from gopura_app"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddApplication(t.Context(), wiki(), admin, begin); err == nil {
			t.Errorf("no error without %s", table)
		}
		if all, err := s.Applications(t.Context()); err != nil || len(all) != 0 {
			t.Errorf("without %s: %+v, %v, want nothing", table, all, err)
		}
	}
}

func TestThePortalCannotChangeKeysOrDeleteApplications(t *testing.T) {
	db, s, admin, _ := staffed(t)
	if _, err := s.AddApplication(t.Context(), wiki(), admin, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"update application set key = 'x1'", "update role set key = 'x1'", "delete from application", "delete from role",
		"update role set application_id = uuidv7()",
	} {
		if _, err := storetest.Connect(t, db.App).Exec(t.Context(), statement); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: %v, want it refused", statement, err)
		}
	}
}
