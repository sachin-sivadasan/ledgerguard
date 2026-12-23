package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	domainentity "github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	reventity "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/domain/entity"
)

// --- fakes ---

type pruneSubRepo struct {
	repository.SubscriptionRepository
	subs []*domainentity.Subscription
}

func (r *pruneSubRepo) FindByAppID(context.Context, uuid.UUID) ([]*domainentity.Subscription, error) {
	return r.subs, nil
}

type pruneTxRepo struct {
	repository.TransactionRepository
}

func (r *pruneTxRepo) FindByAppID(context.Context, uuid.UUID, time.Time, time.Time) ([]*domainentity.Transaction, error) {
	return nil, nil
}

type pruneStatusRepo struct {
	mockStatusRepo
	upserted []*reventity.SubscriptionStatus
}

func (r *pruneStatusRepo) UpsertBatch(_ context.Context, ss []*reventity.SubscriptionStatus) error {
	r.upserted = append(r.upserted, ss...)
	return nil
}

func sub(gid, domain string) *domainentity.Subscription {
	return &domainentity.Subscription{
		ID: uuid.New(), AppID: uuid.Nil, ShopifyGID: gid,
		MyshopifyDomain: domain, Status: "ACTIVE", RiskState: valueobject.RiskStateSafe,
	}
}

func buildWith(t *testing.T, subs []*domainentity.Subscription) (*pruneStatusRepo, uuid.UUID) {
	t.Helper()
	status := &pruneStatusRepo{}
	b := NewReadModelBuilder(&pruneSubRepo{subs: subs}, &pruneTxRepo{}, status, &mockUsageRepoForDemo{})
	appID := uuid.New()
	if err := b.RebuildForApp(context.Background(), appID); err != nil {
		t.Fatalf("RebuildForApp: %v", err)
	}
	return status, appID
}

// The read model is a mirror of the write model, and it only ever grew:
// rebuildSubscriptionStatuses upserted and never pruned, while
// DeleteByAppID ("for rebuild") had zero callers.
//
// shopify_gid is mutable since ADR-054, so every plan change stranded a row
// under the retired GID. The only unique index is (app_id, shopify_gid) and
// the domain is indexed non-uniquely, so two rows then shared
// (app_id, myshopify_domain): GetByDomain is a single-row QueryRow with no
// ORDER BY, so Postgres picks; GetByDomains and GetByAppID return the store
// TWICE with two different risk states. All HTTP 200, no staleness signal
// (F79).
func TestRebuild_PrunesRowsThisRebuildDidNotProduce(t *testing.T) {
	status, appID := buildWith(t, []*domainentity.Subscription{
		sub("gid://shopify/AppSubscription/NEW", "shop.myshopify.com"),
	})

	if status.pruneCalls != 1 {
		t.Fatalf("prune called %d times, want 1 — without it the retired GID's row survives forever", status.pruneCalls)
	}
	if len(status.prunedKeep) != 1 || status.prunedKeep[0] != "gid://shopify/AppSubscription/NEW" {
		t.Errorf("keep-set = %v, want exactly the current GID", status.prunedKeep)
	}
	_ = appID
}

// An app with no subscriptions must end with no rows. <> ALL('{}') is true
// for every row, which is the correct answer, not an accident.
func TestRebuild_EmptyWriteModelPrunesEverything(t *testing.T) {
	status, _ := buildWith(t, nil)

	if status.pruneCalls != 1 {
		t.Fatalf("prune called %d times for an app with no subscriptions, want 1", status.pruneCalls)
	}
	if len(status.prunedKeep) != 0 {
		t.Errorf("keep-set = %v, want empty so every row for the app is removed", status.prunedKeep)
	}
}

// The keep-set must be every current GID, not just the first.
func TestRebuild_KeepsEveryCurrentSubscription(t *testing.T) {
	status, _ := buildWith(t, []*domainentity.Subscription{
		sub("gid://shopify/AppSubscription/A", "a.myshopify.com"),
		sub("gid://shopify/AppSubscription/B", "b.myshopify.com"),
		sub("gid://shopify/AppSubscription/C", "c.myshopify.com"),
	})

	if len(status.prunedKeep) != 3 {
		t.Fatalf("keep-set has %d entries, want 3 — a short keep-set DELETES live rows", len(status.prunedKeep))
	}
	seen := map[string]bool{}
	for _, g := range status.prunedKeep {
		seen[g] = true
	}
	for _, want := range []string{"gid://shopify/AppSubscription/A", "gid://shopify/AppSubscription/B", "gid://shopify/AppSubscription/C"} {
		if !seen[want] {
			t.Errorf("%s is missing from the keep-set and would be deleted", want)
		}
	}
}

// A failed prune leaves stale duplicates — the pre-existing behaviour — but
// the fresh rows are already written and correct, so failing the whole
// rebuild would be a regression.
func TestRebuild_PruneFailureDoesNotFailTheRebuild(t *testing.T) {
	status := &pruneStatusRepo{}
	status.pruneErr = errors.New("deadlock detected")
	b := NewReadModelBuilder(
		&pruneSubRepo{subs: []*domainentity.Subscription{sub("gid://shopify/AppSubscription/A", "a.myshopify.com")}},
		&pruneTxRepo{}, status, &mockUsageRepoForDemo{},
	)

	if err := b.RebuildForApp(context.Background(), uuid.New()); err != nil {
		t.Fatalf("a failed prune failed the whole rebuild: %v", err)
	}
	if len(status.upserted) != 1 {
		t.Errorf("the fresh rows were not written: %d upserted", len(status.upserted))
	}
}
