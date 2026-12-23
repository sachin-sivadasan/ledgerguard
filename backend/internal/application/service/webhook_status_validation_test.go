package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

const statusTestGID = "gid://shopify/AppSubscription/42"

func statusTestSub(status string, risk valueobject.RiskState) *entity.Subscription {
	return &entity.Subscription{
		ID:              uuid.New(),
		AppID:           uuid.New(),
		ShopifyGID:      statusTestGID,
		MyshopifyDomain: "mine.myshopify.com",
		Status:          status,
		RiskState:       risk,
	}
}

func sendStatusWebhook(t *testing.T, sub *entity.Subscription, status string) *webhookSubRepo {
	t.Helper()
	repo := &webhookSubRepo{byGID: map[string]*entity.Subscription{statusTestGID: sub}}
	svc := NewWebhookService(repo, &webhookAppRepo{})
	body, _ := json.Marshal(map[string]string{"admin_graphql_api_id": statusTestGID, "status": status})
	if err := svc.ProcessSubscriptionUpdate(context.Background(), WebhookEvent{
		Topic:   "app_subscriptions/update",
		ShopID:  sub.MyshopifyDomain,
		Payload: body,
	}); err != nil {
		t.Fatalf("ProcessSubscriptionUpdate(%q): %v", status, err)
	}
	return repo
}

// payload.Status was assigned to sub.Status unvalidated. Shopify's enum is
// wider than ours, so an unmodelled value landed in the status column and
// ParseSubscriptionStatus coerced it to ACTIVE — the store then read as SAFE
// on the strength of a status nothing understood (F131).
func TestSubscriptionUpdate_RefusesUnmodelledStatus(t *testing.T) {
	sub := statusTestSub("FROZEN", valueobject.RiskStateOneCycleMissed)
	repo := sendStatusWebhook(t, sub, "SOME_NEW_SHOPIFY_STATUS")

	if sub.Status != "FROZEN" {
		t.Errorf("status column now holds %q — an unmodelled value was persisted", sub.Status)
	}
	if sub.RiskState != valueobject.RiskStateOneCycleMissed {
		t.Errorf("risk changed to %v on the strength of a status we cannot classify", sub.RiskState)
	}
	if len(repo.upserts) != 0 {
		t.Errorf("%d writes persisted an unmodelled status", len(repo.upserts))
	}
}

// DECLINED is the case that makes this more than hygiene: it is a payment
// failure. The EVENT mapper already collapses it to FROZEN; the webhook path
// did not, so the same real-world condition was recorded two different ways
// depending on which door it came through.
func TestSubscriptionUpdate_DeclinedIsAPaymentFailure(t *testing.T) {
	sub := statusTestSub("ACTIVE", valueobject.RiskStateSafe)
	sendStatusWebhook(t, sub, "DECLINED")

	if sub.Status != string(valueobject.SubscriptionStatusFrozen) {
		t.Errorf("DECLINED recorded as %q, want FROZEN — matching GetLatestSubscriptionStatus", sub.Status)
	}
	if sub.RiskState == valueobject.RiskStateSafe {
		t.Error("a declined payment left the store SAFE")
	}
}

// ADR-058 made Subscription.RiskFromStatusAndTiming the single classifier.
// This handler kept its own switch mapping FROZEN to TWO_CYCLES_MISSED, so a
// webhook and a sync disagreed about the same store (F135).
func TestSubscriptionUpdate_UsesTheCanonicalClassifier(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		status string
		// charged recently, so timing alone says SAFE
		nextCharge time.Time
	}{
		{"FROZEN", now.Add(24 * time.Hour)},
		{"CANCELLED", now.Add(24 * time.Hour)},
		{"ACTIVE", now.Add(24 * time.Hour)},
		{"PENDING", now.Add(24 * time.Hour)},
	} {
		t.Run(tc.status, func(t *testing.T) {
			sub := statusTestSub("ACTIVE", valueobject.RiskStateSafe)
			charge := tc.nextCharge
			sub.ExpectedNextChargeDate = &charge

			sendStatusWebhook(t, sub, tc.status)

			// The expectation is literally "whatever the one classifier says".
			expected := (&entity.Subscription{
				Status:                 tc.status,
				ExpectedNextChargeDate: &charge,
			}).RiskFromStatusAndTiming(time.Now().UTC())

			if sub.RiskState != expected {
				t.Errorf("%s → risk %v, but the canonical classifier says %v",
					tc.status, sub.RiskState, expected)
			}
		})
	}
}

// The old switch had no default, so an unhandled status changed sub.Status and
// left RiskState on its previous value — a row whose two fields described
// different realities.
func TestSubscriptionUpdate_StatusAndRiskNeverDiverge(t *testing.T) {
	sub := statusTestSub("FROZEN", valueobject.RiskStateChurned) // deliberately inconsistent
	sendStatusWebhook(t, sub, "ACTIVE")

	if sub.Status != "ACTIVE" {
		t.Fatalf("status = %q, want ACTIVE", sub.Status)
	}
	if sub.RiskState == valueobject.RiskStateChurned {
		t.Error("status moved to ACTIVE while risk stayed CHURNED — the stale risk was carried over")
	}
}
