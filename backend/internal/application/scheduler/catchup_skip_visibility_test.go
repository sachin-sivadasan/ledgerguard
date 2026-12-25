package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// stubBlockedEnqueuer refuses every app the way QueueSyncService does when a
// job of the same type is already pending or processing.
//
// The pre-existing stubEnqueuer always returns a non-nil job, which is why the
// skip branch had never been executed by any test in this package (F139).
type stubBlockedEnqueuer struct {
	blocking *entity.SyncJob
	calls    int
}

func (s *stubBlockedEnqueuer) EnqueueCatchupSync(ctx context.Context, appID, userID, partnerAccountID uuid.UUID, jobType string, lookbackDays int) (*entity.SyncJob, error) {
	s.calls++
	return nil, &service.DuplicateActiveJobError{Existing: s.blocking}
}

// An app that is skipped loses its ENTIRE nightly — since ADR-059 the catch-up
// is one orchestrated full_sync per app, so the skip costs transactions,
// events, status reconciliation and the daily snapshot. The watermark is now
// claimed AFTER the per-app loop completes (Task 7), so a skip here is a
// property of that one app's enqueue call, not of when the day gets marked done.
//
// The old code returned (nil, nil) and the loop's `else if job != nil` dropped
// it on the floor: no log, no counter, nothing to alert on. This test asserts
// the Warn exists and names the job in the way, because a count alone does not
// tell an operator which job to clear.
func TestDailyCatchupScheduler_LogsSkippedAppWithBlockingJob(t *testing.T) {
	core, recorded := observer.New(zapcore.WarnLevel)
	ctx := logging.ContextWithLogger(context.Background(), zap.New(core))

	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App", TrackingEnabled: true}
	blocking := &entity.SyncJob{
		ID:        uuid.New(),
		AppID:     app.ID,
		JobType:   entity.SyncJobTypeFullSync,
		Status:    entity.SyncJobStatusPending,
		CreatedAt: time.Now().Add(-26 * time.Hour),
	}

	enqueuer := &stubBlockedEnqueuer{blocking: blocking}
	s := NewDailyCatchupScheduler(enqueuer, &stubAppRepo{apps: []*entity.App{app}}, &stubPartnerRepo{account: account}, nil)

	count := s.RunOnce(ctx, 2)

	if enqueuer.calls != 1 {
		t.Fatalf("the enqueuer was called %d times, want 1 — the loop never reached the app, so this test proves nothing", enqueuer.calls)
	}
	if count != 0 {
		t.Errorf("RunOnce reported %d jobs enqueued, want 0 — a skip is not an enqueue", count)
	}

	entries := recorded.All()
	if len(entries) == 0 {
		t.Fatal("an app lost its whole nightly sync and nothing was logged at Warn or above")
	}

	var found bool
	for _, e := range entries {
		fields := e.ContextMap()
		if id, ok := fields["blocking_job_id"]; ok && id == blocking.ID.String() {
			found = true
			if got := fields["app_id"]; got != app.ID.String() {
				t.Errorf("log names app_id %v, want %s", got, app.ID)
			}
			if got := fields["blocking_job_status"]; got != string(entity.SyncJobStatusPending) {
				t.Errorf("log names blocking_job_status %v, want pending", got)
			}
			// Age is what tells an operator this is an orphan rather than a
			// sync that happens to be running right now.
			age, ok := fields["blocking_job_age"].(time.Duration)
			if !ok || age < 24*time.Hour {
				t.Errorf("log names blocking_job_age %v, want the real age (>24h)", fields["blocking_job_age"])
			}
		}
	}
	if !found {
		t.Errorf("no log line identified the blocking job; an operator cannot act on %d lines that do not name it", len(entries))
	}
}

// A duplicate skip and a genuine enqueue failure are different events and must
// not be collapsed: the first means "something is stuck, go clear it", the
// second means "the enqueue path is broken".
func TestDailyCatchupScheduler_DistinguishesSkipFromFailure(t *testing.T) {
	blocking := &entity.SyncJob{ID: uuid.New(), Status: entity.SyncJobStatusProcessing, CreatedAt: time.Now()}
	dupErr := error(&service.DuplicateActiveJobError{Existing: blocking})

	var target *service.DuplicateActiveJobError
	if !errors.As(dupErr, &target) {
		t.Fatal("errors.As did not match DuplicateActiveJobError — the scheduler's switch would treat a skip as a failure")
	}
	if errors.As(errors.New("redis down"), &target) {
		t.Error("a plain error matched DuplicateActiveJobError — every enqueue failure would be reported as a skip")
	}
	if dupErr.Error() == "" {
		t.Error("DuplicateActiveJobError has an empty message")
	}
}
