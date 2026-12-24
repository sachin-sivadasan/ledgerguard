package persistence

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

var ErrAppNotFound = errors.New("app not found")

type PostgresAppRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresAppRepository(pool *pgxpool.Pool) *PostgresAppRepository {
	return &PostgresAppRepository{pool: pool}
}

func (r *PostgresAppRepository) Create(ctx context.Context, app *entity.App) error {
	query := `
		INSERT INTO apps (id, partner_account_id, partner_app_id, name, tracking_enabled, revenue_share_tier, install_count, app_store_slug, is_demo, webhook_token_hash, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`

	_, err := r.pool.Exec(ctx, query,
		app.ID,
		app.PartnerAccountID,
		app.PartnerAppID,
		app.Name,
		app.TrackingEnabled,
		nilIfEmpty(string(app.RevenueShareTier)),
		app.InstallCount,
		app.AppStoreSlug,
		app.IsDemo,
		// NULL, not '', when there is no token. The unique index is partial
		// (WHERE webhook_token_hash IS NOT NULL) precisely so that every
		// token-less app can coexist — but an empty STRING is a value, so two
		// of them would collide and the second app could not be created at all.
		nilIfEmpty(app.WebhookTokenHash),
		app.CreatedAt,
		app.UpdatedAt,
	)

	return err
}

func (r *PostgresAppRepository) FindByID(ctx context.Context, id uuid.UUID) (*entity.App, error) {
	query := `
		SELECT id, partner_account_id, partner_app_id, name, tracking_enabled,
		       COALESCE(revenue_share_tier, ''), COALESCE(install_count, 0),
		       COALESCE(app_store_slug, ''), COALESCE(is_demo, FALSE),
		       COALESCE(webhook_token_hash, ''),
		       created_at, COALESCE(updated_at, created_at)
		FROM apps
		WHERE id = $1
	`

	var app entity.App
	var tierStr string
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&app.ID,
		&app.PartnerAccountID,
		&app.PartnerAppID,
		&app.Name,
		&app.TrackingEnabled,
		&tierStr,
		&app.InstallCount,
		&app.AppStoreSlug,
		&app.IsDemo,
		&app.WebhookTokenHash,
		&app.CreatedAt,
		&app.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAppNotFound
		}
		return nil, err
	}

	app.RevenueShareTier = valueobject.ParseRevenueShareTier(tierStr)
	return &app, nil
}

func (r *PostgresAppRepository) FindByPartnerAccountID(ctx context.Context, partnerAccountID uuid.UUID) ([]*entity.App, error) {
	query := `
		SELECT id, partner_account_id, partner_app_id, name, tracking_enabled,
		       COALESCE(revenue_share_tier, ''), COALESCE(install_count, 0),
		       COALESCE(app_store_slug, ''), COALESCE(is_demo, FALSE),
		       COALESCE(webhook_token_hash, ''),
		       created_at, COALESCE(updated_at, created_at)
		FROM apps
		WHERE partner_account_id = $1
		ORDER BY name
	`

	rows, err := r.pool.Query(ctx, query, partnerAccountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var apps []*entity.App
	for rows.Next() {
		var app entity.App
		var tierStr string
		err := rows.Scan(
			&app.ID,
			&app.PartnerAccountID,
			&app.PartnerAppID,
			&app.Name,
			&app.TrackingEnabled,
			&tierStr,
			&app.InstallCount,
			&app.AppStoreSlug,
			&app.IsDemo,
			&app.WebhookTokenHash,
			&app.CreatedAt,
			&app.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		app.RevenueShareTier = valueobject.ParseRevenueShareTier(tierStr)
		apps = append(apps, &app)
	}

	return apps, rows.Err()
}

func (r *PostgresAppRepository) FindByPartnerAppID(ctx context.Context, partnerAccountID uuid.UUID, partnerAppID string) (*entity.App, error) {
	query := `
		SELECT id, partner_account_id, partner_app_id, name, tracking_enabled,
		       COALESCE(revenue_share_tier, ''), COALESCE(install_count, 0),
		       COALESCE(app_store_slug, ''), COALESCE(is_demo, FALSE),
		       COALESCE(webhook_token_hash, ''),
		       created_at, COALESCE(updated_at, created_at)
		FROM apps
		WHERE partner_account_id = $1 AND partner_app_id = $2
	`

	var app entity.App
	var tierStr string
	err := r.pool.QueryRow(ctx, query, partnerAccountID, partnerAppID).Scan(
		&app.ID,
		&app.PartnerAccountID,
		&app.PartnerAppID,
		&app.Name,
		&app.TrackingEnabled,
		&tierStr,
		&app.InstallCount,
		&app.AppStoreSlug,
		&app.IsDemo,
		&app.WebhookTokenHash,
		&app.CreatedAt,
		&app.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAppNotFound
		}
		return nil, err
	}

	app.RevenueShareTier = valueobject.ParseRevenueShareTier(tierStr)
	return &app, nil
}

func (r *PostgresAppRepository) Update(ctx context.Context, app *entity.App) error {
	query := `
		UPDATE apps
		SET name = $2, tracking_enabled = $3, revenue_share_tier = $4, install_count = $5, app_store_slug = $6, updated_at = $7
		WHERE id = $1
	`
	// webhook_token_hash is deliberately NOT in that SET list. A generic Update
	// carrying a zero-valued field would silently revoke an app's webhook token
	// — the token is unrecoverable, so the developer would have to re-paste a
	// new URL into the Partner Dashboard with nothing explaining why. Minting
	// and clearing go through SetWebhookTokenHash, which says what it does.

	result, err := r.pool.Exec(ctx, query,
		app.ID,
		app.Name,
		app.TrackingEnabled,
		string(app.RevenueShareTier),
		app.InstallCount,
		app.AppStoreSlug,
		app.UpdatedAt,
	)
	if err != nil {
		return err
	}

	if result.RowsAffected() == 0 {
		return ErrAppNotFound
	}

	return nil
}

// UpdateInstallCount sets only install_count (+ updated_at), leaving every other
// column untouched — so a sync's install-count refresh can't clobber a user-set
// app_store_slug / revenue_share_tier via a stale full-row Update.
func (r *PostgresAppRepository) UpdateInstallCount(ctx context.Context, appID uuid.UUID, count int) error {
	result, err := r.pool.Exec(ctx,
		`UPDATE apps SET install_count = $2, updated_at = NOW() WHERE id = $1`,
		appID, count,
	)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrAppNotFound
	}
	return nil
}

func (r *PostgresAppRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `DELETE FROM apps WHERE id = $1`

	result, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return err
	}

	if result.RowsAffected() == 0 {
		return ErrAppNotFound
	}

	return nil
}

// FindAllByPartnerAppID finds all apps matching a partner app ID across all accounts
// Used for webhook processing where we only have the Shopify app GID
func (r *PostgresAppRepository) FindAllByPartnerAppID(ctx context.Context, partnerAppID string) ([]*entity.App, error) {
	query := `
		SELECT id, partner_account_id, partner_app_id, name, tracking_enabled,
		       COALESCE(revenue_share_tier, ''), COALESCE(install_count, 0),
		       COALESCE(app_store_slug, ''), COALESCE(is_demo, FALSE),
		       COALESCE(webhook_token_hash, ''),
		       created_at, COALESCE(updated_at, created_at)
		FROM apps
		WHERE partner_app_id = $1
		ORDER BY name
	`

	rows, err := r.pool.Query(ctx, query, partnerAppID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var apps []*entity.App
	for rows.Next() {
		var app entity.App
		var tierStr string
		err := rows.Scan(
			&app.ID,
			&app.PartnerAccountID,
			&app.PartnerAppID,
			&app.Name,
			&app.TrackingEnabled,
			&tierStr,
			&app.InstallCount,
			&app.AppStoreSlug,
			&app.IsDemo,
			&app.WebhookTokenHash,
			&app.CreatedAt,
			&app.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		app.RevenueShareTier = valueobject.ParseRevenueShareTier(tierStr)
		apps = append(apps, &app)
	}

	return apps, rows.Err()
}

// FindByWebhookTokenHash resolves the app a webhook delivery URL names (F74).
//
// This is the whole of webhook identity AND authentication: the token in the
// URL is hashed and looked up here, so a caller who does not hold a minted
// token resolves to no app and the request is refused.
//
// LIMIT 1 despite the partial unique index on webhook_token_hash. The index
// already makes a duplicate impossible, so this is belt-and-braces — and
// TestEverySingleRowFinderIsDeterministic requires every single-row finder on a
// repository to order or limit, having been written after F73 shipped guards
// for two of three finders and left the third unordered.
//
// An empty hash never reaches here: HashWebhookToken returns "" for an absent
// token and the caller refuses before querying. Guarded below regardless,
// because a ” lookup against COALESCE(webhook_token_hash, ”) in the SELECT
// list would match every token-less app.
func (r *PostgresAppRepository) FindByWebhookTokenHash(ctx context.Context, tokenHash string) (*entity.App, error) {
	if tokenHash == "" {
		return nil, ErrAppNotFound
	}

	query := `
		SELECT id, partner_account_id, partner_app_id, name, tracking_enabled,
		       COALESCE(revenue_share_tier, ''), COALESCE(install_count, 0),
		       COALESCE(app_store_slug, ''), COALESCE(is_demo, FALSE),
		       COALESCE(webhook_token_hash, ''),
		       created_at, COALESCE(updated_at, created_at)
		FROM apps
		WHERE webhook_token_hash = $1
		LIMIT 1
	`

	var app entity.App
	var tierStr string
	err := r.pool.QueryRow(ctx, query, tokenHash).Scan(
		&app.ID,
		&app.PartnerAccountID,
		&app.PartnerAppID,
		&app.Name,
		&app.TrackingEnabled,
		&tierStr,
		&app.InstallCount,
		&app.AppStoreSlug,
		&app.IsDemo,
		&app.WebhookTokenHash,
		&app.CreatedAt,
		&app.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAppNotFound
		}
		return nil, err
	}
	app.RevenueShareTier = valueobject.ParseRevenueShareTier(tierStr)
	return &app, nil
}

// SetWebhookTokenHash persists a minted (or cleared) webhook token hash.
//
// Separate from Update, which deliberately omits the column: a generic update
// carrying a zero-valued field would silently revoke a token that cannot be
// recovered, leaving the developer's Partner Dashboard URL dead with nothing
// saying why. Clearing is possible here and is explicit about it.
func (r *PostgresAppRepository) SetWebhookTokenHash(ctx context.Context, appID uuid.UUID, tokenHash string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE apps SET webhook_token_hash = $2, updated_at = NOW() WHERE id = $1`,
		appID, nilIfEmpty(tokenHash))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrAppNotFound
	}
	return nil
}
