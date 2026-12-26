package main

// migrationLockWaitLogMsg is logged immediately before the (single) call to
// golang-migrate's Up() on both paths that make it: runMigrateOnly
// (--migrate-only, the dedicated one-shot "migrate" compose job) and run()'s
// normal boot (every role, every time — see run()'s own comment at the
// migrator.Up() call site for why this is not only the one-shot job's
// concern). Up() takes a Postgres advisory lock (pg_advisory_lock) before
// applying anything and blocks on it INDEFINITELY if another migrator
// process already holds it, so without this line a blocked boot is
// indistinguishable from a hung one.
//
// Hoisted to one constant (2026-12-26) after the two call sites drifted
// apart in wording risk: main.go:174 and migrate_only.go:42 carried the
// same string as two independent literals, and
// TestNormalBootLogsBeforeMigratorUp only ever checked main.go's copy — a
// reword of one and not the other would have drifted silently. See that
// test's own comment for how it now resolves this identifier back to the
// literal below rather than only matching inline string literals.
const migrationLockWaitLogMsg = "waiting for migration lock (pg_advisory_lock held by golang-migrate); " +
	"this blocks indefinitely if another migrator process holds the lock"
