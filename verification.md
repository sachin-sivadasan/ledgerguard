# Verification Checklist

Tracks verification points from each implementation plan. Run these after deployment or during QA.

---

## Plan: Persist Org + Default App Selection via Backend Preferences
**Date:** 2026-05-09

- [x] `flutter analyze` — no issues
- [ ] Fresh app launch → calls GET selected-org, uses saved org (not always first)
- [ ] Fresh app launch → calls GET default-app, loads saved app data
- [ ] Single-app user → auto-persists default app on first load
- [ ] Switch org via OrgSwitcher → PUT selected-org fires, app reloads with new org
- [ ] Switch app via PopupMenuButton → PUT default-app fires
- [ ] Backend preference failure → gracefully falls back to first org/app
- [ ] Refresh/new device → preserved org + app selection

---

## Plan: Migrate from Numeric Shopify App IDs to Internal UUIDs
**Date:** 2026-05-08

- [x] `go test ./...` — all pass
- [x] `flutter analyze` — no issues
- [ ] Login → Dashboard loads (API calls use UUID in path)
- [ ] Navigate all screens → data loads correctly
- [ ] App dropdown works → switching apps reloads with UUID
- [ ] Apps page → "Sync Now" works (UUID used directly, no 400)
- [ ] Demo mode → toggle off → live data loads
- [ ] Check network tab: paths show `/apps/{uuid}/subscriptions`
- [ ] Curl with UUID → 200
- [ ] Curl with numeric → 400 "invalid app ID format"

---

## Plan: Remove "All Apps" Filter & Enforce App Limits Per Plan
**Date:** 2026-05-08

- [ ] **STARTER + 1 app**: Connect → only 1 app selectable → all screens show that app, no "All Apps" dropdown
- [ ] **STARTER + try adding 2nd app**: Backend returns 403, frontend shows disabled checkbox + upgrade prompt
- [ ] **PRO + 2 apps**: Entity screens show app-switcher (no "All Apps"). Dashboard/Analytics show "All Apps" option
- [ ] **PRO + "All Apps" on Dashboard**: Shows portfolio-level MRR, risk distribution across all apps
- [ ] **App switch**: Select different app → data reloads on current screen
- [ ] **`go test ./internal/domain/entity/... ./internal/interfaces/http/handler/...`**: All pass
- [ ] **`flutter analyze`**: No issues

---

## Plan: Unify Flutter Provider Data-Loading Patterns
**Date:** 2026-05-08

- [ ] **Cold start**: Login → Dashboard shows spinner → loads data with correct app in filter chip
- [ ] **Navigation**: Click each sidebar item → spinner → data loads → app filter shows correct app
- [ ] **App switch**: Select different app from dropdown → data reloads for that app
- [ ] **Demo toggle**: Demo ON → Demo OFF → all screens reload with live data via coordinator
- [ ] **Retry**: Stop backend → navigate → error state → start backend → Retry → loads correctly
- [ ] **Clear filters**: Click "Clear" on subscriptions → app stays selected, only facet filters reset
- [ ] **`flutter analyze`**: No issues

---

## Plan: DataLoadingMixin Refactor
**Date:** 2026-05-08

- [ ] **Cold start**: Launch app → login → verify Dashboard loads data automatically (no blank screen)
- [ ] **Navigation**: Click each sidebar menu → verify data loads on first visit
- [ ] **Demo toggle**: Settings → toggle demo OFF → verify all screens show live data
- [ ] **Error recovery**: Stop backend → navigate to screen → see error state → start backend → tap "Retry" → data loads
- [ ] **App switch**: If multi-app, switch apps → verify old request cancelled, new data loads
- [ ] **Logout/login**: Logout → login → verify data reloads fresh (no stale state)

---

## Plan: Mock Shopify Server for Usage Charges
**Date:** 2026-05-05

- [ ] Start mock server: `cd mock-shopify-api && ruby app.rb`
- [ ] Visit `http://localhost:4000/admin` — whale persona (1005) visible in list
- [ ] Click into whale persona — stats card shows ~50K shops, ~50K subs, usage charges count
- [ ] Usage charges table displayed with app/shop/frequency/amount columns
- [ ] Add usage charge via form → appears in table after redirect
- [ ] Hit GraphQL endpoint: `curl -X POST http://localhost:4000/1005/api/2025-07/graphql.json` — returns paginated results
- [ ] Second call to same endpoint uses cache (fast response)
- [ ] Full pipeline test: connect backend to mock server org 1005 → select app → verify queue processes pages of ~1M transactions

---

## Plan: Load Data with Org Context
**Date:** 2026-05-04

- [ ] `flutter analyze` — no errors
- [ ] Start backend + Flutter → login → check network tab: API calls include `X-Org-Id` header
- [ ] First launch: demo mode OFF → API calls hit backend (may show empty data if no Shopify connected)
- [ ] Settings → toggle demo ON → mock data shown
- [ ] Restart app → demo mode stays as last set (SharedPreferences)
- [ ] Logout → login → orgs reload, header set again

---

## Plan: Fix Stale Data — Navigation Reload + Sync Awareness + Manual Refresh
**Date:** 2026-05-08

### Commit 1 — Navigation staleness
- [ ] Navigate to Stores → wait 2+ min → click Dashboard → click Stores → loading + fresh API call
- [ ] Navigate to Stores → immediately re-click Stores (<2 min) → no reload, cached data instant

### Commit 2 — Refresh button
- [ ] Every data screen (Dashboard, Subscriptions, Stores, Transactions, Events, Risk, Analytics, Earnings, Insights) shows a refresh icon in the header
- [ ] Click refresh → loading → fresh data from API
- [ ] Error state "Retry" still works independently

### Commit 3 — Apps page sync
- [ ] Apps page shows "Synced X ago" per app
- [ ] Click "Sync Now" → progress bar appears, polls updates
- [ ] Click "Cancel" → sync cancelled, idle state restored
- [ ] Sync completes → "Synced just now" shown

### Commit 4 — Auto-refresh
- [ ] While sync running, data screens show subtle "Syncing..." next to title
- [ ] Sync completes → "Syncing..." disappears → page auto-reloads with fresh data
- [ ] No sync running → no indicator, no extra polling

### Cross-cutting
- [ ] `flutter analyze` — no issues
- [ ] Demo mode unaffected — no API calls, no sync polling

---

## [2026-05-09] Events & Webhooks Page Improvements

### Events Page
- [ ] `flutter analyze` — no issues
- [ ] Events screen "This Month" → KPI cards show non-zero installs
- [ ] Set Type filter → list filtered, KPI cards still show unfiltered totals
- [ ] Network tab: type filter sends `eventType=RELATIONSHIP_INSTALLED` query param
- [ ] Events with SUBSCRIPTION_FROZEN display "FROZEN" badge (not "INSTALL")
- [ ] Store detail timeline shows correct badges for new types

### Webhooks Page
- [ ] `flutter analyze` — no issues
- [ ] Webhooks KPI "Today" counts refresh correctly
- [ ] App filter chip filters webhook list
- [ ] Time range toggle works (Today/Week/Month)
- [ ] Demo mode off → webhooks list empty
- [ ] Demo mode on → mock data returns

---

## Plan: Analytics & Earnings — Complete Wiring & Missing Features
**Date:** 2026-05-09

### Phase 1 — Mock data fix
- [ ] `flutter analyze` — no issues
- [ ] Live mode + Forecasting tab → shows empty state (not mock numbers)
- [ ] Demo mode + Forecasting tab → shows mock data as before
- [ ] Same for Cohorts, Profit, Multi-App tabs

### Phase 2 — Earnings API wiring + MRR movements
- [ ] Fees & Tiers tab shows tiers from `GET /api/v1/tiers` (not hardcoded)
- [ ] Fee calculator calls `/fees/breakdown` API
- [ ] Earnings status shows pending/available/paidOut from API
- [ ] Fee summary shows savings vs default tier
- [ ] Revenue tab MRR movement chart shows live data

### Phase 3 — Backend endpoints
- [ ] `go test ./...` passes
- [ ] `GET /api/v1/apps/{appID}/forecast?model=linear` returns 12 forecast points
- [ ] `GET /api/v1/apps/{appID}/forecast?model=exponential` returns 12 forecast points
- [ ] `GET /api/v1/apps/{appID}/cohorts` returns cohort retention data
- [ ] `GET /api/v1/apps/{appID}/fees/monthly` returns monthly P&L breakdown
- [ ] `GET /api/v1/apps/{appID}/revenue/concentration` returns top stores
- [ ] Insufficient data (< 90 snapshots) returns 422 for forecast

### Phase 4 — Frontend wiring
- [ ] Forecasting tab shows live forecast with model toggle (Linear/Exponential)
- [ ] Switching models re-fetches data from API
- [ ] Cohorts tab shows live retention heatmap
- [ ] Profit tab shows live monthly P&L from fees API
- [ ] Multi-App tab shows live per-app comparison from aggregate API

### Phase 5 — Enhancements
- [ ] Revenue tab shows top stores by revenue (live mode only)
- [ ] Date picker on Analytics page loads historical snapshot
- [ ] Comparison card shows current vs historical MRR with % change
- [ ] Earnings page shows upcoming 30-day earnings timeline
- [ ] Earnings page shows fee savings card

---

## Plan: Snapshot Strategy — Daily Backfill, Query-Time Aggregation & Trend API
**Date:** 2026-05-09

### DEV LIMIT Fix
- [ ] `snapshot_processor.go` uses `AddDate(-1, 0, 0)` (12 months)
- [ ] `go test ./internal/infrastructure/queue/processors/...` passes

### Backfill Optimization
- [ ] Transactions sorted once before day loop
- [ ] Each transaction visited exactly once (pointer advancement)
- [ ] `UpsertBatch` added to repository interface + persistence
- [ ] All mock repos updated with `UpsertBatch`
- [ ] Tests: optimized backfill matches original output
- [ ] `go test ./internal/domain/service/...` passes

### Granularity API
- [ ] `DownsampleSnapshots` picks last snapshot per period
- [ ] REST: `GET /apps/{appID}/metrics/trend?granularity=weekly` returns ~26 points for 6m
- [ ] GraphQL: `metricsTrend(granularity: WEEKLY)` works
- [ ] `go test ./...` passes

### Frontend
- [ ] Revenue tab chart uses weekly granularity (cleaner trend line)
- [ ] Forecasting tab still uses raw daily data (unchanged)

---

## Plan: Wire Dashboard Preferences — Dynamic KPIs + Widgets via Backend API
**Date:** 2026-05-09

- [x] `go build ./...` — passes (backend default change)
- [x] `flutter analyze` — no issues
- [ ] Fresh load → GET /user/preferences/dashboard called → dashboard renders saved prefs
- [ ] No saved prefs → dashboard looks identical to current (defaults match)
- [ ] Settings → Dashboard section shows KPI checkboxes + widget toggles
- [ ] Toggle a KPI off → PUT fires → dashboard updates immediately
- [ ] Add a KPI (5th) → blocked with snackbar "Maximum 4 KPIs"
- [ ] Toggle secondary widget off → card disappears from dashboard
- [ ] Refresh page → preferences persist (loaded from backend)
- [ ] Backend failure → falls back to frontend defaults gracefully

---

## Wire Settings Preferences — Notification, Sync & Workspace via Backend API (2026-05-09)

- [x] `go build ./...` — passes
- [x] `flutter analyze` — no issues
- [ ] Fresh Settings load → GET notification-preferences + GET settings called
- [ ] All toggles reflect saved state after refresh
- [ ] Toggle Email Alerts OFF → PUT fires → survives page refresh
- [ ] Change Risk Threshold slider → PUT fires → value persists
- [ ] Change Sync Frequency → PUT fires → value persists
- [ ] Change Currency → PUT fires → persists
- [ ] Backend down → settings fall back to local defaults gracefully
- [ ] Sequence diagram renders correctly

---

## Fix: Silent $0 Dashboard When Postgres Is Down — Three-State HTTP Error Model (2026-05-18)

- [x] `go test ./...` — all pass
- [x] `flutter analyze` — no issues
- [ ] Stop Postgres locally → hit dashboard API → confirm 503 response (not 404)
- [ ] Start Flutter app with Postgres down → confirm "Service Temporarily Unavailable" UI with cloud_off icon across all screens (Dashboard, Stores, Subscriptions)
- [ ] Start Postgres back → confirm auto-retry loads dashboard within ~15s
- [ ] New user with no data (Postgres up) → confirm 404 → onboarding wizard still works
- [ ] Auth middleware: DB down → returns 503 (not 500) for `/api/v1/orgs` and `/api/v1/user/preferences/*`
- [ ] App lookup: `ErrPartnerAccountNotFound` → 404, generic DB error → 503
- [ ] AppShell intercepts 503 globally — no per-screen leaks to empty-state UI

---

## Fix: Events storeDomain Filter Resolves to Shop GIDs (2026-07-25)

- [x] `go build ./...` — clean
- [x] `go vet ./internal/interfaces/http/handler/... ./internal/infrastructure/persistence/...` — clean
- [x] `go test ./...` — all pass (incl. new `TestEventHandler_List_StoreDomainResolvesToShopGIDs`)
- [x] `subRepo` confirmed wired: field → `NewEventHandler` param → injected in `cmd/server/main.go`
- [x] `backend/server` untracked + ignored; `frontend/app/.firebase/` ignored
- [x] Redeploy staging (`./scripts/gcp-deploy.sh ledgerspear`) — image `backend:a607c1d` live as revision `ledgerspear-api-00006-ck7`, `/health` OK + DB connected (2026-07-25)
- [x] Events endpoint reachable + protected on staging (`?storeDomain=…` → 401, handler serving, not 500)
- [x] Frontend redeployed to Firebase (`ledgerguard-c7557.web.app`) — fresh staging build, staging API baked in, 0 localhost leakage
- [ ] Staging (authenticated, manual): `GET /api/v1/apps/{appID}/events?storeDomain=<known-domain>` → returns that store's events (not empty)
- [ ] Staging (authenticated, manual): `?storeDomain=<unknown-domain>` → falls back to ILIKE, no error

---

## Hetzner Migration — Co-Host Deploy (2026-07-26)

- [x] Backend stack (postgres+redis+api) up on Hetzner VPS via `deploy/cohost/docker-compose.cohost.yml`
- [x] `/health` internal → `{"status":"ok","database":"connected"}`
- [x] Root-cause fixed: service-name collision on shared network (api pointed at `ledgerguard-db`/`ledgerguard-redis`)
- [x] TLS cert issued (Let's Encrypt, CN=api.ledgerspear.com, valid to 2026-10-23; auto-renews via checkoutmate certbot)
- [x] `https://api.ledgerspear.com/health` → ok (public, valid cert, HTTP→HTTPS 301)
- [x] Events endpoint routed + protected (401) on Hetzner; CORS allows `https://ledgerguard-c7557.web.app`
- [x] Frontend rebuilt (staging → api.ledgerspear.com) + deployed to Firebase; 0 old Cloud Run URLs in bundle
- [x] GCP `ledgerspear` decommissioned (Cloud SQL, VPC connector, Cloud Run, Artifact Registry deleted)
- [ ] End-to-end app data flow (login + Shopify connect + sync) — pending Shopify Partner redirect URI update
- [ ] Rotate OpenAI key

## S1 batch — cent truncation, transaction key, admin gate (2026-12-17)

- [x] `parseAmountCents` covers "19.99"→1999, "0.29"→29, negatives, 3-decimal rounding, junk→0
- [x] Three Partner-client truncation sites replaced; `grep Sscanf` in `internal/` returns nothing
- [x] Migration 48 adds `UNIQUE (app_id, shopify_gid)` on transactions; down migration documented as dedupe-first
- [x] Both transaction upserts use the composite conflict target
- [x] `TestUpsertsAreScopedByAppID` passes, **and fails when a site is reverted** (checked both ways)
- [x] `RequirePlatformAdmin`: 401 unauthenticated, 403 for a non-listed OWNER, 403 on an empty allowlist
- [x] `adminMW` in `main.go` uses it; boot warns when the allowlist is empty
- [x] `ResetAppData` logs the actor; `shops` delete no longer unqualified
- [x] `go build ./...` clean, `gofmt` clean, per-package tests pass
- [ ] `DELETE FROM shops` scoping exercised against a real database — **no DB harness in this repo**, SQL reviewed only
- [ ] Two-apps-share-a-GID upsert exercised against a real database — same gap
- [ ] `PLATFORM_ADMIN_EMAILS` set on the Hetzner box before the next deploy (user action)
- [ ] `TestGetCohorts_JSON` red on `main` before and after this batch (F71, unrelated, not fixed)

### Review round (PR #117, 2026-12-17)

- [x] **Critical caught by review:** `AdminMW` also gated the customer-facing manual
      Partner-token routes, so the swap would have 403'd every customer's Connect Shopify
      flow. Split into `OrgAdminMW` / `AdminMW`; guard test verified red when reverted
- [x] `RequirePlatformAdmin` now requires the request's Firebase `email_verified` claim —
      the allowlist matches an address and `FIREBASE_REQUIRE_EMAIL_VERIFIED` is off in `deploy/`
- [x] `parseAmountCents` returns `ok`; the three call sites log a warning instead of
      silently persisting 0 for an unparseable amount
- [x] Corrected two comments the review found inaccurate (`FindByShopifyGID`'s "webhook
      path" claim; the guard test's "every table" framing — it is package-local, F70 is outside it)
- [x] `platform_admins` documented in `backend/config.example.yaml`
- [ ] **Operator's Firebase email must be verified** before the allowlist works (user action)
- [ ] `\d transactions` after deploy to confirm migration 48 dropped the old constraint —
      `DROP CONSTRAINT IF EXISTS` fails silently on a name mismatch

## Backups + uptime monitoring (2026-12-17)

- [x] `scripts/backup/pg-backup.sh` — 20 assertions pass, including every rejection branch
- [x] `scripts/backup/restore-check.sh` — 11 assertions pass, including the empty-restore trap
- [x] `--check` mode validates config and tools without touching a database
- [x] Five success gates: `PIPESTATUS`, `gzip -t`, size floor, `CREATE TABLE`, off-box copy
- [x] Failures ping `<heartbeat>/fail`; success pings only after the off-box copy
- [x] `BACKUP_*` documented in `deploy/.env.example`
- [x] `docs/DISASTER_RECOVERY.md` §5 rewritten; §5a added for uptime monitoring
- [ ] **Installed on a host** — no host exists; this is step 4's first task
- [ ] **Uptime monitor + heartbeat created** (user action — external account, off-box by design)
- [ ] One real backup run by hand before trusting cron
- [ ] First quarterly restore test
- [ ] Billing auto-pay + low-balance alert — the actual cause of the September loss, and
      the one item no script here addresses

## Tenant isolation batch — F6, F7, F8, F12 (2026-12-17)

- [x] F6 test fails on the old code with **200 and another org's reviews**; passes after
- [x] Checked the other three `appRepo.FindByID` call sites in handlers — `sync.go:101`,
      `queue_sync.go:60,229` already ownership-check. Only `review.go` was open
- [x] F8 covers all six entry points, asserts no state change AND no audit row on rejection
- [x] F8 keeps the same-org path working (suspend + remove succeed)
- [x] F7: ten pre-existing resolver tests went red with "authentication required" after the
      gate — one per resolver — then were given an authenticated context
- [x] Chat tool calls still authorize: `handler.go:106` threads `r.Context()` through
      `RouteToolCall` → `ExecuteTool`, so the user reaches the resolver
- [x] `authorizeApp` placed in `helpers.go`, outside what gqlgen regenerates
- [x] `go build ./...` clean, `gofmt` clean, full suite green apart from the pre-existing F71
- [ ] Exercised against a real database / live request path — no host
- [x] **Review found a Critical here**: `authorizeApp` resolved the caller's partner account
      by user only, while the rest of the system resolves org-first. `partner_accounts` holds
      ONE `user_id` — the connector — so every other member of the org would have been denied
      all nine resolvers. Fixed with `callerAccountIDs`; the new test is verified to fail when
      the membership lookup is removed

### Review round (PR #119, 2026-12-17)

- [x] `callerAccountIDs` resolves org-context account, the caller's own account, and the
      account of every org they are an ACTIVE member of
- [x] `Apps` resolver fixed the same way — a non-connector member used to get an empty list
- [x] `MemberRepo` hoisted in `main.go` and wired into the resolver; optional (nil-safe)
- [x] Dependency failures now return `ErrUnavailable`, not `ErrNotFound` — a database outage
      was being reported to the chat model as "that app does not exist"
- [x] Tenant test asserts `errors.Is(err, ErrNotFound)` rather than a substring
- [x] `ErrCannotDemoteOwner` — `ChangeRole` was reusing `ErrCannotRemoveOwner`, so a
      role-change endpoint answered "cannot remove owner"
- [x] Reviewer independently confirmed: both renamed org functions' callers all updated;
      the checks sit before every mutation and audit write; `RevokeInvitation` and
      `UpdateNotificationPrefs` ARE inside `OrgContextMW` (not the PR #117 trap); all ten
      resolvers accounted for; `StoreHealth` kept its soft fallback; the request context
      reaches the resolver on both entry points; no module executes GraphQL on a detached context
- [ ] Multi-org caller on `/graphql` — `callerAccountIDs` unions all their orgs' accounts
      rather than asking which org they meant. Correct for authorization, but untested
      against a real multi-org account


## F71 — the rotting cohort test (2026-12-17)

- [x] `TestGetCohorts_JSON` derives its cohort month from today instead of asserting a
      hardcoded `2026-05` inside a `months=6` window
- [x] **`go test ./...` is fully green for the first time this session** — it had been red
      on `main` throughout, which is why every earlier run in this file says "apart from
      the pre-existing F71"

## Atomicity + webhook scoping — F5, F10, F11 (2026-12-17)

- [x] All three tests verified RED before the fix: the webhook test cancelled and churned
      another app's subscription; the org test did not surface the failure; the ledger test
      never called `ReplaceForApp`
- [x] `go test ./...` green across all packages
- [x] `subscriptionForEvent` reuses `FindAllByPartnerAppID`, the same lookup the
      install/uninstall webhook paths already use — no new resolution rule invented
- [x] Upsert SQL and args shared between `Upsert` and `ReplaceForApp`, so the `ON CONFLICT`
      target cannot drift between them again (ADR-048 corrected it once)
- [x] Ledger rebuild's accumulation loop is now pure computation — no writes inside it
- [x] `DeleteByAppID` has no remaining production callers; kept in the interface with a
      comment saying the rebuild must not use it
- [ ] Transactions exercised against a real database — no host. Both new repository methods
      follow `PlanLabelRepository.ReplaceAll`, which is in production, but the SQL is unrun
- [ ] Rollback-on-partial-failure cannot be proven by a mock; the tests assert the service
      contract (all-or-nothing in one call), not Postgres behaviour

### Review round (PR #121, 2026-12-17)

- [x] **Critical caught by review, verified myself:** the F5 fix scoped on `event.AppID`,
      which `handler/webhook.go:89,113,137,161` populates from `X-Shopify-Webhook-Id` — a
      per-delivery UUID — and the generic handler fills from `X-Shopify-API-Version`. It
      matched `apps.partner_app_id` (a `gid://partners/App/...`) never, so it would have
      silently dropped EVERY subscription-update and billing-failure webhook. Strictly
      worse than the bug it fixed
- [x] Rescoped to the webhook's **shop domain**, which the handlers do populate.
      Case-insensitive, trimmed; an absent domain is treated as unscopeable, not as a pass
- [x] **New HTTP-level tests in the handler package**, driving the real handler with the
      headers Shopify sends. Verified: restoring `event.AppID` as the scope makes
      `TestHandleSubscriptionUpdate_AppliesToItsOwnShop` fail with "0 writes, want 1"
- [x] Dependency failures now return `errWebhookLookupFailed` and the handler surfaces it,
      instead of logging "not found" for a connection reset
- [x] Reviewer independently verified clean: the extracted upsert SQL and all 19 args are
      byte-identical to the original; empty-slice behaviour unchanged; `CreateWithOwner`'s
      two INSERTs match their originals column for column; the ledger accumulation loop had
      no write dependency; `DeleteByAppID` has no production callers; no mock made a test vacuous
- [ ] **F74 raised, not fixed:** these endpoints verify no HMAC and identify no app, so the
      shop domain is the only scope available. A GID collision between two apps on the SAME
      shop remains unscoped

## Subscription identity — F3, F77 (2026-12-20)

- [x] **Review before code.** The first proposal — key on `(app_id, shopify_gid)`, no
      migration needed — was rejected by an adversarial review of the plan: Shopify mints a
      new `AppSubscription` GID per plan change, so it would have deleted a live store's row
      on every upgrade and claimed F3 fixed. No code was written against it
- [x] Migration 49 adds `UNIQUE (app_id, myshopify_domain)`; migration 45's
      `UNIQUE (app_id, shopify_gid)` kept
- [x] Upsert re-keyed; `shopify_gid` moved into the SET list; `id` and `created_at` verified
      absent from it
- [x] `ReplaceForApp` upserts then prunes by domain via one `text[]` parameter
- [x] Both shape guards verified red before the change
- [x] Determinism test **rewritten after it passed and proved nothing** — it reused one input
      slice, which `sort.Slice` mutates in place. Permuting the input made it fail at once,
      showing the same transaction set yielding a different base price. Verified red again
      with the tiebreak removed
- [x] `go build ./...`, `gofmt -l .`, `go test ./...` all clean
- [ ] **Nothing ran against a database.** The migration has never been applied, the new SQL
      has never executed, and SID-006..009 cannot be checked without a host
- [ ] The migration's missing dedupe pass is safe **only** because the database is empty.
      If data ever exists before this is applied, it must be preceded by a merge of duplicate
      `(app_id, myshopify_domain)` rows

### Review round (PR #122, 2026-12-20)

- [x] **Critical caught by review, verified myself:** keeping `UNIQUE (app_id, shopify_gid)`
      turned an unhandled conflict into a permanent whole-rebuild abort. Confirmed the
      reachable path — `transaction_repository.go:40,107` had no `myshopify_domain` in the
      SET list, so a renamed shop splits into two groups carrying one GID. Migration 49 now
      drops the constraint, and the transactions upsert updates the domain so a rename
      converges
- [x] **A backfilled migration-table row was fabricated.** I wrote
      `000039_create_app_reviews` from a guess; migration 39 is
      `extend_notification_preferences`, and `app_reviews` is migration 32, already listed.
      Corrected, and 000040's description tightened. The other nine rows were spot-checked
      against the files by the reviewer and are accurate
- [x] Migration 49 now `DROP CONSTRAINT IF EXISTS` before `ADD` — `ALTER TABLE … ADD
      CONSTRAINT` has no `IF NOT EXISTS`, so an interrupted run left version 49 dirty and
      unretryable. Matches migrations 45 and 48
- [x] Down migration documents that restoring the GID constraint fails if duplicates now
      exist — which is exactly what 49 made survivable
- [x] `docs/ER_current.puml`: `shopify_gid` UNIQUE marker removed from `subscriptions`;
      `stable_domain_key` corrected to VARCHAR(255) (migration 35)
- [x] Determinism test seeds its shuffle per run, so a red run is replayable
- [x] Comment corrected: the subscription sort's totality comes from the domain map, not
      from migration 49
- [x] Phantom-id hazard noted at the `ReplaceForApp` call site
- [x] Reviewer independently verified clean: `ON CONFLICT (app_id, myshopify_domain)` is a
      valid inference target and the constraint name is free; case/whitespace does not become
      a hard violation; the prune is correct on empty, duplicate and special-character
      domains; pgx binds `[]string` as a real array; the SET-list diff is exactly two lines;
      the comparator is total for real data; no `Upsert` caller or read-model builder broke
- [ ] **Still nothing ran against a database.** Both constraint changes and the new SQL are
      unexecuted


## Tier 2 derivations — 4 documents (2026-12-20/21)

- [x] Four documents written and committed: `identity-and-keys`, `durability-and-recovery`,
      `sync-truthfulness`, `free-to-paid` (20 / 18 / 16 / 21 steps)
- [x] Each verified by a **different** fresh agent that opened every `file:line`; every review
      found real defects, four for four
- [x] Mechanical form check re-run by the controller on all four after corrections — WANT/need/ADD
      equal and equal to the step count in every case; no markdown inside any slab
- [x] 33 findings filed as F78–F110, each marked in its step with `⚠ FINDING:`
- [x] `MUST_FIX_FINDINGS.md` annotated with where each of its six groups ended up
- [x] `ledger-rebuild.md` given a supersession note naming the five steps and the centrepiece that
      ADR-054 and migrations 48/49 made obsolete
- [x] `README.md` given a reading path, not just an index
- [x] **`TEST_PLAN.md` sampled 2026-12-21: 6 of 20 ✓ rows are true as stated** (seed `20261221`,
      95% CI 15–52%). Nine are covered only in the undeployed Bloc app, four assert half their
      claim, one is unreachable by its own fixture. Filed as F111–F113, with a banner at the head
      of `TEST_PLAN.md`. **Every ✓ in that file is a claim, not evidence** — including the ones
      cited by the derivations and by earlier entries in this file
- [ ] None of the 33 findings is fixed; F102 and F96 are the two to triage first

## Test-plan truthfulness — Tasks 1-4 (2026-12-21)

- [x] **Task 1:** 327 rows relabelled `✓ Bloc`. Prefix→app mapping confirmed *before* the bulk edit
      — 15 rows sampled across five prefixes, every one in `frontend/app/test/`, none in
      `frontend-flutter/test/`, no prefix mixed
- [x] Task 1 **miss caught and corrected the same day**: `FS` (6 rows) was omitted because the
      prefix list came from the audit sample rather than the file's structure. `FR`/`FU` are in the
      Flutter block but carry no ✓, so there was nothing to relabel. Legend records the miss
- [x] Arithmetic closes: 327 Bloc + 266 backend + 4 re-verified = 597
- [x] **Task 2:** red first (`expected charge type USAGE, got RECURRING`), fixture fixed, production
      switch untouched because it was already correct. Three tests: the five real `__typename`
      values, what `default:` does (F76), and that the GID is *not* the discriminator
- [x] RC-001–RC-004 re-verified; RC-004's claimed `AppRefund` typename does not exist anywhere
- [x] **Task 3:** 40 backend rows, seed `20261221003` recorded and the sample printed before
      anything was read. 31 TRUE, 5 PARTIAL, 3 FALSE-no-test, 1 FALSE-unreachable
- [x] Both cluster claims verified independently by the controller: `ErrStatusConflict` appears in
      **zero** test files; `recoverStuckJobs` is called by no test; four chat modules have none
- [x] `go test ./...` green throughout
- [ ] **226 backend rows remain unsampled.** The 62–88% interval is the only measurement; no
      individual row outside the 60 audited has been verified
- [ ] **§11.9 and the periodic recovery path cannot be tested without a DB harness.** That harness
      does not exist and is the blocker behind F115, UPS-002 and LED-012
- [ ] The seven §3.1 OAuth rows are left in place pending a decision (F114)


## Demo mode as a seeded app — Stage A, backend (2026-12-21)

Plan `docs/superpowers/plans/2026-12-21-demo-app-stage-a.md`, amended after review (`693e28b`).

- [x] Plan reviewed before any code was written; **four Critical defects found**, all four
      re-verified by the controller against the code rather than relayed: the rebuild writes one
      snapshot not a series; Task 2 asserted the wrong `ClassifyRisk`; `TrackingEnabled: false`
      does not stop a sync; the enumeration is 11 sites, not 7
- [x] Spec's false justification corrected before implementing — it claimed the product is
      "already honest after Stage A", which is wrong: F17/F18 are client-side and reach paying
      customers
- [x] Task 1: red on all four `SELECT`s and the `INSERT` before the fix
- [x] Task 2: tests red with `undefined: DemoFixture`; fixture then produced 42 transactions →
      8 subscriptions, all four risk states, verified by dumping the rebuild's output
- [x] Task 3 run **before** Task 5, so the exclusion test could not pass for the wrong reason.
      Fabricated values captured while red and quoted in the commit: 215000 / 0.94 / 86 safe,
      112261 / 31 subs, and 125000 / 45 / 0.92
- [x] Task 4: all eight `DemoService` tests red before the service existed. **Both scheduler
      guards mutation-verified** by reverting them — 4 jobs instead of 2, and a summary sent for
      `[DEMO] Sample App`
- [x] Task 5: the enumeration re-run against the tree and reconciled to the plan's table (11
      sites; `metrics.go`'s site moved after Task 3's deletions, so the plan's line number was stale —
      reconciled by re-running the grep rather than by trusting it). All four bug-class tests red first, each
      for its predicted reason
- [x] `go test ./...` green and `gofmt -l` clean before every one of the six commits
- [x] Three findings filed from the work: F118 (divergent `ClassifyRisk`), F119 (the missing
      FK), F120 (`TrackingEnabled` stops only `sync_service`)
- [ ] **Nothing ran against a database.** Migration 000050 is unexecuted, as is every migration
      since 000045. The `ON DELETE CASCADE` that `Disable` depends on is emulated in a mock, so
      a missing cascade in the real schema would not have been caught
- [ ] **Stage A must not be released without Stage B.** The 33 client demo branches, the 14 mock
      files and F17/F18 are untouched, and between the stages a demo app appears in the switcher
      as an ordinary app, marked only by `is_demo` and a `[DEMO] ` name prefix
- [ ] F118 is filed and **not fixed**. The fixture is kept out of the disagreement (its one
      cancelled store is also 180 days past due, so both implementations agree) and a test pins
      that, but the divergence itself is still there
- [ ] The eleven-site enumeration is reconciled by hand, not by a test. A twelfth caller added
      later gets no guard

### Whole-branch review of Stage A (2026-12-21)

- [x] A fresh reviewer read the whole branch; **three Critical findings, all real**, each
      re-verified against the code before acting
- [x] **C1 was mine, in the worst form:** the Revenue API exclusion was a *comment claiming the
      filter*, with the filter absent — and I asserted it in the commit message. The lesson from
      `review-catches-wiring-mistakes` applies one step further back: a comment is not a check,
      and a commit message is not evidence
- [x] The test written for C1 found a **second** unfiltered path (`verifyAppAccess`, F122) that
      the reviewer's `FindByPartnerAccountID` enumeration could not have seen. An enumeration
      keyed on one accessor cannot close a guarantee
- [x] C2 and C3 composed: an unguarded `SyncApp` published demo stores into the read model that
      C1 then served
- [x] C3 was **hidden by my own test** — `DemoAppGIDIsPerAccount` asserted the GID was
      per-account (it was) while the colliding primary key went unchecked, and the mock enforces
      no primary key
- [x] All three fixes plus all three rollback branches mutation-verified by reverting them
- [x] Mock scoping corrected (`ReplaceForApp`, `DeleteByAppID`, `FindByAppIDRange` now filter by
      `app_id`) and `NeverTouchesARealApp` strengthened to actually exercise it
- [ ] **F123 (I2): the live Flutter client swallows the 503 into zeros**, so the backend's
      honesty improvement reaches no user in Stage A. Must not be assumed fixed
- [ ] **F121: `TrackingEnabled` is still unhonoured by `SyncApp`.** Only the `IsDemo` half was
      closed; a developer who switched tracking off can still force a sync

## Tracking guards and migrations — ADR-056 (2026-12-21)

- [x] All three `TrackingEnabled` guards red first; the catch-up one enqueued the paused app
- [x] Sentinels return 409, not 500, and a real enqueue failure now leaves a log line —
      `writeJSONError` does not log, so an outage previously produced no server-side evidence
- [x] `refuseUnsyncableApp` fails **closed** on a nil app. An earlier draft returned nil, which
      would have made the guard stop applying for any repository or cache answering `(nil, nil)`
- [x] Migration guard mutation-verified; its first version **matched its own prose** and
      reported a constraint named "has", so it strips SQL comments now
- [x] Migration 45's `CREATE UNIQUE INDEX` given `IF NOT EXISTS` — the statement my own
      "makes the whole file idempotent" comment was false about
- [x] Migration 50's comment corrected: it said 45 and 48 "still fail", which this change made
      untrue, and migration 44 is credited as the first real precedent
- [x] `go test ./...` green, `gofmt` clean

### Withdrawn, and why — the part worth reading

- [x] **The rebuild-side risk change was reverted after four reviews and a schema check.** It
      moved the rebuild to the authoritative engine on the strength of CLAUDE.md §13. The
      rebuild reads `lastRecurring.SubscriptionStatus`, and `AppSubscriptionSale` carries **no
      status field at all** in the Partner API — so that column is populated only by the demo
      fixture and the change was dead code for every real app
- [x] **The FROZEN gap it claimed to close is still open**, verified by running the entity:
      `ApplyEventStatus("FROZEN")` → `status=FROZEN risk=SAFE`. The fix went into the writer
      that never sees FROZEN and left the one that does
- [x] **"MRR does not move" was wrong.** `CalculateActiveMRR` filters on `RiskState == SAFE`,
      and that is what lands in `daily_metrics_snapshot`. I checked one code path (`IsActive()`
      in the rebuild) and generalised from it
- [x] **Two of its three tests injected an impossible input** — the same defect the commit's own
      test plan boasted of finding in six fixtures, one file over
- [ ] **F118 and F127 remain open**, with F130/F133 recording where the fix belongs:
      `ApplyEventStatus`, as one classifier rather than two
- [ ] **F131:** `ParseSubscriptionStatus` coerces `UNINSTALLED`/`PAUSED`/`DECLINED` to ACTIVE,
      and CLAUDE.md §13's note that they "fall through to the days-past-due path" is wrong
- [ ] **F132:** Shopify exposes `billingInterval` on `AppSubscriptionSale`; we do not request it
      and guess instead, so a single-annual-charge store's MRR is reported 12× too high


## Billing interval from Shopify — ADR-057 (2026-12-21)

- [x] Confirmed against the Partner API schema that `AppSubscriptionSale` exposes
      `billingInterval`, and that `AppPricingInterval` is exactly `ANNUAL | EVERY_30_DAYS`
- [x] All four tests red first; B-003 printed `MRR = 49000, want 4083` — the bug in one line
- [x] Both guards mutation-verified separately: deleting the mapper line, and deleting the
      field from the query text
- [x] The rebuild already preferred the transaction's interval and already mapped both enum
      values — **the field was simply never requested**, so no mapping change was needed
- [x] `detectBillingInterval` kept as the fallback for a charge with genuinely no interval
- [ ] B-002 checks query text, so it cannot confirm Shopify returns the field on 2026-04 —
      only a live call against a real Partner account can, and the host is not rebuilt
- [ ] **An existing store mis-stored as MONTHLY corrects itself on the next rebuild**, which
      moves its MRR with nothing recording the correction. Same shape as the gap noted for
      ADR-056's withdrawn change


## One risk classifier — ADR-058 (2026-12-21)

- [x] Fixed at the layer where status actually arrives, not the one ADR-056 aimed at. The
      failing test named exactly one status: FROZEN, stored SAFE
- [x] **No product decision was needed after all.** `GetLatestSubscriptionStatus` emits five
      values; `DECLINED` is already folded into FROZEN and `PAUSED` is never produced, and the
      mapper's own comments already fix the semantics. The question I was about to ask
      dissolved on reading it
- [x] My own third test caught that copying the engine literally would have been wrong: its
      frozen short-circuit masks a worse timing verdict, so a store frozen 200 days read as
      merely at risk. Fixed in both, with `RiskState.AtLeast` making it expressible
- [x] Engine now delegates; one implementation. Mutation-verified by giving it back its own
      frozen branch — the comparison test caught it immediately
- [x] `UNINSTALLED` enumerated as terminal; it was produced upstream and coerced to ACTIVE
- [x] CLAUDE.md §13 rewritten with a dated correction: it documented the masking form, omitted
      UNINSTALLED, claimed PAUSED falls through to days-past-due (it does not), and said the
      classification is computed "once per sync", which was never true
- [x] `go test ./...` green, `gofmt` clean
- [ ] **This one DOES move real numbers**, unlike ADR-056's withdrawn attempt. Active MRR,
      renewal rate, retention, active-customer counts and the public `isPaidCurrentCycle` all
      filter on `RiskState == SAFE`, so a FROZEN or UNINSTALLED store leaving SAFE changes them.
      That is the point — they were counting failed payments as healthy revenue — but it is a
      visible change on the next sync
- [x] **Three review findings fixed in-branch.** PENDING was still masking — the identical
      bug this change removes from FROZEN, two lines below it, unasserted (deleting the branch
      left the suite green) and reachable via a reinstall over an old subscription. The
      nightly catch-up undoes the whole fix every night, which is **not** closed here — see
      below. And a FROZEN **event** was
      never driven through a real producer by any test — the join was proved for UNINSTALLED
      only, by a pre-existing test
- [x] **"One implementation" was false and is narrowed.** `webhook_service.go` holds three
      more policies, one mapping FROZEN to TWO_CYCLES_MISSED — and that divergence was
      **already documented** in `docs/developer/14-webhook-integration.md` before this ADR
      claimed there was one. Writing an authoritative claim over a known, written-down
      contradiction is the same defect §13 was just corrected for
- [ ] **F134 is open, and my attempted fix was reverted.** Enqueueing `status_sync` flat
      alongside the other two does not work: the lock is keyed on `(app_id, sync_type)`, so
      it runs concurrently with `transaction_sync` and the revert becomes intermittent rather
      than reliable — worse, not better. `full_sync` uses waves for exactly this reason.
      Enqueueing a catch-up `full_sync` would order correctly but drops the lookback, so
      every app would re-fetch its full history nightly. **Corrections therefore hold only
      until the next 03:00 UTC.** Third guess avoided deliberately; the fix gets its own change
- [ ] **F137: the doc surface was not brought along.** Three documents claim authority over
      this rule and disagree; `docs/developer/07-risk-engine.md` teaches the fixed 200-day
      FROZEN bug as intended behaviour; the published API docs give consumers a days-only
      rule that cannot reproduce it. ~30 files outside the backend mention the states
- [ ] **No audit trail.** Nothing records a per-store risk-state correction, so the movement
      above has no explanation attached to it
- [ ] The open half of **F131**: an unknown status parses to ACTIVE and is reported healthy


## Catch-up ordering — ADR-059 (2026-12-21)

- [x] Caught my own previous fix before dispatching reviewers on it: enqueueing `status_sync`
      flat makes the revert intermittent, because the lock is per `(app_id, sync_type)`.
      `full_sync_processor`'s Wave 2 comment explains exactly this, one file from where I was
      editing, and I read it after writing the fix rather than before
- [x] Rejected reimplementing wave ordering in the scheduler — `full_sync_processor` already
      has parent/child jobs, completion tracking, progress and failure handling
- [x] Both halves mutation-verified: reverting the catch-up to a flat job, and dropping the
      lookback propagation
- [x] Checked the cost before choosing: a nightly `full_sync` adds `review_sync` (capped at
      two pages) and `store_sync` (new domains only). Small, but it scales with app count
- [x] Bonus confirmed in the code, not assumed: Wave 3 writes the snapshot after status
      reconciliation, which the flat catch-up never did — so the nightly dashboard now agrees
      with the risk pages (RISK-1)
- [ ] **Neither test runs real workers.** The ordering rests on `full_sync`'s wave structure
      and its existing tests; nothing asserts that a `status_sync` correction survives a
      concurrent `transaction_sync`, which is the exact failure the reverted fix would have
      produced. That needs a worker-pool harness


## Full-sync wait deadline — ADR-060 (2026-12-21)

- [x] Test red first, and red for the *right* reason: mutating the deadline out produced
      "the parent only stopped because the test context expired — there is no deadline" after
      the full 10 seconds. The first mutation attempt (deleting the branch) only produced a
      compile error, which proves nothing — re-run by extending the deadline instead
- [x] The test's context is deliberately 60× the injected deadline, and it fails if the
      context is what ended the wait. Otherwise it would pass with no deadline at all
- [x] Two silent error paths now log: `FindByParentJobID` (was a bare `continue`, so a
      sustained DB fault polled forever emitting nothing) and `IsCancelled` (whose error read
      as "not cancelled", so a cancelled parent kept waiting)
- [x] Timeout is 2h, not minutes: `status_sync` makes one Partner API call per subscription
      against a 4 req/s per-org limit, so tens of minutes is legitimate for a large app. A
      stuck-detector, not a performance budget
- [ ] **F140 stays open.** The reachable never-terminal child is untouched — `MarkStarted`
      failing leaves the row `pending` and absent from Redis with no `MarkFailed` and no
      re-enqueue — and `reEnqueueWithBackoff` is still uncapped
- [ ] **A two-hour wedge is still a wedge.** This converts "blocked until restart" into
      "blocked two hours, then a failed job", which is the right trade for a nightly, but with
      no alerting the job can fail every night and nothing escalates

---

## F74/F147 — webhook app identity (2026-12-24)

Plan: `docs/superpowers/plans/2026-12-24-webhook-app-identity.md`

- [x] `go build ./...`, `go vet ./internal/... ./cmd/...`, `gofmt -l`
- [x] `golangci-lint run --no-config --default=none --enable=unused ./...` — 0 issues
- [x] `go test -count=1 ./internal/...` — gated on exit code, not on grep output
- [x] OpenAPI parses; redocly lint unchanged from main (8 errors / 5 warnings, all
      pre-existing in the schema components and untouched here)
- [x] `ruby -c` on both changed mock-shopify-api files
- [x] Mutations, each failing for its stated reason:
  - zeroed token buffer → `token collision after 2 mints`
  - plaintext stored as the hash → `hash == plaintext`
  - `HashWebhookToken("")` returning a real hash → the empty-token assertion
  - default `on` → `A missing env var must not mount an ingress route`
  - accept any env value → 8 fail-closed cases trip
  - 401 *and* call the handler → `the handler RAN for an unknown token`
  - remove log redaction → the test prints the leaked token
  - look up plaintext not hash → `passed the PLAINTEXT token to the repository`
- [x] Pre-existing guard `TestAppRepositoryScanOrderMatchesTheColumnList` caught a real
      column/scan mismatch introduced by this change — fixed, and the guard's own list
      extended

**Not done, deliberately:** `appGIDFromWebhook` still returns `""`, so install/uninstall
stay inert. Waking them is a separate PR — `ProcessAppUninstalled` soft-deletes
subscriptions and fires churn alerts and has never executed.

**Process note:** I committed once with a failing test because the verification command was
chained with `&&` after a `grep` that succeeded on finding failure output. Amended. Later
sweeps gate on `go test ... >/dev/null && echo PASS || ...` so the exit code decides.

---

## ADR-064 — audit evidence (2026-12-24)

Plan: `docs/superpowers/plans/2026-12-24-audit-evidence.md` (third draft; two withdrawn)

- [x] `go build ./...`, `go vet ./internal/... ./cmd/...`, `gofmt -l` — clean
- [x] `golangci-lint run --no-config --default=none --enable=unused ./...` — 0 issues
- [x] `go test -count=1 ./internal/...` — gated on exit code
- [x] Derivation citation check — every `file:line` resolves and is in range
- [x] Mutations, each failing for its stated reason:
  - actor dropped from the `ResetAppData` call → the handler test names it
  - deletion allowed without an identified actor → caught
  - audit route moved outside the `/admin` group → caught
  - failed audit read returns an empty list → caught
  - limit cap removed → caught
  - one `_ =` audit discard restored → the discovering guard names the line
  - the helper swallows the error → the behavioural test names it
  - the log omits the action name → caught
  - `LogSyncFailed` reverted to the raw error → the **call-site** test names it
  - Shopify-token redaction pattern removed → caught (after a test case was added for it)
- [ ] `errcheck` — **not run; not installed.** It is the linter that would have flagged the 11
      discards, and `--enable=unused` does not. Worth installing.

**Stated rather than tested:** the audit row's contents and its atomicity with the deletes.
No DB harness exists; the note lives in `admin_repository.go` where the next reader is.

**Two gaps found by mutating this work's own tests**, both fixed: the redaction unit tests
did not cover the call site, and one redaction pattern was unprovable because another
subsumed every case written.

### Final review found three more, all mine, all fixed

- **`TestAuditRouteIsInsideTheAdminGate` was vacuous**, and this row previously called it
  mutation-verified. It asserted `strings.Contains(group, "cfg.AdminMW")` over text that
  *begins* with `if cfg.AdminHandler != nil && cfg.AuthMW != nil && cfg.AdminMW != nil {` —
  so the condition line satisfied it. Deleting `r.Use(cfg.AdminMW)`, which removes the
  platform-admin gate from the whole `/admin` group including `ResetAppData`, passed. Now
  asserts the `r.Use(...)` calls, and all three mutations are confirmed to fail.
- **`RedactErrorForAudit` leaked five realistic shapes**, proved by running them: `\b` never
  matches before an underscore so every snake_case key (`client_secret=`, `refresh_token=`)
  passed through, and the value class excluded `"` so no JSON-embedded credential matched —
  which is the likeliest shape, an HTTP client error wrapping a response body. Also missed
  `Basic` auth and connection-string passwords.
- **And it over-redacted**: `fmt.Errorf("refresh token: %w", err)` — ordinary Go wrapping —
  became `refresh token=[redacted] deadline exceeded`, losing a word and falsely implying a
  credential. `:` now only counts as assignment when quoted (JSON) or on an `X-` header.

Also corrected: a comment justifying `FindPage`'s tiebreak by claiming `ResetAppData` writes
several rows per transaction (it writes one), and seven stale `file:line` citations in the
derivation that Task 5's citation check should have caught.

## 2026-12-24 — Audit the platform-admin surface (ADR-065)

Plan: `docs/superpowers/plans/2026-12-24-audit-the-admin-surface.md`

- [x] Every exported `AdminHandler` HTTP handler audits or is exempt with a reason
      (`TestEveryAdminHandlerAudits`, AST-based, discovers by signature).
- [x] A failed audit write fails `RebuildReadModel` and both platform-wide triggers (500).
- [x] No auditor configured → 503; no resolvable actor → 401. Neither runs the action.
- [x] A failed audit write does **not** fail `ListUsers`/`ListBilling`/`ListSyncJobs`/
      `OnboardingFunnel`.
- [x] No personal data from a result set reaches `details` — mutation-verified by putting the
      user list into `details`. **The first version of this test passed under that mutation**
      (`json.Marshal` over unexported struct fields produced `[{}]`); corrected to `%+v`.
- [x] The coverage guard goes red when an audit call is **commented out**, not only deleted.
- [x] Nothing names a rejected token a failed login.
- [x] `LogSync` is pinned: asynchronous or error-swallowing mutations both fail.
- [x] `go build ./...`, `go vet ./...`, `gofmt -l`, `go test -count=1 ./internal/...` clean.

## 2026-12-25 — Currency display: whole-branch fix wave

Plan: `docs/superpowers/plans/2026-12-25-currency-display.md`
Ledger: `.superpowers/sdd/2026-12-25-currency-display/progress.md`

- [x] **C1** `/metrics` emits `currency` unconditionally — mutation: restoring `omitempty`
      fails `TestGetMetricsByPeriod_UnknownCurrencyStillReportsTheKey`; moving the assignment
      back inside `if displayCurrency != ""` fails three more.
- [x] The key is present even when the value is `""`. An absent key and an empty one are
      different contracts and the client must be able to tell.
- [x] `entity.MetricsSummary.Currency` comes from the **latest** snapshot — mutation: taking
      `snapshots[0]` fails; the two fixture rows disagree on currency.
- [x] Both metrics handlers read the snapshot's currency, not the subscriptions — mutation:
      reverting either to `reportCurrencyFromSubs` fails, the fixtures making the two
      disagree. **The `GetLatestMetrics` mutation PASSED on first run** — every existing
      fixture left `MetricsSummary.Currency` empty, so the fallback answered and nothing could
      separate the two sources. Three tests added; the mutation now fails.
- [x] The pre-000057 fallback to subscriptions is itself pinned — mutation: deleting it fails
      five tests.
- [x] **C2** every offered display currency is reachable from every settlement currency, in
      that direction (`Converter` has no inversion).
- [x] Nothing is synced that no display currency can consume — the half that caught `USD/EUR`.
- [x] The Flutter dropdown is parsed from source and must match — mutation in **both**
      directions (add EUR to Dart; drop INR from Go) fails it.
- [x] The scheduler walks the derived set, not a constant that happens to match — mutation:
      reinstating the old literal list fails six scheduler tests.
- [x] The HTTP accept-list derives from the same definition — mutation: hardcoding it to USD
      fails ten tests.
- [x] **C3** the forecast formats with its OWN currency — mutation: `dp.currency` fails.
- [x] Both unconverted cards mark themselves native, and only while a conversion is active —
      mutations: dropping the note, dropping either title marker, and making
      `isCurrencyConverted` always true all fail.
- [x] The forecast and trend endpoints report native currency and ignore `display_currency` —
      asserted by requesting with and without it in the same test.
- [x] **I3** the earnings DATE is `TransactionDate` — mutations: reverting to `CreatedAt`,
      inverting the fallback precedence, removing the fallback, and flipping the sort all fail.
- [x] The fixture's four dates make the two rows order one way by `CreatedAt` and the other by
      `TransactionDate`, so the test separates the displayed value from the sort key.
- [x] No mutation that merely broke the build was counted. The one that did (`_ = nativeCurrency`
      needed to keep it compiling) was re-run in a compiling form.
- [x] `gofmt -l`, `go build ./...`, `go vet ./...`, `go test ./... -count=1`,
      `flutter analyze`, `flutter test` all clean.

## Plan: Multi-instance phase 1 — Task 10 (stale docs + mutual-exclusion derivation)
**Date:** 2026-12-25

- [x] Partner API effective rate limit is 3 req/s — verified `main.go:246` calls
      `external.WithRequestsPerSecond(cfg.Shopify.RateLimitRPS)` unconditionally and
      `config.go:175` defaults `RateLimitRPS` to `3.0`, overriding the `4` struct default in
      `shopify_partner_client.go:48`.
- [x] Ledger rebuild is one transaction — `ReplaceForApp`
      (`subscription_repository.go:114-140`) opens a `tx`, upserts each subscription, then
      deletes departed rows, all before `tx.Commit`.
- [x] `sync-pipeline.md` ⑰ — `RecoverOnStartup` is lease-gated: `withSweepLease` wraps it
      (`recovery.go:111-114`, `:44-78`).
- [x] `sync-pipeline.md` ⑲ — the pending-jobs pass checks `queuedJobIDs` membership before
      re-enqueueing (`recovery.go:318-322`, `:338-340`), on top of the pre-existing
      no-ForceReleaseLock behavior.
- [x] `sync-pipeline.md` ⑳ — the dead-worker release goes through `releaseIfDead` →
      `ReleaseLockIfJobDead` (`recovery.go:492-521`, `lock.go:125-177`), not a bare
      `HasHeartbeat`-then-unconditional-release.
      (Corrected 2026-12-25: `ReleaseLockIfNoHeartbeat` was renamed `ReleaseLockIfJobDead`
      with named results `(jobDead bool, err error)` and gained an ownership check against
      `job.WorkerID` — the citations above point at the current function and its current
      call site, not the pre-rename ones.)
- [x] `shopify-webhook-ingress.md` ④ — `ClaimDelivery` exists
      (`processed_webhook_repository.go:22-33`) and Razorpay is wired (`billing.go:133`);
      all five Shopify handlers (`webhook.go:61,92,117,142,167`) still never call it.
- [x] `recovery_lease_test.go:85,112` comments no longer name the retired
      `periodicSweepLease`/`pendingSweepLease` constants.
- [x] Citation diff (derivations skill) run on every edited derivation after every round —
      zero `file:line` references lost, both rounds.
- [x] `go build ./...`, `go vet ./...`, `go test ./...` (full suite) clean after both rounds —
      Go changes were comment-only (one processor comment, one test file's comments).

**Round 2 — fresh-reader review findings, each independently re-verified against the code
before being folded into `mutual-exclusion.md` as dated corrections:**

- [x] D3: `grep -c 'lockManager\|LockManager\|AcquireLock' sync_service.go` returns `0`;
      `main.go:355-356` wires `SyncHandler` unconditionally, outside the `if !cfg.Queue.Enabled`
      block at `:360-370`; `backend/internal/interfaces/http/router/router.go:577` mounts
      `POST /sync/{appID}` to it; (Corrected 2026-12-25: the line numbers pointed at an
      unrelated constructor argument and block; and the bare filename citation used before was
      ambiguous — a second `router.go` exists under `internal/revenue_api/`.)
      `sync_scheduler.go:48` is the project's own "SyncService has no mutual exclusion"
      refusal; `demo_service.go:160` is a fourth unlocked `RebuildFromTransactions` caller.
      (Corrected 2026-12-25: `:144` is a blank `//` line in the explanatory comment above the
      call, not the call itself, and the code's own comment and `future.md` count it as the
      *fourth* such caller — `SyncService`'s two HTTP-reachable methods plus the scheduler
      are the other three — not the second.)
- [x] D1: `worker.go:265` **was** `hasHB, _ := wp.lockManager.HasHeartbeat(...)` — error
      discarded; `releaseIfDead` (`recovery.go:492-521`) checks the identical error and
      declines (`err != nil → return false`) — opposite policies confirmed by reading both
      call sites side by side. (Corrected in review round 2: an earlier version of this line
      cited `recovery.go:319-322`, which is `recoverStuckJobsImpl`'s own pre-check, not
      `releaseIfDead` — right behavior, wrong function.) **Corrected again 2026-12-25: this
      described the pre-fix state.** The phase-1 whole-branch fix wave closed the discard —
      `worker.go:265` is now a comment, the call moved to `worker.go:272`, and it now checks
      its error and logs + assumes-alive on failure, the same policy `releaseIfDead` already
      used. Pinned by `TestWorkerSteal_HasHeartbeatErrorDoesNotSteal`. The two liveness checks
      no longer have opposite policies on THIS question — D2 below is the mismatch that is
      still open.
- [x] D2: `worker.go:261-264` reads the holder, then `FindActiveByAppIDAndType`, then that
      row's heartbeat, with no check that the row belongs to the holder — same grain mismatch
      as the `ReleaseLockIfJobDead` residual (fixed there; this path was not), confirmed by
      reading both call sites. (Corrected 2026-12-25: `ReleaseLockIfNoHeartbeat` was renamed
      `ReleaseLockIfJobDead` and the sweep-side mismatch this line refers to was fixed by that
      rename's ownership check — the steal-path mismatch named here is still open, see
      `future.md`'s "steal path has the same grain mismatch" entry.)
- [x] D4: `recoverStuckJobsImpl` (`recovery.go:410`) only examines a job once
      `time.Since(*job.StartedAt) > lockTTL` (`:432`) — confirmed the periodic sweep has no
      earlier trigger; `future.md`'s "Faster periodic recovery" entry (line 61) already parks
      the fix. (Corrected 2026-12-25: line numbers moved — `recoverStuckJobsImpl` is at `:410`
      and its lockTTL check at `:432`, not `:319`, after the ADR-074 startup-retry code was
      added earlier in the file.)
- [x] D5: `recoverOrphanedPending` (the leased wrapper, `recovery.go:590`) has no caller outside
      its own tests — `recoverStuckJobsImpl` calls `recoverOrphanedPendingImpl` directly
      (`recovery.go:415`); confirmed via commit `178b3ee`'s message and a grep for callers.
      (Corrected 2026-12-25: line numbers moved from `:460`/`:298-302`.)
- [x] D6: `recoveryGracePeriod` (`recovery.go:17`) is read only inside `recoverStuckJobsImpl`
      (`:427`) — confirmed `RecoverOnStartup` and `ReleaseLockIfJobDead` have no grace logic.
      (Corrected 2026-12-25: the check moved to `:427`, and the function this item is
      distinguishing from is `ReleaseLockIfJobDead`, not `ReleaseLockIfNoHeartbeat`.)
- [x] D7: confirmed `ReleaseSweepLease` is a compare-and-delete with no fencing — a sweep that
      outlives `sweepLeaseTTL` (5m) has nothing telling it the lease is gone.
- [x] D8: confirmed via commit `2ef38bd` and `worker.go:22-43,:98-108` — `workerIDsFor` prefixes
      `instanceID()` onto every worker id; this did not exist before this plan.
- [x] D9: confirmed all seven processors (`event_, full_sync_, review_, transaction_,
      snapshot_, status_, store_processor.go`) call `LockManager.CheckCancelled` directly — the
      original CONSUMER line's "no processor talks to LockManager directly" was false.
      (Corrected 2026-12-25: the processors call `CheckCancelled`, the logging wrapper around
      `IsCancelled`, not `IsCancelled` itself — the point this item makes, that they talk to
      `LockManager` directly rather than through some other layer, still holds either way, but
      the method name was wrong.)
- [x] Citation diff re-run against the round-1 committed version of `mutual-exclusion.md` —
      zero references lost.

## Multi-instance phase 2, task 3 — role gating + async admin triggers (2026-12-25)

- [x] Every background subsystem's start call sits inside a role predicate —
      `TestEverySubsystemIsGatedOnRole` discovers eight (`recoveryService`,
      `regularWorkerPool`, `fullSyncWorkerPool`, `dailyCatchupScheduler`,
      `notificationScheduler`, `fxRateScheduler`, `auditRetentionScheduler`,
      `adminTriggerConsumer`) and `t.Fatalf`s when a subject is not found.
- [x] Mutation: deleting the `role.RunsWorkers()` gate names recovery and both pools;
      keying the FX scheduler on `RunsWorkers` names it; replacing the catch-up gate with
      `true` names it. Each mutation compiled.
- [x] Non-`api` roles keep an HTTP listener — `router.NewHealthOnly` serves `/health` and
      404s everything else; `TestEveryRoleHasAListener` fails if any role serves neither.
      `RoleWorker.ServesOnlyHealth()` was false (with `ServesHTTP()` also false) and is
      now true: the worker role had no listener at all, which under compose's
      `wget http://localhost:8080/health` + `restart: unless-stopped` is a permanent
      restart loop.
- [x] `ROLE=all` unchanged — `TestRoleAllStartsEverySubsystemAnyOtherRoleStarts` asserts
      the relation (all ⊇ api ∪ worker ∪ scheduler) rather than restating the table.
- [x] Admin triggers return 202 with a job id and never call a scheduler in-process;
      mutation (handler stops publishing / returns 200) fails the 202 test.
- [x] A trigger published with no consumer running does not block the request, and the
      queue is capped; mutation (LTRIM removed) fails the bound test.
- [x] The trigger still audits: removing `auditOrRefuse` from `publishTrigger` is caught
      by `TestEveryAdminHandlerAudits` naming both trigger handlers.
- [x] `go test ./...` green from `backend/` before each commit; `go build`/`go vet` clean.

### Review round 1 (2026-12-25)

- [x] **The role gate is asserted by SHAPE, not by presence.** The first guard collected
      selector paths and checked `role.<Predicate>` was among them, so
      `if !role.RunsSchedulers()`, `|| true` and `|| db != nil` all passed it — the
      inverted form runs the FX fetch loop on every api instance and on no scheduler.
      `requireRoleGate` now demands a conjunction with exactly one bare
      `role.Predicate()` conjunct, rejects any `||`, and rejects a second mention.
      Mutations: inversion (fx and health-only), `|| true`, `|| db != nil` and
      `&& !role.P()` all fail; the legitimate `&& db != nil && x != nil` shape still
      passes. This is the third guard on this project to have verified presence instead
      of shape.
- [x] **Role and predicate lists are derived from source.** `allRoles()` is the single
      enumeration (consumed by `parseRole`), `TestAllRolesCoversEveryDeclaredRole` parses
      the `const` block to catch a role missing from it, and the predicates are discovered
      from `roles.go` and called by reflection. Mutation: a fifth role with both HTTP
      predicates false is named by `TestEveryRoleHasAListener` when listed and by the
      coverage guard when not; a new predicate true for worker and false for all is named.
      The in-test comment claiming this coverage before it existed was corrected.
- [x] **No admin trigger is ever dropped.** Enqueue is one Lua script that pushes only
      below the cap; over-cap is refused (`ErrAdminTriggerQueueFull` → 503) and logged at
      Error with kind, job id and depth. Mutations: a script that never refuses, the old
      `LPUSH`+`LTRIM`, an `RPOP`-then-push, and mapping queue-full to 502 all fail —
      `TestPublishAdminTrigger_NeverDiscardsTheNextTriggerToRun` is separate from the
      refusal test so the tail assertion is not shadowed by it.
- [x] **A publish failure is recorded, not just logged.** Mutation: removing
      `recordTriggerFailure` leaves one audit row and fails the test.
- [x] `roles.go` no longer claims `ServesOnlyHealth` is the exact complement of
      `ServesHTTP` (false for an unparsed `Role`); it states the invariant it actually
      has and names `parseRole` as what keeps an unparsed Role out of `run()`.

## Multi-instance phase 2, task 4 — one active scheduler (2026-12-25)

- [x] **Renewal is independent of the work interval.** A 24h scheduler with a 400ms lease
      TTL keeps its lease while miniredis is fast-forwarded 1.2s (3× the TTL) with no work
      tick at all. Asserted against Redis — a standby's `AcquireSweepLease` must still
      decline — not only against the local `HoldsLease()` flag, which a one-shot set would
      leave true forever. Mutation: `renewInterval = workInterval` (the original spec's
      rule) → "the lease was not renewed: a standby acquired it".
- [x] **A pass aborts when the lease is lost mid-way.** `daily_catchup`'s sweep stops at
      3 of 7 apps; the notification pass stops at 2 of 5 users. Mutations: dropping the
      per-app check → 7 of 7; dropping both checks → 7 of 7; dropping the notification
      check → 5 of 5.
- [x] **Negative control for the gate.** An unleased pass (nil gate) and a pass whose gate
      holds throughout both cover all 7 apps / all 5 users. A gate tightened until it
      rejects everything would fail this.
- [x] **A standby runs promptly after failover, pinned against the lease TTL** (not the
      24h work interval). Mutations: no immediate run on acquiring → "the standby never
      ran after failover"; `Stop()` skipping the release → same.
- [x] **Ungraceful failover.** A holder that dies without releasing: the standby takes
      over once the key expires, and not before. (Separate test — miniredis expires keys
      only on `FastForward`, so the graceful test is driven entirely by `Stop`'s release.)
- [x] **A standby never runs work on its own ticker.** 20ms work interval, 2s TTL: the
      standby runs 0 passes while the holder runs ≥2 over the same window. Mutation:
      removing **both** held-checks (the `workLoop` ticker gate and `runPass`'s own) → "the
      standby ran the job 20 times". This mutation SURVIVED the first round — the failover
      test's 24h interval means its ticker never fires — and the test was added for it.
      **Reclassified in review:** removing either check ALONE leaves the whole suite green.
      They are equivalent mutants while `runNow` has exactly one producer (a successful
      acquire), so there is no live defect — but **a refactor that deletes only `runPass`'s
      check is currently undetectable**, and the earlier wording ("drop the work-loop gate
      → FAIL") claimed a per-site guarantee the tests do not provide. Both checks are kept
      deliberately; the reason is in the comment on `runPass`.
- [x] **`Stop()` is safe on a scheduler that was never started**, for all five, and safe
      twice. The leased path never calls their `Start`, and the drain has no timeout, so
      the failure mode here is a panic or a hang to SIGKILL rather than a wrong value.
      Mutations: reverting `AuditRetentionScheduler.Stop`'s guard → `panic: close of closed
      channel`; reverting `NotificationScheduler`'s → "Stop() blocked ... hangs to SIGKILL".
- [x] **The lease's limit is written down, not implied.** ADR-076 originally presented the
      lease as closing the N-copies hazard for `notification`; it closes the concurrent case
      only. The handover case — a rolled deployment re-sending an hour, because a new holder
      starts at `lastCheckedHour == -1` and runs immediately — is corrected in ADR-076 and
      in `AllLeaseNeeds()`'s `Why`, and parked in `future.md` pointing at task 5's
      `sent_notifications` as the closer. Not fixed here: task 5 owns that table.
- [x] **`future.md` no longer carries two entries for the catch-up watermark race.** The
      duplicate was written because a case-sensitive grep for `catchup` missed the existing
      heading's `DailyCatchupScheduler`; merged into the original (ADR-071), keeping the
      lease-handover nuance and its note that `DuplicateActiveJobError` absorbs the
      duplicate downstream. The false "searching `future.md` returns nothing" claim is
      removed from `future.md`, `DECISIONS.md`, `lease.go` and `task-4-report.md`.
- [x] **A refused renewal makes the holder stand down**; its work stops, not just its
      flag. Mutation: not clearing `held` → "timed out waiting for the old holder to
      notice". Also survived the first round; test added.
- [x] **An errored renewal does NOT.** Five renewal intervals of `connection refused`
      leave the lease held. Mutation: treating the error as a loss → "a Redis blip now
      stops the nightly jobs". Negative control in the same test: a *refusal* through the
      same fake must still stand the holder down.
- [x] **`RenewSweepLease` is compare-and-PEXPIRE.** Mutations: dropping the holder
      comparison → a non-owner renews; returning 1 without `PEXPIRE` → the TTL is not
      extended and another holder acquires.
- [x] **No scheduler starts outside its lease.** Mutation: adding a bare
      `notificationScheduler.Start(ctx)` beside the leased start → named by
      `TestNoSchedulerStartsOutsideItsLease`. **And the lease did not replace the role
      gate:** mutation `if role.RunsSchedulers()` → `if true` on the fx-rate start →
      `TestEverySubsystemIsGatedOnRole/fxRateScheduler` fails.
- [x] **Lease names.** The guard asks what would be *invalid*, not whether two rows
      repeat: two schedulers sharing a name exclude **each other** (one silently never
      runs), and a `LeaseName*` constant missing from `AllLeaseNeeds()` is a scheduler
      wrapped with no recorded reason. Constants are discovered from the source.
- [x] `go test ./...` green; `go vet ./...` clean; `gofmt -l .` empty.

## Task 6: Migrations as a one-shot job (multi-instance phase 2) — 2026-12-26

- [x] **Compose guard discovers app services by property, not by name.** `composeService.Build`
      (non-nil for a `build:` service) separates api/worker/scheduler-to-be from
      postgres/redis (`image:`), so a role service Task 7 adds is covered automatically.
      Mutation: dropped `api`'s `depends_on: migrate` → `TestEveryAppServiceWaitsForMigrate`
      names "api" and fails; `TestRedisPersistsWithAOF` (negative control, unrelated service)
      stayed green. Second mutation: changed the condition to `service_started` → same test
      fails, naming the wrong condition; reverted. `git status --porcelain` clean after both.
- [x] **`--migrate-only` runs `Up()`, logs the resulting schema version, and exits**, in a
      function separate from `run()` (`cmd/server/migrate_only.go`) so the existing AST guard
      `TestMigrationFailureAbortsBootRatherThanWarning` (which assumes exactly one call to
      `migrator.Up()` inside `run()`) is untouched — both guards still pass.
- [x] **Lock-wait log line sits before `Up()` runs**, naming `pg_advisory_lock` and the
      indefinite wait, in `runMigrateOnly`.
- [x] **The in-process `VerifyVersion` check in `run()` is unchanged** — not removed, not
      weakened. `run()` still also calls `migrator.Up()` itself on normal boot (unchanged from
      before this task); see task-6-report.md for why that is a deliberate, documented
      deviation from a literal "one-shot" reading of the brief, not an oversight.
- [x] `TestRequireSchedulerOwnsSync` now iterates `allRoles()` instead of a 3-entry literal
      that omitted `RoleWorker`; same pass/fail semantics, now role-count-proof.
- [x] `go build ./...`, `go vet ./...`, `go test ./...` green (1298 passing subtests).

## Task 7: Compose for N, and the connection budget (multi-instance phase 2) — 2026-12-26

- [x] **`worker`/`scheduler` compose services added** — no task in the plan added them, so
      the role split had no way to run; ruled in-scope per the task-7 brief. Both reuse
      `api`'s built image via `image:` alone, `depends_on` postgres/redis (`service_healthy`)
      and `migrate` (`service_completed_successfully`), `ROLE`, `restart: unless-stopped`,
      `stop_grace_period`, `mem_limit`, `networks`.
- [x] **No compose service declares `container_name`** (blocks `--scale`). Guard
      `TestNoComposeServiceDeclaresContainerName` discovers every service rather than
      naming the four that had it. Mutation: reintroduced `container_name` on `worker` →
      fails, naming `worker` and the exact service. Reverted.
- [x] **`postgres`/`redis` renamed to `ledgerguard-db`/`ledgerguard-redis` (service key, not
      just container name)** — the shared `checkoutmate_default` network already has
      services literally named `postgres`/`redis`; plain service-name DNS would have routed
      LedgerGuard's api/worker/scheduler at checkoutmate's own datastores. Every existing
      `DB_HOST`/`REDIS_ADDR`/`depends_on` reference already used the `ledgerguard-db`/
      `ledgerguard-redis` string (previously the `container_name`), so nothing else changed.
      `TestRedisPersistsWithAOF` updated to look up the renamed service key.
- [x] **`DB_MAX_CONNS`/`DB_MIN_CONNS` configurable** (`postgres.go`, `config.go`; defaults
      25/5 unchanged for `ROLE=all`), set on every role service. Guard
      `TestEveryRoleServiceSetsConnectionBudget` discovers role services via `ROLE` in
      `environment` (not `discoverAppServices`, which would wrongly include `migrate`).
      Mutation: dropped `DB_MAX_CONNS` from `worker` → fails, naming `worker`. Reverted.
- [x] **Connection-budget arithmetic stated as a compose comment**: Postgres 16 default
      `max_connections` = 100 (not set in this compose's postgres service);
      `superuser_reserved_connections` default 3 unavailable to app pools → 97 available.
      Planned replicas api x2/worker x2/scheduler x1 at `DB_MAX_CONNS` 15/10/5 = 55, + 1 for
      migrate's transient connection = 56; headroom 41.
- [x] **`QUEUE_OWNS_SYNC: "true"` on all three role services** (hard requirement carried
      from Task 5b). Guard `TestEveryRoleServiceOwnsSync`. Mutation: dropped
      `QUEUE_OWNS_SYNC` from `scheduler` → fails, naming `scheduler` exactly. Reverted.
- [x] `docker compose -f deploy/cohost/docker-compose.cohost.yml config` parses (exit 0;
      only "variable not set, defaulting to blank" warnings for secrets not exported
      locally). `up`/`build`/`pull` deliberately never run — shared production host.
- [x] All three mutations reverted; `git status --porcelain` clean before commit.
- [x] `go build ./...`, `go vet ./...`, `go test ./...` green (1636 passing subtests, 0
      failures).

## Task 5: `sent_notifications` dedupe (multi-instance phase 2) — 2026-12-26

- [x] **Migration `000062_create_sent_notifications`** — `PRIMARY KEY (user_id, app_id,
      sent_date, hour, kind)`, hour-grained (matches `RunForHour(hour)`, the scheduler's own
      unit of work), not day-grained. `idx_sent_notifications_sent_at` backs the retention
      pruner only.
- [x] **`ExpectedSchemaVersion` bumped to 62 in the same commit** as the migration;
      `TestExpectedSchemaVersionMatchesTheMigrationsOnDisk` green.
- [x] **SQL-shape guard (Step 2)** — `TestClaimSendUsesOnConflictDoNothing`,
      `TestReleaseSendDeletesByFullKey`, `TestDeleteOlderThanDeletesFromSentNotificationsBySentAt`
      in `sent_notification_repository_test.go`, same `readRepoSource`/`funcBody` pattern as
      `processed_webhook_repository_test.go` — no DB harness exists in this package.
- [x] **Behavioural dedupe test over a fake (Step 3)** —
      `TestNotificationService_SendDailySummary_DedupesSameKey` asserts on
      `pushProvider.sentNotifications` (the actual delivery count: 1, not 2), explicitly NOT
      on the fake claimer's own `claimCalls`/`releaseCalls` bookkeeping — the past bug this
      rule exists to prevent measured the claim mechanism instead of its effect.
      `TestNotificationService_SendDailySummary_DifferentHourSendsAgain` is the negative
      control: two different hours for the same user/app/date must both deliver (2, not 1).
- [x] **Claim-before-send, release-only-on-total-failure (Step 4)** —
      `TestNotificationService_SendDailySummary_ReleasesClaimOnTotalFailure` proves the claim
      is released when neither Slack nor any push succeeded, by re-claiming the identical key
      afterwards with a working push provider and confirming a real second delivery happens.
      `pushToTokens` now returns `(sent int, err error)` so "total failure" (0 delivered) is
      decidable from "partial failure" (don't release — would duplicate the channel that did
      go out).
- [x] **`?force=true` bypasses the claim (Step 5)** —
      `TestNotificationService_SendDailySummary_ForceBypassesClaim` (service layer),
      `TestAdminTriggers_DailySummaryForceParam` (handler layer: force survives the
      publish hop and the audit record's `details.force` distinguishes a forced re-send from
      a routine one), `TestAdminTriggers_RejectsBadForceParam` (unparseable force → 400,
      nothing published), `TestAdminTriggerConsumer_PassesForceThrough` /
      `TestAdminTriggerConsumer_ForceDefaultsFalse` (Redis round-trip, `cmd/server`),
      `TestNotificationScheduler_RunForHour_PassesHourAndForceThrough` /
      `TestNotificationScheduler_CheckAndSend_NeverForces` (scheduler layer: the ticker-driven
      pass must never force).
- [x] **Retention pruner registered (Step 6)** — `NamedAuditPruner{Name:
      "sent_notifications", Prune: sentNotificationRepo.DeleteOlderThan}` in `main.go`;
      `TestEveryTableIsEitherPrunedOrExemptWithAReason` (phase 1 Task 11's discover-every-table
      guard) green with no exemption entry needed.
- [x] **Mutations (Step 7), all reverted, `git status --porcelain` clean before commit:**
      (a) fake `ClaimSend` hardcoded to always return `claimed=true` →
      `TestNotificationService_SendDailySummary_DedupesSameKey` fails: "push was delivered 2
      times for one (user, app, date, hour, kind); want exactly 1 — the second
      SendDailySummary call should have been a no-op claimed=false return"; (b) the `ClaimSend`
      call moved to after the send (insert-after) → the same test fails with the identical
      message; (c) `ON CONFLICT (user_id, app_id, sent_date, hour, kind) DO NOTHING` deleted
      from `ClaimSend`'s SQL → `TestClaimSendUsesOnConflictDoNothing` fails: "ClaimSend's
      INSERT does not ON CONFLICT (user_id, app_id, sent_date, hour, kind) DO NOTHING —
      without the full key as the conflict target, a duplicate send could be admitted by a
      weaker constraint, or the statement could fall back to a read-then-write race".
- [x] `go build ./...`, `go vet ./...`, `go test ./...` green (1653 passing subtests, 0
      failures, up from 1636 at BASE).
- [x] Domain layer untouched (zero external dependencies preserved) — this task is entirely
      application/infrastructure/interfaces layer.
- [x] `deploy/cohost/docker-compose.cohost.yml` and
      `backend/internal/infrastructure/config/deploy_guard_test.go` not touched (another
      change queued against them, per instruction).

## 2026-12-26: Panic containment + lastCheckedHour retry (two review findings on d846b73)

- [x] **Finding 1 — per-user panic recovery.** `SendDailySummary` wraps the send in a
      `defer`/`recover` that: releases the claim ONLY if this call held one (`claimHeld`);
      logs at `Error` with user id, app id, hour, and the recovered value (never a silent
      skip); sets the function's (now named) return to a non-nil error; and never lets
      `ReleaseSend`'s own error re-panic the handler (logged at `Warn` only). Placed in the
      service, not the scheduler's per-user loop, because the claimer is owned there and the
      scheduler has no access to it — recovery and release had to be one unit.
      `TestNotificationService_SendDailySummary_RecoversPanicAndReleasesClaim` and
      `TestNotificationScheduler_PanicForOneUser_DoesNotAbortBatchAndReleasesClaim` (the
      latter end-to-end, real service wired into the scheduler) prove both the batch
      continues past the panicking user and the claim comes back released.
- [x] **Finding 2 — `lastCheckedHour` assigned after the loop, not before.** Moved in
      `checkAndSend`. Each early-return path now leaves the marker correctly: query error →
      not advanced (retry next tick); zero users → advanced (nothing to retry); lease lost
      mid-loop → not advanced (retry next tick); full completion → advanced. A comment at the
      assignment states why the move is safe only now: idempotent retries depend entirely on
      `ClaimSend`'s `(user_id, app_id, sent_date, hour, kind)` primary key, which did not exist
      before d846b73. `TestNotificationScheduler_LeaseLostMidBatch_RetriedOnNextTick` proves a
      batch aborted by a lost lease reaches its remaining user on the next tick.
- [x] **Mutations (all reverted, `git status --porcelain` clean before commit):**
      (a) removing the per-user recover → both panic tests fail by making the TEST PROCESS
      ITSELF panic: "panic: simulated SendPush panic for boom-token [recovered, repanicked]"
      (nothing in the call stack recovers it, so neither the batch-continuation nor the
      claim-release assertion gets a chance to run — the crash itself is the failure);
      (b) keeping the recover but gating `ReleaseSend` off (`if false && claim && claimHeld`)
      → both tests fail on the stranded-claim assertion: "retry after a panic-released claim
      delivered 0 times; want exactly 1 — the claim row was not released after the recovered
      panic" and "retry for userA delivered []; want exactly [boom-token] — the panic left
      userA's claim unreleased (stranded)"; (c) moving `lastCheckedHour = currentHour` back to
      before the send loop → `TestNotificationScheduler_LeaseLostMidBatch_RetriedOnNextTick`
      fails: "userB was never reached after the lease-lost batch's next tick — lastCheckedHour
      was advanced before the loop finished, so the retry was skipped". Negative controls
      (`TestNotificationService_SendDailySummary_DedupesSameKey`,
      `TestNotificationService_SendDailySummary_KeepsClaimOnPartialFailure`) stayed green
      through all three mutations.
- [x] `go build ./...`, `go vet ./...`, `go test ./...` green (1658 passing subtests, 0
      failures, up from 1653 at BASE d846b73/9e2c18f).
- [x] Domain layer untouched (zero external dependencies preserved) — application +
      scheduler layer only.
- [x] `deploy/cohost/docker-compose.cohost.yml` and
      `backend/internal/infrastructure/config/deploy_guard_test.go` not touched.
- [x] No testify — stdlib `testing` assertions only, matching the rest of this package.

## Task 8: Metrics (2026-12-26)

- [x] Three instruments exist and are named/labeled to survive their implementation changing
      (`RateLimitWaitSeconds` survives phase 3 Task 10's limiter swap by design — see doc
      comment in `internal/infrastructure/metrics/metrics.go`).
- [x] `internal/infrastructure/observability` deleted (zero importers, confirmed by `grep -rl`
      before and after); no second metrics package left behind.
- [x] `/metrics` requires `InternalMW`; absent `InternalMW` ⇒ no route at all, not an unguarded
      one.
- [x] `/metrics` is unreachable on the `worker`/`scheduler` role surface
      (`router.NewHealthOnly` defines no such route).
- [x] Tests exercise the real `router.New` + real `middleware.InternalKeyMiddleware` stack via
      `httptest`, not the handler called directly.
- [x] Domain layer untouched — `go.mod`'s only diff besides the usual indirect-dependency
      churn is `github.com/kylelemons/godebug` (test-only, transitive under
      `prometheus/client_golang/prometheus/testutil`, itself already present).
- [x] Mutations (a) stop incrementing the limiter counter, (b) drop `/metrics`'s auth
      middleware, (c) mount `/metrics` on the non-api-role router — all three make their
      target test fail with the expected message, all three reverted,
      `git status --porcelain` clean before commit.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` green: 1671 passing subtests
      (up from 1658 at BASE `ba63673`), 0 failures.
- [x] No testify; `prometheus/client_golang/prometheus/testutil` and `client_model/go` (dto)
      used for assertions only, both already-present-dependency subpackages.

## Task 9: Phase-2 documentation (2026-12-26)

- [x] **`docs/C4_current.puml` updated** — four `Container()` nodes (`api`, `worker`,
      `scheduler`, `migrate`) added above the existing `Container_Boundary("API Server")`,
      with relations to Postgres/Redis and `depends_on` edges to `migrate`; the boundary
      retitled to make clear it describes the shared codebase, not the `api` role alone.
      Re-rendered with `plantuml -tsvg` (not `-checkonly` only) — resolved the remote
      `!include` and produced `C4_LedgerGuard_Current.svg` with no errors.
- [x] **`docs/SEQUENCE_current.puml` updated** — two new pages (25 "Leased Scheduler
      (Multi-Instance Failover)", 26 "Admin Scheduler Trigger (Async, Cross-Role)"); the
      pre-existing "Manual Trigger (Admin)" / "Internal Trigger (Cloud Scheduler)"
      sub-sections (which showed a direct in-process `RunOnce` call, superseded by
      ADR-075) replaced with a note pointing at page 26 rather than left contradicting it.
      Re-rendered with `plantuml -tsvg`: 26 individual page SVGs produced, no parse errors.
- [x] **`docs/derivations/process-topology.md` written** via the `derivations` skill's own
      shape (one monospace slab, hazards in `⚠` one-liners inside it, a centrepiece section,
      `## Detail` toggles, `## The reusable core`, `## What this does not include`).
      `scripts/verify-citations.sh docs/derivations/process-topology.md` — final run: every
      citation `ok`, zero `SUSPECT`, zero `MISSING`. Three rounds of correction were needed
      first (documented in `IMPLEMENTATION_LOG.md`); read the script's own printed limit
      ("'ok' only means the line holds code") and spot-checked the corrected lines by eye
      against the actual function/const bodies, not just the script's verdict.
- [x] **`docs/derivations/README.md`** — new row added for `process-topology.md`, matching
      the existing table's column conventions (Derivation / Explains / Verified against).
- [x] **Three ADRs required; two written, one found to pre-exist.** ADR-077
      (`QueueConfig.Enabled` → `OwnsSync`/`RunsWorkers`) and ADR-078 (`/metrics` on the `api`
      role only, behind `InternalMW`) added to `DECISIONS.md`. The third — "the scheduler's
      independent renewal timer" — is ADR-076, already accepted 2026-12-25 and already
      describing exactly this decision (two independent timers, TTL decoupled from work
      interval). Verified by reading ADR-076 in full before writing a duplicate; stated in
      `IMPLEMENTATION_LOG.md` and the task report rather than padding the numbering.
- [x] **Diagram audit (CLAUDE.md §2) — scoped to the topology change.** Read
      `docs/prompts/diagram-audit-prompt.md` in full. Performed: the two diagram updates
      above, re-rendered (not merely re-read) to confirm they still parse. Not performed:
      frontend-flutter screen/provider diagrams, the Postman collection, and the full
      cross-diagram consistency pass across every `.puml`/`.excalidraw` file — none of those
      surfaces changed by a process-topology split (no new route, entity, or screen), and
      the scope-down is stated explicitly here and in the report, not silent.
- [x] **A real gap found and recorded, not fixed out-of-scope.** While verifying ADR-078's
      claim that `/metrics` is `api`-only, traced `FullSyncProcessor.SetMetrics` and found
      the histogram it wires is observed only inside the `worker` role's process (which has
      no `/metrics` route), so the `api` role's copy of the same histogram is permanently
      empty. Recorded in `future.md`; not fixed, since the instrument belongs to Task 8 and
      this task's file scope is documentation.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` — green, same test count
      as BASE `67e9d08` (no Go source touched by this task).
- [x] No attribution/session trailers added to any file or commit message.
- [x] `prompts.md`, `TEST_PLAN.md`, `IMPLEMENTATION_LOG.md`, `verification.md`, `TAD.md`,
      `future.md` updated per CLAUDE.md's pre-commit checklist.

## Task 8 (fix1): `/metrics` reachable from `worker`/`scheduler` (2026-12-26)

- [x] **`router.NewHealthOnly` gained `prometheusHandler`/`internalMW` params, gated
      identically to `router.New`'s `/metrics`** — both non-nil or the route does not
      exist. Read `router.go:94-101` and `:156-167` first and matched that contract,
      including its comments, rather than inventing a different gate.
- [x] **`cmd/server/main.go`'s `NewHealthOnly` call site wired with the SAME
      `metricsRegistry.Handler()` and `internalMW` the `api` path's `routerCfg` uses** —
      not a second registry, not a second key. Confirmed `metricsRegistry` and `internalMW`
      are both constructed once per process, unconditionally on role
      (`main.go:233-244`, `:1410-1416`), so this is correct for every role.
- [x] **Test 1** (`TestHealthOnlyMetricsRequiresInternalKey`) — unauthenticated `GET
      /metrics` against the real `NewHealthOnly` + real `InternalKeyMiddleware` via
      `httptest`, refused (401). Not the handler called directly.
- [x] **Test 2** (`TestHealthOnlyMetricsReachableWithCorrectKey`) — correct key reaches
      the real handler, 200, non-empty body. Proves test 1 isn't vacuous.
- [x] **Test 3** (`TestHealthOnlyHealthStaysUnauthenticated`) — `/health` on the same mux
      stays open with `/metrics` wired behind the key on the same mux. This is the compose
      healthcheck probe; verified it would have broken every worker/scheduler container
      (mutation 3 below).
- [x] **Test 4** (`TestMetricsReachableFromTheRoleThatProducesEachInstrument`,
      `cmd/server/metrics_reachability_test.go`) — discovers roles via `allRoles()`,
      discovers the real router each role gets via `buildRouterForRole` (mirrors
      `main.go`'s own `role.ServesOnlyHealth()` branch), and for each of the 3 instruments
      asserts the role that produces it (cited against the real producing call site) can
      scrape it. 8 `(instrument, role)` pairs checked; `t.Fatalf`s on an empty set. A
      purely static/AST form of "which role produces this instrument" was not achievable
      — it is a dataflow fact through queue-processor construction, not a method shape —
      so that one mapping is asserted as a cited fact rather than derived; said so
      explicitly rather than faking a structural discovery.
- [x] **`TestMetricsNotServedByHealthOnlyRouter` updated, not deleted, not weakened.**
      Its old assertion (the route never exists on this mux) is now false by design.
      Changed to assert the SAME fail-safe property `router.New` already has
      (`TestMetricsNotMountedWithoutInternalMW`) on the new parameters: with
      `prometheusHandler, internalMW` both nil, the route is absent. This is the opposite
      claim from before, not a narrower version of the same claim.
- [x] **Mutation 1** (drop `.With(internalMW)` from the health-only `/metrics` mount):
      build green; `TestHealthOnlyMetricsRequiresInternalKey` failed with
      `"GUARD FAILED TO DISCOVER ITS SUBJECT: unauthenticated GET /metrics on the
      health-only router returned 200 — got body: \"# fake prometheus exposition\\n\""`.
      Reverted; `diff` confirmed byte-identical.
- [x] **Mutation 2** (remove the `/metrics` route from `NewHealthOnly` entirely — the
      pre-fix shape): build green; test 2 failed
      (`"GET /metrics on the health-only router with correct X-Internal-Key = 404, want
      200"`); test 4 failed on every `worker`/`scheduler` subtest it checks
      (`RateLimitWaitSeconds/worker`, `FullSyncDuration/worker`, `QueueDepth/worker`,
      `QueueDepth/scheduler`), each with "is produced inside this role's process but its
      /metrics is not reachable there". **Confirmed this is the BASE (`c78c9ac`) shape**:
      BASE's `NewHealthOnly` took no metrics parameters at all, so test 4 would have
      failed identically against BASE. Reverted; `diff` confirmed byte-identical.
- [x] **Mutation 3** (apply `internalMW` to `/health` on the health-only mux too): build
      green; test 3 failed (`"GET /health on the health-only router (with /metrics wired
      behind the internal key) = 401, want 200 unauthenticated — this is the compose
      healthcheck probe"`); three unrelated pre-existing tests that call `NewHealthOnly`
      with `nil, nil` additionally PANICKED (nil middleware invoked inside chi's chain) —
      recorded as such rather than claimed as a clean "stayed green". Reverted; `diff`
      confirmed byte-identical.
- [x] **Negative controls stayed green throughout all three mutations**:
      `TestMetricsRouteRequiresInternalKey`, `TestMetricsNotMountedWithoutInternalMW`
      (both exercise `router.New`, untouched by this fix).
- [x] `git status --porcelain` confirmed clean (no mutation leakage) before each revert
      was trusted and before committing.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` — green. 1683 passing
      subtests (BASE `c78c9ac`: 1671; +12: 3 in `metrics_route_test.go` + 1 top-level +
      8 discovered subtests in `metrics_reachability_test.go`).
- [x] stdlib-only assertions; no testify.
- [x] No attribution/session trailers added to any file or commit message.
- [x] `future.md`'s "FullSyncDuration is write-only..." entry struck through and marked
      FIXED with a pointer to this work, rather than deleted — per CLAUDE.md's
      "postponed features/ideas" convention for closed findings.
- [x] `DECISIONS.md` ADR-078 appended with a "Superseded 2026-12-26" note (not rewritten):
      its own documented consequence is what made the rejected option in its table the
      one that actually closes the gap.
- [x] `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md`, `future.md`,
      `DECISIONS.md` updated per CLAUDE.md's pre-commit checklist. No domain-layer files
      touched (DDD layering unaffected — this is router + cmd/server wiring only).

## Task 8 (fix2): close the exhaustiveness gap in the metrics-reachability guard (2026-12-26)

- [x] **Property used to identify instrument fields**: exported field on `metrics.Registry`
      whose type implements `prometheus.Collector` (`reflect.Type.Implements`), via
      `discoverInstrumentFieldNames(t)`. Read the struct first (`metrics.go:30-63`): the
      only non-qualifying field is the unexported `reg *prometheus.Registry`, excluded by
      `f.PkgPath != ""`, not by a name list. All 3 exported fields
      (`RateLimitWaitSeconds`, `FullSyncDuration`, `QueueDepth`) qualify today — said so
      explicitly rather than hand-filtering to make the count look discovered.
- [x] **Empty-set guard**: `discoverInstrumentFieldNames` calls `t.Fatalf` if it finds
      zero qualifying fields, so the guard cannot pass vacuously if the predicate or the
      struct ever stop matching.
- [x] **Mutation 1 (the one that matters)**: added `TestMutationCounter
      prometheus.Counter` to `metrics.Registry` (registered like its neighbours), no
      `cases` entry → failed naming it:
      `metrics.Registry has an exported instrument field "TestMutationCounter" with no
      entry in this test's \`cases\` (produces) table — a new instrument was added with no
      producing-role mapping, so its reachability from the role that produces it is never
      checked. Add a \`cases\` entry for "TestMutationCounter" naming the role whose
      process produces it.` Added a `cases` entry (`RunsWorkers()`) → passed, 2 new
      discovered subtests (`TestMutationCounter/worker`, `TestMutationCounter/all`).
      Both reverted; `git diff backend/internal/infrastructure/metrics/metrics.go` empty
      (byte-identical to BASE).
- [x] **Mutation 2**: removed the `QueueDepth` entry from `cases` → failed naming it:
      `metrics.Registry has an exported instrument field "QueueDepth" with no entry in
      this test's \`cases\` (produces) table — ...`. Reverted; byte-identical.
- [x] **Negative controls green throughout both mutations**: `RateLimitWaitSeconds/worker`,
      `FullSyncDuration/worker`, `QueueDepth/worker`, `QueueDepth/scheduler`,
      `TestHealthOnlyMetricsRequiresInternalKey`, `TestHealthOnlyHealthStaysUnauthenticated`.
- [x] `git status --porcelain` clean before committing — only
      `cmd/server/metrics_reachability_test.go` changed; no production code in the final
      commit (mutation 1's `metrics.go` edit was made and reverted during verification
      only, never staged).
- [x] `go build ./... && go vet ./... && go test ./... -count=1` — green, 1683 passing
      subtests (unchanged from fix1; the completeness check is inline in the existing
      test function, not a new `t.Run`).
- [x] stdlib-only assertions (plus `reflect` and `prometheus.Collector` for discovery); no
      testify.
- [x] No attribution/session trailers added to any file or commit message.
- [x] `TEST_PLAN.md`, `verification.md` updated per CLAUDE.md's pre-commit checklist.
      `future.md` checked for a deferred note about this exhaustiveness gap — none found,
      so nothing to amend there.

## Plan: Task 10 — Redis Partner API rate limiter, fleet-wide per org
**Date:** 2026-12-26

- [x] `PartnerRateLimiter` interface produced (`Wait(ctx, orgID) error`), with a Redis
      implementation and the existing in-process one kept behind the same interface
      (`legacyInProcessLimiter` — the old map/`tokenBucket` code is untouched).
- [x] Two "instances" against one `miniredis` share one fleet-wide budget per org
      (`TestRedisRateLimiter_SharesBudgetAcrossInstances`).
- [x] A Redis error fails closed, not open (`TestRedisRateLimiter_FailsClosedOnRedisError`).
- [x] A 429 penalizes the fleet, not just the attempt/process that saw it
      (`TestRedisRateLimiter_PenaltyBlocksFleet`), and does not leak across orgs.
- [x] The empty-org path (AppHandler, no `WithOrganizationID`) still gets a real, shared
      limiter rather than being skipped (`TestExecuteWithRetry_PassesOrgIDThroughToLimiter`).
- [x] The existing `partner_api_rate_limit_wait_seconds_total` metric (task 8) stays
      continuous — same CounterVec, same `partner_org_id` label, same `"unknown"` fallback
      (`TestRedisRateLimiter_WaitMetricContinuityWithExistingSeries`).
- [x] All eight decisions recorded in ADR-079, with the brief's default taken for each.
- [x] Mutations (a) fail-open, (b) per-instance bucket, (c) dropped 429 penalty — each made
      its named test fail with a message naming the defect; all reverted, `git diff`
      byte-identical to pre-mutation.
- [x] `git status --porcelain` clean before committing.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` green — 1690 passing
      subtests (BASE: 1683).
- [x] stdlib-only assertions; no testify. No new external dependency (`go-redis/v9` and
      `miniredis` already present).
- [x] No Docker, no live Redis/DB — `miniredis` only.
- [x] `DECISIONS.md`, `TEST_PLAN.md`, `IMPLEMENTATION_LOG.md`, `verification.md`,
      `prompts.md` updated per CLAUDE.md's pre-commit checklist.

## Plan: Task 11 — Re-derive `childWaitTimeout` for the fleet-wide rate limiter
**Date:** 2026-12-26

- [x] Step 1: failing test written first — `TestFullSyncProcessor_SlowWaveUnderFleetContentionIsNotAbandoned`
      (a wave slowed by limiter contention must not be abandoned) plus an in-file negative
      control, `TestFullSyncProcessor_TimeoutTooShortAbandonsChildren`, proving the harness
      can detect abandonment at all.
- [x] Step 2: new bound derived from the shared budget, with the arithmetic AND the failure
      modes ("what makes this wrong") in the comment on `childWaitTimeout`
      (`full_sync_processor.go`) — not just here.
- [x] Step 3: `childWaitTimeout` vs `queue.lockTTL` — decided UNEQUAL, recorded in ADR-080
      with the reasoning (different questions: wait-for-own-children vs.
      stale-crashed-lock-reclaim; the latter is already decoupled from job duration by the
      independent heartbeat/lock-extension loop).
- [x] Step 4: verify, mutate, commit.
      - [x] `go build ./... && go vet ./... && go test ./... -count=1` green, 1694 passing
            subtests (BASE `fb6281e`: 1690).
      - [x] stdlib-only assertions; no testify. No new external dependency.
      - [x] No Docker, no live Redis/DB — `miniredis` only.
      - [x] Mutation (a) `childWaitTimeout` reverted to `2h` →
            `TestFullSyncProcessor_SlowWaveUnderFleetContentionIsNotAbandoned` failed,
            showing real abandonment (`timed out after 120ms waiting for children
            [transaction_sync(pending)]`), not merely a generic timeout.
      - [x] Mutation (b) `lockTTL` re-equalised to `6h` →
            `TestRecoverStuckJobsReleasesALockForAGenuinelyDeadJob` (pre-existing) failed,
            showing the decoupling matters: the fixture's "3h ago" no longer clears a 6h
            TTL.
      - [x] Mutation (c) the new `RateLimitRPS <= 0` validation removed →
            `TestLoad_RefusesNonPositiveRateLimitRPS` failed for all three tried values.
      - [x] All three reverted; `git status --porcelain` clean before committing.
      - [x] No attribution/session trailers added to any file or commit message.
      - [x] `DECISIONS.md` (ADR-080), `TEST_PLAN.md`, `IMPLEMENTATION_LOG.md`,
            `verification.md`, `prompts.md` updated per CLAUDE.md's pre-commit checklist.

## Task 12: nginx sees more than one instance (multi-instance phase 2/3, 2026-12-26)

- [x] Step 1: failing guard written first —
      `TestNginxConfHasResolverForDynamicProxyPass` in `deploy_guard_test.go`, discovering
      `proxy_pass` directives in `deploy/cohost/nginx-ledgerguard.conf` rather than checking
      one known line; `t.Fatalf`s if it finds none.
- [x] Step 2: confirmed it failed against the pre-fix config (bare literal, no resolver).
- [x] Step 3: added `resolver 127.0.0.11 valid=10s;` and converted `proxy_pass` to a
      variable target with `$request_uri` appended explicitly — URI-handling analysis (both
      forms, and why `$uri` was rejected) recorded in `IMPLEMENTATION_LOG.md` and
      `task-12-report.md`.
- [x] Step 4: open-source nginx has no `health_check` (NGINX Plus only) — recorded as a
      named limitation in `future.md`, not a vague note.
- [x] Step 5: verify, mutate, commit.
      - [x] `go build ./... && go vet ./... && go test ./... -count=1` green, 1695 passing
            subtests (BASE `396cc98`: 1694).
      - [x] stdlib-only assertions; no testify. No new dependency.
      - [x] **Change is UNAPPLIED.** No SSH, no `docker exec`, no `nginx -t`/`nginx -s
            reload` run against anything real. No local `nginx` binary exists on this
            machine (`command -v nginx` empty, no Homebrew keg) — local syntax validation
            was not possible and is reported as such rather than skipped silently.
      - [x] Mutation (a) `proxy_pass` reverted to the bare literal `http://ledgerguard-api:8080;`
            → `TestNginxConfHasResolverForDynamicProxyPass` failed, naming
            `proxy_pass target "http://ledgerguard-api:8080" ... is a bare literal with no
            nginx variable`.
      - [x] Mutation (b) `resolver 127.0.0.11 valid=10s;` deleted →
            `TestNginxConfHasResolverForDynamicProxyPass` failed, naming
            `nginx config ... has no \`resolver\` directive`.
      - [x] Both reverted; `git status --porcelain` clean before committing (confirmed only
            the two intended files modified).
      - [x] No attribution/session trailers added to any file or commit message.
      - [x] `IMPLEMENTATION_LOG.md`, `verification.md`, `prompts.md`, `future.md`,
            `deploy/cohost/README.md` updated per CLAUDE.md's pre-commit checklist.

## Task 12 (fix1): three review findings — guard gap, un-checkable collision check, undocumented failure-mode trade (2026-12-26)

- [x] Finding 1: `TestNginxConfHasResolverForDynamicProxyPass` tightened — a `proxy_pass`
      target containing `$` must also contain `$request_uri`.
      - [x] Mutation (a) variable kept, `$request_uri` dropped
            (`proxy_pass http://$lg_api:8080;`) → now FAILS, naming the target, where it
            previously passed. Re-run with `-count=1` (required: this test reads an
            external file Go's test cache doesn't treat as an input; without it the first
            attempt showed a stale cached PASS).
      - [x] Mutation (b) bare literal (`proxy_pass http://ledgerguard-api:8080;`) → still
            FAILS (no regression on existing coverage).
      - [x] Mutation (c) `resolver` line deleted → still FAILS.
      - [x] Mutation (d) correct form, unmodified file → PASSES (positive control).
      - [x] All three negative mutations reverted; `diff` against a pre-mutation backup
            confirmed byte-identical; `git status --porcelain` showed only the intended
            files before committing.
- [x] Finding 2: stated plainly, in two places, that the collision check against
      checkoutmate's real nginx config was never possible locally (that file exists only on
      the box, not in this repo, and `deploy/nginx.conf` here is a different, unrelated
      config) — `deploy/cohost/nginx-ledgerguard.conf`'s header comment, and
      `deploy/cohost/README.md` §4d as a three-`grep` operator pre-check (existing
      `resolver`, `$lg_api`, conflicting `server_name`) to run on the box before
      appending/re-appending. `task-12-report.md` corrected with an explicit "not done, and
      could not have been" section rather than silent omission.
- [x] Finding 3: the config-load-failure → request-time-502 trade documented next to
      `resolver 127.0.0.11 valid=10s;` in the conf and in a new `future.md` entry, both
      explicit that this is a net improvement over the old form's silent-forever
      stale-IP behavior, not a standalone cost.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` green, 1695 passing
      subtests (unchanged from BASE `d06666a` — tightened an existing test, added no new
      top-level test or subtest).
- [x] stdlib-only assertions; no testify; no new dependency.
- [x] No attribution/session trailers added to any file or commit message.
- [x] `IMPLEMENTATION_LOG.md`, `verification.md`, `future.md`, `deploy/cohost/README.md`
      updated per CLAUDE.md's pre-commit checklist.

## Task 13: Scale, and read the numbers — documentation only (multi-instance phase 2/3, final task of phase 3, 2026-12-26)

- [x] Read `task-13-brief.md` and its "Out of scope — do not build these" list; nothing in
      that list was touched.
- [x] Steps 1-3 of the brief treated as out of scope for this session per the orchestrator's
      explicit scope ruling: no SSH, no `docker compose`, no `docker exec`, no live Redis/DB
      connection. Delivered as a written runbook instead.
- [x] `docs/derivations/rate-limit-budget.md` written per the `derivations` skill's form
      (one monospace slab, `WANT → need → ADD`, hazards in `<details>` toggles, `file:line`
      cites inside the slab, `## The reusable core = N pieces`, `## What this does not
      include`). `CONSUMER:` line names `childWaitTimeout`, per the brief's explicit
      requirement.
      - [x] Read `docs/derivations/process-topology.md` (declared closest neighbour) first —
            confirmed no overlap or contradiction; it does not mention rate limiting at all.
      - [x] `./scripts/verify-citations.sh docs/derivations/rate-limit-budget.md` run; output
            read in full. No MISSING citations. Three SUSPECT citations
            (`partner_rate_limiter.go:30-41`, `shopify_partner_client.go:371-392`,
            `full_sync_processor.go:116-138`) spot-checked by eye against the actual source —
            each correctly lands on the decision comment it claims to document (two also
            span real code in the same range), not a miscite.
- [x] `docs/C4_current.puml` updated: `redis_ext`'s label, `role_api`/`role_worker` → Redis
      relationship text, and a new `Rel(partner_client, redis_ext, ...)` line. Container
      count unchanged — verified by reading the diff rather than assuming; no `Container(...)`
      line added or removed.
      - [x] `plantuml -checkonly docs/C4_current.puml` run; no errors.
- [x] `DECISIONS.md` checked for Task 10's eight decisions before writing anything new.
      ADR-079 already records all eight in its own table — confirmed by reading the table,
      not by trusting the brief's framing. No duplicate ADR written. ADR-080 remains the
      last entry in the file.
- [x] Runbook written at `docs/runbooks/scale-worker-and-api.md`, referenced from
      `deploy/cohost/README.md`'s new "Scaling runbook" section. Covers: exact scale-up/
      scale-down commands; disk hygiene only applies after `--build`, not a pure scale
      (stated explicitly); per-replica `/metrics` reachability given no published host port
      and no pinned `container_name` on `worker`/`ledgerguard-api`; the two metric series by
      exact Prometheus name; an empty baseline table with an explicit "read this BEFORE
      scaling" instruction, since no single-instance baseline has ever been recorded; the
      step-2 prediction (shared budget binding → wall-clock flat, wait up) stated as a
      prediction before any reading exists, per the brief's "say so plainly ... rather than
      declaring success"; the 40-minute unmeasured baseline cross-reference so the first real
      reading has a place to go; the §4d nginx pre-check restated as run-every-time; the
      open-source-nginx no-`health_check` limitation; rollback commands and an "it went
      wrong" description for each step.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green.
      1695 `=== RUN` invocations, 0 failures (counted via `go test ./... -count=1 -v | grep
      -c '^=== RUN'`), matching BASE `201b20f`'s reported figure exactly. No Go code
      touched by this task.
- [x] `prompts.md`, `verification.md` (this entry), `TEST_PLAN.md`, `IMPLEMENTATION_LOG.md`
      updated per CLAUDE.md's pre-commit checklist. `future.md` not touched — nothing new
      deferred by this task.
- [x] No attribution/session trailers added to any file or commit message.

## Task 12 fix 2 (2026-12-26) — nginx re-append pre-check, `$request_uri` substring bug, stale-cache claim

- [x] Finding 1: §4d split into first-install vs. re-append procedures; re-append strips
      LedgerGuard's own `# BEGIN ledgerguard`/`# END ledgerguard`-marked block into a
      temporary copy before running the three collision greps, so a hit can only mean a
      genuine checkoutmate collision, not LedgerGuard's own prior append. Both procedures
      state explicitly that a clean result rules out only those three named collisions.
      `docs/runbooks/scale-worker-and-api.md` updated to point at the re-append procedure.
- [x] `TestNginxConfHasPairedLedgerguardMarkers` (new) asserts exactly one BEGIN, exactly
      one END, BEGIN before END, in `nginx-ledgerguard.conf`. Mutated: BEGIN marker
      deleted → FAIL (`found 0`); duplicate BEGIN inserted → FAIL (`found 2`); reverted —
      `git diff` clean after each.
- [x] Finding 2: `$request_uri` check changed from `strings.Contains` to
      `strings.HasSuffix` in `TestNginxConfHasResolverForDynamicProxyPass`. Doc comment
      added stating the `$uri$is_args$args` rejection is scoped to this file's two routes,
      not a general nginx-correctness rule.
- [x] Mutations against `deploy/cohost/nginx-ledgerguard.conf`, each reverted, `git status
      --porcelain` clean after each and at the end:
      - `$request_uri/extra` appended → FAIL: `deploy_guard_test.go:779: proxy_pass target
        "http://$lg_api:8080$request_uri/extra" ... does not end with \`$request_uri\`...`
      - `$request_uri` as trailing element (unmodified file) → PASS.
      - Bare literal (`http://ledgerguard-api:8080;`, no variable) → FAIL:
        `deploy_guard_test.go:765: proxy_pass target "http://ledgerguard-api:8080" ... is a
        bare literal with no nginx variable...`
      - `resolver 127.0.0.11 valid=10s;` line deleted → FAIL: `deploy_guard_test.go:754:
        nginx config ... has no \`resolver\` directive...`
      - `# BEGIN ledgerguard` deleted → FAIL: `deploy_guard_test.go:817: expected exactly
        one \`# BEGIN ledgerguard\` marker ... found 0 ...`
      - Duplicate `# BEGIN ledgerguard` inserted → FAIL: `... found 2 ...`
- [x] Finding 3: claim verified empirically, not just documented. Broke the nginx conf,
      ran `go test ./internal/infrastructure/config/...` with no flags → printed `ok ...
      (cached)` despite the conf being broken (stale PASS reproduced). Same broken conf
      with `-count=1` → correctly FAILed. Fixed at the invocation level: `Makefile`'s
      `test` target, `.github/workflows/ci.yml`, `.github/workflows/deploy.yml` all now
      pass `-count=1` for backend `go test`, each with an explanatory comment; matching
      comment added at the top of `deploy_guard_test.go`. No in-test checksum scheme
      added.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green.
      1696 `--- PASS`/`=== RUN` lines (1695 at BASE `114a269` + 1 new test), 0 failures.
- [x] `prompts.md`, `verification.md` (this entry), `IMPLEMENTATION_LOG.md` updated per
      CLAUDE.md's pre-commit checklist. `future.md` not touched — nothing deferred.
- [x] No attribution/session trailers added to any file or commit message.

## Task 12 fix 3 (2026-12-26) — unguarded live-file strip (Critical) + operator-memory branch selection (Important)

- [x] Critical: reproduced locally that `sed '/^# BEGIN ledgerguard$/,/^# END
      ledgerguard$/d'` on an unbalanced fixture (`BEGIN`, real line, `BEGIN`, `END`)
      silently deletes the real line, exit code 0, no grep output — matches the
      reviewer's described BSD-sed failure.
- [x] Single preflight added to `deploy/cohost/README.md` §4d: counts live-file
      `BEGIN`/`END` markers separately, dispatches FIRST INSTALL (0/0) / RE-APPEND
      (exactly one BEGIN strictly before exactly one END) / STOP (anything else,
      including equal-but-wrong counts and END-before-BEGIN) and prints the verdict,
      not just the two numbers.
- [x] Ran the preflight verbatim (extracted from the committed README block) against
      five local fixtures, not committed to the repo, deleted after use:
      - (a) no markers → `FIRST INSTALL`
      - (b) one clean pair → `RE-APPEND`
      - (c) `BEGIN`, real line, `BEGIN`, `END` → `STOP` (BEGIN=2 END=1)
      - (d) two complete pairs → `STOP` (BEGIN=2 END=2 — equal counts still stop)
      - (e) `END` before `BEGIN` → `STOP` (BEGIN=1 END=1, order check catches it)
- [x] Old unguarded sed run on case (c) fixture: real checkoutmate line
      (`server_name checkoutmate-real-vhost.example.com;`) and the whole second
      `server{}` block vanish; `$?` is 0; no output. This is the concrete evidence the
      Critical fix targets.
- [x] Backup step added before any live-file mutation (`cp ... nginx.conf.bak-$(date
      +%s)`), with the restore command spelled out — there was none before.
- [x] Post-strip sanity check added: compares lines removed by the strip against the
      expected block size (derived from `nginx-ledgerguard.conf`'s own BEGIN/END range).
      Exercised by forcing the old sed on case (c) despite its STOP verdict:
      removed=8, expected=86 (real block size) → mismatch correctly flagged, would have
      blocked the `cp` before it reached the live file.
- [x] `docs/runbooks/scale-worker-and-api.md` Step 3 updated to point at the preflight
      (not assert the branch) and mention the backup/sanity-check steps, kept consistent
      with README §4d.
- [x] Checked `TestNginxConfHasPairedLedgerguardMarkers` (existing, `deploy_guard_test.go`)
      already asserts exactly one BEGIN, exactly one END, BEGIN before END in the
      committed template — no duplicate test added. No test added that pretends to check
      the live file (confirmed: it's unreachable from this repo, by design).
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green.
      1696 `=== RUN` invocations (unchanged from BASE `268739b`), 0 failures. No Go code
      touched by this task.
- [x] `prompts.md`, `verification.md` (this entry), `IMPLEMENTATION_LOG.md` updated per
      CLAUDE.md's pre-commit checklist. `future.md` not touched — nothing new deferred.
- [x] No attribution/session trailers added to any file or commit message.

## Final fix wave for the multi-instance phase 2 whole-branch review (C1, I2, I3, I4) — 2026-12-26

- [x] **C1** — "Cutover from the pre-rename stack" section added to
      `deploy/cohost/README.md`, placed before §1, marked ONE-TIME / NOT YET PERFORMED.
      Contains: the container-name-conflict mechanism and literal error text; the correct
      sequence (`down --remove-orphans` without `-v`, then `up -d --build`); before/after
      `docker volume ls | grep lg_` and `docker ps -a --filter name=ledgerguard-` checks;
      the data-survives paragraph backed by three facts checked against the actual
      compose file (`lg_pgdata`/`lg_redisdata` volume keys unchanged; no
      `-p`/`COMPOSE_PROJECT_NAME` in any documented command, so the project name is still
      the `cohost` directory basename; no top-level `name:` key in the file — confirmed
      by grepping top-level keys: only `services:`, `networks:`, `volumes:`); the
      `COMPOSE_PROJECT_NAME`-unset caveat with its own check command; explicit note that
      the section is one-time.
- [x] **I2** — false "instead of N instances each racing migrator.Up() at boot" claim
      corrected in `docker-compose.cohost.yml` and `README.md` §3 to state the deploy-only
      scope of the race removal. Pre-`Up()` "waiting for migration lock" log line added to
      the normal boot path in `cmd/server/main.go` (previously only under
      `--migrate-only`). New test `TestNormalBootLogsBeforeMigratorUp`
      (`cmd/server/migration_log_guard_test.go`) — AST guard asserting the log call
      precedes the `Up()` call inside `run()`. `docs/runbooks/scale-worker-and-api.md`
      Step 1 given a matching caveat about the new worker replica's own `Up()` call.
- [x] **I3** — ADR-079 amended with a "Consequences, amended 2026-12-26 (I3)" paragraph;
      matching entry added to `future.md`. No code or test change — this finding is
      documentation-only by design (behaviour is correct as chosen, just under-recorded).
- [x] **I4** — `requireSchedulerOwnsSync` (`cmd/server/roles.go`) extended with a
      `role == RoleAPI && !ownsSync` case, mirroring the existing `RoleScheduler` case in
      shape and comment style. `scheduler_sync_guard_test.go`'s table-driven test extended
      to cover `RoleAPI` across `allRoles()`; added
      `TestRoleAllWithQueueOffIsNotRefused`, pinning that the guard refuses the two
      dedicated roles and nothing else. **Corrected 2026-12-26:** it was first named
      ...`ProductionConfigRegression` and described as the regression test for today's
      production config. It is not. The live deploy sets `QUEUE_ENABLED` (default
      `true`), which sets `OwnsSync`, so production is `RoleAll` with `OwnsSync` **true**;
      and `RoleAll` with the queue genuinely off does not boot either, failing at
      `SyncScheduler.Start` (ADR-073). The test pins the guard's scope, not a working
      configuration. **Sharpened 2026-12-26:** "production" here means the **currently running** stack — `main`'s compose, which sets no `ROLE` (so `RoleAll`) and `QUEUE_ENABLED` defaulting to true (so `OwnsSync` true). After the cutover this stops concerning `RoleAll` at all: HEAD's compose sets `ROLE` explicitly on all three services, so no co-host process parses to `RoleAll`. A reviewer read the word the second way and reported the correction as wrong; both readings are true of different moments, and the unqualified word was the defect.
- [x] **M6** — noted in `future.md` (not actioned): `verifyVersion` returns `nil` on a
      dirty schema, safe only because `migrate` exits non-zero and every role gates boot
      on a successful migration path today.
- [x] **Mutation 1** (I4): removed the `RoleAPI` case from `requireSchedulerOwnsSync` →
      `TestRequireSchedulerOwnsSync/api/ownsSync=false` failed:
      `requireSchedulerOwnsSync(api, false) = nil, want an error`. Reverted.
- [x] **Mutation 2** (I4): re-keyed the new case onto `role.ServesHTTP()` (true for both
      `RoleAPI` and `RoleAll`) → `TestRequireSchedulerOwnsSync/all/ownsSync=false` failed,
      returning the api error message for `RoleAll` — proving the guard must stay keyed
      on the literal role, not a shared predicate. Reverted.
- [x] **Mutation 3** (I2): removed the pre-`Up()` log line from the normal boot path →
      `TestNormalBootLogsBeforeMigratorUp` failed: "found no zap.L().Info(...) call
      inside run() mentioning \"pg_advisory_lock\"". Asserted by source shape (AST), not
      by provoking the actual lock wait — stated explicitly in the test's own comment.
      Reverted.
- [x] `git status --porcelain` confirmed clean (only intended changes staged) before each
      mutation was reverted and again before the final commit.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green.
      1698 `--- PASS` lines (1696 at BASE `c15c86a` + 2 new top-level tests), 0 failures.
      stdlib assertions only — no testify added anywhere in this wave.
- [x] `DECISIONS.md` (new ADR-081 + amended ADR-079 consequences), `IMPLEMENTATION_LOG.md`,
      `future.md`, `prompts.md`, `verification.md` (this entry), `deploy/cohost/README.md`,
      `docs/runbooks/scale-worker-and-api.md` all updated per CLAUDE.md's pre-commit
      checklist.
- [x] No attribution/session trailers added to any file or commit message.

## Last three findings from the multi-instance phase 2 review (2026-12-27)

- [x] **I-worker** — `requireSchedulerOwnsSync` (`cmd/server/roles.go`), renamed to
      `requireBootableRoleConfig`, extended with a `role == RoleWorker && !ownsSync &&
      !runsWorkers` case. Not "`OwnsSync` false" alone — `main.go`'s queue gate is
      `OwnsSync || RunsWorkers`, and `OwnsSync=false, RunsWorkers=true` is a legitimate
      worker config; only both-false skips the gate entirely. Keyed on the literal role
      value, never `role.RunsWorkers()` (`RoleAll` also satisfies that). Renamed across
      `roles.go`, `main.go`, `scheduler_sync_guard_test.go`, and the comment in
      `internal/infrastructure/config/deploy_guard_test.go`; left unrenamed in dated prior
      entries in `DECISIONS.md`/`IMPLEMENTATION_LOG.md`/`prompts.md`/this file above, which
      record what the function was called at the time.
- [x] **M-log-dup** — hoisted the duplicated "waiting for migration lock..." string
      (`main.go:172`, `migrate_only.go:42`) to `migrationLockWaitLogMsg`
      (`cmd/server/log_messages.go`, new). Checked whether
      `TestNormalBootLogsBeforeMigratorUp` still matched afterward: it did not (ran it
      unmodified post-hoist — "found no ... call ... mentioning pg_advisory_lock", i.e. it
      would have reported the still-present log line as missing). Fixed the guard to parse
      every file in the package, resolve package-level string constants, and follow an
      `Ident` argument back to its value before testing for the substring.
- [x] **M-cutover-prune** — added `docker builder prune -f && docker image prune -f`
      immediately after the cutover section's `up -d --build` in
      `deploy/cohost/README.md`, with the `docker system prune -af` prohibition (shared
      box; would delete checkoutmate's images) stated inline rather than only in the later
      "Redeploy" section.
- [x] **Mutation 1** (I-worker): removed the `RoleWorker` case from
      `requireBootableRoleConfig` →
      `TestRequireBootableRoleConfig/worker/ownsSync=false/runsWorkers=false` failed:
      "requireBootableRoleConfig(worker, false, false) = nil, want an error". Reverted.
- [x] **Mutation 2** (I-worker): re-keyed the new case onto `role.RunsWorkers()` (true for
      `RoleAll` too) → `TestRequireBootableRoleConfig/all/ownsSync=false/runsWorkers=false`
      failed, proving the case must stay keyed on the literal role. Reverted.
- [x] **Mutation 3** (M-log-dup): removed the post-hoist
      `zap.L().Info(migrationLockWaitLogMsg)` call from `main.go`'s normal-boot path →
      `TestNormalBootLogsBeforeMigratorUp` failed with the same "found no ... call ...
      mentioning pg_advisory_lock" message, confirming the fixed guard still fires.
      Reverted.
- [x] `git status --porcelain` confirmed clean before each mutation was reverted and again
      before the final commit.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green.
      1706 `--- PASS` lines (including subtests), 0 failures. stdlib assertions only.
- [x] `DECISIONS.md` (ADR-081 amended), `IMPLEMENTATION_LOG.md`, `prompts.md`,
      `verification.md` (this entry), `deploy/cohost/README.md` all updated.
- [x] No attribution/session trailers added to any file or commit message.

---

## Plan: Hetzner host-setup runbook (co-host rebuild + Path B gap list)
**Date:** 2026-12-28

- [x] Read `deploy/cohost/README.md` in full (494 lines) before writing any reference to
      it — confirmed the "Cutover from the pre-rename stack" section explicitly says to
      skip it on a fresh install, and the §4d preflight's `begin_n=0, end_n=0` case is the
      FIRST INSTALL branch.
- [x] Read `docker-compose.prod.yml` in full and verified, line by line, the claimed gaps:
      no `worker`/`scheduler` service blocks, no `migrate` service, no `ROLE=` anywhere, no
      `DB_MAX_CONNS`/`DB_MIN_CONNS`, `container_name: ledgerguard-api` present on `api`.
- [x] Read `docs/DISASTER_RECOVERY.md` §0 and cross-checked its not-re-derivable list
      (`partner_accounts` tokens, `api_keys` value, `audit_log`/`org_audit_log`/
      `api_audit_log`, `subscription_events`, `daily_insight`, `sync_jobs`,
      `org_invitations`) against `CLAUDE.md` §8/§9 — no contradiction found; §0 remains the
      authoritative table and the runbook cites it rather than restating it as new.
- [x] Read `scripts/backup/pg-backup.sh` and `scripts/backup/restore-check.sh` and
      confirmed `BACKUP_DB_CONTAINER` defaults to the literal `ledgerguard-db` in both,
      matching the pinned `container_name` in `deploy/cohost/docker-compose.cohost.yml` —
      the scripts work against the current cohost compose without modification.
- [x] Checked `DECISIONS.md` for the last ADR number before adding a new one — ADR-081 was
      the last entry; added as ADR-082.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green
      (documentation-only change; no backend source files touched).
- [x] `git status --porcelain` clean before committing.
- [x] No attribution/session trailers added to any file or commit message.
- [x] Items this runbook could not verify locally (checkoutmate's real `nginx.conf`, the
      new box's IP/DNS state, checkoutmate's certbot container name/compose path, live
      disk/memory headroom on the shared box) are listed explicitly in the runbook's
      "Unverified" section rather than asserted as fact.

## Plan: API error-contract conformance — Task 1 (route-comment fix)
**Date:** 2026-12-28

- [x] Discovered every `// <METHOD> /path` doc comment across both HTTP trees
      (`internal/interfaces/http/handler/`, `internal/revenue_api/interfaces/http/handler/`)
      via an AST-based guard rather than a hand-maintained list.
- [x] Discovered every route the router actually registers by parsing `router.go`'s
      `New()`, instead of hardcoding the route table — resolves `r.Route`/`r.Group`
      nesting into full paths.
- [x] Verified `internal/revenue_api/interfaces/http/router/router.go` (the router the
      plan's own "known starting point" cited) has zero callers anywhere in the repo
      (grep for `revenue_api.*router` and `router\.New\(` across the whole tree) —
      concluded it is not "the router that actually serves" anything and is excluded
      from the guard's ground truth.
- [x] Ran the guard before fixing anything: it failed on 13 comments, including the
      3 the plan named (`api_key_handler.go:45,104,157`) — but against the LIVE router
      those 3 were already correct; the 13 real mismatches were 9 in
      `subscription_status_handler.go`/`usage_status_handler.go` (missing `/api` prefix,
      singular/plural, extra segments) and 5 in `webhook.go` (missing the
      `/webhooks/shopify/t/{token}` mount prefix), plus 1 false positive from the guard
      itself (`LedgerReconReportHandler` field/type name mismatch, fixed in the guard)
      and 2 comments naming handler methods with no route anywhere
      (`SubscriptionHandler.GetDetail`, `WebhookHandler.GetStats` — confirmed unwired,
      left unrouted, comment reworded to say so instead of claiming a route).
- [x] Fixed the comments, not the routes, in all 9 real cases.
- [x] **Mutation:** reintroduced the wrong path in `subscription_status_handler.go:23`
      → `TestHandlerDocCommentRoutesMatchRouter` failed, naming the exact file:line and
      both the wrong and correct paths. Reverted.
- [x] `git status --porcelain` confirmed clean before committing.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green. 1352 `--- PASS` lines (including subtests), 0 failures. stdlib assertions
      only (no testify).
- [x] `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `prompts.md`, `verification.md` (this
      entry) updated.
- [x] No attribution/session trailers added to any file or commit message.

## Plan: API error-contract conformance — Task 1 fix-review (4 findings)
**Date:** 2026-12-28

- [x] Finding 1: inverted discovery direction — `TestEveryRoutedHandlerHasDocComment`
      derives the expected set from `router.go`'s routes (135 distinct handler keys),
      not from the comments, and `t.Fatalf`s if fewer than `minDocumentedRoutedHandlers`
      (119) still resolve to a recognised comment. Kept the original comment→route
      check (`TestHandlerDocCommentRoutesMatchRouter`) alongside it.
- [x] Finding 2: rewrote the guard's own header comment to describe what the code
      actually does (resolves handler keys through the parsed `Config` struct) and why
      (the `LedgerReconReportHandler` field/type-name exception), with a dated
      correction line.
- [x] Finding 3: documented which AST shapes the walk understands; made `handleCall`
      detect `r.Mount(...)` and any `r.Route`/`r.Group` whose body isn't an inline
      `func(r chi.Router){}` literal (or `nil`) and record it as unsupported, so
      `discoverRouterRoutes` fails loudly instead of silently omitting the route.
      Verified live with a temporary `r.Mount(...)` insertion — both router tests
      failed naming the exact `router.go` line; reverted.
- [x] Finding 4: logged the dead `revenue_api` router and the two unwired handlers
      (`SubscriptionHandler.GetDetail`, `WebhookHandler.GetStats`) to `future.md`,
      per CLAUDE.md Rule 1.
- [x] **Mutation 1 (decisive):** prefixed a route comment with `Route: ` (reviewer's
      exact repro) → `TestEveryRoutedHandlerHasDocComment` FAILed naming
      `SubscriptionStatusHandler.GetByGID` as newly uncommented and the count dropping
      below the floor; `TestHandlerDocCommentRoutesMatchRouter` stayed green on its
      own, confirming the original hole. Reverted.
- [x] **Mutation 2:** reverted a corrected comment to its old wrong path → FAILed,
      naming file:line and the correct path. Reverted.
- [x] **Mutation 3:** changed a route in `router.go` so it no longer matches a correct
      comment → FAILed, naming file:line and the now-wrong mounted path. Reverted.
- [x] **Mutation 4 (negative control):** unmodified tree passes; separately confirmed
      the guard still `t.Fatalf`s on an empty discovered-comments set (temporarily
      replaced `docCommentPattern` with a non-matching pattern). Reverted.
- [x] `git status --porcelain` clean before committing (checked after every revert and
      immediately before commit).
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green, 1708 `--- PASS` lines (verbose), 0 failures. stdlib assertions only.
- [x] `IMPLEMENTATION_LOG.md`, `future.md`, `prompts.md`, `verification.md` (this
      entry) updated.
- [x] No attribution/session trailers added to any file or commit message.

## API error contract Task 2: error-code conformance + drift guard (2026-12-28)

- [x] **Step 1:** Derived the documented vocabulary from `docs/api/errors.mdx` and
      `docs/api/openapi.yaml` directly (grep + read), not from the plan's summary: 6
      codes with worked examples (`BAD_REQUEST`, `UNAUTHORIZED`, `FORBIDDEN`,
      `NOT_FOUND`, `RATE_LIMITED`, `INTERNAL_ERROR`). Separately audited every
      `http.Status*` identifier actually passed into the three named helpers (and the
      five more discovered alongside them — see below) and found 7 more in live use
      with no documented code: `PAYMENT_REQUIRED`(402), `METHOD_NOT_ALLOWED`(405),
      `CONFLICT`(409), `GONE`(410), `NOT_IMPLEMENTED`(501), `BAD_GATEWAY`(502),
      `SERVICE_UNAVAILABLE`(503). Added all 7 to `docs/api/errors.mdx` and
      `openapi.yaml` docs-first, per the plan's own rule.
- [x] **Step 2:** Wrote `TestWrite_ExplicitCodeSurvives` and
      `TestWriteStatus_DerivesDocumentedCode` (one subtest per documented code) before
      `apierror.go` existed with real bodies — confirmed failing (no package), then
      implemented.
- [x] **Step 3:** Implemented `backend/pkg/apierror`. Discovered **8** old helpers, not
      3: `writeError`, `writeJSONErrorResponse`, two separately-defined `writeJSONError`
      (handler/helpers.go and revenue_api/api_key_handler.go), a third `writeJSONError`
      in revenue_api/api_key_auth.go (string-built to avoid an import), plus
      `writeExportError`/`writeOnboardingError`/`writeFeeError` — all five of the last
      group live in the *same* package as the first `writeJSONError`, i.e. one Go
      package had 5 copies of the same bug. Replaced every call site (~65 files) and
      deleted all 8 definitions. `go build`/`go vet` clean.
- [x] **Step 4:** Two-way drift guard in `drift_test.go`, `go/ast`-based on both sides
      (see TEST_PLAN.md for the discovery mechanism). `notYetEmitted` is empty — every
      documented code now has a real emitter.
- [x] **Step 5:** GraphQL — `internal/revenue_api/interfaces/graphql/handler.go` (the
      one documented at `/v1/graphql` per `docs/api/graphql/overview.mdx`) already
      attached a `code` to its errors, but two of the five codes it used
      (`INVALID_REQUEST`, `METHOD_NOT_ALLOWED`) were not in the documented vocabulary.
      Closed by deriving via `apierror.CodeForStatus` instead of hardcoding. The
      internal chat GraphQL endpoint (`internal/chat/graphql`, gqlgen, mounted at a
      different, Firebase-authed path, not documented by `docs/api/`) has no error
      `code` at all (gqlgen's default error presenter) — out of scope since
      undocumented; recorded in `future.md`.
- [x] **Step 6:** Verify, mutate, commit.
  - [x] Mutation (a): reverted `audit.go:120` to the old `http.StatusText` shape →
        `TestDriftGuard_EveryEmittedCodeIsDocumented` FAILed:
        `found the old http.StatusText(status) error shape still in use (bypasses
        apierror entirely) at: .../audit.go:123`. Reverted.
  - [x] Mutation (b): added `apierror.Write(w, http.StatusServiceUnavailable,
        "AUDIT_LOG_UNAVAILABLE", ...)` at the same site → same test FAILed:
        `the Go backend emits 1 error code(s) that docs/api/errors.mdx does not
        document: AUDIT_LOG_UNAVAILABLE emitted at .../audit.go:120:3`. Reverted.
  - [x] Mutation (c): removed `GONE`'s only emitter (`org_handler.go:297`, changed
        `http.StatusGone` to `http.StatusInternalServerError`) →
        `TestDriftGuard_EveryDocumentedCodeHasAnEmitter` FAILed: `docs/api/errors.mdx
        (or openapi.yaml) documents 1 error code(s) the Go backend never emits, and
        none of them is listed in notYetEmitted with a reason: GONE`. Reverted.
  - [x] Mutation (d), the Task-1-lesson mutation: wrapped the `GONE` call site in a
        new, differently-named local function (`mutationWrapWriteStatus`) so
        discovery's literal `apierror.WriteStatus(`/`apierror.Write(` match no longer
        recognises that call. Both drift tests FAILed: `found 1 apierror call site(s)
        whose status/code this guard could not resolve ... org_handler.go:325:2
        (WriteStatus status argument not resolvable)` — discovery does not silently
        pass when an emission becomes unrecognisable; it fails loud instead. Reverted.
  - [x] Negative control: `TestWriteStatus_DerivesDocumentedCode` and the existing
        401/503/message-asserting tests across the suite stayed green throughout.
  - [x] `git status --porcelain` clean after every revert, confirmed immediately
        before committing.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green, 1728 `--- PASS` lines (verbose), 0 failures. stdlib assertions only.
- [x] `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `future.md`, `prompts.md`,
      `verification.md` (this entry) updated.
- [x] No attribution/session trailers added to any file or commit message.

## API error contract Task 3: record the fix (2026-12-28)

- [x] **Step 1: ADR.** ADR-083 in `DECISIONS.md` — checked the last ADR number
      (`ADR-082`) first to avoid the duplicate-number renumbering this repo has already
      paid for once. States the decision (one writer, `backend/pkg/apierror`), why
      emitting the documented codes is a fix and not a breaking change (the published
      contract already promised these values — the consumer who followed the docs was
      already broken), that the first-party Flutter apps are unaffected and why (status
      + `message`, never `code`), the docs-first rule for adding a new code, and what
      the drift guard's `t.Fatalf`-on-unresolvable-call-site cost buys.
- [x] **Step 2: Changelog entry.** `docs/api/changelog.mdx`, dated 2026-12-28 (confirmed
      via `date +%Y-%m-%d`, not guessed), written for an external consumer: states
      plainly that `error.code` used to return the HTTP status text and now returns the
      documented constant, that `message` and the HTTP status are unchanged, and that
      seven more codes are newly documented. Matches the file's existing entry format
      (`##`/`###` headers, `<Info>`/`<Warning>` callouts already used elsewhere in
      `docs/api/`).
- [x] **Step 3: Commit.** `docs:`-prefixed, no attribution or session trailer.
- [x] Pre-commit checklist: `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md`
      (this entry), `prompts.md` all updated.
- [x] Plan marked complete: all three tasks' steps checked off in
      `docs/superpowers/plans/2026-12-28-api-error-contract.md`, with a `**Status:**`
      line naming the commits.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green; no Go files touched by this task, so this run reconfirms the baseline
      Task 2 left green rather than proving anything new.
- [x] No attribution/session trailers added to any file or commit message.

## Chat AI-spend cap: rate limit + max-tokens (2026-12-28)

- [x] Per-user, fleet-wide (Redis) rate limit on `POST /api/v1/chat` only
      (`ChatRateLimiter`, default 20 req / 10 min, configurable via
      `config.ChatConfig` / `CHAT_RATE_LIMIT_PER_USER` / `CHAT_RATE_LIMIT_WINDOW_SECONDS`).
      Fails CLOSED on a store error, deliberately opposite ADR-079's Partner API
      limiter, reasoning stated in code and in ADR-084.
- [x] Per-call max-tokens cap (`ChatCompletionRequest.MaxTokens`, default 1024 via
      `config.ChatConfig.MaxTokens` / `CHAT_MAX_TOKENS`), applied on every
      `maxToolIterations` loop iteration, reaching every `AIClient` implementation
      (provider-agnostic field) — currently only `OpenAIClient`, mapped via
      `buildCreateRequest`.
- [x] Reused `RateLimitStore`/`RedisRateLimitStore` (no reimplementation) — via a
      locally-declared, structurally-identical `ChatRateLimitStore` interface to avoid
      an import cycle through `internal/infrastructure/persistence` (documented in
      `chat_rate_limiter.go`'s doc comment and ADR-084).
- [x] Test proves the limit fires through the REAL router + REAL AuthMW, not a
      handler called directly and not the limiter in isolation:
      `TestChatRoute_PerUserRateLimit_FiresOnTheRealRoute`.
- [x] Per-user isolation proven: `TestChatRoute_PerUserRateLimit_IsPerUser`.
- [x] Fleet-wide sharing across two "instances" on one `miniredis` proven:
      `TestChatRoute_RateLimit_SharesBudgetAcrossInstances`.
- [x] Max-tokens reaching the provider proven without a network call:
      `TestBuildCreateRequest_MaxTokensReachesProvider`,
      `TestHandleChat_MaxTokensReachesProvider`,
      `TestHandleChat_SetMaxTokensOverridesDefault`.
- [x] **Mutation 1** — removed `ChatRateLimiterMW` from the `/chat` route
      (`router.go`'s chat block reverted to the pre-fix shape, no sub-group, no
      `cfg.ChatRateLimiterMW` use):
      `TestChatRoute_PerUserRateLimit_FiresOnTheRealRoute` FAILed —
      `chat_rate_limit_test.go:153: request 4 (over limit): status = 200, want 429`.
      `TestChatRoute_PerUserRateLimit_IsPerUser` FAILed —
      `chat_rate_limit_test.go:180: userA over-limit request: status = 200, want 429`.
      `TestChatRoute_RateLimit_SharesBudgetAcrossInstances` FAILed — "GUARD FAILED TO
      DISCOVER ITS SUBJECT: instance B answered 200 for a user whose budget instance A
      already exhausted...". Reverted; `go test ./internal/interfaces/http/router/...
      -run TestChatRoute` green again afterward.
- [x] **Mutation 2 (the one that matters)** — swapped `middleware.NewChatRateLimiter`
      for `revenueMiddleware.NewRateLimiter` (the existing API-key limiter) as the
      middleware mounted on the chat route in
      `TestChatRoute_PerUserRateLimit_FiresOnTheRealRoute`, everything else unchanged
      (same `miniredis`, same store, same limit=3):
      `chat_rate_limit_test.go:154: request 4 (over limit): status = 200, want 429` —
      FAILed. This proves the test catches the silently-no-op version (the API-key
      limiter reads `APIKeyFromContext`, which Firebase-authed chat callers never set,
      so it lets every request through regardless of limit) rather than merely
      confirming "a middleware is mounted." Reverted; confirmed green again.
- [x] **Mutation 3** — removed `MaxTokens: h.maxTokens` from the
      `ChatCompletionRequest` the handler builds in `handler.go`'s loop:
      `TestHandleChat_MaxTokensReachesProvider` FAILed — "GUARD FAILED TO DISCOVER ITS
      SUBJECT: MaxTokens sent to provider = 0, want default 1024". Reverted; `go test
      ./internal/chat/... -count=1` green again afterward.
- [x] `git status --porcelain` confirmed clean (only the intended fix files) before
      each mutation and again before committing.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green, 1736 `=== RUN` lines (verbose, including subtests; baseline was 1728),
      0 failures. stdlib assertions only, no new external dependency (`miniredis`,
      `go-redis`, `uuid` were all already in use in this repo).
- [x] `DECISIONS.md` (ADR-084), `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`,
      `future.md` updated.
- [x] No attribution/session trailers added to any file or commit message.

## Local multi-instance compose rehearsal (2026-12-28)

- [x] Root `docker-compose.yml` parses: `docker compose -f docker-compose.yml config`
      and `docker compose -f docker-compose.yml --profile full config` both exit 0,
      every service (`postgres`, `redis`, `migrate`, `api`, `worker`, `scheduler`)
      resolves.
- [x] Guards extended to cover the local file, verified green:
      `TestAppServicesBuildingFromBackendDeclareAnImageTag/local`,
      `TestEveryAppServiceWaitsForMigrate/local`,
      `TestNoComposeServiceDeclaresContainerName/local`,
      `TestEveryRoleServiceDeclaresRole/local`,
      `TestEveryRoleServiceSetsConnectionBudget/local`,
      `TestEveryRoleServiceOwnsSync/local`.
- [x] **Mutation 1** — added `container_name: ledgerguard-worker-mutation` to the
      local `worker` service. `docker compose -f docker-compose.yml --profile full
      config` still exited 0 (parses fine — Compose itself doesn't refuse this at
      config time). `go test ./internal/infrastructure/config/... -run
      TestNoComposeServiceDeclaresContainerName -v -count=1`:
      `TestNoComposeServiceDeclaresContainerName/local` FAILed —
      `deploy_guard_test.go:537: service "worker" declares container_name:
      "ledgerguard-worker-mutation"; the local compose file keeps no service pinned
      to a fixed name (not even postgres/redis — no backup script here depends on
      one, unlike cohost's ledgerguard-db/ledgerguard-redis), so this blocks `docker
      compose --scale worker=N` for no offsetting benefit`.
      `TestNoComposeServiceDeclaresContainerName/cohost` stayed green. Reverted.
- [x] **Mutation 2** — removed the `migrate:` entry from local `worker`'s
      `depends_on` (left `postgres`/`redis` in place). File still parsed
      (`config` exit 0). `go test ... -run TestEveryAppServiceWaitsForMigrate -v
      -count=1`: `TestEveryAppServiceWaitsForMigrate/local` FAILed —
      `deploy_guard_test.go:388: service "worker" runs this app's binary but has no
      depends_on "migrate" entry; it can start before migrations have run`.
      `TestEveryAppServiceWaitsForMigrate/cohost` stayed green. Reverted.
- [x] **Mutation 3** — removed `ROLE: "scheduler"` from local `scheduler`'s
      `environment` block. File still parsed (`config` exit 0). `go test ... -run
      TestEveryRoleServiceDeclaresRole -v -count=1`:
      `TestEveryRoleServiceDeclaresRole/local` FAILed —
      `deploy_guard_test.go:668: service "scheduler" runs this app's binary but
      declares no ROLE env var; an unset ROLE defaults to "all", the most privileged
      role, and this service would otherwise be silently excluded from
      TestEveryRoleServiceSetsConnectionBudget and TestEveryRoleServiceOwnsSync`.
      `TestEveryRoleServiceDeclaresRole/cohost` stayed green. Reverted.
- [x] **Negative control** — after reverting all three mutations, `diff` against the
      pre-mutation file showed no difference; `docker compose -f docker-compose.yml
      --profile full config` and the no-profile `config` both exited 0; the full
      `go test ./internal/infrastructure/config/... -v -count=1` suite (including
      every cohost guard) passed green throughout — the cohost guards never went red
      from any of the three local-only mutations above.
- [x] `git status --porcelain` confirmed clean of stray files (only
      `docker-compose.yml` and `deploy_guard_test.go` modified, matching the
      intended change set) before committing.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green, 1748 `=== RUN` lines (verbose, including subtests; baseline was 1736,
      +12 for the six extended guards' new cohost/local subtests), 0 failures.
      stdlib assertions only, no new dependency.
- [x] `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `CLAUDE.md` updated.
- [x] No attribution/session trailers added to any file or commit message.

---

## Plan: Logs-over-MCP — local store, shipper, retention, MCP access
**Date:** 2026-12-29

- [x] `docker compose -f docker-compose.logs.yml config` — fails loudly with no
      `ES_WRITER_PASS` set (the `:?` guard), succeeds with it set; `profiles: [logs]`
      means it renders `services: {}` with no `--profile` flag and the full two
      services with `--profile logs`.
- [x] `docker compose -f docker-compose.yml -f docker-compose.logs.yml --profile full
      --profile logs config --services` — lists all 8 services (postgres, redis,
      migrate, api, worker, scheduler, elasticsearch, vector); confirms the two files
      merge into one project (`name: ledgerguard`) sharing the default network with
      no explicit `networks:` block in either file.
- [x] Rendered `config` output for the logs file shows
      `ports: [{host_ip: 127.0.0.1, target: 9200, published: "9200", ...}]` —
      confirms the loopback-only bind at the compose-parse level.
- [x] `deploy/logging/vector.toml` parses as valid TOML (`python3 -c "import tomllib;
      tomllib.load(open('deploy/logging/vector.toml','rb'))"`) — syntax only; no
      `vector` binary available on this machine to validate the schema (documented
      as UNVERIFIED in `docs/LOGS_MCP_SETUP.md`).
- [x] **Mutation** — temporarily changed the ES port binding in
      `docker-compose.logs.yml` from `127.0.0.1:9200:9200` to `0.0.0.0:9200:9200`.
      `go test ./internal/infrastructure/config/... -run
      TestLogsComposePublishedPortsBindLoopbackOnly -v -count=1` FAILed:
      `logs_compose_guard_test.go:98: service "elasticsearch" publishes port
      "0.0.0.0:9200:9200" bound to "0.0.0.0", not 127.0.0.1 — the logging store must
      never be reachable from outside the host`. Reverted; test passes again.
- [x] Verified the Vector `include_containers` prefix-match claim against
      vector.dev's own `docker_logs` reference page directly (fetched, not assumed
      from the existing doc comment or from the task prompt): "Matching is prefix
      first... a container whose name started with `foo`." Verified `include_labels`
      multi-entry OR semantics by reading `vectordotdev/vector`'s source
      (`src/sources/docker_logs/mod.rs`), since vector.dev's prose doesn't state the
      multi-entry boolean explicitly.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green, 1750 `=== RUN` lines (verbose; baseline 1748, +2 for the two new guard
      tests), 0 failures. stdlib assertions only, no new dependency.
- [x] `IMPLEMENTATION_LOG.md`, `docs/LOGS_MCP_SETUP.md`, `CLAUDE.md` updated.
- [x] No container was started (`up`/`build`/`pull`/`exec`/`run` never called — only
      `config`). No secret created. No MCP registration run, no Claude config
      touched.
- [x] No attribution/session trailers added to any file or commit message.

---

## Plan: Logging docs refresh — derivation, diagram, ADR, TAD up to the local rehearsal
**Date:** 2026-12-30

- [x] Read `3a53721` (`git show --stat` + the touched files) and
      `docs/LOGS_MCP_SETUP.md`'s "Local rehearsal" section before writing anything, per
      the task's explicit instruction not to take its own summary as ground truth.
- [x] `docs/derivations/logging-and-log-search.md` updated per the `derivations` skill's
      rules for an existing chain: dated lines added at ⑯, ⑰, ⑱ and the choice table
      rather than silent rewrites; the `CONSUMER:` line rewritten (not appended to) because
      it now makes a different claim — two consumers with different reach, not one real
      and one hypothetical.
- [x] `scripts/verify-citations.sh docs/derivations/logging-and-log-search.md` run after
      editing. `git diff` of the file shows exactly one new `file:line` citation
      introduced by this task — `docker-compose.logs.yml:54-79` — which the script
      resolves to `ok` (`elasticsearch:`). Read the script's own printed limit ("'ok' only
      means the line holds code") and spot-checked the load-bearing new lines by eye
      (`docker-compose.logs.yml:54-79`, `scripts/logs-setup-local.sh:31-40` and `:13-22`,
      `scripts/logs-mcp-local:1-42` — the latter three are `.sh` files, which the script's
      own extension filter (`go|sql|yml|yaml|puml|md`) does not check, so they were
      verified by hand instead of by the tool). Pre-existing SUSPECT/MISSING lines in the
      file were not introduced by this diff and are out of scope.
- [x] `docs/LOGS_MCP_ACTORS.puml` updated to show both deployments (local built, Hetzner
      not) and the post-role-split api/worker/scheduler/migrate shape, keeping
      `skinparam monochrome true`. Rendered with `/opt/homebrew/bin/plantuml -tsvg` —
      zero errors. The generated `.svg` was deleted after rendering (verification
      artifact only; no other `.puml` in this repo has a tracked `.svg`).
- [x] `DECISIONS.md` — checked the last ADR number (`## ADR-084`) before adding
      **ADR-085**, to avoid the duplicate-ADR-number renumbering this repo has already
      paid for once.
- [x] `TAD.md` §12 Observability rewritten to name the actual logger (zap/ecszap), the
      correlation fields, and the local/Hetzner split, cross-referencing the diagram and
      ADR-085.
- [x] Checked Vector 0.41.1's own documentation for environment variable interpolation
      before relying on it (not assumed): fetched
      `vector.dev/docs/reference/environment_variables/`, which states interpolation "is
      disabled by default since v0.57.0" — read literally, enabled by default in every
      earlier release including the pinned 0.41.1 — and confirmed `${VAR:-default}`
      syntax works inside quoted TOML array string values. Changed
      `deploy/logging/vector.toml`'s one mismatched `include_labels` entry to
      `"com.docker.compose.service=${LOG_SHIPPER_API_SERVICE:-api}"`, defaulting to
      today's local value so local behavior is unchanged.
- [x] `docker compose -f docker-compose.logs.yml config` (with `ES_WRITER_PASS` set) still
      parses cleanly after the `vector.toml` change.
- [x] `python3 -c "import tomllib; tomllib.load(open('deploy/logging/vector.toml','rb'))"`
      — still valid TOML after the change.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green,
      1750 `=== RUN` lines (unchanged from the `3a53721` baseline — no Go code touched),
      0 failures.
- [x] No SSH, no `docker` beyond `config`, no live database or Redis, no container
      started — scope held throughout.
- [x] `IMPLEMENTATION_LOG.md`, `verification.md` (this entry), `prompts.md` updated.
- [x] No attribution/session trailers added to any file or commit message.

## 2026-12-30 — Open-work inventory + findings tracker consistency pass

- [x] Read all three audit files (`.superpowers/sdd/findings-audit-batch1.md`,
      `batch2.md`, `batch3.md`) in full before touching the tracker; cross-summed
      their verdict tallies (35 OPEN + 12 PARTIAL + 14 FIXED-elsewhere + 3 OBSOLETE =
      64) against the task's stated counts before trusting them.
- [x] Confirmed, for each of the 64 IDs, that it appears exactly once in
      `docs/DERIVATION_FINDINGS.md` (`grep -c` per ID) before scripting the edit, so
      no row was silently skipped or double-edited.
- [x] Applied the 64 status-tag edits via a reviewed Python substitution (not
      hand-typed), then spot-checked 5 of the 64 rows (F16, F57, F90, F133, F145)
      against the source file to confirm the table structure (pipe count) survived.
- [x] Added the "Status convention" section near the top of
      `docs/DERIVATION_FINDINGS.md` stating where status lives and what each tag
      means, so the inconsistency this pass fixed can't quietly return.
- [x] Verified the F74 row's "install/uninstall stay inert" clause against F80's fix
      (`appsForVerifiedEvent`/`VerifiedAppID`, `webhook_service.go:366-415`) before
      correcting it — read the actual code, not just the audit's one-line verdict.
- [x] For Deliverable 3: grepped `CLAUDE.md` for `F74`, `inert`, `appGIDFromWebhook` —
      zero hits. The stale claim does **not** live in CLAUDE.md §13 as the task
      described; it lives in `DECISIONS.md:2003` (ADR-063), `IMPLEMENTATION_LOG.md`,
      and `verification.md`. Corrected `DECISIONS.md` in place (dated note, matching
      its surrounding style) since it is read as authoritative; left
      `IMPLEMENTATION_LOG.md`/this file's own history alone as append-only logs.
      Reported the mismatch rather than silently editing a CLAUDE.md passage that
      doesn't exist.
- [x] Verified `future.md:129`'s "Config validation — Completed" claim is false by
      grep: `.Validate()`/`HasCriticalWarnings()` have no non-test callers anywhere in
      `backend/` (`config.go:587,594` only, both definitions). Corrected in place with
      the F55 citation and a pointer to `docs/derivations/degradation-policy.md:351,644`.
- [x] Verified every "built but not wired" claim in `docs/OPEN_WORK.md` against the
      code before listing it (not transcribed from the task prompt): least-privilege
      Postgres role (`docs/SECURITY_CHECKLIST.md:35,46`), Hetzner logging gap
      (`docs/derivations/logging-and-log-search.md:238-256`), AI insights 501
      (`insight.go:21-29,69`), chat `sync` module unregistered (`main.go` module list
      vs `internal/chat/modules/sync/`), dead `revenue_api/.../router.go` (zero
      callers, confirmed against the live equivalent mounted in
      `internal/interfaces/http/router/router.go:637-689`), and the dead
      `deploy-staging` CI job (`.github/workflows/deploy.yml:85-136`, targets the
      GCP project CLAUDE.md records as decommissioned).
- [x] Found, by scripted cross-check (every `New*Handler` constructor in
      `internal/interfaces/http/handler/*.go` against calls in `cmd/server/main.go`),
      that `OnboardingHandler` is uncalled exactly like `ExportHandler` — a second
      unrouted handler the task didn't name but the verification surfaced; added it
      to the inventory and flagged `future.md`'s "Onboarding flow (backend)" Completed
      entry as consequently stale too (not edited — out of the two claims the task
      asked for, noted instead).
- [x] Verified the "parked with a trigger" items against `future.md`: cursor
      pagination, idempotency keys, and chat input-token growth all have an explicit
      stated trigger (quoted in `docs/OPEN_WORK.md`). Fencing and the steal-path grain
      mismatch do **not** — `future.md` describes both as open residual risk, not a
      parked decision with a condition. Recorded that distinction in the inventory
      rather than inventing a trigger for them.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green, no Go code touched (documentation-only change).
- [x] No SSH, no `docker`, no live database or Redis, nothing started — scope held
      throughout; only `git`, file reads/edits, and `go build/vet/test` were used.
- [x] `IMPLEMENTATION_LOG.md`, `verification.md` (this entry), `prompts.md` updated.
- [x] No attribution/session trailers added to any file or the commit message.

## Fix: sync lifecycle (F38, F49, F37, F48, F36, F50 — user-visible-defects Task 1, 2026-12-30)

- [x] Verified each finding against current code before changing anything (line
      numbers in the plan/audit had drifted, but all six still reproduced as
      described):
      - F38: `EnqueueSync` responded `job_id`; `SyncJob.fromJson` reads `json['id']`.
      - F49: `app_model.dart` defaulted `syncStatus`/`lastSyncAt` to `'synced'`/null;
        `grep -rn "sync_status\|last_sync_at"` across `backend/internal` found zero
        writers before this change.
      - F37: `SyncStatusService.getActiveSyncJobs` queried `status: 'processing'`
        server-side — a finished job (any terminal status) vanished from the response
        entirely, not just from `isSyncing`.
      - F48: confirmed by reading the guard, not just the comment —
        `_onSyncStatusChanged` sets `_lastLoadedAt = null`; `_evaluateAndLoad`'s
        `isStale` disjunct is `_lastLoadedAt != null && ...`, so nulling it sets that
        disjunct to **false**, and with `_lastLoadedAppId` still non-null and no app
        change, every disjunct is false — no reload.
      - F36: `grep -rn "current_wave\|progress_pct" backend/internal` (excluding
        `_test.go`) — zero hits outside tests. Confirmed there genuinely is no backend
        representation to wire up, not merely an unwired one.
      - F50: traced both reads — `dashboard_screen.dart`'s chip calls
        `DashboardProvider.setSelectedApp`; `data_loading_mixin.dart`'s
        `_evaluateAndLoad` reads `AppsProvider.selectedAppId` and calls
        `loadData(currentAppId)` unconditionally on a stale/sync-finish tick, which
        Dashboard's `loadData` forwarded straight into `setSelectedApp`.
- [x] F49/F37/F36 settled server+client together, per the plan's explicit warning:
      added the `ListApps` writer (`appSyncStatus`, `SetSyncJobRepo`) before loosening
      the client default; broadened `getRecentSyncJobs` (server-reachable data) before
      adding the `outcome` field that reads it; and for F36, verified there was no
      cheap path to Redis-overlay wave data from the list endpoint before deciding to
      remove the dead fields rather than invent a writer — recorded as "stop
      pretending" in `docs/DERIVATION_FINDINGS.md`.
- [x] F50 ownership decision made explicitly, not left implicit in the diff:
      `DashboardProvider` keeps "selected app" (it has an "All Apps" state
      `AppsProvider` cannot express); `DataLoadingMixin` gained
      `lastLoadWasAppSwitch` so the screen can tell a real switch from a
      refresh-in-place. No sync was added between the two providers — confirmed by
      re-reading the diff for exactly that anti-pattern before committing.
- [x] Required mutations run, each confirmed failing with the right symptom, then
      reverted and confirmed `git status --porcelain` clean before moving on:
      1. F38 key reverted to `job_id`-only →
         `TestQueueSync_EnqueueSync_ResponseHasIDKeyClientReads` failed naming the
         missing `"id"` key, not something incidental.
      2. F49 server-side writer block removed from `ListApps` →
         `TestAppHandler_ListApps_SyncStatus` and `_SyncStatusNeverSynced` both failed
         naming `sync_status` directly (`sync_status = "", want "synced"` /
         `"failed"` / `"never"`) — proves the test covers the server half.
      3. F48's `_forceReload` reverted to the original `_lastLoadedAt = null` →
         `data_loading_mixin_sync_finish_test.dart` failed (`Expected: <2> Actual:
         <1>` — the post-sync reload never ran).
      4. (Extra, not in the required three but matching the same discipline) F50's
         `loadData` reverted to unconditional `setSelectedApp(appId)` →
         `dashboard_app_filter_survives_staleness_test.dart` failed with the exact
         revert (`Expected: app2, Actual: app1`).
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green (every package `ok`, including the three new/updated test files).
- [x] `flutter analyze && flutter test` from `frontend-flutter/` — `flutter analyze`:
      "No issues found!"; `flutter test`: 197 passed, 1 pre-existing skip, 0 failures.
- [x] No testify — all new Go assertions are stdlib `t.Errorf`/`t.Fatalf`.
- [x] No HTTP status code or `error.message` changed anywhere in this diff (grep of
      the diff for `apierror.WriteStatus` calls: none added, none modified).
- [x] No SSH, no `docker`, no live database or Redis — local source and `go`/
      `flutter` test runs only.
- [x] `docs/OPEN_WORK.md` (§1a, six rows moved out, header counts updated),
      `docs/DERIVATION_FINDINGS.md` (six Status cells flipped to ✅ FIXED with
      evidence), `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md` (this
      entry) all updated.
- [x] No attribution/session trailers added to any file or the commit message.

## Fix: figures that are not measurements (F67, F68, F64, F58, F62, F63 — user-visible-defects Task 2, 2026-12-30)

- [x] Located each finding by name/construct, not by the audit's line numbers (which
      had drifted) — re-read every cited file before changing it.
- [x] F67 — confirmed `NewTransactionWithFees` (the only writer of `TaxOnFeesCents`)
      has zero production callers via `grep -rn "NewTransactionWithFees("`, and that
      Shopify's Partner API response parsing (`shopify_partner_client.go`) has no
      tax-on-fees field to derive one from. Decision made and recorded: removed the
      display (`total_tax_on_fees_cents`) rather than invent a writer with no real
      data source. `GetTierBreakdown`'s hypothetical `tax_on_fees_cents` (explicit
      `tax_rate`, not a measurement) was confirmed as a different, unaffected code path.
- [x] F68 — read `docs/derivations/earnings-and-fees.md` and `reports-layer.md`
      before deciding, per the task instructions. The derivation already concludes
      (⑱) no independent source exists for any of the three reconciliation buckets in
      this system, so "make it prove something" was not available; "state plainly
      what it can/cannot prove" was the only applicable branch of the plan's
      decision. Fixed the overclaiming copy (handler doc comment,
      `ledger_recon_screen.dart` verdict/explainer) without touching the actual
      identity or any figure.
- [x] F64 — confirmed the circularity directly: `expectedPct :=
      snapToTierRate(res.Months[idx].EffectiveFeePct)` in `fee_shared.go` compared
      the observed rate against itself. Found the independent source the plan's
      phrasing pointed at: the app's own configured `RevenueShareTier`, already
      present and already surfaced as `tier_source: "override"` by `resolveTier`.
      Wired it through `buildFeeAudit` as `tierIsIndependent`.
- [x] F58 — confirmed the bare `continue` on a `FindByAppID` error in
      `ledger_reconciliation_report_handler.go`'s per-month loop, dropping the month
      from the response with no trace.
- [x] F62 — confirmed `buildActivationReport` takes no date-range argument at all and
      `GetActivation` never reads `from`/`to`, while `activation_provider.dart`
      resolved a date range and sent it on every load. Confirmed via the sibling
      Installs report's own doc comment that "all-time" is the deliberate design here,
      not an oversight — informed the removal decision over inventing a windowed mode.
- [x] F63 — verified the "generic error, undocumented" half of the claim against the
      actual code: all 21 CSV-export screens show a named, specific message already.
      That half of the finding is stale and is recorded as such rather than
      "fixed" — no code change was needed or made for it. The cancel-token half was
      independently verified true for all 21 providers (the audit sampled 10) and fixed
      for all 21, not just the sampled subset.
- [x] Required mutations run, each confirmed failing with the right symptom, then
      reverted and confirmed `git status --porcelain` clean before moving on:
      1. F58 reverted to the old bare `continue` →
         `TestRecon_FailedMonthQuery_f58` failed: `months = [], want exactly 1 row —
         the failed month must still appear, not be dropped`.
      2. F67 reverted (added `total_tax_on_fees_cents` back to the response map) →
         `TestFeeSummary_NoTaxOnFeesField_f67` failed naming the reintroduced field.
      3. F64 reverted (dropped the `if tierIsIndependent` branch) →
         `TestMonthlyFees_DetectsActualTierAndFlagsMismatch` and
         `TestMonthlyFees_SteadyOvercharge_f64` both failed, each showing the old
         self-referential `expected_cut_cents`/`fee_guard_ok` values.
      4. F62 reverted (a `git checkout` of `activation_provider.dart`, which also
         reverted F63's cancel-token fix on that one file as a side effect) →
         `activation_provider_no_date_params_test.dart` failed to compile (the
         service's `from`/`to` params no longer exist) and
         `csv_export_cancel_token_test.dart` failed naming the file — both guards
         caught it independently.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green (every package `ok`).
- [x] `flutter analyze && flutter test` from `frontend-flutter/` — `flutter analyze`:
      "No issues found!"; `flutter test`: 204 passed, 1 pre-existing skip, 0 failures.
- [x] No testify — all new Go assertions are stdlib `t.Errorf`/`t.Fatalf`.
- [x] No HTTP status code or `error.message` changed anywhere in this diff.
- [x] No SSH, no `docker`, no live database or Redis — local source and `go`/
      `flutter` test runs only.
- [x] `docs/OPEN_WORK.md` (§1a, six rows moved out, header counts updated 18→12 /
      41→35 / 29→23 OPEN), `docs/DERIVATION_FINDINGS.md` (six Status cells updated —
      four ✅ FIXED, one 🟡 PARTIAL→FIXED-partial for F63's stale half, one 🟡 PARTIAL
      for F68 since the underlying tautology is intentionally unresolved),
      `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md` (this entry) all
      updated.
- [x] No attribution/session trailers added to any file or the commit message.

## Fix: plans, tiers and what a customer was charged (F29, F47, F66, F28-partial — user-visible-defects Task 3, 2026-12-30)

- [x] F29 — established `organization.PlanTier` as authoritative from the code (ADR-034,
      every org-scoped gate, the single remaining `users.PlanTier` reader) before
      changing anything, per the task's explicit requirement. Fixed by syncing
      `organization.PlanTier` to every org the paying user OWNS, never one they merely
      belong to.
- [x] F47 — repo-owner-approved schema change (migration `000063`), `ExpectedSchemaVersion`
      bumped 62→63 in the same commit, forward-only, no existing rows altered.
      `organizations.plan_tier`'s own CHECK was checked first and already allowed
      STARTER (migration `000036`) — the two tables did not actually disagree, as the
      task asked to verify.
- [x] F66 — verified the field-name mismatch against the live backend response shape
      (`fee_handler.go`'s `ListAvailableTiers`) before fixing the client, rather than
      guessing which side should change; fixed the client (lower blast radius, response
      shape used by three other endpoints with the same convention).
- [x] F21 — re-verified rather than re-fixed: the one live consumer of the static
      fallback was checked and found to already be safe (F143), per the task's explicit
      note that a previous fix may have already closed the dangerous half. No code
      change made; recorded as re-verified in `docs/DERIVATION_FINDINGS.md`.
- [x] F28 — verified the claim's accuracy before acting: read the actual Partner API
      GraphQL queries and confirmed no plan-name field exists anywhere in them, so
      `PlanName` staying empty is permanent, not a bug to fix. Fixed the fixable half
      (MRR-by-Plan/Retention-by-Plan grouping) by reusing the existing `planLabeler`
      already used by three sibling reports. Left the `?plan=` filter and the Flutter
      dropdown open rather than guessing at a larger repository/serialization change —
      recorded in `docs/OPEN_WORK.md` and `docs/DERIVATION_FINDINGS.md`.
- [x] F31 — re-verified the claim (confirmed no PAID_OUT writer exists anywhere) and
      stopped rather than implementing `future.md`'s documented fix, since that fix
      alters earnings/rebuild logic (CLAUDE.md §6) and no owner confirmation for it was
      given in this task's brief. Left open, recorded in both tracking docs.
- [x] Required mutations run, each confirmed failing with the right symptom, then
      reverted and confirmed `git status --porcelain` clean before moving on:
      1. F29's fix (`syncOwnedOrgsPlanTier` call replaced with `return nil`) →
         `TestPaidUpgradeGrantsOrgEntitlement` failed: `org ... PlanTier = FREE, want
         PRO — a paid upgrade granted no org-level entitlement`.
      2. F47's migration (STARTER removed from the CHECK, back to `('FREE', 'PRO')`) →
         `TestUsersPlanTierCheckAllowsStarter` failed.
      3. F66's field-name fix (factory reverted to `name`/`rate_pct` only) →
         `RevenueShareTier.fromJson parses the live /api/v1/tiers response shape`
         failed: `Expected: 'Small Developer', Actual: ''`.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green (every package `ok`).
- [x] `flutter analyze && flutter test` from `frontend-flutter/` — `flutter analyze`:
      "No issues found!"; `flutter test`: 206 passed, 1 pre-existing skip, 0 failures.
- [x] No testify — all new Go assertions are stdlib `t.Errorf`/`t.Fatalf`.
- [x] No HTTP status code or `error.message` changed anywhere in this diff.
- [x] No SSH, no `docker`, no live database or Redis — local source and `go`/
      `flutter` test runs only. The migration is a file, never applied.
- [x] `DATABASE_SCHEMA.md`, `docs/ER_current.puml`, `docs/OPEN_WORK.md` (§1a: three rows
      moved out as FIXED, F28's row updated to PARTIAL with the narrower remaining
      scope, counts updated 35→32 / 23→20 OPEN), `docs/DERIVATION_FINDINGS.md` (six
      Status cells updated — three FIXED, F28 OPEN to PARTIAL, F21/F31 re-verified
      PARTIAL unchanged), `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md`
      (this entry) all updated.
- [x] No attribution/session trailers added to any file or the commit message.

## Fix: numbers that are wrong, not missing (F16, F22, F27-partial, F30, F35-partial, F57-partial — user-visible-defects Task 4, 2026-12-30, LAST TASK)

- [x] F16/F30 — verified the claim is current (both rows still OPEN against
      `ledger_service.go:264-267,322` / `plan_label.go:24-33` before changing anything),
      confirmed they are one defect by reading both files' dependency on
      `basePriceCents`. Fixed at the source (`modalRecurringPriceCents`) rather than in
      `plan_label.go`, per the task's instruction that a new price source — not a new
      label rule — was needed.
- [x] F22 — re-derived the finding from `metrics_engine.go`/`ledger_service.go` rather
      than trusting the row's framing; found the real defect narrower than described
      (the `TotalMRRCents` gate alone, not CHURNED "leaving the numbers entirely" — it
      was never supposed to be in the other two). Fixed by gating on `RiskState`, not
      `Status`, per `risk-and-cancel-trap.md`'s own position that CHURNED money is
      deliberately uncounted everywhere.
- [x] F27 — decision recorded (refuse, not convert or split) and applied to the two
      report handlers `money-and-currency.md` had already diagnosed (MRR, Earnings).
      Verified this is narrower than the original finding's claim ("Revenue at Risk,
      Churn, Retention and Earnings") and said so rather than silently matching scope to
      the fix — ~14 other handlers remain unfixed, recorded in both tracking docs.
- [x] F35 — wired `AsOf` through the two backend KPI endpoints per the task's explicit
      priority ("ship F35 first" if only part of Task 4 lands). Did not attempt the
      Flutter rendering half or the other ~20 report endpoints — recorded as open rather
      than claimed.
- [x] F57 — made the widget's claim match reality (`autoRetrying` flag) instead of
      building 24 real timers to match the old claim; the latter is a materially larger
      change this task did not attempt, recorded as open.
- [x] No schema change needed for any of the six findings — nothing escalated for
      CLAUDE.md §6 confirmation this round.
- [x] For every changed figure, stated what a user sees before and after the next sync
      (F16/F30/F22: one-time correction on the next sync; F27: not sync-dependent,
      re-evaluated per request; F35/F57: not a derived figure, no sync interaction) —
      see `IMPLEMENTATION_LOG.md` and the full task report.
- [x] Required mutations run, each confirmed failing with the right symptom, then
      reverted and confirmed `git status --porcelain` clean before moving on:
      1. F22's fix reverted (`!sub.RiskState.IsChurned()` → `sub.IsActive()`) →
         `TestRebuild_TotalMRRReconcilesWithActiveAndAtRisk` failed: `TotalMRRCents =
         7000, want 3000 (ActiveMRRCents + RevenueAtRiskCents) — got a figure that
         disagrees with its own published parts by 4000, the churned store's MRR`.
      2. F35's fix reverted (`AsOf: latestDate` removed from `aggregateSnapshots`) →
         `TestGetPeriodMetrics_AsOfIsLatestSnapshotDate` failed: `AsOf = 0001-01-01
         00:00:00 +0000 UTC, want the latest snapshot's date 2024-02-15, not PeriodEnd
         (2024-02-20)`.
      3. F27's fix reverted (native mixed-currency guard removed from
         `mrr_report_handler.go`'s `GetMRRReport`) →
         `TestMRR_MixedCurrencySubscriptionsNativeIs503` failed: `expected 503 ..., got
         200: {"currency":"USD","mrrCents":1000000,...}`.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
      green (every package `ok`).
- [x] `flutter analyze && flutter test` from `frontend-flutter/` — `flutter analyze`:
      "No issues found!"; `flutter test`: 209 passed, 0 failures.
- [x] No testify — all new Go assertions are stdlib `t.Errorf`/`t.Fatalf`.
- [x] No HTTP status code or `error.message` changed anywhere in this diff. New 503s
      (F27's native refusal) reuse the existing `SERVICE_UNAVAILABLE` code via
      `apierror.WriteStatus`/`WriteStatus`, a new message string for a new occurrence,
      not a changed one for an existing caller.
- [x] No SSH, no `docker`, no live database or Redis — local source and `go`/`flutter`
      test runs only. No migration written.
- [x] `docs/OPEN_WORK.md` (§1a: three rows — F16, F22, F30 — moved out as FIXED; F27 and
      F35 updated from OPEN to PARTIAL with the narrower remaining scope stated; F57's
      PARTIAL row updated; counts updated 32→29 total / 20→15 OPEN / 12→14 PARTIAL;
      section header 9→6), `docs/DERIVATION_FINDINGS.md` (six Status cells updated —
      three ✅ FIXED, three 🟡 PARTIAL, each with the before/after-sync statement),
      `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md` (this entry) all
      updated.
- [x] No attribution/session trailers added to any file or the commit message.

## Fix two Critical findings on Task 4 (tie-break reversion, F22 re-scoped) — 2026-12-30

- [x] Critical 1: worked out why "ties broken toward the more recent amount" reintroduces
      F16 for a 1-vs-1 tie (exactly two recurring charges — a tie by construction — where
      the more recent one is a mid-cycle proration, the most common real shape, not an
      edge case). Confirmed the Partner API has no field distinguishing a partial-period
      charge from a full one (`shopify_partner_client.go`'s `transactionNode`,
      `docs/derivations/money-and-currency.md`). Chosen rule: break the tie toward the
      HIGHER amount (a proration is bounded below the full price). Stated failure mode: a
      genuine downgrade billed once at its new, lower price reads as the old higher price
      for one more billing cycle — self-healing, accepted as less harmful.
- [x] Required tests added directly on `modalRecurringPriceCents`: 1-vs-1 prorated
      (decisive — fails under the reverted recency rule), 1-vs-1 genuine upgrade, a single
      charge, zero positive recurring charges, and the chosen rule's own edge case
      (1-vs-1 genuine downgrade, pinned as an accepted limitation, not a bug).
- [x] Mutation 1 (decisive): restored the recency tie-break →
      `TestModalRecurringPriceCents_OneVsOne_Prorated` failed: `modalRecurringPriceCents =
      980, want 2900 (the full price) — the more recent prorated charge (980) won instead,
      reintroducing F16 for the most common real shape: a new subscription's second
      charge`. Reverted; `git status --porcelain` on `ledger_service.go` showed only the
      intended (non-mutation) diff before committing.
- [x] Critical 2: confirmed (not assumed) that `CalculateActiveMRR`/`CalculateRevenueAtRisk`
      already excluded CHURNED before this task (`metrics_engine.go:20-40`, unchanged).
      Traced `LedgerRebuildResult.TotalMRRCents`'s only path: `SyncResult.TotalMRRCents` is
      discarded by `SyncHandler.SyncApp` (`sync.go:160-167`) before any HTTP response is
      written; zero migration columns named `total_mrr`; zero `frontend-flutter`
      references. `handler/metrics.go`'s `total_mrr_cents` is a different value (summed
      from `ActiveMRRCents`) and never carried this bug. Conclusion: F22 was never
      user-visible. Kept the fix (harmless, internally correct); moved
      `docs/DERIVATION_FINDINGS.md`'s F22 row from S2 to S3 and marked it corrected twice,
      with what each correction got wrong; updated `docs/OPEN_WORK.md`'s Task 4 summary.
- [x] Mutation 2: skipped, as instructed — the honest outcome for Critical 2 is
      documentation-only (no behavior changed), so there is no new assertion to mutate
      against. `TestRebuild_TotalMRRReconcilesWithActiveAndAtRisk`'s pre-existing mutation
      (gate reverted to `sub.IsActive()`) still demonstrates the internal fix is real — it
      was never evidence of user-visibility and is not claimed as such here.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green,
      every package `ok`, 1399 `--- PASS`, 0 `--- FAIL` (counted with `-v`).
- [x] `flutter analyze && flutter test` from `frontend-flutter/` — "No issues found!";
      209 passed, 0 failures (unaffected by this round — no Flutter files touched).
- [x] No testify — all new Go assertions are stdlib `t.Errorf`.
- [x] No schema change. No SSH, no `docker`, no live database or Redis.
- [x] `docs/OPEN_WORK.md`, `docs/DERIVATION_FINDINGS.md`, `docs/derivations/
      plan-and-price.md`, `docs/derivations/ledger-rebuild.md`, `docs/derivations/
      risk-and-cancel-trap.md`, `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md`
      (this entry) all updated.
- [x] No attribution/session trailers added to any file or the commit message.

## Webhook Deliveries — Part 2/3: list endpoint, Razorpay + body-read-failure recording (2027-01-01)

- [x] `GET /api/v1/apps/{appID}/webhook-deliveries` implemented (`WebhookDeliveryListHandler`),
      mounted in `router.go` beside the other app-scoped report routes, auth + org-scoped via
      the same `resolveAppFromRequest` every sibling handler uses.
- [x] `?from&to&status&source` filter at the repository layer (`WebhookDeliveryFilter`, plain
      `AND` predicates on the existing `app_id = $1` equality — never `OR`); `?limit&offset`
      page the JSON rows only, after the headline `totalInRange`/`failedInRange`/`successRate`
      are computed over the full filtered set.
- [x] Tenancy: a delivery with `AppID` nil is never returned through the app-scoped endpoint,
      by construction (`FindByAppID` refuses `uuid.Nil`; `WHERE app_id = $1` cannot match
      `NULL`). Proven end-to-end by `TestListDeliveries_NilAppDeliveryNeverReturned`.
- [x] Cross-tenant: `TestListDeliveries_CrossOrgAppReturns404` — another org's app 404s.
- [x] Razorpay instrumented: `BillingHandler.HandleWebhook` now records every delivery via the
      shared, provider-agnostic `recordWebhookDelivery` helper (extracted from `webhook.go`'s
      previously-hardcoded `"shopify"` recording path). Proven by
      `TestBillingHandler_HandleWebhook_RecordsRazorpayDelivery`.
- [x] Body-read failures recorded on both providers with the explicit `unknownWebhookTopic`
      marker, never a handler's own topic constant or an invented event name. Proven by
      `TestHandleWebhook_BodyReadFailure_RecordsUnknownTopic`,
      `TestHandleAppInstalled_BodyReadFailure_RecordsUnknownTopic`,
      `TestBillingHandler_HandleWebhook_BodyReadFailure_RecordsUnknownTopic`.
- [x] Retention: `webhook_deliveries`' pruner (registered in part 1) confirmed still covers
      the table (`TestEveryTableIsEitherPrunedOrExemptWithAReason` green); the retention
      window (shared `AUDIT_RETENTION_DAYS` config, default 0 = keep forever) documented in
      `DATABASE_SCHEMA.md`'s new `webhook_deliveries` section, which part 1 had not added.
- [x] Mutation 1: removed `resolveAppFromRequest`'s ownership comparison (`app_lookup.go`) →
      `TestResolveAppFromRequest_CrossOrg_Returns404` AND
      `TestListDeliveries_CrossOrgAppReturns404` both failed. Reverted; `git status --porcelain`
      showed only the intended diff afterward.
- [x] Mutation 2: re-hardcoded `recordWebhookDelivery`'s provider to the literal `"shopify"`
      (`webhook.go`) → `TestBillingHandler_HandleWebhook_RecordsRazorpayDelivery` failed on the
      Provider assertion (`Provider = "shopify", want "razorpay"`); no other test in the suite
      was affected. Reverted; tree clean.
- [x] `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green,
      every package `ok`.
- [x] No testify — all new Go assertions are stdlib `t.Errorf`/`t.Fatalf`.
- [x] No new migration (part 1's schema is final for this feature). No raw payload or header
      ever stored or returned — `payload_summary`/`error_message` reuse part 1's redaction.
- [x] Nothing touched in `frontend-flutter/` or `frontend/app/` (part 3's scope).
- [x] `DATABASE_SCHEMA.md`, `IMPLEMENTATION_LOG.md`, `prompts.md`, `TEST_PLAN.md`,
      `verification.md` (this entry) updated.
- [x] No attribution/session trailers added to any file or the commit message.
