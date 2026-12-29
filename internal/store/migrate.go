package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/migrations"
)

// queueVersion is the version of the tables of the job queue. A new one needs a migration of its own, with the rights that
// the portal needs. A test compares it with the one of the library.
const queueVersion = 8

// The job queue brings its own migrations. They run inside ours, so that there is one order, one lock and one version.
// Each of them is a transaction of its own. If one fails or is interrupted, the next attempt continues there.
func queueTables() *goose.Migration {
	return goose.NewGoMigration(7, &goose.GoFunc{RunDB: func(ctx context.Context, db *sql.DB) error {
		return migrateQueue(ctx, db, queueVersion)
	}}, nil)
}

func migrateQueue(ctx context.Context, db *sql.DB, version int) error {
	migrator, err := rivermigrate.New(riverdatabasesql.New(db), &rivermigrate.Config{Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		return err
	}
	_, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, &rivermigrate.MigrateOpts{TargetVersion: version})
	return err
}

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
		goose.WithSessionLocker(locker), goose.WithDisableGlobalRegistry(true), goose.WithGoMigrations(queueTables()))
	if err != nil {
		return fmt.Errorf("read the migrations: %w", err)
	}

	results, err := provider.Up(ctx)
	partial, failed := errors.AsType[*goose.PartialError](err)
	if failed {
		results = partial.Applied
	}
	for _, result := range results {
		logger.Info("migrated", "file", fileOf(result), "duration", result.Duration.String())
	}
	if failed {
		return fmt.Errorf("migrate the database: %s: %w", fileOf(partial.Failed), partial.Err)
	}
	if err != nil {
		return fmt.Errorf("migrate the database: %w", err)
	}
	current, target, err := provider.GetVersions(ctx)
	if err != nil {
		return fmt.Errorf("read the version of the database: %w", err)
	}
	if err := compareVersions(current, target); err != nil {
		return err
	}
	logger.Info("the database is current", "version", current)
	return nil
}

// fileOf names a migration. The one of the job queue has no file.
func fileOf(result *goose.MigrationResult) string { return cmp.Or(result.Source.Path, "the job queue") }
