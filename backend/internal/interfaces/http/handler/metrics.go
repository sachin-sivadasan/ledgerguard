package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
	"go.uber.org/zap"
)

// MetricsAggregator interface for aggregating metrics across periods
type MetricsAggregator interface {
	GetPeriodMetrics(ctx context.Context, appID uuid.UUID, dateRange valueobject.DateRange) (*entity.PeriodMetrics, error)
}

// TrendProvider provides downsampled snapshot trends
type TrendProvider interface {
	GetTrendSnapshots(ctx context.Context, appID uuid.UUID, from, to time.Time, granularity valueobject.Granularity) ([]*entity.DailyMetricsSnapshot, error)
}

type MetricsHandler struct {
	aggregator    MetricsAggregator
	trendProvider TrendProvider
	appRepo       repository.AppRepository
	partnerRepo   repository.PartnerAccountRepository
	tracker       domainservice.EventTracker

	// subRepo answers two questions the snapshot cannot.
	//
	// The dashboard's figures come from daily_metrics_snapshot, which since
	// migration 000057 DOES carry a currency column — so the unit now travels
	// with the number (entity.MetricsSummary.Currency) and is no longer
	// re-inferred here. Two jobs remain for the subscriptions:
	//
	//  1. MIXED-currency detection. The snapshot has one currency column for
	//     one row, so it can say "EUR" but never "EUR and USD, summed" (F27).
	//     CurrencyBreakdown over the subscriptions is the only thing that can,
	//     and conversion must refuse on a set that disagrees.
	//  2. Rows written BEFORE migration 000057, whose currency is '' because
	//     nothing recorded one. They are re-derived on the next sync; until
	//     then the subscriptions give the same answer the engine would have
	//     written (metrics_engine.go, firstCurrency), so this is a fallback to
	//     the same rule rather than a second, disagreeing source of truth.
	subRepo repository.SubscriptionRepository

	// converter is optional, like subRepo: nil when the database is absent.
	// With no converter, a ?display_currency= request answers 503, never
	// native figures mislabelled with the requested currency (Task 4e brief).
	converter CurrencyConverter
}

// SetSubscriptionRepo supplies the repository used to resolve the display
// currency. Optional: with no repo the response reports no currency, and the
// client renders an amount with no symbol rather than a wrong one.
func (h *MetricsHandler) SetSubscriptionRepo(r repository.SubscriptionRepository) {
	h.subRepo = r
}

// SetCurrencyConverter supplies the converter used to honour
// ?display_currency= on GetLatestMetrics.
func (h *MetricsHandler) SetCurrencyConverter(c CurrencyConverter) {
	h.converter = c
}

// SetTracker sets the event tracker for dashboard view events.
func (h *MetricsHandler) SetTracker(t domainservice.EventTracker) {
	h.tracker = t
}

func NewMetricsHandler(
	aggregator MetricsAggregator,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *MetricsHandler {
	return &MetricsHandler{
		aggregator:  aggregator,
		appRepo:     appRepo,
		partnerRepo: partnerRepo,
	}
}

// SetTrendProvider sets the trend provider for the trend endpoint.
func (h *MetricsHandler) SetTrendProvider(tp TrendProvider) {
	h.trendProvider = tp
}

// GetLatestMetrics returns the latest metrics for an app.
// GET /api/v1/apps/{appID}/metrics/latest
// appID is numeric (e.g., "4599915"), backend constructs full GID
func (h *MetricsHandler) GetLatestMetrics(w http.ResponseWriter, r *http.Request) {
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

	// Track dashboard view
	if h.tracker != nil {
		h.tracker.Track(r.Context(), user.ID.String(), "dashboard_viewed", domainservice.EventProperties{
			"app_id": app.ID.String(),
		})
	}

	// This route used to answer with nine hardcoded constants — active_mrr_cents
	// 125000, 45 safe subscriptions, a 92% renewal rate — under a
	// "TODO: Calculate real metrics", while firing the real dashboard_viewed event
	// above. It is the dashboard's own endpoint, so every developer who opened the
	// dashboard was shown the same invented figures as their own revenue.
	if h.aggregator == nil {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "metrics are temporarily unavailable")
		return
	}

	dateRange := valueobject.DateRangeForPreset(valueobject.TimeRangeThisMonth, time.Now().UTC())
	periodMetrics, err := h.aggregator.GetPeriodMetrics(r.Context(), app.ID, dateRange)
	if err != nil {
		logging.FromContext(r.Context()).Error("failed to get latest metrics", zap.String("app_id", app.ID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch metrics")
		return
	}

	// An app with no snapshots has no metrics, and zero is the honest answer. The
	// response keeps every field so the client renders an empty dashboard rather
	// than erroring on a missing key.
	var current entity.MetricsSummary
	if periodMetrics != nil && periodMetrics.Current != nil {
		current = *periodMetrics.Current
	}

	// The unit comes from the snapshot the figures came from. "" when it
	// cannot be determined — the client then renders the amount unlabelled,
	// which is honest, rather than assuming dollars.
	var subs []*entity.Subscription
	if h.subRepo != nil {
		if s, err := h.subRepo.FindByAppID(r.Context(), app.ID); err == nil {
			subs = s
		}
	}
	currency := snapshotCurrencyOrSubsFallback(current.Currency, subs)

	// ?display_currency= converts the four point-in-time balances below at
	// ONE rate for the whole response (ConvertAtPeriodEnd, never
	// ConvertFlow — these are balances, not realised flows). "" (absent or
	// empty) means no conversion: the default that keeps every existing
	// client working unchanged (Task 4e brief).
	displayCurrency := requestedDisplayCurrency(r)
	var rateDate, source string
	if displayCurrency != "" {
		if h.converter == nil {
			writeCurrencyUnavailable(w, msgCurrencyConverterUnavailable)
			return
		}
		if currency == "" {
			writeCurrencyUnavailable(w, msgSourceCurrencyUnknown)
			return
		}
		// A mixed or partially-unknown subscription currency set must 503
		// rather than convert the snapshot's cents at the first
		// subscription's rate (fix round 2 -- same guard as earnings/MRR).
		//
		// `currency` is now the snapshot's OWN currency column (migration
		// 000057), not an inference from another collection -- so the
		// figures and their unit come from the same row. What the column
		// cannot express is a MIXED set: it holds one currency for one
		// row, and the engine writes the first one it saw while summing
		// cents across all of them (F27). CurrencyBreakdown over the
		// subscriptions is the only available detector for that, which is
		// why this guard still reads them.
		if known, unknown := domainservice.SubscriptionCurrencyBreakdown(subs); unknown > 0 || len(known) > 1 {
			writeCurrencyUnavailable(w, msgMixedSourceCurrency)
			return
		}
		converted, basis, convErr := convertMetricsSummaryAtPeriodEnd(
			r.Context(), h.converter, current, currency, displayCurrency, dateRange.End)
		if convErr != nil {
			writeCurrencyUnavailable(w, msgExchangeRateUnavailable)
			return
		}
		current = converted
		currency = displayCurrency
		rateDate = basis.rateDate
		source = basis.source
	}

	resp := map[string]interface{}{
		"app_id": app.ID.String(),
		// as_of is the snapshot's own date, not "now" — the dashboard's only
		// signal that a sync has stalled (F35). "" (shown as absent on the
		// wire via asOfString) means no snapshot exists yet.
		"as_of":                   asOfString(current.AsOf),
		"currency":                currency,
		"active_mrr_cents":        current.ActiveMRRCents,
		"revenue_at_risk_cents":   current.RevenueAtRiskCents,
		"usage_revenue_cents":     current.UsageRevenueCents,
		"total_revenue_cents":     current.TotalRevenueCents,
		"renewal_success_rate":    current.RenewalSuccessRate,
		"safe_count":              current.SafeCount,
		"one_cycle_missed_count":  current.OneCycleMissedCount,
		"two_cycles_missed_count": current.TwoCyclesMissedCount,
		"churned_count":           current.ChurnedCount,
	}
	// Only present when a conversion actually happened -- the native response
	// must stay byte-identical to today's, with no new keys (Task 4e brief).
	if displayCurrency != "" {
		resp["rate_date"] = rateDate
		resp["source"] = source
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// metricsConversionBasis is the rate_date/source pair a converted response
// carries, once per response. Unexported to this file: metrics.go reports it
// through plain map keys rather than a shared JSON-tagged struct, since
// GetLatestMetrics builds its response as a map, not a struct.
type metricsConversionBasis struct {
	rateDate string
	source   string
}

// convertMetricsSummaryAtPeriodEnd converts the four money fields on a
// MetricsSummary at ONE rate — the snapshot's own period end — never per
// field and never per sub-period. These are point-in-time balances (MRR,
// revenue-at-risk, usage, total revenue), so ConvertAtPeriodEnd is the only
// correct policy (Task 4e brief, ADR-067).
func convertMetricsSummaryAtPeriodEnd(
	ctx context.Context,
	conv CurrencyConverter,
	s entity.MetricsSummary,
	from, to string,
	periodEnd time.Time,
) (entity.MetricsSummary, *metricsConversionBasis, error) {
	var basis *metricsConversionBasis
	convertCents := func(cents int64) (int64, error) {
		converted, err := conv.ConvertAtPeriodEnd(ctx, cents, from, to, periodEnd)
		if err != nil {
			return 0, err
		}
		if basis == nil {
			basis = &metricsConversionBasis{
				rateDate: converted.RateDate.Format(dateLayout),
				source:   converted.Source,
			}
		}
		return converted.AmountCents, nil
	}

	mrr, err := convertCents(s.ActiveMRRCents)
	if err != nil {
		return entity.MetricsSummary{}, nil, err
	}
	risk, err := convertCents(s.RevenueAtRiskCents)
	if err != nil {
		return entity.MetricsSummary{}, nil, err
	}
	usage, err := convertCents(s.UsageRevenueCents)
	if err != nil {
		return entity.MetricsSummary{}, nil, err
	}
	total, err := convertCents(s.TotalRevenueCents)
	if err != nil {
		return entity.MetricsSummary{}, nil, err
	}

	out := s
	out.ActiveMRRCents = mrr
	out.RevenueAtRiskCents = risk
	out.UsageRevenueCents = usage
	out.TotalRevenueCents = total
	return out, basis, nil
}

// trendSnapshotResponse represents a single snapshot in the trend response
type trendSnapshotResponse struct {
	Date                 string  `json:"date"`
	ActiveMRRCents       int64   `json:"active_mrr_cents"`
	RevenueAtRiskCents   int64   `json:"revenue_at_risk_cents"`
	UsageRevenueCents    int64   `json:"usage_revenue_cents"`
	TotalRevenueCents    int64   `json:"total_revenue_cents"`
	RenewalSuccessRate   float64 `json:"renewal_success_rate"`
	SafeCount            int     `json:"safe_count"`
	OneCycleMissedCount  int     `json:"one_cycle_missed_count"`
	TwoCyclesMissedCount int     `json:"two_cycles_missed_count"`
	ChurnedCount         int     `json:"churned_count"`
	TotalSubscriptions   int     `json:"total_subscriptions"`
}

// GetMetricsTrend returns time-series snapshots with optional granularity downsampling.
// GET /api/v1/apps/{appID}/metrics/trend?months=6&granularity=daily
func (h *MetricsHandler) GetMetricsTrend(w http.ResponseWriter, r *http.Request) {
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

	if h.trendProvider == nil {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "trend provider not configured")
		return
	}

	// Parse months (1-12, default 6)
	months := 6
	if m := r.URL.Query().Get("months"); m != "" {
		if parsed, err := strconv.Atoi(m); err == nil && parsed >= 1 && parsed <= 12 {
			months = parsed
		}
	}

	// Parse granularity
	granularity := valueobject.ParseGranularity(r.URL.Query().Get("granularity"))

	now := time.Now().UTC()
	from := now.AddDate(0, -months, 0)

	snapshots, err := h.trendProvider.GetTrendSnapshots(r.Context(), app.ID, from, now, granularity)
	if err != nil {
		logging.FromContext(r.Context()).Error("failed to get trend snapshots", zap.String("app_id", app.ID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch trend data")
		return
	}

	// Build response
	data := make([]trendSnapshotResponse, 0, len(snapshots))
	for _, s := range snapshots {
		data = append(data, trendSnapshotResponse{
			Date:                 s.Date.Format("2006-01-02"),
			ActiveMRRCents:       s.ActiveMRRCents,
			RevenueAtRiskCents:   s.RevenueAtRiskCents,
			UsageRevenueCents:    s.UsageRevenueCents,
			TotalRevenueCents:    s.TotalRevenueCents,
			RenewalSuccessRate:   s.RenewalSuccessRate,
			SafeCount:            s.SafeCount,
			OneCycleMissedCount:  s.OneCycleMissedCount,
			TwoCyclesMissedCount: s.TwoCyclesMissedCount,
			ChurnedCount:         s.ChurnedCount,
			TotalSubscriptions:   s.TotalSubscriptions,
		})
	}

	resp := map[string]any{
		// The NATIVE currency of every *_cents field in these snapshots.
		// The trend endpoint does not honour ?display_currency= -- like the
		// forecast it is a series, and converting a series at one rate
		// misstates every point but the last (ADR-067 section 7). Reported
		// so the chart can say what it is plotting rather than inheriting
		// the dashboard's converted label.
		"currency":    latestSnapshotCurrency(snapshots),
		"granularity": granularity.String(),
		"data_points": len(data),
		"snapshots":   data,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// metricsResponse represents the JSON response for period metrics
type metricsResponse struct {
	Period   periodResponse          `json:"period"`
	Current  *metricsSummaryResponse `json:"current,omitempty"`
	Previous *metricsSummaryResponse `json:"previous,omitempty"`
	Delta    *metricsDeltaResponse   `json:"delta,omitempty"`
	// Currency is ALWAYS present: it is the unit of every *_cents field in
	// this response, whether or not a conversion happened. It was omitempty
	// until 2026-12-25, which meant the default (native) response carried no
	// currency at all -- so Flutter fell back to '' and
	// formatMoneyCentsWhole rendered the dashboard's money with no symbol.
	// An absent unit is not a smaller lie than a wrong one when the field
	// exists precisely to carry the unit. "" still means "the data does not
	// say", and the client renders unlabelled; the key itself is not
	// conditional.
	Currency string `json:"currency"`
	// RateDate and Source are the BASIS of a conversion, so they really are
	// absent when none happened -- there is no rate to report.
	// Top-level (not nested in Current/Previous): one rate converts BOTH
	// summaries, the same "one rate per response" policy as GetLatestMetrics
	// and the MRR report, mirroring this struct's sibling fields rather than
	// GetLatestMetrics's flat map.
	RateDate string `json:"rate_date,omitempty"`
	Source   string `json:"source,omitempty"`
}

type periodResponse struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type metricsSummaryResponse struct {
	// AsOf is the date the snapshot behind this summary was computed for —
	// NOT periodResponse.End, which is the requested range, not evidence of a
	// recent sync (F35). "" when no snapshot was found for the period: the
	// honest absence, not a guess.
	AsOf                 string  `json:"as_of,omitempty"`
	ActiveMRRCents       int64   `json:"active_mrr_cents"`
	RevenueAtRiskCents   int64   `json:"revenue_at_risk_cents"`
	UsageRevenueCents    int64   `json:"usage_revenue_cents"`
	TotalRevenueCents    int64   `json:"total_revenue_cents"`
	RenewalSuccessRate   float64 `json:"renewal_success_rate"`
	SafeCount            int     `json:"safe_count"`
	OneCycleMissedCount  int     `json:"one_cycle_missed_count"`
	TwoCyclesMissedCount int     `json:"two_cycles_missed_count"`
	ChurnedCount         int     `json:"churned_count"`
}

// asOfString formats a MetricsSummary.AsOf for the wire, or "" when no
// snapshot was found (zero time) — never "now" and never the requested
// period end, both of which would hide a stalled sync (F35).
func asOfString(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

type metricsDeltaResponse struct {
	ActiveMRRPercent      *float64 `json:"active_mrr_percent,omitempty"`
	RevenueAtRiskPercent  *float64 `json:"revenue_at_risk_percent,omitempty"`
	UsageRevenuePercent   *float64 `json:"usage_revenue_percent,omitempty"`
	TotalRevenuePercent   *float64 `json:"total_revenue_percent,omitempty"`
	RenewalSuccessPercent *float64 `json:"renewal_success_rate_percent,omitempty"`
	ChurnCountPercent     *float64 `json:"churn_count_percent,omitempty"`
}

// GetMetricsByPeriod returns aggregated metrics for a time period with delta comparison.
// GET /api/v1/apps/{appID}/metrics?start=YYYY-MM-DD&end=YYYY-MM-DD
// If start/end not provided, defaults to this month
func (h *MetricsHandler) GetMetricsByPeriod(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	app, appLookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if appLookupErr != nil {
		apierror.WriteStatus(w, appLookupErr.statusCode, appLookupErr.message)
		return
	}

	// Parse date range from query parameters
	now := time.Now().UTC()
	dateRange, err := h.parseDateRange(r, now)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, err.Error())
		return
	}

	// A handler with no aggregator is a server misconfiguration, and zeros would
	// be a different false statement — "you have no revenue" rather than "we
	// cannot tell you". main.go's else branch really does pass nil, so say so.
	if h.aggregator == nil {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "metrics are temporarily unavailable")
		return
	}

	// Get period metrics
	periodMetrics, err := h.aggregator.GetPeriodMetrics(r.Context(), app.ID, dateRange)
	if err != nil {
		logging.FromContext(r.Context()).Error("failed to get period metrics", zap.String("app_id", app.ID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch metrics")
		return
	}

	// No snapshots for the period means no metrics, and the honest answer is
	// zeros. This branch used to call writeMockPeriodMetrics, which answered
	// 100000 * (1 + (month-1)*0.05 + (year-2025)*0.60) with a "previous period"
	// 5% below it — so every app without data showed ~5% month-over-month growth
	// and a renewal rate creeping toward 98%, with nothing behind it to reconcile
	// against and no marker in the response to distinguish it (F14).
	if periodMetrics == nil {
		// MetricsAggregationService never returns (nil, nil), but the aggregator is
		// an interface and this file now holds three test doubles for it. Guarded
		// the same way as GetLatestMetrics rather than differently in the same file.
		periodMetrics = &entity.PeriodMetrics{Period: dateRange}
	}
	if periodMetrics.Current == nil && periodMetrics.Previous == nil {
		logging.FromContext(r.Context()).Info("no metrics data for period; returning zeros",
			zap.String("app_id", app.ID.String()),
			zap.String("from", dateRange.Start.Format("2006-01-02")),
			zap.String("to", dateRange.End.Format("2006-01-02")))
		periodMetrics.Current = &entity.MetricsSummary{}
	}

	// ?display_currency= converts Current AND Previous at ONE rate — the
	// REQUESTED period's own end (dateRange.End), never "now". This is the
	// one thing GetLatestMetrics cannot do (it ignores any date range and
	// always reports "this month"): this handler already has the date range
	// the caller asked for, so it converts at that range's end rather than
	// routing to the other handler and showing the wrong period under the
	// right label (Task 4f fix round 1 — a note cannot fix a mislabelled
	// figure). ConvertAtPeriodEnd, never ConvertFlow: these are point-in-time
	// balances (MRR, revenue-at-risk, usage, total), identical policy to
	// GetLatestMetrics and the MRR report (Task 4e brief, ADR-067).
	displayCurrency := requestedDisplayCurrency(r)

	// The unit of the figures as they stand, before any conversion: the
	// snapshot's own currency column (migration 000057), carried up on
	// MetricsSummary. Read unconditionally, because the native response
	// reports it too -- that is the whole point of emitting `currency`
	// always rather than only when converting.
	var subs []*entity.Subscription
	if h.subRepo != nil {
		if s, err := h.subRepo.FindByAppID(r.Context(), app.ID); err == nil {
			subs = s
		}
	}
	// Current can still be nil here when only the PREVIOUS period had
	// snapshots, so read through a nil-safe accessor rather than
	// dereferencing (the pre-existing conversion block below already
	// dereferenced it unguarded; that is a separate latent panic this
	// accessor also removes for the currency read).
	nativeCurrency := ""
	if periodMetrics.Current != nil {
		nativeCurrency = periodMetrics.Current.Currency
	} else if periodMetrics.Previous != nil {
		nativeCurrency = periodMetrics.Previous.Currency
	}
	sourceCurrency := snapshotCurrencyOrSubsFallback(nativeCurrency, subs)
	respCurrency := sourceCurrency

	var rateDate, source string
	if displayCurrency != "" {
		if h.converter == nil {
			writeCurrencyUnavailable(w, msgCurrencyConverterUnavailable)
			return
		}

		// Same policy as GetLatestMetrics: an unknown source currency and a
		// subscription set that disagrees on currency both 503 the WHOLE
		// response rather than convert at a guessed or first-seen rate.
		if sourceCurrency == "" {
			writeCurrencyUnavailable(w, msgSourceCurrencyUnknown)
			return
		}
		if known, unknown := domainservice.SubscriptionCurrencyBreakdown(subs); unknown > 0 || len(known) > 1 {
			writeCurrencyUnavailable(w, msgMixedSourceCurrency)
			return
		}

		if periodMetrics.Current != nil {
			convertedCurrent, basis, convErr := convertMetricsSummaryAtPeriodEnd(
				r.Context(), h.converter, *periodMetrics.Current, sourceCurrency, displayCurrency, dateRange.End)
			if convErr != nil {
				writeCurrencyUnavailable(w, msgExchangeRateUnavailable)
				return
			}
			periodMetrics.Current = &convertedCurrent
			if basis != nil {
				rateDate = basis.rateDate
				source = basis.source
			}
		}

		if periodMetrics.Previous != nil {
			convertedPrevious, prevBasis, convErr := convertMetricsSummaryAtPeriodEnd(
				r.Context(), h.converter, *periodMetrics.Previous, sourceCurrency, displayCurrency, dateRange.End)
			if convErr != nil {
				writeCurrencyUnavailable(w, msgExchangeRateUnavailable)
				return
			}
			periodMetrics.Previous = &convertedPrevious
			// Both summaries convert at one rate, so this basis equals the
			// Current one -- it is only read when Current was absent, which
			// would otherwise report converted figures with no basis.
			if rateDate == "" && prevBasis != nil {
				rateDate = prevBasis.rateDate
				source = prevBasis.source
			}
		}

		respCurrency = displayCurrency
	}

	// Convert to response
	resp := h.toMetricsResponse(periodMetrics)
	// Unconditional: every *_cents field above is denominated in something,
	// and the native response has to say so too. rate_date/source stay
	// conditional -- they describe a conversion that may not have happened.
	resp.Currency = respCurrency
	if displayCurrency != "" {
		resp.RateDate = rateDate
		resp.Source = source
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// parseDateRange extracts and validates start/end from query params
func (h *MetricsHandler) parseDateRange(r *http.Request, now time.Time) (valueobject.DateRange, error) {
	startStr := r.URL.Query().Get("start")
	endStr := r.URL.Query().Get("end")

	// Default to this month if not provided
	if startStr == "" || endStr == "" {
		return valueobject.DateRangeForPreset(valueobject.TimeRangeThisMonth, now), nil
	}

	start, err := time.Parse("2006-01-02", startStr)
	if err != nil {
		return valueobject.DateRange{}, err
	}

	end, err := time.Parse("2006-01-02", endStr)
	if err != nil {
		return valueobject.DateRange{}, err
	}

	return valueobject.NewDateRange(start, end), nil
}

// toMetricsResponse converts domain model to JSON response
func (h *MetricsHandler) toMetricsResponse(pm *entity.PeriodMetrics) metricsResponse {
	resp := metricsResponse{
		Period: periodResponse{
			Start: pm.Period.Start.Format("2006-01-02"),
			End:   pm.Period.End.Format("2006-01-02"),
		},
	}

	if pm.Current != nil {
		resp.Current = &metricsSummaryResponse{
			AsOf:                 asOfString(pm.Current.AsOf),
			ActiveMRRCents:       pm.Current.ActiveMRRCents,
			RevenueAtRiskCents:   pm.Current.RevenueAtRiskCents,
			UsageRevenueCents:    pm.Current.UsageRevenueCents,
			TotalRevenueCents:    pm.Current.TotalRevenueCents,
			RenewalSuccessRate:   pm.Current.RenewalSuccessRate,
			SafeCount:            pm.Current.SafeCount,
			OneCycleMissedCount:  pm.Current.OneCycleMissedCount,
			TwoCyclesMissedCount: pm.Current.TwoCyclesMissedCount,
			ChurnedCount:         pm.Current.ChurnedCount,
		}
	}

	if pm.Previous != nil {
		resp.Previous = &metricsSummaryResponse{
			AsOf:                 asOfString(pm.Previous.AsOf),
			ActiveMRRCents:       pm.Previous.ActiveMRRCents,
			RevenueAtRiskCents:   pm.Previous.RevenueAtRiskCents,
			UsageRevenueCents:    pm.Previous.UsageRevenueCents,
			TotalRevenueCents:    pm.Previous.TotalRevenueCents,
			RenewalSuccessRate:   pm.Previous.RenewalSuccessRate,
			SafeCount:            pm.Previous.SafeCount,
			OneCycleMissedCount:  pm.Previous.OneCycleMissedCount,
			TwoCyclesMissedCount: pm.Previous.TwoCyclesMissedCount,
			ChurnedCount:         pm.Previous.ChurnedCount,
		}
	}

	if pm.Delta != nil {
		resp.Delta = &metricsDeltaResponse{
			ActiveMRRPercent:      pm.Delta.ActiveMRRPercent,
			RevenueAtRiskPercent:  pm.Delta.RevenueAtRiskPercent,
			UsageRevenuePercent:   pm.Delta.UsageRevenuePercent,
			TotalRevenuePercent:   pm.Delta.TotalRevenuePercent,
			RenewalSuccessPercent: pm.Delta.RenewalSuccessPercent,
			ChurnCountPercent:     pm.Delta.ChurnCountPercent,
		}
	}

	return resp
}

// AggregateMetricsResponse represents combined metrics across all apps
type AggregateMetricsResponse struct {
	// AppCount counts the apps whose metrics are actually IN the totals below.
	// It used to be len(apps), which counted apps whose metrics failed to load
	// while AverageRenewalRate divided by only the ones that succeeded — so the
	// response said eight apps over five apps' worth of money, with nothing a
	// reader could use to tell.
	AppCount int `json:"app_count"`
	// AppsUnavailable counts apps whose metrics could not be read. Non-zero means
	// the totals are incomplete, which is a different statement from "low".
	AppsUnavailable    int                 `json:"apps_unavailable"`
	TotalMRRCents      int64               `json:"total_mrr_cents"`
	TotalAtRiskCents   int64               `json:"total_at_risk_cents"`
	TotalSubscriptions int                 `json:"total_subscriptions"`
	TotalAtRiskCount   int                 `json:"total_at_risk_count"`
	TotalChurnedCount  int                 `json:"total_churned_count"`
	AverageRenewalRate float64             `json:"average_renewal_rate"`
	Apps               []AppMetricsSummary `json:"apps"`
}

// AppMetricsSummary represents quick metrics for a single app
type AppMetricsSummary struct {
	// MetricsUnavailable marks an app whose metrics could not be fetched. Without
	// it, a failed fetch is a row of zeros indistinguishable from an app with no
	// revenue — F15 with the sign flipped: inventing the ABSENCE of revenue
	// rather than its presence.
	MetricsUnavailable bool    `json:"metrics_unavailable,omitempty"`
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	MRRCents           int64   `json:"mrr_cents"`
	AtRiskCents        int64   `json:"at_risk_cents"`
	SubscriptionCount  int     `json:"subscription_count"`
	AtRiskCount        int     `json:"at_risk_count"`
	RenewalRate        float64 `json:"renewal_rate"`
}

// GetAggregateMetrics returns combined metrics across all user's apps.
// GET /api/v1/metrics/aggregate
func (h *MetricsHandler) GetAggregateMetrics(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	// The portfolio view is a PRO feature (ADR-037 point 5), and the gate
	// lived ONLY in the Flutter chip — this endpoint had no tier check of any
	// kind, so any authenticated FREE caller got per-app MRR, at-risk cents,
	// and subscription and at-risk counts for every app under the partner
	// account. Hiding a chip is not a gate (F101).
	//
	// Fails CLOSED with no org: OrgContextMW is applied conditionally in the
	// router, and no org means entitlement cannot be established, which is not
	// the same as being entitled.
	//
	// Note: entitlement reads the ORG's plan tier, which is not coupled to
	// billing status — a PRO org whose subscription later HALTs still passes
	// here. That coupling is a separate product decision (see F105).
	org := middleware.OrgFromContext(r.Context())
	if org == nil || org.PlanTier != valueobject.PlanTierPro {
		apierror.WriteStatus(w, http.StatusPaymentRequired,
			"the portfolio view across all apps requires the PRO plan")
		return
	}

	// Get partner account
	partnerAccount, lookupErr := resolvePartnerAccount(r, h.partnerRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	// The third handler in this file, and until now the one that answered zeros
	// here. Its two siblings refuse, for the reason spelled out at
	// GetMetricsByPeriod: with no aggregator configured, zeros say "you have no
	// revenue" where the truth is "we cannot tell you". main.go's else branch
	// really does pass nil.
	if h.aggregator == nil {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "metrics are temporarily unavailable")
		return
	}

	// Get all user's apps
	apps, err := h.appRepo.FindByPartnerAccountID(r.Context(), partnerAccount.ID)
	if err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch apps")
		return
	}

	// This is the developer's "all apps" number — the one they would quote to an
	// investor or check against their bank. A seeded demo app's revenue in it is
	// the same defect as the fabrication this handler used to produce, arriving
	// by a different route. AppCount is derived from this filtered slice, so the
	// count and the list agree.
	apps = entity.ExcludeDemoApps(apps)

	if len(apps) == 0 {
		// Return empty aggregate
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(AggregateMetricsResponse{
			AppCount: 0,
			Apps:     []AppMetricsSummary{},
		})
		return
	}

	// Parse date range (default to this month)
	now := time.Now().UTC()
	dateRange, err := h.parseDateRange(r, now)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, err.Error())
		return
	}

	// Aggregate metrics from all apps
	var totalMRR, totalAtRisk int64
	var totalSubs, totalAtRiskCount, totalChurned int
	var renewalRateSum float64
	var appsWithMetrics int
	var appsUnavailable int
	appSummaries := make([]AppMetricsSummary, 0, len(apps))

	for _, app := range apps {
		appID := extractNumericAppID(app.PartnerAppID)
		summary := AppMetricsSummary{
			ID:   appID,
			Name: app.Name,
		}

		{
			metrics, err := h.aggregator.GetPeriodMetrics(r.Context(), app.ID, dateRange)
			if err != nil {
				// Do NOT fold a fetch failure into the total as zero. An app silently
				// dropping out of the developer's "all apps" number understates their
				// revenue with nothing in the response to say so.
				logging.FromContext(r.Context()).Error("failed to load metrics for an app in the aggregate",
					zap.String("app_id", app.ID.String()), zap.Error(err))
				summary.MetricsUnavailable = true
				appsUnavailable++
				appSummaries = append(appSummaries, summary)
				continue
			}
			if metrics != nil && metrics.Current != nil {
				summary.MRRCents = metrics.Current.ActiveMRRCents
				summary.AtRiskCents = metrics.Current.RevenueAtRiskCents
				summary.SubscriptionCount = metrics.Current.SafeCount + metrics.Current.OneCycleMissedCount +
					metrics.Current.TwoCyclesMissedCount + metrics.Current.ChurnedCount
				summary.AtRiskCount = metrics.Current.OneCycleMissedCount + metrics.Current.TwoCyclesMissedCount
				summary.RenewalRate = metrics.Current.RenewalSuccessRate

				totalMRR += metrics.Current.ActiveMRRCents
				totalAtRisk += metrics.Current.RevenueAtRiskCents
				totalSubs += summary.SubscriptionCount
				totalAtRiskCount += summary.AtRiskCount
				totalChurned += metrics.Current.ChurnedCount
				renewalRateSum += metrics.Current.RenewalSuccessRate
				appsWithMetrics++
			}
		}

		// There was a branch here that overwrote the summary whenever
		// SubscriptionCount was 0, with 50000 + hash(app.Name)%100000 cents of MRR,
		// 20 + hash%50 subscriptions and a renewal rate of 0.85 + (hash%15)/100.
		// Its trigger fired even when the aggregator had SUCCEEDED and legitimately
		// returned zero, so an app with genuinely no subscriptions was given
		// invented ones — stable per app name, which made them look like data (F15).
		// An app with no subscriptions contributes nothing; the zero value already
		// says that.

		appSummaries = append(appSummaries, summary)
	}

	// Calculate average renewal rate
	avgRenewalRate := 0.0
	if appsWithMetrics > 0 {
		avgRenewalRate = renewalRateSum / float64(appsWithMetrics)
	}

	response := AggregateMetricsResponse{
		AppCount:           len(apps) - appsUnavailable,
		AppsUnavailable:    appsUnavailable,
		TotalMRRCents:      totalMRR,
		TotalAtRiskCents:   totalAtRisk,
		TotalSubscriptions: totalSubs,
		TotalAtRiskCount:   totalAtRiskCount,
		TotalChurnedCount:  totalChurned,
		AverageRenewalRate: avgRenewalRate,
		Apps:               appSummaries,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
