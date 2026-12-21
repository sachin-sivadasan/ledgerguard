-- Dropping this re-opens F138: recovered catch-up jobs lose their window and
-- re-fetch each app's entire Partner API history, silently and successfully.
ALTER TABLE sync_jobs DROP COLUMN IF EXISTS lookback_days;
