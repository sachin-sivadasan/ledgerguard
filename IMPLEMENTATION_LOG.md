# Implementation Log â LedgerGuard

A chronological record of all features implemented with detailed summaries.

---

## [2027-01-01] feat: Webhooks page list endpoint, Razorpay + body-read-failure delivery recording (webhook-deliveries part 2/3)

**Summary:**
Part 1 (`63d791b`, `ae4c71a`) built `webhook_deliveries` storage and recorded every
Shopify `webhook.go` delivery, but flagged two gaps and left the list endpoint for
part 2. This closes all three:

1. **List endpoint.** `GET /api/v1/apps/{appID}/webhook-deliveries`
   (`WebhookDeliveryListHandler`), mounted beside the other app-scoped report routes
   in `router.go`, auth + ownership-checked via the same `resolveAppFromRequest` every
   sibling handler uses. `?from&to&status&source` filter the set; `?limit&offset` page
   it. Headline `totalInRange`/`failedInRange`/`successRate` are computed over the
   FULL filtered set, before paging — same shape as `ChurnHandler`/
   `RevenueAtRiskHandler`, so the figures can never drift from whichever page is shown.
2. **Razorpay instrumentation.** `recordDelivery`'s hardcoded `"shopify"` literal was
   extracted into a provider-agnostic `recordWebhookDelivery` helper (`webhook.go`),
   now shared by `BillingHandler.HandleWebhook` (`billing.go`), which records every
   Razorpay delivery (success, invalid signature, missing delivery id, claim error,
   processing failure) with `provider = "razorpay"` and a topic parsed from the
   event body's `event` field.
3. **Body-read-failure recording.** A request whose body cannot even be read
   (`io.ReadAll` fails before any topic/event is reached) is now recorded on both
   providers, with the explicit `unknownWebhookTopic = "unknown"` marker rather than
   a handler's own topic constant or an invented event name.

**Repository change:** `WebhookDeliveryRepository.FindByAppID` signature changed from
`(ctx, appID, limit int)` to `(ctx, appID, filter WebhookDeliveryFilter)` — filtering
(From/To/Status/Provider) now happens at the SQL layer as additional `AND` predicates
on top of the existing `app_id = $1` equality, never `OR`, so a filter can never
loosen the tenancy guarantee. No DB-side limit; the handler fetches the full filtered
set and pages in Go, matching the existing report-handler convention.

**main.go:** `webhookDeliveryRepo` construction hoisted out of the Shopify-only `if`
block (keyed only on `db != nil`) so the same repository instance is shared by
`webhookHandler`, `billingHandler`, and the new `webhookDeliveryListHandler` — one
table, one retention pruner, for every provider.

**Mutations (each reverted, tree clean):**
1. Removed `resolveAppFromRequest`'s ownership comparison →
   `TestResolveAppFromRequest_CrossOrg_Returns404` and
   `TestListDeliveries_CrossOrgAppReturns404` both failed.
2. Re-hardcoded `recordWebhookDelivery`'s provider to `"shopify"` →
   `TestBillingHandler_HandleWebhook_RecordsRazorpayDelivery` failed on the Provider
   assertion, no other test affected.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green.

Files: `backend/internal/interfaces/http/handler/webhook_delivery_list_handler.go`
(+ `_test.go`), `backend/internal/interfaces/http/handler/webhook.go` (+
`webhook_delivery_recording_test.go`), `backend/internal/interfaces/http/handler/
billing.go` (+ `_test.go`), `backend/internal/domain/repository/
webhook_delivery_repository.go`, `backend/internal/infrastructure/persistence/
webhook_delivery_repository.go` (+ `_test.go`), `backend/internal/interfaces/http/
router/router.go`, `backend/cmd/server/main.go`, `DATABASE_SCHEMA.md`, `prompts.md`,
`IMPLEMENTATION_LOG.md` (this entry).

---

## [2026-12-30] Docs: bring the logging derivation, diagram, ADR and TAD up to the local-rehearsal build (`3a53721`)

**Summary:**
No application code changed, except one Vector config line. `3a53721` built the
local-laptop half of the logs-over-MCP system (ES + Vector + MCP, Phases 1-3 and 5 of
`docs/LOGS_MCP_SETUP.md`), and the documents describing it had not caught up: the
derivation still described ⑯-⑱ as entirely unbuilt, the PlantUML diagram still showed
only the Hetzner topology (and a stale single-component view of the api/worker/scheduler
role split), and there was no ADR recording why the local half got built before the
Hetzner one it rehearses.

**`docs/derivations/logging-and-log-search.md`:**
Added dated 2026-12-29 lines (not silent rewrites) to steps ⑯, ⑰ and ⑱ recording the
local ADD alongside the still-unbuilt Hetzner one, and to the "choice" table recording why
the local wrapper skips the SSH tunnel. Rewrote the `CONSUMER:` line, which previously
named one real consumer (a human reading `docker logs`) and one hypothetical one (Claude
over MCP); it now names the same two consumers with their actual, different reach — the
human applies to both deployments, Claude-over-MCP applies to local only, and only after
an operator runs the manual steps in `LOGS_MCP_SETUP.md`. Updated "What this does not
include" to stop saying ⑯-⑱ aren't working at all (they are, locally) and to flag that the
three already-logged plaintext emails become searchable the moment the local MCP path is
registered, not only in some future Hetzner store.
Ran `scripts/verify-citations.sh` on the file after editing: the only new citation
introduced by this diff is `docker-compose.logs.yml:54-79`, which resolves `ok` (lands on
the `elasticsearch:` service block). Pre-existing SUSPECT/MISSING lines (blank-line and
comment citations, and two `chi/v5` vendor paths the script can't resolve because they're
not in this repo) were already present before this change and are out of scope.

**`docs/LOGS_MCP_ACTORS.puml`:**
Replaced the single Hetzner-only topology with two labelled packages in the same
monochrome style — `LOCAL — laptop rehearsal <<built, merged to main @ 3a53721>>` (solid
border) and `HETZNER — the actual deployment <<not built; PR #108 open>>` (dashed
border, via `skinparam package<<unbuilt>> { BorderStyle dashed }`), both showing the
api/worker/scheduler/migrate role split (not a single `ledgerguard-api` box) feeding
Vector by the `com.docker.compose.service` label. Rendered with
`/opt/homebrew/bin/plantuml -tsvg docs/LOGS_MCP_ACTORS.puml` — zero errors; the rendered
SVG was a verification artifact only and was not committed (no other `.puml` in this repo
has a tracked `.svg` counterpart).

**`DECISIONS.md` — ADR-085** (next number after ADR-084, checked first): "Logs-over-MCP —
build the local rehearsal first, not the Hetzner target." Records the local-first
rationale (no Hetzner host exists to build against; a laptop is the cheaper place to find
a wrong Vector config, and this task did find one — the Hetzner draft's
`include_containers` selector would have matched nothing), what is deliberately different
locally (1g/2g heap vs. Hetzner's 512m/1200m, 7-day vs. 15-day retention, no SSH tunnel,
no `container_name`), and what has to change to port the fix to Hetzner.

**`TAD.md` §12 Observability — Logging:** rewritten to name the actual logger/encoder
(zap + ecszap, ADR-050), the correlation fields and where they stop (pointing at the
derivation's "Where request_id stops" section rather than restating it), and the
local/Hetzner split explicitly, with the diagram and ADR-085 cross-referenced.

**Code change — `deploy/logging/vector.toml`:** the one concrete mismatch forcing a
second Vector config for Hetzner was the `api` service's `com.docker.compose.service`
label value — `api` locally, `ledgerguard-api` on cohost (renamed to avoid colliding with
checkoutmate's own `api` service; `worker`/`scheduler`/`migrate` are unchanged in both
places). Checked Vector's documentation for the pinned line (0.41.1) rather than assuming
support: `vector.dev/docs/reference/environment_variables/` states interpolation "is
disabled by default since v0.57.0" (opt-in from that release on via
`--dangerously-allow-env-var-interpolation`) — read literally, every earlier release,
including 0.41.1, has it enabled by default — and confirms `${VAR:-default}` syntax works
inside quoted TOML array string values, which is exactly this shape. Changed the one
`include_labels` entry to
`"com.docker.compose.service=${LOG_SHIPPER_API_SERVICE:-api}"`; local behavior is
unchanged (the env var is unset, so it falls back to `"api"`), and porting to Hetzner now
needs only `LOG_SHIPPER_API_SERVICE=ledgerguard-api` set on that Vector service, not a
second copy of the file. Verified `docker compose -f docker-compose.logs.yml config`
still parses and `python3 -c "import tomllib; tomllib.load(...)"` still accepts the file.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green. 1750 `=== RUN` lines (unchanged from the `3a53721` baseline — no Go
code touched by this task), 0 failures. No SSH, no `docker` beyond `config`, no container
started, no live database or Redis touched.

Files: `docs/derivations/logging-and-log-search.md`, `docs/LOGS_MCP_ACTORS.puml`,
`DECISIONS.md`, `TAD.md`, `deploy/logging/vector.toml`, `IMPLEMENTATION_LOG.md`,
`verification.md`, `prompts.md`.

Full report: `.superpowers/sdd/logging-docs-refresh-report.md`.

---

## [2026-12-28] Docs: record the error-contract conformance fix (Task 3 of api-error-contract plan, final task)

**Summary:**
Closes `docs/superpowers/plans/2026-12-28-api-error-contract.md`. No code changes --
this task records Tasks 1 and 2 (route-comment conformance, then the `apierror`
consolidation and the documented-vocabulary fix) in `DECISIONS.md` and in the public
changelog, and runs the repo's pre-commit checklist.

### `DECISIONS.md` -- ADR-083

Checked the last ADR number first (`ADR-082`, 2026-12-28, Hetzner co-host) to avoid the
duplicate-number renumbering this repo has already had to do once. ADR-083 records:
one error writer (`backend/pkg/apierror`) replacing eight duplicate helpers; why
emitting the documented codes is a fix and not a breaking change -- the published
contract already promised these values, so a consumer who followed `docs/api/errors.mdx`
was broken before this change and fixed by it, not broken by it; that the first-party
Flutter apps (live `frontend-flutter/`, stale `frontend/app/`) are unaffected because
both branch on HTTP status and read `error.message` only, never `error.code`, and
neither status nor message changed; the going-forward rule that a new code is added to
`docs/api/` before it is added to `apierror.statusCodes`, which the drift guard enforces
by failing on the reverse order; and the cost of that guard -- it `t.Fatalf`s on any
call site whose status/code argument it cannot resolve via `go/ast`, turning an unusual
emission shape into a build-time conversation rather than letting it drift silently,
which is the deliberate trade, not an accident.

### `docs/api/changelog.mdx`

Added a December 2026 entry, written for an external API consumer: `error.code`
previously returned the HTTP status text (`"Not Found"`) and now returns the
documented constant (`NOT_FOUND`); `message` and the HTTP status are unchanged for
every error path; seven additional codes (`PAYMENT_REQUIRED`, `METHOD_NOT_ALLOWED`,
`CONFLICT`, `GONE`, `NOT_IMPLEMENTED`, `BAD_GATEWAY`, `SERVICE_UNAVAILABLE`) are newly
documented. Flags explicitly that anyone who built a workaround matching the old status
text needs to update it.

### Plan closed

`docs/superpowers/plans/2026-12-28-api-error-contract.md` -- all three tasks' steps
checked off (`- [x]`) and a `**Status:**` line added recording completion and the
commits for each task.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` -- green (no Go files touched by this task; this run reconfirms the baseline
Task 2 left green). stdlib assertions only; no new tests, since this task is
documentation-only.

Files: `DECISIONS.md`, `docs/api/changelog.mdx`, `IMPLEMENTATION_LOG.md` (this entry),
`TEST_PLAN.md`, `verification.md`, `prompts.md`,
`docs/superpowers/plans/2026-12-28-api-error-contract.md`.

## [2026-12-28] Fix: HTTP error responses now emit the documented error codes (Task 2 of api-error-contract plan)

**Summary:**
`docs/api/errors.mdx` publishes `{"error": {"code": "ERROR_CODE", ...}}` with a
SCREAMING_SNAKE vocabulary (`NOT_FOUND`, `UNAUTHORIZED`, `BAD_REQUEST`, `FORBIDDEN`,
`RATE_LIMITED`, `INTERNAL_ERROR`). Every HTTP error handler instead emitted
`"code": http.StatusText(status)` (`"Not Found"`, `"Unauthorized"`) - a consumer who
implemented the published docs was already broken. Fixed by consolidating onto one
shared writer and auditing every status this backend actually returns, not just the
six the docs happened to show examples for.

### Problem
Discovery turned up **eight** separate hand-rolled copies of the same broken envelope
(not three, as a first read suggested): `writeError` (middleware/auth.go),
`writeJSONErrorResponse` (handler/revenue_handler.go), `writeJSONError` (two
*different* definitions -- handler/helpers.go and revenue_api's api_key_handler.go,
plus a third copy in revenue_api's api_key_auth.go that hand-built the JSON string to
avoid an import), `writeExportError`, `writeOnboardingError`, and `writeFeeError`. Call
sites spanned ~63 files across both the main dashboard API
(`internal/interfaces/http`) and the public Revenue API
(`internal/revenue_api/interfaces/http`). The statuses actually in use went well beyond
the six documented codes: 402 (Payment Required), 405 (Method Not Allowed), 409
(Conflict), 410 (Gone), 501 (Not Implemented), 502 (Bad Gateway), 503 (Service
Unavailable) all appear on real call sites with no documented code to use.

### Solution
1. **`backend/pkg/apierror`** - one package, two entry points: `Write(w, status, code,
   message)` for an explicit code that always wins, and `WriteStatus(w, status,
   message)` deriving the code from a `statusCodes` table covering every status found
   in use (13 entries, not 6). An unmapped status falls back to `INTERNAL_ERROR` rather
   than inventing a code from `http.StatusText`.
2. Replaced all 8 old helpers and every call site (bulk `sed` rename + import fix-up,
   verified by `go build`/`go vet`) with `apierror.WriteStatus`/`apierror.Write`.
   Deleted the 8 old definitions - no second way to write an error remains.
3. **Docs updated** (`docs/api/errors.mdx`, `docs/api/openapi.yaml`) with 7 new codes
   (`PAYMENT_REQUIRED`, `METHOD_NOT_ALLOWED`, `CONFLICT`, `GONE`, `NOT_IMPLEMENTED`,
   `BAD_GATEWAY`, `SERVICE_UNAVAILABLE`) - docs-first, since a code with no doc entry
   now fails a test.
4. **GraphQL** - `internal/revenue_api/interfaces/graphql/handler.go`'s
   `writeGraphQLError` previously hardcoded `"INVALID_REQUEST"` and
   `"METHOD_NOT_ALLOWED"` (the latter undocumented); now derives via
   `apierror.CodeForStatus`, so the GraphQL and REST surfaces of the Revenue API share
   one vocabulary. The internal chat GraphQL endpoint (`internal/chat/graphql`,
   gqlgen-based, Firebase-authenticated, mounted at a *different* path) is not
   documented by `docs/api/` and was left alone - see `future.md`.
5. **Two-way drift guard** (`backend/pkg/apierror/drift_test.go`) - parses
   `docs/api/errors.mdx`/`openapi.yaml` for the documented set, and parses every
   non-test `.go` file with `go/ast` for calls into `apierror.Write`/`WriteStatus`/
   `CodeForStatus`, resolving the status argument through local variables, one level of
   function-parameter forwarding (for wrapper functions), and struct-field literals
   (for the `appLookupError{status, message}` pattern used ~70 times). Separately scans
   for any surviving `http.StatusText(` call outside `pkg/apierror` itself, since that
   substring is exactly the old broken shape. `t.Fatalf`s on an empty discovered set
   either direction, and on any call site its discovery can't resolve at all (never a
   silent skip).

### Files Changed
- **Added:** `backend/pkg/apierror/apierror.go`, `apierror_test.go`, `drift_test.go`
- **Modified:** ~65 Go files across `internal/interfaces/http/{handler,middleware}` and
  `internal/revenue_api/interfaces/http/{handler,middleware}` and
  `internal/revenue_api/interfaces/graphql/handler.go` (call sites + 8 deleted helper
  definitions)
- **Docs:** `docs/api/errors.mdx`, `docs/api/openapi.yaml`

### Verification
`go build ./... && go vet ./... && go test ./... -count=1` green, 1728 `--- PASS`
lines (verbose), 0 failures - up from 1708 at BASE, the 20 new subtests in
`pkg/apierror`. Four required mutations run and reverted (see `verification.md`).

---

## [2026-07-26] Infra: Migrate Backend to Hetzner (co-host on checkoutmate VPS)

**Summary:**
Moved the Go backend off GCP (Cloud Run + Cloud SQL + VPC connector, ~₹2000/mo) onto Docker Compose on the shared Hetzner VPS, served at https://api.ledgerspear.com. Frontend (Firebase) repointed to it. GCP decommissioned. See ADR-043 and docs/HETZNER_MIGRATION_PLAN.md.

### Notable
- Backend needs no code changes (all config already env-var driven).
- Fixed a shared-network service-name collision (api was resolving `postgres`/`redis` to checkoutmate's datastores) by using unique container names `ledgerguard-db`/`ledgerguard-redis`.
- TLS via checkoutmate's nginx+certbot (webroot); memory-limited containers + 2GB swap protect checkoutmate.
- Deploy files: `docker-compose.prod.yml` (standalone), `deploy/cohost/` (co-host variant), `deploy/setup.sh`, `deploy/nginx.conf`.

## [2026-07-25] Fix: Events storeDomain Filter Resolves to Shop GIDs

**Summary:**
Filtering the events list by `?storeDomain=` returned no results because the `app_events.shopify_shop_gid` column stores Shopify **shop GIDs** (`gid://shopify/Shop/â¦`), not myshopify domains, yet the filter compared the raw domain against that column via ILIKE. Fixed by resolving the domain to its shop GID(s) via the app's subscriptions before querying.

### Problem
`EventHandler.List` set `filters.StoreDomain` directly and the persistence layer ran `shopify_shop_gid ILIKE '%domain%'`. Since the column holds GIDs, a domain like `store-a.myshopify.com` never matched â empty event list even when events existed for that store.

### Solution
1. **Handler** (`event_handler.go`) â when `storeDomain` is present, look up the app's subscriptions via `subRepo.FindByAppID`, collect every `ShopifyShopGID` whose `MyshopifyDomain` matches, and populate the new `filters.ShopGIDs`.
2. **Filter struct** (`app_event_repository.go`, domain) â added `ShopGIDs []string` to `EventFilters`.
3. **Persistence** (`app_event_repository.go`, infra) â when `ShopGIDs` is non-empty, filter with `shopify_shop_gid IN (...)`; otherwise fall back to the existing `StoreDomain` ILIKE match (covers stores with no subscription record yet).
4. **Tests** â added `TestEventHandler_List_StoreDomainResolvesToShopGIDs` (table-driven: matching domain â resolved GID; unknown domain â no GIDs, falls back to StoreDomain).

### Files Changed (4 modified)

| File | Change |
|------|--------|
| `backend/internal/domain/repository/app_event_repository.go` | +`ShopGIDs []string` field on `EventFilters` |
| `backend/internal/infrastructure/persistence/app_event_repository.go` | `IN (...)` GID filter with ILIKE fallback |
| `backend/internal/interfaces/http/handler/event_handler.go` | Resolve domain â shop GIDs via subscriptions |
| `backend/internal/interfaces/http/handler/event_handler_test.go` | New table-driven test for the resolution + fallback |

---

## [2026-05-18] Fix: Silent $0 Dashboard When Postgres Is Down

**Summary:**
When the backend Postgres database was unreachable, the Flutter dashboard silently showed $0 KPIs and the onboarding wizard instead of an error. Root cause: the auth middleware returned HTTP 500 for all DB errors, `app_lookup.go` converted all errors to HTTP 404, and the frontend treated 404/500 as "no data" â showed empty states. Fixed by implementing a three-state model: 404 (not found), 503 (service unavailable), 500 (application error).

**Changes:**

Backend:
- **auth.go** â Return 503 (not 500) when `FindByFirebaseUID` or `Create` fails due to DB errors. Added log lines for debugging.
- **auth_test.go** â Updated `CreateUserError` test to expect 503. Added `DBErrorOnLookup` test.
- **app_lookup.go** â Added `isNotFoundError()` helper checking `ErrPartnerAccountNotFound` and `ErrAppNotFound` sentinels. `resolvePartnerAccount()` and `resolveAppFromRequest()` return 404 for sentinel errors, 503 for DB errors.
- **app_lookup_test.go** (NEW) â 7 tests covering not-foundâ404 and DB-errorâ503 for both resolve functions.
- **app_test.go, sync_test.go, manual_token_test.go, subscription_test.go, queue_sync_test.go** â Updated mock repos to use sentinel errors instead of generic `errors.New("not found")`.

Frontend (`frontend/app/` â Bloc):
- **dashboard_repository.dart** â Added `ServiceUnavailableException` class.
- **api_dashboard_repository.dart** â Catch 503 â throw `ServiceUnavailableException`.
- **dashboard_state.dart** â Added `DashboardServiceUnavailable` state.
- **dashboard_bloc.dart** â Catch `ServiceUnavailableException` â emit new state, auto-retry (3Ã at 15s intervals), cancel timer on close.
- **dashboard_page.dart** â Render `ErrorStateWidget` with `Icons.cloud_off` for service unavailable.
- **dashboard_bloc_test.dart** â 3 new tests: 503 emission, auto-retry success, max retry cap.

Frontend (`frontend-flutter/` â Provider):
- **organization_service.dart** â Rethrow `DioException` on 503 instead of swallowing it.
- **organization_provider.dart** â Detect 503, set `isServiceUnavailable` flag.
- **apps_provider.dart** â Detect 503, set `isServiceUnavailable` flag.
- **dashboard_provider.dart** â Detect 503, set `isServiceUnavailable` flag, auto-retry (3Ã at 15s).
- **app_shell.dart** â Intercept `isServiceUnavailable` at shell level, replacing all screen content with service unavailable UI while keeping navigation chrome.
- **lg_service_unavailable.dart** (NEW) â Shared cloud_off widget with retry button.

**Files changed:** 22 (2 new, 20 modified)
**Commit:** `f57914b`

---

## [2026-05-09] Feat: Move Dashboard Customization to Settings Sub-Page

**Summary:**
Extracted the Dashboard customization card (~50 lines of KPI + widget checkboxes) from the main Settings page into a dedicated `/settings/dashboard` sub-page. The Settings page now shows a compact navigation ListTile instead of inline checkboxes, matching the existing pattern used by Team, Audit Log, and Connect Shopify sub-pages.

**Changes:**
- **DashboardSettingsScreen** (NEW) â `StatelessWidget` using `LgPage` with back navigation to `/settings`. Contains all KPI and widget checkbox logic previously inline in `settings_screen.dart`.
- **SettingsScreen** â Replaced 50-line Dashboard `LgCard` with a single `ListTile` navigating to `/settings/dashboard`. Removed `DashboardProvider` watch and `dashboard_registry.dart` import.
- **app.dart** â Added `GoRoute(path: 'dashboard')` under `/settings` routes.
- **SCREENS.puml** â Added `DashboardSettingsScreen` node with transitions.
- **future.md** â Logged 2 rejected alternatives (all sub-pages, collapsible sections).

**Files changed:** 5 (1 new, 4 modified)

---

## [2026-05-09] Feat: Persist Org + Default App Selection via Backend Preferences

**Summary:**
Wired frontend providers to the backend `user_preferences` table so org and app selection persists across sessions/devices. Previously `OrganizationProvider` always picked `memberships.first` and `DataLoadingMixin` always picked `apps.first` â now both resolve from GET `/api/v1/user/preferences/selected-org` and `/default-app` on startup, and persist via PUT on user switch.

**Changes:**
- **UserPreferencesService** (NEW) â Calls GET/PUT for `selected-org` and `default-app`. All errors silently caught (preferences are best-effort).
- **OrganizationProvider** â Accepts optional `UserPreferencesService`. `loadOrganizations()` fetches saved org before auto-selecting. `selectOrganization()` fires-and-forgets a PUT to persist.
- **AppsProvider** â Accepts optional `UserPreferencesService`. `loadApps()` fetches saved app ID after loading apps. New `selectedAppId` getter and `setSelectedApp()` method. Single-app users auto-persist on first load.
- **DataLoadingMixin** â `_evaluateAndLoad()` uses `appsProvider.selectedAppId` instead of `apps.first.id`.
- **main.dart** â Creates `UserPreferencesService` and passes to both providers.
- **PlantUML diagram** â `docs/diagrams/puml/38-org-app-selection-sequence.puml`

**Files changed:** 7 (1 new service, 1 new diagram, 5 modified)

---

## [2026-05-08] Refactor: Migrate from Numeric Shopify App IDs to Internal UUIDs

**Summary:**
Eliminated the "translation tax" where every API request paid an extra DB lookup: numeric Shopify ID â GID string construction â `FindByPartnerAppID()` â UUID. Now the frontend sends UUIDs directly, and the backend resolves apps via primary key lookup.

**Changes (3 commits):**
1. **Backend shared helper** â Created `resolveAppFromRequest()` in `app_lookup.go` accepting UUID (fast PK lookup) or numeric (GID fallback). Replaced 5 duplicate app-lookup helpers and 4 duplicate GID prefix constants across 13 handler files. Net deletion: ~200 lines.
2. **Frontend UUID migration** â `ShopifyApp.id` now reads from `json['uuid']` (internal UUID). Added `shopifyId` for display. Simplified `SyncStatusProvider` by removing `_idToUuid` mapping hack.
3. **Backend UUID-only enforcement** â Removed numeric fallback from `resolveAppFromRequest()`. Non-UUID app IDs now return 400. Updated all handler tests to use UUIDs in URL params.

**Files changed:** ~18 (13 backend handlers, 4 frontend files, 1 app_lookup.go)

---

## [2026-05-08] Feat: Fix Stale Data â Navigation Reload + Sync Awareness + Manual Refresh

**Summary:**
Fixed three compounding data-freshness problems in the Flutter frontend: (1) screens kept alive by `StatefulShellRoute.indexedStack` never reloaded when revisited, (2) no visibility into background sync progress after connecting a Shopify app, (3) no way to manually refresh screen data.

**Changes:**
- **NavigationRefreshNotifier** â new `ChangeNotifier` that fires when the user taps any navigation item (desktop rail, mobile bottom nav, tablet drawer, "More" sheet). Wired into all 4 tap locations in `AppShell`.
- **DataLoadingMixin staleness** â added `_lastLoadedAt` timestamp and 2-minute stale threshold. On navigation trigger, if data is >2 min old, auto-reloads. Also added `refreshData()` method for manual refresh.
- **Refresh button** â `LgPage` now accepts `onRefresh` callback. When provided, shows a refresh `IconButton` in the header. Added to all 9 data screens (Dashboard, Subscriptions, Stores, Transactions, Events, Risk, Analytics, Earnings, Insights).
- **SyncStatusService + SyncStatusProvider** â polls `GET /api/v1/sync/jobs` for active sync jobs. Exposes per-app `AppSyncState` (isSyncing, progress, message, jobId). Supports `triggerSync()` and `cancelSync()`. Adaptive polling: 5s when syncing, 30s when idle.
- **Apps screen sync UI** â each app card shows: idle state ("Synced X ago" + [Sync Now]), syncing state (progress bar + percentage + [Cancel]), error state ([Retry]).
- **Sync-aware auto-refresh** â `DataLoadingMixin` listens to `SyncStatusProvider`. When sync transitions syncingâdone for the current app, auto-reloads data.
- **Syncing indicator in header** â `LgPage` reads `SyncStatusProvider` and shows a small "Syncing..." chip with spinner next to the page title when the active app is syncing.

**Files changed:** 16 (3 new + 13 modified)

---

## [2026-05-08] Feat: Paginate Large Data Sets (Transactions, Events, Stores)

**Summary:**
Added server-side pagination (page/pageSize) to the Transactions, Events, and Stores endpoints, and updated all four Flutter list screens (Transactions, Events, Stores, Subscriptions) to use paginated loading with "Load More" buttons. The Whale persona (5 apps, ~50K shops) was causing the frontend to hang because the backend returned the entire dataset as a single JSON blob and Flutter rendered all items eagerly.

**Problem:**
Two compounding issues caused the UI to freeze on large datasets:
1. **Backend returned everything at once** â Transactions, events, and stores endpoints had zero pagination. A single API call could return 50K+ records as one JSON response.
2. **Flutter rendered all items eagerly** â Screens used `Column + .map().toList()` and `.take(50)` hacks, building all widget trees upfront.

**Baseline Profiling (Before â Whale persona, Stores screen):**

| Metric | Value |
|--------|-------|
| Chrome Performance: Total load | **5,756 ms** |
| Chrome Performance: Scripting | **4,228 ms** (73% of total) |
| Chrome Performance: Frame time | **583.8 ms** (target: 16ms) |
| Network transfer (localhost) | **15,837 kB** (~15.5 MB) |
| Long task on main thread | **~1-2s** continuous block |
| Heap snapshot | **1.6 MB** (3,731 functions, 2,969 object shapes) |

**After-Fix Profiling (After â Whale persona, Stores screen with pagination):**

| Metric | Before | After | Improvement |
|--------|--------|-------|-------------|
| Chrome Performance: Total load | 5,756 ms | 5,507 ms | ~4% faster |
| Chrome Performance: Scripting | 4,228 ms | 1,689 ms | **60% reduction** |
| Chrome Performance: Rendering | 20 ms | 34 ms | ~same |
| Chrome Performance: Painting | â | 21 ms | â |
| Chrome Performance: System | â | 192 ms | â |
| Network transfer (localhost) | 15,837 kB | 12,579 kB | **21% reduction** |
| Chrome Performance: Frame time | 583.8 ms | 174.4 ms (steady-state) | **70% faster** |
| INP (Interaction to Next Paint) | not measured | 38 ms (good) | â |

**Key Takeaways:**
- **Scripting dropped 60%** (4,228ms â 1,689ms) â the biggest win. Fewer DOM nodes and JS objects to parse/construct from the smaller paginated JSON payloads.
- **Network transfer dropped 21%** (15.8 MB â 12.6 MB) â paginated responses send only 20 items instead of 50K+.
- **Frame times improved 70%** â initial frame 591.7ms, settling to 174.4ms vs the previous 583.8ms sustained frame time.
- **Total load time only marginally faster** because CDN/cached assets dominate the total; the scripting improvement is the real signal.
- **INP at 38ms** is well within the "good" threshold (<200ms), confirming the UI is responsive to interactions.

**Changes:**

### Backend (Go)
1. **Response logger middleware** (`response_logger.go`) â logs method, path, status, duration, and response bytes for every request. Wired into router.
2. **Transactions pagination** â Added `TransactionFilters`/`TransactionPage` to repository interface, implemented `FindByAppIDPaginated` with SQL `LIMIT/OFFSET + COUNT(*)`, updated handler to parse `page`/`pageSize` query params (default 20, max 100). 3 handler tests.
3. **Events pagination** â Same pattern: `EventFilters`/`EventPage`, `FindByAppIDPaginated`, paginated handler. 2 handler tests.
4. **Stores pagination** â Paginated the output after aggregation (stores are computed from subscriptions + transactions). Added `page`/`pageSize`/`search` query params, sorts by domain, slices after risk classification + LTV calc.

### Flutter (Dart)
5. **`PaginatedResult<T>`** â Generic model class for paginated API responses (`items`, `total`, `page`, `pageSize`, `totalPages`, `hasMore`).
6. **4 services updated** â `TransactionService`, `EventsService`, `StoreService`, `SubscriptionService` now accept `page`/`pageSize` params and return `PaginatedResult`.
7. **4 providers updated** â `TransactionProvider`, `EventsProvider`, `StoreProvider`, `SubscriptionProvider` now track `_currentPage`, `_totalPages`, `_totalCount`, `hasMore`, `isLoadingMore`, and expose `loadMore()`. Filters/app-switch reset to page 1.
8. **4 screens updated** â `TransactionsScreen`, `EventsScreen`, `StoreListScreen`, `SubscriptionListScreen`: removed `.take(50)` hacks, show server-side total count in subtitle, added "Load More" `OutlinedButton` when `hasMore`.

**API Response Format (all 4 endpoints):**
```json
{
  "transactions": [...],
  "total": 5000,
  "page": 1,
  "pageSize": 20,
  "totalPages": 250
}
```

**Default Page Sizes:**
| Endpoint | Default | Max |
|----------|---------|-----|
| Transactions | 20 | 100 |
| Events | 20 | 100 |
| Stores | 20 | 100 |
| Subscriptions | 25 | 100 |

**Files Changed (25):**
| Area | Files |
|------|-------|
| Backend middleware | `response_logger.go`, `router.go` |
| Backend transactions | `transaction_repository.go` (interface), `transaction_repository.go` (persistence), `transaction_handler.go`, `transaction_handler_test.go` (new) |
| Backend events | `app_event_repository.go` (interface), `app_event_repository.go` (persistence), `event_handler.go`, `event_handler_test.go` (new) |
| Backend stores | `store_handler.go` |
| Backend mock stubs | 6 test files (interface compliance for `FindByAppIDPaginated`) |
| Flutter model | `paginated_result.dart` (new) |
| Flutter services | `transaction_service.dart`, `events_service.dart`, `store_service.dart`, `subscription_service.dart` |
| Flutter providers | `transaction_provider.dart`, `events_provider.dart`, `store_provider.dart`, `subscription_provider.dart` |
| Flutter screens | `transactions_screen.dart`, `events_screen.dart`, `store_list_screen.dart`, `subscription_list_screen.dart` |

**Design Decision â "Load More" button over infinite scroll:**
- Simpler to implement with existing `Column` inside `SingleChildScrollView` layout
- No scroll controller + threshold detection needed
- User stays in control of when to load data
- Can upgrade to infinite scroll later (logged to `future.md`)

---

## [2026-05-08] Fix: Replace Fragile Data-Loading Patterns with DataLoadingMixin

**Summary:**
Fixed recurring data-loading bugs across the Flutter Provider frontend (`frontend-flutter/`). Eight screens suffered from side effects in `build()`, fragile one-shot booleans (`_wasDemoMode`, `hasAttemptedLoad`), no error recovery, and no request cancellation. Replaced all patterns with a standardized `DataLoadingMixin`, added `CancelToken` support, and centralized demo mode toggling.

**Root Causes Fixed:**
1. **Side effects in `build()`** â 8 screens triggered API calls via `addPostFrameCallback` inside `build()`, violating Flutter's "build must be pure" rule. Could fire multiple times per frame.
2. **One-shot booleans** â `_wasDemoMode` (7 screens) and `hasAttemptedLoad` (2 providers) tracked state manually and got permanently stuck after errors.
3. **No error recovery** â once a load failed, guards prevented retry forever.
4. **No request cancellation** â switching apps mid-load caused stale data to overwrite new data.
5. **Bootstrap chain fragility** â `app.dart` used `_orgLoaded`/`_appsLoaded` booleans that never reset on error.
6. **Demo mode scatter** â 9 individual `setDemoMode()` calls in settings screen.

**Changes:**

1. **`core/mixins/data_loading_mixin.dart`** (NEW) â Listener-based mixin replacing all `_wasDemoMode` and `hasAttemptedLoad` patterns. Detects demoâlive transitions, app switches, and initial loads via `AppsProvider.addListener()`. Includes `retryLoad()` for error recovery.

2. **`widgets/lg_error_state.dart`** (NEW) â Reusable error + retry widget matching `LgEmptyState` visual pattern.

3. **`core/demo_mode_coordinator.dart`** (NEW) â Centralizes demo mode toggle across 9 providers + live mode data loading into `setDemoMode()` and `switchToLiveMode()`.

4. **`core/network/api_client.dart`** â Added optional `CancelToken` param to `get()`/`post()`/`put()`/`delete()`.

5. **8 service files** â Added optional `CancelToken` param to all `fetch*()` methods: `metrics_service`, `subscription_service`, `transaction_service`, `store_service`, `earnings_service`, `risk_service`, `events_service`, `insights_service`.

6. **9 provider files** â Added `CancelToken` cancellation pattern: cancel in-flight request before starting new one, silently ignore cancelled requests, removed `_isLoading` guard that prevented retry after errors. Removed `hasAttemptedLoad` from `SubscriptionProvider` and `TransactionProvider`.

7. **`app.dart`** â Removed `_orgLoaded`/`_appsLoaded` one-shot booleans. Replaced with idempotent calls that rely on providers' own loading guards.

8. **8 screen files** â Migrated to `DataLoadingMixin` with `loadData()` override. Added `LgErrorState` with retry. Removed all `_wasDemoMode`, `_maybeLoadData`, `hasAttemptedLoad` code. Zero side effects in `build()`.

9. **`settings_screen.dart`** â Replaced 9 individual `setDemoMode()` calls + 9 `load*()` calls with single `DemoModeCoordinator`.

10. **`main.dart`** â Creates providers as local vars and wires them into `DemoModeCoordinator`. Uses `ChangeNotifierProvider.value()` for all data providers.

**Files:** 3 new + 30 modified (33 total, +532/-307 lines)

---

## [2026-05-08] Feat: Whale Persona (~1M Transactions) + Usage Charges Admin UI

**Summary:**
Added a "Whale Partner" persona (org 1005) with 5 apps, 50K shops, and ~1M transactions for load testing the sync pipeline. The persona uses a `generated` block in YAML that DataStore expands programmatically at load time (deterministic via seeded RNG). Also added transaction caching to TransactionResolver and a full usage charges UI to the admin panel.

**Changes:**

1. **`mock-shopify-api/data/whale.yml`** (NEW) â Whale persona definition with 5 apps, `generated` block specifying 50K shops with distribution ratios, plan pricing, status mix (75% active, 15% frozen, 10% cancelled), and usage charge templates with `shop_ratio`.

2. **`mock-shopify-api/data/personas.yml`** â Added org 1005 entry.

3. **`mock-shopify-api/data/growing.yml`** + **`power.yml`** â Replaced explicit per-shop usage charge entries with `shop_ratio` templates so usage charges expand across shops proportionally.

4. **`mock-shopify-api/lib/data_store.rb`** â Added `expand_generated()` for whale (generates shops + subscriptions). Added `expand_usage_charges()` that runs for ALL personas: expands `shop_ratio` templates into per-shop entries using appâshop mapping from subscriptions. Each entry gets a random `started_months_ago` (1-10). Updated `stats()` to include `usage_charges` count.

5. **`mock-shopify-api/lib/transaction_resolver.rb`** â Usage charges are now always monthly (aligned to subscription billing cycle, no `frequency` field). `started_months_ago` controls how far back charges go. Added per-org transaction cache. Switched to seeded `Random.new` for deterministic output.

6. **`mock-shopify-api/lib/graphql_handler.rb`** â Added `invalidate_transaction_cache(org_id)` pass-through to TransactionResolver.

7. **`mock-shopify-api/views/persona.erb`** â Added Usage Charges summary card (teal). Capped subscriptions table at 200 rows. Added usage charges table (app/shop/amount range/started columns, capped at 100 rows). Added "Add Usage Charge" form with `started_months_ago`.

8. **`mock-shopify-api/app.rb`** â Added `@usage_charges` to persona GET route. Added `POST /admin/personas/:org_id/usage_charges` route. Added cache invalidation to all data-modifying routes.

**Stats:** Whale generates 50K shops, 50K subs, 5.2K usage charges. Growing: 6 usage charges (30% of app 1 shops). Power: 6 usage charges (25% app 1 + 20% app 2). First whale transaction generation ~14s, cached calls instant.

---

## [2026-05-08] Fix: Org Header Not Sent + Disable Demo Mode by Default

**Summary:**
Fixed two Flutter frontend issues preventing real API calls from working: the X-Org-Id header was never sent because `loadOrganizations()` was never called on auth, and all 10 data providers defaulted to demo mode (mock data).

**Changes:**

1. **`app.dart`** â Added auth listener that calls `OrganizationProvider.loadOrganizations()` when user authenticates. Uses `_orgLoaded` flag to avoid redundant calls. Resets on logout so orgs reload on next login. Also loads orgs immediately if already authenticated (persisted session).

2. **10 providers** â Changed `bool _demoMode = true` â `bool _demoMode = false` in: AppsProvider, DashboardProvider, SubscriptionProvider, StoreProvider, TransactionProvider, EventsProvider, RiskProvider, AnalyticsProvider, EarningsProvider, InsightsProvider. AppsProvider persists preference via SharedPreferences, so existing users keep their last setting.

3. **`settings_screen.dart`** â Updated Demo Mode toggle subtitle to: "Enable sample data to preview features without a Shopify connection".

## [2026-05-08] Fix: 500 on POST /integrations/shopify/token â Missing OrgID

**Summary:**
The `AddToken` handler (manual token) and `OAuth Callback` created `PartnerAccount` records without setting `OrgID`, violating the NOT NULL + FK constraint added in migration 000037. Both code paths now resolve the user's org and pass it to the entity constructor.

**Changes:**

1. **`entity/partner_account.go`** â Added `orgID uuid.UUID` parameter to `NewPartnerAccount()`.

2. **`handler/manual_token.go`** â `AddToken` now reads org from `OrgContextMW` (injected via middleware) and passes `org.ID` to `NewPartnerAccount`. Returns 400 if no org context.

3. **`handler/oauth.go`** â Added `memberRepo` field + `SetMemberRepo()` setter. `Callback` resolves user's org via `memberRepo.FindByUserID()` and passes `orgID` to `NewPartnerAccount`. Returns 400 if user has no org.

4. **`router/router.go`** â Added `OrgContextMW` to manual token routes (same pattern as `/status` and `/apps`).

5. **`middleware/org_context.go`** â Added `SetOrgContext()` exported helper for testing.

6. **`cmd/server/main.go`** â Wires `memberRepo` into `OAuthHandler` via `SetMemberRepo()` after org block initialization.

7. **Tests** â Updated `TestManualTokenHandler_AddToken_Success` (added org context) and `TestOAuthHandler_Callback_Success` (added mock member repo with org membership).

---

## [2026-05-07] Multi-User Team Access Model â Organizations, Members, Invitations, Audit

**Summary:**
Implemented the full multi-user team access model. Organizations become the top-level data-owning entity. Users join organizations with role-based access (OWNER/ADMIN/VIEWER). Includes invitation flow, member lifecycle (suspend/unsuspend), org-scoped audit log, plan-based team limits, and org-level webhooks.

**Implemented:**

1. **Migration 000036** â 4 new tables: `organizations`, `org_members`, `org_invitations`, `org_audit_log`. Added `org_id` column to `partner_accounts`, `billing_subscriptions`, `api_keys`.

2. **Domain Layer:**
   - Entity: `organization.go` â Organization, OrgMember, OrgInvitation, OrgAuditEntry with constructors + behavioral methods
   - Value Objects: `org_role.go` (OWNER/ADMIN/VIEWER with permission methods), `member_status.go` (ACTIVE/SUSPENDED), `invitation_status.go` (PENDING/ACCEPTED/EXPIRED/REVOKED)
   - Repository interfaces: `organization_repository.go` â OrganizationRepository, MemberRepository, InvitationRepository, OrgAuditRepository

3. **Infrastructure Layer:**
   - `org_repository.go` â PostgreSQL CRUD for organizations
   - `member_repository.go` â PostgreSQL CRUD for org_members with CountByOrgID
   - `invitation_repository.go` â PostgreSQL CRUD for org_invitations with token lookup
   - `audit_repository.go` â PostgreSQL append + paginated query for org_audit_log

4. **Application Layer:**
   - `org_service.go` â CreateOrganization, InviteMember, AcceptInvitation, RevokeInvitation, RemoveMember, SuspendMember, UnsuspendMember, ChangeRole, UpdateNotificationPrefs, ConfigureWebhook
   - `org_audit_service.go` â LogAction, GetAuditLog (paginated)
   - Plan guards: FREE=1, STARTER=3, PRO=10 members (pending invitations count toward limit)

5. **Middleware:**
   - `org_context.go` â OrgContextMiddleware resolves org from URL param or X-Org-Id header, checks membership + active status + role

6. **HTTP Handlers:**
   - `org_handler.go` â 15 endpoints for org CRUD, member management, invitations, webhooks
   - `audit_handler.go` â Paginated audit log endpoint

7. **Router:**
   - Added `/api/v1/orgs` routes with org-scoped sub-routes
   - Added `/api/v1/invitations/{token}/accept` for token-based invite acceptance
   - Added `X-Org-Id` to CORS allowed headers

**New Files:** 14 (3 value objects, 1 entity, 1 repo interface, 4 persistence, 2 services, 1 middleware, 2 handlers, 2 migrations)

**Tests:** 24 new tests (org service + value objects + entities), all passing. Full suite passes.

---

## [2026-05-07] Fix App Filter API Calls, Transaction Upsert app_id, Disconnect Cleanup

**Summary:**
Fixed demoâlive mode switching across all Flutter providers, fixed transaction upsert to include `app_id` in ON CONFLICT, added debug logging to ledger rebuild, and ensured disconnect flow resets all 10 providers to demo mode.

**Implemented:**

1. **8 Providers â app selection triggers API loads in live mode:**
   - `DashboardProvider`, `StoreProvider`, `SubscriptionProvider`, `TransactionProvider`, `EarningsProvider`, `EventsProvider`, `RiskProvider`, `AnalyticsProvider`
   - `setSelectedApp()`/`setAppFilter()` now calls the provider's `load*()` method when `!_demoMode && appId != null`

2. **transaction_repository.go â ON CONFLICT includes app_id:**
   - Both `Upsert()` and `UpsertBatch()` now include `app_id = EXCLUDED.app_id` in the conflict resolution
   - Ensures transactions are re-assigned to the correct app during re-syncs or app re-creation

3. **ledger_service.go â Debug logging:**
   - Transaction count with date range
   - Charge type breakdown map (`RECURRING: 5, USAGE: 2, ...`)
   - Unique domain count after grouping
   - Subscription count after rebuild

4. **connect_shopify_screen.dart â Disconnect resets all providers:**
   - `_disconnect()` calls `setDemoMode(true)` on all 10 providers (Apps, Dashboard, Subscription, Store, Transaction, Events, Risk, Analytics, Earnings, Insights)
   - Symmetric with connect flow which sets live mode on all 10

**Files Modified:** ~15 (8 providers, 1 repository, 1 domain service, 1 settings screen, router, config, handlers)

**Tests:** All passing

---

## [2026-05-07] Finalize Revenue API Format â Numeric IDs, Usages-by-Subscription, chargeId Fix

**Commit:** `8acfa59` â feat: finalize Revenue API format â numeric IDs, usages-by-subscription, chargeId fix

**Summary:**
Revenue API DX overhaul: all endpoints now accept plain numeric IDs (e.g., `28262727727`) in addition to full GIDs. Added `GET /usages?subscription_id={id}` endpoint. Fixed ReadModelBuilder to use `chargeId` (`gid://shopify/AppUsageRecord/...`) as usage status `shopify_gid` instead of the Partner API transaction GID. Added admin rebuild-read-model endpoint.

**Implemented:**
- Batch suffix matching in subscription + usage repos (`= ANY($1) OR LIKE ANY($2)`)
- `GetBySubscriptionShopifyGID` suffix matching for numeric IDs
- `UsageStatusService.GetBySubscriptionGID()` â lookup subscription, verify access, fetch usages
- `UsageStatusHandler.GetBySubscription()` â `GET /usages?subscription_id={id}`
- `ReadModelBuilder.transactionToUsageStatus` uses `chargeId` (stored in `tx.SubscriptionGID`) as usage GID
- `AdminHandler.RebuildReadModel` â `POST /api/v1/admin/apps/{appID}/rebuild-read-model`
- Postman collection updated to use numeric IDs
- Developer docs: external Revenue API surface documented in `13-revenue-api.md`

**Files Modified:** 20

**Tests:** All passing

---

## [2026-05-06] Wire ReadModelBuilder into Sync Pipeline

**Commit:** `364c3b2` â fix: wire ReadModelBuilder into sync pipeline to populate Revenue API tables

**Summary:**
`ReadModelBuilder.RebuildForApp()` was dead code â the service existed but was never called after ledger rebuilds. Wired it into both the queue-based and direct sync paths as a non-fatal post-sync step. Revenue API endpoints (`/subscriptions/*`, `/usages/*`) now return real data after every sync.

**Implemented:**
- `TransactionProcessor.WithReadModelBuilder()` â queue path calls `RebuildForApp` after ledger rebuild
- `SyncService.WithReadModelBuilder()` â direct sync path calls `RebuildForApp` after ledger rebuild
- Both paths log and swallow errors (non-fatal â sync still succeeds)
- Wiring in `main.go` for both sync service and transaction processor

**Files Modified:** 3 source files

**Tests:** All passing

---

## [2026-05-06] StableDomainKey + Real Shopify Subscription GID

**Commit:** `e63e57d` â feat: add StableDomainKey + map real Shopify subscription GID from chargeId

**Summary:**
Mapped Partner API `chargeId` field to `tx.SubscriptionGID` so subscriptions get real Shopify GIDs instead of synthetic keys. Added `stable_domain_key` column (`lg_sub_` + SHA1(domain)) to enable churn-return analysis across reinstalls.

**Implemented:**
- Parse `chargeId` from `AppSubscriptionSale` transaction and assign to `tx.SubscriptionGID`
- `StableDomainKey(domain)` function: deterministic `lg_sub_` + SHA1 hash
- Migration 000035: add `stable_domain_key` column to subscriptions table
- `LedgerService` populates `stable_domain_key` during ledger rebuild
- Subscription entity gains `StableDomainKey` field

**Files Modified:** 9 source files

**Tests:** All passing

---

## [2026-05-05] Queue System Hardening â Fix 14 Bugs

**Commit:** fix: harden queue system with ownership-aware locks and centralized state transitions

**Summary:**
Fixed 14 bugs found during code review of the queue worker/recovery/lock system. Issues ranged from critical (locks released without ownership check) to low (cancelled jobs misclassified as failed). Added multi-node deployment safety with Lua-scripted atomic lock operations.

**Implemented:**
- `ReleaseLockIfOwner` â Lua script: only DEL if value matches ownerID
- `ExtendLockIfOwner` â Lua script: only PEXPIRE if value matches ownerID
- `StealLock` â atomic Lua script: check holder â DEL â SET NX
- `ForceReleaseLock` â for recovery use (renamed from ReleaseLock)
- `GetLockHolder` â read current lock value
- `MarkPendingIfProcessing` â conditional status reset for recovery
- Centralized `MarkCompleted`/`MarkFailed` in worker (removed from 7 processors)
- Lock acquired BEFORE `MarkStarted` (fixes processingâpending bounce)
- Cancellation check before `MarkFailed` (fixes misclassification)
- Recovery grace period (2 min) to avoid racing with new workers
- DB status guards on all Mark* methods (prevents concurrent modification)
- FullSync guard: error if no wave 1 jobs enqueued
- Re-enqueue logs errors + best-effort enqueue on shutdown

**Files Modified:** 12 source files, 4 test files, 3 docs, 2 diagrams

**Tests:** 30+ (all passing)

---

## [2026-05-05] Queue Recovery & Wave Reordering

**Commits:** 7 follow-up fixes after queue hardening

**Summary:**
Fixed critical issues discovered during testing: shutdown recovery (jobs now survive Ctrl+C), lock steal race condition, duplicate job prevention during recovery, and corrected wave ordering for event_sync.

**Implemented:**
- Shutdown recovery: interrupted jobs stay `processing` (not `failed`) â recovery re-enqueues on restart
- Heartbeat written immediately after lock acquisition (prevents steal race before goroutine starts)
- Recovery skips child jobs when parent is also recovered (parent recreates them, prevents duplicates)
- `MarkPendingIfProcessing` uses `worker_id = ''` (column is NOT NULL)
- event_sync moved to Wave 2 (depends on subscriptions from transaction_sync ledger rebuild)
- `/api/v1/apps` and Select App responses now include `uuid` field
- Recovery logs enhanced with `[queue]` prefix, job type, and app ID

**Recovery Timeline:**
| Scenario | Time |
|----------|------|
| Graceful shutdown (Ctrl+C) | Instant on next boot |
| Hard crash, restart >20 min | Instant on next boot |
| Hard crash, restart <20 min | Up to 2 hours (lockTTL) |

**New Diagram:** `docs/diagrams/puml/34-queue-job-recovery-scenarios.puml`

---

## [2026-02-26] Initial Setup

**Commit:** Initial commit

**Summary:**
- Initialized git repository
- Created project documentation structure
- Added remote origin

**Files Created:**
- PRD.md - Product Requirements Document
- TAD.md - Technical Architecture Document
- DATABASE_SCHEMA.md - Database schema documentation
- CLAUDE.md - Development directives
- .gitignore

---

## [2026-02-26] Initialize Go Backend

**Commit:** Initialize Go backend with DDD structure

**Summary:**
Initialized Go 1.22+ backend project with Clean Architecture folder structure, PostgreSQL connection, migration setup, and basic health endpoint.

**Implemented:**

1. **Project Structure:**
   - `cmd/server/main.go` - Entry point
   - `internal/domain/` - Domain layer (entities, value objects, repository interfaces)
   - `internal/application/` - Application layer (services)
   - `internal/infrastructure/` - Infrastructure layer (config, persistence, external)
   - `internal/interfaces/` - Interfaces layer (HTTP handlers, middleware, router)
   - `pkg/` - Shared utilities

2. **Dependencies:**
   - Chi router for HTTP
   - pgx v5 for PostgreSQL
   - golang-migrate for migrations

3. **Configuration:**
   - Environment variable loading
   - YAML config file support
   - Config precedence: defaults â file â env vars

4. **Health Endpoint:**
   - `GET /health` - Returns server and database status
   - 3 tests (healthy, unhealthy DB, no DB)

**Tests:** 3 passing

---

## [2026-02-26] Firebase Auth Middleware

**Commit:** Implement Firebase authentication middleware

**Summary:**
Implemented Firebase ID token verification middleware with auto-user creation on first login.

**Implemented:**

1. **Domain Layer:**
   - `User` entity (ID, FirebaseUID, Email, Role, PlanTier, CreatedAt)
   - `Role` value object (OWNER, ADMIN)
   - `PlanTier` value object (FREE, PRO)
   - `UserRepository` interface
   - `AuthTokenVerifier` interface

2. **Infrastructure Layer:**
   - `PostgresUserRepository` implementation
   - `FirebaseAuthService` for token verification
   - Migration `000001_create_users_table`

3. **Interfaces Layer:**
   - `AuthMiddleware` - Verifies Firebase tokens, loads/creates users
   - Sets user in request context for downstream handlers

4. **Behavior:**
   - Validates `Authorization: Bearer <token>` header
   - Verifies token with Firebase Admin SDK
   - Auto-creates user with OWNER role on first login
   - Returns 401 for invalid/missing tokens

**Tests:** 6 passing (total: 9)

---

## [2026-02-26] Config File Support

**Commit:** Add YAML config file support

**Summary:**
Added YAML configuration file support with environment variable overrides.

**Implemented:**

1. **Config Loading:**
   - YAML file support (`config.yaml`)
   - `-config` CLI flag or `CONFIG_PATH` env var
   - Load order: defaults â config file â env vars (env wins)

2. **Config Sections:**
   - Server (port)
   - Database (host, port, user, password, name, sslmode)
   - Firebase (credentials path)
   - Shopify (client ID, secret, redirect URI)
   - Encryption (master key)

3. **Files:**
   - `config.example.yaml` - Template with all options
   - Updated `.gitignore` for local configs

**Tests:** 5 passing (total: 14)

---

## [2026-02-26] Role-Based Access Middleware

**Commit:** Implement role-based access control middleware

**Summary:**
Implemented RBAC middleware for protecting routes by user role.

**Implemented:**

1. **Middleware:**
   - `RequireRoles(roles ...Role)` - Restricts access to specified roles
   - OWNER has access to all routes (superset of ADMIN)
   - ADMIN only has access to ADMIN-allowed routes

2. **Behavior:**
   - Returns 401 if no user in context
   - Returns 403 if user lacks required role
   - Passes through if user has any allowed role

**Tests:** 5 passing (total: 19)

---

## [2026-02-26] Shopify Partner OAuth Flow

**Commit:** Implement Shopify Partner OAuth flow

**Summary:**
Implemented complete OAuth 2.0 flow for Shopify Partner API integration with encrypted token storage.

**Implemented:**

1. **Domain Layer:**
   - `IntegrationType` value object (OAUTH, MANUAL)
   - `PartnerAccount` entity
   - `PartnerAccountRepository` interface

2. **Infrastructure Layer:**
   - `PostgresPartnerAccountRepository` implementation
   - `ShopifyOAuthService` for token exchange
   - Migration `000002_create_partner_accounts_table`

3. **Security:**
   - `pkg/crypto/aes.go` - AES-256-GCM encryption
   - Tokens encrypted before storage
   - Random IV for non-deterministic ciphertext

4. **Endpoints:**
   - `GET /api/v1/integrations/shopify/oauth` - Start OAuth flow
   - `GET /api/v1/integrations/shopify/callback` - Handle callback

**Tests:** 12 passing (total: 31)

---

## [2026-02-26] Manual Partner Token Integration

**Commit:** Implement manual partner token integration (ADMIN only)

**Summary:**
Implemented manual token entry for development/testing, restricted to ADMIN users.

**Implemented:**

1. **Endpoints (ADMIN only):**
   - `POST /api/v1/integrations/shopify/token` - Add manual token
   - `GET /api/v1/integrations/shopify/token` - Get token info (masked)
   - `DELETE /api/v1/integrations/shopify/token` - Revoke token

2. **Security:**
   - AES-256-GCM encryption for token storage
   - Token masking in responses (`***...xxxx`)
   - RequireRoles(ADMIN) middleware

3. **Repository:**
   - Added `Delete` method to `PartnerAccountRepository`

**Tests:** 12 passing (total: 36)

---

## [2026-02-26] App Fetching and Selection

**Commit:** Implement app fetching and selection from Partner API

**Summary:**
Implemented fetching apps from Shopify Partner GraphQL API and storing selected apps for tracking.

**Implemented:**

1. **Domain Layer:**
   - `App` entity (ID, PartnerAccountID, PartnerAppID, Name, TrackingEnabled)
   - `AppRepository` interface

2. **Infrastructure Layer:**
   - `PostgresAppRepository` implementation
   - `ShopifyPartnerClient` for GraphQL API calls
   - Migration `000003_create_apps_table`

3. **Endpoints:**
   - `GET /api/v1/apps/available` - Fetch apps from Partner API
   - `POST /api/v1/apps/select` - Select and store an app
   - `GET /api/v1/apps` - List user's tracked apps

4. **Behavior:**
   - Decrypts partner token to call Shopify API
   - Prevents duplicate app tracking (409 Conflict)
   - Stores app with tracking enabled by default

**Tests:** 14 passing (total: 50)

---

## [2026-02-26] PartnerSyncService

**Commit:** `59ce04c` - Implement PartnerSyncService for transaction synchronization

**Summary:**
Implemented transaction synchronization service with scheduled 12-hour sync and on-demand triggers.

**Implemented:**

1. **Domain Layer:**
   - `ChargeType` value object (RECURRING, USAGE, ONE_TIME, REFUND)
   - `Transaction` entity (immutable ledger record)
   - `TransactionRepository` interface with batch upsert
   - Added `FindByID` to `PartnerAccountRepository`

2. **Infrastructure Layer:**
   - `PostgresTransactionRepository` with batch upsert
   - Idempotent storage via `ON CONFLICT (shopify_gid) DO UPDATE`
   - Migration `000004_create_transactions_table`

3. **Application Layer:**
   - `SyncService` with:
     - `SyncApp(appID)` - Sync single app
     - `SyncAllApps(partnerAccountID)` - Sync all apps
   - `SyncScheduler` - 12-hour interval (00:00, 12:00 UTC)
   - `TransactionFetcher` interface (mock-ready)

4. **Endpoints:**
   - `POST /api/v1/sync` - Sync all user's apps
   - `POST /api/v1/sync/{appID}` - Sync specific app

5. **Indexes:**
   - `idx_transactions_app_date` - For time-range queries
   - `idx_transactions_domain` - For store lookups
   - `idx_transactions_type` - For charge type filtering

**Tests:** 11 passing (total: 58)

---

## [2026-02-26] Deterministic Ledger Rebuild

**Commit:** `a098db8` - Implement deterministic ledger rebuild service

**Summary:**
Implemented deterministic ledger rebuild that reconstructs subscription state from transactions, separates revenue streams, and classifies risk.

**Implemented:**

1. **Value Objects:**
   - `RiskState` (SAFE, ONE_CYCLE_MISSED, TWO_CYCLES_MISSED, CHURNED)
   - `BillingInterval` (MONTHLY, ANNUAL) with `NextChargeDate()` calculation

2. **Domain Layer:**
   - `Subscription` entity with:
     - `last_recurring_charge_date` - Most recent RECURRING transaction
     - `expected_next_charge_date` - Computed from last charge + interval
     - `risk_state` - Classified based on days past due
     - `MRRCents()` - Monthly recurring revenue (annual Ã· 12)
   - `SubscriptionRepository` interface
   - `LedgerService` with:
     - `RebuildFromTransactions(appID, now)` - Full rebuild
     - `SeparateRevenue(transactions)` - Split RECURRING/USAGE

3. **Infrastructure Layer:**
   - `PostgresSubscriptionRepository` implementation
   - Migration `000005_create_subscriptions_table`

4. **Risk Classification (per CLAUDE.md):**
   - 0-30 days past due: **SAFE** (grace period)
   - 31-60 days past due: **ONE_CYCLE_MISSED**
   - 61-90 days past due: **TWO_CYCLES_MISSED**
   - >90 days past due: **CHURNED**

5. **Revenue Separation:**
   - **MRR** = Sum of RECURRING charges only
   - **Usage Revenue** = Sum of USAGE charges only
   - ONE_TIME and REFUND tracked separately

6. **Deterministic Guarantee:**
   - Same transactions â Same subscription state
   - Sorted output for consistent ordering
   - Full rebuild (delete + insert) for idempotency

7. **Billing Interval Detection:**
   - Analyzes transaction spacing
   - >180 days average = ANNUAL
   - â¤180 days average = MONTHLY

8. **Indexes:**
   - `idx_subscriptions_app_status` - For status queries
   - `idx_subscriptions_app_risk` - For risk state queries
   - `idx_subscriptions_domain` - For store lookups
   - `idx_subscriptions_expected_charge` - For at-risk detection

**Tests:** 8 passing (total: 66)

---

## [2026-02-26] RiskEngine Integration

**Commit:** Implement RiskEngine with sync integration

**Summary:**
Created dedicated RiskEngine domain service and integrated it with the sync flow to recalculate risk states after each synchronization.

**Implemented:**

1. **Domain Service - RiskEngine:**
   - `ClassifyRisk(subscription, now)` - Determines risk state based on payment history
   - `DaysPastDue(subscription, now)` - Calculates days past expected charge
   - `RiskStateFromDaysPastDue(days)` - Converts days to risk state
   - `ClassifyAll(subscriptions, now)` - Batch classification
   - `CalculateRiskSummary(subscriptions)` - Risk distribution counts
   - `CalculateRevenueAtRisk(subscriptions)` - MRR at risk (ONE_CYCLE + TWO_CYCLES)
   - `IsAtRisk(subscription)` - Helper for at-risk detection
   - `IsChurned(subscription)` - Helper for churn detection

2. **Risk State Classification (per CLAUDE.md):**
   - **SAFE:** Active subscription or â¤30 days past due (grace period)
   - **ONE_CYCLE_MISSED:** 31-60 days past due
   - **TWO_CYCLES_MISSED:** 61-90 days past due
   - **CHURNED:** >90 days past due

3. **Sync Integration:**
   - Added `LedgerRebuilder` interface to SyncService
   - SyncService triggers `RebuildFromTransactions` after storing transactions
   - `SyncResult` now includes:
     - `RiskSummary` - Distribution of subscriptions by risk state
     - `RevenueAtRisk` - Total MRR from at-risk subscriptions
     - `TotalMRRCents` - Total MRR from active subscriptions

4. **Tests:**
   - Risk classification tests (all states)
   - Days past due calculation tests
   - Batch classification tests
   - Risk summary tests
   - Revenue at risk tests
   - Updated SyncService tests with mock LedgerRebuilder
   - Updated SyncHandler tests with mock LedgerRebuilder

**Tests:** 22 new tests (total: 88)

---

## [2026-02-26] MetricsEngine Implementation

**Commit:** Implement MetricsEngine with daily snapshots

**Summary:**
Created MetricsEngine domain service for KPI computation and daily metrics snapshots storage.

**Implemented:**

1. **Domain Entity - DailyMetricsSnapshot:**
   - Immutable daily KPI records (one per app per day)
   - Stores: ActiveMRR, RevenueAtRisk, UsageRevenue, TotalRevenue
   - Stores: RenewalSuccessRate, subscription counts by risk state
   - Never deleted - permanent audit trail

2. **Domain Service - MetricsEngine:**
   - `CalculateActiveMRR(subscriptions)` - Sum MRR from SAFE subscriptions
   - `CalculateRevenueAtRisk(subscriptions)` - MRR from ONE_CYCLE + TWO_CYCLES
   - `CalculateUsageRevenue(transactions)` - Sum of USAGE transactions
   - `CalculateTotalRevenue(transactions)` - RECURRING + USAGE + ONE_TIME - REFUNDS
   - `CalculateRenewalSuccessRate(subscriptions)` - SAFE / Total as decimal
   - `ComputeAllMetrics(appID, subscriptions, transactions, now)` - Creates complete snapshot

3. **Repository:**
   - `DailyMetricsSnapshotRepository` interface
   - PostgreSQL implementation with `Upsert` (ON CONFLICT DO UPDATE)
   - `FindByAppIDAndDate`, `FindByAppIDRange`, `FindLatestByAppID`

4. **Integration:**
   - LedgerService now accepts optional snapshot repository
   - `WithSnapshotRepository(repo)` builder method
   - Stores daily snapshot after each ledger rebuild

5. **Migration:**
   - `000006_create_daily_metrics_snapshot_table`
   - UNIQUE constraint on (app_id, date)
   - Indexes for time-series queries

**Tests:** 10 new tests (total: 98)

---

## [2026-02-26] AIInsightService Implementation

**Commit:** Implement AIInsightService with plan tier gating

**Summary:**
Created AIInsightService for generating AI-powered daily executive briefs (Pro tier only).

**Implemented:**

1. **Domain Entity - DailyInsight:**
   - AI-generated daily summary (80-120 words)
   - One insight per app per day
   - Stored for audit trail

2. **Application Service - AIInsightService:**
   - `GenerateInsight(userID, appID, snapshot, now)` - Generate AI brief
   - `BuildPrompt(snapshot)` - Construct LLM prompt from metrics
   - Plan tier gating (returns `ErrProTierRequired` for FREE users)
   - Uses `AIProvider` interface for mockable LLM calls

3. **Interfaces:**
   - `AIProvider` - Interface for LLM API (OpenAI, Claude, etc.)
   - `DailyInsightRepository` - Repository interface

4. **Repository:**
   - `PostgresDailyInsightRepository` implementation
   - Upsert with ON CONFLICT for idempotency

5. **Migration:**
   - `000007_create_daily_insight_table`
   - UNIQUE constraint on (app_id, date)

6. **UserRepository Enhancement:**
   - Added `FindByID(id uuid.UUID)` method
   - Updated PostgreSQL implementation

**Tests:** 5 new tests (total: 103)

---

## [2026-02-27] NotificationService Implementation

**Commit:** Implement NotificationService with push notifications

**Summary:**
Created NotificationService for push notifications with device token management, critical alerts for risk state changes, and daily summary notifications.

**Implemented:**

1. **Domain Entities:**
   - `DeviceToken` entity (ID, UserID, DeviceToken, Platform)
   - `NotificationPreferences` entity (CriticalEnabled, DailySummaryEnabled, DailySummaryTime, SlackWebhookURL)
   - `Platform` value object (ios, android, web)

2. **Repository Interfaces:**
   - `DeviceTokenRepository` - CRUD for device tokens
   - `NotificationPreferencesRepository` - CRUD with upsert for preferences

3. **Application Service - NotificationService:**
   - `RegisterDevice(userID, deviceToken, platform)` - Register push token
   - `UnregisterDevice(userID, deviceToken)` - Remove push token
   - `SendCriticalAlert(userID, appName, storeDomain, oldState, newState)` - Risk change alert
   - `SendDailySummary(userID, appName, snapshot)` - Daily metrics summary
   - `GetPreferences(userID)` - Get notification settings
   - `UpdatePreferences(prefs)` - Update notification settings

4. **Interfaces:**
   - `PushNotificationProvider` - Interface for FCM/APNs (mockable)

5. **Infrastructure Layer:**
   - `PostgresDeviceTokenRepository` implementation
   - `PostgresNotificationPreferencesRepository` implementation

6. **Migrations:**
   - `000008_create_device_tokens_table` - Device tokens with platform
   - `000009_create_notification_preferences_table` - User notification settings

7. **Behavior:**
   - Respects user preferences before sending notifications
   - Handles device token transfer between users
   - Creates default preferences on first device registration
   - Sends to all registered devices for a user

**Tests:** 15 new tests (total: 109 top-level, 128 with subtests)

---

## [2026-02-27] SlackNotificationProvider Implementation

**Commit:** Implement SlackNotificationProvider for Slack webhooks

**Summary:**
Created SlackNotificationProvider for sending notifications to Slack via webhooks, integrated with NotificationService.

**Implemented:**

1. **Infrastructure - SlackNotificationProvider:**
   - `SendSlack(ctx, webhookURL, title, body, color)` - Send Slack webhook message
   - Slack payload with attachments for rich formatting
   - Color constants (danger, warning, success, info)
   - Configurable HTTP client (for testing)

2. **Application Service Updates:**
   - Added `SlackNotifier` interface to NotificationService
   - Added `WithSlackNotifier(notifier)` builder method
   - `SendCriticalAlert` now sends to Slack (danger color) when webhook configured
   - `SendDailySummary` now sends to Slack (info color) when webhook configured
   - Continues sending push notifications even if Slack fails

3. **Tests:**
   - SlackNotificationProvider tests (5 test cases)
   - Slack integration tests in NotificationService (5 test cases)

**Tests:** 10 new tests (total: 112)

---

## [2026-02-27] Marketing Site Implementation

**Commit:** Create Next.js marketing site for LedgerGuard

**Summary:**
Created a public-facing marketing landing page for LedgerGuard using Next.js 14+ with TailwindCSS.

**Implemented:**

1. **Documentation:**
   - `marketing/REQUIREMENTS.md` - Site requirements, copy, and design specs

2. **Next.js Site (`marketing/site/`):**
   - Next.js 14+ with App Router
   - TailwindCSS for styling
   - Inter font from Google Fonts
   - Responsive, mobile-first design

3. **Components:**
   - `Header.tsx` - Fixed navigation with logo and CTA
   - `Hero.tsx` - Main headline, subheadline, dual CTAs
   - `Problem.tsx` - 3 pain point cards
   - `RenewalRate.tsx` - Key metric explanation with visual
   - `RevenueAtRisk.tsx` - Key metric with breakdown visual
   - `AIBrief.tsx` - Pro feature showcase with example brief
   - `Pricing.tsx` - Free vs Pro tier comparison
   - `FinalCTA.tsx` - Conversion-focused closing section
   - `Footer.tsx` - Simple footer with copyright

4. **SEO:**
   - Meta title and description
   - Semantic HTML structure
   - Smooth scroll behavior

**Files Created:**
- `marketing/REQUIREMENTS.md`
- `marketing/site/` - Full Next.js project
- 9 React components

---

## Test Summary

| Package | Tests |
|---------|-------|
| infrastructure/config | 5 |
| infrastructure/external | 12 |
| interfaces/http/handler | 42 |
| interfaces/http/middleware | 11 |
| application/service | 21 |
| domain/service | 16 |
| pkg/crypto | 5 |
| **Total** | **112** |

---

## [2026-05-04] Multi-Platform Responsive Adaptation (frontend-flutter)

**Commits:** 21 incremental commits

**Summary:**
Enabled Android, iOS, and macOS platform support for the `frontend-flutter/` Provider-based prototype, and made all 13 screens responsive across mobile (<600px), tablet (600â900px), and desktop (>900px) breakpoints.

**Implemented:**

1. **Documentation:** PlantUML navigation flow, Excalidraw architecture diagram, developer doc #33
2. **Platform Scaffolding:** Android, iOS, macOS directories via `flutter create`
3. **Responsive Foundation:**
   - `LgBreakpoints` utility with `LgDeviceType` enum and `LgResponsive` widget
   - `LgPage` adaptive padding (12/16/24px)
   - `LgMetricCard` removed forced `Expanded` wrapper
   - `LgMetricGrid` responsive Wrap-based grid (2/3/4 columns)
   - `LgDataTable` horizontal scroll on mobile
4. **Navigation:** Three-tier adaptive nav (BottomNav + More sheet / Drawer / NavigationRail)
5. **Screen Adaptations:** All 13 screens adapted with `LgResponsive`, `LgMetricGrid`, `LayoutBuilder`
6. **Polish:** SafeArea wrappers, adaptive search field, ScrollBehavior for desktop drag

**Key Files:**
- `lib/theme/app_breakpoints.dart` â LgBreakpoints, LgResponsive
- `lib/widgets/lg_metric_grid.dart` â Responsive metric card grid
- `lib/shell/app_shell.dart` â Three-tier navigation
- `docs/developer/33-multi-platform-responsive-adaptation.md`

---

## Related Logs

- **Frontend (Flutter):** See [`frontend/IMPLEMENTATION_LOG.md`](frontend/IMPLEMENTATION_LOG.md)
- **Marketing Site:** See [`marketing/REQUIREMENTS.md`](marketing/REQUIREMENTS.md)

---

## Migration Summary

| Migration | Description | Status |
|-----------|-------------|--------|
| 000001_create_users_table | Users with Firebase UID, role, plan tier | â |
| 000002_create_partner_accounts_table | Partner accounts with encrypted tokens | â |
| 000003_create_apps_table | Tracked Shopify apps | â |
| 000004_create_transactions_table | Immutable transaction ledger | â |
| 000005_create_subscriptions_table | Subscription state with risk tracking | â |
| 000006_create_daily_metrics_snapshot_table | Daily KPI snapshots | â |
| 000007_create_daily_insight_table | AI-generated daily insights (Pro only) | â |
| 000008_create_device_tokens_table | Push notification device tokens | â |
| 000009_create_notification_preferences_table | User notification preferences | â |
| 000010_add_shop_name_to_subscriptions | Add shop_name to subscriptions | â |
| 000011_add_shop_name_and_gross_amount_to_transactions | Add shop_name, gross_amount_cents to transactions | â |

---

## Architecture

```
cmd/server/main.go              â Entry point only
internal/domain/
  âââ entity/                   â User, PartnerAccount, App, Transaction, Subscription, DailyMetricsSnapshot, DailyInsight, DeviceToken, NotificationPreferences
  âââ valueobject/              â Role, PlanTier, IntegrationType, ChargeType, RiskState, BillingInterval, Platform
  âââ repository/               â Interfaces (UserRepo, PartnerAccountRepo, AppRepo, TransactionRepo, SubscriptionRepo, DailyMetricsSnapshotRepo, DailyInsightRepo, DeviceTokenRepo, NotificationPreferencesRepo)
  âââ service/                  â LedgerService, RiskEngine, MetricsEngine
internal/application/
  âââ service/                  â SyncService, AIInsightService, NotificationService
  âââ scheduler/                â SyncScheduler
internal/infrastructure/
  âââ config/                   â YAML + env config loading
  âââ persistence/              â PostgreSQL implementations
  âââ external/                 â Firebase, Shopify OAuth, Shopify Partner Client, SlackNotificationProvider
internal/interfaces/http/
  âââ handler/                  â Health, OAuth, ManualToken, App, Sync
  âââ middleware/               â Auth, Role
  âââ router/                   â Chi router setup
pkg/crypto/                     â AES-256-GCM encryption
migrations/                     â SQL migrations
```

---

## [2026-02-27] KPI Dashboard Upgrade: Time Filtering and Delta Comparison

**Commit:** feat: implement KPI dashboard time filtering and delta comparison

**Summary:**
Implemented Play Store-style analytics with time-based filtering and period-over-period delta comparisons for the executive dashboard.

**Implemented:**

1. **Domain Layer:**
   - `TimeRangePreset` value object (THIS_MONTH, LAST_MONTH, LAST_30_DAYS, LAST_90_DAYS, CUSTOM)
   - `DateRange` helper with factory methods for each preset
   - `PeriodMetrics` entity with current, previous, and delta
   - `MetricsSummary` with all KPI fields and period dates
   - `MetricsDelta` with percentage changes and good/bad semantics

2. **Application Layer:**
   - `MetricsAggregationService` with `GetPeriodMetrics(ctx, appID, start, end)`
   - Aggregates daily snapshots into period summaries
   - Point-in-time metrics: End-of-period snapshot (MRR, risk counts)
   - Cumulative metrics: Sum across period (revenue totals)
   - Delta calculation with divide-by-zero protection

3. **Interfaces Layer:**
   - `GetMetricsByPeriod` handler with start/end query params
   - Route: `GET /api/v1/apps/{appID}/metrics`
   - Backward compatible with existing `/metrics/latest` endpoint

4. **Delta Semantics:**
   - Higher is good: Renewal Success Rate, Active MRR, Usage Revenue
   - Lower is good: Revenue at Risk, Churn Count
   - Colors: Green for good change, Red for bad change

5. **API Response Structure:**
   ```json
   {
     "period": { "start": "2024-02-01", "end": "2024-02-27" },
     "current": { ... },
     "previous": { ... },
     "delta": {
       "active_mrr_percent": 5.93,
       "revenue_at_risk_percent": -8.5,
       "renewal_success_rate_percent": 2.1
     }
   }
   ```

**Tests:** 5 new tests in MetricsAggregationService (total backend: 117)

---

## [2026-02-27] Live FetchTransactions from Shopify Partner API

**Commit:** feat: implement live FetchTransactions from Shopify Partner API

**Summary:**
Implemented live transaction fetching from Shopify Partner API with GraphQL pagination, replacing the mock fetcher.

**Implemented:**

1. **Infrastructure Layer - ShopifyPartnerClient:**
   - `FetchTransactions(ctx, accessToken, appID, from, to)` method
   - GraphQL query with pagination (100 per page)
   - Supported transaction types (Shopify Partner API only supports these):
     - AppSubscriptionSale â RECURRING
     - AppUsageSale â RECURRING
     - AppOneTimeSale â ONE_TIME
   - NOTE: AppCredit, ServiceSale, ReferralTransaction are NOT supported in transactions query
   - Context-based organization ID passing via `WithOrganizationID`
   - Amount parsing from decimal strings to cents

2. **Application Layer - SyncService:**
   - Updated to pass organization ID via context
   - Uses `external.WithOrganizationID(ctx, partnerAccount.PartnerID)`

3. **Main Integration:**
   - Wired `ShopifyPartnerClient` as `TransactionFetcher` in main.go
   - Configured ledger service with snapshot repository: `ledgerService.WithSnapshotRepository(snapshotRepo)`
   - This enables daily snapshots to be saved after each sync

4. **Debug Logging:**
   - Added token verification error logging to auth middleware
   - Added metrics fetch error logging to metrics handler

5. **Tests:**
   - `TestFetchTransactions_Success` - Basic transaction fetching
   - `TestFetchTransactions_Pagination` - Multi-page fetching
   - `TestFetchTransactions_NoOrganizationID` - Error handling
   - `TestFetchTransactions_GraphQLError` - GraphQL error handling
   - `TestFetchTransactions_HTTPError` - HTTP error handling
   - `TestFetchTransactions_EmptyTransactions` - Empty result handling
   - Fixed `TestFetchApps_Success` to match new implementation

**Database Notes:**
- `daily_metrics_snapshot` table requires columns: `total_revenue_cents`, `total_subscriptions`, `updated_at`
- If table exists without these columns, run ALTER TABLE to add them

**Tests:** 6 new tests (total backend: 123)

---

## [2026-02-27] Shop Name, Gross Amount, and Period-Based Usage Revenue

**Commit:** feat: add shop name, gross amount, and fix period-based usage revenue

**Summary:**
Added shop name and gross amount fields to transactions, fixed charge type inference using __typename, and fixed usage revenue to be calculated per period from transactions instead of cumulative snapshots.

**Implemented:**

1. **Transaction Entity Updates:**
   - Added `ShopName` field - Store display name from Shopify
   - Added `GrossAmountCents` field - Subscription price (what customer pays)
   - Renamed `AmountCents` to `NetAmountCents` - Revenue after Shopify's cut
   - Updated `NewTransaction` factory with new fields

2. **Subscription Entity Updates:**
   - Added `ShopName` field for store display name

3. **ShopifyPartnerClient Updates:**
   - Added `__typename` to GraphQL query for proper type identification
   - Fixed `inferChargeType` to use typename:
     - `AppSubscriptionSale` â RECURRING
     - `AppUsageSale` â USAGE
     - `AppOneTimeSale` â ONE_TIME
     - `AppCredit` â REFUND
   - Added `shop { name }` to GraphQL query
   - Added `grossAmount { amount currencyCode }` to query
   - New `parseAmounts` function returns both gross and net amounts

4. **Transaction Repository Updates:**
   - Updated INSERT/UPDATE queries for new fields
   - Added `charge_type = EXCLUDED.charge_type` to ON CONFLICT clause
   - Fixed SELECT queries to handle nullable shop_name and gross_amount_cents

5. **Subscription Repository Updates:**
   - Added shop_name to INSERT/SELECT queries

6. **MetricsAggregationService Refactor:**
   - Added `TransactionRepository` dependency
   - Added `MetricsEngine` dependency
   - `GetPeriodMetrics` now fetches transactions for specific date range
   - Usage and total revenue calculated from transactions (not snapshots)
   - Point-in-time metrics (MRR, risk states) still from snapshots
   - **Fix:** Usage revenue now varies by time filter (was same for all periods)

7. **Frontend Fixes:**
   - Fixed `subscription_tile.dart` index out of range errors
   - Added defensive string handling in `_getInitials` and `_formatDisplayName`

8. **Migrations:**
   - `000010_add_shop_name_to_subscriptions` - Add shop_name column
   - `000011_add_shop_name_and_gross_amount_to_transactions` - Add shop_name, gross_amount_cents columns

**Tests:** All tests passing (124 backend)

---

## [2026-02-27] Revenue API Implementation

**Commit:** feat: implement Revenue API with REST and GraphQL endpoints

**Summary:**
Implemented external Revenue API for Shopify app developers to query subscription payment status and usage billing status via REST and GraphQL endpoints. Uses CQRS pattern with a dedicated read model built from the ledger.

**Implemented:**

1. **Database Migrations (4 tables):**
   - `000012_create_api_keys_table` - API keys with SHA-256 hash storage
   - `000013_create_api_subscription_status_table` - CQRS read model for subscriptions
   - `000014_create_api_usage_status_table` - Usage billing status
   - `000015_create_api_audit_log_table` - Request audit logging

2. **Domain Layer (`internal/revenue_api/domain/`):**
   - **Entities:**
     - `APIKey` - API key with NewAPIKey(), HashKey() using SHA-256
     - `SubscriptionStatus` - Read model with risk state, payment status
     - `UsageStatus` - Usage billing with parent subscription reference
     - `AuditLog` - Request audit entry
   - **Repository Interfaces:**
     - `APIKeyRepository` - CRUD with FindByKeyHash
     - `SubscriptionStatusRepository` - Read model queries
     - `UsageStatusRepository` - Usage queries
     - `AuditLogRepository` - Async audit logging

3. **Infrastructure Layer (`internal/revenue_api/infrastructure/persistence/`):**
   - PostgreSQL implementations for all repositories
   - Async audit logging with background goroutine

4. **Application Layer (`internal/revenue_api/application/service/`):**
   - `APIKeyService` - Create, List, Revoke, ValidateKey
   - `SubscriptionStatusService` - GetByShopifyGID, GetByDomain, GetByShopifyGIDs
   - `UsageStatusService` - GetByShopifyGID, GetByShopifyGIDs
   - `RevenueReadModelBuilder` - Rebuilds read model from ledger

5. **HTTP Layer (`internal/revenue_api/interfaces/http/`):**
   - **Middleware:**
     - `APIKeyAuth` - X-API-Key header validation
     - `RateLimiter` - In-memory token bucket (Redis interface ready)
     - `AuditLogger` - Async request logging
   - **Handlers:**
     - `APIKeyHandler` - POST/GET/DELETE /api-keys
     - `SubscriptionStatusHandler` - REST endpoints
     - `UsageStatusHandler` - REST endpoints

6. **GraphQL Layer (`internal/revenue_api/interfaces/graphql/`):**
   - **Schema (`schema.graphql`):**
     ```graphql
     type Query {
       subscription(shopifyGid: ID!): SubscriptionStatus
       subscriptionByDomain(domain: String!): SubscriptionStatus
       subscriptions(shopifyGids: [ID!]!): SubscriptionBatchResult!
       usage(shopifyGid: ID!): UsageStatus
       usages(shopifyGids: [ID!]!): UsageBatchResult!
     }
     ```
   - `gqlgen.yml` - gqlgen configuration
   - `resolver.go` - Root resolver with enums
   - `schema.resolvers.go` - Query resolvers
   - `handler.go` - HTTP handler for /graphql

7. **Router (`internal/revenue_api/interfaces/http/router/router.go`):**
   - Separate router for Revenue API
   - API key management routes (Firebase auth)
   - Public API routes (API key auth)

8. **API Endpoints:**
   - **API Key Management (requires Firebase auth):**
     - `POST /v1/api-keys` - Create new API key
     - `GET /v1/api-keys` - List user's API keys
     - `DELETE /v1/api-keys/{keyID}` - Revoke API key
   - **REST Endpoints (requires API key):**
     - `GET /v1/subscriptions/{shopify_gid}` - Get subscription by GID
     - `GET /v1/subscriptions/status?domain={domain}` - Get subscription by domain
     - `POST /v1/subscriptions/batch` - Batch lookup (max 100)
     - `GET /v1/usages/{shopify_gid}` - Get usage by GID
     - `POST /v1/usages/batch` - Batch lookup (max 100)
   - **GraphQL Endpoint (requires API key):**
     - `POST /v1/graphql` - GraphQL queries

9. **Security Features:**
   - API keys hashed with SHA-256 (raw key never stored)
   - Tenant isolation (users can only access their own apps)
   - Rate limiting per API key (default: 60 requests/minute)
   - Request audit logging

10. **CQRS Pattern:**
    - Read model separate from write ledger
    - `RevenueReadModelBuilder` rebuilds from transactions
    - Eventually consistent (rebuilt on sync)

**Files Created:**
- 4 migrations
- 4 domain entities
- 4 repository interfaces
- 4 PostgreSQL repositories
- 4 application services
- 3 HTTP middleware
- 3 HTTP handlers
- 4 GraphQL files
- 1 router

**Tests:** Pending (Task #10)

---

## [2026-02-27] Revenue API Documentation Site

**Commits:** `33686f6`, `bc4f61e`, `d1b8189`, `100f3ef`, `200af3c`

**Summary:**
Created comprehensive API documentation for clients using two platforms: Mintlify (hosted) and custom Next.js (self-hosted).

**Implemented:**

1. **Mintlify Documentation (`docs/api/`):**
   - `mint.json` - Mintlify configuration with branding
   - `openapi.yaml` - OpenAPI 3.1 specification
   - MDX pages for all endpoints and concepts
   - Endpoint pages: subscriptions (single, batch, by-domain), usage (single, batch)
   - GraphQL documentation pages

2. **Custom Next.js Documentation (`docs/site/`):**
   - Next.js 14 with App Router
   - TailwindCSS for styling
   - Dark/light mode toggle
   - Responsive sidebar navigation
   - Code blocks with copy button and language tabs
   - Components: Header, Sidebar, CodeBlock, CodeTabs, Callout, Endpoint

3. **Documentation Pages:**
   - Getting Started: Introduction, Quick Start, Authentication
   - Core Concepts: Subscription Status, Risk States, Usage Billing
   - REST API: Overview, 5 endpoint pages
   - GraphQL: Overview, Schema, Queries, Examples
   - Resources: Error Codes, Rate Limits, Best Practices, Changelog

4. **Deployment:**
   - `DEPLOYMENT.md` - Vercel deployment guide
   - Custom domain setup instructions

**Files Created:**
- Mintlify: 25 files in `docs/api/`
- Custom Next.js: 30+ files in `docs/site/`

---

## [2026-02-28] Subscriptions Page Premium Analytics

**Commit:** feat: upgrade subscriptions page with advanced filtering, sorting, and pagination

**Summary:**
Transformed the basic subscriptions list into a premium SaaS-level reporting interface with server-side filtering, sorting, pagination, and distinct price-based filtering.

**Implemented:**

1. **New Endpoints:**
   - `GET /api/v1/apps/{appID}/subscriptions/summary` - Returns aggregate statistics
   - `GET /api/v1/apps/{appID}/subscriptions/price-stats` - Returns distinct prices with counts

2. **Enhanced List Endpoint:**
   - Multi-select status filter (comma-separated risk states)
   - Price range filter (priceMin, priceMax in cents)
   - Billing interval filter (MONTHLY, ANNUAL)
   - Search filter (shop_name or myshopify_domain)
   - Sort parameters (sortBy, sortOrder)
   - Pagination (page, pageSize)

3. **Domain Layer - Repository:**
   - `SubscriptionFilters` struct with RiskStates, PriceMinCents, PriceMaxCents, BillingInterval, SearchTerm, SortBy, SortOrder, Page, PageSize
   - `SubscriptionPage` struct with Subscriptions, Total, Page, PageSize, TotalPages
   - `SubscriptionSummary` struct with ActiveCount, AtRiskCount, ChurnedCount, AvgPriceCents, TotalCount
   - `PriceStats` struct with MinCents, MaxCents, AvgCents, Prices (distinct prices with counts)
   - `PricePoint` struct with PriceCents and Count

4. **Infrastructure Layer - Persistence:**
   - `FindWithFilters(ctx, appID, filters)` - Dynamic SQL with WHERE conditions
   - `GetSummary(ctx, appID)` - Aggregate statistics query
   - `GetPriceStats(ctx, appID)` - Distinct prices with counts, sorted ascending

5. **Handler:**
   - `Summary()` - Returns subscription statistics
   - `PriceStats()` - Returns distinct prices with counts for filter dropdown
   - Enhanced `List()` with all new query parameters
   - Legacy support for `risk_state` and `limit/offset` params

6. **Database Indexes:**
   - `idx_subscriptions_filters` - Composite index on (app_id, risk_state, base_price_cents, billing_interval)
   - `idx_subscriptions_search` - Index on (app_id, lower(shop_name), lower(myshopify_domain))

**API Response Examples:**

Summary endpoint:
```json
{
  "activeCount": 847,
  "atRiskCount": 23,
  "churnedCount": 12,
  "avgPriceCents": 4999,
  "totalCount": 882
}
```

Price stats endpoint:
```json
{
  "minCents": 499,
  "maxCents": 40499,
  "avgCents": 4389,
  "prices": [
    { "priceCents": 499, "count": 281 },
    { "priceCents": 1283, "count": 1 },
    { "priceCents": 4999, "count": 156 }
  ]
}
```

**Files Modified:**
- `internal/domain/repository/subscription_repository.go` - Added filter types, PriceStats, PricePoint
- `internal/infrastructure/persistence/subscription_repository.go` - Implemented FindWithFilters, GetSummary, GetPriceStats
- `internal/interfaces/http/handler/subscription.go` - Added Summary, PriceStats handlers
- `internal/interfaces/http/router/router.go` - Added new routes
- `migrations/000016_add_subscription_filter_indexes` - New indexes

**Tests:** Updated subscription handler tests

---

## [2026-03-01] Revenue Share Tier Tracking (Phase 1)

**Commit:** feat: add revenue share tier tracking with fee breakdown

**Summary:**
Implemented accurate Shopify revenue share tier tracking based on Shopify Partner API documentation. Revenue share is NOT always 20% - it varies by tier (0%, 15%, or 20%). Processing fee of 2.9% always applies. Tax is calculated on Shopify's fees, not gross revenue.

**Key Features:**
- 4 revenue share tiers: DEFAULT_20 (20%), SMALL_DEV_0 (0%), SMALL_DEV_15 (15%), LARGE_DEV_15 (15%)
- Fee breakdown calculation: gross â revenue share â processing fee (2.9%) â tax on fees â net
- Fee verification service to compare expected vs actual fees from Shopify
- Tier savings comparison (how much saved vs default 20%)

**Backend Files Created:**
- `internal/domain/valueobject/revenue_share_tier.go` - RevenueShareTier value object with 4 tiers, FeeBreakdown struct, calculation methods
- `internal/domain/valueobject/revenue_share_tier_test.go` - Unit tests
- `internal/domain/service/fee_verification_service.go` - Service for verifying fees and calculating summaries
- `internal/domain/service/fee_verification_service_test.go` - Unit tests
- `internal/interfaces/http/handler/fee_handler.go` - HTTP handlers for fee endpoints
- `migrations/000017_add_revenue_share_tier.up.sql` - Database migration
- `migrations/000017_add_revenue_share_tier.down.sql` - Rollback migration

**Backend Files Modified:**
- `internal/domain/entity/app.go` - Added RevenueShareTier field, SetRevenueShareTier method
- `internal/domain/entity/transaction.go` - Added fee breakdown fields (ShopifyFeeCents, ProcessingFeeCents, TaxOnFeesCents)
- `internal/infrastructure/persistence/app_repository.go` - Updated queries for tier field
- `internal/infrastructure/persistence/transaction_repository.go` - Updated queries for fee breakdown
- `internal/interfaces/http/handler/app.go` - Added UpdateAppTier handler
- `internal/interfaces/http/router/router.go` - Added routes for tier and fee endpoints

**New API Endpoints:**
- `PATCH /api/v1/apps/{appID}/tier` - Update app's revenue share tier
- `GET /api/v1/apps/{appID}/fees/summary` - Get fee summary with savings
- `GET /api/v1/apps/{appID}/fees/breakdown` - Get fee breakdown for amount

**Database Changes:**
```sql
ALTER TABLE apps ADD COLUMN revenue_share_tier VARCHAR(20) DEFAULT 'DEFAULT_20';
ALTER TABLE apps ADD COLUMN updated_at TIMESTAMPTZ DEFAULT NOW();
ALTER TABLE transactions ADD COLUMN gross_amount_cents BIGINT;
ALTER TABLE transactions ADD COLUMN shopify_fee_cents BIGINT;
ALTER TABLE transactions ADD COLUMN processing_fee_cents BIGINT;
ALTER TABLE transactions ADD COLUMN tax_on_fees_cents BIGINT;
ALTER TABLE transactions ADD COLUMN net_amount_cents BIGINT;
```

**Tests:** All backend tests pass

---

## [2026-03-01] KPI Metrics Visualization Component

**Commit:** feat(marketing): add KPI metrics visualization component

**Summary:**
Created interactive KPI metrics guide component for the marketing site, showing how LedgerGuard calculates and presents revenue KPIs for Shopify app developers.

**Implemented:**

1. **KPI Cards (6 metrics):**
   - Active MRR - MRR from SAFE subscriptions only
   - Revenue at Risk - MRR from ONE_CYCLE_MISSED + TWO_CYCLES_MISSED subscriptions
   - Renewal Success Rate - (Safe Count / Total) Ã 100
   - Usage Revenue - SUM where ChargeType = USAGE
   - Total Revenue - RECURRING + USAGE + ONE_TIME - REFUNDS
   - Churned Revenue - MRR from CHURNED subscriptions

2. **View Modes:**
   - **Overview** - Formula display + risk timeline + risk distribution
   - **Detail** - Data flow animation + subscription list with MRR highlighting
   - **Comparison** - Period-over-period delta with semantic coloring

3. **Visualizations:**
   - Risk Classification Timeline (30/60/90 day thresholds with animated cursor)
   - Risk Distribution Bar Chart (Safe, At Risk, Critical, Churned)
   - Data Flow Animation (Partner API â Ledger Rebuild â Metrics Engine â Dashboard)
   - Subscription List with risk state filtering and MRR display
   - Period Comparison with delta calculation and good/bad semantics

4. **Delta Semantics:**
   - Higher is good: Active MRR, Renewal Rate, Usage Revenue, Total Revenue (green â)
   - Lower is good: Revenue at Risk, Churned Revenue (green â)

5. **Animation Features:**
   - Continuous animation loop with progress tracking
   - Risk state highlighting based on selected KPI
   - Formula reveal animations
   - Data flow step highlighting

**Files Created:**
- `marketing/site/components/KPIMetricsGuide.tsx` - Main component (1264 lines)
- `marketing/site/app/kpi-guide/page.tsx` - Page route

**Page URL:** http://localhost:3000/kpi-guide

**Related Prompt Document:** `docs/prompts/kpi-metrics-visualization.md`

---

## [2026-03-01] Earnings Timeline Tracking (Phase 2)

**Commit:** feat: add earnings timeline with pending/available status tracking

**Summary:**
Implemented Shopify earnings availability tracking. Shopify holds payments for a "cool-down" period before making them available for payout. This feature tracks when earnings become PENDING â AVAILABLE â PAID_OUT.

**Key Features:**
- Earnings availability calculation based on Shopify rules:
  - RECURRING charges: 7-37 days (depending on transaction date in billing cycle)
  - ONE_TIME charges: 7 days
- Earnings status tracking: PENDING, AVAILABLE, PAID_OUT
- API endpoint for earnings status summary
- Dashboard widget showing pending vs available earnings

**Backend Files Created:**
- `internal/domain/service/earnings_calculator.go` - EarningsCalculator with:
  - `CalculateAvailableDate(chargeType, createdDate)` - Calculates availability date
  - `DetermineEarningsStatus(availableDate, now)` - Returns PENDING/AVAILABLE status
  - `ProcessTransaction(tx, createdDate, now)` - Sets earnings fields on transaction
  - `ProcessTransactions(txs, now)` - Batch processing
  - `SummarizeEarnings(txs)` - Aggregates by status
- `internal/domain/service/earnings_calculator_test.go` - TDD unit tests
- `migrations/000018_add_earnings_tracking.up.sql` - Add earnings fields to transactions
- `migrations/000018_add_earnings_tracking.down.sql` - Rollback migration

**Backend Files Modified:**
- `internal/domain/entity/transaction.go` - Added EarningsStatus type, CreatedDate, AvailableDate, EarningsStatus fields
- `internal/domain/repository/transaction_repository.go` - Added EarningsSummary, EarningsByDate structs, GetEarningsSummary, GetPendingByAvailableDate, GetUpcomingAvailability methods
- `internal/infrastructure/persistence/transaction_repository.go` - Implemented new repository methods with SQL queries
- `internal/application/service/revenue_metrics_service.go` - Added GetEarningsStatus method
- `internal/application/service/sync_service.go` - Integrated EarningsCalculator before storing transactions (critical fix for constraint violation)
- `internal/interfaces/http/handler/revenue_handler.go` - Added GetEarningsStatus handler
- `internal/interfaces/http/router/router.go` - Added route for earnings/status endpoint

**New API Endpoint:**
- `GET /api/v1/apps/{appID}/earnings/status` - Returns earnings summary
  ```json
  {
    "total_pending_cents": 12500,
    "total_available_cents": 45000,
    "total_paid_out_cents": 120000,
    "pending_by_date": [
      { "date": "2026-03-08", "amount_cents": 5000 },
      { "date": "2026-03-15", "amount_cents": 7500 }
    ],
    "upcoming_availability": [
      { "date": "2026-03-08", "amount_cents": 5000 }
    ]
  }
  ```

**Database Changes:**
```sql
ALTER TABLE transactions ADD COLUMN created_date TIMESTAMPTZ;
ALTER TABLE transactions ADD COLUMN available_date TIMESTAMPTZ;
ALTER TABLE transactions ADD COLUMN earnings_status VARCHAR(20) DEFAULT 'PENDING';
ALTER TABLE transactions ADD CONSTRAINT transactions_earnings_status_check
  CHECK (earnings_status IN ('PENDING', 'AVAILABLE', 'PAID_OUT'));
CREATE INDEX idx_transactions_earnings ON transactions(app_id, earnings_status, available_date);
```

**Configuration Change:**
- Changed history sync window from 12 months to 3 months (sync_service.go and ledger_service.go)

**Tests:** All backend tests pass

---


---

## [2026-03-01] Phase 1: Data Integrity Fixes

**Commit:** Phase 1 comprehensive review fixes

**Summary:**
Implemented Phase 1 fixes from comprehensive app review, focusing on data integrity issues.

**Changes:**

### 1. Risk Classification Logic (P0-1)
- Added SubscriptionStatus value object with ACTIVE, CANCELLED, FROZEN, EXPIRED, PENDING states
- Updated RiskEngine to check subscription status before days-based classification:
  - CANCELLED/EXPIRED â CHURNED (terminal states)
  - FROZEN â ONE_CYCLE_MISSED (payment failure)
  - PENDING â SAFE (not yet active)
  - ACTIVE â Check days past due
- Added 10+ new boundary tests (exactly 30/31/60/61/90/91 days)
- Added status-specific tests (CANCELLED ignores timing, FROZEN overrides days)

**Files:**
- `internal/domain/valueobject/subscription_status.go` (new)
- `internal/domain/service/risk_engine.go` (updated)
- `internal/domain/service/risk_engine_test.go` (updated)

### 2. MRR Annual Normalization (P0-3)
- Verified already implemented in `Subscription.MRRCents()` method
- Annual subscriptions correctly divide by 12

### 3. GraphQL Query Fields (P0-7)
- Added shop.id, shop.plan.displayName to transaction query
- Added appSubscription fields: id, name, status, currentPeriodEnd, lineItems.plan.pricingDetails
- Added appUsageRecord fields: id, description
- Updated transactionNode struct with new fields
- Updated Transaction entity with new fields:
  - ShopifyShopGID, ShopPlan (shop details)
  - SubscriptionGID, SubscriptionStatus, SubscriptionPeriodEnd, BillingInterval (subscription reference)
- Updated transaction repository (Upsert, UpsertBatch, FindByAppID, FindByShopifyGID, FindByDomain)

**Files:**
- `internal/infrastructure/external/shopify_partner_client.go` (updated)
- `internal/domain/entity/transaction.go` (updated)
- `internal/infrastructure/persistence/transaction_repository.go` (updated)
- `migrations/000020_add_transaction_subscription_details.up.sql` (new)
- `migrations/000020_add_transaction_subscription_details.down.sql` (new)

### 4. Critical Domain Service Tests (P0-6)
- Added boundary tests for risk classification thresholds
- Added status-override tests
- Verified existing test coverage for metrics engine and ledger service

**Test Count:** 55+ domain service tests passing

---

## [2026-03-01] Phase 3: Real-time Capabilities - Webhook Integration

**Commit:** feat: implement webhook integration for real-time subscription updates

**Summary:**
Implemented Phase 3 Task #1 - Webhook Integration (P1-8). Added support for Shopify webhooks to receive real-time updates for subscription status changes, app uninstalls, and billing failures. This enables immediate risk state updates instead of waiting for the next sync.

**Implemented:**

### 1. Subscription Event Entity
- Created `SubscriptionEvent` entity for tracking lifecycle events
- Fields: ID, SubscriptionID, FromStatus/ToStatus, FromRiskState/ToRiskState, EventType, Reason, OccurredAt, CreatedAt
- Helper methods: `IsChurnEvent()`, `IsVoluntaryChurn()`, `IsInvoluntaryChurn()`, `IsReactivationEvent()`

### 2. Webhook Service
- HMAC signature validation for webhook security
- Event processing for three webhook types:
  - `app_subscriptions/update` - Status changes (ACTIVE, CANCELLED, FROZEN, EXPIRED)
  - `app/uninstalled` - App uninstallation (soft delete subscription)
  - `subscription_billing_attempts/failure` - Payment failures (escalate risk state)
- Risk state escalation: SAFE â ONE_CYCLE_MISSED â TWO_CYCLES_MISSED â CHURNED
- Lifecycle event recording for audit trail

### 3. Webhook Handler
- HTTP handler for `/webhooks/shopify/*` routes
- Extracts headers: X-Shopify-Topic, X-Shopify-Shop-Domain, X-Shopify-Hmac-Sha256
- Returns 200 OK even on processing errors (prevents Shopify retries)
- Separate endpoints for each webhook type

### 4. Repository Layer
- `SubscriptionEventRepository` interface
- PostgreSQL implementation with queries:
  - FindBySubscriptionID, FindByAppID, FindChurnEvents, CountByEventType
- Added `FindAllByPartnerAppID` to AppRepository for webhook lookups

### 5. Database Migration
- Migration 000023: subscription_events table
- Indexes for subscription_id, event_type+occurred_at, churn events

### 6. Value Object Updates
- Added `ParseRiskState()` function for database deserialization

**Files Created:**
- `internal/domain/entity/subscription_event.go`
- `internal/application/service/webhook_service.go`
- `internal/interfaces/http/handler/webhook.go`
- `internal/domain/repository/subscription_event_repository.go`
- `internal/infrastructure/persistence/subscription_event_repository.go`
- `migrations/000023_create_subscription_events_table.up.sql`
- `migrations/000023_create_subscription_events_table.down.sql`

**Files Updated:**
- `internal/domain/repository/app_repository.go` - Added FindAllByPartnerAppID
- `internal/infrastructure/persistence/app_repository.go` - Implemented FindAllByPartnerAppID
- `internal/domain/valueobject/risk_state.go` - Added ParseRiskState
- `internal/interfaces/http/router/router.go` - Added webhook routes
- `DATABASE_SCHEMA.md` - Documented subscription_events table
- Test mocks updated for new interface method

---

## [2026-03-01] Phase 4: Architecture & Documentation

**Commit:** docs: update ER diagrams, sequence diagrams, and API documentation

**Summary:**
Completed Phase 4 - Architecture documentation updates. Updated all PlantUML diagrams to match current implementation and extended OpenAPI specification with webhook endpoints.

**Implemented:**

### 1. ER Diagram Updates (P1-10)
Updated `docs/ER_current.puml` to match actual database schema:
- Added `subscription_events` table (Phase 3 addition)
- Added `user_preferences` table (migration 000019)
- Added `api_subscription_status` table (CQRS read model)
- Added `api_usage_status` table (CQRS read model)
- Added `api_audit_log` table
- Updated `subscriptions` with `shopify_shop_gid`, `deleted_at` columns
- Updated `transactions` with shop and subscription reference columns
- Added all relationships and index documentation

### 2. Manual Charge Handling Verification (P1-11)
Verified correct implementation:
- `ChargeTypeOneTime` defined in `charge_type.go`
- ONE_TIME charges excluded from MRR (only RECURRING creates subscriptions)
- ONE_TIME charges included in total revenue (`metrics_engine.go:58`)
- Test coverage in `ledger_service_test.go`, `metrics_engine_test.go`

### 3. Sequence Diagrams Updates (P2-17)
Added missing flows to `docs/SEQUENCE_current.puml`:
- **Webhook Processing Flow** (section 10): subscription updates, app uninstalls, billing failures
- **AI Daily Brief Generation Flow** (section 11): scheduled generation and on-demand retrieval
- **Revenue API Flow** (section 12): external API access with authentication and rate limiting

### 4. API Documentation Updates (P2-16)
Extended `docs/api/openapi.yaml`:
- Added Webhooks tag and documentation
- Added `/webhooks/shopify` endpoint (generic handler)
- Added `/webhooks/shopify/subscriptions` endpoint
- Added `/webhooks/shopify/uninstalled` endpoint
- Added `/webhooks/shopify/billing-failure` endpoint
- Added webhook payload schemas: `SubscriptionUpdatePayload`, `AppUninstalledPayload`, `BillingFailurePayload`

**Files Updated:**
- `docs/ER_current.puml` - Complete schema with all 14 tables
- `docs/SEQUENCE_current.puml` - Added 3 new sequence diagrams
- `docs/api/openapi.yaml` - Added webhook endpoint documentation


---

## [2026-03-01] App Install Count Feature

**Commit:** feat: add app install count via Partner API events

**Summary:**
Implemented app install count tracking by querying Shopify Partner API events with RELATIONSHIP_INSTALLED and RELATIONSHIP_UNINSTALLED types. This enables showing actual install counts in the frontend app profile instead of 0.

**Implemented:**

### 1. Backend Changes

**Entity Updates:**
- Added `InstallCount` field to `App` entity

**Database Migration:**
- `migrations/000027_add_install_count_to_apps.up.sql` - Adds `install_count` column
- `migrations/000027_add_install_count_to_apps.down.sql` - Rollback migration

**Repository Updates:**
- Updated all `PostgresAppRepository` queries to include `install_count` field
- Updated Create, FindByID, FindByPartnerAccountID, FindByPartnerAppID, Update, FindAllByPartnerAppID

**Shopify Partner Client:**
- Added `FetchInstallCount(ctx, organizationID, accessToken, partnerAppID)` method
- Uses GraphQL query with `RELATIONSHIP_INSTALLED` and `RELATIONSHIP_UNINSTALLED` event types
- Handles pagination to count all events
- Returns net installs (installed - uninstalled)

**New API Endpoints:**
- `GET /api/v1/apps/{appID}/install-count` - Returns current install count
- `POST /api/v1/apps/{appID}/refresh-install-count` - Refreshes install count from Partner API

**Handler Updates:**
- Updated `ListApps` to include `install_count` in response
- Added `GetInstallCount` handler
- Added `RefreshInstallCount` handler

### 2. Internal Key Authentication

**New Middleware:**
- Added `InternalKeyMiddleware` in `auth.go` for service-to-service authentication
- Validates `X-Internal-Key` header against configured key

**Configuration:**
- Added `InternalKey` to `ServerConfig`
- Environment variable: `INTERNAL_KEY`

**Internal Routes:**
- `POST /api/v1/internal/sync/transactions` - Trigger transaction sync (internal only)
- `POST /api/v1/internal/sync/transactions/{appID}` - Sync specific app (internal only)

**Files Created:**
- `migrations/000027_add_install_count_to_apps.up.sql`
- `migrations/000027_add_install_count_to_apps.down.sql`

**Files Updated:**
- `internal/domain/entity/app.go` - Added InstallCount field
- `internal/infrastructure/persistence/app_repository.go` - All queries updated
- `internal/infrastructure/external/shopify_partner_client.go` - Added FetchInstallCount
- `internal/interfaces/http/handler/app.go` - Added handlers, updated PartnerClient interface
- `internal/interfaces/http/handler/app_test.go` - Updated mock for new interface
- `internal/interfaces/http/middleware/auth.go` - Added InternalKeyMiddleware
- `internal/interfaces/http/router/router.go` - Added routes
- `internal/infrastructure/config/config.go` - Added InternalKey config
- `cmd/server/main.go` - Initialize internal key middleware

---

## [2026-03-02] Notification Engine Wiring

**Commit:** feat: complete notification engine wiring with device registration and daily summary scheduler

**Summary:**
Completed the notification engine implementation by wiring all existing services together. The notification system was already implemented (NotificationService, DeviceToken entity, Firebase Messaging) but not connected. This work adds the HTTP endpoints, automatic triggers, and scheduled notifications.

**Implemented:**

### 1. Device Registration Endpoints
- `POST /api/v1/devices` - Register device token for push notifications
- `DELETE /api/v1/devices` - Unregister device token
- Platform validation (ios, android, web)
- Automatic notification preferences creation on first registration

### 2. Firebase Messaging Wiring
- Initialized `FirebaseMessagingService` in main.go
- Wired as `PushNotificationProvider` to `NotificationService`
- Push notifications sent to all user's registered devices

### 3. Automatic Critical Alert Triggers
- WebhookService now sends notifications on risk state changes
- Added `WithNotificationService()` builder method to WebhookService
- Triggers in:
  - `ProcessSubscriptionUpdate()` - When subscription status changes risk state
  - `ProcessAppUninstalled()` - When app is uninstalled (churned)
  - `ProcessBillingFailure()` - When payment fails (escalates risk)
- Resolves UserID: Subscription â App â PartnerAccount â UserID

### 4. Daily Summary Notification Scheduler
- New `NotificationScheduler` with 15-minute check interval
- Queries users with daily summary enabled at current hour (UTC)
- Sends daily summary for each app with latest metrics snapshot
- Graceful shutdown on server stop

### 5. Slack Integration
- Wired `SlackNotificationProvider` to NotificationService
- Notifications sent to Slack webhook if configured in user preferences
- Critical alerts: Red color
- Daily summaries: Blue color

**Files Created:**
- `internal/interfaces/http/handler/device_handler.go` - Device registration endpoints
- `internal/application/scheduler/notification_scheduler.go` - Daily summary scheduler

**Files Updated:**
- `internal/interfaces/http/router/router.go` - Added DeviceHandler config, device routes
- `cmd/server/main.go` - Wired Firebase Messaging, NotificationService, DeviceHandler, NotificationScheduler
- `internal/application/service/webhook_service.go` - Added notification triggers on risk state changes
- `internal/domain/repository/notification_preferences_repository.go` - Added FindUsersWithDailySummaryAtHour method
- `internal/infrastructure/persistence/notification_preferences_repository.go` - Implemented FindUsersWithDailySummaryAtHour
- `internal/application/service/notification_service_test.go` - Updated mock for new interface method

**Architecture:**

```
Webhook Event
     â
WebhookService.ProcessEvent()
     â
[Risk State Changed?] â Yes â sendRiskChangeNotification()
                                    â
                        NotificationService.SendCriticalAlert()
                                    â
                        âââââââââââââ´ââââââââââââ
                        â                       â
              Firebase (FCM/APNs)        Slack Webhook
                        â                       â
              Push Notification          Slack Message
```

```
NotificationScheduler (15-min tick)
     â
[Current Hour = User's Summary Hour?]
     â Yes
FindUsersWithDailySummaryAtHour(hour)
     â
For each User â PartnerAccount â Apps
     â
NotificationService.SendDailySummary()
     â
Push + Slack Notifications
```

**Tests:** All tests passing


---

## [2026-03-02] Per-Partner Shopify API Rate Limiting

**Summary:**
Implemented per-partner rate limiting for outgoing Shopify Partner API calls. Each partner now has their own rate limiter keyed by organization ID, preventing one partner's sync from affecting another's rate limit quota.

**Key Changes:**

### 1. Configuration
- Added `RateLimitRPS` to `ShopifyConfig` (default: 3 requests/second)
- Environment variable: `SHOPIFY_RATE_LIMIT_RPS`
- Configurable per deployment without code changes

### 2. Per-Partner Rate Limiter
- `ShopifyPartnerClient` now maintains a map of rate limiters keyed by organization ID
- Each partner gets their own token bucket limiter
- Limiters are created lazily on first request for a partner
- Thread-safe with RWMutex for concurrent access

### 3. Request Flow
- Organization ID extracted from request context
- Per-partner limiter used if org ID present
- Falls back to global limiter for backward compatibility

**Files Updated:**
- `internal/infrastructure/config/config.go` - Added RateLimitRPS config field with env override
- `internal/infrastructure/external/shopify_partner_client.go` - Added per-partner rate limiter map and WithRequestsPerSecond option
- `cmd/server/main.go` - Wired rate limit config to partner client

**Why Per-Partner:**
Shopify rate limits are per access token (partner level), not per app. If one partner has 5 apps and we used a single global 3 RPS limit, they'd share it unfairly with other partners. Each partner should get their full rate limit quota.

**Tests:** All tests passing

---

## [2026-03-04] Deploy Flutter Frontend to Firebase Hosting

**Commit:** feat: add Firebase Hosting deployment for Flutter web frontend

**Summary:**
Set up Flutter web deployment to Firebase Hosting. Firebase was chosen over Vercel ($0 vs $20/mo for commercial use) and GCP Cloud Run (overkill for static files). The Firebase project `ledgerguard-c7557` was already initialized for Auth.

**Implemented:**

### 1. Production Entry Point
- Updated `frontend/app/lib/main_prod.dart` â added Firebase initialization (was commented out)
- Uses `EnvConfig.prod` pointing to `https://api.ledgerspear.com`

### 2. Web Branding
- `web/index.html` â title changed from "app" to "LedgerGuard", description updated
- `web/manifest.json` â name/short_name set to "LedgerGuard", theme colors updated

### 3. Firebase Hosting Config
- Created `frontend/app/.firebaserc` â maps to project `ledgerguard-c7557`
- Updated `frontend/app/firebase.json` â added `hosting` section with SPA rewrites
- Build output: `build/web/` served as static files

### 4. CI/CD
- `.github/workflows/ci.yml` â added `flutter build web` to frontend-build job
- `.github/workflows/deploy.yml` â added `deploy-frontend` job using `FirebaseExtended/action-hosting-deploy@v0`
- Added `frontend` option to manual dispatch choices

**Files Created:**
- `frontend/app/.firebaserc`

**Files Modified:**
- `frontend/app/lib/main_prod.dart`
- `frontend/app/web/index.html`
- `frontend/app/web/manifest.json`
- `frontend/app/firebase.json`
- `.github/workflows/ci.yml`
- `.github/workflows/deploy.yml`

**Build Verified:** `flutter build web --release -t lib/main_prod.dart` â success

---

## [2026-03-05] Staging Environment End-to-End Setup

**Commit:** fix: staging environment end-to-end connectivity

**Summary:**
Connected the Flutter web frontend (Firebase Hosting) to the Go backend (GCP Cloud Run) for the staging environment. Required fixes across frontend config, backend CORS, Docker builds, database migrations, and Firebase Auth configuration.

**Implemented:**

### 1. Frontend Staging Environment
- Added `Environment.staging` to `EnvConfig` pointing to Cloud Run API (`https://ledgerspear-api-ineifpjrdq-uc.a.run.app`)
- Created `main_staging.dart` entry point for Firebase Hosting builds
- Fixed `apiBaseUrl` getter â staging case was falling through to `localhost` instead of returning the Cloud Run URL

### 2. Backend CORS Fix
- Added `ledgerguard-c7557.web.app` and `ledgerguard-c7557.firebaseapp.com` to `AllowedOrigins` in `router.go`
- Required for Firebase Hosting frontend to call Cloud Run backend

### 3. Docker Build Fix
- Fixed `gcp-deploy.sh` â added `--platform linux/amd64` flag to `docker build`
- Required for Apple Silicon (ARM) Macs building containers for Cloud Run (x86_64)

### 4. Database Migration Fix
- Migration 17 was in a dirty state (partially applied)
- Manually completed the partial migration, then ran migrations 18-27 successfully

### 5. Firebase Auth Configuration
- Enabled Email/Password authentication provider in Firebase Console
- Updated API key restrictions to allow Identity Toolkit API + Token Service API
- Without these, Firebase Auth calls from the frontend returned 403 errors

### 6. Deploy Workflow Update
- Changed Firebase Hosting build from `main_prod.dart` to `main_staging.dart` entry point
- Staging deployment now builds with staging environment config

**Files Created:**
- `frontend/app/lib/main_staging.dart`

**Files Modified:**
- `frontend/app/lib/core/config/env_config.dart` â Added `Environment.staging`, fixed `apiBaseUrl` getter
- `backend/internal/interfaces/http/router/router.go` â Added Firebase Hosting domains to CORS
- `scripts/gcp-deploy.sh` â Added `--platform linux/amd64`
- `.github/workflows/deploy.yml` â Changed build target to `main_staging.dart`

**Key Learnings:**
- Apple Silicon Docker builds must specify `--platform linux/amd64` for Cloud Run
- Firebase API key restrictions must include Identity Toolkit API and Token Service API for auth to work
- Dirty database migrations require manual intervention (set version, complete partial DDL)

---

## [2026-03-07] Excalidraw Architecture Diagrams

**Summary:**
Created 7 Excalidraw diagram files providing hand-drawn-style visual documentation for developer onboarding and architectural reference.

**Diagrams Created:**
| Diagram | Elements | Description |
|---------|----------|-------------|
| `system-architecture.excalidraw` | 33 | C4-style container diagram: Flutter, Go Backend (DDD layers), PostgreSQL, Shopify, Firebase |
| `auth-onboarding-flow.excalidraw` | 56 | Left-to-right sequence: login â auth â onboarding â first sync â dashboard |
| `sync-ledger-rebuild-flow.excalidraw` | 46 | 10-step vertical pipeline: trigger â fetch â rebuild â snapshot |
| `risk-engine-flow.excalidraw` | 52 | Decision tree: status checks â days past due â risk state classification |
| `database-er-diagram.excalidraw` | 62 | ER diagram: 13 tables across 5 tiers with relationship arrows |
| `frontend-screen-flow.excalidraw` | 55 | Navigation map: auth â dashboard â subscriptions/settings/risk |
| `snapshot-backfill-flow.excalidraw` | 58 | Daily upsert + first-sync backfill + timeline visualization |

**Color Scheme:**
- Blue (#4A90D9) = Backend/Go | Green (#27AE60) = Frontend/Flutter
- Orange (#F39C12) = External (Shopify, Firebase) | Purple (#8E44AD) = Database
- Red (#E74C3C) = Risk/danger | Yellow (#F1C40F) = Warning | Gray (#95A5A6) = Infrastructure

**Files Created:**
- `docs/diagrams/system-architecture.excalidraw`
- `docs/diagrams/auth-onboarding-flow.excalidraw`
- `docs/diagrams/sync-ledger-rebuild-flow.excalidraw`
- `docs/diagrams/risk-engine-flow.excalidraw`
- `docs/diagrams/database-er-diagram.excalidraw`
- `docs/diagrams/frontend-screen-flow.excalidraw`
- `docs/diagrams/snapshot-backfill-flow.excalidraw`

---

## [2026-03-07] AI Chat + Internal GraphQL â Full Implementation

**Commits:** 12 commits implementing AI-powered chat assistant

### Commit 1: Documentation Updates
Updated CLAUDE.md, TAD.md, DECISIONS.md, DATABASE_SCHEMA.md, C4.puml, SEQUENCE.puml with AI Chat architecture (GraphQL, SSE, modules, AIClient interface).

### Commit 2: Config + Dependencies
Added `github.com/sashabaranov/go-openai` dependency, `OpenAIConfig` struct (APIKey, Model) with env var overrides.

### Commit 3: Chat GraphQL Schema
Created `internal/chat/graphql/schema.graphql` with types (Subscription, Metrics, StoreHealth, RiskSummary, Earnings, DailySnapshot) and `gqlgen.yml` config.

### Commit 4: gqlgen Generation + Resolvers
Ran `gqlgen generate`, implemented all resolvers in `schema.resolvers.go` delegating to existing domain services (RiskEngine, MetricsEngine) and repositories.

### Commit 5: GraphQL Endpoint + Tests
Created `handler.go` wrapping gqlgen (GET=playground, POST=execute), wired `/graphql` route with auth middleware. 13 resolver unit tests with hand-written mocks.

### Commit 6: Module Framework
Created `Module` interface, `Registry` (Register, ListAllTools, RouteToolCall, BuildSystemPrompt), and core types (ToolDefinition, ToolCall, ToolResult). 7 registry tests.

### Commit 7: Risk Module
First concrete module with 3 tools (get_risk_summary, list_at_risk, get_risk_timeline). Created `GraphQLExecutor` wrapping gqlgen handler with httptest for programmatic execution. 7 tests.

### Commit 8: Remaining 5 Modules
Implemented subscriptions (4 tools), metrics (3), store_health (2), earnings (2), sync (2) = 13 additional tools across 5 modules. Total: 16 tools in 6 modules.

### Commit 9: AIClient Interface + OpenAI
Created provider-agnostic `AIClient` interface, `AIProviderRegistry`, and `OpenAIClient` implementation using go-openai SDK with function calling. 7 tests.

### Commit 10: Chat Handler + SSE
Core orchestration: POST `/api/v1/chat` with SSE streaming (chose SSE over WebSocket for simplicity). Tool call loop (max 5 iterations), state extraction (latest-wins), suggestive replies. 8 handler tests.

### Commit 11: Database Migration
Migration 000028: `ALTER TABLE notification_preferences ADD COLUMN ai_provider VARCHAR(20) DEFAULT 'openai'`.

### Commit 12: Flutter Chat UI
ChatBloc (send, suggestions, clear, streaming events), ChatPage with responsive split-pane (chat + data panel on wide screens), SSE stream parsing, message bubbles with suggestion chips. 5 bloc tests.

**Key Architecture Decisions:**
- SSE streaming over WebSocket (simpler, stateless, works with standard HTTP infrastructure)
- Module plugin architecture with `module__tool_name` naming convention
- Provider-agnostic AIClient interface (OpenAI default, Claude future)
- GraphQL executor via httptest.NewRecorder for programmatic query execution

**Files Created:** ~50 new files across backend `internal/chat/` and frontend `presentation/blocs/chat/`, `widgets/chat/`

**Tests:** 47 new Go tests + 5 Flutter bloc tests

---

## [2026-03-15] Shop Logos on Subscription Pages

**Commit:** feat: add shop logos to subscription list and detail pages

**Summary:**
Added shop brand data (logo, square logo, cover image) fetched from the Shopify Storefront API. Logos display on subscription list tiles and detail pages with letter-initial fallback.

**Implemented:**

1. **Database Migration (000029):** `shops` table with `myshopify_domain` UNIQUE key, logo URLs, country/currency, indexed by domain
2. **Domain Layer:** `entity.Shop` struct, `repository.ShopRepository` interface (Upsert, FindByDomain, FindByDomains)
3. **Persistence Layer:** `PostgresShopRepository` with upsert-on-conflict and batch domain lookup
4. **Storefront Client:** `ShopifyStorefrontClient.FetchBrand()` â public GraphQL API call (no auth, 5s timeout), graceful failure returns empty Shop
5. **Sync Integration:** After ledger rebuild, collects unique domains from subscriptions, fetches brand data only for **new** domains not already in shops table
6. **API Response:** Subscription list, detail, and store health endpoints now include `shop_name`, `shop_logo_url`, and `shop_square_logo_url` fields (batch-fetched via `FindByDomains`)
7. **Flutter Entity:** Added `shopName`, `shopLogoUrl`, and `shopSquareLogoUrl` nullable fields to `Subscription`, plus `displayName` getter (prefers shop name over domain)
8. **Flutter UI:** `SubscriptionTile`, `SubscriptionDetailPage`, and `StoreHealthPage` show `CachedNetworkImage` with letter-initial fallback on error/null. Store name uses `displayName` (real shop name from Storefront API) instead of domain parsing.

**Files Created:**
- `backend/migrations/000029_create_shops_table.{up,down}.sql`
- `backend/internal/domain/entity/shop.go`
- `backend/internal/domain/repository/shop_repository.go`
- `backend/internal/infrastructure/persistence/shop_repository.go`
- `backend/internal/infrastructure/external/shopify_storefront_client.go`

**Files Modified:**
- `backend/internal/application/service/sync_service.go` â ShopBrandFetcher interface + fetchShopBrands method
- `backend/internal/interfaces/http/handler/subscription.go` â shop logo + name enrichment in List/GetByID
- `backend/internal/interfaces/http/handler/store_health.go` â shopRepo + logo/name enrichment in SubscriptionResponse
- `backend/cmd/server/main.go` â wired shopRepo to subscriptionHandler + storeHealthHandler + syncService
- `frontend/app/lib/domain/entities/subscription.dart` â logo URL + shopName fields, displayName getter
- `frontend/app/lib/presentation/widgets/subscription_tile.dart` â CachedNetworkImage avatar
- `frontend/app/lib/presentation/pages/subscription_detail_page.dart` â CachedNetworkImage avatar + displayName
- `frontend/app/lib/presentation/pages/store_health_page.dart` â CachedNetworkImage avatar + displayName
- `frontend/app/pubspec.yaml` â cached_network_image dependency
- `DATABASE_SCHEMA.md` â shops table documentation

---

## [2026-03-18] Razorpay Subscriptions Integration (Test Mode)

**Summary:**
Integrated Razorpay Subscriptions for LedgerSpear B2B SaaS billing (Starter $249/mo, Pro $499/mo). Test mode only â no GST/live mode yet.

**8 Incremental Commits:**
1. Domain value objects: BillingPlan (STARTER/PRO with PriceUSDCents), BillingSubscriptionStatus (6 states), PlanTierStarter
2. BillingSubscription entity with lifecycle methods (Activate, Cancel, Halt, MapToPlanTier)
3. BillingSubscriptionRepository interface + migration 000030
4. PostgresBillingSubscriptionRepository (pgx pool, raw SQL)
5. RazorpayClient HTTP client (Basic Auth, HMAC-SHA256 webhook verification)
6. BillingService application service (CreateCheckout, GetBillingStatus, HandleWebhookEvent)
7. BillingHandler HTTP handlers (POST /checkout, GET /status, POST /webhooks/razorpay)
8. Wiring: RazorpayConfig, router routes, main.go initialization, doc updates

**Key Decisions:**
- BillingSubscription is separate from Shopify Subscription entity
- Razorpay plan IDs stored in config (created via Razorpay dashboard)
- Webhook handler returns 200 always (logs errors) to prevent retries
- Billing routes are optional â server starts fine without Razorpay config

**Files Created:**
- `backend/internal/domain/valueobject/billing_plan.go` + test
- `backend/internal/domain/valueobject/billing_subscription_status.go` + test
- `backend/internal/domain/valueobject/plan_tier_test.go`
- `backend/internal/domain/entity/billing_subscription.go` + test
- `backend/internal/domain/repository/billing_subscription_repository.go`
- `backend/migrations/000030_create_billing_subscriptions_table.up.sql` + down
- `backend/internal/infrastructure/persistence/billing_subscription_repository.go`
- `backend/internal/infrastructure/external/razorpay_client.go` + test
- `backend/internal/application/service/billing_service.go` + test
- `backend/internal/interfaces/http/handler/billing.go` + test

**Files Modified:**
- `backend/internal/domain/valueobject/plan_tier.go` â added PlanTierStarter
- `backend/internal/infrastructure/config/config.go` â added RazorpayConfig
- `backend/internal/interfaces/http/router/router.go` â billing + webhook routes
- `backend/cmd/server/main.go` â wired billing components

---

## [2026-03-24] Shopify App Store Review Scraper

**Summary:**
Added backend infrastructure for scraping Shopify App Store reviews. Includes a new `app_reviews` table, HTML scraper using goquery, REST API endpoints for listing and triggering scrapes, and automatic review scraping during sync when an app has an `app_store_slug` configured.

**Implemented:**

1. **Domain Layer:**
   - `entity.AppReview` â review entity with rating, body, author, location, time_using
   - `repository.AppReviewRepository` â interface: UpsertBatch, FindByAppID, CountByAppID
   - Added `AppStoreSlug` field to `entity.App`

2. **Infrastructure Layer:**
   - `PostgresAppReviewRepository` â Postgres implementation with idempotent upsert
   - `ShopifyAppStoreClient` â HTML scraper using goquery CSS selectors
     - Parses `div[data-merchant-review]` blocks
     - Extracts rating from aria-label, date, body, author (from span title), location, time_using
     - Pagination via `a[rel="next"]` detection
     - 1-second rate limiting between pages
     - SHA-256 dedup key from author+date+body prefix

3. **Application Layer:**
   - `SyncService.WithReviewScraper()` â optional review scraping during sync (2 pages)
   - `ReviewScraper` interface for testability

4. **Interfaces Layer:**
   - `ReviewHandler.List` â `GET /api/v1/apps/{appID}/reviews?page=1&per_page=20`
   - `ReviewHandler.Scrape` â `POST /api/v1/apps/{appID}/reviews/scrape`
   - `AppHandler.UpdateStoreSlug` â `PATCH /api/v1/apps/{appID}/store-slug`

5. **Migrations:**
   - `000031_add_app_store_slug` â adds `app_store_slug TEXT` to apps
   - `000032_create_app_reviews_table` â creates app_reviews with unique constraint on (app_id, source_review_id)

**New Files:**
- `backend/internal/domain/entity/app_review.go`
- `backend/internal/domain/repository/app_review_repository.go`
- `backend/internal/infrastructure/persistence/app_review_repository.go`
- `backend/internal/infrastructure/external/shopify_appstore_client.go`
- `backend/internal/interfaces/http/handler/review.go`
- `backend/migrations/000031_add_app_store_slug.up.sql` + down
- `backend/migrations/000032_create_app_reviews_table.up.sql` + down

**Files Modified:**
- `backend/internal/domain/entity/app.go` â added AppStoreSlug field
- `backend/internal/infrastructure/persistence/app_repository.go` â updated all queries for app_store_slug
- `backend/internal/interfaces/http/handler/app.go` â added UpdateStoreSlug handler, included slug in ListApps
- `backend/internal/application/service/sync_service.go` â added WithReviewScraper, scrapeAndStoreReviews
- `backend/internal/interfaces/http/router/router.go` â registered review + store-slug routes
- `backend/cmd/server/main.go` â wired review handler, repo, and scraper

---

## [2026-04-21] Queue-Based Async Sync System

**Commit:** `38bf1c2` feat: implement queue-based async sync system with Redis

**Summary:**
Replaced the blocking synchronous sync (`POST /api/v1/sync/{appID}`) with an async, queue-based system using Redis queues + PostgreSQL `sync_jobs` table. The old sync endpoints remain untouched â the new queue system runs alongside with zero breakage. Feature-flagged via `QUEUE_ENABLED`.

**Architecture:**
- **Redis queues** (LPUSH/BRPOP): two queues â `lg:sync:queue` (regular) and `lg:sync:queue:full` (full sync)
- **Worker pools**: configurable pool sizes (default: 3 regular, 1 full sync)
- **Distributed locks**: SETNX with 2h TTL, heartbeat every 10min, lock extension every 1h
- **Dual-write progress**: Redis HSET every 2s (fast polling), PostgreSQL every 30s (durable)
- **Recovery service**: startup recovery + periodic 10min check for stuck jobs
- **7 processors**: transaction, snapshot, event, status, store, review, full_sync (orchestrator)
- **Full sync orchestration**: Wave 1 (transaction + event + review in parallel) â Wave 2 (snapshot + status + store after transaction completes)

**New Endpoints:**
| Method | Endpoint | Description |
|--------|----------|-------------|
| POST | `/api/v1/sync/enqueue/{appID}?type=full&priority=normal` | Enqueue sync â 202 with job_id |
| GET | `/api/v1/sync/jobs/{jobID}` | Job status from DB |
| GET | `/api/v1/sync/jobs/{jobID}/progress` | Progress with Redis overlay + children |
| GET | `/api/v1/sync/jobs?app_id={appID}&status=&job_type=&limit=&offset=` | Paginated job history |
| POST | `/api/v1/sync/jobs/{jobID}/cancel` | Cooperative cancellation |

**New Files (29):**
- `backend/internal/infrastructure/queue/client.go` â Redis client factory
- `backend/internal/infrastructure/queue/queue.go` â Enqueue/Dequeue
- `backend/internal/infrastructure/queue/lock.go` â Distributed locks + heartbeats
- `backend/internal/infrastructure/queue/progress.go` â Dual-write progress tracker
- `backend/internal/infrastructure/queue/recovery.go` â Startup + periodic recovery
- `backend/internal/infrastructure/queue/processor.go` â SyncProcessor interface + registry
- `backend/internal/infrastructure/queue/processor_context.go` â Shared preamble
- `backend/internal/infrastructure/queue/worker.go` â WorkerPool
- `backend/internal/infrastructure/queue/processors/transaction_processor.go`
- `backend/internal/infrastructure/queue/processors/snapshot_processor.go`
- `backend/internal/infrastructure/queue/processors/event_processor.go`
- `backend/internal/infrastructure/queue/processors/status_processor.go`
- `backend/internal/infrastructure/queue/processors/store_processor.go`
- `backend/internal/infrastructure/queue/processors/review_processor.go`
- `backend/internal/infrastructure/queue/processors/full_sync_processor.go`
- `backend/internal/domain/entity/sync_job.go` â SyncJob entity
- `backend/internal/domain/entity/app_event.go` â AppEvent entity
- `backend/internal/domain/repository/sync_job_repository.go` â Interface
- `backend/internal/domain/repository/app_event_repository.go` â Interface
- `backend/internal/infrastructure/persistence/sync_job_repository.go` â PostgreSQL impl
- `backend/internal/infrastructure/persistence/app_event_repository.go` â PostgreSQL impl
- `backend/internal/application/service/queue_sync_service.go` â Application service
- `backend/internal/interfaces/http/handler/queue_sync.go` â HTTP handler
- `backend/migrations/000033_create_sync_jobs_table.up.sql` + down
- `backend/migrations/000034_create_app_events_table.up.sql` + down

**Files Modified:**
- `backend/internal/infrastructure/config/config.go` â Added RedisConfig + QueueConfig
- `backend/internal/interfaces/http/router/router.go` â Added QueueSyncHandler + 5 routes
- `backend/cmd/server/main.go` â Full wiring: Redis, repos, processors, worker pools, recovery, handler
- `backend/go.mod` / `go.sum` â Added redis/go-redis/v9, alicebob/miniredis/v2

**Tests:** All existing tests pass. Queue-specific tests pending.

---

## [2026-04-23] Auto-Trigger Sync on App Selection + Scheduler Disable

**Summary:**
After a user selects an app during onboarding, a `full_sync` is now automatically triggered so the dashboard populates within minutes instead of waiting for the 12h scheduler. Also committed the existing change that disables the `SyncScheduler` when `cfg.Queue.Enabled=true`.

**Implemented:**

1. **`SyncTrigger` interface** â Defined in `handler/app.go` with a single `TriggerSync(ctx, appID, userID, partnerAccountID)` method
2. **`QueueSyncService.TriggerSync()`** â Enqueues a `full_sync` job with priority=1 (high); silently swallows duplicate-job errors
3. **`SyncService.TriggerSync()`** â Fire-and-forget goroutine calling `SyncApp()` for non-queue mode
4. **`SelectApp` integration** â Calls `syncTrigger.TriggerSync()` after `appRepo.Create()` succeeds; adds `sync_triggered` to JSON response
5. **`main.go` wiring** â `SetSyncTrigger` with `queueSyncService` (preferred) or `syncService` (fallback)
6. **Scheduler disable** â `SyncScheduler` is skipped when `cfg.Queue.Enabled=true` (already in main.go, now committed)

**Files Modified:**
- `backend/internal/interfaces/http/handler/app.go` â SyncTrigger interface, field, setter, SelectApp call
- `backend/internal/application/service/queue_sync_service.go` â TriggerSync method
- `backend/internal/application/service/sync_service.go` â TriggerSync method
- `backend/cmd/server/main.go` â Hoisted queueSyncService var, SetSyncTrigger wiring

**Tests:** All existing tests pass (`go test ./...`).

---

## [2026-05-04] Admin Dashboard API + Mixpanel Event Tracking

**Summary:**
Added 4 read-only admin API endpoints for cross-tenant visibility (users, onboarding funnel, sync jobs, billing) and integrated Mixpanel server-side event tracking at key lifecycle points (signup, app selection, sync, billing). Uses a domain-level `EventTracker` interface with `MixpanelClient` and `NoopTracker` implementations.

**Implemented:**

1. **AdminRepository interface + DTOs** â `AdminUserRow`, `OnboardingFunnel`, `AdminSyncJobRow`, `AdminBillingRow` types and `AdminRepository` interface in domain layer
2. **PostgresAdminRepository** â SQL queries joining existing tables (`users`, `partner_accounts`, `apps`, `sync_jobs`, `billing_subscriptions`) with no new migrations
3. **AdminHandler** â 4 HTTP handlers: `ListUsers`, `OnboardingFunnel`, `ListSyncJobs`, `ListBilling`
4. **EventTracker interface** â Domain service interface with `Track()` and `SetUserProperties()` methods
5. **MixpanelClient** â Fire-and-forget HTTP client using Mixpanel `/track` and `/engage` endpoints (no SDK dependency)
6. **NoopTracker** â Silent no-op for dev/test when `MIXPANEL_TOKEN` is empty
7. **Tracker integration** â Wired into `AuthMiddleware` (user_signup), `AppHandler` (app_selected), `QueueSyncService` (sync_started), `BillingService` (billing lifecycle events), `MetricsHandler` (dashboard_viewed)
8. **Router + config** â Admin routes under `/api/v1/admin` with `AuthMW + AdminMW`, `MixpanelConfig` in config
9. **Flutter client-side Mixpanel** â `MixpanelService` in `frontend-flutter/` wrapping `mixpanel_flutter` SDK. Tracks login, signup, logout, dashboard_viewed. Token via `--dart-define=MIXPANEL_TOKEN=...`, no-op when empty.

**New Files:**
- `backend/internal/domain/repository/admin_repository.go`
- `backend/internal/infrastructure/persistence/admin_repository.go`
- `backend/internal/interfaces/http/handler/admin.go`
- `backend/internal/interfaces/http/handler/admin_test.go`
- `backend/internal/domain/service/event_tracker.go`
- `backend/internal/infrastructure/external/mixpanel_client.go`
- `backend/internal/infrastructure/external/noop_tracker.go`
- `backend/internal/infrastructure/external/event_tracker_test.go`
- `frontend-flutter/lib/services/mixpanel_service.dart`
- `docs/developer/32-admin-dashboard-mixpanel.md`
- `docs/diagrams/puml/32-admin-dashboard-sequence.puml`
- `docs/diagrams/admin-analytics-flow.excalidraw`

**Files Modified:**
- `backend/internal/infrastructure/config/config.go` â Added `MixpanelConfig` struct and `MIXPANEL_TOKEN` env override
- `backend/internal/interfaces/http/router/router.go` â Added `AdminHandler` to Config, wired `/api/v1/admin` routes
- `backend/cmd/server/main.go` â Wired admin repo, admin handler, event tracker, and setter injection
- `backend/internal/interfaces/http/middleware/auth.go` â Added tracker field and `user_signup` event
- `backend/internal/interfaces/http/handler/app.go` â Added tracker field and `app_selected` event
- `backend/internal/application/service/queue_sync_service.go` â Added tracker field and `sync_started` event
- `backend/internal/application/service/billing_service.go` â Added tracker field and billing lifecycle events
- `backend/internal/interfaces/http/handler/metrics.go` â Added tracker field and `dashboard_viewed` event
- `frontend-flutter/lib/main.dart` â MixpanelService init + Provider registration
- `frontend-flutter/lib/app.dart` â Wires MixpanelService into AuthProvider
- `frontend-flutter/lib/providers/auth_provider.dart` â Tracks login, signup, logout, identify/reset
- `frontend-flutter/lib/screens/dashboard/dashboard_screen.dart` â Tracks dashboard_viewed
- `frontend-flutter/pubspec.yaml` â Added `mixpanel_flutter: ^2.3.1`
- `docs/developer/00-index.md` â Added entry #32
- `DECISIONS.md` â Added ADR-025
- `IMPLEMENTATION_LOG.md` â This entry

**Tests:** 13 new tests (8 admin handler + 5 event tracker). All existing tests pass (`go test ./...`). Flutter: `flutter analyze` â no issues.

---

## [2026-05-07] Daily Catch-Up Sync (Transactions + Events)

**Summary:**
Added a daily catch-up sync scheduler that re-syncs recent transactions and events for all active apps with a short lookback window (default 2 days). This fills gaps left by the 12-hour full sync scheduler â if a sync fails or the server is down, the catch-up ensures no transaction data is lost. Runs at a configurable UTC hour (default 3 AM), checks every 15 minutes, and prevents double-runs via `lastRunDate` tracking.

**Implemented:**
- `LookbackDays` field on `SyncJobPayload` in `queue.go` â backward-compatible, 0 = default 1-month window
- `TransactionProcessor` uses `payload.LookbackDays` when > 0, falling back to 1-month default
- `EnqueueCatchupSync()` on `QueueSyncService` â enqueues jobs with lookback, silently skips duplicates
- `DailyCatchupScheduler` (follows `NotificationScheduler` pattern):
  - Checks every 15 min, fires at configurable UTC hour (default 3 AM)
  - Enqueues `transaction_sync` + `event_sync` for all active apps with 2-day lookback
  - Tracks `lastRunDate` to prevent double-runs within the same day
  - Exposes `RunOnce(ctx, lookbackDays)` for manual/admin trigger
- `TriggerDailyCatchup` admin handler: `POST /api/v1/admin/sync/daily-catchup?lookback_days=2`
- Internal route: `POST /api/v1/internal/sync/daily-catchup` for Cloud Scheduler invocation
- Wired `DailyCatchupScheduler` in `main.go` (create, start, shutdown, admin handler registration)

**Files Created:**
- `backend/internal/application/scheduler/daily_catchup_scheduler.go`

**Files Modified:**
- `backend/internal/infrastructure/queue/queue.go` â Added `LookbackDays` to `SyncJobPayload`
- `backend/internal/infrastructure/queue/processors/transaction_processor.go` â Lookback-aware date window
- `backend/internal/application/service/queue_sync_service.go` â `EnqueueCatchupSync()` method
- `backend/internal/interfaces/http/handler/admin.go` â `TriggerDailyCatchup` handler
- `backend/internal/interfaces/http/router/router.go` â Admin + internal routes for daily catchup
- `backend/cmd/server/main.go` â Scheduler creation, start, shutdown, handler wiring

**Tests:** All existing tests pass (`go test ./...`).


---

## Mock Shopify Partner API Server + Admin UI + Webhook Tester

**Date:** 2026-05-07

### Summary
Built a Ruby/Sinatra mock server that mimics Shopify Partner API GraphQL endpoints, enabling full-stack testing with diverse data scenarios without a real Shopify account.

### What was built

**Mock Server (Ruby/Sinatra):**
- GraphQL endpoint at `POST /:org_id/api/2025-07/graphql.json`
- 4 personas: Solo (1 app/15 shops), Growing (2 apps/80 shops), Power (4 apps/210 shops), Churning (1 app/40 shops)
- Transaction resolver generates `AppSubscriptionSale`, `AppUsageSale` with proper GID format
- Event resolver generates `RELATIONSHIP_INSTALLED/UNINSTALLED`, `SUBSCRIPTION_CHARGE_ACCEPTED/CANCELED`
- YAML-based data files for easy editing

**Admin UI:**
- Dashboard at `/admin` with persona cards showing stats
- Persona detail at `/admin/personas/:org_id` with tables and forms to add/edit shops, subscriptions, events
- Webhook tester at `/admin/webhooks` to send test webhooks to backend

**Backend Changes (Go):**
- Added `partner_api_url` config field to `ShopifyConfig`
- Added `WithBaseURL()` option to `ShopifyPartnerClient`
- Wired base URL override in `main.go`
- Created `config.mock.yaml` pointing to mock server

### Files

| Action | File |
|--------|------|
| NEW | `mock-shopify-api/` (entire directory â app.rb, lib/, views/, data/) |
| MODIFY | `backend/internal/infrastructure/config/config.go` |
| MODIFY | `backend/internal/infrastructure/external/shopify_partner_client.go` |
| MODIFY | `backend/cmd/server/main.go` |
| NEW | `backend/config.mock.yaml` |

**Tests:** Go build succeeds, all existing tests pass. Mock server tested with curl.

---

## Session: Wire Org Context into Existing Data Endpoints
**Date:** 2026-05-08

### Goal
Complete the org model wiring so all data endpoints resolve ownership via `org_id â partner_account` instead of `user_id â partner_account`. Previously, the org model tables/entities/middleware/handlers were built but data endpoints still used `FindByUserID`.

### What was built

**Phase 1 â Entity + Repository + Persistence:**
- Added `OrgID uuid.UUID` field to `PartnerAccount` entity
- Added `FindByOrgID(ctx, orgID)` to `PartnerAccountRepository` interface
- Updated all SQL queries in persistence layer to include `org_id` column (SELECT, INSERT)
- Refactored persistence to use shared `scanOne()` helper (DRY)
- Added `FindByOrgID` stub to all 10 test mock implementations

**Phase 2 â Shared Helper:**
- New `resolvePartnerAccount(r, partnerRepo)` function in `app_lookup.go`
- Tries org-based lookup (`FindByOrgID`) first when `OrgFromContext` is present
- Falls back to user-based lookup (`FindByUserID`) for routes without `OrgContextMW`
- Updated `lookupAppID` to use `resolvePartnerAccount` (auto-fixes 4 handlers: Transaction, Store, Event, Risk)

**Phase 3 â Handler Updates (26 call sites across 14 files):**
- Replaced `partnerRepo.FindByUserID(ctx, user.ID)` â `resolvePartnerAccount(r, h.partnerRepo)` in:
  - `app.go` (7), `sync.go` (2), `metrics.go` (2), `insight.go` (1), `integration_status.go` (1)
  - `fee_handler.go` (1), `subscription.go` (2), `store_health.go` (1), `review.go` (1)
  - `queue_sync.go` (2), `revenue_handler.go` (1), `onboarding_handler.go` (2)
  - `manual_token.go` (2), `export_handler.go` (1)
- Updated `lookupAppByNumericID` signatures in `revenue_handler.go` and `export_handler.go` to accept `*http.Request` instead of `userID`

**Phase 4 â Router Wiring:**
- Added `OrgContextMW` (guarded with `if cfg.OrgContextMW != nil`) to:
  - `/api/v1/apps/*` route group
  - `/api/v1/sync/*` route group
  - `/api/v1/metrics/aggregate` endpoint
  - `/api/v1/integrations/shopify/status` endpoint

**Phase 5 â Backend Org Persistence:**
- Migration 000038: `ALTER TABLE user_preferences ADD COLUMN selected_org_id UUID REFERENCES organizations(id)`
- Added `SelectedOrgID` field to `UserPreferences` struct
- New `GET/PUT /api/v1/user/preferences/selected-org` endpoints
- Updated `findByUserID` query to include `selected_org_id` column

### Files

| Action | File |
|--------|------|
| MODIFY | `backend/internal/domain/entity/partner_account.go` |
| MODIFY | `backend/internal/domain/repository/partner_account_repository.go` |
| MODIFY | `backend/internal/infrastructure/persistence/partner_account_repository.go` |
| MODIFY | `backend/internal/interfaces/http/handler/app_lookup.go` |
| MODIFY | `backend/internal/interfaces/http/handler/app.go` |
| MODIFY | `backend/internal/interfaces/http/handler/sync.go` |
| MODIFY | `backend/internal/interfaces/http/handler/metrics.go` |
| MODIFY | `backend/internal/interfaces/http/handler/insight.go` |
| MODIFY | `backend/internal/interfaces/http/handler/integration_status.go` |
| MODIFY | `backend/internal/interfaces/http/handler/fee_handler.go` |
| MODIFY | `backend/internal/interfaces/http/handler/subscription.go` |
| MODIFY | `backend/internal/interfaces/http/handler/store_health.go` |
| MODIFY | `backend/internal/interfaces/http/handler/review.go` |
| MODIFY | `backend/internal/interfaces/http/handler/queue_sync.go` |
| MODIFY | `backend/internal/interfaces/http/handler/revenue_handler.go` |
| MODIFY | `backend/internal/interfaces/http/handler/onboarding_handler.go` |
| MODIFY | `backend/internal/interfaces/http/handler/manual_token.go` |
| MODIFY | `backend/internal/interfaces/http/handler/export_handler.go` |
| MODIFY | `backend/internal/interfaces/http/handler/user_preferences.go` |
| MODIFY | `backend/internal/interfaces/http/router/router.go` |
| MODIFY | 10 test mock files (FindByOrgID stubs) |
| NEW | `backend/migrations/000038_add_selected_org_to_preferences.up.sql` |
| NEW | `backend/migrations/000038_add_selected_org_to_preferences.down.sql` |

**Tests:** `go build ./...` succeeds, `go test ./...` all pass, `go vet ./...` clean.

---

## [2026-05-09] Events & Webhooks Page Improvements

### Events Page Fixes
- Added 4 missing `EventType` enum values: `appReactivated`, `appDeactivated`, `subscriptionFrozen`, `subscriptionUnfrozen`
- Added Shopify Partner API aliases in parser (e.g. `RELATIONSHIP_INSTALLED` â `appInstall`, `SUBSCRIPTION_CHARGE_FROZEN` â `subscriptionFrozen`)
- Previously unknown types silently fell through to `appInstall` â now properly mapped
- Added icons/colors/badge labels for all new types in events_screen and store_detail_screen
- Fixed KPI cards: were counting from type-filtered `events` list (always 0 when filter active), now count from unfiltered `_allEvents`
- Wired `eventType` query param through EventsService to backend API for server-side filtering
- Added `_typeToApiFilter` map in EventsProvider to translate enum â Shopify API event type strings

### Webhooks Page Fixes
- Fixed stale "Today" counts: `mockWebhooks` was a `final` computed at import time â changed to getter so `DateTime.now()` is fresh on each access
- Added `demoMode` toggle to WebhookProvider; when `!demoMode`, returns empty list (no backend API yet)
- Wired WebhookProvider into DemoModeCoordinator
- Added app filter chip (reuses pattern from events_screen)
- Added time range toggle (Today/Week/Month) matching events_screen pattern
- KPI cards now adapt to selected time range instead of hardcoded "Today"
- Success rate metric adapts to selected range (was hardcoded 7d)

### Files Changed

| Action | File |
|--------|------|
| MODIFY | `frontend-flutter/lib/models/event_model.dart` |
| MODIFY | `frontend-flutter/lib/screens/events/events_screen.dart` |
| MODIFY | `frontend-flutter/lib/screens/stores/store_detail_screen.dart` |
| MODIFY | `frontend-flutter/lib/providers/events_provider.dart` |
| MODIFY | `frontend-flutter/lib/services/events_service.dart` |
| MODIFY | `frontend-flutter/lib/mock_data/mock_webhooks.dart` |
| MODIFY | `frontend-flutter/lib/providers/webhook_provider.dart` |
| MODIFY | `frontend-flutter/lib/screens/webhooks/webhooks_screen.dart` |
| MODIFY | `frontend-flutter/lib/core/demo_mode_coordinator.dart` |
| MODIFY | `frontend-flutter/lib/main.dart` |

**Tests:** `flutter analyze` â no issues.

---

## [2026-05-09] Feat: Analytics & Earnings â Complete Backend Wiring + Missing Features

**Summary:**
Connected all 5 analytics tabs (Revenue, Forecasting, Profit & Expense, Cohorts, Multi-App) and the Earnings page to their backend APIs. Fixed a P1 bug where 8 of 10 analytics getters returned mock data regardless of demo mode. Built 4 new backend endpoints (forecasting, cohorts, monthly profit, revenue concentration). Added 3 enhancement features (historical snapshot browser, revenue concentration, 30-day earnings outlook).

**Phase 1 â P1 Bug Fix:**
- Guarded all analytics provider getters with `_demoMode` check
- Added `LgEmptyState` widgets to all 5 tab files for live mode with no data
- Mock data no longer leaks into live mode

**Phase 2 â Wire Existing APIs:**
- Earnings page: wired `/api/v1/tiers`, `/fees/breakdown`, `/fees/summary`, `/earnings/status`
- Added new models: `FeeBreakdownResponse`, `TierFeeBreakdown`, `FeeSummary`, `EarningsStatus`
- Revenue tab: wired MRR movements via multi-period metrics queries

**Phase 3 â New Backend Endpoints:**
- **ForecastingEngine** (`forecasting_engine.go`): Linear regression (OLS) and Holt's exponential smoothing models with Â±15% confidence bands. Minimum 90 data points required.
- **Forecast API** (`GET /apps/{appID}/forecast?model=linear|exponential&months=12`): Returns forecast points with expected/optimistic/pessimistic cents.
- **Cohort Analysis** (`GET /apps/{appID}/cohorts?months=6`): Groups subscriptions by creation month, calculates retention percentages per cohort.
- **Monthly Profit** (`GET /apps/{appID}/fees/monthly?months=6`): Monthly P&L breakdown using existing fee verification service.
- **Revenue Concentration** (`GET /apps/{appID}/revenue/concentration?top=10`): Top stores by revenue with percentage of total.

**Phase 4 â Frontend Wiring:**
- Forecasting tab: model selector toggle (Linear/Exponential SegmentedButton), data points used display
- Cohorts tab: wired to backend cohort endpoint (already had empty state from Phase 1)
- Profit tab: expenses loaded from `/fees/monthly` via EarningsService
- Multi-App tab: new `AppComparison` model, wired to `/metrics/aggregate`, removed dependency on mock ShopifyApp

**Phase 5 â Enhancements:**
- **Revenue Concentration**: Top stores card in Revenue tab showing revenue distribution
- **Historical Snapshot Browser**: Date picker in analytics header, comparison card showing current vs historical MRR with % change
- **Earnings Improvements**: "Upcoming 30 Days" section and "Fee Savings" card in Earnings tab

**Changes (15 commits):**

| Commit | Phase | Files |
|--------|-------|-------|
| fix: guard analytics getters with demoMode | 1 | 6 |
| feat: wire earnings tiers, fee calculator, earnings status | 2a | 5 |
| feat: wire MRR movements to backend period metrics | 2b | 3 |
| feat: add ForecastingEngine (linear + exponential) | 3a | 3 |
| feat: add GET /apps/{appID}/forecast endpoint | 3b | 4 |
| feat: add cohort retention analysis endpoint | 3c | 4 |
| feat: add monthly profit breakdown endpoint | 3d | 2 |
| feat: wire forecasting tab with model selection | 4a | 5 |
| feat: wire profit tab to backend fees/monthly | 4c | 2 |
| feat: wire multi-app tab to aggregate API | 4d | 4 |
| feat: add revenue concentration analysis | 5a | 7 |
| feat: add historical snapshot browser | 5b | 3 |
| feat: add 30-day earnings outlook and fee savings | 5c | 1 |

**Tests:** `go test ./internal/domain/service/... ./internal/interfaces/http/handler/...` â all pass. `flutter analyze` â no issues.

---

## [2026-05-09] Snapshot Strategy â Daily Backfill, Query-Time Aggregation & Trend API

**Commit:** fix + feat + docs across 5 phases (ADR-041)

**Summary:**
Optimized snapshot backfill from O(365Ãn) to O(n log n), added query-time downsampling for weekly/monthly granularity, and created a REST + GraphQL trend API. Decision: single daily table serves all granularities â no separate weekly/monthly tables.

**Implemented:**

1. **Fix DEV LIMIT** â `snapshot_processor.go` transaction window changed from 1 month to 12 months
2. **Optimized Backfill** â Sort transactions once, pointer-based advancement (each tx visited once). `UpsertBatch` writes 365 snapshots in ~7 DB round-trips (batches of 50)
3. **Granularity Value Object** â `valueobject/granularity.go` with DAILY/WEEKLY/MONTHLY constants + ParseGranularity
4. **DownsampleSnapshots** â Picks last snapshot per period (end-of-week via ISOWeek, end-of-month). `GetTrendSnapshots` on MetricsAggregationService
5. **REST Trend API** â `GET /api/v1/apps/{appID}/metrics/trend?months=6&granularity=weekly` returns `{granularity, data_points, snapshots}`
6. **GraphQL Granularity** â `metricsTrend(granularity: WEEKLY)` enum parameter on schema + chat module tool
7. **Frontend Wiring** â `MetricsService.fetchMrrTrend()` calls trend API with weekly granularity; Revenue tab chart prefers trend data

**Files changed:**

| File | Change |
|------|--------|
| `infrastructure/queue/processors/snapshot_processor.go` | Fix 1m â 12m transaction window |
| `domain/repository/daily_metrics_snapshot_repository.go` | Add `UpsertBatch` to interface |
| `infrastructure/persistence/daily_metrics_snapshot_repository.go` | Implement `UpsertBatch` with chunked multi-row INSERT |
| `domain/service/ledger_service.go` | Optimized `BackfillHistoricalSnapshots` |
| `domain/service/ledger_service_test.go` | 4 new backfill tests + mock snapshot repo |
| `domain/valueobject/granularity.go` | NEW â Granularity value object |
| `application/service/metrics_aggregation_service.go` | `DownsampleSnapshots` + `GetTrendSnapshots` |
| `application/service/metrics_aggregation_service_test.go` | 5 downsample tests |
| `interfaces/http/handler/metrics.go` | `GetMetricsTrend` handler + TrendProvider |
| `interfaces/http/router/router.go` | Route: `/{appID}/metrics/trend` |
| `cmd/server/main.go` | Wire TrendProvider |
| `chat/graphql/schema.graphql` | Granularity enum |
| `chat/graphql/helpers.go` | NEW â moved helpers from resolvers |
| `chat/graphql/schema.resolvers.go` | Granularity parameter |
| `chat/modules/metrics/tools.go` | granularity param on get_metrics_trend |
| `chat/modules/metrics/executor.go` | Pass granularity variable |
| `frontend-flutter/lib/services/metrics_service.dart` | `fetchMrrTrend()` |
| `frontend-flutter/lib/providers/analytics_provider.dart` | Weekly trend fetch + getter |
| `frontend-flutter/lib/models/analytics_model.dart` | Accept `active_mrr_cents` key |

**Tests:** `go test ./...` â all pass. 9 new tests (4 backfill + 5 downsample).

---

## [2026-05-09] Feat: Wire Dashboard Preferences â Dynamic KPIs + Widgets via Backend API

**Summary:**
Dashboard KPI cards and secondary widgets are now rendered dynamically from user preferences stored in the backend. Users can customize which 4 KPIs appear as primary cards and which secondary widgets are shown, via a new Dashboard section in Settings. Preferences persist across sessions via `GET/PUT /api/v1/user/preferences/dashboard`.

**Changes:**
- **Backend `defaultPreferences()`** â Updated defaults to match actual dashboard (`active_mrr`, `renewal_success_rate`, `revenue_at_risk`, `usage_revenue` for KPIs; `mrr_trend`, `risk_distribution_chart`, `forecast`, `revenue_mix_chart`, `weekly_activity` for widgets).
- **UserPreferencesService** â Added `getDashboardPreferences()` and `saveDashboardPreferences()` methods + `DashboardPrefs` data class.
- **dashboard_registry.dart** (NEW) â Static registry with `KpiDefinition` and `WidgetDefinition` classes, `kAllKpis` (6 available), `kAllWidgets` (6 available), `kDefaultKpiIds`/`kDefaultWidgetIds` lists, and `lookupKpi()` helper.
- **DashboardProvider** â Accepts optional `UserPreferencesService`. Manages `primaryKpis` and `secondaryWidgets` lists with `loadDashboardPreferences()` (from API) and `saveDashboardPreferences()` (optimistic update + fire-and-forget PUT). Added `totalRevenueFormatted` getter.
- **DashboardScreen** â KPI cards rendered via registry loop instead of 4 hardcoded cards. Secondary widgets conditionally rendered based on `dp.secondaryWidgets`. New `_EarningsOverviewCard` widget for `earnings_timeline` (Total Earned, Pending, Available from EarningsProvider). Loads preferences on initState.
- **SettingsScreen** â New "Dashboard" LgCard between Developer and Organization with CheckboxListTiles for all KPIs (max 4 enforced with snackbar) and all widgets.
- **main.dart** â Passes `userPreferencesService` to `DashboardProvider` constructor.

**Files changed:** 7 (1 new, 6 modified)

| File | Action |
|------|--------|
| `backend/internal/interfaces/http/handler/user_preferences.go` | Modified defaults |
| `frontend-flutter/lib/services/user_preferences_service.dart` | Added dashboard methods + DashboardPrefs |
| `frontend-flutter/lib/core/dashboard_registry.dart` | NEW â KPI/widget registry |
| `frontend-flutter/lib/providers/dashboard_provider.dart` | Prefs loading/saving, totalRevenueFormatted |
| `frontend-flutter/lib/screens/dashboard/dashboard_screen.dart` | Dynamic rendering |
| `frontend-flutter/lib/screens/settings/settings_screen.dart` | Dashboard customization section |
| `frontend-flutter/lib/main.dart` | Wired prefsService to DashboardProvider |

---

## Wire Settings Preferences â Notification, Sync & Workspace via Backend API

**Date:** 2026-05-09
**Scope:** Full-stack wiring of Settings preferences (notification, sync, workspace) to backend API

### Problem
Settings page had 11 settings across 3 cards (Notification, Sync, Workspace) â all local-only in SettingsProvider with hardcoded defaults, lost on page refresh. Backend had a `notification_preferences` table with a different schema (only 4 columns), and no sync/workspace columns in `user_preferences`.

### Solution
1. **Migration 000039** â Extended `notification_preferences` with 6 new columns: `email_enabled`, `slack_enabled`, `churn_alerts_enabled`, `revenue_alerts_enabled`, `review_alerts_enabled`, `risk_threshold_days`
2. **Migration 000040** â Added 5 sync/workspace columns to `user_preferences`: `auto_sync`, `sync_frequency`, `workspace_name`, `currency`, `timezone`
3. **Backend entity + repo + handler** â Updated `NotificationPreferences` entity with 6 new fields, updated all SQL in repository (Create, FindByUserID, Update, Upsert), expanded request/response structs in handler
4. **New endpoints** â Added `GET/PUT /api/v1/user/preferences/settings` for sync/workspace prefs
5. **Frontend service** â Added `NotificationPrefs`, `SyncWorkspacePrefs` data classes and 4 API methods to `UserPreferencesService`
6. **SettingsProvider** â Now accepts `UserPreferencesService`, loads prefs on demand, each setter does optimistic update + fire-and-forget PUT
7. **Settings screen** â Converted to `StatefulWidget`, calls `loadPreferences()` in `initState`

### Files Changed (18 files: 6 new, 12 modified)

| File | Change |
|------|--------|
| `backend/migrations/000039_extend_notification_preferences.up.sql` | NEW |
| `backend/migrations/000039_extend_notification_preferences.down.sql` | NEW |
| `backend/migrations/000040_add_sync_workspace_to_preferences.up.sql` | NEW |
| `backend/migrations/000040_add_sync_workspace_to_preferences.down.sql` | NEW |
| `backend/internal/domain/entity/notification_preferences.go` | +6 fields to struct + defaults |
| `backend/internal/infrastructure/persistence/notification_preferences_repository.go` | All SQL updated for new columns |
| `backend/internal/interfaces/http/handler/notification_preferences.go` | Expanded req/resp structs |
| `backend/internal/interfaces/http/handler/user_preferences.go` | +5 struct fields, +findByUserID cols, +2 endpoints, +upsertSyncWorkspace |
| `backend/internal/interfaces/http/router/router.go` | Registered GET/PUT settings routes |
| `frontend-flutter/lib/services/user_preferences_service.dart` | +2 data classes, +4 API methods |
| `frontend-flutter/lib/providers/settings_provider.dart` | Wired to API, load/save, optimistic updates |
| `frontend-flutter/lib/main.dart` | Passed userPreferencesService to SettingsProvider |
| `frontend-flutter/lib/screens/settings/settings_screen.dart` | StatefulWidget, loadPreferences on init |
| `docs/diagrams/puml/39-settings-preferences-sequence.puml` | NEW â sequence diagram |
| `DATABASE_SCHEMA.md` | New migration entries |
| `IMPLEMENTATION_LOG.md` | This entry |
| `verification.md` | Verification checklist |
| `prompts.md` | Prompt log |

---

## 2026-12-17 — S1 batch: cent truncation, transaction tenancy key, admin gate

Three S1 findings from the derivation run (`docs/DERIVATION_FINDINGS.md`), fixed before the
Hetzner rebuild because the cent fix changes what a resync produces.

| Commit | Finding | What changed |
|--------|---------|--------------|
| `633f675` | F13 | `parseAmountCents` replaces `int64(dollars*100)` at three Partner-client sites |
| `1508606` | F4 | migration 48 + `ON CONFLICT (app_id, shopify_gid)` on transactions |
| `5a0fd89` | F1, F2 | `RequirePlatformAdmin` allowlist on `/admin`; `shops` delete scoped; actor logged |

| File | Change |
|------|--------|
| `backend/internal/infrastructure/external/money_amount.go` | NEW — decimal-string → cents, no float |
| `backend/internal/infrastructure/external/money_amount_test.go` | NEW |
| `backend/internal/infrastructure/external/shopify_partner_client.go` | 3 truncating parses replaced |
| `backend/migrations/000048_transaction_gid_unique_per_app.{up,down}.sql` | NEW |
| `backend/internal/infrastructure/persistence/transaction_repository.go` | Composite conflict target ×2; `FindByShopifyGID` documented as deliberately unscoped |
| `backend/internal/infrastructure/persistence/upsert_scoping_test.go` | NEW — source guard against unscoped `ON CONFLICT (shopify_gid)` |
| `backend/internal/interfaces/http/middleware/platform_admin.go` | NEW — `RequirePlatformAdmin` |
| `backend/internal/interfaces/http/middleware/platform_admin_test.go` | NEW |
| `backend/internal/infrastructure/config/config.go` | `Server.PlatformAdmins` + `PLATFORM_ADMIN_EMAILS` |
| `backend/cmd/server/main.go` | `adminMW` switched; boot warning when the allowlist is empty |
| `backend/internal/interfaces/http/handler/admin.go` | Actor logged before/after `ResetAppData` |
| `backend/internal/infrastructure/persistence/admin_repository.go` | `DELETE FROM shops` scoped to this app's unreferenced domains |
| `deploy/.env.example`, `deploy/cohost/docker-compose.cohost.yml` | `PLATFORM_ADMIN_EMAILS` |
| `DECISIONS.md` | ADR-053 |
| `DATABASE_SCHEMA.md` | transactions AND subscriptions gid uniqueness corrected (the latter was stale since ADR-048) |

**Deploy prerequisite:** set `PLATFORM_ADMIN_EMAILS` or `/api/v1/admin` returns 403 to everyone.

**Not covered, logged as F70/F71:** `api_usage_status` has the same unscoped upsert and no
`app_id` column (schema + entity change — needs confirmation per CLAUDE.md §6);
`TestGetCohorts_JSON` fails on `main` and has since before this batch (hardcoded `2026-05`).

---

## 2026-12-17 — Backups and the dead-man's switch (F9)

`docs/DISASTER_RECOVERY.md` §5 specified a nightly `pg_dump` and nothing implemented it.
That is the gap that turned a payment lapse into data loss in September 2026, and it was
still open. Implemented now, before the host is rebuilt, so it goes in with §1 rather than
"later".

| File | Change |
|------|--------|
| `scripts/backup/pg-backup.sh` | NEW — dump → verify → off-box copy → prune → heartbeat |
| `scripts/backup/install-backup.sh` | NEW — installs to `/usr/local/sbin` + `/etc/cron.d`, 02:30 UTC |
| `scripts/backup/restore-check.sh` | NEW — quarterly restore into a throwaway DB |
| `scripts/backup/test-pg-backup.sh` | NEW — 20 assertions, docker/rclone/curl stubbed |
| `scripts/backup/test-restore-check.sh` | NEW — 11 assertions, docker stubbed |
| `deploy/.env.example` | `BACKUP_DIR`, `BACKUP_REMOTE`, `BACKUP_HEARTBEAT_URL`, retention, size floor |
| `docs/DISASTER_RECOVERY.md` | §5 rewritten around the scripts; new §5a on uptime monitoring |

**The design decision worth remembering:** the script refuses to report success unless the
dump is verified *and* it left the box. Five gates — `PIPESTATUS` on `pg_dump` (a dump that
dies mid-stream still gzips cleanly), `gzip -t`, a size floor, a `CREATE TABLE` check (a
schema-less dump restores clean and empty), and the off-box copy. A failure pings
`<heartbeat>/fail` immediately. Silence from the heartbeat is the alert.

**Writing the tests found three real bugs in the script**, all of which would have shipped:
`require_tool curl` guarded by `&&` exited the script under `set -e` when no heartbeat was
configured; failures raised as `cmd || die` never pinged `/fail` because `||` does not
trigger an `ERR` trap; and the error-reporting line could itself fail, losing the real
cause. The test harness also fooled itself once — 400 repeated bytes gzip to ~30, so the
"too small" case passed a dump that should have cleared the floor.

**Not installed.** There is no host. Install is step 4's first task, not a follow-up.

---

## 2026-12-17 — Tenant isolation batch (F6, F7, F8, F12)

Four findings, one shape: **an ID arrives from the client and nothing checks it belongs to
the caller.** Fixed together so the answer is consistent — resolve the caller's scope, compare,
and return *not found* rather than *forbidden*, because confirming an ID exists in another
tenant is itself the leak.

| Commit | Finding | What changed |
|--------|---------|--------------|
| `2fa6bef` | F6 | `ReviewHandler.findApp` UUID branch → `resolveAppFromRequest` |
| `860d843` | F8 | Org check on six member-management entry points |
| `33b34ac` | F7 | `authorizeApp` on all nine unscoped chat GraphQL resolvers |
| `e845225` | F12 | `hmac.Equal` for the internal service key |

| File | Change |
|------|--------|
| `backend/internal/interfaces/http/handler/review.go` | `findApp` returns `*appLookupError`; UUID branch ownership-checked |
| `backend/internal/interfaces/http/handler/review_tenant_test.go` | NEW — cross-org denied, own app allowed |
| `backend/internal/application/service/org_service.go` | `ErrMemberNotInOrg`, `ErrInvitationNotInOrg`; `orgID` added to `RevokeInvitation` + `UpdateNotificationPrefs` |
| `backend/internal/application/service/org_tenant_isolation_test.go` | NEW — five member calls + invitation revoke |
| `backend/internal/interfaces/http/handler/org_handler.go` | `writeMemberActionError`; org passed through both handlers that lacked it |
| `backend/internal/chat/graphql/helpers.go` | NEW `authorizeApp`, `ErrNotFound` |
| `backend/internal/chat/graphql/schema.resolvers.go` | 9 resolvers gated |
| `backend/internal/chat/graphql/tenant_isolation_test.go` | NEW |
| `backend/internal/chat/graphql/resolver_test.go` | Authenticated context fixtures |
| `backend/internal/interfaces/http/middleware/auth.go` | `hmac.Equal` |

**The measurement worth keeping:** after gating the resolvers, **ten pre-existing tests failed
with "authentication required"** — one per resolver. The suite had been passing precisely
because nothing was checked. That is the clearest statement of how wide F7 was.

**Scope note:** `authorizeApp` lives in `helpers.go`, not `schema.resolvers.go`, because gqlgen
regenerates the latter. Resolver bodies are preserved on regeneration, but the helper is safer
where it cannot be touched.

---

## 2026-12-17 — Atomicity + webhook scoping (F5, F10, F11)

Three findings where a failure partway through left the database in a state the product
then presented as fact, plus one more cross-tenant lookup.

| Commit | Finding | What changed |
|--------|---------|--------------|
| `b29b596` | F5 | Webhook subscription lookup scoped to the webhook's own Shopify app GID |
| `5af0042` | F11 | `OrganizationRepository.CreateWithOwner` — org + owner in one transaction |
| `a9ad62a` | F10 | `SubscriptionRepository.ReplaceForApp` — the rebuild's swap in one transaction |

| File | Change |
|------|--------|
| `backend/internal/application/service/webhook_service.go` | NEW `subscriptionForEvent`; both call sites use it |
| `backend/internal/application/service/webhook_tenant_test.go` | NEW — **first tests this service has had** |
| `backend/internal/domain/repository/organization_repository.go` | `CreateWithOwner` added; `Create` documented as the orphan risk |
| `backend/internal/infrastructure/persistence/org_repository.go` | Transactional implementation |
| `backend/internal/application/service/org_service.go` | One call instead of two writes |
| `backend/internal/application/service/org_atomicity_test.go` | NEW |
| `backend/internal/domain/repository/subscription_repository.go` | `ReplaceForApp` added, with why the rebuild must not use `DeleteByAppID` |
| `backend/internal/infrastructure/persistence/subscription_repository.go` | `subscriptionUpsertSQL` + `subscriptionUpsertArgs` shared by `Upsert` and `ReplaceForApp` |
| `backend/internal/domain/service/ledger_service.go` | Delete + upsert loop → one `ReplaceForApp` |
| `backend/internal/domain/service/ledger_atomicity_test.go` | NEW |
| 5 test files across 4 packages | `ReplaceForApp` / `CreateWithOwner` added to mocks |

**Why the upsert SQL is now shared:** `Upsert` and `ReplaceForApp` write the same row the
same way, and ADR-048 already had to correct the `ON CONFLICT` target on one of them. Two
copies would be two chances to get that wrong again.

**S1 is nearly closed.** Ten of twelve S1 findings are fixed. The two left are F3 (every sync
destroys `subscription_events` via cascade — a schema decision) and F9 (backups, built but
not installable without a host).

**Revised after review (2026-12-17):** the F5 fix as first written scoped on
`event.AppID` against `apps.partner_app_id`. The handlers populate `AppID` from
`X-Shopify-Webhook-Id`, a per-delivery UUID, so the check matched nothing and would have
dropped every subscription-update and billing-failure webhook — worse than the bug. Rescoped
to the shop domain, which the handlers do supply, and the webhook tenancy tests moved to the
**handler** package so they exercise the thing that derives the identifier. F5 is therefore
**mitigated, not fixed**, and F74 records why: these endpoints verify no HMAC and carry no
app identity at all.


---

## 2026-12-20 — Subscription identity (F3, F77)

Plan: `docs/superpowers/plans/2026-12-20-subscription-identity.md` · Design:
`docs/superpowers/specs/2026-12-20-subscription-identity-design.md` · ADR-054

| Commit | Finding | What changed |
|--------|---------|--------------|
| `b87fdc4` | F3 | Identity re-keyed to `(app_id, myshopify_domain)`; `ReplaceForApp` upserts then prunes |
| `929122d` | F77 | Transaction sort made total, so the rebuild is actually deterministic |

| File | Change |
|------|--------|
| `backend/migrations/000049_subscription_identity_per_domain.{up,down}.sql` | NEW |
| `backend/internal/infrastructure/persistence/subscription_repository.go` | Conflict target → domain; `shopify_gid` into the SET list; `ReplaceForApp` upsert-then-prune |
| `backend/internal/infrastructure/persistence/upsert_scoping_test.go` | Two shape guards + `readSource` helper |
| `backend/internal/domain/repository/subscription_repository.go` | `ReplaceForApp` contract rewritten |
| `backend/internal/domain/service/ledger_service.go` | Both sorts → `SliceStable` with a total comparator |
| `backend/internal/domain/service/ledger_atomicity_test.go` | Determinism test over a permuted input |
| `docs/ER_current.puml` | 3 stale facts: `shopify_gid` UNIQUE on both tables, missing `activated_at` |
| `DATABASE_SCHEMA.md` | Identity columns + DDL + the migration table, which had been stale since 000038 |
| `DECISIONS.md` | ADR-054 |

**The decision worth remembering:** the obvious key — `(app_id, shopify_gid)` — needed no
migration, which made it very tempting, and it does not work. `Transaction.SubscriptionGID`
is `node.ChargeID`, the Shopify `AppSubscription` GID, and Shopify mints a new one on every
plan change, so keying on it deletes a live store's row on every upgrade. **Caught by review
before any code was written.**

**The test worth remembering:** the determinism test passed on its first version and proved
nothing. It reused one input slice, and `sort.Slice` mutates in place, so every run after the
first saw an already-sorted order and agreed with itself. Permuting the input each run made it
fail immediately — the same set of transactions was producing a different base price depending
on row order.

**Revised after review (2026-12-20):** keeping migration 45's `UNIQUE (app_id, shopify_gid)`
alongside the new domain key would have converted an unhandled conflict into a **permanent
whole-rebuild abort** — deterministic, so it fails again every sync, freezing the app's
subscriptions until someone edits the database. Reachable via a renamed shop, because the
transactions upsert did not update `myshopify_domain`. Migration 49 now drops the constraint
and the transactions upsert updates the domain. Also: one of the eleven backfilled
migration-table rows was **fabricated** (`000039_create_app_reviews` — migration 39 is
`extend_notification_preferences`; `app_reviews` is 32 and was already listed). Corrected.


---

## 2026-12-20/21 — Tier 2 derivations (4 documents, 33 findings)

Plan: `docs/superpowers/plans/2026-12-20-tier2-derivations.md` · Ledger:
`docs/derivations/progress.md`

Reframed `docs/MUST_FIX_FINDINGS.md` — the first, rejected must-have list — from "what is
broken" into "what question does this answer". Two of its six groups were already covered;
the other four became documents.

| Commit | Document | Steps | Findings |
|--------|----------|-------|----------|
| `055892d` | `identity-and-keys.md` | 20 | F78–F85 |
| `54b5c85` | `durability-and-recovery.md` | 18 | F86–F93 |
| `1a50d01` | `sync-truthfulness.md` | 16 | F94–F100 |
| `53197c3` | `free-to-paid.md` | 21 | F101–F110 |

Each was written by one agent and verified line-by-line by a different one. Every review found
real defects; the corrections are dated notes in the steps, per the skill.

**The findings that change what to do next:**
- **F102** — the Razorpay webhook mounts without requiring `RAZORPAY_WEBHOOK_SECRET`, which
  `.env.example` ships empty; an empty secret makes the MAC keyless and nothing else intervenes,
  so a forged activation succeeds. Latent today because the tier it writes is read only by
  F103's dead gate; real privilege escalation the moment that tier gates anything.
- **F96** — a *regression* dated 2026-12-16. `3c81394` added a panic recover around the job
  processor; before it a panic crashed the process, which is precisely what unsticks a stuck
  job. Now the heartbeat survives, both recovery sweeps skip the row, and only a restart clears
  it — with `FullSyncWorkers=1`, one panicking child wedges every tenant's full sync.
- **F94** — the per-app transaction filter is a comment, not a filter, which makes F82's latent
  S1 actual.
- **F87/F88** — both fire while *following* the DR runbook. Read before rebuilding the host.

**Process notes worth keeping:** three corrections the controller relayed were declined by
writers with evidence and all three were right — each time a number passed through without being
re-derived. And five documents in a row shipped a count stated as exhaustive that was not; in the
last two the defect was in a hazard line rather than a table, and once the *total* was right while
both subtotals were off by one in opposite directions. The form check catches structure, not
arithmetic.

**Also surfaced, not yet acted on:** `TEST_PLAN.md` marks 597 rows ✓. Two were examined this week
(Q-034, Q-035) and both were false — one has no test, the other's test cannot reach the path it
claims. The remaining 595 are unsampled.

---

## 2026-12-21 — Test-plan truthfulness (F111–F117)

Plan: `docs/superpowers/plans/2026-12-21-test-plan-truthfulness.md`

`TEST_PLAN.md` marked 597 rows ✓ and the project had been citing them as evidence, including in
the derivations and in this file. Two rows were found false during the derivation run, so the
rest were sampled rather than assumed.

| Task | Commit | Result |
|---|---|---|
| Audit (whole file) | `c321ad5` | 6 of 20 true. Seed `20261221` |
| 1 — relabel Bloc rows | `05e83e1`, extended same day | 327 rows → `✓ Bloc` |
| 2 — charge-type test | `62b9671` | F112 closed; the USAGE branch had never executed |
| 3 — audit backend | `aa79742` | 31 of 40 true. Seed `20261221003` |

**The two numbers are the finding.** 6/20 across the whole file, 31/40 across the backend half
once the Bloc rows were separated. The first figure was mostly measuring an app that is not
deployed; the second is the one that describes the shipped backend, and it is reasonably honest.

**What the relabel cost to get right.** The confirmation step was worth running — `FE` looked like
a pure model test ("totalSubscriptions calculation") and the live app's whole suite is model
tests, but those entities are tested inside the *Bloc* app's bloc files as trailing groups.
Relabelling it was correct and guessing would have been a coin flip.

**And what it got wrong.** The first pass missed `FS` (6 rows) because its prefix list came from
the audit *sample* rather than from the file's structure: it confirmed five prefixes were Bloc-era
and never asked whether they were all of them. Same incomplete-enumeration failure the derivations
hit five times, in a step whose entire purpose was to prevent a bad bulk edit. Corrected the same
day; the legend records it.

**Task 2's shape is worth copying.** Red first: a `ChargeType` assertion added to the existing
fixture failed with "expected charge type USAGE, got RECURRING". The production switch was correct
all along — the fixture named the charge kind in a GID substring while production reads
`__typename`. Two of the three new tests exist to stop it recurring: one pins what `default:` does
(F76, and the reason every RECURRING assertion is weak alone — RC-001 would have passed with the
whole switch deleted), one asserts the GID is *not* read.

**Where the backend ✓ fails:** §11, the queue. All five sampled queue rows failed; 14 of 15
non-queue rows hold. Either the constant lives in `main.go` and the test passes a different one
(F116), or the behaviour is in SQL and there is no harness (F115). The second kind cannot be fixed
by a better assertion.

**Left for a decision, not fixed:** the seven §3.1 OAuth rows describe a flow deleted by `76dc996`
(F114), and four of six chat modules have no test files (F117).

## 2026-12-21 — Demo mode as a seeded app (Stage A, backend)

**Branch:** `feat/demo-app-stage-a` · **ADR:** ADR-055 · **Plan:**
`docs/superpowers/plans/2026-12-21-demo-app-stage-a.md` · **Spec:**
`docs/superpowers/specs/2026-12-21-demo-app-design.md`

Demo mode stops being code that invents numbers and becomes data. A demo app is an ordinary
`apps` row flagged `is_demo`, holding real `subscriptions`, `transactions` and
`daily_metrics_snapshot` rows derived by the **production** ledger rebuild from
`DemoFixture` — 42 transactions across 8 stores. The rebuild reports `TotalMRRCents` 46483,
but the **snapshot the dashboard reads** stores `ActiveMRRCents` 34683 and
`RevenueAtRiskCents` 11800 — MRR counts only SAFE stores while the rebuild total counts
every ACTIVE one, so quoting the first as "what the demo shows" leaves an unexplained
11800-cent gap. Usage 2273 (gross 2340 less the 2.9% processing fee), and
5 SAFE / 1 ONE_CYCLE_MISSED / 1 TWO_CYCLES_MISSED / 1 CHURNED. Every read path queries it
normally, so the demo app cannot disagree with itself and a developer can drill from a KPI
into the stores behind it.

| Task | Commit | What |
|---|---|---|
| 1 | `66e06b3` | `apps.is_demo` (migration 000050) through every scan path and the apps response; **plus the FK `api_subscription_status.app_id` never had** |
| 2 | `0d742f6` | `DemoFixture` — transactions only, dates as offsets from `seededAt` |
| 3 | `3e89b17` | Deleted `writeMockPeriodMetrics`, `hashString` and `/metrics/latest`'s nine constants (F14, F15, + the uncovered ✅ row) |
| 4 | `5063023` | `DemoService`, `POST`/`DELETE /api/v1/demo`, and the `IsDemo` guards in both schedulers |
| 5 | `58faaec` | The eleven app-enumeration sites, each decided |
| 6 | this | Docs |

**What the implementation changed about the plan.** The plan was reviewed before any code
was written and the review found four Critical defects, all re-verified against the code:
`RebuildFromTransactions` writes one snapshot and not a series; Task 2 asserted the wrong
`ClassifyRisk`; `TrackingEnabled: false` does not stop a sync; and the exclusion enumeration
was 11 sites, not 7. Three of those sites were absent from the plan and two were outright
bugs. The amended plan is commit `693e28b`.

**Rulings made during implementation**, beyond the plan:

- `/metrics/latest`'s hardcoded constants were deleted too. Same file, same class, and the
  MUST_FIX register marks it code-verified with no derivation covering it. Leaving it would
  mean demo mode stops fabricating while the dashboard behind it keeps doing so.
- A nil metrics aggregator is now **503**, not zeros. `main.go`'s else branch really does
  pass nil, and zeros there is a different false statement.
- Both schedulers took a small port interface for the one method their loop calls, because
  the guard was otherwise untestable — `DailyCatchupScheduler` held a concrete
  `*QueueSyncService`.

**Three findings came out of the work** (F118–F120): two divergent `ClassifyRisk`
implementations with CLAUDE.md §13 documenting the one the rebuild does not call; the
missing foreign key; and the discovery that `TrackingEnabled` stops only `sync_service`,
so a real app with tracking disabled is **still** synced nightly and still emails.

**Not done, and deliberately.** Stage B — the 33 client-side demo branches, the 14 mock
files, the in-app banner, and F17/F18, which are what actually reach paying customers.
**Stage A must not be released without it.** Nothing in this change ran against a database.


## 2026-12-21 — Risk classification and sync orchestration (ADR-056 … ADR-059)

Four ADRs in sequence, two of them correcting the one before. Recorded together because the
sequence is the lesson.

| ADR | What | Outcome |
|---|---|---|
| 056 | `TrackingEnabled` honoured on every sync entry point; migrations 45/48 retry-safe | Shipped (#126) |
| 056 (withdrawn) | Make the ledger rebuild status-aware | **Reverted** — `AppSubscriptionSale` has no status field, so the rebuild can never know one |
| 057 | Take `billingInterval` from Shopify instead of inferring it | Shipped (#127) — a single annual charge was reported at 12× its MRR |
| 058 | One risk classifier; FROZEN is at least one cycle missed | Shipped (#128) |
| 059 | The nightly catch-up runs one orchestrated `full_sync` | This change |

**The through-line.** Three times a fix was aimed at a code path the real caller does not
take. ADR-056's rebuild change was dead for every real app. ADR-059's first attempt
(`status_sync` enqueued flat) raced, because the lock is per `(app_id, sync_type)` — the
reason is in a comment one file from where I was editing, and I read it afterwards. And the
test written for ADR-059 timed out inside Wave 1 on every run, silently asserting two of six
children.

Every one of those was found by review, not by tests, because a test written alongside a
guard tends to construct the same impossible input the guard assumes.

**What shipped as a result of looking rather than assuming:** F132 (the 12× MRR bug) came out
of reading the Partner API schema to verify an unrelated claim. F138 (recovery dropping the
lookback) came out of a reviewer asking what recovery rebuilds a payload from. F134's real fix
came out of reading the wave comment that explains why the flat version cannot work.

---

## F144/F145 — Routing the subscription detail endpoints (2026-12-22)

`SubscriptionDetailService.GetPaymentHistory` and `.GetRiskTimeline` were built and tested.
The handlers for them were built and tested. Neither was reachable: no route, and the
service was never constructed in `main.go`. The Flutter client papered over the gap with a
fabricated payment ledger rendered, ungated, against real store names — so the omission was
invisible from both ends until the fabrication was deleted (Stage B3).

**What this change does**

| Layer | Before | After |
|---|---|---|
| `router.go` | no route | `GET /{appID}/subscriptions/{subscriptionID}/history` and `/risk-timeline` |
| `main.go` | `detailService` nil → 503 | constructed from `subscriptionRepo` + `txRepo` + `subscriptionEventRepo` |
| handlers | subscription UUID straight off the URL | app resolved from `{appID}`, subscription's `AppID` checked against it |

**Routing it as-is would have shipped a cross-tenant IDOR.** Both handlers parsed a
subscription UUID from the URL and handed it to a service that scopes by the `AppID` it
reads *off the subscription itself* — self-consistent, and no authorization at all. Any
authenticated developer holding any subscription UUID could have read another account's
payment history. It never mattered while the routes did not exist, which is the sharp edge
of F145: **unwired code does not get the authorization review that wired code gets.**

**The denial test passed for the wrong reason first.** It seeded `mockSubscriptionRepo`'s
`subscriptions` list, but `FindByID` returns the singular `subscription` field — so the 404
it asserted came from the not-found branch, and the test passed with the tenant check
mutated to a no-op. Fixed; the mutation now fails at 503, which is the guard being skipped.
That is the seventh instance this cycle of a test constructing the input its guard assumes.

---

## F139 — an app could lose every nightly sync, silently and permanently (2026-12-23)

Two independent defects that compounded into one failure mode.

**1. The skip was invisible.** `EnqueueCatchupSync` returned `(nil, nil)` when the app already
had a pending or processing job of that type, and the scheduler's `else if job != nil` dropped
it. No log, no counter. Since ADR-059 the nightly is **one orchestrated `full_sync` per app**,
so a skip costs transactions, events, status reconciliation *and* the daily snapshot — and an
app in that state was indistinguishable from an app with nothing to do.

Now a typed `DuplicateActiveJobError` carrying the blocking job. The scheduler logs it at Warn
with the blocking job's id, status and **age** — age is what tells an operator "orphan" from
"currently running" — and counts skips and failures separately in a summary line.

**2. The block was permanent.** `FindActiveByAppIDAndType` matches `status IN ('pending',
'processing')` with **no age bound**, and the periodic sweep scanned `processing` only. A
`pending` row whose Redis item was lost therefore blocked its app for as long as the process
stayed up; only `RecoverOnStartup` cleared it, i.e. a restart.

The periodic sweep now reclaims them. **Membership is checked against Redis, not age alone**:
the full_sync queue has a single worker, so a legitimate backlog leaves rows pending for hours,
and re-enqueueing one of those runs the same sync twice. `queuedJobIDs` reads both lists
(bounded by app count) and a pending row older than 10 minutes with no queue item is
re-enqueued, carrying its `LookbackDays` — 0 would mean a full-history re-fetch (F138).

**Why no test caught either.** `stubEnqueuer` always returned a non-nil job, so the skip branch
had never executed in any test in that package. The new tests are mutation-verified: removing
the sweep call, ignoring Redis membership, dropping the age floor, and zeroing `LookbackDays`
each fail a different test for its own stated reason. One mutation first produced only a
compile error and was redone behaviourally — a build failure proves nothing.

**Not fixed:** `lastRunDate` is still set before the loop, so there is no same-day retry. The
reasoning is in `future.md`; in short, a retry without backoff re-enters on exactly the
persistent condition that caused the skip, and the two fixes above remove the case that made
it matter. F141 (`partial_failure` written by one place, read by none) remains open.

---

## F131 + F136 + F135 — the risk-state pipeline (2026-12-23)

### F131 — an unmodelled status read as healthy

`ParseSubscriptionStatus` returned `ACTIVE` for anything it did not recognise. That is not a
neutral default: ACTIVE takes the days-past-due path, so a status we do not model reports
**SAFE** for any store charged in the last 30 days — the healthiest possible verdict for the
case with the least evidence.

**The live entry point was not where the finding said.** The event mapper
(`GetLatestSubscriptionStatus`) emits a closed set, so nothing unmodelled can arrive that way.
The webhook could: `handleSubscriptionUpdate` assigned `payload.Status` — an unvalidated
external string — straight to the status column. Shopify's `AppSubscription` enum is wider
than ours, and **`DECLINED` is a payment failure**. A declined-payment webhook therefore wrote
a status nothing recognised, which parsed to ACTIVE and left the store SAFE. The test that
proves it reads: *"a declined payment left the store SAFE."*

- `SubscriptionStatusUnknown` exists so "we do not know" is representable; it answers no to
  `IsActive`/`IsFrozen`/`IsPending`/`IsTerminal`, so it cannot be mistaken for a category.
- `NormalizeShopifyStatus` maps Shopify's vocabulary onto ours — `DECLINED`→FROZEN and
  `ACCEPTED`→ACTIVE, matching how the event mapper already treats the equivalent events — and
  reports `ok=false` for anything else.
- The webhook **refuses** an unrecognised status, logs it at Error with the raw value, and
  keeps the last status we understood for the next sync to reconcile. Writing garbage is worse
  than writing nothing: the column then holds a value no classifier can read.

### F135 — two classifiers, closed in the webhook path

The same handler had a hand-rolled risk switch mapping FROZEN to `TWO_CYCLES_MISSED` while the
canonical engine maps it to at least `ONE_CYCLE_MISSED` — a webhook and a sync disagreeing
about the same store. It also had **no default**, so an unhandled status changed `Status` and
left `RiskState` on its previous value. It now calls `RiskFromStatusAndTiming`, per ADR-058.
The other two webhook writes (reinstall → PENDING/SAFE, uninstall → UNINSTALLED/CHURNED)
already agreed with the classifier.

### F136 — the public API served pre-correction data

`ReadModelBuilder.RebuildForApp` runs in `transaction_sync` (Wave 1) and nothing re-ran it
after `status_sync` (Wave 2). So `api_subscription_status` was computed from the pre-correction
rows: a store Wave 2 had just moved to FROZEN was published to **paying API consumers** as
`is_paid_current_cycle: true`, until the next night's Wave 1.

`StatusProcessor` now republishes when `updated > 0` — in the processor rather than in
`full_sync`, so a standalone `status_sync` is covered too. Non-fatal on failure, matching Wave
1, but logged at Warn, because the consequence is consumers continuing to read stale values.

**Still open in F136:** `ApplyEventStatus` does not run at all for a shop with no
`ShopifyShopGID`, on a failed event fetch, or when the events carry no status-relevant type —
in each case the rebuild's timing-only verdict persists and no republish is triggered because
nothing was updated. That is correct as far as it goes, but those three silences remain.

### Verification

Seven mutations, each failing a different test for its own stated reason: reverting the
webhook to `payload.Status` + the old switch (3 tests), restoring `default: return ACTIVE`,
removing the republish, republishing unconditionally, and making a republish failure fatal.

---

## F141 — `partial_failure` was written on every partial sync and observable on none (2026-12-23)

Four defects, and the first makes the other three moot until it is fixed.

**1. The worker overwrote it immediately.** `FullSyncProcessor` ended with
`return p.syncJobRepo.UpdateStatus(..., SyncJobStatusPartialFailure)` under a comment reading
*"worker won't call MarkCompleted for this case"*. `UpdateStatus` returns nil on success, so
`Process` returned nil, so the worker took the success branch and called `MarkCompleted` on the
very next line. The status was written every time and survived never — which is the real reason
nothing read it.

The worker owns state transitions (its own "Bug 3 fix" comment says so), so the processor now
returns `queue.ErrPartialFailure` and the **worker** records the status. A partial failure is
routed before the generic error branch, because it is not a failed job: the parent's own work
succeeded.

**2. A cancelled child counted as success.** The scan matched `SyncJobStatusFailed` only, so a
CANCELLED child — a wave that did not run — still reported the sync clean. It now treats
anything that did not reach `completed` as unfinished, and names the offenders in the error.

**3. A clean recovery was always reported partial.** `RecoverOnStartup` marks a recovered
parent's previous children failed (*"parent recovered — will be recreated"*) before the re-run
recreates them, and `FindByParentJobID` returns both generations. The scan now considers only
children **this run created**, tracked at creation time — not at enqueue time, because an
enqueue failure marks a child failed without adding it to any wait list, and that is a real
failure that must still count.

**4. Nothing reads it.** Half-closed. It is now readable from the job row and the API, and
`SyncJob.isActive` correctly excludes it so polling stops. No client displays it — see
`future.md`; that is a UI decision, not a code fix.

**Verification.** Eight tests across the processor and a real worker pool. Four mutations, each
failing a different test for its own reason: the worker ignoring the sentinel, the processor
restored to set-status-and-return-nil, the scan narrowed back to `failed` only, and the
this-run filter removed. One mutation produced only a compile error and was redone
behaviourally.

---

## F137 — six documents stated the risk rule and all six had drifted (2026-12-23)

The fix is not "update the docs". It is that **one document states the rule and the rest cite
it**, because six independent restatements is what produced six different rules.

`CLAUDE.md` §13 is now normative. Every other document describes only its own layer and links
there.

| File | What was wrong |
|---|---|
| `PRD.md` §5.5 | Headed **"Authoritative"**, with a Go body whose first line was `if sub.Status == ACTIVE { return SAFE }` — an ACTIVE subscription 200 days overdue reported healthy. FROZEN, PENDING and every terminal status absent |
| `docs/developer/07-risk-engine.md` | "The two implementations follow identical logic" (there is one); named `Subscription.ClassifyRisk`, which no longer exists; **taught the fixed 200-day FROZEN bug as intended behaviour**; had the authority backwards (said the service was authoritative — it delegates); wrong chat tool names and wrong endpoint paths |
| `docs/designs/05-risk-and-churn.md` | Restated the deleted engine body as **FACT** with line citations into a function that no longer has that shape; carried PAUSED as an open product question |
| `docs/prds/05-risk-and-churn.md` | Same dead citations; same PAUSED question |
| `docs/api/concepts/risk-states.mdx` | Gave **consumers** a days-only rule that cannot reproduce a FROZEN-but-current store. Anyone who reimplemented it got SAFE for a frozen store charged last week |
| `docs/api/concepts/subscription-status.mdx` | Omitted `UNINSTALLED` and `EXPIRED` — both real values that have always been served |
| `docs/developer/14-webhook-integration.md` | Documented `FROZEN → TWO_CYCLES_MISSED` as expected behaviour; that divergence was fixed earlier today (F135) |
| `docs/diagrams/puml/07-risk-engine-activity.puml` | Pre-ADR-058 shape: FROZEN as a flat short-circuit, UNINSTALLED missing from terminal |
| `docs/developer/glossary.md` | Definitions by day count only |

**PAUSED is closed, not answered.** Two documents carried it as an open product question for
Product/Eng. It is unreachable: `GetLatestSubscriptionStatus` emits exactly ACTIVE / FROZEN /
CANCELLED / UNINSTALLED / PENDING (or `""`), and since F131 the webhook refuses to persist a
status outside the modelled set. There is no decision to make.

**Verified clean, unchanged:** no Flutter string encodes the ladder, and
`marketing/site/lib/kpi-calculations.ts` matches `riskFromTiming` exactly.

**Left alone deliberately:** `prompts.md`, `IMPLEMENTATION_LOG.md`, `verification.md`,
`docs/DERIVATION_FINDINGS.md` and the dated plans. Those are records of what was believed when
they were written. Correcting them would destroy the evidence of why these claims are listed.

**Guard.** `backend/internal/domain/service/risk_doc_drift_test.go` fails if any
non-record document reintroduces one of the three specific false claims, and separately if
CLAUDE.md §13 stops mentioning `RiskFromStatusAndTiming`, `UNINSTALLED`, `AtLeast(timing)` or
`UNKNOWN`. Mutation-verified three ways.

---

## F87 + F88 — the two ways following the DR runbook breaks the rebuild (2026-12-23)

Both are failures of a document, and both needed code as well, because in each case the system
was built to fail quietly in exactly the situation the runbook created.

### F87 — "generate a fresh ENCRYPTION_MASTER_KEY" destroys restored tokens

Correct advice after total loss. Catastrophic after restoring §5's own dump: every
`partner_accounts.encrypted_access_token` row stays in place and becomes **permanently
unreadable**. GCM authenticates, so a wrong key is indistinguishable from corruption. There is
no rotation or re-encryption path — the only recovery is every user re-pasting their Partner
API token, and the symptom is *every sync fails*, which points nowhere near the key.

The contradiction was one-sided: `deploy/.env.example` always said "Only generate a new one for
a fresh DB with no encrypted data". The runbook was written for total loss and never revisited
when §5 added backups.

- §2a now branches explicitly on fresh-vs-restore, in a table.
- §5's Restore block warns **before** the command, because there is no way back after.
- `AESEncryptor.Decrypt` names the cause: the key not matching, the restore scenario that
  produces it, and that GCM cannot distinguish it from corruption. One change covers all four
  decrypt sites.

### F88 — the host boots with no authenticated routes and looks healthy

`firebase-credentials.json` is bind-mounted, gitignored, and in **no database dump**, so a
rebuild from GitHub plus a restore cannot produce it — and §2 never mentioned it. Missing →
`NewFirebaseAuthService` fails → `main.go` warns and continues → `authMW` stays nil → **none**
of the authenticated route groups are registered.

Three things conspired to make that silent, and each is now fixed:

| Was | Now |
|---|---|
| `/health` → `200 ok` | reports `auth`, and **503 degraded** when the router registered no authenticated groups |
| unregistered path → bare `404 page not found` (text/plain), which the client renders as "Connect Your First App" (F53) | **503** with the reason and the file to check |
| boot log at **Warn**, "authentication will not work" | **Error**, naming the consequence — every authenticated route absent — and the fix |

The Revenue API kept serving throughout, because `APIKeyAuthMW` has no Firebase dependency. So
the integrator surface was up while every human-facing route was gone, which is why nothing
looked broken from outside.

**Deliberately still non-fatal.** Refusing to boot would also take down the Revenue API and the
health endpoint an operator needs in order to see what is wrong. Health reports it as degraded
instead, which is what a monitor watches.

`/health` is derived from `authMW != nil`, not from Firebase alone — a missing `userRepo`
produces the same outcome, and the signal should match what the router actually did.

### Also fixed, because it sits in the sections being edited

**F90 (first half)** — §2 said `.env` goes in `deploy/cohost/`. `deploy/cohost/README.md` and
`scripts/backup/install-backup.sh` both use the **repo root**, and the installer exits
`env file not found` otherwise. The runbook also told you to "grep the compose for the full
list" of env values, which surfaces none of the five `BACKUP_*` values, since the scripts read
them and no compose file mentions them. Both corrected; the `ELASTIC_PASSWORD` half is
untouched and still open.

### Still open, same document

F89 (the off-box backup gate is skipped when `BACKUP_REMOTE` is unset — the shipped default),
F92 (§0's loss classification), F93 (the restore test covers 5 of 27 tables, and not
`partner_accounts`). Not folded in: each needs script changes with their own tests, and this
change is already two findings wide.

### Verification

Three mutations, each failing a different test for its own reason: the router never
recognising the missing-auth case, health ignoring the auth flag, and the decrypt error
reverted to `message authentication failed`. One mutation produced only a syntax error and was
redone behaviourally. Backend suite green.

---

## F89 — the backup's most important gate was skipped by its own default (2026-12-23)

`pg-backup.sh` documents that it will not report success unless the archive reached
`BACKUP_REMOTE`, "because a local-only backup is what failed last time". That gate lived
**inside** `if [[ -n "$REMOTE" ]]`. With `BACKUP_REMOTE` unset the block was skipped entirely —
including its `die` — and the run continued to the success heartbeat with the archive on the
box and nowhere else. Which is precisely the state the gate exists to refuse.

`BACKUP_REMOTE` is **empty in `.env.example`**, so that was the shipped default.

- The script now **refuses to start** when `BACKUP_REMOTE` is unset, at preflight, before it
  dumps anything. Unset is not an opt-out.
- `BACKUP_ALLOW_LOCAL_ONLY=1` is the opt-out, for someone who genuinely wants a backup that
  dies with the box. It warns twice and still pings, because at that point it is a choice.
- `.env.example`'s comment said "If this is empty the script warns loudly and keeps going" —
  true when written, and the problem. Corrected.

**Why no test caught it:** `run_case` hardcoded `BACKUP_REMOTE="remote:lg"`, so the unset path
had never been executed by any test. It takes a `REMOTE_OVERRIDE` now.

**Gate 2 had no test either**, while §5 claimed every gate was covered. `gzip -t` guards
corruption between writing and verifying, so the new case stubs `gzip` to compress normally and
fail only `-t`. That stub recursed infinitely on the first attempt — `env gzip` re-resolves
through `PATH`, which starts with the stub directory — and now calls gzip by absolute path.

**Also corrected:** the runbook said `BACKUP_RETAIN_DAYS`. The variable is
`BACKUP_RETENTION_DAYS`. I introduced that error in `ff70464` yesterday while listing the
`BACKUP_*` values for F90 — a wrong name in the list whose entire purpose was that these
values appear in no compose file.

**Verification:** 36 assertions, up from 20. Two mutations: restoring the warn-and-continue
branch fails exit-code, success-heartbeat and failure-ping; removing the `gzip -t` gate fails
five. Both for their stated reasons.

---

## F72 — the one chat tool with no ownership check (2026-12-23)

Every module on the chat surface reaches data through the internal GraphQL, and every
app-scoped resolver calls `authorizeApp`. That is why no executor carries an ownership check:
the gate lives one layer down, and routing through GraphQL is what inherits it.

`trigger_sync` did not route through GraphQL. It called `SyncTrigger.TriggerSync` directly with
a client-supplied `app_id`, so it was the single tool on that surface with no check at all —
and a sync is a **write**: it rebuilds the ledger and spends the owner's Partner API rate
limit. Its sibling `get_sync_status` *does* go through GraphQL and was always safe, which is
what made the gap easy to miss.

**The check is an `app(id:)` query, deliberately.** Not a new code path: that query resolves
through the same `authorizeApp` the rest of the surface uses, so it cannot drift from it.

**`TriggerSyncAll` is gone.** Omitting `app_id` meant "sync every app in the database", from
one tenant's chat message, with no per-caller equivalent to narrow it to. It also had **no
implementation anywhere in the repository** — only the interface line and the call site — so no
`SyncTrigger` could be satisfied and the module could never have been wired. `app_id` is now
required, in the tool schema as well, so the model stops emitting calls without it.

**A demo app is answered, not dropped.** The probe selects `isDemo` because the sync service
refuses demo apps (`refuseUnsyncableApp`), so firing one reported `sync_started` for a sync
that was then silently discarded. It now says the sample app's data is seeded. An existing
guard test — `TestChatModuleQueriesSelectIsDemo` — is what required `isDemo` in the selection;
acting on it rather than merely selecting it was the better way to satisfy it.

**Still unregistered.** `main.go` registers apps, risk, subscriptions, metrics, store_health
and earnings. CLAUDE.md §12 listed `sync/` as part of the design with no indication it was
unwired, which is how F145's pattern reproduces — it now says so explicitly, with a note for
whoever wires it.

**Verification:** three mutations, each failing a different test for its own reason — skipping
the ownership probe, accepting a missing `app_id`, and reading `isDemo` without acting on it.
The last produced only a compile error first and was redone behaviourally. The pre-existing
request-id test needed updating, since the new gate nil-dereferenced its gql-less executor; its
"all apps" subcase went with `TriggerSyncAll`.

---

## F102 — the Razorpay webhook authenticated the whole internet (2026-12-23)

`VerifyWebhookSignature` computed `HMAC-SHA256(secret, body)` and compared it to the header.
With `secret == ""` that is `HMAC-SHA256("", body)` — a perfectly valid MAC that **any caller
can compute**. And an empty secret was the shipped configuration: the handler is constructed on
`RAZORPAY_KEY_ID` plus two repository nil-guards, the webhook secret is **not among those
conditions**, and `.env.example` ships it empty.

Nothing else stood in the way — no middleware, no signature-presence check, no allowlist, no
replay guard. `CreateCheckout` persists the billing row *before* payment and returns the
subscription id to the caller, so an abandoned checkout supplies everything a forged
`subscription.activated` needs.

- `VerifyWebhookSignature` now returns false for an empty secret **or** an empty signature,
  before computing anything. Rejecting is the only safe direction: there is no "unauthenticated
  but trusted" reading of a webhook.
- Startup logs an **Error** when `RAZORPAY_KEY_ID` is set and the secret is not, naming the
  consequence — every webhook rejected, so no subscription ever activates. The secret is
  deliberately *not* a construction condition, because checkout should still work while
  webhooks are being configured; but the resulting silence had to go.
- `.env.example` says it is required and why.

### The test that would have passed for the wrong reason

The first version used the existing `mockBillingSubRepoForHandler`, whose
`FindByRazorpaySubscriptionID` returns "not found" — so the forged event would have been
dropped at the **lookup**, several steps before the signature check, and the test would have
been green while proving nothing.

The fix was a repo that genuinely finds the subscription, plus a **positive control**: the same
forged body, correctly signed against a real secret, must be processed. That control failed
first (a nil `userRepo` panics `updateUserPlanTier`), which is exactly the signal that the
rejection test was not yet load-bearing.

**Unrelated, noted not fixed:** `updateUserPlanTier` dereferences `s.userRepo` with no nil
guard. Unreachable in production — `main.go` gates construction on `userRepo != nil` — so it is
left alone rather than widened into this change.

**Still open from F102's row:** no replay guard, and the handler returns 200 on every path.
Both are deliberate (Razorpay must not retry), but a replay guard is a real gap.

**Verification:** two mutations — removing the guard entirely, and guarding only the signature
— each fail the forgery test for its stated reason.

---

## F96 — a panicked job was stuck forever, and the hardening caused it (2026-12-23)

`defer logging.Recover(ctx, "queue-process-job")` logged the panic and **returned**. Everything
after `processor.Process` is a plain statement, not a defer: `cancelHeartbeat()`, the
`MarkCompleted`/`MarkFailed` branch, and `cleanup`. None of them ran.

`heartbeatCtx` derives from the **pool** context, so the orphaned goroutine kept beating every
10m and extending the lock every hour. Both recovery sweeps `continue` on a live heartbeat, and
`StealLock` is only reached when the holder has none — so the job was **never reclaimed**:
permanently `processing`, lock held forever, 409 on every retry. A panicking *child* also
blocks its parent's `waitForChildren`, and with `FullSyncWorkers=1` that wedges full syncs for
every tenant. Only a process restart cleared it.

It is a **regression**: before `3c81394` added the recover, a panic crashed the process — loud,
and self-healing. The hardening traded that for quiet survival that wedges. `a7117ca`, the same
day, reasons about exactly this trade-off for the *heartbeat* loop and does not carry it one
function across.

Surviving the panic is still right — losing a worker shrinks the pool for the process's
lifetime. Surviving it without releasing anything is not. The recover is now a closure that
cancels the heartbeat first, then marks the job failed with the panic value, then cleans up,
on a fresh context because `ctx` may already be cancelled.

### The test lied twice before it was true

1. **The heartbeat assertion didn't bind.** `cleanup` deletes the heartbeat key, so checking it
   once after a panic says nothing about whether the goroutine is alive. Removing the cancel
   still passed. Fixed by deleting the key and checking whether anything writes it back —
   which needed a test-only cadence override (`SetIntervalsForTest`), since the production
   10-minute beat is unobservable inside a test.
2. **`wp.Stop()` masked the leak.** `heartbeatCtx` descends from the pool context, so stopping
   the pool cancels an orphan as a side effect. The mutation passed a *second* time. In
   production that context lives for the whole process, which is precisely why the orphan
   survives there — so the assertions now run while the pool is still going.

That is three attempts at one mutation before it failed honestly. The lesson is narrower than
"write better tests": a test that tears down the thing whose lifetime is the bug cannot observe
the bug.

**Verification:** four mutations, each failing for its own reason — no heartbeat cancel, no
`MarkFailed`, no `cleanup`, and the original bare `logging.Recover`.

---

## F94 / F82 — one app's revenue was landing in another app's ledger (2026-12-23)

```go
// Pass app GID so the API returns only this app's transactions
if appGID := c.getPartnerAppGID(ctx); appGID != "" {
    variables["appId"] = appGID
}
```

The query declares `($first, $after, $createdAtMin, $createdAtMax)`. The `transactions(...)`
field takes **no app argument**, and the string `appId` appears nowhere in the query. The
variable was sent, accepted and ignored — so every request returned the **organization's entire
transaction stream**, and `parseTransaction` stamped each surviving node with the **caller's**
appID.

Within one partner org, every app's ledger therefore contained every other app's transactions:
MRR, usage revenue and earnings all inflated, with no error anywhere.

`entity.FilterTransactionsByApp` exists, its doc comment says *"The Shopify Partner API returns
transactions for all apps in the org, so callers must filter to the requested app"*, and it had
**zero callers tree-wide**. The hazard was written down and the guard against it was dead code.

- The misleading variable and comment are gone, replaced by a note that there is no
  server-side filter to ask for.
- Each page is filtered on the `app { id }` the node itself carries.
- A missing context GID **fails closed**. Both production callers set it, so this can only
  fire on a new caller that forgot — which is when it should.

### The existing tests asserted the bug

`TestFetchTransactions_Success` expected **2 transactions** from a fixture whose two nodes
belong to different apps. Not an oversight in the test so much as the same misunderstanding,
written twice. The fixtures turned out to be internally consistent (`App/99` for both), so once
the tests supply the GID production always supplies, the counts still hold — and a new test
serves a genuinely mixed stream and asserts the other app's $999 charge is excluded.

**Also noted:** the new test fails if the query ever gains a real `appId` argument, so a future
server-side filter is a deliberate revisit rather than silent redundancy.

### F82's remaining half

Tenancy no longer rests on Shopify honouring a variable it ignores. But `Transaction.PartnerAppGID`
is still **dropped before persistence** — no `partner_app_gid` column exists in any migration —
so the filter cannot be re-verified from stored rows. That needs migration 000052 and is
deferred alongside F70 until after the host rebuild, since seven migrations are still
unexecuted.

**Verification:** two mutations — removing the filter (3 transactions instead of 2) and letting
a missing GID pass through — each failing for its stated reason.

---

## F76 — the finding was right about the code and wrong about the consequence (2026-12-23)

F76: *"Any unrecognised Partner API `__typename` becomes recurring revenue"* — `inferChargeType`
ends `default: return ChargeTypeRecurring`, so a charge type Shopify adds later is silently
counted as MRR.

The code is exactly as described. The consequence is not.

`app { id name }` is selected **only inside the five fragments** the query requests
(`AppSubscriptionSale`, `AppUsageSale`, `AppOneTimeSale`, `AppSaleAdjustment`, `AppSaleCredit`).
A node of any other type therefore arrives with `__typename` and nothing else — and
`parseTransaction` returns nil on `node.App == nil` at its first line, **before**
`inferChargeType` is called. So a new Shopify revenue type is **silently dropped**, not
inflated: the ledger *understates*, and nothing explains the gap.

Opposite direction, same silence. Both halves fixed:

- **The drop is now logged** at Warn, naming the `__typename` and the transaction GID, so a new
  revenue type is noticed rather than quietly missing.
- **The default returns `ONE_TIME`**, not `RECURRING`. The branch is unreachable today, but it
  becomes reachable the moment someone adds a fragment and forgets the mapping — and RECURRING
  is the single answer that corrupts MRR, which CLAUDE.md §7 requires to be recurring charges
  only. ONE_TIME keeps real money in total revenue while keeping it out of the recurring
  figure. No fifth `ChargeType` was added: that is a core value object and §6 says to confirm
  first.

**The bug-pinning test did its job.** `TestInferChargeType_UnknownTypenameSilentlyBecomesRecurring_F76`
asserted the broken behaviour on purpose and said *"If F76 is ever fixed, this test should fail
and be rewritten — that failure is the point."* It failed. It is rewritten, and it records what
the original finding got wrong so the next reader is not misled the same way.

**Verification:** two mutations — restoring the RECURRING default, and dropping without the log
— each failing for its stated reason.

---

## F75 + F80 — the same story from both ends (2026-12-23)

**F80: the install and uninstall webhook handlers can never match an app.** Both called
`FindAllByPartnerAppID(ctx, event.AppID)` against a column holding `gid://partners/App/N`.
The field was documented *"Shopify app GID"* and **no caller ever put one there**: four
handlers set `X-Shopify-Webhook-Id` (the delivery UUID) and the generic handler set
`X-Shopify-API-Version` — under a comment admitting *"We'll use shop domain to look up app"*.
So the uninstall handler's soft delete, lifecycle event and churn notification were all
unreachable.

**F75: a rebuild resurrects a soft-deleted store.** `deleted_at = EXCLUDED.deleted_at` sits in
the upsert's SET list and `entity.NewSubscription` leaves `DeletedAt` nil, so every sync wrote
NULL and cleared the marker.

They are the same story: F80 means nothing ever soft-deletes, which is the only reason F75 has
never been observed. Fixing either alone leaves the pair broken.

### What is fixed

- **F75, properly.** `deleted_at = COALESCE(EXCLUDED.deleted_at, subscriptions.deleted_at)` —
  a sync cannot clear a deliberate soft delete, while an explicit delete still applies and the
  reinstall webhook's `Restore()` still clears it. Guarded by a SQL-text test, in the style of
  `migration_retry_safety_test.go`, because the defect is one token in a string the Go tests
  never execute.
- **F80, partly.** `AppID` is renamed `WebhookID` so the delivery id cannot be mistaken for an
  app identity again, and both handlers route through `appGIDFromWebhook`, which returns `""`
  and logs — with the shop, the topic and `blocked_by: F74`.

### What is NOT fixed, and why

The handlers are **still inert**. The tempting fix is to resolve by shop domain, and it is
wrong: one shop can have installed apps belonging to several partner accounts, so
soft-deleting every subscription for a domain is a **cross-tenant write** — the same class of
bug as F72 and F94, introduced while fixing a different one.

Giving webhooks a real app identity is F74 and needs a product decision: a per-app webhook URL,
or a registration that records which app each URL serves. One of those requires reconfiguring
webhooks in the Partner dashboard, which is not mine to choose.

So this change buys the honest version of the current state: the gap is named, logged and
tested, and the resurrection behind it is fixed so that uninstall actually sticks the day F74
lands.

**Verification:** two mutations — restoring `deleted_at = EXCLUDED.deleted_at`, and making the
identity gap silent again — each failing for its stated reason.

---

## F79 — the Revenue API read model only ever grew (2026-12-23)

`rebuildSubscriptionStatuses` upserted and never pruned. `DeleteByAppID`, commented *"for
rebuild"*, had zero callers.

Since ADR-054 made `shopify_gid` mutable on the write model, **every plan change stranded a row
under the retired GID**. The table's only unique index is `(app_id, shopify_gid)` and the
domain is indexed non-uniquely, so after one plan change two rows share
`(app_id, myshopify_domain)` — and two of the four public read paths are then wrong for any
store that has ever changed plan:

| Read path | Behaviour with a duplicate |
|---|---|
| `GetByDomain` | single-row `QueryRow` with **no `ORDER BY`** — Postgres picks |
| `GetByDomains` / `GetByAppID` | return the store **twice**, two different risk states, no way to tell which is current |
| `GetByShopifyGID` | correct with the current GID, stale with the retired one |

All HTTP 200, no staleness signal, to paying API consumers.

**Fix:** a new `DeleteStaleByAppID(ctx, appID, keepShopifyGIDs)` removes rows the current
rebuild did not produce, called straight after the upsert.

Two decisions worth stating:
- **Prune after, not delete-then-insert.** Deleting first leaves a window where the public API
  sees an empty read model.
- **A failed prune is non-fatal.** The fresh rows are already written and correct; stale
  duplicates persisting is the pre-existing behaviour, so failing the whole rebuild would be a
  regression. It logs at Error naming the consequence.

An empty keep-set deletes every row for the app — `<> ALL('{}')` is true for all rows — which
is the right answer for an app with no subscriptions, and is tested rather than left as an
accident of SQL semantics.

**The usage model is not affected.** Its rows are keyed on the usage-record GID, which is
immutable per transaction, so they do not accumulate the way a mutable subscription GID does.
`DeleteBySubscriptionID` still has no callers; left alone.

**Verification:** three mutations — no prune, a keep-set truncated to the first GID (which
would DELETE live rows), and a fatal prune failure — each failing for its stated reason.

---

## F129 — the retry-safety guard only looked at a third of the problem (2026-12-23)

F128 established that a migration interrupted mid-run leaves golang-migrate's version dirty and
the retry fails with *"already exists"* — recoverable only by editing `schema_migrations` by
hand, which §12 of `docs/GCP_SETUP_LOG.md` documents because it has already happened here.

The guard written with F128 matched **`ADD CONSTRAINT` in `*.up.sql`**. Two whole categories
sat outside it:

| | Before | After |
|---|---|---|
| `CREATE INDEX` | **70 of 84** unguarded, across 28 files | all 84 carry `IF NOT EXISTS` |
| `*.down.sql` | never scanned | scanned; 45/48/49 were the original F128 shape |

The down files are the sharper half. Each dropped a *differently named* legacy constraint and
added one whose own name was never dropped — exactly the pattern F128 was about, surviving
because nothing looked at rollbacks. **A dirty `down` is the harder state to recover from.**

Unlike `ADD CONSTRAINT`, `CREATE INDEX` *has* an `IF NOT EXISTS` form, so that half was one
token per statement. No `CONCURRENTLY` anywhere, so the rewrite was safe to apply mechanically;
the diff is index clauses plus three `DROP CONSTRAINT IF EXISTS` lines and nothing else.

**The guard now scans both directions** and has a second test for indexes. Including down
files took the constraint check from 8 statements to 11 — three that had never been examined,
all three of which were broken.

**Timing:** this matters for the host rebuild. Migrations 000045–000051 have never been
executed, so they are about to run for the first time on a fresh box — the moment an
interrupted run is most likely and least convenient.

**Verification:** two mutations — un-guarding one `CREATE INDEX`, and removing one down file's
`DROP CONSTRAINT` — each caught by its own test, the second proving the down-file scan is real
rather than nominal.

---

## F93 — the restore test verified 5 tables of 27 (2026-12-23)

`restore-check.sh` is the only thing that turns a backup from a hypothesis into a fact. It
checked `users`, `apps`, `subscriptions`, `transactions`, `daily_metrics_snapshot` — and
**`partner_accounts` was not among them.** That is the table holding the encrypted Shopify
tokens: the one F87 can render permanently unreadable, and the one whose loss means every
developer re-connects their Partner account.

A hardcoded list also rots. Every migration that adds a table adds one the list does not know
about, silently.

**The expected set now comes from the live database** (`pg_tables`), so a new migration is
covered the day it ships, and a table that exists live but not in the restore fails the test —
which is exactly the "incomplete dump" case the script exists to catch. On top of that:

- the critical five (`partner_accounts` first) report row counts, because a table existing is
  not the same as it holding data;
- `partner_accounts` fails the test if it is empty while the live database has rows.

If the live table list can't be read, it falls back to the critical set and says so, rather
than silently checking nothing.

**The test harness couldn't express the bug.** Its docker stub answered every query
identically, so it could not represent "the live database has this table and the restore does
not" — part of why five-of-twenty-seven went unexamined. It now distinguishes live from scratch
by the `-d` database name. 11 assertions became 17.

**Verification:** two mutations — reverting to the hardcoded five, and dropping the
`partner_accounts` emptiness check — failing 3 and 2 assertions respectively.

**F92 remains open:** §0's loss classification is still incomplete (nine unrecoverable tables
unlisted, and `daily_metrics_snapshot` needs a fourth class — CLAUDE.md §9 calls it a
never-deleted audit trail while `ResetAppData` deletes it by `app_id` and an `ON DELETE
CASCADE` is a second path). That is a documentation and product-semantics question, not a
script change.

---

## F105 / F106 / F107 — the billing state machine (2026-12-23)

Three findings in one subsystem, and the first two are the same shape: a status transition that
nothing performs.

### F105 — a recovered payment never left HALTED

`ACTIVE` was assigned in **exactly one place tree-wide**, reachable only from
`subscription.activated`. `handleCharged` called `UpdatePeriod` and nothing else. So:

1. `subscription.activated` → ACTIVE
2. card fails → `subscription.halted` → HALTED
3. **retry succeeds** → `subscription.charged` → period advances, status stays **HALTED**

Three surfaces then disagreed about the same paying customer: `GetBillingStatus` filtered
`status = 'ACTIVE'` and answered `{"plan":"FREE","status":"NONE"}` — telling them they had never
subscribed, with no amount and nothing to retry from — while `/api/v1/me` still reported their
paid tier and `/admin/billing` reported HALTED. No notification path references billing at all,
so the customer was told nothing.

Both halves fixed: a successful charge **activates** (a charge is proof the subscription is
live), and `GetBillingStatus` falls back to the newest subscription and reports its real status
rather than treating "not ACTIVE" as "never existed". A genuinely subscription-less user still
reads FREE/NONE.

### F106 — `COMPLETED` was a status nothing wrote

`subscription.completed` was not among the five routed events and nothing assigned the status
anywhere, so a subscription that ran its course hit the *unhandled* branch and the row stayed
ACTIVE **and entitled**. Subscriptions are created with `TotalCount: 120`, so this arrives
eventually for any subscription that is never cancelled. Now routed, with `Complete()` and a
drop to FREE — the same treatment as cancellation.

### F107 — a plan refusal reported as a team-size refusal

`ConfigureWebhook` returned `ErrMemberLimitReached` when the plan has no webhooks, with a
comment beside it admitting as much. **Worse than the finding says:** the handler mapped *every*
error from it to `500 "failed to configure webhook"`, so the caller could not tell "upgrade your
plan" from "something broke" — not even the 402 the member-limit path gives.
`ErrWebhooksNotInPlan` is now its own value and the handler maps it to 402.

### Verification

Four mutations, each failing for its stated reason: `handleCharged` back to `UpdatePeriod`,
`subscription.completed` unrouted, `GetBillingStatus` back to FREE/NONE, and
`ErrWebhooksNotInPlan` aliased to `ErrMemberLimitReached`.

**Two of my own mutations missed first and had to be redone.** The `UpdatePeriod` one replaced
the string's first occurrence, which is in `handleActivated` — so it broke activation instead of
charging, and the test passed. The alias one didn't match the gofmt-aligned declaration at all.
A mutation that doesn't apply is indistinguishable from a test that doesn't bind, so both were
re-run scoped to the right place.

---

## The billing & entitlement cluster — F101, F103, F104, F108, F109, F110 (2026-12-23)

Six findings, one branch, **one commit each** so any single fix reverts alone. Planned in
`docs/superpowers/plans/2026-12-23-billing-entitlement-cluster.md`.

Writing the plan was what made the batch worth batching: it surfaced that **two of the six were
not mechanical**. F103 and F104 are shipped surfaces with nothing behind them, and the obvious
fix — delete — was wrong, because both are planned features. Asked, and told so. Neither is
deleted and neither is built; each is made to stop implying it works.

| | What it was | What changed |
|---|---|---|
| **F110** | A user with no org loaded was told *"Your STARTER plan allows 1 app"* | Absence and `""` are both FREE; the copy names a tier only when one is known |
| **F101** | `/metrics/aggregate` had **no tier check at all** — the PRO gate was a hidden Flutter chip | 402 below PRO, **fails closed** with no org |
| **F108** | A refund event exited at *"Billing subscription not found"* | Event type decided before the subscription is unmarshalled |
| **F103** | 200 with *"Insights are generated daily after your first sync"* — nothing generates them | 501, gated on `WithGenerator()` (ADR-061) |
| **F104** | `CanUseSSO` with zero callers, reading as a live gate | Documented unshipped; semantics pinned for whoever ships SSO |
| **F109** | Three ADRs reading "Accepted" while substantially false | Annotated in place with what does not exist; tier set guarded by a test |

### What each fix was *not* allowed to be

- **F110** stops at the live app. The Bloc app's `PlanTier` has **no `free` value** — `free` is
  an alias for `starter`, `starter.displayName` is "Free", `starter.isFree` is true — so
  changing its default alone is a **no-op**, and shipping a no-op as a fix is the thing this
  whole cycle has been removing. Deferred with the reason.
- **F108** stops at the structural half. Recording refunds needs a column, and migrations
  000045–000051 have never executed; an eighth untested migration is worse than waiting.
- **F103** keeps the route. Removing it would have to be undone; wiring `AIInsightService` is a
  product commitment with a recurring AI bill.

### Three honest limits

1. **F101 gates on the org's plan tier, which is not coupled to billing status.** A PRO org
   whose subscription HALTs still passes. Recorded in the code; changing it is a product
   decision about whether entitlement follows payment.
2. **F103's client-side safety is established by reading code, not by a test.**
   `InsightsService.fetchInsights` catches every `DioException` and returns `[]`, so the 501
   renders as today's empty state — but `ApiClient` installs an auth interceptor calling
   `FirebaseAuth.instance`, so any request-level test needs Firebase bootstrapped. I wrote that
   test, found it needed Firebase, and **deleted it** rather than leave it skipped or fake it.
3. **F104 is "addressed", not fixed.** Nothing calls `CanUseSSO`. The finding closes because the
   misleading part is gone, not because SSO works.

### Verification

Every behavioural change mutation-verified; eight mutations across the six, each failing for its
stated reason. Two of mine had to be redone — one produced only a compile error, one replaced an
identical string in the wrong function (`handleActivated` instead of `handleCharged`). A
mutation that does not apply is indistinguishable from a test that does not bind, which is why
each one's failure message is read rather than just its exit code.

---

## The TEST_PLAN accuracy cluster — F99, F111, F113–F117 (2026-12-23)

`TEST_PLAN.md` already carried an honest banner from the 2026-12-21 audit saying *"a ✓ in this
file does not, on its own, mean the behaviour is covered"* — and then presented **597 bare ✓s**.
A reader scanning one row saw a tick. The work was moving the truth out of the banner and into
the rows it is about, using the annotation pattern the file already used at RC-004.

| Finding | Rows | Now |
|---|---|---|
| F114 | O-001…O-007 | struck through, **DELETED CODE** — the flow went in `76dc996` and the rows outlived it by one commit |
| F115 | Q-080…Q-084 | **NOT TESTED — needs a DB harness**: `ErrStatusConflict` is in zero test files, and every `MarkFailed` in a test is a mock, one of them literally `return nil`. A mock cannot return a conflict its SQL never ran |
| F116 | Q-024, Q-062 | ✓ **mechanism only**, with the untested configuration named — the intervals are passed *equal* in every test, and no test advances miniredis time |
| F113 | FW-065 | corrected: the row said "Form hidden", its test is named `shows Manual Token section even when role not loaded` |
| F117 | §10 | a table of which chat modules have tests — four of the six registered have none |
| F99, F115 | Q-034, Q-090 | genuinely covered **as of today**, by the F141 and F139 fixes, with files cited |
| F111 | banner | a dated record of all the above |

### Two things I refused to do

- **Re-estimate the sampled percentages.** They were measured with a recorded seed over the file
  as it stood on 2026-12-21. Restating them without re-drawing the sample would be precisely the
  failure this file documents.
- **Delete the stale rows.** The history of what was once believed tested is the useful part.
  Struck through, not removed.

### The guard, and how it defeated itself

`TestPlanNamesNoDeletedSymbols` fails if TEST_PLAN names a backticked Go- or Dart-shaped
identifier that exists nowhere in the tree. That is exactly the F114 / RC-004 class, and it is
the only part of the ✓ column a scan can honestly check.

**It took three attempts, and CI caught the one I missed.**

1. The first version's doc comment named the four deleted OAuth functions as its motivating
   example. The scan reads every `.go` file, so it found them **in itself** and concluded they
   existed — the guard passed while TEST_PLAN still claimed `StartOAuth` was real. A guard that
   cites the thing it forbids will always find it.
2. The fix was to skip its own file. That broke differently, and **CI found it, not me**: the
   banner cites the test *by name*, and the only definition of that name is in the file being
   skipped. A guard that excludes itself cannot vouch for itself.
3. The working version names nothing it forbids and skips nothing. Except the comment explaining
   that still named one of them, which a third mutation caught.

**Why the local run missed step 2:** `go test` reported `ok (cached)`. Go's cache keys on Go
source and declared inputs, not on an arbitrary file a test reads at runtime — so editing
`TEST_PLAN.md` does not invalidate it. Every re-verification of this guard now uses `-count=1`.
That is a general trap for any test that asserts against a non-Go file.

Two limits stated in the banner rather than implied: the guard makes **no** claim about whether a
✓ means tested, and **nothing** detects the reverse drift — a row marked NOT TESTED that later
gains a test stays marked.

---

## The sync-pipeline honesty cluster — F95, F97, F98, F100 (2026-12-23)

Four findings, one theme: a job's record of itself was wrong in four directions. Planned in
`docs/superpowers/plans/2026-12-23-sync-pipeline-honesty.md`; one commit each.

**F100(c) is the only one that corrupted data.** `CountInstalls([])` returns `(0,0)` by
construction — `CountLifecycle` over an empty slice yields a zero-valued struct — and
`event_processor` wrote it whenever it differed from the stored value. **One empty fetch turned
"500 installs" into "0", on a sync that then reported `completed`.** The comment beside that
write explains the targeted single-column update exists so a minutes-long job cannot clobber a
user-set column; `install_count` is the column it failed to protect.

| | Was | Now |
|---|---|---|
| **F98** | `store_sync` persisted `len(newDomains)`; every-fetch-failed stored `500/500 completed` | persists the fetched count, and has the failure counter it never had (F100b) |
| | `status_sync` persisted `len(subscriptions)` regardless of its tallies | persists `len(subscriptions) - failed` |
| | `full_sync` wrote an identical `6/6` on the partial and clean paths | partial persists `totalChildren - len(unfinished)` |
| **F97** | the final message died two ways: cleanup deleted the Redis key, and the overlay was gated on `processing` | `Forget` leaves the key to its 2h TTL; the overlay applies whatever the status |
| **F95** | cancelled children got a Redis flag and no status, leaving `processing` rows with no heartbeat — the exact signature both sweeps reclaim | `cancelled` written to every non-terminal child and from the worker's cancelled branch |

### The test harness was the bug, again

All three F98 tests **passed for the wrong reason**, and only the mutation run showed it.
`setupRedis` builds the `ProgressTracker` with **its own** `newMockSyncJobRepo()`, not the one
handed to the processor — so every progress write landed in an object the assertions never read,
`total` was always `0`, and the assertions were guarded on `total > 0`, which skips entirely at
zero. Two failure modes stacked: a helper that silently constructs its own dependency, and a
guard that makes the vacuous case invisible.

`setupRedisWithRepo` binds both to the same repo and the vacuity check is now explicit
(`t.Fatal` when `total == 0`). The original `setupRedis` is still there and will do this again.

**Four of the eleven mutations in this batch needed redoing** — three produced only compile
errors, and one (F95's worker branch) passed because **no test covered that branch at all**,
which is itself the finding's point. A mutation that does not apply looks exactly like a test
that does not bind.

---

## The lookup-determinism cluster — F73, F78, F83, F86 (2026-12-24)

Three queries that assumed a uniqueness they do not have, and one tracker entry that said the
opposite of the code. One commit each.

**F78 is the one a user would notice.** `app_events.shopify_shop_gid` holds the shop's
**domain** when it has a subscription, else its name, else the GID. The handler resolves a
domain to shop GIDs *via subscriptions* — which succeeds exactly for shops that have one, i.e.
precisely the shops stored under their domain. The repository joined those two conditions with
an **`else if`**, so resolving any GID dropped the domain term: **a charged shop's events never
matched.** The comment called the ILIKE branch a *"fallback … e.g. no subscriptions yet"*,
which is backwards, and the same false claim ("stores GIDs, not domains") sat in
`event_handler.go` and `IMPLEMENTATION_LOG.md`. The branch that was removed as redundant was
the one that worked.

**F83** — `shopify_gid` is unique only per app since migration 000045, and `GetByShopifyGID` was
a single-row `QueryRow` with no `ORDER BY` and no `LIMIT`, with the access check run against
whichever row came back. Now scoped to the caller's apps, as the batch sibling already was.

Two answers are preserved deliberately: another org's GID reads **not found** (a refusal would
confirm it exists elsewhere, and the batch path already answers not_found), while the caller's
**own demo app** still reads **access denied** — they own it, so there is nothing to conceal.
That second distinction was argued in a comment on the demo test, and keeping it is why
`getUserAppsIncludingDemo` exists. Flattening it would have been easier and worse.

**F73** — `FindByOrgID` had no ordering, and that resolution is what every tenant check depends
on. Stable now; *which* account matters less than it being the same one each call.

**F86** — the tracker said `partnerAPIVersion` "is currently `2025-07`" and bumping was "not
urgent". It is `2026-04`, and 2025-07 now 404s with `Invalid API version`.

### The guard poisoned itself, again

`TestFindByOrgID_IsDeterministic` greps the function for `ORDER BY` — and **my own comment
explaining why an ORDER BY is needed contains those words**, so the assertion passed with the
clause deleted. Only the mutation showed it. `funcBody` strips `//` comments now.

That is the second time in two days a guard matched its own prose: the TEST_PLAN symbol guard
named the deleted functions it forbade. **A text-matching guard must not be allowed to read its
own explanation.**

---

## F70 + F84 — the guard that was scoped not to look (2026-12-24)

**F70** is the third instance of the defect ADR-048 found: a read-model upsert conflicting on
`shopify_gid` over a globally unique index, so when the same GID appears under two LedgerGuard
apps one app's rebuild silently overwrites the other's row. Subscriptions were fixed by ADR-048,
transactions by migration 48 — and `api_usage_status` was left, because it has **no `app_id`
column at all** and CLAUDE.md §6 says to confirm a schema change first.

Migration **000052** adds `app_id NOT NULL`, backfilled from `subscriptions` via the existing
`subscription_id`, and moves the unique index to `(app_id, shopify_gid)`. `NOT NULL` is load-
bearing: Postgres treats NULLs as **distinct** in a unique index, so a nullable `app_id` would
leave `(NULL, gid)` rows never conflicting — the bug would survive for exactly the rows that
could not be placed. Rows whose subscription is gone are deleted; it is a CQRS read model and
`RebuildForApp` repopulates it.

The entity, both upserts, every SELECT, both scanners and the builder carry the column. The
reads matter as much as the writes: without them `AppID` would be `uuid.Nil` on every read, and
a future scoped query would compare against nothing.

### The guard knew, and was scoped not to look

`TestUpsertsAreScopedByAppID` existed to stop exactly this. Its own doc comment read:

> *"The scan is package-local by design and does not reach
> internal/revenue_api/.../usage_status_repository.go, which still has the same unscoped upsert
> on a table with no app_id column at all — tracked as F70."*

**That is why F70 survived the fix for F4.** The guard named the second instance, pointed at the
finding, and was scoped out of reach of it. It now walks the whole backend tree — 286 files — so
a third package cannot hide the same way.

Proved by mutation in both directions: reintroducing the global key fails the widened guard, and
**narrowing the guard back to its own package makes it pass with the bug present.** The second
mutation is the one worth keeping.

### Three times in one day

My own comment on the fixed upsert quoted the forbidden clause, so the guard fired on the
explanation — the third text-matching guard in two days to match its own prose (the TEST_PLAN
symbol guard named the deleted functions; the `ORDER BY` guard matched the comment explaining
the `ORDER BY`). The comment now says what the clause means without spelling it, and says why.

### F84 — deliberately half-fixed

`partner_accounts.partner_id` has a plain index and no unique constraint, and `FindByPartnerID`
was a single-row `QueryRow` over it. The ordering is fixed. The **constraint is not added**:
whether two LedgerGuard users may each connect the same Shopify Partner org is a product
question, and a migration answering it would start failing inserts that work today. Recorded in
`future.md`, with `TestPartnerID_HasNoUniqueConstraint` to reopen the question rather than let a
future migration settle it silently.

---

## F91 — the fee baseline was a guess made once, about something that moves (2026-12-24)

The finding named two disagreeing defaults for `apps.revenue_share_tier`. There were **four**:

| Where | Said |
|---|---|
| `entity.NewApp` | `SMALL_DEV_0` (0%) |
| migration 000017's column default | `DEFAULT_20` (20%) — **dead code**, the INSERT always binds the column |
| every `SELECT` | `COALESCE(revenue_share_tier, 'DEFAULT_20')` — so NULL read back as 20% |
| `RevenueSharePercent()` | 20% for anything unrecognised |

The Fee Audit compares Shopify's real deductions against that baseline, so a wrong one makes
the report shout about a discrepancy the baseline invented.

### The question that changed the fix

Asked which default was right. The answer from the user was a better question: *what about
someone who moves into the Shopify-cut stage?*

That kills the premise. **The tier is not a property of the app — it moves.** A developer
crossing $1M lifetime goes from 0% to 15%, so any value stored at connection time is wrong for
them from that day on. Picking a better default would have shipped the same bug with different
numbers.

And lifetime gross alone cannot decide it either: 0% vs 20% turns on whether the developer
registered for the Reduced Revenue Share Plan, which the Partner API does not expose.

**What it does expose is the answer.** Every transaction already stores `ShopifyFeeCents` — what
Shopify actually took. So the tier is *inferred* from the observed rate:

- `< 5%` → SMALL_DEV_0 · `< 17.5%` → SMALL_DEV_15 · `< 25%` → DEFAULT_20
- otherwise **UNSET** — above 25% is not a Shopify rate, so it refuses rather than rounding down
  to one. Bands are wide because refunds and rounding move the effective rate a point or two,
  and the real rates are 15 apart.

### Override, not replacement

The column stays, as an explicit override for negotiated terms (the user's call). Resolution is
**override → observed → unknown**, and the Fee Audit now reports `tier_source` so a reader can
tell whether the number it compared against was itself a guess.

`UNSET` answers 0% from `RevenueSharePercent()`, not 20% — returning 20 made "we do not know"
indistinguishable from "they are on the 20% tier", which is the same silent default one layer
down. A rate cannot express "unknown"; callers check `IsValid()`.

**Already honest, left alone:** `GetMonthlyProfitBreakdown` was computing `detected_fee_pct`
from the real deductions and reporting `tier_matches` all along. It gains `tier_source` and
nothing else.

**Verification:** three mutations — restoring the SMALL_DEV_0 guess, making UNSET report 20%,
and rounding an impossible rate down to DEFAULT_20 instead of refusing — each failing for its
stated reason.

---

## F92 — the snapshot table was documented as the opposite of what it is (2026-12-24)

Four documents called `daily_metrics_snapshot` an immutable, never-deleted audit trail.
Four code paths overwrite or delete it, and one of them does so on **every sync**.

`docs/DISASTER_RECOVERY.md` §0 took the claim furthest: it listed the snapshot history as
a **permanent accepted loss**. The recovery plan was mourning a table that a re-sync
rebuilds — while saying nothing about the audit logs, the webhook-written
`subscription_events`, or the API keys, which are the things that genuinely do not come
back. Wrong in both directions.

### Resolved as: derived cache. The docs change, the code does not.

Re-derivability is the load-bearing property. It is what lets the DR plan say "re-sync it"
rather than "restore it", and what makes the nightly full-series overwrite safe. Enforcing
the old rule instead would have meant giving that up: a write-once table is one you must
back up, and one whose history can never be corrected when the derivation improves.

### The fourth loss class

§0 had three classes — safe / lost / rebuildable. The snapshot needs a fourth:
**re-derived differently**.

`RefreshTodaySnapshot` writes today's row from the status-reconciled subscriptions; the
next sync's backfill overwrites it with the timing-only derivation, since the replay knows
only charge recency. The backfill's loop runs to the latest transaction date, so a day is
rewritten exactly when a transaction lands on or after it — for an app still transacting,
a reconciled day is reverted only once a transaction dated on or after it exists — so with
monthly charges the recent days keep their corrected values until the next charge, then
revert in a block. The series is a **mix** of the two derivations and a row does not record
which rule produced it. (Corrected 2026-12-24: the first version of this entry said "about
a day", which was too absolute and told a friendlier story than the code does.)

**So trends older than ~a day are charge-recency-only.** A store Shopify reported FROZEN
or CANCELLED enters history only once it is also late on a charge. Pre-existing behaviour;
it had simply never been written down anywhere.

### What the fix does not license

The overwrite is safe; a narrow input window is not. Each day is cumulative over the
transactions up to it, so a two-day lookback yields wrong rows, not fewer rows.
`SnapshotProcessor` keeps ignoring `payload.LookbackDays` — the comment there previously
justified that guard by the audit-trail rule, which was the wrong reason for a right rule.

### Evidence, and its limit

`TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays` runs the replay twice, the
second time with three more stores' worth of later history, and compares every field of
every shared day. Mutation-proved: feeding each day the whole transaction set instead of
the cumulative prefix fails it.

It does **not** catch a wall clock creeping into the historical path — both replays happen
milliseconds apart, so `snapshotDate` replaced by `time.Now()` produces the same wrong
answer twice and the test stays green. Found by mutating, after the test's first draft
claimed in its own comment to cover exactly that. The claim is now corrected in the
comment rather than quietly dropped, and the clock seam that would close it is in
`future.md`.

**Files:** CLAUDE.md §9, `docs/DISASTER_RECOVERY.md` §0, DATABASE_SCHEMA notes 1 and 4,
`migrations/000054` (+ a forward-pointer in `000006`), `entity/daily_metrics_snapshot.go`,
`sync_service.go`, `snapshot_processor.go`, DECISIONS ADR-062, TEST_PLAN C-005.

---

## F143 (second attempt) and F73 (completion) — two fixes that had moved rather than landed (2026-12-24)

Both of these were marked ✅ FIXED. Review during the derivations refresh found they were not.

### F143 — the badge was fixed; the assertion moved one line up

The first fix removed a hardcoded `isCurrentTier: true` from the static published schedule,
so the tier *list* stopped claiming a tier. The screen went on claiming one, because the
provider read:

```dart
tiers.firstWhere((t) => t.isCurrentTier, orElse: () => tiers.first)
```

`tiers` falls back to that same static schedule whenever the API returns empty — and
`EarningsService.fetchTiers` returns empty on **any** `DioException`, swallowing it. So a
failed `/api/v1/tiers` still rendered **"Small Developer / 0%"** in a card headed *Current
Tier*, with a green success badge.

**An `orElse` is a fabrication wearing the syntax of a default.** A guard on the data could
never have caught this: the fabrication was in the *selection*, not in the rows.

`currentTier` is now `RevenueShareTier?`. The card renders *Not available / Unknown* with a
neutral badge and says plainly that the rates below are Shopify's published schedule, not a
statement about the reader's account. `calculateFees` returns null rather than computing a
"net earnings" figure from a guessed rate — arithmetic makes an assumption look derived.

The server already ships `current_tier` on the earnings payload and nothing reads it. Wiring
that is the real completion and is the obvious next step; until then, absence is honest.

### F73 — two of three finders

`FindByOrgID` and `FindByPartnerID` were ordered. **`FindByUserID` was not**, over a plain
non-unique index, and it is live in four paths — `handler/app_lookup.go`'s
`resolvePartnerAccount` fallback, both revenue_api status services, and the notification
scheduler. Every tenant check downstream inherits whatever it resolves.

**Why it survived:** the fix shipped one hand-written guard per finder, written from the
finding's *title* (which named the org path) rather than from the file. So the third finder
had no guard, and nothing noticed.

The replacement **discovers** the finders: any method on the repository returning a single
`*entity.PartnerAccount` and owning its own `SELECT` must order and limit, or be listed as
unique-by-construction with the migration that makes it so. It found a fourth match on its
first run — `scanOne`, which takes its query as a parameter — a true positive by signature
and a false one in substance, which is why the predicate became "owns a SELECT".

Mutation-proved both ways: reverting `FindByUserID`'s ordering fails it, and so does adding
a brand-new unordered finder — the case no named guard could ever cover.

**The pattern across both:** a fix verified against the finding's description rather than
against the code it describes. F143's description said "hardcoded badge"; the badge went.
F73's said "org resolution"; the org path got ordered. Both descriptions were accurate and
both were narrower than the defect.

---

## F147 — the published contract said the endpoint was authenticated (2026-12-24)

`docs/api/openapi.yaml` told integrators *"Validates HMAC signature before processing"* and
declared `security: []  # No API key auth - validated via HMAC` on that basis. No handler
validates an HMAC: `ValidateHMAC` and `RegisterWebhookSecret` both have zero callers
tree-wide, so the secret map is permanently empty.

**Why this was worse than the missing check.** A missing check is a gap the team can see. A
false assurance is given to someone *outside* the project, who may reasonably decide not to
add their own protection because of it — and the same spec instructs them to point Shopify at
the endpoint. The project was telling integrators a door was locked.

### Five records, one honest

| Where | Said | |
|---|---|---|
| `router.go:136` | "no auth - validated via HMAC" | reads as fact |
| `handler/webhook.go:48-49` | "In production, validate HMAC … For now, we log but don't reject to support development" | **honest** |
| `webhook_service.go:122` | its own doc comment | reads as fact |
| `openapi.yaml:256`, `:262` | "Validates HMAC signature before processing" | **customer-facing** |
| `SEQUENCE_current.puml:482` | drew the call **and** a `401 Unauthorized` branch | reads as fact |

The honest one is the only one written next to the code it describes. That is the general
shape, and it is the thing worth carrying: **a claim drifts in proportion to how far it sits
from what it claims about.**

### What changed

Documents only — the check is F74's decision, and wiring it has an ordering constraint
(F146's ladder first, or registration turns a quiet defect into a live one).

The spec now says the endpoint does not verify the signature and says it in the Webhooks tag
description too, where a reader meets it first. The `X-Shopify-Hmac-Sha256` headers moved to
`required: false`: requiring a header nothing reads overstates what the endpoint does, since
a request without it is processed identically. The sequence diagram's call and 401 branch are
replaced by a note recording that neither ever existed.

### The guard keys on the code, not the wording

`TestHMACClaimsMatchTheCode` counts `ValidateHMAC`'s call sites **first**, and only then holds
the distant documents to that answer. Wire the check and the guard stands down by itself —
no edit needed, and the documents become true rather than merely policed.

Mutation-proved four ways: restoring the spec sentence, restoring the diagram's call, restoring
its 401 arrow, and wiring a call site *while the false claim is still present* — the last
confirming the guard defers to the code rather than to the text.

**Found on its first run:** a bare `401 Unauthorized` pattern matched two innocent things —
the API-key flow's legitimate 401, and, for the third time in this codebase, the guard's own
note explaining that the branch never existed. Scoped to the message-arrow form. A
text-matching guard that reads prose will eventually read a sentence written to explain it.

---

## F146 — a dunning sequence churned a paying store in three deliveries (2026-12-24)

`ProcessBillingFailure` escalated `risk_state` one rung per delivery — SAFE →
ONE_CYCLE_MISSED → TWO_CYCLES_MISSED → CHURNED — from the **current state** rather than from
the store's facts.

Shopify dunning emits several legitimate failure events for a single declined card, so three
of them reported a paying customer as lost: 60 days before the canonical rule would, and
against the 30-day grace that exists to absorb exactly that retry window
(`entity/subscription.go:178`). It was the F135 defect surviving in the sibling handler.

### The fix

```go
sub.Status = string(valueobject.SubscriptionStatusFrozen)
sub.RiskState = sub.RiskFromStatusAndTiming(time.Now().UTC())
```

A billing failure **is** what FROZEN means. Recording it as a status and letting the one
classifier decide makes this a second *consumer* of the rule rather than a rival to it.

**Idempotence is the property that matters.** A classifier gives the same answer however many
times it runs; a transition does not. Repetition is not an edge case on an at-least-once
channel with no dedup — it is the normal case — and each state change fired a churn
notification and wrote a `subscription_events` row, neither of which any sync retracts. The
column self-heals on the next rebuild; those two do not. So idempotence, not the column, is
what closes the durable half of the finding.

**Why the status write is load-bearing.** For an ACTIVE store that is not yet due, the
classifier answers SAFE on timing alone — so without that line the handler would have
silently *downgraded* the risk it was called to raise. Mutation M2 confirmed exactly that.
And a store genuinely 200 days overdue is still CHURNED, because FROZEN takes whichever of
status and timing is worse.

### Independent confirmation of the shape

Mantle's Partner-API event pipeline
(`~/development/reference/mantle-brain/customer-events/implementation-spec.md:232-233`)
models payment problems as a **frozen/unfrozen state pair** with no escalation steps anywhere,
and `SUBSCRIPTION_CHARGE_DECLINED` as a separate "charge never approved" event. A company
that ran this at scale derives risk from status; nothing in their model resembles a ladder.
Theirs is harsher than ours — frozen takes MRR to **0**, where ours moves it into Revenue at
Risk.

### Tests

Four, each mutation-proved. Restoring the ladder trips five assertions; dropping the status
write trips the downgrade check.

**One of them passed vacuously in its first draft** — and the tell was that it was the only
test that did *not* go red. The shared `webhookSubRepo` appends the same
`*entity.Subscription` on every call, so comparing `upserts[i]` to `upserts[0]` compared an
object with itself. A `snapshottingSubRepo` now copies the value before the next delivery
mutates it.

### Still open, deliberately

No unfreeze handler: a recovered card is reconciled by `ApplyEventStatus` on the next sync,
not by a webhook. Logged in `future.md`, and it is the more dangerous direction to build —
on an unauthenticated endpoint (F147) an unfreeze handler would let anyone clear a real
payment failure.

### Order of operations

**This landed before webhook registration (F74), and that was the point.** The ladder was
wrong whatever delivered to it; registration is what would have made it fire on real
customers. Fixing it first means wiring registration no longer converts a dormant defect
into a live one. What still gates F74 is F147 — the missing signature check.

---

## F74 / F147 — webhook app identity, and why it is one token (2026-12-24)

A Shopify webhook names the **shop** and never the **app**. Two handlers looked an app up by
`X-Shopify-Webhook-Id` — a per-delivery UUID — matched nothing, and have been inert since
(F80). Separately, no route verified a signature while `openapi.yaml` told integrators they
did (F147).

**These were one problem.** To verify a signature you need the app's secret; to choose the
secret you need the app; the delivery gives you neither. So the URL carries **one opaque
token that is both**, stored as SHA-256 like `api_keys`:

```
POST /webhooks/shopify/t/{token}/subscriptions
```

### Rejected, and why

**Shopify's app client secret** gives authenticity but not identity, and we neither store nor
collect it — it would mean a new step in the connect flow *and* us holding the developer's
app credential. **A custom header** would keep the secret out of request logs, but Partner
Dashboard webhook configuration is a URL field; a header is not a channel we can rely on.

### We cannot register for the developer — checked, not assumed

`webhookSubscriptionCreate` is an **Admin API** mutation needing a shop access token we do
not hold. The **Partner API has no webhook mutation** — it has others
(`appSubscriptionCancel`), so this is not a read-only API; registration is simply not among
them. We hold a Partner API token: read access to their *account*, not credentials for their
*app*.

So they paste a URL, once per app. That is the design's reason, not its shortcoming — they
must paste something anyway, and this way they never hand us a client secret.

### Off by default means the routes do not exist

`WEBHOOK_VERIFY_MODE=off` (the default) does not mount them. Tighter than a protected route:
no surface at all. Unknown values fail closed **and log at Error**, because an operator who
typed `enforce` believes webhooks are live. Case and whitespace are tolerated — those are the
mistakes people make in a `.env`, and neither should silently disable what they just enabled.

### The legacy routes are deleted

They had never received a delivery, so there was nothing to preserve, no `warn` mode needed,
and F147 closes **completely** instead of staying true for the paths left behind.

### Three details that are load-bearing, not hygiene

- `HashWebhookToken("")` returns `""`, not the SHA-256 of the empty string. A real hash would
  let a request with **no** token resolve to whichever app held it.
- The INSERT binds `NULL`, not `''`. The unique index is partial so token-less apps coexist —
  but `''` is a value, and two of them would collide, making the second app uncreatable.
- `webhook_token_hash` is absent from `Update`'s SET list. A generic save carrying a
  zero-valued field would silently revoke an unrecoverable token, leaving a dead Partner
  Dashboard URL with nothing explaining why.

### The consequence that had to be handled

The token is in the path and `response_logger.go` logs `r.URL.Path` on every request. Without
redaction every delivery writes a live credential to a searchable, shipped, retained log
store. `TestWebhookTokenIsNotLogged` checks the **whole log record**, not the path field.

### Deliberately not done

`appGIDFromWebhook` still returns `""`. A verified delivery carries its app on the context and
nothing reads it yet, so install and uninstall stay inert. Waking them is a separate PR:
`ProcessAppUninstalled` soft-deletes subscriptions and fires churn alerts and has never
executed once.

### Two things caught during the work

A **pre-existing guard** found a real bug: `TestAppRepositoryScanOrderMatchesTheColumnList`
reported that the scan took 12 values against an 11-column list. Exactly what it exists for.

**Two of my own tests contradicted each other** on whether `"ON "` should fail closed or be
tolerated. The implementation could satisfy neither. The contradiction was in the spec, and
the fail-closed list was the wrong one — an operator typing `"ON "` meant on.

---

## Webhook URL minting — the screen that makes F74 usable (2026-12-24)

F74 shipped the mechanism; nothing could create a token, so the feature was inert. This is
the endpoint pair and the screen.

`POST /api/v1/apps/{appID}/webhook-token` mints and returns the plaintext **once**;
`DELETE` revokes. Both go through `resolveAppFromRequest`.

### The ownership check is the point, not boilerplate

This endpoint **creates a credential** that grants write access to an app's subscriptions.
Minting one for an app you do not own is the F6/F7/F8/F72 shape on the worst possible
endpoint — so the two ownership tests drive the real chi route rather than calling the
method, and they are mutation-proved by breaking the comparison inside
`resolveAppFromRequest` itself. A compile-error mutation would have proved nothing; the first
three attempts were exactly that, and were redone.

404 rather than 403, matching the existing helper: 403 confirms another tenant's app exists.

### Details that are deliberate

- `Cache-Control: no-store` on the mint response — the body carries a live credential, and a
  proxy or browser holding it is one more place to read it from.
- The token is **not logged**, not even at mint. A log line outlives the session.
- `webhookURLFor` reads `PUBLIC_API_BASE_URL`, not the inbound request's host: this URL is
  for *Shopify* to call, so deriving it from the caller would produce an internal hostname
  behind a proxy.
- The routes mount regardless of `WEBHOOK_VERIFY_MODE`, so an operator can mint before
  enabling ingestion. Otherwise turning the feature on opens a window where no app can
  receive anything.

### The screen

`Settings › Webhook URL`. Two facts shape it rather than decorate it: it is shown once, and
generating a new one revokes the old — which, for an app already receiving deliveries, is an
outage until Shopify is updated. So the replace action confirms first and names that cost.

The card prints the server's own `note` rather than a paraphrase. A client-side restatement
of what the server did is one more thing that can drift, which is what F143 and F147 both
were.

### Still not done

Wiring `appGIDFromWebhook` to the verified app — the step that wakes `ProcessAppUninstalled`.
Now that a token can be minted, that can be tried on one app and watched.

---

## Four invented numbers (2026-12-24)

The F143 review turned these up and they were left open. Same class as F143 — a figure a
developer would act on, produced from absence — but living in **defaults** rather than in a
selection. `?? true` and `?? DateTime.now()` read as sensible fallbacks and render as facts.

### 1. A green audit verdict for an audit that never ran

`ExpenseBreakdown.feeGuardOk` defaulted to `true`, so a month Fee Guard never examined showed
a green **OK** in the profit table. A bool has two values and this field has three states.
Now `bool?`, where null renders `—` with "Fee Guard has not checked this month".

An existing test asserted the old behaviour: *"defaults feeGuardOk to true when absent"*. Its
stated intent — don't raise a false alarm — was right; `true` served it by making a different
false claim. Null serves it honestly: no alarm and no all-clear.

### 2. A fabricated MRR waterfall

`fetchMrrMovements` took each month's net MRR delta and assigned it wholly to NEW (positive)
or CONTRACTION (negative), then drew four bars labelled new / expansion / contraction / churn.

A month where one store upgraded by $500 and another churned for $500 nets to zero — four
empty bars, reported as a quiet month. **Attribution is the whole reason anyone opens that
chart, and attribution was the invented part.** Returns empty; the tab's existing empty state
is accurate. Logged in `future.md` with the Mantle pipeline as the way to compute it properly.

### 3. A hardcoded 2.9% processing fee

Shown as "Processing Fee" in the calculator, directly **above** the server's authoritative
breakdown — an invented rate beside a real one, in the same list, looking the same. We do not
know the developer's processor or their rate, and the Partner API reports only Shopify's cut.
Now zero.

### 4. Undated chart points dated today

`MrrSnapshot` and `ForecastPoint` defaulted a missing date to `DateTime.now()`, placing a
fabricated point at the right-hand edge of the chart — precisely where a reader looks for
"now". Both return null now and callers drop them. A gap is true.

**19 other `?? DateTime.now()` defaults remain**, deliberately: they are record timestamps
rather than plot points, and making them nullable ripples through every formatter and sort —
a mechanical change big enough to hide a real one inside. Logged with that reasoning.

### Verification

Three of the four mutation-proved. The fourth is a deletion, so there is no behaviour left to
break; a test pins the absence instead, because the tempting thing is to re-derive it — the
net delta is right there, and spreading it over four buckets looks like a breakdown.

---

## F80's handlers finally act (2026-12-24)

`ProcessAppInstalled` and `ProcessAppUninstalled` have never executed for a single delivery.
They looked an app up by `event.AppID` against `apps.partner_app_id`; no caller ever put an
app GID there, so neither could match. F80's fix made the gap loud — `appGIDFromWebhook`
returned `""` and logged why — and parked the real fix as F74.

F74 shipped the app identity. This consumes it: the verified app reaches the service as
`WebhookEvent.VerifiedAppID`, and `appsForVerifiedEvent` replaces `appGIDFromWebhook`.

### The name carries the constraint

`VerifiedAppID`, not `AppID`. The field that used to sit there was called `AppID`, documented
"Shopify app GID", and held a delivery UUID. A bare `AppID` reads as "the app this is about",
which is exactly what a future caller would populate from the payload — recreating F80. The
name says where the value may come from.

### It tightened while being fixed

Both handlers called `FindAllByPartnerAppID`, which returns every app sharing a
`partner_app_id` **across accounts** — a tenant-isolation hazard that never fired only
because the lookup never matched. **The inertness was hiding it.** The loop now runs at most
once, over the one app the token named, and
`TestAppUninstalled_TouchesOnlyTheNamedApp` holds two subscriptions for the same shop under
different apps to prove it.

### F80's own guard predicted the mistake

Its comment read: *"A future fix must not reach for the shop domain alone — one shop can have
apps from several partner accounts, so that would be a cross-tenant soft delete."* It
doesn't. That test is kept, updated for the new shape rather than deleted, and its
companion — `WebhookEvent` must carry no bare `AppID` — now reads the struct's own fields by
reflection. The original marshalled a hand-built literal of three field names, so it could
only ever find what it already listed; it would have passed unchanged if `AppID` had come
back.

### A vacuity found while mutating

Two mutations looked like they proved nothing and one of them really didn't:
`webhookAppRepo.FindByPartnerAccountID` returned `nil`, so **any** bug reaching for "all the
apps" resolved to an empty slice and the test passed. A stub that returns nothing cannot
distinguish code asking for nothing from code asking for everything. It returns the apps it
knows now, and the mutation bites.

The other apparent miss was my grep pattern, not the test — it had failed correctly.

### Still off

`WEBHOOK_VERIFY_MODE` defaults to `off` and no token exists until one is minted, so none of
this runs until it is deliberately enabled, one app at a time.

---

## All 18 date fabrications removed (2026-12-24)

`?? DateTime.now()` on a parsed date did three wrong things at once, which is why undoing it
needed three separate decisions rather than one substitution:

| The default made it | Decision taken |
|---|---|
| render as having happened **today** | an em dash |
| sort as the **most recent** row in its list | **last**, in both directions |
| count inside **"last 7 days"** ranges | **excluded** |

All three live in `lib/core/utils/nullable_dates.dart`, taken once so every list answers the
same way. A default that is wrong consistently is still easier to reason about than one that
varies per screen.

### Undated-last is not symmetric, deliberately

"Oldest first" does not mean "unknown is oldest". An absent date is not an extreme value, it
is the absence of one, and putting it at either end of a range asserts something about it.
Last is where a reader expects leftovers, in both directions —
`compareDatesUndatedLast(..., descending: false)` still sinks nulls, and a mutation that
makes the placement follow the sort direction is caught.

### One of them is a credential check

`OrgInvitation.isExpired` was `DateTime.now().isAfter(expiresAt)`. With a nullable expiry it
had to choose, and it fails **closed**: an invitation with no readable expiry counts as
expired. Accepting one adds a person to an organization, the field is always server-supplied,
so null means a malformed payload — and the safe reading of "we cannot tell when this stops
being valid" is that it already has. The other way keeps an invitation alive exactly when we
have lost track of its lifetime.

### The nineteenth is not a defect

`ChatMessage`'s `timestamp ?? DateTime.now()` stamps a message being created now. A real
"now", not a fallback for an absent value. Left alone — and that is precisely why the guard
has an allow-list rather than a blanket ban: a reviewer seeing the pattern in the tree needs
to be able to tell which kind it is.

### Why this was worth not rushing

The first attempt, earlier the same day, was reverted. Making the fields nullable produced 30
errors, and the shape of them was the finding: **ten were sorts and filters, not display**.
Substituting a placeholder string everywhere would have compiled, looked complete, and
silently changed row ordering in five lists and the membership of two date-range counts.

`TestNoNowFallback` discovers new instances by walking `lib/`, rather than listing known
ones — the F73 lesson, where guards written per known finder could not catch the finder
nobody named. Mutation-proved both ways: reintroducing a fallback is caught, and narrowing
the walk so it scans almost nothing is caught too.

---

## Audit evidence (2026-12-24) — and two plans withdrawn to get here

The admin-security checklist flagged the audit trail. **Two plans aimed at the wrong problem
before the third aimed at the right one**, and the withdrawn reasoning is the more useful half
of this entry.

| Draft | Aimed at | Withdrawn because |
|---|---|---|
| 1 | rows cannot be **altered** | nothing had ever altered one; the trigger was bypassable in one statement (the app is **cluster superuser**) and FK cascades fire row triggers, so it would have broken org/user/API-key deletion |
| 2 | rows **survive** their subject | claimed `ON DELETE SET NULL` keeps the id "as a plain value" — it nulls the column; also conflated two audit services and specified transaction-joining writes when **no repository here accepts a transaction** |
| 3 | rows **exist** and can be **read** | shipped |

**Integrity of a record that may never have been written is worth nothing. Existence without
integrity is still worth most of the value.**

### What shipped

1. **`ResetAppData` records itself, or does not happen.** The row goes inside its existing
   transaction — after the deletes so it carries their counts, before the commit so it shares
   their fate. Its entire prior trail was two log lines, and its own comment called them *"the
   only audit trail for the deletion"*.
2. **The platform audit log got its first reader.** `GET /api/v1/admin/audit`. Both the
   repository method and the service wrapper already existed with nothing calling them —
   F145's pattern again. Rows were reachable only by psql on a host the operator is told not
   to SSH into.
3. **11 discarded audit errors now report**, through one helper.
4. **Error messages are redacted by shape** before storage.

### The thing worth carrying

`AuditService` has helpers for logins, token changes, exports and webhook receipts.
**Not one is called anywhere.** `NewAuditService` had zero callers until (2) constructed it.

So three of the five action classes in this product leave no record, and **none of them looked
like absence from the code**: a repository method exists, a service helper exists, an FK is
declared. Each reads as a feature. What makes them absences is what is missing one layer
away — a caller, a route, a non-cascading constraint.

### Found by mutating this work's own tests

- The redaction unit tests stayed green when `LogSyncFailed` was reverted to writing raw. **A
  correct function says nothing about whether anyone calls it.** Added a call-site test.
- Removing the Shopify-token pattern changed nothing, because another pattern caught every
  case written — so nothing proved that pattern was needed. Added a bare token in prose.

### Stated, not tested

The audit row's contents and its atomicity with the deletes cannot be verified here: there is
no database-backed test harness in this project. The note is in `admin_repository.go`, where
the next reader is, rather than listed as a test that cannot be written.

### Still broken, deliberately

`org_audit_log` rows are cascade-deleted with their org — including the `org.deleted` row
written a statement earlier. `DeleteOrganization` therefore does not refuse on audit failure:
the row it would protect is destroyed by the action it records. And retention is **unchosen** —
`AUDIT_RETENTION_DAYS` is 0 and nothing prunes `audit_log`, which against CIS 8.10 is an
absent decision rather than a conservative one.

---

## Three deferred items, done (2026-12-24)

Each had been found, written down, and left. None needed anything from the user, which is
why leaving them was wrong.

### Email verification was unreachable — and it blocked more than it looked like

The client **never sent a verification email** and `AuthUser` did not carry the flag, so no
account created through this product could ever become verified. Two things depended on that:

- `FIREBASE_REQUIRE_EMAIL_VERIFIED` could never be switched on. Its own config comment says
  enabling it requires "the client to send verification emails" first — which did not exist,
  so the comment described a prerequisite nobody had built.
- **`RequirePlatformAdmin` hard-requires a verified email**, independently of that flag. With
  no verification flow, the entire `/admin` surface — including the audit reader shipped
  hours earlier — was reachable only if the operator had verified their address out of band.

I had recorded this as *"a default-off toggle is off"* and moved on. It was not a toggle
problem.

Signup now sends the email (best-effort — a failure must not fail the signup), with
`resendVerificationEmail` for accounts that predate this and `refreshVerificationStatus`,
because clicking the link changes state on Firebase's side and not in the running app.
`AuthUser.emailVerified` defaults to **false**: an absent flag means unverified, never the
reverse — the Fee Guard `?? true` shape.

### `ResetAppData` now requires the app id to be confirmed

One `DELETE` with a parsed UUID wiped every subscription, transaction, snapshot, sync job,
event and review for any app, cross-tenant, with no undo. The backups restore the whole
database, not one app.

The body must repeat the app id. **Not a security control** — the route is already behind the
platform-admin gate — it guards the operator's own slip, which is the realistic failure mode
for a single-operator tool. ADR-064 gave attribution for this action; attribution says who
destroyed the data, not how to get it back.

### The mock server stopped listening on every interface

`app.rb` bound `0.0.0.0` with no authentication on its admin UI, and that UI can POST a
webhook to any `backend_url` the caller types. On shared wifi, anyone could drive this
machine's requests at any address it can reach. Now `127.0.0.1`, with `MOCK_BIND` for the
deliberate case.

### Not done, and why

MFA Task 2 (reading the second-factor claim) is part of
`docs/superpowers/plans/2026-12-24-mfa.md`, whose header requires a `review-plan` pass first.
Two plans in that area were already withdrawn on review. Building one task out of an
unreviewed plan because it looks safe is the shortcut that rule exists to prevent.

## 2026-12-24 — Audit log retention: the platform log had no pruner at all

`org_audit_log` and `api_audit_log` were both registered with the retention service.
`audit_log` — the platform-wide one, the table ADR-064's destructive-action records land in
— had **no `DeleteOlderThan` method and no registration**. So whatever `AUDIT_RETENTION_DAYS`
said, that table grew forever. The setting read as configured and was, for the most
important table, inert.

- `PostgresAuditLogRepository.DeleteOlderThan` added; registered as
  `NamedAuditPruner{Name: "audit_log"}` in `main.go`, before the retention service is built.
- `TestEveryAuditTableHasARegisteredPruner` **discovers** audit table names from the
  migrations and asserts each is registered — a guard listing the three known tables could
  not have caught this one, and cannot catch the fourth. Has a vacuity check so a broken
  regex fails loudly instead of passing on an empty set.
- Retention set to **180 days**, in `deploy/cohost/docker-compose.cohost.yml` **and**
  `docker-compose.prod.yml` — the latter is the documented graduation target, and without the
  line a move to a dedicated box would have silently reverted to keep-forever. Local dev is
  left on the default on purpose. The code default `0 = keep forever` reads as cautious and is
  actually an unmade decision.
  There is no cold tier: backups default to 14 days, so the prune is the whole of retention.
  Not 90 — thin, when it is all there is. Not 365 — nothing requires it, and holding less
  personal data is the better default. One env var; raise it when a buyer or audit asks.
- **Three comments that enumerated the audit tables were corrected**, in
  `audit_retention_service.go`, `config.go` and `main.go`. Each listed
  "org_audit_log, api_audit_log" and so told a reader the exact falsehood this PR exists to
  fix. They now point at the registrations rather than copying them.
- **The CIS 8.10 citation was softened** wherever it appeared. The "90 days hot / 1 year cold"
  framing is a best-practice overlay, not the safeguard's own text (our own reference copy
  states it two different ways). The 180-day argument stands on the backup gap instead.

## 2026-12-24 — Every cross-tenant admin action now records itself

`AdminHandler` has eight handlers and **every one of them is cross-tenant** — the caller is not
the owner of the data. Exactly one wrote a record: `ResetAppData`, added days earlier under
ADR-064. `ListUsers` and `ListBilling` are bulk personal-data access by a non-owner and left no
trace in any system.

That matters more than it sounds because `RequirePlatformAdmin` admits on an **email allowlist**.
One misconfigured env var, or one compromised Google account, is full cross-tenant read of every
user and every tenant's billing — previously unrecorded anywhere.

- `AdminAuditor`, a narrow seam over `AuditService.LogSync` (the synchronous write, which already
  existed and had **no test**; it is the only path that can tell a caller the record was not
  written).
- **Mutations refuse when they cannot be recorded** — 500 on a failed write, 503 with no auditor,
  401 with no resolvable actor. "It happened" and "we know who did it" have to be the same
  statement for a cross-tenant change.
- **Reads proceed and log loudly.** The asymmetry is deliberate and commented as such: refusing a
  list because a bookkeeping insert failed turns a fault into an outage.
- `details` carries the query **shape** — endpoint, result count, filters — never the results. The
  record of an access must not become a second, longer-lived copy of what the access exposed.
- `TestEveryAdminHandlerAudits` discovers handlers by their `(ResponseWriter, *Request)` signature
  and parses the **AST**, so it catches a ninth handler and it catches an audit call that has been
  **commented out** — the shape that slipped past #174's text-matching guard.

### What this is not

Non-admin audit writes are **best-effort**: `AuditService.Log` spawns an unsupervised goroutine
with `context.Background()` and swallows the error, so a row can be lost on shutdown with nobody
told. Combined with the 180-day prune, the honest description is *a best-effort activity record
retained 180 days, with a durable record of platform-admin actions inside it* — not "an audit
trail". Written down because the two previous plans in this area were both withdrawn for making a
claim the code did not support.

### Also found, not built

A planned login-auditing feature was withdrawn on review before any code was written — see
`docs/superpowers/plans/2026-12-24-audit-the-events-that-matter-WITHDRAWN.md`. Of 15 `Log*`
helpers on `AuditService`, 12 still have no caller. The backend **cannot** see a failed password:
Firebase authenticates the client directly, so nothing named a "failed login" can honestly exist
here.

## 2026-12-24 — The twelve uncalled audit helpers, and the leak one of them was hiding

`AuditService` had 15 typed `Log*` helpers and **12 had no caller**. Nothing recorded whether
that was intent or omission, and a helper with no caller compiles, passes unit tests, and reads
exactly like a working feature.

### The leak

`LogSyncFailed` had a dedicated test proving its **call site** redacts credentials before
storing them. The helper has no callers. Meanwhile ten live call sites wrote `err.Error()`
straight into `sync_jobs.error_message` — a column served back over HTTP to the owning user
(`queue_sync.go:331`) and to every platform admin (`ListSyncJobs`). Partner API failures carry
`shpat_` tokens, `Authorization: Bearer` headers, JSON response bodies and database DSNs; all of
it was stored verbatim and readable.

**The redaction was guarding the path nobody used.** Patterns moved to `pkg/redact` so
infrastructure can use them without importing an application service, and `MarkFailed` now
redacts at the single choke point — not at ten call sites, because a policy applied at ten call
sites has nine chances to be forgotten and the eleventh will not know about it.

### Wired (5)

| Helper | Call site | Why it is worth a row |
|---|---|---|
| `LogTierChange` | `UpdateAppTier` | The tier sets the revenue-share percentage every earnings figure derives from |
| `LogAppSelect` | `SelectApp` | Scopes every later action; the existing tracker is third-party analytics, not a first-party record |
| `LogLogout` | `Logout` | A **server-side** revocation, not a client assertion — this endpoint revokes at Firebase |
| `LogIntegrationConnect` | `AddToken` (replace path) | The account keeps its id while the credential behind it changes |
| `LogIntegrationDisconnect` | `RevokeToken` | Removing it stops every sync; "data stopped arriving on the 14th" needs a real answer |

Bound by setter in `main.go` after the audit service exists, since the handlers are constructed
~600 lines earlier.

### Not wired, with reasons recorded in code (7)

`LogLogin` (the backend never sees an authentication), `LogSyncStart/Complete/Failed`
(`sync_jobs` already records it better and is not pruned at 180 days), `LogAPIKeyCreate/Revoke`
(keys live in `revenue_api/` with their own `api_audit_log`; needs its own ADR),
`LogWebhookReceived` (one row per delivery, no actor, would bury every human-written row).

### The guard

`TestEveryAuditHelperIsCalledOrExplained` discovers helpers from the AST and requires each to
have a caller **or** an entry in `uncalledAuditHelpers` with a reason. Mutation-verified four
ways: a call site commented out, a new unexplained helper, a stale exemption for a helper that
is now wired, and an exemption with an empty reason.

### One I nearly shipped

The disconnect record first passed `user.ID` in the `partnerAccountID` position — a real-looking
id identifying the wrong object. It now reads the account before the delete, and records nothing
rather than inventing a value when that read fails.

## 2026-12-24 — Role gates that stay, and audit writes that survive shutdown

### Role gates (the decay, not a hole)

Every mutation under `/orgs/{orgId}` is gated by role today — verified by reading the routes
after PRD 14 spent three months listing the opposite. Nothing *kept* it that way: a new org
route added without `RequireOrgOwner()` compiles, passes every existing test, and lets a VIEWER
delete the organization.

`TestEveryOrgMutationIsRoleGated` discovers the routes from the AST inside the `/{orgId}` block
and requires every mutating verb (plus the audit-log read, which is a record of other people's
actions) to carry a gate — or an entry in `roleGateExempt` with the control that replaces it.
One entry today: member notification preferences, where the rule depends on *who the target is*
and route middleware cannot see that.

It checks the **arguments** of `.With(...)`, not that `With` was called: `r.With(cfg.AuthMW)
.Delete(...)` is chained middleware with no gate, and a guard matching `.With(` would accept it.
Mutation-verified four ways, that case included.

### Audit writes (durability)

`AuditService.Log` writes in a goroutine. Nothing joined those goroutines, so SIGTERM dropped
whatever had not landed **and said nothing** — a log that looks complete and has holes, which is
worse than one known to be lossy. The goroutine also used `context.Background()` with no
deadline, so a write against a wedged connection never returned and the goroutine leaked.

- `inFlight sync.WaitGroup` tracks background writes; `Flush(ctx)` waits for them and returns
  `ctx.Err()` when it gives up. Abandoning rows loudly beats holding the process open and beats
  dropping them silently.
- Each write gets `context.WithoutCancel(ctx)` plus a 15s timeout. Not the request's context —
  that is cancelled when the response is written, which would cancel the audit write itself.
- Wired into shutdown **after** `server.Shutdown`, since new writes would otherwise keep arriving
  and the wait would never settle. A lost flush logs how long it waited, so "we lost audit rows
  at 03:14" is answerable.

Still true, and still written down: this does not survive `SIGKILL`, a panic, or a dead
database. The honest description remains *best-effort activity retained 180 days, with a durable
record of admin actions inside it* (ADR-065).

## 2026-12-24 — The remaining ~50 routes, and the blind spot that hid the one finding

Swept every route that carries **no resource id** — the half the ownership guard skips. 46 in
the main router plus 4 in `revenue_api`.

**Clean, with one exception.** Nine never derive a caller, and eight of those are correct:
`/health` and `/tiers` are public, and the six webhook routes authenticate by HMAC or by the
URL token (F74), not by a user.

The ninth was **`GET /admin/audit`** — the platform audit log reader. Gated correctly
(`AuthMW` + `AdminMW`), returning **every tenant's activity**, and recording nothing. Reading
the audit log was the one cross-tenant read with no record of who performed it, which is the
watcher-watching problem in its most literal form.

### Why ADR-065 missed it

`TestEveryAdminHandlerAudits` discovered handlers by **type** — every exported method on
`*AdminHandler`. `/admin/audit` is an `*AuditHandler` mounted in the same group, so the guard
never looked at it and passed.

**The blind spot is the finding.** A guard keyed to a type answers *"did I cover this type"*;
the question that matters is *"did I cover this route group"*, because the group is what
carries the privilege and anything can be mounted inside it.

`TestEveryAdminRouteRecordsWhoCalledIt` now discovers from the `r.Route("/admin", ...)` block
and resolves each handler through the router Config field → concrete type. Mutation-verified
three ways, the first being the exact gap: reverting `/admin/audit` to silence now fails, where
the type-keyed guard stayed green.

The two guards' shared traversal is parameterised (`reachesAny`) rather than duplicated, so
"what counts as a check" is stated once per question.

### Also

- `/admin/audit` now records the read: actor, page requested, row count. Never the rows — they
  are other people's actions, and a record of the access must not become a second copy of what
  the access exposed.
- `revenue_api`'s four paramless routes all derive the caller from the API key; its
  subscription/usage lookups resolve the caller's own apps **before** looking an identifier up
  (F83).

### Coverage now

| | |
|---|---|
| `{appID}` routes | 62 — guarded |
| `/admin` routes | 10 — guarded |
| `/orgs/{orgId}` mutations | 11 — guarded |
| Other path params | 7 — read by hand, **no guard** |
| Paramless | 46 + 4 — read by hand, **no guard** |

The unguarded ones are correct today. Nothing keeps them that way, which is the same sentence
this log has written three times now.

## 2026-12-25 — Idle sign-out, with the number on the server

An unattended session stayed signed in indefinitely. Now: 30 minutes idle → server-side revoke →
sign out → login screen, with a 60-second warning first.

### The timeout is served, not compiled

`GET /me` carries `session_policy`; `IDLE_TIMEOUT_MINUTES` sets it. Compiling it into the Flutter
app would mean an app release and a full rollout to adjust a security control — and the APK
cannot be hot-fixed at all, so in practice the number would never change.

**No layer lets "unset" mean "no timeout".** The config loader, the handler and the client each
fall back to 30 minutes on zero, negative or unparseable input. Three layers is deliberate: the
failure is silent and what it removes is a control. `AUDIT_RETENTION_DAYS` defaulted to `0 = keep
forever` and read as caution for months while being the absence of a decision.

### Two things found while building it

- **Nothing called `/auth/logout`.** The endpoint, its tests and the `LogLogout` audit row all
  existed; the client ran `FirebaseAuth.signOut()` alone, which clears local credentials and
  leaves the refresh token valid at Firebase. So sign-out never actually ended the session.
  Fixed for both the idle path and ordinary sign-out — the fifth "built, routed, never called"
  of this run.
- **Nothing called `/me` either**, so the delivery channel had to be added on the client.

### The rule a dead server forces

**Sign out locally even when the revoke call fails.** Written as "revoke, then sign out", a dead
backend would leave people *permanently signed in* — the outage would invert the control.

### Two mechanisms, because the timer alone does not work

A timer handles a session idling in front of you. The **resume check** is what catches a laptop
closed at 18:00 and reopened at 09:00, because timers do not fire reliably in a backgrounded app
or a throttled browser tab.

### Tests, and two that did not earn their pass

Nine Dart tests plus the backend's. Four mutations; two initially passed:

- *"starts on the fallback before the policy arrives"* asserted `policy == fallback` **before**
  `start()` — true from the constructor, so it stayed green when the arming was moved after the
  await. Rewritten with a fetch that never completes, which is the case that matters: a refusal
  returns the fallback immediately, a hang returns nothing.
- Removing the resume check also stayed green — but that is **redundancy, not a weak test**:
  `_arm()` fires independently when the remaining time is already negative. Confirmed by removing
  both paths, which turns it red. Recorded in the test so nobody "simplifies" one away.

### Two wiring gaps caught by asking "is it actually wired?"

Both found after the first push, by checking rather than assuming:

- **A persisted session never started the watcher.** It was started from the auth-state-change
  listener only, and reopening the app with an existing session fires no such change. That is
  the COMMON case — the feature would have been inert for most sessions while all eleven of its
  own tests passed. Now started from `initState` too, with the reason written where someone
  would otherwise remove it as duplication.
- **The warning was never shown.** `onWarn` is an optional callback and nothing passed it, so
  the first PR description's "with a 60-second warning first" was false. There was no test for
  it, which is precisely why. Now an OverlayEntry — not a dialog, which would block the very
  interaction meant to dismiss it — with two tests, both mutation-verified.

### The manual-logout race

Teardown is driven by Firebase's `authStateChanges` stream, which is **asynchronous**: between
the user tapping "log out" and the stream emitting null, a pending idle timer can still fire.
Without a guard that is a second `signOut` — a `POST /auth/logout` carrying a token that is
already dead, a 401, and an error in the log that reads like a defect during an incident.

Three things now prevent it, each tested and mutation-verified: the timeout callback checks
`isAuthenticated` first, `_fire()` refuses re-entry while a sign-out is in flight, and a stopped
watcher ignores lifecycle events. There is no retry anywhere, deliberately — a failed sign-out
is logged, not reattempted, because the local sign-out has already happened by then.

### Scope

Protects the unattended device. **Not** token theft — a stolen token never goes idle; that is
covered by the one-hour token lifetime and the revoke. Firebase as a second policy source was
considered and rejected (`future.md`).

---

## 2026-12-25 — Currency display: the whole-branch fix wave

Plan: `docs/superpowers/plans/2026-12-25-currency-display.md`. The twenty commits that built
the feature were each reviewed in isolation and each came out clean. The three defects below
lived in the **seams** between tasks — every one of them was created by one commit and made
visible or harmful by another.

### C1 — the dashboard's default response named no currency at all

`GetMetricsByPeriod` declared `currency` as `omitempty` and set it only when converting. Three
commits later, Flutter was switched to call `/metrics` always. So natively — **the default for
every user** — the response carried no currency, Dart fell back to `''`, and
`formatMoneyCentsWhole` rendered the whole dashboard's money with no symbol. Worse than the
hardcoded `$` the branch had just removed, and neither commit was wrong on its own.

Compounding it, migration 000057 had added `daily_metrics_snapshot.currency` two commits
earlier and **nothing read it**. Both metrics handlers re-inferred the unit from the
subscriptions, and five shipped comments asserted the column did not exist — referring to a
migration that was commit 2 of the same branch.

`entity.MetricsSummary` now carries `Currency`, filled from the same snapshot row the
point-in-time figures come from. `currency` is emitted unconditionally; `rate_date`/`source`
stay conditional because they describe a conversion that may not have happened. The
subscriptions are now only the **mixed-currency detector** (one column cannot express a mixed
set) and the fallback for rows written before 000057, which the engine labelled by the same
rule — not a second, disagreeing source of truth.

### C2 — the synced pairs and the offered currencies were two lists

Synced: `USD/INR`, `EUR/INR`, `USD/EUR`. Offered: native, USD, INR. `Converter` does a direct
pair lookup with **no inversion**, so this had drifted in both directions: `USD/EUR` was
fetched on every tick and read by nothing, and `EUR→USD` was never fetched at all — a
EUR-settled partner choosing USD got a permanent 503 presented as "Service temporarily
unavailable. Retrying…".

`currency.DisplayCurrencies` and `currency.SettlementCurrencies` are now the one definition and
`SyncPairs()` is their cross product minus identity. Identity is excluded because `Converter`
short-circuits it without a rate — which is how `USD/EUR` came to exist in the first place.

**The tests are the fix, more than the pair list is.** Three of them fail the moment the sets
stop agreeing, whichever one moves — including one that parses the Flutter dropdown's source,
because that is the third copy of the list and the one a user actually picks from, and Go
cannot import it.

Inversion in the converter was considered and rejected: it still needs the pair enumerated in
one direction, so it moves the divergence rather than removing it.

### C3 — the forecast card labelled native figures with the converted currency

`dashboard_screen.dart` formatted the forecast with `dp.currency` — the display currency of the
KPI cards. The forecast endpoint is deliberately excluded from conversion (ADR-067 §7), so with
INR selected a native-USD forecast rendered as ₹. The MRR trend chart below it had the same
shape: unconverted data under converted headline cards.

**Marked, not hidden.** A display preference must not change *which* data you can see — the
same rule that rejected routing the dashboard to `/metrics/latest` when converting. The
forecast and trend endpoints now report their own native `currency` (from the latest snapshot
in the series), the forecast card formats with it, and both cards title themselves "— native"
with an explicit note while a conversion is active. Natively nothing is marked, because there
is nothing to distinguish.

### I3 — the DATE column showed the record-insert date

`buildEarningsCharges` rendered `tx.CreatedAt`. The ledger rebuilds from scratch on every sync,
so every DATE clustered at sync time — while the RATE DATE column this branch added **beside
it** comes from `tx.TransactionDate` and spans years. Two adjacent columns on the same row,
visibly contradicting each other. The bug was years old; the branch is what made it
unignorable.

Now `TransactionDate` with a `CreatedAt` fallback, and the sort keys on the same field. The
fixture's four dates order the rows one way by `CreatedAt` and the other way by
`TransactionDate`, so the test separates the displayed value from the sort key.

### Comments that stated the inverse of the code

Five doc comments said the report helpers default to `"USD"` directly above bodies returning
`""`. `report_currency.go` claimed to *replace* three helpers it actually *wraps* — which
matters if you go looking for them. Three places still named `DistinctCurrencies`, renamed to
`CurrencyBreakdown`. Six denied `daily_metrics_snapshot.currency` exists.

One guard got stronger as a side effect: moving the display-currency list out of
`currency_display.go` left that file with no currency literal, so its exemption in
`TestNoHandlerFabricatesACurrency` was removed — the second IOU that guard has been able to
collect rather than carry.

### Recorded, not fixed

`future.md` gained four items: the preference is global but three surfaces honour it; F27 now
503s converted and silently 200s native over the same dataset; conversion cannot reach before
2024-01-01 so one pre-2024 charge 503s a whole earnings report; and a settlement currency
outside the hand-maintained list refuses with nothing telling the operator to extend it.

## 2026-12-25 — Multi-instance phase 1, Task 10: six stale claims, three falsified
derivations, and a mutual-exclusion derivation that needed its own review to pass

### The six stale claims

Three documents still said the Shopify Partner API rate limit was 4 req/s
(`docs/developer/03-shopify-partner-integration.md`, `05-transaction-sync-engine.md` twice,
plus a code comment in `full_sync_processor.go`). The struct default in
`shopify_partner_client.go:48` is in fact 4 — but `main.go:246` calls
`WithRequestsPerSecond(cfg.Shopify.RateLimitRPS)` unconditionally, and `config.go:175`
defaults that to `3.0`, so the effective limit has been 3 for as long as that config default
has existed. Three more said the ledger rebuild was not transactionally atomic
(`docs/MUST_FIX_FINDINGS.md`, `docs/designs/06-sync-pipeline.md` D3, `CLAUDE.md` §8) — fixed
2026-12-17 (`a9ad62a`, F10) by `ReplaceForApp`, which this doc update had not caught up with.
All six corrected with dated lines, matching CLAUDE.md §9/§13's own precedent, rather than
silently overwritten. One deviation from the task's own file-path table: the second
"non-atomic" document was named as `docs/derivations/sync-pipeline.md:194`, which turned out
to be unrelated lock-steal text on reading it — the real second occurrence was
`docs/designs/06-sync-pipeline.md:55`.

### Falsified derivations

Tasks 3, 4 and 9 of this plan changed mechanisms three derivation steps described.
`sync-pipeline.md` ⑰ (the startup sweep is now lease-gated), ⑲ (the pending-jobs pass now also
checks Redis queue membership) and ⑳ (the dead-worker release now goes through
`releaseIfDead`/`ReleaseLockIfNoHeartbeat`, not a bare heartbeat-check-then-release) each got a
dated correction with current citations. `shopify-webhook-ingress.md` ④'s "the handlers still
do nothing" was narrowed, not deleted: `ClaimDelivery` exists and Razorpay is wired, but
Shopify's five webhook handlers still capture `WebhookID` and never spend it.

### The new derivation needed its own review — and the review was right

`docs/derivations/mutual-exclusion.md` was written first as a clean 7-step chain from
`AcquireLock` through the sweep lease, every citation individually verified against the code.
A fresh-reader review confirmed all 19 citations resolved and said what the steps claimed —
and then found the chain had proved the wrong thing. It verified that `WorkerPool.processJob`
is exclusive and concluded that *rebuilding* is exclusive, without checking whether anything
else could reach `RebuildFromTransactions`. Two things could: `SyncService.SyncApp`, reached
synchronously from `POST /api/v1/sync/{appID}` and wired unconditionally in `main.go` with no
lock manager anywhere in `SyncService`, and `DemoService`'s seed path. The project had already
half-noticed: Task 8 made `SyncScheduler.Start` refuse to run, quoting "SyncService has no
mutual exclusion for multi-instance use" — but the HTTP route to the same service was never
touched. Two further, smaller defects surfaced in the steal path itself: `HasHeartbeat`'s
error is discarded, so it fails open where the sweep's equivalent check fails closed on the
identical error class; and the steal shares the job-grain-vs-lock-grain mismatch already
parked for the sweep, with worse consequences, because the steal hands the lock to a worker
that starts immediately.

The rewrite added a step the first draft had skipped entirely (instance-unique worker ids,
`2ef38bd`, without which the ownership checks in every later step don't mean what they claim
across containers), corrected the entry-point count for the sweep (`recoverOrphanedPending`
turned out to have no production caller, per `178b3ee`), fixed a WANT line that promised grace
period behavior its ADD never implemented, and rewrote the centrepiece to lead with the
unlocked route rather than a confident "clean no." The reusable-core section, which the review
called decoration, now carries the lesson instead: a liveness oracle shared by two consumers
with different error policies is not one oracle.

### Recorded, not fixed

Three code-level defects from the review are now in `future.md` (commit `99b3276`): the
unlocked `SyncService`/`DemoService` rebuild paths, the steal's fail-open `HasHeartbeat` error
handling, and the steal's unnamed job-grain mismatch. None were fixed in this task — this was
a documentation task, and the brief for whatever fixes these is a decision above this task's
scope.

### Review round 2 — the fix over-corrected

A second review pass confirmed eight of the nine round-1 findings landed correctly, D3
"at full strength" — but found four residues, all introduced BY the round-1 fix rather than
present in the original defects: three true statements deleted along with the false claims
they sat next to (the steal's own Lua script genuinely is atomic against a competing steal —
only the liveness check in front of it is not; `① removed → no step guards anything` belongs
in the removal list; the "each race has its own ADD, eight steps" summary sentence was dropped
with the enumeration it summarized), a credit misattributed to `⑦ ReleaseLockIfNoHeartbeat`
(which compares no owner at all) that belonged to `ReleaseLockIfOwner` (never named in the
document despite being the most frequently executed owner-compare in the system), and one
wrong-function citation — `releaseIfDead` cited as `recovery.go:319-322`, which is
`recoverStuckJobsImpl`'s own pre-check, not `releaseIfDead` (`:372-391`) — the same class of
defect round 1 itself was found for. All four folded in as dated corrections; the same wrong
citation was also present in `verification.md` and `TEST_PLAN.md` and fixed there too.

**Reusable pattern, round 2:** removing a false claim can destroy a true one standing next to
it. The fix for an over-broad claim is a narrower TRUE claim, not silence where the claim used
to be — silence reads as "nothing to say here," which is its own kind of wrong when the
original sentence (the chain's length is self-justifying; the foundational step has a removal
consequence) was carrying real information.

### PR #183 doc wave — re-verifying every citation after an 11-commit fix wave

A code-fix wave (`9cba155`..`7d0aa7c`, 11 commits) closed 4 CRITICAL + 10 IMPORTANT findings
from a `/review-pr` sweep of this plan's own diff
(`.superpowers/sdd/2026-12-25-multi-instance-phase1/pr-review-fix-report.md`) — including two
of `mutual-exclusion.md`'s own open defects, D1 (`HasHeartbeat`'s discarded error, fixed
`9fee5bd`) and half of D2 (`ReleaseLockIfNoHeartbeat`'s grain mismatch, fixed and renamed
`ReleaseLockIfJobDead` in `7d0aa7c`). That moved nearly every line number this derivation and
`DECISIONS.md` ADR-073 cited, and left the derivation asserting both "D1 is a live defect"
(step ⑤) and "D1 is separately fixed" (the Task-12 section) in the same file.

**Fixed, `docs/derivations/mutual-exclusion.md`:**
- The self-contradiction: step ⑤'s "live defect" framing is now marked as a dated, superseded
  snapshot pointing at the fix (commit `9fee5bd`), rather than silently rewritten.
- `ReleaseLockIfNoHeartbeat` renamed to `ReleaseLockIfJobDead` everywhere it is mentioned
  (every old-name mention kept where it documents history, corrected where it stated current
  behaviour).
- The now-asymmetric D2 finding: ⑦'s half of the job-grain-vs-lock-grain mismatch is closed
  (the sweep now compares the lock's holder against the examined job's `WorkerID` before
  deleting — `lock.go:167`); ⑤'s half (the steal) is not, and is now the sole surviving
  instance, not "the worse of two." Every sentence that compared the two needed rewording.
- The `main.go:328`/`:331-337` claim ("wired unconditionally... outside the
  `if !cfg.Queue.Enabled` block") was wrong in substance: no such block exists at the
  `NewSyncHandler` call site (`main.go:355-356`). `cfg.Queue.Enabled` is passed in as the
  required `handler.QueueOwnsSync` constructor argument (`3151158`); the refusal is a
  request-time check inside the handler, not a construction-time conditional.
- Every other wrong-construct citation the fix wave's line shuffling produced: `lock.go:64-78`
  → `:67-81` (`ReleaseLockIfOwner`), `worker.go:265`/`:268` → `:272`/`:281` (`HasHeartbeat`/
  `StealLock`), `worker.go:299`/`:480` → `:549` via `releaseOwnedLock`/`cleanup()`,
  `recovery.go:359-391`/`:372-391` → `:479-521` (`releaseIfDead`), `recovery.go:319-322` → the
  correct `recoverStuckJobsImpl` pre-check at `:433-440`, `recovery.go:314` → `:427`
  (`recoveryGracePeriod` check), `recovery.go:298-302` → `:411-415`
  (`recoverOrphanedPendingImpl` call site), `lock.go:45-47` → `:48-50` (`sweepLeaseKey`, was
  `cancelKey`), `lock.go:41-43` → `:44-46` (`cancelKey`, was `heartbeatKey`), `lock.go:223-237`
  → `:253-261` (`IsCancelled`), `worker.go:450-459` → `:492` (the fencing comment), and the
  spec citation `:589-602` → `:625-639` (§5's actual "No fencing" bullet).
- A substance error beyond line drift: the CONSUMER paragraph said all seven processors call
  `LockManager.IsCancelled` directly — they call `CheckCancelled` (which wraps it and logs a
  read failure instead of silently continuing), confirmed by grepping all seven processor
  files.
- `sync_scheduler.go:48` (the refusal string citation) pointed at the doc comment, not the
  `fmt.Errorf` call at `:58` — also fixed in the Go source's own self-referential comment
  (`"fatal at the boot site (main.go:321)"` → `main.go:362-363`, the real `syncScheduler.Start`
  call site that returns the error fatally).
- `demo_service.go:144` (cited 5 times across this file and `DECISIONS.md`) is a blank comment
  line; the real `RebuildFromTransactions` call is `:160`. Fixed in all five places.

**Fixed, `DECISIONS.md` ADR-073:** the same "unconditional wiring" substance error, the same
`demo_service.go:144`→`:160` fix, and a stale addendum describing an AST guard
(`TestSyncHandlerIsWiredWithQueueEnabled`) that checked for a `.WithQueueEnabled(...)` setter
call — that setter no longer exists (`3151158` made `QueueOwnsSync` a required constructor
argument) and the guard test was retired, which its own updated comment now explains.

**Fixed, developer docs:** `03-shopify-partner-integration.md:153` and
`05-transaction-sync-engine.md:83` both said the effective Partner API rate limit "is 3" —
narrowed to "defaults to 3," since `SHOPIFY_RATE_LIMIT_RPS` (`config.go:297`) can override it.

**Verification:** `scripts/verify-citations.sh docs/derivations/mutual-exclusion.md` went from
26 `ok`/9 `SUSPECT`/0 `MISSING` to 44 `ok`/13 `SUSPECT`/0 `MISSING`; every remaining `SUSPECT`
is a deliberate citation of a comment (an explanation, a doc-comment-plus-function range, or a
historical record of what an old, now-corrected citation used to say). `go build ./...` and
`go test ./...` pass unchanged — only prose and one Go comment were touched.

**Not touched, flagged for follow-up:** `verification.md`, `TEST_PLAN.md` and `future.md` still
carry some of the same superseded citations (`demo_service.go:144`, `main.go:328`,
`ReleaseLockIfNoHeartbeat`, `recovery.go:319-322`/`:372-391`) this wave fixed elsewhere — left
alone to keep this wave's diff scoped and reviewable.

**Two coordinator lessons from the `/review-pr` sweep that produced the fix wave this doc wave
is reconciling against, worth keeping independent of this specific incident:**
1. A citation guard that checks only presence (`MISSING`: does the file:line exist) rather than
   accuracy (`SUSPECT`: is it the right construct) passed two full review rounds of this very
   derivation while roughly a dozen citations silently resolved to the wrong function, field, or
   comment. "The citation resolves" and "the citation is right" are different claims, and only
   the second one is the point of citing a line at all.
2. A text-slice deletion intended to remove one obsolete test function instead matched and
   removed three, and nothing in CI caught it: deleting tests never fails a build or a test run
   — the absence is silent by construction, so a deletion has to be verified by counting what's
   left, not by watching `go test` stay green.

## One active scheduler per deployment (multi-instance phase 2, task 4) — 2026-12-25

`internal/application/scheduler/lease.go` adds `LeasedScheduler`: a renewal goroutine on
the lease's own cadence plus a work goroutine on the scheduler's interval, gated on
holding the lease. Wraps the notification, daily-catchup, fx-rate and audit-retention
schedulers in `cmd/server/main.go`, inside the existing `Role.RunsSchedulers()` gate.
`SyncScheduler` is deliberately not wrapped (its `Start` always errors; ADR-073).

- `queue.LockManager.RenewSweepLease` — compare-and-`PEXPIRE`, because phase 1's
  acquire/release pair cannot renew without deleting the key the lease is made of.
- `CheckOnce` / `PruneOnce` / `Interval()` single-pass entry points on the wrapped
  schedulers, so the wrapper owns the ticker and can run a pass the moment it acquires.
- Mid-pass lease gates in `DailyCatchupScheduler.enqueueAll` (between partners and
  between apps) and `NotificationScheduler.checkAndSend` (between users).
- `started` guards on three schedulers' `Stop()`: the leased path never calls their
  `Start`, and the shutdown drain would otherwise block forever on a `doneCh` nothing
  closes.

See ADR-076 for the per-scheduler safety analysis (fx_rate is **not** append-only-safe)
and `verification.md` for the mutation results.

## Migrations as a one-shot job (multi-instance phase 2, task 6) — 2026-12-26

Adds a dedicated `migrate` service to `deploy/cohost/docker-compose.cohost.yml` that runs
`--migrate-only` (new flag on `cmd/server`) and exits; every service built from this app's
source (`api` today, `worker`/`scheduler` once Task 7 adds them) `depends_on: migrate:
condition: service_completed_successfully` in addition to its existing postgres/redis
conditions. Previously every instance ran `migrator.Up()` at its own boot — safe (golang-migrate
serialises concurrent callers behind a Postgres advisory lock) but silent and, with N
instances, slower than necessary.

- `backend/internal/infrastructure/config/deploy_guard_test.go` —
  `TestEveryAppServiceWaitsForMigrate` discovers "app services" via `composeService.Build`
  (non-nil = built from a `build:` block) rather than listing service names, so it covers a
  role service added later automatically. `composeService` gained `Build` and `DependsOn`
  fields (long-form `condition:` map).
- `backend/cmd/server/migrate_only.go` — `runMigrateOnly`, called from `run()` when
  `-migrate-only` is set (before role parsing). Logs the `pg_advisory_lock` wait, calls
  `Up()`, logs the resulting version via the new `(*Migrator).Version()` method
  (`backend/internal/infrastructure/persistence/migrate.go`), returns.
- **Deliberately left unchanged:** `run()`'s own `migrator.Up()` + `VerifyVersion()` call on
  normal (non-`-migrate-only`) boot. The AST guard
  `TestMigrationFailureAbortsBootRatherThanWarning`
  (`internal/infrastructure/persistence/schema_boot_guard_test.go`) assumes exactly one call
  to `migrator.Up()` inside `run()`; adding the migrate-only path as a second call in the same
  function would have broken that guard, so the new logic lives in a separate function instead.
  The practical effect: `api` still calls `Up()` itself on every boot, now strictly after
  `migrate` has already applied everything — a fast no-op, not a redundant race. `VerifyVersion`
  (the schema-behind-binary guard) is untouched either way, as the brief required.
- Rider: `cmd/server/scheduler_sync_guard_test.go`'s `TestRequireSchedulerOwnsSync` now
  iterates `allRoles()` instead of a 3-entry literal that omitted `RoleWorker`.

Mutation testing: dropping `api`'s `depends_on: migrate` and changing its condition to
`service_started` both fail `TestEveryAppServiceWaitsForMigrate` by name; `TestRedisPersistsWithAOF`
served as negative control and stayed green throughout. See `verification.md`.

## Compose for N, and the connection budget (multi-instance phase 2, task 7) — 2026-12-26

Adds the `worker` and `scheduler` compose services Task 6 described but never added — no
task in the plan did, so the role split had no way to run. Both reuse `api`'s built image via
`image:` alone (no second `build:` block), `depends_on: migrate: condition:
service_completed_successfully` plus `ledgerguard-db`/`ledgerguard-redis: condition:
service_healthy`, and mirror `api`'s full environment block (the three roles are one binary
and need the same config), differing only in `ROLE`, `QUEUE_RUNS_WORKERS`, and the
connection-budget vars.

- **Service rename, not just `container_name` removal.** `container_name` blocks `docker
  compose --scale`, so all four services lost it. But `postgres`/`redis` were renamed to
  `ledgerguard-db`/`ledgerguard-redis` (the service key, not only the container name) —
  `api` (and now `worker`/`scheduler`) also join `checkoutmate_default`, where a service
  literally named `postgres`/`redis` already exists; plain service-name DNS would have
  routed LedgerGuard at checkoutmate's own datastores. Every `depends_on`, `DB_HOST` and
  `REDIS_ADDR` reference already used the old `container_name` value (`ledgerguard-db`
  etc.), so renaming the service to that same string changed nothing else.
- **Connection budget.** `postgres.go`'s `NewPostgresDB` took a hardcoded `MaxConns: 25,
  MinConns: 5`; both are now parameters, sourced from new `DatabaseConfig.MaxConns/MinConns`
  fields (default 25/5, unchanged for a single `ROLE=all` instance) overridable via
  `DB_MAX_CONNS`/`DB_MIN_CONNS`. Postgres's `max_connections` is not set anywhere in this
  compose file, so it runs on the Postgres 16 image default (100); minus
  `superuser_reserved_connections` (default 3, not available to app pools) leaves 97.
  Planned replicas (api x2, worker x2, scheduler x1) at `DB_MAX_CONNS` 15/10/5 sum to 55,
  plus migrate's single transient connection = 56 — 41 of headroom. Arithmetic is stated as
  a compose comment at the top of `docker-compose.cohost.yml` so a replica-count or
  `DB_MAX_CONNS` change forces re-deriving it.
- **`QUEUE_OWNS_SYNC: "true"` on all three role services (hard requirement carried from
  Task 5b).** `main.go` only constructs the queue wiring when `(OwnsSync || RunsWorkers)`;
  `scheduler` without it fails loudly at boot (`requireSchedulerOwnsSync`), but `api` needs
  `OwnsSync=true` to refuse the legacy sync routes and nothing enforced that one — so this
  is now also a guard (`TestEveryRoleServiceOwnsSync`), not just scheduler's own refusal.
- `backend/internal/infrastructure/config/deploy_guard_test.go` — `composeService` gained
  `ContainerName` and `Environment` fields. New guards: `TestNoComposeServiceDeclaresContainerName`
  (discovers every service, not a hardcoded four), and `discoverRoleServices` (any service
  setting `ROLE` in its environment — deliberately not `discoverAppServices`, which would
  wrongly sweep in `migrate`) backing `TestEveryRoleServiceSetsConnectionBudget` and
  `TestEveryRoleServiceOwnsSync`. `TestRedisPersistsWithAOF` updated to look up
  `services["ledgerguard-redis"]` instead of `"redis"`.

Mutation testing: reintroducing `container_name` on `worker` fails
`TestNoComposeServiceDeclaresContainerName` by name; dropping `DB_MAX_CONNS` from `worker`
fails `TestEveryRoleServiceSetsConnectionBudget` by name; dropping `QUEUE_OWNS_SYNC` from
`scheduler` fails `TestEveryRoleServiceOwnsSync` by name. All three reverted; `git status
--porcelain` clean before commit. See `verification.md` and `task-7-report.md`.

## `sent_notifications` dedupe for daily summaries (multi-instance phase 2, task 5) — 2026-12-26

Fixes the restart-resend bug `NotificationScheduler` carried over from single-instance
operation: `checkAndSend` gated resends with a single in-memory `lastCheckedHour`, `-1`
initially, true only for the process that set it. A redeploy mid-hour — instance A sends the
09:00 summary to every user, dies, instance B boots with `lastCheckedHour == -1` — saw hour 9
as "not yet checked" and sent every summary a second time. `lastCheckedHour` was also assigned
BEFORE the send loop ran, so a crash partway through left no record of how far the batch got.
The Redis scheduler lease does not help: A is already dead, and B holds the lease legitimately
— it is simply ignorant of what A already sent.

- Migration `000062_create_sent_notifications` — `sent_notifications`, `PRIMARY KEY (user_id,
  app_id, sent_date, hour, kind)`, hour-grained (not day-grained) because `RunForHour(hour)` is
  the scheduler's own unit of work. `idx_sent_notifications_sent_at` backs the retention
  pruner only. `ExpectedSchemaVersion` → 62 in the same commit.
- `internal/infrastructure/persistence/sent_notification_repository.go` —
  `PostgresSentNotificationRepository.ClaimSend` (`INSERT ... ON CONFLICT (user_id, app_id,
  sent_date, hour, kind) DO NOTHING`, `claimed := RowsAffected() == 1`, same shape as
  `processed_webhooks.ClaimDelivery`), `ReleaseSend` (point `DELETE` by the full key), and
  `DeleteOlderThan` (same signature as `processed_webhooks`'s, so it registers as a
  `NamedAuditPruner`). No DB test harness in this package, same as `processed_webhooks`: the
  SQL shape is pinned via `readRepoSource`/`funcBody` source-text guards
  (`sent_notification_repository_test.go`), not against a real database.
- `internal/application/service/notification_service.go` — new `SentNotificationClaimer`
  interface (optional dependency, nil-checked like `pushProvider`/`slackNotifier`;
  `WithSentNotificationClaimer`). `SendDailySummary` gained `hour int, force bool` parameters
  and now: (1) claims BEFORE building/sending anything — insert-first, not insert-after, because
  insert-after would let two instances both successfully deliver before either claims, deduping
  nothing; (2) returns `nil` without sending if the claim was already held (restart-resend's
  fix); (3) on a send that TOTALLY fails (neither Slack nor any push delivered), releases the
  claim via `ReleaseSend` so a retry can actually happen — released ONLY on total failure,
  because releasing after a partial success (e.g. Slack sent, push failed) would duplicate the
  channel that already went out. `pushToTokens` now also returns how many pushes actually
  succeeded (`(sent int, err error)`), which is what makes "total failure" decidable; its other
  caller (`SendCriticalAlert`) ignores the new return value, unchanged behaviour.
- `internal/application/scheduler/notification_scheduler.go` — `dailySummarySender`,
  `sendDailySummaryToUser`, and `RunForHour` all thread `hour`/`force` through to
  `SendDailySummary`. `checkAndSend`'s own ticker-driven pass always passes `force=false`; only
  the admin trigger path may set it `true`.
- `internal/interfaces/http/handler/admin.go` — `POST
  /admin/notifications/daily-summary?hour=N&force=true` bypasses the claim; `force` rides in
  the same `details` map `auditOrRefuse` persists (`AuditActionAdminTriggerSummary`), so the
  audit row distinguishes a deliberate forced re-send from a routine, deduped trigger without a
  second action type.
- `cmd/server/admin_triggers.go` — `dailySummaryRunner.RunForHour` gained `force bool`; new
  `boolParam` helper (JSON round-tripped `bool` stays a `bool`, unlike `intParam`'s
  float64-widening case) reads `force` off the Redis-queued trigger payload.
- `cmd/server/main.go` — wires `PostgresSentNotificationRepository` into
  `NotificationService.WithSentNotificationClaimer` and registers it as
  `NamedAuditPruner{Name: "sent_notifications"}`, satisfying Phase 1 Task 11's
  every-table-pruned-or-exempt retention guard (`TestEveryTableIsEitherPrunedOrExemptWithAReason`)
  without an exemption entry.

Mutation testing (all reverted, `git status --porcelain` clean before commit):
(a) a fake `ClaimSend` hardcoded to always return `claimed=true` makes
`TestNotificationService_SendDailySummary_DedupesSameKey` fail: "push was delivered 2 times for
one (user, app, date, hour, kind); want exactly 1 — the second SendDailySummary call should
have been a no-op claimed=false return"; (b) moving the `ClaimSend` call to after the send
(insert-after) makes the same test fail with the identical message; (c) deleting `ON CONFLICT
(user_id, app_id, sent_date, hour, kind) DO NOTHING` from `ClaimSend`'s SQL makes
`TestClaimSendUsesOnConflictDoNothing` fail: "ClaimSend's INSERT does not ON CONFLICT (user_id,
app_id, sent_date, hour, kind) DO NOTHING — without the full key as the conflict target, a
duplicate send could be admitted by a weaker constraint, or the statement could fall back to a
read-then-write race". See `verification.md` and `task-5-report.md`.

## 2026-12-26: Daily summary panic containment + lastCheckedHour retry fix (two review findings on d846b73)

Review of the `sent_notifications` dedupe fix (d846b73) found two gaps it left behind:

- `internal/application/service/notification_service.go` — `SendDailySummary` now has a
  `defer`/`recover` wrapping the whole send (after the preference check), returning `(err
  error)` (named return) instead of a bare `error` so the recover can set it. A panic inside
  `pushToTokens`/`SendSlack` after `ClaimSend` already succeeded would otherwise strand that
  `(user_id, app_id, sent_date, hour, kind)` row forever — no release branch below the panic
  point ever runs. The recover: logs at `Error` with the user id, app id, hour, and the
  recovered value; releases the claim via `ReleaseSend` ONLY if this call actually held one
  (`claimHeld`, set `true` right after a successful `ClaimSend`, so a panic before claiming
  never tries to release a claim nobody took); and sets the named return to a non-nil error so
  the caller sees a failure, not a silent success. `ReleaseSend`'s own error is only logged
  (`Warn`), never re-raised, so the release path cannot itself panic the handler again. This
  lives in the service, not the scheduler's loop, deliberately: the claim lifecycle
  (claim/release) is already owned by `s.sentNotifClaimer` here, and the scheduler has no
  access to the claimer at all — splitting recovery into the scheduler would mean either
  duplicating the release logic there or reaching back into the service to run it, both worse
  than keeping panic-recovery and claim-release as one unit. A consequence: the scheduler needs
  no NEW recover of its own for this — a per-user panic in production never reaches
  `checkAndSend`'s loop in the first place, so it was already contained at the smallest
  possible granularity (one user's one send) without adding a second recover layer. The
  existing per-TICK recover in `notification_scheduler.go`'s `run()` is now a pure backstop for
  anything this doesn't cover.
- `internal/application/scheduler/notification_scheduler.go` — `checkAndSend`'s
  `lastCheckedHour = currentHour` assignment moved from before the send loop to after it
  completes in full. Previously it was set immediately after the once-per-hour gate, before
  the query or the loop ran at all — the exact in-memory "did I already do this" pattern
  `sent_notifications` was built to replace, just relocated to a different bug: a batch
  aborted part-way (by a query error, zero users, a panic, or — observed directly — a lost
  scheduler lease) had already marked the hour done, so the remaining users got nothing from
  that process until a different tick or instance somehow revisited the hour. Each early-return
  path now leaves the marker in the state the fix intends: the query-error path returns WITHOUT
  marking (the check never ran at all, so the next tick must retry the whole thing); the
  zero-users path DOES mark — but that one is a **carry-over, not a decision made here**: the
  old code marked the hour before the query even ran, so zero users already ended the hour, and
  this change only moved the marker for the paths that have users. The pre-existing gap it keeps
  is that a preference row created later in the same hour is not picked up until the next hour.
  Reviewed and kept rather than examined; the lease-lost-mid-loop path returns WITHOUT marking (the batch was
  real and incomplete, so the next tick — this instance regaining the lease, or another
  instance — must retry the remaining users); and the normal completion path marks only once
  every user in `userIDs` was attempted. A comment at the final assignment states why this move
  is safe only now: re-attempting the hour would once have resent to every user already
  reached, because nothing recorded who was done; it is idempotent today purely because
  `ClaimSend`'s `(user_id, app_id, sent_date, hour, kind)` primary key makes an already-sent
  user's retry a no-op. The in-memory marker could not have been moved before that table
  existed — that dependency is the reason this bug outlived d846b73's fix instead of being
  caught by it.

Tests added — `internal/application/service/notification_service_test.go`:
`TestNotificationService_SendDailySummary_RecoversPanicAndReleasesClaim` (a panicking
`SendPush` for one token: the call returns a non-nil error, zero deliveries happened, and a
retry with a working provider for the identical key delivers — proving the claim was
released, not stranded). `mockPushNotificationProvider` gained a `panicToken` field.

Tests added — `internal/application/scheduler/notification_panic_test.go` (new file):
`TestNotificationScheduler_PanicForOneUser_DoesNotAbortBatchAndReleasesClaim` — an end-to-end
test using the REAL `*service.NotificationService` (not the stub sender used elsewhere in this
package), because the fix lives inside `SendDailySummary` and a stub would bypass it entirely.
userA's device token panics; userB must still be delivered to (batch continuation), and a
direct retry for userA afterwards must deliver (claim released). Asserts on
`panicPushProvider.sent` — real, externally visible deliveries — never on the local
`schedulerFakeClaimer`'s own bookkeeping.
`TestNotificationScheduler_LeaseLostMidBatch_RetriedOnNextTick` — uses the existing stub
sender; a lease lost between two users on tick 1 must result in the second user being reached
on tick 2 (same hour), proving the aborted batch is retried rather than skipped.
`stubSummarySender` (in `demo_exclusion_test.go`) gained a `userIDs []uuid.UUID` field so this
test can distinguish which user was actually sent to.

Mutation testing (all reverted, `git status --porcelain` clean before commit):
(a) removing the per-user `defer`/`recover` in `SendDailySummary` → both
`TestNotificationService_SendDailySummary_RecoversPanicAndReleasesClaim` and
`TestNotificationScheduler_PanicForOneUser_DoesNotAbortBatchAndReleasesClaim` fail: the test
process itself panics —
`panic: simulated SendPush panic for boom-token [recovered, repanicked]` — because nothing in
the call stack recovers it anymore, which also means userB's send and the stranded-claim
assertion never get the chance to run; (b) keeping the recover but gating the `ReleaseSend`
call off (`if false && claim && claimHeld`) → both tests fail on the stranded-claim assertion
specifically: "retry after a panic-released claim delivered 0 times; want exactly 1 — the
claim row was not released after the recovered panic" /
"retry for userA delivered []; want exactly [boom-token] — the panic left userA's claim
unreleased (stranded)"; (c) moving `s.lastCheckedHour = currentHour` back to before the send
loop in `checkAndSend` → `TestNotificationScheduler_LeaseLostMidBatch_RetriedOnNextTick` fails:
"userB was never reached after the lease-lost batch's next tick — lastCheckedHour was advanced
before the loop finished, so the retry was skipped". Negative controls stayed green throughout
all three mutations: `TestNotificationService_SendDailySummary_DedupesSameKey` and
`TestNotificationService_SendDailySummary_KeepsClaimOnPartialFailure`.

`go build ./... && go vet ./... && go test ./... -count=1` green: 1658 passing subtests, 0
failures (up from 1653 after d846b73 — 5 new top-level tests/subtests added, none removed).
Domain layer untouched. `deploy/cohost/docker-compose.cohost.yml` and
`backend/internal/infrastructure/config/deploy_guard_test.go` not touched, per instruction.

## Task 8: Metrics — three Prometheus instruments + protected /metrics (2026-12-26)

**Why.** Phase 3's exit criterion is "scale when something measured says to", and
`internal/infrastructure/observability` had zero importers — nothing was measurable. This adds
the three instruments the phase-2/3 SDD brief named and exposes them behind auth.

**Revive-or-replace decision: replaced, did not revive.** `observability/` (`health.go`,
`metrics.go`) had zero importers (confirmed by `grep -rl` across every `*.go` file before
starting) and neither file contained the three instruments this task needs — `metrics.go` was
a generic, never-wired HTTP/DB/cache/business-metrics kit built against a `chi` middleware
pattern and a package-level `var DefaultMetrics` global; `health.go` duplicated
`internal/interfaces/http/handler.HealthHandler`, which is the one actually wired into
`router.Config` and used in production. Reviving either would have meant either growing a
second, still-unwired metrics surface alongside this one, or gutting `metrics.go` down to
nothing and keeping an empty package for no reason. **Both files were deleted** (`git rm
-rf internal/infrastructure/observability`) in the same change that adds
`internal/infrastructure/metrics/`. There is exactly one metrics package now.

**Three instruments** (`internal/infrastructure/metrics/metrics.go`, `queue_depth.go`):

1. `ledgerguard_partner_api_rate_limit_wait_seconds_total{partner_org_id}` — Counter.
   Cumulative seconds a caller spent **blocked** inside
   `internal/infrastructure/external/shopify_partner_client.go`'s `tokenBucket.wait` — only
   while actually blocked (a token available on arrival contributes 0, so the counter measures
   contention, not call volume). `tokenBucket` gained a `waitSeconds prometheus.Counter` field
   (guarded by its own mutex, since `setWaitRecorder` can run concurrently with `wait()` on a
   shared per-org bucket) and a `setWaitRecorder` method; `ShopifyPartnerClient` gained
   `rateLimitWait *prometheus.CounterVec` and `WithRateLimitWaitMetric(...)`, resolved lazily
   via `waitCounterFor(orgID)` at every `getLimiterForPartner` call (cache hit or miss) and at
   the global-fallback-limiter path in `executeWithRetry`, so the metric is correct regardless
   of functional-option ordering. Named and labeled deliberately to survive phase 3 Task 10's
   swap to a Redis-backed shared limiter — whatever measures the wait there must increment this
   SAME series under this SAME name, not invent a new one; see the doc comment on
   `Registry.RateLimitWaitSeconds`.
2. `ledgerguard_full_sync_duration_seconds{app_id,status}` — Histogram ("nightly wall-clock per
   app"). `FullSyncProcessor` gained a `duration *prometheus.HistogramVec` field and
   `SetMetrics(...)`; `Process` now has a named return (`procErr error`) and a `defer` (guarded
   by `p.duration != nil`) that observes `time.Since(start)` labeled by `payload.AppID` and
   `status` ("success" if `procErr == nil`, else "failure") — covering every return path
   (success, any `fmt.Errorf` early return, and the `ErrPartialFailure` sentinel) without
   duplicating the call at each one.
3. `ledgerguard_queue_depth{queue}` — a `prometheus.Collector` (`QueueDepthCollector`), not a
   polled Gauge: `Collect()` calls `LLen` on redis itself at scrape time, so the value is never
   stale between scrapes and there is no background goroutine to leak or race at shutdown. Reads
   skip (do not zero-report) a key that fails to read. Wired in `main.go` only when
   `redisClient != nil`, mapping `queue.RegularQueueKey → "regular"` and
   `queue.FullSyncQueueKey → "full_sync"` — both queues are drained by the worker role's two
   pools; "per role" in the brief is realized as "per queue", since there is no OS-process-role
   axis to split on (both pools live in the same role).

**`/metrics` protection.** `router.Config` gained `PrometheusHandler http.Handler`. In
`router.New` it is mounted as `r.With(cfg.InternalMW).Get("/metrics", ...)` — but **only if
both `PrometheusHandler` and `InternalMW` are non-nil**; a deployment with no `INTERNAL_KEY`
configured gets no `/metrics` route at all rather than an unguarded one (fail-safe direction,
same shape as the webhook/admin routes elsewhere in this router). This is distinct from
`/health`, registered earlier in the same function with no middleware — `/health` answers "is
this process up" (meant for an unauthenticated probe); `/metrics` answers "how much is flowing
through this process, for which apps", which leaks tenant counts, sync volumes and timings and
must not be reachable the way `/health` is now that nginx proxies `location /`.

Separately, `cmd/server/main.go` only ever builds `router.New` (the mux with this route) for
the `api`/`all` roles; `worker` and `scheduler` get `router.NewHealthOnly`, which does not
define `/metrics` (or any other route besides `/health`) at all — so "api role only" holds at
two independent levels: the route itself requires `InternalMW`, and the `worker`/`scheduler`
role surface never gets this mux in the first place.

**Mutation testing** (all reverted; `git status --porcelain` clean before commit):
(a) commenting out `counter.Add(time.Since(start).Seconds())` in `tokenBucket.wait` (kept
`_ = time.Since(start)` so the function still compiles) → `TestTokenBucketWait_RecordsBlockedTimeOnlyWhenBlocked`
fails: "GUARD FAILED TO DISCOVER ITS SUBJECT: limiter counter did not increase after
tokenBucket.wait genuinely blocked for 52.025334ms; got counter=0";
(b) dropping `r.With(cfg.InternalMW)` from the `/metrics` registration in `router.go` →
`TestMetricsRouteRequiresInternalKey/unauthenticated_request_is_refused` fails: "GUARD FAILED
TO DISCOVER ITS SUBJECT: unauthenticated GET /metrics returned 200 — this route is public to
the internet..." and `.../wrong_key_is_refused` fails: "GET /metrics with wrong X-Internal-Key
= 200, want 401";
(c) adding a `/metrics` route directly to `router.NewHealthOnly` (the "non-api role" mux) →
`TestMetricsNotServedByHealthOnlyRouter` fails: "GET /metrics on the health-only router
(worker/scheduler role) = 200, want 404 — this role must not serve /metrics at all".
Negative controls (`TestMetricsRouteRequiresInternalKey/correct_key_reaches_the_real_handler`,
`TestHealthOnlyRouterServesHealth`) stayed green throughout.

**Tests added:**
`internal/infrastructure/metrics/queue_depth_test.go` —
`TestQueueDepthCollector_ReportsLiveLengthPerQueue`,
`TestQueueDepthCollector_ReportsZeroForEmptyQueue` (an empty-but-reachable queue must report 0,
not be omitted — omission reads as "no data" on a dashboard, a different and worse signal),
`TestRegistry_RegisterQueueDepthWithNilReaderIsNoop`.
`internal/infrastructure/external/rate_limit_wait_metric_test.go` —
`TestTokenBucketWait_RecordsBlockedTimeOnlyWhenBlocked` (asserts the fast path records 0,
distinguishing contention from ordinary traffic — a counter that moves on the fast path can't
tell them apart),
`TestShopifyPartnerClient_RateLimitWaitLabeledByOrg` (org-a blocking must not bleed into
org-b's series).
`internal/infrastructure/queue/processors/full_sync_metrics_test.go` —
`TestFullSyncProcessor_ObservesDurationPerApp` (asserts exactly 0 samples before `Process`
runs and exactly 1 after, discovered by `app_id` from the real payload, not a hardcoded
placeholder),
`TestFullSyncProcessor_ObservesDurationOnPartialFailure` (a failing run must land on
`status=failure` for the same `app_id`, never silently on `status=success`).
`internal/interfaces/http/router/metrics_route_test.go` —
`TestMetricsRouteRequiresInternalKey` (3 subtests: unauthenticated, wrong key, correct key —
built on the REAL `router.New` + REAL `middleware.NewInternalKeyMiddleware`, exercised via
`httptest`, never calling the handler directly),
`TestMetricsNotMountedWithoutInternalMW`, `TestMetricsNotServedByHealthOnlyRouter`.

**Dependency note:** `go.sum`/`go.mod` gained `github.com/kylelemons/godebug v1.1.0 //
indirect` — a transitive test-only dependency of
`github.com/prometheus/client_golang/prometheus/testutil`, itself already a direct dependency
(`client_golang v1.23.2`, present since before this task). No new top-level dependency was
chosen; `go get` only resolved what `testutil` already required.

`go build ./... && go vet ./... && go test ./... -count=1` green: 1671 passing subtests, 0
failures (up from 1658 at BASE `ba63673` — 13 added: `TestTokenBucketWait_RecordsBlockedTimeOnlyWhenBlocked`
and `TestShopifyPartnerClient_RateLimitWaitLabeledByOrg` (2); `TestFullSyncProcessor_ObservesDurationPerApp`
and `TestFullSyncProcessor_ObservesDurationOnPartialFailure` (2); `TestMetricsRouteRequiresInternalKey`
(3 subtests) plus `TestMetricsNotMountedWithoutInternalMW` and `TestMetricsNotServedByHealthOnlyRouter`
(5 total); `TestQueueDepthCollector_ReportsLiveLengthPerQueue`,
`TestQueueDepthCollector_ReportsZeroForEmptyQueue`, `TestRegistry_RegisterQueueDepthWithNilReaderIsNoop`
(3); none removed). Domain layer
untouched — `internal/infrastructure/metrics` is infrastructure, and the only domain-adjacent
file touched (`full_sync_processor.go`) is itself infrastructure (`internal/infrastructure/queue/processors`).

## Task 9: Phase-2 documentation — one container becomes four, and why only the scheduler needed a lease (2026-12-26)

Pure documentation task: no Go code touched. `go build ./... && go vet ./... && go test
./... -count=1` unchanged and green (same count as BASE `67e9d08`, since nothing in
`backend/` was edited).

### Diagrams

`docs/C4_current.puml`: phase 1 deliberately left this diagram alone (not a topology
change). Phase 2 genuinely is one — added four `Container()` nodes (`api`, `worker`,
`scheduler`, `migrate`) above the existing `Container_Boundary("API Server")`, with
relations to Postgres/Redis sized per the connection-budget comment and `depends_on`
edges to `migrate`. The existing boundary is retitled "shared codebase, compiled into
every role above" rather than rewritten — the role split does not change which
components the codebase has, only which subset each process constructs
(`role.RunsWorkers()` / `role.RunsSchedulers()` / `role.ServesOnlyHealth()`).

`docs/SEQUENCE_current.puml`: two new pages (25, 26) — "Leased Scheduler (Multi-Instance
Failover)" (acquire → steady-state renewal/standby → crash → TTL expiry → failover, with
the run-on-acquire and errored-vs-refused-renewal behaviours called out) and "Admin
Scheduler Trigger (Async, Cross-Role)" (publish via the capped Lua script, 202 + job id,
scheduler-role BRPOP consumer, per-trigger panic recovery). The pre-existing "Manual
Trigger (Admin)" / "Internal Trigger (Cloud Scheduler)" sub-sections inside "Daily
Catch-Up Sync Flow" showed `API -> DCS: RunOnce(...)` as a direct in-process call — true
before ADR-075, false now that both routes publish to Redis and the scheduler role
consumes. Replaced with a note pointing at the new page 26 rather than left standing
next to it contradicting it. Both files re-rendered with `plantuml -tsvg` (26 and the
C4 diagram's remote `!include` both resolved) to confirm they still parse; not merely
`-checkonly`'d.

**Not done — the full `docs/prompts/diagram-audit-prompt.md` scope.** That prompt also
covers frontend-flutter screen/provider diagrams, the Postman collection, and a full
cross-diagram consistency pass. None of those are touched by a process-topology change
(no new entity, no new HTTP route, no new screen), so they were left alone rather than
audited — scoped down deliberately, stated here rather than silently.

### `docs/derivations/process-topology.md` (new)

13-step chain, plus a centrepiece section arguing the load-bearing asymmetry: a queue
consumer (`④`) needed no new machinery because `BRPOP` already arbitrates delivery across
N workers (pre-existing, phase 1); a scheduler's tick (`⑥`-`⑩`) is produced locally by
each instance's own timer, with nothing downstream to arbitrate it, which is why the
lease had to exist *upstream* of the tick rather than reuse `BRPOP`'s guarantee.
`scripts/verify-citations.sh docs/derivations/process-topology.md` — every citation
resolved `ok` (0 MISSING, 0 SUSPECT) after three rounds of line-number correction against
HEAD (several initial citations landed on doc comments, a closing brace, or a blank line
one construct off from the intended code — `admin_triggers.go`'s two timeout consts,
`roles.go`'s Role enum, `lease.go`'s struct/const declarations, `main.go`'s
`requireSchedulerOwnsSync` call site and health-only mux branch). Added to
`docs/derivations/README.md`'s index.

### Three ADRs — only two written; the third already existed

`DECISIONS.md` ADR-077 (`QueueConfig.Enabled` splitting into `OwnsSync`/`RunsWorkers`,
commit `c8a2e57`) and ADR-078 (`/metrics` reachable only on the `api` role, behind
`InternalMW`, commit `67e9d08`) are new, documenting decisions that shipped as plain
`refactor:`/`feat:` commits with no ADR at the time.

**The third requested ADR — "the scheduler's independent renewal timer" — was not
written, because it already exists.** ADR-076 ("One active scheduler per deployment,
with a renewal timer of its own", accepted 2026-12-25) is, word for word, the decision
the brief asked for: two independent timers (renewal cadence vs. work interval), TTL
decoupled from the work interval specifically to avoid a 72-hour lease on audit
retention. Writing a second ADR for the same decision would be a duplicate record, not a
missing one — the brief's author evidently did not have ADR-076 in view when scoping
this step. Stated here rather than padding the numbering with a redundant entry; see
`task-9-report.md` for the full reasoning.

### A real gap found while writing ADR-078, not invented to fill space

`FullSyncProcessor.SetMetrics` wires the `api` role's own `FullSyncDuration` histogram
(constructed because `cfg.Queue.OwnsSync` alone satisfies the construction gate at
`main.go:1096`), but `Process()` only ever runs inside a `WorkerPool` started
`if role.RunsWorkers()` (`main.go:1181`) — false on `api`. Since `/metrics` exists only on
the `api` role (ADR-078), the histogram an operator can scrape never receives an
observation; the real observations land in the `worker` role's own process-local
registry, which has no `/metrics` route. Recorded in `future.md` ("FullSyncDuration is
write-only on worker and permanently empty on api") rather than fixed — out of this
task's file scope, and Task 8 owns that instrument.

## Task 8 (fix1): `/metrics` reachable from `worker`/`scheduler`, not only `api` (2026-12-26)

Fixes the gap Task 9 found and recorded in `future.md` and ADR-078: `FullSyncDuration`
and `RateLimitWaitSeconds` are produced INSIDE a `worker` process (full-sync queue
processing and the Partner API calls it makes), but `/metrics` previously existed only
on the `api` role — `router.NewHealthOnly` took no `PrometheusHandler`/`InternalMW` at
all, so `worker`/`scheduler` had no `/metrics` route under any configuration. Those two
series therefore read as permanently zero on the only process anyone could scrape.

**Change.** `router.NewHealthOnly` (`backend/internal/interfaces/http/router/health_only.go`)
gained two parameters, `prometheusHandler http.Handler` and
`internalMW func(http.Handler) http.Handler`, and mounts `GET /metrics` behind
`internalMW` when and only when BOTH are non-nil — the identical gate `router.New` uses
at `router.go:166-167` (a deployment with no `INTERNAL_KEY` gets no `/metrics` on this
mux either, rather than an unguarded one). `/health` stays registered unconditionally and
outside that gate, unaffected. `cmd/server/main.go`'s call site
(`role.ServesOnlyHealth()` branch) now passes `metricsRegistry.Handler()` and `internalMW`
— the SAME values `routerCfg.PrometheusHandler`/`routerCfg.InternalMW` already carry for
the `api` path, not a second registry or a second key. `metricsRegistry` and `internalMW`
are both built once per process, unconditionally on role (confirmed by reading
`main.go:233-244` and `:1410-1416`), so every role — including `worker`/`scheduler` — can
expose whatever its own process actually produced. No cross-process aggregation was
added or attempted; each replica still only exposes its own in-process registry, which is
the correct unit for Prometheus's per-replica scrape model.

**Tests added.**
- `internal/interfaces/http/router/metrics_route_test.go`:
  `TestHealthOnlyMetricsRequiresInternalKey` (test 1 — unauthenticated `GET /metrics` on
  the real `NewHealthOnly` + real `InternalKeyMiddleware`, via `httptest`, refused),
  `TestHealthOnlyMetricsReachableWithCorrectKey` (test 2 — correct key reaches the real
  handler, non-empty body), `TestHealthOnlyHealthStaysUnauthenticated` (test 3 — `/health`
  on the SAME mux stays open even once `/metrics` is wired behind the key — this is the
  compose healthcheck probe (`wget http://localhost:8080/health`, `restart:
  unless-stopped` on every service), so a regression here restarts every worker/scheduler
  container forever).
- `TestMetricsNotServedByHealthOnlyRouter` (pre-existing, in the same file) was UPDATED,
  not deleted or weakened: its premise ("NewHealthOnly never serves `/metrics`") is now
  false by design, so it now asserts the fail-safe direction instead — with no
  `PrometheusHandler`/`InternalMW` supplied (`nil, nil`), the route is absent. That is the
  same property `TestMetricsNotMountedWithoutInternalMW` already asserts for `router.New`,
  applied to the other mux — not a narrower check on the same thing, a check of the
  opposite thing the old test asserted, which the comment above it spells out.
- `cmd/server/metrics_reachability_test.go`:
  `TestMetricsReachableFromTheRoleThatProducesEachInstrument` — test 4, "the one that
  would have caught this defect." For each of the three instruments
  (`RateLimitWaitSeconds`, `FullSyncDuration`, `QueueDepth`), and for every role
  `allRoles()` returns whose process actually produces that instrument (a static fact
  recorded as a `produces func(Role) bool` predicate per instrument, with the real call
  site cited in a comment — this is NOT discoverable by AST/shape inspection the way
  `roles_test.go`'s predicate discovery is, since "which role's goroutines call
  `Observe()`/`Add()`" is a dataflow fact through queue-processor wiring, not a method
  signature), builds the mux that role would REALLY get
  (`buildRouterForRole`, mirroring `main.go`'s own `role.ServesOnlyHealth()` branch), and
  asserts `GET /metrics` with the correct key returns 200 with the instrument's metric
  name present in the exposition body. `t.Fatalf`s if the discovery finds zero
  `(instrument, role)` pairs to check (it finds 8: `RateLimitWaitSeconds`/`worker`,
  `RateLimitWaitSeconds`/`all`, `FullSyncDuration`/`worker`, `FullSyncDuration`/`all`,
  `QueueDepth`/`api`, `QueueDepth`/`worker`, `QueueDepth`/`scheduler`, `QueueDepth`/`all`).
  Each Vec instrument is given one real observation before the request (`.Add`/`.Observe`)
  — a `CounterVec`/`HistogramVec` with no recorded label combination emits nothing from
  `Collect()`, so without this the test would pass even if the series could never reach
  `/metrics` at all. `QueueDepth` is backed by a real `miniredis` instance (already a
  direct test dependency via `internal/infrastructure/metrics/queue_depth_test.go`), not a
  fake, since its `Collect()` reads redis live.

**Mutations run and reverted** (backup/restore via `cp`, confirmed `diff` identical and
`git status --porcelain` clean before committing):
1. Drop `.With(internalMW)` from the health-only `/metrics` mount (leave the route
   unauthenticated). Build still green. `TestHealthOnlyMetricsRequiresInternalKey` failed:
   `"GUARD FAILED TO DISCOVER ITS SUBJECT: unauthenticated GET /metrics on the health-only
   router returned 200 — got body: \"# fake prometheus exposition\\n\""`. The two other
   new tests (`TestHealthOnlyMetricsReachableWithCorrectKey`,
   `TestHealthOnlyHealthStaysUnauthenticated`) and the negative control
   `TestMetricsNotServedByHealthOnlyRouter` stayed green, as expected (this mutation adds a
   route, it does not touch `/health` or the no-handler case).
2. Remove the `/metrics` mount from `NewHealthOnly` entirely (revert to the pre-fix
   shape — no route under any configuration). Build still green (unused params are legal
   in Go). `TestHealthOnlyMetricsReachableWithCorrectKey` failed: `"GET /metrics on the
   health-only router with correct X-Internal-Key = 404, want 200"`. Test 4
   (`TestMetricsReachableFromTheRoleThatProducesEachInstrument`) failed on exactly the
   `worker`/`scheduler` subtests — `RateLimitWaitSeconds/worker`, `FullSyncDuration/worker`,
   `QueueDepth/worker`, `QueueDepth/scheduler` all failed with "GET /metrics = 404, want
   200 — <instrument> is produced inside this role's process but its /metrics is not
   reachable there"; `.../all` and `QueueDepth/api` stayed green (role `all` and `api`
   never lost their route under this mutation). **This is the pre-fix shape exactly**, so
   it is also the confirmation requested that test 4 would have failed at BASE (`c78c9ac`)
   had it existed then — BASE's `NewHealthOnly` took no `PrometheusHandler`/`InternalMW`
   parameters at all, i.e. unconditionally the same as this mutation for every role this
   test checks.
3. Apply `internalMW` to `/health` on the health-only mux as well. Build still green.
   `TestHealthOnlyHealthStaysUnauthenticated` failed: `"GET /health on the health-only
   router (with /metrics wired behind the internal key) = 401, want 200 unauthenticated —
   this is the compose healthcheck probe"`. The pre-existing, unrelated
   `TestHealthOnlyRouterServesHealth`/`TestHealthOnlyRouterServesNothingElse`/
   `TestHealthOnlyRouterNotFoundNamesTheRole` (which call `NewHealthOnly` with
   `nil, nil`) additionally panicked (`nil pointer dereference` inside chi's middleware
   chain — `r.With(nil)` stores a nil middleware that panics when actually invoked), an
   even stronger failure signal than a clean test failure.
   `TestMetricsNotServedByHealthOnlyRouter` (negative control, also called with
   `nil, nil`) panicked for the identical reason rather than passing — recorded here
   rather than claimed as "stayed green" for this one mutation, since a panic is not a
   silent pass either.

All three mutations reverted via `cp` from a pre-mutation backup; `diff` confirmed
byte-identical to the pre-mutation file before re-running the full suite.

**Full suite.** `go build ./... && go vet ./... && go test ./... -count=1` green.
1683 passing subtests (BASE `c78c9ac`: 1671); the +12 are the three new
`metrics_route_test.go` tests plus `TestMetricsReachableFromTheRoleThatProducesEachInstrument`
and its 8 discovered subtests (1 + 2 + 1 + 8 = 12).

`DECISIONS.md` ADR-078 appended with a "Superseded" note (not rewritten) — the ADR's own
option table had rejected "mount `/metrics` on every role" for a reason (`worker`/
`scheduler` have no `router.New()` call) that remains true of `router.New` specifically,
but the ADR's own documented consequence (the two instruments permanently unreadable)
made that the only option that actually closes the gap. `future.md`'s "FullSyncDuration
is write-only..." entry marked `~~struck~~` / FIXED with a pointer to this entry, per
CLAUDE.md's convention for closed findings, rather than deleted.

## Task 10: Redis Partner API rate limiter, fleet-wide per org (2026-12-26)

**Why.** The Shopify Partner API rate limiter is keyed by org
(`shopify_partner_client.go`'s `getLimiterForPartner`), but the sync lock is keyed by app
(`queue.LockManager`). Two apps of one partner org are allowed to sync concurrently by
design — at one process they share an in-memory bucket and respect one budget; at two
processes they are two private buckets against one real Shopify quota. This was the last
correctness barrier to running a second `worker` instance, not a throughput feature.

**What changed.**
- New `internal/infrastructure/external/partner_rate_limiter.go`: `PartnerRateLimiter`
  interface (`Wait(ctx, orgID) error`), optional `RateLimitPenalizer` interface
  (`Penalize(ctx, orgID, d) error`), `RedisRateLimiter` (atomic Lua token bucket, fleet-wide,
  keyed `lg:ratelimit:partner:<orgID>`, using Redis's own `TIME` for clock consistency across
  instances), and `legacyInProcessLimiter` (a zero-behavior-change adapter of the
  pre-existing in-process map/`tokenBucket` to the same interface).
- `shopify_partner_client.go`: added `partnerLimiter PartnerRateLimiter` field and
  `WithPartnerRateLimiter` option; `executeWithRetry` now has one call site
  (`limiter.Wait(ctx, orgID)`) instead of branching on the per-org map vs. the process-global
  fallback, and its 429 branch calls `Penalize` (via a type assertion to
  `RateLimitPenalizer`) with the `Retry-After` duration when present, else `BaseBackoff`.
  The old map/`tokenBucket` code (`getLimiterForPartner`, `newTokenBucket`, etc.) is
  UNCHANGED and still backs `legacyInProcessLimiter` — ROLE=all / local dev / no-Redis
  deployments are unaffected.
- `cmd/server/main.go`: when `redisClient != nil`, installs a `RedisRateLimiter` via
  `WithPartnerRateLimiter`, passing `metricsRegistry.RateLimitWaitSeconds` to
  `WithRedisRateLimiterMetric` — the same CounterVec the in-process path already reports to,
  so `partner_api_rate_limit_wait_seconds_total` (task 8) is continuous across the switch.

**Eight decisions recorded in ADR-079** (`DECISIONS.md`): all eight took the brief's stated
default — fail closed on a Redis error, fleet-global burst, full initial fill, Lua
wait-until with a single sleep (not a poll loop), fleet-wide 429 penalty, empty org id
falls back to one shared bucket (covered for both limiter kinds), rate/burst supplied
per-call (not baked into Redis state at bucket creation, so a future per-org override needs
no interface change), and request-count (not GraphQL cost-point) accounting.

**Tests** (`partner_rate_limiter_test.go`, 7 new top-level tests, `miniredis`-backed per this
repo's existing convention — two "instances" are two `*redis.Client` connections to one
`miniredis`, not two servers): shared-budget-across-instances (proven via a
`context.DeadlineExceeded` on the second instance, not a timing guess), fail-closed on a
killed Redis, fleet-wide penalty (and that it does not leak across orgs), penalize-zero is a
no-op, wait-metric continuity with the existing series (including the `"unknown"` label
fallback), and the empty-org / 429-penalize wiring at the `executeWithRetry` call site via a
`fakeRateLimiter`.

**Mutations run and reverted** — see `TEST_PLAN.md` §Task 10 for verbatim failure messages:
(a) `Wait` made to fail open, (b) the Lua bucket keyed per-instance instead of fleet-wide,
(c) the 429 branch's fleet-wide `Penalize` call dropped. Each failed its target test by name
before being reverted; `git diff` confirmed byte-identical to pre-mutation in every case.

**Full suite.** `go build ./... && go vet ./... && go test ./... -count=1` green. 1690
passing subtests (BASE `2a4aa0f`: 1683; +7 new top-level tests, no new `t.Run` subtests).

**Out of scope** (filed to `future.md`): real GraphQL-cost-point accounting instead of
request-count; a per-org rate override table (decision 7 makes adding one cheap, but none
exists yet).

## 2026-12-26 — Task 11: Re-derive `childWaitTimeout` for the fleet-wide rate limiter (multi-instance phase 2/3)

Task 10 moved the Shopify Partner API rate limiter from one bucket per PROCESS to one
bucket per partner ORG, shared fleet-wide (ADR-079). That silently invalidated
`childWaitTimeout` (`full_sync_processor.go`): the comment sizing it at 2h assumed a
per-process budget, under which one app's `status_sync` wave could never be slowed by
another app's syncing. With the shared bucket, same-org apps now queue behind each other,
and a wave that legitimately took 40 minutes at one instance can take up to ~2h at the
planned fleet size (N=3) — exactly the old deadline, with zero margin. Shipping task 10
without re-deriving this turns a throughput ceiling into a nightly `waitForChildren`
abandonment (ADR-060).

**What changed:**
- `internal/infrastructure/queue/processors/full_sync_processor.go`: `childWaitTimeout` is
  now `worstCaseContendedWaveDuration * waitMarginFactor` = `(40m * 3) * 3` = **6h**, built
  from five named constants (`fullSyncWorkersPerInstance`, `plannedInstances`,
  `maxConcurrentWavesPerOrg`, `singleAppWaveDurationAtN1`, `waitMarginFactor`), each cited to
  where its value comes from. The accompanying comment states explicitly which assumptions
  make the number wrong (fleet size/worker count changing, the 40-minute baseline going
  stale, `SHOPIFY_RATE_LIMIT_RPS` changing, `status_sync` no longer being the long pole, a
  fleet-wide 429 penalty extending the wait) — not just the arithmetic.
- `internal/infrastructure/queue/lock.go`: `lockTTL` stays at `2 * time.Hour`, unchanged.
  Added a comment explaining why it is now intentionally UNEQUAL to `childWaitTimeout`
  (ADR-080): `lockTTL` bounds how long a crashed worker's lock survives before crash
  recovery reclaims it, decoupled from job duration by the independent heartbeat/lock-extension
  loop (`worker.go`'s `heartbeatLoop`, ticking every `lockExtensionInterval` for the whole
  life of a running job); `childWaitTimeout` bounds how long THIS orchestrator waits on its
  own children. They shared a value before this task by coincidence, not by dependency.
- `internal/infrastructure/queue/processors/full_sync_timeout_test.go` (new): the Step 1
  guard — see `TEST_PLAN.md` "Task 11" for both tests and the verbatim mutation output.
- `internal/infrastructure/config/config.go`: `config.Load` now refuses
  `shopify.rate_limit_rps <= 0` with an error (rider from task 10's review — `0` divides by
  zero in `RedisRateLimiter`'s Lua `waitScript`). The env-var path already guarded this; the
  YAML-file path did not.
- `internal/infrastructure/config/config_test.go`: two new tests, see `TEST_PLAN.md`.

**ADR-080** (`DECISIONS.md`) records the full derivation, why the brief's literal
`instances x workers x apps-per-org / rate` formula double-counts (apps-per-org is a cap on
concurrency, not a further multiplier, because the worker pool's own size is the hard
concurrency ceiling regardless of how many apps an org owns), the `childWaitTimeout` vs
`lockTTL` decoupling decision and its reasoning, and all three mutations' verbatim output.

**Mutations run and reverted** — see `TEST_PLAN.md` "Task 11" for verbatim failure output:
(a) `childWaitTimeout` reverted to `2h`, (b) `lockTTL` re-equalised to `6h`, (c) the new
`RateLimitRPS` validation removed. Each failed its target test by name; all reverted,
`git status --porcelain` clean before committing.

**Full suite.** `go build ./... && go vet ./... && go test ./... -count=1` green. 1694
passing subtests (BASE `fb6281e`: 1690; +4 new top-level tests, no new `t.Run` subtests).

**Out of scope** (filed to `future.md`): making `childWaitTimeout` read
`SHOPIFY_RATE_LIMIT_RPS`/fleet size from config at runtime instead of being a hand-derived
constant.

## 2026-12-26 — Task 12: nginx sees more than one instance (multi-instance phase 2/3)

**⚠ UNAPPLIED.** `deploy/cohost/nginx-ledgerguard.conf` is appended, manually, to
checkoutmate's **production** nginx on the shared Hetzner VPS — a different product's live
ingress. This task only writes and commits the change for review. No SSH, no `docker exec`,
no `nginx -t`/`nginx -s reload` against anything real was run. The operator applies it per
`deploy/cohost/README.md` §4, which now says a reload is required and what to check
afterward.

**The defect:** `:31` was `proxy_pass http://ledgerguard-api:8080;` — a bare literal with no
`resolver`. nginx resolves a bare upstream literal once, at config load, and caches it for
the life of the worker process. Docker's embedded DNS round-robins `ledgerguard-api` once
Compose scales it to N containers, but nginx never asks again — it keeps sending every
request to whichever single IP it resolved first. Load balancing that reads as configured
and is not; if that first container is the one a rolling deploy replaces, nginx proxies to
a dead address.

**The fix:**
- `resolver 127.0.0.11 valid=10s;` added inside the `server { listen 443 ssl; ... }` block —
  `127.0.0.11` is Docker's embedded DNS, reachable because this nginx itself runs as a
  container on the same Docker network as `ledgerguard-api`.
- `proxy_pass` now targets a variable (`set $lg_api ledgerguard-api; proxy_pass
  http://$lg_api:8080$request_uri;`), which is what forces nginx to re-resolve per request
  (bounded by `valid=10s`) instead of caching the first lookup forever. A variable target
  with no `resolver` in scope degrades silently back to the old behavior, which is why the
  guard below checks both together.
- **The URI trap:** a bare, no-URI `proxy_pass` passes the client's original request URI
  through automatically; nginx cannot do that same rewrite once the target is a variable
  (the URI isn't resolvable at config-parse time), so the fix appends `$request_uri`
  explicitly to reproduce the literal form's behavior — raw, un-normalized,
  un-percent-decoded, query string included. `$uri` was rejected as an alternative: it is
  the normalized, percent-decoded path with no query string, which would silently drop
  every `?...` and risk altering an encoded path segment — a real regression for routes like
  `/api/v1/sync/enqueue/{appID}` (UUID path segment) and
  `/api/v1/apps/{appID}/metrics/trend?...` (query string). All other `proxy_pass`/
  `proxy_set_header`/`proxy_read_timeout`/`gzip` directives are unchanged.

**The guard:** `backend/internal/infrastructure/config/deploy_guard_test.go` adds
`TestNginxConfHasResolverForDynamicProxyPass`. It discovers every `proxy_pass` directive in
`deploy/cohost/nginx-ledgerguard.conf` via regex (after stripping `#`-comment lines, since
this file's own commentary quotes the bare-literal example text verbatim and would
otherwise self-match), `t.Fatalf`s if none are found (no vacuous pass), asserts a `resolver`
directive exists, and flags by name any `proxy_pass` target containing no `$` variable.
Mutations run and reverted (`git status --porcelain` clean before committing):
(a) `proxy_pass` reverted to the bare literal → failed, naming
`"http://ledgerguard-api:8080"` as the bare target; (b) the `resolver` line deleted →
failed, naming the missing `resolver` directive. See `task-12-report.md` for verbatim
output.

**Step 4 limitation** (filed to `future.md`): open-source nginx has no `health_check`
directive (NGINX Plus only), so DNS round-robin alone cannot remove an up-but-broken
replica from rotation.

**Full suite.** `go build ./... && go vet ./... && go test ./... -count=1` green. 1695
passing subtests (BASE `396cc98`: 1694; +1 new top-level test, no new `t.Run` subtests).

Full report:
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-12-report.md`.

## 2026-12-26 — Task 12 (fix1): tightened `$request_uri` guard, documented the un-checkable collision check and the new request-time failure mode

Three review findings on task 12 (`d06666a`):

**Finding 1 (guard gap).** `TestNginxConfHasResolverForDynamicProxyPass` checked only that a
`proxy_pass` target contained a `$`; `proxy_pass http://$lg_api:8080;` (variable kept,
`$request_uri` dropped — one `sed` away from the fixed config, and the exact defect the
conf's own comments warn about) passed. The guard now additionally requires, for every
target containing `$`, that it also contain the exact substring `$request_uri` — the only
construct documented to reproduce the bare-literal form's automatic URI passthrough
byte-for-byte. Four mutations run with `-count=1` (this test reads an external file at
runtime, which Go's test cache does not treat as an input — a cached run gave a false PASS
on the first attempt at the dropped-`$request_uri` mutation until `-count=1` was added):
variable-without-`$request_uri` → now fails (previously the false pass); bare literal →
still fails (no regression); `resolver` deleted → still fails; correct form → passes. All
reverted; `git status --porcelain` clean before committing.

**Finding 2 (un-checkable collision check).** The brief asked for a diff against
checkoutmate's config for a duplicate `resolver`, a `$lg_api` name clash, and a
`server_name api.ledgerspear.com` conflict. That file
(`/opt/checkoutmate/deploy/nginx.conf`) is not in this repo — only on the shared VPS — so
the check was never possible locally, and the original report said nothing about it, which
read as the analysis having been done. Now stated explicitly in
`deploy/cohost/nginx-ledgerguard.conf`'s header comment and turned into an operator
pre-check in `deploy/cohost/README.md` §4d: three `grep`s against the real file on the box
(for an existing `resolver`, for `$lg_api`, for the conflicting `server_name`), each with
what a hit means and what to do about it, to run before appending or re-appending the
block.

**Finding 3 (undocumented failure-mode trade).** A bare-literal `proxy_pass` failing to
resolve is a config-load failure (nginx won't start, loudly); the variable form moves that
to a request-time 502 — no `proxy_next_upstream`, single upstream, nothing to fail over to
— for up to roughly `valid=10s` after a replica is torn down during a rolling replace.
Documented next to `resolver 127.0.0.11 valid=10s;` in the conf and as a new `future.md`
entry, both framed as a net improvement over the old form's silent-forever stale-IP
behavior, not a cost of the fix in isolation.

**Full suite.** `go build ./... && go vet ./... && go test ./... -count=1` green. 1695
passing subtests (unchanged from BASE `d06666a` — no new top-level test or `t.Run`
subtests added, only the existing guard's assertions tightened).

Full report: `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-12-fix1-report.md`.

## Task 13: Scale, and read the numbers — documentation only (multi-instance phase 2/3, final task of phase 3, 2026-12-26)

Steps 1-3 of the brief (raise `worker` to 2 replicas and watch one night, raise `api` to 2
and confirm nginx distributes) require a running fleet on the operator's shared Hetzner VPS
and were explicitly out of scope for this session — no SSH, no `docker compose`, no
`docker exec`. This task's deliverable is (A) step 4's documentation and (B) a written
runbook so the measurement in steps 1-3 has a procedure and a place for its numbers instead
of being improvised later.

**New derivation: `docs/derivations/rate-limit-budget.md`.** Explains why the Shopify
Partner API rate limiter moved from a bucket per process to one bucket per partner org
shared over Redis (ADR-079), and why that move forced `childWaitTimeout` to be re-derived
(ADR-080) rather than left alone. Eight steps, citing
`internal/infrastructure/external/partner_rate_limiter.go`,
`internal/infrastructure/external/shopify_partner_client.go`,
`internal/infrastructure/queue/processors/status_processor.go`, and
`internal/infrastructure/queue/processors/full_sync_processor.go`. The `CONSUMER:` line
names `childWaitTimeout` per the brief's own requirement. Centrepiece section states
plainly that `singleAppWaveDurationAtN1` (40 minutes) has never been measured and everything
in the chain's arithmetic multiplies that unverified number — the same correction already
made in the code comment and ADR-080, carried into this document rather than silently
repeated as fact. `scripts/verify-citations.sh` run against it: all file:line citations
resolve; three are marked SUSPECT (land on comment text rather than a bare statement) and
were spot-checked by eye against the source — each is a deliberate citation of the decision
comment it claims to document, not a miscite. Added to `docs/derivations/README.md`'s
index table.

**`docs/C4_current.puml` updated, container count unchanged.** The fleet-wide Redis rate
limiter does not add a box — Redis was already a `ContainerDb_Ext` in this diagram — it
changes what the existing `role_api`/`role_worker` → `redis_ext` relationships and the
`partner_client` component's own (previously absent) relationship to Redis mean. Updated:
`redis_ext`'s own label (now names the rate-limit budget alongside the job queue/locks it
already held), `role_api`/`role_worker` → `redis_ext` relationship text (now names the
shared bucket each role's calls draw against), and a new `Rel(partner_client, redis_ext,
...)` line — the component that actually calls `Wait`/`Penalize` had no Redis relationship
drawn at all before this task. Checked with `plantuml -checkonly docs/C4_current.puml` —
parses cleanly, no errors.

**ADR check: no new ADR written.** `DECISIONS.md` ADR-079 ("The Shopify Partner API rate
limiter moves to Redis, fleet-wide per org") already records all eight of Task 10's
decisions in its own numbered table (Redis error handling, burst scope, initial fill, wait
strategy, 429 feedback, empty org id, rate source, cost accounting) — verified against the
brief's own eight-item framing before concluding this. ADR-080 (the `childWaitTimeout`
re-derivation, Task 11) is the current last entry in the file. Writing a ninth ADR here
would have duplicated ADR-079, which is exactly the mistake this programme's own history
(the ADR-061/079 renumbering collision) warns against repeating.

**Per-phase doc checklist:** `prompts.md`, `verification.md`, `TEST_PLAN.md` (this entry),
updated per CLAUDE.md's pre-commit checklist. `future.md` not touched — nothing new is being
deferred by this task; the out-of-scope items the brief names were already filed there by
earlier tasks.

**Runbook: `docs/runbooks/scale-worker-and-api.md`**, referenced from
`deploy/cohost/README.md`'s new "Scaling runbook" section rather than inlined into the
README directly — the README is a standing deployment guide (steps 1-5, redeploy,
rollback/teardown); this is a one-time measurement exercise with its own baseline table,
a prediction to confirm or contradict, and per-replica `/metrics` commands that would bloat
the README's existing structure if inlined. Covers: exact `docker compose --scale` commands
for `worker` and `ledgerguard-api` (and back down); that a pure scale needs no
`--build`/disk-hygiene step, versus a redeploy that does; `/metrics` reachability per
replica given neither service publishes a host port and neither has a pinned
`container_name` (uses the project's own documented compose-derived container-name
convention, `docker exec <container> wget --header="X-Internal-Key: ..." ...`); the two
series to read by exact Prometheus metric name
(`ledgerguard_partner_api_rate_limit_wait_seconds_total`,
`ledgerguard_full_sync_duration_seconds`); an empty baseline table with an explicit
instruction to read it BEFORE scaling; the step-2 prediction stated up front (shared budget
binding → wall-clock flat, wait time up) so a good-looking result cannot be quietly
reinterpreted as success without checking it against the prediction; that the current
`childWaitTimeout`'s 40-minute input has never been measured and this runbook's reading is
what would replace it; the §4d nginx pre-check restated as a must-run-every-time, not
once-at-install, step; and the open-source-nginx no-`health_check` limitation (an
up-but-broken replica keeps its traffic share).

**Verification.** `go build ./... && go vet ./... && go test ./... -count=1` green from
`backend/` — no Go code touched by this task. 1695 `=== RUN` invocations (test functions +
subtests), 0 failures, matching BASE `201b20f` exactly (counted via `go test ./... -count=1
-v | grep -c '^=== RUN'`, not `--- PASS` alone, since a `t.Run` subtest's own completion line
is what the prior tasks' reported figure counts).

Files: `docs/derivations/rate-limit-budget.md` (new), `docs/derivations/README.md`,
`docs/C4_current.puml`, `docs/runbooks/scale-worker-and-api.md` (new),
`deploy/cohost/README.md`, `prompts.md`, `verification.md`, `TEST_PLAN.md`,
`IMPLEMENTATION_LOG.md`.

Full report: `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-13-report.md`.

## Task 12 fix 2 (2026-12-26) — nginx re-append pre-check, `$request_uri` substring bug, stale-cache claim

Three review findings against Task 12's multi-instance nginx work, fixed without touching
any running infrastructure (no SSH, no `docker exec`/`compose`/`nginx -t|-s reload` against
anything real — `deploy/cohost/nginx-ledgerguard.conf`'s change stays deliberately
unapplied).

**Finding 1 — the §4d operator pre-check cries wolf from its second run.** After the first
append, checkoutmate's real nginx config permanently contains LedgerGuard's own
`resolver`, `$lg_api`, and `server_name api.ledgerspear.com` lines, so the three greps hit
on every later run whether or not a real checkoutmate collision exists — "any output means
stop" degenerates to always-true.

Fixed by bracketing the re-appendable block (the `listen 443 ssl` server — the only part
§4d ever re-applies) with `# BEGIN ledgerguard` / `# END ledgerguard` markers in
`nginx-ledgerguard.conf`, and splitting §4d in `deploy/cohost/README.md` into two explicit
procedures:
- **First install** — grep the real file directly; any hit is necessarily a genuine
  checkoutmate collision (nothing of LedgerGuard's exists yet to produce a false one).
- **Re-append / update** — strip the marked range into a *temporary* copy first
  (`sed '/^# BEGIN ledgerguard$/,/^# END ledgerguard$/d' ... > /tmp/...`), grep the
  stripped copy, and only then replace the real file's marked range and re-append —
  which also happens to be the correct way to re-apply an edited vhost in general
  (replace, don't duplicate alongside the stale copy).

Both procedures now say explicitly that a clean result rules out only those three named
collisions, not general safety. `docs/runbooks/scale-worker-and-api.md` (Task 13, which
reuses §4d) updated to point at the re-append procedure specifically, since by the time
scaling happens the block is always already appended.

`TestNginxConfHasPairedLedgerguardMarkers` (new, `deploy_guard_test.go`) guards that the
committed conf carries exactly one BEGIN and one END, BEGIN before END — an unpaired or
missing marker would make the strip step either a no-op (reproducing Finding 1) or delete
the wrong range.

**Finding 2 — `TestNginxConfHasResolverForDynamicProxyPass`'s `$request_uri` check was a
substring match.** `strings.Contains(target, "$request_uri")` accepted
`$lg_api:8080$request_uri/extra` — `$request_uri` present, re-resolve behavior intact, but
every request gets `/extra` appended to its path. Changed to `strings.HasSuffix`:
`$request_uri` must be the target's trailing element, nothing after it. Bare-literal
rejection and the discovery properties (proxy_pass scan, comment-stripping, `t.Fatalf` on
zero matches) are unchanged. Added a doc comment stating explicitly that the test's
rejection of `$uri$is_args$args` is scoped to this file's two routes (percent-decoding +
dropped query string would break `/api/v1/sync/enqueue/{appID}` and
`/api/v1/apps/{appID}/metrics/trend?...` specifically) and is not a general nginx-lint rule
— `$uri$is_args$args` is legitimate nginx elsewhere.

**Finding 3 — the stale-cache claim (Go's test cache serving a stale PASS for
`loadNginxConf`/`loadComposeFiles`'s `os.ReadFile` reads unless `-count=1` is passed) was
verified, not just documented.** Edited the nginx conf to break
`TestNginxConfHasResolverForDynamicProxyPass`, ran `go test ./internal/infrastructure/config/...`
with no flags: printed `ok ... (cached)` / PASS despite the conf now being broken.
`-count=1` on the same broken conf correctly failed. The claim holds. Fixed at the
invocation level — `Makefile`'s `test` target, `.github/workflows/ci.yml`, and
`.github/workflows/deploy.yml` now all pass `-count=1` for the backend `go test`
invocation, each with a comment explaining why, and a matching doc comment was added at
the top of `deploy_guard_test.go` for anyone running the package by hand. No in-test
checksum scheme added (would itself be cached).

**Verification.** `go build ./... && go vet ./... && go test ./... -count=1` green from
`backend/`. 1696 `--- PASS`/`=== RUN` lines (1695 at BASE `114a269` + 1 new test,
`TestNginxConfHasPairedLedgerguardMarkers`), 0 failures.

Files: `deploy/cohost/nginx-ledgerguard.conf`, `deploy/cohost/README.md`,
`backend/internal/infrastructure/config/deploy_guard_test.go`,
`docs/runbooks/scale-worker-and-api.md`, `Makefile`, `.github/workflows/ci.yml`,
`.github/workflows/deploy.yml`, `prompts.md`, `verification.md`, `IMPLEMENTATION_LOG.md`.

Full report:
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-12-fix2-report.md`.

## Task 12 fix 3 (2026-12-26) — unguarded live-file strip (Critical) + operator-memory branch selection (Important)

**Critical.** `TestNginxConfHasPairedLedgerguardMarkers` only guards THIS repo's template
(`nginx-ledgerguard.conf`), not the live file the re-append `sed` actually strips
(`/opt/checkoutmate/deploy/nginx.conf`, not in this repo, unreachable from here). On BSD
sed, an unbalanced live file (`BEGIN`, a real checkoutmate line, `BEGIN`, `END` —  the
realistic "previous botched append" shape) makes `sed '/^# BEGIN ledgerguard$/,/^# END
ledgerguard$/d'` delete from the first `BEGIN` through the only `END`, silently
swallowing the real checkoutmate line in between. No error, no non-zero exit, nothing in
the grep output; the stripped copy the collision greps run against never saw the lost
line, and the subsequent `cp` commits the loss to checkoutmate's production config.
Reproduced locally in fixtures (see task-12-fix3-report.md) — the real line vanishes with
a clean exit code.

**Important.** Which §4d branch to run (first-install vs. re-append) was operator memory,
not a check — running first-install after the block was already appended restores the
cry-wolf behaviour Task 12 fix 2 fixed; running re-append before first install is a
harmless no-op but still relied on the operator remembering which case they were in.

**Fix — one preflight, both findings.** Added a pasteable shell snippet to
`deploy/cohost/README.md` §4d that counts `# BEGIN ledgerguard` / `# END ledgerguard` in
the live file and prints one of three verdicts:
- `0`/`0` → FIRST INSTALL (run the plain greps).
- exactly one `BEGIN` strictly before exactly one `END` → RE-APPEND (the strip is safe).
- anything else (including equal-but-wrong counts like 2/2, or an `END` before a `BEGIN`)
  → STOP: do not strip, do not append; says what to inspect and that the live file needs
  manual repair first, and warns explicitly that stripping in this state can delete
  unrelated lines between the markers.

Also added, both gated behind this preflight:
- **Backup before any mutation**: `cp nginx.conf nginx.conf.bak-$(date +%s)` before 4a's
  append and before the re-append `cp`, with the restore command spelled out. There was
  previously no way to undo the `cp` that overwrites the live file.
- **Post-strip sanity check**: compares `wc -l` of the live file before/after the strip
  against the expected block size (computed from `nginx-ledgerguard.conf`'s own
  `BEGIN`/`END` range via the same `sed` range, `| wc -l`); a mismatch stops before the
  `cp` that would overwrite the real file. This is the check that would have caught the
  Critical even if the preflight gate above were ever skipped or wrong — defense in depth,
  not a replacement for the gate.

`docs/runbooks/scale-worker-and-api.md`'s Step 3 (which reuses §4d) updated to say "run
the preflight first" instead of asserting the branch outright, and to mention the backup
and post-strip check before its `cp`.

**What's guarded in code vs. not.** The live file is unreachable from this repo, so no
test can cover it — `TestNginxConfHasPairedLedgerguardMarkers` already asserts exactly
one BEGIN, exactly one END, BEGIN before END in the committed template, which is the only
thing in scope here; no duplicate test added. No test pretends to check the live file.

**Verification (local fixtures, not the repo, deleted after use).** Five throwaway nginx
fixtures run through the preflight script exactly as committed in the README: (a) no
markers → FIRST INSTALL; (b) one clean pair → RE-APPEND; (c) `BEGIN`, real line, `BEGIN`,
`END` → STOP; (d) two complete pairs → STOP; (e) `END` before `BEGIN` → STOP. For (c), the
OLD unguarded sed was also run directly and shown to silently delete the real checkoutmate
line (`server_name checkoutmate-real-vhost.example.com;`) with exit code 0 and no grep
output — the concrete evidence the fix targets. The post-strip sanity check was also
exercised by forcing the old sed on case (c) despite the STOP verdict: removed=8 lines vs.
expected=86 (the real block size), correctly flagged as a mismatch. Full transcript in
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-12-fix3-report.md`.

**Verification (Go).** `go build ./... && go vet ./... && go test ./... -count=1` green
from `backend/`. 1696 `=== RUN` invocations (unchanged from BASE `268739b` — no Go code
touched by this task), 0 failures.

Files: `deploy/cohost/README.md`, `docs/runbooks/scale-worker-and-api.md`,
`prompts.md`, `verification.md`, `IMPLEMENTATION_LOG.md`.

Full report: `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-12-fix3-report.md`.

## Final fix wave for the multi-instance phase 2 whole-branch review (C1, I2, I3, I4) — 2026-12-26

Four independent findings from a whole-branch review of `feat/multi-instance-phase2`
against BASE `c15c86a`. See `ADR-081` (and the amended `ADR-079` consequences paragraph)
in `DECISIONS.md` for the full decision record; this entry is the build summary.

**C1 (Critical, docs only).** The service-key rename (`postgres`/`redis`/`api` →
`ledgerguard-db`/`ledgerguard-redis`/`ledgerguard-api`) makes a plain `up -d` on a box
still running the pre-rename stack fail on container-name conflict, mid-deploy, with no
written procedure. Added a "Cutover from the pre-rename stack (ONE-TIME — NOT YET
PERFORMED)" section to `deploy/cohost/README.md`, placed before the normal deploy steps:
correct sequence (`down --remove-orphans`, explicitly without `-v`, then `up -d --build`),
the conflict error text to recognise, before/after `docker volume ls`/`docker ps` checks,
a data-survives-the-rename paragraph backed by three facts verified against the compose
file itself (unchanged volume keys, directory-derived project name with no
`-p`/`COMPOSE_PROJECT_NAME` in any documented command, no top-level `name:` key), the
`COMPOSE_PROJECT_NAME`-unset caveat, and a note that the section is one-time.

**I2 (Important, docs + code).** Corrected the false "migrations run exactly once per
deploy instead of N instances each racing migrator.Up() at boot" claim in
`docker-compose.cohost.yml` and `README.md` §3 — every role still calls `migrator.Up()` on
every normal boot; `depends_on: condition: service_completed_successfully` only serialises
the deploy case. Moved the "waiting for migration lock (pg_advisory_lock held by
golang-migrate)" log line (previously only under `--migrate-only`, in
`cmd/server/migrate_only.go`) into the normal boot path (`cmd/server/main.go`, inside
`run()`, immediately before `migrator.Up()`). New AST guard
`TestNormalBootLogsBeforeMigratorUp` (`cmd/server/migration_log_guard_test.go`) pins that
the log call's position in `run()` precedes `Up()`'s. Added a matching caveat to
`docs/runbooks/scale-worker-and-api.md` Step 1 (the `worker=2` scale-up).

**I3 (Important, docs only).** No behaviour change — ADR-079 decision 1 (fail closed on
Redis errors) is correct as chosen. Documented that the blast radius widened from syncing
to `AppHandler`'s interactive flows (connect Shopify, list apps), because the limiter
implementation is selected once at boot and a post-boot Redis blip does not fall back to
the in-process bucket. Amended in `DECISIONS.md` (ADR-079's own consequences) and noted in
`future.md` with what an operator would observe.

**I4 (Important, code).** Extended `requireSchedulerOwnsSync` (`cmd/server/roles.go`) with
a second case: `ROLE=api` without `QUEUE_OWNS_SYNC=true` now refuses to boot, naming
`QUEUE_OWNS_SYNC`, the same way the existing `ROLE=scheduler` case does — closing a
crash-loop with no diagnostic (falls through to the legacy `SyncScheduler`, whose
`Start()` unconditionally errors per ADR-073). Both cases are keyed on the literal role
value, never a predicate like `ServesHTTP()`/`RunsSchedulers()` that `RoleAll` also
`RoleAll` also satisfies. **Corrected 2026-12-26:** the reason first given here — that `RoleAll` with the queue off is "today's production config and must keep booting" — was wrong twice over. The live deploy sets `QUEUE_ENABLED`, default `true` (`docker-compose.cohost.yml`, `deploy/.env.example`), and that sets both `OwnsSync` and `RunsWorkers`, so production runs `RoleAll` with `OwnsSync` **true**; and a `RoleAll` process with the queue genuinely off does not boot either, because `SyncScheduler.Start` unconditionally errors (`sync_scheduler.go:57-59`, ADR-073). `RoleAll` is excluded because its misconfiguration already fails loudly there, naming `QUEUE_ENABLED` — the variable a single-server operator actually sets — and refusing it again here under `QUEUE_OWNS_SYNC` would send them after the wrong setting. **Sharpened 2026-12-26:** "production" here means the **currently running** stack — `main`'s compose, which sets no `ROLE` (so `RoleAll`) and `QUEUE_ENABLED` defaulting to true (so `OwnsSync` true). After the cutover this stops concerning `RoleAll` at all: HEAD's compose sets `ROLE` explicitly on all three services, so no co-host process parses to `RoleAll`. A reviewer read the word the second way and reported the correction as wrong; both readings are true of different moments, and the unqualified word was the defect.
`scheduler_sync_guard_test.go`'s table extended to cover `RoleAPI`, plus
`TestRoleAllWithQueueOffIsNotRefused`, which pins the guard's SCOPE, not a bootable
configuration.

**M6 (not actioned, filed to `future.md`).** `verifyVersion` (`schema_version.go:41`)
returns `nil` on a dirty schema — safe only because `migrate` exits non-zero and every
role gates its boot on a successful migration path today; no live defect reaches it.

**Mutations run and reverted** (verbatim in
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/final-fix-report.md`): removing the
I4 `RoleAPI` case, re-keying the I4 guard onto `ServesHTTP()` (which also catches
`RoleAll` — the regression case), and removing the I2 pre-`Up()` log line. Each failed its
corresponding test with the error/failure message recorded in the report; all three
reverted, `git status --porcelain` confirmed clean before committing.

**Verification (Go).** `go build ./... && go vet ./... && go test ./... -count=1` green
from `backend/`. 1698 `--- PASS` lines (1696 at BASE + 2 new top-level tests:
`TestNormalBootLogsBeforeMigratorUp`,
`TestRoleAllWithQueueOffIsNotRefused`, renamed from ...ProductionConfigRegression when
the production-config claim turned out to be false), 0 failures.

Files: `backend/cmd/server/roles.go`, `backend/cmd/server/main.go`,
`backend/cmd/server/scheduler_sync_guard_test.go`,
`backend/cmd/server/migration_log_guard_test.go` (new), `deploy/cohost/README.md`,
`deploy/cohost/docker-compose.cohost.yml`, `docs/runbooks/scale-worker-and-api.md`,
`DECISIONS.md`, `future.md`, `verification.md`, `prompts.md`, `IMPLEMENTATION_LOG.md`.

Full report: `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/final-fix-report.md`.

---

**2026-12-27 — last three findings from the same whole-branch review.**

**I-worker (Important, code).** `requireSchedulerOwnsSync` refused `ROLE=scheduler` and
`ROLE=api` without `QUEUE_OWNS_SYNC=true` but had no equivalent for `ROLE=worker`. Unlike
the other two, a worker's failure condition is NOT "`OwnsSync` false" — `main.go`'s queue
construction gate is `OwnsSync || RunsWorkers`, and a worker legitimately runs with
`OwnsSync=false, RunsWorkers=true`. What makes a worker useless is **both** false at once:
the gate is skipped entirely, no worker pools or recovery service are built, and the
process serves `/health` forever while draining nothing. Added a third case to the guard,
keyed on the literal `role == RoleWorker && !ownsSync && !runsWorkers` (never
`role.RunsWorkers()`, which `RoleAll` also satisfies). **Renamed the function**
`requireSchedulerOwnsSync` → `requireBootableRoleConfig` across `roles.go`, `main.go`,
`scheduler_sync_guard_test.go`, and the one comment naming it in
`internal/infrastructure/config/deploy_guard_test.go` — it now covers three roles and two
flags, not one scheduler-specific flag. (Earlier entries in this log above keep the old
name; they are dated records of what the function was called at the time.)

**M-log-dup (Minor, code).** `main.go:172` and `migrate_only.go:42` held the same
"waiting for migration lock..." string as two independent literals, and the I2 AST guard
(`TestNormalBootLogsBeforeMigratorUp`) checked only `main.go`'s copy. Hoisted to
`migrationLockWaitLogMsg` in a new `cmd/server/log_messages.go`, used by both. This broke
the guard's own string-literal matching (it now sees a bare identifier) — confirmed by
running it unmodified post-hoist: it reported the log line MISSING, not just unchecked.
Fixed the guard to parse the whole package, resolve package-level string constants, and
follow an `Ident` argument back to its value. Re-ran the guard's removal mutation
afterward; it still fails the same way.

**M-cutover-prune (Minor, docs).** `deploy/cohost/README.md`'s one-time cutover section
ended at `up -d --build` with no prune step, unlike the later "Redeploy" section. Added
`docker builder prune -f && docker image prune -f` right after the cutover's `up -d
--build`, plus the `docker system prune -af` prohibition inline (it would delete the
co-hosted checkoutmate service's images) rather than relying on the reader having also
read the Redeploy section.

**Mutations run and reverted** (verbatim in
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/last-findings-report.md`): removing
the new `RoleWorker` case, re-keying it onto `role.RunsWorkers()`, and removing the
post-hoist `zap.L().Info(migrationLockWaitLogMsg)` call. Each failed its corresponding
test; all three reverted, `git status --porcelain` confirmed clean before committing.

**Verification (Go).** `go build ./... && go vet ./... && go test ./... -count=1` green
from `backend/`. 1706 `--- PASS` lines (including subtests), 0 failures.

Files: `backend/cmd/server/roles.go`, `backend/cmd/server/main.go`,
`backend/cmd/server/migrate_only.go`, `backend/cmd/server/log_messages.go` (new),
`backend/cmd/server/scheduler_sync_guard_test.go`,
`backend/cmd/server/migration_log_guard_test.go`,
`backend/internal/infrastructure/config/deploy_guard_test.go` (comment only),
`deploy/cohost/README.md`, `DECISIONS.md`, `verification.md`, `prompts.md`,
`IMPLEMENTATION_LOG.md`.

Full report: `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/last-findings-report.md`.

---

## [2026-12-28] Docs: Hetzner host-setup runbook (co-host rebuild + Path B gap list)

**Summary:**
Added `docs/runbooks/hetzner-host-setup.md` for rebuilding the Hetzner host from scratch
(no running stack), written against `main` immediately after PR #185 merged phases 2/3 of
the multi-instance programme. Covers both paths explicitly: Path A (co-hosted, CHOSEN for
budget — ADR-082) walks `deploy/cohost/README.md` by reference rather than duplicating it,
calling out the two things a fresh box changes (the "Cutover from the pre-rename stack"
section does not apply; the nginx preflight takes the FIRST INSTALL branch), plus
post-install verification that proves each of `api`/`worker`/`scheduler` is actually doing
its job (triggering a real sync / admin trigger and reading `/metrics`, not just `/health`).
Path B (dedicated box, `docker-compose.prod.yml`) is documented as **not ready** — read the
file and listed, concretely, what it is missing: no `worker`/`scheduler` services, no
`migrate` job, no `ROLE` variable, no connection-budget variables, `container_name` still
pinned on `api` (blocks `--scale`), and its own nginx/certbot with no resolver/variable
`proxy_pass` equivalent to `deploy/cohost/nginx-ledgerguard.conf`'s. Written as a punch
list for whoever picks up that work, not as steps to follow.

Also added a **Data** section distinguishing what a re-sync rebuilds automatically
(transactions/ledger/subscriptions/earnings, `daily_metrics_snapshot` history) from what is
NOT re-derivable and needs a backup or manual re-creation (Partner API tokens, org/user
structure, `api_keys` values, `audit_log`/`org_audit_log`/`api_audit_log`,
`subscription_events`, `daily_insight`, `sync_jobs`, `org_invitations`) — sourced from
`docs/DISASTER_RECOVERY.md` §0's table, which remains authoritative. Confirmed
`scripts/backup/pg-backup.sh`/`restore-check.sh`'s `BACKUP_DB_CONTAINER` default
(`ledgerguard-db`) matches the pinned `container_name` in
`deploy/cohost/docker-compose.cohost.yml`, so the backup scripts work against the current
cohost compose unmodified.

Added pointers from `deploy/cohost/README.md` (top, before "Prerequisites") and
`CLAUDE.md`'s "Backend moved off GCP → Hetzner" note (QUICK REFERENCE → Environment URLs)
to the new runbook, matching each file's existing style without restructuring either.
Recorded the co-host-vs-dedicated choice as ADR-082 in `DECISIONS.md` (budget, accepted
costs: shared failure domain, checkoutmate's nginx in the request path, no independent host
scaling; revisit triggers listed).

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green, no code touched by this change. Documentation only.

Files: `docs/runbooks/hetzner-host-setup.md` (new), `deploy/cohost/README.md` (pointer),
`CLAUDE.md` (pointer), `DECISIONS.md` (ADR-082), `IMPLEMENTATION_LOG.md` (this entry),
`verification.md`, `prompts.md`.

## [2026-12-28] Fix: doc-comment route conformance in the HTTP handler packages (API error contract Task 1)

**Summary:**
Task 1 of `docs/superpowers/plans/2026-12-28-api-error-contract.md`. Added
`backend/internal/interfaces/http/router/doc_comment_routes_test.go`
(`TestHandlerDocCommentRoutesMatchRouter`), an AST-based guard: it parses
`router.go`'s `New()` to discover every route it actually registers (walking
`r.Route`/`r.Group` nesting to resolve full paths, resolving the one
package-qualified path-literal concatenation — `lgmw.WebhookTokenURLParam` — by
following the import rather than hardcoding its value), parses every `// <METHOD>
/path` doc comment in both handler trees
(`internal/interfaces/http/handler/`, `internal/revenue_api/interfaces/http/handler/`),
and fails naming any comment whose path the router does not actually serve.

**Key finding — the plan's "known starting point" does not survive verification.**
The plan cited `api_key_handler.go:45,104,157` (`/api/v1/api-keys`) as wrong because
`internal/revenue_api/interfaces/http/router/router.go:56` mounts that group under
`/v1`. That router.go is real, compiling code, but it has **zero callers anywhere in
the repo** — not `cmd/server/main.go` (the only binary; it imports and calls only
`internal/interfaces/http/router.New`), and not even a test. Grepping for
`revenue_api.*router` and `router.New(` confirms this. So it is not "the router that
actually serves" anything, and comparing a doc comment against it is comparing against
dead code rather than the live surface a real client hits. Checked against the live
router instead, all three `api_key_handler.go` comments were already correct — no
change made to that file.

**Actual mismatches found and fixed (9 comments, 4 files), all against the live router:**
- `internal/revenue_api/interfaces/http/handler/subscription_status_handler.go` (3):
  `GetByGID`, `GetByDomain`, `GetBatch` doc comments said `/v1/subscription(s)/...`
  variants (missing the `/api` prefix the live router actually mounts under, plus a
  singular/plural slip and an extra `/status` segment on two of them). Fixed to
  `/api/v1/subscriptions/{shopify_gid}`, `/api/v1/subscriptions/status?domain={domain}`,
  `/api/v1/subscriptions/batch`.
- `internal/revenue_api/interfaces/http/handler/usage_status_handler.go` (3): same
  shape — `GetByGID`, `GetBySubscription`, `GetBatch` fixed to
  `/api/v1/usages/{shopify_gid}`, `/api/v1/usages?subscription_id={id}`,
  `/api/v1/usages/batch`.
- `internal/interfaces/http/handler/webhook.go` (5): `HandleWebhook`,
  `HandleAppInstalled`, `HandleSubscriptionUpdate`, `HandleAppUninstalled`,
  `HandleBillingFailure` doc comments all omitted the `/webhooks/shopify/t/{token}`
  mount prefix (the per-app webhook token segment, F74) entirely. Fixed to include it,
  e.g. `POST /webhooks/shopify/t/{token}/installed`.

**Comments pointing at a route that genuinely does not exist (2) — left as doc-only
notes, not routed:** `SubscriptionHandler.GetDetail`
(`internal/interfaces/http/handler/subscription.go`) and `WebhookHandler.GetStats`
(`webhook.go`) are confirmed unwired anywhere (no caller besides their own
definitions). Per the plan — "fix the comments, not the routes" — these were not
wired up (that is a routing/feature decision, not a doc-conformance fix); their
`// GET ...` lines were replaced with a plain note ("Not currently mounted in
router.go — no live route reaches this handler") so the guard has nothing false to
check and a reader is not misled into calling a path that 404s.

**One false-positive the guard itself needed fixing for:** the `Config` struct field
`LedgerReconReportHandler` holds `*handler.LedgerReconciliationReportHandler` — field
name and type name diverge, the one place in the whole struct where they do. The first
version of the guard assumed field name == type name (true everywhere else) and
flagged this pairing as "no route calls LedgerReconciliationReportHandler.Get...".
Fixed by parsing the `Config` struct itself to resolve each field to its real type
rather than assuming the naming convention holds.

**Mutation:** reintroduced the wrong path in
`subscription_status_handler.go:23` (`// GET /v1/subscription/{shopify_gid}/status`)
— the guard failed, naming that exact file:line and printing both the wrong path and
what the router actually mounts (`/api/v1/subscriptions/{shopify_gid}`). Reverted;
`git status --porcelain` confirmed clean before committing.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green. 1352 `--- PASS` lines (including subtests), 0 failures.

Files: `backend/internal/interfaces/http/router/doc_comment_routes_test.go` (new),
`backend/internal/interfaces/http/handler/subscription.go`,
`backend/internal/interfaces/http/handler/webhook.go`,
`backend/internal/revenue_api/interfaces/http/handler/subscription_status_handler.go`,
`backend/internal/revenue_api/interfaces/http/handler/usage_status_handler.go`,
`TEST_PLAN.md`, `verification.md`, `prompts.md`, `IMPLEMENTATION_LOG.md` (this entry).

Full report:
`.superpowers/sdd/2026-12-28-api-error-contract/task-1-report.md`.

## Plan: API error-contract conformance — Task 1 fix-review (4 findings)

Fixed four review findings against the Task 1 guard
(`backend/internal/interfaces/http/router/doc_comment_routes_test.go`).

**Finding 1 (Important) — guard went silent on a reworded comment.**
`docCommentPattern` is anchored to the start of the comment text; a comment rewritten
to add a leading word (the reviewer's repro: `// GET /x` → `// Route: GET /x`) stops
being recognised as a route comment at all and simply vanishes from
`discoverDocRouteComments`'s output — `TestHandlerDocCommentRoutesMatchRouter` only
ever checks comments it found, so a dropped one is invisible to it and the suite
passes clean. Fixed by inverting the discovery direction instead of widening the
regex (a wider pattern has the same hole one rewording further out): added
`TestEveryRoutedHandlerHasDocComment`, which starts from the 135 distinct handler keys
`router.go`'s `New()` actually routes to and requires at least `minDocumentedRoutedHandlers`
(119, the number of those routes that resolve to a recognised comment today — the
other 16 are bare `http.HandlerFunc` Config fields or handler methods legitimately
never annotated) to still resolve to one. A reworded comment now drops the count below
119 and `t.Fatalf`s naming the shortfall and the full list of now-uncommented routed
handlers. The original comment→route check (`TestHandlerDocCommentRoutesMatchRouter`)
is kept — both directions matter; this new test only covers the direction it couldn't.

**Finding 2 (Important) — guard's own header misdescribed its implementation.** The
header claimed the handler key "lines up with the handler doc comment's key without
needing to read the Config struct at all." False: `discoverConfigFieldTypes` and
`resolveFieldType` always resolve through the parsed `Config` struct, precisely
because `LedgerReconReportHandler *handler.LedgerReconciliationReportHandler` breaks
the field-name/type-name convention — the false positive the guard had to fix in
itself during Task 1 (see the `LedgerReconReportHandler` note in the Task 1 log entry
above). Rewrote the header to say what the code does and why Config must be read,
naming that handler as the reason, with a dated correction line in the repo's usual
style.

**Finding 3 (Minor) — latent false positives from unhandled route shapes.** Today's
`router.go` has no `chi.Mount`, no route group built via a helper function, and no
path built from a non-literal other than the one resolved package constant
(`lgmw.WebhookTokenURLParam`), so the walk handles everything real — but it previously
handled an unsupported shape by silently doing nothing, which would make a real route
comment start failing as "no route calls X" the day one is added (a false positive,
the way guards get deleted). Added a header note naming exactly which shapes the walk
understands. Then went further than "note it" where cheap: `handleCall` now detects
`r.Mount(...)`, `r.Route(...)` whose body isn't an inline `func(r chi.Router){}`
literal (nor `nil`), and `r.Group(...)` likewise, and records each as unsupported;
`discoverRouterRoutes` `t.Fatalf`s naming the call site instead of returning a route
set that silently omits what that call would have added. Verified by temporarily
inserting `r.Mount("/zzz-test-mount", http.NotFoundHandler())` into `router.go` — both
router tests failed, naming `router.go:217: r.Mount(...)`; reverted.

**Finding 4 (Minor) — self-identified postponed items never logged.** Task 1's own
report called the dead `internal/revenue_api/interfaces/http/router/router.go` and the
two unwired handlers (`SubscriptionHandler.GetDetail`, `WebhookHandler.GetStats`)
"worth a future.md entry" and then no entry was written, violating CLAUDE.md Rule 1.
Added both to `future.md`: the dead router's path-prefix and param-name divergence
from the live router and the risk of someone wiring it in believing it's the public
API; the two handlers' complete lack of callers and the finish-or-delete decision they
need.

**Required mutations (each reverted, `git status --porcelain` clean before commit):**
1. Prefixed `subscription_status_handler.go:23`'s comment with `Route: ` (the
   reviewer's exact repro) → `TestEveryRoutedHandlerHasDocComment` FAILed: "only 118 of
   135 distinct routed handlers carry a recognised doc comment... below the floor of
   119", naming `SubscriptionStatusHandler.GetByGID` in the missing list — a missing
   comment for a routed handler, not a parse error.
   `TestHandlerDocCommentRoutesMatchRouter` stayed green on its own, confirming this
   was exactly the hole Finding 1 described.
2. Reverted `api_key_handler.go:45`'s comment to the old wrong path (`POST
   /v1/api-keys`) → `TestHandlerDocCommentRoutesMatchRouter` FAILed, naming
   `api_key_handler.go:45` and the correct path `/api/v1/api-keys`.
3. Changed `router.go`'s `r.Get("/", cfg.APIKeyHandler.List)` to `r.Get("/list", ...)`
   → `TestHandlerDocCommentRoutesMatchRouter` FAILed, naming
   `api_key_handler.go:104` and the now-wrong mounted path `/api/v1/api-keys/list`.
4. Negative control: unmodified tree — both tests pass. Separately confirmed the
   vacuous-pass guard still fires: replaced `docCommentPattern` with a pattern that
   matches nothing → both tests `t.Fatalf`ed with "discovered zero \"// METHOD /path\"
   doc comments in the handler packages — discovery has drifted and this guard would
   pass vacuously." Reverted.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green, 1708 `--- PASS` lines (verbose run, including subtests), 0
failures. stdlib assertions only.

Files: `backend/internal/interfaces/http/router/doc_comment_routes_test.go`,
`future.md`, `verification.md`, `prompts.md`, `IMPLEMENTATION_LOG.md` (this entry).

Full report:
`.superpowers/sdd/2026-12-28-api-error-contract/task-1-fix1-report.md`.

## 2026-12-28: Close unbounded AI-spend exposure on POST /api/v1/chat

**Problem:** `/api/v1/chat` was mounted behind `AuthMW` only, with no rate limiting (the
Redis `RateLimiter` is applied only to API-key routes, and keys on `APIKeyFromContext`
— a silent no-op for Firebase-authenticated chat callers) and no token/cost cap of any
kind in `internal/chat/*.go`. Any authenticated user could spend the operator's model
budget at the rate they could issue requests, each request running up to 5 paid model
calls (`maxToolIterations`).

**Fix — two independent bounds (see ADR-084 for full reasoning):**
1. `internal/interfaces/http/middleware/chat_rate_limiter.go` (`ChatRateLimiter`) — a
   per-authenticated-user, Redis-backed (fleet-wide) rate limit on `POST /api/v1/chat`
   only. Default 20 requests / 10 minutes (`config.ChatConfig`, env
   `CHAT_RATE_LIMIT_PER_USER` / `CHAT_RATE_LIMIT_WINDOW_SECONDS`). Fails CLOSED on a
   store error (the opposite of ADR-079's Partner API limiter, and documented why).
2. `ChatCompletionRequest.MaxTokens` (provider-agnostic field,
   `internal/chat/ai_client.go`) + `Handler.maxTokens`
   (`internal/chat/handler.go`, default 1024, `config.ChatConfig.MaxTokens` / env
   `CHAT_MAX_TOKENS`), applied on every tool-loop iteration. `OpenAIClient` maps it to
   `openai.ChatCompletionRequest.MaxTokens` via an extracted, network-free
   `buildCreateRequest`.

Router wiring: `router.Config.ChatRateLimiterMW`, mounted only on the POST route (not
`GET /chat/modules`) via a chi sub-group so the rate limiter runs after `AuthMW` and
before the handler. `main.go` wires the Redis store (shared with the Revenue API
limiter's store type, but reused via a locally-declared `ChatRateLimitStore` interface
to avoid an import cycle through `internal/infrastructure/persistence`).

**Explicitly not built (recorded in `future.md` instead, per task scope):** cost
accounting, per-tenant budgets, usage billing, and bounding the conversation-history
input-token growth across tool-loop iterations (the max-tokens cap bounds output size
only; the client-supplied message history still grows every call's input tokens
unbounded).

**Tests (all stdlib, no testify):**
- `internal/interfaces/http/router/chat_rate_limit_test.go` — drives real HTTP requests
  through `router.New(Config{...})` with a real `AuthMiddleware` (fake Firebase
  verifier + user repo) and a real `ChatRateLimiter` over `miniredis`: limit fires on
  the real route; per-user isolation (user A's exhaustion doesn't block user B); budget
  shared across two limiter "instances" sharing one `miniredis` (mirrors
  `partner_rate_limiter_test.go`); a permanent negative control pinning the pre-fix
  "no limiter → unbounded" baseline.
- `internal/chat/handler_test.go` — max-tokens default and override reach the mock
  `AIClient` on every tool-loop iteration.
- `internal/infrastructure/external/openai_client_test.go` — `buildCreateRequest` maps
  `MaxTokens` onto the OpenAI SDK request (and leaves it unset at 0, not literal 0)
  without a network call.

**Mutations run and reverted (verbatim in `verification.md`):**
1. Remove `ChatRateLimiterMW` from the chat route → route tests fail.
2. Mount the existing API-key `RateLimiter` instead → route test still fails (200 vs
   429 expected) — proves the test catches the silently-no-op swap, which is the
   defect class this task was explicitly warned about.
3. Drop `MaxTokens` from the handler's request → max-tokens test fails.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green. 1736 `=== RUN` lines (verbose run, including subtests; up from the
1728-count baseline, consistent with 8 new top-level tests added across 3 files), 0
failures. stdlib assertions only, no new external dependency.

Files: `backend/internal/interfaces/http/middleware/chat_rate_limiter.go`,
`backend/internal/interfaces/http/router/chat_rate_limit_test.go`,
`backend/internal/interfaces/http/router/router.go`,
`backend/internal/chat/ai_client.go`, `backend/internal/chat/handler.go`,
`backend/internal/chat/handler_test.go`,
`backend/internal/infrastructure/external/openai_client.go`,
`backend/internal/infrastructure/external/openai_client_test.go`,
`backend/internal/infrastructure/config/config.go`, `backend/cmd/server/main.go`,
`DECISIONS.md` (ADR-084), `future.md`, `verification.md`, `TEST_PLAN.md`.

Full report: `.superpowers/sdd/chat-spend-cap-report.md`.

## Local multi-instance compose rehearsal (2026-12-28)

Root `docker-compose.yml` rebuilt to mirror `deploy/cohost/docker-compose.cohost.yml`'s
role split, so the operator can rehearse the multi-instance architecture on their
laptop before rebuilding the Hetzner host. Previously it was the pre-split shape
(`postgres`, `redis`, one `backend` service, `container_name` on all three, no
`worker`/`scheduler`, no one-shot migration job, no `ROLE`) — running it exercised
none of the role gating, the scheduler lease, the one-shot migration, or a shared
rate-limit budget across two workers.

**New shape** (all under a `profiles: [full]` gate, so plain `docker compose up`
still only starts `postgres`/`redis` for the `go run ./cmd/server` workflow):
- `migrate` — one-shot `--migrate-only` job; `api`/`worker`/`scheduler` each
  `depends_on: migrate: condition: service_completed_successfully`.
- `api` (`ROLE=api`, `QUEUE_RUNS_WORKERS=false`), `worker` (`ROLE=worker`,
  `QUEUE_RUNS_WORKERS=true`), `scheduler` (`ROLE=scheduler`) — all three set
  `QUEUE_OWNS_SYNC=true` (hard boot requirement — `requireBootableRoleConfig`,
  `backend/cmd/server/roles.go`) and their own `DB_MAX_CONNS`/`DB_MIN_CONNS`.
- No `container_name` on any service, including `postgres`/`redis` (unlike cohost,
  which keeps it on its db/redis singletons for `scripts/backup/*.sh`'s literal-name
  dependency — that dependency does not exist locally, so there is no reason to pin
  anything here). This is what makes `docker compose --profile full up --scale
  worker=2` possible.
- Kept deliberately: published host ports (5432/6379/8080), `postgres`/`postgres`
  credentials, `AUDIT_RETENTION_DAYS` left at the code default (per
  `docs/SECURITY_CHECKLIST.md`'s existing call-out), no checkoutmate network/nginx.

**Connection budget** (own arithmetic, not copied from cohost's production numbers):
Postgres 16 default `max_connections`=100, minus 3 reserved = 97 for app use.
`DB_MAX_CONNS`: api=10, worker=5, scheduler=3. Worst case this file is sized for
(worker scaled to 4): 10 + 4×5 + 3 + 1 (migrate's transient connection) = 34; headroom
63. Full reasoning is in the compose file's own header comment.

**Guard coverage** (`backend/internal/infrastructure/config/deploy_guard_test.go`) —
extended to the local file: `TestAppServicesBuildingFromBackendDeclareAnImageTag`,
`TestEveryAppServiceWaitsForMigrate`, `TestNoComposeServiceDeclaresContainerName`
(scope widened to ALL services for the local file, not just discovered app services),
`TestEveryRoleServiceDeclaresRole`, `TestEveryRoleServiceSetsConnectionBudget`
(presence only, not specific values), `TestEveryRoleServiceOwnsSync`. Deliberately
NOT extended: `TestInfraSingletonsDeclareContainerName` (its property is a
production/Hetzner backup-script dependency that is never pointed at this file),
`TestRedisPersistsWithAOF` and the nginx guards (no AOF/nginx concern locally),
`TestEveryComposeServiceDeclaresAStopGracePeriod` (a production shutdown-grace
concern, out of scope for a laptop rehearsal). Reasoning for each is in the test
file's comments next to the extended/non-extended guard.

**Mutations run and reverted** (verbatim in `verification.md`): container_name on
local `worker`; removing `depends_on: migrate` from local `worker`; removing `ROLE`
from local `scheduler`. Each caught by name by the corresponding guard; cohost's own
guards stayed green throughout; the file re-parsed cleanly after every revert.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green. 1748 `=== RUN` lines (verbose, including subtests; up from the
1736 baseline, +12 for the new cohost/local subtests on the six extended guards), 0
failures. stdlib assertions only, no new dependency.

Docs updated: `CLAUDE.md` (Quick Reference — new "Local Multi-Instance Rehearsal"
section), `verification.md`, `TEST_PLAN.md`.

Files: `docker-compose.yml`,
`backend/internal/infrastructure/config/deploy_guard_test.go`, `CLAUDE.md`,
`verification.md`, `TEST_PLAN.md`.

Full report: `.superpowers/sdd/local-compose-role-split-report.md`.

## Logs-over-MCP: local store, shipper, retention, MCP access (2026-12-29)

Built the local (laptop) rehearsal of `docs/LOGS_MCP_SETUP.md` Phases 1, 2, 3 and 5
— previously planned only against the Hetzner box. Phases 0 and 4 (ECS JSON via
zap, ~376 `log.Printf` sites migrated) were already done.

**Store (`docker-compose.logs.yml`, repo root):** single-node Elasticsearch
`8.15.3` + Vector `0.41.1-debian`, a separate file from `docker-compose.yml` so a
plain `docker compose up` is unaffected; every service also `profiles: [logs]`
gated as a second opt-in guard. ES port bound `127.0.0.1:9200` only — never
`0.0.0.0`. No `container_name` on either service (same "nothing pinned" convention
`docker-compose.yml` established in `8f60fc6`).

**Heap: 1g/2g (not the Hetzner doc's 512m)** — the Hetzner box is shared with
checkoutmate production and already tight (ADR-049); this laptop isn't shared with
another tenant, but does run the full `--profile full` app stack (4 Go processes +
Postgres + Redis) plus an IDE/browser at the same time. 1g JVM heap / 2g container
cap is ES's documented floor for real (non-toy) single-node use and still small
next to a modern dev laptop's RAM.

**Retention: 7 days** (shorter than Hetzner's 15d) — chosen for data relevance
(local log data goes stale as fast as the code under active development), not for
disk pressure, which is a much smaller concern on an unshared laptop disk than on
the shared Hetzner box. Applied via `scripts/logs-setup-local.sh` (ILM policy +
index template), which must run before Vector's first write.

**Shipper (`deploy/logging/vector.toml`) — the landmine fix.** The existing doc's
Phase 3 draft used `include_containers = ["ledgerguard-api"]`, flagged
"UNVERIFIED... likely matches nothing." Verified directly against vector.dev's
`docker_logs` reference page (fetched, not assumed): `include_containers` IS a
**prefix** match. On the local compose project this is worse than the Hetzner
case — every container here shares the SAME prefix
(`ledgerguard-<service>-<n>`, project name = repo directory), so no name-prefix
fix can separate api/worker/scheduler/migrate from postgres/redis/elasticsearch/
vector. Fixed by selecting on the **Docker label** `com.docker.compose.service`
(set automatically by Compose, survives renames/scaling/project-name changes) via
Vector's `include_labels`, with four entries (api/worker/scheduler/migrate) —
confirmed to combine with OR by reading `vectordotdev/vector`'s source
(`src/sources/docker_logs/mod.rs`; vector.dev's prose doesn't state the multi-entry
boolean explicitly). The shipper parses the app's ECS JSON stdout into typed
fields (`request_id`, `service.name`, etc.) rather than shipping a `message` blob,
with a message-only fallback for lines that don't parse (startup banners,
pre-`Init` output).

**MCP access (`scripts/logs-mcp-local`):** same invariants as the Hetzner plan —
read-only API key scoped to `logs-ledgerguard-*`, separate write-only user for
Vector, key read from a `chmod 600` file outside the repo, never in Claude config
— minus the SSH tunnel, which a same-machine loopback bind doesn't need. MCP
server pinned `@elastic/mcp-server-elasticsearch@0.1.1` (unchanged: still ES
8.x, so 0.2.0+'s ES v9 client requirement still doesn't apply).

**Guard added** (`backend/internal/infrastructure/config/logs_compose_guard_test.go`):
`TestLogsComposePublishedPortsBindLoopbackOnly` (discovers every `ports:` entry in
the logs compose file, fails if any host_ip isn't `127.0.0.1`; confirmed to catch a
real mutation — temporarily rebinding to `0.0.0.0` — before being reverted) and
`TestLogsComposeServicesAreProfileGated` (every service must declare a non-empty
`profiles:` list). No Go test attempts to validate the Vector config or ES mapping
semantics — those need a running Vector/ES, which this task does not start.

**Not started, not run (scope boundary):** no container was started (`up`,
`build`, `pull`, `exec`, `run` were never called — only `docker compose ... config`
to validate parsing). No secret was created — the API-key and bootstrap-password
commands are documented for the operator to run themselves. No MCP registration
was run; the exact `claude mcp add` command is in `docs/LOGS_MCP_SETUP.md`'s Local
rehearsal section for the operator. `deploy/logging/vector.toml` was checked for valid
TOML syntax only (Python `tomllib`) — no `vector` binary exists on this machine to
validate the schema itself; this is called out as UNVERIFIED in the doc.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green. 1750 `=== RUN` lines (verbose, up from the 1748 baseline, +2 for
the two new guard tests), 0 failures. stdlib assertions only, no new dependency.

Docs updated: `docs/LOGS_MCP_SETUP.md` (new "Local rehearsal" section, Phase 3's
landmine comment marked RESOLVED for local with the verified source, invariants
checklist extended), `verification.md`, `CLAUDE.md` (Quick Reference).

Files: `docker-compose.logs.yml`, `deploy/logging/vector.toml`,
`scripts/logs-setup-local.sh`, `scripts/logs-mcp-local`,
`backend/internal/infrastructure/config/logs_compose_guard_test.go`,
`docs/LOGS_MCP_SETUP.md`, `verification.md`, `CLAUDE.md`.

Full report: `.superpowers/sdd/local-log-search-report.md`.

---

## 2026-12-30 — Open-work inventory + findings tracker consistency pass

**What:** `docs/DERIVATION_FINDINGS.md` had 146 findings in several tables; 82 carried
a clear resolution marker (✅ FIXED / 🟡 MITIGATED / etc.), 64 did not — just "Verified",
"Reviewed", "Drafted" or bare prose, which made "are all open defects covered?"
unanswerable. A prior audit (`.superpowers/sdd/findings-audit-batch{1,2,3}.md`)
re-verified all 64 against the current code: **35 OPEN, 12 PARTIAL, 14 FIXED but
recorded only outside the tracker, 3 OBSOLETE.**

**Tracker fix:** every one of the 64 rows now carries a consistent 🔴/🟡/✅/⚪ tag with
a 2026-12-30 evidence citation, in the same Status-cell position the other 82 already
used. A "Status convention" section was added near the top of the file explaining the
four tags and recording that OPEN findings now carry an explicit tag for the first
time (their previous absence of a tag looked identical to "nobody checked"). The F74
row's stale "install/uninstall stay inert" clause (contradicted by F80's fix —
`appsForVerifiedEvent`/`VerifiedAppID`, ADR-063) was corrected in place.

**New standing inventory:** `docs/OPEN_WORK.md` — the one place to check "what's
unfinished and what do I do next." Covers three sources: (1) the 47 OPEN/PARTIAL
findings above, grouped by user-visible impact (24), operator impact (16), and
internal/dead-code (7); (2) seven built-but-not-wired-or-blocked items verified
against the code, not transcribed from memory — including two newly-found ones
(`OnboardingHandler` has no routes, matching `ExportHandler`; the `deploy-staging` CI
job still targets the decommissioned GCP project); (3) six parked-with-a-trigger
decisions from `future.md`, with a note that two of them (fencing, the steal-path
grain mismatch) turned out to have no stated trigger in `future.md` — they're really
just open, grouped here only to match the requested shape. Linked from `CLAUDE.md`'s
Documentation First table.

**Two stale claims corrected:**
- `future.md:129`'s "Config validation — Completed" entry: `Config.Validate()`/
  `HasCriticalWarnings()` still have zero non-test callers (F55); corrected in place
  with a citation to `degradation-policy.md:351,644`, which independently flagged the
  same mismatch.
- `DECISIONS.md` ADR-063's "install/uninstall remain inert" paragraph: stale since
  F80's fix; corrected in place with a dated note. (CLAUDE.md §13 does **not**
  actually contain this claim in the current file — verified by grep, zero hits for
  "F74"/"inert"/"appGIDFromWebhook" — so no CLAUDE.md edit was made; the task's
  framing of where this claim lives did not match the code. See the audit report for
  detail.)

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green, no code touched (documentation-only change).

Files: `docs/DERIVATION_FINDINGS.md`, `docs/OPEN_WORK.md`, `CLAUDE.md`, `DECISIONS.md`,
`future.md`, `verification.md`, `prompts.md`.

Full report: `.superpowers/sdd/open-work-inventory-report.md`.

---

## [2026-12-30] Fix: the sync lifecycle the user actually watches (F38, F49, F37, F48, F36, F50 — Task 1 of the user-visible-defects plan)

**Summary:** Six findings sharing one root cause — "the client cannot tell what the
sync is doing" — fixed together per
`docs/superpowers/plans/2026-12-30-user-visible-defects.md` Task 1.

**F38 — the key mismatch.** `EnqueueSync` (`backend/internal/interfaces/http/handler/queue_sync.go`)
hand-rolled its own response map keyed `job_id`; every other sync-job response goes
through `jobToJSON`, keyed `id`, which is the field `SyncJob.fromJson`
(`frontend-flutter/lib/services/sync_status_service.dart`) actually reads. `job.id` was
becoming the string `"null"`, so Cancel posted to `/sync/jobs/null/cancel` (400). Fixed
by encoding `jobToJSON(job)` plus `job_id` (kept for back-compat) and `message`. Pinned
by `TestQueueSync_EnqueueSync_ResponseHasIDKeyClientReads`.

**F49 — the always-green badge, server-side writer first.** `AppHandler.ListApps`
(`backend/internal/interfaces/http/handler/app.go`) now populates `sync_status`/
`last_sync_at` per app via the new `appSyncStatus()` helper, derived from the app's
latest `full_sync` job (`SetSyncJobRepo`, wired optionally in `main.go` like the
handler's other late-bound collaborators — nil-safe, keys simply omitted if unset).
`"synced"` only when that job completed; otherwise the job's own status string, or
`"never"` if none exists; `last_sync_at` is the last job that actually completed, which
can be older than the latest (failed) attempt. Client default changed `'synced'` →
`'never'` (`app_model.dart`) for the rare absent-key case — the plan explicitly warned
that removing the default without adding the writer just moves the defect from "always
green" to "always blank," so both were done together. Pinned by
`TestAppHandler_ListApps_SyncStatus` / `_SyncStatusNeverSynced`.

**F37 — finish is an absence.** `SyncStatusService.getActiveSyncJobs` (hardcoded
`status: 'processing'`) is now `getRecentSyncJobs` (no status filter); the one call that
mattered was server-side, not the provider's classification, which was already correct
once it could see a finished job. `SyncStatusProvider._poll` now sets
`AppSyncState.outcome` to the latest job's terminal status (`completed`/`failed`/
`cancelled`/`partial_failure`) when nothing is active, and `apps_screen.dart` renders a
distinct badge for the unsuccessful ones instead of falling through to the static
"Synced"/"Pending" pair. Pinned by `test/providers/sync_status_provider_test.dart`.

**F48 — the auto-reload that cannot fire.** `DataLoadingMixin._onSyncStatusChanged`
(`frontend-flutter/lib/core/mixins/data_loading_mixin.dart`) forced a reload by setting
`_lastLoadedAt = null`, but `_evaluateAndLoad`'s `isStale` requires that field
**non**-null — nulling it made the guard false, not true, so the sync-finish path could
never fire (pull-to-refresh and retryLoad masked this; they null `_lastLoadedAppId`
too, which takes the `isFirstLoad` branch instead). Fixed with a dedicated
`_forceReload` flag. Pinned by
`test/widgets/data_loading_mixin_sync_finish_test.dart`.

**F36 — progress fields, decided "stop pretending."** `jobToJSON` never had a cheap path
to the Redis overlay's wave data from the list endpoint, so `current_wave`/
`progress_pct` were fields the client could parse but no endpoint ever sent — the
`progress` getter's fallback to `progress_pct` could never fire and just made the 0/0
case look like a checked computation instead of "no signal, report 0." Removed both
fields from `SyncJob`; `progress` now derives solely from `completed_items`/
`total_items`.

**F50 — the silent revert, an ownership decision.** `DashboardProvider` keeps ownership
of "selected app" for the Dashboard screen (it offers an "All Apps" view `AppsProvider`
has no concept of). `DataLoadingMixin` gained `lastLoadWasAppSwitch` — true only for the
first load, a demo→live transition, or the globally selected app actually changing;
false for a plain staleness tick or sync-finish reload. `DashboardScreen.loadData` only
calls `DashboardProvider.setSelectedApp` on a real switch; otherwise it calls the new
`DashboardProvider.refreshSelected()`, which re-fetches whatever is currently selected
without resetting it. No sync was added between the two providers. Pinned by
`test/widgets/dashboard_app_filter_survives_staleness_test.dart`.

**Mutation testing (all three required by the plan, each reverted after confirming):**
1. Reverted F38's response to the old `job_id`-only map → `TestQueueSync_EnqueueSync_ResponseHasIDKeyClientReads`
   failed: `response has no "id" key (the key SyncJob.fromJson reads) — got keys [job_id job_type message status]`.
2. Removed the `sync_status`/`last_sync_at` writer block from `ListApps` →
   `TestAppHandler_ListApps_SyncStatus` failed naming `sync_status` on every assertion
   (`sync_status = "", want "synced"` / `"failed"`), and `_SyncStatusNeverSynced` failed
   the same way.
3. Restored `_lastLoadedAt = null` in `_onSyncStatusChanged` →
   `data_loading_mixin_sync_finish_test.dart` failed: `Expected: <2> Actual: <1>` (the
   post-sync reload never ran).

A fourth, unlisted-but-relevant mutation was also run for F50: reverted
`DashboardScreen.loadData` to the old unconditional `setSelectedApp(appId)` →
`dashboard_app_filter_survives_staleness_test.dart` failed with the exact revert
symptom (`Expected: app2, Actual: app1`).

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green (all packages `ok`). `flutter analyze && flutter test` from
`frontend-flutter/` — green (197 passed, 1 pre-existing skip, 0 failures).

Files: `backend/internal/interfaces/http/handler/{queue_sync,app}.go` (+ their
`_test.go`), `backend/cmd/server/main.go`,
`frontend-flutter/lib/{services/sync_status_service,providers/sync_status_provider,
providers/dashboard_provider,models/app_model,core/mixins/data_loading_mixin,
screens/apps/apps_screen,screens/dashboard/dashboard_screen}.dart`,
`frontend-flutter/test/services/sync_job_progress_test.dart`,
`frontend-flutter/test/providers/sync_status_provider_test.dart` (new),
`frontend-flutter/test/widgets/{data_loading_mixin_sync_finish_test,
dashboard_app_filter_survives_staleness_test}.dart` (new).

Full report: `.superpowers/sdd/2026-12-30-user-visible/task-1-report.md`.

## [2026-12-30] Fix: figures that are not measurements (F67, F68, F64, F58, F62, F63 — Task 2 of the user-visible-defects plan)

Six findings that each presented something as a measured figure when it was a constant,
a tautology, or silently incomplete. Per finding: what the audit claimed vs. what was
found, the decision, and what a user sees differently now.

**F67 — `TaxOnFeesCents` has no writer anywhere.** Confirmed: `NewTransactionWithFees`
(the only constructor that sets it) has zero production callers; sync builds real
transactions via `NewTransaction` and sets `ShopifyFeeCents`/`ProcessingFeeCents`
directly, and Shopify's Partner API exposes no tax-on-fees field to derive one from.
Decision: removed the display rather than add a writer — there is no path to ever make
it real on live data. `total_tax_on_fees_cents` is gone from `GetFeeSummary`'s JSON.
`GetTierBreakdown`'s `tax_on_fees_cents` is untouched: it's an explicit hypothetical with
a stated `tax_rate`, never presented as a measurement of real transactions. A developer
reading `/fees/summary` now sees no tax-on-fees field at all instead of a silent `0`.

**F68 — the Ledger Reconciliation identity is tautological.** Confirmed and re-derived
independently: `ProcessingFeeCents` is defined as `gross − shopifyFee − net`, so
`accounted ≡ gross` for every row the derivation ran on. Read
`docs/derivations/earnings-and-fees.md` (⑱) and `reports-layer.md` first, per the plan's
instruction — the derivation already concludes no independent source for any of the
three buckets exists in this system (Shopify's Partner API has no processing-fee field;
the revenue-share tier is a per-app config value, not per-transaction), so making the
identity itself provable was not attempted. Decision: state plainly what it can and
cannot prove, since it cannot be made to prove more. `ledger_reconciliation_report_handler.go`'s
doc comment now says so explicitly; `ledger_recon_screen.dart`'s verdict text changed
from "Reconciled — every dollar accounted for" (an overclaim) to "No fee-data gaps
detected", and the explainer states the identity is definitional for a synced sale, not
independent evidence, and that `processing_suspect` is the one check that can fail for a
real reason. No figure changed — what changed is what the report claims about itself.

**F64 — the Fee Guard's circular expectation.** Confirmed: `expectedPct :=
snapToTierRate(observed EffectiveFeePct)` compared the data against itself. Fix: when
the caller holds a tier configured independently of these deductions (`app.RevenueShareTier`
when set — `fee_audit_report_handler.go`'s `tier.IsValid()`; or `resolveTier`'s
`"override"` source in `fee_handler.go`), `buildFeeAudit`'s `expectedPct` now comes from
that tier's own rate instead of the self-referential snap; a new `FeeGuardIndependent` /
`fee_guard_independent` field says which happened, per month. Without an independent
tier, the old self-referential snap remains the only available fallback (real tiers
cannot be read from anywhere else) — documented, not silently presented as equivalent.
`TestMonthlyFees_DetectsActualTierAndFlagsMismatch` was rewritten: it previously pinned
the exact tautology as *correct* ("fee_guard_ok = true, want true (data is
self-consistent at 15%)" for a 0%-configured app charged 15%) — that assertion was the
bug description turned into a test. It and two new tests
(`TestMonthlyFees_SteadyOvercharge_f64`, `TestMonthlyFees_NoIndependentTier_FallsBackToSelfReferential_f64`)
now pin the fixed behavior. Flutter: `fee_audit_screen.dart`'s verdict banner, explainer
text, and per-month check icon (muted green when not independent) now say which kind of
check actually ran.

**F58 — the dropped month.** Confirmed: a failed `FindByAppID` hit a bare `continue`
inside `GetLedgerReconciliation`'s per-month loop, excluding the month from `months`
entirely while `reconciled` could still read `true` over the remaining rows. Fixed: the
failure now appends `reconMonthJSON{QueryFailed: true, Reconciled: false}`, counted in a
new `months_failed` (and in `months_flagged`, so the top-level verdict goes false too);
`months_audited` still reflects the requested range. `ledger_recon_service.dart`/
`ledger_recon_screen.dart` carry `query_failed` through and render the row with dashes
and a "query failed" status, not a zero or a clean checkmark.

**F62 — the inert date picker.** Confirmed: `GetActivation`/`buildActivationReport` never
read `from`/`to`, while the screen's picker called `ActivationProvider.setDateRange`,
which re-fetched with them. Decision: removed the control rather than invent a windowed
semantics this report never had — `computeLifecycleAndConversion` is deliberately
all-time (matching the Installs report's own lifecycle/conversion tiles). Removed
`dateRange`/`setDateRange` from `ActivationProvider`, the `from`/`to` parameters from
`ActivationService.fetchReport`/`fetchCsvBytes` entirely (not just left unused), and the
`dateRange`/`onDateRangeChanged` wiring from `activation_screen.dart`; subtitle now says
"(all-time)". A developer can no longer pick a range that silently does nothing.

**F63 — CSV export is web-only, undocumented.** Partially stale: all 21 CSV-export
screens already show a specific, named message ("CSV export is only available on the
web app.") on the non-web path — not a generic error, and documented to the user right
there, since the first export shipped in July 2026. The real, confirmed-live defect was
narrower than claimed: none of the 21 providers (the audit sampled 10) passed a cancel
token to `fetchCsvBytes`, though every `*Service.fetchCsvBytes` already accepts one.
Fixed by threading each provider's own `_cancelToken` through. An export in flight when
the user switches apps is now actually cancelled instead of resolving later and being
attributed to whichever app is selected by then.

**Mutation testing (each reverted after confirming, `git status --porcelain` clean
before the real commit):**
1. Reverted F58's fix to the old bare `continue` →
   `TestRecon_FailedMonthQuery_f58` failed: `months = [], want exactly 1 row — the failed
   month must still appear, not be dropped`.
2. Reverted F67's removal (added `total_tax_on_fees_cents` back to the JSON map) →
   `TestFeeSummary_NoTaxOnFeesField_f67` failed: `summary contains
   total_tax_on_fees_cents = 0; this field has no writer...`.
3. Reverted F64's independent-expectation branch (dropped the `if tierIsIndependent`
   override) → both `TestMonthlyFees_DetectsActualTierAndFlagsMismatch` and
   `TestMonthlyFees_SteadyOvercharge_f64` failed, each showing the self-referential
   values (`expected_cut_cents` from the detected/observed rate, `fee_guard_ok = true`).
4. Reverted F62's param removal (a `git checkout` of `activation_provider.dart` back to
   its pre-fix content, which also happened to re-revert F63's cancel-token fix on that
   one file) → `test/providers/activation_provider_no_date_params_test.dart` failed to
   compile (the service no longer has `from`/`to` params) and
   `test/csv_export_cancel_token_test.dart` failed naming the file.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green (all packages `ok`). `flutter analyze && flutter test` from
`frontend-flutter/` — green (0 issues; 204 passed, 1 pre-existing skip, 0 failures).

Files: `backend/internal/interfaces/http/handler/{fee_handler,fee_shared,
fee_audit_report_handler,ledger_reconciliation_report_handler}.go` (+ their
`_test.go`), `frontend-flutter/lib/providers/*_provider.dart` (all 21 CSV-export
providers), `frontend-flutter/lib/services/{activation_service,fee_audit_service,
ledger_recon_service}.dart`, `frontend-flutter/lib/screens/reports/{activation_screen,
fee_audit_screen,ledger_recon_screen}.dart`,
`frontend-flutter/test/csv_export_cancel_token_test.dart` (new),
`frontend-flutter/test/providers/activation_provider_no_date_params_test.dart` (new),
`frontend-flutter/test/services/{fee_audit_parse_test,ledger_recon_parse_test}.dart`.

Full report: `.superpowers/sdd/2026-12-30-user-visible/task-2-report.md`.

## [2026-12-30] Fix: plans, tiers and what a customer was charged (F29, F47, F66, F28-partial — Task 3 of the user-visible-defects plan)

**F29 — a paid upgrade grants almost nothing.** Established from the code which column
is authoritative before changing anything: ADR-034 says outright "Plan tier moves from
`users` to `organizations` table (after backfill)"; every org-scoped gate
(`handler/app.go`'s app-limit check, `handler/metrics.go`'s PRO portfolio-view gate)
already reads `organization.PlanTier` exclusively, and `users.PlanTier` has exactly one
remaining reader (`ai_insight_service.go`'s single-user AI-insights gate). The
checkout/webhook path carries only a userID, never an org, but `auth.go` auto-provisions
exactly one org per new user with them as OWNER at signup, so "the org(s) this user
owns" is a real, bounded set, not a guess. `BillingService.updateUserPlanTier` now also
calls `syncOwnedOrgsPlanTier`, wired via an optional `SetOrgEntitlementSync(memberRepo,
orgRepo)` setter: it updates `organization.PlanTier` (new
`OrganizationRepository.UpdatePlanTier`, a single targeted `UPDATE`, mirroring
`UserRepository.UpdatePlanTier`) for every org where this user's `OrgMember.Role ==
OrgRoleOwner` — never for an org they merely belong to, which would have granted
entitlement nobody paid for. A failure now propagates (delivery claim released, retried),
not swallowed.

**F47 — STARTER purchase could never be recorded.** Repo-owner-approved schema change:
migration `000063_allow_starter_user_plan_tier` widens `users.plan_tier`'s CHECK from
`('FREE','PRO')` to `('FREE','STARTER','PRO')`. `organizations.plan_tier` (migration
`000036`) already allowed STARTER — the two tables did not actually disagree on legal
values, only `users` was behind. `ExpectedSchemaVersion` bumped 62→63 in the same commit.

**F66 — tiers render as 0%.** `RevenueShareTier.fromJson` (Flutter) read `name`/`rate_pct`;
`GET /api/v1/tiers` sends `display_name`/`revenue_share_pct`. Fixed the client to read
the keys the backend actually sends, with the old keys kept as a fallback so the static
published schedule (built directly in Dart) and anything else still parses.

**F28 — partial.** Confirmed from the actual Partner API GraphQL queries
(`shopify_partner_client.go`) that no plan-name field exists anywhere the sync reads —
`ledger_service.go`'s hardcoded `""` is permanent, not a bug. What was fixable: MRR-by-Plan
(`mrr_report_handler.go`) and Retention-by-Plan (`retention_handler.go`) grouped by the
raw, always-empty field while three sibling reports already grouped via the existing
price-tier `planLabeler` (`plan_label.go`). Both now take a `planLabeler` the same way,
closing the "renders one unnamed bucket" half. Still open (not attempted): the `?plan=`
query filter (SQL-level `WHERE plan_name = $x`) and the Flutter plan-filter dropdown,
both of which would need the labeler applied inside the repository query and the list
JSON serialization — a larger change.

**F21 — re-verified, no change.** The one live consumer of the static tier fallback
(`EarningsProvider.tiers`, read by the Earnings screen's generic "Revenue Share Tiers"
schedule card) never labels the fallback as the reader's own tier; the F143 fix already
made that safe before this task started.

**F31 — re-verified, unchanged.** Confirmed `EarningsCalculator.DetermineEarningsStatus`
still returns only PENDING/AVAILABLE and nothing writes PAID_OUT. The documented fix (a
third time-derived status) touches earnings/rebuild logic; left for a future task per
`future.md`'s own note on this item.

**Mutation testing (each reverted after confirming, `git status --porcelain` clean
before the real commit):**
1. Reverted F29's fix (`syncOwnedOrgsPlanTier` call replaced with a bare `return nil`) →
   `TestPaidUpgradeGrantsOrgEntitlement` failed: `org ... PlanTier = FREE, want PRO — a
   paid upgrade granted no org-level entitlement`.
2. Reverted F47's migration (STARTER removed from the CHECK) →
   `TestUsersPlanTierCheckAllowsStarter` failed.
3. Reverted F66's field-name fix (back to `name`/`rate_pct` only) →
   `RevenueShareTier.fromJson parses the live /api/v1/tiers response shape` failed:
   `Expected: 'Small Developer', Actual: ''`.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green (all packages `ok`). `flutter analyze && flutter test` from
`frontend-flutter/` — green (0 issues; 206 passed, 1 pre-existing skip, 0 failures).

Files: `backend/migrations/000063_allow_starter_user_plan_tier.{up,down}.sql` (new),
`backend/internal/infrastructure/persistence/schema_version.go`,
`backend/internal/domain/repository/organization_repository.go`,
`backend/internal/infrastructure/persistence/org_repository.go`,
`backend/internal/domain/entity/audit_log.go`,
`backend/internal/application/service/billing_service.go` (+ new
`billing_org_entitlement_test.go`), `backend/cmd/server/main.go`,
`backend/internal/interfaces/http/handler/{mrr_report_handler,retention_handler}.go`
(+ their `_test.go`), `backend/internal/infrastructure/persistence/
users_plan_tier_check_test.go` (new),
`frontend-flutter/lib/models/earning_model.dart`,
`frontend-flutter/test/models/earning_model_mapping_test.dart`.

Full report: `.superpowers/sdd/2026-12-30-user-visible/task-3-report.md`.

## 2026-12-30 — Numbers that are wrong, not missing (F16, F22, F27-partial, F30, F35-partial, F57-partial — user-visible-defects Task 4, LAST TASK)

**F16 and F30 — one defect, fixed once.** `ledger_service.go`'s `basePriceCents` was the
LAST recurring charge's amount unconditionally, so a single prorated mid-cycle charge or
refund-adjustment became the subscription's permanent "plan price" (F16), and because
`plan_label.go`'s `planKey` is keyed on that same price, a developer-named plan silently
reverted to an auto-generated pseudo-label the moment that happened (F30). Fixed at the
one source: `modalRecurringPriceCents(recurringTxs)` takes the MOST FREQUENT positive
recurring-charge amount, ties broken toward the more recent occurrence (so a genuine plan
change still wins once it has billed as often as the old price), never a non-positive
amount. A store whose entire recurring history is non-positive falls back to the last
charge's own amount — no schema exists for "price unknown" on this NOT NULL column, and
adding one needs CLAUDE.md §6 confirmation, out of scope here. `plan_label.go` itself is
untouched; fixing the price source fixes the label for free.

**F22 — the reconciliation fix.** `TotalMRRCents` gated on `sub.IsActive()`
(`Status == "ACTIVE"`), and `Status` is a dead carrier field always `"ACTIVE"` on a
rebuild-built subscription (nothing in this path ever sets it otherwise) — so the gate
was a no-op, and a CHURNED-by-timing store's MRR stayed in the total while correctly
excluded from both `ActiveMRRCents` (SAFE only) and `RevenueAtRiskCents` (AtRisk only).
Decision: gate on `!sub.RiskState.IsChurned()` instead — CHURNED money is deliberately
uncounted everywhere else in this system (risk-and-cancel-trap.md ②), so excluding it
here too is what makes `TotalMRRCents == ActiveMRRCents + RevenueAtRiskCents`, rather than
inventing a fourth bucket for it.

**F27 — refuse, not convert or split.** Decision recorded in
`docs/derivations/money-and-currency.md` ⑤ Detail. The MRR and Earnings reports already
503 a genuinely mixed (`len(known) > 1`) currency set on the `?display_currency=` path but
silently summed+mislabelled it natively — the exact asymmetry that derivation names.
Added the same `SubscriptionCurrencyBreakdown`/`CurrencyBreakdown` check to the native
path of both handlers. An all-unknown set is deliberately NOT refused (the pre-existing
honest `""` case). Scoped to these two handlers — the ones already diagnosed as the
documented asymmetry — not the ~14 other report handlers that have no currency-breakdown
check at all; those are recorded as still open.

**F35 — the freshness field, backend half.** `entity.MetricsSummary.AsOf` is now set to
the snapshot's own `Date` in `metrics_aggregation_service.go`'s `aggregateSnapshots`
(which already computed `latestDate` to pick the row, and previously discarded it), never
"now" and never the requested period end. Wired to `GET /metrics/latest` (`as_of`) and
`GET /metrics` (`current.as_of`/`previous.as_of`), `""` when no snapshot exists. Not yet
rendered in `frontend-flutter`, and the ~20 other report endpoints still carry no
freshness field — both deferred, scoped to the backend KPI endpoints that the task's
"ship F35 first" priority covers.

**F57 — made the claim honest, didn't build 24 timers.** `LgServiceUnavailable` now takes
`autoRetrying` (default `false`); the "Retrying automatically…" text only renders when
`true`. `dashboard_screen.dart` — the one screen whose provider
(`DashboardProvider._retryTimer`) has a real auto-retry `Timer` — is the only caller that
passes it. The other 24 report screens now say "Tap Retry to try again." instead of
claiming a retry that was never running. Building real timers for those 24 screens (each
needing its own `_retryTimer`/`_scheduleRetry`/`_resetRetry`) was out of scope; the
separate "`!hasApps` checked before `isServiceUnavailable`" masking defect is also
unchanged.

**What a user sees, before/after the next sync — per changed figure:**
- **F16/F30 (price/label):** before, a store's displayed price (and plan label) could
  flip on a prorated charge and flip back later; after the next full rebuild replays that
  store's entire charge history under the new rule, its price settles on the modal amount
  — a one-time visible correction for any store currently mid-flicker, then stable.
- **F22 (TotalMRRCents):** before, the dashboard total could silently exceed the sum of
  its own "Active" + "At Risk" cards by exactly one churned store's MRR; after the next
  sync, the total drops by that amount and reconciles — a one-time downward correction,
  not a recurring discrepancy.
- **F27 (mixed-currency native reports):** NOT sync-dependent — mixedness is evaluated
  fresh from the live subscription/transaction set on every request. Before, a genuinely
  mixed-currency app's MRR/Earnings report returned 200 with a wrong summed total; after,
  it returns 503 until the mix resolves, with no sync required either way.
- **F35 (`as_of`):** no figure's VALUE changes — purely additive. Nothing to reconcile.
- **F57 (retry message):** not a derived figure at all; static UI text keyed on which
  screen renders it.

**Verified-before-change, not guessed:** re-ran each finding's own evidence rather than
trusting the audit rows. F22's row originally framed the defect as CHURNED MRR "leaving
the published numbers entirely" — re-reading `metrics_engine.go` showed CHURNED was never
supposed to be in `ActiveMRRCents`/`RevenueAtRiskCents` in the first place; the real bug
was narrower (the `TotalMRRCents` gate alone). F27's claim ("across Revenue at Risk,
Churn, Retention and Earnings") was broader than what `money-and-currency.md` itself had
already diagnosed and partially fixed (only MRR/Earnings have the asymmetry structure);
fixed the diagnosed two, recorded the other ~14 as a distinct, larger, unfixed gap rather
than silently narrowing the finding's scope without saying so.

**Stopped rather than guessed:** F35's full scope (freshness on all ~20 report screens,
rendered in Flutter) and F27's full scope (per-currency buckets or a native refusal on
every report handler) both need more than this task's budget; both are recorded as
explicitly partial in `docs/OPEN_WORK.md`/`docs/DERIVATION_FINDINGS.md` rather than
reported as done. No schema change was needed for any of the six findings, so nothing was
escalated for CLAUDE.md §6 confirmation this round.

**Mutation testing (each reverted after confirming, `git status --porcelain` clean before
the real commit):**
1. Reverted F22's fix (`!sub.RiskState.IsChurned()` → `sub.IsActive()`) →
   `TestRebuild_TotalMRRReconcilesWithActiveAndAtRisk` failed: `TotalMRRCents = 7000, want
   3000 ... got a figure that disagrees with its own published parts by 4000, the churned
   store's MRR`.
2. Reverted F35's fix (removed `AsOf: latestDate` from `aggregateSnapshots`) →
   `TestGetPeriodMetrics_AsOfIsLatestSnapshotDate` failed: `AsOf = 0001-01-01
   00:00:00 +0000 UTC, want the latest snapshot's date 2024-02-15...`.
3. Reverted F27's fix (removed the native mixed-currency guard from
   `mrr_report_handler.go`) → `TestMRR_MixedCurrencySubscriptionsNativeIs503` failed:
   `expected 503 ..., got 200: {"currency":"USD","mrrCents":1000000,...}`.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green (all packages `ok`). `flutter analyze && flutter test` from
`frontend-flutter/` — `flutter analyze`: "No issues found!"; `flutter test`: 209 passed,
0 failures.

Files: `backend/internal/domain/service/ledger_service.go` (+ its `_test.go`),
`backend/internal/interfaces/http/handler/plan_label.go` (comment only),
`backend/internal/application/service/metrics_aggregation_service.go` (+ its `_test.go`),
`backend/internal/domain/entity/period_metrics.go`,
`backend/internal/interfaces/http/handler/metrics.go` (+ its `_test.go`,
`metrics_display_currency_test.go`), `backend/internal/interfaces/http/handler/
currency_display.go`, `backend/internal/interfaces/http/handler/mrr_report_handler.go`
(+ `mrr_report_display_currency_test.go`), `backend/internal/interfaces/http/handler/
earnings_report_handler.go` (+ `earnings_report_display_currency_test.go`),
`frontend-flutter/lib/widgets/lg_service_unavailable.dart` (+ new
`test/widgets/lg_service_unavailable_test.dart`),
`frontend-flutter/lib/screens/dashboard/dashboard_screen.dart`.

Full report: `.superpowers/sdd/2026-12-30-user-visible/task-4-report.md`.

## 2026-12-30 — Fix two Critical findings on Task 4 (tie-break reversion, F22 re-scoped)

A Critical-severity review of the Task 4 entry above found two problems in that same
day's work, before anything shipped further.

**Critical 1 — the tie-break reintroduced F16.** The fix above broke a frequency tie
toward the MORE RECENT amount. That degenerates for a 1-vs-1 tie (exactly two recurring
charges — every count is 1, so it's always a tie) whenever the second, more recent charge
is a mid-cycle proration: a new subscription's second charge is exactly this shape, and
it is the most common one, not an edge case. Confirmed with a new unit test
(`TestModalRecurringPriceCents_OneVsOne_Prorated`) before fixing: under the old rule it
picked 980 (the prorated amount) over 2900 (the established full price).

Checked whether the data can distinguish a partial-period charge from a full one before
picking a replacement rule: `AppSubscriptionSale`'s GraphQL selection
(`shopify_partner_client.go`) and `transactionNode` carry `billingInterval`
(ANNUAL/EVERY_30_DAYS) and `chargeId`, nothing about the fraction of a period billed; the
Partner API exposes no proration flag or period-start field. `docs/derivations/
money-and-currency.md` confirms no such field exists anywhere in this ingestion path.
This is a genuine "the data cannot tell them apart" case.

Decision: break the tie toward the HIGHER amount instead of the more recent one. A
prorated charge is mathematically bounded BELOW the full price it is a fraction of, so on
a tie the higher amount is more likely the real plan price. Stated failure mode: a genuine
downgrade that has billed its new, lower price exactly once ties 1-vs-1 against the one
historical charge at the old, higher price, and reads as the OLD higher price for one more
billing cycle — self-healing once the new price bills a second time, and judged less
harmful than reporting a one-off proration as a store's permanent price (the complaint
F16 opened with). `TestRebuild_ModalRecurringPrice_TieBreaksToMoreRecent` (2-vs-2, a
genuine upgrade) was renamed `_TieBreaksToHigherAmount`: its scenario happens to have the
new price both more recent AND higher, so it still passes and does not discriminate
between the two rules — it is the 1-vs-1 tests that do.

New tests (`ledger_service_test.go`, calling `modalRecurringPriceCents` directly):
`TestModalRecurringPriceCents_OneVsOne_Prorated` (decisive — must pick the older, higher,
full-price charge, not the newer, lower, prorated one), `_OneVsOne_GenuineUpgrade`
(both rules agree, included for completeness), `_OneVsOne_Downgrade_StaleForOneCycle`
(pins the chosen rule's own accepted failure mode, so a future reader does not "fix" it
back into F16), `_SingleCharge`, `_ZeroPositiveRecurring`.

**Critical 2 — F22 was never user-visible; re-scoped, not re-fixed.** The review asked
whether `CalculateActiveMRR`/`CalculateRevenueAtRisk` already excluded CHURNED before this
task (they do — `metrics_engine.go:20-40`, unchanged by Task 4) and whether
`LedgerRebuildResult.TotalMRRCents` reaches any user-visible surface. Traced every
caller: `sync_service.go`'s `SyncResult.TotalMRRCents` is discarded by
`SyncHandler.SyncApp` (`sync.go:160-167`) before the JSON response is written
(`message`/`app_id`/`app_name`/`transaction_count`/`synced_at` only); it is in no
migration (`daily_metrics_snapshot` has only `ActiveMRRCents`/`RevenueAtRiskCents`); and
`frontend-flutter/lib` has zero references to `total_mrr`/`totalMrr`. The one HTTP field
actually named `total_mrr_cents` (`handler/metrics.go`'s `AggregateMetricsResponse`) is a
different value, summed from `ActiveMRRCents` across apps, and never carried this bug.

Kept the fix (`!sub.RiskState.IsChurned()`) — it is a real internal inconsistency and is
now correct and harmless — but stopped describing it as a user-visible defect. Moved
`docs/DERIVATION_FINDINGS.md`'s F22 row from S2 ("the customer sees a wrong number") to
S3 ("operability, observability, dead code") and rewrote it to name that this is the
SECOND correction to that row: the original write-up pointed at the wrong file
(`valueobject/risk_state.go`, which has nothing to do with the bug), and the first
correction (earlier the same day) fixed the bug description but invented a "the
dashboard's total ... could silently disagree" sentence with no caller traced to support
it — a row that gets rewritten to match each successive fix stops being evidence. Updated
`docs/OPEN_WORK.md`'s Task 4 summary line to drop F22 from the "user-visible, fixed" list.

**Mutations (each reverted, `git status --porcelain` clean before committing):**
1. Restored the recency tie-break in `modalRecurringPriceCents` →
   `TestModalRecurringPriceCents_OneVsOne_Prorated` failed: `modalRecurringPriceCents =
   980, want 2900 (the full price) — the more recent prorated charge (980) won instead,
   reintroducing F16 for the most common real shape: a new subscription's second charge`.
2. Critical 2's outcome is documentation-only (the fix itself was already correct and is
   kept as-is) — no code mutation applies; re-running
   `TestRebuild_TotalMRRReconcilesWithActiveAndAtRisk`'s own existing mutation (gate
   reverted to `sub.IsActive()`) still fails the same way it did in the original task, which
   only re-confirms the internal fix is real, not that it is user-visible. Skipped
   inventing a second mutation for a claim ("not user-visible") that is a documentation
   correction, not a code path.

**Verification:** `go build ./... && go vet ./... && go test ./... -count=1` from
`backend/` — green. `flutter analyze && flutter test` from `frontend-flutter/` —
unaffected by this round (no Flutter files touched); re-run for completeness.

Files: `backend/internal/domain/service/ledger_service.go` (+ its `_test.go`),
`docs/DERIVATION_FINDINGS.md`, `docs/OPEN_WORK.md`,
`docs/derivations/plan-and-price.md`, `docs/derivations/ledger-rebuild.md`,
`docs/derivations/risk-and-cancel-trap.md`, `TEST_PLAN.md`, `verification.md`,
`IMPLEMENTATION_LOG.md` (this entry).

Full report:
`.superpowers/sdd/2026-12-30-user-visible/task-4-fix1-report.md`.
