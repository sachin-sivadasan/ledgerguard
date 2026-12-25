package scheduler

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
)

// dailySummarySender is the one NotificationService method this scheduler uses,
// as a port so the per-app filter can be tested.
// *service.NotificationService satisfies it.
type dailySummarySender interface {
	// hour is the dedupe key's grain (see sent_notifications); force bypasses
	// the claim for the admin ?force=true re-send path.
	SendDailySummary(ctx context.Context, userID uuid.UUID, appName string, snapshot *entity.DailyMetricsSnapshot, hour int, force bool) error
}

// NotificationScheduler handles scheduled daily summary notifications
type NotificationScheduler struct {
	notificationSvc dailySummarySender
	prefsRepo       repository.NotificationPreferencesRepository
	snapshotRepo    repository.DailyMetricsSnapshotRepository
	appRepo         repository.AppRepository
	partnerRepo     repository.PartnerAccountRepository
	checkInterval   time.Duration
	lastCheckedHour int

	// leaseGate reports whether this instance still holds the scheduler
	// lease; nil means unleased and everything proceeds. Consulted between
	// users inside checkAndSend, not only at entry: this loop sends one real
	// email or push PER USER PER APP, so a lease lost halfway means the
	// instance that took it is already sending the same batch again.
	leaseGate func() bool

	stopCh chan struct{}
	doneCh chan struct{}

	// started reports whether run() ever began (and will therefore ever
	// close doneCh). See Stop.
	started atomic.Bool
}

// NewNotificationScheduler creates a new NotificationScheduler
func NewNotificationScheduler(
	notificationSvc dailySummarySender,
	prefsRepo repository.NotificationPreferencesRepository,
	snapshotRepo repository.DailyMetricsSnapshotRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
) *NotificationScheduler {
	return &NotificationScheduler{
		notificationSvc: notificationSvc,
		prefsRepo:       prefsRepo,
		snapshotRepo:    snapshotRepo,
		appRepo:         appRepo,
		partnerRepo:     partnerRepo,
		checkInterval:   15 * time.Minute,
		lastCheckedHour: -1,
		stopCh:          make(chan struct{}),
		doneCh:          make(chan struct{}),
	}
}

// WithLeaseGate installs the mid-pass lease check. See the leaseGate field.
func (s *NotificationScheduler) WithLeaseGate(gate func() bool) *NotificationScheduler {
	s.leaseGate = gate
	return s
}

func (s *NotificationScheduler) holdsLease() bool {
	return s.leaseGate == nil || s.leaseGate()
}

// CheckOnce performs exactly one scheduled check, honouring the once-per-hour
// gate.
//
// Exported so LeasedScheduler can drive the pass while owning the ticker, which
// is what lets a standby send the hour's summaries the moment it acquires the
// lease instead of waiting for its own boot-relative tick. Deliberately NOT
// RunOnce, which resets lastCheckedHour and so forces a resend.
func (s *NotificationScheduler) CheckOnce(ctx context.Context) { s.checkAndSend(ctx) }

// Interval is the scheduler's work interval, for a LeasedScheduler wrapping it.
func (s *NotificationScheduler) Interval() time.Duration { return s.checkInterval }

// Start begins the scheduler
func (s *NotificationScheduler) Start(ctx context.Context) {
	go s.run(ctx)
}

// Stop gracefully stops the scheduler. It returns immediately if the loop was
// never started: LeasedScheduler drives the pass itself and never calls
// Start, so nothing listens on stopCh and nothing will ever close doneCh --
// and the shutdown drain calls Stop on every scheduler it constructed, with
// no timeout. Without this guard that is a hang to SIGKILL. Same reasoning
// as SyncScheduler.Stop.
func (s *NotificationScheduler) Stop() {
	if !s.started.Load() {
		return
	}
	close(s.stopCh)
	<-s.doneCh
}

func (s *NotificationScheduler) run(ctx context.Context) {
	s.started.Store(true)
	defer close(s.doneCh)

	// Per-iteration recovery: a recover at the top of run() would RETURN, silently
	// ending the schedule after one panic. Wrapping each tick keeps it alive.
	tick := func() {
		defer logging.Recover(ctx, "notification-scheduler-tick")
		s.checkAndSend(ctx)
	}

	ticker := time.NewTicker(s.checkInterval)
	defer ticker.Stop()

	// Check immediately on start
	tick()

	for {
		select {
		case <-ticker.C:
			tick()
		case <-s.stopCh:
			logging.FromContext(ctx).Info("notification scheduler stopped")
			return
		case <-ctx.Done():
			logging.FromContext(ctx).Info("notification scheduler context cancelled")
			return
		}
	}
}

func (s *NotificationScheduler) checkAndSend(ctx context.Context) {
	now := time.Now().UTC()
	currentHour := now.Hour()

	// Skip if we already checked this hour
	if currentHour == s.lastCheckedHour {
		return
	}

	logging.FromContext(ctx).Info("checking for daily summary", zap.Int("hour", currentHour))

	// Find users who have daily summary enabled at this hour
	userIDs, err := s.prefsRepo.FindUsersWithDailySummaryAtHour(ctx, currentHour)
	if err != nil {
		logging.FromContext(ctx).Error("failed to query users for daily summary", zap.Error(err))
		// lastCheckedHour is NOT advanced: this check never ran, so the next
		// tick must try again rather than believing the hour is done.
		return
	}

	if len(userIDs) == 0 {
		logging.FromContext(ctx).Info("no users with daily summary at hour", zap.Int("hour", currentHour))
		// Nothing to retry -- the hour genuinely had no work, so mark it
		// checked to skip the repeat query on every tick for the rest of
		// the hour.
		s.lastCheckedHour = currentHour
		return
	}

	logging.FromContext(ctx).Info("found users for daily summary", zap.Int("count", len(userIDs)), zap.Int("hour", currentHour))

	// Send daily summary to each user
	for i, userID := range userIDs {
		if !s.holdsLease() {
			logging.FromContext(ctx).Warn("notification scheduler: lease lost mid-pass; stopping before the remaining users",
				zap.Int("sent_to", i), zap.Int("total", len(userIDs)))
			// lastCheckedHour is NOT advanced: this batch was aborted
			// part-way, and the next tick (this instance regaining the
			// lease, or another instance) must retry the remaining users.
			return
		}
		s.sendDailySummaryToUser(ctx, userID, currentHour, false)
	}

	// Mark the hour checked only now, AFTER every user in it was attempted --
	// not before the loop ran. This is the second half of the restart-resend
	// fix (sent_notifications / ClaimSend): it is safe to move this
	// assignment here ONLY because re-attempting the whole hour can no
	// longer duplicate anything. Before that table existed, this marker had
	// to be set up front, because retrying the hour on the next tick would
	// have resent to every user already reached in this pass. Now
	// ClaimSend's (user_id, app_id, sent_date, hour, kind) primary key makes
	// an already-sent user's retry a no-op, so a batch aborted by a panic, a
	// lost lease, or any other early return is safe to replay in full.
	s.lastCheckedHour = currentHour
}

func (s *NotificationScheduler) sendDailySummaryToUser(ctx context.Context, userID uuid.UUID, hour int, force bool) {
	// Get partner account for this user
	partnerAccount, err := s.partnerRepo.FindByUserID(ctx, userID)
	if err != nil || partnerAccount == nil {
		logging.FromContext(ctx).Warn("no partner account for user, skipping", zap.String("user_id", userID.String()))
		return
	}

	// Get apps for the partner account
	apps, err := s.appRepo.FindByPartnerAccountID(ctx, partnerAccount.ID)
	if err != nil {
		logging.FromContext(ctx).Error("failed to find apps for user", zap.String("user_id", userID.String()), zap.Error(err))
		return
	}

	logging.FromContext(ctx).Info("user apps found, sending summaries", zap.String("user_id", userID.String()), zap.Int("count", len(apps)))

	for _, app := range apps {
		// Never email a developer about their sample data. This loop sends one
		// daily summary PER APP, so an unguarded demo app means a real email
		// reporting fake stores' MRR as the developer's own.
		if app.IsDemo {
			continue
		}

		snapshot, err := s.snapshotRepo.FindLatestByAppID(ctx, app.ID)
		if err != nil {
			logging.FromContext(ctx).Warn("no snapshot for app, skipping", zap.String("app_name", app.Name), zap.String("app_id", app.ID.String()), zap.Error(err))
			continue
		}

		if err := s.notificationSvc.SendDailySummary(ctx, userID, app.Name, snapshot, hour, force); err != nil {
			logging.FromContext(ctx).Warn("failed to send summary for app", zap.String("app_name", app.Name), zap.String("user_id", userID.String()), zap.Error(err))
		} else {
			logging.FromContext(ctx).Info("sent daily summary for app", zap.String("app_name", app.Name), zap.String("user_id", userID.String()), zap.Int64("mrr_cents", snapshot.ActiveMRRCents))
		}
	}
}

// SetCheckInterval allows customizing the check interval (for testing)
func (s *NotificationScheduler) SetCheckInterval(interval time.Duration) {
	s.checkInterval = interval
}

// RunOnce performs a single check cycle (for testing)
func (s *NotificationScheduler) RunOnce(ctx context.Context) {
	// Reset last checked hour to force a check
	s.lastCheckedHour = -1
	s.checkAndSend(ctx)
}

// RunForHour triggers daily summary for a specific UTC hour (admin/testing).
// force bypasses the sent_notifications dedupe claim — the admin
// ?force=true re-send trigger's whole reason to exist. Returns the number
// of users notified.
func (s *NotificationScheduler) RunForHour(ctx context.Context, hour int, force bool) int {
	logging.FromContext(ctx).Info("admin trigger: running daily summary for hour",
		zap.Int("hour", hour), zap.Bool("force", force))

	userIDs, err := s.prefsRepo.FindUsersWithDailySummaryAtHour(ctx, hour)
	if err != nil {
		logging.FromContext(ctx).Error("admin trigger: failed to query users", zap.Error(err))
		return 0
	}

	if len(userIDs) == 0 {
		logging.FromContext(ctx).Info("admin trigger: no users with daily summary at hour", zap.Int("hour", hour))
		return 0
	}

	logging.FromContext(ctx).Info("admin trigger: sending to users", zap.Int("count", len(userIDs)))
	for _, userID := range userIDs {
		s.sendDailySummaryToUser(ctx, userID, hour, force)
	}

	return len(userIDs)
}
