package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// WebhookDeliveryListHandler serves the Webhooks page's delivery list
// (webhook-deliveries part 2/3). Mirrors ChurnHandler/RevenueAtRiskHandler's
// structure: resolve+own the app, fetch the full filtered set, compute
// headline figures over that full set, then page the JSON rows.
type WebhookDeliveryListHandler struct {
	deliveryRepo repository.WebhookDeliveryRepository
	appRepo      repository.AppRepository
	partnerRepo  repository.PartnerAccountRepository
	// receivingEnabled mirrors config.WebhookConfig.Enabled() (VerifyMode ==
	// "on"). Reported to the client as receivingEnabled so it can tell "off"
	// apart from "on, but nothing has arrived yet" — see webhookDeliveriesReport's
	// doc. It is a fact read from config at construction time, never inferred
	// from whether any rows came back.
	receivingEnabled bool
}

// NewWebhookDeliveryListHandler constructs a WebhookDeliveryListHandler.
// receivingEnabled should be config.WebhookConfig.Enabled() (VerifyMode ==
// "on") — the same value that gates whether the webhook routes are mounted
// at all (router.Config.WebhookVerifyEnabled).
func NewWebhookDeliveryListHandler(
	deliveryRepo repository.WebhookDeliveryRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
	receivingEnabled bool,
) *WebhookDeliveryListHandler {
	return &WebhookDeliveryListHandler{
		deliveryRepo:     deliveryRepo,
		appRepo:          appRepo,
		partnerRepo:      partnerRepo,
		receivingEnabled: receivingEnabled,
	}
}

// webhookDeliveryRow is one delivery row in the list, per the Flutter
// client's model (part 3). Never carries a raw payload or header — see
// entity.WebhookDelivery.PayloadSummary's doc.
type webhookDeliveryRow struct {
	ID             string  `json:"id"`
	ReceivedAt     string  `json:"receivedAt"`
	Source         string  `json:"source"`
	Topic          string  `json:"topic"`
	StoreDomain    *string `json:"storeDomain"`
	AppID          string  `json:"appId"`
	Status         string  `json:"status"`
	PayloadSummary string  `json:"payloadSummary"`
	HTTPStatus     int     `json:"httpStatus"`
	// ErrorMessage is entity.WebhookDelivery.ErrorMessage verbatim — already
	// redact.Error-redacted at write time in recordWebhookDelivery (webhook.go),
	// the only writer of this column. Nil on a success, and nil is not the
	// same as "" — the client must not render an empty string as "no error".
	ErrorMessage *string `json:"errorMessage"`
}

// webhookDeliveriesReport is the full JSON contract for the Webhooks page's
// delivery list.
type webhookDeliveriesReport struct {
	// TotalInRange/FailedInRange/SuccessRate are computed over every
	// delivery matching the request's filters, independent of ?limit/?offset
	// — a client paging through results must never see these headline
	// figures change out from under it, and computing SuccessRate from only
	// the returned page would be wrong the moment paging kicks in.
	TotalInRange  int  `json:"totalInRange"`
	FailedInRange int  `json:"failedInRange"`
	// SuccessRate is nil when TotalInRange is 0 — a rate over zero events is
	// UNKNOWN, not a measured 100%. Review finding I1 (2027-01-02): this
	// used to return a plain float64 of 1 for zero events, which rendered
	// as "Success Rate 100.0%" above an empty list — the exact same
	// fabrication-with-the-sign-flipped as the `0%` this whole feature
	// exists to remove. Never coerce this back to 0/1 for "a valid number
	// to always send."
	SuccessRate *float64 `json:"successRate"`

	// ReceivingEnabled is config.WebhookConfig.Enabled() — a fact read from
	// this host's config, never inferred from whether TotalInRange is zero.
	// An app with receiving ON and simply no traffic yet must not be told
	// receiving is off; this field is what lets the client tell the two
	// apart instead of guessing from row counts (see WebhookProvider.looksUnconfigured,
	// removed for exactly this reason).
	ReceivingEnabled bool `json:"receivingEnabled"`

	Deliveries []webhookDeliveryRow `json:"deliveries"`
	// DeliveriesTotal is TotalInRange again, under the name the other
	// report handlers use (StoresTotal) for "full count before paging" —
	// kept as a separate field so a client that already knows that
	// convention does not have to special-case this endpoint.
	DeliveriesTotal int `json:"deliveriesTotal"`
}

// ListDeliveries returns the Webhooks page's delivery list for an app.
// GET /api/v1/apps/{appID}/webhook-deliveries?from&to&status&source&limit&offset
func (h *WebhookDeliveryListHandler) ListDeliveries(w http.ResponseWriter, r *http.Request) {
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

	filter, parseErr := parseWebhookDeliveryFilter(r)
	if parseErr != "" {
		apierror.WriteStatus(w, http.StatusBadRequest, parseErr)
		return
	}

	deliveries, err := h.deliveryRepo.FindByAppID(r.Context(), app.ID, filter)
	if err != nil {
		logging.FromContext(r.Context()).Error("repo error", zap.String("op", "FindByAppID"), zap.Error(err))
		apierror.WriteStatus(w, http.StatusServiceUnavailable, "service temporarily unavailable")
		return
	}

	report := buildWebhookDeliveriesReport(deliveries)
	report.ReceivingEnabled = h.receivingEnabled

	limit, offset := parsePaging(r)
	report.Deliveries = pageSlice(report.Deliveries, offset, limit)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(report); err != nil {
		logging.FromContext(r.Context()).Error("encode report failed", zap.Error(err))
	}
}

// parseWebhookDeliveryFilter reads ?from/?to/?status/?source into a
// repository.WebhookDeliveryFilter. from/to are YYYY-MM-DD; status/source
// are passed through only when they match a known value, so a typo'd filter
// fails loudly (400) instead of silently matching everything or nothing.
func parseWebhookDeliveryFilter(r *http.Request) (repository.WebhookDeliveryFilter, string) {
	q := r.URL.Query()
	var filter repository.WebhookDeliveryFilter

	if v := q.Get("from"); v != "" {
		t, err := time.Parse(dateLayout, v)
		if err != nil {
			return filter, "invalid from date, expected YYYY-MM-DD"
		}
		filter.From = &t
	}
	if v := q.Get("to"); v != "" {
		t, err := time.Parse(dateLayout, v)
		if err != nil {
			return filter, "invalid to date, expected YYYY-MM-DD"
		}
		// Inclusive end of day, so ?to=2027-01-01 includes deliveries
		// received any time that day, not only at 00:00:00.
		t = t.Add(24*time.Hour - time.Nanosecond)
		filter.To = &t
	}

	if v := strings.ToLower(q.Get("status")); v != "" {
		switch v {
		case entity.WebhookDeliveryStatusSuccess, entity.WebhookDeliveryStatusFailed:
			filter.Status = v
		default:
			return filter, "invalid status, expected success or failed"
		}
	}

	if v := strings.ToLower(q.Get("source")); v != "" {
		switch v {
		case "shopify":
			filter.Provider = v
		default:
			// "razorpay" is deliberately rejected here, not accepted and
			// silently empty (I2, review 2027-01-02): every Razorpay
			// delivery is recorded with AppID nil (billing.go's
			// recordDelivery — a Razorpay billing event is about this
			// service's own plan tier, not any one Shopify app) and
			// FindByAppID structurally cannot match a nil app_id row, so
			// ?source=razorpay on this APP-SCOPED endpoint could never
			// return anything but an empty set. Accepting it as valid
			// input would be a filter that cannot match, presented to the
			// user as "No webhooks match your filters" forever. Razorpay
			// deliveries are still recorded (billing.go) for an operator
			// to query directly; they do not yet have an org-scoped reader
			// to expose through this or any other endpoint.
			return filter, "invalid source, expected shopify"
		}
	}

	return filter, ""
}

// buildWebhookDeliveriesReport converts the full filtered set of deliveries
// into the report contract, computing the headline figures BEFORE any
// paging is applied by the caller.
func buildWebhookDeliveriesReport(deliveries []*entity.WebhookDelivery) webhookDeliveriesReport {
	rows := make([]webhookDeliveryRow, 0, len(deliveries))
	failed := 0
	for _, d := range deliveries {
		if d.Status == entity.WebhookDeliveryStatusFailed {
			failed++
		}
		var appIDStr string
		if d.AppID != nil {
			appIDStr = d.AppID.String()
		}
		rows = append(rows, webhookDeliveryRow{
			ID:             d.ID.String(),
			ReceivedAt:     d.ReceivedAt.Format(time.RFC3339),
			Source:         d.Provider,
			Topic:          d.Topic,
			StoreDomain:    d.StoreDomain,
			AppID:          appIDStr,
			Status:         d.Status,
			PayloadSummary: d.PayloadSummary,
			HTTPStatus:     d.HTTPStatus,
			ErrorMessage:   d.ErrorMessage,
		})
	}

	total := len(deliveries)
	return webhookDeliveriesReport{
		TotalInRange:    total,
		FailedInRange:   failed,
		SuccessRate:     webhookSuccessRate(total, failed),
		Deliveries:      rows,
		DeliveriesTotal: total,
	}
}

// webhookSuccessRate returns (total-failed)/total clamped to [0,1], or nil
// when total is 0. A rate over zero events is unknown, not a measured 100%
// (I1) — the old "return 1 to avoid a divide-by-zero" reasoning solved the
// arithmetic problem by fabricating a figure the zero-deliveries case has
// no measurement behind at all, the same defect class as the `0%` this
// feature replaced, with the sign flipped.
func webhookSuccessRate(total, failed int) *float64 {
	if total <= 0 {
		return nil
	}
	rate := float64(total-failed) / float64(total)
	if rate < 0 {
		rate = 0
	}
	if rate > 1 {
		rate = 1
	}
	return &rate
}
