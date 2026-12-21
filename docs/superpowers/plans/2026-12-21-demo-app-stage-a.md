# Demo App (Stage A — backend) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the backend's fabricated demo numbers with a real, seeded demo app that the existing settings toggle reveals and hides.

**Architecture:** A demo app is an ordinary `apps` row flagged `is_demo`, owned by the developer's own partner account, holding real `subscriptions`, `transactions` and `daily_metrics_snapshot` rows **derived by the production rebuild** from a fixture of transactions whose dates are offsets from the seeding moment. Every read path queries it normally; the only special-casing is that demo apps are excluded from the plan's app limit, from cross-app aggregates, from onboarding's "has apps" test, and from the schedulers. Enabling is delete-then-seed, so it is idempotent and the dates are always fresh.

**Tech Stack:** Go 1.25, pgx/pgxpool, golang-migrate, chi, Postgres.

**Spec:** `docs/superpowers/specs/2026-12-21-demo-app-design.md` — read it first, including its dated correction about what Stage A does *not* achieve.

**Revised 2026-12-21 after a plan review** that found four Critical defects in the first version. Each amendment is marked `[C…]`/`[I…]`/`[S…]` so the reasoning survives. The review's load-bearing findings were re-verified by the controller against the code before amending.

## Global Constraints

- **Stage A is backend only.** Do not touch `frontend-flutter/` or `frontend/app/`. The 33 provider demo branches and 14 mock files are Stage B.
- **Stage A must not be released to users without Stage B** (spec correction). Stage B carries the banner; between the stages a demo app is an unlabelled real app. Stage A therefore ships the minimum server-sourced marker: `is_demo` in the apps response and a `[DEMO] ` name prefix.
- Next migration number is **000050**; `000049` is the last.
- **Demo rows are real rows.** No value may be computed at read time for being a demo app.
- **Every date in the fixture is an offset from a single `seededAt` instant**, never a literal.
- **The seeder must never write `shops`.** `[S1]` It is a global table keyed on `myshopify_domain` with no `app_id` (`migrations/000029:1-13`); two accounts seeding the same demo domain would fight over one row. Demo stores therefore render without logo/country/currency, and `subscription_events` is never seeded so the detail timeline is empty. Both are acceptable and must be stated in the ADR, not discovered in Stage B.
- Domain layer has zero external dependencies (CLAUDE.md §3). The seeder lives in `internal/application/service`.
- `go test ./...` passes and `gofmt -l .` is empty before every commit. Commits `feat:`/`fix:`/`test:`/`docs:`; **no `Co-Authored-By`**.

## Review Focus

- **A cross-app site that was missed.** The enumeration is **11** non-test call sites, not the 7 the first version guessed — and three of them (`ListApps`, both `onboarding_handler` sites) were absent from the plan entirely, two of those being outright bugs. *Task 5.*
- **Demo rows reaching the public Revenue API and surviving Disable.** `api_subscription_status.app_id` has **no foreign key** (`migrations/000013:5`), so cascade does not clean it. *Task 1 and Task 4.*
- **The demo app being synced nightly.** `DailyCatchupScheduler` honours no `TrackingEnabled` check. *Task 4.*
- **A fixture whose claimed risk state is not the one that gets stored**, because the rebuild recomputes it with a *different* `ClassifyRisk` than the one CLAUDE.md calls authoritative. *Task 2.*
- **A failed `Enable` leaving a half-seeded app** showing wrong-but-real numbers. `Enable` cannot be one transaction. *Task 4.*

---

### Task 1: The `is_demo` flag and the missing foreign key

**Files:**
- Create: `backend/migrations/000050_add_is_demo_to_apps.{up,down}.sql`
- Modify: `backend/internal/domain/entity/app.go`, `backend/internal/infrastructure/persistence/app_repository.go`, `backend/internal/interfaces/http/handler/app.go` (the `ListApps` response map at `:255-266`)
- Test: `backend/internal/infrastructure/persistence/upsert_scoping_test.go`, `backend/internal/interfaces/http/handler/app_test.go`

**Interfaces:**
- Produces: `entity.App.IsDemo bool`, carried by every `App` the repository returns and emitted as `"is_demo"` by `ListApps`.

- [ ] **Step 1: Write the failing guards.** In `upsert_scoping_test.go`, assert `is_demo` appears in the apps INSERT column list and in every `SELECT` list in `app_repository.go` — a column missed in one scan path returns a zero value silently. In `app_test.go`, assert `ListApps`' JSON carries `is_demo`. `[I2]` **Without that field the client cannot tell which app is the demo app, and Stage B cannot begin** — the toggle is client-only and unpersisted today, so the app's existence is the only state there is.
- [ ] **Step 2: Run them and watch them fail.**
- [ ] **Step 3: Write migration 000050.** `ALTER TABLE apps ADD COLUMN IF NOT EXISTS is_demo BOOLEAN NOT NULL DEFAULT FALSE;` — and `[C5]` **add the foreign key `api_subscription_status.app_id` never had**: `ALTER TABLE api_subscription_status ADD CONSTRAINT api_subscription_status_app_id_fkey FOREIGN KEY (app_id) REFERENCES apps(id) ON DELETE CASCADE;`. Guard with `DROP CONSTRAINT IF EXISTS` first, per migrations 45/48/49. Cheap now because the database is empty, and it closes the orphan class rather than only this instance. **No partial index** `[S4]` — `idx_apps_partner_account_id` already covers every query here, and nothing filters on `is_demo` alone.
- [ ] **Step 4: Add the field, thread it through the repository, and emit it from `ListApps`.**
- [ ] **Step 5: Run the guards and the full suite. Commit.**

### Task 2: The fixture — transactions only

**Files:**
- Create: `backend/internal/application/service/demo_fixture.go`, `demo_fixture_test.go`

**Interfaces:**
- Produces: `DemoFixture(seededAt time.Time, appID uuid.UUID) []*entity.Transaction` — pure, deterministic, no I/O.

`[I3]` **It returns transactions only, not subscriptions.** The rebuild re-derives one subscription per domain from the transactions and overwrites every field a fixture could set — `BasePriceCents` ← `GrossAmountCents` (`ledger_service.go:239-242`), `Status` ← `tx.SubscriptionStatus` (`:260-263`), `ShopName` ← `tx.ShopName` (`:272`), `ActivatedAt` (`:285-297`), `ExpectedNextChargeDate` (`:300-303`), `RiskState` (`:308`), and `PlanName` is hardcoded `""` (`:271`). Returning subscriptions invites a builder to write rows the next call overwrites.

Three traps the fixture must respect, all verified in the rebuild:
- **A domain with no RECURRING transaction produces no subscription** (`ledger_service.go:220-222`). The required USAGE and REFUND coverage must attach to stores that *also* have a recurring charge, or those stores silently vanish.
- **`detectBillingInterval` needs ≥2 transactions** or defaults to MONTHLY (`:313-315`); set `tx.BillingInterval` explicitly (`:229-236`).
- **Risk state is reachable only through transaction dates and `tx.SubscriptionStatus`**, never directly.

- [ ] **Step 1: Write the failing tests.**

```go
func TestDemoFixture_RebuildYieldsEveryRiskState(t *testing.T)
// Build the fixture, run it through the rebuild, and assert the STORED risk states
// cover SAFE, ONE_CYCLE_MISSED, TWO_CYCLES_MISSED and CHURNED.
// [C2] Assert what the rebuild stores — NOT service.NewRiskEngine().ClassifyRisk.
// There are two divergent implementations: risk_engine.go:24 (which CLAUDE.md §13
// calls authoritative, and which short-circuits on terminal status BEFORE the
// days-past-due math) and entity/subscription.go:87 (which has no status
// short-circuit at all). The rebuild calls the ENTITY one at ledger_service.go:308.
// A fixture store with Status "CANCELLED" and a recent charge classifies CHURNED by
// the engine and is STORED as SAFE by the entity method. Asserting the engine would
// make this test pass while the demo data says the opposite.

func TestDemoFixture_TransactionDatesAreRelativeAndNotFuture(t *testing.T)
// Build at two seededAt values a year apart; every transaction date shifts by the
// same delta, and no TRANSACTION date is after seededAt.
// [I1] Scoped to transaction dates deliberately. A SAFE store needs a FUTURE
// ExpectedNextChargeDate (subscription.go:89-93), which the rebuild derives — so
// "no date after seededAt" is false for derived subscription dates and must not be
// asserted over them.

func TestDemoFixture_CoversBothChargeTypesAndARefund(t *testing.T)
// At least one RECURRING, one USAGE and one REFUND — each USAGE/REFUND attached to a
// domain that also has a RECURRING charge, or the store produces no subscription.

func TestDemoFixture_IsDeterministic(t *testing.T)
// Same seededAt twice → identical GIDs, domains and amounts. No rand, no uuid.New().

func TestDemoFixture_AllRowsBelongToTheGivenApp(t *testing.T)
```

- [ ] **Step 2: Run them and watch them fail** with "undefined: DemoFixture".
- [ ] **Step 3: Implement `DemoFixture`.** ~8 stores. Dates as `seededAt.AddDate(...)`. Stable ids via `uuid.NewSHA1(uuid.NameSpaceDNS, []byte("lg-demo-"+domain))`. Domains under `*.demo.myshopify.com` — Shopify issues single-label `handle.myshopify.com`, so the suffix cannot collide with a real shop.
- [ ] **Step 4: Run the tests. Commit.**

### Task 3: Delete the backend fabrication

`[S2]` **Before Task 5, deliberately.** `GetAggregateMetrics` currently fabricates for any app whose `summary.SubscriptionCount == 0` (`handler/metrics.go:451-464`), so Task 5's exclusion test would otherwise pass for the wrong reason — the demo app would be fabricated into the total regardless of the exclusion.

**Files:** `backend/internal/interfaces/http/handler/metrics.go`, `metrics_test.go`

- [ ] **Step 1: Write the failing tests.**

```go
func TestGetPeriodMetrics_NoSnapshotsReturnsZeros(t *testing.T)
// A real app with no snapshot rows returns zeros, NOT 100000 * (1 + month*0.05 +
// (year-2025)*0.60). F14, handler/metrics.go:247, :265, :502.

func TestGetAggregateMetrics_ZeroSubscriptionsReportsZero(t *testing.T)
// [S3] The F15 site is GetAggregateMetrics (:451), not a "GetAnalytics". The trigger
// is summary.SubscriptionCount == 0, which fires even when the aggregator SUCCEEDED
// and legitimately returned zero — so the fix is removing a branch that overwrites
// real zeros, not only deleting hashString.
```

- [ ] **Step 2: Run and watch them fail.** Record the fabricated values the failure prints — that output is the evidence F14 and F15 were real, and F15 is currently only "Reviewed", not Verified.
- [ ] **Step 3: Delete `writeMockPeriodMetrics` (`:502`), `hashString` (`:491`) and their call sites**, returning zeros.
- [ ] **Step 4: Run the tests and the full suite. Commit**, quoting the fabricated numbers from Step 2.

### Task 4: The seeder, the endpoints, and the scheduler guard

**Files:**
- Create: `backend/internal/application/service/demo_service.go`, `demo_service_test.go`; `backend/internal/interfaces/http/handler/demo.go`, `demo_test.go`
- Modify: `backend/internal/application/scheduler/daily_catchup_scheduler.go:135`, `backend/internal/interfaces/http/router/router.go`, `backend/cmd/server/main.go`

**Interfaces:**
- Consumes: `entity.App.IsDemo` (Task 1); `DemoFixture` (Task 2).
- Produces: `DemoService.Enable(ctx, partnerAccountID uuid.UUID) (*entity.App, error)`, `DemoService.Disable(ctx, partnerAccountID uuid.UUID) error`; `POST /api/v1/demo` → 200 with the app; `DELETE /api/v1/demo` → 204.

- [ ] **Step 1: Write the failing tests.**

```go
func TestDemoService_EnableIsIdempotent(t *testing.T)
// Enable twice; exactly one demo app afterwards, and the second call replaced the
// first one's rows rather than adding to them.

func TestDemoService_EnableReseedsRatherThanReusing(t *testing.T)
// Enable at T, again at T+1y; the stored charge dates moved. This is why the toggle
// re-seeds instead of unhiding.

func TestDemoService_EnableWritesASnapshotSeries(t *testing.T)
// [C1] More than one snapshot row. RebuildFromTransactions writes exactly ONE
// (ledger_service.go:149-157); the series comes from BackfillHistoricalSnapshots
// (:365), which is a SEPARATE method taking transactions as an argument. With only
// the rebuild, every trend line is a single point and GetPeriodMetrics returns
// Previous == nil — which, after Task 3, renders zeros for any non-today range.

func TestDemoService_DisableRemovesEverythingIncludingTheReadModel(t *testing.T)
// No demo app, no subscriptions, no transactions, no snapshots — and no
// api_subscription_status rows. [C5] That table's app_id has no FK before migration
// 000050, and nothing else would ever clean it, so demo rows would survive the
// toggle being switched off and keep being served by the public Revenue API.

func TestDemoService_NeverTouchesARealApp(t *testing.T)
// An account with one real and one demo app: Disable removes only the demo rows.

func TestDemoService_FailedEnableLeavesNothingBehind(t *testing.T)
// [I5] Enable cannot be one transaction — AppRepository exposes no transaction
// handle and ReplaceForApp opens its own (subscription_repository.go:106), so Enable
// spans ≥4 commits. Inject a repository error mid-sequence and assert no demo app
// remains: on any error after the app row is created, Enable deletes it.

func TestDailyCatchupScheduler_SkipsDemoApps(t *testing.T)
// [C3] Assert the scheduler ENQUEUES NOTHING for a demo app. TrackingEnabled: false
// is NOT sufficient — only sync_service.go:281 honours it, and
// daily_catchup_scheduler.go:130-144 enumerates every app with no such check, so a
// demo app is picked up nightly, re-aged against a stale seededAt and re-risked.
// The old test asserting TrackingEnabled == false proved nothing about schedulers.
```

- [ ] **Step 2: Run and watch them fail.**
- [ ] **Step 3: Implement `DemoService`.** `Enable` = delete any existing demo app (cascade removes its children, and migration 000050's new FK now covers the read model), insert the app with `IsDemo: true`, `TrackingEnabled: false`, `Name: "[DEMO] …"`, and `[I4]` a **per-account** `PartnerAppID: "gid://partners/App/lg-demo-" + partnerAccountID.String()` — a fixed GID is unique per account so it does not collide, but `FindAllByPartnerAppID` searches *across* accounts (`app_repository.go:220-222`) and is called by both webhook handlers, so a shared literal reintroduces the cross-account reachability shape the design explicitly rejects. Then write the fixture's transactions, then **both** snapshot paths per `[C1]`, with the `LedgerService` built `.WithSnapshotRepository(...)` (`ledger_service.go:69`) or both silently no-op.
- [ ] **Step 4: Add the `IsDemo` guard to `daily_catchup_scheduler.go:135`.**
- [ ] **Step 5: Implement the handler and wire the routes** under the authenticated group, resolving the partner account via `resolvePartnerAccount`.
- [ ] **Step 6: Run the tests and the full suite. Commit.**

### Task 5: Exclusions — eleven sites, each decided

**Files:** the sites below. **Test:** alongside each modified caller.

`[C4]` The enumeration is **11 non-test call sites**, re-verified by the controller. Re-run `grep -rn "FindByPartnerAccountID" backend/internal --include="*.go" | grep -v _test` and reconcile against this table; if the grep disagrees, the grep wins and the difference goes in the commit message.

| # | Site | Decision |
|---|---|---|
| 1 | `handler/metrics.go:390` `GetAggregateMetrics` | **Exclude** — and `AppCount: len(apps)` at `:479` must drop it too, or the count disagrees with the list |
| 2 | `handler/app.go:164` app limit | **Exclude** — a FREE developer must still be able to connect their first real app |
| 3 | `handler/app.go:242` `ListApps` | **INCLUDE** — this is the app switcher; the demo app must appear, and this is where `is_demo` is emitted (Task 1) |
| 4 | `handler/onboarding_handler.go:72` `HasApps`/`NextStep` | **Exclude** — otherwise a developer who has connected nothing is told onboarding is complete |
| 5 | `handler/onboarding_handler.go:129` `Complete` precondition | **Exclude** — a demo app would satisfy "select at least one app" |
| 6 | `chat/graphql/schema.resolvers.go:356` `apps` | **Include** — mirrors `ListApps`; decide explicitly rather than by omission |
| 7 | `revenue_api/.../usage_status_service.go:173` | **Exclude** — public API |
| 8 | `revenue_api/.../subscription_status_service.go:134` | **Exclude** — public API |
| 9 | `scheduler/daily_catchup_scheduler.go:130` | **Exclude** — done in Task 4 |
| 10 | `scheduler/notification_scheduler.go:130` | **Exclude** — it emails `SendDailySummary` per app (`:139-149`); unfixed, the developer gets a **real email about fake stores** |
| 11 | `application/service/sync_service.go:273` | **Exclude on `IsDemo` as well** — already safe via `TrackingEnabled` (`:281`), but do not leave the only guard on a flag the user can flip |

- [ ] **Step 1: Write the failing tests** for the four that are outright bugs if missed:

```go
func TestGetAggregateMetrics_ExcludesDemoApps(t *testing.T)
// One real app (MRR 1000) + one demo app (MRR 99999) → aggregate reports 1000, and
// AppCount is 1.

func TestCreateApp_DemoAppDoesNotConsumeTheLimit(t *testing.T)
// A FREE org (MaxApps 1) with a demo app present can still create its first real app.

func TestOnboarding_DemoAppDoesNotCountAsHavingApps(t *testing.T)
// HasApps false and NextStep not "complete" when the only app is a demo app.

func TestNotificationScheduler_SkipsDemoApps(t *testing.T)
// No daily summary is sent for a demo app.
```

- [ ] **Step 2: Run and watch them fail.**
- [ ] **Step 3: Apply all eleven decisions**, including the two includes.
- [ ] **Step 4: Run the tests and the full suite. Commit**, with the full enumeration and each decision in the message.

### Task 6: Documentation

- [ ] **ADR:** demo mode is a seeded app. Record the rejected alternatives and *why*: a shared demo row (tenancy — three defects fixed this week were rows reachable from the wrong account), seed-once (relative dates go stale), and hand-written snapshots (a fixture can contradict its own transactions). Record the accepted costs: the demo app inherits every rebuild quirk, has no `shops` row so no logo/country/currency, and has no `subscription_events` so its detail timeline is empty. Record plainly that **Stage A must not be released without Stage B**.
- [ ] `DATABASE_SCHEMA.md`: the column, migration 000050, and the new `api_subscription_status` FK.
- [ ] `docs/derivations/demo-mode.md`: a dated head note naming which steps Stage A changed. **Do not rewrite it** — Stage B deletes the mock/live boundary its centrepiece is about, so the rewrite belongs at the end of Stage B.
- [ ] `docs/DERIVATION_FINDINGS.md`: F14 and F15 closed with commits; F17 and F18 annotated as Stage B and still live. **New finding** for the two divergent `ClassifyRisk` implementations (`risk_engine.go:24` vs `entity/subscription.go:87`), where CLAUDE.md §13 documents the one the rebuild does not call — found by this review, deliberately **not** fixed in Stage A.
- [ ] `TEST_PLAN.md` (new section), `IMPLEMENTATION_LOG.md`, `verification.md`, `prompts.md`.
- [ ] State in `verification.md` that **nothing ran against a database** — migration 000050 and the seeder's writes are unexecuted, as with every migration since 000045.
