package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

type webhookSubRepo struct {
	byGID   map[string]*entity.Subscription
	upserts []*entity.Subscription
}

func (r *webhookSubRepo) Upsert(_ context.Context, s *entity.Subscription) error {
	r.upserts = append(r.upserts, s)
	return nil
}
func (r *webhookSubRepo) FindByID(context.Context, uuid.UUID) (*entity.Subscription, error) {
	return nil, nil
}
func (r *webhookSubRepo) FindByAppID(context.Context, uuid.UUID) ([]*entity.Subscription, error) {
	return nil, nil
}
func (r *webhookSubRepo) FindByShopifyGID(_ context.Context, gid string) (*entity.Subscription, error) {
	if s, ok := r.byGID[gid]; ok {
		return s, nil
	}
	return nil, errNotFoundForTest
}
func (r *webhookSubRepo) FindByAppIDAndDomain(context.Context, uuid.UUID, string) (*entity.Subscription, error) {
	return nil, nil
}
func (r *webhookSubRepo) FindByRiskState(context.Context, uuid.UUID, valueobject.RiskState) ([]*entity.Subscription, error) {
	return nil, nil
}
func (r *webhookSubRepo) ReplaceForApp(context.Context, uuid.UUID, []*entity.Subscription) error {
	return nil
}
func (r *webhookSubRepo) DeleteByAppID(context.Context, uuid.UUID) error     { return nil }
func (r *webhookSubRepo) SoftDeleteByAppID(context.Context, uuid.UUID) error { return nil }
func (r *webhookSubRepo) FindDeletedByAppID(context.Context, uuid.UUID) ([]*entity.Subscription, error) {
	return nil, nil
}
func (r *webhookSubRepo) RestoreByID(context.Context, uuid.UUID) error { return nil }
func (r *webhookSubRepo) FindWithFilters(context.Context, uuid.UUID, repository.SubscriptionFilters) (*repository.SubscriptionPage, error) {
	return nil, nil
}
func (r *webhookSubRepo) GetSummary(context.Context, uuid.UUID) (*repository.SubscriptionSummary, error) {
	return nil, nil
}
func (r *webhookSubRepo) GetPriceStats(context.Context, uuid.UUID) (*repository.PriceStats, error) {
	return nil, nil
}

type webhookAppRepo struct {
	byPartnerAppID map[string][]*entity.App
}

func (r *webhookAppRepo) Create(context.Context, *entity.App) error { return nil }
func (r *webhookAppRepo) FindByID(context.Context, uuid.UUID) (*entity.App, error) {
	return nil, errNotFoundForTest
}
func (r *webhookAppRepo) FindByPartnerAccountID(context.Context, uuid.UUID) ([]*entity.App, error) {
	return nil, nil
}
func (r *webhookAppRepo) FindByPartnerAppID(context.Context, uuid.UUID, string) (*entity.App, error) {
	return nil, errNotFoundForTest
}
func (r *webhookAppRepo) FindAllByPartnerAppID(_ context.Context, gid string) ([]*entity.App, error) {
	return r.byPartnerAppID[gid], nil
}
func (r *webhookAppRepo) UpdateInstallCount(context.Context, uuid.UUID, int) error { return nil }
func (r *webhookAppRepo) Update(context.Context, *entity.App) error                { return nil }
func (r *webhookAppRepo) Delete(context.Context, uuid.UUID) error                  { return nil }

// A webhook names a Shopify app GID and a subscription GID. The subscription
// was resolved by GID alone, and since migration 45 a GID is unique only per
// app — so a webhook for app A could resolve, mutate and re-risk app B's
// subscription. Shopify's own retries make that repeatable, not a one-off.
func TestProcessSubscriptionUpdate_IgnoresAnotherAppsSubscription(t *testing.T) {
	victimAppID := uuid.New()
	subGID := "gid://shopify/AppSubscription/1"

	victimSub := &entity.Subscription{
		ID:         uuid.New(),
		AppID:      victimAppID,
		ShopifyGID: subGID,
		Status:     "ACTIVE",
		RiskState:  valueobject.RiskStateSafe,
	}

	subRepo := &webhookSubRepo{byGID: map[string]*entity.Subscription{subGID: victimSub}}
	// The webhook arrives for a DIFFERENT Shopify app, which maps to its own
	// app record — not the one holding the subscription.
	appRepo := &webhookAppRepo{byPartnerAppID: map[string][]*entity.App{
		"gid://partners/App/999": {{ID: uuid.New(), PartnerAppID: "gid://partners/App/999"}},
	}}

	svc := NewWebhookService(subRepo, appRepo)

	payload, _ := json.Marshal(map[string]string{
		"admin_graphql_api_id": subGID,
		"status":               "CANCELLED",
	})

	err := svc.ProcessSubscriptionUpdate(context.Background(), WebhookEvent{
		Topic:     "app_subscriptions/update",
		AppID:     "gid://partners/App/999",
		Payload:   payload,
		Timestamp: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if victimSub.Status != "ACTIVE" {
		t.Errorf("status = %q, want it untouched — another app's webhook cancelled it", victimSub.Status)
	}
	if victimSub.RiskState != valueobject.RiskStateSafe {
		t.Errorf("riskState = %v, want it untouched", victimSub.RiskState)
	}
	if len(subRepo.upserts) != 0 {
		t.Errorf("%d writes to another app's subscription", len(subRepo.upserts))
	}
}

// The ordinary path must keep working: same GID, and the webhook's app GID does
// map to the app that owns it.
func TestProcessSubscriptionUpdate_AppliesToItsOwnApp(t *testing.T) {
	appID := uuid.New()
	subGID := "gid://shopify/AppSubscription/2"
	partnerAppGID := "gid://partners/App/123"

	sub := &entity.Subscription{
		ID:         uuid.New(),
		AppID:      appID,
		ShopifyGID: subGID,
		Status:     "ACTIVE",
		RiskState:  valueobject.RiskStateSafe,
	}

	subRepo := &webhookSubRepo{byGID: map[string]*entity.Subscription{subGID: sub}}
	appRepo := &webhookAppRepo{byPartnerAppID: map[string][]*entity.App{
		partnerAppGID: {{ID: appID, PartnerAppID: partnerAppGID}},
	}}

	svc := NewWebhookService(subRepo, appRepo)

	payload, _ := json.Marshal(map[string]string{
		"admin_graphql_api_id": subGID,
		"status":               "CANCELLED",
	})

	if err := svc.ProcessSubscriptionUpdate(context.Background(), WebhookEvent{
		Topic:   "app_subscriptions/update",
		AppID:   partnerAppGID,
		Payload: payload,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if sub.Status != "CANCELLED" {
		t.Errorf("status = %q, want CANCELLED", sub.Status)
	}
	if len(subRepo.upserts) != 1 {
		t.Errorf("%d writes, want 1", len(subRepo.upserts))
	}
}

var errNotFoundForTest = errNotFound{}

type errNotFound struct{}

func (errNotFound) Error() string { return "not found" }
