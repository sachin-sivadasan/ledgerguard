package scheduler

import (
	"context"
	"errors"
	"os"
	"regexp"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
)

// leaseTestRig starts a miniredis and returns it plus a real LockManager
// against it. A real LockManager, not a fake: the whole point of this task is
// that mutual exclusion is decided in Redis, and a fake lease would make
// every test here pass for free.
func leaseTestRig(t *testing.T) (*miniredis.Miniredis, *queue.LockManager) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("failed to start miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return mr, queue.NewLockManager(client)
}

// waitFor polls cond until it holds or the deadline passes.
func waitFor(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out after %v waiting for %s", within, what)
}

// TestLeaseRenewalIsIndependentOfTheWorkInterval is the defect this task
// exists to fix. The old spec said "renew each tick, TTL = 3x renewal", which
// with a 24h work ticker is a 72-hour lease: failover measured in days. The
// renewal timer must run on the lease's own cadence, so a scheduler that does
// no work for a day still holds its lease the whole time -- and loses it
// promptly if the process dies.
//
// The assertion is deliberately made against REDIS (a would-be standby's
// acquire), not only against the local HoldsLease() flag: a local flag set
// once at acquire stays true forever under exactly the mutation this test is
// here to catch.
func TestLeaseRenewalIsIndependentOfTheWorkInterval(t *testing.T) {
	mr, lm := leaseTestRig(t)
	ctx := context.Background()

	var runs int32
	l := NewLeasedScheduler("renewal-test", lm, 24*time.Hour, func(context.Context) {
		atomic.AddInt32(&runs, 1)
	}).WithLeaseTTL(400 * time.Millisecond)

	if err := l.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer l.Stop()

	waitFor(t, 2*time.Second, "the scheduler to acquire its lease", l.HoldsLease)

	// Advance miniredis well past the TTL, several times over, with real time
	// passing in between so the renewal goroutine gets to run. No work tick
	// happens in this window at all -- the next one is 24 hours away.
	for i := 0; i < 6; i++ {
		time.Sleep(150 * time.Millisecond)
		mr.FastForward(200 * time.Millisecond)
	}

	if !l.HoldsLease() {
		t.Fatal("lease lapsed while the scheduler was idle between ticks")
	}
	// And it must really still be held in Redis, so a standby cannot take it.
	if stolen, err := lm.AcquireSweepLease(ctx, "renewal-test", "standby", time.Minute); err != nil || stolen {
		t.Fatalf("the lease was not renewed: a standby acquired it (acquired=%v err=%v)", stolen, err)
	}
	if got := atomic.LoadInt32(&runs); got != 1 {
		t.Fatalf("expected exactly the one immediate run on acquiring, got %d", got)
	}
}

// TestATickAbortsWhenTheLeaseIsLostMidPass covers the catch-up sweep, which
// walks every partner and every app. Losing the lease at item 4 of 7 must
// stop the pass: the instance that took the lease is already starting its
// own, and two overlapping passes is precisely what the lease prevents. The
// check therefore has to sit BETWEEN units of work, not only at entry.
func TestATickAbortsWhenTheLeaseIsLostMidPass(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	apps := make([]*entity.App, 0, 7)
	for i := 0; i < 7; i++ {
		apps = append(apps, &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "app", TrackingEnabled: true})
	}

	enqueuer := &stubEnqueuer{}
	s := NewDailyCatchupScheduler(enqueuer, &stubAppRepo{apps: apps}, &stubPartnerRepo{account: account}, &fakeRunClaimer{})

	// The lease is held until three apps have been enqueued, then lost.
	// Keyed on enqueues rather than on gate CALLS so the test does not
	// hard-code where in the loop the checks sit -- only that the pass stops.
	s.WithLeaseGate(func() bool { return len(enqueuer.enqueued) < 3 })

	s.now = func() time.Time { return time.Date(2026, 12, 24, 3, 5, 0, 0, time.UTC) }
	s.check(context.Background())

	if n := len(enqueuer.enqueued); n != 3 {
		t.Fatalf("the pass continued after the lease was lost: enqueued %d of 7 apps, want 3", n)
	}
}

// TestLeaseGateNilRunsEveryUnit is the negative control for the mid-pass
// check: an unwrapped scheduler (no lease gate) must still cover every app.
// A gate tightened until it rejects everything is as useless as no gate.
func TestLeaseGateNilRunsEveryUnit(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	apps := make([]*entity.App, 0, 7)
	for i := 0; i < 7; i++ {
		apps = append(apps, &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "app", TrackingEnabled: true})
	}

	enqueuer := &stubEnqueuer{}
	s := NewDailyCatchupScheduler(enqueuer, &stubAppRepo{apps: apps}, &stubPartnerRepo{account: account}, &fakeRunClaimer{})
	s.now = func() time.Time { return time.Date(2026, 12, 24, 3, 5, 0, 0, time.UTC) }
	s.check(context.Background())

	if n := len(enqueuer.enqueued); n != 7 {
		t.Fatalf("an ungated pass skipped work: enqueued %d of 7 apps", n)
	}

	// And a gate that holds throughout must also cover every app -- the other
	// half of the control, since the gate is CALLED here rather than absent.
	enqueuer2 := &stubEnqueuer{}
	s2 := NewDailyCatchupScheduler(enqueuer2, &stubAppRepo{apps: apps}, &stubPartnerRepo{account: account}, &fakeRunClaimer{})
	s2.WithLeaseGate(func() bool { return true })
	s2.now = s.now
	s2.check(context.Background())
	if n := len(enqueuer2.enqueued); n != 7 {
		t.Fatalf("a held lease blocked work: enqueued %d of 7 apps", n)
	}
}

// TestStandbyRunsPromptlyAfterFailover: the work tickers are boot-relative,
// so a standby that acquires the lease at 03:05 would otherwise sit idle
// until its OWN next tick -- up to a full work interval (24h for audit
// retention) after the failover. The delay is pinned against the lease TTL,
// which is what actually bounds failover, and NOT against the work interval.
func TestStandbyRunsPromptlyAfterFailover(t *testing.T) {
	_, lm := leaseTestRig(t)
	ctx := context.Background()
	const ttl = 400 * time.Millisecond

	var activeRuns int32
	active := NewLeasedScheduler("failover-test", lm, 24*time.Hour, func(context.Context) {
		atomic.AddInt32(&activeRuns, 1)
	}).WithLeaseTTL(ttl)

	standbyFirstRun := make(chan time.Time, 1)
	standby := NewLeasedScheduler("failover-test", lm, 24*time.Hour, func(context.Context) {
		select {
		case standbyFirstRun <- time.Now():
		default:
		}
	}).WithLeaseTTL(ttl)

	if err := active.Start(ctx); err != nil {
		t.Fatalf("Start(active): %v", err)
	}
	waitFor(t, 2*time.Second, "the active instance to acquire the lease", active.HoldsLease)

	if err := standby.Start(ctx); err != nil {
		t.Fatalf("Start(standby): %v", err)
	}
	defer standby.Stop()

	// While the holder is alive the standby must do nothing at all. This is
	// the other negative control: the lease has to exclude, not merely exist.
	time.Sleep(150 * time.Millisecond)
	if standby.HoldsLease() {
		t.Fatal("two instances hold the same scheduler lease at once")
	}
	if len(standbyFirstRun) != 0 {
		t.Fatal("the standby ran work while another instance held the lease")
	}

	failover := time.Now()
	active.Stop()

	var ran time.Time
	select {
	case ran = <-standbyFirstRun:
	case <-time.After(5 * time.Second):
		t.Fatal("the standby never ran after failover")
	}

	if delay := ran.Sub(failover); delay > ttl+time.Second {
		t.Fatalf("standby first run took %v, want at most one lease TTL (%v) plus slack", delay, ttl)
	}
	if got := atomic.LoadInt32(&activeRuns); got != 1 {
		t.Fatalf("the active instance ran %d times, want the single immediate run", got)
	}
}

// TestLeaseNamesAreDistinct asserts the thing that would actually be invalid
// about this table, which is NOT "no two rows are identical".
//
// A lease name is the mutual exclusion. Two wrapped schedulers sharing one
// name exclude EACH OTHER: whichever acquires it first runs, and the other
// never runs at all -- a silently disabled nightly job, with both processes
// healthy and nothing logged. And a LeaseName constant declared but missing
// from AllLeaseNeeds is a scheduler wrapped with no recorded reason, which is
// how the "fx_rate is safe, append-only" claim survived as long as it did.
//
// The constants are DISCOVERED from the source, not listed here, so adding a
// fifth one cannot quietly pass a test that iterates a stale literal.
func TestLeaseNamesAreDistinct(t *testing.T) {
	src, err := os.ReadFile("lease.go")
	if err != nil {
		t.Fatalf("could not read lease.go: %v", err)
	}
	declared := regexp.MustCompile(`(?m)^\s*(LeaseName\w+)\s*=\s*"([^"]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(declared) == 0 {
		t.Fatal("found no LeaseName constants in lease.go; the discovery regexp has gone stale")
	}

	needs := AllLeaseNeeds()
	byName := make(map[string][]string, len(needs))
	for _, n := range needs {
		byName[n.Name] = append(byName[n.Name], n.Why)
	}

	for _, n := range needs {
		if len(byName[n.Name]) > 1 {
			t.Errorf("lease name %q is used by %d schedulers; they would exclude each other and one would never run", n.Name, len(byName[n.Name]))
		}
		if n.Why == "" {
			t.Errorf("lease %q has no recorded reason for being wrapped", n.Name)
		}
	}

	for _, d := range declared {
		if _, ok := byName[d[2]]; !ok {
			t.Errorf("%s = %q is declared but absent from AllLeaseNeeds: a scheduler wrapped with no recorded reason", d[1], d[2])
		}
	}
	if len(declared) != len(needs) {
		t.Errorf("%d LeaseName constants declared but AllLeaseNeeds has %d entries", len(declared), len(needs))
	}

	// At least one must be genuinely unsafe at N, otherwise this whole
	// mechanism is uniformity with no correctness behind it and the claim in
	// each Why is untested boilerplate.
	unsafe := 0
	for _, n := range needs {
		if n.UnsafeAtN {
			unsafe++
		}
	}
	if unsafe == 0 {
		t.Error("no leased scheduler is recorded as unsafe at N; at minimum the notification scheduler is")
	}
}

// TestNotificationPassAbortsWhenTheLeaseIsLostMidPass is the same mid-pass
// check at the OTHER call site -- the one that matters most, because this loop
// sends a real email or push per user per app. A lease lost halfway means the
// instance that took it is already sending the same batch, so finishing ours
// is a second copy in a real inbox.
func TestNotificationPassAbortsWhenTheLeaseIsLostMidPass(t *testing.T) {
	account := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: uuid.New(), PartnerAccountID: account.ID, Name: "Real App"}
	users := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()}

	newSched := func(sender *stubSummarySender) *NotificationScheduler {
		s := NewNotificationScheduler(
			sender,
			&stubPrefsRepo{userIDs: users},
			&stubSnapshotRepo{},
			&stubAppRepo{apps: []*entity.App{app}},
			&stubPartnerRepo{account: account},
		)
		s.lastCheckedHour = -1
		return s
	}

	sender := &stubSummarySender{}
	s := newSched(sender)
	s.WithLeaseGate(func() bool { return len(sender.appNames) < 2 })
	s.checkAndSend(context.Background())
	if n := len(sender.appNames); n != 2 {
		t.Fatalf("the pass continued after the lease was lost: sent %d summaries of 5, want 2", n)
	}

	// Negative control: unleased, every user must still be summarised.
	all := &stubSummarySender{}
	newSched(all).checkAndSend(context.Background())
	if n := len(all.appNames); n != len(users) {
		t.Fatalf("an ungated pass skipped users: sent %d of %d", n, len(users))
	}
}

// TestAStandbyNeverRunsWorkOnItsOwnTicker pins the work loop's lease gate.
//
// The work ticker is NOT started and stopped with the lease -- every instance
// ticks, including the standbys -- so the gate inside the work loop is the
// only thing stopping a standby from running the job on its own schedule.
// Removing that gate leaves TestStandbyRunsPromptlyAfterFailover green,
// because there the work interval is 24 hours and the ticker never fires: the
// short interval here is what makes the mutation visible.
func TestAStandbyNeverRunsWorkOnItsOwnTicker(t *testing.T) {
	_, lm := leaseTestRig(t)
	ctx := context.Background()

	var activeRuns, standbyRuns int32
	const ttl = 2 * time.Second // long: this test is about the standby, not failover

	active := NewLeasedScheduler("standby-ticker-test", lm, 20*time.Millisecond, func(context.Context) {
		atomic.AddInt32(&activeRuns, 1)
	}).WithLeaseTTL(ttl)
	standby := NewLeasedScheduler("standby-ticker-test", lm, 20*time.Millisecond, func(context.Context) {
		atomic.AddInt32(&standbyRuns, 1)
	}).WithLeaseTTL(ttl)

	if err := active.Start(ctx); err != nil {
		t.Fatalf("Start(active): %v", err)
	}
	defer active.Stop()
	waitFor(t, 2*time.Second, "the active instance to acquire the lease", active.HoldsLease)

	if err := standby.Start(ctx); err != nil {
		t.Fatalf("Start(standby): %v", err)
	}
	defer standby.Stop()

	// Many work ticks' worth of real time, well inside the lease TTL.
	time.Sleep(400 * time.Millisecond)

	if n := atomic.LoadInt32(&standbyRuns); n != 0 {
		t.Fatalf("the standby ran the job %d times on its own ticker while another instance held the lease", n)
	}
	// Negative control: the holder must have run repeatedly over the same
	// window. A gate that silenced BOTH instances would pass the assertion
	// above and leave the job never running at all.
	if n := atomic.LoadInt32(&activeRuns); n < 2 {
		t.Fatalf("the lease holder ran only %d times over ~20 work intervals; the gate is rejecting everything", n)
	}
}

// TestStandbyTakesOverWhenTheHolderDiesWithoutReleasing is the ungraceful
// half of failover, and the one the TTL actually exists for: a crashed or
// SIGKILLed instance never reaches Stop, so nothing releases its lease and
// the key must simply expire.
//
// TestStandbyRunsPromptlyAfterFailover cannot cover this, because miniredis
// expires keys only on FastForward -- there, the takeover is driven entirely
// by Stop's explicit release. Here the dead holder is a bare lease written
// straight into Redis by a holder that then does nothing at all.
func TestStandbyTakesOverWhenTheHolderDiesWithoutReleasing(t *testing.T) {
	mr, lm := leaseTestRig(t)
	ctx := context.Background()
	const ttl = 400 * time.Millisecond

	// An instance that acquired the lease and then died.
	if acquired, err := lm.AcquireSweepLease(ctx, "crash-test", "dead-instance", ttl); err != nil || !acquired {
		t.Fatalf("seeding the dead holder's lease: acquired=%v err=%v", acquired, err)
	}

	ran := make(chan struct{}, 1)
	standby := NewLeasedScheduler("crash-test", lm, 24*time.Hour, func(context.Context) {
		select {
		case ran <- struct{}{}:
		default:
		}
	}).WithLeaseTTL(ttl)
	if err := standby.Start(ctx); err != nil {
		t.Fatalf("Start(standby): %v", err)
	}
	defer standby.Stop()

	// Before the TTL elapses the standby must stay a standby.
	time.Sleep(100 * time.Millisecond)
	if standby.HoldsLease() {
		t.Fatal("the standby took the lease while the dead holder's lease was still live")
	}

	// Now let it expire.
	mr.FastForward(ttl + 50*time.Millisecond)

	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the standby never took over after the dead holder's lease expired")
	}
	if !standby.HoldsLease() {
		t.Fatal("the standby ran work without recording that it holds the lease")
	}
}

// TestAHolderStandsDownWhenItsRenewalIsRefused pins the other half of the
// renewal loop: noticing a LOSS, not just keeping a win.
//
// A refused renewal means another instance is now the active one. The holder
// must stand down -- clear the flag, stop running on its work ticker, and let
// any pass already in flight abort at its next mid-pass check. Leaving the
// flag set compiles, keeps every other test here green, and produces exactly
// the two-active-instances state the lease exists to prevent.
func TestAHolderStandsDownWhenItsRenewalIsRefused(t *testing.T) {
	mr, lm := leaseTestRig(t)
	ctx := context.Background()

	var runs int32
	l := NewLeasedScheduler("steal-test", lm, 20*time.Millisecond, func(context.Context) {
		atomic.AddInt32(&runs, 1)
	}).WithLeaseTTL(300 * time.Millisecond)
	if err := l.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer l.Stop()
	waitFor(t, 2*time.Second, "the scheduler to acquire its lease", l.HoldsLease)
	waitFor(t, 2*time.Second, "the holder to run work at least once", func() bool {
		return atomic.LoadInt32(&runs) > 0
	})

	// Simulate the lease passing to another instance: the key vanishes (an
	// expiry this holder slept through) and a different holder takes it.
	mr.Del("lg:sweep:lease:steal-test")
	if acquired, err := lm.AcquireSweepLease(ctx, "steal-test", "other-instance", time.Minute); err != nil || !acquired {
		t.Fatalf("seeding the new holder: acquired=%v err=%v", acquired, err)
	}

	waitFor(t, 2*time.Second, "the old holder to notice its renewal was refused", func() bool {
		return !l.HoldsLease()
	})

	// And it must actually stop working, not merely report that it stood down.
	before := atomic.LoadInt32(&runs)
	time.Sleep(200 * time.Millisecond) // ~10 work ticks
	if after := atomic.LoadInt32(&runs); after != before {
		t.Fatalf("the old holder ran %d more passes after losing the lease", after-before)
	}
}

// flakyLeases is a leaseManager whose renewals start failing on command, to
// separate "Redis said no" from "Redis said nothing".
type flakyLeases struct {
	held     atomic.Bool
	failing  atomic.Bool
	refusing atomic.Bool
	renewals int32
}

func (f *flakyLeases) AcquireSweepLease(_ context.Context, _, _ string, _ time.Duration) (bool, error) {
	// Once refusing, the lease belongs to someone else and stays there, so a
	// stood-down holder cannot immediately take it back and mask the test.
	if f.refusing.Load() {
		return false, nil
	}
	if f.held.Swap(true) {
		return false, nil
	}
	return true, nil
}

func (f *flakyLeases) RenewSweepLease(_ context.Context, _, _ string, _ time.Duration) (bool, error) {
	atomic.AddInt32(&f.renewals, 1)
	if f.failing.Load() {
		return false, errors.New("dial tcp: connection refused")
	}
	if f.refusing.Load() {
		return false, nil
	}
	return true, nil
}

func (f *flakyLeases) ReleaseSweepLease(_ context.Context, _, _ string) error {
	f.held.Store(false)
	return nil
}

// TestARenewalERRORKeepsTheLease distinguishes a refusal from a fault.
//
// A refused renewal (ok=false) is evidence that another instance now holds the
// lease, and the holder stands down. An ERROR is not: Redis being unreachable
// says nothing about who holds the key, and if it really is down then nobody
// else can acquire it either. Standing down on a transient error would make
// every Redis blip stop the nightly jobs on the one instance entitled to run
// them, with the next renewal still several attempts away from the TTL.
func TestARenewalERRORKeepsTheLease(t *testing.T) {
	f := &flakyLeases{}
	l := NewLeasedScheduler("error-test", f, 24*time.Hour, func(context.Context) {}).
		WithLeaseTTL(150 * time.Millisecond)
	if err := l.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer l.Stop()

	waitFor(t, 2*time.Second, "the scheduler to acquire its lease", l.HoldsLease)
	f.failing.Store(true)

	// Several renewal intervals of nothing but errors. Asserted on the lease
	// first and the renewal count second, so a holder that stands down fails
	// with the reason rather than with a timeout waiting for renewals it has
	// stopped attempting.
	start := atomic.LoadInt32(&f.renewals)
	time.Sleep(250 * time.Millisecond) // ~5 renewal intervals

	if !l.HoldsLease() {
		t.Fatal("a renewal ERROR was treated as a lost lease; a Redis blip now stops the nightly jobs")
	}
	if n := atomic.LoadInt32(&f.renewals) - start; n < 3 {
		t.Fatalf("only %d renewals were attempted in ~5 renewal intervals; the test window is wrong, not the behaviour", n)
	}

	// Negative control: a REFUSAL through the same fake must still make it
	// stand down -- otherwise this test is satisfied by a scheduler that
	// never lets go of anything, which is the opposite failure.
	f.failing.Store(false)
	f.refusing.Store(true)
	waitFor(t, 2*time.Second, "the holder to stand down on a refused renewal", func() bool {
		return !l.HoldsLease()
	})
}

// TestStopIsSafeWithoutStart covers every scheduler the shutdown drain calls
// Stop on, now that the leased path (ADR-076) drives their work directly and
// never calls Start.
//
// Each variant is a panic or a permanent block, not a wrong value: an
// unguarded close(stopCh) panics on the second call, and `close(stopCh);
// <-doneCh` on a loop that never ran blocks forever -- and the drain has no
// timeout, so that is a hang to SIGKILL. The subtests run under a watchdog so
// a regression fails the test rather than wedging the suite.
func TestStopIsSafeWithoutStart(t *testing.T) {
	cases := map[string]func() interface{ Stop() }{
		"audit_retention": func() interface{ Stop() } { return NewAuditRetentionScheduler(nil) },
		"daily_catchup": func() interface{ Stop() } {
			return NewDailyCatchupScheduler(&stubEnqueuer{}, &stubAppRepo{}, &stubPartnerRepo{}, &fakeRunClaimer{})
		},
		"fx_rate": func() interface{ Stop() } { return NewFXRateScheduler(nil, nil) },
		"notification": func() interface{ Stop() } {
			return NewNotificationScheduler(&stubSummarySender{}, &stubPrefsRepo{}, &stubSnapshotRepo{}, &stubAppRepo{}, &stubPartnerRepo{})
		},
		"sync": func() interface{ Stop() } { return NewSyncScheduler(nil, nil) },
	}

	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			s := build()
			done := make(chan struct{})
			go func() {
				defer close(done)
				s.Stop()
				s.Stop() // twice: the drain is a list, and lists get edited
			}()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("Stop() blocked on a scheduler that was never started; the shutdown drain has no timeout, so this hangs to SIGKILL")
			}
		})
	}
}
