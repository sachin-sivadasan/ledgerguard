-- Restores migration 000006's comment. See the .up.sql: the restored text is
-- inaccurate -- four code paths delete or overwrite this table -- and this down
-- migration exists only so the pair is reversible.
COMMENT ON TABLE daily_metrics_snapshot IS 'Daily KPI snapshots - immutable audit trail for trends and reconciliation';
