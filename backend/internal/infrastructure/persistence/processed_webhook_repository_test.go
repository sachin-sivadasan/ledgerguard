package persistence

import (
	"strings"
	"testing"
)

// This package has no database harness (see upsert_scoping_test.go's own
// comment), so ClaimDelivery's atomicity under real concurrency cannot be
// exercised here. What CAN be pinned is the query's shape: the single
// statement that makes a duplicate delivery lose, rather than a
// read-then-write pair that would leave a race window between them.
func TestClaimDeliveryUsesOnConflictDoNothing(t *testing.T) {
	src := readRepoSource(t, "processed_webhook_repository.go")
	body := funcBody(t, src, "ClaimDelivery")

	if !strings.Contains(body, "ON CONFLICT (provider, delivery_id) DO NOTHING") {
		t.Error("ClaimDelivery's INSERT does not ON CONFLICT (provider, delivery_id) DO NOTHING — " +
			"without the full key as the conflict target, a duplicate delivery could be admitted " +
			"by a weaker constraint, or the statement could fall back to a read-then-write race")
	}
	if !strings.Contains(body, "INSERT INTO processed_webhooks") {
		t.Error("ClaimDelivery does not INSERT INTO processed_webhooks")
	}
	// The claim decision must come from what the database actually did, not
	// from the absence of an error — a swallowed error on the conflict path
	// would report every retry as a fresh claim.
	if !strings.Contains(body, "RowsAffected()") {
		t.Error("ClaimDelivery does not derive its result from RowsAffected() — " +
			"claimed must mean \"this call's INSERT actually landed a row\", not merely \"no error\"")
	}
}

// Mirrors the audit_log_repository.go / audit_repository.go DeleteOlderThan
// shape so this type satisfies the same NamedAuditPruner signature.
func TestDeleteOlderThanDeletesFromProcessedWebhooksByProcessedAt(t *testing.T) {
	src := readRepoSource(t, "processed_webhook_repository.go")
	body := funcBody(t, src, "DeleteOlderThan")

	if !strings.Contains(body, "DELETE FROM processed_webhooks") {
		t.Error("DeleteOlderThan does not DELETE FROM processed_webhooks")
	}
	if !strings.Contains(body, "processed_at < $1") {
		t.Error("DeleteOlderThan does not filter on processed_at < $1 — without it, every row " +
			"(including ones claimed moments ago) would be pruned, or nothing would be")
	}
}
