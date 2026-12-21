# Test Plan Truthfulness Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Make `TEST_PLAN.md`'s ✓ column mean what it claims, and close the one coverage gap the audit found that has money attached.

**Architecture:** The audit (F111, seed `20261221`, 6/20 true) showed the problem is three separable things, not 597 investigations. 321 of 597 ticked rows are Flutter rows covered only by `frontend/app/`, the undeployed Bloc app — one mechanical relabel. One row (RC-002) exposed an untested branch of revenue classification — one test file. The remaining 276 backend rows are unmeasured and need their own sample.

**Spec:** `TEST_PLAN.md`'s head banner (the audit result and its method) and `docs/DERIVATION_FINDINGS.md` F111–F113.

## Global Constraints

- **The relabel is mechanical and must stay mechanical.** The discriminator is the row prefix (`FW`, `FB`, `FE`, `FBLOC`, `FD`), not a judgement about each row. Any row needing judgement is out of scope for Task 1 and gets listed, not guessed.
- **Do not re-tick anything.** A row's ✓ may only change to a weaker claim, never a stronger one, except where a test is newly written in Task 2.
- **TDD for Task 2** (CLAUDE.md §4): failing test, minimal code, run, commit. Note that Task 2 is expected to need **no production change** — if `inferChargeType` is already correct, the test goes from red to green by fixing the *fixture*, and that is the finding.
- `cd backend && go test ./...` passes before every commit; `gofmt -l .` empty.
- Commit messages `test:` / `docs:`; **no `Co-Authored-By`**.

## Review Focus

- **A relabel that overreaches.** `FE-*` (19 rows) was assumed Flutter-era by prefix; confirm it is, or it gets mislabelled. *Checked in Task 1.*
- **The charge-type test passing for the wrong reason.** `default:` returns RECURRING, so a test asserting RECURRING proves nothing. Every case must assert a value `default:` would not produce, or explicitly assert that `default:` is what fired. *Task 2.*
- **A fixture that still identifies by GID.** The repo's Partner-client fixtures name transaction kinds by GID substring. A new test that copies that idiom reproduces the defect. *Task 2.*
- **Sampling the backend rows without a seed**, or after looking at them. The audit's credibility rests on the seed being recorded before the draw. *Task 3.*
- **A row whose text contradicts its test** (F113, FW-065). One was found incidentally; the population is unmeasured and no task currently measures it. *Task 3 should count them while it samples.*

---

### Task 1: Relabel the Bloc-era rows

**Files:** `TEST_PLAN.md`

- [ ] **Step 1: Confirm the prefix-to-app mapping before touching anything.** For each of `FW`, `FB`, `FE`, `FBLOC`, `FD`, locate one covering test and record which app it lives in. Expected: all five are `frontend/app/`. **If any prefix resolves to `frontend-flutter/`, stop and report** — the mapping is the whole basis of this task.
- [ ] **Step 2: Rewrite the status cell for every confirmed Bloc-era row** from `✓` to `✓ Bloc` and add a legend under the banner: *"`✓ Bloc` — covered by a test in `frontend/app/`, the Bloc app, which is not deployed. Not evidence about `frontend-flutter/`."* Scripted, by prefix. Expected count: **321**; report the actual.
- [ ] **Step 3: List, do not guess.** Any row in those prefixes whose covering test is in neither app, or which describes a widget that no longer exists in either, goes in a new `## Unresolved` section at the foot of the file with one line each.
- [ ] **Step 4:** `git diff --stat` shows `TEST_PLAN.md` only; the ✓ count by prefix matches step 2's report. Commit.

### Task 2: Test the charge-type mapping (F112)

**Files:** Create `backend/internal/domain/valueobject/charge_type_test.go`; modify `backend/internal/infrastructure/external/shopify_partner_client_test.go`; `TEST_PLAN.md` rows RC-001–RC-004.

- [ ] **Step 1: Write the failing tests.** A table test over `inferChargeType` covering all four Shopify `__typename` values — `AppSubscriptionSale` → RECURRING, `AppUsageSale` → **USAGE**, `AppOneTimeSale` → ONE_TIME, `AppSaleCredit`/`AppSaleAdjustment` → REFUND (read the switch for the true set; do not take this list on trust) — **plus an unknown `__typename`, asserting what actually happens.** That last case is F76 and must assert the real behaviour, not the desired one.
- [ ] **Step 2: Run and watch it fail.** Expected: the `AppUsageSale` case fails, because no test has ever set `__typename` and the existing fixture reaches `default:`. Record the failure text.
- [ ] **Step 3: Fix the fixture, not the code — if that is what the failure says.** The likely outcome is that `inferChargeType` is correct and `shopify_partner_client_test.go:221-241`'s node carries no `__typename`. Add it, and add a `ChargeType` assertion to the existing `TestFetchTransactions_Success` node — the audit found it asserts gross, net and shop name and never the type. **If the production switch is genuinely wrong, stop and report before changing it** — that is a product bug, not a test gap, and needs its own finding.
- [ ] **Step 4:** `go test ./internal/domain/valueobject/ ./internal/infrastructure/external/ -v`, then the full suite. Commit.
- [ ] **Step 5:** Update RC-001–RC-004's rows to reflect what is now actually covered, and note in `docs/DERIVATION_FINDINGS.md` that F112 is closed and *how* — specifically that RC-001 previously passed only because `default:` also returns RECURRING.

### Task 3: Sample the backend rows

**Files:** `TEST_PLAN.md` (banner), `docs/DERIVATION_FINDINGS.md`

- [ ] **Step 1: Draw before looking.** 40 rows from the 276 non-Flutter ticked rows, with a seed recorded in the commit message. Print the sample, including line numbers, before auditing any of it.
- [ ] **Step 2: Audit each** to the five verdicts F111 used — TRUE / FALSE-no-test / FALSE-unreachable / PARTIAL / DEAD-APP — with `file:line` evidence and the test body read, not its name. Fan out; no agent gets more than ten rows.
- [ ] **Step 3: Count the F113 shape while you are there** — rows whose text contradicts the test they point at. One was found incidentally; nobody has measured the population.
- [ ] **Step 4: Report the backend-only rate with its interval**, next to the all-rows rate, and say plainly whether the backend half is better than the Flutter half or merely differently broken.
- [ ] **Step 5:** Update the banner with both rates and commit.

### Task 4: Documentation

- [ ] `IMPLEMENTATION_LOG.md`, `verification.md`, `prompts.md` per the pre-commit checklist. F112's closure recorded with its mechanism. If Task 1 step 3 produced an `Unresolved` list, say how long it is — that number is the honest remainder.
