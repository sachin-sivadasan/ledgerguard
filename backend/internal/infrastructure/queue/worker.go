package queue

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
)

const dequeueTimeout = 5 * time.Second

// instanceID identifies the process a worker belongs to, so two containers
// running the same pool name (as two Compose replicas would) still produce
// distinct worker ids. Hostname is the identity in Compose — each replica
// gets a distinct container hostname — with a generated UUID fallback when
// os.Hostname() errors.
//
// A package-level var (not a plain function) so tests can stub it to
// simulate two different instances without starting two processes; see
// LockManager.SetIntervalsForTest for this package's established style for
// this kind of seam.
var instanceID = func() string {
	host, err := os.Hostname()
	if err != nil {
		// A silent fallback here is the same class of defect this plan
		// exists to remove: an operator grepping logs for a hostname that
		// never appears, with no record of why.
		zap.L().Warn("failed to resolve hostname for worker instance id; falling back to a generated id",
			zap.Error(err))
		return uuid.NewString()
	}
	return host
}

// WorkerPool manages a pool of workers that process sync jobs from a queue
type WorkerPool struct {
	name        string
	queueKey    string
	numWorkers  int
	client      *redis.Client
	syncJobRepo repository.SyncJobRepository
	lockManager *LockManager
	progress    *ProgressTracker
	registry    *ProcessorRegistry
	cancel      context.CancelFunc
	wg          sync.WaitGroup

	// lockLostHook fires when the heartbeat loop discovers that ExtendLockIfOwner
	// no longer sees us as the owner — i.e. the lock was stolen out from under a
	// still-running job. Test-only seam; see SetLockLostHookForTest. Production
	// leaves this nil, and nilCheck before calling it is required.
	lockLostHook func(jobID uuid.UUID)
}

// SetLockLostHookForTest registers a callback fired when the heartbeat loop's
// periodic ExtendLockIfOwner call discovers the lock is no longer ours (i.e.
// someone else now holds it). Tests only; follows LockManager.SetIntervalsForTest's
// style for this kind of seam. This task deliberately does not act on the loss
// beyond reporting it — no cancellation, no fencing (out of scope per spec §5).
func (wp *WorkerPool) SetLockLostHookForTest(hook func(jobID uuid.UUID)) {
	wp.lockLostHook = hook
}

// NewWorkerPool creates a new worker pool
func NewWorkerPool(
	name string,
	queueKey string,
	numWorkers int,
	client *redis.Client,
	syncJobRepo repository.SyncJobRepository,
	lockManager *LockManager,
	progress *ProgressTracker,
	registry *ProcessorRegistry,
) *WorkerPool {
	return &WorkerPool{
		name:        name,
		queueKey:    queueKey,
		numWorkers:  numWorkers,
		client:      client,
		syncJobRepo: syncJobRepo,
		lockManager: lockManager,
		progress:    progress,
		registry:    registry,
	}
}

// workerIDsFor builds the n worker ids for a pool named name, exactly as
// Start uses them: <instance>-<pool>-worker-<ordinal>. Instance comes first
// so two containers running a pool of the same name (as two Compose
// replicas would) still produce distinct ids, while the pool name and
// ordinal stay intact for existing log fields and operator greps.
func workerIDsFor(name string, n int) []string {
	instance := instanceID()
	ids := make([]string, n)
	for i := 0; i < n; i++ {
		ids[i] = fmt.Sprintf("%s-%s-worker-%d", instance, name, i)
	}
	return ids
}

// Start launches all workers in the pool
func (wp *WorkerPool) Start(ctx context.Context) {
	ctx, wp.cancel = context.WithCancel(ctx)

	workerIDs := workerIDsFor(wp.name, wp.numWorkers)
	for i := 0; i < wp.numWorkers; i++ {
		wp.wg.Add(1)
		go wp.workerLoop(ctx, workerIDs[i])
	}

	logging.FromContext(ctx).Info("worker pool started",
		zap.String("name", wp.name),
		zap.Int("num_workers", wp.numWorkers),
		zap.String("queue_key", wp.queueKey))
}

// Stop gracefully shuts down all workers
func (wp *WorkerPool) Stop() {
	if wp.cancel != nil {
		wp.cancel()
	}
	wp.wg.Wait()
	zap.L().Info("worker pool stopped", zap.String("name", wp.name))
}

func (wp *WorkerPool) workerLoop(ctx context.Context, workerID string) {
	defer wp.wg.Done()

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		// Per-iteration recovery. NOT a recover at the top of this function: that
		// would return, retiring this worker for the process's lifetime and shrinking
		// the pool silently. This covers the dequeue scaffolding; processJob has its
		// own recovery for the job itself. `done` distinguishes "ctx cancelled, stop"
		// from "keep polling" without letting a panic escape the goroutine.
		done := func() (stop bool) {
			// A recovered panic falls through to the named return (stop=false) and the
			// loop re-polls. Sleep first: if the panic is in the dequeue scaffolding
			// rather than one payload, an un-delayed retry spins at full CPU emitting a
			// stack trace per iteration. The error path below already backs off.
			defer func() {
				if r := recover(); r != nil {
					logging.FromContext(ctx).Error("panic recovered in goroutine",
						zap.String("goroutine", "queue-worker-loop"),
						zap.String("panic", fmt.Sprint(r)),
						zap.String("stack", string(debug.Stack())))
					time.Sleep(time.Second)
				}
			}()

			payload, err := Dequeue(ctx, wp.client, wp.queueKey, dequeueTimeout)
			if err != nil {
				if ctx.Err() != nil {
					return true // Context cancelled
				}
				logging.FromContext(ctx).Warn("dequeue error",
					zap.String("worker_id", workerID),
					zap.Error(err))
				time.Sleep(time.Second)
				return false
			}

			if payload == nil {
				return false // Timeout, no item
			}

			wp.processJob(ctx, workerID, payload)
			return false
		}()
		if done {
			return
		}
	}
}

func (wp *WorkerPool) processJob(ctx context.Context, workerID string, payload *SyncJobPayload) {
	jobID := payload.JobID

	// Per-job recovery: a panic in one job must not take down the worker (which would
	// shrink the pool for the process's lifetime) or the process.
	//
	// This used to be a bare `defer logging.Recover(ctx, "queue-process-job")`, which
	// logged the panic and returned — leaving everything after the Process call
	// unrun, because cancelHeartbeat() and the Mark*/cleanup branch are plain
	// statements, not defers. heartbeatCtx derives from the POOL context, so the
	// orphaned goroutine kept beating every 10m and extending the lock every hour.
	// Both recovery sweeps `continue` on a live heartbeat and StealLock is only
	// reached when the holder has none, so the job was never reclaimed: permanently
	// `processing`, lock held forever, 409 on every retry, and a panicking child
	// blocking its parent's waitForChildren — with FullSyncWorkers=1, that wedges
	// full syncs for every tenant until the process restarts (F96).
	//
	// Before the recover existed a panic crashed the process, which was loud and
	// self-healing. Surviving the panic is still right; surviving it without
	// releasing anything is not.
	//
	// NOTE: this ctx is the worker-pool context — the pool never rebinds a job-scoped
	// logger (only the processors do, see processors/logging.go), so these lines carry
	// no job_id/app_id. Correcting that is a follow-up, not a claim made here.
	//
	// cancelHeartbeat is captured by reference: it does not exist yet, and on the
	// paths that return before the heartbeat starts it stays nil.
	var cancelHeartbeat context.CancelFunc
	defer func() {
		r := recover()
		if r == nil {
			return // normal path; the code below has already done its own cleanup
		}
		logging.FromContext(ctx).Error("panic recovered while processing a job — failing the job and releasing its lock",
			zap.String("goroutine", "queue-process-job"),
			zap.String("worker_id", workerID),
			zap.String("job_id", jobID.String()),
			zap.String("job_type", payload.JobType),
			zap.String("panic", fmt.Sprint(r)),
			zap.String("stack", string(debug.Stack())))

		// Stop the heartbeat FIRST. While it beats, nothing can reclaim the job.
		if cancelHeartbeat != nil {
			cancelHeartbeat()
		}

		// A fresh context: ctx may be cancelled, and the final state must be
		// persisted regardless — that is the whole point.
		panicCtx, panicCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer panicCancel()
		if err := wp.syncJobRepo.MarkFailed(panicCtx, jobID, fmt.Sprintf("panic: %v", r)); err != nil {
			logging.FromContext(ctx).Error("failed to mark a panicked job failed — it will stay processing",
				zap.String("job_id", jobID.String()), zap.Error(err))
		}
		wp.cleanup(panicCtx, jobID, payload, workerID)
	}()

	// Bug 2 fix: Acquire lock BEFORE MarkStarted to avoid bouncing processing→pending
	locked, err := wp.lockManager.AcquireLock(ctx, payload.AppID, payload.JobType, workerID)
	if err != nil {
		logging.FromContext(ctx).Warn("failed to acquire lock, re-enqueuing with backoff",
			zap.String("worker_id", workerID),
			zap.String("job_id", jobID.String()),
			zap.Error(err))
		// Job is still pending — re-enqueue with backoff
		wp.reEnqueueWithBackoff(ctx, workerID, jobID, payload)
		return
	}
	if !locked {
		// Check if the lock holder is dead (no heartbeat) — if so, we can steal
		existingHolder, _ := wp.lockManager.GetLockHolder(ctx, payload.AppID, payload.JobType)
		if existingHolder != "" {
			existingJob, _ := wp.syncJobRepo.FindActiveByAppIDAndType(ctx, payload.AppID, payload.JobType)
			if existingJob != nil && existingJob.ID != jobID {
				// A HasHeartbeat error must NOT be treated as "no heartbeat" — that
				// would steal from a live holder, since StealLock only compares the
				// holder token and the token still matches. This mirrors releaseIfDead
				// in recovery.go: "a release this call cannot confirm is not a
				// release." Here the parallel rule is "a steal this call cannot
				// confirm is dead must not proceed" — on error, assume alive and do
				// not steal. Keep the two policies in sync if either changes.
				hasHB, err := wp.lockManager.HasHeartbeat(ctx, existingJob.ID)
				if err != nil {
					logging.FromContext(ctx).Error("could not determine existing holder's heartbeat; assuming alive and not stealing",
						zap.String("worker_id", workerID),
						zap.String("job_id", jobID.String()),
						zap.String("existing_job_id", existingJob.ID.String()),
						zap.Error(err))
				} else if !hasHB {
					// Bug 4 fix: Atomic steal instead of separate release+acquire
					locked, _ = wp.lockManager.StealLock(ctx, payload.AppID, payload.JobType, existingHolder, workerID)
				}
			}
		}
		if !locked {
			logging.FromContext(ctx).Warn("could not acquire lock, re-enqueuing with 5s backoff",
				zap.String("worker_id", workerID),
				zap.String("job_id", jobID.String()))
			wp.reEnqueueWithBackoff(ctx, workerID, jobID, payload)
			return
		}
	}

	// Write initial heartbeat immediately after lock acquisition.
	// This prevents the steal-lock race: another worker checking HasHeartbeat
	// between our lock acquisition and the heartbeat goroutine starting.
	if err := wp.lockManager.Heartbeat(ctx, jobID); err != nil {
		logging.FromContext(ctx).Error("initial heartbeat write failed",
			zap.String("worker_id", workerID),
			zap.String("job_id", jobID.String()),
			zap.String("app_id", payload.AppID.String()),
			zap.Error(err))
	}

	// Now mark job as started (after lock acquired)
	if err := wp.syncJobRepo.MarkStarted(ctx, jobID, workerID); err != nil {
		logging.FromContext(ctx).Error("failed to mark job started",
			zap.String("worker_id", workerID),
			zap.String("job_id", jobID.String()),
			zap.Error(err))
		// Release the lock we just acquired
		wp.releaseOwnedLock(ctx, payload.AppID, payload.JobType, workerID, jobID)
		_ = wp.lockManager.DeleteHeartbeat(ctx, jobID)
		return
	}

	// Start heartbeat goroutine (continues renewing the heartbeat we just wrote)
	heartbeatCtx, hbCancel := context.WithCancel(ctx)
	cancelHeartbeat = hbCancel
	go wp.heartbeatLoop(heartbeatCtx, jobID, payload.AppID, payload.JobType, workerID)

	// Look up processor
	processor, err := wp.registry.Get(payload.JobType)
	if err != nil {
		cancelHeartbeat()
		logging.FromContext(ctx).Error("no processor for job type",
			zap.String("worker_id", workerID),
			zap.String("job_type", payload.JobType),
			zap.Error(err))
		failCtx, failCancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = wp.syncJobRepo.MarkFailed(failCtx, jobID, err.Error())
		wp.cleanup(failCtx, jobID, payload, workerID)
		failCancel()
		return
	}

	// Execute processor
	err = processor.Process(ctx, payload)

	// Stop heartbeat
	cancelHeartbeat()

	// Use a background context for final state transitions and cleanup.
	// The parent ctx may be cancelled (server shutdown), but we MUST still
	// persist the final job state and release locks to avoid stuck jobs.
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cleanupCancel()

	// Bug 3 fix: Centralized state transitions — worker handles MarkCompleted/MarkFailed
	if err != nil {
		if ctx.Err() != nil {
			// Server shutdown interrupted this job. Leave in 'processing' state
			// so recovery re-enqueues it on next startup (no heartbeat = stale).
			logging.FromContext(ctx).Warn("job interrupted by shutdown, will recover on restart",
				zap.String("job_id", jobID.String()),
				zap.String("job_type", payload.JobType))
			wp.cleanup(cleanupCtx, jobID, payload, workerID)
			return
		}
		// A parent reporting partial failure is not a failed job: its own work
		// succeeded and some child's did not. The processor signals it with a
		// sentinel rather than writing the status itself, because the branch
		// below used to overwrite anything it wrote (F141).
		if errors.Is(err, ErrPartialFailure) {
			logging.FromContext(ctx).Warn("job completed with child failures",
				zap.String("worker_id", workerID),
				zap.String("job_id", jobID.String()),
				zap.Error(err))
			if uerr := wp.syncJobRepo.UpdateStatus(cleanupCtx, jobID, entity.SyncJobStatusPartialFailure); uerr != nil {
				logging.FromContext(ctx).Error("failed to record partial_failure",
					zap.String("job_id", jobID.String()), zap.Error(uerr))
			}
			wp.cleanup(cleanupCtx, jobID, payload, workerID)
			return
		}
		// Bug 13 fix: Check if job was cancelled — don't overwrite with "failed"
		//
		// This is the one cancellation check that must NOT use
		// CheckCancelled's "continue as not cancelled" policy: "not
		// cancelled" here selects MarkFailed, which is terminal and never
		// corrected, so a Redis fault would stamp the processor's error
		// permanently onto a job the user cancelled. CancelJob writes the
		// job row's status as well as the Redis flag
		// (queue_sync_service.go), so an unreadable flag falls back to the
		// row rather than guessing.
		cancelled, cerr := wp.lockManager.IsCancelled(cleanupCtx, jobID)
		if cerr != nil {
			logging.FromContext(ctx).Error("could not read the cancellation flag after a job failure; falling back to the job row rather than marking it failed on a guess",
				zap.String("worker_id", workerID),
				zap.String("job_id", jobID.String()),
				zap.Error(cerr))
			job, ferr := wp.syncJobRepo.FindByID(cleanupCtx, jobID)
			switch {
			case ferr != nil:
				logging.FromContext(ctx).Error("could not read the job row either; recording the processor's error, which may misattribute a cancelled job",
					zap.String("job_id", jobID.String()), zap.Error(ferr))
			case job != nil && job.Status == entity.SyncJobStatusCancelled:
				cancelled = true
			}
		}
		if cancelled {
			// Skipping MarkFailed is right — a cancelled job did not fail. But
			// writing NOTHING left the row `processing`, and cleanup then
			// removed the heartbeat, producing exactly the state both recovery
			// sweeps reclaim: the cancelled work re-ran within 2h or at the
			// next boot (F95).
			logging.FromContext(ctx).Warn("job was cancelled; marking it cancelled rather than failed",
				zap.String("worker_id", workerID),
				zap.String("job_id", jobID.String()))
			if uerr := wp.syncJobRepo.UpdateStatus(cleanupCtx, jobID, entity.SyncJobStatusCancelled); uerr != nil {
				logging.FromContext(ctx).Error("failed to mark a cancelled job terminal; recovery will re-run it",
					zap.String("job_id", jobID.String()), zap.Error(uerr))
			}
		} else {
			logging.FromContext(ctx).Error("job failed",
				zap.String("worker_id", workerID),
				zap.String("job_id", jobID.String()),
				zap.Error(err))
			_ = wp.syncJobRepo.MarkFailed(cleanupCtx, jobID, err.Error())
		}
	} else {
		_ = wp.syncJobRepo.MarkCompleted(cleanupCtx, jobID)
	}

	// Cleanup
	wp.cleanup(cleanupCtx, jobID, payload, workerID)
}

// reEnqueueWithBackoff re-enqueues a job after a backoff delay
func (wp *WorkerPool) reEnqueueWithBackoff(ctx context.Context, workerID string, jobID uuid.UUID, payload *SyncJobPayload) {
	select {
	case <-time.After(5 * time.Second):
	case <-ctx.Done():
		// Bug 7 fix: On ctx cancel during backoff, best-effort enqueue before returning
		if err := Enqueue(context.Background(), wp.client, payload); err != nil {
			logging.FromContext(ctx).Error("failed to re-enqueue job on shutdown",
				zap.String("worker_id", workerID),
				zap.String("job_id", jobID.String()),
				zap.Error(err))
		}
		return
	}
	// Bug 7 fix: Log enqueue errors
	if err := Enqueue(ctx, wp.client, payload); err != nil {
		logging.FromContext(ctx).Error("failed to re-enqueue job",
			zap.String("worker_id", workerID),
			zap.String("job_id", jobID.String()),
			zap.Error(err))
	}
}

func (wp *WorkerPool) heartbeatLoop(ctx context.Context, jobID, appID uuid.UUID, syncType, workerID string) {
	hbTicker := time.NewTicker(wp.lockManager.HeartbeatInterval())
	lockTicker := time.NewTicker(wp.lockManager.LockExtensionInterval())
	defer hbTicker.Stop()
	defer lockTicker.Stop()

	// This goroutine runs off a ticker, detached from any HTTP request, so there is
	// no request_id on ctx to inherit — generate one correlation id for the whole
	// life of this job's heartbeat loop and attach it to every entry the loop emits,
	// the same way jobLogger (processors/logging.go) scopes a logger onto ctx.
	loopID := uuid.NewString()
	ctx = logging.ContextWithLogger(ctx, logging.FromContext(ctx).With(
		zap.String("request_id", loopID),
		zap.String("job_id", jobID.String()),
		zap.String("app_id", appID.String()),
		zap.String("worker_id", workerID),
	))

	// Per-iteration recovery, NOT a recover at the top of this function. A top-level
	// recover returns, which kills the heartbeat for the rest of the job — and a dead
	// heartbeat is not merely a stall: periodic recovery gates on HasHeartbeat
	// (recovery.go) and re-enqueues a job whose heartbeat has lapsed, so a panic here
	// would silently start a SECOND worker on a still-running sync.
	beat := func() {
		defer logging.Recover(ctx, "queue-heartbeat-tick")
		if err := wp.lockManager.Heartbeat(ctx, jobID); err != nil {
			logging.FromContext(ctx).Error("heartbeat write failed", zap.Error(err))
		}
	}
	extend := func() {
		defer logging.Recover(ctx, "queue-lock-extend")
		// Bug 12 fix: Ownership-aware lock extension
		extended, err := wp.lockManager.ExtendLockIfOwner(ctx, appID, syncType, workerID)
		switch {
		case err != nil:
			logging.FromContext(ctx).Error("lock extension failed", zap.Error(err))
		case !extended:
			// Not an error from Redis — the script ran fine and told us plainly that
			// someone else now owns this lock. That is the finding: our heartbeat is
			// still beating on a job whose lock was stolen out from under it. Report
			// it loudly; do NOT cancel the job here — fencing is out of scope (spec §5).
			logging.FromContext(ctx).Error("lock lost: no longer the owner")
			if wp.lockLostHook != nil {
				wp.lockLostHook(jobID)
			}
		}
	}

	// Initial heartbeat
	beat()

	for {
		select {
		case <-ctx.Done():
			return
		case <-hbTicker.C:
			beat()
		case <-lockTicker.C:
			extend()
		}
	}
}

// releaseOwnedLock releases the (appID, syncType) lock and reports BOTH of
// ReleaseLockIfOwner's failure modes, in the same shape heartbeatLoop's
// extend() reports them — these used to be discarded as `_, _ =`, which
// made the loudest signal in this file silent at the one point where it
// has a consequence that outlives the job:
//
//   - err != nil: the lock was NOT released. Nothing can sync this app
//     until the key's own TTL (lockTTL, 2h) lapses, and the operator sees
//     only "sync does nothing".
//   - released == false: the script ran fine and told us plainly that
//     someone else now owns this lock — the identical condition extend()
//     already reports at Error. Our work just finished against a claim that
//     had moved, so another worker may have been running the same job.
func (wp *WorkerPool) releaseOwnedLock(ctx context.Context, appID uuid.UUID, syncType, workerID string, jobID uuid.UUID) {
	released, err := wp.lockManager.ReleaseLockIfOwner(ctx, appID, syncType, workerID)
	switch {
	case err != nil:
		logging.FromContext(ctx).Error("lock release failed; no sync can run for this app until the lock's TTL expires",
			zap.String("worker_id", workerID),
			zap.String("job_id", jobID.String()),
			zap.String("app_id", appID.String()),
			zap.String("job_type", syncType),
			zap.Error(err))
	case !released:
		logging.FromContext(ctx).Error("lock lost: no longer the owner at release time",
			zap.String("worker_id", workerID),
			zap.String("job_id", jobID.String()),
			zap.String("app_id", appID.String()),
			zap.String("job_type", syncType))
	}
}

func (wp *WorkerPool) cleanup(ctx context.Context, jobID uuid.UUID, payload *SyncJobPayload, workerID string) {
	// Bug 1 fix: Ownership-aware lock release
	wp.releaseOwnedLock(ctx, payload.AppID, payload.JobType, workerID, jobID)
	_ = wp.lockManager.DeleteHeartbeat(ctx, jobID)
	_ = wp.lockManager.CleanupCancellation(ctx, jobID)

	// The progress key is deliberately NOT deleted here.
	//
	// Deleting it destroyed the job's final message at the moment the job
	// became worth asking about — "nothing to do", or the "N shops failed"
	// count behind a partial_failure. The key already carries a 2h TTL
	// (ForceUpdate sets it), so it expires on its own; the only cost is that
	// Redis holds a three-field hash per job for two hours after it ends.
	//
	// Progress.Message has no DB column, so this TTL is the whole lifetime of
	// that message. Persisting it properly needs a migration (F97).
	wp.progress.Forget(ctx, jobID)
}
