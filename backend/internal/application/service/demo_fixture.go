package service

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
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
//     in this codebase disagree exactly when a terminal status carries a recent
//     charge — risk_engine.go short-circuits to CHURNED, entity/subscription.go
//     has no status short-circuit and stores SAFE — and the rebuild calls the
//     entity one. Keeping the fixture out of that disagreement means the demo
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
// dated to the moment the developer switched it on. Ids are UUIDv5 over the
// transaction's own GID, so the same seeding produces the same rows.
//
// Fees are zero and net equals gross. That is not a shortcut: a demo app is
// created with the default 0% revenue-share tier (entity.NewApp →
// RevenueShareTierSmallDev0), so zero deductions is the arithmetic that tier
// actually produces. A demo app on a 15%/20% tier would need these filled in.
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

	// Earnings become available 45 days after the charge in Shopify's payout
	// cycle, so a recent charge is correctly PENDING in the demo's earnings view.
	availableAt := at.AddDate(0, 0, 45)
	earnings := entity.EarningsStatusAvailable
	if availableAt.After(seededAt) {
		earnings = entity.EarningsStatusPending
	}

	return &entity.Transaction{
		// Scoped to the app. transactions.id is a UUID PRIMARY KEY and the upsert's
		// conflict target is (app_id, shopify_gid), so a duplicate id is NOT absorbed
		// by ON CONFLICT — it raises a primary-key violation that aborts the batch.
		// Derived from the GID alone, every account's demo app would mint identical
		// ids and only the first account could ever enable demo mode. The GID itself
		// is shared across accounts and that is fine: migration 000048 dropped the
		// global unique on shopify_gid in favour of (app_id, shopify_gid).
		ID:              uuid.NewSHA1(uuid.NameSpaceDNS, []byte("lg-demo-tx-"+appID.String()+"-"+gid)),
		AppID:           appID,
		ShopifyGID:      gid,
		MyshopifyDomain: domain,
		ShopName:        store.shopName,
		ShopifyShopGID:  shopGID,
		ShopPlan:        "Shopify",
		ChargeType:      chargeType,
		// 0% revenue share and no processing fee — see DemoFixture's note.
		GrossAmountCents: amountCents,
		NetAmountCents:   amountCents,
		Currency:         "USD",
		TransactionDate:  at,
		CreatedAt:        seededAt,
		// SubscriptionGID is the AppSubscription GID; Shopify re-mints it on every
		// plan change, so it is NOT the subscription's identity — the domain is
		// (ADR-054). One per store here, since no seeded store changes plan.
		SubscriptionGID:    "gid://shopify/AppSubscription/lg-demo-" + store.handle,
		SubscriptionStatus: store.status,
		// Set explicitly: detectBillingInterval needs two or more transactions and
		// otherwise defaults to MONTHLY, so a one-charge annual store would be
		// silently monthly. The row's own value takes precedence over detection.
		BillingInterval: string(store.interval),
		CreatedDate:     at,
		AvailableDate:   availableAt,
		EarningsStatus:  earnings,
	}
}
