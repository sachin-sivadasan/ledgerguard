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

var ErrPartnerAccountNotFound = errors.New("partner account not found")

type PostgresPartnerAccountRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresPartnerAccountRepository(pool *pgxpool.Pool) *PostgresPartnerAccountRepository {
	return &PostgresPartnerAccountRepository{pool: pool}
}

func (r *PostgresPartnerAccountRepository) Create(ctx context.Context, account *entity.PartnerAccount) error {
	query := `
		INSERT INTO partner_accounts (id, user_id, org_id, integration_type, name, partner_id, encrypted_access_token, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`

	_, err := r.pool.Exec(ctx, query,
		account.ID,
		account.UserID,
		account.OrgID,
		account.IntegrationType.String(),
		account.Name,
		account.PartnerID,
		account.EncryptedAccessToken,
		account.CreatedAt,
	)

	return err
}

func (r *PostgresPartnerAccountRepository) FindByID(ctx context.Context, id uuid.UUID) (*entity.PartnerAccount, error) {
	query := `
		SELECT id, user_id, org_id, integration_type, name, partner_id, encrypted_access_token, created_at
		FROM partner_accounts
		WHERE id = $1
	`

	return r.scanOne(ctx, query, id)
}

func (r *PostgresPartnerAccountRepository) FindByUserID(ctx context.Context, userID uuid.UUID) (*entity.PartnerAccount, error) {
	// ORDER BY + LIMIT, for the same reason as FindByOrgID and FindByPartnerID.
	//
	// user_id carries a plain, non-unique index (migrations/000002:12), so a
	// user with two partner accounts is representable. scanOne over an
	// unordered query then returns whichever row Postgres happened to produce
	// first, and that answer can change between two identical calls.
	//
	// This finder was MISSED when F73 was fixed: the other two were ordered and
	// this one was not, which is the harder half of the bug to see, because the
	// finding's title named the org path. It is a live path — handler/
	// app_lookup.go's resolvePartnerAccount fallback, both revenue_api status
	// services, and the notification scheduler — and every tenant check
	// downstream inherits whatever it returns.
	//
	// Oldest-first is deliberate and matches the siblings: the first account a
	// user connected is the stable choice, and it does not move when they
	// connect another.
	query := `
		SELECT id, user_id, org_id, integration_type, name, partner_id, encrypted_access_token, created_at
		FROM partner_accounts
		WHERE user_id = $1
		ORDER BY created_at ASC, id ASC
		LIMIT 1
	`

	return r.scanOne(ctx, query, userID)
}

func (r *PostgresPartnerAccountRepository) FindByOrgID(ctx context.Context, orgID uuid.UUID) (*entity.PartnerAccount, error) {
	// Deterministic: an org CAN hold more than one partner account, and this
	// resolution is what every tenant check downstream depends on. Without an
	// ORDER BY, Postgres was free to return a different one between calls, so
	// the same request could be scoped to a different account (F73).
	//
	// Oldest first — the original account — with id as the tie-break so the
	// answer is stable even for rows created in the same transaction. WHICH
	// one is less important than it being the SAME one every time.
	query := `
		SELECT id, user_id, org_id, integration_type, name, partner_id, encrypted_access_token, created_at
		FROM partner_accounts
		WHERE org_id = $1
		ORDER BY created_at ASC, id ASC
		LIMIT 1
	`

	return r.scanOne(ctx, query, orgID)
}

func (r *PostgresPartnerAccountRepository) FindByPartnerID(ctx context.Context, partnerID string) (*entity.PartnerAccount, error) {
	// Deterministic, for the same reason as FindByOrgID (F73).
	//
	// partner_accounts.partner_id has a plain index and NO unique constraint in
	// any migration, so two accounts can legitimately carry the same Shopify
	// Partner organisation id — two of your users each connecting the same org
	// is a real scenario. This was a single-row QueryRow over it with no
	// ORDER BY and no LIMIT, so which account answered could change between
	// identical calls (F84).
	//
	// A UNIQUE constraint is NOT added here: whether one Partner org may be
	// connected by two LedgerGuard users is a product question, and a
	// migration that answers it would start failing inserts that work today.
	// Recorded in future.md.
	query := `
		SELECT id, user_id, org_id, integration_type, name, partner_id, encrypted_access_token, created_at
		FROM partner_accounts
		WHERE partner_id = $1
		ORDER BY created_at ASC, id ASC
		LIMIT 1
	`

	return r.scanOne(ctx, query, partnerID)
}

func (r *PostgresPartnerAccountRepository) scanOne(ctx context.Context, query string, arg interface{}) (*entity.PartnerAccount, error) {
	var account entity.PartnerAccount
	var integrationType string

	err := r.pool.QueryRow(ctx, query, arg).Scan(
		&account.ID,
		&account.UserID,
		&account.OrgID,
		&integrationType,
		&account.Name,
		&account.PartnerID,
		&account.EncryptedAccessToken,
		&account.CreatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrPartnerAccountNotFound
		}
		return nil, err
	}

	account.IntegrationType = valueobject.IntegrationType(integrationType)
	return &account, nil
}

func (r *PostgresPartnerAccountRepository) Update(ctx context.Context, account *entity.PartnerAccount) error {
	query := `
		UPDATE partner_accounts
		SET partner_id = $2, encrypted_access_token = $3, name = $4
		WHERE id = $1
	`

	_, err := r.pool.Exec(ctx, query,
		account.ID,
		account.PartnerID,
		account.EncryptedAccessToken,
		account.Name,
	)

	return err
}

func (r *PostgresPartnerAccountRepository) Delete(ctx context.Context, userID uuid.UUID) error {
	query := `DELETE FROM partner_accounts WHERE user_id = $1`

	result, err := r.pool.Exec(ctx, query, userID)
	if err != nil {
		return err
	}

	if result.RowsAffected() == 0 {
		return ErrPartnerAccountNotFound
	}

	return nil
}

func (r *PostgresPartnerAccountRepository) GetAllIDs(ctx context.Context) ([]uuid.UUID, error) {
	query := `SELECT id FROM partner_accounts`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}
