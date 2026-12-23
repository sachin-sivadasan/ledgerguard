package service

import (
	"context"
	"errors"
	"fmt"
	"go.uber.org/zap"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
)

// DuplicateJobError is returned when an active job already exists for the same app+type
var ErrDuplicateJob = errors.New("an active sync job already exists for this app and type")

// JobProgress contains progress info merged from DB + Redis
type JobProgress struct {
	Job       *entity.SyncJob `json:"job"`
	Total     int             `json:"total"`
	Completed int             `json:"completed"`
	Message   string          `json:"message"`
	Children  []*JobProgress  `json:"children,omitempty"`
}

// QueueSyncService manages async sync job lifecycle
type QueueSyncService struct {
	syncJobRepo repository.SyncJobRepository
	appRepo     repository.AppRepository
	partnerRepo repository.PartnerAccountRepository
	redisClient *redis.Client
	lockManager *queue.LockManager
	progress    *queue.ProgressTracker
	tracker     domainservice.EventTracker
}

// SetTracker sets the event tracker for sync lifecycle events.
func (s *QueueSyncService) SetTracker(t domainservice.EventTracker) {
	s.tracker = t
}

// NewQueueSyncService creates a new queue sync service
func NewQueueSyncService(
	syncJobRepo repository.SyncJobRepository,
	appRepo repository.AppRepository,
	partnerRepo repository.PartnerAccountRepository,
	redisClient *redis.Client,
	lockManager *queue.LockManager,
	progress *queue.ProgressTracker,
) *QueueSyncService {
	return &QueueSyncService{
		syncJobRepo: syncJobRepo,
		appRepo:     appRepo,
		partnerRepo: partnerRepo,
		redisClient: redisClient,
		lockManager: lockManager,
		progress:    progress,
	}
}

// ErrDemoAppNotSyncable is returned when a sync is requested for a seeded demo
// app. There is no Shopify app behind one, so the job would fetch nothing, rebuild
// its ledger against a stale seeding instant — re-aging every seeded store — and
// republish its stores into the read model the public Revenue API serves from.
var ErrDemoAppNotSyncable = errors.New("demo apps cannot be synced")

// ErrTrackingDisabled is returned when a sync is requested for an app whose
// owner switched tracking off. That flag used to be honoured in exactly one
// loop, so switching it off stopped nothing: the direct route, the queue and the
// nightly catch-up all synced the app regardless (F121).
var ErrTrackingDisabled = errors.New("app has tracking disabled")

// refuseUnsyncableApp rejects an app that must not be synced: a seeded demo app,
// or one whose owner switched tracking off.
//
// This lives at the ENQUEUE boundary because the queue is a separate pipeline
// from SyncService: nothing in it calls SyncService.SyncApp, so the IsDemo guard
// there does not reach it. A lookup failure is reported, not swallowed —
// answering "not a demo app" because the database was unreachable is how the
// guard silently stops applying.
func (s *QueueSyncService) refuseUnsyncableApp(ctx context.Context, appID uuid.UUID) error {
	app, err := s.appRepo.FindByID(ctx, appID)
	if err != nil {
		return fmt.Errorf("failed to check whether app %s can be synced: %w", appID, err)
	}
	if app == nil {
		// Fail CLOSED. PostgresAppRepository returns (nil, ErrAppNotFound) for no
		// rows, so this is unreachable with that implementation — which is exactly
		// why it must not `return nil`: the guard would then stop applying for any
		// future repository, cache or decorator that answers (nil, nil), silently
		// and with no log line, three lines below a comment promising otherwise.
		return fmt.Errorf("app %s not found while checking whether it can be synced", appID)
	}
	if app.IsDemo {
		return ErrDemoAppNotSyncable
	}
	if !app.TrackingEnabled {
		return ErrTrackingDisabled
	}
	return nil
}

// EnqueueSync creates a sync job and enqueues it. Returns 409 on duplicate.
func (s *QueueSyncService) EnqueueSync(ctx context.Context, appID, userID, partnerAccountID uuid.UUID, jobType string, priority int) (*entity.SyncJob, error) {
	if err := s.refuseUnsyncableApp(ctx, appID); err != nil {
		return nil, err
	}

	// Check for duplicate active job
	existing, err := s.syncJobRepo.FindActiveByAppIDAndType(ctx, appID, jobType)
	if err != nil {
		return nil, fmt.Errorf("failed to check for existing job: %w", err)
	}
	if existing != nil {
		return nil, ErrDuplicateJob
	}

	// Create job
	job := entity.NewSyncJob(appID, userID, partnerAccountID, jobType, priority)
	if err := s.syncJobRepo.Create(ctx, job); err != nil {
		return nil, fmt.Errorf("failed to create sync job: %w", err)
	}

	// Enqueue to Redis
	payload := &queue.SyncJobPayload{
		JobID:            job.ID,
		AppID:            job.AppID,
		UserID:           job.UserID,
		PartnerAccountID: job.PartnerAccountID,
		JobType:          job.JobType,
		Priority:         job.Priority,
		EnqueuedAt:       time.Now().UTC(),
		RequestID:        logging.RequestIDFromContext(ctx), // "" when not enqueued from an HTTP request
	}

	if err := queue.Enqueue(ctx, s.redisClient, payload); err != nil {
		// Mark the DB row as failed if Redis enqueue fails
		_ = s.syncJobRepo.MarkFailed(ctx, job.ID, fmt.Sprintf("enqueue failed: %v", err))
		return nil, fmt.Errorf("failed to enqueue sync job: %w", err)
	}

	if s.tracker != nil {
		s.tracker.Track(ctx, userID.String(), "sync_started", domainservice.EventProperties{
			"job_type": jobType,
			"app_id":   appID.String(),
			"job_id":   job.ID.String(),
		})
	}

	return job, nil
}

// DuplicateActiveJobError reports that an app already has a pending or
// processing job of the requested type, so a new one was not created.
//
// It is a skip, not a fault — but a skip the caller has to be able to see and
// attribute, which a nil job cannot express. [Existing] is the job in the way.
type DuplicateActiveJobError struct {
	Existing *entity.SyncJob
}

func (e *DuplicateActiveJobError) Error() string {
	return fmt.Sprintf("app %s already has a %s job in %s (job %s, created %s)",
		e.Existing.AppID, e.Existing.JobType, e.Existing.Status,
		e.Existing.ID, e.Existing.CreatedAt.UTC().Format(time.RFC3339))
}

// EnqueueCatchupSync enqueues a sync job with a lookback window.
// Silently skips if a duplicate job is already running.
func (s *QueueSyncService) EnqueueCatchupSync(ctx context.Context, appID, userID, partnerAccountID uuid.UUID, jobType string, lookbackDays int) (*entity.SyncJob, error) {
	if err := s.refuseUnsyncableApp(ctx, appID); err != nil {
		return nil, err
	}

	// A job of this type is already pending or processing for this app.
	//
	// This used to return (nil, nil) and the nightly scheduler counted it as
	// nothing, logged nothing, and moved on — so an app losing its ENTIRE
	// nightly (transactions, events, status reconciliation, snapshot: the
	// catch-up is one orchestrated full_sync per app since ADR-059) was
	// indistinguishable from an app that had nothing to do. It is reported as a
	// typed error now so the caller can name the job that is in the way (F139).
	existing, err := s.syncJobRepo.FindActiveByAppIDAndType(ctx, appID, jobType)
	if err != nil {
		return nil, fmt.Errorf("failed to check for existing job: %w", err)
	}
	if existing != nil {
		return nil, &DuplicateActiveJobError{Existing: existing}
	}

	// Create job
	job := entity.NewSyncJob(appID, userID, partnerAccountID, jobType, 0)
	// Persisted as well as put on the payload: RecoveryService rebuilds the payload
	// from this row, so a window that lives only in Redis is lost on every recovery
	// (F138).
	job.LookbackDays = lookbackDays
	if err := s.syncJobRepo.Create(ctx, job); err != nil {
		return nil, fmt.Errorf("failed to create sync job: %w", err)
	}

	// Enqueue to Redis with lookback days
	payload := &queue.SyncJobPayload{
		JobID:            job.ID,
		AppID:            job.AppID,
		UserID:           job.UserID,
		PartnerAccountID: job.PartnerAccountID,
		JobType:          job.JobType,
		LookbackDays:     lookbackDays,
		Priority:         job.Priority,
		EnqueuedAt:       time.Now().UTC(),
		RequestID:        logging.RequestIDFromContext(ctx), // "" when enqueued from a background scheduler
	}

	if err := queue.Enqueue(ctx, s.redisClient, payload); err != nil {
		_ = s.syncJobRepo.MarkFailed(ctx, job.ID, fmt.Sprintf("enqueue failed: %v", err))
		return nil, fmt.Errorf("failed to enqueue sync job: %w", err)
	}

	return job, nil
}

// TriggerSync enqueues a high-priority full_sync job for a newly-selected app.
// Duplicate jobs are silently ignored.
func (s *QueueSyncService) TriggerSync(ctx context.Context, appID, userID, partnerAccountID uuid.UUID) error {
	_, err := s.EnqueueSync(ctx, appID, userID, partnerAccountID, entity.SyncJobTypeFullSync, 1)
	if errors.Is(err, ErrDuplicateJob) {
		return nil // already running — not an error
	}
	return err
}

// GetJobStatus returns a job by ID from DB
func (s *QueueSyncService) GetJobStatus(ctx context.Context, jobID uuid.UUID) (*entity.SyncJob, error) {
	return s.syncJobRepo.FindByID(ctx, jobID)
}

// GetJobProgress returns job progress merged from DB + Redis, with children if full_sync
func (s *QueueSyncService) GetJobProgress(ctx context.Context, jobID uuid.UUID) (*JobProgress, error) {
	job, err := s.syncJobRepo.FindByID(ctx, jobID)
	if err != nil {
		return nil, err
	}

	progress := &JobProgress{
		Job:       job,
		Total:     job.TotalItems,
		Completed: job.CompletedItems,
	}

	// Overlay Redis progress whatever the status.
	//
	// This was gated on `processing`, and cleanup deleted the Redis key at
	// termination — two independent reasons a finished job's final message was
	// unreadable, so neither alone could be fixed. The message is where
	// "nothing to do" and the "N shops failed" count behind a partial_failure
	// live, and Progress.Message has no DB column: UpdateProgress persists
	// only Total/Completed (F97).
	//
	// When the key has expired (2h TTL) GetProgress returns nil and the DB's
	// counts stand, which is why this overlays rather than replaces.
	if redisProgress, err := s.progress.GetProgress(ctx, jobID); err == nil && redisProgress != nil {
		progress.Total = redisProgress.Total
		progress.Completed = redisProgress.Completed
		progress.Message = redisProgress.Message
	}

	// Include children for full_sync jobs
	if job.JobType == entity.SyncJobTypeFullSync {
		children, err := s.syncJobRepo.FindByParentJobID(ctx, jobID)
		if err == nil {
			for _, child := range children {
				childProgress := &JobProgress{
					Job:       child,
					Total:     child.TotalItems,
					Completed: child.CompletedItems,
				}

				if child.Status == entity.SyncJobStatusProcessing {
					rp, err := s.progress.GetProgress(ctx, child.ID)
					if err == nil && rp != nil {
						childProgress.Total = rp.Total
						childProgress.Completed = rp.Completed
						childProgress.Message = rp.Message
					}
				}

				progress.Children = append(progress.Children, childProgress)
			}
		}
	}

	return progress, nil
}

// ListJobs returns paginated sync jobs for an app
func (s *QueueSyncService) ListJobs(ctx context.Context, appID uuid.UUID, status, jobType string, limit, offset int) ([]*entity.SyncJob, int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	return s.syncJobRepo.ListByAppID(ctx, appID, status, jobType, limit, offset)
}

// CancelJob requests cooperative cancellation of a running job
func (s *QueueSyncService) CancelJob(ctx context.Context, jobID uuid.UUID) error {
	job, err := s.syncJobRepo.FindByID(ctx, jobID)
	if err != nil {
		return err
	}

	if job.IsTerminal() {
		return fmt.Errorf("job is already in terminal state: %s", job.Status)
	}

	// Set cancellation flag in Redis
	if err := s.lockManager.RequestCancellation(ctx, jobID); err != nil {
		return fmt.Errorf("failed to request cancellation: %w", err)
	}

	// Also cancel children for full_sync — flag AND status.
	//
	// Children used to get the Redis flag only. Their processor then returns
	// "job cancelled", the worker deliberately skips MarkFailed, and cleanup
	// removes the heartbeat and the flag — leaving a `processing` row with no
	// heartbeat, which is exactly the signature both recovery sweeps reclaim.
	// So cancelling a full sync stopped the parent and left the children to
	// re-run within 2h or at the next boot (F95).
	if job.JobType == entity.SyncJobTypeFullSync {
		children, err := s.syncJobRepo.FindByParentJobID(ctx, jobID)
		if err == nil {
			for _, child := range children {
				if child.IsTerminal() {
					// Already finished one way or another; do not overwrite a
					// real outcome with `cancelled`.
					continue
				}
				_ = s.lockManager.RequestCancellation(ctx, child.ID)
				if uerr := s.syncJobRepo.UpdateStatus(ctx, child.ID, entity.SyncJobStatusCancelled); uerr != nil {
					logging.FromContext(ctx).Error("failed to mark a cancelled child terminal; it will be re-run by recovery",
						zap.String("child_job_id", child.ID.String()), zap.Error(uerr))
				}
			}
		}
	}

	return s.syncJobRepo.UpdateStatus(ctx, jobID, entity.SyncJobStatusCancelled)
}
