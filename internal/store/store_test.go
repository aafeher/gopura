package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/store/storetest"
	"github.com/aafeher/gopura/migrations"
)

func execute(t *testing.T, db config.Database, statement string) {
	t.Helper()
	if _, err := storetest.Connect(t, db).Exec(t.Context(), statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

func TestOpenRefusesARoleWithTooManyRights(t *testing.T) {
	refused := func(t *testing.T, db config.Database) {
		t.Helper()
		if s, err := Open(t.Context(), db); !errors.Is(err, ErrTooManyRights) {
			t.Errorf("error = %v, want ErrTooManyRights", err)
			if err == nil {
				s.Close()
			}
		}
	}
	t.Run("superuser", func(t *testing.T) { refused(t, migrated(t).Admin) })
	t.Run("owner", func(t *testing.T) { refused(t, migrated(t).Owner) })
	t.Run("may create tables", func(t *testing.T) {
		db := migrated(t)
		execute(t, db.Owner, "grant create on schema public to gopura_app")
		refused(t, db.App)
	})
	t.Run("may create schemas", func(t *testing.T) {
		db := migrated(t)
		execute(t, db.Admin, "do $$ begin execute format('grant create on database %I to gopura_app', current_database()); end $$")
		refused(t, db.App)
	})
	t.Run("owns a table", func(t *testing.T) {
		db := migrated(t)
		execute(t, db.Admin, "create table public.example (id int); alter table public.example owner to gopura_app")
		refused(t, db.App)
	})
	for name, statement := range map[string]string{
		"owns a table elsewhere":        "create schema other; create table other.example (id int); alter table other.example owner to gopura_app",
		"owns a schema":                 "create schema other authorization gopura_app",
		"may create tables elsewhere":   "create schema other; grant create on schema other to gopura_app",
		"may empty a table":             "create table example (id int); grant truncate on example to gopura_app",
		"may add triggers":              "create table example (id int); grant trigger on example to gopura_app",
		"may change the schema version": "grant update on goose_db_version to gopura_app",
	} {
		t.Run(name, func(t *testing.T) {
			db := migrated(t)
			execute(t, db.Admin, statement)
			refused(t, db.App)
		})
	}
	for _, role := range []string{"postgres", "pg_write_all_data", "pg_execute_server_program"} {
		t.Run("member of "+role, func(t *testing.T) {
			db := migrated(t)
			// Without inheritance the rights are hidden, but "set role" still gives them.
			execute(t, db.Admin, "grant "+role+" to gopura_app with inherit false")
			defer execute(t, db.Admin, "revoke "+role+" from gopura_app")
			refused(t, db.App)
		})
	}
	// Roles belong to the whole server, so these two are undone.
	t.Run("member of the owner", func(t *testing.T) {
		db := migrated(t)
		execute(t, db.Admin, "grant gopura to gopura_app")
		defer execute(t, db.Admin, "revoke gopura from gopura_app")
		refused(t, db.App)
	})
	t.Run("may create roles", func(t *testing.T) {
		db := migrated(t)
		execute(t, db.Admin, "alter role gopura_app createrole")
		defer execute(t, db.Admin, "alter role gopura_app nocreaterole")
		refused(t, db.App)
	})
}

func TestOpenRefusesAnotherSchema(t *testing.T) {
	later := with(t, map[string]string{"90001_later.sql": "create table later (id int);"})
	t.Run("empty", func(t *testing.T) {
		if _, err := Open(t.Context(), storetest.New(t).App); !errors.Is(err, ErrOlderSchema) {
			t.Errorf("error = %v, want ErrOlderSchema", err)
		}
	})
	t.Run("older", func(t *testing.T) {
		if _, err := open(t.Context(), migrated(t).App, later); !errors.Is(err, ErrOlderSchema) {
			t.Errorf("error = %v, want ErrOlderSchema", err)
		}
	})
	t.Run("newer", func(t *testing.T) {
		db := storetest.New(t)
		if err := migrate(t.Context(), db.Owner, later, quiet()); err != nil {
			t.Fatal(err)
		}
		if _, err := open(t.Context(), db.App, migrations.FS); !errors.Is(err, ErrNewerSchema) {
			t.Errorf("error = %v, want ErrNewerSchema", err)
		}
	})
}

func TestOpenDoesNotPrintThePassword(t *testing.T) {
	db := migrated(t).App
	db.Password = config.NewSecret("hunter2")
	_, err := Open(t.Context(), db)
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error %q contains the password", err)
	}
}

func TestPingNoticesALostDatabase(t *testing.T) {
	db := migrated(t)
	s, err := Open(t.Context(), db.App)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	reconnect := db.Disconnect(t)
	if err := s.Ping(t.Context()); err == nil {
		t.Error("Ping() = nil without a database")
	}
	reconnect()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := s.Ping(ctx); err != nil {
		t.Errorf("Ping() = %v after the database came back", err)
	}
}

// Docker ends a container 10 seconds after asking it to stop, so a hanging database must not hold the process.
const soon = 4 * time.Second

func TestCloseDoesNotWaitForAHangingDatabase(t *testing.T) {
	proxy := storetest.NewProxy(t, migrated(t).App, "")
	s, err := Open(t.Context(), proxy.Database)
	if err != nil {
		t.Fatal(err)
	}
	proxy.Hang()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := s.Ping(ctx); err == nil {
		t.Error("Ping() = nil while the database hangs")
	}
	begin := time.Now()
	s.Close()
	if took := time.Since(begin); took > soon {
		t.Errorf("Close() took %s", took)
	}
}

func TestOpenDoesNotWaitForAHangingDatabase(t *testing.T) {
	proxy := storetest.NewProxy(t, migrated(t).App, "name: RoleRights")
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	begin := time.Now()
	if _, err := Open(ctx, proxy.Database); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
	if took := time.Since(begin); took > soon {
		t.Errorf("Open() took %s", took)
	}
}
