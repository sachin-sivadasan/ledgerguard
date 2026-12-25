package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

const (
	// lockTTL bounds how long a CRASHED worker's lock survives before the
	// crash-recovery sweep (ReleaseLockIfJobDead) may reclaim it. A live
	// worker never lets it get that stale: heartbeatLoop (worker.go) renews
	// the lock every lockExtensionInterval for the whole life of the job,
	// independent of how long the job's own work takes — so lockTTL does not
	// bound how long a legitimately-running sync may take.
	//
	// lockTTL used to equal processors.childWaitTimeout at 2h each, by
	// coincidence rather than by any dependency between them. Task 11
	// (ADR-080) re-derived childWaitTimeout to 6h for the fleet-wide Partner
	// API rate limiter (task 10) and deliberately did NOT raise lockTTL to
	// match: lockTTL answers "how stale can a dead worker's lock get before
	// recovery reclaims it", which has nothing to do with the shared rate
	// limiter's contention — raising it to 6h would only make every crashed
	// job, of every sync type, sit unreclaimed for up to 6h instead of 2h.
	lockTTL               = 2 * time.Hour
	heartbeatTTL          = 20 * time.Minute
	heartbeatInterval     = 10 * time.Minute
	lockExtensionInterval = 1 * time.Hour
)

// LockManager manages distributed locks and heartbeats for sync jobs
type LockManager struct {
	client *redis.Client

	// Test-only cadence overrides; see SetIntervalsForTest.
	heartbeatOverride  time.Duration
	lockExtendOverride time.Duration
}

// NewLockManager creates a new lock manager
func NewLockManager(client *redis.Client) *LockManager {
	return &LockManager{client: client}
}

func lockKey(appID uuid.UUID, syncType string) string {
	return fmt.Sprintf("lg:sync:lock:%s:%s", appID.String(), syncType)
}

func heartbeatKey(jobID uuid.UUID) string {
	return fmt.Sprintf("lg:sync:heartbeat:%s", jobID.String())
}

func cancelKey(jobID uuid.UUID) string {
	return fmt.Sprintf("lg:sync:cancel:%s", jobID.String())
}

func sweepLeaseKey(name string) string {
	return fmt.Sprintf("lg:sweep:lease:%s", name)
}

// AcquireLock attempts to acquire a distributed lock via SETNX
func (lm *LockManager) AcquireLock(ctx context.Context, appID uuid.UUID, syncType, workerID string) (bool, error) {
	key := lockKey(appID, syncType)
	// Set with NX (only-if-absent) + TTL — the non-deprecated form of SetNX. On contention
	// the key already exists, so SetArgs returns redis.Nil (not an error): lock not acquired.
	res, err := lm.client.SetArgs(ctx, key, workerID, redis.SetArgs{Mode: "NX", TTL: lockTTL}).Result()
	if err == redis.Nil {
		return false, nil // key already held — lock not acquired
	}
	if err != nil {
		return false, fmt.Errorf("failed to acquire lock %s: %w", key, err)
	}
	return res == "OK", nil
}

// ReleaseLockIfOwner releases a lock only if the current value matches ownerID (Lua atomic)
func (lm *LockManager) ReleaseLockIfOwner(ctx context.Context, appID uuid.UUID, syncType, ownerID string) (bool, error) {
	key := lockKey(appID, syncType)
	script := redis.NewScript(`
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			return redis.call("DEL", KEYS[1])
		end
		return 0
	`)
	result, err := script.Run(ctx, lm.client, []string{key}, ownerID).Int()
	if err != nil {
		return false, fmt.Errorf("failed to release lock %s: %w", key, err)
	}
	return result == 1, nil
}

// ExtendLockIfOwner extends the lock TTL only if the current value matches ownerID (Lua atomic)
func (lm *LockManager) ExtendLockIfOwner(ctx context.Context, appID uuid.UUID, syncType, ownerID string) (bool, error) {
	key := lockKey(appID, syncType)
	script := redis.NewScript(`
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			return redis.call("PEXPIRE", KEYS[1], ARGV[2])
		end
		return 0
	`)
	ttlMs := int(lockTTL.Milliseconds())
	result, err := script.Run(ctx, lm.client, []string{key}, ownerID, ttlMs).Int()
	if err != nil {
		return false, fmt.Errorf("failed to extend lock %s: %w", key, err)
	}
	return result == 1, nil
}

// StealLock atomically steals a lock if the current holder matches expectedHolder (Lua atomic)
func (lm *LockManager) StealLock(ctx context.Context, appID uuid.UUID, syncType, expectedHolder, newHolder string) (bool, error) {
	key := lockKey(appID, syncType)
	script := redis.NewScript(`
		local current = redis.call("GET", KEYS[1])
		if current == ARGV[1] then
			redis.call("DEL", KEYS[1])
			return redis.call("SET", KEYS[1], ARGV[2], "NX", "PX", ARGV[3]) and 1 or 0
		end
		return 0
	`)
	ttlMs := int(lockTTL.Milliseconds())
	result, err := script.Run(ctx, lm.client, []string{key}, expectedHolder, newHolder, ttlMs).Int()
	if err != nil {
		return false, fmt.Errorf("failed to steal lock %s: %w", key, err)
	}
	return result == 1, nil
}

// ForceReleaseLock unconditionally releases a distributed lock (for recovery use only)
func (lm *LockManager) ForceReleaseLock(ctx context.Context, appID uuid.UUID, syncType string) error {
	key := lockKey(appID, syncType)
	return lm.client.Del(ctx, key).Err()
}

// ReleaseLockIfJobDead deletes the lock for (appID, syncType) only if jobID
// has no heartbeat AND the lock is still held by that job's worker,
// checking and deleting in one Redis round trip (Lua atomic). This is the
// recovery-safe replacement for ForceReleaseLock: a bare check-then-delete
// across two passes leaves a window where a worker can acquire the lock and
// start beating between the check and the delete, and the delete then
// removes a live worker's lock.
//
// The holder comparison closes the other half of the same hazard, the one
// the heartbeat check cannot see. A lock key is (appID, syncType), not
// (job); so after the examined job's heartbeat lapsed, a DIFFERENT job for
// the same app and type could already hold that key, and an unconditional
// DEL removed a live worker's lock while it was mid-rebuild. This was
// parked once on the claim that Redis holds no holder→job mapping, which
// was simply wrong: the lock's VALUE is the worker id, entity.SyncJob
// carries WorkerID, and the sweep has the row in hand.
//
// workerID may be empty — a job that never reached MarkStarted recorded
// none. That case deliberately DELETES NOTHING: a lock we cannot prove we
// own is not ours to remove, and the stale key (if any) expires on its own
// lockTTL. jobDead is still reported truthfully, so the caller still
// re-enqueues the job; it is the delete that is skipped, not the recovery.
//
// jobDead reports whether jobID's heartbeat was ABSENT — i.e. whether it is
// safe for the caller to treat the job as dead and proceed (re-enqueue it,
// delete its heartbeat key, etc.) — and NOT whether a key was deleted.
// Those two differ whenever the lock had already expired, was never
// acquired, or now belongs to someone else: the DEL then removes nothing,
// but the heartbeat is still genuinely absent and the caller must still be
// told "safe to proceed". An earlier version returned the raw DEL count,
// and a caller that started honoring the bool (recovery.go) stopped
// recovering exactly that case — reading "nothing to delete" as "declined,
// heartbeat present" and refusing to ever re-enqueue a stale job with no
// live lock. The name says jobDead, and the result is named, so the two
// meanings cannot be quietly conflated again.
func (lm *LockManager) ReleaseLockIfJobDead(ctx context.Context, appID uuid.UUID, syncType string, jobID uuid.UUID, workerID string) (jobDead bool, err error) {
	lKey := lockKey(appID, syncType)
	hKey := heartbeatKey(jobID)
	script := redis.NewScript(`
		if redis.call("EXISTS", KEYS[2]) ~= 0 then
			return 0
		end
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			redis.call("DEL", KEYS[1])
		end
		return 1
	`)
	result, err := script.Run(ctx, lm.client, []string{lKey, hKey}, workerID).Int()
	if err != nil {
		return false, fmt.Errorf("failed to conditionally release lock %s: %w", lKey, err)
	}
	return result == 1, nil
}

// AcquireSweepLease attempts to acquire the named crash-recovery sweep lease
// via SETNX, so that of N instances running the same sweep on the same
// schedule, exactly one actually performs it. Not acquiring it is the normal
// outcome for every instance but one, not a fault — callers should not log
// an error on a false return.
func (lm *LockManager) AcquireSweepLease(ctx context.Context, name string, holder string, ttl time.Duration) (bool, error) {
	key := sweepLeaseKey(name)
	res, err := lm.client.SetArgs(ctx, key, holder, redis.SetArgs{Mode: "NX", TTL: ttl}).Result()
	if err == redis.Nil {
		return false, nil // lease already held — not acquired
	}
	if err != nil {
		return false, fmt.Errorf("failed to acquire sweep lease %s: %w", key, err)
	}
	return res == "OK", nil
}

// ReleaseSweepLease releases the named sweep lease only if the current value
// matches holder (Lua atomic compare-and-delete), the same pattern as
// ReleaseLockIfOwner.
func (lm *LockManager) ReleaseSweepLease(ctx context.Context, name, holder string) error {
	key := sweepLeaseKey(name)
	script := redis.NewScript(`
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			return redis.call("DEL", KEYS[1])
		end
		return 0
	`)
	if _, err := script.Run(ctx, lm.client, []string{key}, holder).Int(); err != nil {
		return fmt.Errorf("failed to release sweep lease %s: %w", key, err)
	}
	return nil
}

// GetLockHolder returns the current holder of a lock (empty string if not held)
func (lm *LockManager) GetLockHolder(ctx context.Context, appID uuid.UUID, syncType string) (string, error) {
	key := lockKey(appID, syncType)
	val, err := lm.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return val, nil
}

// Heartbeat writes a heartbeat for a running job
func (lm *LockManager) Heartbeat(ctx context.Context, jobID uuid.UUID) error {
	key := heartbeatKey(jobID)
	return lm.client.Set(ctx, key, time.Now().UTC().Format(time.RFC3339), heartbeatTTL).Err()
}

// HasHeartbeat checks if a job has a recent heartbeat
func (lm *LockManager) HasHeartbeat(ctx context.Context, jobID uuid.UUID) (bool, error) {
	key := heartbeatKey(jobID)
	exists, err := lm.client.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return exists > 0, nil
}

// DeleteHeartbeat removes a heartbeat key
func (lm *LockManager) DeleteHeartbeat(ctx context.Context, jobID uuid.UUID) error {
	return lm.client.Del(ctx, heartbeatKey(jobID)).Err()
}

// RequestCancellation sets a cancellation flag for a job
func (lm *LockManager) RequestCancellation(ctx context.Context, jobID uuid.UUID) error {
	key := cancelKey(jobID)
	return lm.client.Set(ctx, key, "1", lockTTL).Err()
}

// IsCancelled checks if cancellation was requested for a job
func (lm *LockManager) IsCancelled(ctx context.Context, jobID uuid.UUID) (bool, error) {
	key := cancelKey(jobID)
	exists, err := lm.client.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return exists > 0, nil
}

// CheckCancelled reads the cancellation flag and reports it, logging a read
// failure instead of letting it pass as "not cancelled" in silence.
//
// This is the shared reason every cooperative cancellation check in the
// processors refers to: IsCancelled returns (false, err) on a Redis fault,
// and `cancelled, _ :=` turns that into a confident "keep going" — so a
// user who hit Cancel watches the sync run to completion with nothing
// logged anywhere. Continuing is still the right ACTION (a cancellation we
// cannot read is not a cancellation, and aborting real work on a transient
// Redis blip would be worse), but it must be visible, and the next check in
// the same processor gets another chance to see the flag.
//
// Not for the worker's post-run check (worker.go): there, "not cancelled"
// selects MarkFailed, which is terminal and never corrected, so that one
// falls back to the job row instead of proceeding.
func (lm *LockManager) CheckCancelled(ctx context.Context, jobID uuid.UUID) bool {
	cancelled, err := lm.IsCancelled(ctx, jobID)
	if err != nil {
		logging.FromContext(ctx).Warn("could not read the cancellation flag; continuing as not cancelled",
			zap.String("job_id", jobID.String()), zap.Error(err))
		return false
	}
	return cancelled
}

// CleanupCancellation removes the cancellation flag
func (lm *LockManager) CleanupCancellation(ctx context.Context, jobID uuid.UUID) error {
	return lm.client.Del(ctx, cancelKey(jobID)).Err()
}

// HeartbeatInterval returns the interval between heartbeats
func (lm *LockManager) HeartbeatInterval() time.Duration {
	if lm.heartbeatOverride > 0 {
		return lm.heartbeatOverride
	}
	return heartbeatInterval
}

// LockExtensionInterval returns the interval between lock extensions
func (lm *LockManager) LockExtensionInterval() time.Duration {
	if lm.lockExtendOverride > 0 {
		return lm.lockExtendOverride
	}
	return lockExtensionInterval
}

// SetIntervalsForTest shortens the heartbeat and lock-extension cadence.
//
// Tests only. The production values are 10m and 1h, which makes an ORPHANED
// heartbeat goroutine unobservable inside a test: its next beat is ten minutes
// away, so "the heartbeat key is absent" right after a panic says nothing
// about whether the goroutine is still alive and will rewrite it. That orphan
// is the whole of F96 — a live heartbeat is what both recovery sweeps skip on.
func (lm *LockManager) SetIntervalsForTest(heartbeat, lockExtension time.Duration) {
	lm.heartbeatOverride = heartbeat
	lm.lockExtendOverride = lockExtension
}

// RenewSweepLease extends the named sweep lease's TTL only if the current
// value matches holder (Lua atomic compare-and-PEXPIRE), the same pattern as
// ExtendLockIfOwner. It reports whether the lease was still ours to extend:
// false means we no longer hold it and must stop doing the work it guards.
//
// This exists because AcquireSweepLease and ReleaseSweepLease cannot renew
// between them. Acquire is SET NX, so a holder calling it on its own live
// lease always declines, and a false return cannot be distinguished from
// "someone else took it". The only composition of the two that extends a TTL
// is release-then-reacquire, which deliberately deletes the key the lease is
// made of: in that window a standby's NX succeeds and TWO instances believe
// they are the active one, which is the entire failure this lease exists to
// prevent. Phase 1's sweep never needed renewal (a sweep either finishes
// inside sweepLeaseTTL or is presumed dead), so it was never written; a
// long-lived scheduler lease does.
//
// A missing key returns false, not an error: PEXPIRE on a vanished key is the
// normal way a holder learns its lease lapsed while it was idle.
func (lm *LockManager) RenewSweepLease(ctx context.Context, name, holder string, ttl time.Duration) (bool, error) {
	key := sweepLeaseKey(name)
	script := redis.NewScript(`
		if redis.call("GET", KEYS[1]) == ARGV[1] then
			return redis.call("PEXPIRE", KEYS[1], ARGV[2])
		end
		return 0
	`)
	result, err := script.Run(ctx, lm.client, []string{key}, holder, int(ttl.Milliseconds())).Int()
	if err != nil {
		return false, fmt.Errorf("failed to renew sweep lease %s: %w", key, err)
	}
	return result == 1, nil
}
