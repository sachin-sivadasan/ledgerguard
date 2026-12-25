-- Exchange rates, synced daily from Frankfurter (ECB daily reference rates).
-- ADR-067.
--
-- APPEND-ONLY. Nothing ever UPDATEs a row. A corrected rate is a new row with a
-- later observed_at, so a conversion done last month can still be explained by
-- the rate that existed then.
--
-- rate_date and observed_at are separate on purpose:
--   rate_date   - the date this rate is FOR
--   observed_at - when WE fetched it
-- FX markets close at weekends and on holidays, so a Saturday charge converts
-- at Friday's rate_date. A reader must be able to SEE that rather than infer
-- it, which is why every converted figure carries the rate_date it used.
CREATE TABLE IF NOT EXISTS fx_rates (
    base        VARCHAR(3)     NOT NULL,
    quote       VARCHAR(3)     NOT NULL,
    rate_date   DATE           NOT NULL,
    rate        NUMERIC(20,10) NOT NULL CHECK (rate > 0),
    source      TEXT           NOT NULL,
    observed_at TIMESTAMPTZ    NOT NULL DEFAULT NOW(),
    PRIMARY KEY (base, quote, rate_date, observed_at)
);

-- The lookup every conversion makes: "the newest rate for this pair on or
-- before this date". DESC on both so the planner walks straight to it.
CREATE INDEX IF NOT EXISTS idx_fx_rates_lookup
    ON fx_rates (base, quote, rate_date DESC, observed_at DESC);

COMMENT ON TABLE fx_rates IS
    'Append-only FX rates from ECB via Frankfurter. Never UPDATE: a correction is a new row with a later observed_at. See ADR-067.';
COMMENT ON COLUMN fx_rates.rate_date IS
    'The date this rate is FOR. Weekends and holidays have no row at all - conversion uses the last trading day on or before the target date and reports which.';
COMMENT ON COLUMN fx_rates.observed_at IS
    'When we fetched it. Part of the key so a corrected rate is an additional row rather than a rewrite.';
COMMENT ON COLUMN fx_rates.source IS
    'Provenance, e.g. frankfurter/ecb. ECB quotes against EUR, so a USD->INR rate is a derived cross-rate, not a quoted one.';
