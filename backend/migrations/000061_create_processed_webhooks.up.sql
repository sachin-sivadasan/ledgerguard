CREATE TABLE IF NOT EXISTS processed_webhooks (
    provider     TEXT        NOT NULL,
    delivery_id  TEXT        NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, delivery_id)
);

-- Not for reads: ClaimDelivery is always a point lookup on the primary key.
-- This is for the retention pruner's DELETE ... WHERE processed_at < $1.
CREATE INDEX IF NOT EXISTS idx_processed_webhooks_processed_at ON processed_webhooks (processed_at);
