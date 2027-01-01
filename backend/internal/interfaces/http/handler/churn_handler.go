package handler

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// ChurnHandler serves the "Churn" report (REPORTS.md — churned count + MRR lost,
// churn %). Mirrors the RevenueAtRiskHandler structure.
type ChurnHandler struct {
	subRepo      repository.SubscriptionRepository
	snapshotRepo repository.DailyMetricsSnapshotRepository
	appRepo      repository.AppRepository
	partnerRepo  repository.PartnerAccountRepository
	txRepo       repository.TransactionRepository
}

// NewChurnHandler constructs a ChurnHandler.
func NewChurnHandler(
	subRepo repository.SubscriptionRepository,
	snapshotRepo repository.DailyMetricsSnapshotRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
	txRepo repository.TransactionRepository,
) *ChurnHandler {
	return &ChurnHandler{
		subRepo:      subRepo,
		snapshotRepo: snapshotRepo,
		appRepo:      appRepo,
		partnerRepo:  partnerRepo,
		txRepo:       txRepo,
	}
}

// churnStore is a single churned store row in the report.
type churnStore struct {
	Domain       string `json:"domain"`
	ShopName     string `json:"shopName"`
	MRRLostCents int64  `json:"mrrLostCents"`
	ChurnedDate  string `json:"churnedDate"`
	TenureDays   int    `json:"tenureDays"`
	PlanName     string `json:"planName"`
}

// churnTrendPoint is a single point in the churn-rate time series.
type churnTrendPoint struct {
	Date      string  `json:"date"`
	ChurnRate float64 `json:"churnRate"`
}

// churnReport is the full JSON contract for the Churn report.
type churnReport struct {
	Currency            string            `json:"currency"`
	ChurnRate           float64           `json:"churnRate"`
	ChurnedMrrLostCents int64             `json:"churnedMrrLostCents"`
	ChurnedCount        int               `json:"churnedCount"`
	Trend               []churnTrendPoint `json:"trend"`
	// Interval is the trend granularity: day / week / month.
	Interval string       `json:"interval"`
	Stores   []churnStore `json:"stores"`
	// StoresTotal is the full store count before ?limit/?offset paging, so the
	// report preview and the dedicated page can show "N of M" / page correctly.
	StoresTotal int64 `json:"storesTotal"`
}

// GetChurn returns the Churn report for an app.
// GET /api/v1/apps/{appID}/reports/churn?from=YYYY-MM-DD&to=YYYY-MM-DD&format=csv
func (h *ChurnHandler) GetChurn(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	now := time.Now().UTC()
	from, to := parseDateRange(r.URL.Query().Get("from"), r.URL.Query().Get("to"), now)

	churned, err := h.subRepo.FindByRiskState(r.Context(), app.ID, valueobject.RiskStateChurned)
	if err != nil {
		writeChurnRepoError(r.Context(), w, "FindByRiskState(churned)", err)
		return
	}

	snapshots, err := h.snapshotRepo.FindByAppIDRange(r.Context(), app.ID, from, to)
	if err != nil {
		writeChurnRepoError(r.Context(), w, "FindByAppIDRange", err)
		return
	}

	// Full transaction history (not bounded to from/to — a churned store's last
	// charge in force may be well outside the report's trend window), grouped by
	// domain in ONE query (store_handler.go:114's pattern), so buildChurnStores can
	// derive each churned store's actual last price without a per-store query.
	txs, err := h.txRepo.FindByAppID(r.Context(), app.ID, domainservice.SyncHistoryStart, now)
	if err != nil {
		writeChurnRepoError(r.Context(), w, "FindByAppID(transactions)", err)
		return
	}
	txsByDomain := make(map[string][]*entity.Transaction, len(txs))
	for _, tx := range txs {
		txsByDomain[tx.MyshopifyDomain] = append(txsByDomain[tx.MyshopifyDomain], tx)
	}

	interval := resolveTrendInterval(from, to)
	stores := buildChurnStores(churned, txsByDomain, now)
	report := buildChurnReport(r.Context(), churned, txsByDomain, stores, latestSnapshot(snapshots))
	report.Interval = string(interval)
	report.Trend = buildChurnTrend(downsampleSnapshots(snapshots, interval))
	report.StoresTotal = int64(len(stores))

	// CSV exports the full table (all rows), regardless of paging.
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		writeChurnStoresCSV(r.Context(), w, stores)
		return
	}

	// Page only the JSON store rows; KPIs above already reflect the full set.
	limit, offset := parsePaging(r)
	report.Stores = pageSlice(stores, offset, limit)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(report); err != nil {
		logging.FromContext(r.Context()).Error("encode report failed", zap.Error(err))
	}
}

// writeChurnRepoError logs a repository failure and responds 503. These repos have
// no not-found sentinel — every error is an infrastructure failure (ADR-042).
func writeChurnRepoError(ctx context.Context, w http.ResponseWriter, op string, err error) {
	logging.FromContext(ctx).Error("repo error", zap.String("op", op), zap.Error(err))
	apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
}

// latestSnapshot returns the newest snapshot in the range (the last element, as
// FindByAppIDRange returns snapshots ordered by date ascending), or nil if empty.
func latestSnapshot(snapshots []*entity.DailyMetricsSnapshot) *entity.DailyMetricsSnapshot {
	if len(snapshots) == 0 {
		return nil
	}
	return snapshots[len(snapshots)-1]
}

// churnedDateOf returns the effective churn date for a subscription, preferring
// ExpectedNextChargeDate, falling back to LastRecurringChargeDate (nil-safe).
func churnedDateOf(s *entity.Subscription) *time.Time {
	if s.ExpectedNextChargeDate != nil {
		return s.ExpectedNextChargeDate
	}
	return s.LastRecurringChargeDate
}

// tenureDays returns whole days from createdAt to the churn date (or now if unset),
// floored at 0.
func tenureDays(createdAt time.Time, churnedDate *time.Time, now time.Time) int {
	end := now
	if churnedDate != nil {
		end = *churnedDate
	}
	days := int(end.Sub(createdAt).Hours() / 24)
	if days < 0 {
		return 0
	}
	return days
}

// buildChurnStores converts churned subscriptions to sorted report rows (MRR lost desc).
func buildChurnStores(subs []*entity.Subscription, txsByDomain map[string][]*entity.Transaction, now time.Time) []churnStore {
	stores := make([]churnStore, 0, len(subs))
	for _, s := range subs {
		churned := churnedDateOf(s)
		churnedStr := ""
		if churned != nil {
			churnedStr = churned.Format(dateLayout)
		}
		stores = append(stores, churnStore{
			Domain:       s.MyshopifyDomain,
			ShopName:     s.ShopName,
			MRRLostCents: churnedMRRLostCents(s, txsByDomain),
			ChurnedDate:  churnedStr,
			TenureDays:   tenureDays(s.CreatedAt, churned, now),
			PlanName:     s.PlanName,
		})
	}
	sort.SliceStable(stores, func(i, j int) bool {
		return stores[i].MRRLostCents > stores[j].MRRLostCents
	})
	return stores
}

// churnedMRRLostCents is the Churn report's "MRR lost" figure for one churned store
// (F16b). It answers a different question from MRRCents()/BasePriceCents: not "what
// plan was this store on" but "what did we actually stop receiving."
//
// For a LIVE store, BasePriceCents is deliberately the MODAL recurring-charge amount
// (modalRecurringPriceCents, ledger_service.go), tie-broken toward the higher amount
// so a one-off mid-cycle proration can't masquerade as a price change — an error that
// self-corrects once the real price bills again. A CHURNED store never gets that next
// charge, so on a 1-vs-1 tie (one charge at the old price, one at a new, lower price,
// then cancel) the stale higher price is permanent: MRRCents() keeps reporting it
// forever, not just for one cycle.
//
// The Churn report derives its own figure instead: the amount of the most recent
// RECURRING transaction actually on record for this domain (same GrossAmountCents,
// falling back to NetAmountCents, selection as modalRecurringPriceCents; non-positive
// amounts — refunds/adjustments — are never candidates), normalized to monthly the
// same way MRRCents() is (annual ÷ 12). If this store has no positive RECURRING
// transaction at all, this falls back to MRRCents() rather than reporting 0 or a
// negative "MRR lost."
//
// This is a deliberate, permanent split, not a bug: MRRCents() and this function will
// keep disagreeing for any churned store that downgraded-then-cancelled within one
// billing cycle of the downgrade. "What plan were they on" (MRRCents()) and "what did
// we stop receiving" (this) are different questions, and only the Churn report needs
// the second one — see docs/derivations/plan-and-price.md.
func churnedMRRLostCents(s *entity.Subscription, txsByDomain map[string][]*entity.Transaction) int64 {
	if amount, ok := lastRecurringChargeMRRCents(s, txsByDomain[s.MyshopifyDomain]); ok {
		return amount
	}
	return s.MRRCents()
}

// lastRecurringChargeMRRCents returns the monthly-normalized amount of the most
// recent (by TransactionDate) positive RECURRING transaction for a subscription's
// domain, or ok=false when there is no such transaction (every RECURRING row for this
// domain is non-positive, or there are none).
func lastRecurringChargeMRRCents(s *entity.Subscription, txs []*entity.Transaction) (int64, bool) {
	var best *entity.Transaction
	var bestAmount int64
	for _, tx := range txs {
		if tx.ChargeType != valueobject.ChargeTypeRecurring {
			continue
		}
		amount := tx.GrossAmountCents
		if amount == 0 {
			amount = tx.NetAmountCents
		}
		if amount <= 0 {
			continue
		}
		if best == nil || tx.TransactionDate.After(best.TransactionDate) {
			best = tx
			bestAmount = amount
		}
	}
	if best == nil {
		return 0, false
	}
	if s.BillingInterval == valueobject.BillingIntervalAnnual {
		bestAmount /= 12
	}
	return bestAmount, true
}

// churnRate returns churnedCount ÷ totalSubscriptions clamped to [0,1], guarding
// divide-by-zero. The headline rate divides the live churned count by the latest
// snapshot's total, so a stale/behind snapshot can momentarily make the numerator
// exceed the denominator; clamping keeps the UI from ever showing a >100% rate.
// buildChurnReport logs the underlying drift so the clamp never hides it silently.
func churnRate(churnedCount, totalSubscriptions int) float64 {
	if totalSubscriptions <= 0 {
		return 0
	}
	rate := float64(churnedCount) / float64(totalSubscriptions)
	if rate < 0 {
		return 0
	}
	if rate > 1 {
		return 1
	}
	return rate
}

// buildChurnReport aggregates churned count, MRR lost, churn rate and currency.
func buildChurnReport(ctx context.Context, subs []*entity.Subscription, txsByDomain map[string][]*entity.Transaction, stores []churnStore, latest *entity.DailyMetricsSnapshot) churnReport {
	var mrrLostCents int64
	currency := reportCurrencyFromSubs(subs)
	for _, s := range subs {
		mrrLostCents += churnedMRRLostCents(s, txsByDomain)
	}

	total := 0
	if latest != nil {
		total = latest.TotalSubscriptions
	}

	// The live churned count and the snapshot total come from different points in
	// time; when the numerator exceeds the denominator the snapshot is stale/behind.
	// churnRate clamps this to 1.0 for the UI — log it so the data drift stays
	// diagnosable rather than silently capped.
	if total > 0 && len(subs) > total {
		logging.FromContext(ctx).Warn("live churned count exceeds latest snapshot total — clamping rate to 1.0 (stale snapshot?)", zap.Int("churned_count", len(subs)), zap.Int("snapshot_total", total))
	}

	return churnReport{
		Currency:            currency,
		ChurnRate:           churnRate(len(subs), total),
		ChurnedMrrLostCents: mrrLostCents,
		ChurnedCount:        len(subs),
		Trend:               []churnTrendPoint{},
		Stores:              stores,
	}
}

// buildChurnTrend converts daily snapshots to the churn-rate time series.
func buildChurnTrend(snapshots []*entity.DailyMetricsSnapshot) []churnTrendPoint {
	trend := make([]churnTrendPoint, 0, len(snapshots))
	for _, snap := range snapshots {
		trend = append(trend, churnTrendPoint{
			Date:      snap.Date.Format(dateLayout),
			ChurnRate: churnRate(snap.ChurnedCount, snap.TotalSubscriptions),
		})
	}
	return trend
}

// writeChurnStoresCSV writes the ranked churned stores as a CSV attachment. Uses
// encoding/csv so free-text fields (shopName, planName) with commas/quotes/newlines
// are quoted.
func writeChurnStoresCSV(ctx context.Context, w http.ResponseWriter, stores []churnStore) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="churn.csv"`)

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"domain", "shopName", "mrrLostCents", "churnedDate", "tenureDays", "planName",
	})
	for _, s := range stores {
		_ = cw.Write([]string{
			s.Domain,
			s.ShopName,
			strconv.FormatInt(s.MRRLostCents, 10),
			s.ChurnedDate,
			strconv.Itoa(s.TenureDays),
			s.PlanName,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		logging.FromContext(ctx).Error("write CSV failed", zap.Error(err))
	}
}
