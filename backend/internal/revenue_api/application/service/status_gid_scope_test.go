package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	domainentity "github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	reventity "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/domain/entity"
)

// shopify_gid is unique only PER APP since migration 000045, so the same GID
// can legally exist under two apps. GetByShopifyGID was a single-row QueryRow
// with no ORDER BY and no LIMIT, and the access check then ran against
// whichever row came back — so a caller owning one of the two apps was served
// or denied by row order (F83).
//
// The fixture puts the OTHER org's row first, which is the arrangement that
// made the old code answer wrongly.
func TestGetByShopifyGID_SharedGIDResolvesToTheOwnedApp(t *testing.T) {
	userA, paA, paB := uuid.New(), uuid.New(), uuid.New()
	appA := &domainentity.App{ID: uuid.New(), PartnerAccountID: paA}
	appB := &domainentity.App{ID: uuid.New(), PartnerAccountID: paB}

	const shared = "gid://shopify/AppSubscription/SHARED"
	statusRepo := &mockStatusRepo{
		byGIDPerApp: map[string][]*reventity.SubscriptionStatus{
			shared: {
				{ID: uuid.New(), ShopifyGID: shared, AppID: appB.ID, MyshopifyDomain: "theirs.myshopify.com"},
				{ID: uuid.New(), ShopifyGID: shared, AppID: appA.ID, MyshopifyDomain: "mine.myshopify.com"},
			},
		},
	}
	appRepo := &mockAppRepo{
		byID:      map[uuid.UUID]*domainentity.App{appA.ID: appA, appB.ID: appB},
		byPartner: map[uuid.UUID][]*domainentity.App{paA: {appA}, paB: {appB}},
	}
	partnerRepo := &mockPartnerRepo{byUser: map[uuid.UUID]*domainentity.PartnerAccount{userA: {ID: paA}}}
	svc := NewSubscriptionStatusService(statusRepo, appRepo, partnerRepo)

	got, err := svc.GetByShopifyGID(context.Background(), userA, shared)
	if err != nil {
		t.Fatalf("the owned row was not returned: %v", err)
	}
	if got.AppID != appA.ID {
		t.Errorf("resolved to app %s (%s), want the caller's own app %s — served by row order",
			got.AppID, got.MyshopifyDomain, appA.ID)
	}
	if statusRepo.scopedLookups == 0 {
		t.Error("the scoped lookup was never used; the unscoped one cannot be deterministic")
	}
}

// A GID that exists only under another org's app must read as absent, not as
// a refusal — a refusal confirms it exists. The batch sibling already answers
// not_found for this case.
func TestGetByShopifyGID_OtherOrgReadsAsAbsent(t *testing.T) {
	f := newIsoFixture()

	got, err := f.svc.GetByShopifyGID(context.Background(), f.userA, "gidB")

	if !errors.Is(err, ErrSubscriptionNotFound) {
		t.Errorf("err = %v, want ErrSubscriptionNotFound — ErrAppAccessDenied confirms the GID exists elsewhere", err)
	}
	if got != nil {
		t.Error("data leaked on a cross-org lookup")
	}
}
