# Open work — the standing inventory

**Generated:** 2026-12-30. **Partially revised 2027-01-01** (F45, F52, F53, F55, F57 and
the webhooks-provider addition below — every one re-read against the code at `df4d1ad`).
**How to regenerate:** this file is a snapshot, not a live
query — it rots the moment code changes underneath it. To refresh it:
1. Re-walk every 🔴 OPEN / 🟡 PARTIAL row in `docs/DERIVATION_FINDINGS.md` (see that
   file's "Status convention" section) and re-verify each against the current code —
   don't trust the prose, re-run the grep/read the file/line it cites.
2. Re-check the "Built but not wired, or blocked" section below the same way: each
   item names a concrete file/symbol to grep for.
3. Re-read `future.md`'s "decided and parked" entries (search `defer`/`parked`) for
   new ones, and re-check SECURITY_CHECKLIST.md for newly-blocked items.
4. Update the counts in this file's own headings and the date above.

> **A row's TRIGGER can be wrong even when its defect is real, and that is the expensive
> kind of error.** Two implementation plans were written and withdrawn on 2027-01-01
> because F52's row here said `/health` "panics into a bare 500 when Postgres is
> unreachable". The panic was real; the trigger was not (see F52 below). A plan built on
> a row's one-line summary inherits whatever is wrong in it, and neither draft read
> `docs/derivations/degradation-policy.md` ①, which had carried the correction since
> 2026-12-17. **When regenerating, re-verify the CAUSE in each row, not only that the
> symptom still exists** — and prefer the derivation's cited line to this file's prose
> where they disagree.

This file answers one question: **what is unfinished, and what should I do next?**
It does not replace `docs/DERIVATION_FINDINGS.md` (the full evidence trail for every
finding ever logged, fixed or not) or `future.md` (the backlog of unbuilt features) —
it is the index that sits on top of both, plus the one category neither file tracks
well: work that is built but not wired up.

---

## 1. Findings still open or partially fixed (30 at 2026-12-30: 16 OPEN, 14 PARTIAL — three closed and three rows added 2027-01-01; the counts below were not otherwise re-derived)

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
no freshness field. F57 was unchanged by that task's scope decision, and has since been
advanced — see its row plus F57b/F57c: the message is now
honest (only the Dashboard's real timer gets to claim automatic retry), but building real
timers for the other 24 screens, and the separate "`!hasApps` checked before
`isServiceUnavailable`" masking defect, were both out of scope — see the task report.

### 1a. User-visible — a developer using the product sees this (7 at 2026-12-30; F57b and F57c added 2027-01-01)

| ID | Status | What's wrong right now |
|---|---|---|
| F21 | 🟡 PARTIAL | Earnings/fee calculator still falls back to static mock revenue-share tiers when live tiers are empty (the "shown as *your* tier" half is fixed; the raw fallback display isn't). |
| F27 | 🟡 PARTIAL — **do not "fix" by refusing; see below** | MRR and Earnings reports now 503 on a genuinely mixed-currency native set (fixed 2026-12-30, Task 4); ~14 other report handlers still sum mixed currencies and label the total arbitrarily — no check exists on those paths at all. **A plan to extend the 503 refusal to them was written and WITHDRAWN 2027-01-01 (`docs/superpowers/plans/2027-01-01-mixed-currency-reports.WITHDRAWN.md`) — read it before proposing that again.** Two reasons it is wrong: (a) `api_client.dart:139-142` collapses 500/502/503 to `'Server error. Please try again later.'` and discards the body, and `lg_service_unavailable.dart` renders "The backend service is unreachable" — so a refusal tells a partner the server is down, permanently, with a Retry button that cannot work; and (b) `parseAmounts` used `"USD"` as the sentinel for unknown until 2026-12-25 and `migrations/000056` deliberately does not backfill, so a genuinely single-currency EUR partner with older history yields `{EUR,USD}` and would be refused forever with no way to clear it. Real count is **19** handler funcs that sum cents across a collection (2 already guarded, 12 summing raw rows that carry `Currency`, **5 with no per-row currency to inspect at all**), not ~14, and they are not homogeneous — `metrics.go:155`/`:542` read pre-summed snapshot rows, and `dashboard_provider.dart:199-209` answers a 503 by scheduling a retry, turning a permanent data condition into an endless poll. **The gating input is a measurement nobody has run:** `CurrencyBreakdown` exists to establish whether multi-currency data occurs at all, and it needs the production database. Run that before spending anything here. **And note where mixing is actually most likely, which is not inside one app:** `metrics.go:727` `GetAggregateMetrics` sums `metrics.Current.ActiveMRRCents` across every app in a portfolio (`:839`) and the response carries no currency field at all — Shopify settles a partner in one payout currency, so a cross-app portfolio total is the one place two settlement currencies could genuinely meet. **The 5 unguardable call sites need a domain-type change first:** `service.FeeSummary` (`domain/service/fee_verification_service.go:93`) has ten money fields and no `Currency`, so `ledger_reconciliation_report_handler.go:116`, `fee_audit_report_handler.go:77` and `fee_handler.go:233`/`:79` have nothing to check; `store_handler.go:43` sums `tx.NetAmountCents` into `lifetime_value_cents` (`:117`) and emits no currency, and a `reportCurrency`-shaped discovery guard would never find it. Giving `FeeSummary` and `PeriodMetrics` a currency is a core-type change — CLAUDE.md §6, owner confirmation required — and is the real first step, not the refusal. |
| F28 | 🟡 PARTIAL | `PlanName` is never populated from live Partner-API data (the API exposes no plan-name field at all, confirmed). MRR-by-Plan and Retention-by-Plan were fixed 2026-12-30 (Task 3) by grouping via the existing price-tier pseudo-label system instead of the raw field — same as Active Customers/Customer Insights/Subscriptions already did. Still open: `?plan=`/`segment=plan:<name>` filtering (SQL-level, compares the raw empty field) and the Flutter subscriptions-screen plan-filter dropdown (reads raw `planName` off the list JSON, so it's always empty on live data) — both need the labeler applied at the repository/serialization layer, not attempted this round. |
| F31 | 🟡 PARTIAL | Payout History still ships permanently empty — `EarningsStatusPaidOut` has no writer anywhere. (`nextPayoutDate` itself is fixed, see F69.) Fix requires altering earnings/rebuild logic (a time-derived PAID_OUT state) — `future.md` flags this as needing owner confirmation per CLAUDE.md §6; not attempted 2026-12-30 (Task 3). |
| F35 | 🟡 PARTIAL | Backend KPI endpoints (`/metrics`, `/metrics/latest`) now carry an `as_of` freshness date (fixed 2026-12-30, Task 4), sourced from the snapshot's own date, not "now". Not yet rendered anywhere in `frontend-flutter`, and the ~20 other report endpoints still carry no freshness field. |
| F16b | ✅ FIXED | **Churn report overstated "MRR Lost" permanently for a downgrade-then-cancel store.** F16's fix makes `BasePriceCents` the modal positive recurring amount, breaking a frequency tie toward the HIGHER amount — correct for a LIVE store (a one-off proration can't masquerade as a price change) but permanent for a CHURNED one, since no third charge ever arrives to resolve the 1-vs-1 tie. Fixed by NOT touching the modal rule or `MRRCents()`/`BasePriceCents` at all: the Churn report (`handler/churn_handler.go`) now takes a `TransactionRepository`, fetches the app's full transaction history once (`domainservice.SyncHistoryStart`→now), groups it by domain in memory (`store_handler.go:114`'s pattern, not per-store queries), and derives each churned store's "MRR lost" as the amount of its most recent positive RECURRING transaction (same gross→net fallback as `modalRecurringPriceCents`, non-positive amounts excluded, annual normalized ÷12 like `MRRCents()`), falling back to `MRRCents()` only when no such transaction exists. `churnedMRRLostCents`/`lastRecurringChargeMRRCents` in `churn_handler.go`. The split is deliberate and permanent, not a bug: `MRRCents()` ("what plan were they on") and the Churn report ("what did we stop receiving") will keep disagreeing for exactly this downgrade-then-cancel shape. See `docs/derivations/plan-and-price.md` and `modalRecurringPriceCents`'s doc comment (`ledger_service.go`). Fixed 2027-01-01 on `fix/churn-mrr-lost`. **Corrected same day (review round 1):** the initial fix's own fallback claimed it "never reports 0 or a negative" `MRRLostCents`, but for a refund-only churned store `MRRCents()` itself is the negative/non-positive value `modalRecurringPriceCents`'s fallback wrote — so the claim was false exactly for the case it existed to cover. Fixed by adding `MRRLostUnknown` to the churn-store row: when the fallback is `<= 0`, `MRRLostCents` reports `0` and `MRRLostUnknown` is `true`, and that row is excluded from the headline `ChurnedMrrLostCents` sum rather than contributing a guessed number. Also fixed in the same round: `lastRecurringChargeMRRCents` picked "most recent" with `TransactionDate.After` alone, which is not a total order — two RECURRING rows sharing a `TransactionDate` (a real, documented shape, see `buildSubscriptionFromTransactions`'s own ShopifyGID/ID tiebreak) resolved differently depending on repository return order, flipping the figure and the rank between otherwise-identical requests; `recurringTxIsLater` now breaks that tie on ShopifyGID/ID the same way. And the monthly-normalization now prefers the winning transaction's own `BillingInterval` over the subscription's, matching `buildSubscriptionFromTransactions`'s precedence. |
| F57 | 🟡 PARTIAL — **two halves fixed, one precise hole left** | **Message half, fixed 2026-12-30 (Task 4):** `LgServiceUnavailable` takes an `autoRetrying` bool defaulting to false; only the Dashboard — the one screen with a real retry `Timer` — claims "Retrying automatically…". **Ordering half, fixed 2026-12-31 (`91d35c8`, `cbb01c3`):** a shared `appsOutageOrLoadingGate` (`core/utils/apps_gate.dart:29-44`) consults `AppsProvider.isServiceUnavailable` / `.error` / `.isLoading` *before* the `apps.isEmpty` onboarding check, on **43** screens — 20 more than the 23 a hand-count had found, because the guard discovers its subjects. `dashboard_screen.dart` now tests `isServiceUnavailable` (`:119`) before `error` (`:130`). **Still open, and ordering alone CANNOT close it:** `apps_screen.dart:25-27` schedules its load with `WidgetsBinding.addPostFrameCallback`, so on frame 1 `apps` is empty, `error` is null and `isLoading` is false. All three gate conditions are legitimately falsy, the gate correctly returns null, and the onboarding state renders — briefly, to an existing customer whose backend is down — and on the Dashboard and the 22 report screens, which never self-load, **not briefly at all**. See F57b below; reordering more checks will not help, because the state that is missing is "not asked yet", distinct from "asked and empty". The 24 report screens also still have no real auto-retry timer (a 503 sits until the user taps), which the honest message now admits rather than hides. |
| F57b | 🟡 PARTIAL — **the permanent half is fixed; a one-frame window remains** | **An empty collection has three meanings and the client models two — and for most screens the unmodelled one is PERMANENT, not a flash.** Every screen taking the apps gate reads `apps == []` with `error == null` and `isLoading == false` as "this account has no apps". That is also the state *before `loadApps()` has ever been called*, and the client has no "not asked yet" state to tell them apart (`apps_provider.dart:16-18`, `:124`). **The scoping correction (2027-01-01):** this was first written up as a one-frame flash on `apps_screen`, following that screen's `addPostFrameCallback` (`apps_screen.dart:25-27`). That is backwards — `apps_screen` is the one screen that *self-loads*, so for it the window really is about a frame, and once `/apps` fails its gate correctly shows `LgErrorState`. **The Dashboard and all 22 report screens never call `loadApps()` at all** (their only reference is the gate's `onRetry`, which the gate never renders in this state). Their apps come solely from `app.dart:516-525`, whose `_onOrgChanged` fires `loadApps()` only when `orgProvider.currentOrg != null && orgProvider.error == null` (`:521`). **So whenever `GET /api/v1/orgs` fails with anything that is not a 503, those 23 screens show the onboarding empty state for the entire session.** `OrganizationProvider.loadOrganizations` sets `_isServiceUnavailable` only on a 503 (`organization_provider.dart:87-90`); on a 503 the shell override (㉑) replaces every screen and the customer is told the truth. On a **404 — which is exactly what a no-database boot produces, ADR-068's accepted path, since `orgHandler` is nil and `router.go:552` never registers `/orgs`** — `_error` is set, `_isServiceUnavailable` is not, the shell does not override, `currentOrg` stays null, and `loadApps()` is never called again. Fix is a distinct "not yet attempted" provider state (or setting `isLoading` at schedule time), **plus** an answer for screens whose data load is gated behind a provider that failed — not more reordering. Found during Task 1 of the 2027-01-01 plan. **FIXED 2027-01-01 (`d85a3d8`, `ae88338`) — the permanent half.** The root cause was deeper than the gate: `OrganizationService.listOrganizations` caught every non-503 `DioException` and returned `[]`, and `.getOrganization` caught and returned null, so a no-database boot's 404 became "this account has zero organizations" *before the signal reached the provider* — no gate could have recovered it. Both swallows removed (matching `AppService.fetchApps`'s existing no-catch pattern), and the gate now takes `OrganizationProvider` and checks its `isServiceUnavailable`/`error`/`isLoading` before the apps-level checks, on all 43 screens. The sibling case found while fixing it — `/orgs` succeeds but `GET /orgs/{id}` fails — is closed by the same change. **STILL OPEN, narrowly:** the client has no "not asked yet" state, so between a screen's first frame and its load settling, `apps == []` with no error and no loading is still indistinguishable from an empty account. With the org signal flowing that is about one frame on self-loading screens, not a whole session on 23 of them. Fix remains a distinct provider state (or setting `isLoading` at schedule time). **Guarded behaviourally, not structurally:** `test/widgets/apps_gate_archetype_org_failure_test.dart` pumps one screen per archetype with a failing org provider and asserts the onboarding copy is absent — after six versions of a source-parsing guard each passed a probe that dropped the gate, the claim was narrowed to presence-only and the real protection moved to a test that renders. |
| F57c | 🔴 OPEN | **`WebhookProvider` has no error concept at all, and its data source is a hardcoded empty list.** `webhook_provider.dart:17-18` is `List<WebhookEvent> get _allWebhooks => <WebhookEvent>[];` — no fetch, no `error`, no `isLoading`, no `isServiceUnavailable` field anywhere in the file. Every figure the Webhooks screen shows is therefore computed over `[]` and presented as measurement: `totalInRange` 0 (`:53`), `failedInRange` 0 (`:55`), `successRate` the literal `'0%'` (`:58-64`). It cannot be brought under F57's apps gate, because that gate reads `AppsProvider` and there is nothing on `WebhookProvider` for an equivalent gate to read. Correctly left alone by Task 1 (2026-12-31) rather than given an invented error value — recorded here so it is found deliberately rather than rediscovered. |

### 1b. Operator-visible — operability, observability, silent outages (16 at 2026-12-30; F45, F52 and F55 closed 2027-01-01, and F53-R added as a rejected direction)

| ID | Status | What's wrong right now |
|---|---|---|
| F23 | 🟡 PARTIAL | Today's snapshot still has three writers with different windows and last-writer-wins; no longer leaves a stale row after the nightly catch-up, but the redundant write is still there. |
| F26 | 🔴 OPEN | The webhook reinstall handler still unconditionally sets risk to SAFE (bypassing the classifier) — latent only because those routes are gated off by default (`WEBHOOK_VERIFY_MODE=off`). |
| F39 | 🟡 PARTIAL | Recovery's rebuilt payload still drops `RequestID` (no field exists to carry it); `LookbackDays` is now carried correctly. |
| F40 | 🟡 PARTIAL | Sync waves 2/3 still have no empty-wave guard and no unique index against duplicate active jobs — only Wave 1 is guarded. |
| F42 | 🔴 OPEN | `POST /api/v1/auth/logout` is never called by the client — server-side token revocation guarantees nothing in practice. |
| F43 | 🟡 PARTIAL | Panics still bypass the structured logger (`Recoverer` registered before `RequestID`); two plaintext-email log sites remain. |
| F45 | ✅ FIXED 2026-12-31 (`c9a414a`) | Every service in all three compose files now carries a `json-file` logging block (`max-size: 10m`, `max-file: 3`), with two discovering guards that name any service missing one. **Residual, and it is the operator's:** this bounds *our* containers only. `/etc/docker/daemon.json` sets the host-wide default for the co-tenant's containers too, and this repo has no host access to read it — unverified, recorded in the compose headers, to be confirmed on the box. The sizes are an admitted guess, marked as such in all three files. |
| F52 | ✅ FIXED 2026-12-31/2027-01-01 (`3bfefe2`, `31672ca`, `7dbd5d0`, `df4d1ad`) | **The old trigger in this row was WRONG and cost two withdrawn plans.** It said `/health` "panics into a bare 500 when Postgres is unreachable". `NewPostgresDB` (`postgres.go:21-37`) never pings, and `pgxpool.NewWithConfig` does not dial — `ParseConfig` is the only call in it that can fail — so `db = nil` requires an **unparseable DSN**. A Postgres that is merely *down* leaves `db` non-nil and `/health` already returned the correct 503 from `Ping`. The panic itself was real: a typed-nil `*PostgresDB` boxed into `DBChecker` made `h.db != nil` true and `Ping` dereferenced a nil receiver. Fixed by `WithDatabaseConfigured(db != nil)` (`main.go:394`), consulted before `h.db` is touched, plus an exhaustive switch that never falls through to a zero-value 200 and an `isNilChecker` backstop for the typed-nil form. **Known scope, not a defect:** `isNilChecker` (`health.go:87-93`) covers nil interfaces and nil pointers only — a DBChecker backed by a nil map/slice/func/chan is not detected. `*persistence.PostgresDB` is the only implementation in the tree; the helper's comment now states this limit explicitly (2027-01-01). |
| F53 | 🔴 OPEN — **counts corrected 2027-01-01** | A missing `ENCRYPTION_MASTER_KEY` still removes the whole `/api/v1/apps` subtree with no log line *at the guard that removes it*, and the client renders the resulting 404s as an onboarding prompt. Three corrections to the old row, all re-verified at `df4d1ad`: **(1)** the subtree is **60** route registrations (`router.go:305-538`), not 56 — and of those, exactly **8** name `cfg.AppHandler` (`:311`, `:312`, `:313`, `:316`, `:329`, `:330`, `:526`, `:529`); the other 52 belong to ~34 further handlers, each *already individually nil-checked* inside the block, so the "they would nil-deref if ungated" worry that drove two plan drafts does not exist. **(2)** The gate is `cfg.AppHandler != nil && cfg.AuthMW != nil` (`:305`), so three independent causes delete the same 60 routes — no master key, no database, no Firebase — but **the no-Firebase cause no longer 404s**: `router.go:121-134` answers 503 with a body naming the credentials file (F88). **(3)** It is no longer true that the operator is told nothing: since F55, `cfg.Validate()` logs `encryption.master_key` at Error on every boot. What remains open is the customer-facing half — a 404 the client can only describe as "not found" — and `/health` answering 200 throughout. |
| F53-R | ⛔ REJECTED 2027-01-01 — do not propose again | **Ungating the 52 non-`AppHandler` routes from `cfg.AppHandler != nil`.** Proposed twice (both withdrawn plan drafts) and wrong both times, for a reason that is in the code and not in the finding: `router.go:307` calls `r.Use(cfg.AuthMW)` **inside** the gated block. chi's `chain()` invokes middleware unconditionally, so registering those routes with the `AuthMW` condition dropped panics when the mux is built — and "fixing" that by skipping the nil `r.Use` would register 52 tenant-data routes with **no authentication at all**. Separately, the second draft's version excluded `GET /apps` (`:313`) itself, i.e. the one route that populates the list the onboarding screen is about, so it could not have fixed the symptom even if it had built. Any future proposal here must start from `:307`, not from the route counts. |
| F54 | 🔴 OPEN | A nil push provider is dereferenced every tick (`notification_service.go:233`); the panic is recovered silently (Error-level log only, `scheduler/notification_scheduler.go:117-118`) — push notifications stop entirely with `/health` staying green. Re-verified 2027-01-01: unchanged. |
| F55 | ✅ FIXED 2026-12-31 (`cddfd88`, `cb58b31`) | `cfg.Validate()` is now called in `run()` (`main.go:137-139`), after `logging.Init` and before the database connect, with an AST guard pinning the call. Severity tracks `ValidationWarning.IsCritical()` rather than a blanket Error: `database.password`, `firebase.credentials_file` and `encryption.master_key` log at Error, everything else at Warn — a uniform Error would have fired on every healthy dev box with no Shopify OAuth creds and taught operators to scroll past Error, recreating the silence the finding is about. The criticality list is one package-level var (`config.go:535-539`) so `main.go` cannot drift from it. **Noted, not a defect:** `HasCriticalWarnings()` still has **zero production callers** — only its own definition and a test comment reference it. Nothing refuses to boot, by ADR-068's design; the function that would let something do so remains unused. |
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
