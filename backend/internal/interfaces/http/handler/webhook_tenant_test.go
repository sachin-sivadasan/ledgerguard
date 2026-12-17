package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
)

// These tests exist because the first version of the webhook tenancy fix scoped
// on event.AppID, which THIS handler populates from X-Shopify-Webhook-Id — a
// per-delivery UUID. It matched nothing, so it would have silently dropped every
// subscription-update webhook. The service-level test passed, because it built
// the WebhookEvent by hand with a value no handler produces.
//
// The lesson is the test, not the fix: a check on a request-derived identifier
// has to be exercised through the thing that derives it.

type webhookSubStub struct {
	mockSubscriptionRepo
	byGID   map[string]*entity.Subscription
	upserts int
}

func (s *webhookSubStub) FindByShopifyGID(_ context.Context, gid string) (*entity.Subscription, error) {
	if sub, ok := s.byGID[gid]; ok {
		return sub, nil
	}
	return nil, persistence.ErrSubscriptionNotFound
}

func (s *webhookSubStub) Upsert(_ context.Context, sub *entity.Subscription) error {
	s.upserts++
	return nil
}

func postSubscriptionUpdate(t *testing.T, svc *service.WebhookService, shopDomain, subGID, status string) {
	t.Helper()

	body := []byte(`{"admin_graphql_api_id":"` + subGID + `","status":"` + status + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/webhooks/shopify/subscription-update", bytes.NewReader(body))
	req.Header.Set("X-Shopify-Topic", "app_subscriptions/update")
	// Exactly what Shopify sends — note the webhook id is per delivery.
	req.Header.Set("X-Shopify-Webhook-Id", uuid.NewString())
	if shopDomain != "" {
		req.Header.Set("X-Shopify-Shop-Domain", shopDomain)
	}

	NewWebhookHandler(svc).HandleSubscriptionUpdate(httptest.NewRecorder(), req)
}

func webhookFixture(t *testing.T, sub *entity.Subscription) (*service.WebhookService, *webhookSubStub) {
	t.Helper()
	subRepo := &webhookSubStub{byGID: map[string]*entity.Subscription{sub.ShopifyGID: sub}}
	return service.NewWebhookService(subRepo, &mockAppRepo{}), subRepo
}

func webhookSub(domain string) *entity.Subscription {
	return &entity.Subscription{
		ID:              uuid.New(),
		AppID:           uuid.New(),
		ShopifyGID:      "gid://shopify/AppSubscription/" + uuid.NewString(),
		MyshopifyDomain: domain,
		Status:          "ACTIVE",
		RiskState:       valueobject.RiskStateSafe,
	}
}

// The ordinary path, through the handler, with real headers. This is the test
// that fails if the scope is keyed on an identifier the handler never supplies.
func TestHandleSubscriptionUpdate_AppliesToItsOwnShop(t *testing.T) {
	sub := webhookSub("mine.myshopify.com")
	svc, subRepo := webhookFixture(t, sub)

	postSubscriptionUpdate(t, svc, "mine.myshopify.com", sub.ShopifyGID, "CANCELLED")

	if sub.Status != "CANCELLED" {
		t.Errorf("status = %q, want CANCELLED — a legitimate webhook was dropped", sub.Status)
	}
	if subRepo.upserts != 1 {
		t.Errorf("%d writes, want 1", subRepo.upserts)
	}
}

func TestHandleSubscriptionUpdate_IgnoresAnotherShopsSubscription(t *testing.T) {
	sub := webhookSub("victim.myshopify.com")
	svc, subRepo := webhookFixture(t, sub)

	postSubscriptionUpdate(t, svc, "someone-else.myshopify.com", sub.ShopifyGID, "CANCELLED")

	if sub.Status != "ACTIVE" || sub.RiskState != valueobject.RiskStateSafe {
		t.Errorf("another shop's subscription was mutated: status=%q risk=%v", sub.Status, sub.RiskState)
	}
	if subRepo.upserts != 0 {
		t.Errorf("%d writes to another shop's subscription", subRepo.upserts)
	}
}

func TestHandleSubscriptionUpdate_DomainMatchIgnoresCase(t *testing.T) {
	sub := webhookSub("Mine.MyShopify.com")
	svc, _ := webhookFixture(t, sub)

	postSubscriptionUpdate(t, svc, "mine.myshopify.com", sub.ShopifyGID, "CANCELLED")

	if sub.Status != "CANCELLED" {
		t.Errorf("status = %q — a casing difference rejected a legitimate webhook", sub.Status)
	}
}

// No shop domain means no scope at all, so it must not be applied blind.
func TestHandleSubscriptionUpdate_NoShopDomainIsNotApplied(t *testing.T) {
	sub := webhookSub("mine.myshopify.com")
	svc, subRepo := webhookFixture(t, sub)

	postSubscriptionUpdate(t, svc, "", sub.ShopifyGID, "CANCELLED")

	if sub.Status != "ACTIVE" {
		t.Errorf("status = %q, want it untouched for an unscopeable webhook", sub.Status)
	}
	if subRepo.upserts != 0 {
		t.Errorf("%d writes for an unscopeable webhook", subRepo.upserts)
	}
}
