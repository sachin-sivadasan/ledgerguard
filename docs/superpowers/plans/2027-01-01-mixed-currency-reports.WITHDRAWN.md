> **WITHDRAWN 2027-01-01, before any code was written.** Kept for the reasoning.
>
> A money-specialist review rejected Task 1 and I verified both decisive points.
>
> 1. **Refusing with 503 would have been the exact inverse of `3706309`, merged hours
>    earlier.** My Global Constraints claimed "seven Flutter providers branch on 503 and
>    render `error['message']`". **That is false.** `api_client.dart:139-142` collapses
>    500/502/503 to the literal `'Server error. Please try again later.'` and discards the
>    body, and `lg_service_unavailable.dart:31-33` renders **"The backend service is
>    unreachable. Tap Retry to try again."** So a refusal message is dead text: a partner
>    billing in two currencies would be told the server is down — permanently — and handed
>    a Retry button that cannot work. PR #186 spent 19 commits making an outage look like
>    an outage; this would have made a data condition look like one.
> 2. **The refusal is unclearable on data this repo knowingly did not backfill.**
>    `parseAmounts` stored `"USD"` as the sentinel for unknown until 2026-12-25, and
>    `migrations/000056` deliberately does NOT rewrite those rows — "A historical 'USD' may
>    be true or may be the old sentinel, and there is no way to tell them apart now."
>    Subscriptions re-derive currency from transactions on every rebuild. So a partner who
>    is genuinely single-currency EUR, with any pre-fix history, yields `{EUR, USD}` →
>    `len(known) > 1` → **permanent 503 on an account that has no currency problem at
>    all**, with no operator action that clears it. My Review Focus worried about
>    `unknown > 0` over-refusal and missed the larger `len(known) > 1` case already baked
>    into stored rows.
>
> Also wrong: I said ~12 handlers; there are **16** live call sites. They are not
> homogeneous — `metrics.go:155` and `:542` read pre-summed `daily_metrics_snapshot` rows,
> where a per-subscription breakdown is a proxy for a unit fixed when the snapshot was
> written, and `dashboard_provider.dart:199-209` responds to a 503 by scheduling a retry,
> so a permanent data condition would become an endless client poll. `ledger_reconciliation`
> is the report you would use to *diagnose* a currency problem; 503ing it is self-defeating.
>
> And Task 1 Step 3 was theatre: I told the implementer to "work out" why `:141` and `:172`
> differ, which `currency_display.go:44-68` already answers in twenty lines — native
> refuses only on `len(known) > 1`; converted adds `unknown > 0` because converting an
> unlabelled row invents a rate.
>
> **The measurement gating all of this has never been run.** `CurrencyBreakdown` exists to
> find out whether multi-currency data occurs at all, and it needs the production database
> (Hetzner host not rebuilt). Until then this is a fix for an unobserved state, built on an
> instrument that was blind for every historical row.

---

# Mixed-Currency Report Totals — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Stop ~12 report handlers summing cents across currencies and labelling the
total with whichever currency sorted first. Closes the rest of **F27**.

**Architecture:** The decision and the machinery already exist. `SubscriptionCurrencyBreakdown`
and `CurrencyBreakdown` (`ledger_service.go:680`, `:698`) report a set's currencies, and
`mrr_report_handler.go:141` and `:172` already refuse with a 503 on a genuinely mixed
native set. The MRR and Earnings reports were done on 2026-12-30; the other handlers have
**no check at all**. This plan applies the existing decision uniformly and adds the guard
that makes handler 15 inherit it.

The helper itself (`report_currency.go`) documents why it cannot fix this: it returns the
first non-empty currency, and the caller then sums across the rest. Bucketing per currency
is a sprint; refusing is correct today and is what the two done handlers already do.

**Tech Stack:** Go (chi). stdlib `testing`.

**Spec:** `docs/OPEN_WORK.md` F27; `docs/derivations/money-and-currency.md`;
`report_currency.go`'s own "What it does NOT fix" section.

## Global Constraints

- **stdlib assertions only — no testify.**
- **No attribution or session trailers in commits, under any label.**
- `go build ./... && go vet ./... && go test ./... -count=1` green from `backend/`.
- **Match the existing refusal exactly.** `mrr_report_handler.go:141`/`:172` is the
  reference. Do not invent a second phrasing, a second status code, or a second predicate —
  a hand-written copy of this check is how the first two would have drifted apart
  (`SubscriptionCurrencyBreakdown`'s own doc comment says so).
- Errors go through `backend/pkg/apierror`; its two-way drift guard fails on an
  undocumented code.
- **Do not change HTTP status codes or `error.message`** on any path that is not this
  refusal. Seven Flutter providers branch on 503 and render `error['message']`.
- **Never convert silently.** Refusing is the decision; do not add FX conversion, and do
  not pick a "primary" currency by volume or recency.
- **Ignore IDE/LSP diagnostics** — phantom errors in `cmd/server` and router tests.

## Review Focus

- **Over-refusal is the live risk, not under-refusal.** `unknown > 0` means a transaction
  or subscription with an empty currency. Pre-migration snapshot rows legitimately carry
  `""` until the next sync replays them (ADR-062), and `reportCurrency` returning `""` is
  a *supported* state that renders an unlabelled number. A handler that 503s on
  `unknown > 0` could take a working report dark on real data. Check what each of the two
  done handlers actually predicates on, and why `:141` and `:172` differ — one is the
  native path and one the converted path, and they do not use the same condition.
- **A guard that lists the handlers.** Handler 15 must be covered without anyone editing
  the guard.
- **A refusal on an empty result set.** Zero rows has no currency; that is not mixed.
- **A report that sums money but was missed** because it reaches transactions through a
  repository method the guard does not recognise.

---

### Task 1: Refuse uniformly, and discover who must refuse

**Files:**
- Modify: the report handlers that sum money without a breakdown check — enumerate them in
  Step 1, do not trust the count of 12
- Test: `backend/internal/interfaces/http/handler/mixed_currency_refusal_test.go` (new)

- [ ] **Step 1: Write the guard FIRST, and make it DISCOVER its subjects.** Find every
      handler that totals money across a collection and assert each consults a currency
      breakdown before doing so. Derive the handler set from the source — `t.Fatalf` if it
      finds zero. Report the real number it finds; the plan deliberately does not supply
      one.
- [ ] **Step 2: Run it, watch it fail**, listing each handler by file.
- [ ] **Step 3: Read the two reference call sites before writing anything.**
      `mrr_report_handler.go:141` and `:172` use *different* predicates. Work out which
      applies to each handler you are fixing — native figures or converted — and say in
      your report how you decided. Getting this wrong over-refuses, which is worse than
      the defect.
- [ ] **Step 4: Apply the refusal**, reusing the existing helpers and the existing message.
- [ ] **Step 5: Verify**, including that a single-currency set and an empty set both still
      return 200.
- [ ] **Step 6: Mutate.** Remove the check from ONE handler → the guard fails naming it.
      Then add a NEW handler that sums money without a check → the guard must fail on it
      too. The second mutation is what proves discovery.
- [ ] **Step 7: Commit.**

### Task 2: Record what is closed and what is not

**Files:**
- Modify: `docs/OPEN_WORK.md`, `docs/DERIVATION_FINDINGS.md`,
  `docs/derivations/money-and-currency.md`, `report_currency.go`'s "What it does NOT fix"

- [ ] **Step 1: State precisely what changed.** Refusing is not the same as supporting
      mixed currencies. A partner genuinely paid in two currencies now gets a 503 on those
      reports instead of a wrong number — better, and still not a working report.
- [ ] **Step 2: Record whether the condition is real.** `CurrencyBreakdown` was added to
      measure that and needs production data nobody has yet (the Hetzner host is not
      rebuilt). Say so rather than implying it was checked.
- [ ] **Step 3: Update `report_currency.go`'s comment**, which currently says the mixed
      case is "deliberately left visible rather than papered over" — true of the helper,
      no longer true of these callers.
- [ ] **Step 4: Commit.**
