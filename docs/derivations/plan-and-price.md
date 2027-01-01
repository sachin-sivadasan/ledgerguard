# Plan and price

Verified against ledgerguard@039e96b, 2026-12-17.
Re-verified against ledgerguard@de15eef, 2026-12-24 — **the chain's opening premise is now
half false, in the direction that makes the product better.**

> **F132 changed where the interval comes from, 2026-12-22.** This chain opens by saying every
> plan is "synthesised from a billing interval and a last-charged amount", and ⑦ rests on
> `detectBillingInterval` inferring that interval from the average gap between charges.
> **Shopify was telling us all along.** `AppSubscriptionSale` exposes
> `billingInterval: AppPricingInterval` and the transaction query simply did not request it.
> It does now, and the rebuild prefers Shopify's answer over its own
> (`ledger_service.go:229-237`).
>
> So the sentence should now read: the *amount* is still one particular transaction's, but
> the *interval* is a fact rather than a guess. The chain's conclusion — that a "plan" here is
> a reconstruction, not a thing Shopify names — is unchanged, because Shopify still carries no
> plan name. One of the two inputs got solid.
>
> ⑦'s ⚠ "the empty-interval case cannot occur" **still holds**, and now for two reasons.
> `detectBillingInterval` is unchanged, and the Shopify override falls through to it on any
> value it does not recognise rather than writing an empty one. That fallthrough is silent,
> which would be the F76/F131 shape — an unmodelled upstream value quietly treated as a
> known one — except that `AppPricingInterval` is a closed enum of exactly two members
> (`ANNUAL`, `EVERY_30_DAYS`), both mapped. Worth re-checking if the enum ever grows.
> The switch accepts a **third** string, `"MONTHLY"`, which is not a Shopify value at all —
> it is what the demo fixture writes (`demo_fixture.go:206`). Harmless, and worth knowing
> before you read the switch as a model of the upstream enum.
>
> **Also closed since:** F10 (the rebuild is one transactional `ReplaceForApp`), F14/F15
> (the fabricated KPIs are gone), F24 (migration 000049), and the whole billing cluster
> F101–F110 that `free-to-paid.md` carries. **F16 is still open** — base price is the last
> charge amount, so a prorated upgrade becomes the plan price MRR sums — and it is the one
> that still makes "what MRR means" a live question.
>
> **F16/F30 fixed 2026-12-30, then corrected the same day.** `modalRecurringPriceCents`
> (`ledger_service.go`) replaced "last charge wins" with "the most frequently charged
> positive amount wins" — so a single prorated outlier against an established majority no
> longer becomes the price. Its first version broke a frequency TIE toward the MORE RECENT
> amount, which reintroduces exactly this finding for the single most common real shape: a
> store with only TWO recurring charges (every count is 1, so it's a tie by construction),
> where the second, more recent one is a mid-cycle proration. **Corrected same day:** the
> tie now resolves toward the HIGHER amount instead, because a prorated charge is
> mathematically bounded BELOW the full price it is a fraction of — the Partner API exposes
> no field that distinguishes a partial-period charge from a full one (confirmed: neither
> `AppSubscriptionSale`'s GraphQL selection nor `transactionNode
> (shopify_partner_client.go)` carries anything but `billingInterval`/`chargeId`/amounts),
> so this is a genuine "the data cannot tell them apart" case, not a missed field. The
> chosen rule's own failure mode: a genuine downgrade that has billed its new, lower price
> exactly once reads as the OLD higher price for one more billing cycle, until the new
> price bills a second time — self-healing, and judged less harmful than briefly reporting
> a one-off proration as the permanent price. See `modalRecurringPriceCents`'s doc comment
> for the full argument.

> **F16b fixed 2027-01-01 — the chosen rule's own failure mode, above, is permanent for a
> CHURNED store, not self-healing.** The higher-amount tiebreak heals only because a LIVE
> store eventually bills its new price a second time and wins outright on frequency. A
> store that downgraded, billed the new lower price exactly once, and then CANCELLED never
> gets that third charge — the rebuild replays its entire history every sync
> (deterministically), the 1-vs-1 tie never resolves, and `MRRCents()`/`BasePriceCents`
> stay frozen at the stale pre-downgrade price forever, not for one cycle. That mattered
> specifically for the Churn report, which publishes `MRRCents()` per churned store as "MRR
> Lost", sorted by it.
>
> **The fix does not touch `modalRecurringPriceCents`, `MRRCents()` or `BasePriceCents` at
> all** — CLAUDE.md §6 requires confirmation before altering core domain entities or
> rebuild logic, and ~10 other consumers read those two (`subscription_detail_service.go`,
> `export_service.go`, `chat/graphql/helpers.go`, `subscriptions_report_handler.go`,
> `revenue_at_risk_handler.go`, …). Instead the Churn report (`handler/churn_handler.go`)
> now derives its OWN figure for a churned store: it takes a `TransactionRepository`,
> fetches the app's full transaction history once and groups it by domain in memory (one
> query, the `store_handler.go:114` pattern — not a per-store query), then for each churned
> store takes the amount of its most recent positive RECURRING transaction (the same
> gross→net fallback modalRecurringPriceCents uses, non-positive amounts excluded, annual
> normalized ÷12 like `MRRCents()`), falling back to `MRRCents()` only when no such
> transaction exists at all.
>
> **This is a deliberate, permanent split, recorded so nobody "fixes" it back into one
> number:** for a churned store that downgraded-then-cancelled within one billing cycle of
> the downgrade, `MRRCents()` and the Churn report's "MRR lost" will disagree indefinitely.
> `MRRCents()` answers "what plan were they on" (still the modal/plan price, by design, for
> every OTHER consumer); the Churn report answers "what did we actually stop receiving."
> Both are defensible answers to different questions — what was not defensible was one
> number silently trying to answer both. See F16b in `docs/DERIVATION_FINDINGS.md` and
> `churn_handler.go`'s `churnedMRRLostCents`/`lastRecurringChargeMRRCents`.
>
> **Corrected the same day (review round 1): the fallback itself could emit the very
> thing it was supposed to prevent.** The first cut of `churnedMRRLostCents` fell back to
> `MRRCents()` and documented that fallback as never 0 or negative. That is false for a
> refund-only churned store: when every RECURRING transaction on record is non-positive,
> `modalRecurringPriceCents`'s OWN fallback (above) writes the LAST such row's raw amount
> into `BasePriceCents` — which can be negative — so `MRRCents()` is exactly that negative
> number in precisely the one case the claim was written to cover. A refund-only churned
> store was rendering "MRR lost -$5.00" and SUBTRACTING from the headline total. Caught by
> review, not by the test written for it — that test paired the refund-only transaction
> set with an unrelated, realistic-looking positive `BasePriceCents` no real rebuild would
> produce from those rows, which is exactly the shape that hides a bug rather than proving
> its absence. Fixed by adding `MRRLostUnknown bool` to the churn-store row: when the
> fallback is `<= 0`, `MRRLostCents` reports 0 (never negative) and `MRRLostUnknown` is
> true, and `buildChurnReport` excludes that row from the summed `ChurnedMrrLostCents`
> rather than letting a 0 it cannot vouch for blend in with a 0 it can. A floor at zero
> with no flag was considered and rejected: "this store lost nothing" is its own small lie
> for a store that churned, and the gap deserves to be visible rather than rounded away.
>
> **Also corrected: "most recent RECURRING transaction" was not a total order.**
> `lastRecurringChargeMRRCents` picked the winner with `TransactionDate.After` alone. Two
> RECURRING transactions can share the exact same `TransactionDate` — this chain's own
> rebuild already treats that as real and total-orders it with a ShopifyGID/ID tiebreak
> (`buildSubscriptionFromTransactions`) — and `FindByAppID` orders only by
> `transaction_date DESC`, so on a tie, whichever row Postgres happened to return first
> won. A store whose final downgrade day posted both the old and new price at the same
> timestamp could show a different "MRR lost" and a different rank on every refresh with
> no data change. `recurringTxIsLater` now breaks the tie on ShopifyGID/ID the same way
> `buildSubscriptionFromTransactions` does, so the figure is stable regardless of
> repository return order.

> **Where "what MRR means" is answered, 2026-12-21.** `docs/MUST_FIX_FINDINGS.md` item 3 —
> *"What MRR means — the system disagrees with itself"* — resolves across this chain and
> `ledger-rebuild.md`, not in a document of its own. The disagreement is recorded as F16 (base
> price is the last charge amount, so a prorated upgrade becomes the plan price MRR sums),
> F14/F15 (fabricated KPIs for real apps), and F24 (snapshots count per domain while storage
> keyed per GID — closed by migration 000049). `free-to-paid.md` answers the adjacent question
> this one is often mistaken for: what a *LedgerSpear* plan tier means, as opposed to a
> merchant's Shopify plan.

**This chain explains what the words "plan" and "price" denote in LedgerGuard, given that
the Shopify Partner API carries no plan name at all: every plan the product shows is
synthesised from a billing interval and a last-charged amount, and every price it shows is
the amount of one particular transaction rather than the price of a plan.** If you read one
section, read *"What 'plan' means — five answers, and the two a single screen mixes"*: the
word denotes five unrelated things in this repo, two of which are never populated.

*Review round 1 (2026-12-17) changed one conclusion.* An earlier draft said a paid upgrade
moves the AI-insight gate and nothing else. It moves nothing at all for STARTER: the write
is rejected by a CHECK constraint and the error is swallowed — ㉓.

This chain starts from a fact established in [`ledger-rebuild.md`](ledger-rebuild.md) ④ and
⑤ and does not re-derive it: the rebuild sets `basePriceCents` to the LAST recurring
charge's `GrossAmountCents` (falling back to net when gross is 0), and the billing interval
to the >180-day average-gap inference. Everything below is what those two facts make a
"plan" and a "price" mean downstream.

```
① WANT: a partner sees which plan each of their paying stores is on
        └─ need: a per-subscription attribute holding the plan, since the plan is a property
                 of the store's relationship with the app and not of the app
           ⟹ ADD: Subscription.PlanName, persisted as subscriptions.plan_name
                  backend/internal/domain/entity/subscription.go:18
                  backend/migrations/000005_create_subscriptions_table.up.sql:7
                  read/written by the repository at
                  internal/infrastructure/persistence/subscription_repository.go:60, :178

② WANT: that attribute is filled from the partner's real Shopify billing data
        └─ need: the Partner API transaction a subscription is derived from to carry a plan
                 name, because transactions are the only per-store billing truth the API
                 returns
           ⟹ ADD (NOT BUILT, and not buildable from this source): the literal empty string.
                  entity.NewSubscription is called in exactly ONE place in the tree and
                  passes "", // Plan name not available from transactions
                  internal/domain/service/ledger_service.go:244-252, the literal at :249
                  (grep: the only other occurrence of NewSubscription( is its definition at
                  entity/subscription.go:45)
                  ⚠ PlanName is therefore "" for EVERY subscription, always, with no
                    configuration that changes it. Recorded in full — future.md:148 gives
                    the live-verified Partner schema (AppSubscriptionSale carries
                    app/billingInterval/chargeId/createdAt/grossAmount/netAmount/shop/
                    shopifyFee and nothing else) and the live proof (all 1,103 of Zoko's
                    active subs in one planName:"" bucket).
                  ⚠ The column is not dead — the rebuild writes "" into it on every sync,
                    and the repository still offers an exact-match filter on it (⑳).

③ WANT: a partner still gets a plan dimension in their reports, without waiting for a new
        Shopify fetch or a resync
        └─ need: an identity built only from attributes the rebuild already sets, that
                 differs between two stores on different plans and matches between two
                 stores on the same one
           ⟹ ADD: planKey = BillingInterval + ":" + BasePriceCents — the stable identity of
                  a PRICE TIER, standing in for the plan
                  internal/interfaces/http/handler/plan_label.go:25-33
                  ⚠ Both inputs come from ledger-rebuild ④ and ⑤ and are not re-derived
                    here. Inherited consequence: distinct prices are distinct tiers by
                    construction, so one plan whose price changed mid-life is two tiers
                    (plan_label.go:26-28 records this as intended — "a $19 'Starter (old)'
                    and a $29 'Starter'").
                  ⚠ CHOICE, not forced: future.md:148 names three ways to fill the gap —
                    (a) query the AppSubscription object per unique chargeId for the
                    developer-set name, (b) synthesise from interval + base price, (c) let
                    the developer upload a plan-GID→name map. (b) was taken, and the reason
                    IS recorded: commit fd1174b — "no schema, no resync (reads existing
                    BasePriceCents + BillingInterval)". (a) was never attempted; the entry
                    itself hedges it with "verify the AppSubscription object actually
                    exposes a name field first". A variant of (c) arrived later as ⑦.
                  ⚠ planKey carries no currency — see ⑲.

④ WANT: a plan row reads as something a human recognises, not "MONTHLY:13999"
        └─ need: a rendering of the tier key into display text
           ⟹ ADD: pseudoPlanLabel — "$139.99/mo", "$1400.00/yr", or "Free / unknown"
                  plan_label.go:35-48
                  ⚠ Only ANNUAL is special-cased; every other interval, including an empty
                    one, renders "/mo", deliberately matching MRRCents()'s monthly default
                    (entity/subscription.go:204-211). Recorded at plan_label.go:37-38.
                  ⚠ Updated 2026-12-24 (F132): the interval is now taken from Shopify's
                    AppSubscriptionSale.billingInterval where present, falling back to the
                    inference below (ledger_service.go:229-237). The claim that follows is
                    unaffected — the override cannot produce an empty interval either.
                  ⚠ The empty-interval case cannot occur. detectBillingInterval returns
                    MONTHLY or ANNUAL and nothing else (ledger_service.go:296-313), and ②
                    showed there is exactly one constructor call. So the "an empty interval
                    collapses to a ':<cents>' key" note (plan_label.go:29-30) and the PUT
                    validator's "some synced subs carry no interval"
                    (plan_label_handler.go:202-203) describe a state this code cannot
                    produce. A recorded reason that is wrong, not merely unrecorded.
                  ⚠ The database forbids it independently: subscriptions.billing_interval
                    carries CHECK (billing_interval IN ('MONTHLY','ANNUAL'))
                    (migrations/000005_create_subscriptions_table.up.sql:10), so an empty
                    interval could not be stored even if the rebuild produced one.
                  ⚠ price <= 0 is one bucket, "Free / unknown" (:40-42): a genuinely free
                    tier and a negative-price artefact (⑰) are indistinguishable in it.

⑤ WANT: "what plan is this store on" has ONE answer, whichever report asks
        └─ need: a single resolver every plan-reading path calls, rather than each report
                 deciding
           ⟹ ADD: planLabeler.label — resolution in priority order: real PlanName →
                  developer-assigned name for the tier → pseudo-label
                  plan_label.go:50-64 (type + constructor), :115-126 (the resolver)
                  ⚠ "Every plan-reading path" is aspiration, not fact: four handlers call
                    it and eleven other surfaces read PlanName raw. Centrepiece.
                  ⚠ Reason recorded — commit fd1174b's review fixup: "Review flagged a
                    cross-report inconsistency: Customer Insights showed price-tier labels
                    while Active Customers / Subscriptions / Net-New still grouped by the
                    raw empty PlanName (blank rows)."

⑥ WANT: if a real plan name ever arrives, it beats the synthesised one
        └─ need: the resolver to check the authoritative field before any fallback
           ⟹ ADD: the if s.PlanName != "" { return s.PlanName } first branch
                  plan_label.go:116-118, pinned by TestPlanLabeler_RealNameWins
                  (plan_label_test.go:20-26)
                  ⚠ DEAD TODAY by ②, in production and in every environment: nothing
                    writes a non-empty PlanName. The branch and its test describe a
                    capability the pipeline does not have. It is the right shape for (a)
                    in ③ ever landing.

⑦ WANT: a developer calls their $29 tier "Starter", not "$29.00/mo"
        └─ need: a per-app store of label overrides, keyed by something a destructive
                 rebuild cannot invalidate
           ⟹ ADD: the app_plan_labels table, UNIQUE (app_id, billing_interval, price_cents)
                  backend/migrations/000046_create_app_plan_labels.up.sql:5-16
                  entity at internal/domain/entity/plan_label.go:10-23
                  ⚠ This key is what makes an override survive a resync, and nothing records
                    that. ledger-rebuild ⑪ HARD-DELETES every subscription row on every sync
                    and ⑬ re-mints a fresh uuid, so a label keyed to a subscription id would
                    be destroyed nightly. Keyed to the price tier, it survives — the stored
                    reason (migration :1-4, entity :10-14, commit 235584e) is only the
                    "Starter" / "Starter (old)" naming story.
                  ⚠ The flip side, also unrecorded: a store whose last charge was a prorated
                    partial moves to a DIFFERENT tier and silently loses its name, because
                    the label never belonged to the store.
                  ⚠ Two tiers given the SAME label merge into one report row, since the
                    reports aggregate on the label string (e.g.
                    subscriptions_report_handler.go:171-176) while planKey keeps them
                    distinct. That is how a developer repairs ③'s price-change split; no
                    document says so.

⑧ WANT: a saved name shows up in the reports without a resync
        └─ need: the override set loaded at read time and handed to the resolver
           ⟹ ADD: planLabelMapFor — load the app's labels, index them by planKey
                  plan_label.go:96-98 (comment), :99-113 (body)
                  called by subscriptions_report_handler.go:118,
                  active_customers_report_handler.go:113,
                  customer_insights_report_handler.go:136,
                  net_new_subs_report_handler.go:105
                  ⚠ Degrades rather than fails: a nil repo (feature not wired at boot,
                    main.go:158, :174) or a load error returns nil and the reports fall back
                    to pseudo-labels, warn-logged (:99-107). Reason recorded at :97-98
                    ("plan labels are a display nicety").

⑨ WANT: naming tiers is something the developer does in the product, not with curl
        └─ need: an endpoint that lists the app's tiers and accepts a replacement set
           ⟹ ADD: PlanLabelHandler — GET/PUT /api/v1/apps/{appID}/plan-labels
                  internal/interfaces/http/handler/plan_label_handler.go:68-158 (GET),
                  :160-232 (PUT); routed at
                  internal/interfaces/http/router/router.go:364-366; wired only when all
                  four repos exist (cmd/server/main.go:497-499)
                  UI: frontend-flutter/lib/screens/settings/plan_labels_screen.dart, routed
                  at frontend-flutter/lib/app.dart:236, reachable from Settings
                  (settings_screen.dart:82) and from the Customer Insights report
                  (customer_insights_screen.dart:141)
                  ⚠ Both verbs resolve the app through resolveAppFromRequest, which does not
                    check app ownership — the repo-wide IDOR at future.md:145 names plan
                    labels explicitly. See auth-and-tenancy.md; not re-derived here.

⑩ WANT: a half-applied save never leaves a developer with some names and not others
        └─ need: the replacement to be all-or-nothing
           ⟹ ADD: ReplaceAll — DELETE then INSERT inside one transaction
                  internal/infrastructure/persistence/plan_label_repository.go:50-76
                  ⚠ Clearing a name is expressed as absence from the submitted set
                    (plan_label_handler.go:189-192), so a PUT that omits a tier deletes its
                    label. created_at is re-stamped NOW() on every save (:66), so the table
                    carries no history of when a name was first given.

⑪ WANT: the settings screen offers the tiers this app actually has
        └─ need: the distinct tiers computed from the app's live subscriptions, not typed in
           ⟹ ADD: the GET aggregation — distinct planKeys over subs that are un-named and
                  not churned, with an active-customer count per tier
                  plan_label_handler.go:98-119, sorted most-used-first at :146-152
                  ⚠ Two filters with consequences. s.PlanName != "" (:108) is a no-op
                    today by ②. RiskState.IsChurned() (:108) means a tier that exists only
                    among churned stores can never be named — which matches the reports,
                    since the plan crosstab and the active-by-plan table also exclude churned
                    (customer_insights_report_handler.go:191-213,
                    active_customers_report_handler.go:206-219). Consistent by accident or
                    by design; no document says which.

⑫ WANT: seven real plans are not buried under sixty one-off prices
        └─ need: a test that separates a tier a real plan would produce from one proration
                 noise would produce
           ⟹ ADD: tierSignificanceThreshold = max(3, ceil(0.5% of the active base))
                  plan_label.go:83-94
                  ⚠ The purpose is recorded in full, in the function comment (:83-87) and in
                    commit cddabe9 ("Live data exposed ~68 'plans' — 7 real ones plus a long
                    tail of 1-2 customer prorations"). Why the floor is 3 and the share 0.5%
                    rather than any other pair: unrecorded.
                  ⚠ The ~68/7 and the $77.48 proration are live observations from one app
                    (Zoko). They are consistent across three places — future.md:147,
                    docs/REPORTS.md:223, commit cddabe9 — and none of them is checkable from
                    this repo.

⑬ WANT: a developer with four plans is not told that some of them are "Other"
        └─ need: a guard that only arms the collapse where a long tail actually exists
           ⟹ ADD: minTiersToCollapse = 12 — below it every tier is shown as-is
                  plan_label.go:78-81, applied at subscriptions_report_handler.go:218,
                  active_customers_report_handler.go:242,
                  customer_insights_report_handler.go:271, plan_label_handler.go:126
                  ⚠ Purpose recorded (comment :78-80; commit cddabe9 "only fold past a real
                    long tail, so small apps are untouched"). Why 12: unrecorded.

⑭ WANT: a tier the developer took the trouble to name is never hidden from them
        └─ need: the collapse to tell a synthesised label from a supplied one
           ⟹ ADD: isPseudoPlanLabel — exempt any label that is not "Free / unknown" and not
                  "$…/mo" or "$…/yr"
                  plan_label.go:66-76
                  ⚠ It tests the label's SHAPE, not its provenance. A developer who names a
                    tier "$29/mo" or "Free / unknown" has named it and it will still be
                    folded. Unrecorded; the comment (:66-69) asserts the provenance reading.
                  ⚠ Reason for the rule itself recorded in full — commit cddabe9's review
                    fixup: "was silently folded into Other while still shown in settings".

⑮ WANT: the stores in the folded tail are still counted somewhere visible
        └─ need: their customers, MRR and at-risk numbers carried into a row of their own
           ⟹ ADD: the trailing "Other (N tiers)" row
                  customer_insights_report_handler.go:256-295,
                  active_customers_report_handler.go:242-264,
                  subscriptions_report_handler.go:234-266 (foldSubscriptionsTail)
                  ⚠ Three independent implementations of one rule. Their significance BASE
                    differs — Subscriptions uses SAFE-only (:178-182), the other two use
                    non-churned — so a boundary tier can fold in one report and not another.
                    Recorded, unusually precisely, at subscriptions_report_handler.go:234-238.
                  ⚠ Net-New Subscriptions uses the labeler (:105, :228) but has no plan
                    aggregation, so it has no fold and lists every tier it meets, one row per
                    store.

⑯ WANT: the settings screen does not silently drop the tiers it declines to offer
        └─ need: a count of the omitted tiers in the response
           ⟹ ADD: hiddenTiers on the plan-labels GET
                  plan_label_handler.go:54-60 (field + comment), counted at :129-136
                  ⚠ Already-named tiers are never hidden (:132-133), so a PUT echoing back
                    what GET returned cannot delete a name the developer gave a minor tier.

⑰ WANT: the price shown against a plan is that plan's price
        └─ need: BasePriceCents to be the recurring price rather than one charge's amount
           ⟹ ADD (NOT BUILT — the opposite is built): BasePriceCents is the last recurring
                  charge's gross (ledger-rebuild ④, ledger_service.go:224-227), re-asserted
                  on the subscription by UpdateFromRecurringCharge
                  (entity/subscription.go:73-83)
                  ⚠ Recorded as known-wrong and scheduled — future.md:147, P2, naming the
                    rule, both failure modes (a mid-cycle upgrade stores a prorated partial,
                    $77.48; refund/adjustment subs store a NEGATIVE price), the damage
                    (~68 tiers where 7 are real) and the fix (the modal / most-recent FULL
                    non-prorated recurring charge).
                  ⚠ That entry's wording is loose about the negative case, and the mechanism
                    matters: refunds are typed REFUND from AppSaleAdjustment/AppSaleCredit
                    (external/shopify_partner_client.go:770-789) and ledger-rebuild ③ filters
                    them out before the price is taken, so a REFUND row can never BE the last
                    recurring charge. Corrected 2026-12-17 (review round 1): an earlier draft
                    called the gross==0 → net fallback the ONLY route. There are three.
                    (1) parseAmounts passes the sign of the string straight through
                    (shopify_partner_client.go:797-801), so a negative grossAmount on an
                    AppSubscriptionSale IS the price. (2) the gross==0 → net fallback
                    (ledger_service.go:225-226) landing on a negative net. (3) inferChargeType's
                    default branch returns RECURRING (:786-787), so an unknown __typename with a
                    negative amount would also qualify — but ledger-rebuild ③ argues that branch
                    is unreachable, so (1) and (2) are the live routes.
                  ⚠ What it costs: MRRCents() is BasePriceCents (÷12 for annual,
                    entity/subscription.go:204-211), so the prorated partial is the store's
                    MRR; ARPU is Σ MRR(SAFE) ÷ count(SAFE)
                    (subscriptions_report_handler.go:222, docs/designs/10-subscriptions.md:17);
                    LTV is ARPU ÷ churn; and ③'s tier is the prorated amount, which is where
                    the phantom plans come from. ⑫–⑯ exist to hide this, and
                    future.md:147 says so: "Display collapse stays as a safety net."

⑱ WANT: a $19.99 plan shows as $19.99
        └─ need: every decimal amount string the Partner API returns converted to integer
                 cents without loss, since cents are the only money representation the
                 system has after ingestion
           ⟹ ADD (NOT BUILT — a lossy conversion is built, at all three money sites):
                  fmt.Sscanf(amount, "%f", &dollars) then int64(dollars * 100) —
                  external/shopify_partner_client.go:741 (ShopifyFeeCents), :800
                  (GrossAmountCents), :807 (NetAmountCents). A grep of the whole backend for
                  a float-to-cents multiply returns these three lines and nothing else, so
                  this is the complete set.
                  ⚠ Float TRUNCATION, verified by running the expression: "19.99" → 1998 and
                    "0.29" → 28, while "29.00" → 2900, "49.90" → 4990 and "139.99" → 13999.
                    Which prices are affected depends on the binary representation of the
                    decimal, which is why it has gone unnoticed: the amounts this repo keeps
                    quoting happen to be exact.
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft treated this as a
                    plan-label problem and cited only parseAmounts. It is an ingestion-boundary
                    problem with three independent outlets — see the Detail toggle for the
                    consumer list and for what the error does NOT reach.
                  ⚠ Unrecorded anywhere — no ADR, no future.md entry, no comment. And the
                    frontend does it correctly: frontend-flutter/lib/screens/earnings/earnings_screen.dart:376 ROUNDS,
                    (gross * 100).round(), where the sync truncates.

⑲ WANT: a plan row's money is money of one kind
        └─ need: either the tier identity or the aggregation to separate currencies
           ⟹ ADD (NOT BUILT): planKey has no currency component (plan_label.go:31-33), so a
                  $29.00 tier and a €29.00 tier are ONE plan; and each report picks a single
                  currency for the whole app while summing cents across all of them —
                  mrr_report_handler.go:149-155 (first non-empty wins),
                  subscriptions_report_handler.go:163-166 (first NON-USD wins, else USD)
                  ⚠ Half-recorded, and the recorded half is wrong.
                    docs/designs/10-subscriptions.md:53 files D4 "Currency collapse" as an
                    open decision, but describes the rule as "picks the first non-empty
                    currency" — which is the MRR report's rule, not the Subscriptions
                    report's. Nothing anywhere
                    records that the tier key ignores currency.
                  ⚠ Currency itself is per-transaction. "USD" is the initial value
                    (shopify_partner_client.go:795) and survives only when the node has no
                    grossAmount: a grossAmount node overwrites it unconditionally, even with
                    an empty code (:801), and a netAmount code overrides a still-"USD" value
                    (:808-810). The subscription takes the LAST
                    recurring charge's currency (ledger_service.go:251) — so a store that
                    was ever billed in two currencies has one, chosen the same way its price
                    is.

⑳ WANT: every screen that says "plan" says the same thing
        └─ need: every surface that emits a plan value to go through ⑤
           ⟹ ADD (PARTIAL — four of fifteen): the labeler is threaded into Subscriptions,
                  Active Customers, Customer Insights and Net-New Subscriptions
                  (subscriptions_report_handler.go:118, :171;
                  active_customers_report_handler.go:113, :210;
                  customer_insights_report_handler.go:136, :199, :316;
                  net_new_subs_report_handler.go:105, :228).
                  The other eleven read PlanName raw and therefore emit "" — enumerated in
                  the centrepiece. Two of them are filters that cannot match anything:
                  ?plan=<name> on the subscriptions list (handler/subscription.go:96 →
                  subscription_repository.go:316-318) and ?segment=plan:<name> on
                  Revenue at Risk (revenue_at_risk_handler.go:114, :183-203).
                  ⚠ The second is unreachable from the client as well as empty — no Flutter
                    service sends segment. The first is self-neutralising: the dropdown
                    that feeds it is built from distinct non-empty plan names and is
                    therefore empty in live mode, which the client comments
                    (frontend-flutter/lib/providers/subscription_provider.dart:179-180).
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft counted fourteen
                    surfaces, ten of them raw. It missed the Store Health endpoint
                    (handler/store_health.go:168, field at :56, routed at router.go:254),
                    which satisfies the stated criterion exactly. Fifteen, eleven raw.

㉑ WANT: a developer pays LedgerSpear for LedgerSpear
        └─ need: a plan notion of LedgerSpear's OWN, with a price, separate from anything
                 derived from the partner's Shopify data
           ⟹ ADD: valueobject.BillingPlan — STARTER $249/mo, PRO $499/mo — stored on
                  billing_subscriptions.plan
                  internal/domain/valueobject/billing_plan.go:6-9, :24-34
                  backend/migrations/000030_create_billing_subscriptions_table.up.sql
                  purchased through Razorpay (application/service/billing_service.go:72, CreateCheckout)
                  ⚠ Related to ①–⑳ by nothing but the word. Different table, different
                    lifecycle, different payer. A reader WILL assume otherwise.
                  ⚠ Not purchasable in the product: docs/designs/16-billing.md:51 records
                    D1, "No frontend — checkout/status endpoints are unreachable".
                  ⚠ DECISIONS.md ADR-017 (:359) chose STRIPE and "database-driven plans +
                    plan_features tables"; the code is Razorpay with two hardcoded constants.
                    The ADR was never superseded.

㉒ WANT: paying unlocks the things the plan promises
        └─ need: an entitlement value that also covers "has not paid", so gates can be
                 written against one field
           ⟹ ADD: valueobject.PlanTier FREE/STARTER/PRO, derived from ㉑ by
                  BillingSubscription.MapToPlanTier
                  internal/domain/valueobject/plan_tier.go:5-9
                  internal/domain/entity/billing_subscription.go:88-97
                  gates at entity/organization.go:39-73 (MaxMembers 1/3/10, MaxApps 1/1/
                  unlimited, SSO PRO-only, org webhooks STARTER+) and
                  application/service/ai_insight_service.go:57
                  ⚠ A fifth meaning of "plan", and the one the product enforces.
                  ⚠ Two fields, one name. The billing webhook writes user.PlanTier
                    (billing_service.go:240, :286, :289-295); the gates above read
                    organization.PlanTier, which NewOrganization sets to FREE
                    (organization.go:32) and no RUNTIME path ever changes. So a paid upgrade
                    moves the AI-insight gate (which reads user.PlanTier) and no org gate:
                    MaxApps stays 1 and ADR-037's PRO branch (DECISIONS.md:811-828) is
                    unreachable at runtime. Unrecorded; auth-and-tenancy.md:967-968 states
                    the opposite ("moved to the organization by ADR-034").
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft said a non-FREE
                    org was reachable "only by direct SQL". One shipped migration does it —
                    ADR-034's backfill copies COALESCE(u.plan_tier,'FREE') from the user onto
                    the new org (migrations/000037_backfill_organizations.up.sql:12-17), so a
                    user who was PRO when it ran has a PRO organization. The later backfill
                    hardcodes 'FREE' (000042_backfill_default_orgs.up.sql:21). That migration
                    is the only way a non-FREE org exists today.
                  ⚠ ADR-018 (DECISIONS.md:390-401, :427-428) specifies a fourth value,
                    EXPIRED, with a read-only mode. PlanTier has three values and no
                    read-only mode exists.

㉓ WANT: a developer who buys STARTER gets STARTER
        └─ need: the entitlement value ㉒ maps a STARTER purchase to to be storable on the
                 row the gates read it from
           ⟹ ADD (NOT BUILT — the schema forbids it): users.plan_tier carries
                  CHECK (plan_tier IN ('FREE', 'PRO'))
                  migrations/000001_create_users_table.up.sql:19, never altered by any later
                  migration (grep: plan_tier appears in 000001, 000036, 000037, 000042 only)
                  ⚠ So the STARTER path is broken end to end and silently.
                    MapToPlanTier returns PlanTierStarter
                    (entity/billing_subscription.go:91-92); updateUserPlanTier issues
                    UPDATE users SET plan_tier = 'STARTER'
                    (persistence/user_repository.go:110-125); Postgres rejects it; and
                    billing_service.go:296-298 logs the error and returns nothing to a
                    webhook handler that answers 200 regardless. A successful Razorpay
                    STARTER payment therefore changes NOTHING.
                  ⚠ The three tiers are legal on the entity nobody writes: the organizations
                    table allows all three
                    (migrations/000036_create_organizations_tables.up.sql:9-10) while the
                    users table — the one billing writes and the AI gate reads — allows two.
                  ⚠ Unrecorded everywhere. Found during this derivation; confirmed in review
                    round 1, 2026-12-17.

CONSUMER: four report endpoints and their CSVs render a price tier as a plan; eleven other
          plan-emitting surfaces render the empty string; the plan-labels settings screen is
          the only place a human can change any of it; and the entitlement gates read a
          different field with the same name, on a row no runtime path raises above FREE
          and whose schema will not accept the middle tier at all.
```

## What "plan" means — five answers, and the two a single screen mixes

Not five names for one thing. Five referents, with no conversion between them:

1. **The plan a merchant is on in the developer's app, by name** — `Subscription.PlanName`
   (①), copied onward into the public Revenue API's `planName`
   (`internal/revenue_api/application/service/read_model_builder.go:110`,
   `revenue_api/interfaces/graphql/schema.graphql:37`). Means: what the developer called
   this tier in their own Shopify app listing. **Never populated** (②).
2. **A price tier** — `planKey` = billing interval + exact base price (③), shown as a
   pseudo-label or a developer-assigned name (④, ⑦). Means: a distinct amount this app has
   most recently charged somebody, at a cadence. This is what the four labeled reports mean
   by "plan", and it is not a plan: a mid-cycle proration is a tier of its own (⑰).
3. **The merchant's Shopify plan** — Basic / Shopify / Advanced / Plus,
   `transactions.shop_plan` (`entity/transaction.go:27`,
   `migrations/000020_add_transaction_subscription_details.up.sql:6`). Means: which Shopify
   subscription the STORE pays Shopify for. Never populated, deliberately: it exists only in
   each merchant's Admin API, which LedgerGuard has no token for — recorded at
   `customer_insights_report_handler.go:27` and future.md:149, and listed as one of
   ledger-rebuild's dead carrier fields.
4. **LedgerSpear's own paid plan** — `BillingPlan` STARTER/PRO at $249/$499 (㉑). Means:
   what the DEVELOPER pays LedgerSpear. Its Razorpay plan ids (`billing_service.go:25-26`)
   are the same referent in a vendor's namespace, not a sixth meaning.
5. **The entitlement tier** — `PlanTier` FREE/STARTER/PRO (㉒). Means: which features this
   account may use. Derived from (4), but with a value — FREE — that (4) cannot express,
   which is why it is its own type. Only two of its three values can be stored on the row
   billing writes (㉓).

(1) and (3) are both "the plan of a party in this transaction" and are both blank. (2) is a
price wearing a plan's clothes. (4) and (5) are about a different customer entirely.

**The mix a reader will hit first**, and the reason this section exists: the Subscriptions
*report* and the Subscriptions *list* are two screens away from each other, and "Plan" means
(2) on one and (1) on the other. The report shows "$139.99/mo"; the list's Plan column
(`frontend-flutter/lib/screens/subscriptions/subscription_list_screen.dart:204`) and the
detail screen's Plan row (`subscription_detail_screen.dart:82`) are blank, because the list
API returns `plan_name` raw (`handler/subscription.go:334`). In demo mode both are populated
with "Pro" / "Starter" / "Growth" / "Enterprise"
(`frontend-flutter/lib/mock_data/mock_subscriptions.dart:38, :60`), which is a plan name that
live data cannot produce — see [`demo-mode.md`](demo-mode.md).

### The fifteen surfaces, and which four can answer

Criterion, so the count is checkable: a backend code path that puts a plan value into an
HTTP response, a CSV, or a query filter. Derived by reading every non-test match of
`\.PlanName` in `backend/` plus every caller of `planLabeler.label`, on 2026-12-17.
Deliberately excluded, because none of them reaches a user as a plan value: the Revenue
API's internal copies between its own entity and repository, the four `Other (N tiers)`
writes, and the repository's scan-backs.

**Through the labeler — shows a price tier (⑤):**

| Surface | Label at | Folds the tail |
|---|---|---|
| `GET /reports/subscriptions` (+CSV) | `subscriptions_report_handler.go:171` | yes (:218) |
| `GET /reports/active-customers` (+CSV) | `active_customers_report_handler.go:210` | yes (:242) |
| `GET /reports/customer-insights` (+CSV) | `customer_insights_report_handler.go:199, :316` | yes (:271) |
| `GET /reports/net-new-subs` (+CSV) | `net_new_subs_report_handler.go:228` | no (⑮) |

**Raw `PlanName` — shows the empty string:**

| Surface | Reads at | What a user sees |
|---|---|---|
| `GET /reports/mrr` (+CSV) | `:209-213`, `:264` | the whole MRR-by-plan table is ONE blank row |
| `GET /reports/retention` (+CSV) | `:206-210`, `:281` | the whole retention-by-plan table is ONE blank row |
| `GET /reports/churn` (+CSV) | `:184`, `:276` | store rows fall back to the DOMAIN (`churn_screen.dart:531`) |
| `GET /reports/revenue-at-risk` (+CSV) | `:246`, `:325`; filter `:114, :183-203` | the plan line is hidden (`revenue_at_risk_screen.dart:548`); `segment=plan:x` returns nothing |
| `GET /reports/uninstall-context` (+CSV) | `:272`, `:336` | an em dash (`uninstall_context_screen.dart:372`) |
| `GET /apps/{id}/subscriptions` | `handler/subscription.go:334`; filter `:96` | a blank Plan column; `?plan=` matches nothing |
| subscription detail | `application/service/subscription_detail_service.go:90` | a blank Plan row |
| `GET /apps/{id}/stores/{domain}/health` | `handler/store_health.go:168`, field at `:56`, routed `router.go:254` | a `plan_name` of `""` in the store-health payload |
| exports (CSV + JSON) | `application/service/export_service.go:306, :337, :398` | a `plan_name` column of empty strings |
| AI chat GraphQL `AppSubscription.plan` | `internal/chat/graphql/helpers.go:21-23` | the field is omitted, so the assistant cannot answer about plans |
| Revenue API `planName` | `read_model_builder.go:110`, `revenue_api/.../schema.resolvers.go:114, :201` | null, to the developer's own integration |

*Corrected 2026-12-17 (review round 1): an earlier version of this table had fourteen rows
and omitted Store Health, which meets the criterion above. Fifteen.*

Eleven raw, four labeled. The split is not a policy anyone wrote down: the labeler was threaded
through the four reports that had a visibly blank plan row at the time (commit fd1174b's
review fixup names exactly those four), and nothing extended it afterwards. MRR-by-plan and
Retention-by-plan are shipped, documented features (docs/REPORTS.md:212, :207) whose plan
breakdown is a single unnamed bucket on live data, and no document in the repo says so —
not least because no document in the repo mentions the labeler at all (all 18 as-built
designs plus `docs/REPORTS.md` grepped; only `REPORTS.md:223` describes the mechanism, and
it does not connect it to the reports that lack it).

## Detail

<details><summary>② — proving PlanName is never populated</summary>

Three independent checks, all re-run on 2026-12-17:

1. `entity.NewSubscription` has exactly one call site in the tree
   (`ledger_service.go:244`); the only other match for `NewSubscription(` is the function
   definition at `entity/subscription.go:45`. Its `planName` argument is the literal `""`
   at `:249`.
2. Nothing else assigns the field **on `entity.Subscription`**. *Corrected 2026-12-17
   (review round 1): an earlier version of this check cited the wrong evidence — it named
   `subscription_repository.go:178` / `:233`, which are `&sub.PlanName` inside a
   `row.Scan(...)` and do not match an assignment grep at all, and it omitted three hits
   that do.* The real proof is `grep -rnE "\.PlanName *=" backend/ | grep -v _test`, which
   returns six lines, none of them a write to a rebuilt subscription:
   - `revenue_api/.../subscription_status_repository.go:287`, `:325` — scanning the Revenue
     API's own read-model row back out of Postgres.
   - `handler/subscription.go:96` — setting a **filter** struct from `?plan=`.
   - `customer_insights_report_handler.go:291`, `active_customers_report_handler.go:260` —
     naming the `Other (N tiers)` **response row**.
   - `revenue_at_risk_handler.go:198` — a comparison (`==`) the regex also catches.
   The two scan-backs onto `entity.Subscription` (`subscription_repository.go:178`, `:233`)
   read the column; they are what makes check 3 matter.
3. The write path stores it: `Upsert` includes `plan_name` in both the insert list and the
   `DO UPDATE SET` (`subscription_repository.go:31, :39, :60`), so every sync writes `""`
   over whatever was there. A value inserted by hand survives exactly until the next
   rebuild.

future.md:148 cites the literal as `ledger_service.go:244`; it is at `:249`. The function
call starts at `:244`. The drift is harmless here and is the usual fate of a line cite.
</details>

<details><summary>⑦ ⑩ — what a resync does to an override, and what it does not</summary>

The rebuild replaces an app's subscription set (`ReplaceForApp`, ledger-rebuild ⑪ as superseded
— see that file's head note) and, since migration 000049, a surviving store **keeps** its id.

*Corrected 2026-12-21:* an earlier draft said "the rebuild destroys subscriptions
(`DeleteByAppID`) and re-mints ids". Both halves were closed this week — F10 made the swap one
transaction, and ADR-054 re-keyed identity to the domain so `id` and `created_at` are held out of
the upsert's SET list (`identity-and-keys.md` ⑨–⑩). The conclusion below is unaffected: it rests on
`app_plan_labels` being untouched by the rebuild, not on what the rebuild does to subscriptions.
`app_plan_labels` is untouched by it: nothing in `ledger_service.go` or the sync processors
references the table, and its only foreign key is to `apps(id)` (migration 000046:7), which
the rebuild does not delete. So:

- **A label survives a resync** as long as the tier still exists.
- **A store silently changes plan** when its last recurring charge changes amount — upgrade,
  downgrade, proration (⑰) — because the label is attached to the amount, not the store.
  Nothing logs this; the store simply appears under a different plan, or under a pseudo-label
  if the new tier is unnamed.
- **A label for a tier nobody is on any more is orphaned, not deleted.** `FindByAppID` returns
  it, `planLabelMapFor` indexes it, and no subscription matches it. The GET lists it (it has
  a saved label, `plan_label_handler.go:131-133`) with `customers: 0`, so a developer can see
  and clear it — the only cleanup path.
- **Deleting the app cascades them away** (`ON DELETE CASCADE`, migration 000046:7).
</details>

<details><summary>⑫ ⑬ ⑮ — the collapse, end to end</summary>

Arming: `len(tiers) > 12`. Threshold: `max(3, ceil(0.005 × base))`. Fold test, per tier:
`customers >= threshold || !isPseudoPlanLabel(label)`. Residue: one row labelled
`Other (N tiers)` carrying the summed counts, MRR, and (where the report has them) the
at-risk figures.

Three things a reader usually gets wrong here:

- **The base differs between reports.** Subscriptions uses SAFE-only; Customer Insights and
  Active Customers use non-churned. Commented and intentional
  (`subscriptions_report_handler.go:234-238`).
- **Subscriptions includes churned stores as plan ROWS.** Its loop aggregates every sub into
  `byPlan` but only increments `activeSubs`/`mrr` for SAFE ones (`:171-183`), so a tier with
  only churned stores appears with 0 subs and 0 MRR — and, below 13 tiers, is not folded away.
- **`Other (N tiers)` is not itself pseudo**, so re-running the test over the output would
  keep it. The fold is single-pass anyway.

The settings GET runs the same two constants over its own aggregation
(`plan_label_handler.go:126-136`) rather than sharing a helper with the three report folds —
four copies of one rule, agreeing today because they read the same constants.
</details>

<details><summary>⑰ ⑱ — the two ways a price is not a price</summary>

**The charge, not the plan.** `BasePriceCents` is the amount of one transaction: whatever was
last billed. A clean monthly store shows its real price; an upgraded store shows a prorated
partial until its next full charge; a store on its first partial period shows that. The
subscription has no memory of a previous amount, because the rebuild re-derives it from
scratch each sync and stores one number.

**The cent.** `int64(dollars * 100)` after a `%f` parse. Run the expression and `"19.99"`
yields 1998, `"0.29"` yields 28, while `"29.00"` yields 2900, `"139.99"` 13999 and `"49.90"`
4990. Whether a given amount is affected depends on the binary representation of its decimal,
which is why it has never been noticed: the amounts this repo keeps quoting happen to be
exact. A correct conversion parses the decimal string as an integer number of cents, or
rounds.

*Corrected 2026-12-17 (review round 1): an earlier draft treated this as a plan-label
problem and cited only `parseAmounts`. It is an ingestion-boundary problem.* The expression
appears three times, and a grep of the whole backend for a float-to-cents multiply returns
exactly these three — there is no fourth money conversion anywhere:

| Site | Field | Reaches |
|---|---|---|
| `shopify_partner_client.go:800` | `GrossAmountCents` | `BasePriceCents` → the MRR headline, MRR-by-plan, ARPU, LTV, revenue-at-risk, retained MRR, churn MRR-lost, customer-insights revenue bands, active-customers, net-new — and `planKey` itself (③); plus the Fee Guard's *expected* cut |
| `shopify_partner_client.go:807` | `NetAmountCents` | Earnings, Payout Schedule, Payout History, store LTV, the Revenue API's `AmountCents` |
| `shopify_partner_client.go:741` | `ShopifyFeeCents` | the Fee Guard's *actual* cut |

`ProcessingFeeCents` is `gross − shopifyFee − net` (`shopify_partner_client.go:752-756`), a
difference of **three independently truncated** values, so its error is up to ~2¢ per sale —
and because it is gated on `remainder > 0`, a sale whose true remainder is 0 or 1¢ can flip
in or out of carrying a processing fee at all.

**What the error does NOT reach**, which matters as much: the Ledger Reconciliation verdict
(`bucketsClose := abs64(residual) <= gross/100`,
`ledger_reconciliation_report_handler.go:138`), the `processing_suspect` flag
(`processingSuspectPct = 6.0`, `:53`) and the Fee Guard's `IsVerified`
(`domain/service/fee_verification_service.go:86`) are all percentage-of-gross tolerances
that absorb cent noise. The damage is to **exact-match and displayed** values — the price a
tier is keyed on, and the amounts a user reads.

Gross and the cent both feed ③'s key, so both fragment the plan dimension; ⑫–⑯ hide the
fragments rather than fix them, which future.md:147 states plainly ("Display collapse stays
as a safety net").
</details>

<details><summary>㉑ ㉒ ㉓ — the billing "plan", and why an upgrade changes almost nothing (STARTER: nothing at all)</summary>

`POST /api/v1/billing/checkout {plan}` creates a Razorpay subscription and persists a
`billing_subscription` with `plan` = STARTER or PRO (`billing_service.go:72`, routed at
`router.go:422-429`). The `subscription.activated` webhook maps it to a `PlanTier` and writes
it to the USER (`billing_service.go:240` → `:289-295`); `subscription.cancelled` writes FREE
(`:286`).

**STARTER cannot be written** (㉓). `users.plan_tier` is
`CHECK (plan_tier IN ('FREE', 'PRO'))` (`migrations/000001_create_users_table.up.sql:19`),
never altered since — `plan_tier` appears in only four migrations (000001, 000036, 000037,
000042) and none of them touches that constraint. `updateUserPlanTier` runs
`UPDATE users SET … plan_tier = $4 …` (`persistence/user_repository.go:110-125`), Postgres
rejects `'STARTER'`, and `billing_service.go:296-298` logs the error and returns nothing to a
webhook handler that answers 200 either way. The orgs table allows all three
(`migrations/000036_create_organizations_tables.up.sql:9-10`) — the tier nobody can store is
illegal only on the row billing actually writes.

**The org gates do not move either.** They read the ORGANIZATION: `MaxMembers`
(`application/service/org_service.go:141`), `CanUseWebhooks` (`:349`), `MaxApps`
(`handler/app.go:162`), `CanUseSSO` (defined at `organization.go:54-56`, called nowhere).
`organization.PlanTier` is set to FREE by `NewOrganization` (`:32`) and read back by the
repository (`org_repository.go:136`); **no runtime path in the tree assigns it anything
else**. The complete evidence is two greps over non-test Go:
`grep -rnE "\.PlanTier *="` returns six lines — `billing_service.go:295` (the user), the two
user-repository scan-backs (`user_repository.go:52`, `:86`), the org-repository scan-back
(`org_repository.go:136`), and two `==` comparisons the regex also catches
(`organization.go:55`, `:60`); `grep -rn "PlanTier:"` returns the two struct literals that
the first grep cannot see, `organization.go:32` and `user.go:37`, both FREE.

*Corrected 2026-12-17 (review round 1): an earlier version said a non-FREE org needed direct
SQL.* One shipped migration produces them: ADR-034's backfill inserts
`COALESCE(u.plan_tier, 'FREE')` from the user onto the new personal org
(`migrations/000037_backfill_organizations.up.sql:12-17`). Since `users.plan_tier` can only
have been FREE or PRO, that backfill is the only way a non-FREE — necessarily PRO —
organization exists today; the later orphan backfill hardcodes `'FREE'`
(`000042_backfill_default_orgs.up.sql:21`).

None of this is recorded, and two documents imply the opposite:
`docs/derivations/auth-and-tenancy.md:967-968` says `PlanTier` was "moved to the
organization by ADR-034", and ADR-037 (DECISIONS.md:811-828) specifies the PRO behaviour as
shipped. The org limits are real code; at runtime they are simply stuck at FREE. The
adjacent gap — no billing UI at all — is recorded, as D1 in
`docs/designs/16-billing.md:51`.
</details>

<details><summary>Where the reasons were looked for</summary>

Searched before writing any `reason unrecorded`, on 2026-12-17:

- `DECISIONS.md` — nothing on plan labels, price tiers, pseudo-labels or `BasePriceCents`
  (`grep -n "plan label|plan-label|pseudo|price tier|planKey|BasePriceCents"` → no hits).
  Hits only on the OTHER plan: ADR-017 (:359, Stripe), ADR-018 (:390, tiers incl. EXPIRED),
  ADR-034 (:742, orgs), ADR-037 (:811, app limits).
- `IMPLEMENTATION_LOG.md`, `verification.md`, `PROD_TEST_TRACKER.md` — no hits for any of
  those terms.
- `future.md` — the two load-bearing entries, both P2: `:147` (BasePriceCents) and `:148`
  (PlanName). Also `:145` (the IDOR, which names plan labels) and `:149` (the merchant's
  Shopify plan).
- `docs/developer/` (40 files) — one hit, `08-metrics-engine-kpi-computation.md:64`
  (annual MRR = base/12). No file covers plan labels.
- `docs/designs/` (18 as-built designs) — `10-subscriptions.md` documents the per-plan
  breakdown and the `plan` filter as **FACT** (:11, :17, :29) without mentioning the labeler
  or that `PlanName` is always empty, although it was written 2026-09-26, seven weeks AFTER
  the labeler shipped (fd1174b, 2026-08-04). Its D4 (:53) is the only recorded note on mixed
  currency and misdescribes the rule (⑲). `16-billing.md` covers ㉑/㉒ accurately except for
  the org-vs-user tier split.
- `docs/REPORTS.md:223` — the fullest account of the mechanism anywhere, and accurate on the
  parts it covers (key, priority order, the four reports, the 12 / floor-3 / 0.5% constants,
  "a named tier never folds"). Its one slip is reading `tierSignificanceThreshold` as
  "max 3" rather than a floor of 3. Line :212 documents MRR-by-plan, and :207 Retention-by-Plan, without noting either is
  blank.
- Code comments — unusually rich here. `plan_label.go:18-22, :25-30, :35-38, :66-69, :78-87,
  :96-98` carry the WHAT and often the WHY; two of them assert something false (④, ⑭).
- Commit bodies (`git log -S`) — the real record. `fd1174b` (#79, the pseudo-label and why
  (b) over (a)/(c)), `235584e` (#80, the table and the tier key), `cddabe9` (#82, the live
  ~68/7 numbers, the purpose of both constants, and the named-tier exemption as a review
  fix). None of this reached DECISIONS.md.

Net: the plan-label mechanism's PURPOSE is recorded in four places, and its NUMBERS (12,
floor 3, 0.5%) are stated in both the code and `REPORTS.md:223` — what is unrecorded is the
RATIONALE for those particular values. *Corrected 2026-12-17 (review round 1): an earlier
version of this line said the numbers themselves were unrecorded, contradicting the
`REPORTS.md` entry two paragraphs above it; ⑫ and ⑬ always phrased it correctly.*

Recorded nowhere at all: the interaction with the destructive rebuild (⑦), the shape-based
provenance test (⑭), the currency-blind key (⑲), the cent truncation and its three sites
(⑱), the org-vs-user tier split (㉒) and the unstorable STARTER tier (㉓).
</details>

## The reusable core = 6 pieces

1. **A derived key standing in for a dimension the source system does not supply**, built
   only from fields the pipeline already writes — so it needs no new fetch, no schema change
   and no backfill.
2. **A synthesised display label for that key**, and one value that absorbs the degenerate
   cases, so a report never renders a raw key or a blank.
3. **A single resolution chain — authoritative → human override → synthesised — in one
   function every read path calls.** The authoritative branch stays even while it is dead,
   because it is where the real data lands if it ever arrives.
4. **The override store is keyed by the derived key, not by the derived row**, so a
   destructive rebuild cannot destroy human input. The cost is that the override follows the
   key rather than the entity: when an entity's key changes, its name silently does not
   follow it.
5. **A significance threshold plus an arming count**, so noise is folded only where noise
   exists, and the folded residue is shown as one summed row rather than dropped.
6. **An override is never folded** — which requires the fold to distinguish supplied from
   synthesised values by provenance, not by what the string looks like.

## What this does not include

- **The rebuild itself** — how `basePriceCents` and the billing interval are derived, the
  destructive delete, determinism, snapshots: [`ledger-rebuild.md`](ledger-rebuild.md) ④, ⑤,
  ⑪, ⑬. This chain assumes them.
- **Risk and churn** — `RiskState` is read here only to decide which stores a plan row
  counts: [`risk-and-cancel-trap.md`](risk-and-cancel-trap.md).
- **App ownership and the IDOR on the plan-labels endpoints** —
  [`auth-and-tenancy.md`](auth-and-tenancy.md).
- **Demo mode's mock plan names** — named here as the reason a reader sees plans that live
  data cannot produce: [`demo-mode.md`](demo-mode.md).
- **The revenue-share "tier"** (SMALL_DEV_0 / SMALL_DEV_15 / 20% default) — the word "tier"
  in the Fee Audit and Earnings surfaces is Shopify's cut of the developer's revenue and has
  nothing to do with any of the five meanings above.
- **ARPU, LTV and churn formulas** beyond noting that they take `MRRCents()` as input;
  `docs/designs/10-subscriptions.md:17` documents them.
- **How a plan name would be obtained** — option (a) in ③ requires a Partner API query nobody
  has written or verified, and whether `AppSubscription` exposes a name at all is still an
  open question in future.md:148.
