# Architecture Decisions – LedgerGuard

## Format
```
### ADR-XXX: Title
**Date:** YYYY-MM-DD
**Status:** Accepted / Superseded / Deprecated

**Context:**
Why this decision was needed.

**Decision:**
What we decided.

**Consequences:**
Trade-offs and implications.
```

---

## Decisions

### ADR-001: Modular Monolith over Microservices
**Date:** 2025-02-26
**Status:** Accepted

**Context:**
Need to choose architecture style for MVP. Team is small, rapid iteration needed.

**Decision:**
Build as a modular monolith in Go with clean architecture. Modules communicate via interfaces, not network calls.

**Consequences:**
- Faster development
- Simpler deployment
- Easy refactoring
- Can extract to microservices later if needed

---

### ADR-002: Full Ledger Rebuild over Incremental Updates
**Date:** 2025-02-26
**Status:** Accepted

**Context:**
Need to decide how to sync transactions and compute metrics.

**Decision:**
Rebuild entire 12-month ledger on every sync instead of incremental updates.

**Consequences:**
- Deterministic: same input always produces same output
- Simpler to debug and audit
- Higher compute cost (acceptable at MVP scale)
- Can optimize later with hybrid approach

---

### ADR-003: Firebase Authentication
**Date:** 2025-02-26
**Status:** Accepted

**Context:**
Need authentication system with Google OAuth support.

**Decision:**
Use Firebase Authentication. Frontend gets ID token, backend verifies via Admin SDK.

**Consequences:**
- Fast to implement
- Google OAuth included
- Stateless verification
- Vendor lock-in (acceptable trade-off)

---

### ADR-004: PostgreSQL as Primary Database
**Date:** 2025-02-26
**Status:** Accepted

**Context:**
Need a database for transactions, subscriptions, snapshots.

**Decision:**
Use PostgreSQL with pgcrypto for UUID generation.

**Consequences:**
- ACID compliance
- JSON support if needed
- Well-known, easy to hire for
- Requires managed instance in production

---

### ADR-005: Domain-Driven Design over Clean Architecture
**Date:** 2026-02-26
**Status:** Accepted

**Context:**
Initial implementation used Clean Architecture folder structure. Need clearer separation between business logic and infrastructure with explicit domain modeling.

**Decision:**
Refactor to Domain-Driven Design (DDD) structure:
- `domain/` - Entities, value objects, domain services, repository interfaces
- `application/` - Use cases, DTOs, orchestration
- `infrastructure/` - Database, external services, config
- `interfaces/` - HTTP handlers, middleware, routing

**Consequences:**
- Better domain isolation (domain layer has zero external dependencies)
- Clearer boundaries between layers
- Repository interfaces defined in domain (ports), implementations in infrastructure (adapters)
- More explicit modeling of business concepts
- Slightly more directories, but clearer responsibilities

---

### ADR-006: OAuth State Validation for CSRF Protection
**Date:** 2026-02-27
**Status:** Accepted

**Context:**
OAuth callback endpoint was missing state parameter validation, creating a CSRF vulnerability where an attacker could complete OAuth flow with their own credentials and link to victim's account.

**Decision:**
Implement in-memory state store with:
- State stored with user ID when StartOAuth called
- State validated and consumed (one-time use) in Callback
- 10-minute TTL for expiration
- State lookup returns associated user ID

**Consequences:**
- CSRF protection for OAuth flow
- No external dependencies (in-memory store)
- Needs Redis/distributed cache for multi-instance deployment
- Tests added for state validation

---

### ADR-007: Tenant Isolation in Sync Handler
**Date:** 2026-02-27
**Status:** Accepted

**Context:**
SyncApp endpoint allowed users to sync any app by ID without verifying ownership, creating a tenant isolation vulnerability.

**Decision:**
Add ownership verification before sync:
1. Get user's partner account from context
2. Lookup requested app by ID
3. Verify app.PartnerAccountID matches user's partner account
4. Return 403 Forbidden if mismatch

**Consequences:**
- Users can only sync their own apps
- Additional database lookup per request (acceptable)
- Tests added for forbidden case

---

### ADR-008: Default Revenue Share Tier Changed to 0%
**Date:** 2026-03-01
**Status:** Accepted

**Context:**
The default revenue share tier was set to 20% (DEFAULT_20), but the majority of Shopify app developers (especially indie developers) are on the reduced revenue share plan with 0% on their first $1M lifetime earnings.

**Decision:**
Change the default revenue share tier from DEFAULT_20 (20%) to SMALL_DEV_0 (0%):
- Backend: `entity.NewApp()` defaults to `RevenueShareTierSmallDev0`
- Backend: `ParseRevenueShareTier()` returns `SMALL_DEV_0` for invalid/empty input
- Frontend: `RevenueShareTier.fromCode()` defaults to `smallDev0`
- Users can change their tier in App Settings if they're on a different plan

**Consequences:**
- More accurate default for majority of indie developers
- Reduces initial confusion about fee calculations
- Users on 20% tier need to manually update their setting
- Existing apps in database retain their current tier (no data migration needed)

---

### ADR-009: GCP Cloud Run for Staging Environment
**Date:** 2026-03-03
**Status:** Accepted

**Context:**
GCP offers $300 in free credits for 90 days. We need a staging environment to test changes before deploying to production on Hetzner. Options considered: GCE (VM), GKE (Kubernetes), Cloud Run (serverless containers).

**Decision:**
Use GCP Cloud Run for staging because:
- Scales to zero when idle (preserves free credits)
- No infrastructure management (serverless)
- Existing Dockerfile works without modification
- Auto-HTTPS included (no Caddy needed)
- Branch-based CI/CD: main → Hetzner, staging → Cloud Run

Supporting services: Cloud SQL (PostgreSQL 14, db-f1-micro), Artifact Registry, Secret Manager, VPC Connector for private networking.

**Consequences:**
- Free staging environment for 90 days
- After credits expire, estimated ~$20-30/month (can be shut down)
- Cold starts when scaling from zero (~2s for Go binary, acceptable for staging)
- No custom domain for staging (uses auto-generated Cloud Run URL)
- Same codebase, different config — validates production readiness

---

### ADR-010: Staging Frontend Deployment via Firebase Hosting + main_staging.dart
**Date:** 2026-03-05
**Status:** Accepted

**Context:**
The Flutter web frontend needed to be deployed for staging, pointing to the GCP Cloud Run backend rather than the production Hetzner backend. The existing entry points were `main_dev.dart` (localhost) and `main_prod.dart` (production API). Firebase Hosting was already configured from ADR for production deployment.

**Decision:**
- Create a separate `main_staging.dart` entry point with `Environment.staging` pointing to Cloud Run URL (`https://ledgerspear-api-ineifpjrdq-uc.a.run.app`)
- Deploy to the same Firebase Hosting project (`ledgerguard-c7557`) using the staging entry point
- Add Firebase Hosting domains to backend CORS allowlist
- Use `--platform linux/amd64` in Docker builds for Cloud Run compatibility with Apple Silicon

**Consequences:**
- Clean separation of dev/staging/prod environments in frontend config
- Single Firebase Hosting project serves staging for now (can split later)
- CORS explicitly lists allowed origins rather than using wildcards (more secure)
- Apple Silicon developers must use platform flag for Cloud Run builds
- Firebase Auth requires Identity Toolkit API + Token Service API enabled on API key restrictions

---

### ADR-011: gqlgen for Internal GraphQL Layer
**Date:** 2026-03-07
**Status:** Accepted

**Context:**
Need a GraphQL layer for AI Chat to query revenue data. Options: gqlgen (code-first Go), graphql-go, or custom JSON-based query engine.

**Decision:**
Use gqlgen — already a transitive dependency via Revenue API. Schema-first approach with code generation. Internal-only (not a public API contract), protected by Firebase Auth.

**Consequences:**
- Type-safe resolvers generated from schema
- Resolvers delegate to existing domain services (no new business logic)
- GraphQL Playground available for testing at `/graphql` (GET)
- Schema can iterate freely since it's internal
- `go generate` step required after schema changes

---

### ADR-012: OpenAI-First with AIClient Interface
**Date:** 2026-03-07
**Status:** Accepted

**Context:**
Need an LLM for chat function calling. OpenAI gpt-4o has mature function calling. Want to add Claude later.

**Decision:**
Create `AIClient` interface with OpenAI as first implementation. Interface methods: `ChatCompletion()` with tool definitions. Provider selected per-user via `ai_provider` column in `user_preferences`.

**Consequences:**
- OpenAI ships first — proven function calling pattern
- Claude API can be added as parallel provider without changing chat handler or modules
- Users can switch providers in settings
- Each provider handles its own tool format conversion

---

### ADR-013: WebSocket for Chat Communication
**Date:** 2026-03-07
**Status:** Accepted

**Context:**
AI chat needs real-time communication. Options: REST polling, SSE, WebSocket.

**Decision:**
Use WebSocket (`gorilla/websocket`) for bidirectional streaming. Supports typing indicators, tool call progress, and streaming responses.

**Consequences:**
- Real-time UX (no polling delay)
- Slightly more complex than REST
- Needs WebSocket upgrade support in reverse proxy (Caddy handles this)
- Firebase Auth token sent as query parameter on connection

---

### ADR-014: Module Plugin Architecture for Chat Tools
**Date:** 2026-03-07
**Status:** Accepted

**Context:**
AI chat needs 16+ tools across 6 domains (risk, subscriptions, metrics, etc.). Need organized, extensible structure.

**Decision:**
Module plugin pattern: each module implements `Module` interface with `Name()`, `Description()`, `PromptFragment()`, `Tools()`, `ExecuteTool()`. Registry manages registration and routing. Tool names use `module__tool_name` format (double underscore for OpenAI compliance).

**Consequences:**
- Modules are self-contained and independently testable
- New modules can be added without touching existing code
- System prompt assembled dynamically from registered modules
- Clear ownership: each module owns its tools and GraphQL queries

---

### ADR-015: n8n for Automation Platform (Welcome Flow)
**Date:** 2026-03-09
**Status:** Accepted

**Context:**
Need an automation platform to orchestrate the post-signup welcome email drip campaign. The platform receives webhook events from the backend (user.created, onboarding.step_completed, onboarding.completed) and triggers email sequences via Postmark. Options evaluated: n8n, Make (Integromat), Zapier, GCP Cloud Functions.

**Decision:**
Use n8n (self-hosted) as the automation platform:
- Free and open-source (no per-operation costs)
- Self-hosted on existing Hetzner infrastructure (Docker deployment)
- Visual workflow builder for non-technical iteration on drip campaigns
- Full data control — user data never leaves our infrastructure (GDPR-friendly)
- Built-in webhook receiver for bidirectional communication
- 400+ integrations including Postmark, Slack, and custom HTTP

Architecture also supports a **custom webhook escape hatch**: admins can configure any external API URL (Customer.io, Brevo, ActiveCampaign, etc.) instead of n8n, with the same HMAC-signed event payloads.

**Consequences:**
- Zero recurring cost for automation (vs $20+/mo for Zapier)
- Requires Docker hosting and maintenance on Hetzner
- Visual builder enables rapid drip campaign iteration without code changes
- Custom webhook option prevents vendor lock-in
- Need to set up n8n backup/monitoring alongside existing infra

---

### ADR-016: Postmark for Transactional Email
**Date:** 2026-03-09
**Status:** Accepted

**Context:**
Need a transactional email provider for the welcome drip campaign and future notification emails. Options evaluated: SendGrid, Postmark, Resend, Firebase Extensions.

**Decision:**
Use Postmark as the transactional email provider:
- Best-in-class delivery speed (<1 second to inbox)
- Pure transactional focus — no marketing email contamination of sender reputation
- Dedicated IP reputation (not shared with bulk mailers like SendGrid's free tier)
- B2B SaaS industry standard for welcome/notification/alert emails
- Clean analytics: open rate, bounce rate, spam complaints
- $15/month for 10,000 emails (sufficient for early-stage B2B SaaS)
- Mustache-based templates with visual preview

Postmark will be called from n8n workflows (or directly from custom webhook endpoints for third-party integrations).

**Consequences:**
- $15/month cost (vs free tiers of SendGrid/Resend) — justified by delivery quality
- Superior inbox placement due to dedicated transactional focus
- Need to set up Postmark account, verify sending domain, create email templates
- Templates managed in Postmark dashboard (not in codebase)
- If email volume grows significantly, can negotiate volume pricing

---

### ADR-017: Stripe for Billing (Not Shopify Billing)
**Date:** 2026-03-09
**Status:** Accepted — **superseded in practice, and never formally superseded** *(annotated 2026-12-23, F109)*

> **What is not true of the code.** Billing is **Razorpay**, not Stripe
> (`external/razorpay_client.go`, `RAZORPAY_*` in `.env.example`) — ADR-020 chose it and never
> marked this ADR superseded, so both read Accepted while describing different providers. The
> `plans` and `plan_features` tables this ADR specifies exist in **no migration**; tiers are a
> `plan_tier` column with a CHECK constraint. **ENTERPRISE** appears nowhere in code: not in
> `valueobject.PlanTier` (FREE / STARTER / PRO) and not in either CHECK constraint — guarded by
> `TestPlanTier_SetIsExactlyThreeTiers`. The decision below is kept verbatim as the record of
> what was chosen in March 2026.

**Context:**
LedgerGuard needs a billing system for its own SaaS subscription plans (FREE, PRO, ENTERPRISE). Evaluated Stripe vs Shopify Billing API.

Shopify Billing was ruled out after confirming with Shopify documentation:
1. Shopify Billing API is exclusively for merchant-facing apps installed in shops — it cannot bill Partner organizations
2. Partner API exposes no billing endpoints
3. No Partner Tools marketplace exists
4. Manual token users (admin flow) have no OAuth/app installation — Shopify Billing impossible for them
5. All comparable partner-facing tools (Baremetrics, Ship) use external billing

**Decision:**
Use Stripe as the billing provider:
- Stripe Checkout (hosted) for payment collection — no PCI compliance needed
- Stripe Customer Portal for self-service plan management
- Webhook-driven state sync (checkout.session.completed, invoice.paid, etc.)
- Subscription lifecycle: Trial (14 days) → Free (limited) → Pro (paid) → Enterprise (custom)
- `billing_subscriptions` table (not `subscriptions` to avoid Shopify data collision)

**Consequences:**
- Works for all users regardless of Shopify connection method (OAuth or manual token)
- Stripe fees (~2.9% + 30c per transaction) vs 0% Shopify rev share avoided
- Full control over subscription lifecycle, trials, proration, coupons
- Need Stripe account setup, webhook endpoint, PCI-compliant checkout (handled by hosted page)
- Database-driven `plans` + `plan_features` tables for admin-editable feature gating

---

### ADR-018: Trial-Freemium Billing Model
**Date:** 2026-03-09
**Status:** Accepted — **substantially unimplemented** *(annotated 2026-12-23, F109)*

> **What is not true of the code.** None of the following exists: the **14-day trial**, the
> **`EXPIRED` tier**, the **read-only mode**, and PRO-gating for **chat, API keys, Slack and
> export** — `/chat` and `/api-keys` take `AuthMW` alone (`router.go:507-524`), with no tier
> check. **ENTERPRISE** is named here and absent from the enum and both CHECK constraints.
> What *is* implemented of plan gating: team size (`MaxMembers`), org webhooks
> (`CanUseWebhooks`), and — since 2026-12-23 — the PRO portfolio view (F101). `CanUseSSO`
> exists and is called by nothing (F104).

**Context:**
Need to decide on pricing model for LedgerGuard SaaS. Options: pure freemium, trial-only, or trial + freemium hybrid.

**Decision:**
All-paid model with trial on the base plan. No free tier.
- **Signup:** 14-day free trial with all Starter features unlocked
- **Trial expires + paid:** plan_tier = STARTER (or PRO if user chose Pro during checkout)
- **Trial expires + no payment:** plan_tier = EXPIRED, read-only mode (view last-synced dashboard, no sync/chat/export)
- **STARTER:** Dashboard, risk analytics, sync, notifications, 1 app
- **PRO:** + AI Chat, API Keys, Slack, data export, unlimited apps
- **ENTERPRISE:** + custom risk rules, priority support, SLA

Feature configuration stored in database (`plans` + `plan_features` tables) for runtime admin editability.

**Consequences:**
- Trial shows value before requiring payment — higher conversion than paywall
- No free tier simplifies the business model and ensures revenue from all active users
- Read-only mode preserves data and keeps users engaged (not locked out entirely)
- Database-driven features allow plan changes without code deploy
- Need daily cron to check trial expiry and downgrade to EXPIRED
- Frontend needs `BillingBloc` to gate UI elements per plan tier

### ADR-019: Auto-Deduct Billing Behaviors
**Date:** 2026-03-09
**Status:** Accepted — **the downgrade automation does not exist** *(annotated 2026-12-23, F109)*

> **What is not true of the code.** There is **no daily past-due downgrade cron** and **no
> past-due query** anywhere. A subscription that stops paying moves to HALTED on the webhook
> and stays there; entitlement is only dropped on `subscription.cancelled` and (since
> 2026-12-23) `subscription.completed`. Related, now fixed: a *recovered* payment used to stay
> HALTED forever, and three surfaces disagreed about it (F105). Refunds and chargebacks are
> still neither responded to nor recorded (F108 — structural half fixed, recording deferred).

**Context:**
Need to document how recurring charges, payment failures, trial conversions, and RBI compliance are handled automatically.

**Decision:**
Four auto-deduct behaviors in the billing system:

1. **Auto-renewal:** Stripe auto-charges saved payment method each billing cycle (monthly/annual). No user action or backend cron needed — Stripe handles invoicing and charging.
2. **Auto-downgrade on failure:** After Stripe exhausts smart retries (~2 weeks), daily cron detects `past_due > 7 days`, cancels subscription, sets `plan_tier = EXPIRED`. User enters read-only mode automatically.
3. **Auto trial-to-paid:** If user adds payment method during trial, Stripe auto-creates subscription at trial expiry. Seamless transition with no interruption. If no payment method → `plan_tier = EXPIRED`.
4. **RBI auto-debit mandate (India):** Stripe India handles e-mandate registration. Charges ≤ ₹15,000 auto-debit without extra auth. Charges > ₹15,000 require customer approval via bank/UPI (24h pre-debit notification). LedgerGuard Pro ($29 ≈ ₹2,400) is well under threshold.

**Consequences:**
- Minimal backend logic for recurring billing — Stripe does the heavy lifting
- Daily cron only needed for: trial expiry, past-due cleanup, scheduled downgrades
- RBI compliance handled by Stripe India entity — no custom mandate code needed
- Enterprise plans with custom pricing may exceed ₹15,000 — Stripe's mandate flow handles this

---

### ADR-020: Razorpay as Primary Payment Provider (India)
**Date:** 2026-03-18
**Status:** Accepted

**Context:**
Stripe India is invite-only and we don't have access yet. We need a payment provider for B2B SaaS billing (Starter $249/mo, Pro $499/mo).

**Decision:**
Use Razorpay Subscriptions as the primary payment provider. Key choices:
1. **BillingSubscription is a separate entity** from Shopify Subscription — different domain concepts
2. **Domain layer has zero Razorpay deps** — RazorpayClient lives in infrastructure/external
3. **Razorpay plan IDs stored in config** — created via Razorpay dashboard first, referenced by env vars
4. **Webhook handler returns 200 always** — logs processing errors but prevents Razorpay retry storms
5. **Billing routes are optional** — server starts gracefully without Razorpay config
6. **HMAC-SHA256 for webhook verification** — standard Razorpay signature validation
7. **Test mode only** — no GST calculations or live mode config needed yet

**Consequences:**
- Can start accepting payments immediately via Razorpay test mode
- Clean separation from Stripe code (future migration path preserved)
- No vendor lock-in at domain layer — only infrastructure layer knows about Razorpay
- Will need to add GST/tax handling before going live in India

---

### ADR-021: Snapshot Sync as Separate Job Type
**Date:** 2026-04-21
**Status:** Accepted

**Context:**
In the queue-based sync system design, historical snapshot backfill (`LedgerService.BackfillHistoricalSnapshots()`) was initially embedded inside `transaction_sync`. This meant snapshot computation had no independent progress visibility — it was hidden as a silent sub-step of transaction processing. During plan review, we identified three problems:
1. **No progress visibility** — frontend shows "transactions: 1200/1200 done" but snapshot backfill (iterating 12 months) runs invisibly afterward
2. **No independent rerun** — if a metrics bug is fixed, you'd have to re-fetch all transactions just to recompute snapshots
3. **Mixed responsibilities** — `transaction_sync` processor was doing two distinct things: fetching transactions + rebuilding ledger, then backfilling snapshots

**Decision:**
Extract snapshot backfill into a separate `snapshot_sync` job type. Full sync now dispatches 6 children (not 5):
- **Wave 1 (independent):** `transaction_sync`, `event_sync`, `review_sync`
- **Wave 2 (depends on transaction_sync):** `snapshot_sync`, `status_sync`, `store_sync`

`snapshot_sync` calls `LedgerService.BackfillHistoricalSnapshots()` with progress reporting: "month 3/12". It depends on `transaction_sync` because it needs rebuilt subscriptions and transactions to compute monthly metrics.

**Consequences:**
- Granular progress: frontend shows "Snapshots: 7/12 months" as a separate progress bar
- Independent recompute: can re-run `snapshot_sync` alone after a metrics formula change without re-fetching transactions
- Cleaner processors: each processor has a single responsibility
- One additional child job per full sync (6 instead of 5) — negligible overhead
- `transaction_sync` is now faster (no snapshot backfill step)

---

### ADR-022: Redis Queue-Based Async Sync System
**Date:** 2026-04-21
**Status:** Accepted

**Context:**
The synchronous `POST /api/v1/sync/{appID}` endpoint blocks the HTTP request for the entire sync duration (transaction fetch, ledger rebuild, snapshot backfill, status enrichment, brand fetch, review scrape). This prevents showing granular progress in the Flutter frontend, can time out for large apps, and doesn't scale for many concurrent syncs.

**Decision:**
Implement an async, queue-based sync system using Redis + PostgreSQL:
- **Redis LPUSH/BRPOP queues** for job distribution (two queues: regular + full_sync)
- **PostgreSQL `sync_jobs` table** for durable job tracking and status
- **Worker pools** with configurable concurrency (default 3 regular + 1 full sync)
- **Distributed locks** (SETNX) prevent duplicate processing per app+type
- **Dual-write progress** (Redis 2s for fast polling, DB 30s for durability)
- **Recovery service** re-enqueues stuck jobs on startup and periodically (10min)
- **Feature flag** `QUEUE_ENABLED=false` keeps the system fully disabled by default
- **Existing sync endpoints untouched** — new endpoints live alongside at `/api/v1/sync/enqueue/`

**Consequences:**
- Frontend can poll `/sync/jobs/{jobID}/progress` for granular, real-time progress
- Full sync orchestrates 6 child jobs in 2 waves (parallel where possible)
- Requires Redis in production (adds operational complexity)
- Feature-flagged — zero impact when disabled, no Redis dependency
- Cooperative cancellation via Redis flag checked between major steps
- Recovery handles Redis flush and worker crashes gracefully

**Reusable Blueprint:** The patterns from this ADR (and ADR-023 through ADR-028) were extracted into `docs/blueprints/SYNC_PIPELINE_BLUEPRINT.md` — a language-agnostic blueprint covering all 14 production bug fixes, suitable for dropping into any new project.

---

### ADR-023: Cooperative Cancellation over Hard Kill
**Date:** 2026-04-21
**Status:** Accepted

**Context:**
When a user cancels a running sync job, we need to decide between hard kill (context cancel) and cooperative cancellation (flag check).

**Decision:**
Use cooperative cancellation: set a Redis flag (`lg:sync:cancel:{jobID}`), and each processor checks `IsCancelled()` between major steps. The worker does not forcefully terminate the goroutine.

**Consequences:**
- Clean shutdown — processors finish their current atomic step before stopping
- No partial writes or corrupted state from mid-operation cancellation
- Slightly delayed cancellation (up to the time between checkpoint checks)
- Simpler error handling — no need to distinguish "cancelled" from "crashed"

### ADR-024: SyncTrigger Interface for Auto-Sync on App Selection
**Date:** 2026-04-23
**Status:** Accepted

**Context:**
After onboarding (OAuth → app selection), no sync runs automatically. The user sees an empty dashboard until the 12h scheduler fires or they manually trigger a sync. This creates a poor first experience.

**Decision:**
Define a `SyncTrigger` interface in the handler layer with a single `TriggerSync(ctx, appID, userID, partnerAccountID)` method. Both `QueueSyncService` (enqueue with priority=1) and `SyncService` (fire-and-forget goroutine) implement it. The handler uses setter injection (`SetSyncTrigger`) to avoid constructor changes. Duplicate job errors from the queue are silently swallowed (already running = not an error).

**Consequences:**
- New users see data within minutes of selecting an app
- Fire-and-forget: `SelectApp` returns immediately, sync runs in background
- Interface in handler layer keeps domain clean (no circular dependency)
- Setter injection follows existing pattern (`SetShopRepo`)
- Queue mode gets a high-priority job; direct mode starts a background goroutine

---

### ADR-025: EventTracker Interface for Mixpanel Analytics
**Date:** 2026-05-04
**Status:** Accepted

**Context:**
The platform lacks visibility into user lifecycle events (signup funnel, sync health, billing conversions). Data exists in audit tables but is not pushed to any external analytics tool. We need server-side event tracking that works with Mixpanel but doesn't couple the domain layer to a specific vendor.

**Decision:**
Define an `EventTracker` interface in the domain service layer with `Track()` and `SetUserProperties()` methods. Provide two implementations: `MixpanelClient` (uses Mixpanel HTTP API directly with fire-and-forget goroutines) and `NoopTracker` (silent no-op when `MIXPANEL_TOKEN` is empty). No external SDK dependency — just `net/http` + JSON. Services receive the tracker via setter injection (`SetTracker`), following the existing `SetShopRepo`/`SetSyncTrigger` pattern.

**Consequences:**
- Domain layer has zero vendor dependency (interface only)
- Fire-and-forget: analytics calls never block request handling
- NoopTracker enables clean dev/test without external services
- No new Go dependencies — uses stdlib `net/http` and `encoding/json`
- Setter injection avoids constructor signature changes in existing services
- Adding new events is trivial: one `tracker.Track()` call at the trigger point

---

### ADR-026: Ownership-Aware Distributed Locks via Lua Scripts
**Date:** 2026-05-05
**Status:** Accepted

**Context:**
The queue system used simple `DEL` for lock release and `EXPIRE` for lock extension, without verifying who holds the lock. In a multi-node deployment, Worker A could release Worker B's lock after slow processing. Lock steal was also non-atomic (separate release + acquire = race window). Recovery could release locks belonging to active workers on other nodes.

**Decision:**
All lock operations now use Lua scripts for atomicity:
- `ReleaseLockIfOwner`: Only DEL if Redis value matches the requesting workerID
- `ExtendLockIfOwner`: Only PEXPIRE if value matches ownerID
- `StealLock`: Atomic check-current-holder → DEL → SET NX in a single script
- `ForceReleaseLock`: Unconditional DEL retained for recovery (legitimately clearing stale locks from crashed nodes)
- `GetLockHolder`: Read current lock value for diagnostics

**Consequences:**
- Eliminates lock-release-without-ownership bugs across all multi-node scenarios
- Lock steal is now race-free (single Lua script = atomic Redis operation)
- Recovery can only force-release; workers always use ownership-aware release
- Minor performance overhead from Lua eval (negligible for lock operations at this frequency)

---

### ADR-027: Centralized Job State Transitions in Worker
**Date:** 2026-05-05
**Status:** Accepted

**Context:**
All 7 processors called `MarkCompleted` themselves after successful processing. If the DB write for `MarkCompleted` failed (network blip, timeout), the worker would then call `MarkFailed` — marking a successfully-processed job as failed. Additionally, `MarkStarted` was called before lock acquisition, causing jobs to bounce processing→pending on lock failure. Cancelled jobs were being overwritten to "failed" status.

**Decision:**
Centralize all job state transitions in the worker:
1. Lock acquired BEFORE `MarkStarted` (avoids processing→pending bounce)
2. Worker calls `MarkCompleted` on processor success (nil return)
3. Worker calls `MarkFailed` on processor failure (non-nil return)
4. Before `MarkFailed`, check `IsCancelled` — skip if already cancelled
5. Processors return nil on success instead of calling MarkCompleted
6. DB status guards: `MarkStarted` requires `status='pending'`, `MarkCompleted` requires `status='processing'`, `MarkFailed` requires `status IN ('pending','processing')`

**Consequences:**
- Single point of control for state machine transitions
- DB failures on completion don't corrupt job state
- Cancelled jobs are never misclassified as "failed"
- Processors are simpler (no repo dependency for status changes)
- Status guard prevents concurrent workers from double-transitioning a job

### ADR-028: Graceful Shutdown Recovery (Leave Processing, Don't Fail)
**Date:** 2026-05-05
**Status:** Accepted

**Context:**
On Ctrl+C, `processor.Process(ctx, payload)` returns `context.Canceled`. The worker was marking these jobs `failed` — a terminal state that recovery ignores. Jobs interrupted by shutdown never restarted.

**Decision:**
When `ctx.Err() != nil` (shutdown signal), skip `MarkFailed`. Leave the job in `processing` state with heartbeat deleted and lock released. On next boot, `RecoverOnStartup` finds it (no heartbeat = stale) and re-enqueues immediately.

**Consequences:**
- Graceful shutdown → instant recovery on next boot
- No data loss from transient restarts/deployments
- Initial heartbeat written synchronously after lock (prevents steal race during the window)
- Recovery skips child jobs if parent is also recovered (parent recreates them fresh)

### ADR-029: event_sync in Wave 2 (Subscription Dependency)
**Date:** 2026-05-05
**Status:** Accepted

**Context:**
`EventProcessor` iterates subscriptions to get shop GIDs and calls `FetchAppEvents` per shop. Subscriptions are only created during `transaction_sync` (ledger rebuild). Running event_sync in Wave 1 (parallel with transaction_sync) always produces 0 events.

**Decision:**
Move event_sync from Wave 1 to Wave 2. Wave 1 = [transaction_sync, review_sync]. Wave 2 = [event_sync, snapshot_sync, status_sync, store_sync].

**Consequences:**
- event_sync correctly finds subscriptions after ledger rebuild
- Wave 1 is smaller (2 jobs) but transaction_sync dominates runtime anyway
- Future: can move event_sync back to Wave 1 by removing subscription dependency (fetch all events without shop filter)

---

### ADR-030: CQRS Read Models for Revenue API
**Date:** 2026-05-06
**Status:** Accepted

**Context:**
The Revenue API exposes subscription and usage status via external API key auth. Initially, read model tables (`api_subscription_status`, `api_usage_status`) were created but never populated — `ReadModelBuilder.RebuildForApp()` existed but was never called from the sync pipeline.

**Decision:**
Wire `ReadModelBuilder` as a non-fatal post-sync step in both sync paths:
- **Queue path:** `TransactionProcessor` calls `ReadModelBuilder.RebuildForApp()` after ledger rebuild via `WithReadModelBuilder()` setter
- **Direct path:** `SyncService` calls it after ledger rebuild via `WithReadModelBuilder()` setter
- **Admin safety net:** `POST /api/v1/admin/apps/{appID}/rebuild-read-model` allows manual triggering
- Read model errors are logged but do not fail the sync

**Consequences:**
- Revenue API endpoints now return real data after every sync
- Non-fatal: sync succeeds even if read model population fails
- Admin endpoint provides manual recovery without re-running full sync
- Two wiring points in main.go (sync service + admin handler)

---

### ADR-031: Dual Subscription Identity (ShopifyGID + StableDomainKey)
**Date:** 2026-05-06
**Status:** Accepted

**Context:**
Shopify subscriptions get a new GID on every reinstall. When a store uninstalls and reinstalls an app, the old subscription is cancelled and a new one is created with a different `shopify_gid`. This makes it impossible to track churn-return patterns across reinstalls using the GID alone.

**Decision:**
Introduce dual identity for subscriptions:
- `shopify_gid`: The real Shopify subscription GID, mapped from Partner API `chargeId` field on `AppSubscriptionSale` transactions. Changes on reinstall.
- `stable_domain_key`: Deterministic key `lg_sub_` + SHA1(`myshopify_domain`). Survives reinstalls because it's derived from the store's domain, which is permanent.

Migration 000035 adds the `stable_domain_key` column to the `subscriptions` table.

**Consequences:**
- Enables future churn-return analysis (same domain, different GID = reinstall)
- `shopify_gid` now contains the real Shopify GID (previously it was a synthetic key)
- `stable_domain_key` is computed deterministically — no external lookup needed
- SHA1 is used for compactness, not security (domain names are not secret)

---

### ADR-033: ON CONFLICT Includes app_id for Transaction Upsert
**Date:** 2026-05-07
**Status:** Accepted

**Context:**
The transaction upsert (`ON CONFLICT (shopify_gid)`) did not update `app_id` when a conflicting row existed. If a Shopify app is deleted and re-created, its internal `app_id` changes but the underlying transaction GIDs remain the same. The upsert would keep the stale `app_id`, causing orphaned transactions that don't appear under the new app.

**Decision:**
Include `app_id = EXCLUDED.app_id` in the `ON CONFLICT ... DO UPDATE SET` clause for both `Upsert()` and `UpsertBatch()` in `transaction_repository.go`. This ensures the transaction is always associated with the currently-syncing app.

**Consequences:**
- Transactions are correctly re-parented when an app is re-created with the same Shopify GID space
- No data loss — all other fields were already being updated on conflict
- Idempotent: re-running the same sync produces the same result
- No migration needed — query-only change

---

### ADR-032: Daily Catch-Up Sync with Configurable Lookback
**Date:** 2026-05-07
**Status:** Accepted

**Context:**
The queue-based sync system runs full syncs on a 12-hour schedule, but if a sync fails, the server is restarted, or the scheduler misses a window, recent transactions can go unsynced until the next full cycle. For a revenue intelligence platform, even a few hours of missing data is problematic — risk states and MRR calculations become stale. A lightweight mechanism is needed to fill these gaps without the overhead of a full 12-month ledger rebuild.

**Decision:**
Add a daily catch-up sync that enqueues `transaction_sync` + `event_sync` jobs with a short lookback window (default 2 days) for all active apps. Key design choices:

1. **`LookbackDays` on `SyncJobPayload`** — backward-compatible field (0 = default 1-month window). `TransactionProcessor` uses it when > 0 to narrow the fetch window.
2. **`DailyCatchupScheduler`** — follows the `NotificationScheduler` pattern: checks every 15 minutes, fires at a configurable UTC hour (default 3 AM), tracks `lastRunDate` to prevent double-runs.
3. **Selective job types** — only `transaction_sync` + `event_sync`, not a `full_sync`. Snapshots, status, store, and review syncs are unnecessary for a 2-day window.
4. **Duplicate-safe** — `EnqueueCatchupSync` silently skips apps that already have an active job of the same type (uses existing duplicate detection).
5. **Admin + internal endpoints** — `POST /api/v1/admin/sync/daily-catchup?lookback_days=N` for manual trigger; `POST /api/v1/internal/sync/daily-catchup` for Cloud Scheduler.

**Consequences:**
- Fills data gaps from missed or failed syncs without full 12-month rebuild
- 2-day lookback is cheap (few API pages vs hundreds for full sync)
- Runs at 3 AM UTC by default — off-peak for most Shopify partners
- Does not replace the full sync scheduler — complementary mechanism
- `RunOnce(ctx, lookbackDays)` enables manual/admin-triggered catch-ups with custom windows
- Internal endpoint enables Cloud Scheduler integration for serverless environments (Cloud Run)

---

### ADR-034: Organizations as Top-Level Data-Owning Entity
**Date:** 2026-05-07
**Status:** Accepted

**Context:**
LedgerGuard currently uses a single-user model where partner accounts, billing, and API keys are owned by individual users. App developers often work in teams — co-founders, VAs, bookkeepers need access to the same data. A multi-user model is needed without breaking the existing single-user flow.

**Decision:**
Introduce `organizations` as the top-level data-owning entity. Key design choices:

1. **Organizations own data, not users** — `partner_accounts`, `billing_subscriptions`, and `api_keys` get `org_id` columns. Data is accessed through org membership.
2. **Multi-org support** — A user can belong to multiple organizations (e.g., freelancer managing apps for different companies). The `X-Org-Id` header or auto-selection (when user has exactly 1 org) determines the active org.
3. **Three roles** — OWNER (full control), ADMIN (manage members/apps/sync), VIEWER (read-only). Role hierarchy: OWNER > ADMIN > VIEWER.
4. **Member lifecycle** — INVITED → ACTIVE → SUSPENDED → REMOVED. Suspended members cannot access data but still count toward plan limits.
5. **Plan-based limits** — FREE=1 member, STARTER=3, PRO=10. Pending invitations count toward limits.
6. **Zero-downtime migration** — Add nullable `org_id` first, backfill existing users into personal orgs, then make NOT NULL.
7. **Org-scoped audit log** — Separate from user-level audit log. Records member lifecycle events, sync triggers, setting changes.
8. **Org-level webhooks** — STARTER+ plans can configure a webhook URL with HMAC-SHA256 signing.
9. **SSO/SAML** — PRO only, stored as JSONB config on the organization.

**Consequences:**
- Existing single-user flow works unchanged (auto-created personal org, auto-selected)
- New middleware (`OrgContextMiddleware`) resolves org context on every request
- All data access routes become org-scoped via membership check
- Migration 000036 creates 4 new tables and adds 3 `org_id` columns
- Plan tier moves from `users` to `organizations` table (after backfill)
- API keys become org-scoped: any org member with ADMIN+ can manage

---

### ADR-035: Org-Scoped Data Access via resolvePartnerAccount + FindByOrgID
**Date:** 2026-05-08
**Status:** Accepted

**Context:**
ADR-034 introduced organizations but all 26 data endpoint call sites still resolved partner accounts via `FindByUserID`. Multi-org data isolation was not enforced.

**Decision:**
1. **`resolvePartnerAccount(r, partnerRepo)` helper** — centralized function that tries org-based lookup first (`FindByOrgID`), falls back to user-based (`FindByUserID`). Located in `app_lookup.go`.
2. **`FindByOrgID` on repository** — new method `WHERE org_id = $1` for org-scoped queries.
3. **OrgContextMW on data routes** — added to `/apps/*`, `/sync/*`, `/metrics/aggregate`, `/integrations/shopify/status`. Guarded with `if cfg.OrgContextMW != nil` for backward compatibility.
4. **Backend org persistence** — `selected_org_id` stored in `user_preferences` table (migration 000038), accessed via `GET/PUT /api/v1/user/preferences/selected-org`. Persists across devices/logins.
5. **Not changed** — background jobs (`sync_service.go`, schedulers) continue using `GetAllIDs`/`FindByID` since they have no HTTP context.

**Consequences:**
- Existing single-user flow works unchanged (OrgContextMW auto-selects single org)
- Multi-org users must pass `X-Org-Id` header or use URL param
- All data queries now flow through org membership verification
- Selected org persists server-side (no client-only storage needed)

### ADR-036: UUID-First App Identification (Deprecate Numeric Shopify IDs)
**Date:** 2026-05-08
**Status:** Accepted

**Context:**
Every API request paid a "translation tax": frontend sent numeric Shopify app ID (e.g., "5001") → backend constructed GID string (`gid://partners/App/5001`) → `FindByPartnerAppID()` (compound index) → finally got UUID for actual queries. Additionally: 5 duplicate lookup helpers, 4 duplicate GID prefix constants, numeric IDs are sequential/guessable, and `SyncStatusProvider` maintained a separate `_idToUuid` mapping hack.

**Decision:**
1. Frontend uses `ShopifyApp.id` = UUID (from `json['uuid']`), `shopifyId` for display only.
2. Backend `resolveAppFromRequest()` accepts UUID only — direct `FindByID()` (primary key lookup).
3. Numeric Shopify IDs kept only for: display labels, Shopify Partner API calls, Revenue API external consumers.
4. Auth/ownership checks handled by router-level middleware, not in `resolveAppFromRequest()`.

**Consequences:**
- Every app-scoped endpoint is one PK lookup instead of GID construction + compound index query
- ~200 lines of duplicate lookup code deleted
- Non-UUID app IDs in URL now return 400 "invalid app ID format"
- External Revenue API consumers unaffected (separate handler with its own GID lookup)

### ADR-037: Plan-Gated App Limits (STARTER=1, PRO=Unlimited)
**Date:** 2026-05-08
**Status:** Accepted

**Context:**
With organizations and plan tiers (FREE, STARTER, PRO) established in ADR-034, needed to enforce app limits per plan tier. Multi-app portfolio features ("All Apps" aggregate views) are only valuable for users with multiple apps.

**Decision:**
1. `Organization.MaxApps()` — domain entity method returns 1 for FREE/STARTER, 0 (unlimited) for PRO.
2. `SelectApp` handler checks app count vs limit, returns 403 if exceeded.
3. Frontend mirrors logic: `OrganizationModel.maxApps`, `isPro`, `canViewAllApps` helpers.
4. "All Apps" aggregate filter removed from 6 per-entity screens (subscriptions, stores, risk, earnings, transactions, events) — single-app context always.
5. "All Apps" gated behind PRO on Dashboard and Analytics screens only.
6. Partner Connect screen disables excess checkboxes for STARTER users with upgrade prompt.

**Consequences:**
- STARTER users see app-switcher dropdown, never "All Apps" option
- PRO users get portfolio-level KPIs on Dashboard/Analytics
- Partner Connect enforces limit at selection time, not just backend

---

### ADR-039: Forecasting Model Selection (Linear + Exponential)
**Date:** 2026-05-09
**Status:** Accepted

**Context:**
Revenue forecasting needed for the Analytics Forecasting tab. Must handle various MRR trajectories (growing, flat, declining) and provide confidence bands.

**Decision:**
Implemented two forecasting models in `ForecastingEngine`:
1. **Linear Regression (OLS)**: Fits ordinary least-squares line through daily MRR values. Simple, interpretable, works well for steady growth. Confidence bands: ±15%.
2. **Holt's Exponential Smoothing**: Double exponential smoothing with level + trend components. More responsive to recent changes. Alpha parameter (0.1–0.9, default 0.3) controls smoothing factor. Confidence bands widen over time (5% + 2%/month).

Both require minimum 90 data points. Frontend provides a toggle (SegmentedButton) to switch between models, which re-fetches from the API.

**Consequences:**
- Users can choose the model that best fits their revenue pattern
- Linear is the default (more conservative, easier to understand)
- Exponential responds faster to trend changes but can overfit to noise
- Confidence bands give visual indication of forecast uncertainty
- No database storage needed — forecasts computed on-demand from daily snapshots

---

### ADR-040: AppComparison Model for Multi-App Analytics
**Date:** 2026-05-09
**Status:** Accepted

**Context:**
The Multi-App analytics tab used `ShopifyApp` model (with installCount, avgRating) for display, but the backend aggregate API returns different fields (mrrCents, atRiskCents, subscriptionCount, renewalRate). Needed a clean separation.

**Decision:**
Created `AppComparison` model in `analytics_model.dart` matching the backend `AppMetricsSummary` response shape. In demo mode, mock `ShopifyApp` data is converted to `AppComparison` objects. This removed the dependency on `mockApps` and `mockSubscriptions` imports for the live data path.

**Consequences:**
- Clean type separation: `ShopifyApp` for app management, `AppComparison` for analytics comparison
- Multi-app tab now shows relevant metrics (MRR, at-risk, subscriptions) instead of install counts/ratings
- Demo mode still works by converting mock data to the same model

---

### ADR-041: Single Daily Table with Query-Time Downsampling
**Date:** 2026-05-09
**Status:** Accepted

**Context:**
`BackfillHistoricalSnapshots` was changed from monthly to daily granularity so users get ~365 daily snapshots on first sync (forecasting needs 90+). This raised questions: should we have separate daily/weekly/monthly tables? How to optimize the O(365*n) backfill? How should the UI consume different granularities?

**Decision:**
**No new tables.** 365 rows/year/app is trivial for PostgreSQL. Weekly and monthly views are derived at query time using `DownsampleSnapshots()` which picks the last snapshot in each period (end-of-week or end-of-month). A new `GET /api/v1/apps/{appID}/metrics/trend?granularity=weekly` endpoint and GraphQL `metricsTrend(granularity: WEEKLY)` parameter expose this to consumers.

**Why NOT separate tables:**
- Dual-write complexity (sync must write to 2-3 tables, failures create inconsistencies)
- CLAUDE.md mandates daily as the atomic unit ("Store daily snapshot")
- No storage pressure (365 rows/year is negligible)
- Schema changes require migrations for minimal benefit

**Backfill optimization:** Sorted transactions once O(n log n), then pointer-based advancement — each transaction visited exactly once. Combined with `UpsertBatch` for batch DB writes (365 → ~7 round-trips of 50).

**Future extensibility:** If query-time downsampling becomes a bottleneck at scale (1000+ apps, 3+ years), add a `frequency` column and pre-compute weekly/monthly rollup rows in the same table. Backward compatible — all existing rows get `frequency = 'daily'`.

**Consequences:**
- Single source of truth — daily snapshots serve all granularities
- No migration needed — same table, same schema
- Backfill performance: O(n log n + 365*k) instead of O(365*n)
- Frontend Revenue tab uses weekly granularity for cleaner chart (~26 points vs ~180)

---

### ADR-042: Three-State HTTP Error Model for DB Outages
**Date:** 2026-05-18
**Status:** Accepted

**Context:**
When Postgres was unreachable, the auth middleware returned HTTP 500 and `app_lookup.go` returned HTTP 404 for all errors. The frontend treated 404 as "no data" and 500 as a generic error, causing silent $0 dashboards and false onboarding wizards instead of informing the user about a service outage.

**Decision:**
Implement a three-state HTTP error model:
- **404** — Resource genuinely not found (sentinel errors `ErrPartnerAccountNotFound`, `ErrAppNotFound`)
- **503** — Backend service unavailable (DB connection errors, timeouts)
- **500** — Application bugs / unexpected errors

Auth middleware and `app_lookup.go` use `errors.Is()` against sentinel errors to distinguish 404 from 503. Frontend intercepts 503 at the **AppShell level** (not per-screen) to show a global "Service Temporarily Unavailable" UI with auto-retry.

**Alternatives rejected:**
- Per-screen 503 handling — required changes to every screen; shell-level is DRY
- Retry at API client interceptor level — too aggressive, retries every request silently
- Health-check polling — adds complexity; auto-retry on user action is simpler for MVP

**Consequences:**
- Clear user feedback when backend is down instead of misleading empty states
- Auto-retry (3× at 15s) recovers automatically when DB comes back
- All existing test mocks updated to use sentinel errors — prevents future regressions
- Shell-level intercept means zero changes needed when adding new screens
- Forecasting still uses raw daily data (unchanged)

---

### ADR-043: Migrate Backend off GCP to Hetzner (Co-Host on checkoutmate VPS)

**Date:** 2026-07-26
**Status:** Deployed — co-host POC live at https://api.ledgerspear.com (2026-07-26); GCP decommissioned

**Context:**
GCP staging (`ledgerspear`) cost ~₹2000/mo, dominated by an always-on Serverless VPC Access connector (min 2× e2-micro, ~₹1,100) plus an always-on Cloud SQL `db-f1-micro` (~₹800). The VPC connector existed only because Cloud SQL was private-IP-only — a cost with no analog on a single-box setup. Cloud Run itself (min-scale 0) was ~₹0.

**Decision:**
Move the Go backend to a Hetzner VPS running Docker Compose (postgres + redis + api + nginx + certbot), modeled on the proven checkoutmate deployment. **Roll out as a POC by co-hosting on the existing, near-idle checkoutmate VPS** (`46.224.203.174`), then graduate to a dedicated CX22.

Backend domain is **api.ledgerspear.com** (the owned domain; `ledgerguard.com` is parked on Afternic — not owned). Frontend stays on Firebase Hosting. The Go backend already reads all config from env vars, so no code changes were needed.

**Isolation for the co-host:** own containers (`ledgerguard-*`), volumes (`lg_*`), and internal network; joins checkoutmate's docker network only so its nginx can proxy; memory-limited (api 768m / pg 512m / redis 256m); host given a 2 GB swapfile (previously none). The only change to checkoutmate is two additive nginx server blocks + one cert.

**Alternatives rejected:**
- Dedicated Hetzner box now — cleaner isolation, but +€3.79/mo and slower to prove out; deferred to post-POC.
- Hetzner Managed Postgres (~€16/mo) — self-hosted Docker Postgres is cheaper and matches checkoutmate.
- Stay on GCP but drop the VPC connector (Direct VPC egress) — still pays for Cloud SQL + Cloud Run; Hetzner is ~80% cheaper overall.

**Consequences:**
- Hosting drops ~₹2000/mo → ~₹0 extra during POC (co-hosted), ~₹360/mo on a dedicated box later.
- Shared blast radius with checkoutmate production during POC — mitigated by mem limits + swap.
- Cost is env-based + Dockerized, so graduating to a dedicated box is copy-`.env` + `up -d` + DNS repoint (no lock-in).
- Scaffolding: `docs/HETZNER_MIGRATION_PLAN.md`, `docker-compose.prod.yml` (standalone), `deploy/cohost/` (co-host variant).
- Follow-ups: rotate the OpenAI key; repoint frontend prod to api.ledgerspear.com; update Shopify Partner app redirect URI; tear down GCP once verified.

### ADR-044: subscriptions.activated_at — Real Business Start Date, Distinct from created_at

**Date:** 2026-07-27
**Status:** Implemented (migration 000043)

**Context:**
The ledger rebuild (`LedgerService.RebuildFromTransactions`) is a deterministic hard-delete + re-insert of all subscriptions on every sync. `entity.NewSubscription()` sets `CreatedAt = time.Now()`, and the rebuild never overrode it — so `subscriptions.created_at` was the **record-created / ingestion timestamp** (≈ last sync), identical across an app's subs, not the real subscription start. Three reports misused `created_at` as a "subscription start" proxy: **Net-New Subscriptions** (new = created in range), **MRR** (new-MRR movement), and **Retention Cohorts** (cohort month). With live data they collapse (all subs look "new"/one cohort on the sync day). Surfaced by the Net-New PR review; user confirmed `created_at` should remain the record-created date by convention.

**Decision:**
Add a dedicated nullable `activated_at TIMESTAMPTZ` business-date column. The rebuild sets it to the **earliest RECURRING charge date** — `buildSubscriptionFromTransactions` computes `MIN` over recurring txs of (CreatedDate → TransactionDate), matching migration 000043's backfill `MIN(COALESCE(created_date, transaction_date))` exactly so the two paths always agree. `created_at` keeps its record-created semantics untouched. A domain method `Subscription.StartDate()` returns `ActivatedAt` when set, else falls back to `CreatedAt` (backward-compatible). Net-New / MRR / Cohorts now key off `StartDate()`. Migration 000043 backfills existing rows from the earliest recurring transaction per (app, store).

**Alternatives considered:**
- Repurpose `created_at` to the earliest charge date — rejected: overloads one column with two meanings and corrupts record-created semantics other code relies on.
- Derive the start at the report layer (join subs→transactions per report) — rejected: leaves MRR + Cohorts still buggy and duplicates logic across reports.

**Consequences:**
- One column fixes all three reports consistently; `StartDate()` fallback keeps pre-backfill rows working.
- Deploy runs migration 000043 (schema v42→v43) — NOT rebuild-only.
- Related: the Net-New churn count now falls back to `UpdatedAt` when a churned sub has no charge date (cancelled before first charge), so churn isn't silently undercounted.

### ADR-045: Active Customers headline — Live subscription count, not the daily snapshot

**Date:** 2026-07-29
**Status:** Implemented

**Context:**
The Active Customers report (Customers · Archetype A) rendered a headline "Active Customers" that disagreed with its own "Active by plan" table on live data: **1016** (headline) vs **926** (table sum), a 90-sub gap. Root cause: the KPI row mixed two data sources. The headline (and the trend line) were sourced from the **latest in-range daily snapshot** (`snapshotActiveCount = TotalSubscriptions − ChurnedCount`), while the plan table, New, Churned and Net-Change were all computed from the **current live `subscriptions` rows** (`RiskState != CHURNED`). Because the snapshot's per-day risk bucketing (`MetricsEngine.ComputeAllMetrics`) drifts from the current stored `RiskState`, the two sources diverge whenever the latest snapshot's active tally ≠ the live non-churned count. Users sum the table and expect it to equal the big number.

**Decision:**
Source the Active Customers headline from the **live non-churned count**, taken as the **sum of the per-plan breakdown** so the big number *always* reconciles with the "Active by plan" table (and with New/Churned/Net, which are already live). The daily-snapshot series now feeds the **trend line only**. `buildActiveCustomersReport` no longer takes `snapshots` and no longer overrides the live count with `latestSnapshot(...)`.

**Alternatives considered:**
- Keep the snapshot headline and reconcile the table to it — rejected: snapshots store no per-plan breakdown, and the snapshot data is itself suspect (see below).
- Label the headline "as of <snapshot date>" and the table "current" — rejected: papers over an internal inconsistency instead of removing it.

**Consequences:**
- Headline == plan-table sum == New/Churned/Net basis; the report is internally consistent and matches the wireframe intent ("paying subscriptions (Safe + at-risk)").
- Trade-off: the trend line's last point may sit slightly above/below the headline until the deeper issue is fixed — the snapshot pipeline records more active subs (1016) than the live table holds non-churned (926). That **snapshot-vs-live divergence is a separate data-pipeline bug** affecting every snapshot-based report (MRR, Risk) and is tracked for follow-up, not resolved here.

### ADR-046: Full-history sync — remove testing caps, fetch from the beginning

**Date:** 2026-07-29
**Status:** Implemented

**Context:**
Three "testing" shortcuts were throttling how much data the pipeline ingested and rebuilt, making reports render sparse/short with live data:
- **Transaction fetch defaulted to a 1-month trailing window** (`transaction_processor.go`, `now.AddDate(0,-1,0)` marked `(testing)`) on a full sync — not from the app's start. (The Active Customers trend starting exactly ~30 days back was a direct symptom.)
- **Ledger rebuild + snapshot backfill read only a 12-month window** (`ledger_service.go`, `snapshot_processor.go`, `sync_service.go`), so even stored older data wasn't rebuilt.
- **Event + status processors were dev-capped to the first 10 subscriptions** (`event_processor.go`, `status_processor.go`, "revert for production"), starving the Installs/Activation/Uninstall reports and status enrichment.

CLAUDE.md §8 documented a "12-month window" that the code didn't even honor (fetch was 1 month).

**Decision:**
Fetch and rebuild an app's **entire history from the beginning**. Introduce a single domain-layer floor `service.SyncHistoryStart` (= 2010-01-01 UTC — an arbitrary early date comfortably before any app's first sale, so no real transaction is truncated; cursor pagination + the Partner API `createdAtMin` filter make it resolve to "all transactions" for the fetch, and it selects all stored rows for the DB rebuild/backfill reads). Use it as the `from` for: the full-sync transaction fetch (`LookbackDays==0` branch), `RebuildFromTransactions`, `BackfillHistoricalSnapshots` (snapshot_processor + legacy sync_service), and the Revenue-API usage read-model rebuild (`read_model_builder.go`, which also runs inside every sync). Remove both 10-subscription dev caps. The incremental **daily catch-up** keeps its small `LookbackDays` delta (2 days) — a legitimate top-up, not a cap; transactions are upserted immutably so history accumulates.

**Alternatives considered:**
- Derive the floor from the app's first install/transaction — rejected: circular (need to fetch to know), and a fixed early floor is simpler and equivalent (no data exists before an app's first sale).
- Keep a 12-month window — rejected: the user is at the testing/data-completeness stage and wants full history for reports and reconciliation.

**Consequences:**
- Full syncs are heavier (more Partner API pages, more daily snapshots for long-lived apps) — intended; rate limiting is handled by the per-partner token bucket.
- Trends/cohorts/funnels now span the app's real lifetime instead of ~30 days.
- Removed dead `filterTransactionsUpTo` (unused after the backfill's pointer-advance rewrite). Test: `TestLedgerService_RebuildFromTransactions_UsesFullHistory` pins the rebuild querying from `SyncHistoryStart`.
- Removing the cap means the per-shop event/status loops now span the whole account, so their pre-existing swallowed-error `continue` became a silent partial-sync risk (a token expiring mid-run would drop many shops yet still report success). Hardened: both processors now count per-shop failures, log a WARNING summary, and surface the failed count in the final progress message; the status processor's previously silent upsert-error path now logs. (Full hard-fail-on-threshold left as a future decision.)
- Related follow-up still open: event ingestion is still sourced **per-subscription** (misses installs by never-subscribed stores) — see future.md; the dev-cap half is now resolved.

### ADR-047: Partner API app.events — forward-paginate (fix `last`-without-`before`)

**Date:** 2026-07-30
**Status:** Implemented

**Context:**
`FetchAppEvents` queried `app.events(shopId: $shopId, last: 100)` to grab the most-recent events. The Shopify Partner API rejects `last` without a `before` cursor: `graphql error: Using last without before is not supported`. This failed **every** per-shop event fetch in both `EventProcessor` and `StatusProcessor`, so `app_events` was never populated and status was never enriched — starving the Installs, Uninstall Context, and Activation reports of data. It stayed invisible until ADR-046's cap-removal + failure-surfacing made the per-shop errors loud in the logs.

**Decision:**
Forward-paginate: `events(shopId: $shopId, first: 100, after: $cursor)` with `pageInfo { hasNextPage endCursor }`, looping until `hasNextPage` is false (safety-bounded at 1000 pages). This collects EVERY event for a shop — installs, subscription-charge accepts, and the recent status-deciding events — which is more correct than the old `last: 100` intent anyway (a busy shop's recent events are no longer missed). `GetLatestSubscriptionStatus` already sorts by `OccurredAt` desc, so page order is irrelevant.

**Consequences:**
- Event fetch works; app-events populate; Installs/Uninstall/Activation reports get real data after a resync.
- Slightly more API calls for shops with >100 events (rare); rate-limited by the per-partner token bucket.
- Tests: `TestFetchAppEvents_PaginatesForwardWithFirstAfter` (asserts no `last:`, uses `first: 100`, follows the cursor across pages) + `TestFetchAppEvents_SinglePageStops`.

### ADR-048: subscription shopify_gid unique PER APP, not globally

**Date:** 2026-07-30
**Status:** Implemented (migration 000045)

**Context:**
`subscriptions.shopify_gid` (and the CQRS read model `api_subscription_status.shopify_gid`) were **globally** UNIQUE. But the same Shopify `AppSubscription` GID can appear under more than one `app_id` — e.g. two LedgerGuard app records pointing at the same Partner app (an AppSubscription GID is unique to a Shopify app, so a shared GID across two LG apps means they resolve to the same Partner app). The ledger rebuild's `Upsert ... ON CONFLICT (shopify_gid) DO UPDATE` had no `app_id` in the conflict target or the SET, so when app A's rebuild inserted a subscription whose GID already existed under app B, it silently **UPDATED app B's row** (keeping B's `app_id`) instead of inserting — with **no error**. A "completed" full sync therefore dropped real subscriptions: app `a4d7dfd1…` was missing **88** active, long-lived paying stores (45–63 recurring charges each, 2021→2026) whose GIDs were held by app `b2c81cf9…`. Diagnosed via DB queries: 0 within-app GID collisions, but the missing domains existed under a different `app_id` with real GIDs.

**Decision:**
Scope uniqueness per app: `UNIQUE (app_id, shopify_gid)` on `subscriptions`, and a `(app_id, shopify_gid)` unique index on `api_subscription_status`; change both Upserts to `ON CONFLICT (app_id, shopify_gid)`. Each app now owns its rows independently; one app's rebuild can't clobber another's. Migration 000045 (schema v44→v45).

**Consequences:**
- After deploy + resync, app `a4d7dfd1…` recovers its full subscription set (~2917 vs 2829).
- **Root cause upstream:** the two app records almost certainly point at the SAME Partner app (they share AppSubscription GIDs) — a duplicate/overlapping app record that should be reconciled/removed separately; the per-app constraint is the correct multi-tenancy fix regardless.
- `SubscriptionRepository.FindByShopifyGID(gid)` (webhook paths) still assumes a globally-unique GID — now it may match >1 app's row; threading app context there is a follow-up.
- Transactions also use a global `ON CONFLICT (shopify_gid)`; a shared tx GID across apps could bounce similarly — separate follow-up (tracked).

### ADR-049: Prune Docker build cache + dangling images on every backend deploy

**Date:** 2026-08-03
**Status:** Adopted (deploy-command + docs change; no code)

**Context:**
The backend redeploys with `docker compose … up -d --build` on the shared Hetzner VPS (co-hosted with checkoutmate, ~75 GB disk). Each `--build` leaves orphaned **build cache** and a **dangling (`<none>`) image** as the tag moves to the new build. Left unattended these accumulate until the disk fills — checkoutmate hit ~56 GB / 78% disk over 20+ deploys before fixing it. LedgerGuard was heading the same way (disk climbing, "previous build images taking space").

**Decision:**
Append `docker builder prune -f && docker image prune -f` to the documented redeploy command (`deploy/cohost/README.md` "Redeploy", CLAUDE.md). Mirrors checkoutmate's fix. One-time reclaim uses the same two commands. Explicitly **not** `docker system prune -af`: its `-a` removes every image not referenced by a *running* container, which on this shared box can delete a stopped service's base image.

**Consequences:**
- Each deploy leaves ~0 orphaned cache + no dangling images; disk stays flat.
- `image prune` (no `-a`) only removes untagged images, so no running/tagged image of either co-hosted project is at risk; safe to run on the shared box.
- Deferred safety net (as in checkoutmate): a `daemon.json` build-cache GC ceiling if the deploy-time prune is ever skipped — logged in future.md.

### ADR-050: Structured logging = zap + ecszap (alternatives not evaluated)

**Date:** 2026-09-27 (decision), recorded 2026-12-16
**Status:** Adopted (shipped — PR #99)

**Context:**
The backend logged through the Go stdlib `log` package (~376 `log.Printf`/`Println` sites,
grep-counted) with no structured logger and no correlation id, so a log line could not be
filtered by app, org, or request. Fixing that required picking a structured logging library
and an on-the-wire field schema.

**Decision:**
Use **zap v1.27.0** with the **`go.elastic.co/ecszap` v1.0.2** encoder, wired in
`internal/infrastructure/logging`, so emitted fields are ECS-shaped (`@timestamp`,
`log.level`, `message`, `service.name`, `service.version`).

**Why, recorded honestly:** chosen for **parity with the `zoko-logs` stack already running on
this machine** — the same Elasticsearch + MCP arrangement that already works there (see
ADR-051). zap was the familiar default; **ECS follows from the store being Elasticsearch**,
not from a property of the logger.

**Alternatives were NOT evaluated at decision time.** Recorded so a future reader knows how
much weight this decision can bear. The option space, for whenever it is revisited:
- **`log/slog`** (Go stdlib since 1.21; this module is on go 1.25, `go.mod:3`) — satisfies
  the same need with **zero dependencies**, and is unused anywhere in this tree. This is the
  alternative a reviewer will raise first, and it has no recorded counter-argument.
- zerolog / logrus — not considered.

**Consequences:**
- Field names match the Phase-2 Elasticsearch index template by construction, so the shipper
  (`docs/LOGS_MCP_SETUP.md` Phase 3) stays a dumb pipe with no translation layer.
- Two third-party dependencies where the stdlib would do, and **`ecszap` maintenance lags
  zap** — smoke-test its output on upgrades.
- `zap.RedirectStdLog` (installed in `Init`) bridges the **stdlib package-global** logger
  only. A dependency holding its own `log.New(...)` is not bridged — chi's access logger does
  exactly that, which is why an unstructured access line still escapes the pipeline. See
  `docs/derivations/logging-and-log-search.md`, centrepiece category 6.
- The domain layer may not import zap (CLAUDE.md §3), so its breadcrumbs stay on stdlib `log`
  and reach the stream only via the bridge — losing `request_id`. That trade is a direct
  consequence of this ADR; it is derived in full in the derivation above.

### ADR-051: Log store = single-node Elasticsearch + Vector + MCP over SSH (parity choice)

**Date:** 2026-09-27 (decision), recorded 2026-12-16
**Status:** Accepted, **not deployed** — Phase 1 is built but unmerged (PR #108); Phases 2, 3
and 5 are unbuilt. The host it targeted was lost (`docs/DISASTER_RECOVERY.md`).
**ADR-052 proposes an additional, env-gated Postgres sink that complements this entry** — it
does not replace it. Vector tails stdout, so the two paths are independent and both can run;
see ADR-052 for why `LOG_SINK` selects sinks rather than designs.

**Context:**
There was no centralized log store: structured JSON went to Docker's `json-file` driver and
was read with `docker logs` on the shared Hetzner box. That gives no search, no history past
container restarts, and no way for Claude to answer questions from real logs.

**Decision:**
Stand up **single-node Elasticsearch 8.15.3** bound to `127.0.0.1:9200` only, a **Vector**
shipper reading the api container's Docker logs, and the
**`@elastic/mcp-server-elasticsearch` MCP server pinned at 0.1.1**, reached over an **SSH
tunnel** with a read-only, index-scoped API key. Phase order is fixed 1→5 and retention +
mappings (Phase 2) must land before any document is indexed.

**Why, recorded honestly:** **parity with the existing `zoko-logs` setup** — the same stack is
already running and understood on this machine, and its MCP server already works
(`docs/LOGS_MCP_SETUP.md:3-8`). Operational familiarity was the deciding factor, not a
technical property of Elasticsearch.

**Alternatives were NOT evaluated at decision time.** The option space for a revisit:
- **Store:** Loki (far lighter for a shared box), ClickHouse, or simply logrotate + a nightly
  off-box copy — all satisfy "a store that outlives the container". ES is the heaviest option
  on a box already capped for RAM.
- **Shipper:** Filebeat, Fluent Bit, Promtail.
- **Access path:** Tailscale or WireGuard instead of an SSH tunnel. SSH was in practice forced
  by an unstated constraint — *add no new daemon to the shared box* — not by the security
  requirement, which several options meet.

**Consequences:**
- ES heap is capped at 512 MB with `mem_limit: 1200m` on a box shared with checkoutmate; the
  15-day ILM delete exists to stop log volume filling a disk that is **not only ours**.
- **The basic self-generated license excludes Watcher**, so log-based alerting is not
  available from this stack — ElastAlert2 would be another container on the same constrained
  box. This pushes ops alerting toward DB-state queries instead; see the ops-alerting entry in
  `future.md`.
- The read-only API key scopes to **indices, not tenants**: anyone who can query the store
  reads every org's lines. `org_id` is a convenience filter, not an isolation boundary.
- Three sites currently log plaintext email addresses, so shipping Phase 3 as specified would
  make the store a searchable email index — decide before it ships (`future.md`, PII item).
- MCP server pin is load-bearing: 0.2.0+ requires the ES v9 client, which ES 8.x rejects.

### ADR-052: Additional Postgres log sink, env-gated (PROPOSED — complements ADR-051)

**Date:** 2026-12-16
**Status:** **PROPOSED — no code written.**
This **adds a sink; it does not replace ADR-051.** All three observability ADRs are part of
one plan, read in order:
- **ADR-050** — *how* logs are written (zap + ECS). **Built.**
- **ADR-051** — Elasticsearch + Vector + MCP, for searchable history. **Planned.**
- **ADR-052** — a Postgres sink **in addition**, switchable at runtime via `LOG_SINK`.

**They do not compete, and the reason is structural:** Vector feeds Elasticsearch by tailing
the container's **stdout** (`docs/LOGS_MCP_SETUP.md` Phase 3). The Postgres sink is a second
zap core teed off the same logger. Neither reads the other's output, so enabling one has no
effect on the other. `LOG_SINK` therefore selects sinks (`none` | `postgres`), it does not
select *between designs*.

*Corrected 2026-12-16: an earlier revision of this entry framed 051 and 052 as competing
options to pick between, and said to choose one when the host is rebuilt. That was wrong —
they are independent layers, and the env gate is what makes running both safe.*

**Context:**
ADR-051 chose a single-node Elasticsearch on the shared Hetzner box. It was never deployed
(Phase 1 unmerged in PR #108, Phases 2/3/5 unbuilt) and the host it targeted was lost in
2026-09 (`docs/DISASTER_RECOVERY.md`). Re-examining it before rebuilding surfaced three
problems that are properties of the design, not of the outage:
1. **It dies with the box.** The DR lesson was "a backup on the same box dies with the box";
   logs are no different. Had the ES stack been running in 2026-09 it would have burned along
   with the evidence of what happened.
2. **Heaviest option, most constrained machine.** A JVM with a 512 MB heap on a box shared
   with another product, which already needs disk-hygiene rules (ADR-049).
3. **No alerting.** The basic self-generated licence excludes Watcher (ADR-051), so the chosen
   store cannot do the one thing an operator most wants from a log store.

A fourth consideration is a capability Postgres has and ES did not: ADR-051's read-only API key
scopes to **indices, not tenants or fields**, and three code sites log plaintext email
addresses — so that design could not expose logs for debugging without exposing customer
emails.

**Decision (proposed):**
Write structured logs to a **Postgres table** in the database LedgerGuard already runs,
**in addition to stdout**, behind an environment gate.

- **Sink is additive, never a replacement.** stdout/`docker logs` keeps working exactly as
  today (zap `zapcore.NewTee`, unused in the tree so far). If Postgres is unreachable —
  precisely the incident where logs matter most — logging degrades to today's behaviour
  instead of disappearing.
- **Gate:** `LOG_SINK=none|postgres` on `LogConfig` (`internal/infrastructure/config/config.go:26-29`),
  **defaulting to `postgres` in production** and following the `CheckRevoked: true` pattern
  (`config.go:144`) of secure/useful-by-default-with-a-kill-switch. **Not opt-in.** Unlike a
  normal feature flag, a log sink that is off does not withhold a feature — it **destroys
  data permanently**: you cannot enable it after an incident and learn what happened. An
  opt-in default reliably produces an empty store at the exact moment it is needed.
- **Schema:** one table (next migration number is **000048**), ECS JSON in a `jsonb` column,
  GIN index, plus typed/indexed columns for the correlation keys that the derivation
  establishes as load-bearing: `request_id`, `org_id`, `app_id`, `job_id`, `level`, `ts`.
- **Writes are async and batched** off the request path, bounded, and **drop rather than
  block** when the buffer is full (an alert must never be able to stall a request).
- **Retention** by a daily scheduler mirroring `AuditRetentionScheduler`
  (`internal/application/scheduler/audit_retention_scheduler.go:19-48`) — `LOG_RETENTION_DAYS`,
  defaulting to a real number (not 0), since these are operational records, not the
  compliance records that justified `AUDIT_RETENTION_DAYS=0`.
- **Access for Claude:** a Postgres MCP server pointed at a **read-only role scoped to a
  redacting view**, not the table and not the product schema. The view drops or hashes
  email fields, so log debugging cannot read customer PII — the gap ADR-051 had no answer for.

**Alternatives considered (this time they were):**
- **Keep ADR-051 (single-node ES).** Best full-text search and a proven MCP server, but all
  three problems above stand. Rejected for this box.
- **Loki + Promtail.** Much lighter than ES, no JVM. Rejected because Claude-queryability is
  the actual goal and there is no first-party Loki MCP server comparable to `@elastic`'s —
  it trades away the objective to save resources.
- **Managed off-box (Better Stack / Axiom / Grafana Cloud free tier).** Strongest resilience
  (survives host loss) and **alerting is bundled**, which fixes ADR-051's worst gap. Rejected
  for now because logs carry customer store domains and emails, and `DECISIONS.md:316` sells
  "user data never leaves our infrastructure" — shipping them to a vendor contradicts the
  product's own positioning. **Revisit if that positioning changes.**
- **Shared/external clusters belonging to another organisation.** Not an option at any price:
  LedgerGuard's logs contain third-party personal data, and placing them on infrastructure
  owned by a different company would make that company an unwitting processor with no DPA.
  Copying an architecture is fine; sharing a cluster is not.

**The option space side by side** (kept for reference — the point of retaining both 051 and 052
is that the trade-offs stay legible, not that one "won"):

| | ES on-box (051) | Postgres (052) | Loki | Managed off-box |
|---|---|---|---|---|
| New daemon to operate | Yes (JVM) | **None** | Yes | None |
| RAM cost on shared box | ~1.2 GB | **~0** | Low | **0** |
| Search quality | **Best** | Adequate | Label-based | Good |
| Claude/MCP access | **Proven server** | Generic PG server | Weak/DIY | Vendor-dependent |
| Can restrict PII from the log reader | No (index-scoped only) | **Yes (redacting view)** | No | Vendor-dependent |
| Survives host loss | No | No | No | **Yes** |
| Alerting included | **No** (basic licence) | No | Yes (Grafana) | **Yes** |
| Cost | Free | Free | Free | Free tier, then paid |
| Data leaves our infra | No | No | No | **Yes** |

Reading of the table: **no option wins outright.** ES buys search and loses resources and PII
control; Postgres buys simplicity and PII control and loses search quality; managed buys
survivability and alerting and loses data residency — which is the one thing the product's
positioning sells (`DECISIONS.md:316`). 052 is proposed because *for this box, at this volume,
with Claude-queryability as the goal*, simplicity and PII control are worth more than search
quality. Different constraints flip that.

**Consequences:**
- No new daemon, no JVM, nothing new to operate: one table in a database that is already
  running, already monitored, and already backed up.
- **The nightly `pg_dump` will balloon** unless the log table is excluded —
  add `--exclude-table-data=logs` to the DR runbook §5 backup command. Logs are not worth
  restoring; the product data is.
- **Logs die with the database.** Same single-point failure as ES-on-the-same-box, which is
  exactly why the stdout tee is non-negotiable. For true survivability, logs must leave the
  box — see the managed-service alternative.
- Not Elasticsearch-grade search: `jsonb` + GIN + `ILIKE` is adequate at single-API volume
  and will not stay adequate if volume grows an order of magnitude.
- Log writes share an instance with product data. Bounded async batching contains it; the
  `LOG_SINK=none` kill switch is the escape hatch if it does not.
- Still does not provide alerting. Ops alerting remains a separate scheduler querying
  `sync_jobs` state (see `future.md`) — and that approach is now *more* coherent, since both
  it and this read from the same database.
- **Sequencing with ADR-051:** the Postgres sink ships first — it needs only a migration and
  a config flag, and it works the moment the API boots. The ES path (PR #108 → Phases 2/3/5)
  follows when the host has room for it. Running both is the intended end state: Postgres for
  cheap always-on queryability with PII redaction, ES for search quality and history.
- If the box turns out not to have room for Elasticsearch, `LOG_SINK=postgres` alone is a
  complete, useful configuration — which is the point of making the sink independent.

### ADR-053: /admin is gated on a platform-operator allowlist, not on an org role

**Date:** 2026-12-17
**Status:** Accepted

**Context:**

`/api/v1/admin` is a cross-tenant operator surface: it lists every user, every sync job and
every billing record, and it can destroy an app's data. It was gated with
`middleware.RequireRoles(RoleAdmin, RoleOwner)` (`cmd/server/main.go`), which **cannot
deny anyone**:

- `entity.NewUser` assigns `RoleOwner` to every signup (`internal/domain/entity/user.go:36`).
- `hasRequiredRole` returns `true` for `RoleOwner` unconditionally
  (`internal/interfaces/http/middleware/role.go:35-37`).
- The `users.role` CHECK admits only `OWNER` and `ADMIN`
  (`migrations/000001_create_users_table.up.sql:18`), so there is no non-privileged value
  to assign.

So every authenticated customer could read the whole platform's data and reset any app.
Found as finding F1 (S1) in `docs/DERIVATION_FINDINGS.md`.

**Decision:**

Gate `/admin` on `middleware.RequirePlatformAdmin(cfg.Server.PlatformAdmins)` — an explicit
email allowlist from `PLATFORM_ADMIN_EMAILS`. An empty allowlist denies everyone, and the
server logs a warning at boot saying so.

**Why not a third role (`MEMBER`) instead?**

Because "platform operator" is not an org role. `OWNER` means *owns this org*; it is the
correct role for a customer. Adding `MEMBER` and demoting signups would still leave every
org's owner holding the role that opens the cross-tenant surface — the two concepts would
stay conflated, and the next person to add an `/admin` route would reintroduce the bug.
A separate axis cannot be confused with a tenancy role. The roles table remains free to
grow for in-org permissions, which is what it is actually for.

**Consequences:**

- `RequireRoles` is now unused in production wiring; it stays (with its tests) for in-org
  permission checks when those arrive.
- **Deployments must set `PLATFORM_ADMIN_EMAILS` or `/admin` returns 403 to everyone,**
  including the operator. Added to `deploy/.env.example` and the cohost compose file.
- Identity is the Firebase email, matched case-insensitively after trimming. If a Firebase
  account is ever re-pointed to a different person, the allowlist follows the address, not
  the human — acceptable for a single-operator product, worth revisiting if the team grows.
- `ResetAppData` now logs the actor's email before and after the delete. It is the only
  audit trail for that operation; there is no audit table yet.

**Amended 2026-12-17, after review (PR #117):**

- **`AdminMW` gated two route groups, not one.** Besides `/admin` it gated the manual
  Partner-token routes (`router.go:188`) — which are *customer-facing*: the caller stores
  their own Partner API token, and the live Flutter app calls them from Connect Shopify
  (`connect_shopify_screen.dart:93,220`). Swapping `AdminMW` wholesale would have returned
  403 to every real customer's onboarding. Fixed by splitting the two axes: `OrgAdminMW`
  (`RequireRoles(ADMIN, OWNER)`, unchanged behaviour) for in-org privileged routes,
  `AdminMW` (`RequirePlatformAdmin`) for `/admin` alone. Guarded by
  `TestManualTokenRoutesUseOrgGateNotPlatformGate`, verified to fail when reverted.
- **The allowlist matches an email address, so the address has to be verified.**
  `users.email` is whatever Firebase reported at signup and
  `FIREBASE_REQUIRE_EMAIL_VERIFIED` defaults to false and is not set in `deploy/` — so an
  allowlisted role address that nobody has claimed in Firebase yet could be self-registered
  by anyone, handing them the whole operator surface. `RequirePlatformAdmin` now requires
  the request's Firebase `email_verified` claim independently of that global flag.
  **Consequence:** an operator whose Firebase email is unverified gets 403 — verify it
  before relying on the allowlist.

### ADR-054: A subscription is identified by its shop domain, not its Shopify subscription GID

**Date:** 2026-12-20
**Status:** Accepted

**Context:**

Every sync destroyed `subscription_events` (finding F3). `RebuildFromTransactions` deleted an
app's subscriptions and re-created them with fresh UUIDs, and
`subscription_events.subscription_id` is `REFERENCES subscriptions(id) ON DELETE CASCADE`
(`migrations/000023:5`), so the lifecycle history went with them on every sync. The table is
the only record of *when* a subscription changed; everything else in the system is a snapshot
of now, and churn analysis needs the former.

**Decision:**

`UNIQUE (app_id, myshopify_domain)` on `subscriptions` (migration 000049). The upsert's
conflict target becomes that pair, `shopify_gid` moves into the `DO UPDATE SET` list as a
mutable attribute, and `ReplaceForApp` upserts the incoming set then deletes only the rows
whose domain is no longer present. `UNIQUE (app_id, shopify_gid)` from migration 000045 is
kept — it still prevents one app holding the same GID on two rows.

**Why not the obvious key, `(app_id, shopify_gid)`?**

Because it is not stable, and it needed no migration, which made it very tempting.
`Transaction.SubscriptionGID` comes from `node.ChargeID`
(`shopify_partner_client.go:761-763`) — the Shopify `AppSubscription` GID — and **Shopify
mints a new one on every plan change**. Keying the row on it means an upgrade inserts a
second row, the old GID becomes a leftover, the leftover is deleted, and the cascade takes
the events. The same destruction under a different name, firing on exactly the stores whose
history matters most. This was caught by an adversarial review of the proposal **before any
code was written**; the first version of this ADR would have claimed F3 fixed and left it
open.

The rebuild already groups transactions by `myshopify_domain`
(`ledger_service.go:153-159`), so the domain *is* the identity the rebuild computes. This
decision only makes the database stop disagreeing with it.

**Consequences:**

- A store keeps one row with one `id` across rebuilds, so its `subscription_events` survive.
- **`created_at` now survives a rebuild** for a surviving row. Migration 000043's comment
  records that it "is reset on every ledger rebuild… so it cannot be used as the
  subscription's actual start date" — that caveat no longer holds for surviving rows, and
  `Subscription.StartDate()` falls back to it (`entity/subscription.go:37-42`).
- Fixes two latent bugs that depended on IDs being stable: push notifications deep-link to
  `/subscriptions/$id` (`frontend-flutter/lib/services/push_deep_link.dart:11`) and were
  pointing at dead UUIDs after any sync; and `api_usage_status.subscription_id`
  (`read_model_builder.go:196`) is a soft reference with no FK that was dangling permanently.
- It also makes `FindByAppIDAndDomain`'s single-row assumption (`QueryRow`, no `LIMIT`) and
  migration 000043's `GROUP BY app_id, myshopify_domain` actually true. Both already relied
  on it with nothing enforcing it.
- **The migration has no dedupe pass, and that is safe only because the database is empty**
  (the host was lost in 2026-09). Against populated data it must be preceded by a merge of
  duplicate `(app_id, myshopify_domain)` rows, re-pointing their events before deleting the
  losers. The migration comment says so.
- A store that genuinely disappears from the transaction history still loses its row and its
  events. Preserving those would mean soft-deleting the prune, which `SoftDeleteByAppID`
  already supports and nothing calls — deliberately out of scope.
- Not addressed, recorded as findings: `deleted_at = EXCLUDED.deleted_at` means a rebuild
  resurrects a store that `ProcessAppUninstalled` soft-deleted (F75), and
  `inferChargeType`'s `default: return RECURRING` silently classifies any unrecognised
  Partner API `__typename` as recurring revenue, which feeds MRR (F76).

**Amended 2026-12-20, after review of the implementation:**

- **`UNIQUE (app_id, shopify_gid)` is DROPPED, not kept.** The first version of this ADR kept
  it, reasoning that it still prevents one app holding a GID twice. It does — and that is the
  problem. With the domain as the conflict target, a GID conflict is **unhandled**: it raises
  `unique_violation` and aborts the whole `ReplaceForApp` transaction. Because the rebuild is
  deterministic it then aborts on every later sync, freezing that app's subscriptions at the
  last good state until someone edits the database by hand — strictly worse than the F3 bug.
  It is reachable: the transactions upsert did not update `myshopify_domain`, so a renamed
  shop kept its old domain on stored rows while new rows carried the new one, the rebuild
  grouped one store under two domains, and with no plan change both groups carried the same
  `chargeId`. Migration 45 created that constraint *to be* the conflict target (ADR-048); once
  it is not, one app holding a GID on two rows is harmless and the abort is not.
  `api_subscription_status` keeps its own `(app_id, shopify_gid)` index — it is a read model
  keyed by GID and is unaffected.
- **`myshopify_domain` added to the transactions upsert's SET list**, so a renamed shop
  converges to one group instead of splitting permanently. The constraint drop is the
  safety net; this removes the cause.
- Both guarded by tests that read the migration and the repository SQL, since this package
  has no database harness.
- The in-memory `[]*entity.Subscription` the rebuild returns now carries **phantom ids** for
  surviving stores: `entity.NewSubscription` mints a UUID that the upsert discards. Nothing
  reads them today; noted at the call site.

### ADR-055: Demo mode is a seeded app, not a set of invented numbers

**Date:** 2026-12-21 · **Status:** Accepted (Stage A shipped, Stage B pending) ·
**Supersedes the demo behaviour described in** `docs/derivations/demo-mode.md`

**Context.** "Demo mode" meant four code paths that fabricated figures at read time: two on
the server (`writeMockPeriodMetrics`, and `GetAggregateMetrics`' zero-subscription branch —
F14, F15), two in the Flutter client (the AI chat's hardcoded financial answers and the fake
API Keys page — F17, F18). A fifth, `/metrics/latest`, returned nine hardcoded constants
under a `TODO`. **None of the five was gated on anything**: no demo flag reached them, so
they served invented revenue to paying customers as fact. A developer could not reconcile
those numbers against anything, because nothing was behind them, and could not drill from a
KPI into the stores that produced it, because there were none.

The product need is real: a developer evaluating LedgerGuard before connecting their Partner
account needs to see what the screens do with data.

**Decision.** A demo app is an **ordinary row in `apps`** flagged `is_demo`, owned by the
developer's own partner account, holding real `subscriptions`, `transactions` and
`daily_metrics_snapshot` rows **produced by the production ledger rebuild** from a fixture of
transactions whose dates are offsets from the seeding instant. Enabling demo mode
(`POST /api/v1/demo`) deletes any existing demo app and re-seeds; disabling
(`DELETE /api/v1/demo`) deletes it. Every read path queries it normally. The only
special-casing is **exclusion**: eleven call sites enumerate a developer's apps, and nine
must omit the demo app (aggregates, the plan's app limit, onboarding's "has apps" test **and
its completion precondition**, the public Revenue API ×2, both schedulers, `SyncAllApps`),
while two — the app switcher and its GraphQL mirror — must include it. The sync and queue
entry points are guarded separately: they resolve an app by id rather than by enumeration,
which is why the enumeration alone did not close them.

**Rejected alternatives, and why.**

- **One shared demo app across all accounts.** Cheapest, and the shape that keeps producing
  defects here: three tenant-isolation bugs fixed this week (F6, F7, F8) were all rows
  reachable from the wrong account. `FindAllByPartnerAppID` searches *across* accounts and
  is what both webhook handlers use, so a shared partner GID reintroduces exactly that
  shape. The demo app's GID is therefore per-account.
- **Seed once and hide/unhide.** The fixture's dates are offsets from the seeding instant,
  so a demo app left in place for a year shows every store months past due: the dashboard
  reads as a dead app and the risk column — the thing demo mode exists to demonstrate — is
  uniformly CHURNED. Re-seeding on enable also makes the toggle idempotent for free.
- **Hand-written subscriptions and snapshots.** A fixture that states its own risk states
  and MRR can contradict its own transactions, and would drift the moment the rebuild
  changed. Returning transactions only means the demo app's numbers are derived by the same
  code as a real app's, and a fixture cannot claim a state its charges do not produce.

**Accepted costs, recorded so they are not rediscovered.**

- The demo app inherits every rebuild quirk, including F16 (base price is the last charge
  amount). That is the point — the demo shows what the product does.
- **No `shops` row.** `shops` is a global table keyed on `myshopify_domain` with no
  `app_id`, so two accounts seeding the same demo domain would fight over one row. Demo
  stores therefore render without logo, country or currency.
- **No `subscription_events`**, so a demo store's detail timeline is empty.
- Fees and earnings dates are computed by the **production** calculators. The 0% tier zeroes
  the revenue share, but `CalculateProcessingFeeCents` applies 2.9% at every tier, so net is
  gross minus 2.9% — never gross. An earlier draft of this ADR claimed zero fees were "that
  tier's actual arithmetic", which was false and would have left the demo's Fee Guard
  reporting a 2.9% discrepancy on every row against the engine that computes it.

**Stage A must not be released to users without Stage B.** Stage A is backend only; the 33
client-side demo branches and 14 mock files are Stage B, and F17/F18 are untouched and still
reach paying customers. Between the stages a demo app appears in the switcher as an ordinary
app, so Stage A ships the minimum server-sourced marker — `is_demo` in the apps response and
a `[DEMO] ` name prefix — and nothing more.


### ADR-056: `TrackingEnabled` is honoured everywhere; migrations 45 and 48 are retry-safe

**Date:** 2026-12-21 · **Status:** Accepted · **Closes:** F121, F128 ·
**Withdrew a third change — see below**

Two guards with one root cause: a check written once, in the one place the author was
looking.

**`TrackingEnabled` stopped nothing outside `SyncAllApps`** (F121). The direct route, both
queue entry points and the nightly catch-up all synced an app whose owner had switched
tracking off, indefinitely. Now guarded at all four, each test red first. Two consequences
worth recording: the sentinels return **409**, not 500, because a policy refusal must be
distinguishable from Postgres being down, and `refuseUnsyncableApp` fails **closed** when the
app lookup returns nothing — an earlier draft returned nil there, which would have made the
guard stop applying for any future repository or cache that answers `(nil, nil)`. Also found
while fixing it: `entity.NewApp` sets the flag true but an `&entity.App{}` literal defaults
it false, so six fixtures the new guards reached had been constructing apps production never
produces.

**Migrations 45 and 48 were not retry-safe** (F128). Each dropped a *differently named*
legacy constraint and added a new one, so a run interrupted after the `ADD` left the version
dirty and the retry failed with "already exists". Migration 49's comment cited them as
precedent for being safe. Both are now idempotent, a guard test requires every
`ADD CONSTRAINT` to be preceded by a `DROP CONSTRAINT IF EXISTS` of the same name, and
migration 44 is credited as the first real precedent. Editing numbered migrations is safe
**only** because golang-migrate tracks version numbers rather than checksums and this
database is empty; an environment already past 45 never receives the fix.

#### Withdrawn: making the ledger rebuild status-aware

This ADR originally also moved the rebuild from `entity.Subscription.ClassifyRisk` to
`service.RiskEngine.ClassifyRisk`, on the grounds that CLAUDE.md §13 documents the engine's
status short-circuits as authoritative. **That change was wrong and has been reverted.**
Four reviews and a check against Shopify's own schema established why:

- **The rebuild cannot know a subscription's status, by construction.** It reads
  `lastRecurring.SubscriptionStatus`, and `AppSubscriptionSale` carries **no status field of
  any kind** in the Partner API (verified against the 2026-04 schema). That column is
  populated only by the demo fixture. So a status-aware classifier there is permanently dead
  for real apps, not merely dead today (F133).
- **The gap it claimed to close is elsewhere and still open.** Real status arrives via
  `ApplyEventStatus`, which runs *after* the rebuild and is the last writer of `risk_state` in
  a sync. It resolves only the terminal case and delegates FROZEN and PENDING to the
  timing-only classifier. Verified by running the entity: `ApplyEventStatus("FROZEN")` →
  `risk=SAFE`. The fix went into the writer that never sees FROZEN and left the one that
  does (F130).
- **Its stated blast radius was wrong in the other direction too.** "MRR does not move,
  because `IsActive()` reads `Status`" is true of the rebuild's in-flight total and false of
  the metric the product shows: `CalculateActiveMRR` sums subscriptions where
  `RiskState == SAFE`, and that is what lands in `daily_metrics_snapshot`.
- **For the one caller that does supply status — the demo fixture — it made things worse.**
  `BackfillHistoricalSnapshots` replays the rebuild per historical day, so terminal churn was
  applied retroactively across a series CLAUDE.md §9 says is never deleted.

What survives is the rename: `entity.Subscription.ClassifyRisk` → **`ClassifyRiskFromTiming`**,
so a call site says which of the two classifications it is getting, and the rebuild's comment
now records *why* timing-only is correct there rather than leaving it to be "fixed" again.
F118 and F127 stay **open**, with F130 and F133 recording where the fix actually belongs.

The lesson is the one this project keeps relearning, and this time it was self-inflicted in a
commit whose own test plan boasted of catching it: **a guard is worth nothing until you have
checked that the real caller takes the path it sits on.** Four of the five instances this
month were found by review, not by tests, because a test written alongside the guard tends to
construct the same impossible input the guard assumes.


### ADR-057: Take the billing interval from Shopify instead of inferring it

**Date:** 2026-12-21 · **Status:** Accepted · **Closes:** F132

**Context.** `Subscription.BillingInterval` decides whether `MRRCents()` divides the stored
price by twelve. It was produced by `LedgerService.detectBillingInterval`, which measures the
average gap between a store's recurring charges and **returns MONTHLY whenever there are
fewer than two**. So a store with a single annual charge was stored MONTHLY and its MRR
reported at the full annual price — twelve times its real monthly value. Measured by
mutation: a $490/year store returned `MRR = 49000` where the correct figure is `4083`.

The case that triggers it is the worst one available: a developer's *first* annual customer,
who by definition has one charge and the least history for anyone to sanity-check the number
against. Every surface that sums MRR inherits it, including the daily snapshot series.

**Decision.** `AppSubscriptionSale` exposes `billingInterval: AppPricingInterval` — `ANNUAL`
or `EVERY_30_DAYS`, the complete enum, confirmed against the 2026-04 Partner API schema. The
transactions query now requests it and `parseTransaction` carries it through verbatim. The
rebuild already preferred `lastRecurring.BillingInterval` over its own detection and already
mapped both enum values, so no mapping change was needed — **the field simply was never
asked for.**

`detectBillingInterval` stays as the fallback for a charge Shopify sends no interval for,
which is the honest use of a heuristic: filling a gap in the data, not overriding data we
declined to fetch.

**How it was found, which is the part worth keeping.** Not by reading our own code. While
verifying an unrelated claim — that `AppSubscriptionSale` carries no subscription *status*
field, which is why ADR-056's rebuild change was withdrawn — the schema page listed
`billingInterval` two lines above where the status field would have been. The check that
killed one change found a live money bug in the next field down.

**Guard.** `TestTransactionQueryRequestsBillingInterval` asserts the field is in the query
text, not merely on the struct. A GraphQL response carries only what the query asked for, so
a struct tag alone is decorative — the same trap that left `isDemo` on the chat schema for a
day while no module's query selected it.


### ADR-058: One risk classifier, and FROZEN is at least one cycle missed

**Date:** 2026-12-21 · **Status:** Accepted · **Closes:** F118, F127, F130, and the
reachable half of F131

**Context.** `ApplyEventStatus` is the **last writer** of `risk_state` in a sync — it runs
after the ledger rebuild in both pipelines, and read handlers use the persisted value by
design (RISK-1b). It resolved terminal statuses itself and handed everything else to the
timing-only classifier, which has no notion of FROZEN. So a store whose card had just
failed was stored **SAFE**, and that was the value every surface read. Verified by running
the entity: `ApplyEventStatus("FROZEN")` → `risk=SAFE`.

ADR-056 tried to fix this in the rebuild and was withdrawn: the rebuild cannot know a
subscription's status, because `AppSubscriptionSale` carries no status field (F133). This is
the same bug, fixed at the layer where status actually arrives.

**Decision.** One implementation **in the sync path** —
`entity.Subscription.RiskFromStatusAndTiming` — used by `ApplyEventStatus`, with
`service.RiskEngine.ClassifyRisk` delegating to it. *(Corrected during review: the first
draft of this ADR said "one implementation" unqualified. `webhook_service.go` holds three
more, one mapping FROZEN to TWO_CYCLES_MISSED and so contradicting this rule — and that
divergence was already written down in `docs/developer/14-webhook-integration.md` before
this ADR claimed otherwise. Tracked as F135; unifying it changes webhook-driven risk
states, so it is not done here.)* There were two copies for months; they
disagreed on every status short-circuit, the rebuild called one and the event pass the other,
and the divergence survived because nothing compared them. A test now compares the two for
every reachable status, so a reintroduced copy fails immediately.

**FROZEN is "at least ONE_CYCLE_MISSED", not "exactly".** Shopify freezes on a failed
payment, which is the most actionable row Revenue at Risk can show. But the plain
short-circuit form — which CLAUDE.md §13 documented — returned ONE_CYCLE_MISSED for a store
frozen two hundred days ago, masking the worse timing verdict. `RiskState` gained `Severity`
and `AtLeast` so this is expressible rather than a comment.

**No new policy was invented, which is why this needed no product decision.**
`GetLatestSubscriptionStatus` emits exactly five values — ACTIVE, FROZEN, CANCELLED,
UNINSTALLED, PENDING. `DECLINED` is already collapsed into FROZEN by that mapper and `PAUSED`
is never produced at all. The mapper's own comments already fix the semantics: FROZEN is "a
recoverable payment issue, not terminal churn" and PENDING is "trial or pending". The
classifier just stopped disagreeing with them.

**`UNINSTALLED` is now a terminal status.** It is produced by the event mapper and written to
`subscriptions.status`, but was absent from `ParseSubscriptionStatus`, which coerces unknown
input to ACTIVE — so an uninstalled store classified as healthy. Uninstall is the most common
churn signal there is. The remaining half of F131 stays open: an unknown status still parses
to ACTIVE and is reported healthy, which is a hazard rather than a neutral default, but all
five reachable values are now enumerated so reaching it means something new appeared upstream.

**Two things review caught that this ADR originally got wrong**, both now fixed in the same
branch:

- **PENDING was still masking.** The first draft hard-returned SAFE for PENDING,
  regardless of timing — the identical bug it removes from FROZEN, sitting two lines below
  it, and nothing asserted it (deleting the branch left the suite green). It is reachable:
  `RELATIONSHIP_REACTIVATED` with no later charge yields PENDING, so a store that churned,
  sat idle and reinstalled carried a year-stale charge date and read SAFE. PENDING now has
  no short-circuit and falls through to timing.
- **The nightly catch-up undoes the fix every night** (F134), and this ADR does **not** close
  it. The catch-up enqueues `transaction_sync` and `event_sync` only; neither applies the
  event-derived status, and the rebuild they trigger writes `status = "ACTIVE"` and a
  timing-only verdict unconditionally. `status_sync` is reachable only through `full_sync`,
  which **no scheduler enqueues**. So a correction survives until 03:00 UTC.

  I tried adding `status_sync` flat alongside the other two and reverted it. The lock is
  keyed on `(app_id, sync_type)`, so `transaction_sync` and `status_sync` hold different
  locks and run concurrently across the worker pool — a flat enqueue converts a *reliable*
  nightly revert into an *intermittent* one, which is harder to diagnose, not better.
  Ordering is exactly why `full_sync_processor` uses waves; its Wave 2 comment says so.
  Enqueueing a catch-up `full_sync` instead would order correctly but silently drops the
  lookback, because `NewChildSyncJob` does not carry `LookbackDays` and
  `transaction_processor` reads it from the payload — every app would re-fetch its entire
  history every night. The real fix is wave support in the catch-up loop or lookback
  propagation into `full_sync`'s children, and it gets its own change rather than a third
  guess in this one.

  **So the practical reach of this ADR is: corrections hold until the next 03:00 UTC.**
  That is still strictly better than never being right, but it is not durable, and the
  consequence paragraph below should be read with that limit in mind.

**Consequence.** Stored risk states change for real apps on the next sync: a FROZEN store
moves SAFE → ONE_CYCLE_MISSED (or worse if long overdue) and an UNINSTALLED one moves to
CHURNED. Unlike ADR-056's withdrawn attempt this **does** reach real data, so Active MRR,
renewal rate, retention, active-customer counts and the public `isPaidCurrentCycle` flag all
move — `CalculateActiveMRR` filters on `RiskState == SAFE`. The movement is the point: those
numbers were counting failed payments and uninstalled stores as healthy revenue. Nothing
records the correction per store — and `subscription_events` already has
`from_risk_state`/`to_risk_state` columns and a repository, written only by the webhook
path, so the mechanism exists and the sync path simply does not use it.

**Reach, stated honestly.** `ApplyEventStatus` does not run for a shop with no
`ShopifyShopGID`, when the event fetch fails, or when the events carry no status-relevant
type — the mapper returns `""`, a sixth outcome the five-status framing omits. In each case
the rebuild's timing-only verdict persists. And the **public Revenue API read model is
published before `status_sync` and never republished after**, so it still carries the
pre-correction value (F136). "The value every surface reads" is true of the database, not
yet of that read model.


### ADR-059: The nightly catch-up runs one orchestrated full sync, not a flat set of jobs

**Date:** 2026-12-21 · **Status:** Accepted · **Closes:** F134

**Context.** ADR-058 made `ApplyEventStatus` classify FROZEN correctly, and the nightly
catch-up undid it every night. The catch-up enqueued `transaction_sync` and `event_sync` side
by side. Neither applies the event-derived status, and the rebuild they trigger writes
`status = "ACTIVE"` — the Partner API sends no status on a transaction — plus a timing-only
risk verdict, which `ReplaceForApp` persists unconditionally. `status_sync`, the only job
whose processor applies the status, was reachable **only** through `full_sync`, and no
scheduler enqueues that. A correction made at onboarding was gone by 03:00 UTC.

**Rejected: enqueue `status_sync` flat alongside the other two.** Tried, shipped, reverted
within the hour. The lock is keyed on `(app_id, sync_type)`, so `transaction_sync` and
`status_sync` hold different locks and run concurrently across the worker pool — the revert
becomes *intermittent* rather than reliable, which is harder to diagnose, not better. Ordering
is exactly why `full_sync_processor` uses waves, and its Wave 2 comment says so. I wrote the
fix before reading the comment one file away that explains why it cannot work.

**Rejected: build wave ordering into the scheduler.** It would need parent/child jobs,
completion tracking, progress and failure handling — all of which `full_sync_processor`
already has. Reimplementing it to avoid reusing it is the wrong trade.

**Decision.** The catch-up enqueues **one `full_sync` per app**, and `full_sync` now
propagates `LookbackDays` to every child payload. The ordering comes for free, and the
nightly run stays a small delta rather than re-fetching each app's whole history —
`transaction_processor` reads the window off the payload and treats its absence as "from the
beginning".

**A bonus the flat version never had.** `full_sync`'s Wave 3 writes the daily snapshot
*after* status reconciliation. The flat catch-up let the rebuild write the nightly snapshot
*before* it, so the dashboard's metrics disagreed with the Subscriptions and Risk pages — the
RISK-1 convergence problem, which `full_sync` was already solving for manual syncs only.

**Accepted cost — I named the wrong two jobs first, and the real ones are not small.** The
original version of this paragraph said the additions were `review_sync` (capped at two pages)
and `store_sync` (new domains only), both of which are genuinely cheap. Review found that the
expensive two are the ones I did not mention:

- **`status_sync` makes one Partner API call per subscription, uncapped**, and the client
  limits to 4 req/s *per organisation*. So it takes roughly S/4 seconds: about 4 minutes at a
  thousand subscriptions, 40 at ten thousand. Apps under one partner org share the bucket, so
  they cannot speed each other up.
- **`snapshot_sync` is a full-history job every night**, not a delta: it loads every
  transaction from `SyncHistoryStart` and replays every historical snapshot.

And `FullSyncWorkers` defaults to **1**, with the parent occupying that worker while merely
*blocked* in `waitForChildren`, so nothing overlaps across apps. Per-app floor is three poll
cycles (15s) plus real work, strictly serialised.

**Why that is still acceptable here, and when it stops being.** At this product's current
size — one developer, a handful of apps, subscription counts in the hundreds — the nightly is
minutes. It stops being acceptable at roughly tens of apps with thousands of subscriptions
each, where the serialised total approaches the 24-hour budget. The first mitigation is
raising `FullSyncWorkers` (children are already serialised by their own per-app locks, so >1
is safe across distinct apps); the structural one is a catch-up orchestrator that runs only
transaction → status and skips the other four children. That is deliberately **not** done
here: it is the design I rejected earlier for the wrong reason, and it should be revisited
with these numbers rather than on instinct.

**Pre-existing hazards this change makes total rather than partial**, all filed: a duplicate
or stuck job silently suppresses an app's *entire* nightly rather than one of two narrow jobs
(F139); `waitForChildren` has no deadline and a wedged parent holds the only full-sync worker
indefinitely (F140); and `partial_failure` is written by one place and consumed by none
(F141).


### ADR-060: A full sync gives up on its children rather than holding a worker forever

**Date:** 2026-12-21 · **Status:** Accepted · **Partly closes:** F140

**Context.** `waitForChildren` had no wall-clock bound. Its only exits were
all-children-terminal, the cancellation flag, and the worker-pool context — which is cancelled
at process shutdown. The heartbeat loop keeps renewing a blocked parent's lock and
`recoverStuckJobs` gates on a *missing* heartbeat, so a blocked-but-alive parent was never
reclaimed. Two of its error paths were silent: `FindByParentJobID`'s error was a bare
`continue`, so a sustained database fault polled forever emitting nothing, and
`IsCancelled`'s error was discarded, so a Redis fault read as "not cancelled" and a cancelled
parent kept waiting.

ADR-059 made this urgent rather than theoretical. The nightly is now one `full_sync` per app
on a queue served by **one** worker by default, with the parent occupying that worker while
merely blocked — so a single wedged app stopped *every* app's nightly until someone restarted
the process, with no log line anywhere.

**Decision.** A wave gets **two hours**, after which the parent fails and names the children
it was still waiting for, with their job types and statuses. Deliberately generous: a large
app's `status_sync` makes one Partner API call per subscription against a 4 req/s per-org
limit and can legitimately take tens of minutes. This is a stuck-detector, not a performance
budget. Both swallowed errors now log — the lookup failure at Warn on each retry, with the
last one attached to the timeout error so a database fault is visible in the failure rather
than inferred from its absence.

**What this does not fix, and should not be read as fixing.** The reachable never-terminal
child remains: if `MarkStarted` fails, the worker releases the lock and returns without
`MarkFailed` and without re-enqueueing, leaving the row `pending` and absent from Redis.
`reEnqueueWithBackoff` is still uncapped. And the timeout turns an indefinite wedge into a
two-hour one plus a failed job — which is the right trade for a nightly, but the underlying
job can still fail every night without anything escalating, because there is no alerting on
any of this. F140 stays open for those.

## ADR-061: Daily AI insights answer 501 until something generates them

**Date:** 2026-12-23
**Status:** Accepted

**Context.** `GET /api/v1/apps/{appID}/insights/daily` is routed and `InsightHandler` is
constructed. It reads `daily_insight`, whose only writer tree-wide is `AIInsightService` —
which has five call sites, all inside its own test file. `main.go` never constructs it. So the
endpoint served an empty table and answered **200** with:

> "No insights available yet. Insights are generated daily after your first sync."

They are not generated daily, or at all. That sentence promised a future nothing brings about
(F103).

**Options.** (a) Remove the endpoint. (b) Construct and schedule `AIInsightService`. (c) Keep
the endpoint and answer honestly.

**Decision: (c).** AI insights are a planned feature, so removing the route would have to be
undone. (b) is a product commitment with a recurring per-app AI bill, which is not a decision a
bug fix should make. The endpoint therefore returns **501 Not Implemented** with
"daily insights are not generated on this deployment", gated on
`InsightHandler.WithGenerator()` — call it once something writes the table, and the 200 path
returns.

**Consequence.** No client change: `InsightsService.fetchInsights` catches every
`DioException` and returns `[]`, so the UI shows the same empty state it showed before. The
501 is for monitoring and API consumers, which previously could not distinguish "no insights
today" from "this never runs".

*This client-side safety is established by reading the catch-all in `fetchInsights`, not by a
test: `ApiClient` installs an auth interceptor that calls `FirebaseAuth.instance`, so any test
making a request through it needs Firebase bootstrapped — disproportionate for a two-line catch
block.*

---

## ADR-062 — `daily_metrics_snapshot` is a derived cache, not an audit trail (2026-12-24)

**Status:** Accepted · **Finding:** F92 · **Supersedes the "never delete" rule in CLAUDE.md §9**

### Context

Four places called the table immutable and never-deleted: `migrations/000006:1-2` and its
`COMMENT ON TABLE`, CLAUDE.md §9, the entity doc comment, and `docs/DISASTER_RECOVERY.md`
§0 — which went further and listed the history as a **permanent accepted loss**.

Four code paths disagree:

| Path | What it does |
|---|---|
| `BackfillHistoricalSnapshots` | replays the entire series from `transactions`, `ON CONFLICT (app_id, date) DO UPDATE` — on **every** sync |
| `RefreshTodaySnapshot` | overwrites today's row again, after `status_sync` |
| `ResetAppData` | `DELETE FROM daily_metrics_snapshot WHERE app_id = $1`, alongside the other sync artifacts |
| `app_id REFERENCES apps(id) ON DELETE CASCADE` | deletes it a second way |

So the documented rule had no enforcement anywhere, and the DR plan was mourning a table
that rebuilds itself.

### Decision

**The table is derived.** The docs change; the code does not.

The reason this is the right way round is that **re-derivability is load-bearing** — it is
what lets the DR plan say "re-sync it" instead of "restore it", and what makes the nightly
full-series overwrite safe rather than destructive. Making the code honour the old rule
would have meant giving up exactly that: a write-once table is one you must back up, and
one whose historical rows can never be corrected when the derivation improves.

### What this does NOT license

The overwrite is safe; a **narrow input window** is not. Each day's metrics are cumulative
over the transactions up to that day, so replaying with a two-day lookback does not produce
a subset of the right rows — it produces wrong ones, in every historical day.
`SnapshotProcessor` must keep ignoring `payload.LookbackDays`
(`TestSnapshotProcessor_IgnoresTheLookbackWindow`).

### The fourth loss class: re-derived *differently*

DR §0 classified everything as safe / lost / rebuildable. The snapshot needs a fourth class.

`RefreshTodaySnapshot` writes today's row from the **status-reconciled** subscriptions,
because the replay knows only charge recency. The next sync's backfill overwrites that row
with the timing-only derivation — and the backfill's loop runs to the latest transaction
date, **not to today** (`ledger_service.go:394`, `:403`), so a day is reverted only once a
transaction dated on or after it exists. Charges are monthly, so the most recent days keep
their corrected values until the next charge lands and are then reverted in a block.

*Corrected 2026-12-24, before this ADR was built on:* an earlier wording said the reconciled
value "survives about a day". The series is in fact a **mix** of the two derivations, and a
row does not record which rule produced it — a worse property than a uniform one, because it
cannot be reasoned about from the data.

**Consequence, now written down:** trends older than ~a day are charge-recency-only. A store
Shopify reported FROZEN or CANCELLED enters the historical series only once it is also late
on a charge. This is pre-existing behaviour, not a change — it had simply never been stated.

### Evidence

`TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays` pins the load-bearing claim:
a later replay carrying more transactions reproduces every earlier day exactly. Proved
binding by mutation (feeding each day the whole transaction set instead of the cumulative
prefix fails it).

**It does not cover wall-clock leakage**, and says so in its own comment: both replays run
milliseconds apart, so `snapshotDate` silently replaced by `time.Now()` yields the same
wrong answer twice and the test stays green — confirmed by mutation. Closing that needs an
injectable clock on `LedgerService`; logged in `future.md`.

---

## ADR-063 — a Shopify webhook's app identity travels in the URL, as a token (2026-12-24)

**Status:** Accepted · **Findings:** F74, F147 · **Plan:** `docs/superpowers/plans/2026-12-24-webhook-app-identity.md`

### Context

A Shopify webhook as received names the **shop** and never the **app**.
`X-Shopify-Webhook-Id` is a per-delivery UUID; the generic handler reads
`X-Shopify-API-Version`. Two handlers looked an app up by that field and matched nothing,
leaving install and uninstall inert (F80), and the five routes verified no signature while
the published spec told integrators they did (F147).

### Decision

**One opaque token in the delivery URL, which is both the identity and the credential**,
stored as SHA-256 (`apps.webhook_token_hash`, migration 000055) exactly as `api_keys` stores
its key.

| Alternative | Why not |
|---|---|
| Shopify's app **client secret** | Authenticity without identity — you must already know the app to choose the secret. We neither store nor collect it; it would need a new step in the connect flow and would have us holding the developer's app credential. |
| A **custom header** | Keeps the secret out of request logs, but Partner Dashboard webhook configuration is a **URL field**. Not a channel we can rely on. |

The two problems were one problem, which is why one value solves both.

### Why the developer must paste it

Checked before building: **we cannot register on their behalf.**
`webhookSubscriptionCreate` is an **Admin API** mutation requiring a shop access token we do
not hold, and the **Partner API has no webhook mutation** — it does have mutations
(`appSubscriptionCancel`), so this is not a read-only API; registration simply is not among
them. We hold a Partner API token: read access to the developer's *account*, not credentials
for their *app*.

So they paste a URL once per app. That is not a shortcoming of the design but the reason for
it: they must paste something regardless, and this way they never hand us their client secret.

### Off by default, and the routes do not exist when off

`WEBHOOK_VERIFY_MODE` is `off` unless set to `on`. Off means the routes are **not mounted** —
no surface to protect, rather than a surface protected by a check. Unknown values fail closed
and are logged at Error, because an operator who typed `enforce` believes webhooks are live.
Case and surrounding whitespace are tolerated: those are the mistakes people actually make in
a `.env`, and neither should silently disable what they just enabled.

### The legacy routes are deleted, not kept

They had **never received a delivery** — the webhooks were never registered — so there was no
traffic to preserve. Keeping them would have left F147's claim false for them and required a
`warn` mode to be lenient with traffic that does not exist. Deleting them is what lets F147
close completely.

### What this deliberately does not do

**`appGIDFromWebhook` still returns `""`.** A verified delivery now carries its app on the
request context, and nothing reads it yet, so install and uninstall remain inert. Reading it
is a separate change because it wakes `ProcessAppUninstalled`, which soft-deletes
subscriptions and fires churn alerts and has never executed for a single delivery.

> **Corrected 2026-12-30.** This paragraph is stale. `appGIDFromWebhook`/`FindAllByPartnerAppID`
> were replaced by `appsForVerifiedEvent`, which resolves via `event.VerifiedAppID` set by
> `middleware.WebhookIdentity` from the per-app token this ADR describes (`webhook_service.go:366-415`).
> Both `ProcessAppInstalled` and `ProcessAppUninstalled` call it and are **not** inert — see
> `docs/DERIVATION_FINDINGS.md` F80, now FIXED. What is still true: both remain unreachable while
> `WEBHOOK_VERIFY_MODE` defaults to `off`, which is a separate, deliberate gate.

**Shopify's HMAC is still unverified.** The token is the control. Adding the signature as a
second factor needs the client secret we chose not to collect.

### Consequence that had to be handled, not accepted

The token is in the path, and `response_logger.go` logs `r.URL.Path` on every request — so
without redaction each delivery would write a live credential to a searchable, shipped,
retained log store. `redactWebhookToken` keeps the prefix and suffix so the route stays
identifiable, and `TestWebhookTokenIsNotLogged` checks the **whole log record**, not the path
field alone.

---

## ADR-064 — audit evidence before audit integrity (2026-12-24)

**Status:** Accepted · **Plan:** `docs/superpowers/plans/2026-12-24-audit-evidence.md`
**Supersedes two withdrawn drafts:** `2026-12-24-append-only-audit-logs.md`,
`2026-12-24-audit-completeness.md`

### Context

An admin-security review found the audit trail had three problems. Two plans aimed at the
wrong one before the third aimed at the right one, and the withdrawn reasoning is the more
useful half of this record.

| Draft | Aimed at | Withdrawn because |
|---|---|---|
| 1 | Rows cannot be **altered** | Nothing in the tree had ever altered one. The trigger was bypassable in one statement — the app connects as **cluster superuser** — and FK cascades fire row triggers, so it would have broken organisation, user and API-key deletion in production |
| 2 | Rows **survive** their subject | Claimed `ON DELETE SET NULL` leaves the id "in the row as a plain value". It nulls the column; that is the mechanism. Also conflated two different audit services, and specified transaction-joining writes when **no repository in this codebase accepts a transaction** |
| 3 | Rows **exist**, and can be **read** | Shipped |

### Decision

**Existence and legibility before integrity.** Integrity of a record that may never have been
written is worth nothing; existence without integrity is worth most of the value.

1. `ResetAppData` — the most destructive action in the product, cross-tenant and
   irreversible — writes an audit row **inside its own transaction**, or nothing is deleted.
   Its entire prior record was two log lines, and its own comment said so.
2. `GET /api/v1/admin/audit` — the platform `audit_log`'s **first reader**. Both the
   repository method and the service wrapper already existed with nothing calling them.
3. The 11 discarded audit errors in `org_service.go` report.
4. Error messages are redacted by **shape** before storage, because the existing key denylist
   cannot catch a token inside a value.

### Why integrity is not merely deferred but withdrawn

The application connects as the Postgres **cluster superuser** —
`POSTGRES_USER` in the official image is the superuser
(`deploy/cohost/docker-compose.cohost.yml:15`) and the code default is literally `postgres`
(`config.go:134`). `SET session_replication_role = 'replica'` disables every trigger in one
statement. **No in-database control binds the application.** Least privilege is the
prerequisite and it needs the host rebuild.

### What this deliberately leaves broken, and why

- **`org_audit_log` rows are still cascade-deleted with their org**, including the
  `org.deleted` row written one statement earlier. `SET NULL` is not the fix (see draft 2);
  it needs a non-FK snapshot column *and* a reader keyed on it, and until (2) above there was
  nowhere for such a row to be seen.
- **`DeleteOrganization` does not refuse on audit failure**, despite the symmetry with (1) —
  the row it would protect is destroyed by the action it records. Recorded at the call site.
- **Retention is unchosen.** `AUDIT_RETENTION_DAYS` is 0 and nothing prunes `audit_log`.
  Against CIS 8.10 that is an absent decision, not a conservative one.

### Evidence, and its limits

Every behavioural change is mutation-proved. Two gaps were found in this work's own tests by
mutating: the redaction unit tests stayed green when the call site was reverted to raw, and
removing the Shopify-token pattern changed nothing because another pattern caught every case
written. Both fixed.

**What cannot be tested here:** the audit row's contents and its atomicity with the deletes.
There is no database-backed test harness in this project — every persistence test is a regex
guard over `.sql` files. That is stated in the code rather than listed as a test.

## ADR-065: Admin actions are recorded synchronously; everything else is best-effort

**Date:** 2026-12-24
**Status:** Accepted

### Context

`AuditService` has two write paths. `Log` spawns a goroutine with `context.Background()` and
swallows the error (`audit_service.go:43-49`); `LogSync` writes inline and returns it. Until now
only `Log` had callers and `LogSync` had no test.

Every `/admin` route is cross-tenant, and platform-admin is granted by an email allowlist, so the
admin surface is where attribution matters most. It was also the least covered: one of eight
handlers wrote a record.

### Decision

1. **Platform-admin actions use the synchronous path.** A mutation that cannot be recorded does
   not run.
2. **Admin reads are recorded, but a failed write does not fail the read.** Refusing a list
   because a bookkeeping insert failed converts a fault into an outage; refusing a destructive
   action we cannot attribute loses nothing.
3. **Everything else stays best-effort.** A page view is not worth a synchronous write on the
   request path.
4. **`details` describes the query, never the results.** Otherwise the record of an access becomes
   a second copy of what the access exposed, retained as long as the audit log is.

### Consequences

- The audit log is honestly described as *best-effort activity, retained 180 days, with a durable
  record of admin actions inside it*. The docs say that rather than "audit trail".
- A new `/admin` handler fails `TestEveryAdminHandlerAudits` until it audits or is exempted with a
  stated reason.
- Making non-admin writes durable is a separate change: it needs an outbox or a transactional
  write, because a goroutine that loses a row on shutdown tells nobody.

### Rejected

**Auditing logins.** Planned, then withdrawn on review before any code was written. The dedupe
raced by construction (the write is async), it compared an `auth_time` nothing stores,
`FindByUserID` has no action filter, and it would have cost a database read on every authenticated
request to maintain a worse copy of data Firebase already holds. See
`docs/superpowers/plans/2026-12-24-audit-the-events-that-matter-WITHDRAWN.md`.

**Recording rejected tokens as rows.** It would make an *unauthenticated* request cause a database
insert, and no rate limiter exists anywhere in the middleware stack. The event is already logged
(`auth.go:77`). Revisit once there is an IP limiter in front of `Authenticate`.

## ADR-066: Credential redaction belongs at the storage choke point

**Date:** 2026-12-24
**Status:** Accepted

### Context

`RedactErrorForAudit` was written, reviewed and tested against seven credential shapes — for
`AuditService.LogSyncFailed`, which has no callers. The live path, `MarkFailed`, wrote raw
errors into `sync_jobs.error_message` from ten call sites, and that column is read back over
HTTP by the owning user and by platform admins.

### Decision

Redaction lives in `pkg/redact` and is applied **inside `MarkFailed`**, the single point every
failure message passes through on its way to storage.

Not at the call sites: there are ten, nine pass a raw `err.Error()`, and the eleventh will not
know the policy exists. Not in an application service: infrastructure must not import
application (CLAUDE.md §3), and the layer that was leaking is infrastructure.

### Consequences

- Every current and future `MarkFailed` caller is covered without knowing it.
- `TestMarkFailedRedactsBeforeStoring` parses the AST, so it fails when the call is deleted and
  when it is commented out.
- `RedactErrorForAudit` is kept as a delegating name so
  `TestLogSyncFailed_RedactsBeforeStoring` keeps meaning what it says — that test exercises a
  CALL SITE rather than the function, and that distinction is what exposed the leak.

### The general lesson

A guard that only one layer can reach is a guard on the layer that was not leaking. When a
redaction, validation or check exists, ask which paths can reach it before concluding the class
of bug is handled.

## ADR-067: Currency display — Frankfurter rates in our own table

**Date:** 2026-12-25
**Status:** Accepted (dependency and schema approved by the owner, 2026-12-25)

### Context

Partners are paid by Shopify in their own payout currency. The owner, based in India, wants to
read figures in INR. Three reviews preceded this decision and each overturned the previous
proposal; the surviving shape is narrow.

### Decision

1. **One new dependency: Frankfurter** (`api.frankfurter.dev`), serving ECB daily reference
   rates. No API key, historical ranges in one request, commercial use and caching permitted.
   ECB quotes against EUR, so USD→INR is a **derived cross-rate** — acceptable for an
   indicative display figure, and the `source` column records it.
2. **One new table, `fx_rates`, append-only.** A corrected rate is a new row; nothing is ever
   `UPDATE`d. `rate_date` (the date the rate is *for*) and `observed_at` (when we fetched it)
   are separate columns, because a Saturday conversion uses Friday's `rate_date` and a reader
   must see that rather than infer it.
3. **No API call on any request path.** One sync a day into our table; every conversion reads
   the table. An outage costs staleness, not a 500.
4. **The sync is not hour-triggered.** It reads `MAX(rate_date)` and fetches that+1..today as a
   single time-series request. The existing `daily_catchup_scheduler` keeps `lastRunDate` in
   memory and only fires when `now.Hour() == targetHour`, so a restart inside the hour re-runs
   and an outage across it skips the day. Catch-up sync self-heals via `lookbackDays`; an
   append-only rate table would keep a permanent hole. This design makes the backfill and the
   daily job the same code path.
5. **Conversion happens at the HTTP handler boundary only** — never in the ledger rebuild or
   the snapshot replay.
6. **Two conversion policies, never mixed in one chart:** realised flows at the last trading day
   on or before their transaction date; run-rates (MRR, revenue-at-risk) at one period-end rate.
7. **Forecasting is excluded.** It fits a regression over 12 months of snapshots; fed converted
   figures it extrapolates FX drift as revenue growth. The MRR **trend** is excluded for the
   same reason — one rate applied to a series misstates every point but the last. Both
   endpoints therefore report their own **native** `currency`, and the dashboard labels those
   two cards "— native" while a conversion is active, rather than letting them inherit the
   converted label from the KPI cards above them (C3, 2026-12-25).
8. **Staleness bound: `currency.maxRateStaleness = 10 days`.** A lookup that finds only a rate
   older than that returns `ErrRateTooStale` and the handler answers **503** — never a figure
   converted at a stale rate, and never native figures relabelled with the requested currency.
   Ten days covers a long weekend plus a holiday run plus a few days of scheduler outage.
9. **The synced pairs are derived from the offered display currencies**, not listed separately:
   `currency.SyncPairs()` = (`SettlementCurrencies` × `DisplayCurrencies`) minus identity. Two
   hand-written lists had already drifted — `USD/EUR` fetched forever and read by nothing,
   `EUR→USD` never fetched at all, so a EUR-settled partner choosing USD got a permanent 503,
   because `Converter` does a direct pair lookup with **no inversion** (C2, 2026-12-25).

### Scope: 3 of ~18 money endpoints convert

Only `/metrics` (`GetMetricsByPeriod`), `/metrics/latest` (`GetLatestMetrics`), `/reports/mrr`
and `/reports/earnings` honour `?display_currency=`. Every other money-bearing endpoint — the
remaining reports, the payout surfaces, the public Revenue API — serves **native** figures and
always has.

That is a deliberate stopping point (the Task 4e ruling: one realised-flow surface, one
run-rate surface, and the dashboard, which is the minimum that exercises both conversion
policies). It is also a real user-facing inconsistency: the preference is **global**, so a user
who selects INR sees ₹ on three screens and $ on twenty, with nothing on those twenty
explaining why. Recorded in `future.md` rather than papered over, because the fix is either a
per-screen native marker or a documented statement of scope, and both are product decisions.

### Consequences

- Re-derivability (ADR-062) is preserved **by construction**, not by test. Converting inside the
  replay would make a snapshot a function of `(transactions, rates-as-of-now)`, and
  `TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays` **would stay green** while that
  broke — both replays read the same table milliseconds apart. An AST guard asserts the
  converter is absent from the replay, because the absence of a dependency is observable where
  the instability is not.
- A missing rate must **error**, not fall back. Frankfurter never errors on an absent date; it
  silently returns the nearest earlier one, so a broken sync would otherwise serve an
  arbitrarily stale rate as current.
- Converted figures are never presented as reconcilable. ECB publishes reference rates "for
  information purposes only".
- "Native" and "USD" render identically for a USD-settled partner, so this is effectively a
  boolean for most users and an INR view for the owner. Recorded so nobody later costs it as a
  multi-currency platform capability.

### Rejected

- **A second converted amount stored per transaction.** It is a derived value in the one table
  called immutable, and it would not reach the surfaces that matter: `ReplaceForApp` wipes
  subscriptions every sync and the snapshot is replayed, so converted MRR needs the rate table
  at replay time anyway. The stored amount is a cache on top of the thing doing the work.
- **A second source (Firebase/Firestore) for the policy or rates.** It buys the ability to
  change a number while the backend is down, which is a window in which the number does nothing
  — the token only unlocks our API. It costs two sources of truth and a writable-config attack
  surface where none exists today.
- **RBI reference rates.** The right source the moment a figure must be reconciled against a
  bank statement, and wrong today: INR-only, an Indian holiday calendar misaligned with Shopify
  settlement, and no official API. Revisit if anything here ever becomes accounting-grade — at
  which point the settlement date is also needed, and that is not ingested.

---

## ADR-068: Boot refuses to serve on a migration failure or a schema behind the binary (2026-12-25)

**Status:** Accepted · **Spec:** `docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md`

### Context

`cmd/server/main.go`'s `run()` used to `zap.L().Warn(...)` and continue when
`migrator.Up()` failed, when the migrator itself failed to construct
(`NewMigrator`), or — before this task's schema-version guard existed at
all — when the applied schema was behind the binary. A process that never
verified its own schema still booted green, serving its first real
transaction-sync request only to fail on whatever migration shipped most
recently. This is the exact shape of defect the whole-branch review's own
"check which paths reach the guard" lesson is about: a guard that exists
(the AST test pinning `migrator.Up()`/`VerifyVersion`) was built around two
other bypasses that reached the same failure mode untested.

### Decision

A failed `migrator.Up()`, a failed `NewMigrator`, or a `*SchemaBehindError`
from `VerifyVersion` all abort boot — `run()` returns the error rather than
logging and continuing. `schema_boot_guard_test.go`
(`TestMigrationFailureAbortsBootRatherThanWarning`) pins all three
structurally, by parsing `main.go` as an AST rather than matching text, so a
`return` sitting in a comment or a renamed error variable cannot fake a pass.

### What stays a deliberate bypass, now logged

Two paths still never run the guard at all, and that is kept rather than
changed, because each reverses an earlier, separate decision:

- **No database connection.** `main.go` already chooses to boot without a DB
  (`"Server will start without database connection"`) so an operator can
  still reach `/health` and the Revenue API on a host where Postgres is
  unreachable. There is no schema to check against.
- **`MigrationsPath` configured empty.** A valid deployment choice (e.g. a
  read replica that never runs migrations itself).

Neither used to leave any trace. Both now log at `zap.Error` ("schema guard
did not run: ..."), so an operator reading logs from a host that never
verified its schema sees something unusual, without reversing either
pre-existing boot decision. `TestSchemaGuardBypassesAreLoggedAtError` pins
this, also via AST (not a running-server test — `run()` opens real listeners
and is impractical to exercise end-to-end for this).

### Consequence

`discoverErrVarForMethodCall` (the test's own AST helper) had a latent bug
only surfaced by adding `NewMigrator` as a third pinned case: it assumed
`Rhs[i]` lines up with `Lhs[i]`, which is false for a single call returning
multiple values (`migrator, err := f()` is one `Rhs` entry feeding two `Lhs`
slots). Fixed to use the last `Lhs` slot when `len(Rhs) == 1 <
len(Lhs)` — the Go idiom this codebase and the standard library both follow
for where the error lands.

---

## ADR-069: The schema-version comparison is `actual >= expected`, not `==` (2026-12-25)

**Status:** Accepted · **Spec:** `docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md`

### Context

ADR-068's boot guard needs to decide, on every boot, whether the applied
schema is safe for this binary to run against. The naive comparison is
equality: the binary expects version N, so refuse unless the applied
version is exactly N.

### Decision

The comparison (`internal/infrastructure/persistence/schema_version.go`,
`verifyVersion`) is `actual < expected` → refuse; anything else, including
`actual > expected`, is accepted. Equivalently: **`actual >= expected`
passes.**

### Why

A rolling deploy necessarily runs old binaries against a newer schema for
the duration of the rollout — the migration that adds column N+1 is applied
to the shared database before every replica has been swapped to the binary
that reads it. Equality would make every still-rolling-out OLD replica
refuse to serve the instant the new migration lands, which is the opposite
of what a rolling deploy is for. `>=` catches the one case this guard
exists for — **the binary ahead of the schema**, where it would read columns
that do not exist yet — and tolerates the forward-compatible one — **the
schema ahead of the binary**, which an old binary that does not know about
the new column simply ignores.

### Consequence

`ExpectedSchemaVersion` must still be bumped in the same commit as the
migration that introduces it (existing discipline, enforced by
`TestExpectedSchemaVersionMatchesTheMigrationsOnDisk`), or the newly-shipped
binary would itself look "ahead of schema" and refuse everywhere until the
matching migration runs.

---

## ADR-070: One crash-recovery sweep lease name, not three (2026-12-25)

**Status:** Accepted · **Spec:** `docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md`

### Context

`RecoverOnStartup`, the periodic `recoverStuckJobs`, and
`recoverOrphanedPending` are three entry points into the same crash-recovery
machinery. An earlier version gave each its own lease name ("startup",
"periodic", "pending") so that `recoverStuckJobs` (holding "periodic") could
call into `recoverOrphanedPending` (holding "pending") without
self-deadlocking on its own lease.

That made "one sweep at a time" actually mean "one sweep of each KIND at a
time": container B's `RecoverOnStartup` ("startup" lease) could run
concurrently with container A's ticker-driven `recoverStuckJobs` →
`recoverOrphanedPending` ("periodic" + "pending" leases) — three different
names, so none of the three `AcquireSweepLease` calls ever contended with
each other across instances. Both passes re-enqueue the same `pending` rows
off a `queuedJobIDs` snapshot taken before either sweep enqueues anything,
which is exactly the double-enqueue this sweep exists to prevent.

### Decision

**One lease name, `sweepLeaseName = "recovery-sweep"`**
(`internal/infrastructure/queue/recovery.go`), shared by every sweep entry
point across every instance.

### Consequence

`recoverStuckJobsImpl` must NOT call the leased `recoverOrphanedPending`
wrapper — holding the lease already, it would try to acquire the same name
again and always decline. It calls `recoverOrphanedPendingImpl` directly.
This also means a periodic tick mints exactly one correlation id for both
halves of its work, rather than two unrelated ones that make the log trail
across both sweeps harder to follow.

---

## ADR-071: The nightly catch-up claims its watermark AFTER the per-app loop, not before (2026-12-25)

**Status:** Accepted · **Spec:** `docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md`

### Context

`DailyCatchupScheduler.check()` reads the watermark (`LastRunDate`) before
doing any work — mirroring `FXRateScheduler`'s `LatestRateDate` read — and
only claims it (`ClaimRun`) once the per-app sweep (`enqueueAll`) has
finished. The original spec (§"watermark write", lines 251–252) called for
the opposite shape: a conditional `UPDATE ... WHERE last_run_date <
$today` whose rowcount gates the loop, i.e. claim-then-run, and argued "a
read-then-write watermark is no safer at N than `lastRunDate`" (the old
in-memory field this replaced).

**This is a deliberate deviation from the written spec, not a drift from
it — the spec is corrected below, not the code.**

### Decision

Claim-AFTER-loop, read-before-loop (`daily_catchup_scheduler.go:150-192`):

```
LastRunDate (read, gates whether to run at all)
  → enqueueAll (the per-app sweep)
  → ClaimRun (write, after the loop completes)
```

### Why claim-then-run was rejected

Claiming first (the spec's proposed shape) means one app's
`DuplicateActiveJobError`, or this process dying partway through the loop,
leaves the watermark advanced while other apps were never actually
enqueued — and nothing would ever retry them that day, because the
watermark already says "done". Claiming after means a partial run leaves
the watermark unclaimed, so a LATER tick the same day (still passing the
read-gate, since the watermark was never advanced) retries the whole night,
including whatever app was blocked earlier.

### What this shape does and does not buy at N instances

It is true, as the spec's rejected text argued, that a plain read-then-write
is not race-free at N>1: two instances can both read "not yet run today" and
both proceed into `enqueueAll` before either calls `ClaimRun`. What this
design actually buys is **narrower than full mutual exclusion**:

- **It buys correctness of the common case** — a single instance, or N
  instances on a normal schedule where ticks land minutes apart — because
  the read-gate stops every tick after the first from re-running the sweep
  for a day already claimed.
- **It does NOT buy protection against two instances racing within the same
  tick window.** `TestCatchupDoesNotRunTwiceInOneDay`
  (`daily_catchup_watermark_test.go`) exercises three SEQUENTIAL `check()`
  calls on one scheduler, which cannot model that race, and its comment has
  been corrected (2026-12-25) to say so plainly rather than imply broader
  coverage.
- **The failure mode of the race, if it happens, is a duplicate sweep for
  one day** — redundant `EnqueueCatchupSync` calls, not data corruption:
  `DuplicateActiveJobError` and the queue's own lock manager are what make a
  duplicate enqueue harmless downstream. `check()` already logs this
  possibility ("this tick's enqueues may be a harmless duplicate race") when
  `ClaimRun` reports `claimed == false`.
- Closing the race fully would need the spec's original claim-first,
  rowcount-gated shape PLUS a way to un-claim on partial failure (e.g. a
  claimed-but-incomplete marker), which is more mechanism than this task's
  scope. Recorded in `future.md` as a candidate if N-instance exactness ever
  becomes a requirement rather than a tolerated harmless duplicate.

### Consequence for the spec

`docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md`
§"watermark write" (lines 251–252) and §"transaction with SELECT ... FOR
UPDATE" (line 422, see below) are corrected with a dated addendum rather
than the code being changed to match them — both deviations are right on
the merits, for the reasons above and in ADR-072.

---

## ADR-072: `updateUserPlanTier` uses a single `UPDATE ... FROM (SELECT ...) RETURNING`, not a transaction with `SELECT ... FOR UPDATE` (2026-12-25)

**Status:** Accepted · **Spec:** `docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md`

### Context

The spec (line 422) called for `updateUserPlanTier` to move into an explicit
transaction using `SELECT ... FOR UPDATE` to lock the row before updating
it — the standard shape for "read a row, decide, then write it" under
concurrent callers.

### Decision

Delivered instead as a single statement
(`internal/infrastructure/persistence/user_repository.go:110-145`):
`UPDATE ... FROM (SELECT ...) ... RETURNING`.

### Why this is better, not just different

A single statement gives Postgres the same row-lock guarantee a
transaction with `SELECT ... FOR UPDATE` would, for free — there is no
window between a `SELECT` and a later `UPDATE` for another writer to land
in, because there is only one round trip and one statement for Postgres to
serialize. It removes:

- the need to manage an explicit transaction (`BEGIN`/`COMMIT`/`ROLLBACK`)
  for what is, in the end, one conditional write;
- a second round trip to the database;
- the class of bug where the transaction's isolation level or an early
  `return` forgets to `COMMIT`/`ROLLBACK` on some path.

### Consequence for the spec

Corrected in `docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md`
§line 422 with a dated addendum rather than rewriting `user_repository.go`
to match the original, inferior shape.

---

## ADR-073: Refuse the legacy HTTP sync route rather than add a lock manager to `SyncService` (2026-12-25)

**Status:** Accepted · **Found by:** the mutual-exclusion derivation review, closed by Task 12
of `docs/superpowers/sdd/2026-12-25-multi-instance-phase1/`.

### Context

`POST /api/v1/sync/{appID}` and `POST /sync/transactions/{appID}` reach
`SyncHandler.SyncApp`/`SyncAllApps` → `SyncService.SyncApp` →
`RebuildFromTransactions`, synchronously. `SyncService` holds no lock
manager at all, and the handler was built unconditionally in `main.go` —
gated only on its own repository dependencies being present, never on
`cfg.Queue.Enabled` (there was no `if !cfg.Queue.Enabled` block at that
call site; corrected 2026-12-25, doc wave — an earlier version of this ADR
invented one) — so two concurrent requests (or one request racing a queued
`transaction_sync`) could rebuild one app's ledger at once, with no
precondition and no race window. Task 8 already made `SyncScheduler` refuse
to start over this exact property in `SyncService`; the HTTP route to the
same service was never touched.

Two fixes were possible: give `SyncService` the same `LockManager` the
queue path uses, or refuse the route while the queue owns syncing.

### Decision

Refuse. `SyncHandler.SyncApp` and `SyncHandler.SyncAllApps` now check a
`queueEnabled` flag — set from `cfg.Queue.Enabled` in `main.go`, the same
config `SyncScheduler` already checks — and respond `409 Conflict`, naming
`POST /api/v1/sync/enqueue/{appID}`, instead of running the rebuild. The
guard lives in the handler, not the router, so an operator who hits the old
route gets an explanation instead of a 404 that reads like a deploy fault.
When the queue is off, the guard does not fire: there is no `/enqueue`
alternative in that configuration, and `SyncScheduler` already refuses to
boot, so the legacy route is the only sync path that exists and must keep
working.

### Why not lock `SyncService`

`SyncService` is the pre-queue sync path, kept specifically for
`QUEUE_ENABLED=false` deployments. Giving it a lock manager would mean
maintaining **two** locked sync implementations — the queue's
(`internal/infrastructure/queue`, with heartbeats, TTLs and a steal path)
and a second, simpler one bolted onto `SyncService` — for a route whose
only live callers, once the queue is on, are operators and internal
cron hitting a path the product no longer needs. Refusing is strictly
less code and removes the unlocked path instead of giving it a second,
parallel locking mechanism to keep in sync with the first.

### Verification

`TestLegacySyncRoutesRefuseWhenQueueEnabled`,
`TestLegacySyncAllAppsRefusesWhenQueueEnabled` and
`TestLegacySyncRoutesStillWorkWhenQueueDisabled`
(`backend/internal/interfaces/http/router/unlocked_rebuild_test.go`).
Mutation-checked: short-circuiting the guard to always return false made
the two "refuse" tests fail with 401 instead of 409, while the
"still works when disabled" test correctly kept passing; restored after
confirming.

### Related finding, same review

`demo_service.go:160` (corrected 2026-12-25, doc wave: was `:144`, a blank
comment line two lines above the call) is a fourth unlocked `RebuildFromTransactions`
caller, reachable via `POST /api/v1/demo` with no queue gate. Traced (not
guessed): `DemoService.Enable` creates the demo app with `entity.NewApp`,
which assigns a fresh `uuid.New()` ID on every call, so concurrent calls
for one partner account never target the same appID — the precondition
this ADR's hazard requires. It does not need this guard. See `future.md`
for the distinct, lower-stakes bookkeeping issue (duplicate demo apps)
this tracing surfaced instead.

### Addendum 2026-12-25 (fix round 1 of 5): a fifth route, found by review

The brief for this ADR verified `appHandler.SetSyncTrigger`'s fallback
condition by reading a line, not evaluating it: the guard was
`queueSyncService != nil`, not `!cfg.Queue.Enabled`. `queueSyncService` is
nil whenever `cfg.Queue.Enabled && redisClient != nil && syncJobRepo !=
nil && …` fails — including "queue enabled, Redis down," which `main.go`
logs as `Warn`, not fatal. So at one instance, with
`QUEUE_ENABLED=true` and Redis unavailable, every HTTP route this ADR
guards answers 409 — and `POST /api/v1/apps/select` →
`AppHandler.SelectApp` → `SyncTrigger.TriggerSync` → `SyncService.SyncApp`
→ `RebuildFromTransactions` (a fire-and-forget goroutine,
`sync_service.go:136-147`) still runs, unlocked, in exactly the deployment
state the guard believes it is protecting.

**Decision, extending this ADR's own logic:** refuse here too, not lock.
`cmd/server/sync_trigger.go` extracts the wiring decision into
`chooseSyncTriggerMode(queueEnabled, haveQueueSyncService,
haveSyncService)`: wiring the unlocked `SyncService` trigger now requires
`!cfg.Queue.Enabled`, not merely "the queue trigger wasn't built." When the
queue is enabled and unavailable, no trigger is wired — no auto-sync on
app selection, rather than an unlocked one. Pinned by
`TestChooseSyncTriggerMode` (`cmd/server/sync_trigger_test.go`), table-
tested and mutation-checked: reverting to the old `queueSyncService == nil`
check made the critical case (`queueEnabled=true,
haveQueueSyncService=false, haveSyncService=true` — the Redis-down case)
fail, want `refused`, got `direct`; restored after confirming.

**The wiring itself was also pinned at the time**, closing a gap the first
round's own mutation testing did not reach: `SyncHandler.queueEnabled`
defaulted to `false` on a bare struct, so deleting `main.go`'s
`.WithQueueEnabled(cfg.Queue.Enabled)` call compiled and left every
existing test green — the router tests built their own `SyncHandler` and
called `WithQueueEnabled` directly, never exercising `main.go`'s wiring.
`TestSyncHandlerIsWiredWithQueueEnabled`
(`internal/infrastructure/persistence/sync_handler_queue_wiring_guard_test.go`)
parsed `main.go` as an AST (same technique as
`schema_boot_guard_test.go`), discovered the variable `NewSyncHandler`'s
result was assigned to, and failed if that variable never called
`.WithQueueEnabled(...)` anywhere in `run()`. Mutation-checked at the time:
deleting the wiring line from `main.go` still built; the AST guard failed;
restored after confirming.

**Superseded 2026-12-25 (doc wave, PR #183, commit `3151158`, "QueueOwnsSync
is a required argument, not an optional setter").** The `WithQueueEnabled`
setter no longer exists. `handler.NewSyncHandler` now takes
`queueOwnsSync QueueOwnsSync` as a required positional constructor argument
(`internal/interfaces/http/handler/sync.go:41`, `:47`), so a bare
`*SyncHandler` can no longer exist with the unsafe default — the compiler
enforces what the AST guard above only approximated. That guard test was
retired for exactly this reason; its own comment now records why
(`sync_handler_queue_wiring_guard_test.go:22-26`): "a guard that only
approximates a compiler check is worth deleting once the compiler can do
it."

Also corrected: `unlocked_rebuild_test.go`'s original "queue disabled"
test asserted only `Code != http.StatusConflict`, which a 401 (the actual
prior result — the handler never got past its own `UserFromContext`
check), a 404, or a panic-turned-500 would equally satisfy. It now
authenticates the request (injecting a user via
`middleware.SetUserContext`, the same context key `AuthMiddleware` sets)
against a `SyncHandler` wired with a real `SyncService` and fake
repositories, and asserts the response is 200 with a body that shows the
sync actually ran — proving the route still *works*, not merely that it
doesn't 409.

### Addendum, 2026-12-25: queued sync is the only supported mode

Writing out the three places that now branch on `QUEUE_ENABLED` made a
consequence visible that none of the twelve tasks stated, and it is larger than
any of them individually: **`QUEUE_ENABLED=false` is no longer a supported
configuration. The process refuses to boot.**

`cmd/server/main.go` reaches `SyncScheduler.Start` only under
`if !cfg.Queue.Enabled`, and `Start` unconditionally returns an error (ADR-073's
own guard), which `run()` returns. So the direct-sync configuration exits at
startup rather than running degraded.

That is the right outcome — "queue disabled" meant "rebuild ledgers with no
mutual exclusion", which is the condition this whole branch was written to
remove — but it had not been decided, only arrived at. Deciding it now:

**The pre-queue `SyncService` path is retired.** It remains in the tree, reachable
by nothing in a running process:

| Entry point | State |
|---|---|
| `SyncScheduler` | refuses to start (ADR-073) |
| `POST /api/v1/sync/{appID}`, `/sync/transactions/{appID}` | 409 while the queue owns syncing |
| `POST /api/v1/apps/select` auto-sync | `chooseSyncTriggerMode` wires nothing when the queue is enabled but unreachable |
| `QUEUE_ENABLED=false` | process exits at boot |

**Consequences to accept:**

- Redis is now a hard dependency for syncing. With it down there is no sync at
  all, rather than an unlocked one. That is deliberate: a silent unlocked rebuild
  is worse than a loud absence.
- The flag on `SyncHandler` stays, and its "allow the legacy route" branch is
  unreachable in production. It documents intent at the call site and costs
  nothing; see the note in
  `internal/interfaces/http/router/unlocked_rebuild_test.go`.
  **Amended 2026-12-25 (PR #183, I7):** it is now
  `handler.QueueOwnsSync`, a **required** argument of `NewSyncHandler`, not the
  `WithQueueEnabled` setter it was. The setter's zero value was the unsafe
  direction — a bare `*SyncHandler` ALLOWED the legacy route — so forgetting the
  one wiring line in `main.go` compiled, passed every test, and disabled the
  guard in production only. An AST guard approximated the compiler there and has
  been deleted now that the compiler does the job.
  `TestLegacySyncRoutesRefuseWhileTheQueueOwnsSyncing` was added at the same
  time: the 409 itself was asserted **nowhere** — `routerWithQueueEnabled` had no
  callers at all.
- `TestLegacySyncRoutesStillWorkWhenQueueDisabled` was **deleted**, not kept. It
  passed, and it pinned a state the process cannot be in — and a test for an
  unreachable configuration reads as a supported one to the next person.

**What would reverse this:** giving `SyncService` its own lock manager, which
ADR-073 declined because it would mean maintaining two locked sync
implementations. If that is ever done, this addendum comes out with it.

---

## ADR-074: The startup recovery sweep retries on a bounded schedule when it cannot take the lease (2026-12-25)

**Context.** Before the sweep lease (ADR-070), `RecoverOnStartup` always ran. With
the lease, a process that dies MID-sweep leaves the lease behind for up to
`sweepLeaseTTL` (5m), and a restart inside that window declines and does nothing.
A container in a crash loop therefore performs **no startup recovery at all**, and
the stuck jobs wait for the 10-minute periodic ticker — which the next crash
interrupts as well.

**Options considered.**

| Option | Why not |
|---|---|
| A shorter lease for the startup sweep | Wrong at the other end: the lease must outlast a real sweep (a full `FindByStatus` scan plus per-job re-enqueues). |
| Accept and document | Leaves the crash-loop case with no recovery for as long as the loop lasts. |
| **Bounded retry (chosen)** | Covers exactly the window a stale lease can occupy, and nothing more. |

**Decision.** A declined startup sweep retries in the background: at most
`startupSweepMaxRetries` (10) attempts at `startupSweepRetryInterval` (30s), whose
product is deliberately `sweepLeaseTTL`. Each attempt is a single `SETNX`. It stops
at the first sweep that runs, at `Stop()`, and at context cancellation, and it never
blocks boot. Giving up is logged at Warn and the periodic sweep takes over.

**Consequence to accept:** if the lease was held by a LIVE sweep on another
instance, a later attempt may run a second sweep just after that one finished. That
is what the 10-minute ticker would have done anyway, and the sweep is idempotent —
it acts only on jobs with no heartbeat.

**Not an unbounded wait, by construction.** `TestStartupSweepRetryIsBounded` holds
the lease forever and requires the give-up log line; `TestStartupSweepRetriesWhenTheLeaseIsUnavailable`
releases a stale lease and requires the sweep to run.

---

## ADR-075: Admin scheduler triggers publish to the scheduler role

**Date:** 2026-12-25
**Status:** Accepted
**Context:** `POST /api/v1/admin/notifications/daily-summary` and
`POST /api/v1/admin/sync/daily-catchup` held `*scheduler.NotificationScheduler` and
`*scheduler.DailyCatchupScheduler` directly and called `RunForHour` / `RunOnce`
synchronously, returning their counts. That works only while one process runs both the
admin API and the schedulers. Under the role split (ADR-074 / ROLE=api|worker|scheduler)
those handles are nil in the process serving `/admin`, so both endpoints would have
answered 503 on every instance an operator can reach.

| Option | Why not |
|---|---|
| Keep calling in-process | Only ever works on `ROLE=all`; a split deployment loses the trigger entirely. |
| HTTP call from api to scheduler | Needs service discovery and an internal auth hop for two buttons, and has no answer for "the scheduler is down". |
| **Publish over Redis (chosen)** | The trigger is already a job; the `lg:` queue conventions already exist. |

**Decision.** The handler publishes `{job_id, kind, params, enqueued_at}` to
`queue.AdminTriggerQueueKey` (`lg:admin:trigger:queue`) and answers **202** with the job
id. The scheduler role runs `adminTriggerConsumer`, which BRPOPs and calls the named
scheduler. `AdminTriggerPublisher` is a one-method interface on the handler, so the
handler keeps no dependency on `application/scheduler`.

**202 and a job id, not 200 and a count.** The count is the one thing a published trigger
cannot report, and a zero rendered as `users_notified` would be an invented value
presented as a result.

**Publishing never waits for a consumer.** `LPUSH` returns whether or not a scheduler
role is running, which is what lets the request answer promptly on a deployment whose
scheduler is down — and is also why the list is capped at
`queue.AdminTriggerQueueMaxDepth` (100), since otherwise every click on a consumer-less
deployment would grow it forever. The Redis write is additionally bounded at 3s so a
wedged Redis cannot hold the request to the server's 15s `WriteTimeout`.

**At the cap a publish is refused with 503, not trimmed to make room.** *(Corrected in
review, 2026-12-25.)* The first implementation was `LPUSH` + `LTRIM 0 max-1`, which was
wrong twice: `LTRIM` returns OK rather than a count and nothing read `LLEN` first, so a
drop was entirely silent; and because `LPUSH` prepends while the consumer `BRPOP`s the
tail, the entry it discarded was the **oldest — the next one due to execute**. The
operator had already been told `202` with a job id. Enqueueing is now one Lua script
(`adminTriggerPushScript`) that pushes only below the cap and reports the depth
otherwise, so nothing is ever dropped and the caller is told at the time.
`ErrAdminTriggerQueueFull` → **503**, not 502: nothing is broken, the scheduler role is
simply not draining, which is a different thing for an operator to act on. 202 would be
a claim that something was accepted when it was not.

**A failed publish is recorded too.** `auditOrRefuse` runs *before* the publish — it is
the authorization record, and keeping that order is what preserves the rule that an
unrecordable action does not run. But it then describes an action that may not have
happened, so a publish failure appends a second row under the same action with
`published: false` and the cause. Best-effort: a failed correction is logged loudly and
does not change the caller's answer.

**Unchanged:** the trigger is still a cross-tenant mutating action and still goes through
`auditOrRefuse` — an unrecordable trigger does not publish. `TestEveryAdminHandlerAudits`
now closes over one level of helper indirection by *discovering* which `*AdminHandler`
methods reach an audit call, rather than naming `publishTrigger`.

---

## ADR-076: One active scheduler per deployment, with a renewal timer of its own

**Status:** Accepted (2026-12-25) — multi-instance phase 2, task 4

**Context.** Phase 2 split the process into `api` / `worker` / `scheduler` roles, and
task 3 gated every scheduler's startup on `Role.RunsSchedulers()`. That makes one
scheduler instance safe. It does nothing for **two**: both answer true to the predicate
and both start the same nightly tickers.

The design note for this work said "renew each tick, TTL = 3× renewal". That rule is
borrowed from cron-like scheduling and is wrong here, because these are boot-phase
`time.NewTicker`s with work intervals of 24h (audit retention), 12h (sync), 6h (fx
rates) and 15m (catch-up, notifications). Under it, audit retention would hold a
**72-hour lease** — failover measured in days, which is strictly worse than the
`restart: unless-stopped` the compose file already provides.

**Decision.** `scheduler.LeasedScheduler` wraps one pass of work behind a named Redis
lease, **inside** the role gate rather than instead of it: the role decides whether this
process is in the running at all; the lease decides which of the N scheduler instances is
the active one. It runs **two independent timers**:

- a **renewal** ticker on the lease's own cadence (`defaultLeaseTTL` 90s ÷ 3), which both
  renews a held lease and attempts to acquire one it does not hold. Failover is therefore
  bounded by the TTL, never by the work interval;
- a **work** ticker on the wrapped scheduler's interval, gated on holding the lease.
  Standbys tick too — the gate is what keeps them silent — so the gate inside the work
  loop is load-bearing, not decorative.

Three further properties:

1. **On acquiring, run once immediately.** The work tickers are boot-relative, so a
   standby that takes over at 03:05 would otherwise wait out its own next tick — up to 24
   hours after the failover it just absorbed.
2. **A pass aborts mid-way when the lease is lost.** The catch-up sweep walks every
   partner and every app, and the notification pass walks every user; losing the lease at
   item 4 of 7 means the new holder has already started its own pass. Both consult a lease
   gate **between units of work**, not only at entry.
3. **A refused renewal is a loss; an errored renewal is not.** `ok=false` is evidence
   another instance holds the lease, so the holder stands down. An error says nothing about
   who holds the key — and if Redis is genuinely down, nobody else can acquire it either —
   so the lease is kept and the next renewal (several, before the TTL) retries.

**Which schedulers actually need this** (recorded in `AllLeaseNeeds()` in
`internal/application/scheduler/lease.go`, not only here):

| Scheduler | Unsafe at N? | Why |
|---|---|---|
| notification | **yes** | `lastCheckedHour` is per-process, so N instances send N copies of every daily summary — N real emails to a real user. **The lease closes the concurrent case only** — see the correction below |
| daily_catchup | **yes** | `LastRunDate`/`ClaimRun` is a read-then-write with no lock between; parked in `future.md` under "DailyCatchupScheduler's watermark race at N instances (ADR-071)", and `DuplicateActiveJobError` absorbs the duplicate downstream |
| fx_rate | **yes** | **not** "safe — append-only", as the earlier spec text claimed: `fx_rates` PK is `(base, quote, rate_date, observed_at)` with `observed_at DEFAULT NOW()`, so two instances inserting the same ECB rate write two rows and `ON CONFLICT DO NOTHING` never fires |
| audit_retention | no | idempotent `DELETE WHERE`; wrapped for uniformity, though N passes are N concurrent large DELETEs |
| sync | — | **not wrapped.** `SyncScheduler.Start` unconditionally returns an error and `run()` has no callers (ADR-073), so there is no loop to gate; wrapping it would read as coverage it does not have |

**`RenewSweepLease` was added to `LockManager`.** Phase 1's `AcquireSweepLease` /
`ReleaseSweepLease` cannot renew between them: Acquire is `SET NX`, so a live holder
calling it on its own lease always declines and a false return is indistinguishable from
"someone else took it". The only composition of the two that extends a TTL is
release-then-reacquire, which **deletes the key the lease is made of** — and in that
window a standby's `NX` succeeds and two instances both believe they are active. The new
method is compare-and-`PEXPIRE`, mirroring the existing `ExtendLockIfOwner`.

**Consequences.**
- With Redis absent (queue disabled) there is no lease; each scheduler falls back to its
  own unleased loop and logs a Warn naming the limitation. That is correct for the
  single-instance deployment that configuration describes. **Running N instances with
  Redis off is the one unsafe combination.**
- The wrapped schedulers' own `Start()` is no longer called on the leased path, so
  `NotificationScheduler`, `DailyCatchupScheduler` and `FXRateScheduler` gained the
  `started` guard `SyncScheduler.Stop` already had: `Stop()` on a never-started loop would
  otherwise `close(stopCh)` and block forever on a `doneCh` nothing will close — a hang to
  SIGKILL from the shutdown drain, which calls `Stop` on every scheduler it constructed.
- `TestNoSchedulerStartsOutsideItsLease` pins the mistake that actually matters:
  re-adding a bare `notificationScheduler.Start(ctx)` next to the leased start compiles,
  boots, passes every scheduler test, and is invisible until a second replica exists.

**Corrected in review, 2026-12-25 — the lease bounds concurrency, and this ADR claimed
more than that.** The table above recorded `notification` as the one scheduler unsafe at N
and presented the lease as its fix. The lease closes the **concurrent** case; it does
nothing for the **handover** case, and no lease can, because the two passes never overlap:

> `lastCheckedHour` is per-process and a new holder starts at `-1`, while `renewOrAcquire`
> pushes `runNow` so it runs a pass immediately on acquiring. A user's summary hour is
> 09:00, holder A sends at 09:00, the scheduler service is rolled at 09:02 — which is how N
> instances get deployed — A releases, B acquires within a renewal interval, runs
> immediately, `lastCheckedHour == -1 != 9`, and **every user in that hour gets a second
> real email and push.**

Not a regression (the pre-lease `run()` also ticked immediately on start), and not fixable
by anything in this ADR. The closer is **task 5's `sent_notifications` table**, keyed
`(user_id, app_id, sent_date, hour, kind)` — a durable per-user-per-hour marker turns the
gate from "did *this process* already handle hour 9" into "was this user's hour-9 summary
already sent, by anyone". Recorded in `future.md` under "The notification lease does not
survive a handover"; deliberately not built here, because task 5 owns that table and a
second in-memory workaround would be a third place to get this wrong.

**Also corrected: the two lease gates in `LeasedScheduler` are equivalent mutants.** The
ticker gate in `workLoop` and `runPass`'s own `held` check are both kept — `runPass` has
two callers and the `runNow` path is ungated, so that check is the only thing standing
between a future second producer of `runNow` and a pass run without the lease. But while
`runNow` has exactly one producer the two are behaviourally identical: **removing either
one alone leaves the whole suite green**, and only removing both is detected. A refactor
deleting just one is invisible to the tests, which is now stated in `verification.md`
rather than implied by a row reading as though each site were pinned.

---

## ADR-077: `QueueConfig.Enabled` splits into `OwnsSync` and `RunsWorkers`

**Status:** Accepted (2026-12-25, commit `c8a2e57`) — multi-instance phase 2, documented
retroactively as part of the phase-2 documentation task (task 9), because it shipped as a
`refactor:` commit with no ADR at the time.

**Context.** `cfg.Queue.Enabled` meant three different things at three different call
sites before the role split existed:

- whether `SyncHandler`/`SyncAllApps` must refuse the legacy HTTP sync route (ADR-073's
  `QueueOwnsSync` argument);
- whether this process should start the queue's worker pools and `RecoveryService`
  (`role.RunsWorkers()`-gated construction, `main.go:1096`, `:1181`);
- whether `SyncScheduler` — which always errors on `Start()` (ADR-073: `SyncService` has
  no lock manager) — must be skipped rather than started (`main.go:464`, the
  `!cfg.Queue.OwnsSync && !cfg.Queue.RunsWorkers` gate).

One boolean cannot express all three once a dedicated `ROLE=api` process exists: that
process must own sync (refuse the legacy route) while never starting worker pools —
`OwnsSync=true, RunsWorkers=false`, a pairing a single `Enabled` flag has no way to write.

| Option | Why not |
|---|---|
| Keep one boolean, add a second env var read elsewhere | Does not change what the struct itself can represent; the three call sites would still disagree about what "enabled" means. |
| Replace `Enabled` outright | `QUEUE_ENABLED` is a live operator-facing switch (a Hetzner `.env` sets it); removing it breaks that deployment on upgrade with no transition. |
| **Split into two fields, keep the alias (chosen)** | Preserves the existing operator-facing switch exactly, while giving new code (the role split) the two independent meanings it needs. |

**Decision.** `QueueConfig` gains `OwnsSync` and `RunsWorkers`. `Enabled` stays as a
documented deprecated alias: setting `QUEUE_ENABLED` still sets all three fields
(`config.go:437-443`), so an existing deployment's behaviour is unchanged by this split
alone. `QUEUE_OWNS_SYNC` / `QUEUE_RUNS_WORKERS` set the two meanings independently, applied
AFTER the alias so they can override it — which is what lets `ledgerguard-api`'s Compose
environment set `QUEUE_OWNS_SYNC: "true"` and `QUEUE_RUNS_WORKERS: "false"` explicitly
(`deploy/cohost/docker-compose.cohost.yml:220-226`) rather than relying on the alias to
produce that pairing, which it structurally cannot.

**The scheduler-refusal gate is keyed on `!OwnsSync && !RunsWorkers`, not on
`RunsWorkers` alone, and this is not an oversight.** `SyncScheduler.Start` is
unconditionally fatal at boot (ADR-073), so the gate that decides whether to call it must
stay `true` (skip) for every configuration where something else already owns syncing —
including `OwnsSync=true, RunsWorkers=false`, the exact pairing this split exists to allow.
Keying the gate on `RunsWorkers` alone, as an earlier draft of this change specified
literally, would call `Start()` for that configuration and crash the process at boot — the
opposite of what the split was for. Recorded in the commit message as "flagged for
reviewer sign-off" at the time; restated here as settled, since no review reopened it.

**Residual test gap, recorded rather than silently left.** Mutation testing at the time
found that deleting the `QUEUE_RUNS_WORKERS` env-override block compiles and leaves
`go test ./...` green, because the existing test's expected `RunsWorkers` value happened
to equal its zero-value default. `TestOwnsSyncAndRunsWorkersAreIndependentlySettable`
(`internal/infrastructure/config/queue_flags_test.go`) catches the symmetric mutation on
`QUEUE_OWNS_SYNC`; the `RunsWorkers` side of that same test does not, because of the
coincidental default. Not closed by this ADR — recorded so it is not mistaken for a gap
this document resolved.

---

## ADR-078: `/metrics` is reachable only on the `api` role, behind the existing internal-key middleware

**Status:** Accepted (2026-12-26, commit `67e9d08`) — multi-instance phase 2 Task 8,
documented retroactively as part of the phase-2 documentation task (task 9).

**Context.** Phase 2's role split (ADR-074) gave `worker` and `scheduler` instances a
separate, minimal router — `router.NewHealthOnly`, serving `/health` and nothing else
(ADR-074's listener requirement). Task 8 added three Prometheus instruments
(rate-limit wait time, full-sync duration, live queue depth) and had to decide where the
scrape endpoint lives relative to that split, and relative to the existing authenticated
surface.

| Option | Why not |
|---|---|
| Mount `/metrics` on every role | `worker`/`scheduler` have no `router.New()` call at all under the health-only path — mounting it there means giving those roles a second router, undoing the reason `NewHealthOnly` exists (ADR-074: the surface must not be able to grow by accident). |
| Mount it unauthenticated, like `/health` | `/health` is already unauthenticated and reachable through nginx's `location /`; an unauthenticated `/metrics` would expose queue depth and per-org rate-limit figures to the same public surface. |
| **Mount it on `api` only, behind `InternalMW` (chosen)** | Reuses the existing internal-key middleware (already used for other operator-only endpoints) rather than inventing a second auth scheme for one route. |

**Decision.** `GET /metrics` is registered in `router.New` only when BOTH
`cfg.PrometheusHandler != nil` AND `cfg.InternalMW != nil`
(`internal/interfaces/http/router/router.go:166-167`); a deployment with no `INTERNAL_KEY`
configured gets no `/metrics` route at all, not an unguarded one — the fail-safe direction.
`router.NewHealthOnly`, the mux `worker` and `scheduler` actually run under
(`role.ServesOnlyHealth()`, `main.go:1539-1543`), defines no `/metrics` route at either
level: not because it is gated off, but because that mux has exactly one registered route
by construction (ADR-074). So "api role only" holds twice over — the route itself requires
the internal key, and the other two roles' router never has the route to begin with.

**Consequence, worse than "per-instance figures are simply unreachable" — checked against
the construction code, not assumed.** `FullSyncProcessor` is constructed, and
`SetMetrics(metricsRegistry.FullSyncDuration)` wired, inside the block gated on
`cfg.Queue.OwnsSync || cfg.Queue.RunsWorkers` (`main.go:1096`, `:1155`) — which is true on
BOTH `api` (`OwnsSync=true`) and `worker` (`RunsWorkers=true`). But `Process()` is only ever
called by a `WorkerPool.Start()`, which runs only `if role.RunsWorkers()` (`main.go:1181`)
— true on `worker`, false on `api`. So the `api` role's own `FullSyncDuration` histogram —
the one `/metrics` actually exposes, since that is the only role serving the route — never
receives an observation: it is constructed, wired, and permanently empty on the process
that can be scraped. The real observations happen inside the `worker` role's own
process-local Prometheus registry (`metricsRegistry` is a plain local variable in `run()`,
one instance per process, never shared), which has no `/metrics` route to read it from at
all. The metric is effectively write-only on `worker` and present-but-empty on `api` — not
"not visible," but visible and silently misleading if read as "zero full syncs have run."
`RateLimitWaitSeconds` and the Redis-backed queue-depth collector do not have this problem:
the partner-API rate limiter is constructed and used on `api` as well (it is what enqueues),
and queue depth is read live from Redis at scrape time rather than accumulated in-process,
so both report correctly from the `api` role. This ADR does not change any of this; it only
places the one endpoint that exists. Moving `FullSyncDuration` onto a Redis-backed
collector (the same shape `metrics.RegisterQueueDepth` already uses) or exposing `/metrics`
on `worker` as well would both fix it; neither is done here, and this gap is not yet
recorded elsewhere — see `future.md`.

**Superseded 2026-12-26 (multi-instance phase 2, task 8 fix1).** The option table above
rejected "mount `/metrics` on every role" on the grounds that `worker`/`scheduler` have no
`router.New()` call to mount it on. That reasoning was correct about `router.New`, but the
consequence this ADR itself documents — `FullSyncDuration` and `RateLimitWaitSeconds` are
genuinely produced inside the `worker` process and permanently unreadable from the only
role that could be scraped — made the rejected option the only one that actually closes
the gap; a Redis-backed collector (the other option this ADR floated) is explicitly out of
scope for a one-process-per-replica Prometheus model.

`router.NewHealthOnly` (`internal/interfaces/http/router/health_only.go`) now takes
`prometheusHandler http.Handler` and `internalMW func(http.Handler) http.Handler` and
mounts `/metrics` under the IDENTICAL gate `router.New` uses — both must be non-nil, or
the route does not exist at all — so ADR-074's "the surface cannot grow by accident"
property is preserved (there is still exactly one conditional route, not an open-ended
one), it just now includes `/metrics`. `cmd/server/main.go`'s `NewHealthOnly` call site
passes `metricsRegistry.Handler()` and `internalMW`, the same values `router.New`'s
`Config` receives. Each role now scrapes its OWN process's registry directly; this is
still one registry per process, scraped per-replica — it does not aggregate across
processes, which remains out of scope (Prometheus's own model is to scrape each replica).
See `future.md` ("~~FullSyncDuration is write-only on worker and permanently empty on
api~~ — FIXED 2026-12-26") and
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-8-fix1-report.md`.

## ADR-079: The Shopify Partner API rate limiter moves to Redis, fleet-wide per org

**Date:** 2026-12-26 · **Status:** Accepted · **Closes:** the correctness prerequisite for
a second `worker` instance (multi-instance phase 2/3, task 10)

**Context.** The rate limiter is keyed by partner **org**
(`shopify_partner_client.go`'s `getLimiterForPartner`); the sync lock is keyed by **app**
(`queue.LockManager`, `lock.go:36-38`). Two apps belonging to one org are therefore allowed
to sync concurrently by design — that is how the locking is meant to work, not a bug. With
one process, both apps' syncs share `c.limiters[orgID]` and respect one real budget. With two
processes, they are two private in-memory token buckets each granting a full budget against
one real Shopify quota, and nothing notices until Shopify starts returning 429s. **A second
worker is illegal until this is fixed** — this is the framing the brief insists on, and it is
correct: this ADR is a correctness fix, not a throughput one.

**Decision: eight sub-decisions, each made explicitly.**

| # | Decision | Chosen | Why |
|---|---|---|---|
| 1 | Redis error → fail open/closed | **Closed** | Took the brief's default. Phase 1 already made Redis a hard dependency for syncing (locks, queue, heartbeats); letting requests through unlimited on a Redis hiccup risks the Partner API access the whole product depends on. `RedisRateLimiter.Wait` returns the Redis error verbatim (wrapped), and `executeWithRetry` already aborts the whole request on any non-nil `Wait` error — no new plumbing needed. |
| 2 | Burst: fleet-global or per-instance | **Fleet-global** | Took the default — it is the entire point of the change. One Redis hash per org (`lg:ratelimit:partner:<orgID>`) holds `tokens`/`ts`/`penalty_until`; every instance's `Wait` reads and writes the same key via one atomic Lua script. |
| 3 | Initial fill on key creation | **Full** | Took the default, stated explicitly: a bucket born now (no existing Redis hash) starts at `burst` tokens, matching the pre-existing in-process `newTokenBucket`'s behavior (`tokens: float64(burst)`) so switching backing stores does not change an org's very first burst. |
| 4 | Wait strategy | **Lua returns a precise wait-until; the caller sleeps once** | Took the default. `waitScript` computes `(1 - tokens) / refill_rate` and returns it as a string; `RedisRateLimiter.Wait` sleeps exactly that long (respecting `ctx.Done()`) and then re-evaluates once, rather than polling Redis every ~333ms like the in-process poll interval would cost here. A second round trip only recurs under genuine cross-instance contention for the token that just became available — that is the shared budget working, not a design flaw. |
| 5 | 429 feedback | **Fleet-wide penalty** | Took the default. `RateLimitPenalizer.Penalize` (implemented by `RedisRateLimiter`, no-op on the legacy in-process adapter — a single process already IS the whole fleet) runs `penalizeScript`, which monotonically extends `penalty_until` on the shared bucket. `waitScript` checks `penalty_until` before granting a token even when ordinary refill would otherwise allow one through, so the penalty actually withholds requests fleet-wide rather than just resetting the bucket. `executeWithRetry`'s 429 branch calls `Penalize` with the `Retry-After` value when Shopify sends one, else `c.config.BaseBackoff`. |
| 6 | Empty org id | **Falls back to one shared bucket, same as before** | Took the default, covered for both limiter kinds: `legacyInProcessLimiter.Wait` and `RedisRateLimiter.Wait` both accept `orgID == ""` and route it to one shared bucket (the Redis-backed analogue of the legacy process-global `rateLimiter`) rather than skipping rate limiting — this is `AppHandler`'s path, which never calls `WithOrganizationID`. Covered by `TestExecuteWithRetry_PassesOrgIDThroughToLimiter`. |
| 7 | Rate source | **Per-call** | Took the default. `RedisRateLimiter` holds one fleet-wide `requestsPerSecond`/`burstSize` today, but `Wait` passes them to `waitScript` as `ARGV` on every invocation rather than baking them into the Redis hash at bucket creation — a future per-org override table is a lookup before the call, no interface or script change, and no migration of already-created buckets. |
| 8 | Cost vs request count | **Request count** | Took the default, stated explicitly: the bucket decrements by 1 per HTTP request, not by Shopify's GraphQL "cost" points — the same unit the pre-existing in-process `tokenBucket` used. Nothing in this codebase reads or tracks Shopify's returned cost today; adopting real cost-based accounting is future work (see `future.md`) and was out of scope here. |

**What was built.** `internal/infrastructure/external/partner_rate_limiter.go`:
- `PartnerRateLimiter` interface (`Wait(ctx, orgID) error`) and the optional
  `RateLimitPenalizer` interface (`Penalize(ctx, orgID, d) error`) — separate from
  `PartnerRateLimiter` because the legacy in-process limiter has nothing fleet-wide to do
  and should not be forced to implement a no-op method to satisfy a required interface.
- `RedisRateLimiter`, backed by `waitScript` and `penalizeScript` (both `redis.NewScript`,
  atomic, keyed by `lg:ratelimit:partner:<orgID>`, using Redis's own `TIME` command so
  refill math is correct even if instances' wall clocks are skewed).
- `legacyInProcessLimiter`, a zero-behavior-change adapter of the pre-existing
  `ShopifyPartnerClient.limiters` map / `rateLimiter` field to the same interface, so
  `executeWithRetry` has exactly one call site (`limiter.Wait(ctx, orgID)`) regardless of
  which backing store is active. **The in-process tokenBucket is not deleted** — ROLE=all,
  local dev, and any deployment with no Redis still work exactly as before.
- `ShopifyPartnerClient.partnerLimiter` (set via the new `WithPartnerRateLimiter` option)
  selects which implementation `executeWithRetry` uses; nil (no option passed) falls back
  to `legacyInProcessLimiter`.
- `cmd/server/main.go` installs `RedisRateLimiter` via `WithPartnerRateLimiter` whenever
  `redisClient != nil`, passing `metricsRegistry.RateLimitWaitSeconds` to
  `WithRedisRateLimiterMetric` — **the same `*prometheus.CounterVec`** the in-process path
  already reported to via `WithRateLimitWaitMetric`, so the
  `partner_api_rate_limit_wait_seconds_total` series (labeled `partner_org_id`, task 8) is
  continuous across this change rather than resetting under a new name.
  `redisClient == nil` (no Redis configured) keeps the legacy in-process limiter.

**Tests** (`partner_rate_limiter_test.go`), using `miniredis` per this repo's existing
convention (`internal/infrastructure/queue`'s tests): two "instances" are two separate
`*redis.Client` connections to ONE `miniredis` server, not two `miniredis` servers.
- `TestRedisRateLimiter_SharesBudgetAcrossInstances` — instance A exhausts a burst of 2 on
  one org; instance B (a different connection) must then block, proven by a short
  `context.WithTimeout` expiring (`context.DeadlineExceeded`), not by returning free.
- `TestRedisRateLimiter_FailsClosedOnRedisError` — kills the backing `miniredis`, asserts
  `Wait` returns a non-nil error.
- `TestRedisRateLimiter_PenaltyBlocksFleet` — instance A calls `Penalize`; instance B (never
  called it) must still block for roughly the penalty duration on the same org, and must
  NOT block on a different org.
- `TestRedisRateLimiter_PenalizeZeroIsNoop`, `TestRedisRateLimiter_WaitMetricContinuityWithExistingSeries`
  (asserts the `"unknown"` label fallback matches `ShopifyPartnerClient.waitCounterFor`'s).
- `TestExecuteWithRetry_PassesOrgIDThroughToLimiter` and
  `TestExecuteWithRetry_429PenalizesTheInstalledLimiter` — cover decision 6 (empty org) and
  decision 5 (429 → `Penalize`) at the `executeWithRetry` call site, using a `fakeRateLimiter`
  that records every `Wait`/`Penalize` call's `orgID`.

**Mutations run and reverted** (see task-10-report.md for verbatim failure output):
(a) `Wait` made to fail open on a Redis error → `TestRedisRateLimiter_FailsClosedOnRedisError`
failed, naming the defect. (b) the Lua bucket keyed by a per-`RedisRateLimiter`-instance ID
rather than org alone → `TestRedisRateLimiter_SharesBudgetAcrossInstances` failed, naming the
defect. (c) the 429 branch's `Penalize` call dropped →
`TestExecuteWithRetry_429PenalizesTheInstalledLimiter` failed, naming the defect. All three
reverted; `git diff` confirmed byte-identical to pre-mutation.

**Out of scope, filed to `future.md`:** real GraphQL-cost-based accounting (decision 8, point
2); a per-org rate override table (decision 7 makes this cheap later, but no table exists
yet); draining/compacting `lg:ratelimit:partner:*` keys for orgs that stop syncing — the 1
hour TTL (refreshed on every call) already bounds this, so it was not treated as a gap worth
a dedicated mechanism.

**Consequences, amended 2026-12-26 (I3) — the blast radius of decision 1 (fail closed)
widened from syncing to the interactive api surface, and this was not said plainly above.**
`RedisRateLimiter.Wait` returns an error on any Redis failure
(`partner_rate_limiter.go:267`), and `executeWithRetry` aborts the whole request on a
non-nil `Wait` error (`shopify_partner_client.go:326`). Before task 10, the `api` role's
`AppHandler` flows — connecting a Shopify store, listing apps, anything that calls through
`ShopifyPartnerClient` outside a sync — used the in-process `legacyInProcessLimiter`, which
has no Redis dependency at all; a Redis outage left these interactive flows unaffected.
Which limiter implementation a `ShopifyPartnerClient` gets is selected once, at boot
(`main.go:376-386`: `redisClient != nil` installs `RedisRateLimiter` via
`WithPartnerRateLimiter`, otherwise the legacy adapter), not re-evaluated per call — so a
Redis blip **after** boot does not fall back to the in-process bucket; it fails closed, on
every call through that client, for as long as the outage lasts. This is deliberate and is
not being changed here: decision 1 above already chose fail-closed over fail-open for the
reason stated (Redis is already a hard dependency for syncing — locks, queue, heartbeats —
so letting Partner API calls through unlimited on a Redis hiccup risks the access the whole
product depends on). What changed with task 10 is scope: that same fail-closed policy now
also covers `AppHandler`'s synchronous, user-facing calls, which previously had no Redis
dependency to fail on. An operator during a Redis outage should expect "connect a Shopify
store" / "list apps" to start erroring, not just syncing to pause — see the matching note in
`future.md`.

## ADR-080: Re-derive `childWaitTimeout` for the fleet-wide Partner API rate limiter, and keep it unequal to `lockTTL`

**Date:** 2026-12-26 · **Status:** Accepted · **Closes:** the failure mode task 10
(ADR-079) introduced but did not fix — a fleet-wide rate-limiter bucket turning a
throughput ceiling into a nightly-sync abandonment (multi-instance phase 2/3, task 11)

**Context.** `status_sync` makes one Partner API call per subscription, serially
(`status_processor.go:98`), as a Wave 2 child of `full_sync`. The parent blocks in
`waitForChildren` with `childWaitTimeout`, and gives up on — abandons — its children if
they are not all terminal by the deadline (ADR-060). Before task 10, `childWaitTimeout`
was `2 * time.Hour`, sized against a PER-PROCESS rate limiter: each process had its own
budget, so one app's wave could not be slowed by any other app's syncing. Task 10 moved
the limiter to one Redis bucket shared by the whole fleet, per partner org. That broke the
assumption `childWaitTimeout` was sized against: an app now queues behind every OTHER app
of the same org syncing at the same time, fleet-wide, and the old 2h bound no longer has
any margin to cover that.

**Decision 1: the new bound, and why the brief's own formula sketch
(`instances x workers x apps-per-org / rate`) is wrong taken literally.**

| Input | Value | Source |
|---|---|---|
| `fullSyncWorkersPerInstance` | 1 | `config.QueueConfig.FullSyncWorkers` default (`config.go:213`, `compose:123-124`) |
| `plannedInstances` | 3 | The fleet size this phase's own planning docs use throughout as "the number to survive" (`docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md`: "a wave that took 40 minutes at N=1 can exceed 2h at N=3") |
| `maxConcurrentWavesPerOrg` | 3 | `fullSyncWorkersPerInstance * plannedInstances` — **a cap, not a further multiplier.** An org can own far more apps than this product, but no more than `fullSyncWorkersPerInstance * plannedInstances` full_sync jobs can be RUNNING at once fleet-wide, regardless of how many apps any one org owns — that is the worker pool's own hard ceiling. Multiplying a separate `apps-per-org` term on top of `instances x workers`, as the brief's sketch literally reads, double-counts the same ceiling and manufactures a number with no basis in anything that can actually happen concurrently. |
| `singleAppWaveDurationAtN1` | 40 minutes | **Never measured — assumed.** Its only source is one illustrative sentence in the planning document (`docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md:187`), written to show the SHAPE of the problem, with no benchmark, log or profile behind it. **Corrected 2026-12-26:** this row originally said the wave "legitimately took" that long, and the task report called it observed and measured; neither was true. The figure travelled spec → report → this ADR → the code comment, gaining the word "observed" on the way. Every number below multiplies it, so the arithmetic is internally consistent and rests on an unverified input. `metrics.Registry.FullSyncDuration` (task 8, now scrapable from the worker role) is what will replace it with a real figure; until a nightly has been instrumented, treat 6h as an engineering guess sized to fail safe, not a derived bound. |
| `worstCaseContendedWaveDuration` | 40m × 3 = **2h** | The last of `maxConcurrentWavesPerOrg` same-org waves to get served now waits roughly that many times as long, because all of them draw from the one shared bucket, where the assumed baseline applied to a single process alone. This lands EXACTLY on the OLD `childWaitTimeout`, with zero margin — the precise shape of "can exceed 2h at N=3": the bare arithmetic already equals the old deadline, so any real-world slop (poll-interval granularity, RTT, a fleet-wide 429 penalty from `RateLimitPenalizer.Penalize` extending `penalty_until`, more than one instance briefly oversubscribed) pushes an actually-healthy wave over it. |
| `waitMarginFactor` | 3 | Preserves the SAME proportional margin the old value held over its own baseline (2h over a ~40m typical wave = 3x — "Two hours is deliberately generous", the comment this task replaces), rather than inventing a fresh margin. |
| **`childWaitTimeout`** | **2h × 3 = 6h** | `worstCaseContendedWaveDuration * waitMarginFactor` |

All of the above, including the "what makes this wrong" list, is in the derivation comment
on `childWaitTimeout` itself (`full_sync_processor.go`), not only here — so whoever next
touches the limiter's rate, the fleet size, or the worker count has the arithmetic and its
failure modes in the same place as the number.

**What makes `childWaitTimeout = 6h` wrong** (the assumptions that, if violated, require
re-deriving it again, not just re-reading it):
- `fullSyncWorkersPerInstance` or `plannedInstances` change (`FULL_SYNC_WORKERS` raised, or
  the fleet scaled past N=3) — the concurrency ceiling this is built on moves, and the
  constant does not move with it.
- `singleAppWaveDurationAtN1` goes stale as any app's subscription count grows — this is a
  pre-existing dependency the old 2h already had; this task inherits it rather than
  removing it.
- `SHOPIFY_RATE_LIMIT_RPS` changes from its current default (3, `config.go:175`) — the
  constant does not read config and will not rescale itself if an operator changes the rate.
- `status_sync` stops being the long pole of a wave — if `event_sync` or `store_sync` ever
  also make one Partner API call per subscription, this derivation undercounts.
- A fleet-wide 429 penalty fires during the wave — `penalty_until` withholds tokens on top
  of ordinary refill, adding delay this arithmetic does not model; `waitMarginFactor` is a
  hedge against this, not a bound on it.

**Decision 2: `childWaitTimeout` and `queue.lockTTL` must NOT stay equal.** They happened to
share the value `2 * time.Hour` before this task, by coincidence, not by any dependency
between them:
- `lockTTL` answers "how stale can a CRASHED worker's lock get before the crash-recovery
  sweep (`ReleaseLockIfJobDead`, `recovery.go:432`) may reclaim it". A live worker never lets
  it get that stale: `heartbeatLoop` (`worker.go`) renews the lock every
  `lockExtensionInterval` (1h) for the whole life of the job, **independent of how long the
  job's own work takes** — so `lockTTL` was never actually coupled to wave duration, even
  before this task.
- `childWaitTimeout` answers "how long should THIS orchestrator wait for ITS OWN children
  before giving up on them", which is exactly what the fleet-wide rate limiter's contention
  now affects.
- Re-equalising them would therefore do one of two wrong things: raise `lockTTL` to 6h,
  making every crashed job of EVERY sync type (not just the slow one) sit unreclaimed for up
  to 6h instead of 2h — a regression to crash-recovery latency with no justification, since
  nothing about `lockTTL`'s own job changed; or hold `childWaitTimeout` at 2h, which is
  exactly the bug this task exists to fix.
- `lockTTL` stays at `2 * time.Hour`. Both constants now carry an explicit comment
  cross-referencing this ADR and each other, so a future reader does not rediscover the
  coincidence and "fix" it back into existence.

**Mutations run and reverted** (verbatim, from the task-11 report):
(a) `childWaitTimeout` reverted to `2 * time.Hour` →
`TestFullSyncProcessor_SlowWaveUnderFleetContentionIsNotAbandoned` failed:
`Process returned timed out after 120ms waiting for children [transaction_sync(pending)]; a
wave that legitimately takes 180ms under fleet contention must not be abandoned by a
childWaitTimeout of 120ms` — abandonment, not a bare timeout assertion.
(b) `lockTTL` re-equalised to `6 * time.Hour` → `TestRecoverStuckJobsReleasesALockForAGenuinelyDeadJob`
failed: `expected a genuinely dead job's lock to be released, still held by "dead-worker"`.
(c) the new `shopify.rate_limit_rps` validation removed from `config.Load` →
`TestLoad_RefusesNonPositiveRateLimitRPS` failed for all three non-positive values tried
(`0`, `-1`, `-3.5`): `... want Load to refuse it with an error ..., got nil error`. All three
reverted; `git status --porcelain` confirmed clean before committing.

**Rider, same commit: refuse `shopify.rate_limit_rps <= 0` at config load.** Pre-existing,
outside task 10's decision table: `RedisRateLimiter`'s Lua `waitScript` computes
`(1 - tokens) / refill_rate` on its unmet-wait branch, so `refill_rate == 0` divides by
zero (Lua's `+Inf`), which `RedisRateLimiter.Wait` would then try to convert to a
`time.Duration` — undefined. `applyEnvOverrides` already guards the env-var path
(`SHOPIFY_RATE_LIMIT_RPS` is ignored unless `rps > 0`), but a YAML config file is
unmarshalled straight into `cfg.Shopify.RateLimitRPS` with no such guard, so
`rate_limit_rps: 0` (or negative) in a file sailed through silently. `config.Load` now
returns an error — not a `ValidationWarning` (this is not a merely-missing value like the
fields `Config.Validate()` warns about) — when `RateLimitRPS <= 0`, covered by
`TestLoad_RefusesNonPositiveRateLimitRPS`.

**Files:** `internal/infrastructure/queue/processors/full_sync_processor.go` (derivation +
`childWaitTimeout`), `internal/infrastructure/queue/lock.go` (`lockTTL` decoupling comment),
`internal/infrastructure/queue/processors/full_sync_timeout_test.go` (new),
`internal/infrastructure/config/config.go` + `config_test.go` (rate-limit validation).

**Out of scope, filed to `future.md`:** making `childWaitTimeout` read
`SHOPIFY_RATE_LIMIT_RPS`/the planned fleet size from config at runtime instead of being a
hand-derived constant — would close the "operator changes the rate and the constant goes
stale" failure mode named above, but is a larger change (the constant would need to become a
value threaded through `NewFullSyncProcessor`) than this task's scope.

## ADR-081: Final fix wave for the multi-instance phase 2 whole-branch review (C1, I2, I4)

**Date:** 2026-12-26 · **Status:** Accepted · **Closes:** four independent findings from
the whole-branch review of `feat/multi-instance-phase2` against BASE `c15c86a`

**C1 — undocumented, failing cutover.** `main`'s compose pins `container_name:
ledgerguard-db` on service key `postgres`; this branch pins the same `container_name` on
service key `ledgerguard-db`. Compose matches existing containers by the
`com.docker.compose.service` label, not `container_name`, so the rename makes `up -d`
try to create a container named `ledgerguard-db` while the pre-rename one (labelled
`postgres`) still holds that name — "Conflict. The container name /ledgerguard-db is
already in use", nothing starts, mid-deploy, with no written procedure. **Decision:**
document the cutover in `deploy/cohost/README.md` as a one-time, not-yet-performed
section, placed before the normal deploy steps: `down --remove-orphans` (explicitly
without `-v`) then `up -d --build`, a before/after `docker volume ls | grep lg_` and
`docker ps` check, and a data-survives-the-rename paragraph backed by three verified
facts (volume keys `lg_pgdata`/`lg_redisdata` unchanged; project name still derived from
the `cohost` directory, no `-p`/`COMPOSE_PROJECT_NAME` in any documented command; no
top-level `name:` added to the compose file) plus the `COMPOSE_PROJECT_NAME`-unset
caveat. No code change — this is a documentation-only fix for an operational gap.

**I2 — a false claim, and the silent failure behind it.** `docker-compose.cohost.yml` and
`README.md` §3 both claimed the one-shot `migrate` job + `depends_on: condition:
service_completed_successfully` means migrations "run exactly once per deploy instead of
N instances each racing migrator.Up() at boot." False: `cmd/server/main.go` still calls
`migrator.Up()` on every role's every normal boot; the `depends_on` wait only serialises
the *deploy* case (ordering `migrate`'s completion before the first boot in the same
`up -d`), not a replica added later via `docker compose --scale ledgerguard-api=2` — the
exercise this whole branch exists to enable. **Decision:** (1) corrected both claims in
`docker-compose.cohost.yml` and `README.md` §3 to state what is actually true — the race
is removed for the deploy path only, every role still calls `Up()` at boot, and that call
is a fast no-op against a current schema but blocks on Postgres's `pg_advisory_lock` if a
migration is in flight. (2) Moved `runMigrateOnly`'s pre-`Up()` log line
("waiting for migration lock...") into the normal boot path in `main.go` as well (it
previously existed only under `--migrate-only`), so a replica blocked on the lock during
a normal boot says so instead of looking hung. Guarded by a new AST test,
`TestNormalBootLogsBeforeMigratorUp` (`cmd/server/migration_log_guard_test.go`), which
asserts the log call's source position precedes the `Up()` call's inside `run()`.

**I3 — record the widened blast radius (no behaviour change).** `RedisRateLimiter.Wait`
fails closed on any Redis error (ADR-079 decision 1, deliberately unchanged), and the
limiter implementation is selected once at boot — so a Redis blip after boot does not
fall back to the in-process bucket for `AppHandler`'s interactive flows (connecting
Shopify, listing apps), which previously had no Redis dependency at all. **Decision:**
record this in ADR-079's own "Consequences, amended 2026-12-26 (I3)" paragraph and in
`future.md`, rather than changing the fail-closed policy — it is the correct policy per
ADR-079 decision 1's own reasoning, just under-documented in scope.

**I4 — an asymmetric boot guard.** `requireSchedulerOwnsSync` (`cmd/server/roles.go`)
refused `ROLE=scheduler` without `QUEUE_OWNS_SYNC=true`, but had no equivalent for
`ROLE=api` with `QUEUE_OWNS_SYNC` unset, which falls through `main.go`'s queue-wiring gate
to the legacy `SyncScheduler`, whose `Start()` unconditionally errors (ADR-073) — `run()`
returns that error, the process exits non-zero, and `restart: unless-stopped` crash-loops
it forever with nothing naming the missing variable. **Decision:** extended
`requireSchedulerOwnsSync` with a second, independent case keyed on the literal `role ==
RoleAPI` (never a predicate like `ServesHTTP()` or `RunsSchedulers()`, both of which
`RoleAll` also satisfies. **Corrected 2026-12-26:** the reason first given here — that `RoleAll` with the queue off is "today's production config and must keep booting" — was wrong twice over. The live deploy sets `QUEUE_ENABLED`, default `true` (`docker-compose.cohost.yml`, `deploy/.env.example`), and that sets both `OwnsSync` and `RunsWorkers`, so production runs `RoleAll` with `OwnsSync` **true**; and a `RoleAll` process with the queue genuinely off does not boot either, because `SyncScheduler.Start` unconditionally errors (`sync_scheduler.go:57-59`, ADR-073). `RoleAll` is excluded because its misconfiguration already fails loudly there, naming `QUEUE_ENABLED` — the variable a single-server operator actually sets — and refusing it again here under `QUEUE_OWNS_SYNC` would send them after the wrong setting. **Sharpened 2026-12-26:** "production" here means the **currently running** stack — `main`'s compose, which sets no `ROLE` (so `RoleAll`) and `QUEUE_ENABLED` defaulting to true (so `OwnsSync` true). After the cutover this stops concerning `RoleAll` at all: HEAD's compose sets `ROLE` explicitly on all three services, so no co-host process parses to `RoleAll`. A reviewer read the word the second way and reported the correction as wrong; both readings are true of different moments, and the unqualified word was the defect. Covered by `TestRequireSchedulerOwnsSync`'s extended
table (now also exercising `RoleAPI`) and `TestRoleAllWithQueueOffIsNotRefused`.

**Mutations run and reverted** (verbatim in
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/final-fix-report.md`): (a) removing
the I4 `RoleAPI` case → `TestRequireSchedulerOwnsSync/api/ownsSync=false` failed with
"requireSchedulerOwnsSync(api, false) = nil, want an error"; (b) re-keying the I4 guard on
`role.ServesHTTP()` (true for both `RoleAPI` and `RoleAll`) → `.../all/ownsSync=false`
failed with the api error message returned for `RoleAll`, proving the guard must not use a
predicate `RoleAll` also satisfies; (c) removing the I2 pre-`Up()` log line from the
normal boot path → `TestNormalBootLogsBeforeMigratorUp` failed, asserted by source shape
(AST: a `zap.L().Info(...)` call inside `run()` mentioning `"pg_advisory_lock"`, not by
actually provoking the lock wait). All three reverted; `git status --porcelain` confirmed
clean before committing.

**Files:** `backend/cmd/server/roles.go`, `backend/cmd/server/main.go`,
`backend/cmd/server/scheduler_sync_guard_test.go`,
`backend/cmd/server/migration_log_guard_test.go` (new), `deploy/cohost/README.md`,
`deploy/cohost/docker-compose.cohost.yml`, `docs/runbooks/scale-worker-and-api.md`,
`DECISIONS.md` (this entry + the ADR-079 amendment), `future.md`.

**Out of scope:** M6 (`verifyVersion` returns `nil` on a dirty schema, safe only because
of what gates it today) — noted in `future.md`, not actioned; no live defect currently
reaches it.

---

**Amended 2026-12-27 — the last three findings from the same review (I-worker, M-log-dup,
M-cutover-prune).**

**I-worker — the boot guard had the same hole for `ROLE=worker` it had just closed for
`scheduler` and `api`.** `main.go`'s queue construction gate is `cfg.Queue.OwnsSync ||
cfg.Queue.RunsWorkers` — an OR, because a worker legitimately runs with `OwnsSync=false`
and `RunsWorkers=true`. The condition that makes a worker useless is therefore **not**
"`OwnsSync` false" the way it is for `scheduler`/`api` above; it is **both flags false at
once**. With both false the whole gate is skipped — no worker pools, no recovery service —
and the process serves `/health` forever, passing its health probe while draining nothing,
with nothing in the log naming either missing variable. Production's compose sets
`QUEUE_RUNS_WORKERS: "true"` on the worker service, so this was not hit today, but nothing
refused the misconfiguration. **Decision:** added a third case to the guard, keyed on the
literal `role == RoleWorker && !ownsSync && !runsWorkers` — same discipline as the existing
two cases (never a predicate `RoleAll` also satisfies; `RoleAll.RunsWorkers()` is true, so
keying on that predicate instead would have refused a `RoleAll` process over a variable it
does not need).

**Renamed `requireSchedulerOwnsSync` → `requireBootableRoleConfig`** (same file, same call
site in `main.go`, same test file) because the old name named only the first of what are now
three cases over two config flags. Updated across `cmd/server/roles.go`,
`cmd/server/main.go`, `cmd/server/scheduler_sync_guard_test.go`, and the one comment
referencing it by name in `internal/infrastructure/config/deploy_guard_test.go`. Left the
name as-is in this ADR's own I4 paragraph above and in `IMPLEMENTATION_LOG.md`/
`prompts.md`/`verification.md`'s I4 entries — those are dated records of what the function
was called *at the time*, and editing them to the new name would misrepresent history
rather than correct it.

**M-log-dup — one log string, two literals.** `cmd/server/main.go:172` and
`cmd/server/migrate_only.go:42` both held the same `"waiting for migration lock
(pg_advisory_lock held by golang-migrate)..."` string as independent literals, and the I2
AST guard (`TestNormalBootLogsBeforeMigratorUp`) only ever checked `main.go`'s copy — a
reword of one and not the other would drift silently. **Decision:** hoisted the message to
`migrationLockWaitLogMsg` in a new `cmd/server/log_messages.go`, used by both call sites.
This changed the guard's target from a string literal to a bare identifier, which the
guard's original `containsStringLit` (literals and `+`-concatenations only) cannot see
into — proven by running it unmodified after the hoist: it reported "found no ... call ...
mentioning pg_advisory_lock", i.e. it would have called the still-present, correctly-placed
log line *missing*, not merely stopped checking its wording. Fixed by having the guard parse
every file in the package (not just `main.go`), collect top-level string constants by name,
and resolve an `Ident` argument back to its literal value before testing for
`"pg_advisory_lock"`. Re-ran the guard's own mutation afterward (deleting the
`zap.L().Info(migrationLockWaitLogMsg)` call from `main.go`'s normal-boot path): it still
fails, with the same "found no ... call" message, confirming the fix did not weaken what the
guard catches.

**M-cutover-prune — the cutover section had no disk hygiene.** `deploy/cohost/README.md`'s
"Cutover from the pre-rename stack" section ended at `up -d --build` and never told the
operator to prune; the project's standard post-build hygiene
(`docker builder prune -f && docker image prune -f`) appeared only in the later "Redeploy"
section, and the cutover is written to be run on its own. **Decision:** added the same two
prunes immediately after the cutover's `up -d --build`, and restated the standing
prohibition on `docker system prune -af` on this shared box right there (it would delete
images belonging to the co-hosted **checkoutmate** service), rather than relying on the
reader to have also read the Redeploy section further down.

**Mutations run and reverted** (verbatim in
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/last-findings-report.md`): (a) removing
the new `RoleWorker` case from `requireBootableRoleConfig` →
`TestRequireBootableRoleConfig/worker/ownsSync=false/runsWorkers=false` failed with
"requireBootableRoleConfig(worker, false, false) = nil, want an error"; (b) re-keying that
case onto `role.RunsWorkers()` (true for `RoleAll` too) →
`.../all/ownsSync=false/runsWorkers=false` failed, proving the case must stay keyed on the
literal role; (c) deleting the post-hoist `zap.L().Info(migrationLockWaitLogMsg)` call from
`main.go` → `TestNormalBootLogsBeforeMigratorUp` failed with "found no ... call ...
mentioning pg_advisory_lock", confirming the guard still fires after being changed to
resolve the constant. All three reverted; `git status --porcelain` confirmed clean before
committing.

**Files (this amendment):** `backend/cmd/server/roles.go`,
`backend/cmd/server/main.go`, `backend/cmd/server/migrate_only.go`,
`backend/cmd/server/log_messages.go` (new),
`backend/cmd/server/scheduler_sync_guard_test.go`,
`backend/cmd/server/migration_log_guard_test.go`,
`backend/internal/infrastructure/config/deploy_guard_test.go` (comment only),
`deploy/cohost/README.md`, `DECISIONS.md` (this amendment), `IMPLEMENTATION_LOG.md`,
`verification.md`, `prompts.md`.

## ADR-082: Co-host the Hetzner host rebuild on checkoutmate's VPS, not a dedicated box (2026-12-28)

**Decision.** When rebuilding the Hetzner host from scratch (PR #185 just merged phases
2/3 of the multi-instance programme: `ROLE`-split `api`/`worker`/`scheduler`, a one-shot
`migrate` job, and a fleet-wide Redis rate limiter), the rebuild uses the **co-hosted**
arrangement (`deploy/cohost/`) — LedgerGuard sharing the existing checkoutmate VPS,
reusing its nginx and certbot — rather than standing up a dedicated box. This was already
the de facto arrangement (ADR-043); this ADR makes the choice explicit for the from-scratch
rebuild and records why it is being kept rather than revisited now that a rebuild is a
natural point to reconsider it.

**Why.** Budget. A dedicated box is another VPS's worth of monthly cost on top of
checkoutmate's, for a product (LedgerGuard) that does not yet have the traffic or revenue
to justify its own host. Co-hosting costs nothing beyond LedgerGuard's own container
resource caps (`deploy/cohost/docker-compose.cohost.yml`: api 768m / worker 512m /
scheduler 384m / pg 512m / redis 256m) layered onto a box already paid for.

**What this costs, accepted knowingly:**
- **Shared failure domain.** A checkoutmate incident that takes down its nginx, the
  shared Docker daemon, or the box itself takes LedgerGuard down too, and vice versa —
  LedgerGuard's own containers are capped (`mem_limit` on every service) specifically so a
  "whale" sync cannot starve checkoutmate, but a box-level event (disk full, kernel panic,
  provider outage) has no isolation between the two.
- **Another product's nginx in the request path.** Every request to
  `api.ledgerspear.com` passes through checkoutmate's nginx container
  (`checkoutmate-nginx-1`), configured by appending a vhost block
  (`deploy/cohost/nginx-ledgerguard.conf`) to checkoutmate's own `nginx.conf`. Reloading
  that nginx for a LedgerGuard-only config change (`deploy/cohost/README.md` §4d) restarts
  checkoutmate's **entire** shared nginx process, and any mistake in the appended block
  (the Finding-1/Finding-2 collision risks documented in that README — `resolver` /
  `$lg_api` / `server_name` clashes) risks checkoutmate's own routing, not just
  LedgerGuard's.
- **No independent scaling of the host.** Scaling `api`/`worker` replicas
  (`docs/runbooks/scale-worker-and-api.md`) competes for the same box's CPU/RAM/disk as
  checkoutmate, with no ability to size the underlying VPS to LedgerGuard's needs alone —
  any capacity decision is a negotiation with checkoutmate's own headroom, not a
  LedgerGuard-only knob.

**What would trigger revisiting this:**
- LedgerGuard's own resource usage (sustained memory/CPU against its caps, or disk
  pressure from its own Postgres/Redis volumes) starts visibly crowding checkoutmate, or
  the reverse — checkoutmate's load starts causing LedgerGuard latency/incidents that a
  dedicated host would not have.
- Revenue or customer-count on LedgerGuard justifies the cost of a dedicated box outright
  (the graduation path already exists on paper — `docker-compose.prod.yml` — see the
  not-ready gap list in `docs/runbooks/hetzner-host-setup.md`).
- A security or compliance requirement (e.g. a customer's own audit) objects to two
  unrelated products sharing a host and its nginx/TLS termination.
- The nginx-append choreography in `deploy/cohost/README.md` §4d produces a real
  collision with checkoutmate's config (not just the documented risk of one) — at that
  point the cost of co-hosting has stopped being hypothetical.

**Not yet true, and the reason Path B in `docs/runbooks/hetzner-host-setup.md` is "not
ready" rather than "the plan for later": `docker-compose.prod.yml` has none of this
branch's multi-instance machinery** — no `worker`/`scheduler` services, no `migrate` job,
no `ROLE` variable, no connection-budget variables, and `api` still pins `container_name`
in a way that blocks `--scale`. Choosing co-host for budget does not retire that gap; it
just means nobody has paid to close it yet. See that runbook's Path B section for the full
list, verified against the file.

## ADR-083: One error writer, emitting the documented codes — a doc-promise kept, not a breaking change (2026-12-28)

**Decision.** `backend/pkg/apierror` is now the only code in the backend allowed to write
the HTTP error envelope (`{"error":{"code":"...","message":"..."}}`). It replaces eight
byte-identical hand-rolled helpers (`writeError`, `writeJSONErrorResponse`, three separate
`writeJSONError` definitions, `writeExportError`, `writeOnboardingError`,
`writeFeeError`) that all built the same JSON by hand and all emitted
`"code": http.StatusText(status)` — `"Not Found"`, `"Unauthorized"` — instead of the
SCREAMING_SNAKE vocabulary `docs/api/errors.mdx` has published since v1.0.0
(`NOT_FOUND`, `UNAUTHORIZED`, ...). `apierror.Write` takes an explicit code for the cases
where one status covers more than one condition a client must tell apart; `WriteStatus`
derives the documented code from the status via a table (`apierror.statusCodes`) that is
docs-first by construction — a code is added there only because it was already added to
`docs/api/errors.mdx`/`openapi.yaml`.

**Why changing a public response field is not a breaking change here.** The ordinary rule
is that changing what goes out over the wire in a stable field is a breaking change,
full stop. That rule assumes the old value was the contract. Here it was not: the
contract — `docs/api/errors.mdx`, published since the v1.0.0 changelog entry — already
promised `code` would be one of `NOT_FOUND`, `UNAUTHORIZED`, `RATE_LIMITED`,
`BAD_REQUEST`, `FORBIDDEN`, `INTERNAL_ERROR` (and, after this change, seven more). Every
handler instead emitted `http.StatusText(status)`. A consumer who wrote their integration
against the published docs — the only correct way to integrate — was *already* broken;
their `switch` on `error.code` never matched because the running server never emitted what
the docs said. Changing the emission to match the docs fixes that consumer; it does not
break a consumer who was reading the docs correctly, because no such consumer could have
had working `code`-based branching before this change. The breaking change, if there was
one, happened when the docs were published without the code ever being written to match —
this ADR is the correction, not a second break. A consumer who built a workaround keyed to
the old wrong strings (`"Not Found"`, `"Unauthorized"`) is the one real casualty, and the
changelog entry (`docs/api/changelog.mdx`) says so explicitly so they can recognise their
own situation.

**First-party clients are unaffected, and here is why that's provable rather than
assumed.** The Flutter apps (`frontend-flutter/`, Provider — live; `frontend/app/`, Bloc —
stale) branch on HTTP **status** and read `error.message`. Neither app reads
`error.code` anywhere. Since this change holds status and message fixed — **Task 2
changed only the `code` string, per this plan's Global Constraints; no status code and no
message text changed across any of the ~493 migrated call-site pairs** — nothing either
Flutter app does differently before or after this change. This is worth writing down
because it is the test for whether a *future* envelope change is safe: `code` is not
load-bearing for either first-party client today, `status` and `message` are, for both.
A change that touches `status` or `message` needs the scrutiny this one did not.

**The rule going forward: docs-first.** A new error code is added to
`docs/api/errors.mdx` (and `docs/api/openapi.yaml`) *before* it is added to
`apierror.statusCodes` or emitted anywhere in the Go backend. This is not just a
convention — `backend/pkg/apierror/drift_test.go`'s two-way guard enforces the direction:
`TestDriftGuard_EveryEmittedCodeIsDocumented` fails if the Go side emits a code the docs
don't have yet, so a backend-first code addition is a build-time failure, not a docs
backlog item.

**What this costs, accepted knowingly.** The drift guard resolves the status/code
argument at every call site via `go/ast` — direct `http.StatusXxx` literals, local
variable assignment, one hop of parameter forwarding, and the `appLookupError` struct-field
pattern roughly 70 call sites share — and `t.Fatalf`s on any call site it cannot resolve,
rather than silently skipping it (Task 1's route-comment guard went blind exactly this way
on a reworded comment; Task 2 was written to fail loud instead, and mutation (d) proved
it does). The cost is real: an error-writing call site shaped unusually enough that the
guard can't trace its status argument back to a literal or a resolvable local stops the
build, even if the emission is actually correct, until someone either reshapes the call
site into something the guard can resolve or extends the guard's resolution to cover the
new shape. That friction is deliberate — an emission the guard cannot see is exactly the
kind of drift this package exists to prevent, so making it a build-time conversation
instead of a silent gap is the point, not a bug to route around.

## ADR-084: Bound AI spend on POST /api/v1/chat — per-user rate limit (fail closed) + per-call max-tokens cap (2026-12-28)

**The exposure.** `POST /api/v1/chat` is mounted behind `AuthMW` only
(`backend/internal/interfaces/http/router/router.go`). The Redis-backed `RateLimiter`
(`revenue_api/interfaces/http/middleware/rate_limiter.go`) is applied only to the
API-key-protected Revenue API routes. Chat callers authenticate with Firebase and never
carry an API key, so mounting that same limiter on `/chat` would be a visible no-op: its
`Middleware` reads `APIKeyFromContext` and calls `next.ServeHTTP` immediately when there
is none. `internal/chat/*.go` had no token cap, no budget, no cost accounting. The
handler's tool-call loop runs up to `maxToolIterations` (5) paid model calls per request,
with nothing bounding either the rate of requests or the size of one.

**Two independent bounds**, each closing a different half of "unbounded spend":

1. **Per-user rate limit** (`internal/interfaces/http/middleware/chat_rate_limiter.go`,
   `ChatRateLimiter`). Keyed on `middleware.UserFromContext(r.Context()).ID` — the
   authenticated user, not an API key, not an IP. Default **20 requests / 10 minutes**
   per user (`config.ChatConfig.RateLimitPerUser` / `RateLimitWindowSeconds`, env
   `CHAT_RATE_LIMIT_PER_USER` / `CHAT_RATE_LIMIT_WINDOW_SECONDS`). Sized for a human
   typing (a message every ~30s stays well under it) while cutting off a script hammering
   the endpoint at wire speed — each request is already up to 5 paid calls, so 20/10min
   bounds a single user to at most 100 model calls per 10-minute window even at the worst
   case. Backed by the SAME `RateLimitStore`/`RedisRateLimitStore` types the Revenue API
   limiter uses (reused, not reimplemented) so the budget is fleet-wide across api
   replicas — but NOT imported by package name from
   `revenue_api/interfaces/http/middleware`: doing so closes an import cycle
   (`internal/infrastructure/persistence` → this middleware package, for
   `ErrUserNotFound` → `revenue_api` middleware → `revenue_api/application/service` →
   `persistence`). `ChatRateLimiter` instead declares a local `ChatRateLimitStore`
   interface with the identical `Increment` signature; Go satisfies it structurally, so
   `main.go` (which already imports both packages) passes the same
   `*revenueMiddleware.RedisRateLimitStore` value through unchanged.

2. **Per-call max-tokens cap** (`ChatCompletionRequest.MaxTokens`,
   `internal/chat/ai_client.go`). Lives on the provider-agnostic request struct, not on
   `OpenAIClient` alone, so any future `AIClient` implementation receives the same bound
   — the handler sets it once per iteration
   (`internal/chat/handler.go`, `h.maxTokens`, default `defaultMaxCompletionTokens =
   1024`, overridable via `Handler.SetMaxTokens`, wired from `config.ChatConfig.MaxTokens`
   / env `CHAT_MAX_TOKENS`). `OpenAIClient.buildCreateRequest` maps it to
   `openai.ChatCompletionRequest.MaxTokens` only when `> 0` (0 is "no cap" / provider
   default, not "generate nothing").

**`maxToolIterations` bounds count, not size — and conversation history still grows
unbounded.** The 5-iteration cap on the tool-call loop limits how many paid calls one
request can make, but every iteration resends the growing message history (system
prompt + the client's original `messages` + every assistant/tool message appended so
far). The max-tokens cap bounds the one dimension actually within our control on each
call — the model's own completion — but does **not** bound prompt/input size: a long
client-supplied conversation still grows every subsequent call's input tokens, and
`ChatRequest.Messages` has no length or size limit today. That is a real further spend
exposure, left open deliberately and recorded in `future.md` rather than fixed here —
fixing it needs either truncating/summarizing history or a real per-tenant budget, both
bigger than this task's scope (explicitly excluded: "do not build cost accounting,
per-tenant budgets, or usage billing").

**Fail closed, not open — the opposite of ADR-079's Partner API limiter, and for the
opposite reason.** ADR-079's `PartnerRateLimiter` fails closed because a Redis outage
there risks overspending Shopify's *rate budget* and losing Partner API access entirely
— the downside is catastrophic and irreversible for the whole fleet. `ChatRateLimiter`'s
two possible store-error outcomes are: (closed) one user's one chat message is denied
with a 503 until Redis recovers, retryable immediately; (open) every chat request sails
through uncapped for exactly the window the rate-limit store is unhealthy — i.e. the
limiter goes fully off at precisely the moment its own health can't be trusted. A guard
whose entire purpose is capping spend should not disable itself when its tracking store
is degraded. `SetFailOpen(true)` exists for an operator who weighs availability
differently for their deployment, but the shipped default is closed.

**Mounted only on `POST /chat`, not `GET /chat/modules`** — the latter is static
metadata with no model call, so it carries no budget cost and gets no rate limit.

**Tests.** `backend/internal/interfaces/http/router/chat_rate_limit_test.go` drives real
requests through `router.New(Config{...})` with a real `AuthMiddleware` (backed by a
fake Firebase token verifier + user repo, so `UserFromContext` is populated by the exact
production code path) and a real `ChatRateLimiter` backed by `miniredis` —
`TestChatRoute_PerUserRateLimit_FiresOnTheRealRoute` (limit fires on the real route),
`TestChatRoute_PerUserRateLimit_IsPerUser` (user A exhausting their budget doesn't
block user B), `TestChatRoute_RateLimit_SharesBudgetAcrossInstances` (two
`ChatRateLimiter`s, two `redis.Client` connections, one `miniredis` — share one budget,
mirroring `partner_rate_limiter_test.go`'s pattern), and a permanent negative control,
`TestChatRoute_NoRateLimiterMounted_AllowsUnboundedRequests`, pinning the pre-fix
baseline. `internal/chat/handler_test.go` and
`internal/infrastructure/external/openai_client_test.go` cover the max-tokens cap
reaching the provider request (including across tool-loop iterations) without a network
call, via an extracted `buildCreateRequest` pure function.

Three mutations were run and reverted before committing (verbatim results in
`verification.md`): (1) removing `ChatRateLimiterMW` from the chat route — route tests
fail; (2) mounting the *existing* API-key `RateLimiter` in place of `ChatRateLimiter` —
the route test still fails (200 instead of 429), proving the test catches the
silently-no-op version, which is the whole point of testing through the real router
instead of the limiter in isolation; (3) dropping `MaxTokens` from the
`ChatCompletionRequest` the handler builds — the max-tokens test fails.

## ADR-085: Logs-over-MCP — build the local rehearsal first, not the Hetzner target (2026-12-29)

**Date:** 2026-12-29
**Status:** Adopted (shipped — `3a53721`)

**Context:**
ADR-050/051 recorded the logging stack's *choice* (zap/ecszap, single-node Elasticsearch,
Vector, MCP over SSH) but not its *build order*. ⑯-⑱ of
`docs/derivations/logging-and-log-search.md` had sat unbuilt since 2026-09-27: the ES
service for Hetzner exists only on an unmerged branch (PR #108, open), and the Vector
config it was drafted against had never been executed against a real Docker daemon — its
`include_containers` selector was flagged as a probable no-op (the derivation's own
landmine comment) with no way to confirm or disprove it, because the host it targeted was
lost the same day the branch was written (`docs/DISASTER_RECOVERY.md`). Building the
untested half of a pipeline directly on the one production-adjacent box this product has
is how a config error becomes a disk-filling incident on a box shared with checkoutmate.

**Decision:**
Build the laptop analogue first: `docker-compose.logs.yml` (ES 8.15.3 + Vector
0.41.1-debian, opt-in `profiles: [logs]`), `deploy/logging/vector.toml`,
`scripts/logs-setup-local.sh` (ILM + index template), `scripts/logs-mcp-local` (MCP
wrapper). Treat it as a real rehearsal, not a toy — same image pins, same security
posture (auth on, loopback-only bind, TLS off only because the boundary is the loopback
itself) — and use it to find out whether the Vector config actually works before writing
a second copy of it for a server that does not currently exist.

**Why local-first, stated plainly:** there is no Hetzner host to build against. The
previous host was lost 2026-09-27; the recovery plan (`docs/DECISIONS.md` ADR-082,
`recovery-plan-2026-12.md`) rebuilds it later, as a later step, not this one. A laptop is
also strictly cheaper to find the Vector config's actual behaviour wrong on: this task
*did* find the Hetzner draft's `include_containers` selector would have matched nothing
on real Docker container names (confirmed against vector.dev's own reference page — prefix
matching — and against `vectordotdev/vector`'s source for the multi-entry `include_labels`
OR semantics), and the fix (`com.docker.compose.service` label, not container name) is one
that generalises to Hetzner rather than one that is local-only. Finding that on a laptop
cost nothing; finding it after shipping to the shared box would have cost a repeat of the
disk-hygiene incidents ADR-049 already exists to prevent.

**What is deliberately different, local vs. the Hetzner target it rehearses** — none of
these are oversights, each has a reason that does not transfer to Hetzner as-is:
- **Heap/mem_limit: 1g/2g, not 512m/1200m.** The Hetzner number is sized for a box shared
  with checkoutmate production (ADR-049); this laptop isn't shared with another tenant,
  but does run the full `docker-compose.yml` `--profile full` stack (4 Go processes +
  Postgres + Redis) plus an IDE and a browser concurrently — 1g is ES's own documented
  floor for non-toy single-node use.
- **Retention: 7 days, not 15.** Chosen for data relevance (local code and its logs churn
  every session) rather than disk pressure, which is a much smaller concern on an
  unshared laptop disk.
- **No SSH tunnel.** `scripts/logs-mcp-local` connects to `127.0.0.1:9200` directly — ES
  is already loopback-local to the same machine running Claude. This is not a relaxation
  of the loopback-only rule; Hetzner's ES and its MCP client are on different hosts, so
  the tunnel stays necessary there.
- **No `container_name` on either service**, matching this repo's existing local-compose
  convention (`docker-compose.yml`'s own top comment) rather than the Hetzner compose's
  mixed convention (fixed names on singletons, none on scaled roles — ADR for that split
  is Finding 1, 2026-12-26, cited in `deploy/cohost/docker-compose.cohost.yml`).

**What must change to port this to Hetzner** — the open work, not done here:
1. A Hetzner host has to exist again (blocked on the recovery plan's later step, not on
   this ADR).
2. `deploy/logging/vector.toml`'s `include_labels` selector now reads the `api` service's
   label from `LOG_SHIPPER_API_SERVICE`, defaulting to `"api"` (today's local value) —
   Hetzner's Vector service sets `LOG_SHIPPER_API_SERVICE=ledgerguard-api` (cohost renamed
   that one service to avoid colliding with checkoutmate's own `api`; `worker`/`scheduler`/
   `migrate` keep their plain names in both places, so this is the only mismatch). Checked
   against Vector 0.41.1's own documentation before relying on it: env var interpolation
   was the always-on default behavior for this line (the docs state it became opt-in,
   behind `--dangerously-allow-env-var-interpolation`, "since v0.57.0" — read literally,
   meaning every earlier release including 0.41.1 had it on by default) and is documented
   to work inside quoted TOML array string values, which is exactly this shape. With this
   change, one `vector.toml` serves both deployments; porting used to need a second copy
   differing in one line.
3. Re-apply the still-open Hetzner heap/retention/tunnel numbers above — they do not
   change just because the file is now shared.
4. Re-run the operator steps in `docs/LOGS_MCP_SETUP.md` Phases 1-3 and 5 against the real
   box once it exists; nothing here starts a container or creates a secret on it.

**Consequences:**
- `docs/derivations/logging-and-log-search.md` steps ⑯-⑱ each now carry a second, built
  ADD (the local rehearsal) alongside the still-unbuilt Hetzner one, and the chain's
  `CONSUMER` line now distinguishes two consumers with different reach — see that
  document's 2026-12-29 updates.
- The local rehearsal is real attack surface the moment an operator runs its registration
  steps: a laptop with a loopback-only ES holding plaintext log content, including the
  three sites already noted in the derivation as logging email addresses. The chain's "PII
  review of log contents" gap (`What this does not include`) is no longer hypothetical for
  "ships" once those steps are run.
- Nothing here commits to building the Hetzner half on any particular schedule; this ADR
  is only about which half got built first, and why.
