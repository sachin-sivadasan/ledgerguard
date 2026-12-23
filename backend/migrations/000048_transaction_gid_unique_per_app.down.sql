-- Revert to global uniqueness. NOTE: fails if the same shopify_gid now exists under
-- more than one app_id (which this migration was created to allow) — dedupe first.
ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_app_id_shopify_gid_key;
-- Retry-safe: drop the name this statement adds, not just the one it replaces (F129).
ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_shopify_gid_key;
ALTER TABLE transactions ADD CONSTRAINT transactions_shopify_gid_key UNIQUE (shopify_gid);
