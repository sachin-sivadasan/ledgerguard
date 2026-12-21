package persistence

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every table in THIS package that carries both app_id and shopify_gid is
// per-app data. The scan is package-local by design and does not reach
// internal/revenue_api/.../usage_status_repository.go, which still has the same
// unscoped upsert on a table with no app_id column at all — tracked as F70 in
// docs/DERIVATION_FINDINGS.md, since fixing it needs a schema change. An ON CONFLICT on shopify_gid alone makes one app's upsert
// update ANOTHER app's row — silently, with no error — so a sync that reports
// success can move rows between tenants (ADR-048, migrations 45 and 48).
//
// This guards the shape rather than the database, because this package has no
// DB harness: the mistake is easy to reintroduce by copying a nearby query.
func TestUpsertsAreScopedByAppID(t *testing.T) {
	unscoped := regexp.MustCompile(`ON CONFLICT \(shopify_gid\)`)

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package dir: %v", err)
	}

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(filepath.Clean(name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if unscoped.MatchString(line) {
				t.Errorf("%s:%d: ON CONFLICT (shopify_gid) is not app-scoped; use (app_id, shopify_gid)", name, i+1)
			}
		}
	}
}

// readSource returns a file from this package, for the shape guards below.
func readSource(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Clean(name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(src)
}

// A subscription's identity is its shop domain, not its Shopify subscription
// GID. Transaction.SubscriptionGID comes from node.ChargeID — the AppSubscription
// GID — and Shopify mints a new one on every plan change, while the rebuild
// groups transactions by domain. Keying on the GID would delete a live store's
// row on every upgrade and cascade its subscription_events away (F3, ADR-054).
func TestSubscriptionUpsertIsKeyedOnDomain(t *testing.T) {
	if !strings.Contains(subscriptionUpsertSQL, "ON CONFLICT (app_id, myshopify_domain)") {
		t.Error("conflict target is not (app_id, myshopify_domain)")
	}
	// The GID is now a mutable attribute, not the key.
	if !strings.Contains(subscriptionUpsertSQL, "shopify_gid = EXCLUDED.shopify_gid") {
		t.Error("shopify_gid is not updated on conflict; a plan change would leave it stale")
	}
	// A surviving row must keep its primary key and its ingestion date, or its
	// subscription_events detach and StartDate() moves.
	for _, forbidden := range []string{"id = EXCLUDED.id", "created_at = EXCLUDED.created_at"} {
		if strings.Contains(subscriptionUpsertSQL, forbidden) {
			t.Errorf("%q in the SET list destroys row identity", forbidden)
		}
	}
}

// ReplaceForApp must prune the stores that are gone, not delete every row and
// re-insert — the unconditional delete is what cascaded subscription_events away.
func TestReplaceForAppPrunesRatherThanDeletesAll(t *testing.T) {
	// Scoped to ReplaceForApp's own body: DeleteByAppID legitimately deletes
	// every row for the app, and reading the whole file would flag it.
	src := readSource(t, "subscription_repository.go")
	const marker = "func (r *PostgresSubscriptionRepository) ReplaceForApp("
	start := strings.Index(src, marker)
	if start < 0 {
		t.Fatal("ReplaceForApp not found")
	}
	body := src[start:]
	if end := strings.Index(body[len(marker):], "\nfunc "); end >= 0 {
		body = body[:len(marker)+end]
	}

	if strings.Contains(body, "DELETE FROM subscriptions WHERE app_id = $1`") {
		t.Error("ReplaceForApp still deletes every row for the app")
	}
	if !strings.Contains(body, "myshopify_domain <> ALL($2::text[])") {
		t.Error("leftover prune is not scoped to domains outside the incoming set")
	}
}

// Migration 49 drops UNIQUE (app_id, shopify_gid) from subscriptions. It must stay
// dropped while the upsert's conflict target is the domain: a GID conflict is then
// unhandled, so it raises unique_violation and aborts the whole ReplaceForApp
// transaction — and because the rebuild is deterministic, it aborts again on every
// later sync, freezing the app's subscriptions until someone edits the database.
// Reachable via a renamed shop, which groups one store under two domains.
func TestMigration49DropsTheSubscriptionGIDConstraint(t *testing.T) {
	src := readSource(t, "../../../migrations/000049_subscription_identity_per_domain.up.sql")

	if !strings.Contains(src, "DROP CONSTRAINT IF EXISTS subscriptions_app_id_shopify_gid_key") {
		t.Error("migration 49 does not drop subscriptions_app_id_shopify_gid_key; a GID collision would abort every rebuild")
	}
	if !strings.Contains(src, "ADD CONSTRAINT subscriptions_app_id_domain_key UNIQUE (app_id, myshopify_domain)") {
		t.Error("migration 49 does not add the domain identity constraint")
	}
}

// A renamed shop reports a new myshopify_domain, but the transactions upsert used to
// leave the stored domain frozen at first ingest — so the rebuild grouped one store
// under two domains and produced two subscriptions carrying the same Shopify GID.
func TestTransactionUpsertUpdatesTheDomain(t *testing.T) {
	src := readSource(t, "transaction_repository.go")
	if strings.Count(src, "myshopify_domain = EXCLUDED.myshopify_domain") != 2 {
		t.Error("a renamed shop would keep its old domain on existing transactions, splitting it into two subscription groups")
	}
}

// Every SELECT in app_repository.go must read is_demo, and the INSERT must write
// it. A demo app is an ordinary apps row distinguished only by this column, and
// the decisions that depend on it (exclusion from aggregates, from the plan's app
// limit, from onboarding's "has apps" test, from both schedulers) all read it off
// an entity.App that some scan path produced. A scan path that forgets the column
// yields IsDemo == false with no error, which is indistinguishable from a real
// app — so the demo app is counted in a developer's MRR, mailed about, and synced.
//
// The scan paths are easy to miss because there are five of them, each with its
// own hand-written column list and its own Scan argument order.
func TestAppRepositoryReadsIsDemoOnEveryPath(t *testing.T) {
	src := readSource(t, "app_repository.go")

	selects := 0
	for _, stmt := range strings.Split(src, "SELECT ")[1:] {
		selects++
		cols, _, _ := strings.Cut(stmt, "FROM apps")
		if !strings.Contains(cols, "is_demo") {
			t.Errorf("a SELECT in app_repository.go does not read is_demo: %q", strings.TrimSpace(cols))
		}
	}
	if selects == 0 {
		t.Fatal("found no SELECT statements in app_repository.go — the scan changed shape")
	}

	insert, _, found := strings.Cut(src, "VALUES")
	if !found {
		t.Fatal("found no INSERT in app_repository.go")
	}
	if _, after, _ := strings.Cut(insert, "INSERT INTO apps ("); !strings.Contains(after, "is_demo") {
		t.Error("the apps INSERT does not write is_demo; a seeded app would be created as a real one")
	}
}
