// Package store holds the queries. No other package talks to the database.
package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/migrations"
)

// ErrNewerSchema means that a newer release has already changed the database.
var ErrNewerSchema = errors.New("the database belongs to a newer release")

// Migrate brings the database to the version of this program. If another process is doing that, it waits.
func Migrate(ctx context.Context, db config.Database, logger *slog.Logger) error {
	return migrate(ctx, db, migrations.FS, logger)
}

func migrate(ctx context.Context, db config.Database, files fs.FS, logger *slog.Logger) error {
	cfg, err := pgx.ParseConfig(db.URL)
	if err != nil {
		return fmt.Errorf("read the address of the database: %w", err)
	}
	cfg.Password = db.Password.Reveal()
	conn := stdlib.OpenDB(*cfg)
	defer func() { _ = conn.Close() }()

	// Try every second, for up to 5 minutes.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return fmt.Errorf("prepare the lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, files,
		goose.WithSessionLocker(locker), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return fmt.Errorf("read the migrations: %w", err)
	}

	results, err := provider.Up(ctx)
	partial, failed := errors.AsType[*goose.PartialError](err)
	if failed {
		results = partial.Applied
	}
	for _, result := range results {
		logger.Info("migrated", "file", result.Source.Path, "duration", result.Duration.String())
	}
	if failed {
		return fmt.Errorf("migrate the database: %s: %w", partial.Failed.Source.Path, partial.Err)
	}
	if err != nil {
		return fmt.Errorf("migrate the database: %w", err)
	}
	current, target, err := provider.GetVersions(ctx)
	if err != nil {
		return fmt.Errorf("read the version of the database: %w", err)
	}
	if current > target {
		return fmt.Errorf("%w: it has version %d, this program knows %d", ErrNewerSchema, current, target)
	}
	logger.Info("the database is current", "version", current)
	return nil
}
