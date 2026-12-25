-- Durable watermark for one-run-per-day background schedulers (Task 7).
--
-- DailyCatchupScheduler used an in-memory lastRunDate field plus a
-- now.Hour() != targetHour early return. A process down across the whole
-- of the target hour skipped that night with no catch-up at all, and a
-- restart lost the watermark entirely. One row per scheduler, holding the
-- last date it completed -- PRIMARY KEY (name), not (name, date), because
-- the claim is "advance the watermark", and a one-row-per-scheduler table
-- makes the conditional update trivial (see ClaimRun in
-- scheduler_run_repository.go).
CREATE TABLE IF NOT EXISTS scheduler_runs (
    name          TEXT        NOT NULL,
    last_run_date DATE        NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (name)
);

COMMENT ON TABLE scheduler_runs IS
    'One row per named scheduler: the last date it completed a run. ClaimRun''s conditional UPDATE is what makes advancing this watermark safe across multiple instances -- see ADR for multi-instance phase 1, Task 7.';
COMMENT ON COLUMN scheduler_runs.last_run_date IS
    'The last calendar date (UTC) this scheduler completed a run for. A claim only succeeds when the new date is strictly greater than this.';
