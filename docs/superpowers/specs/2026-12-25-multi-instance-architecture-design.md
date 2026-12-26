# Multi-Instance Backend Architecture

**Status:** design, awaiting approval.
**Verified against:** `backend/` at `main` (0d0d583), 2026-12-25.
**Revision 2** — revision 1 was reviewed and materially corrected. See §10.

**Goal:** run the LedgerGuard backend as N instances — safely, with each role scaled
independently — instead of the single `ledgerguard-api` container it runs as today.

---

## 1. The target shape

One binary, three roles, selected by config. Each role scales on its own axis.

```
                    nginx (checkoutmate, shared)
                             │
              ┌──────────────┴──────────────┐
              │                             │
        api × N                       (no HTTP traffic)
   stateless HTTP only          ┌──────────────────────┐
   no schedulers                │  worker × N          │
   no worker pools              │  Redis queue consumer │
   no recovery sweep            │  all Partner API I/O  │
              │                 │  owns recovery        │
              │                 └──────────────────────┘
              │                             │
              │                 ┌──────────────────────┐
              │                 │  scheduler × N       │
              │                 │  exactly ONE active    │
              │                 │  (Redis lease)         │
              │                 └──────────────────────┘
              │                             │
        ┌─────┴─────────────────────────────┴─────┐
   Postgres (1)                              Redis (1)
   migrations run by a                  locks, queue, leases,
   one-shot job, not here               rate-limit tokens
```

**Why three roles and not two.** `worker` and `scheduler` have opposite scaling rules.
A queue consumer is safe at N by construction — Redis `BRPOP` hands each payload to
exactly one consumer, and `queue/lock.go` serialises per `(appID, syncType)`. A
scheduler is a *producer* with no such arbiter: N schedulers produce N copies of each
tick. One process would force the stricter rule onto both.

**Why `scheduler × N` rather than `× 1`.** One replica is correct but has no failover:
if it dies at 02:50 the night is lost. N replicas contending for one Redis lease gives
correctness *and* failover for the price of one key.

**Why `api` does not run the recovery sweep.** See §4.11 — it is destructive and
unsynchronised, and it is the one thing in scope that can admit two workers to one
app's critical section.

---

## 2. Why each role scales the way it does

| Role | Replicas | Bound by | Notes |
|---|---|---|---|
| `api` | N, freely | Postgres connections, RAM, Firebase calls | §6 |
| `worker` | N, **after §4.2** | Shopify **3 req/s** per org | N today = 3N req/s |
| `scheduler` | N, one active | nothing — the lease elects | Standby replicas cost ~nothing |

**The rate figure is 3, not 4.** `DefaultRateLimiterConfig` says 4
(`shopify_partner_client.go:48`), but `main.go:233` applies
`external.WithRequestsPerSecond(cfg.Shopify.RateLimitRPS)` **unconditionally**, and that
default is `3.0` (`config.go:175`). `WithRequestsPerSecond` also overwrites burst —
`c.config.BurstSize = int(rps)` (`:147-151`) — so live behaviour is **3 req/s, burst 3**,
deliberately under Shopify's ceiling. Two in-repo comments still say 4
(`full_sync_processor.go:36-37`); they are stale and should be corrected. *Shopify's own
documented limit carries no citation anywhere in this repo and should be confirmed from
Shopify's docs before §4.2 is built.*

Scaling `worker` without §4.2 does not make syncs faster — it makes them 429.

---

## 3. What is genuinely stateless — and how that was established

> **Revision 1's version of this section was not an audit.** It was a table of
> assertions, one of which ("recovery cannot stomp a live job — correct") was false and
> is now §4.11. This revision states the method so the claim can be re-run.

**Method.** `grep` for `init()` (zero in tree), `sync.Once` (one —
`fx_rate_scheduler.go:91`, shutdown idempotency only), package-level `var` (all error
sentinels, read-only lookup tables, interface assertions, compiled regexes, or generated
gqlgen metadata — none authoritative), and local filesystem writes
(`os.Create`/`WriteFile`/`TempFile`/`sqlite` — zero non-test hits). Then each long-lived
struct field reachable from the `api` role was checked individually.

**Per-process state that is correct at N:**

| Component | Why |
|---|---|
| Audit buffer | Per-process `inFlight` + `Flush` at shutdown is the right scope (`audit_service.go:29-96`) |
| Progress tracker | Its maps are write *throttles*, not state; authority is the Redis hash (`queue/progress.go:32-46`) |
| Chat SSE | No server session, no `Last-Event-ID`; any instance serves any stream (`chat/handler.go:16-27`) |
| Webhook URL-token auth | Stateless, fails closed (`webhook_identity.go:62-88`) |
| Idle timeout | A number served by `GET /me`; enforcement is client-side |

**Dead packages — recorded so nobody "fixes them for N".** Both have **zero importers
outside themselves**: `internal/infrastructure/observability` (so there is no `/metrics`
endpoint and no Prometheus scrape to label — revision 1 cited this as its one piece of
positive evidence, which was worthless) and `internal/infrastructure/cache`
(in-memory OAuth CSRF state at `oauth_state_store.go:21-25`, carrying its own
"should be replaced with Redis" comment).

**What this section does NOT cover:** webhook handler idempotency (§4.12), Firebase
(§6), and recovery (§4.11). Those are defects, not stateless components.

---

## 4. What must change

Ordered by phase in §7. Numbering is stable across revisions.

### 4.1 Role selection — the enabling change

Add `Role` to `config.Config` (`config.go:14-29`), `ROLE` env var, values
`api` | `worker` | `scheduler` | `all`. Default `all` = today's behaviour exactly, so the
change ships without altering the running deployment.

`main.go` is 1297 lines in one `run()`, but already gates subsystems on config
(`:318-321`, `:879`, `:979`, `:989`). Role gating follows that pattern — additive.

Two consequences, both must be accepted:

- **Admin triggers become async.** `admin.go:307` and `:382` call
  `notifSched.RunForHour(...)` and `catchupSched.RunOnce(...)` *synchronously inside the
  request*, returning counts. Under a role split those pointers are nil (the handlers
  guard at `:287`, `:362`, so they fail cleanly). They become Redis-published triggers,
  and the responses become `202 Accepted` with a job id.
- **Non-`api` roles still need an HTTP listener for `/health` only.**
  `docker-compose.cohost.yml:135-139` probes `wget http://localhost:8080/health` and
  `api` is a `depends_on: service_healthy` target; a listener-less role cloned from that
  block is permanently unhealthy. Decision: keep a listener on every role, serving
  `/health` alone for non-`api`.

### 4.2 Distributed Partner API rate limiting — gates `worker × N`

**This is the largest piece of new work and the only one with no pattern in the repo to
copy.** Revision 1 specified it in one sentence, which was not enough to build from.

What the current limiter does (`shopify_partner_client.go:56-115`, `:177-230`, `:311-320`):
one client per process built at `main.go:238`; `limiters map[string]*tokenBucket`
(`:118`) behind an `RWMutex` with double-checked lazy create (`:179-205`); buckets
**start full**, so a newly-created per-org bucket grants 3 immediate requests; `wait()`
is a **poll loop, not a reservation** (`:75-97`) — take a token or sleep a fixed ~333 ms
and retry, with no fairness, deadline or bound; and retry/backoff is **local and does
not feed back into the bucket** (`:270-298`) — on 429 the one goroutine backs off while
every other instance keeps firing.

A Redis version must decide all of the following. Each can independently make the result
worse than today:

1. **Fail-open or fail-closed on a Redis error.** Fail-open = a Redis blip produces an
   unbounded 429 storm against the partner org. Fail-closed = a Redis blip kills the
   nightly for every tenant. No default can be inferred: the precedent at `main.go:613-615`
   is *degrade to per-process*, which is exactly the behaviour this section exists to remove.
   **Proposed: fail-closed with a bounded retry**, because a 429 storm against a partner
   org risks the API access the whole product depends on. Operator's call.
2. **Fleet-global vs per-instance burst**, and the initial fill on key creation. A Lua
   bucket with `maxTokens = 3` is a *fleet-wide* burst of 3 — a behaviour change from
   today's per-process 3, and the correct one, but it is a change.
3. **Where the rate comes from.** `WithRequestsPerSecond` couples rate and burst and is
   applied once at construction from one env var. A per-org bucket needs the rate stored
   per key or passed per call if a partner account ever gets its own ceiling.
4. **The wait strategy.** Today's 333 ms poll is a mutex and free. In Redis it is a
   network round trip per poll per blocked goroutine. With `QUEUE_NUM_WORKERS=3` +
   `FULL_SYNC_WORKERS=1` (`compose:123-124`), N=3 gives 12 pollers against one Redis that
   also serves locks, heartbeats, the queue and the API limiter. **Proposed: Lua returns a
   precise wait-until so each caller sleeps exactly once.**
5. **429 feedback — this is what makes it distributed rather than a bucket that happens
   to live in Redis.** A 429 means the *shared* budget was exceeded; a fleet-wide penalty
   (drain the bucket, or a `Retry-After` key the script honours) is required.
6. **The empty-org key.** `executeWithRetry` falls back to the process-global
   `c.rateLimiter` when the org id is unset (`:219-224`). Four processors set it
   (`transaction_processor.go:94`, `event_processor.go:87`, `status_processor.go:79`,
   `sync_service.go:224`); anything through `AppHandler` (`main.go:242`) does not. There
   are two budgets today and the key shape must cover both.
7. **`childWaitTimeout` must be re-derived.** `status_sync` makes one Partner API call
   **per subscription, serially** (`status_processor.go:98`) and runs as a Wave 2 child of
   `full_sync`. The parent blocks in `waitForChildren` with `childWaitTimeout = 2 * time.Hour`
   (`full_sync_processor.go:39`), whose own comment at `:36-37` budgets against the per-org
   rate. A fleet-wide bucket means each app's `status_sync` queues behind every other
   app's, so a wave that took 40 minutes at N=1 can exceed 2h at N=3 — and the parent then
   **abandons its children** (ADR-060) and the nightly fails. `childWaitTimeout` also
   equals `lockTTL` (`lock.go:13`), so both expire together. **Introducing a shared limiter
   without changing this timeout converts a throughput ceiling into a nightly-sync failure.**
8. **Cost vs request count.** The Partner API is GraphQL; whether the bucket decrements
   per request or per query cost is unresolved.

### 4.3 Scheduler leases — gates `scheduler × N`

One Redis key per scheduler, `lg:sched:lease:<name>`, `SET NX PX`, renewed each tick,
released on shutdown. Semantics already exist in `queue/lock.go`; a lease is a narrower
case.

**A tick must re-check the lease mid-loop.** `daily_catchup.enqueueAll` and
`SyncScheduler.syncAll` walk every partner and every app; a lease lost at minute 4 of 7
otherwise yields two concurrent passes. Specify: TTL = 3 × renewal interval, renewal on
every loop iteration, and the loop aborts when a renewal returns false.

| Scheduler | At N without a lease | Also needs |
|---|---|---|
| `fx_rate` | safe — watermark + append-only | nothing |
| `audit_retention` | safe — `DELETE WHERE created_at < cutoff` | nothing |
| `notification` | **N copies of every daily summary** to Slack and every device | §4.4 |
| `daily_catchup` | double-enqueue — no unique index on `sync_jobs` | §4.5 |
| `sync_scheduler` | no lock manager anywhere in `sync_service.go` | §4.6 |

### 4.4 `sent_notifications` dedupe table

`notification_scheduler.go:30` keeps `lastCheckedHour` in memory and `SendDailySummary`
(`notification_service.go:215-265`) only reads prefs and device tokens before firing
Slack + FCM. Nothing on the path is idempotent; the only relevant UNIQUE is
`notification_preferences.user_id` (`migrations/000009:4`).

New table, inserted before send. Three things revision 1 left unspecified:

- **Grain.** The scheduler is hour-grained (`RunForHour(hour)`), so the key is
  `(user_id, app_id, sent_date, hour, kind)`, not day-grained.
- **Send failure.** `SendDailySummary` returns `lastErr` from Slack and FCM. Insert-first
  means a failed send loses that summary permanently; insert-after means nothing is
  idempotent. Decision: **insert first, delete the row on a total failure**, so a partial
  failure does not re-spam and a total failure retries.
- **The admin trigger is not a bug.** Revision 1 claimed this table "closes an existing
  hole: the admin `RunForHour` trigger currently re-sends everything." Wrong —
  `POST /admin/notifications/daily-summary?hour=N` (`admin.go:286-313`) **exists in order
  to re-send**, with its own audit action (`:302`). Deduping it makes it a no-op. It needs
  a `?force=true` parameter that bypasses the table.

*Schema change — requires confirmation under CLAUDE.md §6.*

### 4.5 `daily_catchup` → watermark

Today `daily_catchup_scheduler.go:95-98` returns immediately when
`now.Hour() != targetHour`, and `lastRunDate` (`:32`) is an in-memory field. So:

- a process down across the whole of hour 3 skips that night with no catch-up;
- `lastRunDate` is set *before* the per-app loop, so one app's `DuplicateActiveJobError`
  costs that app its whole night (its own comment at `:192-196` says so).

Both are live bugs **at one instance**.

Unlike `fx_rate`, there is no data table to read a watermark off — `fx_rate` reads
`LatestRateDate` from `fx_rates` itself (`fx_rate_scheduler.go:165`), and "the nightly
ran" has no such artefact. So this needs **a new `scheduler_runs` table or column**
(a second schema change, which revision 1 did not list), and the write must be a
conditional `UPDATE … WHERE last_run_date < $today` whose rowcount gates the loop. A
read-then-write watermark is no safer at N than `lastRunDate`.

*Schema change — requires confirmation under CLAUDE.md §6.*

> **Corrected 2026-12-25 (ADR-071).** Delivered as a read-then-write, not the
> claim-first, rowcount-gated shape this paragraph called for:
> `DailyCatchupScheduler.check()` reads `LastRunDate` to gate whether to run at all,
> then runs the per-app sweep, then calls `ClaimRun` **after** the loop completes
> (`daily_catchup_scheduler.go:150-192`). That ordering is deliberate and is NOT the
> same tradeoff as the old in-memory `lastRunDate`: claiming first (this paragraph's
> proposal) means one app's `DuplicateActiveJobError`, or the process dying mid-loop,
> leaves the watermark advanced while other apps were never enqueued — and nothing
> ever retries them that day. Claiming after means a partial run leaves the watermark
> unclaimed, so a later tick the same day retries the whole night.
>
> This sentence's core claim — "a read-then-write watermark is no safer at N than
> `lastRunDate`" — is still correct in one specific sense and should not be read as
> fully refuted: the chosen shape does **not** close the race between two instances
> both reading "not yet run today" and both entering the per-app loop before either
> calls `ClaimRun`. What it buys instead is (1) correctness in the single-instance and
> normally-spaced-multi-instance case, via the read-gate stopping every later tick, and
> (2) a bounded, harmless failure mode if the race does occur — a duplicate sweep for
> one day, absorbed by `DuplicateActiveJobError` and the queue's own lock manager
> downstream, not data corruption. Full N-instance exactness would need this
> paragraph's original claim-first, rowcount-gated write PLUS a way to un-claim on
> partial failure, which was out of scope for this task; see `future.md`.
> `TestCatchupDoesNotRunTwiceInOneDay` exercises only the single-instance,
> repeated-tick case — three sequential `check()` calls cannot model two instances
> racing within one tick window, and its comment was corrected to say so.

### 4.6 `sync_scheduler`

Behind `if !cfg.Queue.Enabled` (`main.go:318-321`), dead on the live box because
`QUEUE_ENABLED` defaults true in both the config and `compose:122`. It drives the
pre-queue `SyncService` path, which contains **no lock manager at all**
(`grep -c lock internal/application/service/sync_service.go` → 0). One env var from
starting a scheduler with no mutual exclusion.

**DECIDED 2026-12-25: guard, do not delete.** The scheduler refuses to start and the
process exits with a clear message naming `QUEUE_ENABLED`, rather than starting a sync
loop with no mutual exclusion.

Scope note, because "delete" was ambiguous when the option was offered: only
`SyncScheduler` is dead. `SyncService` itself is live — `main.go:315` builds the sync
handler from it and `:1116` uses it as `appHandler.SetSyncTrigger`'s fallback. A delete
would have removed ~40 lines of scheduler, not the service.

Rationale for guarding over deleting: a recorded reason is reversible, a deletion needs
git archaeology to recover — the operator's own standing preference on this project. The
guard costs three lines against forty deleted, and it converts a silent hazard into a
loud refusal, which is the actual goal. The argument for deleting — that the
"run without the queue" fallback is not real, since the queue needs only Redis from the
same compose file that already provides Postgres — remains true and is recorded here
rather than acted on.

### 4.7 Unique worker identity

`main.go:946`/`:952` pass the literals `"regular"`/`"full"`; `worker.go:64` builds
`fmt.Sprintf("%s-worker-%d", wp.name, i)`. Every container produces an identical set.
That string is the ownership token in all three Lua scripts (`lock.go:63-68`, `:79-84`,
`:96-103`).

The collision does not by itself admit two workers to one app's critical section — the
lock key is per `(appID, syncType)` and the steal is heartbeat-gated. It is harmful as a
*compounding* factor: after any steal the new holder's token is byte-identical to the
still-running old holder's, so the old worker successfully renews a lock it no longer
holds and, on finish, `ReleaseLockIfOwner` (`worker.go:394`) deletes the **new** holder's
live lock, admitting a third.

Fix: hostname or boot UUID in the prefix. One line.

### 4.8 Migrations move out of boot

Every process runs `migrator.Up()` at startup (`main.go:95-104`). golang-migrate's
Postgres driver takes `pg_advisory_lock` and waits indefinitely, so N boots serialise
rather than race — but each loser blocks in `Up()` with no timeout and no log line
explaining the hang.

Move to a one-shot Compose job that must exit 0 before the other roles start.

### 4.9 Fail the boot on a schema mismatch — **independent of N**

`main.go:100` downgrades a failed migration to `zap.L().Warn("failed to run migrations")`
and keeps serving. `health.go:91`'s `default:` branch then reports
`"schema": "migrated (vN)"` with a **200** for a schema that is cleanly applied but
behind the binary. The process serves on the wrong schema and fails only on endpoints
touching the new columns — whatever shipped most recently.

Embed the expected migration version at build time; compare it in `Up()`'s error path and
in `/health`.

**The comparison must be `binary_version <= db_version`, not `==`.** Revision 1 said
"on mismatch" and was unbuildable: during any rolling deploy — the entire point of §4.10
— old replicas necessarily run against a newer schema. Equality makes every old replica
suicide the instant the migration job lands. `<=` catches the case this section exists
for (binary ahead of schema) and tolerates the forward-compatible one. It does **not**
protect against a destructive migration; that remains a deploy-discipline problem.

**Honest scoping.** `health.go:87-90` already fails 503 on `dirty`, and dirty-version
recovery is what `docs/GCP_SETUP_LOG.md` §12 documents. The genuinely uncovered case is
*clean but behind*, which needs a migration to fail for a non-dirty reason. So this is
the highest-value item **that costs almost nothing** — not the highest-value item.

### 4.10 Deployment mechanics

| Item | Today | Change |
|---|---|---|
| `container_name: ledgerguard-api` | `compose:45` — blocks `--scale` outright | Remove |
| `MaxConns = 25`, `MinConns = 5` | hardcoded `postgres.go:21-22` | Config; budget against `max_connections` |
| `mem_limit: 768m` | `compose:50` | Per-replica — 3 × api = 2.3 GB on a shared box |
| `stop_grace_period` | **absent from all of `deploy/`** | Required — see §4.13 |
| nginx | `proxy_pass http://ledgerguard-api:8080;` | See below |

**nginx needs more than a table cell.** `deploy/cohost/nginx-ledgerguard.conf:31` is a
bare literal host in `proxy_pass`, which nginx **resolves once at config load and caches
forever** — Compose DNS round-robin will not be picked up. It needs
`resolver 127.0.0.11 valid=10s;` plus a variable `proxy_pass`, or enumerated replica
names. Open-source nginx has no `health_check`, so a replica that §4.9 has not killed
keeps receiving traffic. **And this nginx belongs to checkoutmate — a different product's
production ingress.** That makes it a cross-product change requiring its own care.

**Connection budget — this bites in phase 2, not phase 3.** At 25 max / 5 idle per
process, phase 2's end state (`api×1 + worker×1 + scheduler×N + migration job`) is
already ≥4 processes = 100 max against a default `max_connections=100` in a 512 MB
container. Phase 2 exhausts the pool on its own.

### 4.11 Lock the recovery sweep — **the top correctness item**

> Revision 1's §3 said recovery "cannot stomp a live job. Correct." **That is false**,
> and it is the only thing in scope that can admit two workers to one app's critical
> section. Found by the builder check re-running the enumeration rather than reading the
> row.

`main.go:941` calls `recoveryService.RecoverOnStartup(ctx)` **unconditionally on every
boot**; `StartPeriodicRecovery` then repeats the sweep every 10 minutes in every process.
`grep -rn 'pg_advisory\|AdvisoryLock\|leader\|LeaderElect' internal/ cmd/` → **zero
hits**. There is no leader election anywhere in the codebase.

The defect is that the gate and the destructive action are in **different passes**:

```
recovery.go:73   hasHB, err := rs.lockManager.HasHeartbeat(...)   // first pass: READ
...
recovery.go:98   _ = rs.lockManager.ForceReleaseLock(...)          // second pass: DEL
```

`ForceReleaseLock` is `rs.client.Del(ctx, key)` with no owner check (`lock.go:113-116`) —
not the Lua compare-and-delete that §3 credited it with.

So: N instances boot together (a `docker compose up -d --build` — the documented
redeploy). No job has a heartbeat, because every process just died. All N build the same
stale list. Instance A wins `MarkPendingIfProcessing` (`sync_job_repository.go:231-242`
— `RowsAffected()==0` → `ErrStatusConflict`, so the *re-enqueue* really is serialised,
and that part is sound), A's worker acquires the lock. Instance B, three seconds behind,
is already past its `HasHeartbeat` read and executes `ForceReleaseLock`, **deleting A's
live lock.** A third worker is now free to enter.

The pending path is worse and is not conditional at all (`recovery.go:121-164`): it
builds a payload inline and `Enqueue`s it with no status guard, no age check, and — unlike
`recoverOrphanedPending` (`:320+`, which checks Redis membership first for exactly this
reason, per its comment at `:316-319`) — **no check that the payload is already queued.**
Redis is RDB-persisted on `lg_redisdata`, so the queue survives a restart: this
double-enqueues at N=1 and N-times-enqueues at N.

Three changes: (a) make recovery a `worker`-role-only subsystem; (b) wrap each sweep in a
Redis lease so only one worker sweeps; (c) replace `ForceReleaseLock` with a
compare-and-delete against the holder read in the same pass, or re-check `HasHeartbeat`
immediately before the `DEL`.

### 4.12 Webhook idempotency

> Revision 1 did not contain the word "webhook". This section is the builder check's
> finding, verified.

- **Shopify webhooks are off by default** and mounted only under
  `cfg.WebhookVerifyEnabled` (`router.go:162`), with `WEBHOOK_VERIFY_MODE` defaulting to
  `off` (`config.go:496-518`). Five of six endpoints are dark. That is the mitigating fact.
- **The Razorpay webhook is live and ungated** — `r.Post("/webhooks/razorpay", ...)` under
  only `if cfg.BillingHandler != nil` (`router.go:173-176`). `HandleWebhookEvent` →
  `updateUserPlanTier` is a read-modify-write of a whole `users` row
  (`billing_service.go:397-407` → `user_repository.go:110-128`, writing `email`, `role`,
  `plan_tier`, `onboarding_completed_at`) with no transaction, no row lock, no version
  column. Two concurrent deliveries on two instances = last-writer-wins across four
  columns. **This is billing state.**
- **No delivery-id dedupe anywhere.** `X-Shopify-Webhook-Id` is captured into
  `WebhookEvent.WebhookID` at `webhook.go:61, 92, 117, 142, 167` and **read nowhere** —
  grep confirms the only other occurrences are the field declaration and its comment.
  Razorpay's event id is never parsed at all.
- `PostgresSubscriptionRepository.Upsert` is whole-row last-writer-wins
  (`subscription_repository.go:97-100`), and the Shopify handlers are four unprotected
  read-modify-write sequences through it. A concurrent uninstall and subscription-update
  yields a row that is soft-deleted *and* ACTIVE/SAFE, because `deleted_at` is `COALESCE`d
  (`:67`) while `status` is not. **The same `Upsert` is called by `status_processor.go:112`**,
  so Wave 2 and a webhook can clobber each other once webhooks are on, even today.

Minimum: a `processed_webhooks (provider, delivery_id)` unique insert at handler entry,
and `updateUserPlanTier` moved into a transaction with `SELECT … FOR UPDATE`.

*Schema change — requires confirmation under CLAUDE.md §6.*

> **Corrected 2026-12-25 (ADR-072).** Delivered instead as a single
> `UPDATE ... FROM (SELECT ...) ... RETURNING` statement
> (`PostgresUserRepository.UpdatePlanTier`, `user_repository.go:110-145`) rather than a
> transaction wrapping a `SELECT ... FOR UPDATE`. This is a better choice, not merely a
> different one: a single statement gives Postgres the same row-serialization
> guarantee a `SELECT ... FOR UPDATE` transaction would, with one round trip instead of
> two and no explicit transaction lifecycle to manage. See ADR-072 for the one thing it
> does NOT guarantee (the reported "previous" tier under a specific overlapping-write
> race, which is informational only and not load-bearing for correctness).

### 4.13 Graceful shutdown

`stop_grace_period` is **absent from all of `deploy/`** (zero hits), so Docker's default
applies: SIGTERM → 10s → SIGKILL. The sequence (`main.go:1230-1295`) is: worker pools
stop first with an **unbounded `wg.Wait()`** (`worker.go:75-81`), then schedulers (each
also an unbounded wait on an in-flight tick), *then* the 30s `shutdownCtx` is constructed
(`:1269`), *then* `server.Shutdown`, *then* the audit flush with a separate 10s budget
against a 15s `auditWriteTimeout` (`audit_service.go:21`). The HTTP server keeps
accepting throughout steps 1-4.

Nothing is lost outright — terminal status writes derive from `context.Background()` so
cancellation cannot skip them (`worker.go:186`, `:258`, `:274`), and an interrupted job is
deliberately left `processing` with its lock released for recovery to reclaim
(`:279-286`). But that hands every drain straight into §4.11. And a SIGKILL *before*
`cleanup` runs leaves the heartbeat key alive for `heartbeatTTL = 20m` (`lock.go:14`),
during which the job is unreclaimable.

Also: `AuditRetentionScheduler` is started without keeping the handle (`main.go:981`) and
is never stopped; `redisClient.Close()` is never called; `dequeueTimeout = 5s`
(`worker.go:19`) means an idle worker takes up to 5s to notice cancellation; and Mixpanel
`Track` is a bare `go c.send(...)` (`mixpanel_client.go:55`, `:67`) covered by no
`WaitGroup`, so analytics drop on every drain.

`stop_grace_period: 120s` is one line of YAML and is a prerequisite for N instances
draining.

---

### 4.14 Documentation and diagrams

Not a cleanup pass at the end — the architecture is not delivered until the documents a
future reader trusts describe it. Two kinds of work, and the first is the urgent one.

**(a) Documents this work proved STALE.** These are wrong *today*, independently of
whether any phase ships. A reader acting on them is misled right now.

| File | What is wrong | Correct value |
|---|---|---|
| `docs/developer/03-shopify-partner-integration.md:153` | "Rate limit is 4 req/s per partner" | Live is **3** (`main.go:233` ← `config.go:175`) |
| `docs/developer/05-transaction-sync-engine.md:83,103` | "4 requests/second" (twice) | Same |
| `backend/internal/infrastructure/queue/processors/full_sync_processor.go:36-37` | Comment says 4 req/s, and it is the comment that justifies `childWaitTimeout` | Same — and §4.2.7 changes the derivation |
| `docs/MUST_FIX_FINDINGS.md:49` | Lists "Ledger rebuild is not atomic" as **open**, citing `ledger_service.go:98-109` | Fixed — `ReplaceForApp` is one transaction (`subscription_repository.go:114-140`) |
| `docs/derivations/sync-pipeline.md:194` | Diagram node says "non-atomic" | Same |
| `CLAUDE.md` §8 | Describes the rebuild as delete-then-replay with no mention of `ReplaceForApp` | Same |

The two `4 req/s` claims are why revision 1 of this document got the number wrong: the
figure was read from the docs and the struct literal rather than the wiring. A stale doc
propagated into a design. Fix these first.

**(b) Documents each phase must update.** Per CLAUDE.md's pre-commit checklist, which
already requires most of these — listed here so no phase can claim completion without them.

| Artefact | Phase | Change |
|---|---|---|
| `docs/C4_current.puml` | 2 | One container becomes three (`api`/`worker`/`scheduler`) + the migration job; Redis gains the lease and token-bucket responsibilities |
| `docs/C4_planned.puml` | 2 | Converge with `_current` or state why it differs |
| `docs/SEQUENCE_current.puml` | 1, 2 | Recovery sweep under a lease (§4.11); admin trigger becomes async (§4.1) |
| `docs/ER_current.puml` | 1, 2 | `scheduler_runs`, `sent_notifications`, `processed_webhooks` |
| `DATABASE_SCHEMA.md` | 1, 2 | The three migrations |
| `DECISIONS.md` | 1, 2, 3 | One ADR per non-trivial choice: three roles not two; fail-closed on Redis; `<=` not `==` for the schema guard; `sync_scheduler`'s fate |
| `TAD.md` | 2 | Process topology, role selection, what each role may and may not touch |
| `docs/prds/06-sync-pipeline.md` + `docs/designs/06-sync-pipeline.md` | 1, 3 | Recovery is not safe at N; the shared limiter; the re-derived `childWaitTimeout` |
| `docs/prds/09-notifications.md` + `docs/designs/09-notifications.md` | 2 | Dedupe table and the `?force` escape |
| `docs/prds/16-billing.md` + `docs/designs/16-billing.md` | 1 | Razorpay webhook idempotency and the transaction (§4.12) |
| `docs/derivations/durability-and-recovery.md` | 1 | §4.11 — the gate and the delete are in different passes |
| `docs/derivations/shopify-webhook-ingress.md` | 1 | No delivery-id dedupe exists (§4.12) |
| `docs/DISASTER_RECOVERY.md` | 1 | Redis AOF changes what a Redis loss costs |
| `deploy/cohost/README.md` | 2 | Redeploy is no longer one container; migration job ordering |
| `TEST_PLAN.md` | all | Scenarios per §4.11, §4.3, §4.12 |
| `docs/blueprints/SYNC_PIPELINE_BLUEPRINT.md` | 1 | It advertises distributed locking as a solved pattern; §4.11 is a 15th pitfall |
| `prompts.md`, `verification.md`, `IMPLEMENTATION_LOG.md` | all | Per CLAUDE.md workflow |

**(c) `docs/superpowers/specs/` is not a documented location.** CLAUDE.md's file-structure
table and doc-update table do not mention it, so this document lives somewhere the project's
own conventions do not describe. Either add the directory to CLAUDE.md or move specs under
`docs/plans/`. A design doc nobody's index points at is the same failure as chat scrollback.

**Diagram audit.** CLAUDE.md defines `run diagram audit` against
`docs/prompts/diagram-audit-prompt.md`. Run it at the end of phase 2, when the container
count actually changes — not per-commit.

---

### 4.15 Derivations

`docs/derivations/` holds the project's dependency arguments — *why is this piece here*,
and backwards, *what breaks if you remove it*. This work produced three chains that do not
exist there, and the absence of two of them is traceable to specific defects found above.

**MUST HAVE — `process-topology.md`.** The argument for three roles. This is the chain the
whole design rests on, and it currently exists only in a design doc and a chat message:

```
① WANT: the operator runs more than one copy of the backend
        └─ need: every piece of work happens exactly once across all copies
           ⟹ ADD: nothing yet — this is the obligation the rest of the chain discharges

② WANT: a sync job runs once even though N copies could pick it up
        └─ need: an arbiter that hands each unit of work to exactly one consumer
           ⟹ ADD: the Redis list + BRPOP consumer
              internal/infrastructure/queue/worker.go:83-129

③ WANT: the nightly fires once even though N copies hold the same clock
        └─ need: a scheduler is a PRODUCER — nothing downstream can arbitrate a tick
                 that was never meant to exist, so exclusivity must happen before it
           ⟹ ADD: a Redis lease per scheduler (§4.3 — NOT BUILT)

④ WANT: both of the above in one deployable
        └─ need: ② scales freely and ③ must not — one process cannot hold both rules
           ⟹ ADD: the ROLE split, api | worker | scheduler (§4.1 — NOT BUILT)

CONSUMER: the operator, who scales each role on its own axis and can reason about
          what a second container of each would duplicate.
```

Step ③ is the load-bearing one and the reason the split is not arbitrary: **a consumer can
be made safe after the fact, a producer cannot.** Write it with the cites filled in and the
unbuilt steps marked, per the derivations skill.

**MUST HAVE — `mutual-exclusion.md`.** What guarantees that two workers never rebuild one
app's ledger at the same time — the lock, its TTL, the heartbeat, the steal, the recovery
sweep, and the ownership token — as one chain, with what each ADD defends against and what
breaks if it is removed.

This is the derivation whose absence produced §4.11. `sync-pipeline.md` describes "locks and
heartbeats" as part of one subsystem's story; nothing anywhere states the *exclusivity
argument* end to end. Had it existed, the step whose ADD is `ForceReleaseLock` would have had
to say what it defends — and the answer, "it unconditionally deletes a key it has not
checked, two passes after the check", does not survive being written down. Revision 1
instead asserted "correct" in a table row.

**GOOD TO HAVE — `rate-limit-budget.md`.** How a Partner API call gets permission to leave
the process: the configured rate, where it is overridden (`main.go:233` silently replaces the
struct default), the per-org bucket, the burst coupling, the local-only 429 backoff, and the
`childWaitTimeout` that is budgeted against all of it (`full_sync_processor.go:36-39`).

Also traceable to a specific defect: the number appears in six places (two config, one struct
literal, two developer docs, one code comment), **two of which are wrong** (§4.14a), and the
timeout derived from it is never connected to it in any document. Revision 1 of this design
read the wrong one. A chain ending in a `CONSUMER:` line that names `childWaitTimeout` makes
§4.2.7's trap visible before it is built rather than after.

**Per the derivations skill, each is reviewed by a fresh reader before it is published** —
every derivation written for this repo so far has had a real defect found that way, and two
of the three above exist precisely because revision 1 of this document asserted conclusions
it had not derived.

**Phasing.** `mutual-exclusion.md` goes in phase 1, alongside §4.11 — it is how the fix gets
argued. `process-topology.md` goes in phase 2 with the split. `rate-limit-budget.md` goes in
phase 3 with §4.2, and its §4.14a corrections land in phase 1 regardless.

Index each in `docs/derivations/README.md` with the commit verified against, matching the
existing table.

---

## 5. What this does NOT deliver

- **No availability improvement.** Postgres, Redis, nginx and the VPS are each single
  instances. The box is the failure domain, and `recovery-plan-2026-12.md` step 4 is
  "rebuild the host".
- **No sync throughput improvement.** The ceiling is Shopify's per-org rate. §4.2
  preserves it across N workers; it does not raise it.
- **No fencing.** §4.7 makes the ownership token unique; it does not make writes reject a
  stale holder. Honest fencing means monotonic tokens stamped on every write — a schema
  change plus a write-path rewrite.

  **The reason for deferring it, stated correctly.** Revision 1 justified this by saying
  `ReplaceForApp` is atomic, examining one of four write paths.
  `ReplaceForApp` *is* one transaction (`subscription_repository.go:114-140`), but
  `transactions`, `daily_metrics_snapshot` and `api_subscription_status` are separate
  commits with no shared transaction, and `migrations/000023:5` is
  `subscription_id UUID NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE` — so a
  `ReplaceForApp` that prunes a domain destroys that store's entire `subscription_events`
  history, which the repository's own comment at `:106-109` calls "the whole point" to
  preserve. Two interleaved rebuilds can therefore cost event history, not just a flapping
  risk value. Deferring fencing may still be right; it is deferred on cost, with the real
  blast radius recorded, not because the blast radius is small.
- **No Redis durability by default.** `redis-server --requirepass` only (`compose:33`) —
  RDB, no AOF. A restart drops heartbeats, locks and queued payloads since the last
  snapshot. `--appendonly yes` is one line and belongs **before** §4.2/§4.3 make more
  things Redis-dependent.

---

## 6. `api` statelessness — the one real cost

§3 establishes nothing authoritative lives in the `api` role. One thing it does not make
free:

**Firebase.** `firebase.NewApp` is called **twice per process** —
`firebase_auth.go:27` and `firebase_messaging.go:21` — so N replicas = 2N SDK apps, each
independently refreshing Google's signing keys and minting its own service-account token.
Credentials are a read-only file mount (`compose:69`, `:125-126`) every replica needs.

And **`CheckRevoked` costs one Firebase `GetUser` per authenticated request**
(`firebase_auth.go:15-18`, `:57-61`; enabled at `main.go:111`), with no cache. This is per
*request*, so N does not multiply it — but it is a per-request external dependency on the
hot auth path, and it is what makes `api × N` cost money linearly with traffic.

**Auth init failure leaves the replica in rotation.** `main.go:123-126` logs Error and
`:1064-1083` skips the auth middleware; the process still boots. `/health` does report it
(`health.go:98-105` → 503) — but nginx has no health-based ejection (§4.10), so the
replica keeps serving a router with no authenticated routes. Messaging init failure is a
bare `Warn` (`:133-139`) and push silently stops.

---

## 7. Phasing

**Phase 1 — live bugs at one instance. Ship regardless of topology.**

> Five logging/audit/security items were folded in on 2026-12-25 and live in the plan:
> `processed_webhooks` needs a retention pruner **and** the retention guard needs to
> discover every table rather than every `*audit*` table (it is blind to the table §4.12
> creates); `/health` is unauthenticated and public (`router.go:144`), so §4.9 must not
> disclose schema versions there; a Razorpay delivery changes a user's plan tier with no
> audit record at all; §4.13's shutdown reorder is evidence-loss, not tidying; and the new
> background paths need correlation ids so they do not become a tenth place where
> correlation stops.

In order, because the first two are prerequisites:

1. §4.11 recovery lock *(the top correctness item)*
2. Redis `--appendonly yes` + §4.13 `stop_grace_period` *(two lines of YAML)*
3. Log the discarded `ExtendLockIfOwner` (`worker.go:374`) and `Heartbeat`
   (`:231`, `:369`) failures, so a lost lock stops being invisible
4. §4.9 schema guard
5. §4.7 unique worker id
6. §4.5 catch-up watermark *(schema change)*
7. §4.6 `sync_scheduler` decision
8. §4.12 webhook dedupe + billing transaction *(schema change)*
9. §4.14(a) the six stale documents — a wrong doc is what produced revision 1's wrong
   rate figure, so this is a defect, not housekeeping
10. §4.15 `mutual-exclusion.md` — the derivation whose absence produced §4.11

Per CLAUDE.md §5 these are separate commits, not one phase-sized change.

> ### Refreshed against HEAD, 2026-12-26 — read this before any phase-2 or phase-3 task
>
> Phase 1 shipped 62 commits (PRs #183, #184). **Seven claims below are now false and every
> `main.go` and compose line number has drifted.** Six of phase 1's own defects came from
> implementers working off stale facts, so these corrections are part of the spec, not a
> footnote.
>
> **Already built — do not rebuild:**
> - §4.7 unique worker ids (`worker.go:24-38`, hostname with a UUID fallback).
> - §4.9 the schema boot guard (`main.go:125`, `migrator.VerifyVersion`).
> - §4.5 the catch-up watermark (`scheduler_runs`) and §4.6 the `SyncScheduler` refusal.
> - §4.13's `stop_grace_period` — present on all three services (`compose:17`, `:53`, `:154`) —
>   and §5's Redis AOF (`compose:40`).
> - §4.13's "`AuditRetentionScheduler` handle never kept" — it is drained at `main.go:1381`.
> - **The lease machinery §4.3 proposes.** `AcquireSweepLease` (`lock.go:184`) and
>   `ReleaseSweepLease` (`:199`) exist. Phase 2 REUSES them; it does not write them.
>
> **Wrong as stated:**
> - §4.1's "`api` is a `depends_on: service_healthy` target" — only `api` has `depends_on`
>   (`compose:141`); nothing depends on `api`. The health-listener requirement stands on the
>   healthcheck at `:146` plus `restart: unless-stopped`, not on that reason.
> - §4.3's table calls `fx_rate` "safe — append-only". **It is not.** The PK is
>   `(base, quote, rate_date, observed_at)` with `observed_at DEFAULT NOW()`
>   (`migrations/000058:20-21`), so two instances inserting the same ECB rate produce two
>   rows and the `ON CONFLICT DO NOTHING` never fires. Harmless for reads; it feeds the
>   unpruned-table list.
>
> **Current line numbers:** `main.go` is 1418 lines. `NewSyncHandler` at `:355`; the
> `if cfg.Queue.Enabled && redisClient != nil && …` block at `:943`; the admin scheduler
> handles at `:925` and `:1098`; `MaxConns = 25` / `MinConns = 5` at `postgres.go:21-22`;
> `container_name` at `compose:56`; `mem_limit: 768m` at `:61`; worker counts at `:134-135`;
> `proxy_pass http://ledgerguard-api:8080;` at `nginx-ledgerguard.conf:31` with no `resolver`.
>
> **Three things the phases must now solve that the original text assumes away:**
>
> 1. **`Queue.Enabled` is overloaded and cannot be false.** It means three things at once —
>    "the queue owns sync" (`main.go:355-356` → `handler.QueueOwnsSync`), "run worker pools
>    and recovery" (`:943`), and "the sync scheduler must refuse" (`:360`). A `ROLE=api`
>    process cannot set it false: `SyncScheduler.Start` always errors and that is fatal at
>    `:360-363`. **§4.1 is a config refactor before it is a role split** — split the flag
>    into `queueOwnsSync` (always true) and `runsWorkers` (role-derived) first. Recovery,
>    both worker pools and the catch-up scheduler also share the single gate at `:943`, so
>    worker-role and scheduler-role cannot be separated without unpicking it.
> 2. **§4.3's renewal rule is unimplementable as written.** "Renew each tick, TTL = 3×
>    renewal" assumes cron-like scheduling. Every scheduler is a boot-phase `time.NewTicker`:
>    24h (`audit_retention_scheduler.go:22`), 12h (`sync_scheduler.go:42`), 6h
>    (`fx_rate_scheduler.go:108`), 15m (catch-up and notification). That rule gives audit
>    retention a 72-hour lease, i.e. failover measured in days. **Each leased scheduler needs
>    its own renewal timer, independent of its work interval.** A standby's first post-failover
>    tick is also boot-relative, so the plan must say what resets it.
> 3. **§4.1's "admin triggers become Redis-published" is a subsystem in one sentence.**
>    `admin.go:307` and `:382` call the schedulers synchronously and return counts; the
>    handles are injected at `main.go:925` and `:1098`. Under a split those are nil. Publishing
>    a trigger and correlating a result back to a `202` is its own task, not a consequence.
>
> **And one thing neither phase includes but both need:** nothing is measurable.
> `internal/infrastructure/observability` has zero importers, there is no `/metrics`, and
> `sync_jobs` stores `started_at`/`completed_at` (`migrations/000033:15-16`) that nothing
> reads. Phase 3's exit criterion is "scale when something measured says to" — and also the
> only way to tell whether scaling worked. Metrics are a phase-2 deliverable, not a phase-3
> nicety.

**Phase 2 — role split.** §4.1, §4.3 leases, §4.4 `sent_notifications`, §4.8 one-shot
migration job, §4.10 including the connection budget. End state:
`api × 1`, `worker × 1`, `scheduler × N`. Topology is now N-capable.
Closes with §4.14(b) for phase 2, §4.15 `process-topology.md`, and the
`run diagram audit` pass.

**Phase 3 — scale out.** §4.2 distributed rate limiter *(with §4.2.7's timeout
re-derivation)*, nginx resolver work, then scale `api` and `worker` when something
measured says to. §4.14(b) and §4.15 `rate-limit-budget.md` for phase 3.

---

## 8. Approaches considered

**A. Phase 1 only.** Fixes everything live today, leaves no path to N.

**B. Role split, one replica each.** Phases 1-2. Makes scheduler duplication
structurally impossible rather than solved, and sidesteps §4.2 by keeping all Partner API
traffic in one process.

**C. Full N instances.** Phases 1-3. **Chosen**, because the requirement is N instances.
Note that **B is contained in C** — phase 2's end state *is* B — so nothing in phase 2 is
wasted if phase 3 never happens, and phase 3 holds the only genuinely new engineering.

**Rejected: leader election without a role split.** Keeping schedulers inside `api` and
electing a leader among N replicas. Same lease machinery, but it leaves the Partner API
limiter and the worker pools inside the HTTP process, so scaling `api` for request load
would also multiply sync concurrency. The roles have different scaling rules; the process
boundary should follow them.

---

## 9. Decisions needed

1. ~~**Schema changes** under CLAUDE.md §6~~ — **`scheduler_runs` (§4.5) and
   `processed_webhooks` (§4.12) APPROVED 2026-12-25**, both phase 1. Still open and not
   blocking: `sent_notifications` (§4.4, phase 2) and `MaxConns`/`MinConns` as config
   (§4.10, phase 2).
2. **§4.2 fail-open or fail-closed** on a Redis error. Proposal: fail-closed. This is the
   single most consequential unresolved decision in the document.
3. ~~**`sync_scheduler`** — delete, or refuse-to-start guard~~ — **DECIDED: guard** (§4.6).
4. **Admin trigger semantics** — accept `202 Accepted` in place of synchronous counts
   (§4.1), and add `?force=true` to the notification trigger (§4.4).
5. **Shopify's actual documented per-org rate limit** — unsourced anywhere in this repo
   (§2). Confirm before building §4.2.
6. **The checkoutmate nginx change** (§4.10) touches another product's production ingress.
7. ~~**Where specs live**~~ — **RESOLVED 2026-12-25**: CLAUDE.md's doc table now lists
   `docs/superpowers/specs/` and `docs/superpowers/plans/`. This was a pre-existing gap,
   not one this work introduced — `plans/` already held 18 files and CLAUDE.md had zero
   mentions of "superpowers".

---

## 10. Revision history

**Revision 2 (2026-12-25)** — after a builder check that verified every citation against
the tree. Material changes:

- **§4.11 added.** Revision 1's §3 asserted recovery was safe. It is not, and it is the
  top correctness item. The `HasHeartbeat` gate and the unconditional `ForceReleaseLock`
  are in different passes.
- **§4.12 added.** Revision 1 did not contain the word "webhook". The Razorpay billing
  webhook is live, ungated and non-transactional.
- **§4.13 added.** `stop_grace_period` is absent everywhere.
- **Rate limit corrected from 4 req/s to 3** (§2) — revision 1 read a struct literal
  instead of the wiring at `main.go:233`.
- **§4.9 made buildable** — `<=`, not `==`; revision 1's version would kill every old
  replica during the rolling deploys §4.10 enables.
- **§4.2 expanded from one sentence to eight decisions**, including the
  `childWaitTimeout` interaction that can turn a throughput ceiling into a nightly-sync
  failure.
- **§4.4 corrected** — the admin re-send trigger is a feature, not a bug, and needs a
  `?force` escape.
- **§4.5 corrected** — needs a new table; `fx_rate`'s watermark has no analogue here.
- **§5's fencing justification corrected** — the `ON DELETE CASCADE` on
  `subscription_events` means the blast radius is not bounded by `ReplaceForApp`.
- **§3 and §6 rewritten.** Revision 1's versions asserted conclusions without stating a
  method, and §6's one affirmative finding (`observability.DefaultMetrics`) was about a
  package with zero importers. They now state what was searched. This repeated the repo's
  own recorded lesson — *"fix the defect, not the description"*, and *"prefer guards that
  discover their subjects over ones that list them"* — which is why §3 now leads with
  method.
- **§4.14 added** on request — the specific documents this work made stale (six, with
  line numbers) and the per-phase doc/diagram updates. Two of the stale ones are why
  revision 1 quoted 4 req/s.
- **§4.15 added** on request — three derivations, two of them must-have. The absence of
  `mutual-exclusion.md` is traceable to §4.11 and the absence of `rate-limit-budget.md` to
  the 4-vs-3 error, so they are filed as defects with a cause, not as documentation wishes.
- **§4.6 decided** — guard, not delete. Also corrects the option as originally offered:
  only `SyncScheduler` is dead; `SyncService` is live at `main.go:315` and `:1116`.
- Line-number corrections throughout: `main.go:946`/`:952`, `:979`/`:989`;
  `health.go:91`; `worker.go:231`/`:369`; `lock.go:63-68`/`:79-84`/`:96-103`;
  `shopify_partner_client.go:118`; `compose:45`.
