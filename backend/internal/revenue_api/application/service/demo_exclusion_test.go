package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	domainentity "github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	reventity "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/domain/entity"
)

// The Revenue API is the PUBLIC surface: a paying consumer integrates against it
// and reconciles its figures against their own books. Seeded demo stores reaching
// it is worse than the fabrication Stage A deleted, because an API consumer has
// no screen to notice them on.
//
// The demo app's rows can reach api_subscription_status: POST
// /api/v1/sync/{appID} and POST /api/v1/admin/apps/{appID}/rebuild-read-model
// both call ReadModelBuilder.RebuildForApp for one app, so "the seeder never
// writes the read model" is not a durable guarantee. The exclusion has to be in
// the read path as well.
func demoExclusionFixture(t *testing.T) (*SubscriptionStatusService, *UsageStatusService, uuid.UUID, uuid.UUID) {
	t.Helper()

	userID, partnerAccountID := uuid.New(), uuid.New()
	real := &domainentity.App{ID: uuid.New(), PartnerAccountID: partnerAccountID, Name: "Real App"}
	demo := &domainentity.App{ID: uuid.New(), PartnerAccountID: partnerAccountID, Name: "[DEMO] Sample App", IsDemo: true}

	statusRepo := &mockStatusRepo{byGID: map[string]*reventity.SubscriptionStatus{
		"gid-real": {ID: uuid.New(), ShopifyGID: "gid-real", AppID: real.ID, MyshopifyDomain: "real.myshopify.com"},
		"gid-demo": {ID: uuid.New(), ShopifyGID: "gid-demo", AppID: demo.ID, MyshopifyDomain: "aurora-threads.demo.myshopify.com"},
	}}
	appRepo := &mockAppRepo{
		byID:      map[uuid.UUID]*domainentity.App{real.ID: real, demo.ID: demo},
		byPartner: map[uuid.UUID][]*domainentity.App{partnerAccountID: {real, demo}},
	}
	partnerRepo := &mockPartnerRepo{byUser: map[uuid.UUID]*domainentity.PartnerAccount{
		userID: {ID: partnerAccountID},
	}}

	subSvc := NewSubscriptionStatusService(statusRepo, appRepo, partnerRepo)
	usageSvc := NewUsageStatusService(&mockUsageRepoForDemo{}, statusRepo, appRepo, partnerRepo)
	return subSvc, usageSvc, userID, demo.ID
}

func TestSubscriptionStatus_DemoStoresAreNotServedByThePublicAPI(t *testing.T) {
	svc, _, userID, demoAppID := demoExclusionFixture(t)
	ctx := context.Background()

	// A demo store's GID must not resolve. ErrAppAccessDenied rather than
	// ErrSubscriptionNotFound: the 404-instead-of-403 convention exists so a
	// caller cannot confirm ANOTHER org's app exists, and here the caller owns the
	// demo app, so there is nothing to conceal and the accurate answer is better.
	if _, err := svc.GetByShopifyGID(ctx, userID, "gid-demo"); !errors.Is(err, ErrAppAccessDenied) {
		t.Errorf("a demo store resolved through the public API: %v", err)
	}
	// The caller's real store still resolves — otherwise this passes for the wrong reason.
	if _, err := svc.GetByShopifyGID(ctx, userID, "gid-real"); err != nil {
		t.Fatalf("the caller's real store stopped resolving: %v", err)
	}

	// And the demo app is not in the caller's app set at all.
	appIDs, err := svc.getUserApps(ctx, userID)
	if err != nil {
		t.Fatalf("getUserApps: %v", err)
	}
	for _, id := range appIDs {
		if id == demoAppID {
			t.Error("the demo app is in the public API's app set")
		}
	}
	if len(appIDs) != 1 {
		t.Errorf("app set has %d entries, want 1 (the real app)", len(appIDs))
	}
}

func TestUsageStatus_DemoAppIsNotInTheCallersAppSet(t *testing.T) {
	_, svc, userID, demoAppID := demoExclusionFixture(t)

	appIDs, err := svc.getUserApps(context.Background(), userID)
	if err != nil {
		t.Fatalf("getUserApps: %v", err)
	}
	for _, id := range appIDs {
		if id == demoAppID {
			t.Error("the demo app is in the usage API's app set")
		}
	}
	if len(appIDs) != 1 {
		t.Errorf("app set has %d entries, want 1 (the real app)", len(appIDs))
	}
}

type mockUsageRepoForDemo struct{}

func (m *mockUsageRepoForDemo) Upsert(context.Context, *reventity.UsageStatus) error { return nil }
func (m *mockUsageRepoForDemo) UpsertBatch(context.Context, []*reventity.UsageStatus) error {
	return nil
}

func (m *mockUsageRepoForDemo) GetByShopifyGID(context.Context, string) (*reventity.UsageStatus, error) {
	return nil, errors.New("not found")
}

func (m *mockUsageRepoForDemo) GetByShopifyGIDs(context.Context, []string) ([]*reventity.UsageStatus, error) {
	return nil, nil
}

func (m *mockUsageRepoForDemo) GetBySubscriptionID(context.Context, uuid.UUID) ([]*reventity.UsageStatus, error) {
	return nil, nil
}

func (m *mockUsageRepoForDemo) GetBySubscriptionShopifyGID(context.Context, string) ([]*reventity.UsageStatus, error) {
	return nil, nil
}

func (m *mockUsageRepoForDemo) GetUnbilledBySubscriptionID(context.Context, uuid.UUID) ([]*reventity.UsageStatus, error) {
	return nil, nil
}

func (m *mockUsageRepoForDemo) DeleteBySubscriptionID(context.Context, uuid.UUID) error { return nil }
