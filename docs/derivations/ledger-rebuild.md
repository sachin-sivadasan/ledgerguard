# Ledger rebuild

Verified against ledgerguard@9ae472e, 2026-12-16.
Re-verified against ledgerguard@de15eef, 2026-12-24.

> **Two steps changed their conclusions, 2026-12-24.**
> - **⑰'s ⚠ is falsified.** It says the 03:00 catch-up enqueues `transaction_sync` +
>   `event_sync` only, so "every night ⑮ overwrites today's row with the
>   all-time-revenue, unreconciled, per-domain variant, and nothing puts it back until the
>   next full sync." **ADR-059 replaced that with ONE orchestrated `full_sync` per app**
>   (`daily_catchup_scheduler.go:170-192`), which runs the waves in order — transactions,
>   then `status_sync`, then `snapshot_sync` — so the nightly run now ends with the
>   reconciled value, not the unreconciled one. The nightly degradation this step warns
>   about no longer happens.
> - **⑱'s ⚠ was half right, and the better half is now the whole answer (ADR-062, F92).**
>   It says *"Never delete — permanent audit trail (CLAUDE.md §9) is true of DELETE and
>   false of the value"*. The second clause was correct and is the reason §9 was rewritten.
>   The first clause was **not**: `ResetAppData` deletes the rows by `app_id`
>   (`admin_repository.go:238-245`) and `app_id`'s `ON DELETE CASCADE` deletes them again,
>   so "true of DELETE" was true of neither. §9 now calls the table a **derived cache** and
>   the DR plan was corrected with it — it had listed the snapshot history as a permanent
>   accepted loss, mourning a table that a re-sync rebuilds.
>
>   The step's own insight — *"there is no history of the history"* — survives intact and is
>   now the documented position rather than a complaint about one. What it did not reach:
>   the replay is **not** value-identical to what was there, because `RefreshTodaySnapshot`
>   writes today's row from the status-reconciled subscriptions and a later replay reverts it
>   to charge-recency-only. That is the fourth loss class in `durability-and-recovery.md`'s
>   terms, and `TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays` pins the part
>   that is reproducible.
>
>   *Corrected before publishing, 2026-12-24.* A first draft said "history carries the
>   timing-derived risk, always." Too absolute. The backfill's loop bound is the **latest
>   transaction date**, not today (`ledger_service.go:394`, `:403`), so a reconciled day is
>   reverted only once a transaction dated on or after it exists. Charges are monthly, so the
>   most recent days — exactly where reconciliation matters — typically keep their corrected
>   values until the next charge lands, and are then reverted in a block. **The series is a
>   mix of the two derivations, not uniformly one**, which is a worse story than "always
>   timing", not a better one: you cannot tell by looking at a row which rule produced it.

> **Partly superseded, 2026-12-21.** This chain predates ADR-054 and migrations 000048 and
> 000049. Steps **⑨, ⑪, ⑫, ⑬ and ⑭, and the whole centrepiece** ("How many subscriptions does
> this app have?") describe a system that no longer exists:
> - **⑨** — the storage key is now `(app_id, myshopify_domain)`, not the Shopify GID, which
>   Shopify re-mints on every plan change. See `identity-and-keys.md` ⑨–⑩.
> - **⑪** — `DeleteByAppID` then an upsert loop is now one transactional `ReplaceForApp`
>   (upsert, then prune by domain). F10 closed.
> - **⑫** — transactions were globally keyed on `shopify_gid`; migration 000048 fixed that, so
>   this step's ⚠ is no longer live. F4 closed.
> - **⑬** — its ⚠ says "every sync changes both" the row's uuid and `created_at`. False for a
>   surviving row: both are held out of the upsert's SET list. ⑩'s need-line is weakened the
>   same way, though its ADD stands.
> - **⑭** — the cascade that destroyed `subscription_events` is closed. F3 fixed.
> - **The centrepiece** — all four of its grain points now coincide, so the collapse mechanism
>   it describes cannot occur. Its "90 rows" figure is history, not a current symptom.
>
> Also: ⑧'s need says "the domain is permanent". It is not, and the first version of this note
> replaced that with "it survives the four key-moving events" — **wrong in the same direction,
> corrected 2026-12-21.** The domain survives **three** of the four: a plan change, an
> uninstall-then-reinstall, and a cancel-then-resubscribe all leave `myshopify_domain`
> untouched (Shopify re-mints the AppSubscription GID at each, which is the asymmetry ⑧ is
> reaching for). The one it does **not** survive is a **shop rename**, which is the whole
> reason `identity-and-keys.md` ⑫ exists: Shopify issues a new `myshopifyDomain`, the stored
> transactions keep the old one until a sync re-fetches them, and the rebuild then groups one
> store under two domains — so the subscription **splits into two rows** until a human
> triggers a full sync. The same rename changes `stable_domain_key` (⑧'s own ADD, derived from
> the domain) and orphans the `shops` row. See `identity-and-keys.md` ⑫ (`:160-168`) and its
> *"The four events that move a key"* table, which gives the per-table consequence of each.
> A fifth event — an app row deleted and re-created — is not a merchant action and moves
> `app_id` itself; that table's note below it covers it.
>
> **Also superseded, and further from this note than a reader will look.** The steps above are
> not the whole of it:
> - **⑰'s second ⚠ (`:420-424`)** — "today's row is counted on the storage grain and every
>   earlier row on the derivation grain" is dissolved with the centrepiece: the two grains now
>   coincide, so there is no grain divergence for ADR-045's "the trend line's last point may
>   sit slightly above/below the headline" to be. The symptom may still be real, but its cause
>   is the other two differences between writes 2 and 3 — the revenue window (midnight vs now)
>   and whether statuses were reconciled — not the grain.
> - **⑰'s third ⚠ (`:425-430`)** — same dissolution, narrower. The nightly catch-up does still
>   overwrite today's reconciled row with ⑮'s, and that row is still **all-time-revenue and
>   unreconciled**; it is no longer a **per-domain** variant of a per-GID row, because both are
>   per-domain. Two of the three adjectives survive.
> - **⑧'s ⚠ (`:260-261`)**, "its only live use is as ⑨'s fallback" — *judged, 2026-12-21: the
>   fact survives and the phrasing does not.* `stable_domain_key` is still the fallback **value**
>   for `ShopifyGID` when a charge carries no `chargeId` (`ledger_service.go:251-254`), and
>   `shopify_gid` is still a column in the upsert's SET list — so there is something to fall
>   back into. But ⑨'s GID is no longer a **key**, so "⑨'s fallback" now reads as "the fallback
>   storage key", which is exactly the error `identity-and-keys.md` ⑮ records itself for having
>   borrowed from this step. Read it as: the fallback value for a mutable attribute nothing
>   keys on. Nothing reads the column itself (`identity-and-keys.md:311`, still true).
> - **Detail toggle "What the rebuild throws away on every run" (`:719-741`)** — superseded in
>   full. All three of its "three things die with each `DeleteByAppID`" are what this branch
>   closed: `subscription_events` survive (F3), `subscriptions.id` survives, and
>   `subscriptions.created_at` survives — all three because `id` and `created_at` are held out
>   of the upsert's SET list and there is no `DeleteByAppID` in the path. Only the `plan_name`
>   paragraph still holds.
> - **Detail toggle "⑪ — what a reader sees mid-rebuild" (`:570-610`)** — superseded in full.
>   `ReplaceForApp` opens a transaction (`subscription_repository.go:105-132`, `pool.Begin` at
>   `:106`), so "the transactional boundary is one statement", the 3001-boundary arithmetic,
>   the partial-set reads and "`pool.Begin` appears exactly twice in the whole backend" are all
>   false. `docs/designs/06-sync-pipeline.md`'s D3 ("wrap in a txn?") is answered, and the
>   `PlanLabelRepository.ReplaceAll` counter-example is now the pattern rather than the
>   contrast.
> - **Detail toggle "⑮ ⑯ ⑰ — today's snapshot row has three authors" (`:612-662`)** — partly.
>   The three writers, their three revenue windows, the last-writer-wins and the recorded-and-
>   wrong ADR-032 premise all stand. One sentence does not: the catch-up no longer "replaces a
>   reconciled, trailing-30-day, **per-GID** row with an unreconciled, all-time-revenue,
>   **per-domain** one" — both rows are per-domain.
> - **Detail toggle "Where the reasons were looked for…" (`:543-568`)** — its closing paragraph
>   only. `docs/developer/06-ledger-rebuild-engine.md:118`'s gotcha, *"subscription UUIDs change
>   on every sync"*, is now false for a surviving row, and the paragraph's point — that
>   `subscription_events` is the warning's own case, one table away — no longer bites. The FK
>   and its `ON DELETE CASCADE` are still in the schema (`migrations/000023:5`); nothing deletes
>   the parent row any more, so the cascade no longer fires on a sync.
> - **The reusable core, piece 1 (`:748-751`)** — "subscriptions are deleted and rebuilt" is no
>   longer what happens; they are upserted and pruned in one transaction. The *lesson* (the raw
>   stream is the system of record, the derived entity is a cache) is unaffected. Pieces 5 and 6
>   are both now fixed in this repository rather than open, which is the better reason to keep
>   them.
>
> Everything else in this chain — the ten inference rules, what "price" means, the three
> snapshot writers and their windows, the backfill's shape, the two meanings of MRR, the four
> dead carrier fields — still holds, and `durability-and-recovery.md` extends the snapshot half.

**This chain explains how a flat stream of Shopify Partner API transactions becomes the
`subscriptions` table and the `daily_metrics_snapshot` series that every number in the
product is read from — and why ten separate inference rules about Shopify's data sit
between the two, only two of which have a recorded reason.** If you read one section, read
*"How many subscriptions does this app have?"* — the rebuild counts on one grain and stores
on another, and both answers are in the product at once.

This chain starts where the sync pipeline's `transaction_sync` processor calls
`RebuildFromTransactions` (`transaction_processor.go:130-134`). How a job gets there — the
queue, the locks, the three waves, crash recovery — is
[`sync-pipeline.md`](sync-pipeline.md) and is not re-derived here. That chain's ⑤ Detail
depends on this one: the pipeline has no dequeue-time duplicate check, and what makes a
double-run harmless is ⑪–⑬ below.

```
① WANT: a partner sees which of their stores are paying them, and how much
        └─ need: the Shopify Partner API exposes no "subscriptions" collection — the only
                 per-store billing truth it returns is a transaction stream, so every
                 subscription must be DERIVED from transactions
           ⟹ ADD: LedgerService.RebuildFromTransactions — load the app's entire stored
                  transaction history, derive subscriptions, write them
                  backend/internal/domain/service/ledger_service.go:78-157
                  called from internal/infrastructure/queue/processors/
                  transaction_processor.go:130-134 and from
                  internal/application/service/sync_service.go:204-208 (direct path)
                  ⚠ "Entire history" = from SyncHistoryStart, a hardcoded 2010-01-01 floor
                    (ledger_service.go:21-29, :81). ADR-046 records why a fixed early floor
                    rather than the app's first install: deriving it is circular.

② WANT: the derived list has one row per paying customer
        └─ need: a key in the transaction stream that identifies "a customer"
           ⟹ ADD: groupTransactionsByDomain — group on tx.MyshopifyDomain
                  ledger_service.go:96, :160-166
                  ⚠ INFERENCE 1 of 10: a myshopify domain IS a customer. Reason unrecorded.
                    The transaction also carries ShopifyShopGID and SubscriptionGID; either
                    was available as the grain. This choice is the centrepiece below —
                    it is not the grain the row is then STORED on (⑨).
                  ⚠ A transaction whose Shopify node has no shop groups under the empty
                    string (shopify_partner_client.go:699-707), and nothing filters it.
                    Unlike ③'s dead default, this one is REACHABLE: all five fetched
                    fragments select `shop` (:510-570), but the parser treats it as
                    nullable and the comment names ReferralTransaction (:699). Any fetched
                    sale with a deleted or withheld shop lands in the "" bucket — and only
                    becomes a subscription if one of its charges is RECURRING (③).

③ WANT: a store that only ever bought a one-off add-on is not counted as a subscriber
        └─ need: a membership test that distinguishes recurring billing from any other charge
           ⟹ ADD: the recurring filter — collect ChargeTypeRecurring txs, return nil for the
                  store if there are none
                  ledger_service.go:194-205
                  ⚠ INFERENCE 2: charge type is read off the GraphQL __typename —
                    AppSubscriptionSale=RECURRING, AppUsageSale=USAGE, AppOneTimeSale=ONE_TIME,
                    AppSaleAdjustment/AppSaleCredit=REFUND
                    (external/shopify_partner_client.go:770-789). Reason recorded for the
                    adjustment/credit pair only (:779-785, the signed-payout note).
                  ⚠ INFERENCE 3: "subscriber" = has at least one recurring charge ever —
                    there is no end bound, so a store last billed in 2019 is still a
                    subscription row today. Partially recorded: migration 000043's comment
                    and ADR-044 state the companion assumption ("a subscription starts at its
                    first recurring charge, not a preceding one-time/usage charge"); nothing
                    records why membership never expires.
                  ⚠ inferChargeType's default branch returns RECURRING (:787). It is
                    unreachable for an unknown __typename, because parseTransaction rejects
                    any node without an `app` field first (:696-698) and `app` is only
                    selected inside the five known fragments (:510-570). Dead, not dangerous.

④ WANT: each paying store shows what it pays
        └─ need: a single price per store, chosen from many charges of possibly differing
                 amounts
           ⟹ ADD: basePriceCents = the LAST recurring charge's GrossAmountCents, falling
                  back to NetAmountCents when gross is 0
                  ledger_service.go:207-227 (lastRecurring at :208, price at :224-227)
                  ⚠ INFERENCE 4: "price" means the most recent gross charge, not a plan
                    price. A merchant mid-upgrade, on a prorated charge, or on a partial
                    first period shows that charge as their price until the next one. The
                    code comment says WHAT ("what customer pays", :222-223). No ADR records
                    why last-charge. Reason unrecorded — but the CONSEQUENCE is documented
                    at length, see below.
                  ⚠ Corrected 2026-12-16 (review round 1): an earlier draft said no one had
                    considered the alternative. future.md:147 is a dedicated P2 entry naming
                    the rule, its two failure modes (a mid-cycle upgrade stores a prorated
                    partial, $77.48; a refund/adjustment sub stores a NEGATIVE price), the
                    damage (~68 price tiers where 7 are real) and the fix — "derive the
                    recurring price from the modal / most-recent FULL (non-prorated)
                    recurring charge". docs/REPORTS.md:223 documents the display-side
                    "Other (N tiers)" collapse that exists because of it. So the rule is
                    known-wrong and scheduled, not unexamined.
                  ⚠ CHOICE, not forced: gross is the merchant's payment; net is the
                    developer's receipt. MRR is therefore merchant-paid, while the Earnings
                    surfaces are net. The distinction IS recorded — DATABASE_SCHEMA.md:97
                    ("Subscription price (what customer pays)" vs "Net revenue (after
                    Shopify's cut)") and docs/developer/06-ledger-rebuild-engine.md:121 —
                    but as a definition, never as a choice between two candidate MRRs.
                  ⚠ **Fixed 2026-12-30 (F16/F30, user-visible-defects Task 4).** The
                    "known-wrong and scheduled" rule above is now built, close to as
                    future.md:147 specified it: basePriceCents is
                    `modalRecurringPriceCents(recurringTxs)` — the MOST FREQUENT positive
                    recurring-charge amount (not "most-recent FULL" — frequency, not
                    recency, since a recency rule still picks the wrong amount for a store
                    whose MOST RECENT full charge isn't its typical one).
                    future.md's second failure mode (a negative price from a refund/
                    adjustment sub) is handled: non-positive amounts are never candidates;
                    an all-non-positive history falls back to the last charge's own amount
                    rather than inventing a positive one. `plan_label.go`'s `planKey`
                    (F30, which keys on this same value) needed no change — fixing the
                    source fixed the label for free. The display-side "Other (N tiers)"
                    collapse (docs/REPORTS.md:223) stays as a safety net for the narrower
                    remaining cases (all-non-positive history, a brand-new single-charge
                    store with no "mode" yet).
                  ⚠ **Corrected 2026-12-30, same day — the tie-break above was wrong.**
                    "Ties broken toward the more recent occurrence" reintroduces this exact
                    finding whenever a store has exactly TWO recurring charges (frequency
                    ties 1-vs-1 by construction) and the second, more recent one is a
                    mid-cycle proration — the single most common real shape, not an edge
                    case. The Partner API has no field distinguishing a partial-period
                    charge from a full one, so the tie is now broken toward the HIGHER
                    amount instead (a proration is bounded below the full price it is a
                    fraction of). Documented failure mode: a genuine downgrade billed once
                    at its new, lower price reads as the old higher price for one more
                    cycle — self-healing, and the accepted cost of this direction. See
                    `modalRecurringPriceCents`'s doc comment in `ledger_service.go`.

⑤ WANT: an annual payer and a monthly payer are comparable in one MRR number
        └─ need: a billing period per subscription, and a normalisation to months
           ⟹ ADD: detectBillingInterval — average gap between recurring charges, >180 days
                  ⇒ ANNUAL — plus MRRCents dividing annual by 12
                  ledger_service.go:211-219, :296-314
                  entity/subscription.go:206-211
                  ⚠ INFERENCE 5: the gap between charges IS the billing interval, and 180
                    days is the split. A single charge defaults to MONTHLY (:297-299). A
                    store that lapsed for five months and came back has an average gap that
                    can cross 180 and silently become ANNUAL, cutting its MRR by 12.
                    The RULE is documented — ledger_service.go:309 ("If average is closer
                    to 365 than 30, it's annual"),
                    docs/developer/06-ledger-rebuild-engine.md:120 and
                    IMPLEMENTATION_LOG.md:845-848. Why 180 specifically, and why an average
                    rather than the latest gap or the modal gap: unrecorded.
                  ⚠ Corrected 2026-12-16 (review round 1): an earlier draft said "the only
                    comment is // Default", which is false — the threshold carries its own
                    explanatory comment one line above the branch.
                  ⚠ The preferred source is tx.BillingInterval (:212-219) and NOTHING EVER
                    SETS IT. See the Detail toggle "the four dead carrier fields": the
                    pattern detector is not the fallback, it is the only path.
                  ⚠ Annual MRR is integer division (entity/subscription.go:207-208):
                    a $1200/yr sub contributes $100.00, a $1199/yr sub $99.91 —
                    truncation, not rounding.

⑥ WANT: a partner can see that a payment is late
        └─ need: an expected date for the next charge, derived from the last one
           ⟹ ADD: UpdateFromRecurringCharge — LastRecurringChargeDate = last charge date,
                  ExpectedNextChargeDate = that + one interval
                  entity/subscription.go:74-83, valueobject/billing_interval.go:25-33
                  ledger_service.go:282
                  ⚠ INFERENCE 6: billing recurs exactly one calendar interval after the
                    last charge. Shopify's own period end would be authoritative and the code
                    prefers it when present (ledger_service.go:284-287) — but
                    SubscriptionPeriodEnd is one of the four dead carrier fields, so the
                    derived date is always the one used. Reason unrecorded.

⑦ WANT: a lapsed payer is visibly lapsed, not just "a row with an old date"
        └─ need: the lateness is turned into a stored state at rebuild time, because read
                 handlers are forbidden from re-deriving it
           ⟹ ADD: sub.ClassifyRisk(now) on every rebuilt subscription, persisted in
                  risk_state
                  ledger_service.go:290, entity/subscription.go:87-119
                  ⚠ INFERENCE 7: at rebuild time, risk is charge recency ONLY. The rebuild
                    calls the ENTITY classifier (entity/subscription.go:87), not
                    domain/service/risk_engine.go:24, which is status-aware and
                    short-circuits on terminal status. BOTH carry the identical comment
                    "This is the authoritative risk classification per CLAUDE.md"
                    (subscription.go:86, risk_engine.go:11). The code claims authority
                    twice and records no choice between them.
                  ⚠ Corrected 2026-12-16 (review round 1): an earlier draft said the two
                    "differ, deliberately". The repo says the opposite — future.md:155
                    files the split as P2 debt slated for DELETION ("delete
                    RiskEngine.ClassifyRisk/ClassifyAll so there's ONE rule", noting
                    CLAUDE.md §13's canonical rule "is already out of step with the
                    implementation"); PROD_TEST_TRACKER.md:49 and :90 record the divergence
                    it caused (1,076 vs 1,061). What is unrecorded is narrower and still
                    load-bearing: why the REBUILD writes with the entity rule. The
                    reconciling rule and the cancel trap are the risk derivation.
                  ⚠ INFERENCE 8: a store with no status in its transactions is ACTIVE
                    (ledger_service.go:238-242). SubscriptionStatus is the third dead carrier
                    field, so EVERY subscription leaves the rebuild as ACTIVE, and the
                    ACTIVE+future-date branch of ClassifyRisk (:89-94) is the only one that
                    can fire before the days-past-due maths. Reason unrecorded.
                  ⚠ Read handlers are told in comments not to re-run the engine (RISK-1b:
                    handler/risk_handler.go:52-58, handler/store_handler.go:59). The
                    persisted value is the contract.

⑧ WANT: a store that uninstalled and reinstalled is recognisable as the same store
        └─ need: an identifier derived from something Shopify does not reissue — the domain
                 is permanent, the subscription GID is not
           ⟹ ADD: StableDomainKey = "lg_sub_" + UUIDv5(DNS, myshopify_domain), computed
                  before any Shopify identifier is consulted
                  ledger_service.go:230, assigned at :257; column from migration 000035
                  ⚠ Recorded in full — ADR-031, including why SHA1 ("for compactness, not
                    security") and the reinstall problem it answers.
                  ⚠ Built, stored, and read by NOTHING: ADR-031 says it "enables future
                    churn-return analysis". Its only live use is as ⑨'s fallback.

⑨ WANT: the same store updates its row on the next sync instead of appearing twice
        └─ need: a storage key for a derived object Shopify never names as an object
           ⟹ ADD: ShopifyGID = the last recurring charge's chargeId (the AppSubscription
                  GID), falling back to ⑧'s key when the charge carries none
                  ledger_service.go:232-236
                  ⚠ INFERENCE 9: the chargeId on a sale IS the subscription's identity.
                    Recorded — ADR-031 ("mapped from Partner API chargeId field on
                    AppSubscriptionSale transactions"). This key, not the domain ② grouped
                    on, is what the row is stored under, and the two disagree. Centrepiece.
                  ⚠ Step order follows the code: the hash is computed at :230, before the
                    GID is read at :233 — so ⑧ genuinely precedes ⑨ rather than being its
                    afterthought.

⑩ WANT: reports can say when a subscription started
        └─ need: a start date sourced from the transactions, because the only date the
                 subscription record otherwise carries is CreatedAt — which
                 entity.NewSubscription sets to time.Now() on every build
                 (entity/subscription.go:55, :68), so it is an ingestion timestamp and
                 never a business date
           ⟹ ADD: ActivatedAt = MIN over recurring txs of (CreatedDate, falling back to
                  TransactionDate), plus Subscription.StartDate() for readers
                  ledger_service.go:259-276, entity/subscription.go:26-43
                  migration 000043 backfills the same expression
                  ⚠ Recorded in full — ADR-044, including the two rejected alternatives
                    (repurpose created_at; derive per report) and the three reports that were
                    broken by using created_at.
                  ⚠ INFERENCE 10, inside it: the first recurring charge IS the start. A
                    trial that converted months later starts at conversion, not at install.
                    ADR-044 states the rule; it does not state why first-charge over
                    first-install-event.

⑪ WANT: re-running a sync yields the state the data implies, with no stale rows left behind
        └─ need: rows that the current transaction set no longer implies must disappear,
                 and an upsert alone cannot remove them
           ⟹ ADD: subRepo.DeleteByAppID before the per-subscription upsert loop
                  ledger_service.go:103-115
                  persistence/subscription_repository.go:157-161 (plain DELETE, hard)
                  ⚠ CHOICE, not forced: a per-row diff, or a soft-delete sweep, would have
                    the same effect without the window. ADR-002 chose "full rebuild over
                    incremental" for determinism and auditability and lists the compute cost;
                    it does not discuss the delete's transactional shape. Design
                    docs/designs/06-sync-pipeline.md:55 ("D3. Rebuild is not transactionally
                    atomic") flags it as the backfill's HIGHEST-PRIORITY open question, with
                    "wrap in a txn?" unanswered. Reason unrecorded; see Detail.
                  ⚠ The DELETE ignores deleted_at, so SoftDeleteByAppID / FindDeletedByAppID
                    / RestoreByID (subscription_repository.go:489-539) are hard-deleted out
                    from under themselves. Nothing calls them — they are unreachable today.

⑫ WANT: one app's rebuild never silently destroys another app's subscriptions
        └─ need: the upsert's conflict target names the tenant, not just the Shopify GID
           ⟹ ADD: ON CONFLICT (app_id, shopify_gid), backed by a UNIQUE (app_id, shopify_gid)
                  constraint
                  persistence/subscription_repository.go:36
                  backend/migrations/000045_subscription_gid_unique_per_app.up.sql
                  ⚠ Recorded in unusual detail — ADR-048 names the observed loss: app
                    a4d7dfd1… was missing 88 long-lived paying stores whose GIDs were held by
                    another app row, with no error, under a "completed" sync.
                  ⚠ The SAME bug is still live on transactions. Upsert and UpsertBatch both
                    use ON CONFLICT (shopify_gid) with no app_id in the target
                    (transaction_repository.go:40, :108) and both SET app_id = EXCLUDED.app_id
                    (:41, :109), which ADR-033 added deliberately for app re-creation. Two
                    apps sharing a transaction GID therefore steal rows from each other on
                    each sync. ADR-048's consequences record it as "separate follow-up
                    (tracked)"; it has not been done.

⑬ WANT: two runs over the same transactions produce the same rows, so a duplicate sync is
        harmless
        └─ need: nothing in the derivation depends on iteration order of a map or of the
                 fetch
           ⟹ ADD: two sorts — subscriptions by myshopify_domain, each store's transactions
                  by TransactionDate ascending
                  ledger_service.go:179-182 ("Sort for deterministic output"), :189-192
                  pinned by TestLedgerService_RebuildFromTransactions_Deterministic
                  (ledger_service_test.go:408)
                  ⚠ Determinism holds for the DERIVATION, not for the ROW. Each rebuild calls
                    entity.NewSubscription, which mints a fresh uuid.New() and sets
                    CreatedAt = time.Now() (entity/subscription.go:55-70), so every sync
                    changes both. ADR-044 exists because of the CreatedAt half; the ID half
                    has a consequence of its own (⑭).
                  ⚠ `now` is a parameter, but the three timestamp writes inside the entity
                    call time.Now() directly (subscription.go:55 via NewSubscription,
                    :82, :118) — so a rebuild is reproducible in its outputs and not in
                    its metadata.

⑭ WANT: the lifecycle history of a subscription survives, for churn analysis and audit
        └─ need: those rows outlive the subscription rows ⑪ replaces — so their identity
                 cannot be a foreign key to a row the rebuild deletes and re-creates
           ⟹ ADD (NOT BUILT — the opposite is built): subscription_events.subscription_id is
                  `REFERENCES subscriptions(id) ON DELETE CASCADE`
                  (migrations/000023_create_subscription_events_table.up.sql:5), its own
                  header calling it "all state transitions for churn analysis and auditing".
                  ⑪'s DELETE therefore cascades the entire event history away on EVERY sync,
                  and ⑬'s fresh uuid means a re-inserted row cannot reclaim it. The webhook
                  service writes four kinds of these events
                  (application/service/webhook_service.go:186, :247, :315, :387) from the
                  five live Shopify webhook routes (router.go:108-117), and the chat
                  GraphQL layer reads them (chat/graphql/resolver.go:16). There is no step
                  that preserves them. No ADR, no comment, no future.md entry mentions
                  the cascade. Found during this derivation; unrecorded everywhere.

⑮ WANT: the dashboard answers "what is my MRR" without summing every transaction per request
        └─ need: the KPIs are computed once at write time and stored
           ⟹ ADD: MetricsEngine.ComputeAllMetrics over the rebuilt list, upserted as one
                  daily_metrics_snapshot row
                  ledger_service.go:147-154, domain/service/metrics_engine.go:87-130
                  ⚠ The snapshot is computed from the IN-MEMORY rebuilt slice (:149,
                    `subscriptions`), never re-read from the table it was just written to.
                    This is the grain split — centrepiece.
                  ⚠ It is also passed the FULL `transactions` slice (:149), so this row's
                    usage_revenue_cents and total_revenue_cents are ALL-TIME sums, while ⑯
                    and ⑰ write the same columns as trailing-30-day sums. Three writers, two
                    meanings, last-writer-wins. The entity comment still says "(12-month
                    window)" (entity/daily_metrics_snapshot.go:17) and is stale.
                  ⚠ Guarded by `s.snapshotRepo != nil` (:148), wired only if snapshotRepo is
                    non-nil at boot (main.go:257-259, :757-759). Start without it and the
                    rebuild succeeds while the whole Dashboard stays empty, silently.

⑯ WANT: a partner who connects today sees a trend line over their whole history, not a
        single point
        └─ need: one snapshot per past day, each derived from the transactions known as of
                 that day
           ⟹ ADD: BackfillHistoricalSnapshots — walk day by day from the earliest transaction,
                  re-running the same rebuild over the cumulative slice
                  ledger_service.go:347-409
                  called from internal/infrastructure/queue/processors/
                  snapshot_processor.go:79 (Wave 3) and from
                  internal/application/service/sync_service.go:222 on the direct path
                  ⚠ Why it is its OWN job type is recorded in full — ADR-021: progress
                    visibility, independent re-run after a metrics fix, single
                    responsibility. But ADR-021 puts snapshot_sync in WAVE 2
                    (DECISIONS.md:464) and the code runs it in Wave 3; the decision record
                    is stale on the placement, and only the code comments carry the Wave-3
                    reason (⑰).
                  ⚠ The per-day sub list comes from `allTxsSoFar`, which only grows
                    (:366, :377-380), so total_subscriptions is monotonic BY CONSTRUCTION:
                    a store can never leave the series, only change risk bucket. Recorded —
                    future.md:393 names the cumulative slice first and the ACTIVE
                    short-circuit second, which is what the code shows.
                  ⚠ Corrected 2026-12-16 (review round 1): an earlier draft claimed
                    future.md attributed the monotonicity to the short-circuit ALONE and
                    that the code disagreed. It names both. No disagreement exists.
                  ⚠ Each day's REVENUE window excludes that day: filterTransactionsInRange
                    ends at `snapshotDate`, which is midnight (:376, :392-393, :440-448),
                    while the day's SUBSCRIPTION list includes everything up to 23:59:59.999
                    (:376-380). One row, two different cut-offs. Only the midnight half is
                    noted anywhere (:427-429).

⑰ WANT: today's dashboard number agrees with the Subscriptions and Risk pages
        └─ need: today's row is recomputed AFTER status reconciliation, from what was
                 actually persisted
           ⟹ ADD: RefreshTodaySnapshot — re-read subscriptions from the table, recompute,
                  overwrite today's row
                  ledger_service.go:411-437 (subs re-read at :423, 30-day tx window at :430)
                  snapshot_processor.go:84-90, and sync_service.go:232-238 on the direct path
                  ⚠ Reason recorded at both ends and in the wave order — RISK-1 convergence
                    (ledger_service.go:411-416, snapshot_processor.go:84-87). The wave
                    argument is the sync-pipeline derivation's ㉒.
                  ⚠ This is the ONLY snapshot write that reads persisted state. So today's
                    row is counted on the storage grain and every earlier row on the
                    derivation grain — ADR-045's "the trend line's last point may sit
                    slightly above/below the headline" is this, and the ADR records it as a
                    deferred trade-off.
                  ⚠ It runs only when snapshot_sync runs. The 03:00 daily catch-up enqueues
                    transaction_sync + event_sync only (internal/application/scheduler/
                    daily_catchup_scheduler.go:137-146, ADR-032 item 3), so every night
                    ⑮ overwrites today's row with
                    the all-time-revenue, unreconciled, per-domain variant, and nothing puts
                    it back until the next full sync.

⑱ WANT: a day's snapshot is never duplicated and never lost
        └─ need: a write that is safe to repeat for the same (app, day)
           ⟹ ADD: ON CONFLICT (app_id, date) DO UPDATE on both the single and batch paths
                  persistence/daily_metrics_snapshot_repository.go:30-41, :108
                  batch chunked at 50 (:66-78)
                  ⚠ Corrected 2026-12-24 (ADR-062, F92). This read: '"Never delete —
                    permanent audit trail" (CLAUDE.md §9) is true of DELETE and false of
                    the value.' The second clause was right and is why §9 was rewritten.
                    The first was wrong — ResetAppData deletes these rows by app_id
                    (admin_repository.go:238-245) and app_id's ON DELETE CASCADE deletes
                    them again. The table is a DERIVED CACHE: DO UPDATE overwrites in
                    place, every sync replays the whole series, and losing it costs a
                    re-sync. There is still no history of the history — that part stands,
                    and is now the documented position rather than an objection to one.
                  ⚠ And the replay is not value-identical. RefreshTodaySnapshot writes
                    TODAY's row from the status-reconciled subscriptions; a later replay
                    reverts it to charge-recency-only, because the replay has no status to
                    classify on. The revert is NOT immediate: the backfill loops to the
                    latest TRANSACTION date, not to today (ledger_service.go:394, :403), so
                    a reconciled day survives until a transaction dated on or after it
                    exists — then everything up to that date reverts in a block. The series
                    is therefore a MIX of the two derivations and a row does not say which
                    rule produced it.

CONSUMER: everything that shows a number. The Dashboard reads daily_metrics_snapshot
          (metrics_aggregation_service.go, per docs/designs/04-dashboard-kpis.md:16); the
          Subscriptions, Risk and Stores pages read the subscriptions rows and their
          PERSISTED risk_state, under an explicit instruction not to re-derive it
          (handler/risk_handler.go:52-58, handler/store_handler.go:59); the reports layer
          keys cohorts and net-new off Subscription.StartDate() (ADR-044); the Revenue API's
          CQRS read model is rebuilt from the same ledger immediately after
          (transaction_processor.go:137-142). Nothing reads LedgerRebuildResult's own totals
          except the direct sync path, which returns them in its SyncResult
          (sync_service.go:208-209, :259-266) — the queue path discards the result
          (transaction_processor.go:131).
```

## "How many subscriptions does this app have?"

The rebuild counts on one grain and stores on another, and both answers are live in the
product. There are **two grains, appearing at four points**:

| Point | Code | Grain |
|---|---|---|
| The rebuilt in-memory list | `groupTransactionsByDomain` (ledger_service.go:160-166) | one per **myshopify_domain** |
| Historical snapshot rows | backfill passes the in-memory list (:389, :395) | one per **myshopify_domain** |
| The `subscriptions` table | `ON CONFLICT (app_id, shopify_gid)` (subscription_repository.go:36) | one per **(app, shopify_gid)** |
| Today's snapshot row, after Wave 3 | `RefreshTodaySnapshot` re-reads the table (:423) | one per **(app, shopify_gid)** |

They differ because `ShopifyGID` is the last recurring charge's `chargeId` (⑨), and two
domains can carry the same one — a store renamed, a dev-to-prod move, a reinstall, or
repeated GIDs in the Partner API data. When they do, the second `Upsert` in the loop does
not insert; it UPDATES the first store's row. **One of the two stores vanishes from the
table and neither is reported as lost.** A domain whose charges carry no `chargeId` falls
back to the per-domain hash (⑧), is unique by construction, and never collapses.

The surviving row is a chimera, and the reason is in the SET list. `myshopify_domain` is
**not** one of the fourteen columns `DO UPDATE` writes (`subscription_repository.go:36-50`),
but `shop_name`, `base_price_cents`, `activated_at`, `risk_state` and `stable_domain_key`
all are. So the row keeps store A's domain while carrying store B's price, name, start date,
risk — and a `stable_domain_key` that is the SHA1 of **B's** domain, contradicting A's own
`myshopify_domain` in the same row. Nothing detects the contradiction, because ⑧'s key has
no reader (its only live use is as ⑨'s fallback). `id` is absent from the SET list too, so
the surviving row keeps store A's primary key — which is why ⑭'s cascade and this collapse
are the same defect seen from two sides: the only stable handle on a subscription is one
the rebuild either replaces or silently reassigns. Which store contributes which half is not
arbitrary: ⑬ sorts by domain before the loop, so the row shows the alphabetically-FIRST
domain and the alphabetically-LAST store's data. Deterministic, and wrong the same way
every time.

**Measured, in this repository's own record:** `future.md:387-398` records app
`a4d7dfd1…` at **1016** subscriptions in the Jul-29 snapshot against **926** live rows — a
90-row gap, DB-confirmed, churn ruled out. ADR-045 moved the Active Customers *headline* off
the snapshot and onto the live count as a workaround, explicitly leaving "the trend line and
every other snapshot-sourced number (MRR trend, Risk counts)" over-counting. The grain
decision itself — `future.md`'s Option A (dedupe by GID before metrics) versus Option B
(make the UNIQUE key `(app_id, stable_domain_key)`) — is marked **DEFERRED** and is still
open at this sha.

**Two cautions for anyone acting on that entry.** Its line citations are stale: it cites
`ledger_service.go:156` for `rebuildSubscriptions` (now `:169` — `:160` is
`groupTransactionsByDomain`), `:133` (now `:149`) and `:379` (now `:395`). And it
lists "two writers for today's snapshot"; there are now **three** — ⑰ was added on
2026-08-01 (`4636172`, the RISK-1 fix), after the entry was written. The third writer is why
today's row sits on the storage grain while yesterday's sits on the derivation grain, which
is a *new* discontinuity the entry does not describe.

**Stated as what it means:** a snapshot count and a live count are not two measurements of
one quantity that have drifted. They are two different quantities — "stores that paid you
recurringly" and "subscription GIDs we could store" — and no amount of resyncing will make
them equal.

## Detail

<details><summary>⑤ ⑥ ⑦ — the four dead carrier fields</summary>

`entity.Transaction` carries four fields that the rebuild prefers over its own inference:

| Field | Preferred at | Falls back to |
|---|---|---|
| `BillingInterval` | ledger_service.go:212-219 | the >180-day average-gap detector (⑤) |
| `SubscriptionStatus` | ledger_service.go:239-242 | the literal `"ACTIVE"` (⑦) |
| `SubscriptionPeriodEnd` | ledger_service.go:284-287 | last charge + one interval (⑥) |
| `ShopPlan` | — | nothing reads it |

**Nothing in the tree ever writes any of them.** `parseTransaction`
(`shopify_partner_client.go:695-768`, `entity.NewTransaction` at `:724-734`) sets charge
type, amounts, currency, dates, shop GID,
app GID and `SubscriptionGID` — and none of these four. The only assignments anywhere are
the two `scanTransaction` functions reading them back out of Postgres
(`transaction_repository.go:383-393`, `:460-470`), and `UpsertBatch` writing the zero values
straight back in — `UpsertBatch` at `:154-155` and the single `Upsert` at `:82-86`. The
columns were added by `000020_add_transaction_subscription_details.up.sql:6-12` with
descriptive comments and an
index on `subscription_status`; the fetch that would populate them was never written.

So all three preference branches are dead, and the three fallbacks are not fallbacks — they
are the only behaviour. That matters for reading the code: `detectBillingInterval` looks
like a last resort and is the sole source of truth for every annual-vs-monthly MRR division
in the product.

*How to tell if this changes:* grep for a write to `tx.BillingInterval` outside
`persistence/`. One appearing means ⑤ and ⑥ switch sources without any other code change.
</details>

<details><summary>Where the reasons were looked for, and what docs/developer/ holds</summary>

Every "reason unrecorded" above is a verdict after searching: `DECISIONS.md` (all 52 ADRs),
`IMPLEMENTATION_LOG.md`, `future.md`, `PROD_TEST_TRACKER.md`, `docs/REPORTS.md`,
`DATABASE_SCHEMA.md`, `CLAUDE.md`, the 18 as-built designs in `docs/designs/`, the
migrations, and the code comments.

**`docs/developer/06-ledger-rebuild-engine.md` is 125 lines of as-built documentation for
exactly this subsystem**, and it is the only such file. It documents inferences 1, 3, 4, 5
and 8, the 180-day threshold (`:120`), gross-vs-net (`:121`), the synthetic GID format
(`:122`), ACTIVE-only `TotalMRRCents` (`:123`), the future-snapshot cap (`:124`) and the
determinism sort (`:125`). It overturns **no** unrecorded verdict: grepping it for
*because / rationale / why / reason* returns nothing. It states rules, never choices —
which is the pattern both earlier inventories found and the reason this derivation exists.

It is also partly stale: `:12` and `:93` describe a hardcoded 12-month fetch window
(removed by ADR-046), `:115` calls the backfill "monthly" (it is daily), and `:100-101`
name `SyncService.SyncApp()` as the sole caller (the queue processors are now the live
path). Read it for *what*, and check the line against the code before trusting the *how*.

Its `:118` gotcha is the nearest thing in the repo to ⑭: *"subscription UUIDs change on
every sync. Do not store foreign keys to subscription IDs from external systems."* The
warning is aimed outward, at external integrators. `subscription_events` is an INTERNAL
table holding exactly such a foreign key, with `ON DELETE CASCADE` — the warning's own
case, one table away, and nobody connected the two.
</details>

<details><summary>⑪ — what a reader sees mid-rebuild (superseded)</summary>

*Superseded 2026-12-21, kept for the history.* `ReplaceForApp` now wraps the whole swap in
one transaction (`subscription_repository.go:105-132`, `pool.Begin` at `:106`), so none of
the window below exists any more and the `pool.Begin`-appears-twice count is stale. What
follows is what the code did at 9ae472e, and why `docs/designs/06-sync-pipeline.md`'s D3 was
the backfill's highest-priority open question until finding F10 closed it.

`RebuildFromTransactions` issues `DELETE FROM subscriptions WHERE app_id = $1` and then runs
`Upsert` once per subscription in a plain `for` loop (`ledger_service.go:103-115`). Each
statement is its own implicit transaction on the pgx pool. There is no `Begin`, no
`BeginFunc`, no `defer Rollback` anywhere in the path — `pool.Begin` appears exactly twice
in the whole backend, in `plan_label_repository.go:53` and `admin_repository.go:208`.

The transactional boundary is therefore **one statement**. For an app with 3000
subscriptions that is 3001 boundaries, and a reader between any two of them sees a
partially-rebuilt set, starting from zero:

- `GET /subscriptions` returns however many have been re-inserted so far.
- The Risk and Stores pages count the persisted `risk_state` of that partial set.
- `RefreshTodaySnapshot` (⑰), if it ran in that window, would PERSIST the partial count into
  the permanent snapshot series — and in the wave order it cannot, because it is in Wave 3
  and the rebuild is in Wave 1. The wave order does protect this, but for a different
  stated reason: the two comments that argue the boundary (`full_sync_processor.go:107`,
  `:154`) give RISK-1 convergence, not the partial-rebuild window. The protection is real
  and the rationale behind it is someone else's.
- An error from any `Upsert` returns immediately (`:113-114`), leaving the app with a
  truncated subscription set until the next sync. The job is marked failed, and nothing
  retries it (see the sync-pipeline derivation's "What this does not include").

The adjacent counter-example is worth seeing: `PlanLabelRepository.ReplaceAll` does the same
delete-then-insert shape and wraps it in a transaction, with the reason written at the
method — *"Runs in a transaction so a partial failure leaves the old set intact"*
(`plan_label_repository.go:50-60`). The far more consequential delete-then-insert does not,
and no record says why. `docs/designs/06-sync-pipeline.md:55, :71, :95` names it D3, calls it
the highest-priority open question of the as-built backfill, and leaves "wrap in a txn?"
unanswered. **Reason unrecorded.**

(The same design's `ledger_service.go:71-109` and `:98-109` citations no longer resolve to
the rebuild — the file has moved on. Cite `:78-157` and `:103-115`.)
</details>

<details><summary>⑮ ⑯ ⑰ — today's snapshot row has three authors</summary>

Within one full sync, `daily_metrics_snapshot` for today is written three times:

1. **Wave 1**, inside `RebuildFromTransactions` (`ledger_service.go:147-154`). Subscriptions:
   the in-memory per-domain list. Revenue: `transactions` — the app's **entire history**.
   Risk: charge recency only.
2. **Wave 3**, the last day of `BackfillHistoricalSnapshots` (`:395`). Subscriptions: the
   in-memory per-domain list for that day. Revenue: a **trailing 30 days ending at
   midnight**. Risk: charge recency only.
3. **Wave 3**, `RefreshTodaySnapshot` (`:435`). Subscriptions: **re-read from the table**,
   after `status_sync` reconciled them. Revenue: a **trailing 30 days ending now**,
   deliberately including intraday activity (`:427-429`).

*Corrected 2026-12-21:* the per-GID/per-domain contrast drawn in the paragraph beginning
"That last point is the live consequence" below is dissolved — both rows are now per-domain.
The reconciliation and revenue-window differences between the three writes are unaffected,
and they are the whole of the finding.

Each `Upsert` is a full `DO UPDATE` of every metric column
(`daily_metrics_snapshot_repository.go:30-41`), so the last writer wins outright — writes 1
and 2 are not merged, they are discarded. The only one with a recorded reason is 3 (RISK-1).
Write 1's snapshot is pure waste on a full sync and is the only one on a catch-up sync.

That last point is the live consequence. ADR-032's catch-up enqueues `transaction_sync` and
`event_sync` only
(`internal/application/scheduler/daily_catchup_scheduler.go:137-146`). At 03:00 every day,
write 1 runs alone and replaces a reconciled, trailing-30-day, per-GID row with an unreconciled,
all-time-revenue, per-domain one. The Dashboard's revenue figure jumps every night and
settles again on the next full sync, which nothing schedules in this mode: the 12-hour
`SyncScheduler` starts only when `!cfg.Queue.Enabled` (`cmd/server/main.go:292-293`) and
the catch-up scheduler only when it IS enabled, so in the mode where this scenario arises
full syncs happen on a click or on first app selection (ADR-024) and nowhere else.

**The job list has a recorded reason, and it is wrong.** ADR-032 item 3
(`DECISIONS.md:728`): *"Selective job types — only `transaction_sync` + `event_sync`, not a
`full_sync`. **Snapshots**, status, store, and review syncs are unnecessary for a 2-day
window."* The premise is that skipping `snapshot_sync` means no snapshot is written. It is
false: write 1 lives inside `RebuildFromTransactions`, which `transaction_sync` always
calls. So the catch-up does not skip the snapshot — it writes the worst of the three and
skips the two that would correct it. `docs/designs/06-sync-pipeline.md:27` repeats the same
model ("`daily_metrics_snapshot` (written Wave 3)").

*Corrected 2026-12-16 (review round 1):* an earlier draft said "no record anywhere connects
the catch-up's job list to today's snapshot", two sentences after citing the record that
does. Recorded-and-mistaken is the stronger finding, and the weaker one was also false.

`future.md:393` names two of the three writers and asks for the double-write to stop
("let the backfill own the whole series, or have the rebuild skip today when backfill
runs"). Three is the current count.
</details>

<details><summary>⑮ ⑰ — "MRR" is two different sums</summary>

`LedgerRebuildResult.TotalMRRCents` sums `sub.MRRCents()` over subscriptions where
`sub.IsActive()` — a **status** test, `Status == "ACTIVE"` (`ledger_service.go:117-120`,
`entity/subscription.go:200-202`).

`DailyMetricsSnapshot.ActiveMRRCents` sums `sub.MRRCents()` over subscriptions where
`RiskState == SAFE` — a **risk** test (`metrics_engine.go:20-28`).

At rebuild time these agree almost everywhere, because ⑦'s INFERENCE 8 makes every
subscription ACTIVE and the ACTIVE+future-date branch makes most of them SAFE. They diverge
for any subscription that is ACTIVE but past due, and the gap has two shapes:

- **31–90 days past due** (ONE_CYCLE_MISSED / TWO_CYCLES_MISSED) — in `TotalMRRCents`, out
  of `ActiveMRRCents`, and counted instead in `RevenueAtRiskCents`
  (`metrics_engine.go:32-40`). The money is still visible, under a different heading.
- **Past 90 days** (CHURNED) — in `TotalMRRCents` and in **NEITHER** snapshot column.
  `RiskState.IsAtRisk()` is `ONE_CYCLE_MISSED || TWO_CYCLES_MISSED` only
  (`valueobject/risk_state.go:25-27`), so churned MRR leaves the published numbers
  entirely. Nothing sums it.

*Corrected 2026-12-16 (review round 1):* an earlier draft said the divergence was "any
subscription more than 30 days past due", counted in `RevenueAtRiskCents`. That is true of
31–90 days only, and it understated the gap: past 90 days the amount is published nowhere.

After `status_sync` reconciles statuses,
they diverge much further — and only the snapshot's definition reaches a user, because
nothing reads `TotalMRRCents` except the direct sync path's own response
(`sync_service.go:208-209`, returned at `:259-266`), which the Flutter app does not use in
queue mode.

Neither definition is written down as a decision. The product-level rule in CLAUDE.md §7 —
"MRR = RECURRING only" — is satisfied by both and distinguishes neither.
</details>

<details><summary>⑯ — why the backfill is shaped the way it is</summary>

The naive form is "for each of N days, filter the transaction list": O(365·n). The built form
sorts once and advances a pointer, so each transaction is visited exactly once across all
days, then batch-upserts (`ledger_service.go:344-346` states the complexity,
`:352-380` is the walk, `:401-406` the batch).

Two bounds worth knowing. It starts at the earliest transaction, not at a fixed floor
(`:359, :364`), so a 2018 app produces ~2900 rows in one job. And it `break`s on the first
day after today (`:370-373`) — the loop bound is the LATEST transaction date, so a
future-dated transaction would otherwise walk forward from today;
`TestBackfillOptimized_SkipsFutureDates` (`ledger_service_test.go:611`) pins it.

What it does NOT do is re-derive the subscription grain per day from anything persisted — it
re-runs `rebuildSubscriptions` in memory (`:389`) with `snapshotDate` as `now`, so each
historical row's risk bucketing is the ⑦ inference applied to that day. This is the
"replaying transactions (charge-recency only)" that ⑰ exists to correct for today, and that
no step corrects for any earlier day.
</details>

<details><summary>What the rebuild throws away on every run (superseded)</summary>

*Superseded 2026-12-21, kept for the history.* All three items below are what ADR-054 and
migration 000049 closed: there is no `DeleteByAppID` in the rebuild path, and `id` and
`created_at` are held out of the upsert's SET list, so a surviving store keeps both and its
`subscription_events` with them (F3). Only the `plan_name` paragraph at the end still holds.

Three things died with each `DeleteByAppID` and were not restored by the re-insert:

- **`subscription_events`** — the whole lifecycle audit trail, by `ON DELETE CASCADE` (⑭).
  Unrecorded anywhere.
- **`subscriptions.id`** — a fresh `uuid.New()` each time (`entity/subscription.go:57`). Any
  external reference to a subscription id is dangling after the next sync.
- **`subscriptions.created_at`** — `time.Now()` each time (`:55, :68`). ADR-044 is the
  response to this, and it fixes the *reporting* consequence by adding `activated_at`; the
  column itself still resets.

`plan_name` is a fourth, degenerate case: the rebuild passes the empty string
(`ledger_service.go:251`, `// Plan name not available from transactions`), so the column is
always empty and nothing could be lost. What a "plan" is in the absence of a plan name —
`app_plan_labels`, keyed on `(billing_interval, price_cents)` — is the plan-and-price
derivation.
</details>

## The reusable core = 7 pieces

Strip LedgerGuard out and this is the shape of any system that derives entities from an
immutable event stream and publishes metrics from them.

1. **The raw stream is the system of record; the derived entity is a cache.** Transactions
   are append-only and upserted by provider id; subscriptions are deleted and rebuilt. Every
   claim about determinism rests on that split, and the moment anything writes to the derived
   table outside the rebuild, the split is gone.
2. **A derivation has a grain, storage has a key, and they are two decisions.** Choosing the
   grain does not choose the key. Where they differ, counts computed before persistence and
   counts computed after it are different quantities — and the system will show both, because
   some surface will read each. Decide them together or validate them against each other.
3. **Every field the provider does not give you is an inference rule with an owner.** Billing
   period, price, start date, membership, identity, status: each is a sentence someone wrote.
   Write the sentence down next to the code, because the fallback becomes the only path the
   moment the preferred source is never populated — and nothing will tell you it has.
4. **A preferred source that is never written is indistinguishable from a fallback.** Four
   fields here are read, defaulted and persisted, and never set. The branch reads as a
   safety net and is dead code; the net is load-bearing.
5. **Delete-then-reinsert needs a transaction, or an explicit statement that it does not.**
   The window is the count of rows, not the count of operations. A sibling repository in the
   same package wraps the identical shape and says why; the important one does not.
6. **A cascade from the derived table is a data-loss bug with a schema's signature.** A
   foreign key into a table that is rebuilt every sync deletes its own child history. It will
   pass every test that does not sync twice.
7. **One row, one writer.** When three code paths overwrite the same (entity, day) row with
   different windows and different inputs, the value means "whatever ran last", and which one
   ran last is a scheduling accident.

The rule worth copying verbatim: **compute the published metric from what was persisted, not
from what you were about to persist.** One of the three writers here does that, and it is the
only one whose number reconciles with the table.

## What this does not include

- **The sync pipeline.** Who calls the rebuild, in what wave, under which lock, and what
  happens when the worker dies — [`sync-pipeline.md`](sync-pipeline.md). ⑰'s wave placement
  is argued there (its ㉒), not here.
- **Risk classification and the cancel trap.** ⑦ stops at "the rebuild writes a charge-recency
  risk state". The second engine, `ApplyEventStatus`'s cancel-trap override
  (`entity/subscription.go:131-197`) and why the two are allowed to disagree are the
  risk-and-cancel-trap derivation.
- **What a "plan" is.** ⑤ derives an interval and ④ a price; neither derives a plan. Plan
  pseudo-labels, `app_plan_labels` and the long-tail collapse are the plan-and-price
  derivation.
- **Earnings, fees and payouts.** The fee breakdown on a transaction — including the
  *derived* `ProcessingFeeCents` (`shopify_partner_client.go:744-757`) and the 7-day
  availability rule (`earnings_calculator.go:13, :44-58`) — is written before the rebuild
  runs and is the earnings derivation. The rebuild reads only gross and net.
- **The Revenue API read model.** `api_subscription_status` / `api_usage_status` are a second
  derived set, rebuilt from the same transactions right after this one
  (`transaction_processor.go:137-142`, ADR-030) and failing non-fatally. It has its own
  grain and its own `(app_id, shopify_gid)` fix in migration 000045.
- **How the numbers are read.** Period aggregation, downsampling, the trend endpoints and
  the freshness question ("as of when?", `docs/designs/04-dashboard-kpis.md:56`) are the
  dashboard and reports layers.
- **The app-events pipeline.** `ActivatedAt` is derived from charges (⑩) and not from the
  install event, even though app events are ingested. Why install events do not feed the
  rebuild is the event-ingestion gap recorded in `future.md` and ADR-046's open follow-up.
- **Any validation that the output is right.** There is no reconciliation check — nothing
  asserts that the snapshot's subscription count equals the live row count on the day it was
  written, which is exactly the check that would have caught the 1016-vs-926 gap at write
  time instead of in a report. `future.md:398` asks for it; it does not exist.
