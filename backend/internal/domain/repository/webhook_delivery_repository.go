package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// WebhookDeliveryFilter narrows FindByAppID's result set. The zero value
// (all fields empty/nil) means "no filter" for that dimension.
//
// There is deliberately no Limit/Offset here: FindByAppID returns every row
// that matches, and the caller (the list handler) computes its headline
// totals/failed-count/success-rate over that full filtered set before
// paging the JSON rows in Go — same shape as ChurnHandler/RevenueAtRiskHandler,
// so those figures can never drift from whichever page happens to be shown.
type WebhookDeliveryFilter struct {
	// From/To bound received_at, inclusive on both ends. Nil means
	// unbounded in that direction.
	From *time.Time
	To   *time.Time

	// Status is entity.WebhookDeliveryStatusSuccess/Failed, or "" for any.
	Status string

	// Provider is "shopify"/"razorpay" (entity.WebhookDelivery.Provider), or
	// "" for any. Named Provider here (matching the column and the entity
	// field) even though the HTTP query param is ?source= — the handler
	// translates.
	Provider string
}

// WebhookDeliveryRepository persists a record of every inbound webhook,
// success and failure, for the Webhooks page. See entity.WebhookDelivery and
// migrations/000064_create_webhook_deliveries.up.sql.
type WebhookDeliveryRepository interface {
	// Record stores one delivery. Callers (the webhook handlers) must treat a
	// Record failure as non-fatal to the webhook response: Shopify retries on
	// non-2xx, so a logging failure must never turn into a retry storm. Log
	// and continue — do not let this error change what the handler returns.
	Record(ctx context.Context, delivery *entity.WebhookDelivery) error

	// FindByAppID returns every delivery for one app matching filter, newest
	// first, for part 2's list endpoint.
	//
	// appID MUST NOT be uuid.Nil — implementations refuse it rather than
	// querying, so the zero UUID can never be used to ask for the unverified
	// rows that are stored with a NULL app_id. That refusal is the second of
	// two structural guarantees (the other is NULL's equality semantics at
	// the SQL layer) that an app-scoped caller can never see a delivery this
	// service could not attribute to a tenant.
	FindByAppID(ctx context.Context, appID uuid.UUID, filter WebhookDeliveryFilter) ([]*entity.WebhookDelivery, error)

	// DeleteOlderThan prunes delivered rows past the retention window. Same
	// signature as processed_webhook_repository.go's DeleteOlderThan, so it
	// registers as an appservice.NamedAuditPruner alongside it.
	DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}
