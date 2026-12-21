# Demo mode as a seeded app — design

**Status:** agreed with the user in conversation, 2026-12-21. The design is theirs; the
scoping below corrects an earlier estimate of mine.

## Intent

Demo mode exists so a Shopify app developer evaluating LedgerSpear can see the product with
data in it. (The customer is the *developer*; the "stores" are their merchants.)

Today it works by **fabricating numbers**. Four findings record the consequences: the backend
invents MRR for a real app with no snapshot rows and serves it with HTTP 200 and no provenance
(F14); analytics substitutes hash-seeded figures per app and folds them into org totals (F15);
the AI chat answers questions about the user's own revenue from hardcoded strings with no demo
gate at all (F17); and the API Keys page mints `lg_live_` keys locally that do not exist (F18).
Three of those reach a paying customer.

The user's proposal removes the need for fabrication rather than labelling it: **demo mode
becomes a real app in the developer's account, seeded with real rows.** Every number on screen
is then a genuine query against genuine data.

## Goals

- No fabricated value is ever rendered. Demo data is real rows, queried normally.
- The settings toggle keeps its current shape: on → the demo app appears in the app switcher;
  off → it disappears.
- Seeded dates are relative to the moment of seeding, so risk states and trends stay plausible
  however long after launch the toggle is flipped.
- A developer can never mistake demo data for their own.

## Non-goals

- Per-customer demo content. One fixture, copied per account.
- A shared demo app row. Apps belong to a partner account and three defects fixed this week
  were rows reachable from the wrong account; a deliberate hole in that model costs more than
  it saves.
- Syncing the demo app against the Partner API.
- Deciding the Fee Guard's expected-rate source (the other open product question), though the
  fixture must not make that question harder to answer.

## Anti-goals

- Demo revenue appearing in a real total. That is a new version of the bug being removed.
- A demo app consuming the single app slot a FREE or STARTER plan allows, which would stop a
  developer connecting their real app.

## Constraints

- `apps` belongs to `partner_accounts`; `UNIQUE (partner_account_id, partner_app_id)`.
- `Organization.MaxApps()` returns **1** for FREE and STARTER, **0** (unlimited) for PRO.
- Go DDD layering (CLAUDE.md §3); migrations are golang-migrate pairs.
- `frontend-flutter/` is the live app. `frontend/app/` is not deployed and is out of scope.

## What is actually there today — measured, not assumed

| | |
|---|---|
| Providers carrying a `_demoMode` flag and a branch | **33** |
| `mock_*.dart` files | **14** |
| Lines of client-side mock data | **1,849** |
| Server-side demo support | **none** — the toggle is client-only and not persisted |

This is the correction. Demo mode is not four backend sites; it is a 1,849-line client-side
mock layer plus four backend fabrication sites. An earlier estimate of "about a day" was made
before measuring and is wrong. The honest shape is **two stages**, each independently
shippable:

- **Stage A (backend, ~1–2 days):** the flag, the fixture, the seeder, the toggle endpoint,
  the exclusions, and deletion of the two backend fabrication sites.
- **Stage B (frontend, ~1–2 days):** the banner, removal of the demo branch from 33 providers,
  deletion of 14 mock files, and the two client fabrication sites.

**This plan covers Stage A only**, because Stage B's size deserves its own review rather than
being folded in.

**Correction, 2026-12-21, after a plan review:** an earlier version of this paragraph said that
after Stage A "the product is already honest". **That is false**, and it was the justification
for deferring Stage B, so it mattered. F17 and F18 are client-side and untouched by Stage A: the
AI chat still answers questions about the developer's own revenue from hardcoded strings with no
demo gate, and the API Keys page still mints `lg_live_` keys that do not exist. Both reach a
paying customer.

Worse, Stage A *without* Stage B regresses one thing: Stage B carries the banner, so between the
stages a demo app is an unlabelled real app in the switcher full of plausible rows — directly
against goal 4. **Stage A therefore ships a minimum server-sourced marker (`is_demo` in the apps
response and a `[DEMO]` name prefix) and must not be released to users without Stage B.**

## Approaches

**1. Label the fabrication.** Add a `provenance` field and a "sample data" badge. Cheapest,
and rejected: it keeps 1,849 lines of mock data and every future screen has to remember the
badge.

**2. Delete demo mode entirely, show empty states.** Honest and simplest, and what was
originally recommended. Rejected by the user for a good reason: an empty product does not
demonstrate anything to an evaluator.

**3. A seeded demo app, revealed by the existing toggle.** *(Chosen.)* Keeps the UI concept the
user already has, removes fabrication at the root, and leaves the client simpler than it found
it — 33 providers lose a branch each.

**4. Seed once at signup.** Rejected: relative dates go stale. Seeded in December, by June the
"28 days past due" store is seven months past due and no trend line reaches the present. The
toggle re-seeds instead.

## The design

1. `apps.is_demo BOOLEAN NOT NULL DEFAULT FALSE`.
2. A fixture of ~8 stores covering every risk state, both charge types, and one refund, with
   **all dates expressed as offsets from the seeding moment**.
3. `SeedDemoApp(ctx, partnerAccountID)` — deletes any existing demo app for that account and
   writes a fresh one: app, subscriptions, transactions, snapshots.
4. `DELETE /api/v1/demo` removes it; `POST /api/v1/demo` re-seeds. Enable means delete-then-seed,
   so the data is always fresh and the operation is idempotent.
5. Demo apps are excluded from `MaxApps()` counting and from every cross-app aggregate.
6. The API reports which app is the demo app so the client can mark it.

## What is left to the builder

Fixture content beyond the required coverage, error wrapping, and whether the seeder writes
snapshots directly or calls the existing rebuild — both defensible; the plan names the tests
either must satisfy.
