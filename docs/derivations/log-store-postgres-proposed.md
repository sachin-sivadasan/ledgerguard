# Postgres log store (proposed)

Verified against ledgerguard@bbce19b, 2026-12-16.

**This chain derives the log store proposed in ADR-052 — a Postgres table behind an
environment gate — from the point where `docs/derivations/logging-and-log-search.md` stops.
That chain ends with well-structured ECS JSON going to `docker logs` and nothing searching
it.** Read that one first; this is its continuation, not a replacement.

> **⚠ This is a derivation of a PROPOSAL, which is unusual and worth stating plainly.**
> Every `ADD` below is marked **(not built)** because none of it exists. The `file:line`
> citations point at the **real artefacts each step would attach to** — the config struct,
> the logger constructor, the scheduler it copies, the sites that force the redaction — so
> the chain is grounded even though its own pieces are not. A reader must not mistake any
> step for something shipped. On adoption, replace each marker with the real citation.

```
① WANT: an operator can search logs from before the last container restart
        └─ need: the records outlive the process that wrote them
           ⟹ ADD (not built): a logs table, migration 000048
                  (next free number — backend/migrations/ currently ends at 000047)

② WANT: the operator still has logs during the incident where the database is unreachable
        └─ need: a second destination that depends on nothing the first one needs
           ⟹ ADD (not built): keep stdout as a sink ALONGSIDE the DB sink, via
                  zapcore.NewTee in the logger constructor
                  attaches to internal/infrastructure/logging/logging.go:19-40
                  (NewTee appears nowhere in the tree today — verified)
                  ⚠ Non-negotiable, and the reason this is a sink and not a replacement:
                    "the DB is down" is the incident where logs matter most. Degrading to
                    today's behaviour beats losing the log line.

③ WANT: a user's request is never slowed or failed by a log write
        └─ need: the DB write happens off the request path and is allowed to fail
           ⟹ ADD (not built): a bounded async batch writer that DROPS when the buffer is
                  full rather than blocking
                  precedent already in the tree: the revenue-API audit writer drops on a
                  full channel and logs an error
                  internal/revenue_api/infrastructure/persistence/audit_log_repository.go:80-83
                  ⚠ Dropping must itself be logged (to stdout, via ②) or the store
                    silently under-reports exactly when it is busiest.

④ WANT: the operator can switch the store off without a deploy if it hurts the database
        └─ need: sink selection is configuration, not a build-time choice
           ⟹ ADD (not built): LOG_SINK=none|postgres on LogConfig
                  attaches to internal/infrastructure/config/config.go:26-29
                  env-override pattern at config.go:303 (LOG_LEVEL)
                  default-true-with-kill-switch pattern at config.go:144 (CheckRevoked)
                  ⚠ MUST default to postgres, not none. See the centrepiece — an off
                    default does not withhold a feature, it destroys data.

⑤ WANT: filtering a few hundred thousand rows by request_id is fast
        └─ need: the correlation keys are indexed columns, not JSON the planner must open
           ⟹ ADD (not built): typed columns ts / level / request_id / org_id / app_id /
                  job_id, plus a GIN index on the jsonb body
                  the keys are exactly the ones the existing chain already emits:
                  logging.go:74-90 (request_id), org_context.go:91-98 (org_id, user_id),
                  queue/processors/logging.go:18-31 (app_id, job_id)
                  ⚠ Taking these from the prior chain rather than inventing a schema is
                    what makes the two derivations one system instead of two.

⑥ WANT: logs cannot fill the disk the product database sits on
        └─ need: old rows are deleted automatically, on a schedule, without a human
           ⟹ ADD (not built): LOG_RETENTION_DAYS + a daily pruning scheduler that mirrors
                  the existing audit one
                  pattern to copy: internal/application/scheduler/audit_retention_scheduler.go:19-48
                  ⚠ Default a REAL number, unlike AUDIT_RETENTION_DAYS' default of 0
                    (config.go:32-35). That 0 is justified for compliance records; these
                    are operational records and keeping them forever is a disk risk, not
                    an audit trail.

⑦ WANT: the nightly backup stays small enough to be worth taking
        └─ need: the dump excludes rows nobody would ever restore
           ⟹ ADD (not built): --exclude-table-data=logs on the pg_dump in the DR runbook
                  attaches to docs/DISASTER_RECOVERY.md §5
                  ⚠ Easy to forget and expensive to discover: putting logs in the product
                    database silently enrols them in the product's backup.

⑧ WANT: the operator asks Claude "what happened to this org last Tuesday" and gets a real
        answer
        └─ need: an MCP server that can query the store
           ⟹ ADD (not built): a Postgres MCP server pointed at this database

⑨ WANT: granting that debugging access does not also hand over customer personal data
        └─ need: what the MCP role can see excludes the PII, structurally — not by
                 remembering to avoid it
           ⟹ ADD (not built): a redacting VIEW (email fields dropped or hashed) plus a
                  read-only role scoped to that view alone, never the table and never the
                  product schema
                  made necessary by the three sites that log plaintext addresses:
                  internal/application/service/org_service.go:173
                  internal/interfaces/http/middleware/auth.go:115 (also firebase_uid)
                  internal/infrastructure/external/email_noop.go:21 (zap.String("to", …))
                  ⚠ This is the one capability ADR-051 could not offer at all: an ES API
                    key scopes to indices, not to fields.

CONSUMER: an operator querying Postgres, and Claude answering log questions over MCP
          through the read-only redacting view. Unlike the ES design, both read from a
          database that already exists, is already backed up, and is already the thing the
          ops-alerting plan queries for sync state (future.md) — so "what broke" and "what
          does the data say" are one query surface instead of two systems.
```

## A log sink that defaults off is not a feature flag — it is data loss on a timer

Gating this on an environment variable is right, and matches how this codebase already
handles risky behaviour (`FIREBASE_CHECK_REVOKED`, `FIREBASE_REQUIRE_EMAIL_VERIFIED`,
`AUDIT_RETENTION_DAYS`, `QUEUE_ENABLED`). **The default is where this one differs from all
of those.**

A normal feature flag withholds a capability while it is off. Turn it on and the capability
is there. **A log sink does not behave that way, because logs are retrospective.** Switching
it on after an incident gives you nothing *about* that incident — those lines were never
written and cannot be recovered. The data existed for milliseconds and is gone.

So an opt-in default produces a reliable sequence: the store is off, something breaks, the
operator enables it, and the store is still empty of the only thing anyone wanted from it.
The flag's benefit is realised exactly never, and its cost — the illusion that log search
exists — is realised exactly once, at the worst moment.

Hence: **default `postgres`, and treat `none` as a kill switch** for the one failure the
gate genuinely protects against (log writes hurting the product database). That keeps the
escape hatch while ensuring the store is populated before anybody needs it.

The same reasoning does *not* apply to `AUDIT_RETENTION_DAYS=0`, and the difference is worth
holding onto: that default errs toward **keeping** data, so a mistake costs disk. This one
would err toward **discarding** data, so a mistake costs the incident.

## The reusable core = 5 pieces

Strip the product out and this is the liftable shape — a log store for a small service that
already has a relational database:

1. **The store is a sink, never a replacement.** Tee to stdout and to the store. The store's
   own dependency (the database) is the thing most likely to be broken during an incident.
2. **The write path is async, bounded, and drops rather than blocks** — and logs the fact
   that it dropped, through the sink that does not depend on the database.
3. **Index the correlation keys as columns; keep the body as JSON.** Take the keys from
   whatever the application already emits rather than designing a schema; a key the app does
   not emit is a column that is always null.
4. **Retention is automatic, defaulted to a real number, and excluded from backups.** Logs in
   a product database silently join that database's backup and restore path.
5. **Read access is a role scoped to a redacting view, not the table.** Debugging access and
   customer-data access are different privileges and should be structurally different, not
   separated by discipline.

The decision rule behind all five: **put logs in the database you already run when the goal
is queryability, and only buy a dedicated log system when volume or search quality forces
it.** A log store nobody operates beats a better one nobody turned on.

## What this does not include

- **Alerting.** Still absent, and this proposal does not add it. Ops alerting is a separate
  scheduler querying `sync_jobs` state (`future.md`) — though it becomes more coherent here,
  since both would read the same database.
- **Surviving host loss.** Logs in Postgres die with the box, exactly as the ES design would
  have. Step ② limits the blast radius for a *database* outage, not a *host* outage. Only an
  off-box destination fixes that, and ADR-052 records why that was set aside.
- **Full-text search quality.** `jsonb` + GIN + `ILIKE` is adequate at single-API volume and
  will not remain adequate if volume grows an order of magnitude.
- **Tracing, metrics, frontend logs, PII review of message contents** — all still out of
  scope, as in the parent derivation.
- **Replacing ADR-051.** It does not. The Elasticsearch path (PR #108 → Phases 2/3/5) is a
  separate layer fed by Vector tailing **stdout**, so it is unaffected by whether this sink is
  enabled. Both are intended to run: Postgres for cheap always-on queryability with PII
  redaction, ES for search quality and history. `LOG_SINK` turns this sink on and off; it does
  not choose between designs.
- **Any of it existing.** Nothing here is built.
