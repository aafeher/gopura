package store

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aafeher/gopura/internal/store/generated"
	"github.com/aafeher/gopura/internal/store/storetest"
)

var john = Person{KeycloakUserID: "engine-john", Username: "john", Email: "john@example.org", DisplayName: "John Roe"}

func isAdministrator(t *testing.T, s *Store, id string) bool {
	t.Helper()
	open, err := s.OpenSession(t.Context(), hash(id), begin, idle)
	if err != nil {
		t.Fatal(err)
	}
	return open.Administrator
}

func TestOnlyTheFirstAdministratorComesFromTheSettings(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	start(t, s, "jane", "engine-1", jane)
	start(t, s, "john", "engine-2", john)
	if had, err := s.HadAdministrator(t.Context()); err != nil || had {
		t.Fatalf("HadAdministrator() = %v, %v, want false", had, err)
	}
	if isAdministrator(t, s, "jane") {
		t.Error("somebody without a role is an administrator")
	}
	// Two portals can start at the same time.
	var wait sync.WaitGroup
	var made atomic.Int32
	for _, person := range []Person{jane, jane, jane, jane} {
		wait.Go(func() {
			added, err := s.AddFirstAdministrator(t.Context(), person, begin)
			if err != nil {
				t.Error(err)
			}
			if added {
				made.Add(1)
			}
		})
	}
	wait.Wait()
	if made.Load() != 1 {
		t.Errorf("made %d administrators, want 1", made.Load())
	}
	if !isAdministrator(t, s, "jane") || isAdministrator(t, s, "john") {
		t.Error("the role belongs to somebody else")
	}

	// She loses the role. A restart must bring back neither her nor anybody else.
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "update portal_role set ended_at = now()"); err != nil {
		t.Fatal(err)
	}
	if isAdministrator(t, s, "jane") {
		t.Error("an ended role still counts")
	}
	for _, person := range []Person{jane, john} {
		if added, err := s.AddFirstAdministrator(t.Context(), person, begin); err != nil || added {
			t.Errorf("AddFirstAdministrator() = %v, %v, want false", added, err)
		}
	}
	if had, err := s.HadAdministrator(t.Context()); err != nil || !had {
		t.Errorf("HadAdministrator() = %v, %v, want true", had, err)
	}
}

// Two portals can start with different settings. The second one must see what the first one has not finished yet.
func TestTheSecondOfTwoPortalsWaits(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	start(t, s, "john", "engine-2", john)
	other, err := storetest.Connect(t, db.App).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Rollback(t.Context()) }()
	if err := generated.New(other).LockAdministrators(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(t.Context(), "insert into portal_role (person_id, role) select id, 'administrator' from person"); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() {
		added, err := s.AddFirstAdministrator(t.Context(), jane, begin)
		done <- added || err != nil
	}()
	owner := storetest.Connect(t, db.Owner)
	for waiting := false; !waiting; {
		select {
		case <-done:
			t.Fatal("it did not wait")
		case <-time.After(10 * time.Millisecond):
		}
		if err := owner.QueryRow(t.Context(), "select exists (select from pg_locks where locktype = 'advisory' and not granted)").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err := other.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if <-done {
		t.Error("there are two first administrators")
	}
}

func TestTheFirstAdministratorIsInTheLog(t *testing.T) {
	db := migrated(t)
	if _, err := opened(t, db).AddFirstAdministrator(t.Context(), jane, begin); err != nil {
		t.Fatal(err)
	}
	rows, err := storetest.Connect(t, db.App).Query(t.Context(), `
		select e.action || ' ' || e.object_type || ' ' || (e.object_id = p.id) || ' ' || coalesce(e.actor_id::text, 'nobody')
			|| ' ' || coalesce(e.before::text, 'nothing') || ' ' || e.after::text || ' ' || (e.at = $1)
		from audit_event e cross join person p`, begin)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	const want = `portal_role.granted person true nobody nothing {"role": "administrator"} true`
	if len(entries) != 1 || entries[0] != want {
		t.Errorf("log = %q, want one entry %q", entries, want)
	}
}

func TestWithoutTheLogThereIsNoAdministrator(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "revoke insert on audit_event from gopura_app"); err != nil {
		t.Fatal(err)
	}
	if added, err := s.AddFirstAdministrator(t.Context(), jane, begin); err == nil || added {
		t.Errorf("AddFirstAdministrator() = %v, %v, want an error", added, err)
	}
	var left int
	if err := storetest.Connect(t, db.App).QueryRow(t.Context(), "select (select count(*) from person) + (select count(*) from portal_role)").Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Error("the change stayed without its entry in the log")
	}
}

func TestTheRunningRoleCannotChangeTheLogOrRoles(t *testing.T) {
	db := migrated(t)
	if _, err := opened(t, db).AddFirstAdministrator(t.Context(), jane, begin.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	app := storetest.Connect(t, db.App)
	for _, statement := range []string{
		"update audit_event set action = 'x'", "delete from audit_event", "truncate audit_event",
		"update portal_role set role = 'auditor'", "delete from portal_role",
	} {
		_, err := app.Exec(t.Context(), statement)
		if denied, ok := errors.AsType[*pgconn.PgError](err); !ok || denied.Code != "42501" {
			t.Errorf("%s: %v, want permission denied", statement, err)
		}
	}
	for _, statement := range []string{
		"insert into portal_role (person_id, role) select person_id, role from portal_role",
		"insert into portal_role (person_id, role) select id, 'everything' from person",
		"insert into portal_role (person_id, role) values (uuidv7(), 'auditor')",
	} {
		_, err := app.Exec(t.Context(), statement)
		if refused, ok := errors.AsType[*pgconn.PgError](err); !ok || refused.Code[:2] != "23" {
			t.Errorf("%s: %v, want a broken rule", statement, err)
		}
	}
}

func TestSettingsBelongToOnePerson(t *testing.T) {
	db := migrated(t)
	s := opened(t, db)
	start(t, s, "jane", "engine-1", jane)
	start(t, s, "john", "engine-2", john)
	settings := func(id string) string {
		t.Helper()
		session, err := s.OpenSession(t.Context(), hash(id), begin, idle)
		if err != nil {
			t.Fatal(err)
		}
		shown := func(value *string) string {
			if value == nil {
				return "-"
			}
			return *value
		}
		return shown(session.Locale) + " " + shown(session.Theme)
	}
	if got := settings("jane"); got != "- -" {
		t.Errorf("at the beginning: %q", got)
	}
	id := idOf(t, s, "jane")
	version := personOf(t, s, id).Version
	hu, dark, browser := "hu", "dark", "browser"
	for _, step := range []struct {
		settings Settings
		want     string
	}{
		{Settings{Theme: &dark}, "- dark"}, {Settings{Locale: &hu}, "hu dark"}, {Settings{}, "hu dark"}, {Settings{Locale: &browser}, "browser dark"},
	} {
		if err := s.SaveSettings(t.Context(), id, step.settings); err != nil {
			t.Fatal(err)
		}
		if got := settings("jane"); got != step.want {
			t.Errorf("settings = %q, want %q", got, step.want)
		}
	}
	if got := settings("john"); got != "- -" {
		t.Errorf("of somebody else: %q", got)
	}
	// Otherwise an administrator who edits the name at this moment would be refused.
	if !personOf(t, s, id).Version.Equal(version) {
		t.Error("it is a new version of the person")
	}
	wrong := "Hungarian!"
	for _, settings := range []Settings{{Locale: &wrong}, {Theme: &wrong}} {
		if err := s.SaveSettings(t.Context(), id, settings); err == nil {
			t.Error("the table accepts anything")
		}
	}
}
