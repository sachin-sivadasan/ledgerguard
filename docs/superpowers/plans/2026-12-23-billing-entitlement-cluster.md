# Billing & Entitlement Cluster Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the six remaining billing findings so that a user's plan tier is reported truthfully, enforced server-side, and the documentation stops describing features that do not exist.

**Architecture:** Four of the six are mechanical: a wrong client-side default, a missing server-side tier check, an indistinguishable webhook exit, and three stale ADRs. The other two (F103, F104) are shipped surfaces with no implementation behind them. Both are **planned features**, confirmed 2026-12-23 — so neither is deleted and neither is built here; each is made to stop implying it works.

**Tech Stack:** Go 1.25 (chi, pgx), Flutter (Provider in `frontend-flutter/`, Bloc in the stale `frontend/app/`), PostgreSQL.

**Spec:** `docs/DERIVATION_FINDINGS.md` rows F101, F103, F104, F108, F109, F110.

## Global Constraints

- **One commit per finding.** Any single fix must be revertible without taking the others.
- **Plan tiers are exactly `FREE`, `STARTER`, `PRO`** (`valueobject/plan_tier.go:6-8`). `ENTERPRISE` appears in ADR-017/018 and in neither the enum nor either CHECK constraint — do not introduce it.
- **No new migrations.** 000045–000051 are still unexecuted against any database; a 000052 stacks on seven untested ones. Anything needing a column is deferred and recorded, not written.
- **`frontend-flutter/` is the live app.** `frontend/app/` (Bloc) is stale and not deployed, but F110 names a site in it; fix both and say which is live.
- **Every behavioural change is mutation-verified** — break the fix, confirm the test fails for its stated reason, restore.
- **No `Co-Authored-By` beyond the configured attribution line.**

## Review Focus

Failure modes the findings imply that no task's primary assertion would otherwise catch:

1. **A FREE org calling `/metrics/aggregate` directly** (curl, not the app) — must get 402/403, not a portfolio. *Pinned in Task 2.*
2. **An org-less user on `/metrics/aggregate`** — `OrgContextMW` is conditional in the router; with no org in context the gate must fail closed, not open. *Pinned in Task 2.*
3. **A `plan_tier` of `""` vs absent** — `?? 'STARTER'` only catches null; an empty string parses as an unknown tier. *Pinned in Task 1.*
4. **A payment-level Razorpay event with no `subscription` key** (`payment.captured`, `refund.created`) — must be logged as unhandled-by-type, not as "subscription not found". *Pinned in Task 3.*
5. **A PRO org whose subscription later HALTs** — entitlement reads from `users.plan_tier`, not from billing status, so the gate in Task 2 keeps passing. Record the coupling; do not silently change it.

---

### Task 1: F110 — a missing plan tier defaults to FREE

**Files:**
- Modify: `frontend-flutter/lib/screens/onboarding/connect_shopify_screen.dart:472`
- Modify: `frontend/app/lib/data/repositories/api_user_profile_repository.dart:59`
- Test: `frontend-flutter/test/models/plan_tier_default_test.dart` (create)

**Interfaces:**
- Produces: nothing other tasks consume.

- [ ] **Step 1: Write the failing test**

Assert that a profile payload with `plan_tier` absent, null, and `""` all yield `FREE`, and that an unrecognised value does **not** yield a paid tier.

- [ ] **Step 2: Run it and see it fail**

Run: `cd frontend-flutter && flutter test test/models/plan_tier_default_test.dart`
Expected: FAIL — the default is `STARTER`.

- [ ] **Step 3: Change both defaults to `FREE`**

In `connect_shopify_screen.dart` the default is interpolated into user-facing copy (`'Your ${...planTier ?? "STARTER"} plan allows $maxApps app...'`); in `api_user_profile_repository.dart` it is the argument to `PlanTier.fromString`. Treat empty string as absent in both.

- [ ] **Step 4: Run the test and the suite**

Run: `cd frontend-flutter && flutter test && flutter analyze`
Expected: PASS, analyze clean.

- [ ] **Step 5: Mutation-verify**

Restore `STARTER` in each site in turn; confirm the test fails naming the paid tier. Restore the fix.

- [ ] **Step 6: Commit** — `fix(flutter): a missing plan tier is FREE, not STARTER (F110)`

---

### Task 2: F101 — enforce the PRO portfolio gate server-side

**Files:**
- Modify: `backend/internal/interfaces/http/handler/metrics.go` (`GetAggregateMetrics`, from line 421)
- Test: `backend/internal/interfaces/http/handler/metrics_aggregate_gate_test.go` (create)

**Interfaces:**
- Consumes: `middleware.OrgFromContext(ctx) *entity.Organization`, `entity.Organization.PlanTier`, `valueobject.PlanTierPro`. `OrgContextMW` is already applied to this route (`router.go:228-234`), so the org is available.
- Produces: nothing other tasks consume.

- [ ] **Step 1: Write the failing tests**

Four cases, each asserting a status code: a PRO org gets 200; a FREE org gets **402**; a STARTER org gets 402; **no org in context** gets 402. The FREE case must also assert the body carries no `total_mrr_cents`.

- [ ] **Step 2: Run them and see the three refusals fail**

Run: `cd backend && go test ./internal/interfaces/http/handler/ -run AggregateGate -v`
Expected: FAIL — every tier currently gets 200.

- [ ] **Step 3: Add the gate after the partner-account resolution and before the aggregator call**

402 Payment Required, matching the existing plan-refusal convention (`org_handler.go` uses 402 for `ErrMemberLimitReached`). Fail closed when the org is absent: the middleware is conditional in the router, so a nil org means "cannot establish entitlement", not "allowed".

- [ ] **Step 4: Run the tests and the package**

Run: `cd backend && go test ./internal/interfaces/http/handler/`
Expected: PASS.

- [ ] **Step 5: Mutation-verify**

Invert the tier comparison, then remove the nil-org branch; confirm each fails its own case. Restore.

- [ ] **Step 6: Commit** — `fix(api): the PRO portfolio view was gated in the client only (F101)`

---

### Task 3: F108 — a payment-level event is not a missing subscription

**Files:**
- Modify: `backend/internal/application/service/billing_service.go` (`HandleWebhookEvent`, from line 199)
- Test: `backend/internal/application/service/billing_payment_events_test.go` (create)
- Modify: `future.md` (record the refund-recording half)

**Interfaces:**
- Consumes: `RazorpayWebhookPayload.Event`, `RazorpaySubscriptionPayload`.
- Produces: nothing other tasks consume.

**Scope note:** This task fixes the *structural* half only. Recording refunds needs a column or table, which Global Constraints forbid; Step 5 records that.

- [ ] **Step 1: Write the failing test**

Send `refund.created` and `payment.captured` bodies — correctly signed, with a `payload` carrying **no `subscription` key**. Assert the repository's `FindByRazorpaySubscriptionID` is **never called**, and that the log names the event type as unhandled. Then assert the existing five subscription events still route (regression guard).

- [ ] **Step 2: Run it and see it fail**

Run: `cd backend && go test ./internal/application/service/ -run PaymentEvents -v`
Expected: FAIL — the lookup runs with an empty id and the service exits at "Billing subscription not found".

- [ ] **Step 3: Route on `event.Event` before unmarshalling the subscription**

The five subscription events keep their current path. Anything else logs at Warn naming the event and returns, without a lookup — so "we do not handle this event type" stops being indistinguishable from "that subscription does not exist".

- [ ] **Step 4: Run the tests and the package**

Run: `cd backend && go test ./internal/application/service/`
Expected: PASS.

- [ ] **Step 5: Record the unfixed half in `future.md`**

Refunds and chargebacks are still not *recorded*: no column, no table, no entity field. State what a fix needs (a `billing_refunds` table or a status on the subscription), and that it waits on migrations 000045–000051 executing.

- [ ] **Step 6: Mutation-verify**

Move the subscription unmarshal back above the switch; confirm the test fails naming the lookup. Restore.

- [ ] **Step 7: Commit** — `fix(billing): a payment-level event is no longer reported as a missing subscription (F108)`

---

### Task 4: F103 — a shipped endpoint permanently serving an empty table

**Decision taken 2026-12-23:** AI daily insights are a **planned feature**, so the endpoint
stays. It must stop implying the feature works. `NewAIInsightService` has five call sites, all
in its own test file; `InsightHandler` is constructed and `GET /apps/{appID}/insights/daily` is
routed, reading `daily_insight` — whose only writer tree-wide is that never-constructed
service. Today it answers 200 with nothing, which reads as "no insights today" rather than "this
does not run yet".

**Safe to change:** `InsightsService.fetchInsights` already catches every `DioException` and
returns `[]`, so a 501 renders exactly as today's empty list — no new error surface.

**Files:**
- Modify: `backend/internal/interfaces/http/handler/insight.go` (`GetDailyInsight`)
- Test: `backend/internal/interfaces/http/handler/insight_unimplemented_test.go` (create)
- Test: `frontend-flutter/test/services/insights_501_test.dart` (create)

**Interfaces:**
- Consumes: nothing from earlier tasks.
- Produces: nothing later tasks consume.

- [ ] **Step 1: Write the failing tests**

Backend: `GetDailyInsight` answers **501** with a body naming that daily insights are not yet
generated, and does **not** query the repository. Flutter: a 501 from this endpoint yields `[]`
from `fetchInsights`, not a thrown error — the guard that this change is invisible to the UI.

- [ ] **Step 2: Run them and see the backend one fail**

Run: `cd backend && go test ./internal/interfaces/http/handler/ -run InsightUnimplemented -v`
Expected: FAIL — it currently answers 200.

- [ ] **Step 3: Return 501 until the writer exists**

Keep the handler and the route. The response explains that insights are not yet generated, and
the condition is the absence of a writer — not a config flag, since nothing configures it. Leave
a comment naming `NewAIInsightService` as the thing that must be constructed for this to become
200 again.

- [ ] **Step 4: Run both suites**

Run: `cd backend && go test ./internal/interfaces/http/handler/` and
`cd frontend-flutter && flutter test test/services/insights_501_test.dart`
Expected: PASS.

- [ ] **Step 5: Mutation-verify**

Restore the 200 path; confirm the backend test fails naming the status. Restore.

- [ ] **Step 6: Commit** — `fix(api): daily insights answered 200 with nothing; it is not implemented (F103)`

### Task 5: F104 — `CanUseSSO` gates nothing

**Decision taken 2026-12-23:** SSO is a **planned feature** (ADR-034 point 9), so `CanUseSSO`
stays. What must not stay is the impression that a gate is live: the predicate has zero call
sites, and `organizations.sso_provider` / `sso_config` are carried through the repository and
assigned by nothing — no handler, no service, no request body.

No migration (Global Constraints), so the columns stay as-is.

**Files:**
- Modify: `backend/internal/domain/entity/organization.go:53-56`
- Test: `backend/internal/domain/entity/organization_sso_test.go` (create)

**Interfaces:**
- Consumes: nothing. Its ADR status correction lands in Task 6.

- [ ] **Step 1: Write the test**

Assert `CanUseSSO` is true for PRO and false for FREE and STARTER — so that when SSO ships, the
predicate it will use already has its behaviour pinned. The test's own comment records that it
has no production caller yet, and that this is the gate SSO is expected to use.

- [ ] **Step 2: Run it**

Run: `cd backend && go test ./internal/domain/entity/ -run SSO -v`
Expected: PASS — it pins current behaviour; it fails only if the tier logic changes.

- [ ] **Step 3: Document the predicate as unshipped at its definition**

A doc comment naming that nothing calls it, that the two columns are written by nothing, and
which ADR it belongs to — so the next reader does not assume SSO is enforced.

- [ ] **Step 4: Commit** — `docs(billing): CanUseSSO has no caller and SSO is unshipped (F104)`

### Task 6: F109 — three billing ADRs describe code that does not exist

**Files:**
- Modify: `DECISIONS.md:359-389` (ADR-017), `:390-414` (ADR-018), `:416-437` (ADR-019)
- Test: `backend/internal/domain/valueobject/plan_tier_test.go` (extend — guard the tier set)

**Interfaces:**
- Consumes: Task 4's and Task 5's decisions, if those land first — ADR-018 names chat and API-key gating, ADR-034 names SSO.

- [ ] **Step 1: Write the failing test**

Guard that the tier set is exactly `FREE`, `STARTER`, `PRO` and that `ENTERPRISE` is not valid — so an ADR naming it cannot quietly become true in code without this failing.

- [ ] **Step 2: Run it**

Run: `cd backend && go test ./internal/domain/valueobject/ -run PlanTier -v`
Expected: PASS (the guard records current truth; it fails only on a future change).

- [ ] **Step 3: Correct the three ADRs in place**

Each keeps its decision and gains a dated **Status: Accepted, partly unimplemented** block naming precisely what does not exist: ADR-017's Stripe choice and `plans`/`plan_features` tables (in no migration, never superseded by ADR-020); ADR-018's 14-day trial, `EXPIRED` tier, read-only mode, and PRO-gating for chat/API keys/Slack/export (`/chat` and `/api-keys` take `AuthMW` alone, `router.go:507-524`); ADR-019's daily past-due downgrade cron (no cron, no past-due query). Both ADR-017 and ADR-018 name `ENTERPRISE`, absent from the enum and both CHECK constraints.

Correct in place with a dated note rather than rewriting — the history of what was believed is the useful part.

- [ ] **Step 4: Commit** — `docs: three billing ADRs described code that does not exist (F109)`

---

## Self-Review

**1. Spec coverage.** F101 → Task 2. F103 → Task 4. F104 → Task 5. F108 → Task 3 (structural half; recording half recorded in `future.md`). F109 → Task 6. F110 → Task 1. No row unaddressed.

**2. Step scan.** Tasks 4 and 5 deliberately stop at the decision; their later steps would be guesses. Every other step names a file, a command, or an assertion.

**3. Type consistency.** `valueobject.PlanTierPro`, `middleware.OrgFromContext`, `entity.Organization.PlanTier`, `RazorpayWebhookPayload.Event`, `FindByRazorpaySubscriptionID` all verified against the source before writing.

**4. Review Focus.** Five failure modes listed; each is pinned to a task (1, 2×2, 3) except #5, which is recorded rather than tested because changing it is a product decision about whether entitlement follows billing status.

**5. Proportion.** Six tasks, ~170 lines, against six spec rows and roughly 120 lines of code change. Two tasks are shorter than the others because they are blocked on a decision, not because they are underspecified.
