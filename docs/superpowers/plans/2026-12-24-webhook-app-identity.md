# Webhook app identity (F74) — Implementation Plan

**Goal:** Let a Shopify webhook delivery identify and authenticate the app it concerns, so the
five ingress endpoints stop being unauthenticated and the two inert handlers can be woken
safely.

**Spec:** `docs/DERIVATION_FINDINGS.md` rows F74, F147 · `docs/derivations/shopify-webhook-ingress.md`

**Status:** approved and building, 2026-12-24.

> **Simplified after confirming the webhooks were never registered.** The user has never set
> a webhook URL in the Shopify Partner Dashboard, so **no delivery has ever reached these
> endpoints**. That removes the only reason the plan kept the five legacy unauthenticated
> routes alive:
> - **The legacy routes are deleted**, not kept alongside. They have zero users, and keeping
>   them would have left F147 half-open — the spec's claim would still have been false for them.
> - **`warn` mode is dropped.** It existed to be lenient with legacy traffic. There is none.
>   Two modes: `off` (default) and `on`.
> - **F147 now closes completely** rather than being narrowed.
>
> Cost: `mock-shopify-api`'s webhook tester posts to the old paths and needs the new URL
> format.

---

## The problem, in one line

A Shopify webhook names the **shop** and never the **app**. `X-Shopify-Webhook-Id` is a
per-delivery UUID; the generic handler reads `X-Shopify-API-Version`. Both webhook handlers
looked an app up by that field, matched nothing, and are inert (F80). `appGIDFromWebhook`
returns `""` to make the gap loud.

## Design: the URL carries both identity and credential

```
POST /webhooks/shopify/t/{token}/subscriptions
                          └─ SHA-256 → exactly one app
```

One opaque segment, stored hashed, exactly as `api_keys` does (migration 000012).

**Alternatives rejected:**

| Option | Why not |
|---|---|
| Shopify's app **client secret** | Gives authenticity but **not identity** — you must already know the app to choose the secret. We neither store nor collect it; it would need a new step in the connect flow. |
| A custom **header** | Keeps the secret out of request logs, but Partner Dashboard webhook config is a **URL field**. Not a channel we can rely on. |

**Consequence accepted:** the token is in the path, and `response_logger.go:38` logs
`r.URL.Path`. Redaction is therefore **mandatory**, not optional — Task 7.

## Global constraints

- `WEBHOOK_VERIFY_MODE` defaults to **`off`** (user's decision, 2026-12-24). Absent env =
  new routes return 404 = no new surface.
- Token hash is hex SHA-256, 64 chars, matching `VARCHAR(64)`.
- Nothing is back-filled. Minting a token **is** the per-app enable switch; there is no
  separate flag.
- Migrations run on boot (`main.go:98`). There is no separate migrate step.
- No new external dependencies.

| `WEBHOOK_VERIFY_MODE` | Routes | Unverified delivery |
|---|---|---|
| `off` *(default)* | 404 | n/a — nothing to deliver to |
| `on` | live, token-scoped only | **401**, no handler runs |

*(`warn` removed — see the status note. There is no legacy traffic to be lenient with.)*

## Scope split

**This PR: Tasks 1–5 and 7.** Identity, verification, config, redaction. No behaviour change
at the default.

**Separate PR: Task 6.** Wiring `appGIDFromWebhook` to the verified app is the only task with
blast radius — it wakes `ProcessAppUninstalled`, which **soft-deletes subscriptions and fires
churn alerts**, and which has never executed for a single delivery. It gets its own PR so one
app can be enabled and watched.

**Follow-up PR: mint endpoint + "copy this URL" UI.** Without it a token can only be minted
by hand, which is fine for a first app.

---

## Task 1 — Migration 000055

**Files:** `backend/migrations/000055_app_webhook_token.{up,down}.sql` *(written)*

- [x] `webhook_token_hash VARCHAR(64)`, nullable
- [x] **Partial** unique index `WHERE webhook_token_hash IS NOT NULL`
- [x] Column comment stating NULL = disabled
- [ ] **Step: SQL-text guard** — column nullable, index partial, nothing back-filled.
      Precedent: `migration_retry_safety_test.go`.
- [ ] **Step: commit**

**Why partial:** NULLs are distinct in a Postgres unique index anyway, but saying it
explicitly means the next reader does not have to recall that.

## Task 2 — `App.MintWebhookToken()`

**Files:** `internal/domain/entity/app.go`, `app_webhook_token_test.go` *(test written, failing)*

**Produces:** `MintWebhookToken() (plaintext string, err error)`, `HashWebhookToken(string) string`,
`App.WebhooksEnabled() bool`, field `App.WebhookTokenHash string`

- [x] **Step: failing tests** — five, covering: plaintext never stored; hash is 64 hex chars;
      200 mints are distinct and ≥32 chars; re-mint revokes the old token; `HashWebhookToken("")`
      returns `""` **not** the SHA-256 of the empty string; `WebhooksEnabled()` is false until minted
- [ ] **Step: implement** using `crypto/rand` + `crypto/sha256`
- [ ] **Step: mutation** — return a constant token; return the plaintext as the hash
- [ ] **Step: commit**

**The empty-token case is load-bearing:** if `HashWebhookToken("")` returned a real hash, a
request with no token would resolve to whichever app happened to hold it.

## Task 3 — `FindByWebhookTokenHash`

**Files:** `internal/domain/repository/app_repository.go`, `internal/infrastructure/persistence/app_repository.go`

- [ ] **Step: test** — a hash resolves one app; an unknown hash returns not-found, not nil-nil
- [ ] **Step: implement.** Partial-unique index means no `ORDER BY` is needed, but add
      `LIMIT 1` anyway — `TestEverySingleRowFinderIsDeterministic` discovers new single-row
      finders and will require it
- [ ] **Step: commit**

## Task 4 — `WEBHOOK_VERIFY_MODE`

**Files:** `internal/infrastructure/config/config.go`

**Produces:** `config.WebhookConfig{VerifyMode string}`, constants `off` / `warn` / `enforce`

- [ ] **Step: test** — **absent env → `off`**; unrecognised value → `off` **and an Error log**,
      never a permissive fallback
- [ ] **Step: implement** alongside the existing `os.Getenv` block (`config.go:198+`)
- [ ] **Step: mutation** — default to `warn`; accept an unknown value silently
- [ ] **Step: commit**

## Task 5 — Verification middleware

**Files:** `internal/interfaces/http/middleware/webhook_identity.go`, `router/router.go`

**Consumes:** Tasks 3 and 4. **Produces:** `middleware.AppFromWebhookContext(ctx) *entity.App`

- [ ] **Step: test** — in `enforce`: bad token → 401 **and the handler never runs** (assert on
      a spy, not on the status code alone); in `warn`: processed, with `unverified=true`
      logged; in `off`: route is 404
- [ ] **Step: implement.** Mount only when mode ≠ `off`, mirroring the conditional mounting
      in `router.go:138`
- [ ] **Step: mutation** — accept any token; let the handler run after a 401
- [ ] **Step: commit**

## Task 6 — *(separate PR)* wire `appGIDFromWebhook`

Replaces the `""` return with the verified app from context. **Wakes `ProcessAppInstalled`
and `ProcessAppUninstalled` for the first time.** Not in this PR.

## Task 7 — Logger redaction

**Files:** `internal/interfaces/http/middleware/response_logger.go`

- [ ] **Step: test** `TestWebhookTokenIsNotLogged` — drive a request through the real logger
      with a known token and assert it appears in **no** log field. Not a string check on the
      path alone: the whole record
- [ ] **Step: implement** — replace the token segment with `…` for paths under
      `/webhooks/shopify/t/`
- [ ] **Step: mutation** — remove the redaction; the test must name the leaked token
- [ ] **Step: commit**

---

## Review focus — what the tasks' own tests will not catch

1. **A token that leaks via an error message or a 404 body**, not the access log. Tested in
   Task 5 by asserting the response body never echoes the path.
2. **Two apps minting the same token** — the partial unique index makes it a DB error, not a
   silent overwrite. Task 3's test asserts the error surfaces rather than being swallowed.
3. **`warn` mode becoming permanent.** It processes unverified deliveries, so it is a
   security posture, not a debug flag. Task 4 logs at Error on every request in `warn`, not
   once at boot, so it cannot sit unnoticed.
4. **Timing-safe comparison.** The lookup is by hash in Postgres, so there is no in-process
   string compare to leak timing — but F12 records a non-constant-time comparison elsewhere,
   and this is the shape of it. Stated so a reviewer checks rather than assumes.
5. **The two legacy paths.** `off` keeps them, and they remain unauthenticated. This plan
   does **not** close F147 for them — it adds a verified path alongside. Deleting the legacy
   routes is a separate decision.

## Verification checklist

- [ ] `go build ./...`, `go vet ./internal/...`, `gofmt -l internal/`
- [ ] `golangci-lint run --no-config --default=none --enable=unused ./...`
- [ ] `go test -count=1 ./internal/...`
- [ ] Every behavioural change mutation-proved, failing for its stated reason
- [ ] `DATABASE_SCHEMA.md` migration row, `TEST_PLAN.md` rows, `IMPLEMENTATION_LOG.md`,
      `DECISIONS.md` ADR, `docs/derivations/shopify-webhook-ingress.md` steps ④/⑬/⑭,
      `docs/api/openapi.yaml`, `verification.md`
- [ ] **Confirm with user before Task 6** — it is the one with blast radius
