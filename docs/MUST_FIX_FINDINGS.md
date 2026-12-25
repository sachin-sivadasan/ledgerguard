# Must-fix findings — snapshot 2026-12-16

**Not a plan. A findings register**, produced by three parallel sweeps of
`future.md`, the 18 PRDs + 18 as-built designs, `SECURITY_FINDINGS.md`,
`PROD_TEST_TRACKER.md`, `DISASTER_RECOVERY.md` and ADR-044…052, filtered against
one test:

> *A paying customer can sign up, connect their Shopify Partner account, and rely on
> the numbers, without the founder intervening manually — and without losing their data.*

An item is listed only if the product **fails that sentence** without it. ✅ marks a
claim verified directly in code during the sweep; everything else traces to the cited
document and should be re-verified before work starts.

> **Where this list ended up, 2026-12-21.** It was written as a defect register and rejected for
> being one: the question asked was which parts of the app most need *explaining*, and a failure
> test can only return failures. It was not wasted — several of this week's fixes came from it —
> and all six groups have since been reframed as the questions they were pointing at:
>
> | # | This group | Became |
> |---|---|---|
> | 1 | Durability | [`derivations/durability-and-recovery.md`](derivations/durability-and-recovery.md) — and the backup it says is missing now exists in `scripts/backup/`, uninstalled (F9) |
> | 2 | Transaction identity | [`derivations/identity-and-keys.md`](derivations/identity-and-keys.md) — the defect itself fixed by migrations 000048/000049 and ADR-054 (F4, F3) |
> | 3 | What MRR means | A cross-reference on [`derivations/plan-and-price.md`](derivations/plan-and-price.md), not its own document — the disagreement is F16, F14/F15 and F24. (An earlier version of this row also claimed a note on `ledger-rebuild.md`; that file's note is about subscription identity, not MRR.) |
> | 4 | Sync truthfulness | [`derivations/sync-truthfulness.md`](derivations/sync-truthfulness.md) |
> | 5 | Invented numbers presented as fact | Split three ways, and **one row is covered by nothing**: the AI-chat figures and `writeMockPeriodMetrics` are in [`derivations/demo-mode.md`](derivations/demo-mode.md); Payout History / `EarningsStatusPaidOut` is in [`derivations/earnings-and-fees.md`](derivations/earnings-and-fees.md) and `reports-layer.md`, not `demo-mode.md`; **`/metrics/latest` returning hardcoded constants (`active_mrr_cents: 125000`, `TODO: Calculate real metrics`) appears in no derivation at all** — a ✅-verified row with no document |
> | 6 | The path from free to paid | [`derivations/free-to-paid.md`](derivations/free-to-paid.md) |
>
> Status of the items themselves lives in [`DERIVATION_FINDINGS.md`](DERIVATION_FINDINGS.md), which
> now carries 110 findings and is the register to work from. This file is kept for its reasoning
> and for the ✅-verified column, not as a worklist.

Parked for later — no work is scheduled from this file yet.

## 1. Durability — the product and its data survive

| Finding | Source | Status |
|---|---|---|
| **No backup exists.** `DISASTER_RECOVERY.md` §5 specifies a nightly `pg_dump` + off-box copy as the preventative; nothing implements it — no cron, no script, no compose service | `docs/DISASTER_RECOVERY.md:60-72` vs absence in `deploy/`, `scripts/`, `Makefile` | ✅ verified |
| `daily_metrics_snapshot` is the only asset marked **not re-derivable**; its sole preventative is the missing backup | `docs/DISASTER_RECOVERY.md:15,75` | documented |
| Nothing watches liveness or sync health; the 2026-09 outage was noticed by a human | `future.md:448-296`, ops-alerting entry | documented |

## 2. Transaction identity — the money source can be silently overwritten

| Finding | Source | Status |
|---|---|---|
| **`ON CONFLICT (shopify_gid)` is still global for transactions** while subscriptions were fixed to `(app_id, shopify_gid)`. ADR-048 exists because this shape silently dropped 88 paying stores | `transaction_repository.go:40,108`; ADR-048 follow-up `DECISIONS.md:1054` | ✅ verified |
| `FindByShopifyGID(gid)` is app-unscoped (webhook paths may resolve another app's subscription) | `subscription_repository.go:111`; `DECISIONS.md:1053` | ✅ verified |
| `DELETE FROM shops` in `ResetAppData` wipes a cache shared across every app | `future.md:69`; `admin_repository.go:233` | documented |
| `CreateOrganization` is two writes with no transaction — runs on every signup; a failure between them orphans an org and the backfill then creates a second one | `future.md:10` | documented |

## 3. What MRR means — the system disagrees with itself

| Finding | Source | Status |
|---|---|---|
| **`basePriceCents := lastRecurring.GrossAmountCents`** — "plan price" is the last charge amount, so a prorated mid-cycle upgrade or a refund-adjusted charge becomes the price MRR sums | `ledger_service.go:224`; `future.md:147` | ✅ verified |
| Mixed currencies summed as one total, stamped with the first row's currency, no warning | `mrr_report_handler.go:150-156`; `future.md:25`; designs `07:57`, `10:53`, `12:56` | ✅ verified |
| Snapshot counts per `myshopify_domain` (1016) while storage keys per GID (926) — every snapshot-fed trend over-counts; two writers race on today's snapshot; the backfill trend is monotonic by construction | `future.md:384-399`; ADR-045 consequence `DECISIONS.md:994` | documented |
| Two "active customers" definitions shipped side by side (1,309 vs 1,168); two churn windows (30d vs 90d) across surfaces | `PROD_TEST_TRACKER.md:249`; designs `10:52`, `05:52`, `04:59` | documented |
| PAUSED / non-enumerated statuses fall through to days-past-due → reported CHURNED | `docs/designs/05-risk-and-churn.md:49` | documented |
| Windowed churn reads hard zero (no `churned_at`) despite 318 in-window uninstalls | `PROD_TEST_TRACKER.md:246` | documented |

## 4. Sync truthfulness — a failed sync looks like a successful one

| Finding | Source | Status |
|---|---|---|
| `partial_failure` completes green: no auto-retry, no hard-fail threshold, no "data incomplete" signal to the user | `docs/designs/06-sync-pipeline.md:53`; ADR-046 consequence `DECISIONS.md:1020` | documented |
| No freshness signal anywhere — no "as of <date>" in any KPI or report response | `docs/designs/04-dashboard-kpis.md:56`; `01-reports-platform.md:52` | documented |
| An outage longer than the 2-day catch-up lookback leaves a transaction gap until a **manual** full sync | `docs/designs/06-sync-pipeline.md:56` | documented |
| First-sync outcome is invisible to the client (enqueue result only, fire-and-forget) | `docs/designs/11-connect-onboard.md:50` | documented |

## 5. Live surfaces presenting invented numbers as fact

| Finding | Source | Status |
|---|---|---|
| **The AI chat fabricates financial figures about the user's own account** — `sendMessage` appends a hardcoded string after an 800 ms delay, keyed on keywords, with **no demo-mode gate**: "Your current MRR is trending upward at approximately $5,800", "You have 12 subscriptions at risk: 8 … 4 …", "expected MRR next month is $5,980". The real SSE chat backend is wired to nothing | `insights_provider.dart:73-95`; `insights_screen.dart:199` | ✅ verified |
| **`/metrics/latest` is a live route returning hardcoded constants** (`active_mrr_cents: 125000`) with `TODO: Calculate real metrics`, while firing a real `dashboard_viewed` event | `handler/metrics.go:82-95` | ✅ verified |
| `EarningsStatusPaidOut` is never assigned, so Payout History ships permanently empty and `nextPayoutDate` points at a past date, presented as data | `future.md:30`; `docs/REPORTS.md:218`; `PROD_TEST_TRACKER.md:154,247` | documented |
| Fee Guard defaults an unknown tier to 0% revenue share → flags Shopify's real cut as a discrepancy ("you were underpaid") in the flagship report | `docs/designs/07-fees-and-payouts.md:55`; `revenue_share_tier.go:144` | documented |

## 6. The path from free to paid

| Finding | Source | Status |
|---|---|---|
| **No billing UI exists.** Backend checkout, signed webhooks and plan-tier sync are complete and tested; the only frontend touchpoint is a TODO | `docs/designs/16-billing.md:51`; `connect_shopify_screen.dart:523` | documented |
| Razorpay is in test mode (`rzp_test_` key); live keys, GST and invoices are listed as pre-launch work | `backend/config.local.yaml:33`; `future.md:14` | ✅ verified |
| Webhook infra errors are mislabelled as not-found → HTTP 200 → no retry, so a transient DB blip silently destroys a paid charge or cancellation | issue #100 | documented |

## Already fixed — do NOT redo (the source docs are stale)

| Claim in the docs | Reality |
|---|---|
| S1 cross-tenant IDOR on app-scoped endpoints (`docs/designs/14-org-and-team.md:58` and six other designs) | ✅ **Fixed** — `app_lookup.go:86` asserts `app.PartnerAccountID != account.ID` and 404s |
| `RequireOrgRole` built but never wired (`docs/designs/14-org-and-team.md:55`) | ✅ **Fixed** — `RequireOrgOwner`/`RequireOrgAdmin` wired in 10 places in `router.go` |
| Dev 10-subscription cap on event/status sync (`future.md:67`) | Removed by ADR-046 |
| 12-month sync window cap (`future.md:66`) | Removed by ADR-046 |
| Revenue API has no tests (#87 S6) | `rate_limiter_test.go`, `rate_limiter_redis_test.go` and service tests exist; Redis-backed limiter shipped |
| **Ledger rebuild is not atomic** — `DeleteByAppID` then a per-subscription upsert loop outside a transaction (`docs/designs/06-sync-pipeline.md:55,95`; `ledger_service.go:98-109`) | ✅ **Fixed** 2026-12-17 (`a9ad62a`, F10 in `docs/DERIVATION_FINDINGS.md`) — `ReplaceForApp` upserts each subscription and prunes departed ones inside one DB transaction (`subscription_repository.go:114-140`). Corrected 2026-12-25: this row was still listed as open above; it predates the current 9-task concurrency plan. |

**The as-built designs predate the S1–S7 security sprint.** Re-verify any security claim
in `docs/designs/*` against the code before acting on it.

## Excluded as not-must-have

Roughly 30 further items were considered and excluded: hardening whose fix is opt-in and
off (email-verification gate, audit retention, fail-open rate limiter), dead or additive
surfaces (export, mobile push, email channel, Revenue API GraphQL skeleton), disclosed
model approximations (forecast bands, recoverable-revenue percentages, payout-date
estimates), scale risks that are not correctness defects (CSV streaming, in-memory
aggregation), and all report polish, UI and feature rows in `future.md:20-118`. The
reasoning for each is in the sweep transcripts; re-derive if the criterion changes.
