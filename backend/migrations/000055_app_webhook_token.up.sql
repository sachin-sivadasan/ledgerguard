-- F74: a Shopify webhook carries no app identity, so the URL must.
--
-- X-Shopify-Webhook-Id is a per-delivery UUID and the generic handler reads
-- X-Shopify-API-Version; neither names an app. Both webhook handlers looked an
-- app up by that field and so matched nothing, leaving the install and
-- uninstall paths inert (F80), and appGIDFromWebhook was added to make the gap
-- loud rather than silent.
--
-- The token in the delivery URL is BOTH the identity and the credential: one
-- opaque segment, looked up by SHA-256, like api_keys (migration 000012). This
-- is deliberate in preference to the two alternatives:
--
--   * Shopify's app client secret, used to sign app webhooks, would give
--     authenticity but not identity (you must know the app to pick the secret),
--     and we neither store nor collect it -- it would need a new step in the
--     connect flow.
--   * A custom header would keep the secret out of request logs, but Partner
--     Dashboard webhook configuration is a URL field, so a header is not a
--     channel we can rely on.
--
-- Consequences that are not obvious and are handled elsewhere:
--   * The token appears in the request path, which response_logger.go logs.
--     It is redacted there, and TestWebhookTokenIsNotLogged guards that.
--   * Minting a token is what ENABLES webhooks for an app. A NULL hash means
--     the endpoint cannot resolve the app and refuses, so this column doubles
--     as the per-app switch and no separate flag exists.
--   * Nothing is back-filled. Every app starts with webhooks off, which is the
--     current behaviour, so applying this migration changes nothing by itself.
ALTER TABLE apps ADD COLUMN IF NOT EXISTS webhook_token_hash VARCHAR(64);

-- Unique so a token resolves to at most one app. Partial, because NULL means
-- "no token" and Postgres treats NULLs as distinct in a unique index anyway --
-- stated explicitly so the next reader does not have to recall that.
CREATE UNIQUE INDEX IF NOT EXISTS idx_apps_webhook_token_hash
    ON apps (webhook_token_hash)
    WHERE webhook_token_hash IS NOT NULL;

COMMENT ON COLUMN apps.webhook_token_hash IS
    'SHA-256 of the per-app webhook URL token (F74). The plaintext is shown once at mint time and never stored. NULL = webhooks disabled for this app, which is the default and means the endpoint cannot resolve an app and refuses.';
