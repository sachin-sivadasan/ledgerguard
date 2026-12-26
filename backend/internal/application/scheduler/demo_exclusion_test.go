package scheduler

import (
	"context"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

type stubEnqueuer struct {
	enqueued []uuid.UUID
}

func (s *stubEnqueuer) EnqueueCatchupSync(ctx context.Context, appID, userID, partnerAccountID uuid.UUID, jobType string, lookbackDays int) (*entity.SyncJob, error) {
	s.enqueued = append(s.enqueued, appID)
	return &entity.SyncJob{ID: uuid.New(), AppID: appID, JobType: jobType}, nil
}

type stubAppRepo struct {
	apps []*entity.App
}

func (s *stubAppRepo) Create(ctx context.Context, app *entity.App) error                 { return nil }
func (s *stubAppRepo) Update(ctx context.Context, app *entity.App) error                 { return nil }
func (s *stubAppRepo) Delete(ctx context.Context, id uuid.UUID) error                    { return nil }
func (s *stubAppRepo) UpdateInstallCount(ctx context.Context, id uuid.UUID, c int) error { return nil }

func (s *stubAppRepo) FindByID(ctx context.Context, id uuid.UUID) (*entity.App, error) {
	for _, a := range s.apps {
		if a.ID == id {
			return a, nil
		}
	}
	return nil, nil
}

func (s *stubAppRepo) FindByPartnerAccountID(ctx context.Context, partnerAccountID uuid.UUID) ([]*entity.App, error) {
	return s.apps, nil
}

func (s *stubAppRepo) FindByPartnerAppID(ctx context.Context, partnerAccountID uuid.UUID, gid string) (*entity.App, error) {
	return nil, nil
}

func (s *stubAppRepo) FindAllByPartnerAppID(ctx context.Context, gid string) ([]*entity.App, error) {
	return nil, nil
}

type stubPartnerRepo struct {
	account *entity.PartnerAccount
}

func (s *stubPartnerRepo) Create(ctx context.Context, a *entity.PartnerAccount) error { return nil }
func (s *stubPartnerRepo) Update(ctx context.Context, a *entity.PartnerAccount) error { return nil }
func (s *stubPartnerRepo) Delete(ctx context.Context, userID uuid.UUID) error         { return nil }

func (s *stubPartnerRepo) FindByID(ctx context.Context, id uuid.UUID) (*entity.PartnerAccount, error) {
	return s.account, nil
}

func (s *stubPartnerRepo) FindByUserID(ctx context.Context, userID uuid.UUID) (*entity.PartnerAccount, error) {
	return s.account, nil
}

func (s *stubPartnerRepo) FindByOrgID(ctx context.Context, orgID uuid.UUID) (*entity.PartnerAccount, error) {
	return s.account, nil
}

func (s *stubPartnerRepo) FindByPartnerID(ctx context.Context, partnerID string) (*entity.PartnerAccount, error) {
	return nil, nil
}

func (s *stubPartnerRepo) GetAllIDs(ctx context.Context) ([]uuid.UUID, error) {
	if s.account == nil {
		return nil, nil
	}
	return []uuid.UUID{s.account.ID}, nil
}

// The catch-up scheduler must enqueue NOTHING for a demo app.
//
// Asserting TrackingEnabled == false on the app would prove nothing about this:
// only sync_service honours that flag, while enqueueAll here enumerates every
// app the account has with no such check. An unguarded demo app is therefore
// picked up every night, its ledger rebuilt against a stale seededAt, and every
// store re-aged one more day past due — so the demo silently decays from a
// showcase into a dead app.
func TestDailyCatchupScheduler_SkipsDemoApps(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	real := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App", TrackingEnabled: true}
	demo := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "[DEMO] Sample App", IsDemo: true}

	enqueuer := &stubEnqueuer{}
	s := NewDailyCatchupScheduler(enqueuer, &stubAppRepo{apps: []*entity.App{real, demo}}, &stubPartnerRepo{account: account}, nil)

	if got := s.RunOnce(context.Background(), 2); got == 0 {
		t.Fatal("nothing was enqueued at all; the test would pass for the wrong reason")
	}

	for _, appID := range enqueuer.enqueued {
		if appID == demo.ID {
			t.Fatalf("the demo app was enqueued for a catch-up sync (%d jobs: %v)", len(enqueuer.enqueued), enqueuer.enqueued)
		}
	}
	// One orchestrated full_sync per app — see TestDailyCatchupScheduler_
	// EnqueuesOneOrchestratedFullSync and F134 for why it is not a flat set.
	if len(enqueuer.enqueued) != 1 {
		t.Errorf("expected 1 job for the one real app, got %d", len(enqueuer.enqueued))
	}
}

type stubSummarySender struct {
	appNames []string
	hours    []int
	forces   []bool
	userIDs  []uuid.UUID
}

func (s *stubSummarySender) SendDailySummary(ctx context.Context, userID uuid.UUID, appName string, snap *entity.DailyMetricsSnapshot, hour int, force bool) error {
	s.appNames = append(s.appNames, appName)
	s.hours = append(s.hours, hour)
	s.forces = append(s.forces, force)
	s.userIDs = append(s.userIDs, userID)
	return nil
}

type stubPrefsRepo struct {
	userIDs []uuid.UUID
}

func (s *stubPrefsRepo) FindUsersWithDailySummaryAtHour(ctx context.Context, hour int) ([]uuid.UUID, error) {
	return s.userIDs, nil
}

func (s *stubPrefsRepo) FindByUserID(ctx context.Context, userID uuid.UUID) (*entity.NotificationPreferences, error) {
	return &entity.NotificationPreferences{UserID: userID}, nil
}

func (s *stubPrefsRepo) Upsert(ctx context.Context, p *entity.NotificationPreferences) error {
	return nil
}

func (s *stubPrefsRepo) Create(ctx context.Context, p *entity.NotificationPreferences) error {
	return nil
}

func (s *stubPrefsRepo) Update(ctx context.Context, p *entity.NotificationPreferences) error {
	return nil
}

var _ repository.NotificationPreferencesRepository = (*stubPrefsRepo)(nil)
var _ repository.AppRepository = (*stubAppRepo)(nil)
var _ repository.PartnerAccountRepository = (*stubPartnerRepo)(nil)

type stubSnapshotRepo struct{}

func (s *stubSnapshotRepo) Upsert(ctx context.Context, snap *entity.DailyMetricsSnapshot) error {
	return nil
}

func (s *stubSnapshotRepo) UpsertBatch(ctx context.Context, snaps []*entity.DailyMetricsSnapshot) error {
	return nil
}

func (s *stubSnapshotRepo) FindByAppIDAndDate(ctx context.Context, appID uuid.UUID, d time.Time) (*entity.DailyMetricsSnapshot, error) {
	return nil, nil
}

func (s *stubSnapshotRepo) FindByAppIDRange(ctx context.Context, appID uuid.UUID, from, to time.Time) ([]*entity.DailyMetricsSnapshot, error) {
	return nil, nil
}

func (s *stubSnapshotRepo) FindLatestByAppID(ctx context.Context, appID uuid.UUID) (*entity.DailyMetricsSnapshot, error) {
	return &entity.DailyMetricsSnapshot{AppID: appID, Date: time.Now().UTC(), ActiveMRRCents: 1000}, nil
}

var _ repository.DailyMetricsSnapshotRepository = (*stubSnapshotRepo)(nil)

// The daily summary goes out once PER APP, so an unguarded demo app means a real
// email telling a developer their sample stores' MRR is their own revenue — the
// most direct form of the thing Stage A exists to stop.
func TestNotificationScheduler_SkipsDemoApps(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	real := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App"}
	demo := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "[DEMO] Sample App", IsDemo: true}

	sender := &stubSummarySender{}
	s := NewNotificationScheduler(
		sender,
		&stubPrefsRepo{userIDs: []uuid.UUID{account.UserID}},
		&stubSnapshotRepo{},
		&stubAppRepo{apps: []*entity.App{real, demo}},
		&stubPartnerRepo{account: account},
	)
	s.lastCheckedHour = -1

	s.checkAndSend(context.Background())

	if len(sender.appNames) == 0 {
		t.Fatal("no summary was sent at all; the test would pass for the wrong reason")
	}
	for _, name := range sender.appNames {
		if name == demo.Name {
			t.Errorf("a daily summary was sent for the demo app (sent for: %v)", sender.appNames)
		}
	}
}

// RunForHour (the admin trigger's entry point) must pass its own hour and
// force through to SendDailySummary unchanged — that is the only way an
// operator's ?force=true reaches the sent_notifications claim check inside
// NotificationService.
func TestNotificationScheduler_RunForHour_PassesHourAndForceThrough(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App"}

	sender := &stubSummarySender{}
	s := NewNotificationScheduler(
		sender,
		&stubPrefsRepo{userIDs: []uuid.UUID{account.UserID}},
		&stubSnapshotRepo{},
		&stubAppRepo{apps: []*entity.App{app}},
		&stubPartnerRepo{account: account},
	)

	if n := s.RunForHour(context.Background(), 9, true); n != 1 {
		t.Fatalf("RunForHour returned %d users notified, want 1", n)
	}

	if len(sender.hours) != 1 || sender.hours[0] != 9 {
		t.Errorf("SendDailySummary's hour = %v, want [9]", sender.hours)
	}
	if len(sender.forces) != 1 || !sender.forces[0] {
		t.Errorf("SendDailySummary's force = %v, want [true]", sender.forces)
	}
}

// checkAndSend's own (ticker-driven) pass must never pass force=true — only
// the admin trigger path may bypass the dedupe claim.
func TestNotificationScheduler_CheckAndSend_NeverForces(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App"}

	sender := &stubSummarySender{}
	s := NewNotificationScheduler(
		sender,
		&stubPrefsRepo{userIDs: []uuid.UUID{account.UserID}},
		&stubSnapshotRepo{},
		&stubAppRepo{apps: []*entity.App{app}},
		&stubPartnerRepo{account: account},
	)
	s.lastCheckedHour = -1

	s.checkAndSend(context.Background())

	if len(sender.forces) != 1 || sender.forces[0] {
		t.Errorf("SendDailySummary's force = %v, want [false]", sender.forces)
	}
}

// And the nightly catch-up must skip it, which is the path that makes the flag
// matter most: an app with tracking off was still being re-synced every night
// at 3am, indefinitely (F121).
func TestDailyCatchupScheduler_HonoursTrackingEnabled(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	tracked := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Tracked", TrackingEnabled: true}
	paused := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Paused", TrackingEnabled: false}

	enqueuer := &stubEnqueuer{}
	s := NewDailyCatchupScheduler(enqueuer, &stubAppRepo{apps: []*entity.App{tracked, paused}}, &stubPartnerRepo{account: account}, nil)

	if got := s.RunOnce(context.Background(), 2); got == 0 {
		t.Fatal("nothing was enqueued at all; the test would pass for the wrong reason")
	}
	for _, appID := range enqueuer.enqueued {
		if appID == paused.ID {
			t.Errorf("the nightly catch-up enqueued an app with tracking switched off (%v)", enqueuer.enqueued)
		}
	}
}

// The nightly catch-up enqueues ONE full_sync per app, not a flat set of jobs.
//
// It used to enqueue transaction_sync and event_sync side by side, and nothing
// re-applied the event-derived subscription status — status_sync was reachable
// only through full_sync, which no scheduler enqueued. So every night the
// rebuild wrote status ACTIVE and a timing-only risk verdict, undoing the
// reconciliation ADR-058 added (F134).
//
// Adding status_sync flat was tried and reverted: the lock is keyed on
// (app_id, sync_type), so transaction_sync and status_sync hold different locks
// and run concurrently, making the revert intermittent instead of reliable.
// full_sync already orchestrates the ordering in waves — transaction first, then
// events/status/stores, then the snapshot once risk is reconciled — which is
// exactly what the catch-up needs, and it now inherits the lookback window so
// the nightly run is still a small delta rather than a full history re-fetch.
func TestDailyCatchupScheduler_EnqueuesOneOrchestratedFullSync(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App", TrackingEnabled: true}

	enqueuer := &stubEnqueuerWithTypes{}
	s := NewDailyCatchupScheduler(enqueuer, &stubAppRepo{apps: []*entity.App{app}}, &stubPartnerRepo{account: account}, nil)

	if got := s.RunOnce(context.Background(), 2); got == 0 {
		t.Fatal("nothing was enqueued at all")
	}

	if len(enqueuer.jobTypes) != 1 || enqueuer.jobTypes[0] != entity.SyncJobTypeFullSync {
		t.Errorf("enqueued %v, want exactly [%s] — flat jobs cannot order transaction_sync before status_sync",
			enqueuer.jobTypes, entity.SyncJobTypeFullSync)
	}
	// The window must be passed on, or the nightly run becomes a full history fetch.
	if len(enqueuer.lookbacks) != 1 || enqueuer.lookbacks[0] != 2 {
		t.Errorf("lookback days %v, want [2]", enqueuer.lookbacks)
	}
}

// stubEnqueuerWithTypes records job types and lookback windows.
type stubEnqueuerWithTypes struct {
	jobTypes  []string
	lookbacks []int
}

func (s *stubEnqueuerWithTypes) EnqueueCatchupSync(ctx context.Context, appID, userID, partnerAccountID uuid.UUID, jobType string, lookbackDays int) (*entity.SyncJob, error) {
	s.jobTypes = append(s.jobTypes, jobType)
	s.lookbacks = append(s.lookbacks, lookbackDays)
	return &entity.SyncJob{ID: uuid.New(), AppID: appID, JobType: jobType}, nil
}

// Webhook identity (F74) is not exercised by these tests; a token never resolves
// and nothing mints one, which is the production default.
func (m *stubAppRepo) FindByWebhookTokenHash(context.Context, string) (*entity.App, error) {
	return nil, persistence.ErrAppNotFound
}
func (m *stubAppRepo) SetWebhookTokenHash(context.Context, uuid.UUID, string) error { return nil }
