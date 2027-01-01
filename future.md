# Future Features â LedgerGuard

Postponed ideas and features for later implementation.

---

## Backlog

| Shopify Partner API version review | P3 | **Corrected 2026-12-24 (F86): the bump already happened.** `partnerAPIVersion` is `2026-04` (`shopify_partner_client.go:111`). This entry said it "is currently `2025-07`" and that bumping was "not urgent — 2025-07 works today"; 2025-07 is now out of support and returns `{"errors":[{"message":"Invalid API version"}]}` with a **404**, which the constant's own comment records. The tracker said the opposite of the code, in the only place this was tracked as work to do — and everything classed "rebuildable" in the DR plan depends on this one string being current. What remains is a periodic review before 2026-04 leaves support: validate every Partner API query (FetchApps, FetchTransactions, events, install counts) against the target schema first, since fields change across versions. |
| Transactional CreateOrganization | P3 | `OrgService.CreateOrganization` (org_service.go) does two independent writes — `orgRepo.Create` then `memberRepo.Create` — with no enclosing DB transaction. If the member insert fails after the org insert succeeds, you get an orphaned org with no members; worse, the org backfill keys on `org_members` so it would then create a *second* org for that user. Pre-existing (also affects `POST /orgs`), but now exercised on every signup via the auth provisioner. Wrap both writes (and ideally the audit log) in a single tx once the repos support a shared querier/tx. Also: the default-org-name logic is duplicated in Go (`defaultOrgName`, auth.go) and SQL (migration 000042) — keep them in sync or centralize. |
| Feature | Priority | Notes |
|---------|----------|-------|
| Welcome & Onboarding Flow (Hybrid) | P1 | n8n + Postmark email drip + in-app checklist; custom webhook support for third-party flow builders; see `docs/prompts/welcome-onboarding-flow.md` |
| Billing System â Live mode + GST | P2 | Razorpay test mode done; need live keys, GST tax handling, invoice generation before launch |
| AI Chat + Internal GraphQL | P2 | OpenAI-powered chat widget; GraphQL as query layer; AIClient interface for provider swap |
| Public GraphQL Developer API | P3 | Promote internal GraphQL to public API for external devs (after AI chat ships) |
| Claude API as Parallel Provider | P3 | Add Claude alongside OpenAI â user picks preferred AI provider in settings |
| ~~Revenue forecasting~~ | ~~P2~~ | ~~Done â Linear regression + exponential smoothing in ForecastingEngine (2026-05-09)~~ |
| **Reports (partner-grade)** | P1 | Dedicated Reports section (Mantle-modeled: category rail + card grid + custom reports + CSV/PDF export). Spec + catalog + data feasibility in `docs/REPORTS.md`. **P0 build:** Reports shell + **Revenue at Risk** (⭐ reuses `risk_engine` + snapshots; wireframes `19-reports.svg`/`19a-report-revenue-at-risk.svg`, flow `puml/45-report-revenue-at-risk-flow.puml`) + **Fee Audit "Guard"** (differentiator, `fee_verification_service`). P1: Churn, MRR, Earnings, Usage, Cohorts. P2: PDF/scheduled/threshold-alert/custom reports. |
| Revenue at Risk — polish | P2 | Follow-ups deferred from the Revenue at Risk build (PR #2, shipped): **date-range picker** in the UI (provider/service already accept from/to); **demo-mode mock data** (report currently shows the empty state in demo mode); **mixed-currency handling** (report picks first sub's currency and sums cents across currencies — assert single-currency or group by currency); **provider union-state** (loading/loaded/error/unavailable as one sealed state vs 4 independent flags); **trend-date validation** (a malformed trend date currently falls back to `DateTime.now()` — drop/flag instead). |
| Reports — Retention polish | P3 | Deferred from the Retention build (PR #5, review): **reactivation event-type matching** uses a `"REACTIVAT"` substring — it silently misses other stems Shopify/our sync might emit (`RESUBSCRIBED`, `SUBSCRIPTION_RESUMED`, `WON_BACK`); replace with a documented allow-list of the actual `EventType` values the sync pipeline writes, and log unrecognized-but-reactivation-shaped types. **Reactivation semantics** = distinct shops per window (a shop that churned→reactivated→churned→reactivated counts once) — confirm that matches product intent vs counting events. **Mock/out-of-band construction**: `_mockReport()` builds trend points via the plain constructor (bypasses the `fromJson` [0,1] clamp) and `buildRetentionReport` sets Reactivations/Trend out-of-band after construction — route mock values through the clamp / pass all fields into the builder so the invariant holds regardless of producer. **Headline vs per-plan rate** come from snapshot vs live subs respectively (documented, intentional, mirrors churn). |
| Reports — Cohorts polish | P3 | Deferred from the Retention Cohorts build (PR #6, review): **proper churn date** — `isActiveAt` now uses `churnedDateOf` (ExpectedNextChargeDate → LastRecurringChargeDate) with an UpdatedAt fallback, which is deterministic but still a proxy; add a real `churned_at`/`canceled_at` column on subscriptions and use it for exact cohort retention. **CSV months window** — `cohorts_service.dart` `fetchCsvBytes` hardcodes `months=6`; thread the viewed `months` through once a months/range selector is added to the screen (today JSON + CSV agree at 6). **Minor test edges** — churned-boundary equality (`churnDate == checkDate`), exact retention-slice length assertion, non-churned risk states (OneCycle/TwoCycles) staying active. M0-mid-month and months lower-bound gaps were fixed in the PR. |
| Reports — Reviews `List` findApp 404-on-infra | P3 | Deferred from the Reviews build (PR #7, review): the older paginated `ReviewHandler.List` uses `findApp`, which blanket-returns **404 "app not found"** for any error including DB outages (`review.go`), so a downed DB tells the Apps→Reviews tab the app doesn't exist instead of returning 503. The new report path (`GetReviewsReport`) already avoids this via the shared `resolveAppFromRequest`. Migrate `List` (and `Scrape`) to `resolveAppFromRequest` too, or at least log the underlying error before the 404 so it's diagnosable. |
| Reports — canonical parity (Revenue at Risk) | P3 | Two hardening fixes applied to the Churn report (PR #4) also apply to the shipped Revenue at Risk report: (1) **CSV-export 503 handling** — `revenue_at_risk_screen.dart` `_exportCsv` uses a blanket `catch (_)` that swallows the cause and shows a generic "try again" even on a 503; port the churn fix (detect `DioException` 503 → "service unavailable" copy + `debugPrint`). (2) Revenue at Risk has no headline rate to clamp, but audit any future ratio KPIs for the same live-numerator ÷ snapshot-denominator staleness the churn clamp guards against. |
| Reports — mixed-currency handling (all money reports) | P2 | Shared across Revenue at Risk, Churn, Retention (retained MRR), and **Earnings**: the handler picks the first non-empty transaction/sub currency and labels the whole report with it, while summing cents across ALL rows regardless of currency — a multi-currency app gets a meaningless mixed total stamped as one currency, with no warning. Assert single-currency (log/flag if >1 distinct) or group totals by currency. Add a `currency` column to the Earnings CSV too. |
| Reports — Earnings excluded-charge visibility | P3 | The Earnings report drops transactions with an unrecognized/empty `EarningsStatus` from KPIs+charges and logs the count server-side (for reconciliation), but the USER gets no signal that N charges were omitted. Surface an `excludedCount` field in the response and render a small "N charges pending classification" note so the exclusion is visible in-app, not just in logs. In normal data every tx has a status, so this is an edge-case enhancement. |
| Reports — CSV export cancel-token | P3 | Shared across ALL report providers (revenue-at-risk, churn, retention, cohorts, reviews, uninstall-context): `fetchCsvBytes` issues the CSV request WITHOUT threading the provider's active `_cancelToken`, so a CSV export in flight during an app-switch/demo-toggle isn't cancelled and its late result is attributed to whatever app is now selected. Thread `_cancelToken` into each `fetchCsvBytes` for parity with `loadReport`. Not a swallowed error — a robustness gap. |
| Reports — wireframe-gap follow-ups | P3 | Deferred from the date-filter/polish PR: (1) **Revenue at Risk recoverable trend line** — the wireframe (19a) shows a 2nd dashed-green "recoverable" series in the trend, but `RevenueAtRiskTrendPoint` only carries `atRiskCents` (no per-point recoverable). Needs a backend change to emit a recoverable value per trend point, then a 2nd LineChartBarData. (2) **Interval-aware chart x-axis labels** — backend now emits `interval` (day/week/month) on the installs/net-new/mrr/churn/retention/usage trend responses and month buckets are dated first-of-month; the Flutter trend charts still format every label as `MMM d`. Parse `interval` in those services and format month buckets as `MMM yyyy` (day/week stay `MMM d`). (3) **Adaptive granularity for usage-trends** was intentionally SKIPPED — it's a weekly WoW-momentum report by design. |
| Reports — FROZEN risk grading | P3 | A subscription transitioning to FROZEN (payment failure) keeps its prior RiskState (`enrichSubscriptionStatus` only churns UNINSTALLED/CANCELLED). If freeze-driven revenue-at-risk matters, grade FROZEN through the risk engine. |
| Reports — Payout History PAID_OUT not populated | P2 | **The pipeline never assigns `EarningsStatusPaidOut`** — `EarningsCalculator.DetermineEarningsStatus` only ever returns PENDING/AVAILABLE, and `UpdateEarningsStatus` preserves but never transitions *into* PAID_OUT. So the Payout History report (PR #19) is **effectively always empty with live data** until a path sets PAID_OUT (e.g. syncing Shopify's real payout/disbursement events, or ageing AVAILABLE→PAID_OUT past the disbursement window). Also the `EarningsStatusPaidOut` entity comment says "Earnings have been disbursed" — aspirational, not currently true. The report code is correct and will light up once PAID_OUT is populated. **Recommended approach (time-based estimate — the Partner API does NOT expose per-charge payout/disbursement events, only sales `netAmount`, so real dates aren't syncable):** add a third time-derived state to `EarningsCalculator.DetermineEarningsStatus` — PENDING (`now < availableDate`), AVAILABLE (`availableDate ≤ now < paidOutDate`), PAID_OUT (`now ≥ paidOutDate`) where `paidOutDate = availableDate + PayoutDelayDays` (new constant; ~23d ≈ charge+30d monthly cycle is a sensible default, tune 14–30). Deterministic + idempotent (fits rebuild-every-sync); also lights up the Earnings report's Paid-Out KPI. Label the data "estimated" in the UI. Rule #6 (alters earnings/rebuild logic) → confirm before implementing. |
| Reports — Payout History real payout events | P3 | Deferred from the Payout History build (PR #19): rows are grouped by **charge calendar month** (a proxy), and the "available date" column is EarningsCalculator's ~7-day estimate — neither is a real Shopify payout/disbursement event (we don't sync those yet). When Shopify's actual payout batches/dates are available, group by real payout event and show the true disbursement date. Also (silent-failure): a period whose paid charges all lack an availability date renders "—" with no per-period log; and a PAID_OUT tx with no charge date buckets under 0001-01 (now logged in aggregate). |
| Reports — Payout Schedule real dates | P3 | Deferred from the Payout Schedule build (PR #18): the timeline's available dates are LedgerGuard-computed (`EarningsCalculator.CalculateAvailableDate` = charge date + a flat **7-day** delay in MVP; Shopify actually clears in 7–37 days), NOT Shopify's authoritative payout dates. The report caption and handler doc now say "estimated ~7 days", but a user reconciling against real Shopify payouts will see mismatches. When we sync Shopify's actual payout/disbursement dates, use them for the schedule. Also: header-only CSV for an empty schedule downloads with no "no data" signal (frontend `bytes.isEmpty` is false for a header row) — minor UX. |
| Reports — Subscriptions LTV precision | P3 | Deferred from the Subscriptions (ARPU/LTV) build (PR): (1) **Per-plan LTV uses the app-level churn rate** — we don't have reliable per-plan churn, so every plan's LTV divides its own ARPU by the single blended churn rate; a real Starter-vs-Enterprise churn gap is invisible. Compute per-plan churn once churn can be attributed by plan. (2) **Churn lens = logo churn only** — LTV uses `churnedSubs ÷ snapshotTotal` (subscription/logo churn), not revenue churn; document the lens choice on the KPI and consider a revenue-churn LTV variant (see [[mantle-brain-reference]] 3-lens churn). (3) **Churn denominator is the latest snapshot's TotalSubscriptions** (a point-in-time count), so a stale/behind snapshot inflates the rate (clamped to 1.0, logged) — same live-numerator ÷ snapshot-denominator staleness the Churn report guards. (4) **ARPU floors** whole cents via integer division (documented); acceptable, but a fractional-cent ARPU is invisible. |
| Transactions — loadMore swallows page errors | P3 | Deferred from the Transactions server-side-totals build (PR #45): `TransactionProvider.loadMore` catches a failed page fetch and only `debugPrint`s it, leaving `_error` untouched — so an infinite-scroll page that fails to load looks identical to end-of-data (the list silently stops growing). Pre-existing; contradicts the deliberate rethrow added to `fetchTransactions` in the same PR. Set `_error` (or a non-fatal load-more flag) so a failed page is distinguishable from reaching the end. |
| Transactions — store filter is client-only / page-scoped | P3 | Deferred from PR #45: `_storeFilter` is applied client-side in the `transactions` getter and is NOT sent to the server (`TransactionFilters` has no store/domain field for the list/summary queries). In live mode it therefore only narrows the ~20 loaded rows, not the full dataset, and the header count still reflects all stores. The PR mitigated the totals mismatch (server totals fall back to page-fold when a store filter is active) but the underlying filter is still incomplete. Proper fix: thread store/domain into `TransactionFilters` + both the paginated list and `GetTransactionSummary` queries + `fetchSummary`, so store filtering (and its count/totals) is server-side and full-dataset. |
| Install analytics — cohort retention + sync efficiency | P2 | Partial: (a) lifecycle tiles + (b) install→paid conversion headline **shipped** on the Installs report (APPS-1b, PR pending) — tiles from `external.CountLifecycle`, conversion links to the existing Activation funnel. Remaining: (c) **install-cohort revenue retention** ("which installs became paying and stayed") — group by *install* month (distinct from the shipped signup-cohort Retention report), track paid-conversion + retained revenue per cohort over time; new backend aggregation + a cohort chart. Also **efficiency**: `status_sync` still re-fetches events per-shop (~2,930 Partner-API calls) — switch it to read the now-complete stored `app_events` (reorder so event_sync completes first), eliminating the redundant fetch. Context: APPS-1/APPS-1b in `PROD_TEST_TRACKER.md`. |
| Structured logging (zap / slog) | P3 | The whole backend uses **stdlib `log.Printf`** (52 files; `[queue]`/`[partner]`/`[API]` string prefixes). Migrate to a structured logger — prefer stdlib **`log/slog`** (no new dep) or `go.uber.org/zap` — for level control, JSON output, and queryable fields (app_id, job_id, wave, shop_gid) instead of prefix-grepping. Cross-cutting: introduce a logger in `main.go`, thread via context or a package logger, replace `log.Printf` call-sites incrementally (start with the sync processors, which already carry job_id/app_id). Do as its OWN PR series — do not mix into feature work. |
| Anomaly detection | P2 | Alert on unusual patterns |
| Multiple Partner Accounts per org | P2 | Connect several Shopify Partner API tokens under one org, each with a `name` label (the `name` field already exists on `partner_accounts`, added 2026-07-26). Requires: remove the "update existing single account" cap in the `manual_token` handler → allow multiple rows per org; add a partner-account **selector** in the UI; thread the selected account through sync/metrics/data queries (`resolvePartnerAccount` currently returns one per org); decide dashboard aggregation (per-account vs combined). Motivation: agencies/devs managing multiple partner orgs. |
| Stripe integration | P3 | Non-Shopify revenue |
| Native mobile app | P3 | iOS/Android standalone |
| Custom report builder | P3 | User-defined reports |
| Quick Stats dashboard row | P3 | Always-visible compact stats row at top of dashboard: Active MRR, At-Risk Stores, Renewal Rate, Churned (30d) with deltas; uses existing metrics API + KpiCardCompact |
| Dark mode support | P3 | System/manual theme toggle with dark color palette |
| Home screen widgets | P3 | iOS/Android widgets for MRR, at-risk count |
| Smart search | P3 | Fuzzy matching for store names |
| Voice AI assistant | P4 | Voice commands for navigation and queries |
| Affiliate program | P4 | Referral system |
| GCP staging custom domain | P4 | Map staging.ledgerspear.com to Cloud Run URL |
| Marketing site on GCP staging | P4 | Deploy Next.js marketing to Cloud Run for staging |
| Smart shop logo fetch (active-first) | P2 | During sync, only fetch brand data for stores with â¥2 months of recurring transactions (confirmed active). Deprioritize one-time/trial stores. Avoids wasting Storefront API calls on churned/inactive domains. Current implementation fetches all domains equally. |
| Dashboard: Recent Events card (re-introduce) | P3 | The "Recent Events" card was replaced by "This Week Activity" summary table. Consider re-introducing it as a Row 4 or an expandable section below the activity summary for drill-down into individual events. |
| Dedicated Setup Wizard (fallback) | P3 | Separate `/setup` route with step-by-step flow (Connect Partner â Select App â First Sync). Redirect from dashboard until complete. Fallback if inline checklist isn't sufficient for user onboarding. |
| Flutter frontend consuming real reviews API | P2 | Replace mock reviews in Flutter with real `/api/v1/apps/{appID}/reviews` API data |
| AI-based sentiment analysis for reviews | P3 | Beyond simple rating threshold â use LLM to classify sentiment, extract themes |
| Review reply/response functionality | P3 | Allow responding to reviews from within LedgerGuard |
| Multi-source review scraping | P4 | Google Play, App Store (iOS), beyond Shopify |
| Webhook notification on new negative reviews | P2 | Detect new 1-2 star reviews and push notification to user |
| Sync scheduler fallback when Redis unavailable | P3 | When `queue.enabled: true` but Redis fails to connect, fall back to direct SyncScheduler instead of running no sync at all |
| Migration failure notification | P3 | Send notification (Slack/push) when database migrations fail on startup; currently only logged as WARNING |
| Faster periodic recovery (heartbeatTTL threshold) | P2 | Change periodic recovery threshold from `lockTTL` (2h) to `heartbeatTTL` (20 min). Currently if server hard-crashes and restarts within 20 min, job is stuck for up to 2 hours. With this change, worst case becomes ~30 min (20 min heartbeat expire + 10 min periodic tick). Safe because: grace period protects new jobs, and heartbeatTTL guarantees live workers have a heartbeat key. |
| Move event_sync to Wave 1 (remove subscription dependency) | P2 | EventProcessor currently iterates subscriptions to get shop GIDs, requiring Wave 2. The Shopify API supports fetching all events without a shop filter (`shopId` is optional). Refactor to call `FetchAppEvents(appGID, "")` once â no subscription dependency â can move to Wave 1 for faster full_sync. |
| Per-shop event sync API | P3 | Add dedicated endpoint `POST /api/v1/sync/enqueue/{appID}?type=event_sync&shop={shopGID}` to trigger event sync for a single shop. Useful for on-demand refresh after a specific store event without running full event_sync across all subscriptions. Pass shopGID via payload to EventProcessor; if set, skip iteration and fetch events for that shop only. |
| Normalize GID casing at ingestion (Select App) | P2 | Currently `PrepareProcessorContext` has a defensive fix to normalize `gid://partners/app/` â `gid://partners/App/`. The proper fix: validate and normalize the GID in the `POST /apps/select` handler at ingestion time, and run a one-time DB migration to fix existing lowercase GIDs. Remove the defensive fix from `processor_context.go` after migration. |
| Per-user rate limiting on Firebase-auth routes | P1 | Backend rate limiter only covers Revenue API (API key routes). Firebase-authenticated routes (`/api/v1/apps`, `/sync`, `/subscriptions`, etc.) have no per-user rate limiting. A leaked Firebase token or malicious script can hammer the backend. Add per-UID token-bucket middleware (e.g., 60 req/min per user) on the main authenticated router group in `router.go`. Reuse existing `InMemoryRateLimitStore` with Firebase UID as key instead of API key ID. |
| ~~Revert sync window to 12 months~~ | ~~P1~~ | â Done (2026-05-09). Snapshot processor fixed to `AddDate(-1, 0, 0)`. Transaction processor still needs revert â see `transaction_processor.go:73`. |
| Revert event/status sync subscription limit | P1 | EventProcessor and StatusProcessor are capped to first 10 subscriptions for dev testing. Remove the `if len(subscriptions) > 10` blocks: `event_processor.go:69-72`, `status_processor.go:65-68`. |
| Flutter Provider â Bloc migration | P3 | The Provider prototype (`frontend-flutter/`) now uses DataLoadingMixin + DemoModeCoordinator pattern. The Bloc frontend (`frontend/app/`) already implements the same patterns properly with events/states, BlocListener for cascading loads, and get_it DI. If Provider prototype becomes primary app, migrate phased: (1) replace ChangeNotifier with Bloc per screen, (2) replace DataLoadingMixin with BlocListener on AppsBloc, (3) replace DemoModeCoordinator with DemoModeBloc events. |
| Remove `DELETE FROM shops` from ResetAppData | P1 | `shops` is a global cache shared across apps. Currently `ResetAppData` deletes all rows for dev convenience (single app). In production with multiple apps, remove the blanket delete â only clear app-specific tables. File: `admin_repository.go`. |
| Migrate from stdlib `log` to `zap` logger | P2 | Replace `log.Printf` with `zap.Logger` across the codebase. Benefits: structured fields, log levels (info/warn/error), JSON output for production, better performance. Touches many files â do as a dedicated refactor. |
| FCM push notifications in Flutter Provider (`frontend-flutter/`) | P2 | Add `firebase_messaging` dependency, request permission, get FCM token, register with `POST /api/v1/devices`, handle foreground/background messages. Backend device registration API already exists. |
| Churn-return analysis via StableDomainKey | P2 | Use `stable_domain_key` (deterministic `lg_sub_` + SHA1 of domain) to detect when a previously churned store reinstalls. Compare old subscription (soft-deleted, matched by StableDomainKey) with new subscription (different ShopifyGID) to track reinstall patterns, win-back rates, and time-to-return metrics. |
| Store lifetime metrics via StableDomainKey | P3 | Use `stable_domain_key` to compute total store lifetime value across multiple subscription cycles. Track: first-ever install date, total months active, cumulative revenue, number of reinstalls. Enables cohort analysis and lifetime value (LTV) reporting per store. |
| Revenue API: Webhooks for risk state changes | P2 | When a subscription's risk state changes (SAFE â ONE_CYCLE_MISSED â CHURNED), POST to a developer-configured webhook URL. Enables real-time reactions: show in-app payment banners, restrict premium features, trigger dunning emails. Config: `POST /api/v1/api-keys/{id}/webhooks` with URL + events filter. Delivers signed payloads (HMAC) with retry logic. |
| Revenue API: Subscription list with filters | P2 | `GET /subscriptions?risk_state=ONE_CYCLE_MISSED&status=ACTIVE&limit=50&cursor=...` â list all subscriptions with cursor pagination and filter by risk_state, status, plan_name. Currently external API only supports single/batch lookup by ID or domain. Internal API has list but it's Firebase-auth only. |
| Revenue API: Revenue summary endpoint | P3 | `GET /revenue/summary` â returns aggregate stats: active_subscriptions, mrr_cents, at_risk_count, total_usage_cents, churned_30d. Single call gives developers a dashboard-ready overview without fetching individual subscriptions. Reads from existing `daily_metrics_snapshot` table. |
| Real-time sync status via push (MQTT/WebSocket/SSE) | P3 | Replace sync polling (5s interval) with real-time push. Backend already has Redis progress tracking â publish state changes to MQTT topic, WebSocket channel, or SSE stream. Eliminates individual API calls for sync status. Options: MQTT (mqtt_client package, needs broker), WebSocket (backend already has /api/v1/chat WS endpoint â extend or add /sync/ws), SSE (simplest, one-way server-to-client over HTTP, no new infra). |
| Settings: Move all customization to sub-pages | P3 | Each settings card (Notifications, Sync, Workspace) gets its own sub-page like Dashboard. Cleaner main settings page with only navigation tiles. |
| Settings: Collapsible sections | P3 | Replace cards with `ExpansionTile` widgets. All settings stay on one page but sections collapse/expand. Saves vertical space without adding navigation. |
| Desktop sidebar: expand to 220px with grouped sections | P3 | Current desktop NavigationRail is 100px with 13 icon+label items stacked vertically (requires scrolling, tiny 11px labels). Upgrade to 220px expanded sidebar with horizontal icon+label, grouped sections (Core, Analytics, Admin), and collapse toggle to icon-only (56px). See `00-navigation.svg` wireframe. File: `frontend-flutter/lib/shell/app_shell.dart` `_buildRail()`. |

### Missing UI Features (from User Personas Analysis)

Cross-referenced 15 user personas (`docs/USER_PERSONAS.md`) with existing Flutter screens. These are features that personas need but have **no UI screen or menu** in either `frontend/app` (Bloc) or `frontend-flutter` (Provider).

**Conversion & Growth (P10: Freemium Dev, P15: Growth/Marketing)**
| Free-to-paid conversion funnel screen | P2 | New screen showing upgrade funnel: total installs â free users â trial starts â paid conversions â churned. Funnel chart + conversion rate metrics. No backend endpoint yet either â needs new query on subscription status transitions. |
| Trial expiry tracking screen | P2 | List of subscriptions approaching trial end with days remaining, auto-renewal status. Filter by "expiring in 7 days". Helps Freemium devs intervene before trials lapse. Backend: needs query on subscriptions with trial end dates. |
| Install velocity chart | P3 | Time-series chart showing installs per day/week overlaid with uninstalls. Currently only a total install count exists (`GET /apps/{appID}/install-count`). Needs historical install data aggregation. Persona P15 uses this to correlate marketing campaigns with install spikes. |

**Reporting & Export (P7: Agency, P8: Finance, P11: Investor, P15: Growth)**
| PDF/CSV export buttons on dashboard & metrics | P2 | Add export action to: dashboard KPI cards, subscription list, earnings timeline, fee breakdown, metrics by period. Use `pdf` and `csv` Flutter packages. No backend changes â frontend formats existing API data into downloadable files. Unlocks Investor (due diligence) and Finance (reconciliation) personas. |
| ~~Revenue concentration analysis screen~~ | ~~P3~~ | â Done (2026-05-08). Top stores by revenue on Revenue tab (live mode). |
| ~~Historical data browser (12-month snapshots)~~ | ~~P3~~ | â Done (2026-05-08). Date picker + snapshot comparison on Analytics page. |

**Notifications & Digests (P4: Notification-Only, P14: Side-Project Dev)**
| Weekly email digest toggle in notification settings | P2 | Add "Weekly Digest" option (day + time picker) alongside existing daily summary. Backend: needs new `weekly_digest_enabled` + `weekly_digest_day` fields in notification_preferences table + scheduler logic. Frontend: toggle + day picker in notification settings page. |
| Notification history / event log screen | P3 | Chronological feed of all notifications sent to the user: churn alerts, billing failures, daily summaries, install events. Backend: needs `notification_log` table. Frontend: new screen accessible from settings or bell icon. |

**Risk & Customer Success (P12: CS Manager, P13: Support Lead)**
| At-risk stores outreach list | P2 | Filtered view of stores by risk state with action buttons: "Contact Store", "View Details", "Dismiss". Groups by risk level (1-cycle missed, 2-cycles missed, churned). CS Managers use this as their daily work queue. Backend: existing subscription list API with risk_state filter. Frontend: new screen or tab in Risk section. |
| Global domain search bar | P2 | Search bar in app header to instantly look up any store by domain name. Returns subscription status, risk state, last payment, plan. Support Team Leads use this for ticket triage. Backend: existing `GET /subscriptions/status?domain=` endpoint. Frontend: search icon in AppBar â overlay search with results dropdown. |

**Dashboard Enhancements (P1: Embedded-Only, P6: AI Power, P7: Agency)**
| AI Daily Brief card on dashboard | P2 | Compact card on dashboard showing today's AI insight summary (1-2 sentences + key metric). Tap to expand or navigate to full insights page. Backend: existing `GET /apps/{appID}/insights/daily` endpoint. Frontend: new dashboard widget. Currently insights are only on a separate page. |
| Revenue by charge type breakdown | P3 | Pie/donut chart showing revenue split: Recurring vs Usage vs One-Time vs Refund. Backend: existing earnings API has charge type data. Frontend: new chart widget on dashboard or earnings page. Finance persona (P8) needs this for reconciliation. |
| Customizable dashboard widget layout | P3 | Allow users to show/hide and reorder dashboard cards (drag-and-drop or toggle list). Persist layout via existing `PUT /user/preferences/dashboard` endpoint. Agency persona (P7) managing multiple apps wants different layouts per context. |

**Reviews & Reputation (P9: Marketplace Veteran, P15: Growth)**
| Review sentiment dashboard | P3 | Beyond star ratings â show sentiment trends over time, common themes (positive/negative word clouds), comparison with competitor apps. Backend: needs AI-based sentiment analysis (future.md already has this). Frontend: new tab or enhancement to existing reviews tab in `frontend-flutter`. |

**Mobile-Specific (P5: Mobile-First)**
| FCM push notification setup flow | P2 | In-app prompt to enable push notifications, request permission, register FCM token via `POST /api/v1/devices`. Show notification preview. Already in future.md as backend item â this is the frontend counterpart. |
| Mobile home screen widgets | P3 | iOS/Android widgets showing MRR, at-risk count, last event. Already in future.md â adding persona context: Mobile-First Dev (P5) primary use case. |

**Sync & Data (P7: Agency, P8: Finance)**
| Sync jobs history page | P2 | List of recent sync jobs with status, duration, items processed, errors. Filter by job type and status. Cancel button for pending jobs. Backend: existing `GET /sync/jobs` API. Frontend: mentioned as "Future" in REQUIREMENTS.md â still not built. |
| Fee verification / reconciliation screen | P3 | Side-by-side view: LedgerGuard calculated fees vs expected Shopify payout. Highlights discrepancies. Backend: existing `GET /apps/{appID}/fees/summary` and `/fees/breakdown`. Frontend: new screen under earnings or settings. Finance persona (P8) primary use case. |

---

## Completed

| Feature | Completed | Notes |
|---------|-----------|-------|
| Subscription detail view | 2026-03-01 | GET /api/v1/subscriptions/{id}, /history, /risk-timeline |
| Subscription list page | 2026-02-28 | GET /api/v1/apps/{appID}/subscriptions with filters, pagination, sorting |
| Onboarding flow (backend) | 2026-03-01 | GET /api/v1/users/onboarding-status, POST /api/v1/users/onboarding-complete |
| Config validation | 2026-03-01 | Added Validate() and HasCriticalWarnings() to config.go. **Corrected 2026-12-30 (F55, audit):** this entry was stale — both functions had zero non-test callers tree-wide, so a critical misconfiguration produced no warning. **Re-corrected 2027-01-01: the 2026-12-30 correction is itself now out of date.** `cfg.Validate()` IS called at boot (`backend/cmd/server/main.go:137-139`, commits `cddfd88` + `cb58b31`), with severity tracking `ValidationWarning.IsCritical()` — `database.password` / `firebase.credentials_file` / `encryption.master_key` at Error, the rest at Warn — and an AST guard pinning the call. So the Validate() half of this row is now genuinely complete. `HasCriticalWarnings()` still has zero production callers, and nothing refuses to boot (ADR-068's deliberate choice). See `docs/DERIVATION_FINDINGS.md` F55 and `docs/derivations/degradation-policy.md` ⑯. |
| RegisterDevice error handling | 2026-03-01 | Fixed to only ignore duplicate key errors |
| Webhook integration | 2026-03-01 | Real-time subscription updates, billing failures, app uninstalls |
| GitHub Actions CI | 2026-03-01 | Backend tests, lint, frontend tests, marketing site build |
| io.ReadAll error handling | 2026-03-01 | Verified all usages handle errors correctly |
| Repository contract clarity | 2026-03-01 | Added documentation to AppRepository interface |
| Multi-app support | 2026-03-01 | Aggregate metrics, default app preference, app selector support |
| Billing System (Razorpay test mode) | 2026-03-18 | Razorpay Subscriptions integration â backend (8 commits) + Flutter UI; Starter $249/mo, Pro $499/mo; hosted checkout via short_url |

---

## Technical Debt / Code Quality

| Item | Priority | Notes |
|------|----------|-------|
| Mobile Ratings & Reviews — cache + full metric set | P3 | Shipped (PR #85) as **fetch-on-demand, links-only** (Apple lookup+reviews, Google JSON-LD rating). Two follow-ups: (1) **Cache** the public-store fetches (short TTL per app, e.g. 15 min, or a daily snapshot) — every screen load currently hits Apple + Google live; Google's HTML scrape is fragile and unofficial, so a cache both cuts load and shields against transient upstream/parse breakage (log a distinct "parse-drift vs network" error so markup changes are detectable). (2) The **credentialed** path (App Store Connect `.p8` + Play service account) for **downloads / revenue / crashes** — the metrics that are NOT public — if a real audience of multi-platform devs materializes. |
| App-ownership check missing in resolveAppFromRequest (IDOR, codebase-wide) | P2 | `resolveAppFromRequest` (`app_lookup.go`) does a bare PK `apps` lookup and never checks `app.PartnerAccountID` against the caller's partner account, so any authenticated user who knows an app UUID can read/write its data (mobile links, reports, plan labels, slug, etc.). Pre-existing across ALL app-scoped handlers (net-new subs, revenue-at-risk, plan labels, …), not introduced by any one feature. Fix once, centrally: scope `FindByID` by partner account, or assert ownership in `resolveAppFromRequest`. Needs a careful audit of every call site + tests. |
| Dashboard "This Week Activity" — wire to real events | P3 | The dashboard activity widget (installs/uninstalls/churns/upgrades counts) only has mock data; live it returns `{}` and now shows a neutral "No activity data" empty state. To populate it, the DashboardProvider needs to fetch app events (EventsService) and aggregate by type over the selected window — same event source the Installs report uses. Low priority (overlaps the Installs/Events pages); the empty state is honest in the meantime. |
| ~~Subscription BasePriceCents = plan price, not last prorated/negative charge~~ | ~~P2~~ | **✅ Done 2026-12-30** (F16/F30, user-visible-defects Task 4): `ledger_service.go`'s `modalRecurringPriceCents` now derives the price from the MOST FREQUENT positive recurring charge (frequency, not "most-recent FULL" — a recency rule still picks wrong for a store whose latest full charge isn't typical), ties broken toward the more recent occurrence, never a negative/zero amount. An all-non-positive history falls back to the last charge's own amount. Needs a resync to re-derive existing stores' prices under the new rule, same as this entry always said. Display collapse (`plan_label.go`) stays as a safety net for the narrower remaining cases. |
| Populate subscription PlanName (app plan name) — lights up plan segmentation across 3 reports | P2 | **Every subscription has an empty `PlanName`** because the ledger rebuild builds subs from transactions and hardcodes `"" // Plan name not available from transactions` (`ledger_service.go:244`). Confirmed via live schema: the Partner API `AppSubscriptionSale` carries only `app/billingInterval/chargeId/createdAt/grossAmount/netAmount/shop/shopifyFee` — **no plan name**, just the `chargeId` (AppSubscription GID) + `billingInterval` (ANNUAL / EVERY_30_DAYS). Live proof (Zoko): Active Customers + Customer Insights both return a single `planName:""` bucket for all 1,103 active subs. **Impact:** the plan dimension is blank in Active Customers ("by plan"), Subscriptions (ARPU/LTV by plan), and Customer Insights (plan × risk crosstab) — 3 reports. **Fix options:** (a) query the `AppSubscription` charge object per unique `chargeId` GID to get the developer-set plan name (new Partner API query + a chargeId→name cache; verify the AppSubscription object actually exposes a name field first), or (b) derive a pseudo-label from `billingInterval` + `BasePriceCents` (e.g. "$139.99/mo") as a cheap proxy — not the real plan name but restores a usable segmentation, or (c) let the developer upload a plan-GID→name map. Near-term UX: render empty plan names as "Unspecified" and collapse the crosstab to a note when there's only one unnamed plan, so the live reports don't show a blank row. |
| Customer Insights — segment by merchant's Shopify plan (Admin API) | P3 | The Customer Insights report (shipped #78) intentionally **omits the "Shopify plan" cut** (Basic/Shopify/Advanced/Plus) — `transactions.shop_plan` is never populated because the **Partner API's `Shop` object exposes only `id/myshopifyDomain/name/avatarUrl`, no plan**. The merchant's Shopify tier lives ONLY in each store's **Admin API** (`shop { plan { displayName partnerDevelopment shopifyPlus } }` / `GET /admin/.../shop.json` → `plan_display_name`), which needs a **per-shop OAuth access token** minted at install — NOT the Partner/app API key (that key is only an app *identity* used to start OAuth, not a data credential). LedgerGuard reads the *developer's Partner account* and isn't installed in merchant stores, so it holds no Admin tokens. **Only realistic path:** if LedgerGuard is allowed to tap the developer's OWN app's per-shop tokens (the app the merchants installed), add a separate Admin-API sync that calls `shop.plan` per store (~2.7k calls for Zoko, refreshed as plans change) and populates `shop_plan`; then group the report by it. Large new pipeline + privacy-sensitive token access for a low-value dimension ("how many of my customers run Plus") — hence deferred. The *app* plan (PlanName: Starter/Growth/Pro) — the actionable one — is already the report's plan × risk crosstab. |
| Payout reports — real payout feed + next-date fix (RPT-PAYOUT-1) | P3 | Two issues, both low-value: (1) `/payout-history` is always empty because Shopify's Partner API exposes **no payout data** — `EarningsStatus=PAID_OUT` is a local prediction that's never set. A real history needs a Shopify Payouts source (webhook/import) we don't have; until then, relabel the report as "estimated" or hide it. (2) `/payout-schedule` `nextPayoutDate` shows the *earliest* available date (often in the past) instead of the next *future* one — fix = earliest `AvailableDate >= today` (I have a working patch); deferred only because the handler's ~15 tests hard-code dates against `time.Now()` and need converting to a fixed injected `now` first. Do the test-determinism refactor + the 1-line fix together. |
| Reviews report — App Store slug in the UI (RPT-REVIEWS-1) | P3 | ✅ **Core resolved** — slug set via `PATCH /apps/{id}/store-slug` (hardened #70), sync-clobber fixed (#72); live: `zoko` → 49 reviews, avg 5.0. Remaining polish: surface the slug field in a **settings UI** (so it's not a curl-only action), and optionally auto-suggest the slug from the app name. |
| Lifetime-threshold-aware Fee Guard (revenue-share tier) | P2 | **The reduced-share plan is a lifetime $1M THRESHOLD, not a static tier.** `SMALL_DEV_0` (0% on the first $1M lifetime) and `SMALL_DEV_15` (15% after $1M) are the SAME plan at two stages — so a single static `App.RevenueShareTier` can't be correct across an app's history. Live proof (Zoko): 0% early → **Jun 9.7%** (the crossing month — part 0%, part 15%) → **Jul/Aug 15.0%**. Current state: #68's Fee Guard already sidesteps the static tier for the per-month `fee_guard_ok` (it compares vs the DETECTED rate), so only `tier_matches`/`configured_fee_pct` (cosmetic) are affected. **Proper fix:** compute the "expected" rate as **lifetime-earnings-aware** — 0% on cumulative earnings ≤ $1M, 15% beyond, allowing a split WITHIN the crossing month (reproduces 0/9.7/15 exactly). The Guard then only flags a true miss (a month jumping to 20%, or a rate going *backwards* after crossing). **Caveat:** the $1M threshold is on lifetime earnings from program start, but our sync only reaches back to `SyncHistoryStart` — if the app passed $1M before our earliest synced tx we can't reconstruct the crossing from data alone; infer it from the observed rate-step (visible in Jun), or let the user enter lifetime-earnings-to-date once. Model the tier as "reduced plan (0%→15% @ $1M)" vs "default 20%", not two independent tiers. Context: RPT-FEES-2 in `PROD_TEST_TRACKER.md`. |
| Docker build-cache GC ceiling (daemon.json) | P3 | Safety net behind ADR-049's deploy-time `docker builder prune -f && docker image prune -f`. If a deploy ever skips the prune, set a build-cache ceiling in `/etc/docker/daemon.json` so cache can't exhaust the shared Hetzner disk: `{"builder":{"gc":{"enabled":true,"defaultKeepStorage":"2GB"}}}` then restart dockerd. Mirrors checkoutmate's deferred FUT item. Coordinate on the shared box (affects both co-hosted projects). |
| Independent processing-fee verification + refund reconciliation (Ledger Reconciliation) | P3 | ✅ **Core shipped & prod-verified** (PR #77): sync derives `ProcessingFeeCents = gross − shopifyFee − net` per sale + fetches `AppSaleCredit`, and the Ledger Reconciliation report reconciles `gross = net + revenue_share + processing` (Zoko live: 6/6 months, processing ~3.1%, residual −0.016%). **Known limitation:** processing is a **derived plug**, not independently reported — Shopify's Partner API exposes only `grossAmount`/`netAmount`/`shopifyFee` per sale (no processing/tax field; `grossAmount` excludes tax), so the identity closes by construction and can't *verify* the processing charge, only surface it. The only real signals it catches today are (a) `processing_suspect` (rate >6% ⇒ `shopifyFee` didn't sync, its cut absorbed into processing) and (b) refund/credit rows whose fee reversal never synced (a residual). **Future:** reconcile refunds/credits (`AppSaleAdjustment`/`AppSaleCredit`) as their own line — decompose the residual into "unsynced refund fees" explicitly rather than lumping — and, if a Shopify Payouts feed ever exists (see RPT-PAYOUT-1), cross-check the derived processing against actual disbursements for a *true* zero-verification instead of a self-closing identity. |
| Single risk-classification rule | P2 | There are TWO risk rules: `RiskEngine.ClassifyRisk` (status-aware — FROZEN→at-risk, PENDING→SAFE, terminal→CHURNED) and `Subscription.ClassifyRisk` (charge-recency only, ignores non-ACTIVE status). RISK-1b/STORE-1 (PR #59) made the read paths (`/risk/summary`, `/stores`) stop re-classifying and trust the **persisted** `risk_state` (written via `Subscription.ClassifyRisk` + `ApplyEventStatus` cancel-trap reconciliation), so all pages converge. Deeper fix: fold the status-aware handling (FROZEN/PENDING) into `Subscription.ClassifyRisk` (or make `ApplyEventStatus` the sole authority) and delete `RiskEngine.ClassifyRisk`/`ClassifyAll` so there's ONE rule. Changes persisted numbers → needs a full resync + CLAUDE.md §13 update (the directive's canonical rule is already out of step with the implementation). Also see FROZEN risk grading (Reports section). |
| Freshness ("as of") signal — render it, and reach the rest of the reports (F35) | P2 | **2026-12-30 (Task 4): backend half done.** `entity.MetricsSummary.AsOf` carries the snapshot's own date through `GET /metrics` and `GET /metrics/latest` (`as_of`/`current.as_of`/`previous.as_of`). **Still open:** (1) nothing in `frontend-flutter` reads or displays `as_of` — the Dashboard and MRR/Earnings-adjacent screens need a small "As of Dec 27" label wired to it, with a visibly different treatment (e.g. a warning tint) once it's more than a day or two behind "today"; (2) the ~20 other report endpoints (Churn, Retention, Revenue at Risk, Activation, etc.) carry no freshness field of any kind — each would need the same `AsOf`-from-snapshot treatment, or a shared helper if a common query path can be factored out first. |
| Real auto-retry timers on the 24 non-Dashboard report screens (F57) | P3 | **2026-12-30 (Task 4): the UI claim is now honest, not the behaviour.** `LgServiceUnavailable(autoRetrying: ...)` only says "Retrying automatically…" where it's true (Dashboard); the other 24 screens now say "Tap Retry to try again." instead of claiming a retry that wasn't running — a real fix for the lie, not a cosmetic one. Building an ACTUAL auto-retry timer for those 24 screens (so the message could legitimately flip back to "automatically") means giving each one's provider its own `_retryTimer`/`_scheduleRetry`/`_resetRetry`, the same shape `DashboardProvider` already has — mechanical but 24x repeated, or worth factoring into a shared mixin/base class first given the repetition. Separately: all 25 screens still check "no apps" before `isServiceUnavailable`, so an outage can render as an empty state rather than this widget at all — a different bug, not fixed here. |

---

## Ideas (Unvalidated)

- **Snapshot gap detection** â Detect missing daily snapshots and alert/backfill automatically
- **Materialized views at scale** â When query-time downsampling bottlenecks at 1000+ apps with 3+ years data, add `frequency` column to `daily_metrics_snapshot` table (DAILY/WEEKLY/MONTHLY) and pre-compute rollups during sync. See ADR-041 "Future Extensibility" section in DECISIONS.md
-

---

## Feature Details

### Dark Mode Support (P3)
**Added:** 2026-02-27

**Description:**
Add dark theme support with system preference detection and manual toggle.

**Proposed Features:**
- Dark color palette matching brand identity
- System theme detection (follow device settings)
- Manual toggle in settings (Light/Dark/System)
- Persist preference locally
- Smooth transition animation between themes

**Implementation:**
- Create `AppTheme.darkTheme` in `core/theme/app_theme.dart`
- Add `ThemeBloc` or use `ValueNotifier` for theme state
- Update `MaterialApp` to use `themeMode` property
- Store preference in SharedPreferences
- Add theme toggle in Profile/Settings page

**Color Considerations:**
- Dark backgrounds: grey[900], grey[850]
- Card surfaces: grey[800]
- Primary colors remain consistent
- Ensure WCAG contrast compliance
- Charts and badges need dark-mode variants

---

### Voice AI Assistant (P4)
**Added:** 2026-03-02

**Description:**
Voice-enabled assistant for hands-free navigation and queries. Users can speak commands like "Show store Acme health" or "List subscriptions at risk".

**Why P4 (Low Priority):**
- Target users (developers) prefer tapping/typing over voice
- Privacy concerns with speaking financial data aloud
- High implementation complexity vs value delivered
- Better alternatives exist (widgets, smart search, better notifications)

**Specification:**
- Full visualization and spec at `/voice-assistant` marketing page
- Prompt file: `docs/prompts/voice-assistant-flow.md`

**Proposed Features:**
- Voice capture using `speech_to_text` Flutter package
- Intent classification via Claude API or local model
- Entity extraction (store names, filters, metrics)
- Navigation via GoRouter deep links
- Fallback: Show suggestions if intent unclear

**Supported Commands:**
- "Show details of store [name]" â Subscription details
- "Store [name] health" â Health score page
- "List subscriptions at risk" â Filtered list
- "What's my MRR?" â Dashboard metrics
- "Any billing failures?" â Alerts page

**Higher Priority Alternatives:**
1. Home screen widgets (P3) - Instant access without opening app
2. Smart search (P3) - Type "acme" to find store instantly
3. Better push notifications - Proactive alerts eliminate need to ask

**Implementation Effort:** High (speech recognition, AI integration, entity matching)

---

### Phase 1: AI Chat + Internal GraphQL (P2)
**Added:** 2026-03-07
**Updated:** 2026-03-07 â OpenAI function calling first, Claude API later via AIClient interface

**Description:**
AI-powered chat widget in the Flutter dashboard + a GraphQL endpoint (`/graphql`) for direct testing and development. The GraphQL layer serves two purposes: (1) the AI chat's internal query engine, and (2) a directly-queryable endpoint to test queries, debug resolvers, and validate the schema. Uses **OpenAI function calling (gpt-4o)** to translate natural language into GraphQL queries â the same proven pattern from OpenAI Explorer. Architecture uses an `AIClient` interface so Claude API can be swapped in later without changing the chat handler, modules, or frontend.

**Why Expose GraphQL in Phase 1:**
- Developers can test queries directly without going through AI chat
- Faster debugging â run a query in the playground, see exactly what comes back
- Validates resolvers independently from the AI layer
- GraphQL playground available for all authenticated users (Firebase auth)
- Schema still internal (not a public API contract) â can iterate freely

**Specification:**
- Prompt file: `docs/prompts/ai-graphql-chat-flow.md`
- Diagram: `docs/diagrams/ai-graphql-chat.excalidraw`
- Marketing page: `/ai-query-assistant`

**Internal GraphQL Schema (Key Types):**
- `Query.subscriptions(appId, riskState, status, domain)` â `[Subscription]`
- `Query.metrics(appId)` â `Metrics` (MRR, at-risk, renewal rate, counts)
- `Query.metricsTrend(appId, months)` â `[DailySnapshot]`
- `Query.storeHealth(appId, domain)` â `StoreHealth`
- `Query.earnings(appId)` â `Earnings` (recurring, usage, one-time, refund)
- `Query.riskSummary(appId)` â `RiskSummary` (counts + at-risk subscriptions)

**Example Interactions:**
- "Which stores haven't paid in 60+ days?" â subscriptions query filtered by risk
- "What's my MRR trend?" â metrics trend query â sparkline chart
- "Is acme-shop paying?" â store health query â status card
- "Show me churned stores this month" â filtered subscriptions
- "What's the revenue impact of at-risk stores?" â risk summary with dollar amounts

**Architecture:**
- **Frontend:** `ChatBloc` (Flutter), WebSocket for streaming, markdown rendering
- **Backend:**
  - `gqlgen` GraphQL layer with `/graphql` endpoint (Firebase auth)
  - GraphQL playground at `/graphql` (GET) for testing
  - `/api/v1/chat` WebSocket endpoint (Firebase auth)
  - AIClient interface + AIProviderRegistry (provider-agnostic)
  - OpenAI function calling (gpt-4o) â default provider
  - Claude API â added later as parallel provider (user picks in settings)
- **AI Pipeline:**
  1. User message + conversation history + GraphQL schema â AIClient (OpenAI)
  2. AI calls tools via function calling â module executes GraphQL query
  3. GraphQL resolvers call existing domain services (RiskEngine, MetricsEngine, LedgerService)
  4. AI formats results as conversational response
  5. Returns: text + data tables + 2-3 follow-up suggestions

**Safety & Guardrails:**
- Read-only: no mutations (schema enforces this)
- Tenant isolation: user can only query their own apps
- Query complexity limits (max depth: 5, max fields: 50)
- Rate limiting per user (10 queries/min)
- Audit logging of all AI-generated queries
- Prompt injection protection (schema-constrained queries only)

**Implementation:**
- Add `gqlgen` to Go backend (schema-first)
- Resolvers delegate to existing domain services â no new business logic
- `/graphql` endpoint with Firebase auth (same auth as dashboard)
- GraphQL playground enabled for all authenticated users (testing/debugging)
- Write integration tests that query `/graphql` directly
- `/api/v1/chat` WebSocket with Firebase auth
- Flutter `ChatBloc` with markdown rendering, typing indicator, follow-ups

**Implementation Effort:** High (OpenAI integration, gqlgen, WebSocket, chat UI) â but OpenAI function calling is proven pattern from Explorer project

---

### Phase 2: Public GraphQL Developer API (P3)
**Added:** 2026-03-07
**Depends on:** Phase 1 (AI Chat + Internal GraphQL)

**Description:**
Promote the battle-tested internal GraphQL schema to a public, developer-facing API. Shopify app developers can query their revenue data programmatically via GraphQL, authenticated with existing API keys. This supplements the existing REST Revenue API.

**Why P3 (After AI Chat Ships):**
- Schema has been validated by real AI-generated queries in Phase 1
- Confidence that types, fields, and resolvers are correct and complete
- Public API contract is stable â fewer breaking changes
- Shopify devs already think in GraphQL (Partner API is GraphQL)
- Schema introspection = self-documenting API

**What Changes from Phase 1:**
- Add API key auth as alternative to Firebase auth (external devs use API keys)
- Public-facing rate limiting per API key
- Audit logging via existing `api_audit_log` table
- Freeze schema versioning (v1) â breaking changes require v2
- Publish API docs and integration guides
- Publish API documentation and integration guides
- Version the schema (v1)

**Implementation Effort:** Low-Medium (schema + resolvers already exist from Phase 1, just add auth + public endpoint)

---

### Phase 3: Claude API as Parallel AI Provider (P3)
**Added:** 2026-03-07
**Depends on:** Phase 1 (AI Chat with OpenAI)

**Description:**
Add Claude API as a second AI provider running alongside OpenAI. Users choose their preferred provider in chat settings. Both run in production simultaneously â not a swap, a choice.

**Why Parallel (Not Replace):**
- Different models excel at different query types
- Users have provider preferences â let them choose
- Compare response quality, latency, and cost in real usage
- No migration risk â OpenAI keeps working if Claude has issues
- Future: could auto-route based on query type (e.g., Claude for complex reasoning, OpenAI for speed)

**Implementation:**
- Implement `ClaudeClient` satisfying `AIClient` interface
- Map ToolDefinition â Claude `input_schema` format
- Map tool results â Claude `tool_result` content blocks
- Register both providers in `AIProviderRegistry`
- Add `ai_provider` field to `user_preferences` table
- Flutter: provider selector in chat settings (OpenAI / Claude toggle)
- Track per-provider metrics: latency, token cost, user satisfaction ratings
- Both providers share the same modules, registry, and GraphQL layer

**Implementation Effort:** Medium (Claude client + preferences UI, everything else reused)

---

## Webhooks Backend API + Persistence

Add a real backend API for webhooks instead of relying on mock data. This includes:

- `webhook_events` table to store incoming webhook payloads
- `POST /api/v1/webhooks/shopify` and `POST /api/v1/webhooks/razorpay` endpoints to receive webhooks
- `GET /api/v1/apps/:appId/webhooks` list endpoint with pagination, filtering by source/status/date range
- HMAC signature verification for Shopify webhooks
- Razorpay webhook signature verification
- Webhook replay/retry mechanism for failed deliveries
- Connect WebhookProvider to live API (replace mock data path)
- **Dynamic KPI Registry via Admin Panel** â Admin page to manage available KPIs/widgets with status (active/coming_soon/requested). Users see "Coming Soon" badge on not-yet-available metrics. If a user requests a feature, admin enables it for them. Requires backend KPI definition table + admin API + dynamic frontend registry replacing the hardcoded `kAllKpis`/`kAllWidgets`.

## Infrastructure â Hetzner Migration (post-POC follow-ups)
- **Graduate to a dedicated Hetzner CX22** once the co-host POC is verified (use standalone `docker-compose.prod.yml`; copy `.env` + firebase creds, `up -d`, repoint DNS, teardown co-host). See ADR-043.
- **Rotate the OpenAI API key** â the current one was surfaced in plaintext from `config.local.yaml`.
- **Update Shopify Partner app redirect URI** to `https://api.ledgerspear.com/api/v1/integrations/shopify/callback` (else OAuth/sync fails).
- [DONE 2026-07-26] Tore down GCP `ledgerspear` (Cloud SQL, VPC connector, Cloud Run, Artifact Registry deleted; Secret Manager secrets kept as backup). Billing ~₹0.
- **Backup cron** for self-hosted Postgres (pg_dump â gzip â optional Storage Box).
- **CI/CD**: replace `scripts/gcp-deploy.sh` with SSH-based deploy to Hetzner.

## Snapshot-vs-live reconciliation — subscription grain mismatch (data-pipeline bug, cross-report)
**Status:** root-caused 2026-07-29 (DB-confirmed, churn ruled out); grain decision DEFERRED — see options below.

- **Symptom:** daily snapshots over-count subscriptions vs the live table. On app `a4d7dfd1…` the Jul-29 snapshot recorded **1016** subs (all SAFE, 0 churned, `updated_at` = last sync 03:12) while the live `subscriptions` table holds **926** (all SAFE, 0 churned) — a 90-row gap. Surfaced by the Active Customers report; **ADR-045** already moved that report's *headline* to the live count as a workaround, but the **trend line** and every other snapshot-sourced number (MRR trend, Risk counts) still over-count.
- **Root cause — grain mismatch between counting and storage:**
  - `LedgerService.rebuildSubscriptions` (`ledger_service.go:156`) builds **one subscription per `myshopify_domain`** → 1016 in-memory.
  - The snapshot is computed from that **in-memory pre-persist** slice — in `RebuildFromTransactions` (`:133`) *and* in `BackfillHistoricalSnapshots` (`:379`) — so it records 1016.
  - But `subscriptions` persists with **`ON CONFLICT (shopify_gid)`** (`subscription_repository.go:36`), and `ShopifyGID = lastRecurring.SubscriptionGID`. When multiple domains share one non-empty Shopify AppSubscription GID (store renamed / reinstalled / dev→prod, or repeated GIDs in Partner API data), the upsert collapses them → 926 rows. (Empty GID → per-domain hash fallback, unique, no collapse.)
  - Net: metric counts **per-domain (1016)**, system of record stores **per-shopify_gid (926)**.
- **Two aggravators (both real):** (1) *two writers for today's snapshot* — `RebuildFromTransactions` writes it, then `BackfillHistoricalSnapshots` overwrites it, neither reflecting the persisted 926; (2) the *backfill trend never reflects churn* — `allTxsSoFar` is cumulative and an `ACTIVE`-status sub short-circuits to SAFE in the risk engine, so the line is monotonic (49→1016) by construction.
- **Confirming queries (run on Hetzner `ledgerguard-db`):** (1) `SELECT count(DISTINCT myshopify_domain) FROM transactions WHERE app_id=… AND charge_type='RECURRING' AND transaction_date >= now()-interval '1 year';` (expect ~1016); (2) group those recurring txs by `subscription_gid HAVING count(DISTINCT myshopify_domain) > 1` (expect ~90 excess domains). If a GID spans genuinely-distinct stores, per-domain is right; if it's dev/prod dupes of one store, per-gid is right.
- **Fix — DECIDE THE GRAIN, then align both sides (counting == storage):**
  - **Option A — per `shopify_gid` (→926):** dedup the rebuilt list by `shopify_gid` before metrics + persist. Snapshot == live, no migration, smallest change. Merges domains sharing a GID.
  - **Option B — per store/domain (→1016):** change the UNIQUE constraint to `(app_id, stable_domain_key)` (matches the `stable_domain_key` "survives reinstalls" design + "paying merchants" wording). Needs a migration; splits genuinely-shared GIDs.
- **Regardless of grain:** (a) stop double-writing today's snapshot (let the backfill own the whole series, or have the rebuild skip today when backfill runs); (b) add a reconciliation validator (snapshot subs == live subs on the sync day) to catch future drift; (c) make the backfill trend reflect churn so it isn't monotonic.

## App-event ingestion coverage — widen for the Activation funnel (P2)
The Activation report (Growth · Archetype E, shipped) joins RELATIONSHIP_INSTALLED + SUBSCRIPTION_CHARGE_ACCEPTED app-events ↔ subscriptions into an install→started→paid funnel. The **dev-10-cap is now removed (ADR-046)** — events are fetched for all subscriptions. **One structural limit remains** in `internal/infrastructure/queue/processors/event_processor.go`:
- **Per-subscription event fetch** (`:62-85`): the processor iterates existing subscriptions to get shop GIDs, so it only fetches events for shops that **already have a subscription**. Installs by stores that never subscribed (the top of the funnel) are only captured via real-time webhooks, not backfill — so the install universe is still under-counted historically.
- **Fix:** drive event fetch from the install-event/store universe (or a store list) rather than only existing subscriptions, so non-converting installs are captured. Then the funnel's Installs stage reflects reality. Same event pipeline also feeds the Installs report and Uninstall Context.
- **Resolved (ADR-046):** the `DEV LIMIT` 10-subscription caps in the event + status processors, and the 1-month/12-month sync windows (now full history from `SyncHistoryStart`).

## Observability — what the logging chain does NOT cover (P2, parked 2026-12-16)
Deferred scope, lifted from the "What this does not include" section of
`docs/derivations/logging-and-log-search.md` (the WANT→NEED→ADD derivation of the logging
system). Parked for a later pass — nothing here is in progress. Steps ⑯-⑱ referenced below
are the unbuilt phases of `docs/LOGS_MCP_SETUP.md` (ES store / retention+mappings /
Vector shipper + MCP access).

- **Metrics and traces.** Logs only. No Prometheus, no OpenTelemetry, no spans. `request_id`
  is a correlation id, not a trace id — nothing propagates it to an external service and
  nothing accepts an inbound `traceparent`. Decide deliberately if/when a second service
  appears, because retrofitting trace context across the queue hop is the expensive part.
- **Alerting.** Nothing watches these logs. No rule fires on an error rate, a sync
  `partial_failure`, or the 503 repo-error signature. The runbook anticipates a
  `/debug-ledgerguard` skill capturing query recipes after the first real debugging
  session; that session has not happened.
- **Frontend logs.** `frontend-flutter` is outside the chain entirely. Mixpanel analytics
  exists separately and is not part of this pipeline.
- **The audit log is NOT this.** `audit_logs` is a product feature with its own retention
  (`AUDIT_RETENTION_DAYS`, **default 0 = keep forever**) and its own GDPR exposure — it
  stores request IPs + user agents. It is a database table, not a log stream, and ⑰'s
  15-day ILM cliff has nothing to do with it. Do not conflate the two when reasoning about
  retention commitments. **Action when the host returns: set a real retention value** — the
  machinery shipped in PR #94 and is switched off.
- **Log-based access control.** The read-only ES key in ⑱ scopes to **indices, not tenants**.
  Anyone who can query the store reads every org's lines; `org_id` is a filter for
  convenience, not an isolation boundary.
- **PII review of log contents.** Nothing audits what gets written into `message` fields or
  structured values. **Corrected 2026-12-16 — this is not merely a future risk: three sites
  already log plaintext email addresses**, `application/service/org_service.go:173`,
  `interfaces/http/middleware/auth.go:115` (which also logs `firebase_uid`), and
  `infrastructure/external/email_noop.go:21` (`zap.String("to", msg.To)`). Combined
  with the index-not-tenant scoping above, shipping Phase 3 as specified turns the log store
  into a searchable email index. **Decide before ⑱ ships** — drop the field or hash it;
  cheap now, a reindex later. Related: the revenue-API audit sanitiser's denylist
  (`revenue_api/.../audit_logger.go:116-119`) is substring-based and has no `email`/`mail`
  entry, so an `?email=` query param would be captured verbatim (latent — no such endpoint
  today).
- **Any of ⑯-⑱ actually working.** Stated loudly because the derivation reads as a finished
  system and is not: no log store running, nothing shipping to one, no MCP connection. What
  exists today is well-structured ECS JSON going to `docker logs` — on a host that is itself
  currently down (`docs/DISASTER_RECOVERY.md`). ⑯ is written but unmerged (PR #108).

## Ops alerting — design + rule table (P2, parked 2026-12-16)
Nothing watches the system today (see the Observability section above). This is the agreed
shape when it gets picked up. **Distinction that matters:** *product* alerts ("this merchant
is churning" → the user) already exist — `application/scheduler/notification_scheduler.go`,
FCM via `infrastructure/external/firebase_messaging.go:35`, per-user prefs, device tokens.
*Ops* alerts ("the system is broken" → us) do not exist at all. This entry is ops only.

**Core design call: alert on STATE, not on log lines.** Most of what we'd want to know
already has a DB row — `sync_jobs.status` carries `partial_failure`
(`domain/entity/sync_job.go:18`, set at `queue/processors/full_sync_processor.go:204`).
Querying that column beats pattern-matching log text: it can't break when someone rewords a
log string, and **it works today without Elasticsearch**. Log-based rules only earn their
place for things with no state record (panics, 5xx spikes) — a later, smaller slice.

### Rule table (deliberately short — a muted alerting system is worse than none)
| Alert | Source | Why |
|---|---|---|
| `/health` unreachable 2 min | External pinger | Host/container death |
| Nightly backup ping missing | Dead-man's switch | Silent data-loss risk |
| Sync `failed` / `partial_failure` | `sync_jobs` table | Core pipeline broken |
| No successful sync in 24h for an active app | `sync_jobs` table | Catches *stopped*, not just *failed* |
| Postgres or Redis unreachable | Deepened `/health` | Everything else is downstream |

### Implementation order
1. **External black-box check — no code, ~10 min, free.** Healthchecks.io / UptimeRobot /
   Better Stack hitting `GET /health` (`backend/internal/interfaces/http/router/router.go:144`,
   corrected 2026-12-25 — line numbers shifted and the bare filename used before was ambiguous
   against the second `router.go` under `internal/revenue_api/`). Covers the
   one case nothing internal can: the whole box is gone — which is what happened in 2026-09.
   An internal watcher is the thing that dies in that scenario. **Can be set up before the
   host returns**, so it's watching from the moment DNS repoints. Add a **dead-man's-switch**
   on the DR runbook §5 `pg_dump` cron (cron pings on success; alert when pings stop) —
   backup-didn't-run is silent by nature.
2. **`ops_alert_scheduler.go`** beside the existing four in `application/scheduler/`. Every
   ~15 min, query the rule table's DB-sourced conditions. Needs: **dedupe/cooldown** (one
   alert per condition per hour via a Redis key + TTL) and a **kill switch**
   (`OPS_ALERTS_ENABLED`) — an alerting loop that fires every tick during an outage is how
   people learn to ignore alerts.
3. **Delivery = Telegram/Slack webhook, not email.** The `EmailSender` seam from PR #98
   exists but is a no-op (`infrastructure/external/email_noop.go:20`); real email means a
   provider + SPF/DKIM/warmup. A webhook sender implementing the same interface is one HTTP
   POST. (Note `email_noop.go:21` currently logs the recipient address — see the PII item.)
4. **Log-based rules: DEFER until ES is running and has spare RAM.** Trap to know first:
   Phase 1's compose sets `xpack.license.self_generated.type=basic`, and **Watcher is not in
   the basic license** — so log-based alerting means ElastAlert2, another container on a box
   already capped at 512 MB ES heap and shared with checkoutmate. Not worth it for the
   handful of rules that genuinely need log text.

**Blocked on:** a running host for 2-3 (1 is not blocked). Step 2 is TDD-able offline
against a fake clock + stub sender, so it can be built before the host returns.

## F139 — the half deliberately left alone (2026-12-23)

`lastRunDate` is set **before** `enqueueAll`, so an app skipped at 03:00 gets no second
attempt that day. Left as-is: the natural fix (set it only after a successful run) makes the
scheduler re-enter every `checkInterval` for as long as the condition persists, and the usual
persistent condition is exactly the one that caused the skip. A retry is only worth adding
alongside a backoff, and the two changes made instead — the skip is now logged and counted, and
an orphaned `pending` row is reclaimed within one sweep rather than at the next process restart
— remove the case that made a retry matter.

Revisit if the Warn "catch-up did not cover every app" shows up with a non-zero
`skipped_already_active` against apps whose blocking job is genuinely still running.

## F141 — the UI half, deliberately left (2026-12-23)

`partial_failure` is now actually written and survives the worker, and the API exposes it.
Nothing displays it. `SyncJob.isActive` in `sync_status_service.dart` correctly excludes it so
polling stops, but the Flutter app never surfaces a job's terminal status at all — a partial
sync looks exactly like a clean one to the user. `apps_screen.dart` shows `app.syncStatus`,
which is a different field.

Left out because it is a UI decision (where it belongs, what it says, whether it is dismissible)
rather than a code fix, and inventing a surface is how the fabrications in Stage B happened.

The backend half is done: a partial sync is now distinguishable from a clean one by anything
that reads the job row.

## F110's other half — the Bloc app's PlanTier conflates FREE and STARTER (2026-12-23)

`frontend/app/` (the stale, undeployed Bloc app) defaults a missing `plan_tier` to `STARTER`,
which F110 names. Changing that default alone would be a **no-op**, because the enum has no
`free` value at all:

- `PlanTier` is `{starter, pro}`; `static PlanTier get free => PlanTier.starter`
- `fromString('FREE')` returns `starter`
- `starter.displayName` is **"Free"** and `starter.isFree` is **true**

So a real STARTER (paid) user is displayed as "Free" and reports `isFree`, and FREE and STARTER
are indistinguishable throughout. A correct fix adds `free` and splits `fromString`,
`displayName`, `isFree` and the `displayName` switch.

**Deferred, not fixed:** the app is not deployed (CLAUDE.md §11 — `frontend-flutter/` is live),
and shipping the one-line default change would be a cosmetic no-op labelled as a fix. Do this
if `frontend/app/` ever becomes the migration target.

The live app is fixed: absence and `""` both yield `FREE`, and the app-limit copy names a tier
only when one is known.

## F108's other half — refunds and chargebacks are still not recorded (2026-12-23)

The *structural* half is fixed: a payment-level event no longer exits at "Billing subscription
not found", because `HandleWebhookEvent` now decides on the event type before unmarshalling a
subscription. Those events are logged by name as unhandled-by-type.

They are still not **recorded**. There is no refund reference anywhere in the billing service,
client, handler or entity, and no column and no table for one. A fix needs either a
`billing_refunds` table or a refund status on `billing_subscriptions`, i.e. migration 000052 —
which waits on 000045–000051 actually executing, since stacking an eighth untested migration is
worse than waiting.

What a complete fix owes: `refund.created` and `payment.failed` recorded against the
subscription they belong to (Razorpay's payment entity carries the subscription id, so the link
exists in the payload), and a decision on whether a refund affects entitlement.

## Should `partner_accounts.partner_id` be unique? (2026-12-24, F84)

It has a plain index and **no unique constraint** in any migration, so two partner accounts can
carry the same Shopify Partner organisation id. `FindByPartnerID` was a single-row `QueryRow`
over it with no ordering, so which account answered could change between identical calls — that
half is **fixed**: it now orders by `created_at, id` and limits to 1.

What is not decided: **may two LedgerGuard users each connect the same Shopify Partner org?**

- If **no** → add `UNIQUE (partner_id)` and the ordering above becomes redundant. Note this
  would start failing inserts that succeed today.
- If **yes** (colleagues in one Partner org, each with their own LedgerGuard login) → the
  constraint must stay off, and anything resolving *by* `partner_id` has to tolerate several
  matches rather than assume one.

Deliberately not answered by a bug fix. `TestPartnerID_HasNoUniqueConstraint` fails if a
migration adds the constraint, so the question gets reopened rather than silently settled.

---

## Injectable clock on `LedgerService` (from ADR-062 / F92)

ADR-062 makes "a later replay reproduces earlier days exactly" a load-bearing property —
the disaster-recovery plan depends on it. `TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays`
pins the leakage half of it (later transactions must not change earlier days) but **cannot**
pin the other half: a `time.Now()` creeping into the historical derivation path. Both
replays in a test run milliseconds apart, so the wall-clock mutation produces the same
wrong answer twice and the test passes. Confirmed by mutation, and stated in the test's
own comment rather than papered over.

Closing it means a clock seam on `LedgerService` (`func() time.Time`, defaulting to
`time.Now`), so the second replay can be run "a month later" and the historical rows
compared. Touches the rebuild path, so CLAUDE.md §6 applies — confirm before doing it.

Until then the defence is review: anything under `BackfillHistoricalSnapshots` must derive
from `snapshotDate`, never from the wall clock. The one legitimate `time.Now()` is the cap
that stops the loop running into the future.

---

## No unfreeze handler on the webhook path (from F146)

`ProcessBillingFailure` now records a payment failure as `FROZEN` and lets the classifier
decide the risk. There is **no counterpart for recovery**: nothing on the webhook path
handles `SUBSCRIPTION_CHARGE_UNFROZEN`, so a store whose card succeeds on retry stays FROZEN
until `ApplyEventStatus` reconciles it on the next sync.

That is acceptable — the sync is the authority on status and runs nightly — but it is an
asymmetry, and the Partner API models these as a pair. Mantle's own event pipeline
(`~/development/reference/mantle-brain/customer-events/implementation-spec.md:232-233`) maps
`SUBSCRIPTION_CHARGE_FROZEN` and `SUBSCRIPTION_CHARGE_UNFROZEN` as mirror transitions, taking
MRR to 0 and restoring it. Ours is gentler — FROZEN moves MRR into Revenue at Risk rather
than zeroing it — but it is one-directional.

Worth doing only alongside F74: an unfreeze handler on an unauthenticated endpoint would let
anyone clear a real payment failure, which is the more dangerous direction of the two.

---

## ✅ DONE — all 18 `?? DateTime.now()` parse fallbacks removed (2026-12-24)

Both earlier entries are superseded. Every one is gone, and the nineteenth was never a
defect: `ChatMessage`'s `timestamp ?? DateTime.now()` stamps a message being created now.

`TestNoNowFallback` discovers any new one by walking `lib/`, with that single file allowed
by name — so a reviewer seeing the pattern in the tree can tell which kind it is without
having to judge.

The three decisions the old default made silently now live in
`lib/core/utils/nullable_dates.dart`: undated sorts **last** in both directions, undated is
**excluded** from a date range, undated **renders as an em dash**. An invitation with no
readable expiry counts as **expired**, because it is a credential.


## MRR movement breakdown needs a server-side source (2026-12-24)

`MetricsService.fetchMrrMovements` returns empty. It used to fetch each month's MRR, take
the net month-over-month delta, and assign it wholly to NEW (if positive) or CONTRACTION (if
negative) — then render four bars labelled new / expansion / contraction / churn.

A month where one store upgraded by $500 and another churned for $500 nets to zero: the
chart drew four empty bars and reported a quiet month. And a real +$500 was always
attributed to new business, never to expansion, because arithmetic over one number cannot
tell them apart.

**Attribution is the entire reason anyone opens that chart**, and attribution was the
invented part. Computing it properly needs per-subscription movement on the server — which
is exactly what Mantle's `customer-events` pipeline builds
(`~/development/reference/mantle-brain/customer-events/implementation-spec.md`): a per-install
state machine over the Partner API event feed, carrying `netChange` per transition. We
already ingest that feed.

Until then the Revenue tab's existing empty state says the breakdown will appear once there
is enough billing data, which is true.

---

## ✅ DONE — Mock server binds to every interface with no auth (2026-12-24)

Fixed the same day: `app.rb:14` now binds `127.0.0.1`, overridable with `MOCK_BIND` for the
deliberate case. The entry below is kept for the reasoning.

## (fixed) Mock server binds to every interface with no auth (2026-12-24)

`mock-shopify-api/app.rb:9` sets `bind, '0.0.0.0'`. The admin UI at `:4000/admin` has no
authentication of any kind, and it ships a webhook tester that POSTs to **any
`backend_url` the caller types** (`app.rb:203`).

On shared wifi, anyone on the same network can open `http://<dev-machine>:4000/admin` and use
it to fire requests at any address they choose, including ones only that machine can reach.

**Blast radius is small:** no real credentials in it (the fixtures under `data/` are
synthetic), it is never deployed (no reference in `deploy/` or any workflow), and the README
documents it as a local tool.

**Fix is one line:** bind `127.0.0.1`. A dev tool with no auth should not listen on every
interface, and that removes the category rather than mitigating it.

While there: its port 4000 is outside this project's assigned block in
`~/.claude/port-registry.md`.

*Found by inspection after a question about OWASP ASVS / CIS — the admin product checked out
(auth + platform-admin gate, mounted only when both exist; `/internal` uses a constant-time
comparison and refuses when unconfigured). The mock server was the soft spot.*

## Audit and authentication (deferred 2026-12-24, ADR-065)

- **Login/session auditing via Firebase Identity Platform.** The backend cannot see a failed
  password attempt — Firebase authenticates the client directly, so `auth.go:75` only ever
  receives an already-minted token. Real authentication history has to come from Firebase's own
  logs. Nothing in our code may be named a "failed login".
- **An IP rate limiter in front of `Authenticate`.** Prerequisite for recording rejected tokens as
  audit rows: without it, one anonymous request causes one database insert. No limiter exists in
  the middleware stack today (the only one is `APIKeyRateLimiterMW`, on the revenue API).
- **Durable non-admin audit writes.** `AuditService.Log` is a fire-and-forget goroutine; a row can
  be lost on shutdown with nobody told. Needs an outbox or a transactional write.
- **API-key lifecycle auditing.** `LogAPIKeyCreate`/`Revoke` have no callers, but the keys live in
  `internal/revenue_api/` with its own `api_audit_log` table. Wiring the platform service in would
  give key lifecycle two audit homes — needs its own ADR first.
- **12 of 15 `AuditService.Log*` helpers still have no caller**, and 10 of 23 `AuditAction`
  constants have no helper at all. A constant with no producer reads as a working feature for the
  same reason a helper with no caller does.
- **Alerting** on any of the above. Nothing reads the audit log except the `/admin/audit` page.

## Session policy from a second source — considered, not built (2026-12-25)

Asked whether the idle-timeout policy should also come from Firebase (Firestore/Remote Config)
so it survives the backend being down.

**No.** The value it buys is "change the timeout during a backend outage", and during that
window the timeout does nothing useful: the refresh token only unlocks our API, so if the API is
gone there is nothing to reach. The compiled 30-minute fallback already covers the outage.

What it would cost: two sources of truth for a security control (needing a most-restrictive-wins
rule that nothing would test), and a new attack surface where there is none today — Firestore
rules got wrong once makes the document writable, someone sets `idle_timeout: 99999`, and the
control is gone with no deploy and no trace. Today the only way to change it is an env var on a
box we control.

**Revisit for a different feature:** a global kill switch — "sign everyone out right now",
reachable when the backend is not. That is worth building the day it is needed, and it is not a
duplicate of this number.

## Native app lock (biometric / device PIN) — for the store release (2026-12-25)

Face ID / Touch ID / fingerprint / device-PIN unlock on returning to the app, the way banking
apps do it. **Trigger: the Play Store and App Store release.** Deferred only because today CI
builds the APK and throws it away — no signing config, no fastlane, no store listing — so it
would ship to a platform with no users. `local_auth` is the package; roughly half a day.

**Two layers, not a replacement.** A lock is fast re-entry over a session that is still live:
the refresh token stays on the device the whole time. The idle sign-out (merged 2026-12-25) is
what actually *ends* the session and revokes at Firebase. Shape:

```
backgrounded > lock_after (~60s)  →  lock screen  →  biometric/PIN  →  resume
idle > idle_timeout (30m)         →  full sign-out + revoke   (already built)
```

**The rule to build it under:** if no biometric is enrolled, the hardware is absent, or the
check fails or is cancelled — **fall back to full sign-out, never to unlocked.** "Cannot ask"
is not "allowed". That is the same shape as `AUDIT_RETENTION_DAYS=0` meaning keep-forever: the
absent case silently choosing the most permissive answer. A three-state verdict
(unlocked / refused / unavailable) rather than a bool makes it hard to get wrong by accident.

**It does nothing for web**, which is where every current user is — `local_auth` is a platform
plugin and the web build has no platform authenticator. So this is mobile-only value, which is
the other reason it waits for mobile to exist.

`lock_after_seconds` belongs in the same `/me` `session_policy` block as the idle timeout, so
it is tunable without a release.

---

## Currency display: three things the 2026-12-25 branch deliberately did not fix

Recorded at the end of the whole-branch fix wave. None of these is a regression; all three are
honest statements of where the feature stops.

### 1. The preference is global; three surfaces honour it

`user_preferences.currency` is one value for the whole account, but only `/metrics`,
`/metrics/latest`, `/reports/mrr` and `/reports/earnings` convert. Every other money-bearing
surface — the remaining ~15 reports, the payout screens, the public Revenue API — renders
native figures.

So a user who picks INR sees **₹ on three screens and $ on twenty**, with nothing on those
twenty saying why. A reasonable person concludes the preference is broken, or worse, reads a
native dollar figure as rupees because the setting says INR.

Two possible answers, both product decisions:
- **a per-screen native marker** — the shape the dashboard's forecast and MRR trend cards
  already use ("— native" plus a one-line note), applied to every unconverted money surface
  while a conversion is active; or
- **a documented statement of scope** — say in Settings which surfaces the preference affects,
  and stop implying it is global.

The marker scales badly (twenty screens to touch, each needing to know the global preference);
the statement is cheap but leaves the user doing the translation. Converting all twenty is the
third option and the most expensive: each one needs its own policy choice (flow vs period-end)
and its own mixed-currency guard.

### 2. F27's new asymmetry — PARTLY CLOSED 2026-12-30 (MRR + Earnings only)

**2026-12-30 (user-visible-defects Task 4):** the MRR report (`mrr_report_handler.go`) and
Earnings report (`earnings_report_handler.go`) — the two handlers this asymmetry was
originally diagnosed against — now 503 on the native path too, with the same
`SubscriptionCurrencyBreakdown`/`CurrencyBreakdown` check (`len(known) > 1`), so for THOSE
TWO reports a mixed dataset behaves the same way converted or not: refuse. Decision was
refuse, not convert (would invent a rate) or bucket (see below, still not done).

**Still open: every other report handler.** `active_customers_report_handler.go`,
`churn_handler.go`, `retention_handler.go`, `revenue_at_risk_handler.go`,
`revenue_mix_report_handler.go`, and the rest of the ~14 handlers that read
`reportCurrency`/`reportCurrencyFromSubs` and friends have NO currency-breakdown check at
all — a mixed-currency app still gets a 200 with cents summed across currencies and
labelled with whichever came first on every one of those. The asymmetry table below still
describes those handlers exactly as it did before this fix; only MRR/Earnings graduated out
of it.

| Request (MRR/Earnings, as of 2026-12-30) | Result |
|---|---|
| `?display_currency=INR` | **503** `cannot convert: this report mixes more than one source currency` |
| native (no parameter) | **503** `this report mixes more than one currency and cannot be summed into one native total` |

| Request (every other report handler, unchanged) | Result |
|---|---|
| `?display_currency=INR` (where supported) | **503** |
| native (no parameter) | **200**, cents summed across currencies, labelled with whichever currency came first |

Fixing the remaining handlers the same way (native refusal) is cheap and mechanical — the same
two-line guard, copy-pasted ~14 times — and was not done this round only for lack of scope, not
because it's hard. Fixing it *properly* (bucketing by currency instead of refusing) still means
`daily_metrics_snapshot` can no longer carry one total per (app_id, date). Migration 000057
explicitly declined to re-key the table — three finders and 26 call sites change meaning with no
compiler error — and named the preferred shape: a child table whose parent stops carrying
totals, **not** a second place the same total lives.

### 3. ~~Conversion cannot reach before 2024-01-01~~ — PARTLY CLOSED 2026-12-25

**The floor is now 2005**, pinned by `TestFXRateScheduler_DefaultFloorPredatesShopify`, which
fails both if it is narrowed past Shopify's 2006 founding and if it is widened before the euro
existed in 1999 (ECB has nothing to serve earlier). The existing floor test injected its own
value, so nothing had pinned the shipped constant — which is how 2024 went unnoticed.

Was: `fxRateFloorDate` was 2024-01-01 and `fx_rates` held nothing earlier. `ConvertFlow` prices
each earnings row at its own transaction date, so **one pre-2024 charge 503'd the whole earnings
report** — a partner with four years of history could not see any converted earnings at all.

**On-demand fetching was considered and rejected.** Pulling a missing rate at request time would
put an external API call back on the request path, which ADR-067 forbids precisely so a
Frankfurter outage costs staleness rather than a failed page. It also buys little: the backfill
is **one time-series request per pair whatever the range**, weekends and holidays are absent from
the response rather than padded, and the table is append-only so a re-run inserts nothing. 2005 is
roughly 5,500 rows per pair, fetched once.

**Still open, and the reason this is only partly closed:** widening moves the cliff rather than
removing it. A date genuinely outside any rate source still fails the entire report.
- **Convert what can be converted and mark the rest unconverted per row.** The only option that
  stays honest for an unreachable date. Per-row `rateDate` already exists on `earningsCharge`,
  so the shape is there — the row would carry an empty basis and render unlabelled, which
  `formatMoneyCents` already does correctly.
- **Name the unreachable rows in the 503 body**, so the user can narrow the range themselves
  rather than guessing. Cheap, and strictly better than today's opaque failure.

### 4. (smaller) A settlement currency outside the list 503s

`currency.SettlementCurrencies` is `EUR, INR, USD` — a hand-maintained list, because nothing in
the schema enumerates the currencies actually in use. A partner settled in GBP who asks for USD
gets a 503: correct (we hold no rate) but a refusal, and nothing tells the operator to extend
the list. A startup check that compares `SELECT DISTINCT currency FROM transactions` against
the list, and logs the gap, would turn a silent refusal into a visible one.

### The same unknown-currency sentinel survives in a fourth table

`subscriptions.currency` is still `VARCHAR(3) DEFAULT 'USD'` (`migrations/000005:9`) — the
branch that removed this shape from `transactions` (000056) and `user_preferences` (000059)
never touched it.

**Latent, not live.** The ledger rebuild always sets the column explicitly from the last
recurring charge, whose currency is now `""` when unknown, so the default never fires on any
current write path. It would fire on an INSERT that omitted the column, and there is nothing
stopping someone adding one.

Noted while updating `docs/ER_current.puml` for the currency work — the ER diagram now carries
the marker. Closing it is one migration plus a check that no code depends on the default. The
backfill question is the same as 000056's and gets the same answer: a historical `'USD'` cannot
be distinguished from the sentinel, so existing rows are not rewritten.

### ~~Recovery releases a lock by the job it names, not by the job that holds it~~ — FIXED 2026-12-25

`LockManager.ReleaseLockIfNoHeartbeat` checked `heartbeatKey(jobID)` — the heartbeat of the job
the sweep was *examining* — and then deleted `lockKey(appID, syncType)` unconditionally. Those
are different grains, so two `sync_jobs` rows sharing one lock key, one stale and one genuinely
live, ended with the live one's lock deleted.

**Fixed in PR #183 (I9/I10).** The function is now
`LockManager.ReleaseLockIfJobDead(ctx, appID, syncType, jobID, workerID) (jobDead bool, err error)`
and its Lua compares the lock's value to the examined job's `WorkerID` before the `DEL`. A job
with no `WorkerID` (never reached `MarkStarted`) deletes nothing: a lock we cannot prove we own
is not ours to remove, and a genuinely stale key expires on its own `lockTTL`. `jobDead` keeps
its original meaning — "the heartbeat was absent", not "a key was deleted" — which the rename
and the named result now make hard to conflate again; that conflation was itself a bug once.
Pinned by `TestReleaseLockIfJobDeadDoesNotDeleteAnotherJobsLock` and
`TestReleaseLockIfJobDeadWithNoWorkerIDDeletesNothing`.

**The parking rationale was wrong, and worth recording as such.** It said closing this "needs a
key redesign — store the job id in the lock value, or key the heartbeat by the lock — because
Redis holds no holder→job mapping to consult". There was a mapping all along, just not in Redis:
`entity.SyncJob.WorkerID` (`sync_job.go:51`) records the worker that took the lock, and the sweep
is holding that row when it calls. The fix was one `GET` in a script that was already running,
not a redesign. The lesson is the one this file keeps relearning: an item parked on "the data
does not exist" deserves a second look for where else the data might live.

**Still open, and NOT fixed by this:** the steal path below has the same grain mismatch and a
worse effect, and fencing is still absent.

### `DeleteHeartbeat`'s error is discarded after a confirmed release

`backend/internal/infrastructure/queue/recovery.go:519` — `_ = rs.lockManager.DeleteHeartbeat(...)`.
Pre-existing, and left alone by the Task 3 fix that conditioned everything around it on the
release outcome. A failed delete leaves a heartbeat key for a job recovery has already decided
is dead, so for up to `heartbeatTTL` (20 minutes, `lock.go:17`) that job reads as alive to every
`HasHeartbeat` caller — including the worker steal path — and cannot be reclaimed.
(Corrected 2026-12-25: line numbers moved from `:301`/`:14` — the release call is now inside
`releaseIfDead`, which also renamed the release function to `ReleaseLockIfJobDead`.)

Noted by the Task 3 re-review as out of scope for that round's findings. The fix is one error
branch; the reason it is not in phase 1 is only that nothing pinned it and the round was already
at its scope.

### A sweep wrapper that only tests call

`RecoveryService.recoverOrphanedPending` (`backend/internal/infrastructure/queue/recovery.go:460`)
wraps `recoverOrphanedPendingImpl` in `withSweepLease`. After Task 4 of the phase-1
multi-instance work collapsed three lease names into one, `recoverStuckJobsImpl` calls the
impl directly — because the wrapper would try to take a lease its caller already holds and
would therefore always decline. That left the wrapper with **no production caller at all**;
a tree-wide grep finds it only in two test goroutines.

It is inert rather than broken, and it is listed here rather than deleted because the two
tests that reference it are the ones pinning the wrapper's own decline behaviour, which is
still the right behaviour if anything ever calls it again.

**Why it is worth recording at all:** this is the shape that has bitten this codebase
repeatedly — a repository method with no caller, an endpoint with no client, an audit helper
with no call site, a redaction on a dead path. A function reached only by its own tests reads
as production wiring to anyone grepping for it. Either wire it or delete it with its tests;
leaving it is the option that looks like neither decision was made.

### Public `/health` discloses the healthy-path schema version

`backend/internal/interfaces/http/handler/health.go:92` (the `default:` branch of the
schema switch) still sets `resp.Schema = "migrated (v%d)"` on the 200 path, and `/health`
is unauthenticated and publicly reachable (mounted outside every auth group at
`backend/internal/interfaces/http/router/router.go:144`, corrected 2026-12-25 — the bare
filename used before was ambiguous against the second `router.go` under
`internal/revenue_api/`, proxied by the shared nginx at `location /`). Task 6 (multi-instance
phase 1, 2026-12-25) added a 503 "schema behind binary" case for the unhealthy path and
deliberately kept that new case's public body free of version numbers and the word
"behind" — but left this pre-existing healthy-path disclosure untouched, as directed by
the task brief: narrowing it is a separate change with its own monitoring consequences
(an operator or alert that currently scrapes `schema: "migrated (vN)"` from `/health`
would need a different source once it's removed).

Not fixed here. If it gets picked up, check what (if anything) reads the version off the
public healthy-path response before removing it.

### Shopify's webhook endpoints never call ClaimDelivery

Task 9 (multi-instance phase 1, 2026-12-25) added `processed_webhooks` +
`PostgresProcessedWebhookRepository.ClaimDelivery(ctx, provider, deliveryID)` — deliberately
provider-generic (the `provider` column holds `"razorpay"` today, but the table and the
dedupe query carry no Razorpay-specific shape). Only `BillingHandler.HandleWebhook` calls it.

Shopify's five webhook endpoints already capture `X-Shopify-Webhook-Id` and read it nowhere:
`backend/internal/interfaces/http/handler/webhook.go:61, 92, 117, 142, 167`. They are behind
`cfg.WebhookVerifyEnabled`, which defaults to `off`
(`backend/internal/interfaces/http/router/router.go:162`, corrected 2026-12-25 for the same
bare-filename ambiguity as above, `config.go:496-518`), so
they are dark in production and a duplicate Shopify delivery is not currently a live risk —
which is why wiring them was out of scope for Task 9.

Wiring them later is mechanical given `ClaimDelivery`'s existing shape: read
`X-Shopify-Webhook-Id` at each of those five line numbers, call
`ClaimDelivery(ctx, "shopify", webhookID)` before processing, fail closed on an absent id the
same way `billing.go` does. No new migration needed — `processed_webhooks` already has no
provider-specific columns.

### Five append-only tables with no retention pruner (found by Task 11's widened guard)

Task 11 (multi-instance phase 1, 2026-12-25) widened `TestEveryTableIsEitherPrunedOrExemptWithAReason`
(`backend/internal/infrastructure/persistence/audit_retention_coverage_test.go`) from matching
tables named `*audit*` to discovering every table the migrations create. That is exactly the
change needed to catch the next `processed_webhooks` — a table with no "audit" in its name that
still grows one row per event, forever. Widening it surfaced five more tables in the same shape,
none of which have a `NamedAuditPruner` registered in `main.go`. Each is currently listed in
`retentionExempt` (`backend/internal/infrastructure/persistence/retention_exemptions.go`) so the
guard passes today, but an exemption entry for an unpruned growth table is a placeholder, not a
decision — these are findings, not settled design:

- **`fx_rates`** (migration `000058_create_fx_rates.up.sql`) — explicitly append-only by design
  (ADR-067: "Never UPDATE: a correction is a new row with a later observed_at"), and already has
  an index (`idx_fx_rates_lookup`) built for range queries, but nothing deletes old rows. Daily
  ECB rates going back to this table's creation accumulate forever.
- **`app_events`** (migration `000034_create_app_events_table.up.sql`) — raw external event log
  (`UNIQUE(app_id, shopify_shop_gid, event_type, occurred_at)`), no pruner.
- **`subscription_events`** (migration `000023_create_subscription_events_table.up.sql`) —
  lifecycle-transition log, its own comment says "Tracks all state transitions for churn analysis
  and auditing" — audit-shaped, but missed by the old name-matching guard precisely because it
  isn't named `*audit*`. This is the clearest near-miss of the five.
- **`sync_jobs`** (migration `000033_create_sync_jobs_table.up.sql`) — one row per sync job ever
  run; rows are updated in place while the job executes but never deleted once it finishes.
- **`daily_insight`** (migration `000007_create_daily_insight_table.up.sql`) — one new row per
  app per day forever (`UNIQUE(app_id, date)`), never updated after it's written, no pruner.

Follow-up: for each, either register a `NamedAuditPruner` with a real retention window (the
`processed_webhooks` / `DeleteOlderThan` pattern from Task 9 is the template) or, if a table
turns out to need every row forever for a documented reason (the way `transactions` and
`daily_metrics_snapshot` already are), upgrade its `retentionExempt` reason to say so explicitly
rather than leaving "no pruner exists yet" as the reason.

## Found by the mutual-exclusion derivation review, 2026-12-25

The phase-1 concurrency plan guarded `processJob` and then concluded that *rebuilding* was
exclusive. Nobody enumerated the other writers of the thing being protected. These three are
the result, worst first. All verified against the code.

### An authenticated HTTP route rebuilds the ledger with no lock at all — FIXED 2026-12-25 (Task 12)

`POST /api/v1/sync/{appID}` → `SyncHandler.SyncApp` → `SyncService.SyncApp` →
`RebuildFromTransactions`, synchronously. `SyncService` has **no lock manager** —
`grep -c 'lockManager\|LockManager\|AcquireLock' backend/internal/application/service/sync_service.go`
returns **0**. The handler is wired **unconditionally** at `backend/cmd/server/main.go:328`,
*outside* the `if !cfg.Queue.Enabled` block beneath it, and the route is mounted at
`backend/internal/interfaces/http/router/router.go:577`.

**No precondition and no race window.** Two concurrent POSTs — or one POST concurrent with a
queued `transaction_sync` — rebuild the same app's ledger at the same time. This is true at
ONE instance, so it belongs to phase 1 by the plan's own definition.

**The project already knows.** Task 8 of this plan made `SyncScheduler` refuse to start with
the message *"SyncService has no mutual exclusion for multi-instance use"*
(`sync_scheduler.go:48`). The scheduler that calls `SyncService` was guarded; the HTTP route
to the same service was not. The router's own comment at `:579` says "Queue-based sync routes
(alongside existing sync — zero breakage)" — the breakage is that both paths are live.

**Fixed by Task 12** (ADR-073): `SyncHandler.SyncApp` and `SyncHandler.SyncAllApps` now refuse
with 409 (naming `/api/v1/sync/enqueue/{appID}`) whenever `cfg.Queue.Enabled` is true, via a
`queueEnabled` flag set in `main.go` from the same config the scheduler already checks. The
guard lives in the handler, not the router, so an operator hitting the old path gets an
explanation rather than a 404. When the queue is off — and `SyncScheduler` already refuses to
boot in that case — the route keeps working, since it is the only sync path that exists.
Pinned by `TestLegacySyncRoutesRefuseWhenQueueEnabled`,
`TestLegacySyncAllAppsRefusesWhenQueueEnabled` and
`TestLegacySyncRoutesStillWorkWhenQueueDisabled`
(`backend/internal/interfaces/http/router/unlocked_rebuild_test.go`), mutation-checked.

`demo_service.go:160` (corrected 2026-12-25 from `:144`, which is a blank `//` line in the
comment above the call, not the call itself) is a fourth unlocked `RebuildFromTransactions`
caller, traced (not guessed) as part of Task 12 and found NOT to need this guard:
`DemoService.Enable` assigns a
fresh `uuid.New()` `app.ID` on every call (`entity/app.go:50`), so two concurrent
`POST /api/v1/demo` requests for the same partner account each rebuild a *different* appID —
there is no shared appID for them to race on, which the sync route's hazard requires. See the
new entry below for the real, lower-stakes consequence of concurrent calls.

**Fifth route found by review, fixed 2026-12-25 (fix round 1 of 5).** The fix above covered
four callers and missed a fifth: `appHandler.SetSyncTrigger`'s fallback condition was
`queueSyncService != nil`, not `!cfg.Queue.Enabled` as the original brief assumed. With
`QUEUE_ENABLED=true` and Redis unavailable at boot (`main.go` logs this as `Warn`, not
fatal), `queueSyncService` is nil, so the old code fell back to wiring the unlocked
`SyncService` as the auto-sync trigger — reachable via `POST /api/v1/apps/select` →
`AppHandler.SelectApp` → `SyncTrigger.TriggerSync` → `SyncService.SyncApp` →
`RebuildFromTransactions` (fire-and-forget goroutine, `sync_service.go:136-147`), bypassing
every one of the four guards above, in exactly the deployment state they believe they are
protecting.

Fixed by extracting the decision into `chooseSyncTriggerMode` (`cmd/server/sync_trigger.go`):
wiring the direct trigger now additionally requires `!cfg.Queue.Enabled`. When the queue is
enabled and its sync service could not be built, nothing is wired — no auto-sync, rather than
an unlocked one — logged at `Warn`. Pinned by `TestChooseSyncTriggerMode`
(`cmd/server/sync_trigger_test.go`), mutation-checked (reverting to the old nil-check made the
Redis-down case return `direct` instead of `refused`).

Also closed in the same round: the wiring itself was unpinned (`SyncHandler.queueEnabled`
defaults to `false`, so deleting `main.go`'s `.WithQueueEnabled(cfg.Queue.Enabled)` call
compiles and leaves every other test green) — now caught by an AST guard,
`TestSyncHandlerIsWiredWithQueueEnabled`
(`internal/infrastructure/persistence/sync_handler_queue_wiring_guard_test.go`), mutation-
checked the same way `schema_boot_guard_test.go` is. And the original "queue disabled" test
(`TestLegacySyncRoutesStillWorkWhenQueueDisabled`) asserted only `Code != 409`, which a 401 —
the actual prior behaviour, since the handler never got past its own user check — also
satisfied; it now authenticates and asserts the route actually completes a sync (200, real
`SyncService` run against a fake empty `AppRepository`), not merely that it avoids 409. See
ADR-073's addendum for the full writeup.

**Superseded 2026-12-25 (PR #183, I7).** `WithQueueEnabled` and the AST guard it needed are
both gone: `QueueOwnsSync` is now a required argument of `handler.NewSyncHandler` (renamed
from `queueEnabled`), so the compiler rejects the exact deletion
`TestSyncHandlerIsWiredWithQueueEnabled` used to catch, and that test (along with the setter)
was removed as redundant — see the comment at the top of
`sync_handler_queue_wiring_guard_test.go`. `TestLegacySyncRoutesRefuseWhileTheQueueOwnsSyncing`
is the current name of the refusal test this paragraph describes.

### The steal path fails OPEN on a failed liveness check — FIXED 2026-12-25

`worker.go:265` was `hasHB, _ := wp.lockManager.HasHeartbeat(...)` — the error was discarded,
so a Redis error read as "no heartbeat" and the steal proceeded against a **live** holder.
`releaseIfDead` (`recovery.go`) treated the same failure as "leave everything alone". Two
consulters of one liveness oracle with **opposite error policies**, and nothing recorded that.

**Fixed in the phase-1 whole-branch fix wave**: a `HasHeartbeat` error is now logged at Error
and treated as "assume alive, do not steal" — the same policy `releaseIfDead` already used.
Pinned by `TestWorkerSteal_HasHeartbeatErrorDoesNotSteal`
(`internal/infrastructure/queue/worker_steal_heartbeat_error_test.go`), mutation-checked.

Combined with the absence of fencing, one failed heartbeat write was still enough:
`heartbeatTTL` is 20m against a 10m beat interval (`lock.go:17-18`, corrected 2026-12-25 from
`:14-15`) — two beats of slack, not
twenty minutes of certainty — and `Heartbeat`'s error is logged and never retried. **No
duplicate `sync_jobs` row is required for two workers to rebuild one app.** This residual
risk (no fencing, a slow/stalled-but-not-erroring heartbeat) is NOT fixed by the above and
remains open.

### The steal path has the same grain mismatch as the parked sweep residual

`worker.go:261-268` reads the holder (a worker id), then `FindActiveByAppIDAndType` (the
newest row), then that row's heartbeat — and never checks that the row is the job the holder
is running. Identical to the sweep residual above, which was
**fixed** in PR #183 by comparing the lock's value to the examined job's `WorkerID` — the steal
path can do the same and has not. It is also **worse in effect**: the sweep deletes a lock and
re-enqueues, while the steal hands the lock to a waiting worker that starts the processor
immediately.

So the old framing of the sweep residual ("phase 1 narrowed this to a sweep while a duplicate
active row exists") was too kind to the steal: **the steal was never narrowed and was never
named**, and it is now the only half still open.

### Smaller, from the same review

- `recoverStuckJobsImpl` only examines a job after `StartedAt` exceeds `lockTTL` (2h), and
  checks the heartbeat *inside* that branch — so the periodic sweep reclaims nothing sooner
  than the TTL. Only the boot sweep has no age gate. This is the lock treated as the liveness
  oracle instead of the heartbeat, and `future.md`'s own "Faster periodic recovery" entry
  already parks the fix.
- The sweep lease is a lease, not a mutex: a sweep running longer than `sweepLeaseTTL` (5m)
  loses it silently and never learns, and its deferred compare-and-delete then no-ops against
  the new holder. Same unfenced shape as the worker lock, one level up.

### DailyCatchupScheduler's watermark race at N instances (ADR-071)

`check()` reads `LastRunDate` to gate whether to run, then runs the per-app sweep, then calls
`ClaimRun` after the loop — deliberately claim-after, not claim-first (ADR-071). This closes
the single-instance and normally-spaced-multi-instance cases, but NOT two instances both
reading "not yet run today" and both entering the per-app loop before either calls
`ClaimRun` within the same tick window. The bounded failure mode if that happens is a
duplicate sweep for one day — `DuplicateActiveJobError` and the queue's lock manager absorb
it downstream, so this is a tolerated harmless duplicate, not data corruption.

Closing it fully needs the original spec's claim-first, rowcount-gated write PLUS a way to
un-claim on partial failure (so one app's `DuplicateActiveJobError` or a mid-loop crash
doesn't strand the rest of that night unretried) — out of scope for phase 1. Revisit if
N-instance exactness (not just a tolerated duplicate) becomes a real requirement.

**Updated 2026-12-25 (phase 2 task 4, ADR-076).** The scheduler lease closes this **in
practice** — of N scheduler instances only one runs the pass at all — but not **in
principle**: the lease can change hands between the watermark read and the claim, which is
exactly why `enqueueAll` now aborts mid-pass at every unit of work. The downstream
absorption above still applies to whatever slips through, so this stays a tolerated
duplicate rather than corruption.

*(This entry was briefly duplicated. Task 4's brief said the race was already parked here;
a case-sensitive grep for "catchup" missed this heading's "DailyCatchupScheduler", so a
second entry was written claiming nothing was parked. Merged back into this one, which is
the original. The lesson is the grep, not the race: searching for a snake_case identifier
will not find its CamelCase spelling.)*

### DemoService.Enable can leave two demo apps for one partner account (found tracing Task 12)

`Enable` calls `Disable` (list apps, delete the `IsDemo` ones) and then creates a fresh demo
app. Two concurrent `POST /api/v1/demo` requests for the same partner account can both run
`Disable`'s list before either's delete lands, so both see the same (or no) existing demo app
and both go on to create one. Each call's `RebuildFromTransactions` is safe — see the Task 12
entry above, it runs against its own fresh `uuid.New()` appID — so this is not the ledger
race this file otherwise tracks. The consequence is a bookkeeping one: the account ends up
with two `IsDemo` rows instead of the one `Enable`'s doc comment ("replacing any existing
one") promises, and `FindDemoApp` returns whichever one `FindByPartnerAccountID` lists first.
Low value to fix (demo mode is single-user, low-concurrency by nature) — parked, not built.

### `QUEUE_ENABLED=false` no longer boots — decided, not discovered

Recorded 2026-12-25 as an addendum to ADR-073. Listed here too because the
consequence is operational rather than architectural: **Redis is now a hard
dependency for syncing.** With Redis down the backend serves normally and does no
syncing at all, rather than falling back to an unlocked rebuild.

If a future deployment needs to run without Redis, this is the decision to
revisit — not a bug to fix at the call site.

### A flaky guard on mutual exclusion, and the flake is the test being wrong

`TestOnlyOneOrphanedPendingSweepRunsAtATime`
(`backend/internal/infrastructure/queue/recovery_lease_test.go`) launches two
`recoverOrphanedPending` goroutines and asserts `sweeps == 1` after both have finished.

**The lease does not promise that.** `AcquireSweepLease` is `SET NX` plus a compare-and-delete
release, so it guarantees mutual exclusion **while held** — not a cap on how many sweeps occur
in a window. If goroutine 1 acquires, runs (fast, against an empty repo) and releases before
goroutine 2 reaches its `SET NX`, then goroutine 2 legitimately acquires and sweeps. Two
sequential sweeps is **correct behaviour** and the test reports it as a failure.

So the occasional red under parallel load is the assertion meeting reality, not a defect in
the lease. Observed once during phase 2 work; passes 3/3 alone and 6×3 in parallel when
re-run, which is exactly the signature that teaches people to re-run it.

**Why this matters more than a normal flake.** It is a guard on mutual exclusion. A flaky
guard in that position gets re-run until green as a habit, and then a real mutual-exclusion
regression gets re-run away with it.

**The fix is to assert what the lease actually guarantees:** that the two sweeps never
*overlap*. Have the fake sweep signal entry, block until both goroutines have attempted
acquisition, and assert the second attempt was refused while the first still held — or count
concurrent entries rather than total runs.

Not fixed during the phase-2 plan: it is a test-only defect in already-merged phase-1 code,
and changing it from a phase-2 branch mixes concerns. The diagnosis above is the whole job;
the edit is a few lines.

## The notification lease does not survive a handover (phase 2 task 4, ADR-076)

The scheduler lease makes exactly one instance the active one, which closes the
**concurrent** N-copies hazard for `NotificationScheduler`. It does **not** close the
**handover** case, and ADR-076 originally read as though it closed both.

`lastCheckedHour` is per-process and a freshly-constructed scheduler starts at `-1`, while
`renewOrAcquire` pushes `runNow` so a new holder runs a pass the moment it acquires — on
purpose, because the work tickers are boot-relative and a standby would otherwise be up to
a work interval late. Put together:

> A user's daily summary hour is 09:00. Holder A sends at 09:00. The scheduler service is
> rolled at 09:02 — which is how N instances get deployed in the first place. A releases
> its lease on shutdown, B acquires within one renewal interval and runs immediately, B's
> `lastCheckedHour == -1 != 9`, and **every user in that hour gets a second real email and
> push.**

Not a regression: the pre-lease `run()` also ticked immediately on start, so a restart
always did this. What changed is that the lease is now the thing being pointed at as the
fix, and it is the wrong shape for this half of the problem — no lease can help, because
the two passes never overlap.

**The closer is task 5 of this plan, not new code here.** `sent_notifications`, keyed
`(user_id, app_id, sent_date, hour, kind)`, is exactly the durable per-user-per-hour marker
this needs: the gate stops being "did *this process* already handle hour 9" and becomes
"was this user's hour-9 summary already sent, by anyone". Deliberately not built in task 4
— task 5 owns the table, and a second in-memory workaround would be a third place to get
this wrong.

## Backup/ops scripts assume a literal container name that container_name no longer provides (multi-instance phase 2, task 7)

`scripts/backup/pg-backup.sh` and `scripts/backup/restore-check.sh` default
`BACKUP_DB_CONTAINER` to `ledgerguard-db`, and `docs/DISASTER_RECOVERY.md` / 
`docs/LOGS_MCP_SETUP.md` instruct `docker exec ledgerguard-db ...` / `docker logs
ledgerguard-api`. All of these relied on `container_name` pinning the real Docker container
name to that literal string. Task 7 removed `container_name` from every service in
`deploy/cohost/docker-compose.cohost.yml` (it blocks `docker compose --scale`), so the real
container name is now compose-project-derived (observed: `cohost-ledgerguard-db-1`,
`cohost-ledgerguard-api-1` — project name `cohost` comes from the compose file's directory).
The service name (`ledgerguard-db`, `ledgerguard-api`, …) still works for container-to-
container DNS inside the compose networks, which is what the role services need — but
`docker exec <name>` / `docker logs <name>` need the actual container, not the DNS alias.
Not fixed in Task 7 (out of its file scope, and these are operational scripts the user runs
directly on the Hetzner box). Fix options for later: resolve the container via `docker
compose -f deploy/cohost/docker-compose.cohost.yml ps -q <service>` instead of a hardcoded
name, or pin `COMPOSE_PROJECT_NAME` and hardcode the resulting name, or re-add
`container_name` on a non-scaled service only (postgres/redis/migrate never scale; only
api/worker/scheduler need it gone).

## ~~FullSyncDuration is write-only on worker and permanently empty on api~~ — FIXED 2026-12-26

**Fixed** (multi-instance phase 2, task 8 fix1). This entry described `/metrics` being
reachable only on the `api` role while `FullSyncDuration` and `RateLimitWaitSeconds` are
produced inside the `worker` process, so the operator-visible registry never received an
observation. `router.NewHealthOnly` (`backend/internal/interfaces/http/router/health_only.go`)
now takes a `prometheusHandler http.Handler` and `internalMW func(http.Handler) http.Handler`
and mounts `/metrics` behind the same internal-key gate `router.New` uses — both must be
non-nil or the route does not exist, matching `router.New`'s own fail-safe contract.
`cmd/server/main.go`'s `NewHealthOnly` call site now passes `metricsRegistry.Handler()` and
`internalMW`, the same values `router.New`'s `Config` gets. Each non-`api` role now scrapes
its own process's instruments directly, rather than needing a cross-process aggregator.
See `cmd/server/metrics_reachability_test.go` (`TestMetricsReachableFromTheRoleThatProducesEachInstrument`)
for the regression guard, and
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-8-fix1-report.md` for the full
writeup. The `RateLimitWaitSeconds`/queue-depth aside above was also correct as written and
is unaffected.

## Partner API rate limiter: request-count accounting, no per-org rate override (2026-12-26, task 10)

ADR-079 moved the Shopify Partner API rate limiter to a fleet-wide Redis bucket (decision 8:
request count, not Shopify's GraphQL "cost" points — nothing in this codebase reads or
tracks that today). Real cost-based accounting, and a per-org rate override table (decision
7 made this cheap to add later — rate/burst are already passed per-call, not baked into
Redis state at bucket creation — but no such table exists yet), are both out of scope and
deferred here.

## `childWaitTimeout` is a hand-derived constant, not config-driven (2026-12-26, task 11)

ADR-080 re-derived `childWaitTimeout` to 6h from five named constants
(`fullSyncWorkersPerInstance`, `plannedInstances`, `maxConcurrentWavesPerOrg`,
`singleAppWaveDurationAtN1`, `waitMarginFactor`) baked into
`full_sync_processor.go`. It does not read `SHOPIFY_RATE_LIMIT_RPS`, `FULL_SYNC_WORKERS`, or
the actual deployed instance count at runtime — if any of those change, the constant goes
stale exactly the way the OLD 2h value did (its own comment named the same risk). Making it
a value computed from config at startup (threaded through `NewFullSyncProcessor`) would
close that gap but is a larger change than task 11's scope; deferred here.

## nginx DNS round-robin has no health check — a bad replica keeps taking traffic (2026-12-26, task 12)

Task 12 fixed `deploy/cohost/nginx-ledgerguard.conf` so `proxy_pass` re-resolves
`ledgerguard-api` through Docker's embedded DNS (`resolver 127.0.0.11 valid=10s;` + a
variable target) instead of caching the first IP forever. That buys load distribution
across however many replicas Compose scales up, nothing more.

**Named limitation: open-source nginx has no `health_check` directive** — that exists only
in NGINX Plus. DNS round-robin alone cannot remove an individual replica from rotation
based on its actual health; it only reflects which container names currently resolve.
Concretely this means:
- A replica that is up (container running, DNS entry present) but **broken** —
  deadlocked, out of DB connections, panicking on every request — keeps receiving
  roughly `1/N` of all requests (N = replica count) until something removes its DNS
  record entirely (the container stops or is killed), not until it starts failing.
- During a rolling deploy, a container the orchestrator has started replacing but not yet
  torn down can still appear in DNS and take its share of traffic mid-replacement.
- `/health`-polling from outside this nginx (e.g. Compose's own `healthcheck:` blocks)
  does nothing for this: the *proxy* layer has no mechanism to act on that signal, Plus
  or not, with this config.

**Alternatives, not implemented, for whoever scales this beyond two co-hosted instances:**
1. **Upgrade to NGINX Plus** for its `health_check` directive — simplest if cost is
   acceptable, since the config shape barely changes.
2. **Put a real load balancer in front** (HAProxy, Traefik, or a cloud LB) that does
   active health checks and owns the upstream pool; nginx here would then proxy to one
   fixed healthy address instead of doing service discovery itself. Bigger change — moves
   the "who's healthy" decision out of this shared-VPS nginx entirely.
3. **Lean on Compose's own healthcheck + restart policy** to pull a broken container down
   fast (shrinking the window a bad replica is reachable) rather than trying to make nginx
   detect it — cheaper than (1)/(2) but still probabilistic, not a real fix.
Deferred because it is out of scope for task 12 (make DNS round-robin work at all) and
because the co-hosted POC's current scale (N=2-3) makes the exposure window small; revisit
before scaling further or before this ever serves traffic nginx Plus-less and unattended.

## nginx failure mode moved from config-load to request-time (2026-12-26, task 12 review)

The resolver/variable `proxy_pass` fix above trades one failure mode for another; this is
not a drawback of the fix alone, the old form's failure mode was worse, and the comparison
is the point.

**Old (bare literal `proxy_pass http://ledgerguard-api:8080;`):** an unresolvable name was
a **config-load** failure. nginx refuses to start (or refuses the reload) and says so —
loud, immediate, and `nginx -t`/`-s reload` would have already caught it before this
section's own README checklist moves on. The actual danger with the old form was never a
loud failure; it was the opposite — nginx starting fine, caching the first resolved IP, and
silently serving that one IP forever even as Compose scaled or replaced containers, with no
error at any point.

**New (variable target through `resolver 127.0.0.11 valid=10s;`):** an unresolvable name, or
a resolved IP for a replica that has since been torn down, is a **request-time 502** instead
— there is no `proxy_next_upstream` here, a single upstream name, and nothing to fail over
to. During a rolling replace, a client's request can land in that 502 window for up to
roughly `valid=10s` after the old replica disappears, until the next per-request DNS
resolution picks up the replacement. This is bounded and self-healing (unlike the old
form's silent-forever staleness) and loud (a 502 is visible to the client and to logs,
where the old form produced no error signal at all) — strictly better, but it is a new
failure shape an operator watching error rates during a deploy should expect to see, not
mistake for an unrelated regression.

Not actioned beyond documenting it: `proxy_next_upstream` has nothing to fail over to with
a single upstream name, and widening the window further (health-checked pool, multiple
named upstreams) is the same scope as the "no health_check directive" limitation above —
deferred with it.

## Redis-backed rate limiter fail-closed now covers the interactive api surface, not just sync (2026-12-26, I3)

Known operational characteristic, not a bug to fix: ADR-079 (task 10) moved the Shopify
Partner API rate limiter to a Redis-shared bucket per org, selected once at boot
(`main.go:376-386`) and fail-closed on any Redis error (`partner_rate_limiter.go:267`,
`shopify_partner_client.go:326`). Before that change, the `api` role's `AppHandler` flows
(connecting a Shopify store, listing apps) used the in-process limiter, which has no Redis
dependency — a Redis outage only paused syncing. Now those same interactive flows share the
Redis-backed limiter and fail closed with it, because the choice of limiter is made once at
boot and does not fall back mid-flight on a later Redis blip.

**What an operator would observe during a Redis outage:** syncing stalls (expected, already
true before task 10) AND "connect a Shopify store" / "list apps" in the live app starts
returning errors (new — these previously degraded gracefully through the in-process
bucket). Not actioned: this is decision 1 of ADR-079 (fail closed) working as chosen: Redis
is already a hard dependency for syncing (locks, queue, heartbeats), so a per-call fallback
to the in-process bucket would need its own design (how does it resync with the shared
bucket when Redis comes back?) and was not part of task 10's scope. Revisit if interactive
api availability during a Redis outage becomes a real incident rather than a documented
characteristic.

## M6: `verifyVersion` returns nil on a dirty schema — safe only because of what gates it (2026-12-26)

`schema_version.go:41`'s `verifyVersion` returns `nil` (not a `SchemaBehindError`) when
`dirty` is true, even though a dirty schema is not actually verified against anything. This
is safe only as a consequence of two things happening to be true elsewhere, not because the
function itself is safe in isolation: `migrate` (golang-migrate) exits non-zero on a dirty
schema, and every role gates its own boot on a successful migration path (either its own
`migrator.Up()` on normal boot, or the one-shot `migrate` compose job's exit code the
deploy-time `depends_on: condition: service_completed_successfully` waits on). If a role is
ever started standalone against an already-dirty schema — outside either of those gates, e.g.
a manual `go run ./cmd/server` against a database some other process left dirty — it boots
and serves on that schema, `verifyVersion` having said nothing. Not actioned: no code path in
this repo currently reaches `VerifyVersion` with `dirty=true` and keeps running past it, so
there is no live defect to point at, only a latent one. Revisit if a deployment shape is ever
introduced where a role's boot is not gated on a migration step's own exit status.

## `.github/workflows/deploy.yml` — two dead jobs, one live one (noted 2026-12-28)

Kept deliberately until the new Hetzner host exists; **not** a working deploy in the
meantime. Four jobs:

| Job | State |
|---|---|
| `test` | Live, fine. |
| `deploy` (Hetzner) | **Dead.** SSHes to `/opt/ledgerspear/repo` and restarts systemd units `ledgerspear-api` / `ledgerspear-marketing` — the pre-ADR-043 arrangement decommissioned 2026-07-26. Fails on every push to `main` (currently at `Error: missing server host`, secrets unset). Setting `HETZNER_HOST`/`HETZNER_USER`/`HETZNER_SSH_KEY` would NOT revive it: the new box runs Docker Compose with three role services, not systemd. Every line of the script needs replacing. |
| `deploy-staging` (GCP Cloud Run) | **Dead.** GCP (`ledgerspear`) was decommissioned in the same July migration and `scripts/gcp-deploy.sh` is retired. Quiet rather than red only because it fires on the `staging` branch. |
| `deploy-frontend` (Firebase) | **Live and correct** — `frontend-flutter`, Flutter 3.38.7, `--dart-define=API_BASE_URL=https://api.ledgerspear.com`. This is why the file must not be deleted wholesale. |

**Plan when the host is up:** replace the `deploy` job with a `workflow_dispatch` (manual
button) rather than push-to-`main` auto-deploy. The box is shared with another product's
production and three role services now restart together, so an unattended deploy that
goes wrong takes down someone else's site. Flipping to auto-deploy later is cheap;
unwinding a bad unattended deploy is not. `deploy-staging` can go at the same time —
there is no staging backend any more (`app.ledgerspear.com` points at the same API as
production).

**Cost of leaving it as-is:** a red X on every merge to `main`, which trains whoever is
watching to ignore CI results — the reason this was nearly deleted rather than parked.

## Dead `revenue_api` router + two unwired handlers — logged after Task 1 review (2026-12-28)

Self-identified during `docs/superpowers/plans/2026-12-28-api-error-contract.md` Task 1
and its fix-review, then never actually logged (CLAUDE.md Rule 1 violation, corrected
here).

**Dead router:** `backend/internal/revenue_api/interfaces/http/router/router.go` is never
constructed anywhere in the repo — confirmed by grep: `cmd/server/main.go` is the only
caller of `router.New` (the LIVE package, `internal/interfaces/http/router`), and nothing
calls `revenue_api/interfaces/http/router.New`. It is not dead *inert* code, though: it
mounts some of the SAME handler methods the live router also mounts —
`APIKeyHandler.Create/List/Revoke`, `SubscriptionStatusHandler`, `UsageStatusHandler` —
under a **different path prefix** (`/v1/...` instead of the live `/api/v1/...`), and at
least one path param spells itself differently (`{keyID}` there vs. `{id}` in the live
router). Risk: someone wires `revenue_api/.../router.New` into `main.go` believing it is
"the" revenue API router (the name and the Config shape both invite that reading), and
ships a second, incompatible path surface for the same handlers with no warning that the
live one already exists under different paths. Decision needed: delete it, or finish
wiring it in as an intentional second surface with its own doc/changelog entry — not leave
it as an unreferenced file that looks live.

**Two unwired handler methods**, found while building the Task 1 router-vs-doc-comment
guard — they compile, have no route anywhere (live or dead router), and so can never be
exercised by an HTTP request in this codebase:
- `SubscriptionHandler.GetDetail`
- `WebhookHandler.GetStats`

Decision needed for each: finish wiring it to a route (and give it a doc comment the
Task 1 guard can then check), or delete it. An annotation ("TODO: wire this up") is not
an acceptable third option — it leaves dead code indistinguishable from live code to
anyone reading the handler file, which is exactly the ambiguity the dead router above
also creates.

## Internal chat GraphQL (`internal/chat/graphql`) has no error `code` field — found during api-error-contract Task 2 (2026-12-28)

`docs/api/errors.mdx:18-29` documents a `code` field on GraphQL errors. The GraphQL
endpoint that doc section actually describes is `/v1/graphql`
(`internal/revenue_api/interfaces/graphql/handler.go`) — confirmed by matching
`docs/api/graphql/overview.mdx`'s endpoint URL and schema fields against that
handler's schema — and it already attaches a `code` (fixed in this task to use the
documented vocabulary instead of two invented ones).

There is a *second*, separate GraphQL endpoint: `internal/chat/graphql`, a real
gqlgen server (`handler.NewDefaultServer`) mounted at `/graphql` under Firebase auth
(CLAUDE.md §12, the AI chat assistant's internal GraphQL surface). It sets no
`ErrorPresenter`, so gqlgen's default one runs, which emits
`{"errors":[{"message":"...","path":[...]}]}` — no `code` field at all. A client
hitting this endpoint cannot distinguish error kinds without string-matching
`message`.

**Not fixed in Task 2:** this endpoint is not documented by `docs/api/` (different
path, different auth, different audience — internal chat, not the public Revenue
API), so it is outside that task's conformance scope. If this endpoint is ever
exposed to third-party consumers or needs the same programmatic error handling the
public API offers, it needs its own `ErrorPresenter` (gqlgen supports
`srv.SetErrorPresenter`) wired to `apierror`'s code vocabulary or a chat-specific one,
plus its own doc page.

## API habits: cursor pagination and idempotency keys — decided and parked (2026-12-28)

Both came out of an API-habits review alongside the error-contract work (ADR-083).
That work shipped; these two were examined, costed, and deliberately deferred. They
are parked with reasoning so the next person re-opens them on evidence rather than
re-deriving the analysis.

### Cursor pagination on transaction/report lists — defer until a consumer pages

**The state today:** every list endpoint is offset/limit, in three vocabularies —
`limit`/`offset` (audit, queue jobs), `page`/`pageSize` (`event_handler.go:72-77`),
and `parsePaging` in `report_paging.go:12` for the report tables (which also treats
`limit <= 0` as "return everything", deliberately, for CSV export and older clients).
No cursor anywhere.

**Why this is a correctness argument here, not a performance one.** The usual case
against offset is that deep pages get slow. That is not the interesting one for this
product. **The ledger is rebuilt from scratch on every sync** — `ReplaceForApp`
upserts each subscription and deletes the rows no longer present, inside one
transaction (CLAUDE.md §8). So offset 200 does not denote the same rows before and
after a nightly. A client paging through a long list while a sync runs silently skips
or repeats rows, and nothing errors on either side. A cursor over a stable sort
(transaction date + id) cannot drift that way, because it names a position in the
data rather than a count of rows.

**Why defer anyway:** nobody is paging deeply today. The report tables are bounded by
`maxReportPageLimit` and the app's screens fetch a page at a time interactively, so
the window in which a rebuild lands mid-pagination is small and currently unobserved.
Shipping cursors means touching the read models, every list handler, and the Flutter
list screens, while keeping offset working through a transition.

**The trigger to do it:** a consumer (an API key holder, or an export/sync integration)
that pages through transactions programmatically, or the first report of duplicated or
missing rows in a long list. At that point the bug stops being theoretical.

### Idempotency keys for writes — defer until a consumer retries a POST

**The state today:** no `Idempotency-Key` header anywhere in the tree. But the product
already owns this pattern three times over, all for internal producers:
`processed_webhooks` (`ClaimDelivery`), `sent_notifications` (`ClaimSend`), and the
app-scoped sync lock. None is reachable by an API client.

**The main write is already partly protected, and the nuance matters.** `EnqueueSync`
(`queue_sync_service.go:114-120`) calls `FindActiveByAppIDAndType` and returns
`ErrDuplicateJob` while a job of that type is active for that app. That is
**state-based** dedupe, not key-based, which differs in two directions:

- a retry *after* the first job completes is not a duplicate by that rule, so it
  queues a second full sync;
- two genuinely different intents collapse into one because they share an app and a
  type.

**Why defer:** few API consumers, and the dangerous retry — the one during an active
sync — is already refused. The honest implementation is a keyed table plus a replay
path that returns the original response, which is the same shape as
`sent_notifications` and took a full task to build and review.

**The trigger to do it:** the first API consumer that retries a POST, or any write
endpoint added that is not naturally guarded by resource state the way `EnqueueSync`
is. Note the implementation is mostly solved — mirror `ClaimSend`.

### Chat conversation-history growth is still an unbounded input-token cost

**The state today (2026-12-28):** `backend/internal/chat/handler.go`'s tool-call loop
now caps each completion's OUTPUT size (`ChatCompletionRequest.MaxTokens`, ADR-084), and
`maxToolIterations` (5) caps how many paid calls one request can make. Neither bounds
INPUT size: every iteration resends the full accumulated message history — the client's
original `ChatRequest.Messages` plus every assistant/tool message the loop has appended
so far — and `ChatRequest.Messages` itself has no length or size limit. A client that
sends a very long conversation (or an adversarial client that pads it) pays in input
tokens on every one of the up to 5 iterations, growing each time, with nothing in this
fix bounding that.

**Why deferred:** out of this task's explicit scope ("do not build cost accounting,
per-tenant budgets, or usage billing"), and the honest fix is one of: (a) cap/validate
incoming `ChatRequest.Messages` size or count before the loop starts, (b)
truncate/summarize history once it crosses a token threshold, or (c) a real per-tenant
token budget tracked across requests — the last of which is exactly the bigger feature
this task was told not to start.

**The trigger to do it:** the first chat bill driven primarily by prompt (input) tokens
rather than completion tokens, or a client observed sending unusually large message
histories.
