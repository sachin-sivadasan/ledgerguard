package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

type billingStateRepo struct {
	subs    []*entity.BillingSubscription
	updated []*entity.BillingSubscription
}

func (r *billingStateRepo) Create(context.Context, *entity.BillingSubscription) error { return nil }
func (r *billingStateRepo) Update(_ context.Context, bs *entity.BillingSubscription) error {
	r.updated = append(r.updated, bs)
	return nil
}
func (r *billingStateRepo) FindByID(context.Context, uuid.UUID) (*entity.BillingSubscription, error) {
	return nil, errNotFoundBilling
}
func (r *billingStateRepo) FindByUserID(context.Context, uuid.UUID) ([]*entity.BillingSubscription, error) {
	return r.subs, nil
}
func (r *billingStateRepo) FindByRazorpaySubscriptionID(context.Context, string) (*entity.BillingSubscription, error) {
	if len(r.subs) == 0 {
		return nil, errNotFoundBilling
	}
	return r.subs[0], nil
}
func (r *billingStateRepo) FindActiveByUserID(context.Context, uuid.UUID) (*entity.BillingSubscription, error) {
	for _, s := range r.subs {
		if s.Status == valueobject.BillingSubscriptionStatusActive {
			return s, nil
		}
	}
	return nil, errNotFoundBilling
}

type billingStateUserRepo struct {
	user  *entity.User
	tiers []valueobject.PlanTier
}

func (r *billingStateUserRepo) FindByID(context.Context, uuid.UUID) (*entity.User, error) {
	return r.user, nil
}
func (r *billingStateUserRepo) FindByFirebaseUID(context.Context, string) (*entity.User, error) {
	return nil, nil
}
func (r *billingStateUserRepo) FindByEmail(context.Context, string) (*entity.User, error) {
	return nil, nil
}
func (r *billingStateUserRepo) Create(context.Context, *entity.User) error { return nil }
func (r *billingStateUserRepo) Update(_ context.Context, u *entity.User) error {
	r.tiers = append(r.tiers, u.PlanTier)
	return nil
}
func (r *billingStateUserRepo) Delete(context.Context, uuid.UUID) error { return nil }

func (r *billingStateUserRepo) UpdatePlanTier(_ context.Context, _ uuid.UUID, tier valueobject.PlanTier) (valueobject.PlanTier, error) {
	old := valueobject.PlanTierFree
	if r.user != nil {
		old = r.user.PlanTier
		r.user.PlanTier = tier
	}
	r.tiers = append(r.tiers, tier)
	return old, nil
}

func halted(userID uuid.UUID) *entity.BillingSubscription {
	return &entity.BillingSubscription{
		ID: uuid.New(), UserID: userID,
		RazorpaySubscriptionID: "sub_1",
		Plan:                   valueobject.BillingPlanPro,
		Status:                 valueobject.BillingSubscriptionStatusHalted,
		AmountCents:            499900, Currency: "INR",
	}
}

func webhook(t *testing.T, svc *BillingService, event string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"event": event,
		"payload": map[string]any{"subscription": map[string]any{"entity": map[string]any{
			"id":            "sub_1",
			"current_start": time.Now().Unix(),
			"current_end":   time.Now().Add(30 * 24 * time.Hour).Unix(),
		}}},
	})
	if err := svc.HandleWebhookEvent(context.Background(), body, signFor(body), "evt_"+event); err != nil {
		t.Fatalf("%s: %v", event, err)
	}
}

// ACTIVE was assigned in exactly one place tree-wide, reachable only from
// subscription.activated. handleCharged moved the period and nothing else, so
// a payer whose card failed and then RECOVERED stayed HALTED forever — and
// GetBillingStatus, filtering status = 'ACTIVE', told them they had never
// subscribed while /api/v1/me still reported their paid tier (F105).
func TestHandleCharged_RecoversAHaltedSubscription(t *testing.T) {
	userID := uuid.New()
	repo := &billingStateRepo{subs: []*entity.BillingSubscription{halted(userID)}}
	users := &billingStateUserRepo{user: &entity.User{ID: userID}}
	svc := NewBillingService(nil, repo, users, testWebhookSecret, "", "")

	webhook(t, svc, "subscription.charged")

	if len(repo.updated) == 0 {
		t.Fatal("the charge was not persisted at all")
	}
	got := repo.updated[0]
	if got.Status == valueobject.BillingSubscriptionStatusHalted {
		t.Error("a successful charge left the subscription HALTED — the payer's own billing screen reports them as never having subscribed")
	}
	if got.Status != valueobject.BillingSubscriptionStatusActive {
		t.Errorf("status = %s, want ACTIVE", got.Status)
	}
	if got.CurrentPeriodEnd == nil {
		t.Error("the billing period was not advanced")
	}
}

// subscription.completed was not a routed event and nothing assigned
// COMPLETED anywhere, so a subscription that ran its course stayed ACTIVE and
// entitled. Subscriptions are created with TotalCount: 120, so this arrives
// for any subscription that is never cancelled (F106).
func TestHandleCompleted_EndsEntitlement(t *testing.T) {
	userID := uuid.New()
	active := halted(userID)
	active.Status = valueobject.BillingSubscriptionStatusActive
	repo := &billingStateRepo{subs: []*entity.BillingSubscription{active}}
	users := &billingStateUserRepo{user: &entity.User{ID: userID, PlanTier: valueobject.PlanTierPro}}
	svc := NewBillingService(nil, repo, users, testWebhookSecret, "", "")

	webhook(t, svc, "subscription.completed")

	if len(repo.updated) == 0 {
		t.Fatal("subscription.completed was not handled at all — it fell through to the unhandled branch")
	}
	if got := repo.updated[0].Status; got != valueobject.BillingSubscriptionStatusCompleted {
		t.Errorf("status = %s, want COMPLETED", got)
	}
	if len(users.tiers) == 0 || users.tiers[len(users.tiers)-1] != valueobject.PlanTierFree {
		t.Errorf("plan tier after completion = %v, want FREE — a completed subscription entitles nothing further", users.tiers)
	}
}

// FindActiveByUserID filters status = 'ACTIVE', so a HALTED payer fell through
// to {"plan":"FREE","status":"NONE"} — told they had never subscribed, with
// no amount and nothing to retry from (F105).
func TestGetBillingStatus_ReportsANonActiveSubscription(t *testing.T) {
	userID := uuid.New()
	repo := &billingStateRepo{subs: []*entity.BillingSubscription{halted(userID)}}
	svc := NewBillingService(nil, repo, &billingStateUserRepo{}, testWebhookSecret, "", "")

	got, err := svc.GetBillingStatus(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetBillingStatus: %v", err)
	}

	if got.Status == "NONE" || got.Plan == "FREE" {
		t.Errorf("a HALTED payer is reported as plan=%s status=%s — they are told they never subscribed", got.Plan, got.Status)
	}
	if got.Status != "HALTED" {
		t.Errorf("status = %s, want HALTED so the screen can offer a retry", got.Status)
	}
	if got.AmountCents != 499900 {
		t.Errorf("amount = %d, want the real amount", got.AmountCents)
	}
}

// A user with genuinely no subscription must still read as FREE/NONE.
func TestGetBillingStatus_NoSubscriptionIsStillFree(t *testing.T) {
	svc := NewBillingService(nil, &billingStateRepo{}, &billingStateUserRepo{}, testWebhookSecret, "", "")

	got, err := svc.GetBillingStatus(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("GetBillingStatus: %v", err)
	}
	if got.Plan != "FREE" || got.Status != "NONE" {
		t.Errorf("got plan=%s status=%s, want FREE/NONE", got.Plan, got.Status)
	}
}

// A plan without webhooks is not a team that is too large.
//
// ConfigureWebhook returned ErrMemberLimitReached — one error value and one
// HTTP mapping for two unrelated conditions, with a comment beside it saying
// so. And the handler mapped every error from it to 500 "failed to configure
// webhook", so the caller could not tell "upgrade your plan" from "something
// broke" (F107).
func TestWebhookPlanRefusal_IsNotAMemberLimitError(t *testing.T) {
	if ErrWebhooksNotInPlan == nil {
		t.Fatal("ErrWebhooksNotInPlan does not exist")
	}
	if ErrWebhooksNotInPlan == ErrMemberLimitReached {
		t.Error("the two refusals are the same error value; a caller cannot tell them apart")
	}
	if ErrWebhooksNotInPlan.Error() == ErrMemberLimitReached.Error() {
		t.Error("the two refusals carry the same message")
	}
	// The message has to name the actual condition, since it reaches the user.
	if !strings.Contains(strings.ToLower(ErrWebhooksNotInPlan.Error()), "webhook") {
		t.Errorf("the message does not mention webhooks: %q", ErrWebhooksNotInPlan.Error())
	}
	if strings.Contains(strings.ToLower(ErrWebhooksNotInPlan.Error()), "member") {
		t.Errorf("the message still talks about members: %q", ErrWebhooksNotInPlan.Error())
	}
}
