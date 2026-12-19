# Subscription Identity Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A store keeps one `subscriptions` row with one stable `id` across every ledger rebuild, so its `subscription_events` survive (finding F3).

**Architecture:** Move the database's notion of subscription identity from `(app_id, shopify_gid)` — unstable, because Shopify mints a new `AppSubscription` GID on every plan change — to `(app_id, myshopify_domain)`, which is the identity the rebuild already computes when it groups transactions by domain. `ReplaceForApp` stops deleting everything and instead upserts the incoming set then deletes only the domains not in it.

**Tech Stack:** Go 1.25, pgx/pgxpool, golang-migrate, Postgres.

**Spec:** `docs/superpowers/specs/2026-12-20-subscription-identity-design.md`

## Global Constraints

- Migrations are golang-migrate pairs: `backend/migrations/000049_<name>.{up,down}.sql`. Next free number is **000049** (000048 is the last).
- The rebuild must stay **deterministic** (same input → same output) and **idempotent** (CLAUDE.md §8), and must stay **one transaction** per app.
- The domain layer has **zero external dependencies** (CLAUDE.md §3). The transaction stays in `internal/infrastructure/persistence`, never in `internal/domain/service`.
- `id` and `created_at` must **not** appear in the upsert's `DO UPDATE SET` list. A surviving row keeps both.
- No dedupe step in the migration: the database is empty. Say so in the migration comment, because it is only safe for that reason.
- `go test ./...` must pass before every commit (`cd backend`). `gofmt -l .` must be empty.
- Commit messages: `feat:`/`fix:`/`refactor:`/`test:`/`docs:`. **No `Co-Authored-By` lines.**

## Review Focus

- **Empty incoming set.** `myshopify_domain <> ALL('{}')` is `TRUE`, so a rebuild that produces zero subscriptions deletes every row for the app. That matches today's unconditional delete, but it must be deliberate and tested — an app whose transactions are all non-recurring legitimately produces zero. *Test in Task 1.*
- **A store whose GID changes but whose domain does not.** The whole point: the row and its `id` must survive, and `shopify_gid` must be updated to the new value. *Test in Task 1.*
- **A store that genuinely disappears.** Its row must still be removed, or the rebuild stops being a rebuild. *Test in Task 1.*
- **Two stores in one rebuild, one surviving and one new.** The leftover delete must not take the new one with it. *Test in Task 1.*
- **Equal transaction dates.** With an unstable sort, two recurring transactions sharing a `TransactionDate` can yield a different "latest" between runs, which now decides the row's `shopify_gid`, `base_price_cents` and charge dates. *Test in Task 2.*

---

### Task 1: Re-key subscription identity on the domain

**Files:**
- Create: `backend/migrations/000049_subscription_identity_per_domain.up.sql`
- Create: `backend/migrations/000049_subscription_identity_per_domain.down.sql`
- Modify: `backend/internal/infrastructure/persistence/subscription_repository.go` (`subscriptionUpsertSQL` conflict target + SET list; `ReplaceForApp` body and doc comment)
- Modify: `backend/internal/domain/repository/subscription_repository.go:67-72` (the `ReplaceForApp` interface comment says "delete all, then insert each" and becomes false)
- Test: `backend/internal/infrastructure/persistence/upsert_scoping_test.go` (extend — it already guards the conflict-target shape in this package)

**Interfaces:**
- Consumes: nothing from earlier tasks.
- Produces: `ReplaceForApp(ctx context.Context, appID uuid.UUID, subscriptions []*entity.Subscription) error` — signature unchanged, semantics changed from replace-by-delete to upsert-plus-prune.

- [ ] **Step 1: Write the failing tests**

This package has no database harness, so the tests assert the SQL *shape* — the same approach `TestUpsertsAreScopedByAppID` already takes in this file, and the reason that guard exists. Add to `upsert_scoping_test.go`:

```go
func TestSubscriptionUpsertIsKeyedOnDomain(t *testing.T) {
	// Identity is the domain, because Shopify mints a new AppSubscription GID on
	// every plan change (shopify_partner_client.go:761) and the rebuild groups
	// transactions by domain (ledger_service.go:153).
	if !strings.Contains(subscriptionUpsertSQL, "ON CONFLICT (app_id, myshopify_domain)") {
		t.Error("conflict target is not (app_id, myshopify_domain)")
	}
	// The GID is now a mutable attribute, not the key.
	if !strings.Contains(subscriptionUpsertSQL, "shopify_gid = EXCLUDED.shopify_gid") {
		t.Error("shopify_gid is not updated on conflict; a plan change would leave it stale")
	}
	// A surviving row must keep its primary key and its ingestion date, or its
	// subscription_events detach and StartDate() moves.
	for _, forbidden := range []string{"id = EXCLUDED.id", "created_at = EXCLUDED.created_at"} {
		if strings.Contains(subscriptionUpsertSQL, forbidden) {
			t.Errorf("%q in the SET list destroys row identity", forbidden)
		}
	}
}

func TestReplaceForAppPrunesRatherThanDeletesAll(t *testing.T) {
	src := readSource(t, "subscription_repository.go")
	// The unconditional delete is what cascaded subscription_events away.
	if strings.Contains(src, "DELETE FROM subscriptions WHERE app_id = $1`") {
		t.Error("ReplaceForApp still deletes every row for the app")
	}
	if !strings.Contains(src, "myshopify_domain <> ALL($2::text[])") {
		t.Error("leftover prune is not scoped to domains outside the incoming set")
	}
}
```

Add a `readSource(t *testing.T, name string) string` helper to the same file if one does not already exist; the existing test reads the package directory with `os.ReadDir`, so reuse that style.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `cd backend && go test ./internal/infrastructure/persistence/ -run "TestSubscriptionUpsertIsKeyedOnDomain|TestReplaceForAppPrunes" -v`
Expected: FAIL — the conflict target is still `(app_id, shopify_gid)` and the unconditional delete is still present.

- [ ] **Step 3: Write migration 000049**

Up: `ALTER TABLE subscriptions ADD CONSTRAINT subscriptions_app_id_domain_key UNIQUE (app_id, myshopify_domain);`
Down: drop that constraint.

The comment must record three things: why the domain is the identity (plan changes mint new GIDs), that `UNIQUE (app_id, shopify_gid)` from migration 000045 is **kept** (it still prevents one app holding the same GID twice), and that no dedupe pass is needed only because the database is empty.

- [ ] **Step 4: Change `subscriptionUpsertSQL` and `ReplaceForApp`**

In `subscriptionUpsertSQL`: conflict target → `(app_id, myshopify_domain)`; add `shopify_gid = EXCLUDED.shopify_gid` to the SET list. Leave every other assignment, and the 19-column insert list and `subscriptionUpsertArgs`, untouched.

In `ReplaceForApp`: upsert the incoming set first, then prune. Build the domain list as a `[]string` and pass it as one array parameter — `NOT IN` with N placeholders hits the 65535-parameter wire limit and bloats plan time:

```go
domains := make([]string, 0, len(subscriptions))
for _, s := range subscriptions {
    domains = append(domains, s.MyshopifyDomain)
}
if _, err := tx.Exec(ctx,
    `DELETE FROM subscriptions WHERE app_id = $1 AND myshopify_domain <> ALL($2::text[])`,
    appID, domains); err != nil {
    return fmt.Errorf("prune departed subscriptions: %w", err)
}
```

Rewrite the doc comment on `ReplaceForApp` and the interface comment at `internal/domain/repository/subscription_repository.go:67-72`. Both currently say "delete all, then insert each" and both become false; the next reader will trust them.

- [ ] **Step 5: Run the tests to verify they pass**

Run: `cd backend && go test ./internal/infrastructure/persistence/ -v`
Expected: PASS, including the pre-existing `TestUpsertsAreScopedByAppID`.

- [ ] **Step 6: Run the whole suite**

Run: `cd backend && go build ./... && gofmt -l . && go test ./...`
Expected: build clean, gofmt silent, all packages ok.

- [ ] **Step 7: Commit**

```bash
git add backend/migrations/000049_* backend/internal/infrastructure/persistence/subscription_repository.go backend/internal/infrastructure/persistence/upsert_scoping_test.go backend/internal/domain/repository/subscription_repository.go
git commit -m "fix(ledger): key subscription identity on the domain, not the Shopify GID"
```

---

### Task 2: Make the rebuild's transaction ordering deterministic

**Files:**
- Modify: `backend/internal/domain/service/ledger_service.go:182-184, 200-205`
- Test: `backend/internal/domain/service/ledger_atomicity_test.go` (extend — it already owns the rebuild's behavioural tests)

**Interfaces:**
- Consumes: Task 1's `ReplaceForApp` semantics (a store's row now survives, so which transaction is "latest" decides the value written to a surviving row).
- Produces: nothing new.

- [ ] **Step 1: Write the failing test**

```go
func TestRebuild_IsDeterministicWhenTransactionDatesTie(t *testing.T) {
	// sort.Slice is not stable, so recurring transactions sharing a
	// TransactionDate can yield a different "latest" between runs over
	// identical input — violating CLAUDE.md §8, and now deciding which
	// shopify_gid, base price and charge dates land on a SURVIVING row.
	// Four tied transactions, one domain, distinct GIDs and prices: two
	// elements may not reorder under an unstable sort, four will.
	var first *entity.Subscription
	for run := 0; run < 25; run++ {
		subRepo := &replaceFailingSubRepo{}
		_, err := NewLedgerService(&mockTxRepoForLedger{transactions: tied}, subRepo).
			RebuildFromTransactions(context.Background(), appID, now)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		got := subRepo.subscriptions[0]
		if first == nil {
			first = got
			continue
		}
		if got.ShopifyGID != first.ShopifyGID || got.BasePriceCents != first.BasePriceCents {
			t.Fatalf("run %d chose a different transaction: gid %s/%s price %d/%d",
				run, got.ShopifyGID, first.ShopifyGID, got.BasePriceCents, first.BasePriceCents)
		}
	}
}
```

`tied` is four `*entity.Transaction` with the same `MyshopifyDomain`, the same `TransactionDate`, `ChargeTypeRecurring`, and distinct `SubscriptionGID`/`NetAmountCents`. `replaceFailingSubRepo` already records the set it was handed (`ledger_atomicity_test.go`).

- [ ] **Step 2: Run the test to verify it fails**

Run: `cd backend && go test ./internal/domain/service/ -run TestRebuild_IsDeterministic -v`
Expected: FAIL on at least one run, or flaky across runs. If it passes immediately, add `-count=20`; record in the commit message what it took to make it fail, and if it cannot be made to fail, say so and keep the change as a correctness hardening rather than a bug fix.

- [ ] **Step 3: Replace both sorts with `sort.SliceStable` and an explicit tiebreak**

Tiebreak on `ShopifyGID` after `TransactionDate`, so the order is total and does not depend on the input slice's order.

- [ ] **Step 4: Run the test to verify it passes**

Run: `cd backend && go test ./internal/domain/service/ -run TestRebuild -count=20 -v`
Expected: PASS on every run.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/domain/service/ledger_service.go backend/internal/domain/service/ledger_atomicity_test.go
git commit -m "fix(ledger): make transaction ordering total so the rebuild is deterministic"
```

---

### Task 3: Documentation

**Files:**
- Modify: `DECISIONS.md` (append ADR-054; ADR-053 is the last)
- Modify: `DATABASE_SCHEMA.md` (the `subscriptions` column table and the DDL block; add the migration row)
- Modify: `docs/ER_current.puml` (three stale facts, below)
- Modify: `docs/DERIVATION_FINDINGS.md` (F3 status), `IMPLEMENTATION_LOG.md`, `TEST_PLAN.md`, `verification.md`, `prompts.md`

**Interfaces:**
- Consumes: the commit hashes from Tasks 1 and 2.
- Produces: nothing.

- [ ] **Step 1: Fix `docs/ER_current.puml`**

Three facts are wrong, two of them predating this work:
- `subscriptions:81` — `shopify_gid` is marked `<<UNIQUE>>`; it has been unique **per app** since migration 000045, and is no longer the identity at all.
- `transactions:48` — `shopify_gid` is marked `<<UNIQUE>>`; unique per app since migration 000048.
- `subscriptions` is missing `activated_at : TIMESTAMPTZ`, added by migration 000043.

Mark the new identity on `subscriptions` as `<<UNIQUE: app_id + myshopify_domain>>`.

- [ ] **Step 2: Write ADR-054**

Title it as the decision, not the task: subscription identity is the shop domain, not the Shopify subscription GID. It must record **why the obvious key was rejected** — `Transaction.SubscriptionGID` is `node.ChargeID`, the `AppSubscription` GID, and Shopify mints a new one per plan change, so keying on it would delete a live store's row on every upgrade. Note that this was caught in review of the first proposal, before any code was written. Consequences: stable `id` fixes the dead push deep links (`frontend-flutter/lib/services/push_deep_link.dart:11`) and the dangling `api_usage_status.subscription_id` (`read_model_builder.go:196`); `created_at` now survives a rebuild, so migration 000043's "reset on every rebuild" caveat no longer holds for surviving rows; the migration is only dedupe-free because the database is empty.

- [ ] **Step 3: Update the finding register and the logs**

`docs/DERIVATION_FINDINGS.md`: F3 → fixed, with the commit. Add a finding for the unaddressed `deleted_at = EXCLUDED.deleted_at` behaviour (a rebuild resurrects a store that `ProcessAppUninstalled` soft-deleted) and one for `inferChargeType`'s `default: return RECURRING` (`shopify_partner_client.go:783`), which silently classifies any unrecognised Partner API `__typename` as recurring revenue and so feeds MRR.

`TEST_PLAN.md`: a section for the five Review Focus cases. `verification.md`: what was checked and, explicitly, that **none of it ran against a database** — there is no host. `IMPLEMENTATION_LOG.md` and `prompts.md`: per the pre-commit checklist.

- [ ] **Step 4: Commit**

```bash
git add -A
git commit -m "docs: subscription identity is the shop domain (ADR-054, F3)"
```
