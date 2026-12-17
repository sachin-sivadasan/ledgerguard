-- Revert to global uniqueness. NOTE: fails if the same shopify_gid now exists under
-- more than one app_id (which this migration was created to allow) — dedupe first.
ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_app_id_shopify_gid_key;
ALTER TABLE transactions ADD CONSTRAINT transactions_shopify_gid_key UNIQUE (shopify_gid);
