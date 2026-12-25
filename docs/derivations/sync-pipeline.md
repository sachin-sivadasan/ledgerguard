# Sync pipeline

Verified against ledgerguard@411b7b1, 2026-12-16.
Re-verified against ledgerguard@de15eef, 2026-12-24.

> **The periodic producer changed shape, 2026-12-24 (ADR-059/060, F96–F98, F139–F141).**
> This chain's CONSUMER block says the `DailyCatchupScheduler` enqueues `transaction_sync` +
> `event_sync` with a 2-day lookback, and that **"nothing schedules a `full_sync`"**. Both
> halves are now false, and the second was the load-bearing one: the nightly is **one
> orchestrated `full_sync` per app** (`daily_catchup_scheduler.go:170-192`), carrying the
> lookback down to its children. That matters because `status_sync` was reachable *only*
> through `full_sync`, so under the old shape no scheduled run ever reconciled status — the
> thing ⑰ of `ledger-rebuild.md` independently complained about from the other end.
>
> Five of this chain's ⚠ have since been closed, and the fixes are worth naming because
> three of them changed what the pipeline can *say about itself*:
> - **F97** — made a *terminated* job's final progress readable on
>   `GET /sync/jobs/{jobID}/progress` (㉕'s endpoint): the overlay there is no longer gated on
>   `processing` (`queue_sync_service.go:255-270`) and `worker.go`'s cleanup no longer deletes
>   the Redis key. **㉖'s ⚠ still stands** — the *list* endpoint the client actually polls has
>   no overlay at all: `ListJobs` returns `syncJobRepo.ListByAppID` verbatim
>   (`queue_sync_service.go:301-309`) and `jobToJSON` serialises DB columns only. *An earlier
>   draft of this note retired ㉖'s ⚠ on the strength of F97. That was wrong — the overlay is
>   on a different endpoint — and the review caught it.*
> - **F98** — three processors wrote a `completed_items` that was not a count of work done.
> - **F141** — `partial_failure` was written by one place and consumed by none.
> - **F140** — `waitForChildren` had no wall-clock bound; its exits were all-children-done
>   or context cancellation, so a wedged child held a worker forever
>   (`full_sync_processor.go:27`, and see ㉓).
> - **F96** — a panicked job released nothing and stayed locked; the worker recovers now
>   (`worker.go:104`, `:167`).
> - **F139** — a duplicate or stuck job silently suppressed an app's entire nightly.
>
> **Still open and still as written:** ㉓'s observation that Waves 2 and 3 have no
> empty-child-list guard, and ㉔'s three client-side ⚠ (no completion signal; the poll is
> started only by the Apps screen; `AppSyncState.lastSyncAt` is permanently null).

**This chain explains why one click on "Sync" turns into a Redis list, two worker pools, a
Lua-scripted lock, a heartbeat, a two-pass crash recovery and a three-wave child-job order
— and why a dozen of those parts carry a comment naming a bug number that resolves to
nothing in this repository.** If you read one section, read *The "Bug N fix" guards* — it
is the question this document exists for, and the premise it was written from was wrong.

> **The premise this document was commissioned with was wrong, and the correction matters.**
> The brief said the "Bug N fix" comments reference bug reports absent from the repo and that
> their reasons are therefore unrecorded. The first half is true: no commit, no issue, no doc
> outside one blueprint carries a "Bug N" identifier
> (`git log --all --format="%H %s%n%b" | grep -iE "bug ?#?[0-9]+"` → nothing). The second half
> is not: `IMPLEMENTATION_LOG.md` records what they were, **ADR-026 and ADR-027** record
> *why* for six of them, and the blueprint records a symptom and root cause for all eleven —
> **under a different numbering**. What is lost is the mapping. Each step below says which
> state its guard is in, and never guesses.
>
> *Corrected 2026-12-16 (review round 1):* this line previously read "ADR-026/027/028
> records why for six of them". The count of six is right, the attribution was not —
> **ADR-028 backs none of the numbered bugs**; it backs the three *unnumbered* guards (⑩, ⑭,
> ⑱), which is a different and, for the centrepiece, load-bearing fact.

```
① WANT: a partner clicks Sync and gets their page back now, not in four minutes
        └─ need: the work outlives the HTTP request, so it must be recorded somewhere
                 the request does not own
           ⟹ ADD: a sync_jobs row created before the response, returned as 202 Accepted
                  with a job_id
                  backend/internal/application/service/queue_sync_service.go:77-80
                  backend/internal/interfaces/http/handler/queue_sync.go:99-116
                  backend/migrations/000033_create_sync_jobs_table.up.sql
                  ⚠ The old blocking endpoint is still mounted beside it and still works:
                    POST /sync/{appID} (router.go:489). "Zero breakage" was the stated
                    goal (router.go:491); the cost is two sync paths in one binary.

② WANT: the recorded work is actually picked up by something
        └─ need: a handoff channel a separate process can block on, outside the request
           ⟹ ADD: Enqueue — JSON payload LPUSHed onto a Redis list
                  backend/internal/infrastructure/queue/queue.go:46-58 (payload :20-35)
                  ⚠ CHOICE, not forced: sync_jobs already exists in Postgres (①), so
                    SELECT ... FOR UPDATE SKIP LOCKED would need no second datastore.
                    ADR-022 states "Redis LPUSH/BRPOP" as the decision and lists
                    "requires Redis in production (adds operational complexity)" as a
                    consequence — it never compares the alternative. Reason unrecorded.
                  ⚠ Redis is the transport, Postgres is the record. A Redis flush loses
                    the queue but not the jobs; ⑰ exists because of exactly that.

③ WANT: queued work is consumed continuously, without a poll loop burning CPU
        └─ need: a long-lived consumer that blocks until an item arrives
           ⟹ ADD: Dequeue (BRPOP with a 5s timeout) driven by workerLoop goroutines
                  backend/internal/infrastructure/queue/queue.go:61-80
                  backend/internal/infrastructure/queue/worker.go:81-134, :17
                  started at backend/cmd/server/main.go:809-819
                  ⚠ Behind QUEUE_ENABLED, default false (config.go:136); production sets
                    it true (deploy/cohost/docker-compose.cohost.yml:82). Flag on and
                    Redis unreachable = NO background sync at all, because the 12h
                    scheduler is skipped by the same flag (main.go:292-299).
                  ⚠ Panic recovery is per-iteration, not per-goroutine: a top-level
                    recover would retire the worker and shrink the pool silently
                    (worker.go:91-109, :137-142).

④ WANT: a four-minute full sync does not stall the short jobs behind it
        └─ need: the orchestrator's blocking wait occupies a consumer that short jobs
                 are not queued behind
           ⟹ ADD: a second queue key plus QueueKeyForJobType routing, consumed by its
                  own pool (3 regular workers / 1 full-sync worker by default)
                  backend/internal/infrastructure/queue/queue.go:14-17, :38-43
                  backend/cmd/server/main.go:809-819, config.go:137-138
                  ⚠ CHOICE, not forced: SyncJobPayload.Priority is persisted (queue.go:27,
                    sync_job.go:41) and NOTHING reads it for ordering — no sort, no ZSET,
                    both queues plain FIFO. A priority queue was the alternative and the
                    field is its fossil. Reason for the split instead: unrecorded.
                  ⚠ FullSyncWorkers=1 = one full sync at a time deployment-wide, since
                    ㉒'s orchestrator blocks its worker for the run. Never stated as a
                    capacity decision.

⑤ WANT: a double-click, or a user and the scheduler firing together, does not fetch the
        same app twice
        └─ need: a new job is rejected while one of the same kind is already live
           ⟹ ADD: FindActiveByAppIDAndType before Create, returning ErrDuplicateJob → 409
                  backend/internal/application/service/queue_sync_service.go:68-74
                  persistence/sync_job_repository.go:81-90 (status IN pending,processing)
                  handler/queue_sync.go:101-103
                  ⚠ Advisory only — check-then-insert with no unique index on
                    (app_id, job_type) for live rows (migration 000033:21-25 creates
                    five plain indexes). Two concurrent enqueues can both pass. ⑥ is
                    what actually serialises them.

⑥ WANT: two app servers, or two workers in one, never sync the same app at the same time
        └─ need: mutual exclusion that lives outside any single process
           ⟹ ADD: AcquireLock — SET NX with a 2h TTL on lg:sync:lock:{appID}:{type}
                  backend/internal/infrastructure/queue/lock.go:42-54, :13, :29-31
                  ⚠ Keyed by app+type, not by job, so a transaction_sync and a
                    status_sync for one app can run concurrently — deliberate: ㉒
                    depends on exactly that.

⑦ WANT: finishing a job frees the app for the next one
        └─ need: release is safe even when this worker is no longer the holder
           ⟹ ADD: ReleaseLockIfOwner — a Lua GET-compare-DEL, called from cleanup
                  backend/internal/infrastructure/queue/lock.go:57-70
                  backend/internal/infrastructure/queue/worker.go:317-322
                  ⚠ "Bug 1 fix: Ownership-aware lock release" (worker.go:318). The
                    identifier resolves to nothing; the REASON is recorded —
                    DECISIONS.md ADR-026: a slow Worker A's plain DEL deletes Worker B's
                    lock. Blueprint Pitfall 1.

⑧ WANT: a job that cannot get the lock is not already marked as running
        └─ need: the DB transition happens after exclusion is won, not before
           ⟹ ADD: AcquireLock ordered before MarkStarted, with a backoff re-enqueue on
                  failure instead of a state change
                  backend/internal/infrastructure/queue/worker.go:146-177, :185
                  ⚠ "Bug 2 fix: Acquire lock BEFORE MarkStarted to avoid bouncing
                    processing→pending" (worker.go:146). Reason recorded — ADR-027
                    item 1; Pitfall 2. The identifier resolves to nothing.
                  ⚠ Every Mark* is additionally guarded in SQL by its expected
                    predecessor state (sync_job_repository.go:176, :189, :202, :215),
                    returning ErrStatusConflict on 0 rows.

⑨ WANT: a crashed worker does not freeze its app for the lock's full two hours
        └─ need: a liveness signal with a lifetime far shorter than the lock's
           ⟹ ADD: a heartbeat key (20m TTL) refreshed every 10m by a per-job goroutine
                  backend/internal/infrastructure/queue/lock.go:128-131, :14-15, :33-35
                  backend/internal/infrastructure/queue/worker.go:197-198, :281-315
                  ⚠ The heartbeat, not the lock, is the liveness oracle. ⑰ and ⑳ both
                    gate on HasHeartbeat (lock.go:134-141).
                  ⚠ Per-tick recover, not per-goroutine: a dead heartbeat is not a
                    stall, it makes recovery start a SECOND worker on a live sync
                    (worker.go:287-295).

⑩ WANT: a worker that just won the lock is not immediately judged dead
        └─ need: a heartbeat exists before any other worker can look for one
           ⟹ ADD: one synchronous Heartbeat write between lock acquisition and the
                  heartbeat goroutine's first tick
                  backend/internal/infrastructure/queue/worker.go:179-182
                  ⚠ No "Bug N" comment, but the same provenance: ADR-028's consequence
                    list ("initial heartbeat written synchronously after lock"), and
                    Pitfall 12 — whose fix Pitfall 5 also prescribes, the two naming the
                    same write from either side of the race. The in-code comment states
                    the race it closes.

⑪ WANT: a sync longer than the lock TTL is not interrupted by its own lock expiring
        └─ need: the TTL is extended while work continues, by the holder only
           ⟹ ADD: ExtendLockIfOwner — Lua GET-compare-PEXPIRE on a 1h ticker
                  backend/internal/infrastructure/queue/lock.go:73-87, :16
                  backend/internal/infrastructure/queue/worker.go:296-300
                  ⚠ "Bug 12 fix: Ownership-aware lock extension" (worker.go:298). Reason
                    recorded — ADR-026; blueprint **Pitfall 9**, not 12. The numbering
                    diverges here; see the centrepiece.

⑫ WANT: a dead holder's lock is taken over, not merely deleted and re-raced
        └─ need: check-holder → delete → re-acquire happens as one operation
           ⟹ ADD: StealLock — a single Lua script, reached only when the holder's job
                  has no heartbeat
                  backend/internal/infrastructure/queue/lock.go:90-106
                  backend/internal/infrastructure/queue/worker.go:157-169
                  ⚠ "Bug 4 fix: Atomic steal instead of separate release+acquire"
                    (worker.go:165). Reason recorded — ADR-026 ("Lock steal was also
                    non-atomic"); Pitfall 4.

⑬ WANT: a job that succeeded is never recorded as failed
        └─ need: exactly one component owns the final state transition
           ⟹ ADD: MarkCompleted/MarkFailed moved out of all 7 processors into the
                  worker, which reads only the processor's returned error
                  backend/internal/infrastructure/queue/worker.go:227-252
                  ⚠ "Bug 3 fix: Centralized state transitions — worker handles
                    MarkCompleted/MarkFailed" (worker.go:227). Reason recorded —
                    ADR-027: a processor's own MarkCompleted could time out and the
                    worker would then MarkFailed a successful job. Pitfall 3.
                  ⚠ "Moved out of the processors" is true of a processor's OWN status
                    only. The orchestrator still sets its own partial_failure via
                    UpdateStatus, documented in-file as the deliberate exception
                    (full_sync_processor.go:204-205), and still calls MarkFailed on
                    three occasions — on a CHILD it could not enqueue (:84, :141, :179),
                    a job no worker will ever claim. Neither case is the dual-ownership
                    ADR-027 removed, but an audit of "did MarkFailed leave the
                    processors?" finds four sites and must re-derive that.

⑭ WANT: a deploy or Ctrl+C does not destroy the jobs that were in flight
        └─ need: an interrupted job stays in a state recovery will look at
           ⟹ ADD: on ctx.Err() != nil, skip MarkFailed and leave the row in processing,
                  releasing lock and heartbeat through a fresh background ctx
                  backend/internal/infrastructure/queue/worker.go:221-237, :317-322
                  ⚠ No "Bug N" comment. Reason recorded in full — ADR-028: failed is
                    terminal, recovery ignores terminal jobs, so those syncs never ran
                    again. Blueprint Pitfall 6.

⑮ WANT: a user can stop a running sync, and see it as cancelled rather than failed
        └─ need: cancellation is a flag the processor notices, and the worker does not
                 overwrite the status the cancel API already wrote
           ⟹ ADD: a Redis cancel key set by CancelJob (cascading to children), checked
                  at each processor checkpoint, plus an IsCancelled gate before MarkFailed
                  backend/internal/infrastructure/queue/lock.go:149-162
                  backend/internal/application/service/queue_sync_service.go:228-255
                  one checkpoint per processor: transaction_processor.go:80,108 ·
                  status_processor.go:83 · event_processor.go:94 · store_processor.go:133 ·
                  snapshot_processor.go:65 · review_processor.go:61 · full_sync_processor.go:227
                  ⚠ "Bug 13 fix: Check if job was cancelled — don't overwrite with
                    'failed'" (worker.go:238). Reason recorded — ADR-027 item 4;
                    blueprint **Pitfall 11**, not 13. ADR-023 chose flag-checking over
                    context cancellation, to avoid partial writes.

⑯ WANT: a job that lost the lock race, or was mid-backoff at shutdown, is not lost
        └─ need: the re-enqueue survives the cancellation of the context it runs under
           ⟹ ADD: a select-based 5s backoff whose ctx.Done() branch enqueues on
                  context.Background() before returning, with both enqueue errors logged
                  backend/internal/infrastructure/queue/worker.go:258-279
                  ⚠ Two comments, one number: "Bug 7 fix: On ctx cancel during backoff,
                    best-effort enqueue before returning" (:263) and "Bug 7 fix: Log
                    enqueue errors" (:272). No ADR covers this one; the symptom and root
                    cause are recorded only in blueprint Pitfall 7 ("sleep(5s) ignores
                    context cancellation" → job lost forever).

⑰ WANT: jobs orphaned by a crash restart themselves when the box comes back
        └─ need: at boot, every job the DB calls live is tested against the liveness
                 oracle, before any worker can claim one
           ⟹ ADD: RecoverOnStartup — HasHeartbeat over all processing jobs, run before
                  the pools start
                  backend/internal/infrastructure/queue/recovery.go:43-108
                  ordering enforced at backend/cmd/server/main.go:803-806 ("Recovery MUST
                  run before workers start to clear stale locks")
                  ⚠ A heartbeat read error counts as ALIVE (recovery.go:66), so Redis
                    being unreachable makes recovery a no-op rather than a mass
                    re-enqueue. Defensible; unstated.
                  ⚠ A hard crash restarted inside 20 minutes is NOT recovered here — the
                    heartbeat key outlives the process. See Detail.
                  ⚠ Corrected 2026-12-25: the startup sweep is now lease-gated (Task 4). It
                    calls withSweepLease(ctx, rs.recoverOnStartup) before doing anything, so
                    only one instance's startup sweep runs at a time across the fleet, sharing
                    the single sweepLeaseName lease with ⑳'s periodic sweep. On multi-instance
                    boot, N-1 instances decline the lease and start their workers having done
                    no startup recovery themselves — see main.go:973-986 for the degradation
                    window this leaves (a holder dying mid-sweep). Current citations:
                    backend/internal/infrastructure/queue/recovery.go:111-114 (RecoverOnStartup
                    wrapper), :44-78 (withSweepLease), :116-260 (recoverOnStartup impl);
                    ordering at backend/cmd/server/main.go:987-989.

⑱ WANT: recovering a full sync does not run its children twice
        └─ need: the parent's own re-dispatch is the only thing that recreates children
           ⟹ ADD: two-pass recovery — collect stale ids, then skip any job whose parent
                  is in that set, failing it with "parent recovered — will be recreated"
                  backend/internal/infrastructure/queue/recovery.go:62-88, :124-132
                  ⚠ No "Bug N" comment. Reason recorded in FULL — ADR-028's consequence
                    list, "Recovery skips child jobs if parent is also recovered (parent
                    recreates them fresh)" (DECISIONS.md:621ff); also
                    IMPLEMENTATION_LOG.md:504 ("prevents duplicates") and Pitfall 14.
                    Corrected 2026-12-16: an earlier draft cited only the log and the
                    blueprint and so filed this as weaker evidence than ⑭ and ⑩ — the
                    same ADR covers all three.

⑲ WANT: recovering queue contents after a Redis flush does not disturb live work
        └─ need: re-enqueueing a pending job touches the queue only, never a lock
           ⟹ ADD: the pending-jobs pass re-enqueues without ForceReleaseLock and without
                  a status write
                  backend/internal/infrastructure/queue/recovery.go:110-152
                  ⚠ "Bug 14 fix: Do NOT release locks for pending jobs — they shouldn't
                    hold locks. If a lock exists for the same app+type, it belongs to an
                    active worker." (recovery.go:111-112) — the only one of the fourteen
                    whose defended failure is spelled out at the guard itself. No ADR;
                    blueprint **Pitfall 13**.
                  ⚠ The payload rebuilt here drops RequestID and LookbackDays
                    (recovery.go:134-144, :249-259): a recovered catch-up silently
                    becomes a full-window fetch.
                  ⚠ Corrected 2026-12-25: the pending-jobs pass now also checks queue
                    membership before re-enqueueing (Task 4 step 6), not only "no status
                    write, no ForceReleaseLock". rs.queuedJobIDs(ctx) reads both Redis queue
                    lists once (recovery.go:425-444) and a pending row still sitting in a
                    queue list is skipped (recovery.go:205-209, :225-227) — closing the
                    double-enqueue a restart racing a legitimate backlog could cause (Review
                    round 1, Important 1). Current citation for the pass itself:
                    recovery.go:190-255.

⑳ WANT: a job whose worker died mid-run, with no restart to trigger ⑰, still recovers
        └─ need: a periodic sweep that cannot mistake a slow starter for a dead worker
           ⟹ ADD: a 10-minute recovery ticker that skips any job started within a 2-minute
                  grace period, then requires both age > lockTTL and no heartbeat
                  backend/internal/infrastructure/queue/recovery.go:164-237, :15
                  interval set at backend/cmd/server/main.go:804
                  ⚠ "Bug 5 fix: Grace period — skip jobs that started recently (worker
                    may not have written first heartbeat yet)" (recovery.go:203-204). No
                    ADR; blueprint Pitfall 5. The in-code comment names the race.
                  ⚠ The age > lockTTL condition (:210) is why the sweep's floor is two
                    hours, not ten minutes. The grace period (2m) is not the binding
                    constraint and reading it as the recovery latency is wrong.
                  ⚠ Corrected 2026-12-25: the dead-worker release itself changed (Task 3).
                    It no longer trusts a separate HasHeartbeat read and then releases
                    unconditionally — it calls releaseIfDead, which goes through
                    LockManager.ReleaseLockIfNoHeartbeat, an atomic check-and-release.
                    Before this helper existed, a decline (heartbeat present, or the check
                    itself failing) still fell through to DeleteHeartbeat and the
                    re-enqueue path, erasing a live job's heartbeat and flipping its row
                    back to pending out from under its still-running worker
                    (F:task-3-review-1). Now a release this call cannot confirm leaves the
                    job's lock, heartbeat and status completely untouched. Current
                    citations: recoverStuckJobsImpl recovery.go:297-357, releaseIfDead
                    :359-391, recoveryGracePeriod constant :17; the ticker and its
                    interval are set at main.go:987 (10*time.Minute passed into
                    NewRecoveryService), not :804 as previously cited.

㉑ WANT: the sweep never resets a job a worker is in the middle of finishing
        └─ need: the reset is conditional on the row still being processing
           ⟹ ADD: MarkPendingIfProcessing — UPDATE ... WHERE status='processing',
                  returning ErrStatusConflict on 0 rows, which aborts the re-enqueue
                  backend/internal/infrastructure/queue/recovery.go:239-246
                  backend/internal/infrastructure/persistence/sync_job_repository.go:213-224
                  ⚠ "Bug 10 fix: reEnqueueJob uses conditional status update to avoid
                    racing with workers" (recovery.go:239). No ADR; blueprint Pitfall 10.

㉒ WANT: the Dashboard's numbers agree with the Subscriptions and Risk pages after a sync,
        instead of disagreeing until the next one
        └─ need: each child job runs only after the data it reads has been written —
                 which for the snapshot means after risk has been reconciled, not merely
                 after subscriptions exist
           ⟹ ADD: three waves inside FullSyncProcessor — W1 transaction_sync+review_sync,
                  W2 event_sync+status_sync+store_sync after transactions, W3
                  snapshot_sync after status reconciliation
                  backend/internal/infrastructure/queue/processors/full_sync_processor.go:54-61,
                  :96-98, :106-118, :147-152, :154-182
                  ⚠ The order is a CORRECTNESS argument and the code says so where it
                    binds — full_sync_processor.go:107-110 and snapshot_processor.go:84-87
                    (RISK-1 convergence). See Detail; it is not a parallelism decision.
                  ⚠ W1 is awaited by element: only wave1JobIDs[0] (transaction_sync) is
                    waited for before W2, review_sync folding into the W2 wait (:149).
                    The index assumes the W1 list's order — nothing asserts it.

㉓ WANT: a wave that failed to dispatch does not look like a wave that finished
        └─ need: an empty child list is an error, not a vacuously satisfied wait
           ⟹ ADD: a length check on wave1JobIDs before waitForChildren
                  backend/internal/infrastructure/queue/processors/full_sync_processor.go:90-93
                  ⚠ "Bug 8 fix: Guard against empty wave1JobIDs (all enqueues failed)"
                    (:90). No ADR; blueprint Pitfall 8 (waitForChildren returns
                    immediately, W2 dispatches without W1). It also prevents an
                    index-out-of-range panic at :96.
                  ⚠ Wave 2 and Wave 3 have NO equivalent guard: if all three W2 enqueues
                    fail, allRemaining falls back to the W1 remainder and the sync
                    continues to the snapshot (:140-152).

㉔ WANT: the partner sees movement during a four-minute sync, not a spinner
        └─ need: progress is written often enough to look live, without one write per item
           ⟹ ADD: ProgressTracker dual-write — Redis every 2s, Postgres every 30s, with
                  ForceUpdate at milestones
                  backend/internal/infrastructure/queue/progress.go:51-101
                  intervals set at backend/cmd/server/main.go:751
                  ⚠ Throttle state is a per-process map (progress.go:34-35), so with two
                    API containers the effective rate doubles. Harmless, unstated.

㉕ WANT: a client can ask one question and learn the whole sync's state
        └─ need: one response carries the durable row, the live overlay, and the children
           ⟹ ADD: GetJobProgress — DB row, Redis overlay while processing, children
                  appended for full_sync — behind GET /sync/jobs/{jobID}/progress
                  backend/internal/application/service/queue_sync_service.go:166-214
                  backend/internal/interfaces/http/router/router.go:496

㉖ WANT: the Flutter app shows one progress bar and one Cancel button for a sync that is
        really six jobs
        └─ need: a rule picking which job's numbers to show and which job to cancel
           ⟹ ADD: SyncProgressSelection — lead = furthest-along child that has item
                  counts (the parent reports 0/0), cancelTarget = the parent full_sync
                  when present, because cancel cascades
                  frontend-flutter/lib/services/sync_status_service.dart:64-87
                  ⚠ It does NOT read ㉕. It polls GET /sync/jobs?status=processing
                    (sync_status_service.dart:95-111) — ListJobs
                    (handler/queue_sync.go:203-261), which serialises DB columns through
                    jobToJSON (:253, defined :301-330) with no Redis overlay.
                    So the bar moves at the 30s DB cadence, not the 2s Redis one, and
                    the 2s half of ㉔ reaches no user-facing surface today.
                  ⚠ current_wave and progress_pct are parsed (:35-37) and are never sent
                    by any endpoint: currentWave is always null, progressPct always 0.
                    The wave label the user sees is derived from job_type instead
                    (sync_status_provider.dart:116-137).
                  ⚠ status=processing excludes pending, so a just-enqueued job is
                    invisible to the poll until a worker claims it.

㉗ WANT: the page the partner is looking at shows the new data once the sync finishes,
        without them hitting reload
        └─ need: something notices the transition and re-runs the screen's load
           ⟹ ADD (built, and the reload HALF CANNOT FIRE): a 5s/30s adaptive poll whose
                  empty result clears isSyncing, plus DataLoadingMixin's syncing→done
                  listener which sets _lastLoadedAt = null and calls _evaluateAndLoad
                  frontend-flutter/lib/providers/sync_status_provider.dart:62-114
                  frontend-flutter/lib/core/mixins/data_loading_mixin.dart:59-71
                  ⚠ Corrected 2026-12-17 (by docs/derivations/freshness-and-refresh.md):
                    this step said the listener "re-fires loadData". It cannot. The gate's
                    isStale disjunct requires _lastLoadedAt != NON-null
                    (data_loading_mixin.dart:81-82), and the listener sets it to null to
                    mean "force stale" — so all four disjuncts are false and no load runs.
                    It also leaves _lastLoadedAt null, so that screen's staleness trigger
                    stays dead until some other disjunct fires. See freshness-and-refresh
                    ⑱ for the full trace.
                  ⚠ There is no completion signal. "Finished" is inferred from the
                    ABSENCE of a processing job, so completed, failed, cancelled and
                    partial_failure are indistinguishable to the UI, and a sync that
                    ends between two polls is reported only by the gap.
                  ⚠ The poll is started only by the Apps screen
                    (screens/apps/apps_screen.dart:37, :65). A partner who never opens
                    Apps gets no auto-reload on any other screen, because the provider
                    they listen to never changes.
                  ⚠ AppSyncState.lastSyncAt is only ever copied from its own previous
                    value (sync_status_provider.dart:89-91) — nothing assigns it, so it
                    is permanently null. The "last synced" line on the Apps screen reads
                    AppModel.lastSyncAt from the API instead (apps_screen.dart:194).

CONSUMER: the Flutter app, which turns the chain into one bar and one Cancel button (㉖) and
          reloads the open screen (㉗). Also the DailyCatchupScheduler
          (application/scheduler/daily_catchup_scheduler.go:115-192) — in queue mode the
          ONLY periodic producer, since the 12-hour full-sync scheduler is skipped whenever
          QUEUE_ENABLED is on (main.go:292-299).
          ⚠ Corrected 2026-12-24 (ADR-059). This read "enqueueing transaction_sync +
            event_sync with a 2-day lookback at 03:00 UTC per app" and "Nothing schedules a
            full_sync". The scheduler now enqueues ONE orchestrated full_sync per app
            (:170-192), which inherits the lookback and dispatches the waves itself. The
            old shape meant status_sync — reachable only through full_sync — was never
            reached by any scheduled run, so no nightly ever reconciled a cancellation.
```

## The "Bug N fix" guards — what they are, and what the number means

Fourteen is the number in the comments and in the log title; **twelve comment sites exist,
carrying eleven distinct numbers: 1, 2, 3, 4, 5, 7, 8, 10, 12, 13, 14.** Bug 7 is cited
twice (worker.go:263 and :272). **Numbers 6, 9 and 11 appear nowhere in the repository** —
not in code, not in a commit, not in a doc. Grep the tree for `Bug ` and you get exactly
these twelve lines plus the blueprint's copies of them.

**What they actually were.** `IMPLEMENTATION_LOG.md`, entry *[2026-05-05] Queue System
Hardening — Fix 14 Bugs*: "Fixed 14 bugs found during **code review** of the queue
worker/recovery/lock system." They are one day's review findings, not production incidents.
**This corrects the blueprint's own header**, which sells itself as "extracted from a system
with 14+ **production** bug fixes" (`docs/blueprints/SYNC_PIPELINE_BLUEPRINT.md:3-5`):
nothing in this repo records any of these failures having been observed in production. They
defend against reasoned-about failures — a weaker and more honest claim than the comments
imply.

**Where the reasons live, and the trap in using them.** The blueprint's §14 Pitfall Catalog
gives a symptom, a root cause and a fix for all eleven. But it is **ordered by severity, not
by bug number**, and the two schemes agree only up to 10:

| In code | Reason in DECISIONS.md | Reason in blueprint |
|---|---|---|
| Bug 1 — ownership-aware release (worker.go:318) | ADR-026 | Pitfall 1 |
| Bug 2 — lock before MarkStarted (worker.go:146) | ADR-027 | Pitfall 2 |
| Bug 3 — centralized transitions (worker.go:227) | ADR-027 | Pitfall 3 |
| Bug 4 — atomic steal (worker.go:165) | ADR-026 | Pitfall 4 |
| Bug 5 — recovery grace period (recovery.go:203) | — | Pitfall 5 |
| Bug 7 — enqueue on shutdown ×2 (worker.go:263, :272) | — | Pitfall 7 |
| Bug 8 — empty-wave guard (full_sync_processor.go:90) | — | Pitfall 8 |
| Bug 10 — conditional re-enqueue (recovery.go:239) | — | Pitfall 10 |
| Bug 12 — ownership-aware extend (worker.go:298) | ADR-026 | **Pitfall 9** |
| Bug 13 — cancelled ≠ failed (worker.go:238) | ADR-027 | **Pitfall 11** |
| Bug 14 — pending jobs keep no locks (recovery.go:111) | — | **Pitfall 13** |

A reader who looks up "Bug 12" as Pitfall 12 gets the heartbeat-lock race instead of lock
extension, and "Bug 14" as Pitfall 14 gets parent-child duplication instead of pending-job
locks. **The mapping above is the thing this repository does not state anywhere.**

**Three guards exist with no number at all**, and they are precisely Pitfalls 6, 12 and 14:
shutdown-leaves-processing (⑭, worker.go:221-237), the synchronous initial heartbeat (⑩,
worker.go:179-182 — also prescribed by Pitfall 5's Fix) and the parent-child recovery skip
(⑱, recovery.go:62-88). **They are not the missing numbers, and the record says so.**
`IMPLEMENTATION_LOG.md` carries TWO entries dated 2026-05-05: *Queue System Hardening — Fix
14 Bugs* (`:476`) and, immediately after it, *Queue Recovery & Wave Reordering — 7 follow-up
fixes after queue hardening* (`:504`). All three unnumbered guards are bullets in the
**second** entry. So the log places them in a separate, later batch of seven, which makes
6, 9 and 11 *more* lost, not less: the obvious candidates for the gap are accounted for
elsewhere, and nothing else in the tree is a plausible filler.

*Corrected 2026-12-16 (review round 1):* an earlier draft said these three "may have been
findings 6, 9 and 11 — may have been, and it is not recorded". The hedge was honest and the
framing was wrong: it invited a reader to treat the three as the probable answer, while the
adjacent log entry — which this document already cited — argues against it. Where
counter-evidence exists, the derivation must lead with it rather than hedge around it.

**Stated as what it means rather than as a count:** every one of these guards defends a
failure mode that *is* described somewhere, usually with a symptom — but **no identifier
resolves**, and five of the eleven (5, 7, 8, 10, 14) have their reason only in a blueprint
written to be copied into *other* projects, not in this project's decision record. Deleting
one of these lines because "the bug it mentions doesn't exist" is the mistake the numbering
invites, and §14 of the blueprint is the only thing that prevents it.

## Detail

<details><summary>㉒ — the wave order is a correctness argument, and the code makes it</summary>

Two of the three wave boundaries are forced by data dependencies, and the code states both.

**W1 → W2** is forced because `subscriptions` are created only by the ledger rebuild inside
`transaction_sync` (`transaction_processor.go:129-133`), and `status_sync` reads them
(`status_processor.go:61`). ADR-029 records the move of `event_sync` from W1 to W2 with the
same reason — *"EventProcessor iterates subscriptions to get shop GIDs and calls
FetchAppEvents per shop"*. **That reason is now stale**: `EventProcessor` fetches the whole
app event stream in one paginated call with an empty shop GID (`event_processor.go:88`) and
uses subscriptions only to map GID → myshopify domain for display
(`event_processor.go:67-76`) — ADR-029's own "Future" note anticipated exactly this. So
`event_sync` sits in W2 for a weaker reason than the ADR gives: label enrichment, not fetch
correctness.

**W2 → W3** is the one the chain exists for, and it is not a performance decision. The
backfill derives each historical day's risk by replaying transactions — charge recency only
— while `status_sync` reconciles event-derived status against billing reality and rewrites
`risk_state` on the live subscriptions. The reconcile-and-persist block is
`status_processor.go:94-106`, but the `risk_state` write itself is *inside*
`sub.ApplyEventStatus` (`:99`) and visible at this level only through the comment at
`:96-97` — read the entity method, not the processor, to see it. Snapshot first, and
the Dashboard (which reads the snapshot) disagrees with the Subscriptions/Risk pages (which
read the subscriptions) until the next sync. W3 therefore runs
`BackfillHistoricalSnapshots` **and then** `RefreshTodaySnapshot`, overwriting today's row
from the reconciled subscriptions (`snapshot_processor.go:79-90`). Orchestrator and
processor both say so, naming RISK-1 (`full_sync_processor.go:106-110`, `:154-155`,
`snapshot_processor.go:84-87`), and `docs/designs/06-sync-pipeline.md:38` calls it "a
recorded rationale, not arbitrary".

**What is NOT recorded:** why `review_sync` is in W1. It depends on nothing
(`review_processor.go`), so any wave would do; W1 is where independent work goes, which is a
convention, not a reason. And **two ADRs still put `snapshot_sync` in Wave 2** — ADR-021's
original split and ADR-029's restatement of the waves — so the promotion to W3 contradicts
the decision record in two places and is recorded only in the code comments above, with no
ADR of its own.
</details>

<details><summary>⑨ ⑰ ⑳ — the three recovery latencies, and which one applies</summary>

The system has one liveness oracle (the heartbeat) and three windows that use it, so "how
long until a dead sync restarts" has three different answers:

- **Graceful shutdown.** ⑭ releases the lock and deletes the heartbeat on the way out, so
  the next boot's ⑰ sees a processing job with no heartbeat and re-enqueues immediately.
- **Hard crash, restart after >20 minutes.** The heartbeat key has expired on its own TTL
  (`lock.go:14`), so again ⑰ re-enqueues at boot.
- **Hard crash, restart within 20 minutes.** The heartbeat key is still there. ⑰ counts the
  job as alive and skips it, and ⑳ will not touch it until `time.Since(StartedAt) > lockTTL`
  — **two hours** (`recovery.go:210`, `lock.go:13`). `IMPLEMENTATION_LOG.md`'s
  recovery-timeline table states this outcome; nothing explains why the periodic sweep uses
  the lock TTL rather than the heartbeat TTL as its staleness threshold. Reason unrecorded.

The 2-minute grace period (⑳) is often misread as the recovery latency. It is a floor, not
a ceiling, and the `> lockTTL` condition on the next line dominates it entirely.
</details>

<details><summary>② ④ ㉗ — the three choices the needs did not force</summary>

**Redis rather than the Postgres table that already exists (②).** `SELECT … FOR UPDATE SKIP
LOCKED` over `sync_jobs` would give a durable queue with no second datastore, no Redis-flush
recovery path (⑲) and no split between transport and record. ADR-022 decides for Redis and
lists the operational cost; it never names the alternative. **Reason unrecorded.** The live
consequence: Redis holds queues, locks, heartbeats, cancel flags and the progress overlay,
so Redis down is not a degraded sync, it is no sync.

**A second queue rather than a priority queue (④).** The payload carries `Priority`, the
handler sets it from `?priority=high`, `TriggerSync` sets 1 — and nothing sorts by it. A
ZSET or `ORDER BY priority` was the obvious alternative; the field is its residue. **Reason
unrecorded.**

**Polling rather than a push (㉗).** This codebase already streams SSE for `/api/v1/chat`
(`internal/chat/handler.go`) and already sends FCM pushes
(`infrastructure/external/firebase_messaging.go`) — neither capability had to be built. The
client polls instead, 5s while syncing and 30s otherwise, tearing down and recreating the
Timer on each adjustment (`sync_status_provider.dart:105-114`). **Reason unrecorded**: no
ADR mentions sync-progress transport at all. The cost is ㉗'s first hazard — "done" is an
absence, not an event, so the UI cannot distinguish success from failure. That follows from
the transport, not from anything upstream in the chain.

**In-process goroutine schedulers rather than cron or Cloud Scheduler.** Both schedulers are
tickers inside the API process (`sync_scheduler.go:48-77`,
`daily_catchup_scheduler.go:57-85`) with `lastRunDate` in memory as the double-run guard
(`daily_catchup_scheduler.go:94-98`), so two API containers would both fire the 03:00
catch-up and only ⑤ and ⑥ stop the duplicate work. ADR-032 names an internal endpoint
"for Cloud Scheduler integration" (`router.go:580`) — the external-trigger alternative is
wired, and the in-process ticker runs anyway. Which is primary is **unrecorded**; GCP, where
Cloud Scheduler would have lived, was decommissioned (ADR-043).
</details>

<details><summary>⑤ ⑥ — why the duplicate check is not the thing that prevents duplicates</summary>

`EnqueueSync` reads `FindActiveByAppIDAndType` and then inserts. There is no unique index
making that atomic, so two simultaneous clicks can both find nothing and both create a row.
Both get enqueued; both get dequeued; the second one's `AcquireLock` fails, and it
re-enqueues with backoff (⑧/⑯) until the first finishes and releases — at which point it
runs the sync **again**, because nothing re-checks for a duplicate at dequeue time.

So ⑤ is a user-experience guard (a 409 instead of a second progress bar) and ⑥ is a
concurrency guard (never two at once). Neither is an idempotence guard. What makes the
double-run harmless is a property of a different subsystem: the ledger rebuild is
deterministic and destructive, so running it twice yields the same result (ADR-002, CLAUDE.md
§8) — see the ledger-rebuild derivation. If that ever stopped being true, this pipeline
would need a dequeue-time duplicate check it does not have.
</details>

<details><summary>㉖ — what the progress bar is actually showing</summary>

The parent `full_sync` job never writes `total_items`/`completed_items` to the DB: the
orchestrator reports its 6-step progress only through `ProgressTracker`, i.e. into Redis and
into `UpdateProgress`'s throttled DB write. The list endpoint the client polls returns the
DB columns with no Redis overlay, so `SyncProgressSelection.from` finds the parent with
`totalItems == 0`, excludes it from the `withItems` set, and picks the furthest-along child
instead (`sync_status_service.dart:79-82`). The bar is therefore **one child's** progress —
typically `transaction_sync`'s transaction count — not the sync's.

That is why the two fields exist at all: `lead` for the number, `cancelTarget` for the
button, because cancelling the child would let the parent dispatch the next wave while
cancelling the parent cascades to all children (`queue_sync_service.go:243-253`).

One latent defect sits beside it. `triggerSync` stores `job.id` from the enqueue response
(`sync_status_provider.dart:142-148`), but that response is built by hand with the key
`job_id`, not `id` (`handler/queue_sync.go:111-116`). `SyncJob.fromJson` reads `json['id']`
and calls `.toString()` on it, so the id becomes the string `"null"` until the next poll
overwrites the state. A Cancel pressed in that window posts to
`/api/v1/sync/jobs/null/cancel` and gets a 400. Not a "Bug N" guard — an unguarded one.
</details>

## The reusable core = 8 pieces

Strip LedgerGuard out and this is the shape, liftable into any language. It is already
written up that way in `docs/blueprints/SYNC_PIPELINE_BLUEPRINT.md`, which is the generalised
form of this same chain; what follows is the dependency skeleton.

1. **The durable record is not the transport.** A database row is the job; the queue is a
   hint that work exists. All of crash recovery follows from that split, and a system that
   keeps only the queue has no ⑰ to write.
2. **A lock keyed by the resource, a heartbeat keyed by the job.** Two keys, two lifetimes:
   the lock long and conservative, the heartbeat short and refreshed. The heartbeat is the
   liveness oracle; the lock is only exclusion.
3. **Every mutating lock operation is ownership-checked and atomic.** Release, extend and
   steal all compare the holder before acting, in one script. A plain DEL or EXPIRE is the
   commonest distributed-lock bug and the reason four of this chain's guards exist.
4. **One component owns the final state transition.** The worker decides completed/failed
   from a returned error; the unit of work only returns. Dual ownership turns a timeout into
   a misreported success.
5. **Shutdown is not failure.** An interrupted job stays in the non-terminal state recovery
   looks at, and its cleanup runs on a fresh context — the context that was cancelled cannot
   record the cancellation.
6. **Recovery is two-pass and grace-gated.** Identify stale work, then act, skipping
   children of recovered parents; never judge a job younger than first-heartbeat latency;
   make the reset conditional on the state you observed.
7. **A wave boundary is a data dependency, written down at the boundary** — in a comment at
   both ends, the orchestrator enforcing it and the processor depending on it. An
   empty-wave guard belongs at *every* boundary, not just the first.
8. **Progress is dual-written at two cadences, and the consumer must read the fast one.**
   Shipping the fast write and then polling the slow endpoint, which is what happens here,
   buys the cost of neither and the benefit of neither.

The ordering rule worth copying verbatim: **recovery runs to completion before any worker
starts**, so stale locks are cleared before anything can contend for them.

## What this does not include

- **The ledger rebuild itself.** `transaction_sync` is one box in ㉒ here; what
  `RebuildFromTransactions` does, and why it is destructive and deterministic, is the
  ledger-rebuild derivation. This chain only relies on the rebuild being safe to re-run,
  which ⑤'s Detail explains is load-bearing.
- **Risk classification and the cancel trap.** ㉒'s whole correctness argument is "after
  status reconciliation", and what that reconciliation decides — the cancel trap, the two
  engines that disagree by design — is the risk derivation.
- **Any non-sync background work.** The notification scheduler, the audit-retention
  scheduler and the Mixpanel tracker share this process and its per-tick panic-recovery
  idiom, but not this pipeline.
- **The direct (non-queue) sync path.** `SyncService.TriggerSync` and `POST /sync/{appID}`
  still exist and still run a sync in a fire-and-forget goroutine with no lock, no
  heartbeat, no recovery and no progress. It is what runs when `QUEUE_ENABLED` is false —
  which is the compiled default — and none of the fourteen guards protect it.
- **Multi-node scheduling.** The locks make multi-node *processing* safe; nothing makes
  multi-node *scheduling* safe. Two containers both fire the 03:00 catch-up and both run
  startup recovery.
- **Retries.** There is no retry count, no dead-letter queue and no backoff schedule for a
  job that fails on its own merits. ⑯'s backoff is for lock contention only. A failed sync
  is terminal until a human or the next catch-up re-triggers it.
- **Observability of the queue.** Nothing exports queue depth, lock-steal counts, recovery
  counts or wave durations as metrics; they exist only as log lines. Nothing alerts on
  `partial_failure`.
