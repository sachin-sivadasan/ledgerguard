package persistence

import (
	"regexp"
	"strings"
	"testing"
)

// A rebuild must not resurrect a store that was deliberately soft-deleted.
//
// entity.NewSubscription leaves DeletedAt nil, so every sync upserted NULL
// into deleted_at. With `deleted_at = EXCLUDED.deleted_at` in the SET list,
// that CLEARED the marker ProcessAppUninstalled had written — the uninstalled
// store reappeared on the next sync (F75).
//
// This is a SQL-text guard, like migration_retry_safety_test.go: the upsert
// runs against Postgres only, and the defect is one token in a string.
func TestSubscriptionUpsert_DoesNotClearSoftDelete(t *testing.T) {
	sql := subscriptionUpsertSQL

	if !strings.Contains(sql, "ON CONFLICT") {
		t.Fatal("subscriptionUpsertSQL is not an upsert any more; this guard needs rewriting")
	}

	// The bare assignment is the bug. COALESCE(EXCLUDED.x, subscriptions.x)
	// keeps an existing marker while still letting an explicit delete apply.
	bare := regexp.MustCompile(`(?m)^\s*deleted_at\s*=\s*EXCLUDED\.deleted_at\s*,?\s*$`)
	if bare.MatchString(sql) {
		t.Error("the upsert assigns deleted_at = EXCLUDED.deleted_at: a sync will clear a soft delete and resurrect an uninstalled store (F75)")
	}

	if !strings.Contains(sql, "COALESCE(EXCLUDED.deleted_at, subscriptions.deleted_at)") {
		t.Error("deleted_at is no longer preserved with COALESCE(EXCLUDED.deleted_at, subscriptions.deleted_at)")
	}
}

// Every other column SHOULD take the incoming value — the sync is the source
// of truth for them. If this stops holding, the guard above is hiding a
// broader change.
func TestSubscriptionUpsert_OtherColumnsStillTakeTheNewValue(t *testing.T) {
	for _, col := range []string{"status", "risk_state", "base_price_cents", "plan_name"} {
		want := col + " = EXCLUDED." + col
		if !strings.Contains(subscriptionUpsertSQL, want) {
			t.Errorf("the upsert no longer sets %q; a sync must still update it", want)
		}
	}
}
