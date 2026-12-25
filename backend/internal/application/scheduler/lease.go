package scheduler

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// Lease names for the wrapped schedulers.
//
// Constants rather than string literals at the boot site because the name IS
// the mutual exclusion: two schedulers that share a name silently exclude each
// other (only one of them ever runs), and a name misspelt on one instance
// excludes nothing at all. TestLeaseNamesAreDistinct asserts the first; the
// constants prevent the second.
const (
	LeaseNameNotification   = "scheduler:notification"
	LeaseNameDailyCatchup   = "scheduler:daily_catchup"
	LeaseNameFXRate         = "scheduler:fx_rate"
	LeaseNameAuditRetention = "scheduler:audit_retention"
)

// leaseNeed records, per scheduler, WHY it is behind a lease -- whether it is
// genuinely unsafe at N instances or wrapped for uniformity.
//
// In the code, not a design doc, because the answers differ per scheduler and
// one of them was wrong in the original spec for this work. A reader deciding
// whether a lease failure is an incident needs the per-scheduler answer, and
// AllLeaseNeeds is what the tests iterate so a fifth scheduler cannot be
// wrapped without one.
type leaseNeed struct {
	Name string
	// UnsafeAtN is true when running two of these concurrently produces a
	// WRONG result, as opposed to a wasteful but correct one.
	UnsafeAtN bool
	Why       string
}

// AllLeaseNeeds is the enumeration of leased schedulers.
//
// SyncScheduler is deliberately absent: its Start() unconditionally returns an
// error and run() has no callers, so there is no loop to gate. Wrapping a
// scheduler that never starts would read as coverage it does not have.
func AllLeaseNeeds() []leaseNeed {
	return []leaseNeed{
		{
			Name:      LeaseNameNotification,
			UnsafeAtN: true,
			Why: "The only one unsafe at N by itself. Its 'already handled this hour' state is the " +
				"in-memory lastCheckedHour field and every instance keeps its own copy, so N instances " +
				"send N copies of every daily summary -- N real emails and pushes to a real user. " +
				"The lease closes the CONCURRENT case only, not the HANDOVER case: a new holder starts " +
				"at lastCheckedHour == -1 and runs a pass immediately on acquiring, so a scheduler " +
				"rolled at 09:02 re-sends the 09:00 hour. Closing that needs the durable " +
				"per-user-per-hour marker in sent_notifications (task 5 of this plan), not a lease. " +
				"See future.md, 'The notification lease does not survive a handover'.",
		},
		{
			Name:      LeaseNameDailyCatchup,
			UnsafeAtN: true,
			Why: "The durable watermark in scheduler_runs narrows the window but does not close it: " +
				"LastRunDate and ClaimRun are a read-then-write with no lock between them, so two " +
				"instances passing the read gate together both run the whole per-app sweep. Parked in " +
				"future.md under \"DailyCatchupScheduler's watermark race at N instances (ADR-071)\"; " +
				"the lease is what closes it in practice, and DuplicateActiveJobError absorbs the " +
				"duplicate downstream if it ever happens.",
		},
		{
			Name:      LeaseNameFXRate,
			UnsafeAtN: true,
			Why: "NOT 'safe -- append-only', which is what the original spec for this work claimed. " +
				"fx_rates' primary key is (base, quote, rate_date, observed_at) with observed_at " +
				"DEFAULT NOW(), so two instances inserting the same ECB rate produce two DIFFERENT rows " +
				"and the ON CONFLICT DO NOTHING never fires. Duplicated history, not a no-op.",
		},
		{
			Name:      LeaseNameAuditRetention,
			UnsafeAtN: false,
			Why: "Genuinely idempotent (a DELETE WHERE created_at < cutoff), so wrapped for uniformity " +
				"rather than correctness -- though N concurrent passes are N concurrent large DELETEs " +
				"over the same rows.",
		},
	}
}

// leaseManager is the three LockManager methods a LeasedScheduler needs, as a
// narrow port so the wrapper is testable and the domain of this package does
// not widen. *queue.LockManager satisfies it.
type leaseManager interface {
	AcquireSweepLease(ctx context.Context, name string, holder string, ttl time.Duration) (bool, error)
	RenewSweepLease(ctx context.Context, name, holder string, ttl time.Duration) (bool, error)
	ReleaseSweepLease(ctx context.Context, name, holder string) error
}

// defaultLeaseTTL bounds how long a dead instance's schedulers stay parked
// before a standby takes over, and is therefore the failover time.
//
// It is deliberately NOT derived from the work interval. The schedulers in
// this package tick every 24h (audit retention), 12h (sync), 6h (fx rates)
// and 15m (catch-up, notifications); a TTL proportional to any of those
// gives audit retention a lease measured in days, which is worse failover
// than the `restart: unless-stopped` the compose file already provides. The
// lease's cadence belongs to the lease.
const defaultLeaseTTL = 90 * time.Second

// leaseRenewalDivisor sets the renewal cadence as a fraction of the TTL, so
// two consecutive renewals may fail (a Redis blip, a GC pause) before the
// lease actually lapses.
const leaseRenewalDivisor = 3

// LeasedScheduler runs a scheduler's work on exactly one instance at a time:
// whichever instance holds the named Redis lease does the work, and the rest
// stand by, renewing nothing and running nothing until the holder's lease
// lapses.
//
// It sits INSIDE Role.RunsSchedulers(), not instead of it. The role decides
// whether this process is in the running at all; the lease decides which of
// the N scheduler-role instances is the active one.
//
// Two independent timers, which is the point:
//   - the renewal ticker, on the lease's own cadence (ttl/leaseRenewalDivisor),
//     which both renews a held lease and attempts to acquire one we do not
//     hold;
//   - the work ticker, on the wrapped scheduler's interval, gated on holding
//     the lease.
type LeasedScheduler struct {
	name  string
	locks leaseManager

	ttl           time.Duration
	renewInterval time.Duration
	workInterval  time.Duration

	work func(ctx context.Context)

	// holder is minted afresh on every acquisition, so the compare-and-delete
	// release can only ever match the acquisition that is still live. With a
	// stable per-instance holder, an instance that lost its lease and whose
	// successor happened to be itself would release the NEW lease on
	// shutdown. Same reasoning as RecoveryService.withSweepLease.
	holderMu sync.Mutex
	holder   string

	held atomic.Bool

	// runNow carries "you just acquired the lease; run immediately" from the
	// renewal goroutine to the work goroutine. Buffered 1 and non-blocking on
	// send: a pending run request absorbs a second one rather than stalling
	// the renewal loop, which must never block.
	runNow chan struct{}

	stopOnce  sync.Once
	stopCh    chan struct{}
	renewDone chan struct{}
	workDone  chan struct{}
	started   atomic.Bool
}

// NewLeasedScheduler wraps one pass of work behind the named lease.
//
// work must be ONE pass, not a loop: LeasedScheduler owns the ticker so that
// it can also run a pass the moment it acquires the lease. A wrapped
// scheduler's own Start() must not be called as well.
func NewLeasedScheduler(name string, locks leaseManager, workInterval time.Duration, work func(ctx context.Context)) *LeasedScheduler {
	l := &LeasedScheduler{
		name:         name,
		locks:        locks,
		workInterval: workInterval,
		work:         work,
		runNow:       make(chan struct{}, 1),
		stopCh:       make(chan struct{}),
		renewDone:    make(chan struct{}),
		workDone:     make(chan struct{}),
	}
	return l.WithLeaseTTL(defaultLeaseTTL)
}

// WithLeaseTTL overrides the lease TTL (and with it the renewal cadence).
// Tests shorten it; production uses defaultLeaseTTL.
func (l *LeasedScheduler) WithLeaseTTL(ttl time.Duration) *LeasedScheduler {
	l.ttl = ttl
	l.renewInterval = ttl / leaseRenewalDivisor
	if l.renewInterval <= 0 {
		l.renewInterval = time.Millisecond
	}
	return l
}

// HoldsLease reports whether this instance is currently the active one.
//
// It reads a local flag rather than Redis, because it is called BETWEEN UNITS
// OF WORK inside a pass (see DailyCatchupScheduler's lease gate) and a Redis
// round trip per app would be both slow and a new failure mode. The flag is
// cleared by the renewal goroutine the first time a renewal is refused, so it
// trails the truth by at most one renewal interval -- which is why the TTL is
// a multiple of that interval rather than equal to it.
func (l *LeasedScheduler) HoldsLease() bool { return l.held.Load() }

// Start validates the wiring and launches the renewal and work goroutines.
func (l *LeasedScheduler) Start(ctx context.Context) error {
	if l.locks == nil {
		return fmt.Errorf("leased scheduler %q: no lock manager", l.name)
	}
	if l.work == nil {
		return fmt.Errorf("leased scheduler %q: no work function", l.name)
	}
	if l.workInterval <= 0 {
		return fmt.Errorf("leased scheduler %q: work interval must be positive, got %v", l.name, l.workInterval)
	}
	if !l.started.CompareAndSwap(false, true) {
		return fmt.Errorf("leased scheduler %q: already started", l.name)
	}

	ctx = logging.ContextWithLogger(ctx, logging.FromContext(ctx).With(
		zap.String("scheduler", l.name),
		zap.String("instance_id", instanceID()),
	))

	go l.renewLoop(ctx)
	go l.workLoop(ctx)
	logging.FromContext(ctx).Info("leased scheduler started",
		zap.Duration("work_interval", l.workInterval),
		zap.Duration("lease_ttl", l.ttl),
		zap.Duration("renew_interval", l.renewInterval))
	return nil
}

// Stop halts both goroutines, waits for them, and releases the lease so a
// standby takes over immediately rather than after the TTL. Safe to call more
// than once, and safe to call on a scheduler that never started.
func (l *LeasedScheduler) Stop() {
	if !l.started.Load() {
		return
	}
	l.stopOnce.Do(func() { close(l.stopCh) })
	<-l.renewDone
	<-l.workDone

	if l.held.Load() {
		// A fresh context: the one passed to Start may already be cancelled,
		// and a release that does not happen costs a standby a full TTL.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := l.locks.ReleaseSweepLease(ctx, l.name, l.currentHolder()); err != nil {
			zap.L().Warn("leased scheduler: failed to release lease on shutdown",
				zap.String("scheduler", l.name), zap.Error(err))
		}
		l.held.Store(false)
	}
}

func (l *LeasedScheduler) currentHolder() string {
	l.holderMu.Lock()
	defer l.holderMu.Unlock()
	return l.holder
}

// renewLoop is the ONLY place the lease is acquired or renewed, and it runs on
// the lease's own cadence -- never the work interval. An idle 24-hour
// scheduler keeps its lease; a dead one loses it within a TTL.
func (l *LeasedScheduler) renewLoop(ctx context.Context) {
	defer close(l.renewDone)

	l.renewOrAcquire(ctx)

	ticker := time.NewTicker(l.renewInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.stopCh:
			return
		case <-ticker.C:
			l.renewOrAcquire(ctx)
		}
	}
}

func (l *LeasedScheduler) renewOrAcquire(ctx context.Context) {
	if l.held.Load() {
		renewed, err := l.locks.RenewSweepLease(ctx, l.name, l.currentHolder(), l.ttl)
		if err != nil {
			// Keep the lease for now: a Redis blip is not evidence that
			// someone else took it, and the next renewal gets another
			// chance well before the TTL runs out. Visible, never silent.
			logging.FromContext(ctx).Warn("leased scheduler: lease renewal failed; retrying before the TTL expires", zap.Error(err))
			return
		}
		if renewed {
			return
		}
		l.held.Store(false)
		logging.FromContext(ctx).Warn("leased scheduler: lost the lease; standing by")
		// Fall through and try to reacquire straight away rather than
		// waiting another interval.
	}

	holder := instanceID() + "-" + uuid.NewString()
	acquired, err := l.locks.AcquireSweepLease(ctx, l.name, holder, l.ttl)
	if err != nil {
		logging.FromContext(ctx).Error("leased scheduler: lease acquisition failed", zap.Error(err))
		return
	}
	if !acquired {
		// The normal outcome for every instance but one. Not an error, and
		// not logged per renewal interval either -- that would be a line
		// every 30 seconds on every standby forever.
		return
	}

	l.holderMu.Lock()
	l.holder = holder
	l.holderMu.Unlock()
	l.held.Store(true)
	logging.FromContext(ctx).Info("leased scheduler: acquired the lease; this instance is now the active one")

	// Run immediately. The work ticker is boot-relative, so a standby that
	// takes over at 03:05 would otherwise wait until its OWN next tick --
	// up to a full work interval (24 hours, for audit retention) after the
	// failover it just absorbed.
	select {
	case l.runNow <- struct{}{}:
	default:
	}
}

func (l *LeasedScheduler) workLoop(ctx context.Context) {
	defer close(l.workDone)

	ticker := time.NewTicker(l.workInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.stopCh:
			return
		case <-l.runNow:
			l.runPass(ctx)
		case <-ticker.C:
			// Standbys tick too (the ticker is not stopped and started with
			// the lease); the gate is what keeps them silent.
			if l.held.Load() {
				l.runPass(ctx)
			}
		}
	}
}

// runPass performs one pass with per-pass panic recovery.
//
// Per-pass, NOT one defer at the top of workLoop: a recover there returns
// from workLoop and silently ends the schedule after the first bad pass,
// while the lease keeps being renewed -- a process that holds the right to
// run the job and never runs it, which is strictly worse than crashing.
func (l *LeasedScheduler) runPass(ctx context.Context) {
	defer logging.Recover(ctx, "leased-scheduler-"+l.name)
	// Redundant with the workLoop ticker's gate TODAY, and deliberately kept.
	// runPass has two callers and only one of them is gated: the runNow path
	// is ungated here because it is only ever pushed immediately after a
	// successful acquire. The day anything else pushes runNow -- an admin
	// trigger, a retry, a test hook -- this check is the only thing standing
	// between that signal and a pass run without the lease.
	//
	// Honest about the cost: removing EITHER check alone leaves the whole
	// suite green, because the two are behaviourally equivalent while runNow
	// has exactly one producer. Only removing both is detectable
	// (TestAStandbyNeverRunsWorkOnItsOwnTicker). A refactor that deletes just
	// this one is therefore invisible to the tests -- see verification.md.
	if !l.held.Load() {
		return
	}
	l.work(ctx)
}

// instanceID identifies this process in lease holders and logs. The hostname
// is the container id under Docker Compose, which is what distinguishes two
// replicas of the same service.
func instanceID() string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "unknown-host"
}
