-- daily_metrics_snapshot stored ten *_cents columns and no currency, so the
-- amount and its unit lived in different places: the Flutter dashboard
-- hardcoded a '$', and the MRR report re-attached a unit by scanning the
-- subscriptions for the first non-empty one.
--
-- A number with no unit cannot be converted, compared, or safely displayed.
-- This is the prerequisite for the currency-display work.
--
-- Deliberately ONE row per (app_id, date) still. Buckets per currency would
-- mean re-keying to (app_id, date, currency), which silently changes what
-- FindLatestByAppID / FindByAppIDAndDate / FindByAppIDRange mean for 26 call
-- sites with no compiler error anywhere. If per-currency buckets become
-- necessary, the preferred shape is a child table whose parent stops carrying
-- totals -- NOT a second place the same total lives.
ALTER TABLE daily_metrics_snapshot
    ADD COLUMN IF NOT EXISTS currency VARCHAR(3) NOT NULL DEFAULT '';

COMMENT ON COLUMN daily_metrics_snapshot.currency IS
    'Currency the *_cents figures are denominated in. Empty when unknown: existing rows predate this column and nothing can recover what they were. Never defaulted to USD - USD is a real currency, so using it for "unknown" makes the two indistinguishable (see parseAmounts, migration 000056).';

-- Existing rows keep ''. They were written before anything recorded a currency,
-- so any value put here would be a guess, and the whole point of this work is
-- to stop guessing units. They are re-derived on the next sync anyway: the
-- snapshot is a derived cache replayed from transactions (ADR-062), which is
-- what makes an honest empty value safe here.
