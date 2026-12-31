# Open work — the standing inventory

**Generated:** 2026-12-30. **How to regenerate:** this file is a snapshot, not a live
query — it rots the moment code changes underneath it. To refresh it:
1. Re-walk every 🔴 OPEN / 🟡 PARTIAL row in `docs/DERIVATION_FINDINGS.md` (see that
   file's "Status convention" section) and re-verify each against the current code —
   don't trust the prose, re-run the grep/read the file/line it cites.
2. Re-check the "Built but not wired, or blocked" section below the same way: each
   item names a concrete file/symbol to grep for.
3. Re-read `future.md`'s "decided and parked" entries (search `defer`/`parked`) for
   new ones, and re-check SECURITY_CHECKLIST.md for newly-blocked items.
4. Update the counts in this file's own headings and the date above.

This file answers one question: **what is unfinished, and what should I do next?**
It does not replace `docs/DERIVATION_FINDINGS.md` (the full evidence trail for every
finding ever logged, fixed or not) or `future.md` (the backlog of unbuilt features) —
it is the index that sits on top of both, plus the one category neither file tracks
well: work that is built but not wired up.

---

## 1. Findings still open or partially fixed (30: 16 OPEN, 14 PARTIAL)

Source: a 2026-12-30 audit of the 64 `docs/DERIVATION_FINDINGS.md` rows that had no
resolution marker, recorded in `.superpowers/sdd/findings-audit-batch{1,2,3}.md` and
now reflected as 🔴/🟡/✅/⚪ tags in that file itself. Every row below links to its
full finding by ID — look it up in `docs/DERIVATION_FINDINGS.md` (Ctrl-F the ID) for
the file/line evidence; this table only gives the one-line "what's wrong now."

F36, F37, F38, F48, F49 and F50 — Task 1 of
`docs/superpowers/plans/2026-12-30-user-visible-defects.md` ("the sync lifecycle the
user actually watches") — were fixed 2026-12-30 and moved out of this section; their
Status cells and fix evidence are now in `docs/DERIVATION_FINDINGS.md` (✅ **FIXED**
2026-12-30, Task 1).

F67, F68, F64, F58, F62 and F63 — Task 2 of the same plan ("figures that are not
measurements") — were fixed 2026-12-30 and moved out of this section; their Status
cells and fix evidence are now in `docs/DERIVATION_FINDINGS.md` (✅ **FIXED**
2026-12-30, Task 2). F63 was partially stale: the "generic error, undocumented"
half of its claim was already false (every CSV-export screen already shows a named
"CSV export is only available on the web app." message) — the real remaining
defect, confirmed and fixed, was that no provider passed a cancel token to
`fetchCsvBytes`.

F29, F47 and F66 — Task 3 of the same plan ("plans, tiers and what a customer was
charged") — were fixed 2026-12-30 and moved out of this section; their Status cells
and fix evidence are now in `docs/DERIVATION_FINDINGS.md` (✅ **FIXED** 2026-12-30,
Task 3). F28 is only partially fixed by the same task (MRR-by-Plan and
Retention-by-Plan no longer render one unnamed bucket; `?plan=` filtering and the
Flutter plan-filter dropdown are still broken — see its row below). F21 was
re-verified and found already safe (no code change): the one remaining consumer of
the static-tier fallback (`EarningsProvider.tiers`, read only by the Earnings
screen's generic "Revenue Share Tiers" schedule card) never labels the fallback as
the reader's own tier — that half of F21 was already closed by an earlier fix
(F143) before this task started. F31 is unchanged: `future.md`'s own "Reports —
Payout History PAID_OUT not populated" entry explicitly flags its fix (a
time-derived third earnings status, `paidOutDate = availableDate + PayoutDelayDays`)
as needing owner confirmation before altering earnings/rebuild logic (CLAUDE.md §6),
so it was not attempted this round — see the task report for detail.

F16 and F30 — Task 4 of the same plan ("numbers that are wrong, not missing") — were
fixed 2026-12-30 and moved out of this section; their Status cells and fix evidence are
now in `docs/DERIVATION_FINDINGS.md` (✅ **FIXED** 2026-12-30, Task 4). **F22 was never a
user-visible defect** and was never in this section's table to begin with — a 2026-12-30
re-review of the same task traced `TotalMRRCents`'s one caller (`SyncResult`, discarded
by `SyncHandler.SyncApp`) and found zero migration columns and zero
`frontend-flutter`/`total_mrr` references for it; `handler/metrics.go`'s
`total_mrr_cents` field is a different value (summed from `ActiveMRRCents`, which already
excluded CHURNED before this task) and never carried this bug. The fix is kept (internal
consistency, harmless) but is now filed in `docs/DERIVATION_FINDINGS.md`'s S3 section
(operability/dead-code), not as a user-visible fix — see that file's F22 row, which
records that it was corrected twice before this and says why. F27 and F35 are
only partially fixed by the same task: F27's refusal only covers the MRR and Earnings
reports (the two endpoints `money-and-currency.md` had already diagnosed as the specific
native/converted asymmetry), not the ~14 other report handlers that sum+mislabel a mixed
set with no check at all; F35's `as_of` field reaches the MRR/Earnings/Metrics endpoints
but nothing in `frontend-flutter` renders it yet, and the other ~20 report endpoints carry
no freshness field. F57 is unchanged by this task's scope decision: the message is now
honest (only the Dashboard's real timer gets to claim automatic retry), but building real
timers for the other 24 screens, and the separate "`!hasApps` checked before
`isServiceUnavailable`" masking defect, were both out of scope — see the task report.

### 1a. User-visible — a developer using the product sees this (7)

| ID | Status | What's wrong right now |
|---|---|---|
| F21 | 🟡 PARTIAL | Earnings/fee calculator still falls back to static mock revenue-share tiers when live tiers are empty (the "shown as *your* tier" half is fixed; the raw fallback display isn't). |
| F27 | 🟡 PARTIAL | MRR and Earnings reports now 503 on a genuinely mixed-currency native set (fixed 2026-12-30, Task 4); ~14 other report handlers still sum mixed currencies and label the total arbitrarily — no check exists on those paths at all. |
| F28 | 🟡 PARTIAL | `PlanName` is never populated from live Partner-API data (the API exposes no plan-name field at all, confirmed). MRR-by-Plan and Retention-by-Plan were fixed 2026-12-30 (Task 3) by grouping via the existing price-tier pseudo-label system instead of the raw field — same as Active Customers/Customer Insights/Subscriptions already did. Still open: `?plan=`/`segment=plan:<name>` filtering (SQL-level, compares the raw empty field) and the Flutter subscriptions-screen plan-filter dropdown (reads raw `planName` off the list JSON, so it's always empty on live data) — both need the labeler applied at the repository/serialization layer, not attempted this round. |
| F31 | 🟡 PARTIAL | Payout History still ships permanently empty — `EarningsStatusPaidOut` has no writer anywhere. (`nextPayoutDate` itself is fixed, see F69.) Fix requires altering earnings/rebuild logic (a time-derived PAID_OUT state) — `future.md` flags this as needing owner confirmation per CLAUDE.md §6; not attempted 2026-12-30 (Task 3). |
| F35 | 🟡 PARTIAL | Backend KPI endpoints (`/metrics`, `/metrics/latest`) now carry an `as_of` freshness date (fixed 2026-12-30, Task 4), sourced from the snapshot's own date, not "now". Not yet rendered anywhere in `frontend-flutter`, and the ~20 other report endpoints still carry no freshness field. |
| F16b | 🔴 OPEN | **Churn report overstates "MRR Lost" permanently for a downgrade-then-cancel store.** F16's fix makes `BasePriceCents` the modal positive recurring amount, breaking a frequency tie toward the HIGHER amount. A store that billed its new lower price exactly once after a downgrade and then cancelled ties 1-vs-1 forever (the rebuild replays its full history every sync, and no third charge is coming), so the stale pre-downgrade price is frozen. `MRRCents()` returns it (`entity/subscription.go:281`) and the Churn report publishes it as MRR Lost per store, sorted by it (`handler/churn_handler.go:181`, `:214`). Not fixable by a better tiebreak — the Partner API exposes no proration field, so the downgrade and the prorated-charge cases are indistinguishable by amount. Fix = decide whether a CHURNED store's price should be the last one in force rather than the modal one (a reporting-semantics change). Found by re-review of `6e0ee61`, 2026-12-31. |
| F57 | 🟡 PARTIAL | `LgServiceUnavailable`'s message is now honest (fixed 2026-12-30, Task 4): only the Dashboard — the one screen with a real retry `Timer` — claims "Retrying automatically…"; the other 24 report screens say "Tap Retry to try again." Still open: those 24 screens have no real auto-retry timer (a 503 just sits until the user taps), and all 25 screens still check "no apps" before the 503 state, so an outage can render as an empty state instead of this widget. |

### 1b. Operator-visible — operability, observability, silent outages (16)

| ID | Status | What's wrong right now |
|---|---|---|
| F23 | 🟡 PARTIAL | Today's snapshot still has three writers with different windows and last-writer-wins; no longer leaves a stale row after the nightly catch-up, but the redundant write is still there. |
| F26 | 🔴 OPEN | The webhook reinstall handler still unconditionally sets risk to SAFE (bypassing the classifier) — latent only because those routes are gated off by default (`WEBHOOK_VERIFY_MODE=off`). |
| F39 | 🟡 PARTIAL | Recovery's rebuilt payload still drops `RequestID` (no field exists to carry it); `LookbackDays` is now carried correctly. |
| F40 | 🟡 PARTIAL | Sync waves 2/3 still have no empty-wave guard and no unique index against duplicate active jobs — only Wave 1 is guarded. |
| F42 | 🔴 OPEN | `POST /api/v1/auth/logout` is never called by the client — server-side token revocation guarantees nothing in practice. |
| F43 | 🟡 PARTIAL | Panics still bypass the structured logger (`Recoverer` registered before `RequestID`); two plaintext-email log sites remain. |
| F45 | 🔴 OPEN | No `max-size`/`max-file` on any container log in the shared Hetzner compose file — logs can fill the box's disk. |
| F52 | 🔴 OPEN | **`/health` panics into a bare 500 when Postgres is unreachable** — a typed-nil `*PostgresDB` makes the "not configured" branch unreachable, and the test that should catch it passes an untyped nil. |
| F53 | 🔴 OPEN | **A missing `ENCRYPTION_MASTER_KEY` silently removes 56 routes** (the whole `/apps` subtree) with no log line; the client renders the resulting 404s as "Connect Your First App." |
| F54 | 🔴 OPEN | A nil push provider is dereferenced every tick; the panic is recovered silently (Error-level log only) — push notifications stop entirely with `/health` staying green. |
| F55 | 🔴 OPEN | `Config.Validate()`/`HasCriticalWarnings()` are never called outside tests — an operator boots with a critical misconfiguration and sees no warning. (`future.md` corrected, see below.) |
| F56 | 🔴 OPEN | 29 handler files answer an internal error with 503, 25 with 500, 5 with both — chronological, not principled; an outage's HTTP code depends on which line hit the error. |
| F60 | 🔴 OPEN | Report paging is in-memory: every page fetches and KPI-recomputes the full result set — page 40 costs the same as page 1, on 7 report handlers. |
| F82 | 🟡 PARTIAL | Transaction tenancy now has a server-side filter on the payload's own app GID (fixed), but still no `partner_app_gid` column — a bug in that filter would leave no stored column to audit or detect it. |
| F120 | 🟡 PARTIAL | `TrackingEnabled` stops the sync paths but not `NotificationScheduler`'s daily summary — an app with tracking off still gets nightly emails. |
| F140 | 🟡 PARTIAL | `waitForChildren` now has a deadline and logs errors (fixed); a `MarkStarted` write failure still leaves a job row permanently `pending`, visible in no queue. |

### 1c. Internal / dead code / doc drift — no live symptom today (7)

| ID | Status | What's wrong right now |
|---|---|---|
| F65 | 🔴 OPEN | `FeeVerificationService.VerifyTransaction` — the only code that checks a transaction against its stored fee entitlement — has zero production callers. |
| F44 | 🟡 PARTIAL | Two of four `Transaction` carrier fields (`SubscriptionStatus`, `SubscriptionPeriodEnd`) are still never requested from the Partner API; their "prefer Shopify's value" branches are dead. |
| F59 | 🔴 OPEN | `DECISIONS.md` ADR-042 still reads "Accepted" describing shell-only 503 handling; the actual code handles 503 per-screen in ~110 places, and the API client still collapses 500/502/503 into one message. |
| F61 | 🔴 OPEN | The report catalog's only "Coming soon" gate is `route != null`, not whether the backend/data actually works — hand-maintained, drifts silently. |
| F46 | 🔴 OPEN | `export_handler.go` (`ExportHandler`/3 methods) is dead code — no `/export` route and no handler field exist anywhere it could be reached. |
| F85 | 🔴 OPEN | `DECISIONS.md` ADR-033 still reads "Accepted" for a re-parenting mechanism migration 000048 removed; a deleted-and-recreated app's transactions have no re-parenting path and the doc claims otherwise. |
| F133 | 🔴 OPEN | Documents a real constraint, not a defect: the ledger rebuild cannot know subscription status by construction (the Partner API's `AppSubscriptionSale` carries no status field) — status-aware logic must live in `ApplyEventStatus`, never the rebuild. Listed here so nobody "discovers" it as a new bug. |

---

## 2. Built but not wired, or blocked (7)

Tracked only in chat and `future.md` before this file. Each verified against the code
on 2026-12-30, not transcribed from memory.

| Item | State | Evidence |
|---|---|---|
| **Least-privilege Postgres role** | Blocked on the Hetzner host rebuild (step 4 of the six-step recovery plan) — and it in turn blocks audit-log immutability, since the app currently connects as the Postgres cluster superuser and no in-database control can bind it until that changes. | `docs/SECURITY_CHECKLIST.md:35,46`; `DECISIONS.md:2065-2066` |
| **Hetzner half of the local-logging stack** | The local rehearsal (store, shipper, retention, MCP access) is built and merged to `main` (commits `3a53721`, `8f60fc6`, `c8af5ab`, `c3802df`). The Hetzner-deployed shipper/tunnel/MCP registration are still unbuilt. | `docs/derivations/logging-and-log-search.md:29,238-256` ("Verified absent (Hetzner, still true 2026-12-29)") |
| **AI insights endpoint** | `GET /apps/{appID}/insights/daily` is routed and answers `501` ("Insights are generated daily after your first sync") by design (ADR-061) — but nothing implements the generator that would make that true; `InsightHandler.WithGenerator()` is never called. | `backend/internal/interfaces/http/handler/insight.go:21-29,69`; F103 in `docs/DERIVATION_FINDINGS.md` |
| **Chat `sync` module** | `internal/chat/modules/sync/` exists, has tests, and its ownership gate was fixed (F72) — but it is still not among the six modules `main.go` registers (`apps`, `risk`, `subscriptions`, `metrics`, `store_health`, `earnings`). Whoever wires it up inherits the gate already built. | `backend/cmd/server/main.go` module registration; CLAUDE.md §12; F72 |
| **Dead `internal/revenue_api/.../router.go`** | Defines a full chi router (API keys, subscription/usage status, GraphQL) that `main.go` never calls — it constructs `router.New`/`router.NewHealthOnly` from `internal/interfaces/http/router` instead. The live Revenue API handlers are mounted there, under different paths, by a different router entirely. This file is pure duplication; nothing currently reaches it. | `backend/internal/revenue_api/interfaces/http/router/router.go` (98 lines, zero callers); confirmed live equivalents at `internal/interfaces/http/router/router.go:637-689` |
| **Two handlers with no routes** | `ExportHandler` (`export_handler.go`) and `OnboardingHandler` (`onboarding_handler.go`) are both defined, but neither is constructed in `main.go` nor routed anywhere. `OnboardingHandler.GetStatus`/`Complete` are the `GET /api/v1/users/onboarding-status` / `POST /api/v1/users/onboarding-complete` endpoints `future.md`'s Completed table claims exist — they don't; that table entry is now stale too (not one of the two claims this inventory was asked to fix, but found verifying this item, so recorded here rather than silently left). | `grep` of every `New*Handler` constructor against `cmd/server/main.go` found exactly these two uncalled; `future.md` "Onboarding flow (backend)" row |
| **Dead `deploy-staging` CI job** | `.github/workflows/deploy.yml`'s `deploy-staging` job builds and pushes to GCP Artifact Registry and deploys to Cloud Run — the GCP project (`ledgerspear`) was decommissioned 2026-07-26 when the backend moved to Hetzner, and CLAUDE.md records `scripts/gcp-deploy.sh` as retired. The job (triggered on a `staging` branch push) still exists and would fail or deploy to nothing. | `.github/workflows/deploy.yml:85-136`; CLAUDE.md Environment URLs section |

---

## 3. Parked with a trigger (6)

Deliberately deferred, each with a stated condition for revisiting — not oversights.
Don't "rediscover" these; check the trigger first.

| Item | Parked because | Trigger to revisit |
|---|---|---|
| **Cursor pagination** on transaction/report lists | Every list endpoint is offset/limit today; nobody pages deeply, and the ledger-rebuild-mid-page correctness argument (not just a performance one — see `future.md`) is currently unobserved. | First consumer that pages through transactions programmatically, or the first report of duplicated/missing rows in a long list. |
| **Idempotency keys** for writes | The dangerous retry case (during an active sync) is already refused by state-based dedupe (`EnqueueSync`/`ErrDuplicateJob`); few API consumers exist today. | The first API consumer that retries a POST, or any new write endpoint not naturally guarded by resource state the way `EnqueueSync` is. Implementation is mostly solved — mirror `ClaimSend`. |
| **Chat input-token growth** | Output size and tool-iteration count are capped (ADR-084); input (the resent message history) is not, but this was explicitly out of scope for that task ("do not build cost accounting, per-tenant budgets, or usage billing"). | The first chat bill driven primarily by prompt (input) tokens rather than completion tokens, or a client observed sending unusually large message histories. |
| **Fencing** on the sync worker lock | *Not formally parked with a stated trigger in `future.md` — recorded as an acknowledged, currently-open residual risk instead ("NOT fixed... and remains open").* `heartbeatTTL` (20m) against a 10m beat interval leaves only two beats of slack; a failed `Heartbeat` write is logged and never retried, so no duplicate `sync_jobs` row is required for two workers to rebuild the same app. | None stated — treat as OPEN, not parked. Flagged here only because the task that produced this inventory grouped it with the parked items; don't let that grouping imply it has a trigger it doesn't have. |
| **Steal-path grain mismatch** | Same caveat as fencing above: `worker.go`'s steal path never checks that the row it examines is the job the lock-holder is running — the identical bug already fixed on the sweep path (PR #183) by comparing `WorkerID`. Described in `future.md` as "never narrowed and never named," not as parked. | None stated — treat as OPEN. Worse in effect than the (fixed) sweep version: the steal hands the lock to a waiting worker that starts immediately. |
| **MFA for admin accounts** | Blocked on a **Firebase Identity Platform** upgrade — a console/pricing change, not engineering. Sign-in is email+password only; the platform admin can list every user and reset any app's data behind one password. | Whenever that console upgrade is approved/paid for; `docs/superpowers/plans/2026-12-24-mfa.md` already has the implementation plan ready (Option A: Firebase MFA, TOTP and/or SMS). |

**Note on the fencing/steal-path pair:** they're included here because that's how this
inventory was scoped, but verifying them against `future.md` found no stated trigger
condition for either — they read as acknowledged open defects, not parked decisions.
Treat them as part of §1b's operator-impact OPEN work in practice; they're listed here
only to match the inventory's requested shape.
