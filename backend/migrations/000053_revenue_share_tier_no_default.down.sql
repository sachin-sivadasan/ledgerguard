-- Restores migration 000017's unreachable default. See the .up.sql: nothing
-- reads it, because every INSERT binds the column explicitly.
ALTER TABLE apps ALTER COLUMN revenue_share_tier SET DEFAULT 'DEFAULT_20';

COMMENT ON COLUMN apps.revenue_share_tier IS 'Shopify revenue share tier: DEFAULT_20, SMALL_DEV_0, SMALL_DEV_15, LARGE_DEV_15';
