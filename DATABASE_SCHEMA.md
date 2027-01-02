# Database Schema – LedgerGuard

## Entity Relationship Diagram

```
users
  │
  ├──< partner_accounts
  │         │
  │         └──< apps
  │               │
  │               ├──< transactions
  │               │
  │               ├──< subscriptions
  │               │         │
  │               │         └──< subscription_events
  │               │
  │               ├──< daily_metrics_snapshot
  │               │
  │               ├──< app_reviews
  │               │
  │               ├──< daily_insight
  │               │
  │               ├──< sync_jobs (self-referencing via parent_job_id)
  │               │
  │               └──< app_events
  │
  ├──< device_tokens
  │
  ├──< notification_preferences
  │
  └──< api_keys (Revenue API)
            │
            └──< api_audit_log

shops (standalone - linked to subscriptions via myshopify_domain)

billing_subscriptions (user's Razorpay B2B subscriptions)
  └── users (via user_id FK)

api_subscription_status (CQRS read model - populated from subscriptions)
api_usage_status (CQRS read model - populated from transactions)

audit_log (General audit trail for user actions)
```

---

## Tables

### users
Primary user account (linked to Firebase).

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK, DEFAULT gen_random_uuid() | Internal user ID |
| firebase_uid | VARCHAR(128) | UNIQUE, NOT NULL | Firebase Auth UID |
| email | VARCHAR(255) | NOT NULL | User email |
| role | VARCHAR(20) | NOT NULL, CHECK (OWNER, ADMIN) | User role |
| plan_tier | VARCHAR(20) | DEFAULT 'FREE' | FREE / STARTER / PRO (migration 000063, F47) |
| created_at | TIMESTAMPTZ | DEFAULT NOW() | Account creation |

### partner_accounts
Shopify Partner API connections.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Partner account ID |
| user_id | UUID | FK → users.id, NOT NULL | Owner |
| integration_type | VARCHAR(20) | NOT NULL, CHECK (OAUTH, MANUAL) | How connected |
| partner_id | VARCHAR(100) | NOT NULL | Shopify Partner org ID |
| encrypted_access_token | BYTEA | NOT NULL | AES-256-GCM encrypted |
| created_at | TIMESTAMPTZ | DEFAULT NOW() | Connection date |

### apps
Shopify apps being tracked.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | App ID |
| partner_account_id | UUID | FK → partner_accounts.id, NOT NULL | Parent account |
| partner_app_id | VARCHAR(100) | NOT NULL | Shopify app GID |
| name | VARCHAR(255) | NOT NULL | App name |
| tracking_enabled | BOOLEAN | DEFAULT TRUE | Active tracking |

### transactions
Immutable ledger of all Partner API transactions.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Transaction ID |
| app_id | UUID | FK → apps.id, NOT NULL | Parent app |
| shopify_gid | VARCHAR(255) | NOT NULL, UNIQUE (app_id, shopify_gid) | Shopify transaction GID |
| myshopify_domain | VARCHAR(255) | NOT NULL | Store domain |
| shop_name | VARCHAR(255) | | Store display name |
| charge_type | VARCHAR(20) | NOT NULL, CHECK (RECURRING, USAGE, ONE_TIME, REFUND) | Revenue type |
| gross_amount_cents | BIGINT | | Subscription price (what customer pays) |
| amount_cents | BIGINT | NOT NULL | Net revenue (after Shopify's cut) |
| currency | VARCHAR(3) | **no default** (migration 000056) | Currency code, or `''` when the Partner API amount carried none. `DEFAULT 'USD'` was dropped because USD is also a real currency, so the sentinel and the fact were indistinguishable and `CurrencyBreakdown` could only ever report one currency (F27). Pre-000056 rows are deliberately **not** backfilled — a historical `'USD'` may be either |
| transaction_date | TIMESTAMPTZ | NOT NULL | When charged |
| created_at | TIMESTAMPTZ | DEFAULT NOW() | Record creation |

### subscriptions
Current state of each subscription.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Subscription ID |
| app_id | UUID | FK → apps.id, NOT NULL | Parent app |
| shopify_gid | VARCHAR(255) | NOT NULL | Shopify subscription GID. **Not the identity** and no longer unique — Shopify mints a new one per plan change, and migration 49 dropped the constraint because a collision would abort the rebuild (ADR-054) |
| shopify_shop_gid | VARCHAR(255) | NULL | Shopify shop GID for events lookup |
| myshopify_domain | VARCHAR(255) | NOT NULL, **UNIQUE (app_id, myshopify_domain)** | Store domain — **the subscription identity** (ADR-054) |
| shop_name | VARCHAR(255) | | Store display name |
| plan_name | VARCHAR(255) | | Plan name |
| base_price_cents | BIGINT | NOT NULL | Price in cents |
| currency | VARCHAR(3) | DEFAULT 'USD' | Currency code. Written from the last recurring charge's currency by the ledger rebuild, so a store billed in two currencies has already reduced to one by the time it is read |
| billing_interval | VARCHAR(20) | DEFAULT 'MONTHLY' | MONTHLY / ANNUAL |
| status | VARCHAR(20) | NOT NULL | ACTIVE, CANCELLED, FROZEN, PENDING, UNINSTALLED |
| last_recurring_charge_date | TIMESTAMPTZ | | Last successful charge |
| expected_next_charge_date | TIMESTAMPTZ | | Next expected charge |
| risk_state | VARCHAR(30) | NOT NULL | SAFE, ONE_CYCLE_MISSED, TWO_CYCLE_MISSED, CHURNED |
| activated_at | TIMESTAMPTZ | NULL | **Real business subscription-start** = earliest RECURRING charge date. Set at rebuild (migration 000043). Use for new-sub/cohort/start logic — NOT created_at. |
| created_at | TIMESTAMPTZ | DEFAULT NOW() | **Record-created / ingestion** timestamp — RESET on every ledger rebuild (hard-delete + re-insert), so NOT the business start. |
| updated_at | TIMESTAMPTZ | DEFAULT NOW() | Last updated |
| deleted_at | TIMESTAMPTZ | NULL | Soft delete timestamp (NULL = active) |
| stable_domain_key | VARCHAR(255) | NULL | Deterministic ID from domain (`lg_sub_` + SHA1), stable across reinstalls |

### subscription_events
Subscription lifecycle events for churn analysis and auditing.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Event ID |
| subscription_id | UUID | FK → subscriptions.id, ON DELETE CASCADE | Parent subscription |
| from_status | VARCHAR(50) | NOT NULL | Previous status |
| to_status | VARCHAR(50) | NOT NULL | New status |
| from_risk_state | VARCHAR(50) | NOT NULL | Previous risk state |
| to_risk_state | VARCHAR(50) | NOT NULL | New risk state |
| event_type | VARCHAR(50) | NOT NULL | webhook, sync, manual, billing_failure, app_uninstalled |
| reason | TEXT | | Human-readable reason |
| occurred_at | TIMESTAMPTZ | NOT NULL | When the event occurred |
| created_at | TIMESTAMPTZ | DEFAULT NOW() | Record creation |

**Indexes:**
- `idx_subscription_events_subscription_id` - Find events by subscription
- `idx_subscription_events_type_occurred` - Find events by type and date
- `idx_subscription_events_churn` - Find churn events (WHERE to_risk_state = 'CHURNED')

### daily_metrics_snapshot
Daily KPI snapshots — a **derived cache**, not an audit trail (ADR-062, F92; see Notes 1). **Single table serves all granularities** (daily/weekly/monthly) — weekly and monthly views are derived at query time via `DownsampleSnapshots()` which picks the last snapshot per period. No separate tables needed (see ADR-041 in DECISIONS.md).

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Snapshot ID |
| app_id | UUID | FK → apps.id, NOT NULL | Parent app |
| date | DATE | NOT NULL | Snapshot date |
| active_mrr_cents | BIGINT | | Monthly recurring revenue |
| renewal_success_rate | DECIMAL(5,2) | | Percentage (0-100) |
| revenue_at_risk_cents | BIGINT | | At-risk MRR |
| usage_revenue_cents | BIGINT | | Usage-based revenue |
| total_revenue_cents | BIGINT | | Total revenue |
| safe_count | INT | | Subscriptions in SAFE |
| one_cycle_missed_count | INT | | ONE_CYCLE_MISSED count |
| two_cycle_missed_count | INT | | TWO_CYCLE_MISSED count |
| churned_count | INT | | CHURNED count |
| currency | VARCHAR(3) | NOT NULL DEFAULT `''` (migration 000057) | The unit of every `*_cents` column above. `''` means unknown — rows written before 000057 keep it, and are re-derived on the next sync. **Never defaulted to USD**, for the same reason as `transactions.currency`. Read by `entity.MetricsSummary.Currency`, the `/metrics`, `/metrics/latest`, `/metrics/trend` and `/forecast` responses. Still the FIRST currency the engine saw, so a genuinely mixed set is labelled with one of its currencies (F27) — one column cannot express a breakdown |
| created_at | TIMESTAMPTZ | DEFAULT NOW() | Record creation |
| UNIQUE | | (app_id, date) | One snapshot per app per day |

### daily_insight
AI-generated daily summaries (Pro tier).

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Insight ID |
| app_id | UUID | FK → apps.id, NOT NULL | Parent app |
| date | DATE | NOT NULL | Insight date |
| insight_text | TEXT | NOT NULL | AI-generated summary (80-120 words) |
| created_at | TIMESTAMPTZ | DEFAULT NOW() | Generation time |
| UNIQUE | | (app_id, date) | One insight per app per day |

### device_tokens
Push notification tokens.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Token ID |
| user_id | UUID | FK → users.id, NOT NULL | Owner |
| device_token | VARCHAR(500) | NOT NULL | FCM/APNs token |
| platform | VARCHAR(20) | NOT NULL | ios, android, web |
| created_at | TIMESTAMPTZ | DEFAULT NOW() | Registration time |
| updated_at | TIMESTAMPTZ | DEFAULT NOW() | Last refresh |

### notification_preferences
User notification settings.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Preference ID |
| user_id | UUID | FK → users.id, UNIQUE, NOT NULL | Owner (one per user) |
| critical_enabled | BOOLEAN | DEFAULT TRUE | Risk state change alerts |
| daily_summary_enabled | BOOLEAN | DEFAULT TRUE | Daily summary email |
| daily_summary_time | TIME | DEFAULT '08:00' | Local time for summary |
| slack_webhook_url | VARCHAR(500) | | Slack integration (Pro) |
| ai_provider | VARCHAR(20) | DEFAULT 'openai' | Preferred AI provider (openai, claude) |
| created_at | TIMESTAMPTZ | DEFAULT NOW() | Creation time |
| updated_at | TIMESTAMPTZ | DEFAULT NOW() | Last modified |

### shops
Shop brand data fetched from Shopify Storefront API during sync. Linked to subscriptions via `myshopify_domain`.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK, DEFAULT gen_random_uuid() | Shop ID |
| myshopify_domain | VARCHAR(255) | UNIQUE, NOT NULL | Store domain (e.g., my-store.myshopify.com) |
| shopify_shop_gid | VARCHAR(255) | | Shopify shop GID |
| shop_name | VARCHAR(255) | | Store display name |
| logo_url | TEXT | | Brand logo URL |
| square_logo_url | TEXT | | Square brand logo URL |
| cover_image_url | TEXT | | Brand cover image URL |
| primary_domain | VARCHAR(255) | | Custom domain (if set) |
| country_code | VARCHAR(10) | | Store country |
| currency_code | VARCHAR(3) | | Store currency |
| created_at | TIMESTAMPTZ | DEFAULT NOW() | First fetched |
| updated_at | TIMESTAMPTZ | DEFAULT NOW() | Last updated |

**Indexes:**
- `idx_shops_domain` - Lookup by myshopify_domain

---

## Revenue API Tables (CQRS Read Model)

### api_keys
API keys for external Revenue API access.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Key ID |
| user_id | UUID | FK → users.id, NOT NULL | Key owner |
| key_hash | VARCHAR(64) | UNIQUE, NOT NULL | SHA-256 hash of raw key |
| name | VARCHAR(100) | | User-friendly key name |
| rate_limit_per_minute | INT | DEFAULT 60, CHECK 1-1000 | Per-key rate limit |
| created_at | TIMESTAMPTZ | NOT NULL, DEFAULT NOW() | Creation time |
| revoked_at | TIMESTAMPTZ | | NULL = active, set = revoked |

### api_subscription_status
CQRS read model for subscription payment status.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Record ID |
| shopify_gid | VARCHAR(255) | UNIQUE, NOT NULL | Shopify GraphQL ID |
| app_id | UUID | NOT NULL | Parent app (for tenant isolation) |
| myshopify_domain | VARCHAR(255) | NOT NULL | Store domain |
| shop_name | VARCHAR(255) | | Store display name |
| plan_name | VARCHAR(255) | | Subscription plan name |
| risk_state | VARCHAR(30) | NOT NULL | SAFE, ONE_CYCLE_MISSED, TWO_CYCLES_MISSED, CHURNED |
| is_paid_current_cycle | BOOLEAN | NOT NULL | Quick payment check |
| months_overdue | INT | DEFAULT 0, CHECK >= 0 | Months without payment |
| last_successful_charge_date | TIMESTAMPTZ | | Last successful charge |
| expected_next_charge_date | TIMESTAMPTZ | | Next expected charge |
| status | VARCHAR(20) | NOT NULL | ACTIVE, CANCELLED, FROZEN, PENDING, UNINSTALLED |
| last_synced_at | TIMESTAMPTZ | NOT NULL | When read model updated |

### api_usage_status
CQRS read model for usage billing status.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Record ID |
| shopify_gid | VARCHAR(255) | UNIQUE, NOT NULL | Shopify GraphQL ID |
| subscription_shopify_gid | VARCHAR(255) | NOT NULL | Parent subscription GID |
| subscription_id | UUID | NOT NULL | Parent subscription ID |
| billed | BOOLEAN | DEFAULT FALSE | Has Shopify billed this? |
| billing_date | TIMESTAMPTZ | | When billed (if billed) |
| amount_cents | INT | NOT NULL, CHECK >= 0 | Usage charge amount |
| description | TEXT | | Usage description |
| last_synced_at | TIMESTAMPTZ | NOT NULL | When read model updated |

### api_audit_log
Audit log for Revenue API requests.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Log entry ID |
| api_key_id | UUID | FK → api_keys.id, NOT NULL | Which key made request |
| endpoint | VARCHAR(255) | NOT NULL | e.g., /v1/subscription/... |
| method | VARCHAR(10) | NOT NULL | GET, POST, etc. |
| request_params | JSONB | | Sanitized params (no secrets) |
| response_status | INT | NOT NULL | HTTP status code |
| response_time_ms | INT | NOT NULL | Request duration |
| ip_address | VARCHAR(45) | | Client IP (v4 or v6) |
| user_agent | TEXT | | Client user agent |
| created_at | TIMESTAMPTZ | NOT NULL, DEFAULT NOW() | Request time |

### audit_log
General audit trail for user actions (compliance, debugging, activity monitoring).

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | Log entry ID |
| user_id | UUID | FK → users.id ON DELETE SET NULL | User who performed action (NULL for system actions) |
| action | VARCHAR(50) | NOT NULL | Action type (LOGIN, LOGOUT, APP_SELECT, SYNC_START, etc.) |
| resource_type | VARCHAR(50) | NOT NULL | Type of resource (USER, APP, SUBSCRIPTION, PARTNER, etc.) |
| resource_id | UUID | | ID of affected resource |
| details | JSONB | | Additional context (sanitized, no sensitive data) |
| ip_address | VARCHAR(45) | | Client IP (v4 or v6) |
| user_agent | TEXT | | Client user agent |
| created_at | TIMESTAMPTZ | NOT NULL, DEFAULT NOW() | Action time |

**Indexes:**
- `idx_audit_log_user_created` - Find actions by user and time
- `idx_audit_log_created` - Time-based queries
- `idx_audit_log_action` - Action-based queries
- `idx_audit_log_resource` - Resource-based lookups (WHERE resource_id IS NOT NULL)

---

## SQL DDL

```sql
-- Enable UUID extension
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- users
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    firebase_uid VARCHAR(128) UNIQUE NOT NULL,
    email VARCHAR(255) NOT NULL,
    role VARCHAR(20) NOT NULL CHECK (role IN ('OWNER', 'ADMIN')),
    plan_tier VARCHAR(20) DEFAULT 'FREE' CHECK (plan_tier IN ('FREE', 'STARTER', 'PRO')), -- widened by 000063 (F47); was ('FREE', 'PRO')
    created_at TIMESTAMPTZ DEFAULT NOW()
);

-- partner_accounts
-- org_id is the primary scoping mechanism for multi-org data access.
-- Queries use FindByOrgID (preferred) with FindByUserID as fallback.
CREATE TABLE partner_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    integration_type VARCHAR(20) NOT NULL CHECK (integration_type IN ('OAUTH', 'MANUAL')),
    partner_id VARCHAR(100) NOT NULL,
    encrypted_access_token BYTEA NOT NULL,
    created_at TIMESTAMPTZ DEFAULT NOW()
);

-- apps
CREATE TABLE apps (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    partner_account_id UUID NOT NULL REFERENCES partner_accounts(id) ON DELETE CASCADE,
    partner_app_id VARCHAR(100) NOT NULL,
    name VARCHAR(255) NOT NULL,
    tracking_enabled BOOLEAN DEFAULT TRUE,
    UNIQUE (partner_account_id, partner_app_id)
);

-- transactions
CREATE TABLE transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id UUID NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    shopify_gid VARCHAR(255) NOT NULL,
    myshopify_domain VARCHAR(255) NOT NULL,
    charge_type VARCHAR(20) NOT NULL CHECK (charge_type IN ('RECURRING', 'USAGE', 'ONE_TIME', 'REFUND')),
    amount_cents BIGINT NOT NULL,
    currency VARCHAR(3),                   -- no DEFAULT since migration 000056: 'USD' was
                                           -- both the unknown-currency sentinel and a real
                                           -- value, which made the two indistinguishable
    transaction_date TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE (app_id, shopify_gid)  -- per-app, not global (ADR-048, migrations 45/48)
);

-- subscriptions
CREATE TABLE subscriptions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id UUID NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    shopify_gid VARCHAR(255) NOT NULL,
    myshopify_domain VARCHAR(255) NOT NULL,
    plan_name VARCHAR(255),
    base_price_cents BIGINT NOT NULL,
    currency VARCHAR(3) DEFAULT 'USD',
    billing_interval VARCHAR(20) DEFAULT 'MONTHLY' CHECK (billing_interval IN ('MONTHLY', 'ANNUAL')),
    status VARCHAR(20) NOT NULL CHECK (status IN ('ACTIVE', 'CANCELLED', 'FROZEN', 'PENDING')),
    last_recurring_charge_date TIMESTAMPTZ,
    expected_next_charge_date TIMESTAMPTZ,
    risk_state VARCHAR(30) NOT NULL CHECK (risk_state IN ('SAFE', 'ONE_CYCLE_MISSED', 'TWO_CYCLE_MISSED', 'CHURNED')),
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW(),
    stable_domain_key VARCHAR(255),
    UNIQUE (app_id, myshopify_domain)  -- the identity: survives plan changes (ADR-054, migration 49).
                                       -- UNIQUE (app_id, shopify_gid) was DROPPED by migration 49:
                                       -- with the domain as the conflict target, a GID collision is
                                       -- unhandled and aborts the whole rebuild (see ADR-054).
);

-- daily_metrics_snapshot
CREATE TABLE daily_metrics_snapshot (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id UUID NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    date DATE NOT NULL,
    active_mrr_cents BIGINT,
    renewal_success_rate DECIMAL(5,2),
    revenue_at_risk_cents BIGINT,
    usage_revenue_cents BIGINT,
    total_revenue_cents BIGINT,
    safe_count INT,
    one_cycle_missed_count INT,
    two_cycle_missed_count INT,
    churned_count INT,
    currency VARCHAR(3) NOT NULL DEFAULT '',   -- migration 000057: the unit of every
                                               -- *_cents column above. '' = unknown
    created_at TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE (app_id, date)
);

-- daily_insight
CREATE TABLE daily_insight (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id UUID NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    date DATE NOT NULL,
    insight_text TEXT NOT NULL,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE (app_id, date)
);

-- device_tokens
CREATE TABLE device_tokens (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_token VARCHAR(500) NOT NULL,
    platform VARCHAR(20) NOT NULL CHECK (platform IN ('ios', 'android', 'web')),
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW()
);

-- notification_preferences
CREATE TABLE notification_preferences (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID UNIQUE NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    critical_enabled BOOLEAN DEFAULT TRUE,
    daily_summary_enabled BOOLEAN DEFAULT TRUE,
    daily_summary_time TIME DEFAULT '08:00',
    slack_webhook_url VARCHAR(500),
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW()
);

---
-- INDEXES
---

-- transactions: high-volume queries
CREATE INDEX idx_transactions_app_date ON transactions(app_id, transaction_date DESC);
CREATE INDEX idx_transactions_domain ON transactions(app_id, myshopify_domain);
CREATE INDEX idx_transactions_type ON transactions(app_id, charge_type);

-- subscriptions: risk queries
CREATE INDEX idx_subscriptions_app_status ON subscriptions(app_id, status);
CREATE INDEX idx_subscriptions_app_risk ON subscriptions(app_id, risk_state);
CREATE INDEX idx_subscriptions_domain ON subscriptions(myshopify_domain);

-- snapshots: time-series queries
CREATE INDEX idx_snapshots_app_date ON daily_metrics_snapshot(app_id, date DESC);

-- partner_accounts: user and partner lookups
CREATE INDEX idx_partner_accounts_user_id ON partner_accounts(user_id);
CREATE INDEX idx_partner_accounts_partner_id ON partner_accounts(partner_id);

-- device_tokens: push notifications
CREATE INDEX idx_device_tokens_user ON device_tokens(user_id);

---
-- TRIGGERS
---

-- Auto-update updated_at
CREATE OR REPLACE FUNCTION update_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER subscriptions_updated_at
    BEFORE UPDATE ON subscriptions
    FOR EACH ROW EXECUTE FUNCTION update_updated_at();

CREATE TRIGGER device_tokens_updated_at
    BEFORE UPDATE ON device_tokens
    FOR EACH ROW EXECUTE FUNCTION update_updated_at();

CREATE TRIGGER notification_preferences_updated_at
    BEFORE UPDATE ON notification_preferences
    FOR EACH ROW EXECUTE FUNCTION update_updated_at();
```

---

## Migrations

| Migration | Description | Status |
|-----------|-------------|--------|
| 000001_create_users_table | Create users table with Firebase UID, role, plan_tier | ✓ Implemented |
| 000002_create_partner_accounts_table | Create partner_accounts table with encrypted tokens | ✓ Implemented |
| 000003_create_apps_table | Create apps table for tracking Shopify apps | ✓ Implemented |
| 000004_create_transactions_table | Create transactions table for immutable ledger | ✓ Implemented |
| 000005_create_subscriptions_table | Create subscriptions table with risk state tracking | ✓ Implemented |
| 000006_create_daily_metrics_snapshot_table | Create daily_metrics_snapshot for KPI storage | ✓ Implemented |
| 000007_create_daily_insight_table | Create daily_insight for AI-generated summaries | ✓ Implemented |
| 000008_create_device_tokens_table | Create device_tokens for push notifications | ✓ Implemented |
| 000009_create_notification_preferences_table | Create notification_preferences for user settings | ✓ Implemented |
| 000010_add_shop_name_to_subscriptions | Add shop_name column to subscriptions table | ✓ Implemented |
| 000011_add_shop_name_and_gross_amount_to_transactions | Add shop_name and gross_amount_cents to transactions | ✓ Implemented |
| 000012_create_api_keys_table | Create api_keys for Revenue API authentication | ✓ Implemented |
| 000013_create_api_subscription_status_table | Create api_subscription_status (CQRS read model) | ✓ Implemented |
| 000014_create_api_usage_status_table | Create api_usage_status (CQRS read model) | ✓ Implemented |
| 000015_create_api_audit_log_table | Create api_audit_log for request logging | ✓ Implemented |
| 000016_add_subscription_filter_indexes | Add indexes for subscription filtering | ✓ Implemented |
| 000017_add_revenue_share_tier | Add revenue share tier tracking to apps | ✓ Implemented |
| 000018_add_earnings_tracking | Add earnings availability tracking to transactions | ✓ Implemented |
| 000019_create_user_preferences_table | Create user_preferences for dashboard configuration | ✓ Implemented |
| 000020_add_transaction_subscription_details | Add shop/subscription details to transactions | ✓ Implemented |
| 000021_add_soft_deletes | Add deleted_at for soft deletes on subscriptions | ✓ Implemented |
| 000022_add_shop_gid_to_subscriptions | Add shopify_shop_gid to subscriptions for webhook events | ✓ Implemented |
| 000023_create_subscription_events_table | Create subscription_events for lifecycle tracking | ✓ Implemented |
| 000024_create_audit_log_table | Create audit_log for general action logging | ✓ Implemented |
| 000025_add_onboarding_completed_at | Add onboarding_completed_at to users table | ✓ Implemented |
| 000026_add_default_app_to_preferences | Add default_app_id to user_preferences for multi-app support | ✓ Implemented |
| 000027_add_install_count_to_apps | Add install_count to apps table for Partner API data | ✓ Implemented |
| 000028_add_ai_provider_to_user_preferences | Add ai_provider column for per-user AI provider selection | Planned |
| 000029_create_shops_table | Create shops table for Shopify store brand data (logos) | ✓ Implemented |
| 000030_create_billing_subscriptions_table | Create billing_subscriptions for Razorpay B2B billing | ✓ Implemented |
| 000031_add_app_store_slug | Add app_store_slug column to apps table | ✓ Implemented |
| 000032_create_app_reviews_table | Create app_reviews table for scraped Shopify reviews | ✓ Implemented |
| 000033_create_sync_jobs_table | Create sync_jobs table for async queue-based sync tracking | ✓ Implemented |
| 000034_create_app_events_table | Create app_events table for Shopify lifecycle events | ✓ Implemented |
| 000035_add_stable_domain_key_to_subscriptions | Add stable_domain_key column to subscriptions | ✓ Implemented |
| 000036_create_organizations_tables | Create organizations, org_members, org_invitations, org_audit_log + add org_id to partner_accounts, billing_subscriptions, api_keys | ✓ Implemented |
| 000037_backfill_organizations | Backfill: create personal org per user, set org_id on partner_accounts/billing_subscriptions/api_keys, make org_id NOT NULL, add indexes | ✓ Implemented |
| 000038_add_selected_org_to_preferences | Add selected_org_id to user_preferences for cross-device org persistence | ✓ Implemented |
| 000039_extend_notification_preferences | Add email/slack/churn/revenue/review alert toggles + risk_threshold_days to notification_preferences | ✓ Implemented |
| 000040_add_sync_workspace_to_preferences | Add auto_sync, sync_frequency and three more sync workspace columns to user_preferences | ✓ Implemented |
| 000041_add_name_to_partner_accounts | Add name to partner_accounts | ✓ Implemented |
| 000042_backfill_default_orgs | Backfill a default org for users without a membership row | ✓ Implemented |
| 000043_add_subscription_activated_at | Add activated_at; created_at is reset on every rebuild so it cannot serve as the start date (no longer true for surviving rows — ADR-054) | ✓ Implemented |
| 000044_allow_uninstalled_subscription_status | Allow UNINSTALLED in the subscriptions status CHECK | ✓ Implemented |
| 000045_subscription_gid_unique_per_app | UNIQUE (app_id, shopify_gid) on subscriptions + api_subscription_status; the global constraint let one app's rebuild clobber another's row (ADR-048) | ✓ Implemented |
| 000046_create_app_plan_labels | Create app_plan_labels for operator-supplied plan names | ✓ Implemented |
| 000047_create_app_mobile_links | Create app_mobile_links for iOS/Android store ids | ✓ Implemented |
| 000048_transaction_gid_unique_per_app | UNIQUE (app_id, shopify_gid) on transactions — the follow-up ADR-048 recorded and never did | ✓ Implemented |
| 000049_subscription_identity_per_domain | UNIQUE (app_id, myshopify_domain) and DROP UNIQUE (app_id, shopify_gid) — a store keeps one row and one id across rebuilds, so subscription_events survive (ADR-054, F3) | ✓ Implemented |
| 000050_add_is_demo_to_apps | Add is_demo to apps — the public Revenue API must never serve seeded sample stores | ✓ Implemented |
| 000051_sync_job_lookback_days | Add lookback_days to sync_jobs — a catch-up sync fetches a delta, not the full history | ✓ Implemented |
| 000052_usage_status_app_scope | Add app_id to api_usage_status; UNIQUE (app_id, shopify_gid) replaces the global one, which let one app's rebuild overwrite another's row in the public read model (F70) | ✓ Implemented |
| 000053_revenue_share_tier_no_default | DROP DEFAULT on apps.revenue_share_tier — 000017's `DEFAULT_20` never fired (the INSERT always binds) and contradicted two other defaults. NULL now means **not stated**, and the tier is inferred from observed Shopify fees (F91) | ✓ Implemented |
| 000054_snapshot_is_derived_not_audit | Comment-only: daily_metrics_snapshot is a derived cache, not the immutable audit trail 000006 declared — four code paths overwrite or delete it (ADR-062, F92) | ✓ Implemented |
| 000055_app_webhook_token | Add `apps.webhook_token_hash` + partial unique index — a Shopify webhook names the shop and never the app, so the delivery URL carries a per-app token that is both identity and credential (F74). NULL = webhooks off, which is the default and the per-app switch |  ✓ Implemented |
| 000056_transactions_currency_no_default | DROP DEFAULT on `transactions.currency` — `'USD'` was both the unknown-currency sentinel and a real value, so `CurrencyBreakdown` could never see more than one currency (F27). Existing rows deliberately NOT backfilled | ✓ Implemented |
| 000057_snapshot_currency | Add `daily_metrics_snapshot.currency` — ten `*_cents` columns had no unit at all, so the Flutter dashboard hardcoded a `$` and the MRR report re-attached a unit by scanning subscriptions. Still ONE row per (app_id, date): per-currency buckets would mean re-keying, which silently changes what three finders mean for 26 call sites | ✓ Implemented |
| 000058_create_fx_rates | Create `fx_rates` — **append-only** daily ECB rates via Frankfurter (ADR-067). Never `UPDATE`d: a correction is a new row with a later `observed_at` | ✓ Implemented |
| 000059_currency_preference_native_default | `user_preferences.currency` DEFAULT `'USD'` → `''` (native), and backfill existing `'USD'` rows. Every existing user otherwise shipped with display_currency=USD, which 503'd mixed-currency and subscription-less apps and claimed "converted at the rate of…" over figures never converted | ✓ Implemented |
| 000060_create_scheduler_runs | Create `scheduler_runs` — one row per named scheduler, holding the last date it completed. Gives `DailyCatchupScheduler` a durable watermark (`ClaimRun`) instead of an in-memory `lastRunDate`: a process down across the whole of the target hour used to skip the night with no catch-up at all, and a restart lost the field entirely (multi-instance phase 1, Task 7) | ✓ Implemented |
| 000061_create_processed_webhooks | Create `processed_webhooks` — one row per `(provider, delivery_id)`, via `ClaimDelivery`'s `INSERT ... ON CONFLICT (provider, delivery_id) DO NOTHING`. A duplicate Razorpay delivery (at-least-once) could otherwise run `updateUserPlanTier` twice; wired into `BillingHandler.HandleWebhook` ahead of `HandleWebhookEvent`, and a missing `X-Razorpay-Event-Id` fails closed (not processed, still HTTP 200). `UpdatePlanTier` on `users` also changed from `FindByID`-then-`Update` (which rewrites email/role/plan_tier/onboarding_completed_at together) to a single targeted `UPDATE users SET plan_tier = $2 WHERE id = $1`. Has a retention pruner (`NamedAuditPruner{Name: "processed_webhooks"}`) despite having no "audit" in its name (multi-instance phase 1, Task 9) | ✓ Implemented |
| 000062_create_sent_notifications | Create `sent_notifications` — one row per `(user_id, app_id, sent_date, hour, kind)`, via `ClaimSend`'s `INSERT ... ON CONFLICT (user_id, app_id, sent_date, hour, kind) DO NOTHING`. `NotificationScheduler` used to track "already sent this hour" in an in-memory `lastCheckedHour`, true only for the process that set it — a redeploy mid-hour started a new process with `lastCheckedHour == -1`, resending every daily summary the dead process had already sent (multi-instance phase 2, Task 5). Hour-grained, not day-grained, because `RunForHour(hour)` is the scheduler's own unit of work. Has a retention pruner (`NamedAuditPruner{Name: "sent_notifications"}`) | ✓ Implemented |
| 000063_allow_starter_user_plan_tier | Widen `users.plan_tier`'s CHECK from `('FREE', 'PRO')` to `('FREE', 'STARTER', 'PRO')` (F47, user-visible-defects Task 3). `organizations.plan_tier` (migration 000036) already allowed STARTER; `users.plan_tier` never did, so every STARTER Razorpay delivery hit the constraint and retried forever (loudly, since the F102/F47-partial fix, but never successfully). Forward-only; existing rows unaffected | ✓ Implemented |
| 000064_create_webhook_deliveries | Create `webhook_deliveries` — one row per inbound webhook, success and failure, across every provider (`provider` column: `shopify`, `razorpay`). Backs the Webhooks page, which previously computed "0 delivered, 0 failed, 0% success rate" from a hardcoded empty list. `app_id` is NULLABLE, `ON DELETE SET NULL` — unverified Shopify deliveries and every Razorpay billing event (not scoped to any Shopify app) are recorded unattributed, never with the zero UUID; `FindByAppID` refuses `uuid.Nil` and its `WHERE app_id = $1` plain equality can never match `NULL`, so an app-scoped read can never surface one. No raw payload or header is ever stored — `payload_summary` is `topic=... bytes=...` (derived), `error_message` goes through `pkg/redact.Error`. Retention: registered as a `NamedAuditPruner{Name: "webhook_deliveries"}` sharing the single `AUDIT_RETENTION_DAYS` config value every other pruner uses (default 0 = keep forever; see `config.go`'s `Audit.RetentionDays` doc) | ✓ Implemented |

---

## Notes

1. **Immutability:** `transactions` is append-only. `daily_metrics_snapshot` is **not** — it is a derived cache, replayed in full from `transactions` on every sync and deleted by `ResetAppData` and by `ON DELETE CASCADE` (ADR-062, F92)
2. **Encryption:** `encrypted_access_token` uses AES-256-GCM with app-level master key
3. **Soft Delete:** Implemented for subscriptions via `deleted_at` column; use `tracking_enabled` for apps
4. **Retention:** Transactions kept for 12 months; snapshots are kept indefinitely but are rebuildable, so retention is a convenience, not a guarantee
6. **Granularity:** `daily_metrics_snapshot` stores daily rows only. Weekly/monthly views are computed at query time via `DownsampleSnapshots()` (ADR-041). ~365 rows/year/app is trivial for PostgreSQL. `UpsertBatch` writes snapshots in multi-row batches of 50 for efficient backfill.
5. **Timezone:** All timestamps in UTC (TIMESTAMPTZ)

---

## app_reviews (Migration 000032)

Scraped reviews from the Shopify App Store. Linked to apps via `app_id`. Deduped via `source_review_id` (hash of author+date+body).

| Column | Type | Notes |
|--------|------|-------|
| id | UUID | PK |
| app_id | UUID | FK → apps(id) ON DELETE CASCADE |
| source_review_id | TEXT | Dedup key (SHA-256 hash) |
| author | TEXT | Reviewer name |
| rating | INT | 1-5, CHECK constraint |
| body | TEXT | Review text |
| review_date | TIMESTAMP | When the review was posted |
| location | TEXT | Reviewer country |
| time_using | TEXT | e.g. "4 months using the app" |
| source | TEXT | Default "shopify_app_store" |
| scraped_at | TIMESTAMP | When scraped |
| created_at | TIMESTAMP | |
| updated_at | TIMESTAMP | |

**Constraints:** UNIQUE(app_id, source_review_id)
**Indexes:** app_id, (app_id, review_date DESC)

---

## billing_subscriptions (Migration 000030)

Tracks LedgerSpear B2B subscriptions managed via Razorpay.

| Column | Type | Notes |
|--------|------|-------|
| id | UUID | PK |
| user_id | UUID | FK → users(id) |
| razorpay_subscription_id | VARCHAR(255) | Unique, Razorpay sub ID |
| razorpay_plan_id | VARCHAR(255) | Razorpay plan ID |
| razorpay_customer_id | VARCHAR(255) | Razorpay customer ID |
| plan | VARCHAR(50) | STARTER, PRO |
| status | VARCHAR(50) | CREATED, ACTIVE, PENDING, HALTED, CANCELLED, COMPLETED |
| amount_cents | INTEGER | Monthly price in USD cents |
| currency | VARCHAR(10) | Default USD |
| current_period_start | TIMESTAMPTZ | Nullable |
| current_period_end | TIMESTAMPTZ | Nullable |
| short_url | TEXT | Razorpay hosted checkout URL |
| created_at | TIMESTAMPTZ | |
| updated_at | TIMESTAMPTZ | |

**Indexes:** user_id, razorpay_subscription_id, status

---

## sync_jobs (Migration 000033)

Async sync job tracking for the queue-based sync system. Each job represents a unit of work (e.g., transaction fetch, snapshot backfill). Full sync creates a parent job with 6 children.

| Column | Type | Notes |
|--------|------|-------|
| id | UUID | PK |
| app_id | UUID | NOT NULL |
| user_id | UUID | NOT NULL |
| partner_account_id | UUID | NOT NULL |
| job_type | VARCHAR(50) | full_sync, transaction_sync, snapshot_sync, event_sync, status_sync, store_sync, review_sync |
| parent_job_id | UUID | FK → sync_jobs(id), NULL for top-level |
| status | VARCHAR(30) | pending, processing, completed, failed, cancelled, partial_failure |
| priority | INT | 0=normal, 1=high |
| total_items | INT | Total items to process |
| completed_items | INT | Items processed so far |
| entity_type | VARCHAR(50) | transaction, store, review, event, snapshot, subscription |
| error_message | TEXT | Error details if failed |
| worker_id | VARCHAR(100) | Which worker is processing |
| started_at | TIMESTAMPTZ | When processing began |
| completed_at | TIMESTAMPTZ | When finished |
| created_at | TIMESTAMPTZ | |
| updated_at | TIMESTAMPTZ | |

**Indexes:** app_id, status, parent_job_id, (app_id, job_type, status), created_at

---

## app_events (Migration 000034)

Shopify app lifecycle events (install, uninstall, subscription changes) fetched from Partner API. Used for subscription status enrichment.

| Column | Type | Notes |
|--------|------|-------|
| id | UUID | PK |
| app_id | UUID | NOT NULL |
| shopify_shop_gid | VARCHAR(255) | NOT NULL |
| event_type | VARCHAR(100) | RELATIONSHIP_INSTALLED, SUBSCRIPTION_CHARGE_CANCELED, etc. |
| occurred_at | TIMESTAMPTZ | NOT NULL |
| raw_data | JSONB | Full event payload |
| created_at | TIMESTAMPTZ | |

**Constraints:** UNIQUE(app_id, shopify_shop_gid, event_type, occurred_at)
**Indexes:** app_id, shopify_shop_gid, (app_id, shopify_shop_gid), occurred_at

---

## organizations (Migration 000036)

Top-level data-owning entity for multi-user team access. All partner accounts, billing, and API keys are scoped to an organization.

| Column | Type | Notes |
|--------|------|-------|
| id | UUID | PK |
| name | VARCHAR(255) | NOT NULL |
| slug | VARCHAR(100) | UNIQUE, URL-safe |
| plan_tier | VARCHAR(20) | FREE, STARTER, PRO |
| webhook_url | TEXT | Org-level webhook endpoint |
| webhook_secret | VARCHAR(64) | HMAC signing secret |
| sso_provider | VARCHAR(50) | SAML, OIDC (PRO only) |
| sso_config | JSONB | SSO configuration blob |
| created_by | UUID | FK → users(id) |
| created_at | TIMESTAMPTZ | |
| updated_at | TIMESTAMPTZ | |

---

## org_members (Migration 000036)

Users belonging to an organization with role-based access and suspension support.

| Column | Type | Notes |
|--------|------|-------|
| id | UUID | PK |
| org_id | UUID | FK → organizations(id) ON DELETE CASCADE |
| user_id | UUID | FK → users(id) ON DELETE CASCADE |
| role | VARCHAR(20) | OWNER, ADMIN, VIEWER |
| status | VARCHAR(20) | ACTIVE, SUSPENDED |
| notification_prefs | JSONB | Per-member notification preferences |
| invited_by | UUID | FK → users(id) |
| suspended_by | UUID | FK → users(id) |
| suspended_at | TIMESTAMPTZ | |
| joined_at | TIMESTAMPTZ | |

**Constraints:** UNIQUE(org_id, user_id)
**Indexes:** user_id, org_id, (org_id, status)

---

## org_invitations (Migration 000036)

Pending invitations to join an organization. Token-based acceptance.

| Column | Type | Notes |
|--------|------|-------|
| id | UUID | PK |
| org_id | UUID | FK → organizations(id) ON DELETE CASCADE |
| email | VARCHAR(255) | NOT NULL |
| role | VARCHAR(20) | ADMIN, VIEWER |
| invited_by | UUID | FK → users(id) |
| token | VARCHAR(64) | UNIQUE, NOT NULL |
| status | VARCHAR(20) | PENDING, ACCEPTED, EXPIRED, REVOKED |
| expires_at | TIMESTAMPTZ | NOT NULL |
| created_at | TIMESTAMPTZ | |

**Constraints:** UNIQUE(org_id, email, status)

---

## org_audit_log (Migration 000036)

Organization-scoped audit trail for member lifecycle and org actions.

| Column | Type | Notes |
|--------|------|-------|
| id | UUID | PK |
| org_id | UUID | FK → organizations(id) ON DELETE CASCADE |
| actor_id | UUID | FK → users(id) |
| action | VARCHAR(50) | org.created, member.invited, member.suspended, role.changed, etc. |
| target_type | VARCHAR(30) | member, app, invitation, org |
| target_id | UUID | ID of the affected entity |
| metadata | JSONB | Extra context (old_role, new_role, etc.) |
| ip_address | INET | |
| created_at | TIMESTAMPTZ | |

**Indexes:** (org_id, created_at DESC), (actor_id, created_at DESC)

---

## Modified Tables (Migration 000036)

### partner_accounts — added `org_id`
| Column | Type | Notes |
|--------|------|-------|
| org_id | UUID | FK → organizations(id) ON DELETE CASCADE, nullable until backfill |

### billing_subscriptions — added `org_id`
| Column | Type | Notes |
|--------|------|-------|
| org_id | UUID | FK → organizations(id) ON DELETE CASCADE, nullable until backfill |

### api_keys — added `org_id`
| Column | Type | Notes |
|--------|------|-------|
| org_id | UUID | FK → organizations(id) ON DELETE CASCADE, nullable until backfill |

---

## Migration 000039 — `extend_notification_preferences`

Extend notification_preferences with frontend settings fields.

### notification_preferences — new columns
| Column | Type | Default | Notes |
|--------|------|---------|-------|
| email_enabled | BOOLEAN | TRUE | Email delivery for all alert types |
| slack_enabled | BOOLEAN | FALSE | Slack delivery toggle |
| churn_alerts_enabled | BOOLEAN | TRUE | Alert on subscription risk transitions |
| revenue_alerts_enabled | BOOLEAN | TRUE | Daily revenue summary alerts |
| review_alerts_enabled | BOOLEAN | TRUE | New app store review alerts |
| risk_threshold_days | INTEGER | 30 | Alert after N days overdue (7–90) |

---

## Migration 000040 — `add_sync_workspace_to_preferences`

Add sync schedule and workspace settings to user_preferences.

### user_preferences — new columns
| Column | Type | Default | Notes |
|--------|------|---------|-------|
| auto_sync | BOOLEAN | TRUE | Automatically sync partner data |
| sync_frequency | VARCHAR(20) | 'Every 6 hours' | Sync interval |
| workspace_name | VARCHAR(100) | 'My Shopify Apps' | Display name for workspace |
| currency | VARCHAR(3) | `''` since migration 000059 (was `'USD'`) | Display-currency preference: `''` = native (as Shopify pays you), else one of `currency.DisplayCurrencies` (USD, INR). 000059 also backfilled every existing `'USD'` to `''` — the old value was indistinguishable from the DEFAULT firing, and nothing had ever consumed the column, so it carried no fact to erase. Legacy EUR/GBP/CAD/AUD values are left in place and normalised where they are READ |
| timezone | VARCHAR(50) | 'America/New_York' | Schedule-based features TZ |

---

## Migration 000047 — `create_app_mobile_links`

### app_mobile_links — new table
Per-app public mobile store identifiers, so LedgerGuard can pull the developer's iOS/Android app **ratings + reviews** from the PUBLIC store endpoints (no credentials). Downloads / revenue / crashes are private and intentionally out of scope.

| Column | Type | Default | Notes |
|--------|------|---------|-------|
| app_id | UUID | — | PK, FK → apps(id) ON DELETE CASCADE |
| ios_app_id | VARCHAR(32) | '' | Apple numeric app id (e.g. `310633997`) |
| play_package | VARCHAR(255) | '' | Android package (e.g. `com.whatsapp`) |
| updated_at | TIMESTAMPTZ | NOW() | |

Set via `PUT /api/v1/apps/{appID}/mobile/links`; read (on-demand fetch) via `GET /api/v1/apps/{appID}/mobile/reviews`.

## Migration 000050 — `apps.is_demo`, and the FK `api_subscription_status` never had (2026-12-21)

```sql
ALTER TABLE apps ADD COLUMN IF NOT EXISTS is_demo BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE api_subscription_status DROP CONSTRAINT IF EXISTS api_subscription_status_app_id_fkey;
ALTER TABLE api_subscription_status ADD CONSTRAINT api_subscription_status_app_id_fkey
    FOREIGN KEY (app_id) REFERENCES apps(id) ON DELETE CASCADE;
```

**`apps.is_demo`** marks a seeded sample app (ADR-055). Its children are real rows derived by
the production ledger rebuild, so the flag exists only for **exclusion** — from cross-app
aggregates, the plan's app limit, onboarding's "has apps" test, the public Revenue API and
both schedulers. No index: `idx_apps_partner_account_id` already covers every query that
reads it, and nothing filters on `is_demo` alone.

**The foreign key** is the second half, and the more important one.
`api_subscription_status.app_id` has been a bare `UUID NOT NULL` since migration 000013
created the table, so **deleting an app never removed its rows from this read model** — and
it is the table the *public* Revenue API serves from. Disabling demo mode deletes the demo
app, so without the FK its sample stores would have gone on being returned to API consumers
after the developer switched demo mode off. `DemoService.Disable` also clears them
explicitly, but the admin reset and org teardown share the same orphan class, so the
constraint is the real fix.

Cheap to add **only while the database is empty** (the host was lost in 2026-09 and has not
been rebuilt). Against populated data this needs a `DELETE FROM api_subscription_status WHERE
app_id NOT IN (SELECT id FROM apps)` first, or the `ALTER` fails.

`DROP CONSTRAINT IF EXISTS` first because `ADD CONSTRAINT` has no `IF NOT EXISTS` form: a
migration interrupted after the constraint is built leaves version 50 dirty and the retry
fails with "already exists". Migrations 45, 48 and 49 guard the same way.

**Not yet run against a database**, as with every migration since 000045.

## Migration 000052 — `api_usage_status.app_id` (2026-12-24)

Adds `app_id UUID NOT NULL` to `api_usage_status` and moves its unique index from
`(shopify_gid)` to `(app_id, shopify_gid)`.

**Why.** The table had **no `app_id` column at all**, and its upsert conflicted on `shopify_gid`
over a globally unique index. When the same Shopify usage-record GID appears under two
LedgerGuard apps, one app's read-model rebuild silently overwrote the other's row — in the read
model the **public Revenue API** serves, so the loss surfaces in a paying consumer's
reconciliation. Same defect as ADR-048 (subscriptions) and migration 48 (transactions); it was
left open because fixing it needs a schema change (F70).

**Backfill.** `app_id` is derived from `subscriptions.app_id` via the existing `subscription_id`.
Rows whose subscription no longer exists are **deleted**: `NOT NULL` is required because Postgres
treats NULLs as distinct in a unique index, so `(NULL, gid)` rows would never conflict and the
overwrite bug would survive for exactly the rows that could not be placed. Deleting is safe —
this is a CQRS read model, and `ReadModelBuilder.RebuildForApp` repopulates it from the ledger.

**Down.** Restores the global unique index, which **can fail** if two apps have since stored the
same usage GID. That failure is correct: it is the state 000052 exists to permit.

**Not changed: `partner_accounts.partner_id` is still not unique** (F84). Whether one Shopify
Partner org may be connected by two LedgerGuard users is a product question; `FindByPartnerID`
is now deterministic instead. See `future.md`.

---

## fx_rates (Migration 000058, 2026-12-25)

Daily ECB reference rates, fetched from [Frankfurter](https://frankfurter.dev). The only
source of truth for every `?display_currency=` conversion (ADR-067).

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| base | VARCHAR(3) | NOT NULL, PK | Currency held |
| quote | VARCHAR(3) | NOT NULL, PK | Currency displayed |
| rate_date | DATE | NOT NULL, PK | The date this rate is **for** |
| rate | NUMERIC(20,10) | NOT NULL, CHECK (rate > 0) | `1 base = rate quote` |
| source | TEXT | NOT NULL | Provenance, e.g. `frankfurter/ecb` |
| observed_at | TIMESTAMPTZ | NOT NULL DEFAULT NOW(), PK | When **we** fetched it |

`CREATE INDEX idx_fx_rates_lookup ON fx_rates (base, quote, rate_date DESC, observed_at DESC)`
— the shape of the only query made: *the newest rate for this pair on or before this date*.

### APPEND-ONLY — never `UPDATE` a row

This is the load-bearing property, not a style preference. A conversion done last month must
still be explainable by the rate that existed **then**, so a corrected rate is a **new row with
a later `observed_at`**, which is why `observed_at` is part of the primary key. An `UPDATE`
silently rewrites the history of every figure already shown to a user and every CSV they
exported. `PostgresFXRateRepository.UpsertBatch` inserts with `ON CONFLICT DO NOTHING` for
exactly this reason — it is idempotent, never destructive.

`rate_date` and `observed_at` are separate for the same reason. FX markets close at weekends
and on holidays, so a Saturday charge converts at Friday's `rate_date`; every converted
response carries the `rate_date` it used so a reader can see that rather than infer it.

### Which pairs exist

Derived, not listed: `currency.SyncPairs()` is every
(`SettlementCurrencies` × `DisplayCurrencies`) pair that is not an identity conversion
(`backend/internal/domain/currency/pairs.go`). `FXRateScheduler` walks that set every 6 hours,
reads `MAX(rate_date)` per pair as a watermark and fetches only the gap, so the backfill and
the daily job are the same code path. First sync for a pair starts at a fixed floor of
**2024-01-01**.

Two hand-written lists — the scheduler's pairs and the product's display currencies — had
already drifted before this was derived: `USD/EUR` was fetched forever and read by nothing,
while `EUR→USD` was never fetched at all, so a EUR-settled partner choosing USD got a permanent
503. `Converter` does a direct pair lookup with **no inversion**, so an unsynced direction is
simply absent.

### Staleness

`currency.maxRateStaleness = 10 days`. A lookup that finds only a rate older than that returns
`ErrRateTooStale` and the handler answers **503**, never a figure converted at a stale rate and
never native figures relabelled with the requested currency. Ten days covers a long weekend
plus a holiday run plus a few days of scheduler outage; beyond that the rate is no longer a
reasonable statement about today.

### Retention

Nothing deletes from this table. It is small (one row per pair per trading day — a few hundred
rows a year) and it is the audit trail for every conversion ever shown, which
`daily_metrics_snapshot` explicitly is not.

## scheduler_runs (Migration 000060, 2026-12-25)

A durable watermark for one-run-per-day background schedulers, starting with
`DailyCatchupScheduler` (multi-instance phase 1, Task 7).

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| name | TEXT | NOT NULL, PK | The scheduler's identity, e.g. `"daily_catchup"` |
| last_run_date | DATE | NOT NULL | The last calendar date (UTC) this scheduler completed a run for |
| updated_at | TIMESTAMPTZ | NOT NULL DEFAULT now() | When that row last advanced |

`PRIMARY KEY (name)`, not `(name, date)` — one row per scheduler, because the operation is
"advance the watermark," not "record every run that ever happened."

### `ClaimRun` is the only write

```sql
INSERT INTO scheduler_runs (name, last_run_date) VALUES ($1, $2)
ON CONFLICT (name) DO UPDATE SET last_run_date = $2, updated_at = now()
WHERE scheduler_runs.last_run_date < $2
```

`claimed := RowsAffected() == 1`. The `WHERE` on the `DO UPDATE` is the entire mechanism: it
turns the upsert into a claim that exactly one caller can win per `(name, date)`, which is what
makes this safe under concurrent ticks within one instance **and** across multiple instances —
the theme of this phase of work. Without it every caller's statement succeeds and every caller
is told it claimed the run.

### Why this replaced an in-memory field

`DailyCatchupScheduler` used to track `lastRunDate` as a plain struct field and gate ticks with
`now.Hour() != targetHour`. Two consequences: (1) a process down across the **whole** of the
target hour skipped that night with no catch-up at all — a restart lost `lastRunDate`, but the
equality check meant no later tick that day would ever retry either; (2) `lastRunDate` was set
**before** the per-app loop ran, so a crash partway through, or one app's
`DuplicateActiveJobError`, could leave the day marked done with apps never actually attempted.
The watermark fixes (1) by surviving a restart, and the scheduler now claims **after** the
per-app loop completes rather than before it, fixing (2). `targetHour` survives only as the
earliest hour a run is attempted, not a one-shot window.

## processed_webhooks (Migration 000061, 2026-12-25)

Dedupe table for inbound webhook deliveries, starting with Razorpay (multi-instance phase 1,
Task 9). Razorpay delivers at-least-once, and without this a duplicate delivery of
`subscription.activated`/`.charged`/`.cancelled`/`.completed` ran `updateUserPlanTier` twice —
harmless when idempotent, but the write underneath it was a `FindByID`-then-`Update` race (see
below), and nothing recorded that a duplicate had even arrived.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| provider | TEXT | NOT NULL, PK (with delivery_id) | `"razorpay"` today; the table and `ClaimDelivery` are provider-generic |
| delivery_id | TEXT | NOT NULL, PK (with provider) | The provider's own id for this delivery (`X-Razorpay-Event-Id`) |
| processed_at | TIMESTAMPTZ | NOT NULL DEFAULT now() | When this delivery was claimed |

`PRIMARY KEY (provider, delivery_id)`; `idx_processed_webhooks_processed_at` exists only for the
retention pruner's `DELETE ... WHERE processed_at < $1`, not for reads.

### `ClaimDelivery` is the only write

```sql
INSERT INTO processed_webhooks (provider, delivery_id)
VALUES ($1, $2)
ON CONFLICT (provider, delivery_id) DO NOTHING
```

`claimed := RowsAffected() == 1`. One statement, so two concurrent deliveries of the same
webhook race on the database's own unique-constraint enforcement rather than on a
read-then-write window this process would otherwise own. `BillingHandler.HandleWebhook` calls
this BEFORE `BillingService.HandleWebhookEvent`, and an absent `X-Razorpay-Event-Id` fails
closed — logged at Error, not processed, still HTTP 200 (Razorpay must not retry something
refused on purpose).

### Retention

Has a pruner (`DeleteOlderThan`, same signature as `audit_log_repository.go`), registered as a
`NamedAuditPruner` in `main.go` even though the table has no "audit" in its name — the existing
`TestEveryAuditTableHasARegisteredPruner` discovers subjects by matching `\w*audit\w*` in
`CREATE TABLE` statements and is structurally blind to this one. The guard itself is Task 11's
fix; this task only registers the pruner.

### Why `UpdatePlanTier` is a single targeted `UPDATE`, not `FindByID`-then-`Update`

`BillingService.updateUserPlanTier` used to read the user, mutate `PlanTier` in memory, and
write the whole row back through `UserRepository.Update` — which also rewrites `email`, `role`
and `onboarding_completed_at`. Two deliveries for the same user processed close together raced
across all four columns, last `Update()` wins, including the three columns neither delivery
meant to touch. `UpdatePlanTier` does the read of the previous value and the write in ONE SQL
statement instead:

```sql
UPDATE users AS u
SET plan_tier = $2
FROM (SELECT plan_tier FROM users WHERE id = $1) AS prev
WHERE u.id = $1
RETURNING prev.plan_tier
```

— so there is no network round trip between "read the current tier" and "write the new one" for
a second delivery to land inside, and the column list is exactly one. The returned `prev.plan_tier`
is used only to populate `AuditActionBillingPlanChanged`'s `old_tier`/`new_tier` details (actor
nil — Razorpay is not a person; details never include the webhook body).

## sent_notifications (Migration 000062, 2026-12-26)

Dedupe table for scheduled per-user notifications, starting with daily summaries
(multi-instance phase 2, Task 5). `NotificationScheduler.checkAndSend` gated resends with a
single in-memory `lastCheckedHour`, initialised to `-1` and true only for the process that set
it. A redeploy mid-hour — instance A sends the hour's summary to every user, dies, instance B
starts with `lastCheckedHour == -1` — saw the same hour as "not yet checked" and sent every
summary a second time. `lastCheckedHour` was also assigned BEFORE the send loop ran, so a crash
partway through left no record of how far the batch got.

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| user_id | UUID | NOT NULL, PK (with the rest) | The recipient |
| app_id | UUID | NOT NULL, PK (with the rest) | Which app's summary — a user can have several |
| sent_date | DATE | NOT NULL, PK (with the rest) | The UTC calendar date the send belongs to |
| hour | INTEGER | NOT NULL, PK (with the rest) | The UTC hour — hour-grained, not day-grained, because `RunForHour(hour)` is the scheduler's own unit of work, same grain the old `lastCheckedHour` tried (and failed) to track |
| kind | TEXT | NOT NULL, PK (with the rest) | `"daily_summary"` today (`DailySummaryKind`); the table is generic across future scheduled notification kinds |
| sent_at | TIMESTAMPTZ | NOT NULL DEFAULT now() | When this claim was inserted |

`PRIMARY KEY (user_id, app_id, sent_date, hour, kind)`; `idx_sent_notifications_sent_at` exists
only for the retention pruner's `DELETE ... WHERE sent_at < $1`, not for reads.

### `ClaimSend` / `ReleaseSend`

```sql
-- ClaimSend
INSERT INTO sent_notifications (user_id, app_id, sent_date, hour, kind)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id, app_id, sent_date, hour, kind) DO NOTHING

-- ReleaseSend
DELETE FROM sent_notifications
WHERE user_id = $1 AND app_id = $2 AND sent_date = $3 AND hour = $4 AND kind = $5
```

`claimed := RowsAffected() == 1`, same shape as `processed_webhooks.ClaimDelivery`: one
statement, so two instances racing to send the same hour's summary resolve on the database's
own unique-constraint enforcement rather than on a read-then-write window either process would
otherwise own.

`NotificationService.SendDailySummary` claims BEFORE sending (insert-first), not after:
insert-after-send would let two instances both successfully deliver before either claims,
deduping nothing. The cost of insert-first is that a send which then fails completely would
hold the claim forever, silently losing that hour's summary with no record it never went out —
`ReleaseSend` is the escape hatch, called only when NEITHER Slack NOR any push actually
succeeded (ambiguous partial failures deliberately do NOT release, to avoid duplicating the
channel that did go out). `?force=true` on `POST /admin/notifications/daily-summary` bypasses
the claim entirely — that endpoint exists specifically to re-send deliberately, and the audit
record's `details.force` is what distinguishes that from a routine, deduped trigger.

### Retention

Has a pruner (`DeleteOlderThan`, same signature as `processed_webhooks_repository.go`'s),
registered as a `NamedAuditPruner{Name: "sent_notifications"}` in `main.go`.

## webhook_deliveries (Migration 000064, 2026-12-31 part 1; list endpoint + Razorpay/body-read-failure recording, 2027-01-01 part 2)

Storage for the Webhooks page, one row per inbound webhook, success or failure, across
every provider. Serves `GET /api/v1/apps/{appID}/webhook-deliveries`
(`WebhookDeliveryListHandler`), auth + ownership-checked exactly like the other
app-scoped report routes (`resolveAppFromRequest`).

| Column | Type | Constraints | Description |
|--------|------|-------------|-------------|
| id | UUID | PK | |
| app_id | UUID | NULL, REFERENCES apps(id) ON DELETE SET NULL | NULL for an unverified Shopify delivery (webhook token did not resolve) or any Razorpay billing event (not scoped to a Shopify app at all) — never the zero UUID |
| provider | TEXT | NOT NULL | `"shopify"` or `"razorpay"`. Passed in by each handler (webhook.go, billing.go) via the shared `recordWebhookDelivery` helper — never hardcoded in that helper itself |
| topic | TEXT | NOT NULL | Shopify's webhook topic, the Razorpay `event` field, or the literal `"unknown"` when a request's body could not even be read (see below) |
| status | TEXT | NOT NULL, CHECK IN ('success','failed') | |
| http_status | INTEGER | NOT NULL | |
| store_domain | TEXT | NULL | |
| received_at | TIMESTAMPTZ | NOT NULL DEFAULT now() | |
| error_message | TEXT | NULL | `pkg/redact.Error(err.Error())` — never the raw error |
| payload_summary | TEXT | NOT NULL | `topic=... bytes=...` (derived) — never the raw body or a header |
| created_at | TIMESTAMPTZ | NOT NULL DEFAULT now() | |

Indexes: `(app_id, received_at DESC)` for the list endpoint's read pattern; `(received_at)`
for the retention pruner's `DELETE ... WHERE received_at < $1`.

### Tenancy

`FindByAppID(ctx, appID, filter)` refuses `uuid.Nil` before querying and its `WHERE
app_id = $1` plain equality can never match a `NULL` row — two independent guarantees
that an unattributed delivery can never be served through the app-scoped endpoint.
Pinned end-to-end by `TestListDeliveries_NilAppDeliveryNeverReturned` (handler package)
and `TestFindByAppIDRefusesNilAppID`/`TestFindByAppIDFiltersByExactAppID`
(persistence package, text-shape — this repository has no DB test harness).

### Filtering and the list endpoint's headline figures

`WebhookDeliveryFilter` (From/To/Status/Provider) narrows `FindByAppID` with plain `AND`
predicates — never `OR`, so a filter can never loosen the `app_id` match. The handler
fetches every delivery matching the filter (no DB-side limit), computes
`totalInRange`/`failedInRange`/`successRate` over that FULL set, and only then pages the
JSON rows (`?limit&offset`) — same shape as `ChurnHandler`/`RevenueAtRiskHandler`, so the
headline figures can never drift from whichever page a client happens to be viewing.

### Razorpay and body-read-failure recording (part 2)

Part 1 wired in only the five `webhook.go` (Shopify) handlers and hardcoded
`provider = "shopify"` directly in the recording path. Part 2:
- Extracted that path into a provider-agnostic `recordWebhookDelivery` helper
  (`webhook.go`), shared by `WebhookHandler` and `BillingHandler` (`billing.go`), so
  `BillingHandler.HandleWebhook` (`/webhooks/razorpay`) now records every Razorpay
  delivery — success, invalid signature, missing delivery id, claim error, processing
  failure — with `provider = "razorpay"` and `topic` parsed from the event body's
  `event` field (best-effort; the signature check only gates whether the event is
  PROCESSED, not whether it is worth a row).
- A request whose body cannot even be read (`io.ReadAll` fails, before any topic or
  event is reached) is now recorded too, on both providers, with the explicit
  `unknownWebhookTopic = "unknown"` marker rather than a handler's own topic constant
  or an invented event name.

### Retention

Registered as a `NamedAuditPruner{Name: "webhook_deliveries"}` in `main.go`, sharing the
process-wide `AUDIT_RETENTION_DAYS` config value every other pruner uses (`cfg.Audit.
RetentionDays`, default `0` = keep forever — see `config.go`'s doc comment and
`TestLoad_AuditRetentionDays`). `DeleteOlderThan` deletes `WHERE received_at < $1`;
covered by `TestEveryTableIsEitherPrunedOrExemptWithAReason`.
