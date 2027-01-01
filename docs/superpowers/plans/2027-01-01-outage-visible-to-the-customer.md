# Outage Visible To The Customer — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make a backend outage look like an outage to the person using the app, bound
the shared host's container logs, and say at boot when a critical setting is missing.
Closes F57's ordering half and F45, narrows F55, and downgrades F52 to a test.

**Architecture:** Third draft. The two withdrawn ones both argued that the
customer-visible symptom is what matters and then built a server-side change that could
not reach it. The symptom is in the client: `apps_screen.dart:44` opens `build` with
`if (provider.apps.isEmpty)` and never reads `provider.error` — which exists
(`apps_provider.dart:67`) and even has a 503 branch (`:148`). So a 404, a 503, a timeout
and a still-loading state all render as "Connect Your First App", an onboarding screen
shown to an existing customer. Every server-side cause — no encryption key, no database,
no Firebase — funnels into that one rendering bug, which is why fixing the client first
covers all of them and no router change is needed to get there.

**Tech Stack:** Flutter (Provider), Go (zap), Docker Compose. `flutter test`, stdlib
`testing`.

**Spec:** `docs/OPEN_WORK.md` §1a (F57) and §1b (F45, F55, F52); each finding's row in
`docs/DERIVATION_FINDINGS.md`; and `docs/derivations/degradation-policy.md`, which is
the dependency argument for this whole area and must be re-verified by Task 5.

**Explicitly NOT in this plan: ungating the `/apps` route subtree.** Both withdrawn
drafts proposed it. `router.go:307` calls `r.Use(cfg.AuthMW)` inside the gated block, so
registering those routes without that condition either panics when chi builds the mux
or — if someone "fixes" that by skipping the nil `Use` — serves 51 tenant-data routes
unauthenticated. `router.go:120-134` already answers 503 with an explanatory body for
`/api/v1/*` when `AuthMW == nil`, and every nested handler group inside the block is
already individually nil-checked (`:333`, `:340`, … `:528`). Recorded in
`docs/OPEN_WORK.md` rather than attempted.

## Global Constraints

- **stdlib assertions only in Go — no testify.** `flutter test` for Dart.
- **No attribution or session trailers in commits, under any label.**
- `go build ./... && go vet ./... && go test ./... -count=1` green from `backend/`, and
  `flutter analyze && flutter test` green from `frontend-flutter/`.
- **Do not change HTTP status codes or the `error.message` field.** The Flutter client
  branches on status (`api_client.dart:113` on 401, seven providers on 503).
  **Correction 2027-01-01: the second half of this constraint was false.** It used to read
  "and renders `error['message']`". No provider does. `api_client.dart:139-142` collapses
  500/502/503 to the literal `'Server error. Please try again later.'` and discards the
  response body. The status is a contract; the server's message reaches no user, so no
  server-side wording change can be relied on to inform anyone.
- **`/health` is unauthenticated and publicly reachable.** Nothing here may put a
  credential, a config value, an env-var name, a path or a hostname in its body.
- **Never make an unreachable dependency report healthy.** Any nil-guard added here
  fails closed.
- **ADR-068 stands: the server may boot without a database, and a critical
  misconfiguration is logged at Error, never fatal.** `HasCriticalWarnings()` includes
  `database.password`, which is env-supplied on the shared box; refusing to boot on it
  would cause a boot loop — the outcome ADR-068 chose against. Task 3 does not revisit
  this.
- **Do not invent a zero or a default to fill an error state.** An empty state that
  means "we could not load this" is the defect being fixed; do not reproduce it.
- Guards must DISCOVER their subject and `t.Fatalf` (or Dart `fail`) on an empty subject
  set.
- Mutation testing on every behavioural change: each mutation must still COMPILE, must
  make the subject unrecognisable rather than merely wrong, and needs a negative control
  that stays green.
- **Ignore IDE/LSP diagnostics** — `cmd/server` and the router tests emit phantom errors.

## Review Focus

- **A screen fixed to show an error it can never receive.** Check the provider actually
  sets `error` on the path the screen now reads; `apps_provider.dart:148` sets one only
  for 503.
- **A guard that enumerates the 25 screens.** The next screen added is the one it will
  not see. Derive the screen list from the filesystem or the widget tree.
- **Loading conflated with error.** A screen that renders "something went wrong" during
  its first frame is a worse bug than the one being fixed.
- **A compose `logging:` block on some services and not others** — one unbounded log
  still fills the shared disk.
- **A `/health` change that alters the healthy-server 200 body.** External monitors
  parse `status`/`database`/`schema`/`auth`.

---

### Task 1: An outage must not render as an onboarding screen

**Findings:** F57 (ordering half)

**Files:**
- Modify: `frontend-flutter/lib/screens/apps/apps_screen.dart:42-58`
- Modify: the report screens with the same ordering — enumerate them in Step 1, do not
  trust the count of 25
- Test: `frontend-flutter/test/error_before_empty_test.dart` (new)

**Interfaces:**
- Produces: whatever ordering helper or mixin the screens share, so Task 2 does not
  invent a second one.

- [ ] **Step 1: Write the guard FIRST, and make it discover its own subjects.** Walk
      `lib/screens/` on disk, find every screen whose `build` renders an empty state,
      and assert each consults an error (and loading) state before it. `fail()` if the
      walk yields zero screens. Record the real count it finds — the plan does not
      supply one on purpose.
- [ ] **Step 2: Run it, watch it fail**, listing every screen by path.
- [ ] **Step 3: Fix the ordering.** Error first, then loading, then empty. Where a
      provider has no `error` to read, say so in the report rather than inventing one —
      that is a second defect, not this one.
- [ ] **Step 4: Add a widget test for `apps_screen` specifically**: with
      `provider.apps` empty AND `provider.error` set, the onboarding copy must NOT
      render. This is the exact production scenario.
- [ ] **Step 5: Verify** — `flutter analyze && flutter test`.
- [ ] **Step 6: Mutate.** Restore the empty-check-first ordering on ONE screen → the
      guard fails naming it. Then add a NEW screen with an empty state and no error
      check → the guard must fail on it too. The second mutation is what proves
      discovery; an enumerated list passes it.
- [ ] **Step 7: Commit.**

### Task 2: Bound every container log on the shared box

**Findings:** F45

**Independent of every other task** — it can ship alone.

**Files:**
- Modify: `deploy/cohost/docker-compose.cohost.yml` (six services:
  `ledgerguard-db:32`, `ledgerguard-redis:71`, `migrate:139`, `ledgerguard-api:185`,
  `worker:310`, `scheduler:379`), `docker-compose.yml`, `docker-compose.logs.yml`.
  Verified: zero `logging:` keys in any of the three.
- Test: **one new function in** `backend/internal/infrastructure/config/deploy_guard_test.go`.
  It already defines `composeFilePath` (`:30`) and `localComposeFilePath` (`:36`), a
  `loadComposeServices(t, path)` helper (`:108`), and a discovering guard of exactly the
  shape needed (`TestEveryComposeServiceDeclaresAStopGracePeriod`, `:132`). Do not
  create a new file or a new parser.

**Open question for the operator, not the implementer.** A compose `logging:` block
bounds only LedgerGuard's containers; an `/etc/docker/daemon.json` default would bound
the co-tenant's too. The repo has no `daemon.json` and this needs host access. Record
the answer in the compose header comment either way; do not assume the compose change is
sufficient.

- [ ] **Step 1: Write the guard**, modelled on the stop-grace-period one: enumerate
      services from the file, require `logging:` with `max-size` and `max-file`.
      `t.Fatalf` on zero services parsed.
- [ ] **Step 2: Run it, watch it fail**, listing all six by name.
- [ ] **Step 3: Add the blocks**, justifying the sizes in the file's header comment —
      these compose files carry their reasoning inline.
- [ ] **Step 4: Verify** the guard passes and `docker compose -f … config` parses. No
      containers started.
- [ ] **Step 5: Mutate.** Delete `logging:` from ONE service → the guard names it. Add a
      seventh dummy service with no `logging:` → it must fail on that too.
- [ ] **Step 6: Commit.**

### Task 3: Call the config validation that already exists

**Findings:** F55

**Files:**
- Modify: `backend/cmd/server/main.go` (after config load, before the DB connect at
  `:117`)
- Test: `backend/cmd/server/boot_validation_test.go` (new)

`Validate()` and `HasCriticalWarnings()` (`config.go:537`, `:587`) have **zero callers,
including tests** — only `config.go:594`'s internal call and a comment at
`config_test.go:355`.

- [ ] **Step 1: Write a guard that DISCOVERS the call.** Parse `cmd/server/main.go` with
      `go/parser`; assert `Validate` is invoked on the config value. `t.Fatalf` if the
      file will not parse or no `main` is found.
- [ ] **Step 2: Run it, watch it fail** naming the absent call.
- [ ] **Step 3: Call it at boot**, logging each warning at Error with its field and
      message. **Do not refuse to boot** — see the global constraint citing ADR-068.
- [ ] **Step 4: Verify.**
- [ ] **Step 5: Mutate.** Delete the call → the guard names it. Negative control: rename
      an unrelated function in `main.go` → guard stays green.
- [ ] **Step 6: Commit.**

### Task 4: Pin `/health`'s typed-nil behaviour with a test

**Findings:** F52 — **downgraded; the test is the deliverable.**

**Files:**
- Modify: `backend/internal/interfaces/http/handler/health.go` (add a
  `WithDatabaseConfigured(bool)` setter mirroring `WithAuthConfigured`, `:43-47`)
- Modify: `backend/cmd/server/main.go:360`
- Test: `backend/internal/interfaces/http/handler/health_test.go`

**Why last, and why smaller than the finding says.** `NewPostgresDB`
(`postgres.go:21-37`) calls `ParseConfig` then `pgxpool.NewWithConfig`, which **does not
dial**. The only error path is an **unparseable DSN**, so `main.go:128`'s `db = nil` is
near-unreachable; a Postgres that is merely down leaves `db` non-nil, `Ping` fails at
`health.go:71`, and `/health` already returns the correct `degraded`/503.
`docs/OPEN_WORK.md:106` has the trigger wrong and Task 5 corrects it.

The latent defect is still real: `main.go:360` passes a **typed** nil
`*persistence.PostgresDB` into the `DBChecker` interface, so `health.go:68`'s
`h.db != nil` is true and `Ping` dereferences a nil receiver. `chimw.Recoverer`
(`router.go:146`) turns that into a bare 500.

- [ ] **Step 1: Write the test that the existing one should have been.** Construct the
      handler as `main.go` does — `var db *persistence.PostgresDB; NewHealthHandler(db)`
      — and assert the unreachable-database response: `degraded`, 503, no internals in
      the body. Keep the existing untyped-nil test as a second case.
- [ ] **Step 2: Run it.** It panics today rather than failing an assertion — record that
      distinction; a panic and a wrong status are different failures.
- [ ] **Step 3: Fix it at the call site.** Mirror `WithAuthConfigured` with a
      `WithDatabaseConfigured(bool)` and pass an untyped-nil interface for "not
      configured", so the handler can tell "no database configured" from "configured and
      unreachable". **A nil-receiver guard on `(*PostgresDB).Ping` is out of scope and
      rejected**: `main.go:360` is the only interface pass in the file, and a
      nil-receiver `Ping` returning `nil` would report an unreachable database healthy.
- [ ] **Step 4: Verify** both cases plus `health_test.go`, `health_auth_test.go`,
      `health_schema_test.go`.
- [ ] **Step 5: Mutate.** Revert the fix → the typed-nil test panics. Then the decisive
      one: change that test to pass an untyped `nil` and confirm it passes *against the
      reverted code* — proving the test can see its subject.
- [ ] **Step 6: Commit.**

### Task 5: Re-verify the derivation and the tracker this plan proved wrong

**Files:**
- Modify: `docs/derivations/degradation-policy.md`
- Modify: `docs/OPEN_WORK.md`, `docs/DERIVATION_FINDINGS.md`
- Modify: `docs/C4_current.puml` / `docs/SEQUENCE_current.puml` only if Tasks 1-4
  changed what they depict

**Why this is a task and not a chore.** `degradation-policy.md` is the dependency
argument for exactly this area and it already contained the fact that both withdrawn
drafts got wrong (① "Mostly unreachable as written"). Its citations predate today's
`main.go` — it cites `:83-87` for a branch now at `:117-130`, and `:225-229` for
`appHandler` now at `:411`. A derivation whose line numbers have drifted is the thing
the next plan will also fail to read.

- [ ] **Step 1: Re-verify every ADD in the chain against HEAD**, per the derivations
      skill: read the repo, never memory. Record each correction **in its step** with
      today's date — do not silently rewrite.
- [ ] **Step 2: Diff the citation set** against the previous version and confirm none
      were lost, using the two-command check in the derivations skill.
- [ ] **Step 3: Correct the tracker.** `OPEN_WORK.md` F52's trigger (unparseable DSN,
      not unreachable Postgres); F53's counts (8 of 59, not 9 of 60) and the fact that
      the no-Firebase cause already 503s; and record the rejected router-ungating with
      its reason so it is not re-proposed a fourth time.
- [ ] **Step 4: Update the PlantUML** only where Tasks 1-4 changed a depicted flow.
      State plainly in the report if nothing needed changing — a diagram edited to look
      busy is worse than one left alone.
- [ ] **Step 5: Commit.**
