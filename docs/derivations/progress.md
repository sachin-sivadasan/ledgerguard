# Tier 2 derivations — ledger

Plan: `docs/superpowers/plans/2026-12-20-tier2-derivations.md`
Origin list: `docs/MUST_FIX_FINDINGS.md` (the first, rejected must-have list, reframed)

| # | File | Question | Status |
|---|---|---|---|
| 1 | `identity-and-keys.md` | What identifies a shop, a subscription, a transaction | ✅ **done** — 20 steps, reviewed, 8 corrections applied, F78–F85 filed |
| 2 | `durability-and-recovery.md` | How the product survives losing its host | pending |
| 3 | `sync-truthfulness.md` | How you know a sync worked | pending |
| 4 | `free-to-paid.md` | How a shop becomes a paying customer | pending |
| 5 | index + cross-references + close the origin list | — | pending |

**In flight:** nothing. Task 2 (`durability-and-recovery.md`) is next.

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

