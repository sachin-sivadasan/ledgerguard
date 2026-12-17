# Freshness and refresh

Verified against ledgerguard@9d17aca, 2026-12-17.

**This chain explains why every headline number a partner reads is a dated row shown
without its date, why "fresh" in this codebase means "fetched within two minutes of a tab
tap" rather than "computed recently", and why the one mechanism built to push a finished
sync onto an open screen cannot fire.** The slab runs from the snapshot row on
disk to the pixel. If you read one section, read *A date survives in the trend and dies in
the headline*.

This chain depends on `demo-mode.md` for one thing only: the mixin's live/demo gate and the
thirty-three-provider flag it reads (that document's ② and ⑦). It is not re-derived here.
It corrects one claim in `sync-pipeline.md` ㉗ — see ⑱.

```
① WANT: a partner opens the dashboard and sees an MRR figure without waiting on Shopify's
        Partner API
        └─ need: the figure has to already exist somewhere that a request can read in one
                 query, which means it is computed on a schedule and stored, not on demand
           ⟹ ADD: the daily_metrics_snapshot table — one row per (app_id, date), ten
                  precomputed measures, upserted on conflict so a re-run overwrites
                  backend/migrations/000006_create_daily_metrics_snapshot_table.up.sql:3-28
                  (unique_app_date at :28)
                  backend/internal/infrastructure/persistence/daily_metrics_snapshot_repository.go:22-63
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft said eleven
                    measures. The ten are four *_cents, renewal_success_rate and five
                    counts; the remaining columns are id, app_id, date and the two
                    timestamps.
                  ⚠ Everything downstream in this chain is a consequence of this one
                    decision: the number on screen is never "now", it is a row with a date,
                    and the date is never shown.

② WANT: a partner who connects today sees a trend line, not a single dot
        └─ need: rows must exist for days that passed before they ever signed up, and the
                 only record of those days is the transaction history just pulled
           ⟹ ADD: BackfillHistoricalSnapshots — walks one day at a time from the earliest
                  transaction, replaying the cumulative slice into a snapshot per day
                  backend/internal/domain/service/ledger_service.go:347-409
                  ⚠ The loop runs earliest-transaction to LATEST-TRANSACTION
                    (:359-360, :369), not to today, and skips any day before the first
                    transaction (:382-385). So the series has a head gap and a tail gap by
                    construction. Interior days are always written, because the rebuild is
                    destructive and deterministic (see ledger-rebuild.md).
                  ⚠ Recorded and WRONG: docs/developer/09-daily-snapshots.md:48 says
                    backfill "creates one snapshot per month for historical data", and :68
                    says "Backfill creates monthly snapshots (end-of-month), not daily".
                    The code writes one per day and has since ADR-041 (commit a4e8819).
                    A reader sizing a query or reasoning about gaps from that doc is wrong
                    about both the row count and where the holes are.
                    (Corrected 2026-12-17, review round 1: an earlier draft ran the two
                    sentences together as a single quote attributed to both lines.)

③ WANT: the dashboard's risk counts agree with the Subscriptions page's
        └─ need: today's row must be RE-computed after status reconciliation, because the
                 row wave 1 already wrote derives risk from charge recency alone and the
                 reconciler overrides it
           ⟹ ADD: RefreshTodaySnapshot, run in wave 3, overwriting the row wave 1 wrote
                  for the same (app_id, date)
                  backend/internal/domain/service/ledger_service.go:417-437
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft called this
                    "the ONLY writer of a row dated today" and said a sync dying before
                    wave 3 leaves today missing. Both false. Today's row is written
                    unconditionally in WAVE 1 by RebuildFromTransactions
                    (ledger_service.go:148-154 — ComputeAllMetrics(..., now) then Upsert),
                    reached from backend/internal/infrastructure/queue/processors/
                    transaction_processor.go:131 and
                    application/service/sync_service.go:204. Dying before wave 3 leaves
                    today PRESENT but UNRECONCILED. The falsifying evidence was already
                    cited two lines below in this same step: PROD_TEST_TRACKER.md:51 —
                    "/metrics reads the daily snapshot written during ledger rebuild —
                    BEFORE StatusProcessor reconciliation". The three-author snapshot
                    (wave 1 rebuild, backfill, wave 3 refresh) is in ledger-rebuild.md.
                  ⚠ Reason recorded, unusually fully: the comment at :413-416 names the
                    cancel-trap fix and RISK-1 convergence; PROD_TEST_TRACKER.md:47 and :51
                    carry the before/after numbers (dashboard 1,176 vs 1,061).
                  ⚠ Freshness consequence: wave 1 stamps the row with `now` regardless of
                    when the last transaction was, so "today" exists after any sync that
                    gets that far. That fills ②'s tail gap at its newest end and only
                    there — the days BETWEEN the last transaction and today stay empty.

④ WANT: the numbers keep up with Shopify without the partner clicking anything
        └─ need: something re-runs the whole pipeline on a clock
           ⟹ ADD: SyncScheduler, a 12-hour in-process ticker
                  backend/internal/application/scheduler/sync_scheduler.go:31
                  ⚠ This is the real freshness floor. Every client-side mechanism below
                    refreshes a READ of rows whose youngest possible age is set here. The
                    two-minute window in ⑭ cannot make a number younger than this.

⑤ WANT: charges that landed an hour after the last sync are not invisible for twelve hours
        └─ need: a cheaper pass more often than the full rebuild, fetching only a delta
           ⟹ ADD: DailyCatchupScheduler — fires at 03:00 UTC, two-day lookback, checked
                  every 15 minutes with a lastRunDate guard
                  backend/internal/application/scheduler/daily_catchup_scheduler.go:38-40,
                  :87-98
                  ⚠ Reason recorded: DECISIONS.md:721 — "even a few hours of missing data
                    is problematic — risk states and MRR calculations become stale."
                  ⚠ It runs once a day, so between 03:00 and the next 12-hour tick the
                    practical staleness is still hours, not minutes.

⑥ WANT: a partner asks what their MRR was over a window they picked
        └─ need: a read that returns the rows covering that window, in order
           ⟹ ADD: FindByAppIDRange — date >= from AND date <= to, ORDER BY date ASC
                  backend/internal/infrastructure/persistence/daily_metrics_snapshot_repository.go:164-208
                  ⚠ Inclusive on both ends, and date is a DATE column, so the window is
                    whole days in UTC. Thirteen call sites use it — every
                    snapshot-backed report handler, the metrics aggregator, the CSV
                    exporter and the GraphQL resolver
                    (backend/internal/chat/graphql/schema.resolvers.go:122).
                    Corrected 2026-12-17 (review round 1): an earlier draft said twelve,
                    excluding the resolver here while counting it in the next sentence.
                    FindLatestByAppID (:210-246) has exactly two callers,
                    backend/internal/application/scheduler/notification_scheduler.go:139
                    and backend/internal/chat/graphql/schema.resolvers.go:93, neither on a
                    path a screen reads.

⑦ WANT: one headline number for the window, not thirty of them
        └─ need: a rule that picks a single row out of the range
           ⟹ ADD: latestSnapshot — the last element of the ascending slice
                  backend/internal/interfaces/http/handler/churn_handler.go:137-144
                  (four callers: churn_handler.go:109, mrr_report_handler.go:159,
                  retention_handler.go:113, subscriptions_report_handler.go:110)
                  ⚠ "Latest in range" is not "end of period". With ②'s tail gap, a window
                    ending 30 November whose last transaction was 5 November returns the
                    row for 5 November, presented as the window's value, with no date in
                    the response. This is the mid-period-as-end-of-period case.
                  ⚠ Recorded and WRONG, in the sibling path: metrics_aggregation_service.go
                    says "Uses end-of-period snapshot" (:84) and "Point-in-time metrics from
                    end-of-period snapshot" (:117) over code that takes the latest EXISTING
                    row (:95-104). The comment describes the intent; the code describes a
                    best-effort. A reader trusting the comment will not look for the gap.
                  ⚠ There are three independent implementations of "pick the latest
                    row", and they are not interchangeable: latestSnapshot above;
                    momChangePct's inline first/last pair
                    (mrr_report_handler.go:134-144); and a max-by-date scan in
                    metrics_aggregation_service.go:95-104. A fourth consumer, the
                    forecaster, treats the slice INDEX as days —
                    (snapshots[30] - snapshots[0]) / 30 and "daily steps"
                    (backend/internal/domain/service/forecasting_engine.go:120-126, :140) —
                    so ②'s gaps silently compress its time axis. It needs 90 rows to run
                    at all (:13-14, :38).
                  ⚠ CHOICE, not forced: the HEADLINE could carry its chosen row's Date.
                    The column is selected and scanned by the repository
                    (daily_metrics_snapshot_repository.go:169, :186-188); it is the summary
                    DTO that drops it (metrics_aggregation_service.go:114-128 has no Date
                    field), while the TREND DTOs beside it keep it — see the centrepiece.
                    Reason unrecorded; no ADR, log entry or comment discusses exposing a
                    headline's snapshot date.
                    Corrected 2026-12-17 (review round 1): an earlier draft cited :118-124
                    as where the field is "loaded and scanned" (it is where it is dropped)
                    and said every report DTO omits it — false for the trends.

⑧ WANT: a twelve-month chart that is readable rather than 365 dots
        └─ need: fewer points than days, chosen so that stock metrics still read as
                 end-of-bucket state
           ⟹ ADD: resolveTrendInterval (<=31d daily, <=92d weekly, else monthly) feeding
                  downsampleSnapshots, which keeps the LAST row in each bucket
                  backend/internal/interfaces/http/handler/trend_interval.go:22-32, :48-69
                  ⚠ Reason recorded and correct: :48-51 explains last-in-bucket is right
                    for as-of metrics, and :18-21 cites mantle-brain for one shared ladder.
                  ⚠ A bucket with no row emits no point at all (:56-68 iterates rows, not
                    dates). The chart therefore draws a straight segment across a hole, and
                    the hole is indistinguishable from a flat period.
                  ⚠ The client compounds it: the dashboard MRR chart plots
                    FlSpot(i, …) by ARRAY INDEX
                    (frontend-flutter/lib/screens/dashboard/dashboard_screen.dart:302-305),
                    the same index-as-time shape as the forecaster in ⑦. A gap does not
                    widen the gap on screen; it shortens the axis.

⑨ WANT: a window the partner picked that happens to contain no rows does not error
        └─ need: a defined value when the slice is empty
           ⟹ ADD: zero — buildMRRReport leaves mrrCents at its zero value when
                  latestSnapshot returns nil
                  backend/internal/interfaces/http/handler/mrr_report_handler.go:146-161
                  ⚠ A real zero (every subscription churned) and "no data for this window"
                    render identically as $0. The same shape repeats on the client:
                    DashboardProvider.mrrCents returns `_metrics?.mrrCents ?? 0`
                    (frontend-flutter/lib/providers/dashboard_provider.dart:214-215).

⑩ WANT: the dashboard looks populated for someone evaluating the product
        └─ need: /metrics must answer with something when the aggregator is absent or the
                 window has no snapshots
           ⟹ ADD: writeMockPeriodMetrics — month-seeded invented MRR, at-risk, usage and
                  risk counts, substituted on two conditions
                  backend/internal/interfaces/http/handler/metrics.go:244-249 (aggregator
                  nil), :259-267 (window empty), generator at :504-587
                  ⚠ Freshness consequence: an empty window is the ONE case where the system
                    could have told the partner "no data for these dates", and it is the
                    case where it instead returns numbers that grow 5% a month. Derived
                    fully in demo-mode.md (its ⑮ and the centrepiece) — not re-derived here.
                  ⚠ This is the second condition only. The handler logs a Warn (:261-264)
                    that no user sees.

⑪ WANT: a screen shows data the first time the partner opens it
        └─ need: the load must be fired once, after the widget exists, and not from build()
           ⟹ ADD: DataLoadingMixin — registers three listeners in a post-frame callback in
                  initState and calls _evaluateAndLoad once
                  frontend-flutter/lib/core/mixins/data_loading_mixin.dart:12-33
                  41 screens mix it in (lib/screens/**, verified by `with DataLoadingMixin`)
                  ⚠ Reason recorded: IMPLEMENTATION_LOG.md:238-247 lists the four patterns
                    it replaced — side effects in build(), one-shot booleans (_wasDemoMode,
                    hasAttemptedLoad), no error recovery, no cancellation.
                  ⚠ There is no test for this mixin. frontend-flutter/test/ has 20 .dart
                    files and none exercise it; every behaviour below is unguarded.
                    (Corrected 2026-12-17, review round 1: an earlier draft said 18.)

⑫ WANT: every screen follows the app the partner picked, not whichever it loaded first
        └─ need: one selection that lives above the screens and notifies when it changes
           ⟹ ADD: AppsProvider.selectedAppId, resolved from the backend preference on
                  load and written by setSelectedApp
                  frontend-flutter/lib/providers/apps_provider.dart:23, :29, :64-76, :93-97
                  read by the mixin at data_loading_mixin.dart:76
                  ⚠ Reason recorded: IMPLEMENTATION_LOG.md:97, :103 — the mixin used to
                    pick apps.first.

⑬ WANT: coming back to a tab left open an hour ago does not show the hour-old numbers
        └─ need: the screen's State is kept alive across tab switches, so something has to
                 tell it that navigation happened
           ⟹ ADD: NavigationRefreshNotifier, fired from all four navigation tap sites
                  frontend-flutter/lib/core/navigation/navigation_refresh_notifier.dart:5-9
                  frontend-flutter/lib/shell/app_shell.dart:120 (mobile bottom nav), :178
                  ("More" sheet), :326 (desktop rail), :366 (tablet drawer)
                  the keep-alive is StatefulShellRoute.indexedStack at
                  frontend-flutter/lib/app.dart:115
                  ⚠ Reason recorded, and it names the cause: IMPLEMENTATION_LOG.md:128 —
                    "screens kept alive by StatefulShellRoute.indexedStack never reloaded
                    when revisited."
                  ⚠ The notifier carries no payload. Every mixin screen alive in the tree
                    re-evaluates on every tap, including every screen the partner is
                    not looking at.
                  ⚠ Deep links and in-app context.go calls do not pass through these four
                    sites, so they fire no pulse.

⑭ WANT: tapping the same tab twice in a row does not refetch everything
        └─ need: a cutoff between "just loaded" and "old enough to be worth a round trip"
           ⟹ ADD: a 2-minute staleness window — a static const _staleDuration compared
                  against a per-State _lastLoadedAt
                  frontend-flutter/lib/core/mixins/data_loading_mixin.dart:15, :17, :81-82
                  gate at :86-93, four disjuncts at :87
                  ⚠ The TRIGGER SET is recorded (IMPLEMENTATION_LOG.md:125-136). The NUMBER
                    is not: the log records only "2-minute stale threshold", and the commit
                    that introduced the constant (a4e8819, "snapshot strategy — daily
                    backfill O(n log n), trend API with granularity") does not mention it in
                    its message at all. No ADR, design or developer doc names it. Reason
                    unrecorded.
                  ⚠ CHOICE, not forced: the need is "do not refetch what was just fetched",
                    which a cache keyed by (appId, window) in each provider would satisfy
                    exactly, without a timer and without the per-State clock that ⑯ and ⑱
                    then get wrong. Reason unrecorded.
                  ⚠ The clock starts at DISPATCH (:89, set before loadData runs at :91) and
                    is set even when the load then fails, so a screen showing an error is
                    "fresh" for two minutes.
                  ⚠ Four, and only four, conditions can trigger a load (:87):
                    _lastLoadedAppId == null (never loaded), demo→live, app changed, stale.
                    _staleDuration is the only time-based one.

⑮ WANT: a partner who does not trust the number can force a new one
        └─ need: an entry point that clears both trackers so the gate cannot refuse
           ⟹ ADD: refreshData(), clearing _lastLoadedAt AND _lastLoadedAppId, wired to
                  LgPage's header refresh button
                  frontend-flutter/lib/core/mixins/data_loading_mixin.dart:110-115
                  frontend-flutter/lib/widgets/lg_page.dart:31, :140-144
                  ⚠ 30 of the 41 mixin screens pass onRefresh: refreshData. The 11
                    without it are churn_stores, earnings_charges, installs_events,
                    mobile_reviews, net_new_subs_subscriptions, payout_history_payouts,
                    payout_schedule_payouts, revenue_at_risk_stores, usage_stores,
                    settings/plan_labels and stores/store_detail.
                  ⚠ Nine of those eleven do not need one: they are pushed sub-routes under
                    /reports (app.dart:258-377 declares 30 such routes), so their State is
                    disposed on pop and they load fresh on every entry, never reaching the
                    stale branch. Only settings/plan_labels and stores/store_detail are
                    left with no way to force a reload.
                    Corrected 2026-12-17 (review round 1): an earlier draft's two bullets
                    contradicted each other — one said all eleven could only be refreshed
                    by leaving and returning after two minutes, the other said nine reload
                    on every entry. The second is right. It also called the nine
                    "*_stores / *_payouts / *_charges", a glob naming only six.

⑯ WANT: a failed load is recoverable without leaving the page
        └─ need: the same reset, reachable from the error widget rather than the header
           ⟹ ADD: retryLoad(), identical body to ⑮
                  frontend-flutter/lib/core/mixins/data_loading_mixin.dart:103-108
                  wired as LgErrorState(onRetry: retryLoad), e.g.
                  frontend-flutter/lib/screens/dashboard/dashboard_screen.dart:83
                  ⚠ This is the only freshness affordance a partner gets when a load fails,
                    and it only appears once provider.error is non-null. A load that
                    succeeds against an empty window (⑨, ⑩) sets no error, so no retry.

⑰ WANT: the partner can see that a sync they started is still running
        └─ need: the client has to ask, because the server emits no completion signal
           ⟹ ADD: SyncStatusProvider's adaptive poll — 5s while anything is syncing, 30s
                  otherwise, timer torn down and recreated on each adjustment
                  frontend-flutter/lib/providers/sync_status_provider.dart:47-55, :62-103,
                  :105-114
                  ⚠ startWatching is called from exactly one screen, the Apps screen
                    (frontend-flutter/lib/screens/apps/apps_screen.dart:37 and :65, the
                    latter from build() via a post-frame callback, so every rebuild cancels
                    and restarts the timer and forces an immediate poll). A partner who
                    never opens Apps has a provider that never polls and never notifies.
                  ⚠ stopWatching (:57-60) has no caller anywhere in lib/ — dead code. Once
                    started, the poll runs for the life of the session.
                  ⚠ AppSyncState.lastSyncAt is only ever copied from its own previous value
                    (:86-92). Nothing assigns it. It is permanently null. (Also recorded in
                    sync-pipeline.md ㉗.)

⑱ WANT: the screen the partner is staring at refreshes itself when the sync finishes
        └─ need: the screen must observe the syncing→done edge and then be allowed through
                 ⑭'s gate
           ⟹ ADD (built, and cannot fire): _onSyncStatusChanged — on the falling edge it
                  sets _lastLoadedAt = null and calls _evaluateAndLoad
                  frontend-flutter/lib/core/mixins/data_loading_mixin.dart:59-71
                  ⚠ DEAD PATH. _lastLoadedAt = null makes isStale FALSE, because isStale
                    requires _lastLoadedAt != null (:81-82). On this edge the other three
                    disjuncts are also false: the screen has loaded (_lastLoadedAppId is
                    set), the app has not changed, demo mode has not changed. No load is
                    dispatched. Compare ⑮ and ⑯, which clear _lastLoadedAppId as well and
                    therefore do fire.
                  ⚠ Worse than inert: after any sync completes while the screen is alive,
                    that screen's staleness trigger is disabled for the rest of the session,
                    because nothing re-populates _lastLoadedAt except a load.
                  ⚠ Corrects sync-pipeline.md ㉗, which states this listener "re-fires
                    loadData". It is reached; it returns without loading.
                  ⚠ Even if it fired, ⑰ gates it: no Apps-screen visit, no poll, no edge.

⑲ WANT: switching apps mid-load does not paint the previous app's numbers
        └─ need: the earlier request's result must be discarded when a newer one starts
           ⟹ ADD: a per-provider CancelToken, cancelled at the top of each load, with the
                  captured token re-compared before settling state
                  frontend-flutter/lib/providers/revenue_at_risk_provider.dart:60-99
                  (cancel :61, cancel-branch guard :83, settle guard :95) — the idiom in
                  31 of the 39 providers
                  ⚠ Reason recorded: IMPLEMENTATION_LOG.md:247 — "switching apps mid-load
                    caused stale data to overwrite new data."
                  ⚠ The 8 providers without it: api_key, apps, auth, organization,
                    plan_label, settings, sync_status, webhook.
                  ⚠ Cancellation is caused only by a SUBSEQUENT LOAD on the same provider,
                    plus dispose (dashboard_provider.dart:191-196). Toggling demo mode
                    cancels nothing: DemoModeCoordinator.setDemoMode only flips flags
                    (demo_mode_coordinator.dart:141-175). A live response that lands after
                    the toggle is still assigned; the getters hide it while demo is on
                    (dashboard_provider.dart:214-215) and reveal it the moment demo goes
                    off, as data for whichever app was selected before the toggle.
                  ⚠ DashboardProvider alone also auto-retries a 503 three times at 15s
                    (:176-189), so a fourth, unrelated dispatcher exists on that screen.

⑳ WANT: a partner on a report page looks at one app without changing the whole workspace
        └─ need: a per-screen filter that reaches the request
           ⟹ ADD: the screen's app chip writes the SCREEN'S OWN provider, which loads
                  immediately — not AppsProvider
                  frontend-flutter/lib/screens/dashboard/dashboard_screen.dart:108-139
                  (onSelected: dp.setSelectedApp at :111)
                  frontend-flutter/lib/providers/dashboard_provider.dart:78-84
                  ⚠ The consequence is mechanical. ⑫ left AppsProvider.selectedAppId
                    untouched, and ⑭'s gate loads `appsProvider.selectedAppId`
                    (data_loading_mixin.dart:76) into loadData, which calls
                    dp.setSelectedApp again (dashboard_screen.dart:43-45). So the next tab
                    tap more than two minutes later silently reverts the chip to the
                    workspace app — including reverting an "All Apps" (null) selection to a
                    single app. See the Detail toggle for the full trace.

㉑ WANT: the partner can tell whether what they are looking at is current
        └─ need: an age computed somewhere and rendered somewhere
           ⟹ ADD (built, never populated): "Synced N min ago" under each card on the Apps
                  screen, from ShopifyApp.lastSyncAt
                  frontend-flutter/lib/screens/apps/apps_screen.dart:194-200, formatter at
                  :311-316
                  frontend-flutter/lib/models/app_model.dart:13, :37-39 (reads last_sync_at)
                  ⚠ ListApps never emits last_sync_at. The response map has nine keys
                    (id, uuid, name, tracking_enabled, revenue_share_tier, install_count,
                    app_store_slug, created_at, updated_at) and that is not one of them
                    (backend/internal/interfaces/http/handler/app.go:256-266); the string
                    "last_sync_at" does not occur anywhere in backend/. For live data the
                    field parses to null and the text never renders.
                    (Corrected 2026-12-17, review round 1: an earlier draft said eight.)
                  ⚠ The badge above it is worse. syncStatus reads sync_status, also never
                    emitted, and app_model.dart:40 defaults it to 'synced' — so the Apps
                    screen shows a green "Synced" badge for every app, always, including an
                    app that has never synced or whose last sync failed
                    (apps_screen.dart:188-192).
                  ⚠ verification.md:112-119 checks "Apps page shows 'Synced X ago' per app"
                    and "Sync completes → 'Synced just now' shown". Both boxes are
                    unchecked, and the demo dataset does populate lastSyncAt
                    (frontend-flutter/lib/mock_data/mock_apps.dart:12, :23, :34) — so in
                    demo mode the text appears and looks correct.

CONSUMER: a Shopify app developer reading a KPI. What they get is the value of the most
recent snapshot row that exists at or before their window's end, written by a pipeline that
runs every 12 hours plus once at 03:00 UTC, fetched by their browser at most once every two
minutes per screen. The headline carries no date. The trend beside it does — six report
handlers and the trend endpoint emit each row's own Date, and two report charts paint it on
the x-axis — so on those two screens the age is on the page, in the axis, next to a KPI
that does not share it. See the centrepiece.
```

## A date survives in the trend and dies in the headline

**Every snapshot row carries its own `Date`, and whether a partner ever sees it depends
entirely on which part of the page the value lands in.** In a trend array the date survives
the whole way — SQL column, Go DTO, Dart model, chart axis. In a headline KPI it is dropped
at the first DTO and never recovered. The two sit inches apart on the same screen, and the
one the partner reads for the number is the one with no date on it.

*Corrected 2026-12-17 (review round 1).* An earlier draft claimed that **no surface in the
live product encodes the age of the data**, over "eight places". False at three layers —
response, model and pixel — and the falsifying evidence was already in this document: the
slab's own ⑧ describes a trend built from rows, and those rows ship their dates. The grep
behind the claim searched `lib/models/` and `lib/widgets/` for `asOf`, `as_of`,
`generatedAt`, `updatedAt`; the field is called `date`, so it could not have been found,
and the two charts that already paint the signal went unmentioned.

**Scope.** Searched: snapshot-backed handler DTOs in
`backend/internal/interfaces/http/handler/`, `frontend-flutter/lib/models/`,
`frontend-flutter/lib/widgets/`, and the chart axis builders in
`frontend-flutter/lib/screens/`. Not an exhaustive sweep of the repo.

### Where the date survives

- **Backend, seven emitters.** Six report handlers put `snap.Date.Format(dateLayout)` on
  each trend point — `revenue_at_risk_handler.go:299`, `retention_handler.go:264`,
  `usage_report_handler.go:238`, `mrr_report_handler.go:247`, `churn_handler.go:251`,
  `active_customers_report_handler.go:272`. A seventh, of a different shape, is the
  `/metrics/trend` endpoint's `trendSnapshotResponse.Date`
  (`backend/internal/interfaces/http/handler/metrics.go:162`), which carries the full row.
- **Client model.** `MrrSnapshot.date` parses `json['date']`
  (`frontend-flutter/lib/models/analytics_model.dart:1-17`).
- **Pixels, two screens.** The churn chart renders
  `DateFormat('MMM d').format(trend[i].date)` on its x-axis
  (`frontend-flutter/lib/screens/reports/churn_screen.dart:386-389`), and the retention
  chart does the same (`retention_screen.dart:374-390`). On those two screens the last
  x-axis label **is** the date of the newest row in range — which is exactly the "as of"
  this document went looking for.

### Where it dies, and what the partner is left with

1. **The headline KPI.** `latestSnapshot` picks a row and the summary DTO keeps only its
   measures (`metrics_aggregation_service.go:114-128` has no `Date` field; ⑦). So on the
   churn and retention screens the chart knows the as-of date and the KPI above it does
   not, and on every other report screen nobody does.
2. **The dashboard, which fetches the date and throws it away.** `MrrSnapshot` carries it,
   and the chart plots `FlSpot(i, …)` by array index with **all four axis title sets
   disabled** (`dashboard_screen.dart:302-305`, `:310-315`). The signal reaches the widget
   and is not drawn.
3. **`forecast.generated_at`** (`forecast_handler.go:139`) — not in the five fields
   `ForecastResult.fromJson` parses (`analytics_model.dart:142-152`).
4. **`insight.generated_at`** (`insight.go:78`) — not in the five fields
   `AiInsight.fromJson` parses (`insight_model.dart:18-27`). The insight's own `date` IS
   parsed, but that is the day the insight is *about*.
5. **Sync-job timestamps.** `jobToJSON` emits `created_at`, `updated_at` and,
   conditionally, `started_at` and `completed_at`
   (`backend/internal/interfaces/http/handler/queue_sync.go:315-327`). `SyncJob` parses two
   (`sync_status_service.dart:13-14`, `:41-45`) and renders neither — nothing in `lib/`
   reads `.createdAt` or `.completedAt`. `completed_at` could not help anyway:
   `getActiveSyncJobs` filters `status=processing` (`:95-111`), so a completed job is never
   in the response and the field is null in every payload the client sees.
6. **`AppSyncState.lastSyncAt`** — a client-side as-of field, never assigned (⑰).
7. **`/metrics`'s `period.start`/`period.end`** (`metrics.go:302-305`) — the window the
   client *asked for*, not the dates that answered; echoed unchanged over ⑩'s invented
   numbers when the window is empty.
8. **The explicit age string**, "Synced N min ago" on the Apps screen, fed by a key the
   backend never sends; and the badge beside it, always green for the same reason (㉑).
9. **`$0`** (⑨) and **a flat chart segment** (⑧) each mean two different things, and the
   value alone cannot say which.

### So what does a partner see when the data is stale, or a sync failed?

On churn and retention, a last x-axis label older than they expect — if they look at the
axis. Everywhere else, exactly what they see when everything is fine:

- **Stale by hours** (normal between syncs, ④/⑤): the previous day's values, rendered
  identically to today's.
- **Stale because the tail gap swallowed the window** (②/⑦): a value from weeks ago,
  presented as the window's figure.
- **A sync that died after wave 1, before wave 3** (③): today's row exists but its risk
  counts are the unreconciled charge-recency ones, so the Dashboard disagrees with the
  Subscriptions page and neither says why.
- **A sync that failed entirely**: `getActiveSyncJobs` filters `status=processing`, so a
  failed job is indistinguishable from a finished one — "done" is an absence, not an event
  (`sync-pipeline.md` ㉗).
- **A window with no snapshots at all**: `$0`, or fabricated growth numbers from
  `/metrics` (⑨, ⑩).
- **A load that failed with an HTTP error**: the *only* case with a deliberate signal —
  `LgErrorState` with a Retry button (⑯). An error is, perversely, the most honest state
  the UI has.

## Detail

<details><summary>② — where the snapshot series actually has holes</summary>

Three classes of gap, and only two of them are real:

- **Head gap.** Days before the first transaction produce no row: the loop `continue`s
  while `allTxsSoFar` is empty (`ledger_service.go:382-385`).
- **Tail gap.** The loop terminates at the latest *transaction* date
  (`:360`, `for !current.After(latest)` at `:369`), not at today. An app whose last charge
  was six weeks ago has no rows for those six weeks — except today's, written separately
  by ③.
- **Interior gaps do not occur.** The rebuild is destructive and deterministic and rewrites
  the whole span on every sync (`ledger-rebuild.md`), and the upsert is keyed on
  `(app_id, date)` (migration `000006…up.sql:28`), so a day inside the span is always
  present after a successful sync.

So the answer to "a missing day reads as a zero, a null, or the previous value" is: **it
depends which read path asks.** A trend series omits it (no point — ⑧). A headline KPI
returns the previous existing row (⑦). A window made entirely of missing days returns a
literal zero (⑨) or invented data (⑩). A forecast mis-dates everything after it, because
it counts array positions as days (`forecasting_engine.go:120-126`).

</details>

<details><summary>⑦ — proving the mid-period value</summary>

`FindByAppIDRange` is inclusive and ascending (`daily_metrics_snapshot_repository.go:171-172`).
`latestSnapshot` returns `snapshots[len-1]` (`churn_handler.go:143`). Neither consults `to`.
Take an app whose last transaction was 5 November and a partner selecting 1–30 November:

1. backfill wrote rows through 5 November and stopped (②);
2. ③ wrote a row dated today, which is outside the window;
3. the range query returns 1–5 November;
4. the headline is 5 November's `ActiveMRRCents`, labelled with the period 1–30 November.

The comment that would warn a reader says the opposite —
`metrics_aggregation_service.go:84`, "Uses end-of-period snapshot". It is describing intent
over code (`:95-104`) that takes the latest existing row. A recorded reason that is wrong is
worse than none, because the next reader stops looking.

</details>

<details><summary>⑭ — the freshness clock is per-State, and what go_router does to it</summary>

`_lastLoadedAt` and `_lastLoadedAppId` are instance fields on the screen's `State`
(`data_loading_mixin.dart:13-16`); `_staleDuration` is `static const` (`:17`). Freshness is
tracked **per screen instance, not per dataset** — two screens reading one provider keep
two independent clocks over one set of data, and a provider refreshed by screen A still
looks stale to screen B.

What a `go_router` branch rebuild does to it depends on the route:

- **Top-level branches** are `StatefulShellRoute.indexedStack` (`app.dart:115`), which keeps
  every visited branch's `State` alive in an `IndexedStack`. Switching tabs does **not**
  destroy the clock — which is the whole reason ⑬ had to exist.
- **A branch never visited** has no `State` and therefore no clock; it loads from scratch
  on first visit via `initState` (⑪).
- **Pushed sub-routes** — every `/reports/<x>` detail page, 30 of them
  (`app.dart:252-381`, sub-routes at `:258-377`) — are ordinary pushes onto the branch
  navigator. Popping disposes the `State`, so they load fresh on every entry and the
  two-minute window never applies to them.
- **A web page reload** destroys everything, including `AppsProvider`, whose only persisted
  state is the demo flag (`demo-mode.md` ③).

On a tab switch: the pulse fires (⑬), every live mixin screen evaluates, and only those
whose own clock has passed two minutes reload. A screen open for an hour without a tab tap
never reloads — there is no timer; staleness is checked only when something notifies.

</details>

<details><summary>⑱ — the syncing→done edge, traced</summary>

```
_onSyncStatusChanged()                       data_loading_mixin.dart:59
  currentState.isSyncing == false
  _wasSyncing == true                        → the falling edge
  _lastLoadedAt = null                       :67
  _evaluateAndLoad()                         :68
    isDemoMode      = false
    currentAppId    = selectedAppId (set)
    wasDemoNowLive  = false                  :78
    appChanged      = false                  :79-80  (same app)
    isStale         = false                  :81-82  (_lastLoadedAt is null)
    gate at :87     = (_lastLoadedAppId == null) || false || false || false
                    = false                          (_lastLoadedAppId is set)
  → no loadData
```

The line that was meant to force a reload is the line that prevents it. `refreshData` (⑮)
and `retryLoad` (⑯) clear `_lastLoadedAppId` as well, which is why they work — the
difference between a working reset and a dead one in this file is one assignment.

Two further consequences:

- `_lastLoadedAt` stays null afterwards, so `isStale` cannot be true again **until some
  other disjunct fires a load**, because only a load re-stamps it (`:89`). The ones that
  still can: an app change, a demo→live transition, and the two manual resets
  (`refreshData`, `retryLoad`); the demo-entry branch at `:97-100` also clears
  `_lastLoadedAppId`, which re-arms the gate. So the staleness trigger is dead *until the
  next load from one of those*, not forever.
  *Corrected 2026-12-17 (review round 1):* an earlier draft of this toggle said "one
  completed sync permanently disables that screen's staleness refresh". The step's own
  bullet hedged correctly; this one did not.
- The edge itself is usually unreachable: `_wasSyncing` can only have become true if
  `SyncStatusProvider` was polling, which only happens after an Apps-screen visit (⑰).

*Corrects `sync-pipeline.md` ㉗*, which lists this listener as part of how the UI learns a
sync finished.

</details>

<details><summary>⑳ — the app-selection split, and the chip that reverts itself</summary>

There are **three** places a "selected app" lives, not two:

| Where | Written by | Read by |
|---|---|---|
| `AppsProvider.selectedAppId` | `setSelectedApp` (`apps_provider.dart:93-97`), backend preference on load (`:64-76`) | the mixin's gate (`data_loading_mixin.dart:76`) |
| the screen's own provider `_selectedAppId` | the screen's chip (`dashboard_screen.dart:111`) | the actual HTTP request (`dashboard_provider.dart:78-84`) |
| `AppsProvider.apps.first.id` | nothing — it is positional | LgPage's "Syncing…" indicator (`lg_page.dart:69-70`) and `DemoModeCoordinator.switchToLiveMode` (`demo_mode_coordinator.dart:183`) |

The consequence, step by step, on the Dashboard with two apps:

1. `AppsProvider.selectedAppId` = App A (resolved from the backend preference).
2. The partner picks App B from the chip → `dp.setSelectedApp("B")` → B's metrics load.
   `AppsProvider.selectedAppId` is **still A**; nothing wrote to it.
3. The mixin's `_lastLoadedAppId` is also still A — it tracks only `AppsProvider`.
4. Two minutes later the partner taps any nav item. The pulse fires (⑬), `isStale` is true,
   and the gate calls `loadData(A)`.
5. `DashboardScreen.loadData` is `dp.setSelectedApp(appId)` (`dashboard_screen.dart:43-45`),
   so the chip snaps back to A and A's numbers load over B's.

The same trace reverts an **"All Apps"** selection: the chip can set `null`
(`dashboard_screen.dart:113-115`, `:135`), and the gate only ever passes a non-null id. The
cross-app view is therefore the least durable selection in the product.

Nothing in `DECISIONS.md`, `IMPLEMENTATION_LOG.md` or `future.md` records this split as a
decision; `IMPLEMENTATION_LOG.md:97-103` records the opposite intent — moving the mixin off
`apps.first` onto a persisted selection — without moving the chips.

</details>

<details><summary>⑲ — what a late response does</summary>

A response that lands after the user moved on takes one of three paths:

- **After an app switch**: the switch triggers a new load on the same provider, which calls
  `_cancelToken?.cancel('Superseded')` first (`revenue_at_risk_provider.dart:61`). Dio
  throws `DioExceptionType.cancel`; the handler returns without assigning
  (`:78-83`), and the settle guard `token == _cancelToken` (`:95`) stops the dead request
  clearing the new one's spinner. Correct, and the comments at `:80-83` and `:93-94` record
  exactly why both guards are needed.
- **After a demo-mode toggle**: nothing cancels. `DemoModeCoordinator.setDemoMode` flips 33
  booleans and returns (`demo_mode_coordinator.dart:141-175`). The live response is assigned
  into the provider's live field; the getters hide it while demo is on
  (`dashboard_provider.dart:214-215`); it reappears, unlabelled and possibly for the wrong
  app, the moment demo is switched off.
- **In one of the 8 providers with no cancel token** (api_key, apps, auth, organization,
  plan_label, settings, sync_status, webhook): nothing stops it at all.

</details>

<details><summary>Where the reasons were looked for</summary>

Searched for a recorded rationale behind the two-minute window, the trigger set, the
per-State clock, the app-selection split, and the omission of the snapshot date from the
headline DTOs:

- `DECISIONS.md` — `stale` appears five times: `:587`, `:629`, `:703`, `:721` and
  `:1152` (the last an unrelated logging-stack note). All are about sync locks, job
  recovery, transaction upserts or log alerting; nothing on the client. `:721` is the
  recorded reason for ⑤. *Corrected 2026-12-17 (review round 1): an earlier draft said
  five occurrences and listed four.*
- `IMPLEMENTATION_LOG.md` — the richest source. `:97-103` (selection moved off
  `apps.first`), `:125-136` (the "Fix Stale Data" entry: the three problems, the notifier,
  the 2-minute threshold stated as a bare fact, the refresh button on "all 9 data screens",
  the sync-aware auto-refresh), `:238-247` (why the mixin replaced the old patterns, and
  the cancellation reason for ⑲). What is recorded is the *set* of triggers; what is not
  recorded is *why two minutes*.
- `future.md` — `:24` and `:33` discuss live-numerator-over-snapshot-denominator staleness
  in report ratios, which is a different staleness; `:68` plans the Bloc migration and
  names the mixin. Nothing on the window.
- `verification.md` — `:101-126` is the manual checklist for exactly this feature, with
  every box unchecked, including the two Apps-screen "Synced X ago" checks (㉑) and
  "Sync completes → page auto-reloads with fresh data" (⑱, which cannot happen).
  `:63-71` is the mixin-refactor checklist, also unchecked.
- `PROD_TEST_TRACKER.md` — `:47` and `:51` are the RISK-1 convergence numbers behind ③; the
  phrase "Dashboard snapshot lags" at `:51` is the closest thing to a recorded staleness
  observation anywhere, and it is about correctness, not age display.
- `docs/developer/` (40 files) — `31-queue-based-sync-system.md:170` has an unrelated
  2-minute grace period for orphaned jobs; `09-daily-snapshots.md:48, :68` is the stale
  monthly-backfill claim corrected in ②. No Flutter doc (21-28) mentions the mixin.
- `docs/designs/` — `08-revenue-api.md:38, :55, :72` discuss read-model staleness for
  external API consumers and propose documenting an SLA. That is the only place in the
  corpus where anyone proposes *telling* a consumer how fresh data is, and it is about the
  partner-facing API, not the app.
- `docs/DATA_LOADING.puml` — the diagram for this subsystem. Accurate about mechanism
  (`:66-74`, `:173-179`: three listeners, the six detected conditions, `>2 min`) and **stale
  about scope**: it enumerates 33 screens across three lists (`:181-193`) where 41 now mix
  the mixin in. The eight it misses are activation, active_customers, customer_insights,
  fee_audit, ledger_recon, mobile_reviews, plan_labels and store_detail. It also records
  sync→done as a working trigger (`:71`, `:177`).
- `docs/REPORTS.md` — one mention, `:138`, listing the refresh button as an LgPage
  standard.
- Searched for the date-on-the-headline decision specifically: no ADR, log entry, design
  or comment anywhere discusses exposing a snapshot's date, in either direction. The trend
  DTOs simply carry it and the summary DTOs simply do not.
- Code comments — dense and honest on the cancel-token idiom (`revenue_at_risk_provider.dart:80-83, :93-94`),
  the downsample rule (`trend_interval.go:48-51`), wave ordering (`ledger_service.go:413-416`)
  and the dashboard's chip/trend split (`dashboard_provider.dart:90-91, :137-139`). Silent
  on the staleness constant, on the app-selection split, and on why the headline DTOs drop
  a date the trend DTOs beside them keep.
- `git log -S"_staleDuration"` — one commit, `a4e8819` (9 May 2026), whose subject and body
  are entirely about snapshot backfill and trend granularity and never mention the constant.

**Recorded:** ③, ⑤, ⑧, ⑪, ⑫, ⑬, ⑲ (seven steps).
**Recorded but wrong:** ② (`09-daily-snapshots.md` says monthly backfill), ⑦
(`metrics_aggregation_service.go` says end-of-period), ⑱ (`sync-pipeline.md` ㉗ says
sync→done re-fires loadData) — three claims, in a developer doc, a code comment and a
sibling derivation respectively.
**Unrecorded:** the two-minute magnitude (⑭), the per-State clock (⑭), the omission of
the snapshot date from the summary DTOs while the trend DTOs keep it (⑦, the centrepiece),
and the app-selection split (⑳).

</details>

## The reusable core = 7 pieces

Strip the names out and this is a shape most precomputed-analytics products grow:

1. **A dated materialised row** per (tenant, day) holding the measures a screen shows, so a
   read is one indexed query and never a vendor API call.
2. **A backfill that replays history** into those rows, bounded by the source data's own
   extent — which is where the gaps come from, always at the head and the tail.
3. **A separate writer for "now"**, run after whatever reconciliation the batch path skips,
   because the current period is the one users check against another screen.
4. **A "latest in range" reducer** that turns N rows into one headline. This is the piece
   that silently converts "we have no data for the end of your window" into "here is a
   number", and it is the piece to make carry its row's date.
5. **A client staleness window** keyed to a navigation event rather than a timer, so an idle
   tab costs nothing — at the price that an idle tab is also never refreshed.
6. **A superseded-request guard** (cancel + token identity re-check before settling state),
   without which app-switching paints the wrong tenant's numbers.
7. **An age, carried end to end — on the same path as the value it describes.** The row
   has a date. Here it reaches the trend DTO, the trend model and two chart axes, and is
   dropped from the summary DTO behind every headline — so the number a person reads is
   the one surface with no age on it, while the chart beside it has one. Carrying it on
   the headline costs one field; not carrying it is why none of the other six pieces is
   visible to the reader.

## What this does not include

- **The sync pipeline that writes the rows** — enqueue, locks, waves, crash recovery, and
  how "done" is inferred from an absence: `sync-pipeline.md`.
- **The rebuild that computes them** — determinism, idempotency, the inference rules over
  Shopify data: `ledger-rebuild.md`.
- **The demo/live gate** the mixin consults before loading anything, the 33-provider flag,
  and the full account of where mock data reaches a live user (⑩ is one instance of it):
  `demo-mode.md`.
- **Risk-state freshness.** Risk is computed once per sync and persisted; read handlers never
  re-run the engine. Why, and what it costs: `risk-and-cancel-trap.md`.
- **Report paging and the two "totals"** — a preview's rows and a detail page's rows can
  disagree for reasons unrelated to freshness: Task 9, not yet written.
- **The Revenue API's own staleness contract** for external consumers, which is tracked
  separately in `docs/designs/08-revenue-api.md` (D3) and has a `last_synced_at` column the
  app-facing API does not.
- **Caching of API responses.** There is none to document. No handler sets `ETag` or a
  caching `Cache-Control`; the only `Cache-Control` in the backend is `no-cache` on the
  chat SSE stream (`backend/internal/chat/handler.go:102`). Flutter web's generated service
  worker caches the app bundle, not API responses. Every number on screen came from a live
  query against Postgres — which is why the whole freshness story lives in the two places
  this chain covers: when the rows were written, and when the screen last asked.
