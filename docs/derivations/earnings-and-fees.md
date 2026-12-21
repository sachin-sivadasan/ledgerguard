# Earnings, fees and payouts

Verified against ledgerguard@7c719e3, 2026-12-17.

**This chain explains what the Fee Guard — the product's differentiator, the claim that
Shopify may have charged the wrong revenue share — actually compares, and what the words
"pending", "available" and "paid out" denote on an earnings row.** If you read one section,
read *"What the Fee Guard compares — and the nine preconditions for 'Shopify underpaid
you'"*: the shipped Guard derives its **expected** side from Shopify's own reported fee, so
it cannot detect a consistent overcharge at a legal tier rate, and the one engine that does
compare against an independent entitlement has no production caller.

This chain depends on two facts established elsewhere and does not re-derive them.
From [`plan-and-price.md`](plan-and-price.md) ⑱: every money amount is converted at the
ingestion boundary by `int64(dollars * 100)` after a `%f` parse, which **truncates** —
`"19.99"` → 1998, `"0.29"` → 28 — at three sites, one of which is `ShopifyFeeCents`. From
[`reports-layer.md`](reports-layer.md) ⑥ (auth and app resolution), ⑩ (`?months=`), ⑯ (the
`rowsTotal` paging idiom), ⑫ (CSV) and ㉔ (why Payout History cannot populate) — the shared report
plumbing. This document covers the arithmetic those leave out.

*Corrected 2026-12-21:* an earlier draft credited ⑥, ⑫ and ㉔ with all five, so two of the claims
pointed at steps that do not make them.

```
① WANT: a partner sees how much of each charge Shopify kept, as Shopify reports it —
        not as LedgerGuard guesses it
        └─ need: a per-transaction field carrying Shopify's own retained amount, since
                 Shopify is the only party that knows what it withheld
           ⟹ ADD: Transaction.ShopifyFeeCents, parsed from the Partner API's shopifyFee
                  on all five sale fragments
                  backend/internal/infrastructure/external/shopify_partner_client.go:520,
                  :532, :544, :556, :568 (query), :686-691 (struct), :738-742 (parse)
                  entity field at internal/domain/entity/transaction.go:30
                  ⚠ Reason recorded in full. PROD_TEST_TRACKER.md:242 is the root-cause
                    entry: the query asked only for grossAmount/netAmount, so every fee
                    field was 0; :241 is the fix; :244 is the live verification —
                    "shopifyFee = pure revenue share (lands on exactly 15.00%, NO separate
                    processing)". This is the ONE number in this chain that is Shopify's
                    own figure rather than a LedgerGuard derivation.
                  ⚠ Inherits the ingestion truncation (plan-and-price ⑱): up to 1c light.

② WANT: the money adds up — gross is fully explained by net plus what was withheld
        └─ need: the difference between gross and (net + shopifyFee) to be attributed to
                 something, because for real sales it is not zero
           ⟹ ADD: Transaction.ProcessingFeeCents = gross − shopifyFee − net, DERIVED at
                  parse time, only for non-refund rows with gross > 0 (the charge-type
                  and positive-gross gate, shopify_partner_client.go:752) and a positive
                  remainder (:753)
                  shopify_partner_client.go:744-756
                  ⚠ Recorded, at length, in the code (:744-752) and in commit f2839d1
                    (#77, 2026-08-04): "Shopify's Partner API bakes a payment-processing
                    deduction into a sale's netAmount but exposes no field for it ... a
                    steady ~3% at Zoko."
                  ⚠ Error budget: a difference of THREE independently truncated values,
                    so up to ~2c per sale, and the remainder > 0 gate means a sale whose
                    true remainder is 0 or 1c can flip in or out of carrying a processing
                    fee at all (plan-and-price ⑱'s Detail toggle).
                  ⚠ Because processing is DEFINED as the residue, net + shopifyFee +
                    processing is identically gross for every row that carries one — so no
                    later step can discover a gap there. Picked up at the reconciliation
                    identity below.

③ WANT: the tax Shopify charges on its own fees is itemised too
        └─ need: a tax figure per transaction, from Shopify or from a rate table
           ⟹ ADD (NOT BUILT — the field exists and nothing writes it):
                  Transaction.TaxOnFeesCents (entity/transaction.go:32) is persisted and
                  read back (persistence/transaction_repository.go:72, :141, :355, :428)
                  and summed (domain/service/fee_verification_service.go:116), but the only
                  constructor that sets it, NewTransactionWithFees
                  (entity/transaction.go:87-115), has ZERO callers anywhere in the tree —
                  including tests. It is 0 on every row, always.
                  ⚠ Half-recorded. PROD_TEST_TRACKER.md:242 names the cause ("the
                    NewTransactionWithFees ctor is never called") and the data limitation
                    ("processing-fee + tax are NOT separately exposed"). What is NOT
                    recorded is that the field survived the fix:
                    docs/developer/15-revenue-share-fee-tracking.md:134 says "The actual
                    TaxOnFeesCents from Shopify is not compared", naming a figure Shopify
                    supplies and nothing writes, and fee_handler.go:93 publishes
                    total_tax_on_fees_cents as data.

④ WANT: the partner is told what rate Shopify SHOULD be charging them
        └─ need: a stored, per-app attribute naming the developer's revenue-share
                 entitlement, since it is a property of the developer's contract with
                 Shopify and nothing in a transaction states it
           ⟹ ADD: apps.revenue_share_tier, four values, defaulting to DEFAULT_20
                  backend/migrations/000017_add_revenue_share_tier.up.sql:3-4
                  enum + rates at internal/domain/valueobject/revenue_share_tier.go:11-29
                  entity field at internal/domain/entity/app.go:16
                  ⚠ The rates are compile-time constants (20 / 0 / 15 / 15, plus a
                    processing constant of 2.9 at :29); a Shopify policy change is a
                    redeploy. Recorded as D1 in docs/designs/07-fees-and-payouts.md:51.

⑤ WANT: an indie developer is not told they owe 20% when they are on the reduced plan
        └─ need: a default for apps whose tier nobody has stated
           ⟹ ADD: entity.NewApp sets RevenueShareTierSmallDev0 — 0%
                  entity/app.go:31
                  ⚠ Reason recorded, and it is a real decision: ADR-008 (DECISIONS.md:161-
                    179), "the majority of Shopify app developers ... are on the reduced
                    revenue share plan". It also names a mitigation — "Users can change
                    their tier in App Settings" — that the next step shows does not exist.
                  ⚠ CHOICE, not forced: the NEED is only that SOME default exist. The
                    migration's own column default is the opposite value, DEFAULT_20
                    (migration 000017:3), so the two defaults disagree; which one an app
                    gets depends on whether it was inserted by the handler (0%) or by raw
                    SQL (20%). ADR-008 records the entity change and the parse change and
                    says nothing about the column.

⑥ WANT: a developer who is not on 0% corrects their tier
        └─ need: a write path that sets apps.revenue_share_tier
           ⟹ ADD: PATCH /api/v1/apps/{appID}/tier
                  handler/app.go:285-333, route at interfaces/http/router/router.go:220
                  ⚠ UNREACHABLE FROM THE PRODUCT. No Flutter file calls it: the only hit
                    for revenue_share_tier in frontend-flutter/lib is a READ
                    (models/app_model.dart:36), and there is no updateTier/setTier anywhere
                    in lib/. So the tier a partner has is the tier ⑤ gave them, for the
                    life of the app. Unrecorded — ADR-008 asserts the opposite ("App
                    Settings"), and no settings screen exists.
                  ⚠ That read is itself broken: _parseRevenueShareTier (app_model.dart:
                    44-52) maps the string to a RETAINED fraction by looking for "85",
                    "80" or "STANDARD" — none of which the backend emits (it sends
                    DEFAULT_20 / SMALL_DEV_0 / SMALL_DEV_15 / LARGE_DEV_15), so every app
                    parses to 0.80. The resulting field is read by nothing.

⑦ WANT: a tier string the system does not recognise still yields a usable rate instead
        of crashing a report
        └─ need: a total function from string to tier
           ⟹ ADD: ParseRevenueShareTier, returning SMALL_DEV_0 for anything unrecognised
                  valueobject/revenue_share_tier.go:139-145
                  ⚠ Recorded (ADR-008, DECISIONS.md:171) and separately flagged as a
                    hazard (developer doc 15:—"optimistic ... could mask data quality
                    issues"; docs/designs/07-fees-and-payouts.md:55 files it as D5).
                  ⚠ The hazard is smaller than D5 says, for a reason D5 does not mention.
                    Of the five call sites, four are repository scans
                    (persistence/app_repository.go:78, :118, :157, :258) reading a column
                    that is CHECK-constrained to the four legal values and COALESCEd to
                    DEFAULT_20 (migration 000017:3-4) — so the fallback cannot fire there.
                    The fifth is handler/app.go:312, which ⑥ showed nothing calls.
                  ⚠ And at app.go:313-316 the guard `if !tier.IsValid()` → 400 is DEAD by
                    construction: ParseRevenueShareTier only ever returns a valid tier. A
                    typo'd tier would be silently stored as 0%, not rejected. Unrecorded.
                  ⚠ A SECOND unknown-tier default exists and disagrees with this one:
                    RevenueSharePercent() returns 20.0 for an unrecognised tier
                    (revenue_share_tier.go:52-53). Parse says 0%, the rate lookup says 20%.
                    Neither is reachable; nothing records that they conflict.

⑧ WANT: for one charge, a verdict — did Shopify take what the developer's tier says?
        └─ need: a comparison of Shopify's reported fee against a fee computed from the
                 stored entitlement, per transaction
           ⟹ ADD (BUILT, NO PRODUCTION CALLER): FeeVerificationService.VerifyTransaction —
                  expected = tier.CalculateFeeBreakdown(gross, taxRate=0), actual =
                  ShopifyFeeCents / ProcessingFeeCents, four discrepancies, IsVerified
                  domain/service/fee_verification_service.go:46-90
                  ⚠ A tree-wide grep for VerifyTransaction returns its definition, three
                    tests (fee_verification_service_test.go:25, :58, :82) and four markdown
                    mentions. Nothing in cmd/, internal/application/, internal/interfaces/
                    or internal/chat/ calls it. This is the ONLY code in the repo that
                    compares Shopify against an independent statement of entitlement, and
                    it never runs.
                  ⚠ Recorded as a WISH, not as a gap: developer doc 15:129 lists "Wire
                    VerifyTransaction into the sync pipeline" as an extension point, while
                    doc 15:120 states as fact that the system "is not directly exposed
                    via HTTP endpoints" and :121-123 that it IS used by the "Sync/rebuild
                    pipeline" — both false, in opposite directions. design 07:11 documents
                    its semantics as FACT without noting it is unreached.

⑨ WANT: the verdict is not tripped by a cent of rounding or by the tax it cannot see
        └─ need: a tolerance band around the expected figure
           ⟹ ADD: tolerancePercent, applied as gross × tolerance to BOTH the revenue-share
                  and the processing discrepancy independently
                  fee_verification_service.go:50, :85-87
                  ⚠ The parameter has no default and no caller to supply one (⑧). The
                    tolerance that actually ships is a different number in a different file
                    (handler/fee_shared.go:96, derived later in this chain).
                  ⚠ Recorded, and wrong in a way that matters if ⑧ is ever wired: the
                    comment at :84 says tolerance exists "because tax is variable and not
                    included in expected". ③ shows the actual TaxOnFeesCents is always 0,
                    so there is no tax variance to absorb — the band is absorbing the
                    DERIVED processing fee's ~2c error instead.

⑩ WANT: a partner sees, month by month, what the app grossed and what Shopify kept
        └─ need: fee fields aggregated over a set of transactions
           ⟹ ADD: FeeVerificationService.CalculateFeeSummary — sums gross, shopifyFee,
                  processing, tax, net and derives three percentages
                  fee_verification_service.go:107-132
                  ⚠ This, not ⑧, is what the fee surfaces use: three callers, at
                    fee_shared.go:63, ledger_reconciliation_report_handler.go:119 and
                    fee_handler.go:69.

⑪ WANT: the Guard does not accuse Shopify every single month merely because the stored
        tier is wrong
        └─ need: an expected rate that does not depend on the stored tier
           ⟹ ADD: snapToTierRate — the observed shopifyFee ÷ gross for the month, snapped
                  to the nearest of {0, 15, 20}, used as that month's expected rate
                  handler/fee_handler.go:253-266, applied at handler/fee_shared.go:91-92
                  ⚠ THIS IS THE PIVOT OF THE WHOLE FEATURE and the reason is recorded
                    exactly: PROD_TEST_TRACKER.md:245 (RPT-FEES-2) — the Guard "caught a
                    REAL mismatch: app configured SMALL_DEV_0 (0%) but Shopify actually
                    retains ~15%", i.e. it caught ⑤'s default, not Shopify. The fix was to
                    derive the rate from the data.
                  ⚠ CHOICE, not forced: the NEED is only that the expected rate be
                    independent of a wrong stored tier. The alternative — make the tier
                    correct, by asking the partner once or by deriving it ONCE and storing
                    it — was available and is what ⑥ was built for. Deriving it per month
                    from the fee being audited was taken instead; RPT-FEES-2 records what
                    it fixed, not why self-derivation was preferred to fixing the input.
                  ⚠ The cost, recorded nowhere: the expected side is now a function of the
                    actual side. See the centrepiece.

⑫ WANT: the month an app crosses Shopify's $1M lifetime threshold is not read as a fault
        └─ need: the expected rate to be allowed to differ between months in one window
           ⟹ ADD: per-month snapping — each month is evaluated against ITS OWN nearest
                  tier, rather than one window-wide rate
                  fee_shared.go:84-97; the app's "current" rate is the latest month with
                  revenue, :99-107
                  ⚠ Recorded at length in the code (:84-88) and in future.md:152, which
                    also records what per-month snapping does NOT fix: the crossing month
                    itself blends two rates (Zoko's live Jun = 9.7%), snaps to 15, and is
                    flagged although the fee was correct. future.md:152 names the proper
                    fix (lifetime-earnings-aware expectation with a split inside the
                    crossing month) and the obstacle (SyncHistoryStart may postdate the
                    crossing).

⑬ WANT: a month is flagged only when the gap is worth a partner's attention
        └─ need: a materiality threshold on the variance
           ⟹ ADD: FeeGuardOk = gross <= 0 || |actual − expected| <= gross/100 — 1% of gross
                  fee_shared.go:93-96, counted by flaggedMonths at :112-121
                  ⚠ Because expected is gross x the snapped rate, the rule reduces to:
                    a month flags iff |effective − nearest{0,15,20}| > 1 percentage point.
                    The blind bands are therefore exactly +/-1pp around 0, 15 and 20, and
                    nothing else — a month at 7.5% or 25% or 40% flags, and above 21%
                    detection is UNBOUNDED, because 20 is the top of the grid and the
                    variance grows with the excess. Unrecorded.
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft said the
                    sensitivity range was [1%, 7.5%] of gross and the Guard was "blind
                    again above half the gap between legal values". There is no tier above
                    20, so a 30% cut snaps to 20 and misses by 10 points of gross. The
                    error would have told a reader a gross overcharge is invisible; it is
                    the one overcharge the Guard does see. future.md:152 has it right
                    ("a month jumping to 20%").

⑭ WANT: the partner still learns that their configured tier disagrees with reality
        └─ need: the configured rate and the detected rate both reported, plus a verdict
                 on whether they agree
           ⟹ ADD: configured_fee_pct / detected_fee_pct / tier_matches on both fee
                  responses, and the amber "Configured tier is X%, but Shopify actually
                  retains ~Y%" note on the report screen
                  fee_shared.go:101-108, fee_handler.go:244-248,
                  fee_audit_report_handler.go:103-106,
                  frontend-flutter/lib/screens/reports/fee_audit_screen.dart:204-232
                  ⚠ The note's instruction — "Update the app tier so the configured rate
                    matches reality" (fee_audit_screen.dart:224-225) — asks for an action
                    the product does not offer (⑥). Recorded as a follow-up at
                    PROD_TEST_TRACKER.md:245 ("frontend banner ... needs service→provider
                    plumbing; logged"); the banner shipped, the write path did not.
                  ⚠ Note the direction of the accusation here: it tells the partner THEIR
                    configuration is wrong, and treats Shopify's figure as the truth.

⑮ WANT: a partner sees what the reduced-share plan is worth to them
        └─ need: a counterfactual cut at the 20% default alongside the real one
           ⟹ ADD: savings_vs_default_cents = gross × 20% − actual cut
                  fee_audit_report_handler.go:96-99
                  (and CalculateTierSavings, fee_verification_service.go:143-163, the
                  configured-tier variant used only by /fees/summary at fee_handler.go:72)
                  ⚠ The two compute different things from different inputs — the report's
                    uses the ACTUAL cut, /fees/summary's uses the CONFIGURED tier's
                    hypothetical cut — and both are labelled "savings". Unrecorded.

⑯ WANT: the Profit & Expense tab and the Fee Audit report never disagree about a month
        └─ need: one implementation of the monthly bucketing and the Guard verdict
           ⟹ ADD: buildFeeAudit, shared by both handlers
                  handler/fee_shared.go:42-110; callers fee_handler.go:226 and
                  fee_audit_report_handler.go:90
                  ⚠ Both surfaces describe it WRONGLY, in the same way. fee_handler.go:
                    214-216 says "expected cut = gross × the app's revenue-share tier %"
                    and frontend-flutter/lib/screens/analytics/profit_tab.dart:167-169 says
                    the ✓ means the cut "matches the app's expected revenue-share tier".
                    Both describe the code as it was BEFORE the snap arrived, and both are
                    the only in-code explanation a reader of those two files gets. The Fee Audit
                    screen's own footnote is correct ("Expected = gross × the detected
                    revenue-share rate", fee_audit_screen.dart:146-147).
                  ⚠ Each monthly bucket is a separate FindByAppID over the month
                    (fee_shared.go:58) — `?months=24` is 24 full scans per request.

⑰ WANT: a partner can see that every dollar a merchant paid is accounted for
        └─ need: an identity over the itemised buckets, checked per month
           ⟹ ADD: the Ledger Reconciliation report — gross = net + revenue_share +
                  processing, residual = gross − accounted, reconciled when
                  |residual| <= gross/100
                  handler/ledger_reconciliation_report_handler.go:119-139
                  ⚠ Recorded in full, in the handler comment (:19-29) and in commit
                    f2839d1: the first version checked net == gross − revenue_share and
                    "flagged every month", "painted a known, expected deduction as an
                    error".

⑱ WANT: that identity to be a test of the data rather than a restatement of it
        └─ need: at least one of the three buckets to come from a source independent of
                 the other two
           ⟹ ADD (NOT BUILT — the opposite is built): processing is DEFINED as
                  gross − shopifyFee − net (②), so accounted ≡ gross for every positive-
                  gross non-refund row and the residual is zero by construction, not by
                  agreement. shopify_partner_client.go:751-755 vs
                  ledger_reconciliation_report_handler.go:124-125
                  ⚠ What CAN therefore produce a residual is exactly two things: rows
                    where the remainder gate did not fire (remainder <= 0, so processing
                    stays 0 while net already exceeds gross − fee), and refund/credit rows,
                    which are excluded from the derivation by charge type
                    (shopify_partner_client.go:751).
                  ⚠ A recorded reason that is too narrow: the handler (:27-29) and the
                    screen (ledger_recon_screen.dart:142, :184) both say a residual is
                    "usually a refund whose fee reversal hasn't synced". An ORDINARY,
                    fully-synced refund also leaves one, whenever its netAmount reflects a
                    processing reversal that the excluded derivation does not restore — the
                    row contributes its processing component to the residual in either sign
                    convention. The 1%-of-gross band hides it until refunds are a large
                    fraction of the month.

⑲ WANT: a month whose fee data never arrived must not read as "reconciled"
        └─ need: a check that the DECOMPOSITION is plausible, separate from whether it sums
           ⟹ ADD: processing_suspect — processing ÷ gross > 6.0%, which forces
                  reconciled = false even at a zero residual
                  ledger_reconciliation_report_handler.go:47-53, :134, :139
                  ⚠ Reason recorded precisely, in the constant's comment (:47-52) and in
                    commit f2839d1's review fixup ("Silent absorption ... the exact error
                    the report exists to catch"). This is the only genuinely independent
                    check in ⑰.
                  ⚠ It false-NEGATIVES on partial gaps, and the arithmetic says by how
                    much: healthy rows contribute ~3% of their gross and a fee-less row
                    contributes ~18-23% of its own, so the month rate is roughly
                    3 + 17.5x and crosses 6 at x ≈ 15-20% of gross. Below that share, a
                    missing fee is invisible. Unrecorded.
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft put the
                    crossing at "roughly a quarter of the month's gross", which made the
                    detector sound blinder than it is.
                  ⚠ It false-POSITIVES on any month with a genuinely high effective
                    processing rate — small charges, FX. Recorded as D2 in
                    docs/designs/07-fees-and-payouts.md:52, with no calibration test.

⑳ WANT: a partner knows when money they have earned becomes payable
        └─ need: a payable-from date on each charge, since the Partner API returns sales
                 and no payout or disbursement object at all
           ⟹ ADD: CalculateAvailableDate = charge date + 7 days
                  domain/service/earnings_calculator.go:10-13, :44-58
                  ⚠ Recorded as a simplification in the constant's own comment: "Shopify
                    holds earnings for 7-37 days ... We use 7 days as the default
                    (minimum) for simplicity in MVP". Filed again as D3 in
                    docs/designs/07-fees-and-payouts.md:53.
                  ⚠ The absence of a Shopify payout feed is verified, not assumed:
                    PROD_TEST_TRACKER.md:247 and future.md:30 both state the Partner API
                    exposes no per-charge payout or disbursement event.

㉑ WANT: a refund hits the partner's balance immediately, not in a week
        └─ need: the delay to be charge-type dependent
           ⟹ ADD: the REFUND case returning createdDate unchanged
                  earnings_calculator.go:49-57
                  ⚠ Unrecorded why zero rather than the same 7 days; the behaviour is
                    pinned by a test (design 07:66 cites earnings_calculator_test.go).

㉒ WANT: "pending", "available" and "paid out" are states a report can filter on
        └─ need: a stored status per transaction, derived from the available date
           ⟹ ADD: EarningsStatus — three constants, of which DetermineEarningsStatus
                  assigns exactly TWO
                  entity/transaction.go:10-16; the assignment at
                  earnings_calculator.go:63-68; the column, its CHECK and its backfill at
                  migrations/000018_add_earnings_tracking.up.sql:7-8, :16-19, :23-28
                  ⚠ PAID_OUT is never assigned by anything: DetermineEarningsStatus returns
                    PENDING or AVAILABLE, UpdateEarningsStatus (entity/transaction.go:
                    150-158) preserves PAID_OUT but never transitions into it, and the
                    migration's backfill emits only AVAILABLE or PENDING. Thoroughly
                    recorded — future.md:30 (with a proposed time-based third state),
                    future.md:150, PROD_TEST_TRACKER.md:154 and :247, and REPORTS.md:218.
                  ⚠ UpdateEarningsStatus and UpdateStatuses (earnings_calculator.go:
                    112-118) have no production caller either, so the PAID_OUT-preserving
                    branch is unreachable twice over.

㉓ WANT: the status is right today, not on the day the charge was first seen
        └─ need: the status recomputed against the current clock
           ⟹ ADD: EarningsCalculator.ProcessTransactions over the freshly fetched batch on
                  every sync, in both pipelines
                  earnings_calculator.go:79-89; callers at
                  internal/application/service/sync_service.go:188-189 and
                  internal/infrastructure/queue/processors/transaction_processor.go:113-114
                  ⚠ It runs on API objects, never on stored rows, and the upsert overwrites
                    earnings_status from EXCLUDED
                    (persistence/transaction_repository.go:51-53, :119-121). So a PAID_OUT
                    that some future path wrote would be destroyed on the next sync of that
                    row — the "immutable once paid" rule in ㉒'s branch does not survive
                    the rebuild. Unrecorded; developer doc 16:74 states the opposite.
                  ⚠ CreatedDate is never set by the parser, so the fallback at :82-86
                    (use TransactionDate) is the path that always runs.

㉔ WANT: a partner sees the earnings they are still waiting on, grouped by when they land
        └─ need: the upcoming statuses grouped by available date into timeline rows
           ⟹ ADD: the Payout Schedule report — PENDING and AVAILABLE grouped by
                  (availableDate, status); PAID_OUT skipped silently
                  handler/payout_schedule_report_handler.go:128-197; route at
                  router.go:330
                  ⚠ nextPayoutDate is the EARLIEST row date (:179-188), and the window is
                    the shared 30-day default (:85, parseDateRange at
                    revenue_at_risk_handler.go:171-180) over transaction_date, so with
                    availability at charge+7 the earliest row normally falls around
                    now−23 days — in the PAST. The screen renders
                    it as "Next Payout" with the footnote "next scheduled payout date"
                    (payout_schedule_screen.dart:218-222). Recorded, with a working patch
                    and the reason it was deferred: future.md:150 and
                    PROD_TEST_TRACKER.md:247 (the handler's ~15 tests hard-code dates
                    against time.Now()).
                  ⚠ The estimate IS disclosed on this screen, at
                    payout_schedule_screen.dart:190 — "estimated as charge date + ~7 days
                    (Shopify clears earnings in 7–37 days)". It is the only surface in this
                    chain that says so.
                  ⚠ The unknown-status branch (:149-152, logged at :165-167) cannot fire:
                    the column is NOT NULL with a three-value CHECK (migration 000018:7-8,
                    :25).

㉕ WANT: a partner sees the payouts they have already received
        └─ need: transactions in a state meaning "disbursed"
           ⟹ ADD: the Payout History report, filtered to PAID_OUT
                  handler/payout_history_report_handler.go:156-158, grouped by charge month
                  via chargeDate (:125-134)
                  ⚠ Cannot populate, by ㉒. Established in reports-layer ㉔ and not
                    re-derived; recorded at REPORTS.md:218 and future.md:30/:150. The
                    screen's empty state — "Once earnings are marked paid out, a monthly
                    summary appears here" (payout_history_screen.dart:178) — describes a
                    transition no code performs.
                  ⚠ Its availableDate column is the same +7-day estimate, and this screen
                    does NOT disclose that (the footnote at :199 does not mention it,
                    unlike ㉔'s); the handler comment does (:56-58).

㉖ WANT: one report that shows net earnings split across the three states with the
        charges behind them
        └─ need: the stored statuses summed per bucket, with the table and the KPIs over
                 the same row set
           ⟹ ADD: the Earnings report — filterKnownEarningsStatus then
                  SummarizeEarnings over NetAmountCents
                  handler/earnings_report_handler.go:97-114, :150-171;
                  the summariser at earnings_calculator.go:91-110
                  ⚠ paidOutCents is structurally 0 (㉒) and is published as a KPI
                    alongside two live ones.
                  ⚠ The filter and its warning log (:97-100) are unreachable for the same
                    schema reason as ㉔'s; the comment at :93-96 justifies it as a
                    reconciliation guarantee.

㉗ WANT: a partner reads a month's earnings as a card: gross, Shopify's cut, net
        └─ need: a per-month aggregation of the same transactions
           ⟹ ADD: GetMonthlyEarnings — ShopifyCutCents = gross − net, with a month status
                  of the least-settled state present
                  internal/application/service/revenue_metrics_service.go:130-179; the SQL
                  at persistence/revenue_repository.go:99-121; route /earnings/periods at
                  router.go:240
                  ⚠ A SECOND definition of "Shopify's cut", silently: gross − net includes
                    the derived processing fee, so this card reports ~18% where the Fee
                    Audit reports ~15% for the same month from the same rows. Nothing
                    reconciles them and nothing records the divergence.
                  ⚠ Its PAID_OUT branch (:165-167) is unreachable by ㉒.

㉘ WANT: a partner models a hypothetical charge against their own tier on the Earnings
        screen
        └─ need: the app's tier list, with the current one marked, available to the client
           ⟹ ADD (BUILT, BUT THE CONTRACT DOES NOT MATCH): GET /api/v1/tiers returns four
                  tiers keyed code / display_name / description / revenue_share_pct /
                  processing_fee_pct / is_reduced_plan (handler/fee_handler.go:284-326,
                  route router.go:478), while the client reads name / threshold_cents /
                  rate_pct / is_current_tier
                  (frontend-flutter/lib/models/earning_model.dart:263-275, fetched at
                  services/earnings_service.dart:39-53)
                  ⚠ Only `description` survives the round trip. Every live tier parses as
                    name "", ratePct 0, isCurrentTier false — so currentTier falls to
                    tiers.first (providers/earnings_provider.dart:162-164) and the on-screen
                    fee calculator computes a 0% revenue share for every partner
                    (:140-152).
                  ⚠ The mock fallback cannot rescue it: it triggers only on a null or EMPTY
                    live list (earnings_provider.dart:155-160), and four mis-parsed tiers
                    are neither. Unrecorded anywhere.
                  ⚠ The tiers endpoint is also app-independent — it lists the four
                    constants and never says which one the app is on, so there is no
                    is_current_tier for the client to have read.

CONSUMER: /fees/summary, /fees/breakdown and /fees/monthly feed the Analytics Profit &
          Expense tab (profit_tab.dart); /tiers feeds the Earnings screen's tier list
          (㉘); /reports/fee-audit feeds fee_audit_screen.dart;
          /reports/ledger-reconciliation feeds ledger_recon_screen.dart;
          /reports/earnings, /reports/payout-schedule and /reports/payout-history feed
          their three report screens plus two detail pages; /earnings, /earnings/periods
          and /earnings/status feed the Earnings screen. The transaction export carries
          EarningsStatus through as a string (export_service.go:212, :233). Nothing
          consumes VerifyTransaction (⑧).
          Corrected 2026-12-17 (review round 1): an earlier draft said the chat earnings
          module carries EarningsStatus too. It does not — grep of internal/chat/ for
          EarningsStatus / earnings_status / paid_out returns nothing, the module's tools
          select totals and transaction fields only (chat/modules/earnings/executor.go:
          35-38, :85-93) and chat/graphql/schema.graphql:127-138 has no such field.
```

## What the Fee Guard compares — and the nine preconditions for "Shopify underpaid you"

Two engines in this repo compare a fee to an expectation. Only one of them runs.

| | the shipped Guard (`buildFeeAudit`) | the unreached verifier (`VerifyTransaction`) |
|---|---|---|
| Grain | one calendar month of transactions | one transaction |
| ACTUAL side | Σ `ShopifyFeeCents` for the month — Shopify's own `shopifyFee`, truncated at ingestion (`fee_shared.go:65`) | `tx.ShopifyFeeCents` and the derived `tx.ProcessingFeeCents` (`fee_verification_service.go:66-67`) |
| EXPECTED side | gross × **the same month's observed rate, snapped to {0,15,20}** (`fee_shared.go:91-92`) | gross × **the app's stored tier**, tax excluded (`fee_verification_service.go:53`) |
| Tolerance | 1% of gross, on the revenue share only (`fee_shared.go:96`) | caller-supplied % of gross, on revenue share AND processing, independently (`:85-87`) |
| Where the stored tier is used | nowhere in the verdict — only for `tier_matches` and the "update your tier" note (`fee_shared.go:101-108`) | it IS the expectation |
| Runs? | yes, two endpoints | no caller |

The consequence of the EXPECTED row is the thing to understand about this product. Because
the shipped Guard derives its expectation from the fee it is auditing, **it cannot detect a
consistent overcharge at a legal tier rate.** If Shopify withheld 20% every month from a
developer entitled to 15%, every month's observed rate would be 20.0%, every month would
snap to 20, every variance would be zero, and the screen would read *"All clear — Shopify
charged the expected rate"* (`fee_audit_screen.dart:181`). What the Guard actually detects
is narrower and worth stating as what it MEANS rather than what it catches:

> **A flagged month means: this month's effective revenue-share rate is more than one
> percentage point away from the nearest of 0%, 15% and 20%.** The blind bands are exactly
> ±1pp around those three values. Everywhere else the Guard fires, and because 20 is the
> top of the grid, detection above 21% is unbounded — a 30% cut snaps to 20 and misses by
> ten points of gross. What a flag does NOT mean is "an overcharge": the four things that
> produce one are a mid-window tier crossing (⑫), a partially-unsynced fee, a month of
> genuinely mixed rates, and **refund composition** — `buildFeeAudit` sums every row the
> month returns (`fee_shared.go:58, :63-65`) including adjustment and credit rows, whose
> fixtures carry no `shopifyFee` at all, so a refund-heavy month depresses the observed
> rate and can flag on its own.

*Corrected 2026-12-17 (review round 1): an earlier draft said the Guard was "blind again
above half the gap between legal values", with a sensitivity range of [1%, 7.5%] of gross.
There is no tier above 20, so the upper half of that claim was false and would have told a
reader that a 25–30% cut is invisible. It is the one overcharge the Guard does catch. The
conclusion above is unaffected: the ingestion truncation moves an observed rate by well
under 0.05 of a point, far inside the ±1pp band, so a CONSISTENT overcharge at a legal
rate remains undetectable.*

`DERIVATION_FINDINGS.md` F32 records this subsystem's hazard as "the Fee Guard defaults an
unknown tier to 0% revenue share, flagging Shopify's real cut as a discrepancy — a false
'you were underpaid'", cited to `revenue_share_tier.go:144`. **The finding is stale, and its
cited cause was never the live one.** The 0% the Guard was comparing against came from ⑤,
`entity.NewApp`'s default — `PROD_TEST_TRACKER.md:245` says the app was "**configured**
SMALL_DEV_0" — not from the parse fallback at `:144`, which ⑦ shows is unreachable on all
five of its call sites. RPT-FEES-2 is the report of that false accusation happening in
production, and ⑪ is the fix. The live failure mode today is the opposite one: not a false
accusation, but a verdict that cannot accuse.

*Corrected 2026-12-17 (review round 1): an earlier draft tied F32's cited line, the parse
fallback, to RPT-FEES-2. The verdict (stale) stands; the cause was `entity/app.go:31`.*

### The preconditions

For a LedgerGuard screen to be entitled to tell a partner that Shopify took more than it
should have, all of the following must hold. Nine, enumerated from the code above; this is
the complete set for the fee comparison itself, and deliberately excludes presentation
(there is no surface that makes the claim in words — see below).

| # | Precondition | Holds? |
|---|---|---|
| 1 | The ACTUAL side is Shopify's own reported figure, not an inference | **Yes** — `shopifyFee`, straight from the Partner API (①). The one solid plank. |
| 2 | The EXPECTED side comes from a source independent of the actual fee | **No** — self-derived by snapping the observed rate (⑪). Holds only in ⑧, which never runs. |
| 3 | The stored entitlement reflects the developer's real contract | **No** — defaulted to 0% for every app (⑤) and unchangeable from the product (⑥). |
| 4 | Both sides are exact to the cent | **No** — truncation at ingestion on gross and fee (plan-and-price ⑱); the derived processing adds ~2c (②). |
| 5 | Every row in the compared period carries its fee | **Partly, in a different report** — a wholesale gap trips `processing_suspect` (⑲) on Ledger Reconciliation; a partial gap below ~15–20% of gross trips nothing, and the Fee Audit has no such check at all. |
| 6 | The expectation is lifetime-threshold aware (0% → 15% at $1M, split within the crossing month) | **No** — recorded as the known gap at `future.md:152`; the crossing month flags although the fee was correct (⑫). |
| 7 | The comparison grain matches the rate's grain | **No** — one calendar month of blended charges (⑯), where the rate can change mid-month. |
| 8 | All compared amounts are one currency | **No** — the report hardcodes `Currency: "USD"` (`fee_audit_report_handler.go:102`) while summing every row the month returns. |
| 9 | A flagged variance is labelled with a direction — who owes whom | **No** — the sign is computed AND rendered (`fee_audit_screen.dart:388`, `profit_tab.dart:178, :190` print `+`/`−`), but nothing labels it: both surfaces put either sign behind the same amber warning icon, with no copy saying which direction means Shopify took too much. |

One of nine holds outright; one holds partially, in another report. **No screen in this
product says "Shopify underpaid you."** The strongest words shipped are "a month is flagged
when the actual cut deviates by more than 1% of gross" (`fee_audit_screen.dart:146-147`) and
a comment — not UI — reading "Shopify may have charged the wrong rate"
(`fee_handler.go:216`). Where the product does assign blame, at ⑭, it blames the partner's
own configuration and treats Shopify's figure as correct. The gap between the wedge as
positioned (`REPORTS.md:224`, "the Guard differentiator") and the claim the arithmetic
supports is the subject of this document.

*Corrected 2026-12-17 (review round 1): an earlier draft said of precondition 9 that "no
surface uses" the sign. `fee_audit_screen.dart:388` and `profit_tab.dart:178, :190` both
render it; the defect is that it is unlabelled, not that it is discarded.*

## Detail

<details><summary>② ⑱ — why the ledger always reconciles</summary>

`ProcessingFeeCents` is not reported by Shopify. It is `gross − shopifyFee − net`, computed
once at parse time (`shopify_partner_client.go:752-756`) for non-refund rows with positive
gross and a positive remainder. Commit f2839d1 explains why the field was needed: without
it the first Ledger Reconciliation "flagged every month", because Shopify bakes a ~3%
processing deduction into `netAmount` and exposes no field for it.

The side effect is structural. The reconciliation report then checks
`gross == net + revenue_share + processing` — and the third term was *defined* as the gap
between the first and the other two. For every row that carries one, the identity is an
algebraic restatement, not a test. `residual` is therefore a count of rows the derivation
SKIPPED, not of money unexplained:

- rows where `remainder <= 0` (the gate at `:753`), where net already meets or exceeds
  `gross − shopifyFee`;
- refund and credit rows, excluded by charge type at `:752`.

The second is the common one, and the recorded explanation is too narrow. The handler
(`:27-29`) and the screen (`ledger_recon_screen.dart:142`, `:184`) both say a residual is
"usually a refund whose fee reversal hasn't synced". An ordinary refund whose reversal synced
perfectly also contributes, because the derivation that would have restored its processing
component is the one refunds are excluded from. Whether that contribution is the refund's
processing share or its whole net depends on the sign Shopify puts on `grossAmount` for an
`AppSaleAdjustment`; it is non-zero either way. The repo does record an answer, but only as
a test fixture: `shopify_partner_client_test.go:726` and `:853` both set
`GrossAmount: "-10.00"` with a negative net, and the pinned `ProcessingFeeCents == 0`
assertion (`:870-872`) depends on that negative gross failing the `grossCents > 0` gate.
So the negative-gross convention is **assumed by the tests and never verified against live
data**. The 1%-of-gross band (`:138`) hides the residual until refunds are a large fraction
of the month.

*Corrected 2026-12-17 (review round 1): an earlier draft listed the refund sign convention
as something it could not determine from the repo. It is recorded, as a fixture assumption;
the mechanism above holds under either sign.*

What this leaves is `processing_suspect` (⑲) as the single independent check in the report:
it does not ask whether the buckets sum, it asks whether the decomposition is plausible.
That is the one assertion in the Ledger Reconciliation report that can fail for a real
reason.
</details>

<details><summary>⑤ ⑥ ⑦ — the tier nobody can set, and the five defaults</summary>

There are five live defaults for an app's revenue-share tier, and they do not agree:

| Site | Default | Reachable? |
|---|---|---|
| `entity/app.go:31` (`NewApp`) | `SMALL_DEV_0` — 0% | Yes. Every app tracked through `POST /apps` (`handler/app.go:185`). |
| `migrations/000017:3` (column DEFAULT + COALESCE) | `DEFAULT_20` — 20% | Only for rows inserted without the column. |
| `revenue_share_tier.go:144` (`ParseRevenueShareTier`) | `SMALL_DEV_0` — 0% | No — the four repository callers read a CHECK-constrained, COALESCEd column; the fifth caller has no client. |
| `revenue_share_tier.go:53` (`RevenueSharePercent`) | 20% | No — it can only be reached with a tier value `IsValid()` rejects. |
| `frontend-flutter/lib/models/app_model.dart:44-52` (`_parseRevenueShareTier`) | `0.80` — a *retained* fraction, i.e. 20% | Yes, on every app list load — and it returns 0.80 for null AND for every string the backend actually emits (⑥). |

*Corrected 2026-12-17 (review round 1): an earlier draft said four and tabled only the
backend sites, although ⑥ two steps above cites the Flutter one. Five live; ADR-008
(`DECISIONS.md:172`) names a sixth in the stale Bloc app, `RevenueShareTier.fromCode()`.*

ADR-008 (`DECISIONS.md:161-179`) records the first and third as one decision and the
reasoning behind it — most Shopify app developers are indie developers on the reduced plan.
It does not mention the second or the fourth, and its stated mitigation ("Users can change
their tier in App Settings if they're on a different plan") describes a screen that does not
exist: `PATCH /apps/{appID}/tier` is registered at `router.go:220`, implemented at
`handler/app.go:292-333`, and called by nothing in `frontend-flutter/lib`.

Inside that handler, `if !tier.IsValid()` → 400 (`:313-316`) cannot fire, because
`ParseRevenueShareTier` returns a valid tier for every input. An unrecognised tier string
would be accepted as 0%, not rejected — a validation that reads like a guard and is a
pass-through. Nothing records this; `docs/designs/07-fees-and-payouts.md:55` files the
parse default as open question D5 but treats it as a live hazard in the verification path
rather than a dead branch behind an uncalled handler.

The practical effect of all of it: **every app in this system is configured 0%, permanently.**
Which is exactly the state RPT-FEES-2 found in production, and the reason ⑪ exists.
</details>

<details><summary>⑧ ⑨ — the engine that does the thing the product is sold for, and has no caller</summary>

`FeeVerificationService.VerifyTransaction` is the only code in the repository that compares
Shopify's fee against an entitlement stated independently of that fee. It computes four
discrepancies and an `IsVerified` verdict with a caller-supplied tolerance
(`fee_verification_service.go:46-90`).

Grep for it across the whole tree and you get: the definition; three tests
(`fee_verification_service_test.go:25, :58, :82`); ten mentions across three markdown
files (`developer/15:29, :54, :129, :134`; `designs/07:11, :34, :55, :66, :95`;
`designs/01:13`); and one activity diagram
(`docs/diagrams/puml/15-fee-calculation-activity.puml:31`). No caller in
`cmd/`, `internal/application/`, `internal/interfaces/` or `internal/chat/`. Its two
siblings on the same struct — `CalculateFeeSummary` and `CalculateTierSavings` — are both
wired (four call sites between them), which is why the service is constructed at all.

The docs record this in three incompatible ways, all in the same repository:
`docs/developer/15-revenue-share-fee-tracking.md:120` asserts the fee system "is not
directly exposed via HTTP endpoints" and `:121-123` that it IS used by the "Sync/rebuild
pipeline" (both false, in opposite directions); the same file at `:129` lists *"Wire `VerifyTransaction` into the
sync pipeline"* as a future extension point, contradicting `:121` two sections above;
`docs/designs/07-fees-and-payouts.md:11` documents its semantics as **FACT** with `file:line`
cites and never says it is unreached, while `:34` compares it to the report path as two live
alternatives and recommends "prefer detection".
</details>

<details><summary>⑪ ⑫ ⑬ — the snap, and the window it leaves</summary>

`snapToTierRate` (`fee_handler.go:253-266`) is a nearest-neighbour over `{0, 15, 20}`. Fed a
month's observed `shopifyFee ÷ gross`, it answers "which Shopify tier is this month
closest to", and that answer becomes the month's expected rate.

Three things follow, none of them recorded together:

1. **The verdict is scale-free in the wrong direction.** The flag threshold is 1% of gross
   (`fee_shared.go:96`), while the snap boundaries sit at 7.5% and 17.5%. So the Guard is
   blind below 1 percentage point of deviation, sensitive between 1 and 7.5, and blind again
   above 7.5 — because by then the observation has snapped to the neighbouring tier and the
   computed variance has collapsed back toward zero. A month at 19.9% and a month at 15.1%
   both pass; a month at 9.7% fails.
2. **9.7% is not hypothetical.** `future.md:152` records it as Zoko's live June — the $1M
   crossing month, part-billed at 0% and part at 15%. It snaps to 15, misses by 5.3 points
   of gross, and flags, although Shopify charged correctly throughout. `future.md:152` also
   records the correct fix (a lifetime-earnings-aware expectation that can split inside the
   crossing month) and the obstacle (`SyncHistoryStart` may postdate the crossing, so the
   lifetime total is not reconstructible from synced data alone).
3. **Detection keys off the revenue-share rate, not the effective rate**, and that invariant
   is deliberately pinned: `TestFeeAudit_ProcessingFeeDoesNotShiftTier` exists because 15%
   share + ~3% processing = 18% effective, which would snap to 20 and fabricate a mismatch.
   Commit f2839d1's second part records exactly this reasoning.

The alternative to self-derivation was never recorded as rejected. `PATCH /tier` (⑥) existed
before RPT-FEES-2 and was the designated way to make the stored tier correct; it went
unwired, the banner telling the user to use it shipped, and the expectation moved into the
data instead.
</details>

<details><summary>㉒ ㉓ — the status machine: three states, two assigned, one preserved by unreachable code</summary>

```
                     ProcessTransactions (every sync, on freshly fetched rows)
                                 │
            now < availableDate  ├──> PENDING
            now >= availableDate └──> AVAILABLE

                     PAID_OUT: no writer anywhere
```

`DetermineEarningsStatus` (`earnings_calculator.go:63-68`) is a two-way branch, and the
migration's backfill (`000018:16-19`) is the same branch in SQL. The only code that treats
PAID_OUT as meaningful — an early return so a disbursed charge is never demoted
(`entity/transaction.go:150-158`) — is called only by `UpdateStatuses`
(`earnings_calculator.go:112-118`), which has no caller.

Even if something wrote PAID_OUT, it would not survive: statuses are computed on the objects
freshly fetched from the Partner API, never on stored rows (`:79-89`, called at
`sync_service.go:189` and `transaction_processor.go:114`), and the upsert overwrites
`earnings_status` from `EXCLUDED` (`transaction_repository.go:51-53`, `:119-121`). The
"immutable once paid" rule holds inside one process and is undone by the next sync of that
row. `docs/developer/16-earnings-timeline.md:74` states the opposite ("skip — immutable once
paid"), and `:87` draws the arrow `AVAILABLE ──[Shopify disburses]──> PAID_OUT`, which is a
transition no code performs and no data source could trigger.

The eight read surfaces are: `/reports/earnings` (㉖), `/reports/payout-schedule` (㉔),
`/reports/payout-history` (㉕), `/earnings/status`
(`revenue_metrics_service.go:198-245`, three SQL aggregations at
`transaction_repository.go:483-559`), `/earnings/periods` (㉗), the store-health detail
(`handler/store_health.go:128`, `:190`), the subscription detail
(`subscription_detail_service.go:42`, `:146`) and the transaction export
(`export_service.go:212`, `:233`, `:262`, `:282`). Three publish a paid-out TOTAL that is
structurally zero — `/reports/earnings`, `/earnings/status` and store health
(`store_health.go:85`) — and a fourth, Payout History, is nothing but that total.

The schema also makes a whole class of defensive code unreachable: `earnings_status` is
`NOT NULL` with `CHECK (... IN ('PENDING','AVAILABLE','PAID_OUT'))` (`000018:7-8`, `:25`),
so the unknown-status filters and their warning logs in the Earnings report
(`earnings_report_handler.go:97-100`, `:152-171`) and the Payout Schedule
(`payout_schedule_report_handler.go:149-152`, `:165-167`) cannot fire.
</details>

<details><summary>㉘ — the tier list the client cannot read</summary>

`GET /api/v1/tiers` (`fee_handler.go:284-326`) emits, per tier:
`code`, `display_name`, `description`, `revenue_share_pct`, `processing_fee_pct`,
`is_reduced_plan`.

`RevenueShareTier.fromJson` (`frontend-flutter/lib/models/earning_model.dart:263-275`) reads:
`name`, `description`, `threshold_cents`, `rate_pct`, `is_current_tier`.

One key in common. Every live tier therefore parses as `name: ""`, `thresholdCents: null`,
`ratePct: 0`, `isCurrentTier: false`. `EarningsProvider.currentTier`
(`earnings_provider.dart:162-164`) falls through `firstWhere(isCurrentTier)` to `tiers.first`
and the Fees & Tiers calculator (`:140-152`) computes `shopifyFee = gross × 0%` for every
partner, labelled `0%`.

The mock fallback cannot save it. `tiers` returns mock data only when the live list is null
or **empty** (`:155-160`); four objects that parsed to nothing are neither — which is also
why `DERIVATION_FINDINGS.md` F21 ("falls back to mock tiers whenever live tiers are null or
empty") describes a path that, for this endpoint, does not fire. The live path wins and
renders zeros.

There is also nothing for `is_current_tier` to have been: the endpoint is app-independent,
a static list of the four constants, with no notion of which tier the caller is on. The
client's data model assumes an answer the API was never designed to give. Unrecorded
anywhere.
</details>

<details><summary>Where the reasons were looked for</summary>

Searched before writing any `reason unrecorded` or "unrecorded":

- `DECISIONS.md` — **ADR-008** (`:161-179`) is the one directly relevant ADR: the 0% default,
  its rationale, its two code sites, and the "App Settings" mitigation that does not exist.
  No ADR on the snap, the processing derivation, the 7-day delay, the 6% ceiling, the 1%
  tolerance or the earnings status machine.
- `PROD_TEST_TRACKER.md` — the richest source in the repo for this subsystem.
  `:241`/`:242`/`:244` (RPT-FEES-1: fees always zero, the fix, and the live verification that
  `shopifyFee` is pure revenue share), `:245` (RPT-FEES-2: the Guard caught the 0%-configured
  / 15%-actual mismatch and the snap was the fix), `:247` (RPT-PAYOUT-1: no Shopify payout
  feed; `nextPayoutDate` in the past, deferred), `:152`/`:154` (EARN-3 and the known
  `total_paid_out_cents: 0`).
- `future.md` — `:30` (PAID_OUT never populated, with a proposed time-based third state),
  `:31` (real payout events), `:150` (RPT-PAYOUT-1 carried forward, with the working patch
  and why it was deferred), `:152` (lifetime-threshold-aware Fee Guard, with the live
  0% → 9.7% → 15% trace).
- `IMPLEMENTATION_LOG.md` — `:1693-1746`, the earnings-tracking build; states the three-state
  lifecycle as intended, nothing on PAID_OUT's absence.
- `docs/designs/07-fees-and-payouts.md` — the as-built design for exactly this subsystem.
  D1–D7 at `:51-57` cover the hardcoded constants, the 6% heuristic, estimated payout dates,
  the unknown-tier default, no tax reconciliation and no currency detection. It does **not**
  record that `VerifyTransaction` has no caller, that `PATCH /tier` has no client, that
  `TaxOnFeesCents` has no writer, that the reconciliation identity is tautological, or the
  `/api/v1/tiers` contract mismatch — and `:15` asserts `net = gross − share − processing −
  tax` as FACT citing `transaction.go:117-120`, which is `TotalFeesCents`, a sum, not a
  derivation of net.
- `docs/developer/15-revenue-share-fee-tracking.md` and `16-earnings-timeline.md` — the two
  directly relevant developer docs; both read as specifications of intent and are quoted
  above where they contradict the code (15:120-123 vs 15:129; 16:74 and 16:87).
- `docs/REPORTS.md` — `:217`, `:218` (Payout Schedule / History, including the explicit
  PAID_OUT note), `:224` (Fee Audit as "the Guard differentiator").
- `verification.md`, `TEST_PLAN.md` — no entries specific to fee verification beyond the
  test names design 07:66 already lists.
- Code comments — dense and load-bearing in this subsystem, and quoted in the steps:
  `shopify_partner_client.go:744-752`, `fee_shared.go:36-41` and `:84-88`,
  `ledger_reconciliation_report_handler.go:19-29` and `:47-52`,
  `earnings_calculator.go:10-13`, `payout_schedule_report_handler.go:21-28`,
  `payout_history_report_handler.go:126-133`.
- `git log -S` on `remainder := grossCents`, `snapToTierRate`, `processingSuspectPct`,
  `EarningsStatusPaidOut`, `NO separate processing` — commit **f2839d1** (#77) is the one
  commit body carrying real reasoning, reproduced in ② and ⑱; **23198a2** (#67) reverted an
  erroneous +2.9% in the expected baseline the day before it.
</details>

## The reusable core = 7 pieces

1. **One field from the platform, everything else derived.** A single authoritative number
   from the upstream API (here: the retained fee) and a residue term defined as whatever is
   left over. The residue makes the books balance and makes the balance uninformative.
2. **A self-referential expectation.** When the configured expectation proves unreliable,
   deriving it from the observation makes every report pass — and silently converts an audit
   into a consistency check. If you do this, say in the UI what the expectation now is: this
   repo's one honest sentence is the footnote under the table.
3. **Snap-to-known-values as noise suppression.** Rounding an observation to the nearest
   legal value tolerates dirty data and buys it with dead bands — one of width ±tolerance
   around EACH legal value, and nowhere else. The grid's *top* value is special: beyond it
   there is no next value to snap to, so deviation above the top is detected without limit.
   Know which of your bands are blind before you quote a sensitivity.
   *Corrected 2026-12-17 (review round 1): this item previously said the detector is "blind
   again above half the gap between legal values", which is only true between two values.*
4. **A default that is a claim.** Defaulting a contractual attribute to the most common value
   is reasonable; shipping it without the write path that lets a user correct it turns the
   default into an assertion. Ship the setter in the same change as the default.
5. **A three-state machine with two writers.** The third state is a placeholder for a data
   source you do not have. Every consumer that buckets by status then publishes a
   permanently-zero total as if it were measurement.
6. **Estimate labelling is per-surface, not per-value.** The same +7-day estimate is
   disclosed on one screen and unlabelled on two others, because the disclosure lives in UI
   copy rather than in the value. Carry the "estimated" bit with the number.
7. **A contract mismatch that fails silently to zero.** Permissive JSON parsing with
   defaults turns a renamed field into a plausible number. Zero-valued money is the worst
   possible default, because it looks like an answer.

## What this does not include

- **The ingestion truncation itself** — the three `int64(dollars * 100)` sites, their blast
  radius and what they do not reach are [`plan-and-price.md`](plan-and-price.md) ⑱ and its
  Detail toggle. Used here as an input (②, precondition 4) and not re-derived.
- **The shared report plumbing** — auth, `resolveAppFromRequest`, the `?months=` and
  `?from/to` conventions, the two paging idioms, CSV, the 503 convention, and why Payout
  History is empty: [`reports-layer.md`](reports-layer.md).
- **Tenant isolation.** `resolveAppFromRequest` is the single app-resolution path for all of
  these endpoints and its ownership behaviour is [`auth-and-tenancy.md`](auth-and-tenancy.md)'s
  subject, not this one.
- **Where transactions come from** — the fetch, the three-wave order, locking and crash
  recovery: [`sync-pipeline.md`](sync-pipeline.md). This chain begins at
  `parseTransaction`.
- **MRR, ARPU, churn and the risk ladder.** They consume `GrossAmountCents` and
  `BasePriceCents`, not the fee fields; see [`ledger-rebuild.md`](ledger-rebuild.md) and
  [`risk-and-cancel-trap.md`](risk-and-cancel-trap.md).
- **Demo mode.** Every screen named here has a mock provider; whether a live partner can see
  mock fee data is [`demo-mode.md`](demo-mode.md)'s question. The one mode-adjacent fact
  used here is that the tiers mock cannot fire (㉘).
- **The partner's own billing** — what LedgerGuard charges its users, and whether the Guard
  is gated behind a paid tier (design 07 marks that UNKNOWN). Different "tier" entirely.
- **Whether Shopify's published rates are the rates in `revenue_share_tier.go`.** Two of
  the four are live-validated for one app — `PROD_TEST_TRACKER.md:244` pins 15% ("lands on
  exactly 15.00%") and `future.md:152`'s 0% → 9.7% → 15% trace pins 0% — but 20% and the
  2.9% processing constant are taken on trust from ADR-008, nothing validates any of them
  against Shopify's current policy or for a second app, and design 07 D1 records that a
  change is a redeploy.
  *Corrected 2026-12-17 (review round 1): an earlier draft said nothing validates the
  constants, which its own ① contradicts.*
