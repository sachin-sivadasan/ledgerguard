package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
)

// fxRateUpsertBatchSize bounds a single INSERT to a safe number of value rows.
//
// Each row binds 6 parameters, so 500 rows is 3000 placeholders - comfortably
// under Postgres's 65535-parameter wire limit even for a full multi-year
// backfill, without the plan-time cost of a single giant statement.
const fxRateUpsertBatchSize = 500

// PostgresFXRateRepository persists the append-only fx_rates table (ADR-067).
type PostgresFXRateRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresFXRateRepository(pool *pgxpool.Pool) *PostgresFXRateRepository {
	return &PostgresFXRateRepository{pool: pool}
}

// LatestOnOrBefore satisfies currency.FXRateReader: the newest-observed rate
// whose rate_date is on or before date.
//
// ORDER BY rate_date DESC, observed_at DESC - both keys, not rate_date alone.
// A correction lands as a new row with the SAME rate_date and a later
// observed_at, so ordering by rate_date alone leaves the choice between the
// original and its correction to whatever the planner happens to return.
// This repo has already shipped three bugs of exactly that shape (F73, F83,
// the subscription-status finder), so an unordered or half-ordered single-row
// finder is treated as a defect here.
func (r *PostgresFXRateRepository) LatestOnOrBefore(ctx context.Context, base, quote string, date time.Time) (*currency.Rate, error) {
	const query = `
		SELECT base, quote, rate_date, rate, source, observed_at
		FROM fx_rates
		WHERE base = $1 AND quote = $2 AND rate_date <= $3
		ORDER BY rate_date DESC, observed_at DESC
		LIMIT 1
	`

	var rate currency.Rate
	err := r.pool.QueryRow(ctx, query, base, quote, date.UTC()).Scan(
		&rate.Base,
		&rate.Quote,
		&rate.RateDate,
		// rate is NUMERIC(20,10); pgx scans it into float64 here. Deliberate
		// display-precision choice, not an oversight - these figures are
		// display-only per CurrencyConverter's own doc comment, and the same
		// tradeoff is made there.
		&rate.Rate,
		&rate.Source,
		&rate.ObservedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// A valid Rate is never a stand-in for "none found" - that is
			// exactly the sentinel-value defect this codebase has already
			// paid for elsewhere. ErrRateUnavailable is the explicit marker.
			return nil, currency.ErrRateUnavailable
		}
		return nil, fmt.Errorf("latest fx rate for %s/%s on or before %s: %w", base, quote, date.Format("2006-01-02"), err)
	}

	rate.RateDate = rate.RateDate.UTC()
	rate.ObservedAt = rate.ObservedAt.UTC()
	return &rate, nil
}

// LatestRateDate is the sync watermark: the newest rate_date this repository
// holds for the pair, so a catch-up fetch knows where to resume.
func (r *PostgresFXRateRepository) LatestRateDate(ctx context.Context, base, quote string) (rateDate time.Time, ok bool, err error) {
	const query = `SELECT MAX(rate_date) FROM fx_rates WHERE base = $1 AND quote = $2`

	var latest *time.Time
	if err := r.pool.QueryRow(ctx, query, base, quote).Scan(&latest); err != nil {
		return time.Time{}, false, fmt.Errorf("latest fx rate date for %s/%s: %w", base, quote, err)
	}
	if latest == nil {
		// Not an error - a pair we have never synced simply has no watermark
		// yet. The caller decides what "start from scratch" means.
		return time.Time{}, false, nil
	}
	return latest.UTC(), true, nil
}

// UpsertBatch appends rates in one multi-row INSERT per chunk of at most
// fxRateUpsertBatchSize rows.
//
// ON CONFLICT (base, quote, rate_date, observed_at) DO NOTHING - the full
// primary key, and DO NOTHING rather than DO UPDATE, because the table is
// append-only (see migration 000058's comment). Re-fetching a date range we
// already hold must be a silent no-op, never a rewrite and never an error:
// a correction is recorded by inserting a NEW row with a later observed_at,
// not by touching an existing one.
func (r *PostgresFXRateRepository) UpsertBatch(ctx context.Context, rates []currency.Rate) error {
	if len(rates) == 0 {
		return nil
	}

	for start := 0; start < len(rates); start += fxRateUpsertBatchSize {
		end := start + fxRateUpsertBatchSize
		if end > len(rates) {
			end = len(rates)
		}
		if err := r.upsertChunk(ctx, rates[start:end]); err != nil {
			return fmt.Errorf("upsert fx rates [%d:%d]: %w", start, end, err)
		}
	}
	return nil
}

func (r *PostgresFXRateRepository) upsertChunk(ctx context.Context, rates []currency.Rate) error {
	var sql strings.Builder
	sql.WriteString(`INSERT INTO fx_rates (base, quote, rate_date, rate, source, observed_at) VALUES `)

	args := make([]any, 0, len(rates)*6)
	for i, rate := range rates {
		if i > 0 {
			sql.WriteString(", ")
		}
		base := i * 6
		fmt.Fprintf(&sql, "($%d, $%d, $%d, $%d, $%d, $%d)", base+1, base+2, base+3, base+4, base+5, base+6)
		args = append(args,
			rate.Base,
			rate.Quote,
			rate.RateDate.UTC(),
			rate.Rate,
			rate.Source,
			rate.ObservedAt.UTC(),
		)
	}

	sql.WriteString(` ON CONFLICT (base, quote, rate_date, observed_at) DO NOTHING`)

	_, err := r.pool.Exec(ctx, sql.String(), args...)
	return err
}
