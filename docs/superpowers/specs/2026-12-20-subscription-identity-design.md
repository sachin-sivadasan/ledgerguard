# Subscription identity — design

**Status:** approved by the user in conversation, 2026-12-20. Validated by an adversarial
review of the first proposal, which it rejected (see *Approaches*).

## Intent and the why

Every sync destroys `subscription_events` (finding **F3**). The ledger rebuild deletes an
app's subscriptions and re-creates them; `subscription_events.subscription_id` is
`REFERENCES subscriptions(id) ON DELETE CASCADE` (`migrations/000023:5`), so the lifecycle
history goes with them. Independently, `entity.NewSubscription` mints a fresh `uuid.New()`
per rebuild (`entity/subscription.go:57`), so even without the delete the events would point
at dead ids.

The history is the only record of *when* a subscription changed. Everything else in the
system is a snapshot of now, and churn analysis needs the former.

## Goals

- A store keeps one `subscriptions` row, with one stable `id`, across every rebuild.
- `subscription_events` attached to that row survive a rebuild.
- The rebuild stays **deterministic** and **idempotent** (CLAUDE.md §8) and stays one
  transaction (ADR from PR #121).

## Non-goals

- Preserving events for a store that genuinely disappears from the transaction history.
- Making `subscription_events` useful — it has one live reader today
  (`SubscriptionDetailService.GetRiskTimeline`). This fixes the destruction, not the
  feature.
- Soft-delete / win-back flows. `SoftDeleteByAppID`, `FindDeletedByAppID` and `RestoreByID`
  have no production callers and stay that way.
- The `deleted_at = EXCLUDED.deleted_at` behaviour, which lets a rebuild resurrect a row
  that `ProcessAppUninstalled` soft-deleted. Unchanged here; recorded as a separate finding.

## Anti-goals

- Any outcome where a rebuild can still delete a **live** store's row. That is F3 again
  under a different name, and it is what sank the first approach.
- A migration that needs a careful dedupe pass. There is no data (the host has been gone
  since 2026-09), so the index can be added clean. If data existed, this design would need
  a dedupe step and would cost materially more.

## Constraints

- Postgres, `pgx`. Migrations are `golang-migrate` pairs under `backend/migrations/`.
- Domain layer has zero external dependencies (CLAUDE.md §3); the transaction lives in the
  repository, not the service (established in PR #121).
- `subscriptions` already carries `UNIQUE (app_id, shopify_gid)` from migration 000045.

## Approaches

**1. Key on `(app_id, shopify_gid)`, upsert, then delete the leftovers.** *(Rejected.)*
Needs no migration, because migration 000045's unique constraint already exists and the
upsert's `DO UPDATE SET` list does not assign `id`. **But the key is not stable.**
`Transaction.SubscriptionGID` comes from `node.ChargeID`
(`shopify_partner_client.go:761-763`), which is the Shopify `AppSubscription` GID — and
Shopify mints a new one on every plan change. On an upgrade the rebuild inserts a second
row, the old GID becomes a leftover, it is deleted, and the cascade takes the events. It
fails for exactly the stores whose history matters most.

**2. Key on `(app_id, myshopify_domain)`.** *(Chosen.)* The rebuild already groups
transactions by domain (`ledger_service.go:153-159`), so the domain *is* the identity the
rebuild computes; the database key simply stops disagreeing with it. Survives plan changes
and GID flips. Costs one unique index.

**3. Drop the cascade.** Rejected: every reader joins `subscriptions`
(`subscription_event_repository.go:70,90,111`), so orphaned events survive but become
unreadable. Strictly worse than deleting them.

**4. Re-key `subscription_events` on `(app_id, stable_domain_key)`.** Robust against any
future re-keying of `subscriptions`, but costs a migration, a backfill, four query rewrites
and six writer rewrites, for a table with one reader. Reasonable later; not the first move.

## The design

1. **Migration 000049** adds `UNIQUE (app_id, myshopify_domain)` on `subscriptions`. No
   dedupe step: the database is empty. The down migration drops it.
2. **`subscriptionUpsertSQL`** changes its conflict target to `(app_id, myshopify_domain)`
   and adds `shopify_gid = EXCLUDED.shopify_gid` to the `DO UPDATE SET` list — the GID
   becomes a mutable attribute rather than the identity. `id` and `created_at` stay out of
   the SET list, so a surviving row keeps both. (Preserving `created_at` is a side benefit:
   migration 000043's comment records that it "is reset on every ledger rebuild… so it
   cannot be used as the subscription's actual start date". For surviving rows that stops
   being true.)
3. **`ReplaceForApp`** upserts the incoming set first, then deletes only the rows whose
   domain is not in it: `DELETE … WHERE app_id = $1 AND myshopify_domain <> ALL($2::text[])`.
   An empty incoming set deletes every row, which is what the current unconditional delete
   does.
4. **Determinism.** `sort.Slice` in the rebuild is not stable
   (`ledger_service.go:182-184, 200-205`), so two recurring transactions with equal dates
   can pick a different "last" between runs over identical input — which now decides which
   `shopify_gid` lands on the row. Use `sort.SliceStable` with an explicit tiebreak.

## What is left to the builder

Index naming, error wrapping, and whether the leftover delete runs before or after the
commit check — all follow existing patterns in the same file.
