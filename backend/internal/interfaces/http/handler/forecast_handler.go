package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

type ForecastHandler struct {
	snapshotRepo repository.DailyMetricsSnapshotRepository
	appRepo      repository.AppRepository
	partnerRepo  repository.PartnerAccountRepository
	engine       *service.ForecastingEngine
}

func NewForecastHandler(
	snapshotRepo repository.DailyMetricsSnapshotRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *ForecastHandler {
	return &ForecastHandler{
		snapshotRepo: snapshotRepo,
		appRepo:      appRepo,
		partnerRepo:  partnerRepo,
		engine:       service.NewForecastingEngine(),
	}
}

// GetForecast returns a revenue forecast for the specified app.
// GET /api/v1/apps/{appID}/forecast?months=12&model=linear|exponential&alpha=0.3
func (h *ForecastHandler) GetForecast(w http.ResponseWriter, r *http.Request) {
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

	// Parse query params
	months := 12
	if m := r.URL.Query().Get("months"); m != "" {
		if parsed, err := strconv.Atoi(m); err == nil && parsed >= 1 && parsed <= 36 {
			months = parsed
		}
	}

	model := r.URL.Query().Get("model")
	if model == "" {
		model = service.ForecastModelLinear
	}
	if model != service.ForecastModelLinear && model != service.ForecastModelExponential {
		apierror.WriteStatus(w, http.StatusBadRequest, "model must be 'linear' or 'exponential'")
		return
	}

	alpha := 0.3
	if a := r.URL.Query().Get("alpha"); a != "" {
		if parsed, err := strconv.ParseFloat(a, 64); err == nil {
			alpha = parsed
		}
	}

	// Fetch last 12 months of snapshots
	now := time.Now()
	from := now.AddDate(-1, 0, 0)
	snapshots, err := h.snapshotRepo.FindByAppIDRange(r.Context(), app.ID, from, now)
	if err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch snapshot data")
		return
	}

	writeInsufficientData := func() {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error":       "insufficient data for forecasting",
			"data_points": len(snapshots),
			"required":    service.MinDataPointsForForecast,
		})
	}

	var result interface{}
	switch model {
	case service.ForecastModelLinear:
		forecast, err := h.engine.LinearRegressionForecast(snapshots, months, app.ID)
		if err == service.ErrInsufficientData {
			writeInsufficientData()
			return
		}
		if err != nil {
			apierror.WriteStatus(w, http.StatusInternalServerError, "forecasting error")
			return
		}
		result = forecast
	case service.ForecastModelExponential:
		forecast, err := h.engine.ExponentialSmoothingForecast(snapshots, months, alpha, app.ID)
		if err == service.ErrInsufficientData {
			writeInsufficientData()
			return
		}
		if err != nil {
			apierror.WriteStatus(w, http.StatusInternalServerError, "forecasting error")
			return
		}
		result = forecast
	}

	fr := result.(*entity.ForecastResult) // safe: switch exhausts cases above
	// Build JSON response
	type forecastPointJSON struct {
		Date             string `json:"date"`
		ExpectedCents    int64  `json:"expected_cents"`
		OptimisticCents  int64  `json:"optimistic_cents"`
		PessimisticCents int64  `json:"pessimistic_cents"`
	}
	points := make([]forecastPointJSON, len(fr.Points))
	for i, p := range fr.Points {
		points[i] = forecastPointJSON{
			Date:             p.Date.Format("2006-01-02"),
			ExpectedCents:    p.ExpectedCents,
			OptimisticCents:  p.OptimisticCents,
			PessimisticCents: p.PessimisticCents,
		}
	}

	resp := map[string]interface{}{
		// The NATIVE currency of these figures, always -- the forecast
		// endpoint is deliberately excluded from ?display_currency=
		// conversion (ADR-067 section 7: fed converted figures it
		// extrapolates FX drift as revenue growth). Without this field the
		// Flutter card formatted the forecast with the DASHBOARD's currency,
		// so with INR selected a native-USD forecast rendered as rupees.
		//
		// "" when the snapshots do not say; never defaulted to USD.
		"currency":         latestSnapshotCurrency(snapshots),
		"model":            fr.Model,
		"generated_at":     fr.GeneratedAt.Format(time.RFC3339),
		"data_points_used": fr.DataPointsUsed,
		"forecast":         points,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// latestSnapshotCurrency returns the currency recorded on the most recent
// snapshot in the set, or "" when none of them says.
//
// Snapshots are not guaranteed ordered by the repository contract, so this
// picks by date rather than by position. The LATEST wins for the same reason
// every other point-in-time figure comes from the latest snapshot: it is the
// unit the series ends in, and a forecast extrapolates the end of the series.
func latestSnapshotCurrency(snapshots []*entity.DailyMetricsSnapshot) string {
	var latest *entity.DailyMetricsSnapshot
	for _, s := range snapshots {
		if s == nil || s.Currency == "" {
			continue
		}
		if latest == nil || s.Date.After(latest.Date) {
			latest = s
		}
	}
	if latest == nil {
		return ""
	}
	return latest.Currency
}
