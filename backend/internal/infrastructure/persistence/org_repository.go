package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

var ErrOrgNotFound = errors.New("organization not found")

type PostgresOrganizationRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresOrganizationRepository(pool *pgxpool.Pool) *PostgresOrganizationRepository {
	return &PostgresOrganizationRepository{pool: pool}
}

func (r *PostgresOrganizationRepository) Create(ctx context.Context, org *entity.Organization) error {
	query := `
		INSERT INTO organizations (
			id, name, slug, plan_tier, webhook_url, webhook_secret,
			sso_provider, sso_config, created_by, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`
	_, err := r.pool.Exec(ctx, query,
		org.ID,
		org.Name,
		nilIfEmpty(org.Slug),
		string(org.PlanTier),
		nilIfEmpty(org.WebhookURL),
		nilIfEmpty(org.WebhookSecret),
		nilIfEmpty(org.SSOProvider),
		nullableJSON(org.SSOConfig),
		org.CreatedBy,
		org.CreatedAt,
		org.UpdatedAt,
	)
	return err
}

// CreateWithOwner inserts the organization and its owning member in one
// transaction. CreateOrganization used to issue the two writes independently, so
// a failure in between left an org with no members — and migration 000042's
// repair keys on a missing membership row, which is exactly what that orphan
// looks like, so it would create a second org for the same user.
func (r *PostgresOrganizationRepository) CreateWithOwner(ctx context.Context, org *entity.Organization, member *entity.OrgMember) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after a successful Commit

	if _, err := tx.Exec(ctx, `
		INSERT INTO organizations (
			id, name, slug, plan_tier, webhook_url, webhook_secret,
			sso_provider, sso_config, created_by, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`,
		org.ID,
		org.Name,
		nilIfEmpty(org.Slug),
		string(org.PlanTier),
		nilIfEmpty(org.WebhookURL),
		nilIfEmpty(org.WebhookSecret),
		nilIfEmpty(org.SSOProvider),
		nullableJSON(org.SSOConfig),
		org.CreatedBy,
		org.CreatedAt,
		org.UpdatedAt,
	); err != nil {
		return fmt.Errorf("insert organization: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO org_members (
			id, org_id, user_id, role, status, notification_prefs,
			invited_by, suspended_by, suspended_at, joined_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`,
		member.ID,
		member.OrgID,
		member.UserID,
		string(member.Role),
		string(member.Status),
		nullableJSON(member.NotificationPrefs),
		member.InvitedBy,
		member.SuspendedBy,
		member.SuspendedAt,
		member.JoinedAt,
	); err != nil {
		return fmt.Errorf("insert owning member: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit organization: %w", err)
	}
	return nil
}

func (r *PostgresOrganizationRepository) FindByID(ctx context.Context, id uuid.UUID) (*entity.Organization, error) {
	query := `
		SELECT id, name, COALESCE(slug, ''), plan_tier,
			COALESCE(webhook_url, ''), COALESCE(webhook_secret, ''),
			COALESCE(sso_provider, ''), sso_config,
			created_by, created_at, updated_at
		FROM organizations
		WHERE id = $1
	`
	return r.scanOrg(r.pool.QueryRow(ctx, query, id))
}

func (r *PostgresOrganizationRepository) FindBySlug(ctx context.Context, slug string) (*entity.Organization, error) {
	query := `
		SELECT id, name, COALESCE(slug, ''), plan_tier,
			COALESCE(webhook_url, ''), COALESCE(webhook_secret, ''),
			COALESCE(sso_provider, ''), sso_config,
			created_by, created_at, updated_at
		FROM organizations
		WHERE slug = $1
	`
	return r.scanOrg(r.pool.QueryRow(ctx, query, slug))
}

func (r *PostgresOrganizationRepository) Update(ctx context.Context, org *entity.Organization) error {
	query := `
		UPDATE organizations
		SET name = $2, slug = $3, plan_tier = $4, webhook_url = $5, webhook_secret = $6,
			sso_provider = $7, sso_config = $8, updated_at = $9
		WHERE id = $1
	`
	result, err := r.pool.Exec(ctx, query,
		org.ID,
		org.Name,
		nilIfEmpty(org.Slug),
		string(org.PlanTier),
		nilIfEmpty(org.WebhookURL),
		nilIfEmpty(org.WebhookSecret),
		nilIfEmpty(org.SSOProvider),
		nullableJSON(org.SSOConfig),
		org.UpdatedAt,
	)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrOrgNotFound
	}
	return nil
}

// UpdatePlanTier writes plan_tier with a single targeted UPDATE (not a
// FindByID-then-Update), mirroring PostgresUserRepository.UpdatePlanTier —
// see that method's comment for why a read-mutate-write-whole-row shape would
// race a concurrent Update() of the org's other columns.
func (r *PostgresOrganizationRepository) UpdatePlanTier(ctx context.Context, id uuid.UUID, tier valueobject.PlanTier) (valueobject.PlanTier, error) {
	query := `
		UPDATE organizations AS o
		SET plan_tier = $2, updated_at = NOW()
		FROM (SELECT plan_tier FROM organizations WHERE id = $1) AS prev
		WHERE o.id = $1
		RETURNING prev.plan_tier
	`

	var previous string
	err := r.pool.QueryRow(ctx, query, id, string(tier)).Scan(&previous)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrOrgNotFound
		}
		return "", err
	}

	return valueobject.PlanTier(previous), nil
}

func (r *PostgresOrganizationRepository) Delete(ctx context.Context, id uuid.UUID) error {
	result, err := r.pool.Exec(ctx, `DELETE FROM organizations WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrOrgNotFound
	}
	return nil
}

func (r *PostgresOrganizationRepository) scanOrg(row pgx.Row) (*entity.Organization, error) {
	var org entity.Organization
	var planTier string
	var ssoConfig []byte

	err := row.Scan(
		&org.ID,
		&org.Name,
		&org.Slug,
		&planTier,
		&org.WebhookURL,
		&org.WebhookSecret,
		&org.SSOProvider,
		&ssoConfig,
		&org.CreatedBy,
		&org.CreatedAt,
		&org.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrOrgNotFound
		}
		return nil, err
	}

	org.PlanTier = valueobject.PlanTier(planTier)
	if ssoConfig != nil {
		org.SSOConfig = json.RawMessage(ssoConfig)
	}

	return &org, nil
}

// nilIfEmpty returns nil for empty strings, the pointer otherwise.
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// nullableJSON returns nil for nil/empty JSON, the raw bytes otherwise.
func nullableJSON(data json.RawMessage) []byte {
	if len(data) == 0 {
		return nil
	}
	return []byte(data)
}
