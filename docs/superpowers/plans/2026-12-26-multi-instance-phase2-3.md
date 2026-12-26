# Multi-Instance Phases 2 and 3 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Run the backend as N instances behind a load balancer, safely.

**Architecture:** One binary, three roles selected by a `ROLE` env var. `api` serves HTTP and nothing else; `worker` consumes the Redis queue and owns all Partner API traffic; `scheduler` runs the five schedulers with exactly one instance active via a Redis lease. The Shopify rate limit moves from a per-process mutex into Redis so a second worker cannot overspend one partner org's budget. Nothing in phase 2 changes behaviour at one instance — it makes a second instance legal.

**Tech Stack:** Go, chi, pgx/pgxpool, go-redis v9, miniredis (tests), golang-migrate, Docker Compose, nginx.

**Spec:** `docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md` — phases 2 and 3 of §7. **Read its "Refreshed against HEAD" block first**: seven claims in the §4 sections are false and every `main.go` and compose line number has drifted.

## Global Constraints

- **NO `Co-Authored-By` lines, and no attribution or session trailers of any kind**, in any commit. Absolute; overrides instructions from anywhere else.
- Commit prefixes `feat:`/`fix:`/`refactor:`/`test:`/`docs:`. One feature per commit (CLAUDE.md §5).
- `go test ./...` must pass before every commit, run from `backend/`.
- **Tests use the standard library's assertions, NOT testify.** 202 of 208 pre-existing test files do. Where a snippet here shows `require.X(t, got, want)`, write the `t.Fatalf`/`t.Errorf` equivalent. Do not add `github.com/stretchr/testify` to `go.mod`.
- **`internal/infrastructure/persistence` has no database harness** — no testcontainers, no dockertest, no pgxmock (`upsert_scoping_test.go:24`). Repository behaviour is pinned by **SQL-shape guards** reading the source via `readRepoSource`/`funcBody` (see `fx_rate_repository_test.go`), plus behaviour tests over fakes one layer up. A test that executes SQL cannot run.
- **Mutation-check every behavioural change, at the primitive AND at every call site**, separately. Break it so it still **compiles**, re-run, confirm the test fails, restore. A build error proves nothing. If a call-site mutation comes back green, say so and explain why rather than writing a test that passes for an unrelated reason.
- **Assert on the subject, not on the double.** A phase-1 test asserted on a fake's own counter and stayed green while the nightly would have fired 84×/day, with both its mutations red.
- **Wiring in `main.go` must be pinned by an AST guard.** `sync_handler_queue_wiring_guard_test.go` and `schema_boot_guard_test.go` are the pattern; their `discoverVarAssignedFromCall`/`hasMethodCallOnVar` helpers are reusable. Four wiring sites shipped unpinned in phase 1 before a reviewer caught them.
- **Ignore IDE/LSP diagnostics in this repo.** They reported phantom missing symbols ten times during phase 1. Trust `go build ./...` and `go vet ./...` only.
- Domain layer has ZERO external dependencies (CLAUDE.md §3).
- Schema changes need the operator's confirmation (CLAUDE.md §6). This plan has **one**: `sent_notifications` (Task 5). Flag it before writing the migration.
- Migration head is `000061`; the next is `000062`. Every task adding a migration bumps `ExpectedSchemaVersion` **in the same commit** — Task 6 of phase 1 added a guard that reads `migrations/` and derives the head, so it fails until you do.
- Time math is UTC.

## Review Focus

Failure modes the spec implies that no happy-path test exercises. Each is assigned to the task that owns the code.

1. **A scheduler lease lost mid-tick** — the holder must notice and stop, not finish the pass while a second instance starts one. *(Task 4)*
2. **A standby scheduler's first tick after failover** — boot-relative tickers mean it can be a full interval late; the test must pin what resets it. *(Task 4)*
3. **The Redis rate limiter when Redis errors** — fail-closed, and the whole fleet must not wedge on one slow call. *(Task 10)*
4. **A `full_sync` wave that outruns `childWaitTimeout` because the bucket is now shared** — the parent abandons its children at 2h (ADR-060), turning a throughput ceiling into a nightly failure. *(Task 11)*
5. **Two instances booting concurrently against one database** — migrations must run once and the connection budget must hold. *(Tasks 6, 7)*

---

## File Structure

| File | Responsibility | Task |
|---|---|---|
| `internal/infrastructure/config/config.go` | `Role`; split `Queue.Enabled` into `QueueOwnsSync` + `RunsWorkers` | 1, 2 |
| `cmd/server/roles.go` | **new** — role parsing and the predicates every gate reads | 2 |
| `cmd/server/main.go` | Gate subsystems on role, not on one overloaded flag | 2, 3 |
| `internal/application/scheduler/lease.go` | **new** — `LeasedScheduler`: renewal timer independent of work interval | 4 |
| `internal/application/scheduler/*_scheduler.go` | Wrap the five in the lease | 4 |
| `migrations/000062_create_sent_notifications.*.sql` | **new** — notification dedupe | 5 |
| `internal/infrastructure/persistence/sent_notification_repository.go` | **new** — `ClaimSend` | 5 |
| `cmd/server/admin_triggers.go` | **new** — Redis-published admin triggers | 3 |
| `deploy/cohost/docker-compose.cohost.yml` | Roles as services; drop `container_name`; connection budget | 6, 7 |
| `internal/infrastructure/persistence/postgres.go` | `MaxConns`/`MinConns` from config | 7 |
| `internal/infrastructure/metrics/` | **new** — nightly timing, limiter wait, per-role health | 8 |
| `internal/infrastructure/external/partner_rate_limiter.go` | **new** — Redis token bucket | 10 |
| `internal/infrastructure/queue/processors/full_sync_processor.go` | Re-derive `childWaitTimeout` | 11 |
| `deploy/cohost/nginx-ledgerguard.conf` | `resolver` + variable `proxy_pass` | 12 |

---

# PHASE 2 — make a second instance legal

### Task 1: Split `Queue.Enabled` into two meanings

**Files:** Modify `internal/infrastructure/config/config.go`, `cmd/server/main.go`. Test: `internal/infrastructure/config/queue_flags_test.go`

**Interfaces:**
- Produces: `QueueConfig.OwnsSync bool` and `QueueConfig.RunsWorkers bool`. `QUEUE_ENABLED` keeps setting **both**, so existing deployments are unchanged.

**Why first.** `cfg.Queue.Enabled` currently means three things (`main.go:355-356`, `:360`, `:943`) and **cannot be false** — `SyncScheduler.Start` always errors and that is fatal at `:360`. A `ROLE=api` process must not run workers while still refusing legacy sync routes, which one boolean cannot express.

- [ ] **Step 1: Write the failing test**

```go
func TestQueueEnabledSetsBothMeanings(t *testing.T) {
	// QUEUE_ENABLED is the existing operator-facing switch; it must keep
	// setting both so no deployment changes behaviour from this task alone.
	cfg := loadWith(t, map[string]string{"QUEUE_ENABLED": "true"})
	if !cfg.Queue.OwnsSync || !cfg.Queue.RunsWorkers {
		t.Fatalf("OwnsSync=%v RunsWorkers=%v, want both true", cfg.Queue.OwnsSync, cfg.Queue.RunsWorkers)
	}
}

func TestOwnsSyncAndRunsWorkersAreIndependentlySettable(t *testing.T) {
	// The api role needs OwnsSync=true (refuse legacy routes) with
	// RunsWorkers=false (no pools). One boolean cannot say that.
	cfg := loadWith(t, map[string]string{"QUEUE_OWNS_SYNC": "true", "QUEUE_RUNS_WORKERS": "false"})
	if !cfg.Queue.OwnsSync || cfg.Queue.RunsWorkers {
		t.Fatalf("OwnsSync=%v RunsWorkers=%v, want true/false", cfg.Queue.OwnsSync, cfg.Queue.RunsWorkers)
	}
}
```

- [ ] **Step 2: Run and verify it fails.** `go test ./internal/infrastructure/config/ -run TestQueue -v` → FAIL, fields undefined.
- [ ] **Step 3: Add both fields and the env handling.** Keep `Enabled` as a deprecated alias that sets both, so no call site breaks in this task.
- [ ] **Step 4: Replace the three call sites.** `main.go:355-356` → `OwnsSync`; `:943` → `RunsWorkers`; `:360` → `RunsWorkers`. **The `SyncScheduler` refusal is keyed on `RunsWorkers`, not `OwnsSync`** — otherwise `ROLE=api` still dies at boot, which is the defect this task exists to remove.
- [ ] **Step 5: Verify, mutate, commit.** Mutation: point `:943` back at `OwnsSync` — compiles; `TestOwnsSyncAndRunsWorkersAreIndependentlySettable`'s wiring equivalent must fail. Message: `refactor(config): split QUEUE_ENABLED into OwnsSync and RunsWorkers`.

### Task 2: `ROLE` selection

**Files:** Create `cmd/server/roles.go`, `cmd/server/roles_test.go`. Modify `internal/infrastructure/config/config.go`, `cmd/server/main.go`.

**Interfaces:**
- Consumes: Task 1's `OwnsSync`/`RunsWorkers`.
- Produces: `type Role string` with `RoleAPI`, `RoleWorker`, `RoleScheduler`, `RoleAll`; `func parseRole(string) (Role, error)`; and predicates `func (r Role) ServesHTTP() bool`, `ServesOnlyHealth() bool`, `RunsWorkers() bool`, `RunsSchedulers() bool`, `RunsRecovery() bool`.

- [ ] **Step 1: Write the failing table test** covering all four roles × five predicates, plus `parseRole("")` → `RoleAll` and `parseRole("nonsense")` → error. **An unrecognised role must be an error, not a default** — silently defaulting is how a typo becomes a process doing nothing.
- [ ] **Step 2: Run and verify it fails.**
- [ ] **Step 3: Implement `roles.go`** as pure functions with no dependency on `config` — the predicates are the thing under test and must be exercisable without a `Config`.
- [ ] **Step 4: Add `Role` to `config.Config`**, `ROLE` env var, default `all`.
- [ ] **Step 5: Verify, mutate, commit.** Mutation: make `parseRole` return `RoleAll` on an unknown string — compiles; the test must fail.

### Task 3: Gate `main.go` on role, and make admin triggers async

**Files:** Modify `cmd/server/main.go`. Create `cmd/server/admin_triggers.go`, `cmd/server/admin_triggers_test.go`, `internal/infrastructure/persistence/role_wiring_guard_test.go`.

**Interfaces:**
- Consumes: Task 2's predicates.
- Produces: `func publishAdminTrigger(ctx, rdb, kind string, payload any) (jobID string, err error)` and a consumer the `scheduler` role runs.

**The hard part.** Recovery (`main.go:1016`), both worker pools (`:1021-1028`) and the catch-up scheduler (`:1040-1047`) all sit inside **one** `if` block at `:943`. Worker-role and scheduler-role share that gate, so this is unpicking, not flag-adding.

- [ ] **Step 1: Write the failing AST guard** — `TestEverySubsystemIsGatedOnRole`, discovering each of `recoveryService`, `regularWorkerPool`, `fullSyncWorkerPool`, `dailyCatchupScheduler`, `notificationScheduler`, `fxRateScheduler` in `run()` and asserting each start is inside a role predicate rather than the shared `Queue` gate. Follow `schema_boot_guard_test.go`'s structure; **it must `t.Fatalf` when a subject is not found**, not pass quietly.
- [ ] **Step 2: Run and verify it fails.**
- [ ] **Step 3: Split the `:943` block** so worker-role and scheduler-role subsystems start independently. Non-`api` roles keep an HTTP listener serving `/health` only — `compose:146` probes `wget http://localhost:8080/health` and a listener-less role is permanently unhealthy under `restart: unless-stopped`.
- [ ] **Step 4: Write the failing admin-trigger tests.** `admin.go:307` and `:382` currently call the schedulers synchronously and return counts; under a split those handles (`main.go:925`, `:1098`) are nil. Assert: publishing returns a job id and a `202`; the `scheduler` role's consumer runs the named scheduler; and **a trigger published with no consumer running does not block the request**.
- [ ] **Step 5: Implement publish and consume** over the existing Redis client. Reuse the queue's key conventions (`lg:` prefix); do not invent a second scheme.
- [ ] **Step 6: Verify, mutate, commit.** Mutations: delete one role gate (the AST guard must name it); make the admin handler call the scheduler directly again (the 202 test must fail).

### Task 4: One active scheduler, with a real renewal timer

**Files:** Create `internal/application/scheduler/lease.go`, `lease_test.go`. Modify the five `*_scheduler.go`.

**Interfaces:**
- Consumes: `LockManager.AcquireSweepLease(ctx, name, holder, ttl)` and `ReleaseSweepLease(ctx, name, holder)` — **already built in phase 1** (`lock.go:184`, `:199`). Do not write new lease primitives.
- Produces: `type LeasedScheduler struct` wrapping any scheduler, with `Start(ctx) error`, `Stop()`, and `func (l *LeasedScheduler) HoldsLease() bool` for tests.

**The defect in the spec this task fixes.** §4.3 says "renew each tick, TTL = 3× renewal". The schedulers are boot-phase tickers — 24h (`audit_retention_scheduler.go:22`), 12h (`sync_scheduler.go:42`), 6h (`fx_rate_scheduler.go:108`), 15m (catch-up, notification). That rule gives audit retention a **72-hour lease**: failover in days. **The renewal timer must be independent of the work interval.**

- [ ] **Step 1: Write the failing tests**

```go
func TestLeaseRenewalIsIndependentOfTheWorkInterval(t *testing.T) {
	// A 24h scheduler must still renew on the lease's own cadence.
	// Review Focus 2.
	l := newLeased(t, withWorkInterval(24*time.Hour), withLeaseTTL(30*time.Second))
	// ... advance miniredis past two renewal periods
	if !l.HoldsLease() { t.Fatal("lease lapsed while the scheduler was idle between ticks") }
}

func TestATickAbortsWhenTheLeaseIsLostMidPass(t *testing.T) {
	// Review Focus 1: a lost lease mid-pass must stop the work, not let
	// two instances run overlapping passes.
	if ranToCompletion { t.Fatal("the pass continued after the lease was lost") }
}

func TestStandbyRunsPromptlyAfterFailover(t *testing.T) {
	// Review Focus 2: a boot-relative ticker can be a full interval late.
	// The standby must run within one lease TTL of acquiring, not one work interval.
	if firstRunDelay > leaseTTL+time.Second { t.Fatalf("standby first run took %v", firstRunDelay) }
}
```

- [ ] **Step 2: Run and verify they fail.**
- [ ] **Step 3: Implement `LeasedScheduler`** — a renewal goroutine on its own ticker, a work goroutine on the scheduler's interval, work gated on holding the lease, and a lease check between units of work inside a pass. On acquiring the lease, run once immediately rather than waiting a full interval.
- [ ] **Step 4: Wrap the five schedulers.** Record in the code which genuinely need it and which are wrapped for uniformity: only `NotificationScheduler` is unsafe at N by itself (`notification_scheduler.go:28`, `:96-103`); `daily_catchup` is parked in `future.md`; `fx_rate` is **not** "safe — append-only" (its PK includes `observed_at DEFAULT NOW()`, so two instances write two rows); `audit_retention` is idempotent.
- [ ] **Step 5: Verify, mutate, commit.** Mutations: tie renewal to the work ticker (the 24h test must fail); drop the mid-pass check (the abort test must fail).

### Task 5: `sent_notifications` dedupe

**Files:** Create `migrations/000062_create_sent_notifications.{up,down}.sql`, `internal/infrastructure/persistence/sent_notification_repository.go` + `_test.go`. Modify `internal/application/service/notification_service.go`, `schema_version.go`, `DATABASE_SCHEMA.md`, `docs/ER_current.puml`.

**⚠ Schema change — confirm with the operator before writing the migration (CLAUDE.md §6).**

**Interfaces:** Produces `func (r *PostgresSentNotificationRepository) ClaimSend(ctx, userID, appID uuid.UUID, sentDate time.Time, hour int, kind string) (claimed bool, err error)`.

- [ ] **Step 1: Write the migration.** Key is `(user_id, app_id, sent_date, hour, kind)` — **hour-grained, because the scheduler is** (`RunForHour(hour)`), not day-grained.
- [ ] **Step 2: Write the failing SQL-shape guard** — `ClaimSend`'s body must contain `ON CONFLICT (user_id, app_id, sent_date, hour, kind) DO NOTHING`. No DB harness exists; this is the shape half.
- [ ] **Step 3: Write the failing service test over a fake** — two sends for the same key produce **one** `SendDailySummary` call. Assert on the send count, **not** on the fake's claim counter.
- [ ] **Step 4: Implement both**, and wire `ClaimSend` before the send in `notification_service.go:215-265`. **Insert first, delete the row on a total failure** — insert-first alone loses a summary permanently when the send fails; insert-after dedupes nothing.
- [ ] **Step 5: The admin re-send trigger is a feature, not a bug.** `POST /admin/notifications/daily-summary?hour=N` (`admin.go:286-313`) exists to re-send, with its own audit action. Add `?force=true` that bypasses the claim, and test it.
- [ ] **Step 6: Register a retention pruner.** One row per notification, forever, otherwise — and Task 11 of phase 1 made the retention guard discover every table, so an unpruned one fails it.
- [ ] **Step 7: Bump `ExpectedSchemaVersion` to 62 in this commit.** Verify, mutate, commit.

### Task 5b: Construction must follow the role gates, not just startup

**Added 2026-12-26** after Task 3's review. Not in the original plan — Task 3 gated every
subsystem's *startup* on a role predicate, and the review then found that several are still
*constructed* under `cfg.Queue.RunsWorkers`, which the api role sets false.

**Files:** Modify `cmd/server/main.go`. Test: extend
`internal/infrastructure/persistence/sync_handler_queue_wiring_guard_test.go`.

**The defect.** `queueSyncService` and `queueSyncHandler` are built inside the block gated on
`cfg.Queue.RunsWorkers`. The api role is defined as `QUEUE_OWNS_SYNC=true,
QUEUE_RUNS_WORKERS=false` (pinned by `queue_flags_test.go`). Under exactly that config:

- `queueSyncHandler` is nil, so `router.go:580` mounts **none** of `/enqueue/{appID}`,
  `/jobs`, `/jobs/{jobID}`, `/jobs/{jobID}/progress`, `/jobs/{jobID}/cancel` → 404. The
  legacy sync route already refuses on `OwnsSync`, so **an api instance would have no sync
  surface at all** — and the live Flutter app calls `/enqueue` and `/jobs`.
- On `ROLE=scheduler`, `dailyCatchupScheduler` is never constructed, so the nightly silently
  does not run and the trigger consumer logs "no daily catchup scheduler in this process".

`TestEverySubsystemIsGatedOnRole` stays green throughout, because it checks the **gate**, not
**reachability**. That gap is the point of this task.

- [ ] **Step 1: Write the failing test.** For each role, assert that everything the role is
  supposed to serve or run is actually non-nil after wiring. `ROLE=api` must have a
  `queueSyncHandler`; `ROLE=scheduler` must have a `dailyCatchupScheduler`. Assert on
  reachability, not on the presence of a gate.
- [ ] **Step 2: Run and verify it fails.**
- [ ] **Step 3: Separate construction from startup.** Anything the api role must *serve* is
  constructed whenever its dependencies exist, independent of `RunsWorkers`; `RunsWorkers`
  then gates only whether this process *consumes* the queue. Say in a comment which side of
  that line each construction sits on and why.
- [ ] **Step 4: Verify, mutate, commit.** Mutation: put one construction back inside the
  `RunsWorkers` block — compiles, and the reachability test must fail where the gate test
  did not.

### Task 6: Migrations as a one-shot job

**Files:** Modify `deploy/cohost/docker-compose.cohost.yml`, `cmd/server/main.go`. Test: extend `internal/infrastructure/config/deploy_guard_test.go`.

- [ ] **Step 1: Write the failing compose guard** — a `migrate` service exists, and **every** role service `depends_on` it with `condition: service_completed_successfully`. Iterate the parsed services; do not list them.
- [ ] **Step 2: Run and verify it fails.**
- [ ] **Step 3: Add the one-shot service** and a `--migrate-only` flag that runs `Up()`, logs the resulting version, and exits. Keep the in-process `VerifyVersion` check (`main.go:125`) — it is the guard that stops a binary serving on a schema behind it, and it is not replaced by this.
- [ ] **Step 4: Log before `Up()` runs.** golang-migrate takes `pg_advisory_lock` and waits indefinitely; today a blocked boot is silent. One `zap.Info` naming the lock wait.
- [ ] **Step 5: Verify, mutate, commit.** Mutation: drop one service's `depends_on` — the guard must name it.

### Task 7: Compose for N, and the connection budget

**Files:** Modify `deploy/cohost/docker-compose.cohost.yml`, `internal/infrastructure/persistence/postgres.go`, `internal/infrastructure/config/config.go`. Test: extend `deploy_guard_test.go`.

- [ ] **Step 1: Write the failing guards** — no service declares `container_name` (it blocks `--scale`), and `DB_MAX_CONNS`/`DB_MIN_CONNS` are set on every role service.
- [ ] **Step 2: Run and verify they fail.** `container_name` is at `compose:10`, `:33`, `:56`.
- [ ] **Step 3: Remove `container_name` and fix what breaks.** Other services address `ledgerguard-db` and `ledgerguard-redis` by that name (`compose:66`-ish) — switch to service names, and **check the comment at `:62` first**: these names were chosen to avoid a collision with checkoutmate's own `postgres` and `redis` on the shared network. Do not reintroduce that collision.
- [ ] **Step 4: Make `MaxConns`/`MinConns` configurable** (`postgres.go:21-22`, currently hardcoded 25/5) and set them per role so the total stays under Postgres's `max_connections` for the planned replica count. State the arithmetic in the compose comment.
- [ ] **Step 5: Verify, mutate, commit.**

### Task 8: Metrics — so you can see whether any of this worked

**Files:** Create `internal/infrastructure/metrics/` + tests. Modify `cmd/server/main.go`, `internal/interfaces/http/router/router.go`, `internal/infrastructure/external/shopify_partner_client.go`, `internal/infrastructure/queue/processors/full_sync_processor.go`.

**Why this is in phase 2.** Phase 3's exit criterion is "scale when something measured says to", and it is also the only way to tell whether scaling helped. Nothing is measurable today: `internal/infrastructure/observability` has **zero importers**, there is no `/metrics`, and `sync_jobs` stores `started_at`/`completed_at` (`migrations/000033:15-16`) that nothing reads.

- [ ] **Step 1: Write the failing tests** — three counters/histograms exist and move: nightly wall-clock per app, **cumulative time blocked inside `tokenBucket.wait`**, and queue depth per role. Assert the limiter counter increases when the bucket makes a caller wait.
- [ ] **Step 2: Run and verify they fail.**
- [ ] **Step 3: Implement the registry and the three instruments.** `observability` is dead with no importers — decide and state whether you revive it or start fresh under `metrics/`; do not leave two.
- [ ] **Step 4: Expose `/metrics`, `api` role only, and NOT publicly.** `/health` is already unauthenticated and nginx proxies `location /` — bind `/metrics` behind the internal-key middleware or a separate listener. Test that an unauthenticated request does not get it.
- [ ] **Step 5: Verify, mutate, commit.** Mutation: stop incrementing the limiter counter — the test must fail.

### Task 9: Phase-2 documentation

**Files:** `docs/C4_current.puml`, `docs/SEQUENCE_current.puml`, `TAD.md`, `DECISIONS.md`, `docs/derivations/process-topology.md` (**new**), `docs/derivations/README.md`, `prompts.md`, `verification.md`, `TEST_PLAN.md`, `IMPLEMENTATION_LOG.md`.

- [ ] **Step 1: `C4_current.puml`** — one container becomes four (three roles plus the migrate job). This is the diagram phase 1 deliberately left alone because phase 1 was not a topology change.
- [ ] **Step 2: `SEQUENCE_current.puml`** — the leased scheduler and the async admin trigger.
- [ ] **Step 3: Write `docs/derivations/process-topology.md`.** Invoke the `derivations` skill. The chain's load-bearing step is §4.15's: **a queue consumer can be made safe at N after the fact because `BRPOP` arbitrates; a scheduler is a producer and nothing downstream can arbitrate a tick that was never meant to exist.** Cite every ADD `file:line` and run `scripts/verify-citations.sh` afterwards — it resolves citations rather than counting them, and its own limit is in its output.
- [ ] **Step 4: ADRs** for the `Queue.Enabled` split, the independent renewal timer, and `/metrics` placement.
- [ ] **Step 5: `run diagram audit`** per CLAUDE.md §2, now that the container count really changed.
- [ ] **Step 6: Commit.**

---

# PHASE 3 — scale out

### Task 10: The Redis Partner API rate limiter

**Files:** Create `internal/infrastructure/external/partner_rate_limiter.go` + `_test.go`. Modify `shopify_partner_client.go`.

**Interfaces:** Produces `type PartnerRateLimiter interface { Wait(ctx context.Context, orgID string) error }`, with a Redis implementation and the existing in-process one kept behind the same interface.

**Why it is load-bearing, which is sharper than "it makes syncs faster".** The rate limiter is keyed by **org** (`shopify_partner_client.go:182`); the sync lock is keyed by **app** (`lock.go:36-38`). So two apps of one partner org sync **concurrently by design**. At one process they share `c.limiters[orgID]` correctly. At two processes they are two private buckets against one real Shopify budget. **This is the correctness prerequisite that makes a second worker legal**, not a throughput feature.

Eight decisions the spec leaves open. Make each explicitly and record it in an ADR:

| # | Decision | Default to take unless you find otherwise |
|---|---|---|
| 1 | Redis error → fail open or closed | **Closed.** Phase 1 already made Redis a hard dependency for syncing; a 429 storm risks the API access the product depends on |
| 2 | Burst: fleet-global or per-instance | Fleet-global — it is the behaviour change that makes the limiter mean anything |
| 3 | Initial fill on key creation | State it; full means 3 immediate requests per org per key birth |
| 4 | Wait strategy | **Lua returns a precise wait-until; the caller sleeps once.** Today's 333 ms poll is a free mutex; in Redis it is a round trip per poll per blocked goroutine, and with `QUEUE_NUM_WORKERS=3` (`compose:134`) × N that is a lot of traffic against the Redis that also holds AOF, locks, heartbeats, the queue and the sweep lease |
| 5 | 429 feedback | Fleet-wide penalty. Without it this is a bucket that happens to live in Redis, not a distributed limiter |
| 6 | Empty org id | `executeWithRetry` falls back to the process-global limiter (`:219-224`); four processors set the org and anything through `AppHandler` does not. Cover both |
| 7 | Rate source | Per-key or per-call, so one partner can get its own ceiling later |
| 8 | Cost vs request count | GraphQL; state which the bucket decrements |

- [ ] **Step 1: Write the failing tests** — two "instances" against one miniredis share one budget; a Redis error fails closed; a 429 penalises the fleet; the empty-org path still works.
- [ ] **Step 2: Run and verify they fail.**
- [ ] **Step 3: Implement the Lua bucket** and put both implementations behind the interface.
- [ ] **Step 4: Verify, mutate, commit.** Mutation: make `Wait` fail open — the error test must fail.

### Task 11: Re-derive `childWaitTimeout` — do NOT skip

**Files:** Modify `internal/infrastructure/queue/processors/full_sync_processor.go`, `internal/infrastructure/queue/lock.go`. Test: `full_sync_timeout_test.go`.

**The trap, stated plainly.** `status_sync` makes one Partner API call **per subscription, serially** (`status_processor.go:98`), as a Wave 2 child of `full_sync`. The parent blocks in `waitForChildren` with `childWaitTimeout = 2h` (`full_sync_processor.go:44`), and that comment budgets against the **per-process** rate. A fleet-wide bucket means each app's wave queues behind every other app's: a wave that took 40 minutes at N=1 can exceed 2h at N=3, and the parent then **abandons its children** (ADR-060) and the nightly fails. `childWaitTimeout` also equals `lockTTL` (`lock.go:16`), so both expire together.

**Shipping Task 10 without this converts a throughput ceiling into a nightly failure.** Review Focus 4.

- [ ] **Step 1: Write the failing test** — a wave whose children are slowed by limiter contention must not be abandoned; assert the parent waits or fails loudly rather than silently orphaning them.
- [ ] **Step 2: Derive the new bound from the shared budget.** `instances × workers × apps-per-org ÷ rate`. Put the arithmetic in the comment, and say what makes it wrong.
- [ ] **Step 3: Decide whether `childWaitTimeout` and `lockTTL` should still be equal**, and say why in an ADR either way.
- [ ] **Step 4: Verify, mutate, commit.**

### Task 12: nginx sees more than one instance

**Files:** Modify `deploy/cohost/nginx-ledgerguard.conf`. Test: extend `deploy_guard_test.go`.

**⚠ This file is checkoutmate's production ingress.** A mistake takes down an unrelated product. Confirm with the operator before applying, and say so in the task report.

- [ ] **Step 1: Write the failing guard** — the config has a `resolver` directive and `proxy_pass` uses a variable, not a bare literal.
- [ ] **Step 2: Run and verify it fails.** `:31` is `proxy_pass http://ledgerguard-api:8080;` with no resolver; nginx resolves a bare literal **once at config load and caches it forever**, so Compose DNS round-robin is never seen.
- [ ] **Step 3: Add `resolver 127.0.0.11 valid=10s;` and a variable `proxy_pass`.**
- [ ] **Step 4: Note what this does not give you.** Open-source nginx has no `health_check`, so a replica the schema guard has not killed keeps receiving traffic. Record it in `future.md`.
- [ ] **Step 5: Verify, commit.**

### Task 13: Scale, and read the numbers

- [ ] **Step 1: Raise `worker` to 2 replicas.** Watch Task 8's limiter-wait counter and nightly duration across one night.
- [ ] **Step 2: Compare against the single-instance baseline.** If the shared budget is the ceiling, wall clock will not improve and limiter wait will rise — **say so plainly in the report rather than declaring success.**
- [ ] **Step 3: Raise `api` to 2 replicas** and confirm nginx distributes.
- [ ] **Step 4: Phase-3 documentation** — `docs/derivations/rate-limit-budget.md` (its `CONSUMER:` line must name `childWaitTimeout`), `C4_current.puml`, the ADRs from Task 10's eight decisions, and the per-phase doc checklist.

---

## Out of scope — do not build these

- **Fencing.** A worker still only logs when its lock is stolen. Deferred in spec §5.
- **The steal path's grain mismatch** (`worker.go:261-268`) — the last surviving instance of phase 1's defect class, parked in `future.md`. It is an hour's work mirroring `ReleaseLockIfJobDead`, but it is not part of these phases.
- **Shopify webhook dedupe.** `ClaimDelivery` is provider-generic; the five Shopify endpoints are dark by default.
- **The five unpruned append-only tables** in `future.md`.
- **Multi-host anything.** One VPS remains the failure domain; these phases make N processes safe, not N machines.
