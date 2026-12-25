package scheduler

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
)

// SyncScheduler handles scheduled synchronization of transactions
type SyncScheduler struct {
	syncService *service.SyncService
	partnerRepo repository.PartnerAccountRepository
	interval    time.Duration
	stopCh      chan struct{}
	doneCh      chan struct{}

	// started reports whether run() ever began (and will therefore ever close
	// doneCh). Start() unconditionally refuses to start (see its comment) —
	// today, nothing calls run() at all, so doneCh is never closed. Stop()
	// used to block on <-doneCh regardless, which is a guaranteed deadlock IF
	// anything ever calls Stop() without run() having started: the drain list
	// in main.go now does exactly that, with no timeout, so a caller reaching
	// Stop() on a never-started scheduler would hang shutdown to SIGKILL.
	started atomic.Bool
}

// NewSyncScheduler creates a new SyncScheduler with 12-hour interval
func NewSyncScheduler(
	syncService *service.SyncService,
	partnerRepo repository.PartnerAccountRepository,
) *SyncScheduler {
	return &SyncScheduler{
		syncService: syncService,
		partnerRepo: partnerRepo,
		interval:    12 * time.Hour,
		stopCh:      make(chan struct{}),
		doneCh:      make(chan struct{}),
	}
}

// Start begins the scheduler.
//
// Returns an error naming QUEUE_ENABLED and stating that SyncService has no
// mutual exclusion. Unlike the other schedulers (audit, catchup, notification,
// fx_rate), this one is guarded: it must refuse rather than start unsafely,
// because it drives a pre-queue sync path with no lock manager. The refusal is
// non-fatal *here* (never called if Queue.Enabled=true in production), but it is
// fatal *at the boot site* (main.go:362-363), which is correct — booting without the
// nightly sync is the failure mode this guard exists to close.
func (s *SyncScheduler) Start(ctx context.Context) error {
	return fmt.Errorf("refusing to start sync scheduler: set QUEUE_ENABLED=true (default) or accept the risk — SyncService has no mutual exclusion for multi-instance use")
}

// Stop gracefully stops the scheduler. It returns immediately if run() was
// never started — closing stopCh and waiting on doneCh would otherwise block
// forever, since nothing is listening on stopCh and nothing will ever close
// doneCh.
func (s *SyncScheduler) Stop() {
	if !s.started.Load() {
		return
	}
	close(s.stopCh)
	<-s.doneCh
}

func (s *SyncScheduler) run(ctx context.Context) {
	s.started.Store(true)
	defer close(s.doneCh)

	// Per-iteration recovery: a recover at the top of run() would RETURN, silently
	// ending the schedule after one panic. Wrapping each tick keeps it alive.
	tick := func() {
		defer logging.Recover(ctx, "sync-scheduler-tick")
		s.syncAll(ctx)
	}

	// Calculate time until next 00:00 or 12:00 UTC
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	// Run initial sync
	tick()

	for {
		select {
		case <-ticker.C:
			tick()
		case <-s.stopCh:
			logging.FromContext(ctx).Info("sync scheduler stopped")
			return
		case <-ctx.Done():
			logging.FromContext(ctx).Info("sync scheduler context cancelled")
			return
		}
	}
}

func (s *SyncScheduler) syncAll(ctx context.Context) {
	logging.FromContext(ctx).Info("starting scheduled sync")

	// Get all unique partner account IDs from apps
	partnerAccountIDs, err := s.getPartnerAccountIDs(ctx)
	if err != nil {
		logging.FromContext(ctx).Error("failed to get partner accounts", zap.Error(err))
		return
	}

	for _, partnerAccountID := range partnerAccountIDs {
		results, err := s.syncService.SyncAllApps(ctx, partnerAccountID)
		if err != nil {
			logging.FromContext(ctx).Warn("failed to sync apps for partner", zap.String("partner_id", partnerAccountID.String()), zap.Error(err))
			continue
		}

		for _, result := range results {
			if result.Error != nil {
				logging.FromContext(ctx).Warn("sync error for app", zap.String("app_name", result.AppName), zap.Error(result.Error))
			} else {
				logging.FromContext(ctx).Info("synced transactions for app", zap.Int("count", result.TransactionCount), zap.String("app_name", result.AppName))
			}
		}
	}

	logging.FromContext(ctx).Info("scheduled sync completed")
}

func (s *SyncScheduler) getPartnerAccountIDs(ctx context.Context) ([]uuid.UUID, error) {
	return s.partnerRepo.GetAllIDs(ctx)
}

// SetInterval allows customizing the sync interval (for testing)
func (s *SyncScheduler) SetInterval(interval time.Duration) {
	s.interval = interval
}

// RunOnce performs a single sync cycle (for testing)
func (s *SyncScheduler) RunOnce(ctx context.Context) {
	s.syncAll(ctx)
}
