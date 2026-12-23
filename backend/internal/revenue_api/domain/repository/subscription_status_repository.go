package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/domain/entity"
)

// SubscriptionStatusRepository defines the interface for subscription status persistence (CQRS read model)
type SubscriptionStatusRepository interface {
	// Upsert creates or updates a subscription status
	Upsert(ctx context.Context, status *entity.SubscriptionStatus) error

	// UpsertBatch creates or updates multiple subscription statuses
	UpsertBatch(ctx context.Context, statuses []*entity.SubscriptionStatus) error

	// GetByShopifyGID retrieves a subscription status by Shopify GID
	GetByShopifyGID(ctx context.Context, shopifyGID string) (*entity.SubscriptionStatus, error)

	// GetByShopifyGIDForApps is GetByShopifyGID scoped to a set of apps.
	//
	// shopify_gid is unique only PER APP since migration 000045, and the
	// unscoped version is a single-row QueryRow with no ORDER BY and no
	// LIMIT. With the same GID under two apps, a caller owning one of them
	// was served or denied by row order (F83). The batch sibling already
	// filters by the caller's apps; this gives the single-GID path the same
	// guarantee.
	GetByShopifyGIDForApps(ctx context.Context, shopifyGID string, appIDs []uuid.UUID) (*entity.SubscriptionStatus, error)

	// GetByShopifyGIDs retrieves multiple subscription statuses by Shopify GIDs
	GetByShopifyGIDs(ctx context.Context, shopifyGIDs []string) ([]*entity.SubscriptionStatus, error)

	// GetByDomain retrieves a subscription status by myshopify domain
	GetByDomain(ctx context.Context, appID uuid.UUID, domain string) (*entity.SubscriptionStatus, error)

	// GetByDomains retrieves multiple subscription statuses by domains
	GetByDomains(ctx context.Context, appID uuid.UUID, domains []string) ([]*entity.SubscriptionStatus, error)

	// GetByAppID retrieves all subscription statuses for an app
	GetByAppID(ctx context.Context, appID uuid.UUID) ([]*entity.SubscriptionStatus, error)

	// GetByAppIDAndRiskState retrieves subscription statuses filtered by risk state
	GetByAppIDAndRiskState(ctx context.Context, appID uuid.UUID, riskState valueobject.RiskState) ([]*entity.SubscriptionStatus, error)

	// DeleteByAppID deletes all subscription statuses for an app (for rebuild)
	DeleteByAppID(ctx context.Context, appID uuid.UUID) error

	// DeleteStaleByAppID removes this app's rows whose shopify_gid is not in
	// keepShopifyGIDs, returning how many it deleted.
	//
	// The read model is a MIRROR of the write model, and it only ever grew:
	// rebuildSubscriptionStatuses upserted and never pruned. Since ADR-054
	// made shopify_gid mutable, every plan change left a row under the retired
	// GID — and the table's only unique index is (app_id, shopify_gid) while
	// the domain is indexed non-uniquely, so two rows then share
	// (app_id, myshopify_domain) and two of the four read paths are wrong for
	// any store that has ever changed plan (F79).
	//
	// An empty keep-set deletes every row for the app, which is correct: no
	// subscriptions means no rows.
	DeleteStaleByAppID(ctx context.Context, appID uuid.UUID, keepShopifyGIDs []string) (int64, error)
}
