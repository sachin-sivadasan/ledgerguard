package queue

import (
	"context"
	"testing"
	"time"
)

// TestRenewSweepLeaseOnlyRenewsForTheOwningHolder pins the three outcomes a
// renewing holder has to tell apart: its own lease extends, a lease now held
// by someone else does not (and must not be silently stolen), and a lapsed
// lease reports false rather than an error.
func TestRenewSweepLeaseOnlyRenewsForTheOwningHolder(t *testing.T) {
	mr, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)

	if acquired, err := lm.AcquireSweepLease(ctx, "sched", "owner-1", time.Minute); err != nil || !acquired {
		t.Fatalf("expected to acquire lease, got acquired=%v err=%v", acquired, err)
	}

	// A non-owner's renew must be a no-op AND must not extend anything.
	if renewed, err := lm.RenewSweepLease(ctx, "sched", "owner-2", time.Hour); err != nil || renewed {
		t.Fatalf("a non-owner renewed the lease: renewed=%v err=%v", renewed, err)
	}

	// The owner's renew must actually push the expiry out: fast-forward past
	// the ORIGINAL ttl and the lease must still be held.
	if renewed, err := lm.RenewSweepLease(ctx, "sched", "owner-1", 10*time.Minute); err != nil || !renewed {
		t.Fatalf("the owner could not renew its own lease: renewed=%v err=%v", renewed, err)
	}
	mr.FastForward(2 * time.Minute)
	if stolen, err := lm.AcquireSweepLease(ctx, "sched", "owner-2", time.Minute); err != nil || stolen {
		t.Fatalf("the renewal did not extend the TTL: another holder acquired it (acquired=%v err=%v)", stolen, err)
	}

	// A lapsed lease: false, not an error. This is how an idle holder learns
	// it lost the lease.
	mr.FastForward(11 * time.Minute)
	renewed, err := lm.RenewSweepLease(ctx, "sched", "owner-1", time.Minute)
	if err != nil {
		t.Fatalf("renewing a lapsed lease returned an error: %v", err)
	}
	if renewed {
		t.Fatal("renewing a lapsed lease reported success")
	}
}
