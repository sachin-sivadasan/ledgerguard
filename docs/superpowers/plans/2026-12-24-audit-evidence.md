# Audit evidence — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:executing-plans. Steps use `- [ ]`.

**Goal:** The destructive admin action leaves a record, and the operator can read it without
SSH-ing into the database.

**Architecture:** Four independent changes, smallest first. No schema changes to existing
columns, no triggers, no FK surgery — all three were tried in earlier drafts and withdrawn.

**Tech Stack:** Go, Postgres, pgx.

**Supersedes:** `2026-12-24-append-only-audit-logs.md` and `2026-12-24-audit-completeness.md`,
both withdrawn before any code was written.

## Two withdrawn predecessors, and what each got wrong

| Draft | Rejected because |
|---|---|
| **append-only** | Hardened against a bug that had never occurred, via a trigger the app could disable in one statement (it connects as **cluster superuser**), which would also have broken org deletion — FK cascades fire row triggers |
| **audit-completeness** | Claimed `ON DELETE SET NULL` leaves the id "in the row as a plain value". **It nulls the column — that is the whole mechanism.** Also conflated `AuditService.Log` with `OrgAuditService.LogAction`, specified a transaction-joining write when **no repository in this codebase accepts a transaction**, and listed three tests requiring a live database when **there is no DB harness at all** |

Both reviews asked the question that found the real problem: *what is the highest-value
change this plan does not include?* The second answered: **nobody can read what you are
writing.** That is this plan.

### One correction to that review, verified

It said `org_audit_log` is only readable `WHERE org_id = $1`. True of the repository, but
there **is** an operator path: `GET …/audit-log`, org-admin gated (`router.go:551` →
`OrgAuditHandler.ListAuditLog`). What genuinely has no reader is the **platform** `audit_log`:
`AuditService.GetRecentActivity` and the `FindRecent`/`FindByAction` repository methods all
exist (`audit_service.go:177,182`) and **nothing routes to them.** That is F145's
"built, tested, never wired" pattern, and it makes Task 1 a handler rather than a feature.

## Third review: buildable, with three local corrections

Applied before building. The premise held this time — every structural fact checked out — so
only these changed:

- **`CreateTx` goes on the concrete `*PostgresAuditLogRepository`, not the domain interface.**
  `domain/repository/audit_log_repository.go` imports only `context`, `time`, `uuid`, `entity`
  — a `pgx.Tx` parameter would put pgx in the domain layer, breaking CLAUDE.md §3, which this
  plan quotes in its own constraints. It also buys nothing: that interface has one
  implementation and **zero mocks**, so there is no polymorphism to serve.
- **Task 2 tests at the layer that can observe the thing.** The handler mocks
  `AdminRepository`, so counts and atomicity are mocked away. The only honest handler
  assertion is *the actor id reaches `ResetAppData`*; the rest is stated as untestable in the
  code rather than promised as a test. (Project memory: *test at the layer that derives the
  identifier*.)
- **Task 3 drops the "`DeleteOrganization` refuses" sub-step.** `org_audit_log.org_id` is
  `ON DELETE CASCADE`, and the `org.deleted` row is written at `:121` *before* the delete at
  `:122` — so the row it would protect is destroyed by the action it records. Making it refuse
  protects nothing. It logs at Error like the other ten.

**And Task 2 now comes first.** `NewAuditService` has **zero callers** (verified): the platform
`audit_log` is not merely unread, it is **unwritten**. A reader shipped first would read a
permanently empty table.

## Which framework category

**Log completeness and accessibility** — not integrity, which is withdrawn.

| Framework | Category |
|---|---|
| **OWASP ASVS** | logging chapter: log privileged events, and be able to review them |
| **ISO 27001:2022** | **A.8.15 Logging** — record user activities; **A.8.16 Monitoring** is the half this still does not do |
| **CIS Controls v8** | **Control 8** — detailed logs on privileged actions, and the review safeguard |

Category names reliable, sub-clause numbers not. Verify before quoting.

## Global Constraints

- Migrations run on boot (`main.go:98`) and failure only `Warn`s (`:92-105`) — the server
  boots on a stale schema. Highest existing migration is `000055`.
- **There is no database-backed test harness.** Every persistence test is a regex guard over
  `.sql` files. Any step claiming to test transactional behaviour is claiming something this
  repo cannot do; say so rather than listing the test.
- **No repository accepts a `pgx.Tx`** (verified: zero matches tree-wide). Task 2 adds the
  first one, deliberately and narrowly.
- CLAUDE.md §3 dependency rule: nothing under `internal/revenue_api/` may import the main
  context's application layer. Shared helpers go in `pkg/`.
- One commit per task (CLAUDE.md §5).

## Review Focus

1. **A read endpoint over the audit log is itself a privileged read.** It exposes every user's
   actions cross-tenant. Task 1 mounts it under the existing `/admin` group — auth +
   platform-admin, not mounted at all if either middleware is absent — and tests that the
   gate is what mounts it.
2. **Paging an append-only table by offset drifts** as rows arrive. Task 1 orders by
   `created_at DESC, id` so a stable tiebreak exists.
3. **An audit row written after the deletes cannot be rolled back with them** unless it shares
   the transaction. Task 2 is the only reason to add `CreateTx`; it does not generalise it.
4. **Refusing to delete when the audit write fails could strand the operator.** Acceptable
   *only* because the write shares the connection with the deletes — if the database is up
   enough to delete, it is up enough to insert. Stated in the code, not just here.
5. **An error string is the one place a secret reaches a log by value, not by key.** Task 4
   fixes the known carrier; a key denylist cannot catch it, and this plan does not pretend
   otherwise.

---

### Task 1: `ResetAppData` records itself, or does not happen

**Files:** `backend/internal/infrastructure/persistence/audit_log_repository.go`
(`CreateTx` on the **concrete** type — not the domain interface, which must stay free of pgx);
`backend/internal/domain/repository/admin_repository.go:65` (the actor has to reach it);
`backend/internal/infrastructure/persistence/admin_repository.go:207-260`;
`backend/internal/interfaces/http/handler/admin.go:112-140` and its mock at `admin_test.go:54`;
`cmd/server/main.go`; `backend/internal/domain/entity/audit_log.go` (an action constant —
there is none for a data reset; nearest is `APP_UPDATE`)

**Produces:** `(*PostgresAuditLogRepository).CreateTx(ctx, tx pgx.Tx, *entity.AuditLog) error`;
`entity.AuditActionAppDataReset = "APP_DATA_RESET"`.

- [ ] **Step 1: Failing test** `TestResetAppData_PassesTheActorToTheRepository` — the handler
      obtains the authenticated user (`middleware.UserFromContext`, which `admin.go:120` already
      reads for `.Email` only) and passes its **id** down to `ResetAppData`. That is the one
      thing observable at this layer: the handler's mock is `AdminRepository`, so the audit
      write, the counts and the transaction are all behind it. Do not assert them here.
- [ ] **Step 2: Run. Expected: FAIL** — `AdminHandler` has no audit service field at all
      (`admin.go:24-33`), and nothing writes a row today.
- [ ] **Step 3: Implement.** The audit insert goes **inside** `ResetAppData`'s existing
      `pool.Begin`/`Commit` (`admin_repository.go:207-260`), after the deletes so the counts
      exist, before `Commit`. `CreateTx` exists only for this; do not generalise it.
- [ ] **Step 4: Run. Expected: PASS**
- [ ] **Step 5: Mutation** — drop the actor from the call; the test must name it.
- [ ] **Step 6: State the untestable parts in the code comment.** That the audit row carries
      the real counts, and that a rolled-back reset leaves no row, **cannot be tested here** —
      the mock cannot observe either and there is no DB harness. Say so where the next reader
      is, rather than listing tests that cannot be written.
- [ ] **Step 7: Commit**

### Task 2: The operator can read the platform audit log

**Files:** create `backend/internal/interfaces/http/handler/audit.go`;
modify `router.go` (inside the existing `/admin` group, ~`:610`), `cmd/server/main.go`;
test `backend/internal/interfaces/http/handler/audit_handler_test.go`

**Consumes:** Task 1's writer, and `AuditService.GetRecentActivity` (`audit_service.go:180`).
**Produces:** `GET /api/v1/admin/audit?action=&limit=&offset=`

Not "a handler and two route lines": `FindRecent(ctx, limit)` takes **no offset** and orders
by `created_at DESC` only (`persistence/audit_log_repository.go:105-113`), so the offset and
the `created_at DESC, id` tiebreak need a persistence change too — add
`internal/infrastructure/persistence/audit_log_repository.go` to the files.

- [ ] **Step 1: Failing tests.** `TestAuditHandler_ReturnsRecentActivity`;
      `TestAuditRouteIsMountedOnlyWithTheAdminGate` — a source guard that the route sits
      inside the group guarded by `cfg.AuthMW` **and** `cfg.AdminMW`, matching `router.go:609`,
      so a missing middleware removes the route rather than opening it.
- [ ] **Step 2: Run. Expected: FAIL** — no handler.
- [ ] **Step 3: Implement.** Order `created_at DESC, id` for a stable page boundary; cap
      `limit`. The service method exists — this is a handler and two route lines.
- [ ] **Step 4: Run. Expected: PASS**
- [ ] **Step 5: Mutation** — mount the route outside the admin group; the guard must catch it.
- [ ] **Step 6: Commit**

### Task 3: Audit write failures stop being discarded

**Files:** `backend/internal/application/service/org_service.go` — the **11** `_ =` sites
(lines 94, 115, 121, 166, 230, 257, 280, 308, 328, 353, 401);
test `backend/internal/application/service/org_audit_discard_test.go`

**Note:** these call `OrgAuditService.LogAction`, which **already returns an error**
(`org_audit_service.go:23`). Nothing needs to change in `AuditService.Log` — an earlier draft
conflated the two.

- [ ] **Step 1: Failing guard** `TestOrgServiceDoesNotDiscardAuditErrors` — a source scan over
      `org_service.go` finding `_ = s.auditService`. Discovering, not a fixed list of lines.
- [ ] **Step 2: Run. Expected: FAIL** — 11 matches.
- [ ] **Step 3: Log each at Error** with the action name.
      **Not** making `DeleteOrganization` refuse, despite the symmetry with Task 1:
      `org_audit_log.org_id` is `ON DELETE CASCADE` and the `org.deleted` row is written at
      `:121` *before* the delete at `:122`, so the row it would protect is destroyed by the
      action it records. Refusing protects nothing until the FK changes, which this plan
      defers. Record that reasoning in the code — a reader will otherwise ask why one
      destructive path refuses and the other does not.
- [ ] **Step 4: Run. Expected: PASS**
- [ ] **Step 5: Mutation** — restore one `_ =`; the scan must name the line.
- [ ] **Step 6: Commit**

### Task 4: An error string stops carrying secrets

**Files:** `backend/internal/application/service/audit_service.go:137` (`LogSyncFailed`);
test `backend/internal/application/service/audit_error_redaction_test.go`

- [ ] **Step 1: Failing test** `TestLogSyncFailed_DoesNotRecordARawError` — given an error
      whose text contains `token=abc123`, the recorded details carry an error **code** and a
      message with the secret removed. A key denylist cannot catch a secret inside a value,
      which is why this is a call-site fix.
- [ ] **Step 2: Run. Expected: FAIL** — the raw string is written.
- [ ] **Step 3: Implement.** Record a code plus a redacted message. Partner API errors carry
      request URLs, and this product puts access tokens in Partner API calls.
- [ ] **Step 4: Run. Expected: PASS**
- [ ] **Step 5: Mutation** — restore the raw error; the test must print the leaked token.
- [ ] **Step 6: Commit**

### Task 5: Derivation — `docs/derivations/audit-trail.md`

Per the `derivations` skill. Centrepiece: **"Which actions leave a record, and who can read
it"** — the most destructive one left none, and the platform log had no reader.

- [ ] Chain from the code, `file:line` inside the slab
- [ ] Record what is deliberately NOT done and why: immutability (the app is superuser, so no
      in-database control binds it), FK changes (`SET NULL` erases the attribution it was
      meant to preserve), before/after values (defer until there is a reader to see them)
- [ ] Note the testing constraint: no DB harness, so schema behaviour is guarded by regex over
      `.sql` files and transactional atomicity is unverified
- [ ] Citation check; README row; commit

### Task 6: Exam questions

- [ ] Four levels — basic / general / advanced / superadvanced — every question grounded in
      this repo: a real defect and why the obvious fix was wrong, a real rejected alternative,
      a real constraint
- [ ] Four plausible options each, one best answer, at least one distractor being the answer a
      competent engineer would give without knowing this codebase
- [ ] Store in `docs/learning/security-hardening-questions.md` with answers and `file:line`

### Task 7: Verify and PR

- [ ] `go build`, `go vet`, `gofmt -l`, `go test -count=1 ./internal/...` **gated on exit code**
- [ ] `errcheck` on the changed packages — the linter that flags discarded errors;
      `--enable=unused` would not have caught Task 3's eleven
- [ ] `DATABASE_SCHEMA.md` (no schema change this time — say so), `TEST_PLAN.md`,
      `IMPLEMENTATION_LOG.md`, `DECISIONS.md` ADR, `verification.md`, `SECURITY_CHECKLIST.md`
- [ ] Fresh reviewer before ready. Two drafts were withdrawn on review; assume a third finding.

## Not in this plan

| | Why | Where |
|---|---|---|
| **App runs as Postgres superuser** | Needs the Hetzner rebuild and the operator's hands. **Still bigger than anything here** | `SECURITY_CHECKLIST.md`, rebuild runbook |
| **Immutability / append-only** | No in-database control binds a superuser | withdrawn draft 1 |
| **FK `ON DELETE` changes** | `SET NULL` destroys the attribution it was meant to save; needs a snapshot column and a reader first | withdrawn draft 2 |
| **`old_values` / `new_values`** | Defer until Task 1 gives the data a reader | withdrawn draft 2 |
| **Admin MFA** | Firebase console upgrade | `SECURITY_CHECKLIST.md` — highest-value *blocked* item |
| **`ResetAppData` has no confirmation token** | One `DELETE` with a UUID wipes any app, cross-tenant, no dry-run, no soft-delete window. Auditing says who; nothing restores. **Strong candidate for next** | `SECURITY_CHECKLIST.md` |
| **Database test harness** | Would make real atomicity tests possible; larger than this whole plan | `future.md` |
