package handler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// UsageStatusHandler handles usage status endpoints
type UsageStatusHandler struct {
	service *service.UsageStatusService
}

// NewUsageStatusHandler creates a new UsageStatusHandler
func NewUsageStatusHandler(svc *service.UsageStatusService) *UsageStatusHandler {
	return &UsageStatusHandler{service: svc}
}

// GetByGID retrieves a usage status by Shopify GID
// GET /api/v1/usages/{shopify_gid}
func (h *UsageStatusHandler) GetByGID(w http.ResponseWriter, r *http.Request) {
	apiKey := middleware.APIKeyFromContext(r.Context())
	if apiKey == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "API key required")
		return
	}

	shopifyGID := chi.URLParam(r, "shopify_gid")
	if shopifyGID == "" {
		apierror.WriteStatus(w, http.StatusBadRequest, "shopify_gid is required")
		return
	}
	status, err := h.service.GetByShopifyGID(r.Context(), apiKey.UserID, shopifyGID)
	if err != nil {
		switch err {
		case service.ErrUsageNotFound:
			apierror.WriteStatus(w, http.StatusNotFound, "usage record not found")
		case service.ErrAppAccessDenied:
			apierror.WriteStatus(w, http.StatusForbidden, "access denied")
		default:
			apierror.WriteStatus(w, http.StatusInternalServerError, "failed to get usage status")
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(status)
}

// GetBySubscription retrieves all usages for a subscription.
// GET /api/v1/usages?subscription_id={id}
func (h *UsageStatusHandler) GetBySubscription(w http.ResponseWriter, r *http.Request) {
	apiKey := middleware.APIKeyFromContext(r.Context())
	if apiKey == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "API key required")
		return
	}

	subscriptionID := r.URL.Query().Get("subscription_id")
	if subscriptionID == "" {
		apierror.WriteStatus(w, http.StatusBadRequest, "subscription_id query parameter is required")
		return
	}

	results, err := h.service.GetBySubscriptionGID(r.Context(), apiKey.UserID, subscriptionID)
	if err != nil {
		switch err {
		case service.ErrUsageNotFound:
			apierror.WriteStatus(w, http.StatusNotFound, "subscription not found")
		case service.ErrAppAccessDenied:
			apierror.WriteStatus(w, http.StatusForbidden, "access denied")
		default:
			apierror.WriteStatus(w, http.StatusInternalServerError, "failed to get usage statuses")
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"results": results,
	})
}

// UsageBatchRequest is the request body for batch lookups
type UsageBatchRequest struct {
	IDs []string `json:"ids"`
}

// GetBatch retrieves multiple usage statuses
// POST /api/v1/usages/batch
func (h *UsageStatusHandler) GetBatch(w http.ResponseWriter, r *http.Request) {
	apiKey := middleware.APIKeyFromContext(r.Context())
	if apiKey == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "API key required")
		return
	}

	var req UsageBatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if len(req.IDs) == 0 {
		apierror.WriteStatus(w, http.StatusBadRequest, "ids array is required")
		return
	}

	if len(req.IDs) > 100 {
		apierror.WriteStatus(w, http.StatusBadRequest, "maximum 100 IDs per batch request")
		return
	}

	resp, err := h.service.GetByShopifyGIDs(r.Context(), apiKey.UserID, req.IDs)
	if err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to get usage statuses")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}
