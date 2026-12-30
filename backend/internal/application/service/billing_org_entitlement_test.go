package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// F29: a paid upgrade used to write ONLY user.PlanTier. Every org-scoped
// entitlement gate (app limits in handler/app.go, the PRO portfolio-view
// gate in handler/metrics.go) reads organization.PlanTier instead — the
// column ADR-034 says plan tier "moves to" after the org backfill. A billed
// upgrade therefore flipped nothing any of those gates look at.
//
// --- fakes ---

type f29MemberRepo struct {
	byUser map[uuid.UUID][]*entity.OrgMember
}

func (r *f29MemberRepo) Create(context.Context, *entity.OrgMember) error { return nil }
func (r *f29MemberRepo) FindByID(context.Context, uuid.UUID) (*entity.OrgMember, error) {
	return nil, errors.New("not implemented")
}
func (r *f29MemberRepo) FindByOrgAndUser(context.Context, uuid.UUID, uuid.UUID) (*entity.OrgMember, error) {
	return nil, errors.New("not implemented")
}
func (r *f29MemberRepo) FindByOrgID(context.Context, uuid.UUID) ([]*entity.OrgMember, error) {
	return nil, nil
}
func (r *f29MemberRepo) FindByUserID(_ context.Context, userID uuid.UUID) ([]*entity.OrgMember, error) {
	return r.byUser[userID], nil
}
func (r *f29MemberRepo) CountByOrgID(context.Context, uuid.UUID) (int, error) { return 0, nil }
func (r *f29MemberRepo) Update(context.Context, *entity.OrgMember) error      { return nil }
func (r *f29MemberRepo) Delete(context.Context, uuid.UUID) error             { return nil }

type f29OrgRepo struct {
	tiers map[uuid.UUID]valueobject.PlanTier
	// failOn, when set, makes UpdatePlanTier fail for this org id — used to
	// prove a partial failure is surfaced (and so retried) rather than
	// swallowed.
	failOn uuid.UUID
}

func (r *f29OrgRepo) Create(context.Context, *entity.Organization) error { return nil }
func (r *f29OrgRepo) CreateWithOwner(context.Context, *entity.Organization, *entity.OrgMember) error {
	return nil
}
func (r *f29OrgRepo) FindByID(context.Context, uuid.UUID) (*entity.Organization, error) {
	return nil, errors.New("not implemented")
}
func (r *f29OrgRepo) FindBySlug(context.Context, string) (*entity.Organization, error) {
	return nil, errors.New("not implemented")
}
func (r *f29OrgRepo) Update(context.Context, *entity.Organization) error { return nil }
func (r *f29OrgRepo) UpdatePlanTier(_ context.Context, id uuid.UUID, tier valueobject.PlanTier) (valueobject.PlanTier, error) {
	if r.failOn != uuid.Nil && id == r.failOn {
		return "", errors.New("db unavailable")
	}
	old := r.tiers[id]
	if r.tiers == nil {
		r.tiers = map[uuid.UUID]valueobject.PlanTier{}
	}
	r.tiers[id] = tier
	return old, nil
}
func (r *f29OrgRepo) Delete(context.Context, uuid.UUID) error { return nil }

// --- tests ---

// TestPaidUpgradeGrantsOrgEntitlement is the mutation-pinning test: reverting
// SetOrgEntitlementSync's wiring (or syncOwnedOrgsPlanTier's body) makes this
// fail by reproducing F29 exactly — the org the paying user owns stays on
// its old tier after a successful webhook.
func TestPaidUpgradeGrantsOrgEntitlement(t *testing.T) {
	userID := uuid.New()
	ownedOrgID := uuid.New()
	user := &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}

	bs := entity.NewBillingSubscription(userID, "sub_f29_1", "plan_1", "cust_1", valueobject.BillingPlanPro, "")
	billingRepo := &mockBillingSubRepo{byRzpID: bs}
	userRepo := &mockUserRepoForBilling{user: user}
	memberRepo := &f29MemberRepo{byUser: map[uuid.UUID][]*entity.OrgMember{
		userID: {{OrgID: ownedOrgID, UserID: userID, Role: valueobject.OrgRoleOwner}},
	}}
	orgRepo := &f29OrgRepo{tiers: map[uuid.UUID]valueobject.PlanTier{ownedOrgID: valueobject.PlanTierFree}}

	const secret = "webhook_secret"
	svc := NewBillingService(nil, billingRepo, userRepo, secret, "", "")
	svc.SetOrgEntitlementSync(memberRepo, orgRepo)

	payload := map[string]interface{}{
		"event": "subscription.activated",
		"payload": map[string]interface{}{
			"subscription": map[string]interface{}{
				"entity": map[string]interface{}{
					"id":            "sub_f29_1",
					"status":        "active",
					"current_start": 1700000000,
					"current_end":   1702592000,
				},
			},
		},
	}
	body, _ := json.Marshal(payload)
	sig := computeHMACSignature(body, secret)

	if err := svc.HandleWebhookEvent(context.Background(), body, sig, "evt_f29_1"); err != nil {
		t.Fatalf("HandleWebhookEvent() error: %v", err)
	}

	if user.PlanTier != valueobject.PlanTierPro {
		t.Fatalf("user.PlanTier = %v, want PRO", user.PlanTier)
	}
	// The entitlement a user actually pays for: the org they own must now
	// read PRO too, since every org-scoped gate (app limits, portfolio view)
	// reads organization.PlanTier, not users.PlanTier.
	if got := orgRepo.tiers[ownedOrgID]; got != valueobject.PlanTierPro {
		t.Errorf("org %s PlanTier = %v, want PRO — a paid upgrade granted no org-level entitlement", ownedOrgID, got)
	}
}

// TestPaidUpgradeDoesNotTouchOrgsUserDoesNotOwn proves the fix cannot grant
// entitlement to an org this user merely belongs to (ADMIN/VIEWER) — the
// failure mode explicitly called out as worse than the original defect.
func TestPaidUpgradeDoesNotTouchOrgsUserDoesNotOwn(t *testing.T) {
	userID := uuid.New()
	memberOrgID := uuid.New() // user is ADMIN here, not OWNER
	user := &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}

	bs := entity.NewBillingSubscription(userID, "sub_f29_2", "plan_1", "cust_1", valueobject.BillingPlanPro, "")
	billingRepo := &mockBillingSubRepo{byRzpID: bs}
	userRepo := &mockUserRepoForBilling{user: user}
	memberRepo := &f29MemberRepo{byUser: map[uuid.UUID][]*entity.OrgMember{
		userID: {{OrgID: memberOrgID, UserID: userID, Role: valueobject.OrgRoleAdmin}},
	}}
	orgRepo := &f29OrgRepo{tiers: map[uuid.UUID]valueobject.PlanTier{memberOrgID: valueobject.PlanTierFree}}

	const secret = "webhook_secret"
	svc := NewBillingService(nil, billingRepo, userRepo, secret, "", "")
	svc.SetOrgEntitlementSync(memberRepo, orgRepo)

	payload := map[string]interface{}{
		"event": "subscription.activated",
		"payload": map[string]interface{}{
			"subscription": map[string]interface{}{
				"entity": map[string]interface{}{
					"id":            "sub_f29_2",
					"status":        "active",
					"current_start": 1700000000,
					"current_end":   1702592000,
				},
			},
		},
	}
	body, _ := json.Marshal(payload)
	sig := computeHMACSignature(body, secret)

	if err := svc.HandleWebhookEvent(context.Background(), body, sig, "evt_f29_2"); err != nil {
		t.Fatalf("HandleWebhookEvent() error: %v", err)
	}

	if got := orgRepo.tiers[memberOrgID]; got != valueobject.PlanTierFree {
		t.Errorf("org %s PlanTier = %v, want unchanged FREE — this user is ADMIN, not OWNER, and must not grant entitlement to an org they don't own", memberOrgID, got)
	}
}

// TestOrgEntitlementSyncUnwiredIsNoOp proves an unwired BillingService (no
// SetOrgEntitlementSync call — every existing construction site) still
// completes the webhook successfully; the defect is merely unchanged, not
// worsened, when this fix is not wired up.
func TestOrgEntitlementSyncUnwiredIsNoOp(t *testing.T) {
	userID := uuid.New()
	user := &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}
	bs := entity.NewBillingSubscription(userID, "sub_f29_3", "plan_1", "cust_1", valueobject.BillingPlanPro, "")
	billingRepo := &mockBillingSubRepo{byRzpID: bs}
	userRepo := &mockUserRepoForBilling{user: user}

	const secret = "webhook_secret"
	svc := NewBillingService(nil, billingRepo, userRepo, secret, "", "")

	payload := map[string]interface{}{
		"event": "subscription.activated",
		"payload": map[string]interface{}{
			"subscription": map[string]interface{}{
				"entity": map[string]interface{}{
					"id":            "sub_f29_3",
					"status":        "active",
					"current_start": 1700000000,
					"current_end":   1702592000,
				},
			},
		},
	}
	body, _ := json.Marshal(payload)
	sig := computeHMACSignature(body, secret)

	if err := svc.HandleWebhookEvent(context.Background(), body, sig, "evt_f29_3"); err != nil {
		t.Fatalf("HandleWebhookEvent() error: %v", err)
	}
	if user.PlanTier != valueobject.PlanTierPro {
		t.Fatalf("user.PlanTier = %v, want PRO", user.PlanTier)
	}
}

// TestOrgEntitlementSyncFailurePropagates proves a failure writing the owned
// org's plan tier is surfaced as an error (so the Razorpay delivery claim is
// released and the webhook retries), not swallowed the way F47's silent
// no-op used to be.
func TestOrgEntitlementSyncFailurePropagates(t *testing.T) {
	userID := uuid.New()
	ownedOrgID := uuid.New()
	user := &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}
	bs := entity.NewBillingSubscription(userID, "sub_f29_4", "plan_1", "cust_1", valueobject.BillingPlanPro, "")
	billingRepo := &mockBillingSubRepo{byRzpID: bs}
	userRepo := &mockUserRepoForBilling{user: user}
	memberRepo := &f29MemberRepo{byUser: map[uuid.UUID][]*entity.OrgMember{
		userID: {{OrgID: ownedOrgID, UserID: userID, Role: valueobject.OrgRoleOwner}},
	}}
	orgRepo := &f29OrgRepo{failOn: ownedOrgID}

	const secret = "webhook_secret"
	svc := NewBillingService(nil, billingRepo, userRepo, secret, "", "")
	svc.SetOrgEntitlementSync(memberRepo, orgRepo)

	payload := map[string]interface{}{
		"event": "subscription.activated",
		"payload": map[string]interface{}{
			"subscription": map[string]interface{}{
				"entity": map[string]interface{}{
					"id":            "sub_f29_4",
					"status":        "active",
					"current_start": 1700000000,
					"current_end":   1702592000,
				},
			},
		},
	}
	body, _ := json.Marshal(payload)
	sig := computeHMACSignature(body, secret)

	if err := svc.HandleWebhookEvent(context.Background(), body, sig, "evt_f29_4"); err == nil {
		t.Fatal("HandleWebhookEvent() error = nil, want an error so the delivery is retried")
	}
}
