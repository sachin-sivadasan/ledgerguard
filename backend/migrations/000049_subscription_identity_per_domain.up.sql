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
-- UNIQUE (app_id, shopify_gid) from migration 000045 is DROPPED, and that is deliberate.
-- Migration 45 created it to BE the upsert's conflict target (ADR-048). Now that the
-- conflict target is the domain, a GID conflict is no longer handled by the upsert — it
-- raises unique_violation and aborts the WHOLE ReplaceForApp transaction, and since the
-- rebuild is deterministic it aborts again on every later sync, freezing the app's
-- subscriptions at the last good state until someone edits the database by hand.
--
-- That is reachable: the transactions upsert does not update myshopify_domain, so if a
-- shop is renamed its stored rows keep the old domain while new ones carry the new one,
-- the rebuild groups that one store under two domains, and with no plan change both
-- groups carry the same chargeId. Two rows, same GID, fatal. (The transactions upsert is
-- fixed in the same change so a rename converges, but the constraint must go regardless:
-- one app holding a GID on two rows is now harmless, while the abort is not.)
--
-- api_subscription_status keeps its own (app_id, shopify_gid) unique index — it is a read
-- model keyed by GID and is unaffected.
--
-- No dedupe pass, and that is safe ONLY because this database is empty (the host was lost
-- in 2026-09 and has not been rebuilt). Against populated data this migration must be
-- preceded by a merge of duplicate (app_id, myshopify_domain) rows, re-pointing their
-- subscription_events before deleting the losers.

-- DROP IF EXISTS first: ALTER TABLE ... ADD CONSTRAINT has no IF NOT EXISTS form, so a
-- migration interrupted after the index is built leaves version 49 dirty and the retry
-- fails with "already exists". Migrations 45 and 48 guard the same way.
ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS subscriptions_app_id_domain_key;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_app_id_domain_key UNIQUE (app_id, myshopify_domain);

ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS subscriptions_app_id_shopify_gid_key;
