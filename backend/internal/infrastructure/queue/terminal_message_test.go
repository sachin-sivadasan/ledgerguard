package queue

import (
	"context"
	"github.com/google/uuid"
	"testing"
)

// Cause 1 of F97 in isolation.
//
// cleanup used to delete the progress key at termination, destroying the
// job's final message at exactly the moment it became worth asking about -
// "nothing to do", or the "N shops failed" count behind a partial_failure.
// Progress.Message has no DB column, so the key's 2h TTL is that message's
// entire lifetime.
//
// The other cause (GetJobProgress overlaying Redis only while processing) is
// asserted separately in the service package: either alone loses the message,
// which is why the finding says there is no one-line fix.
func TestCleanupLeavesProgressKey(t *testing.T) {
	_, client := setupMiniredis(t)
	repo := newWorkerMockRepo()
	pt := NewProgressTracker(client, repo, 0, 0)
	jobID := uuid.New()
	pt.ForceUpdate(context.Background(), jobID, Progress{Total: 1, Completed: 1, Message: "Nothing to do"})

	wp := &WorkerPool{progress: pt, lockManager: NewLockManager(client), syncJobRepo: repo}
	wp.cleanup(context.Background(), jobID, &SyncJobPayload{JobID: jobID, AppID: uuid.New(), JobType: "x"}, "w1")

	p, err := pt.GetProgress(context.Background(), jobID)
	if err != nil {
		t.Fatalf("GetProgress: %v", err)
	}
	if p == nil || p.Message != "Nothing to do" {
		t.Errorf("cleanup destroyed the terminal message (got %+v)", p)
	}
}
