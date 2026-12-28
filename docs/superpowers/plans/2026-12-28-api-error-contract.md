# API Error Contract Conformance — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the HTTP API return the error codes its own published documentation
promises, from one helper instead of three copies, and fix the route paths the docs
advertise wrongly.

**Architecture:** One shared error writer in `pkg/`, emitting the documented
SCREAMING_SNAKE code vocabulary. The three byte-identical `writeError` /
`writeJSONErrorResponse` / `writeJSONError` helpers collapse into it. A guard pins the
emitted vocabulary against the documented one so the two cannot drift apart again.

**Tech Stack:** Go, chi, stdlib `testing`.

**Status:** complete, 2026-12-28. Task 1: `47045d3`, `834d24d`, `ab85e80`. Task 2:
`7e29f1e`. Task 3 (this record — ADR-083, the changelog entry, and this plan's own
checkboxes): logged in `IMPLEMENTATION_LOG.md` under the same date.

**Spec:** `docs/api/errors.mdx` and `docs/api/` — **the product already published this
contract**; there is no new design here, only conformance. That file is the authority
this plan argues from, and any disagreement resolves in its favour unless the
disagreement is itself a documentation bug, which must then be fixed there and said so.

## Why this is conformance, not a redesign

`docs/api/errors.mdx:9-16` states every error is
`{"error": {"code": "ERROR_CODE", "message": "..."}}`. The reference pages use
`NOT_FOUND` (×6), `UNAUTHORIZED` (×4), `RATE_LIMITED` (×2), `BAD_REQUEST` (×2),
`FORBIDDEN`, `INTERNAL_ERROR`.

Every HTTP error handler instead emits `"code": http.StatusText(status)` — `"Not Found"`,
`"Unauthorized"`. A consumer who implemented the published docs is already broken, so
emitting the documented values fixes them rather than breaking them. This is the one
circumstance in which changing a public response field is not a breaking change, and the
reason is worth stating in the ADR.

## Global Constraints

- **stdlib assertions only — no testify.** 202 of 208 test files in this repo use stdlib.
- **No attribution or session trailers in commits, under any label.**
- `go build ./... && go vet ./... && go test ./... -count=1` green from `backend/`,
  always with `-count=1` (a cached PASS has fooled agents in this repo, and one guard
  reads a file the cache does not track).
- Domain layer has zero external dependencies.
- A guard must **discover** its subject rather than list it, and `t.Fatalf` when the
  subject is absent rather than passing quietly.
- Mutation testing on every behavioural change, each mutation still compiling, each with
  a negative control that stays green.
- **Do not change HTTP status codes.** This plan changes the `code` string and nothing
  else about the response. A status change is a real breaking change and is out of scope.
- **Ignore IDE/LSP diagnostics** — `cmd/server` emits phantom compiler errors.

## Review Focus

- An error path that bypasses the shared helper and keeps the old shape — the reason the
  guard must discover handlers rather than list them.
- GraphQL errors: `errors.mdx:18-29` documents a `code` field on GraphQL errors too. If
  the resolvers do not emit one, that is a gap this plan must either close or record.
- A documented code with no emitter, and an emitted code that is not documented — drift
  in both directions, which only a two-way check catches.
- The 401 path in middleware runs before most handlers; its error shape is the one an
  unauthenticated consumer sees first and is easiest to leave behind.
- Status-to-code mapping collapsing distinct conditions: two different 404s that a client
  must act on differently cannot both be `NOT_FOUND` forever, so the helper must allow an
  explicit code without forcing one.

---

### Task 1: Fix the route paths the docs advertise

**Files:** Modify `backend/internal/revenue_api/interfaces/http/handler/api_key_handler.go`.
Test: extend an existing router test, or add one next to it.

- [x] **Step 1: Find every doc comment that states a route**, across both HTTP trees, and
      compare each against where the route is actually mounted. Start from
      `api_key_handler.go:45,104,157`, which say `/api/v1/api-keys` while
      `revenue_api/.../router.go:56` mounts them under `/v1`. Report the full list before
      changing anything — there may be more than these three.
- [x] **Step 2: Write the failing guard** — every `// <METHOD> /path` doc comment in the
      handler packages names a path the router actually serves. Discover the comments and
      the routes; do not hardcode either list. `t.Fatalf` if it finds no comments to check.
- [x] **Step 3: Run it and watch it name the three known-wrong comments.**
- [x] **Step 4: Fix the comments** (not the routes — the routes are what consumers use).
- [x] **Step 5: Verify, mutate, commit.** Mutation: reintroduce one wrong path → the guard
      names it.

### Task 2: One error writer, emitting the documented vocabulary

**Files:** Create `backend/pkg/apierror/` + test. Modify
`backend/internal/interfaces/http/middleware/auth.go:184`,
`backend/internal/interfaces/http/handler/revenue_handler.go:232`,
`backend/internal/revenue_api/interfaces/http/handler/api_key_handler.go:198`, and every
call site of the three.

**Interfaces:** Produces `apierror.Write(w http.ResponseWriter, status int, code, message string)`
and `apierror.WriteStatus(w http.ResponseWriter, status int, message string)` — the latter
deriving the documented code from the status. Exact names are the implementer's to choose;
what matters is that one path allows an explicit code and one derives it.

- [x] **Step 1: Derive the documented vocabulary from `docs/api/`** — not from this plan's
      summary of it. Parse or grep the published codes; state the set you found.
- [x] **Step 2: Write the failing tests** — a response body for each documented code; the
      status→code mapping; and that an explicit code survives rather than being overwritten
      by the derived one.
- [x] **Step 3: Implement the package**, then replace all three helpers and their call
      sites with it. Delete the old helpers; do not leave a second way to write an error.
- [x] **Step 4: Write the two-way drift guard.** Every code the Go code can emit is
      documented, AND every documented code has an emitter — or is explicitly listed as
      not-yet-emitted with a reason. Discover both sides; `t.Fatalf` on an empty set either
      way.
- [x] **Step 5: GraphQL.** `errors.mdx:18-29` documents a `code` on GraphQL errors. Check
      whether the resolvers emit one. Close the gap if it is small; if it is not, record it
      in `future.md` with what a consumer currently receives instead.
- [x] **Step 6: Verify, mutate, commit.** Mutations: (a) revert one call site to the old
      `http.StatusText` shape → the drift guard names it; (b) add a code to the Go side
      that is not in the docs → the guard names it; (c) remove a documented code's emitter
      → the other direction fires. Negative control: the status→code tests stay green.

### Task 3: Record it

**Files:** `DECISIONS.md` (check the last ADR number first — do not reuse one, that has
already happened once in this repo), `docs/api/changelog.mdx`, `IMPLEMENTATION_LOG.md`,
`TEST_PLAN.md`, `verification.md`, `prompts.md`.

- [x] **Step 1: ADR** — why emitting the documented codes is a fix and not a breaking
      change (the published contract already said these values); what the vocabulary is;
      and the rule for adding a code, which is docs-first.
- [x] **Step 2: Changelog entry** in the published docs, stating plainly that the `code`
      field previously returned the HTTP status text and now returns the documented
      constant. A consumer who worked around the old behaviour needs to know.
- [x] **Step 3: Commit.**
