package scheduler

import (
	"context"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// AuditRetentionScheduler prunes old audit-log rows once per day.
type AuditRetentionScheduler struct {
	svc      *service.AuditRetentionService
	interval time.Duration
	stopCh   chan struct{}
}

// NewAuditRetentionScheduler creates a daily audit-retention scheduler.
func NewAuditRetentionScheduler(svc *service.AuditRetentionService) *AuditRetentionScheduler {
	return &AuditRetentionScheduler{
		svc:      svc,
		interval: 24 * time.Hour,
		stopCh:   make(chan struct{}),
	}
}

// Start runs an initial prune, then prunes every interval until Stop or ctx is done.
func (s *AuditRetentionScheduler) Start(ctx context.Context) {
	logging.FromContext(ctx).Info("audit retention scheduler started (daily)")
	go func() {
		// Per-iteration recovery, NOT one defer at the top of the goroutine: a
		// top-level recover would return and silently end the schedule after the
		// first panic. Wrapping each run keeps the ticker alive.
		prune := func() {
			defer logging.Recover(ctx, "audit-retention-prune")
			s.svc.PruneOnce(ctx, time.Now().UTC())
		}
		prune()
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.stopCh:
				return
			case <-ticker.C:
				prune()
			}
		}
	}()
}

// Stop halts the scheduler.
func (s *AuditRetentionScheduler) Stop() {
	close(s.stopCh)
}
