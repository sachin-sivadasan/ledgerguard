package processors

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/external"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
)

// StatusProcessor handles status_sync jobs (enrich subscription status from events)
type StatusProcessor struct {
	eventFetcher service.EventFetcher
	subRepo      repository.SubscriptionRepository
	appRepo      repository.AppRepository
	partnerRepo  repository.PartnerAccountRepository
	decryptor    queue.Decryptor
	syncJobRepo  repository.SyncJobRepository
	lockManager  *queue.LockManager
	progress     *queue.ProgressTracker

	// Optional. When set, the Revenue API read model is republished after this
	// wave corrects any status — see the call site for why that matters (F136).
	readModelBuilder ReadModelRebuilder
}

// WithReadModelBuilder republishes the Revenue API read model after a status
// correction. Mirrors TransactionProcessor's setter.
func (p *StatusProcessor) WithReadModelBuilder(b ReadModelRebuilder) *StatusProcessor {
	p.readModelBuilder = b
	return p
}

func NewStatusProcessor(
	eventFetcher service.EventFetcher,
	subRepo repository.SubscriptionRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
	decryptor queue.Decryptor,
	syncJobRepo repository.SyncJobRepository,
	lockManager *queue.LockManager,
	progress *queue.ProgressTracker,
) *StatusProcessor {
	return &StatusProcessor{
		eventFetcher: eventFetcher,
		subRepo:      subRepo,
		appRepo:      appRepo,
		partnerRepo:  partnerRepo,
		decryptor:    decryptor,
		syncJobRepo:  syncJobRepo,
		lockManager:  lockManager,
		progress:     progress,
	}
}

func (p *StatusProcessor) Type() string { return entity.SyncJobTypeStatusSync }

func (p *StatusProcessor) Process(ctx context.Context, payload *queue.SyncJobPayload) error {
	ctx, lg := jobLogger(ctx, "StatusProcessor", payload)

	pCtx, err := queue.PrepareProcessorContext(ctx, payload, p.appRepo, p.partnerRepo, p.decryptor)
	if err != nil {
		return err
	}

	subscriptions, err := p.subRepo.FindByAppID(ctx, payload.AppID)
	if err != nil {
		return fmt.Errorf("failed to find subscriptions: %w", err)
	}

	lg.Info("processing subscriptions", zap.Int("count", len(subscriptions)))

	fetchCtx := external.WithOrganizationID(ctx, pCtx.OrganizationID)

	p.progress.Update(ctx, payload.JobID, queue.Progress{
		Total:   len(subscriptions),
		Message: fmt.Sprintf("Enriching status for %d subscriptions...", len(subscriptions)),
	})

	updated := 0
	failed := 0 // shops whose status could not be refreshed (fetch or upsert error)
	for i, sub := range subscriptions {
		if sub.ShopifyShopGID == "" {
			lg.Warn("skipping subscription — no ShopifyShopGID", zap.String("subscription_id", sub.ID.String()))
			continue
		}

		if cancelled, _ := p.lockManager.IsCancelled(ctx, payload.JobID); cancelled {
			return fmt.Errorf("job cancelled")
		}

		events, err := p.eventFetcher.FetchAppEvents(fetchCtx, pCtx.OrganizationID, pCtx.AccessToken, pCtx.App.PartnerAppID, sub.ShopifyShopGID)
		if err != nil {
			lg.Warn("error fetching events for shop", zap.String("shop_gid", sub.ShopifyShopGID), zap.Error(err))
			failed++
			continue
		}

		// Reconcile the event-derived status against billing reality: a terminal
		// CANCELLED/UNINSTALLED only churns when no recurring charge is dated after
		// the event (else it's a plan-change/stale cancel), and risk is re-derived
		// from charge recency so a refresh never leaves a stale ACTIVE/CHURNED mix.
		newStatus, statusAt := external.GetLatestSubscriptionStatusWithTime(events)
		if sub.ApplyEventStatus(newStatus, statusAt, time.Now().UTC()) {
			if err := p.subRepo.Upsert(ctx, sub); err != nil {
				lg.Warn("error persisting status for shop", zap.String("shop_gid", sub.ShopifyShopGID), zap.Error(err))
				failed++
				continue
			}
			updated++
		}

		p.progress.Update(ctx, payload.JobID, queue.Progress{
			Total:     len(subscriptions),
			Completed: i + 1,
			Message:   fmt.Sprintf("Processed %d/%d subscriptions", i+1, len(subscriptions)),
		})

		// Periodic stdout heartbeat — the per-shop loop is the slow part of Wave 2
		// (one Partner-API fetch per shop) and would otherwise be silent for minutes.
		if (i+1)%500 == 0 {
			lg.Info("reconcile progress",
				zap.Int("processed", i+1),
				zap.Int("total", len(subscriptions)),
				zap.Int("updated", updated),
				zap.Int("failed", failed))
		}
	}

	// Republish the Revenue API read model if this wave changed anything.
	//
	// ReadModelBuilder.RebuildForApp runs in transaction_sync (full-sync Wave 1)
	// and nothing re-ran it after this wave, so api_subscription_status was
	// computed from the PRE-correction rows: a store this wave just moved to
	// FROZEN was still published to paying API consumers as
	// is_paid_current_cycle = true until the next night's Wave 1 (F136).
	//
	// Only when updated > 0 — with nothing changed the read model already
	// matches, and a rebuild per app per night is not free.
	if updated > 0 && p.readModelBuilder != nil {
		if err := p.readModelBuilder.RebuildForApp(ctx, payload.AppID); err != nil {
			// Non-fatal, matching Wave 1 — but Warn, because the consequence is
			// that consumers keep reading the pre-correction values.
			lg.Warn("failed to republish read model after status correction; the Revenue API will serve pre-correction values until the next rebuild",
				zap.Int("corrected", updated), zap.Error(err))
		} else {
			lg.Info("republished read model after status correction", zap.Int("corrected", updated))
		}
	}

	// Surface partial failures: without the old 10-sub cap the per-shop loop now spans the
	// whole account, so a swallowed fetch/upsert error must not masquerade as a clean sync
	// (e.g. a token expiring mid-run would otherwise silently leave stale statuses).
	doneMsg := fmt.Sprintf("Updated %d subscription statuses", updated)
	if failed > 0 {
		doneMsg = fmt.Sprintf("Updated %d statuses, %d shops failed (see logs)", updated, failed)
		lg.Warn("some shops failed to refresh",
			zap.Int("failed", failed),
			zap.Int("total", len(subscriptions)))
	}
	// completed_items must mean WORK DONE. This wrote len(subscriptions)
	// regardless of its own `updated` and `failed` tallies, so a wave in which
	// every shop's fetch failed still persisted "all subscriptions completed"
	// (F98). `updated + failed` is what this loop actually resolved; the
	// remainder are shops it skipped (no ShopifyShopGID) or that needed no
	// change.
	p.progress.ForceUpdate(ctx, payload.JobID, queue.Progress{
		Total:     len(subscriptions),
		Completed: len(subscriptions) - failed,
		Message:   doneMsg,
	})

	lg.Info("updated subscription statuses",
		zap.Int("updated", updated),
		zap.Int("failed", failed))
	return nil
}
