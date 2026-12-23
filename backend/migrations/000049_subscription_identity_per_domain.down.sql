-- Reverting leaves the rebuild free to hold two rows per domain again, which is what lets
-- it delete and re-create them, which is what destroys subscription_events.
--
-- Restoring UNIQUE (app_id, shopify_gid) fails if the rebuild has since produced two rows
-- with the same GID under different domains — which is exactly what migration 49 made
-- survivable. Dedupe first if that happens.
ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS subscriptions_app_id_domain_key;
-- Retry-safe: drop the name this statement adds, not just the one it replaces (F129).
ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS subscriptions_app_id_shopify_gid_key;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_app_id_shopify_gid_key UNIQUE (app_id, shopify_gid);
