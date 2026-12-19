-- Reverting leaves the rebuild free to hold two rows per domain again, which is what
-- lets it delete and re-create them, which is what destroys subscription_events.
ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS subscriptions_app_id_domain_key;
