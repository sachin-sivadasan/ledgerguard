package persistence

import (
	"strings"
	"testing"
)

// This package has no database harness (see upsert_scoping_test.go's own
// comment), so ClaimSend's atomicity under real concurrency cannot be
// exercised here. What CAN be pinned is the query's shape: the single
// statement that makes a duplicate send lose, rather than a read-then-write
// pair that would leave a race window between them.
func TestClaimSendUsesOnConflictDoNothing(t *testing.T) {
	src := readRepoSource(t, "sent_notification_repository.go")
	body := funcBody(t, src, "ClaimSend")

	if !strings.Contains(body, "ON CONFLICT (user_id, app_id, sent_date, hour, kind) DO NOTHING") {
		t.Error("ClaimSend's INSERT does not ON CONFLICT (user_id, app_id, sent_date, hour, kind) DO NOTHING — " +
			"without the full key as the conflict target, a duplicate send could be admitted by a weaker " +
			"constraint, or the statement could fall back to a read-then-write race")
	}
	if !strings.Contains(body, "INSERT INTO sent_notifications") {
		t.Error("ClaimSend does not INSERT INTO sent_notifications")
	}
	// The claim decision must come from what the database actually did, not
	// from the absence of an error — a swallowed error on the conflict path
	// would report every retry as a fresh claim.
	if !strings.Contains(body, "RowsAffected()") {
		t.Error("ClaimSend does not derive its result from RowsAffected() — " +
			"claimed must mean \"this call's INSERT actually landed a row\", not merely \"no error\"")
	}
}

// Mirrors the processed_webhook_repository.go DeleteOlderThan shape so this
// type satisfies the same NamedAuditPruner signature.
func TestDeleteOlderThanDeletesFromSentNotificationsBySentAt(t *testing.T) {
	src := readRepoSource(t, "sent_notification_repository.go")
	body := funcBody(t, src, "DeleteOlderThan")

	if !strings.Contains(body, "DELETE FROM sent_notifications") {
		t.Error("DeleteOlderThan does not DELETE FROM sent_notifications")
	}
	if !strings.Contains(body, "sent_at < $1") {
		t.Error("DeleteOlderThan does not filter on sent_at < $1 — without it, every row " +
			"(including ones claimed moments ago) would be pruned, or nothing would be")
	}
}

// ReleaseSend is the escape hatch for a claim whose send totally failed. It
// must target the exact same key ClaimSend inserted, or it either releases
// the wrong row or leaves the failed claim stuck forever.
func TestReleaseSendDeletesByFullKey(t *testing.T) {
	src := readRepoSource(t, "sent_notification_repository.go")
	body := funcBody(t, src, "ReleaseSend")

	if !strings.Contains(body, "DELETE FROM sent_notifications") {
		t.Error("ReleaseSend does not DELETE FROM sent_notifications")
	}
	for _, col := range []string{"user_id = $1", "app_id = $2", "sent_date = $3", "hour = $4", "kind = $5"} {
		if !strings.Contains(body, col) {
			t.Errorf("ReleaseSend's DELETE does not filter on %q — it could release the wrong claim, "+
				"or every claim for the user/app", col)
		}
	}
}
