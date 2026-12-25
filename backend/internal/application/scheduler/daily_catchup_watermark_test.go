package scheduler

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// fakeRunClaimer is the narrow ClaimRun port, faked with no database. It
// mimics the real conditional-update semantics: a claim for `name` succeeds
// only if `date` is strictly after whatever date is already stored (or
// nothing is stored yet). Every call is recorded, successful or not, so a
// test can assert on how many times a run was ACTUALLY claimed versus merely
// attempted.
type fakeRunClaimer struct {
	mu     sync.Mutex
	stored map[string]time.Time
	calls  []fakeClaimCall
}

type fakeClaimCall struct {
	name    string
	date    time.Time
	claimed bool
}

// LastRunDate mirrors ClaimRun's own stored-date semantics: ok=false means
// this scheduler has never claimed a run; otherwise the most recently
// claimed date is returned.
func (f *fakeRunClaimer) LastRunDate(_ context.Context, name string) (time.Time, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.stored[name]
	return d, ok, nil
}

func (f *fakeRunClaimer) ClaimRun(_ context.Context, name string, runDate time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	d := runDate.UTC()
	cur, ok := f.stored[name]
	claimed := !ok || cur.Before(d)
	if claimed {
		if f.stored == nil {
			f.stored = make(map[string]time.Time)
		}
		f.stored[name] = d
	}
	f.calls = append(f.calls, fakeClaimCall{name: name, date: d, claimed: claimed})
	return claimed, nil
}

func (f *fakeRunClaimer) successfulClaims() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.claimed {
			n++
		}
	}
	return n
}

// The live bug: a process down across the WHOLE of targetHour (3am) skipped
// the night with no catch-up at all, because the old gate was an EQUALITY
// check (now.Hour() != targetHour) and the "already ran today" state lived
// only in an in-memory field that a restart also wiped. With a durable
// watermark and targetHour kept only as the EARLIEST hour a run is
// attempted, a 09:00 tick (long after 3am, with no earlier tick ever having
// run) still performs the catch-up.
func TestCatchupRunsAfterAMissedHour(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App", TrackingEnabled: true}

	enqueuer := &stubEnqueuer{}
	claimer := &fakeRunClaimer{}
	s := NewDailyCatchupScheduler(enqueuer, &stubAppRepo{apps: []*entity.App{app}}, &stubPartnerRepo{account: account}, claimer)

	// A tick before targetHour is simply too early — nothing should happen.
	s.now = func() time.Time { return time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC) }
	s.check(context.Background())
	if len(enqueuer.enqueued) != 0 {
		t.Fatalf("a tick at hour 1 (before targetHour=%d) ran the catch-up; it should have waited", s.targetHour)
	}
	if len(claimer.calls) != 0 {
		t.Fatalf("a tick at hour 1 attempted to claim the watermark; it should have returned before reaching it")
	}

	// The process was never up during hour 3 at all — simulate the very next
	// tick landing at 09:00, the same day. The old `now.Hour() != 3` gate
	// would skip this forever; the watermark gate must not.
	s.now = func() time.Time { return time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC) }
	s.check(context.Background())
	if len(enqueuer.enqueued) != 1 {
		t.Fatalf("a 09:00 tick did not run the catch-up after hour 3 was missed entirely; enqueued=%v", enqueuer.enqueued)
	}
	if claimer.successfulClaims() != 1 {
		t.Fatalf("expected the watermark to be claimed exactly once, got %d successful claims (%d total attempts)",
			claimer.successfulClaims(), len(claimer.calls))
	}
}

// Multiple sequential ticks on ONE instance, landing on the same UTC day,
// must result in the per-app sweep running exactly ONCE for that day, not
// once per tick.
//
// This does NOT cover two separate instances racing each other — three
// sequential, single-threaded check() calls on one scheduler cannot model
// two instances waking up concurrently and racing LastRunDate against
// ClaimRun. The implementation is read-then-write (LastRunDate gates,
// ClaimRun fires only after the per-app loop, per daily_catchup_scheduler.go)
// and is genuinely NOT safe against that race at N>1 instances; see the
// 2026-12-25 addendum to docs/superpowers/specs/2026-12-25-multi-instance-
// architecture-design.md §"watermark write". This test only pins the
// single-instance, repeated-tick case.
//
// This asserts on enqueuer.enqueued (the thing that actually costs Partner
// API quota and worker-pool capacity), NOT on how many times ClaimRun
// reported success. A fake's own claimed-once bookkeeping is a property of
// the fake, not of the scheduler: an earlier version of this test asserted
// successfulClaims()==1 and passed even while check() ran enqueueAll
// unconditionally on every tick, because nothing here read the watermark
// before doing the work. The second tick must be stopped by
// check()'s own LastRunDate read, before enqueueAll is ever called.
func TestCatchupDoesNotRunTwiceInOneDay(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App", TrackingEnabled: true}

	enqueuer := &stubEnqueuer{}
	claimer := &fakeRunClaimer{}
	s := NewDailyCatchupScheduler(enqueuer, &stubAppRepo{apps: []*entity.App{app}}, &stubPartnerRepo{account: account}, claimer)
	s.now = func() time.Time { return time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC) }

	s.check(context.Background()) // tick (or instance) #1
	s.now = func() time.Time { return time.Date(2026, 12, 24, 3, 15, 0, 0, time.UTC) }
	s.check(context.Background()) // tick (or instance) #2, same calendar day
	s.now = func() time.Time { return time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC) }
	s.check(context.Background()) // tick #3, much later the same day

	if got := len(enqueuer.enqueued); got != 1 {
		t.Fatalf("the per-app sweep ran %d times (enqueued=%v) across 3 same-day ticks, want exactly 1 — "+
			"the watermark read must stop every tick after the first from calling enqueueAll at all",
			got, enqueuer.enqueued)
	}
	if got := claimer.successfulClaims(); got != 1 {
		t.Fatalf("the watermark was successfully claimed %d times for one day, want exactly 1 (total attempts: %d)",
			got, len(claimer.calls))
	}
}

// claimOrderClaimer records how many EnqueueCatchupSync calls the shared
// enqueuer had already made at the moment ClaimRun was invoked, so the test
// can tell whether the claim happened before or after the per-app loop ran.
type claimOrderClaimer struct {
	enqueuer           *orderTrackingEnqueuer
	calledAtAttemptNum int
	called             bool
}

// LastRunDate always reports "never run" — this fake exists only to pin
// claim ORDER relative to the per-app loop, not watermark-gating behaviour.
func (c *claimOrderClaimer) LastRunDate(_ context.Context, _ string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

func (c *claimOrderClaimer) ClaimRun(_ context.Context, _ string, _ time.Time) (bool, error) {
	c.called = true
	c.calledAtAttemptNum = c.enqueuer.attempts
	return true, nil
}

// orderTrackingEnqueuer counts every EnqueueCatchupSync attempt (success or
// DuplicateActiveJobError) and the distinct successes, so a test can assert
// on both "how many apps were actually tried" and "how many of those healthy
// apps actually got a job".
type orderTrackingEnqueuer struct {
	mu        sync.Mutex
	attempts  int
	successes int
	dupFor    map[uuid.UUID]bool
}

func (e *orderTrackingEnqueuer) EnqueueCatchupSync(_ context.Context, appID, _, _ uuid.UUID, jobType string, _ int) (*entity.SyncJob, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.attempts++
	if e.dupFor[appID] {
		return nil, &service.DuplicateActiveJobError{Existing: &entity.SyncJob{
			ID: uuid.New(), AppID: appID, JobType: jobType, Status: entity.SyncJobStatusPending, CreatedAt: time.Now(),
		}}
	}
	e.successes++
	return &entity.SyncJob{ID: uuid.New(), AppID: appID, JobType: jobType}, nil
}

// The defect this task fixes, part (b): the watermark used to be claimed
// BEFORE the per-app loop ran, so the blocked app's failure (or this
// process dying partway through the loop) could leave the day marked done
// with apps never actually attempted. Claiming AFTER the loop completes
// means every app in the partner's list is attempted — healthy ones still
// get enqueued — regardless of one app's DuplicateActiveJobError, and the
// claim itself only happens once every attempt has been made.
func TestOneAppsDuplicateJobDoesNotCostTheOtherAppsTheirNight(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	blocked := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Blocked App", TrackingEnabled: true}
	healthy1 := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Healthy App 1", TrackingEnabled: true}
	healthy2 := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Healthy App 2", TrackingEnabled: true}

	enqueuer := &orderTrackingEnqueuer{dupFor: map[uuid.UUID]bool{blocked.ID: true}}
	claimer := &claimOrderClaimer{enqueuer: enqueuer}
	s := NewDailyCatchupScheduler(
		enqueuer,
		&stubAppRepo{apps: []*entity.App{blocked, healthy1, healthy2}},
		&stubPartnerRepo{account: account},
		claimer,
	)
	s.now = func() time.Time { return time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC) }

	s.check(context.Background())

	enqueuedForHealthyApps := enqueuer.successes
	if enqueuedForHealthyApps != 2 {
		t.Fatalf("enqueued for %d healthy apps, want 2 — the blocked app's DuplicateActiveJobError must not stop the rest", enqueuedForHealthyApps)
	}
	if !claimer.called {
		t.Fatal("ClaimRun was never called")
	}
	if claimer.calledAtAttemptNum != 3 {
		t.Fatalf("ClaimRun was called after %d of 3 enqueue attempts, want 3 — the watermark must be claimed AFTER the per-app loop completes, not before it",
			claimer.calledAtAttemptNum)
	}
}
