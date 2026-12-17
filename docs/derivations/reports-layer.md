# Reports layer

Verified against ledgerguard@45182e1, 2026-12-17.

**This chain explains how a report request becomes rows on a screen, and what the 21
report endpoints and 30 report screens agree on without any single file saying so: a
copy-pasted handler prologue, two mutually incompatible paging contracts, a catalog whose
"Coming soon" badge is computed from a missing route rather than from missing data, and a
CSV export that only works in a browser.** If you read one section, read *"How many
reports are there — seven answers, and what each one counts"*: every count in this repo's
own docs counts something different, and the gaps between them are where this layer's bugs
live.

*Review round 1 (2026-12-17) changed one conclusion.* An earlier draft said no shell-level
503 intercept exists in `frontend-flutter`, making ADR-042 a decision that was never built.
It was built; it is simply scoped to the org bootstrap and cannot see a report's 503, so
both the chosen design and the one ADR-042 rejected exist side by side. See the ⑱ toggle.
Four further counts and cites were corrected, each marked in place.

*Two premises handed to this document were wrong and are corrected in the chain.*
(a) "None of the conventions are written down" — the backend skeleton **is** written down,
in `docs/designs/01-reports-platform.md` (2026-09-25) and
`docs/diagrams/puml/53-report-paging-preview-detail-sequence.puml`. What is undocumented is
the client half and the catalog. (b) "Infinite scroll on list screens" — there is no
infinite scroll anywhere; the list screens use an explicit **Load More** button that
appends (㉑).

This chain depends on three committed derivations and does not re-derive them:
[`plan-and-price.md`](plan-and-price.md) for what a plan label is (every
`Subscription.PlanName` is `""`), [`freshness-and-refresh.md`](freshness-and-refresh.md)
for snapshot-vs-now semantics and the data-loading mixin, and
[`auth-and-tenancy.md`](auth-and-tenancy.md) for `resolveAppFromRequest` and 404-not-403.

```
① WANT: a partner opens a Reports tab and can see which reports exist before picking one
        └─ need: a list of report names the landing page can render on first paint, which
                 means a list that does not depend on a backend round-trip
           ⟹ ADD: ReportsScreen._categories — a static const list of 6 categories holding
                  23 _ReportEntry records (title, description, nullable route)
                  frontend-flutter/lib/screens/reports/reports_screen.dart:14 (the list),
                  :267-272 (_ReportCategory), :274-279 (_ReportEntry)
                  ⚠ Recorded and WRONG, in the class's own doc comment: reports_screen.dart
                    :9-10 says "Only 'Revenue at Risk' is active; the rest are marked
                    'Coming soon'". 22 of the 23 entries carry a route today. The comment
                    was true at commit 029c218 and has never been updated.

② WANT: a report the team has not built yet still appears, so the catalog reads as a
        roadmap rather than a shrinking menu
        └─ need: an entry that renders as a card but has no destination to navigate to
           ⟹ ADD: _ReportEntry.route as a NULLABLE field — null is the whole signal
                  reports_screen.dart:277, consumed at :206 (active = entry.route != null),
                  :235 (the "Coming soon" pill), :255 (0.7 opacity, no gesture detector),
                  :260 (the tap, only on the active branch)
                  ⚠ "Coming soon" therefore means "no client route is coded", never "no
                    data". A report whose route exists but whose table can never be
                    populated gets a live card indistinguishable from a working one — see
                    the centrepiece and ㉔.
                  ⚠ Exactly one entry is route-less today: Payout Accuracy
                    (reports_screen.dart:118). It is also the one row REPORTS.md §6 marks
                    Pending (docs/REPORTS.md:226) — so catalog and spec agree here, by
                    coincidence, since nothing links them.

③ WANT: tapping a card opens that report
        └─ need: a navigable route for every non-null route string in ①
           ⟹ ADD: the /reports StatefulShellBranch with 30 child GoRoutes
                  frontend-flutter/lib/app.dart:251-377 (parent at :254, children :258-376)
                  ⚠ 22 of the 30 are top-level report screens and match the 22 routed
                    catalog entries one-for-one. The other 8 are the detail screens of ⑱,
                    which are NOT in the catalog by design.
                  ⚠ Nothing checks the correspondence. A report shipped without a catalog
                    edit is reachable only by typing its URL: the route resolves, the
                    screen renders, and the landing page never mentions it. A catalog entry
                    whose route string is misspelled falls through to GoRouter's error page.
                    Neither case is caught by a test — there is no reports_screen_test.

④ WANT: the report screen shows the partner's real numbers
        └─ need: an HTTP endpoint per report that the client can call with an app id
           ⟹ ADD: 21 GET /{appID}/reports/<slug> registrations
                  backend/internal/interfaces/http/router/router.go:280 (revenue-at-risk)
                  through :417 (reviews); the full slug list is in the centrepiece
                  ⚠ Every one is wrapped in if cfg.<X>Handler != nil (router.go:279, :284,
                    :289, …) — a missing dependency removes the route instead of failing
                    boot. That is degradation-policy.md's subject, not re-derived here.
                  ⚠ /reports/cohorts is an ALIAS: the same CohortHandler.GetCohorts is also
                    mounted at /{appID}/cohorts for the analytics tab (router.go:386-391,
                    reason recorded in the comment at :386-388). Reviews has the same shape
                    (/reviews at :415, /reports/reviews at :417).

⑤ WANT: no partner can read another partner's report by guessing an app id
        └─ need: every report endpoint resolves the app THROUGH the caller's partner
                 account, not from the URL alone
           ⟹ ADD: resolveAppFromRequest, called in 21 of 21 report handlers
                  backend/internal/interfaces/http/handler/app_lookup.go:58-97
                  (ownership check at :86-94; 404-not-403 reason recorded at :87-88)
                  ⚠ This is the one convention with 100% adherence AND a recorded reason.
                    It is derived in auth-and-tenancy.md; here it matters only as the thing
                    every report handler's second statement is.

⑥ WANT: an expired session shows "sign in again", not an empty report
        └─ need: the handler refuses an anonymous request before it reads any data
           ⟹ ADD: the user == nil -> 401 "authentication required" prologue, 21 of 21
                  handlers, e.g. churn_handler.go:80-84, mrr_report_handler.go:76-80,
                  fee_audit_report_handler.go:71-74
                  ⚠ CHOICE, not forced: the /apps route group already runs cfg.AuthMW, so
                    UserFromContext cannot be nil inside a report handler. The alternative
                    was to let the middleware own it. Reason unrecorded — no ADR, no
                    comment, no commit body explains the duplication; it was copied from
                    the first report (revenue_at_risk_handler.go:99-103) into the next
                    twenty.

⑦ WANT: a Postgres outage shows "service unavailable" instead of a $0 report
        └─ need: a repository error maps to a status the client can tell apart from "this
                 app genuinely has no rows"
           ⟹ ADD: a 503 writer per handler — writeRepoError and its 17 renamed twins
                  revenue_at_risk_handler.go:165-169 (the original),
                  mrr_report_handler.go:122-125, churn_handler.go:132-135,
                  retention_handler.go:131, cohort_handler.go:88,
                  earnings_report_handler.go:134, installs_report_handler.go:152,
                  net_new_subs_report_handler.go:128, payout_history_report_handler.go:120,
                  payout_schedule_report_handler.go:116, review_report.go:92,
                  revenue_mix_report_handler.go:186, subscriptions_report_handler.go:135,
                  uninstall_context_handler.go:115, usage_report_handler.go:138,
                  usage_trends_report_handler.go:111, activation_report_handler.go:111,
                  active_customers_report_handler.go:132
                  ⚠ CHOICE, not forced: 18 byte-identical four-line functions differing
                    only in name (six lines with the comment), when the first
                    (writeRepoError) was already package-scoped and callable. Reason
                    unrecorded. The other three handlers have no writer:
                    customer_insights_report_handler.go:130-132 inlines the same 503, and
                    the two Guard reports never emit 503 at all because each drops a failed
                    month with a bare continue inside its per-month loop —
                    ledger_reconciliation_report_handler.go:115-118 and, for Fee Audit,
                    fee_shared.go:58-61 (reached from fee_audit_report_handler.go:90).
                    Corrected 2026-12-17 (review round 1): an earlier draft said both
                    absorbed the error "inside buildFeeAudit". Only Fee Audit does; Ledger
                    Reconciliation has its own copy of the loop and never calls
                    buildFeeAudit at all. The real behaviour is worse than that draft's —
                    a month whose transaction read fails is SILENTLY DROPPED FROM A
                    RECONCILIATION TABLE, so the verdict banner reads clean over fewer
                    rows, and the one report whose job is to prove the money adds up is the
                    one that cannot tell a partner it failed to look.
                  ⚠ The reason for 503 ITSELF is recorded — ADR-042, DECISIONS.md:901-929 —
                    and every writer's comment cites it.

⑧ WANT: opening a report shows something without the partner choosing a window first
        └─ need: a from/to pair to exist even when the query string carries none
           ⟹ ADD: parseDateRange — to = now, from = to − 30 days, and an unparseable value
                  silently falling back to the same defaults
                  revenue_at_risk_handler.go:171-182
                  ⚠ 14 of the 21 handlers call it (revenue-at-risk, churn, retention, mrr,
                    active-customers, earnings, revenue-mix, usage, usage-trends,
                    payout-schedule, payout-history, uninstall-context, installs,
                    net-new-subscriptions). The other 7 take no date range: subscriptions,
                    activation, customer-insights, ledger-reconciliation, cohorts and
                    reviews are all-time; fee-audit takes ?months= (1..24, default 6 —
                    fee_audit_report_handler.go:82-87).
                  ⚠ from=banana is indistinguishable from from= absent. No report endpoint
                    returns 400 for a malformed date.

⑨ WANT: a 12-month trend does not draw 365 dots on a phone
        └─ need: a trend granularity derived from the window width rather than fixed
           ⟹ ADD: resolveTrendInterval (<=31d day, <=92d week, else month) plus
                  downsampleSnapshots, and an "interval" field in the JSON
                  backend/internal/interfaces/http/handler/trend_interval.go:22-32,
                  :52 (downsampleSnapshots)
                  ⚠ Recorded and WRONG: trend_interval.go:18-19 calls this "the single
                    ladder every report shares". Seven handlers call it — active-customers,
                    churn, installs, mrr, net-new-subs, retention, usage. Revenue at Risk,
                    the FIRST report, returns raw daily snapshots and has no interval field
                    at all (buildTrend at revenue_at_risk_handler.go:295-304; the report
                    struct at :73-85). On a 12-month window Revenue at Risk ships ~365
                    points where MRR ships ~12. Usage Trends does its own Monday-anchored
                    ISO weeks instead.

⑩ WANT: the partner can change the window on the report page
        └─ need: a client-side set of presets whose arithmetic matches the server's default
                 so "Last 30 days" means the same thing on both sides
           ⟹ ADD: DateRangePreset / resolveDateRange, defaulting to last30Days
                  frontend-flutter/lib/core/date_range.dart:6-20 (default at :19),
                  :34-50 (resolution; all-time is the sentinel '2000-01-01' at :48),
                  :56-88 (the chip control)
                  ⚠ 15 report screens wire it (onDateRangeChanged, rendered by LgPage —
                    lib/widgets/lg_page.dart:27, :133-136). Fourteen have a date-aware
                    handler (⑧). The fifteenth is Activation: its service sends from/to
                    (lib/services/activation_service.dart:90-91) and GetActivation never
                    reads them — buildActivationReport takes only events and subs
                    (activation_report_handler.go:96, :120-133). The chip renders, the menu
                    opens, nothing changes. The only hint is a KPI footnote reading
                    "all-time install → paid conversion" (activation_screen.dart:324) on
                    the same page as the live-looking chip (:140).

⑪ WANT: a partner hands the table to their accountant as a file
        └─ need: a second representation of the same rows that a spreadsheet opens
           ⟹ ADD: the if strings.EqualFold(query "format", "csv") branch, in 21 of 21
                  report handlers, using encoding/csv so free-text names containing commas
                  stay one column
                  mrr_report_handler.go:109-112 + writeMRRPlansCSV at :256-274;
                  revenue_at_risk_handler.go:148-151 + writeStoresCSV at :308
                  ⚠ Each CSV exports ONE table, chosen by the handler author, and never the
                    KPIs: the MRR CSV is the per-plan table (plan, activeSubs, mrrCents,
                    pctOfTotal — mrr_report_handler.go:261), so the headline MRR the partner
                    is looking at is absent from the file called mrr.csv.

⑫ WANT: the download carries the partner's identity, not an anonymous browser request
        └─ need: the bytes fetched through the authenticated Dio client rather than by
                 navigating the browser to the URL, since a navigation carries no Bearer
                 header and 401s
           ⟹ ADD: fetchCsvBytes with ResponseType.bytes on every report service
                  frontend-flutter/lib/services/revenue_at_risk_service.dart:162-177
                  (the reason is recorded verbatim at :158-161)
                  ⚠ future.md:27 records a known gap shared by all of them: fetchCsvBytes
                    does not thread the provider's cancel token, so an export in flight
                    across an app switch lands under the wrong app.

⑬ WANT: those bytes end up in the partner's Downloads folder
        └─ need: something that hands a byte array to the host as a file, which only a
                 browser can do here
           ⟹ ADD: downloadBytes — a conditional import; Blob + object URL + synthetic
                  anchor on web, and a stub returning false everywhere else
                  frontend-flutter/lib/core/utils/file_download.dart:3-12,
                  file_download_stub.dart:6-8 (reason recorded at :3-5)
                  ⚠ On iOS/Android/desktop the Export CSV button is present, fires the
                    authenticated request, discards the bytes and shows a SnackBar: "CSV
                    export is only available on the web app." Byte-identical in 21 of 21
                    report screens (e.g. revenue_at_risk_screen.dart:53-60). No doc
                    mentions it, and docs/REPORTS.md:26 promises "CSV export" on every
                    report card unconditionally.

⑭ WANT: a whale partner's report does not ship fifty thousand rows to a phone
        └─ need: an upper bound on how many list rows one response can carry
           ⟹ ADD: parsePaging + pageSlice — ?limit/?offset, limit clamped to 200,
                  limit<=0 meaning "every row", offset clamped to 0, and an empty non-nil
                  slice past the end so JSON serialises [] not null
                  backend/internal/interfaces/http/handler/report_paging.go:10 (the 200,
                  with its reason at :8-9), :21-34, :39-48
                  ⚠ The clamp is JSON-only. In all 8 paging handlers the CSV branch sits
                    SIX LINES before the parsePaging call — csv/paging line numbers:
                    revenue_at_risk 148/154, churn 115/121, earnings 117/123, usage 120/126,
                    payout-schedule 98/104, payout-history 102/108, installs 135/141,
                    net-new-subs 111/117 — so format=csv returns the unbounded table. This
                    is recorded as a known risk: docs/designs/01-reports-platform.md:53
                    ("D2 … a whale store's CSV is unbounded … → proposed load test"). The
                    test does not exist (same file, :70).
                  ⚠ pageSlice slices a Go slice. The repository already returned every row
                    (e.g. subRepo.FindByAppID at mrr_report_handler.go:91). "Server paging"
                    here is payload paging, not query paging: page 40 of a table costs the
                    same database work as page 1, plus a full KPI recomputation.

⑮ WANT: the headline KPI does not change when the partner turns the page
        └─ need: every aggregate computed over the full set BEFORE the window is taken
           ⟹ ADD: the fixed statement order — build → total → CSV → page — in all 8 paging
                  handlers, recorded as a rule at report_paging.go:18-20
                  revenue_at_risk_handler.go:135-155, installs_report_handler.go:128-142
                  ⚠ This is the one convention the as-built design states outright
                    (docs/designs/01-reports-platform.md:15) and the one the code keeps.

⑯ WANT: the partner knows how many rows exist beyond the page they are looking at
        └─ need: the full count carried in the same response as the partial rows
           ⟹ ADD: a pre-paging total field, on the 8 paging reports — under five different
                  JSON names
                  storesTotal: revenue_at_risk_handler.go:84 (set :145),
                  churn_handler.go:74 (set :112), usage_report_handler.go:76 (set :117);
                  chargesTotal: earnings_report_handler.go:66 (set :113);
                  eventsTotal: installs_report_handler.go:94 (set :132);
                  rowsTotal: payout_schedule_report_handler.go:66 (set :95) and
                  payout_history_report_handler.go:70 (set :99);
                  newStoresTotal: net_new_subs_report_handler.go:78 (set :108)
                  ⚠ CHOICE, not forced: five names for one concept, where a shared "total"
                    (or an envelope {rows, total}) would have served and would have let one
                    Dart model parse all eight. Reason unrecorded. Each name is re-declared
                    in its own Dart model, so a ninth paging report means inventing a sixth
                    name.
                  ⚠ The other 13 report endpoints carry no total, because they return the
                    whole table.

⑰ WANT: the report page shows a taste of the big table, not the big table
        └─ need: the client to ask for a deliberately small window on the report page
           ⟹ ADD: k<Report>Preview = 8, declared eight separate times
                  churn_service.dart:162, earnings_report_service.dart:142,
                  installs_service.dart:204, net_new_subs_service.dart:167,
                  payout_history_service.dart:135, payout_schedule_service.dart:134,
                  revenue_at_risk_service.dart:182, usage_service.dart:154
                  (sent at e.g. revenue_at_risk_provider.dart:75)
                  ⚠ CHOICE, not forced: eight copies of one literal rather than a shared
                    kReportPreviewRows. Why 8 and not 5 or 10 is unrecorded — no ADR, no
                    wireframe note, no commit body. The preview→detail PATTERN is recorded
                    (commit 93bc708, "all 8 large report tables", plus
                    docs/diagrams/puml/53-report-paging-preview-detail-sequence.puml:18-58);
                    the number is not.

⑱ WANT: "View all" reaches every row, not the first eight
        └─ need: a second screen that owns an offset and can re-request windows
           ⟹ ADD: 8 dedicated detail screens, one per paging report
                  frontend-flutter/lib/screens/reports/: revenue_at_risk_stores_screen.dart,
                  churn_stores_screen.dart, usage_stores_screen.dart,
                  earnings_charges_screen.dart, payout_schedule_payouts_screen.dart,
                  payout_history_payouts_screen.dart, installs_events_screen.dart,
                  net_new_subs_subscriptions_screen.dart
                  (routed at app.dart:262-265, :270-273, :282-285, :298-301, :306-309,
                  :330-333, :338-341, :358-361)
                  ⚠ None of the 8 has a date-range control, and all 8 inherit the report
                    provider's _dateRange silently (revenue_at_risk_provider.dart:111-121
                    re-resolves the preset per page request). SEVEN of the 8 subtitles say
                    "Every <thing>" — true only for Revenue at Risk, whose rows come from
                    FindByRiskState with no date filter; for the other 6 "every" means
                    "every one inside a 30-day window the page never names". Revenue at
                    Risk contradicts itself inside one widget: subtitle "Every at-risk
                    store" (revenue_at_risk_stores_screen.dart:85-86) above emptyMessage
                    "No at-risk stores in the selected range" (:156).
                    Corrected 2026-12-17 (review round 1): an earlier draft said all 8.
                    usage_stores_screen.dart:84-85 is the exception — "USAGE and ONE-TIME
                    revenue by store — tracked separately from recurring MRR" claims no
                    completeness, and is the only one of the eight that does not.
                  ⚠ None of the 8 has an Export CSV action; CSV lives only on the 21 report
                    pages.

⑲ WANT: on that screen the column header stays put and the pager is not below the fold
        └─ need: a bounded-height widget owning header, scrolling body and footer, rather
                 than a table inside the page's own scroll view
           ⟹ ADD: LgPaginatedTable — sticky header, ListView body, fixed footer reading
                  "Showing X–Y of Z"
                  frontend-flutter/lib/widgets/lg_table.dart:128-225 (footer text at :203),
                  used with LgPage(scrollable: false) in all 8 detail screens
                  ⚠ The bounded-height requirement is recorded at lg_table.dart:123-127 (the doc comment) and
                    restated in all 8 screens (e.g. revenue_at_risk_stores_screen.dart
                    :88-89).

⑳ WANT: Prev/Next move a fixed amount
        └─ need: a page size for the detail request
           ⟹ ADD: k<Report>PageSize = 50, declared eight separate times beside the eight
                  previews of ⑰
                  revenue_at_risk_service.dart:185, churn_service.dart:165,
                  usage_service.dart:157, earnings_report_service.dart:145,
                  payout_schedule_service.dart:137, payout_history_service.dart:138,
                  installs_service.dart:207, net_new_subs_service.dart:170
                  ⚠ The pager arithmetic is duplicated eight times too, rather than owned by
                    the widget: from = offset+1, to = offset+rows.length,
                    canNext = to < total, both gated on !loading
                    (revenue_at_risk_stores_screen.dart:116, :148-155).

㉑ WANT: the Subscriptions, Stores, Transactions and Events LIST screens also stop hanging
        on a whale account
        └─ need: a paging contract for endpoints that are not reports and whose rows the
                 user accumulates rather than steps through
           ⟹ ADD: a SECOND, incompatible contract — ?page=&pageSize= (1-based, clamped to
                  100, a real SQL LIMIT/OFFSET), a response envelope with
                  total/page/pageSize/totalPages, and a "Load More" button that appends
                  backend/internal/interfaces/http/handler/subscription.go:126-132,
                  :194-195; persistence/subscription_repository.go:387 (LIMIT $n OFFSET $n);
                  persistence/transaction_repository.go:263;
                  frontend-flutter/lib/models/paginated_result.dart:1-17 (hasMore at :16);
                  subscription_list_screen.dart:216-227, store_list_screen.dart:160-169,
                  events_screen.dart:208-217, transactions_screen.dart:177-186
                  ⚠ Reason recorded, and a good one: IMPLEMENTATION_LOG.md:146 — "The Whale
                    persona (5 apps, ~50K shops) was causing the frontend to hang because
                    the backend returned the entire dataset as a single JSON blob". That
                    decision predates reports; the reports layer then invented limit/offset
                    instead of reusing it, and nothing records why.
                  ⚠ CORRECTION to this document's own brief: these are NOT infinite scroll.
                    frontend-flutter has no scroll listener on any list screen (no _onScroll
                    anywhere). The difference that matters is append-versus-replace, not
                    scroll-versus-click.

㉒ WANT: a partner narrows a report to one plan
        └─ need: a filter parameter the handler applies before it aggregates
           ⟹ ADD: ?segment=all|plan:<name> — on ONE handler
                  revenue_at_risk_handler.go:98 (the route comment), parseSegment at
                  :184-192, filterByPlan at :195-203, applied at :131-133
                  ⚠ DEAD THREE TIMES OVER. (a) No client ever sends it: no file under
                    frontend-flutter/lib/services/ puts a "segment" key in any report
                    query, and no provider passes one. Corrected 2026-12-17 (review round
                    1): an earlier draft said the word "segment" appears nowhere in the
                    app. It appears in several places, all unrelated — revenue_mix's
                    composition segments (revenue_mix_screen.dart:223), prose in
                    customer_insights_screen.dart:111 and :165, and the segments: parameter
                    of a segmented-button widget in events_screen.dart:84,
                    webhooks_screen.dart:51, dashboard_screen.dart:143 and
                    forecasting_tab.dart:43. None of them is this query parameter.
                    (b) plan:<name> matches on Subscription.PlanName, which
                    plan-and-price.md ② proves is "" for every subscription in every
                    environment, so any non-empty plan returns zero rows. (c)
                    parseSegment("plan:") returns "", which filterByPlan treats as no
                    filter. The only reachable behaviours are "no filter" and "empty table".
                  ⚠ Recorded as universal and WRONG:
                    docs/designs/01-reports-platform.md:31 lists "optional ?segment=" as
                    part of the uniform report contract, and docs/REPORTS.md:26 promises
                    "segment filters" on every report card. One of twenty-one, inert.

㉓ WANT: the plan column in a report is not a column of blanks
        └─ need: a label derived from data the rebuild already writes, resolved identically
                 by every report that groups by plan
           ⟹ ADD: planLabeler, wired into 4 handlers
                  plan_label.go:50-64, :115-126; called from
                  active_customers_report_handler.go, customer_insights_report_handler.go,
                  net_new_subs_report_handler.go, subscriptions_report_handler.go
                  ⚠ Derived in full in plan-and-price.md ③-⑦ and not re-derived here. What
                    matters for this chain: MRR groups by raw s.PlanName
                    (mrr_report_handler.go:209) and Revenue at Risk emits raw s.PlanName in
                    both JSON and CSV (revenue_at_risk_handler.go:63 the field, :246 the
                    row, :325 the CSV column), so two reports still render blank plan
                    buckets beside four that render "$139.99/mo".

㉔ WANT: a report with nothing to show says so instead of rendering zeroes
        └─ need: a per-report empty state the screen picks when its own data is absent
           ⟹ ADD: LgEmptyState, one per report screen, with report-specific copy
                  e.g. payout_history_screen.dart:173-179 (and the no-app state at :90-93)
                  ⚠ The copy describes a future that cannot arrive. Payout History filters
                    to EarningsStatusPaidOut (payout_history_report_handler.go:156) and
                    NOTHING in the tree writes PAID_OUT: DetermineEarningsStatus returns
                    only PENDING or AVAILABLE
                    (backend/internal/domain/service/earnings_calculator.go:63-68),
                    UpdateEarningsStatus the same
                    (backend/internal/domain/entity/transaction.go:149-157), and the
                    backfill at migrations/000018_add_earnings_tracking.up.sql:16-19 emits
                    only AVAILABLE or PENDING. The empty state says "Once earnings are
                    marked paid out, a monthly summary appears here." Nothing marks them.
                  ⚠ Recorded in exactly one place, and not on any surface a partner sees:
                    docs/REPORTS.md:218 — "NOTE: PAID_OUT is not populated by the pipeline
                    yet (P2 in future.md), so this report is empty with live data until
                    that path exists." Its catalog card (reports_screen.dart:83-86) carries
                    no badge, because ② computes the badge from the route.

㉕ WANT: a report that needs the developer to configure something says which thing
        └─ need: the response to distinguish "configured and empty" from "not configured"
           ⟹ ADD: storeBlock.Linked — an explicit per-store boolean in the Mobile Reviews
                  response, beside an Error field for a failed public fetch
                  mobile_reviews_handler.go:46-60 (Linked at :47, Error at :59; the
                  failure path that fills it at :146)
                  ⚠ This is the only report in the layer that models its own unconfigured
                    state. It is also the only one absent from REPORTS.md entirely — ㉖.

㉖ WANT: the team can see at a glance which reports have shipped
        └─ need: one list that is updated when a report ships
           ⟹ ADD: docs/REPORTS.md §6 "Build status (source of truth — keep updated as
                  reports ship)" — 22 rows, 21 shipped and 1 pending
                  docs/REPORTS.md:201-227
                  ⚠ The 21 shipped rows match the 21 routed endpoints of ④ exactly. The
                    22nd shipped report — Mobile Ratings & Reviews, which has a handler, two
                    routes, a catalog card, a screen, a provider and a service — is missing.
                    The string "mobile" appears nowhere in REPORTS.md.
                  ⚠ §6 also records two facts the code contradicts: the Installs row (:219)
                    says the recent-events table is "capped 50", and the Net-New row (:220)
                    says the same of its new-subs table. Neither handler has a cap: both
                    return every matching row and let the client's ?limit decide
                    (installs_report_handler.go:132-142,
                    net_new_subs_report_handler.go:108-118). A reader sizing a payload from
                    §6 is wrong by whatever the window holds.

CONSUMER: a Shopify app partner, through 22 report screens in frontend-flutter plus 8 paged
          detail screens; 22 Dart service/provider pairs that each own one endpoint, one
          date-range preset and (for 21 of them) one CSV button; and secondarily the AI
          chat's GraphQL resolvers, which answer report-shaped questions over the same
          repositories and share none of this layer's conventions.
```

## How many reports are there — seven answers, and what each one counts

Every number below was re-derived from the tree at `45182e1`. They disagree because each
counts a different artefact, and the brief's "~25 report handlers" matches none of them.
This list covers every definition the repo itself uses; it is not a claim that no eighth
definition could be invented.

| Count | What it counts | Where |
|---|---|---|
| **21** | routed `GET /{appID}/reports/<slug>` paths | `router.go:280-417` |
| **21** | handlers with the full prologue — 401 + `resolveAppFromRequest` + `format=csv` | the same 21, verified per file |
| **22** | rows in `REPORTS.md` §6, the declared source of truth (21 shipped + 1 pending) | `docs/REPORTS.md:201-227` |
| **22** | rows in `REPORTS.md` §5's archetype / wireframe library | `docs/REPORTS.md:173-195` (header at :173, rows :174-195) |
| **26** | rows in `REPORTS.md` §2's catalog, of which 4 are 🔴 "needs data we don't have" (Discounts, Uninstall Reasons, Trials, Engagement/Web/Marketing/Email) → 22 feasible | `docs/REPORTS.md:33-74` |
| **23** | entries in the Flutter catalog (22 routed + 1 "Coming soon") | `reports_screen.dart:14-126` |
| **30** | GoRoutes under `/reports` (22 report screens + 8 detail screens) | `app.dart:258-376` |
| **22** | Dart service ↔ provider pairs, one per report screen | `lib/services/`, `lib/providers/` |
| **~22** | the as-built design's own estimate, written 2026-09-25 | `docs/designs/01-reports-platform.md:11` |

The 21 routed slugs: revenue-at-risk, churn, retention, mrr, active-customers, earnings,
revenue-mix, usage, usage-trends, subscriptions, payout-schedule, payout-history,
uninstall-context, installs, activation, fee-audit, customer-insights,
ledger-reconciliation, net-new-subscriptions, cohorts, reviews.

The informative gaps:

- **21 endpoints vs 22 screens.** Mobile Ratings & Reviews is a report by every client-side
  definition — catalog card, route, screen, provider, service — and is served from
  `/{appID}/mobile/reviews`, not `/reports/*` (`router.go:369-372`). It is the one report
  the spec never heard of.
- **22 routed catalog entries vs 22 top-level routes.** They agree exactly today, by hand.
  Nothing enforces it: no test imports `reports_screen.dart`, and `_categories` is a
  `static const` the router never reads.
- **21 shipped spec rows vs 21 endpoints.** The one pairing that is exactly right — which is
  why §6 is worth keeping, and why its two "capped 50" claims (㉖) are dangerous: a list
  right about everything else reads as right about that too.
- **30 routes vs 23 catalog entries.** The 8 detail screens are deliberately uncatalogued; a
  ninth paging report's detail screen will be too, and nothing will say so.

## Detail

<details><summary>② — what "Coming soon" actually asserts</summary>

`entry.route != null` (`reports_screen.dart:206`) is the only input. The badge therefore
answers "did someone write a GoRoute string into this const list", and is silent about:

- whether the backend route exists (never consulted);
- whether the handler can return non-empty data (Payout History, ㉔);
- whether the handler's filters are reachable (Revenue at Risk's segment, ㉒);
- whether the date chip on the page does anything (Activation, ⑩).

So each card has exactly two states, and a report can be broken in four different ways
without leaving the "working" one. The inverse is equally unguarded: delete a catalog entry
and the report keeps working for anyone holding the URL.
</details>

<details><summary>⑥⑦ — the copy-pasted prologue, measured</summary>

All 21 handlers open the same way:

1. `user := middleware.UserFromContext(...)`; `if user == nil` → 401 (⑥). Fee Audit, Ledger
   Reconciliation and Customer Insights write it as a one-line
   `if user := …; user == nil` (`fee_audit_report_handler.go:71`); the rest use the
   three-line form.
2. `resolveAppFromRequest(r, h.partnerRepo, h.appRepo)`; on error, write
   `lookupErr.statusCode` and `lookupErr.message` verbatim — so 400 (bad UUID), 404 (missing
   app, or another org's app) and 503 (DB error while resolving) all reach the client from
   `app_lookup.go` without the handler naming any of them.
3. Fetch the full set from repositories.
4. Aggregate in package-level pure functions (`buildMRRReport`, `buildStores`, …) — which is
   why the suites are handler tests with fake repos rather than service tests.
5. CSV or JSON.

Step 2 means a report's error vocabulary is **four codes it never writes** plus the two it
does. `docs/designs/01-reports-platform.md:46,65` records the set.

One claim in that design is wrong about mechanism: :90 says handlers "`log.Printf` repo
errors with an operation tag (e.g. `"mrr: repo error in %s"`)". They use structured zap —
`logging.FromContext(ctx).Error("repo error", zap.String("op", op), zap.Error(err))`
(`mrr_report_handler.go:123`). The operation is a field, not a format string, which is the
difference between a greppable log and a queryable one.
</details>

<details><summary>⑭ — why paging a report costs a whole report</summary>

`pageSlice` (`report_paging.go:39-48`) is generic over an in-memory slice. By the time it
runs, the handler has read every subscription for the app and every snapshot in the window
(`mrr_report_handler.go:91, :97`), summed the KPIs and built the trend. The sequence
diagram states this for the Prev/Next case
(`docs/diagrams/puml/53-report-paging-preview-detail-sequence.puml:74`: "KPIs +
chargesTotal still computed over the FULL set").

The consequence nothing records: tapping Next on page 40 of a whale account's Earnings table
re-reads every transaction in the window, re-sums four earnings buckets, re-sorts every
charge, and discards all but fifty rows. The 200-row clamp bounds the *response*, not the
work. `docs/designs/01-reports-platform.md:54` lists the nearest open question — D3, "No
request timeout / cancellation surfaced … a very wide date range" — with no test behind it
(:70). *Corrected 2026-12-17 (review round 1): an earlier draft cited `:52-53` for D3.
Those two lines are D1 (upstream Partner API errors being invisible to reports) and D2
(unbounded CSV) — and ⑭ in the slab cites `:53` as D2 correctly, so the draft contradicted
itself two sections apart.*
</details>

<details><summary>⑯ — every place two totals describe one table</summary>

Three, and they differ in kind. This enumerates places where one table's magnitude is stated
more than once; it is complete for the 21 report screens as of `45182e1`.

1. **Installs — two independent derivations of one number.** The "Showing the latest N of M"
   label computes `M = report.installs + report.uninstalls` (`installs_screen.dart:609`),
   while the "View all M events" button uses `report.eventsTotal` (:659). They are equal
   today because the handler counts installs and uninstalls in the same loop that appends to
   the list it measures (`installs_report_handler.go:190-216`;
   `EventsTotal = int64(len(allEvents))` at :132) — equal by construction, not by contract.
   The comment above the label is wrong about why: `installs_screen.dart:607-608` says "The
   table is capped server-side". It is not; there is no cap (㉖).
2. **MRR — headline and table measure the same quantity from different sources.** The
   headline `mrrCents` is the latest in-range snapshot's `ActiveMRRCents`
   (`mrr_report_handler.go:159-161`; footnoted on screen as "latest snapshot",
   `mrr_report_screen.dart:216`), while the per-plan table sums `s.MRRCents()` over live
   SAFE subscriptions (:200-240) and `pctOfTotal` is a share of *that* sum (:226-228). The
   plan rows add to 100% of a number the page does not show. This is exactly what ADR-045
   fixed for Active Customers (headline 1016 vs table 926, `DECISIONS.md:977-995`), and
   ADR-045 itself leaves it open for "every snapshot-based report (MRR, Risk)"
   (`DECISIONS.md:994`). A recorded, open divergence — not an unrecorded one.
3. **Net-New — one total, two consumers.** Label and button both read `newStoresTotal`
   (`net_new_subs_screen.dart:458`, :519). Listed because it is the shape the other two
   should have: the handler's pre-paging count is the only authority.

The remaining six paging reports state their table size once, in the "View all" button, so
they cannot disagree with themselves.
</details>

<details><summary>⑱ — the preview → detail pattern, and what a cold deep-link does</summary>

The flow, identical across the eight: the report screen's provider requests `limit=8`; the
handler returns KPIs over the full set, eight rows, and the total; the screen renders an
`LgTable` preview and, only `if total > rows.length`, a "View all N" `TextButton` that
`context.go`s to the detail route. The detail screen is a `StatefulWidget` with
`DataLoadingMixin`, holds `_offset` in its own state, and calls the provider's
`fetch<Thing>Page(limit: 50, offset: _offset)` — which hits the *same* endpoint.

Two consequences of the provider being the shared state:

- The detail screen calls `provider.setSelectedApp(appId)` when it differs
  (`revenue_at_risk_stores_screen.dart:40-42`) but never sets a date range, so a cold
  deep-link to `/reports/churn/stores` runs on `DateRangePreset.defaultPreset` — last 30
  days — with no control and no label saying so.
- Paging state is screen-local, so going back to the report and forward again resets to
  offset 0. There is no URL query parameter for the page.

Error handling is per-screen and distinguishes 503 explicitly
(`revenue_at_risk_stores_screen.dart:64-68`). ADR-042 (`DECISIONS.md:914`) decided
"Frontend intercepts 503 at the **AppShell level** (not per-screen)" and listed "Per-screen
503 handling — required changes to every screen" among the *rejected* alternatives (:917).

**Corrected 2026-12-17 (review round 1) — this is the sentence a reader would have acted on,
so the correction matters more than the rest of this toggle.** An earlier draft said "no
shell-level intercept exists in `frontend-flutter`". It does:
`lib/shell/app_shell.dart:79-85` swaps the whole navigation shell's content for
`LgServiceUnavailable` while keeping the chrome, and
`lib/widgets/lg_service_unavailable.dart:5` names its trigger ("Shown when the backend
returns 503 (e.g. database down)"). ADR-042's chosen design was built.

The true finding is narrower and more interesting: **both designs were built, and neither
covers the other's path.** The shell override reads
`OrganizationProvider.isServiceUnavailable` — the org/app bootstrap — and its retry calls
`orgProvider.loadOrganizations()` (`app_shell.dart:81-84`). A 503 from a *report* endpoint
sets `isServiceUnavailable` on that report's own provider and never reaches the shell's, so
the shell cannot fire for it. That is why the rejected per-screen design exists anyway, in
26 providers and 28 report screens (`grep -rln "statusCode == 503" lib/`) — not because
anyone ignored the ADR, but because the ADR's mechanism is scoped to one call. Beneath both
sits `lib/core/network/api_client.dart:139-142`, which collapses 500/502/503 into a single
user-facing string, so any provider that does *not* test `statusCode == 503` cannot tell an
outage from a bug. The legacy Bloc app has the same per-repository shape
(`frontend/app/lib/data/repositories/api_dashboard_repository.dart:82`).

[`degradation-policy.md`](degradation-policy.md) found the complementary half: that same
shell override is driven by one boot-time call and cannot fire for a **missing dependency**
either, because a nil handler removes the route and yields 404, not 503. So the app's one
global 503 surface answers for exactly one failure mode of exactly one request.
</details>

<details><summary>㉒ — the segment filter, and why a dead parameter is worse than a missing one</summary>

`parseSegment` returns `""` for `""`, `"all"`, anything without the `plan:` prefix, and
`"plan:"` itself; `filterByPlan` is then skipped (`revenue_at_risk_handler.go:131`). For
`plan:Starter` it filters on `s.PlanName == "Starter"` against a field the ledger rebuild
hardcodes to `""` for every subscription (plan-and-price ②). So:

- `segment=all`, `segment=`, `segment=anything` → unfiltered;
- `segment=plan:` → unfiltered;
- `segment=plan:<anything else>` → empty table, 200 OK — and `buildReport` runs at :136,
  *after* the filter, over the filtered set, while the trend at :143 comes from unfiltered
  snapshots. So a filtered request returns zero rows beside a trend line for the whole app.

The last case is the harmful one: a caller who reads
`docs/designs/01-reports-platform.md:31` and segments a report gets a plausible-looking
response. The parameter would be safer absent, or rejected with 400.
</details>

<details><summary>Where the reasons were looked for</summary>

Searched before writing any "reason unrecorded" above: `DECISIONS.md` (ADR-040 to ADR-049
read in full; ADR-042 and ADR-045 quoted), `IMPLEMENTATION_LOG.md` (the pagination entry at
:146 and :188-204 is its only paging rationale), `future.md` (:27 CSV cancel-token, :92
PDF/CSV exports, :148-149 the plan dimension), `verification.md`, `PROD_TEST_TRACKER.md`,
`prompts.md`, `docs/REPORTS.md` (all 228 lines), `docs/prds/01-reports-platform.md`,
`docs/designs/01-reports-platform.md` and its sequence diagram,
`docs/diagrams/puml/53-report-paging-preview-detail-sequence.puml`, the 40 files in
`docs/developer/` — which contain **no** reports chapter at all; the numbering runs 00-35
and the reports layer's 21 handlers and 30 screens appear in none of them — plus handler and
widget comments, and `git log -S` on `maxReportPageLimit`, `kEarningsChargesPreview`,
`class LgPaginatedTable`, `file_download_stub` and `parseSegment`.

**Found, with a real reason:** the 200-row clamp (`report_paging.go:8-9`); the 503 model
(ADR-042); 404-not-403 (`app_lookup.go:87-88`); list-screen `page/pageSize`
(`IMPLEMENTATION_LOG.md:146` — the Whale hang); the preview→detail pattern (commit 93bc708,
"all 8 large report tables", plus diagram 53); authenticated CSV bytes
(`revenue_at_risk_service.dart:158-161`, and commit 029c218's "authenticated CSV"); the
no-browser CSV stub (`file_download_stub.dart:3-5`); the `/reports/cohorts` alias
(`router.go:386-388`); Payout History's emptiness on live data (`REPORTS.md:218`); the
dropped Shopify-plan cut in Customer Insights (`future.md:149`).

**Not found anywhere:** why the preview is 8 and the page is 50; why both are declared eight
times instead of once; why 18 identical 503 writers instead of the shared one that already
existed; why the pre-paging total has five different JSON names; why reports chose
`limit/offset` when `page/pageSize` already existed; why `?segment=` was built on one
handler and never on a client; why the catalog is a hardcoded const rather than derived from
the routes.

**Found and WRONG** — stronger findings than silence, so they live in the chain rather than
here: `reports_screen.dart:9-10`; `trend_interval.go:18-19`; `installs_screen.dart:607-608`;
`REPORTS.md:219` and `:220` ("capped 50"); `REPORTS.md:26` (segment filters, a "Custom
report" CTA and unconditional CSV on every card — the landing page has no filter and no
CTA); `designs/01-reports-platform.md:31` (`?segment=` as uniform) and `:90` (`log.Printf`).

**Recorded and TRUE, against this document's first draft:** ADR-042's shell-level 503
intercept, which was built (`app_shell.dart:79-85`) — what is wrong is only its claim to be
instead-of rather than alongside the per-screen handling it rejected (⑱ toggle).
</details>

## The reusable core = 7 pieces

Strip the Shopify and LedgerGuard names out and this is the shape any read-only analytics
surface arrives at:

1. **One endpoint per report, each a pure function of repository reads.** No report engine,
   no registry: the cost is a duplicated prologue, the benefit is that any report can be
   deleted or rewritten without touching another. `designs/01-reports-platform.md:36`
   records the generic-engine alternative as never considered, and names the trigger for
   revisiting it (skeleton drift as the count grows).
2. **A fixed statement order that makes paging safe:** aggregate over everything → record the
   full count → branch to the file format → slice the rows. Breaking the order silently
   changes a headline.
3. **A pre-paging total carried beside the partial rows.** Without it a client cannot tell
   "that is all of them" from "there are more", and cannot draw a pager at all.
4. **Preview on the overview, full table on its own screen.** Two requests to one endpoint
   differing only in `limit`, so the overview stays one round trip and the detail screen
   needs no new backend.
5. **A catalog that is a list of names, not a query.** Cheap, instantly renderable, and
   structurally unable to know whether what it advertises works. Whatever gates the cards —
   here, route presence — becomes the product's definition of "available", so choose that
   gate knowingly.
6. **Export as a second response format on the same URL**, authenticated like any other
   request, with the download mechanism abstracted per platform — and an honest story for
   platforms that have none.
7. **One date-range vocabulary shared by both sides**, with the client's presets defined to
   match the server's defaults arithmetically. The moment a screen offers a control its
   handler ignores, the control is a lie that nothing can detect.

## What this does not include

- **The risk, MRR and churn numbers themselves.** How a subscription becomes SAFE or CHURNED
  is [`risk-and-cancel-trap.md`](risk-and-cancel-trap.md); how a snapshot row is produced is
  [`ledger-rebuild.md`](ledger-rebuild.md).
- **Why a figure is stale, and the triggers that refetch it** —
  [`freshness-and-refresh.md`](freshness-and-refresh.md). This chain assumes the rows exist.
- **What "plan" means** — [`plan-and-price.md`](plan-and-price.md). ㉒ and ㉓ use only its
  conclusions.
- **Demo mode.** Every report provider has a demo branch; 20 of the 21 build their fixture
  in a private `_mockReport()`, and Cohorts instead reads the shared
  `lib/mock_data/mock_analytics.dart` (`cohorts_provider.dart:40` —
  `_cohorts = value ? mockCohorts : const []`). Which mock data can reach a live user is
  [`demo-mode.md`](demo-mode.md). *Corrected 2026-12-17 (review round 1): an earlier draft
  said all 21 have a `_mockReport()`.*
- **The nil-handler route guards** of ④ — [`degradation-policy.md`](degradation-policy.md).
- **Earnings status, fee verification and the Guard reports' arithmetic** — that is
  `earnings-and-fees.md`'s subject; ㉔ uses only the fact that PAID_OUT is never written.
- **The dashboard, analytics tab and store-health screens**, which read the same repositories
  through different handlers and share none of ⑥-⑯.
- **`/api/v1/export`** (`export_handler.go`) — a separate CSV path for raw transactions with
  its own design (`docs/designs/17-export.md`), not part of the report contract.
- **The AI chat's GraphQL resolvers**, which answer report-shaped questions over the same
  repositories with no paging, no CSV and no date-range defaults.
- **Anything measured in production.** No per-report latency or volume metric exists
  (`designs/01-reports-platform.md:90`); the costs described in ⑭ are read from the code, not
  measured.
