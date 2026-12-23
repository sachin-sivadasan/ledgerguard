# TEST_PLAN Accuracy Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make a ✓ in `TEST_PLAN.md` mean what it says, row by row, and add the one guard that can mechanically catch the worst class of drift.

**Architecture:** The file already carries an honest banner (audited 2026-12-21) saying the ✓ column is not evidence — and then presents 597 bare ✓s. A reader scanning one row sees a tick. The fix is to move the truth from the banner **into the rows it is about**, using the annotation pattern the file already uses at RC-004. Plus a guard: TEST_PLAN must not name Go symbols that do not exist in the tree.

**Tech Stack:** Markdown (`TEST_PLAN.md`), Go (one guard test).

**Spec:** `docs/DERIVATION_FINDINGS.md` rows F99, F111, F113, F114, F115, F116, F117.

## Global Constraints

- **One commit per finding**, revertible alone.
- **Annotate, do not delete.** A row's history is why it is listed; the pattern is RC-004's
  `✓ re-verified <date> — <what was wrong>`.
- **No ✓ may be added** for a test that does not exist. Where a test now exists (Q-034, from
  today's F141 work), cite the file.
- **The banner's sampled figures are not re-estimated.** They were measured with a recorded seed;
  changing them without re-sampling would be the exact failure this file is about.

## Review Focus

1. **A row whose symbol was renamed, not deleted** — the guard must not fire on a symbol that
   exists under a new name elsewhere. *Pinned in Task 6.*
2. **Backticked prose that is not an identifier** (`__typename`, `file:line`, SQL) — the guard must
   not flag these. *Pinned in Task 6.*
3. **A row annotated as untested that later gains a test** — nothing forces the annotation off.
   Recorded as a known limit, not tested; no mechanism can detect it.
4. **Q-034's banner line is now stale** — it says "no test at all", which stopped being true today.
   *Pinned in Task 1.*
5. **The chat-module count depends on the denominator** — `main.go` registers six, CLAUDE.md §12
   documents a different six. *Pinned in Task 5.*

---

### Task 1: F99 — Q-034 is now genuinely covered

**Files:** Modify `TEST_PLAN.md:1160` (Q-034 row) and `:22` (banner line).

- [ ] **Step 1: Verify the tests exist and drive the behaviour**

Run: `grep -rl "partial_failure\|PartialFailure" backend --include="*_test.go"`
Expected: `queue/partial_failure_worker_test.go` and `queue/processors/partial_failure_test.go`.

- [ ] **Step 2: Annotate Q-034 with the covering files and what changed**

The row's ✓ became true on 2026-12-23. The mechanism F99 described — processor writes the
status, worker's `MarkCompleted` predicate matches zero rows — no longer exists: the processor
returns `queue.ErrPartialFailure` and the worker records the status.

- [ ] **Step 3: Correct the banner's "Q-034 (no test at all)" line** to say it was true when
      written and is now covered, with the date.

- [ ] **Step 4: Commit** — `docs(test-plan): Q-034 is covered as of the F141 fix (F99)`

---

### Task 2: F114 — seven rows for a flow that was deleted

**Files:** Modify `TEST_PLAN.md:229-235` (O-001…O-007).

- [ ] **Step 1: Confirm the symbols are gone**

Run: `for s in StartOAuth OAuthCallback GenerateOAuthURL ExchangeCode; do grep -rl "$s" backend --include='*.go'; done`
Expected: no output — zero hits for all four.

- [ ] **Step 2: Replace each ✓ with a struck-through marker naming the deletion**

The flow was removed in `76dc996`; `shopify_oauth.go:14-16` states the Partner API has no OAuth
authorization flow and tokens are entered manually. The rows outlived their code by one commit.
Keep the rows (history) and make the status unambiguous.

- [ ] **Step 3: Commit** — `docs(test-plan): seven OAuth rows described deleted code (F114)`

---

### Task 3: F113 — a row and its test assert opposite things

**Files:** Modify `TEST_PLAN.md:637` (FW-065).

- [ ] **Step 1: Read the covering test's assertion**

Run: `sed -n '125,140p' frontend/app/test/presentation/pages/partner_integration_page_test.dart`
Expected: a test named `shows Manual Token section even when role not loaded` — the opposite of
the row's "Form hidden".

- [ ] **Step 2: Correct the row to the behaviour the test asserts**, noting that the row and the
      test contradicted each other and which one matched the code. RC-004, the other instance,
      was already corrected on 2026-12-21.

- [ ] **Step 3: Commit** — `docs(test-plan): FW-065 claimed the opposite of its own test (F113)`

---

### Task 4: F116 — two rows document constants no test uses

**Files:** Modify `TEST_PLAN.md:1151` (Q-024), `:1184` (Q-062).

- [ ] **Step 1: Confirm what the tests actually pass**

Run: `grep -n "NewProgressTracker" backend/internal/infrastructure/queue/progress_test.go | head`
Expected: intervals passed equal (`0,0` / `1h,1h`), so swapping the two would pass.

- [ ] **Step 2: Rewrite both Expected Results to the mechanism that is tested**, with the
      configuration named as untested: Q-024's 2s/30s live only at `main.go:755`; Q-062's
      `heartbeatTTL = 20m` is asserted nowhere and **no test advances miniredis time**, so expiry
      is inferred from key-absence.

- [ ] **Step 3: Commit** — `docs(test-plan): two queue rows documented untested constants (F116)`

---

### Task 5: F117 — four registered chat modules have no tests

**Files:** Modify `TEST_PLAN.md` §10 rows.

- [ ] **Step 1: Establish the denominators**

Run: `ls backend/internal/chat/modules/` and `grep -n "RegisterModule\|registry.Register" backend/cmd/server/main.go`
Expected: seven directories; six registered. `metrics`, `store_health`, `subscriptions`,
`earnings` have no `*_test.go`.

- [ ] **Step 2: Annotate §10 with which modules are covered**, and record the registration
      discrepancy: `sync` has a test and is **not** registered; `apps` is registered. CLAUDE.md §12
      was corrected on 2026-12-23 to say `sync` is unregistered (F72).

- [ ] **Step 3: Commit** — `docs(test-plan): four registered chat modules have no tests (F117)`

---

### Task 6: F115 + the guard — §11.9 cannot be tested without a database

**Files:**
- Modify: `TEST_PLAN.md:1200-1204` (Q-080…Q-084), the Q-090 row
- Create: `backend/internal/infrastructure/persistence/test_plan_symbols_test.go`

**Interfaces:**
- Consumes: nothing. The guard reads `TEST_PLAN.md` from the repo root.

- [ ] **Step 1: Write the guard's failing test**

Scan `TEST_PLAN.md` for backticked Go-shaped identifiers (`[A-Z][A-Za-z0-9]{3,}`, excluding a
small allow-list of prose terms and SQL keywords) and assert each appears somewhere under
`backend/`. Seed it by asserting `StartOAuth` is **not** present in the file — the row that
motivated this.

- [ ] **Step 2: Run it**

Run: `cd backend && go test ./internal/infrastructure/persistence/ -run TestPlanSymbols -v`
Expected: FAIL while the OAuth rows still name the deleted symbols (if Task 2 has not landed), or
PASS after it — either is informative; record which.

- [ ] **Step 3: Annotate Q-080…Q-084 and Q-090**

`ErrStatusConflict` appears in **zero** test files; every `MarkFailed` in a test is a mock, three
mutating local state and one literally `return nil`. The guard it reports is SQL
(`WHERE id = $1 AND status IN (...)` plus `RowsAffected() == 0`) and cannot be exercised without
a database. `recoverStuckJobs` is now called by a test as of 2026-12-23 (F96) — verify and cite
rather than assuming.

- [ ] **Step 4: Run the guard and the suite**

Run: `cd backend && go test ./internal/...`
Expected: PASS.

- [ ] **Step 5: Mutation-verify the guard**

Add a line to `TEST_PLAN.md` naming a symbol that does not exist; confirm the guard fails naming
it. Remove.

- [ ] **Step 6: Commit** — `docs(test-plan): §11.9's guards need a DB harness, plus a symbol guard (F115)`

---

### Task 7: F111 — the banner reflects what has changed since the audit

**Files:** Modify `TEST_PLAN.md` banner.

- [ ] **Step 1: List what has changed since 2026-12-21**

Q-034 now covered (Task 1); seven OAuth rows marked (Task 2); FW-065 corrected (Task 3); Q-024,
Q-062 corrected (Task 4); §10 annotated (Task 5); §11.9 annotated (Task 6).

- [ ] **Step 2: Add a dated "what changed since the audit" block** beneath the existing banner —
      **without** re-estimating the sampled figures, which were measured with a recorded seed.
      State plainly that the sample has not been re-drawn, so the percentages still describe the
      file as of 2026-12-21.

- [ ] **Step 3: Commit** — `docs(test-plan): record what changed since the 2026-12-21 audit (F111)`

---

## Self-Review

**1. Spec coverage.** F99→1, F114→2, F113→3, F116→4, F117→5, F115→6, F111→7. All seven covered.

**2. Step scan.** Every step names a file, a command, or the exact text to change. Task 6 is the
only one with code; its guard has a seeded assertion so it cannot pass vacuously.

**3. Type consistency.** No cross-task interfaces except Task 7 consuming Tasks 1–6's outcomes,
which are listed.

**4. Review Focus.** Five listed; four pinned to tasks. #3 (an annotation going stale when a test
is later added) is recorded as a limit — no mechanism detects it, and claiming otherwise would
repeat this file's own failure.

**5. Proportion.** Seven tasks, ~130 lines, for a documentation sweep plus one guard test. Shorter
than the findings it implements.
