package persistence

import (
	"context"
	"fmt"
)

// ExpectedSchemaVersion is the migration head this binary was built against.
// Bump it in the SAME commit as the migration that adds it — Task 7 bumps it
// to 60, Task 9 to 61, Task 5 of the multi-instance phase 2 plan to 62, Task 3
// of the 2026-12-30 user-visible-defects plan (F47) to 63, webhook-deliveries
// part 1 (migration 000064, webhook_deliveries table) to 64, and so on.
// Leaving it stale between commits makes the guard test
// (TestExpectedSchemaVersionMatchesTheMigrationsOnDisk) red, and a red suite
// between tasks is indistinguishable from a broken one.
const ExpectedSchemaVersion int64 = 64

// SchemaBehindError means the applied schema version is lower than the
// version this binary expects. The binary must refuse to serve: it may rely
// on columns or tables that do not exist yet.
type SchemaBehindError struct {
	Expected int64
	Actual   int64
}

func (e *SchemaBehindError) Error() string {
	return fmt.Sprintf("schema behind binary: applied version %d, binary expects %d", e.Actual, e.Expected)
}

// verifyVersion is the pure comparison VerifyVersion delegates to. It takes
// no Migrator and touches no database, so the comparison itself — not any
// infrastructure around it — is what the tests exercise.
//
// The comparison is actual >= expected, NOT equality. A rolling deploy
// necessarily runs old binaries against a newer schema for the duration of
// the rollout: equality would make every old replica refuse to serve the
// instant a new migration lands, which defeats the rolling deploy this
// guard is meant to support. `>=` catches the one case this guard exists
// for — the binary ahead of the schema — and tolerates the forward-compatible
// one — the schema ahead of the binary.
func verifyVersion(actual int64, dirty bool) error {
	if dirty {
		return nil
	}
	if actual < ExpectedSchemaVersion {
		return &SchemaBehindError{Expected: ExpectedSchemaVersion, Actual: actual}
	}
	return nil
}

// VerifyVersion checks the currently applied schema version against
// ExpectedSchemaVersion and returns a *SchemaBehindError when the applied
// schema is older than the binary expects.
func (m *Migrator) VerifyVersion(ctx context.Context) error {
	version, dirty, err := m.m.Version()
	if err != nil {
		return fmt.Errorf("failed to read schema version: %w", err)
	}
	return verifyVersion(int64(version), dirty)
}
