package service

import (
	"context"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// NOTE: the domain layer keeps ZERO infrastructure/third-party deps (CLAUDE.md §3), so
// these breadcrumbs use the stdlib logger — zap.RedirectStdLog (installed in main) still
// renders them as structured ECS JSON at runtime, without a domain→infra import.

// SyncHistoryStart is the floor date for a FULL sync/rebuild — an arbitrary early date
// comfortably before any real app transaction (no monetized data exists before an app's
// first sale, which is well after this floor). Using it as the `from` pulls an app's
// ENTIRE history — "from the beginning" — rather than a trailing window: for the Partner
// API fetch, cursor pagination + the createdAtMin filter return every transaction from
// this date; for the DB reads (rebuild / snapshot backfill) it selects all stored rows.
// So no real transaction is truncated. Incremental catch-up syncs still fetch a small
// LookbackDays delta.
var SyncHistoryStart = time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC)

// LedgerRebuildResult contains the result of a ledger rebuild
type LedgerRebuildResult struct {
	AppID                uuid.UUID
	SubscriptionsUpdated int
	TotalMRRCents        int64
	TotalUsageCents      int64
	RiskSummary          RiskSummary
	RebuildAt            time.Time
	// Snapshot contains the daily metrics snapshot (if snapshotRepo is configured)
	Snapshot *entity.DailyMetricsSnapshot
}

// RiskSummary contains counts of subscriptions by risk state
type RiskSummary struct {
	SafeCount            int
	OneCycleMissedCount  int
	TwoCyclesMissedCount int
	ChurnedCount         int
}

// LedgerService handles deterministic ledger rebuilds
type LedgerService struct {
	txRepo       repository.TransactionRepository
	subRepo      repository.SubscriptionRepository
	snapshotRepo repository.DailyMetricsSnapshotRepository
	metrics      *MetricsEngine
}

func NewLedgerService(
	txRepo repository.TransactionRepository,
	subRepo repository.SubscriptionRepository,
) *LedgerService {
	return &LedgerService{
		txRepo:  txRepo,
		subRepo: subRepo,
		metrics: NewMetricsEngine(),
	}
}

// WithSnapshotRepository adds a snapshot repository for daily metrics storage
func (s *LedgerService) WithSnapshotRepository(repo repository.DailyMetricsSnapshotRepository) *LedgerService {
	s.snapshotRepo = repo
	return s
}

// RebuildFromTransactions rebuilds subscription state from transactions
// This is deterministic: same transactions → same subscription state
func (s *LedgerService) RebuildFromTransactions(ctx context.Context, appID uuid.UUID, now time.Time) (*LedgerRebuildResult, error) {
	// Rebuild from the app's ENTIRE stored transaction history (deterministic full rebuild,
	// not a trailing window) — see SyncHistoryStart.
	transactions, err := s.txRepo.FindByAppID(ctx, appID, SyncHistoryStart, now)
	if err != nil {
		return nil, err
	}

	log.Printf("LedgerService: found %d transactions for app %s (from %s to %s)", len(transactions), appID, SyncHistoryStart.Format("2006-01-02"), now.Format("2006-01-02"))

	// Count by charge type for debugging
	typeCounts := map[string]int{}
	for _, tx := range transactions {
		typeCounts[tx.ChargeType.String()]++
	}
	log.Printf("LedgerService: charge type breakdown: %v", typeCounts)

	// Report a mixed-currency transaction set, loudly.
	//
	// Every money report picks its currency by taking the FIRST non-empty one
	// it finds and then sums cents across all rows regardless of currency — see
	// mrr_report_handler.go and ~14 siblings; there is no GROUP BY currency
	// anywhere in this backend. With one currency that is harmless. With two it
	// produces a number that is not a quantity of anything, labelled with
	// whichever currency sorted first (F27).
	//
	// The fix is per-currency buckets, which is a sprint. This is the cheap
	// half: find out whether the condition is real before anyone spends it.
	// Shopify is understood to settle partner earnings in the partner's single
	// payout currency, which would make F27 unreachable — but that is domain
	// inference, and this logs what the data actually contains.
	if mixed, unknown := CurrencyBreakdown(transactions); len(mixed) > 1 || unknown > 0 {
		log.Printf("LedgerService: WARNING app %s currency breakdown: %d known %v, %d with NO "+
			"currency. Every money report sums these together and labels the total with one "+
			"of them (F27), so these totals are not trustworthy. Transactions with no "+
			"currency cannot be converted or safely totalled at all.",
			appID, len(mixed), mixed, unknown)
	}

	// Group transactions by domain (store)
	byDomain := s.groupTransactionsByDomain(transactions)
	log.Printf("LedgerService: grouped into %d unique domains", len(byDomain))

	// Rebuild subscriptions from transactions
	subscriptions := s.rebuildSubscriptions(appID, byDomain, now)
	log.Printf("LedgerService: rebuilt %d subscriptions", len(subscriptions))

	// Swap the whole set in one transaction. This used to be DeleteByAppID
	// followed by a loop of Upserts with no transaction around them, so a
	// failure partway through left the app holding a truncated subscription
	// set — and the dashboard showed it as fact.
	if err := s.subRepo.ReplaceForApp(ctx, appID, subscriptions); err != nil {
		return nil, err
	}
	// NOTE: for a store that already existed, the persisted row keeps its own id and
	// discards the fresh UUID entity.NewSubscription minted (ADR-054) — so the ids on
	// these in-memory structs are phantoms. Nothing reads them today; anything that
	// needs the real id must load the row back.

	var totalMRR int64
	var totalUsage int64
	riskSummary := RiskSummary{}

	for _, sub := range subscriptions {
		// Accumulate MRR from every NON-CHURNED subscription (F22).
		//
		// This used to gate on sub.IsActive() (Status == "ACTIVE"), which
		// sounds like it excludes a churned store but doesn't: Status is one
		// of the four dead carrier fields (ledger-rebuild.md ⑦) — nothing in
		// this rebuild path ever sets it to anything else — so IsActive() is
		// true for every subscription built here, CHURNED-by-timing ones
		// included. That let a store 90+ days past due keep its MRR in this
		// total while metrics_engine.go's CalculateActiveMRR (SAFE only) and
		// CalculateRevenueAtRisk (ONE/TWO_CYCLES_MISSED only) both excluded
		// it, so the dashboard's total disagreed with the sum of its own
		// published parts by exactly that store's MRR, with nothing to
		// explain the gap.
		//
		// RiskState is what actually reflects timing-derived churn at
		// rebuild time (sub.RiskState, via ClassifyRiskFromTiming), so
		// excluding CHURNED by RiskState — not Status — is what makes
		// TotalMRRCents == ActiveMRRCents + RevenueAtRiskCents again. A
		// churned subscription is deliberately not "at risk" money (it is
		// gone, not endangered) and is deliberately not counted as revenue
		// anywhere else either (risk-and-cancel-trap.md ②); this total now
		// agrees with that rather than silently disagreeing with it.
		if !sub.RiskState.IsChurned() {
			totalMRR += sub.MRRCents()
		}

		// Count by risk state
		switch sub.RiskState {
		case valueobject.RiskStateSafe:
			riskSummary.SafeCount++
		case valueobject.RiskStateOneCycleMissed:
			riskSummary.OneCycleMissedCount++
		case valueobject.RiskStateTwoCyclesMissed:
			riskSummary.TwoCyclesMissedCount++
		case valueobject.RiskStateChurned:
			riskSummary.ChurnedCount++
		}
	}

	// Calculate total usage revenue
	totalUsage = s.sumUsageRevenue(transactions)

	result := &LedgerRebuildResult{
		AppID:                appID,
		SubscriptionsUpdated: len(subscriptions),
		TotalMRRCents:        totalMRR,
		TotalUsageCents:      totalUsage,
		RiskSummary:          riskSummary,
		RebuildAt:            now,
	}

	// Store daily metrics snapshot if repository is configured
	if s.snapshotRepo != nil && s.metrics != nil {
		snapshot := s.metrics.ComputeAllMetrics(appID, subscriptions, transactions, now)
		if err := s.snapshotRepo.Upsert(ctx, snapshot); err != nil {
			return nil, err
		}
		result.Snapshot = snapshot
	}

	return result, nil
}

// groupTransactionsByDomain groups transactions by myshopify_domain
func (s *LedgerService) groupTransactionsByDomain(transactions []*entity.Transaction) map[string][]*entity.Transaction {
	byDomain := make(map[string][]*entity.Transaction)
	for _, tx := range transactions {
		byDomain[tx.MyshopifyDomain] = append(byDomain[tx.MyshopifyDomain], tx)
	}
	return byDomain
}

// rebuildSubscriptions creates subscription records from transactions
func (s *LedgerService) rebuildSubscriptions(appID uuid.UUID, byDomain map[string][]*entity.Transaction, now time.Time) []*entity.Subscription {
	var subscriptions []*entity.Subscription

	for domain, txs := range byDomain {
		sub := s.buildSubscriptionFromTransactions(appID, domain, txs, now)
		if sub != nil {
			subscriptions = append(subscriptions, sub)
		}
	}

	// Sort for deterministic output. Total already: the subscriptions were built
	// from a map keyed by domain, so no two share one.
	sort.SliceStable(subscriptions, func(i, j int) bool {
		return subscriptions[i].MyshopifyDomain < subscriptions[j].MyshopifyDomain
	})

	return subscriptions
}

// modalRecurringPriceCents picks the subscription's PLAN price out of a
// store's recurring-charge history (F16/F30 — one defect seen twice).
//
// The rebuild used to take the LAST recurring charge's amount unconditionally
// (GrossAmountCents, falling back to NetAmountCents). That makes a one-off
// anomaly — a prorated mid-cycle upgrade, a partial first period, a
// refund/adjustment that lands as the "last" recurring row — the
// subscription's permanent price until the NEXT full charge lands. Two
// consequences of the SAME root cause: MRR is computed from that price
// (F16), and plan_label.go's planKey is keyed on that same price (F30), so a
// developer-named plan silently reverts to an unnamed pseudo-label
// ("$29.13/mo") the moment its charge is prorated.
//
// The fix: the amount a store is charged MOST OFTEN across its recorded
// history is its plan price; a single prorated or adjusted charge is an
// outlier against that majority, not a replacement for it.
//
// Corrected 2026-12-30 (review of this same task): the first version of this
// fix broke a frequency TIE toward the MORE RECENT amount. That reintroduces
// the exact defect it fixed for the single most common real shape — a store
// with exactly two recurring charges, one of them prorated. Every count is 1,
// so it is a tie by construction, and if the prorated charge happens to be
// the more recent of the two (a mid-cycle upgrade/downgrade bills the
// proration immediately; the next FULL charge is up to a billing cycle away),
// recency hands the prorated amount the win — F16 again, just moved from "the
// last charge always wins" to "the last charge wins whenever nothing has
// repeated yet," which is most new subscriptions.
//
// The Partner API gives no field to tell a partial-period charge from a
// full one directly: `AppSubscriptionSale` carries `billingInterval`
// (ANNUAL/EVERY_30_DAYS) and `chargeId`, but nothing about the fraction of
// the period actually billed (see `shopify_partner_client.go`'s
// transactionNode and `docs/derivations/money-and-currency.md`, which
// documents every field Shopify exposes here and confirms proration is not
// one of them). So this is a genuine "the data cannot distinguish them"
// case, not a missed field.
//
// What the data DOES support: a prorated charge is mathematically bounded
// BELOW the full price it is a fraction of (it bills for some of a period,
// never more than all of it), so on a tie this now prefers the HIGHER
// amount, not the more recent one. A real upgrade still wins immediately
// whenever the new price is also the higher one (the common case — most
// plan changes on a tie are upgrades, and an upgrade's immediate proration
// is itself below the new full price, so the new full price's amount is both
// higher and will keep recurring). Ties where the two amounts are equal
// cannot occur: they are already merged into one candidate by `byAmount`.
//
// Stated failure mode: a genuine DOWNGRADE that has billed its new, LOWER
// price exactly once ties 1-vs-1 against the one historical charge at the
// old, higher price, and is read as the OLD higher price. It errs toward
// OVERstating the price rather than UNDERstating it from a one-off
// proration, which was judged the less harmful direction: a developer
// briefly shown a too-high number for a store they just discounted is a
// smaller surprise than a store's MRR dropping to a partial-period fragment
// every time a mid-cycle adjustment lands, which — per the F16 report — was
// the complaint that opened this fix.
//
// That error is NOT always self-healing, and an earlier version of this
// comment wrongly said it was ("bounded to one cycle"). It heals only if the
// new price bills a SECOND time and wins outright on frequency. A store that
// downgraded, billed once, and then CANCELLED never gets that third charge:
// the rebuild replays its entire history on every sync (deterministically),
// the tie never resolves, and the stale higher price is permanent in
// BasePriceCents/MRRCents() (entity/subscription.go:281) — by design, for
// every consumer of those two (F16b, fixed 2027-01-01, left this function and
// MRRCents() untouched; see below).
//
// The Churn report no longer reads MRRCents() for its per-store "MRR Lost"
// figure (handler/churn_handler.go's churnedMRRLostCents /
// lastRecurringChargeMRRCents): for a CHURNED subscription it derives the
// amount of the most recent positive RECURRING transaction on record for
// that domain instead — the last price actually in force, not the modal
// plan price — falling back to MRRCents() only when no such transaction
// exists. Every OTHER consumer of MRRCents()/BasePriceCents (subscription
// detail, CSV/JSON export, the chat GraphQL helpers, the Subscriptions and
// Revenue-at-Risk reports) is unaffected and keeps reading the modal price,
// unchanged — deliberately: "what plan was this store on" and "what did we
// stop receiving from it" are different questions, and only the Churn
// report needs the second one. See docs/derivations/plan-and-price.md (F16b)
// and docs/DERIVATION_FINDINGS.md (F16b) for the full argument; this is a
// permanent, documented split between the two figures for a churned store
// that downgraded-then-cancelled within one billing cycle, not a bug to
// reconcile later.
//
// The Churn report's MRRCents() fallback does NOT treat this function's own
// non-positive-history fallback (below) as a fact: when every RECURRING row
// for a domain is non-positive, BasePriceCents is whatever the LAST such row
// happened to write, which can be negative — churnedMRRLostCents flags that
// case "unknown" (reports 0, excluded from the headline sum) rather than
// surfacing a negative "MRR lost." Fixed 2027-01-01 (review round 1) after a
// refund-only churned store was found reporting (and subtracting) a negative
// figure.
//
// A non-positive resulting amount (a recurring row that nets to zero or
// negative — i.e. an adjustment/credit) is never a candidate: it is still a
// RECURRING transaction for billing interval and date purposes, it just
// cannot be a "price."
//
// When every recurring charge is non-positive (this store's entire recurring
// history is refunds/adjustments), there is no positive amount anywhere in
// the data to call a price. Rather than invent one, this falls back to the
// LAST recurring charge's own amount — traceable to a real transaction,
// consistent with the pre-fix behaviour for this one unresolvable case, and
// honestly still wrong (it may be negative) rather than silently "fixed" with
// a guess. No schema exists for "price unknown" on this NOT NULL int64
// column; recording that case properly needs a nullable column, which is a
// schema change (CLAUDE.md §6) outside this fix's scope.
func modalRecurringPriceCents(recurringTxs []*entity.Transaction) int64 {
	type candidate struct {
		amount int64
		count  int
	}

	byAmount := make(map[int64]*candidate)
	for _, tx := range recurringTxs {
		amount := tx.GrossAmountCents
		if amount == 0 {
			amount = tx.NetAmountCents
		}
		if amount <= 0 {
			continue
		}
		c, ok := byAmount[amount]
		if !ok {
			c = &candidate{amount: amount}
			byAmount[amount] = c
		}
		c.count++
	}

	var best *candidate
	for _, c := range byAmount {
		switch {
		case best == nil:
			best = c
		case c.count != best.count:
			if c.count > best.count {
				best = c
			}
		case c.amount > best.amount:
			// Map iteration order is not deterministic (CLAUDE.md §8); on a
			// frequency tie this is the only tiebreak (see the func comment:
			// prefer the higher amount, not the more recent one), and it
			// fires identically regardless of iteration order since it
			// compares every amount against the current best.
			best = c
		}
	}

	if best != nil {
		return best.amount
	}

	// No positive recurring amount anywhere — see the func comment's last
	// paragraph.
	last := recurringTxs[len(recurringTxs)-1]
	amount := last.GrossAmountCents
	if amount == 0 {
		amount = last.NetAmountCents
	}
	return amount
}

// buildSubscriptionFromTransactions builds a subscription from a store's transactions
func (s *LedgerService) buildSubscriptionFromTransactions(appID uuid.UUID, domain string, txs []*entity.Transaction, now time.Time) *entity.Subscription {
	// Sort transactions by date (oldest first for processing order).
	//
	// The comparator must be TOTAL, not just stable. Two recurring transactions
	// can share a TransactionDate, and the last one wins — it supplies the
	// subscription's shopify_gid, base price and charge dates. With date as the
	// only key, which one wins depends on the order the rows arrived in, so the
	// same set of transactions produced different subscriptions on different
	// runs: a determinism violation (CLAUDE.md §8) and a wrong price. ShopifyGID
	// breaks the tie; ID is the backstop for transactions with no GID.
	sort.SliceStable(txs, func(i, j int) bool {
		if !txs[i].TransactionDate.Equal(txs[j].TransactionDate) {
			return txs[i].TransactionDate.Before(txs[j].TransactionDate)
		}
		if txs[i].ShopifyGID != txs[j].ShopifyGID {
			return txs[i].ShopifyGID < txs[j].ShopifyGID
		}
		return txs[i].ID.String() < txs[j].ID.String()
	})

	// Find recurring transactions
	var recurringTxs []*entity.Transaction
	for _, tx := range txs {
		if tx.ChargeType == valueobject.ChargeTypeRecurring {
			recurringTxs = append(recurringTxs, tx)
		}
	}

	// If no recurring transactions, no subscription to track
	if len(recurringTxs) == 0 {
		return nil
	}

	// Get the most recent recurring transaction
	lastRecurring := recurringTxs[len(recurringTxs)-1]

	// Detect billing interval - use from transaction if available, otherwise detect from pattern
	billingInterval := s.detectBillingInterval(recurringTxs)
	if lastRecurring.BillingInterval != "" {
		switch lastRecurring.BillingInterval {
		case "ANNUAL":
			billingInterval = valueobject.BillingIntervalAnnual
		case "MONTHLY", "EVERY_30_DAYS":
			billingInterval = valueobject.BillingIntervalMonthly
		}
	}

	// Create subscription
	// basePriceCents is the subscription's PLAN price (what a plan-change
	// should change and a one-off charge should not), derived as the MODAL
	// recurring-charge amount, not the LAST one (F16/F30 — one defect seen
	// twice; see modalRecurringPriceCents for why).
	basePriceCents := modalRecurringPriceCents(recurringTxs)

	// Generate stable domain key (deterministic, survives reinstalls)
	stableDomainKey := "lg_sub_" + uuid.NewSHA1(uuid.NameSpaceDNS, []byte(domain)).String()

	// Use real Shopify subscription GID if available, otherwise fall back to stable key
	subscriptionGID := lastRecurring.SubscriptionGID
	if subscriptionGID == "" {
		subscriptionGID = stableDomainKey
	}

	// Determine subscription status from transaction or default to ACTIVE
	status := lastRecurring.SubscriptionStatus
	if status == "" {
		status = "ACTIVE"
	}

	sub := entity.NewSubscription(
		appID,
		subscriptionGID,
		domain,
		lastRecurring.ShopName, // Shop name from transaction
		"",                     // Plan name not available from transactions
		basePriceCents,
		lastRecurring.Currency,
		billingInterval,
	)

	// Set shop GID for events lookup and stable domain key
	sub.ShopifyShopGID = lastRecurring.ShopifyShopGID
	sub.StableDomainKey = stableDomainKey

	// Set the real business start date = earliest recurring charge date. Computed as the
	// MIN over recurring txs of (CreatedDate, falling back to TransactionDate) so it
	// exactly matches migration 000043's backfill (MIN(COALESCE(created_date,
	// transaction_date))) — the two paths must agree. Distinct from CreatedAt (the
	// record-created timestamp, reset on every rebuild); reports use StartDate().
	var activatedAt time.Time
	for _, tx := range recurringTxs {
		cd := tx.CreatedDate
		if cd.IsZero() {
			cd = tx.TransactionDate
		}
		if activatedAt.IsZero() || cd.Before(activatedAt) {
			activatedAt = cd
		}
	}
	if !activatedAt.IsZero() {
		sub.ActivatedAt = &activatedAt
	}

	// Set subscription status from transaction data
	sub.Status = status

	// Update from the most recent charge
	sub.UpdateFromRecurringCharge(lastRecurring.TransactionDate, basePriceCents)

	// Use subscription period end from transaction if available
	if lastRecurring.SubscriptionPeriodEnd != nil {
		sub.ExpectedNextChargeDate = lastRecurring.SubscriptionPeriodEnd
	}

	// Timing only, deliberately: the rebuild has no status to classify on.
	//
	// sub.Status here comes from lastRecurring.SubscriptionStatus, and the Partner
	// API's AppSubscriptionSale carries NO status field of any kind — verified
	// against the 2026-04 schema — so that column is only ever populated by the
	// demo fixture. For every real app this is "" and becomes "ACTIVE" above.
	//
	// A status-aware classifier here is therefore permanently dead code, not
	// merely dead today (F133). ADR-056 briefly put RiskEngine.ClassifyRisk here
	// on the strength of CLAUDE.md §13 and was withdrawn: it changed nothing for
	// real apps, while for the demo fixture it applied terminal churn
	// retroactively across the whole BackfillHistoricalSnapshots series and
	// contradicted the cancel-trap defence on identical inputs.
	//
	// The status short-circuits belong in ApplyEventStatus, which is where the
	// event-derived status actually arrives and which is the LAST writer of
	// risk_state in a sync (F130).
	sub.ClassifyRiskFromTiming(now)

	return sub
}

// detectBillingInterval detects MONTHLY vs ANNUAL from transaction pattern
func (s *LedgerService) detectBillingInterval(txs []*entity.Transaction) valueobject.BillingInterval {
	if len(txs) < 2 {
		return valueobject.BillingIntervalMonthly // Default
	}

	// Calculate average days between transactions
	var totalDays float64
	for i := 1; i < len(txs); i++ {
		days := txs[i].TransactionDate.Sub(txs[i-1].TransactionDate).Hours() / 24
		totalDays += days
	}
	avgDays := totalDays / float64(len(txs)-1)

	// If average is closer to 365 than 30, it's annual
	if avgDays > 180 {
		return valueobject.BillingIntervalAnnual
	}
	return valueobject.BillingIntervalMonthly
}

// sumUsageRevenue calculates total usage revenue from transactions
func (s *LedgerService) sumUsageRevenue(transactions []*entity.Transaction) int64 {
	var total int64
	for _, tx := range transactions {
		if tx.ChargeType == valueobject.ChargeTypeUsage {
			total += tx.AmountCents()
		}
	}
	return total
}

// SeparateRevenue separates transactions into RECURRING and USAGE streams
func (s *LedgerService) SeparateRevenue(transactions []*entity.Transaction) (recurring, usage []*entity.Transaction) {
	for _, tx := range transactions {
		switch tx.ChargeType {
		case valueobject.ChargeTypeRecurring:
			recurring = append(recurring, tx)
		case valueobject.ChargeTypeUsage:
			usage = append(usage, tx)
		}
	}
	return recurring, usage
}

// BackfillHistoricalSnapshots creates daily snapshots from the transaction history.
// This enables forecasting from day one — a user with 12 months of Shopify data
// gets ~365 daily snapshots immediately, well above the 90-point forecasting minimum.
//
// Optimized: O(n log n + 365*k) where k = avg domains per day, instead of O(365*n).
// Sorts transactions once, then uses pointer-based advancement so each tx is visited once.
// Collects snapshots in memory and batch-upserts at the end.
func (s *LedgerService) BackfillHistoricalSnapshots(ctx context.Context, appID uuid.UUID, transactions []*entity.Transaction) (int, error) {
	if s.snapshotRepo == nil || s.metrics == nil || len(transactions) == 0 {
		return 0, nil
	}

	// 1. Sort transactions by date once: O(n log n)
	sorted := make([]*entity.Transaction, len(transactions))
	copy(sorted, transactions)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].TransactionDate.Before(sorted[j].TransactionDate)
	})

	earliest := sorted[0].TransactionDate
	latest := sorted[len(sorted)-1].TransactionDate

	// 2. Pointer-based advancement through sorted transactions
	today := time.Now().UTC()
	current := time.Date(earliest.Year(), earliest.Month(), earliest.Day(), 0, 0, 0, 0, time.UTC)
	txPtr := 0
	allTxsSoFar := make([]*entity.Transaction, 0, len(sorted))
	var batch []*entity.DailyMetricsSnapshot

	for !current.After(latest) {
		snapshotDate := current
		if snapshotDate.After(today) {
			break
		}

		// Advance pointer — each tx is visited exactly once across all days
		endOfDay := time.Date(snapshotDate.Year(), snapshotDate.Month(), snapshotDate.Day(), 23, 59, 59, 999999999, time.UTC)
		for txPtr < len(sorted) && !sorted[txPtr].TransactionDate.After(endOfDay) {
			allTxsSoFar = append(allTxsSoFar, sorted[txPtr])
			txPtr++
		}

		if len(allTxsSoFar) == 0 {
			current = current.AddDate(0, 0, 1)
			continue
		}

		// Rebuild subscriptions from cumulative slice
		byDomain := s.groupTransactionsByDomain(allTxsSoFar)
		subscriptions := s.rebuildSubscriptions(appID, byDomain, snapshotDate)

		// Revenue: trailing 30-day window
		windowStart := snapshotDate.AddDate(0, 0, -30)
		txsInWindow := s.filterTransactionsInRange(allTxsSoFar, windowStart, snapshotDate)

		snapshot := s.metrics.ComputeAllMetrics(appID, subscriptions, txsInWindow, snapshotDate)
		batch = append(batch, snapshot)

		current = current.AddDate(0, 0, 1)
	}

	// 3. Batch upsert all snapshots
	if len(batch) > 0 {
		if err := s.snapshotRepo.UpsertBatch(ctx, batch); err != nil {
			return 0, err
		}
	}

	return len(batch), nil
}

// RefreshTodaySnapshot overwrites TODAY's daily snapshot using the CURRENT
// subscriptions from the store — i.e. after status_sync has reconciled their risk
// (the cancel-trap fix). BackfillHistoricalSnapshots derives every day's risk by
// replaying transactions (charge-recency only), so today's row would otherwise
// disagree with the reconciled Subscriptions/Risk pages. Run this in Wave 3, after
// status_sync, so the Dashboard's current KPIs match (RISK-1 convergence).
func (s *LedgerService) RefreshTodaySnapshot(ctx context.Context, appID uuid.UUID) error {
	if s.snapshotRepo == nil || s.metrics == nil {
		return nil
	}
	now := time.Now().UTC()

	subscriptions, err := s.subRepo.FindByAppID(ctx, appID)
	if err != nil {
		return fmt.Errorf("failed to load subscriptions: %w", err)
	}
	// Usage/revenue metrics use the trailing 30 days ending NOW. This intentionally
	// includes today's intraday transactions (the backfill's per-day window ends at
	// that day's midnight), so today's "current" revenue reflects activity so far.
	txsInWindow, err := s.txRepo.FindByAppID(ctx, appID, now.AddDate(0, 0, -30), now)
	if err != nil {
		return fmt.Errorf("failed to load transactions: %w", err)
	}

	snapshot := s.metrics.ComputeAllMetrics(appID, subscriptions, txsInWindow, now)
	return s.snapshotRepo.Upsert(ctx, snapshot)
}

// filterTransactionsInRange returns transactions within the given date range
func (s *LedgerService) filterTransactionsInRange(transactions []*entity.Transaction, start, end time.Time) []*entity.Transaction {
	var filtered []*entity.Transaction
	for _, tx := range transactions {
		if (tx.TransactionDate.Equal(start) || tx.TransactionDate.After(start)) &&
			(tx.TransactionDate.Equal(end) || tx.TransactionDate.Before(end)) {
			filtered = append(filtered, tx)
		}
	}
	return filtered
}

// CurrencyBreakdown returns the sorted distinct currencies in a transaction set
// and, separately, how many transactions carry none. See currencyBreakdown
// below for why the count is not decoration.
//
// Before 2026-12-25 an unknown currency was stored as "USD" (parseAmounts, and
// the column default removed in migration 000056), so for history the unknown
// count reads low: those rows are indistinguishable from genuine USD now and
// nothing can recover which was which.
//
// Exported because the report handlers need exactly this question when F27 is
// fixed — "how many currencies am I about to add together?" — asked in the one
// place that can still answer it.
func CurrencyBreakdown(transactions []*entity.Transaction) (known []string, unknown int) {
	currencies := make([]string, len(transactions))
	for i, tx := range transactions {
		currencies[i] = tx.Currency
	}
	return currencyBreakdown(currencies)
}

// SubscriptionCurrencyBreakdown is CurrencyBreakdown over subscriptions
// instead of transactions.
//
// Exported for the same reason CurrencyBreakdown is: a caller about to treat
// a subscription set as ONE currency (to pick a single `from` for display
// conversion) needs to know whether that is actually true first. Added
// beside CurrencyBreakdown, sharing its implementation, rather than inlined
// at each of the MRR report and dashboard metrics call sites — a second
// hand-written copy of this check is how the first one (earnings) would have
// drifted from this one (fix round 2).
func SubscriptionCurrencyBreakdown(subs []*entity.Subscription) (known []string, unknown int) {
	currencies := make([]string, len(subs))
	for i, s := range subs {
		currencies[i] = s.Currency
	}
	return currencyBreakdown(currencies)
}

// currencyBreakdown is the shared implementation behind CurrencyBreakdown and
// SubscriptionCurrencyBreakdown: the sorted distinct non-empty values in
// currencies, and, separately, how many entries were empty.
//
// The count is not decoration. The first version of this returned only the
// distinct list and silently dropped empties — which would have reported "one
// currency, no problem" for a set that was one third unknown. "Three
// currencies" and "one currency plus 400 unknowns" are different findings with
// different fixes, and a detector that cannot tell them apart is worse than
// none, because its answer gets quoted.
func currencyBreakdown(currencies []string) (known []string, unknown int) {
	seen := map[string]bool{}
	for _, c := range currencies {
		if c == "" {
			unknown++
			continue
		}
		seen[c] = true
	}
	known = make([]string, 0, len(seen))
	for c := range seen {
		known = append(known, c)
	}
	sort.Strings(known)
	return known, unknown
}
