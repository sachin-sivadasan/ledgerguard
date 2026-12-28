package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

type InsightHandler struct {
	insightRepo repository.DailyInsightRepository
	appRepo     repository.AppRepository
	partnerRepo repository.PartnerAccountRepository

	// See WithGenerator. False means nothing writes daily_insight here.
	generatorConfigured bool
}

// WithGenerator marks that something actually writes daily_insight on this
// deployment. Until AIInsightService is constructed in main.go, nothing does,
// and GetDailyInsight answers 501 rather than serving an empty table behind a
// promise (F103).
func (h *InsightHandler) WithGenerator() *InsightHandler {
	h.generatorConfigured = true
	return h
}

func NewInsightHandler(
	insightRepo repository.DailyInsightRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *InsightHandler {
	return &InsightHandler{
		insightRepo: insightRepo,
		appRepo:     appRepo,
		partnerRepo: partnerRepo,
	}
}

// GetDailyInsight returns the daily AI insight for an app
func (h *InsightHandler) GetDailyInsight(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	// Nothing generates daily insights on this deployment.
	//
	// `daily_insight`'s only writer tree-wide is AIInsightService, whose five
	// call sites are all in its own test file — main.go never constructs it.
	// So this endpoint read an empty table and answered 200 with "No insights
	// available yet. Insights are generated daily after your first sync."
	// They are not generated daily, or ever: that sentence promised a future
	// that nothing brings about (F103).
	//
	// AI insights are a planned feature, so the route stays and 501 says
	// precisely what is true — not implemented here. To make this 200 again,
	// construct AIInsightService in main.go and schedule it; this branch then
	// comes out.
	//
	// Safe for the client: InsightsService.fetchInsights catches every
	// DioException and returns [], so this renders as today's empty state.
	if !h.generatorConfigured {
		apierror.WriteStatus(w, http.StatusNotImplemented,
			"daily insights are not generated on this deployment")
		return
	}

	// Get today's insight (or the latest one)
	insight, err := h.insightRepo.FindLatestByAppID(r.Context(), app.ID)
	if err != nil {
		if errors.Is(err, persistence.ErrDailyInsightNotFound) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(DailyInsightResponse{
				Summary:     "No insight for today yet.",
				GeneratedAt: time.Now().UTC().Format(time.RFC3339),
				KeyPoints:   []string{},
			})
			return
		}
		apierror.WriteStatus(w, http.StatusInternalServerError, "Failed to fetch insight")
		return
	}

	// Parse key points from insight text if formatted with bullets
	keyPoints := extractKeyPoints(insight.InsightText)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(DailyInsightResponse{
		Summary:     insight.InsightText,
		GeneratedAt: insight.CreatedAt.Format(time.RFC3339),
		KeyPoints:   keyPoints,
	})
}

// DailyInsightResponse represents the response for daily insight
type DailyInsightResponse struct {
	Summary     string   `json:"summary"`
	GeneratedAt string   `json:"generated_at"`
	KeyPoints   []string `json:"key_points"`
}

// extractKeyPoints attempts to parse bullet points from insight text
func extractKeyPoints(text string) []string {
	var points []string
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		// Look for bullet point patterns
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "• ") || strings.HasPrefix(line, "* ") {
			point := strings.TrimPrefix(line, "- ")
			point = strings.TrimPrefix(point, "• ")
			point = strings.TrimPrefix(point, "* ")
			if point != "" {
				points = append(points, point)
			}
		}
	}
	return points
}
