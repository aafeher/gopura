package store

import (
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/aafeher/gopura/internal/store/storetest"
)

// staffed is a portal with an administrator and John. It returns both IDs.
func staffed(t *testing.T) (db storetest.Database, s *Store, admin, other string) {
	t.Helper()
	db = migrated(t)
	s = opened(t, db)
	if _, err := s.AddFirstAdministrator(t.Context(), jane, begin); err != nil {
		t.Fatal(err)
	}
	start(t, s, "john", "engine-2", john)
	return db, s, idOf(t, s, "jane"), idOf(t, s, "john")
}

func list(t *testing.T, db storetest.Database, query string, args ...any) string {
	t.Helper()
	rows, err := storetest.Connect(t, db.App).Query(t.Context(), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, ";")
}

const jobsOf = "select kind || ' ' || (args->>'person_id') from river_job order by id"

func TestWhoCannotBeDeactivated(t *testing.T) {
	db, s, admin, other := staffed(t)
	for name, test := range map[string]struct {
		id, actor string
		want      error
	}{
		"themselves":             {admin, admin, ErrOwnAccount},
		"by somebody else":       {admin, other, ErrNotAdministrator},
		"themselves, no role":    {other, other, ErrNotAdministrator},
		"nobody has this number": {"0194d3a0-0000-7000-8000-000000000000", admin, ErrNoPerson},
	} {
		if err := s.SetActive(t.Context(), test.id, false, test.actor, begin); !errors.Is(err, test.want) {
			t.Errorf("%s: %v, want %v", name, err, test.want)
		}
	}
	// It is so already.
	if err := s.SetActive(t.Context(), other, true, admin, begin); err != nil {
		t.Error(err)
	}
	if jobs := list(t, db, jobsOf); jobs != "" || personOf(t, s, admin).Status != "active" || !isOpen(t, s, "john", begin) {
		t.Errorf("something happened, jobs %q", jobs)
	}
	if entries := list(t, db, "select action from audit_event where action like 'person.%'"); entries != "" {
		t.Errorf("log = %q", entries)
	}
}

func TestWhoeverIsDeactivatedIsOutAtOnce(t *testing.T) {
	db, s, admin, other := staffed(t)
	if err := s.SetAdministrator(t.Context(), other, true, admin, begin); err != nil {
		t.Fatal(err)
	}
	start(t, s, "john on the phone", "engine-3", john)
	start(t, s, "jane", "engine-1", jane)
	for range 2 {
		if err := s.SetActive(t.Context(), other, false, admin, begin); err != nil {
			t.Fatal(err)
		}
	}
	if isOpen(t, s, "john", begin) || isOpen(t, s, "john on the phone", begin) {
		t.Error("a session is still open")
	}
	if !isOpen(t, s, "jane", begin) {
		t.Error("the session of somebody else has ended")
	}
	if person := personOf(t, s, other); person.Status != "left" || person.Administrator {
		t.Errorf("person = %+v", person)
	}
	// The engine may not know it yet.
	err := s.StartSession(t.Context(), john, NewSession{
		Hash: hash("again"), KeycloakSessionID: "engine-4", TokensEncrypted: []byte("sealed"), SignedInAt: begin, ExpiresAt: begin.Add(idle),
	}, begin)
	if !errors.Is(err, ErrLeft) || isOpen(t, s, "again", begin) {
		t.Errorf("a sign-in: %v, want ErrLeft", err)
	}
	if err := s.SetAdministrator(t.Context(), other, true, admin, begin); !errors.Is(err, ErrNotActive) {
		t.Errorf("the role: %v, want ErrNotActive", err)
	}
	untouched := func() error { t.Error("the account was changed"); return nil }
	if err := s.EditPerson(t.Context(), other, edited(t, s, other), admin, begin, untouched); !errors.Is(err, ErrLeft) {
		t.Errorf("a change: %v, want ErrLeft", err)
	}
	if err := s.SetActive(t.Context(), admin, false, other, begin); !errors.Is(err, ErrNotAdministrator) {
		t.Errorf("revenge: %v, want ErrNotAdministrator", err)
	}

	if err := s.SetActive(t.Context(), other, true, admin, begin); err != nil {
		t.Fatal(err)
	}
	if person := personOf(t, s, other); person.Status != "active" || person.Administrator {
		t.Errorf("after the return: %+v, want no role", person)
	}
	start(t, s, "back", "engine-5", john)
	if isOpen(t, s, "john", begin) || !isOpen(t, s, "back", begin) {
		t.Error("after the return only a new session is open")
	}
	if jobs := list(t, db, jobsOf); jobs != "account "+other+";account "+other {
		t.Errorf("jobs = %q, want two", jobs)
	}
	const want = `portal_role.ended t t {"role": "administrator"};person.left t t {"status": "active"} {"status": "left"};` +
		`person.returned t t {"status": "left"} {"status": "active"}`
	if entries := list(t, db, `select concat_ws(' ', action, actor_id = $1, object_id = $2, before::text, after::text)
		from audit_event where sequence > 2 order by sequence`, admin, other); entries != want {
		t.Errorf("log = %q\nwant  %q", entries, want)
	}
}

func TestSomebodyInvitedCanBeDeactivatedToo(t *testing.T) {
	db, s, admin, _ := staffed(t)
	id, err := s.AddInvited(t.Context(), mia, admin, begin)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.InvitationSent(t.Context(), id, "engine-mia", mia.Email, begin); err != nil {
		t.Fatal(err)
	}
	seen := personOf(t, s, id)
	if err := s.SetActive(t.Context(), id, false, admin, begin); err != nil {
		t.Fatal(err)
	}
	if err := s.WithdrawInvitation(t.Context(), seen, admin, begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("WithdrawInvitation(): %v, want ErrPersonChanged", err)
	}
	first := Person{KeycloakUserID: "engine-mia", Username: "mia", Email: mia.Email}
	if err := s.StartSession(t.Context(), first, NewSession{Hash: hash("mia")}, begin); !errors.Is(err, ErrLeft) {
		t.Errorf("the first sign-in: %v, want ErrLeft", err)
	}
	// The invitation was just being sent again. The new account must not stay open.
	if err := s.ChangeAccount(t.Context(), id, "engine-mia", "engine-new", mia.Email, begin); !errors.Is(err, ErrLeft) {
		t.Fatalf("ChangeAccount(): %v, want ErrLeft", err)
	}
	if err := s.InvitationSent(t.Context(), id, "engine-new", mia.Email, begin); err != nil {
		t.Fatal(err)
	}
	if person := personOf(t, s, id); person.Status != "left" || person.InvitedAt != nil || person.KeycloakUserID != "engine-new" {
		t.Errorf("person = %+v", person)
	}
	if jobs := list(t, db, jobsOf); jobs != "account "+id+";account "+id {
		t.Errorf("jobs = %q, want one for each account", jobs)
	}

	if err := s.SetActive(t.Context(), id, true, admin, begin); err != nil {
		t.Fatal(err)
	}
	if person := personOf(t, s, id); person.Status != "invited" || person.InvitedAt != nil {
		t.Errorf("after the return: %+v, want somebody who can be invited again", person)
	}
}

// Sending the invitation again stopped after the new account was there, and then the person was deactivated.
func TestAnAccountThatNobodyNotedLetsNobodyIn(t *testing.T) {
	db, s, admin, _ := staffed(t)
	id, err := s.AddInvited(t.Context(), mia, admin, begin)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetActive(t.Context(), id, false, admin, begin); err != nil {
		t.Fatal(err)
	}
	other := Person{KeycloakUserID: "engine-unknown", Username: mia.Username, Email: mia.Email}
	if err := s.StartSession(t.Context(), other, NewSession{Hash: hash("mia")}, begin); !errors.Is(err, ErrLeft) {
		t.Errorf("a sign-in: %v, want ErrLeft", err)
	}
	if found := list(t, db, "select status from person where username = $1", mia.Username); found != "left" {
		t.Errorf("people with this user name: %q", found)
	}
}

// The cleaner of the queue starts at a random moment, so a missing right could stay unnoticed.
func TestTheQueueHasItsRights(t *testing.T) {
	db := migrated(t)
	missing := list(t, db, `select t || ' ' || p from unnest(array['river_job', 'river_queue', 'river_leader']) t,
		unnest(array['select', 'insert', 'update', 'delete']) p where not has_table_privilege(t, p)`)
	if missing != "" {
		t.Errorf("missing: %s", missing)
	}
}

func TestSomebodyWhoSignedInOnceKeepsTheAccount(t *testing.T) {
	db, s, admin, other := staffed(t)
	if err := s.SetActive(t.Context(), other, false, admin, begin); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeAccount(t.Context(), other, john.KeycloakUserID, "engine-new", john.Email, begin); !errors.Is(err, ErrPersonChanged) {
		t.Errorf("ChangeAccount(): %v, want ErrPersonChanged", err)
	}
	app := storetest.Connect(t, db.App)
	if _, err := app.Exec(t.Context(), "update person set status = 'left', former_status = 'invited' where username = 'jane'"); err == nil {
		t.Error("somebody who has signed in left as somebody who is invited")
	}
	for _, change := range []string{
		"status = 'invited', former_status = null", "keycloak_user_id = 'engine-new'", "former_status = null", "former_status = 'invited'", "status = 'active'",
	} {
		_, err := app.Exec(t.Context(), "update person set "+change+" where status = 'left'")
		if refused, ok := errors.AsType[*pgconn.PgError](err); !ok || refused.Code != "42501" && refused.Code != "23514" {
			t.Errorf("%s: %v, want a refusal", change, err)
		}
	}
}

// Without the entry in the log, or without the job, nobody is deactivated.
func TestDeactivatingIsOneTransaction(t *testing.T) {
	for _, table := range []string{"audit_event", "river_job"} {
		db, s, admin, other := staffed(t)
		if _, err := storetest.Connect(t, db.Owner).Exec(t.Context(), "revoke insert on "+table+" from gopura_app"); err != nil {
			t.Fatal(err)
		}
		if err := s.SetActive(t.Context(), other, false, admin, begin); err == nil {
			t.Errorf("%s: no error", table)
		}
		if personOf(t, s, other).Status != "active" || !isOpen(t, s, "john", begin) || list(t, db, jobsOf) != "" ||
			list(t, db, "select action from audit_event where action like 'person.%'") != "" {
			t.Errorf("%s: a part of the change stayed", table)
		}
	}
}

func TestASignInAtTheSameMomentLeavesNoSession(t *testing.T) {
	_, s, admin, other := staffed(t)
	for round := range 20 {
		if err := s.SetActive(t.Context(), other, true, admin, begin); err != nil {
			t.Fatal(err)
		}
		ids := []string{"a", "b", "c", "d"}
		for i := range ids {
			ids[i] += strings.Repeat("x", round)
		}
		var group sync.WaitGroup
		for _, id := range ids {
			group.Go(func() {
				err := s.StartSession(t.Context(), john, NewSession{
					Hash: hash(id), KeycloakSessionID: id, TokensEncrypted: []byte("sealed"), SignedInAt: begin, ExpiresAt: begin.Add(idle * 2),
				}, begin)
				if err != nil && !errors.Is(err, ErrLeft) {
					t.Error(err)
				}
			})
		}
		group.Go(func() {
			if err := s.SetActive(t.Context(), other, false, admin, begin); err != nil {
				t.Error(err)
			}
		})
		group.Wait()
		if slices.ContainsFunc(ids, func(id string) bool { return isOpen(t, s, id, begin) }) {
			t.Fatal("a session is open")
		}
	}
}

// Two administrators deactivate each other. One of them must stay.
func TestSomebodyStays(t *testing.T) {
	db, s, admin, other := staffed(t)
	if err := s.SetAdministrator(t.Context(), other, true, admin, begin); err != nil {
		t.Fatal(err)
	}
	// Both have to wait here, so they are certainly at work at the same time.
	gate, err := storetest.Connect(t, db.Owner).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gate.Exec(t.Context(), "select from person for update"); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for id, actor := range map[string]string{admin: other, other: admin} {
		group.Go(func() {
			if err := s.SetActive(t.Context(), id, false, actor, begin); err != nil && !errors.Is(err, ErrNotAdministrator) {
				t.Error(err)
			}
		})
	}
	watch := storetest.Connect(t, db.Owner) // Inside the transaction the view of the activity would stand still.
	for waiting := 0; waiting < 2; time.Sleep(10 * time.Millisecond) {
		if err := watch.QueryRow(t.Context(), `select count(distinct pid) from pg_locks
			where not granted and pid in (select pid from pg_stat_activity where datname = current_database())`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err := gate.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	group.Wait()
	if personOf(t, s, admin).Administrator == personOf(t, s, other).Administrator {
		t.Error("there is not exactly one administrator")
	}
}

// A new version of the library may need other tables, and then a migration of ours.
func TestTheTablesOfTheQueueFitTheLibrary(t *testing.T) {
	migrator, err := rivermigrate.New(riverpgxv5.New(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	versions := migrator.AllVersions()
	if newest := versions[len(versions)-1].Version; newest != queueVersion {
		t.Errorf("the library has version %d of the tables, the migration makes %d", newest, queueVersion)
	}
}

func TestTheTablesOfTheQueueContinueAfterAnInterruption(t *testing.T) {
	base := storetest.New(t)
	cfg, err := pgx.ParseConfig(base.Owner.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Password = base.Owner.Password.Reveal()
	conn := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = conn.Close() })
	if err := migrateQueue(t.Context(), conn, 3); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), base.Owner, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	opened(t, base)
}
