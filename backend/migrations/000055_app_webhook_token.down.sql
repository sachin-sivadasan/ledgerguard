-- Dropping this disables webhook ingestion for every app, because the endpoint
-- resolves the app by this column and refuses without it. No data is recoverable:
-- the plaintext tokens were never stored, so every app must be re-minted and every
-- Partner Dashboard URL re-entered by hand.
DROP INDEX IF EXISTS idx_apps_webhook_token_hash;
ALTER TABLE apps DROP COLUMN IF EXISTS webhook_token_hash;
