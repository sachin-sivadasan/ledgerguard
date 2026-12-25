ALTER TABLE user_preferences ALTER COLUMN currency SET DEFAULT 'USD';

-- The backfill is deliberately NOT reversed: there is no way to tell which
-- now-'' rows were genuinely "never set" (the only thing this migration's
-- up side claims) from a user who re-saves a native choice after this
-- migration runs. Re-running up again would be a no-op for either case.
