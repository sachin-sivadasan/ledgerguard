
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
