package service

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// A Razorpay delivery moving a user between paid tiers wrote NO audit record
// at all before this task. This pins four things at once: the action fired,
// the actor is nil (Razorpay is not a person — inventing one would be a
// fabrication), both tier names are present, and the raw webhook payload
// never appears in details — the established rule that details record the
// SHAPE of a change, not the rows.
func TestPlanTierChangeIsAudited(t *testing.T) {
	userID := uuid.New()
	user := &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}

	bs := entity.NewBillingSubscription(userID, "sub_audit_1", "plan_1", "cust_1", valueobject.BillingPlanStarter, "")
	billingRepo := &mockBillingSubRepo{byRzpID: bs}
	userRepo := &mockUserRepoForBilling{user: user}

	auditRepo := &capturingAuditRepo{done: make(chan struct{}, 1)}
	auditSvc := NewAuditService(auditRepo)

	const secret = "webhook_secret"
	svc := NewBillingService(nil, billingRepo, userRepo, secret, "", "")
	svc.SetAuditService(auditSvc)

	payload := map[string]interface{}{
		"event": "subscription.activated",
		"payload": map[string]interface{}{
			"subscription": map[string]interface{}{
				"entity": map[string]interface{}{
					"id":            "sub_audit_1",
					"status":        "active",
					"current_start": 1700000000,
					"current_end":   1702592000,
				},
			},
		},
	}
	body, _ := json.Marshal(payload)
	sig := computeHMACSignature(body, secret)

	if err := svc.HandleWebhookEvent(context.Background(), body, sig, "evt_audit_1"); err != nil {
		t.Fatalf("HandleWebhookEvent() error: %v", err)
	}

	select {
	case <-auditRepo.done:
	case <-time.After(2 * time.Second):
		t.Fatal("no audit entry was written within 2s; Log is async so this test waits, but nothing arrived")
	}

	e := auditRepo.last
	if e == nil {
		t.Fatal("no audit entry was captured")
	}
	if e.Action != entity.AuditActionBillingPlanChanged {
		t.Errorf("action = %q, want %q", e.Action, entity.AuditActionBillingPlanChanged)
	}
	if e.UserID != nil {
		t.Errorf("actor = %v, want nil — Razorpay made this change, not a person", *e.UserID)
	}
	if e.ResourceID == nil || *e.ResourceID != userID {
		t.Errorf("resource id = %v, want %v", e.ResourceID, userID)
	}
	if got := e.Details["old_tier"]; got != valueobject.PlanTierFree.String() {
		t.Errorf("details[old_tier] = %v, want %q", got, valueobject.PlanTierFree.String())
	}
	if got := e.Details["new_tier"]; got != valueobject.PlanTierStarter.String() {
		t.Errorf("details[new_tier] = %v, want %q", got, valueobject.PlanTierStarter.String())
	}
	if got := e.Details["delivery_id"]; got != "evt_audit_1" {
		t.Errorf("details[delivery_id] = %v, want evt_audit_1", got)
	}
	for k := range e.Details {
		if k != "old_tier" && k != "new_tier" && k != "delivery_id" {
			t.Errorf("unexpected detail key %q — details must carry only the shape of the change", k)
		}
	}

	raw, _ := json.Marshal(e.Details)
	if bytes.Contains(raw, []byte("subscription.activated")) || bytes.Contains(raw, []byte("current_start")) {
		t.Error("audit details leaked the raw webhook payload — details must record the shape of the change, not the rows")
	}
}

// handleCharged re-asserts entitlement on EVERY successful charge, even when
// the tier never lapsed — so a routine monthly subscription.charged for a
// user already on the target tier must NOT write a BILLING_PLAN_CHANGED row.
// Auditing a non-change every renewal would dilute the record this field
// exists to create.
func TestPlanTierUnchangedIsNotAudited(t *testing.T) {
	userID := uuid.New()
	user := &entity.User{ID: userID, PlanTier: valueobject.PlanTierStarter}

	bs := entity.NewBillingSubscription(userID, "sub_audit_2", "plan_1", "cust_1", valueobject.BillingPlanStarter, "")
	bs.Status = valueobject.BillingSubscriptionStatusActive
	billingRepo := &mockBillingSubRepo{byRzpID: bs}
	userRepo := &mockUserRepoForBilling{user: user}

	auditRepo := &capturingAuditRepo{done: make(chan struct{}, 1)}
	auditSvc := NewAuditService(auditRepo)

	const secret = "webhook_secret"
	svc := NewBillingService(nil, billingRepo, userRepo, secret, "", "")
	svc.SetAuditService(auditSvc)

	payload := map[string]interface{}{
		"event": "subscription.charged",
		"payload": map[string]interface{}{
			"subscription": map[string]interface{}{
				"entity": map[string]interface{}{
					"id":            "sub_audit_2",
					"current_start": 1700000000,
					"current_end":   1702592000,
				},
			},
		},
	}
	body, _ := json.Marshal(payload)
	sig := computeHMACSignature(body, secret)

	if err := svc.HandleWebhookEvent(context.Background(), body, sig, "evt_audit_2"); err != nil {
		t.Fatalf("HandleWebhookEvent() error: %v", err)
	}

	if err := auditSvc.Flush(context.Background()); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	select {
	case <-auditRepo.done:
		t.Fatalf("an audit entry was written for a renewal that did not change the plan tier: %+v", auditRepo.last)
	default:
		// Nothing written — correct. Flush above already waited for any
		// in-flight write, so this is not a race against the goroutine.
	}

	if userRepo.planUpdates != 1 {
		t.Errorf("planUpdates = %d, want 1 — the write to plan_tier must still happen even though nothing changed", userRepo.planUpdates)
	}
}
