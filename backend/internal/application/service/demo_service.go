package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
)

// demoNamePrefix is the minimum server-sourced marker on a demo app.
//
// Stage A ships no client changes, so until Stage B lands the demo app appears
// in the app switcher as an ordinary store. The prefix and the is_demo field in
// the apps response are what keep it from being read as real revenue in the
// meantime. Stage B replaces this with a proper banner.
const demoNamePrefix = "[DEMO] "

// demoAppName is what the switcher shows.
const demoAppName = demoNamePrefix + "Sample App"

// DemoReadModelCleaner clears an app's rows from the Revenue API's
// api_subscription_status table.
//
// Declared here as a port rather than imported from internal/revenue_api because
// that is a separate bounded context; this is the one thing DemoService needs
// from it. The table matters because its app_id had no foreign key until
// migration 000050, so nothing cascaded demo rows away when the app was deleted —
// and it is the table the PUBLIC Revenue API serves from.
type DemoReadModelCleaner interface {
	DeleteByAppID(ctx context.Context, appID uuid.UUID) error
}

// DemoService creates and removes a developer's seeded demo app.
//
// Demo mode used to mean code paths that invented numbers at read time. This
// replaces them with data: an ordinary apps row flagged is_demo, holding real
// subscriptions, transactions and snapshots derived by the PRODUCTION ledger
// rebuild from DemoFixture. Every read path then queries it normally, so the
// demo app cannot disagree with itself and a developer can drill from a KPI into
// the stores behind it.
type DemoService struct {
	appRepo   repository.AppRepository
	txRepo    repository.TransactionRepository
	ledger    *domainservice.LedgerService
	readModel DemoReadModelCleaner
	// now is injectable so tests can seed at a fixed instant; the fixture's dates
	// are all offsets from it.
	now func() time.Time
}

func NewDemoService(
	appRepo repository.AppRepository,
	txRepo repository.TransactionRepository,
	ledger *domainservice.LedgerService,
	readModel DemoReadModelCleaner,
) *DemoService {
	return &DemoService{
		appRepo:   appRepo,
		txRepo:    txRepo,
		ledger:    ledger,
		readModel: readModel,
		now:       func() time.Time { return time.Now().UTC() },
	}
}

// Enable creates the account's demo app, replacing any existing one.
//
// Delete-then-seed rather than unhide, because the fixture's dates are offsets
// from the seeding instant: a demo app left in place for a year shows every store
// months past due, so the dashboard reads as a dead app and the risk column —
// the thing demo mode exists to demonstrate — is uniformly CHURNED. Re-seeding
// also makes the toggle idempotent.
//
// This CANNOT be one database transaction. AppRepository exposes no transaction
// handle and ReplaceForApp opens its own, so Enable spans at least four commits.
// A failure partway through would leave a demo app holding a truncated ledger —
// real rows, wrong numbers, nothing saying so — which is why every error after
// the app row exists deletes it again.
func (s *DemoService) Enable(ctx context.Context, partnerAccountID uuid.UUID) (*entity.App, error) {
	if err := s.Disable(ctx, partnerAccountID); err != nil {
		return nil, fmt.Errorf("failed to clear the previous demo app: %w", err)
	}

	seededAt := s.now()

	// A per-ACCOUNT partner GID, not one shared literal. FindAllByPartnerAppID
	// searches across every account and is what both webhook handlers use to
	// resolve an app from a Shopify payload, so a shared GID would make one
	// account's demo app reachable from another's.
	app := entity.NewApp(
		partnerAccountID,
		"gid://partners/App/lg-demo-"+partnerAccountID.String(),
		demoAppName,
	)
	app.IsDemo = true
	// Nothing to sync: there is no Shopify app behind this row. The schedulers
	// skip demo apps on IsDemo as well, because only sync_service honours this
	// flag and a user can flip it.
	app.TrackingEnabled = false

	if err := s.appRepo.Create(ctx, app); err != nil {
		return nil, fmt.Errorf("failed to create the demo app: %w", err)
	}

	if err := s.seed(ctx, app.ID, seededAt); err != nil {
		// Roll back by hand. A half-seeded demo app is worse than none: its rows
		// are as real as any other app's, so nothing downstream would treat its
		// numbers with suspicion.
		if delErr := s.appRepo.Delete(ctx, app.ID); delErr != nil {
			logging.FromContext(ctx).Error("failed to clean up a half-seeded demo app",
				zap.String("app_id", app.ID.String()), zap.Error(delErr))
		}
		return nil, err
	}

	logging.FromContext(ctx).Info("demo app seeded",
		zap.String("app_id", app.ID.String()),
		zap.String("partner_account_id", partnerAccountID.String()))

	return app, nil
}

// seed writes the fixture's transactions and then lets the production rebuild
// derive the subscriptions, prices, statuses, charge dates, risk states and
// snapshots from them. The order matters: the rebuild re-reads the transactions
// from the repository rather than taking the slice, so the write has to land
// first.
func (s *DemoService) seed(ctx context.Context, appID uuid.UUID, seededAt time.Time) error {
	txs := DemoFixture(seededAt, appID)

	if err := s.txRepo.UpsertBatch(ctx, txs); err != nil {
		return fmt.Errorf("failed to write the demo transactions: %w", err)
	}

	// The production rebuild derives the subscriptions, their prices, statuses,
	// charge dates and risk states. Nothing about the demo app is special-cased
	// downstream because nothing about its data is.
	//
	// This is a fourth unlocked RebuildFromTransactions caller (alongside
	// SyncService's two HTTP-reachable methods and the scheduler), and
	// DemoHandler.Enable reaches it unconditionally — it is not gated by
	// cfg.Queue.Enabled the way SyncHandler now is (see refuseIfQueueOwnsSync).
	// Traced rather than guessed: it is still safe, but not because it is
	// unreachable. Enable() calls entity.NewApp above, which assigns a fresh
	// uuid.New() app.ID on every call (app.go:50) — so two concurrent POST
	// /api/v1/demo requests for the same partner account each rebuild a
	// DIFFERENT appID. There is no shared appID for them to race on, which is
	// exactly the precondition this task's hazard (two workers rebuilding ONE
	// app's ledger) requires. Concurrent calls can still leave the account
	// with two demo apps — Disable() lists-then-deletes IsDemo rows, so two
	// Enable() calls can both see zero or one existing demo app and both
	// create a new one — but that is a bookkeeping duplicate, not ledger
	// corruption, and it is out of this task's scope (logged to future.md).
	if _, err := s.ledger.RebuildFromTransactions(ctx, appID, seededAt); err != nil {
		return fmt.Errorf("failed to rebuild the demo ledger: %w", err)
	}

	// A SEPARATE call, and a required one. RebuildFromTransactions writes exactly
	// one snapshot — today's. Without the historical series every trend line is a
	// single point and GetPeriodMetrics returns Previous == nil for any range
	// before today, which now renders as zeros: a dashboard of flat zeros that
	// looks like a real app with no customers.
	if _, err := s.ledger.BackfillHistoricalSnapshots(ctx, appID, txs); err != nil {
		return fmt.Errorf("failed to backfill the demo snapshot series: %w", err)
	}

	return nil
}

// Disable removes the account's demo app and everything derived from it.
//
// transactions, subscriptions and daily_metrics_snapshot cascade from apps(id).
// api_subscription_status is cleared explicitly: migration 000050 adds the
// foreign key it never had, but this path must not depend on that migration
// having run, and the table is what the PUBLIC Revenue API serves from — demo
// stores surviving there would be returned to API consumers after the developer
// switched demo mode off.
//
// Enabling with no demo app present is not an error, so Enable can call this
// unconditionally.
func (s *DemoService) Disable(ctx context.Context, partnerAccountID uuid.UUID) error {
	apps, err := s.appRepo.FindByPartnerAccountID(ctx, partnerAccountID)
	if err != nil {
		return fmt.Errorf("failed to list apps: %w", err)
	}

	for _, app := range apps {
		if !app.IsDemo {
			continue
		}
		if s.readModel != nil {
			if err := s.readModel.DeleteByAppID(ctx, app.ID); err != nil {
				return fmt.Errorf("failed to clear the demo read model: %w", err)
			}
		}
		if err := s.appRepo.Delete(ctx, app.ID); err != nil {
			return fmt.Errorf("failed to delete the demo app: %w", err)
		}
		logging.FromContext(ctx).Info("demo app removed", zap.String("app_id", app.ID.String()))
	}

	return nil
}

// FindDemoApp returns the account's demo app, or nil when demo mode is off.
func (s *DemoService) FindDemoApp(ctx context.Context, partnerAccountID uuid.UUID) (*entity.App, error) {
	apps, err := s.appRepo.FindByPartnerAccountID(ctx, partnerAccountID)
	if err != nil {
		return nil, err
	}
	for _, app := range apps {
		if app.IsDemo {
			return app, nil
		}
	}
	return nil, nil
}
