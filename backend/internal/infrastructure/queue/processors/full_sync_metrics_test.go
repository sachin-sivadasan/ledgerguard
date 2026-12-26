package processors

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
)

// histogramSampleCount discovers how many observations a HistogramVec series
// has recorded, by asking the metric itself to serialize (Write), rather than
// listing an expected count. A series that was never observed (SetMetrics not
// wired, or the Observe call removed) reports 0, which the caller below
// treats as a hard failure, not a quiet pass.
func histogramSampleCount(t *testing.T, hv *prometheus.HistogramVec, labelValues ...string) uint64 {
	t.Helper()
	obs, err := hv.GetMetricWithLabelValues(labelValues...)
	if err != nil {
		t.Fatalf("GetMetricWithLabelValues(%v): %v", labelValues, err)
	}
	metric, ok := obs.(prometheus.Metric)
	if !ok {
		t.Fatalf("observer for %v does not implement prometheus.Metric", labelValues)
	}
	var pb dto.Metric
	if err := metric.Write(&pb); err != nil {
		t.Fatalf("Write: %v", err)
	}
	return pb.GetHistogram().GetSampleCount()
}

// "Nightly wall-clock per app": FullSyncProcessor.Process must report its own
// duration, labeled by app_id and outcome, to whatever histogram SetMetrics
// attached. This guard DISCOVERS the series by label (app_id from the actual
// payload, not a hardcoded placeholder) so it would fail to find anything if
// a future change swapped the label value out from under it.
func TestFullSyncProcessor_ObservesDurationPerApp(t *testing.T) {
	client, lm, pt := setupRedis(t)
	syncJobRepo := newMockSyncJobRepo()

	appID, userID, partnerID := uuid.New(), uuid.New(), uuid.New()
	parent := entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeFullSync, 0)
	syncJobRepo.jobs[parent.ID] = parent

	payload := &queue.SyncJobPayload{
		JobID: parent.ID, AppID: appID, UserID: userID,
		PartnerAccountID: partnerID, JobType: entity.SyncJobTypeFullSync,
		EnqueuedAt: time.Now().UTC(),
	}

	p := NewFullSyncProcessor(syncJobRepo, client, lm, pt)
	p.SetPollInterval(10 * time.Millisecond)
	p.SetChildTimeout(5 * time.Second)

	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "test_full_sync_duration_seconds",
		Help:    "test",
		Buckets: prometheus.DefBuckets,
	}, []string{"app_id", "status"})
	p.SetMetrics(duration)

	// Before any run, nothing has been observed for this app — this is the
	// guard's negative control, run inline rather than only argued about.
	if before := histogramSampleCount(t, duration, appID.String(), "success"); before != 0 {
		t.Fatalf("histogram already has %d samples before Process ran", before)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-done:
				return
			case <-time.After(60 * time.Millisecond):
				syncJobRepo.completeChildren()
			case <-ctx.Done():
				return
			}
		}
	}()

	if err := p.Process(ctx, payload); err != nil {
		t.Fatalf("Process returned %v, want a clean sync", err)
	}

	got := histogramSampleCount(t, duration, appID.String(), "success")
	if got == 0 {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: full_sync_duration_seconds{app_id=%s,status=success} recorded 0 samples after a successful Process run — the nightly wall-clock-per-app instrument did not fire", appID)
	}
	if got != 1 {
		t.Fatalf("full_sync_duration_seconds{app_id=%s,status=success} sample count = %d, want exactly 1 for one Process call", appID, got)
	}

	// The failure label must never gain a sample from a run that succeeded.
	if failed := histogramSampleCount(t, duration, appID.String(), "failure"); failed != 0 {
		t.Fatalf("status=failure recorded %d samples for a run that returned nil error", failed)
	}
}

// A failing run must be labeled status=failure, on the SAME app_id, not
// silently uncounted or miscounted onto "success".
func TestFullSyncProcessor_ObservesDurationOnPartialFailure(t *testing.T) {
	client, lm, pt := setupRedis(t)
	syncJobRepo := newMockSyncJobRepo()

	appID, userID, partnerID := uuid.New(), uuid.New(), uuid.New()
	parent := entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeFullSync, 0)
	syncJobRepo.jobs[parent.ID] = parent

	payload := &queue.SyncJobPayload{
		JobID: parent.ID, AppID: appID, UserID: userID,
		PartnerAccountID: partnerID, JobType: entity.SyncJobTypeFullSync,
		EnqueuedAt: time.Now().UTC(),
	}

	p := NewFullSyncProcessor(syncJobRepo, client, lm, pt)
	p.SetPollInterval(10 * time.Millisecond)
	p.SetChildTimeout(5 * time.Second)

	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "test_full_sync_duration_seconds_2",
		Help:    "test",
		Buckets: prometheus.DefBuckets,
	}, []string{"app_id", "status"})
	p.SetMetrics(duration)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-done:
				return
			case <-time.After(60 * time.Millisecond):
				syncJobRepo.terminateChildren(1, entity.SyncJobStatusFailed)
			case <-ctx.Done():
				return
			}
		}
	}()

	err := p.Process(ctx, payload)
	if err == nil {
		t.Fatalf("Process returned nil, want a partial-failure error")
	}

	if got := histogramSampleCount(t, duration, appID.String(), "failure"); got != 1 {
		t.Fatalf("full_sync_duration_seconds{app_id=%s,status=failure} sample count = %d, want 1", appID, got)
	}
	if got := histogramSampleCount(t, duration, appID.String(), "success"); got != 0 {
		t.Fatalf("status=success recorded %d samples for a run that returned an error", got)
	}
}
