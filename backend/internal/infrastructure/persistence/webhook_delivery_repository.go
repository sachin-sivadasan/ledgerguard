package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

// ErrNilAppIDNotAllowed is returned by FindByAppID for uuid.Nil. The
// unverified rows this table stores are written with SQL NULL, never the
// zero UUID (entity.NewWebhookDelivery's doc explains why), so a query for
// uuid.Nil could only ever be an application bug — either a caller forgot to
// check a token resolved, or someone deliberately tried to fish for
// unattributed rows through the app-scoped path. Refusing before the query
// runs means the zero UUID is never even sent to Postgres as a WHERE
// argument, on top of NULL's own equality semantics never matching it.
var ErrNilAppIDNotAllowed = errors.New("webhook_delivery: app id must not be nil")

// PostgresWebhookDeliveryRepository backs the Webhooks page's
// delivered/failed/success-rate numbers. See entity.WebhookDelivery and
// migrations/000064_create_webhook_deliveries.up.sql.
type PostgresWebhookDeliveryRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresWebhookDeliveryRepository creates a new repository.
func NewPostgresWebhookDeliveryRepository(pool *pgxpool.Pool) *PostgresWebhookDeliveryRepository {
	return &PostgresWebhookDeliveryRepository{pool: pool}
}

// Record stores one delivery. Callers must not let an error here change the
// HTTP status the webhook handler returns — see the interface doc.
func (r *PostgresWebhookDeliveryRepository) Record(ctx context.Context, d *entity.WebhookDelivery) error {
	// appIDParam is nil (untyped) when d.AppID is nil, which pgx sends as SQL
	// NULL — not the zero UUID. That is what makes `WHERE app_id = $1` in
	// FindByAppID structurally unable to match an unverified row: there is no
	// row with app_id = '00000000-0000-0000-0000-000000000000' for it to
	// accidentally match, only rows with app_id IS NULL, which plain equality
	// never selects.
	var appIDParam interface{}
	if d.AppID != nil {
		appIDParam = *d.AppID
	}

	_, err := r.pool.Exec(ctx, `
		INSERT INTO webhook_deliveries
			(id, app_id, provider, topic, status, http_status, store_domain, received_at, error_message, payload_summary, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`, d.ID, appIDParam, d.Provider, d.Topic, d.Status, d.HTTPStatus, d.StoreDomain, d.ReceivedAt, d.ErrorMessage, d.PayloadSummary, d.CreatedAt)
	return err
}

// FindByAppID returns every delivery for one app matching filter, newest
// first. Refuses uuid.Nil — see ErrNilAppIDNotAllowed.
//
// The WHERE clause starts from the exact-equality "app_id = $1" (pinned by
// TestFindByAppIDFiltersByExactAppID) and appends filter.From/To/Status/
// Provider as additional plain `AND col = $n` / `AND col >= $n` predicates
// — never an OR, so none of them can loosen the app_id match into admitting
// a NULL row.
func (r *PostgresWebhookDeliveryRepository) FindByAppID(ctx context.Context, appID uuid.UUID, filter repository.WebhookDeliveryFilter) ([]*entity.WebhookDelivery, error) {
	if appID == uuid.Nil {
		return nil, ErrNilAppIDNotAllowed
	}

	var b strings.Builder
	b.WriteString(`
		SELECT id, app_id, provider, topic, status, http_status, store_domain, received_at, error_message, payload_summary, created_at
		FROM webhook_deliveries
		WHERE app_id = $1
	`)
	args := []interface{}{appID}

	if filter.From != nil {
		args = append(args, *filter.From)
		fmt.Fprintf(&b, " AND received_at >= $%d", len(args))
	}
	if filter.To != nil {
		args = append(args, *filter.To)
		fmt.Fprintf(&b, " AND received_at <= $%d", len(args))
	}
	if filter.Status != "" {
		args = append(args, filter.Status)
		fmt.Fprintf(&b, " AND status = $%d", len(args))
	}
	if filter.Provider != "" {
		args = append(args, filter.Provider)
		fmt.Fprintf(&b, " AND provider = $%d", len(args))
	}
	b.WriteString(" ORDER BY received_at DESC")

	rows, err := r.pool.Query(ctx, b.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var deliveries []*entity.WebhookDelivery
	for rows.Next() {
		d := &entity.WebhookDelivery{}
		if err := rows.Scan(&d.ID, &d.AppID, &d.Provider, &d.Topic, &d.Status, &d.HTTPStatus,
			&d.StoreDomain, &d.ReceivedAt, &d.ErrorMessage, &d.PayloadSummary, &d.CreatedAt); err != nil {
			return nil, err
		}
		deliveries = append(deliveries, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return deliveries, nil
}

// DeleteOlderThan prunes delivered rows past the retention window. Same
// signature as processed_webhook_repository.go's DeleteOlderThan, so it
// registers as a NamedAuditPruner alongside it.
//
// Registration is NOT optional and NOT on trust:
// TestEveryTableIsEitherPrunedOrExemptWithAReason
// (audit_retention_coverage_test.go) discovers EVERY table created by a
// migration and fails unless each one is either a registered pruner in
// main.go or listed in retentionExempt with a reason. An earlier version of
// that guard matched table names containing "audit", which is why
// processed_webhooks once grew unbounded unseen; it was widened precisely so
// a table like this one cannot escape by being named something else. It reads
// main.go as a parsed AST, so commenting the registration out or rewiring
// Prune to a no-op closure does not satisfy it.
//
// Retention length is AUDIT_RETENTION_DAYS, shared with the audit tables.
// Its default is 0 = keep forever (config.go AuditConfig) and deploy/cohost
// sets 180. Webhook volume is far higher than audit volume, so a host that
// leaves the variable unset grows this table without bound — the co-hosted
// box's disk is shared with another tenant's production.
func (r *PostgresWebhookDeliveryRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM webhook_deliveries WHERE received_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
