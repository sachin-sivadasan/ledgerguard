# Payout Reconciliation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let a developer import Shopify's payout CSV and see where Shopify's record of
what it paid disagrees with ours.

**Architecture:** Six tasks. Storage and parsing first (Task 1), then the upload endpoint
that feeds it (Task 2), then matching (Task 3) — derived, never stored, which is what
keeps replace-by-period safe. Task 4 is the payoff: the three comparisons, the per-store
split, and repointing Payout History at imported rows. Task 5 is the client. Task 6
records what changed.

**Tech Stack:** Go (chi, pgx, golang-migrate), Flutter (Provider). stdlib `testing`,
`flutter test`.

**Spec:** `docs/superpowers/specs/2027-01-02-payout-reconciliation-design.md` — read it
before Task 1. Its Findings section is the evidence behind every constraint below.

> **This plan was rewritten after an adversarial review.** The first draft had no upload
> endpoint at all, named no field to match on, and put the CSV amount in the primary
> match key — which would have produced a 100% miss rate reported to the user as
> "Shopify never paid you $176k". Each correction below is marked ⚑ where it contradicts
> something a reasonable implementer would otherwise have assumed.

## Global Constraints

- **stdlib assertions only in Go — no testify.** `flutter test` for Dart.
- **No attribution or session trailers in commits, under any label.**
- **Keep commit messages short and plain.** Long messages describing data-sensitivity or
  security topics were refused by a classifier repeatedly on 2027-01-02. Detail goes in
  the task report, not the commit.
- `go build ./... && go vet ./... && go test ./... -count=1` green from `backend/`, and
  `flutter analyze && flutter test` green from `frontend-flutter/`. Always `-count=1`.
- **Never read the owner's CSV exports** (`~/Downloads/…`). They contain customer shop
  domains. Build fixtures from the column list below.
- **No merchant identifier — shop domain, subscription GID — in any committed file**,
  including fixtures. Invent fixture values.
- Next migration is **000065**; `ExpectedSchemaVersion`
  (`internal/infrastructure/persistence/schema_version.go:16`) is 64 → 65. Exactly one
  migration in this plan. *(Both verified 2027-01-02.)*
- Errors go through `backend/pkg/apierror` — its two-way drift guard fails on an
  undocumented code.
- **Do not change `EarningsCalculator`'s status derivation.** Task 4 repoints Payout
  History at imported rows instead; `EarningsStatusPaidOut` stays unwritten.
- Guards must DISCOVER their subject and `t.Fatalf` (Dart: `fail`) on an empty set.
- Mutation testing on every behavioural change: each mutation still compiles, makes the
  subject unrecognisable rather than merely wrong, and has a negative control.
- **Ignore IDE/LSP diagnostics** — phantom errors in `cmd/server` and router tests.

**The 19 CSV columns**, in file order: `Payout Period`, `Payout Date`, `Shop`,
`Shop Country`, `Charge Creation Time`, `Charge Type`, `Category`, `Partner Sale`,
`Shopify Fee`, `Processing Fee`, `Regulatory Operating Fee`, `Partner Share`, `App Title`,
`Theme Name`, `Tax Description`, `Charge ID`, `Partner Sale Currency`,
`Partner Sale In Payout Currency`, `Payout Currency`.

## Review Focus

- **A definitional mismatch reported as missing money.** If `Partner Sale` does not mean
  what `GrossAmountCents` means, or `Charge ID` does not match, every row misses and the
  product accuses Shopify of never paying. Task 3 pins a low-match-rate alarm.
- **Re-import double-counts.** The CSV has no unique key (Finding 2). Task 1 pins
  replace-by-period.
- **A stored match outliving its rows.** Replace-by-period plus persisted matches =
  orphans, and an explained gap becoming unexplained — anti-goal 3. Task 3 pins
  determinism instead.
- **"Confirmed" that is months old.** Without a trigger, state 3 never fires — anti-goal
  2. Task 5 pins it.
- **Money attributed to the wrong app, or to no tenant at all.** The file names apps by
  display name only. Task 1 pins the unattributed bucket *and* `partner_account_id`.

---

### Task 1: Storage and parsing

**Files:**
- Create: `backend/migrations/000065_create_payout_rows.up.sql` / `.down.sql`
- Create: `backend/internal/domain/entity/payout_row.go`
- Create: `backend/internal/domain/repository/payout_row_repository.go`
- Create: `backend/internal/infrastructure/persistence/payout_row_repository.go`
- Create: `backend/internal/application/service/payout_csv_parser.go`
- Modify: `backend/internal/infrastructure/persistence/schema_version.go:16`
- Modify: `backend/internal/infrastructure/external/money_amount.go` — see Step 4
- Test: alongside each. The `webhook_delivery_*` trio (merged 2027-01-01) is the template
  for the nullable-`app_id` tenancy pattern specifically — read
  `persistence/webhook_delivery_repository.go:48-55`.

**Interfaces:**
- Produces: the entity and a repository port with a replace-by-period write, a read by
  `(app, period)`, and a read of unattributed rows for a partner account.

- [ ] **Step 1: Write the failing parser test.** Two rows parse with every column.
      `Payout Period` is quoted and contains commas (`"October 16, 2026 - November  1,
      2026"` — note the double space before a single-digit day); naive splitting breaks.
      `Payout Date` is `2026-11-01 00:00:00 UTC`.
- [ ] **Step 2: Run it, watch it fail.**
- [ ] **Step 3: Write the migration and entity.** ⚑ **The table needs
      `partner_account_id NOT NULL` as well as a nullable `app_id`.** The export is
      account-level; without the partner column, unattributed rows (Step 9) belong to no
      tenant and are globally readable. Money as integer cents.
- [ ] **Step 4: Reuse the existing amount parser, do not write a second one.** ⚑
      `parseAmountCents` (`internal/infrastructure/external/money_amount.go:24-63`) is
      exact and rounds half-away-from-zero. Promote it to `pkg/` and call it. A second
      decimal parser is how two money paths drift.
- [ ] **Step 5: Implement the parser.**
- [ ] **Step 6: Pin period identity.** The period comes from file contents, never the
      filename — all four real exports are named `…-2026-12-01.csv` while covering
      different months (Finding 7).
- [ ] **Step 7: Pin replace-by-period.** Importing a period twice leaves one copy of each
      row. A byte-identical re-upload is a silent no-op; a *different* file claiming the
      same `(Payout Period, Payout Date)` is a surfaced conflict, not a merge.
- [ ] **Step 8: Pin the currency refusal and the category filter.** A file whose
      `Payout Currency` is not uniform is refused whole, naming the currencies found.
      Only `Category == "App revenue"` rows import — `Theme Name` and other categories
      exist in the format.
- [ ] **Step 9: Attribute rows to apps by `App Title`, bucket the rest.** No app GID
      appears anywhere in the file. A row whose title matches no known app gets a NULL
      `app_id`, stays queryable under its `partner_account_id`, and is never guessed or
      dropped.
- [ ] **Step 10: Verify, mutate, commit.** Mutations: writer appends instead of replaces
      → Step 7 fails naming the duplicate; accept a mixed-currency file → Step 8 fails;
      drop unattributed rows → Step 9 fails naming the lost row.

### Task 2: The upload endpoint

**Files:**
- Create: `backend/internal/interfaces/http/handler/payout_import_handler.go`
- Modify: `backend/internal/interfaces/http/router/router.go` (app-scoped block opening
  at `:306`)
- Modify: `backend/cmd/server/main.go`
- Test: alongside the handler.

**Interfaces:**
- Consumes: Task 1's parser and repository.
- Produces: `POST /api/v1/apps/{appID}/payout-imports`. Name the response shape here;
  Task 5 decodes it.

⚑ **This task did not exist in the first draft** — Task 1 built a parser with no caller
and the Flutter task said "implement upload" against nothing.

- [ ] **Step 1: Write the failing test.** A multipart upload of a valid fixture stores
      its rows and returns a summary (rows imported, period, unattributed count).
- [ ] **Step 2: Run it, watch it fail.**
- [ ] **Step 3: Implement the handler.** ⚑ There is **no** multipart precedent in this
      repo — `grep -rn "multipart\|FormFile" backend/` is empty. You are setting the
      convention; state the choices in your report.
- [ ] **Step 4: Use the existing ownership check.** `resolveAppFromRequest`
      (`handler/app_lookup.go:58-97`) does app lookup plus partner-account ownership and
      404s a foreign app. `revenue_at_risk_handler.go:107` is a clean model. Do not
      hand-roll one.
- [ ] **Step 5: Bound the upload.** A real export is ~1,100 rows / ~260 KB. Set an
      explicit size limit and reject beyond it with a clear message — an unbounded
      multipart body on an authenticated route is still a memory lever.
- [ ] **Step 6: Verify, mutate, commit.** Mutations: remove the ownership check → a
      cross-tenant test fails naming it; remove the size limit → the oversize test fails.

### Task 3: Matching

**Files:**
- Create: `backend/internal/domain/service/payout_matcher.go`
- Test: alongside.

**Interfaces:**
- Consumes: Task 1's entity and repository.
- Produces: a matcher taking stored payout rows plus transactions, returning matched
  pairs, unmatched payout rows, and unmatched transactions. Task 4 consumes all three.

- [ ] **Step 1: Write the failing test naming the real fields.** ⚑ The CSV's `Charge ID`
      lives in **`Transaction.SubscriptionGID`**, not `ShopifyGID`.
      `shopify_partner_client.go:930-932` assigns `node.ChargeID` to `SubscriptionGID`
      for *every* sale type, so a usage charge carries an `AppUsageRecord` GID in a
      column named `subscription_gid`. `ShopifyGID` is `node.ID` — a different namespace
      that would match nothing. `SubscriptionGID` is empty where Shopify omits
      `chargeId`; those rows fall to Step 4.
- [ ] **Step 2: Run it, watch it fail.**
- [ ] **Step 3: Implement matching on `(SubscriptionGID, TransactionDate)`.** ⚑ Use
      `TransactionDate` — it is the Partner API's `createdAt`
      (`shopify_partner_client.go:885`). `CreatedDate` is never written from the API and
      is zero on any row that did not pass through `EarningsCalculator`. ⚑ Normalise to
      `.UTC().Unix()` before comparing or keying a map; pgx returns a located time and
      `==` on `time.Time` compares monotonic/location too.
- [ ] **Step 4: Pin the no-ID fallback.** Refunds, downgrades and credits carry no
      `Charge ID` (46 of 4,183 real rows). Match on `(Shop, Charge Creation Time,
      amount)`, measured at zero collisions across all 46. Unmatched stays unmatched.
- [ ] **Step 5: Use the amount only as a tie-break.** ⚑ **Not in the primary key.** Our
      `GrossAmountCents` is Shopify's `grossAmount`, documented as excluding taxes
      (`:912-919`); nothing proves the CSV's `Partner Sale` shares that definition.
      Putting it in the key turns a definitional mismatch into a 100% miss. It breaks
      ties *within* a colliding `(Charge ID, Charge Creation Time)` group — which is what
      distinguishes the 11 multi-line-subscription groups.
- [ ] **Step 6: Pin the low-match-rate alarm.** ⚑ A match rate near zero is an import or
      semantics failure and must be reported as one — **never** as a payment gap. Test
      that a file matching almost nothing produces a diagnostic, not "Shopify owes you
      everything".
- [ ] **Step 7: Pin that the same GID in two periods is two matches.** Subscription GIDs
      repeat every cycle (973 duplicates in real data); they identify the subscription,
      not the charge.
- [ ] **Step 8: Pin determinism instead of purity.** ⚑ Do not assert "this package
      imports no repository" — `domain/service` already imports `domain/repository`
      (`ledger_service.go`), so that guard bans a normal pattern and catches nothing.
      Assert instead that two successive reconciliations over the same stored rows are
      byte-identical, which is what actually protects against a persisted match.
- [ ] **Step 9: Verify, mutate, commit.** Mutation: match on `ShopifyGID` → Step 1 fails
      with a zero match rate, and Step 6's alarm fires.

### Task 4: The comparisons, the split, and Payout History

**Files:**
- Create: `backend/internal/interfaces/http/handler/payout_reconciliation_handler.go`
- Modify: `backend/internal/interfaces/http/handler/payout_history_report_handler.go:178`
- Modify: `router.go`, `main.go`
- Test: alongside.

**Interfaces:**
- Consumes: Task 3's matcher output.
- Produces: `GET /api/v1/apps/{appID}/payout-reconciliation?period=…`.

- [ ] **Step 1: Repoint Payout History at imported rows.** ⚑ It currently filters
      `tx.EarningsStatus != EarningsStatusPaidOut` (`:178`), and **nothing writes
      `PAID_OUT` anywhere**, so the screen renders nothing today. This one change makes
      an existing screen work. Where no import exists, it falls back to the estimated
      calendar — that is state 1, not an error.
- [ ] **Step 2: Write the failing test for "money never paid."** Our charges appearing in
      no payout row, with the rows accounting for the total.
- [ ] **Step 3: Write the failing test for "unexpected fees."** ⚑ Expected rate comes
      from `app.RevenueShareTier` with the `tierIsIndependent` flag
      (`fee_audit_report_handler.go:96-102`, the F64 fix). **Refuse the check when no
      independent tier is on file** rather than deriving expected from the CSV's own
      `Shopify Fee` — that is the circularity F64 existed to remove. ⚑ Compare CSV
      `Shopify Fee` to `ShopifyFeeCents` and `Partner Share` to `NetAmountCents`; do not
      compare processing fees, which are a residue on our side (`:920-923`) and so agree
      by construction.
- [ ] **Step 4: Write the failing test for "rows we never synced."** Payout rows matching
      no transaction. **This indicts us, not Shopify** — the response must say so, or a
      developer complains to the wrong party.
- [ ] **Step 5: Write the failing test for the per-store split.** "Store X: £140 paid 16
      Oct, £60 paid 1 Nov." 83% of stores span more than one payout (Finding 6), so this
      is the normal case.
- [ ] **Step 6: Run them, watch them fail. Implement.**
- [ ] **Step 7: Pin the unattributable case.** A difference not tied to specific rows is
      reported as unattributed, never as a bare figure — anti-goal 3.
- [ ] **Step 8: Pin tenancy.** Use `resolveAppFromRequest`. A NULL-`app_id` row is never
      served by an app-scoped query.
- [ ] **Step 9: Verify, mutate, commit.** Mutations: derive expected from the CSV's own
      fee → Step 3 fails; report an unattributable gap as attributed → Step 7 fails.

### Task 5: The client

**Files:**
- Create: `frontend-flutter/lib/services/payout_import_service.dart`
- Modify: the payout providers and `screens/reports/payout_history_*`,
  `payout_schedule_*`
- Test: alongside.

- [ ] **Step 1: Write the failing widget test for the three states.** Never imported →
      estimates, marked. Imported and current → confirmed. Imported and stale →
      confirmed to the cutoff, estimated after, **cutoff date on screen**.
- [ ] **Step 2: Run it, watch it fail.**
- [ ] **Step 3: Implement the staleness trigger.** Stale once today is past a payout
      boundary later than the last imported period's end — a payout has happened we have
      no file for. Boundaries are the 1st and 16th, so at most 15 days.
- [ ] **Step 4: Implement upload against Task 2's endpoint and the reconciliation view.**
- [ ] **Step 5: Pin no invented numbers.** A field the server omits must not become `0`.
      Add a case to `test/no_invented_numbers_test.dart` and say in the report whether
      that guard would have caught it unaided — it is a fixed list and has missed this
      class twice.
- [ ] **Step 6: Pin that estimated and confirmed render differently.** A widget test, not
      a comment.
- [ ] **Step 7: Verify, mutate, commit.** Mutations: staleness trigger always false →
      Step 1's stale case fails; render both states identically → Step 6 fails.

### Task 6: Record what changed

**Files:**
- Modify: `docs/OPEN_WORK.md`, `docs/DERIVATION_FINDINGS.md`
- Modify: `docs/derivations/reports-layer.md` — ⚑ **not** `earnings-and-fees.md`. That
  chain is verified at `7c719e3` (2026-12-17), its headline claim is stale post-F64, and
  its cited lines no longer resolve. `reports-layer.md` ㉔ is the chain that owns "Payout
  History cannot populate".
- Modify: PUML **only if** a depicted flow changed.

- [ ] **Step 1: Update `reports-layer.md` ㉔**, dating each correction in its own step.
      Re-resolve every `file:line` — a prior pass found three citations past end-of-file
      that a text diff could not catch.
- [ ] **Step 2: Close F31 honestly.** Payout History works now — but only for developers
      who import. Do not let the row read as "payouts work".
- [ ] **Step 3: Record what this did not fix.** `TaxOnFeesCents` (F67) stays zero:
      per-charge tax does not exist at Shopify, only a per-payout rollup. The $25 minimum
      is still unmodelled. F27 now has one account's evidence, not an answer.
- [ ] **Step 4: Record the Regulatory Operating Fee** if Task 4 did not surface it — a
      real deduction absent from our model, revealed by this work, not caused by it.
      ⚠️ Whether `netAmount` is already net of it is **unconfirmed** and needs one live
      API check; say so rather than asserting either way.
- [ ] **Step 5: Note `earnings-and-fees.md` is stale** (post-F64 headline, dead line
      cites) as its own finding. Do not fix it here.
- [ ] **Step 6: Commit.**
