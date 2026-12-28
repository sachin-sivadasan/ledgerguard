package handler

import (
	"github.com/google/uuid"

	"encoding/json"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// WebhookHandler handles incoming Shopify webhooks
type WebhookHandler struct {
	webhookService *service.WebhookService
}

func NewWebhookHandler(webhookService *service.WebhookService) *WebhookHandler {
	return &WebhookHandler{
		webhookService: webhookService,
	}
}

// HandleWebhook processes incoming Shopify webhook events
// POST /webhooks/shopify/t/{token}
func (h *WebhookHandler) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	// Read the body for HMAC validation
	body, err := io.ReadAll(r.Body)
	if err != nil {
		logging.FromContext(r.Context()).Error("failed to read webhook body", zap.Error(err))
		apierror.WriteStatus(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	// Get required headers
	topic := r.Header.Get("X-Shopify-Topic")
	shopID := r.Header.Get("X-Shopify-Shop-Domain")
	hmacSignature := r.Header.Get("X-Shopify-Hmac-Sha256")

	if topic == "" {
		logging.FromContext(r.Context()).Warn("missing X-Shopify-Topic header")
		apierror.WriteStatus(w, http.StatusBadRequest, "missing topic header")
		return
	}

	// Note: In production, validate HMAC using the webhook secret
	// For now, we log but don't reject to support development
	if hmacSignature == "" {
		logging.FromContext(r.Context()).Warn("missing HMAC signature", zap.String("topic", topic))
	}

	// Build webhook event
	event := service.WebhookEvent{
		Topic:         topic,
		ShopID:        shopID,
		WebhookID:     r.Header.Get("X-Shopify-Webhook-Id"),
		VerifiedAppID: verifiedAppID(r),
		Payload:       body,
		Timestamp:     time.Now().UTC(),
	}

	// Process the webhook
	if err := h.webhookService.ProcessEvent(r.Context(), event); err != nil {
		logging.FromContext(r.Context()).Error("failed to process event", zap.String("topic", topic), zap.Error(err))
		// Return 200 to prevent Shopify from retrying
		// Log the error for investigation
		w.WriteHeader(http.StatusOK)
		return
	}

	logging.FromContext(r.Context()).Info("processed event", zap.String("topic", topic), zap.String("shop", shopID))
	w.WriteHeader(http.StatusOK)
}

// HandleAppInstalled handles app installation webhooks
// POST /webhooks/shopify/t/{token}/installed
func (h *WebhookHandler) HandleAppInstalled(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	event := service.WebhookEvent{
		Topic:         "app/installed",
		ShopID:        r.Header.Get("X-Shopify-Shop-Domain"),
		WebhookID:     r.Header.Get("X-Shopify-Webhook-Id"),
		VerifiedAppID: verifiedAppID(r),
		Payload:       body,
		Timestamp:     time.Now().UTC(),
	}

	if err := h.webhookService.ProcessAppInstalled(r.Context(), event); err != nil {
		logging.FromContext(r.Context()).Error("app installed processing failed", zap.Error(err))
	}

	w.WriteHeader(http.StatusOK)
}

// HandleSubscriptionUpdate handles subscription update webhooks
// POST /webhooks/shopify/t/{token}/subscriptions
func (h *WebhookHandler) HandleSubscriptionUpdate(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	event := service.WebhookEvent{
		Topic:         "app_subscriptions/update",
		ShopID:        r.Header.Get("X-Shopify-Shop-Domain"),
		WebhookID:     r.Header.Get("X-Shopify-Webhook-Id"),
		VerifiedAppID: verifiedAppID(r),
		Payload:       body,
		Timestamp:     time.Now().UTC(),
	}

	if err := h.webhookService.ProcessSubscriptionUpdate(r.Context(), event); err != nil {
		logging.FromContext(r.Context()).Error("subscription update processing failed", zap.Error(err))
	}

	w.WriteHeader(http.StatusOK)
}

// HandleAppUninstalled handles app uninstallation webhooks
// POST /webhooks/shopify/t/{token}/uninstalled
func (h *WebhookHandler) HandleAppUninstalled(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	event := service.WebhookEvent{
		Topic:         "app/uninstalled",
		ShopID:        r.Header.Get("X-Shopify-Shop-Domain"),
		WebhookID:     r.Header.Get("X-Shopify-Webhook-Id"),
		VerifiedAppID: verifiedAppID(r),
		Payload:       body,
		Timestamp:     time.Now().UTC(),
	}

	if err := h.webhookService.ProcessAppUninstalled(r.Context(), event); err != nil {
		logging.FromContext(r.Context()).Error("app uninstalled processing failed", zap.Error(err))
	}

	w.WriteHeader(http.StatusOK)
}

// HandleBillingFailure handles billing failure webhooks
// POST /webhooks/shopify/t/{token}/billing-failure
func (h *WebhookHandler) HandleBillingFailure(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	event := service.WebhookEvent{
		Topic:         "subscription_billing_attempts/failure",
		ShopID:        r.Header.Get("X-Shopify-Shop-Domain"),
		WebhookID:     r.Header.Get("X-Shopify-Webhook-Id"),
		VerifiedAppID: verifiedAppID(r),
		Payload:       body,
		Timestamp:     time.Now().UTC(),
	}

	if err := h.webhookService.ProcessBillingFailure(r.Context(), event); err != nil {
		logging.FromContext(r.Context()).Error("billing failure processing failed", zap.Error(err))
	}

	w.WriteHeader(http.StatusOK)
}

// WebhookStats returns stats about processed webhooks.
// Not currently mounted in router.go — no live route reaches this handler.
func (h *WebhookHandler) GetStats(w http.ResponseWriter, r *http.Request) {
	// This would query the subscription_events table
	// For now, return a placeholder
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "webhook stats endpoint",
	})
}

// verifiedAppID is the app the delivery's URL token resolved to, or uuid.Nil.
//
// The middleware put it on the context after looking the token up; it is the
// ONLY source of app identity on a Shopify webhook (F74). Nil means the
// middleware did not run, which on a mounted route is a wiring mistake — the
// handlers treat it as "do nothing", because they soft-delete subscriptions
// and fire churn alerts.
func verifiedAppID(r *http.Request) uuid.UUID {
	if app := middleware.AppFromWebhookContext(r.Context()); app != nil {
		return app.ID
	}
	return uuid.Nil
}
