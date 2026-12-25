package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresSchedulerRunRepository persists the one-row-per-scheduler watermark
// in scheduler_runs (migration 000060, Task 7).
type PostgresSchedulerRunRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresSchedulerRunRepository(pool *pgxpool.Pool) *PostgresSchedulerRunRepository {
	return &PostgresSchedulerRunRepository{pool: pool}
}

// LastRunDate is the watermark READ, mirroring FXRateScheduler's
// LatestRateDate (fx_rate_repository.go): the caller reads this BEFORE doing
// any work, so a tick that finds today's date already claimed can skip the
// work entirely instead of relying on ClaimRun's write-side result — which
// is made only AFTER the work, and tells a caller nothing about whether to
// start it.
//
// ok=false means this scheduler has never completed a run, not an error.
func (r *PostgresSchedulerRunRepository) LastRunDate(ctx context.Context, name string) (lastRunDate time.Time, ok bool, err error) {
	const query = `SELECT last_run_date FROM scheduler_runs WHERE name = $1`

	var d time.Time
	if err := r.pool.QueryRow(ctx, query, name).Scan(&d); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, fmt.Errorf("last run date for %q: %w", name, err)
	}
	return d.UTC(), true, nil
}

// ClaimRun tries to advance the named scheduler's watermark to runDate and
// reports whether THIS call is the one that advanced it.
//
// The INSERT ... ON CONFLICT DO UPDATE ... WHERE is the entire mechanism: the
// WHERE on the DO UPDATE is what turns this into a claim rather than a plain
// upsert. Without it, every caller's statement succeeds and every caller
// would be told it claimed the run — across multiple instances or multiple
// goroutines racing the same tick, the nightly job would then fire once per
// caller instead of once per (name, date). With it, Postgres's own row lock
// on the UPDATE serializes concurrent callers: exactly one sees
// last_run_date < runDate and performs the update (RowsAffected() == 1,
// claimed == true); everyone else's predicate is false by the time they
// evaluate it, so they affect zero rows and get claimed == false.
//
// A later date for an already-advanced watermark correctly claims again; the
// same or an earlier date never does.
//
// That inequality alone would let a multi-day gap self-heal IF a caller ever
// asked this method to claim the missed date. In practice none does:
// DailyCatchupScheduler.check() always computes runDate from `now` (today),
// never from whatever date was actually missed, so a night skipped entirely
// (no tick landed at or after targetHour before midnight) is never retried —
// see check()'s own comment in daily_catchup_scheduler.go. "Self-heals" above
// describes this method's mechanism in isolation, not the scheduler's
// observed behaviour; do not read it as a claim that a missed night recovers
// on its own.
func (r *PostgresSchedulerRunRepository) ClaimRun(ctx context.Context, name string, runDate time.Time) (claimed bool, err error) {
	const query = `
		INSERT INTO scheduler_runs (name, last_run_date)
		VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET last_run_date = $2, updated_at = now()
		WHERE scheduler_runs.last_run_date < $2
	`

	tag, err := r.pool.Exec(ctx, query, name, runDate.UTC())
	if err != nil {
		return false, fmt.Errorf("claim run for %q on %s: %w", name, runDate.Format("2006-01-02"), err)
	}

	return tag.RowsAffected() == 1, nil
}
