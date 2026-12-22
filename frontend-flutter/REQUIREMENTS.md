
## Stage B1 — the ungated fabrication is gone (2026-12-22)

Two surfaces showed every user invented data, with **no demo-mode gate on either**. They were
filed under "Stage B" and did not belong there: the demo-mode work only affects people who
turn demo mode on, while these reached everybody.

**The AI chat (F17).** `InsightsProvider.sendMessage` answered keyword matches with hardcoded
claims about the reader's own account, after an 800ms delay that made it look like thinking —
*"Your current MRR is trending upward at approximately $5,800"*, *"You have 12 subscriptions
at risk: 8 with one missed cycle, 4 with two"*. Deleted. The chat input now says the feature
is not available yet and points at the insights above it, which are derived from real synced
data.

A real backend exists — `POST /api/v1/chat` streams tool calls over SSE with six registered
modules behind an internal GraphQL schema — and nothing in this app has ever called it.
Connecting it is its own piece of work; the decision here was that a disabled box which
explains itself is honest, and a confident wrong number is not.

**The API Keys page (F18).** Wired to the real CRUD at `/api/v1/api-keys`, which existed and
was tested the whole time. Three things the page rendered that were never real:

- a **permissions picker** (read/write/sync) — the API has no per-key permissions, so the
  choice implied a scoping that did not exist;
- a **REVOKED badge** — the API returns active keys only; revoking deletes the key;
- a **copy button** that minted a fresh `lg_live_...` string on every press. The real secret
  is returned **once**, by create, and cannot be retrieved again. The UI now shows it once,
  in a dialog that says so.

`403` is surfaced as *"Only the account owner can manage API keys"* rather than a generic
failure, because that is a real and likely answer.

**Guard.** `test/no_ungated_fabrication_test.dart` scans `lib/` for the exact literals that
shipped and for client-side `lg_live_` construction. A source scan, deliberately: the defect
is "a literal that looks like a user's own data exists in the app", which is a property of the
text, and a paste is how both of these arrived.

## Stage B2 — the toggle is server-backed and the banner exists (2026-12-22)

This is what makes Stage A releasable. Until now the demo app could be seeded but nothing in
the client could create one, and nothing labelled it.

**The toggle calls the server.** Settings now calls `POST`/`DELETE /api/v1/demo` through
`DemoService` and reloads the app list. `AppsProvider.demoMode` is **derived from that list**
(`apps.any((a) => a.isDemo)`) rather than held locally — it used to be a `SharedPreferences`
bool, so "am I in demo mode" was a client opinion that could disagree with the server, and the
sample data existed only on that device. The legacy `demo_mode` key is removed on startup so a
future reader does not find a key that looks authoritative and is not.

**The banner.** `LgPage` renders `LgDemoBanner` whenever the app being *viewed* is the seeded
sample — above the title, on every screen, so a new report cannot forget it. It says the
numbers are *"example data, not your revenue"* and where to turn it off.

It keys on the server's `is_demo`, not on the `[DEMO] ` name prefix, because a developer can
rename the app. And it keys on the **selected** app, not on "the account owns a demo app
somewhere": banner-over-real-revenue is how a warning gets ignored.

**Connecting and disconnecting Shopify no longer flip demo mode.** Connecting had nothing to
switch off — the demo app is just an app. More importantly, *disconnecting* used to flip every
provider **into** demo mode, so a developer who removed their token immediately saw fabricated
revenue presented as their own, with nothing saying so. Disconnected now means no data, and the
screens show their empty states.

**What this leaves for B3.** `DemoModeCoordinator` and the 32 remaining `setDemoMode` methods
are now unreachable — nothing calls them and every provider sits on its live path. B3 deletes
them along with the 14 mock files. Keeping them here makes this change reviewable; the point
of doing it in this order is that B3 becomes a pure dead-code deletion with no behaviour in it.

**Tests.** `test/widgets/lg_page_demo_banner_test.dart` pumps the **real** `LgPage`, because a
sibling test asserting the trigger condition in isolation stayed green when the condition was
swapped for the wrong one. That is the caller-tested / callee-tested / join-untested shape
review has caught repeatedly here, so the join has its own test and it is mutation-verified.

## Stage B3 — the client demo machinery is gone (2026-12-22)

**3,560 lines deleted, 302 added.** `DemoModeCoordinator`, the 32 `setDemoMode` methods, every
`_demoMode` branch and the whole `lib/mock_data/` directory. Demo data is a seeded app on the
server (ADR-055), so the client has nothing left to fake.

It was meant to be a pure deletion. It mostly was — but removing the branches made the
analyzer name everything that had only ever been reachable through them, and **four more live
fabrications fell out**, none of them gated, all rendered to every user:

- **F142** — the Risk screen's *"42% success rate"* on recovery playbooks. A statistic nobody
  measured. The same 42% appeared in the chat's fabricated answer (F17), so both came from one
  invented source. The playbook guidance is real advice and stays, in
  `lib/core/recovery_playbooks.dart`; the rate is gone.
- **F143** — the Earnings screen's green **CURRENT** badge on Shopify's 0% tier, shown to every
  developer regardless of their revenue, because `isCurrentTier: true` was hardcoded in a
  constant the provider fell back to. The field is genuinely server-provided; it now defaults
  false so the static schedule cannot claim a tier. The rates are Shopify's published facts and
  moved to `lib/core/revenue_share_tiers.dart`.
- **F144** — the subscription detail screen invented a **payment history and risk timeline for
  real stores**. The backend already has both, handler and service, tested — they are simply not
  registered in the router. The client now shows nothing, which is honest.
- **F145** — the pattern behind three of those: four complete vertical slices exist on the
  server and are called by nothing, and in three cases the client papered over the gap with
  fabricated data, so the omission was invisible from both ends.

**Method.** The transformation script was written to handle only the shapes enumerated up front
and to **refuse** anything else, which is why this was safe: it converted 21 of 32 providers and
printed the 11 it would not touch, each of which was read by hand. A second tier of shapes
appeared afterwards and the analyzer named every one. `flutter analyze` going from 41 issues to
zero is what drove the cleanup, not a regex.

**Guard.** `test/no_ungated_fabrication_test.dart` now also fails if `lib/mock_data/` returns,
if anything imports it, or if a provider grows a client-side demo flag again. Mutation-verified.

---

## Subscription detail — payment history and risk timeline (2026-12-22)

F144 is closed on both ends. The backend routes exist as of #135; the client now calls them.

**The three states the UI must tell apart.** The old code read `provider.getPaymentHistory(id)`
and rendered "No payment history" whenever the list was empty. With a real request behind it
that string becomes a claim about the data — and it would have been shown when the request was
still in flight, and when it had failed. So the provider exposes three things, not one:

| Accessor | Means |
|---|---|
| `isDetailLoading(id)` | request in flight → spinner |
| `detailError(id)` | request failed → `_DetailLoadError` with a Retry, never an empty state |
| `isDetailLoaded(id)` | a load has **succeeded**; only now does an empty list mean "no payments" |

The risk-timeline tab's empty state reads *"This subscription has remained safe"*, which is a
stronger claim still, and is gated the same way.

`SubscriptionService.fetchPaymentHistory` / `.fetchRiskTimeline` **throw** rather than returning
`[]` on failure, unlike the older `fetchSubscription` beside them — an empty list is a real
answer from both endpoints, so it cannot double as the failure signal.

**App-scoped cache.** Detail is keyed by subscription id and cleared on `setSelectedApp`, since
both endpoints are app-scoped and tenant-checked server-side; a surviving cache would show one
app's payment history under another.

**Currency.** `PaymentHistoryEntry` now carries the `currency` the server sends and only prints
`$` for USD. Rendering a EUR amount with a dollar sign is a wrong number, not a cosmetic issue.

**Tests.** `test/services/subscription_detail_parse_test.dart` (field names copied from the Go
json tags) and `test/providers/subscription_detail_state_test.dart`. Mutation-verified twice:
populating the caches on failure, and skipping the clear on app switch, each fail a test.
