# Audit the platform-admin surface — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:executing-plans (or
> subagent-driven-development) to implement task-by-task.
>
> **Reviewed.** This plan replaces `2026-12-24-audit-the-events-that-matter-WITHDRAWN.md`,
> withdrawn on review before any code was written. Read that file's header first — it records
> four defects and one wrong direction, and this plan is the review's own recommendation.

**Goal:** Every cross-tenant platform-admin action leaves a durable record naming who did it.

**Architecture:** `audit_log` and `AuditService` already exist. The gap is call sites on the
`/admin` surface, plus one honesty fix: audit writes are fire-and-forget goroutines, so for the
admin surface — the one place a dropped record matters — the write must be synchronous.

**Tech Stack:** Go, chi, Postgres. No new dependencies. No schema change.

**Spec:** `docs/SECURITY_CHECKLIST.md` (Access / Logging rows); ADR-064.

## The finding

`AdminHandler` has **eight cross-tenant handlers** (`internal/interfaces/http/handler/admin.go`).
Exactly one writes an audit row.

| Handler | Line | Cross-tenant | Audited |
|---|---|---|---|
| `ListUsers` | 44 | every user on the platform | **no** |
| `OnboardingFunnel` | 60 | aggregate over all tenants | **no** |
| `ListSyncJobs` | 73 | all tenants' jobs | **no** |
| `ListBilling` | 96 | **every tenant's billing** | **no** |
| `ResetAppData` | 112 | destroys one app's data | yes (ADR-064) |
| `TriggerDailySummary` | 189 | fires notifications platform-wide | **no** |
| `RebuildReadModel` | 227 | rewrites served data | **no** |
| `TriggerDailyCatchup` | 254 | platform-wide sync | **no** |

`RequirePlatformAdmin` admits on an **email allowlist** (`middleware/platform_admin.go`). One
misconfigured env var, or one compromised Google account, is full cross-tenant read of personal
and billing data — and today that leaves no record anywhere. `ListUsers` and `ListBilling` are
bulk personal-data access by a non-owner, which is precisely the access a DPDPA posture has to
be able to evidence.

**Why this and not login auditing:** Firebase already holds authentication history; our copy
would be a lossy duplicate costing a database read on every authenticated request. Admin reads of
other tenants' data exist in **no system at all**. See the withdrawn plan.

## Global Constraints

- **No schema change, no new dependency.** `audit_log` already has every column used here.
- **The record must survive the process.** `AuditService.Log` writes in an unsupervised goroutine
  with `context.Background()` (`audit_service.go:43-49`); a record lost on shutdown is worse than
  no record, because the checklist would claim coverage. Admin writes use a **synchronous** path.
- **A failed audit write must fail the destructive action, and must not fail a read.** Writing
  "who deleted this" is part of deleting it. Listing users is not worth a 500.
- **Redact.** `audit_redaction.go` applies to anything placed in `details`.
- **Name events truthfully.** The backend never sees a wrong password (Firebase authenticates the
  client directly; `auth.go:75` receives an already-minted token). Nothing here may be named a
  failed login. This is the one paragraph that survived the withdrawn plan intact.

## Review Focus

1. **A dropped write that reads as success** — the async path cannot report failure; a test must
   prove the synchronous path propagates one.
2. **Audit failure taking down an admin read** — `ListUsers` must still serve when the audit
   insert fails; `ResetAppData` must not.
3. **Actor missing** — `RequirePlatformAdmin` admits by email; the row must carry the resolved
   user id, and a nil actor must be refused, not recorded as anonymous.
4. **PII in `details`** — these handlers return users and billing; `details` must carry the query
   shape (filters, result count), never the result rows.
5. **The guard passing on dead code** — PR #174's guard matched a commented-out registration
   because it matched text. Any guard here parses the AST.

---

### Task 1: A synchronous audit write

**Files:**
- Modify: `backend/internal/application/service/audit_service.go`
- Test: `backend/internal/application/service/audit_service_test.go`

**Interfaces:**
- Produces: `func (s *AuditService) LogSync(ctx, userID *uuid.UUID, action entity.AuditAction,
  resourceType entity.AuditResource, resourceID *uuid.UUID, details map[string]any,
  ip, ua string) error` — writes inline and **returns** the error.

A `LogSync` name already exists on this service for a sync-job helper with zero callers. Rename
that one or pick another name; do not shadow it. State which, in the commit.

- [ ] **Step 1: Write the failing tests.**
      - `TestLogSynchronously_ReturnsTheRepositoryError` — a repo returning an error yields it.
        (Review Focus 1.)
      - `TestLogSynchronously_WritesBeforeReturning` — the row is visible to the fake when the
        call returns, i.e. no goroutine.
- [ ] **Step 2: Run them; confirm each fails for its own reason, not a compile error.**
- [ ] **Step 3: Implement it.** Reuse the existing entity construction; the only difference from
      `Log` is that it does not spawn and does not swallow.
- [ ] **Step 4: Run tests.**
- [ ] **Step 5: Commit** `feat(audit): a synchronous audit write that can report failure`

---

### Task 2: Audit the two destructive/mutating admin actions

**Files:**
- Modify: `backend/internal/interfaces/http/handler/admin.go` — `RebuildReadModel` (:227),
  `TriggerDailyCatchup` (:254), `TriggerDailySummary` (:189)
- Modify: `backend/internal/domain/entity/audit_log.go` — new action constants
- Test: `backend/internal/interfaces/http/handler/admin_test.go`

**Interfaces:**
- Consumes: `LogSynchronously` (Task 1).
- Produces: `AuditActionAdminRebuildReadModel`, `AuditActionAdminTriggerCatchup`,
  `AuditActionAdminTriggerSummary`.

These three mutate or fire platform-wide work, so they follow `ResetAppData`'s rule: **the audit
write failing fails the action.**

- [ ] **Step 1: Write the failing tests** — per handler: a successful call writes one row with the
      acting user's id and the action constant; an audit write that fails yields a 500 and the
      action does **not** proceed (Review Focus 2); a request with no resolvable actor is refused
      (Review Focus 3).
- [ ] **Step 2: Run them; confirm each fails.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run tests.**
- [ ] **Step 5: Mutation-verify** — make the audit write succeed-silently and confirm the
      failure test goes red; remove the actor check and confirm that test goes red.
- [ ] **Step 6: Commit** `feat(audit): record platform-wide admin triggers`

---

### Task 3: Audit the cross-tenant reads

**Files:**
- Modify: `backend/internal/interfaces/http/handler/admin.go` — `ListUsers` (:44),
  `ListBilling` (:96), `ListSyncJobs` (:73), `OnboardingFunnel` (:60)
- Modify: `backend/internal/domain/entity/audit_log.go`
- Test: `backend/internal/interfaces/http/handler/admin_test.go`

**Interfaces:** produces `AuditActionAdminRead` with the handler name in `details`.

Reads take the **opposite** failure rule from Task 2: a failed audit write is logged loudly and
the read proceeds. Say so in a comment — the asymmetry is deliberate and a later reader will
otherwise "fix" it.

`details` carries the **query shape** — the filters and the number of records returned — and
never the records (Review Focus 4). "Admin read 412 users" is the evidence; the 412 users are
not.

- [ ] **Step 1: Write the failing tests** — one row per read naming the handler and the result
      count; `TestAdminRead_DetailsCarryNoPersonalData` asserts no email or shop domain from the
      result set appears in `details`; `TestAdminRead_SurvivesAuditFailure` asserts a 200.
- [ ] **Step 2: Run them; confirm each fails.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run tests.**
- [ ] **Step 5: Mutation-verify** — put a result row into `details` and confirm the PII test goes
      red. This is the mutation that matters: the test must fail because of what it asserts, not
      because the shape changed.
- [ ] **Step 6: Commit** `feat(audit): record cross-tenant admin reads`

---

### Task 4: A discovering guard over the admin surface

**Files:**
- Create: `backend/internal/interfaces/http/handler/admin_audit_coverage_test.go`

The defect was invisible because a handler that does not audit looks exactly like one that does.
A guard listing today's handlers cannot catch the ninth — F73.

- [ ] **Step 1: Write the failing test** — `TestEveryAdminHandlerAudits`: parse `admin.go` as an
      **AST** (Review Focus 5 — PR #174's guard matched a commented-out registration because it
      matched text), collect every exported method on `*AdminHandler` that is a `http.HandlerFunc`
      (two params: `http.ResponseWriter`, `*http.Request` — this excludes the `With*`/`Set*`
      builders without naming them), and assert each body reaches an audit call. A handler
      deliberately exempt carries an allow-list entry **with a reason**.
- [ ] **Step 2: Run it. It must fail, listing the handlers still unaudited.** That list is the
      acceptance criterion for Tasks 2-3.
- [ ] **Step 3: Close the list** — wire or allow-list with a reason.
- [ ] **Step 4: Mutation-verify** — add a new unaudited exported handler and confirm red; comment
      an existing audit call out (do not delete it) and confirm red. The comment case is the one
      that caught #174.
- [ ] **Step 5: Commit** `test(audit): guard that every admin handler audits`

---

### Task 5: Write down what the audit log actually is

Not code. The checklist says "audit trail"; the code is a best-effort goroutine, pruned at 180
days. Both prior plans in this area were withdrawn for making a claim the code did not support,
so this is the task that stops the next one.

- [ ] **Step 1:** `DECISIONS.md` — ADR: admin actions write synchronously, everything else stays
      best-effort, and why the read/write failure rules differ.
- [ ] **Step 2:** `docs/SECURITY_CHECKLIST.md` — update Access/Logging rows. State plainly that
      non-admin audit writes are best-effort and retained 180 days.
- [ ] **Step 3:** `IMPLEMENTATION_LOG.md` — the finding (8 cross-tenant handlers, 1 audited) and
      what is recorded now.
- [ ] **Step 4:** `future.md` — login/session auditing via Firebase Identity Platform (the backend
      cannot see a password attempt); an IP rate limiter in front of `Authenticate`, which is the
      prerequisite for recording rejected tokens as rows; API-key lifecycle auditing, which
      crosses into `revenue_api/` with its own `api_audit_log` table and needs its own ADR;
      alerting on all of it.
- [ ] **Step 5:** `verification.md` — append the checklist below.
- [ ] **Step 6: Commit** `docs: what the audit log is, and is not`

---

## Verification checklist

- [ ] Every exported `AdminHandler` HTTP handler either audits or is allow-listed with a reason.
- [ ] A failed audit write fails `ResetAppData`, `RebuildReadModel`, and both triggers.
- [ ] A failed audit write does **not** fail `ListUsers`, `ListBilling`, `ListSyncJobs`,
      `OnboardingFunnel`.
- [ ] No request with an unresolvable actor writes a row.
- [ ] No personal data from a result set appears in `details` (mutation-verified by inserting one).
- [ ] The guard goes red when an audit call is **commented out**, not only when deleted.
- [ ] Nothing in the code or docs names a rejected token a failed login.
- [ ] `go build ./...`, `go vet ./...`, `gofmt -l`, `go test -count=1 ./internal/...` clean.
