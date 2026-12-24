# Append-only audit logs + before/after values — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Make audit rows impossible to silently alter or delete from application code, and
record what actually changed on each one.

**Architecture:** The app stops owning its tables. A separate owner role runs migrations; the
application role is granted `INSERT`/`SELECT` on the audit tables and **not** `UPDATE` or
`DELETE`, so the restriction is a privilege the role does not hold rather than a rule it is
asked to follow. A third role prunes. Two JSONB columns carry before/after state.

> **Revised 2026-12-24, on the user's suggestion, before any code was written.** The first
> draft used a `BEFORE UPDATE OR DELETE` trigger, because the app owns these tables and a
> Postgres owner cannot be `REVOKE`d from their own. The user asked whether a read-only
> database login was possible — which inverts the constraint instead of working around it.
> **Do not let the app own the tables.** A trigger can be disabled by the owner; a privilege
> the role was never granted cannot be used at all. The trigger survives as a second layer,
> not as the mechanism.
>
> The timing is also right: the Hetzner box is being rebuilt, so adding roles costs a line in
> compose rather than a migration against a live database.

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
5. **The role split breaks an existing deployment.** If migrations start needing an owner
   credential that nobody has set, boot fails and the service is down. Task 3 falls back to
   `DB_USER` when the migrate pair is unset, and tests that fallback explicitly — the new
   roles are an upgrade the operator opts into, never a precondition for starting.
6. **Secrets in the diff.** `old_values`/`new_values` serialise whatever the caller passes. A
   token or key rotation would put the secret in the audit trail permanently, which is the
   one place nothing deletes. Task 3 provides a redaction list and tests it.

---

### Task 1: Trigger that rejects UPDATE and DELETE on all three audit tables

The default layer. Works on any deployment with no ops step, which is why it comes first:
Task 3 is stronger but needs the operator to act, and protection that waits on a deploy is
protection that is absent until then.

**Files:**
- Create: `backend/migrations/000056_audit_logs_append_only.{up,down}.sql`
- Test: `backend/internal/infrastructure/persistence/audit_append_only_test.go`

**Produces:** function `audit_log_reject_mutation()`; the exemption setting
`ledgerguard.audit_prune = 'on'`; triggers `trg_<table>_append_only` on all three tables.

- [ ] **Step 1: Write the SQL-text guard** `TestAuditTablesHaveAppendOnlyTriggers` — a trigger
      exists for each of `audit_log`, `org_audit_log`, `api_audit_log`; each is
      `BEFORE UPDATE OR DELETE` and **not** `INSERT`; the function reads
      `current_setting('ledgerguard.audit_prune', true)`. Technique precedent:
      `migration_retry_safety_test.go`.
- [ ] **Step 2: Run. Expected: FAIL** — no such migration.
- [ ] **Step 3: Write the migration.** The function raises unless `TG_OP = 'DELETE'` **and**
      the setting is `'on'`. UPDATE raises unconditionally: an audit row is never corrected,
      only superseded. Use `current_setting(..., true)` — the second argument returns NULL
      rather than erroring when unset, which is every connection except the pruner's.
- [ ] **Step 4: Run. Expected: PASS**
- [ ] **Step 5: Mutations** — widen to `BEFORE INSERT OR UPDATE OR DELETE` (the test must name
      the INSERT hazard); drop one table's trigger (it must name that table).
- [ ] **Step 6: Commit**

### Task 2: The retention job opts in, per transaction

**Files:**
- Modify: `backend/internal/infrastructure/persistence/audit_repository.go:24`
- Modify: `backend/internal/revenue_api/infrastructure/persistence/audit_log_repository.go:39`
- Test: `backend/internal/infrastructure/persistence/audit_prune_exemption_test.go`

**Consumes:** Task 1's setting.

- [ ] **Step 1: Write the failing guard** `TestPruneUsesTransactionScopedExemption` — both
      pruners open a transaction, issue `SET LOCAL ledgerguard.audit_prune = 'on'`, and use
      **`SET LOCAL`, never bare `SET`**. Bare `SET` is session-scoped and would leave a pooled
      connection able to delete audit rows for every later request on it.
- [ ] **Step 2: Run. Expected: FAIL** — both issue a bare `DELETE`, which Task 1 now rejects.
- [ ] **Step 3: Wrap each prune** in a transaction that sets the flag, deletes, commits.
- [ ] **Step 4: Run. Expected: PASS**
- [ ] **Step 5: Mutations** — bare `SET` (must name the pooled-connection hazard); remove the
      transaction (must say the delete will now raise).
- [ ] **Step 6: Commit**

### Task 3: The app stops owning its tables

The stronger layer, and the user's suggestion. A trigger can be disabled by the table owner;
a privilege the role was never granted cannot be used at all.

**Files:**
- Create: `backend/migrations/000058_audit_role_grants.{up,down}.sql`
- Modify: `backend/cmd/server/main.go:98` — migrations connect as the owner
- Modify: `backend/internal/infrastructure/config/config.go` — `DB_MIGRATE_USER`, `DB_MIGRATE_PASSWORD`
- Modify: `deploy/cohost/docker-compose.cohost.yml`, `deploy/cohost/README.md`
- Modify: `docs/DISASTER_RECOVERY.md` — the role-creation step belongs in the rebuild runbook
- Test: `backend/internal/infrastructure/config/db_roles_test.go`

**Produces:** roles `ledgerguard_app` (runtime) and `ledgerguard_readonly` (human inspection);
`config.Database.MigrateUser/MigratePassword`.

- [ ] **Step 1: Write the failing tests.** `TestMigrationsUseTheOwnerCredential` — when
      `DB_MIGRATE_USER` is set, the migration DSN uses it and the runtime DSN does not.
      `TestMigrateCredentialFallsBackToAppUser` — when unset, both use `DB_USER`, so an
      existing deployment keeps working unchanged.
- [ ] **Step 2: Run. Expected: FAIL** — no such config.
- [ ] **Step 3: Migration 000058** — `CREATE ROLE … NOLOGIN` if absent for both roles;
      `GRANT INSERT, SELECT` on the three audit tables to `ledgerguard_app` and
      **`REVOKE UPDATE, DELETE`**; `GRANT SELECT` on everything to `ledgerguard_readonly`.
      No passwords in the migration — the operator sets those once, and the runbook says how.
- [ ] **Step 4: Split the credentials** in config and `main.go`, falling back to `DB_USER`
      when the migrate pair is unset.
- [ ] **Step 5: Run. Expected: PASS**
- [ ] **Step 6: Document the two `ALTER ROLE … LOGIN PASSWORD` commands** in
      `deploy/cohost/README.md` and `docs/DISASTER_RECOVERY.md`. The user deploys the backend,
      so these are commands for them to run, not for me.
- [ ] **Step 7: Mutation** — make the migrate credential also drive the runtime DSN; the first
      test must catch it.
- [ ] **Step 8: Commit**

### Task 4: `old_values` / `new_values` on the two state-change tables

**Files:**
- Create: `backend/migrations/000057_audit_before_after.{up,down}.sql`
- Modify: `backend/internal/infrastructure/persistence/audit_repository.go`,
  `.../audit_log_repository.go`, `backend/internal/application/service/org_service.go`
- Test: `backend/internal/application/service/audit_before_after_test.go`

**Produces:** `LogChange(ctx, orgID, actorID, action, targetType string, targetID *uuid.UUID,
oldValues, newValues map[string]any) error`; `RedactAuditValues(map[string]any) map[string]any`.

- [ ] **Step 1: Write the failing tests.** `TestLogChange_RecordsBothSides`;
      `TestLogChange_CreateHasNoBefore` and `..._DeleteHasNoAfter` — the absent side is **nil,
      not an empty map**, because `{}` reads as "we looked and nothing was set";
      `TestRedactAuditValues_RemovesSecrets` over `token`, `secret`, `password`, `api_key`,
      `access_token`, `webhook_token_hash` (case-insensitive substring), asserting the value
      becomes `"[redacted]"` and **the key survives** — that a secret changed is itself
      auditable.
- [ ] **Step 2: Run. Expected: FAIL** — `LogChange` undefined.
- [ ] **Step 3: Migration 000057** adds nullable `old_values JSONB`, `new_values JSONB` to
      `audit_log` and `org_audit_log`. **Not `api_audit_log`** — a request has no prior state.
- [ ] **Step 4: Implement**, and move the `org_service.go` sites that describe a state change
      (`org.updated`, `member.role_changed`) to `LogChange`. Creates and deletes keep `LogAction`.
- [ ] **Step 5: Run. Expected: PASS**
- [ ] **Step 6: Mutations** — return `{}` for the absent side; drop one redaction key.
- [ ] **Step 7: Commit**

### Task 5: Derivation — `docs/derivations/audit-trail.md`

Per the `derivations` skill: one slab holding the whole chain, every ADD citing `file:line`
**inside** the slab, unbuilt steps marked in the step, `## Detail` toggles,
`## The reusable core`, `## What this does not include`.

- [ ] **Step 1: Write the chain** from the code, in dependency order: an operator can answer
      *who changed what*; the record outlives the thing it describes; three tables exist
      because three different actors act (a user, an org member, an API key); the code that
      writes the record cannot edit it; *that* something changed is not enough; a secret must
      not become permanent.
- [ ] **Step 2: Centrepiece** — *"What stops a delete, and who it does not stop"*: the trigger
      stops application code; the role grant stops the application entirely; neither stops the
      owner or a superuser. State which, plainly.
- [ ] **Step 3: Record the gap found while planning** — `audit_log` (000024) has **no pruner**;
      only the other two do. Oversight or deliberate keep-forever: the code does not say, so
      the step says *that*.
- [ ] **Step 4: Citation check** — every `file:line` resolves and is in range.
- [ ] **Step 5: README row + commit**

### Task 6: Verification sweep and PR

- [ ] `go build ./...`, `go vet ./internal/...`, `gofmt -l`,
      `golangci-lint run --no-config --default=none --enable=unused ./...`
- [ ] `go test -count=1 ./internal/...` — **gated on exit code**, not on grep output
- [ ] `DATABASE_SCHEMA.md` migration rows, `TEST_PLAN.md` rows, `IMPLEMENTATION_LOG.md`,
      `DECISIONS.md` ADR, `verification.md`
- [ ] Fresh reviewer per the `derivations` skill — every review so far has found a real defect
- [ ] Open PR; fold corrections in before marking ready
