package processors

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
)

// testUnitPerHour is the fixed scale this file uses to turn the REAL
// childWaitTimeout (hours, task 11 / ADR-080) into a fast, deterministic test
// duration without losing the proportions that matter. Both sides of every
// comparison below are run through this SAME ratio, so the test's verdict
// tracks whatever childWaitTimeout currently says in the source, rather than
// a number copied into the test by hand. That is deliberate: mutating
// childWaitTimeout back to its pre-task-11 value (2h) must change what this
// file asserts, not just what production does.
const testUnitPerHour = 60 * time.Millisecond

func scaleDownRealDuration(d time.Duration) time.Duration {
	return time.Duration(float64(d) / float64(time.Hour) * float64(testUnitPerHour))
}

// simulatedWorstCaseContention stands in for the realistic worst case this
// task exists to survive: several apps of one partner org, each running a
// Wave 2 status_sync, serially contending for ONE shared fleet-wide Redis
// bucket (task 10). It is picked to sit ABOVE the pre-task-11 childWaitTimeout
// (2h: worstCaseContendedWaveDuration, which the derivation comment on
// childWaitTimeout shows lands EXACTLY on the old deadline with zero margin)
// and comfortably BELOW the re-derived one (6h), so this one duration
// discriminates the two: the old deadline must abandon a wave that takes this
// long, the new one must not.
const simulatedWorstCaseContention = 3 * time.Hour

// settleAllWaves repeatedly marks every outstanding child job completed,
// because FullSyncProcessor.Process runs three sequential waves and a single
// completeChildren() call only settles whichever wave is currently
// outstanding — later waves are created only after Process observes the
// current one is done.
func settleAllWaves(ctx context.Context, repo *mockSyncJobRepo, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			repo.completeChildren()
		}
	}
}

// TestFullSyncProcessor_SlowWaveUnderFleetContentionIsNotAbandoned is the
// guard task 11 exists to add. Before task 10's fleet-wide rate limiter, a
// wave this slow could not legitimately happen — each process had its own
// budget. After it, one app's wave can legitimately take this long because it
// is queued behind every other same-org app's wave against one shared
// bucket, and the parent MUST wait it out rather than abandoning healthy,
// still-running children (ADR-060's abandonment is for genuinely stuck jobs,
// not slow-but-progressing ones).
//
// This guard DISCOVERS its subject by reading the real, current
// childWaitTimeout out of the source (scaled down), instead of asserting a
// copied-in number — see testUnitPerHour's comment. Mutation (a) in the task
// report reverts childWaitTimeout to its pre-task-11 value and reruns this
// exact test to show it then fails by abandoning the children.
func TestFullSyncProcessor_SlowWaveUnderFleetContentionIsNotAbandoned(t *testing.T) {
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

	scaledTimeout := scaleDownRealDuration(childWaitTimeout)
	scaledDelay := scaleDownRealDuration(simulatedWorstCaseContention)
	// Deliberately NO sanity short-circuit here if scaledDelay >= scaledTimeout:
	// that relationship is exactly what a too-short childWaitTimeout produces,
	// and Process() below must be the thing that demonstrates it — by
	// abandoning the children — not a meta-check that reports it instead.

	p := NewFullSyncProcessor(syncJobRepo, client, lm, pt)
	p.SetPollInterval(5 * time.Millisecond)
	p.SetChildTimeout(scaledTimeout)

	ctx, cancel := context.WithTimeout(context.Background(), scaledTimeout*3)
	defer cancel()

	// Children do not complete until scaledDelay has elapsed, simulating the
	// wave queued behind every other same-org app's wave on the shared
	// bucket. Only after that does settling begin, repeatedly, to carry all
	// three waves through to completion.
	settleCtx, stopSettling := context.WithCancel(ctx)
	defer stopSettling()
	go func() {
		select {
		case <-time.After(scaledDelay):
		case <-ctx.Done():
			return
		}
		settleAllWaves(settleCtx, syncJobRepo, 5*time.Millisecond)
	}()

	err := p.Process(ctx, payload)
	if err != nil {
		t.Fatalf("Process returned %v; a wave that legitimately takes %s under fleet "+
			"contention must not be abandoned by a childWaitTimeout of %s", err, scaledDelay, scaledTimeout)
	}
}

// TestFullSyncProcessor_TimeoutTooShortAbandonsChildren is this file's
// in-test negative control: it proves settleAllWaves/the harness above CAN
// produce an abandonment, by deliberately using a timeout shorter than the
// simulated delay (rather than relying solely on an external source edit to
// prove the detection path works at all). The error must name the
// abandonment — "outstanding" children — not just report a generic
// cancellation or ctx deadline.
func TestFullSyncProcessor_TimeoutTooShortAbandonsChildren(t *testing.T) {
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

	tooShort := scaleDownRealDuration(simulatedWorstCaseContention) / 4

	p := NewFullSyncProcessor(syncJobRepo, client, lm, pt)
	p.SetPollInterval(5 * time.Millisecond)
	p.SetChildTimeout(tooShort)

	// Generous wall-clock budget for the TEST itself; the timeout under test
	// is tooShort, enforced by FullSyncProcessor, not by this context.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Children are never settled — the wave must be abandoned on tooShort,
	// not merely run out the outer test context.
	err := p.Process(ctx, payload)
	if err == nil {
		t.Fatalf("Process returned nil; a wave with no progress at all past its timeout " +
			"must be abandoned, not reported as a clean sync")
	}
	if !strings.Contains(err.Error(), "timed out") || !strings.Contains(err.Error(), "waiting for children") {
		t.Fatalf("Process error = %q; want it to name the abandonment (timed out ... "+
			"waiting for children ...), not just any failure", err.Error())
	}
}
