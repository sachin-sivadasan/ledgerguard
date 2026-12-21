-- A demo app is an ordinary apps row.
--
-- Demo mode previously meant four code paths that INVENTED numbers at read time:
-- two on the server (writeMockPeriodMetrics, and GetAggregateMetrics' zero-count
-- branch — F14, F15) and two in the Flutter client (F17, F18). Invented numbers
-- cannot be reconciled, cannot be drilled into, and — since none of the four was
-- gated on anything — were served to paying customers as fact.
--
-- The replacement is data, not code: one apps row flagged is_demo, holding real
-- subscriptions, transactions and daily_metrics_snapshot rows produced by the
-- PRODUCTION ledger rebuild from a fixture of transactions. Every read path then
-- queries it normally, so the demo app cannot disagree with itself.
--
-- The flag's job is exclusion, not presentation. Eleven call sites enumerate a
-- developer's apps; the demo app must be absent from the plan's app limit, from
-- cross-app aggregates, from onboarding's "has apps" test, from the public
-- Revenue API, and from both schedulers — and present in the app switcher.
--
-- No partial index: idx_apps_partner_account_id already covers every query that
-- reads this column, and nothing filters on is_demo alone.
ALTER TABLE apps ADD COLUMN IF NOT EXISTS is_demo BOOLEAN NOT NULL DEFAULT FALSE;

-- api_subscription_status.app_id has been a UUID NOT NULL with no foreign key
-- since migration 000013 created it, so deleting an app has never removed its
-- rows from this read model. That matters now because disabling demo mode
-- deletes the demo app: without the FK, its rows survive in the table the PUBLIC
-- Revenue API reads from (subscription_status_service.go, usage_status_service.go),
-- and keep being served after the developer switched demo mode off. DemoService
-- deletes them explicitly as well, but every other app deletion path — the admin
-- reset, an org teardown — has the same orphan class, so the constraint is the
-- real fix and the explicit delete is belt-and-braces.
--
-- Cheap to add now and only now: the database is empty (the host was lost in
-- 2026-09 and has not been rebuilt), so there are no pre-existing orphans to
-- clean up first. Against populated data this needs a DELETE of rows whose
-- app_id has no apps row, before the ALTER.
--
-- DROP IF EXISTS first: ADD CONSTRAINT has no IF NOT EXISTS form, so a migration
-- interrupted after the constraint is built leaves version 50 dirty and the retry
-- fails with "already exists". Migrations 45, 48 and 49 guard the same way.
ALTER TABLE api_subscription_status DROP CONSTRAINT IF EXISTS api_subscription_status_app_id_fkey;
ALTER TABLE api_subscription_status ADD CONSTRAINT api_subscription_status_app_id_fkey
    FOREIGN KEY (app_id) REFERENCES apps(id) ON DELETE CASCADE;
