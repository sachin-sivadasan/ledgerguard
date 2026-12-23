# Demo mode

Verified against ledgerguard@cd1b7a4, 2026-12-16.
Re-verified against ledgerguard@de15eef, 2026-12-24.

> **F17 and F18 are both fixed, 2026-12-22 (Stages A–B3).** The header below says they
> "still stand exactly as written here, and those are what reach a paying user". They no
> longer do. Demo mode is a **seeded app** now rather than invented numbers: the client's
> demo machinery was deleted outright, and three live fabrications fell out with it — the
> chat and API-key fabrications (F17/F18) and the subscription detail screen's invented
> payment history and risk timeline for **real** stores (F144).
>
> **F143 is NOT one of them, and this note said it was until review checked.** The hardcoded
> `isCurrentTier: true` is gone, so the tier *list* no longer claims a tier. But
> `EarningsProvider.currentTier` is
> `tiers.firstWhere((t) => t.isCurrentTier, orElse: () => tiers.first)`
> (`providers/earnings_provider.dart:151-153`), and `tiers` falls back to the static
> schedule whenever the API returns empty — which `fetchTiers` does on **any**
> `DioException`, swallowing it to `[]` (`services/earnings_service.dart:49-52`). So a failed
> `/api/v1/tiers` still renders "Small Developer / 0%" in a card titled *Current Tier* with a
> green success badge. **The badge was fixed; the assertion moved one line up.** Reopened.
>
> That is this chain's argument eating the fix: an `orElse` is a fabrication wearing the
> syntax of a default, and the screen cannot tell the reader which branch it took. Other
> instances of the same shape, found in the same sweep and worth their own pass: the fee
> calculator's hardcoded 2.9% above the server's authoritative breakdown
> (`earnings_provider.dart:128-141`); the MRR-movement waterfall synthesised client-side from
> a net delta (`services/metrics_service.dart:178-229`); `feeGuardOk ?? true` rendering a
> green audit verdict for a payload that never ran Fee Guard (`models/analytics_model.dart:295`);
> and `_parseDate(...) ?? DateTime.now()` across ~10 models, so a missing date renders as today.
>
> **What the chain still explains, and why it is worth keeping:** the reason a seeded demo
> app is the right shape is exactly this chain's argument — that a fabrication indistinguishable
> from data is worse than an empty screen, because nothing on the screen tells the reader
> which one they are looking at. The fix is the chain's conclusion carried out.
>
> One consequence is recorded in `ledger-rebuild.md` and belongs here too: a demo app must be
> excluded from the nightly catch-up, or its seeded charges stay fixed while the rebuild ages
> them against today, and the demo decays into a dead app.

> **Partly superseded 2026-12-21 (Stage A, ADR-055).** Demo mode is now a *seeded app*: an
> ordinary `apps` row flagged `is_demo`, holding real rows derived by the production ledger
> rebuild from a fixture. The four server-side ADDs this chain describes are gone —
> `writeMockPeriodMetrics`, `GetAggregateMetrics`' hash branch and `/metrics/latest`'s nine
> constants were deleted, and `apps.is_demo` plus `POST`/`DELETE /api/v1/demo` replace them.
> **The client half is untouched**: the thirty-three booleans, the fourteen mock files, and
> F17/F18 all still stand exactly as written here, and those are what reach a paying user.
> This document is NOT rewritten yet, deliberately — Stage B deletes the mock/live boundary
> that its centrepiece (*Where mock data reaches a live, paying user — seven places*) is
> about, so the rewrite belongs at the end of Stage B, where it can describe one dataset
> instead of two.

**This chain explains why LedgerGuard carries two parallel datasets for every screen, why
"am I in demo mode" is answered by thirty-three independent booleans of which one is
persisted, and why a partner who connects a real Shopify Partner token through the Connect
screen keeps reading invented revenue reports until they switch demo back on and off
again.** The premise this document was commissioned on — that demo mode's purpose is
written down nowhere — is wrong, and wrong in a way that matters: it is written down at
least *three* times, in three incompatible readings, none authoritative, which is worse
than silence. If you read one section, read *Where mock data reaches a live, paying user —
seven places*.

The chain depends on nothing else in this corpus. It does, in its last two steps, cross
into the backend — the one claim every existing design doc makes about demo mode ("the
backend has no demo concept") is false.

```
① WANT: a developer can see what LedgerGuard looks like before they have a Shopify
        Partner API token
        └─ need: every screen must be able to render from data that exists with no
                 credential, no partner account and no backend reachable at all
           ⟹ ADD: lib/mock_data/ — 14 hand-written top-level datasets (apps, stores,
                  subscriptions, transactions, events, webhooks, reviews, earnings,
                  insights, analytics, playbooks, risk timelines, payment history,
                  API keys), 1,849 lines
                  frontend-flutter/lib/mock_data/mock_apps.dart:3 (three apps)
                  the four largest: mock_events.dart (412 lines), mock_reviews.dart (317),
                  mock_webhooks.dart (276), mock_stores.dart (165)
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft named stores,
                    webhooks and events as "the three largest" and omitted mock_reviews,
                    the second-largest, from the slab entirely.
                  ⚠ Purpose IS recorded, in three places that disagree, none of them
                    authoritative: a developer tool (settings_screen.dart:44, :47), a
                    prospect trial (docs/prds/11-connect-onboard.md:16), and a populated
                    demo (docs/prds/04-dashboard-kpis.md:30). See the centrepiece.
                    Corrected 2026-12-17 (review round 1): an earlier draft said two
                    places and asserted that nothing in the repo names a sales demo. The
                    third reading was in a file this document's own search list cited.
                  ⚠ The real origin is neither: IMPLEMENTATION_LOG.md:307-313 records that
                    until 2026-05-08 all ten providers shipped with `_demoMode = true`.
                    Demo mode was not added to the product; it was the product, and the
                    live path was added beside it.

② WANT: the same screen shows the sample data or the real thing, without a second screen
        └─ need: a switch each screen's data source can branch on at read time, since the
                 widget tree is already written against one set of getters
           ⟹ ADD: a private `bool _demoMode = false` on the provider, with the data getter
                  branching on it
                  frontend-flutter/lib/providers/apps_provider.dart:16 (the field)
                  frontend-flutter/lib/providers/apps_provider.dart:51 (the branch)
                  ⚠ Thirty-three providers now carry this field — proved by matching the
                    33 `bool _demoMode` declarations against the 33 `void setDemoMode`
                    definitions against the 33 constructor parameters of
                    demo_mode_coordinator.dart:73-105. Six of the 39 provider files have
                    no copy: api_key, auth, organization, plan_label, settings,
                    sync_status. Two of those six matter later (⑭).
                  ⚠ CHOICE, not forced: the mock could have sat behind the service seam
                    that already exists — every provider takes a `*Service` in its
                    constructor (churn_provider.dart:19) and every service takes the
                    `ApiClient`, so a MockChurnService swapped at the main.dart DI root
                    would have satisfied this need with zero provider changes and no flag
                    at all. Reason unrecorded; no ADR, log entry or comment mentions the
                    alternative.

③ WANT: the person's choice survives a page reload
        └─ need: the flag has to live somewhere outside the widget tree, because every
                 provider is reconstructed on a web refresh
           ⟹ ADD: a SharedPreferences boolean under the key 'demo_mode', written on every
                  set and read once in AppsProvider's constructor
                  frontend-flutter/lib/providers/apps_provider.dart:14 (the key)
                  frontend-flutter/lib/providers/apps_provider.dart:31-38 (the restore)
                  frontend-flutter/lib/providers/apps_provider.dart:47 (the write)
                  ⚠ One of the 33 copies is persisted and restored. The restore assigns
                    `_demoMode` and calls `notifyListeners()` (:35-36); it does not route
                    through the coordinator, so on a cold start with a saved `true` the
                    other 32 providers are still `false`. See ⑦ for what that does.
                  ⚠ Reason recorded, and it is the reason the asymmetry exists:
                    IMPLEMENTATION_LOG.md:313 — "AppsProvider persists preference via
                    SharedPreferences, so existing users keep their last setting." The
                    sentence is true of AppsProvider and was written when AppsProvider
                    was one of ten, not one of thirty-three.

④ WANT: the person flips one switch, not thirty-three
        └─ need: something that holds a reference to every object owning a copy of the
                 flag, since ② put the flag inside the objects
           ⟹ ADD: DemoModeCoordinator.setDemoMode — 33 forwarded calls
                  frontend-flutter/lib/core/demo_mode_coordinator.dart:141-175
                  constructed once at frontend-flutter/lib/main.dart:202-236 and provided
                  as a plain Provider at main.dart:244
                  ⚠ This is the component ② made necessary: its own doc comment
                    (:35-36) says it exists "so settings_screen doesn't need to enumerate
                    every provider individually". It removes the enumeration from one
                    caller; the enumeration itself is now 33 lines long and must be
                    extended by hand for every new provider — docs/REPORTS.md:228 makes
                    "wire into DemoModeCoordinator" a step in the recipe for adding a
                    report.

⑤ WANT: turning demo off leaves the person looking at their own data, not a blank page
        └─ need: after the flag flips, an app has to be chosen and the per-screen loads
                 have to be told about it — clearing the flag alone fetches nothing
           ⟹ ADD: DemoModeCoordinator.switchToLiveMode — demo off, loadApps, then
                  setSelectedApp(apps.first.id) on each provider
                  frontend-flutter/lib/core/demo_mode_coordinator.dart:178-212
                  ⚠ 27 of the 33 get `setSelectedApp`; six do not — appsProvider (which
                    supplies the id), and feeAudit, ledgerRecon, customerInsights,
                    mobileReviews and webhook. The first four are reached anyway by ⑦
                    when their screen mounts; webhook has no live source at all (⑮).

⑥ WANT: a person can find the switch
        └─ need: one visible control, bound to one of the 33 copies
           ⟹ ADD: the "Developer" card's SwitchListTile, reading AppsProvider.demoMode and
                  writing through the coordinator
                  frontend-flutter/lib/screens/settings/settings_screen.dart:43-58
                  ⚠ This fixes which copy is authoritative: the switch displays
                    AppsProvider's (:48), ⑦ gates on AppsProvider's, and AppsProvider's is
                    the persisted one. The other 32 are followers with no reader that can
                    detect them being out of step.
                  ⚠ There is no demo banner, watermark or badge anywhere in the app — the
                    only indication that figures are invented is this switch, on another
                    screen. Grepped all of lib: the 17 reads of `.demoMode` outside the
                    providers are this switch binding (:48), one load gate
                    (data_loading_mixin.dart:75), and 15 behavioural checks in screens
                    (suppress a fetch, hide a "load more", relabel a total). None is a
                    disclosure. Reason unrecorded.

⑦ WANT: a screen fetches its data when it becomes relevant, and not on every rebuild
        └─ need: load triggers that live outside build() — and leaving demo mode is one
                 of them, because the data source changed under a mounted screen
           ⟹ ADD: DataLoadingMixin — four triggers (first load, demo→live, app switch,
                  >2-minute staleness) plus a sync-completion listener, all gated on
                  `!isDemoMode`
                  frontend-flutter/lib/core/mixins/data_loading_mixin.dart:73-101
                  used by 41 screens (30 of them under lib/screens/reports/)
                  ⚠ It reads AppsProvider.demoMode (:75) — the 34th reader of the flag,
                    and the one that decides whether anything loads at all. When that one
                    copy says demo, `loadData` is never called for any screen, whatever
                    the screen's own provider believes.
                  ⚠ Cold start with a saved `true` is the consequence: AppsProvider
                    restores demo (③), so apps are mock and the mixin loads nothing; the
                    other 32 providers are `false`, so their getters return the live
                    branch, which is empty. Reports render `Report.empty()` — all zeros
                    (churn_screen.dart:129). Demo mode's cold start shows no demo data.
                  ⚠ Entering demo clears `_lastLoadedAppId` and `_lastLoadedAt` (:97-100)
                    so the next live transition re-fires. Reason recorded in the code
                    comment at :96 and in IMPLEMENTATION_LOG.md:245 — the one-shot
                    `_wasDemoMode` booleans it replaced "got permanently stuck after
                    errors".

⑧ WANT: a live request already in flight does not land after the switch flips
        └─ need: the flag change must cancel outstanding work and leave a dataset ready to
                 render in the same frame, because ⑦ will not fetch anything in demo
           ⟹ ADD: the eager setDemoMode — cancel the CancelToken, clear loading/error, and
                  assign `_report = value ? _mockReport() : null`
                  frontend-flutter/lib/providers/churn_provider.dart:41-49 (the shape)
                  frontend-flutter/lib/providers/subscriptions_provider.dart:27-35
                  ⚠ Exactly 22 providers take this shape and 11 take the lazy one from ②
                    (flag only, getter branches). Proved by partitioning on the literal
                    `_cancelToken?.cancel('demo mode change')`: 22 have it, 11 do not, and
                    the 11 are precisely the 11 with a public `bool get demoMode`. The 22
                    are the reports layer; the 11 are the original prototype's screens.
                  ⚠ The two shapes fail differently, and this is the hinge of the whole
                    document. A lazy provider's getter re-reads the flag on every build,
                    so a stale flag shows stale-but-labelled data. An eager provider's
                    getters are mode-blind: once `_report` holds a mock, only another
                    `setDemoMode` or a completed fetch replaces it.
                  ⚠ PRECONDITION for case 1 of the centrepiece: `_report` holds a mock only
                    if `setDemoMode(true)` reached this provider, and the ONLY path that
                    does is the Settings switch via the coordinator
                    (settings_screen.dart:52 is the sole caller of
                    DemoModeCoordinator.setDemoMode). The field defaults to false (②), the
                    Connect screen's demo-on block covers 10 providers and never these 22
                    (:224-233), and the cold-start restore writes one field (③). So the
                    trap needs demo switched ON in Settings first.
                  ⚠ Mocks inside providers also carry invariants, and they can be wrong:
                    commit 298d837 fixed a ledger-reconciliation mock whose "header totals
                    didn't sum to the rows and Jun's residual contradicted its buckets" —
                    found in PR review, not by a test.

⑨ WANT: a partner who has just connected their Partner token stops seeing sample data
        └─ need: demo has to be turned off at the end of app selection, not left to the
                 person to find in Settings
           ⟹ ADD: ten inline `setDemoMode(false)` calls in _selectApps, followed by nine
                  inline `load*(appId)` calls
                  frontend-flutter/lib/screens/settings/connect_shopify_screen.dart:174-183
                  (the demo-off block), :191-199 (the loads)
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft said ten loads
                    and cited :188-200. There are nine; the tenth call in the region is
                    `appsProvider.loadApps()` at :186, which takes no appId, sits outside
                    the block and does something different. The two counts of ten —
                    setDemoMode(false) here and setDemoMode(true) at :224-233 — are right,
                    so there is no 10/10/10 symmetry to read into it.
                  ⚠ This bypasses the coordinator of ④ entirely and covers 10 of 33. The
                    10 are exactly the 11 lazy providers of ⑧ minus webhook — i.e. every
                    provider that existed when this code was written and nothing since.
                  ⚠ It predates the coordinator: the block arrives in 5bd4f29
                    (2026-05-07), the coordinator in 11c0c7b (2026-05-08), whose own
                    message scopes itself to "9 individual setDemoMode calls in
                    settings_screen". The screen was edited again on 2026-07-26 (76dc996)
                    and still not converted. Reason unrecorded.
                  ⚠ docs/designs/11-connect-onboard-sequence.puml:38 states this step as
                    "DemoModeCoordinator.setDemoMode(false)". It is not the coordinator.
                    Recorded, and wrong.

⑩ WANT: disconnecting the Partner account leaves the app explorable rather than empty
        └─ need: the inverse of ⑨ at the point the token is revoked
           ⟹ ADD: ten inline `setDemoMode(true)` calls in _disconnect, the same ten
                  providers
                  frontend-flutter/lib/screens/settings/connect_shopify_screen.dart:224-233
                  ⚠ Reason recorded as a request, not a rationale: prompts.md:1765 asked to
                    "make sure disconnect flow resets all providers to demo mode" and
                    IMPLEMENTATION_LOG.md:405 records it as all 10 — true when written.
                  ⚠ A disconnect now leaves 10 providers in demo and 23 live, and writes
                    `true` to the persisted flag. The app is in both modes at once, and
                    the next cold start restores ⑦'s blank state.

⑪ WANT: a partner seeing a churning store also sees what to DO about it
        └─ need: named recovery plays with success rates — and nothing in the product
                 measures a recovery rate, so there is no live source to branch to
           ⟹ ADD (mock-only, no demo gate): the ungated `playbooks` getter
                  frontend-flutter/lib/providers/risk_provider.dart:94
                  rendered unconditionally at
                  frontend-flutter/lib/screens/risk/risk_screen.dart:174
                  frontend-flutter/lib/mock_data/mock_playbooks.dart:3, with invented
                  success rates at :8 (0.42) and :20 (0.58)
                  ⚠ Every other PUBLIC getter on this provider is gated
                    (risk_provider.dart:70, :87). This one is the exception, and it reaches
                    live users in every mode. The "42% recovery rate" the AI chat quotes at
                    ⑬ is the same invented number.
                  ⚠ The private `_filteredStores` (:62-67) also returns mockStores with no
                    gate, as does `_filteredSubscriptions` (dashboard_provider.dart:
                    208-211). Neither leaks: both are consumed only from inside gated
                    getters. Named so "every other getter is gated" is not read as literal.

⑫ WANT: a partner sees the Shopify revenue-share rate their earnings are cut at
        └─ need: a tier table, and a rate for the fee calculator to use even before the
                 live tiers have synced
           ⟹ ADD (mock fallback, live-reachable): a `tiers` getter that falls back to
                  mockRevenueShareTiers whenever the live list is null or empty, in either
                  mode
                  frontend-flutter/lib/providers/earnings_provider.dart:155-160
                  consumed by `currentTier` (:162-164) and rendered at
                  frontend-flutter/lib/screens/earnings/earnings_screen.dart:395
                  ⚠ `calculateFees` (:139-153) computes a fee breakdown from `tier.ratePct`,
                    so a live partner with unsynced tiers gets arithmetic done at a mock
                    rate. The screen does call the live breakdown endpoint beside it when
                    not in demo (earnings_screen.dart:377-379), so the two can disagree.
                    Reason unrecorded.
                  ⚠ Corrected 2026-12-17 (review round 1): the ADD was labelled plainly
                    while ⑪, ⑬ and ⑭ carry their leak in the label; and calculateFees was
                    cited as :145-152, which is its return statement, not the method.

⑬ WANT: a partner can ask about their revenue in words
        └─ need: an answer appears within a second of typing, from something
           ⟹ ADD (mock-only, no demo gate): sendMessage — an 800 ms delay, then
                  _generateResponse, three keyword branches returning hardcoded dollar
                  figures and a fallback
                  frontend-flutter/lib/providers/insights_provider.dart:73-98
                  wired at frontend-flutter/lib/screens/insights/insights_screen.dart:199,
                  rendered for any user with apps (:34-48)
                  ⚠ Verified: there is no demo check anywhere on this path, and no
                    occurrence of `/api/v1/chat` anywhere in frontend-flutter. The
                    provider's other getter, `insights` (:68-69), IS gated — so the feed
                    above the chat box is real and the chat below it is not.
                  ⚠ Reason recorded, accurately, and still open:
                    docs/prds/02-ai-chat.md:13 names the file and line range, names the
                    keyword branches, and concludes "'chat with your revenue data' is real
                    on the server and a demo on the client." The backend chat exists
                    (CLAUDE.md §12, `/api/v1/chat` SSE).

⑭ WANT: a partner can issue and revoke API keys for the revenue API
        └─ need: a list to show and a create/revoke action to offer
           ⟹ ADD (mock-only): ApiKeyProvider — a mutable in-memory copy of mockApiKeys,
                  with createKey minting a client-side `lg_live_<hex>...` prefix and
                  copyKey fabricating a full key string
                  frontend-flutter/lib/providers/api_key_provider.dart:6 (the seed),
                  :15-26 (createKey), :36-39 (copyKey)
                  routed at frontend-flutter/lib/app.dart:208-209, gated only on the user
                  having apps (api_keys_screen.dart:21-34)
                  ⚠ This provider has no `_demoMode`, no service and no ApiClient — it is
                    one of the six without a copy of the flag (②), so there is no mode in
                    which it shows anything else.
                  ⚠ The backend has the real thing: GET/POST/DELETE /api/v1/api-keys behind
                    Firebase auth (backend/internal/interfaces/http/router/router.go:
                    513-521) over an `api_keys` table (migrations/000012). Nothing in the
                    Flutter app calls it.
                  ⚠ Reason recorded as an observation, not a decision:
                    PROD_TEST_TRACKER.md:196 (APIKEYS-1, still amber) — "Key names/dates
                    look like they could be seed/demo data (CI/CD Pipeline, Staging Key,
                    lg_live_/lg_test_ prefixes) — confirm these are real user-created
                    keys, not seeded fixtures showing in prod." They are fixtures.

⑮ WANT: a partner sees whether Shopify webhooks are arriving
        └─ need: a delivery log, and no endpoint serves one — the backend has ingestion
                 routes only (router.go:109-117), never a listing
           ⟹ ADD: mock in demo, a permanently empty list when live
                  frontend-flutter/lib/providers/webhook_provider.dart:24-25
                  ⚠ Reason recorded twice and correct: IMPLEMENTATION_LOG.md:2729 — "when
                    `!demoMode`, returns empty list (no backend API yet)" — and
                    future.md:365-373 carries the backend work. This is the one surface
                    where the demo/live split is honest: a live user sees nothing rather
                    than something invented.

⑯ WANT: a connected partner's dashboard KPI cards are never blank
        └─ need: the metrics response must carry figures even when the selected window has
                 no snapshot rows behind it
           ⟹ ADD (server-side): writeMockPeriodMetrics — month-seeded MRR, at-risk, usage,
                  renewal rate and period-over-period deltas, growing ~5% per month
                  backend/internal/interfaces/http/handler/metrics.go:504-587
                  returned when the aggregator is nil (:244-249) and when the period has no
                  data at all (:259-267, logged at WARN)
                  nil-aggregator wiring at backend/cmd/server/main.go:239-242
                  ⚠ This is the live dashboard's own endpoint: metrics_service.dart:100-110
                    GETs /api/v1/apps/{id}/metrics, which is GetMetricsByPeriod
                    (router.go:226), and DashboardProvider.loadMetrics (:126-136) assigns
                    the result to `_metrics`. Every KPI getter is correctly demo-gated and
                    reads `_metrics` on its LIVE branch — which is precisely how a
                    server-side mock reaches a live partner through code that does
                    everything right (dashboard_provider.dart:215, :232, :242).
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft called those
                    three getters "ungated". They are gated; "ungated" is this document's
                    term for a client-side leak (⑪, ⑫, recentAlerts) and inverting it there
                    would send an auditor to the wrong lines.
                  ⚠ It falsifies the only claim every design makes about this subsystem.
                    docs/prds/11-connect-onboard.md:30 — "The backend has no demo
                    concept"; :60 — "No backend demo mode — demo is client-only. FACT.";
                    docs/designs/11-connect-onboard.md:15 — "Backend-agnostic". Recorded,
                    repeated, and wrong.
                  ⚠ Reason unrecorded. No ADR, no log entry, no comment beyond
                    "Return mock data if aggregator not configured" (:246) — a what.

⑰ WANT: the multi-app comparison lists every app the partner tracks
        └─ need: a row per app, including apps that have no subscriptions yet
           ⟹ ADD (server-side): hashString-seeded per-app figures substituted whenever an
                  app's subscription count is zero
                  backend/internal/interfaces/http/handler/metrics.go:449-464, hash at
                  :491-500
                  ⚠ Reaches the shipped UI: /api/v1/metrics/aggregate (router.go:205) →
                    MetricsService.fetchAppComparison (metrics_service.dart:299-314) →
                    AnalyticsProvider._loadApps (:143-148) → `_liveApps`, returned by the
                    correctly-gated `apps` getter (:232-233) as live data.
                  ⚠ These numbers are stable per app name, so they survive a refresh and
                    look like measurements. A brand-new app shows ~$500-$1,500 MRR and
                    20-70 subscriptions. Reason unrecorded.

CONSUMER: the person holding the Settings switch, who gets a populated product with no
credentials; the 41 screens, which read one set of getters and cannot tell which dataset
answered; and — unintentionally — every live partner on the seven surfaces below, who
cannot tell either.
```

## Where mock data reaches a live, paying user — seven places

This list is enumerated by method, not by recollection: every `mock[A-Z]*` reference and
every `_mock*()` call outside `lib/mock_data/` was read, each checked for a demo guard on
its own path and for a live caller; then both server-side mock writers were traced to a
shipped consumer. Two near-misses are named at the end so the list reads as closed rather
than as exhaustive-by-assertion.

**1. The whole reports layer, after demo was switched on in Settings and the partner then
connected through the Connect screen.** This is the one with a real bill attached, and it
has a precondition — stated here because a reader who tries it from a cold install will
find it does not reproduce. The 22 eager providers hold a materialised mock only if
`setDemoMode(true)` reached them, and the only path that does is the Settings switch
(`settings_screen.dart:52`, the sole caller of `DemoModeCoordinator.setDemoMode`); the
field defaults to `false`, the Connect screen's demo-on block covers 10 providers, and the
cold-start restore writes one. **So the sequence is: demo ON in Settings → Connect →
trapped.** That is not an exotic path — it is the journey the PRD's own "explorable before
connecting" reading (§purpose) prescribes, and the one the Settings switch invites: look
around with sample data, like what you see, connect. Once entered the trap is permanent and
silent.

Entered, the mechanism is: ⑨ turns demo off on 10 providers; the 22 eager report providers
of ⑧ keep `_demoMode == true` and keep the `_mockReport()` already materialised in
`_report`. Then the trap closes: every report screen's `loadData` is
`provider.setSelectedApp(appId)` (`churn_screen.dart:31-33`), and `setSelectedApp` fires a
fetch only `if (!_demoMode && appId != null)` (`churn_provider.dart:54-56`). So ⑦ fires,
the provider declines, and nothing ever replaces the mock. The screen shows no spinner,
because its loading guard is `isLoading && report == null` (`churn_screen.dart:120`) and
the report is not null. Thirty report screens render invented MRR, churn, payouts, fees and
reconciliation to a partner who has just handed over a real Partner API token.

*Corrected 2026-12-17 (review round 1): an earlier draft stated this case unconditionally.
The precondition does not reduce it — it locates it on the recommended journey — but
omitting it let the whole claim be dismissed by one failed reproduction.*

The recovery is not the obvious one. The Settings switch reads `AppsProvider.demoMode`
(`settings_screen.dart:48`), which ⑨ already set to false, so the switch renders **off** —
`onChanged(false)` is unreachable. The partner must turn demo **on** (coordinator →
all 33 demo) and then **off** again (`switchToLiveMode` → all 33 live). The fix for seeing
fake data is to ask for more of it.

**2. Recovery Playbooks on /risk.** ⑪. Ungated in every mode, with invented success rates.

**3. The revenue-share tier and fee calculator on /earnings.** ⑫. Mock tiers whenever the
live list is null or empty, which includes every partner before their first tier sync.

**4. The AI chat on /insights.** ⑬. No demo gate at all; hardcoded dollar figures.

**5. The API Keys page.** ⑭. Four fixtures named "Production Key", "Staging Key",
"CI/CD Pipeline", "Old Integration"; create and revoke mutate a list in memory. Already
observed in production (APIKEYS-1).

**6. Dashboard KPI cards, from the server.** ⑯. Any connected app whose selected window has
no snapshot rows gets fabricated MRR with a plausible month-over-month delta.

**7. Analytics → Multi-App comparison, from the server.** ⑰. Any app with zero
subscriptions gets hash-seeded figures that are stable across refreshes.

**Two that look like members and are not.** The Webhooks page serves an empty list when
live (⑮) — honest, and recorded as such. `DashboardProvider.recentAlerts`
(`dashboard_provider.dart:315`) returns `mockInsights.take(3)` with no demo check, but
grepping the whole of `lib` finds no reader: it is dead. Both deserve naming because the
first reads like a bug and is not, and the second reads like a live leak and is not.

## What demo mode is for — recorded three times, incompatibly

The brief for this document said no statement of purpose exists. At least three do, in
three documents, and they describe three different products. None is authoritative over
the others: one is UI copy, two are as-built PRDs backfilled from the code.

- `settings_screen.dart:47`: *"Enable sample data to preview features without a Shopify
  connection"* — in a card headed **"Developer"** (`:44`). **A developer tool.**
- `docs/prds/11-connect-onboard.md:16`: *"plus a demo mode so the app is explorable before
  connecting"* — **a prospect trial**, listed as a shipped capability.
- `docs/prds/04-dashboard-kpis.md:30`: *"`DemoModeCoordinator` toggles all providers to
  mock data **for a populated demo**"* — **a populated demo**, i.e. the showing-it-to-
  someone reading, and the closest the repository comes to naming a sales demo.

*Corrected 2026-12-17 (review round 1): an earlier draft of this section listed two
readings and stated flatly, twice, that "nothing anywhere says sales demos or
screenshots". The third reading sits in a file the draft's own search list cited — i.e. it
was read and silently classified as not a statement of purpose. Being wrong about whether a
reason is recorded is the failure this form exists to avoid, and a search list is exactly
where it hides.*

The three readings pull three ways on every question the chain raises. Under the
**developer** reading, ⑯ and ⑰ are the serious defects and demo mode's blankness on cold
start (⑦) is a nuisance a developer works around. Under the **prospect-trial** reading,
cold-start blankness is the serious defect — the prospect's first impression is an
all-zeros product — and the absence of a demo banner (⑥) is deliberate, because a
watermarked trial is a worse trial. Under the **populated-demo** reading, the banner's
absence is *required*, the blankness is fatal, and ⑯/⑰ are arguably the feature: a server
that invents plausible KPIs for an app with no data is exactly what a populated demo needs,
and exactly what a partner must never be shown.

A fourth reading is the one the history supports and no document states: demo mode is
**residue**. `IMPLEMENTATION_LOG.md:307-313` records that until 2026-05-08 every provider
shipped with `_demoMode = true`, and the entry's title is *"Fix: Org Header Not Sent +
Disable Demo Mode by Default"* — demo was the default because the Flutter app was built
mock-first and wired to the backend afterwards. That explains the shape nothing else does:
why the flag lives inside each provider rather than behind the service seam (②), why the
Connect screen knows only the ten providers that existed on day one (⑨), and why 22 of 33
providers ship a mock dataset that exists so that *demo mode has something to show* — the
ordering of a product that was a prototype before it was a product.

This is what it costs for a feature's purpose to be unsettled, and three partial statements
cost more than none, because each one looks like the answer. "Preview features without a
connection" does not tell you whether ⑰'s hashed figures for a zero-subscription app are a
bug or the feature working. "Explorable before connecting" does not either. "For a populated
demo" says they are the feature — in a document about the dashboard, written by someone
documenting a different subsystem. A maintainer cannot classify any of the seven divergences
above without first settling a question the repository answers three times and decides
never.

## Detail

<details><summary>② ⑧ — the two provider shapes, and why only one can go stale</summary>

The 33 providers split cleanly in two, and the split is chronological rather than designed.

**Lazy (11)** — `setDemoMode` sets the flag and calls `notifyListeners()`, nothing else.
The data getter branches: `_demoMode ? mockX : _liveX`
(`apps_provider.dart:51`, `events_provider.dart:121`, `transaction_provider.dart:114`,
`subscription_provider.dart:142`, `store_provider.dart:137`, `webhook_provider.dart:25`,
`insights_provider.dart:69`, plus analytics, dashboard, earnings and risk which branch
per-getter). These are the original screens.

**Eager (22)** — `setDemoMode` cancels the in-flight request with the literal string
`'demo mode change'`, clears `_isLoading` / `_error` / `_isServiceUnavailable`, and assigns
`_report = value ? _mockReport() : null` (`churn_provider.dart:41-49`). The getters are
mode-blind. These are the reports layer, each built from the same archetype
(`docs/REPORTS.md:228`).

The partition is mechanical and I ran it both ways: 22 files contain the cancel literal
inside `setDemoMode`, 11 do not, 22 + 11 = 33, and the 11 are byte-for-byte the same set as
the 11 files containing `bool get demoMode`. The mock sources partition the same way: 13
providers import `lib/mock_data/`, 21 define a private `_mockReport()`/`_mock()`, and
`reviews_provider` does both — 13 + 21 − 1 = 33, every participant accounted for once.

Why the staleness asymmetry matters: a lazy provider re-reads its flag on every build, so a
wrong flag gives wrongly-*sourced* data and the next correct `setDemoMode` fixes it
immediately. An eager provider has already copied the mock into the field the UI reads; the
flag's value is then irrelevant to what renders, and only a `setDemoMode` or a *completed*
fetch can displace it. Case 1 of the centrepiece is precisely a state where neither can
happen.

`docs/designs/11-connect-onboard.md:15` describes the whole thing as "mock data from
`lib/mock_data/`". True of 13 providers and false of 21, whose mocks are inline — which is
also why two thirds of the mock corpus has never been reviewed as data.
</details>

<details><summary>③ ⑦ — what cold start actually does</summary>

A web refresh reconstructs every provider. `AppsProvider`'s constructor fires
`_loadDemoPref()` (`apps_provider.dart:25-27`), an async read that lands a frame or more
later and assigns one field. Nothing re-broadcasts.

With a saved `true`, the resulting state is:

| | value | effect |
|---|---|---|
| `AppsProvider._demoMode` | true | `apps` returns `mockApps`, so `hasApps` is true everywhere |
| the other 32 copies | false | getters return the live branch |
| `DataLoadingMixin` | sees demo | `loadData` never called, for any of the 41 screens |
| eager providers' `_report` | null | screens render `Report.empty()` — zeros |

So the app reports itself as being in demo mode, lists the three mock apps
(`mock_apps.dart` defines three, at `:5`, `:16`, `:27`), and shows every KPI and every
report as zero. *Corrected 2026-12-17 (review round 1): an earlier draft said four.* `loadApps` additionally short-circuits on `_demoMode`
(`apps_provider.dart:55`), so no live fetch is attempted either.

With a saved `false` — the common case, since `false` is the default and the pref is written
on every set — nothing is wrong, which is why this has survived.

The reason the restore is narrow is recorded (`IMPLEMENTATION_LOG.md:313`, quoted in ③) and
was correct for a ten-provider app. It was never revisited as the count went to 33. A
`DemoModeCoordinator.setDemoMode(saved)` call after the pref resolves would close it; there
is no entry in `future.md` for it.
</details>

<details><summary>⑨ — the Connect screen's copy, and why it is a subset and not a mistake</summary>

`_selectApps` ends with ten `setDemoMode(false)` calls and ten `load*(appId)` calls
(`connect_shopify_screen.dart:172-200`), reading each provider out of the BuildContext.
`_disconnect` ends with the same ten set to `true` (`:223-233`).

The ten are: apps, dashboard, subscription, store, transaction, events, risk, analytics,
earnings, insights. That is the lazy set of ⑧ minus `webhook` — and `webhook` was added to
the coordinator later (`IMPLEMENTATION_LOG.md:2729-2730`). So the Connect screen's list is
not a subset someone chose; it is the complete list as of 2026-05-07, frozen.

`git log -S "setDemoMode(false)"` on the file returns one commit, `5bd4f29` — the commit
that created the Provider app. The coordinator arrived the next day in `11c0c7b`, whose
message scopes the refactor to "9 individual setDemoMode calls in settings_screen". The
file was edited again on 2026-07-26 (`76dc996`, "Shopify manual-token name label; remove
dead OAuth flow") without conversion. No ADR, log entry or comment acknowledges the two
code paths. Reason unrecorded.

Two recorded statements describe it wrongly:

1. `docs/designs/11-connect-onboard-sequence.puml:38` renders the step as
   `DemoModeCoordinator.setDemoMode(false)`. It is ten inline calls.
2. `docs/designs/11-connect-onboard-sequence.puml:41` and
   `docs/prds/11-connect-onboard.md:26` both say disconnect "revert[s] **all** providers to
   demo". It reverts ten of thirty-three, and leaves the app in both modes at once.

`docs/prds/11-connect-onboard.md:30` ("broadcast by `DemoModeCoordinator` swaps **every**
provider") is the same error in the generalised form, and is the sentence most likely to be
believed, because it is filed as a FACT in an as-built PRD.

Three diagrams repeat the provider count from the day the coordinator shipped, and all
three are now wrong by a factor:

| Where | Says | Actual |
|---|---|---|
| `docs/DATA_LOADING.puml:163` | `switchToLiveMode` "sets demo=false on all **9 providers** + AppsProvider, loads apps, then fires all `load*()` calls" | 33 providers; and ⑤ calls `setSelectedApp`, not `load*()` — wrong twice |
| `docs/C4_current.puml:192` | "Centralizes demo/live mode toggle across **9 data providers**" | 33 |
| `docs/diagrams/puml/40-flutter-provider-service-graph.puml:265` | "DemoModeCoordinator also wraps all **16** report providers" | 22 |

None of the three records a *reason*, so no "unrecorded" verdict in this chain changes and
no leak verdict changes. They are listed because this document names every wrong recorded
claim it finds, and because a count repeated in three diagrams is how "9 providers" stays
plausible to a reader who never opens `demo_mode_coordinator.dart`.
</details>

<details><summary>⑯ ⑰ — the server half nobody recorded</summary>

Two handlers write invented figures into authenticated responses.

`GetMetricsByPeriod` substitutes `writeMockPeriodMetrics` on two conditions. The first,
`h.aggregator == nil` (`metrics.go:244-249`), happens when `snapshotRepo`, `appRepo`,
`partnerRepo` or `txRepo` failed to construct — `main.go:239-242`, whose comment is
*"Fallback to handler without aggregator (will use mock data)"*. That is a degradation
path: a deployment with a broken database serves confident revenue figures instead of an
error. The second, `periodMetrics.Current == nil && periodMetrics.Previous == nil`
(`:259-267`), is ordinary: a real app with no snapshot rows in the selected window. It logs
at WARN and returns the mock with a 200.

The generator (`:504-587`) seeds off the window's month and year —
`1.0 + (month-1)*0.05 + (year-2025)*0.60` — so the figures grow smoothly, the previous
period is 95% of the current one, and all six deltas are internally consistent. It is
indistinguishable from a healthy app by inspection, which is the problem.

`GetAggregateMetrics` substitutes per-app figures from `hashString(app.Name)` whenever
`summary.SubscriptionCount == 0` (`:449-464`), and folds them into the organisation totals
(`:458-463`) — so one zero-subscription app also inflates `TotalMRRCents` on the same
response.

Both reach the shipped Flutter UI; the traces are in ⑯ and ⑰. Neither has an ADR (searched
all of DECISIONS.md), a log entry, a `future.md` item, a PROD_TEST_TRACKER row, or a comment
beyond the two one-line *whats*. And the three as-built documents that discuss demo mode all
assert the opposite in so many words. A reader who trusts the documentation will not look
here, which is the specific damage a wrong recorded reason does.
</details>

<details><summary>Where the reasons were looked for</summary>

Every "reason unrecorded" above is a verdict after searching, not an absence of effort.

**Searched:** `DECISIONS.md` (all ADRs — only `:864-869` touches this subsystem, and it is
about the `AppComparison` model, not the flag); `IMPLEMENTATION_LOG.md` (`:241-271` the
DataLoadingMixin/coordinator refactor, `:304-315` the default-off change, `:386-405` the
disconnect reset, `:2729-2730` webhooks, `:2758-2761` the analytics getter audit — by far
the richest source); `future.md` (`:20`, `:21`, `:27`, `:54`, `:68`, `:146`, `:365-373`);
`PROD_TEST_TRACKER.md` (`:196` APIKEYS-1, the only row); `prompts.md` (`:87-89`, `:1765-1774`,
`:1854`); `TEST_PLAN.md` (no match); `verification.md` (**ten** demo rows — `:30`, `:56`,
`:68`, `:94`, `:95`, `:96`, `:126`, `:145`, `:146`, `:156`); `docs/developer/` (**no match at
all** — 40 developer docs, none mentions demo mode); `docs/designs/`
(`04-dashboard-kpis.md:20`, `03-forecasting.md:18`, `11-connect-onboard.md:15,19,52`,
`11-connect-onboard-sequence.puml:38,41`); `docs/prds/` (`02-ai-chat.md:13`,
`04-dashboard-kpis.md:30`, `11-connect-onboard.md:16,26,30,60,67`); `docs/DATA_LOADING.puml:161-164`;
`docs/C4_current.puml:192`; `docs/diagrams/puml/40-flutter-provider-service-graph.puml:265,286`;
`docs/REPORTS.md:228`; `frontend/REQUIREMENTS.md` (no match); `frontend-flutter/README.md`
(no match); the code comments; and the commit log (`git log -i --grep=demo`,
`git log -S DemoModeCoordinator`, `git log -S "setDemoMode(false)"` per file).

*Corrected 2026-12-17 (review round 1): an earlier version of this list omitted
`verification.md` and the three diagram files, while opening with "every 'reason
unrecorded' above is a verdict after searching" — a list that presents itself as exhaustive
and is not. `verification.md` is the one a reviewer notices first, because CLAUDE.md makes
appending to it mandatory for every plan. The developer-doc count was given as 28; it is 40.*

**`verification.md` is where someone already wrote down the cold-start path.** `:96` —
*"Restart app → demo mode stays as last set (SharedPreferences)"* — is a manual check for
exactly the state ⑦ and §cold-start describe, alongside `:94` (first launch demo OFF hits
the backend), `:95` (toggle ON shows mock), `:145`-`:146` (webhooks empty live / mock in
demo) and `:30`/`:56`/`:68` (toggle OFF reloads live "via coordinator" — which ⑨ shows is
not what the Connect path does). The rows describe the intended behaviour correctly; what
none of them does is check a provider other than the one the switch displays, which is why
all ten can pass while the 22 are stale.

**Where reasons turned out to live: the code and the implementation log, not the designs.**
Five of the recorded reasons in this chain are code comments or log lines —
`settings_screen.dart:47` (the purpose), `IMPLEMENTATION_LOG.md:313` (why only AppsProvider
persists), `IMPLEMENTATION_LOG.md:2729` (why webhooks are empty when live),
`data_loading_mixin.dart:96` + `IMPLEMENTATION_LOG.md:245` (why demo entry resets the load
state), `demo_mode_coordinator.dart:35-36` (why the coordinator exists). The design and PRD
layer contributed one correct reason (`docs/prds/02-ai-chat.md:13`, which is exact) and four
wrong ones.

**There are no tests, but there are ten manual checks.**
`grep -rln "setDemoMode\|demoMode" frontend-flutter/test` returns nothing: the provider,
model, service and core test directories all exist and are populated, and none touches demo
mode. Nothing in this chain is pinned by anything that runs — but ten `verification.md` rows
are a human being checking it by hand, which is a weaker guarantee, not an absent one, and
is also why the divergences survive: every row passes.

*Corrected 2026-12-17 (review round 1): an earlier draft said "every behaviour in this chain
is unpinned", having not searched `verification.md`.*

**One previously-fixed bug tells you this class is known.** `IMPLEMENTATION_LOG.md:2758`
records *"a P1 bug where 8 of 10 analytics getters returned mock data regardless of demo
mode"*, fixed by "guard[ing] all analytics provider getters with `_demoMode` check"
(`:2761`). The fix was applied to `analytics_provider.dart` only. Three ungated getters
remain in sibling providers — ⑪ and ⑫ live, `recentAlerts` dead — and the search that found
eight in one file was never run across the other thirty-two.

**One stale item worth not trusting.** `future.md:20` lists "demo-mode mock data (report
currently shows the empty state in demo mode)" as outstanding for Revenue at Risk.
`revenue_at_risk_provider.dart:124` has had a `_mockReport()` since `029c218`, the report's
own first commit. The item was obsolete when filed.
</details>

## The reusable core = 6 pieces

Strip LedgerGuard out and this is the shape of any product that ships a fake-data mode.

1. **A mode flag must have exactly one home, and every consumer must read that home.** The
   moment the flag is a field on each consumer, "which mode am I in" has as many answers as
   there are consumers, and nothing can detect them disagreeing. Thirty-three copies is not
   thirty-three times the risk of one; it is a different kind of system, because no single
   read tells you the state.
2. **Persist the mode through the same path that sets it.** A restore that writes one copy
   of a replicated flag produces a state no deliberate action can reach, and therefore a
   state nobody has looked at.
3. **Put the fake data behind the same seam the real data comes through.** A mock injected
   at the dependency-injection root cannot be half-applied, cannot go stale relative to a
   flag, and cannot be reached by a getter someone forgot to guard — because there is no
   getter to guard. Mocks inside the view-model make "did you remember the check?" a
   per-getter obligation, repeated once per field, forever.
4. **Materialising fake data into the field the UI reads converts a mode bug into a data
   bug.** A lazily-branching getter shows the wrong source; an eagerly-assigned one shows
   the wrong *data*, with no mode left to inspect and no loading state to signal it. If the
   mock must be eager, the field has to carry its own provenance.
5. **Every path that leaves fake-data mode is a copy of the policy, and the newest
   subsystem is always the one the oldest path has never heard of.** The Connect screen is
   not wrong about which providers exist; it is correct about 2026-05-07. Centralising the
   policy is worth nothing while a second path remains, and the second path will be the one
   users actually travel — because it is the one on the happy path.
6. **A server that invents figures when it has none destroys the client's guarantee, and
   the documentation will swear it does not.** Three as-built documents here state "the
   backend has no demo concept" as a FACT; two handlers write synthetic revenue into
   authenticated 200s. Wherever a system has a fake-data mode, grep the *other* side before
   believing which side it lives on — and prefer an empty response with a reason to a full
   one with a number.

The rule worth copying verbatim: **fake data must be impossible to produce without the
flag, not merely discouraged — and an empty answer beats an invented one at every layer.**

## What this does not include

- **The four load triggers and the 2-minute staleness window** of `DataLoadingMixin`. ⑦
  uses the demo gate only; the trigger set, the sync-completion listener and app selection's
  two sources of truth are the freshness-and-refresh derivation.
- **The connect and onboarding flow itself** — token encryption, `/apps/available`,
  `/apps/select`, the fire-and-forget first sync. ⑨ and ⑩ attach to its two ends and do not
  argue it. `docs/prds/11-connect-onboard.md` covers it, with the demo-mode paragraphs
  corrected above.
- **Whether the mock datasets are internally consistent.** One was found inconsistent in
  review (`298d837`); nothing checks the other thirty-two, and no test asserts anything
  about any of them.
- **The reports layer's own conventions** — preview-then-detail, the two paging idioms, the
  two totals. ⑧ describes how a report provider holds a mock, not how it holds a report.
- **The backend AI chat.** ⑬ shows the client never calls it. What the server-side module
  registry, GraphQL executor and tool loop do is a separate subsystem, documented and
  tested, and reachable only by a client that does not exist yet.
- **Tenant isolation on the endpoints ⑯ and ⑰ serve.** Both call `resolveAppFromRequest`;
  whether that checks org ownership is auth-and-tenancy.
- **Whether demo mode should exist.** This chain explains what forced each of its parts
  given that it does, and records that the product has stated its purpose three times and
  settled it never. Deciding among the three recorded readings is a product decision, and
  it is the prerequisite for calling any of the seven divergences a bug.
