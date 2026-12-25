package persistence

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresProcessedWebhookRepository backs the dedupe table for inbound
// webhook deliveries. One row per (provider, delivery_id), forever, until
// DeleteOlderThan prunes it.
type PostgresProcessedWebhookRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresProcessedWebhookRepository creates a new repository.
func NewPostgresProcessedWebhookRepository(pool *pgxpool.Pool) *PostgresProcessedWebhookRepository {
	return &PostgresProcessedWebhookRepository{pool: pool}
}

// ClaimDelivery admits the FIRST caller for a given (provider, delivery_id)
// and refuses every later one for the same pair. The INSERT ... ON CONFLICT
// DO NOTHING is a single statement, so two concurrent deliveries of the same
// webhook race on the database's own unique-constraint enforcement rather
// than on anything this process does — there is no read-then-write window
// for a duplicate to land in.
//
// claimed is true exactly when THIS call inserted the row (RowsAffected ==
// 1). A conflict reports RowsAffected == 0, which is claimed == false: the
// delivery has already been processed (or is being processed right now) by
// an earlier caller.
func (r *PostgresProcessedWebhookRepository) ClaimDelivery(ctx context.Context, provider, deliveryID string) (claimed bool, err error) {
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO processed_webhooks (provider, delivery_id)
		VALUES ($1, $2)
		ON CONFLICT (provider, delivery_id) DO NOTHING
	`, provider, deliveryID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ReleaseDelivery removes a claim so the delivery can be processed again.
//
// The claim is committed before the delivery is processed (that is what
// makes it a claim and not a receipt), so a processing failure has to undo
// it or the provider's retry is deduped away and the work never happens.
// Deleting a row that is not there is a no-op, so this is safe to call
// unconditionally on the failure path.
func (r *PostgresProcessedWebhookRepository) ReleaseDelivery(ctx context.Context, provider, deliveryID string) error {
	_, err := r.pool.Exec(ctx, `
		DELETE FROM processed_webhooks WHERE provider = $1 AND delivery_id = $2
	`, provider, deliveryID)
	return err
}

// DeleteOlderThan prunes claimed deliveries past the retention window. Same
// signature as audit_log_repository.go's DeleteOlderThan and
// audit_repository.go's, so it registers as a NamedAuditPruner alongside
// them — processed_webhooks has no "audit" in its name, so the table-name
// guard that normally discovers prune targets does not find it on its own.
func (r *PostgresProcessedWebhookRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM processed_webhooks WHERE processed_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
