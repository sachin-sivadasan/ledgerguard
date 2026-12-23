# Free to paid

Verified against ledgerguard@1a50d01, 2026-12-21.
Re-verified against ledgerguard@de15eef, 2026-12-24 — eleven of this chain's findings have
since been fixed; see the note below. **The chain's conclusion is unchanged, and sharper.**

> **Findings closed since, 2026-12-24.** This chain carried more live findings than any other
> and they were fixed as one cluster (PRs #152, #153). Each ⚠ below keeps its text — the
> reasoning is why the fix exists — and the step now says what the code does today.
>
> | Was | Now |
> |---|---|
> | **F107** ⑤ — webhook refusal returned `ErrMemberLimitReached` | distinct `ErrWebhooksNotInPlan` (`org_service.go:383`) |
> | **F101** ⑦ — the PRO "All apps" gate was client-side only | server-side tier check on `/metrics/aggregate`, **failing closed** when no org is in context (`handler/metrics.go:441-443`) |
> | **F103** ⑧ — a shipped endpoint permanently serving an empty table | the route stays and answers **501** (`handler/insight.go:68-77`); the feature is planned, so it says "not built" rather than "nothing to report" |
> | **F104** ⑨ — `CanUseSSO` with no feature behind it | kept deliberately, with a test pinning it PRO-only, so whoever ships SSO inherits a decided gate (`organization.go:53-64`) |
> | **F105/F106** — a recovered payment stayed HALTED, a completed one stayed entitled | both transitions handled |
> | **F108** — refunds and chargebacks neither responded to nor recorded | the **silence** is fixed: event type is decided before unmarshalling, so a payment-level payload no longer masquerades as "subscription not found" (`billing_service.go:228-245`). **Recording them is still not built** — no column, no table, no field — and is in `future.md` |
> | **F109** — three billing ADRs read "Accepted" while substantially false | corrected |
> | **F110** — both clients defaulted a missing `plan_tier` to STARTER | fixed in the **live** app only (`organization_model.dart:1-5`, used at `:30`). The stale Bloc app still has it (`frontend/app/lib/data/repositories/api_user_profile_repository.dart:59`), deferred in `future.md` |
> | **F102** — the Razorpay webhook verified against an empty secret | fixed |
> | **F73** ⑥ — two partner accounts resolvable to one org | fixed; see `identity-and-keys.md` |
>
> **The gate count moved; the conclusion did not.** The centrepiece says seven gates. There
> are **eight** now — F101's fix added a server-side one at `handler/metrics.go:442`. Re-derive
> rather than edit that enumeration when you next touch it; a count in a heading is the
> statement that decays first.
>
> Of the places a tier decides anything, paying still moves **one**, and that one is `AIInsightService` — which now answers 501 rather than
> serving an empty table. A buyer's question — *what do I get for the money* — has the same
> answer it had, now visibly so. Review sharpened it further: `organizations.plan_tier` has no
> runtime writer at all (billing writes only `updateUserPlanTier`), and `NewAIInsightService`
> is constructed only in its own test file — so the one gate a payment moves is **one on
> paper and zero reachable**.

**This chain explains what a plan tier is, every gate it actually controls, what the product
does at each point in the Razorpay billing lifecycle, and what a customer who stops paying
loses.** If you read one section, read *"What paying buys, gate by gate"*: it is the complete
enumeration, with the method that produced it, and the short answer is that of the seven
places a tier decides anything, paying can move **one** — and not the one a buyer would
notice.

What the words "plan" and "price" denote — five different referents, of which this document
uses one — is [`plan-and-price.md`](plan-and-price.md) ①–⑳. That document's ㉑, ㉒ and ㉓
already derive *where the tier is written and why STARTER cannot be stored at all*; ①–③ below
cite them and do not re-derive them. This chain starts where that one stops: at what the tier
is **read** for. Who may see a given app at all is
[`auth-and-tenancy.md`](auth-and-tenancy.md) ⑨–⑪ — a tier never decides that.

```
① WANT: a developer who pays LedgerSpear gets more than one who does not
        └─ need: one entitlement value that also covers "has not paid", so a gate can be
                 written as a comparison against a single field
           ⟹ ADD: valueobject.PlanTier — FREE, STARTER, PRO
                  internal/domain/valueobject/plan_tier.go:5-9
                  derived from the purchased BillingPlan by MapToPlanTier
                  internal/domain/entity/billing_subscription.go:88-97
                  derived as plan-and-price ㉒; not re-derived here
                  ⚠ PlanTier has only IsValid (:15-21), which nothing non-test calls, and
                    no ParseX constructor. A tier string is converted with a bare cast at
                    both scan sites (user_repository.go:52, :86; org_repository.go:198), so
                    an unexpected column value becomes a PlanTier that matches no case and
                    every switch below silently takes its default branch.
                  ⚠ Corrected 2026-12-21: an earlier draft said "unlike every sibling value
                    object in the package". False, and it was an unenumerated comparison.
                    Of the 15 non-test files in valueobject/, 8 define a ParseX and 7 do
                    not — billing_interval, charge_type, integration_type,
                    invitation_status, role, time_range and this one. The uncalled IsValid
                    and the bare casts are the real defect; the comparison was decoration.

② WANT: the entitlement survives a restart
        └─ need: a column on the row the authenticated caller resolves to
           ⟹ ADD: users.plan_tier, CHECK (plan_tier IN ('FREE', 'PRO'))
                  backend/migrations/000001_create_users_table.up.sql:19
                  written only by BillingService (billing_service.go:289-299)
                  ⚠ Two of the three tiers are legal here. plan-and-price ㉓ derives the
                    consequence in full and it is recorded as finding F47: a paid STARTER
                    activation issues UPDATE users SET plan_tier = 'STARTER', Postgres
                    rejects it, and billing_service.go:296-298 logs the error to a webhook
                    handler that answers 200 regardless. Not re-derived here.

③ WANT: a team shares one subscription, not one person's login
        └─ need: the entitlement hangs off the data-owning entity, because ADR-034 made the
                 organization own partner accounts, billing and members
           ⟹ ADD: organizations.plan_tier, CHECK (plan_tier IN ('FREE','STARTER','PRO'))
                  backend/migrations/000036_create_organizations_tables.up.sql:9-10
                  ADR-034 at DECISIONS.md:747-767 ("Plan tier moves from users to
                  organizations table (after backfill)")
                  ⚠ The move was made in the schema and never in the code. Both columns
                    still exist, both are still read, and the gates at ④-⑥ read THIS one
                    while ② is the only one billing writes. Recorded as finding F29 and
                    derived as plan-and-price ㉒; every step from ④ on inherits it.
                  ⚠ NewOrganization hardcodes FREE (entity/organization.go:32) and no
                    runtime path assigns anything else — the sole producer of a non-FREE
                    org is migration 000037's backfill, which copied the user's tier
                    (000037_backfill_organizations.up.sql:12-17). The later orphan
                    backfill hardcodes 'FREE' (000042_backfill_default_orgs.up.sql:21 — the
                    literal; :14 is the INSERT's column list).

④ WANT: a developer invites a co-founder and a bookkeeper onto the account
        └─ need: a seat count the plan sets, checked before an invitation is created rather
                 than when it is accepted, or a plan's worth of pending invites bypasses it
           ⟹ ADD: Organization.MaxMembers() — FREE 1, STARTER 3, PRO 10 — enforced in
                  InviteMember, with pending invitations counted toward the limit
                  internal/domain/entity/organization.go:40-51
                  internal/application/service/org_service.go:145 (count+len(pending) >= max)
                  ⚠ This is the gate a real user hits first, and ③ pins it at 1 for every
                    org created after migration 000042. A FREE org's owner is already its
                    one member, so 1 >= 1 and the invite is refused — no LedgerSpear
                    customer created since the backfill can add a teammate at all, and
                    paying does not change that.
                  ⚠ FindPendingByOrgID is not filtered on expiry (org_service.go:139-142),
                    so an expired invitation still occupies a seat until something marks it
                    — and the only thing that does is an accept attempt (:202-205).

⑤ WANT: a developer's own systems are told when something changes, without polling
        └─ need: the plan decides whether an org-level webhook may be configured at all,
                 since the secret is minted at configure time
           ⟹ ADD: Organization.CanUseWebhooks() — STARTER and PRO — enforced in
                  ConfigureWebhook
                  internal/domain/entity/organization.go:58-61
                  internal/application/service/org_service.go:378-380
                  ⚠ FINDING (F107): the refusal returns ErrMemberLimitReached, with the
                    comment "Plan doesn't support webhooks" beside it (:379). A caller therefore cannot
                    distinguish "your team is full" from "your plan has no webhooks"; the
                    two conditions share one error value and one HTTP mapping.

⑥ WANT: a developer with a portfolio of apps tracks all of them
        └─ need: the limit is enforced where an app is attached to the account, because
                 attaching is the irreversible step that starts syncing money
           ⟹ ADD: Organization.MaxApps() — 1 for FREE and STARTER, 0 meaning unlimited for
                  PRO — enforced in SelectApp
                  internal/domain/entity/organization.go:63-73
                  internal/interfaces/http/handler/app.go:160-174
                  ⚠ Guarded by an if org != nil (:161). OrgContextMW is mounted only when
                    configured (router.go:215-217) — degradation-policy ⑨ covers the
                    pattern — so in a deployment without it the limit is not enforced
                    leniently, it is not enforced at all.
                  ⚠ The count is FindByPartnerAccountID (:164), per partner account, while
                    the limit is per organization. An org holding two partner accounts gets
                    MaxApps apps on each; identity-and-keys ② shows two such accounts are
                    already resolvable to one org (finding F73).

⑦ WANT: a PRO developer sees portfolio KPIs across apps instead of one app at a time
        └─ need: the "All apps" selection exists only where the plan allows it
           ⟹ ADD: OrganizationProvider.canViewAllApps = isPro, consumed by the Dashboard
                  and Analytics app-filter chips
                  frontend-flutter/lib/providers/organization_provider.dart:62-64
                  frontend-flutter/lib/screens/dashboard/dashboard_screen.dart:109-135
                  frontend-flutter/lib/screens/analytics/analytics_screen.dart:86-111
                  specified as ADR-037 point 5 (DECISIONS.md:811-828)
                  ⚠ FINDING (F101): this gate is client-side only. The endpoint it hides,
                    GET /api/v1/metrics/aggregate, authenticates and resolves a partner
                    account and then returns every app's metrics with no tier check at all
                    (handler/metrics.go:375-394, routed at router.go:203-208). Any
                    authenticated FREE caller gets the PRO view by calling it directly.
                  ⚠ The tier it reads comes from GET /api/v1/orgs/{id}, whose plan_tier is
                    ③'s org column (handler/org_handler.go:483,
                    services/organization_service.dart:41) — the same field ④, ⑤, ⑥ and ⑥′
                    read. ⑧ is the one gate that reads ②'s user column instead, and that
                    split is the whole of F29.
                  ⚠ Corrected 2026-12-21: an earlier draft called this "the only gate in
                    the chain that reads the same field the backend gates read", which is
                    false — four of them read it.

⑧ WANT: a PRO developer gets the AI-written daily summary of their numbers
        └─ need: the tier is checked before the paid model is called, not after
           ⟹ ADD: AIInsightService.GenerateInsight refuses a non-PRO user with
                  ErrProTierRequired
                  internal/application/service/ai_insight_service.go:57-59, error at :15-16
                  ⚠ This is the ONLY gate in the product that reads ②'s user tier — the one
                    field billing writes — which is why F29 reports a PRO purchase as
                    moving exactly one gate.
                  ⚠ FINDING (F103): it cannot run. NewAIInsightService has zero non-test
                    callers tree-wide (ai_insight_service.go:30; the five call sites are all
                    in ai_insight_service_test.go), so nothing in main.go constructs the
                    service and no route reaches GenerateInsight. The one gate a payment
                    can move is attached to a service that is never built.
                  ⚠ FINDING (F103, the sharper half): the READ side of the same feature IS
                    live. InsightHandler is constructed at cmd/server/main.go:669-672 and
                    routed as GET /apps/{appID}/insights/daily (router.go:401-403); it
                    serves the daily_insight table via FindLatestByAppID (handler/
                    insight.go:48). The only writer of that table anywhere is the
                    never-constructed service (ai_insight_service.go:73 → persistence/
                    daily_insight_repository.go:25-27). So this is not a dormant feature:
                    it is a shipped endpoint permanently serving an empty table.

⑨ WANT: an enterprise buyer signs in through their own identity provider
        └─ need: an entitlement predicate the sign-in path can consult, since SSO is sold
                 as a PRO feature and not as a per-org setting
           ⟹ ADD: Organization.CanUseSSO() — PRO only
                  internal/domain/entity/organization.go:54-56
                  ADR-034 point 9 at DECISIONS.md:760
                  ⚠ FINDING (F104): the predicate is built and nothing consults it — zero
                    non-test call sites (method stated in the centrepiece). The sign-in
                    path the need names does NOT exist: the columns the predicate would
                    guard, organizations.sso_provider and sso_config, are carried through
                    the repository (persistence/org_repository.go:115, :139, :185-186,
                    :199-200) and set by nothing — no handler, no service, no request body.
                  ⚠ So this is a gate with no feature behind it rather than a feature
                    without a gate — the safer of the two, and still means the PRO-only
                    SSO of ADR-034 point 9 is unshipped.
                  ⚠ Corrected 2026-12-21: an earlier draft marked this ADD "(NOT BUILT)"
                    while citing a real predicate at organization.go:54-56, and wrote a
                    NEED naming two things. The predicate is built; only the path that
                    would call it is missing, and that belongs in a hazard, not in the
                    ADD's marker.

⑩ WANT: a developer can actually hand over money
        └─ need: a payment page LedgerSpear does not host, because collecting a card would
                 put the product in PCI scope
           ⟹ ADD: POST /api/v1/billing/checkout — creates a Razorpay customer and
                  subscription and returns Razorpay's hosted short_url
                  internal/application/service/billing_service.go:72-141
                  internal/interfaces/http/handler/billing.go:28-58
                  routed at internal/interfaces/http/router/router.go:426-430
                  ⚠ CHOICE, not forced: Stripe Checkout, which ADR-017 chose and which is
                    still marked Accepted (DECISIONS.md:359-389). The real reason is
                    recorded and is a good one — "Stripe India is invite-only and we don't
                    have access yet" (ADR-020, DECISIONS.md:444). ADR-017 was never marked
                    superseded, so the repository still carries two live billing ADRs
                    naming two providers.
                  ⚠ FINDING (F106): TotalCount is hardcoded 120, commented "10 years of
                    monthly billing" (:110). Razorpay ends a subscription after its total
                    count, and the terminal event that follows is not one of ⑭-⑱'s five —
                    so it will eventually arrive for any subscription that runs its course,
                    and be dropped.

⑪ WANT: the entitlement follows the payment even if the buyer closes the tab
        └─ need: the server learns the outcome from the payment provider, not from the
                 browser that was redirected
           ⟹ ADD: POST /webhooks/razorpay, mounted outside the authenticated router
                  internal/interfaces/http/router/router.go:122-124
                  internal/interfaces/http/handler/billing.go:80-96
                  ⚠ It answers 200 on every path, including a body it could not read
                    (:84) and a processing error (:90-92). ADR-020 point 4 records the
                    reason: "prevents Razorpay retry storms" (DECISIONS.md:451). The cost
                    is that Razorpay's retry mechanism is given up for every failure mode,
                    including the transient ones it exists for.

⑫ WANT: a stranger cannot grant themselves PRO by posting to that endpoint
        └─ need: the delivery proves it came from Razorpay, since the endpoint is
                 unauthenticated by construction (⑪)
           ⟹ ADD: HMAC-SHA256 over the raw body, compared with hmac.Equal, before anything
                  is parsed
                  internal/application/service/billing_service.go:181-183
                  internal/infrastructure/external/razorpay_client.go:156-162
                  ⚠ FINDING (F102): the secret is not required to exist. The webhook
                    secret is not among the conditions that mount the handler — those are
                    RAZORPAY_KEY_ID plus two repository nil-guards
                    (cmd/server/main.go:678; degradation-policy ⑨ has the fuller form) —
                    and the secret is a separate variable read at :684 that
                    deploy/.env.example:61 ships empty and
                    deploy/cohost/docker-compose.cohost.yml:80 passes through unvalidated.
                    With it empty the check is an HMAC under a known, empty key that any
                    caller can compute, and the subscription id a forgery needs is handed
                    to the buyer by ⑩'s own response (billing.go:56-57). Nothing downstream
                    stops it: no middleware, no signature-presence check, no replay guard,
                    and ⑪ answers 200 on every path.
                  ⚠ WHAT THE FORGERY GRANTS, which is the point this chain exists to make:
                    a forged subscription.activated writes PRO to ②, and by the centrepiece
                    ② is read by exactly one gate — ⑧ — which never executes (F103). So
                    today it buys an ACTIVE row, a /billing/status that says PRO and a
                    /api/v1/me that says PRO, and NO enforceable capability. The severity
                    is latent, not live: it becomes real privilege escalation on the day
                    the user tier is wired to a gate that runs. docs/designs/16-billing.md:5
                    names the risk ("a forged webhook could grant a free upgrade") and
                    overstates today's product while understating tomorrow's.

⑬ WANT: an event is applied to the subscription it is about and to no other
        └─ need: the local row is found by the provider's own subscription id, the one
                 identifier both sides agree on
           ⟹ ADD: FindByRazorpaySubscriptionID on the UNIQUE razorpay_subscription_id
                  column, before the event switch
                  internal/application/service/billing_service.go:197-204
                  backend/migrations/000030_create_billing_subscriptions_table.up.sql:4
                  ⚠ FINDING (F108): the subscription entity is unmarshalled before the
                    switch (:191-195).
                    A payload with no subscription key does not fail — the field is left
                    zero — so the id is "", the lookup misses, and the handler exits at
                    "Billing subscription not found" (:200-204). Every payment-level and
                    refund-level event therefore stops HERE, not at the switch's
                    "Unhandled billing webhook event type" branch (:217-219), which is
                    reachable only by a subscription.* event carrying a known id.

⑭ WANT: a developer who has just paid is on the plan they bought
        └─ need: the first successful charge both opens the local subscription and moves
                 the entitlement, in that order, so a failed write leaves no entitlement
                 without a paid row
           ⟹ ADD: handleActivated — Activate(periodStart, periodEnd), persist, then
                  updateUserPlanTier(MapToPlanTier())
                  internal/application/service/billing_service.go:224-241
                  entity/billing_subscription.go:56-61, the tier write at :289-299
                  ⚠ The order is also the failure order: an Update error returns before the
                    tier is touched (:228-231), so a storage failure leaves the customer
                    paid and un-upgraded with only a log line.
                  ⚠ extractPeriod leaves a zero time.Time when Razorpay omits
                    current_start / current_end (:312-321), and nothing rejects it — a
                    period of 0001-01-01 is stored as if it were a period.

⑮ WANT: the dates on the billing screen stay current as the months renew
        └─ need: each successful recurring charge refreshes the stored period
           ⟹ ADD: handleCharged — UpdatePeriod only
                  internal/application/service/billing_service.go:243-250
                  entity/billing_subscription.go:81-86
                  ⚠ FINDING (F105): it does NOT touch the status or the tier. A
                    subscription that reached
                    HALTED (⑰) and then charged successfully keeps status HALTED and gets a
                    fresh period; the only automatic route back to ACTIVE is
                    subscription.activated, which Razorpay sends at the start, not at each
                    recovery. Nothing in the repository sets ACTIVE except ⑭.

⑯ WANT: an operator can tell a payment is in trouble before it is lost
        └─ need: the provider's intermediate state is recorded, not collapsed into
                 success or failure
           ⟹ ADD: handlePending — MarkPending, persisted
                  internal/application/service/billing_service.go:252-257
                  entity/billing_subscription.go:75-79
                  ⚠ Recorded and nothing more: no tier change, no tracker event, no
                    notification. Compare ⑰, which at least emits an analytics event.

⑰ WANT: a developer whose card has failed keeps working while they fix it
        └─ need: a payment failure changes the billing record without changing access,
                 since Razorpay has already exhausted its own retries by this point
           ⟹ ADD: handleHalted — Halt, persist, emit billing_payment_failed to the tracker
                  internal/application/service/billing_service.go:259-270
                  entity/billing_subscription.go:69-73
                  tracker wired at cmd/server/main.go:688
                  ⚠ The want is satisfied by accident, not by design: nothing downgrades on
                    failure because nothing downgrades at all except ⑱. ADR-019 point 2
                    specifies the opposite — "daily cron detects past_due > 7 days, cancels
                    subscription, sets plan_tier = EXPIRED" (DECISIONS.md:427) — and there
                    is no such cron, no past-due query and no EXPIRED tier (①).
                  ⚠ The tracker is Mixpanel, i.e. the operator (domain/service EventTracker).
                    The customer is told nothing: grep for billing in the notification
                    service returns no hits, so no email and no push accompanies a halt.
                  ⚠ FINDING (F105, second half): GetBillingStatus reads WHERE status = 'ACTIVE'
                    (persistence/billing_subscription_repository.go:122-132) and returns
                    plan FREE / status NONE when it finds nothing (billing_service.go:144-152).
                    So a HALTED payer's own billing screen reports them as free, with no
                    short_url and no indication that a payment failed.

⑱ WANT: a developer who cancels stops being charged and stops being entitled
        └─ need: the entitlement is revoked on the same event that ends the agreement,
                 because nothing else runs on a schedule to notice
           ⟹ ADD: handleCancelled — Cancel, persist, then
                  updateUserPlanTier(PlanTierFree)
                  internal/application/service/billing_service.go:272-287
                  entity/billing_subscription.go:63-67
                  ⚠ Immediate, with no grace period to the end of the paid period. Recorded
                    as a deliberate, contestable choice: docs/designs/16-billing.md:36 and
                    :53 (D3), docs/prds/16-billing.md:47 and :71.
                  ⚠ There is no cancel endpoint and no plan-change endpoint — the router
                    mounts exactly checkout and status (router.go:427-430), and
                    RazorpayClient.CancelSubscription has zero non-test callers
                    (razorpay_client.go:137). A customer cancels at Razorpay, or asks.
                    Recorded as a gap: docs/prds/16-billing.md:63, :73.

⑲ WANT: a developer who lapses keeps the dashboard they already paid for, read-only
        └─ need: a state between entitled and locked out, and something that enforces it
           ⟹ ADD (NOT BUILT, and nothing stands in for it): no read-only mode, no EXPIRED
                  tier, no grace period — specified in full by ADR-018
                  (DECISIONS.md:401: "plan_tier = EXPIRED, read-only mode (view last-synced
                  dashboard, no sync/chat/export)") and ADR-019 (:427-428), both still
                  Accepted
                  ⚠ What lapsing actually does: ⑱ writes FREE to ②, which only ⑧ reads, and
                    ⑧ cannot run. Method for "nothing else": grep PlanTier and
                    BillingSubscription across internal/infrastructure/queue,
                    internal/interfaces/http/middleware, internal/revenue_api and
                    internal/chat returns ONE non-test line — middleware/auth.go:106,
                    which puts plan_tier in a log field. Sync, chat, API keys, exports and
                    every report stay exactly as they were.
                  ⚠ ADR-018 also promises AI Chat, API Keys, Slack and data export as
                    PRO-only (DECISIONS.md:402-404). /chat and /api-keys take AuthMW alone
                    (router.go:505-523); the export handler is not plan-aware either.
                  ⚠ EXPIRED is not the only phantom tier. ENTERPRISE is specified by
                    ADR-017 (DECISIONS.md:364, as one of the three plans the billing system
                    exists for) and by ADR-018 (:404, "+ custom risk rules, priority
                    support, SLA"), and is absent from the enum (①) and from both CHECK
                    constraints (② ③). So the enum is missing two of the five tiers the
                    accepted ADRs name, at both ends of the range.

⑳ WANT: a developer upgrades from inside the product they are using
        └─ need: a screen in the app that is actually deployed, calling ⑩
           ⟹ ADD (NOT BUILT in the live app): the billing UI exists only in the retired
                  Bloc app — BillingPage routed at /settings/billing
                  frontend/app/lib/presentation/router/app_router.dart:186-190
                  frontend/app/lib/presentation/pages/billing_page.dart (399 lines; opens
                  short_url via launchUrl at :382)
                  frontend/app/lib/data/repositories/api_billing_repository.dart:14, :33
                  ⚠ Verified independently, not taken from the brief: the live Provider app
                    has no billing screen, no billing service and no call to either billing
                    endpoint — grep for "billing" across frontend-flutter/lib matches only
                    Shopify-side billing_attempt/billing_failure strings and mock data.
                  ⚠ FINDING (F110): the one warning string in the live app that names a
                    plan defaults a missing tier to "STARTER", not FREE —
                    currentOrg?.planTier ?? "STARTER"
                    (frontend-flutter/lib/screens/settings/connect_shopify_screen.dart:484).
                    The same default is in the retired Bloc app's profile fetch
                    (frontend/app/lib/data/repositories/api_user_profile_repository.dart:59).
                    Both tell a user on no plan that they are on the paid one.
                  ⚠ Its one trace of the upgrade path is dead: an "Upgrade to PRO"
                    OutlinedButton
                    whose onPressed body is the comment
                    "// TODO: navigate to upgrade/billing screen"
                    (frontend-flutter/lib/screens/settings/connect_shopify_screen.dart:
                    519-526), shown precisely when ⑥'s limit has bitten.
                  ⚠ Recorded as D1 in docs/designs/16-billing.md:51 and as acceptance
                    criterion 1 in docs/prds/16-billing.md:56 ("today: impossible — no
                    UI"). future.md:136 claims the opposite, listing "Razorpay Subscriptions
                    integration — backend (8 commits) + Flutter UI" as shipped.

㉑ WANT: an operator can see who is paying, since no customer can see it themselves (⑳)
        └─ need: a read of the billing table that is not scoped to one caller
           ⟹ ADD: GET /api/v1/admin/billing
                  internal/interfaces/http/router/router.go:534
                  internal/interfaces/http/handler/admin.go:96-108
                  internal/infrastructure/persistence/admin_repository.go:28, :56 (the user
                  listing, which emits COALESCE(u.plan_tier, 'FREE'))
                  ⚠ Behind the platform-operator gate rebuilt by ADR-053 (auth-and-tenancy
                    ⑮; finding F1), so it is the one surface where a tier is both visible
                    and trustworthy — it shows ②, the field billing writes.
                  ⚠ Corrected 2026-12-21: an earlier draft cited auth-and-tenancy ⑬, which
                    is RequireOrgRole; ⑮ is the platform-operator gate.

CONSUMER: three server-side gates (④ members, ⑤ org webhooks, ⑥ app count) read ③'s
organization tier, which no runtime path raises above FREE; one server-side gate (⑧ AI
insights) reads ②'s user tier, which billing does write and whose service is never
constructed; three client-side decisions and one label in the live Flutter app (⑦ and
⑥'s mirror) read ③ through GET /api/v1/orgs/{id}; and the money path ⑩-⑱ terminates in a
column that, today, nothing enforceable reads.
```

## What paying buys, gate by gate

**Method, so the table can be re-derived.** Three greps over the tree at `1a50d01`, each read
in full:

1. `grep -rn 'PlanTier' backend --include='*.go' | grep -v '_test.go'` → **44 lines in 14
   files**, classified by hand and summing to 44: the value object and its mapper (12 —
   `plan_tier.go` 7, `billing_subscription.go` 5); the two entity fields and their FREE
   initialisers (4 — `organization.go:17`, `:32`, `user.go:15`, `:37`); the four predicate
   definitions on `Organization` (9); the write path in `BillingService` (4 — `:240`,
   `:286`, `:289`, `:295`); repository binds and scan-backs (8 — `user_repository.go` 4,
   `org_repository.go` 4); the admin DTO and its scan (2); display and log emission (4 —
   `me.go`, `org_handler.go`, `app.go`, `auth.go`); and the one direct comparison (1).
2. `grep -rnE '\.(MaxMembers|MaxApps|CanUseSSO|CanUseWebhooks)\(\)' backend --include='*.go' | grep -v '_test.go'`
   → **3 lines** (`org_service.go:145`, `org_service.go:378`, `app.go:162`). `CanUseSSO` has
   none.
3. `grep -rnE 'planTier|isPro|maxApps|maxMembers|canViewAllApps|hasUnlimitedApps' frontend-flutter/lib --include='*.dart'`
   → **31 lines in 6 files**: **19** across the four screens listed below
   (`connect_shopify_screen` 8, `dashboard_screen` 5, `analytics_screen` 5, `team_screen` 1)
   plus **12** in the two files that define the getters (`organization_model.dart` 9,
   `organization_provider.dart` 3). *Corrected 2026-12-21: an earlier draft wrote 20 and 11.
   Both subtotals were off by one in opposite directions, which is exactly why the correct
   total of 31 did not expose them — and it was a count inside a hazard, the category this
   project has now got wrong five times.*

A *gate* below means a site where a tier value decides whether an action is permitted or a
surface is shown. A site that only prints a tier is listed separately and is not a gate.
**This is the complete set at `1a50d01`; re-run the three greps above to confirm it.**

| # | Gate | Reads | What it decides | Does paying move it? |
|---|---|---|---|---|
| ④ | `MaxMembers` — `org_service.go:145` | org tier | whether an invitation may be created | **No.** ③ pins every post-000042 org at FREE = 1 seat |
| ⑤ | `CanUseWebhooks` — `org_service.go:378` | org tier | whether an org webhook may be configured | **No.** same reason |
| ⑥ | `MaxApps` — `app.go:162` | org tier | whether another app may be attached | **No.** same reason; also skipped entirely when `org == nil` |
| ⑦ | `canViewAllApps` — `dashboard_screen.dart:109`, `analytics_screen.dart:86` | org tier, client-side | whether the "All apps" chip is offered | **No.** same reason — and the endpoint behind it is ungated (F101) |
| ⑥′ | `maxApps` — `connect_shopify_screen.dart:125-127`, `:467-469` | org tier, client-side | which app checkboxes are selectable | **No.** same reason |
| ⑧ | `user.PlanTier != PlanTierPro` — `ai_insight_service.go:57` | **user** tier | whether an AI insight is generated | **Yes for PRO** — and the service is never constructed, so the gate never runs. **Never for STARTER** (F47) |
| ⑨ | `CanUseSSO` — `organization.go:54` | org tier | nothing — zero call sites, and no SSO code exists | n/a |

Not gates, listed so the table is not mistaken for every read: `GET /api/v1/me` emits the
user tier (`handler/me.go:30`) and only the retired Bloc app consumes it, defaulting a missing
value to **STARTER** rather than FREE (`api_user_profile_repository.dart:59`);
`GET /api/v1/orgs/{id}` emits the org tier (`org_handler.go:483`); `app.go:171` interpolates
the tier into ⑥'s 403 message; `middleware/auth.go:106` logs it; `/api/v1/admin/billing` and
the admin user listing report it (㉑).

**What this means, rather than what it counts.** The tier the product *gates* on and the tier
the product *sells* are different columns on different tables, and the single gate that reads
the sold one is attached to a service nothing builds. So the honest statement of what a paid
plan buys today is: a row in `billing_subscriptions`, a recurring Razorpay charge, and a
string on `/api/v1/me` that one dead client renders.

## The five lifecycle events, and which the product answers

Razorpay's `subscription.*` events reach ⑬ and are routed by `billing_service.go:206-219`.
Anything else — payment-level, refund-level — never reaches the switch at all (⑬'s second ⚠).

| Event | Razorpay event | Local status | Period | Entitlement | Customer told |
|---|---|---|---|---|---|
| First payment | `subscription.activated` | → ACTIVE | set | → STARTER (rejected by ②) or PRO | nothing |
| Renewal | `subscription.charged` | **unchanged** | refreshed | unchanged | nothing |
| Payment in trouble | `subscription.pending` | → PENDING | unchanged | unchanged | nothing |
| Payment failed | `subscription.halted` | → HALTED | unchanged | **unchanged** | nothing; billing screen now reports FREE/NONE |
| Cancellation | `subscription.cancelled` | → CANCELLED | unchanged | → FREE, immediately | nothing |
| **Refund or chargeback** | — | **not recorded** | — | — | — |
| Plan exhausted after 120 cycles (⑩) | `subscription.completed` *(unhandled)* | stays ACTIVE | — | stays paid | — |

Two rows deserve the emphasis. **A refund is neither responded to nor recorded**: nothing in
`billing_service.go`, `razorpay_client.go`, `billing.go` or `billing_subscription.go`
references a refund, there is no refund column or table, and a refund-shaped webhook exits at
⑬'s lookup with a "not found" warning that is indistinguishable from an unknown subscription.
And **`COMPLETED` is a status the enum carries** (`billing_subscription_status.go:12`, counted
terminal at `:39-41`) **that no event writes** — so the end-state that will eventually arrive
for any subscription running its 120 cycles to term (⑩) is the one the state machine cannot
represent. That is F106; the refund gap is F108.

## Detail

<details><summary>④ — why the member limit is the gate that actually bites</summary>

`InviteMember` counts current members *plus* pending invitations and refuses at `>=`
(`org_service.go:134-147`). With `MaxMembers() == 1`, the owner is already the one member, so
`1 + 0 >= 1` and the first invitation any customer attempts is refused.

That is the correct behaviour for a FREE org. The defect is ③: `NewOrganization` writes FREE
(`entity/organization.go:32`), `UpdateOrg` accepts only a name
(`handler/org_handler.go:111-120`), and `OrgService.UpdateOrganization` writes back whatever
tier the entity already carried (`org_service.go:104-111` → `org_repository.go:138-150`).
There is no admin endpoint for it either — the admin router mounts eight routes, none of which
writes a tier (`router.go:526-539`). The only non-SQL producer of a non-FREE org in the
history of the schema is migration 000037's backfill.

The practical consequence is worth stating plainly: **team access, the headline of ADR-034, is
unreachable for every organization created after 2026-05.** The code is all there; the input
it depends on cannot be set.

</details>

<details><summary>⑫ — the webhook secret, and what a forgery would need</summary>

`VerifyWebhookSignature` is correct code: HMAC-SHA256 over the raw body, constant-time compare
(`razorpay_client.go:156-162`). `identity-and-keys.md:535-536` and finding F81 both note that
this is the *Razorpay* verifier and that it genuinely is called — unlike the Shopify one.

The hole is configuration, not cryptography. `main.go:678` builds the handler when
`RAZORPAY_KEY_ID` is set *and* two repositories are non-nil — **the webhook secret is not
among the conditions.** `RAZORPAY_WEBHOOK_SECRET` is read independently at `:684`,
`deploy/.env.example:61` ships it empty, and `deploy/cohost/docker-compose.cohost.yml:80`
passes it through to the container unvalidated. So on the live box the only thing between a
mounted, unauthenticated webhook and a keyless MAC is one line of an `.env` file that nothing
checks at boot — no startup warning, no health-check field. An empty secret yields `hmac.New(sha256.New, []byte(""))`
— a keyless MAC anyone can reproduce. The remaining obstacle is ⑬: the forgery must name a
`razorpay_subscription_id` that exists locally. `CreateCheckout` returns exactly that id to
the caller (`billing_service.go:137-140`, emitted at `billing.go:56-57`) and persists the row
before any payment (`:126`), so a caller who starts a checkout and abandons it holds
everything a forged `subscription.activated` needs. Nothing downstream intervenes: there is no
middleware on the route (`router.go:122-124`), no check that a signature header was even sent,
no replay guard, and ⑪ answers 200 regardless — so the forgery **succeeds**.

**What it is worth is the part to hold onto.** A successful forgery writes PRO to ②, and ② is
read by one gate, ⑧, which never executes (F103). The attacker gets an ACTIVE row, a
`/billing/status` reporting PRO and a `/api/v1/me` reporting PRO — and not one capability that
any code enforces. The finding is therefore **latent, not live**, and it stops being latent the
moment anyone wires the user tier to a gate that runs, which is the natural fix for F103.

Why this is not already recorded: `docs/designs/16-billing.md:5` names the *consequence* ("a
forged webhook could grant a free upgrade") and ADR-020 point 6 names the *mechanism*
("HMAC-SHA256 for webhook verification", DECISIONS.md:453). Neither considers the secret
absent while the endpoint is mounted, and `degradation-policy.md:194-204` derives the
Razorpay-optional pattern from `KeyID` alone without reaching the secret. Searched 2026-12-21
across `DECISIONS.md`, `IMPLEMENTATION_LOG.md`, `future.md`, `TEST_PLAN.md`,
`verification.md`, `docs/developer/19-razorpay-billing.md`, `docs/designs/16-billing.md`,
`docs/prds/16-billing.md`, `docs/DERIVATION_FINDINGS.md`, `docs/derivations/*.md` and
`git log -S` on the symbol.

</details>

<details><summary>⑰ — a halted payer's own view of themselves</summary>

Three reads disagree about a HALTED subscription:

- `GET /api/v1/billing/status` → `FindActiveByUserID` filters `status = 'ACTIVE'`
  (`billing_subscription_repository.go:122-132`); the miss is swallowed and answered as
  `{"plan":"FREE","status":"NONE"}` (`billing_service.go:144-152`). The customer appears to
  have never subscribed — no plan, no amount, no `short_url` to retry with.
- `GET /api/v1/me` → still reports the tier ② holds, i.e. still PRO, because ⑰ does not write
  the tier.
- `GET /api/v1/admin/billing` → reports the row as HALTED, which is the truth.

The error path is also indistinguishable from the success path by design: a user with *no*
subscription and a user whose subscription halted get byte-identical responses, because the
repository's `ErrBillingSubscriptionNotFound` and a status filter miss are the same
`pgx.ErrNoRows`.

</details>

<details><summary>⑲ ⑳ — what a paying user can and cannot see today</summary>

**Can see** (all of it reading ③'s org tier, which is FREE for everyone created after the
000042 backfill): the plan name next to the team roster, as `N/1 members · FREE plan`
(`team_screen.dart:34`); the app-selection cap and its warning line during Partner connect
(`connect_shopify_screen.dart:125-127`, `:467-469`, `:484`); the absence of an "All apps" chip
on Dashboard and Analytics (`dashboard_screen.dart:109-135`,
`analytics_screen.dart:86-111`); and ⑥'s 403 text if they push past the client-side cap.

**Cannot see**: their own subscription, its status, its period, its amount, the hosted
checkout link, or any way to start, change or cancel a plan. The nearest thing to a billing
surface is the Webhooks screen, and it is **demo-only**: `WebhookProvider` returns
`mockWebhooks` when demo mode is on and an empty list otherwise
(`frontend-flutter/lib/providers/webhook_provider.dart:25`), and those fixtures include
Razorpay `subscription.activated` / `subscription.charged` / `subscription.cancelled` /
`payment.failed` rows (`mock_webhooks.dart:15`, `:33`, `:53`, `:99`) — two of which
(`payment.failed`) name an event ⑬ cannot process at all. In live mode the screen is blank
rather than wrong; the mock/live boundary itself is
[`demo-mode.md`](demo-mode.md). The live app never calls
`/api/v1/billing/checkout` or `/api/v1/billing/status`; `grep -rn 'billing' frontend-flutter/lib`
returns only Shopify-side `billing_attempt/*` topics, a `billing_failure` event type and mock
fixtures. The `Upgrade to PRO` button at `connect_shopify_screen.dart:519-526` has an empty
handler.

So the shipped product's path from free to paid runs: hit ⑥'s limit → see a button that does
nothing → contact a human → be sent a Razorpay link produced by calling ⑩ out of band. And
if the plan bought is STARTER, nothing changes even then (F47).

</details>

<details><summary>Where the reasons were looked for</summary>

Searched on 2026-12-21, before writing any "unrecorded" or "nothing stands in for it":

- `DECISIONS.md` — **finding F109**: four relevant ADRs, all still **Accepted** and three of
  them substantially false as descriptions of the code: **ADR-017** (:359) chose Stripe and "database-driven
  `plans` + `plan_features` tables" (neither table exists in `migrations/`); **ADR-018** (:390)
  specifies a 14-day trial, an EXPIRED tier and a read-only mode (none exist; `PlanTier` has
  three values, and both ADRs also name a fifth, ENTERPRISE — `:364`, `:404`) and PRO-gates chat, API keys, Slack and export (none gated); **ADR-019** (:416)
  specifies a daily cron that downgrades past-due subscriptions (no such cron, no past-due
  query); **ADR-020** (:439) is the one that matches the code. ADR-034 (:747) and ADR-037
  (:811) describe the org gates accurately as code and inaccurately as behaviour.
  *A recorded-but-wrong reason is the finding here: a reader who trusts ADR-018 or ADR-019
  believes the lapse story in ⑲ is built.*
- `IMPLEMENTATION_LOG.md` — `:950-965` records AIInsightService "with plan tier gating" and
  does not note that nothing constructs it; `:2358`, `:2368` record the `PlanTierStarter`
  addition without noting ②'s CHECK.
- `future.md` — one billing entry, `:14` ("Billing System — Live mode + GST", P2). `:136`
  lists the integration as shipped **including "Flutter UI"**, which is ⑳'s retired Bloc app.
  Nothing on the org-vs-user tier split, the missing downgrade, or SSO.
- `TEST_PLAN.md`, `verification.md` — no billing cases. `verification.md:336` is about
  LedgerSpear's *own* vendor auto-pay (durability-and-recovery), not customer billing.
- `docs/developer/19-razorpay-billing.md` — accurate on the mechanism, and `:192` states "This
  drives feature gating across the platform", which is the claim this chain contradicts.
- `docs/prds/16-billing.md` — lists the gates as FACT at `:29` reading `organization.go`
  while `:33` records the write as `user.PlanTier`, four lines apart, without connecting them.
  Honest about the missing UI (`:56`), the missing cancel/plan-change endpoints (`:63`, `:73`)
  and the immediate downgrade (`:47`, `:71`).
- `docs/designs/16-billing.md` — `:25` asserts "`user.plan_tier` is the derived authorization
  field", which is true of one gate out of seven; `:5` names the forged-webhook risk (⑫);
  `:36`/`:53` record the no-grace-period choice.
- `docs/DERIVATION_FINDINGS.md` — **F29** (org gates vs user write) and **F47** (STARTER
  rejected by the CHECK) already carry the two largest facts in this chain; **F81** corrects an
  earlier mis-citation of `VerifyWebhookSignature`. The ungated aggregate endpoint and the
  skippable webhook secret are not in it.
- `docs/derivations/` — `plan-and-price.md` ㉑-㉓ and its billing toggle (`:625-666`) cover
  ①-③; `degradation-policy.md` ⑨ (`:194-204`) covers the optional mounting;
  `auth-and-tenancy.md:967-968` explicitly defers plan gates to another document and states
  the tier "moved to the organization", which ③ shows happened only in the schema.
- Code comments — thin. `organization.go:39`, `:53`, `:58`, `:63` say what each predicate
  returns, never that two of them read a field nothing writes. `org_service.go:379` carries
  the one honest note ("Plan doesn't support webhooks", beside the wrong error value).
- Commit bodies — `git log -S updateUserPlanTier` → `bc5b4fb` ("Updates User.PlanTier on
  activation/cancellation", stated flatly, with no note that the gates read the org);
  `git log -S CanUseSSO` → `5bd4f29`, whose body lists "plan-based team limits (FREE=1,
  STARTER=3, PRO=10)" and nothing about SSO having no implementation.

</details>

## The reusable core = 5 pieces

Strip the Shopify and Razorpay names out and the shape anyone could lift is:

1. **One entitlement field, on one row, named once.** The moment the same concept lives on two
   tables, the writer and the readers will pick different ones and the divergence is silent in
   both directions — the write succeeds, every gate keeps returning the old answer, and no
   test that mocks one side can see it. The cheapest guard is that the field exists exactly
   once and everything else is a join.
2. **Every gate needs a path that raises its input.** A limit derived from a column no runtime
   code can increase is not a limit, it is a permanent ceiling; and it reads in review exactly
   like a working paywall, because the comparison, the error and the tests are all correct.
3. **The provider's state machine and yours must enumerate the same terminal states.** If the
   provider can end a subscription in a way your enum records but no handler writes, the rows
   it produces are indistinguishable from live ones forever. Map the provider's event list to
   your handler list explicitly, and log the unmapped ones *where they actually arrive* — not
   behind a lookup that most of them fail first.
4. **"Verify the signature" is a two-part claim: the code, and the secret.** Mounting the
   endpoint on one credential and verifying with another turns a missing environment variable
   into an authentication bypass, with the verification code visibly present in review.
5. **A paywall enforced only in the client is a disclosure, not a control.** State for each
   gated surface which side enforces it; a client-side gate in front of an open endpoint tells
   an attacker exactly which endpoint is worth calling.

## What this does not include

- **What "plan" and "price" mean elsewhere.** Four of the five referents — the Shopify plan
  label, the revenue-share tier, the merchant's own Shopify plan, the subscription's derived
  price — are [`plan-and-price.md`](plan-and-price.md) ①–⑳. In particular
  `PATCH /api/v1/apps/{appID}/tier` (`router.go:223`) sets the app's **revenue-share** tier
  and has nothing to do with this chain.
- **Whether the entitlement should exist at all**, or what the two prices should be. $249 and
  $499 are two constants (`billing_plan.go:24-34`); ADR-020 records the figures and no
  pricing rationale is written anywhere.
- **The Shopify-side billing webhooks.** `/webhooks/shopify/billing-failure`
  (`handler/webhook.go:149-163`) is a *merchant's* failed charge to the developer's app — the
  product's subject matter, not its revenue. It is
  [`risk-and-cancel-trap.md`](risk-and-cancel-trap.md), and its authentication problems are
  finding F74, not ⑫.
- **Who may read an app's data.** No tier participates; that is
  [`auth-and-tenancy.md`](auth-and-tenancy.md) ⑨–⑪, and the platform-operator gate ㉑ sits
  behind is its ⑮.
- **GST, invoicing and Razorpay live mode.** Recorded as the one open billing item,
  `future.md:14`, and ADR-020 point 7 ("test mode only").
- **A test for any of this.** `billing_service_test.go` covers the webhook routing — checkout,
  status with and without a subscription, an invalid signature, activation and cancellation
  (seven tests, `:97`–`:252`) — and the invalid-signature case is run against a *populated*
  secret, `"secret123"` (`:197`). **The empty-secret case has no test**, which is the obvious
  first regression test for F102 and the cheapest thing in this document to close. Nothing
  covers ⑮'s HALTED-then-charged path or ⑩'s 120th cycle either.
- **What the money is worth.** Whether the amounts LedgerSpear reports to its customers are
  correct is [`earnings-and-fees.md`](earnings-and-fees.md); this chain is about what
  LedgerSpear charges them.
