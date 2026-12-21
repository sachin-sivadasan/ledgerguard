ALTER TABLE api_subscription_status DROP CONSTRAINT IF EXISTS api_subscription_status_app_id_fkey;

-- Dropping the column deletes nothing: demo apps and their children remain as
-- ordinary apps, indistinguishable from real ones and no longer excluded from
-- aggregates. Delete any app whose partner_app_id carries the demo prefix BEFORE
-- migrating down, or the developer's MRR silently gains the fixture's revenue.
ALTER TABLE apps DROP COLUMN IF EXISTS is_demo;
