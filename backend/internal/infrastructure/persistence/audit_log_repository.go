package persistence

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

type PostgresAuditLogRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresAuditLogRepository(pool *pgxpool.Pool) *PostgresAuditLogRepository {
	return &PostgresAuditLogRepository{pool: pool}
}

// auditLogInsertSQL is shared by Create and insertAuditLogTx so the column list
// cannot drift between the pooled and the transactional path.
const auditLogInsertSQL = `
		INSERT INTO audit_log (
			id, user_id, action, resource_type, resource_id,
			details, ip_address, user_agent, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`

// auditLogArgs flattens an entry for either path.
func auditLogArgs(log *entity.AuditLog) []any {
	detailsJSON, err := json.Marshal(log.Details)
	if err != nil {
		detailsJSON = []byte("{}")
	}
	return []any{
		log.ID,
		log.UserID,
		string(log.Action),
		string(log.ResourceType),
		log.ResourceID,
		detailsJSON,
		log.IPAddress,
		log.UserAgent,
		log.CreatedAt,
	}
}

// DeleteOlderThan prunes rows past the retention window, and is the only thing
// that deletes from this table.
//
// It had no pruner at all until 2026-12-24, while org_audit_log and
// api_audit_log both had one — so the platform log grew without bound whatever
// AUDIT_RETENTION_DAYS was set to. That is the table holding the record of
// cross-tenant data deletions (ADR-064), so "grows forever" was not the
// conservative reading it looked like; it was an absent decision.
func (r *PostgresAuditLogRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM audit_log WHERE created_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (r *PostgresAuditLogRepository) Create(ctx context.Context, log *entity.AuditLog) error {
	_, err := r.pool.Exec(ctx, auditLogInsertSQL, auditLogArgs(log)...)
	return err
}

// insertAuditLogTx writes an audit entry on an EXISTING transaction, so the row
// shares the fate of whatever it records.
//
// A package-level function on pgx.Tx rather than a method on the domain
// repository interface, deliberately: that interface imports only context,
// time, uuid and entity, and a pgx.Tx parameter would put a database driver in
// the domain layer — CLAUDE.md §3 says the domain has ZERO external
// dependencies. It would also buy nothing, since the interface has one
// implementation and no mocks.
//
// Its only caller is PostgresAdminRepository.ResetAppData. Do not generalise it
// without deciding how transactions cross repository boundaries, which this
// codebase currently never does — there is not one pgx.Tx in any repository
// signature.
func insertAuditLogTx(ctx context.Context, tx pgx.Tx, log *entity.AuditLog) error {
	_, err := tx.Exec(ctx, auditLogInsertSQL, auditLogArgs(log)...)
	return err
}

func (r *PostgresAuditLogRepository) FindByUserID(ctx context.Context, userID uuid.UUID, from, to time.Time, limit, offset int) ([]*entity.AuditLog, error) {
	query := `
		SELECT id, user_id, action, resource_type, resource_id,
		       details, ip_address, user_agent, created_at
		FROM audit_log
		WHERE user_id = $1 AND created_at >= $2 AND created_at <= $3
		ORDER BY created_at DESC
		LIMIT $4 OFFSET $5
	`

	rows, err := r.pool.Query(ctx, query, userID, from, to, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanLogs(rows)
}

func (r *PostgresAuditLogRepository) FindByResourceID(ctx context.Context, resourceType entity.AuditResourceType, resourceID uuid.UUID) ([]*entity.AuditLog, error) {
	query := `
		SELECT id, user_id, action, resource_type, resource_id,
		       details, ip_address, user_agent, created_at
		FROM audit_log
		WHERE resource_type = $1 AND resource_id = $2
		ORDER BY created_at DESC
	`

	rows, err := r.pool.Query(ctx, query, string(resourceType), resourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanLogs(rows)
}

func (r *PostgresAuditLogRepository) FindByAction(ctx context.Context, action entity.AuditAction, from, to time.Time, limit, offset int) ([]*entity.AuditLog, error) {
	query := `
		SELECT id, user_id, action, resource_type, resource_id,
		       details, ip_address, user_agent, created_at
		FROM audit_log
		WHERE action = $1 AND created_at >= $2 AND created_at <= $3
		ORDER BY created_at DESC
		LIMIT $4 OFFSET $5
	`

	rows, err := r.pool.Query(ctx, query, string(action), from, to, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanLogs(rows)
}

// FindPage is FindRecent with an offset and a stable tiebreak.
//
// ORDER BY created_at DESC, id — not created_at alone.
//
// Without a total order, Postgres may return tied rows in a different order
// between two queries, so an offset-paged reader can see a row twice or miss
// one. The id is arbitrary but total, which is all that is needed.
//
// Corrected 2026-12-24: this comment claimed ties are common because
// "ResetAppData writes several rows in one transaction". It writes exactly
// ONE. The tiebreak is still right — ties are possible whenever two actions
// land in the same clock tick — but the reason given was invented.
func (r *PostgresAuditLogRepository) FindPage(ctx context.Context, limit, offset int) ([]*entity.AuditLog, error) {
	query := `
		SELECT id, user_id, action, resource_type, resource_id,
		       details, ip_address, user_agent, created_at
		FROM audit_log
		ORDER BY created_at DESC, id
		LIMIT $1 OFFSET $2
	`

	rows, err := r.pool.Query(ctx, query, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanLogs(rows)
}

func (r *PostgresAuditLogRepository) FindRecent(ctx context.Context, limit int) ([]*entity.AuditLog, error) {
	query := `
		SELECT id, user_id, action, resource_type, resource_id,
		       details, ip_address, user_agent, created_at
		FROM audit_log
		ORDER BY created_at DESC
		LIMIT $1
	`

	rows, err := r.pool.Query(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return r.scanLogs(rows)
}

func (r *PostgresAuditLogRepository) Count(ctx context.Context, userID *uuid.UUID, action *entity.AuditAction, from, to time.Time) (int64, error) {
	query := `
		SELECT COUNT(*)
		FROM audit_log
		WHERE created_at >= $1 AND created_at <= $2
	`
	args := []any{from, to}
	argIdx := 3

	if userID != nil {
		query += ` AND user_id = $` + string(rune('0'+argIdx))
		args = append(args, *userID)
		argIdx++
	}

	if action != nil {
		query += ` AND action = $` + string(rune('0'+argIdx))
		args = append(args, string(*action))
	}

	var count int64
	err := r.pool.QueryRow(ctx, query, args...).Scan(&count)
	return count, err
}

type auditRows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}

func (r *PostgresAuditLogRepository) scanLogs(rows auditRows) ([]*entity.AuditLog, error) {
	var logs []*entity.AuditLog
	for rows.Next() {
		var log entity.AuditLog
		var action, resourceType string
		var detailsJSON []byte

		err := rows.Scan(
			&log.ID,
			&log.UserID,
			&action,
			&resourceType,
			&log.ResourceID,
			&detailsJSON,
			&log.IPAddress,
			&log.UserAgent,
			&log.CreatedAt,
		)
		if err != nil {
			return nil, err
		}

		log.Action = entity.AuditAction(action)
		log.ResourceType = entity.AuditResourceType(resourceType)

		if len(detailsJSON) > 0 {
			_ = json.Unmarshal(detailsJSON, &log.Details)
		}

		logs = append(logs, &log)
	}

	return logs, rows.Err()
}
