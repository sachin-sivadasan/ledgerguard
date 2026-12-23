-- Reverse of 000052. Retry-safe in both directions (F129): each statement
-- drops the name it is about to create.
DROP INDEX IF EXISTS idx_api_usage_status_app;
DROP INDEX IF EXISTS idx_api_usage_status_app_gid;

-- Back to the global key. This can FAIL if two apps have since stored the same
-- usage GID — which is exactly the state 000052 exists to make possible, so
-- the failure is correct rather than a bug in this file.
CREATE UNIQUE INDEX IF NOT EXISTS idx_api_usage_status_gid ON api_usage_status(shopify_gid);

ALTER TABLE api_usage_status DROP COLUMN IF EXISTS app_id;
