package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
)

const recoveryGracePeriod = 2 * time.Minute

// sweepLeaseTTL bounds how long one instance's crash-recovery sweep blocks
// the same sweep on every other instance. It must outlast any observed
// sweep (a FindByStatus scan plus per-job re-enqueues) but stay well under
// the 10-minute periodic interval, so a sweeper that crashed mid-sweep does
// not block the next scheduled run.
const sweepLeaseTTL = 5 * time.Minute

// sweepLeaseName is the single lease shared by every sweep entry point.
//
// A previous version gave RecoverOnStartup, recoverStuckJobs and
// recoverOrphanedPending three independent lease names so that
// recoverStuckJobs (holding "periodic") could call into
// recoverOrphanedPending (holding "pending") without self-deadlocking. That
// meant "one sweep at a time" was actually "one of each KIND of sweep at a
// time" — container B's RecoverOnStartup could still run concurrently with
// container A's ticker-driven recoverStuckJobs → recoverOrphanedPending,
// and both passes re-enqueue the same `pending` rows off a `queuedJobIDs`
// snapshot taken before either one enqueues, which is exactly the
// double-enqueue Step 6 exists to prevent (Review round 1, Important 1).
//
// One name means recoverStuckJobsImpl must NOT call the leased
// recoverOrphanedPending wrapper — it would try to acquire a lease it is
// already holding and always decline. It calls recoverOrphanedPendingImpl
// directly instead, which also means a periodic tick mints exactly one
// correlation id for both halves of its work (Review round 1, Minor 4).
const sweepLeaseName = "recovery-sweep"

// withSweepLease acquires the shared sweep lease, attaches a correlation id
// to ctx for every log entry the sweep emits — including the decline and
// acquire-error entries themselves (Review round 1, Minor 3: these used to
// log before the id was attached) — and runs fn only if the lease was
// acquired, releasing it on exit. Not acquiring the lease is the normal
// outcome for every instance but one running the same sweep concurrently —
// it is logged at Info, never Error, and fn does not run.
// It reports whether fn actually ran, so a caller that must not simply give
// up (RecoverOnStartup) can retry on a bounded schedule.
func (rs *RecoveryService) withSweepLease(ctx context.Context, fn func(ctx context.Context)) (ran bool) {
	// The holder is per-SWEEP, not per-instance. With a bare instanceID()
	// (the hostname) a sweep that outran sweepLeaseTTL would lose the lease,
	// the same host's NEXT sweep would acquire it, and the first sweep's
	// deferred ReleaseSweepLease would then match on hostname and delete the
	// LIVE sweep's lease — handing a third sweep the right to run
	// concurrently with it, which is precisely what this lease exists to
	// prevent. Appending the sweep id makes the compare-and-delete identify
	// the one sweep that acquired it.
	sweepID := uuid.NewString()
	holder := instanceID() + "-" + sweepID
	ctx = logging.ContextWithLogger(ctx, logging.FromContext(ctx).With(
		zap.String("request_id", sweepID),
		zap.String("sweep", sweepLeaseName),
		zap.String("instance_id", holder),
	))

	acquired, err := rs.lockManager.AcquireSweepLease(ctx, sweepLeaseName, holder, sweepLeaseTTL)
	if err != nil {
		logging.FromContext(ctx).Error("recovery: sweep lease acquisition failed", zap.Error(err))
		return false
	}
	if !acquired {
		logging.FromContext(ctx).Info("recovery: another instance holds the sweep lease; skipping")
		return false
	}
	defer func() {
		if err := rs.lockManager.ReleaseSweepLease(ctx, sweepLeaseName, holder); err != nil {
			logging.FromContext(ctx).Error("recovery: failed to release sweep lease", zap.Error(err))
		}
	}()

	fn(ctx)
	return true
}

// logQueueDepth logs one queue's depth, or the failure to read it — never a
// made-up number standing in for an unanswered Redis.
func (rs *RecoveryService) logQueueDepth(ctx context.Context, name, key string) {
	depth, err := rs.client.LLen(ctx, key).Result()
	if err != nil {
		logging.FromContext(ctx).Error("recovery: could not read queue depth",
			zap.String("queue", name), zap.Error(err))
		return
	}
	logging.FromContext(ctx).Info("recovery: queue depth",
		zap.String("queue", name), zap.Int64("depth", depth))
}

// pendingOrphanAfter is how old a `pending` row must be before the periodic
// sweep will treat it as orphaned. It only has to outlast the gap between
// Create and Enqueue in EnqueueCatchupSync, which is one Redis round trip; the
// margin is for a paused process.
const pendingOrphanAfter = 10 * time.Minute

// RecoveryService handles recovery of stuck or lost sync jobs
type RecoveryService struct {
	syncJobRepo repository.SyncJobRepository
	client      *redis.Client
	lockManager *LockManager
	interval    time.Duration
	stopCh      chan struct{}

	// startupRetryInterval/startupRetryMax bound RecoverOnStartup's retry.
	// Fields rather than the constants directly so a test can shrink the
	// schedule, exactly as LockManager.SetIntervalsForTest does.
	startupRetryInterval time.Duration
	startupRetryMax      int
}

// SetStartupRetryForTest shrinks RecoverOnStartup's bounded retry schedule
// so a test does not have to wait 30-second real-time intervals.
func (rs *RecoveryService) SetStartupRetryForTest(interval time.Duration, maxRetries int) {
	rs.startupRetryInterval = interval
	rs.startupRetryMax = maxRetries
}

// NewRecoveryService creates a new recovery service
func NewRecoveryService(
	syncJobRepo repository.SyncJobRepository,
	client *redis.Client,
	lockManager *LockManager,
	interval time.Duration,
) *RecoveryService {
	return &RecoveryService{
		syncJobRepo: syncJobRepo,
		client:      client,
		lockManager: lockManager,
		interval:    interval,
		stopCh:      make(chan struct{}),

		startupRetryInterval: startupSweepRetryInterval,
		startupRetryMax:      startupSweepMaxRetries,
	}
}

// startupSweepRetryInterval / startupSweepMaxRetries bound the retry
// RecoverOnStartup performs when it cannot take the sweep lease. Their
// product (5 minutes) is sweepLeaseTTL on purpose: that is the longest a
// lease left behind by a process that died MID-sweep can outlive it, and
// covering exactly that window is the whole point.
const (
	startupSweepRetryInterval = 30 * time.Second
	startupSweepMaxRetries    = 10
)

// RecoverOnStartup re-enqueues stuck jobs on server startup, retrying on a
// bounded schedule if the sweep lease is unavailable.
//
// The retry exists because of the crash-loop case. Before the lease, startup
// recovery ALWAYS ran; now a process that dies mid-sweep leaves the lease
// behind for up to sweepLeaseTTL, and a restart inside that window declines
// and does nothing — a container restarting every few seconds therefore
// never recovers anything, and the stuck jobs wait for the 10-minute ticker
// that the next crash also interrupts.
//
// Of the three options (a shorter lease for the startup sweep, a bounded
// retry, accept-and-document) this is the bounded retry:
//
//   - a shorter startup lease is wrong at the other end — the lease must
//     outlast a real sweep, and a sweep is a full FindByStatus scan plus
//     per-job re-enqueues;
//   - accept-and-document leaves the crash-loop case with no recovery at
//     all for as long as the loop lasts.
//
// The retry is deliberately NOT an unbounded wait: at most
// startupSweepMaxRetries attempts, each one a single SETNX, stopping at the
// first sweep that runs and at Stop()/ctx cancellation. It runs in the
// background so boot is never blocked by it. If the lease was held by a
// LIVE sweep on another instance, a later attempt may run a second sweep
// after that one finished — which is exactly what the 10-minute ticker
// would do anyway, and the sweep is idempotent (it acts only on jobs with
// no heartbeat).
func (rs *RecoveryService) RecoverOnStartup(ctx context.Context) {
	if rs.withSweepLease(ctx, rs.recoverOnStartup) {
		return
	}

	go func() {
		defer logging.Recover(ctx, "queue-startup-recovery-retry")
		for attempt := 1; attempt <= rs.startupRetryMax; attempt++ {
			select {
			case <-time.After(rs.startupRetryInterval):
			case <-rs.stopCh:
				return
			case <-ctx.Done():
				return
			}
			if rs.withSweepLease(ctx, rs.recoverOnStartup) {
				return
			}
		}
		logging.FromContext(ctx).Warn("recovery: startup sweep never got the lease; leaving it to the periodic sweep",
			zap.Int("attempts", rs.startupRetryMax),
			zap.Duration("waited", rs.startupRetryInterval*time.Duration(rs.startupRetryMax)))
	}()
}

func (rs *RecoveryService) recoverOnStartup(ctx context.Context) {
	// Check Redis queue depths
	// Never log a depth we could not read. `regularLen, _ := LLen(...)`
	// printed 0 on a Redis error, which is a FABRICATED fact — and the most
	// misleading one available here, since "0" is the operator's shorthand
	// for a drained queue.
	rs.logQueueDepth(ctx, "regular", RegularQueueKey)
	rs.logQueueDepth(ctx, "full_sync", FullSyncQueueKey)

	// Re-enqueue processing jobs without heartbeat
	processingJobs, err := rs.syncJobRepo.FindByStatus(ctx, entity.SyncJobStatusProcessing)
	if err != nil {
		logging.FromContext(ctx).Error("recovery: failed to find processing jobs", zap.Error(err))
		return
	}

	staleCount := 0
	aliveCount := 0
	// Separate from aliveCount on purpose. `if err != nil || hasHB {
	// aliveCount++ }` folded a Redis outage into the operator-facing "alive"
	// tally, so a total failure to read any heartbeat reported a perfectly
	// healthy fleet. The ACTION is unchanged — a heartbeat we cannot read is
	// not an absent heartbeat, so the job is left alone, same as a live one
	// (see releaseIfDead: "a release this call cannot confirm is not a
	// release") — but the count must not claim we know it is alive.
	unknownCount := 0
	recovered := 0
	recoveredIDs := make(map[uuid.UUID]bool)
	// First pass: identify all stale jobs
	staleJobs := make([]*entity.SyncJob, 0)
	for _, job := range processingJobs {
		hasHB, err := rs.lockManager.HasHeartbeat(ctx, job.ID)
		if err != nil {
			unknownCount++
			logging.FromContext(ctx).Warn("recovery: could not read a job's heartbeat; leaving it alone",
				zap.String("job_id", job.ID.String()), zap.Error(err))
			continue
		}
		if hasHB {
			aliveCount++
			continue
		}
		staleCount++
		staleJobs = append(staleJobs, job)
		recoveredIDs[job.ID] = true
	}

	// Second pass: only re-enqueue parent jobs (full_sync) and orphaned jobs.
	// Skip child jobs whose parent is also being recovered — the parent will recreate them.
	for _, job := range staleJobs {
		if job.ParentJobID != nil && recoveredIDs[*job.ParentJobID] {
			// Re-check and release atomically before touching anything else. If the
			// job turns out to be alive (or the check itself failed), its heartbeat
			// and status are left exactly alone — MarkFailed does NOT run, because a
			// live child job is not in fact failing just because its parent is being
			// recovered.
			if !rs.releaseIfDead(ctx, job) {
				continue
			}
			logging.FromContext(ctx).Warn("recovery: skipping child job, parent will recreate it",
				zap.String("job_id", job.ID.String()),
				zap.String("job_type", job.JobType),
				zap.String("parent_job_id", job.ParentJobID.String()))
			// Mark back to failed so it doesn't get re-enqueued again
			_ = rs.syncJobRepo.MarkFailed(ctx, job.ID, "parent recovered — will be recreated")
			continue
		}

		if !rs.releaseIfDead(ctx, job) {
			continue
		}
		logging.FromContext(ctx).Info("recovery: re-enqueuing stale job, no heartbeat",
			zap.String("job_id", job.ID.String()),
			zap.String("job_type", job.JobType),
			zap.String("app_id", job.AppID.String()))
		if err := rs.reEnqueueJob(ctx, job); err != nil {
			logging.FromContext(ctx).Error("recovery: failed to re-enqueue job",
				zap.String("job_id", job.ID.String()),
				zap.Error(err))
			continue
		}
		recovered++
	}
	logging.FromContext(ctx).Info("recovery: processing jobs summary",
		zap.Int("total", len(processingJobs)),
		zap.Int("alive", aliveCount),
		zap.Int("heartbeat_unreadable", unknownCount),
		zap.Int("stale", staleCount),
		zap.Int("recovered", recovered))

	// Re-enqueue pending jobs (handles Redis flush scenarios)
	// Bug 14 fix: Do NOT release locks for pending jobs — they shouldn't hold locks.
	// If a lock exists for the same app+type, it belongs to an active worker.
	pendingJobs, err := rs.syncJobRepo.FindByStatus(ctx, entity.SyncJobStatusPending)
	if err != nil {
		logging.FromContext(ctx).Error("recovery: failed to find pending jobs", zap.Error(err))
		return
	}

	// Membership check: a pending row can still have its Redis queue item
	// sitting there (e.g. just Created, not yet Enqueued — or legitimately
	// backlogged behind other full_sync jobs). Redis is RDB-persisted, so
	// that item survives a restart, and re-enqueueing it here would run the
	// same job twice — exactly the reasoning recoverOrphanedPending already
	// applies via queuedJobIDs.
	queued, err := rs.queuedJobIDs(ctx)
	if err != nil {
		logging.FromContext(ctx).Error("recovery: could not read queue contents; leaving pending jobs alone", zap.Error(err))
		return
	}

	pendingRecovered := 0
	for _, job := range pendingJobs {
		if recoveredIDs[job.ID] {
			continue // Already handled in stale processing recovery
		}
		// Skip pending child jobs whose parent is being recovered
		if job.ParentJobID != nil && recoveredIDs[*job.ParentJobID] {
			logging.FromContext(ctx).Warn("recovery: skipping pending child job, parent will recreate it",
				zap.String("job_id", job.ID.String()),
				zap.String("job_type", job.JobType),
				zap.String("parent_job_id", job.ParentJobID.String()))
			_ = rs.syncJobRepo.MarkFailed(ctx, job.ID, "parent recovered — will be recreated")
			continue
		}
		if queued[job.ID] {
			continue // still has a live queue item — re-enqueueing would duplicate it
		}
		// Just re-enqueue to Redis without touching locks or status (already pending)
		payload := &SyncJobPayload{
			JobID:            job.ID,
			AppID:            job.AppID,
			UserID:           job.UserID,
			PartnerAccountID: job.PartnerAccountID,
			JobType:          job.JobType,
			ParentJobID:      job.ParentJobID,
			Priority:         job.Priority,
			EntityType:       job.EntityType,
			// Carry the window. It is not derivable from anything else on the row, and
			// without it a recovered catch-up silently becomes a full-history re-fetch:
			// TransactionProcessor treats 0 as SyncHistoryStart (F138).
			LookbackDays: job.LookbackDays,
			EnqueuedAt:   time.Now().UTC(),
		}
		if err := Enqueue(ctx, rs.client, payload); err != nil {
			logging.FromContext(ctx).Error("recovery: failed to re-enqueue pending job",
				zap.String("job_id", job.ID.String()),
				zap.Error(err))
			continue
		}
		pendingRecovered++
	}
	if pendingRecovered > 0 {
		logging.FromContext(ctx).Info("recovery: re-enqueued orphaned pending jobs",
			zap.Int("count", pendingRecovered))
	}

	logging.FromContext(ctx).Info("recovery: startup complete",
		zap.Int("processing_recovered", recovered),
		zap.Int("pending_recovered", pendingRecovered))
}

// StartPeriodicRecovery runs periodic recovery checks
func (rs *RecoveryService) StartPeriodicRecovery(ctx context.Context) {
	go func() {
		// Per-iteration recovery (see audit_retention_scheduler): a top-level
		// recover would end periodic recovery after a single panic, which is the
		// quietest possible failure for a crash-recovery service.
		sweep := func() {
			defer logging.Recover(ctx, "queue-periodic-recovery")
			rs.recoverStuckJobs(ctx)
		}
		ticker := time.NewTicker(rs.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				sweep()
			case <-rs.stopCh:
				return
			case <-ctx.Done():
				return
			}
		}
	}()
}

// Stop stops the periodic recovery
func (rs *RecoveryService) Stop() {
	close(rs.stopCh)
}

func (rs *RecoveryService) recoverStuckJobs(ctx context.Context) {
	rs.withSweepLease(ctx, rs.recoverStuckJobsImpl)
}

func (rs *RecoveryService) recoverStuckJobsImpl(ctx context.Context) {
	// Call the unleased impl directly, not the recoverOrphanedPending
	// wrapper: this function is already running inside the shared sweep
	// lease, and a second AcquireSweepLease on the same name/holder here
	// would always decline (see sweepLeaseName).
	rs.recoverOrphanedPendingImpl(ctx)

	processingJobs, err := rs.syncJobRepo.FindByStatus(ctx, entity.SyncJobStatusProcessing)
	if err != nil {
		logging.FromContext(ctx).Error("recovery: periodic check failed", zap.Error(err))
		return
	}

	recovered := 0
	for _, job := range processingJobs {
		// Bug 5 fix: Grace period — skip jobs that started recently
		// (worker may not have written first heartbeat yet)
		if job.StartedAt != nil && time.Since(*job.StartedAt) < recoveryGracePeriod {
			continue
		}

		// Check if job has been processing too long without heartbeat
		if job.StartedAt != nil && time.Since(*job.StartedAt) > lockTTL {
			hasHB, err := rs.lockManager.HasHeartbeat(ctx, job.ID)
			if err != nil {
				// Same policy as the startup sweep: skip, but say why. An
				// unreadable heartbeat is not a present one.
				logging.FromContext(ctx).Warn("recovery: could not read a job's heartbeat; leaving it alone",
					zap.String("job_id", job.ID.String()), zap.Error(err))
				continue
			}
			if hasHB {
				continue
			}

			// releaseIfDead re-checks the heartbeat atomically rather than trusting
			// the HasHeartbeat read two lines up — but note that check and this call
			// are adjacent statements for the SAME job with no other job's work able
			// to land between them (unlike RecoverOnStartup's separate snapshot-then-
			// revisit passes), so within a single process the two reads are
			// effectively simultaneous. Its value here is cross-process: a second
			// recovery-capable process racing against this exact pair of statements.
			// See the comment block above the recoverStuckJobs tests in
			// recovery_release_test.go for why that is not reproducible in a
			// deterministic single-process test.
			if !rs.releaseIfDead(ctx, job) {
				continue
			}
			logging.FromContext(ctx).Info("recovery: periodic re-enqueuing dead job",
				zap.String("job_id", job.ID.String()),
				zap.String("job_type", job.JobType),
				zap.String("app_id", job.AppID.String()),
				zap.String("started", job.StartedAt.Format(time.RFC3339)))
			if err := rs.reEnqueueJob(ctx, job); err != nil {
				logging.FromContext(ctx).Error("recovery: failed to re-enqueue stuck job",
					zap.String("job_id", job.ID.String()),
					zap.Error(err))
				continue
			}
			recovered++
		}
	}

	if recovered > 0 {
		logging.FromContext(ctx).Info("recovery: periodic re-enqueued stuck jobs",
			zap.Int("count", recovered))
	}
}

// releaseIfDead atomically checks job's heartbeat and releases its lock only if
// absent, then deletes the heartbeat key too — but only when the release actually
// happened. It returns whether the caller should proceed to treat the job as dead
// (re-enqueue it, mark it failed, etc.).
//
// Declined (heartbeat present) and failed (Redis error) both return false and
// leave the job's heartbeat and status untouched: a release this call cannot
// confirm is not a release, and a job this call found alive is not dead just
// because some other job's recovery decided it should be. Before this helper
// existed, the three call sites discarded ReleaseLockIfJobDead's bool and
// ran DeleteHeartbeat + the re-enqueue path unconditionally — which, on a
// decline, erased the live job's heartbeat and flipped its row back to pending
// out from under its still-running worker (F:task-3-review-1).
func (rs *RecoveryService) releaseIfDead(ctx context.Context, job *entity.SyncJob) bool {
	if job.WorkerID == "" {
		// A job that never reached MarkStarted recorded no worker id, so
		// nothing here can prove the lock is this job's. The release is
		// skipped (a stale key expires on its own lockTTL); the recovery
		// itself is not — the heartbeat check below still decides that.
		logging.FromContext(ctx).Warn("recovery: job has no worker id; its lock will not be released, only its status recovered",
			zap.String("job_id", job.ID.String()),
			zap.String("job_type", job.JobType),
			zap.String("app_id", job.AppID.String()))
	}
	noHeartbeat, err := rs.lockManager.ReleaseLockIfJobDead(ctx, job.AppID, job.JobType, job.ID, job.WorkerID)
	if err != nil {
		logging.FromContext(ctx).Error("recovery: lock release check failed; leaving job and heartbeat alone",
			zap.String("job_id", job.ID.String()),
			zap.String("job_type", job.JobType),
			zap.String("app_id", job.AppID.String()),
			zap.Error(err))
		return false
	}
	if !noHeartbeat {
		logging.FromContext(ctx).Info("recovery: job has a live heartbeat; leaving its lock and status alone",
			zap.String("job_id", job.ID.String()),
			zap.String("job_type", job.JobType),
			zap.String("app_id", job.AppID.String()))
		return false
	}
	_ = rs.lockManager.DeleteHeartbeat(ctx, job.ID)
	return true
}

// Bug 10 fix: reEnqueueJob uses conditional status update to avoid racing with workers
func (rs *RecoveryService) reEnqueueJob(ctx context.Context, job *entity.SyncJob) error {
	// Only reset to pending if currently processing (conditional update)
	if job.Status == entity.SyncJobStatusProcessing {
		if err := rs.syncJobRepo.MarkPendingIfProcessing(ctx, job.ID); err != nil {
			return err // Job already moved to another state — skip
		}
	}
	// If already pending, skip status update

	payload := &SyncJobPayload{
		JobID:            job.ID,
		AppID:            job.AppID,
		UserID:           job.UserID,
		PartnerAccountID: job.PartnerAccountID,
		JobType:          job.JobType,
		ParentJobID:      job.ParentJobID,
		Priority:         job.Priority,
		EntityType:       job.EntityType,
		// Carry the window. It is not derivable from anything else on the row, and
		// without it a recovered catch-up silently becomes a full-history re-fetch:
		// TransactionProcessor treats 0 as SyncHistoryStart (F138).
		LookbackDays: job.LookbackDays,
		EnqueuedAt:   time.Now().UTC(),
	}

	return Enqueue(ctx, rs.client, payload)
}

// queuedJobIDs returns the ids of every payload currently sitting in either
// Redis queue. Both are plain lists and their depth is bounded by the number
// of apps, so reading them whole is cheap.
func (rs *RecoveryService) queuedJobIDs(ctx context.Context) (map[uuid.UUID]bool, error) {
	queued := make(map[uuid.UUID]bool)
	for _, key := range []string{RegularQueueKey, FullSyncQueueKey} {
		items, err := rs.client.LRange(ctx, key, 0, -1).Result()
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			var payload SyncJobPayload
			if err := json.Unmarshal([]byte(item), &payload); err != nil {
				// An unparseable item is not evidence that a job is absent, so
				// treat the whole snapshot as untrustworthy rather than
				// re-enqueueing a job that may well be in there.
				return nil, fmt.Errorf("unparseable queue item in %s: %w", key, err)
			}
			queued[payload.JobID] = true
		}
	}
	return queued, nil
}

// recoverOrphanedPending re-enqueues `pending` rows that no longer have a Redis
// item behind them.
//
// Such a row blocks its app completely and indefinitely:
// FindActiveByAppIDAndType matches on status IN ('pending','processing') with
// no age bound, so EnqueueCatchupSync refuses every subsequent request for that
// app and job type — and since ADR-059 the nightly catch-up is one full_sync
// per app, so the app silently stops syncing altogether. Nothing cleared these
// except RecoverOnStartup, i.e. a process restart (F139).
//
// Membership is checked against Redis rather than age alone, because the
// full_sync queue is drained by a single worker and a legitimate backlog can
// leave a row pending for a long time. Re-enqueueing one of those would run the
// same job twice.
func (rs *RecoveryService) recoverOrphanedPending(ctx context.Context) {
	rs.withSweepLease(ctx, rs.recoverOrphanedPendingImpl)
}

func (rs *RecoveryService) recoverOrphanedPendingImpl(ctx context.Context) {
	pendingJobs, err := rs.syncJobRepo.FindByStatus(ctx, entity.SyncJobStatusPending)
	if err != nil {
		logging.FromContext(ctx).Error("recovery: failed to list pending jobs", zap.Error(err))
		return
	}

	// Candidates first: no point reading the queues when nothing is old enough.
	candidates := make([]*entity.SyncJob, 0, len(pendingJobs))
	for _, job := range pendingJobs {
		if time.Since(job.CreatedAt) >= pendingOrphanAfter {
			candidates = append(candidates, job)
		}
	}
	if len(candidates) == 0 {
		return
	}

	queued, err := rs.queuedJobIDs(ctx)
	if err != nil {
		logging.FromContext(ctx).Error("recovery: could not read queue contents; leaving pending jobs alone", zap.Error(err))
		return
	}

	recovered := 0
	for _, job := range candidates {
		if queued[job.ID] {
			continue // still waiting its turn, not orphaned
		}
		payload := &SyncJobPayload{
			JobID:            job.ID,
			AppID:            job.AppID,
			UserID:           job.UserID,
			PartnerAccountID: job.PartnerAccountID,
			JobType:          job.JobType,
			ParentJobID:      job.ParentJobID,
			Priority:         job.Priority,
			EntityType:       job.EntityType,
			// Without this a recovered catch-up silently becomes a
			// full-history re-fetch (F138).
			LookbackDays: job.LookbackDays,
			EnqueuedAt:   time.Now().UTC(),
		}
		if err := Enqueue(ctx, rs.client, payload); err != nil {
			logging.FromContext(ctx).Error("recovery: failed to re-enqueue orphaned pending job",
				zap.String("job_id", job.ID.String()), zap.Error(err))
			continue
		}
		recovered++
		logging.FromContext(ctx).Warn("recovery: re-enqueued orphaned pending job — it had no queue item and was blocking its app",
			zap.String("job_id", job.ID.String()),
			zap.String("app_id", job.AppID.String()),
			zap.String("job_type", job.JobType),
			zap.Duration("age", time.Since(job.CreatedAt)))
	}
	if recovered > 0 {
		logging.FromContext(ctx).Info("recovery: periodic pending reclamation", zap.Int("recovered", recovered))
	}
}
