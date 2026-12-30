# LedgerGuard – Development Directive

You are building **LedgerGuard**, a Revenue Intelligence Platform for Shopify App Developers.

---

## MANDATORY RULES

### 1. Documentation First
Update these files when relevant changes occur:

| File | Update When |
|------|-------------|
| `PRD.md` | Requirements change |
| `TAD.md` | Architecture decisions |
| `DATABASE_SCHEMA.md` | Schema changes |
| `DECISIONS.md` | Any non-trivial technical choice |
| `TEST_PLAN.md` | New test scenarios |
| `prompts.md` | Log every prompt executed |
| `future.md` | Postponed features/ideas |
| `docs/OPEN_WORK.md` | **Read this first when picking up unfinished work.** Standing inventory of every open/partial defect (by user/operator/internal impact), built-but-not-wired or blocked items, and deliberately parked-with-a-trigger decisions. Regenerate per its own header when findings or wiring change — it's a snapshot, not a live query. |
| `verification.md` | Append verification checklist from every plan |
| `docs/superpowers/specs/` + `docs/superpowers/plans/` | Design docs and implementation plans (brainstorming → writing-plans) |
| `IMPLEMENTATION_LOG.md` | Backend feature implementations |
| `marketing/REQUIREMENTS.md` | Marketing site changes |
| `frontend/REQUIREMENTS.md` | Frontend app changes |
| `frontend/prompts.md` | Frontend-specific prompts |
| `frontend/IMPLEMENTATION_LOG.md` | Frontend feature implementations |
| `docs/GCP_SETUP_LOG.md` | GCP/infrastructure commands run (for learning) |
| `docs/FIREBASE_HOSTING_SETUP_LOG.md` | Firebase Hosting commands run (for learning) |

### 2. Architecture Diagrams
Update when architecture changes:
- `docs/C4.puml` – System context & containers
- `docs/ER.puml` – Entity relationships
- `docs/SEQUENCE.puml` – Key flows (sync, auth, etc.)

**Diagram Audit:** When the user says **"run diagram audit"**, execute the full prompt at `docs/prompts/diagram-audit-prompt.md` — audit all diagrams (PlantUML, Excalidraw, sequence), update outdated ones, create missing ones (backend + frontend-flutter), and log to `prompts.md`.

### 3. Domain-Driven Design (Go)
```
cmd/server/main.go                    → Entry point only
internal/domain/entity/               → Domain entities (User, Subscription, Transaction)
internal/domain/valueobject/          → Value objects (Money, RiskState, ChargeType)
internal/domain/service/              → Domain services (RiskEngine, MetricsEngine)
internal/domain/repository/           → Repository interfaces (ports)
internal/application/service/         → Application services (use cases)
internal/application/dto/             → Data transfer objects
internal/infrastructure/config/       → Configuration
internal/infrastructure/persistence/  → Database implementations (adapters)
internal/infrastructure/external/     → External service clients (Firebase, Shopify)
internal/interfaces/http/handler/     → HTTP handlers
internal/interfaces/http/middleware/  → HTTP middleware
internal/interfaces/http/router/      → Route definitions
pkg/                                  → Shared utilities
```

**Dependency Rule:** Outer layers depend on inner. Domain has ZERO external dependencies.

### 4. TDD – Test-Driven Development
```
1. Write failing test
2. Write minimal code to pass
3. Refactor
4. Commit
```
Never skip tests. Run `go test ./...` before every commit.

### 5. Incremental Development
- **One feature per commit**
- Commit messages: `feat:`, `fix:`, `refactor:`, `test:`, `docs:`
- Do NOT implement multiple major modules in one step
- If scope creeps, log to `future.md` and continue

### 6. Architecture Changes
**Always confirm before:**
- Adding new external dependencies
- Changing database schema
- Modifying core domain entities
- Altering sync/rebuild logic

### 7. Revenue Classification (Strict Separation)
```go
type ChargeType string
const (
    ChargeTypeRecurring ChargeType = "RECURRING"  // Monthly/annual subscriptions
    ChargeTypeUsage     ChargeType = "USAGE"      // Usage-based billing
    ChargeTypeOneTime   ChargeType = "ONE_TIME"   // Setup fees, add-ons
    ChargeTypeRefund    ChargeType = "REFUND"     // Negative adjustments
)
```
- Never mix RECURRING and USAGE calculations
- MRR = RECURRING only
- Usage Revenue = USAGE only

### 8. Ledger Rebuild Strategy
```
Every sync:
1. Fetch transactions from Partner API (full history from `SyncHistoryStart`; catch-up syncs fetch a small `LookbackDays` delta)
2. Store raw transactions (immutable)
3. Rebuild entire ledger from scratch
4. Recalculate all risk states
5. Compute KPIs
6. Store daily snapshot
```
- **Deterministic:** Same input → Same output
- **Idempotent:** Safe to re-run
- No incremental updates in MVP
- **Rebuild step 3 is one DB transaction, not delete-then-replay.** `ReplaceForApp`
  (`subscription_repository.go:114-140`) upserts each subscription by
  `(app_id, myshopify_domain)`, then deletes the rows no longer present — all inside one
  `tx`, so a partial failure leaves the previous set intact instead of a half-rebuilt one.

> **Corrected 2026-12-25.** This section previously described the rebuild as
> `DeleteByAppID` followed by a per-subscription upsert loop with no transaction around
> either step (the shape `docs/MUST_FIX_FINDINGS.md` and `docs/designs/06-sync-pipeline.md`
> D3 also used to call out as an open finding). That was fixed 2026-12-17 (`a9ad62a`,
> F10) by `ReplaceForApp`; this doc had not caught up.

### 9. Daily Snapshots
```sql
INSERT INTO daily_metrics_snapshot (app_id, date, ...)
ON CONFLICT (app_id, date) DO UPDATE SET ...
```
- One snapshot per app per day
- **Derived, not an audit trail.** Every sync replays the ENTIRE series from
  `transactions` and overwrites it (`BackfillHistoricalSnapshots`). Losing the table
  costs a re-sync and nothing else, and `ResetAppData` + `ON DELETE CASCADE` both
  delete it on purpose.
- Used for trends, forecasting, AI insights, reconciliation

> **Corrected 2026-12-24 (ADR-062, F92).** This section used to read "**Never delete** –
> permanent audit trail". That was never true of the code: four paths delete or
> overwrite the table, and the replay is what makes the Reports layer work at all. The
> claim had spread to `migrations/000006`, the entity doc comment, and
> `docs/DISASTER_RECOVERY.md` §0, which listed the history as an **accepted permanent
> loss** — so the recovery plan was mourning a table a re-sync rebuilds.
>
> **Re-derivability is the load-bearing property**, not an incidental one: it is the
> reason the DR plan may say "re-sync it" and the reason the nightly overwrite is safe.
> `TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays` pins it — a later
> replay carrying more transactions must reproduce every earlier day exactly.
> `payload.LookbackDays` must therefore stay ignored in `SnapshotProcessor`: a narrow
> window makes the cumulative replay wrong for every historical day, which is a real
> corruption even though a plain overwrite is not.
>
> **One value is genuinely not re-derived: the status correction.**
> `RefreshTodaySnapshot` rewrites TODAY's row from the status-reconciled subscriptions
> (Wave 3, after `status_sync`), because the replay knows only charge recency. The next
> sync's backfill overwrites that row with the timing-only derivation. So a day's
> reconciled risk survives until a sync whose transaction history **reaches** that day. The
> backfill loops to the latest transaction date, not to today
> (`ledger_service.go:394`, `:403`), so with monthly charges the most recent days keep their
> corrected values until the next charge lands and then revert in a block. **The series is a
> mix of the two derivations and a row does not record which rule produced it** — corrected
> 2026-12-24; an earlier wording said "about a day", which was both too absolute and a
> friendlier story than the truth. See `docs/designs/05-risk-and-churn.md`.

### 10. Marketing Site (Next.js)
```
marketing/
├── REQUIREMENTS.md           → Site requirements and copy
└── site/                     → Next.js 14+ App Router
    ├── app/                  → Pages and layouts
    ├── components/           → Reusable UI components
    └── public/               → Static assets
```
- **TailwindCSS** for styling
- **Minimal professional design** – clean, focused
- **No authentication** – public landing page only
- **Responsive** – mobile-first approach

**Visualization Pages:**
- Use `docs/prompts/PROMPT-interactive-visualization-chat.md` as template for new visualizations
- Available pages: `/kpi-guide`, `/money-flow`, `/architecture`, `/api-guide`, `/affiliate-program`, `/notifications`, `/pitch`, `/voice-assistant`, `/hetzner-infrastructure`, `/gcp-staging`, `/billing-flow`
- Each visualization has: animated flow diagrams, step-by-step progression, reference cards

**Visualization Prompt Requirements:**
- **Always create a separate prompt file** in `docs/prompts/` for each visualization page
- Prompt file naming: `<page-name>-flow.md` or `<page-name>-visualization.md`
- Include: context, audience, flow diagrams (ASCII), data definitions, technical requirements
- **Log to `prompts.md`** with reference to the prompt file

| Page | Prompt File |
|------|-------------|
| `/kpi-guide` | `docs/prompts/kpi-metrics-visualization.md` |
| `/money-flow` | `docs/prompts/shopify-money-flow-diagram.md` |
| `/architecture` | `docs/prompts/internal-architecture-flow.md` |
| `/api-guide` | `docs/prompts/ledgerguard-api-integration.md` |
| `/affiliate-program` | `docs/prompts/affiliate-program-flow.md` |
| `/notifications` | `docs/prompts/notification-engine-flow.md` |
| `/pitch` | `docs/prompts/customer-pitch-ui.md` |
| `/voice-assistant` | `docs/prompts/voice-assistant-flow.md` |
| `/hetzner-infrastructure` | `docs/prompts/hetzner-infrastructure-visualization.md` |
| `/gcp-staging` | `docs/prompts/gcp-staging-visualization.md` |
| `/billing-flow` | `docs/prompts/billing-system-flow.md` |

### 11. Frontend App

> **⚠️ LIVE FRONTEND = `frontend-flutter/` (Provider), NOT `frontend/app/` (Bloc).**
> As of 2026-07-26, the actively-developed **`frontend-flutter/` (Provider, ChangeNotifier)** app is the one deployed to Firebase Hosting (`ledgerguard-c7557`) at **app.ledgerspear.com** / ledgerguard-c7557.web.app, pointed at the Hetzner backend (`api.ledgerspear.com`).
> - **Do all Flutter UI work in `frontend-flutter/`.**
> - Config: API URL via `--dart-define=API_BASE_URL=...` (see `frontend-flutter/lib/core/config/app_config.dart`); Firebase via `lib/firebase_options.dart`.
> - Deploy: `cd frontend-flutter && flutter build web --release --dart-define=API_BASE_URL=https://api.ledgerspear.com && firebase deploy --only hosting`.
> - `frontend/app/` (Bloc) below is **stale/not deployed** — a possible future migration target, don't touch unless asked.

#### 11a. `frontend/app/` — Bloc version (stale, migration target — reference only)
```
frontend/
├── REQUIREMENTS.md           → App requirements, screens, flows
├── prompts.md                → Frontend-specific prompts log
├── docs/
│   └── SCREENS.puml          → Screen flow diagram
└── app/                      → Flutter application
    └── lib/
        ├── core/
        │   ├── config/       → Environment configs (dev/prod)
        │   ├── constants/    → App constants
        │   ├── theme/        → App theme
        │   └── utils/        → Utilities
        ├── data/
        │   ├── datasources/  → API clients, local storage
        │   ├── models/       → JSON serializable models
        │   └── repositories/ → Repository implementations
        ├── domain/
        │   ├── entities/     → Business entities
        │   ├── repositories/ → Repository interfaces
        │   └── usecases/     → Business logic
        └── presentation/
            ├── blocs/        → Bloc state management
            ├── pages/        → Screen widgets
            ├── widgets/      → Reusable components
            └── router/       → GoRouter configuration
```

**Architecture:**
- **Clean Architecture** with domain, data, presentation layers
- **Bloc** for state management (events → states)
- **GoRouter** for navigation
- **get_it** for dependency injection
- **Firebase Auth** for authentication

**Bloc Pattern:**
```dart
// Events
abstract class AppsEvent {}
class LoadApps extends AppsEvent {}
class RefreshApps extends AppsEvent {}

// States
abstract class AppsState {}
class AppsInitial extends AppsState {}
class AppsLoading extends AppsState {}
class AppsLoaded extends AppsState {
  final List<App> apps;
  AppsLoaded(this.apps);
}
class AppsError extends AppsState {
  final String message;
  AppsError(this.message);
}

// Bloc
class AppsBloc extends Bloc<AppsEvent, AppsState> {
  final GetAppsUseCase getAppsUseCase;

  AppsBloc(this.getAppsUseCase) : super(AppsInitial()) {
    on<LoadApps>(_onLoadApps);
  }

  Future<void> _onLoadApps(LoadApps event, Emitter<AppsState> emit) async {
    emit(AppsLoading());
    try {
      final apps = await getAppsUseCase.execute();
      emit(AppsLoaded(apps));
    } catch (e) {
      emit(AppsError(e.toString()));
    }
  }
}
```

**Testing:**
- Unit tests for Blocs, UseCases, Repositories
- Widget tests for UI components
- Run: `flutter test`

### 12. AI Chat + Internal GraphQL
```
backend/internal/chat/
├── module.go                         → Module interface
├── registry.go                       → Module registry (register, route, build prompt)
├── types.go                          → ToolDefinition, ToolCall, ToolResult, ChatMessage
├── handler.go                        → Chat SSE handler (POST, text/event-stream) + /chat/modules endpoint
├── ai_client.go                      → AIClient interface (provider-agnostic)
├── ai_provider_registry.go           → AIProviderRegistry (OpenAI, Claude, etc.)
├── graphql_executor.go               → Thread-safe gqlgen executor wrapper
├── graphql/
│   ├── schema.graphql                → Internal GraphQL schema
│   ├── gqlgen.yml                    → gqlgen config
│   ├── generated.go                  → Generated runtime (gqlgen)
│   ├── models_gen.go                 → Generated models (gqlgen)
│   ├── resolver.go                   → Root resolver with injected repos/services
│   ├── schema.resolvers.go           → Resolver implementations
│   └── handler.go                    → HTTP handler (GET=playground, POST=execute)
└── modules/
    ├── risk/                         → Risk module (3 tools)
    ├── subscriptions/                → Subscriptions module (4 tools)
    ├── metrics/                      → Metrics module (3 tools)
    ├── store_health/                 → Store health module (2 tools)
    ├── earnings/                     → Earnings module (2 tools)
    └── sync/                         → Sync module (2 tools) — NOT registered in main.go; see below
```

**Commands:**
| Action | Command |
|--------|---------|
| Generate GraphQL | `cd backend && go generate ./internal/chat/graphql/` |
| Run chat tests | `cd backend && go test ./internal/chat/... -v` |

**Endpoints:**
| Endpoint | Auth | Description |
|----------|------|-------------|
| `/graphql` (GET) | Firebase | GraphQL Playground |
| `/graphql` (POST) | Firebase | Execute GraphQL query |
| `/api/v1/chat` (POST) | Firebase | AI chat via **SSE** (`text/event-stream`); streams `tool_call`/`tool_result`/`response`/`error` events; tool-call loop max 5 iterations |
| `/api/v1/chat/modules` | Firebase | List available modules + tools |

**Module Tool Naming:** `module__tool_name` (double underscore, OpenAI-compliant)

**Registered modules are apps, risk, subscriptions, metrics, store_health and earnings.**
`sync/` exists in the tree and is **not** registered — treat the listing above as the design,
not the running system. Whoever wires it must re-read `modules/sync/executor.go`: every other
module reaches data through the internal GraphQL and so inherits `authorizeApp`, while
`trigger_sync` calls the sync service directly. That made it the one tool on the chat surface
with no ownership check, and a sync is a write (F72). It now runs an `app(id:)` probe for
exactly that gate before firing. `TriggerSyncAll` was removed — it synced every app in the
database from one tenant's message and nothing ever implemented it.

### 13. Risk Engine (Authoritative)
**One implementation:** `entity.Subscription.RiskFromStatusAndTiming`.
`service.RiskEngine.ClassifyRisk` delegates to it, and so do **both** webhook handlers that
decide a risk state:
- the **subscription-update** handler, as of 2026-12-23 — it previously mapped FROZEN to
  TWO_CYCLES_MISSED and had no default, so an unhandled status changed `Status` while
  leaving `RiskState` on its old value (F135);
- the **billing-failure** handler, as of 2026-12-24 — it previously escalated one rung per
  delivery from the current state, so a single declined card's dunning sequence churned a
  paying store in three deliveries (F146). It now records the failure as `FROZEN` and lets
  the classifier decide, which is also what makes it idempotent on an at-least-once channel.

> **This enumeration was wrong until 2026-12-24.** It said "the other two webhook writes" and
> accounted for three in total. There were **four** — `ProcessBillingFailure` was never
> listed, and it was the one that contradicted this section. Found by re-running the
> enumeration in `docs/derivations/risk-and-cancel-trap.md` rather than editing its
> conclusion. The remaining two (reinstall → PENDING/SAFE, uninstall → UNINSTALLED/CHURNED)
> assign fixed terminal values that agree with the classifier by construction. Status resolves **before** the days-past-due math, except that FROZEN
takes whichever of the two is worse.
```go
func (s *Subscription) RiskFromStatusAndTiming(now time.Time) RiskState {
    timing := s.riskFromTiming(now)                  // days-past-due only
    status := ParseSubscriptionStatus(s.Status)

    switch {
    case status.IsTerminal():   // CANCELLED, EXPIRED, UNINSTALLED
        return RiskChurned
    case status.IsFrozen():     // payment failure — AT LEAST one cycle missed
        return RiskOneCycleMissed.AtLeast(timing)
    case status.IsPending():    // installed, no charge yet — a trial
        return RiskSafe
    default:
        return timing
    }
}

func (s *Subscription) riskFromTiming(now time.Time) RiskState {
    if s.ExpectedNextChargeDate == nil {
        return RiskSafe                              // nothing to be late against
    }
    daysPastDue := int(now.Sub(*s.ExpectedNextChargeDate).Hours() / 24)
    switch {
    case daysPastDue <= 30: return RiskSafe          // includes "not yet due"
    case daysPastDue <= 60: return RiskOneCycleMissed
    case daysPastDue <= 90: return RiskTwoCyclesMissed
    default:                return RiskChurned
    }
}
```
> **Reachable statuses are exactly five** — `ACTIVE`, `FROZEN`, `CANCELLED`,
> `UNINSTALLED`, `PENDING` — being everything `GetLatestSubscriptionStatus` emits.
> `DECLINED` is collapsed into `FROZEN` by that mapper and `PAUSED` is never produced,
> so neither has a policy here.
>
> **An unmodelled status is `UNKNOWN`, not `ACTIVE` (fixed 2026-12-23, F131).** It used
> to parse to ACTIVE, which takes the timing path and reports SAFE for anything charged
> in the last 30 days — the healthiest verdict for the case with the least evidence.
> `UNKNOWN` answers no to every predicate. The live entry point was the **webhook**, not
> the event mapper: `handleSubscriptionUpdate` assigned `payload.Status` verbatim, and
> Shopify's enum is wider than ours, so a `DECLINED` webhook — a payment failure — wrote
> an unmodelled status that read as SAFE. Incoming statuses now go through
> `valueobject.NormalizeShopifyStatus` (`DECLINED`→FROZEN, `ACCEPTED`→ACTIVE) and an
> unrecognised one is logged at Error and **refused**, leaving the last status we
> understood in place for the next sync to reconcile.
>
> **Two writers, and the status one does not always run.** The ledger rebuild calls `ClassifyRiskFromTiming` —
> timing only, correctly, because `AppSubscriptionSale` carries no status field and the
> rebuild therefore cannot know one (F133). `ApplyEventStatus` then runs **after** the
> rebuild in both pipelines and writes the full classification; it is the last writer and
> the value every surface reads **where it runs at all**: it is skipped for a shop with
> no `ShopifyShopGID`, when the event fetch fails, and when the events carry no
> status-relevant type (the mapper returns `""` — a sixth outcome, not one of the five
> above). In each of those cases the rebuild's timing-only verdict is what persists. The
> public Revenue API read model is republished by `status_sync` whenever that wave
> corrects a status (fixed 2026-12-23, F136 — it was built in Wave 1 and never rebuilt,
> so a store corrected to FROZEN was served to API consumers as
> `is_paid_current_cycle: true` until the next night). Read handlers use
> the persisted value and never re-run the engine (RISK-1b). Time math is UTC (no DST).
>
> **Corrected 2026-12-21 (ADR-058).** This section previously described FROZEN as a plain
> short-circuit returning `RiskOneCycleMissed`, which masked a worse timing verdict — a
> store frozen 200 days was reported merely at risk. It also omitted `UNINSTALLED` from
> the terminal set and claimed `PAUSED` falls through to days-past-due, which it does not:
> unknown statuses parse to ACTIVE. And it described the classification as computed "once
> per sync (ledger rebuild)", which was never true — see Two writers above. See
> `docs/designs/05-risk-and-churn.md`.

---

## WORKFLOW

```
User Prompt
    ↓
1. IMPROVE PROMPT – Correct/enhance the prompt for clarity and completeness
    ↓
2. COMMIT & PUSH FIRST – Commit and push any pending changes before starting new work
    ↓
3. Clarify scope (if still ambiguous)
    ↓
4. Update relevant docs
    ↓
5. Write tests (TDD)
    ↓
6. Implement minimal code
    ↓
7. Run tests
    ↓
8. PRE-COMMIT CHECKLIST (see below)
    ↓
9. Commit with message & push
    ↓
10. Log prompt to prompts.md (original + improved)
```

### Pre-Commit Checklist
**Before every commit, verify these are updated if relevant:**

- [ ] `TEST_PLAN.md` – New test scenarios added?
- [ ] `DATABASE_SCHEMA.md` – New migrations documented?
- [ ] `IMPLEMENTATION_LOG.md` – Feature summary added?
- [ ] `docs/ER_current.puml` – New entities/relationships?
- [ ] `docs/SEQUENCE_current.puml` – New flows?
- [ ] `docs/C4_current.puml` – New containers/components?
- [ ] `prompts.md` – Prompt logged?
- [ ] `frontend/REQUIREMENTS.md` – Frontend changes documented?
- [ ] `frontend/prompts.md` – Frontend prompt logged?
- [ ] `frontend/docs/SCREENS.puml` – Screen flow updated?
- [ ] `verification.md` – Plan verification checklist appended?

### Prompt Improvement Rule
Before executing any user prompt:
1. Show the **original prompt**
2. Show the **improved prompt** (clearer, more specific, fills in obvious gaps)
3. Execute the improved version

### Commit Before New Work Rule
- Always commit and push pending changes BEFORE starting a new prompt implementation
- This ensures clean git history with one feature per commit
- Never mix work from different prompts in the same commit

---

## FILE STRUCTURE

```
ledgerguard/
├── PRD.md
├── TAD.md
├── DATABASE_SCHEMA.md
├── DECISIONS.md
├── TEST_PLAN.md
├── prompts.md
├── future.md
├── docs/
│   ├── C4.puml
│   ├── ER.puml
│   └── SEQUENCE.puml
├── backend/
│   ├── cmd/server/main.go
│   ├── internal/
│   │   ├── domain/
│   │   │   ├── entity/
│   │   │   ├── valueobject/
│   │   │   ├── service/
│   │   │   └── repository/
│   │   ├── application/
│   │   │   ├── service/
│   │   │   └── dto/
│   │   ├── infrastructure/
│   │   │   ├── config/
│   │   │   ├── persistence/
│   │   │   └── external/
│   │   └── interfaces/
│   │       └── http/
│   │           ├── handler/
│   │           ├── middleware/
│   │           └── router/
│   ├── pkg/
│   └── migrations/
├── marketing/
│   ├── REQUIREMENTS.md
│   └── site/                 → Next.js marketing site
│       ├── app/
│       ├── components/
│       └── public/
└── frontend/
    ├── REQUIREMENTS.md       → App requirements, screens, flows
    ├── prompts.md            → Frontend-specific prompts
    ├── docs/
    │   └── SCREENS.puml      → Screen flow diagram
    └── app/                  → Flutter application
        └── lib/
            ├── core/         → Constants, themes, utils
            ├── data/
            │   ├── datasources/
            │   ├── models/
            │   └── repositories/
            ├── domain/
            │   ├── entities/
            │   ├── repositories/
            │   └── usecases/
            └── presentation/
                ├── blocs/
                ├── pages/
                └── widgets/
```

---

## QUICK REFERENCE

### Backend (Go)
| Action | Command |
|--------|---------|
| Run tests | `go test ./... -v` |
| Run server | `go run ./cmd/server -config config.local.yaml` |
| Format code | `go fmt ./...` |
| Lint | `golangci-lint run` |

### Local Multi-Instance Rehearsal (root `docker-compose.yml`)
The root `docker-compose.yml` is a laptop rehearsal of
`deploy/cohost/docker-compose.cohost.yml` — the same one-shot `migrate` job and
`api`/`worker`/`scheduler` role split, scaled down for local connection limits. Plain
`docker compose up` (no profile) starts only `postgres`/`redis`, for the
`go run ./cmd/server` workflow above. The role split is opt-in via `--profile full`.

| Action | Command |
|--------|---------|
| Infra only (for `go run`) | `docker compose up` |
| Full role split (api+worker+scheduler+migrate) | `docker compose --profile full up -d` |
| Rehearse multiple workers | `docker compose --profile full up -d --scale worker=2` |
| Validate the file parses (no containers started) | `docker compose -f docker-compose.yml config` |
| Tail one role's logs | `docker compose logs -f worker` (no fixed `container_name` — `docker logs ledgerguard-api`-style lookups by a guessed name do not resolve; use `docker compose logs <service>` or `docker compose ps` to see the per-replica names Compose generates) |
| Stop everything | `docker compose --profile full down` |

Connection-budget and `profiles` reasoning for this file lives in its own header comment;
read that before changing `DB_MAX_CONNS`/`DB_MIN_CONNS` or adding a replica.

### Marketing Site (Next.js)
| Action | Command |
|--------|---------|
| Dev server | `cd marketing/site && npm run dev` |
| Build | `cd marketing/site && npm run build` |
| Lint | `cd marketing/site && npm run lint` |

### Frontend App (Flutter) — LIVE app is `frontend-flutter/` (Provider)
| Action | Command |
|--------|---------|
| Run tests | `cd frontend-flutter && flutter test` |
| Run app | `cd frontend-flutter && flutter run --dart-define=API_BASE_URL=http://localhost:8080` |
| Build web (live → Hetzner) | `cd frontend-flutter && flutter build web --release --dart-define=API_BASE_URL=https://api.ledgerspear.com` |
| Deploy Firebase | `cd frontend-flutter && firebase deploy --only hosting` |
| Build APK | `cd frontend-flutter && flutter build apk --dart-define=API_BASE_URL=https://api.ledgerspear.com` |
| Analyze | `cd frontend-flutter && flutter analyze` |

_(Legacy Bloc app `frontend/app/` — not deployed; use only if explicitly asked.)_

### Local Logs-over-MCP (laptop rehearsal)
| Action | Command |
|--------|---------|
| Bring up the logs stack alongside the app | `ES_WRITER_PASS=<pw> docker compose -f docker-compose.yml -f docker-compose.logs.yml --profile full --profile logs up -d` |
| Apply retention + schema (run once, before any traffic) | `ES_PASS=<elastic bootstrap pw> ./scripts/logs-setup-local.sh` |
| Register the MCP server (operator's own action) | `claude mcp add ledgerguard-logs-local /Users/sachins/development/ai_projects/ledgerguard/scripts/logs-mcp-local` |

See `docs/LOGS_MCP_SETUP.md` → "Local rehearsal" section for the full setup (ES
8.15.3 + Vector, loopback-only port, `com.docker.compose.service` label-based
shipping across api/worker/scheduler/migrate, 7-day retention, read-only MCP key).
This is the laptop analogue of the still-pending Hetzner build in the same doc's
earlier phases — same reasoning, scaled down, the way `docker-compose.yml` already
rehearses `deploy/cohost/docker-compose.cohost.yml`.

### GCP Staging Deployment
| Action | Command |
|--------|---------|
| Deploy backend | `./scripts/gcp-deploy.sh ledgerspear` |
| Check logs | `gcloud logging read "resource.type=cloud_run_revision AND resource.labels.service_name=ledgerspear-api AND textPayload:*" --project=ledgerspear --limit=30 --format="table(timestamp,textPayload)"` |
| Health check | `curl -sf https://ledgerspear-api-ineifpjrdq-uc.a.run.app/health` |

**IMPORTANT: Docker builds for Cloud Run MUST use `--platform linux/amd64`** (dev machine is Apple Silicon ARM). Without this flag, the binary gets `exec format error` at runtime. The `gcp-deploy.sh` script handles this automatically.

### Environment URLs
| Environment | Frontend | Backend API |
|-------------|----------|-------------|
| Dev | `localhost` | `http://localhost:8080` |
| Staging | `https://app.ledgerspear.com` (custom domain) / `ledgerguard-c7557.web.app` | `https://api.ledgerspear.com` (Hetzner, co-hosted) |
| Production | TBD | `https://api.ledgerspear.com` (Hetzner) |

> **Backend moved off GCP → Hetzner (2026-07-26).** GCP (`ledgerspear`: Cloud Run + Cloud SQL + VPC connector, ~₹2000/mo) was decommissioned. Backend now runs in Docker Compose on the shared Hetzner VPS via `deploy/cohost/` (see ADR-043 / `docs/HETZNER_MIGRATION_PLAN.md`). Deploy = SSH to box, `git pull`, `docker compose --env-file .env -f deploy/cohost/docker-compose.cohost.yml up -d --build`, then `docker builder prune -f && docker image prune -f` (disk hygiene — the shared box otherwise fills with orphaned build cache + dangling images; see `deploy/cohost/README.md` "Redeploy" and DECISIONS ADR-049). Never `docker system prune -af` on the shared box. `scripts/gcp-deploy.sh` is retired. **Rebuilding the host from scratch** (new box, no running stack): start at `docs/runbooks/hetzner-host-setup.md`, not the README directly — it covers both the co-hosted path (chosen, ADR-082) and why the dedicated-box path (`docker-compose.prod.yml`) is not ready, plus what data a re-sync rebuilds vs. what needs a backup.

---

## Reusable Blueprints

| Blueprint | File | Description |
|-----------|------|-------------|
| Sync Pipeline | `docs/blueprints/SYNC_PIPELINE_BLUEPRINT.md` | Language-agnostic async job pipeline with distributed locking, wave orchestration, crash recovery, and 14 production pitfalls. Drop into any project's CLAUDE.md. |

---

## REMEMBER

- **Ask before assuming** – Clarify ambiguous requirements
- **Small commits** – Easier to review and revert
- **Docs are code** – Keep them in sync
- **Future.md is your friend** – Don't scope creep
- **Log all infra commands** – Every GCP/Firebase/deployment command goes in `docs/GCP_SETUP_LOG.md` or `docs/FIREBASE_HOSTING_SETUP_LOG.md`
- **Check dirty migrations after deploy** – If Cloud Run logs show `Dirty database version N`, follow §12 in `docs/GCP_SETUP_LOG.md` to fix
- **Always disable Cloud SQL public IP** after direct DB access — it's private-only by default
