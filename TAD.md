# TAD – LedgerGuard

## 1. Architecture Style

### Backend
- **Language:** Go 1.22+
- **Pattern:** Domain-Driven Design (DDD)
- **Structure:** Modular Monolith

```
backend/
├── cmd/
│   └── server/main.go              # Entry point
├── internal/
│   ├── domain/                     # Core business logic (no external dependencies)
│   │   ├── entity/                 # Domain entities (User, Subscription, Transaction)
│   │   ├── valueobject/            # Value objects (Money, RiskState, ChargeType)
│   │   ├── service/                # Domain services (RiskEngine, MetricsEngine)
│   │   └── repository/             # Repository interfaces (ports)
│   ├── application/                # Application layer (orchestration)
│   │   ├── service/                # Application services (use cases)
│   │   └── dto/                    # Data transfer objects
│   ├── infrastructure/             # External concerns (adapters)
│   │   ├── config/                 # Environment configuration
│   │   ├── persistence/            # Repository implementations (PostgreSQL)
│   │   └── external/               # External service clients (Firebase, Shopify, OpenAI)
│   └── interfaces/                 # Entry points
│       └── http/
│           ├── handler/            # HTTP handlers
│           ├── middleware/         # Auth, CORS, logging
│           └── router/             # Route definitions
├── pkg/                            # Shared utilities
└── migrations/                     # SQL migrations
```

### DDD Layers

| Layer | Purpose | Dependencies |
|-------|---------|--------------|
| **Domain** | Core business logic, entities, rules | None (pure Go) |
| **Application** | Use cases, orchestration, DTOs | Domain |
| **Infrastructure** | DB, external APIs, config | Domain, Application |
| **Interfaces** | HTTP handlers, CLI, gRPC | Application |

**Dependency Rule:** Outer layers depend on inner layers. Domain has zero external dependencies.

### Frontend
- **Framework:** Flutter 3.x
- **Platforms:** Web + iOS + Android (unified codebase)
- **State:** Flutter Bloc
- **Pattern:** Clean Architecture

```
frontend/
├── lib/
│   ├── domain/                  # Entities, repositories interfaces
│   ├── data/                    # API client, repository implementations
│   ├── presentation/
│   │   ├── blocs/              # State management (Bloc pattern)
│   │   ├── pages/              # Screen widgets
│   │   └── widgets/            # Reusable components
│   └── core/
│       ├── pages/               # Screens
│       └── widgets/             # Reusable components
└── test/
```

### Marketing Site
- **Framework:** Next.js 14
- **Styling:** TailwindCSS
- **Hosting:** Vercel
- **Repo:** Separate (`ledgerguard-web`)

### Authentication
- **Provider:** Firebase Authentication
- **Flow:** Frontend gets Firebase ID token → Backend verifies via Firebase Admin SDK
- **Session:** Stateless JWT verification per request

---

## 2. Core Services

| Service | Layer | Responsibility |
|---------|-------|----------------|
| `FirebaseAuthAdapter` | Infrastructure/External | Verify ID tokens, extract user claims |
| `PartnerIntegrationService` | Application | OAuth flow, token storage, app selection |
| `PartnerSyncService` | Application | Fetch transactions, coordinate sync |
| `LedgerRebuilder` | Domain/Service | Deterministic ledger rebuild from transactions |
| `RiskEngine` | Domain/Service | Classify subscription risk states |
| `MetricsEngine` | Domain/Service | Compute KPIs from ledger state |
| `SnapshotService` | Application | Store/retrieve daily snapshots |
| `AIInsightService` | Infrastructure/External | Generate daily briefs via OpenAI |
| `NotificationService` | Infrastructure/External | Email, Slack, in-app alerts |

### Dependency Graph (DDD)

```
Interfaces (HTTP Handlers)
    ↓
Application (PartnerIntegrationService, PartnerSyncService, SnapshotService)
    ↓
Domain (Entities, Value Objects, Domain Services, Repository Interfaces)
    ↓
Infrastructure (PostgreSQL, Firebase, Shopify API implementations)
```

---

## 3. Data Flow

### Sync Pipeline

```
┌─────────────────┐
│ Shopify Partner │
│      API        │
└────────┬────────┘
         │ Fetch transactions (paginated)
         ▼
┌─────────────────┐
│   Transaction   │
│     Store       │ (Immutable, append-only)
└────────┬────────┘
         │ Read 12-month window
         ▼
┌─────────────────┐
│ LedgerRebuilder │ (Deterministic)
│                 │
│ - Classify type │
│ - Link to subs  │
└────────┬────────┘
         │
         ▼
┌─────────────────┐
│   RiskEngine    │
│                 │
│ - SAFE          │
│ - ONE_CYCLE     │
│ - TWO_CYCLE     │
│ - CHURNED       │
└────────┬────────┘
         │
         ▼
┌─────────────────┐
│  MetricsEngine  │
│                 │
│ - MRR           │
│ - At Risk       │
│ - Renewal Rate  │
└────────┬────────┘
         │
         ▼
┌─────────────────┐
│ SnapshotService │ (Daily, immutable)
│                 │
│ - Backfill 365d │
│ - UpsertBatch   │
└────────┬────────┘
         │
         ▼
┌─────────────────┐
│   Trend API     │
│                 │
│ - Downsample    │
│ - DAILY/WEEKLY/ │
│   MONTHLY       │
└────────┬────────┘
         │
         ▼
┌─────────────────┐
│ AIInsightService│ (Pro tier)
└────────┬────────┘
         │
         ▼
┌─────────────────┐
│ Notifications   │
│                 │
│ - Email         │
│ - Slack         │
│ - In-app        │
└─────────────────┘
```

### Request Flow (Dashboard)

```
Client → HTTP Handler → Usecase → Repository → PostgreSQL
                                      ↓
Client ← JSON Response ← Usecase ← Domain Models
```

---

## 4. Sync Strategy

### Dual Sync Modes

**Queue-Based Async (Primary — Redis + Worker Pools)**
- Enabled via `cfg.Queue.Enabled=true`
- Job metadata in PostgreSQL (permanent audit trail)
- Live progress in Redis hashes (ephemeral, high-frequency)
- Worker pools: configurable regular (default 3) + full_sync (default 1)
- Auto-trigger on app selection (`POST /api/v1/apps/select` → priority=1 full_sync)
- Returns HTTP 202 immediately with job ID
- `full_sync` creates parent + 6 child jobs in two waves:
  - Wave 1 (independent): transaction_sync, event_sync, review_sync
  - Wave 2 (dependent on transaction_sync): snapshot_sync, status_sync, store_sync
- SyncScheduler disabled when queue enabled

**Synchronous (Legacy — still active)**
- `POST /api/v1/sync` and `/api/v1/sync/{appID}` unchanged
- Returns when sync completes (blocking)
- No job tracking, single-threaded per app
- SyncScheduler runs every 12h when queue disabled

### Schedule
| Event | Timing |
|-------|--------|
| Queue Sync | On-demand (API, frontend, auto-trigger on app selection) |
| Scheduled Sync (Legacy) | Every 12 hours (if queue disabled) |
| Auto-Trigger | On app selection during onboarding |

### Behavior
- **Window:** 12-month rolling
- **Method:** Full recalculation (not incremental)
- **Idempotency:** Same transactions → Same ledger state
- **Concurrency:** Distributed lock per appID+jobType (Redis SETNX)

### Job State Machine
```
pending → processing → completed
                    → failed
                    → cancelled (cooperative)
                    → partial_failure (full_sync with child failures)
```

### Recovery & Reliability
- Workers renew Redis heartbeat every 10s (lock with TTL)
- Startup recovery: re-enqueue jobs stuck in `processing` with stale heartbeat
- Periodic recovery: every 10 minutes, check for orphaned jobs
- Duplicate detection: reject enqueue if active job exists for same appID+type

---

## 5. Security

### Authentication
| Layer | Mechanism |
|-------|-----------|
| Frontend → Backend | Firebase ID Token (Bearer) |
| Backend Verification | Firebase Admin SDK |
| Token Refresh | Handled by Firebase SDK |

### Authorization
```go
// Middleware chain
router.Use(
    middleware.FirebaseAuth(firebaseApp),
    middleware.WorkspaceAccess(workspaceRepo),
    middleware.RoleRequired(role.ADMIN), // per-route
)
```

### Role Permissions
| Action | OWNER | ADMIN | VIEWER |
|--------|-------|-------|--------|
| View dashboard | ✓ | ✓ | ✓ |
| Trigger sync | ✓ | ✓ | ✗ |
| Manage integrations | ✓ | ✓ | ✗ |
| Add manual token | ✓ | ✓ | ✗ |
| Invite members | ✓ | ✓ | ✗ |
| Delete workspace | ✓ | ✗ | ✗ |
| Billing | ✓ | ✗ | ✗ |

### Token Encryption
```go
// Encrypt before storage
encrypted := crypto.EncryptAES256GCM(partnerToken, masterKey)
db.Store(workspaceID, encrypted)

// Decrypt on use
token := crypto.DecryptAES256GCM(encrypted, masterKey)
```

- **Algorithm:** AES-256-GCM
- **Master Key:** Environment variable (rotatable)
- **At Rest:** Encrypted in PostgreSQL

### Input Validation
- All inputs validated at HTTP layer
- SQL injection prevented via parameterized queries
- XSS prevented via JSON-only API

---

## 6. Deployment Environments

### Production — Hetzner, co-hosted (ADR-043)
- Shared VPS, running alongside checkoutmate — **not** a dedicated box
- Docker Compose (`deploy/cohost/docker-compose.cohost.yml`), not systemd units
- PostgreSQL 16 and Redis 7 as compose services (`ledgerguard-db`, `ledgerguard-redis`;
  the names are deliberately unique — a service named `postgres` would collide with
  checkoutmate's on the shared network)
- **checkoutmate's existing nginx + certbot are reused.** No Caddy. nginx proxies
  `location /` wholesale to the `ledgerguard-api` service, which is why `/metrics`
  is gated on the internal key rather than on a path rule
- Three process roles plus a one-shot migration job — see **Process Roles — Hetzner** below
- Deploy: SSH to the box, `git pull`, `docker compose … up -d --build`, then
  `docker builder prune -f && docker image prune -f`. Never `docker system prune -af`
  on the shared box

> **Corrected 2026-12-26.** This section described a dedicated CX31 running Caddy and
> systemd services, deployed by GitHub Actions over SSH. That was the pre-ADR-043
> arrangement; the co-host migration (2026-07-26) replaced every line of it and this
> section was never updated. It sat directly above the new Process Roles subsection,
> so §6 asserted two contradictory deployment models at once. Found by the Task 9
> documentation review.

### Staging — decommissioned (was GCP Cloud Run)

GCP (`ledgerspear`: Cloud Run + Cloud SQL + VPC connector, ~₹2000/mo) was shut down
on 2026-07-26 with the move to Hetzner; `scripts/gcp-deploy.sh` is retired. There is
no separate staging backend — `app.ledgerspear.com` points at the same
`api.ledgerspear.com` as production. Treat any remaining Cloud Run reference in the
docs as historical.

### Frontend — Firebase Hosting
- Static Flutter web builds served via Firebase CDN
- Entry point: a single `frontend-flutter/lib/main.dart`; the API URL comes from
  `--dart-define=API_BASE_URL=…` at build time (`lib/core/config/app_config.dart`), not
  from per-environment mains. The `main_dev.dart` / `main_staging.dart` /
  `main_prod.dart` trio belongs to `frontend/app/` — the stale Bloc app, which is not
  deployed (corrected 2026-12-26; the staging one pointed at the decommissioned Cloud Run)
- SPA routing with rewrites to `index.html`
- Deploy: GitHub Actions → `flutter build web` → Firebase Hosting deploy
- Project: `ledgerguard-c7557`
- Cost: $0 (free tier: 10GB bandwidth/month)
- CORS: Backend allowlists `ledgerguard-c7557.web.app` and `ledgerguard-c7557.firebaseapp.com`

### Process Roles — Hetzner (multi-instance phase 2, 2026-12-26)

One Go binary, ROLE-gated at boot into three process roles plus a one-shot
migration job (`backend/cmd/server/roles.go`):

| Role | `ROLE=` | Serves | Starts |
|---|---|---|---|
| api | `api` | Authenticated HTTP surface + `/metrics` (internal-key gated) | Nothing from the queue or schedulers; `OwnsSync=true`, refuses the legacy direct-sync route |
| worker | `worker` | `/health` only | Queue worker pools + `RecoveryService` (`role.RunsWorkers()`) |
| scheduler | `scheduler` | `/health` only | Every scheduler behind a Redis lease — exactly one active instance per deployment — plus the admin-trigger queue consumer; refuses to boot without `QUEUE_OWNS_SYNC=true` |
| migrate | `--migrate-only` flag, no `ROLE` | Nothing — runs once and exits | Migrations to completion; every other role `depends_on` it with `condition: service_completed_successfully` |

All four build and run the identical image (`ledgerguard-backend:latest`,
`deploy/cohost/docker-compose.cohost.yml`) — this is a deployment split of one
codebase, not separate binaries. Planned replicas: api×2, worker×2,
scheduler×1 (the lease means only one scheduler instance is ever active, but
every replica's DB pool still opens), sized against Postgres's
`max_connections=100` default (`DB_MAX_CONNS` 15/10/5 per role,
docker-compose.cohost.yml:9-20). Full derivation, including why only the
scheduler role needed a distributed lock: `docs/derivations/process-topology.md`.

---

## 7. Scalability Strategy

### Current
- Three process roles (api / worker / scheduler), N replicas of api and
  worker, exactly one active scheduler instance via a Redis lease — see
  "Process Roles" above and `docs/derivations/process-topology.md`
- PostgreSQL for all data
- Full rebuild each sync

### Indexed Tables
```sql
-- Transactions (high volume)
CREATE INDEX idx_transactions_workspace_date
ON transactions(workspace_id, transaction_date DESC);

CREATE INDEX idx_transactions_shop
ON transactions(workspace_id, shop_domain);

-- Subscriptions
CREATE INDEX idx_subscriptions_workspace_status
ON subscriptions(workspace_id, status);

CREATE INDEX idx_subscriptions_risk
ON subscriptions(workspace_id, risk_state);

-- Snapshots
CREATE INDEX idx_snapshots_workspace_date
ON daily_metrics_snapshot(workspace_id, snapshot_date DESC);
```

### Storage Retention
| Data | Retention |
|------|-----------|
| Transactions | 12 months (rolling) |
| Subscriptions | Current state |
| Snapshots | Permanent |
| Audit logs | 2 years |

### Future: Hybrid Incremental Mode
```
Phase 1 (MVP): Full rebuild every sync
Phase 2: Incremental for recent transactions + periodic full rebuild
Phase 3: Event-driven updates via webhooks
```

### Horizontal Scaling
- **Built (multi-instance phase 2, 2026-12-26):** role-split backend →
  N api/worker replicas, one active scheduler via lease (see "Process
  Roles" above)
- **Still future:** PostgreSQL read replicas; a second backend host behind a
  load balancer (phase 3 — see `.superpowers/sdd/2026-12-26-multi-instance-phase2-3/`)
- Redis already used for the job queue, progress tracking, and the scheduler
  lease — not yet for sessions/caching

---

## 8. Database Schema

```sql
-- Core tables
CREATE TABLE workspaces (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(255) NOT NULL,
    owner_id VARCHAR(128) NOT NULL, -- Firebase UID
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE workspace_members (
    workspace_id UUID REFERENCES workspaces(id),
    user_id VARCHAR(128) NOT NULL,
    role VARCHAR(20) NOT NULL CHECK (role IN ('OWNER', 'ADMIN', 'VIEWER')),
    created_at TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (workspace_id, user_id)
);

CREATE TABLE integrations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID REFERENCES workspaces(id),
    provider VARCHAR(50) NOT NULL, -- 'shopify_partner'
    org_id VARCHAR(100),
    encrypted_token BYTEA NOT NULL,
    app_ids TEXT[], -- Selected apps to track
    last_sync_at TIMESTAMPTZ,
    sync_status VARCHAR(20) DEFAULT 'IDLE',
    created_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID REFERENCES workspaces(id),
    shopify_gid VARCHAR(255) UNIQUE NOT NULL,
    type VARCHAR(50) NOT NULL, -- RECURRING, USAGE, ONE_TIME, REFUND
    amount_cents BIGINT NOT NULL,
    currency VARCHAR(3) DEFAULT 'USD',
    app_name VARCHAR(255),
    shop_domain VARCHAR(255),
    transaction_date TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE subscriptions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID REFERENCES workspaces(id),
    shopify_gid VARCHAR(255) UNIQUE NOT NULL,
    shop_domain VARCHAR(255) NOT NULL,
    plan_name VARCHAR(255),
    price_cents BIGINT NOT NULL,
    currency VARCHAR(3) DEFAULT 'USD',
    status VARCHAR(20) NOT NULL, -- ACTIVE, CANCELLED, FROZEN, PENDING
    risk_state VARCHAR(30) NOT NULL, -- SAFE, ONE_CYCLE_MISSED, TWO_CYCLE_MISSED, CHURNED
    current_period_end TIMESTAMPTZ,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE daily_metrics_snapshot (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID REFERENCES workspaces(id),
    snapshot_date DATE NOT NULL,
    renewal_success_rate DECIMAL(5,2),
    active_mrr_cents BIGINT,
    at_risk_mrr_cents BIGINT,
    usage_revenue_cents BIGINT,
    total_revenue_cents BIGINT,
    safe_count INT,
    one_cycle_missed_count INT,
    two_cycle_missed_count INT,
    churned_count INT,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE(workspace_id, snapshot_date)
);

CREATE TABLE notifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID REFERENCES workspaces(id),
    type VARCHAR(50) NOT NULL,
    channel VARCHAR(20) NOT NULL, -- email, slack, in_app
    payload JSONB,
    sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ DEFAULT NOW()
);
```

---

## 9. External Integrations

### Shopify Partner API
- **Endpoint:** `https://partners.shopify.com/{org_id}/api/2025-07/graphql.json`
- **Auth:** `X-Shopify-Access-Token` header
- **Rate Limit:** 4 requests/second (handle with backoff)

### Firebase Auth
- **Admin SDK:** Token verification
- **Client SDK:** Login, token refresh

### OpenAI (Pro)
- **Model:** GPT-4o-mini (insights), GPT-4o (chat)
- **Purpose:** Daily insight generation + AI Chat function calling
- **Input:** Structured JSON snapshot (insights) / natural language + tools (chat)
- **Output:** 80-120 word summary (insights) / tool calls + response (chat)

### Email (Notifications)
- **Provider:** SendGrid / AWS SES
- **Templates:** Transactional (alerts, summaries)

### Slack (Pro)
- **Webhook:** Incoming webhook URL per workspace
- **Format:** Block Kit messages

---

## 10. AI Chat + Internal GraphQL

### Architecture

```
Flutter Chat UI ──WebSocket──► Chat Handler
                                    │
                                    ├── Module Registry (6 modules, 16 tools)
                                    │       │
                                    │       └── Tool Execution → GraphQL Executor
                                    │                                │
                                    ├── AIClient Interface ◄─────────┘
                                    │       │
                                    │       ├── OpenAIClient (gpt-4o, function calling)
                                    │       └── ClaudeClient (future)
                                    │
                                    └── GraphQL Resolvers → Domain Services → PostgreSQL
```

### Components

| Component | Purpose |
|-----------|---------|
| `AIClient` interface | Provider-agnostic AI abstraction (OpenAI today, Claude later) |
| `Module` interface | Self-contained plugin: `Name()`, `Tools()`, `ExecuteTool()` |
| `Registry` | Registers modules, routes tool calls, builds system prompts |
| `GraphQL Executor` | Thread-safe gqlgen wrapper for tool execution |
| `Chat Handler` | WebSocket endpoint, tool call loop (max 5), state extraction |

### Modules

| Module | Tools | Description |
|--------|-------|-------------|
| `risk` | 3 | Risk summary, at-risk list, risk timeline |
| `subscriptions` | 4 | List, detail, search, summary |
| `metrics` | 3 | Current, trend, compare |
| `store_health` | 2 | Health check, overview |
| `earnings` | 2 | Summary, timeline |
| `sync` | 2 | Trigger sync, sync status |

### WebSocket Protocol

```json
// Client → Server
{ "type": "message", "content": "What's my MRR?", "context": [] }

// Server → Client (streaming)
{ "type": "thinking", "content": "Fetching metrics..." }
{ "type": "tool_call", "tool": "metrics__get_current", "args": {...} }
{ "type": "message", "content": "Your MRR is $4,250...", "state": {...}, "suggestions": [...] }
```

---

## 11. Error Handling

### API Errors
```json
{
  "error": {
    "code": "SYNC_IN_PROGRESS",
    "message": "A sync is already running for this workspace",
    "retry_after": 300
  }
}
```

### Error Codes
| Code | HTTP | Meaning |
|------|------|---------|
| `UNAUTHORIZED` | 401 | Invalid/expired token |
| `FORBIDDEN` | 403 | Insufficient permissions |
| `NOT_FOUND` | 404 | Resource not found |
| `VALIDATION_ERROR` | 400 | Invalid input |
| `SYNC_IN_PROGRESS` | 409 | Sync already running |
| `RATE_LIMITED` | 429 | Too many requests |
| `INTERNAL_ERROR` | 500 | Server error |

### Retry Strategy
```go
// Exponential backoff for external APIs
retrier := retry.New(
    retry.MaxAttempts(3),
    retry.InitialDelay(1*time.Second),
    retry.MaxDelay(30*time.Second),
    retry.Multiplier(2),
)
```

---

## 12. Observability

### Logging
- **Format:** Structured JSON, ECS-shaped (`@timestamp`, `log.level`, `message`,
  `service.name`/`service.version`) — zap v1.27.0 + the `go.elastic.co/ecszap` v1.0.2
  encoder (`internal/infrastructure/logging`), chosen so field names match the
  Elasticsearch index template directly (ADR-050).
- **Levels:** DEBUG, INFO, WARN, ERROR — read from `LOG_LEVEL` at boot; an unparseable
  level warns loudly rather than silently falling back to info.
- **Correlation fields:** `request_id` (HTTP edge, propagated onto async job payloads
  across the Redis queue boundary), `org_id` + `user_id` (after org authorization),
  `app_id` + `job_id` (sync jobs). Not every line carries all of them, and some lines
  (chi's own access log, panics, the domain layer's four stdlib `log.Printf` sites)
  carry none by construction — see `docs/derivations/logging-and-log-search.md`
  ("Where request_id stops") for the full, audited list of where correlation breaks
  and why.
- **Store + search — two deployments, only one of them running:**
  - **Local (laptop), BUILT and merged (`3a53721`):** `docker-compose.logs.yml` brings
    up a single-node Elasticsearch 8.15.3 (loopback-only, `profiles: [logs]`
    opt-in) and a Vector 0.41.1 shipper (`deploy/logging/vector.toml`) that tails
    api/worker/scheduler/migrate's Docker stdout — selected by the
    `com.docker.compose.service` label, not container name, because this repo's local
    compose project gives every container the same name prefix. Access is
    `@elastic/mcp-server-elasticsearch@0.1.1` over `scripts/logs-mcp-local`, no SSH
    tunnel needed (ES is already loopback-local to the machine running Claude).
    Retention: 7-day ILM. Gated behind manual operator steps (API key creation, MCP
    registration) documented in `docs/LOGS_MCP_SETUP.md`'s "Local rehearsal" section
    — no container has been started and no secret created as part of building it.
  - **Hetzner (the actual target), NOT BUILT:** the equivalent ES service exists only
    on an unmerged branch (PR #108, open since 2026-09-27); no Vector config, shipper,
    SSH tunnel, or MCP registration exist for it. The host it targeted was lost the
    same day the branch was written (`docs/DISASTER_RECOVERY.md`); rebuilding it is a
    later step of the recovery plan, not something this logging work depends on or
    advances. Until then, the only way to read Hetzner logs is `docker compose -f
    deploy/cohost/docker-compose.cohost.yml logs <service>` by hand.
  - See `docs/LOGS_MCP_ACTORS.puml` for both deployments drawn side by side, and
    `DECISIONS.md` ADR-050/051 (the stack choice) and ADR-085 (why local-first, and
    what changes to port the fix to Hetzner).

### Metrics
- **Built (phase 2 Task 8):** Prometheus `/metrics`, internal-key gated,
  reachable only on the `api` role (ADR-078) — rate-limit wait seconds
  (by `partner_org_id`), full-sync duration histogram (by `app_id` and
  success/failure), live Redis queue depth per queue
  (`backend/internal/infrastructure/metrics/metrics.go`).
  **Known gap:** full-sync duration is observed inside the `worker`
  role's own process, which has no `/metrics` route — see `future.md`,
  "FullSyncDuration is write-only on worker and permanently empty on api".
- Request latency (p50, p95, p99), error rates by type, active
  workspaces — not yet instrumented (aspirational)

### Alerting
- Sync failures > 3 consecutive
- Error rate > 5%
- API latency p95 > 2s
