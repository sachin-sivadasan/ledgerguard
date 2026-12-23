-- F92 / ADR-062: daily_metrics_snapshot is a derived cache, not an audit trail.
--
-- Migration 000006 created it with the comments "immutable audit trail" and
-- "never deleted". Neither was ever true of the code: BackfillHistoricalSnapshots
-- replays the entire series from transactions on every sync and overwrites every
-- row, ResetAppData deletes the rows by app_id, and app_id's ON DELETE CASCADE
-- deletes them again. The claim had spread from here into CLAUDE.md §9, the entity
-- doc comment, and the disaster-recovery plan, which listed the history as an
-- accepted PERMANENT loss -- so the recovery plan was mourning a table that a
-- re-sync rebuilds.
--
-- Comment-only. Nothing about the table's shape or data changes.
COMMENT ON TABLE daily_metrics_snapshot IS
    'Daily KPI snapshots. DERIVED, not an audit trail: the whole series is replayed from transactions on every sync (BackfillHistoricalSnapshots) and overwritten via ON CONFLICT (app_id, date). Safe to lose -- a re-sync rebuilds it. One exception: today''s row is rewritten from status-reconciled subscriptions (RefreshTodaySnapshot) and the next sync''s replay reverts it to charge-recency-only, so history carries the timing-derived risk, not the status-corrected one. See ADR-062.';
