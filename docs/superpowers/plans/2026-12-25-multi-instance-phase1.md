# Multi-Instance Phase 1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the ten defects that are live at ONE instance today, so the backend is correct before anything is scaled.

**Architecture:** No topology change. Every task is a localised fix to existing code plus two new tables. The unifying property is that each defect is currently *silent* — a lost lock, a skipped night, a replayed webhook and a stale schema all produce wrong data with no error anywhere — so several tasks add the observability that proves the fix works.

**Tech Stack:** Go 1.x, chi, pgx/pgxpool, golang-migrate, go-redis v9, miniredis (tests), Docker Compose.

**Spec:** `docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md` — phase 1 of §7. Phases 2 and 3 are OUT OF SCOPE: no `ROLE` config, no role split, no scheduler leases for the five schedulers, no distributed Partner API rate limiter, no nginx changes.

## Global Constraints

- **No `Co-Authored-By` lines in commit messages.** (Operator preference, absolute.)
- **Commit messages use `feat:`/`fix:`/`refactor:`/`test:`/`docs:`** and one feature per commit (CLAUDE.md §5).
- **Do not SSH to any server.** Deployment is the operator's; this plan only changes files in the repo.
- **`go test ./...` must pass before every commit** (CLAUDE.md §4).
- **Domain layer has ZERO external dependencies** (CLAUDE.md §3). All work here is in `internal/infrastructure`, `internal/application`, `internal/interfaces` and `migrations/` — nothing in `internal/domain` except where a task names it explicitly.
- **Migration numbers are `000060` (scheduler_runs) and `000061` (processed_webhooks).** Head is currently `000059`. Both were approved by the operator on 2026-12-25; no further schema changes are authorised by this plan.
- **Every behavioural change gets a mutation check:** after the test passes, break the production code in a way that still COMPILES, re-run, confirm the test fails, restore. A build error proves nothing. Record the mutation in the commit body.
- **Tests use the standard library's assertions, NOT testify.** 202 of this repo's 208 test
  files use `t.Fatalf`/`t.Errorf`; testify is an indirect dependency and promoting it to a
  direct one is adding an external dependency, which CLAUDE.md §6 requires the operator to
  confirm. **Where a snippet in this plan shows `require.X(t, got, want)`, write the stdlib
  equivalent** — the snippets communicate the assertion and its values, not the import. Do
  not add `github.com/stretchr/testify` to `go.mod`.
- **There is NO database harness in `internal/infrastructure/persistence`.** No
  testcontainers, no dockertest, no pgxmock. `upsert_scoping_test.go:24` says so in its own
  comment, and every repository test here **guards the SQL's shape** by reading the source
  (`readRepoSource` + `funcBody` helpers, see `fx_rate_repository_test.go`) rather than
  executing it. So a test that spawns N goroutines against a real table is unbuildable.
  Where this plan asks for an atomicity test, deliver it as **two** tests instead: a
  shape guard asserting the exact clause that makes the statement atomic, and a
  behaviour test at the layer above using a fake repository. Mutate both.
- **Time math is UTC** (CLAUDE.md §13).
- **Every new background path attaches a correlation id.** The recovery sweep, the
  scheduler tick and both claim repositories run at boot or on a ticker, where no
  `request_id` exists, so log entries from them cannot be tied to anything.
  `docs/derivations/logging-and-log-search.md` already counts nine places correlation
  stops; these tasks must not add a tenth. Generate one id per sweep and per tick, put it
  in the context the existing way (`logging.FromContext`), and include it in every entry
  the path emits. This applies to Tasks 2, 4 and 7.
- **`CreatedAt` is the record-created date** and must never be used as a business date.

## Review Focus

Failure modes the spec implies that no task's happy-path test would exercise. Each has a test assigned to the task that owns the code.

1. **Two processes sweeping recovery at the same instant** — the second must not delete a lock the first's worker has already acquired. *(Task 4)*
2. **A worker whose lock was stolen mid-job** — it must learn, and the loss must appear in logs. *(Task 2)*
3. **A duplicate webhook delivery** — the second must be refused, and the refusal must be distinguishable from an error. Covered by a SQL-shape guard plus a handler test over a fake repository, since the package has no DB harness. *(Task 9)*
4. **A nightly whose process restarts mid-loop** — the night must still complete, and must not run twice. Pinned at the scheduler layer with a fake repository, plus a SQL-shape guard on the claim's WHERE clause. *(Task 7)*
5. **A migration added without bumping the expected version** — the guard must fail rather than silently accept whatever is in the DB. *(Task 6)*
6. **A new append-only table whose name contains no "audit"** — the retention guard must still catch it. *(Task 11)*

---

## File Structure

| File | Responsibility | Task |
|---|---|---|
| `internal/infrastructure/queue/worker.go` | Worker identity; surface lost locks/heartbeats | 1, 2 |
| `internal/infrastructure/queue/lock.go` | `ReleaseLockIfHeartbeatAbsent`, sweep lease | 3, 4 |
| `internal/infrastructure/queue/recovery.go` | Owner-checked release; lease-gated sweep | 3, 4 |
| `deploy/cohost/docker-compose.cohost.yml` | Redis AOF, `stop_grace_period` | 5 |
| `internal/infrastructure/persistence/schema_version.go` | **new** — `ExpectedSchemaVersion` const | 6 |
| `internal/infrastructure/persistence/migrate.go` | `Up()` returns a version mismatch | 6 |
| `internal/interfaces/http/handler/health.go` | 503 on schema behind binary | 6 |
| `migrations/000060_create_scheduler_runs.*.sql` | **new** — nightly watermark | 7 |
| `internal/infrastructure/persistence/scheduler_run_repository.go` | **new** — `ClaimRun` | 7 |
| `internal/application/scheduler/daily_catchup_scheduler.go` | Watermark instead of `lastRunDate` | 7 |
| `internal/application/scheduler/sync_scheduler.go` | Refuse to start | 8 |
| `migrations/000061_create_processed_webhooks.*.sql` | **new** — delivery dedupe | 9 |
| `internal/infrastructure/persistence/processed_webhook_repository.go` | **new** — `ClaimDelivery` | 9 |
| `internal/interfaces/http/handler/billing.go` | Claim before processing | 9 |
| `internal/application/service/billing_service.go` | `updateUserPlanTier` in a transaction | 9 |
| `docs/derivations/mutual-exclusion.md` | **new** — the exclusivity argument | 10 |
| `internal/infrastructure/persistence/retention_exemptions.go` | **new** — pruned-or-exempt allow-list | 11 |
| `internal/infrastructure/persistence/audit_retention_coverage_test.go` | Discover every table, not every `*audit*` table | 11 |

---

### Task 1: Unique worker identity

**Files:**
- Modify: `internal/infrastructure/queue/worker.go:64`
- Modify: `cmd/server/main.go:946`, `:952`
- Test: `internal/infrastructure/queue/worker_identity_test.go`

**Interfaces:**
- Produces: `func instanceID() string` in package `queue` — hostname, or a generated UUID when `os.Hostname()` errors. Worker ids become `fmt.Sprintf("%s-%s-worker-%d", instanceID(), wp.name, i)`.

- [ ] **Step 1: Write the failing test**

```go
func TestWorkerIDsAreUniquePerInstance(t *testing.T) {
	// Two pools with the SAME name, as two containers would produce.
	a := workerIDsFor("regular", 3)
	b := workerIDsFor("regular", 3)
	for _, id := range a {
		require.NotContains(t, b, id, "worker id %q collides across instances", id)
	}
}

func TestWorkerIDCarriesPoolNameAndOrdinal(t *testing.T) {
	ids := workerIDsFor("regular", 2)
	require.Len(t, ids, 2)
	require.Contains(t, ids[0], "regular-worker-0")
	require.Contains(t, ids[1], "regular-worker-1")
}
```

`workerIDsFor(name string, n int) []string` is a test helper in the same file that builds ids the way `Start` does. Make the two instances differ by stubbing `instanceID` through a package-level `var instanceID = func() string {...}` the test overrides.

- [ ] **Step 2: Run and verify it fails**

Run: `go test ./internal/infrastructure/queue/ -run TestWorkerID -v`
Expected: FAIL — `workerIDsFor` undefined.

- [ ] **Step 3: Implement `instanceID()` and change the format string at `worker.go:64`**

Hostname is the identity in Compose (each replica gets a distinct container hostname). Fall back to `uuid.NewString()` when `os.Hostname()` returns an error, and log at Warn when it does — a silent fallback here is the same class of defect this plan exists to remove.

- [ ] **Step 4: Run and verify both tests pass**

Run: `go test ./internal/infrastructure/queue/ -run TestWorkerID -v`
Expected: PASS

- [ ] **Step 5: Mutation check**

Revert `worker.go:64` to `fmt.Sprintf("%s-worker-%d", wp.name, i)` — compiles fine. Re-run: `TestWorkerIDsAreUniquePerInstance` must FAIL. Restore.

- [ ] **Step 6: Run the full suite and commit**

```bash
go test ./... && git add internal/infrastructure/queue cmd/server/main.go && git commit
```
Message: `fix(queue): give every worker an instance-unique ownership token`. Body explains the compounding-steal mechanism from spec §4.7 — the collision does not itself admit two workers, but after any steal the stale holder renews and then releases the NEW holder's lock.

---

### Task 2: Surface lost locks and failed heartbeats

**Files:**
- Modify: `internal/infrastructure/queue/worker.go:231`, `:369`, `:374`
- Test: `internal/infrastructure/queue/heartbeat_observability_test.go`

**Interfaces:**
- Consumes: `instanceID()` from Task 1 (worker ids appear in the log fields).
- Produces: `func (wp *WorkerPool) SetLockLostHookForTest(func(jobID uuid.UUID))` — called when `ExtendLockIfOwner` returns `false`. Task 3 does not use it; it exists so this behaviour is assertable without parsing logs.

- [ ] **Step 1: Write the failing test**

```go
func TestLockExtensionFailureIsObserved(t *testing.T) {
	// Lock held by SOMEONE ELSE: ExtendLockIfOwner returns (false, nil).
	// The worker must report the loss, not swallow it.
	var lost []uuid.UUID
	wp.SetLockLostHookForTest(func(id uuid.UUID) { lost = append(lost, id) })
	// ... run one extend tick against a lock owned by "other-worker"
	require.Equal(t, []uuid.UUID{jobID}, lost)
}

func TestHeartbeatErrorIsLogged(t *testing.T) {
	// miniredis closed mid-flight → Heartbeat returns an error.
	// Assert an Error-level entry with job_id, via zaptest/observer.
	require.Equal(t, 1, logs.FilterLevelExact(zap.ErrorLevel).
		FilterMessageSnippet("heartbeat").Len())
}
```

Use `go.uber.org/zap/zaptest/observer` for the second; the repo already depends on zap.

- [ ] **Step 2: Run and verify it fails**

Run: `go test ./internal/infrastructure/queue/ -run 'TestLockExtensionFailureIsObserved|TestHeartbeatErrorIsLogged' -v`
Expected: FAIL — `SetLockLostHookForTest` undefined.

- [ ] **Step 3: Replace the three discarded returns**

`worker.go:374` (`_, _ = ExtendLockIfOwner`) must distinguish three outcomes: extended, **not owner** (log Error + fire the hook), and error (log Error). `:231` and `:369` (`_ = Heartbeat`) log at Error on failure. Job `id`, `app_id`, `worker_id` on every entry.

**Do NOT cancel the job on a lost lock in this task** — that is fencing, explicitly out of scope per spec §5. The goal here is that a lost lock stops being invisible.

- [ ] **Step 4: Run and verify both pass**

Run: `go test ./internal/infrastructure/queue/ -run 'TestLockExtensionFailureIsObserved|TestHeartbeatErrorIsLogged' -v`
Expected: PASS

- [ ] **Step 5: Mutation check**

Change the not-owner branch at `:374` back to a bare `_, _ =` — compiles. `TestLockExtensionFailureIsObserved` must FAIL. Restore.

- [ ] **Step 6: Run the full suite and commit**

Message: `fix(queue): stop discarding lock-extension and heartbeat failures`.

---

### Task 3: Owner-checked release in recovery

**Files:**
- Modify: `internal/infrastructure/queue/lock.go` (add one method after `ForceReleaseLock` at `:113-117`)
- Modify: `internal/infrastructure/queue/recovery.go:93`, `:98`, `:230`
- Test: `internal/infrastructure/queue/recovery_release_test.go`

**Interfaces:**
- Produces: `func (lm *LockManager) ReleaseLockIfNoHeartbeat(ctx context.Context, appID uuid.UUID, syncType string, jobID uuid.UUID) (bool, error)` — one Lua script that deletes the lock key **only if** the heartbeat key for `jobID` is absent. Returns whether it deleted. Task 4 calls the same method.

- [ ] **Step 1: Write the failing test**

```go
func TestRecoveryDoesNotReleaseALockWhoseJobIsAlive(t *testing.T) {
	// The exact interleaving from spec §4.11: the sweep read "no heartbeat",
	// then a worker acquired the lock and began beating. The DEL must not land.
	require.NoError(t, lm.Heartbeat(ctx, jobID))
	released, err := lm.ReleaseLockIfNoHeartbeat(ctx, appID, "full_sync", jobID)
	require.NoError(t, err)
	require.False(t, released)
	holder, _ := lm.GetLockHolder(ctx, appID, "full_sync")
	require.Equal(t, "live-worker", holder, "recovery deleted a live worker's lock")
}

func TestRecoveryReleasesAnOrphanedLock(t *testing.T) {
	// No heartbeat: this is the case recovery exists for.
	released, err := lm.ReleaseLockIfNoHeartbeat(ctx, appID, "full_sync", jobID)
	require.NoError(t, err)
	require.True(t, released)
}
```

- [ ] **Step 2: Run and verify it fails**

Run: `go test ./internal/infrastructure/queue/ -run TestRecovery.*Lock -v`
Expected: FAIL — `ReleaseLockIfNoHeartbeat` undefined.

- [ ] **Step 3: Implement the Lua script and swap the three call sites**

The script takes `KEYS[1]` = lock key, `KEYS[2]` = heartbeat key, and does `if redis.call("EXISTS", KEYS[2]) == 0 then return redis.call("DEL", KEYS[1]) end return 0`. Checking and deleting in one script is the whole point — the existing defect is that the check and the delete are in different passes.

Replace `ForceReleaseLock` at `recovery.go:93`, `:98` and `:230` with it. **Leave `ForceReleaseLock` itself in place** — it is the correct primitive for an operator-initiated force, and deleting it is out of scope.

- [ ] **Step 4: Run and verify both pass**

Run: `go test ./internal/infrastructure/queue/ -run TestRecovery.*Lock -v`
Expected: PASS

- [ ] **Step 5: Mutation check**

Put `ForceReleaseLock` back at `recovery.go:98` — compiles. `TestRecoveryDoesNotReleaseALockWhoseJobIsAlive` must FAIL. Restore.

- [ ] **Step 6: Run the full suite and commit**

Message: `fix(queue): recovery must not delete a lock whose job is alive`.

---

### Task 4: Lease-gate the recovery sweep

**Files:**
- Modify: `internal/infrastructure/queue/lock.go` (lease methods)
- Modify: `internal/infrastructure/queue/recovery.go:51`, `:176`, `:206`, `:320`
- Test: `internal/infrastructure/queue/recovery_lease_test.go`

**Interfaces:**
- Consumes: `ReleaseLockIfNoHeartbeat` from Task 3.
- Produces: `func (lm *LockManager) AcquireSweepLease(ctx context.Context, name string, holder string, ttl time.Duration) (bool, error)` and `func (lm *LockManager) ReleaseSweepLease(ctx context.Context, name, holder string) error`. Key shape `lg:sweep:lease:<name>`. Release is the same compare-and-delete Lua as `ReleaseLockIfOwner`.

- [ ] **Step 1: Write the failing test**

```go
func TestOnlyOneSweepRunsAtATime(t *testing.T) {
	// Two RecoveryServices on one Redis, as two booting containers.
	// Exactly one may perform the sweep.
	var sweeps int32
	// ... both call RecoverOnStartup concurrently against the same miniredis
	require.Equal(t, int32(1), atomic.LoadInt32(&sweeps))
}

func TestSweepLeaseIsReleasedSoTheNextSweepCanRun(t *testing.T) {
	// A sweep that finished must not block the 10-minute periodic sweep.
	require.True(t, ranSecondTime)
}
```

- [ ] **Step 2: Run and verify it fails**

Run: `go test ./internal/infrastructure/queue/ -run TestOnlyOneSweep -v`
Expected: FAIL — `AcquireSweepLease` undefined.

- [ ] **Step 3: Wrap each sweep entry point in the lease**

`RecoverOnStartup`, `recoverStuckJobs` and `recoverOrphanedPending` each acquire the lease, return early without logging an error when they do not get it (not getting it is the normal case, not a fault), and release it on exit via `defer`. TTL: 5 minutes — longer than any observed sweep, short enough that a crashed sweeper does not block the 10-minute periodic one. Holder string is `instanceID()` from Task 1.

- [ ] **Step 4: Run and verify both pass**

Run: `go test ./internal/infrastructure/queue/ -run 'TestOnlyOneSweep|TestSweepLease' -v`
Expected: PASS

- [ ] **Step 5: Mutation check**

Comment out the `if !acquired { return }` in `RecoverOnStartup` — compiles. `TestOnlyOneSweepRunsAtATime` must FAIL. Restore.

- [ ] **Step 6: Also fix the unguarded pending path**

`recovery.go:121-164` enqueues pending jobs with no check that the payload is **already queued**, unlike `recoverOrphanedPending` which calls `queuedJobIDs` for exactly that reason (`:316-319`). Add the same `queuedJobIDs` membership check. Test: `TestPendingRecoveryDoesNotDoubleEnqueueAnAlreadyQueuedJob`.

- [ ] **Step 7: Run the full suite and commit**

Message: `fix(queue): one sweep at a time, and stop re-enqueuing queued jobs`.

---

### Task 5: Redis durability and shutdown grace

**Files:**
- Modify: `deploy/cohost/docker-compose.cohost.yml:33` (redis command), `:49`/`:12`/`:31` (add `stop_grace_period`)
- Modify: `cmd/server/main.go:1230-1295` (shutdown order)
- Test: `internal/infrastructure/config/deploy_guard_test.go` (in `backend/`, so `go test ./...` reaches it; the compose file is read at `../../../../deploy/cohost/docker-compose.cohost.yml` — four levels, verified: three resolves to `backend/` and the file is at repo root)

**Interfaces:**
- Produces: nothing other tasks consume.

- [ ] **Step 1: Write the failing guard test**

A guard that **discovers** its subjects rather than listing them: parse the compose YAML, and for every service, assert `stop_grace_period` is present; for the redis service, assert the command contains `--appendonly yes`.

```go
func TestEveryComposeServiceDeclaresAStopGracePeriod(t *testing.T) {
	for name, svc := range services {
		require.NotEmpty(t, svc.StopGracePeriod,
			"service %q has no stop_grace_period; Docker will SIGKILL at 10s", name)
	}
}

func TestRedisPersistsWithAOF(t *testing.T) {
	require.Contains(t, services["redis"].Command, "--appendonly yes")
}
```

Parse with `gopkg.in/yaml.v3` — already a direct dependency (`go.mod:22`), so no new dependency is needed and CLAUDE.md §6's confirmation gate does not apply.

- [ ] **Step 2: Run and verify it fails**

Run: `go test ./... -run 'TestEveryComposeService|TestRedisPersists' -v`
Expected: FAIL — zero services declare `stop_grace_period`; redis command has no AOF flag.

- [ ] **Step 3: Add `stop_grace_period: 120s` to every service and `--appendonly yes` to redis**

120s because `WorkerPool.Stop()` does an unbounded `wg.Wait()` (`worker.go:75-81`) before the 30s `shutdownCtx` is even constructed. 120s is not a derived number — it is "longer than any wave's own timeout except `childWaitTimeout`"; record that reasoning in the YAML comment.

- [ ] **Step 4: Reorder shutdown so the audit flush is not starved**

**This is an audit-durability fix, not hygiene.** The flush is step 7 of the sequence,
behind two unbounded `wg.Wait()` calls, with a 10s budget (`main.go:1284`) against a 15s
`auditWriteTimeout` (`audit_service.go:21`). On a busy box Docker SIGKILLs at 10s, so the
flush never runs — and the "rows were lost" Error that `main.go:1287` exists to emit is
itself lost. **Lost audit writes are lost evidence**, and the commit message must say so
rather than describing this as shutdown tidying.

Construct `shutdownCtx` **first**, stop the HTTP server **before** the unbounded worker
waits, and give the audit flush its own budget that exceeds `auditWriteTimeout`.

Test: `TestAuditFlushCompletesWhenWorkersAreStillDraining` — a worker pool that takes
longer than the flush budget must not prevent the flush.

Also: keep the `AuditRetentionScheduler` handle from `main.go:981` and stop it, and add `redisClient.Close()`. Both are currently never called.

- [ ] **Step 5: Run the full suite and commit**

Message: `fix(security): stop losing audit writes at shutdown, and persist Redis`. The
security framing is deliberate: the audit flush starving is evidence loss, not a tidiness
problem, and a reader scanning commit subjects should be able to see that.

---

### Task 6: Refuse to serve on a schema behind the binary

**Files:**
- Create: `internal/infrastructure/persistence/schema_version.go`
- Modify: `internal/infrastructure/persistence/migrate.go:28-33`
- Modify: `cmd/server/main.go:95-104`
- Modify: `internal/interfaces/http/handler/health.go:79-93`
- Test: `internal/infrastructure/persistence/schema_version_test.go`, `internal/interfaces/http/handler/health_schema_test.go`

**Interfaces:**
- Produces: `const ExpectedSchemaVersion int64 = 59` in `persistence`, and
  `func (m *Migrator) VerifyVersion(ctx context.Context) error` returning a typed
  `*SchemaBehindError{Expected, Actual int64}` when `actual < ExpectedSchemaVersion`.

- [ ] **Step 1: Write the failing tests**

The first is the guard that keeps the constant honest — it **discovers** the real head by reading `migrations/`, so adding `000060` without bumping the constant fails:

```go
func TestExpectedSchemaVersionMatchesTheMigrationsOnDisk(t *testing.T) {
	head := highestMigrationNumber(t, "../../../migrations")
	require.Equal(t, head, ExpectedSchemaVersion,
		"add a migration and bump ExpectedSchemaVersion in the same commit")
}

func TestSchemaBehindBinaryIsAnError(t *testing.T) {
	err := verifyVersion(ExpectedSchemaVersion-1, false)
	var behind *SchemaBehindError
	require.ErrorAs(t, err, &behind)
}

func TestSchemaAheadOfBinaryIsAccepted(t *testing.T) {
	// A rolling deploy necessarily runs old binaries against a new schema.
	// The comparison is `actual >= expected`, NOT equality (spec §4.9).
	require.NoError(t, verifyVersion(ExpectedSchemaVersion+1, false))
}
```

And for the handler:

```go
func TestHealthReports503WhenSchemaIsBehind(t *testing.T) {
	// The defect: a clean-but-old schema currently returns 200 "migrated (vN)".
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Contains(t, rec.Body.String(), "schema behind binary")
}
```

- [ ] **Step 2: Run and verify they fail**

Run: `go test ./internal/infrastructure/persistence/ ./internal/interfaces/http/handler/ -run Schema -v`
Expected: FAIL — `ExpectedSchemaVersion` undefined.

- [ ] **Step 3: Implement the constant, `VerifyVersion`, and the two call sites**

At `main.go:95-104`, a failed `Up()` **or** a `*SchemaBehindError` becomes `return fmt.Errorf(...)` from `run()`, not `zap.L().Warn`. In `health.go`, add a case between `dirty` and `default` that compares `version` to `ExpectedSchemaVersion`.

**`/health` is unauthenticated and publicly reachable.** It is mounted at `router.go:144`,
outside every auth group, and the shared nginx proxies `location /` — so
`api.ledgerspear.com/health` answers anonymous callers, and it **already** discloses
`"schema": "migrated (v59)"`. Adding `"schema behind binary"` would tell an anonymous
caller the deploy is inconsistent, which is a deploy-state disclosure on a public endpoint.

So: the public body says only `"status": "degraded"` with the 503 and **no version and no
reason**; the expected-vs-actual pair goes to the log at Error. Add a test for exactly this:

```go
func TestPublicHealthBodyDoesNotDiscloseSchemaVersions(t *testing.T) {
	// 503 is the signal; the numbers are not the public's business.
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.NotContains(t, rec.Body.String(), strconv.FormatInt(ExpectedSchemaVersion, 10))
	require.NotContains(t, rec.Body.String(), "behind")
}
```

Pre-existing disclosure of the version on the healthy path is **out of scope** — narrowing
it is a separate change with its own monitoring consequences. Record it in `future.md`
with `health.go:92`.

The constant starts at `59` (today's head). **Each later task that adds a migration bumps
it in the same commit** — Task 7 to `60`, Task 9 to `61`. Never defer the bump: the guard
test is red in between, and a red suite between tasks is indistinguishable from a broken one.

- [ ] **Step 4: Run and verify they pass**

Run: `go test ./internal/infrastructure/persistence/ ./internal/interfaces/http/handler/ -run Schema -v`
Expected: PASS

- [ ] **Step 5: Mutation check**

Change the handler comparison to `version != ExpectedSchemaVersion` — compiles. `TestSchemaAheadOfBinaryIsAccepted`'s handler equivalent must FAIL, proving the test pins `>=` and not equality.

- [ ] **Step 6: Run the full suite and commit**

Message: `fix(boot): refuse to serve on a schema behind the binary`. Body records why the comparison is `>=` and not `==`: equality kills every old replica the instant a migration lands, which breaks the rolling deploys phase 2 enables.

---

### Task 7: Nightly catch-up on a durable watermark

**Files:**
- Create: `migrations/000060_create_scheduler_runs.up.sql` / `.down.sql`
- Create: `internal/infrastructure/persistence/scheduler_run_repository.go`
- Modify: `internal/application/scheduler/daily_catchup_scheduler.go:32`, `:95-107`, `:192-196`
- Modify: `DATABASE_SCHEMA.md`, `docs/ER_current.puml`
- Test: `internal/infrastructure/persistence/scheduler_run_repository_test.go`, `internal/application/scheduler/daily_catchup_watermark_test.go`

**Interfaces:**
- Produces: `func (r *PostgresSchedulerRunRepository) ClaimRun(ctx context.Context, name string, runDate time.Time) (claimed bool, err error)` — a conditional insert/update that returns `true` to exactly one caller per `(name, runDate)`.

- [ ] **Step 1: Write the migration**

```sql
CREATE TABLE scheduler_runs (
    name          TEXT        NOT NULL,
    last_run_date DATE        NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (name)
);
```

One row per scheduler, holding the last date it completed. `PRIMARY KEY (name)` — not `(name, date)` — because the claim is "advance the watermark", and a one-row-per-scheduler table makes the conditional update trivial.

- [ ] **Step 2: Write the failing repository test**

```go
func TestClaimRunSucceedsOnceForADate(t *testing.T) {
	first, err := repo.ClaimRun(ctx, "daily_catchup", date)
	require.NoError(t, err); require.True(t, first)
	second, err := repo.ClaimRun(ctx, "daily_catchup", date)
	require.NoError(t, err); require.False(t, second, "a second claim for the same date must lose")
}

func TestClaimRunSucceedsAgainForALaterDate(t *testing.T) {
	_, _ = repo.ClaimRun(ctx, "daily_catchup", date)
	next, err := repo.ClaimRun(ctx, "daily_catchup", date.AddDate(0, 0, 1))
	require.NoError(t, err); require.True(t, next)
}

// NOT a concurrency test — this package has no DB harness (see Global
// Constraints). The WHERE on the DO UPDATE is the entire difference between
// a claim and an overwrite, so guard that clause's presence by shape:
func TestClaimRunUpdatesOnlyWhenAdvancingTheDate(t *testing.T) {
	body := funcBody(t, readRepoSource(t, "scheduler_run_repository.go"), "ClaimRun")
	if !strings.Contains(body, "WHERE scheduler_runs.last_run_date < $2") {
		t.Error("ClaimRun's ON CONFLICT DO UPDATE has no WHERE guarding the date.\n" +
			"Without it every caller's upsert succeeds, so ClaimRun reports a claim to " +
			"all of them and the nightly runs once per instance.")
	}
}
```

- [ ] **Step 3: Implement `ClaimRun`**

```sql
INSERT INTO scheduler_runs (name, last_run_date) VALUES ($1, $2)
ON CONFLICT (name) DO UPDATE SET last_run_date = $2, updated_at = now()
WHERE scheduler_runs.last_run_date < $2
```
`claimed` is `RowsAffected() == 1`. The `WHERE` on the `DO UPDATE` is what makes it a claim rather than an overwrite — without it, every caller wins.

- [ ] **Step 4: Write the failing scheduler test**

```go
func TestCatchupRunsAfterAMissedHour(t *testing.T) {
	// The live bug: down across all of hour 3 means the night is skipped
	// with no catch-up. With a watermark, a 09:00 tick still runs it.
	require.Equal(t, 1, runs)
}

func TestCatchupDoesNotRunTwiceInOneDay(t *testing.T) {
	require.Equal(t, 1, runs)
}

func TestOneAppsDuplicateJobDoesNotCostTheOtherAppsTheirNight(t *testing.T) {
	// daily_catchup_scheduler.go:192-196 — lastRunDate was set BEFORE the loop.
	require.Equal(t, 2, enqueuedForHealthyApps)
}
```

- [ ] **Step 5: Replace `lastRunDate` with the watermark**

Delete the `lastRunDate` field and the `now.Hour() != s.targetHour` early return. Each tick calls `ClaimRun` for today; a `false` means someone already did today and the tick returns silently. Keep `targetHour` only as the earliest hour a run is attempted, so the nightly does not fire at 00:05.

Claim **after** the per-app loop completes, not before, so one app's `DuplicateActiveJobError` no longer costs the rest their night.

- [ ] **Step 6: Bump `ExpectedSchemaVersion` to 60**

In `internal/infrastructure/persistence/schema_version.go`. Task 6's
`TestExpectedSchemaVersionMatchesTheMigrationsOnDisk` fails until this is done — that is
the guard working, and it is why the bump belongs in the same commit as the migration
rather than at the end of the plan.

- [ ] **Step 7: Run everything, mutation-check, and commit**

Mutation: drop the `WHERE scheduler_runs.last_run_date < $2` clause — compiles and is valid SQL. `TestClaimRunSucceedsOnceForADate` must FAIL.

Message: `fix(scheduler): drive the nightly catch-up from a durable watermark`. Update `DATABASE_SCHEMA.md` and `docs/ER_current.puml` in the same commit.

---

### Task 8: `sync_scheduler` refuses to start

**Files:**
- Modify: `internal/application/scheduler/sync_scheduler.go`
- Modify: `cmd/server/main.go:318-321`
- Test: `internal/application/scheduler/sync_scheduler_guard_test.go`

**Interfaces:**
- Produces: `func (s *SyncScheduler) Start(ctx context.Context) error` — signature **changes** to return an error. `main.go:321` must handle it.

- [ ] **Step 1: Write the failing test**

```go
func TestSyncSchedulerRefusesToStart(t *testing.T) {
	err := scheduler.NewSyncScheduler(svc, repo).Start(ctx)
	require.Error(t, err)
	require.Contains(t, err.Error(), "QUEUE_ENABLED",
		"the refusal must name the env var that caused it")
	require.Contains(t, err.Error(), "no mutual exclusion")
}
```

- [ ] **Step 2: Run and verify it fails**

Run: `go test ./internal/application/scheduler/ -run TestSyncSchedulerRefuses -v`
Expected: FAIL — `Start` returns nothing.

- [ ] **Step 3: Make `Start` return a refusal and propagate it**

`Start` returns an error naming `QUEUE_ENABLED` and stating that `SyncService` has no lock manager, and starts no goroutine. At `main.go:321` the error is returned from `run()` — the process refuses to boot rather than booting without a nightly, because booting silently is the failure mode this plan exists to remove.

**Keep the type, the 12-hour interval and `syncAll`.** Per the operator's decision (spec §4.6) this is a guard, not a deletion: the code and its reason stay in the tree.

- [ ] **Step 4: Run, mutation-check, commit**

Mutation: make `Start` return `nil` and launch the goroutine — compiles. The test must FAIL.

Message: `fix(scheduler): refuse to start the unlocked pre-queue sync loop`.

---

### Task 9: Webhook delivery dedupe and a transactional plan update

**Files:**
- Create: `migrations/000061_create_processed_webhooks.up.sql` / `.down.sql`
- Create: `internal/infrastructure/persistence/processed_webhook_repository.go`
- Modify: `internal/interfaces/http/handler/billing.go:80-96`
- Modify: `internal/application/service/billing_service.go:397-407`
- Modify: `internal/infrastructure/persistence/schema_version.go` (bump to 61)
- Modify: `DATABASE_SCHEMA.md`, `docs/ER_current.puml`, `docs/prds/16-billing.md`, `docs/designs/16-billing.md`
- Test: `internal/infrastructure/persistence/processed_webhook_repository_test.go`, `internal/interfaces/http/handler/billing_dedupe_test.go`

**Interfaces:**
- Consumes: `ExpectedSchemaVersion` from Task 6.
- Produces: `func (r *PostgresProcessedWebhookRepository) ClaimDelivery(ctx context.Context, provider, deliveryID string) (claimed bool, err error)`.

- [ ] **Step 1: Write the migration**

```sql
CREATE TABLE processed_webhooks (
    provider     TEXT        NOT NULL,
    delivery_id  TEXT        NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, delivery_id)
);
CREATE INDEX idx_processed_webhooks_processed_at ON processed_webhooks (processed_at);
```

The index is for a future retention prune, not for reads.

- [ ] **Step 2: Write the failing tests**

```go
func TestClaimDeliveryAdmitsOneCallerOnly(t *testing.T) {
	first, _ := repo.ClaimDelivery(ctx, "razorpay", "evt_123")
	second, _ := repo.ClaimDelivery(ctx, "razorpay", "evt_123")
	require.True(t, first); require.False(t, second)
}

// NOT a concurrency test — no DB harness (see Global Constraints). Guard the
// clause that makes the insert a claim, and pin the handler's use of it with a
// fake repository in billing_dedupe_test.go:
func TestClaimDeliveryUsesOnConflictDoNothing(t *testing.T) {
	body := funcBody(t, readRepoSource(t, "processed_webhook_repository.go"), "ClaimDelivery")
	if !strings.Contains(body, "ON CONFLICT (provider, delivery_id) DO NOTHING") {
		t.Error("ClaimDelivery does not use ON CONFLICT DO NOTHING.\n" +
			"A plain INSERT errors on the second delivery instead of reporting " +
			"'already claimed', and the handler cannot tell those apart.")
	}
}

func TestRazorpayWebhookProcessedOnlyOnce(t *testing.T) {
	// Two identical deliveries; the plan tier must be written once.
	require.Equal(t, 1, planUpdates)
	require.Equal(t, http.StatusOK, second.Code, "a duplicate still gets 200 — Razorpay must not retry")
}

func TestRazorpayWebhookWithNoDeliveryIDIsRefused(t *testing.T) {
	// A missing id must not mean "process everything". Fail closed.
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 0, planUpdates)
}
```

- [ ] **Step 3: Implement `ClaimDelivery` and wire it into the handler**

`INSERT … ON CONFLICT (provider, delivery_id) DO NOTHING`; `claimed` is `RowsAffected() == 1`.

In `billing.go:80-96`, read `X-Razorpay-Event-Id`, claim before calling `HandleWebhookEvent`, and return 200 either way — the existing "always 200 to prevent Razorpay retries" behaviour is deliberate and must be preserved. An **absent** event id is refused (logged at Error, not processed): fail closed, because processing an unidentifiable delivery is exactly the replay this task prevents.

- [ ] **Step 4: Make `updateUserPlanTier` transactional**

`billing_service.go:397-407` is `FindByID` → mutate → `Update`, and `user_repository.go:110-128` writes four columns, so two deliveries last-writer-wins across `email`, `role`, `plan_tier` and `onboarding_completed_at`. Replace with a single targeted `UPDATE users SET plan_tier = $2 WHERE id = $1` — the read-modify-write is unnecessary, which is a better fix than wrapping it in `SELECT … FOR UPDATE`.

Test: `TestUpdatingPlanTierDoesNotRewriteOtherUserColumns`.

- [ ] **Step 5: Register a retention pruner — `processed_webhooks` grows forever otherwise**

One row per delivery, never deleted. Add
`func (r *PostgresProcessedWebhookRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error)`
— the same signature as `audit_log_repository.go:58` and `audit_repository.go:23` — and
register it in `main.go` beside the other three:

```go
auditPruners = append(auditPruners, appservice.NamedAuditPruner{
    Name: "processed_webhooks", Prune: processedWebhookRepo.DeleteOlderThan})
```

**Why this is not caught by the existing guard, and why that matters more than the table.**
`TestEveryAuditTableHasARegisteredPruner` discovers its subjects with the regex
`CREATE\s+TABLE\s+…(\w*audit\w*)` (`audit_retention_coverage_test.go:68`) — it finds
tables with **"audit" in the name**. `processed_webhooks` has no such substring, so the
guard written precisely to stop unbounded append-only growth is structurally blind to the
table this task creates. Registering the pruner fixes this table; **Task 11 fixes the
guard**, and the guard is the part that protects the next one.

- [ ] **Step 6: Bump `ExpectedSchemaVersion` from 60 to 61**

Task 7 left it at `60`. `TestExpectedSchemaVersionMatchesTheMigrationsOnDisk` from Task 6
fails until this is done — that is the guard working.

- [ ] **Step 7: Record who changed a user's plan tier**

A Razorpay delivery moves a user between paid tiers and writes **no audit record at all**.
Every admin action audits (`AuditActionAdminRead`, `…AdminTriggerCatchup`, … —
`entity/audit_log.go:37-40`), but "who changed this user's plan, and when" is unanswerable
today. It is not a gap in the admin-coverage guard, because it is not an admin action.

Add `AuditActionBillingPlanChanged AuditAction = "BILLING_PLAN_CHANGED"` to
`entity/audit_log.go` and log it from `updateUserPlanTier` with the user id, the old tier,
the new tier and the provider delivery id. **Actor is nil** — the actor is Razorpay, not a
person, and inventing one would be a fabrication of exactly the kind this project has
already been burned by.

The `details` payload carries the delivery id and the two tier names and **never the
webhook body** — the established rule that audit details carry the shape of a change and
not the rows.

Test: `TestPlanTierChangeIsAudited`, asserting the action, the nil actor, both tiers
present, and that the raw payload is absent from `details`.

- [ ] **Step 8: Run everything, mutation-check, and commit**

Mutation: change `ON CONFLICT … DO NOTHING` to a plain `INSERT` wrapped so errors are swallowed — compiles. `TestClaimDeliveryAdmitsOneCallerOnly` must FAIL.

Message: `fix(billing): dedupe Razorpay deliveries and stop clobbering user rows`.

**Note for the implementer:** Shopify's five webhook endpoints are behind `cfg.WebhookVerifyEnabled`, which defaults to `off` (`router.go:162`, `config.go:496-518`), so they are dark. `ClaimDelivery` is provider-generic and `X-Shopify-Webhook-Id` is already captured at `webhook.go:61, 92, 117, 142, 167` — wiring those is **out of scope for this task**; record it in `future.md` with the `webhook.go` line numbers.

---

### Task 10: The stale documents and the exclusivity derivation

**Files:**
- Modify: `docs/developer/03-shopify-partner-integration.md:153`, `docs/developer/05-transaction-sync-engine.md:83`, `:103`
- Modify: `internal/infrastructure/queue/processors/full_sync_processor.go:36-37`
- Modify: `docs/MUST_FIX_FINDINGS.md:49`, `docs/derivations/sync-pipeline.md:194`, `CLAUDE.md` §8
- Modify: `docs/derivations/sync-pipeline.md` steps ⑰-⑳ (`:249`, `:263`, `:278`, `:290`) — **falsified by Tasks 3 and 4**
- Modify: `docs/derivations/shopify-webhook-ingress.md` step ④ (`:60-90`) — narrowed by Task 9
- Modify: `docs/derivations/durability-and-recovery.md:514`, `:683` — its cross-references to the sweep
- Create: `docs/derivations/mutual-exclusion.md`
- Modify: `docs/derivations/README.md`, `prompts.md`, `verification.md`, `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`

**Interfaces:** none.

- [ ] **Step 1: Correct the six stale claims**

Three say the Partner API limit is 4 req/s; live is **3** (`main.go:233` applies `WithRequestsPerSecond(cfg.Shopify.RateLimitRPS)` unconditionally over the struct default, and `config.go:175` is `3.0`). Two call the ledger rebuild non-atomic; `ReplaceForApp` is one transaction (`subscription_repository.go:114-140`). `CLAUDE.md` §8 still describes delete-then-replay.

Do not simply overwrite — add a dated correction line in each, matching how CLAUDE.md §9 and §13 already record their own corrections.

- [ ] **Step 2: Update the derivations this plan FALSIFIED**

Do this before writing the new one — a new derivation that contradicts an existing one is
worse than neither.

`sync-pipeline.md` steps ⑰-⑳ **are** the recovery derivation, and three of their ADDs are
no longer the real ones:

| Step | Says today | After this plan |
|---|---|---|
| ⑰ `:249` | orphaned jobs restart via the startup sweep | the sweep is lease-gated (Task 4) |
| ⑲ `:278` | "the pending-jobs pass re-enqueues without `ForceReleaseLock` and without…" | it now checks queue membership (Task 4 step 6) |
| ⑳ `:290` | the dead-worker path | releases only when the heartbeat is absent (Task 3) |

`shopify-webhook-ingress.md` step ④ (`:60-90`) carries the ⚠ *"The handlers still do
nothing."* Task 9 builds a provider-generic `ClaimDelivery` and wires Razorpay only, so
that note must be **narrowed, not deleted** — for Shopify it is still true, and saying so
is the useful part.

`durability-and-recovery.md:514` and `:683` both defer to `sync-pipeline.md` for the sweep;
check those cross-references still point at steps that say what they claim.

Per the derivations skill, **add a dated line in the step** rather than rewriting it
silently — *"Corrected 2026-12-25: an earlier version said X"* — because the history of why
a part changed is usually the most useful thing in the file. Run the citation diff the skill
specifies after editing:

```
git show HEAD:<path> | grep -oE '[a-zA-Z_/.-]+\.(go|sql):[0-9][0-9,-]*' | sort -u > /tmp/o
grep -oE '[a-zA-Z_/.-]+\.(go|sql):[0-9][0-9,-]*' <path> | sort -u | comm -23 /tmp/o -
```

- [ ] **Step 3: Write `docs/derivations/mutual-exclusion.md`**

Follow the `derivations` skill: one fenced slab holding the whole `WANT → need → ADD` chain, every ADD citing `file:line`, hazards as `⚠` one-liners in the slab with depth in `## Detail` toggles, then `## The reusable core = N pieces` and `## What this does not include`.

The chain runs: one app must not be rebuilt twice → the per-`(appID, syncType)` lock (`lock.go:46`) → a crashed holder must not block forever → `lockTTL` (`:13`) → a slow holder must not lose its lock → heartbeat + `ExtendLockIfOwner` (`:77`, `worker.go:374`) → a dead holder's lock must be reclaimable → `StealLock` gated on `HasHeartbeat` (`:94`, `worker.go:210-216`) → a crashed *process* leaves jobs with no holder at all → the recovery sweep (`recovery.go:51`) → **the sweep must not reclaim a live job** → Task 3's `ReleaseLockIfNoHeartbeat` → **two sweeps must not run at once** → Task 4's lease.

The centrepiece section is the one that earns the document: **what each mechanism defends against, and what breaks if you remove it.** The last two steps are the ones that did not exist before this plan, and the derivation must say so in the step.

- [ ] **Step 4: Review the derivation before committing**

Per the skill, dispatch a fresh reader as *a staff engineer joining next week who has to answer "can two workers rebuild one app at once?"*, with the repo and the draft, and ask them to verify each ADD against the code rather than assess the writing. Every derivation written for this repo so far has had a real defect found this way. Fold corrections in as dated lines in the step.

- [ ] **Step 5: Update the project's own records**

`docs/derivations/README.md` gets a table row matching the existing format (including the commit verified against). `prompts.md`, `verification.md`, `IMPLEMENTATION_LOG.md` and `TEST_PLAN.md` per CLAUDE.md's pre-commit checklist.

- [ ] **Step 6: Commit**

Message: `docs: correct six stale claims and derive mutual exclusion`. The body must list
the derivation steps whose ADD changed, so a reader of the log can find them without
re-reading the files.

---

### Task 11: Make the retention guard discover every table, not every "audit" table

**Files:**
- Modify: `internal/infrastructure/persistence/audit_retention_coverage_test.go:56-80`
- Create: `internal/infrastructure/persistence/retention_exemptions.go`
- Test: the guard is the test.

**Interfaces:**
- Consumes: the `processed_webhooks` pruner registration from Task 9.
- Produces: `var retentionExempt = map[string]string{...}` — table name to the **reason** it
  is deliberately unpruned.

**Why this task exists.** Task 9 found that a table created to hold one row per webhook
delivery, forever, is invisible to the guard written to catch exactly that — because the
guard discovers by matching `(\w*audit\w*)` against `CREATE TABLE` statements
(`audit_retention_coverage_test.go:68`). It discovers its subjects, which is the right
shape, but through a **name heuristic**, which means any append-only table not called
`*audit*` slips through silently. Fixing the one table leaves the next one exposed.

- [ ] **Step 1: Write the failing guard**

Widen the regex to capture **every** created table, then require each to be in exactly one
of two places:

```go
func TestEveryTableIsEitherPrunedOrExemptWithAReason(t *testing.T) {
	for table := range allTablesFromMigrations(t, root) {
		_, pruned := registeredAuditPruners(t, root)[table]
		reason, exempt := retentionExempt[table]
		switch {
		case pruned && exempt:
			t.Errorf("%s is both pruned and exempt — pick one", table)
		case !pruned && !exempt:
			t.Errorf("%s has no pruner and no exemption reason.\n"+
				"If it grows without bound, register a NamedAuditPruner. If it is "+
				"deliberately kept forever, add it to retentionExempt with WHY.", table)
		case exempt && strings.TrimSpace(reason) == "":
			t.Errorf("%s is exempt with an empty reason", table)
		}
	}
}
```

The exemption map is an **allow-list that must be written out**, which is the point: a new
table cannot be added without someone deciding which kind it is. An empty reason fails, so
the map cannot be used to wave tables through.

- [ ] **Step 2: Run and watch it fail loudly**

Run: `go test ./internal/infrastructure/persistence/ -run TestEveryTableIsEither -v`
Expected: FAIL, naming every table in `migrations/` that is neither pruned nor exempt.
This is the one task whose first run is *supposed* to produce a long list.

- [ ] **Step 3: Classify every existing table**

Populate `retentionExempt` with a one-line reason per table. Most are current-state tables
where rows are updated in place and retention is meaningless — say that, per table, in its
own words. Do **not** write one reason and paste it everywhere: a repeated reason is a
reader's signal that nobody looked.

Tables that turn out to be append-only and unpruned are **findings**, not exemptions. Record
each in `future.md` with its migration number rather than quietly exempting it — this guard
exists because that is what happened to `processed_webhooks`.

- [ ] **Step 4: Run and verify it passes**

Run: `go test ./internal/infrastructure/persistence/ -run TestEveryTableIsEither -v`
Expected: PASS

- [ ] **Step 5: Mutation check — the one that matters**

Add a throwaway migration creating `CREATE TABLE growth_test (id UUID PRIMARY KEY);`,
register nothing, exempt nothing. Re-run: the guard must FAIL naming `growth_test`. Delete
the migration. **This is the mutation that proves the guard discovers rather than lists** —
and it is the mutation the original guard would have passed, because `growth_test` has no
"audit" in its name.

- [ ] **Step 6: Replace the old guard and commit**

`TestEveryAuditTableHasARegisteredPruner` is now subsumed. Delete it rather than keeping
both — two guards over one property is how one of them rots unnoticed.

Message: `test(security): the retention guard must see every table, not every audit table`.
Body records that `processed_webhooks` was the table that exposed the heuristic.

---

### Task 12: Close the unlocked rebuild route

**Added 2026-12-25**, after the whole-branch review. Not in the original plan — found by the
fresh-reader review of `docs/derivations/mutual-exclusion.md`, confirmed live, and the
operator chose to fix rather than park it.

**Files:**
- Modify: `internal/interfaces/http/handler/sync.go` (or wherever `SyncApp`/`SyncAllApps` live)
- Modify: `internal/interfaces/http/router/router.go` around `:577`
- Modify: `cmd/server/main.go` (the `syncHandler` construction near `:328`)
- Test: `internal/interfaces/http/router/unlocked_rebuild_test.go`

**Interfaces:**
- Consumes: nothing from earlier tasks.
- Produces: a guard that refuses the legacy sync routes while `cfg.Queue.Enabled`.

**The defect.** `POST /api/v1/sync/{appID}` (`router.go:577`) and
`POST /sync/transactions/{appID}` reach `SyncHandler.SyncApp` → `SyncService.SyncApp` →
`RebuildFromTransactions`, synchronously, and `SyncService` holds **no lock manager** —
`grep -c 'lockManager\|LockManager\|AcquireLock' internal/application/service/sync_service.go`
returns 0. The handler is wired **unconditionally** at `main.go:328`, outside the
`if !cfg.Queue.Enabled` block beneath it. Two concurrent POSTs rebuild one app's ledger, at a
single instance, with no precondition and no race window.

Task 8 of this plan made `SyncScheduler` refuse to start because "SyncService has no mutual
exclusion for multi-instance use". **The scheduler that calls this service was guarded; the
HTTP route to the same service was not.**

**Why refusal is safe, verified before this task was written:**
- The live Flutter app calls only `/api/v1/sync/enqueue/{appID}`, `/jobs`, `/jobs/{id}` and
  `/jobs/{id}/cancel` (`frontend-flutter/lib/services/sync_status_service.dart:97,116,128`).
  It never calls the legacy route.
- `appHandler.SetSyncTrigger` prefers `queueSyncService` (`main.go:1190`) and falls back to
  `syncService` only when the queue is off (`:1193`).

So with `QUEUE_ENABLED=true` — the default in both the config and `deploy/cohost` — the legacy
HTTP route is the **only** live consumer of the unlocked path.

- [ ] **Step 1: Write the failing test**

```go
func TestLegacySyncRoutesRefuseWhenQueueEnabled(t *testing.T) {
	// The unlocked rebuild path must not be reachable while the queue owns syncing.
	// 409 Conflict: the request is well-formed, the server state forbids it.
	rec := postTo(t, routerWithQueueEnabled(t), "/api/v1/sync/"+appID)
	if rec.Code != http.StatusConflict {
		t.Fatalf("legacy sync route returned %d, want 409 while QUEUE_ENABLED is true", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "enqueue") {
		t.Error("the refusal must name the endpoint to use instead")
	}
}

func TestLegacySyncRoutesStillWorkWhenQueueDisabled(t *testing.T) {
	// With the queue off there is no alternative, and SyncScheduler already
	// refuses to boot — so the route is the only sync there is.
	if rec.Code == http.StatusConflict { t.Fatal("refused with no queue to fall back on") }
}
```

- [ ] **Step 2: Run and verify it fails**

- [ ] **Step 3: Add the guard**

Refuse with **409 Conflict** and a body naming `/api/v1/sync/enqueue/{appID}`. Decide and
state in a comment whether the guard lives in the router (route not mounted) or the handler
(mounted, refuses) — **the handler is preferred**, so an operator hitting the old path gets an
explanation rather than a 404 that reads like a deploy fault.

- [ ] **Step 4: Verify both tests pass**

- [ ] **Step 5: Mutation check**

Remove the guard in a form that still compiles. `TestLegacySyncRoutesRefuseWhenQueueEnabled`
must fail. Restore.

- [ ] **Step 6: `demo_service.go:144`**

A fourth unlocked `RebuildFromTransactions` caller. Determine whether it is reachable outside
demo mode. If it is, guard it the same way; if not, add a comment saying why it is safe and
record it in `future.md`. **Do not guess** — read the call path.

- [ ] **Step 7: Update the records**

`future.md` — mark the unlocked-route finding FIXED. `DECISIONS.md` — an ADR for refusing the
legacy route rather than adding a lock to `SyncService`, with the reason: `SyncService` is the
pre-queue path and giving it a lock manager would mean maintaining two locked sync
implementations. Correct `docs/derivations/mutual-exclusion.md`'s centrepiece, whose title
answer is currently "Yes" **because of this route** — with the route guarded, re-derive that
answer and say what it is now.

- [ ] **Step 8: Commit**

Message: `fix(sync): refuse the unlocked legacy rebuild route while the queue owns syncing`.

---

## Out of scope — do not build these

Listed because each is adjacent enough that an implementer might reach for it:

- **Fencing.** Task 2 makes a lost lock *visible*; it must not cancel the job. Monotonic write tokens are spec §5, deliberately deferred.
- **The `ROLE` split, scheduler leases for the five schedulers, the Redis Partner API limiter, nginx.** Phases 2 and 3.
- **Deleting `SyncScheduler` or `ForceReleaseLock`.** Both stay; Task 8 guards one and Task 3 leaves the other as the operator-force primitive.
- **Shopify webhook dedupe.** Task 9 builds a provider-generic claim but wires only Razorpay; the Shopify endpoints are dark by default.
- **`sent_notifications`, `MaxConns`/`MinConns` as config.** Approved for phase 2 only, or not yet approved.
