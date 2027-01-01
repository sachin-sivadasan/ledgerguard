-- Storage for the Webhooks page, which today computes "0 delivered, 0
-- failed, 0% success rate" from a hardcoded empty list. The failures are the
-- entire point: Shopify retries on non-2xx, and until now a processing
-- failure was only ever a log line, never a row an operator or a tenant
-- could see.
--
-- app_id is NULLABLE on purpose. verifiedAppID() (webhook.go) returns
-- uuid.Nil when WebhookIdentity did not run — that happens on a genuinely
-- unauthenticated delivery. Those deliveries still matter to an operator
-- (they are candidate attacks or misconfigured URLs), so they are recorded,
-- but they must never be attributable to, or returned for, any tenant. A
-- nullable column makes that a property of SQL equality rather than of
-- application code remembering to check: app_id = $1 can never match NULL,
-- so an app-scoped query (`WHERE app_id = $1`) structurally cannot return an
-- unverified row no matter what the caller asks for. The repository layer
-- additionally refuses uuid.Nil as a query argument, so the zero UUID itself
-- can never be used to go looking for these rows either — belt and
-- suspenders, because a literal zero-UUID row would otherwise be a possible
-- (if never-intended) equality match.
--
-- ON DELETE SET NULL rather than CASCADE: if an app is deleted, its past
-- deliveries do not vanish (an operator auditing delivery failures should
-- still see them), they just become unattributed — the same state an
-- unverified delivery is already in, and already excluded from app-scoped
-- reads for the same reason.
--
-- payload_summary is a short DERIVED string (topic + byte count; see
-- webhook.go's summarizePayload), never the raw body and never a header.
-- Webhook bodies carry shop domains and, for some providers, tokens in the
-- body or in HMAC/signature headers — this table is read by both an
-- operator and (in part 2) a tenant, so it gets the same treatment
-- pkg/redact already gives stored error strings: error_message is passed
-- through redact.Error before it is stored here, reusing that precedent
-- rather than writing a second redactor.
--
-- Retention mirrors processed_webhooks (migration 000061): no audit-log
-- naming, so the table-name-based pruner-discovery guard will not find it on
-- its own, and it is registered by hand as a NamedAuditPruner in main.go,
-- wired to this table's DeleteOlderThan. The index on received_at exists for
-- that pruner's DELETE ... WHERE received_at < $1, same role as
-- idx_processed_webhooks_processed_at.
--
-- idx_webhook_deliveries_app_received is for part 2's read pattern: list by
-- app, newest first. (app_id, received_at DESC) rather than two separate
-- indexes, because every real read is scoped to one app already.
CREATE TABLE IF NOT EXISTS webhook_deliveries (
    id              UUID        PRIMARY KEY,
    app_id          UUID        NULL REFERENCES apps(id) ON DELETE SET NULL,
    provider        TEXT        NOT NULL,
    topic           TEXT        NOT NULL,
    status          TEXT        NOT NULL CHECK (status IN ('success', 'failed')),
    http_status     INTEGER     NOT NULL,
    store_domain    TEXT        NULL,
    received_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    error_message   TEXT        NULL,
    payload_summary TEXT        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_app_received ON webhook_deliveries (app_id, received_at DESC);
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_received_at ON webhook_deliveries (received_at);
