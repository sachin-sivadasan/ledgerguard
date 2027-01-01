package entity

import (
	"time"

	"github.com/google/uuid"
)

// WebhookDeliveryStatus values. The migration's CHECK constraint pins these
// two exact strings at the database; keep them in sync with
// migrations/000064_create_webhook_deliveries.up.sql.
const (
	WebhookDeliveryStatusSuccess = "success"
	WebhookDeliveryStatusFailed  = "failed"
)

// WebhookDelivery is a record of one inbound webhook hitting this service —
// the storage behind the Webhooks page's "delivered / failed / success rate"
// numbers, which until now were computed from a hardcoded empty list.
//
// AppID is a POINTER, not uuid.UUID, and nil means something specific: the
// delivery's URL token did not resolve to an app (verifiedAppID() in
// webhook.go returned uuid.Nil — WebhookIdentity either did not run or
// refused the token). Those rows are recorded because an operator needs
// them, but nil is never uuid.Nil written as a value: it is stored as SQL
// NULL, so an app-scoped query (`WHERE app_id = $1`) can never match it by
// equality, structurally, no matter what UUID the caller asks for.
type WebhookDelivery struct {
	ID         uuid.UUID
	AppID      *uuid.UUID
	Provider   string // "shopify", "razorpay"
	Topic      string
	Status     string // WebhookDeliveryStatusSuccess or WebhookDeliveryStatusFailed
	HTTPStatus int

	// StoreDomain is the shop domain the delivery named (X-Shopify-Shop-Domain
	// or equivalent), not a credential and not secret — kept for operator
	// triage. Nil when the provider/topic carries none.
	StoreDomain *string

	ReceivedAt time.Time

	// ErrorMessage is redact.Error(err.Error()) — never the raw error, which
	// can quote back request content. Nil on a success.
	ErrorMessage *string

	// PayloadSummary is a short DERIVED string (see webhook handler's
	// summarizePayload), never the raw request body and never a header value.
	// Webhook bodies and HMAC/signature headers can carry shop domains and,
	// for some providers, tokens — this field exists so the page has
	// something to show without ever holding either.
	PayloadSummary string

	CreatedAt time.Time
}

// NewWebhookDelivery builds a delivery record with a fresh ID and
// CreatedAt/ReceivedAt set to now (UTC). appID of uuid.Nil is normalized to
// nil — see the AppID field doc: this type has no way to represent "app
// zero", only "app known" or "app unknown".
func NewWebhookDelivery(appID uuid.UUID, provider, topic, status string, httpStatus int, storeDomain, errMsg *string, payloadSummary string) *WebhookDelivery {
	now := time.Now().UTC()
	var appIDPtr *uuid.UUID
	if appID != uuid.Nil {
		appIDPtr = &appID
	}
	return &WebhookDelivery{
		ID:             uuid.New(),
		AppID:          appIDPtr,
		Provider:       provider,
		Topic:          topic,
		Status:         status,
		HTTPStatus:     httpStatus,
		StoreDomain:    storeDomain,
		ReceivedAt:     now,
		ErrorMessage:   errMsg,
		PayloadSummary: payloadSummary,
		CreatedAt:      now,
	}
}
