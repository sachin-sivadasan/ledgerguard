-- Dedupe table for scheduled user notifications (daily summaries, and any
-- future per-user/per-hour notification "kind"). Hour-grained, not
-- day-grained: NotificationScheduler runs RunForHour(hour), and its
-- in-memory lastCheckedHour was the per-process, restart-unsafe version of
-- exactly this key. Same table serves every kind via the `kind` column
-- rather than one table per notification type.
CREATE TABLE IF NOT EXISTS sent_notifications (
    user_id   UUID        NOT NULL,
    app_id    UUID        NOT NULL,
    sent_date DATE        NOT NULL,
    hour      INTEGER     NOT NULL,
    kind      TEXT        NOT NULL,
    sent_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, app_id, sent_date, hour, kind)
);

-- Not for reads: ClaimSend is always a point lookup on the primary key.
-- This is for the retention pruner's DELETE ... WHERE sent_at < $1.
CREATE INDEX IF NOT EXISTS idx_sent_notifications_sent_at ON sent_notifications (sent_at);
