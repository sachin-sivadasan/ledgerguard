# Lookup Determinism Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Three lookups that return an arbitrary row (or none) stop doing so, and one tracker entry stops describing the opposite of the code.

**Architecture:** F78, F83 and F73 are the same shape — a query that assumes uniqueness it does not have, or filters on the wrong one of two value formats. Each is fixed by making the query say what the caller means. F86 is a one-line tracker correction.

**Tech Stack:** Go (pgx), PostgreSQL.

**Spec:** `docs/DERIVATION_FINDINGS.md` rows F73, F78, F83, F86.

## Global Constraints

- **One commit per finding**, revertible alone.
- **No new migrations** — 000045–000051 are still unexecuted.
- **Mutation-verify every behavioural change.** Use `-count=1` for anything reading a non-Go file.
- Where a SQL change cannot be unit-tested without a database, guard the **SQL text**, as
  `migration_retry_safety_test.go` and `soft_delete_preserved_test.go` already do.

## Review Focus

1. **A shop with a subscription but no `ShopifyShopGID`** — the handler resolves no GIDs, so the domain branch must still run. *Pinned in Task 1.*
2. **A GID held by two apps, one of which the caller owns** — must return the owned one, not row order. *Pinned in Task 2.*
3. **An org with exactly one partner account** — ordering must not change the existing answer. *Pinned in Task 3.*
4. **A domain that is a substring of another** (`shop.myshopify.com` vs `my-shop.myshopify.com`) — ILIKE `%domain%` over-matches; recorded, since narrowing it needs the writer normalised first.
5. **`app_events.shopify_shop_gid` is part of the table's UNIQUE index**, so the dedupe key depends on which writer fallback fired. Needs a backfill; recorded, not fixed.

---

### Task 1: F78 — the Events filter excludes exactly the paying shops

**Files:** Modify `backend/internal/infrastructure/persistence/app_event_repository.go` (~:96-109) and the false comment at `handler/event_handler.go:53-54`; test `.../app_event_filter_test.go` (create).

- [ ] **Step 1: Failing test** on the built SQL: given both `ShopGIDs` and `StoreDomain`, the WHERE must contain **both** the `IN (...)` and the `ILIKE` term, joined by `OR`.
- [ ] **Step 2: Run** → FAIL, the `else if` emits only the `IN`.
- [ ] **Step 3: Make the two an `OR`**, not an `else if`. The writer prefers the **domain** when the shop has a subscription; the handler resolves GIDs **only** for shops with a subscription — so the two conditions are exactly complementary and the `else if` excluded the paying shops.
- [ ] **Step 4: Correct the comment** at `event_handler.go` claiming the column "stores GIDs, not domains" — it stores domain, name, or GID, in that preference order.
- [ ] **Step 5: Run + package.** **Step 6: Mutation-verify** (restore the `else if`). **Step 7: Commit.**

---

### Task 2: F83 — a single-GID lookup served by row order

**Files:** Modify `revenue_api/.../subscription_status_repository.go` (`GetByShopifyGID`), its port, and `subscription_status_service.go` (`GetByShopifyGID`); test `.../status_gid_scope_test.go` (create).

- [ ] **Step 1: Failing test:** with the GID held by two apps and the caller owning only the second, the owned row is returned — not whichever `QueryRow` happened to get.
- [ ] **Step 2: Run** → FAIL.
- [ ] **Step 3: Scope the query by the caller's apps** and order deterministically, mirroring the batch sibling which already resolves `getUserApps` and filters. The service resolves apps **before** the lookup instead of checking access against an arbitrary row.
- [ ] **Step 4: Run + package.** **Step 5: Mutation-verify.** **Step 6: Commit.**

---

### Task 3: F73 — `FindByOrgID` resolves an arbitrary partner account

**Files:** Modify `backend/internal/infrastructure/persistence/partner_account_repository.go:64`; test `.../partner_account_sql_test.go` (create).

- [ ] **Step 1: Failing SQL-text test:** the query must carry `ORDER BY` and `LIMIT 1`. A DB-level test is impossible here, and this mirrors the existing SQL-text guards.
- [ ] **Step 2: Run** → FAIL.
- [ ] **Step 3: Add `ORDER BY created_at ASC, id ASC LIMIT 1`** — oldest first, `id` to break ties, so the answer is stable across calls. Every tenant check now depends on this resolution, so *stable* matters more than *which*.
- [ ] **Step 4: Run + package.** **Step 5: Mutation-verify.** **Step 6: Commit.**

---

### Task 4: F86 — the tracker says the opposite of the code

**Files:** Modify `future.md:9`.

- [ ] **Step 1: Confirm** `partnerAPIVersion = "2026-04"` (`shopify_partner_client.go:111`), while `future.md` says "currently `2025-07` … Not urgent — 2025-07 works today".
- [ ] **Step 2: Correct the entry** to record that the bump already happened, that 2025-07 now returns `Invalid API version` with a 404, and what remains (a periodic review before the next end-of-support).
- [ ] **Step 3: Commit.**

---

## Self-Review

**1. Spec coverage.** F78→1, F83→2, F73→3, F86→4.

**2. Step scan.** Tasks 1–3 each name the file, the assertion, and the mutation. Task 4 is documentation and has no test.

**3. Type consistency.** `ShopGIDs`, `StoreDomain`, `GetByShopifyGID`, `getUserApps`, `FindByOrgID` verified against source.

**4. Review Focus.** Three pinned; #4 and #5 recorded because both need the writer normalised and a backfill, which needs a migration.

**5. Proportion.** Four tasks, ~70 lines, for four findings.
