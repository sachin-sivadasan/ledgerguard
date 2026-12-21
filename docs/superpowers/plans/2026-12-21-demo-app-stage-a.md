# Demo App (Stage A — backend) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the backend's fabricated demo numbers with a real, seeded demo app that the existing settings toggle reveals and hides.

**Architecture:** A demo app is an ordinary `apps` row flagged `is_demo`, owned by the developer's own partner account, holding real `subscriptions`, `transactions` and `daily_metrics_snapshot` rows written from a fixture whose dates are offsets from the seeding moment. Every read path queries it normally; the only special-casing is that demo apps are excluded from the plan's app limit and from cross-app aggregates. Enabling is delete-then-seed, so it is idempotent and the dates are always fresh.

**Tech Stack:** Go 1.25, pgx/pgxpool, golang-migrate, chi, Postgres.

**Spec:** `docs/superpowers/specs/2026-12-21-demo-app-design.md` — read it first, especially *"What is actually there today"*, which corrects an earlier estimate.

## Global Constraints

- **Stage A is backend only.** Do not touch `frontend-flutter/` or `frontend/app/`. The 33 provider demo branches and 14 mock files are Stage B.
- Next migration number is **000050**; `000049` is the last. Pairs under `backend/migrations/`.
- **Demo rows are real rows.** No value may be computed at read time for being a demo app. If a number cannot be produced by a normal query over seeded rows, the fixture is wrong, not the query.
- **Every date in the fixture is an offset from a single `seededAt` instant**, never a literal. A fixture with `2026-12-01` in it is a bug this design exists to prevent.
- Domain layer has zero external dependencies (CLAUDE.md §3). The seeder belongs in `internal/application/service`; the fixture may live in `internal/domain/service` only if it imports nothing.
- `go test ./...` passes and `gofmt -l .` is empty before every commit.
- Commits `feat:`/`fix:`/`test:`/`docs:`; **no `Co-Authored-By`**.

## Review Focus

- **A cross-app aggregate that was missed.** `FindByPartnerAccountID` has **7 non-test callers** (`handler/metrics.go:390`, `handler/app.go:164`, `chat/graphql/schema.resolvers.go:356`, `revenue_api/.../usage_status_service.go:173`, `revenue_api/.../subscription_status_service.go:134`, `scheduler/daily_catchup_scheduler.go:130`, `scheduler/notification_scheduler.go:130`, `application/service/sync_service.go:273`). Each must be decided deliberately — include or exclude — and the decision recorded. *Task 4 owns this and must enumerate mechanically, not from this list.*
- **The demo app being synced.** A sync would delete the seeded subscriptions and replace them with nothing, because the demo app has no Partner API counterpart. *Task 3.*
- **A FREE developer locked out of connecting their real app** because the demo app filled their one slot. *Task 4.*
- **Enabling twice, or enabling when rows already exist.** Delete-then-seed must be idempotent and must not leave orphans. *Task 3.*
- **A seeded date that lands in the future**, or a risk state the fixture claims but the risk engine would not compute from the seeded charge dates. A fixture asserting "CHURNED" while the dates say otherwise makes every risk screen lie in a new way. *Task 2.*

---

### Task 1: The `is_demo` flag

**Files:**
- Create: `backend/migrations/000050_add_is_demo_to_apps.{up,down}.sql`
- Modify: `backend/internal/domain/entity/app.go` (add `IsDemo bool`), `backend/internal/infrastructure/persistence/app_repository.go` (INSERT column list, every SELECT list, both scan paths)
- Test: `backend/internal/infrastructure/persistence/upsert_scoping_test.go` (extend — the package has no DB harness; this file already holds its SQL-shape guards)

**Interfaces:**
- Produces: `entity.App.IsDemo bool`; every `App` returned by the repository carries it.

- [ ] **Step 1: Write the failing shape guard.** In `upsert_scoping_test.go`, assert `is_demo` appears in the apps INSERT column list and in every `SELECT` list in `app_repository.go`. A column added to the table and missed in one scan path returns a zero value silently, which is the defect this guard exists for.
- [ ] **Step 2: Run it and watch it fail.** `cd backend && go test ./internal/infrastructure/persistence/ -run TestAppsCarryIsDemo -v`
- [ ] **Step 3: Write migration 000050.** `ALTER TABLE apps ADD COLUMN IF NOT EXISTS is_demo BOOLEAN NOT NULL DEFAULT FALSE;` plus a partial index `CREATE INDEX IF NOT EXISTS idx_apps_demo ON apps(partner_account_id) WHERE is_demo;`. The comment states why the flag exists and that a demo app is otherwise an ordinary app. Down drops both.
- [ ] **Step 4: Add the field and thread it through the repository.** `IsDemo` on the entity; the column in the INSERT, in all SELECT lists, and in both scan paths.
- [ ] **Step 5: Run the guard and the full suite.** Expected PASS; `go test ./...` green.
- [ ] **Step 6: Commit.**

### Task 2: The fixture

**Files:**
- Create: `backend/internal/application/service/demo_fixture.go`
- Test: `backend/internal/application/service/demo_fixture_test.go`

**Interfaces:**
- Produces: `DemoFixture(seededAt time.Time, appID uuid.UUID) ([]*entity.Subscription, []*entity.Transaction)` — pure, deterministic for a given `seededAt`, no I/O. **Snapshots are deliberately not here**: Task 3 derives them from the transactions via the existing rebuild, so the demo series is produced by production code.

- [ ] **Step 1: Write the failing tests.** The fixture is where this design succeeds or fails, so its tests are assertions about the *shape of the data*, not about row counts:

```go
func TestDemoFixture_CoversEveryRiskState(t *testing.T)
// For each of SAFE, ONE_CYCLE_MISSED, TWO_CYCLES_MISSED, CHURNED: at least one
// subscription whose ExpectedNextChargeDate, run through service.NewRiskEngine().
// ClassifyRisk(sub, seededAt), yields that state. Assert the ENGINE's verdict, not a
// hardcoded RiskState field — a fixture that claims CHURNED while its dates say SAFE
// makes every risk screen lie in a new way.

func TestDemoFixture_DatesAreRelativeToSeedTime(t *testing.T)
// Build at two seededAt values a year apart; assert every subscription's and
// transaction's date shifts by the same delta, and that no date is after seededAt.

func TestDemoFixture_CoversBothChargeTypesAndARefund(t *testing.T)
// At least one RECURRING, one USAGE and one REFUND transaction. CLAUDE.md §7 keeps
// these separate, so a demo that never exercises the split demonstrates nothing.

func TestDemoFixture_IsDeterministic(t *testing.T)
// Same seededAt twice → identical GIDs, domains and amounts. No rand, no uuid.New()
// for anything a later seed must match.

func TestDemoFixture_AllRowsBelongToTheGivenApp(t *testing.T)
// Every subscription and transaction carries the appID passed in, and nothing else.
```

- [ ] **Step 2: Run them and watch them fail** with "undefined: DemoFixture".
- [ ] **Step 3: Implement `DemoFixture`.** ~8 stores. Every date as `seededAt.AddDate(...)` or `seededAt.Add(-n * 24 * time.Hour)`. Use `uuid.NewSHA1(uuid.NameSpaceDNS, []byte("lg-demo-"+domain))` for stable ids so a re-seed is recognisable. Domains under a reserved suffix — `*.demo.myshopify.com` — so no seeded row can ever collide with a real shop.
- [ ] **Step 4: Run the tests.** Expected PASS.
- [ ] **Step 5: Commit.**

### Task 3: The seeder and the endpoints

**Files:**
- Create: `backend/internal/application/service/demo_service.go`, `demo_service_test.go`
- Create: `backend/internal/interfaces/http/handler/demo.go`, `demo_test.go`
- Modify: `backend/internal/interfaces/http/router/router.go`, `backend/cmd/server/main.go`

**Interfaces:**
- Consumes: `entity.App.IsDemo` (Task 1); `DemoFixture` (Task 2).
- Produces: `DemoService.Enable(ctx, partnerAccountID uuid.UUID) (*entity.App, error)`, `DemoService.Disable(ctx, partnerAccountID uuid.UUID) error`; `POST /api/v1/demo` → 200 with the app; `DELETE /api/v1/demo` → 204.

- [ ] **Step 1: Write the failing tests.**

```go
func TestDemoService_EnableIsIdempotent(t *testing.T)
// Enable twice; assert exactly one demo app exists for the account afterwards, and
// that the second call deleted the first one's subscriptions rather than adding to
// them.

func TestDemoService_EnableReseedsRatherThanReusing(t *testing.T)
// Enable at T, enable again at T+1y; assert the stored charge dates moved. This is
// the whole reason the toggle re-seeds instead of unhiding.

func TestDemoService_DisableRemovesEverything(t *testing.T)
// After Disable: no demo app, no subscriptions for it, no transactions, no snapshots.
// Assert on the repository fakes' contents, not on a nil error.

func TestDemoService_NeverTouchesARealApp(t *testing.T)
// An account with one real app and one demo app: Disable removes only the demo rows.
// Assert the real app and its subscriptions survive.

func TestDemoService_SeededAppIsNotSyncable(t *testing.T)
// The created app has TrackingEnabled == false, so no scheduler picks it up.
```

- [ ] **Step 2: Run and watch fail.**
- [ ] **Step 3: Implement `DemoService`.** `Enable` = delete any existing demo app for the account (cascade removes its children), then insert the app with `IsDemo: true`, `TrackingEnabled: false`, `PartnerAppID: "gid://partners/App/lg-demo"`, then the fixture's rows via the existing repository methods. One transaction if the repositories allow it; if not, say so in the step's commit message rather than pretending.

  **Snapshots are derived, not fixtured.** `DemoFixture` returns subscriptions and transactions only. After writing them, call the existing rebuild path (`LedgerService.RebuildFromTransactions`, which also backfills the snapshot series) so the demo app's trend lines are produced by the same code that produces a real app's. A fixture that hand-wrote snapshots could disagree with its own transactions, which is the defect `durability-and-recovery.md`'s centrepiece is about. The cost is that the demo app inherits every rebuild quirk — accept it and say so in the ADR; a demo that lies differently from production is worse than one that shares its flaws.
- [ ] **Step 4: Implement the handler and wire the routes** under the authenticated group, resolving the partner account the way the siblings do (`resolvePartnerAccount`).
- [ ] **Step 5: Run the tests and the full suite.**
- [ ] **Step 6: Commit.**

### Task 4: Exclusions

**Files:**
- Modify: whichever of the `FindByPartnerAccountID` callers the enumeration in Step 1 says
- Test: alongside each modified caller

**Interfaces:**
- Consumes: `entity.App.IsDemo`.

- [ ] **Step 1: Enumerate mechanically and decide each.** `grep -rn "FindByPartnerAccountID" backend/internal --include="*.go" | grep -v _test`. For **every** hit, record in the commit message whether demo apps are included or excluded and why. Expect roughly 7–8 callers; **use the grep's answer, not that number** — five documents in this project shipped a count stated as exhaustive that was not, and this is the plan's single highest-risk step.
- [ ] **Step 2: Write the failing tests** for the two the spec names as anti-goals:

```go
func TestGetAggregateMetrics_ExcludesDemoApps(t *testing.T)
// An account with one real app (MRR 1000) and one demo app (MRR 99999): the aggregate
// reports 1000. Demo revenue in a real total is a new version of the bug being removed.

func TestCreateApp_DemoAppDoesNotConsumeTheLimit(t *testing.T)
// A FREE org (MaxApps 1) with a demo app present can still create its first real app.
```

- [ ] **Step 3: Run and watch both fail.**
- [ ] **Step 4: Apply the exclusions** decided in Step 1.
- [ ] **Step 5: Run the tests and the full suite.**
- [ ] **Step 6: Commit**, with the full caller enumeration and each decision in the message.

### Task 5: Delete the backend fabrication

**Files:**
- Modify: `backend/internal/interfaces/http/handler/metrics.go` (`writeMockPeriodMetrics` at `:502`, called `:247` and `:265`; `hashString` at `:491`, used `:451`)
- Test: `backend/internal/interfaces/http/handler/metrics_test.go`

- [ ] **Step 1: Write the failing tests.**

```go
func TestGetPeriodMetrics_NoSnapshotsReturnsZeros(t *testing.T)
// A real app with no snapshot rows returns zeros (or 404), NOT the fabricated
// 100000 * (1 + month*0.05 + (year-2025)*0.60). F14.

func TestGetAnalytics_NoSubscriptionsReturnsZeros(t *testing.T)
// An app with zero subscriptions reports zero, not hashString-seeded figures. F15.
```

- [ ] **Step 2: Run and watch them fail** against the current fabricating behaviour. Record the fabricated values the failure prints — that output is the evidence F14 and F15 were real.
- [ ] **Step 3: Delete `writeMockPeriodMetrics` and `hashString` and their call sites**, returning zeros.
- [ ] **Step 4: Run the tests and the full suite.**
- [ ] **Step 5: Commit**, quoting the fabricated numbers the Step 2 failure printed.

### Task 6: Documentation

- [ ] ADR: demo mode is a seeded app, not fabricated values — including why a shared row was rejected (tenancy) and why seed-once was rejected (dates go stale).
- [ ] `DATABASE_SCHEMA.md`: the column, the index, migration 000050.
- [ ] `docs/derivations/demo-mode.md`: a dated head note saying Stage A changed what the document describes, naming the steps affected. Do **not** rewrite it — Stage B changes it again.
- [ ] `docs/DERIVATION_FINDINGS.md`: F14 and F15 closed with their commits; F17 and F18 annotated as Stage B.
- [ ] `TEST_PLAN.md`: a section for the new tests. `IMPLEMENTATION_LOG.md`, `verification.md`, `prompts.md`.
- [ ] State plainly in `verification.md` that **nothing ran against a database** — the seeder's SQL is unexecuted, as with every migration since 000045.
