# Tier 2 derivations — ledger

Plan: `docs/superpowers/plans/2026-12-20-tier2-derivations.md`
Origin list: `docs/MUST_FIX_FINDINGS.md` (the first, rejected must-have list, reframed)

| # | File | Question | Status |
|---|---|---|---|
| 1 | `identity-and-keys.md` | What identifies a shop, a subscription, a transaction | ✅ **done** — 20 steps, reviewed, 8 corrections applied, F78–F85 filed |
| 2 | `durability-and-recovery.md` | How the product survives losing its host | ✅ **done** — 18 steps, reviewed, 10 of 11 corrections applied + 1 declined with evidence, F86–F93 filed |
| 3 | `sync-truthfulness.md` | How you know a sync worked | ✅ **done** — 16 steps, reviewed, 8 corrections applied (1 with corrected line numbers), F94–F100 filed |
| 4 | `free-to-paid.md` | How a shop becomes a paying customer | ✅ **done** — 21 steps, reviewed, 9 corrections applied (2 narrowed with evidence), F101–F110 filed |
| 5 | index + cross-references + close the origin list | — | pending |

**In flight:** nothing. Task 5 (index, cross-references, close the origin list) is next and last.

## Notes

- A fresh agent writes each one; a DIFFERENT fresh agent verifies it. Never the same agent.
- Findings go to `docs/DERIVATION_FINDINGS.md` as they are found (next free id: F78).
- Task 1 is expected to contradict existing code and docs: identity is currently answered in
  three places that disagree (ADR-048 transactions, ADR-054 subscriptions, F74 webhooks).

## Task 1 — writer's report (unverified until the review lands)

Seven new defects claimed, next free id F78. Headline claims to confirm or reject:
- Of six keys, only `transactions.shopify_gid` is stable under all four key-moving events,
  because it names a historical fact rather than a live relationship.
- `stable_domain_key` has no reader at all beyond the `shopify_gid` fallback.
- `shopify_shop_gid` — the one key Shopify neither re-mints nor renames — appears in no
  recorded consideration of the subscription identity choice, including ADR-054's four
  weighed approaches.
- The rename fix (⑫) is unfinished: the transactions upsert now sets `myshopify_domain`, but
  only for rows a sync re-fetches, and a catch-up fetches only `LookbackDays`.
- `ledger-rebuild.md` steps ⑨, ⑪, ⑫, ⑭ and its whole centrepiece are obsolete after ADR-054
  and migrations 48/49 — a bigger cross-reference job than Task 5 currently plans.
- A correction to **F74**: the uncalled Shopify HMAC validator is `WebhookService.ValidateHMAC`,
  not `VerifyWebhookSignature` (which is Razorpay's, and is called).

Deviation flagged by the writer: 519 lines against the plan's ~400 guidance, 272 of which are
the slab. Accepted pending review — trimming further would drop citations.

## Task 1 — review verdict: publishable with named corrections

**Citations: zero wrong, out of ~70 opened and line-counted.** Form check 20/20/20 confirmed
independently. All seven new defects confirmed real, correctly cited, and distinct from every
existing finding — the reviewer grepped the register for each. The F74 correction is right on
both halves (the uncalled Shopify validator is `WebhookService.ValidateHMAC`; the
`VerifyWebhookSignature` F74 names is Razorpay's and IS called from `billing_service.go:181`).

Corrections required, and what they mean:

1. **"Six keys, exactly one stable" is wrong as a generalisation.** The per-row fact holds, but
   the six are never enumerated (the adjacent table has nine rows), and two counter-examples
   come from the document's own step list — `partner_accounts.partner_id` and
   `apps.(partner_account_id, partner_app_id)` also move under none of the four events. The
   operative reason is not "historical fact vs live relationship" but that all four events are
   shop-level.
2. **The `shopify_shop_gid` claim is overstated**: `ledger-rebuild.md` ② does record it as an
   available grain with "reason unrecorded", and the identity doc cites that very step two
   lines above the ⚠ saying the alternative appears nowhere.
3. **The superseded list misses `ledger-rebuild` ⑬**, and the "three contradictory statements"
   count is itself incomplete — `ledger-rebuild` ⑧ is a fourth.
4. ⑫'s conclusion is right but cites only the legacy scheduler, so it reads as if nothing syncs
   in queue mode. The nightly catch-up scheduler needs naming.
5. ⑮ mis-cross-references ⑨ twice, reinstating the error the document exists to correct.
6-8. Form: no `CHOICE` marker anywhere, ⑳'s ADD names no artefact, ten over-long hazards, four
   findings unmarked.

**Two incomplete enumerations in one document, one of them in the same paragraph as the
headline claim.** Both are the skill's own named failure mode ("enumerate completely or say you
did not"), and both were produced by a writer that got ~70 citations exactly right — which is
the argument for the separate verifier, since no amount of care on the writer's side was going
to catch them.

## Ruling — Task 1 length

609 lines against the plan's ~400 guidance. **Accepted.** The slab itself *shrank* under the
corrections (284 → 269); the growth is the seven dated `*Corrected 2026-12-20:*` notes, the
enumerated eight keys, the fifth-event paragraph and the new Detail ⑫. The skill is explicit
that correction history belongs in the step rather than in a trailing section, and the plan's
figure was guidance, not a constraint. Compressing the notes to hit 400 would trade the thing
the form exists for against a number. Cost if wrong: a longer read.

Independently re-verified by the controller before commit: form 20/20/20, slab 269 lines with
zero markdown markup, `<details>` 7/7, 8 `⚠ FINDING:` markers, 1 `⚠ CHOICE` marker, 7 dated
correction notes, all 20 ADDs present and the one unbuilt ADD naming an artefact.

## Task 2 — writer's report (unverified until the review lands)

Eight new defects claimed, F86–F93. Headline claim: **"not re-derivable" is the wrong verdict on
`daily_metrics_snapshot`, and the right one is worse** — `BackfillHistoricalSnapshots` rebuilds it
on every full sync into a *different* series (replayed days are charge-recency-only and never
status-reconciled; `total_subscriptions` is monotonic by construction; the series is bounded by
the first and last transaction), the write is `ON CONFLICT … DO UPDATE`, and migration 000006 has
no provenance column. So a replayed day overwrites an observed one and is indistinguishable
afterwards. *Re-derived into a different series, written over the old one* is worse than a loss,
because a loss is visible.

Sharpest claimed defects, pending verification:
- **F88** — follow the DR runbook literally and the host boots with **no authenticated routes at
  all**: `firebase-credentials.json` is bind-mounted, in no dump and never mentioned in §2, so
  `NewFirebaseAuthService` fails, `main.go:111-113` warns and continues, `AuthMW` is nil, and
  `/health` stays green while §4's first step ("a user signs in") is impossible.
- **F87** — the runbook says generate a fresh `ENCRYPTION_MASTER_KEY`, `deploy/.env.example` says
  reuse it. Both current, neither names the branch it assumes. Correct after a total loss; after a
  restore from §5's own dump it makes every stored Shopify token permanently undecryptable.
- **F92** — §0's loss classification is incomplete in both directions, and nine genuinely
  unrecoverable tables appear in neither §0 nor §6. Sub-claim: the snapshot table is called
  "never deleted / immutable audit trail" in both migration 000006 and CLAUDE.md §9, and
  `ResetAppData` deletes it by `app_id` like any other sync artifact.
- **F89** — the off-box gate is skipped when `BACKUP_REMOTE` is unset, which is the example
  env's default: two warnings, then the **success** heartbeat with no copy attempted. All five
  tests set the variable, so none covers it.
- **F91** — `entity.NewApp` defaults the revenue-share tier to 0% while migration 000017 defaults
  the column to 20%, so after a rebuild every app's Fee Audit compares real deductions against a
  0% expectation.

Also claims ⑱ states plainly that nothing in ⑧–⑬ addresses the actual 2026-09 cause (a payment
lapse), and that auto-pay is *recorded, unowned, unverified* rather than unrecorded.

Writer flagged: 552 lines, above the plan's ~400, matching the sibling's density on the brief.

## Task 2 — review verdict: publishable with named corrections

Centrepiece claim **confirmed**, including an ordering the writer only implied:
`snapshot_processor.go:79` runs the backfill, `:88` then runs `RefreshTodaySnapshot`, so today's
row really is reconciled *after* the replay has overwritten it. All four reasons verified
independently; reason 1 called "the strongest-verified claim in the document". All eight
findings real. Both "not a defect" calls upheld.

Corrections, with the two that change conclusions first:

1. **The centrepiece enumerates four structural differences and there are six.** Both missing
   ones are already written down in this repo: a replayed row's revenue window ends at that
   day's *midnight* while an observed row's ends at `now` (the code says so at
   `ledger_service.go:445-447`), and `total_subscriptions` is counted per *domain* in the replay
   and per *GID* in the reconciled row — `future.md:388-393` quantifies that on a real app at
   1016 vs 926, a ~10% step landing exactly at the join between the two series.
2. **"No authenticated route at all" is wrong** — the Revenue API block is gated on
   `APIKeyAuthMW`, which has no Firebase dependency. After a Firebase-less boot the API-key
   integrator endpoints keep serving while every human-facing route disappears. And an
   unregistered route answers **404, not 401** (`router.go:84`, no `NotFound` handler) — which is
   the actual mechanism by which the failure is silent, and F53 already records the client
   rendering those 404s as "Connect Your First App".
3. `app_reviews` is class B behind a class C precondition, not class A; `shops` in class A
   contradicts the document's own cost toggle.
4. F87 **libels the file that got it right** — `.env.example:42` does name its branch; the
   runbook is the one-sided party. And a bad key breaks every sync, not just `GetToken`.
5. "Every gate is covered by a test" is false and the cite proves it — `gzip -t` has none.
6-11. Header's ⑧–⑬ range, a stale `/health` body, `org_members` owner rows, ③'s
   already-bumped constant, cite drift, inconsistent path prefixes, a second delete path, and
   `DEFAULT_20` being unreachable dead code (which makes F91 stronger).

**Third document in a row to ship an incomplete count stated as exhaustive**, and this one sat in
the section the document tells the reader to read first. The prompt already carries the rule
("enumerate completely or say you did not") and the plan repeats it with the measurement. It is
not binding in practice — worth a structural fix in the prompt rather than another restatement.

Also: the writer's "87 file:line refs" does not reproduce by any method (80 unique explicit, or
127 counting bare continuations). Not in the document text, so nothing to fix — but it is the
one count whose method was not stated, and it is the one that failed.

## Ruling — Task 2's declined correction, and a controller error

The writer **declined correction 1's second half and was right.** I relayed the verifier's
request to add `future.md`'s 1016-vs-926 grain step as a sixth structural difference, with a
"~10% discontinuity someone will see after the first rebuild". `future.md:391` names the cause:
`subscriptions` persisted with `ON CONFLICT (shopify_gid)`, collapsing several domains onto one
GID. **Migration 000049 — two commits back on this branch — re-keyed that upsert to
`(app_id, myshopify_domain)`, which is the grain the snapshot already counted.** The collapse
cannot happen. Verified independently: `subscription_repository.go:45` and `:123`, against
`ledger_service.go:162-163`.

So the instruction would have reinstated the defect my own migration exists to fix, from a
source that predates it — and `identity-and-keys.md` ⑮ already carries a dated correction for
exactly that error shape. The writer wrote the historical gap, named 000049 as closing it, and
then gave the smaller residual difference that *is* still live (the persisted set is pruned of
departed domains while the cumulative slice can never drop one, so today's reconciled row can
sit *below* the replayed series' final point).

**This is the prompt's own rule, broken by the controller:** *brief the question, not the
expected answer.* I passed on a conclusion with its number attached instead of asking what the
grain difference is today. A writer deferring to it would have published a false claim with a
real citation, which is the worst output this process can produce.

## Task 3 — writer's report (unverified until the review lands)

Seven new defects claimed, F94–F100. Centrepiece: *"completed" is a statement about a Go return
value* — it asserts nothing about rows fetched, shops refreshed or upstream agreement. Its
corroboration is historical rather than inferred: ADR-048 records a `completed` full sync that
silently dropped **88 active paying stores** with no error, found by hand with SQL. The identity
defect behind it is fixed; nothing in the verdict path changed.

**It corrected my brief.** I named four states to distinguish; the writer found seven endings and
says a job stuck in `processing` has three causes, of which the recovery sweeps fix one — a dead
worker IS reclaimed, but a panicked processor (F96) keeps its heartbeat goroutine alive so both
sweeps skip it forever, and a cancelled child (F95) is never written a terminal status at all.
Two of the seven were not in my list.

**F94 confirmed by the controller before the review, because it is the sharpest:**
`fetchTransactionPage` sets `variables["appId"]` under the comment *"Pass app GID so the API
returns only this app's transactions"* — and the query declares only
`($first, $after, $createdAtMin, $createdAtMax)` with no app filter anywhere in it
(`shopify_partner_client.go:501-503` vs `:587-590`). The app filter is a comment, not a filter.
Taken with F82 — `entity.FilterTransactionsByApp`, whose doc comment says the Partner API returns
transactions for all apps in the org so callers must filter, has zero callers — an app's ledger is
populated from the organization's entire stream and every node is stamped with the caller's appID.

## Task 3 — review verdict: publishable with named corrections

Cite precision called "the highest I have seen in this corpus". Centrepiece confirmed exactly;
ADR-048's 88 dropped stores verbatim; all three stuck-`processing` causes confirmed including the
escalation; F94 confirmed after reading the whole query string, and judged to *sharpen* F82 rather
than contradict it — F82's "latent S1" becomes actual, because there is no variable for Shopify to
honour. F99's mechanism dispute resolved **in the writer's favour**: the in-code comment names the
right outcome and the wrong mechanism. All counts re-derived and correct.

**The correction that matters, verified by the controller:** the document said "nothing in the
verdict path changed" since ADR-048. False, and the truth is worse. `defer logging.Recover(ctx,
"queue-process-job")` — the sole cause of the never-reclaimed `processing` row — was added on
**2026-12-16 by `3c81394`, "fix(reliability): recover the 12 goroutines the first pass missed"**.
Five days before the draft. Before it, a panic in `Process` crashed the process — and a restart is
exactly what unsticks the row (goroutine dies, heartbeat expires, `RecoverOnStartup` re-enqueues).

**So the reliability hardening traded a loud crash that self-healed for a quiet survival that
wedges the job until the next deploy.** It is a five-day-old regression introduced by a fix, not a
legacy condition. `a7117ca`'s own commit body reasons about this exact trade-off for the heartbeat
loop — "A panic that previously crashed the process loudly would instead become a silent duplicate
sync" — and never applies it to `processJob`. The derivation found a defect in this project's own
most recent reliability work, which is the strongest case yet for writing these.

Seven other corrections: ten of twelve call sites discard the error (not twelve); `/sync/jobs` does
serve terminal verdicts to the owning partner, so ⑭'s "only surface" is wrong; one test does
reference `cancelled`; a scheduler grep that returns two hits, not none; a third *and fourth*
silent exit in `status_processor`; two cite fixes in F94; and ending 7 is a live API behaviour, not
only a compiled default.

**Fourth document in a row with an enumeration stated as exhaustive.** This one carried an explicit
completeness disclaimer on its endings table — and the defect landed in a *hazard* written as an
enumeration ("A THIRD OUTCOME"), which the disclaimer did not cover. The hedge does not generalise;
the construction has to.

## Ruling — Task 3, and a second controller error

The writer **corrected my line numbers and was right.** I relayed the verifier's
`:501` = declaration / `:502` = field call for F94. Actual: `:501` is the Go string assignment,
`:502` is the GraphQL declaration, `:503` the field call — verified by the controller with
`sed -n '501,503p'`. The writer's original `:502-503` was a correct range whose only defect was
not distinguishing the two roles; it applied the substance with the true numbers. Shipping `:501`
on the claim a reader checks first would have been self-defeating.

That is the second correction of mine a writer has declined on this branch, both times correctly.
Both were relayed numbers I had not re-derived — the first a stale `future.md` conclusion, the
second a reviewer's line numbers. **The pattern is mine: I am passing through other agents'
specifics without re-running them.** The method's own rule covers it (re-derive every count before
publishing it) and I have been applying it to writers and not to myself.

## Task 4 — writer's report (unverified until the review lands)

Nine defects claimed, F101–F109. Centrepiece: **of the seven places a tier decides anything,
paying can move exactly one — and that one cannot run.** Six gates read `organizations.plan_tier`,
which no runtime path raises above FREE (F29); the seventh reads the field billing *does* write,
and belongs to a service with zero non-test callers, so the gate never executes. `CanUseSSO` has
no call sites and no feature behind it.

Consequence the writer draws plainly: **team access — ADR-034's headline — is unreachable for every
org created after migration 000042**, because a FREE org's sole member already satisfies `1 >= 1`.

**F102 verified by the controller before the review, because it is a security claim.** The billing
handler is constructed on `cfg.Razorpay.KeyID != ""` alone (`main.go:678`) — nothing requires
`RAZORPAY_WEBHOOK_SECRET`, which `.env.example:61` ships empty — and
`VerifyWebhookSignature` with an empty secret computes `HMAC-SHA256("", body)`
(`razorpay_client.go:157-161`), which any caller can reproduce. The writer adds the exploit path:
`CreateCheckout` returns the local `razorpay_subscription_id` and persists the row *before*
payment, so an abandoned checkout supplies everything a forged `subscription.activated` needs.
Whether anything else blocks it is for the reviewer.

Also claimed: the lifecycle responds to two of five events and records three, with refunds neither
responded to nor recorded; a recovered payment never leaves HALTED, and that payer's own billing
screen reports them as never having subscribed while `/api/v1/me` reports their paid tier (F105);
`COMPLETED` is a terminal status no event writes, which `TotalCount: 120` guarantees will arrive
(F106); and three billing ADRs read "Accepted" while being substantially false as descriptions of
the code (F109).

Memory's Flutter claim **held, with a qualification the writer kept**: purchase and status UI exist
only in the dead Bloc app, but the *entitlement display* was ported — four live screens read
`plan_tier`, and there is a dead "Upgrade to PRO" button whose body is a TODO, shown precisely
when the app-count limit bites.

## Task 4 — review verdict: publishable with named corrections

**No claim false on its substance.** All 117 cites resolve. F102 confirmed in every link, with the
reviewer stating plainly that a forged activation **would succeed** — no middleware, no
signature-presence check, no IP allowlist, no replay guard, and the handler 200s on every path.
The centrepiece's **seven gates is complete**: the reviewer searched past the writer's method —
every `PlanTierPro`/`PlanTierStarter`/`"PRO"` comparison, every `plan_tier` SQL site, `IsPro`,
`requirePro`, `entitle|paywall|feature_flag` tree-wide — and found no eighth. F101, F105, F106,
F109 and both halves of the Flutter claim all confirmed.

**The addition that matters: the document's two strongest claims never meet.** A forged activation
sets `user.plan_tier = PRO`, which moves only gate ⑧ — the one that never executes. So today it
buys an ACTIVE row and three surfaces saying PRO, and **no enforceable capability**. The severity
is *latent*: it becomes real privilege escalation the moment the user tier is wired to a gate that
runs. Being asked to add it.

Nine corrections. The one that matters for the method: **the Dart subtotals were wrong — 19+12,
not 20+11 — and the total 31 was right, which is why it survived.** A hazard-line count again, in
the fifth document running. Both halves off by one in opposite directions is exactly the shape a
total-only check cannot catch.

Three free strengthenings found by the reviewer: `InsightHandler` **is** constructed and serves the
`daily_insight` table, so the AI-insights feature is a **live endpoint over a permanently empty
table**, not merely a dead gate; **ENTERPRISE** is a fourth phantom tier promised by two Accepted
ADRs and absent from the enum; and the live app defaults a missing tier to `"STARTER"` in the same
way the document flags only for the dead Bloc app.

## Ruling — Task 4's two narrowed corrections, both correct

The writer narrowed two of my items rather than applying them as written, and both narrowings are
right:

1. **The Webhooks screen is demo-gated.** I passed on "renders mocked Razorpay rows, which a reader
   could mistake for a real billing surface". `WebhookProvider` returns the fixtures only in demo
   mode and an empty list otherwise, so in live mode the screen is **blank rather than wrong**. The
   writer kept the observation in that form and deferred the boundary itself to `demo-mode.md`.
2. **My ParseX denominator counted test files.** I relayed "8 of the 19 value-object files"; there
   are 19 `.go` files in `valueobject/` but **15 non-test** — verified by the controller — and a
   `_test.go` file cannot define the constructor. The document says 15.

Both were numbers I relayed from the reviewer without re-deriving. **That is now three times on this
branch**, and all three were the same error: passing another agent's specifics through unchecked.
The method's rule — re-derive every count before publishing it — applies to the controller relaying
a correction exactly as it applies to a writer publishing a claim, and the ledger should be read as
evidence that I did not apply it to myself until it had happened three times.

