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

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
	"go.uber.org/zap"
)

// RetentionHandler serves the "Retention/Renewal" report (REPORTS.md — renewal
// rate, retained MRR, reactivations, per-plan renewal breakdown). Mirrors the
// ChurnHandler structure.
type RetentionHandler struct {
	subRepo      repository.SubscriptionRepository
	snapshotRepo repository.DailyMetricsSnapshotRepository
	eventRepo    repository.AppEventRepository
	appRepo      repository.AppRepository
	partnerRepo  repository.PartnerAccountRepository

	// planLabelRepo is optional — see SetPlanLabelRepo.
	planLabelRepo repository.PlanLabelRepository
}

// SetPlanLabelRepo wires the plan-label system (plan_label.go) into the
// Retention report's per-plan breakdown (F28). Optional and nil-checked: an
// unwired handler keeps compiling and grouping by the raw (usually empty, for
// live data) Subscription.PlanName exactly as before.
func (h *RetentionHandler) SetPlanLabelRepo(repo repository.PlanLabelRepository) {
	h.planLabelRepo = repo
}

// NewRetentionHandler constructs a RetentionHandler.
func NewRetentionHandler(
	subRepo repository.SubscriptionRepository,
	snapshotRepo repository.DailyMetricsSnapshotRepository,
	eventRepo repository.AppEventRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *RetentionHandler {
	return &RetentionHandler{
		subRepo:      subRepo,
		snapshotRepo: snapshotRepo,
		eventRepo:    eventRepo,
		appRepo:      appRepo,
		partnerRepo:  partnerRepo,
	}
}

// retentionPlan is a single per-plan renewal row in the report.
type retentionPlan struct {
	PlanName         string  `json:"planName"`
	ActiveSubs       int     `json:"activeSubs"`
	RenewalRate      float64 `json:"renewalRate"`
	RetainedMrrCents int64   `json:"retainedMrrCents"`
}

// retentionTrendPoint is a single point in the renewal-rate time series.
type retentionTrendPoint struct {
	Date        string  `json:"date"`
	RenewalRate float64 `json:"renewalRate"`
}

// retentionReport is the full JSON contract for the Retention report.
type retentionReport struct {
	Currency         string                `json:"currency"`
	RenewalRate      float64               `json:"renewalRate"`
	RetainedMrrCents int64                 `json:"retainedMrrCents"`
	Reactivations    int                   `json:"reactivations"`
	Trend            []retentionTrendPoint `json:"trend"`
	// Interval is the trend granularity: day / week / month.
	Interval string          `json:"interval"`
	Plans    []retentionPlan `json:"plans"`
}

// GetRetention returns the Retention/Renewal report for an app.
// GET /api/v1/apps/{appID}/reports/retention?from=YYYY-MM-DD&to=YYYY-MM-DD&format=csv
func (h *RetentionHandler) GetRetention(w http.ResponseWriter, r *http.Request) {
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

	subs, err := h.subRepo.FindByAppID(r.Context(), app.ID)
	if err != nil {
		writeRetentionRepoError(r.Context(), w, "FindByAppID", err)
		return
	}

	snapshots, err := h.snapshotRepo.FindByAppIDRange(r.Context(), app.ID, from, to)
	if err != nil {
		writeRetentionRepoError(r.Context(), w, "FindByAppIDRange", err)
		return
	}

	events, err := h.eventRepo.FindByAppID(r.Context(), app.ID)
	if err != nil {
		writeRetentionRepoError(r.Context(), w, "FindByAppID(events)", err)
		return
	}

	interval := resolveTrendInterval(from, to)
	labeler := newPlanLabeler(planLabelMapFor(r.Context(), h.planLabelRepo, app.ID))
	plans := buildRetentionPlans(subs, labeler)
	report := buildRetentionReport(r.Context(), subs, plans, latestSnapshot(snapshots))
	report.Reactivations = countReactivations(events, from, to)
	report.Interval = string(interval)
	report.Trend = buildRetentionTrend(downsampleSnapshots(snapshots, interval))

	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		writeRetentionPlansCSV(r.Context(), w, plans)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(report); err != nil {
		logging.FromContext(r.Context()).Error("retention encode report failed", zap.Error(err))
	}
}

// writeRetentionRepoError logs a repository failure and responds 503. These repos
// have no not-found sentinel — every error is an infrastructure failure (ADR-042).
func writeRetentionRepoError(ctx context.Context, w http.ResponseWriter, op string, err error) {
	logging.FromContext(ctx).Error("retention repo error", zap.String("op", op), zap.Error(err))
	apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
}

// renewalRate clamps an already-computed rate to [0,1] so the UI never shows a
// value outside that band. It performs no division — callers (the snapshot
// headline, per-plan planRenewalRate, and each trend point) supply the rate.
func renewalRate(rate float64) float64 {
	if rate < 0 {
		return 0
	}
	if rate > 1 {
		return 1
	}
	return rate
}

// planRenewalRate returns safeCount ÷ total clamped to [0,1], guarding divide-by-zero.
func planRenewalRate(safeCount, total int) float64 {
	if total <= 0 {
		return 0
	}
	return renewalRate(float64(safeCount) / float64(total))
}

// buildRetentionReport aggregates renewal rate, retained MRR and currency. The
// headline renewalRate is the latest snapshot's RenewalSuccessRate (clamped),
// making it equal the last trend point; 0 when there is no snapshot in range.
func buildRetentionReport(ctx context.Context, subs []*entity.Subscription, plans []retentionPlan, latest *entity.DailyMetricsSnapshot) retentionReport {
	var retainedMrrCents int64
	currency := reportCurrencyFromSubs(subs)
	for _, s := range subs {
		if s.RiskState == valueobject.RiskStateSafe {
			retainedMrrCents += s.MRRCents()
		}
	}

	rate := 0.0
	if latest != nil {
		// Log if the stored rate is outside [0,1] before renewalRate clamps it, so a
		// corrupt/stale snapshot value stays diagnosable rather than silently capped
		// (parity with the churn drift log).
		if latest.RenewalSuccessRate < 0 || latest.RenewalSuccessRate > 1 {
			logging.FromContext(ctx).Warn("retention snapshot RenewalSuccessRate outside [0,1] — clamping (stale/corrupt snapshot?)", zap.Float64("renewal_success_rate", latest.RenewalSuccessRate))
		}
		rate = renewalRate(latest.RenewalSuccessRate)
	}

	return retentionReport{
		Currency:         currency,
		RenewalRate:      rate,
		RetainedMrrCents: retainedMrrCents,
		Reactivations:    0,
		Trend:            []retentionTrendPoint{},
		Plans:            plans,
	}
}

// buildRetentionPlans groups ALL subscriptions by plan (via labeler — see
// plan_label.go: real PlanName when the sync captured one, else a developer
// label or price-tier pseudo-label) and computes, per plan, the SAFE (active)
// count, renewal rate (safe ÷ total in plan) and retained MRR (Σ MRR of SAFE
// subs). Result is sorted by retained MRR descending.
//
// F28: this used to group by the raw Subscription.PlanName, empty for every
// live-data subscription (the Partner API's transactions carry no plan-name
// field) — one unnamed bucket. Grouping by the labeler matches
// active_customers/customer_insights/subscriptions report.
func buildRetentionPlans(subs []*entity.Subscription, labeler planLabeler) []retentionPlan {
	type agg struct {
		total       int
		safeCount   int
		retainedMrr int64
	}
	byPlan := map[string]*agg{}
	order := make([]string, 0)
	for _, s := range subs {
		plan := labeler.label(s)
		a, ok := byPlan[plan]
		if !ok {
			a = &agg{}
			byPlan[plan] = a
			order = append(order, plan)
		}
		a.total++
		if s.RiskState == valueobject.RiskStateSafe {
			a.safeCount++
			a.retainedMrr += s.MRRCents()
		}
	}

	plans := make([]retentionPlan, 0, len(byPlan))
	for _, name := range order {
		a := byPlan[name]
		plans = append(plans, retentionPlan{
			PlanName:         name,
			ActiveSubs:       a.safeCount,
			RenewalRate:      planRenewalRate(a.safeCount, a.total),
			RetainedMrrCents: a.retainedMrr,
		})
	}
	sort.SliceStable(plans, func(i, j int) bool {
		return plans[i].RetainedMrrCents > plans[j].RetainedMrrCents
	})
	return plans
}

// countReactivations counts distinct shops (ShopifyShopGID) that had a reactivation
// event within the [from,to] date range, inclusive of the entire `to` day. Event
// types are matched case-insensitively on the "REACTIVAT" stem (e.g. REACTIVATED,
// reactivation). This is period-scoped — reactivations are inherently a within-window
// count. The upper bound is the day AFTER `to` (exclusive): when `to` is an explicit
// date param, parseDateRange returns it as midnight UTC, so +1 day keeps the whole
// `to` day inclusive (a plain `.After(to)` would drop every event on that day); when
// `to` defaults to `now`, the window is inclusive of the current instant (up to ~24h
// past it), which is acceptable for this coarse in-range count.
func countReactivations(events []*entity.AppEvent, from, to time.Time) int {
	toExclusive := to.AddDate(0, 0, 1)
	seen := map[string]struct{}{}
	for _, e := range events {
		if !strings.Contains(strings.ToUpper(e.EventType), "REACTIVAT") {
			continue
		}
		if e.OccurredAt.Before(from) || !e.OccurredAt.Before(toExclusive) {
			continue
		}
		seen[e.ShopifyShopGID] = struct{}{}
	}
	return len(seen)
}

// buildRetentionTrend converts daily snapshots to the renewal-rate time series.
func buildRetentionTrend(snapshots []*entity.DailyMetricsSnapshot) []retentionTrendPoint {
	trend := make([]retentionTrendPoint, 0, len(snapshots))
	for _, snap := range snapshots {
		trend = append(trend, retentionTrendPoint{
			Date:        snap.Date.Format(dateLayout),
			RenewalRate: renewalRate(snap.RenewalSuccessRate),
		})
	}
	return trend
}

// writeRetentionPlansCSV writes the per-plan renewal table as a CSV attachment.
// Uses encoding/csv so free-text plan names with commas/quotes stay one column.
func writeRetentionPlansCSV(ctx context.Context, w http.ResponseWriter, plans []retentionPlan) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="retention.csv"`)

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"plan", "activeSubs", "renewalRate", "retainedMrrCents"})
	for _, p := range plans {
		_ = cw.Write([]string{
			p.PlanName,
			strconv.Itoa(p.ActiveSubs),
			strconv.FormatFloat(p.RenewalRate, 'f', 4, 64),
			strconv.FormatInt(p.RetainedMrrCents, 10),
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		logging.FromContext(ctx).Error("retention write CSV failed", zap.Error(err))
	}
}
