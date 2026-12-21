package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// rebuildFixture runs the fixture through the PRODUCTION ledger rebuild and
// returns the subscriptions it stored.
//
// Every assertion about what the demo app shows has to go through this, because
// the rebuild re-derives almost every subscription field from the transactions
// and overwrites anything a fixture could have set: BasePriceCents from
// GrossAmountCents, Status from tx.SubscriptionStatus, ShopName, ActivatedAt,
// ExpectedNextChargeDate, RiskState — and PlanName is hardcoded to "".
// Asserting on the fixture's own values would test a struct nothing reads.
func rebuildFixture(t *testing.T, seededAt time.Time, appID uuid.UUID) *mockSubscriptionRepoForDemo {
	t.Helper()

	txRepo := &mockTxRepo{transactions: DemoFixture(seededAt, appID)}
	subRepo := &mockSubscriptionRepoForDemo{}
	ledger := domainservice.NewLedgerService(txRepo, subRepo)

	if _, err := ledger.RebuildFromTransactions(context.Background(), appID, seededAt); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	return subRepo
}

// The point of seeding a demo app instead of fabricating numbers is that a
// developer can SEE each risk state and click into the stores behind it. If the
// fixture only produces SAFE stores, Revenue at Risk — the flagship report — is
// empty in the demo, which is exactly the thing demo mode exists to show.
//
// This asserts the STORED states, not service.NewRiskEngine().ClassifyRisk.
// There are two divergent implementations: risk_engine.go ClassifyRisk, which
// CLAUDE.md §13 calls authoritative and which short-circuits on terminal, frozen
// AND pending status before any days-past-due math, and entity/subscription.go
// ClassifyRisk, which has no status short-circuit at all. The rebuild calls the ENTITY one
// (ledger_service.go buildSubscriptionFromTransactions). Asserting the engine
// would let this test pass while the demo data said something else.
func TestDemoFixture_RebuildYieldsEveryRiskState(t *testing.T) {
	seededAt := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	subRepo := rebuildFixture(t, seededAt, uuid.New())

	seen := map[valueobject.RiskState][]string{}
	for _, sub := range subRepo.replaced {
		seen[sub.RiskState] = append(seen[sub.RiskState], sub.MyshopifyDomain)
	}

	for _, want := range []valueobject.RiskState{
		valueobject.RiskStateSafe,
		valueobject.RiskStateOneCycleMissed,
		valueobject.RiskStateTwoCyclesMissed,
		valueobject.RiskStateChurned,
	} {
		if len(seen[want]) == 0 {
			t.Errorf("no seeded store is %s; the demo cannot show that state (stored: %v)", want, seen)
		}
	}
}

// The fixture's risk states must survive the status short-circuits.
//
// Since F127 the rebuild classifies with service.RiskEngine, which resolves
// terminal, frozen and pending status BEFORE any timing math — so asserting that
// the stored state equals the engine's answer is now tautological and proves
// nothing. What is worth pinning is that the fixture does not depend on WHICH
// classifier runs: the timing-only path (entity.ClassifyRiskFromTiming) must
// reach the same verdict for every seeded store.
//
// That matters because the two paths still exist and the fixture is the thing a
// developer looks at. If a future store is added whose risk state depends on the
// status short-circuit — a FROZEN store showing a payment failure is the obvious
// one — this test fails and forces the author to decide deliberately rather than
// discover it on screen.
func TestDemoFixture_RiskStatesDoNotDependOnWhichClassifierRuns(t *testing.T) {
	seededAt := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	subRepo := rebuildFixture(t, seededAt, uuid.New())

	for _, sub := range subRepo.replaced {
		stored := sub.RiskState

		// Re-run the timing-only path over a copy and compare.
		timing := *sub
		timing.ClassifyRiskFromTiming(seededAt)

		if timing.RiskState != stored {
			t.Errorf("%s (status %q): the authoritative engine stores %s but the timing-only path says %s — this store's demo risk state depends on which classifier runs",
				sub.MyshopifyDomain, sub.Status, stored, timing.RiskState)
		}
	}
}

// Re-seeding on every enable is the whole reason the toggle deletes and rebuilds
// rather than unhiding: a fixture with literal dates shows a 2026 demo to a 2027
// user, with every store months past due and the dashboard reading as a dead app.
//
// Scoped to TRANSACTION dates deliberately. A SAFE store needs a FUTURE
// ExpectedNextChargeDate, which the rebuild derives, so "nothing after seededAt"
// is false for derived subscription dates and must not be asserted over them.
func TestDemoFixture_TransactionDatesAreRelativeAndNotInTheFuture(t *testing.T) {
	early := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	late := early.AddDate(1, 0, 0)
	appID := uuid.New()

	a := DemoFixture(early, appID)
	b := DemoFixture(late, appID)

	if len(a) != len(b) || len(a) == 0 {
		t.Fatalf("fixture size changed with seededAt: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i].ShopifyGID != b[i].ShopifyGID {
			t.Fatalf("row %d is not the same transaction across seedings: %q vs %q", i, a[i].ShopifyGID, b[i].ShopifyGID)
		}
		shift := b[i].TransactionDate.Sub(a[i].TransactionDate)
		if shift != late.Sub(early) {
			t.Errorf("%s: transaction_date shifted by %v, want %v — a literal date somewhere", a[i].ShopifyGID, shift, late.Sub(early))
		}
		if a[i].TransactionDate.After(early) {
			t.Errorf("%s: transaction_date is in the future relative to seeding", a[i].ShopifyGID)
		}
		if a[i].CreatedDate.After(early) {
			t.Errorf("%s: created_date is in the future relative to seeding", a[i].ShopifyGID)
		}
	}
}

// MRR is RECURRING only and usage revenue is USAGE only (CLAUDE.md §7), so a
// fixture with no USAGE row leaves every usage surface empty and a developer
// evaluating the app sees nothing where their own usage billing would be.
//
// Each USAGE and REFUND row must belong to a domain that ALSO has a RECURRING
// charge: the rebuild returns nil for a domain with no recurring transaction, so
// a usage-only store produces no subscription at all and vanishes silently.
func TestDemoFixture_CoversUsageAndRefundsOnRecurringStores(t *testing.T) {
	seededAt := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	appID := uuid.New()
	txs := DemoFixture(seededAt, appID)

	recurringDomains := map[string]bool{}
	byType := map[valueobject.ChargeType][]string{}
	for _, tx := range txs {
		byType[tx.ChargeType] = append(byType[tx.ChargeType], tx.MyshopifyDomain)
		if tx.ChargeType == valueobject.ChargeTypeRecurring {
			recurringDomains[tx.MyshopifyDomain] = true
		}
	}

	for _, want := range []valueobject.ChargeType{
		valueobject.ChargeTypeRecurring,
		valueobject.ChargeTypeUsage,
		valueobject.ChargeTypeRefund,
	} {
		if len(byType[want]) == 0 {
			t.Errorf("fixture has no %s transaction", want)
		}
	}

	for _, ct := range []valueobject.ChargeType{valueobject.ChargeTypeUsage, valueobject.ChargeTypeRefund} {
		for _, domain := range byType[ct] {
			if !recurringDomains[domain] {
				t.Errorf("%s on %s, which has no RECURRING charge — the rebuild produces no subscription for it, so the store disappears", ct, domain)
			}
		}
	}

	// detectBillingInterval needs two or more transactions and otherwise defaults
	// to MONTHLY, so an annual store with one charge is silently monthly. Setting
	// BillingInterval on the row takes precedence over the detection.
	for _, tx := range txs {
		if tx.ChargeType == valueobject.ChargeTypeRecurring && tx.BillingInterval == "" {
			t.Errorf("%s: recurring row has no BillingInterval; the rebuild would guess it", tx.ShopifyGID)
		}
	}
}

// Same input, same output (CLAUDE.md §8). uuid.New() or rand in the fixture would
// make two enables at the same instant produce different stores, and would make
// every assertion here flaky rather than wrong.
func TestDemoFixture_IsDeterministic(t *testing.T) {
	seededAt := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	appID := uuid.New()

	a := DemoFixture(seededAt, appID)
	b := DemoFixture(seededAt, appID)

	if len(a) != len(b) {
		t.Fatalf("two builds returned %d and %d transactions", len(a), len(b))
	}
	for i := range a {
		if *a[i] != *b[i] {
			t.Errorf("row %d differs between two builds at the same instant:\n  %+v\n  %+v", i, *a[i], *b[i])
		}
	}
}

// A seeded row carrying someone else's app_id is a cross-tenant leak with extra
// steps: it would be swept into that app's rebuild and counted in its MRR.
func TestDemoFixture_AllRowsBelongToTheGivenApp(t *testing.T) {
	seededAt := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	appID := uuid.New()

	for _, tx := range DemoFixture(seededAt, appID) {
		if tx.AppID != appID {
			t.Errorf("%s carries app_id %s, want %s", tx.ShopifyGID, tx.AppID, appID)
		}
		if tx.ShopifyGID == "" {
			t.Errorf("a fixture row has no shopify_gid; the transactions upsert keys on (app_id, shopify_gid)")
		}
	}
}

// transactions.id is a UUID PRIMARY KEY (migration 000004), and the upsert's
// conflict target is (app_id, shopify_gid) — so a duplicate id is NOT absorbed by
// ON CONFLICT and raises a primary-key violation that aborts the whole batch.
//
// The fixture derives each id from the transaction's GID, and the GID carries only
// the store handle and cycle number. Without appID in the derivation, every
// account's demo app mints the SAME transaction ids: the first account to enable
// demo mode succeeds and the second gets a 500, with Enable rolling its app back.
//
// The GID itself being shared across accounts is fine — migration 000048 dropped
// the global unique on shopify_gid in favour of (app_id, shopify_gid).
func TestDemoFixture_TransactionIDsAreScopedToTheApp(t *testing.T) {
	seededAt := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	mine := DemoFixture(seededAt, uuid.New())
	theirs := DemoFixture(seededAt, uuid.New())

	if len(mine) != len(theirs) || len(mine) == 0 {
		t.Fatalf("fixture sizes differ: %d vs %d", len(mine), len(theirs))
	}

	byID := map[uuid.UUID]string{}
	for _, tx := range mine {
		byID[tx.ID] = tx.ShopifyGID
	}
	for _, tx := range theirs {
		if gid, clash := byID[tx.ID]; clash {
			t.Fatalf("two accounts' demo apps mint the same transactions.id %s (%s and %s); the second Enable fails on the primary key",
				tx.ID, gid, tx.ShopifyGID)
		}
	}

	// Still deterministic per app: the same app seeded twice gets the same ids,
	// or re-enabling would leave orphans behind rather than updating in place.
	appID := uuid.New()
	a, b := DemoFixture(seededAt, appID), DemoFixture(seededAt, appID)
	for i := range a {
		if a[i].ID != b[i].ID {
			t.Errorf("row %d: the same app seeded twice got different ids", i)
		}
	}
}

// The fixture's fees and earnings dates must come from the production
// calculators, not from numbers chosen to look plausible.
//
// Two false claims stood here before: that zero fees are "the arithmetic the 0%
// tier actually produces" — CalculateProcessingFeeCents applies 2.9% at EVERY
// tier, so net equals gross nowhere — and that earnings become available 45 days
// after a charge, where DefaultEarningsDelayDays is 7 and a refund is available
// immediately. Both would have put the demo app's Fee Guard and earnings screens
// at odds with the engines that compute them, which is the one thing a seeded
// demo app is supposed to make impossible.
func TestDemoFixture_FeesAndEarningsMatchTheProductionCalculators(t *testing.T) {
	seededAt := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	calc := domainservice.NewEarningsCalculator()

	for _, tx := range DemoFixture(seededAt, uuid.New()) {
		// A demo app is created on the default 0% revenue-share tier, so the
		// revenue share is zero — but the processing fee is not.
		wantShare := valueobject.RevenueShareTierSmallDev0.CalculateRevenueShareCents(tx.GrossAmountCents)
		wantProcessing := valueobject.CalculateProcessingFeeCents(tx.GrossAmountCents)
		wantNet := tx.GrossAmountCents - wantShare - wantProcessing - tx.TaxOnFeesCents

		if tx.ShopifyFeeCents != wantShare {
			t.Errorf("%s: shopify fee %d, the 0%% tier computes %d", tx.ShopifyGID, tx.ShopifyFeeCents, wantShare)
		}
		if tx.ProcessingFeeCents != wantProcessing {
			t.Errorf("%s: processing fee %d, CalculateProcessingFeeCents computes %d (2.9%% applies at every tier)",
				tx.ShopifyGID, tx.ProcessingFeeCents, wantProcessing)
		}
		if tx.NetAmountCents != wantNet {
			t.Errorf("%s: net %d, gross minus fees is %d", tx.ShopifyGID, tx.NetAmountCents, wantNet)
		}

		wantAvailable := calc.CalculateAvailableDate(tx.ChargeType, tx.CreatedDate)
		if !tx.AvailableDate.Equal(wantAvailable) {
			t.Errorf("%s (%s): available_date %s, the earnings calculator says %s",
				tx.ShopifyGID, tx.ChargeType, tx.AvailableDate.Format("2006-01-02"), wantAvailable.Format("2006-01-02"))
		}
	}
}
