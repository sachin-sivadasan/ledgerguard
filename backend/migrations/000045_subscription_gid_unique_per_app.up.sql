-- shopify_gid was GLOBALLY unique on both the subscriptions write model and the
-- api_subscription_status read model. But the same AppSubscription GID can appear under
-- more than one app_id (e.g. two LedgerGuard app records pointing at the same Partner app,
-- or overlapping org apps). The global constraint let one app's ledger rebuild silently
-- clobber another app's row: Upsert ... ON CONFLICT (shopify_gid) DO UPDATE (no app_id in
-- the target/SET) updated the OTHER app's row instead of inserting, with NO error — so a
-- "completed" sync could drop hundreds of real subscriptions. Scope uniqueness per app so
-- each app owns its rows independently.

-- Retry-safety: ADD CONSTRAINT has no IF NOT EXISTS form, so a run interrupted
-- after the ADD leaves this version dirty and the retry fails with "already
-- exists" — the state §12 of docs/GCP_SETUP_LOG.md exists to clean up by hand.
-- Dropping the constraint this migration ADDS (not only the legacy one it
-- replaces) is half of what this file needs; the CREATE UNIQUE INDEX IF NOT EXISTS below needs its own
-- IF NOT EXISTS, and did not have one until F129. Migration 49's comment claimed 45
-- and 48 already guarded this way; they did not, because each drops a
-- differently named legacy constraint and adds a new one (F128).
ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS subscriptions_app_id_shopify_gid_key;
ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS subscriptions_shopify_gid_key;
ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_app_id_shopify_gid_key UNIQUE (app_id, shopify_gid);

DROP INDEX IF EXISTS idx_api_sub_status_gid;
-- IF NOT EXISTS, for the same reason as the constraint above: an interrupt after
-- this line leaves version 45 dirty and the retry fails with
-- relation "idx_api_sub_status_app_gid" already exists. The DROP on the line above
-- names the OLD index, so it does not cover this one -- which is why the comment at
-- the top of this file claimed whole-file idempotence before it was true (F129).
CREATE UNIQUE INDEX IF NOT EXISTS idx_api_sub_status_app_gid ON api_subscription_status (app_id, shopify_gid);
