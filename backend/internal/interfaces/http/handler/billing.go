package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"
	"go.uber.org/zap"

	appservice "github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// DeliveryClaimer admits each (provider, delivery id) pair exactly once.
// ClaimDelivery returns true for the first caller to claim a given pair and
// false for every later one — see
// PostgresProcessedWebhookRepository.ClaimDelivery.
//
// ReleaseDelivery undoes a claim. A claim is committed BEFORE the delivery
// is processed, so a processing failure would otherwise be permanent: the
// row is there, so the provider's retry — and any manual replay — is deduped
// away, and the work never happens. Releasing restores the pre-claim state
// so that the retry this endpoint then asks for can actually run.
type DeliveryClaimer interface {
	ClaimDelivery(ctx context.Context, provider, deliveryID string) (claimed bool, err error)
	ReleaseDelivery(ctx context.Context, provider, deliveryID string) error
}

// BillingHandler handles billing-related HTTP endpoints.
type BillingHandler struct {
	billingService   *appservice.BillingService
	claimer          DeliveryClaimer
	deliveryRecorder DeliveryRecorder
}

// NewBillingHandler creates a new BillingHandler.
func NewBillingHandler(billingService *appservice.BillingService) *BillingHandler {
	return &BillingHandler{billingService: billingService}
}

// SetDeliveryClaimer wires webhook dedupe. Optional and nil-checked — every
// existing construction site keeps compiling and behaving as before without
// calling this.
func (h *BillingHandler) SetDeliveryClaimer(c DeliveryClaimer) {
	h.claimer = c
}

// SetDeliveryRecorder wires delivery logging for the Webhooks page (part
// 2/3 closing the gap part 1 left open — Razorpay was not instrumented at
// all). Optional and nil-checked, same as WebhookHandler.SetDeliveryRecorder.
func (h *BillingHandler) SetDeliveryRecorder(r DeliveryRecorder) {
	h.deliveryRecorder = r
}

// razorpayDeliveryTopic is this delivery's best-effort topic: the Razorpay
// event type, when the body parses far enough to find one. Called AFTER
// signature verification (I3: an unverified request is not a delivery, so
// nothing parsed from the body is trusted enough to label a row — or be
// written at all — until the signature checks out), falling back to
// unknownWebhookTopic — never a topic-shaped string invented for a body that
// didn't actually contain a parseable one.
func razorpayDeliveryTopic(body []byte) string {
	var payload struct {
		Event string `json:"event"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Event == "" {
		return unknownWebhookTopic
	}
	return payload.Event
}

// recordDelivery stores one Razorpay delivery for the Webhooks page, via the
// same shared recordWebhookDelivery helper webhook.go's Shopify handlers
// use. appID is always uuid.Nil: a Razorpay billing event is about this
// service's own plan tier for a partner account, not about any one Shopify
// app, so there is no app to attribute it to — the NULL app_id column
// already exists for exactly "never attributable", not only "unverified".
func (h *BillingHandler) recordDelivery(r *http.Request, topic string, httpStatus int, procErr error, payloadSummary string) {
	recordWebhookDelivery(r.Context(), h.deliveryRecorder, uuid.Nil, "razorpay", topic, httpStatus, nil, procErr, payloadSummary)
}

// CreateCheckout handles POST /api/v1/billing/checkout
func (h *BillingHandler) CreateCheckout(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req struct {
		Plan string `json:"plan"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "invalid request body")
		return
	}

	plan := valueobject.ParseBillingPlan(req.Plan)
	if !plan.IsValid() {
		apierror.WriteStatus(w, http.StatusBadRequest, "invalid plan: must be STARTER or PRO")
		return
	}

	result, err := h.billingService.CreateCheckout(r.Context(), user.ID, plan)
	if err != nil {
		logging.FromContext(r.Context()).Error("checkout failed", zap.String("user_id", user.ID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, fmt.Sprintf("failed to create checkout: %v", err))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// GetStatus handles GET /api/v1/billing/status
func (h *BillingHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	status, err := h.billingService.GetBillingStatus(r.Context(), user.ID)
	if err != nil {
		logging.FromContext(r.Context()).Error("get billing status failed", zap.String("user_id", user.ID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to get billing status")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(status)
}

// razorpayWebhookMaxBodyBytes bounds the request body this unauthenticated
// route will read at all, before a signature has been checked — same
// precedent as plan_label_handler.go's 64*1024 (mobile_reviews_handler.go
// uses a tighter 8<<10 for a smaller payload shape). Without this, an
// unbounded body is read into memory, and into payload_summary/topic once a
// signature verifies, for every caller who can reach this route (I3).
const razorpayWebhookMaxBodyBytes = 64 * 1024

// HandleWebhook handles POST /webhooks/razorpay
func (h *BillingHandler) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, razorpayWebhookMaxBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		// An unreadable body cannot be signature-verified — there is
		// nothing to check a signature against — so it gets the same
		// answer as every other pre-verification exit below: logged, no
		// DB write. Before this fix this path recorded a row with the
		// literal unknownWebhookTopic/"body read failed" strings, which is
		// not attacker-controlled content, but it is still an
		// unauthenticated write on every failed read of an unbounded body
		// (I3) — removed for the same "unverified is not a delivery" rule
		// as the checks below, not because this specific exit ever leaked
		// attacker content.
		logging.FromContext(r.Context()).Error("webhook failed to read body", zap.Error(err))
		w.WriteHeader(http.StatusOK)
		return
	}

	signature := r.Header.Get("X-Razorpay-Signature")
	deliveryID := r.Header.Get("X-Razorpay-Event-Id")

	// Signature MUST be verified before ANYTHING from this request is
	// recorded, claimed, or processed — not just the claim (the original
	// reasoning below about pre-claiming still holds), but the delivery
	// row's very existence. topic/payloadSummary are parsed from
	// attacker-controlled bytes below; verifying first means an invalid
	// signature can never get its own content written to
	// webhook_deliveries, where it would be visible on the Webhooks page
	// (I3: an unverified request is not a delivery). Still 200 — Razorpay
	// must not retry something we deliberately refused — and still no DB
	// write either way.
	if h.billingService == nil || !h.billingService.VerifySignature(body, signature) {
		logging.FromContext(r.Context()).Error("razorpay webhook signature invalid; refusing to claim or process",
			zap.String("delivery_id", deliveryID))
		w.WriteHeader(http.StatusOK)
		return
	}

	topic := razorpayDeliveryTopic(body)
	payloadSummary := summarizeWebhookPayload(topic, body)

	// Fail closed: an unidentifiable delivery cannot be deduped, and
	// processing it anyway is exactly the replay this guards against.
	// Still 200 — Razorpay must not retry something we deliberately
	// refused. This IS recorded (unlike the two exits above) because the
	// signature already verified by this point: the content is trusted,
	// just not attributable to a delivery id.
	if deliveryID == "" {
		err := fmt.Errorf("missing X-Razorpay-Event-Id header")
		logging.FromContext(r.Context()).Error("razorpay webhook has no X-Razorpay-Event-Id; refusing to process")
		h.recordDelivery(r, topic, http.StatusOK, err, payloadSummary)
		w.WriteHeader(http.StatusOK)
		return
	}

	// Signature already verified above, before the delivery id was even
	// read for use here — see that check's comment for why the ordering
	// matters: without it, any caller who learns (or guesses) a real
	// delivery id could insert that (provider, delivery_id) row
	// themselves, pre-claiming it and suppressing the genuine delivery
	// when it arrives.
	if h.claimer != nil {
		claimed, err := h.claimer.ClaimDelivery(r.Context(), "razorpay", deliveryID)
		if err != nil {
			// A claim ERROR is not a claim refusal: we do not know whether
			// this delivery was processed, so Razorpay must retry it rather
			// than being told 200 and never asked again. The two cases this
			// endpoint deliberately answers with 200 — a duplicate, and a
			// missing delivery id — are both cases where we KNOW what
			// happened; this is not one of them.
			logging.FromContext(r.Context()).Error("failed to claim webhook delivery", zap.String("delivery_id", deliveryID), zap.Error(err))
			h.recordDelivery(r, topic, http.StatusInternalServerError, err, payloadSummary)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !claimed {
			logging.FromContext(r.Context()).Info("duplicate razorpay webhook delivery ignored", zap.String("delivery_id", deliveryID))
			// A deduped duplicate is not a failure — we successfully
			// recognized and ignored a replay, same as the other providers'
			// "processed to completion, nothing to do" paths.
			h.recordDelivery(r, topic, http.StatusOK, nil, payloadSummary)
			w.WriteHeader(http.StatusOK)
			return
		}
	}

	if err := h.billingService.HandleWebhookEvent(r.Context(), body, signature, deliveryID); err != nil {
		// The claim row was committed before processing began, so leaving it
		// in place would dedupe away both Razorpay's retry and any manual
		// replay — a failed subscription.activated would strand a paying user
		// on plan_tier=free forever behind one log line. Release the claim,
		// then ask for the retry.
		logging.FromContext(r.Context()).Error("webhook processing failed; releasing the claim so it can be retried",
			zap.String("delivery_id", deliveryID), zap.Error(err))
		if h.claimer != nil {
			if rerr := h.claimer.ReleaseDelivery(r.Context(), "razorpay", deliveryID); rerr != nil {
				// Both halves failed. The claim stands, so the retry will be
				// deduped and this delivery is lost until someone deletes the
				// row by hand — which is what this line is for.
				logging.FromContext(r.Context()).Error("failed to release the webhook claim after a processing failure; this delivery will be deduped away on retry and needs a manual replay",
					zap.String("delivery_id", deliveryID), zap.Error(rerr))
			}
		}
		h.recordDelivery(r, topic, http.StatusInternalServerError, err, payloadSummary)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	h.recordDelivery(r, topic, http.StatusOK, nil, payloadSummary)
	w.WriteHeader(http.StatusOK)
}
