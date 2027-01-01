> **WITHDRAWN 2027-01-01, before any code was written.** Second draft; replaced by
> `2027-01-01-outage-visible-to-the-customer.md`. Kept for the reasoning.
>
> A second adversarial review rejected Task 1 — the task this draft was rewritten
> *around*. Four findings, all verified in the code:
>
> 1. **Task 1 could not fix the screen it existed to fix.** `apps_screen.dart:44` is
>    `if (provider.apps.isEmpty)` as the FIRST statement in `build`, and it never reads
>    `provider.error` — which exists (`apps_provider.dart:67`) and even has a 503 branch
>    (`:148`). The screen renders "Connect Your First App" for 404, 503, timeout and
>    loading alike. And `GET /apps` (`router.go:313`) is one of the 8 routes this draft
>    deliberately LEFT gated on `AppHandler` — so Task 1 excluded the one route that
>    populates the list. The onboarding screen would have been unchanged in all three
>    causes. This draft's own Review Focus predicted this failure and then shipped it.
> 2. **Task 1 Step 3 would have panicked at boot or served tenant data
>    unauthenticated.** `router.go:307` calls `r.Use(cfg.AuthMW)` INSIDE the gated block.
>    Step 3 said the 51 register "whenever their own handler is non-nil", never
>    mentioning `AuthMW`. chi's `chain()` invokes middleware unconditionally, so a nil
>    `AuthMW` panics when the mux builds — and an implementer "fixing" that by skipping
>    the nil `Use` would expose 51 tenant-data routes with no auth.
> 3. **One of the three causes already behaves correctly.** `router.go:120-134` already
>    answers 503, with an explanatory body, for any `/api/v1/*` path when
>    `cfg.AuthMW == nil`. This draft's "in every case the client receives 404s" is false
>    for the no-Firebase cause.
> 4. **The nil-deref worry Task 1 was built on does not exist.** Every nested group
>    inside the block is already individually nil-checked (`:333`, `:340`, … `:528`).
>    The real counts are 8 `AppHandler` registrations out of 59, not 9 of 60.
>
> Also corrected: **F52's trigger is wrong in `OPEN_WORK.md` and in this draft.**
> `NewPostgresDB` (`postgres.go:21-37`) never pings and `pgxpool.NewWithConfig` does not
> dial, so `db = nil` is reachable only via an **unparseable DSN**. A Postgres that is
> merely DOWN leaves `db` non-nil and `/health` already returns the right 503.
> `docs/derivations/degradation-policy.md` ① said so on 2026-12-17; neither draft read it.
>
> And Task 4's premise was wrong in the cheap direction: `deploy_guard_test.go:30,36`
> already defines `composeFilePath` for `deploy/cohost/` plus a `loadComposeServices`
> helper and a discovering guard of the exact required shape. It is one new test
> function, not a new file.
>
> **The through-line:** both drafts argued in their own opening paragraph that the
> customer-visible symptom is what matters, and then built a server-side change that
> could not reach it.

---

# API Subtree Visibility Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Stop the `/apps` route subtree disappearing silently, and stop `/health`
lying about the database. Closes F53 and F52, narrows F55, and carries F45 as an
independent last task.

**Architecture:** The centre of this plan is one structural defect the original finding
(F53) described only a third of. `router.go:305` gates **60 route registrations** on
`cfg.AppHandler != nil && cfg.AuthMW != nil`, but only **9** of those 60 touch
`AppHandler` — the other 51 belong to ~34 unrelated handlers (Subscription, Revenue,
Metrics, Review, Fee, the whole reports layer) that happen to be nested under
`r.Route("/apps")`. So three independent conditions each delete the same 60 routes:
no `ENCRYPTION_MASTER_KEY` (F53), no database (ADR-068's accepted boot path), and no
Firebase (F88). In every case the client receives 404s and renders them as
"Connect Your First App" — an onboarding screen shown to an existing customer. No
amount of server-side logging changes what that customer sees, which is why the first
task is a router change and not a log line.

**Tech Stack:** Go (chi, pgx, zap), Docker Compose. stdlib `testing`.

**Spec:** `docs/OPEN_WORK.md` §1b (F52, F53, F55, F45) and each finding's row in
`docs/DERIVATION_FINDINGS.md`. The route-count and cause-count corrections above come
from the adversarial review of the withdrawn plan
(`2027-01-01-silent-boot-degradation.WITHDRAWN.md`), verified in the code.

## Global Constraints

- **stdlib assertions only in Go — no testify.**
- **No attribution or session trailers in commits, under any label.**
- `go build ./... && go vet ./... && go test ./... -count=1` green from `backend/`.
- **`/health` is unauthenticated and publicly reachable** (nginx `location /`). Nothing
  here may put a credential, a config value, an env-var name, a path or a hostname in
  its response body. Operator detail goes to the log.
- **Do not change the shape of the `/health` 200 response for a healthy server.**
  External monitors parse `status`/`database`/`schema`/`auth`. Adding a field is fine.
- **Never make an unreachable dependency report healthy.** Any nil-guard added in this
  plan must fail closed. This is the specific mistake the withdrawn plan would have
  shipped.
- **ADR-068 stands: the server may boot without a database, and a critical
  misconfiguration is logged at Error, never fatal.** `HasCriticalWarnings()` includes
  `database.password`, which is env-supplied on the shared box — refusing to boot on it
  would produce a boot loop, the exact outcome ADR-068 chose against. Task 3 does not
  get to revisit this.
- Errors go through `backend/pkg/apierror`; its two-way drift guard fails on an
  undocumented code.
- Guards must DISCOVER their subject and `t.Fatalf` on an empty subject set.
- Mutation testing on every behavioural change: each mutation must still COMPILE, must
  make the subject unrecognisable rather than merely wrong, and needs a negative control
  that stays green.
- **Ignore IDE/LSP diagnostics** — `cmd/server` and the router tests emit phantom errors.

## Review Focus

- **A 404 replaced by a 503 on a route that was never meant to exist.** Ungating 51
  routes means they now register in configurations where they previously did not. Each
  one's handler must be nil-checked at registration or it will nil-deref on first call —
  trading a silent 404 for a panic is not an improvement.
- **A degraded-mode response that the Flutter client renders as an empty state anyway.**
  Seven providers already branch on 503 (`api_client.dart`), but the apps list is the
  one screen whose "no apps" check runs BEFORE its error check (F57's second half). If
  the client still shows onboarding, the task failed regardless of what the server sends.
- **A nil guard that returns a success value.** See the global constraint.
- **A test that constructs its nil the easy way.** `NewHealthHandler(nil)` is an untyped
  nil and takes a different branch than `main.go`'s `var db *PostgresDB`. This is
  precisely why F52 survived having a test for years.
- **A compose `logging:` block on some services and not others** — one unbounded log
  still fills the shared disk.

---

### Task 1: Separate the app subtree from the 51 routes that only live inside it

**Findings:** F53 (and the F88 / no-database variants of the same deletion)

**Files:**
- Modify: `backend/internal/interfaces/http/router/router.go:305` and the block it opens
- Test: `backend/internal/interfaces/http/router/apps_subtree_test.go` (new)

**Interfaces:**
- Produces: whatever the router exposes to say "this subtree is degraded and why" —
  Task 2 reports the same fact on `/health`, so name it once here.

- [ ] **Step 1: Write the guard that pins the coupling, and make it DISCOVER.** Parse
      `router.go` with `go/parser`, find the route block gated on `cfg.AppHandler`, and
      assert that every route registered inside it references a handler whose nil-ness
      the gate actually tests. Today that fails for 51 of 60. Derive the route list from
      the AST — never hardcode the count, or the guard goes quiet the moment someone
      adds route 61. `t.Fatalf` if the block is not found or contains zero routes.
- [ ] **Step 2: Run it, watch it fail**, listing the routes whose handler is not gated.
- [ ] **Step 3: Split the gate.** The 9 genuine `AppHandler` routes keep their existing
      condition. The other 51 register whenever their own handler is non-nil. Decide and
      record how a route whose handler IS nil responds — a 503 naming no internals is
      the default; a 404 is what it does today and is the thing being fixed.
- [ ] **Step 4: Verify.** Both the new guard and the full router test suite.
- [ ] **Step 5: Mutate.** Re-couple ONE of the 51 routes to `cfg.AppHandler` → the guard
      fails naming that route. Then add a new route inside the block referencing a new
      ungated handler → the guard must fail on it too. The second mutation is the one
      that proves discovery; an enumerated list passes it.
- [ ] **Step 6: Commit.**

### Task 2: `/health` must distinguish "no database configured" from "database unreachable"

**Findings:** F52

**Files:**
- Modify: `backend/cmd/server/main.go:117-130` (the `db = nil` assignment) and `:360`
- Modify: `backend/internal/interfaces/http/handler/health.go:62-75`
- Test: `backend/internal/interfaces/http/handler/health_test.go` (the existing
  untyped-nil case stays; add the typed-nil case)

**The defect, precisely.** `main.go:117` declares `var db *persistence.PostgresDB`;
`:129` sets `db = nil`; `:360` passes it to `NewHealthHandler(db)`, whose parameter is
the `DBChecker` **interface**. A typed nil stored in an interface makes the interface
non-nil, so `health.go:68`'s `h.db != nil` is true and `h.db.Ping(ctx)` dereferences
`db.Pool` (`postgres.go:41`) with a nil receiver. `chimw.Recoverer` (`router.go:146`)
catches the panic before `/health` (`:158`), so the operator sees a bare **500**.

**What the right answer is NOT.** Returning `200 {"database":"not configured"}` —
the withdrawn plan's target. `main.go` knows the difference between "no DB was
configured" and "a DB was configured and could not be reached"; `health.go` does not.
Collapsing both into "not configured" reports an unreachable production database as
healthy. The fix must carry that distinction into the handler.

- [ ] **Step 1: Write the failing test the existing one should have been.** Construct
      the handler exactly as `main.go` does — `var db *persistence.PostgresDB` then
      `NewHealthHandler(db)` — and assert the unreachable-database response: `degraded`,
      HTTP 503, no internals in the body. Keep the untyped-nil case as a second test.
- [ ] **Step 2: Run it.** It panics today rather than failing an assertion — record that
      distinction in the report; a panic and a wrong status are different failures.
- [ ] **Step 3: Fix it at `main.go:360`.** Do not assign a typed nil into the interface;
      pass an explicit nil interface for "not configured", or carry the reached-but-
      failed state as its own value. **A nil-receiver guard on `(*PostgresDB).Ping` is
      out of scope and explicitly rejected** — `main.go:360` is the only interface pass
      in the file (verified: every other `db` use is a pointer comparison), so it buys
      nothing, and a nil-receiver `Ping` returning `nil` would make every caller report
      an unreachable database healthy.
- [ ] **Step 4: Verify both cases pass**, plus the existing health suite
      (`health_test.go`, `health_auth_test.go`, `health_schema_test.go`).
- [ ] **Step 5: Mutate.** Revert the fix → the typed-nil test panics again. Then the
      harder one: change that test to pass an untyped `nil` and confirm it passes
      *against the reverted code* — proving the test can see its subject.
- [ ] **Step 6: Commit.**

### Task 3: Call the config validation that already exists

**Findings:** F55

**Files:**
- Modify: `backend/cmd/server/main.go` (after config load, before the DB connect at
  `:117`)
- Test: `backend/cmd/server/boot_validation_test.go` (new)

**Scope note, deliberately narrow.** `Validate()` (`config.go:537-583`) checks whether
`database.password`, the Firebase creds, the Shopify creds and the master key are
**empty**. That overlaps Task 1's cause but contributes nothing to F52 (whose trigger is
a reachable-or-not database, not an empty password) and nothing to F45. This is a
standalone improvement, not a prerequisite — the withdrawn plan called it "the choke
point that makes the others visible", which was wrong.

`Validate()` and `HasCriticalWarnings()` have **zero callers, including tests**
(verified: only `config.go:587`/`:594` and a comment at `config_test.go:355`).

- [ ] **Step 1: Write a guard that DISCOVERS the call.** Parse `cmd/server/main.go` with
      `go/parser` and assert `Validate` is invoked on the config value. `t.Fatalf` if
      the file will not parse or no `main` is found.
- [ ] **Step 2: Run it, watch it fail** naming the absent call.
- [ ] **Step 3: Call it at boot, logging each warning at Error with its field and
      message.** **Do not refuse to boot** — see the global constraint citing ADR-068.
      Log-only is the decided behaviour; it is not an open question for this step.
- [ ] **Step 4: Verify.**
- [ ] **Step 5: Mutate.** Delete the call → the guard fails naming it. Negative control:
      rename an unrelated function in `main.go` → guard stays green.
- [ ] **Step 6: Commit.**

### Task 4: Bound every container log on the shared box

**Findings:** F45

**Independent of Tasks 1-3** — it shares only a hostname with them and can ship on its
own or be deferred without blocking anything.

**Files:**
- Modify: `deploy/cohost/docker-compose.cohost.yml` — all six services
  (`ledgerguard-db:32`, `ledgerguard-redis:71`, `migrate:139`, `ledgerguard-api:185`,
  `worker:310`, `scheduler:379`). Verified: zero `logging:` keys in any compose file.
- Modify: `docker-compose.yml`, `docker-compose.logs.yml` (same gap)
- Test: `backend/internal/infrastructure/config/cohost_compose_guard_test.go` (new).
  The existing `logs_compose_guard_test.go` parses `docker-compose.logs.yml` only, via
  its own `logsComposeFilePath`; covering `deploy/cohost/` is a new file and a new
  parse, not an extension of that one.

**Open question for the operator, not for the implementer.** A compose-level `logging:`
block bounds only LedgerGuard's containers; a daemon-level `/etc/docker/daemon.json`
default would bound the co-tenant's too. The repo contains no `daemon.json` and this
cannot be checked without host access. Ask before assuming the compose change is
sufficient; record the answer in the file's header comment either way.

- [ ] **Step 1: Write the guard first, and make it DISCOVER.** Parse the compose file,
      enumerate every key under `services:`, require each to carry `logging:` with
      `max-size` and `max-file`. Derive the service list from the file. `t.Fatalf` on
      zero services parsed.
- [ ] **Step 2: Run it, watch it fail**, listing all six by name.
- [ ] **Step 3: Add the blocks**, with the chosen sizes justified in the file's header
      comment — this repo's compose files carry their reasoning inline.
- [ ] **Step 4: Verify** the guard passes and `docker compose -f … config` still parses.
      No containers started.
- [ ] **Step 5: Mutate.** Delete `logging:` from ONE service → the guard fails naming
      it. Then add a seventh dummy service with no `logging:` → it must fail on that
      too. The second mutation is what proves discovery.
- [ ] **Step 6: Commit.**
