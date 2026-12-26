package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Queue key constants
const (
	RegularQueueKey  = "lg:sync:queue"
	FullSyncQueueKey = "lg:sync:queue:full"
	// AdminTriggerQueueKey carries operator-initiated scheduler runs from the
	// process serving /admin to the process running the scheduler role. It
	// lives here with the other queue keys rather than in cmd/server so the
	// "lg:" namespace has one home; a second key scheme is how two processes
	// end up agreeing on a key by coincidence.
	AdminTriggerQueueKey = "lg:admin:trigger:queue"
	// AdminTriggerQueueMaxDepth bounds that list. Publishing never blocks on a
	// consumer (LPUSH returns whether or not one is listening), so a
	// deployment with no scheduler role running would otherwise grow the list
	// once per operator click forever. At the cap a publish is REFUSED, not
	// made room for: the caller is told 503 at the time rather than 202
	// followed by a silent drop.
	AdminTriggerQueueMaxDepth = 100
)

// SyncJobPayload is the JSON payload pushed into Redis queues
type SyncJobPayload struct {
	JobID            uuid.UUID  `json:"job_id"`
	AppID            uuid.UUID  `json:"app_id"`
	UserID           uuid.UUID  `json:"user_id"`
	PartnerAccountID uuid.UUID  `json:"partner_account_id"`
	JobType          string     `json:"job_type"`
	ParentJobID      *uuid.UUID `json:"parent_job_id,omitempty"`
	Priority         int        `json:"priority"`
	EntityType       string     `json:"entity_type,omitempty"`
	LookbackDays     int        `json:"lookback_days,omitempty"` // 0 = default window
	EnqueuedAt       time.Time  `json:"enqueued_at"`
	// RequestID is the HTTP request id (chi) of the request that enqueued this job,
	// carried through Redis so a sync's processor logs can be tied back to the request
	// that triggered it. Empty for background/recovery-enqueued jobs. See jobLogger.
	RequestID string `json:"request_id,omitempty"`
}

// QueueKeyForJobType returns the appropriate queue key for the given job type
func QueueKeyForJobType(jobType string) string {
	if jobType == "full_sync" {
		return FullSyncQueueKey
	}
	return RegularQueueKey
}

// ErrPartialFailure is returned by a parent processor whose children did not
// all succeed. The worker translates it into SyncJobStatusPartialFailure.
//
// It is an error rather than a status the processor writes itself: the worker
// owns state transitions ("Bug 3 fix: Centralized state transitions"), and a
// processor that wrote partial_failure and then returned nil had that status
// overwritten by the worker's MarkCompleted on the very next line — which is
// why partial_failure was never once observable despite being written (F141).
var ErrPartialFailure = errors.New("job completed with child failures")

// Enqueue pushes a sync job payload to the appropriate Redis queue via LPUSH
func Enqueue(ctx context.Context, client *redis.Client, payload *SyncJobPayload) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal payload: %w", err)
	}

	queueKey := QueueKeyForJobType(payload.JobType)
	if err := client.LPush(ctx, queueKey, data).Err(); err != nil {
		return fmt.Errorf("failed to enqueue to %s: %w", queueKey, err)
	}

	return nil
}

// Dequeue pops a sync job payload from a Redis queue via BRPOP with timeout
func Dequeue(ctx context.Context, client *redis.Client, queueKey string, timeout time.Duration) (*SyncJobPayload, error) {
	result, err := client.BRPop(ctx, timeout, queueKey).Result()
	if err != nil {
		if err == redis.Nil {
			return nil, nil // Timeout, no item
		}
		return nil, fmt.Errorf("failed to dequeue from %s: %w", queueKey, err)
	}

	if len(result) < 2 {
		return nil, nil
	}

	var payload SyncJobPayload
	if err := json.Unmarshal([]byte(result[1]), &payload); err != nil {
		return nil, fmt.Errorf("failed to unmarshal payload: %w", err)
	}

	return &payload, nil
}
