# Audit completeness — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:subagent-driven-development or superpowers:executing-plans. Steps use `- [ ]`.

**Goal:** Make sure an audit row exists for the actions that matter, survives the thing it
describes, and says what changed.

**Architecture:** Three cheap database and call-site fixes, in dependency order. No triggers,
no new roles — see *What this replaces*.

**Tech Stack:** Go, Postgres (golang-migrate, runs on boot at `main.go:98`), pgx.

**Supersedes:** `2026-12-24-append-only-audit-logs.md`, withdrawn before any code was written.

## What this replaces, and why

The previous plan made audit rows immutable. A security review on 2026-12-24 found the
priority inverted, and verification confirmed every point:

| Claim | Verified |
|---|---|
| Nothing in the tree has ever `UPDATE`d or unguardedly `DELETE`d an audit row | the only writes are inserts and two retention deletes |
| **The most destructive action writes no audit row** | `AdminHandler.ResetAppData` (`admin.go:112`) wipes subscriptions, transactions, snapshots, sync jobs, events and reviews for **any** app, cross-tenant. Its comment at `admin.go:120` calls two `zap.Warn` lines *"the only audit trail for the deletion"* |
| **Audit rows are cascade-deleted with their subject** | `org_audit_log.org_id … ON DELETE CASCADE` (`000036:59`) — deleting an org erases its history, including the `org.deleted` row written a statement earlier |
| **Audit writes are discarded on failure** | 11 `_ = s.auditService.LogAction(...)` sites in `org_service.go`; `AuditService.Log` writes in a detached goroutine on `context.Background()` (`audit_service.go:45-51`), lost on shutdown |
| **The trigger would have been theatre** | the app connects as the Postgres **cluster superuser** (`docker-compose.cohost.yml:15`, `config.go:134`), so `SET session_replication_role = 'replica'` disables every trigger in one statement. The GUC exemption was separately openable by any session, placeholder GUCs being `PGC_USERSET`. |
| **The trigger would have caused an outage** | referential actions fire row triggers, so the FK cascades above would have made org, user and API-key deletion fail |

**Integrity of a record that may never have been written is worth nothing. Existence without
integrity is still worth most of the value.** This plan does existence.

## Which framework category

Same category as before — log integrity and completeness — but the completeness half.

| Framework | Category | This plan |
|---|---|---|
| **OWASP ASVS** | Logging chapter | the *"log all privileged and security-relevant events"* requirement, not the tamper one |
| **ISO 27001:2022** | **A.8.15 Logging** | the "record user activities and exceptions" half |
| **CIS Controls v8** | **Control 8 — Audit Log Management** | detailed logs on privileged actions |

Category names reliable; sub-clause numbers not — ASVS 5.0 reorganised. Verify before quoting.

## Global Constraints

- Migrations run on boot (`main.go:98`) and **failures only `Warn`** (`main.go:92-105`) — the
  server starts on a stale schema. A migration that does not apply is silent.
- **Migration numbers must be sequential in task order.** golang-migrate records the highest
  applied version; a lower-numbered file added later is never applied. The previous plan had
  Task 3 at `000058` and Task 4 at `000057` — that bug would have silently skipped Task 4.
- CLAUDE.md §6: schema change — this plan is the confirmation.
- No new dependencies.

## Review Focus

1. **A synchronous audit write that fails takes down the action it audits.** Task 3 makes the
   destructive path refuse to proceed if it cannot record itself — that is the intent, and it
   must be the *documented* intent, not a surprise. Tested by failing the audit repo.
2. **Reusing an error string loses the reason.** Task 4 stops `LogSyncFailed` writing a raw
   error; a bare class name would lose the diagnostic. It records a code **and** a redacted
   message.
3. **Redaction by key cannot catch a secret in a value.** `{"error": "...token=abc..."}`
   passes any key filter. Task 4 states this and fixes the one known value-carrier rather
   than pretending the list is sufficient.
4. **Changing an FK action rewrites history semantics.** Task 1 makes audit rows outlive a
   deleted org, so `org_id` must become nullable or the row cannot survive. Tested.
5. **An audit row written inside the deletion transaction disappears if it rolls back.** That
   is correct — no deletion, no record — but only if the row is written in the *same*
   transaction. Task 3 tests that, not just that a row appears.

---

### Task 1: An audit record outlives its subject

**Files:** `backend/migrations/000056_audit_survives_subject.{up,down}.sql`;
test `backend/internal/infrastructure/persistence/audit_fk_test.go`

- [ ] **Step 1: SQL-text guard** `TestAuditTablesDoNotCascadeDelete` — no audit table has an FK
      with `ON DELETE CASCADE`; `org_audit_log.org_id` is nullable.
- [ ] **Step 2: Run. Expected: FAIL** — `000036:59` cascades.
- [ ] **Step 3: Migration** — drop and recreate the three audit FKs as `ON DELETE SET NULL`,
      making the columns nullable. The subject's id stays in the row as a plain value even
      once the FK is nulled, so the record still says which org it was.
- [ ] **Step 4: Run. Expected: PASS**
- [ ] **Step 5: Mutation** — restore one `CASCADE`; the test must name that table.
- [ ] **Step 6: Commit**

### Task 2: Audit failures are not silent

**Files:** `backend/internal/application/service/audit_service.go:44-52`;
`backend/internal/application/service/org_service.go` (11 `_ =` sites);
test `backend/internal/application/service/audit_failure_test.go`

**Produces:** `AuditService.Log` returns `error`; call sites log at Error rather than discard.

- [ ] **Step 1: Failing test** `TestAuditWriteFailureIsSurfaced` — when the repo errors, the
      caller can tell. And `TestAuditLogUsesTheRequestContext` — the detached goroutine uses
      `context.Background()` (`:47`), so a write in flight at shutdown is lost; it must use a
      context that outlives the request but not the process.
- [ ] **Step 2: Run. Expected: FAIL**
- [ ] **Step 3: Implement.** Keep async for the ordinary path — an audit write must not add
      latency to every org operation — but surface the error.
- [ ] **Step 4: Run. Expected: PASS**
- [ ] **Step 5: Mutation** — swallow the error again; restore `context.Background()`.
- [ ] **Step 6: Commit**

### Task 3: The destructive admin action records itself, or does not happen

**Files:** `backend/internal/interfaces/http/handler/admin.go:112-140`;
`backend/internal/infrastructure/persistence/admin_repository.go:238-255`;
test `backend/internal/interfaces/http/handler/admin_audit_test.go`

**Consumes:** Task 2's error-returning `Log`. **Note:** `AuditService.LogSync` already exists
(`audit_service.go:54`) "for critical actions" and nothing uses it for this one.

- [ ] **Step 1: Failing tests.** `TestResetAppData_WritesAnAuditRow` — a row exists carrying
      the actor, the app id, and the per-table counts `ResetAppData` already computes.
      `TestResetAppData_RefusesWhenItCannotAudit` — if the audit write fails, **the deletion
      does not happen** and the caller gets an error.
      `TestResetAppData_AuditRowIsInTheSameTransaction` — a rolled-back reset leaves no row.
- [ ] **Step 2: Run. Expected: FAIL** — no row is written at all today.
- [ ] **Step 3: Implement** using `LogSync` inside the existing transaction.
- [ ] **Step 4: Run. Expected: PASS**
- [ ] **Step 5: Mutation** — write the row outside the transaction (the third test must
      catch it); ignore the audit error (the second must).
- [ ] **Step 6: Commit**

### Task 4: What changed, and no secrets in it

**Files:** `backend/migrations/000057_audit_before_after.{up,down}.sql`;
`audit_service.go` (`LogSyncFailed` at `:137`); `org_service.go:353` (`role.changed`);
test `backend/internal/application/service/audit_before_after_test.go`

**Produces:** `LogChange(...oldValues, newValues map[string]any)`;
`RedactAuditValues(map[string]any) map[string]any`.

- [ ] **Step 1: Failing tests.** Both sides recorded; the absent side is **nil, not `{}`**
      (`{}` reads as "we looked and nothing was set"); redaction removes the value and
      **keeps the key** — that a secret changed is itself auditable.
- [ ] **Step 2: Run. Expected: FAIL**
- [ ] **Step 3: Migration 000057** — nullable `old_values JSONB`, `new_values JSONB` on
      `audit_log` and `org_audit_log`. Not `api_audit_log`: a request has no prior state.
- [ ] **Step 4: Implement, reusing the list that already ships.**
      `AuditLogger.isSensitiveParam` (`revenue_api/.../audit_logger.go:115`) already has nine
      keys — `password, secret, token, api_key, apikey, authorization, auth, credential, key`.
      **Extract and extend it; do not introduce a second, shorter denylist.** Add
      `signature, hmac, private_key, refresh_token, bearer, shared_secret, dsn`.
- [ ] **Step 5: Fix the one known value-carrier.** `LogSyncFailed` (`:137`) writes a raw error
      string, and Partner API errors carry request URLs. Record an error **code** plus a
      redacted message. A key denylist structurally cannot catch a secret inside a value, and
      this is the place it would happen.
- [ ] **Step 6: Run. Expected: PASS**
- [ ] **Step 7: Mutations** — `{}` for the absent side; drop a redaction key; restore the raw
      error string.
- [ ] **Step 8: Commit**

### Task 5: Derivation — `docs/derivations/audit-trail.md`

Per the `derivations` skill. The centrepiece writes itself: **"Which actions leave a record,
and which do not"** — the most destructive one did not, and that is the finding.

- [ ] Chain from the code; cite `file:line` inside the slab; centrepiece as above
- [ ] Record what is deliberately NOT done: immutability. Say why — the app is superuser, so
      no in-database control binds it, and the previous plan's trigger is withdrawn for that
      reason
- [ ] Citation check; README row; commit

### Task 6: Exam-style questions, so the operator can learn this

The operator is the only admin and did not write most of this hardening. A security control
nobody understands is a control nobody maintains, so the questions are part of the work, not
an extra.

- [ ] **Write certification-exam-style multiple-choice questions** covering this plan's
      changes, at four levels — basic (what a thing is), general (why it is built that way),
      advanced (a non-obvious consequence), superadvanced (where the textbook answer is wrong
      *for this codebase* and why).
- [ ] **Every question grounded in this repo** — a real defect and why the obvious fix was
      wrong, a real ADR with its rejected alternative, a real constraint the code works
      around. A question answerable from general security knowledge teaches nothing about
      this product.
- [ ] **Four plausible options each**, one best answer, at least one distractor being the
      answer a competent engineer would give *without* knowing this codebase. A wrong option
      nobody would pick teaches nothing.
- [ ] **Store them** in `docs/learning/security-hardening-questions.md` with the answers and
      the `file:line` reasoning, so they survive the session.

### Task 7: Verify and PR

- [ ] `go build`, `go vet`, `gofmt -l`, `go test -count=1 ./internal/...` **gated on exit code**
- [ ] `errcheck` over the changed packages — it is the linter that would have flagged the 11
      `_ =` audit sites, and `--enable=unused` would not have
- [ ] `DATABASE_SCHEMA.md`, `TEST_PLAN.md`, `IMPLEMENTATION_LOG.md`, `DECISIONS.md` ADR,
      `verification.md`, `docs/SECURITY_CHECKLIST.md` rows
- [ ] Fresh security reviewer before marking ready — the last one inverted this plan's priority

## Not in this plan, and where each went

| | Why | Where |
|---|---|---|
| **App runs as Postgres superuser** | Needs the Hetzner rebuild and the operator's hands. **Bigger than anything in this plan** | `SECURITY_CHECKLIST.md`, and the rebuild runbook |
| **Append-only / immutability** | No in-database control binds a superuser. Revisit only after least privilege | withdrawn plan, kept for the reasoning |
| **Admin MFA** | Firebase Identity Platform upgrade — console, not code | `SECURITY_CHECKLIST.md`, highest-value *blocked* item |
| **Separate gate for destructive routes** | Cheap and worth doing next; narrows *who*, where this plan records *what* | `SECURITY_CHECKLIST.md` |
