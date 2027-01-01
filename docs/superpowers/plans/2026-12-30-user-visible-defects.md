# User-Visible Defects — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the 24 user-visible findings recorded in `docs/OPEN_WORK.md` §1a.

**Architecture:** Four tasks grouped by what a fix touches, not by finding number. Each
task is independently shippable and independently reviewable. Sequenced cheapest-and-most-
visible first, because several of these are a developer-facing embarrassment rather than a
deep defect — a Cancel button that 400s is one line.

**Tech Stack:** Go (chi, pgx), Flutter (Provider), stdlib `testing`, `flutter test`.

**Spec:** `docs/OPEN_WORK.md` §1a, and the three audit files under `.superpowers/sdd/`
(`findings-audit-batch1/2/3.md`) which carry the per-finding evidence. Each finding's row
in `docs/DERIVATION_FINDINGS.md` is the original claim.

## Global Constraints

- **stdlib assertions only in Go — no testify.** `flutter test` for Dart.
- **No attribution or session trailers in commits, under any label.**
- `go build ./... && go vet ./... && go test ./... -count=1` green from `backend/`, and
  `flutter analyze && flutter test` green from `frontend-flutter/`.
- Errors go through `backend/pkg/apierror` — a two-way drift guard fails on an
  undocumented code.
- **Do not change HTTP status codes or the `error.message` field.** The Flutter client
  branches on status (`api_client.dart:113` on 401, seven providers on 503).
  **Correction 2027-01-01: the second half of this constraint was false.** It used to read
  "and renders `error['message']`". No provider does. `api_client.dart:139-142` collapses
  500/502/503 to the literal `'Server error. Please try again later.'` and discards the
  response body. The status is a contract; the server's message reaches no user, so no
  server-side wording change can be relied on to inform anyone.
- Guards must DISCOVER their subject and `t.Fatalf` on an empty subject set.
- Mutation testing on every behavioural change, each still compiling, each with a negative
  control that stays green.
- **Ignore IDE/LSP diagnostics** — `cmd/server` and the router tests emit phantom errors.

## Review Focus

- A response field added for the client but never read by it, or read under a different
  key — F38 is exactly this defect and the fix must not reintroduce its shape elsewhere.
- A Flutter fix that passes `flutter test` but cannot work at runtime because the provider
  it reads is not the provider the screen writes (F50's shape).
- A "fixed" state field that no endpoint populates — F49 is this, and adding the client
  side without the server side reproduces it.
- Money changes that alter a published figure without a migration or a recomputation path:
  the ledger is rebuilt every sync, so a derivation change silently restates history.
- Anything that makes an empty state look like a real zero. Several of these findings are
  *hardcoded zeros presented as measurements* (F67), which is worse than a blank.

---

### Task 1: The sync lifecycle the user actually watches

**Findings:** F38, F49, F37, F48, F36, F50

**Files:** `backend/internal/interfaces/http/handler/queue_sync.go`,
`backend/internal/interfaces/http/handler/app.go`;
`frontend-flutter/lib/services/sync_status_service.dart`,
`lib/providers/sync_status_provider.dart`, `lib/models/app_model.dart`,
`lib/screens/shared/data_loading_mixin.dart`, `lib/screens/dashboard/dashboard_screen.dart`.

**Why first.** Highest visibility per line changed, and the six interlock: they are all
"the client cannot tell what the sync is doing". F38 is a one-word key mismatch.

- [ ] **Step 1: F38 — the key mismatch.** `EnqueueSync` responds `"job_id"`;
      `SyncJob.fromJson` reads `json['id']`. Decide which side changes and say why —
      the response shape is public-ish, the client is not. Write a test that fails on
      the current pairing before fixing it.
- [ ] **Step 2: F49 — the always-green badge.** `app_model.dart` defaults `syncStatus`
      to `'synced'` and `lastSyncAt` to null when the keys are absent, and **no endpoint
      emits either**. Populate them server-side from the latest `sync_jobs` row for the
      app. A default that invents a healthy state is the defect; removing the default
      without a writer only moves it.
- [ ] **Step 3: F37 — finish is an absence.** The provider only distinguishes
      "has a processing job". Carry the terminal outcome (completed / failed / cancelled /
      partial_failure) to the client and render it.
- [ ] **Step 4: F48 — the auto-reload that cannot fire.** `_onSyncStatusChanged` nulls
      `_lastLoadedAt`; `_evaluateAndLoad` requires it non-null for `isStale`. Fix the
      guard, with a widget test that proves a finished sync triggers a reload.
- [ ] **Step 5: F36 — progress fields.** `jobToJSON` emits neither `current_wave` nor
      `progress_pct` while the client parses both. Either emit them from the Redis overlay
      or stop the client pretending to read them — decide, and record which.
- [ ] **Step 6: F50 — the silent revert.** The Dashboard chip writes
      `DashboardProvider.setSelectedApp`; the refresh gate reads
      `AppsProvider.selectedAppId`. One of those is wrong. Fix it so the selection the
      user sees is the selection the gate reloads against.
- [ ] **Step 7: Verify, mutate, commit.** Mutations: revert the F38 key → its test fails;
      remove the server-side `sync_status` writer → F49's test fails naming it.

### Task 2: Figures that are not measurements

**Findings:** F67, F68, F64, F58, F62, F63

**Files:** the fee/reconciliation handlers and services; the activation report handler;
the Flutter export path.

**Why these together.** Each presents something as a measured figure when it is a
constant, a tautology, or silently incomplete. That is a trust defect, not a cosmetic one.

- [ ] **Step 1: F67 — `TaxOnFeesCents` has no writer.** Every "tax on fees" figure is a
      hardcoded zero. Either populate it or stop displaying it; a zero that means
      "unknown" is the worst of the three options. Record which you chose.
- [ ] **Step 2: F68 — the tautological reconciliation.** `ProcessingFeeCents` is defined
      as the remainder the check then "verifies". State in the fix what the check can and
      cannot prove, and make it prove something or stop claiming to.
- [ ] **Step 3: F64 — the Fee Guard's circular expectation.** The expected rate is derived
      from the observed rate, so a consistent overcharge at a legal-looking rate is
      undetectable. Give it an independent expectation.
- [ ] **Step 4: F58 — the dropped month.** The Ledger Reconciliation report silently omits
      a month whose query failed. The one report whose job is proving the money adds up
      must not quietly shrink its own range; surface the failure.
- [ ] **Step 5: F62 — the inert date picker.** The Activation report sends query params the
      handler never reads. Wire them or remove the control.
- [ ] **Step 6: F63 — CSV export is web-only.** Elsewhere it fetches the file and discards
      it with a generic error. Fix or disable with an honest message.
- [ ] **Step 7: Verify, mutate, commit.**

### Task 3: Plans, tiers and what a customer was charged

**Findings:** F29, F47, F66, F21, F28, F31

**Files:** the plan/tier gates, `users` / `organization` plan columns, the tiers endpoint
and its Flutter consumer, the earnings/fee calculator, Payout History.

**Why these together.** All concern what plan someone is on and what that entitles them
to. F29 and F47 are the two that can take money and not deliver.

- [ ] **Step 1: F29 — the upgrade that grants nothing.** A paid upgrade writes
      `user.PlanTier`; every org-scoped gate reads `organization.PlanTier`. **Confirm the
      payment path before changing anything** and treat a wrong fix here as worse than the
      defect.
- [ ] **Step 2: F47 — STARTER cannot be recorded.** The `users.plan_tier` CHECK allows only
      FREE/PRO. A schema change — **confirm with the operator before writing the
      migration** (CLAUDE.md §6).
- [ ] **Step 3: F66 — tiers render as 0%.** `GET /api/v1/tiers` and the client disagree on
      field names. Fix, and add the kind of guard that would have caught it.
- [ ] **Step 4: F21 — the mock tier fallback.** Static mock revenue-share tiers still back
      an empty live set, shown as the user's own tier.
- [ ] **Step 5: F28 — `PlanName` never populated**, so MRR-by-Plan renders one unnamed
      bucket and `?plan=` filters nothing.
- [ ] **Step 6: F31 — Payout History is permanently empty**; `EarningsStatusPaidOut` has no
      writer.
- [ ] **Step 7: Verify, mutate, commit.**

### Task 4: Numbers that are wrong, not missing

**Findings:** F16, F22, F27, F30, F35, F57

**Files:** the MRR/plan-price derivation, the dashboard MRR aggregation, the
native-currency report path, the shared degradation widget.

**Why last.** These change published figures. The ledger is rebuilt from transactions on
every sync, so a derivation change restates history the next time a sync runs — which is
the right behaviour, and exactly why it must be deliberate rather than incidental.

- [ ] **Step 1: F16 and F30 together** — "base price" is the last charge amount, so a
      prorated or refund-adjusted charge becomes the subscription's permanent plan price
      and silently renames a developer's plan label. They are one defect seen twice.
- [ ] **Step 2: F22 — the MRR that is in one total and not the others.** A 90+-days-past-due
      subscription with `Status=ACTIVE` counts in `TotalMRRCents` but in neither the
      at-risk nor the churned figure, so the three do not reconcile.
- [ ] **Step 3: F27 — mixed currencies summed under one arbitrary label.** Decide: refuse,
      convert, or split. State which and why, per `docs/derivations/money-and-currency.md`.
- [ ] **Step 4: F35 — no freshness signal.** No "as of" date anywhere, so a three-day-old
      snapshot is indistinguishable from a fresh one. This is the finding that makes the
      other three survivable: a wrong number with a visible date is a bug report, a wrong
      number with no date is a trust problem.
- [ ] **Step 5: F57 — the false "retrying automatically".** 24 of 25 report screens show it
      with no timer behind it.
- [ ] **Step 6: Verify, mutate, commit.** Any changed figure needs a stated recomputation
      path — what a user sees before and after the next sync.
