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

const billingFailureGID = "gid://shopify/AppSubscription/7001"

func billingFailureSub(status string, risk valueobject.RiskState, nextCharge *time.Time) *entity.Subscription {
	return &entity.Subscription{
		ID:                     uuid.New(),
		AppID:                  uuid.New(),
		ShopifyGID:             billingFailureGID,
		MyshopifyDomain:        "payer.myshopify.com",
		Status:                 status,
		RiskState:              risk,
		ExpectedNextChargeDate: nextCharge,
	}
}

// snapshottingSubRepo records the VALUE of each upsert, not the pointer.
//
// The shared webhookSubRepo appends the same *entity.Subscription on every
// call, so a test comparing upserts[i] to upserts[0] compares an object to
// itself and cannot fail. The first draft of the idempotence test below did
// exactly that and passed against the unfixed code — caught by noticing it was
// the one test that did NOT go red.
type snapshottingSubRepo struct {
	*webhookSubRepo
	snaps []entity.Subscription
}

func (r *snapshottingSubRepo) Upsert(ctx context.Context, s *entity.Subscription) error {
	r.snaps = append(r.snaps, *s) // copy before the next delivery mutates it
	return r.webhookSubRepo.Upsert(ctx, s)
}

// deliverBillingFailure sends the webhook n times, as a dunning sequence does.
func deliverBillingFailure(t *testing.T, sub *entity.Subscription, n int) *snapshottingSubRepo {
	t.Helper()
	repo := &snapshottingSubRepo{webhookSubRepo: &webhookSubRepo{
		byGID: map[string]*entity.Subscription{billingFailureGID: sub},
	}}
	svc := NewWebhookService(repo, &webhookAppRepo{})
	body, _ := json.Marshal(map[string]any{
		"subscription_contract_id": billingFailureGID,
		"error_code":               "card_declined",
		"error_message":            "The card was declined.",
	})
	for i := 0; i < n; i++ {
		if err := svc.ProcessBillingFailure(context.Background(), WebhookEvent{
			Topic:   "subscription_billing_attempts/failure",
			ShopID:  sub.MyshopifyDomain,
			Payload: body,
		}); err != nil {
			t.Fatalf("ProcessBillingFailure delivery %d: %v", i+1, err)
		}
	}
	return repo
}

// One declined card produces SEVERAL billing-failure deliveries. The handler
// escalated one rung per delivery — SAFE→ONE→TWO→CHURNED — from the CURRENT
// state rather than from the store's facts, so three deliveries churned a
// paying customer (F146).
//
// A classifier is idempotent: same inputs, same answer, however many times it
// runs. A transition is not. This is the property the fix buys, and the one
// worth pinning, because the alert and the audit row that fire on each change
// are not retractable.
func TestBillingFailure_RepeatedDeliveriesDoNotChurnAPayingStore(t *testing.T) {
	// A store charged 5 days ago: healthy by timing, nothing overdue.
	recent := time.Now().UTC().AddDate(0, 0, 25)
	sub := billingFailureSub("ACTIVE", valueobject.RiskStateSafe, &recent)

	deliverBillingFailure(t, sub, 3)

	if sub.RiskState == valueobject.RiskStateChurned {
		t.Errorf("three billing-failure deliveries churned a store that is not even past due. "+
			"This is F146: the handler escalated by state transition instead of classifying "+
			"from status and timing, so a single declined card's dunning sequence reports a "+
			"paying customer as lost (risk=%v, status=%q)", sub.RiskState, sub.Status)
	}
	if sub.RiskState != valueobject.RiskStateOneCycleMissed {
		t.Errorf("risk = %v, want ONE_CYCLE_MISSED: a payment failure is what FROZEN means, "+
			"and FROZEN is at least one cycle missed", sub.RiskState)
	}
}

// The fix records the payment failure where the product reads it. Without a
// status change the classifier would see an ACTIVE, not-yet-due store and
// answer SAFE — so the handler would silently DOWNGRADE the risk it was called
// to raise.
func TestBillingFailure_RecordsThePaymentFailureAsFrozen(t *testing.T) {
	recent := time.Now().UTC().AddDate(0, 0, 25)
	sub := billingFailureSub("ACTIVE", valueobject.RiskStateSafe, &recent)

	deliverBillingFailure(t, sub, 1)

	if sub.Status != string(valueobject.SubscriptionStatusFrozen) {
		t.Errorf("status = %q, want FROZEN. The status column is what carries the "+
			"payment-failure fact; the classifier reads it, and the next sync reconciles "+
			"it from events", sub.Status)
	}
}

// Idempotence, stated as writes rather than as end state: the second and third
// deliveries must not produce a second alert or a second audit row. Those are
// the consequences F146 called durable, because no sync retracts them.
func TestBillingFailure_IsIdempotentAfterTheFirstDelivery(t *testing.T) {
	recent := time.Now().UTC().AddDate(0, 0, 25)
	sub := billingFailureSub("ACTIVE", valueobject.RiskStateSafe, &recent)

	repo := deliverBillingFailure(t, sub, 4)

	// Every delivery still upserts (the handler records the attempt), but the
	// STATE must stop moving after the first.
	if len(repo.snaps) < 2 {
		t.Fatalf("only %d write(s) captured; repetition is not exercised and this test "+
			"would pass vacuously", len(repo.snaps))
	}
	first := repo.snaps[0]
	for i, u := range repo.snaps {
		if u.RiskState != first.RiskState || u.Status != first.Status {
			t.Errorf("delivery %d changed the state again (status %q→%q, risk %v→%v). "+
				"Repeated deliveries of the same failure must converge, or each one fires "+
				"another unretractable churn alert",
				i+1, first.Status, u.Status, first.RiskState, u.RiskState)
		}
	}
}

// A store genuinely long overdue must still be churned — the fix must not make
// the handler toothless. FROZEN takes the WORSE of status and timing.
func TestBillingFailure_StillChurnsAStoreThatIsGenuinelyGone(t *testing.T) {
	longGone := time.Now().UTC().AddDate(0, 0, -200)
	sub := billingFailureSub("ACTIVE", valueobject.RiskStateSafe, &longGone)

	deliverBillingFailure(t, sub, 1)

	if sub.RiskState != valueobject.RiskStateChurned {
		t.Errorf("risk = %v, want CHURNED: 200 days past due is churned whatever the "+
			"status says, and FROZEN takes whichever of status and timing is worse",
			sub.RiskState)
	}
}
