# Mutual exclusion

Verified against ledgerguard a795092 (2026-12-25); corrected after a fresh-reader
review (round 1) found the chain verified `processJob`'s exclusivity and then
claimed rebuilding itself was exclusive, without enumerating the other writers of
the thing being protected. All nine findings from that review are folded in below
as dated corrections; three code-level defects (D3, D1, D2 in the review) are also
recorded in `future.md` under "Found by the mutual-exclusion derivation review,
2026-12-25".

**Re-verified 2026-12-25 (doc wave, PR #183)** against the 11-commit fix wave
ending at `7d0aa7c`. Every `file:line` citation below was re-resolved against
HEAD — the fix wave's refactors (`QueueOwnsSync` becoming a required
constructor argument, `ReleaseLockIfNoHeartbeat` being renamed to
`ReleaseLockIfJobDead` and gaining an ownership check, `HasHeartbeat`'s error
no longer being discarded, the sweep lease holder no longer being the bare
hostname) moved nearly every line number in this file and closed D1 outright.
Corrections are folded in at point of use rather than rewriting the narrative
silently, per this document's own established practice.

This chain explains why a sync job for one app, of one type, can never have two
*queue workers* running it at once — across one process's goroutines, across two
workers in the same pool, and across two instances of the whole backend. Read the
centrepiece first if you only read one section: it is the question this document
exists to answer, and the answer has a large asterisk this round of review put
there.

```
① WANT: a worker does not start a sync job for an app+type that another worker
         is already running
        └─ need: a mutex scoped to exactly (appID, syncType), checked and set
                 as one operation so two workers racing the same pair cannot
                 both win
           ⟹ ADD: AcquireLock — Redis SETNX on lockKey(appID, syncType)
                  backend/internal/infrastructure/queue/lock.go:36-38
                  (lockKey), :52-65 (AcquireLock) — corrected 2026-12-25,
                  doc wave: was :33-35 (NewLockManager, wrong function),
                  :50-62
                  called before MarkStarted ("Bug 2 fix: Acquire lock BEFORE
                  MarkStarted to avoid bouncing processing→pending")
                  backend/internal/infrastructure/queue/worker.go:249
                  ⚠ The lock's value is the worker id, not the job id. Nothing
                    in Redis maps a held lock back to the sync_jobs row it
                    belongs to — relevant to ⑤ and ⑦.
                  ⚠ Corrected 2026-12-25 (review round 1, D3 — the worst
                    finding): this step, and every step after it, guards ONLY
                    callers that reach RebuildFromTransactions through
                    WorkerPool.processJob. SyncService.SyncApp — reached from
                    POST /api/v1/sync/{appID}
                    (backend/internal/interfaces/http/router/router.go:577) —
                    calls RebuildFromTransactions with zero presence in this
                    chain: SyncService has no lock manager at all.
                    Corrected again 2026-12-25 (doc wave, PR #183): the
                    handler is built unconditionally — gated only on its own
                    repository dependencies being non-nil, never on
                    cfg.Queue.Enabled — by handler.NewSyncHandler
                    (backend/cmd/server/main.go:355-356); there is no
                    "if !cfg.Queue.Enabled block directly beneath it" at that
                    call site (an earlier draft of this correction invented
                    one). cfg.Queue.Enabled is instead passed IN, as the
                    required handler.QueueOwnsSync argument
                    (backend/internal/interfaces/http/handler/sync.go:41,
                    :47), which the handler uses to refuse with 409 at
                    request time (ADR-073; see the centrepiece below) — a
                    runtime refusal inside the handler, not a construction-
                    time conditional. DemoService's seed path
                    (backend/internal/application/service/demo_service.go:160)
                    is a second unlocked caller. Neither this step's
                    AcquireLock nor any step below it runs for either. See
                    the centrepiece.

② WANT: two workers in different containers must not have their compare-and-
         delete operations match each other's worker id, which would let one
         instance's lock renewal or cleanup act on a DIFFERENT instance's lock
        └─ need: a worker id that is unique per OS process, not merely per
                 pool position
           ⟹ ADD (new in this plan, 2026-12-25, commit 2ef38bd): instanceID()
                  — hostname, UUID fallback on error — prefixed onto every
                  worker id by workerIDsFor
                  backend/internal/infrastructure/queue/worker.go:22-43,
                  :97-109 (corrected 2026-12-25, doc wave: was :98-108)
                  ⚠ Before this, two Compose replicas of the same pool each
                    produced a worker literally named "pool-worker-0". A
                    steal's compare-and-delete could then match the OTHER
                    instance's own id string: the stale holder's heartbeat/
                    lock-extension goroutine kept renewing using the same id
                    the new holder was using, so its renewal looked like a
                    legitimate extension of its own lock, and it could delete
                    the new holder's lock on cleanup — reopening the job for a
                    third, uncoordinated pickup. ④'s ExtendLockIfOwner, ⑤'s
                    StealLock and ReleaseLockIfOwner (lock.go:67-81; called by
                    releaseOwnedLock, worker.go:528-545, on every normal and
                    panicked job teardown via cleanup(), worker.go:549) are
                    correct ownership checks only because this step makes
                    "ownership" mean something across instances. Corrected
                    2026-12-25 (doc wave): the previous citation
                    (lock.go:64-78, worker.go:299/:480) resolved to the wrong
                    constructs after the fix wave moved these lines — :299
                    now lands on an unrelated zap.String field and :480 on a
                    closing brace.
                  ⚠ Corrected 2026-12-25 (review round 2, N1+N2): an earlier
                    version credited ① here instead of ReleaseLockIfOwner. ①
                    (AcquireLock) is a plain SETNX with no ownership check to
                    protect — nothing else can hold the key yet when it runs,
                    so it does not depend on this step. ReleaseLockIfOwner —
                    the most frequently executed owner-compare in the system,
                    run on every clean and panicked job exit — was omitted
                    entirely. ⑦'s ReleaseLockIfNoHeartbeat was never on this
                    list and still is not: it compares no owner at all. See
                    the centrepiece for the same correction there.

③ WANT: a worker that crashes while holding the lock does not block every
         future sync for that app+type forever
        └─ need: the lock expires on its own, without anyone having to notice
                 the crash
           ⟹ ADD: lockTTL = 2 hours, passed as the SETNX TTL
                  backend/internal/infrastructure/queue/lock.go:13, :54
                  ⚠ Corrected 2026-12-25 (review round 1, D4): an earlier
                    draft said the sweep (⑥/⑦) "exists to reclaim it much
                    sooner." That is true of ⑤'s steal (triggered by
                    contention, no age gate) and of the BOOT sweep (no age
                    gate either) — but NOT of the periodic sweep, which only
                    examines a processing job once its own age already
                    exceeds this same lockTTL (recovery.go:432, corrected
                    2026-12-25 doc wave — was :319, which is
                    recoverOrphanedPendingImpl's unrelated queuedJobIDs error
                    check). The periodic
                    sweep reclaims nothing sooner than the ceiling this step
                    sets; it is a second expiry check on the same clock, not
                    an earlier one. `future.md`'s "Faster periodic recovery"
                    entry already parks narrowing this to heartbeatTTL (20m).
                    See What this does not include.

④ WANT: a sync that legitimately runs for hours is not interrupted by its own
         lock expiring out from under it
        └─ need: the TTL is extended while work continues, and only by the
                 worker that actually holds it — a dead worker's lock must NOT
                 get a second wind
           ⟹ ADD: ExtendLockIfOwner — Lua GET-compare-PEXPIRE, ticked every
                  lockExtensionInterval (1h) from the heartbeat goroutine
                  backend/internal/infrastructure/queue/lock.go:16, :83-98
                  backend/internal/infrastructure/queue/worker.go:481-498
                  ("Bug 12 fix: Ownership-aware lock extension", call at
                  :484) — corrected 2026-12-25 (doc wave): the earlier
                  citation (lock.go:80-95, worker.go:415-419/:444-461) had
                  moved onto a re-enqueue error log
                  ⚠ When the Lua script reports "not extended" — someone else
                    now owns this key — the loop only logs "lock lost: no
                    longer the owner" and fires lockLostHook. It does not stop
                    the job: "fencing is out of scope (spec §5)"
                    (worker.go:492, corrected 2026-12-25 doc wave — was
                    :450-459, now a closing brace). Same unfenced shape one
                    level up at ⑧. See What this does not include.

⑤ WANT: a lock whose holder is actually dead is reclaimed sooner than the
         full 2-hour TTL, by exactly one of the workers contending for it
        └─ need: a liveness signal independent of the lock key itself, and a
                 check-then-steal that happens as one operation so two workers
                 cannot both decide the holder is dead and both win the steal
           ⟹ ADD: a heartbeat key (20m TTL, written every 10m) as the liveness
                  oracle, consulted before StealLock — a single Lua script
                  that performs the actual ownership transfer atomically
                  backend/internal/infrastructure/queue/lock.go:17-18
                  (heartbeatTTL/heartbeatInterval), :40-42 (heartbeatKey),
                  :232-240 (HasHeartbeat), :100-117 (StealLock)
                  backend/internal/infrastructure/queue/worker.go:259-292
                  ("Bug 4 fix: Atomic steal instead of separate
                  release+acquire") — corrected 2026-12-25 (doc wave): the
                  earlier ranges (lock.go:14-15/:97-114/:202-216,
                  worker.go:259-269) had drifted; :14-15 now a blank line.
                  ⚠ The FIRST heartbeat is written synchronously, right after
                    AcquireLock succeeds and before the heartbeat goroutine
                    starts (worker.go:297-303, corrected 2026-12-25 doc wave —
                    was :281-289) — closing the window where a
                    brand-new holder could be judged dead and stolen from
                    before its own first tick.
                  ⚠ **Fixed 2026-12-25, commit `9fee5bd` ("do not steal a sync
                    lock when HasHeartbeat errors") — superseding the D1
                    correction below rather than replacing it, per this
                    document's practice of dated corrections over silent
                    rewrites.** `HasHeartbeat` is now called as
                    `hasHB, err := wp.lockManager.HasHeartbeat(...)`
                    (worker.go:272), and a non-nil `err` logs
                    "could not determine existing holder's heartbeat; assuming
                    alive and not stealing" and skips the steal entirely
                    (worker.go:272-282) — the same fail-closed policy ⑦'s
                    `releaseIfDead` already used. `TestWorkerSteal_HasHeartbeatErrorDoesNotSteal`
                    pins it. The two paragraphs immediately below describe the
                    bug this fix closed; they are kept, dated, rather than
                    deleted, because this document's practice is to show what
                    was built, including what it used to get wrong.
                  ⚠ Corrected 2026-12-25 (review round 1, D1 — narrowed in
                    review round 2, N4: the earlier correction over-corrected
                    and deleted a true claim along with the false one; closed
                    outright as of the fix above).
                    HasHeartbeat (worker.go:272) and StealLock (worker.go:281)
                    are two SEPARATE Redis round trips, so this is not one
                    atomic check-then-steal — but the second half, StealLock
                    itself, genuinely IS atomic against a competing steal: two
                    workers racing the SAME StealLock call cannot both win,
                    because the Lua script compares against the OLD holder's
                    id, and whichever caller's script runs second finds the
                    key already rewritten to the first caller's new holder id
                    and declines. What used to be not atomic, and not even
                    checked for its own error, was the liveness read IN FRONT
                    of it: `hasHB, _ :=` DISCARDED HasHeartbeat's error — a
                    Redis failure read as "no heartbeat," so the steal
                    proceeded against a holder that may have been perfectly
                    alive. Contrast ⑦'s releaseIfDead (recovery.go:479-521),
                    whose fail-closed branch (recovery.go:504-510, err != nil
                    → return false) treats the identical class of failure as
                    "leave everything alone" — corrected 2026-12-25 (review
                    round 2, N3): an earlier draft cited recovery.go:319-322
                    for this, which is recoverOrphanedPendingImpl's own
                    queuedJobIDs error check, not releaseIfDead; right
                    behaviour, wrong function (and wrong function again after
                    the fix wave moved recoverStuckJobsImpl's own HasHeartbeat
                    pre-check, the thing N3 actually meant, to
                    recovery.go:433-440). One liveness oracle, now consulted
                    with the SAME fail-closed policy on both code paths — no
                    duplicate sync_jobs row and no race window were required
                    for this one while it was open; a single failed Heartbeat
                    write or Redis blip was enough, combined with ④'s lack of
                    fencing.
                  ⚠ Corrected 2026-12-25 (review round 1, D2 — the grain
                    mismatch is worse here than at ⑦, and now worse in a new
                    way: ⑦'s half of it is fixed and this one is not).
                    worker.go:261-283 reads the lock holder (a worker id),
                    then FindActiveByAppIDAndType (the newest active row for
                    the app+type), then THAT row's heartbeat — never checking
                    the row belongs to the holder being stolen from. This was
                    the same (appID,syncType)-vs-job-id grain mismatch parked
                    for ⑦'s ReleaseLockIfNoHeartbeat, but worse in effect: the
                    sweep deletes a lock and re-enqueues, while the steal
                    hands the lock to a worker that starts the processor
                    IMMEDIATELY. "Phase 1 narrowed this to a sweep while a
                    duplicate row exists" was too kind — the steal path was
                    never narrowed and was never named until this review.
                    **Corrected again 2026-12-25 (doc wave, commit `7d0aa7c`,
                    "recovery proves it owns a lock before deleting it"):
                    ⑦'s half of this mismatch is now closed, not merely
                    parked — `ReleaseLockIfNoHeartbeat` was renamed
                    `ReleaseLockIfJobDead` (lock.go:160) and now takes
                    `workerID` and compares it against the lock's current
                    value (`GET(KEYS[1]) == ARGV[1]`, lock.go:167) before
                    deleting, so the sweep can no longer delete a DIFFERENT
                    job's live lock for the same (appID, syncType). This
                    step's own mismatch — the steal never checks
                    `existingJob.WorkerID == existingHolder` before stealing —
                    is untouched by that fix and remains D2, open, worse than
                    ever: it is now the ONLY place in this chain with this
                    grain mismatch, not merely the worse of two.** See ⑦'s
                    correction and the centrepiece for the same point.

⑥ WANT: a worker PROCESS that crashes — not merely one job inside it — has its
         locks reclaimed even though no other worker happens to contend for
         the same (appID, syncType) afterward
        └─ need: something that runs independent of any specific contending
                 worker and proactively re-examines every processing job
           ⟹ ADD: the recovery sweep — RecoverOnStartup at boot (no age gate),
                  plus a 10-minute periodic ticker, recoverStuckJobs (age-
                  gated at lockTTL — see ③'s correction)
                  backend/internal/infrastructure/queue/recovery.go:111-260,
                  :293-357
                  ⚠ Corrected 2026-12-25 (review round 1, D5): an earlier
                    draft said this step has two live entry points while ⑧
                    named three. There really are two:
                    recoverOrphanedPending — the leased wrapper around
                    recoverOrphanedPendingImpl — has NO production caller.
                    Task 4's lease collapse made recoverStuckJobsImpl call
                    recoverOrphanedPendingImpl directly (recovery.go:411-415,
                    corrected 2026-12-25 doc wave — was :298-302, which now
                    lands on an unrelated `zap.Int("alive", ...)` log field),
                    because calling the leased wrapper from inside a function
                    already holding that same lease would always decline.
                    recoverOrphanedPending is reached only by its own tests
                    (commit 178b3ee). ⑧'s lease is shared by exactly two live
                    entry points: RecoverOnStartup and recoverStuckJobs.

⑦ WANT: the sweep must never reclaim a lock whose holder is alive, checked and
         released as one atomic operation rather than a separate read-then-
         delete that leaves a window for the worker to start beating in
         between
        └─ need: the sweep's release is gated on the SAME liveness oracle as
                 ⑤, atomically
           ⟹ ADD: ReleaseLockIfJobDead (renamed 2026-12-25, commit `7d0aa7c`
                  — was ReleaseLockIfNoHeartbeat; every mention of the old
                  name below is corrected, not deleted) — Lua
                  EXISTS-then-GET-compare-then-DEL in one round trip —
                  wrapped by releaseIfDead, which treats a decline OR a
                  failed check as "leave the lock, heartbeat and status
                  completely alone" (the fail-CLOSED counterpart to ⑤'s
                  former fail-open bug, now fixed — see ⑤'s correction)
                  backend/internal/infrastructure/queue/lock.go:125-177
                  (corrected 2026-12-25 doc wave — was :122-153)
                  backend/internal/infrastructure/queue/recovery.go:479-521
                  (corrected 2026-12-25 doc wave — was :359-391, which is
                  RecoverOnStartup's tail, not releaseIfDead)
                  ⚠ Corrected 2026-12-25 (review round 1, D6): an earlier
                    draft's WANT line also promised this step would not
                    reclaim a job "still legitimately within its grace
                    period." It does not implement that — recoveryGracePeriod
                    (2 minutes) is checked only inside recoverStuckJobsImpl
                    (recovery.go:17, :427, corrected 2026-12-25 doc wave — was
                    :314, which is recoverOrphanedPendingImpl's queued-items
                    comment), BEFORE this ADD is ever reached, and is a
                    property of ⑥'s periodic entry point, not of
                    ReleaseLockIfJobDead itself. RecoverOnStartup has no
                    grace check at all — a job started one second before a
                    restart has no heartbeat yet and is indistinguishable
                    from a dead one. The grace period is real but belongs to
                    ⑥, not to this step's ADD.
                  ⚠ Before releaseIfDead existed, the three call sites
                    discarded the release's bool and ran DeleteHeartbeat plus
                    the re-enqueue path unconditionally on a decline — erasing
                    a LIVE job's heartbeat and flipping it back to pending out
                    from under its still-running worker (F:task-3-review-1).
                  ⚠ **Residual CLOSED 2026-12-25 (doc wave, commit `7d0aa7c`,
                    "recovery proves it owns a lock before deleting it") —
                    was parked deliberately in `future.md`, now fixed, not
                    merely narrowed.** `ReleaseLockIfJobDead` used to check
                    only the heartbeat of the job the sweep is EXAMINING
                    (jobID), then delete the lock keyed on (appID, syncType)
                    unconditionally — never the heartbeat of whoever the
                    lock's value actually says holds it. It now also takes
                    the examined job's `workerID` and compares it against the
                    lock's current value before deleting (lock.go:167,
                    `GET(KEYS[1]) == ARGV[1]`) — so a DIFFERENT job that has
                    since taken the (appID, syncType) lock is no longer
                    deletable by a sweep still looking at the old job's row.
                    `workerID == ""` (a job that never reached MarkStarted)
                    deliberately deletes nothing (lock.go:142-146,
                    recovery.go:492-502) rather than guess. See the
                    centrepiece and What this does not include for the one
                    place this mismatch still lives: ⑤'s steal, which this
                    fix did not touch and which is now the only one of the
                    two with this grain mismatch open.

⑧ WANT: two instances' sweeps — or one instance's two live sweep entry points
         (⑥) — must not run at the same time, because two concurrent sweeps
         race the same ⑦ release and the same pending-job re-enqueue
        └─ need: a mutual-exclusion lease for the SWEEP ITSELF, acquired
                 before any sweep entry point does anything, shared across
                 both live entry points rather than one lease per kind of
                 sweep
           ⟹ ADD (new in this plan, 2026-12-25): sweepLeaseName — one Redis
                  SETNX lease, acquired via withSweepLease, wrapping
                  RecoverOnStartup and recoverStuckJobs (see ⑥'s correction on
                  the entry-point count)
                  backend/internal/infrastructure/queue/lock.go:48-50
                  (corrected 2026-12-25 doc wave — was :45-47, which is
                  cancelKey, not sweepLeaseKey), :184-211 (was :155-187)
                  backend/internal/infrastructure/queue/recovery.go:19-24,
                  :26-44, :55-89 (was :53-78)
                  ⚠ A prior version gave the entry points independent lease
                    names, which meant "one sweep at a time" was actually
                    "one of each KIND of sweep at a time" — one instance's
                    startup sweep could run concurrently with another's
                    periodic sweep, both re-enqueueing the same pending rows
                    off independent snapshots (Review round 1, Important 1 —
                    the pre-existing implementation review, not this
                    document's review).
                  ⚠ sweepLeaseTTL (5 minutes) must outlast any real sweep but
                    stay under the 10-minute periodic interval, so a sweeper
                    that dies mid-sweep does not block the next scheduled run
                    (recovery.go:19-24).
                  ⚠ Corrected 2026-12-25 (review round 1, D7): this is a
                    LEASE, not a mutex — the same unfenced shape as ④'s lock,
                    one level up. A sweep that runs longer than sweepLeaseTTL
                    loses the lease silently, is never told, and its deferred
                    ReleaseSweepLease then no-ops (the compare fails) against
                    whichever instance now holds it. Nothing stops that sweep
                    from continuing its own work regardless.

CONSUMER: every sync job processor (full_sync, transaction_sync, event_sync,
status_sync, store_sync, review_sync, snapshot_sync) reaches this chain through
WorkerPool.processJob, which is the one call site that acquires or releases a
lock before and after a processor runs. Corrected 2026-12-25 (review round 1,
D9): an earlier version claimed no processor talks to LockManager directly —
false. All seven call LockManager.CheckCancelled (which wraps IsCancelled and
is the actual call processors make — corrected 2026-12-25, doc wave; an
earlier draft named IsCancelled directly here, and see also ⑦'s Detail for
why the wrapper, not the raw call, exists), on a third key (the
per-job cancellation flag, lock.go:44-46 (cancelKey; was :41-43, which is
heartbeatKey), :253-261 (IsCancelled; was :223-237)) that this chain does not
otherwise mention. The true claim is narrower: no processor itself ACQUIRES or
RELEASES the (appID, syncType) lock this chain is about.
```

## Can two workers rebuild one app at once?

Yes — unconditionally, through a path this chain does not touch at all; and,
separately, through a real bug in the path it does touch.

> The two subsections immediately below (the unguarded route, and D1+D2 on
> the guarded route) are kept as the dated snapshot they were when written —
> review round 2, before Task 12 and before this doc wave's fix-wave
> re-verification. Both routes are now narrower than described here: the
> unguarded route is fixed (see "Corrected 2026-12-25 (Task 12...)" below),
> and D1 is fixed (see ⑤'s correction above). Read this snapshot for the
> reasoning; read the corrections after it for the current state.

**The unguarded route (①'s correction, D3).** `POST /api/v1/sync/{appID}`
(`router.go:577`) reaches `SyncHandler.SyncApp` → `SyncService.SyncApp` →
`RebuildFromTransactions`, synchronously, and `SyncService` holds no
`LockManager` reference anywhere — `grep -c 'lockManager\|LockManager\|AcquireLock'`
over `sync_service.go` returns 0. The handler is built **unconditionally** —
gated only on its own repository dependencies, never on `cfg.Queue.Enabled` —
by `handler.NewSyncHandler` at `main.go:355-356` (corrected 2026-12-25, doc
wave: was "wired unconditionally at `main.go:328`, outside the
`if !cfg.Queue.Enabled` block directly beneath it (`main.go:331-337`)" — no
such block exists at that call site; `cfg.Queue.Enabled` is instead passed
IN as the required `handler.QueueOwnsSync` constructor argument). Two
concurrent POSTs to the same `appID` — or one POST racing a queued
`transaction_sync` for that app — rebuild the ledger concurrently. No lock
contention, no heartbeat race, no duplicate row: **no precondition at all.**
This is true at a single instance; it needed none of phase 1's multi-instance
work to exist.

The project has already written down that `SyncService` is unsafe for this:
Task 8 made `SyncScheduler.Start` refuse to run it, verbatim:

```
refusing to start sync scheduler: set QUEUE_ENABLED=true (default) or accept
the risk — SyncService has no mutual exclusion for multi-instance use
```

(`sync_scheduler.go:58`, the `fmt.Errorf` call — corrected 2026-12-25, doc
wave: was `:48`, which is the doc comment above the function, not the
string literal). The scheduler that called `SyncService` on a timer
was guarded into refusing to start. The HTTP route that calls the exact same
`SyncService.SyncApp` on every request was not touched. `demo_service.go:160`
(corrected 2026-12-25, doc wave: was `:144`, a blank comment line) is a
fourth caller with the same exposure, lower stakes. Whether to guard the
route — reject it when queue mode is on, route it through the queue instead,
or something else — is a decision for whoever owns this plan next; this
document's job is only to say the path is live and unguarded today.

**The guarded route is not as clean as it looks (⑤'s corrections, D1 + D2).**
Even restricting the question to jobs that go through `processJob`, the steal
at ⑤ is two operations, not one — `HasHeartbeat` then `StealLock` — and only
the second is where "atomic" actually applies. That second half genuinely IS
clean: two workers racing the SAME `StealLock` call cannot both win it,
because the Lua script's compare is against the OLD holder's id, and
whichever caller's script runs second finds the key already rewritten to the
first caller's new holder id and declines. **At the time this paragraph was
written**, what was not atomic, and not even checked for its own error, was
the liveness read in front of it: `HasHeartbeat`'s error was discarded, so it
failed OPEN (a Redis hiccup read as "dead," and the steal proceeded against a
live holder with no duplicate row or other precondition needed) — while ⑦'s
`releaseIfDead` failed CLOSED on the identical class of error. **This half
(D1) is fixed as of commit `9fee5bd` — see ⑤'s correction above; this
paragraph is kept as the dated record of the bug, not the current state.**
Layered on top, the steal also shared ⑦'s job-grain-vs-lock-grain mismatch
(checks the newest active row's heartbeat, not the actual holder's) — and
there it was worse, because the steal hands the lock to a worker that starts
running immediately, where the sweep only deletes and re-enqueues. **This
half (D2) is NOT fixed, and ⑦'s fix (commit `7d0aa7c`) makes it worse by
comparison: ⑦ no longer has this mismatch at all, so the steal is now the
only place in this chain where it survives** (corrected 2026-12-25, doc
wave). (Corrected 2026-12-25, review round 2, N4: an earlier correction
of this paragraph deleted the true half of the original "clean no" claim —
the ownership TRANSFER's atomicity — along with the false half. Removing a
verified-true claim because it sat next to a false one trades one inaccuracy
for another; see ⑤'s own hazard line above for the same fix.)

**What the remaining machinery still gets right.** Once a lock is correctly
held, ②'s instance-unique worker ids make ④'s ownership-checked extension and
`ReleaseLockIfOwner`'s ownership-checked release — defined `lock.go:67-81`
(corrected 2026-12-25, doc wave: was `:64-78`, which is `ReleaseLockIfOwner`
only — right function, range off by three), called from `releaseOwnedLock`
(`worker.go:528-545`), itself called from `cleanup()` (`worker.go:549`) on
every normal (`worker.go:426`) and panicked (`worker.go:245`) job teardown —
corrected 2026-12-25, doc wave: was `worker.go:299`, `:480`, which now land
on a `zap.String` log field and a closing brace — mean
what they say across container boundaries, and ⑥+⑧ reclaim a genuinely
crashed process's lock without two sweeps trampling each other. (Corrected
2026-12-25, review round 2, N1+N2: an earlier version credited this to "⑦'s
ownership-checked release" and never named `ReleaseLockIfOwner` at all. ⑦ is
`ReleaseLockIfJobDead` (renamed 2026-12-25 from `ReleaseLockIfNoHeartbeat`,
commit `7d0aa7c`), which as of that rename also compares an owner — see ⑦'s
correction — but is still not the frequently-executed owner-compare release
this paragraph means: that is `ReleaseLockIfOwner`, is not a numbered step in
this chain, and is the most frequently executed owner-compare in the
system.) Each of these is a different race,
and each has its own ADD — that is why the chain has eight steps and not
one. Remove any one of ①, ②, ③, ④, ⑥, ⑦ or ⑧ and a specific, nameable
scenario starts double-running a rebuild *within the queue path* (⑤ is left
out of this list on purpose: it already has two live defects above, so
"remove it" would not isolate one clean new failure the way it does for the
others):

- Remove ① (AcquireLock) → every sync races every other sync for that app and
  type, unconditionally — nothing downstream of this step has anything to
  coordinate. (Corrected 2026-12-25, review round 2, N4: an earlier version
  of this list omitted ① entirely, leaving the chain's foundational ADD with
  no answer to the question the README says a derivation exists to answer.)
- Remove ② (instance-unique worker ids) → two containers' workers collide on
  the same id string; a steal or cleanup by one can silently act on the
  other's lock.
- Remove ③ (lockTTL) → a crashed holder's lock never expires; nothing
  downstream has anything to act on.
- Remove ④ (ExtendLockIfOwner) → any sync longer than lockTTL loses its own
  lock mid-run, and a second worker starts a concurrent rebuild of the same
  app while the first is still writing.
- Remove ⑥ (the sweep) → a crashed process's locks sit until TTL with no
  automatic recovery short of a restart (no scenario where this directly
  causes a double-rebuild, since nothing else is contending — but it removes
  the only non-contention path to reclaiming a dead holder's lock at all).
- Remove ⑦ (ReleaseLockIfJobDead / releaseIfDead — ReleaseLockIfNoHeartbeat
  before the 2026-12-25 rename) → the sweep goes back to
  a bare check-then-delete; a worker that starts beating in the gap between
  the sweep's read and its delete loses its lock while still running, and a
  second worker then starts rebuilding the same app concurrently
  (F:task-3-review-1).
- Remove ⑧ (the sweep lease) → two sweeps — two instances, or (before this
  plan collapsed the lease names) two of this instance's own entry points —
  can both decide the same job is dead and both attempt ⑦'s release and
  re-enqueue at once (`sync-pipeline.md` ⑲'s 2026-12-25 correction).

So the honest answer, as of this round: within the queue, the machinery is
close but has two live bugs (D1, D2) layered on one real,
narrower-than-claimed residual (duplicate `sync_jobs` rows); outside the
queue, the question does not even arise because nothing checks.

**Corrected 2026-12-25 (Task 12, re-derived after closing the unguarded
route).** The paragraph above is no longer the current answer — re-deriving
it rather than silently rewriting it, per this document's own practice.

The unguarded route is fixed. `SyncHandler.SyncApp` and `SyncAllApps` now
refuse with 409 whenever `cfg.Queue.Enabled` is true, via a `queueEnabled`
flag set from the same config the scheduler already checks (ADR-073;
`internal/interfaces/http/handler/sync.go`,
`internal/interfaces/http/router/unlocked_rebuild_test.go`). With the queue
off, the guard does not fire — there is no `/enqueue` alternative and
`SyncScheduler` already refuses to boot in that configuration, so the route
keeps working as the only sync path that exists; both directions are
pinned by tests. `demo_service.go:160` (corrected 2026-12-25, doc wave: was
`:144`, a blank comment line), the fourth caller flagged above,
was traced rather than guessed and does not need the same guard:
`DemoService.Enable` creates its app row with `entity.NewApp`, which
assigns a fresh `uuid.New()` ID on every call, so two concurrent
`POST /api/v1/demo` requests for one partner account rebuild two different
appIDs, never the same one. (It can still leave an account with two demo
apps — a bookkeeping duplicate, not a ledger race; see `future.md`.)

**The honest new answer is not a clean "no."** D1 — `HasHeartbeat`'s
discarded error, fail-open against a live holder — is separately fixed
(commit `9fee5bd`, "do not steal a sync lock when HasHeartbeat errors";
`future.md`, "The steal path fails OPEN on a failed liveness check — FIXED
2026-12-25"; `TestWorkerSteal_HasHeartbeatErrorDoesNotSteal`). D2 — the
steal's job-grain-vs-lock-grain mismatch at ⑤ — is NOT fixed; it is
parked deliberately (`future.md`, "The steal path has the same grain
mismatch as the parked sweep residual" — now the only open instance of it),
and it is the worse of the two mismatches because the steal hands the lock
to a worker that starts running immediately. **Corrected 2026-12-25 (doc
wave, commit `7d0aa7c`): "⑦'s identical, also-parked `ReleaseLockIfNoHeartbeat`
mismatch" is no longer true — ⑦'s mismatch is CLOSED, not parked. It was
renamed `ReleaseLockIfJobDead` and now checks the lock's holder against the
examined job's `workerID` before deleting (lock.go:167), so it no longer
shares this defect with ⑤ at all; ⑤'s steal is now the sole survivor of the
grain mismatch, not the worse of two.** So: **the question no longer arises
outside the queue at all** (both unguarded-route hazards this review found,
the HTTP route and demo mode, are closed or were never real), but **inside
the queue it still can, through D2**, now the narrowest and last standing
path — no longer "unconditionally," but conditioned on the duplicate-active-
row precondition D2 and ⑦'s residual both require, which phase 1 narrowed
without eliminating.

**Corrected again 2026-12-25 (Task 12, fix round 1 of 5 — a fifth route, and
an overreach in the correction above).** The brief for the correction above
verified a line (`appHandler.SetSyncTrigger`'s fallback) and not the
condition guarding it, which was `queueSyncService != nil` — nil-ness, not
`!cfg.Queue.Enabled`. `queueSyncService` is built only when
`cfg.Queue.Enabled && redisClient != nil && syncJobRepo != nil && …`
(`main.go`), and "queue enabled but Redis unavailable" is a `Warn`, not
fatal. So at one instance, `QUEUE_ENABLED=true`, Redis down: every route
this document guards refuses with 409 — and
`POST /api/v1/apps/select` → `AppHandler.SelectApp` →
`SyncTrigger.TriggerSync` → `SyncService.SyncApp` → `RebuildFromTransactions`
(fire-and-forget goroutine, `sync_service.go:136-147`) still runs, in
exactly the deployment state the guard believes it is protecting. A fifth
caller, found by the same reviewer who verified this fix.

Fixed by extracting the wiring decision into `chooseSyncTriggerMode`
(`cmd/server/sync_trigger.go`): wiring the direct `SyncService` trigger now
additionally requires `!cfg.Queue.Enabled`, not just `queueSyncService ==
nil`. When the queue is enabled and `queueSyncService` could not be built,
no trigger is wired at all — no auto-sync, rather than an unlocked one —
logged at Warn. Pinned by `TestChooseSyncTriggerMode`
(`cmd/server/sync_trigger_test.go`) and, at the time, an AST guard,
`TestSyncHandlerIsWiredWithQueueEnabled`
(`internal/infrastructure/persistence/sync_handler_queue_wiring_guard_test.go`),
that failed if `main.go` stopped calling `.WithQueueEnabled(...)` on the
`SyncHandler` it builds — the same unwired-guard shape this fix's own
mutation testing surfaced in the first round (`queueEnabled` defaults to
`false`, so deleting that one line disabled the 409 guard everywhere the
real server runs while every other test, including the first round's own
mutation check, stayed green, because none of them construct `SyncHandler`
the way `main.go` does).

**Superseded 2026-12-25 (doc wave, PR #183, commit `3151158`,
"QueueOwnsSync is a required argument, not an optional setter").** The
`WithQueueEnabled` setter described above no longer exists.
`handler.NewSyncHandler` now takes `queueOwnsSync QueueOwnsSync` as a
required positional constructor argument
(`internal/interfaces/http/handler/sync.go:41`, `:47`), so the compiler
itself now enforces what `TestSyncHandlerIsWiredWithQueueEnabled`
approximated — there is no longer a line that can be silently deleted and
still compile. That AST guard test's own comment
(`sync_handler_queue_wiring_guard_test.go:22-26`) says so and explains why
it was retired: "a guard that only approximates a compiler check is worth
deleting once the compiler can do it." `TestChooseSyncTriggerMode` is
unaffected and still pins `chooseSyncTriggerMode`'s own logic.

The sentence above reading "the question no longer arises outside the
queue at all" also overreached: `demo_service.go:160` (corrected
2026-12-25, doc wave: was `:144`, a blank comment line) is still an
unlocked `RebuildFromTransactions` call outside the queue. It is safe, but
only for the narrow, scoped reason already given two paragraphs up (a fresh
`uuid.New()` appID per call) — not because no unlocked path exists there.
Narrowed accordingly.

## Detail

<details><summary>④ — fencing is explicitly out of scope</summary>

`extend()`'s else-branch is a single log line and a hook call, not a
cancellation. The in-code comment is explicit: "do NOT cancel the job here —
fencing is out of scope (spec §5)." That §5 is
`docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md`
§5, "What this does NOT deliver" (`:618`), specifically its "No fencing"
bullet (`:625-639`) — not `:589-602`, which is a different section entirely
(the derivations-index discussion), and not `future.md` — corrected
2026-12-25 (doc wave: narrowed the line range again; an earlier draft cited
`future.md` for this, which has no fencing entry of its own). A worker that has
lost its lock keeps running its processor to completion, writing to the
database the whole time, with no mechanism that stops it. Whatever new holder
wins the lock after a steal can therefore be writing the same app's ledger
concurrently with the old holder for as long as the old holder's work takes to
finish. See What this does not include.

</details>

<details><summary>⑤ — the steal's two defects, isolated</summary>

D1 and D2 were independent bugs with independent fixes. **D1 (fail-open on a
discarded error) is fixed** (commit `9fee5bd`, 2026-12-25) by checking the
error `HasHeartbeat` returns and treating it the same way `releaseIfDead`
does — "cannot confirm dead, so leave it alone" — which turns a false
"proceed" into a safe "decline and retry later." **D2 (grain mismatch)
remains open.** It no longer needs "the same fix the ⑦ residual needs" as a
future hypothetical — ⑦ already got that fix (commit `7d0aa7c`: it now takes
the examined job's `workerID` and compares it against the lock's current
value before deleting). The steal has the equivalent fix available and has
not taken it: compare `existingJob.WorkerID` against `existingHolder`
(`worker.go:261-283`) before calling `StealLock`, the same shape ⑦ now uses.
Fixing D1 alone still left D2; fixing D2 would not have required touching D1
— they were found together but do not depend on each other.

</details>

<details><summary>⑦ — the duplicate-row precondition, and why it closed here but not at ⑤</summary>

`FindActiveByAppIDAndType` (`backend/internal/infrastructure/persistence/sync_job_repository.go:84`)
is read-then-decide, not an upsert under a unique constraint. Nothing in the
schema stops a second `sync_jobs` row from being created for an app and type
that already has an active one, if two callers race the creation path itself
(outside this chain — this chain starts once a job already exists and is
being picked up by a worker, or examined by the sweep). When that happens,
both rows can be "active" by the database's own bookkeeping while only one
Redis lock key exists for the pair. **Until 2026-12-25 (commit `7d0aa7c`)**,
`ReleaseLockIfNoHeartbeat`'s heartbeat check was keyed by job id while its
lock delete was keyed by `(appID, syncType)` — the two grains disagreed, and
closing it looked like it needed a key redesign: Redis held no holder→job
mapping to consult (the lock's value is a worker id, not a job id, per ①'s
hazard), the claim being "the real fix is a key redesign — store the job id
in the lock value, or key the heartbeat by the lock instead of the job."
**That claim was wrong, or at least incomplete: no key redesign was needed.**
`entity.SyncJob` already carries `WorkerID`, and the sweep already has the
row in hand — so `ReleaseLockIfJobDead` (the function's new name) simply
takes `workerID` as a new parameter and has its Lua script compare it against
the lock's current value before deleting
(`lock.go:160`, comparison at `:167`). `future.md`'s entry recording this as
parked (alongside the fencing work in ④) is now stale for ⑦'s half; it still
applies to ⑤. As D2 at ⑤ notes, the identical mismatch still lets the steal
hand a live job's lock to a new worker — that path was never touched by this
fix and is now the only place in this chain carrying the mismatch.

</details>

<details><summary>⑥/⑧ — why one lease name, not three, and why only two entry points</summary>

The lease existed first as three separate names, one per sweep function
(`RecoverOnStartup`, `recoverStuckJobs`, `recoverOrphanedPending`),
specifically so that `recoverStuckJobs` (holding its own lease) could call
into `recoverOrphanedPending` without deadlocking against itself. That design
had a hole visible only across instances: instance A's `RecoverOnStartup` and
instance B's `recoverStuckJobs` → `recoverOrphanedPending` chain held
*different* lease names, so both could run at once, and both re-enqueue
pending rows off a `queuedJobIDs` snapshot taken before either one enqueues —
exactly the double-enqueue step 6 of the sync-pipeline derivation exists to
prevent. The fix collapses all entry points onto one lease name
(`sweepLeaseName`), which forces `recoverStuckJobsImpl` to call
`recoverOrphanedPendingImpl` directly rather than through the leased
wrapper — calling the wrapper while already holding the one lease it wants
would always decline. That same change is why `recoverOrphanedPending` (the
wrapper) now has no production caller at all (commit `178b3ee`): it is dead
outside its own tests, and ⑥/⑧ above describe two live entry points, not
three.

</details>

## The reusable core = 4 pieces, with one shared failure mode

Strip the project's names off and this is a general pattern for exclusive
ownership of a long-running unit of work across a worker fleet:

1. **A scoped, atomic, self-expiring mutex** (check-and-set with a TTL) keyed
   on whatever "one at a time" actually means for the domain — here
   (appID, syncType), not a global lock and not per-job — held by an owner id
   that is unique across every process that can hold it, not merely unique
   within one.
2. **A liveness oracle independent of the mutex**, renewed by the holder on a
   shorter cadence than the mutex's own expiry. This only delivers "the two
   can disagree, and the disagreement is checkable" if every consumer of the
   oracle treats a failed check the same way. This instance of the pattern did
   not, until 2026-12-25 (commit `9fee5bd`): ⑤'s steal and ⑦'s sweep used to
   read the identical failure mode (an error from the heartbeat check) and
   reach opposite conclusions (D1) — the steal failed open, the sweep failed
   closed. They now agree: both fail closed on an unreadable oracle. A
   reusable version of this piece needs ONE documented error policy for "the
   oracle is unreachable," applied everywhere the oracle is consulted — not
   one discovered per call site; this instance now has it, found the hard
   way.
3. **An atomic check-and-transfer** gated on that oracle (steal) for the
   common case — a live contender notices a dead holder. "Atomic" has to mean
   the ORACLE CHECK and the transfer are one operation, not merely that the
   transfer is atomic against a second contender once it runs — ⑤'s
   `StealLock` genuinely is the latter (two workers racing the same steal
   cannot both win it, since the second one's compare fails against the
   first's already-written id) but not the former: consulting the oracle and
   then separately invoking the transfer script, as ⑤ does, is two operations
   with a window between them regardless of how clean either one is on its
   own. Corrected 2026-12-25 (review round 2, N4): an earlier version of this
   point read as a denial that the steal is atomic at all, which deleted a
   verified-true claim along with the real defect.
4. **An atomic check-and-release** gated on the same oracle (sweep) for the
   case where nothing is contending — something has to proactively look, and
   its own look-and-act must be exactly as atomic as the holder's
   check-and-set was, or the sweep reintroduces the exact race the mutex was
   built to prevent. Running more than one such sweeper requires serializing
   the sweepers themselves with the same primitive, one level up — and that
   lease is itself unfenced in exactly the way the underlying mutex is (D7):
   losing it mid-sweep is silent.

This pattern's guarantee is also only as wide as its enforcement point: a
component that reaches the protected resource WITHOUT going through the mutex
at all (D3) is invisible to all four pieces, no matter how correctly they are
built. Enumerating every writer of the protected resource is not optional
scope — it is part of the pattern, and the easiest piece to skip.

## What this does not include

- **Fencing.** Losing the lock is detected (④'s hazard) and logged, but the
  worker that lost it is never told to stop. It keeps writing until its own
  processor finishes. A design that needed two holders of the same resource to
  never both write — not merely to agree on who owns the lock key — would need
  a fencing token checked at every write, which this system does not have.
  Recorded as explicitly deferred in
  `docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md`
  §5, "No fencing" (`:625-639`, corrected 2026-12-25 doc wave — was
  `:589-602`, a different section) — not in `future.md`, which has no
  fencing entry of its own.
- **The steal's grain mismatch (D2), and its now-closed twin at the sweep.**
  ⑤'s D2 correction and the centrepiece above describe the surviving half of
  this gap: the lock's value names a worker, not a job, so the steal's
  "is this job's heartbeat present" check cannot confirm the job IS the
  lock's current holder. **The sweep's half of the same gap closed
  2026-12-25 (commit `7d0aa7c`)** — `ReleaseLockIfJobDead` now also compares
  `workerID` against the lock's holder before deleting (`lock.go:167`), using
  `entity.SyncJob.WorkerID`, which existed all along; no key redesign was
  needed, contrary to `future.md`'s original framing. `future.md` should be
  updated to record the sweep's half as closed and the steal's half as the
  sole remaining instance; this document does not itself edit `future.md`.
- **The steal's fail-open error handling (D1) — CLOSED 2026-12-25, commit
  `9fee5bd`.** Was recorded in `future.md` under "Found by the
  mutual-exclusion derivation review" as a standalone defect, independent of
  the grain mismatch above. The fix was the one-line change anticipated
  there: `HasHeartbeat`'s error is checked
  (`hasHB, err := wp.lockManager.HasHeartbeat(...)`, worker.go:272) and a
  non-nil error now skips the steal rather than treating it as "no
  heartbeat." `TestWorkerSteal_HasHeartbeatErrorDoesNotSteal` pins it.
- **The periodic sweep's reclaim latency.** ③'s correction and ⑥ both note
  that the periodic sweep only examines a job once it is already as old as
  `lockTTL` — it narrows nothing below the two-hour ceiling. `future.md`'s
  "Faster periodic recovery" entry proposes gating on `heartbeatTTL` (20m)
  instead; not built.
- **The two unlocked rebuild callers (D3).** `SyncService.SyncApp` (via
  `POST /api/v1/sync/{appID}`) and `DemoService`'s seed path call
  `RebuildFromTransactions` with no lock manager in the call chain at all.
  This is not a gap in this chain's coverage of a mechanism — it is a writer
  this chain's mechanism never reaches. **The HTTP route into the first
  caller is now refused with 409 whenever the queue owns syncing (ADR-073,
  2026-12-25) — but `SyncService` itself still has no lock manager; the fix
  is a refusal at the door, not a lock inside.** `DemoService`'s seed path
  is unguarded and untouched by that fix, safe today only because of its own
  fresh-appID property (see the centrepiece). This document takes no
  position on whether `SyncService` should ever be given a lock manager.
- **What runs inside the lock.** This chain is silent on whether the sync
  itself is correct, idempotent, or atomic — that is `ledger-rebuild.md`
  (the rebuild's own transaction) and `sync-truthfulness.md` (whether a
  *completed* sync can be trusted). This chain only says at most one *queue
  worker* is running it, and, as of this review, says so with two caveats.
- **Crash-restart re-enqueueing, two-pass child recovery, and the pending-jobs
  Redis-flush pass.** Those are `sync-pipeline.md` ⑰–⑳, which this document's
  ⑥–⑧ summarize only as far as the lock-and-heartbeat mechanics they share.
  Read that derivation for what happens to the *job*, not the lock, after a
  crash.
- **Why the lock is scoped to (appID, syncType) rather than per-app or
  global.** That is a design decision made before this chain starts; nothing
  here argues for the scope, only for what keeps it exclusive once chosen —
  and, per D3, only for the one call path that respects it.
