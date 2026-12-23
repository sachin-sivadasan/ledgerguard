package processors

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// storeBrandWorkers controls concurrent HTTP fetches.
// Bounded by: mock server throughput (single-threaded Ruby) and
// DB pool (25 max conns shared with other handlers/workers).
const storeBrandWorkers = 10

// StoreProcessor handles store_sync jobs (fetch shop brand data/logos)
type StoreProcessor struct {
	brandFetcher service.ShopBrandFetcher
	shopRepo     repository.ShopRepository
	subRepo      repository.SubscriptionRepository
	appRepo      repository.AppRepository
	partnerRepo  repository.PartnerAccountRepository
	decryptor    queue.Decryptor
	syncJobRepo  repository.SyncJobRepository
	lockManager  *queue.LockManager
	progress     *queue.ProgressTracker
}

func NewStoreProcessor(
	brandFetcher service.ShopBrandFetcher,
	shopRepo repository.ShopRepository,
	subRepo repository.SubscriptionRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
	decryptor queue.Decryptor,
	syncJobRepo repository.SyncJobRepository,
	lockManager *queue.LockManager,
	progress *queue.ProgressTracker,
) *StoreProcessor {
	return &StoreProcessor{
		brandFetcher: brandFetcher,
		shopRepo:     shopRepo,
		subRepo:      subRepo,
		appRepo:      appRepo,
		partnerRepo:  partnerRepo,
		decryptor:    decryptor,
		syncJobRepo:  syncJobRepo,
		lockManager:  lockManager,
		progress:     progress,
	}
}

func (p *StoreProcessor) Type() string { return entity.SyncJobTypeStoreSync }

func (p *StoreProcessor) Process(ctx context.Context, payload *queue.SyncJobPayload) error {
	ctx, lg := jobLogger(ctx, "StoreProcessor", payload)

	// Existence guard: fail fast if the app is gone (brand fetch below has no app dep).
	if _, err := p.appRepo.FindByID(ctx, payload.AppID); err != nil {
		return fmt.Errorf("failed to find app %s: %w", payload.AppID, err)
	}

	subscriptions, err := p.subRepo.FindByAppID(ctx, payload.AppID)
	if err != nil {
		return fmt.Errorf("failed to find subscriptions: %w", err)
	}

	// Collect unique domains
	domainSet := make(map[string]bool)
	for _, sub := range subscriptions {
		if sub.MyshopifyDomain != "" {
			domainSet[sub.MyshopifyDomain] = true
		}
	}

	domains := make([]string, 0, len(domainSet))
	for d := range domainSet {
		domains = append(domains, d)
	}

	if len(domains) == 0 {
		p.progress.ForceUpdate(ctx, payload.JobID, queue.Progress{Message: "No domains to fetch brands for"})
		return nil
	}

	// Check which domains already exist
	existing, err := p.shopRepo.FindByDomains(ctx, domains)
	if err != nil {
		return fmt.Errorf("failed to check existing shops: %w", err)
	}

	// Filter to new domains only
	var newDomains []string
	for _, d := range domains {
		if _, found := existing[d]; !found {
			newDomains = append(newDomains, d)
		}
	}

	if len(newDomains) == 0 {
		p.progress.ForceUpdate(ctx, payload.JobID, queue.Progress{Message: "All shop brands already fetched"})
		return nil
	}

	p.progress.Update(ctx, payload.JobID, queue.Progress{
		Total:   len(newDomains),
		Message: fmt.Sprintf("Fetching brand data for %d new domains...", len(newDomains)),
	})

	// Use concurrent workers for large domain lists (whale persona: 50K shops)
	var fetched atomic.Int32
	var completed atomic.Int32
	// failed: this processor had no failure counter, unlike status_sync and
	// event_sync (F100b).
	var failed atomic.Int32
	sem := make(chan struct{}, storeBrandWorkers)
	var wg sync.WaitGroup

	for _, domain := range newDomains {
		select {
		case <-ctx.Done():
			wg.Wait()
			return ctx.Err()
		default:
		}

		if int(completed.Load())%500 == 0 {
			if cancelled, _ := p.lockManager.IsCancelled(ctx, payload.JobID); cancelled {
				wg.Wait()
				return fmt.Errorf("job cancelled")
			}
		}

		wg.Add(1)
		sem <- struct{}{}
		go func(d string) {
			defer wg.Done()
			defer func() { <-sem }()
			defer logging.Recover(ctx, "store-processor-brand-fetch")

			shop, err := p.brandFetcher.FetchBrand(ctx, d)
			if err != nil {
				// This processor had NO failure counter at all; a failed fetch
				// or upsert was a bare return, so the fan-out could lose every
				// shop and report nothing (F100b).
				failed.Add(1)
				completed.Add(1)
				return
			}
			if err := p.shopRepo.Upsert(ctx, shop); err != nil {
				failed.Add(1)
				completed.Add(1)
				return
			}
			fetched.Add(1)
			done := int(completed.Add(1))

			if done%500 == 0 || done == len(newDomains) {
				p.progress.Update(ctx, payload.JobID, queue.Progress{
					Total:     len(newDomains),
					Completed: done,
					Message:   fmt.Sprintf("Fetched %d/%d shop brands (%d successful)", done, len(newDomains), fetched.Load()),
				})
			}
		}(domain)
	}

	wg.Wait()

	totalFetched := int(fetched.Load())
	totalFailed := int(failed.Load())

	// completed_items must mean WORK DONE. This persisted len(newDomains)
	// unconditionally while the real count went only to the message and the
	// log, so a run in which every brand fetch failed stored `500/500` and
	// `completed` (F98).
	doneMsg := fmt.Sprintf("Fetched %d of %d shop brands", totalFetched, len(newDomains))
	if totalFailed > 0 {
		doneMsg = fmt.Sprintf("Fetched %d of %d shop brands, %d failed (see logs)", totalFetched, len(newDomains), totalFailed)
		lg.Warn("some shop brands failed to fetch",
			zap.Int("failed", totalFailed), zap.Int("total", len(newDomains)))
	}
	p.progress.ForceUpdate(ctx, payload.JobID, queue.Progress{
		Total:     len(newDomains),
		Completed: totalFetched,
		Message:   doneMsg,
	})

	lg.Info("fetched brands",
		zap.Int("fetched", totalFetched),
		zap.Int("total", len(newDomains)))
	return nil
}
