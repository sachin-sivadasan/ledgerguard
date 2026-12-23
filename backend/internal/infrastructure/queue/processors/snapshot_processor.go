package processors

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
)

// SnapshotProcessor handles snapshot_sync jobs (backfill historical snapshots)
type SnapshotProcessor struct {
	txRepo      repository.TransactionRepository
	appRepo     repository.AppRepository
	partnerRepo repository.PartnerAccountRepository
	decryptor   queue.Decryptor
	ledger      service.LedgerRebuilder
	syncJobRepo repository.SyncJobRepository
	lockManager *queue.LockManager
	progress    *queue.ProgressTracker
}

func NewSnapshotProcessor(
	txRepo repository.TransactionRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
	decryptor queue.Decryptor,
	ledger service.LedgerRebuilder,
	syncJobRepo repository.SyncJobRepository,
	lockManager *queue.LockManager,
	progress *queue.ProgressTracker,
) *SnapshotProcessor {
	return &SnapshotProcessor{
		txRepo:      txRepo,
		appRepo:     appRepo,
		partnerRepo: partnerRepo,
		decryptor:   decryptor,
		ledger:      ledger,
		syncJobRepo: syncJobRepo,
		lockManager: lockManager,
		progress:    progress,
	}
}

func (p *SnapshotProcessor) Type() string { return entity.SyncJobTypeSnapshotSync }

func (p *SnapshotProcessor) Process(ctx context.Context, payload *queue.SyncJobPayload) error {
	ctx, lg := jobLogger(ctx, "SnapshotProcessor", payload)

	p.progress.Update(ctx, payload.JobID, queue.Progress{Message: "Loading transactions for snapshots..."})

	now := time.Now().UTC()
	// Backfill snapshots across the app's ENTIRE stored history — see
	// SyncHistoryStart.
	//
	// payload.LookbackDays is deliberately IGNORED here, and must stay ignored.
	// ADR-059 puts a lookback on this payload (the nightly catch-up now arrives as
	// a full_sync carrying one), so the field is present and looks applicable.
	// Wiring it into the call below would make BackfillHistoricalSnapshots see a
	// two-day window and then ON CONFLICT DO UPDATE each correct historical
	// snapshot with one computed from it, showing up weeks later as a cliff in a
	// trend chart. TestSnapshotProcessor_IgnoresTheLookbackWindow guards this.
	//
	// Note what the hazard actually is. The overwrite is NOT the problem — this
	// table is a derived cache and the full replay overwrites every row on every
	// sync by design (ADR-062, F92; the comment here used to call it an audit
	// trail "never deleted", which it never was). The problem is the WINDOW: each
	// day's metrics are cumulative over the transactions up to that day, so a
	// two-day input set does not yield a subset of the right rows, it yields
	// wrong ones. Correct replay depends on full history, not on never rewriting.
	transactions, err := p.txRepo.FindByAppID(ctx, payload.AppID, domainservice.SyncHistoryStart, now)
	if err != nil {
		return fmt.Errorf("failed to load transactions: %w", err)
	}

	if cancelled, _ := p.lockManager.IsCancelled(ctx, payload.JobID); cancelled {
		return fmt.Errorf("job cancelled")
	}

	if len(transactions) == 0 {
		p.progress.ForceUpdate(ctx, payload.JobID, queue.Progress{Message: "No transactions for snapshots"})
		return nil
	}

	p.progress.Update(ctx, payload.JobID, queue.Progress{
		Total:   len(transactions),
		Message: "Backfilling historical snapshots...",
	})

	snapshotCount, err := p.ledger.BackfillHistoricalSnapshots(ctx, payload.AppID, transactions)
	if err != nil {
		return fmt.Errorf("failed to backfill snapshots: %w", err)
	}

	// Overwrite TODAY's snapshot from the CURRENT (status-reconciled) subscriptions.
	// The backfill derives every day's risk by replaying transactions (charge-recency
	// only); this Wave-3 step — running after status_sync — makes today's Dashboard
	// KPIs match the reconciled Subscriptions/Risk pages (RISK-1 convergence).
	if err := p.ledger.RefreshTodaySnapshot(ctx, payload.AppID); err != nil {
		return fmt.Errorf("failed to refresh today's snapshot: %w", err)
	}

	p.progress.ForceUpdate(ctx, payload.JobID, queue.Progress{
		Total:     snapshotCount,
		Completed: snapshotCount,
		Message:   fmt.Sprintf("Backfilled %d snapshots", snapshotCount),
	})

	lg.Info("backfilled snapshots", zap.Int("count", snapshotCount))
	return nil
}
