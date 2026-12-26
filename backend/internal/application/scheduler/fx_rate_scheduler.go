package scheduler

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// fxRateFloorDate is the default start date for a pair's very first sync.
//
// A fixed floor, not "today minus N": a floor is a constant, so the first run
// for a pair is the same request however many times it is re-run, and a
// restart mid-backfill resumes from whatever the (idempotent) UpsertBatch
// already accepted rather than from a different, clock-dependent window.
//
// 2005, widened from 2024-01-01 on 2026-12-25. The narrower floor meant a
// single charge older than it returned ErrRateUnavailable, and the earnings
// report stops on the first row that fails — so one pre-2024 transaction
// produced a 503 for the WHOLE report, and a partner whose Shopify history
// predates 2024 could not see converted earnings at all.
//
// Widening is close to free and that is why it is this wide: the backfill and
// the daily job are the same watermark-driven code path (one time-series
// request per pair, however long the range), weekends and holidays are absent
// from the response rather than padded, and the table is append-only so a
// re-run inserts nothing new. Roughly 250 rows per pair per year — about 5,500
// rows per pair for two decades, fetched once.
//
// 2005 rather than the earliest transaction date: that date is per-app and
// would make the floor a query result, so the "same request every time"
// property above would be lost. A constant that predates Shopify's 2006
// founding cannot be too late for any partner.
var fxRateFloorDate = time.Date(2005, 1, 1, 0, 0, 0, 0, time.UTC)

// fxRatePairs is the set of pairs synced, DERIVED from the product's
// settlement and display currencies rather than listed here (currency.SyncPairs).
//
// It was a second hand-maintained list until 2026-12-25, and it had drifted:
// it synced USD/INR, EUR/INR and USD/EUR while the product offered
// native/USD/INR. USD/EUR was therefore fetched on every tick and read by
// nothing, and EUR->USD -- which a EUR-settled partner choosing USD needs --
// was never fetched at all, so that user got a permanent 503 presented as
// "Service temporarily unavailable. Retrying...". Converter does a direct
// pair lookup with no inversion, so an unsynced direction is simply absent.
//
// Adding a display currency is now a one-line change in
// internal/domain/currency, and this list follows.
func fxRatePairs() []currency.Pair { return currency.SyncPairs() }

// fxRateFetcher is the one FrankfurterClient method this scheduler uses, as a
// narrow port so the loop is testable with no network. *external.FrankfurterClient
// satisfies it.
type fxRateFetcher interface {
	FetchRange(ctx context.Context, base, quote string, from, to time.Time) ([]currency.Rate, error)
}

// fxRateStore is the two PostgresFXRateRepository methods this scheduler uses,
// as a narrow port so the loop is testable with no database.
// *persistence.PostgresFXRateRepository satisfies it.
type fxRateStore interface {
	LatestRateDate(ctx context.Context, base, quote string) (time.Time, bool, error)
	UpsertBatch(ctx context.Context, rates []currency.Rate) error
}

// FXRateScheduler keeps the fx_rates table current for every pair in
// fxRatePairs (ADR-067).
//
// Watermark-driven, NOT the target-hour pattern the other daily schedulers in
// this package use (see daily_catchup_scheduler.go). A target-hour check skips
// the whole day with no catch-up if the process is down across that hour; an
// append-only rate table cannot afford that, because a skipped day is a
// permanent hole. Reading LatestRateDate every tick instead means a multi-day
// outage self-heals on the next run, and the backfill and the daily job are
// the same code path — there is nothing separate to write, test, or forget.
type FXRateScheduler struct {
	client fxRateFetcher
	repo   fxRateStore

	floorDate     time.Time
	checkInterval time.Duration

	// now is overridden in tests so "today" is deterministic. Production
	// callers get time.Now().UTC() via NewFXRateScheduler.
	now func() time.Time

	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}

	// started reports whether run() ever began (and will therefore ever
	// close doneCh). See Stop.
	started atomic.Bool
}

// NewFXRateScheduler builds a scheduler against the given fetcher and store.
//
// Default checkInterval is 6 hours, not a target hour: ECB fixes rates at
// 14:15 CET and publishes around 16:00 CET, while this project's other daily
// jobs run at 03:00 UTC — about twelve hours before the day's rate exists. A
// job that simply converges on repetition does not need to know the
// publication time.
func NewFXRateScheduler(client fxRateFetcher, repo fxRateStore) *FXRateScheduler {
	return &FXRateScheduler{
		client:        client,
		repo:          repo,
		floorDate:     fxRateFloorDate,
		checkInterval: 6 * time.Hour,
		now:           func() time.Time { return time.Now().UTC() },
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
	}
}

// Interval is the scheduler's work interval, for a LeasedScheduler wrapping it.
func (s *FXRateScheduler) Interval() time.Duration { return s.checkInterval }

// Start begins the scheduler loop in a goroutine.
func (s *FXRateScheduler) Start(ctx context.Context) {
	go s.run(ctx)
}

// Stop gracefully stops the scheduler. It returns immediately if the loop was
// never started: LeasedScheduler drives the pass itself and never calls
// Start, so nothing listens on stopCh and nothing will ever close doneCh --
// and the shutdown drain calls Stop on every scheduler it constructed, with
// no timeout. Without this guard that is a hang to SIGKILL. Same reasoning
// as SyncScheduler.Stop.
// Safe to call more than once.
func (s *FXRateScheduler) Stop() {
	if !s.started.Load() {
		return
	}
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
	<-s.doneCh
}

func (s *FXRateScheduler) run(ctx context.Context) {
	s.started.Store(true)
	defer close(s.doneCh)

	// Per-tick recovery, NOT one defer at the top of run(): a recover here
	// would catch a panic by returning from run() itself, which silently ends
	// the schedule forever after one bad tick. See daily_catchup_scheduler.go
	// for the same reasoning — wrapping each tick instead keeps the ticker
	// alive across any single tick's panic.
	tick := func() {
		defer logging.Recover(ctx, "fx-rate-scheduler-tick")
		s.RunOnce(ctx)
	}

	tick()

	ticker := time.NewTicker(s.checkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			tick()
		case <-s.stopCh:
			return
		case <-ctx.Done():
			return
		}
	}
}

// RunOnce syncs every pair in fxRatePairs once: for each, read the watermark,
// compute the missing range, fetch it, and store it. Exported so the first
// tick on Start and a manual trigger share exactly this code — the backfill
// and the daily job really are the same path.
func (s *FXRateScheduler) RunOnce(ctx context.Context) {
	today := s.now()
	for _, pair := range fxRatePairs() {
		// One pair's failure must never stop the rest: log and move on.
		s.syncPair(ctx, pair, today)
	}
}

func (s *FXRateScheduler) syncPair(ctx context.Context, pair currency.Pair, today time.Time) {
	watermark, ok, err := s.repo.LatestRateDate(ctx, pair.Base, pair.Quote)
	if err != nil {
		logging.FromContext(ctx).Error("fx rate scheduler: failed to read watermark",
			zap.String("base", pair.Base), zap.String("quote", pair.Quote), zap.Error(err))
		return
	}

	var from time.Time
	if !ok {
		// Never synced before: start at the fixed floor, not "today minus N".
		from = s.floorDate
	} else {
		from = watermark.AddDate(0, 0, 1)
	}

	// Already current (or the watermark is somehow ahead, which should not
	// happen but must not loop forever either): nothing to fetch, nothing to
	// log. Silence is the common case here.
	if from.After(today) {
		return
	}

	rows, err := s.client.FetchRange(ctx, pair.Base, pair.Quote, from, today)
	if err != nil {
		logging.FromContext(ctx).Error("fx rate scheduler: fetch failed",
			zap.String("base", pair.Base), zap.String("quote", pair.Quote),
			zap.String("from", from.Format("2006-01-02")), zap.String("to", today.Format("2006-01-02")),
			zap.Error(err))
		return
	}

	if len(rows) == 0 {
		// A legitimate outcome (e.g. the whole range is a weekend/holiday),
		// not an error — nothing to store and nothing worth logging.
		return
	}

	if err := s.repo.UpsertBatch(ctx, rows); err != nil {
		logging.FromContext(ctx).Error("fx rate scheduler: upsert failed",
			zap.String("base", pair.Base), zap.String("quote", pair.Quote), zap.Error(err))
		return
	}

	logging.FromContext(ctx).Info("fx rate scheduler: synced pair",
		zap.String("base", pair.Base), zap.String("quote", pair.Quote),
		zap.String("from", from.Format("2006-01-02")), zap.String("to", today.Format("2006-01-02")),
		zap.Int("rows", len(rows)))
}
