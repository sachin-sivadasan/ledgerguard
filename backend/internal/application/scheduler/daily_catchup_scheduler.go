package scheduler

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
)

// schedulerRunName identifies this scheduler's row in scheduler_runs.
const schedulerRunName = "daily_catchup"

// catchupRunClaimer is the two PostgresSchedulerRunRepository methods this
// loop uses, as a narrow port so the watermark can be faked in tests with no
// database. *persistence.PostgresSchedulerRunRepository satisfies it.
//
// Both methods are needed, mirroring FXRateScheduler's watermark pattern
// (fx_rate_scheduler.go): LastRunDate is the READ that gates whether a tick
// does any work at all — without it the targetHour check is the only gate,
// and every tick from targetHour onward re-runs the full per-app sweep for
// the rest of the day. ClaimRun is the WRITE, made only after the per-app
// loop completes, so one app's DuplicateActiveJobError (or this process
// dying partway through) cannot leave the day marked done with other apps
// never attempted.
type catchupRunClaimer interface {
	// LastRunDate returns the last date this scheduler completed a run for,
	// or ok=false if it has never run. Read BEFORE the per-app loop.
	LastRunDate(ctx context.Context, name string) (lastRunDate time.Time, ok bool, err error)
	// ClaimRun advances the watermark to runDate, returning whether this
	// call is the one that advanced it. Called AFTER the per-app loop.
	ClaimRun(ctx context.Context, name string, runDate time.Time) (claimed bool, err error)
}

// catchupEnqueuer is the one QueueSyncService method this loop uses, as a port
// so the loop's app filter can be tested. *service.QueueSyncService satisfies it.
type catchupEnqueuer interface {
	EnqueueCatchupSync(ctx context.Context, appID, userID, partnerAccountID uuid.UUID, jobType string, lookbackDays int) (*entity.SyncJob, error)
}

// DailyCatchupScheduler syncs the last N days of transactions and events
// to fill gaps caused by missed webhooks or downtime.
type DailyCatchupScheduler struct {
	queueSyncSvc catchupEnqueuer
	appRepo      repository.AppRepository
	partnerRepo  repository.PartnerAccountRepository
	runStore     catchupRunClaimer

	// targetHour is the EARLIEST UTC hour a run is attempted, not a one-shot
	// window. A down process across the whole of targetHour used to skip the
	// night with no catch-up at all (the defect this watermark fixes); kept
	// only so the nightly does not fire at 00:05.
	targetHour    int
	lookbackDays  int // days to look back (default 2)
	checkInterval time.Duration

	// now is overridden in tests so "today" is deterministic. Production
	// callers get time.Now().UTC() via NewDailyCatchupScheduler.
	now func() time.Time

	// leaseGate reports whether this instance still holds the scheduler
	// lease. nil means unleased (a single-instance deployment, or a test),
	// in which case every unit of work proceeds.
	//
	// Consulted BETWEEN units of work inside enqueueAll, not only at entry:
	// the sweep walks every partner and every app, and a lease lost at app 4
	// of 7 means another instance has already started its own pass. Finishing
	// ours from there is exactly the overlapping double-enqueue the lease
	// exists to prevent.
	leaseGate func() bool

	stopCh chan struct{}
	doneCh chan struct{}

	// started reports whether run() ever began (and will therefore ever
	// close doneCh). See Stop.
	started atomic.Bool
}

// WithLeaseGate installs the mid-pass lease check. See the leaseGate field.
func (s *DailyCatchupScheduler) WithLeaseGate(gate func() bool) *DailyCatchupScheduler {
	s.leaseGate = gate
	return s
}

// holdsLease reports whether work may continue. An absent gate means yes.
func (s *DailyCatchupScheduler) holdsLease() bool {
	return s.leaseGate == nil || s.leaseGate()
}

// CheckOnce performs exactly one scheduled pass: the targetHour floor, the
// watermark read, the per-app sweep and the claim.
//
// Exported so LeasedScheduler can drive the pass while owning the ticker
// itself -- which is what lets a standby run the moment it acquires the lease
// instead of waiting for its own boot-relative tick. Not RunOnce: that one is
// the manual/admin trigger and deliberately bypasses both gates.
func (s *DailyCatchupScheduler) CheckOnce(ctx context.Context) { s.check(ctx) }

// NewDailyCatchupScheduler creates a new DailyCatchupScheduler.
func NewDailyCatchupScheduler(
	queueSyncSvc catchupEnqueuer,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
	runStore catchupRunClaimer,
) *DailyCatchupScheduler {
	return &DailyCatchupScheduler{
		queueSyncSvc:  queueSyncSvc,
		appRepo:       appRepo,
		partnerRepo:   partnerRepo,
		runStore:      runStore,
		targetHour:    3,
		lookbackDays:  2,
		checkInterval: 15 * time.Minute,
		now:           func() time.Time { return time.Now().UTC() },
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
	}
}

// Interval is the scheduler's work interval, for a LeasedScheduler wrapping it.
func (s *DailyCatchupScheduler) Interval() time.Duration { return s.checkInterval }

// Start begins the scheduler loop.
func (s *DailyCatchupScheduler) Start(ctx context.Context) {
	go s.run(ctx)
}

// Stop gracefully stops the scheduler. It returns immediately if the loop was
// never started: LeasedScheduler drives the pass itself and never calls
// Start, so nothing listens on stopCh and nothing will ever close doneCh --
// and the shutdown drain calls Stop on every scheduler it constructed, with
// no timeout. Without this guard that is a hang to SIGKILL. Same reasoning
// as SyncScheduler.Stop.
func (s *DailyCatchupScheduler) Stop() {
	if !s.started.Load() {
		return
	}
	close(s.stopCh)
	<-s.doneCh
}

func (s *DailyCatchupScheduler) run(ctx context.Context) {
	s.started.Store(true)
	defer close(s.doneCh)

	// Per-iteration recovery: a recover at the top of run() would RETURN, silently
	// ending the schedule after one panic. Wrapping each tick keeps it alive.
	tick := func() {
		defer logging.Recover(ctx, "daily-catchup-scheduler-tick")
		s.check(ctx)
	}

	ticker := time.NewTicker(s.checkInterval)
	defer ticker.Stop()

	// Check immediately on start
	tick()

	for {
		select {
		case <-ticker.C:
			tick()
		case <-s.stopCh:
			logging.FromContext(ctx).Info("daily catchup scheduler stopped")
			return
		case <-ctx.Done():
			logging.FromContext(ctx).Info("daily catchup scheduler context cancelled")
			return
		}
	}
}

func (s *DailyCatchupScheduler) check(ctx context.Context) {
	now := s.now()

	// targetHour is only the EARLIEST hour a run is attempted, not a one-shot
	// window — a process down across the whole of that hour used to skip the
	// night with no catch-up at all. A tick before it is simply too early;
	// the watermark read below is what actually decides whether today is done.
	//
	// This is a floor only: a night missed ENTIRELY (no tick at or after
	// targetHour landed before midnight) is never retried once the date
	// rolls over — the next day's ticks claim the NEW date, not the missed
	// one. That is accepted behaviour, not a multi-day self-heal.
	if now.Hour() < s.targetHour {
		return
	}

	// s.runStore is required for this gate and the claim below; a nil value
	// is a wiring bug, not something to run unprotected through. Fail loud
	// (an Error log every tick) rather than silently re-sweeping every app
	// on every tick forever, which is exactly the regression a missing gate
	// would otherwise reintroduce.
	if s.runStore == nil {
		logging.FromContext(ctx).Error("daily catchup: no scheduler run store configured; refusing to run unguarded")
		return
	}

	runDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	// Read the watermark BEFORE doing any work, mirroring FXRateScheduler's
	// pattern (fx_rate_scheduler.go: LatestRateDate read before FetchRange).
	// Without this read, the targetHour check above is the ONLY gate, and
	// every tick from targetHour through the rest of the day re-runs the
	// full per-app sweep — a worse regression than the bug this replaced.
	last, ok, err := s.runStore.LastRunDate(ctx, schedulerRunName)
	if err != nil {
		logging.FromContext(ctx).Error("daily catchup: failed to read watermark", zap.Error(err))
		return
	}
	if ok && !last.Before(runDate) {
		logging.FromContext(ctx).Info("daily catchup: already run for today, skipping", zap.String("run_date", runDate.Format("2006-01-02")))
		return
	}

	logging.FromContext(ctx).Info("running daily catchup sync", zap.Int("hour", s.targetHour), zap.Int("lookback_days", s.lookbackDays))

	count := s.enqueueAll(ctx, s.lookbackDays)
	logging.FromContext(ctx).Info("daily catchup complete", zap.Int("count", count))

	// Claim AFTER the per-app loop completes, not before: claiming first
	// would mean one app's DuplicateActiveJobError — or this process dying
	// partway through the loop — could leave the watermark advanced with
	// other apps never actually enqueued, and nothing would ever retry them
	// that day. Claiming here means a partial run leaves the watermark
	// unclaimed, so a LATER tick this same day (still passing the read-gate
	// above, since the watermark was never advanced) retries the whole
	// night, including any app that was blocked earlier.
	claimed, err := s.runStore.ClaimRun(ctx, schedulerRunName, runDate)
	if err != nil {
		logging.FromContext(ctx).Error("daily catchup: failed to claim watermark", zap.Error(err))
		return
	}
	if !claimed {
		logging.FromContext(ctx).Warn("daily catchup: watermark was already claimed by another run for today; this tick's enqueues may be a harmless duplicate race",
			zap.String("run_date", runDate.Format("2006-01-02")))
	}
}

// RunOnce triggers the catchup sync immediately for all apps.
// Returns the number of jobs enqueued.
func (s *DailyCatchupScheduler) RunOnce(ctx context.Context, lookbackDays int) int {
	if lookbackDays <= 0 {
		lookbackDays = s.lookbackDays
	}
	logging.FromContext(ctx).Info("manual trigger", zap.Int("lookback_days", lookbackDays))
	return s.enqueueAll(ctx, lookbackDays)
}

func (s *DailyCatchupScheduler) enqueueAll(ctx context.Context, lookbackDays int) int {
	partnerIDs, err := s.partnerRepo.GetAllIDs(ctx)
	if err != nil {
		logging.FromContext(ctx).Error("failed to get partner accounts", zap.Error(err))
		return 0
	}

	jobCount := 0
	// Counted and logged separately: a skip and a failure are both "no sync for
	// this app tonight", and neither should be invisible in the summary line.
	skipped := 0
	failed := 0
	for _, partnerID := range partnerIDs {
		if !s.holdsLease() {
			logging.FromContext(ctx).Warn("daily catchup: lease lost mid-pass; abandoning the rest of the sweep",
				zap.Int("partners_total", len(partnerIDs)), zap.Int("enqueued_so_far", jobCount))
			return jobCount
		}

		partner, err := s.partnerRepo.FindByID(ctx, partnerID)
		if err != nil {
			logging.FromContext(ctx).Warn("failed to find partner", zap.String("partner_id", partnerID.String()), zap.Error(err))
			continue
		}

		apps, err := s.appRepo.FindByPartnerAccountID(ctx, partnerID)
		if err != nil {
			logging.FromContext(ctx).Warn("failed to find apps for partner", zap.String("partner_id", partnerID.String()), zap.Error(err))
			continue
		}

		for _, app := range apps {
			// Between apps as well as between partners: one partner can own
			// every app in the account, so a per-partner check alone leaves
			// the whole sweep ungated in the common single-partner case.
			if !s.holdsLease() {
				logging.FromContext(ctx).Warn("daily catchup: lease lost mid-pass; abandoning the rest of the sweep",
					zap.Int("enqueued_so_far", jobCount))
				return jobCount
			}

			// A demo app has no Shopify app behind it, so a catch-up sync would fetch
			// nothing and rebuild its ledger against TODAY while the seeded charges stay
			// fixed at the instant of seeding — re-aging every store one day further
			// past due, so the demo decays into a dead app.
			//
			// TrackingEnabled is false on a demo app and is NOT enough: only
			// sync_service honours that flag, while this loop enumerates every app
			// the account has. The flag is also user-flippable, so IsDemo is the
			// guard that belongs here.
			if app.IsDemo {
				continue
			}

			// Honour TrackingEnabled here too. This loop is what makes the flag
			// matter: without this check an app whose owner switched tracking off
			// was still re-synced every night, indefinitely (F121).
			if !app.TrackingEnabled {
				continue
			}

			// ONE orchestrated full_sync per app, not a flat set of jobs.
			//
			// This loop used to enqueue transaction_sync and event_sync side by
			// side, and nothing re-applied the event-derived subscription status:
			// status_sync was reachable only through full_sync, which no scheduler
			// enqueued. So every night the rebuild wrote status ACTIVE and a
			// timing-only risk verdict, undoing ADR-058's reconciliation — a FROZEN
			// store corrected at onboarding was SAFE again by 03:00 (F134).
			//
			// Adding status_sync flat alongside the others was tried and reverted:
			// the lock is keyed on (app_id, sync_type), so transaction_sync and
			// status_sync hold different locks and run concurrently across the
			// worker pool, which makes the revert intermittent rather than reliable
			// — harder to diagnose, not better.
			//
			// full_sync already does the ordering, in waves: transactions first,
			// then events/status/stores, then the daily snapshot once risk is
			// reconciled. That last ordering is a bonus this loop never had — the
			// flat version let the rebuild write the nightly snapshot BEFORE status
			// reconciliation, so the dashboard disagreed with the risk pages
			// (RISK-1). full_sync now inherits LookbackDays, so the nightly run
			// stays a small delta instead of re-fetching every app's full history.
			job, err := s.queueSyncSvc.EnqueueCatchupSync(ctx, app.ID, partner.UserID, partnerID, entity.SyncJobTypeFullSync, lookbackDays)
			var dup *service.DuplicateActiveJobError
			switch {
			case errors.As(err, &dup):
				// This app gets no nightly from THIS sweep: the watermark is
				// only claimed after every app in this loop has been
				// attempted, so a later tick the same day (before the
				// watermark read gates it out) still gets a chance to retry
				// once the blocking job clears. Logged at Warn, naming the
				// blocking job and how long it has been in the way, because
				// the usual cause is an orphaned row that nothing clears
				// while the process stays up (F139).
				skipped++
				logging.FromContext(ctx).Warn("catch-up full_sync skipped — app already has an active job; it gets no nightly sync today",
					zap.String("app_id", app.ID.String()),
					zap.String("blocking_job_id", dup.Existing.ID.String()),
					zap.String("blocking_job_status", string(dup.Existing.Status)),
					zap.Duration("blocking_job_age", time.Since(dup.Existing.CreatedAt)))
			case err != nil:
				failed++
				logging.FromContext(ctx).Warn("failed to enqueue catch-up full_sync for app", zap.String("app_id", app.ID.String()), zap.Error(err))
			case job != nil:
				jobCount++
			}
		}
	}

	if skipped > 0 || failed > 0 {
		logging.FromContext(ctx).Warn("catch-up did not cover every app",
			zap.Int("enqueued", jobCount),
			zap.Int("skipped_already_active", skipped),
			zap.Int("failed", failed))
	}

	return jobCount
}

// SetTargetHour changes the UTC hour at which the scheduler runs.
func (s *DailyCatchupScheduler) SetTargetHour(hour int) {
	s.targetHour = hour
}

// SetCheckInterval allows customizing the check interval (for testing).
func (s *DailyCatchupScheduler) SetCheckInterval(interval time.Duration) {
	s.checkInterval = interval
}
