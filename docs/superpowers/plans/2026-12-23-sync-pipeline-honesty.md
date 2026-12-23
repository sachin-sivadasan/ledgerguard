# Sync Pipeline Honesty Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Stop the sync pipeline reporting work it did not do, destroying what it reported, and leaving cancelled work to re-run.

**Architecture:** Four findings, one theme — a job's record of itself is wrong in four different directions. One of them (F100c) corrupts data, so it goes first. None needs a migration: `cancelled` is already in the status enum, and F97's fix is to stop deleting what already has a TTL.

**Tech Stack:** Go (chi, pgx, go-redis, miniredis).

**Spec:** `docs/DERIVATION_FINDINGS.md` rows F95, F97, F98, F100.

## Global Constraints

- **One commit per finding**, revertible alone.
- **No new migrations.** 000045–000051 are unexecuted; an eighth untested one is worse than waiting.
- **Mutation-verify every behavioural change**, with `-count=1` where a test reads a non-Go file.
- **`completed_items` must mean "units of work completed"** — if a processor cannot count that, it must not invent a number.

## Review Focus

1. **An app that genuinely has zero installs** — must not be mistaken for a fetch anomaly, or a new app never records 0. *Pinned in Task 1.*
2. **A cancelled child whose parent already finished** — writing `cancelled` must not overwrite a terminal status. *Pinned in Task 4.*
3. **A progress key that has already expired** (>2h after termination) — the overlay must fall back to the DB, not blank the response. *Pinned in Task 3.*
4. **A `store_sync` where every brand fetch fails** — must not persist `500/500 completed`. *Pinned in Task 2.*
5. **Redis memory**: keeping progress keys past termination is bounded by the existing 2h TTL; stated, not tested.

---

### Task 1: F100(c) — an empty event fetch zeroes the install count

**Files:** Modify `backend/internal/infrastructure/queue/processors/event_processor.go`; test `.../event_install_count_test.go` (create).

- [ ] **Step 1: Failing test.** With zero events returned and `App.InstallCount = 42`, `UpdateInstallCount` must **not** be called. With a non-empty event set it must be called with the derived count. A brand-new app (zero events, `InstallCount = 0`) must also not be written — nothing changed.
- [ ] **Step 2: Run it.** `go test -count=1 ./internal/infrastructure/queue/processors/ -run InstallCount -v` → FAIL, the count is written as 0.
- [ ] **Step 3: Skip the write when the event set is empty**, logging at Warn. Zero events is not evidence of zero installs; `CountInstalls([])` returns `(0,0)` by construction. The targeted-write comment beside it exists to protect user-set columns — this is the column it failed to protect.
- [ ] **Step 4: Run + full package.**
- [ ] **Step 5: Mutation-verify** — restore the unconditional write; the test fails naming the zeroing.
- [ ] **Step 6: Commit** — `fix(sync): an empty event fetch zeroed the app's install count (F100c)`

---

### Task 2: F98 + F100(a)(b) — count work, or do not claim a count

**Files:** Modify `full_sync_processor.go`, `status_processor.go`, `store_processor.go`; test `.../completed_items_test.go` (create).

- [ ] **Step 1: Failing tests.** `store_sync` where every brand fetch fails must not persist `completed == len(newDomains)`; `status_sync` must persist its own `updated` tally, not `len(subscriptions)`; `full_sync` must not write `6/6` on the partial path. `store_sync` must also carry a failure counter — it has none, and a failed fetch or upsert is a bare `return`.
- [ ] **Step 2: Run them** → FAIL on all four.
- [ ] **Step 3: Make each processor persist what it counted**, and give `store_processor` the failure counter the other two have.
- [ ] **Step 4: Run + full package.**
- [ ] **Step 5: Mutation-verify** each of the three sites separately.
- [ ] **Step 6: Commit** — `fix(sync): three processors persisted a completed_items that was not a count of work (F98, F100ab)`

---

### Task 3: F97 — a terminal job's message is destroyed twice over

**Files:** Modify `worker.go` (`cleanup`), `queue_sync_service.go` (`GetJobProgress`); test `.../terminal_progress_test.go` (create).

- [ ] **Step 1: Failing test.** After a job terminates, `GetJobProgress` must still return the final message. Two independent causes, so assert both: the Redis key survives termination, and the overlay applies to a terminal status.
- [ ] **Step 2: Run it** → FAIL.
- [ ] **Step 3: Stop deleting the progress key at termination** (it already carries a 2h TTL) and **overlay Redis regardless of status**, falling back to the DB when the key has expired.
- [ ] **Step 4: Run + full package.**
- [ ] **Step 5: Mutation-verify** both causes separately — each alone is sufficient to lose the message, which is why the finding says there is no one-line fix.
- [ ] **Step 6: Commit** — `fix(sync): a terminal job's progress message survives the job (F97)`

---

### Task 4: F95 — a cancelled child is never written a terminal status

**Files:** Modify `queue_sync_service.go` (cancel path), `worker.go` (cancelled branch); test `.../cancel_cascade_test.go` (create); modify `TEST_PLAN.md` Q-035.

- [ ] **Step 1: Failing test.** Cancelling a `full_sync` must write `cancelled` to the children's **rows**, not only a Redis flag; and a worker whose processor returns "job cancelled" must leave the row terminal, not `processing`. Assert the row is not left in the shape the recovery sweeps reclaim (`processing`, no heartbeat).
- [ ] **Step 2: Run it** → FAIL: children stay `processing` and re-run within 2h or at the next boot.
- [ ] **Step 3: Write `cancelled` to the children and from the worker's cancelled branch**, guarding against overwriting an already-terminal status (Review Focus #2).
- [ ] **Step 4: Run + full package.**
- [ ] **Step 5: Mutation-verify** both halves.
- [ ] **Step 6: Correct `TEST_PLAN.md` Q-035** — it is marked ✓ and its only covering test builds a single `transaction_sync` job in a fake repo, so the `full_sync` cascade cannot be entered even in principle.
- [ ] **Step 7: Commit** — `fix(sync): a cancelled child job was left to re-run (F95)`

---

## Self-Review

**1. Spec coverage.** F100c→1, F98+F100ab→2, F97→3, F95→4. All four rows covered; F100's three parts are split across Tasks 1 and 2 because (c) corrupts data and (a)(b) are counters.

**2. Step scan.** Every step names files, a command, or the assertion. No step says "handle edge cases".

**3. Type consistency.** `CountInstalls`, `UpdateInstallCount`, `ForceUpdate`, `GetJobProgress`, `SyncJobStatusCancelled`, `FindByParentJobID` all verified against source before writing.

**4. Review Focus.** Five listed, four pinned; #5 (Redis memory) is stated because the 2h TTL already bounds it and a test would assert the TTL, not the growth.

**5. Proportion.** Four tasks, ~90 lines, for four findings whose code change is larger than the plan.
