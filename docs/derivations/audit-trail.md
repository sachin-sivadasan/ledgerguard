# Audit trail

Verified against ledgerguard@feat/audit-evidence, 2026-12-24.

**This chain explains what LedgerGuard records about who did what, why there are three
separate tables doing it, and which actions leave no record at all.** If you read one
section, read *Which actions leave a record, and who can read it* — the most destructive
action in the product left none until today, and the platform log had no reader.

The risk vocabulary and the webhook paths these records describe are derived elsewhere
([`risk-and-cancel-trap.md`](risk-and-cancel-trap.md),
[`shopify-webhook-ingress.md`](shopify-webhook-ingress.md)) and are not re-derived here.

```
① WANT: an operator can answer "who changed this, and when"
        └─ need: a record written at the moment of the change, because the row that
                 changed is overwritten by the next sync and cannot be asked afterwards
           ⟹ ADD: audit_log — actor, action, resource, details, ip, user agent, timestamp
                  backend/migrations/000024_create_audit_log_table.up.sql
                  ⚠ user_id is ON DELETE SET NULL and nullable (migrations/000024:5), so a
                    record outlives the user it names. That is the only one of the three
                    tables where that is true — see ⑤.

② WANT: a developer can see what their own team members did
        └─ need: a record scoped to an organization, since the platform log is
                 cross-tenant and cannot be shown to a tenant
           ⟹ ADD: org_audit_log, with a tenant-scoped reader
                  backend/migrations/000036_create_organizations_tables.up.sql:58-68
                  read at backend/internal/interfaces/http/router/router.go:554
                  (RequireOrgAdmin → OrgAuditHandler.ListAuditLog)

③ WANT: an API consumer's requests are attributable
        └─ need: a record per request, not per state change — an API read changes nothing
                 and still has to be accountable
           ⟹ ADD: api_audit_log, written by middleware on the public Revenue API
                  backend/migrations/000015_create_api_audit_log_table.up.sql
                  backend/internal/revenue_api/interfaces/http/middleware/audit_logger.go
                  ⚠ It redacts nine sensitive PARAMETER NAMES before storing
                    (audit_logger.go:115). That is a key denylist, and ⑧ is why it is
                    not enough on its own.

④ WANT: a record exists even when the thing recording it is having a bad day
        └─ need: the audit write not to be silently optional, because a record that may
                 never have been written — with nobody told — is weaker than one that
                 could in principle be edited
           ⟹ ADD: OrgService.recordAudit, which reports a failed write instead of
                  discarding it
                  backend/internal/application/service/org_service.go:69
                  ⚠ All eleven call sites in that file were `_ = s.auditService.LogAction(...)`
                    until 2026-12-24. LogAction always returned an error; it was thrown
                    away eleven times.
                  ⚠ It LOGS rather than refusing. These are non-destructive operations, and
                    failing a member invite because its audit row did not persist trades a
                    missing record for a broken product. ⑥ is where refusing is right.

⑤ WANT: deleting an organization does not erase the record of deleting it
        └─ need: the audit row to outlive its subject
           ⟹ ADD (NOT BUILT): org_audit_log.org_id is
                  REFERENCES organizations(id) ON DELETE CASCADE
                  (migrations/000036_create_organizations_tables.up.sql:60), and the
                  org.deleted row is written at org_service.go:146 — one statement BEFORE
                  the delete at :122. The row recording the deletion is destroyed by it.
                  ⚠ ON DELETE SET NULL is NOT the fix and was tried: SET NULL writes NULL
                    into the column, so the surviving row no longer says which org it was,
                    and nothing can read it — the only query is WHERE org_id = $1
                    (persistence/audit_repository.go:52). The fix needs a non-FK snapshot
                    column plus a reader keyed on it. Deferred, with that reasoning.
                  ⚠ This is why ④ does not make DeleteOrganization refuse. Refusing would
                    protect a row the next statement deletes.

⑥ WANT: the most destructive action in the product cannot happen unrecorded
        └─ need: the record and the deletion to succeed or fail together, because an
                 operator-run wipe that half-succeeds is worse than either outcome
           ⟹ ADD: the audit row written inside ResetAppData's own transaction, after the
                  deletes so it carries their counts, before the commit so it shares
                  their fate
                  backend/internal/infrastructure/persistence/admin_repository.go:205-285
                  backend/internal/infrastructure/persistence/audit_log_repository.go
                  (insertAuditLogTx)
                  ⚠ Until 2026-12-24 this wrote NOTHING. Its own comment called two
                    zap.Warn lines "the only audit trail for the deletion" — which was
                    true, and the problem. Log lines rotate, sit in no audit table, and are
                    the first thing lost when the host is rebuilt.
                  ⚠ insertAuditLogTx takes a pgx.Tx and is a package-level function, not a
                    method on the domain repository interface. That interface imports only
                    context, time, uuid and entity; a driver type in it would break
                    CLAUDE.md §3. It is also the ONLY pgx.Tx in any repository signature in
                    this codebase — transactions do not otherwise cross repository
                    boundaries here.
                  ⚠ The handler refuses when it cannot identify the actor
                    (handler/admin.go:130). In production the route is behind AuthMW
                    and AdminMW so that cannot arise, but a deletion record naming nobody
                    is not an audit trail.

⑦ WANT: the operator can read what ⑥ wrote
        └─ need: a query not keyed on a foreign id, and a route to reach it — ② is
                 tenant-scoped and cannot show a cross-tenant platform record
           ⟹ ADD: GET /api/v1/admin/audit, inside the /admin group
                  backend/internal/interfaces/http/handler/audit.go
                  backend/internal/interfaces/http/router/router.go:554
                  FindPage at persistence/audit_log_repository.go
                  ⚠ Before this, audit_log had NEITHER a writer nor a reader.
                    AuditService was never constructed anywhere, and FindRecent /
                    GetRecentActivity both existed with nothing calling them — F145's
                    "built, tested, never wired" pattern. Every row was reachable only by
                    psql on a host the operator is told not to SSH into.
                  ⚠ ORDER BY created_at DESC, id — not created_at alone. ties are possible whenever two actions land in
                    the same clock tick, and a paged reader without a total order sees a
                    row twice or misses one. (Corrected 2026-12-24: an earlier draft said
                    ⑥ writes several rows per transaction. It writes one.)
                  ⚠ A failed read answers 503, never an empty list. "Nothing happened" and
                    "we could not look" are opposite answers, and the second matters most
                    during an incident — the only time anyone opens this.

⑧ WANT: a secret does not become permanent by being mentioned in an error
        └─ need: redaction by SHAPE, because ③'s key denylist matches field NAMES and the
                 dangerous payload here is a VALUE under the key "error"
           ⟹ ADD: RedactErrorForAudit — five patterns over the message body
                  backend/internal/application/service/audit_redaction.go
                  applied at audit_service.go (LogSyncFailed)
                  ⚠ Shopify Partner API errors carry the request URL, and this product puts
                    an access token in every Partner API call. The raw string was stored.
                  ⚠ It keeps the host, the status code and the prose. An error with the
                    useful part stripped out is why nobody reads audit logs — and a record
                    nobody reads is what ⑦ exists to fix.

⑨ WANT: the record cannot be quietly altered
        └─ need: a control the application cannot remove
           ⟹ ADD (NOT BUILT, AND WITHDRAWN): the app connects as the Postgres CLUSTER
                  SUPERUSER — POSTGRES_USER in the official image is the superuser
                  (deploy/cohost/docker-compose.cohost.yml:15) and the code default is
                  literally "postgres" (internal/infrastructure/config/config.go:134). No
                  in-database control binds it: SET session_replication_role = 'replica'
                  disables every trigger in one statement.
                  ⚠ A trigger was planned and withdrawn. It would ALSO have broken
                    production — referential actions fire row triggers, so ⑤'s cascades
                    would have made organization, user and API-key deletion fail.
                  ⚠ Least privilege for the application database role is the prerequisite,
                    and it needs the host rebuild. Recorded in docs/SECURITY_CHECKLIST.md.

CONSUMER: the operator, through ⑦, and a developer through ② — those are the only two
          readers. api_audit_log (③) has no reader at all: its request_params column is
          never parsed back (revenue_api/.../audit_log_repository.go, parseJSON returns nil
          without parsing), so nobody has ever looked at its contents.
```

## Which actions leave a record, and who can read it

| Action | Record | Readable by |
|---|---|---|
| Org created / updated / member invited, joined, removed, role changed | `org_audit_log` | the org's own admin (②) |
| **App data reset — every subscription, transaction, snapshot, event, review, cross-tenant** | `audit_log`, **since 2026-12-24** | platform admin (⑦), **since 2026-12-24** |
| Public API request | `api_audit_log` | **nobody** |
| **Org deleted** | written, then **destroyed by the delete itself** (⑤) | nobody |
| Login, token add/revoke, sync start/complete/failed, export, webhook received | `AuditService` helpers exist for all of these | **nothing calls them** |

That last row is the uncomfortable one. `AuditService` has helpers for logins, token
changes, exports and webhook receipts, and **not one is called anywhere in the tree** —
`NewAuditService` had zero callers until ⑦ constructed it for the read side. So the table ⑦
now serves contains exactly one kind of row: ⑥'s.

**The shape worth taking away:** three of the five rows above are *absence*, and none of them
looked like absence from the code. A repository method exists; a service helper exists; an FK
is declared. Each reads as a feature. What makes them absences is the thing that is missing
one layer away — a caller, a route, a non-cascading constraint.

## Detail

<details><summary>⑤ — why `ON DELETE SET NULL` is not the fix</summary>

The obvious repair for a cascade that erases history is `ON DELETE SET NULL`. It was planned
and withdrawn, because `SET NULL` does exactly what it says: it writes NULL into the
referencing column.

After an org delete the row survives with `org_id IS NULL`. The only query over this table is
`WHERE org_id = $1` (`persistence/audit_repository.go:52`), so no code path can reach it. And
`entity.OrgAuditEntry.OrgID` is a `uuid.UUID`, not a pointer — scanning SQL NULL into it
errors. The result would be rows that are retained, unattributed, and unreadable.

The real fix is a non-FK snapshot column — `org_id_snapshot`, written at insert, never
nulled — plus a reader keyed on it. That is a different change and it is deferred, because
until ⑦ existed there was nowhere for such a row to be seen anyway.

</details>

<details><summary>⑥ — why the audit write shares the transaction, and what cannot be tested</summary>

The row goes in after the deletes so it can carry their counts, and before the commit so it
shares their fate. If the insert fails, the deletes roll back: there is no state in which data
is destroyed and nothing says who destroyed it.

That coupling is only safe because the insert shares the **connection** with the deletes — a
database up enough to run seven deletes is up enough to insert one row. Had the audit write
gone to a separate pooled connection, "refuse to delete if we cannot audit" would have been a
gratuitous way for the operator's own tool to stop working.

**What cannot be verified here:** neither the atomicity nor the row's contents. There is no
database-backed test harness anywhere in this project — every persistence test is a regex
guard over `.sql` files. The handler test covers the one observable thing, that the actor
reaches the repository. The rest is stated in the code rather than listed as a test that
cannot be written.

</details>

<details><summary>⑧ — why a key denylist cannot do this job</summary>

③ already redacts nine parameter names. That is the right control for query parameters, where
the secret is the *value of a named field*.

It is structurally incapable of catching `{"error": "...access_token=shpat_abc..."}`, because
the sensitive content is inside a value stored under the key `error` — a name no denylist
would ever list. The two layers answer different questions and neither substitutes for the
other.

Mutation found two gaps in this task's own tests. The unit tests stayed green when the call
site was reverted to writing raw, so there is now a call-site test — a correct function says
nothing about whether anyone calls it. And removing the Shopify-prefix pattern changed
nothing, because another pattern happened to catch every case written; a bare token in prose
with no `key=` prefix now covers it.

</details>

## The reusable core = 6 pieces

1. **A record written at the moment of the change**, because the changed row is overwritten.
2. **A tenant-scoped record and a cross-tenant one**, separately — the second cannot be shown
   to a tenant, and the first cannot answer an operator's question.
3. **A failed write that reports**, because a record that may never have been written, with
   nobody told, is weaker than one that could be edited.
4. **Atomicity with the thing recorded**, for the destructive actions only — and only when
   the write shares the connection.
5. **A reader.** An audit trail with no query and no route is storage. This is the piece that
   is most often missing and least often noticed, because the writes all look present.
6. **Redaction at two layers** — by key name where the value is named, by shape where it is
   embedded. Either alone leaves a class uncovered.

The ordering is the argument: (5) before (1) is pointless, and (1) without (5) is what this
codebase had for two years.

## What this does not include

- **Immutability.** Withdrawn — see ⑨. Revisit after least privilege, not before.
- **Alerting on unusual activity.** Nothing watches these tables. `SECURITY_CHECKLIST.md`.
- **Retention.** `AUDIT_RETENTION_DAYS` defaults to 0 = keep forever, and nothing prunes
  `audit_log` at all. Against CIS Control 8.10 (90 days hot / 1 year cold) that is not
  conservative, it is **unchosen** — nobody picked a number.
- **The API audit log's contents.** ③ writes them; `parseJSON` never reads them back.
- **Admin MFA.** The platform admin reading ⑦ is behind a password only.
