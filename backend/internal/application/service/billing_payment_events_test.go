package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// countingRepo records whether the subscription lookup ran at all.
type countingRepo struct {
	billingStateRepo
	lookups int
}

func (r *countingRepo) FindByRazorpaySubscriptionID(ctx context.Context, id string) (*entity.BillingSubscription, error) {
	r.lookups++
	return r.billingStateRepo.FindByRazorpaySubscriptionID(ctx, id)
}

// The subscription entity was unmarshalled BEFORE the event switch, so a
// payload with no `subscription` key yielded an empty id, missed the lookup,
// and exited at "Billing subscription not found" — every payment- and
// refund-level event stopping there, indistinguishably from an unknown
// subscription (F108).
//
// That indistinguishability is the bug being fixed here. Recording refunds
// needs a column or table and is deferred (see future.md).
func TestHandleWebhookEvent_PaymentLevelEventIsNotAMissingSubscription(t *testing.T) {
	for _, event := range []string{"refund.created", "payment.captured", "payment.failed"} {
		t.Run(event, func(t *testing.T) {
			core, recorded := observer.New(zapcore.WarnLevel)
			ctx := logging.ContextWithLogger(context.Background(), zap.New(core))

			repo := &countingRepo{}
			svc := NewBillingService(nil, repo, &billingStateUserRepo{}, testWebhookSecret, "", "")

			// A payment-level payload: no `subscription` key at all.
			body, _ := json.Marshal(map[string]any{
				"event": event,
				"payload": map[string]any{
					"payment": map[string]any{"entity": map[string]any{"id": "pay_1", "amount": 499900}},
				},
			})

			if err := svc.HandleWebhookEvent(ctx, body, signFor(body), "evt_"+event); err != nil {
				t.Fatalf("%s: %v", event, err)
			}

			if repo.lookups != 0 {
				t.Errorf("the subscription lookup ran %d time(s) for %s — with an empty id, which then reports as \"not found\"", repo.lookups, event)
			}

			var named bool
			for _, e := range recorded.All() {
				if ev, ok := e.ContextMap()["event"]; ok && ev == event {
					named = true
				}
			}
			if !named {
				t.Errorf("%s was not logged by name; it is indistinguishable from an unknown subscription (%d lines at Warn+)", event, recorded.Len())
			}
		})
	}
}

// The five subscription events must still route. This is the regression guard
// for moving the unmarshal below the switch.
func TestHandleWebhookEvent_SubscriptionEventsStillRoute(t *testing.T) {
	for _, event := range []string{
		"subscription.activated", "subscription.charged", "subscription.pending",
		"subscription.halted", "subscription.cancelled",
	} {
		t.Run(event, func(t *testing.T) {
			userID := uuid.New()
			sub := halted(userID)
			sub.Status = valueobject.BillingSubscriptionStatusActive
			repo := &countingRepo{billingStateRepo: billingStateRepo{subs: []*entity.BillingSubscription{sub}}}
			users := &billingStateUserRepo{user: &entity.User{ID: userID}}
			svc := NewBillingService(nil, repo, users, testWebhookSecret, "", "")

			body, _ := json.Marshal(map[string]any{
				"event": event,
				"payload": map[string]any{"subscription": map[string]any{"entity": map[string]any{
					"id": "sub_1", "current_start": 1700000000, "current_end": 1702592000,
				}}},
			})

			if err := svc.HandleWebhookEvent(context.Background(), body, signFor(body), "evt_"+event); err != nil {
				t.Fatalf("%s: %v", event, err)
			}
			if repo.lookups != 1 {
				t.Errorf("%s performed %d lookups, want 1 — the subscription path is broken", event, repo.lookups)
			}
		})
	}
}
