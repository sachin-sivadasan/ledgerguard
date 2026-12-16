# Plan — core derivations (10 subsystems)

Write one derivation per subsystem into `docs/derivations/`, using the
`derivations` skill at `/Users/sachins/.claude/skills/derivations/SKILL.md`.
**Docs only. No product code changes in any task.**

## Global Constraints (bind every task)

- **Verify from code, never from docs.** The 18 as-built designs in `docs/designs/`
  are STALE in at least five places (they claim a cross-tenant IDOR and an unwired
  `RequireOrgRole` that the S1–S7 sprint closed). Cite code; cite a design only to
  note a divergence.
- **Every ADD names a real artefact and cites it `file:line`.** An ADD you cannot
  cite is either not built — say so loudly in the step — or an intention described
  as a fact.
- **`CHOICE:` is OPTIONAL but valuable.** Include it where the NEED did not force the
  ADD and another design would have served: name the alternative and the real reason.
  Omit the line where the ADD is genuinely forced. Never invent a rationale to fill it.
- **Where the reasoning is unrecorded, say so.** Both inventories found the same
  pattern: defensive details carry comments naming the failure they guard; structural
  decisions carry at most a one-line *what*. Write `reason unrecorded` rather than a
  plausible guess. This is the single most important constraint.
- Shape per the skill: title · `Verified against <repo>@<sha>, <date>.` · one bold
  sentence · the chain in ONE fenced slab · centrepiece (only if there is one) ·
  `## Detail` toggles · `## The reusable core = N pieces` · `## What this does not include`.
- **Every step has all three lines, in order: `WANT:` → `└─ need:` → `⟹ ADD:`.**
  A step that jumps from WANT to ADD asserts a conclusion without saying what would
  have to be true for it, which is the whole argument. This is checked mechanically
  before any task is committed — the counts of WANT, `└─ need:` and `⟹ ADD` inside the
  slab must be equal and must equal the step count:
  ```bash
  python3 - <<'EOF'
  import pathlib
  s = pathlib.Path("docs/derivations/<file>.md").read_text().split("\n")
  f = [i for i,l in enumerate(s) if l.strip()=="```"]; slab = s[f[0]+1:f[1]]
  w=sum("WANT:" in l for l in slab); n=sum("└─ need:" in l for l in slab); a=sum("⟹ ADD" in l for l in slab)
  print(w, n, a, "OK" if w==n==a else "BROKEN")
  EOF
  ```
  (Task 2 shipped with 18 WANTs, 18 ADDs and 17 needs — the missing one was on its most
  consequential step. Two review passes checking whether claims were TRUE both missed it,
  because neither was checking whether steps were COMPLETE.)
- `CHOICE:` stays optional — but an inference the repo never justified is close to an
  unmarked choice. Where you record an inference with no recorded reason, consider whether
  it is really a CHOICE and mark it if so. Do not force one onto a genuinely forced step.
- One ADD per step. No forward references. Number the steps.
- Keep each file under ~400 lines.

## Tasks

1. **Sync pipeline** → `docs/derivations/sync-pipeline.md` — one click → enqueue → worker
   pool → distributed locks + heartbeats → the three-wave order → crash recovery → how the
   UI learns it finished. Note: ~14 "Bug N fix" comments reference bug reports absent from
   the repo; record those as guards whose reason is unrecorded.
2. **Ledger rebuild** → `docs/derivations/ledger-rebuild.md` — transactions → subscriptions
   → snapshots. The destructive deterministic rebuild and its inference rules about Shopify data.
3. **Risk & the cancel trap** → `docs/derivations/risk-and-cancel-trap.md` — two engines that
   disagree by design, the reconciling rule, and the wave order that makes them agree.
4. **Demo mode** → `docs/derivations/demo-mode.md` — client-only; 33 providers; the
   coordinator; the connect screen's divergent copy; where mock data can reach a live user.
5. **Auth & tenancy** → `docs/derivations/auth-and-tenancy.md` — Firebase → org → partner
   account → app ownership; three resolution points; 404-not-403; `X-Org-Id` as client state.
6. **Plan and price** → `docs/derivations/plan-and-price.md` — what a "plan" is when the
   Partner API carries no plan name; `BasePriceCents`; pseudo-labels; long-tail collapse.
7. **Freshness & refresh** → `docs/derivations/freshness-and-refresh.md` — the data-loading
   mixin's four triggers and 2-minute window; app selection's two sources of truth; snapshots.
8. **Degradation policy** → `docs/derivations/degradation-policy.md` — nil-guarded startup
   (a missing env var removes API surface instead of failing boot) and the three failure widgets.
9. **Reports layer** → `docs/derivations/reports-layer.md` — ~25 handlers' unwritten
   conventions; preview → paginated detail; the two paging idioms; the two "totals".
10. **Earnings, fees & payouts** → `docs/derivations/earnings-and-fees.md` — earnings status
    machine, fee verification, the Guard wedge, and the tier default that cries wolf.
