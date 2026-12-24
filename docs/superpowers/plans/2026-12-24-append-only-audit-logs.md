# Append-only audit logs + before/after values — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Make audit rows impossible to silently alter or delete from application code, and
record what actually changed on each one.

**Architecture:** Postgres `BEFORE UPDATE OR DELETE` triggers reject every mutation, with one
narrow exemption the retention job opts into per-transaction via a session setting. Two JSONB
columns carry before/after state on the two tables that describe state changes.

**Tech Stack:** Go, Postgres (golang-migrate, runs on boot at `main.go:98`), pgx.

**Spec:** the admin-security checklist in this conversation, Logging section — rows
*"Record … the old and new values"* and *"Admins can't edit or delete the logs"*. There is no
separate spec document; this plan is the record.

## What exists today

| Table | Created | Writer | Pruned by |
|---|---|---|---|
| `audit_log` | `000024` | `persistence/audit_log_repository.go` | **nothing** |
| `org_audit_log` | `000036:58` | `persistence/audit_repository.go` | retention job |
| `api_audit_log` | `000015` | `revenue_api/.../audit_log_repository.go` | retention job |

`AuditConfig.RetentionDays` defaults to **0 = keep forever**; pruning is opt-in
(`config.go:34-39`), and the scheduler is only constructed when it is > 0 (`main.go:914`).

## Which framework category this is

This work sits in **one** category across the three frameworks — log integrity — and it is
worth being precise about how little of each it covers, so nobody later reads a passing
checklist as coverage.

| Framework | Category this addresses | Covered by this plan | NOT covered |
|---|---|---|---|
| **OWASP ASVS** | Logging & error handling — log integrity, and not logging secrets | Logs cannot be altered by app code (T1/T2); secrets redacted before they enter a record nothing deletes (T3) | Log *completeness* — failed logins, permission changes and exports are still not systematically logged |
| **ISO 27001:2022 Annex A** | **A.8.15 Logging** (and **A.5.33 Protection of records**) — the "protect log information against tampering and unauthorised access" half | Tamper protection against application code; before/after content | Centralisation, monitoring, review, and access *to* the logs — Annex A wants all four, and this plan does none of them |
| **CIS Controls v8** | **Control 8 — Audit Log Management**, the *detailed logs* and *retention* safeguards | Detailed content (before/after); retention becomes an explicit, exempted act rather than an ordinary delete | Centralised collection, time synchronisation, and the periodic review safeguard |

**Verify the identifiers before quoting them.** I am confident about the category names —
ASVS's logging chapter, Annex A's A.8.15, CIS Control 8 — and *not* about sub-clause
numbering, particularly ASVS 5.0, which reorganised chapters relative to 4.0.3. Check the
current published specs before putting a clause number in front of a customer.

**What this does not make true.** None of the three is "done" after this. Three rows of the
checklist that prompted it stay open and are not in scope here:
*admin MFA* (needs Firebase console configuration and a UX decision),
*alerts on unusual activity*, and *exports restricted separately*.

## Global Constraints

- Migrations run on boot via `migrator.Up()` (`main.go:98`). **There is no separate migrate step.**
- The app connects as the **owner** of these tables (`DB_USER`, default `ledgerguard`).
  A Postgres table owner cannot be `REVOKE`d from their own table and can re-grant at will,
  so **`REVOKE` is not an enforcement mechanism here**. A trigger is.
- `api_audit_log` gets the delete/update protection but **not** before/after columns: it is a
  request log (method, path, status), and a request has no prior state.
- CLAUDE.md §6: schema change — this plan is the confirmation.
- No new dependencies.

## The honest limit, stated once

A trigger stops **application code**. The table owner can still `ALTER TABLE … DISABLE
TRIGGER` or drop it, and a superuser can do anything. The claim this buys is *"no code path
in this service can silently alter audit history, and a stray `DELETE` fails loudly"* — not
tamper-proof against someone with database credentials. Task 4's derivation says so in the
step, not in a footnote.

## Review Focus

1. **The retention job stops working.** It currently issues a bare `DELETE`; after Task 1 that
   raises. Task 2 must change it in the same branch or pruning silently breaks for anyone who
   has it enabled. Tested in Task 2 by running the pruner against a protected table.
2. **The exemption leaks.** `SET LOCAL` is transaction-scoped; `SET` is session-scoped and
   would leave a pooled connection able to delete audit rows for every later request on it.
   Task 2 asserts the setting is gone after the transaction.
3. **A failed insert looks like a failed mutation.** The trigger must fire on UPDATE and
   DELETE only — an `INSERT` that trips it would silence auditing entirely, which is worse
   than what this fixes. Task 1 tests that inserts still work.
4. **Before/after on a create or delete.** A create has no "before" and a delete has no
   "after". Both must be `NULL`, not `{}` — an empty object reads as "we looked and nothing
   was set". Task 3 tests both.
5. **Secrets in the diff.** `old_values`/`new_values` serialise whatever the caller passes. A
   token or key rotation would put the secret in the audit trail permanently, which is the
   one place nothing deletes. Task 3 provides a redaction list and tests it.

---

### Task 1: Trigger that rejects UPDATE and DELETE on all three audit tables

**Files:**
- Create: `backend/migrations/000056_audit_logs_append_only.{up,down}.sql`
- Test: `backend/internal/infrastructure/persistence/audit_append_only_test.go`

**Produces:** Postgres function `audit_log_reject_mutation()`; the session setting
`ledgerguard.audit_prune` (value `'on'`) as the sole exemption; triggers
`trg_<table>_append_only` on all three tables.

- [ ] **Step 1: Write the SQL-text guard test** (`TestAuditTablesHaveAppendOnlyTriggers`),
      asserting the migration creates a trigger for each of `audit_log`, `org_audit_log`,
      `api_audit_log`, that each is `BEFORE UPDATE OR DELETE` and **not** `INSERT`, and that
      the function checks `current_setting('ledgerguard.audit_prune', true)`.
      Precedent for the technique: `migration_retry_safety_test.go`.
- [ ] **Step 2: Run it. Expected: FAIL** — the migration does not exist.
- [ ] **Step 3: Write the migration.** The function raises `EXCEPTION` unless
      `TG_OP = 'DELETE'` **and** `current_setting('ledgerguard.audit_prune', true) = 'on'`.
      An UPDATE raises unconditionally: an audit row is never corrected, only superseded.
      `current_setting(..., true)` — the second argument returns NULL instead of erroring when
      the setting is unset, which is the normal case on every other connection.
- [ ] **Step 4: Run it. Expected: PASS**
- [ ] **Step 5: Mutation** — change `BEFORE UPDATE OR DELETE` to `BEFORE INSERT OR UPDATE OR
      DELETE` and confirm the test names the INSERT problem; remove one table's trigger and
      confirm it names that table.
- [ ] **Step 6: Commit**

### Task 2: The retention job opts in, per transaction

**Files:**
- Modify: `backend/internal/infrastructure/persistence/audit_repository.go:24`
- Modify: `backend/internal/revenue_api/infrastructure/persistence/audit_log_repository.go:39`
- Test: `backend/internal/infrastructure/persistence/audit_prune_exemption_test.go`

**Consumes:** Task 1's `ledgerguard.audit_prune` setting.

- [ ] **Step 1: Write the failing test** `TestPruneUsesTransactionScopedExemption` — a SQL-text
      guard asserting both pruners (a) open a transaction, (b) issue
      `SET LOCAL ledgerguard.audit_prune = 'on'`, and (c) use **`SET LOCAL`, never bare `SET`**.
      The bare form is session-scoped and would leave a pooled connection permanently able to
      delete audit rows.
- [ ] **Step 2: Run it. Expected: FAIL** — both pruners issue a bare `DELETE`.
- [ ] **Step 3: Wrap each prune in a transaction** that sets the flag, deletes, and commits.
- [ ] **Step 4: Run it. Expected: PASS**
- [ ] **Step 5: Mutation** — change one `SET LOCAL` to `SET`; the test must name the pooled-
      connection hazard. Remove a transaction; the test must say the bare delete will now raise.
- [ ] **Step 6: Commit**

### Task 3: `old_values` / `new_values` on the two state-change tables

**Files:**
- Create: `backend/migrations/000057_audit_before_after.{up,down}.sql`
- Modify: `backend/internal/domain/entity/audit_entry.go` *(create if absent)*
- Modify: `backend/internal/infrastructure/persistence/audit_repository.go`,
  `.../audit_log_repository.go`
- Modify: `backend/internal/application/service/org_service.go` — the `LogAction` call sites
- Test: `backend/internal/application/service/audit_before_after_test.go`

**Produces:** `LogChange(ctx, orgID, actorID, action, targetType, targetID uuid.UUID,
oldValues, newValues map[string]any) error`, alongside the existing `LogAction`.
`RedactAuditValues(map[string]any) map[string]any`.

- [ ] **Step 1: Write the failing tests.** `TestLogChange_RecordsBothSides` (an update carries
      both); `TestLogChange_CreateHasNoBefore` and `..._DeleteHasNoAfter` (the absent side is
      **nil, not an empty map** — `{}` reads as "we looked and nothing was set");
      `TestRedactAuditValues_RemovesSecrets` over the keys
      `token`, `secret`, `password`, `api_key`, `access_token`, `webhook_token_hash`
      (case-insensitive, substring match), asserting the value becomes `"[redacted]"` and the
      **key survives** — that a secret changed is itself auditable.
- [ ] **Step 2: Run. Expected: FAIL** — `LogChange` undefined.
- [ ] **Step 3: Migration 000057** adds `old_values JSONB` and `new_values JSONB`, nullable,
      to `audit_log` and `org_audit_log` only. Not `api_audit_log`: a request has no prior state.
- [ ] **Step 4: Implement `LogChange` and `RedactAuditValues`**, and move the `org_service.go`
      call sites that describe a **state change** (`org.updated`, `member.role_changed`) to it.
      Creates and deletes keep `LogAction`.
- [ ] **Step 5: Run. Expected: PASS**
- [ ] **Step 6: Mutation** — return `{}` instead of nil for the absent side; drop one redaction
      key. Each must fail for its own reason.
- [ ] **Step 7: Commit**

### Task 4: Derivation — `docs/derivations/audit-trail.md`

**Files:**
- Create: `docs/derivations/audit-trail.md`
- Modify: `docs/derivations/README.md`

Follows the `derivations` skill: one slab holding the whole chain, every ADD citing
`file:line` **inside** the slab, unbuilt steps marked in the step, a `## Detail` toggle list,
`## The reusable core`, `## What this does not include`.

- [ ] **Step 1: Write the chain** from the code. Wants to cover, in dependency order: an
      operator can answer *who changed what*; the record survives the thing it describes;
      three tables exist because three different actors act (a user, an org member, an API
      key); the record cannot be edited by the code that writes it; a record that says only
      *that* something changed is not enough; secrets must not become permanent.
- [ ] **Step 2: Centrepiece** — *"What the trigger does and does not buy"*: it stops
      application code, not the table owner. Say which, plainly.
- [ ] **Step 3: Record the gap found while planning** — `audit_log` (000024) has **no pruner**;
      only `org_audit_log` and `api_audit_log` do. Either an oversight or a deliberate
      keep-forever; the code does not say, so the step says *that*.
- [ ] **Step 4: Citation check** — every `file:line` in the slab resolves and is in range.
- [ ] **Step 5: README row + commit**

### Task 5: Verification sweep and PR

- [ ] `go build ./...`, `go vet ./internal/...`, `gofmt -l`,
      `golangci-lint run --no-config --default=none --enable=unused ./...`
- [ ] `go test -count=1 ./internal/...` — **gated on exit code**, not on grep output
- [ ] `DATABASE_SCHEMA.md` migration rows, `TEST_PLAN.md` rows, `IMPLEMENTATION_LOG.md`,
      `DECISIONS.md` ADR, `verification.md`
- [ ] Fresh reviewer per the `derivations` skill — every review so far has found a real defect
- [ ] Open PR; fold corrections in before marking ready
