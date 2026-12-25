package scheduler

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

// panicPrefsRepo serves both roles NotificationPreferencesRepository plays in
// this test: the scheduler's FindUsersWithDailySummaryAtHour (which users are
// due) and the service's FindByUserID (which gates ShouldSendDailySummary).
// FindByUserID always returns not-found so the service falls back to
// entity.NewNotificationPreferences' default (daily summary enabled) --
// deliberately NOT reusing stubPrefsRepo's zero-valued
// NotificationPreferences{UserID: userID}, which has DailySummaryEnabled
// false and would silently gate every send off.
type panicPrefsRepo struct {
	userIDs []uuid.UUID
}

func (p *panicPrefsRepo) FindUsersWithDailySummaryAtHour(ctx context.Context, hour int) ([]uuid.UUID, error) {
	return p.userIDs, nil
}
func (p *panicPrefsRepo) FindByUserID(ctx context.Context, userID uuid.UUID) (*entity.NotificationPreferences, error) {
	return nil, errNotFound
}
func (p *panicPrefsRepo) Upsert(ctx context.Context, prefs *entity.NotificationPreferences) error { return nil }
func (p *panicPrefsRepo) Create(ctx context.Context, prefs *entity.NotificationPreferences) error { return nil }
func (p *panicPrefsRepo) Update(ctx context.Context, prefs *entity.NotificationPreferences) error { return nil }

var _ repository.NotificationPreferencesRepository = (*panicPrefsRepo)(nil)

type panicTestError struct{ msg string }

func (e *panicTestError) Error() string { return e.msg }

var errNotFound = &panicTestError{"not found"}

// panicDeviceTokenRepo maps userID -> device tokens, fixed at construction.
type panicDeviceTokenRepo struct {
	tokensByUser map[uuid.UUID][]*entity.DeviceToken
}

func (p *panicDeviceTokenRepo) Create(ctx context.Context, token *entity.DeviceToken) error { return nil }
func (p *panicDeviceTokenRepo) FindByUserID(ctx context.Context, userID uuid.UUID) ([]*entity.DeviceToken, error) {
	return p.tokensByUser[userID], nil
}
func (p *panicDeviceTokenRepo) FindByToken(ctx context.Context, deviceToken string) (*entity.DeviceToken, error) {
	return nil, errNotFound
}
func (p *panicDeviceTokenRepo) Delete(ctx context.Context, id uuid.UUID) error            { return nil }
func (p *panicDeviceTokenRepo) DeleteByToken(ctx context.Context, deviceToken string) error { return nil }

var _ repository.DeviceTokenRepository = (*panicDeviceTokenRepo)(nil)

// panicPushProvider panics SendPush for exactly one configured device token
// and records every token it actually delivered to otherwise -- a real
// (externally visible) delivery, not a fake's own bookkeeping.
type panicPushProvider struct {
	panicToken string
	sent       []string
}

func (p *panicPushProvider) SendPush(ctx context.Context, deviceToken string, platform entity.Platform, title, body string, data map[string]string) error {
	if p.panicToken != "" && deviceToken == p.panicToken {
		panic("simulated SendPush panic for " + deviceToken)
	}
	p.sent = append(p.sent, deviceToken)
	return nil
}

// schedulerFakeClaimer is a local in-memory sent_notifications stand-in,
// separate from the service package's unexported fakeSentNotificationClaimer
// (different package). See notification_service_test.go for why asserting
// on real deliveries, not this fake's call counts, is what proves anything.
type schedulerFakeClaimer struct {
	claimed map[string]bool
}

func newSchedulerFakeClaimer() *schedulerFakeClaimer {
	return &schedulerFakeClaimer{claimed: map[string]bool{}}
}

func (f *schedulerFakeClaimer) key(userID, appID uuid.UUID, sentDate time.Time, hour int, kind string) string {
	return userID.String() + "|" + appID.String() + "|" + sentDate.Format("2006-01-02") + "|" + kind + "|" + strconv.Itoa(hour)
}

func (f *schedulerFakeClaimer) ClaimSend(_ context.Context, userID, appID uuid.UUID, sentDate time.Time, hour int, kind string) (bool, error) {
	k := f.key(userID, appID, sentDate, hour, kind)
	if f.claimed[k] {
		return false, nil
	}
	f.claimed[k] = true
	return true, nil
}

func (f *schedulerFakeClaimer) ReleaseSend(_ context.Context, userID, appID uuid.UUID, sentDate time.Time, hour int, kind string) error {
	delete(f.claimed, f.key(userID, appID, sentDate, hour, kind))
	return nil
}

var _ service.SentNotificationClaimer = (*schedulerFakeClaimer)(nil)

// TestNotificationScheduler_PanicForOneUser_DoesNotAbortBatchAndReleasesClaim
// is an end-to-end test using the REAL NotificationService (not a stub
// sender), because Finding 1's fix lives inside SendDailySummary: the claim
// release and the panic recovery are owned by the same object that holds
// the claimer, and the scheduler has no access to it. userA's push panics;
// this must not stop userB's send (the batch continues), and userA's claim
// must come back released (proven by a direct retry), not stranded.
func TestNotificationScheduler_PanicForOneUser_DoesNotAbortBatchAndReleasesClaim(t *testing.T) {
	ctx := context.Background()
	userA := uuid.New()
	userB := uuid.New()
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: userA}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App"}

	tokenRepo := &panicDeviceTokenRepo{tokensByUser: map[uuid.UUID][]*entity.DeviceToken{
		userA: {{ID: uuid.New(), UserID: userA, DeviceToken: "boom-token", Platform: entity.PlatformIOS}},
		userB: {{ID: uuid.New(), UserID: userB, DeviceToken: "good-token", Platform: entity.PlatformIOS}},
	}}
	prefs := &panicPrefsRepo{userIDs: []uuid.UUID{userA, userB}}
	push := &panicPushProvider{panicToken: "boom-token"}
	claimer := newSchedulerFakeClaimer()

	svc := service.NewNotificationService(tokenRepo, prefs, push).WithSentNotificationClaimer(claimer)

	s := NewNotificationScheduler(svc, prefs, &stubSnapshotRepo{}, &stubAppRepo{apps: []*entity.App{app}}, &stubPartnerRepo{account: account})
	s.lastCheckedHour = -1

	hour := time.Now().UTC().Hour()
	s.checkAndSend(ctx)

	// userB must have been delivered to despite userA's panic: the batch
	// must not abort.
	if len(push.sent) != 1 || push.sent[0] != "good-token" {
		t.Fatalf("expected exactly one real delivery (to good-token) after userA's panic; got %v — "+
			"a panicking user must not abort the remaining users in the batch", push.sent)
	}

	// userA's claim must have been released, not stranded: a direct retry
	// for the identical key must actually deliver.
	retryPush := &panicPushProvider{}
	retrySvc := service.NewNotificationService(tokenRepo, prefs, retryPush).WithSentNotificationClaimer(claimer)
	snapshot := &entity.DailyMetricsSnapshot{AppID: app.ID, Date: time.Now().UTC()}
	if err := retrySvc.SendDailySummary(ctx, userA, app.Name, snapshot, hour, false); err != nil {
		t.Fatalf("retry for userA after the recovered panic: unexpected error: %v", err)
	}
	if len(retryPush.sent) != 1 || retryPush.sent[0] != "boom-token" {
		t.Fatalf("retry for userA delivered %v; want exactly [boom-token] — "+
			"the panic left userA's claim unreleased (stranded)", retryPush.sent)
	}
}

// TestNotificationScheduler_LeaseLostMidBatch_RetriedOnNextTick pins Finding
// 2: a batch aborted part-way (here, by losing the lease before the last
// user) must be retried on the NEXT tick, not silently skipped because the
// hour was already marked checked. Uses the stub sender (not the real
// service) because this is purely about lastCheckedHour's placement, not
// claim semantics.
func TestNotificationScheduler_LeaseLostMidBatch_RetriedOnNextTick(t *testing.T) {
	ctx := context.Background()
	userA := uuid.New()
	userB := uuid.New()
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: userA}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App"}

	sender := &stubSummarySender{}
	prefs := &stubPrefsRepo{userIDs: []uuid.UUID{userA, userB}}

	leaseCalls := 0
	s := NewNotificationScheduler(sender, prefs, &stubSnapshotRepo{}, &stubAppRepo{apps: []*entity.App{app}}, &stubPartnerRepo{account: account}).
		WithLeaseGate(func() bool {
			leaseCalls++
			// Lose the lease on exactly the second ever holdsLease() check,
			// i.e. right before userB on the first tick. True on every other
			// call, including both of the retry tick's checks.
			return leaseCalls != 2
		})
	s.lastCheckedHour = -1

	sentTo := func(target uuid.UUID) int {
		n := 0
		for _, u := range sender.userIDs {
			if u == target {
				n++
			}
		}
		return n
	}

	// First tick: userA sent, then the lease is lost before userB.
	s.checkAndSend(ctx)
	if sentTo(userA) == 0 {
		t.Fatal("userA was never sent on the first tick; the test would pass for the wrong reason")
	}
	if sentTo(userB) != 0 {
		t.Fatalf("userB was sent on the first tick (lease loss did not stop the batch); got %d sends", sentTo(userB))
	}

	// Second tick, same hour: the aborted batch must be retried, reaching userB.
	s.checkAndSend(ctx)
	if sentTo(userB) == 0 {
		t.Fatal("userB was never reached after the lease-lost batch's next tick — " +
			"lastCheckedHour was advanced before the loop finished, so the retry was skipped")
	}
}
