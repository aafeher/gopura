package store

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/store/storetest"
	"github.com/aafeher/gopura/migrations"
)

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func migrated(t *testing.T) storetest.Database {
	t.Helper()
	db := storetest.New(t)
	if err := Migrate(t.Context(), db.Owner, quiet()); err != nil {
		t.Fatal(err)
	}
	return db
}

// with returns the real migrations and further ones.
func with(t *testing.T, more map[string]string) fs.FS {
	t.Helper()
	files := fstest.MapFS{}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		content, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: content}
	}
	for name, content := range more {
		files[name] = &fstest.MapFile{Data: []byte("-- +goose Up\n" + content)}
	}
	return files
}

func tableExists(t *testing.T, conn *pgx.Conn, name string) bool {
	t.Helper()
	var exists bool
	if err := conn.QueryRow(t.Context(), "select to_regclass($1) is not null", name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	return exists
}

func version(t *testing.T, conn *pgx.Conn) int64 {
	t.Helper()
	var version int64
	if err := conn.QueryRow(t.Context(), "select max(version_id) from goose_db_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version
}

func TestTheRunningRoleMustNotChangeTheSchema(t *testing.T) {
	db := storetest.New(t)
	more := with(t, map[string]string{"90001_example.sql": "create table example (id int);"})
	if err := migrate(t.Context(), db.Owner, more, quiet()); err != nil {
		t.Fatal(err)
	}
	app := storetest.Connect(t, db.App)
	for _, statement := range []string{
		"create table other (id int)",
		"create temporary table other (id int)",
		"create schema other",
		"alter table example add column name text",
		"drop table example",
		"truncate example",
		// No migration granted rights on this table.
		"select * from example",
		"insert into example values (1)",
		"update goose_db_version set version_id = 0",
		"delete from goose_db_version",
		"set role gopura",
	} {
		_, err := app.Exec(t.Context(), statement)
		if denied, ok := errors.AsType[*pgconn.PgError](err); !ok || denied.Code != "42501" {
			t.Errorf("%s: %v, want permission denied", statement, err)
		}
	}
}

func TestRolesFromBeforeGetTheManagerAsApprover(t *testing.T) {
	db := storetest.New(t)
	before := with(t, nil).(fstest.MapFS)
	for name := range before {
		if name >= "00012" {
			delete(before, name)
		}
	}
	if err := migrate(t.Context(), db.Owner, before, quiet()); err != nil {
		t.Fatal(err)
	}
	execute(t, db.Owner, `with a as (insert into application (key, name, url, connection, redirect_uris)
			values ('wiki', '{"en":"Wiki"}', 'https://wiki.test/', 'oidc', '{https://wiki.test/in}') returning id)
		insert into role (application_id, key, name) select id, 'viewer', '{"en":"Reader"}' from a`)
	if err := Migrate(t.Context(), db.Owner, quiet()); err != nil {
		t.Fatal(err)
	}
	s := opened(t, db)
	all, err := s.Applications(t.Context())
	if err != nil || len(all) != 1 {
		t.Fatalf("applications = %+v, %v", all, err)
	}
	roles := applicationOf(t, s, all[0].ID).Roles
	if len(roles) != 1 || len(roles[0].Steps) != 1 || roles[0].Steps[0].Kind != access.ApproverManager || !roles[0].Requestable || roles[0].MaxDays != nil {
		t.Errorf("roles = %+v", roles)
	}
}

func TestRequestsOf010KeepTheirStepAndTheirDecision(t *testing.T) {
	db := storetest.New(t)
	before := with(t, nil).(fstest.MapFS)
	for name := range before {
		if name >= "00019" {
			delete(before, name)
		}
	}
	if err := migrate(t.Context(), db.Owner, before, quiet()); err != nil {
		t.Fatal(err)
	}
	execute(t, db.Owner, `with people as (
			insert into person (keycloak_user_id, username, display_name, email, status) values
				('a', 'anna', 'Anna', 'anna@example.org', 'active'), ('m', 'max', 'Max', 'max@example.org', 'active') returning id, username
		), a as (
			insert into application (key, name, url, connection, redirect_uris)
			values ('wiki', '{"en":"Wiki"}', 'https://wiki.test/', 'oidc', '{https://wiki.test/in}') returning id
		), r as (
			insert into role (application_id, key, name) select a.id, k, '{"en":"Role"}' from a, unnest('{one,two,three}'::text[]) k returning id, key
		), s as (
			insert into approval_step (role_id, position, approver_kind, approver_id) select r.id, 1, 'person', p.id from r, people p where p.username = 'max'
		), q as (
			insert into access_request (requester_id, subject_id, role_id, reason, valid_until, status, closed_at)
			select p.id, p.id, r.id, 'Work', '2099-01-01', v.status, v.closed from people p, r
				join (values ('one', 'pending', null::timestamptz), ('two', 'approved', now()), ('three', 'rejected', now())) v (key, status, closed) using (key)
			where p.username = 'anna' returning id, status
		)
		insert into decision (request_id, approver_id, result, comment, decided_at)
		select q.id, p.id, case q.status when 'approved' then 'approve' else 'reject' end, 'x', now() from q, people p
		where p.username = 'max' and q.status <> 'pending'`)
	if err := Migrate(t.Context(), db.Owner, quiet()); err != nil {
		t.Fatal(err)
	}
	s := opened(t, db)
	anna, max := idOf(t, s, "anna"), idOf(t, s, "max")
	requests, _, err := s.AccessRequestsOf(t.Context(), anna, "", 10)
	if err != nil || len(requests) != 3 {
		t.Fatalf("requests = %+v, %v", requests, err)
	}
	for _, request := range requests {
		decisions := 1
		if request.Status == RequestPending {
			decisions = 0
		}
		if request.Step != 1 || request.Steps != 1 || len(request.Decisions) != decisions {
			t.Errorf("request = %+v", request)
		}
		if request.Status != RequestPending {
			continue
		}
		if told, needed, err := s.Notice(t.Context(), NoticeJob{Notice: NoticeRequested, RequestID: request.ID, PersonID: max}, today); err != nil || !needed || told.Email != "max@example.org" {
			t.Errorf("a message from before: %+v, %v, %v", told, needed, err)
		}
		if err := s.Decide(t.Context(), Decision{RequestID: request.ID, Step: 1, Approve: true}, max, today, begin); err != nil {
			t.Error(err)
		}
	}
}

func TestTheRunningRoleCannotMigrate(t *testing.T) {
	db := storetest.New(t)
	if err := Migrate(t.Context(), db.App, quiet()); err == nil {
		t.Error("no error")
	}
}

func TestAFailedMigrationLeavesNothingBehind(t *testing.T) {
	db := migrated(t)
	owner := storetest.Connect(t, db.Owner)
	before := version(t, owner)

	broken := with(t, map[string]string{"90001_broken.sql": "create table half (id int);\nselect 1 / 0;"})
	if err := migrate(t.Context(), db.Owner, broken, quiet()); err == nil {
		t.Fatal("no error")
	} else if !strings.Contains(err.Error(), "90001_broken.sql") {
		t.Errorf("error = %q, want it to name the file", err)
	}
	if tableExists(t, owner, "half") {
		t.Error("the table of the failed migration exists")
	}
	if after := version(t, owner); after != before {
		t.Errorf("version = %d, want %d", after, before)
	}

	fixed := with(t, map[string]string{"90001_broken.sql": "create table half (id int);"})
	if err := migrate(t.Context(), db.Owner, fixed, quiet()); err != nil {
		t.Errorf("a corrected migration fails: %v", err)
	}
}

func TestMigrateRefusesANewerDatabase(t *testing.T) {
	db := storetest.New(t)
	newer := with(t, map[string]string{"90001_later.sql": "create table later (id int);"})
	if err := migrate(t.Context(), db.Owner, newer, quiet()); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db.Owner, quiet()); !errors.Is(err, ErrNewerSchema) {
		t.Errorf("error = %v, want ErrNewerSchema", err)
	}
}

func TestMigrateCanBeRepeated(t *testing.T) {
	db := migrated(t)
	owner := storetest.Connect(t, db.Owner)
	before := version(t, owner)
	if before == 0 {
		t.Fatal("no migration ran")
	}
	if err := Migrate(t.Context(), db.Owner, quiet()); err != nil {
		t.Fatal(err)
	}
	if after := version(t, owner); after != before {
		t.Errorf("version = %d, want %d", after, before)
	}
}

func TestTwoMigrationsAtTheSameTime(t *testing.T) {
	// The version table exists already. While it is missing, goose retries after a pause, and the runs may not overlap.
	db := migrated(t)
	files := with(t, map[string]string{"90001_slow.sql": "create table slow (id int);\nselect pg_sleep(0.2);"})
	var group sync.WaitGroup
	for range 3 {
		group.Go(func() {
			if err := migrate(t.Context(), db.Owner, files, quiet()); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
}

func TestMigrateStopsWhenAsked(t *testing.T) {
	db := storetest.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Migrate(ctx, db.Owner, quiet()); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestErrorsDoNotContainThePassword(t *testing.T) {
	db := storetest.New(t).Owner
	db.Password = config.NewSecret("hunter2")
	err := Migrate(t.Context(), db, quiet())
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error %q contains the password", err)
	}
}

func TestTheInitScriptPreparesTheDatabase(t *testing.T) {
	db := storetest.Installed(t)
	if err := Migrate(t.Context(), db.Owner, quiet()); err != nil {
		t.Fatal(err)
	}
	app := storetest.Connect(t, db.App)
	if version(t, app) == 0 {
		t.Error("no migration ran")
	}
	if _, err := app.Exec(t.Context(), "create temporary table other (id int)"); err == nil {
		t.Error("the running role may create temporary tables")
	}
	var powerful []string
	rows, err := app.Query(t.Context(), `select rolname from pg_roles where (rolname like 'gopura%' or rolname = 'keycloak')
		and (rolsuper or rolcreaterole or rolcreatedb or rolreplication or rolbypassrls)`)
	if err != nil {
		t.Fatal(err)
	}
	if powerful, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		t.Fatal(err)
	}
	if len(powerful) != 0 {
		t.Errorf("roles with rights over the whole server: %v", powerful)
	}
}

func TestEveryRoleEntersOnlyItsOwnDatabase(t *testing.T) {
	db, engine := storetest.Installed(t), storetest.SignInEngine(t)
	for role, test := range map[string]struct {
		database config.Database
		own      string
	}{
		"gopura":     {db.Owner, "gopura"},
		"gopura_app": {db.App, "gopura"},
		"keycloak":   {engine, "keycloak"},
	} {
		rows, err := storetest.Connect(t, test.database).Query(t.Context(),
			`select datname from pg_database where datallowconn and has_database_privilege(datname, 'connect')
			and datname not like 'test_%'`)
		if err != nil {
			t.Fatal(err)
		}
		reachable, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(reachable, []string{test.own}) {
			t.Errorf("%s may enter %v, want only %s", role, reachable, test.own)
		}
	}
}

func TestTheSignInEngineCanCreateItsTables(t *testing.T) {
	conn := storetest.Connect(t, storetest.SignInEngine(t))
	if _, err := conn.Exec(t.Context(), "create table probe (id int); drop table probe"); err != nil {
		t.Error(err)
	}
}
