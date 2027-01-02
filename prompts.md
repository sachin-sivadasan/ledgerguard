# Prompts Log – LedgerGuard

## Format
```
### [YYYY-MM-DD] Prompt Title
**Original:**
> User's original prompt

**Improved:**
> Enhanced version executed

**Result:**
- Files changed
- Commit hash
```

---

## Log

### [2027-01-01] Webhook Deliveries — Part 2/3: list endpoint, Razorpay + body-read-failure recording
**Original:**
> Build part 2 of 3 of a feature in the LedgerGuard repo... [list endpoint
> `GET /api/v1/apps/{appID}/webhook-deliveries` with from/to/status/source filters and
> paging, matching the existing report handlers' shape; close two recording gaps part 1
> reported (Razorpay not instrumented, hardcoded provider; body-read failures not
> recorded); confirm retention covers the table]

**Improved:**
> (as given — already specified the tenancy requirement for the list endpoint, the
> server-side success-rate computation over the full filtered range rather than the
> returned page, the exact two mutations, and the test/doc requirements.)

**Result:**
- Added `WebhookDeliveryListHandler` (`GET /api/v1/apps/{appID}/webhook-deliveries`),
  mounted in `router.go` beside the other app-scoped report routes, ownership-checked
  via `resolveAppFromRequest` like every sibling handler.
- Changed `WebhookDeliveryRepository.FindByAppID`'s signature from a `limit int` to a
  `WebhookDeliveryFilter` (From/To/Status/Provider), built as additional `AND`
  predicates on the Postgres adapter's existing `app_id = $1` equality — never `OR`.
- Extracted `webhook.go`'s hardcoded-`"shopify"` recording path into a
  provider-agnostic `recordWebhookDelivery` helper, wired into `BillingHandler.
  HandleWebhook` (Razorpay) — part 1's first reported gap — with the topic parsed
  from the event body.
- Added body-read-failure recording (part 1's second reported gap) on both
  providers, using an explicit `unknownWebhookTopic = "unknown"` marker rather than a
  handler's own topic constant or an invented event name.
- Confirmed `webhook_deliveries`' retention pruner (already registered in part 1)
  shares the process-wide `AUDIT_RETENTION_DAYS` config value; documented that in
  `DATABASE_SCHEMA.md`'s new `webhook_deliveries` section (part 1 had not added one).
- Mutations run and reverted: removing the ownership check failed the cross-org
  tests by name; re-hardcoding the provider failed the Razorpay test by name.
  `git status --porcelain` clean after each revert.
- `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
  green.
- `DATABASE_SCHEMA.md`, `IMPLEMENTATION_LOG.md`, `prompts.md` updated.
- Report: `.superpowers/sdd/webhook-deliveries-2-report.md`.

### [2026-05-18] Fix Silent $0 Dashboard When Postgres Is Down
**Original:**
> Implement the following plan: Fix: Silent $0 Dashboard When Postgres Is Down — distinguish DB errors from not-found in backend, add service-unavailable dashboard state with auto-retry in frontend.

**Improved:**
> Fix silent $0 dashboard and false "No data yet" states when Postgres is unreachable. (1) Backend auth middleware: return 503 instead of 500 for DB connection errors; (2) Backend app_lookup.go: distinguish sentinel not-found errors (→ 404) from DB errors (→ 503) via `isNotFoundError()` helper; (3) Frontend Bloc app (`frontend/app/`): add `ServiceUnavailableException`, `DashboardServiceUnavailable` state, auto-retry (3×, 15s); (4) Frontend Provider app (`frontend-flutter/`): rethrow 503 from `OrgService.listOrganizations()`, add `isServiceUnavailable` to OrganizationProvider/AppsProvider/DashboardProvider, intercept at `AppShell` level to show cloud_off UI on all screens; (5) Fix existing test mocks using generic `errors.New("not found")` to use sentinel errors.

**Result:**
- 22 files changed (2 new, 20 modified)
- Commit `f57914b`

---

### [2026-05-09] Persist Org + Default App Selection via Backend Preferences
**Original:**
> Wire backend user_preferences endpoints (selected-org, default-app) to frontend OrganizationProvider and AppsProvider so selection persists across sessions.

**Improved:**
> Wire frontend providers to backend `user_preferences` table for org/app persistence. (1) Create `UserPreferencesService` with GET/PUT for selected-org and default-app; (2) `OrganizationProvider.loadOrganizations()` resolves saved org before auto-selecting first; (3) `AppsProvider.loadApps()` resolves saved app, adds `selectedAppId` getter and `setSelectedApp()` method; (4) `DataLoadingMixin` uses `selectedAppId` instead of `apps.first.id`; (5) Wire service in `main.dart`; (6) PlantUML sequence diagram.

**Result:**
- 7 files changed (1 new service, 1 new diagram, 5 modified)

---

### [2026-05-08] Migrate from Numeric Shopify App IDs to Internal UUIDs
**Original:**
> Implement the UUID migration plan: Backend shared resolveAppFromRequest(), frontend UUID as canonical ID, backend UUID-only enforcement, documentation.

**Improved:**
> Migrate from numeric Shopify app IDs to internal UUIDs across full stack. (1) Create unified `resolveAppFromRequest()` replacing 5 duplicate helpers and 4 duplicate GID constants across 13 handlers; (2) Frontend `ShopifyApp.id` = UUID, add `shopifyId` for display, remove `_idToUuid` mapping hack in SyncStatusProvider; (3) Enforce UUID-only in backend, reject numeric IDs with 400; (4) Update all handler tests to use UUIDs in URL params.

**Result:**
- ~18 files changed across 3 commits
- Commits `ee6f1bc`, `9ede232`, `c3b4daa`

### [2026-05-08] Fix Flutter Provider Data-Loading Bugs
**Original:**
> Implement the following plan: Fix Flutter Provider Data-Loading Bugs (DataLoadingMixin, CancelToken, LgErrorState, DemoModeCoordinator, bootstrap chain fix, screen migration)

**Improved:**
> Fix 6 recurring data-loading bugs across the Flutter Provider frontend: (1) Replace side effects in build() with listener-based DataLoadingMixin; (2) Remove fragile _wasDemoMode (7 screens) and hasAttemptedLoad (2 providers) one-shot booleans; (3) Add LgErrorState widget with retry for error recovery; (4) Add CancelToken to ApiClient, all 8 services, and all 9 providers for request cancellation; (5) Fix bootstrap chain in app.dart by removing _orgLoaded/_appsLoaded booleans; (6) Centralize 9 individual setDemoMode() calls with DemoModeCoordinator.

**Result:**
- 3 new files: `data_loading_mixin.dart`, `lg_error_state.dart`, `demo_mode_coordinator.dart`
- 30 modified files across api_client, 8 services, 9 providers, 8 screens, app.dart, main.dart, settings_screen
- Commit `11c0c7b`

### [2026-05-08] Whale Persona (~1M Transactions) + Usage Charges Admin UI
**Original:**
> Implement the plan: Add Whale Persona (~1M Transactions) + Usage Charges Admin UI

**Improved:**
> Add a "Whale Partner" persona (org 1005) to mock-shopify-api for load testing: 5 apps, 50K shops, ~1M transactions generated programmatically from a compact YAML `generated` block. Implement DataStore.expand_generated() with deterministic seeded RNG. Add per-org transaction caching to TransactionResolver. Add usage charges table + form to admin UI (persona.erb). Cap subscriptions table at 200 rows. Add cache invalidation to all data-modifying routes.

**Result:**
- `mock-shopify-api/data/whale.yml` (NEW) — whale persona definition
- `mock-shopify-api/data/personas.yml` — org 1005 entry
- `mock-shopify-api/lib/data_store.rb` — expand_generated(), stats() update
- `mock-shopify-api/lib/transaction_resolver.rb` — transaction caching
- `mock-shopify-api/lib/graphql_handler.rb` — invalidate_transaction_cache()
- `mock-shopify-api/views/persona.erb` — usage charges UI + subscription cap
- `mock-shopify-api/app.rb` — usage charges route + cache invalidation
- `IMPLEMENTATION_LOG.md` — entry added
- `prompts.md` — prompt logged

### [2026-05-08] Fix Flutter: Org Header Not Sent + Disable Demo Mode by Default
**Original:**
> Implement the plan: Fix Flutter org header not sent + disable demo mode by default

**Improved:**
> Fix two Flutter frontend issues: (1) X-Org-Id header never sent because loadOrganizations() is never called on app startup — add auth listener in app.dart that triggers the org load chain on login; (2) All 10 data providers default to demoMode=true — change to false so new users get live mode by default. Update settings toggle subtitle.

**Result:**
- `frontend-flutter/lib/app.dart` — auth listener + org load on startup
- 10 provider files — `_demoMode = false`
- `frontend-flutter/lib/screens/settings/settings_screen.dart` — updated subtitle
- `IMPLEMENTATION_LOG.md` — entry added
- `prompts.md` — prompt logged

### [2026-05-08] Fix 500 on POST /integrations/shopify/token
**Original:**
> 500 86B on POST /api/v1/integrations/shopify/token

**Improved:**
> Investigate and fix the 500 error on POST /api/v1/integrations/shopify/token. The error is caused by NewPartnerAccount() not setting OrgID, violating the NOT NULL FK constraint from migration 000037. Fix the entity constructor, add OrgContextMW to the token routes, resolve org in the OAuth callback via memberRepo, and update tests.

**Result:**
- `backend/internal/domain/entity/partner_account.go` — added orgID param
- `backend/internal/interfaces/http/handler/manual_token.go` — org from context
- `backend/internal/interfaces/http/handler/oauth.go` — memberRepo + org resolution
- `backend/internal/interfaces/http/router/router.go` — OrgContextMW on token routes
- `backend/internal/interfaces/http/middleware/org_context.go` — SetOrgContext helper
- `backend/cmd/server/main.go` — wire memberRepo into OAuthHandler
- Tests updated, all passing

### [2025-02-26] Initial Setup
**Original:**
> init local first / origin git@github.com:sachin-sivadasan/ledgerguard.git

**Improved:**
> Initialize local git repository, create .gitignore, add remote origin, commit documentation files (PRD.md, TAD.md, DATABASE_SCHEMA.md, CLAUDE.md)

**Result:**
- Initialized git repo
- Created .gitignore
- Added remote origin
- Initial commit with docs

### [2026-02-26] Initialize Go Backend
**Original:**
> Initialize Go backend project. Requirements: Clean Architecture folder structure, PostgreSQL connection, Migration setup, Basic health endpoint, Initialize TEST_PLAN.md. Do NOT implement business logic yet.

**Improved:**
> Initialize Go backend project with:
> 1. Create Clean Architecture folder structure (cmd/server, internal/domain, internal/usecase, internal/repository, internal/delivery/http, internal/service, pkg, migrations)
> 2. Initialize Go module (github.com/sachin-sivadasan/ledgerguard)
> 3. Add dependencies: chi router, pgx (PostgreSQL driver), golang-migrate
> 4. Create config loader from environment variables
> 5. PostgreSQL connection pool with health check
> 6. Migration setup with golang-migrate (infrastructure only)
> 7. Basic HTTP server with /health endpoint
> 8. Create TEST_PLAN.md with test scenarios
> 9. Write tests for health endpoint (TDD)
> 10. No business logic, domain entities, or usecases

**Result:**
- Created backend/ folder structure
- go.mod with chi, pgx, golang-migrate
- internal/infrastructure/config/config.go
- internal/infrastructure/database/postgres.go
- internal/infrastructure/database/migrate.go
- internal/delivery/http/health.go + health_test.go
- internal/delivery/http/router.go
- cmd/server/main.go
- TEST_PLAN.md
- All tests passing

### [2026-02-26] Refactor to DDD Architecture
**Original:**
> backend should be in domain driven architecture

**Improved:**
> Refactor backend from Clean Architecture to Domain-Driven Design (DDD) folder structure:
> 1. Restructure to: cmd/, internal/domain/, internal/application/, internal/infrastructure/, internal/interfaces/
> 2. Domain layer: entity/, valueobject/, service/, repository/ (interfaces)
> 3. Application layer: service/ (use cases), dto/
> 4. Infrastructure layer: config/, persistence/, external/
> 5. Interfaces layer: http/handler/, http/middleware/, http/router/
> 6. Move existing health endpoint code to new structure
> 7. Update TAD.md and DECISIONS.md with architecture change
> 8. Keep all tests passing

**Result:**
- Restructured to DDD: domain/, application/, infrastructure/, interfaces/
- Moved health handler to interfaces/http/handler/
- Moved router to interfaces/http/router/
- Moved database to infrastructure/persistence/
- Updated TAD.md with DDD structure
- Added ADR-005 for DDD decision
- Updated CLAUDE.md with new folder structure
- All tests passing (3/3)

### [2026-02-26] Firebase Auth Middleware
**Original:**
> Implement Firebase ID token verification middleware. Verify Firebase token, Extract firebase_uid, Auto-create user if first login, Assign OWNER role by default. Write tests first. Update DATABASE_SCHEMA.md.

**Improved:**
> Implement Firebase Authentication middleware:
> 1. Create User entity in domain/entity (ID, FirebaseUID, Email, Role, PlanTier, CreatedAt)
> 2. Create Role, PlanTier value objects in domain/valueobject
> 3. Create UserRepository interface in domain/repository
> 4. Create PostgresUserRepository in infrastructure/persistence
> 5. Create FirebaseAuthService in infrastructure/external
> 6. Create AuthMiddleware in interfaces/http/middleware
> 7. Write tests first (TDD): mock Firebase client, test token extraction, user creation
> 8. Add first SQL migration (000001_create_users_table)
> 9. Update DATABASE_SCHEMA.md and TEST_PLAN.md

**Result:**
- domain/entity/user.go - User entity
- domain/valueobject/role.go - Role (OWNER, ADMIN)
- domain/valueobject/plan_tier.go - PlanTier (FREE, PRO)
- domain/service/auth_service.go - AuthTokenVerifier interface
- domain/repository/user_repository.go - UserRepository interface
- infrastructure/persistence/user_repository.go - PostgreSQL implementation
- infrastructure/external/firebase_auth.go - Firebase Admin SDK integration
- interfaces/http/middleware/auth.go + auth_test.go - Auth middleware (6 tests)
- migrations/000001_create_users_table.up.sql / .down.sql
- Updated DATABASE_SCHEMA.md with migrations section
- Updated TEST_PLAN.md with auth test scenarios
- All tests passing (9/9)

### [2026-02-26] Config File Support
**Original:**
> read it from config file

**Improved:**
> Add config file support to configuration loader:
> 1. Support YAML config file (config.yaml)
> 2. Load order: defaults → config file → environment variables (env vars override)
> 3. Add config file path via -config flag or CONFIG_PATH env var
> 4. Add Firebase credentials path to config
> 5. Write tests for config loading (TDD)
> 6. Create config.example.yaml template
> 7. Update .gitignore for local config files

**Result:**
- infrastructure/config/config.go - YAML file loading with env override
- infrastructure/config/config_test.go - 5 tests
- config.example.yaml - Template with all options
- Updated main.go with -config flag and CONFIG_PATH env var
- Updated .gitignore for config.yaml, config.local.yaml
- All tests passing (14/14)

### [2026-02-26] Role-Based Access Middleware
**Original:**
> Implement role-based access middleware. Roles: OWNER, ADMIN. Restrict manual partner integration to ADMIN only. Add tests.

**Improved:**
> Implement role-based access control (RBAC) middleware:
> 1. Create RoleMiddleware in interfaces/http/middleware
> 2. Support multiple allowed roles per route
> 3. Return 403 Forbidden if user lacks required role
> 4. OWNER has all permissions (superset of ADMIN)
> 5. Create helper function RequireRoles(roles ...Role)
> 6. Write tests first (TDD)

**Result:**
- interfaces/http/middleware/role.go - RequireRoles middleware
- interfaces/http/middleware/role_test.go - 5 tests
- OWNER can access all routes (superset)
- ADMIN can only access ADMIN-allowed routes
- Updated TEST_PLAN.md with role middleware tests
- All tests passing (19/19)

### [2026-02-26] Shopify Partner OAuth Flow
**Original:**
> Implement Shopify Partner OAuth flow. - Redirect endpoint - Callback endpoint - Exchange code for access_token - Encrypt token before saving - Store partner_account. Write tests.

**Improved:**
> Implement Shopify Partner OAuth flow:
> 1. Create IntegrationType value object (OAUTH, MANUAL)
> 2. Create PartnerAccount entity
> 3. Create PartnerAccountRepository interface
> 4. Create PostgresPartnerAccountRepository implementation
> 5. Create AES-256-GCM encryption in pkg/crypto with tests
> 6. Create ShopifyOAuthService for token exchange with tests
> 7. Create OAuthHandler with StartOAuth and Callback endpoints
> 8. Add migration 000002_create_partner_accounts_table
> 9. Update config with Shopify and Encryption settings
> 10. Update router with OAuth routes
> 11. Write tests first (TDD)

**Result:**
- domain/valueobject/integration_type.go - IntegrationType (OAUTH, MANUAL)
- domain/entity/partner_account.go - PartnerAccount entity
- domain/repository/partner_account_repository.go - Repository interface
- infrastructure/persistence/partner_account_repository.go - PostgreSQL implementation
- infrastructure/external/shopify_oauth.go + shopify_oauth_test.go - OAuth service (3 tests)
- interfaces/http/handler/oauth.go + oauth_test.go - OAuth handlers (4 tests)
- pkg/crypto/aes.go + aes_test.go - AES-256-GCM encryption (5 tests)
- migrations/000002_create_partner_accounts_table.up.sql / .down.sql
- Updated config with Shopify and Encryption settings
- Updated router with OAuth routes (/api/v1/integrations/shopify/oauth, /callback)
- Updated TEST_PLAN.md with OAuth and encryption test scenarios
- Updated DATABASE_SCHEMA.md with partner_accounts migration
- All tests passing (24/24)

### [2026-02-26] Manual Partner Token Integration
**Original:**
> Implement manual partner token integration. - ADMIN only - Encrypt token - Mask token in API responses - Allow revoke

**Improved:**
> Implement manual Shopify Partner token integration (for development/testing):
> 1. Create ManualTokenHandler with endpoints:
>    - POST /api/v1/integrations/shopify/token - Add manual token (ADMIN only)
>    - GET /api/v1/integrations/shopify/token - Get token info (masked)
>    - DELETE /api/v1/integrations/shopify/token - Revoke token
> 2. Use existing AES-256-GCM encryption for token storage
> 3. Use existing PartnerAccount entity with IntegrationType = MANUAL
> 4. Mask token in responses (show only last 4 chars: `***...xxxx`)
> 5. Apply RequireRoles(ADMIN) middleware
> 6. Add Delete method to PartnerAccountRepository
> 7. Write tests first (TDD)
> 8. Update router, diagrams, documentation

**Result:**
- domain/repository/partner_account_repository.go - Added Delete method
- infrastructure/persistence/partner_account_repository.go - Added Delete implementation
- interfaces/http/handler/manual_token.go - ManualTokenHandler (AddToken, GetToken, RevokeToken)
- interfaces/http/handler/manual_token_test.go - 12 tests
- Updated router with /token routes (POST, GET, DELETE) with ADMIN middleware
- Updated TEST_PLAN.md with manual token test scenarios
- All tests passing (36/36)

### [2026-02-26] Fetch Apps from Partner API
**Original:**
> Fetch apps from Partner API. Allow user to select one app. Store selected app in apps table.

**Improved:**
> Implement Shopify Partner API app fetching and selection:
> 1. Create App entity in domain/entity
> 2. Create AppRepository interface and PostgreSQL implementation
> 3. Create migration 000003_create_apps_table
> 4. Create ShopifyPartnerClient in infrastructure/external for GraphQL API calls
> 5. Create AppHandler with endpoints:
>    - GET /api/v1/apps/available - Fetch apps from Partner API
>    - POST /api/v1/apps/select - Select and store an app
>    - GET /api/v1/apps - List user's tracked apps
> 6. Use decrypted partner token to call Shopify Partner API
> 7. Write tests first (TDD)
> 8. Update router, diagrams, documentation

**Result:**
- domain/entity/app.go - App entity
- domain/repository/app_repository.go - AppRepository interface
- infrastructure/persistence/app_repository.go - PostgreSQL implementation
- infrastructure/external/shopify_partner_client.go + tests - GraphQL client (4 tests)
- interfaces/http/handler/app.go + app_test.go - AppHandler (10 tests)
- migrations/000003_create_apps_table.up.sql / .down.sql
- Updated router with /apps routes
- Updated TEST_PLAN.md with app test scenarios
- Updated DATABASE_SCHEMA.md with apps migration
- All tests passing (50/50)

### [2026-02-26] Implement PartnerSyncService
**Original:**
> Implement PartnerSyncService. - Pull transactions (mock first) - Store transactions - Add 12-hour scheduler

**Improved:**
> Implement PartnerSyncService for transaction synchronization:
> 1. Create Transaction entity in domain/entity
> 2. Create ChargeType value object (RECURRING, USAGE, ONE_TIME, REFUND)
> 3. Create TransactionRepository interface and PostgreSQL implementation
> 4. Create migration 000004_create_transactions_table
> 5. Create SyncService in application/service with:
>    - SyncApp(appID) - Sync single app
>    - SyncAllApps(partnerAccountID) - Sync all apps for account
> 6. Create TransactionFetcher interface (mock for now)
> 7. Create SyncScheduler with 12-hour interval (00:00, 12:00 UTC)
> 8. Create SyncHandler for on-demand sync endpoints:
>    - POST /api/v1/sync - Sync all apps
>    - POST /api/v1/sync/{appID} - Sync specific app
> 9. Add FindByID to PartnerAccountRepository
> 10. Write tests first (TDD)
> 11. Update router, diagrams, documentation

**Result:**
- domain/valueobject/charge_type.go - ChargeType (RECURRING, USAGE, ONE_TIME, REFUND)
- domain/entity/transaction.go - Transaction entity
- domain/repository/transaction_repository.go - TransactionRepository interface
- domain/repository/partner_account_repository.go - Added FindByID method
- infrastructure/persistence/transaction_repository.go - PostgreSQL implementation with batch upsert
- infrastructure/persistence/partner_account_repository.go - Added FindByID implementation
- application/service/sync_service.go + sync_service_test.go - SyncService (5 tests)
- application/scheduler/sync_scheduler.go - 12-hour interval scheduler
- interfaces/http/handler/sync.go + sync_test.go - SyncHandler (6 tests)
- migrations/000004_create_transactions_table.up.sql / .down.sql
- Updated router with /sync routes
- Updated all mocks with FindByID method
- Updated TEST_PLAN.md with sync test scenarios
- Updated DATABASE_SCHEMA.md with transactions migration
- Updated ER_current.puml with transactions entity
- Updated SEQUENCE_current.puml with sync flow
- All tests passing (58/58)

### [2026-02-26] Implement Deterministic Ledger Rebuild
**Original:**
> Implement deterministic ledger rebuild.
> - Separate RECURRING and USAGE
> - Compute expected renewal date
> - Store last_recurring_charge_date

**Improved:**
> Implement deterministic ledger rebuild service:
> 1. Create Subscription entity in domain/entity (with last_recurring_charge_date, expected_next_charge_date, risk_state)
> 2. Create RiskState and BillingInterval value objects
> 3. Create SubscriptionRepository interface and PostgreSQL implementation
> 4. Create migration 000005_create_subscriptions_table
> 5. Create LedgerService in domain/service with:
>    - RebuildFromTransactions(appID) - Rebuild subscription state from transactions
>    - Separate RECURRING revenue (for MRR) from USAGE revenue
>    - Compute expected_next_charge_date based on billing_interval (MONTHLY +1 month, ANNUAL +1 year)
>    - Update last_recurring_charge_date from most recent RECURRING transaction
>    - Classify risk state based on days past due
> 6. Ensure deterministic: same input → same output
> 7. Write tests first (TDD)
> 8. Update diagrams, documentation

**Result:**
- domain/valueobject/risk_state.go - RiskState (SAFE, ONE_CYCLE_MISSED, TWO_CYCLES_MISSED, CHURNED)
- domain/valueobject/billing_interval.go - BillingInterval (MONTHLY, ANNUAL) with NextChargeDate()
- domain/entity/subscription.go - Subscription entity with risk classification
- domain/repository/subscription_repository.go - SubscriptionRepository interface
- infrastructure/persistence/subscription_repository.go - PostgreSQL implementation
- domain/service/ledger_service.go + ledger_service_test.go - LedgerService (8 tests)
- migrations/000005_create_subscriptions_table.up.sql / .down.sql
- Updated TEST_PLAN.md with ledger and risk tests
- Updated DATABASE_SCHEMA.md with subscriptions migration
- Updated ER_current.puml with subscriptions entity
- Updated SEQUENCE_current.puml with ledger rebuild flow
- All tests passing (66/66)

### [2026-02-26] Implement RiskEngine
**Original:**
> Implement RiskEngine.
> States: SAFE ONE_CYCLE_MISSED TWO_CYCLE_MISSED CHURNED
> Recalculate each sync.

**Improved:**
> Implement RiskEngine integration with sync flow:
> 1. Create RiskEngine in domain/service that encapsulates risk classification logic
> 2. Integrate with SyncService to recalculate risk after each sync
> 3. Risk states: SAFE, ONE_CYCLE_MISSED, TWO_CYCLES_MISSED, CHURNED
> 4. Trigger LedgerService.RebuildFromTransactions after each successful sync
> 5. Return risk summary in sync results
> 6. Write tests first (TDD)
> 7. Update documentation

**Result:**
- domain/service/risk_engine.go - RiskEngine service with classification methods
- domain/service/risk_engine_test.go - Comprehensive tests (12 test cases)
- application/service/sync_service.go - Added LedgerRebuilder interface, triggers rebuild after sync
- application/service/sync_service_test.go - Updated with mock LedgerRebuilder
- interfaces/http/handler/sync_test.go - Updated with mock LedgerRebuilder
- SyncResult now includes RiskSummary, RevenueAtRisk, TotalMRRCents
- Updated TEST_PLAN.md with RiskEngine test scenarios
- Updated IMPLEMENTATION_LOG.md with RiskEngine implementation
- All tests passing (88/88)

### [2026-02-26] Implement MetricsEngine
**Original:**
> Implement MetricsEngine.
> Compute: Renewal Success Rate, Active MRR, Revenue at Risk, Usage Revenue, Total Revenue
> Store daily snapshot.

**Improved:**
> Implement MetricsEngine for KPI computation and daily snapshots:
> 1. Create MetricsEngine in domain/service that computes:
>    - Renewal Success Rate = SAFE subscriptions / Total active subscriptions
>    - Active MRR = Sum of MRR from SAFE subscriptions only
>    - Revenue at Risk = MRR from ONE_CYCLE_MISSED + TWO_CYCLES_MISSED
>    - Usage Revenue = Sum of USAGE transactions (12-month window)
>    - Total Revenue = RECURRING + USAGE + ONE_TIME - REFUNDS
> 2. Create DailyMetricsSnapshot entity
> 3. Create DailyMetricsSnapshotRepository interface and PostgreSQL implementation
> 4. Create migration 000006_create_daily_metrics_snapshot_table with ALL columns:
>    - id, app_id, date
>    - active_mrr_cents, revenue_at_risk_cents, usage_revenue_cents, total_revenue_cents
>    - renewal_success_rate
>    - safe_count, one_cycle_missed_count, two_cycles_missed_count, churned_count, total_subscriptions
>    - created_at, updated_at
> 5. Integrate with LedgerService to store snapshot after rebuild
> 6. In main.go, configure ledger service: `ledgerService.WithSnapshotRepository(snapshotRepo)`
> 7. Write tests first (TDD)
> 8. Update documentation

**Result:**
- domain/entity/daily_metrics_snapshot.go - DailyMetricsSnapshot entity
- domain/repository/daily_metrics_snapshot_repository.go - Repository interface
- domain/service/metrics_engine.go - MetricsEngine with KPI calculations
- domain/service/metrics_engine_test.go - Comprehensive tests (10 test cases)
- infrastructure/persistence/daily_metrics_snapshot_repository.go - PostgreSQL implementation
- domain/service/ledger_service.go - Added WithSnapshotRepository, stores snapshot after rebuild
- migrations/000006_create_daily_metrics_snapshot_table.up.sql / .down.sql
- Updated TEST_PLAN.md with MetricsEngine test scenarios
- Updated DATABASE_SCHEMA.md with migration 000006
- Updated IMPLEMENTATION_LOG.md with MetricsEngine implementation
- All tests passing (98/98)

### [2026-02-26] Implement AIInsightService
**Original:**
> Implement AIInsightService.
> - Input structured snapshot JSON
> - Output 80–120 word executive brief
> - Gate by plan_tier
> - Store daily_insight

**Improved:**
> Implement AIInsightService for AI-generated daily summaries:
> 1. Create DailyInsight entity in domain/entity
> 2. Create DailyInsightRepository interface and PostgreSQL implementation
> 3. Create AIInsightService in application/service with:
>    - GenerateInsight(userID, appID, snapshot, now) - Generate 80-120 word brief
>    - Uses AIProvider interface for LLM calls (mockable)
>    - Gate by user's plan_tier (PRO only, return ErrProTierRequired for FREE)
> 4. Create migration 000007_create_daily_insight_table
> 5. Write tests first (TDD)
> 6. Update documentation (with Pre-Commit Checklist)

**Result:**
- domain/entity/daily_insight.go - DailyInsight entity
- domain/repository/daily_insight_repository.go - Repository interface
- application/service/ai_insight_service.go - AIInsightService with plan tier gating
- application/service/ai_insight_service_test.go - Tests (5 test cases)
- infrastructure/persistence/daily_insight_repository.go - PostgreSQL implementation
- domain/repository/user_repository.go - Added FindByID method
- infrastructure/persistence/user_repository.go - Added FindByID implementation
- migrations/000007_create_daily_insight_table.up.sql / .down.sql
- Updated TEST_PLAN.md with AIInsightService test scenarios
- Updated DATABASE_SCHEMA.md with migration 000007
- Updated IMPLEMENTATION_LOG.md with AIInsightService implementation
- Updated docs/ER_current.puml with daily_insight entity
- All tests passing (103/103)

### [2026-02-27] Implement NotificationService
**Original:**
> Implement NotificationService.
> - Critical alerts (state change)
> - Daily summary
> - Device token support

**Improved:**
> Implement NotificationService for push notifications:
> 1. Create DeviceToken entity (id, user_id, device_token, platform)
> 2. Create NotificationPreferences entity (critical_enabled, daily_summary_enabled, daily_summary_time)
> 3. Create DeviceTokenRepository and NotificationPreferencesRepository interfaces
> 4. Create NotificationService in application/service with:
>    - SendCriticalAlert(userID, appID, oldState, newState)
>    - SendDailySummary(userID, snapshot)
>    - RegisterDevice(userID, token, platform)
>    - UnregisterDevice(userID, token)
> 5. Create PushNotificationProvider interface for FCM/APNs (mockable)
> 6. Create migrations 000008_create_device_tokens_table, 000009_create_notification_preferences_table
> 7. Respect user preferences before sending
> 8. Write tests first (TDD)
> 9. Update documentation (Pre-Commit Checklist)

**Result:**
- domain/entity/device_token.go - DeviceToken entity with Platform value object
- domain/entity/notification_preferences.go - NotificationPreferences entity
- domain/repository/device_token_repository.go - Repository interface
- domain/repository/notification_preferences_repository.go - Repository interface
- application/service/notification_service.go - NotificationService with all methods
- application/service/notification_service_test.go - Tests (15 test cases)
- infrastructure/persistence/device_token_repository.go - PostgreSQL implementation
- infrastructure/persistence/notification_preferences_repository.go - PostgreSQL implementation
- migrations/000008_create_device_tokens_table.up.sql / .down.sql
- migrations/000009_create_notification_preferences_table.up.sql / .down.sql
- Updated TEST_PLAN.md with NotificationService test scenarios
- Updated DATABASE_SCHEMA.md with migrations 000008, 000009
- Updated IMPLEMENTATION_LOG.md with NotificationService implementation
- Updated docs/ER_current.puml with device_tokens and notification_preferences entities
- All tests passing (109/109)

### [2026-02-27] Implement SlackNotificationProvider
**Original:**
> Implement SlackNotificationProvider

**Improved:**
> Implement SlackNotificationProvider for Slack webhook notifications:
> 1. Create SlackNotifier interface in application/service
> 2. Create SlackNotificationProvider in infrastructure/external
> 3. Implement SendSlack(ctx, webhookURL, title, body, color) method
> 4. Use Slack webhook payload with attachments for rich formatting
> 5. Integrate with NotificationService to send to Slack when webhook is configured
> 6. Write tests first (TDD)
> 7. Update documentation

**Result:**
- infrastructure/external/slack_provider.go - SlackNotificationProvider with SendSlack
- infrastructure/external/slack_provider_test.go - Tests (6 test cases)
- application/service/notification_service.go - Added SlackNotifier interface, WithSlackNotifier builder
- application/service/notification_service_test.go - Added Slack integration tests (5 test cases)
- Updated TEST_PLAN.md with Slack test scenarios
- Updated IMPLEMENTATION_LOG.md with SlackNotificationProvider implementation
- All tests passing (112/112)

### [2026-02-27] Create Marketing Site
**Original:**
> Create a Next.js marketing site for LedgerGuard.
> Sections: Hero section, Problem statement, Renewal Success Rate explanation, Revenue at Risk explanation, AI Daily Revenue Brief section, Pricing tiers, CTA: Connect Shopify Partner
> Use TailwindCSS. Keep minimal professional design. No Firebase.

**Improved:**
> Create a Next.js marketing site for LedgerGuard:
> 1. Create marketing/ folder with REQUIREMENTS.md
> 2. Initialize Next.js 14+ with App Router and TailwindCSS
> 3. Create landing page with sections:
>    - Hero (headline, subheadline, CTA)
>    - Problem statement (Shopify app developer pain points)
>    - Renewal Success Rate explanation
>    - Revenue at Risk explanation
>    - AI Daily Revenue Brief (Pro feature)
>    - Pricing tiers (FREE vs PRO)
>    - Final CTA: Connect Shopify Partner
> 4. Minimal professional design, responsive
> 5. No Firebase
> 6. Update CLAUDE.md with marketing site structure

**Result:**
- Updated CLAUDE.md with marketing site documentation and structure
- marketing/REQUIREMENTS.md - Site requirements, copy, design specs
- marketing/site/ - Next.js 14+ project with TailwindCSS
- Components: Header, Hero, Problem, RenewalRate, RevenueAtRisk, AIBrief, Pricing, FinalCTA, Footer
- SEO metadata configured
- Build successful

### [2026-02-27] Initialize Flutter Web Project
**Original:**
> Initialize Flutter Web project for LedgerGuard. Requirements: Clean Architecture folder structure, Bloc for state management, GoRouter for navigation, Firebase core setup (no auth screens yet), Separate environments (dev/prod ready structure). Do NOT implement UI yet. Just project structure and configuration.

**Improved:**
> Initialize Flutter Web project for LedgerGuard:
> 1. Create frontend/REQUIREMENTS.md with tech stack and architecture specs
> 2. Create frontend/prompts.md for frontend-specific prompt tracking
> 3. Initialize Flutter project with web support (flutter create --platforms web)
> 4. Set up Clean Architecture folders:
>    - lib/core/ (config, constants, theme, utils, di)
>    - lib/data/ (datasources, models, repositories)
>    - lib/domain/ (entities, repositories, usecases)
>    - lib/presentation/ (blocs, pages, widgets, router)
> 5. Add dependencies: flutter_bloc, go_router, get_it, injectable, firebase_core, dio, freezed
> 6. Create environment config (EnvConfig, AppConfig) for dev/prod
> 7. Set up dependency injection with get_it + injectable
> 8. Create GoRouter configuration with placeholder pages
> 9. Create app theme matching marketing site colors
> 10. Update TEST_PLAN.md with frontend test scenarios
> 11. No UI implementation

**Result:**
- frontend/REQUIREMENTS.md - Tech stack, architecture specs, dependencies
- frontend/prompts.md - Frontend prompt tracking
- frontend/app/ - Flutter Web project
- lib/core/config/ - EnvConfig, AppConfig for dev/prod environments
- lib/core/di/ - Dependency injection setup with get_it + injectable
- lib/core/theme/app_theme.dart - App theme matching marketing colors
- lib/presentation/router/app_router.dart - GoRouter configuration
- lib/presentation/pages/placeholder_page.dart - Placeholder for routes
- lib/main.dart, main_dev.dart, main_prod.dart - Entry points
- pubspec.yaml - Dependencies: flutter_bloc, go_router, get_it, firebase_core, dio, freezed, etc.
- test/widget_test.dart - Basic app render test
- Updated TEST_PLAN.md with frontend test scenarios (4 sections, 20+ test cases)
- All tests passing (1/1 Flutter)

### [2026-02-27] Implement Firebase Authentication
**Original:**
> Implement Firebase Authentication integration. Requirements: Email/Password login, Google login, Firebase initialization, Auth state listener, Basic loading state. Create: AuthRepository, AuthController, AuthState. Write widget tests for login logic. Do not build dashboard yet.

**Improved:**
> Implement Firebase Authentication with Clean Architecture and TDD:
> 1. Add dependencies: firebase_auth, google_sign_in
> 2. Create UserEntity in domain/entities
> 3. Create AuthRepository interface in domain/repositories with exceptions
> 4. Create FirebaseAuthRepository in data/repositories implementing Firebase Auth
> 5. Create AuthBloc with events (AuthCheckRequested, SignInWithEmail, SignInWithGoogle, SignOut)
> 6. Create AuthState (AuthInitial, AuthLoading, Authenticated, Unauthenticated, AuthError)
> 7. Register dependencies in injection.config.dart
> 8. Write tests first (TDD) for AuthBloc
> 9. Update TEST_PLAN.md and documentation

**Result:**
- pubspec.yaml - Added firebase_auth, google_sign_in dependencies
- domain/entities/user_entity.dart - UserEntity with Equatable
- domain/repositories/auth_repository.dart - AuthRepository interface + exception classes
- data/repositories/firebase_auth_repository.dart - Firebase implementation
- presentation/blocs/auth/auth_bloc.dart - AuthBloc with all event handlers
- presentation/blocs/auth/auth_event.dart - Auth events
- presentation/blocs/auth/auth_state.dart - Auth states
- presentation/blocs/auth/auth.dart - Barrel export
- core/di/injection.config.dart - Registered AuthRepository and AuthBloc
- test/presentation/blocs/auth_bloc_test.dart - 11 test cases (TDD)
- Updated TEST_PLAN.md with AuthBloc test scenarios
- Updated frontend/prompts.md with prompt entry
- All tests passing (12/12 Flutter)

### [2026-02-27] Create Login and Signup Screens
**Original:**
> Create login and signup screens. Requirements: Email field, Password field, Google login button, Loading state, Error display, Clean minimal UI. Navigation: If logged in → redirect to dashboard route. If not logged in → show login. Write widget tests.

**Improved:**
> Create login and signup screens with auth navigation:
> 1. Create LoginPage with email/password fields, Sign In button, Google Sign In button
> 2. Create SignupPage with email/password fields, Create Account button, Google Sign In button
> 3. Add loading state (CircularProgressIndicator, disabled buttons)
> 4. Add error display (red container with message)
> 5. Update AppRouter with auth-aware redirects using GoRouterRefreshStream
> 6. Update LedgerGuardApp to provide AuthBloc and trigger AuthCheckRequested
> 7. Write widget tests for both pages (TDD)
> 8. Update documentation

**Result:**
- presentation/pages/login_page.dart - Login screen with form, loading, error states
- presentation/pages/signup_page.dart - Signup screen with form, loading, error states
- presentation/router/app_router.dart - Auth redirects with GoRouterRefreshStream
- app.dart - BlocProvider setup, AuthBloc initialization
- test/presentation/pages/login_page_test.dart - 9 test cases
- test/presentation/pages/signup_page_test.dart - 8 test cases
- Updated TEST_PLAN.md with page widget tests
- Updated frontend/IMPLEMENTATION_LOG.md
- Updated frontend/prompts.md
- All tests passing (29/29 Flutter)

### [2026-02-27] KPI Dashboard Upgrade: Time Filtering and Delta Comparison
**Original:**
> (Plan file provided) KPI Dashboard Upgrade with time filtering and delta comparison. Backend: time range value objects, period metrics, aggregation service, API endpoint. Frontend: time range selector, delta indicators on KPI cards.

**Improved:**
> Implement Play Store-style analytics upgrade for KPI dashboard:
> **Backend:**
> 1. Create TimeRangePreset value object and DateRange helpers
> 2. Create PeriodMetrics entity with current, previous, and delta
> 3. Create MetricsAggregationService for period aggregation
> 4. Add GetMetricsByPeriod handler with start/end query params
> 5. Delta calculation with good/bad semantics
> **Frontend:**
> 6. Create TimeRange entity and TimeRangeSelector widget
> 7. Add TimeRangeChanged event to DashboardBloc
> 8. Add MetricsDelta and DeltaIndicator to dashboard_metrics.dart
> 9. Update KpiCard with delta badges (green/red based on semantics)
> 10. Wire TimeRangeSelector to dashboard app bar
> 11. Update tests for new timeRange parameter

**Result:**
- Backend:
  - internal/domain/valueobject/time_range.go - TimeRangePreset, DateRange
  - internal/domain/entity/period_metrics.go - PeriodMetrics, MetricsDelta
  - internal/application/service/metrics_aggregation_service.go + tests
  - internal/interfaces/http/handler/metrics.go - GetMetricsByPeriod
  - internal/interfaces/http/router/router.go - New route
- Frontend:
  - lib/domain/entities/time_range.dart - TimeRange, TimeRangePreset
  - lib/domain/entities/dashboard_metrics.dart - MetricsDelta, DeltaIndicator
  - lib/presentation/widgets/time_range_selector.dart - Time range dropdown
  - lib/presentation/widgets/kpi_card.dart - Delta badges
  - lib/presentation/blocs/dashboard/* - TimeRangeChanged event
  - lib/presentation/pages/dashboard_page.dart - Wired together
  - Tests updated for timeRange parameter
- All backend tests passing (124/124)
- All frontend dashboard tests passing (32/32)

### [2026-02-27] Live FetchTransactions from Shopify Partner API
**Original:**
> is FetchTransactions from live data? → yes, implement it

**Improved:**
> Implement live FetchTransactions in ShopifyPartnerClient:
> 1. Add FetchTransactions method with GraphQL pagination
> 2. Support only Shopify-supported transaction types: AppSubscriptionSale, AppUsageSale, AppOneTimeSale
>    - NOTE: AppCredit, ServiceSale, ReferralTransaction are NOT supported in transactions query
> 3. Add context-based organization ID passing via WithOrganizationID
> 4. Update SyncService to pass organization ID via context
> 5. Wire ShopifyPartnerClient as TransactionFetcher in main.go
> 6. Configure ledger service with snapshot repository: `ledgerService.WithSnapshotRepository(snapshotRepo)`
> 7. Add comprehensive tests for FetchTransactions
> 8. Add debug logging to auth middleware and metrics handler for troubleshooting

**Result:**
- infrastructure/external/shopify_partner_client.go - FetchTransactions, WithOrganizationID
- infrastructure/external/shopify_partner_client_test.go - 6 new tests
- application/service/sync_service.go - Context with organization ID
- cmd/server/main.go - Wired ShopifyPartnerClient + WithSnapshotRepository
- interfaces/http/handler/metrics.go - Added error logging
- interfaces/http/middleware/auth.go - Added token verification error logging
- All backend tests passing (123/123)

### [2026-02-27] Subscription List and Detail Implementation
**Original:**
> Implement subscription list and detail views for backend and frontend

**Improved:**
> Implement subscription list and detail views:
> 1. Backend handler with List and GetByID endpoints
> 2. API: GET /api/v1/apps/{appID}/subscriptions with risk_state filter
> 3. API: GET /api/v1/apps/{appID}/subscriptions/{subscriptionID}
> 4. Frontend Subscription entity and repository
> 5. SubscriptionListBloc and SubscriptionDetailBloc
> 6. Subscription list page with filter dropdown
> 7. Subscription detail page with risk badge
> 8. RiskBadge and SubscriptionTile widgets

**Result:**
- Backend subscription handler + tests
- Frontend subscription pages and blocs
- All tests passing

### [2026-02-28] Revenue API Documentation Site
**Original:**
> this is need some documention site for my client. right? → what feels premium. since this is paid service → lets go with mintlify first and 2 for backup → now my own version → document stepts to deploy it to vercel

**Improved:**
> Create premium API documentation for Revenue API:
> 1. Create Mintlify documentation site with OpenAPI spec
> 2. Create custom Next.js documentation site as backup
> 3. Include all REST and GraphQL endpoints
> 4. Add code examples in cURL, Node.js, Python
> 5. Document authentication, error codes, rate limits
> 6. Add Vercel deployment instructions

**Result:**
- Mintlify docs: `docs/api/` with mint.json, openapi.yaml, MDX pages
- Custom Next.js: `docs/site/` with 24 pages
- DEPLOYMENT.md for Vercel deployment
- Commits: 33686f6, bc4f61e, d1b8189, 100f3ef, 200af3c

### [2026-02-27] Shop Name, Gross Amount, and Period-Based Usage Revenue
**Original:**
> - show shop.name in subscription list instead of domain
> - why usage charge is 0
> - usage charge is same for all filters

**Improved:**
> Fix transaction data quality and period-based metrics:
> 1. Add shop_name to transactions and subscriptions (display name, not domain)
> 2. Add gross_amount_cents to transactions (subscription price pre-Shopify cut)
> 3. Add __typename to GraphQL query for proper charge type inference (USAGE vs RECURRING)
> 4. Fix MetricsAggregationService to calculate revenue from transactions for specific date range
> 5. Fix frontend subscription_tile.dart index out of range errors
> 6. Add migrations 000010 and 000011

**Result:**
- internal/domain/entity/transaction.go - ShopName, GrossAmountCents, NetAmountCents
- internal/domain/entity/subscription.go - ShopName
- internal/infrastructure/external/shopify_partner_client.go - __typename, shop.name, grossAmount
- internal/application/service/metrics_aggregation_service.go - Calculate from transactions
- migrations/000010, 000011 - New columns
- frontend/app/lib/presentation/widgets/subscription_tile.dart - Defensive string handling
- All tests passing (124 backend)

### [2026-02-27] Revenue API Implementation (REST + GraphQL)
**Original:**
> Implement external Revenue API for Shopify app developers to query subscription payment status

**Improved:**
> Implement Revenue API with REST and GraphQL endpoints for external clients:
>
> **Database (4 migrations):**
> 1. `000012_create_api_keys_table` - API keys with SHA-256 hash storage
> 2. `000013_create_api_subscription_status_table` - CQRS read model
> 3. `000014_create_api_usage_status_table` - Usage billing status
> 4. `000015_create_api_audit_log_table` - Request audit logging
>
> **Domain Layer (`internal/revenue_api/domain/`):**
> 5. `APIKey` entity with NewAPIKey(), HashKey() using SHA-256
> 6. `SubscriptionStatus` read model with risk state, payment status
> 7. `UsageStatus` with parent subscription reference
> 8. `AuditLog` request audit entry
> 9. Repository interfaces for all entities
>
> **Infrastructure Layer:**
> 10. PostgreSQL implementations for all repositories
> 11. Async audit logging with background goroutine
>
> **Application Layer:**
> 12. `APIKeyService` - Create, List, Revoke, ValidateKey
> 13. `SubscriptionStatusService` - GetByShopifyGID, GetByDomain, batch
> 14. `UsageStatusService` - GetByShopifyGID, batch
> 15. `RevenueReadModelBuilder` - Rebuilds read model from ledger
>
> **HTTP Layer:**
> 16. `APIKeyAuth` middleware - X-API-Key header validation
> 17. `RateLimiter` middleware - In-memory token bucket
> 18. `AuditLogger` middleware - Async request logging
> 19. `APIKeyHandler` - POST/GET/DELETE /api-keys
> 20. `SubscriptionStatusHandler` - REST endpoints
> 21. `UsageStatusHandler` - REST endpoints
>
> **GraphQL Layer:**
> 22. `schema.graphql` with Query type, SubscriptionStatus, UsageStatus types
> 23. `resolver.go` - Root resolver with enums
> 24. `schema.resolvers.go` - Query resolvers
> 25. `handler.go` - HTTP handler for /graphql endpoint
>
> **Router:**
> 26. Separate router for Revenue API at `/v1/`
> 27. API key management routes (Firebase auth protected)
> 28. Public API routes (API key auth protected)
>
> **API Endpoints:**
> - `POST /v1/api-keys` - Create new API key
> - `GET /v1/api-keys` - List user's API keys
> - `DELETE /v1/api-keys/{keyID}` - Revoke API key
> - `GET /v1/subscriptions/{shopify_gid}` - Get subscription by GID
> - `GET /v1/subscriptions/by-domain?domain={domain}` - Get by domain
> - `POST /v1/subscriptions/batch` - Batch lookup (max 100)
> - `GET /v1/usage/{shopify_gid}` - Get usage by GID
> - `POST /v1/usage/batch` - Batch lookup (max 100)
> - `POST /v1/graphql` - GraphQL endpoint

**Result:**
- 4 migrations (000012-000015)
- 4 domain entities + 4 repository interfaces
- 4 PostgreSQL repository implementations
- 4 application services
- 3 HTTP middleware (APIKeyAuth, RateLimiter, AuditLogger)
- 3 HTTP handlers (APIKey, SubscriptionStatus, UsageStatus)
- GraphQL schema + resolvers + handler
- Revenue API router
- Files in `internal/revenue_api/` directory

### [2026-02-28] API Key Management Backend Integration
**Original:**
> Integrate Revenue API's API key management endpoints into main router

**Improved:**
> Integrate API key handler from `internal/revenue_api/` into main backend router:
>
> **Router Integration:**
> 1. Import `apikeyhandler` package from `internal/revenue_api/interfaces/http/handler`
> 2. Add `APIKeyHandler *apikeyhandler.APIKeyHandler` to router Config struct
> 3. Add `/api/v1/api-keys` routes with Firebase auth middleware:
>    - `GET /api/v1/api-keys` - List user's API keys
>    - `POST /api/v1/api-keys` - Create new API key
>    - `DELETE /api/v1/api-keys/{id}` - Revoke API key
>
> **Main.go Integration:**
> 4. Import API key service and repository packages
> 5. Initialize PostgresAPIKeyRepository with db.Pool
> 6. Initialize APIKeyService with repository
> 7. Initialize APIKeyHandler with service
> 8. Add apiKeyHandler to router config
>
> **Handler Updates:**
> 9. Update Create response to match frontend format:
>    - Return `api_key` object with id, name, key_prefix, created_at, last_used_at
>    - Return `full_key` with the one-time visible raw key
> 10. Update List response to return formatted APIKeyResponse array

**Result:**
- cmd/server/main.go - Import and initialize API key handler
- internal/interfaces/http/router/router.go - Add APIKeyHandler to Config, add routes
- internal/revenue_api/interfaces/http/handler/api_key_handler.go - Updated response format
- Endpoint: GET/POST/DELETE /api/v1/api-keys

### [2026-02-28] API Key Management Frontend
**Original:**
> Create Flutter screens for managing API keys for Revenue API access

**Improved:**
> Implement API Key Management frontend screens using Clean Architecture + BLoC:
>
> **Domain Layer:**
> 1. `ApiKey` entity with id, name, keyPrefix, createdAt, lastUsedAt
> 2. `ApiKeyCreationResult` for returning full key (shown only once after creation)
> 3. `ApiKeyRepository` interface with getApiKeys, createApiKey, revokeApiKey
> 4. Exception classes: ApiKeyException, ApiKeyLimitException, ApiKeyNotFoundException, ApiKeyUnauthorizedException
>
> **Data Layer:**
> 5. `ApiApiKeyRepository` - API implementation calling `/api/v1/api-keys` endpoints
> 6. Uses Dio with Bearer token authentication
> 7. Handles error responses with proper exception mapping
>
> **Presentation Layer (BLoC):**
> 8. `ApiKeyBloc` - Manages API key state
> 9. Events: LoadApiKeysRequested, CreateApiKeyRequested, RevokeApiKeyRequested, DismissKeyCreatedRequested
> 10. States: ApiKeyInitial, ApiKeyLoading, ApiKeyLoaded, ApiKeyCreated, ApiKeyEmpty, ApiKeyError
>
> **Widgets:**
> 11. `ApiKeyTile` - Card showing key name, masked prefix, created date, last used, revoke button
>
> **Pages:**
> 12. `ApiKeyListPage` - List of API keys with:
>     - Create button in app bar
>     - Create dialog with name validation
>     - Key created dialog shows full key once with copy button and warning
>     - Revoke confirmation dialog with warning
>     - Pull-to-refresh functionality
>     - Empty state with create button
>     - Error state with retry button
>
> **Integration:**
> 13. Add route `/settings/api-keys` to app_router.dart
> 14. Register ApiKeyRepository and ApiKeyBloc in injection.config.dart
> 15. Add "API Keys" navigation tile to Profile page Settings section
>
> **Tests (TDD):**
> 16. ApiKeyBloc tests (14 tests): initial state, load, create, revoke, dismiss

**Result:**
- frontend/app/lib/domain/entities/api_key.dart
- frontend/app/lib/domain/repositories/api_key_repository.dart
- frontend/app/lib/data/repositories/api_api_key_repository.dart
- frontend/app/lib/presentation/blocs/api_key/ (bloc, events, states, barrel)
- frontend/app/lib/presentation/widgets/api_key_tile.dart
- frontend/app/lib/presentation/pages/api_key_list_page.dart
- frontend/app/lib/presentation/pages/profile_page.dart (modified)
- frontend/app/lib/presentation/router/app_router.dart (modified)
- frontend/app/lib/core/di/injection.config.dart (modified)
- test/presentation/blocs/api_key_bloc_test.dart
- 14 passing tests

---

## [2026-03-01] Dashboard Preferences Not Applied

**Original Prompt:**
> dashboard not considering the preferences

**Improved Prompt:**
> Fix dashboard preferences not being applied to the dashboard display:
> 1. Dashboard page hardcodes KPIs and secondary widgets instead of reading user preferences
> 2. PreferencesBloc saves/loads correctly but DashboardPage ignores the state
> 3. Fix DashboardPage to:
>    - Load preferences on init
>    - Use BlocBuilder<PreferencesBloc, PreferencesState> to get current preferences
>    - Filter/order primary KPIs based on preferences.primaryKpis
>    - Filter secondary widgets based on preferences.enabledSecondaryWidgets
> 4. Fix go.mod invalid version (1.25.4 → 1.23)

**Result:**
- frontend/app/lib/presentation/pages/dashboard_page.dart - Major refactor:
  - Converted to StatefulWidget to load preferences on init
  - Added BlocBuilder<PreferencesBloc> wrapping dashboard body
  - New `_buildKpiCard()` method maps KpiType to KpiCard widget
  - `_buildPrimaryKpis()` now iterates preferences.primaryKpis
  - `_buildSecondarySection()` now checks preferences.isSecondaryWidgetEnabled()
  - `_hasSecondaryWidgets()` helper to conditionally show section
- backend/go.mod - Fixed invalid Go version 1.25.4 → 1.23
- Flutter analyze: Only pre-existing deprecation warning (not from this change)

---

## [2026-03-01] Revenue Share Tier Tracking Implementation

**Original Prompt:**
> is the new finding from shoify helpfult to improve any areas in the app we currently build. find anything by review and prepare stepby step backend/fronend changes promt and implement one by one. mainly logics and all

**Improved Prompt:**
> Review the Shopify Partner API documentation findings (shopify-money-flow-diagram.md) and identify gaps between the actual Shopify fee structure and our current implementation. Prepare a phased implementation plan with backend and frontend changes. Focus on:
> 1. Revenue share tiers (0%, 15%, 20%) instead of hardcoded 20%
> 2. Processing fee (2.9%) always applies
> 3. Tax calculation on Shopify's fees, not gross revenue
> 4. Earnings availability timeline (7-37 days)

**Implementation:**
- Phase 1: Revenue Share Tier Tracking (COMPLETED)
  - Backend: RevenueShareTier value object, FeeVerificationService, FeeHandler, migration 000017
  - Frontend: TierSelector, FeeInsightsCard, AppSettingsPage, updated repository/bloc

**Follow-up Prompts:**
1. "yes proceed with phase 1" - Confirmed starting Phase 1
2. "yes continue with frontend" - Confirmed frontend implementation
3. "commit and push" - Committed changes
4. "run the tests" - Ran Go and Flutter tests
5. "fix the failing profile page tests" - Fixed 10 failing tests

---

## [2026-03-01] Shopify Money Flow Visualization

**Original Prompt:**
> (Based on shopify-money-flow-diagram.md prompt) Create animated visualization showing Shopify Partner fee structure

**Improved Prompt:**
> Create an animated money flow visualization for the marketing site showing:
> 1. Revenue flow: Customer → Shopify → Developer (with fee breakdowns)
> 2. Recurring subscription flow with revenue share tiers (0%, 15%, 20%)
> 3. Usage-based billing flow with different charge types
> 4. Processing fees (2.9%) and tax calculations
> 5. Interactive toggles for subscription tiers and usage types
> 6. Real-world example calculations
> 7. Route at /money-flow

**Prompt File:** `docs/prompts/shopify-money-flow-diagram.md`

**Result:**
- marketing/site/app/money-flow/page.tsx
- Animated flow diagram with entity boxes and flowing currency symbols
- Revenue share tier selector (Default 20%, Small Dev 0%, Large Dev 15%)
- Usage type selector (Orders, SMS, API, AI, Storage)
- Fee breakdown visualization
- Commit: f46a758 feat(marketing): expand usage charge types in money-flow visualization

---

## [2026-03-01] KPI Metrics Visualization Component

**Original Prompt:**
> implement the kpi visualization component

**Improved Prompt:**
> Implement the KPIMetricsGuide React component for the marketing site based on the prompt document at docs/prompts/kpi-metrics-visualization.md. The component should:
> 1. Display 6 KPI cards with current values, previous values, and period-over-period deltas
> 2. Three view modes: Overview (formula + timeline), Detail (data flow + subscription list), Comparison (period vs period)
> 3. Animated risk classification timeline (30/60/90 day thresholds)
> 4. Risk distribution bar chart visualization
> 5. Data flow animation showing Partner API → Ledger Rebuild → Metrics Engine → Dashboard
> 6. Semantic delta coloring (higher is good vs lower is good)
> 7. Interactive KPI selection and animation controls (play/pause/restart)
> 8. Page route at /kpi-guide
> 9. Commit and push changes

**Prompt File:** `docs/prompts/kpi-metrics-visualization.md`

**Result:**
- marketing/site/components/KPIMetricsGuide.tsx (1264 lines)
- marketing/site/app/kpi-guide/page.tsx
- Build verified: `npm run build` successful
- Commit: f91d064 feat(marketing): add KPI metrics visualization component
- Pushed to origin/main

---

## [2026-03-01] API Integration Guide Visualization

**Original Prompt:**
> Create API integration guide visualization similar to KPI guide

**Improved Prompt:**
> Create an animated API Integration Guide visualization showing:
> 1. Data flow: Your App → LedgerGuard API → Response
> 2. Integration patterns: Checkout, Dashboard, Alerting, Feature Gating
> 3. Code snippets in JavaScript, cURL, Python with tabs
> 4. Single vs Batch request toggle with separate examples
> 5. Risk state simulator with sample store data
> 6. Request/response animation
> 7. Route at /api-guide

**Prompt File:** `docs/prompts/ledgerguard-api-integration.md`

**Result:**
- marketing/site/app/api-guide/page.tsx
- marketing/site/components/APIIntegrationGuide.tsx
- Interactive flow diagram with integration pattern selector
- Code snippets with language tabs
- Risk state simulator
- Commit: 4043c8e feat(marketing): add API Integration Guide and visualization prompt template

---

## [2026-03-01] Customer Pitch UI

**Original Prompt:**
> o. now based on visualization prompt. i want a customer pitch ui. like before keep separate promt. ask me questions to ask shopify.

**Improved Prompt:**
> Create an interactive, scroll-based customer pitch page for LedgerGuard targeting Shopify app developers ($10K-$100K MRR). Include:
> 1. Hero section with animated dashboard preview (MRR counter, risk alerts)
> 2. Problem section highlighting: Blind to Churn, Spreadsheet Hell, Wrong Tools
> 3. Interactive solution preview with tabbed dashboard (MRR Health, Risk Radar, Cohort Retention)
> 4. How It Works flow diagram (Connect → Sync → Analyze → Act)
> 5. Features grid (6 features: Renewal Rate, Revenue at Risk, Churn Prediction, Usage Revenue, AI Brief, Revenue API)
> 6. Before/After comparison table
> 7. Social proof section with stats and testimonial placeholder
> 8. Pricing preview (Free vs Pro $49/mo)
> 9. Final CTA with trust badges
> 10. Create prompt document at docs/prompts/customer-pitch-ui.md
> 11. Route at /pitch

**Result:**
- docs/prompts/customer-pitch-ui.md - Detailed implementation spec
- marketing/site/components/CustomerPitch.tsx (~700 lines) - Full pitch page component with 9 sections
- marketing/site/app/pitch/page.tsx - Page route with SEO metadata
- Build verified: `npm run build` successful
- All sections: Hero, Problem, Solution Preview, How It Works, Features, Comparison, Social Proof, Pricing, Final CTA

---

## [2026-03-01] Internal Architecture Flow Visualization

**Original Prompt:**
> but need another money-flow like page for internal purpoese with these details from shopify and my app. animated like visual

**Improved Prompt:**
> Create an animated internal architecture visualization page showing LedgerGuard's data flow:
> 1. Data Ingestion: Shopify Partner Account → Partner API → Sync Engine
> 2. Data Processing: Transaction Repository → Ledger Rebuild → Subscription Builder
> 3. Risk Classification: Days overdue → Risk state (Safe/1-Cycle/2-Cycles/Churned)
> 4. Metrics Computation: Renewal Rate, Active MRR, At Risk, Usage Revenue
> 5. Output Layer: Dashboard UI, Push Alerts, AI Daily Brief, Revenue API
> 6. Interactive controls: View modes (Full/Ingestion/Processing/Risk/Output)
> 7. Animation controls: Play/Pause, Speed (0.5x/1x/2x), Show details toggle
> 8. Code snippets: GraphQL query, Go risk engine, metrics computation, SQL snapshot
> 9. Phase-by-phase animation with auto-advance
> 10. Route at /architecture (noindex for internal use)

**Result:**
- docs/prompts/internal-architecture-flow.md - Implementation spec
- marketing/site/components/ArchitectureFlow.tsx (~850 lines)
- marketing/site/app/architecture/page.tsx - Page route with noindex
- Features:
  - 5 pipeline stages with animated entity boxes
  - Risk timeline visualization with moving day marker
  - Animated number counters for metrics
  - Code snippets for GraphQL, Go, SQL
  - View mode switching and playback controls
- Build verified: `npm run build` successful

---

## [2026-03-01] Comprehensive App Review

**Original Prompt:**
> from the answers from shopify's and all. review my app entirely and suggest things like must have and wrong implementations and prompt improvements, promt orderdering, puml corrections. improve this prompt before implementation and save it in prompts for implementation

**Improved Prompt:**
> Conduct a comprehensive review of LedgerGuard against Shopify Partner API documentation and best practices:
> 1. Identify incorrect implementations (risk classification, MRR calculation, fee structure)
> 2. Find missing must-have features (webhooks, soft deletes, audit logging)
> 3. Review architecture gaps (CQRS read models, caching, error handling)
> 4. Check PUML diagram accuracy (ER, Sequence, C4)
> 5. Prioritize issues by severity (P0-Critical, P1-High, P2-Medium, P3-Low)
> 6. Create phased implementation plan with prompt ordering
> 7. Save comprehensive findings as implementation prompt document

**Result:**
- docs/prompts/comprehensive-review-fixes.md - Detailed implementation prompt with:
  - 7 P0-Critical issues (risk classification, synthetic GIDs, MRR normalization, revenue share, rate limiting, test coverage, GraphQL fields)
  - 6 P1-High issues (webhooks, soft deletes, ER diagrams, manual charges, lifecycle events, payment failures)
  - 7 P2-Medium issues (mobile responsiveness, caching, API docs, sequence diagrams, audit logging, error boundaries, data export)
  - 4 P3-Low issues (dark mode, localization, observability, CI/CD)
  - Phased implementation plan (5 phases over 9+ weeks)
  - PUML correction specifications
  - Validation checklist

---

## [2026-03-01] Phase 1: Data Integrity Fixes

**Original Prompt:**
> start with phase 1

**Improved Prompt:**
> Implement Phase 1 (Data Integrity) from comprehensive-review-fixes.md:
> 1. P0-1: Fix Risk Classification Logic - Add SubscriptionStatus value object, update RiskEngine to handle CANCELLED/FROZEN/EXPIRED/PENDING statuses
> 2. P0-3: Verify MRR Annual Normalization - Check Subscription.MRRCents() divides annual by 12
> 3. P0-7: Update GraphQL Query Fields - Add shop.id, shop.plan, appSubscription details, appUsageRecord details
> 4. P0-6: Add Critical Domain Service Tests - Boundary tests (30/60/90 days), status-based tests
> 5. Create migration for new transaction columns
> 6. Update transaction repository with new fields

**Result:**
- Created SubscriptionStatus value object (ACTIVE, CANCELLED, FROZEN, EXPIRED, PENDING)
- Updated RiskEngine with status-first classification logic
- Added 10+ boundary tests for risk classification
- Added 3 status-override tests
- Updated GraphQL query with shop.id, shop.plan, appSubscription, appUsageRecord fields
- Updated Transaction entity with ShopifyShopGID, ShopPlan, SubscriptionGID, SubscriptionStatus, SubscriptionPeriodEnd, BillingInterval
- Created migration 000020_add_transaction_subscription_details
- Updated transaction repository (Upsert, UpsertBatch, Find methods)
- Verified MRR annual normalization already implemented
- All 55+ domain service tests passing

---

## [2026-03-02] Notification Engine Visualization Page

**Original Prompt:**
> the notification engine flow needed. check it can included in any of these. or implement separately with refering propt PROMPT-interactive-visualization-chat.md

**Improved Prompt:**
> Check if notification engine flow visualization can be included in existing marketing site pages (kpi-guide, money-flow, architecture, api-guide, affiliate-program). If not suitable for existing pages, create a dedicated /notifications visualization page following the pattern in PROMPT-interactive-visualization-chat.md with:
> 1. Interactive flow diagrams for: Critical Alert flow, Daily Summary flow, Device Registration flow, Multi-channel delivery
> 2. Animated step-by-step visualization with play/pause controls
> 3. Risk state reference cards (SAFE, ONE_CYCLE_MISSED, TWO_CYCLES_MISSED, CHURNED)
> 4. Notification types documentation (Critical Alert, Daily Summary, Billing Failure, App Uninstalled)
> 5. Architecture overview (WebhookService, NotificationService, NotificationScheduler, Push Providers)
> 6. Webhook events documentation with examples
> 7. API endpoints reference
> 8. User preferences section

**Prompt File:** `docs/prompts/notification-engine-flow.md`

**Result:**
- Determined notification flow is distinct topic, needs dedicated page
- Created `/marketing/site/components/NotificationFlowVisualization.tsx` - Animated flow diagram with 4 flow types
- Created `/marketing/site/app/notifications/page.tsx` - Full documentation page
- Features: Flow selector, animated SVG diagram, step details, risk states reference, notification types, architecture cards, webhook events, API endpoints

---

## [2026-03-02] Affiliate Program Flow Visualization

**Original Prompt:**
> Create visualization for affiliate program flow

**Improved Prompt:**
> Create an interactive animated visualization showing common affiliate and referral program patterns:
> 1. Attribution Flow: Cookie-based tracking with configurable windows (30/60/90/lifetime)
> 2. Commission Calculation: One-time vs recurring vs hybrid models with comparisons
> 3. Multi-Tier Structure: Direct referral and sub-affiliate override commissions
> 4. Affiliate Lifecycle: Application → Approval → Share → Earn → Tier progression
> 5. Real-world examples from Shopify, ConvertKit, HubSpot, Webflow
> 6. Program types: Referral links, Coupon codes, Partner programs
> 7. Implementation considerations: Attribution window, fraud prevention, payout logistics, platform options
> 8. Route at /affiliate-program

**Prompt File:** `docs/prompts/affiliate-program-flow.md`

**Result:**
- Created `/marketing/site/components/AffiliateFlowVisualization.tsx` - Animated flow visualization
- Created `/marketing/site/app/affiliate-program/page.tsx` - Full documentation page
- Features: 4 flow types (Attribution, Commission, Multi-Tier, Lifecycle), animated SVG diagrams, real-world examples, implementation considerations
- Commit: 5716527 feat: add affiliate program flow visualization page

---

## [2026-03-02] Per-Partner Shopify API Rate Limiting

**Original Prompt:**
> implement rate limit for api call using partner token. keep it configurable and default is 3/sec. so it should be app level because partner may have different app

**Improved Prompt:**
> Implement per-partner rate limiting for outgoing Shopify Partner API calls:
> 1. Scope: Per-partner-account level (keyed by organization ID), since Shopify rate limits are per access token
> 2. Default: 3 requests/second, configurable via `SHOPIFY_RATE_LIMIT_RPS` environment variable
> 3. Implementation: Use token bucket rate limiter with per-partner limiter map
> 4. Storage: Map of limiters keyed by organization ID in ShopifyPartnerClient
> 5. Behavior: Wait/block when limit reached, log when throttling occurs
> 6. Thread-safe: RWMutex for concurrent access to limiter map
> 7. Apply to: All Partner API GraphQL calls (FetchTransactions, FetchApps, FetchAppEvents)

**Result:**
- Updated `internal/infrastructure/config/config.go` - Added RateLimitRPS field with env override
- Updated `internal/infrastructure/external/shopify_partner_client.go` - Per-partner rate limiter map, WithRequestsPerSecond option
- Updated `cmd/server/main.go` - Wired rate limit config to partner client
- Each partner gets their own token bucket limiter (prevents one partner's sync from affecting another)
- Commit: 2abf64c feat: implement per-partner rate limiting for Shopify Partner API

---

## [2026-03-02] Voice AI Assistant Visualization Page

**Original Prompt:**
> in future i want an option in app to ask voice like want details of store xxxx. so ai with handle this and navigate to the subscription details/health page. or ask list of subscription with risk. so it naviages to list with rist tab is cliced. so prepare o visualizaton page. so it will update daily until implementation starts

**Improved Prompt:**
> Create an interactive visualization page for the Voice AI Assistant feature (future implementation):
> 1. Voice Commands Flow: Show how voice input is processed (Capture → Transcript → Intent → Navigate)
> 2. Supported Intents: STORE_DETAILS, STORE_HEALTH, LIST_FILTER, METRIC_QUERY, ALERT_QUERY, NAVIGATE
> 3. Demo flow with selectable example commands
> 4. Architecture overview: Flutter speech_to_text → Claude API → Entity resolver → GoRouter
> 5. Fallback behavior: Show suggestions if intent unclear (confidence < 0.7)
> 6. Route at `/voice-assistant` with noindex (future feature spec)

**Prompt File:** `docs/prompts/voice-assistant-flow.md`

**Result:**
- Created `docs/prompts/voice-assistant-flow.md` - Full specification with Flutter code examples
- Created `marketing/site/components/VoiceAssistantVisualization.tsx` - Interactive demo with stage progression
- Created `marketing/site/app/voice-assistant/page.tsx` - Page with use cases, roadmap, tech stack
- Features: Voice waveform animation, typing effect transcript, intent/entity cards, fallback suggestions
- Fallback: Text response with suggested commands when intent unclear

---

## [2026-03-03] Hetzner Infrastructure Visualization Page

**Original Prompt:**
> need a visualization page of how hetzner operates. from enduser perspective and hetzner perspective. their farm and all.

**Improved Prompt:**
> Create an interactive visualization page showing how Hetzner operates as a company:
> 1. End-User Journey flow: Sign Up → Cloud Console → Order Server → Configure → Deploy
> 2. Data Center Operations flow: Procure → Assemble → Rack & Stack → Network → Provision → Live
> 3. Network Architecture flow: End User → IX/Peering → Backbone → DC Router → Server
> 4. Server Lifecycle flow: Ordered → Provisioned → Active → Maintained → Decommission → Recycle
> 5. Static sections: DC locations (6 sites), differentiators, product lineup, network infra, server auction, two-perspectives comparison
> 6. Route at `/hetzner-infrastructure`, orange/red color theme (distinct from existing `/deployment` page)

**Prompt File:** `docs/prompts/hetzner-infrastructure-visualization.md`

**Result:**
- Created `docs/prompts/hetzner-infrastructure-visualization.md` - Full specification
- Created `marketing/site/components/HetznerInfrastructureVisualization.tsx` - Interactive 4-flow SVG animation
- Created `marketing/site/app/hetzner-infrastructure/page.tsx` - Full page with DC locations, products, network, auction, perspectives
- Features: 4 animated flows, 6 DC location cards, product lineup, network layers, server auction explainer, user vs Hetzner perspective rows

---

## [2026-03-03] GCP Staging Infrastructure + Visualization Page

**Original Prompt:**
> GCP provides free credit. proceed with that (staging env + visualization)

**Improved Prompt:**
> Set up GCP Cloud Run as a staging environment using free credits, alongside the existing Hetzner production:
> 1. Terraform configs (deploy/gcp/): Cloud Run, Cloud SQL, VPC, Artifact Registry, Secret Manager
> 2. CI/CD: staging branch → Docker build → Cloud Run deploy (alongside main → Hetzner)
> 3. Scripts: gcp-setup.sh (one-time), gcp-deploy.sh (manual deploy)
> 4. Visualization page at /gcp-staging with 4 flows: Dual Architecture, GCP Topology, CI/CD Branching, Request Flow
> 5. Static sections: GCP services, environment comparison, CI/CD strategy, secrets, cost comparison
> 6. Update Makefile, .gitignore, DECISIONS.md, TAD.md, future.md

**Prompt File:** `docs/prompts/gcp-staging-visualization.md`

**Result:**
- Created `deploy/gcp/` — 9 Terraform files (main, variables, network, database, cloudrun, secrets, artifact_registry, outputs, tfvars.example)
- Created `scripts/gcp-setup.sh` — One-time GCP project setup
- Created `scripts/gcp-deploy.sh` — Manual deployment script
- Updated `.github/workflows/deploy.yml` — Added staging branch + deploy-staging job
- Updated `.gitignore` — Terraform state, tfvars, GCP credentials
- Updated `Makefile` — Added gcp-setup, gcp-deploy, gcp-logs targets
- Created `marketing/site/components/GCPStagingVisualization.tsx` — 4-flow interactive SVG component
- Created `marketing/site/app/gcp-staging/page.tsx` — Full page with services, comparison, CI/CD, costs
- Created `docs/prompts/gcp-staging-visualization.md` — Prompt specification
- Updated `DECISIONS.md` — ADR-009: GCP Cloud Run for Staging
- Updated `TAD.md` — Added Deployment Environments section
- Updated `future.md` — Deferred: custom staging domain, marketing site on Cloud Run

---

### [2026-03-04] Deploy Flutter Frontend to Firebase Hosting
**Original:**
> frond end deploy

**Improved:**
> Deploy the Flutter web frontend to Firebase Hosting. Set up production entry point (main_prod.dart with Firebase init), update web branding (title, manifest), configure Firebase Hosting (firebase.json + .firebaserc), add CI/CD (flutter build web in CI, deploy-frontend job in deploy.yml using FirebaseExtended/action-hosting-deploy). Choose Firebase Hosting over Vercel ($0 vs $20/mo commercial) and Cloud Run (overkill for static files).

**Result:**
- Updated `main_prod.dart` with Firebase initialization
- Updated `web/index.html` and `manifest.json` with LedgerGuard branding
- Created `.firebaserc`, added hosting to `firebase.json`
- Added web build to CI, frontend deploy job to deploy workflow
- Build verified: `flutter build web --release -t lib/main_prod.dart`

---

### [2026-03-05] Staging Environment End-to-End Setup
**Original:**
> Connect the Flutter web frontend (Firebase Hosting) to the Go backend (GCP Cloud Run) for staging. Fix all issues needed for end-to-end connectivity: staging environment config, CORS, Docker builds, database migrations, Firebase Auth.

**Improved:**
> Set up staging environment end-to-end connectivity:
> 1. Add `Environment.staging` to Flutter EnvConfig pointing to Cloud Run API
> 2. Create `main_staging.dart` entry point for Firebase Hosting builds
> 3. Fix `apiBaseUrl` getter — staging falling through to localhost
> 4. Fix `gcp-deploy.sh` — add `--platform linux/amd64` for Apple Silicon
> 5. Add Firebase Hosting domains to CORS AllowedOrigins in router.go
> 6. Fix dirty database migration 17, run migrations 18-27
> 7. Enable Firebase Auth Email/Password provider, update API key restrictions (Identity Toolkit + Token Service APIs)
> 8. Change deploy workflow from `main_prod.dart` to `main_staging.dart`

**Result:**
- Created `main_staging.dart`, added `Environment.staging` to EnvConfig
- Fixed `apiBaseUrl` getter for staging
- Added `--platform linux/amd64` to gcp-deploy.sh
- Added Firebase Hosting domains to backend CORS
- Fixed dirty migration 17, ran migrations 18-27
- Enabled Firebase Auth Email/Password, updated API key restrictions
- Changed deploy workflow to use staging entry point

---


### [2026-03-07] Create Excalidraw Architecture Diagrams
**Original:**
> Implement the plan to create Excalidraw diagrams for LedgerGuard

**Improved:**
> Create 7 Excalidraw JSON diagram files in docs/diagrams/ for visual architectural documentation: system architecture (C4-style), auth & onboarding flow, sync & ledger rebuild pipeline, risk engine decision tree, database ER diagram, frontend screen flow, and snapshot backfill lifecycle. Use consistent color coding (blue=backend, green=frontend, orange=external, purple=database, red/yellow=risk states).

**Result:**
- Created docs/diagrams/ directory with 7 .excalidraw files
- All files valid JSON, openable in Excalidraw or VS Code extension
- Consistent color scheme across all diagrams

---

### [2026-03-07] Add API Interface Diagram
**Original:**
> update about graphql — i mean api interface from this app

**Improved:**
> Create an Excalidraw diagram documenting all REST API endpoints exposed by the LedgerGuard Go backend, organized by resource group (Auth, Apps, Subscriptions, Revenue, Sync, etc.), showing middleware stack and endpoint categories (authenticated, external, internal).

**Result:**
- Created `docs/diagrams/api-interface.excalidraw` (38 elements)
- 12 endpoint group cards covering all routes from router.go
- Shows middleware stack (CORS, Firebase Auth, Admin, Logging)
- Color-coded: blue=authenticated, orange=external, gray=internal

---

### [2026-03-07] AI Chat + GraphQL Developer API (Future Feature)
**Original:**
> also thinking to add a chat window (ai) as anything. So ai tool can introduce so query anything if graphql. suggest anything. improve the prompt. visualization and diagram first. add it to future

**Improved:**
> Add two synergistic future features: (1) GraphQL Developer API (P2) — gqlgen-based schema-driven API for external Shopify app developers, replacing/supplementing REST Revenue API, authenticated via API keys. (2) AI Chat Assistant (P3) — Flutter chat widget where developers ask natural language questions, Claude API translates to GraphQL queries, returns conversational responses with data tables and follow-ups. Create prompt file, Excalidraw diagram, and detailed future.md entries.

**Result:**
- Created `docs/prompts/ai-graphql-chat-flow.md` (full spec with schema, examples, pipeline)
- Created `docs/diagrams/ai-graphql-chat.excalidraw` (53 elements)
- Updated `future.md` with GraphQL API (P2) and AI Chat (P3) detailed specs

---

### [2026-03-07] Adapt Chat Builder System Prompt for LedgerGuard
**Original:**
> Refer to OpenAI Explorer's chat-builder-system-prompt.md for AI chat. Convert it for this app removing template and broadcast module. Improve the prompt.

**Improved:**
> Adapt the Chat Builder System Prompt from OpenAI Explorer for LedgerGuard's AI Chat Assistant. Keep core architecture patterns (module interface, registry, tool call loop, state extraction, context-aware input, dynamic system prompt). Remove WhatsApp-specific modules (Templates, Broadcast, CSV, Catalog). Replace with LedgerGuard domain modules: Subscriptions (4 tools), Metrics (3), Risk (3), Store Health (2), Earnings (2), Sync (2). Swap OpenAI for Claude API tool use. Adapt frontend from React to Flutter Bloc. Use internal GraphQL (gqlgen) as query execution layer. Preserve applicable gotchas.

**Result:**
- Created `docs/prompts/chat-builder-system-prompt.md` — full implementation prompt
- 8 architecture patterns adapted from OpenAI Explorer
- 6 LedgerGuard modules defined with 16 total tools
- API contracts (WebSocket messages), wiring pattern, implementation order (38 steps)
- Gotchas table with 12 LedgerGuard-specific issues and fixes

---

### [2026-03-07] Switch AI Chat to OpenAI-First Architecture
**Original:**
> make OpenAI function calling now & make the architecture add claude api later

**Improved:**
> Update the AI Chat Builder prompt to use OpenAI function calling (gpt-4o) as the default AI provider — the same proven pattern from OpenAI Explorer. Add a provider-agnostic `AIClient` interface so Claude API can be swapped in later without changing the chat handler, modules, or frontend. Update all references from Claude-specific to OpenAI-first with Claude as future option. Add Phase 9 (Claude Migration) to implementation order.

**Result:**
- Updated `docs/prompts/chat-builder-system-prompt.md`:
  - Added `AIClient` interface with `OpenAIClient` (default) and `ClaudeClient` (future) implementations
  - All Claude API references → OpenAI function calling
  - Architecture diagram shows AIClient with OpenAI default
  - Wiring shows one-line swap from OpenAI to Claude
  - Added Phase 9: Claude API Migration to implementation order
  - Gotchas reflect OpenAI-specific errors
- Updated `future.md` Phase 1 description to reflect OpenAI-first approach

---

### [2026-03-07] AI Chat + Internal GraphQL — 12-Commit Implementation
**Original:**
> implement [the 13-commit AI Chat plan from `docs/prompts/chat-builder-system-prompt.md`]

**Improved:**
> Implement the AI Chat + Internal GraphQL feature as a 12-commit micro-phase plan. Each commit is a self-contained, testable unit: (1) docs, (2) config+deps, (3) GraphQL schema, (4) gqlgen+resolvers, (5) GraphQL endpoint+tests, (6) module framework, (7) risk module, (8) remaining 5 modules, (9) AIClient+OpenAI, (10) chat handler+SSE, (11) DB migration, (12) Flutter chat UI. Use SSE streaming instead of WebSocket (user decision). All commits follow TDD with tests before implementation.

**Result:**
- 12 commits implemented across backend and frontend
- Backend: `internal/chat/` package with GraphQL, 6 modules (16 tools), AIClient interface, SSE handler
- Frontend: ChatBloc, ChatPage, DataPanel, SSE client, `/chat` route
- 47 Go tests + 5 Flutter tests passing
- Architectural change: SSE chosen over WebSocket for chat streaming

---

### [2026-03-09] Material 3 Theme Standardization (Frontend)
**Original:**
> Migrate hardcoded TextStyle to M3 theme styles. Fix AppBar visibility, scaffold backgrounds, popup tints, button visibility.

**Improved:**
> Comprehensive Material 3 theme standardization across Flutter frontend: (1) Define custom textTheme in app_theme.dart and migrate ~120 hardcoded TextStyle(fontSize:) to Theme.of(context).textTheme.* across 21 files. (2) Fix dashboard initial load race condition — auto-select first app, defer load via BlocListener. (3) Switch AppBar to primary blue with white foreground. (4) Centralize scaffoldBackgroundColor grey-50, remove 9 hardcoded overrides. (5) Fix preferences Save button blue-on-blue visibility. (6) Add popupMenuTheme/dialogTheme with white bg + transparent surfaceTintColor.

**Result:**
- 8 commits: typography (ce6002d), auto-select app (b9aa36e), deferred dashboard load (e0123e9), blank flash fix, AppBar theme (20aa855), scaffold bg (b311d44), Save button (c5d31b9), popup/dialog theme (3be9e1c)
- All 405 Flutter tests passing
- Frontend docs updated: REQUIREMENTS.md (theming standards), IMPLEMENTATION_LOG.md, prompts.md

---

### [2026-03-09] Welcome & Onboarding Flow — Hybrid Design (Documentation)
**Original:**
> Now I am thinking about how to welcome new signups. Via email, via a flow (maybe call the webhook URL of that flow, maybe an external app). Visualization flow needed, Excalidraw if necessary. I need custom option along with this — calling an external API (that may be a third-party flow builder with their own mailer).

**Improved:**
> Design a Hybrid Welcome & Onboarding Flow for LedgerGuard combining: (1) Webhook-triggered email drip campaign via n8n (self-hosted) + Postmark (transactional email), (2) In-app onboarding checklist with step tracking and progress banner, (3) Custom webhook escape hatch for third-party flow builders (Customer.io, Brevo, ActiveCampaign) with HMAC-signed payloads. Deliverables: visualization prompt file, PlantUML flow diagram, ADR-015 (n8n) + ADR-016 (Postmark), future.md entry. Documentation only — no code implementation.

**Result:**
- Created `docs/prompts/welcome-onboarding-flow.md` — full visualization prompt with 4 flows + 2 decision comparison tables
- Created `docs/welcome-onboarding-flow.puml` — PlantUML activity diagram of hybrid flow
- Added ADR-015 (n8n) + ADR-016 (Postmark) to DECISIONS.md
- Added P1 entry to future.md
- No code changes — documentation/visualization deliverable

---

### [2026-03-09] Billing System Design — Stripe + Trial-Freemium (Documentation)
**Original:**
> Implement my billing. How to introduce plans table? Feature list as config in table? Payment gateway as Stripe or Shopify. If we're providing manual app connection we can't direct him to Shopify right because of no access token? Or we can ask them to install during billing setup. I need custom option along with this — calling an external API (that may be a third-party flow builder with their own mailer).

**Improved:**
> Design LedgerGuard's billing system using Stripe (confirmed — Shopify Billing is merchant-only, Partner API has no billing endpoints, no Partner Tools marketplace exists). Model: 14-day free trial (all features) → FREE tier (limited: 1 app, no AI Chat/API Keys/Slack/export) → PRO (paid, unlimited) → ENTERPRISE (custom). Database-driven feature gating via plans + plan_features tables. Deliverables: visualization prompt, PlantUML diagram, ADR-017 (Stripe) + ADR-018 (Trial-Freemium), plan doc PLAN-20.

**Result:**
- Created `docs/prompts/billing-system-flow.md` — full visualization prompt with 4 flows + Stripe decision table + data model
- Created `docs/billing-system-flow.puml` — PlantUML activity diagram of billing lifecycle
- Added ADR-017 (Stripe) + ADR-018 (Trial-Freemium) to DECISIONS.md
- Created `docs/plans/PLAN-20.md` + updated PLAN_INDEX.md
- Added P1 entry to future.md
- No code changes — documentation/visualization deliverable

---

### [2026-03-09] Billing Visualization — PlantUML + Marketing Page
**Original:**
> Implement the plan: Stripe Billing Visualization — PlantUML + Marketing Page. Add payment money flow (USD → Stripe → fees → INR → bank) and Stripe Customer creation strategies to PlantUML. Create interactive marketing page at /billing-flow with 6 tabs (Lifecycle, Payment, Checkout, Webhooks, Gating, Upgrade). Update prompt file with Flow 5 + Flow 6.

**Improved:**
> Extend billing system documentation with two missing flows: (1) Payment Money Flow showing customer USD → Stripe processing → fee deduction (~2.9% + $0.30) → USD→INR conversion → developer bank payout (T+2 to T+7), and (2) Stripe Customer Creation Strategies comparing 3 options (At Signup [chosen], At First Checkout, At Trial End) with trade-off analysis. Create interactive marketing visualization page at `/billing-flow` following existing pattern (ShopifyMoneyFlow.tsx) with 6 selectable tabs, SVG-based animated flow diagrams, play/pause controls, and reference cards. Update `docs/prompts/billing-system-flow.md` with new flows and component structure.

**Result:**
- Updated `docs/billing-system-flow.puml` — added PaymentMoneyFlow + StripeCustomerCreation diagrams
- Created `marketing/site/app/billing-flow/page.tsx` — page wrapper with explanation sections
- Created `marketing/site/components/BillingFlowVisualization.tsx` — 6-tab interactive visualization
- Updated `docs/prompts/billing-system-flow.md` — added Flow 5 (Payment Money Flow) + Flow 6 (Stripe Customer Creation)
- Logged to `prompts.md`

---

### [2026-03-15] Shop Logos on Subscription Pages
**Original:**
> Implement the plan: Add Shop Logo to Subscription Pages. Subscription list and detail pages currently show letter initials. Display actual shop logo from Shopify Storefront API, falling back to letter initials when unavailable.

**Improved:**
> Create `shops` table (migration 000029) to store Shopify store brand data (logo, square logo, cover image) fetched from the public Storefront API (`https://{domain}/api/2026-01/graphql.json`, no auth required). Add `entity.Shop`, `repository.ShopRepository`, `PostgresShopRepository`, `ShopifyStorefrontClient.FetchBrand()`. Integrate brand fetch into sync service (only for new domains). Enrich subscription list/detail API responses with `shop_logo_url` and `shop_square_logo_url`. Update Flutter `Subscription` entity with logo URL fields. Replace letter-initial avatars in `SubscriptionTile` and `SubscriptionDetailPage` with `CachedNetworkImage` + letter fallback.

**Result:**
- Created migration 000029 (shops table with domain unique index)
- Created `entity.Shop`, `repository.ShopRepository`, `PostgresShopRepository`
- Created `ShopifyStorefrontClient` for public Storefront API brand fetching (including `shop { id }` for GID)
- Integrated brand fetch into `SyncService` (only fetches new domains)
- Updated subscription handler to include `shop_name`, logo URLs in list/detail responses
- Updated store health handler with shopRepo for logo + name enrichment
- Updated Flutter `Subscription` entity with `shopName`, `shopLogoUrl`, `shopSquareLogoUrl`, `displayName` getter
- Updated `SubscriptionTile`, `SubscriptionDetailPage`, and `StoreHealthPage` with `CachedNetworkImage` + letter fallback
- Replaced domain-parsing name logic with `displayName` (prefers real shop name)
- Added `cached_network_image` dependency to pubspec.yaml
- Updated `DATABASE_SCHEMA.md` and `IMPLEMENTATION_LOG.md`
- All backend tests pass, all Flutter tests pass

---

### [2026-03-18] Razorpay Subscriptions Integration (Test Mode)
**Original:**
> Implement the Razorpay Subscriptions Integration plan (8 incremental commits)

**Improved:**
> Integrate Razorpay Subscriptions into the Go backend for LedgerSpear B2B SaaS billing (Starter $249/mo, Pro $499/mo). 8 incremental commits: domain value objects, entity, repository interface + migration, PostgreSQL repo, Razorpay HTTP client, BillingService, HTTP handlers, wire everything. Test mode only.

**Result:**
- 8 commits implementing full Razorpay billing integration
- Domain: BillingPlan, BillingSubscriptionStatus, BillingSubscription entity
- Infrastructure: RazorpayClient (Basic Auth, HMAC webhook verification)
- Application: BillingService (checkout, status, webhook event routing)
- Handlers: POST /billing/checkout, GET /billing/status, POST /webhooks/razorpay
- Migration 000030: billing_subscriptions table
- Config: RazorpayConfig with env var overrides
- All tests pass, server starts without Razorpay config (graceful skip)

---

### [2026-03-18] Frontend Billing UI (Razorpay Integration)
**Original:**
> frontend changes

**Improved:**
> Add Billing/Subscription UI to Flutter app for the Razorpay billing flow. Follow existing Bloc + Clean Architecture pattern. Create BillingStatus entity, BillingRepository interface + API impl, BillingBloc, BillingPage with plan cards and Razorpay hosted checkout via url_launcher. Wire into DI, GoRouter, and settings page.

**Result:**
- Created `BillingStatus` entity with `fromJson`, display helpers
- Created `BillingRepository` interface + `ApiBillingRepository` (ApiClient)
- Created `BillingBloc` (LoadBillingStatus, StartCheckout events)
- Created `BillingPage` with current plan card, Starter/Pro plan cards, subscribe CTA
- Opens Razorpay `short_url` via `url_launcher` (no SDK needed)
- Registered in get_it DI, added `/settings/billing` GoRoute
- Added "Plan & Billing" tile to settings page
- Flutter analyze: 0 errors

---

### [2026-05-07] Finalize Revenue API Format
**Original:**
> Implement the following plan: Finalize Revenue API Format — Accept Numeric IDs + Add Usages-by-Subscription

**Improved:**
> Fix Revenue API DX: (1) batch endpoints accept numeric IDs via suffix matching, (2) add GET /usages?subscription_id={id} endpoint, (3) fix ReadModelBuilder to use chargeId as usage shopify_gid, (4) add admin rebuild-read-model endpoint, (5) update Postman + docs.

**Result:**
- 20 files changed across repos, services, handlers, router, Postman, docs
- Squashed into commit: `8acfa59`

---

### [2026-04-21] Queue-Based Async Sync System
**Original:**
> Implement the following plan: Queue-Based Sync System — Implementation Plan (5 phases A-E)

**Improved:**
> Implement a complete async, queue-based sync system per `docs/developer/QUEUE_SYNC_IMPLEMENTATION_PLAN.md` (v3). Five phases: (A) Foundation — Redis client, migrations, entities, repo interfaces/impls, config. (B) Queue core — enqueue/dequeue, distributed locks, dual-write progress, recovery. (C) Worker framework — processor interface, registry, context, worker pool. (D) 7 processors — transaction, snapshot, event, status, store, review, full_sync orchestrator. (E) HTTP layer — QueueSyncService, QueueSyncHandler with 5 endpoints, router + main.go wiring. Each phase must compile before proceeding. Feature-flagged via QUEUE_ENABLED.

**Result:**
- Implemented all 5 phases (29 new files, 4 modified)
- All existing tests pass
- Commit: `38bf1c2`

---

### [2026-05-07] Daily Catch-Up Sync (Transactions + Events)
**Original:**
> Implement the following plan: Daily Catch-Up Sync — Transactions + Events (Last 2 Days) [detailed plan with 8 files to modify]

**Improved:**
> Implement DailyCatchupScheduler (3 AM UTC, 2-day lookback) that enqueues transaction_sync + event_sync for all active apps. Add LookbackDays to SyncJobPayload (backward-compatible). Update TransactionProcessor to use lookback window. Add EnqueueCatchupSync to QueueSyncService. Admin endpoint: POST /api/v1/admin/sync/daily-catchup. Internal endpoint: POST /api/v1/internal/sync/daily-catchup for Cloud Scheduler. Update Postman collection.

**Result:**
- 11 files changed (1 new: `daily_catchup_scheduler.go`)
- `queue.go`, `transaction_processor.go`, `queue_sync_service.go`, `admin.go`, `router.go`, `main.go`, Postman collection, IMPLEMENTATION_LOG, DECISIONS (ADR-032), docs/developer/31
- Commit: `1f4b76c`

---

### [2026-05-07] User Personas PlantUML Diagram (9 initial)
**Original:**
> want puml whatever diagram which shows for example: client has no website or anything they just had a embeded shopify app. so they will use my app to see installations, subscriptions. example 2: client has non embeded app... [6 examples of different user types]

**Improved:**
> Create a PlantUML use-case diagram mapping every distinct user persona for LedgerGuard, showing what features each persona uses and why they'd pay. Include 9+ personas: Embedded-Only Dev, Non-Embedded Dev, API-First Dev, Notification-Only, Mobile-First Dev, AI Power User, Agency/Multi-App, Finance/Compliance, Marketplace Veteran. Group features into packages. Add pricing tier legend.

**Result:**
- Created initial `docs/diagrams/puml/USER_PERSONAS.puml` with 9 personas
- Identified 6 additional personas needed (Freemium Dev, Investor, CS Manager, Support Lead, Side-Project Dev, Growth/Marketing)
- Expanded to 15 personas with `docs/USER_PERSONAS.md` (feature coverage matrix, pricing tiers, gap analysis)
- Restructured into mindmap overview + 3 focused group diagrams after original was visually unreadable
- Files: `USER_PERSONAS.puml`, `USER_PERSONAS_1_dashboard.puml`, `USER_PERSONAS_2_api_ops.puml`, `USER_PERSONAS_3_power.puml`, `USER_PERSONAS.md`
- Commit: `9b1aa89` (squashed from 4 commits)

---

### [2026-05-07] Missing UI Features Gap Analysis
**Original:**
> now note missing ui feature or menus from whatever we discussed and add it to future

**Improved:**
> Review all 15 user personas and their required features from USER_PERSONAS.md. Cross-reference with existing Flutter app screens/menus in both frontend/app (Bloc) and frontend-flutter (Provider). Identify every UI feature, screen, or menu item referenced in personas but not yet built. Append as actionable items to future.md grouped by feature area with priority, description, backend readiness, and persona references.

**Result:**
- 18 missing UI features added to `future.md` across 8 areas: Conversion & Growth, Reporting & Export, Notifications, Risk & CS, Dashboard, Reviews, Mobile, Sync & Data
- Key gaps: conversion funnel, PDF/CSV export, weekly digest, at-risk outreach list, global domain search, AI brief card, revenue concentration, sync jobs history
- Commit: `9b1aa89` (included in squash)

---

## Prompt: Mock Shopify Partner API Server + Admin UI + Webhook Tester

**Date:** 2026-05-07

**Original Prompt:** Implement the following plan: Mock Shopify Partner API Server + Admin UI + Webhook Tester

**Improved Prompt:** Build a Ruby/Sinatra mock server at `mock-shopify-api/` that serves Shopify Partner API GraphQL responses based on 4 YAML-defined personas (Solo/Growing/Power/Churning). Include admin UI for viewing/editing persona data and webhook tester panel. Modify Go backend to support `partner_api_url` config override for routing API calls to the mock server.

**Result:**
- Mock server with 4 personas, GraphQL endpoint, admin UI, and webhook tester
- Backend `WithBaseURL()` option + `partner_api_url` config field
- `config.mock.yaml` for running backend against mock server
- All Go tests pass, mock server verified with curl

---

### [2026-05-07] Fix App Filter API Calls + Transaction Upsert + Disconnect Cleanup
**Original:**
> Fix the providers so that when an app is selected, it triggers API calls in live mode. Also fix the transaction upsert to include app_id in ON CONFLICT. And make sure disconnect flow resets all providers to demo mode.

**Improved:**
> Audit and fix all 8 data providers (Dashboard, Store, Subscription, Transaction, Earnings, Events, Risk, Analytics) so `setSelectedApp()`/`setAppFilter()` triggers `load*()` when in live mode. Fix `transaction_repository.go` ON CONFLICT to include `app_id = EXCLUDED.app_id`. Add debug logging to `ledger_service.go` (charge type breakdown, domain count, subscription count). Ensure `connect_shopify_screen.dart` disconnect calls `setDemoMode(true)` on all 10 providers.

**Result:**
- 8 providers fixed with live-mode API load triggers
- Transaction upsert ON CONFLICT now includes app_id
- Ledger service has 4 new debug log statements
- Disconnect flow resets all 10 providers to demo mode

---

### [2026-05-07] Multi-User Team Access Model Design
**Original:**
> Design the multi-user / team access model for LedgerGuard. Allow team members (co-founders, VAs, bookkeepers) to access the same data. Include organizations, roles, invitations, audit log, per-member notifications, API key scoping, SSO/SAML (PRO), org-level webhooks.

**Improved:**
> Design a comprehensive multi-user team access model with: (1) Organizations as top-level data-owning entity replacing user-level ownership; (2) Multi-org support (user belongs to multiple orgs); (3) Role-based access (OWNER/ADMIN/VIEWER) with plan-based member limits (FREE=1, STARTER=3, PRO=10); (4) Member lifecycle (invite→active→suspend→remove); (5) Org audit log; (6) Per-member notification preferences; (7) API key scoping to org; (8) SSO/SAML for PRO; (9) Org-level webhooks; (10) Zero-downtime migration strategy with backfill. Include new DB tables, API endpoints, middleware, Flutter UI changes, and documentation artifacts.

**Result:**
- Full design document with 4 new tables (organizations, org_members, org_invitations, org_audit_log)
- 3 modified tables (partner_accounts, billing_subscriptions, api_keys)
- 20+ new API endpoints with role-based access
- OrgContextMiddleware design
- Member lifecycle state machine
- Plan-based team limits
- 10-phase implementation plan
- Zero-downtime migration strategy

---

### [2026-05-07] Multi-User Team Access Model — Full Implementation
**Original:**
> Implement the following plan: Part 1 (documentation audit) + Part 2 (multi-user team access model) across all phases. Then: frontend changes done? postman collection api done? → yes do both.

**Improved:**
> Execute the full multi-user org model implementation plan across 8 phases: (A) DB migration 000036 + domain entities + value objects + repository interfaces; (B) PostgreSQL repository implementations + OrgService + OrgAuditService; (C) 24 unit tests for org service with mock repos; (D) OrgContextMiddleware for org resolution + role/status checking; (E) OrgHandler (15 endpoints) + OrgAuditHandler + router wiring with X-Org-Id CORS; (F) Flutter organization UI — models, service, provider, team screen, audit log screen, org switcher widget, wiring into main.dart/app.dart/app_shell/settings; (G) Postman collection with 16 org endpoints; (H) Documentation — DATABASE_SCHEMA.md, DECISIONS.md (ADR-033, ADR-034), IMPLEMENTATION_LOG.md, all PlantUML diagrams (ER, C4, SEQUENCE, webhook, new 36-org-management).

**Result:**
- Migration 000036: 4 new tables (organizations, org_members, org_invitations, org_audit_log) + org_id on partner_accounts/api_keys
- Domain: organization.go entity, 3 value objects (OrgRole, MemberStatus, InvitationStatus)
- 4 repository interfaces + 4 PostgreSQL implementations
- OrgService: create org, invite (plan limits), accept, suspend, unsuspend, change role, webhooks
- OrgAuditService: separate from existing user-level AuditService
- 24 unit tests — all passing
- OrgContextMiddleware: resolves org from URL/{orgId} or X-Org-Id header, auto-selects single org
- OrgHandler: 15 HTTP endpoints wired in router
- Flutter: organization_model.dart, organization_service.dart, organization_provider.dart (with ApiClient.setOrgId wiring)
- Flutter UI: TeamScreen (members + invite dialog + suspend/remove), AuditLogScreen, OrgSwitcher (desktop rail + tablet drawer)
- Flutter wiring: main.dart (provider registration), app.dart (routes), settings_screen.dart (Organization card), app_shell.dart (OrgSwitcher)
- flutter analyze: 0 issues
- Postman: "19 - Organizations" folder with 16 requests + 4 collection variables
- ER_current.puml: +4 entities, +10 relationships, +4 notes
- C4_current.puml: +OrgService, +OrgHandler, +OrgContextMW, +4 new REST handlers (Transaction/Store/Event/Risk)
- SEQUENCE_current.puml: +4 flows (invite, accept, suspend/unsuspend, org switch)
- New: 36-org-management-sequence.puml (6-page detailed org flows)
- Updated: 14-webhook-processing-sequence.puml (app installed + reinstall flow)
- ADR-033: ON CONFLICT includes app_id
- ADR-034: Organizations as top-level data-owning entity
- Commit: `5bd4f29`

---

### [2026-05-08] Wire Org Context into Existing Data Endpoints
**Original:**
> Implement the plan: Wire Org Context into Existing Data Endpoints

**Improved:**
> Complete the org model wiring by: (1) adding OrgID to PartnerAccount entity and FindByOrgID to repository interface, (2) creating resolvePartnerAccount helper that prefers org-based lookup with user-fallback, (3) replacing FindByUserID in all 26 handler call sites across 14 files, (4) adding OrgContextMW to /apps, /sync, /metrics, /integrations route groups, (5) adding selected_org_id to user_preferences for backend persistence, (6) updating documentation. Maintain backward compatibility — single-org users auto-select, multi-org users use X-Org-Id header.

**Result:**
- Phase 1: Entity + repo interface + persistence (org_id on all queries, scanOne DRY refactor)
- Phase 2: resolvePartnerAccount helper + lookupAppID rewrite
- Phase 3: 26 call sites in 14 handler files updated
- Phase 4: OrgContextMW on 4 route groups (guarded)
- Phase 5: Migration 000038 + GET/PUT /user/preferences/selected-org (backend persistence instead of Flutter SharedPreferences, per user request)
- Phase 6: IMPLEMENTATION_LOG, DECISIONS (ADR-035), DATABASE_SCHEMA, all PlantUML/Excalidraw/developer docs/Postman
- 10 test mocks updated with FindByOrgID stubs
- 52 files changed, `go build ./...` clean, `go test ./...` all pass
- Commit: `4021029`

---

### [2026-05-09] Events & Webhooks Page Improvements
**Original:**
> Implement the plan: Events & Webhooks Page Improvements

**Improved:**
> Fix Events page: add 4 missing EventType enum values (appReactivated, appDeactivated, subscriptionFrozen, subscriptionUnfrozen) with Shopify API aliases, add icons/colors/badges for new types, fix KPI cards to count from unfiltered events, wire eventType filter to API. Fix Webhooks page: change mockWebhooks from final to getter for fresh timestamps, add demo mode toggle wired to DemoModeCoordinator, add app filter and time range toggle (Today/Week/Month), make KPI cards respect selected time range.

**Result:**
- Commit 1: Events page fixes (5 files)
- Commit 2: Webhooks page fixes (5 files)
- Commit 3: Documentation (4 files)
- `flutter analyze` clean

---

### [2026-05-09] Analytics & Earnings — Complete Wiring & Missing Features

**Original:**
> Implement the following plan: [Analytics & Earnings — Complete Wiring & Missing Features Plan with 6 phases, 15 commits]

**Improved:**
> Implement the 6-phase plan to (1) fix the P1 mock-data-leaking bug in all 5 analytics tabs, (2) wire existing backend APIs to earnings page tiers/fee-calculator/status and to MRR movements, (3) build 4 new backend endpoints (forecasting engine with linear+exponential models, cohort retention, monthly profit P&L, revenue concentration), (4) wire all new endpoints to their frontend analytics tabs with model selector/empty states, (5) add 3 enhancements (revenue concentration, historical snapshot browser, 30-day earnings outlook), (6) update documentation. Execute in dependency order: Phase 1 → 2a → 2b → 3a-3d (parallel) → 4a-4d → 5a-5c → 6.

**Result:**
- 15 commits across all 6 phases
- ~50 files changed (backend + frontend)
- All Go tests pass, `flutter analyze` clean

### [2026-05-09] Snapshot Strategy — Daily Backfill, Query-Time Aggregation & Trend API
**Original:**
> Implement the following plan: [Snapshot Strategy — Daily Backfill, Query-Time Aggregation & Trend API with 5 phases, 8 commits]

**Improved:**
> Implement ADR-041: single daily table with query-time downsampling. (1) Fix DEV LIMIT in snapshot_processor.go (1m → 12m). (2) Optimize `BackfillHistoricalSnapshots` from O(365×n) to O(n log n) with sort-once + pointer advancement + UpsertBatch. (3) Add Granularity value object (DAILY/WEEKLY/MONTHLY) + DownsampleSnapshots (picks last snapshot per period). (4) Create REST `GET /apps/{appID}/metrics/trend?granularity=weekly` + enhance GraphQL `metricsTrend` with granularity enum. (5) Wire Flutter frontend to trend API with weekly granularity for Revenue tab chart. (6) Update docs: ADR-041, DATABASE_SCHEMA, TAD, IMPLEMENTATION_LOG, future.md, verification, prompts.

**Result:**
- 19 files changed across backend + frontend
- 9 new tests (4 backfill optimization + 5 downsampling)
- All Go tests pass, flutter analyze clean
- ADR-041 documented in DECISIONS.md

---

### [2026-05-09] Wire Dashboard Preferences — Dynamic KPIs + Widgets via Backend API
**Original:**
> Implement the plan: Wire Dashboard Preferences — Dynamic KPIs + Widgets via Backend API

**Improved:**
> Implement end-to-end dashboard customization: (1) Fix backend `defaultPreferences()` to match current dashboard layout, (2) Add `getDashboardPreferences()` / `saveDashboardPreferences()` to `UserPreferencesService`, (3) Create a KPI + widget registry mapping IDs to rendering config, (4) Make `DashboardProvider` load/save prefs and expose `primaryKpis`/`secondaryWidgets`, (5) Replace hardcoded dashboard cards with dynamic registry-based rendering including new `_EarningsOverviewCard`, (6) Add Dashboard Customization section in Settings with checkbox toggles (max 4 KPIs enforced), (7) Wire `userPreferencesService` into `DashboardProvider` in `main.dart`.

**Result:**
- 7 files changed (1 new registry, 6 modified)
- Backend defaults aligned to actual dashboard
- Dashboard renders KPIs and widgets dynamically from user preferences
- Settings screen allows toggling KPIs (max 4) and secondary widgets
- flutter analyze: 0 issues, backend builds clean

---

## Prompt 39: Wire Settings Preferences — Notification, Sync & Workspace via Backend API

**Date:** 2026-05-09

**Original prompt:** Wire Settings Preferences — Notification, Sync & Workspace via Backend API (detailed plan with 10 phases, gap analysis, migration SQL, endpoint specs, frontend wiring)

**Improved prompt:** Implement full-stack wiring of Settings page preferences to backend API: extend notification_preferences table with 6 new columns (migration 000039), add sync/workspace columns to user_preferences (migration 000040), update backend entity/repo/handler, add GET/PUT settings endpoints, wire frontend SettingsProvider to API with optimistic updates, create PlantUML sequence diagram, update all documentation.

**Result:**
- 18 files changed (6 new, 12 modified)
- 2 migrations (000039, 000040) adding 11 new columns across 2 tables
- Backend: entity + repo + handler updated, 2 new endpoints registered
- Frontend: service methods + SettingsProvider wired to API + screen loads on open
- PlantUML sequence diagram created
- go build: clean, flutter analyze: 0 issues

---

## Prompt 40: Diagram Audit & Update

**Date:** 2026-05-09

**Original prompt:** run diagram audit

**Improved prompt:** Execute `docs/prompts/diagram-audit-prompt.md` — audit all architecture diagrams (PlantUML, Excalidraw, sequence), update outdated ones, create missing diagrams for backend and frontend-flutter.

**Audit findings:**
- `C4_current.puml` — CURRENT (393 lines)
- `ER_current.puml` — OUTDATED (missing migrations 000039/000040 columns)
- `SEQUENCE_current.puml` — CURRENT (22 flows, 1563 lines)
- 35 feature diagrams (01–39) — ALL CURRENT
- 12 excalidraw files — UNKNOWN (binary format)
- `frontend-flutter/docs/MOBILE_NAVIGATION.puml` — CURRENT
- `frontend/docs/SCREENS.puml` — OUTDATED (Bloc version, not active)

**Actions taken:**
1. **Updated** `docs/ER_current.puml` — Added 6 notification_preferences columns + 5 user_preferences columns from migrations 000039/000040
2. **Created** `frontend-flutter/docs/SCREENS.puml` — Full screen flow diagram (auth screens, AppShell, 13 navigation branches, sub-routes)
3. **Created** `docs/diagrams/puml/40-flutter-provider-service-graph.puml` — Provider → Service → API dependency graph (16 providers, 13 services, DemoModeCoordinator)
4. **Created** `docs/diagrams/puml/41-backend-api-endpoint-map.puml` — All ~85 REST endpoints grouped by domain, color-coded by auth scheme

**Result:**
- 1 diagram updated, 3 new diagrams created
- All current diagrams verified against codebase
- No deletions, no code changes

---

## Prompt 41: Diagram Audit (second run — Postman focus)

**Date:** 2026-05-09

**Original prompt:** run diagram audit

**Improved prompt:** Re-run diagram audit with new Postman collection step added. Diagrams already current from prior run — focus on Postman gap analysis.

**Postman audit findings:**
- 2 endpoints missing (GET/PUT /user/preferences/settings)
- 4 request bodies outdated (dashboard, default-app, selected-org, notification-preferences)
- 1 ghost route (PUT /integrations/shopify/token — doesn't exist in router)

**Actions taken:**
1. Added GET + PUT `/user/preferences/settings` requests
2. Fixed dashboard prefs body (primary_kpis + secondary_widgets)
3. Fixed default-app body (field renamed to default_app_id)
4. Fixed selected-org body (field renamed to selected_org_id)
5. Fixed notification-preferences body (added 6 new fields)
6. Fixed ghost PUT token → changed to POST (actual method)

**Result:**
- Postman collection now matches router.go (107 routes, all covered)
- Valid JSON verified

---

### [2026-05-09] Move Dashboard Customization to Settings Sub-Page

**Original:**
> Move the Dashboard card (KPI + widget checkboxes) out of the main settings page into a /settings/dashboard sub-page, matching the Team/AuditLog/ConnectShopify pattern. Log rejected alternatives to future.md.

**Improved:**
> Extract the ~50-line Dashboard customization card from `settings_screen.dart` into a new `DashboardSettingsScreen` at `/settings/dashboard`. Replace inline checkboxes with a navigation ListTile. Register GoRoute. Update SCREENS.puml. Log two rejected alternatives (all sub-pages, collapsible sections) to `future.md`.

**Result:**
- 1 new file: `dashboard_settings_screen.dart`
- 4 modified: `settings_screen.dart`, `app.dart`, `SCREENS.puml`, `future.md`
- `flutter analyze` — no issues

---

### [2026-05-09] Diagram Audit

**Original:**
> run diagram audit

**Improved:**
> Execute full diagram audit per `docs/prompts/diagram-audit-prompt.md`. Audit all PlantUML, Excalidraw, and sequence diagrams in `docs/`. Update outdated diagrams, verify Postman collection against `router.go`, check frontend-flutter diagrams, and ensure consistency.

**Result:**
- **37 numbered diagrams** (01–40): all CURRENT, no updates needed
- **Core diagrams** (ER_current, C4_current, SEQUENCE_current): all CURRENT
- **Frontend diagrams** (SCREENS.puml, MOBILE_NAVIGATION.puml): CURRENT
- **41-backend-api-endpoint-map.puml**: OUTDATED → fixed 5 issues (missing `GET /metrics/aggregate`, wrong paths for refresh-install-count / reviews/scrape / internal sync, missing invitation ID param), updated count ~85 → ~107
- **Postman collection**: Fixed 9 parameter name mismatches (apiKeyId→id, memberId→userId, invitationToken→token, invitationId→id), added GET /graphql endpoint, replaced hardcoded IDs with variables

---

### [2026-05-10] Shopify Ecosystem Diagram

**Original:**
> I also want a Shopify ecosystem diagram (any one or more puml + excalidraw) includes Shopify App Store, embedded app, non-embedded app, website theme, shops, admin account, partner account, dropshippers, external apps for shops & admins & partners, any external apps who help Shopify & other ecosystem like Amazon. Also highlight LedgerGuard's position.

**Improved:**
> Create a comprehensive Shopify Ecosystem diagram set with all actors, platforms, APIs, extension surfaces, and external integrations. Produce 3 files: (1) full ecosystem PlantUML component diagram, (2) LedgerGuard-focused PlantUML showing data/money flows through the ecosystem to LedgerGuard, (3) Excalidraw visual map. Enriched with Shopify AI assistant's response covering all account types, API surfaces, extension types, and ecosystem categories.

**Result:**
- `docs/diagrams/puml/42-shopify-ecosystem.puml` — Full ecosystem (~80 components, 13 actor types, 8 external categories)
- `docs/diagrams/puml/43-ledgerguard-in-shopify-ecosystem.puml` — LedgerGuard-focused: money flow, data ingestion, processing pipeline, user types
- `docs/diagrams/shopify-ecosystem.excalidraw` — Visual map (138 elements, 5 color-coded zones)

### [2026-05-18] Diagram Audit

**Original:**
> run diagram audit

**Improved:**
> Execute the full diagram audit prompt at `docs/prompts/diagram-audit-prompt.md`. Audit all 63 diagrams (PlantUML, Excalidraw, sequence) across backend + frontend-flutter. Identify outdated diagrams, update them to match current codebase, create missing ones, verify Postman collection completeness, and run a consistency pass across all diagrams.

**Result:**
- **ER_current.puml** — Added `billing_subscriptions` entity, updated `shops` (6 new fields), added `app_store_slug` to `apps`, added relationship + notes
- **C4_current.puml** — Added 6 missing handlers (ForecastHandler, CohortHandler, ReviewHandler, NotificationPreferencesHandler, DeviceHandler, BillingHandler), 7 missing repos + impls (Shop, AppReview, BillingSubscription, DeviceToken, NotificationPreferences, Revenue, AppEvent), 3 domain services (EarningsCalculator, ForecastingEngine, FeeVerificationService), 3 value objects (BillingPlan, BillingSubscriptionStatus, Granularity), Apps chat module, fixed ChatHandler WebSocket→SSE
- **41-backend-api-endpoint-map.puml** — Updated title from ~107 to ~127 endpoints, removed phantom `GET /api/v1/usages` endpoint
- **40-flutter-provider-service-graph.puml** — Added ApiKeyProvider→API and WebhookProvider→API arrows
- **SEQUENCE_current.puml** — Updated Flow 14 from WebSocket to SSE (title, note, protocol)
- **18-ai-chat-tool-loop-sequence.puml** — Fixed WebSocket→SSE references (participant, message arrow)
- **18-ai-chat-modules-component.puml** — Fixed WebSocket→SSE references (component, protocol note)
- **Postman collection** — Verified 110 entries cover all 127 router endpoints (GET+PUT pairs consolidated); minor issues noted (duplicate token endpoint, phantom usages path)
- **No new diagrams needed** — All candidate diagrams from audit prompt already exist

---

### [2026-05-18] Sync Pipeline Blueprint — Reusable Agent File
**Original:**
> Create a reusable sync pipeline blueprint extracting production patterns from LedgerGuard's queue system.

**Improved:**
> Extract all 14 production bug fixes, distributed locking patterns, wave-based orchestration, crash recovery, and cooperative cancellation from LedgerGuard's sync pipeline into a standalone, language-agnostic blueprint file (`docs/blueprints/SYNC_PIPELINE_BLUEPRINT.md`) with 18 sections covering architecture, state machine, Lua lock scripts, worker pool, orchestrator, progress tracking, recovery, schedulers, pitfall catalog, implementation checklist, and extension point registry. Target: ~1000 lines, usable as CLAUDE.md include, AI agent prompt, or developer checklist.

**Result:**
- Created `docs/blueprints/SYNC_PIPELINE_BLUEPRINT.md` (~1400 lines, 18 sections)
- Added "Reusable Blueprints" section to `CLAUDE.md`
- Added blueprint cross-reference to ADR-022 in `DECISIONS.md`

---

### [2026-07-25] Fix: Events storeDomain Filter Resolves to Shop GIDs
**Original:**
> pending work is complete? yes, close those gaps and commit

**Improved:**
> The uncommitted app-events fix (resolve `?storeDomain=` to shop GIDs) is functionally complete but violates the mandatory workflow: no test covers the new resolution logic, and IMPLEMENTATION_LOG / TEST_PLAN / prompts / verification are not updated. Close those gaps: (1) add a table-driven handler test for domain→GID resolution plus the no-match ILIKE fallback, (2) log the fix to IMPLEMENTATION_LOG.md and TEST_PLAN.md (EVT-001..005), (3) add `backend/server` and `frontend/app/.firebase/` to .gitignore and untrack the committed binary, (4) append a verification checklist, then commit as a clean `fix:` commit separate from the pending `docs:` wireframe/diagram batch.

**Result:**
- Added `TestEventHandler_List_StoreDomainResolvesToShopGIDs` (table-driven: match → resolved GID, no-match → fallback) — full backend suite green
- Logged to `IMPLEMENTATION_LOG.md` (2026-07-25 entry) and `TEST_PLAN.md` (section 16, EVT-001..005)
- Added `backend/server` + `frontend/app/.firebase/` to `.gitignore`; `git rm --cached backend/server` (untracked 62MB binary)
- Appended verification checklist to `verification.md`

---

### [2026-07-29] Diagram Audit — Reports Paging Feature
**Original:**
> run diagram audit

**Improved:**
> Execute `docs/prompts/diagram-audit-prompt.md`: audit all PlantUML/Excalidraw/sequence diagrams (backend + frontend-flutter) against the current codebase, focusing on the newly-shipped reports work (16 report endpoints + `limit`/`offset` paging + `<rows>Total`; frontend report screens + dedicated `/reports/<name>/<entity>` paginated detail routes reusing `DataLoadingMixin`). Update outdated diagrams, create missing ones, verify the Postman collection, don't delete diagrams or touch app code, then log here.

**Result:**
- **`41-backend-api-endpoint-map.puml`** — added the entire **Reports** domain (16 endpoints under `/api/v1/apps/{id}/reports/`) with real query params: `from`/`to`, `format=csv`, `segment` (revenue-at-risk), and `limit`/`offset` paging on the 8 list-table reports annotated with their pre-paged total fields (`chargesTotal`/`storesTotal`/`rowsTotal`/`eventsTotal`/`newStoresTotal`).
- **`backend/postman/LedgerGuard.postman_collection.json`** — added folder `07a - Reports` (16 requests) with disabled-by-default `from`/`to`/`limit`/`offset`/`segment`/`format=csv` params; JSON re-validated.
- **`40-flutter-provider-service-graph.puml`** — added 16 report providers + 16 services (1:1 constructor injection) + edges to ApiClient + DemoModeCoordinator wrapping; note on the `fetch<Rows>Page()` paged methods.
- **`DATA_LOADING.puml`** — corrected the mixin's 3 listeners (Apps/NavigationRefresh/SyncStatus) + full trigger set; enumerated the report **detail** screens now also using `DataLoadingMixin`.
- **`frontend-flutter/docs/SCREENS.puml` + `MOBILE_NAVIGATION.puml`** — added Reports index → 16 report screens → 8 "View all" paginated detail screens (preview→detail drill-down).
- **NEW `docs/diagrams/puml/53-report-paging-preview-detail-sequence.puml`** — sequence for the preview (limit=8) → "View all" → paged detail (limit=50&offset, `parsePaging`/`pageSlice`, KPIs/CSV stay full-set) → `LgPaginatedTable` Prev/Next flow.
- Verified current (no change): `39-settings-preferences`, `05-sync-pipeline`, `31-queue-sync-system`.
- All changed/new `.puml` pass `plantuml -checkonly`; Postman JSON valid.
- **Flagged (not deleted, per directive):** `integrations/shopify/oauth` + `/callback` appear in the API map + Postman but no longer exist in `router.go` (only manual-token routes remain) — remove in a follow-up once confirmed. `docs/diagrams/frontend-screen-flow.excalidraw` (hand-laid, no Reports content) flagged for regeneration rather than risky hand-editing of its JSON.

---

### [2026-12-16] Context Restore + Logging Derivation + Observability ADRs

**Original:**
> I'm resuming this project after several months away. [...] reconstruct the project context from the existing files [...] Last things I remember: a logging system, and a Hetzner account block. [...] Then: use the derivations skill to write a WANT→NEED→ADD doc for this logging system, because I want to revisit later and introduce it in other projects.

**Improved:**
> (1) Reconstruct project state from the repo alone — git history, open PRs/issues, docs — without inventing missing context; identify what the "logging system" and "Hetzner account block" were. (2) Write a grounded `WANT→NEED→ADD` derivation of the logging subsystem with every ADD cited `file:line`, verified from code rather than from the runbook, unbuilt steps marked in the step. (3) Review it adversarially against the code and fold corrections in as dated lines. (4) Record the previously-undocumented decisions behind the stack as ADRs, honestly marking what was never evaluated. (5) Note deferred observability scope and an ops-alerting design in `future.md`.

**Result:**
- **Context restored:** "logging system" = PR #99 (zap + ecszap structured logging, merged). "Hetzner account block" = the Hetzner box (account K0387809126) **cancelled for non-payment in 2026-09**; Postgres + Redis data lost; `docs/DISASTER_RECOVERY.md` was the last thing written (now merged as PR #109). **Backend still down** — `api.ledgerspear.com` resolves but `/health` does not respond.
- **NEW `docs/derivations/logging-and-log-search.md`** — 18-step chain, 59 cited `file:line` refs, reviewed against the code. Review **changed its conclusion**: the centrepiece listed 5 places `request_id` is absent and claimed completeness; there are **9**. Newly found: chi's own access log (`router.go:95`, registered before `RequestID`, and not bridged because chi holds its own `log.Logger`), panic stacks to stderr, `TriggerSync`'s `context.Background()` goroutine (`sync_service.go:135-141`), and `http.Server` with no `ErrorLog`. 11 dated corrections recorded in-step.
- **Corrected two runbook claims:** `LOGS_MCP_SETUP.md` says "only two deliberate stdlib `log` calls remain" (there are **six**) and calls `RedirectStdLog` a third-party safety net (it is **load-bearing for the domain layer**, which may not import zap per CLAUDE.md §3).
- **NEW `docs/derivations/log-store-postgres-proposed.md`** + `README.md` index with the 050→051→052 reading order.
- **`DECISIONS.md` ADR-050/051/052** — zap+ecszap; ES+Vector+MCP-over-SSH; and Postgres-behind-an-env-gate as a **retained parallel option** (not a supersession), with a 4-option comparison table. 050/051 record honestly that **alternatives were never evaluated** and that `log/slog` has no counter-argument on record.
- **`future.md`** — deferred observability scope + an ops-alerting design (alert on DB state, not log lines; external pinger + backup dead-man's-switch first; Watcher excluded by the ES basic licence).
- **PII finding:** three sites log plaintext email addresses (`org_service.go:173`, `auth.go:115`, `email_noop.go:21`) — shipping log-shipping as specified would make the store searchable by customer email.
- Merged PR #109 + #105. **PR #108 (Elasticsearch) deliberately left open** pending the ES-vs-Postgres choice.

---

## S1 batch — the three cheap fixes (2026-12-17)

**Original:**
> do #2

**Improved:**
> Execute step 2 of the post-derivation plan: the three S1 fixes that need no running host — the admin gate (F1/F2), the transaction `ON CONFLICT` key (F4), and the Partner-client cent truncation (F13). TDD each (failing test first), one commit per fix on a branch off `main`, full `go test ./...` before each commit, and update `DATABASE_SCHEMA.md` / `DECISIONS.md` / `IMPLEMENTATION_LOG.md` / `TEST_PLAN.md` / `verification.md` / `docs/DERIVATION_FINDINGS.md` as each lands. Do the cent fix first — it changes what a resync produces, so it must be in before the Hetzner rebuild re-ingests everything.

**Result:**
- `633f675` **F13** — `parseAmountCents` parses the decimal digits directly instead of `int64(dollars*100)`. The old code lost a cent on most real amounts because 19.99 is 19.989999999999998 in binary float.
- `1508606` **F4** — migration 48 + composite conflict target on transactions, finishing the follow-up ADR-048 recorded and never did. Added a source-level guard test and **verified it fails when the fix is reverted**, since this package has no DB harness.
- `5a0fd89` **F1/F2** — `/admin` moved off `RequireRoles(ADMIN, OWNER)`, which could not deny anyone, onto an email allowlist (ADR-053). Also found and fixed an unqualified `DELETE FROM shops` that wiped every tenant's shop cache when resetting one app.
- **Two new findings while in the code:** F70 (`api_usage_status` has the same unscoped upsert *and no `app_id` column* — schema change, needs confirmation) and F71 (`TestGetCohorts_JSON` has been red on `main` since before this batch; it asserts a hardcoded `2026-05` cohort).
- **Honest gap:** the `shops` scoping SQL and the two-apps-same-GID upsert are reviewed but not executed — there is no database test harness in the repo.

**Reusable pattern:** when fixing a defect in a package with no integration-test harness, write the guard at whatever level *is* testable (here: a source scan for the wrong SQL shape) and prove it works by reverting the fix and watching it fail. A guard you never saw go red is not a guard.

---

## Backups and the dead-man's switch (2026-12-17)

**Original:**
> start next

**Improved:**
> Execute step 3 of the post-derivation plan: implement finding F9 — the nightly `pg_dump` that `docs/DISASTER_RECOVERY.md` §5 specified and nobody built. Write the backup script, its installer and a restore test under `scripts/backup/`, with tests that stub `docker`/`rclone`/`curl` so they run with no host and no database. The script must refuse to report success on a dump it cannot verify or that never left the box, and must ping a dead-man's switch so that silence is the alert. Do not SSH anywhere; produce the commands for me to run. Update the runbook, `deploy/.env.example`, and the usual doc set.

**Result:**
- `scripts/backup/pg-backup.sh` with five success gates and a `/fail` ping on every failure path; `install-backup.sh`; `restore-check.sh`; 31 assertions across two stub-driven test scripts.
- `DISASTER_RECOVERY.md` §5 rewritten around the scripts, plus a new §5a on uptime monitoring that states the thing that actually matters: the monitor has to live off the box, because nothing on the VPS can tell you the VPS is gone.
- **Writing the tests found three real bugs in the script** — a `&&`-guarded `require_tool` that exited under `set -e`, failures raised as `cmd || die` never reaching the ERR trap so `/fail` was skipped for most failures, and an error-reporting line that could itself fail and lose the real cause.
- **The test harness fooled itself once:** 400 repeated bytes gzip to ~30, so the "archive too small" case was passing a dump that should have cleared the floor. Incompressible padding fixed it.

**Reusable pattern:** for a backup script, test the *rejection* branches, not the happy path. The happy path is the easy half; the dangerous state is a script that reports success on a truncated or empty dump, because it silences the monitor at the same time. And make the padding in such tests incompressible, or the size assertions are theatre.

---

## Tenant isolation batch (2026-12-17)

**Original:**
> proceed

**Improved:**
> Fix the remaining S1 tenant-isolation findings as one batch — F6 (review handler serves any tenant's reviews), F7 (nine chat GraphQL resolvers take an unchecked id), F8 (member management ignores the acting org) — plus F12 (non-constant-time internal key compare) since it is two lines. They are the same bug four times, so fix them with one consistent answer rather than three different ones. TDD each, one commit per finding, full `go test ./...` before each, then review before merge. No host required.

**Result:**
- Four commits, four findings, one shape: *an ID arrives from the client and nothing checks it belongs to the caller.* Consistent answer everywhere — resolve the caller's scope, compare, return **not found** rather than **forbidden**, because confirming an id exists in another tenant is itself the leak.
- F6's test fails on the old code with **200 and the victim's reviews**. F8's asserts no state change *and* no audit row — the old code wrote the audit entry into the victim org's log, so their owner would have seen one of their own admins do it.
- **The number worth keeping:** gating the resolvers made **ten pre-existing tests fail with "authentication required"** — one per resolver. The suite had been green precisely because nothing was checked.
- Checked the three sibling `appRepo.FindByID` sites before assuming F6 was isolated; `sync.go` and `queue_sync.go` already had ownership checks.

**Reusable pattern:** when several findings share one root shape, fix them as a batch and give them a single answer. Separate PRs produce three slightly different conventions — 403 here, 404 there, a silent empty list somewhere else — and the inconsistency is what the next reviewer has to re-derive. Also: if adding an authorization check turns N tests red, that N is your blast-radius measurement; record it.

---

## Atomicity and webhook scoping (2026-12-17)

**Original:**
> keep fixing bugs

**Improved:**
> Take the next three S1 findings that need no host and no decision from me: F5 (webhook resolves a subscription by GID alone, so a webhook for one app can mutate another's), F10 (the ledger rebuild deletes then re-inserts outside a transaction, on every sync), F11 (signup creates an org and its owner as two independent writes). TDD each, prove each test fails on the old code, one commit per finding, full suite before each, then review before merge.

**Result:**
- `b29b596` **F5** — the webhook test fails on the old code by cancelling *and churning* another app's subscription. These are the **first tests this service has ever had**.
- `5af0042` **F11** — `CreateWithOwner` does both inserts in one transaction. The old orphan state was particularly nasty: migration 000042's repair keys on a *missing membership row*, which is exactly what the orphan looks like, so it would create a second org for the same user.
- `a9ad62a` **F10** — `ReplaceForApp` owns the transaction. Also shared the upsert SQL and its argument list between `Upsert` and `ReplaceForApp`, because ADR-048 already had to correct the `ON CONFLICT` target on one of them and two copies are two chances to get it wrong again.
- Adding two interface methods broke **eight mocks across five packages** — a useful reminder that a repository interface is a public API.
- **Ten of twelve S1 findings now fixed.** The two left both need something I cannot supply: F3 a schema decision, F9 a host.

**Reusable pattern:** when fixing "these two writes should be one transaction", put the transaction in the repository as a single named operation (`ReplaceForApp`, `CreateWithOwner`) rather than threading a transaction handle up through the service. The service keeps one call and no knowledge of transactions, the domain layer keeps zero database dependencies, and the all-or-nothing contract becomes testable with a mock.

---

## Subscription identity (2026-12-20)

**Original:**
> use super powers and fix it and then review

**Improved:**
> Using the superpowers planning workflow, implement the agreed fix for F3 — re-key subscription identity from the Shopify subscription GID to the shop domain so the ledger rebuild stops destroying `subscription_events`. Write the design doc and the plan first, implement task by task with a failing test before each change, then put a fresh reviewer on the whole branch. Docs per the pre-commit checklist, including `docs/ER_current.puml`, which is already stale on the columns being changed.

**Result:**
- `b87fdc4` **F3** — migration 49 + re-keyed upsert + `ReplaceForApp` upsert-then-prune. ADR-054.
- `929122d` **F77** (new) — the rebuild's transaction sort was not total, so the same set of transactions produced a different base price depending on row order.
- Docs: ER diagram (3 stale facts, two predating this work), `DATABASE_SCHEMA.md` (its migration table had been stale since 000038 — 11 missing rows, now filled), ADR-054.
- **Two new findings raised, not fixed:** F75 (a rebuild resurrects a soft-deleted store) and F76 (`inferChargeType` defaults any unknown Shopify charge type to recurring revenue, which feeds MRR).

**Reusable pattern:** review the *plan*, not just the diff. The first proposal needed no migration, which made it attractive, and it was wrong in a way no amount of careful implementation would have fixed — it would have shipped green tests and a finding marked closed. Reviewing before any code existed cost one agent and saved the whole change. Corollary from the same session: a test that passes on its first run deserves suspicion. The determinism test reused one input slice that the sort mutates in place, so it could not have failed; permuting the input made it fail immediately.

---

## Tier 2 derivations (2026-12-20/21)

**Original:**
> can we generate for '1. Durability ... 6. The path from free to paid' then?

**Improved:**
> Reframe the six groups in `docs/MUST_FIX_FINDINGS.md` — the first must-have list, rejected for being a defect register — from "what is broken" into "what question does this answer", and write a derivation for each that earns one. Skip the two already covered. Plan first, then one document per task: a fresh agent writes, a *different* fresh agent verifies every `file:line` against the code, corrections land as dated notes in the steps, then commit. Findings go to the register as they are found, not buried in prose.

**Result:**
- Four documents, 75 steps, 33 findings (F78–F110), register 77 → 110. Two of the six groups needed only a cross-reference.
- **The most valuable single finding was a five-day-old regression in this project's own reliability work**: a panic recover added around the job processor replaced "loud crash that self-heals" with "quiet survival that wedges until the next deploy". The sibling commit reasons about exactly that trade-off one function away and never carries it across.
- Reviews found a real defect every time, on four for four.

**Reusable pattern:** a defect register and a comprehension map are different artefacts, and a defect register *converts* — ask of each entry "what mechanism does this live in?" and the groups become questions. But the conversion is not free: two of six were already answered elsewhere and would have been duplicated. Check coverage before writing. Second pattern, learned the hard way three times: **the controller must re-derive a number before relaying it to a writer.** All three corrections writers declined were specifics I passed through unchecked — a stale conclusion, a line number, a denominator that counted test files. The rule the method applies to writers applies to whoever is briefing them.

---

## Test-plan truthfulness (2026-12-21)

**Original:**
> do #2   …   go   …   carry on

**Improved:**
> `TEST_PLAN.md` marks 597 rows ✓ and the derivations have been citing them as evidence; two were found false last week. Sample the rest properly — seeded, recorded before the draw, no cherry-picking — and have each row audited against the code by an agent that must return `file:line` and read the test body rather than match its name. Then act on the result: relabel what is only true of the undeployed app, write the one test the audit proves is missing, and measure the backend half separately so the headline number is not dominated by an app nobody ships.

**Result:**
- Two rates, and the gap between them is the finding: **6/20 whole-file, 31/40 backend-only.** The first was mostly measuring the Bloc app. 327 rows relabelled; the backend ticks turn out to be reasonably honest, with the failures concentrated in one section (§11, the queue) rather than spread.
- **F112 closed**: the USAGE branch of revenue classification had never been executed by any test, because the fixture named the charge kind in a GID substring while production reads `__typename`. The production code was correct the whole time.
- **F114–F117** filed: seven rows describing deleted OAuth code, `ErrStatusConflict` tested by nothing, two rows documenting constants no test uses, four chat modules with no tests.

**Reusable pattern:** when a tracking file's credibility is in question, **sample it with a recorded seed before reading any of it, and publish the interval, not just the rate.** A 30% headline and a 78% headline came from the same file; which one you get depends entirely on whether you separate the strata first, and you cannot separate them honestly after you have seen the results. Second pattern, learned by getting it wrong here: **derive the strata from the file's structure, not from your sample.** My relabel missed six rows because its prefix list came from the audit sample — it confirmed five prefixes were right and never asked whether they were all of them, in a step whose only job was to make a bulk edit safe.


---

## Demo mode as a seeded app — Stage A (2026-12-21)

**Original:**
> demo mode introduced for merchant understand the app. right? … can we introduce demo mode as second store to the merchant … what about like now they visit settings and enable/diable demo mode … soure is shared or seed? … what about delete the fabrication. when enable on settings we re do the seed? … whats the plan now. show skeletn … yes write the full plan using super powers . then review the plan . then implement. unit test build with assert if possible

**Improved:**
> Demo mode currently means five code paths that invent numbers at read time, none of them gated, so invented revenue reaches paying customers as fact. Replace it with data: a demo app as an ordinary `apps` row flagged `is_demo`, owned by the developer's own partner account, holding real subscriptions/transactions/snapshots produced by the **production** ledger rebuild from a fixture whose dates are offsets from the seeding instant. The settings toggle seeds on enable (delete-then-reseed, so it is idempotent and never stale) and deletes on disable. Delete the server-side fabrication outright. Write the design, write the plan with superpowers, **have the plan reviewed before writing any code**, then implement task by task — each task's tests written first and watched fail, with the actual fabricated numbers captured from the red run as evidence the defects were real.

**Result:**
- Six commits. 42 transactions across 8 stores → rebuild `TotalMRRCents` 46483 — but the snapshot the dashboard actually reads stores `ActiveMRRCents` **34683** and `RevenueAtRiskCents` 11800, because MRR counts only SAFE stores while the rebuild total counts every ACTIVE one. Usage 2273 cents, and all four risk states, every number derived by the same rebuild a real app uses.
- **The review was worth more than the plan.** It found four Critical defects, and three of them would have shipped: a demo app with one snapshot instead of a series (so every trend line a single point, rendering as flat zeros once the fabrication was gone), a test asserting a `ClassifyRisk` the rebuild does not call, and an exclusion list of 7 where there were 11 — the three missing sites including two outright bugs (onboarding telling a developer who connected nothing that they were done, and a real email about fake stores).
- Three new findings, all from implementation rather than reading: F118 (two `ClassifyRisk` implementations, CLAUDE.md documents the unused one), F119 (`api_subscription_status.app_id` had no FK since migration 13), F120 (`TrackingEnabled` stops only `sync_service` — a real app with tracking off is still synced nightly and still emails).

**Reusable pattern:** **sequence the deletion of a fallback before the filter that is supposed to exclude something from it.** The exclusion test would have passed whether or not the exclusion worked, because the fabrication fired on `SubscriptionCount == 0` and the demo app would have been invented into the total either way. More generally: when a new guard and a dead fallback both touch the same number, remove the fallback first, or the guard's test is measuring the fallback. Second pattern: **a mock that silently lacks a cascade the schema provides will fail an honest assertion** — the right fix was to make the mock emulate `ON DELETE CASCADE`, not to drop the assertion, because the assertion documents what production depends on.


---

## Risk classification and sync orchestration (2026-12-21)

**Original:**
> keep fixing bugs … you decide … if the fix is wrog wjen will you follow up? … can you show me the skeleton of the fix

**Improved:**
> Work the open findings in the risk/sync area in order of what reaches a customer's numbers. For each: re-diagnose before fixing — establish which code path the real caller actually takes, and prove the test fails for the stated reason before writing the fix. When a fix turns out to be aimed at the wrong layer, withdraw it explicitly in the ADR with the evidence, rather than patching around it. Review every PR in this area before merging; the defect rate here is high enough that a green suite is not evidence.

**Result:**
- Four ADRs, two correcting the previous one. Shipped: `TrackingEnabled` everywhere, retry-safe migrations, `billingInterval` from Shopify (a single annual charge read **12× high**), one risk classifier with FROZEN at-least-one-cycle, and the nightly catch-up orchestrated rather than flat.
- Withdrawn: making the ledger rebuild status-aware. `AppSubscriptionSale` has no status field at all, so the rebuild can never know one — a fix that was dead code for every real app, documented as such rather than quietly dropped.
- Found by checking rather than assuming: the 12× MRR bug surfaced while verifying an unrelated claim against the Partner API schema; `billingInterval` was two lines above where the status field would have been.

**Reusable pattern:** **a guard is worth nothing until you have checked that the real caller takes the path it sits on** — and the check is reading the producer, not the consumer. Three fixes in this sequence were aimed at paths real data never reaches, and all three had tests that passed, because a test written alongside a guard constructs the same impossible input the guard assumes. Second pattern: **when a comment one file away explains why your approach cannot work, you will find it after you ship.** Read the neighbouring mechanism's comments before writing, not during review.

## Currency display — native / USD / INR (2026-12-25)

**Original:** "what about BCP 47 , Unicode CLDR" → "can we keep usd and inr alongside their own
currency, with an option to display either of 3 in dashboard according to preference"

**Improved:** Make every money figure state its currency honestly or admit it does not know,
then add an optional display preference (native / USD / INR) backed by rates synced daily into
our own append-only table, with conversion only at the HTTP boundary.

**What changed and why:**
1. The question was framed as i18n standards; the actual defect was that the product fabricated
   a currency in 13 places and stored money with no unit at all. BCP 47 and ISO 4217 turned out
   to be the useful distinction — locale says HOW to write it, the currency code says WHAT it
   is — but the work was correctness, not formatting.
2. **Three adversarial reviews preceded any code**, each of which overturned the previous
   proposal. The first found my plan was ~60% already built; the second found the stored-amount
   design would not reach the surfaces that matter; the third found the measurement I intended
   to gate the work on could only ever return one answer. See
   `docs/superpowers/plans/2026-12-25-currency-display.md` and its WITHDRAWN predecessor.
3. Executed subagent-driven: six pieces, each with an independent review and fix rounds, then a
   whole-branch review that blocked the merge and one fix wave.

**Reusable pattern:** when a question arrives framed as a standards question, check what the
code actually does with the concept first. The standards were real and the framing was wrong —
the product was not failing to internationalise, it was failing to record a unit.

## Multi-instance phase 1, Task 10 — stale docs and the mutual-exclusion derivation (2026-12-25)

**Original (task brief, condensed):** correct six stale claims (Partner API rate limit,
ledger-rebuild atomicity) with dated correction lines, update the sync-pipeline and
webhook-ingress derivations this plan falsified, then write
`docs/derivations/mutual-exclusion.md` deriving the lock/heartbeat/sweep chain, reviewed by a
fresh reader before committing.

**Improved:** same scope, with the citation diff run after every derivation edit and every ADD
individually verified `file:line` against the current code rather than against the brief's own
line numbers, which had drifted.

**Result, round 1:** six claims corrected (one deviation from the brief's own table — the
second "rebuild not atomic" doc was `docs/designs/06-sync-pipeline.md:55`, not
`docs/derivations/sync-pipeline.md:194`, which turned out to be unrelated lock-steal text).
Three sync-pipeline steps (⑰⑲⑳) and one webhook-ingress step (④) corrected with dated lines.
Wrote `mutual-exclusion.md`, a 7-step chain, citations later confirmed 100% accurate by the
fresh-reader review — but the review found the chain's real failure anyway: it verified
`processJob` was exclusive and concluded *rebuilding* was exclusive, without enumerating the
resource's other writers. Three defects followed from that one framing error: an entire
unlocked HTTP rebuild route (`POST /sync/{appID}` → `SyncService`, no lock manager at all), a
steal path that fails open on an error the sweep fails closed on, and the same job-grain
mismatch already parked for the sweep, present and unnamed at the steal too.

**Result, round 2:** renumbered the chain to add the instance-unique-worker-id step the first
draft had skipped, folded all nine review findings in as dated corrections, rewrote the
centrepiece to lead with the unlocked route rather than a confident "clean no", and repurposed
(rather than cut) "the reusable core" section to carry the shared-oracle/opposite-error-policy
lesson the review found. Citation diff re-run: zero references lost across either round.

**Result, round 3 (the fix reviewed again):** a second pass over the round-2 fix confirmed
eight of nine findings landed correctly and D3 landed "at full strength" — but found four
residues, every one an artefact of the FIX, not of the original defects: the round-2 edit had
deleted three true statements along with the false ones they sat beside (the steal's own Lua
script genuinely is atomic against a second steal; only the liveness check in front of it is
not), credited `⑦ ReleaseLockIfNoHeartbeat` with an ownership check it does not perform while
never naming the actual owner-compare release (`ReleaseLockIfOwner`) at all, and cited
`releaseIfDead` at the wrong function (`recovery.go:319-322`, which is a different function's
own pre-check — the exact class of defect round 1 found, reproduced by round 2's own fix). All
four corrected, plus the same wrong citation found and fixed in `verification.md` and
`TEST_PLAN.md`, which had copied it.

**Reusable pattern:** a derivation that proves one call site is exclusive has proved nothing
about the resource unless every other path to that resource is also enumerated and checked —
"guard the scheduler, forget the identical HTTP route" is exactly the shape this plan's own
`SyncScheduler.Start` refusal should have generalized from and did not. Second pattern, from
round 3: deleting a false claim is not free — if it sat next to a true one, the fix has to
replace both with a narrower true statement, not with silence. Silence reads as "nothing to
say here," which is itself a claim, and it was wrong twice in one round (the steal's atomicity,
and the chain's foundational step having no stated removal consequence).

## PR #183 doc wave — re-verifying citations after an 11-commit fix wave (2026-12-25)

**Original:** fix `mutual-exclusion.md`'s self-contradiction (it asserted `HasHeartbeat`'s
discarded error both as a live defect and, elsewhere, as "separately fixed"), fix the
unconditional-wiring claim at `main.go:328`/`:331-337` (no such `if !cfg.Queue.Enabled` block
exists there), re-verify every other citation the fix wave's 11 commits had moved, narrow two
"effective rate limit is 3" overclaims to "defaults to 3" (`SHOPIFY_RATE_LIMIT_RPS` can
override it), check `DECISIONS.md` ADR-068–074 the same way, and log the `/review-pr` sweep
that found all of this plus the two coordinator lessons it surfaced.

**Improved:** same scope, treating every pre-existing `file:line` in the touched documents as
unverified rather than trusting the brief's own corrected numbers, since the brief itself
warned they had moved again; re-read each cited line's surrounding function to confirm it is
the construct the sentence is actually about, not merely that the line resolves.

**Result.** `scripts/verify-citations.sh docs/derivations/mutual-exclusion.md` went from 26
`ok`/9 `SUSPECT`/0 `MISSING` to 44 `ok`/13 `SUSPECT`/0 `MISSING` (more total citations, because
corrections cite both the old and new line for the record, per this document's own practice).
Every remaining `SUSPECT` lands on a comment cited deliberately (an explanatory comment, a
doc-comment-plus-function range, or a historical "here is what the old wrong citation said").
Substantive findings beyond line drift:

- `HasHeartbeat`'s fail-open error (D1) is genuinely fixed, commit `9fee5bd`
  ("do not steal a sync lock when HasHeartbeat errors") — the two contradictory sections were
  resolved by marking the "still live" framing as a dated, superseded snapshot rather than
  rewriting it away.
- `ReleaseLockIfNoHeartbeat` was renamed `ReleaseLockIfJobDead` (commit `7d0aa7c`) **and**
  gained an ownership check it did not have before — it now compares the examined job's
  `workerID` against the lock's holder before deleting. This closes the sweep's half of the
  job-grain-vs-lock-grain mismatch that `⑦`'s Detail section and `future.md` had recorded as
  "parked, needs a key redesign." No key redesign was needed; `entity.SyncJob.WorkerID` already
  existed. The steal's half of the same mismatch (D2, `⑤`) is untouched and is now the sole
  surviving instance, not the worse of two — every place that said "⑤ is worse than ⑦" needed
  rewording to "⑤ is now the only one."
- The `main.go:328`/`:331-337` claim was wrong in substance, not just line number: there is no
  `if !cfg.Queue.Enabled` block at the `NewSyncHandler` call site. `cfg.Queue.Enabled` is passed
  IN as the required `handler.QueueOwnsSync` constructor argument (commit `3151158`), and the
  refusal happens at request time inside the handler (`refuseIfQueueOwnsSync`), not at
  construction time. The same substance error was present, independently, in `DECISIONS.md`
  ADR-073 and fixed there too.
- `DECISIONS.md` ADR-073's addendum describing an AST guard (`TestSyncHandlerIsWiredWithQueueEnabled`)
  checking for a `.WithQueueEnabled(...)` call was stale: that setter no longer exists (commit
  `3151158` made `QueueOwnsSync` a required constructor argument), and the guard test itself was
  retired — its own updated comment says why ("a guard that only approximates a compiler check
  is worth deleting once the compiler can do it").
- Two "effective rate limit is 3" claims (`03-shopify-partner-integration.md:153`,
  `05-transaction-sync-engine.md:83`) overclaimed: `SHOPIFY_RATE_LIMIT_RPS` (`config.go:297`)
  can override the `3.0` default. Both narrowed to "defaults to 3."
- `/review-pr` sweep on the fix wave's diff found 4 Critical + 10 Important findings — not 5
  Critical, correcting this doc wave's own brief, which overcounted; see
  `.superpowers/sdd/2026-12-25-multi-instance-phase1/pr-review-fix-report.md` for the
  commit-by-finding table. Two coordinator-level lessons from that sweep are worth recording
  as reusable lessons rather than one-off bugs: (a) a citation guard that
  checks presence (`MISSING`) instead of accuracy (`SUSPECT`, wrong-construct) passed two full
  review rounds while a dozen citations were resolving to the wrong function — "it resolves" is
  not "it's right"; (b) a text-slice deletion meant to remove one obsolete test function instead
  matched and removed three, and nothing caught it, because deleting a test never fails a
  build or a suite — the absence is silent by construction.

**Not touched, found but out of scope for this wave:** `verification.md`, `TEST_PLAN.md` and
`future.md` still carry some of the same now-superseded citations and claims (`demo_service.go:144`,
`main.go:328`, `ReleaseLockIfNoHeartbeat`, `recovery.go:319-322`/`:372-391`) that this wave fixed
in `mutual-exclusion.md` and `DECISIONS.md`. Flagged for a follow-up pass rather than fixed here,
to keep this wave's diff reviewable.

## Task 6: Migrations as a one-shot job (multi-instance phase 2) — 2026-12-26

**Original prompt (coordinator-dispatched, abbreviated):** implement Task 6 of the
multi-instance plan per `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-6-brief.md`
— a compose guard discovering app services by property, a `migrate` one-shot service, a
`--migrate-only` flag, a pre-`Up()` lock-wait log line, mutation testing, plus a rider fixing
`TestRequireSchedulerOwnsSync`'s role table to iterate `allRoles()`.

**Improved/executed as:** same scope, with one explicit judgment call surfaced rather than
guessed silently — `run()`'s own `migrator.Up()` call stays, because
`TestMigrationFailureAbortsBootRatherThanWarning` (an existing AST guard) assumes exactly one
call to it inside `run()`; the `--migrate-only` path was built as a separate function
(`migrate_only.go`) called from `run()` instead of inlining a second `Up()` call there. See
`task-6-report.md` and `IMPLEMENTATION_LOG.md` for the full rationale.

## Task 7: Compose for N, and the connection budget (multi-instance phase 2) — 2026-12-26

**Original prompt (coordinator-dispatched, abbreviated):** implement Task 7 of the
multi-instance plan per `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-7-brief.md`
— a `container_name`-free guard, configurable `DB_MAX_CONNS`/`DB_MIN_CONNS` with a stated
connection-budget arithmetic, and mutation testing.

**Improved/executed as:** the brief's own steps are unsatisfiable without `worker`/
`scheduler` compose services (no task in the plan adds them), so this task also added both,
plus the two carried-forward hard requirements the brief's context section named explicitly:
`QUEUE_OWNS_SYNC: "true"` on every role service (guarded, not just scheduler's own boot-time
refusal) and the `postgres`/`redis` service-key rename to `ledgerguard-db`/`ledgerguard-redis`
(not just dropping `container_name`) to avoid colliding with checkoutmate's identically-named
services on the shared network. See `task-7-report.md`, `IMPLEMENTATION_LOG.md` and
`verification.md` for the full rationale and mutation results.

## Task 5: `sent_notifications` dedupe (multi-instance phase 2) — 2026-12-26

**Original prompt (coordinator-dispatched, abbreviated):** implement Task 5 of the
multi-instance plan per `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-5-brief.md`
— a `sent_notifications` table keyed `(user_id, app_id, sent_date, hour, kind)`, hour-grained
because `RunForHour(hour)` is the scheduler's own unit of work; `ClaimSend` with an
`ON CONFLICT ... DO NOTHING` SQL-shape guard (no DB harness in this package); a behavioural
dedupe test over a fake asserting on send COUNT, not the fake's own claim bookkeeping;
claim-before-send wired into `notification_service.go`, releasing the claim only on a total
send failure; `?force=true` on the admin re-send trigger bypassing the claim, with the audit
record distinguishing a forced re-send; a registered retention pruner (phase 1 Task 11's
discover-every-table guard requires one); `ExpectedSchemaVersion` bumped to 62 in the same
commit; and mutation testing on all three load-bearing invariants (claim always true, claim
moved after send, `ON CONFLICT` clause deleted).

**Improved/executed as:** the brief's required interface
(`ClaimSend(ctx, userID, appID, sentDate, hour, kind) (claimed bool, err error)`) doesn't carry
enough information for `NotificationService.SendDailySummary` to call it — that method had no
`hour` or `force` parameter before this task — so `SendDailySummary`'s signature grew both,
threaded through `dailySummarySender` (scheduler interface), `sendDailySummaryToUser`,
`RunForHour`, the admin trigger's Redis payload (`force` via a new `boolParam` helper, mirroring
`intParam`), and the HTTP handler's `?force=true` query param. `pushToTokens` also grew a
`(sent int, err error)` return (previously `error` only) because "total failure" — the
condition that must gate `ReleaseSend` — is only decidable from knowing how many pushes actually
succeeded, not just whether the call returned an error; its only other caller
(`SendCriticalAlert`) ignores the new count, unchanged behaviour there. A fifth test
(`TestNotificationService_SendDailySummary_KeepsClaimOnPartialFailure`, one token failing via
the existing mock's `errForToken`, one succeeding) was added beyond the brief's three required
mutations, to pin the OTHER half of the release decision — that a genuine partial success must
never trigger a release, or a retry would duplicate the channel that already got through. See
`task-5-report.md`, `IMPLEMENTATION_LOG.md`, `DATABASE_SCHEMA.md`, `docs/ER_current.puml`,
`TEST_PLAN.md` §29 and `verification.md` for the full rationale and mutation results.

## 2026-12-26: Two review findings on d846b73's dedupe fix (panic containment + lastCheckedHour retry)

**Original prompt:** Fix two review findings in the LedgerGuard Go backend notification
service/scheduler. Finding 1: a panic mid-send strands the sent_notifications claim
permanently and the scheduler's existing recover is per-tick, not per-user, so one panicking
user also costs every remaining user in that hour's batch. Finding 2: lastCheckedHour is
assigned before the send loop runs, so a batch aborted part-way is never retried by that
process. Scope limited to notification_service.go and notification_scheduler.go plus tests;
do not touch deploy/cohost/docker-compose.cohost.yml or deploy_guard_test.go.

**Improved prompt:** For Finding 1, add a per-user `defer`/`recover` around `SendDailySummary`
that releases the claim only if this call held one, logs the recovered panic at Error with the
user/app/hour, returns a non-nil error, and never lets the release call itself panic the
handler again — placed in the service (not the scheduler's loop) because the claim lifecycle
is owned there. For Finding 2, move `lastCheckedHour = currentHour` in `checkAndSend` from
before the send loop to after it completes, auditing every early-return path (query error,
zero users, lease-lost mid-loop) so each leaves the marker in the state that intends a retry
or doesn't. Prove both fixes with mutation testing (remove the recover; keep the recover but
skip the release; move the assignment back) and keep the existing dedupe/partial-failure tests
green as negative controls, asserting only on real recorded deliveries, never a fake's own
call counters.

See `task-5-fix1-report.md`, `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, and `verification.md`
for the full rationale, the exact mutation failure messages, and the final test count (1658
passing subtests, up from 1653 at BASE).

## Task 8: Metrics (2026-12-26)

**Original prompt:** Implement Task 8 of the multi-instance phase 2/3 plan — three Prometheus
instruments (rate-limit wait time, full-sync duration per app, queue depth) and a protected
`/metrics` endpoint, per `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-8-brief.md`.

**Improved prompt:** Decide revive-vs-replace for `internal/infrastructure/observability`
(zero importers) and delete whichever package is not kept, so exactly one metrics package
exists. Instrument `tokenBucket.wait` in `shopify_partner_client.go` with a counter of time
actually spent blocked (not call volume), labeled by `partner_org_id`, named so phase 3 Task
10's Redis-backed limiter swap can keep incrementing the same series. Instrument
`FullSyncProcessor.Process` with a duration histogram labeled by `app_id` and
success/failure. Add a live-at-scrape-time queue-depth collector reading redis `LLen`,
labeled by queue. Expose `/metrics` only behind the existing internal-key middleware, proven
with a test against the real router + real middleware (not the handler called directly), and
prove separately that the `worker`/`scheduler` role's health-only router never serves it.
Mutate three things — stop incrementing the limiter counter, drop the auth middleware, mount
`/metrics` on the non-api-role router — confirm each breaks its target test with the exact
message, revert all three, and keep `go build/vet/test -count=1` green throughout. stdlib
assertions only, `testutil`/`client_model` exempted as already-present-dependency
subpackages. Update `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md`.

See `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-8-report.md` for the full
report, exact mutation failure messages, and final test count (1671 passing subtests, up
from 1658 at BASE `ba63673`).

## Task 9: Phase-2 documentation (2026-12-26)

**Original prompt:** Implement Task 9 of the multi-instance phase 2/3 plan — the
documentation task for phase 2 — per
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-9-brief.md`: update
`docs/C4_current.puml` (one container becomes four), `docs/SEQUENCE_current.puml` (the
leased scheduler and the async admin trigger), write `docs/derivations/process-topology.md`
via the `derivations` skill, add three ADRs (`Queue.Enabled` split, the scheduler's
independent renewal timer, `/metrics` placement), and run the diagram audit per CLAUDE.md
§2. Every claim must be checked against the code in this commit, not against the plan or
earlier docs.

**Improved prompt:** Read `git log main..HEAD` and the actual diffs rather than trusting the
brief's summary of what phase 2 built. For the derivation, verify the brief's central claim —
that a queue consumer is made safe at N *after the fact* because `BRPOP` arbitrates, while a
scheduler is a producer that nothing downstream can arbitrate — against
`internal/infrastructure/queue/queue.go` and `internal/application/scheduler/lease.go` before
writing a single step, and cite every `ADD` `file:line`, then run
`scripts/verify-citations.sh` and fix every citation it does not mark `ok`. Before writing the
three ADRs, grep `DECISIONS.md` for whether any of the three decisions already has one — do
not assume the brief's numbering reflects what exists. Render both diagrams with `plantuml`
(not just read them) to prove the edits still parse. Scope the diagram audit to the parts that
concern the topology change (process boundaries, the admin-trigger and scheduler sequences)
and say explicitly, in the report, which parts of `docs/prompts/diagram-audit-prompt.md`'s
full scope (frontend-flutter diagrams, Postman collection, full cross-diagram consistency
pass) were left untouched and why, rather than silently narrowing scope. If anything in the
code contradicts a claim the brief or an existing doc makes, say so loudly rather than writing
the claim anyway.

See `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-9-report.md` for the full
report: what changed in each diagram, the derivation's citation-verification output, the two
ADRs written and the one found to already exist (ADR-076), the diagram-audit scope decision,
and the `FullSyncDuration`-is-empty-on-api finding recorded in `future.md` while writing
ADR-078.

## 2026-12-26 — Task 10: Redis Partner API rate limiter (multi-instance phase 2/3)

**Original prompt (orchestrator-dispatched, abbreviated):** Implement Task 10 from
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-10-brief.md` — move the Shopify
Partner API rate limiter behind a `PartnerRateLimiter` interface with a Redis-backed
fleet-wide implementation, keeping the existing in-process one for no-Redis deployments.
Eight open decisions, each to be made explicitly and recorded in an ADR. Required mutations:
fail-open, per-instance bucket, dropped 429 penalty.

**Improved prompt:** Add `internal/infrastructure/external/partner_rate_limiter.go` defining
`PartnerRateLimiter` (`Wait`) and `RateLimitPenalizer` (`Penalize`), with `RedisRateLimiter`
(atomic Lua token bucket keyed by org, using Redis's own clock) and a
`legacyInProcessLimiter` adapter over the pre-existing map/`tokenBucket`. Wire
`shopify_partner_client.go`'s `executeWithRetry` to one call site via a new
`WithPartnerRateLimiter` option, with the 429 branch calling `Penalize` through a
`RateLimitPenalizer` type assertion. Wire `main.go` to install the Redis limiter whenever
`redisClient != nil`, passing the SAME `RateLimitWaitSeconds` CounterVec the in-process path
already used, so the metric stays continuous. Take the brief's stated default for each of
the eight decisions unless the code says otherwise; record all eight in ADR-079
(`DECISIONS.md`). Write `miniredis`-backed tests proving the shared budget (two
`*redis.Client` connections to one `miniredis`), fail-closed behavior, the fleet-wide 429
penalty, and the empty-org / 429 wiring at `executeWithRetry`. Run and revert three
mutations against named tests, with verbatim failure messages. Update `TEST_PLAN.md`,
`IMPLEMENTATION_LOG.md`, `verification.md` per the pre-commit checklist.

See `DECISIONS.md` ADR-079, `TEST_PLAN.md` "Task 10", and
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-10-report.md` for the full report.

## 2026-12-26 — Task 11: Re-derive `childWaitTimeout` for the fleet-wide rate limiter (multi-instance phase 2/3)

**Original prompt (orchestrator-dispatched, abbreviated):** Implement Task 11 from
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-11-brief.md` — task 10's
fleet-wide Partner API rate limiter invalidated `childWaitTimeout`'s per-process
assumption; re-derive it, decide whether it should still equal `lockTTL`, and fix
`RateLimitRPS <= 0`'s divide-by-zero as a rider in the same commit.

**Improved prompt:** Read `partner_rate_limiter.go`'s Lua and config inputs to understand
what `RateLimitRPS` and burst actually mean (derive from the code, not the brief's
`instances x workers x apps-per-org / rate` sketch literally — that formula double-counts
if `apps-per-org` exceeds the worker pool's own concurrency ceiling). Write a behavioral
test (`full_sync_timeout_test.go`) that exercises real `waitForChildren` abandonment by
reading the actual `childWaitTimeout` constant and scaling it (and a fixed realistic
contention duration) through one ratio, so mutating the constant back to its old value
changes the test's verdict without touching the test. Re-derive `childWaitTimeout` with the
arithmetic AND its failure modes in the comment. Decide `childWaitTimeout` vs `lockTTL`
explicitly (they are decoupled: different questions, and `lockTTL`'s crash-recovery role is
already independent of job duration via the heartbeat/lock-extension loop) and record it in
ADR-080 (next number after ADR-079 — checked `DECISIONS.md` first, per the standing
instruction not to repeat task 10's ADR-number collision). Refuse `RateLimitRPS <= 0` in
`config.Load`, covering the YAML-file path the existing env-var guard does not reach. Run
and revert three mutations against named tests, verbatim. Update `TEST_PLAN.md`,
`IMPLEMENTATION_LOG.md`, `verification.md` per the pre-commit checklist.

See `DECISIONS.md` ADR-080, `TEST_PLAN.md` "Task 11", and
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-11-report.md` for the full report.

## 2026-12-26 — Task 12: nginx sees more than one instance (multi-instance phase 2/3)

**Original prompt (orchestrator-dispatched, abbreviated):** Implement Task 12 from
`task-12-brief.md`. `deploy/cohost/nginx-ledgerguard.conf` is checkoutmate's production
ingress on the shared VPS; write and commit the fix for review but do not apply it — no
SSH, no `docker exec`, no `nginx -t`/`nginx -s reload` against anything real. `:31`'s bare
`proxy_pass http://ledgerguard-api:8080;` is resolved once at config load and cached
forever, so Docker's DNS round-robin across scaled replicas is never seen. Add `resolver
127.0.0.11 valid=10s;` and a variable `proxy_pass`, verify the URI-handling trap
(`$request_uri` vs `$uri`) against documented nginx behavior before writing it, and extend
`deploy_guard_test.go` to discover `proxy_pass` directives and assert a resolver exists and
no target is a bare literal. Note the open-source `health_check` limitation in `future.md`.
Report full diff, URI analysis, mutations, and what could/could not be validated locally.

**Improved prompt:** Same scope, made explicit: (1) treat "unapplied" as a hard constraint,
not a reminder — state it plainly in every doc touched, and give the operator the exact
apply commands; (2) attempt local `nginx -t` validation against a throwaway prefix only if
an `nginx` binary happens to exist on this machine, and say plainly if it does not rather
than skipping the question; (3) the guard must discover `proxy_pass` lines via regex rather
than checking the known `:31`, and must not self-match this file's own prose describing the
bare-literal example (strip `#` comment lines before scanning); (4) run both required
mutations, capture the exact subtest name and verbatim failure message for each, and revert
before confirming `git status --porcelain` clean; (5) update
`IMPLEMENTATION_LOG.md`/`verification.md`/`prompts.md`/`future.md`/`deploy/cohost/README.md`
with the apply procedure and post-reload checks, since the operator needs those, not just a
commit.

See `IMPLEMENTATION_LOG.md` "Task 12", `verification.md` "Task 12", and
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-12-report.md` for the full report.

## 2026-12-26 — Task 12 (fix1): three review findings on the nginx multi-instance fix

**Original prompt (orchestrator-dispatched, abbreviated):** Fix three review findings on
`d06666a`'s nginx change. (1) The guard only checked for a `$` in `proxy_pass`;
`http://$lg_api:8080;` (variable, no `$request_uri`) passes and is the exact defect the
conf warns about — tighten the guard, run four mutations verbatim. (2) The collision check
against checkoutmate's real config was never possible (that file isn't in this repo) and
the report implied it was done — state the limitation in the conf and README, and turn it
into an operator pre-check with pasteable commands; correct `task-12-report.md` if
reachable. (3) Document the new config-load-failure → request-time-502 trade next to
`valid=10s` and in `future.md`, framed as a net improvement over the old silent-stale-IP
behavior, not a standalone cost. Safety: nothing SSHed, no real nginx touched.

**Improved prompt:** Same scope, made explicit: (1) decide and state which URI-preserving
construct is required (`$request_uri`, exact substring, not just "a URI-shaped suffix") and
why `$uri` doesn't qualify; run mutations with `-count=1` since the guard reads an external
file at runtime that Go's test cache doesn't treat as an input, and say so if a stale cached
result appears; (2) write the three `grep` pre-check commands against the actual field
names (`resolver`, `$lg_api`, `server_name api.ledgerspear.com`) with what each hit means
and what to do, not just "check for collisions"; (3) keep the failure-mode documentation
comparative (old vs. new), not a one-sided list of new risks, since the old form was worse.

See `IMPLEMENTATION_LOG.md` "Task 12 (fix1)", `verification.md` "Task 12 (fix1)", and
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-12-fix1-report.md` for the full
report.

## 2026-12-26 — Task 13: Scale, and read the numbers (multi-instance phase 2/3, final task of phase 3)

**Original prompt (orchestrator-dispatched, abbreviated):** Implement Task 13 from
`task-13-brief.md`. Steps 1-3 (raise `worker` to 2, watch one night, raise `api` to 2,
confirm nginx distributes) require a running fleet on the operator's shared VPS — no SSH,
no `docker compose`, no `docker exec`, no touching a container. Deliver (A) step 4's
documentation — `docs/derivations/rate-limit-budget.md` (CONSUMER line must name
`childWaitTimeout`), `C4_current.puml`, the ADRs from Task 10's eight decisions (check
DECISIONS.md first — if ADR-079 already records them, say so rather than duplicating), and
the per-phase doc checklist — and (B) a runbook for steps 1-3 so the measurement has a
written procedure and a place for its numbers. Every behavioral claim must cite a file:line
read in this commit; state the step-2 prediction (shared budget binding → wall-clock flat,
wait time up) as a prediction, not a reinterpreted-after-the-fact success.

**Improved prompt:** Same scope, made explicit: (1) read `docs/derivations/process-topology.md`
first since it is the declared closest neighbour and must not be duplicated or contradicted —
confirmed it says nothing about rate limiting, so no overlap; (2) verify ADR-079 against
DECISIONS.md's own eight-row decision table before concluding "no new ADR needed", rather
than trusting the brief's framing; (3) run `scripts/verify-citations.sh` on the new
derivation and read every line of its output, including the SUSPECT ones, by eye against
the actual source rather than treating `ok` as sufficient; (4) decide runbook placement
(new `docs/runbooks/` file vs. inlining into `deploy/cohost/README.md`) and state the reason
in both the report and the file itself; (5) confirm `go build ./... && go vet ./... && go
test ./... -count=1` still green and report the passing-subtest count against BASE's 1695,
since no Go code is expected to change in this task.

See `IMPLEMENTATION_LOG.md` "Task 13", `verification.md` "Task 13", `TEST_PLAN.md` "Task 13",
and `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-13-report.md` for the full
report.

## Task 12 fix 2 (2026-12-26)

**Original prompt (from caller agent):** Fix three review findings against Task 12's
multi-instance nginx work: (1) the §4d operator pre-check cries wolf from its second use
because LedgerGuard's own prior append is indistinguishable from a real checkoutmate
collision; (2) `TestNginxConfHasResolverForDynamicProxyPass`'s `$request_uri` check is a
substring match that accepts `$request_uri/extra`; (3) the stale-cache claim about
`go test` serving a cached PASS for `loadNginxConf`/`loadComposeFiles` after the conf
changes was documented but never verified — verify it, and if true, defend at the
invocation level (Makefile/CI), not with an in-test checksum. Safety constraint: never
touch anything running (no SSH, no `docker exec`/`compose`/`nginx -t|-s reload` against
real infra); the nginx change stays deliberately unapplied.

**Executed as:** delimited the re-appendable `listen 443 ssl` block in
`nginx-ledgerguard.conf` with `# BEGIN ledgerguard`/`# END ledgerguard` markers; split
README §4d into separate first-install and re-append (strip-marked-range-then-grep)
procedures, each stating what a clean grep result does and does not prove; added
`TestNginxConfHasPairedLedgerguardMarkers` to guard the markers' presence/pairing;
changed the `$request_uri` check from `strings.Contains` to `strings.HasSuffix` with a doc
comment scoping the `$uri$is_args$args` rejection to this file; reproduced the stale-cache
claim by hand (broke the conf, ran bare `go test`, got a cached PASS; `-count=1` correctly
failed) and fixed it by adding `-count=1` to the Makefile `test` target and both GitHub
Actions workflows, plus a doc comment on the test file for manual runs. All mutations run
and reverted, `git status --porcelain` clean throughout.

See `IMPLEMENTATION_LOG.md` "Task 12 fix 2", `verification.md` "Task 12 fix 2", and
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-12-fix2-report.md` for the full
report.

## Task 12 fix 3 (2026-12-26)

**Original prompt (from caller agent):** Fix one Critical and one Important finding
against Task 12's multi-instance nginx work: (Critical) the §4d re-append pre-check only
guards this repo's template, never the live checkoutmate file the `sed` range-delete
actually strips, and on BSD sed an unbalanced live file (`BEGIN`, a real checkoutmate
line, `BEGIN`, `END`) makes the strip silently swallow the real line with no error, which
the subsequent `cp` commits to checkoutmate's production config; (Important) which §4d
branch to run (first-install vs. re-append) is operator memory, not a check. Fix: one
preflight that counts live-file markers and dispatches FIRST INSTALL / RE-APPEND / STOP,
counting BEGIN and END separately so equal-but-wrong (e.g. 2/2) still stops; a backup step
before any live-file mutation; a post-strip sanity check comparing removed lines against
the expected block size; keep README §4d and the scaling runbook consistent. Verify by
building local fixtures (not in the repo) for the five described marker shapes, running
the preflight against each, and reproducing the old unguarded sed's data loss on the
unbalanced case. Safety constraint: no SSH, no docker, nothing touching real infra; the
live checkoutmate file is not in this repo and cannot be read from here.

**Executed as:** added a single pasteable preflight shell snippet to
`deploy/cohost/README.md` §4d — counts `# BEGIN ledgerguard`/`# END ledgerguard` in the
live file, verdicts FIRST INSTALL (0/0) / RE-APPEND (exactly one BEGIN strictly before
exactly one END) / STOP (anything else), with the STOP branch explaining why 2/2 still
stops and what running the strip in that state can silently delete. Added a backup
(`cp nginx.conf nginx.conf.bak-$(date +%s)`, with restore command) before both the 4a
append and the re-append `cp`. Added a post-strip sanity check (removed-lines vs.
expected-block-size, derived from `nginx-ledgerguard.conf`'s own marked range) before the
re-append `cp`, as a second line of defense independent of the preflight gate.
`docs/runbooks/scale-worker-and-api.md` Step 3 updated to point at the preflight and the
new backup/sanity steps instead of asserting the branch outright. Verified by building
five local fixtures (no markers; one clean pair; `BEGIN`/real-line/`BEGIN`/`END`; two
complete pairs; `END` before `BEGIN`) in a scratch dir, running the committed preflight
verbatim against each (FIRST INSTALL / RE-APPEND / STOP / STOP / STOP, matching
expectations), and running the OLD unguarded sed on the unbalanced case to show the real
checkoutmate line disappearing silently (exit 0, no output) — the evidence the Critical
fix is aimed at. Fixtures deleted after use; nothing touched outside this repo.
`TestNginxConfHasPairedLedgerguardMarkers` (existing) already covers the template's own
marker pairing — no duplicate test added, and no test added that pretends to check the
live file.

See `IMPLEMENTATION_LOG.md` "Task 12 fix 3", `verification.md` "Task 12 fix 3", and
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-12-fix3-report.md` for the full
report.

## Final fix wave for the multi-instance phase 2 whole-branch review (2026-12-26)

**Original prompt (abridged):** apply the final fix wave from a whole-branch review of
`feat/multi-instance-phase2` — four independent findings: C1 (Critical, undocumented and
failing cutover from the pre-rename compose service keys), I2 (Important, a false "no
more racing migrator.Up() at boot" claim plus the silent lock-wait behind it), I3
(Important, record the widened Redis fail-closed blast radius — no behaviour change), I4
(Important, an asymmetric boot guard: ROLE=scheduler is refused without
QUEUE_OWNS_SYNC, ROLE=api is not, and crash-loops with no diagnostic). Plus M6 noted to
`future.md`. Required: stdlib-only mutations with verbatim revert evidence for three
specific changes, `go build/vet/test` green with the 1696-at-BASE count reported, no
attribution trailers, full report to a named path in `.superpowers/sdd/...`.

**Executed as:** C1 — added a one-time "Cutover from the pre-rename stack" section to
`deploy/cohost/README.md` before the normal deploy steps, with the conflict mechanism,
correct `down --remove-orphans`/`up -d --build` sequence, before/after volume and
container checks, and a data-survives paragraph backed by three facts verified against
the compose file (unchanged volume keys, directory-derived project name, no top-level
`name:`), plus the `COMPOSE_PROJECT_NAME` caveat. I2 — corrected the false claim in
`docker-compose.cohost.yml`/`README.md` §3, moved the pre-`Up()` "waiting for migration
lock" log line into the normal boot path in `cmd/server/main.go`, added an AST guard
test (`TestNormalBootLogsBeforeMigratorUp`) and a caveat to the scaling runbook. I3 —
amended ADR-079's consequences and `future.md`, no code change. I4 — extended
`requireSchedulerOwnsSync` in `cmd/server/roles.go` with a `role == RoleAPI` case,
extended its test table, added a separately-labelled regression test for `ROLE=all`.
Ran and reverted three mutations (remove the I4 guard; re-key it onto `ServesHTTP()`,
which also catches `RoleAll`; remove the I2 log line), each failing its corresponding
test with the recorded message, `git status --porcelain` clean before and after each.
`go build ./... && go vet ./... && go test ./... -count=1` green: 1698 `--- PASS` lines
(1696 at BASE + 2 new tests). Logged to `DECISIONS.md` (ADR-081 + amended ADR-079),
`IMPLEMENTATION_LOG.md`, `verification.md`, `future.md` (I3 note + M6).

Full report: `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/final-fix-report.md`.

---

**Original prompt (2026-12-27):** closing the last three findings on
`feat/multi-instance-phase2` (BASE `faa7543`) — Finding 1 (Important): `ROLE=worker` has
the same silent-boot hole the boot guard just closed for `scheduler`/`api`, since
`QUEUE_RUNS_WORKERS` is not covered and the worker-useless condition is not simply
"OwnsSync false"; extend the guard, keep literal-role keying per its own comment, rename
the function if cleanly doable across call sites. Finding 2 (Minor): the same
"waiting for migration lock..." log string is duplicated verbatim in `main.go` and
`migrate_only.go`, and the AST guard checks only one copy. Finding 3 (Minor): the cutover
section in `deploy/cohost/README.md` ends at `up -d --build` with no disk-hygiene prune,
unlike the later Redeploy section, and should carry the `docker system prune -af`
prohibition with it. Constraints: `go build/vet/test` green from `backend/`, stdlib-only
assertions, no attribution trailers, `fix:`-prefixed commit, docs updated per the
pre-commit checklist, mutation evidence verbatim, full report to a named path.

**Executed as:** Finding 1 — worked out that `main.go`'s queue construction gate is
`OwnsSync || RunsWorkers`, so a worker is useless only when BOTH are false (not when
`OwnsSync` alone is false, since `OwnsSync=false, RunsWorkers=true` is a legitimate
worker). Added that case, keyed on the literal `role == RoleWorker` per the existing
comment's discipline (never `role.RunsWorkers()`, which `RoleAll` also satisfies — proven
by the re-keying mutation). Renamed `requireSchedulerOwnsSync` →
`requireBootableRoleConfig` across `roles.go`, `main.go`, `scheduler_sync_guard_test.go`,
and the one comment naming it in `deploy_guard_test.go`; left dated historical mentions in
`DECISIONS.md`/`IMPLEMENTATION_LOG.md`/`prompts.md`/`verification.md` unrenamed as records
of what the function was called at the time. Finding 2 — hoisted the string to
`migrationLockWaitLogMsg` in a new `cmd/server/log_messages.go`; confirmed the AST guard
broke (string literal → bare `Ident`) by running it unmodified post-hoist, then fixed it
to parse the whole package and resolve constants, re-proving its removal mutation still
fails. Finding 3 — added the two prunes right after the cutover's `up -d --build`, with
the `docker system prune -af` prohibition stated inline.

Ran and reverted two I-worker mutations (remove the case; re-key onto `RunsWorkers()`)
and one M-log-dup mutation (remove the post-hoist log call), each failing its
corresponding test with the recorded message, `git status --porcelain` clean before and
after each. `go build ./... && go vet ./... && go test ./... -count=1` green: 1706
`--- PASS` lines (including subtests), 0 failures. Logged to `DECISIONS.md` (ADR-081
amended), `IMPLEMENTATION_LOG.md`, `verification.md`, `deploy/cohost/README.md`.

Full report: `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/last-findings-report.md`.

---

**Original prompt (2026-12-28):** write an operator runbook for rebuilding the Hetzner host
from scratch (no running stack), on `main` immediately after PR #185 merged phases 2/3.
Cover both the co-hosted path (chosen, for budget — the live path) and the dedicated-box
path (not ready — verify against `docker-compose.prod.yml` and list what's missing,
written as work-to-do, not as instructions). Cover which data a re-sync rebuilds vs. what
needs a backup or manual re-entry. Pointers from `deploy/cohost/README.md` and root
`CLAUDE.md`. ADR for co-host-over-dedicated. No SSH, no docker execution, no attribution
trailers.

**Executed as:** checked out and fast-forwarded local `main` to `origin/main`
(`b55ed88`, the PR #185 merge) since the local branch was 50 commits behind. Wrote
`docs/runbooks/hetzner-host-setup.md`: Path A reuses `deploy/cohost/README.md` by section
reference, flags the two fresh-box differences (Cutover section skipped; nginx preflight
takes FIRST INSTALL), and adds verification that `worker`/`scheduler` are actually
draining/running, not just passing `/health` (triggering a real sync and an admin trigger,
reading `/metrics`). Path B lists five concrete gaps found by reading
`docker-compose.prod.yml` directly (no worker/scheduler services, no migrate job, no ROLE
var, no connection-budget vars, pinned `container_name` on `api`), framed as a punch list
rather than steps. Data section cites `docs/DISASTER_RECOVERY.md` §0 as the authoritative
not-re-derivable list rather than re-deriving it, and confirms the backup scripts'
`BACKUP_DB_CONTAINER` default matches the cohost compose's pinned Postgres container name.
Added pointers to `deploy/cohost/README.md` (top) and `CLAUDE.md` (Hetzner note in Quick
Reference), matching each file's existing voice. Added ADR-082 to `DECISIONS.md` (next
after ADR-081) recording co-host-for-budget with its costs and revisit triggers. Updated
`IMPLEMENTATION_LOG.md` and `verification.md`. `go build ./... && go vet ./... && go test
./... -count=1` from `backend/` green (no backend source touched — documentation only).
Commit prefixed `docs:`, no attribution/session trailers per repo-owner instruction.

Full report: `.superpowers/sdd/hetzner-setup-runbook-report.md`.

**Original prompt (2026-12-28):** Implement Task 1 of
`docs/superpowers/plans/2026-12-28-api-error-contract.md` — find every doc comment in
the handler packages that states a route, compare each against where the router
actually mounts it, write a discovery-based guard (`t.Fatalf` on an empty subject set),
fix the wrong comments (not the routes), and mutate to prove the guard fires. Known
starting point: `api_key_handler.go:45,104,157` say `/api/v1/api-keys`, cited against
`internal/revenue_api/interfaces/http/router/router.go:56`'s `/v1` mount. No SSH, no
docker, no live DB/Redis. stdlib assertions only, no attribution trailers.

**Executed as:** wrote
`backend/internal/interfaces/http/router/doc_comment_routes_test.go` as an AST-based
guard discovering both sides (handler doc comments across both trees; routes from
parsing `router.go`'s `New()`). Before trusting the plan's cited example, verified
which router is actually live: `internal/revenue_api/interfaces/http/router.New` has
no caller anywhere in the repo (confirmed by grep), so it is dead code, not "the router
that actually serves" anything — checked against the live router instead, and the
three `api_key_handler.go` comments the plan named turned out to already be correct.
The guard's first run found 13 real problems instead: 9 missing-`/api`-prefix /
wrong-segment comments in `subscription_status_handler.go` and
`usage_status_handler.go`, 5 webhook doc comments missing the
`/webhooks/shopify/t/{token}` mount prefix, 2 comments naming handlers that are
genuinely unwired anywhere (reworded rather than routed), and 1 guard false positive
from a `Config` field/type name mismatch (`LedgerReconReportHandler`), fixed in the
guard itself by resolving field types from the `Config` struct instead of assuming the
naming convention held everywhere. Fixed all 9 real comment mismatches, reworded the 2
unroutable ones, mutated one fixed comment back to its wrong value to confirm the guard
names it and the correct path, reverted, confirmed `git status --porcelain` clean.
`go build ./... && go vet ./... && go test ./... -count=1` from `backend/` green, 1352
`--- PASS` lines, 0 failures. Updated `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`,
`verification.md`. Commit prefixed `fix:`, no attribution/session trailers per
repo-owner instruction.

Full report:
`.superpowers/sdd/2026-12-28-api-error-contract/task-1-report.md`.

### [2026-12-28] Fix four review findings on Task 1's route-comment guard

**Original:**
> Fix four review findings on Task 1 of the API error-contract plan: (1) the guard
> goes silent when a doc comment is reworded, because the match pattern is anchored at
> the comment's start and a dropped comment just vanishes rather than failing; (2) the
> guard's own header comment claims it never needs to read the Config struct, which is
> false; (3) the AST walk has no case for shapes not present today (`chi.Mount`, a
> route group built via helper function) and would silently miss them if added later;
> (4) two self-identified postponed items (a dead router, two unwired handlers) were
> never logged to future.md as CLAUDE.md requires.

**Improved:**
> Same four findings, executed with: mutation-tested proof for each (the decisive one
> being the reviewer's exact `Route: ` prefix repro), each mutation reverted with
> `git status --porcelain` confirmed clean; Finding 1 fixed by inverting discovery
> direction (derive the required set from the routes, with a numeric floor that can
> only be raised) rather than widening the regex; Finding 3 fixed, not just noted,
> where cheap (fail loudly on `Mount` / non-literal route bodies instead of silently
> omitting them); no attribution/session trailers in the commit.

**Result:**
- Files changed: `backend/internal/interfaces/http/router/doc_comment_routes_test.go`,
  `future.md`, `IMPLEMENTATION_LOG.md`, `verification.md`, `prompts.md` (this entry).
- `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` green,
  1708 `--- PASS` lines (verbose), 0 failures.

Full report:
`.superpowers/sdd/2026-12-28-api-error-contract/task-1-fix1-report.md`.

## [2026-12-28] API error contract Task 2: documented error codes + two-way drift guard

**Original:**
> Implement Task 2 of docs/superpowers/plans/2026-12-28-api-error-contract.md: one
> error writer in backend/pkg/ emitting the documented vocabulary, replace the three
> byte-identical helpers and every call site, write the two-way drift guard, check
> GraphQL.

**Improved:**
> Derive the documented vocabulary from docs/api/ itself rather than trusting "three
> byte-identical helpers" — discover every emitter and every status actually returned,
> not just the ones named; the two-way drift guard must discover both sides
> structurally (parse the docs, parse the Go AST) so it cannot go blind the way Task
> 1's route-comment guard did when a call site is rewritten unrecognisably; run and
> revert all four required mutations with verbatim failure messages before committing.

**Result:**
- Discovery found **8** duplicate helpers across two packages, not 3, and **13**
  status codes in live use, not 6 — docs updated with 7 new codes
  (`PAYMENT_REQUIRED`, `METHOD_NOT_ALLOWED`, `CONFLICT`, `GONE`, `NOT_IMPLEMENTED`,
  `BAD_GATEWAY`, `SERVICE_UNAVAILABLE`).
- New package `backend/pkg/apierror` (`Write`/`WriteStatus`/`CodeForStatus`); ~65 call
  sites across both the main dashboard API and the public Revenue API migrated; 8 old
  helper definitions deleted.
- GraphQL (`/v1/graphql`) closed (two undocumented hardcoded codes replaced with the
  documented derivation); the separate, undocumented internal chat GraphQL
  (`/graphql`, gqlgen) has no `code` at all — recorded in `future.md`, out of scope.
- `go/ast`-based two-way drift guard in `pkg/apierror/drift_test.go`; all 4 required
  mutations run, each failed with the expected message, each reverted,
  `git status --porcelain` clean before committing.
- Files changed: `backend/pkg/apierror/{apierror,apierror_test,drift_test}.go`, ~65
  handler/middleware files, `docs/api/errors.mdx`, `docs/api/openapi.yaml`,
  `future.md`, `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md`, `prompts.md`
  (this entry).
- `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` green,
  1728 `--- PASS` lines (verbose), 0 failures — up from 1708 at BASE.

## [2026-12-28] API error contract Task 3: record the conformance fix (final task)

**Original:**
> Implement Task 3 of docs/superpowers/plans/2026-12-28-api-error-contract.md: an ADR
> in DECISIONS.md, a changelog entry in docs/api/changelog.mdx, and the pre-commit
> checklist.

**Improved:**
> Check the last ADR number before choosing one (a duplicate has already happened once
> in this repo). Write the ADR so it states why changing a public response field is not
> a breaking change here — the published contract already promised these values — and
> why the first-party Flutter apps are unaffected (status + message, never code), not
> just that they are. Write the changelog entry for an external consumer who may have
> built a workaround against the old `http.StatusText` behaviour, dated with
> `date +%Y-%m-%d` rather than guessed. Mark the plan itself complete using this repo's
> own convention rather than inventing one. No attribution or session trailers in the
> commit.

**Result:**
- `DECISIONS.md` ADR-083 (next after ADR-082, 2026-12-28 Hetzner co-host — no
  duplicate).
- `docs/api/changelog.mdx` December 2026 entry, dated 2026-12-28, stating the old
  `error.code` behaviour, the fixed behaviour, what's unchanged (`message`, HTTP
  status), and the 7 newly-documented codes.
- `docs/superpowers/plans/2026-12-28-api-error-contract.md` — all three tasks' steps
  checked off, `**Status:**` line added naming the commits for each task.
- Pre-commit checklist: `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md`,
  `prompts.md` (this entry) updated.
- `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` green; no
  Go files touched.

## [2026-12-29] Logs-over-MCP: build the unbuilt half, targeted at the laptop

**Original:**
> Build the unbuilt half of the logging system — the store, the shipper, retention,
> and the MCP access path — targeting the operator's laptop rather than a server.
> Read docs/LOGS_MCP_SETUP.md first; it plans Phases 1, 2, 3, 5 against Hetzner.
> Phases 0 and 4 are done. Don't start any container; don't modify Claude config;
> don't create secrets; no SSH. Fix Vector's known include_containers landmine —
> verify the prefix-matching claim rather than trusting the doc or the prompt, and
> prefer a label over a name if the pinned version supports it. Ship all four app
> services (api, worker, scheduler, migrate), not just api. Extend the existing
> setup doc instead of starting a new one. go build/vet/test green from backend/,
> no new Go dependency, feat: commit, no attribution.

**Improved:** (the prompt already specified scope precisely; the main addition was
making the verification instruction concrete — "fetch vector.dev's actual docs page
and, if the multi-entry label boolean isn't stated there, read the Vector source
rather than guessing" — and deciding upfront that this repo's local compose project
makes every container share one name prefix, which is the reason label-based
selection isn't just the safer choice but the only one that works here.)

**Result:**
- `docker-compose.logs.yml` (repo root) — ES 8.15.3 + Vector 0.41.1-debian, separate
  file + `profiles: [logs]` double opt-in gate, ES bound `127.0.0.1:9200` only, 1g/2g
  heap (laptop reasoning: not shared with another tenant, but runs the full app stack
  concurrently).
- `deploy/logging/vector.toml` — selects api/worker/scheduler/migrate by the
  `com.docker.compose.service` Docker label (confirmed `include_containers` is a
  prefix match via vector.dev's reference page; confirmed multi-entry `include_labels`
  combines with OR by reading vectordotdev/vector's source, since vector.dev's prose
  doesn't state it); parses ECS JSON stdout into typed fields.
- `scripts/logs-setup-local.sh` — ILM (7d) + index template, before any data.
- `scripts/logs-mcp-local` — wrapper, no tunnel (same-machine loopback), reads key
  from a `chmod 600` file, pins `@elastic/mcp-server-elasticsearch@0.1.1`.
- `backend/internal/infrastructure/config/logs_compose_guard_test.go` —
  `TestLogsComposePublishedPortsBindLoopbackOnly` (mutation-tested: rebinding to
  `0.0.0.0` fails it) and `TestLogsComposeServicesAreProfileGated`.
- `docs/LOGS_MCP_SETUP.md` — new "Local rehearsal" section, Phase 3's UNVERIFIED
  landmine comment updated to RESOLVED (local) with the verified source, invariants
  checklist extended, Hetzner phases left intact.
- Pre-commit checklist: `IMPLEMENTATION_LOG.md`, `verification.md`, `CLAUDE.md`,
  `prompts.md` (this entry) updated.
- `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` green —
  1750 `=== RUN` lines (baseline 1748, +2), 0 failures. No container started (`config`
  only), no secret created, no MCP registration run, no Claude config touched.

### [2026-12-30] Logging docs refresh — bring derivation, diagram, ADR, TAD up to the local rehearsal

**Original:**
> Bring the logging system's documentation and diagram up to what the code now does.
> `3a53721` built the previously-unbuilt half of the logging system, for the laptop only
> (Elasticsearch + Vector + a read-only MCP access path). The Hetzner version is still
> unbuilt. Update `docs/derivations/logging-and-log-search.md`, `docs/LOGS_MCP_ACTORS.puml`,
> an ADR in `DECISIONS.md`, and `TAD.md`'s observability section — plus check whether
> Vector's env-var interpolation can remove the one hardcoded mismatch
> (`deploy/logging/vector.toml`'s `api` label vs. cohost's `ledgerguard-api`) forcing a
> second config for Hetzner. Documentation and diagrams only; no SSH, no `docker` beyond
> `config`, no live DB/Redis, no containers started; verify with
> `go build ./... && go vet ./... && go test ./... -count=1`.

**Improved:**
> Read `3a53721` and the "Local rehearsal" section of `docs/LOGS_MCP_SETUP.md` as ground
> truth (not this prompt's summary) before editing anything. In the derivation, follow the
> `derivations` skill's update rules for an existing chain — dated lines, not silent
> rewrites — at steps ⑯/⑰/⑱ and the choice table, and rewrite the `CONSUMER:` line to name
> two consumers (a human reading container logs, true in both deployments; Claude over MCP,
> true local-only and only after manual operator steps) rather than one real and one
> hypothetical. Run `scripts/verify-citations.sh` on the file afterwards, read its own
> printed limit, and spot-check load-bearing new citations by eye — including the `.sh`
> files the script's extension filter skips. Update `docs/LOGS_MCP_ACTORS.puml` to show
> both deployments and which is built, using a stereotype/border distinction that survives
> the file's `skinparam monochrome true`, and actually render it
> (`plantuml -tsvg`, zero errors) rather than only `-checkonly`. Check the last ADR number
> in `DECISIONS.md` before assigning a new one (a duplicate has cost a renumbering before).
> For the Vector question, check the documentation for the *pinned* version (0.41.1) before
> assuming interpolation is supported or safe by default, the way the previous task checked
> `include_containers`' matching semantics against the docs and the source rather than
> assuming. Update `IMPLEMENTATION_LOG.md`, `verification.md`, and this file; commit
> `docs:`, no attribution trailers.

**Result:**
- `docs/derivations/logging-and-log-search.md` — dated 2026-12-29 lines at ⑯/⑰/⑱ and the
  choice table recording the local ADDs alongside the still-unbuilt Hetzner ones; rewrote
  `CONSUMER:`; updated "What this does not include" (PII exposure is no longer hypothetical
  for "ships"; ⑯-⑱ working is now true locally, not at all for Hetzner).
  `scripts/verify-citations.sh` run; the one new citation (`docker-compose.logs.yml:54-79`)
  resolves `ok`.
- `docs/LOGS_MCP_ACTORS.puml` — now shows a built `LOCAL` package (solid border) and an
  unbuilt `HETZNER` package (dashed border, via a `skinparam package<<unbuilt>>` rule),
  each with the real api/worker/scheduler/migrate role split feeding Vector by the
  `com.docker.compose.service` label. Rendered with `plantuml -tsvg`, zero errors; the SVG
  itself was not committed.
- `DECISIONS.md` — **ADR-085**: "Logs-over-MCP — build the local rehearsal first, not the
  Hetzner target," recording the local-first rationale, what's deliberately different
  (heap, retention, no SSH tunnel, no `container_name`), and the Hetzner port-over steps.
- `TAD.md` §12 Observability — rewritten to describe the pipeline as built, with the
  local/Hetzner split named explicitly and cross-referenced to the diagram and ADR-085.
- `deploy/logging/vector.toml` — confirmed (fetched `vector.dev`'s environment-variables
  reference page directly) that interpolation is the always-on default for every Vector
  release before v0.57.0, including the pinned 0.41.1, and that `${VAR:-default}` works
  inside quoted TOML array strings. Changed the one mismatched `include_labels` entry to
  `"com.docker.compose.service=${LOG_SHIPPER_API_SERVICE:-api}"` (defaults to today's local
  value, so local behavior is unchanged) — one file now serves both deployments once Hetzner
  sets that one env var, instead of needing a second copy.
- `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` green — 1750
  `=== RUN` lines (unchanged baseline — no Go code touched), 0 failures. No SSH, no `docker`
  beyond `config`, no container started, no live DB/Redis.
- `IMPLEMENTATION_LOG.md`, `verification.md` (this task's entries) updated.

### [2026-12-30] Open-work inventory + findings tracker consistency

**Original:**
> Create the repo's single standing inventory of unfinished work, and fix the tracker
> that could not answer "are all open defects covered?" — 64 of 146 findings in
> `docs/DERIVATION_FINDINGS.md` carried no consistent status marker, per a completed
> audit in `.superpowers/sdd/findings-audit-batch{1,2,3}.md`.

**Improved:**
> (as given — already specified the three deliverables, the three unfinished-work
> sources to cover, the grouping requirement, and the traceability constraint in
> enough detail that no clarification was needed.)

**Result:**
- `docs/DERIVATION_FINDINGS.md` — all 64 audited rows now carry a 🔴/🟡/✅/⚪ status
  tag with a 2026-12-30 evidence citation; added a "Status convention" section; fixed
  the F74 row's stale "stay inert" clause.
- `docs/OPEN_WORK.md` — new standing inventory: 47 OPEN/PARTIAL findings grouped by
  user/operator/internal impact, 7 built-but-not-wired-or-blocked items (verified
  against the code, including two not named in the task: `OnboardingHandler` has no
  routes, and the `deploy-staging` CI job targets the decommissioned GCP project), 6
  parked-with-a-trigger decisions (with a note that 2 of the 6 have no actual stated
  trigger in `future.md`). Linked from `CLAUDE.md`.
- `future.md:129` corrected — config-validation "Completed" claim was false (F55:
  zero non-test callers).
- `DECISIONS.md` ADR-063 corrected — "install/uninstall remain inert" was stale since
  F80's fix. CLAUDE.md §13 did **not** contain the claim the task described (verified
  by grep — zero hits); no CLAUDE.md edit made for that specific claim, reported as a
  mismatch between the task's framing and the actual file instead of invented.
- `IMPLEMENTATION_LOG.md`, `verification.md` updated with this entry.
- `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` green.
- Commit: see `git log` (docs-only, prefixed `docs:`).

## [2026-12-30] Fix: the sync lifecycle the user actually watches (Task 1 of the user-visible-defects plan)

**Original:**
> Implement Task 1 of `docs/superpowers/plans/2026-12-30-user-visible-defects.md` —
> F38, F49, F37, F48, F36, F50. Verify each against current code first; settle F49/
> F37/F36's server+client sides together; make an explicit ownership decision for
> F50; decide and record F36's "emit vs stop pretending" call. Required mutations:
> revert F38's key, remove F49's server-side writer, restore F48's `_lastLoadedAt =
> null` bug — each confirmed failing, then reverted. `go build/vet/test` green from
> `backend/`, `flutter analyze && flutter test` green from `frontend-flutter/`.
> stdlib assertions only in Go. No attribution/session trailers. Update
> `docs/OPEN_WORK.md`, `docs/DERIVATION_FINDINGS.md`, `IMPLEMENTATION_LOG.md`,
> `TEST_PLAN.md`, `verification.md`.

**Improved:**
> (as given — already specified the verification-before-fixing requirement, the
> "don't fix one side only" trap for F49/F37/F36, the ownership-decision requirement
> for F50, the exact three required mutations and what each should prove, and the
> full doc-update list.)

**Result:**
- **F38** — `EnqueueSync` (`queue_sync.go`) now encodes `jobToJSON(job)` (keyed `id`,
  matching every other sync-job response) instead of a hand-rolled `job_id`-only map;
  `job_id` kept for back-compat. Pinned by
  `TestQueueSync_EnqueueSync_ResponseHasIDKeyClientReads`.
- **F49** — server-side writer added first: `AppHandler.ListApps` populates
  `sync_status`/`last_sync_at` from the app's latest `full_sync` job
  (`appSyncStatus()`, wired via the new optional `SetSyncJobRepo`); client default
  changed `'synced'` → `'never'`. Pinned by `TestAppHandler_ListApps_SyncStatus` /
  `_SyncStatusNeverSynced`.
- **F37** — `getActiveSyncJobs` (hardcoded `status: 'processing'`) replaced with
  `getRecentSyncJobs` (unfiltered); `SyncStatusProvider` now surfaces
  `AppSyncState.outcome` (completed/failed/cancelled/partial_failure) when nothing is
  active; `apps_screen.dart` renders a distinct badge for the unsuccessful outcomes.
  Pinned by `sync_status_provider_test.dart`.
- **F48** — `_onSyncStatusChanged` now sets a dedicated `_forceReload` flag instead of
  nulling `_lastLoadedAt` (which `isStale` required non-null, so nulling it did the
  opposite of what the comment claimed). Pinned by
  `data_loading_mixin_sync_finish_test.dart`.
- **F36** — decided "stop pretending": no cheap path from the list endpoint to the
  Redis overlay's wave data exists, and `current_wave`/`progress_pct` were fields the
  client could parse but no endpoint ever sent. Removed both from `SyncJob`;
  `progress` now derives solely from `completed_items`/`total_items`.
- **F50** — ownership decision: `DashboardProvider` keeps "selected app" (it has an
  "All Apps" state `AppsProvider` can't express); `DataLoadingMixin` gained
  `lastLoadWasAppSwitch` so `DashboardScreen.loadData` can tell a real app switch
  from a refresh-in-place and only overwrite the selection on the former. No sync
  added between the two providers. Pinned by
  `dashboard_app_filter_survives_staleness_test.dart`.
- Mutations run and reverted per the plan (plus one extra for F50, matching the same
  discipline) — all four failed with the expected, specific symptom; `git status
  --porcelain` confirmed clean after each revert. Detail in `verification.md`.
- `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` — green.
  `flutter analyze && flutter test` from `frontend-flutter/` — green (197 passed, 1
  pre-existing skip).
- `docs/OPEN_WORK.md` (§1a: 24 → 18 user-visible rows, header counts updated),
  `docs/DERIVATION_FINDINGS.md` (six rows flipped to ✅ FIXED with evidence),
  `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md` updated.
- Commit: see `git log` (prefixed `fix:`, no attribution trailers).

## [2026-12-30] Fix: plans, tiers and what a customer was charged (Task 3 of the user-visible-defects plan)

**Original:**
> Implement Task 3 of `docs/superpowers/plans/2026-12-30-user-visible-defects.md` —
> F29, F47, F66, F21, F28, F31. Confirm the payment path end-to-end before touching
> F29 and say which column is authoritative. Confirm the STARTER schema change.
> Verify F21's fallback against what consumes an empty tier set. Verify F28/F31
> against current code and stop rather than guess if a fix is bigger than this task.
> Required mutations: revert F29's fix, revert the STARTER CHECK value, revert F66's
> field-name fix — each confirmed failing, then reverted. `go build/vet/test` green
> from `backend/`, `flutter analyze && flutter test` green from `frontend-flutter/`.
> stdlib assertions only in Go. No attribution/session trailers. Update
> `DATABASE_SCHEMA.md`, `docs/ER_current.puml`, `docs/OPEN_WORK.md`,
> `docs/DERIVATION_FINDINGS.md`, `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`,
> `verification.md`.

**Improved:**
> (as given — already specified the payment-path investigation requirement for F29,
> the schema-agreement check for F47, the "check the consumer before trusting the
> PARTIAL status" instruction for F21, the stop-rather-than-guess escape hatch for
> F28/F31, the exact three required mutations, and the full doc-update list.)

**Result:**
- **F29** — established `organization.PlanTier` as authoritative (ADR-034's own
  words, every org-scoped gate, the single remaining `users.PlanTier` reader) before
  writing any code. Fixed by syncing `organization.PlanTier` to every org the paying
  user OWNS (new `SetOrgEntitlementSync`/`syncOwnedOrgsPlanTier`), never one they
  merely belong to.
- **F47** — repo-owner-approved migration `000063` widens `users.plan_tier`'s CHECK
  to include STARTER; `organizations.plan_tier` already allowed it, so the two tables
  did not actually disagree once checked. `ExpectedSchemaVersion` 62→63 same commit.
- **F66** — backend sends `display_name`/`revenue_share_pct`; client read
  `name`/`rate_pct`. Fixed the client to read the real keys, with the old ones kept
  as a fallback.
- **F21** — re-verified, not re-fixed: the fallback's one live consumer was already
  made safe by an earlier fix (F143); no code change.
- **F28** — re-verified the Partner API genuinely has no plan-name field (read the
  actual GraphQL queries); fixed the fixable half (MRR-by-Plan/Retention-by-Plan now
  group via the existing price-tier `planLabeler`, matching three sibling reports);
  left the `?plan=` filter and Flutter dropdown open — a larger, unconfirmed change.
- **F31** — re-verified no PAID_OUT writer exists; stopped rather than implementing
  `future.md`'s documented fix, since it alters earnings/rebuild logic and no owner
  sign-off for that was given here.
- Mutations run and reverted per the plan — all three failed with the expected,
  specific symptom; `git status --porcelain` confirmed clean after each revert.
  Detail in `verification.md`.
- `go build ./... && go vet ./... && go test ./... -count=1` from `backend/` —
  green. `flutter analyze && flutter test` from `frontend-flutter/` — green (206
  passed, 1 pre-existing skip).
- `DATABASE_SCHEMA.md`, `docs/ER_current.puml`, `docs/OPEN_WORK.md` (§1a: three rows
  moved out, F28's row narrowed to PARTIAL, counts updated), `docs/DERIVATION_FINDINGS.md`
  (six Status cells updated), `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`,
  `verification.md` updated.
- Commit: see `git log` (prefixed `fix:`, no attribution trailers).
