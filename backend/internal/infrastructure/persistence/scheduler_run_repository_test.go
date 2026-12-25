package persistence

import (
	"strings"
	"testing"
)

// This package has no database harness (see upsert_scoping_test.go's own
// comment) -- no testcontainers, no dockertest, no pgxmock -- so ClaimRun's
// atomicity under concurrency cannot be exercised against a real table here.
// Instead this guards the SQL's SHAPE: the WHERE on the DO UPDATE is the
// entire difference between a claim and a plain upsert. Without it, every
// caller's INSERT ... ON CONFLICT DO UPDATE succeeds, every caller is told
// RowsAffected() == 1, and the nightly catch-up would run once per instance
// (or once per racing goroutine) instead of once per (name, date).
func TestClaimRunUpdatesOnlyWhenAdvancingTheDate(t *testing.T) {
	src := readRepoSource(t, "scheduler_run_repository.go")
	body := funcBody(t, src, "ClaimRun")

	if !strings.Contains(body, "WHERE scheduler_runs.last_run_date < $2") {
		t.Error("ClaimRun's query does not WHERE scheduler_runs.last_run_date < $2 on the DO UPDATE.\n" +
			"Without that WHERE, every caller's upsert succeeds and ClaimRun reports a claim " +
			"to all of them, so the nightly catch-up runs once per instance instead of once per date.")
	}
	if !strings.Contains(body, "ON CONFLICT (name) DO UPDATE") {
		t.Error("ClaimRun's query does not ON CONFLICT (name) DO UPDATE — the conflict target " +
			"must be the scheduler's name (the table's primary key), not some other column")
	}
}

// claimed must be derived from RowsAffected(), not from the absence of an
// error — an INSERT ... ON CONFLICT DO UPDATE ... WHERE that matches zero
// rows still returns a nil error; only the affected-row count distinguishes
// "I claimed it" from "someone else already did".
func TestClaimRunReportsClaimedFromRowsAffected(t *testing.T) {
	src := readRepoSource(t, "scheduler_run_repository.go")
	body := funcBody(t, src, "ClaimRun")

	if !strings.Contains(body, "RowsAffected() == 1") {
		t.Error("ClaimRun does not derive claimed from tag.RowsAffected() == 1")
	}
}

// LastRunDate is the watermark READ the scheduler must use to gate a tick
// BEFORE doing any work — see daily_catchup_scheduler.go's check(). Without
// a real SELECT against the table (and a real ok=false on no rows, not a
// swallowed error), the scheduler has nothing to read before the loop, and
// the only remaining gate is the hourly floor, which lets a sweep run on
// every tick for the rest of the day.
func TestLastRunDateReadsFromSchedulerRunsAndTreatsNoRowsAsNeverRun(t *testing.T) {
	src := readRepoSource(t, "scheduler_run_repository.go")
	body := funcBody(t, src, "LastRunDate")

	if !strings.Contains(body, "SELECT last_run_date FROM scheduler_runs WHERE name = $1") {
		t.Error("LastRunDate does not SELECT last_run_date FROM scheduler_runs WHERE name = $1")
	}
	if !strings.Contains(body, "pgx.ErrNoRows") {
		t.Error("LastRunDate does not check for pgx.ErrNoRows — a scheduler that has never run " +
			"must come back as ok=false, not as an error that aborts the caller's tick")
	}
	if !strings.Contains(body, "return time.Time{}, false, nil") {
		t.Error("LastRunDate's no-rows case does not return ok=false with a nil error")
	}
}
