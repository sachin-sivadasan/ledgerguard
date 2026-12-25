package processors

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
	"go.uber.org/zap"
)

// childPollInterval is how often a parent re-checks its children.
//
// A field rather than a constant so a test can drive the whole wave sequence.
// With it hard-coded at 5s, every full_sync test timed out inside Wave 1 — which
// is how TestFullSyncProcessor_PropagatesLookbackToChildren came to pass with the
// Wave 2 and Wave 3 propagation deleted (it only ever saw Wave 1's two children).
const childPollInterval = 5 * time.Second

// Re-derivation inputs for childWaitTimeout (task 11, multi-instance phase 2/3,
// ADR-080). Task 10 moved the Shopify Partner API rate limiter from one bucket
// per PROCESS to one bucket per partner ORG, shared by every process in the
// fleet. That changes what "a large app can legitimately take tens of minutes"
// means: it used to be true no matter how many other apps were syncing,
// because each process had its own budget. Now every app of the same org
// queues behind every OTHER app of that org that happens to be syncing at the
// same time, fleet-wide.
const (
	// fullSyncWorkersPerInstance mirrors config.QueueConfig.FullSyncWorkers'
	// default (config.go, compose:123-124) — the number of full_sync jobs ONE
	// instance's worker pool will run concurrently.
	fullSyncWorkersPerInstance = 1

	// plannedInstances is the fleet size this phase's own planning documents
	// use throughout as the number to survive (docs/superpowers/specs/
	// 2026-12-25-multi-instance-architecture-design.md: "a wave that took 40
	// minutes at N=1 can exceed 2h at N=3" — N=3 is not a guess made here).
	plannedInstances = 3

	// maxConcurrentWavesPerOrg bounds how many of the FLEET's simultaneously
	// running full_sync jobs can belong to one partner org, and therefore
	// contend for that org's single shared Redis bucket.
	//
	// This is deliberately NOT "apps-per-org" taken literally and multiplied
	// in, the way the task brief's sketch ("instances x workers x
	// apps-per-org / rate") reads at face value. An org can own far more
	// apps than that product — but no more than
	// fullSyncWorkersPerInstance*plannedInstances full_sync jobs can be
	// RUNNING at once, fleet-wide, regardless of how many apps any one org
	// owns, because that is the hard ceiling the worker pool itself imposes.
	// Multiplying apps-per-org in on top of instances*workers double-counts
	// the same ceiling and manufactures a number with no basis in anything
	// that can actually happen concurrently.
	maxConcurrentWavesPerOrg = plannedInstances * fullSyncWorkersPerInstance // = 3

	// singleAppWaveDurationAtN1 is how long one app's status_sync wave (one
	// Partner API call per subscription, serially, status_processor.go:98)
	// is ASSUMED to take for a large app against the PER-PROCESS limiter
	// that existed before task 10.
	//
	// ⚠ IT HAS NEVER BEEN MEASURED. Corrected 2026-12-26: an earlier version
	// of this comment called it "the real, observed baseline", and ADR-080
	// said it was measured against the pre-task-10 limiter. Neither is true.
	// Its only source is one illustrative sentence in the planning document
	// (docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md:187
	// — "a wave that took 40 minutes at N=1 can exceed 2h at N=3"), written
	// to explain the SHAPE of the problem, with no benchmark, log or profile
	// behind it. It then travelled spec → task report → ADR → this comment,
	// gaining the word "observed" on the way. Everything below multiplies it,
	// so the arithmetic is internally consistent and rests on an unverified
	// number.
	//
	// This is a worse risk than the staleness noted further down: a stale
	// baseline was once right, an unmeasured one may never have been. The
	// first instrumented nightly (metrics.Registry.FullSyncDuration, added in
	// task 8, now scrapable from the worker role) replaces it with a real
	// figure — until then treat 6h as an engineering guess sized to fail
	// safe, not as a derived bound.
	singleAppWaveDurationAtN1 = 40 * time.Minute

	// worstCaseContendedWaveDuration: with the fleet-wide bucket, the LAST of
	// maxConcurrentWavesPerOrg same-org waves to get served waits roughly
	// maxConcurrentWavesPerOrg times as long as it would alone, because all
	// of them now draw from the one shared budget singleAppWaveDurationAtN1
	// was measured against. 40m * 3 = 2h — which lands EXACTLY on the old
	// childWaitTimeout, with no margin at all. That is the precise shape of
	// "can exceed 2h at N=3" the brief names: the naive worst case already
	// equals the old deadline, so any real-world slop (poll-interval
	// granularity, RTT, a fleet-wide 429 penalty from RateLimitPenalizer
	// extending penalty_until, more than one instance briefly oversubscribed)
	// pushes an actually-fine wave over it and into abandonment.
	worstCaseContendedWaveDuration = singleAppWaveDurationAtN1 * maxConcurrentWavesPerOrg // = 2h

	// waitMarginFactor preserves the SAME proportional safety margin the old
	// value held over ITS baseline: 2h over a ~40m typical wave is a 3x
	// margin ("Two hours is deliberately generous", the comment this
	// replaces). Applying 3x to the new worst case rather than inventing a
	// fresh margin keeps the "how generous is this stuck-detector" ratio
	// unchanged by this task.
	waitMarginFactor = 3

	// childWaitTimeout bounds how long a parent waits for one wave of
	// children before waitForChildren gives up and treats them as abandoned
	// (ADR-060) — originally so waitForChildren had SOME wall-clock bound at
	// all (recoverStuckJobs only catches a MISSING heartbeat, and a parent
	// blocked-but-alive in this wait keeps beating forever; F140), and now
	// re-derived for the fleet-wide rate limiter: worstCaseContendedWaveDuration
	// (2h) * waitMarginFactor (3) = 6h.
	//
	// What makes this number wrong, i.e. the assumptions that, if violated,
	// require re-deriving it again:
	//   - fullSyncWorkersPerInstance or plannedInstances change (QUEUE
	//     FULL_SYNC_WORKERS raised, or the fleet scaled past N=3) — the
	//     concurrency ceiling this is built on moves and this constant does
	//     NOT move with it; it must be re-derived by hand.
	//   - singleAppWaveDurationAtN1 is stale — any app's subscription count
	//     growing past the one this baseline was measured on makes BOTH the
	//     old and the new number eventually wrong in the same way; this task
	//     inherits that pre-existing dependency, it does not remove it.
	//   - SHOPIFY_RATE_LIMIT_RPS changes from its current default (3,
	//     config.go:175, applied unconditionally in main.go overriding the 4
	//     req/s struct default in shopify_partner_client.go:48 — see the
	//     2026-12-25 correction below) — this constant does not read config
	//     and will not rescale itself if the operator changes the rate.
	//   - status_sync stops being the long pole of a wave — if event_sync or
	//     store_sync ever also make one Partner API call per subscription,
	//     this derivation undercounts.
	//   - a fleet-wide 429 penalty (RateLimitPenalizer.Penalize) fires during
	//     the wave — penalty_until withholds tokens fleet-wide on top of
	//     ordinary refill, adding delay this arithmetic does not model at
	//     all; waitMarginFactor is this task's only hedge against it, not a
	//     bound on it.
	//
	// Corrected 2026-12-25: this comment said 4 req/s. main.go applies
	// config.Shopify.RateLimitRPS (default 3.0, config.go:175) unconditionally via
	// external.WithRequestsPerSecond, overriding the 4 req/s struct default in
	// shopify_partner_client.go:48 — the effective, and documented, limit is 3.
	//
	// childWaitTimeout is INTENTIONALLY no longer equal to queue.lockTTL
	// (lock.go) — see ADR-080. They answer different questions (how long
	// this orchestrator waits on its own children, vs. how long a crashed
	// worker's lock survives before recovery reclaims it) that happened to
	// share a number before this task, not because either depends on the
	// other.
	childWaitTimeout = worstCaseContendedWaveDuration * waitMarginFactor // = 6h
)

// FullSyncProcessor orchestrates a full sync by creating and monitoring child jobs
type FullSyncProcessor struct {
	syncJobRepo repository.SyncJobRepository
	redisClient *redis.Client
	lockManager *queue.LockManager
	progress    *queue.ProgressTracker
	// childPoll overrides childPollInterval; tests only.
	childPoll time.Duration
	// childWait overrides childWaitTimeout; tests only.
	childWait time.Duration
	// duration, when set, observes the wall-clock duration of each Process
	// run — the "nightly wall-clock per app" instrument — labeled by app_id
	// and status ("success"/"failure"). nil (metrics.Registry not wired) is
	// the common case and must be tolerated.
	duration *prometheus.HistogramVec
}

func NewFullSyncProcessor(
	syncJobRepo repository.SyncJobRepository,
	redisClient *redis.Client,
	lockManager *queue.LockManager,
	progress *queue.ProgressTracker,
) *FullSyncProcessor {
	return &FullSyncProcessor{
		syncJobRepo: syncJobRepo,
		redisClient: redisClient,
		lockManager: lockManager,
		progress:    progress,
	}
}

// SetMetrics attaches the histogram Process() reports its duration to.
// Optional — a processor built without this call behaves exactly as before.
func (p *FullSyncProcessor) SetMetrics(duration *prometheus.HistogramVec) {
	p.duration = duration
}

func (p *FullSyncProcessor) Type() string { return entity.SyncJobTypeFullSync }

// SetPollInterval overrides the child poll cadence. Tests only — production uses
// childPollInterval.
func (p *FullSyncProcessor) SetPollInterval(d time.Duration) { p.childPoll = d }

// SetChildTimeout overrides how long a wave may take. Tests only.
func (p *FullSyncProcessor) SetChildTimeout(d time.Duration) { p.childWait = d }

func (p *FullSyncProcessor) childTimeout() time.Duration {
	if p.childWait > 0 {
		return p.childWait
	}
	return childWaitTimeout
}

func (p *FullSyncProcessor) pollInterval() time.Duration {
	if p.childPoll > 0 {
		return p.childPoll
	}
	return childPollInterval
}

func (p *FullSyncProcessor) Process(ctx context.Context, payload *queue.SyncJobPayload) (procErr error) {
	ctx, lg := jobLogger(ctx, "FullSyncProcessor", payload)

	// "Nightly wall-clock per app": the duration of one full_sync run, start
	// to the final return (success, failure, or partial-failure — anything
	// non-nil is "failure"). Observed via defer so every return path in this
	// function is covered without duplicating the call at each one.
	if p.duration != nil {
		start := time.Now()
		defer func() {
			status := "success"
			if procErr != nil {
				status = "failure"
			}
			p.duration.WithLabelValues(payload.AppID.String(), status).Observe(time.Since(start).Seconds())
		}()
	}

	parentJob, err := p.syncJobRepo.FindByID(ctx, payload.JobID)
	if err != nil {
		return fmt.Errorf("failed to find parent job: %w", err)
	}

	totalChildren := 6
	p.progress.Update(ctx, payload.JobID, queue.Progress{
		Total:   totalChildren,
		Message: "Starting full sync — Wave 1 (transactions, reviews)...",
	})

	// Wave 1: transaction_sync, review_sync (no dependency on subscriptions)
	wave1Types := []struct {
		jobType    string
		entityType string
	}{
		{entity.SyncJobTypeTransactionSync, "transaction"},
		{entity.SyncJobTypeReviewSync, "review"},
	}

	// Every child created by THIS run, enqueued or not — an enqueue failure
	// marks a child failed without adding it to a wait list.
	var createdChildIDs []string
	var wave1JobIDs []string
	for _, w := range wave1Types {
		childJob := entity.NewChildSyncJob(parentJob, w.jobType, w.entityType)
		if err := p.syncJobRepo.Create(ctx, childJob); err != nil {
			return fmt.Errorf("failed to create child job %s: %w", w.jobType, err)
		}

		childPayload := &queue.SyncJobPayload{
			JobID:            childJob.ID,
			AppID:            childJob.AppID,
			UserID:           childJob.UserID,
			PartnerAccountID: childJob.PartnerAccountID,
			JobType:          childJob.JobType,
			ParentJobID:      childJob.ParentJobID,
			Priority:         childJob.Priority,
			EntityType:       childJob.EntityType,
			EnqueuedAt:       time.Now().UTC(),
			RequestID:        payload.RequestID, // inherit parent sync's request id
			// Inherit the window. TRANSACTION_SYNC is the only processor that reads
			// it today — without this a catch-up full_sync re-fetches the app's
			// entire Partner API history, because transaction_processor treats 0 as
			// "from the beginning" (F134).
			//
			// The other children are given it for consistency, not because they use
			// it, and snapshot_sync must keep IGNORING it — see the note at
			// snapshot_processor.go, where honouring it would silently overwrite
			// correct historical snapshots.
			LookbackDays: payload.LookbackDays,
		}

		createdChildIDs = append(createdChildIDs, childJob.ID.String())
		if err := queue.Enqueue(ctx, p.redisClient, childPayload); err != nil {
			_ = p.syncJobRepo.MarkFailed(ctx, childJob.ID, err.Error())
			continue
		}
		wave1JobIDs = append(wave1JobIDs, childJob.ID.String())
	}

	// Bug 8 fix: Guard against empty wave1JobIDs (all enqueues failed)
	if len(wave1JobIDs) == 0 {
		return fmt.Errorf("failed to enqueue any wave 1 jobs")
	}

	// Wait for transaction_sync to complete (needed before Wave 2)
	if err := p.waitForChildren(ctx, payload, []string{wave1JobIDs[0]}, "Waiting for transaction sync..."); err != nil {
		return err
	}

	p.progress.Update(ctx, payload.JobID, queue.Progress{
		Total:     totalChildren,
		Completed: 1,
		Message:   "Transaction sync done — starting Wave 2 (events, status, stores)...",
	})

	// Wave 2: depends on subscriptions from ledger rebuild (transaction_sync).
	// NOTE: snapshot_sync is intentionally NOT here — it must run in Wave 3, after
	// status_sync reconciles subscription risk, so the daily metrics snapshot
	// (Dashboard) matches the reconciled Subscriptions/Risk pages instead of the
	// pre-reconciliation charge-only risk (RISK-1).
	wave2Types := []struct {
		jobType    string
		entityType string
	}{
		{entity.SyncJobTypeEventSync, "event"},
		{entity.SyncJobTypeStatusSync, "subscription"},
		{entity.SyncJobTypeStoreSync, "store"},
	}

	var wave2JobIDs []string
	for _, w := range wave2Types {
		childJob := entity.NewChildSyncJob(parentJob, w.jobType, w.entityType)
		if err := p.syncJobRepo.Create(ctx, childJob); err != nil {
			return fmt.Errorf("failed to create child job %s: %w", w.jobType, err)
		}

		childPayload := &queue.SyncJobPayload{
			JobID:            childJob.ID,
			AppID:            childJob.AppID,
			UserID:           childJob.UserID,
			PartnerAccountID: childJob.PartnerAccountID,
			JobType:          childJob.JobType,
			ParentJobID:      childJob.ParentJobID,
			Priority:         childJob.Priority,
			EntityType:       childJob.EntityType,
			EnqueuedAt:       time.Now().UTC(),
			RequestID:        payload.RequestID, // inherit parent sync's request id
			// Inherit the window. TRANSACTION_SYNC is the only processor that reads
			// it today — without this a catch-up full_sync re-fetches the app's
			// entire Partner API history, because transaction_processor treats 0 as
			// "from the beginning" (F134).
			//
			// The other children are given it for consistency, not because they use
			// it, and snapshot_sync must keep IGNORING it — see the note at
			// snapshot_processor.go, where honouring it would silently overwrite
			// correct historical snapshots.
			LookbackDays: payload.LookbackDays,
		}

		createdChildIDs = append(createdChildIDs, childJob.ID.String())
		if err := queue.Enqueue(ctx, p.redisClient, childPayload); err != nil {
			_ = p.syncJobRepo.MarkFailed(ctx, childJob.ID, err.Error())
			continue
		}
		wave2JobIDs = append(wave2JobIDs, childJob.ID.String())
	}

	// Wait for remaining Wave 1 + all Wave 2 jobs (status reconciliation must finish
	// before the snapshot).
	allRemaining := append(wave1JobIDs[1:], wave2JobIDs...)
	if err := p.waitForChildren(ctx, payload, allRemaining, "Waiting for events, status, stores..."); err != nil {
		return err
	}

	// Wave 3: snapshot — runs AFTER status_sync so the daily metrics snapshot
	// reflects the reconciled subscription risk (RISK-1 convergence).
	p.progress.Update(ctx, payload.JobID, queue.Progress{
		Total:     totalChildren,
		Completed: 5,
		Message:   "Status reconciled — Wave 3 (daily snapshot)...",
	})

	snapshotJob := entity.NewChildSyncJob(parentJob, entity.SyncJobTypeSnapshotSync, "snapshot")
	if err := p.syncJobRepo.Create(ctx, snapshotJob); err != nil {
		return fmt.Errorf("failed to create snapshot child job: %w", err)
	}
	snapshotPayload := &queue.SyncJobPayload{
		JobID:            snapshotJob.ID,
		AppID:            snapshotJob.AppID,
		UserID:           snapshotJob.UserID,
		PartnerAccountID: snapshotJob.PartnerAccountID,
		JobType:          snapshotJob.JobType,
		ParentJobID:      snapshotJob.ParentJobID,
		Priority:         snapshotJob.Priority,
		EntityType:       snapshotJob.EntityType,
		LookbackDays:     payload.LookbackDays,
		EnqueuedAt:       time.Now().UTC(),
		RequestID:        payload.RequestID, // inherit parent sync's request id
	}
	createdChildIDs = append(createdChildIDs, snapshotJob.ID.String())
	if err := queue.Enqueue(ctx, p.redisClient, snapshotPayload); err != nil {
		_ = p.syncJobRepo.MarkFailed(ctx, snapshotJob.ID, err.Error())
	} else if err := p.waitForChildren(ctx, payload, []string{snapshotJob.ID.String()}, "Waiting for daily snapshot..."); err != nil {
		return err
	}

	// Final status, judged ONLY on the children this run created.
	//
	// FindByParentJobID returns every child ever recorded against this parent,
	// and RecoverOnStartup marks a recovered parent's previous children failed
	// ("parent recovered — will be recreated") before the re-run recreates
	// them. Scanning all of them therefore reported every recovered sync as
	// partial, however cleanly the re-run went (F141).
	children, err := p.syncJobRepo.FindByParentJobID(ctx, payload.JobID)
	if err != nil {
		return fmt.Errorf("failed to find children: %w", err)
	}
	thisRun := make(map[string]bool, len(createdChildIDs))
	for _, id := range createdChildIDs {
		thisRun[id] = true
	}

	// Anything that did not reach `completed` counts. The old scan matched
	// `failed` alone, so a CANCELLED child — a wave that did not run — still
	// reported the whole sync as clean.
	var unfinished []string
	for _, child := range children {
		if !thisRun[child.ID.String()] {
			continue
		}
		if child.Status != entity.SyncJobStatusCompleted {
			unfinished = append(unfinished, fmt.Sprintf("%s=%s", child.JobType, child.Status))
		}
	}

	if len(unfinished) > 0 {
		// Not totalChildren: the partial and clean paths wrote an identical
		// 6/6, so a sync that lost a whole wave persisted the same counts as
		// one that lost nothing (F98).
		p.progress.ForceUpdate(ctx, payload.JobID, queue.Progress{
			Total:     totalChildren,
			Completed: totalChildren - len(unfinished),
			Message:   fmt.Sprintf("Full sync completed with %d of %d children unfinished", len(unfinished), totalChildren),
		})
		lg.Warn("full sync completed with unfinished children",
			zap.Strings("children", unfinished))
		// The worker records partial_failure from this sentinel. Setting the
		// status here and returning nil, as this did, meant the worker's
		// MarkCompleted overwrote it immediately (F141).
		return fmt.Errorf("%d of %d children did not complete (%s): %w",
			len(unfinished), len(createdChildIDs), strings.Join(unfinished, ", "), queue.ErrPartialFailure)
	}

	p.progress.ForceUpdate(ctx, payload.JobID, queue.Progress{
		Total:     totalChildren,
		Completed: totalChildren,
		Message:   "Full sync complete",
	})

	lg.Info("full sync completed")
	return nil
}

// waitForChildren polls until all specified children are in a terminal state
func (p *FullSyncProcessor) waitForChildren(ctx context.Context, payload *queue.SyncJobPayload, childIDs []string, progressMsg string) error {
	lg := logging.FromContext(ctx)
	deadline := time.Now().Add(p.childTimeout())
	var lastErr error

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(p.pollInterval()):
		}

		// Give up rather than hold the worker forever. Names the outstanding
		// children, because at 03:00 there is nobody watching the progress stream
		// and this error is the only artefact.
		if time.Now().After(deadline) {
			outstanding := p.outstandingChildren(ctx, payload, childIDs)
			lg.Error("full sync timed out waiting for children",
				zap.String("app_id", payload.AppID.String()),
				zap.Duration("waited", p.childTimeout()),
				zap.Strings("outstanding", outstanding),
				zap.NamedError("last_lookup_error", lastErr))
			return fmt.Errorf("timed out after %s waiting for children %v", p.childTimeout(), outstanding)
		}

		// CheckCancelled, not IsCancelled: a Redis failure must not read as
		// "not cancelled" in silence — see LockManager.CheckCancelled for the
		// reason, which is shared by every cooperative cancellation check in
		// this package.
		if p.lockManager.CheckCancelled(ctx, payload.JobID) {
			return fmt.Errorf("job cancelled")
		}

		allDone := true
		children, err := p.syncJobRepo.FindByParentJobID(ctx, payload.JobID)
		if err != nil {
			// Was a bare `continue`: a sustained database fault polled forever and
			// emitted nothing at all.
			lastErr = err
			lg.Warn("failed to read child jobs while waiting; will retry",
				zap.String("job_id", payload.JobID.String()), zap.Error(err))
			continue
		}

		// Check only the children we're waiting for
		childSet := make(map[string]bool)
		for _, id := range childIDs {
			childSet[id] = true
		}

		for _, child := range children {
			if childSet[child.ID.String()] && !child.IsTerminal() {
				allDone = false
				break
			}
		}

		if allDone {
			return nil
		}

		p.progress.Update(ctx, payload.JobID, queue.Progress{Message: progressMsg})
	}
}

// outstandingChildren lists the children still not terminal, for the timeout
// message. Best-effort: if the lookup fails here there is nothing useful to say,
// so it reports what it knows rather than failing the failure path.
func (p *FullSyncProcessor) outstandingChildren(ctx context.Context, payload *queue.SyncJobPayload, childIDs []string) []string {
	children, err := p.syncJobRepo.FindByParentJobID(ctx, payload.JobID)
	if err != nil {
		return []string{"unknown: " + err.Error()}
	}
	wanted := make(map[string]bool, len(childIDs))
	for _, id := range childIDs {
		wanted[id] = true
	}
	var out []string
	for _, child := range children {
		if wanted[child.ID.String()] && !child.IsTerminal() {
			out = append(out, child.JobType+"("+string(child.Status)+")")
		}
	}
	return out
}
