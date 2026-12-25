package queue

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// TestRecoveryDoesNotReleaseALockWhoseJobIsAlive pins the exact interleaving the
// defect was built around: the sweep's first pass read "no heartbeat", then a worker
// legitimately acquired the lock and started beating before the second pass deleted
// it. The check-and-delete must happen in one Redis round trip, so the DEL must not
// land once the heartbeat exists.
func TestRecoveryDoesNotReleaseALockWhoseJobIsAlive(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	appID := uuid.New()
	jobID := uuid.New()

	ok, err := lm.AcquireLock(ctx, appID, "full_sync", "live-worker")
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !ok {
		t.Fatal("expected lock to be acquired")
	}

	if err := lm.Heartbeat(ctx, jobID); err != nil {
		t.Fatalf("Heartbeat failed: %v", err)
	}

	released, err := lm.ReleaseLockIfNoHeartbeat(ctx, appID, "full_sync", jobID)
	if err != nil {
		t.Fatalf("ReleaseLockIfNoHeartbeat failed: %v", err)
	}
	if released {
		t.Fatal("expected ReleaseLockIfNoHeartbeat to report no release when heartbeat exists")
	}

	holder, err := lm.GetLockHolder(ctx, appID, "full_sync")
	if err != nil {
		t.Fatalf("GetLockHolder failed: %v", err)
	}
	if holder != "live-worker" {
		t.Fatalf("recovery deleted a live worker's lock: got holder %q, want %q", holder, "live-worker")
	}
}

// TestRecoveryReleasesAnOrphanedLock is the case recovery exists for: no heartbeat,
// so the lock must be released.
func TestRecoveryReleasesAnOrphanedLock(t *testing.T) {
	_, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	appID := uuid.New()
	jobID := uuid.New()

	ok, err := lm.AcquireLock(ctx, appID, "full_sync", "dead-worker")
	if err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if !ok {
		t.Fatal("expected lock to be acquired")
	}

	released, err := lm.ReleaseLockIfNoHeartbeat(ctx, appID, "full_sync", jobID)
	if err != nil {
		t.Fatalf("ReleaseLockIfNoHeartbeat failed: %v", err)
	}
	if !released {
		t.Fatal("expected ReleaseLockIfNoHeartbeat to release an orphaned lock")
	}

	holder, err := lm.GetLockHolder(ctx, appID, "full_sync")
	if err != nil {
		t.Fatalf("GetLockHolder failed: %v", err)
	}
	if holder != "" {
		t.Fatalf("expected lock to be released, still held by %q", holder)
	}
}
