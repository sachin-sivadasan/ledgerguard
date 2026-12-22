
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
