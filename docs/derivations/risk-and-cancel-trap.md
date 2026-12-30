# Risk and the cancel trap

Verified against ledgerguard@67c0a95, 2026-12-16.
Re-verified against ledgerguard@de15eef, 2026-12-24 — see the supersession note below.

> **Substantially superseded, 2026-12-24.** ADR-058 and findings F131, F135, F136 and F137
> landed after this chain was written, and between them they close the thing it exists to
> explain. **The centrepiece's headline — seven rules, two claims of authority, a CLAUDE.md
> section describing dead code — is no longer the situation.** What changed:
> - **There is one classifier now.** `service.RiskEngine.ClassifyRisk` is a one-line
>   delegation to `entity.Subscription.RiskFromStatusAndTiming`
>   (`domain/service/risk_engine.go:41-43`), and its doc comment says so. The "two claims of
>   authority, both wrong" section below is **resolved**: `risk_engine.go:10-17` now states
>   plainly that it is *not* authoritative. The duplicated mapping is gone (F118, F127, F130).
> - **CLAUDE.md §13 now describes the live function**, FROZEN included, and was corrected
>   again on 2026-12-21 (ADR-058) and 2026-12-23 (F131/F135/F136). The section below headed
>   *"Does CLAUDE.md §13 match the implementation? No"* answers a question that now has the
>   opposite answer.
> - **The three recorded-but-wrong reasons were all corrected by F137.**
>   `docs/developer/07-risk-engine.md` and `docs/designs/05-risk-and-churn.md` were rewritten;
>   05's FACT paragraph now defers to CLAUDE.md §13 as normative instead of restating it, and
>   carries its own dated correction. The section below enumerating them is a historical
>   record, not a live report.
> - **The PAUSED section's mechanism is gone.** `ParseSubscriptionStatus` no longer coerces an
>   unknown status to ACTIVE — it returns `UNKNOWN`, which answers no to every predicate
>   (`valueobject/subscription_status.go:112-117`, F131). The entity/engine divergence that
>   section proves **cannot arise any more**, because there is only one function.
> - **F136**: the public Revenue API read model is now republished by `status_sync` after a
>   status correction, so ⑲'s "served pre-correction" consequence is narrower than written.
>
> **What the supersession did NOT close — and what this refresh found instead.** The
> enumeration's *method* was sound and its *count* was right for its date; re-running it on
> 2026-12-24 finds **four webhook writers, not three**, and CLAUDE.md §13's own F135
> correction misses the fourth. `ProcessBillingFailure` escalates by pure state transition —
> the same shape F135 removed from the sibling handler — on a live, unauthenticated route.
> Logged as **F146 (S2)**; see the centrepiece table, which now carries it. Its headline is a
> correctness bug, not a security one: a dunning sequence churns a paying store in three
> deliveries, 60 days before the canonical rule would.
>
> The cancel trap itself — both halves — is untouched by all of this and still the reason the
> arrangement has the shape it has.

> **Partly superseded, 2026-12-21.** This chain predates ADR-054 and migrations 000048 and
> 000049, which re-keyed subscription identity onto `(app_id, myshopify_domain)`. It leans on
> three facts that the same branch closed, and in one of the three the step's **conclusion**
> changes, not only its citation:
> - **⑭'s last ⚠** — "anything it writes is erased by the next rebuild's DELETE + reinsert
>   (`ledger-rebuild.md` ⑪)". There is no DELETE + reinsert: the rebuild is one transactional
>   `ReplaceForApp` (`persistence/subscription_repository.go:105-132`), finding F10 closed.
>   **The step's conclusion is unchanged** — `risk_state = EXCLUDED.risk_state` is in the
>   upsert's SET list (`:56`), so a webhook-written risk is still overwritten on the next
>   rebuild — but by an overwrite, not a deletion. A webhook-written value is still
>   sync-interval-lived.
> - **⑭'s HMAC ⚠** — the two cites were off by three lines each. True values, read from the
>   file: `ValidateHMAC` is `webhook_service.go:113-125` and `RegisterWebhookSecret` is
>   `:108-110`. Both still have zero callers in the tree, tests included, so the claim itself
>   stands.
> - **⑱** — stated as "dormant on two counts" and **one of the two no longer exists.** The
>   rebuild's `ON DELETE CASCADE` does not fire any more: the FK is still declared
>   (`migrations/000023_create_subscription_events_table.up.sql:5`) but nothing deletes the
>   parent row, and a surviving store keeps the `id` its events hang off (F3 fixed, ADR-054).
>   `subscription_events` is now dormant on **one** count — it has no reachable writer — and
>   that is a materially different situation: the moment a webhook producer is wired, the
>   table starts accumulating and keeps what it accumulates.
> - **⑲** — new finding **F79** (`docs/DERIVATION_FINDINGS.md:210`) falsifies the part of this
>   step that matters, and ⑲ now carries the consequence; see its own dated note. Short form:
>   `api_subscription_status` only grows, and since ADR-054 made `shopify_gid` mutable on the
>   write model, a plan change leaves a permanent row under the retired GID.
>
> Everything else holds — the seven rules and which two run, both halves of the cancel trap,
> the two claims of authority, CLAUDE.md §13 describing dead code, the PAUSED/UNINSTALLED
> divergence, and the four remaining ways two surfaces can disagree.

**This chain explains how a subscription acquires the `risk_state` every page in the
product reads, and why that one column has seven possible authors of which two run, two
functions that both call themselves "the authoritative risk classification per CLAUDE.md",
and a canonical algorithm published in CLAUDE.md §13 that describes none of what runs.**
The thing the whole arrangement is built around is a Shopify behaviour: **on a plan change
Shopify cancels the old subscription and accepts a new one — emitting
`SUBSCRIPTION_CHARGE_CANCELED` for a merchant who is still being billed.** Reading that
cancel as churn is the cancel trap. If you read one section, read *Which rule actually
writes `risk_state`*.

This chain starts after the ledger rebuild has written a subscription row with a
charge-recency risk state ([`ledger-rebuild.md`](ledger-rebuild.md) ⑦) and depends on the
wave order that makes reconciliation precede the snapshot
([`sync-pipeline.md`](sync-pipeline.md) ㉒). Neither is re-derived here.

```
① WANT: a partner can tell, at a glance, which of their paying stores have stopped paying
        └─ need: a bounded vocabulary every surface can agree on, rather than each page
                 inventing its own reading of "last charge was a while ago"
           ⟹ ADD: valueobject.RiskState — exactly four values, persisted on the
                  subscription row
                  backend/internal/domain/valueobject/risk_state.go:5-10
                  backend/migrations/000005_create_subscriptions_table.up.sql:14 (NOT NULL
                  plus a CHECK on the four values)
                  ⚠ The subscription scan casts the column straight to the type without
                    validating (persistence/subscription_repository.go:210, :261); the
                    CHECK constraint is what makes that safe. Where a string IS parsed —
                    the event audit trail — any unrecognised value becomes SAFE
                    (risk_state.go:35-47), so an unreadable transition reads as healthy
                    rather than as unknown. Reason unrecorded.

② WANT: the answer is in money, not only in counts
        └─ need: a single place that decides which states are "revenue at risk" and which
                 are already lost, so two reports cannot split the difference
           ⟹ ADD: RiskState.IsAtRisk() = ONE_CYCLE_MISSED or TWO_CYCLES_MISSED
                  backend/internal/domain/valueobject/risk_state.go:25-27
                  used by backend/internal/domain/service/metrics_engine.go:32-38
                  ⚠ CHURNED money is in neither the at-risk sum nor the active-MRR sum;
                    nothing sums it. Derived in ledger-rebuild.md ("MRR is two different
                    sums"), not repeated here.
                  ⚠ **Fixed 2026-12-30 (F22, user-visible-defects Task 4).** "Nothing
                    sums it" above was the intended design and was ALMOST true — a THIRD
                    sum, `LedgerRebuildResult.TotalMRRCents` (`ledger_service.go`), summed
                    it anyway, because it gated on `sub.IsActive()` (`Status == "ACTIVE"`)
                    rather than `RiskState`, and `Status` is one of ledger-rebuild.md's
                    dead carrier fields — always `"ACTIVE"` on a rebuild-built
                    subscription, so the gate never excluded anything. A CHURNED-by-timing
                    store's MRR stayed in that third total while correctly absent from the
                    other two, so `TotalMRRCents != ActiveMRRCents + RevenueAtRiskCents`.
                    Fixed by gating on `!sub.RiskState.IsChurned()` instead, which makes
                    the third sum agree with the design this step already states: CHURNED
                    money is deliberately uncounted, full stop, not "uncounted in two of
                    three places."
                  ⚠ **Not user-visible — corrected same day.** `TotalMRRCents`'s only
                    reader, `SyncResult`, is discarded by `SyncHandler.SyncApp` before it
                    reaches any HTTP response, appears in no migration column, and has zero
                    `frontend-flutter` references; `handler/metrics.go`'s similarly-named
                    `total_mrr_cents` is a different value (summed from `ActiveMRRCents`,
                    which already excluded CHURNED before this fix) and was never affected.
                    This third sum was internally inconsistent, not published anywhere — the
                    fix is kept for consistency's sake but `docs/DERIVATION_FINDINGS.md`
                    now files F22 under S3 (operability/dead-code), not S2.

③ WANT: a lapsed payer is lapsed without anyone pressing a button
        └─ need: a rule over data the rebuild already holds — charge dates — because at
                 rebuild time nothing else about the store is known
           ⟹ ADD: Subscription.ClassifyRisk(now) — the 0/30/60/90-day ladder over
                  ExpectedNextChargeDate, run on every rebuilt subscription
                  backend/internal/domain/entity/subscription.go:87-119
                  called at backend/internal/domain/service/ledger_service.go:290
                  ⚠ This is the function that writes the column on a sync. It is NOT
                    domain/service/risk_engine.go:24, and the two differ (see ⑬ and the
                    centrepiece). Derived in ledger-rebuild.md ⑦.
                  ⚠ Two of its branches are dead for rebuild-built subscriptions. Every
                    such row has a charge date (UpdateFromRecurringCharge always sets it,
                    subscription.go:74-83; a domain with no RECURRING transaction produces
                    no subscription at all, ledger_service.go:202-204), so the nil guard at
                    :97-100 is unreachable — stated as such in commit 98eda9f ("C1 nil
                    expected-charge-date is unreachable for rebuild-built subs"). The
                    Status=="ACTIVE" gate at :89 is likewise always true on that path — but
                    by accident, not by design: ledger_service.go:239-241 copies
                    Transaction.SubscriptionStatus and defaults to ACTIVE only when it is
                    empty, and it is always empty because nothing in the tree ever assigns
                    that field (ledger-rebuild.md's four dead carrier fields). Populate the
                    column and ③ changes behaviour with no other code change.
                  ⚠ Corrected 2026-12-16 (review round 1): an earlier draft said every row
                    "leaves the rebuild ACTIVE" as though by construction. True, via an
                    unpopulated column — a weaker mechanism than the sentence implied.

④ WANT: a store that genuinely cancelled reads as churned, not merely as late
        └─ need: a signal charges cannot carry — a cancellation is an event, and its
                 absence looks exactly like a late payment
           ⟹ ADD: GetLatestSubscriptionStatusWithTime over the Partner API app-event
                  stream, mapping eleven event types onto
                  ACTIVE/FROZEN/CANCELLED/UNINSTALLED/PENDING
                  backend/internal/infrastructure/external/shopify_partner_client.go:1131-1176
                  (the switch at :1151-1172); the plain GetLatestSubscriptionStatus wrapper
                  at :1119-1125 has no production caller — both live callers need the
                  timestamp, which is ⑥'s input
                  fetched per shop by the status_sync job
                  backend/internal/infrastructure/queue/processors/status_processor.go:87-98
                  ⚠ SUB-3 (PROD_TEST_TRACKER.md:68): the first version ignored
                    SUBSCRIPTION_CHARGE_ACTIVATED — the event monthly renewals actually
                    emit — so live shops fell through to a stale UNINSTALLED. Active count
                    417 → 718 on the fix. Reason recorded.
                  ⚠ CHOICE, not forced: status_sync re-fetches events ONE SHOP AT A TIME
                    (one Partner API call per subscription, :87) while event_sync in the
                    same wave has already pulled the entire app-wide stream into app_events
                    (event_processor.go:86-114). Nothing reads the stored events back for
                    status. Reason unrecorded.

⑤ WANT: a merchant who upgrades their plan is not counted as a churn
        └─ need: when a cancel and an acceptance carry the SAME timestamp, the acceptance
                 decides — Shopify emits both at one instant on a plan change
           ⟹ ADD: sort the events by OccurredAt descending, tie-broken by
                  statusEventPriority (an accepted/activated charge outranks a cancel)
                  backend/internal/infrastructure/external/shopify_partner_client.go:1141-1148
                  priorities at :1178-1203
                  ⚠ Reason recorded AT THE CALL SITE, and it is the fullest statement of the
                    trap anywhere in the repo: :1136-1140 names the Shopify behaviour, names
                    "the cancel trap", and gives the sort's reason verbatim — "never trust
                    the slice/API order (it isn't guaranteed sorted)". :1178-1181 repeats it
                    for the priorities; :867-868 is the evidence (the events query has no
                    sortKey). Commit ed566c0 adds the before-state, not the reason.
                  ⚠ Corrected 2026-12-16 (review round 1): an earlier draft said this
                    reason existed "in the commit rather than an ADR". It is in the code.
                  ⚠ This is defence one of two. It only resolves a same-instant tie; an
                    old cancel followed by months of billing still reads CANCELLED here.

⑥ WANT: a store that is still being charged is not churned by a cancel event that is
        merely OLD
        └─ need: the billing record outranks the event — a charge dated after a terminal
                 event is proof the cancel did not end the relationship
           ⟹ ADD: the terminal override in ApplyEventStatus — a CANCELLED/UNINSTALLED is
                  rewritten to ACTIVE when a recurring charge post-dates it
                  backend/internal/domain/entity/subscription.go:131-145
                  ⚠ Reason recorded in full: PROD_TEST_TRACKER.md:57-61 (SUB-1) measured it
                    — real active ≈1,167, page showed 718; of 2,189 churned subscriptions
                    382 had been billed within 35 days. Active went 718 → 1,057 on the fix
                    (:45).
                  ⚠ This is the defence against the trap proper. ⑤ fixes the same-instant
                    case inside one event list; this one survives a cancel the event stream
                    reports correctly and billing contradicts.

⑦ WANT: one stale trailing charge does not resurrect a subscription that really died
        └─ need: the overriding charge must be RECENT, not merely later than the event
           ⟹ ADD: billedSince — the charge must fall within one billing interval plus a
                  30-day grace of now (30+30 monthly, 365+30 annual)
                  backend/internal/domain/entity/subscription.go:180-197
                  ⚠ Reason recorded at the call site — subscription.go:174-177, "(b)
                    recent — within one billing interval + a 30-day grace of now — so a
                    single stale trailing charge can't resurrect a long-dead sub" — and
                    again in commit 98eda9f (review item I1 on PR #49). The interval-aware
                    window is why an annual subscription is not churned eleven months into
                    its own cycle.

⑧ WANT: an event whose timestamp we could not read does not silently re-open the trap
        └─ need: a defined behaviour for a zero eventAt that errs toward the measured fact
                 (the charge) rather than toward the unreadable one
           ⟹ ADD: the IsZero fallback — reconcile on charge recency alone
                  backend/internal/domain/entity/subscription.go:193-195
                  ⚠ Reason recorded at the call site — subscription.go:177-179, "it
                    falls back to charge recency alone so a missing timestamp doesn't
                    silently reinstate the cancel trap" — and in 98eda9f as review item I2.
                    It fails OPEN (toward ACTIVE),
                    which is the opposite of the usual defensive default and is stated as
                    deliberate.

⑨ WANT: after a status refresh, a subscription's status and its risk never contradict
        each other
        └─ need: risk is re-derived on EVERY outcome of a status refresh, not only when the
                 refresh churns
           ⟹ ADD: the else-branch — terminal sets CHURNED directly, everything else calls
                  ClassifyRisk(now) again
                  backend/internal/domain/entity/subscription.go:153-162
                  ⚠ Reason recorded: SUB-2 (PROD_TEST_TRACKER.md:63-66) found 22
                    subscriptions reading ACTIVE/CHURNED at once, because the old code
                    re-ran risk only on the churn branch.
                  ⚠ The branch is asymmetric and that is where FROZEN and PENDING land.
                    Terminal → CHURNED by fiat; every other status → the charge-recency
                    ladder of ③, which does not know what FROZEN means. A FROZEN
                    subscription billed last week is SAFE. future.md:29 records this as a
                    P3 ("if freeze-driven revenue-at-risk matters, grade FROZEN through the
                    risk engine") — recorded, open, and the opposite of what CLAUDE.md §13
                    and docs/developer/07-risk-engine.md:83 both publish.

⑩ WANT: the Risk page and the Subscriptions page report the same number
        └─ need: exactly one stored value, read by every surface — no read path may
                 re-derive, because a second rule is a second answer
           ⟹ ADD: the removal of RiskEngine.ClassifyAll from the two read handlers, with
                  the prohibition written at the call site as a comment
                  backend/internal/interfaces/http/handler/risk_handler.go:52-57
                  backend/internal/interfaces/http/handler/store_handler.go:57-61
                  ⚠ Reason recorded in detail: RISK-1b / STORE-1
                    (PROD_TEST_TRACKER.md:49, :90, commit 27267a1). The read-time rule
                    lacked ⑥'s reconciliation and re-churned exactly the stores ⑥ had
                    saved: safe 1,076 vs 1,061, the ~15 delta mostly PENDING subs the naive
                    rule forced to SAFE.
                  ⚠ This is a deletion, not an addition — the ADD is a prohibition. It is
                    enforced by convention and two tests (⑫). For Stores it is partly
                    structural — 27267a1 removed the dependency, leaving only the comment at
                    store_handler.go:59. RiskHandler still holds the engine
                    (risk_handler.go:18) and can call it at any time.
                  ⚠ Corrected 2026-12-16 (review round 1): an earlier draft said both
                    handlers still hold the engine. Only one does.

⑪ WANT: the Dashboard agrees too, not just the two live-reading pages
        └─ need: today's snapshot row is computed AFTER reconciliation, from what was
                 persisted rather than from what the rebuild was about to persist
           ⟹ ADD: RefreshTodaySnapshot in Wave 3
                  backend/internal/domain/service/ledger_service.go:411-437
                  backend/internal/infrastructure/queue/processors/full_sync_processor.go:106-110, :154-156
                  ⚠ Reason recorded at both ends as RISK-1 convergence. Derived in
                    ledger-rebuild.md ⑰ and sync-pipeline.md ㉒; not re-derived here.
                  ⚠ The convergence holds only when snapshot_sync runs. The 03:00 catch-up
                    enqueues transaction_sync + event_sync only, so every night today's
                    reconciled row is replaced by a charge-recency-only one — derived in
                    ledger-rebuild.md, and it is this chain's numbers that regress.

⑫ WANT: nobody reintroduces read-time classification by accident
        └─ need: a test that fails on the specific shape of the bug — a CANCELLED
                 subscription whose persisted state is SAFE must survive a read
           ⟹ ADD: two regression tests built on exactly that fixture
                  backend/internal/interfaces/http/handler/risk_handler_test.go:22 (fixture
                  described at :18-20)
                  backend/internal/interfaces/http/handler/store_handler_test.go:90
                  plus the reconciliation's own pins,
                  backend/internal/domain/entity/apply_event_status_test.go:13-138
                  ⚠ They cover the two handlers that had the bug. The other thirteen
                    handlers that read risk_state are covered by nothing of the kind.

⑬ WANT: the Risk page can still show a distribution and a days-past-due figure
        └─ need: arithmetic over the persisted states — counting and summing, not deciding
           ⟹ ADD: the three RiskEngine methods that survive in production —
                  CalculateRiskSummary, CalculateRevenueAtRisk, DaysPastDue
                  backend/internal/domain/service/risk_engine.go:98-115, :118-128, :62-72
                  wired at backend/cmd/server/main.go:528-533 and :854-864
                  read at backend/internal/chat/graphql/schema.resolvers.go:165, :310, :319
                  ⚠ DEAD CODE, named: RiskEngine.ClassifyRisk (risk_engine.go:24) and
                    ClassifyAll (:91) have NO production caller anywhere in the tree —
                    only risk_engine_test.go. The file carries the comment "This is the
                    authoritative risk classification per CLAUDE.md" (:11); the function
                    that is actually authoritative carries the identical comment
                    (entity/subscription.go:86). future.md:155 files the split as P2 debt
                    and asks for ClassifyRisk/ClassifyAll to be DELETED.
                  ⚠ So the Risk page's distribution is a count of ③+⑥+⑨'s output performed
                    by the object whose own classifier disagrees with it.

⑭ WANT: a cancellation shows up in seconds rather than at the next sync
        └─ need: a push path that can write risk between syncs
           ⟹ ADD (reachable, no producer): POST /webhooks/shopify/* and WebhookService's
                  own status→risk map — a THIRD rule
                  backend/internal/interfaces/http/router/router.go:109-118
                  backend/internal/application/service/webhook_service.go:222-228
                  ⚠ Its map contradicts both others at one value: FROZEN → TWO_CYCLES_MISSED
                    (webhook_service.go:228), where risk_engine.go:34 says ONE_CYCLE_MISSED
                    and the live rule (⑨) says whatever charge recency says. Reason
                    unrecorded.
                  ⚠ No producer. PROD_TEST_TRACKER.md:26 records the Webhooks page as
                    "empty (no webhooks)". The route is mounted unauthenticated and the
                    HMAC check is never performed — ValidateHMAC
                    (webhook_service.go:113-125) has no caller and RegisterWebhookSecret
                    (:108-110), the only thing that would populate the secret map it reads,
                    is never called either, so the handler only logs a warning on a missing
                    signature and proceeds (handler/webhook.go:49-53).
                  ⚠ Corrected 2026-12-21: an earlier draft cited these two functions at
                    :110 and :105. Both were off by three. Read from the file, they are
                    :113-125 and :108-110 — the values identity-and-keys and finding F81
                    also carry. The zero-caller claim was right; the lines were not.
                  ⚠ Anything it writes is overwritten by the next rebuild, which upserts
                    risk_state = EXCLUDED.risk_state over the whole set
                    (persistence/subscription_repository.go:56), so even with a producer it
                    would be a sync-interval-lived value.
                  ⚠ Corrected 2026-12-21: an earlier draft said "erased by the next
                    rebuild's DELETE + reinsert (ledger-rebuild.md ⑪)". There is no DELETE
                    + reinsert since finding F10 closed — the rebuild is one transactional
                    ReplaceForApp (subscription_repository.go:105-132). The conclusion did
                    not change, only the mechanism: an overwrite, not a deletion.

⑮ WANT: a store that reinstalls stops being counted as churned
        └─ need: the install signal clears the state the uninstall left behind
           ⟹ ADD (reachable, no producer): ProcessAppInstalled's reinstall branch —
                  Status=PENDING, RiskState=SAFE, soft-delete lifted — a FOURTH rule
                  backend/internal/application/service/webhook_service.go:162-173
                  (assignment at :165)
                  ⚠ Unconditional. It consults no charge date, no event time and no
                    billing history: an UNINSTALLED/CANCELLED row becomes SAFE on the
                    strength of the install alone. ③'s ladder would call the same row
                    CHURNED. Reason unrecorded.
                  ⚠ Corrected 2026-12-16 (review round 1): this step did not exist in the
                    first draft, which put the writer count at five. The grep method the
                    centrepiece publishes returns this assignment; the draft read the
                    surrounding block for ⑰'s audit-trail write and missed it.

⑯ WANT: an uninstall is reflected immediately rather than at the next sync
        └─ need: a terminal write on the uninstall signal
           ⟹ ADD (reachable, no producer): ProcessAppUninstalled — Status=UNINSTALLED,
                  RiskState=CHURNED, SoftDelete — a FIFTH rule
                  backend/internal/application/service/webhook_service.go:288-300
                  (assignment at :293)
                  ⚠ THIS RULE IS THE CANCEL TRAP, RE-CREATED. It churns on the event with
                    no billedSince check and no charge comparison — precisely the behaviour
                    ⑥ and ⑦ exist to prevent, in a second code path, with the lesson of
                    SUB-1 nowhere in it. A still-billing shop that emits an uninstall
                    (Shopify's relationship events fire on plan migrations and store
                    transfers too) would be churned outright.
                  ⚠ It is also the only writer that soft-deletes (:297). Whether the
                    fifteen read handlers see the row afterwards depends on each
                    repository query's deleted_at predicate — not on this rule.
                  ⚠ Unreached today, so none of this has happened. That is the only thing
                    standing between it and the bug the whole chain is about.

⑰ WANT: a repeated billing failure escalates rather than restating the same state
        └─ need: a transition rule over the CURRENT state, which a date-based ladder
                 cannot express
           ⟹ ADD (reachable, no producer): ProcessBillingFailure's escalation ladder — a
                  SIXTH rule, and the only state-machine one
                  backend/internal/application/service/webhook_service.go:356-365
                  ⚠ SAFE→ONE_CYCLE→TWO_CYCLES→CHURNED on successive failures, independent
                    of any date. One more failure than the ladder has rungs churns a
                    subscription that charge recency would still call SAFE. Reason
                    unrecorded.

⑱ WANT: an operator can see WHY a store's state changed, not only what it is now
        └─ need: the transition recorded as a row, since the column only holds the latest
                 value
           ⟹ ADD (dormant on ONE count since 2026-12-21, two before it):
                  subscription_events, carrying from_risk_state/to_risk_state
                  backend/internal/domain/entity/subscription_event.go:12-46
                  written ONLY by WebhookService (webhook_service.go:177-188, :238-249,
                  :306-317, :378-389)
                  ⚠ Dormant because its only writers are ⑭-⑰, which no producer reaches.
                    docs/designs/05-risk-and-churn.md D6 records the surfacing gap ("data
                    accrues unused").
                  ⚠ Corrected 2026-12-21: this step said "dormant on two counts", the
                    second being "the rebuild's ON DELETE CASCADE destroys the table's rows
                    every sync (ledger-rebuild.md ⑭)". That count no longer exists —
                    finding F3 was fixed by ADR-054 and migration 000049. The FK and its
                    ON DELETE CASCADE are still declared
                    (migrations/000023_create_subscription_events_table.up.sql:5), but
                    nothing deletes the parent row any more: a surviving store keeps the id
                    its events hang off, because id is held out of the upsert's SET list
                    (subscription_repository.go:36-37, :45-60). The conclusion changes with
                    it — the table is now empty only for want of a writer, so wiring a
                    webhook producer is sufficient to make it accumulate AND to make what it
                    accumulates survive. Before, a producer alone would not have been enough.
                  ⚠ A departed store — one whose domain leaves the rebuilt set — still loses
                    its row and its events to ReplaceForApp's prune
                    (subscription_repository.go:122-126). Deliberate, and recorded as out of
                    scope in ADR-054.
                  ⚠ It is read: the subscription detail service and the chat GraphQL
                    schema both expose the transitions
                    (application/service/subscription_detail_service.go:169-170,
                    chat/modules/subscriptions/executor.go:95). They read an empty table.

⑲ WANT: an external API consumer sees the same state the dashboard shows
        └─ need: the published read model copies the persisted value rather than
                 recomputing it
           ⟹ ADD: api_subscription_status carries risk_state through verbatim
                  backend/internal/revenue_api/application/service/read_model_builder.go:102-111
                  ⚠ "Paid this cycle" is defined there as Status=="ACTIVE" AND
                    RiskState==SAFE (:102) — a two-field conjunction that exists in no other
                    surface, and it is unbounded: the two fields can take ANY combination.
                    ACTIVE+CHURNED is the ordinary shape of a long-lapsed row (③'s
                    short-circuit at subscription.go:90 fails on a past charge date and
                    control reaches :114-115), and it is literally SUB-2's finding — 22 such
                    rows, PROD_TEST_TRACKER.md:64. FROZEN+SAFE comes from ⑨. So this is a
                    third definition of "active" alongside the two in ledger-rebuild.md.
                  ⚠ Corrected 2026-12-16 (review round 1): an earlier draft said
                    "ACTIVE+CHURNED is excluded". It is not excluded and never was; it is
                    the normal reading of every subscription more than 90 days past due.
                  ⚠ Corrected 2026-12-21 — THE WANT IS NOT MET, and this step did not say
                    so. Finding F79 (docs/DERIVATION_FINDINGS.md:210): the read model only
                    GROWS. rebuildSubscriptionStatuses upserts on (app_id, shopify_gid)
                    (read_model_builder.go:68-88,
                    revenue_api/.../subscription_status_repository.go:35, :79) and never
                    prunes; DeleteByAppID, commented "for rebuild", has zero callers (:249).
                    Since ADR-054 demoted shopify_gid to a mutable attribute of the write
                    model, every plan change gives a store a NEW GID and therefore a NEW
                    read-model row, leaving the old one under the retired GID with its
                    last-known risk_state, forever. So "carries risk_state through verbatim"
                    is true of the row it wrote this sync and false of the table.
                  ⚠ WHO SEES THE STALE ROW — established from the code, because F79's row
                    does not say and the honest answer is narrower than "consumers see stale
                    data", and wider than "only a caller using the retired GID":
                    (a) GetByShopifyGID with the CURRENT GID returns the fresh row — correct,
                    and this is the documented primary lookup;
                    (b) GetByShopifyGID with the RETIRED GID returns the stale row, HTTP 200,
                    no staleness signal (subscription_status_repository.go:123-136,
                    service at subscription_status_service.go:40-53);
                    (c) the domain route, GET /v1/subscriptions/status?domain=
                    (revenue_api/.../router.go:82), can return EITHER. The table's only
                    unique index is (app_id, shopify_gid) (migration 000045:13-14; migration
                    000013:28 indexes the domain non-uniquely), so after one plan change two
                    rows share (app_id, myshopify_domain) — and GetByDomain is a single-row
                    QueryRow with no ORDER BY over exactly that pair
                    (subscription_status_repository.go:173-183), taking the first app that
                    answers (subscription_status_service.go:56-72). Which of the two it
                    returns is Postgres's choice;
                    (d) the batch and per-app readers (GetByDomains :186-206, GetByAppID
                    :209-227) return BOTH rows, so a batch caller sees one store twice with two
                    different risk_states and no way to tell which is current.
                    Consequence for this step's WANT: the external consumer does not reliably
                    see the state the dashboard shows. One of the four read paths is correct
                    by construction, one is wrong only if the caller holds an old GID, and two
                    are wrong for any store that has ever changed plan — which is the
                    population whose state matters most. This is the same asymmetry
                    identity-and-keys ⑱ records from the key side.

CONSUMER: fifteen HTTP handlers read the persisted risk_state and none recompute it —
          risk, stores, store_health, subscriptions, churn, retention, revenue_at_risk,
          cohort, customer_insights, active_customers, mrr, net_new_subs,
          subscriptions_report, uninstall_context, plan_label. The snapshot series reads it
          once per sync (metrics_engine.go:20-38). The chat GraphQL layer counts it
          (schema.resolvers.go:310). The Flutter app renders it and classifies nothing
          (frontend-flutter/lib/models/subscription_model.dart, store_model.dart). The one
          value they all read is written by ③ for every subscription and overwritten by
          ⑥-⑨ for those whose shop GID let status_sync reach them.
```

## Which rule actually writes `risk_state`

**Re-run 2026-12-24.** The method below is unchanged; the answer is not. At the time of
writing there were seven rules with two live and the engine dead. There are now **six, with
four live, and the engine is a delegation rather than a rival.** One of the four live rules
is new to this table and is a defect — see F146.

The enumeration is from grepping every assignment to `.RiskState` outside tests and generated
code — `grep -rn "RiskState = \|\.RiskState =" backend/internal` — minus the persistence
scans and the generated enum declarations, which assign the type rather than decide a value.

| Rule | Decides on | Where | Runs? |
|---|---|---|---|
| Charge-recency ladder | days past `ExpectedNextChargeDate` | `entity/subscription.go:168-188` (`riskFromTiming`) | **Yes** — every subscription, every sync |
| Status + timing | status first, then the ladder; FROZEN takes the worse of the two | `entity/subscription.go:114-144` (`RiskFromStatusAndTiming`) | **Yes** — every subscription `status_sync` reaches |
| `RiskEngine.ClassifyRisk` | nothing of its own | `service/risk_engine.go:41-43` | **Delegates** to the row above (ADR-058) |
| Webhook subscription-update | status + timing, via the classifier | `webhook_service.go:318` | **Yes** — route live (F135 fixed) |
| Webhook reinstall / uninstall | the event alone | `webhook_service.go:179`, `:405` (were `:165`, `:293`) | **Yes** — agree with the classifier by construction |
| **Webhook billing-failure ladder** | **the current state (a transition)** | **`webhook_service.go:474-481`** | **Yes — and it is wrong (F146, S2)** |

*Corrected 2026-12-16 (review round 1): this table listed five rules and claimed the
enumeration was complete. It omitted `webhook_service.go:165` and `:293` — both returned by
the grep method published above, both inside blocks this document already cited for their
audit-trail writes. An enumeration that reads as exhaustive and omits the sharpest member is
the failure mode the form warns about, and it happened here.*

*Corrected 2026-12-24: and it happened a second time, to the corrected version. Re-running
the same grep found `webhook_service.go:474-481`, which no edition of this table has ever
carried. It is **not** one of the two the 2026-12-16 round added — those were the reinstall
and uninstall writes — and it is not the "webhook failure ladder" row either, whose cite
(`:356-365`) pointed at a block that has since moved to `:474-481`. **CLAUDE.md §13 repeats the omission**:
its F135 note enumerates three webhook writes and accounts for all three. The lesson the
first correction drew — that an exhaustive-reading list must be re-derived, not edited — was
right, and was then not applied on the next two edits of this very table.*

**Why the new row is a defect and not merely a seventh opinion (F146, S2).**
`ProcessBillingFailure` escalates one rung per delivery, consulting neither status nor timing.

**It is wrong before any security framing, and this is the part that matters.** Shopify
dunning emits several legitimate failure events over days for one declined card. Three of
them drive a store to CHURNED — days into a retry cycle the canonical rule deliberately does
*not* churn until 90 days past due, because `riskFromTiming`'s 30-day grace exists precisely
to absorb Shopify's retry window (`entity/subscription.go:179-181`). A classifier is
idempotent: the same inputs give the same answer however often it runs. A transition is not.

**The column self-heals; the consequences do not.** The next rebuild overwrites `risk_state`
unconditionally — `risk_state = EXCLUDED.risk_state` is in the upsert's SET list
(`persistence/subscription_repository.go:56`), the same fact ⑭'s 2026-12-21 correction
already established. So the corruption is sync-interval-lived. But the escalation also writes
a `subscription_events` row carrying the payload's `error_code`/`error_message` **verbatim**
(`webhook_service.go:484-498`) and fires a risk-escalation **notification to the partner**
(`:502-507`). Neither is ever retracted by any sync. **The durable damage is a false churn
alert and a poisoned audit trail, not the column.**

**Secondary: an unauthenticated surface with no legitimate producer.** The route is live
(`router.go:143`; the handler is built whenever the DB is up, `main.go:717`) and validates
nothing. `ValidateHMAC` (`webhook_service.go:123`) and `RegisterWebhookSecret` (`:118`) both
have zero callers tree-wide — the fact ⑭ records — so the route comment "no auth - validated
via HMAC" (`router.go:136`) describes something that does not happen. And **nothing in the
tree registers these webhooks with Shopify**: there is no `webhookSubscriptionCreate`
anywhere. The gate is a subscription GID plus a matching shop domain
(`subscriptionForEvent:233-265`), which is a capability token in the normal case — except
where the rebuild fell back to a **domain-derived** GID,
`"lg_sub_" + uuid.NewSHA1(NameSpaceDNS, domain)` (`ledger_service.go:248-254`), for which the
public shop domain yields both inputs. There is no dedup: `X-Shopify-Webhook-Id` is read only
as a log field, and the handler always returns 200, absorbing a duplicate as a second
escalation.

> *Corrected 2026-12-24, before publishing, by the review this form requires.* The first
> draft called this S1 and rested on three claims that did not survive checking: that
> Shopify's at-least-once retries would escalate a healthy store (the handler always returns
> 200, so the failure-retry path never fires — and nothing registers the webhook); that the
> damage was "not reliably self-correcting" because `ApplyEventStatus` is skipped without a
> `ShopifyShopGID` (**backwards** — if that last writer is skipped, the rebuild's timing-only
> verdict persists, which for a healthy store is SAFE, so skipping it *completes* the
> correction); and that any store could be churned by name. The draft also missed what is now
> the headline. Writing a security framing around a correctness bug made the weaker argument
> the loud one.

This is the cancel trap's own lesson in a path the fix never reached: **a risk state derived
from one event, rather than reconciled against the money, is wrong in exactly the way this
whole chain exists to prevent.**

(`NewSubscription` also seeds `SAFE` at `entity/subscription.go:67`; `ClassifyRisk` at
`ledger_service.go:290` overwrites it before the row is ever stored, so it decides nothing.)

*Corrected 2026-12-16 (review round 1): this table listed five rules and claimed the
enumeration was complete. It omitted `webhook_service.go:165` and `:293` — both returned by
the grep method published above, both inside blocks this document already cited for their
audit-trail writes. The second of them (⑯) churns on an uninstall event with no
`billedSince` reconciliation at all, which is the cancel trap re-created in a code path the
fix never touched. An enumeration that reads as exhaustive and omits the sharpest member is
the failure mode the form warns about, and it happened here.*

**What each live rule means.** The first means *"this store has not paid recently enough"*
and knows nothing about cancellation. The second means *"the platform says this ended, and
the money does not contradict it"*. Every number in the product is the first rule's answer
where the second never ran, and the second's where it did.

> *Resolved 2026-12-24 (ADR-058). Kept as the record of why the engine still exists under a
> name three documents refer to. `risk_engine.go:10-17` now states that it is not
> authoritative, which is the one thing no version of it used to say.*

**The two claims of authority are both wrong, and one is recorded.** `risk_engine.go:11`
and `entity/subscription.go:86` carry the identical comment *"This is the authoritative
risk classification per CLAUDE.md"*. The entity one is authoritative in fact but is not
what CLAUDE.md describes; the service one is what CLAUDE.md describes and is unreachable.
`future.md:155` has this right and says so plainly, including that "the directive's
canonical rule is already out of step with the implementation". That entry is the one
record in the repository that matches the code.

> *Answer reversed 2026-12-24. §13 now publishes `RiskFromStatusAndTiming` — the function
> that runs — and carries its own dated corrections for ADR-058, F131, F135 and F136. The
> paragraph below is why §13 was rewritten, not a current report. One gap survives and is
> new: §13's F135 note enumerates three webhook writers and there are four (F146).*

**Does CLAUDE.md §13 match the implementation? No — and it is a faithful rendering of
dead code.** §13's published `ClassifyRisk` is `risk_engine.go:24-58` with the two SAFE
rungs collapsed and `RiskStateFromDaysPastDue` inlined — substantively the same function,
and its ordering claim ("status is checked **before** the days-past-due math; the order
below is significant") is exact. That function has no caller. The directive's own closing note — "computed once per sync (ledger
rebuild) and persisted; read handlers use the persisted value, never re-run the engine
(RISK-1b)" — is true, and it is true of a *different function* from the one above it in the
same section. The two halves of §13 describe two different classifiers.

> *All three corrected 2026-12-23 by F137, which also added a guard against the surface
> drifting again. Kept because the pattern — a document stating a fact and, ninety lines
> later, the opposite — is the thing worth recognising, not the three instances.*

**A recorded-but-wrong reason is worse than an unrecorded one, and there are three here.**

1. `docs/developer/07-risk-engine.md:15` — *"The two implementations follow identical
   logic."* They do not. `:106`, ninety lines later in the same file, says they do not and
   then draws the wrong conclusion: *"The service version is the authoritative one; the
   entity version is a convenience for the ledger rebuild."* The convenience is the
   product.
2. `docs/developer/07-risk-engine.md:108` — *"The days-past-due path is only reached for
   ACTIVE subscriptions."* Wrong of the rule that runs, and read literally wrong of either:
   the bullet sits in a Gotchas section about the engine, where it holds under the engine's
   own notion of ACTIVE (everything unrecognised parses to ACTIVE, so "only ACTIVE" is
   nearly vacuous there). In the live rule the days-past-due path is reached by everything
   that is not ACTIVE-with-a-future-date — see the PAUSED section below, which is the proof.
3. `docs/designs/05-risk-and-churn.md:13` — *"the engine runs once per sync inside ledger
   rebuild; results are persisted."* The rebuild calls the entity method; the engine named
   in the sentence (`risk_engine.go:24-88`, cited at `:11`) runs nowhere. Everything else
   in that design's FACT paragraph — persistence, no re-running at read, RISK-1b, the
   snapshot refresh — is correct, which is what makes the one wrong noun hard to see.

> *Mechanism removed 2026-12-23 (F131). `ParseSubscriptionStatus` returns `UNKNOWN` for an
> unrecognised status, not `ACTIVE`, and `UNKNOWN` answers no to every predicate
> (`valueobject/subscription_status.go:112-117`). With one classifier there is no longer an
> entity-vs-engine divergence for this to be a proof of. The reason it is kept: the hazard it
> describes — the least-evidence case receiving the healthiest verdict — is a shape, and the
> shape outlived the instance.*

**PAUSED and the non-enumerated statuses.** `docs/designs/05-risk-and-churn.md:49` (D1)
claims these "skip the `:44` future-charge short-circuit and get classified purely by
days-past-due — a PAUSED sub with an old charge date is reported CHURNED". The claim is
wrong about the engine it cites and right about the function that runs:

- In `risk_engine.go`, `ParseSubscriptionStatus` maps every unrecognised string — PAUSED,
  and also **UNINSTALLED**, which is a status the system itself writes — to `ACTIVE`
  (`valueobject/subscription_status.go:57-58`). So they are not terminal, not frozen, not
  pending, and `IsActive()` is true: they DO get the future-charge short-circuit at `:44`.
  D1's mechanism does not exist in the engine. The consequence for UNINSTALLED is the
  larger one — `IsTerminal()` covers only CANCELLED and EXPIRED (`:25-27`), so the engine
  would never churn an uninstalled store on status grounds at all.
- In `entity/subscription.go:89`, the gate is a literal string compare against `"ACTIVE"`,
  with no parsing and no default. PAUSED, UNINSTALLED and anything else skip the
  short-circuit and fall to the ladder, exactly as D1 says. An old charge date then reads
  CHURNED.

So the divergence is real, reaches users, and the design doc's reasoning for it is wrong.

## Detail

<details><summary>⑤ ⑥ — the trap has two halves and they fail in different directions</summary>

The two defences catch different data. ⑤ operates inside one shop's event list and only
moves the decision when two events share a timestamp: Shopify's plan change emits
`SUBSCRIPTION_CHARGE_CANCELED` and `SUBSCRIPTION_CHARGE_ACCEPTED` at the same instant, and
`statusEventPriority` (`shopify_partner_client.go:1182-1203`) ranks ACTIVATED 7, ACCEPTED 6,
UNFROZEN 5, REACTIVATED 4, INSTALLED 3, FROZEN/DECLINED 2, CANCELED/EXPIRED 1,
UNINSTALLED/DEACTIVATED 0. The observed case is in `PROD_TEST_TRACKER.md:118` (EVT-1): two
shops with an ACTIVATED and a "Subscription Cancelled" at the same minute, each counting
toward "Churns This Week".

⑥ operates on the decision after it is made and uses data from a different system — the
transaction ledger. It catches the case ⑤ cannot see: the cancel is genuinely the latest
event, and the merchant has been charged three times since.

Their failure modes are opposite. ⑤ fails *closed*: an unranked event type gets priority
`-1` (`:1200-1201`), so it loses every tie — and it is absent from the status switch as
well, so it is skipped entirely rather than deciding anything. ⑧ makes ⑥ fail *open*: an
unreadable timestamp is treated as "not cancelled, if billing is recent". The asymmetry is
stated for ⑧ (at `subscription.go:177-179`, and in 98eda9f I2) and not for ⑤.

*Corrected 2026-12-16 (review round 1): an earlier draft said an unranked type "falls back
to timestamp order". It is dropped from consideration, which is a stronger form of closed.*

What neither defence touches is the events feed itself. EVT-1 is still open: the Events
page and the "Churns This Week" KPI count plan-change cancels as churn, because they read
the raw event rows rather than the reconciled subscription. The reconciliation fixed the
state, not the stream.
</details>

<details><summary>⑨ — the subscriptions reconciliation never reaches</summary>

`status_sync` iterates the app's subscriptions and skips any with an empty
`ShopifyShopGID` (`status_processor.go:78-81`) — a shop GID is how the per-shop event query
is filtered, so without it there is nothing to ask. It also `continue`s past any shop whose
event fetch fails, counting it into `failed` (`:88-92`).

For every subscription in either group, the persisted `risk_state` stays whatever ③ wrote:
charge recency, no cancel awareness. There is no marker on the row distinguishing
"reconciled" from "not reached", so a reader cannot tell which rule produced the value in
front of them. The partial-failure count does reach the job's final progress message
(`:128-134`, hardened per DECISIONS.md:1020) — it is visible as a sync outcome, never as a
property of a subscription.

The same reconciliation exists twice. `SyncService.enrichSubscriptionStatus`
(`application/service/sync_service.go:311-348`) is the direct (non-queue) path's copy,
calling the same `ApplyEventStatus` with the same arguments, and swallowing both the fetch
error and the upsert error with a bare `continue` (`:332`, `:342`) and no counter. Which
one runs depends on `QUEUE_ENABLED` — see sync-pipeline.md's "What this does not include".
</details>

<details><summary>⑩ — what "trust the persisted value" cost, and what it did not buy</summary>

RISK-1 began as three pages giving three answers for one metric
(`PROD_TEST_TRACKER.md:130-131`). The fixes landed in three steps, and they are three
different kinds of fix:

1. **SUB-1/SUB-2 (PR #49, 050b7bf)** — ⑥ and ⑨. Changed what the stored value *is*. Active
   718 → 1,057. Required a full resync.
2. **RISK-1 (PR #50, 4636172)** — ⑪. Changed *when* the snapshot is taken relative to the
   reconciliation. Dashboard 1,176 → 1,061, matching Subscriptions. Required a resync.
3. **RISK-1b/STORE-1 (PR #59, 27267a1)** — ⑩. Changed nothing stored; removed two
   recomputations. Risk page 1,076 → 1,061. "Backend-only, no resync needed"
   (`PROD_TEST_TRACKER.md:49`).

Step 3's root cause is recorded as having been mis-diagnosed first: `:47` concluded the
Risk page differed because "store health/risk is a separate cycle-based grading", and `:49`
opens *"Root cause (not 'store risk' as first guessed)"*. The real cause was the live
`ClassifyAll` call.

What convergence does not mean: all three surfaces now agree because they read one column,
not because the column is right. The two rules that write it still disagree with each
other, with CLAUDE.md, and with the developer documentation; they simply never both run on
the same row at the same moment. `future.md:155` is explicit that the remaining fix
"changes persisted numbers → needs a full resync + CLAUDE.md §13 update", which is why it
has not been done.
</details>

<details><summary>⑬ — how to tell the dead classifier from the live one at a glance</summary>

Both take a subscription and a time. The difference is three lines at the top:

```
risk_engine.go:25      status := ParseSubscriptionStatus(subscription.Status)   ← parses, defaults to ACTIVE
risk_engine.go:28-40   terminal → CHURNED; frozen → ONE_CYCLE; pending → SAFE
subscription.go:89     if s.Status == "ACTIVE" && s.ExpectedNextChargeDate != nil
```

Downstream of that, the ladders are identical (`risk_engine.go:75-88` vs
`subscription.go:105-116`), including the `<= 0` rung that `DaysPastDue`'s own
future-clamp (`:68-70`) already makes unreachable in the service version.

Three concrete divergences on the same row:

| Row | `risk_engine.go` | `entity/subscription.go` (live) |
|---|---|---|
| Status CANCELLED, charged 5 days ago | CHURNED | SAFE |
| Status FROZEN, charged 5 days ago | ONE_CYCLE_MISSED | SAFE |
| Status UNINSTALLED, charge date 200 days old | CHURNED *(via the ladder, not the terminal branch — UNINSTALLED parses to ACTIVE)* | CHURNED |

The first row is the cancel trap, and it is why ⑩ had to delete the read-time call: the
engine undoes ⑥ on every read.

`risk_engine_test.go` has **25** tests (`grep -c '^func Test'`), including
`TestRiskEngine_ClassifyRisk_CancelledStatus` (`:123`) and
`TestRiskEngine_ClassifyRisk_FrozenWithRecentPayment` (`:492`), which pin behaviour nothing
in production depends on. `docs/designs/05-risk-and-churn.md:62-63` counts them as the
subsystem's adversarial coverage.

*Corrected 2026-12-16 (review round 1): an earlier draft said 31 tests, and cited `:53`.
The 31 was copied unverified from `05-risk-and-churn.md:63` — the document this derivation
is auditing. Taking a count from the source you are correcting is how the wrong number
survives.*
</details>

<details><summary>Where the reasons were looked for</summary>

Every "reason unrecorded" above is a verdict after searching, not an absence of effort.
Searched: `DECISIONS.md` (all 52 ADRs — **none is about risk classification**; the nearest,
ADR-032, is the catch-up job list), `IMPLEMENTATION_LOG.md` (two 2026-02-26 entries,
"Deterministic Ledger Rebuild" `:800-856` and "RiskEngine Integration" `:860-900`, both
describing the 30/60/90 ladder as "per CLAUDE.md" and neither mentioning that two copies
exist), `future.md` (`:29` FROZEN grading, `:155` the two-rule debt), `PROD_TEST_TRACKER.md`
(SUB-1/2/3, RISK-1/1b/2/3, STORE-1/2, EVT-1 — by far the richest source, and the only one
with measured before/after numbers), `docs/REPORTS.md`, `DATABASE_SCHEMA.md`, `CLAUDE.md`
§13, `docs/designs/05-risk-and-churn.md` and `13-stores.md`, `docs/prds/13-stores.md`,
`docs/developer/07-risk-engine.md`, the migrations, and the code comments.

**Where the reasons for ⑤, ⑦ and ⑧ actually are: the code.** Each carries its reason as a
doc comment at the function it guards — `shopify_partner_client.go:1136-1140` (the Shopify
plan-change behaviour, named as "the cancel trap"), `subscription.go:174-177` (the recency
bound and the stale-trailing-charge case), `subscription.go:177-179` (the zero-timestamp
fallback). None of the three is in an ADR, the implementation log, or any design, and the
commit log (`ed566c0`, `98eda9f`) adds the before-state and the review-item numbering —
useful, not the sole record.

*Corrected 2026-12-16 (review round 1): an earlier draft said these reasons "exist only in
commit messages" and that the commit log was this subsystem's primary source. Both false,
and self-contradicting — "code comments" is listed two paragraphs above as something this
derivation searched. The code was the first place to look and held all three.*

**`docs/developer/07-risk-engine.md` is 112 lines of as-built documentation for exactly this
subsystem.** It documents the ladder, the thresholds, the status overrides, the
truncation-to-int, the annual÷12 and the at-risk predicate accurately. Its three statements
about *which implementation runs* are all wrong (see the centrepiece), and its Gotchas
section — the one place a reason would live — explains the engine's behaviour rather than
the choice between engines. It states rules, never choices: the same pattern the earlier
derivations found.

**`docs/designs/05-risk-and-churn.md` is the opposite failure.** It is a careful,
well-cited document whose central FACT names the wrong function, and whose D1 divergence
describes a real user-visible bug with a mechanism that does not exist. Both earlier reviews
found defects concentrated in confident wrong statements rather than in silence; this one
holds.
</details>

<details><summary>Can two surfaces still disagree? — four ways, and they are not the old ones</summary>

⑩ and ⑪ closed the disagreement between pages reading the same column at the same moment.
Four ways remain, all structural:

1. **Snapshot-sourced vs live-sourced numbers.** Any report reading
   `daily_metrics_snapshot` is reading the risk distribution as of the last snapshot write;
   any report reading `subscriptions` is reading now. `churn_handler.go` mixes them
   deliberately — a live CHURNED count over a snapshot total — and logs when the ratio goes
   out of range rather than reconciling (`docs/designs/05-risk-and-churn.md:45`; D4 is
   `:52`).
2. **The nightly catch-up.** Every 03:00 run replaces today's reconciled snapshot row with a
   charge-recency-only one (ledger-rebuild.md ⑰). The live pages do not move; the Dashboard
   does.
3. **Subscriptions status_sync never reached** (⑨'s Detail) — a subset of rows carries ③'s
   answer while the rest carry ⑥-⑨'s, inside one distribution.
4. **Historical snapshot rows.** `BackfillHistoricalSnapshots` re-derives each past day's
   risk by replaying transactions, so every row before today is charge-recency-only by
   construction. The trend line and the headline are computed by different rules, and only
   the headline's rule knows about cancellation.
</details>

## The reusable core = 6 pieces

Strip LedgerGuard out and this is the shape of any system that derives a health state for
an entity from two sources that can contradict each other.

1. **When a platform signals a lifecycle end, check whether the money agrees.** Providers
   emit terminal events for non-terminal reasons — plan changes, migrations, re-issues. A
   terminal event is a claim; a payment dated after it is evidence. Prefer the evidence,
   and bound how old the evidence may be.
2. **Reconciliation needs a recency bound in the subject's own units.** "Later than the
   event" alone resurrects the long-dead; "within 30 days" alone kills every annual
   contract. The window has to be derived from the entity's billing cycle.
3. **Decide the direction of failure for a missing input, and write it down.** Here an
   unreadable event timestamp fails toward "still a customer". That is the right call for
   this product and the wrong default in general; the only thing that makes it safe is that
   it is stated.
4. **Classify once, persist, and make every reader read.** Not because reading is slow, but
   because a read-time classifier is a second rule, and a second rule is a second answer to
   a question users think has one. The prohibition belongs at the call site as a comment —
   and it is still only a convention until something structural enforces it.
5. **Two functions with the same name and the same doc comment will diverge, and the
   documentation will describe the one that does not run.** The failure is not the
   duplication; it is that the dead copy is the one with the test suite, the design doc,
   the developer guide and the entry in the project directive, because it was first.
6. **Dead code that writes is more dangerous than dead code that reads.** Five of the seven
   rules here are unreached, and four of those are HTTP handlers on an unauthenticated
   route — one wire away from writing four more answers into a column fifteen surfaces
   trust. One of them re-creates, in full, the bug the other six exist to prevent: the fix
   went into the sync path and nobody carried it across to the push path, because the push
   path has never run.

The rule worth copying verbatim: **when two sources disagree about whether a relationship
ended, the one that moved money wins, within a window the relationship itself defines.**

## What this does not include

- **How a subscription row comes to exist at all**, and the ten inference rules behind its
  charge date, interval and price — [`ledger-rebuild.md`](ledger-rebuild.md). ③ consumes
  `ExpectedNextChargeDate`; INFERENCE 6 is where it comes from, and it is derived, not
  reported.
- **Why reconciliation runs before the snapshot** — [`sync-pipeline.md`](sync-pipeline.md)
  ㉒. ⑪ depends on that ordering and does not argue it.
- **The churn, retention and revenue-at-risk reports.** They consume `risk_state` and add
  their own arithmetic — the 0.60/0.25 recovery constants
  (`revenue_at_risk_handler.go:25-28`), the churn-rate clamp, the per-plan renewal split.
  That is the reports layer.
- **Store health scores.** `healthScoreFromRisk` maps the four states onto a percentage for
  the Stores page. A mapping, not a classification, and part of the stores surface.
- **Notifications on risk change.** `sendRiskChangeNotification` fires from the webhook
  paths only (⑭-⑰), so in practice it never fires. What the notification scheduler sends
  instead is its own subsystem.
- **Tenant isolation.** Every handler named here resolves its app through
  `resolveAppFromRequest`; whether that checks org ownership is the auth-and-tenancy
  derivation, not this one.
- **Whether 30/60/90 are the right numbers.** They are product policy, hardcoded, never
  calibrated, and `docs/designs/05-risk-and-churn.md` D3 records that the recovery
  constants beside them were never validated either. This chain explains which rule applies
  them, not whether they are correct.
- **Any check that the distribution is plausible.** Nothing compares one sync's risk
  distribution to the previous one, alerts on a mass reclassification, or counts how many
  subscriptions a sync moved between states. The 718→1,057 jump was found by a human
  reading a page.
