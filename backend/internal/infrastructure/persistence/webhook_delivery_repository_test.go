package persistence

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

// This package has no database harness (see upsert_scoping_test.go's own
// comment), so a real INSERT/SELECT round trip cannot be exercised here. Two
// things CAN be exercised without a database:
//
//  1. The SQL text's shape, the same way processed_webhook_repository_test.go
//     and sent_notification_repository_test.go pin theirs.
//  2. FindByAppID's uuid.Nil guard, which is ordinary Go control flow that
//     returns before the pool is ever touched — so it runs for real, against
//     a repository built with a nil pool, and actually proves the tenancy
//     guarantee rather than asserting it by reading the source.

func TestRecordInsertsIntoWebhookDeliveries(t *testing.T) {
	src := readRepoSource(t, "webhook_delivery_repository.go")
	body := funcBody(t, src, "Record")

	if !strings.Contains(body, "INSERT INTO webhook_deliveries") {
		t.Error("Record does not INSERT INTO webhook_deliveries")
	}
	// The nullable-app-id guarantee lives here: appIDParam is an untyped nil
	// when d.AppID is nil, which pgx sends as SQL NULL, not the zero UUID.
	if !strings.Contains(body, "var appIDParam interface{}") || !strings.Contains(body, "if d.AppID != nil") {
		t.Error("Record does not branch on d.AppID being nil before building its query parameter — " +
			"without that, an unverified delivery could be written with the zero UUID instead of SQL NULL, " +
			"and the zero UUID IS a value app_id = $1 can match")
	}
}

// FindByAppID's WHERE clause is plain equality, never an OR that could admit
// a NULL row. Combined with the uuid.Nil guard below, this is what makes an
// unverified delivery structurally unreturnable from an app-scoped query.
func TestFindByAppIDFiltersByExactAppID(t *testing.T) {
	src := readRepoSource(t, "webhook_delivery_repository.go")
	body := funcBody(t, src, "FindByAppID")

	if !strings.Contains(body, "FROM webhook_deliveries") {
		t.Error("FindByAppID does not select FROM webhook_deliveries")
	}
	if !strings.Contains(body, "WHERE app_id = $1") {
		t.Error("FindByAppID's WHERE clause is not the exact equality \"app_id = $1\" — " +
			"an OR app_id IS NULL, or a missing filter, would let an unverified delivery " +
			"leak into an app-scoped result")
	}
	if strings.Contains(body, "IS NULL") {
		t.Error("FindByAppID's query mentions IS NULL — an app-scoped read must never be able " +
			"to select the unattributed rows")
	}
}

// The executable half: calling FindByAppID with uuid.Nil must return before
// the pool is touched. The repository here has a nil pool, so if the guard
// were ever removed (or reordered after the query), this test would panic on
// a nil-pointer dereference instead of returning the expected error —
// failing loudly either way.
func TestFindByAppIDRefusesNilAppID(t *testing.T) {
	repo := &PostgresWebhookDeliveryRepository{}

	_, err := repo.FindByAppID(context.Background(), uuid.Nil, repository.WebhookDeliveryFilter{})
	if err != ErrNilAppIDNotAllowed {
		t.Fatalf("FindByAppID(uuid.Nil) = %v, want ErrNilAppIDNotAllowed — "+
			"the zero UUID must never be usable to query for unattributed (NULL app_id) deliveries", err)
	}
}

// FindByAppID's optional filters (From/To/Status/Provider) must be appended
// as additional AND predicates, never as an OR — an OR could admit a row
// that fails the app_id equality (e.g. "app_id = $1 OR status = $2" would
// match every failed delivery for every app). This is a text-shape test
// (see the package doc comment on why); TestFindByAppIDRefusesNilAppID below
// is this package's one executable proof for the same file.
func TestFindByAppIDFilterPredicatesAreANDed(t *testing.T) {
	src := readRepoSource(t, "webhook_delivery_repository.go")
	body := funcBody(t, src, "FindByAppID")

	for _, want := range []string{
		"AND received_at >= $",
		"AND received_at <= $",
		"AND status = $",
		"AND provider = $",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("FindByAppID does not build %q — a filter field would silently do nothing", want)
		}
	}
	if strings.Contains(body, " OR ") {
		t.Error("FindByAppID's query contains an OR — every filter predicate must be ANDed onto " +
			"the app_id equality, never OR'd, or a filter could loosen the tenancy guarantee")
	}
}

func TestDeleteOlderThanDeletesFromWebhookDeliveriesByReceivedAt(t *testing.T) {
	src := readRepoSource(t, "webhook_delivery_repository.go")
	body := funcBody(t, src, "DeleteOlderThan")

	if !strings.Contains(body, "DELETE FROM webhook_deliveries") {
		t.Error("DeleteOlderThan does not DELETE FROM webhook_deliveries")
	}
	if !strings.Contains(body, "received_at < $1") {
		t.Error("DeleteOlderThan does not filter on received_at < $1 — without it, every row " +
			"(including ones just recorded) would be pruned, or nothing would be")
	}
}
