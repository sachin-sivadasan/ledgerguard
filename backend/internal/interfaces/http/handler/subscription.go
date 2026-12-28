package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

type SubscriptionHandler struct {
	subscriptionRepo repository.SubscriptionRepository
	partnerRepo      repository.PartnerAccountRepository
	appRepo          repository.AppRepository
	shopRepo         repository.ShopRepository
	detailService    *service.SubscriptionDetailService
}

func NewSubscriptionHandler(
	subscriptionRepo repository.SubscriptionRepository,
	partnerRepo repository.PartnerAccountRepository,
	appRepo repository.AppRepository,
) *SubscriptionHandler {
	return &SubscriptionHandler{
		subscriptionRepo: subscriptionRepo,
		partnerRepo:      partnerRepo,
		appRepo:          appRepo,
	}
}

// SetShopRepo sets the shop repository for logo enrichment (optional dependency)
func (h *SubscriptionHandler) SetShopRepo(shopRepo repository.ShopRepository) {
	h.shopRepo = shopRepo
}

// SetDetailService sets the subscription detail service (optional dependency)
func (h *SubscriptionHandler) SetDetailService(detailService *service.SubscriptionDetailService) {
	h.detailService = detailService
}

// List returns subscriptions for an app with optional filtering
// GET /api/v1/apps/{appID}/subscriptions
// Query params: status (comma-sep), priceMin, priceMax, billingInterval, search, sortBy, sortOrder, page, pageSize
// appID is a UUID (internal app ID)
func (h *SubscriptionHandler) List(w http.ResponseWriter, r *http.Request) {
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	// Parse filter parameters
	filters := repository.SubscriptionFilters{
		Page:     1,
		PageSize: 25,
	}

	// Status filter (comma-separated risk states)
	statusStr := r.URL.Query().Get("status")
	if statusStr != "" {
		statuses := strings.Split(statusStr, ",")
		for _, s := range statuses {
			riskState, valid := parseRiskState(strings.TrimSpace(s))
			if valid {
				filters.RiskStates = append(filters.RiskStates, riskState)
			}
		}
	}

	// Legacy support: single risk_state param
	riskStateStr := r.URL.Query().Get("risk_state")
	if riskStateStr != "" && len(filters.RiskStates) == 0 {
		riskState, valid := parseRiskState(riskStateStr)
		if valid {
			filters.RiskStates = append(filters.RiskStates, riskState)
		}
	}

	// Subscription status filter (comma-separated: ACTIVE, CANCELLED, FROZEN, PENDING, UNINSTALLED)
	if subStatusStr := r.URL.Query().Get("subscription_status"); subStatusStr != "" {
		for _, s := range strings.Split(subStatusStr, ",") {
			if s = strings.ToUpper(strings.TrimSpace(s)); s != "" {
				filters.Statuses = append(filters.Statuses, s)
			}
		}
	}

	// Plan filter (exact match)
	filters.PlanName = strings.TrimSpace(r.URL.Query().Get("plan"))

	// Price range filter
	if priceMinStr := r.URL.Query().Get("priceMin"); priceMinStr != "" {
		if parsed, err := strconv.ParseInt(priceMinStr, 10, 64); err == nil && parsed >= 0 {
			filters.PriceMinCents = &parsed
		}
	}
	if priceMaxStr := r.URL.Query().Get("priceMax"); priceMaxStr != "" {
		if parsed, err := strconv.ParseInt(priceMaxStr, 10, 64); err == nil && parsed >= 0 {
			filters.PriceMaxCents = &parsed
		}
	}

	// Billing interval filter
	if intervalStr := r.URL.Query().Get("billingInterval"); intervalStr != "" {
		interval := valueobject.BillingInterval(intervalStr)
		if interval.IsValid() {
			filters.BillingInterval = &interval
		}
	}

	// Search filter
	filters.SearchTerm = r.URL.Query().Get("search")

	// Sort parameters
	filters.SortBy = r.URL.Query().Get("sortBy")
	filters.SortOrder = r.URL.Query().Get("sortOrder")

	// Pagination
	if pageStr := r.URL.Query().Get("page"); pageStr != "" {
		if parsed, err := strconv.Atoi(pageStr); err == nil && parsed > 0 {
			filters.Page = parsed
		}
	}
	if pageSizeStr := r.URL.Query().Get("pageSize"); pageSizeStr != "" {
		if parsed, err := strconv.Atoi(pageSizeStr); err == nil && parsed > 0 && parsed <= 100 {
			filters.PageSize = parsed
		}
	}

	// Legacy support: limit/offset
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 && parsed <= 100 {
			filters.PageSize = parsed
		}
	}
	if offsetStr := r.URL.Query().Get("offset"); offsetStr != "" {
		if parsed, err := strconv.Atoi(offsetStr); err == nil && parsed >= 0 {
			filters.Page = (parsed / filters.PageSize) + 1
		}
	}

	// Fetch subscriptions with filters
	result, err2 := h.subscriptionRepo.FindWithFilters(r.Context(), app.ID, filters)
	if err2 != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch subscriptions")
		return
	}

	// Batch-fetch shop logos if shop repo is available
	var shopMap map[string]*entity.Shop
	if h.shopRepo != nil && len(result.Subscriptions) > 0 {
		domains := make([]string, 0, len(result.Subscriptions))
		seen := make(map[string]bool)
		for _, sub := range result.Subscriptions {
			if sub.MyshopifyDomain != "" && !seen[sub.MyshopifyDomain] {
				domains = append(domains, sub.MyshopifyDomain)
				seen[sub.MyshopifyDomain] = true
			}
		}
		shopMap, _ = h.shopRepo.FindByDomains(r.Context(), domains)
	}

	// Build response
	subResponses := make([]map[string]interface{}, len(result.Subscriptions))
	for i, sub := range result.Subscriptions {
		resp := subscriptionToJSON(sub)
		if shopMap != nil {
			if shop, ok := shopMap[sub.MyshopifyDomain]; ok {
				if shop.ShopName != "" {
					resp["shop_name"] = shop.ShopName
				}
				if shop.LogoURL != "" {
					resp["shop_logo_url"] = shop.LogoURL
				}
				if shop.SquareLogoURL != "" {
					resp["shop_square_logo_url"] = shop.SquareLogoURL
				}
			}
		}
		subResponses[i] = resp
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"subscriptions": subResponses,
		"total":         result.Total,
		"page":          result.Page,
		"pageSize":      result.PageSize,
		"totalPages":    result.TotalPages,
	})
}

// Summary returns aggregate subscription statistics
// GET /api/v1/apps/{appID}/subscriptions/summary
func (h *SubscriptionHandler) Summary(w http.ResponseWriter, r *http.Request) {
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	summary, err2 := h.subscriptionRepo.GetSummary(r.Context(), app.ID)
	if err2 != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch summary")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"activeCount":   summary.ActiveCount,
		"atRiskCount":   summary.AtRiskCount,
		"churnedCount":  summary.ChurnedCount,
		"avgPriceCents": summary.AvgPriceCents,
		"totalCount":    summary.TotalCount,
	})
}

// PriceStats returns price statistics and distinct prices for filtering
// GET /api/v1/apps/{appID}/subscriptions/price-stats
func (h *SubscriptionHandler) PriceStats(w http.ResponseWriter, r *http.Request) {
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	stats, err2 := h.subscriptionRepo.GetPriceStats(r.Context(), app.ID)
	if err2 != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to fetch price stats")
		return
	}

	// Build prices array for response
	prices := make([]map[string]interface{}, len(stats.Prices))
	for i, p := range stats.Prices {
		prices[i] = map[string]interface{}{
			"priceCents": p.PriceCents,
			"count":      p.Count,
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"minCents": stats.MinCents,
		"maxCents": stats.MaxCents,
		"avgCents": stats.AvgCents,
		"prices":   prices,
	})
}

// GetByID returns a single subscription by ID
// GET /api/v1/apps/{appID}/subscriptions/{subscriptionID}
// appID is a UUID (internal app ID)
func (h *SubscriptionHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	// Parse subscriptionID from URL
	subIDStr := chi.URLParam(r, "subscriptionID")
	subID, err := uuid.Parse(subIDStr)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "invalid subscription ID")
		return
	}

	// Fetch subscription
	subscription, err := h.subscriptionRepo.FindByID(r.Context(), subID)
	if err != nil {
		apierror.WriteStatus(w, http.StatusNotFound, "subscription not found")
		return
	}

	// Verify subscription belongs to the app
	if subscription.AppID != app.ID {
		apierror.WriteStatus(w, http.StatusForbidden, "subscription does not belong to this app")
		return
	}

	resp := subscriptionToJSON(subscription)
	if h.shopRepo != nil && subscription.MyshopifyDomain != "" {
		shop, err := h.shopRepo.FindByDomain(r.Context(), subscription.MyshopifyDomain)
		if err == nil && shop != nil {
			if shop.ShopName != "" {
				resp["shop_name"] = shop.ShopName
			}
			if shop.LogoURL != "" {
				resp["shop_logo_url"] = shop.LogoURL
			}
			if shop.SquareLogoURL != "" {
				resp["shop_square_logo_url"] = shop.SquareLogoURL
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"subscription": resp,
	})
}

// parseRiskState converts string to RiskState
func parseRiskState(s string) (valueobject.RiskState, bool) {
	switch s {
	case "SAFE":
		return valueobject.RiskStateSafe, true
	case "ONE_CYCLE_MISSED":
		return valueobject.RiskStateOneCycleMissed, true
	case "TWO_CYCLES_MISSED":
		return valueobject.RiskStateTwoCyclesMissed, true
	case "CHURNED":
		return valueobject.RiskStateChurned, true
	default:
		return "", false
	}
}

// subscriptionToJSON converts a subscription to JSON response format
func subscriptionToJSON(sub *entity.Subscription) map[string]interface{} {
	resp := map[string]interface{}{
		"id":               sub.ID.String(),
		"shopify_gid":      sub.ShopifyGID,
		"myshopify_domain": sub.MyshopifyDomain,
		"shop_name":        sub.ShopName,
		"plan_name":        sub.PlanName,
		"base_price_cents": sub.BasePriceCents,
		"billing_interval": string(sub.BillingInterval),
		"risk_state":       string(sub.RiskState),
		"status":           sub.Status,
		"created_at":       sub.CreatedAt,
	}

	if sub.ExpectedNextChargeDate != nil {
		resp["expected_next_charge"] = sub.ExpectedNextChargeDate
	}

	if sub.LastRecurringChargeDate != nil {
		resp["last_charge_date"] = sub.LastRecurringChargeDate
	}

	return resp
}

// GetDetail returns detailed subscription information.
// Not currently mounted in router.go — no live route reaches this handler.
func (h *SubscriptionHandler) GetDetail(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	// Parse subscription ID
	idStr := chi.URLParam(r, "id")
	subscriptionID, err := uuid.Parse(idStr)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "invalid subscription ID")
		return
	}

	if h.detailService == nil {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "detail service not configured")
		return
	}

	// Get subscription detail
	detail, err := h.detailService.GetSubscriptionDetail(r.Context(), subscriptionID)
	if err != nil {
		apierror.WriteStatus(w, http.StatusNotFound, "subscription not found")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(detail)
}

// GetPaymentHistory returns payment history for a subscription
// GET /api/v1/apps/{appID}/subscriptions/{subscriptionID}/history
// Query params: limit (optional, default 50)
func (h *SubscriptionHandler) GetPaymentHistory(w http.ResponseWriter, r *http.Request) {
	// Authorize before touching the data, exactly as GetByID does.
	//
	// These handlers were written and never routed (F144), so this was missing
	// and nothing noticed: they parsed a subscription UUID straight off the URL
	// and handed it to the detail service, which scopes by the AppID it reads
	// off the subscription itself — self-consistent, and no authorization at
	// all. Any authenticated developer holding any subscription UUID could have
	// read another account's payment history. Unwired code does not get the
	// authorization review that wired code gets (F145).
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	subIDStr := chi.URLParam(r, "subscriptionID")
	subscriptionID, err := uuid.Parse(subIDStr)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "invalid subscription ID")
		return
	}

	subscription, err := h.subscriptionRepo.FindByID(r.Context(), subscriptionID)
	if err != nil || subscription == nil {
		apierror.WriteStatus(w, http.StatusNotFound, "subscription not found")
		return
	}
	// 404, not 403: saying "it exists but is not yours" confirms another
	// tenant's subscription exists.
	if subscription.AppID != app.ID {
		apierror.WriteStatus(w, http.StatusNotFound, "subscription not found")
		return
	}

	if h.detailService == nil {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "detail service not configured")
		return
	}

	// Parse limit
	limit := 50
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsedLimit, err := strconv.Atoi(limitStr); err == nil && parsedLimit > 0 {
			limit = parsedLimit
		}
	}

	// Get payment history
	history, err := h.detailService.GetPaymentHistory(r.Context(), subscriptionID, limit)
	if err != nil {
		apierror.WriteStatus(w, http.StatusNotFound, "subscription not found")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"subscription_id": subscriptionID,
		"payments":        history,
		"count":           len(history),
	})
}

// GetRiskTimeline returns risk state change history for a subscription
// GET /api/v1/apps/{appID}/subscriptions/{subscriptionID}/risk-timeline
func (h *SubscriptionHandler) GetRiskTimeline(w http.ResponseWriter, r *http.Request) {
	// Authorize before touching the data, exactly as GetByID does.
	//
	// These handlers were written and never routed (F144), so this was missing
	// and nothing noticed: they parsed a subscription UUID straight off the URL
	// and handed it to the detail service, which scopes by the AppID it reads
	// off the subscription itself — self-consistent, and no authorization at
	// all. Any authenticated developer holding any subscription UUID could have
	// read another account's payment history. Unwired code does not get the
	// authorization review that wired code gets (F145).
	app, lookupErr := resolveAppFromRequest(r, h.partnerRepo, h.appRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	subIDStr := chi.URLParam(r, "subscriptionID")
	subscriptionID, err := uuid.Parse(subIDStr)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "invalid subscription ID")
		return
	}

	subscription, err := h.subscriptionRepo.FindByID(r.Context(), subscriptionID)
	if err != nil || subscription == nil {
		apierror.WriteStatus(w, http.StatusNotFound, "subscription not found")
		return
	}
	// 404, not 403: saying "it exists but is not yours" confirms another
	// tenant's subscription exists.
	if subscription.AppID != app.ID {
		apierror.WriteStatus(w, http.StatusNotFound, "subscription not found")
		return
	}

	if h.detailService == nil {
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "detail service not configured")
		return
	}

	// Get risk timeline
	timeline, err := h.detailService.GetRiskTimeline(r.Context(), subscriptionID)
	if err != nil {
		apierror.WriteStatus(w, http.StatusNotFound, "subscription not found")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"subscription_id": subscriptionID,
		"events":          timeline,
		"count":           len(timeline),
	})
}
