# Currency display (native / USD / INR) — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:executing-plans (or
> subagent-driven-development) to implement this plan task-by-task.
>
> **Reviewed three times before writing.** Each review overturned the previous proposal; the
> corrections are recorded inline rather than quietly folded in, because the reasoning is the
> most useful thing here.

**Goal:** A user preference that displays money in the Shopify-native currency, USD, or INR —
without making any existing number less true.

**Architecture:** Rates sync once per day into our own `fx_rates` table; everything reads that
table, so no request path ever calls an external API. Conversion happens **only at the HTTP
handler boundary** — never inside the ledger rebuild or the snapshot replay, which stay pure
functions of the transaction set.

**Tech Stack:** Go, Postgres, chi, Flutter. One new external dependency (Frankfurter), one new
table.

**Spec:** this document. Prior art: `docs/derivations/earnings-and-fees.md`, ADR-062.

## Why the first three tasks exist

The feature everyone wants is Task 4. It cannot be built first, for a reason that is structural
rather than procedural:

**You cannot convert a number that does not carry a currency.** `daily_metrics_snapshot` has ten
`*_cents` columns and **no currency column** (`migrations/000006`), and `entity.DailyMetricsSnapshot`
has no currency field. The MRR headline is a currency-less integer from that table, while its
*label* comes from the first non-empty subscription currency
(`mrr_report_handler.go:150-162`) — the number and its label already come from different places.

And **you cannot know whether multi-currency data exists**, because `parseAmounts` uses `"USD"`
as both the "unset" sentinel and a legitimate value (`shopify_partner_client.go:874`), with
`migrations/000004:9` defaulting the column to `'USD'` as well. Any measurement taken today can
only report one currency. A detector was built and pushed on 2026-12-25 with exactly this flaw;
Task 1 fixes its input before anyone cites its output.

## Global Constraints

- **Conversion at the HTTP boundary only.** Not in `RebuildFromTransactions`, not in
  `BackfillHistoricalSnapshots`. Those are pure functions of the transaction set today and
  `TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays` is why the disaster-recovery plan
  may say "just re-sync it". Converting inside the replay makes a snapshot a function of
  `(transactions, rates-as-of-now)`; a day whose rate was missing on replay N converts differently
  on replay N+1. **The existing guard test would stay green** — both replays read the same table
  milliseconds apart — so this would break the property with no red test anywhere.
- **No second converted amount is stored.** Rates are stored; converted amounts are computed.
- **`fx_rates` is append-only.** A corrected rate is a new row, never an `UPDATE`.
- **Every converted figure travels with its basis**: the `rate_date` actually used and the source.
  A converted number must never be renderable as if it were native.
- **Two conversion policies, never mixed in one chart:**
  - *realised flows* (earnings, fees, charges, refunds) → the last trading day **on or before** the
    transaction date;
  - *run-rates and point-in-time balances* (MRR, revenue-at-risk) → **one rate for the whole
    period**, the reporting date's. MRR is each store's LAST recurring charge
    (`ledger_service.go:261`, `entity/subscription.go:281`) — converting each at its own date gives
    a run-rate priced in as many historical rates as you have stores, which moves when a store's
    billing day rolls over rather than when anything happens. IAS 21 / Ind AS 21 §21-23.
- **Forecasting is excluded from conversion.** `forecast_handler.go:77` fits a regression over 12
  months of snapshots; fed converted figures it extrapolates **FX drift as revenue growth**.
  Forecast natively, convert the single output figure if at all.
- **Nothing converted may be presented as reconcilable.** ECB publishes reference rates "for
  information purposes only" and discourages transactional use. Payout and reconciliation surfaces
  get native figures or an explicit label.

## Review Focus

1. **A missing rate rendering as a real number** — the Frankfurter API never errors on an absent
   date; it silently returns the nearest earlier one. Without a staleness bound this is a textbook
   silent failure.
2. **Re-derivability** — a test that proves conversion is absent from the replay, not merely that
   two replays agree (they would agree while both being wrong).
3. **The sentinel** — `""` must mean unknown everywhere, and an unknown currency must never be
   silently rendered as USD.
4. **Weekend and holiday month-ends** — a month ending on a Saturday takes a rate from the previous
   month; Good Friday + Easter Monday is a four-day gap.
5. **The dead preference** — a setting that persists and changes nothing is worse than no setting.

---

### Task 1: Stop `"USD"` meaning "unknown"

**Files:**
- Modify: `backend/internal/infrastructure/external/shopify_partner_client.go:873-888`
- Create: `backend/migrations/000056_transactions_currency_no_default.up.sql` / `.down.sql`
- Modify: `backend/internal/domain/service/ledger_service.go` (the detector pushed on
  `fix/detect-mixed-currency`)
- Test: `backend/internal/infrastructure/external/shopify_partner_client_test.go`

**Interfaces:** `parseAmounts` returns `currency == ""` when no amount carried one.

This is one hour of work and it decides everything downstream. `"USD"` is simultaneously the
sentinel for *unset* and a real currency, so a transaction whose gross **is** USD has its currency
overwritten by the net's, and a transaction with no amounts at all is stored as USD out of nothing
— the client's own comment at `:861` says that path is reachable.

- [ ] **Step 1: Write the failing tests.**
      - `TestParseAmounts_NoAmountsYieldsNoCurrency` — a node with neither amount returns `""`,
        not `"USD"`.
      - `TestParseAmounts_GenuineUSDGrossIsNotOverwritten` — gross `USD`, net `EUR` → `USD`. This
        fails today: the `currency == "USD"` check reads a real value as "unset".
      - `TestParseAmounts_NetFillsOnlyWhenGrossAbsent` — no gross, net `INR` → `INR`.
- [ ] **Step 2: Run them; confirm each fails for its own reason, not a compile error.**
- [ ] **Step 3: Implement** — seed `currency = ""`, gate the net fallback on `currency == ""`, and
      log at Warn when a transaction ends with no currency.
- [ ] **Step 4: Migration** — drop `DEFAULT 'USD'` from `transactions.currency`. Existing rows are
      NOT rewritten: a historical `'USD'` may be true or may be the sentinel, and guessing which
      would fabricate exactly what this task removes. Say so in the migration comment.
- [ ] **Step 5: Correct the detector** — `DistinctCurrencies` must also report how many
      transactions carry **no** currency. "Three currencies" and "one currency plus 400 unknowns"
      are different findings and the current version cannot tell them apart.
- [ ] **Step 6: Run the full suite.**
- [ ] **Step 7: Mutation-verify** — restore the `"USD"` seed and confirm
      `GenuineUSDGrossIsNotOverwritten` goes red.
- [ ] **Step 8: Commit** `fix(shopify): "USD" was both the unknown-currency sentinel and a value`

---

### Task 2: Show the currency we already have

**Files:**
- Modify: `frontend-flutter/lib/providers/dashboard_provider.dart:272`,
  `lib/screens/dashboard/dashboard_screen.dart:395`,
  `lib/screens/reports/ledger_recon_screen.dart:21`,
  `lib/screens/reports/customer_insights_screen.dart:21`,
  `lib/screens/reports/fee_audit_screen.dart:21`
- Modify: `frontend-flutter/lib/screens/settings/settings_screen.dart:250-261`
- Test: `frontend-flutter/test/providers/dashboard_provider_test.dart`

**Independently worth doing, and a prerequisite:** "native" is not a mode this app can render
today. Twenty report screens already use `NumberFormat.simpleCurrency(name: currency)` from the
API's own field; the dashboard and four report screens hardcode `'\$'`.

`simpleCurrency`, not `currency` — `NumberFormat.currency(name: 'EUR')` prints `EUR29.00` where
`simpleCurrency` prints `€29.00`. The twenty existing screens already chose correctly.

- [ ] **Step 1: Write the failing test** — the dashboard's formatted MRR uses the currency from the
      API response, and a non-USD currency does not render a `$`.
- [ ] **Step 2: Run it; confirm it fails.**
- [ ] **Step 3: Thread the currency through** — the dashboard DTO must carry `currency`; add it
      server-side if absent. An unknown currency (Task 1's `""`) renders the amount with **no
      symbol**, never a defaulted one.
- [ ] **Step 4: The settings dropdown.** It persists to `user_preferences.currency` and **nothing
      reads it** (`settings_screen.dart:250`, `user_preferences.go:142,392-413`). Until Task 4 it is
      a control that does nothing: **remove it**, or disable it with "coming soon". Do not leave it
      live. A shipped setting that silently has no effect is a trust defect.
- [ ] **Step 5: Run `flutter test` and `flutter analyze`.**
- [ ] **Step 6: Mutation-verify** — hardcode `'\$'` again and confirm the test goes red.
- [ ] **Step 7: Commit** `fix(ui): the dashboard hardcoded a dollar sign over real currency data`

---

### Task 3: Per-currency aggregation

**Gate removed 2026-12-25.** It was "only if the detector finds ≥2 currencies", and that was
wrong twice over:

1. **A measurement of one account says nothing about clients.** This is a multi-tenant product.
   If Shopify can hand *a* partner two currencies then *any* client can hit it, and the owner's
   own test data is not evidence either way. The question is a fact about the Partner API, not
   about one account's rows — and a measurement was a weak proxy for something answerable
   directly.
2. **Task 4 needs this regardless.** The deliverable here is a `currency` column on
   `daily_metrics_snapshot`, and you cannot convert a figure that carries no unit. So this is a
   prerequisite for the feature, not speculative work.

The detector still earns its place: it reports unknown-currency rows, which affects what the
owner sees today. It is not a gate.

**Files:** `daily_metrics_snapshot` migration (+ `currency`), `entity/daily_metrics_snapshot.go`,
`metrics_engine.go`, and the ~15 report handlers that take the first non-empty currency.

Today those handlers pick a currency by taking the first non-empty value and sum cents across all
rows regardless of currency, with no `GROUP BY currency` anywhere in the backend (F27).
`ledger_service.go` already says it: *"a number that is not a quantity of anything, labelled with
whichever currency sorted first."*

- [ ] **Step 1:** Add `currency` to the snapshot table and entity; group the metrics computation by
      currency.
- [ ] **Step 2:** A discovering guard — no report handler may select a currency by scanning for the
      first non-empty value. Parse the AST; that idiom is the bug.
- [ ] **Step 3:** Commit per handler group, not in one change.

---

### Task 4: The native / USD / INR preference

**Gate:** Tasks 1-3 complete. Converting a cross-currency sum produces a wrong number in rupees
rather than an obviously odd one in dollars, so the buckets must exist first.

**Files:**
- Create: `backend/migrations/000057_create_fx_rates.up.sql` / `.down.sql`
- Create: `backend/internal/infrastructure/external/frankfurter_client.go`
- Create: `backend/internal/application/scheduler/fx_rate_scheduler.go`
- Create: `backend/internal/domain/service/currency_converter.go`
- Modify: the report handlers' response assembly; `cmd/server/main.go`
- Modify: `frontend-flutter/lib/screens/settings/settings_screen.dart` (restore the control, with
  `native` and `INR` added)

**Confirm with the user before starting (CLAUDE.md §6): the Frankfurter dependency and the
`fx_rates` schema change.** Both were discussed and agreed in conversation on 2026-12-25; the
sign-off belongs in `DECISIONS.md` as an ADR before code.

**Schema:**

```sql
CREATE TABLE fx_rates (
    base        VARCHAR(3)  NOT NULL,
    quote       VARCHAR(3)  NOT NULL,
    rate_date   DATE        NOT NULL,   -- the date the rate is FOR
    rate        NUMERIC(20,10) NOT NULL,
    source      TEXT        NOT NULL,   -- 'frankfurter/ecb'
    observed_at TIMESTAMPTZ NOT NULL,   -- when WE fetched it
    PRIMARY KEY (base, quote, rate_date, observed_at)
);
```

`observed_at` is in the key so a correction is a new row and the old one survives. `rate_date` and
`observed_at` are separate because a Saturday conversion uses Friday's `rate_date`, and a reader
must be able to see that rather than infer it.

**The sync job is not hour-triggered.** `daily_catchup_scheduler.go` keeps `lastRunDate` in memory
and only runs when `now.Hour() == targetHour` (`:98-103`), so a restart inside that hour re-runs and
an outage across it skips the day entirely. Catch-up sync self-heals via `lookbackDays`; an
append-only rate table would keep a permanent hole. Instead:

> read `MAX(rate_date)`, fetch `that+1 .. today` as **one** time-series request.

That makes the backfill and the daily job the same code path, makes a multi-day outage
self-healing, and bounds cost by construction (~250 rows/year; weekends and holidays are absent
from the response, not carried forward). Run it every few hours so it converges regardless of when
ECB publishes — ECB fixes at 14:15 CET and publishes ~16:00 CET, while the existing daily hour is
03:00 UTC, about twelve hours *before* that day's rate exists.

- [ ] **Step 1: Write the failing tests for the converter.**
      - `TestConvert_UsesTheLastTradingDayOnOrBeforeTheDate` — a Sunday charge uses Friday's rate
        and the result reports `rate_date = Friday`.
      - `TestConvert_RefusesWhenTheRateIsTooStale` — beyond the staleness bound it returns an error,
        not a number. **Review Focus 1**: Frankfurter never errors on a missing date, it silently
        returns the nearest earlier one, so without this the feature degrades to serving an
        arbitrarily old rate as if it were today's.
      - `TestConvert_RefusesAnUnknownSourceCurrency` — `""` from Task 1 converts to nothing.
      - `TestConvertPeriodEnd_UsesOneRateForEveryRow` — the run-rate policy; a set of amounts with
        different dates all convert at the reporting date's rate.
- [ ] **Step 2: Run them; confirm each fails for its own reason.**
- [ ] **Step 3: Implement** `CurrencyConverter` over the `fx_rates` table. It returns
      `(amountCents, rateDate, source)` — never a bare number, so no caller can render a converted
      figure without its basis.
- [ ] **Step 4: The Frankfurter client.** Key off the **response's** `date` field, not the requested
      date. Verified live on 2026-12-25: requesting `2026-12-25` returns `"date":"2026-12-24"` with
      no error or warning.
- [ ] **Step 5: The scheduler**, on the `MAX(rate_date)` pattern above, with the per-tick
      `logging.Recover` from `daily_catchup_scheduler.go:72` — a `recover` at the top of `run()`
      silently ends the schedule after one panic.
- [ ] **Step 6: Wire conversion into the handlers** — at response assembly only. Each money field
      gains a sibling basis (`rate_date`, `source`) when converted, and `forecast_handler.go` is
      explicitly excluded.
- [ ] **Step 7: A guard that conversion never enters the replay** — assert by AST that
      `ledger_service.go` and `metrics_engine.go` contain no reference to the converter or the rate
      repository. **Review Focus 2**: two replays sharing a rate table agree with each other while
      both being wrong, so the existing re-derivability test cannot see this. The guard asserts the
      *absence of the dependency*, which it can see.
- [ ] **Step 8: The Flutter preference** — `native` / `USD` / `INR`, reading the policy from
      `user_preferences.currency`, with `native` as the default. A converted figure renders its
      `rate_date` beside it.
- [ ] **Step 9: Run everything; mutation-verify** the staleness bound and the replay guard.
- [ ] **Step 10: Commit** in at least four pieces: schema, client, scheduler, handlers+UI.

---

### Task 5a: The currency derivation

**Files:** create `docs/derivations/money-and-currency.md`; add its row to
`docs/derivations/README.md`.

**Write this AFTER Task 1**, not before. Step ⑤ below turns on whether the handler's guess is ever
wrong in practice, and only Task 1's corrected measurement can say. A derivation written now would
hedge on the one sentence that matters.

Every defect this plan addresses is a symptom of a single break, and none of them look related
until the chain is drawn:

```
① a Shopify charge carries an amount AND a currency
② both are stored on the transaction
③ the ledger rebuild keeps only the LAST recurring charge's currency per store
④ daily_metrics_snapshot has no currency column at all — the amount travels alone
⑤ the report handler re-attaches a currency by taking the first non-empty one it finds
⑥ ~20 UI screens format with it; 5 hardcode '$'
```

The number and its unit are separated at ④ and reunited by a guess at ⑤. F27, the hardcoded
dollar signs, the dead settings dropdown and the `"USD"` sentinel are all consequences of that.

- [ ] **Step 1:** Write the chain from the code, citing `file:line` inside the slab. Mark the
      centrepiece as the question it settles — *where a money figure loses its unit*.
- [ ] **Step 2:** State what the measurement found, and date it.
- [ ] **Step 3:** Dispatch a fresh reviewer to verify each ADD against the code, per the
      derivations skill. Every derivation reviewed so far has had a real defect found.
- [ ] **Step 4:** Fold in corrections as dated notes in the steps, not silent rewrites.
- [ ] **Step 5: Commit** `docs(derivations): where a money figure loses its currency`

---

### Task 5: Documentation

- [ ] `DECISIONS.md` — ADR for the Frankfurter dependency, the append-only rate table, the two
      conversion policies, and forecasting's exclusion. Record that "native" and "USD" are
      identical for a USD-settled partner, so this is effectively a boolean for most users and an
      INR view for the owner.
- [ ] `DATABASE_SCHEMA.md` — `fx_rates`, and the removed `transactions.currency` default.
- [ ] `IMPLEMENTATION_LOG.md` — the three reviews and what each overturned.
- [ ] `docs/derivations/earnings-and-fees.md` — a dated note on currency, since it is the
      derivation that owns money.
- [ ] `verification.md` — the checklist below.

---

## Verification checklist

- [ ] No transaction is stored with a fabricated `USD` currency; unknown is `""` and logged.
- [ ] A genuine USD gross is not overwritten by a non-USD net (mutation-verified).
- [ ] The dashboard renders the API's currency; an unknown currency renders no symbol.
- [ ] No settings control persists a value that nothing reads.
- [ ] `ledger_service.go` and `metrics_engine.go` reference no converter or rate repository
      (AST-guarded).
- [ ] A rate older than the staleness bound yields an error, never a number.
- [ ] A converted figure never reaches a response without its `rate_date` and source.
- [ ] Forecasting is computed on native figures.
- [ ] A multi-day FX outage self-heals on the next run with no gap in `fx_rates`.
- [ ] `go build`, `go vet`, `gofmt -l`, `go test -count=1 ./...`, `flutter analyze`,
      `flutter test` all clean.
