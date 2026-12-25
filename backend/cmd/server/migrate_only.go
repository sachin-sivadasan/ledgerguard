package main

import (
	"fmt"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/config"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"go.uber.org/zap"
)

// runMigrateOnly runs database migrations to completion, logs the resulting
// schema version, and returns. It backs the --migrate-only flag, which the
// dedicated "migrate" compose service uses to apply migrations exactly once;
// every role service then waits on that service's successful exit
// (depends_on: condition: service_completed_successfully) instead of each
// instance racing migrator.Up() at its own boot.
//
// This does not replace the in-process VerifyVersion check that normal boot
// (run(), without the flag) still performs — that check is what stops a
// binary serving on a schema behind it, including during a rolling deploy
// where old and new replicas are briefly up together. This function only
// applies the migrations; it does not verify a caller's own version against
// them.
func runMigrateOnly(cfg *config.Config) error {
	if cfg.Database.MigrationsPath == "" {
		return fmt.Errorf("--migrate-only requires a configured migrations path (DB_MIGRATIONS_PATH)")
	}

	migrator, err := persistence.NewMigrator(cfg.Database.DSN(), cfg.Database.MigrationsPath)
	if err != nil {
		return fmt.Errorf("failed to initialize migrator: %w", err)
	}
	defer migrator.Close()

	// golang-migrate's Up() takes a Postgres advisory lock (pg_advisory_lock)
	// before applying anything, and blocks on it INDEFINITELY if another
	// migrator already holds it. With N instances previously each calling
	// Up() at boot, that wait was completely silent — a blocked boot looked
	// hung, not like something was waiting on a lock. This line is the fix:
	// it is logged before Up() is invoked, not after, so the wait itself is
	// visible even if it never returns.
	zap.L().Info("waiting for migration lock (pg_advisory_lock held by golang-migrate); " +
		"this blocks indefinitely if another migrator process holds the lock")

	if err := migrator.Up(); err != nil {
		return fmt.Errorf("failed to run migrations: %w", err)
	}

	version, dirty, err := migrator.Version()
	if err != nil {
		return fmt.Errorf("migrations applied, but failed to read the resulting schema version: %w", err)
	}

	zap.L().Info("migrations applied successfully",
		zap.Uint("schema_version", version),
		zap.Bool("dirty", dirty))

	return nil
}
