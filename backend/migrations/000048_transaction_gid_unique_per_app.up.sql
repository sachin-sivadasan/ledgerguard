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

ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_shopify_gid_key;
ALTER TABLE transactions ADD CONSTRAINT transactions_app_id_shopify_gid_key UNIQUE (app_id, shopify_gid);
