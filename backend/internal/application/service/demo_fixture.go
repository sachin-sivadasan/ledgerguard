package service

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// demoDomainSuffix namespaces every seeded store.
//
// Shopify issues single-label handles (handle.myshopify.com), so a three-label
// domain cannot collide with a real shop — which matters because the transactions
// upsert keys on (app_id, shopify_gid) and the subscriptions upsert on
// (app_id, myshopify_domain). A collision would merge a real store with a fake
// one inside the developer's own app.
const demoDomainSuffix = ".demo.myshopify.com"

// demoStore describes one seeded store as OFFSETS, never dates.
//
// lastChargeDaysAgo and cycles are what produce the risk states: the rebuild sets
// ExpectedNextChargeDate to lastCharge + one interval, and the entity's
// ClassifyRisk maps days-past-due to SAFE (≤30), ONE_CYCLE_MISSED (≤60),
// TWO_CYCLES_MISSED (≤90) and CHURNED beyond. So a monthly store last charged 75
// days ago is ~45 days past due — one cycle missed. There is no way to set a risk
// state directly, and that is the point: the demo app's risk column is computed
// from its own transactions exactly as a real app's is.
type demoStore struct {
	handle            string
	shopName          string
	priceCents        int64
	interval          valueobject.BillingInterval
	cycles            int    // number of recurring charges
	lastChargeDaysAgo int    // offset of the most recent recurring charge
	status            string // tx.SubscriptionStatus — the rebuild copies it onto the subscription
	usageCents        int64  // 0 = no usage charge
	refundCents       int64  // 0 = no refund; stored as a negative amount
}

// demoStores is the seed. Eight stores, chosen to cover every risk state, both
// charge intervals, usage billing and a refund, at prices that read as a real
// indie Shopify app rather than as round test numbers.
//
// Two deliberate constraints:
//
//   - The one CANCELLED store's last charge is far enough back that the
//     days-past-due path ALSO says CHURNED. The two ClassifyRisk implementations
//     disagree on EVERY status short-circuit: risk_engine.go maps terminal to
//     CHURNED, frozen to ONE_CYCLE_MISSED and pending to SAFE before doing any
//     timing math, while entity/subscription.go has no status short-circuit at
//     all — and the rebuild calls the entity one. This fixture uses only ACTIVE
//     and CANCELLED, so keeping the cancelled store far past due is enough for
//     the two to agree HERE; adding a FROZEN store to demonstrate a payment
//     failure would reopen the question. Keeping the fixture out of that disagreement means the demo
//     stays honest whichever implementation runs, and that fixing the divergence
//     later does not silently change what the demo shows.
//   - Usage and refund rows only ever attach to a store that also has a recurring
//     charge. The rebuild returns no subscription for a domain with no RECURRING
//     transaction, so a usage-only store would vanish without an error.
var demoStores = []demoStore{
	// SAFE — charged this cycle, the common case.
	{handle: "aurora-threads", shopName: "Aurora Threads", priceCents: 4900, interval: valueobject.BillingIntervalMonthly, cycles: 8, lastChargeDaysAgo: 3, status: "ACTIVE"},
	{handle: "harbour-books", shopName: "Harbour Books", priceCents: 7900, interval: valueobject.BillingIntervalMonthly, cycles: 2, lastChargeDaysAgo: 11, status: "ACTIVE"},
	// SAFE on an annual plan — so the demo shows MRR normalising a yearly price.
	{handle: "brightleaf-coffee", shopName: "Brightleaf Coffee Co.", priceCents: 49000, interval: valueobject.BillingIntervalAnnual, cycles: 2, lastChargeDaysAgo: 120, status: "ACTIVE"},
	// SAFE with usage billing on top of the subscription.
	{handle: "foxglove-floral", shopName: "Foxglove Floral", priceCents: 14900, interval: valueobject.BillingIntervalMonthly, cycles: 6, lastChargeDaysAgo: 6, status: "ACTIVE", usageCents: 2340},
	// SAFE with a refund against an earlier charge.
	{handle: "gran-via-tiles", shopName: "Gran Via Tiles", priceCents: 2900, interval: valueobject.BillingIntervalMonthly, cycles: 5, lastChargeDaysAgo: 18, status: "ACTIVE", refundCents: 2900},
	// ONE_CYCLE_MISSED — ~45 days past due.
	{handle: "copper-kettle", shopName: "Copper Kettle Supply", priceCents: 9900, interval: valueobject.BillingIntervalMonthly, cycles: 4, lastChargeDaysAgo: 75, status: "ACTIVE"},
	// TWO_CYCLES_MISSED — ~75 days past due.
	{handle: "dunes-apparel", shopName: "Dunes Apparel", priceCents: 1900, interval: valueobject.BillingIntervalMonthly, cycles: 6, lastChargeDaysAgo: 105, status: "ACTIVE"},
	// CHURNED — cancelled, and ~180 days past due, so both risk paths agree.
	{handle: "everglade-pet", shopName: "Everglade Pet Co.", priceCents: 4900, interval: valueobject.BillingIntervalMonthly, cycles: 7, lastChargeDaysAgo: 210, status: "CANCELLED"},
}

// DemoFixture returns the transactions for a seeded demo app.
//
// Transactions only, and deliberately: the ledger rebuild derives one
// subscription per domain from them and overwrites every field a fixture could
// set — BasePriceCents from GrossAmountCents, Status from SubscriptionStatus,
// ShopName, ActivatedAt, ExpectedNextChargeDate, RiskState, and PlanName as "".
// Returning subscriptions would invite a caller to write rows the next rebuild
// replaces, and would let the fixture claim a risk state its own transactions
// contradict.
//
// Pure and deterministic: no I/O, no clock, no uuid.New, no rand. Every date is
// an offset from seededAt, so re-seeding on each enable always yields a demo
// dated to the moment the developer switched it on. Ids are UUIDv5 over the app
// id AND the transaction's GID — see the note on the ID field below for why the
// app id is load-bearing rather than decorative.
//
// Fees and earnings dates come from the PRODUCTION calculators, not from numbers
// chosen to look plausible. A demo app is created on the default 0%
// revenue-share tier (entity.NewApp → RevenueShareTierSmallDev0), so its revenue
// share is zero — but CalculateProcessingFeeCents applies 2.9% at every tier, so
// net is gross minus that, never gross. An earlier version of this comment
// claimed zero fees were "the arithmetic that tier actually produces", which was
// false and would have left the demo's Fee Guard reporting a 2.9% discrepancy on
// every row against the engine that computes it.
func DemoFixture(seededAt time.Time, appID uuid.UUID) []*entity.Transaction {
	var txs []*entity.Transaction

	for _, store := range demoStores {
		domain := store.handle + demoDomainSuffix
		shopGID := "gid://shopify/Shop/lg-demo-" + store.handle

		// Walk the charges oldest-first so the GID suffixes read in order.
		for cycle := 0; cycle < store.cycles; cycle++ {
			back := store.lastChargeDaysAgo + (store.cycles-1-cycle)*store.interval.DaysInCycle()
			at := seededAt.AddDate(0, 0, -back)

			txs = append(txs, demoTransaction(appID, domain, store, shopGID,
				fmt.Sprintf("recurring-%d", cycle+1),
				valueobject.ChargeTypeRecurring, store.priceCents, at, seededAt))
		}

		if store.usageCents > 0 {
			at := seededAt.AddDate(0, 0, -(store.lastChargeDaysAgo + 1))
			txs = append(txs, demoTransaction(appID, domain, store, shopGID,
				"usage-1", valueobject.ChargeTypeUsage, store.usageCents, at, seededAt))
		}

		if store.refundCents > 0 {
			at := seededAt.AddDate(0, 0, -(store.lastChargeDaysAgo + store.interval.DaysInCycle() - 2))
			txs = append(txs, demoTransaction(appID, domain, store, shopGID,
				"refund-1", valueobject.ChargeTypeRefund, -store.refundCents, at, seededAt))
		}
	}

	return txs
}

// demoTransaction builds one seeded row. amountCents is negative for a refund,
// which is how a refund reduces the ledger — REFUND is a charge type, not a flag
// on the charge it reverses (CLAUDE.md §7).
func demoTransaction(
	appID uuid.UUID,
	domain string,
	store demoStore,
	shopGID string,
	suffix string,
	chargeType valueobject.ChargeType,
	amountCents int64,
	at time.Time,
	seededAt time.Time,
) *entity.Transaction {
	gid := fmt.Sprintf("gid://partners/AppCharge/lg-demo-%s-%s", store.handle, suffix)

	// Delegated, not re-derived. EarningsCalculator holds the real rule — 7 days
	// for everything except a refund, which is available immediately — and an
	// earlier version of this function hardcoded 45 days for all four charge
	// types, citing a Shopify payout cycle that does not match it. Any rebuild
	// that re-runs ProcessTransactions over the demo rows would have silently
	// rewritten every available_date and flipped PENDING rows to AVAILABLE.
	earningsCalc := domainservice.NewEarningsCalculator()
	availableAt := earningsCalc.CalculateAvailableDate(chargeType, at)
	earnings := entity.EarningsStatusAvailable
	if availableAt.After(seededAt) {
		earnings = entity.EarningsStatusPending
	}

	// The 0% tier zeroes the revenue share; the 2.9% processing fee applies
	// regardless. No tax on fees — the demo has no tax jurisdiction configured,
	// which is the same state a newly connected real app is in.
	shopifyFee := valueobject.RevenueShareTierSmallDev0.CalculateRevenueShareCents(amountCents)
	processingFee := valueobject.CalculateProcessingFeeCents(amountCents)

	return &entity.Transaction{
		// Scoped to the app. transactions.id is a UUID PRIMARY KEY and the upsert's
		// conflict target is (app_id, shopify_gid), so a duplicate id is NOT absorbed
		// by ON CONFLICT — it raises a primary-key violation that aborts the batch.
		// Derived from the GID alone, every account's demo app would mint identical
		// ids and only the first account could ever enable demo mode. The GID itself
		// is shared across accounts and that is fine: migration 000048 dropped the
		// global unique on shopify_gid in favour of (app_id, shopify_gid).
		ID:                 uuid.NewSHA1(uuid.NameSpaceDNS, []byte("lg-demo-tx-"+appID.String()+"-"+gid)),
		AppID:              appID,
		ShopifyGID:         gid,
		MyshopifyDomain:    domain,
		ShopName:           store.shopName,
		ShopifyShopGID:     shopGID,
		ShopPlan:           "Shopify",
		ChargeType:         chargeType,
		GrossAmountCents:   amountCents,
		ShopifyFeeCents:    shopifyFee,
		ProcessingFeeCents: processingFee,
		TaxOnFeesCents:     0,
		NetAmountCents:     amountCents - shopifyFee - processingFee,
		Currency:           "USD",
		TransactionDate:    at,
		CreatedAt:          seededAt,
		// SubscriptionGID is the AppSubscription GID; Shopify re-mints it on every
		// plan change, so it is NOT the subscription's identity — the domain is
		// (ADR-054). One per store here, since no seeded store changes plan.
		SubscriptionGID:    "gid://shopify/AppSubscription/lg-demo-" + store.handle,
		SubscriptionStatus: store.status,
		// Set explicitly rather than left to detectBillingInterval. Today's annual
		// store has two charges, so detection would get it right anyway (avgDays >
		// 180); this is defence against a future one-charge store, which detection
		// silently calls MONTHLY. The row's own value takes precedence.
		BillingInterval: string(store.interval),
		CreatedDate:     at,
		AvailableDate:   availableAt,
		EarningsStatus:  earnings,
	}
}
