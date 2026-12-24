package persistence

import (
	"context"
	"strings"
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
)

// LatestOnOrBefore is the single-row finder for a pair's current display
// rate. Ordering by rate_date alone leaves the choice between a rate and its
// later correction (same rate_date, later observed_at) to the planner - this
// repo has already shipped three bugs of exactly that shape (F73, F83, the
// subscription-status finder). This is the ordering-determinism guard, and
// it is the one that matters most in this file.
func TestLatestOnOrBeforeOrdersByDateThenObservedAtDesc(t *testing.T) {
	src := readRepoSource(t, "fx_rate_repository.go")
	body := funcBody(t, src, "LatestOnOrBefore")

	if !strings.Contains(body, "ORDER BY rate_date DESC, observed_at DESC") {
		t.Error("LatestOnOrBefore's query does not ORDER BY rate_date DESC, observed_at DESC.\n" +
			"Without both keys, a corrected rate (same rate_date, later observed_at) and the " +
			"rate it corrected are returned in whichever order the planner happens to choose.")
	}
	if !strings.Contains(body, "LIMIT 1") {
		t.Error("LatestOnOrBefore's query has no LIMIT 1 - it must return exactly one row")
	}
}

// A valid Rate must never stand in for "no rate found" - that is the exact
// sentinel-value shape this codebase has paid for before. The caller-visible
// contract is ErrRateUnavailable, not pgx.ErrNoRows and not a nil/nil pair.
func TestLatestOnOrBeforeReturnsErrRateUnavailableNotPgxErrNoRows(t *testing.T) {
	src := readRepoSource(t, "fx_rate_repository.go")
	body := funcBody(t, src, "LatestOnOrBefore")

	if !strings.Contains(body, "currency.ErrRateUnavailable") {
		t.Error("LatestOnOrBefore never returns currency.ErrRateUnavailable")
	}
	if strings.Contains(body, "return nil, pgx.ErrNoRows") {
		t.Error("LatestOnOrBefore leaks pgx.ErrNoRows to its caller instead of translating it " +
			"to currency.ErrRateUnavailable")
	}
}

// UpsertBatch's conflict target must be the full primary key, and the table
// is append-only: a correction is always a NEW row with a later observed_at,
// never a rewrite of an existing one. DO UPDATE anywhere in this file would
// defeat that.
func TestUpsertBatchConflictsOnFullKeyAndNeverUpdates(t *testing.T) {
	src := readRepoSource(t, "fx_rate_repository.go")

	if !strings.Contains(src, "ON CONFLICT (base, quote, rate_date, observed_at) DO NOTHING") {
		t.Error("UpsertBatch's INSERT does not ON CONFLICT (base, quote, rate_date, observed_at) DO NOTHING " +
			"on the full primary key")
	}
	if strings.Contains(strings.ToUpper(stripLineComments(src)), "DO UPDATE") {
		t.Error("fx_rate_repository.go contains a DO UPDATE - fx_rates is append-only; " +
			"a corrected rate must be a new row with a later observed_at, never a rewrite")
	}
}

// Re-fetching a range we already hold must be a no-op. A chunked, multi-row
// INSERT is the required shape (see the brief) - this guards the batch size
// exists as a named constant rather than a magic number that drifts from the
// comment describing it.
func TestUpsertBatchChunksAtFiveHundredRows(t *testing.T) {
	src := readRepoSource(t, "fx_rate_repository.go")
	if !strings.Contains(src, "fxRateUpsertBatchSize = 500") {
		t.Error("UpsertBatch's chunk size is not a named constant of 500")
	}
}

// An empty slice is a no-op: no query, no panic, nil error. Exercised for
// real (not a text guard) against a repository with a nil pool - if the
// implementation reached the pool before checking length, this would panic
// rather than merely fail an assertion.
func TestUpsertBatchEmptySliceIsANoOp(t *testing.T) {
	repo := NewPostgresFXRateRepository(nil)

	err := repo.UpsertBatch(context.Background(), []currency.Rate{})
	if err != nil {
		t.Fatalf("UpsertBatch with empty slice returned %v, want nil", err)
	}

	err = repo.UpsertBatch(context.Background(), nil)
	if err != nil {
		t.Fatalf("UpsertBatch with nil slice returned %v, want nil", err)
	}
}
