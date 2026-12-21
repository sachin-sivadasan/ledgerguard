package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
)

type demoHarness struct {
	svc          *DemoService
	appRepo      *mockAppRepoForDemo
	txRepo       *mockTxRepoForDemo
	subRepo      *mockSubscriptionRepoForDemo
	snapshotRepo *mockSnapshotRepoForDemo
	readModel    *mockReadModelCleaner
	accountID    uuid.UUID
	now          time.Time
}

func newDemoHarness(t *testing.T) *demoHarness {
	t.Helper()
	h := &demoHarness{
		appRepo:      &mockAppRepoForDemo{},
		txRepo:       &mockTxRepoForDemo{},
		subRepo:      &mockSubscriptionRepoForDemo{},
		snapshotRepo: &mockSnapshotRepoForDemo{},
		readModel:    &mockReadModelCleaner{},
		accountID:    uuid.New(),
		now:          time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC),
	}
	// The apps row's ON DELETE CASCADE is part of how Disable works, so the mock
	// has to honour it or the test measures a world that does not exist.
	h.appRepo.cascade = func(appID uuid.UUID) {
		var keptTxs []*entity.Transaction
		for _, tx := range h.txRepo.transactions {
			if tx.AppID != appID {
				keptTxs = append(keptTxs, tx)
			}
		}
		h.txRepo.transactions = keptTxs

		var keptSubs []*entity.Subscription
		for _, sub := range h.subRepo.replaced {
			if sub.AppID != appID {
				keptSubs = append(keptSubs, sub)
			}
		}
		h.subRepo.replaced = keptSubs

		var keptSnaps []*entity.DailyMetricsSnapshot
		for _, snap := range h.snapshotRepo.snapshots {
			if snap.AppID != appID {
				keptSnaps = append(keptSnaps, snap)
			}
		}
		h.snapshotRepo.snapshots = keptSnaps
	}

	// WithSnapshotRepository is not optional here: without it BOTH snapshot paths
	// silently no-op and the demo app gets no metrics at all.
	ledger := domainservice.NewLedgerService(h.txRepo, h.subRepo).WithSnapshotRepository(h.snapshotRepo)
	h.svc = NewDemoService(h.appRepo, h.txRepo, ledger, h.readModel)
	h.svc.now = func() time.Time { return h.now }
	return h
}

func (h *demoHarness) demoApps(t *testing.T) []*entity.App {
	t.Helper()
	apps, err := h.appRepo.FindByPartnerAccountID(context.Background(), h.accountID)
	if err != nil {
		t.Fatalf("list apps: %v", err)
	}
	var out []*entity.App
	for _, a := range apps {
		if a.IsDemo {
			out = append(out, a)
		}
	}
	return out
}

// Enabling demo mode twice must leave one demo app, not two. The toggle is a
// switch, not an append, and a developer who double-taps it would otherwise see
// their sample data doubled — and, because the second app is just as real as the
// first, would have no way to tell which to delete.
func TestDemoService_EnableIsIdempotent(t *testing.T) {
	h := newDemoHarness(t)
	ctx := context.Background()

	first, err := h.svc.Enable(ctx, h.accountID)
	if err != nil {
		t.Fatalf("first enable: %v", err)
	}
	second, err := h.svc.Enable(ctx, h.accountID)
	if err != nil {
		t.Fatalf("second enable: %v", err)
	}

	if got := h.demoApps(t); len(got) != 1 {
		t.Fatalf("expected exactly 1 demo app after two enables, got %d", len(got))
	}
	if first.ID == second.ID {
		t.Error("the second enable reused the first app's row; it must delete and re-seed so the dates are fresh")
	}
	for _, tx := range h.txRepo.transactions {
		if tx.AppID != second.ID {
			t.Errorf("a transaction from the first seeding survived (app_id %s, current demo app %s)", tx.AppID, second.ID)
		}
	}
}

// The reason enable re-seeds rather than unhiding: the fixture's dates are
// offsets from the moment of seeding. A demo app left in place for a year shows
// every store months past due, so the dashboard reads as a dead app and the risk
// column — the thing demo mode exists to demonstrate — is uniformly CHURNED.
func TestDemoService_EnableReseedsRatherThanReusing(t *testing.T) {
	h := newDemoHarness(t)
	ctx := context.Background()

	if _, err := h.svc.Enable(ctx, h.accountID); err != nil {
		t.Fatalf("enable: %v", err)
	}
	before := map[string]time.Time{}
	for _, sub := range h.subRepo.replaced {
		before[sub.MyshopifyDomain] = *sub.ExpectedNextChargeDate
	}

	h.now = h.now.AddDate(1, 0, 0)
	if _, err := h.svc.Enable(ctx, h.accountID); err != nil {
		t.Fatalf("re-enable: %v", err)
	}

	moved := 0
	for _, sub := range h.subRepo.replaced {
		if was, ok := before[sub.MyshopifyDomain]; ok && !was.Equal(*sub.ExpectedNextChargeDate) {
			moved++
		}
	}
	if moved != len(before) || moved == 0 {
		t.Errorf("only %d of %d stores moved their charge dates after re-seeding a year later", moved, len(before))
	}
}

// RebuildFromTransactions writes exactly ONE snapshot — today's. The trend series
// comes from BackfillHistoricalSnapshots, a separate method that takes the
// transactions as an argument, and Enable has to call both.
//
// With only the rebuild, every trend line in the demo is a single point and
// GetPeriodMetrics returns Previous == nil for any range before today — which,
// now that the fabrication is deleted, renders as zeros. The demo app would show
// a dashboard of flat zeros, which is a worse lie than the invented numbers it
// replaced, because it looks like a real app with no customers.
func TestDemoService_EnableWritesASnapshotSeries(t *testing.T) {
	h := newDemoHarness(t)

	if _, err := h.svc.Enable(context.Background(), h.accountID); err != nil {
		t.Fatalf("enable: %v", err)
	}

	if len(h.snapshotRepo.snapshots) < 2 {
		t.Fatalf("got %d snapshots; RebuildFromTransactions alone writes one, so the historical backfill was not called", len(h.snapshotRepo.snapshots))
	}
	if h.snapshotRepo.batchCalls == 0 {
		t.Error("no batch upsert — BackfillHistoricalSnapshots writes the series through UpsertBatch")
	}

	distinct := map[string]bool{}
	for _, s := range h.snapshotRepo.snapshots {
		distinct[s.Date.Format("2006-01-02")] = true
	}
	if len(distinct) < 2 {
		t.Errorf("snapshots cover only %d distinct dates; a trend needs a series", len(distinct))
	}
}

// Disabling demo mode deletes the demo app, and everything that hangs off it has
// to go with it. transactions, subscriptions and daily_metrics_snapshot cascade
// from apps(id). api_subscription_status does NOT — its app_id was a bare UUID
// with no foreign key from migration 000013 until 000050 added one — and it is
// the table the PUBLIC Revenue API reads from. Without an explicit delete the
// demo stores keep being served to API consumers after the developer switched
// demo mode off.
func TestDemoService_DisableRemovesEverythingIncludingTheReadModel(t *testing.T) {
	h := newDemoHarness(t)
	ctx := context.Background()

	app, err := h.svc.Enable(ctx, h.accountID)
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	if err := h.svc.Disable(ctx, h.accountID); err != nil {
		t.Fatalf("disable: %v", err)
	}

	if got := h.demoApps(t); len(got) != 0 {
		t.Errorf("expected no demo app after disable, got %d", len(got))
	}
	if len(h.appRepo.deleted) == 0 || h.appRepo.deleted[len(h.appRepo.deleted)-1] != app.ID {
		t.Errorf("the demo app row was not deleted (deleted: %v)", h.appRepo.deleted)
	}

	var cleared bool
	for _, id := range h.readModel.cleared {
		if id == app.ID {
			cleared = true
		}
	}
	if !cleared {
		t.Error("api_subscription_status was not cleared for the demo app; the public Revenue API would keep serving its stores")
	}
}

// The failure that matters most: a bug here corrupts a paying developer's real
// data, not a sample.
func TestDemoService_NeverTouchesARealApp(t *testing.T) {
	h := newDemoHarness(t)
	ctx := context.Background()

	real := entity.NewApp(h.accountID, "gid://partners/App/4599915", "Real App")
	if err := h.appRepo.Create(ctx, real); err != nil {
		t.Fatalf("seed real app: %v", err)
	}
	// Give the real app actual subscriptions and snapshots. Without them the
	// seeder's ReplaceForApp and the cascade are never asked to leave anything
	// alone, so the test would pass against a repository that clobbered every app.
	realSub := &entity.Subscription{ID: uuid.New(), AppID: real.ID, MyshopifyDomain: "real-store.myshopify.com", BasePriceCents: 1000}
	if err := h.subRepo.ReplaceForApp(ctx, real.ID, []*entity.Subscription{realSub}); err != nil {
		t.Fatalf("seed real subscriptions: %v", err)
	}
	h.snapshotRepo.snapshots = append(h.snapshotRepo.snapshots, &entity.DailyMetricsSnapshot{AppID: real.ID, Date: h.now, ActiveMRRCents: 1000})

	if _, err := h.svc.Enable(ctx, h.accountID); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if err := h.svc.Disable(ctx, h.accountID); err != nil {
		t.Fatalf("disable: %v", err)
	}

	apps, _ := h.appRepo.FindByPartnerAccountID(ctx, h.accountID)
	if len(apps) != 1 || apps[0].ID != real.ID {
		t.Fatalf("the real app did not survive the toggle: %v", apps)
	}
	for _, id := range h.appRepo.deleted {
		if id == real.ID {
			t.Error("Disable deleted the real app")
		}
	}
	for _, id := range h.readModel.cleared {
		if id == real.ID {
			t.Error("Disable cleared the real app's read model rows")
		}
	}

	// One variable per claim. These were a single reused `survived` flag, which
	// the subscription loop set to true — so the snapshot assertion below could
	// never fire, and an unscoped snapshot write that wiped every app's rows
	// passed. Exactly the dead-assertion shape this file has now hit three times.
	var subSurvived, snapSurvived bool
	for _, sub := range h.subRepo.replaced {
		if sub.AppID == real.ID && sub.MyshopifyDomain == realSub.MyshopifyDomain {
			subSurvived = true
		}
	}
	if !subSurvived {
		t.Errorf("the real app's subscriptions were destroyed by the demo toggle (remaining: %d)", len(h.subRepo.replaced))
	}
	for _, snap := range h.snapshotRepo.snapshots {
		if snap.AppID == real.ID {
			snapSurvived = true
		}
	}
	if !snapSurvived {
		t.Errorf("the real app's snapshots were destroyed by the demo toggle (remaining: %d)", len(h.snapshotRepo.snapshots))
	}
}

// The rollback's later branches. TestDemoService_FailedEnableLeavesNothingBehind
// covers the FIRST failure point, where no child rows exist yet; these two are
// the interesting ones, because by then the transactions (and for the backfill,
// the subscriptions too) are already committed and the rollback has real rows to
// leave behind.
func TestDemoService_LaterFailuresAlsoLeaveNothingBehind(t *testing.T) {
	t.Run("rebuild fails after the transactions are committed", func(t *testing.T) {
		h := newDemoHarness(t)
		h.subRepo.replaceErr = errors.New("deadlock detected")

		if _, err := h.svc.Enable(context.Background(), h.accountID); err == nil {
			t.Fatal("expected Enable to fail when the rebuild fails")
		}
		if got := h.demoApps(t); len(got) != 0 {
			t.Errorf("a demo app survived a failed rebuild: %+v", got[0])
		}
		if len(h.txRepo.transactions) != 0 {
			t.Errorf("%d transactions survived; the apps cascade should have taken them", len(h.txRepo.transactions))
		}
	})

	// upsertErr trips the rebuild's OWN snapshot write, which runs after
	// ReplaceForApp has committed -- not the historical backfill, which comes
	// later still. Named for what it actually exercises.
	t.Run("the snapshot write fails after the subscriptions are committed", func(t *testing.T) {
		h := newDemoHarness(t)
		h.snapshotRepo.upsertErr = errors.New("disk full")

		if _, err := h.svc.Enable(context.Background(), h.accountID); err == nil {
			t.Fatal("expected Enable to fail when the snapshot write fails")
		}
		if got := h.demoApps(t); len(got) != 0 {
			t.Errorf("a demo app survived a failed snapshot write: %+v", got[0])
		}
		if len(h.subRepo.replaced) != 0 {
			t.Errorf("%d subscriptions survived; the apps cascade should have taken them", len(h.subRepo.replaced))
		}
		if len(h.snapshotRepo.snapshots) != 0 {
			t.Errorf("%d snapshots survived", len(h.snapshotRepo.snapshots))
		}
	})
}

// Enable cannot be one database transaction. AppRepository exposes no
// transaction handle and ReplaceForApp opens its own, so Enable spans at least
// four commits: create the app, write the transactions, rebuild, backfill. A
// failure partway through leaves a demo app holding a truncated or empty ledger —
// real rows, wrong numbers, and no marker saying so. On any error after the row
// exists, Enable deletes it.
func TestDemoService_FailedEnableLeavesNothingBehind(t *testing.T) {
	h := newDemoHarness(t)
	h.txRepo.upsertErr = errors.New("connection reset")

	app, err := h.svc.Enable(context.Background(), h.accountID)
	if err == nil {
		t.Fatal("expected Enable to fail when the transaction write fails")
	}
	if app != nil {
		t.Error("Enable returned an app alongside an error")
	}
	if got := h.demoApps(t); len(got) != 0 {
		t.Errorf("a half-seeded demo app survived the failure: %+v", got[0])
	}
}

// The demo app is created with a per-ACCOUNT partner GID, not one shared
// literal. FindAllByPartnerAppID searches across every account and is what both
// webhook handlers use to resolve an app from a Shopify payload, so a shared GID
// would make one account's demo app reachable from another's — exactly the
// cross-tenant shape this design set out to avoid.
func TestDemoService_DemoAppGIDIsPerAccount(t *testing.T) {
	h := newDemoHarness(t)
	ctx := context.Background()

	mine, err := h.svc.Enable(ctx, h.accountID)
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	theirs, err := h.svc.Enable(ctx, uuid.New())
	if err != nil {
		t.Fatalf("enable for second account: %v", err)
	}

	if mine.PartnerAppID == theirs.PartnerAppID {
		t.Errorf("both accounts' demo apps share the partner GID %q; FindAllByPartnerAppID would return both", mine.PartnerAppID)
	}

	found, err := h.appRepo.FindAllByPartnerAppID(ctx, mine.PartnerAppID)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if len(found) != 1 {
		t.Errorf("a cross-account GID lookup returned %d apps, want 1", len(found))
	}

	// And disabling for one account must leave the other's demo app standing. The
	// scoping lives in FindByPartnerAccountID, so a Disable that iterated every
	// app would be caught here and nowhere else.
	if err := h.svc.Disable(ctx, h.accountID); err != nil {
		t.Fatalf("disable: %v", err)
	}
	stillThere, err := h.appRepo.FindByID(ctx, theirs.ID)
	if err != nil || stillThere == nil {
		t.Errorf("disabling one account's demo mode deleted another account's demo app: %v", err)
	}
}

// Stage A ships no client changes, so between the stages the demo app appears in
// the switcher as an ordinary store. The name prefix is the minimum
// server-sourced marker that keeps it from being mistaken for a real app, and
// TrackingEnabled is false because there is nothing at Shopify to sync.
func TestDemoService_SeededAppIsMarkedAndNotTracked(t *testing.T) {
	h := newDemoHarness(t)

	app, err := h.svc.Enable(context.Background(), h.accountID)
	if err != nil {
		t.Fatalf("enable: %v", err)
	}

	if !app.IsDemo {
		t.Error("the seeded app is not flagged is_demo")
	}
	if !strings.HasPrefix(app.Name, "[DEMO] ") {
		t.Errorf("app name %q carries no demo marker", app.Name)
	}
	if app.TrackingEnabled {
		t.Error("the demo app is tracking-enabled; there is nothing at Shopify to sync")
	}
}

// SyncAllApps skips demo apps; SyncApp(appID) is addressable on its own, via
// POST /api/v1/sync/{appID}, POST /api/v1/sync/enqueue/{appID} and the queue
// worker. Unguarded, a "Sync now" on the demo app does three things at once:
// re-ages every seeded store against a stale seeding instant (exactly the
// nightly decay the scheduler guards prevent), rewrites the whole snapshot
// series on that stale basis, and — through ReadModelBuilder.RebuildForApp —
// writes eight fake stores into api_subscription_status, which the PUBLIC
// Revenue API then serves.
func TestSyncService_SyncAppRefusesADemoApp(t *testing.T) {
	demo := &entity.App{ID: uuid.New(), PartnerAccountID: uuid.New(), Name: "[DEMO] Sample App", IsDemo: true}

	svc := NewSyncService(
		&mockTransactionFetcher{},
		&mockTransactionRepo{},
		&mockAppRepoForSync{app: demo},
		&mockPartnerRepoForSync{account: &entity.PartnerAccount{ID: demo.PartnerAccountID}},
		&mockDecryptorForSync{},
		nil,
	)

	if _, err := svc.SyncApp(context.Background(), demo.ID); err == nil {
		t.Fatal("SyncApp accepted a demo app; a Sync now would re-age the demo and publish its stores to the public Revenue API")
	}
}

// TrackingEnabled must stop a sync on every entry point, not just one.
//
// A developer who switches tracking off for an app is asking LedgerGuard to stop
// talking to Shopify about it. Only SyncAllApps honoured that: SyncApp did not,
// so POST /api/v1/sync/{appID} synced it anyway; and neither did the queue path
// or either scheduler, so it was re-synced nightly regardless. The flag was
// effectively decorative outside one loop (F121).
//
// This is the same shape as the demo-app hole: a guard written once, in the one
// place the author happened to be looking at.
func TestSyncService_SyncAppHonoursTrackingEnabled(t *testing.T) {
	untracked := &entity.App{
		ID:               uuid.New(),
		PartnerAccountID: uuid.New(),
		Name:             "Paused App",
		TrackingEnabled:  false,
	}

	svc := NewSyncService(
		&mockTransactionFetcher{},
		&mockTransactionRepo{},
		&mockAppRepoForSync{app: untracked},
		&mockPartnerRepoForSync{account: &entity.PartnerAccount{ID: untracked.PartnerAccountID}},
		&mockDecryptorForSync{},
		nil,
	)

	if _, err := svc.SyncApp(context.Background(), untracked.ID); err == nil {
		t.Error("SyncApp synced an app whose owner switched tracking off")
	}
}
