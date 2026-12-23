-- api_usage_status had the same defect ADR-048 fixed for subscriptions and
-- migration 48 fixed for transactions — and worse, because the table has no
-- app_id column at all.
--
-- The upsert ran ON CONFLICT (shopify_gid) over a GLOBALLY unique index, so
-- when the same Shopify usage-record GID appears under two LedgerGuard apps
-- (two apps pointing at the same Partner app, or overlapping org apps), one
-- app's read-model rebuild silently overwrites the other's row. No error; the
-- other app just loses the usage charge on its next read. This is the public
-- Revenue API's read model, so the loss shows up in a paying consumer's
-- reconciliation (F70).
--
-- Retry-safety (F128/F129): every statement below is idempotent, so a run
-- interrupted part-way leaves the version dirty but the retry succeeds.

ALTER TABLE api_usage_status ADD COLUMN IF NOT EXISTS app_id UUID;

-- Backfill from the subscription each row already points at.
UPDATE api_usage_status u
SET app_id = s.app_id
FROM subscriptions s
WHERE u.subscription_id = s.id
  AND u.app_id IS NULL;

-- Any row whose subscription no longer exists cannot be attributed, and a
-- NULL app_id would defeat the unique index below: Postgres treats NULLs as
-- DISTINCT, so (NULL, gid) rows never conflict with each other and the
-- overwrite bug would survive for exactly the rows we could not place.
--
-- Safe to delete: this is a CQRS read model. ReadModelBuilder.RebuildForApp
-- repopulates it from the ledger on the next sync.
DELETE FROM api_usage_status WHERE app_id IS NULL;

ALTER TABLE api_usage_status ALTER COLUMN app_id SET NOT NULL;

-- Scope uniqueness per app, so each app owns its usage rows independently.
DROP INDEX IF EXISTS idx_api_usage_status_gid;
CREATE UNIQUE INDEX IF NOT EXISTS idx_api_usage_status_app_gid
    ON api_usage_status(app_id, shopify_gid);

-- The app-scoped reads the Revenue API does.
CREATE INDEX IF NOT EXISTS idx_api_usage_status_app ON api_usage_status(app_id);

COMMENT ON COLUMN api_usage_status.app_id IS
    'Owning app. Added in 000052 (F70): without it the table was keyed globally on shopify_gid and two apps sharing a usage-record GID overwrote each other.';
