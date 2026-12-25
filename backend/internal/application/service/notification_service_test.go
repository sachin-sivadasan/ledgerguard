package service

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// Mock implementations

type mockDeviceTokenRepository struct {
	tokens       map[string]*entity.DeviceToken
	tokensByUser map[uuid.UUID][]*entity.DeviceToken
	createErr    error
	deleteErr    error
}

func newMockDeviceTokenRepository() *mockDeviceTokenRepository {
	return &mockDeviceTokenRepository{
		tokens:       make(map[string]*entity.DeviceToken),
		tokensByUser: make(map[uuid.UUID][]*entity.DeviceToken),
	}
}

func (m *mockDeviceTokenRepository) Create(ctx context.Context, token *entity.DeviceToken) error {
	if m.createErr != nil {
		return m.createErr
	}
	m.tokens[token.DeviceToken] = token
	m.tokensByUser[token.UserID] = append(m.tokensByUser[token.UserID], token)
	return nil
}

func (m *mockDeviceTokenRepository) FindByUserID(ctx context.Context, userID uuid.UUID) ([]*entity.DeviceToken, error) {
	tokens := m.tokensByUser[userID]
	if tokens == nil {
		return []*entity.DeviceToken{}, nil
	}
	return tokens, nil
}

func (m *mockDeviceTokenRepository) FindByToken(ctx context.Context, deviceToken string) (*entity.DeviceToken, error) {
	token, ok := m.tokens[deviceToken]
	if !ok {
		return nil, errors.New("not found")
	}
	return token, nil
}

func (m *mockDeviceTokenRepository) Delete(ctx context.Context, id uuid.UUID) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	for tokenStr, token := range m.tokens {
		if token.ID == id {
			delete(m.tokens, tokenStr)
			// Remove from user's list
			userTokens := m.tokensByUser[token.UserID]
			for i, t := range userTokens {
				if t.ID == id {
					m.tokensByUser[token.UserID] = append(userTokens[:i], userTokens[i+1:]...)
					break
				}
			}
			break
		}
	}
	return nil
}

func (m *mockDeviceTokenRepository) DeleteByToken(ctx context.Context, deviceToken string) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	token, ok := m.tokens[deviceToken]
	if !ok {
		return errors.New("not found")
	}
	delete(m.tokens, deviceToken)
	// Remove from user's list
	userTokens := m.tokensByUser[token.UserID]
	for i, t := range userTokens {
		if t.DeviceToken == deviceToken {
			m.tokensByUser[token.UserID] = append(userTokens[:i], userTokens[i+1:]...)
			break
		}
	}
	return nil
}

type mockNotificationPreferencesRepository struct {
	prefs     map[uuid.UUID]*entity.NotificationPreferences
	createErr error
	updateErr error
}

func newMockNotificationPreferencesRepository() *mockNotificationPreferencesRepository {
	return &mockNotificationPreferencesRepository{
		prefs: make(map[uuid.UUID]*entity.NotificationPreferences),
	}
}

func (m *mockNotificationPreferencesRepository) Create(ctx context.Context, prefs *entity.NotificationPreferences) error {
	if m.createErr != nil {
		return m.createErr
	}
	m.prefs[prefs.UserID] = prefs
	return nil
}

func (m *mockNotificationPreferencesRepository) FindByUserID(ctx context.Context, userID uuid.UUID) (*entity.NotificationPreferences, error) {
	prefs, ok := m.prefs[userID]
	if !ok {
		return nil, errors.New("not found")
	}
	return prefs, nil
}

func (m *mockNotificationPreferencesRepository) Update(ctx context.Context, prefs *entity.NotificationPreferences) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	m.prefs[prefs.UserID] = prefs
	return nil
}

func (m *mockNotificationPreferencesRepository) Upsert(ctx context.Context, prefs *entity.NotificationPreferences) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	m.prefs[prefs.UserID] = prefs
	return nil
}

func (m *mockNotificationPreferencesRepository) FindUsersWithDailySummaryAtHour(ctx context.Context, hour int) ([]uuid.UUID, error) {
	var userIDs []uuid.UUID
	for userID, prefs := range m.prefs {
		if prefs.DailySummaryEnabled && prefs.DailySummaryTime.Hour() == hour {
			userIDs = append(userIDs, userID)
		}
	}
	return userIDs, nil
}

type mockPushNotificationProvider struct {
	sentNotifications []sentNotification
	sendErr           error
	errForToken       map[string]error // per-token error override (e.g. dead token)
	panicToken        string           // SendPush panics instead of erroring for this exact token
}

type sentNotification struct {
	deviceToken string
	platform    entity.Platform
	title       string
	body        string
	data        map[string]string
}

func newMockPushNotificationProvider() *mockPushNotificationProvider {
	return &mockPushNotificationProvider{
		sentNotifications: make([]sentNotification, 0),
	}
}

func (m *mockPushNotificationProvider) SendPush(ctx context.Context, deviceToken string, platform entity.Platform, title string, body string, data map[string]string) error {
	if m.panicToken != "" && deviceToken == m.panicToken {
		panic("simulated SendPush panic for " + deviceToken)
	}
	if err, ok := m.errForToken[deviceToken]; ok {
		return err
	}
	if m.sendErr != nil {
		return m.sendErr
	}
	m.sentNotifications = append(m.sentNotifications, sentNotification{
		deviceToken: deviceToken,
		platform:    platform,
		title:       title,
		body:        body,
		data:        data,
	})
	return nil
}

type mockSlackNotifier struct {
	sentMessages []slackMessage
	sendErr      error
}

type slackMessage struct {
	webhookURL string
	title      string
	body       string
	color      string
}

func newMockSlackNotifier() *mockSlackNotifier {
	return &mockSlackNotifier{
		sentMessages: make([]slackMessage, 0),
	}
}

func (m *mockSlackNotifier) SendSlack(ctx context.Context, webhookURL string, title string, body string, color string) error {
	if m.sendErr != nil {
		return m.sendErr
	}
	m.sentMessages = append(m.sentMessages, slackMessage{
		webhookURL: webhookURL,
		title:      title,
		body:       body,
		color:      color,
	})
	return nil
}

// Tests

func TestNotificationService_RegisterDevice(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	t.Run("registers new device successfully", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		err := svc.RegisterDevice(ctx, userID, "fcm-token-123", entity.PlatformAndroid)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify token was stored
		token, err := tokenRepo.FindByToken(ctx, "fcm-token-123")
		if err != nil {
			t.Fatalf("expected to find token, got %v", err)
		}
		if token.UserID != userID {
			t.Errorf("expected user ID %s, got %s", userID, token.UserID)
		}
		if token.Platform != entity.PlatformAndroid {
			t.Errorf("expected platform Android, got %s", token.Platform)
		}
	})

	t.Run("rejects invalid platform", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		err := svc.RegisterDevice(ctx, userID, "token", entity.Platform("invalid"))
		if !errors.Is(err, ErrInvalidPlatform) {
			t.Errorf("expected ErrInvalidPlatform, got %v", err)
		}
	})

	t.Run("handles duplicate registration from same user", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		// First registration
		err := svc.RegisterDevice(ctx, userID, "fcm-token-123", entity.PlatformIOS)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Same token, same user - should succeed without error
		err = svc.RegisterDevice(ctx, userID, "fcm-token-123", entity.PlatformIOS)
		if err != nil {
			t.Fatalf("expected no error for duplicate, got %v", err)
		}
	})

	t.Run("transfers token to new user", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		user1 := uuid.New()
		user2 := uuid.New()

		// Register for user1
		err := svc.RegisterDevice(ctx, user1, "fcm-token-123", entity.PlatformIOS)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Register same token for user2
		err = svc.RegisterDevice(ctx, user2, "fcm-token-123", entity.PlatformIOS)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify token now belongs to user2
		token, _ := tokenRepo.FindByToken(ctx, "fcm-token-123")
		if token.UserID != user2 {
			t.Errorf("expected token to belong to user2 %s, got %s", user2, token.UserID)
		}
	})
}

func TestNotificationService_UnregisterDevice(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	t.Run("unregisters device successfully", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		// Register first
		_ = svc.RegisterDevice(ctx, userID, "fcm-token-123", entity.PlatformAndroid)

		// Unregister
		err := svc.UnregisterDevice(ctx, userID, "fcm-token-123")
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify token was removed
		_, err = tokenRepo.FindByToken(ctx, "fcm-token-123")
		if err == nil {
			t.Error("expected token to be removed")
		}
	})

	t.Run("returns error for non-existent token", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		err := svc.UnregisterDevice(ctx, userID, "non-existent-token")
		if !errors.Is(err, ErrDeviceTokenNotFound) {
			t.Errorf("expected ErrDeviceTokenNotFound, got %v", err)
		}
	})

	t.Run("prevents unregistering other user's token", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		user1 := uuid.New()
		user2 := uuid.New()

		// Register for user1
		_ = svc.RegisterDevice(ctx, user1, "fcm-token-123", entity.PlatformIOS)

		// Try to unregister as user2
		err := svc.UnregisterDevice(ctx, user2, "fcm-token-123")
		if !errors.Is(err, ErrDeviceTokenNotFound) {
			t.Errorf("expected ErrDeviceTokenNotFound, got %v", err)
		}
	})
}

func TestNotificationService_SendCriticalAlert(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	t.Run("sends critical alert to all devices", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		// Register two devices
		_ = svc.RegisterDevice(ctx, userID, "token-1", entity.PlatformIOS)
		_ = svc.RegisterDevice(ctx, userID, "token-2", entity.PlatformAndroid)

		// Send critical alert
		err := svc.SendCriticalAlert(ctx, userID, uuid.New(), uuid.New(), "MyApp", "store.myshopify.com",
			valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify notifications were sent
		if len(pushProvider.sentNotifications) != 2 {
			t.Errorf("expected 2 notifications, got %d", len(pushProvider.sentNotifications))
		}

		// Verify content
		notif := pushProvider.sentNotifications[0]
		if notif.title != "🚨 Risk Alert: MyApp" {
			t.Errorf("unexpected title: %s", notif.title)
		}
		if notif.body != "store.myshopify.com changed from SAFE to ONE_CYCLE_MISSED" {
			t.Errorf("unexpected body: %s", notif.body)
		}
	})

	t.Run("respects disabled critical alerts preference", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		// Register device
		_ = svc.RegisterDevice(ctx, userID, "token-1", entity.PlatformIOS)

		// Disable critical alerts
		prefs := entity.NewNotificationPreferences(userID)
		prefs.CriticalEnabled = false
		_ = prefsRepo.Upsert(ctx, prefs)

		// Send critical alert
		err := svc.SendCriticalAlert(ctx, userID, uuid.New(), uuid.New(), "MyApp", "store.myshopify.com",
			valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify no notifications were sent
		if len(pushProvider.sentNotifications) != 0 {
			t.Errorf("expected 0 notifications when disabled, got %d", len(pushProvider.sentNotifications))
		}
	})

	t.Run("handles no registered devices gracefully", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		err := svc.SendCriticalAlert(ctx, userID, uuid.New(), uuid.New(), "MyApp", "store.myshopify.com",
			valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed)
		if err != nil {
			t.Fatalf("expected no error when no devices, got %v", err)
		}
	})
}

func TestNotificationService_SendDailySummary(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	appID := uuid.New()

	t.Run("sends daily summary to all devices", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		// Register device
		_ = svc.RegisterDevice(ctx, userID, "token-1", entity.PlatformIOS)

		// Create snapshot
		snapshot := &entity.DailyMetricsSnapshot{
			ID:                 uuid.New(),
			AppID:              appID,
			Date:               time.Now().UTC().Truncate(24 * time.Hour),
			ActiveMRRCents:     500000, // $5,000
			RevenueAtRiskCents: 50000,  // $500
			RenewalSuccessRate: 0.95,
		}

		// Send daily summary
		err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify notification was sent
		if len(pushProvider.sentNotifications) != 1 {
			t.Errorf("expected 1 notification, got %d", len(pushProvider.sentNotifications))
		}

		notif := pushProvider.sentNotifications[0]
		if notif.title != "📊 Daily Summary: MyApp" {
			t.Errorf("unexpected title: %s", notif.title)
		}
		expectedBody := "MRR: $5000.00 | At Risk: $500.00 | Renewal Rate: 95.0%"
		if notif.body != expectedBody {
			t.Errorf("unexpected body: %s, expected: %s", notif.body, expectedBody)
		}
	})

	t.Run("respects disabled daily summary preference", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		// Register device
		_ = svc.RegisterDevice(ctx, userID, "token-1", entity.PlatformIOS)

		// Disable daily summary
		prefs := entity.NewNotificationPreferences(userID)
		prefs.DailySummaryEnabled = false
		_ = prefsRepo.Upsert(ctx, prefs)

		snapshot := &entity.DailyMetricsSnapshot{
			ID:                 uuid.New(),
			AppID:              appID,
			Date:               time.Now().UTC().Truncate(24 * time.Hour),
			ActiveMRRCents:     500000,
			RevenueAtRiskCents: 50000,
			RenewalSuccessRate: 0.95,
		}

		err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify no notifications were sent
		if len(pushProvider.sentNotifications) != 0 {
			t.Errorf("expected 0 notifications when disabled, got %d", len(pushProvider.sentNotifications))
		}
	})
}

// fakeSentNotificationClaimer is an in-memory stand-in for
// *persistence.PostgresSentNotificationRepository's (user, app, date, hour,
// kind) claim — this package has no DB harness, so the dedupe BEHAVIOUR is
// pinned here over a fake, while the SQL shape is pinned separately in
// internal/infrastructure/persistence (no DB harness there either).
type fakeSentNotificationClaimer struct {
	claimed      map[string]bool
	claimCalls   int
	releaseCalls int
}

func newFakeSentNotificationClaimer() *fakeSentNotificationClaimer {
	return &fakeSentNotificationClaimer{claimed: map[string]bool{}}
}

func (f *fakeSentNotificationClaimer) key(userID, appID uuid.UUID, sentDate time.Time, hour int, kind string) string {
	return userID.String() + "|" + appID.String() + "|" + sentDate.Format("2006-01-02") + "|" +
		strconv.Itoa(hour) + "|" + kind
}

func (f *fakeSentNotificationClaimer) ClaimSend(_ context.Context, userID, appID uuid.UUID, sentDate time.Time, hour int, kind string) (bool, error) {
	f.claimCalls++
	k := f.key(userID, appID, sentDate, hour, kind)
	if f.claimed[k] {
		return false, nil
	}
	f.claimed[k] = true
	return true, nil
}

func (f *fakeSentNotificationClaimer) ReleaseSend(_ context.Context, userID, appID uuid.UUID, sentDate time.Time, hour int, kind string) error {
	f.releaseCalls++
	delete(f.claimed, f.key(userID, appID, sentDate, hour, kind))
	return nil
}

// TestNotificationService_SendDailySummary_DedupesSameKey pins the bug this
// package exists to fix: NotificationScheduler used to track "did I already
// send this hour" in a single in-memory int that forgets everything on
// restart, so instance A sends and instance B (or the same process on a
// later tick for the identical hour) sends again. Calling SendDailySummary
// twice for the same (user, app, date, hour, kind) must deliver exactly once.
//
// Deliberately asserting on pushProvider.sentNotifications — the actual,
// externally visible delivery — and NOT on the fake claimer's own call
// counters. A past bug in this repo shipped a test that asserted on a fake's
// own bookkeeping and passed while measuring nothing about the real
// duplicate send; the claimer's ClaimSend/ReleaseSend call counts below are
// read only to document what happened, never to decide pass/fail.
func TestNotificationService_SendDailySummary_DedupesSameKey(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	appID := uuid.New()

	tokenRepo := newMockDeviceTokenRepository()
	prefsRepo := newMockNotificationPreferencesRepository()
	pushProvider := newMockPushNotificationProvider()
	claimer := newFakeSentNotificationClaimer()
	svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider).WithSentNotificationClaimer(claimer)

	_ = svc.RegisterDevice(ctx, userID, "token-1", entity.PlatformIOS)
	snapshot := &entity.DailyMetricsSnapshot{ID: uuid.New(), AppID: appID, Date: time.Now().UTC()}

	if err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false); err != nil {
		t.Fatalf("first send: unexpected error: %v", err)
	}
	if err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false); err != nil {
		t.Fatalf("second send (same hour, same key): unexpected error: %v", err)
	}

	if got := len(pushProvider.sentNotifications); got != 1 {
		t.Fatalf("push was delivered %d times for one (user, app, date, hour, kind); want exactly 1 — "+
			"the second SendDailySummary call should have been a no-op claimed=false return", got)
	}
}

// TestNotificationService_SendDailySummary_DifferentHourSendsAgain is the
// negative control for the dedupe key's grain: the scheduler works in whole
// UTC hours (RunForHour(hour)), so two calls for the SAME user/app/date but
// DIFFERENT hours are two distinct, legitimate sends, not a duplicate.
func TestNotificationService_SendDailySummary_DifferentHourSendsAgain(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	appID := uuid.New()

	tokenRepo := newMockDeviceTokenRepository()
	prefsRepo := newMockNotificationPreferencesRepository()
	pushProvider := newMockPushNotificationProvider()
	claimer := newFakeSentNotificationClaimer()
	svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider).WithSentNotificationClaimer(claimer)

	_ = svc.RegisterDevice(ctx, userID, "token-1", entity.PlatformIOS)
	snapshot := &entity.DailyMetricsSnapshot{ID: uuid.New(), AppID: appID, Date: time.Now().UTC()}

	if err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false); err != nil {
		t.Fatalf("hour 9 send: unexpected error: %v", err)
	}
	if err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 10, false); err != nil {
		t.Fatalf("hour 10 send: unexpected error: %v", err)
	}

	if got := len(pushProvider.sentNotifications); got != 2 {
		t.Fatalf("push was delivered %d times across two distinct hours; want 2", got)
	}
}

// TestNotificationService_SendDailySummary_ForceBypassesClaim pins the admin
// ?force=true re-send path: it exists specifically to send again, so it must
// NOT be deduped by the claim that stops everyone else.
func TestNotificationService_SendDailySummary_ForceBypassesClaim(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	appID := uuid.New()

	tokenRepo := newMockDeviceTokenRepository()
	prefsRepo := newMockNotificationPreferencesRepository()
	pushProvider := newMockPushNotificationProvider()
	claimer := newFakeSentNotificationClaimer()
	svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider).WithSentNotificationClaimer(claimer)

	_ = svc.RegisterDevice(ctx, userID, "token-1", entity.PlatformIOS)
	snapshot := &entity.DailyMetricsSnapshot{ID: uuid.New(), AppID: appID, Date: time.Now().UTC()}

	if err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false); err != nil {
		t.Fatalf("ordinary send: unexpected error: %v", err)
	}
	if err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, true /* force */); err != nil {
		t.Fatalf("forced send: unexpected error: %v", err)
	}

	if got := len(pushProvider.sentNotifications); got != 2 {
		t.Fatalf("push was delivered %d times (ordinary + forced); want 2 — force must bypass the claim", got)
	}
}

// TestNotificationService_SendDailySummary_ReleasesClaimOnTotalFailure pins
// the other half of Step 4's ordering: insert-first means a send that then
// fails completely must not hold the claim forever, or that hour's summary
// is lost for good with no record it never went out. Nothing here succeeded
// (no Slack configured, and push.sendErr fails every device), so the claim
// must be released — proven by claiming the SAME key again afterwards and
// getting a real, fresh delivery.
func TestNotificationService_SendDailySummary_ReleasesClaimOnTotalFailure(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	appID := uuid.New()

	tokenRepo := newMockDeviceTokenRepository()
	prefsRepo := newMockNotificationPreferencesRepository()
	failingPush := newMockPushNotificationProvider()
	failingPush.sendErr = errors.New("fcm unavailable")
	claimer := newFakeSentNotificationClaimer()
	svc := NewNotificationService(tokenRepo, prefsRepo, failingPush).WithSentNotificationClaimer(claimer)

	_ = svc.RegisterDevice(ctx, userID, "token-1", entity.PlatformIOS)
	snapshot := &entity.DailyMetricsSnapshot{ID: uuid.New(), AppID: appID, Date: time.Now().UTC()}

	if err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false); err == nil {
		t.Fatal("expected the totally-failed send to return an error")
	}
	if got := len(failingPush.sentNotifications); got != 0 {
		t.Fatalf("expected 0 successful deliveries, got %d", got)
	}

	// Swap in a working push provider and retry the identical key — if the
	// claim was released, this must actually deliver.
	workingPush := newMockPushNotificationProvider()
	svc2 := NewNotificationService(tokenRepo, prefsRepo, workingPush).WithSentNotificationClaimer(claimer)
	if err := svc2.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false); err != nil {
		t.Fatalf("retry after release: unexpected error: %v", err)
	}
	if got := len(workingPush.sentNotifications); got != 1 {
		t.Fatalf("retry after a released claim delivered %d times; want exactly 1 — "+
			"the claim row was not released after the total failure", got)
	}
}

// TestNotificationService_SendDailySummary_KeepsClaimOnPartialFailure is the
// other half of the release decision: when at least one push genuinely
// succeeded, the claim must NOT be released, even though the call still
// returns an error for the token that failed. Releasing here would let a
// retry duplicate the device that already got the real notification.
func TestNotificationService_SendDailySummary_KeepsClaimOnPartialFailure(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	appID := uuid.New()

	tokenRepo := newMockDeviceTokenRepository()
	prefsRepo := newMockNotificationPreferencesRepository()
	push := newMockPushNotificationProvider()
	push.errForToken = map[string]error{"bad-token": errors.New("fcm rejected")}
	claimer := newFakeSentNotificationClaimer()
	svc := NewNotificationService(tokenRepo, prefsRepo, push).WithSentNotificationClaimer(claimer)

	// One token fails, one succeeds — a genuine partial failure, not a total one.
	_ = svc.RegisterDevice(ctx, userID, "bad-token", entity.PlatformIOS)
	_ = svc.RegisterDevice(ctx, userID, "good-token", entity.PlatformAndroid)
	snapshot := &entity.DailyMetricsSnapshot{ID: uuid.New(), AppID: appID, Date: time.Now().UTC()}

	if err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false); err == nil {
		t.Fatal("expected an error from the one token that failed")
	}
	if got := len(push.sentNotifications); got != 1 {
		t.Fatalf("expected exactly 1 successful delivery (the good token), got %d", got)
	}

	// Retry the identical key: if the claim was wrongly released, this
	// delivers to "good-token" a second time.
	if err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false); err != nil {
		t.Fatalf("retry: unexpected error: %v", err)
	}
	if got := len(push.sentNotifications); got != 1 {
		t.Fatalf("after a retry, %d total deliveries; want still 1 — a partial failure "+
			"must not release the claim and risk duplicating the channel that already succeeded", got)
	}
}

// TestNotificationService_SendDailySummary_RecoversPanicAndReleasesClaim pins
// Finding 1: a panic inside pushToTokens, after ClaimSend already succeeded,
// must not strand the claim. SendDailySummary must recover, return a
// non-nil error (so the caller sees a failure, not a silent success), and
// release the claim it held -- proven here the same way
// ReleasesClaimOnTotalFailure proves it: retrying the identical key with a
// working provider must actually deliver.
func TestNotificationService_SendDailySummary_RecoversPanicAndReleasesClaim(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	appID := uuid.New()

	tokenRepo := newMockDeviceTokenRepository()
	prefsRepo := newMockNotificationPreferencesRepository()
	panicPush := newMockPushNotificationProvider()
	panicPush.panicToken = "boom-token"
	claimer := newFakeSentNotificationClaimer()
	svc := NewNotificationService(tokenRepo, prefsRepo, panicPush).WithSentNotificationClaimer(claimer)

	_ = svc.RegisterDevice(ctx, userID, "boom-token", entity.PlatformIOS)
	snapshot := &entity.DailyMetricsSnapshot{ID: uuid.New(), AppID: appID, Date: time.Now().UTC()}

	err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false)
	if err == nil {
		t.Fatal("expected a non-nil error after the recovered panic, got nil")
	}
	if len(panicPush.sentNotifications) != 0 {
		t.Fatalf("expected 0 successful deliveries from the panicking send, got %d", len(panicPush.sentNotifications))
	}

	// Retry the identical key with a working provider: if the claim was
	// released, this must actually deliver.
	workingPush := newMockPushNotificationProvider()
	svc2 := NewNotificationService(tokenRepo, prefsRepo, workingPush).WithSentNotificationClaimer(claimer)
	if err := svc2.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false); err != nil {
		t.Fatalf("retry after a recovered panic: unexpected error: %v", err)
	}
	if got := len(workingPush.sentNotifications); got != 1 {
		t.Fatalf("retry after a panic-released claim delivered %d times; want exactly 1 — "+
			"the claim row was not released after the recovered panic", got)
	}
}

func TestNotificationService_GetPreferences(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	t.Run("returns existing preferences", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		// Create custom preferences
		prefs := entity.NewNotificationPreferences(userID)
		prefs.CriticalEnabled = false
		_ = prefsRepo.Create(ctx, prefs)

		// Get preferences
		result, err := svc.GetPreferences(ctx, userID)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		if result.CriticalEnabled != false {
			t.Error("expected critical alerts to be disabled")
		}
	})

	t.Run("returns default preferences when none exist", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		// Get preferences without creating any
		result, err := svc.GetPreferences(ctx, userID)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Should return defaults
		if !result.CriticalEnabled {
			t.Error("expected critical alerts enabled by default")
		}
		if !result.DailySummaryEnabled {
			t.Error("expected daily summary enabled by default")
		}
	})
}

func TestNotificationService_UpdatePreferences(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	t.Run("updates preferences successfully", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider)

		// Create and update preferences
		prefs := entity.NewNotificationPreferences(userID)
		prefs.CriticalEnabled = false
		prefs.DailySummaryEnabled = false

		err := svc.UpdatePreferences(ctx, prefs)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify update
		result, _ := prefsRepo.FindByUserID(ctx, userID)
		if result.CriticalEnabled {
			t.Error("expected critical alerts to be disabled after update")
		}
		if result.DailySummaryEnabled {
			t.Error("expected daily summary to be disabled after update")
		}
	})
}

func TestNotificationService_SlackIntegration(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	appID := uuid.New()

	t.Run("sends critical alert to slack when webhook configured", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		slackNotifier := newMockSlackNotifier()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider).WithSlackNotifier(slackNotifier)

		// Configure Slack webhook in preferences
		prefs := entity.NewNotificationPreferences(userID)
		prefs.SlackWebhookURL = "https://hooks.slack.com/services/xxx/yyy/zzz"
		_ = prefsRepo.Upsert(ctx, prefs)

		// Send critical alert
		err := svc.SendCriticalAlert(ctx, userID, uuid.New(), uuid.New(), "MyApp", "store.myshopify.com",
			valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify Slack message was sent
		if len(slackNotifier.sentMessages) != 1 {
			t.Fatalf("expected 1 slack message, got %d", len(slackNotifier.sentMessages))
		}

		msg := slackNotifier.sentMessages[0]
		if msg.webhookURL != "https://hooks.slack.com/services/xxx/yyy/zzz" {
			t.Errorf("unexpected webhook URL: %s", msg.webhookURL)
		}
		if msg.title != "🚨 Risk Alert: MyApp" {
			t.Errorf("unexpected title: %s", msg.title)
		}
		if msg.color != SlackColorDanger {
			t.Errorf("expected danger color, got %s", msg.color)
		}
	})

	t.Run("does not send to slack when no webhook configured", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		slackNotifier := newMockSlackNotifier()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider).WithSlackNotifier(slackNotifier)

		// No Slack webhook configured (empty string)
		prefs := entity.NewNotificationPreferences(userID)
		_ = prefsRepo.Upsert(ctx, prefs)

		err := svc.SendCriticalAlert(ctx, userID, uuid.New(), uuid.New(), "MyApp", "store.myshopify.com",
			valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify no Slack message was sent
		if len(slackNotifier.sentMessages) != 0 {
			t.Errorf("expected 0 slack messages, got %d", len(slackNotifier.sentMessages))
		}
	})

	t.Run("sends daily summary to slack when webhook configured", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		slackNotifier := newMockSlackNotifier()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider).WithSlackNotifier(slackNotifier)

		// Configure Slack webhook
		prefs := entity.NewNotificationPreferences(userID)
		prefs.SlackWebhookURL = "https://hooks.slack.com/services/xxx/yyy/zzz"
		_ = prefsRepo.Upsert(ctx, prefs)

		snapshot := &entity.DailyMetricsSnapshot{
			ID:                 uuid.New(),
			AppID:              appID,
			Date:               time.Now().UTC().Truncate(24 * time.Hour),
			ActiveMRRCents:     500000,
			RevenueAtRiskCents: 50000,
			RenewalSuccessRate: 0.95,
		}

		err := svc.SendDailySummary(ctx, userID, "MyApp", snapshot, 9, false)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify Slack message was sent
		if len(slackNotifier.sentMessages) != 1 {
			t.Fatalf("expected 1 slack message, got %d", len(slackNotifier.sentMessages))
		}

		msg := slackNotifier.sentMessages[0]
		if msg.title != "📊 Daily Summary: MyApp" {
			t.Errorf("unexpected title: %s", msg.title)
		}
		if msg.color != SlackColorInfo {
			t.Errorf("expected info color, got %s", msg.color)
		}
	})

	t.Run("sends to both slack and push when both configured", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		slackNotifier := newMockSlackNotifier()
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider).WithSlackNotifier(slackNotifier)

		// Register a device
		_ = svc.RegisterDevice(ctx, userID, "token-1", entity.PlatformIOS)

		// Configure Slack webhook
		prefs := entity.NewNotificationPreferences(userID)
		prefs.SlackWebhookURL = "https://hooks.slack.com/services/xxx/yyy/zzz"
		_ = prefsRepo.Upsert(ctx, prefs)

		err := svc.SendCriticalAlert(ctx, userID, uuid.New(), uuid.New(), "MyApp", "store.myshopify.com",
			valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		// Verify both were sent
		if len(slackNotifier.sentMessages) != 1 {
			t.Errorf("expected 1 slack message, got %d", len(slackNotifier.sentMessages))
		}
		if len(pushProvider.sentNotifications) != 1 {
			t.Errorf("expected 1 push notification, got %d", len(pushProvider.sentNotifications))
		}
	})

	t.Run("continues sending push even if slack fails", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		pushProvider := newMockPushNotificationProvider()
		slackNotifier := newMockSlackNotifier()
		slackNotifier.sendErr = errors.New("slack error")
		svc := NewNotificationService(tokenRepo, prefsRepo, pushProvider).WithSlackNotifier(slackNotifier)

		// Register a device
		_ = svc.RegisterDevice(ctx, userID, "token-1", entity.PlatformIOS)

		// Configure Slack webhook
		prefs := entity.NewNotificationPreferences(userID)
		prefs.SlackWebhookURL = "https://hooks.slack.com/services/xxx/yyy/zzz"
		_ = prefsRepo.Upsert(ctx, prefs)

		err := svc.SendCriticalAlert(ctx, userID, uuid.New(), uuid.New(), "MyApp", "store.myshopify.com",
			valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed)

		// Error should be returned but push should still be sent
		if err == nil {
			t.Error("expected error from slack failure")
		}
		if len(pushProvider.sentNotifications) != 1 {
			t.Errorf("expected 1 push notification despite slack failure, got %d", len(pushProvider.sentNotifications))
		}
	})
}

// TestNotificationService_PushDeepLinkData asserts the deep-link payload rides on
// the push (Task A2) — risk alerts carry type/app_id/subscription_id, daily summaries
// carry type/app_id.
func TestNotificationService_PushDeepLinkData(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	t.Run("risk alert carries type/app_id/subscription_id", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		push := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, push)
		_ = svc.RegisterDevice(ctx, userID, "tok-1", entity.PlatformIOS)

		appID, subID := uuid.New(), uuid.New()
		if err := svc.SendCriticalAlert(ctx, userID, appID, subID, "MyApp", "s.myshopify.com",
			valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed); err != nil {
			t.Fatalf("unexpected: %v", err)
		}
		if len(push.sentNotifications) != 1 {
			t.Fatalf("expected 1 push, got %d", len(push.sentNotifications))
		}
		d := push.sentNotifications[0].data
		if d["type"] != "risk_alert" || d["app_id"] != appID.String() || d["subscription_id"] != subID.String() {
			t.Fatalf("bad deep-link data: %#v", d)
		}
	})

	t.Run("daily summary carries type/app_id", func(t *testing.T) {
		tokenRepo := newMockDeviceTokenRepository()
		prefsRepo := newMockNotificationPreferencesRepository()
		push := newMockPushNotificationProvider()
		svc := NewNotificationService(tokenRepo, prefsRepo, push)
		_ = svc.RegisterDevice(ctx, userID, "tok-2", entity.PlatformAndroid)

		appID := uuid.New()
		snap := &entity.DailyMetricsSnapshot{ID: uuid.New(), AppID: appID, Date: time.Now().UTC()}
		if err := svc.SendDailySummary(ctx, userID, "MyApp", snap, 9, false); err != nil {
			t.Fatalf("unexpected: %v", err)
		}
		d := push.sentNotifications[0].data
		if d["type"] != "daily_summary" || d["app_id"] != appID.String() {
			t.Fatalf("bad daily-summary data: %#v", d)
		}
	})
}

// TestNotificationService_PrunesDeadToken asserts a token FCM reports as
// unregistered is deleted, and that pruning is not reported as a send failure (Task A3).
func TestNotificationService_PrunesDeadToken(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	tokenRepo := newMockDeviceTokenRepository()
	prefsRepo := newMockNotificationPreferencesRepository()
	push := newMockPushNotificationProvider()
	push.sendErr = entity.ErrPushTokenUnregistered // every send says "dead token"
	svc := NewNotificationService(tokenRepo, prefsRepo, push)
	_ = svc.RegisterDevice(ctx, userID, "dead-token", entity.PlatformIOS)

	err := svc.SendCriticalAlert(ctx, userID, uuid.New(), uuid.New(), "MyApp", "s.myshopify.com",
		valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed)
	if err != nil {
		t.Fatalf("pruning must not surface as a send error, got %v", err)
	}
	if _, err := tokenRepo.FindByToken(ctx, "dead-token"); err == nil {
		t.Fatal("expected dead token to be pruned via DeleteByToken")
	}
}

// TestNotificationService_TransientSendError_NotPruned: a transient (non-unregistered)
// send error must NOT prune the token and MUST be surfaced as an error.
func TestNotificationService_TransientSendError_NotPruned(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	tokenRepo := newMockDeviceTokenRepository()
	prefsRepo := newMockNotificationPreferencesRepository()
	push := newMockPushNotificationProvider()
	push.sendErr = errors.New("network timeout") // transient, not ErrPushTokenUnregistered
	svc := NewNotificationService(tokenRepo, prefsRepo, push)
	_ = svc.RegisterDevice(ctx, userID, "live-token", entity.PlatformIOS)

	err := svc.SendCriticalAlert(ctx, userID, uuid.New(), uuid.New(), "MyApp", "s.myshopify.com",
		valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed)
	if err == nil {
		t.Fatal("expected transient send error to be surfaced, got nil")
	}
	if _, e := tokenRepo.FindByToken(ctx, "live-token"); e != nil {
		t.Fatal("transient error must NOT prune the token")
	}
}

// TestNotificationService_MixedDeadAndLiveTokens: a dead token is pruned while a live
// token still receives the push; pruning alone is not surfaced as an error.
func TestNotificationService_MixedDeadAndLiveTokens(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	tokenRepo := newMockDeviceTokenRepository()
	prefsRepo := newMockNotificationPreferencesRepository()
	push := newMockPushNotificationProvider()
	push.errForToken = map[string]error{"dead": entity.ErrPushTokenUnregistered}
	svc := NewNotificationService(tokenRepo, prefsRepo, push)
	_ = svc.RegisterDevice(ctx, userID, "dead", entity.PlatformIOS)
	_ = svc.RegisterDevice(ctx, userID, "live", entity.PlatformAndroid)

	err := svc.SendCriticalAlert(ctx, userID, uuid.New(), uuid.New(), "MyApp", "s.myshopify.com",
		valueobject.RiskStateSafe, valueobject.RiskStateOneCycleMissed)
	if err != nil {
		t.Fatalf("pruning a dead token must not surface as an error, got %v", err)
	}
	if _, e := tokenRepo.FindByToken(ctx, "dead"); e == nil {
		t.Error("dead token should have been pruned")
	}
	if _, e := tokenRepo.FindByToken(ctx, "live"); e != nil {
		t.Error("live token should remain")
	}
	delivered := false
	for _, n := range push.sentNotifications {
		if n.deviceToken == "live" {
			delivered = true
		}
	}
	if !delivered {
		t.Error("live token should still have received the push")
	}
}
