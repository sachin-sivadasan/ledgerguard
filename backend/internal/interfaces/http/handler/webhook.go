package handler

import (
	"context"
	"github.com/google/uuid"

	"encoding/json"
	"fmt"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
	"github.com/sachin-sivadasan/ledgerguard/pkg/redact"
)

// DeliveryRecorder stores a record of one inbound webhook delivery, success
// or failure. Satisfied by repository.WebhookDeliveryRepository's Record.
//
// Declared here (rather than taking the repository interface directly) so
// this package depends on the one method it calls, same reasoning as
// DeliveryClaimer in billing.go.
type DeliveryRecorder interface {
	Record(ctx context.Context, delivery *entity.WebhookDelivery) error
}

// WebhookHandler handles incoming Shopify webhooks
type WebhookHandler struct {
	webhookService   *service.WebhookService
	deliveryRecorder DeliveryRecorder
}

func NewWebhookHandler(webhookService *service.WebhookService) *WebhookHandler {
	return &WebhookHandler{
		webhookService: webhookService,
	}
}

// SetDeliveryRecorder wires delivery logging for the Webhooks page. Optional
// and nil-checked — every existing construction site keeps compiling and
// behaving as before without calling this.
func (h *WebhookHandler) SetDeliveryRecorder(r DeliveryRecorder) {
	h.deliveryRecorder = r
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
	procErr := h.webhookService.ProcessEvent(r.Context(), event)
	h.recordDelivery(r, topic, shopID, body, http.StatusOK, procErr)
	if procErr != nil {
		logging.FromContext(r.Context()).Error("failed to process event", zap.String("topic", topic), zap.Error(procErr))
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
	const topic = "app/installed"
	body, err := io.ReadAll(r.Body)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	shopID := r.Header.Get("X-Shopify-Shop-Domain")
	event := service.WebhookEvent{
		Topic:         topic,
		ShopID:        shopID,
		WebhookID:     r.Header.Get("X-Shopify-Webhook-Id"),
		VerifiedAppID: verifiedAppID(r),
		Payload:       body,
		Timestamp:     time.Now().UTC(),
	}

	procErr := h.webhookService.ProcessAppInstalled(r.Context(), event)
	h.recordDelivery(r, topic, shopID, body, http.StatusOK, procErr)
	if procErr != nil {
		logging.FromContext(r.Context()).Error("app installed processing failed", zap.Error(procErr))
	}

	w.WriteHeader(http.StatusOK)
}

// HandleSubscriptionUpdate handles subscription update webhooks
// POST /webhooks/shopify/t/{token}/subscriptions
func (h *WebhookHandler) HandleSubscriptionUpdate(w http.ResponseWriter, r *http.Request) {
	const topic = "app_subscriptions/update"
	body, err := io.ReadAll(r.Body)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	shopID := r.Header.Get("X-Shopify-Shop-Domain")
	event := service.WebhookEvent{
		Topic:         topic,
		ShopID:        shopID,
		WebhookID:     r.Header.Get("X-Shopify-Webhook-Id"),
		VerifiedAppID: verifiedAppID(r),
		Payload:       body,
		Timestamp:     time.Now().UTC(),
	}

	procErr := h.webhookService.ProcessSubscriptionUpdate(r.Context(), event)
	h.recordDelivery(r, topic, shopID, body, http.StatusOK, procErr)
	if procErr != nil {
		logging.FromContext(r.Context()).Error("subscription update processing failed", zap.Error(procErr))
	}

	w.WriteHeader(http.StatusOK)
}

// HandleAppUninstalled handles app uninstallation webhooks
// POST /webhooks/shopify/t/{token}/uninstalled
func (h *WebhookHandler) HandleAppUninstalled(w http.ResponseWriter, r *http.Request) {
	const topic = "app/uninstalled"
	body, err := io.ReadAll(r.Body)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	shopID := r.Header.Get("X-Shopify-Shop-Domain")
	event := service.WebhookEvent{
		Topic:         topic,
		ShopID:        shopID,
		WebhookID:     r.Header.Get("X-Shopify-Webhook-Id"),
		VerifiedAppID: verifiedAppID(r),
		Payload:       body,
		Timestamp:     time.Now().UTC(),
	}

	procErr := h.webhookService.ProcessAppUninstalled(r.Context(), event)
	h.recordDelivery(r, topic, shopID, body, http.StatusOK, procErr)
	if procErr != nil {
		logging.FromContext(r.Context()).Error("app uninstalled processing failed", zap.Error(procErr))
	}

	w.WriteHeader(http.StatusOK)
}

// HandleBillingFailure handles billing failure webhooks
// POST /webhooks/shopify/t/{token}/billing-failure
func (h *WebhookHandler) HandleBillingFailure(w http.ResponseWriter, r *http.Request) {
	const topic = "subscription_billing_attempts/failure"
	body, err := io.ReadAll(r.Body)
	if err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	shopID := r.Header.Get("X-Shopify-Shop-Domain")
	event := service.WebhookEvent{
		Topic:         topic,
		ShopID:        shopID,
		WebhookID:     r.Header.Get("X-Shopify-Webhook-Id"),
		VerifiedAppID: verifiedAppID(r),
		Payload:       body,
		Timestamp:     time.Now().UTC(),
	}

	procErr := h.webhookService.ProcessBillingFailure(r.Context(), event)
	h.recordDelivery(r, topic, shopID, body, http.StatusOK, procErr)
	if procErr != nil {
		logging.FromContext(r.Context()).Error("billing failure processing failed", zap.Error(procErr))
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

// recordDelivery stores a WebhookDelivery for the Webhooks page. It NEVER
// changes the handler's response: a delivery-log write is attempted, and on
// failure it is logged and the caller proceeds exactly as if this method had
// not been called at all. Shopify retries on any non-2xx, so letting a
// logging failure turn into a 5xx here would trade a missing log row for a
// retry storm — a strictly worse outcome.
//
// httpStatus is the status the handler is ABOUT to write (every caller in
// this file always writes 200, by existing design: "return 200 to prevent
// Shopify from retrying" on a processing failure), passed explicitly rather
// than inferred so this stays correct if a handler's status ever changes.
func (h *WebhookHandler) recordDelivery(r *http.Request, topic, shopID string, body []byte, httpStatus int, procErr error) {
	if h.deliveryRecorder == nil {
		return
	}

	status := entity.WebhookDeliveryStatusSuccess
	var errMsg *string
	if procErr != nil {
		status = entity.WebhookDeliveryStatusFailed
		// redact.Error is the same helper the sync-failure path uses before
		// storing an error where a user or admin can read it back — reused
		// here rather than writing a second redactor (CLAUDE.md pitfall #4).
		redacted := redact.Error(procErr.Error())
		errMsg = &redacted
	}

	var storeDomain *string
	if shopID != "" {
		storeDomain = &shopID
	}

	delivery := entity.NewWebhookDelivery(verifiedAppID(r), "shopify", topic, status, httpStatus, storeDomain, errMsg, summarizeWebhookPayload(topic, body))

	if err := h.deliveryRecorder.Record(r.Context(), delivery); err != nil {
		logging.FromContext(r.Context()).Warn("failed to record webhook delivery; the webhook response is unaffected",
			zap.String("topic", topic), zap.Error(err))
	}
}

// summarizeWebhookPayload derives a short, secret-free summary of a delivery.
// It deliberately never includes the raw body or any header: webhook bodies
// carry shop domains and, for some providers, tokens in the body itself, and
// this value is read back by an operator and (in part 2) by a tenant.
func summarizeWebhookPayload(topic string, body []byte) string {
	return fmt.Sprintf("topic=%s bytes=%d", topic, len(body))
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
