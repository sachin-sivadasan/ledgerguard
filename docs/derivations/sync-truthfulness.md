# Sync truthfulness

Verified against ledgerguard@54b5c85, 2026-12-21. Corrections applied 2026-12-21.
Re-verified against ledgerguard@de15eef, 2026-12-24.

> **F94/F82 fixed 2026-12-22.** The `appId` variable is gone, and so is the premise that it
> was ever a filter. Filtering now happens client-side on the `app { id }` each node carries,
> and — the part worth keeping — it **fails closed**: without the app GID the client refuses
> rather than returning the organization's whole stream
> (`shopify_partner_client.go:590-604`). This chain's judgement that F94 made F82's "latent
> S1 actual" is what the fix responded to.
>
> The dead guard this step named — `entity.FilterTransactionsByApp`, zero callers, with a doc
> comment stating the exact premise — is cited in the fix's own comment at `:672` as the
> thing that documented the hazard and caught nothing. The function still has no callers; the
> filtering was written inline. **That is the same shape this chain warns about**, so it is
> recorded here rather than treated as closed.
>
> **F4 also closed.** Still open and still as written: everything in ⑬-⑮ about a failure
> being invisible at the surface.

**Review changed what this document concludes.** An independent verifier reproduced the
centrepiece exactly, re-derived all of its counts (seven processors, twelve terminal write
sites, five early `return nil` paths) and confirmed F94 after reading the whole query
string — but one correction changes a conclusion rather than wording. This document said
"nothing in the verdict path changed" since ADR-048. **That is false, and the truth is
worse:** ending 5 — a panicked processor stuck in `processing` forever — was *introduced*
on 2026-12-16 by `3c81394`, five days before this document's verification date and about
four and a half months after ADR-048. Before that commit a panic in `Process` crashed the
process, and a restart is precisely what unsticks the row. The hardening traded *a loud
crash from which the job recovers* for *quiet survival in which the job never does*. It is
recorded as a dated correction in ⑪ and in the centrepiece, and it is the first thing to
know when triaging one of these rows.

Seven further corrections are recorded in the steps they belong to: ③'s "all twelve call
sites discard the error" (it is ten of twelve); ⑭'s "the only surface that can show a
terminal verdict" (`?status=partial_failure` serves it today, so the claim narrows to the
only *cross-tenant operator* surface); ⑫'s "no test references the cancelled status"
(`handler/queue_sync_test.go:477` does); ⑮'s scheduler grep; ⑧'s "a third outcome" (there
is a fourth); ⑨'s query-line cites and its weakest sentence; and ⑯'s framing as a compiled
default when it is a live route on the deployed box.

**This chain explains what LedgerGuard asserts after a sync, how that assertion is
produced, and who is in a position to read it.** It is the *verdict*, not the machinery:
the queue, the per-app lock, the heartbeat, the waves and the crash-recovery sweep are
derived in [`sync-pipeline.md`](sync-pipeline.md) and are cited here by step number rather
than re-derived. If you read one section, read *"Completed" is a statement about a Go
return value* — it is the question this document exists for, and the premise it was
commissioned with is wrong in a way that matters.

> **The premise was "a failed sync looks like a successful one". That is true, and it is
> not the interesting half.** A failed *job* does not look successful: nine `MarkFailed`
> sites write `failed` with an error message, and a Partner API 404 or GraphQL `errors`
> array reaches one of them (⑨). What the system cannot express is a job that **succeeded
> at doing nothing**, and what it cannot *finish* is a job that panicked (⑪ — stuck in
> `processing` until the process restarts, because the sweeps are gated on a heartbeat the
> panicked job keeps writing) or one cancelled as a child (⑫ — left in `processing`, then
> reclaimed only to re-run the work the user cancelled). The brief named four ambiguous
> states; constructing the list mechanically from the terminal-status write sites yields
> **six, plus a second, still-live HTTP route that records no verdict at all** (⑯). The
> method is in the centrepiece.

**Path convention in the cites below:** a path with no prefix is relative to `backend/`
(Go sources) or to the repo root (`docs/`, `frontend-flutter/`, `deploy/`), shortened to
the shortest form that identifies one file. Where a basename matches both a
`domain/repository/` interface and its `infrastructure/persistence/` implementation, the
implementation is cited and carries a `persistence/` prefix. `queue/` is
`internal/infrastructure/queue/`.

Three mechanisms this chain depends on and does not re-derive: the worker's ownership of
the final transition is sync-pipeline ⑬; the liveness oracle and its three recovery
latencies are sync-pipeline ⑨, ⑰ and ⑳; the client's polling transport is sync-pipeline
㉖ and ㉗, corrected by [`freshness-and-refresh.md`](freshness-and-refresh.md) ⑱. What a
re-run rebuilds is [`ledger-rebuild.md`](ledger-rebuild.md); whether a rebuilt row is
keyed correctly is [`identity-and-keys.md`](identity-and-keys.md).

```
① WANT: a partner who clicked Sync ten minutes ago can still ask whether it worked
        └─ need: the outcome outlives the run, so it is a durable row rather than a log
                 line or an HTTP response
           ⟹ ADD: sync_jobs.status, with six values and a terminal set defined on the
                  entity
                  backend/internal/domain/entity/sync_job.go:13-18 (the six),
                  :78-83 (IsTerminal: completed, failed, cancelled, partial_failure)
                  backend/migrations/000033_create_sync_jobs_table.up.sql:8
                  ⚠ The column is VARCHAR(30) with a DEFAULT and NO CHECK constraint, and
                    no later migration adds one (grep 'sync_jobs' over migrations/*.sql
                    returns only 000033 and its down). The six values are a Go convention;
                    the database would accept any string.

② WANT: "completed" means something finished, not that something said it finished
        └─ need: one component decides, and it decides from evidence it did not produce
                 itself
           ⟹ ADD: the worker writes MarkCompleted on a nil error from Process and
                  MarkFailed otherwise — the processor only returns
                  queue/worker.go:216 (the call), :228-252 (the branch)
                  derived as sync-pipeline ⑬; not re-derived here
                  ⚠ So the literal meaning of completed is: PROCESS RETURNED NIL. It
                    asserts nothing about rows fetched, rows stored, shops refreshed or
                    upstream agreement. Every ambiguity below is a consequence of this one
                    sentence being the whole definition.
                  ⚠ MarkCompleted has exactly ONE caller (worker.go:251), re-derived by
                    grepping internal/ for 'MarkCompleted(' excluding tests and the
                    repository definition. MarkFailed has nine; UpdateStatus has two. The
                    full list of twelve is in the centrepiece.

③ WANT: a verdict already written is not overwritten by a late or duplicate writer
        └─ need: each transition asserts the state it expects to find, in the same
                 statement that changes it
           ⟹ ADD: a status predicate on every Mark*, returning ErrStatusConflict when it
                  matches nothing
                  persistence/sync_job_repository.go:176 (MarkStarted … AND status =
                  'pending'), :189 (MarkCompleted … AND status = 'processing'), :202
                  (MarkFailed … AND status IN ('pending','processing')), :215
                  (MarkPendingIfProcessing)
                  ⚠ TEN OF THE TWELVE call sites discard the returned error with _ =, and
                    those ten are exactly the predicated Mark* writes. The guard therefore
                    prevents a wrong write and reports nothing, so "MarkCompleted did not
                    apply" and "MarkCompleted applied" are the same observable event.
                    ④ depends on exactly this.
                  ⚠ Corrected 2026-12-21: an earlier draft said all twelve discard it. The
                    two UpdateStatus sites RETURN it — full_sync_processor.go:205 and
                    queue_sync_service.go:255 — and the first returns it as Process's own
                    value, so a partial_failure write that FAILS becomes a failed row via
                    ② rather than nothing at all. That is the better behaviour of the two,
                    and it is the one the earlier wording erased.
                  ⚠ UpdateStatus (persistence/sync_job_repository.go:162-166) is the one
                    status write with NO predicate. Both its callers pass a terminal value
                    (④, ⑫), so it can overwrite any state including a terminal one.

④ WANT: a full sync's verdict reflects what its six children did, not just that the
        orchestrator reached the end
        └─ need: the parent reads the children's persisted statuses before declaring
                 anything about itself
           ⟹ ADD: FindByParentJobID plus a hasFailure scan, writing partial_failure
                  through UpdateStatus
                  queue/processors/full_sync_processor.go:185-188 (the read), :190-196
                  (the scan), :205 (the write)
                  ⚠ THE SCAN TESTS ONE VALUE: child.Status == failed (:192). A child that
                    is cancelled, or that never reached a terminal status at all (⑪, ⑫),
                    is not a failure, so the parent writes nothing and ② marks it
                    completed.
                  ⚠ UpdateStatus does not touch error_message, so a partial_failure row
                    carries an EMPTY error_message (persistence/sync_job_repository.go:163
                    sets status and updated_at only). Which child failed, and why, lives
                    only on the children's rows:
                      SELECT job_type, status, error_message, total_items, completed_items
                      FROM sync_jobs WHERE parent_job_id = '<parent uuid>'
                      ORDER BY created_at;
                    That query is the whole diagnosis, and nothing in the product runs it
                    (⑬, ⑭) — which is why the CONSUMER line below names psql.
                  ⚠ The in-code comment says "worker won't call MarkCompleted for this
                    case" (:204). The worker DOES call it, unconditionally, at
                    worker.go:251 — because Process returned nil. What saves the verdict
                    is ③'s AND status = 'processing' predicate matching zero rows. The
                    comment names the right outcome and the wrong mechanism, and the
                    difference is load-bearing: remove the predicate and partial_failure
                    becomes completed.
                  ⚠ FINDING: TEST_PLAN.md:1028 carries Q-034 "Some children fail → Parent
                    marked partial_failure" as ✓. grep -rn PartialFailure --include=
                    '*_test.go' over backend/ returns NOTHING. The only scenario that
                    certifies this step is marked verified and has no test.

⑤ WANT: a child that never even reached the queue still counts against its parent
        └─ need: the failure is written to the child's own row, because the parent's scan
                 (④) only reads rows
           ⟹ ADD: MarkFailed on an enqueue error, at each of the three dispatch sites,
                  then continue
                  queue/processors/full_sync_processor.go:84 (wave 1), :141 (wave 2), :179
                  (wave 3)
                  ⚠ This creates a terminal row for a job no worker will ever claim, which
                    is the point: it is the only mechanism that makes a dispatch failure
                    visible at all, and it works by making the parent partial.
                  ⚠ queue_sync_service.go:96 and :143 are the same idea one level up — a
                    top-level job whose Redis enqueue fails is marked failed before the
                    handler returns 500. Five enqueue-failure sites in total.

⑥ WANT: "it completed" is accompanied by how much it did
        └─ need: a count is persisted on the row, not only logged, because a log line is
                 not a verdict
           ⟹ ADD: total_items / completed_items, written by ProgressTracker.ForceUpdate
                  at the end of every processor
                  queue/progress.go:85-101 (ForceUpdate; the DB write at :94)
                  migrations/000033:10-11
                  ⚠ THREE OF THE SEVEN PROCESSORS REPORT A FIGURE THAT IS NOT A COUNT OF
                    WORK DONE. Method: read each processor's final ForceUpdate and compare
                    its Completed argument against what the body actually achieved.
                    full_sync reports 6 of 6 on BOTH the partial and the clean path
                    (full_sync_processor.go:199-203 and :208-212 — identical counters);
                    status_sync reports len(subscriptions) regardless of its own updated
                    and failed tallies (status_processor.go:135-139); store_sync reports
                    len(newDomains) while the number actually fetched goes only into the
                    message and the log (store_processor.go:170-175). The honest four are
                    transaction_sync (:144-148), event_sync (:129-133), review_sync
                    (:104-108) and snapshot_sync (:92-96).
                  ⚠ So a store_sync in which every single brand fetch failed persists
                    completed_items == total_items and status completed.

⑦ WANT: a sync that legitimately had nothing to do says so, rather than looking like a
        sync that found nothing
        └─ need: the reason travels with the verdict, since the counters in ⑥ are zero
                 either way
           ⟹ ADD: Progress.Message, set on each early return — "No transactions for
                  snapshots", "No app store slug configured", "No reviews found", "No
                  domains to fetch brands for", "All shop brands already fetched"
                  snapshot_processor.go:70, review_processor.go:55, :71,
                  store_processor.go:90, :109 — five early return nil paths, found by
                  reading all seven Process bodies end to end
                  ⚠ THE MESSAGE IS NOT PERSISTED AND IS DELETED ON TERMINATION. Progress
                    has no DB column: ForceUpdate writes Total and Completed to Postgres
                    (progress.go:94) and the Message only to Redis (:87-91). The worker's
                    cleanup then calls progress.Cleanup (worker.go:322), which DELs that
                    key (progress.go:126) microseconds after the job ends.
                  ⚠ AND IT WOULD BE UNREACHABLE ANYWAY. GetJobProgress overlays the Redis
                    message only while job.Status == processing
                    (queue_sync_service.go:178-186, and :199-206 for children), so a
                    terminal job's message is never read even in the window before the DEL.
                    Two independent reasons, either of which alone is sufficient.
                  ⚠ Therefore: every ⚠ below that says "the progress message records it"
                    means a string that exists for the duration of the job and is then
                    destroyed. The centrepiece's "what the user sees" column is empty for
                    all of them for this one reason.

⑧ WANT: a shop whose status could not be refreshed is counted rather than skipped
        └─ need: per-item failures inside a long loop are tallied, because a continue
                 leaves no trace at the job level
           ⟹ ADD: the status processor's failed counter, its WARNING summary, and the
                  failed count appended to the final progress message
                  status_processor.go:76 (the counter, with its comment), :90 (fetch
                  error), :103 (upsert error), :125-134 (the summary, with the reason in
                  the comment above it)
                  ⚠ CHOICE, not forced, and RECORDED: a hard-fail threshold would have
                    satisfied the same need by turning N failures into a failed job.
                    DECISIONS.md:1020 (ADR-046's consequence list) states the reason and
                    the deferral verbatim — removing the 10-subscription dev cap made the
                    swallowed-error continue "a silent partial-sync risk (a token
                    expiring mid-run would drop many shops yet still report success)", so
                    counting plus a warning was added and "Full hard-fail-on-threshold
                    left as a future decision". docs/designs/06-sync-pipeline.md:53 and
                    docs/prds/06-sync-pipeline.md:64, :69 carry it as open question D1.
                  ⚠ The count rides on ⑦'s message, so it is destroyed at termination. The
                    log line survives in docker logs until the container is replaced
                    (logging-and-log-search, and durability-and-recovery's closing
                    section: there is no log store).
                  ⚠ TWO OUTCOMES ARE IN NEITHER COUNTER, found by walking the loop body
                    statement by statement and taking every exit that precedes both
                    updated++ and failed++ (status_processor.go:77-123):
                      (a) a subscription with an empty ShopifyShopGID is skipped before
                          anything else happens, with a Warn and a continue (:78-81);
                      (b) a shop whose event fetch SUCCEEDS and returns zero events
                          yields newStatus == "" (shopify_partner_client.go:1126-1128) and
                          ApplyEventStatus returns false immediately on an empty status
                          (entity/subscription.go:132-134).
                    Either way the shop increments neither counter, so "Updated 0 statuses"
                    across 1000 subscriptions reads identically whether nothing changed,
                    nothing was returned, or nothing was even attempted.
                  ⚠ Corrected 2026-12-21: an earlier draft wrote this as "A THIRD OUTCOME",
                    naming only (b). Counting it as one was the same mistake this file
                    warns about in the centrepiece — a hazard phrased as an enumeration is
                    an enumeration, and the completeness discipline applies to it too.
                  ⚠ store_sync has NO equivalent counter. A failed FetchBrand or Upsert
                    inside the fan-out goroutine increments completed and returns
                    (store_processor.go:146-154); nothing increments a failure tally, and
                    per ⑥ the job still reports a full count.

⑨ WANT: an upstream that answered wrongly fails the job instead of emptying it
        └─ need: a non-200 response and a GraphQL errors array are both errors at the
                 client boundary, before any caller can mistake them for an empty page
           ⟹ ADD: two gates in every Partner API read — a status-code check and an
                  len(result.Errors) > 0 check — both returning an error
                  shopify_partner_client.go:616-617 and :626-627 (transactions page),
                  :397-398 and :424-425 (apps), :934-935 and :967-968 (events), :1317-1318
                  and :1349-1350 (install count)
                  ⚠ THIS IS THE ONE UPSTREAM FAILURE THE CHAIN HANDLES HONESTLY, and the
                    404 the brief asks about is its worked example: 2025-07 fell out of
                    support and Shopify returned {"errors":[{"message":"Invalid API
                    version"}]} with a 404, recorded in the constant's own comment at
                    :106-110. Both gates catch it, FetchTransactions propagates
                    (:470-473), TransactionProcessor wraps it (transaction_processor.go:
                    98-100), the worker marks the child failed (②), and the parent goes
                    partial_failure (④). A retired API version is loud at the row and
                    invisible at every surface — the failure is in ⑬-⑮, not here. The
                    version dependency itself is durability-and-recovery ③.
                  ⚠ 429 and 5xx are retried and then returned as ErrMaxRetriesExceed
                    (:267-307); a 4xx other than 429 is returned on the first attempt
                    (:300-301). No status is converted to an empty result anywhere.
                  ⚠ FIXED 2026-12-22 — the variable is removed and filtering is
                    client-side on each node's app { id }, failing closed when the app GID
                    is unavailable (shopify_partner_client.go:590-604). The analysis below
                    is kept because it is why the fix has that shape, and because its last
                    ⚠ — a documented hazard guarded by dead code — is STILL true: the fix
                    was written inline and entity.FilterTransactionsByApp still has zero
                    callers.
                  ⚠ FINDING (F94): the per-app filter is sent and cannot be honoured.
                    fetchTransactionPage sets variables["appId"] under the comment "Pass
                    app GID so the API returns only this app's transactions" (:587-590),
                    but the query it accompanies declares only
                    ($first, $after, $createdAtMin, $createdAtMax) at :502 and passes none
                    of them as an app filter in the transactions(...) call at :503. The
                    string "appId" does not occur in the query at all.
                  ⚠ The evidence that Shopify accepts it rather than rejecting it is
                    empirical, not a reading of the spec: if the server refused an
                    undeclared variable, the len(result.Errors) > 0 gate above (:626-627)
                    would fail EVERY transaction sync. It does not, so the request is
                    served — as the organization's entire transaction stream.
                    parseTransaction then drops only the nodes with a nil app (:695-697)
                    and stamps the rest with the CALLER's appID (:724-725).
                  ⚠ The hazard is documented in this repository and guarded by dead code.
                    entity.FilterTransactionsByApp exists to do exactly this filtering and
                    its doc comment states the premise — "The Shopify Partner API returns
                    transactions for all apps in the org, so callers must filter to the
                    requested app" (entity/transaction.go:161-175) — and it has ZERO
                    callers tree-wide, tests included. So F94 sharpens F82 rather than
                    contradicting it: F82 reads as though Shopify were being asked and
                    trusted. It is not being asked, which makes F82's latent S1 actual.
                  ⚠ Corrected 2026-12-21: an earlier draft cited the query as :502-503
                    without distinguishing them, and argued from "an undeclared variable is
                    ignored" — implementation-dependent, and the weakest sentence in the
                    finding. The declaration and the field call are now cited separately
                    and the argument is the one above.

⑩ WANT: a worker that died holding its app's lock does not hold it until the lock expires
        └─ need: liveness is a second, short-lived key that some other process judges,
                 because a dead process cannot report its own death
           ⟹ ADD: the heartbeat key and the two sweeps that gate on it
                  queue/lock.go:14-15 (20m TTL, 10m interval), queue/recovery.go:65-73
                  (startup), :210-214 (periodic)
                  derived as sync-pipeline ⑨, ⑰, ⑳; the three latencies are that
                  document's Detail and are not re-derived here
                  ⚠ WHAT THE ROW SAYS MEANWHILE IS processing, and there is no other
                    value it could say. ① has no "stale", "abandoned" or "orphaned": the
                    same status means "a worker is working on this" and "no worker has
                    touched this for an hour". The distinction exists only in Redis, as
                    the presence or absence of a key, and no read path consults it —
                    GetJobProgress reads the progress key, never the heartbeat key.
                  ⚠ SO THE ONE-LINE TRIAGE IS A REDIS LOOKUP, AND IT IS THE ONLY WAY TO
                    TELL ⑩ FROM ⑪. Given a job id stuck in processing with no log progress
                    for over 20 minutes:
                      redis-cli EXISTS lg:sync:heartbeat:<job uuid>
                    1 = the heartbeat is still being written, which after 20 idle minutes
                    means the panic case (⑪) — no sweep will ever reclaim it and only a
                    process restart will.
                    0 = the dead-worker case (⑩) or a cancelled child (⑫); both are
                    reclaimed, the first correctly and the second by re-running work the
                    user cancelled.
                    The key format is queue/lock.go:33-35; the two sweeps that read it are
                    recovery.go:65-73 and :210-214.
                  ⚠ THIS IS THE CASE THE SYSTEM HANDLES WELL, which is the opposite of
                    what the brief assumed. The job is reclaimed and re-run, and the
                    partner's worst outcome is a stale number for up to two hours. ⑪ and
                    ⑫ look identical from outside and are never reclaimed at all.

⑪ WANT: a job whose processor panicked stops claiming to be running
        └─ need: the panic reaches the same final-transition code a returned error reaches
           ⟹ ADD (NOT BUILT — and the recover that exists makes the row worse, not
                  better): defer logging.Recover(ctx, "queue-process-job") at
                  queue/worker.go:142. logging.Recover calls recover() and logs
                  (logging/recover.go:30-39); it does not re-panic and does not signal.
                  processJob therefore returns through the deferred recover, BEFORE
                  cancelHeartbeat (:219), before the MarkCompleted/MarkFailed branch
                  (:228-252) and before cleanup (:255).
                  ⚠ THE HEARTBEAT GOROUTINE SURVIVES THE JOB. heartbeatCtx is derived from
                    the worker-pool context (:197), which lives for the process's lifetime,
                    so the loop keeps writing the heartbeat every 10m and extending the
                    lock every 1h (:305-314). ⑩'s liveness oracle therefore reports the
                    panicked job as ALIVE forever: recovery.go:66 and :212 both continue
                    on hasHB, so neither sweep will ever reclaim it. The job is processing
                    until the process restarts.
                  ⚠ Compounding, all from the skipped cleanup: the app's lock for that
                    job type is held and renewed, so every later job of that type
                    re-enqueues with backoff indefinitely (worker.go:170-176);
                    FindActiveByAppIDAndType keeps matching it, so a user's new sync of
                    that type gets 409 forever (sync-pipeline ⑤); and the client's
                    status=processing poll shows a permanent progress bar (⑬).
                  ⚠ A RESTART IS THE ONLY REMEDY, and there is no other operator action
                    that works: the sweeps are gated on the heartbeat this job is still
                    writing, the lock cannot be released by a second worker because
                    StealLock is reached only when the holder has no heartbeat
                    (worker.go:157-169), and MarkFailed by hand would not stop the
                    goroutine. Restarting the container kills it, the key lapses within
                    20m, and RecoverOnStartup re-enqueues (sync-pipeline ⑰).
                  ⚠ WORST SHAPE: a panicking CHILD. The parent's waitForChildren loop has
                    no timeout — only ctx.Done() and the cancel flag
                    (full_sync_processor.go:219-255) — and IsTerminal is never true for
                    that child, so the parent blocks forever too, occupying the single
                    full-sync worker (FullSyncWorkers defaults to 1, sync-pipeline ④).
                    With one worker, one wedged child blocks EVERY TENANT's full sync
                    until that restart — this is the only hazard in this chain whose blast
                    radius is the whole deployment rather than one app.
                  ⚠ THIS IS FIVE DAYS OLD AND IT IS A REGRESSION, not a legacy condition.
                    git log --since=2026-11-15 over the five verdict-path files returns
                    exactly three commits, all 2026-12-16, all touching worker.go:
                    d61b71f, 3c81394, a7117ca. The recover at :142 arrived in 3c81394.
                    BEFORE IT, A PANIC IN Process CRASHED THE PROCESS — which, by the
                    remedy above, is precisely what unsticks the row. So the hardening
                    traded a loud crash from which the job recovers for quiet survival in
                    which it never does. Added 2026-12-21 after review; an earlier draft
                    said "nothing in the verdict path changed" since ADR-048, which is
                    false and understated the finding.
                  ⚠ RECORDED-AND-INCOMPLETE, not unrecorded — and the gap is one commit
                    wide. a7117ca, the review commit immediately after 3c81394, reasons
                    about this EXACT trade-off for the heartbeat loop: "A panic that
                    previously crashed the process loudly would instead become a silent
                    duplicate sync." It fixes that loop, and in the same commit it corrects
                    processJob's recover COMMENT (the correlation-fields claim at
                    worker.go:139-141) without applying the same reasoning to what
                    processJob's recover does to the job's row. The argument was in hand
                    and was not carried across. 3c81394's own body is entirely about
                    keeping the POOL alive; nothing in it, nor in DECISIONS.md,
                    IMPLEMENTATION_LOG.md, future.md, TEST_PLAN.md, verification.md,
                    docs/designs/, docs/prds/, docs/developer/, docs/blueprints/ or
                    docs/derivations/, addresses what the job's row says afterwards.
                    Searched for: panic, recover, "stuck in processing", "heartbeat leak",
                    waitForChildren; plus git log -S 'queue-process-job'.

⑫ WANT: a sync the partner cancelled ends up cancelled
        └─ need: every job the cancellation touched reaches a terminal status, because
                 ④, ⑩ and ⑬ all read status and none reads the cancel flag
           ⟹ ADD: CancelJob — a Redis cancel flag per job, cascaded to children, plus
                  UpdateStatus(cancelled) on the job the user named
                  queue_sync_service.go:227-255 (the flag at :239, the cascade at
                  :245-253, the status at :255)
                  the cooperative checkpoints are sync-pipeline ⑮; not re-derived here
                  ⚠ :255 IS THE ONLY WRITER OF cancelled IN THE BACKEND. Re-derived:
                    grep -rn SyncJobStatusCancelled internal/ | grep -v _test returns the
                    constant, IsTerminal, and this one write. Children receive the flag and
                    never the status.
                  ⚠ SO A CANCELLED CHILD IS NEVER WRITTEN TERMINAL. Its processor returns
                    "job cancelled", the worker sees err != nil with IsCancelled true and
                    deliberately skips MarkFailed (worker.go:238-242, sync-pipeline ⑮),
                    and nothing else writes it — leaving processing with its heartbeat
                    and cancel flag deleted by cleanup (:320-321). Every consequence in
                    ⑪'s second hazard follows, with one difference that makes it worse:
                    the heartbeat is GONE, so the next boot's startup sweep re-enqueues
                    the job (recovery.go:65-73, :90-102) and the cancelled work runs
                    anyway, and the periodic sweep does the same once StartedAt is older
                    than the two-hour lock TTL (:210-214).
                  ⚠ FINDING: TEST_PLAN.md:1029 carries Q-035 "Cancellation propagates to
                    children → All non-terminal children cancelled" as ✓. The flag
                    propagates; the status does not, so the expected result is false as
                    written.
                  ⚠ Corrected 2026-12-21: an earlier draft added "No test references the
                    cancelled status either", which is false —
                    handler/queue_sync_test.go:477 asserts it in
                    TestQueueSync_CancelJob_Success. The true, narrower fact is sharper
                    than the false one: that test builds a single transaction_sync job in a
                    fake repository (:464-466), so the if job.JobType == full_sync
                    cascade at queue_sync_service.go:245 is never entered — it cannot
                    exercise the child half even in principle, and it asserts only the
                    named job's status. Q-035's claim is the half no test reaches.
                  ⚠ A narrow race in the other direction: ③ notes UpdateStatus has no
                    predicate, so a cancel landing after the orchestrator's last
                    waitForChildren returns is overwritten by partial_failure at
                    full_sync_processor.go:205.

⑬ WANT: the partner sees the verdict without being told to look
        └─ need: a client surface reads a terminal status
           ⟹ ADD (BUILT, AND IT READS NO TERMINAL STATUS): the Flutter poll, pinned to
                  status=processing
                  frontend-flutter/lib/services/sync_status_service.dart:95-103 (the query,
                  with 'status': 'processing' at :100)
                  served by handler/queue_sync.go:203-261
                  ⚠ THE FILTER IS THE WHOLE FINDING, AND THE API IS WILLING. ListJobs
                    passes status straight through to ListByAppID
                    (queue_sync_service.go:217-225), so
                    GET /api/v1/sync/jobs?app_id=X&status=partial_failure serves a
                    terminal row TODAY, with status, error_message and both counters, via
                    jobToJSON (handler/queue_sync.go:301-330). Nothing server-side hides
                    the verdict; the client simply never asks for it. completed, failed,
                    cancelled and partial_failure are therefore not merely
                    indistinguishable (F37) — none of them is ever fetched.
                    grep -rn partial_failure frontend-flutter/ returns nothing;
                    SyncJob.isActive tests only pending/processing/queued
                    (sync_status_service.dart:60-61).
                  ⚠ "Done" is the disappearance of the row from that filtered list
                    (providers/sync_status_provider.dart:85-95), and the reload it is meant
                    to trigger cannot fire — freshness-and-refresh ⑱, F48, corrected into
                    sync-pipeline ㉗.
                  ⚠ The one badge that looks like a verdict is a constant. AppModel.
                    syncStatus defaults to 'synced' when the key is absent
                    (frontend-flutter/lib/models/app_model.dart:40), ListApps never emits
                    sync_status, and apps_screen.dart:189-190 renders 'Synced' for that
                    default. F49. So the single green marker a partner sees is green
                    because nothing sets it.
                  ⚠ THE TWO READ SURFACES ARE SCOPED ON DIFFERENT AXES. ListJobs is scoped
                    by PARTNER ACCOUNT — it resolves the caller's account and compares
                    app.PartnerAccountID (handler/queue_sync.go:223-238) — so a teammate
                    CAN list their org's terminal jobs. GetJobStatus and GetJobProgress
                    gate on job.UserID != user.ID instead (:141, :172), and the daily
                    catch-up stamps partner.UserID on every job it enqueues
                    (application/scheduler/daily_catchup_scheduler.go:138, :145) — so a
                    teammate cannot open one job, only the list.
                  ⚠ Corrected 2026-12-21: an earlier draft said "even on request the
                    verdict is one person's", generalising the per-job gate to both
                    surfaces. Only the two single-job reads are user-scoped.

⑭ WANT: an operator can audit sync outcomes across apps and TENANTS
        └─ need: a read that is scoped to no partner account at all, since every surface
                 in ⑬ is scoped to one
           ⟹ ADD: GET /api/v1/admin/sync — every job for every tenant, newest first, with
                  status, counters, error_message and the owner's email
                  handler/admin.go:73-92, persistence/admin_repository.go:97-123,
                  router.go:533
                  ⚠ THIS IS THE ONLY CROSS-TENANT SURFACE, and no client calls it:
                    grep -rn "/admin" frontend-flutter/lib --include='*.dart' returns
                    nothing. It is a curl endpoint.
                  ⚠ Corrected 2026-12-21: an earlier draft called it "the only surface in
                    the product that can show a terminal sync verdict", which is false —
                    ⑬'s ListJobs serves one on request. What is unique here is the absence
                    of tenant scoping, not the presence of the verdict, and conflating the
                    two pointed the reader at the wrong gap: the gap is in the CLIENT's
                    query, not in the API.
                  ⚠ And in the shipped configuration it answers 403 to everyone. The gate
                    is RequirePlatformAdmin over an email allowlist (main.go:914,
                    middleware/platform_admin.go:20-53); PLATFORM_ADMIN_EMAILS is EMPTY in
                    deploy/.env.example:37, main.go:921 warns about exactly that, and
                    verification.md:304 carries setting it as an unchecked user action. An
                    empty allowlist denying everyone is the correct default
                    (platform_admin.go:17-19, ADR-053) — the finding is that the only
                    reader of the verdict sits behind it.

⑮ WANT: somebody is told that syncs are failing, without anyone remembering to check
        └─ need: something outside the request path reads the status column and raises
           ⟹ ADD (NOT BUILT): no scheduler, handler, metric, email or push reads
                  sync_jobs.status for alerting. Re-derived from the only repository method
                  that can sweep the column: FindByStatus has exactly THREE callers, all in
                  recovery.go — :52 and :195 for processing, :113 for pending — so every
                  status-wide read in the backend exists to RE-RUN work, never to report
                  it. The notification scheduler sends PRODUCT alerts only
                  (application/scheduler/notification_scheduler.go).
                  ⚠ Corrected 2026-12-21: an earlier draft offered "grep for SyncJob over
                    internal/application/scheduler/ returns nothing" as evidence. It
                    returns two hits — daily_catchup_scheduler.go:138 and :145, which
                    ENQUEUE jobs — so the grep was wrong and, worse, the two hits are a
                    scheduler touching sync jobs, which is what the claim denied. The
                    FindByStatus caller set is the argument that actually holds.
                  ⚠ RECORDED, DESIGNED, UNOWNED — not unrecorded, and the design is right.
                    future.md:448-470 is an "Ops alerting" entry whose core call is "alert
                    on STATE, not on log lines", citing entity/sync_job.go:18 and
                    full_sync_processor.go:204 by line, and whose rule table names both
                    "Sync failed / partial_failure" and "No successful sync in 24h for an
                    active app" — the second being the only proposed control anywhere that
                    would catch a sync that STOPPED rather than one that failed.
                    future.md:417-419 states the current position plainly: "Nothing watches
                    these logs. No rule fires on an error rate, a sync partial_failure".
                    docs/designs/06-sync-pipeline.md:91 records the same divergence.
                    Nothing is built.

⑯ WANT: every path that answers "Sync completed" has a verdict behind it
        └─ need: the queue path is the ONLY path, so that ①-⑮ describe the whole system
           ⟹ ADD (IT IS NOT THE ONLY PATH, AND THE OTHER ONE IS LIVE): the two direct
                  routes are registered UNCONDITIONALLY inside the /sync group —
                  router.go:491 (POST /sync/ → SyncAllApps) and :492
                  (POST /sync/{appID} → SyncApp) — while the queue routes are nested one
                  level deeper in if cfg.QueueSyncHandler != nil at :495, under the
                  comment "alongside existing sync — zero breakage" (:494).
                  ⚠ SO ENDING 7 IS A LIVE API BEHAVIOUR ON THE DEPLOYED BOX, not merely a
                    compiled default. POST /sync/{appID} runs SyncService.SyncApp
                    synchronously (handler/sync.go:113) and answers
                    {"message":"Sync completed"} as a LITERAL STRING (:121), with no
                    sync_jobs row anywhere in the request. It is reachable today, with
                    QUEUE_ENABLED on, by anyone holding a session. The Flutter client does
                    not use it — it posts to /sync/enqueue/{appID}
                    (sync_status_service.dart:114-118) — so this is an exposed surface
                    rather than a user-visible one.
                    Corrected 2026-12-21: an earlier draft framed the whole step as "the
                    configuration the binary ships with", which pointed at a flag the
                    deployment overrides and let the reader conclude the path was dead.
                  ⚠ The flag still matters for the REST of the chain: Queue.Enabled
                    defaults to FALSE (config/config.go:142-143, overridden only by
                    QUEUE_ENABLED at :329) and the whole processor/worker/recovery block is
                    gated on it (main.go:143, :753), while both the compose default and the
                    example env set it true (docker-compose.cohost.yml:83,
                    deploy/.env.example:66). So the compiled default and the deployed
                    default disagree, and with the flag off steps ①-⑮ describe nothing at
                    all — the first-click path then fires into a goroutine discarding both
                    return values, _, _ = s.SyncApp(bgCtx, appID) (sync_service.go:142).
                  ⚠ On that path four stages discard their errors outright —
                    enrichSubscriptionStatus (sync_service.go:229-230, "Ignore enrichment
                    errors"), fetchShopBrands (:242-243), scrapeAndStoreReviews
                    (:248-249), RebuildForApp (:254-255) — and two more log a Warn and
                    continue (the snapshot backfill at :219-224 and RefreshTodaySnapshot
                    at :235-237). Re-derived by reading SyncApp end to end
                    (sync_service.go:148-268). None of the fourteen guards in
                    sync-pipeline protects it, and "Sync completed" is returned whichever
                    of the six did or did not happen.

CONSUMER: for the queue path, nobody who is not holding a terminal. The API will serve a
          terminal row to a partner who asks for one, and the client never asks (⑬); the
          cross-tenant view is operator-only, uncalled by any client and 403 by default
          (⑭); no alert reads the column (⑮). The verdict's real consumers today are two
          psql queries — ④'s children join for a partial_failure, and a status scan for
          anything else — plus ⑩'s redis-cli heartbeat check to tell a live job from a
          wedged one, and docker logs for everything the progress message destroyed (⑦).
          Jobs reached through the direct routes have no row to query at all (⑯). The one
          consumer that is live and automatic is the recovery sweep (⑩), which reads
          processing not to report it but to re-run it.
```

## "Completed" is a statement about a Go return value

The chain's whole subject is one sentence from ②: **the worker writes `completed` when
`Process` returns nil, and `Process` returning nil is the entire content of the claim.**
Every state below is a different way of satisfying it, or of never reaching the branch
that would deny it.

**Method, so the list can be re-derived.** Every row of `sync_jobs` leaves `processing`
through one of twelve write sites, found with
`grep -rn 'MarkCompleted(\|MarkFailed(\|syncJobRepo.UpdateStatus(' internal/` over
`backend/`, excluding `_test.go` and the repository definition and interface: **one**
`MarkCompleted` (`worker.go:251`), **nine** `MarkFailed` (`worker.go:209`, `:248`;
`full_sync_processor.go:84`, `:141`, `:179`; `recovery.go:84`, `:130`;
`queue_sync_service.go:96`, `:143`) and **two** `UpdateStatus`
(`full_sync_processor.go:205` → `partial_failure`, `queue_sync_service.go:255` →
`cancelled`). The states below are then: for each site, what the row can mean when it
fires; plus the paths that reach no site at all.

| # | The ending | What the row says | Where the distinction lives | What the user sees |
|---|---|---|---|---|
| 1 | **A wave completed with zero rows** | `completed`, `0/0` | `transaction_sync` writes the fetched count honestly, so `0/0` really does mean "Shopify returned nothing in this window" (`transaction_processor.go:144-148`). The five "nothing to do" paths (⑦) write a *message* and leave the counters at zero — so `0/0` is also what "no app store slug configured" looks like | Nothing. The row is never fetched (⑬) and the message is deleted (⑦) |
| 2 | **A wave completed having done none of the work it counted** | `completed`, `N/N` | `status_sync` and `store_sync` report the input size, not the success count (⑥). Every brand fetch can fail and the row still reads `500/500` | Nothing, and here the row itself would not help |
| 3 | **A child failed; the parent reported it** | parent `partial_failure`, `6/6`, **empty** `error_message`; child `failed` with its message | The parent's scan (④). The counters are identical to a clean run | Nothing: `partial_failure` is never requested by the client, appears in no Dart file, though `?status=partial_failure` would serve it on request (⑬), and the cross-tenant `/admin/sync` is 403 by default (⑭) |
| 4 | **A child was cancelled; the parent reported success** | parent `completed`, `6/6` | `hasFailure` tests `== failed` only (`full_sync_processor.go:192`), so the cancelled sibling is invisible to it — and per 6 below, the sibling is not even `cancelled` | A sync that was interrupted, reported green |
| 5 | **The processor panicked** — **a regression five days old**, introduced by `3c81394` on 2026-12-16 | `processing`, forever | ⑪. The recover at `worker.go:142` returns before `cancelHeartbeat`, so the heartbeat goroutine outlives the job and the liveness oracle reports it alive — **neither recovery sweep will ever reclaim it** while the process lives. Before `3c81394` this panic crashed the process, which is the one thing that *does* unstick the row | A progress bar that never finishes, a 409 on every retry, and — if the panicker was a child — **no full sync for any tenant** until a restart |
| 6 | **A child was cancelled** | `processing`, forever, until a sweep re-runs it | ⑫. `cancelled` has one writer and it only ever writes the job the user named | The same permanent bar, and then the cancelled work running again |
| 7 | **The direct route was used** — live today, not only a compiled default | there is no row | ⑯. `POST /sync/{appID}` is registered unconditionally at `router.go:492`, outside the `if cfg.QueueSyncHandler != nil` that wraps the queue routes at `:495`. It answers `"Sync completed"` as a string literal over six error-discarding stages. The Flutter client does not call it; it is exposed, not exercised | `"message": "Sync completed"` |

**A job stuck in `processing` has three causes and the sweeps fix one.** This is the
correction to the brief's framing. *A worker that died holding a lock* (⑩) is handled: the
heartbeat key expires, startup recovery or the periodic sweep re-enqueues, and the job
reaches a terminal state on its own — sync-pipeline's Detail gives the three latencies
(immediate on graceful shutdown, ≤20 minutes after a hard crash, two hours if the process
restarts inside the heartbeat TTL). The two causes that are *indistinguishable from it in
the row* are the other two: a panic defeats the oracle by keeping the heartbeat alive (5),
and a cancelled child is reclaimed only to re-run work the user cancelled (6). **The
status column cannot express the difference**, because `processing` is both "a worker is
working on this" and "no worker has touched this since February".

**The distinction does exist, in Redis, and ⑩ gives the one-line form:**
`redis-cli EXISTS lg:sync:heartbeat:<job uuid>` — `1` after 20 idle minutes is the panic
case and needs a restart; `0` is the dead-worker or cancelled-child case and will reclaim
itself. That lookup is the whole of triage, and it is the thing this document most needs a
reader to leave with.

**Is the list complete?** It is complete *against the method*: every terminal write site
plus every path I found that reaches none. I am **not** claiming it is exhaustive — the
method finds endings reachable from the twelve sites and from the processor bodies, and it
would miss an ambiguity introduced by a read path rather than a write path. Two of the
seven (5 and 6) were not in the brief's list of four, and both are of the silent kind that
was missed the first time; treat it as "seven found, by that method", not "seven exist".

*Extended 2026-12-21 after review:* this disclaimer originally covered only the table, and
review found a hazard inside ⑧ phrased as an enumeration ("a third outcome") that was
actually two. **A hazard written as a count is a count**, and the same construct-the-list-
mechanically discipline applies to it. ⑧ now states its method; it is the fourth document
in this project to have stated an enumeration as exhaustive when it was not.

### The precedent: a green sync that lost 88 paying stores

The strongest evidence that this matters is not inference. `DECISIONS.md:1045` (ADR-048)
records it: the ledger rebuild's `ON CONFLICT (shopify_gid)` had no `app_id` in its
conflict target, so app A's rebuild silently *updated* app B's row instead of inserting —
"with **no error**". One app was missing **88** active, long-lived paying stores, some with
45-63 recurring charges spanning 2021 to 2026. The ADR's own words: "A 'completed' full
sync therefore dropped real subscriptions." It was diagnosed by hand with database
queries, because every mechanism in this chain reported success: the fetch succeeded (⑨),
the upsert returned no error, the counters were honest about rows *fetched*, the children
all completed, the parent completed, and no surface would have shown otherwise if they had
not. The identity defect is fixed (migrations 000045, 000048, 000049 — identity-and-keys
⑨). *Corrected 2026-12-21:* this paragraph closed "nothing in the verdict path changed",
which is false. `git log --since=2026-11-15` over the five verdict-path files returns three
commits, all 2026-12-16 — `d61b71f`, `3c81394`, `a7117ca` — and the middle one **introduced
ending 5**. So the verdict path did change, four and a half months after ADR-048, and it
changed for the worse in exactly the dimension this document is about. What survives of the
original point is the part that matters: nothing changed that would make the next silent
data defect of ADR-048's shape *visible*, so it will still be found by hand.

## Detail

<details><summary>⑦ — the five "nothing to do" paths, and the two reasons their message dies</summary>

Found by reading all seven `Process` bodies end to end and taking every `return nil` that
is not the final one:

| Processor | Cite | The message | Why it returned early |
|---|---|---|---|
| `snapshot_sync` | `snapshot_processor.go:69-71` | "No transactions for snapshots" | Zero stored transactions. Note it also **skips `RefreshTodaySnapshot`** (`:88`), so today's row is not reconciled — ledger-rebuild ⑯ |
| `review_sync` | `review_processor.go:54-57` | "No app store slug configured" | `app.AppStoreSlug == ""`, which is a user-set field (durability-and-recovery's class C) |
| `review_sync` | `review_processor.go:70-73` | "No reviews found" | The scrape succeeded and returned nothing |
| `store_sync` | `store_processor.go:89-92` | "No domains to fetch brands for" | No subscription carries a `myshopify_domain` |
| `store_sync` | `store_processor.go:108-111` | "All shop brands already fetched" | Every domain is already in `shops` — the common case, and a legitimate success |

All five write only `Progress{Message: …}`, so `ForceUpdate` persists `0/0` to Postgres
(`progress.go:94`) and the string to Redis (`:87-91`). Reason one it dies: `cleanup` DELs
the key (`worker.go:322` → `progress.go:126`) immediately after the job's terminal write.
Reason two: `GetJobProgress` only reads Redis `if job.Status == processing`
(`queue_sync_service.go:178-179`). Either alone makes the final message unreadable, so there
is no fix that is one change.

The asymmetry worth noticing: "All shop brands already fetched" is a *good* outcome and
"No app store slug configured" is a *configuration gap the user can close*, and the row
these two produce is byte-identical.

**Where I looked, before calling the message's destruction unrecorded:** `DECISIONS.md`
(full-file grep for `progress`, `Cleanup`, `message`), `IMPLEMENTATION_LOG.md`,
`future.md`, `TEST_PLAN.md`, `verification.md`, `DATABASE_SCHEMA.md`, `docs/designs/`
(including `06-sync-pipeline.md` and its sequence diagram), `docs/prds/`,
`docs/developer/31-queue-based-sync-system.md`, `docs/blueprints/SYNC_PIPELINE_BLUEPRINT.md`,
`docs/derivations/` (sync-pipeline ㉔-㉖ cover the dual-write cadence and the client's
reading of the slow endpoint, not the deletion), `docs/DERIVATION_FINDINGS.md`, the
comments in `progress.go` and `worker.go`, and `git log -S 'progress.Cleanup'`. Nothing
records that the final message is destroyed; `docs/developer/31-queue-based-sync-system.md:75`
lists `CleanupCancellation` in the cleanup sequence and does not mention the progress DEL.

</details>

<details><summary>⑪ — the exact sequence a panic skips, and why the heartbeat is the trap</summary>

`processJob` (`worker.go:136-256`) in order: `defer logging.Recover` (:142) → acquire lock
(:147) → initial heartbeat (:182) → `MarkStarted` (:185) → **start heartbeat goroutine on a
context derived from the pool's** (:197-198) → look up the processor (:201) → `err =
processor.Process(ctx, payload)` (:216) → `cancelHeartbeat()` (:219) → the
`MarkCompleted`/`MarkFailed` branch (:228-252) → `cleanup` (:255).

A panic at :216 unwinds to the deferred `Recover` at :142, which calls `recover()`, logs
and returns (`logging/recover.go:30-39`). Everything from :219 down is skipped. Four
things are left behind, in increasing order of how long they last:

1. The **progress key** (2h TTL, `progress.go:67`) — harmless.
2. The **cancel flag**, if one was set (2h TTL, `lock.go:150`) — harmless.
3. The **lock**, which the orphaned goroutine re-extends every hour
   (`worker.go:296-300`) — so the 2h TTL never fires.
4. The **heartbeat**, re-written every 10 minutes by the same goroutine (`worker.go:292-295`).

(4) is what makes it permanent. Both sweeps treat a present heartbeat as alive and
`continue`: `recovery.go:66` on startup and `:212` in the periodic pass. A heartbeat that
is *still being written* is indistinguishable from a healthy job by construction — it is
the only thing the oracle looks at. The grace period and the `age > lockTTL` condition
never come into it.

The consolation is that a restart fixes it: the goroutine dies with the process, the key
expires within 20 minutes, and the next boot's `RecoverOnStartup` re-enqueues the job
(sync-pipeline ⑰). So the failure mode is "stuck until the next deploy", which on a
single-container deployment is a real duration.

**And the restart used to be automatic**, which is the point ⑪'s dated hazard makes:
before `3c81394` (2026-12-16) this panic took the process down, and the supervisor's
restart ran exactly the recovery above. The commit that stopped the crash is the commit
that created the stuck row. Note also that the panic case is the only one of the three
`processing` causes for which no operator action short of a restart works — `StealLock` is
reached only when the holder has no heartbeat (`worker.go:157-169`), and this holder has
one.

Note that this is the *inverse* of the hazard sync-pipeline ⑨ records. That one is about a
panic **in** the heartbeat loop, where the per-tick recover prevents the goroutine dying
and starting a second worker on a live sync. This one is about a panic in the *job*, where
the surviving heartbeat prevents recovery altogether. The same design choice, defensible in
both cases, has opposite consequences depending on which side of it the panic lands.

</details>

<details><summary>⑫ — what a cancelled full sync actually leaves behind</summary>

`CancelJob` (`queue_sync_service.go:227-255`) does three things: refuses a job already
terminal (:233-235), sets the cancel flag on the job and, for a `full_sync`, on every
non-terminal child (:239, :245-253), and finally writes `cancelled` to **the named job
only** (:255).

For the parent that is sufficient. Its `waitForChildren` sees the flag
(`full_sync_processor.go:227-229`), returns `fmt.Errorf("job cancelled")`, and the worker's
cancelled-check (`worker.go:239`) skips `MarkFailed` — leaving the `cancelled` the API
already wrote. This is sync-pipeline ⑮ working as designed.

For a child it is not. The child's processor hits its own checkpoint, returns
`"job cancelled"`, and the worker takes the same branch — skipping `MarkFailed` on a row
that **nothing ever wrote a terminal status to**. `cleanup` then removes the heartbeat and
the cancel flag (`worker.go:320-321`). The row is `processing`, with no heartbeat and no
flag: exactly the signature ⑩'s sweeps are built to reclaim. They do, and the work runs
again — within two hours by the periodic pass (`recovery.go:210-214`) or at the next boot
(`:65-73`).

So "cancel" on a full sync means: the parent stops, the children's rows stay open, and the
children's work is re-run. Nothing records this. The closest the repository comes is
`docs/designs/06-sync-pipeline.md:31`, which says the cancel endpoint "cascades to
children" — true of the flag, and the reason this is easy to miss.

**Where I looked:** `DECISIONS.md` (ADR-023 chose flag-checking over context cancellation
and says nothing about child status), `IMPLEMENTATION_LOG.md`, `future.md`, `TEST_PLAN.md`
(Q-035, marked ✓), `verification.md`, `docs/designs/`, `docs/prds/`, `docs/developer/`,
`docs/blueprints/` (Pitfall 11 covers cancelled-≠-failed for the job itself),
`docs/derivations/` (sync-pipeline ⑮), `docs/DERIVATION_FINDINGS.md`, the comments at
`worker.go:238` and `queue_sync_service.go:245-253`, and
`git log -S 'RequestCancellation'`.

</details>

<details><summary>⑥ — the seven processors, and whether their final count means anything</summary>

The seven are the `Process` methods in `queue/processors/`, enumerated by
`grep -n 'func (p \*[A-Za-z]*Processor) Process(' internal/infrastructure/queue/processors/*.go`
→ `EventProcessor`, `FullSyncProcessor`, `SnapshotProcessor`, `ReviewProcessor`,
`StatusProcessor`, `TransactionProcessor`, `StoreProcessor`. Seven, matching the seven job
types at `entity/sync_job.go:22-30` and the seven `processorRegistry.Register` calls at
`main.go:772-805`.

| Processor | Final `Completed` | Is it work done? |
|---|---|---|
| `transaction_sync` | `len(transactions)` (`:144-148`) | **Yes** — rows fetched and upserted |
| `event_sync` | `len(allEvents)` (`:129-133`) | **Yes** — rows built and upserted |
| `review_sync` | `len(reviews)` (`:104-108`) | **Yes** — rows upserted |
| `snapshot_sync` | `snapshotCount` from the backfill (`:92-96`) | **Yes** — returned by the writer |
| `status_sync` | `len(subscriptions)` (`:135-139`) | **No** — `updated` and `failed` go to the message and the log only |
| `store_sync` | `len(newDomains)` (`:171-175`) | **No** — `totalFetched` goes to the message and the log only |
| `full_sync` | `6`, on both the clean path (`:208-212`) and the partial one (`:199-203`) | **No** — a constant |

Two of the registrations are conditional: `event_sync` on `appEventRepo != nil`
(`main.go:787`) and `review_sync` on `reviewRepo != nil` (`:796`). An unregistered type
still gets a child row and an enqueue from the orchestrator, and the worker then fails it
with "no processor registered for job type" (`processor.go:44`, `worker.go:201-212`) — so a
missing optional repository makes **every** full sync `partial_failure`, permanently, with
the reason only on the child's row. That is a different failure from ⑤'s and reaches the
same place.

</details>

<details><summary>⑨ — what "the Partner API returned nothing" can and cannot mean</summary>

Three distinct upstream outcomes, and only the first two are distinguishable at the row:

1. **An error** — non-200, or a GraphQL `errors` array. Both gates return an error, the
   processor wraps it, the job is `failed` with the message in `error_message`. The 2025-07
   "Invalid API version" 404 is this case, and the constant's comment at
   `shopify_partner_client.go:106-110` is the only place in the repository that records
   having hit it.
2. **A successful empty page** — `edges: []`, `hasNextPage: false`. `FetchTransactions`
   returns an empty slice and nil (`:463-488`), the processor skips the upsert
   (`transaction_processor.go:117-121`) **but still runs the ledger rebuild** (`:130-134`), and
   the job completes `0/0`. For transactions this is honest: the rebuild reads stored rows,
   not fetched ones, so an empty catch-up window is correctly a no-op.
3. **A page whose nodes are all discarded** — `parseTransaction` returns nil for any node
   with no `app` (`:695-697`), which is every `ReferralTransaction`. Discarded nodes are
   **not counted and not logged**: the page log line reports `len(transactions)` after the
   filter (`:479-482`). So "fetched 0 of 100 nodes" and "the page was empty" are the same
   observation.

Outcome 3 is where F94 bites. Because the `appId` variable is not declared in the query
(⑨'s finding), the request returns the organization's whole stream and the only per-app
narrowing is this nil-app filter, which does not narrow by app at all. A partner with two
apps therefore has each app's `transaction_sync` ingest both apps' transactions, stamped
with whichever app triggered the sync — which is the mechanism ADR-048's 88 missing stores
came out of, approached from the fetch side rather than the upsert side. The upsert side is
now keyed `(app_id, …)` per migration 000048 (F4, identity-and-keys), so the rows no longer
collide; they are merely attributed to the wrong app.

`event_sync` has a parallel case. An empty event stream is a successful response, and
`CountInstalls` over it returns `(0, 0)` (`shopify_partner_client.go:1108-1111`), so
`UpdateInstallCount(ctx, app.ID, 0)` fires whenever the stored count differs
(`event_processor.go:120-126`) — zeroing the Apps card's install count on a clean,
`completed` sync. The targeted write exists specifically so a sync cannot clobber user-set
columns (`:121-123`); nothing protects the install count from an empty upstream.

</details>

## The reusable core = 6 pieces

Strip Shopify, Redis and Flutter out and the shape anyone could lift is:

1. **State what your success value asserts, in one sentence, and check it is the sentence
   you meant.** Here it is "the unit of work returned nil". That is a perfectly good
   contract; the failures all come from reading it as "the data is now correct". If the
   sentence is narrower than the claim the UI makes, the gap is the bug, and it is in the
   UI.
2. **A count persisted beside a verdict must be a count of work done, not of work
   attempted.** `N/N` and `0/0` are the two shapes people glance at. A stage that reports
   its input size is reporting that it ran, which the status already said.
3. **The reason a result was empty is part of the result, so it needs a durable column.**
   A reason that lives only in an ephemeral progress channel is destroyed by the same
   cleanup that marks the job done — and doubly so if the read path for it is gated on the
   job still running.
4. **A parent's status must aggregate every non-success its children can hold, not just
   the one named `failed`.** Enumerate the child's state space and handle it exhaustively;
   a scan written as `== failed` silently reclassifies every state added later.
5. **"Running" and "abandoned" cannot be the same status.** If liveness lives in a
   side-channel that no read path consults, then the only consumer of liveness is the
   recovery sweep, and a bug that defeats the sweep is invisible to everyone else.
6. **A panic handler that keeps the worker alive must also close out the work.** Recovering
   at the loop keeps the pool; recovering *around* the unit of work skips its finalisers.
   The dangerous version is the one whose liveness signal is a goroutine the recover
   outlives — then the recovery mechanism reports the dead job as healthy.

## What this does not include

- **How a sync is executed.** The enqueue, the two pools, the Lua lock, the heartbeat
  writer, the three waves and the two-pass recovery are
  [`sync-pipeline.md`](sync-pipeline.md) ①-㉗. ②, ⑩ and ⑫ cite its steps and stop. The
  "Bug N" numbering and its lost mapping are that document's centrepiece, not this one's.
- **Whether the numbers a successful sync produced are right.** A `completed` row says
  nothing about the amount on the transaction; that is
  [`earnings-and-fees.md`](earnings-and-fees.md), [`plan-and-price.md`](plan-and-price.md)
  and [`ledger-rebuild.md`](ledger-rebuild.md). The ADR-048 precedent above is the one
  place the two subjects touch.
- **How old the number on screen is.** "Completed at 03:00" and "what the Dashboard is
  showing you now" are different questions —
  [`freshness-and-refresh.md`](freshness-and-refresh.md), whose ⑱ corrects this chain's ⑬.
- **Whether the rows a sync wrote are attributed to the right app, shop or subscription.**
  ⑨'s F94 is a fetch-side note on a subject owned by
  [`identity-and-keys.md`](identity-and-keys.md) and F82.
- **What happens when a dependency is absent at boot.** A sync that cannot start because
  the encryptor or Redis is missing produces no verdict and no error anyone sees — that is
  [`degradation-policy.md`](degradation-policy.md) and F53, reached in
  [`durability-and-recovery.md`](durability-and-recovery.md) ⑥.
- **Retries.** There is no retry count, no dead-letter queue and no backoff for a job that
  failed on its own merits; sync-pipeline's closing section says so, and ADR-046's D1 is
  the open question. ⑧ records the one place a hard-fail threshold was considered and
  deferred.
- **Webhooks, pushes or emails about a sync.** Nothing emits any. The product alerts that
  do exist are about merchants churning, not about the pipeline — ⑮.
- **The ledger rebuild's own atomicity.** F10 is fixed; whether a reader can observe the
  rebuild mid-flight is ledger-rebuild's subject, and a sync that crashes inside it still
  reaches this chain's verdict path by one of the twelve sites.
