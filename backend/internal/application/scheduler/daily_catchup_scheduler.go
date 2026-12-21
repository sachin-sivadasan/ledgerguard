package scheduler

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
)

// catchupEnqueuer is the one QueueSyncService method this loop uses, as a port
// so the loop's app filter can be tested. *service.QueueSyncService satisfies it.
type catchupEnqueuer interface {
	EnqueueCatchupSync(ctx context.Context, appID, userID, partnerAccountID uuid.UUID, jobType string, lookbackDays int) (*entity.SyncJob, error)
}

// DailyCatchupScheduler syncs the last N days of transactions and events
// to fill gaps caused by missed webhooks or downtime.
type DailyCatchupScheduler struct {
	queueSyncSvc  catchupEnqueuer
	appRepo       repository.AppRepository
	partnerRepo   repository.PartnerAccountRepository
	targetHour    int // UTC hour to run (default 3)
	lookbackDays  int // days to look back (default 2)
	checkInterval time.Duration
	lastRunDate   string // YYYY-MM-DD to avoid double-runs
	stopCh        chan struct{}
	doneCh        chan struct{}
}

// NewDailyCatchupScheduler creates a new DailyCatchupScheduler.
func NewDailyCatchupScheduler(
	queueSyncSvc catchupEnqueuer,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *DailyCatchupScheduler {
	return &DailyCatchupScheduler{
		queueSyncSvc:  queueSyncSvc,
		appRepo:       appRepo,
		partnerRepo:   partnerRepo,
		targetHour:    3,
		lookbackDays:  2,
		checkInterval: 15 * time.Minute,
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
	}
}

// Start begins the scheduler loop.
func (s *DailyCatchupScheduler) Start(ctx context.Context) {
	go s.run(ctx)
}

// Stop gracefully stops the scheduler.
func (s *DailyCatchupScheduler) Stop() {
	close(s.stopCh)
	<-s.doneCh
}

func (s *DailyCatchupScheduler) run(ctx context.Context) {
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
	now := time.Now().UTC()
	if now.Hour() != s.targetHour {
		return
	}

	today := now.Format("2006-01-02")
	if today == s.lastRunDate {
		return
	}

	s.lastRunDate = today
	logging.FromContext(ctx).Info("running daily catchup sync", zap.Int("hour", s.targetHour), zap.Int("lookback_days", s.lookbackDays))

	count := s.enqueueAll(ctx, s.lookbackDays)
	logging.FromContext(ctx).Info("daily catchup complete", zap.Int("count", count))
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
	for _, partnerID := range partnerIDs {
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

			// Enqueue transaction_sync with lookback
			if job, err := s.queueSyncSvc.EnqueueCatchupSync(ctx, app.ID, partner.UserID, partnerID, entity.SyncJobTypeTransactionSync, lookbackDays); err != nil {
				logging.FromContext(ctx).Warn("failed to enqueue transaction_sync for app", zap.String("app_id", app.ID.String()), zap.Error(err))
			} else if job != nil {
				jobCount++
			}

			// NOT enqueued here: status_sync, which is what re-applies the
			// event-derived subscription status and the cancel-trap defence. Its
			// absence means the two jobs below undo that reconciliation nightly
			// (F134) — the rebuild writes status ACTIVE and a timing-only risk
			// verdict, unconditionally.
			//
			// Adding it flat, alongside the other two, does NOT fix it and was tried:
			// the lock is keyed on (app_id, sync_type), so transaction_sync and
			// status_sync hold different locks and run concurrently across the worker
			// pool. Ordering is why full_sync_processor uses waves — read its Wave 2
			// comment. A flat enqueue converts a reliable nightly revert into an
			// intermittent one, which is worse.
			//
			// Enqueueing a catch-up full_sync instead would order correctly but drops
			// the lookback: NewChildSyncJob does not carry LookbackDays, and
			// transaction_processor reads it from the payload, so every app would
			// re-fetch its entire history every night. The fix needs either wave
			// support in this loop or lookback propagation into full_sync's children,
			// and is tracked as F134 rather than guessed at here.

			// Enqueue event_sync with lookback
			if job, err := s.queueSyncSvc.EnqueueCatchupSync(ctx, app.ID, partner.UserID, partnerID, entity.SyncJobTypeEventSync, lookbackDays); err != nil {
				logging.FromContext(ctx).Warn("failed to enqueue event_sync for app", zap.String("app_id", app.ID.String()), zap.Error(err))
			} else if job != nil {
				jobCount++
			}
		}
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
