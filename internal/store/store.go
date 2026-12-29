// Package store holds the queries. No other package talks to the database.
package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/store/generated"
	"github.com/aafeher/gopura/migrations"
)

var (
	// ErrNewerSchema means that a newer release has already changed the database.
	ErrNewerSchema = errors.New("the database belongs to a newer release")
	// ErrOlderSchema means that migrations of this release are missing.
	ErrOlderSchema = errors.New(`the database is not up to date, run "gopura migrate" first`)
	// ErrTooManyRights means that the portal could change tables, and so also the log.
	ErrTooManyRights = errors.New("the database role of the portal has too many rights, use gopura_app")
)

// Together less than the time that Docker gives a container to stop, because a stop request waits for Open.
const (
	openTimeout    = 5 * time.Second
	connectTimeout = 3 * time.Second
	closeTimeout   = time.Second
)

// Store runs the queries of the portal.
type Store struct {
	pool    *pgxpool.Pool
	queries *generated.Queries
	// jobs only adds jobs. Work does them.
	jobs *river.Client[pgx.Tx]
}

// Open connects the portal to its database. It refuses a schema of another release and a role with too many rights.
func Open(ctx context.Context, db config.Database) (*Store, error) {
	return open(ctx, db, migrations.FS)
}

func open(ctx context.Context, db config.Database, files fs.FS) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(db.URL)
	if err != nil {
		return nil, fmt.Errorf("read the address of the database: %w", err)
	}
	cfg.ConnConfig.Password = db.Password.Reveal()
	// Otherwise a lost attempt keeps its place in the pool for 2 minutes.
	cfg.ConnConfig.ConnectTimeout = connectTimeout
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect to the database: %w", err)
	}
	jobs, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("prepare the job queue: %w", err)
	}
	s := &Store{pool: pool, queries: generated.New(pool), jobs: jobs}

	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	if err := errors.Join(s.checkRights(ctx), s.checkVersion(ctx, files)); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// Ping reports whether the database answers.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.pool.Ping(ctx); err != nil {
		return fmt.Errorf("reach the database: %w", err)
	}
	return nil
}

// Close closes all connections. It waits only briefly for busy ones: if the database hangs, the driver needs
// 15 seconds to give up. The process ends anyway.
func (s *Store) Close() {
	closed := make(chan struct{})
	go func() {
		s.pool.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(closeTimeout):
	}
}

func (s *Store) checkRights(ctx context.Context) error {
	rights, err := s.queries.RoleRights(ctx)
	if err != nil {
		return fmt.Errorf("read the rights of the database role: %w", err)
	}
	switch {
	case rights.Server:
		return fmt.Errorf("%w: it has rights over the whole server", ErrTooManyRights)
	case rights.Owner:
		return fmt.Errorf("%w: it owns tables, a schema or a database", ErrTooManyRights)
	// After Owner, because the owner of a database is always a member of pg_database_owner.
	case rights.OtherRoles:
		return fmt.Errorf("%w: it is a member of another role", ErrTooManyRights)
	case rights.CreateObjects:
		return fmt.Errorf("%w: it can create tables or schemas", ErrTooManyRights)
	case rights.ChangeTables:
		return fmt.Errorf("%w: it can empty tables, add triggers or change the schema version", ErrTooManyRights)
	}
	return nil
}

func (s *Store) checkVersion(ctx context.Context, files fs.FS) error {
	want, err := latestVersion(files)
	if err != nil {
		return err
	}
	const undefinedTable = "42P01"
	got, err := s.queries.SchemaVersion(ctx)
	if missing, ok := errors.AsType[*pgconn.PgError](err); ok && missing.Code == undefinedTable {
		return fmt.Errorf("%w: it is empty", ErrOlderSchema)
	}
	if err != nil {
		return fmt.Errorf("read the version of the database: %w", err)
	}
	return compareVersions(got, want)
}

func compareVersions(got, want int64) error {
	switch {
	case got > want:
		return fmt.Errorf("%w: it has version %d, this program knows %d", ErrNewerSchema, got, want)
	case got < want:
		return fmt.Errorf("%w: it has version %d, this program needs %d", ErrOlderSchema, got, want)
	}
	return nil
}

func latestVersion(files fs.FS) (int64, error) {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return 0, fmt.Errorf("list the migrations: %w", err)
	}
	var latest int64
	for _, name := range names {
		version, err := goose.NumericComponent(name)
		if err != nil {
			return 0, fmt.Errorf("read the number of %s: %w", name, err)
		}
		latest = max(latest, version)
	}
	return latest, nil
}
