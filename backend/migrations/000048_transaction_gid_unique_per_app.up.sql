-- Same defect ADR-048 fixed for subscriptions, left open on transactions.
--
-- transactions.shopify_gid was GLOBALLY unique, while the upsert ran
-- ON CONFLICT (shopify_gid) DO UPDATE SET app_id = EXCLUDED.app_id, ... — so when
-- the same Partner transaction GID appears under two app records (two LedgerGuard
-- apps pointing at the same Partner app, or overlapping org apps), one app's ledger
-- rebuild silently REASSIGNS the other app's row to itself instead of inserting.
-- No error; the other app just loses the transaction on its next read.
--
-- Scope uniqueness per app so each app owns its ledger rows independently.
-- Safe to apply as-is: the global constraint guarantees no duplicates exist yet.

-- Retry-safety: ADD CONSTRAINT has no IF NOT EXISTS form, so a run interrupted
-- after the ADD leaves this version dirty and the retry fails with "already
-- exists" — the state §12 of docs/GCP_SETUP_LOG.md exists to clean up by hand.
-- Dropping the constraint this migration ADDS (not only the legacy one it
-- replaces) makes the whole file idempotent. Migration 49's comment claimed 45
-- and 48 already guarded this way; they did not, because each drops a
-- differently named legacy constraint and adds a new one (F128).
ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_app_id_shopify_gid_key;
ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_shopify_gid_key;
ALTER TABLE transactions ADD CONSTRAINT transactions_app_id_shopify_gid_key UNIQUE (app_id, shopify_gid);
