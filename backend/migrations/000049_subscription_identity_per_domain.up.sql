-- A subscription's identity is its SHOP DOMAIN, not its Shopify subscription GID.
--
-- The ledger rebuild deletes an app's subscriptions and re-creates them with fresh
-- UUIDs every sync. subscription_events.subscription_id is REFERENCES subscriptions(id)
-- ON DELETE CASCADE (migration 000023), so every sync destroyed the lifecycle history —
-- the only record of WHEN a subscription changed (finding F3).
--
-- The obvious fix, keying the row on (app_id, shopify_gid) so a rebuild updates instead
-- of replacing, does not work: Transaction.SubscriptionGID comes from node.ChargeID, the
-- Shopify AppSubscription GID, and Shopify mints a NEW one on every plan change. Keying
-- on it would delete a live store's row on every upgrade — the same destruction under a
-- different name, hitting exactly the stores whose history matters most.
--
-- The rebuild already groups transactions by myshopify_domain, so the domain IS the
-- identity it computes. This makes the database agree with it. See ADR-054.
--
-- UNIQUE (app_id, shopify_gid) from migration 000045 is KEPT: it still prevents one app
-- holding the same GID on two rows.
--
-- No dedupe pass, and that is safe ONLY because this database is empty (the host was lost
-- in 2026-09 and has not been rebuilt). Against populated data this migration must be
-- preceded by a merge of duplicate (app_id, myshopify_domain) rows, re-pointing their
-- subscription_events before deleting the losers.

ALTER TABLE subscriptions
    ADD CONSTRAINT subscriptions_app_id_domain_key UNIQUE (app_id, myshopify_domain);
