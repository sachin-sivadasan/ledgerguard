# Payout Reconciliation — Design

**Date:** 2027-01-02
**Status:** awaiting owner approval

## Intent

A Shopify app developer cannot find out whether they were paid correctly. Shopify
transfers money twice a month as one lump; our reports show individual charges. Nobody
reconciles the two, because doing it by hand means a spreadsheet and an afternoon against
~1,000 rows per payout.

The goal is not "show payouts". It is **"tell me when Shopify paid me less than it
owed"** — a number no Partner dashboard surfaces.

## Why now

Four real payout exports from the owner's own Partner account
(`october-1-2026` … `november-16-2026`, 4,183 rows, 1,155 shops) made three things
checkable that were previously guesses, and two of them contradicted what we had built.

## Goals

- Import a Shopify payout CSV and record what was actually paid, per charge.
- Show, per payout, where our expected total and Shopify's actual total disagree, and
  which charges account for the gap.
- Show, per store, how one store's earnings split across payouts.
- Work — honestly — for developers who never import anything.

## Non-goals

- Automating the download from Shopify. There is no API for it (see Findings).
- Email ingestion. Valuable and cheaper for the user than uploading, but a later phase;
  upload first so the parser is proven before a mailbox is involved.
- Fixing F31's `EarningsStatusPaidOut` derivation. The import **supersedes** it: we stop
  deriving a status and start recording a fact. *Corrected after the builder check:
  `payout_history_report_handler.go` filters to `PAID_OUT`, which has no writer anywhere,
  so Payout History renders nothing today. Step 2 does not "populate" that report — it
  **replaces its data source**. Said plainly because a builder who wires an importer into
  the existing filter will ship a report that still shows nothing.*
- Currency conversion. See Findings.

## Anti-goals — what would make this a failure even if it ships

- **An estimate that reads as a fact.** If an imported figure and a derived one look the
  same, the feature is worse than nothing: a developer would trust a guess about money.
- **A stale import that reads as current.** Someone who imports once in October and sees
  confident numbers in January has been misled by us, not by Shopify.
- **A reconciliation that reports a gap it cannot explain.** "You are £12 short" with no
  attributable rows is an accusation we cannot support, and the developer will waste a
  morning on it.

## Findings that constrain the design

All verified against the owner's four exports on 2027-01-02.

> **No merchant identifiers in this document.** The exports contain real shop domains and
> subscription GIDs belonging to the owner's customers. Counts and shapes are reproduced
> here; identifiers are not. The files themselves stay outside the repo.

**1. The payout calendar we just built is wrong.** Real windows are **1st–16th** and
**16th–1st**, paid **on the boundary date, in UTC** (`Payout Date` values are exactly
`2026-10-16`, `2026-11-01`, `2026-11-16`, `2026-12-01`). PR #189 encodes 1st–10th and
11th-to-5th-last-day, read from Shopify's help pages. **#189 must not merge as-is.**

**2. The CSV has no unique key.** This is the single most dangerous finding.
- `Charge ID` is absent on 46 of 4,183 rows — every refund, downgrade and credit.
- For subscriptions it is an `AppSubscription` GID that **repeats every billing cycle**:
  973 duplicates, e.g. one subscription GID was observed in both the Nov 1 and Dec 1 payouts. It identifies the subscription, not the charge.
- `AppUsageRecord` GIDs are per-charge and unique.
- `(Charge ID, Charge Creation Time)` still collides in 17 groups, in two distinct shapes:
  **6** groups of byte-identical rows, and **11** that are **multi-line subscriptions** —
  one subscription, one timestamp, different amounts (one shop billed `10.00` and `79.99`
  against a single subscription GID at the same instant). *Corrected 2027-01-02: adding `Partner Sale` to the key
  distinguishes the 11, leaving only 6 genuinely indistinguishable rows in 4,183.*

An importer that assumes row identity will silently drop or double-count money.

**3. We do not model the Regulatory Operating Fee at all.** Non-zero on **218 of 4,183
rows** across all four files, confined to GB (86), ES (54), IT (48) and TR (30) — roughly
$280 of ~$176k. `grep -i regulatory` across `backend/` returns nothing.

*Corrected 2027-01-02: an earlier draft said "49 of 1,040" (one file only) and claimed
"every net figure we display is wrong". The second half is unverified and probably false:
`NetAmountCents` is Shopify's own `netAmount`, and `ProcessingFeeCents` is a derived
remainder (`shopify_partner_client.go:918-924`) that would silently absorb the regulatory
fee. The likely defect is **mis-attributed fees, not a wrong net** — which is a smaller
bug and a different one. Resolving it needs one live-API check of whether `netAmount` is
already net of this fee. **Treat as unconfirmed until then.***

**4. Per-charge tax does not exist.** `Tax Description` is empty in all 4,183 rows,
matching the API finding that tax is rolled up once per payout. `TaxOnFeesCents` (F67)
cannot be populated per charge from this source either.

**5. Mixed currency does not occur here.** `Partner Sale Currency` and `Payout Currency`
are `USD` on all 4,183 rows. That is evidence for one account, not proof in general — but
it is the first real evidence on F27, whose remaining work was sized on an unmeasured
assumption.

**6. One store's money arrives across several payouts.** Of 1,155 shops: 844 appear in 2
payouts, 85 in 3, 35 in all 4 — **964 of 1,155 (83%) span more than one payout**; only 191
sit in a single one. *Corrected 2027-01-02 after the builder check: an earlier draft said
"wrong for a quarter of stores", which was backwards and understated it by 3×. The split
is the normal case, not the exception.*

**7. The filename lies about the date.** All four files are named `…-2026-12-01.csv`
— the download date — while covering October and November. The importer must read the
period from inside the file.

## Approaches considered

| | Approach | Why not / why |
|---|---|---|
| **A** | Import the CSV | Exact. Chosen as the foundation — it is the only source of truth that exists. |
| **B** | Derive payouts from the window calendar, no import | Cannot know the $25 deferral, a failed payout, FX, or the unmodelled regulatory fee. Rejected **as a feature**: now that the windows are known to be the 1st and 16th, "your money arrives on the 16th" is a calendar fact, not a product. Retained only as the fallback display for developers who never import. |
| **C** | Derive by default, import overrides | This is what we are building, but framed the other way round: import is the product, derivation is the degraded mode. |
| **D** | Reconciliation — expected vs actual, with the gap attributed | The reason to use the product. Depends on A. |

**Chosen: A → D**, with B's calendar retained only as the unimported fallback.

## The design

### Import

A developer uploads a payout CSV. Parsed, stored row-for-row, and tied to the payout
period and date read from the file contents.

**Idempotency without a natural key.** Because no column or combination is unique
(Finding 2), re-importing the same file must not double-count. The importer identifies a
payout by `(Payout Period, Payout Date)` from the file and replaces that payout's rows
wholesale, rather than merging row-by-row. Re-importing is then safe and obvious. Two
files claiming the same period is a conflict to surface, not to merge.

**Matches and gaps are derived, never stored.** *(My call, after the builder check asked
what happens to a charge matched in a previous import that is absent from the replacement
file.)* If a match or an attributed gap were persisted, replace-by-period would leave
orphaned links and could turn a previously-explained gap into an unexplained one —
anti-goal 3, by construction. So matching and attribution are recomputed from the stored
rows every time they are displayed. The imported rows are the only durable state.

**Matching to our charges** is by `(Charge ID, Charge Creation Time, Partner Sale)` for
the 99% that carry an ID. The amount is part of the key deliberately: without it, the 11
multi-line-subscription groups collapse and 11 rows of real precision are thrown away for
nothing. That leaves **6** genuinely indistinguishable rows in 4,183.
Those 6 are reconciled in aggregate, not individually. Rows with no `Charge ID` (refunds,
downgrades, credits) match on `(Shop, Charge Creation Time, amount)` or remain unmatched —
**an unmatched row is displayed as unmatched, never silently dropped.**

### Three states, never blurred

| State | What the developer sees |
|---|---|
| Never imported | Payouts estimated from the 1–16 / 16–1 calendar, every figure marked an estimate |
| Imported, current | Real dates and amounts, marked confirmed |
| Imported, stale | Confirmed up to the last imported period, estimated after, **with the cutoff date on screen** |

The third state is the one that can mislead, so the cutoff is always visible, not only in
an empty state.

**Stale has a trigger, not a vibe.** *(My call — the builder check correctly noted that
without a rule, state 3 never fires and "confirmed" reads as current forever, which is
anti-goal 2.)* An import is stale as soon as **today is past a payout boundary later than
the end of the last imported period** — i.e. a payout has happened that we have no file
for. With boundaries on the 1st and 16th, that is at most 15 days after a payout. The
cutoff date shown is the last imported period's end.

### Settled details

*My calls, from the builder check. Each is a decision a sensible builder could have made
alone; recorded so they are visible rather than discovered in the code.*

- **A byte-identical re-upload is a silent no-op**, not a conflict prompt. Only a file
  that differs while claiming the same `(Payout Period, Payout Date)` raises a conflict.
- **Importing an older period after a newer one is fine** — periods are independent keys.
  It must not move the staleness cutoff backwards.
- **Refunds land in a later payout than the charge they reverse**, and carry no
  `Charge ID`. The per-store split is therefore a signed sum across payouts, never
  per-payout netting.
- **A file whose `Payout Currency` is not uniform is refused**, with a message saying why.
  Half-supporting multi-currency is worse than declining it (Finding 5).
- **Filter on `Category` explicitly.** It is `App revenue` in 100% of these rows, but the
  column exists and so does `Theme Name`; assuming is how a theme payout would get counted
  as app revenue.
- **Upload has no existing convention to follow** — there is no `multipart`/`FormFile`
  anywhere in `backend/`. The builder picks the shape; "follow existing conventions" was
  vacuous advice in the earlier draft.

### Reconciliation

Per payout: our expected total (sum of matched charges' partner share) against Shopify's
actual total. When they differ, the screen names the charges that account for the
difference. If the gap cannot be attributed to specific rows, it says so rather than
asserting a figure — see Anti-goals.

### Per-store split

"Store X — £200 earned, £140 paid 16 Oct, £60 paid 1 Nov." Directly enabled by the
charge-to-payout link and addresses Finding 6.

## What is left to the builder

- Storage shape, table and column naming, and where the parser lives. Follow existing
  conventions; this repo has a DDD layout and recent siblings to copy.
- Upload mechanism (endpoint shape, size limits, who may upload).
- Whether the regulatory fee fix (Finding 3) ships with this or separately. It is a
  distinct defect that this work merely revealed.
- Presentation details, within the constraint that estimated and confirmed must be
  distinguishable at a glance.

## Sequencing

0. Correct #189 before it merges: the window boundaries to 1–16 / 16–1, **and remove
   `addBusinessDays` and the `EstimatedPayDate` lag entirely** — the data shows
   `Payout Date` equals the window boundary exactly, so the 5-business-day lag is not a
   refinement, it is a second wrong thing. *(Builder check caught that the earlier draft
   mentioned only the boundaries.)*
1. Import and store.
2. Match, and populate Payout History from real data.
3. Reconciliation.
4. Per-store split.

Later, not now: email forwarding (`payouts+<token>@…`) as the zero-effort path, once the
parser is proven.
