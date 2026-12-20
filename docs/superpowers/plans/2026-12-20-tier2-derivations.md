# Plan — Tier 2 derivations (4 subsystems)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Four derivations covering the questions the first (rejected) must-have list was really pointing at, reframed from "what is broken" into "what question does this answer".

**Architecture:** Docs only. One file per subsystem into `docs/derivations/`, using the
`derivations` skill at `~/.claude/skills/derivations/SKILL.md`. **No product code changes in
any task.** Findings go to `docs/DERIVATION_FINDINGS.md` as they are found, not buried in prose.

**Spec:** `docs/MUST_FIX_FINDINGS.md` is the origin list; this plan is its reframing. The
mapping is in the task titles. Items 5 (invented numbers → `demo-mode.md`) and 3 (what MRR
means → split across `ledger-rebuild.md` and `plan-and-price.md`) are **already covered** and
are not tasks here; item 3 gets a cross-reference note instead (Task 5).

## Global Constraints

- **Verify from code, never from docs.** `docs/designs/` and `docs/prds/` are stale in at
  least five known places. Cite code; cite a design only to record a divergence.
- **Every ADD names a real artefact and cites it `file:line`.** An ADD you cannot cite is
  either not built — say so loudly *in the step* — or an intention described as a fact.
- **Before writing "unrecorded", search all of these and include a "where I looked" line:**
  `DECISIONS.md`, `IMPLEMENTATION_LOG.md`, `future.md`, `TEST_PLAN.md`, `verification.md`,
  `docs/developer/`, `docs/designs/`, `docs/prds/`, code comments, and commit bodies
  (`git log -S <symbol>`). *Every defect in all four reviews of the 2026-12-16 run was a
  wrong recorded/unrecorded verdict, and three times the reason sat in a code comment the
  writer had already listed among what it searched.*
- **A recorded-but-WRONG reason is a stronger finding than an unrecorded one.** Say so.
- **`CHOICE:` is OPTIONAL.** Include it where the NEED did not force the ADD and another
  design would have served; name the alternative and the real reason, or `reason unrecorded`.
  Never invent a rationale to fill it. Two or three per twenty-step chain is normal density.
- **Re-derive every count before publishing it.** If the document says "N places", prove N by
  re-running the method. *One document in the last run claimed five writers of a column;
  there were seven, and both misses were inside code blocks it had already quoted.*
- **Mechanical form check before every commit** — inside the slab, the counts of `WANT:`,
  `└─ need:` and `⟹ ADD` must be equal and equal the step count:
  ```bash
  python3 - <<'EOF'
  import pathlib
  s = pathlib.Path("docs/derivations/<file>.md").read_text().split("\n")
  f = [i for i,l in enumerate(s) if l.strip()=="```"]; slab = s[f[0]+1:f[1]]
  w=sum("WANT:" in l for l in slab); n=sum("└─ need:" in l for l in slab); a=sum("⟹ ADD" in l for l in slab)
  print(w, n, a, "OK" if w==n==a else "BROKEN")
  EOF
  ```
- **Do not duplicate an existing derivation.** Where a chain reaches into one, cite the file
  and the step number and move on. The twelve existing ones are in `docs/derivations/README.md`.
- One ADD per step. No forward references. Number the steps. Keep each file under ~400 lines.
- **A fresh agent writes; a DIFFERENT fresh agent verifies.** The reviewer's brief is *verify
  truth, not writing*: open every `file:line`, re-derive every count, and report which claims
  it CONFIRMED as well as which are wrong.
- Keep `docs/derivations/progress.md` as the ledger, with an explicit "in flight" line.
  Conversation memory does not survive compaction, and a dispatched agent and a
  never-dispatched one produce identical silence.
- Commit per task: `docs(derivation): <the question it answers>`. **No `Co-Authored-By`.**

## Review Focus

- **Identity is answered in more than one place and they disagree.** The transaction key, the
  subscription key and the webhook lookup were three different answers to one question this
  week (ADR-048, ADR-054, F5/F74). The derivation must say what each level's key *is*, not
  just what it currently happens to be.
- **"Durable" claims that nothing implements.** `DISASTER_RECOVERY.md` specified a nightly
  dump for months with no implementation (F9). Every durability ADD must be cited or marked
  unbuilt in the step.
- **A green sync that is not green.** Partial failure, a worker that died holding a lock, and
  a wave that completed with zero rows all have to be distinguishable in the chain.
- **Billing state that the product does not enforce.** A plan tier that gates nothing is a
  finding, not a step.
- **Numbers.** Any "N handlers", "N providers", "N writers" must be re-derived, per the
  Global Constraints.

---

### Task 1: What identifies a shop, a subscription and a transaction

**File:** `docs/derivations/identity-and-keys.md`
**Origin:** must-fix item 2, "Transaction identity — the money source can be silently overwritten"

**The question:** at each level — partner account, app, shop, subscription, transaction, usage
record — what is the key, what is the grain, and what happens when the key changes?

**Read:** `migrations/` (000004, 000005, 000013, 000014, 000023, 000029, 000045, 000048, 000049),
`internal/infrastructure/persistence/{subscription,transaction,admin}_repository.go`,
`internal/revenue_api/.../usage_status_repository.go`, `ledger_service.go`'s grouping,
`shopify_partner_client.go`'s GID handling, ADR-048 and ADR-054, findings F4, F5, F70, F73, F74.

- [ ] Write the chain, verify against the code, run the form check, commit.

Must cover: why `shopify_gid` is not an identity (Shopify mints a new one per plan change);
why the domain is; `stable_domain_key`'s purpose and whether anything uses it; `shops` having
no `app_id` at all; and `api_usage_status` having none either (F70).

### Task 2: How the product survives losing its host

**File:** `docs/derivations/durability-and-recovery.md`
**Origin:** must-fix item 1, "Durability — the product and its data survive"

**The question:** which data is re-derivable from Shopify and which is not, what preserves the
rest, and how you would find out it had stopped.

**Read:** `docs/DISASTER_RECOVERY.md`, `scripts/backup/*`, `deploy/`, `migrations/` for what is
derived vs authored, `daily_metrics_snapshot` (declared not re-derivable), findings F9, F3.

- [ ] Write, verify, form check, commit.

Must state plainly: the 2026-09 loss was a payment lapse, not a technical failure, and no
backup design addresses that. Mark the backup scripts as **built but not installed**.

### Task 3: How you know a sync worked

**File:** `docs/derivations/sync-truthfulness.md`
**Origin:** must-fix item 4, "Sync truthfulness — a failed sync looks like a successful one"

**The question:** what "completed" means, what a partial failure looks like from the outside,
and who finds out.

**Read:** `internal/infrastructure/queue/{queue,progress,recovery,lock,processor}.go`,
`processors/`, `sync_jobs` schema, the sync status handlers, `docs/derivations/sync-pipeline.md`
(cite, do not duplicate — that one covers the mechanism, this one covers the verdict).

- [ ] Write, verify, form check, commit.

Must distinguish: a wave that completed with zero rows, a worker that died holding a lock, a
child job that failed while the parent reported done, and a sync that ran against an empty
Partner API response.

### Task 4: How a shop becomes a paying customer

**File:** `docs/derivations/free-to-paid.md`
**Origin:** must-fix item 6, "The path from free to paid"

**The question:** what a plan tier is, what it gates, and what happens when payment stops.

**Read:** `internal/application/service/billing_service.go`,
`internal/domain/valueobject/plan_tier.go`, `entity/billing_subscription.go`, the Razorpay
client and webhook handler, the org member-limit check, and the Flutter billing UI — which
per memory exists **only in the dead Bloc app** and was never ported.

- [ ] Write, verify, form check, commit.

Every gate must be cited. A tier that gates nothing is a finding for
`docs/DERIVATION_FINDINGS.md`, not a step in the chain.

### Task 5: Cross-reference, index, and close the origin list

**Files:** `docs/derivations/README.md`, `docs/derivations/ledger-rebuild.md`,
`docs/derivations/plan-and-price.md`, `docs/MUST_FIX_FINDINGS.md`, `IMPLEMENTATION_LOG.md`,
`prompts.md`, `verification.md`

- [ ] Add the four new files to the README index, with the question each answers.
- [ ] Must-fix item 3 ("what MRR means") gets a dated cross-reference note at the top of
      `ledger-rebuild.md` and `plan-and-price.md` naming where the disagreement is recorded —
      not a new file.
- [ ] Annotate `docs/MUST_FIX_FINDINGS.md` with where each of its six groups ended up: 1→Task 2,
      2→Task 1, 3→cross-reference, 4→Task 3, 5→`demo-mode.md`, 6→Task 4. The register was
      written as "parked"; say what happened to it.
- [ ] Log the run per the pre-commit checklist.
