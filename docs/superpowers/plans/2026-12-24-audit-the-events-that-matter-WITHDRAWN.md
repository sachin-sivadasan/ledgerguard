# WITHDRAWN — superseded by 2026-12-24-audit-the-admin-surface.md

**Withdrawn 2026-12-24, on review, before any code was written.** Kept because the reasoning is
worth more than the document. Four defects, each verified in the code afterwards:

1. **Task 2's dedupe races by construction.** `AuditService.Log` spawns a goroutine
   (`audit_service.go:45`). A read-then-write across an async write is not a dedupe: the live
   frontend fires several parallel requests on dashboard load, each reads "no prior LOGIN", each
   fires a goroutine. Worse, the plan's own mutation step would not have caught it — three
   *sequential* calls against a synchronous fake pass with or without the race. That is the
   memorised failure: test at the layer that derives the thing, which here is Postgres under
   concurrency.
2. **It dedupes on a value nothing stores.** `LogLogin` passes `nil` details and `audit_log` has
   no `auth_time` column, so "the last recorded authTime" does not exist. The plan
   simultaneously claimed no schema change, no service change, and this comparison — at least
   one had to give, and it never said which.
3. **`FindByUserID` cannot express "the user's most recent LOGIN"** — no action filter
   (`audit_log_repository.go:90`). A user who exported three reports pushes their LOGIN row off
   the page and gets a duplicate.
4. **Task 3 made an unauthenticated request cause a database insert**, with no rate limiter
   anywhere in the middleware stack. One anonymous request → one goroutine → one INSERT, on a
   shared box. The event is already recorded by the log line at `auth.go:77`.

**And the direction was wrong.** LOGIN is the least informative event available, Firebase already
holds it, and it would have cost a Postgres read on every authenticated request. Meanwhile eight
cross-tenant platform-admin handlers write no audit record at all. The successor plan does that
instead.

The one thing that survived intact: **Task 3's naming argument**, that a constant called
`LOGIN_FAILED` would be a lie a future alert rule would faithfully act on. The backend never sees
a wrong password.

---

# Audit the events that matter — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or
> superpowers:executing-plans to implement this plan task-by-task.
>
> **REQUIRED BEFORE CODING:** this plan must get a `review-plan` pass. Two plans in this area
> were withdrawn on review (a bypassable trigger; an `ON DELETE SET NULL` that was described
> as preserving the value it nulls). Do not start Task 1 without it.

**Goal:** Make `audit_log` actually record authentication and privilege events, so the
Login/Access/Logging checklist rows and any future alerting have data to stand on.

**Architecture:** `AuditService` already has typed helpers for 22 actions. Twenty of them have
**zero callers**. Nothing is missing from the service — what is missing is the call sites. This
plan adds call sites, plus the one claim field (`AuthTime`) needed to record a login exactly
rather than by heuristic.

**Tech Stack:** Go, chi middleware, Firebase Admin SDK, Postgres.

**Spec:** `docs/SECURITY_CHECKLIST.md` (Login / Access / Logging rows); ADR-064.

## The finding this plan exists for

`grep` for callers of each `AuditService.Log*` helper, 2026-12-24:

| Helper | Callers |
|---|---|
| `LogExportRequest` | 3 (`export_handler.go`) |
| `LogLogin`, `LogLogout`, `LogTierChange`, `LogAPIKeyCreate`, `LogAPIKeyRevoke`, `LogIntegrationConnect`, `LogIntegrationDisconnect`, `LogWebhookReceived`, `LogSync*`, `LogAppSelect` | **0** |

Two things write to `audit_log` today: data exports, and the `ResetAppData` record (direct SQL,
`admin_repository.go:278`). **A service full of helpers with no callers reads exactly like a
working feature.** The retention work that just shipped prunes a table that is nearly empty.

## Global Constraints

- **The backend cannot see a failed password attempt.** Firebase authenticates the client
  directly; the backend only ever sees token verification (`auth.go:75`). A wrong password
  never reaches this process. Any "failed login" row this plan could write would mean
  *"presented a bad/expired/forged token"* — a different event, and it must be named as that,
  never as a failed login. Real failed-password data requires Firebase Identity Platform logging
  and is **out of scope** (`future.md`).
- **Audit writes must never fail a request.** `AuditService.Log` already swallows and logs;
  keep that property and do not add a call that can return an error to a handler.
- **No new external dependencies.** No schema change: `audit_log` already has every column used.
- Record business facts, not request traffic: the middleware runs on every authenticated
  request, so a naive call there writes one row per request, not per login.

## Review Focus

1. **A login recorded per request, not per session** — the middleware is per-request; dedupe must
   key on `AuthTime`, and a test must prove two requests from one login write one row.
2. **`AuthTime` absent or zero** on a verifier that does not populate it (mocks, older tokens) —
   must not write a login dated 1970, and must not write one on every request as a result.
3. **Audit failure breaking auth** — a dead database must not 500 an authenticated request.
4. **PII in `details`** — tokens, emails, and headers pass through here; `audit_redaction.go`
   exists and must be applied to anything new.
5. **Logout is client-assertable** — `POST /auth/logout` is called by the client, so a LOGOUT row
   is an unverified claim; it must be recorded as what it is and never used to infer a session
   ended.

---

### Task 1: Carry `AuthTime` on the verified claims

**Files:**
- Modify: `backend/internal/domain/service/auth_service.go:5-9` (`TokenClaims`)
- Modify: `backend/internal/infrastructure/external/firebase_auth.go:54-70`
- Test: `backend/internal/infrastructure/external/firebase_auth_test.go`

**Interfaces:**
- Produces: `TokenClaims.AuthTime time.Time` — when the user actually authenticated, from the
  Firebase token's `AuthTime` (seconds, Unix). Zero when the verifier does not supply it.

- [ ] **Step 1: Write the failing test** — `TestVerifyIDToken_CarriesAuthTime`: a token whose
      `AuthTime` is a known Unix second yields `claims.AuthTime` equal to that instant in UTC;
      an `AuthTime` of 0 yields the zero `time.Time`, **not** the Unix epoch.
- [ ] **Step 2: Run it, confirm it fails** — field does not exist.
- [ ] **Step 3: Add the field and populate it** in `FirebaseAuthService.VerifyIDToken`.
- [ ] **Step 4: Run tests; run `go build ./...`** — every fake verifier in the tree still compiles
      (adding a field is additive; confirm, do not assume).
- [ ] **Step 5: Commit** `feat(auth): carry AuthTime on verified claims`

---

### Task 2: Record a login once per authentication, not once per request

**Files:**
- Modify: `backend/internal/interfaces/http/middleware/auth.go` (after successful verification)
- Create: `backend/internal/application/service/login_recorder.go`
- Test: `backend/internal/application/service/login_recorder_test.go`

**Interfaces:**
- Consumes: `TokenClaims.AuthTime` (Task 1).
- Produces: `LoginRecorder.RecordIfNew(ctx, userID uuid.UUID, authTime time.Time, ip, ua string)`
  — writes a LOGIN row only when `authTime` differs from the last one recorded for that user.

**Why `AuthTime` and not a timer:** it is the instant Firebase authenticated the user. Every
request in one session carries the same value, so "new login" is an equality check against the
last recorded one — exact, server-side, and not a heuristic window.

- [ ] **Step 1: Write the failing tests.**
      - `TestRecordIfNew_WritesOneRowForManyRequestsOfOneLogin` — three calls, same `authTime`
        → exactly one row. (Review Focus 1.)
      - `TestRecordIfNew_WritesAgainAfterAFreshLogin` — a later `authTime` → a second row.
      - `TestRecordIfNew_IgnoresZeroAuthTime` — zero → **no** row, no epoch-dated row.
        (Review Focus 2.)
      - `TestRecordIfNew_AuditFailureDoesNotPropagate` — a repository returning an error leaves
        `RecordIfNew` returning nothing and logs. (Review Focus 3.)
- [ ] **Step 2: Run them, confirm each fails** for its own reason, not a compile error.
- [ ] **Step 3: Implement `LoginRecorder`.** Last-seen `authTime` per user: read the user's most
      recent LOGIN row via the existing `FindByUserID`; no new table, no new cache. State the
      cost in a comment — one indexed read per request — and whether it needs the Redis that is
      already wired.
- [ ] **Step 4: Run tests; confirm green.**
- [ ] **Step 5: Wire it into `auth.go` after verification succeeds.** The call must not be able
      to return an error into the handler chain.
- [ ] **Step 6: Mutation-verify.** Remove the dedupe and confirm
      `WritesOneRowForManyRequestsOfOneLogin` goes red. Remove the zero-guard and confirm
      `IgnoresZeroAuthTime` goes red. A test that does not go red proves nothing.
- [ ] **Step 7: Commit** `feat(audit): record a login per authentication`

---

### Task 3: Record the rejected-token event under its true name

**Files:**
- Modify: `backend/internal/domain/entity/audit_log.go` (new action constant)
- Modify: `backend/internal/interfaces/http/middleware/auth.go:75-80`
- Test: `backend/internal/interfaces/http/middleware/auth_test.go`

**Interfaces:**
- Produces: `AuditActionTokenRejected AuditAction = "TOKEN_REJECTED"`.

**Naming is the task.** There is no user id on a rejected token, and this is **not** a failed
login — see Global Constraints. A constant called `LOGIN_FAILED` would be a lie that a future
alerting rule would faithfully act on.

- [ ] **Step 1: Write the failing test** — `TestAuthMiddleware_RecordsRejectedToken`: an invalid
      token yields 401 **and** one audit row with action `TOKEN_REJECTED`, a nil user id, and
      **no token material in `details`** (Review Focus 4 — assert the raw token string is absent).
- [ ] **Step 2: Run it, confirm it fails.**
- [ ] **Step 3: Add the constant and the call.** Redact via `audit_redaction.go`.
- [ ] **Step 4: Run tests.**
- [ ] **Step 5: Mutation-verify** — put the raw token into `details` and confirm the test goes red.
- [ ] **Step 6: Commit** `feat(audit): record rejected tokens, named as what they are`

---

### Task 4: Record logout, API-key lifecycle, and tier changes

**Files:**
- Modify: `backend/internal/interfaces/http/handler/` — the logout, API-key, and tier handlers
  (locate each; do not assume a filename)
- Test: the matching `_test.go` beside each

**Interfaces:** consumes the existing `LogLogout`, `LogAPIKeyCreate`, `LogAPIKeyRevoke`,
`LogTierChange` helpers unchanged.

- [ ] **Step 1: Write a failing test per handler** — the action reaches the audit repository with
      the acting user's id. For logout, the test's name and a comment must record that the row is
      a **client assertion**, not proof a session ended (Review Focus 5).
- [ ] **Step 2: Run them, confirm each fails.**
- [ ] **Step 3: Add the calls.**
- [ ] **Step 4: Run tests.**
- [ ] **Step 5: Commit** `feat(audit): record logout, api-key and tier changes`

---

### Task 5: A discovering guard against the defect itself

**Files:**
- Create: `backend/internal/application/service/audit_callers_coverage_test.go`

**The defect this plan fixes was invisible** because a helper with no callers compiles, tests
clean, and reads as a feature. A guard that lists today's helpers cannot catch the next one
added and never called — F73.

- [ ] **Step 1: Write the failing test** — `TestEveryAuditHelperIsCalled`: parse
      `audit_service.go` as an **AST** (not text — the retention guard passed on a commented-out
      registration for exactly that reason, see PR #174), collect every exported `Log*` method on
      `*AuditService`, and assert each is called at least once from a non-test file outside
      `audit_service.go`. Helpers deliberately unused carry an explicit allow-list entry **with a
      reason**, so the exemption is visible rather than silent.
- [ ] **Step 2: Run it. It must fail, listing the helpers still uncalled after Tasks 2-4.**
      That list is the task's own acceptance criterion.
- [ ] **Step 3: Either wire the remaining helper or allow-list it with a reason.** Do not delete a
      helper to make the guard pass without saying so in the commit.
- [ ] **Step 4: Run the whole suite** — `go test -count=1 ./internal/...`
- [ ] **Step 5: Mutation-verify** — add a new uncalled `Log*` helper and confirm the guard goes
      red; comment out an existing call site and confirm it goes red.
- [ ] **Step 6: Commit** `test(audit): guard that every audit helper has a caller`

---

### Task 6: Documentation

- [ ] **Step 1:** `IMPLEMENTATION_LOG.md` — the finding (20 of 22 helpers uncalled), what is now
      recorded, and what the backend **cannot** see.
- [ ] **Step 2:** `docs/SECURITY_CHECKLIST.md` — update the Logging rows; mark failed-password
      visibility as requiring Firebase Identity Platform.
- [ ] **Step 3:** `DECISIONS.md` — ADR for recording a login by `AuthTime` equality.
- [ ] **Step 4:** `future.md` — Firebase auth-log ingestion; alerting on these events.
- [ ] **Step 5:** `verification.md` — append this plan's verification checklist.
- [ ] **Step 6: Commit** `docs: audit coverage`

---

## Verification checklist

- [ ] One login → exactly one LOGIN row, across many requests (mutation-verified).
- [ ] A second authentication → a second row.
- [ ] Zero `AuthTime` → no row, and no epoch-dated row.
- [ ] A failing audit repository does not fail an authenticated request.
- [ ] No token material or unredacted PII in any new `details` payload (mutation-verified).
- [ ] `TOKEN_REJECTED` is not named as a failed login anywhere, including the docs.
- [ ] `TestEveryAuditHelperIsCalled` passes, and its allow-list entries each carry a reason.
- [ ] `go build ./...`, `go vet ./...`, `gofmt -l`, `go test -count=1 ./internal/...` clean.
