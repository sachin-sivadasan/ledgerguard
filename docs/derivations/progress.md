# Tier 2 derivations — ledger

Plan: `docs/superpowers/plans/2026-12-20-tier2-derivations.md`
Origin list: `docs/MUST_FIX_FINDINGS.md` (the first, rejected must-have list, reframed)

| # | File | Question | Status |
|---|---|---|---|
| 1 | `identity-and-keys.md` | What identifies a shop, a subscription, a transaction | pending |
| 2 | `durability-and-recovery.md` | How the product survives losing its host | pending |
| 3 | `sync-truthfulness.md` | How you know a sync worked | pending |
| 4 | `free-to-paid.md` | How a shop becomes a paying customer | pending |
| 5 | index + cross-references + close the origin list | — | pending |

**In flight:** nothing yet.

## Notes

- A fresh agent writes each one; a DIFFERENT fresh agent verifies it. Never the same agent.
- Findings go to `docs/DERIVATION_FINDINGS.md` as they are found (next free id: F78).
- Task 1 is expected to contradict existing code and docs: identity is currently answered in
  three places that disagree (ADR-048 transactions, ADR-054 subscriptions, F74 webhooks).
