package service

import (
	"context"
	"errors"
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
