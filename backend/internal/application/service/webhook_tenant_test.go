package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
)

type webhookSubRepo struct {
	byGID       map[string]*entity.Subscription
	byDomain    map[string]*entity.Subscription
	byAppDomain map[string]*entity.Subscription
	upserts     []*entity.Subscription
	findErr     error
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
	if r.findErr != nil {
		return nil, r.findErr
	}
	if s, ok := r.byGID[gid]; ok {
		return s, nil
	}
	return nil, persistence.ErrSubscriptionNotFound
}

// byAppDomain lets a test hold two subscriptions for the SAME shop under
// DIFFERENT apps, which is what proves an uninstall touches only the app its
// token named.
func (r *webhookSubRepo) FindByAppIDAndDomain(_ context.Context, appID uuid.UUID, domain string) (*entity.Subscription, error) {
	if s, ok := r.byAppDomain[appID.String()+"|"+domain]; ok {
		return s, nil
	}
	if s, ok := r.byDomain[domain]; ok {
		return s, nil
	}
	return nil, persistence.ErrSubscriptionNotFound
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
	byID           map[uuid.UUID]*entity.App
}

func (r *webhookAppRepo) Create(context.Context, *entity.App) error { return nil }
func (r *webhookAppRepo) FindByID(_ context.Context, id uuid.UUID) (*entity.App, error) {
	if a, ok := r.byID[id]; ok {
		return a, nil
	}
	return nil, persistence.ErrAppNotFound
}

// Returns every app the stub knows, rather than nil.
//
// nil made a whole class of mutation inert: any bug that reached for "all the
// apps" instead of the one the token named resolved to an empty slice here and
// the test passed. A stub that returns nothing cannot distinguish code that
// asks for nothing from code that asks for everything.
func (r *webhookAppRepo) FindByPartnerAccountID(context.Context, uuid.UUID) ([]*entity.App, error) {
	var all []*entity.App
	for _, a := range r.byID {
		all = append(all, a)
	}
	return all, nil
}
func (r *webhookAppRepo) FindByPartnerAppID(context.Context, uuid.UUID, string) (*entity.App, error) {
	return nil, persistence.ErrAppNotFound
}
func (r *webhookAppRepo) FindAllByPartnerAppID(_ context.Context, gid string) ([]*entity.App, error) {
	return r.byPartnerAppID[gid], nil
}
func (r *webhookAppRepo) UpdateInstallCount(context.Context, uuid.UUID, int) error { return nil }
func (r *webhookAppRepo) Update(context.Context, *entity.App) error                { return nil }
func (r *webhookAppRepo) Delete(context.Context, uuid.UUID) error                  { return nil }

// Scope is the SHOP DOMAIN: a Shopify webhook as received here carries no app
// identity at all (see F74), so the shop the event is about is the only scope
// available. The HTTP-level tests that prove the handler actually supplies it
// live in internal/interfaces/http/handler/webhook_tenant_test.go — an earlier
// version of this fix scoped on event.AppID, which the handlers populate from a
// per-delivery UUID, and a test that built the event by hand could not see it.
func TestSubscriptionForEvent_RejectsAnotherShopsSubscription(t *testing.T) {
	subGID := "gid://shopify/AppSubscription/1"
	victim := &entity.Subscription{
		ID:              uuid.New(),
		AppID:           uuid.New(),
		ShopifyGID:      subGID,
		MyshopifyDomain: "victim.myshopify.com",
		Status:          "ACTIVE",
		RiskState:       valueobject.RiskStateSafe,
	}
	subRepo := &webhookSubRepo{byGID: map[string]*entity.Subscription{subGID: victim}}
	svc := NewWebhookService(subRepo, &webhookAppRepo{})

	body, _ := json.Marshal(map[string]string{"admin_graphql_api_id": subGID, "status": "CANCELLED"})
	if err := svc.ProcessSubscriptionUpdate(context.Background(), WebhookEvent{
		Topic:   "app_subscriptions/update",
		ShopID:  "someone-else.myshopify.com",
		Payload: body,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if victim.Status != "ACTIVE" || victim.RiskState != valueobject.RiskStateSafe {
		t.Errorf("another shop's subscription was mutated: status=%q risk=%v", victim.Status, victim.RiskState)
	}
	if len(subRepo.upserts) != 0 {
		t.Errorf("%d writes to another shop's subscription", len(subRepo.upserts))
	}
}

// A dependency failure must not look like an absent subscription.
func TestSubscriptionUpdate_SurfacesLookupFailure(t *testing.T) {
	subRepo := &webhookSubRepo{byGID: map[string]*entity.Subscription{}, findErr: errors.New("dial tcp: connection refused")}
	svc := NewWebhookService(subRepo, &webhookAppRepo{})

	body, _ := json.Marshal(map[string]string{"admin_graphql_api_id": "gid://shopify/AppSubscription/5", "status": "ACTIVE"})
	err := svc.ProcessSubscriptionUpdate(context.Background(), WebhookEvent{
		Topic:   "app_subscriptions/update",
		ShopID:  "mine.myshopify.com",
		Payload: body,
	})
	if !errors.Is(err, errWebhookLookupFailed) {
		t.Errorf("err = %v, want errWebhookLookupFailed", err)
	}
}

// Webhook identity (F74) is not exercised by these tests; a token never resolves
// and nothing mints one, which is the production default.
func (m *webhookAppRepo) FindByWebhookTokenHash(context.Context, string) (*entity.App, error) {
	return nil, persistence.ErrAppNotFound
}
func (m *webhookAppRepo) SetWebhookTokenHash(context.Context, uuid.UUID, string) error { return nil }
