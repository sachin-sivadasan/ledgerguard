package service

import (
	"context"
	"errors"
	"math/rand"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// The rebuild deleted every subscription for the app and then upserted the
// rebuilt set one at a time, outside a transaction. A failure partway through —
// a dropped connection, a restart, the process being killed — left the app with
// SOME of its subscriptions, and the dashboard showed that truncated set as
// fact. The sibling PlanLabelRepository.ReplaceAll already did this in one
// transaction.
//
// Both writes now go through ReplaceForApp, which owns the transaction.
func TestRebuild_LeavesTheOldSetIntactWhenTheWriteFails(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)

	existing := []*entity.Subscription{
		{ID: uuid.New(), AppID: appID, MyshopifyDomain: "already-there.myshopify.com"},
	}

	txRepo := &mockTxRepoForLedger{transactions: []*entity.Transaction{
		{
			ID:              uuid.New(),
			AppID:           appID,
			MyshopifyDomain: "shop-a.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  2999,
			Currency:        "USD",
			TransactionDate: now,
		},
	}}
	subRepo := &replaceFailingSubRepo{
		mockSubRepoForLedger: mockSubRepoForLedger{subscriptions: existing},
		replaceErr:           errors.New("write tcp: broken pipe"),
	}

	_, err := NewLedgerService(txRepo, subRepo).RebuildFromTransactions(context.Background(), appID, now)
	if err == nil {
		t.Fatal("expected the failure to surface")
	}

	if len(subRepo.subscriptions) != 1 || subRepo.subscriptions[0].MyshopifyDomain != "already-there.myshopify.com" {
		t.Errorf("the old set was destroyed by a failed rebuild: %+v", subRepo.subscriptions)
	}
	if subRepo.deleteCalls != 0 {
		t.Errorf("%d separate delete calls — the delete must be inside the replace", subRepo.deleteCalls)
	}
	if subRepo.upsertCalls != 0 {
		t.Errorf("%d separate upsert calls — the inserts must be inside the replace", subRepo.upsertCalls)
	}
}

// replaceFailingSubRepo fails ReplaceForApp without touching the stored set,
// which is what a rolled-back transaction looks like from the outside.
type replaceFailingSubRepo struct {
	mockSubRepoForLedger
	replaceErr  error
	replaceSeen int
}

func (m *replaceFailingSubRepo) ReplaceForApp(_ context.Context, _ uuid.UUID, subs []*entity.Subscription) error {
	m.replaceSeen++
	if m.replaceErr != nil {
		return m.replaceErr
	}
	m.subscriptions = subs
	return nil
}

func TestRebuild_ReplacesTheWholeSetInOneCall(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)

	txRepo := &mockTxRepoForLedger{transactions: []*entity.Transaction{
		{
			ID:              uuid.New(),
			AppID:           appID,
			MyshopifyDomain: "shop-a.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			NetAmountCents:  2999,
			Currency:        "USD",
			TransactionDate: now,
		},
	}}
	subRepo := &replaceFailingSubRepo{}

	result, err := NewLedgerService(txRepo, subRepo).RebuildFromTransactions(context.Background(), appID, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.SubscriptionsUpdated != 1 {
		t.Errorf("SubscriptionsUpdated = %d, want 1", result.SubscriptionsUpdated)
	}
	if subRepo.replaceSeen != 1 {
		t.Errorf("ReplaceForApp called %d times, want exactly 1", subRepo.replaceSeen)
	}
	if len(subRepo.subscriptions) != 1 {
		t.Errorf("stored %d subscriptions, want 1", len(subRepo.subscriptions))
	}
}

// sort.Slice is not stable, so recurring transactions sharing a TransactionDate
// can yield a different "latest" between runs over identical input — violating
// CLAUDE.md §8's "same input → same output", and now deciding which shopify_gid,
// base price and charge dates land on a SURVIVING row rather than a fresh one.
//
// Two elements may not reorder under an unstable sort; four will.
func TestRebuild_IsDeterministicWhenTransactionDatesTie(t *testing.T) {
	appID := uuid.New()
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	tieDate := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	tied := make([]*entity.Transaction, 0, 4)
	for i, gid := range []string{
		"gid://shopify/AppSubscription/aaa",
		"gid://shopify/AppSubscription/bbb",
		"gid://shopify/AppSubscription/ccc",
		"gid://shopify/AppSubscription/ddd",
	} {
		tied = append(tied, &entity.Transaction{
			ID:              uuid.New(),
			AppID:           appID,
			MyshopifyDomain: "tied.myshopify.com",
			ChargeType:      valueobject.ChargeTypeRecurring,
			// ShopifyGID is what breaks the date tie; SubscriptionGID is what
			// the tie decides (it becomes the subscription's identity GID).
			ShopifyGID:      "gid://shopify/AppTransaction/" + string(rune('a'+i)),
			SubscriptionGID: gid,
			NetAmountCents:  int64(1000 * (i + 1)),
			Currency:        "USD",
			TransactionDate: tieDate,
		})
	}

	// Permute the input each run. Reusing one slice hides the bug: sort.Slice
	// mutates in place, so after the first run every later run sees an already
	// sorted order and agrees with itself. A database hands rows back in
	// whatever order it likes, so "same input" means the same SET, not the same
	// order — and that is what CLAUDE.md §8 has to hold for.
	var first *entity.Subscription
	for run := 0; run < 25; run++ {
		// Seeded per run, so a failure is replayable from the run number in the
		// error message.
		rng := rand.New(rand.NewSource(int64(run)))
		shuffled := make([]*entity.Transaction, len(tied))
		copy(shuffled, tied)
		rng.Shuffle(len(shuffled), func(i, j int) {
			shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
		})

		subRepo := &replaceFailingSubRepo{}
		txRepo := &mockTxRepoForLedger{transactions: shuffled}

		if _, err := NewLedgerService(txRepo, subRepo).RebuildFromTransactions(context.Background(), appID, now); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if len(subRepo.subscriptions) != 1 {
			t.Fatalf("run %d: stored %d subscriptions, want 1", run, len(subRepo.subscriptions))
		}

		got := subRepo.subscriptions[0]
		if first == nil {
			first = got
			continue
		}
		if got.ShopifyGID != first.ShopifyGID || got.BasePriceCents != first.BasePriceCents {
			t.Fatalf("run %d chose a different transaction: gid %s vs %s, price %d vs %d",
				run, got.ShopifyGID, first.ShopifyGID, got.BasePriceCents, first.BasePriceCents)
		}
	}
}
