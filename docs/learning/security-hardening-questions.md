# Security hardening — exam questions

Certification-style questions on the audit-trail work (2026-12-24). Every one comes from this
repository: a real defect and why the obvious fix was wrong, a real rejected alternative, or a
real constraint the code works around. A question answerable from general security knowledge
is not in here, because it would teach nothing about this product.

Answers and reasoning are at the bottom. Four plausible options each; at least one distractor
is the answer a competent engineer would give **without** knowing this codebase.

---

## Basic

**B1.** Where is the audit row for a platform-admin app-data reset written?

- A. In the HTTP handler, before calling the repository
- B. Inside `ResetAppData`'s existing database transaction, after the deletes
- C. Asynchronously, in a goroutine, so it cannot slow the request
- D. By a Postgres trigger on the deleted tables

**B2.** Before 2026-12-24, what was the entire audit trail for an app-data reset?

- A. A row in `audit_log` with the deleted counts
- B. A row in `org_audit_log`, visible to the org admin
- C. Two `zap.Warn` log lines
- D. Nothing at all — the action was undocumented

**B3.** Who can read `GET /api/v1/admin/audit`?

- A. Any authenticated user
- B. Any org admin, scoped to their own org
- C. A platform admin on the email allowlist, with a verified email
- D. Nobody — it is internal-only, behind `X-Internal-Key`

---

## General

**G1.** `AuditService` has helper methods for logins, token changes, exports and webhook
receipts. How many of them are called anywhere in the codebase?

- A. All of them — they are wired in `main.go`
- B. Only the sync ones, from the queue processors
- C. None. `NewAuditService` had zero callers until the read endpoint was added
- D. Only `LogWebhookReceived`, from the webhook handlers

**G2.** Why does `insertAuditLogTx` take a `pgx.Tx` as a package-level function rather than
being a method on the `AuditLogRepository` interface?

- A. Interfaces cannot have parameters of concrete driver types
- B. The domain layer must have zero external dependencies, and `pgx.Tx` would be one
- C. It needs to be called from outside the `persistence` package
- D. Go does not allow transactions to be passed between packages

**G3.** Why does the audit read endpoint return **503** on a repository failure instead of an
empty list?

- A. An empty list would be cached by the browser
- B. REST requires 503 for dependency failures
- C. "Nothing happened" and "we could not look" are opposite answers, and the second one
   matters most during an incident
- D. The handler cannot distinguish an empty table from an error

---

## Advanced

**A1.** `FindPage` orders by `created_at DESC, id` rather than `created_at DESC`. Given what
else is in this codebase, what breaks without the `id`?

- A. Nothing — `created_at` has microsecond precision, so ties cannot occur
- B. The index `idx_audit_log_created` is not used, so the query is slow
- C. `ResetAppData` writes several rows in one transaction with identical timestamps, so a
   paged reader can see a row twice or miss one
- D. Postgres rejects `LIMIT`/`OFFSET` without a total ordering

**A2.** `org_audit_log.org_id` is `REFERENCES organizations(id) ON DELETE CASCADE`, and
`DeleteOrganization` writes its `org.deleted` audit row one statement **before** deleting the
org. What is the consequence, and why was `ON DELETE SET NULL` rejected as the fix?

- A. The row survives with a NULL org; rejected because it is slower
- B. The row is deleted by the cascade; `SET NULL` was rejected because it writes NULL into
   the column, leaving a row no query can reach and no entity can scan
- C. The delete fails with an FK violation; `SET NULL` was rejected as a breaking change
- D. Nothing happens — `ON DELETE CASCADE` does not apply to the deleting transaction

**A3.** Why does `recordAudit` **log** a failed audit write rather than returning an error
that aborts the operation — when `ResetAppData` does the opposite?

- A. `LogAction` does not return an error, so there is nothing to propagate
- B. The org operations are non-destructive, so failing them would trade a missing record for
   a broken product; a reset is destructive and unrecoverable
- C. Returning an error would break the 11 call sites' signatures
- D. Audit writes are asynchronous there, so the error arrives after the response

---

## Superadvanced

**S1.** The first plan made the audit tables append-only with a Postgres trigger rejecting
`UPDATE` and `DELETE`, exempting a retention job via `current_setting('ledgerguard.audit_prune')`.
This is the textbook approach. Give the **two** independent reasons it was withdrawn for this
codebase.

- A. Triggers are too slow at audit-write volume, and Postgres cannot block `DELETE`
- B. The app connects as cluster superuser so it could disable the trigger in one statement;
   **and** FK cascades fire row triggers, so it would have broken org, user and API-key
   deletion
- C. The GUC is readable by any session, and `TRUNCATE` bypasses row triggers
- D. The retention job would have deadlocked, and `audit_log` has no retention job anyway

**S2.** `AUDIT_RETENTION_DAYS` defaults to **0 = keep forever**, which sounds like the
conservative choice for compliance. Why is it not?

- A. It is not conservative — unbounded growth will exhaust the VPS disk
- B. CIS Control 8.10 requires exactly 90 days, so "forever" is non-compliant
- C. Nobody *chose* it. "Forever" is the absence of a retention decision, not a decision —
   and keeping personal data indefinitely cuts against data-minimisation duties
- D. `audit_log` has no pruner at all, so the setting does nothing for it

**S3.** Task 4 added shape-based redaction for error messages, while the Revenue API
middleware already redacts nine sensitive **key names**. A reviewer suggested reusing that
list instead of writing new patterns. Why was that the wrong conclusion, even though
"don't duplicate the denylist" is sound advice?

- A. The nine-key list is in a different Go module and cannot be imported
- B. The dangerous payload is a *value* under the key `error`, which no list of key names can
   match — the two layers answer different questions
- C. The list uses substring matching, which over-redacts domain field names
- D. Both B and C

---

## Answers

**B1 — B.** `admin_repository.go:205-285`. After the deletes so it carries their counts,
before the commit so it shares their fate. (A) cannot be atomic with the deletes; (C) is what
`AuditService.Log` does elsewhere and is why a failure there is invisible; (D) is the
withdrawn trigger design — see S1.

**B2 — C.** The code's own comment called them *"the only audit trail for the deletion"*
(`admin.go`, before this change). True, and the problem: log lines rotate, live in no audit
table, and are the first thing lost when the host is rebuilt. (D) is close but wrong — it was
*logged*, just not durably.

**B3 — C.** `RequirePlatformAdmin` (`middleware/platform_admin.go:20`): explicit lowercase
email allowlist, 401 without a user, 403 if not allowlisted, **and a separate 403 unless the
email is verified**. An empty allowlist denies everyone. (B) describes `/audit-log`, the
org-scoped reader at `router.go:551` — a different endpoint.

**G1 — C.** Verified: `NewAuditService` had zero callers. The helpers for logins, tokens,
exports and webhooks all exist and none is invoked. So the table the new endpoint serves
contains exactly one kind of row — the reset. **This is the most useful fact in the set:** a
service method that exists reads as a feature, and what makes it an absence is a missing
caller one layer away. Same shape as F145.

**G2 — B.** CLAUDE.md §3: the domain has zero external dependencies, and
`domain/repository/audit_log_repository.go` imports only `context`, `time`, `uuid` and
`entity`. It also buys nothing — one implementation, no mocks, no polymorphism to serve.
(A) and (D) are false; Go permits both.

**G3 — C.** `audit.go`. During an incident — the only time anyone opens this — an empty list
reads as "no suspicious activity". (D) is backwards: the handler *can* distinguish them, which
is exactly why it must.

**A1 — C.** `ResetAppData` writes one row, but the general case is real and the project has
seen it: without a total order, Postgres may order tied rows differently between two queries,
so an offset-paged reader double-reads or skips. (A) is the plausible wrong answer — precision
does not prevent ties when rows share a transaction timestamp.

**A2 — B.** This was the central defect of the *second* withdrawn plan, which asserted the id
"stays in the row as a plain value". It does not: `SET NULL` writes NULL, that is the whole
mechanism. The only query is `WHERE org_id = $1` and `OrgAuditEntry.OrgID` is a non-pointer
`uuid.UUID`, so the surviving row is both unreachable and unscannable. The real fix is a
non-FK snapshot column plus a reader keyed on it.

**A3 — B.** Stated at `org_service.go:52-70`. The asymmetry is deliberate and recorded in the
code, because a reader would otherwise ask why one destructive path refuses and the other
does not. (A) is false — `LogAction` has always returned an error; it was discarded 11 times.

**S1 — B.** Both, and they are independent. `POSTGRES_USER` in the Postgres image *is* the
cluster superuser (`docker-compose.cohost.yml:15`; the code default is literally `postgres`),
so `SET session_replication_role = 'replica'` disables every trigger in one statement. And
referential actions execute as ordinary SQL and fire row triggers, so the existing
`ON DELETE CASCADE` FKs would have made organization, user and API-key deletion fail in
production. (C) names two *further* real problems — the GUC is user-settable and `TRUNCATE`
bypasses row triggers — but neither is why it was withdrawn; they are additional reasons the
design was unsound.

**S2 — C.** The honest answer is that it is *unchosen*. CIS 8.10 asks for 90 days hot and a
year cold; "forever" exceeds both and nobody decided it. (A) and (D) are both independently
true and both real findings — but neither is the reason "conservative" is the wrong word.
(B) is wrong: CIS states a minimum, not a maximum.

**S3 — D, and B is the load-bearing half.** A key denylist matches field *names* and is
structurally incapable of catching `{"error": "...access_token=shpat_abc..."}`. (C) is also
true — `strings.Contains` on `key` matches `key_name` and `keyword` — but B is the reason a
second layer had to exist at all. "Don't duplicate the denylist" was right about duplication
and wrong about sufficiency.
