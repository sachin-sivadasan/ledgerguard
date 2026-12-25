package persistence

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresSentNotificationRepository backs the dedupe table for scheduled
// per-user notifications. One row per (user_id, app_id, sent_date, hour,
// kind), until DeleteOlderThan prunes it.
//
// This is what makes "did we already send this hour's summary" survive a
// process restart. NotificationScheduler used to track that in a single
// in-memory int (lastCheckedHour) — true only for the process that set it,
// so a redeploy mid-hour starts a new process with lastCheckedHour == -1,
// which resends every summary the dead process already sent. The claim here
// is keyed per (user, app, hour), shared across every instance via the
// database, so a restart cannot forget what it never knew in the first
// place.
type PostgresSentNotificationRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresSentNotificationRepository creates a new repository.
func NewPostgresSentNotificationRepository(pool *pgxpool.Pool) *PostgresSentNotificationRepository {
	return &PostgresSentNotificationRepository{pool: pool}
}

// ClaimSend admits the FIRST caller for a given (user_id, app_id, sent_date,
// hour, kind) and refuses every later one for the same key. The INSERT ...
// ON CONFLICT DO NOTHING is a single statement, so two concurrent instances
// sending the same hour's summary race on the database's own
// unique-constraint enforcement rather than on anything this process does —
// there is no read-then-write window for a duplicate to land in.
//
// claimed is true exactly when THIS call inserted the row (RowsAffected ==
// 1). A conflict reports RowsAffected == 0, which is claimed == false: this
// exact notification has already been sent (or is being sent right now) by
// an earlier caller.
func (r *PostgresSentNotificationRepository) ClaimSend(ctx context.Context, userID, appID uuid.UUID, sentDate time.Time, hour int, kind string) (claimed bool, err error) {
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO sent_notifications (user_id, app_id, sent_date, hour, kind)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id, app_id, sent_date, hour, kind) DO NOTHING
	`, userID, appID, sentDate, hour, kind)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ReleaseSend removes a claim so the notification can be sent again.
//
// The claim is committed BEFORE the notification is actually sent (that is
// what makes it a claim and not a receipt) — insert-after-send would let two
// instances both send successfully before either claims, deduping nothing.
// Insert-first means a send that then totally fails would otherwise hold the
// claim forever, silently losing that hour's notification for that user/app
// with no record anywhere that it never went out. ReleaseSend is the escape
// hatch: the caller deletes the claim only when it is sure nothing was
// delivered, so the next tick (or an operator's forced resend) can actually
// try again. Deleting a row that is not there is a no-op, so this is safe to
// call unconditionally on that failure path.
func (r *PostgresSentNotificationRepository) ReleaseSend(ctx context.Context, userID, appID uuid.UUID, sentDate time.Time, hour int, kind string) error {
	_, err := r.pool.Exec(ctx, `
		DELETE FROM sent_notifications WHERE user_id = $1 AND app_id = $2 AND sent_date = $3 AND hour = $4 AND kind = $5
	`, userID, appID, sentDate, hour, kind)
	return err
}

// DeleteOlderThan prunes claimed sends past the retention window. Same
// signature as processed_webhook_repository.go's DeleteOlderThan, so it
// registers as a NamedAuditPruner alongside it — sent_notifications has no
// "audit" in its name, so the table-name guard that normally discovers prune
// targets does not find it on its own.
func (r *PostgresSentNotificationRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM sent_notifications WHERE sent_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
