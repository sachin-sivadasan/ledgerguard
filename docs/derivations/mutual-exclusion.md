# Mutual exclusion

Verified against ledgerguard 8c8d51b (2026-12-25).

This chain explains why a sync job for one app, of one type, can never have two
workers running it at once — across one process's goroutines, across two
workers in the same pool, and across two instances of the whole backend. Read
the centrepiece first if you only read one section: it is the question this
document exists to answer.

```
① WANT: a worker does not start a sync for an app+type that another worker is
         already running
        └─ need: a mutex scoped to exactly (appID, syncType), checked and set
                 as one operation so two workers racing the same pair cannot
                 both win
           ⟹ ADD: AcquireLock — Redis SETNX on lockKey(appID, syncType)
                  backend/internal/infrastructure/queue/lock.go:33-35, :50-62
                  called before MarkStarted ("Bug 2 fix: Acquire lock BEFORE
                  MarkStarted to avoid bouncing processing→pending")
                  backend/internal/infrastructure/queue/worker.go:249
                  ⚠ The lock's value is the worker id, not the job id. Nothing
                    in Redis maps a held lock back to the sync_jobs row it
                    belongs to — relevant to ⑥.

② WANT: a worker that crashes while holding the lock does not block every
         future sync for that app+type forever
        └─ need: the lock expires on its own, without anyone having to notice
                 the crash
           ⟹ ADD: lockTTL = 2 hours, passed as the SETNX TTL
                  backend/internal/infrastructure/queue/lock.go:13, :54
                  ⚠ Two hours is a ceiling on how long a crash can block an
                    app's syncs with NOTHING else running — ⑤ and ⑥ exist to
                    reclaim it much sooner when they can tell the holder is
                    actually dead.

③ WANT: a sync that legitimately runs for hours is not interrupted by its own
         lock expiring out from under it
        └─ need: the TTL is extended while work continues, and only by the
                 worker that actually holds it — a dead worker's lock must NOT
                 get a second wind
           ⟹ ADD: ExtendLockIfOwner — Lua GET-compare-PEXPIRE, ticked every
                  lockExtensionInterval (1h) from the heartbeat goroutine
                  backend/internal/infrastructure/queue/lock.go:16, :80-95
                  backend/internal/infrastructure/queue/worker.go:415-419,
                  :444-461 ("Bug 12 fix: Ownership-aware lock extension")
                  ⚠ When the Lua script reports "not extended" — someone else
                    now owns this key — the loop only logs "lock lost: no
                    longer the owner" and fires lockLostHook. It does not stop
                    the job: "fencing is out of scope (spec §5)"
                    (worker.go:450-459). See What this does not include.

④ WANT: a lock whose holder is actually dead is reclaimed sooner than the
         full 2-hour TTL, by exactly one of the workers contending for it
        └─ need: a liveness signal independent of the lock key itself, and a
                 check-then-steal that happens as one operation so two workers
                 cannot both decide the holder is dead and both win the steal
           ⟹ ADD: a heartbeat key (20m TTL, written every 10m) as the liveness
                  oracle, consulted by StealLock — a single Lua script reached
                  only when HasHeartbeat is false
                  backend/internal/infrastructure/queue/lock.go:14-15, :97-114,
                  :202-216
                  backend/internal/infrastructure/queue/worker.go:259-269
                  ("Bug 4 fix: Atomic steal instead of separate
                  release+acquire")
                  ⚠ The FIRST heartbeat is written synchronously, right after
                    AcquireLock succeeds and before the heartbeat goroutine
                    starts (worker.go:281-289) — closing the window where a
                    brand-new holder could be judged dead and stolen from
                    before its own first tick.

⑤ WANT: a worker PROCESS that crashes — not merely one job inside it — has its
         locks reclaimed even though no other worker happens to contend for
         the same (appID, syncType) afterward
        └─ need: something that runs independent of any specific contending
                 worker and proactively re-examines every processing job
           ⟹ ADD: the recovery sweep — RecoverOnStartup at boot, plus a
                  10-minute periodic ticker (recoverStuckJobs)
                  backend/internal/infrastructure/queue/recovery.go:111-260,
                  :293-357
                  ⚠ Two independent sweep entry points means ⑦ has two things
                    to serialize, not one.

⑥ WANT: the sweep must never reclaim a lock whose holder is alive but merely
         slow, or still legitimately within its grace period
        └─ need: the sweep's release is gated on the SAME liveness oracle as
                 ④, checked and released as one atomic operation — not a
                 separate read-then-delete, which leaves a window for the
                 worker to start beating in between
           ⟹ ADD (not built before this plan): ReleaseLockIfNoHeartbeat — Lua
                  EXISTS-then-DEL in one round trip — wrapped by releaseIfDead,
                  which treats a decline OR a failed check as "leave the lock,
                  heartbeat and status completely alone"
                  backend/internal/infrastructure/queue/lock.go:122-153
                  backend/internal/infrastructure/queue/recovery.go:359-391
                  ⚠ Before releaseIfDead existed, the three call sites
                    discarded the release's bool and ran DeleteHeartbeat plus
                    the re-enqueue path unconditionally on a decline — erasing
                    a LIVE job's heartbeat and flipping it back to pending out
                    from under its still-running worker (F:task-3-review-1).
                  ⚠ Residual, parked deliberately (future.md, 2026-12-25):
                    ReleaseLockIfNoHeartbeat checks the heartbeat of the job
                    the sweep is EXAMINING (jobID), then deletes the lock keyed
                    on (appID, syncType) — not the heartbeat of whoever the
                    lock's value says holds it. See the centrepiece and What
                    this does not include.

⑦ WANT: two instances' sweeps — or one instance's two sweep entry points —
         must not run at the same time, because two concurrent sweeps race the
         same ⑥ release and the same pending-job re-enqueue
        └─ need: a mutual-exclusion lease for the SWEEP ITSELF, acquired before
                 any sweep entry point does anything, shared across every
                 entry point rather than one lease per kind of sweep
           ⟹ ADD (not built before this plan): sweepLeaseName — one Redis
                  SETNX lease, acquired via withSweepLease, wrapping
                  RecoverOnStartup, recoverStuckJobs and
                  recoverOrphanedPending alike
                  backend/internal/infrastructure/queue/lock.go:45-47,
                  :155-187
                  backend/internal/infrastructure/queue/recovery.go:19-24,
                  :26-44, :53-78
                  ⚠ A prior version gave the three entry points three
                    independent lease names, which meant "one sweep at a time"
                    was actually "one of each KIND of sweep at a time" — one
                    instance's startup sweep could run concurrently with
                    another's periodic sweep, both re-enqueueing the same
                    pending rows off independent snapshots (Review round 1,
                    Important 1). One shared name closes that.
                  ⚠ sweepLeaseTTL (5 minutes) must outlast any real sweep but
                    stay under the 10-minute periodic interval, so a sweeper
                    that dies mid-sweep does not block the next scheduled run
                    (recovery.go:19-24).

CONSUMER: every sync job processor (full_sync, transaction_sync, event_sync,
status_sync, store_sync, review_sync, snapshot_sync) reaches this chain through
WorkerPool.processJob, which is the one call site that acquires a lock before a
processor runs and releases it after. No processor talks to LockManager
directly.
```

## Can two workers rebuild one app at once?

No, with one caveat that is not about this chain at all.

Within the lock-and-heartbeat machinery (①–⑤), the answer is a clean no, for
every way a second worker could end up trying:

- **Two workers, one process, racing the same queue item.** ① decides it
  before either touches the database — SETNX is atomic, so exactly one
  AcquireLock call wins.
- **A slow-but-alive holder, TTL about to expire.** ③ extends the lock from
  underneath the same job, so a second worker's AcquireLock still fails.
- **A holder that is actually dead, TTL not yet expired.** ④'s StealLock is
  reached only when HasHeartbeat says no, and it is a single Lua script —
  "check current holder, then take over" happens as one Redis operation, so
  two workers racing the steal cannot both win it.
- **A worker process that crashed with no one left contending.** ⑤'s sweep
  finds it; ⑥ makes the sweep's own release atomic and heartbeat-gated, so the
  sweep cannot delete a lock whose holder started beating again in between a
  read and a delete.
- **Two sweeps, same moment, different instances or different entry points on
  one instance.** ⑦ serializes the sweep itself.

Each of these is a *different* race, and each has its own ADD — that is why
the chain has seven steps and not one. Remove any single one and a specific,
nameable scenario starts double-running a rebuild:

- Remove ① (AcquireLock) → every sync races every other sync for that app and
  type, unconditionally.
- Remove ② (lockTTL) → a crashed holder's lock never expires; nothing downstream
  of it (③–⑦) has anything to act on, because there is no window to act in.
- Remove ③ (ExtendLockIfOwner) → any sync running longer than lockTTL loses its
  own lock mid-run, and a second worker then starts a concurrent rebuild of the
  same app while the first is still writing.
- Remove ④ (StealLock / HasHeartbeat) → a genuinely dead holder's lock survives
  the full two hours before anyone can act on it; nothing is double-run, but
  the app goes two hours without syncing for no reason.
- Remove ⑤ (the sweep) → a crashed process's locks sit until TTL with no
  second worker ever contending to trigger ④'s steal (steal only fires when
  something else tries to acquire the same lock) — same two-hour stall as
  above, now with no automatic recovery at all short of a restart.
- Remove ⑥ (ReleaseLockIfNoHeartbeat / releaseIfDead) → the sweep goes back to
  a bare check-then-delete; a worker that starts beating in the gap between the
  sweep's read and its delete loses its lock while still running, and a second
  worker then starts rebuilding the same app concurrently. This is exactly the
  regression F:task-3-review-1 names.
- Remove ⑦ (the sweep lease) → two sweeps — two instances, or one instance's
  startup and periodic sweeps — can both decide the same job is dead and both
  attempt ⑥'s release and re-enqueue at once, which is the double-enqueue Task
  4 step 6 exists to prevent (see `sync-pipeline.md` ⑲'s 2026-12-25 correction).

**The caveat, and it is real:** ⑥'s own hazard line is the one place this
chain does not fully hold. `ReleaseLockIfNoHeartbeat` is correct about the
heartbeat key it checks — but that key belongs to the *job the sweep is
examining*, not necessarily to whoever the lock's value currently names as
holder. If two `sync_jobs` rows ever exist for the same `(appID, syncType)` —
reachable today because `FindActiveByAppIDAndType` is check-then-insert with
no unique index — a sweep examining the stale row's heartbeat can still delete
the lock a different, live row is actually using. Phase 1 narrowed this from
"any sweep can delete any live lock" to "a sweep can do so only while a
duplicate active row exists for that app and type." It did not close it. So
the honest answer to the title question is: not through the lock-and-heartbeat
machinery itself, which is sound — but yes, in the one case where the
precondition (two active rows, one lock key) already holds, which is a data
problem this chain does not prevent.

## Detail

<details><summary>③ — fencing is explicitly out of scope</summary>

`extend()`'s else-branch is a single log line and a hook call, not a
cancellation. The in-code comment is explicit: "do NOT cancel the job here —
fencing is out of scope (spec §5)." A worker that has lost its lock keeps
running its processor to completion, writing to the database the whole time,
with no mechanism that stops it. Whatever new holder wins the lock after a
steal can therefore be writing the same app's ledger concurrently with the
old holder for as long as the old holder's work takes to finish. See What
this does not include.

</details>

<details><summary>⑥ — the duplicate-row precondition</summary>

`FindActiveByAppIDAndType` (`backend/internal/infrastructure/persistence/sync_job_repository.go:84`)
is read-then-decide, not an upsert under a unique constraint. Nothing in the
schema stops a second `sync_jobs` row from being created for an app and type
that already has an active one, if two callers race the creation path itself
(outside this chain — this chain starts once a job already exists and is being
picked up by a worker). When that happens, both rows can be "active" by the
database's own bookkeeping while only one Redis lock key exists for the pair,
and `ReleaseLockIfNoHeartbeat`'s heartbeat check is keyed by job id while its
lock delete is keyed by `(appID, syncType)` — the two grains disagree. Closing
this is not a change at this call site: Redis holds no holder→job mapping to
consult (the lock's value is a worker id, not a job id, per ①'s hazard), so the
real fix is a key redesign — store the job id in the lock value, or key the
heartbeat by the lock instead of the job — which `future.md` explicitly parks
alongside the fencing work in ③, as carrying the same weight.

</details>

<details><summary>⑦ — why one lease name, not three</summary>

The lease existed first as three separate names, one per sweep entry point,
specifically so that `recoverStuckJobs` (holding its own lease) could call
into `recoverOrphanedPending` without deadlocking against itself. That design
had a hole visible only across instances: instance A's `RecoverOnStartup`
and instance B's `recoverStuckJobs` → `recoverOrphanedPending` chain held
*different* lease names, so both could run at once, and both re-enqueue
pending rows off a `queuedJobIDs` snapshot taken before either one enqueues —
exactly the double-enqueue step 6 of the sync-pipeline derivation exists to
prevent. The fix collapses all three sweep entry points onto one lease name
(`sweepLeaseName`), which forces `recoverStuckJobsImpl` to call
`recoverOrphanedPendingImpl` directly rather than through the leased wrapper —
calling the wrapper while already holding the one lease it wants would always
decline.

</details>

## The reusable core = 4 pieces

Strip the project's names off and this is a general pattern for exclusive
ownership of a long-running unit of work across a worker fleet:

1. **A scoped, atomic, self-expiring mutex** (check-and-set with a TTL) keyed
   on whatever "one at a time" actually means for the domain — here
   (appID, syncType), not a global lock and not per-job.
2. **A liveness oracle independent of the mutex**, renewed by the holder on a
   shorter cadence than the mutex's own expiry, so "the mutex is held" and
   "the holder is alive" can disagree and the disagreement is checkable.
3. **An atomic check-and-transfer** gated on that oracle (steal) for the
   common case — a live contender notices a dead holder.
4. **An atomic check-and-release** gated on the same oracle (sweep) for the
   case where nothing is contending — something has to proactively look, and
   its own look-and-act must be exactly as atomic as the holder's
   check-and-set was, or the sweep reintroduces the exact race the mutex was
   built to prevent. Running more than one such sweeper requires serializing
   the sweepers themselves with the same primitive, one level up.

## What this does not include

- **Fencing.** Losing the lock is detected (③'s hazard) and logged, but the
  worker that lost it is never told to stop. It keeps writing until its own
  processor finishes. A design that needed two holders of the same resource to
  never both write — not merely to agree on who owns the lock key — would need
  a fencing token checked at every write, which this system does not have.
  Recorded as explicitly deferred in the worker code itself ("spec §5") and in
  `future.md`.
- **The duplicate-sync_jobs-row residual.** ⑥'s Detail toggle and the
  centrepiece caveat above are the same gap: `ReleaseLockIfNoHeartbeat` keys
  its heartbeat check off the examined job, not off whoever the lock's value
  names as holder, so two active rows on one lock key can still lose the live
  row's lock to a sweep examining the stale one. `future.md` ("Recovery
  releases a lock by the job it names, not by the job that holds it") records
  this as parked deliberately, not closed, and names the fix as a key
  redesign, not a call-site patch.
- **What runs inside the lock.** This chain is silent on whether the sync
  itself is correct, idempotent, or atomic — that is `ledger-rebuild.md`
  (the rebuild's own transaction) and `sync-truthfulness.md` (whether a
  *completed* sync can be trusted). This chain only says at most one worker is
  running it.
- **Crash-restart re-enqueueing, two-pass child recovery, and the pending-jobs
  Redis-flush pass.** Those are `sync-pipeline.md` ⑰–⑳, which this document's
  ⑤–⑦ summarize only as far as the lock-and-heartbeat mechanics they share.
  Read that derivation for what happens to the *job*, not the lock, after a
  crash.
- **Why the lock is scoped to (appID, syncType) rather than per-app or
  global.** That is a design decision made before this chain starts; nothing
  here argues for the scope, only for what keeps it exclusive once chosen.
