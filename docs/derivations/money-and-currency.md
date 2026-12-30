# Money and currency

Verified against ledgerguard@50fd96d, 2026-12-25.

> **Review changed what this document concludes.** The first draft said the converter's own
> package means "the compiler, not a test, enforces the boundary" at ⑩. That is false — Go's
> `internal/` rule does not restrain siblings, and the import builds cleanly. It also claimed
> the CSV exports carry a native currency; they carry none. Four of its counts were wrong, each
> inherited from a commit subject rather than from the tree. Corrections are dated in the steps
> rather than silently folded in, because how a claim was wrong is usually more useful than the
> corrected claim.

**This chain explains where a money figure loses its unit, and what had to be added to give it
one back.** Thirteen `fix:` commits landed on the branch that produced this document, and nearly every one is a symptom of a single break: the amount and the currency are
separated at ④ and reunited by a guess at ⑤. None of them looks related to the others until the
chain is drawn — which is the reason to draw it. If you read one section, read *Where the unit
goes missing — five places, and only one of them looks like a bug*.

```
① WANT: a developer sees what Shopify actually charged their merchants
        └─ need: the amount AND the denomination, because a number without a
                 unit is not a quantity of anything
           ⟹ ADD: parseAmounts reads currencyCode off grossAmount, falling back
                  to netAmount only when gross carries none
                  backend/internal/infrastructure/external/shopify_partner_client.go:892
                  ⚠ Until 2026-12-25 this seeded `currency = "USD"` and then asked
                    `if currency == "USD"` to mean "has anything set this yet?". USD is a
                    currency partners are genuinely paid in, so the two cases were
                    indistinguishable: a transaction whose gross really WAS USD had its
                    currency overwritten by the net's, and a transaction with no amounts at
                    all was stored as USD out of nothing.

② WANT: the same figures after a restart, without re-asking Shopify
        └─ need: the currency persisted beside the amount, not re-derived
           ⟹ ADD: transactions.currency, VARCHAR(3)
                  backend/migrations/000004_create_transactions_table.up.sql:9
                  ⚠ Declared DEFAULT 'USD' until migration 000056 dropped it. Existing rows
                    are deliberately NOT backfilled: a historical 'USD' may be true or may be
                    the old sentinel, and nothing can now tell them apart. Guessing would
                    fabricate exactly what 000056 removes.

③ WANT: "what is this store paying me per month", not a list of charges
        └─ need: one current state per store, derived from its charge history
           ⟹ ADD: the ledger rebuild, which sets a subscription's currency from its
                  LAST recurring charge
                  backend/internal/domain/service/ledger_service.go:291
                  ⚠ One scalar per store. A store billed in two currencies over its life
                    reduces to one here, before any report sees it — which is why fixing
                    mixed-currency reporting cannot start at the report.

④ WANT: trends, and KPIs that survive losing the database
        └─ need: a daily record of the computed figures, replayable from transactions
           ⟹ ADD: daily_metrics_snapshot — four *_cents columns and, until 2026-12-25,
                  NO currency column at all
                  backend/migrations/000006_create_daily_metrics_snapshot_table.up.sql
                  ⚠ THIS IS THE BREAK. The amount is stored; the unit is not. Everything
                    downstream is a consequence.
           ⟹ ADD (2026-12-25): daily_metrics_snapshot.currency, written by the metrics
                  engine from the subscriptions it computed from, transactions second,
                  "" when neither says
                  backend/migrations/000057_snapshot_currency.up.sql
                  backend/internal/domain/service/metrics_engine.go:117,150
                  backend/internal/domain/entity/daily_metrics_snapshot.go:40

⑤ WANT: a report that says "$12,340", not "12340"
        └─ need: a currency to put in front of the number the snapshot handed over
           ⟹ ADD: reportCurrency — the first non-empty currency in the set
                  backend/internal/interfaces/http/handler/report_currency.go:39
                  ⚠ A GUESS, and necessarily so while ④ had no unit: the number came from
                    one table and its label from another. Until 2026-12-25 thirteen sites in
                    thirteen files fabricated a currency, in three shapes: 8 inline
                    `currency := "USD"` loops, 3 helpers ending `return "USD"`, and 2 reports
                    stamping the literal on the response without reading the data at all.
                    "We do not know" was indistinguishable from "it is dollars" — the same
                    sentinel defect as ①, one layer up.
                    ⚠ Corrected 2026-12-25: an earlier draft said "~17 sibling sites … ended
                      `return "USD"`", inheriting a wrong count from a commit subject and
                      describing three different mechanisms as one.
                  ⚠ Still wrong for a MIXED set: the caller sums cents across currencies and
                    labels the total with whichever came first (F27). Storing the unit at ④
                    does not fix that; it makes it visible in the data instead of re-guessed
                    per handler.

⑥ WANT: to know whether mixed currencies are a real problem before spending a sprint on it
        └─ need: a count of what the data actually contains, not an inference about Shopify
           ⟹ ADD: CurrencyBreakdown — distinct currencies AND unknown-currency rows,
                  reported separately
                  backend/internal/domain/service/ledger_service.go:519 (transactions),
                  :537 (SubscriptionCurrencyBreakdown — the variant ⑤'s guard calls),
                  :555 (the shared implementation both delegate to)
                  ⚠ Its first version dropped empty currencies silently, so a set that was
                    one third unknown reported "one currency, no problem". "Three currencies"
                    and "one currency plus 400 unknowns" are different findings with
                    different fixes.

⑦ WANT: the figure rendered the way a person in this locale reads money
        └─ need: a formatter taking the amount and the currency code separately —
                 ISO 4217 says WHAT the money is, BCP 47 says HOW to write it, and
                 they are different axes
           ⟹ ADD: formatMoneyCents, NumberFormat.simpleCurrency(name:), rendering
                  NO SYMBOL AT ALL when the currency is ""
                  frontend-flutter/lib/core/format/money.dart:36
                  ⚠ simpleCurrency, not currency: the latter renders "EUR29.00" where the
                    former renders "€29.00". Verified live, 2026-12-25.
                  ⚠ Five screens hardcoded '$' until 2026-12-25, so a partner paid in EUR
                    read their earnings with a dollar sign. In a revenue product that
                    misstates the money rather than merely looking wrong.

⑧ WANT: an India-based owner reads their USD earnings in rupees
        └─ need: a rate for the right date, held somewhere our own request path can reach
           ⟹ ADD: fx_rates, append-only, with rate_date (the date the rate is FOR) and
                  observed_at (when WE fetched it) as separate columns
                  backend/migrations/000058_create_fx_rates.up.sql
                  ⚠ Separate because FX markets close: a Saturday charge converts at
                    Friday's rate_date, and a reader must SEE that rather than infer it.

⑧bis WANT: rates in the table without anyone running a script
        └─ need: something that fetches them, and keeps fetching after an outage
           ⟹ ADD: FrankfurterClient.FetchRange — keys every row off the RESPONSE's own
                  date, never the requested one
                  backend/internal/infrastructure/external/frankfurter_client.go:99-106
                  ⚠ This is where ⑨'s warning is load-bearing. Frankfurter answers a date it
                    has no rate for with the nearest EARLIER one, in the body, silently. A
                    client labelling rows with the date it asked for would make every
                    downstream staleness check compare a date to itself and always pass.
           ⟹ ADD: PostgresFXRateRepository — LatestOnOrBefore ordered by rate_date DESC,
                  observed_at DESC, LIMIT 1
                  backend/internal/infrastructure/persistence/fx_rate_repository.go
           ⟹ ADD: FXRateScheduler, watermark-driven: read MAX(rate_date), fetch that+1
                  through today as ONE time-series request
                  backend/internal/application/scheduler/fx_rate_scheduler.go:73-79
                  ⚠ Deliberately NOT the target-hour pattern the other three schedulers use.
                    They keep lastRunDate in memory and only act when now.Hour() == target,
                    so a restart inside that hour re-runs and an outage across it skips the
                    day. Catch-up sync survives that via lookbackDays; an append-only rate
                    table does not — a skipped day is a permanent hole. The watermark makes
                    a multi-day outage self-heal and makes the backfill and the daily job the
                    same code path.
                  ⚠ fxRateFloorDate (:38) bounds the first run. It was 2024-01-01 until
                    2026-12-25; because ⑨ prices each row at its own date and the earnings
                    report stops on the first failure, ONE pre-floor charge 503'd the WHOLE
                    report. Now 2005, pinned between the euro (1999) and Shopify's founding
                    (2006) by TestFXRateScheduler_DefaultFloorPredatesShopify. Widening moves
                    the cliff; it does not remove it.

⑨ WANT: conversion that does not silently serve a stale rate as today's
        └─ need: a lookup that reports which rate it used, and refuses when too old
           ⟹ ADD: currency.Converter — ConvertFlow (each row's own transaction date)
                  and ConvertAtPeriodEnd (one rate for the period), returning Converted,
                  never a bare number
                  backend/internal/domain/currency/converter.go:83,101
                  ⚠ Two methods so the caller must choose. MRR is each store's last charge
                    (③), so per-row dates would price one figure in as many historical rates
                    as there are stores, and move it when a billing day rolls over rather
                    than when anything happened.
                  ⚠ Frankfurter never errors on a date INSIDE its published range — it
                    returns the nearest earlier rate with no warning. Outside the range it
                    does return non-2xx, which is why the floor at ⑧bis is pinned after the
                    euro's introduction. Without the 10-day staleness bound a dead
                    sync job serves March's rate in December, and every figure looks current.

⑩ WANT: the ledger replay to keep producing the same snapshot from the same transactions
        └─ need: conversion kept out of the replay, where a rate table would make a
                 snapshot a function of (transactions, rates-as-of-now)
           ⟹ ADD: an import-scan guard over EVERY non-test file in the replay's package,
                  discovered by directory walk, with a vacuity check
                  backend/internal/domain/service/conversion_not_in_replay_test.go:67
                  ⚠ Corrected 2026-12-25. An earlier draft of this step — and the pull
                    request that shipped it — said the converter living in its own package
                    means "the compiler, not a test, enforces the boundary". THAT IS FALSE.
                    Go's internal/ rule restricts imports from OUTSIDE the parent of
                    internal/; two siblings under the same internal/ import each other
                    freely. Verified: adding an import of .../domain/currency to package
                    service builds with exit 0. The boundary is enforced by a test, and only
                    as well as that test is written.
                  ⚠ The guard was defeated twice before it held, both times by a helper one
                    hop away: first a name list beaten by NewCurrencyConverter(nil).convert,
                    then an import check over two named files beaten by a same-package
                    helper returning the type (Go's := inference means the CALLING file needs
                    no import). Reading the whole directory is what fixed it. See the test's
                    own header.
                  ⚠ STILL OPEN: a two-package hop — service imports X, X imports currency —
                    evades a per-directory import scan. Accepted, not fixed; closing it needs
                    go/types or a transitive go list -deps check.
                  ⚠ The re-derivability test CANNOT catch any of this: both replays read the
                    same rate table milliseconds apart, so they agree with each other while
                    both being wrong. The guard asserts the absence of the dependency, which
                    is observable where the instability is not.

CONSUMER: FOUR backend endpoints convert — /metrics/latest and /metrics (different period
semantics; only the second honours a date range), /reports/mrr and /reports/earnings. The
Flutter app reaches three of them, never calling /metrics/latest. Around 20 report screens
render money through ⑦ and about 21 report routes exist, but the two sets are not the same
population — three of the four conversions live on the metrics endpoints, which are not
report routes. Everything else — the other report screens, forecasting, the trend chart, and
the whole payout surface — reads the native currency from ⑤ and formats with ⑦.
⚠ Corrected 2026-12-25: an earlier draft said "three of ~21", drawing numerator and
  denominator from different sets, and claimed the CSV exports read from ⑤ and format with
  ⑦. Both halves of that were false — see ④bis.
```

## Where the unit goes missing — five places, and only one of them looks like a bug

A reader looking for "the currency bug" finds the hardcoded `'$'` in the Flutter screens,
because that is the one that looks like a mistake. It is the least important of the four.

1. **①, at ingestion** — `"USD"` used as the marker for *unknown*. Invisible because the value
   is plausible: a USD-denominated row and a row nobody told us about are the same bytes.
2. **③, at the rebuild** — a store's charge history collapses to one currency. Invisible
   because it is *correct* for the single-currency case, which is almost all of them.
3. **④, at the snapshot** — the number is stored and the unit is not. **Invisible because
   nothing errors:** an `int64` of cents is a perfectly good `int64` with no currency beside
   it, and every consumer reads it happily.
4. **④bis, at the CSV export** — `writeEarningsChargesCSV` and `writeMRRPlansCSV` append the
   `currency` and `rateDate` columns **only when a conversion was requested**
   (`earnings_report_handler.go:391`, `mrr_report_handler.go:380,386`). So the *native* CSV —
   the default — leaves the product carrying `mrrCents`, `gross` and `net` with no
   denomination anywhere in the file. Of the five this is the worst, because a spreadsheet
   outlives the screen it came from and is the one artefact a partner pastes into their own
   accounting.
   *Added 2026-12-25: this entry was missing from the first draft, which listed four places
   and read as exhaustive — precisely the failure the section warns about.*
5. **⑦, at the screen** — a hardcoded symbol. **The only one that looks like a bug**, and the
   only one a person could notice by reading the UI.

The first four are absences. The fifth is an assertion. A reader fixes the fourth, sees
money with a currency symbol, and concludes the system knows what currency it is in.

A sixth, in a third table: `user_preferences.currency` defaulted to `'USD'`
(`migrations/000040`), so a preference nobody set read back as a deliberate choice — the same
sentinel in a third place, fixed by `migrations/000059` with a backfill, justified because
nothing had ever read that column.

**What makes ④ the load-bearing one:** you cannot convert, compare, or safely total a number
with no unit. Every downstream defect — the thirteen fabrication sites, the guess at ⑤,
F27's cross-currency sums, a converted figure that cannot say what rate produced it — is
reachable only because the amount travelled without its denomination. Giving the snapshot a
currency is the prerequisite, which is why it had to precede the conversion work rather than
follow it.

## The measurement that was nearly taken with a broken instrument

⑥ exists to answer one question: does this product actually hold multi-currency data? The
answer gates per-currency bucketing, which is a sprint.

The detector was built, committed, and **unsound**, for the reason in ①: with `"USD"` standing
in for unknown, it could only ever report one currency. Had it been run and reported, "no
multi-currency data found" would have been quoted as evidence for a decision, and the truth
was "I cannot see".

The general shape, which this corpus has now produced four times: **never use a valid value as
the marker for a missing one.** `"USD"` for unknown-currency, `0` for keep-audit-logs-forever,
`DateTime.now()` for an unparsed date, `tx.CreatedAt` for a business date. In each case the
absent case silently became a real-looking answer, and in each case a guard was written against
the symptom before anyone noticed the instrument was broken.

## Detail

<details><summary>① — why a sentinel that is a legal value is unrecoverable</summary>

`parseAmounts` seeded `currency = "USD"` and tested `currency == "USD"` to mean "unset". Two
consequences, one obvious and one not. The obvious: a transaction whose gross genuinely was USD
had its currency replaced by the net's. The subtle one is permanent — rows written before
2026-12-25 cannot now be classified. A `'USD'` row may be a real dollar charge or a row nobody
told us about, and nothing distinguishes them, which is why `migrations/000056` drops the
default and deliberately declines to backfill. Contrast `migrations/000059`, which *does*
backfill `user_preferences.currency`, justified by the fact that nothing had ever read it, so
every historical value had identical (zero) effect whatever its origin.

</details>

<details><summary>③ — "last" is genuinely last, and the comparator exists for a reason</summary>

`buildSubscriptionFromTransactions` sorts ascending by `(TransactionDate, ShopifyGID, ID)`
(`ledger_service.go:224-232`) and takes `recurringTxs[len-1]` (`:248`). The total-order
comparator is there because ties were otherwise resolved non-deterministically — the same
defect class as the unordered single-row finders this repo has fixed three times (F73, F83,
the subscription-status finder).

</details>

<details><summary>⑤ — the asymmetry between the native and converted paths</summary>

Conversion path: `mrr_report_handler.go:147` and `metrics.go:184` call
`SubscriptionCurrencyBreakdown` and 503 on `unknown > 0 || len(known) > 1`, refusing before
converting any row. Native path: `displayCurrency == ""` skips the block entirely, sums across
currencies and labels the total with `reportCurrency`'s first non-empty value.

So the same mixed dataset yields a refusal when converting and a confidently wrong number when
not. That asymmetry is new on this branch and is recorded in `future.md` rather than fixed —
per-currency buckets need a child table whose parent carries no totals, because re-keying the
snapshot would silently change what three repository methods mean across 26 call sites.

> **Partly closed 2026-12-30 (F27, user-visible-defects Task 4).** The asymmetry this
> section names is now closed for exactly the two endpoints it names: `mrr_report_handler.go`
> and `earnings_report_handler.go` both run the SAME `SubscriptionCurrencyBreakdown`/
> `CurrencyBreakdown` check on the native path now, 503ing on `len(known) > 1` (an all-unknown
> set is deliberately NOT refused — that is the pre-existing honest `""` case, not this
> defect). Decision: **refuse**, not convert (would invent a rate nobody asked for) or split
> (the per-currency-bucket redesign this section already says is a sprint). The other ~14
> report handlers that read `reportCurrency`/`reportCurrencyFromSubs` have no breakdown check
> at all and still sum+mislabel a mixed set — this fix is scoped to the two handlers this
> section had already diagnosed, not a general-purpose guard.

</details>

<details><summary>⑥ — the detector that was built with a broken instrument</summary>

`CurrencyBreakdown` (`ledger_service.go:519`) and `SubscriptionCurrencyBreakdown` (`:540`) both
delegate to `currencyBreakdown` (`:555`), which returns distinct currencies and the
unknown-currency count separately. Its first version dropped empties silently.

The sequencing matters: the detector was committed *before* ① was fixed, so at that moment it
could only ever return one currency. Had its output been quoted — and the plan intended to
quote it, to decide whether per-currency bucketing was worth a sprint — "no multi-currency
data found" would have been read as evidence when the truth was "the instrument cannot see".

</details>

<details><summary>⑩ — three versions of one guard, and why output comparison cannot work here</summary>

v1 forbade five identifier names; defeated by `NewCurrencyConverter(nil).convert(...)`, since
the constructor was not on the list. v2 moved the converter to its own package and checked
imports in two named files; defeated by a same-package helper returning `*currency.Converter`,
because Go's `:=` inference means the calling file needs no import of its own. v3 reads every
non-test file in the directory and holds against both.

The reason this cannot be tested by comparing snapshots: two replays read the same `fx_rates`
table milliseconds apart, so they agree with each other while both being wrong. The guard
therefore asserts the *absence of the dependency edge*, which is observable, rather than the
stability of the output, which is not.

</details>

## The reusable core = 8 pieces

Strip the Shopify and LedgerGuard names out and this is the shape anyone storing money faces:

1. **A unit column beside every amount column**, at every layer it is persisted — including
   derived caches, which is the one people skip because the cache "is just numbers".
2. **A distinct marker for "unknown" that is not a legal value.** Empty string, null, a
   separate boolean — anything a real datum cannot be.
3. **A formatter that renders the unknown case as missing**, not as a default. An unlabelled
   number reads as incomplete; a mislabelled one reads as a fact, and only one of those
   misleads.
4. **A detector over the actual data** before deciding whether a class of bug is reachable —
   and a check that the detector's own inputs are sound.
5. **Rates in your own append-only table**, keyed by the date the rate is FOR separately from
   when you fetched it, so nothing on a request path depends on a third party being up.
6. **Two conversion policies, never mixed in one view:** realised flows at their own date,
   point-in-time balances at one closing rate. Mixing them produces a figure priced in a basket
   of historical rates that moves when nothing happened.
7. **A converted figure carries its basis in its TYPE, not beside it.** `Converted{AmountCents,
   Currency, RateDate, Rate, Source}` with no bare-number return path, so no caller can render
   a converted number without saying what produced it (`currency/converter.go:50-62`). The most
   portable idea here.
8. **A boundary you believe the compiler enforces may only be enforced by a test**, and a
   name-based guard is defeated by a helper one hop away. This cost three review rounds on this
   branch, and the first draft of this very document asserted the opposite (⑩).

## What this does NOT include

- **F27 is not fixed.** A report over a genuinely mixed-currency set still sums across
  currencies and labels the total with one of them *on the native path*. The conversion path
  refuses with a 503; the native path does not, and that asymmetry is new. Per-currency
  buckets need a child table whose parent carries no totals — re-keying the snapshot would
  silently change what three repository methods mean across 26 call sites.
- **Nothing here is accounting-grade.** ECB publishes its reference rates "for information
  purposes only", a USD→INR rate here is a cross-rate derived through EUR, and the conversion
  uses float64. Anything reconciled against a bank statement needs decimal arithmetic, the
  RBI reference rate, and the settlement date — which this product does not ingest.
- **The payout surface is unconverted and largely unpopulated** — `PAID_OUT` is written by
  nothing, so Payout History is structurally empty. See
  `docs/derivations/earnings-and-fees.md`.
- **The display preference reaches 3 of ~21 money surfaces.** A user with INR selected sees ₹
  on three screens and native elsewhere, with nothing marking which is which. Recorded in
  `future.md`.
- **Locale is not addressed.** ⑦ formats in the *viewer's ambient* locale; there is no
  language selection and no BCP 47 tag anywhere. The currency axis is handled, the locale axis
  is defaulted.
