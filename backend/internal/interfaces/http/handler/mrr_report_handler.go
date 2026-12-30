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
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
	"go.uber.org/zap"
)

// MRRReportHandler serves the "MRR" report (REPORTS.md — monthly recurring
// revenue headline, month-over-month growth, new/churned MRR movement, MRR
// trend, per-plan MRR breakdown). Mirrors the RetentionHandler structure.
type MRRReportHandler struct {
	subRepo      repository.SubscriptionRepository
	snapshotRepo repository.DailyMetricsSnapshotRepository
	appRepo      repository.AppRepository
	partnerRepo  repository.PartnerAccountRepository

	// converter is optional: nil when the database is absent. With no
	// converter, a ?display_currency= request answers 503, never native
	// figures mislabelled with the requested currency (Task 4e brief).
	converter CurrencyConverter

	// planLabelRepo is optional — see SetPlanLabelRepo.
	planLabelRepo repository.PlanLabelRepository
}

// NewMRRReportHandler constructs an MRRReportHandler.
func NewMRRReportHandler(
	subRepo repository.SubscriptionRepository,
	snapshotRepo repository.DailyMetricsSnapshotRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *MRRReportHandler {
	return &MRRReportHandler{
		subRepo:      subRepo,
		snapshotRepo: snapshotRepo,
		appRepo:      appRepo,
		partnerRepo:  partnerRepo,
	}
}

// SetCurrencyConverter supplies the converter used to honour
// ?display_currency= on GetMRRReport.
func (h *MRRReportHandler) SetCurrencyConverter(c CurrencyConverter) {
	h.converter = c
}

// SetPlanLabelRepo wires the plan-label system (plan_label.go) into the MRR
// report's per-plan breakdown (F28). Optional and nil-checked, same pattern
// as every other setter here: an unwired handler keeps compiling and grouping
// by the raw (usually empty, for live data) Subscription.PlanName exactly as
// before.
func (h *MRRReportHandler) SetPlanLabelRepo(repo repository.PlanLabelRepository) {
	h.planLabelRepo = repo
}

// mrrPlan is a single per-plan MRR row in the report.
type mrrPlan struct {
	PlanName   string  `json:"planName"`
	ActiveSubs int     `json:"activeSubs"`
	MrrCents   int64   `json:"mrrCents"`
	PctOfTotal float64 `json:"pctOfTotal"`
}

// mrrTrendPoint is a single point in the MRR time series.
type mrrTrendPoint struct {
	Date     string `json:"date"`
	MrrCents int64  `json:"mrrCents"`
}

// mrrReport is the full JSON contract for the MRR report.
type mrrReport struct {
	Currency        string          `json:"currency"`
	MrrCents        int64           `json:"mrrCents"`
	MomChangePct    float64         `json:"momChangePct"`
	NewMrrCents     int64           `json:"newMrrCents"`
	ChurnedMrrCents int64           `json:"churnedMrrCents"`
	Trend           []mrrTrendPoint `json:"trend"`
	// Interval is the trend granularity: day / week / month.
	Interval string    `json:"interval"`
	Plans    []mrrPlan `json:"plans"`
	// RateDate and Source are the basis of a ?display_currency= conversion,
	// present only when one happened. One rate for the whole response (Task
	// 4e brief) -- every money field above was converted with it. camelCase
	// (not metrics.go's snake_case) to match this struct's own neighbours
	// (mrrCents, momChangePct, ...) -- fix round 1 ruling.
	RateDate string `json:"rateDate,omitempty"`
	Source   string `json:"source,omitempty"`
}

// GetMRRReport returns the MRR report for an app.
// GET /api/v1/apps/{appID}/reports/mrr?from=YYYY-MM-DD&to=YYYY-MM-DD&format=csv
func (h *MRRReportHandler) GetMRRReport(w http.ResponseWriter, r *http.Request) {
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
		writeMRRRepoError(r.Context(), w, "FindByAppID", err)
		return
	}

	snapshots, err := h.snapshotRepo.FindByAppIDRange(r.Context(), app.ID, from, to)
	if err != nil {
		writeMRRRepoError(r.Context(), w, "FindByAppIDRange", err)
		return
	}

	// A genuinely mixed subscription currency set must 503 on the NATIVE
	// path too (F27), not only when a conversion is requested below. Without
	// this, buildMRRReport sums MRR across currencies and labels the total
	// with whichever one reportCurrencyFromSubs saw first — a confidently
	// wrong number. An all-unknown set ("" currency, no known ones at all)
	// is NOT refused: that already renders honestly with no symbol.
	if known, _ := service.SubscriptionCurrencyBreakdown(subs); len(known) > 1 {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, msgMixedCurrencyNative)
		return
	}

	interval := resolveTrendInterval(from, to)
	labeler := newPlanLabeler(planLabelMapFor(r.Context(), h.planLabelRepo, app.ID))
	plans := buildMRRPlans(subs, labeler)
	report := buildMRRReport(subs, plans, snapshots, from, to)
	report.Interval = string(interval)
	report.Trend = buildMRRTrend(downsampleSnapshots(snapshots, interval))

	// ?display_currency= converts every MRR figure above (headline, new,
	// churned, trend, per-plan) at ONE rate for the whole response —
	// ConvertAtPeriodEnd, never ConvertFlow. MRR is each store's LAST
	// recurring charge; per-row dates would price one figure in as many
	// historical rates as there are stores (Task 4e brief, ADR-067).
	displayCurrency := requestedDisplayCurrency(r)
	if displayCurrency != "" {
		if h.converter == nil {
			writeCurrencyUnavailable(w, msgCurrencyConverterUnavailable)
			return
		}
		if report.Currency == "" {
			writeCurrencyUnavailable(w, msgSourceCurrencyUnknown)
			return
		}
		// A mixed or partially-unknown subscription currency set must 503
		// the WHOLE report rather than convert every plan/trend point at
		// the first subscription's rate (fix round 2 -- round 1's earnings
		// guard, applied to the sibling collection MRR converts from).
		if known, unknown := service.SubscriptionCurrencyBreakdown(subs); unknown > 0 || len(known) > 1 {
			writeCurrencyUnavailable(w, msgMixedSourceCurrency)
			return
		}
		converted, convErr := convertMRRReportAtPeriodEnd(r.Context(), h.converter, report, report.Currency, displayCurrency, to)
		if convErr != nil {
			writeCurrencyUnavailable(w, msgExchangeRateUnavailable)
			return
		}
		report = converted
	}

	// The currency/rateDate columns appear only when display_currency was
	// requested -- the native CSV stays byte-identical to before (fix
	// round 1, I2).
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		writeMRRPlansCSV(r.Context(), w, report.Plans, displayCurrency, report.RateDate)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(report); err != nil {
		logging.FromContext(r.Context()).Error("encode report failed", zap.Error(err))
	}
}

// convertMRRReportAtPeriodEnd converts every money field on an mrrReport —
// headline, new/churned movement, trend and per-plan MRR — using the SAME
// rate: periodEnd, looked up once per call but deterministically the same
// rate each time (same pair, same date). Deliberately ConvertAtPeriodEnd and
// never ConvertFlow: these are point-in-time run-rate figures, not realised
// flows (Task 4e brief).
func convertMRRReportAtPeriodEnd(
	ctx context.Context,
	conv CurrencyConverter,
	report mrrReport,
	from, to string,
	periodEnd time.Time,
) (mrrReport, error) {
	var rateDate, source string
	convertCents := func(cents int64) (int64, error) {
		converted, err := conv.ConvertAtPeriodEnd(ctx, cents, from, to, periodEnd)
		if err != nil {
			return 0, err
		}
		if source == "" {
			rateDate = converted.RateDate.Format(dateLayout)
			source = converted.Source
		}
		return converted.AmountCents, nil
	}

	mrrCents, err := convertCents(report.MrrCents)
	if err != nil {
		return mrrReport{}, err
	}
	newMrrCents, err := convertCents(report.NewMrrCents)
	if err != nil {
		return mrrReport{}, err
	}
	churnedMrrCents, err := convertCents(report.ChurnedMrrCents)
	if err != nil {
		return mrrReport{}, err
	}

	trend := make([]mrrTrendPoint, len(report.Trend))
	for i, pt := range report.Trend {
		cents, err := convertCents(pt.MrrCents)
		if err != nil {
			return mrrReport{}, err
		}
		trend[i] = mrrTrendPoint{Date: pt.Date, MrrCents: cents}
	}

	plans := make([]mrrPlan, len(report.Plans))
	for i, p := range report.Plans {
		cents, err := convertCents(p.MrrCents)
		if err != nil {
			return mrrReport{}, err
		}
		plans[i] = mrrPlan{PlanName: p.PlanName, ActiveSubs: p.ActiveSubs, MrrCents: cents, PctOfTotal: p.PctOfTotal}
	}

	out := report
	out.Currency = to
	out.MrrCents = mrrCents
	out.NewMrrCents = newMrrCents
	out.ChurnedMrrCents = churnedMrrCents
	out.Trend = trend
	out.Plans = plans
	out.RateDate = rateDate
	out.Source = source
	return out, nil
}

// writeMRRRepoError logs a repository failure and responds 503. These repos have
// no not-found sentinel — every error is an infrastructure failure (ADR-042).
func writeMRRRepoError(ctx context.Context, w http.ResponseWriter, op string, err error) {
	logging.FromContext(ctx).Error("repo error", zap.String("op", op), zap.Error(err))
	apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
}

// momChangePct returns the signed growth ratio of MRR: (latest − baseline) / baseline,
// where baseline is the FIRST in-range snapshot's ActiveMRRCents and latest is the last.
// The "mom" name reflects the default 30-day range (start-vs-latest ≈ month-over-month);
// with a wider selected range this is range-start-to-latest, not a trailing calendar
// month. This is a growth ratio, NOT a rate — intentionally not clamped to [0,1] (a
// doubling → 1.0, a halving → -0.5). Returns 0 when there are fewer than 2 snapshots or
// the baseline is <= 0 (the frontend hides the delta when there are <2 snapshots).
func momChangePct(snapshots []*entity.DailyMetricsSnapshot) float64 {
	if len(snapshots) < 2 {
		return 0
	}
	baseline := snapshots[0].ActiveMRRCents
	if baseline <= 0 {
		return 0
	}
	latest := snapshots[len(snapshots)-1].ActiveMRRCents
	return float64(latest-baseline) / float64(baseline)
}

// buildMRRReport aggregates the MRR headline, MoM growth, new/churned MRR movement
// and currency. The headline mrrCents is the latest in-range snapshot's
// ActiveMRRCents (0 when no snapshot in range).
func buildMRRReport(subs []*entity.Subscription, plans []mrrPlan, snapshots []*entity.DailyMetricsSnapshot, from, to time.Time) mrrReport {
	currency := reportCurrencyFromSubs(subs)

	var mrrCents int64
	if latest := latestSnapshot(snapshots); latest != nil {
		mrrCents = latest.ActiveMRRCents
	}

	// New/churned MRR are period-scoped movements over the [from,to] window,
	// inclusive of the entire `to` day (matching retention's boundary). "New" counts
	// only subs that are CURRENTLY SAFE and STARTED in-range (StartDate() = the real
	// business start, NOT the record-created CreatedAt which resets on every rebuild) —
	// a sub started in-range that has since gone at-risk/churned is excluded from New
	// (and, if it churned in-range, shows under Churned instead).
	toExclusive := to.AddDate(0, 0, 1)
	var newMrrCents, churnedMrrCents int64
	for _, s := range subs {
		start := s.StartDate()
		if s.RiskState == valueobject.RiskStateSafe &&
			!start.Before(from) && start.Before(toExclusive) {
			newMrrCents += s.MRRCents()
		}
		if s.RiskState == valueobject.RiskStateChurned {
			churned := churnedDateOf(s)
			if churned != nil && !churned.Before(from) && churned.Before(toExclusive) {
				churnedMrrCents += s.MRRCents()
			}
		}
	}

	return mrrReport{
		Currency:        currency,
		MrrCents:        mrrCents,
		MomChangePct:    momChangePct(snapshots),
		NewMrrCents:     newMrrCents,
		ChurnedMrrCents: churnedMrrCents,
		Trend:           []mrrTrendPoint{},
		Plans:           plans,
	}
}

// buildMRRPlans groups ALL subscriptions by plan (via labeler — see
// plan_label.go: real PlanName when the sync captured one, else a developer
// label or price-tier pseudo-label, e.g. "$29.00/mo") and computes, per plan,
// the SAFE (active) count, MRR (Σ MRR of SAFE subs) and its share of total
// plan MRR. Result is sorted by MRR descending.
//
// F28: this used to group by the raw Subscription.PlanName, which the ledger
// rebuild leaves empty for every subscription derived from live Partner-API
// transactions (they carry no plan-name field) — so every live app rendered
// one unnamed bucket here. Grouping by the labeler instead matches what
// active_customers/customer_insights/subscriptions report already do.
func buildMRRPlans(subs []*entity.Subscription, labeler planLabeler) []mrrPlan {
	type agg struct {
		safeCount int
		mrr       int64
	}
	byPlan := map[string]*agg{}
	order := make([]string, 0)
	var totalMrr int64
	for _, s := range subs {
		plan := labeler.label(s)
		a, ok := byPlan[plan]
		if !ok {
			a = &agg{}
			byPlan[plan] = a
			order = append(order, plan)
		}
		if s.RiskState == valueobject.RiskStateSafe {
			a.safeCount++
			a.mrr += s.MRRCents()
			totalMrr += s.MRRCents()
		}
	}

	plans := make([]mrrPlan, 0, len(byPlan))
	for _, name := range order {
		a := byPlan[name]
		pct := 0.0
		if totalMrr > 0 {
			pct = float64(a.mrr) / float64(totalMrr)
		}
		plans = append(plans, mrrPlan{
			PlanName:   name,
			ActiveSubs: a.safeCount,
			MrrCents:   a.mrr,
			PctOfTotal: pct,
		})
	}
	sort.SliceStable(plans, func(i, j int) bool {
		return plans[i].MrrCents > plans[j].MrrCents
	})
	return plans
}

// buildMRRTrend converts daily snapshots to the MRR time series (ascending).
func buildMRRTrend(snapshots []*entity.DailyMetricsSnapshot) []mrrTrendPoint {
	trend := make([]mrrTrendPoint, 0, len(snapshots))
	for _, snap := range snapshots {
		trend = append(trend, mrrTrendPoint{
			Date:     snap.Date.Format(dateLayout),
			MrrCents: snap.ActiveMRRCents,
		})
	}
	return trend
}

// writeMRRPlansCSV writes the per-plan MRR table as a CSV attachment. Uses
// encoding/csv so free-text plan names with commas/quotes stay one column.
//
// displayCurrency is "" for a native (unconverted) report -- the header and
// every row stay EXACTLY as before this feature. When non-empty, a
// "currency" and "rateDate" column are appended (the same value on every
// row -- MRR converts the whole response at ONE rate), so two downloads of
// the same report minutes apart are distinguishable instead of silently
// differing by the day's FX rate with nothing in the file saying so (fix
// round 1, I2).
func writeMRRPlansCSV(ctx context.Context, w http.ResponseWriter, plans []mrrPlan, displayCurrency, rateDate string) {
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="mrr.csv"`)

	cw := csv.NewWriter(w)
	header := []string{"plan", "activeSubs", "mrrCents", "pctOfTotal"}
	if displayCurrency != "" {
		header = append(header, "currency", "rateDate")
	}
	_ = cw.Write(header)
	for _, p := range plans {
		row := []string{
			p.PlanName,
			strconv.Itoa(p.ActiveSubs),
			strconv.FormatInt(p.MrrCents, 10),
			strconv.FormatFloat(p.PctOfTotal, 'f', 4, 64),
		}
		if displayCurrency != "" {
			row = append(row, displayCurrency, rateDate)
		}
		_ = cw.Write(row)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		logging.FromContext(ctx).Error("write CSV failed", zap.Error(err))
	}
}
