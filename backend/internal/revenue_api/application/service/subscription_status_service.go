package service

import (
	"context"
	"errors"

	"github.com/google/uuid"
	domainentity "github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/domain/entity"
	revrepo "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/domain/repository"
)

var (
	ErrSubscriptionNotFound = errors.New("subscription not found")
	ErrAppAccessDenied      = errors.New("access denied to this app")
)

// SubscriptionStatusService handles subscription status queries
type SubscriptionStatusService struct {
	statusRepo  revrepo.SubscriptionStatusRepository
	appRepo     repository.AppRepository
	partnerRepo repository.PartnerAccountRepository
}

// NewSubscriptionStatusService creates a new SubscriptionStatusService
func NewSubscriptionStatusService(
	statusRepo revrepo.SubscriptionStatusRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *SubscriptionStatusService {
	return &SubscriptionStatusService{
		statusRepo:  statusRepo,
		appRepo:     appRepo,
		partnerRepo: partnerRepo,
	}
}

// GetByShopifyGID retrieves a subscription status by Shopify GID
// Returns ErrAppAccessDenied if the user doesn't own the app
func (s *SubscriptionStatusService) GetByShopifyGID(ctx context.Context, userID uuid.UUID, shopifyGID string) (*entity.SubscriptionStatus, error) {
	// Resolve the caller's apps FIRST, then look the GID up within them.
	//
	// This used to fetch one row by GID and check access against whichever
	// row came back. shopify_gid is unique only per app (migration 000045),
	// and the query had no ORDER BY and no LIMIT — so with the same GID under
	// two apps, a caller owning one of them was served or denied by row
	// order. The batch sibling already does it this way (F83).
	// Scope the lookup to EVERY app the caller owns, demo included, then
	// decide. Two different answers are owed here, and both are deliberate:
	//
	//   - another org's app  → ErrSubscriptionNotFound. "Access denied" would
	//     confirm the GID exists in someone else's account; the batch sibling
	//     already answers not_found for exactly this.
	//   - the caller's own DEMO app → ErrAppAccessDenied. The caller owns it,
	//     so there is nothing to conceal and the accurate answer is better.
	//
	// Scoping first is what makes this deterministic. It used to fetch one row
	// by GID — no ORDER BY, no LIMIT, over a column unique only per app since
	// migration 000045 — and check access against whichever row came back, so
	// a GID held by two apps was served or denied by row order (F83).
	ownedIDs, err := s.getUserAppsIncludingDemo(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(ownedIDs) == 0 {
		return nil, ErrSubscriptionNotFound
	}

	status, err := s.statusRepo.GetByShopifyGIDForApps(ctx, shopifyGID, ownedIDs)
	if err != nil || status == nil {
		return nil, ErrSubscriptionNotFound
	}

	// Owned, but is it servable? The public Revenue API never serves demo data.
	servable, err := s.getUserApps(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, id := range servable {
		if id == status.AppID {
			return status, nil
		}
	}
	return nil, ErrAppAccessDenied
}

// GetByDomain retrieves a subscription status by myshopify domain
func (s *SubscriptionStatusService) GetByDomain(ctx context.Context, userID uuid.UUID, domain string) (*entity.SubscriptionStatus, error) {
	// First, we need to find which apps this user has access to
	apps, err := s.getUserApps(ctx, userID)
	if err != nil {
		return nil, err
	}

	// Try to find the subscription in any of the user's apps
	for _, appID := range apps {
		status, err := s.statusRepo.GetByDomain(ctx, appID, domain)
		if err == nil {
			return status, nil
		}
	}

	return nil, ErrSubscriptionNotFound
}

// GetByShopifyGIDs retrieves multiple subscription statuses by Shopify GIDs
func (s *SubscriptionStatusService) GetByShopifyGIDs(ctx context.Context, userID uuid.UUID, shopifyGIDs []string) (*entity.SubscriptionStatusBatchResponse, error) {
	if len(shopifyGIDs) == 0 {
		return &entity.SubscriptionStatusBatchResponse{
			Results:  []entity.SubscriptionStatusResponse{},
			NotFound: []string{},
		}, nil
	}

	// Get all statuses
	statuses, err := s.statusRepo.GetByShopifyGIDs(ctx, shopifyGIDs)
	if err != nil {
		return nil, err
	}

	// Get user's apps for access check
	userApps, err := s.getUserApps(ctx, userID)
	if err != nil {
		return nil, err
	}
	userAppSet := make(map[uuid.UUID]bool)
	for _, appID := range userApps {
		userAppSet[appID] = true
	}

	// Build response
	results := []entity.SubscriptionStatusResponse{}
	foundGIDs := make(map[string]bool)

	for _, status := range statuses {
		// Only include if user has access to this app
		if userAppSet[status.AppID] {
			results = append(results, status.ToResponse())
			foundGIDs[status.ShopifyGID] = true
		}
	}

	// Find not found GIDs
	notFound := []string{}
	for _, gid := range shopifyGIDs {
		if !foundGIDs[gid] {
			notFound = append(notFound, gid)
		}
	}

	return &entity.SubscriptionStatusBatchResponse{
		Results:  results,
		NotFound: notFound,
	}, nil
}

// getUserAppsIncludingDemo returns every app the user owns, demo included.
//
// getUserApps excludes the demo app because the public API must never serve
// its data. But a lookup needs the full set first, so that "your own demo
// app" can be answered differently from "another org's app" — see
// GetByShopifyGID (F83).
func (s *SubscriptionStatusService) getUserAppsIncludingDemo(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	partnerAccount, err := s.partnerRepo.FindByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	apps, err := s.appRepo.FindByPartnerAccountID(ctx, partnerAccount.ID)
	if err != nil {
		return nil, err
	}
	appIDs := make([]uuid.UUID, len(apps))
	for i, app := range apps {
		appIDs[i] = app.ID
	}
	return appIDs, nil
}

// getUserApps returns all app IDs the user has access to
func (s *SubscriptionStatusService) getUserApps(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	// Get partner account for user (currently single partner account per user)
	partnerAccount, err := s.partnerRepo.FindByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	// Get all apps for the partner account, MINUS any seeded demo app. This is
	// the PUBLIC Revenue API: a paying consumer integrates against it and
	// reconciles its figures against their own books, so sample stores reaching it
	// are worse than a wrong number on a screen — there is no screen to notice
	// them on. The demo app's rows CAN reach api_subscription_status, because
	// ReadModelBuilder.RebuildForApp runs per app from POST /sync/{appID} and from
	// the admin rebuild route, so "the seeder never writes the read model" is not
	// a guarantee this path may rest on.
	apps, err := s.appRepo.FindByPartnerAccountID(ctx, partnerAccount.ID)
	if err != nil {
		return nil, err
	}
	apps = domainentity.ExcludeDemoApps(apps)

	appIDs := make([]uuid.UUID, len(apps))
	for i, app := range apps {
		appIDs[i] = app.ID
	}

	return appIDs, nil
}

// verifyAppAccess was removed on 2026-12-24 (F83).
//
// It checked ownership AFTER a row had been fetched by GID. Both callers now
// resolve the caller's apps FIRST and scope the query to them, so the access
// check is structural — the query cannot return a row the caller does not own
// — rather than a judgement applied to whatever came back.
//
// Its demo-app guard is preserved at the call site in GetByShopifyGID: the
// lookup uses getUserAppsIncludingDemo and then checks the result against the
// demo-filtered set, so "your own demo app" is still ErrAppAccessDenied while
// another org's app is ErrSubscriptionNotFound.
//
// UsageStatusService still has its own verifyAppAccess, with live callers.
