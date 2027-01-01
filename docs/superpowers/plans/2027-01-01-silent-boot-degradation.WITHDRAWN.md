> **WITHDRAWN 2027-01-01, before any code was written.** Replaced by
> `2027-01-01-api-subtree-visibility.md`. Kept because the reasoning is worth more
> than the document.
>
> An adversarial review (reliability/operability) found the plan pointed at the wrong
> centre of gravity, and three of its four premises were wrong in the code:
>
> 1. **Task 3's target behaviour was a regression.** `chimw.Recoverer` (`router.go:146`)
>    precedes `/health` (`:158`), so the typed-nil panic already surfaces as a **500**.
>    The plan asked for `200 {"status":"ok","database":"not configured"}` — turning a
>    loud failure into a green one, inside a plan about silent degradation.
> 2. **Task 3's two options were not a coin-flip.** `main.go:360` is the ONLY place a
>    possibly-nil `*PostgresDB` is passed as an interface; every other use is a pointer
>    comparison. The plan's own tiebreaker therefore resolved to (b). And (a) specified
>    no return value, so nothing stopped a nil-receiver `Ping` returning `nil` — an
>    unreachable database reporting healthy forever.
> 3. **Task 1 was overclaimed and its file list was fiction.** `Validate()` has zero
>    callers *including tests*; there is no `config_validate_test.go`. And it is not
>    "the choke point that makes the others visible" — it checks whether
>    `database.password` is EMPTY, which has nothing to do with F52 (Postgres
>    *unreachable*) or F45. It covers F53's cause alone.
> 4. **Task 2 was aimed at one of three causes.** `router.go:305` gates on
>    `cfg.AppHandler != nil && cfg.AuthMW != nil`, but only **9** of the 60 routes in
>    that block touch `AppHandler` — the other 51 belong to ~34 unrelated handlers. The
>    same subtree vanishes for three independent reasons (no master key, no database,
>    no Firebase), and the plan added a log line for one of them while the customer
>    still sees "Connect Your First App".
>
> Task 1 Step 3 also asked an implementer to re-derive a product decision from ADR-068
> at 2am. ADR-068 settles it: log at Error, never refuse to boot.

---

# Silent Boot Degradation — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close F55, F53, F52 and F45 — the four ways this backend boots or degrades
into a crippled state without telling the operator, and the one way it can take the
shared host's disk with it.

**Architecture:** One theme, four defects, sequenced so the guard that makes the others
*visible* lands first. F55 is the choke point: `Config.Validate()` already knows about a
missing encryption key and a missing DB password, and nothing calls it. F53 and F52 are
the two specific silent degradations that guard would surface. F45 is unrelated in
mechanism but shares the blast radius (the shared Hetzner box) and is a compose-file
change with no Go code, so it rides along last.

**Tech Stack:** Go (chi, pgx, zap), Docker Compose. stdlib `testing`.

**Spec:** `docs/OPEN_WORK.md` §1b (F52, F53, F55, F45) and each finding's row in
`docs/DERIVATION_FINDINGS.md`. There is no separate design doc — these are defects with
causes already located in the code, cited per task below.

## Global Constraints

- **stdlib assertions only in Go — no testify.**
- **No attribution or session trailers in commits, under any label.**
- `go build ./... && go vet ./... && go test ./... -count=1` green from `backend/`.
- **Do not change the shape of the `/health` 200 response** for a healthy server.
  External monitors parse `status`/`database`/`schema`/`auth`; adding a field is fine,
  renaming or removing one is not.
- **`/health` is unauthenticated and publicly reachable** (nginx `location /`). Nothing
  this plan adds may put a credential, a path, a hostname or a config value in its
  response body. Operator detail goes to the log.
- Errors go through `backend/pkg/apierror`; its two-way drift guard fails on an
  undocumented code.
- Guards must DISCOVER their subject and `t.Fatalf` on an empty subject set.
- Mutation testing on every behavioural change: each mutation must still COMPILE, must
  make the subject unrecognisable rather than merely wrong, and needs a negative control
  that stays green.
- **Do not change the boot-without-a-database decision (ADR-068).** Three tasks here
  touch that path; the goal is to make it loud, not to make it fatal.
- **Ignore IDE/LSP diagnostics** — `cmd/server` and the router tests emit phantom errors.

## Review Focus

- A guard added to `Config.Validate()` that no boot path calls — the exact shape of F55
  itself, reproduced by the fix for it.
- A nil check written against the interface (`h.db != nil`) when the defect is a typed
  nil stored in that interface. The two are not the same test and a fix that only adds
  another `!= nil` changes nothing.
- A test that constructs its nil the easy way. `NewHealthHandler(nil)` is an untyped nil
  and takes a different branch than `main.go`'s `var db *PostgresDB; db = nil`. This is
  precisely why F52 survived having a test.
- A log line at Warn that an operator will never see because the deployment's level is
  Info-and-above-but-filtered, or that is emitted before the logger is configured.
- A compose `logging:` block added to some services and not others — an unbounded log on
  one of six services still fills the disk.

---

### Task 1: Make a critical misconfiguration refuse to boot quietly

**Findings:** F55

**Files:**
- Modify: `backend/cmd/server/main.go` (after config load, before the DB connect at
  `:117`)
- Modify: `backend/internal/infrastructure/config/config.go:537-600` (`Validate`,
  `HasCriticalWarnings`) only if a severity field is needed
- Test: `backend/internal/infrastructure/config/config_validate_test.go`,
  `backend/cmd/server/boot_validation_test.go` (new)

**Interfaces:**
- Consumes: nothing from earlier tasks.
- Produces: whatever name the boot-time check takes, so Tasks 2 and 3 can assert their
  own warnings reach it rather than adding parallel logging.

**Why first.** `Validate()` and `HasCriticalWarnings()` exist, are tested, and are called
from nowhere but their own tests (`grep` confirms zero callers in `cmd/`). Until a boot
path calls them, every other fix in this plan has to invent its own way to be heard.

- [ ] **Step 1: Prove the gap with a test that cannot be satisfied by adding a warning.**
      Write a guard that DISCOVERS the call: parse `cmd/server/main.go` with
      `go/parser` and assert `Validate` (or whatever wrapper Step 3 introduces) is
      invoked on the config value. `t.Fatalf` if the file cannot be parsed or no
      `main` function is found — an empty subject set must never pass.
- [ ] **Step 2: Run it and watch it fail**, naming the absent call.
- [ ] **Step 3: Call it at boot.** Emit every warning at Warn with its field and message.
      Decide and record: does `HasCriticalWarnings()` **refuse to boot** or only log
      loudly? Argue it from ADR-068 — the project has already decided a server may boot
      without a database, so "refuse on critical" contradicts a standing decision unless
      you scope it narrowly. State which you chose in the commit and in `DECISIONS.md`.
- [ ] **Step 4: Verify both tests pass.**
- [ ] **Step 5: Mutate.** Delete the call from `main.go` → Step 1's guard fails naming
      it. Negative control: rename an unrelated function in `main.go` → guard stays
      green.
- [ ] **Step 6: Commit.**

### Task 2: A missing encryption key must not silently delete 60 routes

**Findings:** F53

**Files:**
- Modify: `backend/cmd/server/main.go:232-241` (the `if cfg.Encryption.MasterKey != ""`
  block), and the four gates at `:371`, `:411`, `:457`, `:1161`
- Test: `backend/cmd/server/encryption_gate_test.go` (new)

**Interfaces:**
- Consumes: Task 1's boot-validation call site.

**The defect, precisely.** When `MasterKey` is empty the whole block at `:232-241` is
skipped, so there is **no log line at all** — the `Warn` at `:237` only fires when a key
is present but malformed. `encryptor` stays nil, which switches off `appHandler`
(`:411`), and `router.go:305` gates **60 route registrations** on `cfg.AppHandler != nil`
(counted, not estimated). The client receives 404s for the entire `/apps` subtree and
renders them as "Connect Your First App" — an empty state, not an error.

- [ ] **Step 1: Write the failing test.** Assert that an empty master key produces a
      log record naming `ENCRYPTION_MASTER_KEY` *and* stating the consequence. Use
      `zaptest/observer` so the assertion is on the record, not on stdout text.
- [ ] **Step 2: Run it, watch it fail** — no record at all is emitted today.
- [ ] **Step 3: Log the absence, at Error, with the consequence named.** Not "encryption
      not configured": the operator's symptom is a frontend that shows an onboarding
      screen to an existing customer. The line must connect the two.
- [ ] **Step 4: Decide whether the gate itself should change.** Four sites gate on
      `encryptor != nil`. Either is defensible; pick one and say why in the commit:
      (a) keep the gates and rely on Task 1's boot refusal, or (b) make the app subtree's
      absence explicit at the router level so it 503s rather than 404s. **Do not do
      both.** If you pick (b), `/health` must report it too — and per the global
      constraints, without naming the variable.
- [ ] **Step 5: Verify, then mutate.** Blank the master key in a boot-path test → the
      new Error record appears; remove the log statement → the test fails naming it.
      Negative control: a *present* key must emit no such record.
- [ ] **Step 6: Commit.**

### Task 3: `/health` must survive an unreachable database

**Findings:** F52

**Files:**
- Modify: `backend/internal/interfaces/http/handler/health.go:62-75`
- Modify: `backend/cmd/server/main.go:117-130` (the `db = nil` assignment)
- Test: `backend/internal/interfaces/http/handler/health_test.go:140-170` (the existing
  test that passes an untyped nil), plus a new case

**The defect, precisely.** `main.go:117` declares `var db *persistence.PostgresDB` and
`:129` sets `db = nil`. At `:360` that **typed** nil is passed to
`NewHealthHandler(db)`, whose parameter is the `DBChecker` interface. A typed nil stored
in an interface makes the interface itself non-nil, so `h.db != nil` at `health.go:68`
is **true**, and `h.db.Ping(ctx)` calls `(*PostgresDB).Ping` with a nil receiver, which
dereferences `db.Pool` (`postgres.go:41`) and panics. The "not configured" branch is
unreachable from production. `health_test.go` passes a literal `nil` — an *untyped* nil,
which produces a genuinely nil interface and takes the branch main.go never reaches.
That is why the test has always passed.

- [ ] **Step 1: Write the failing test the existing one should have been.** Construct
      the handler the way `main.go` does — `var db *persistence.PostgresDB` then
      `NewHealthHandler(db)` — and assert the response is the 200 "not configured" body.
      It will panic today. Keep the existing untyped-nil test as a second case; both
      must hold.
- [ ] **Step 2: Run it, watch it panic** rather than fail an assertion, and note that
      in the report — a panic and a wrong status are different failures.
- [ ] **Step 3: Fix it.** Two candidates; pick one and justify it:
      (a) a nil-receiver guard on `(*PostgresDB).Ping`/`Close`/`MigrationStatus`, or
      (b) never assign the typed nil into the interface in `main.go`.
      (b) fixes this call site; (a) fixes every present and future one. Count the other
      places a possibly-nil `*PostgresDB` reaches an interface parameter before deciding
      — if there are more, (a) is the choke point and (b) is a patch.
- [ ] **Step 4: Verify both cases pass.**
- [ ] **Step 5: Mutate.** Revert the fix → the typed-nil test panics again. Then the
      harder one: change the test to pass an untyped `nil` → it must stop testing
      anything new (prove it by confirming it passes even against the reverted code).
      That second mutation is the one that proves the test sees its subject.
- [ ] **Step 6: Commit.**

### Task 4: Bound every container log on the shared box

**Findings:** F45

**Files:**
- Modify: `deploy/cohost/docker-compose.cohost.yml` — all six services
  (`ledgerguard-db:32`, `ledgerguard-redis:71`, `migrate:139`, `ledgerguard-api:185`,
  `worker:310`, `scheduler:379`)
- Modify: `docker-compose.yml` and `docker-compose.logs.yml` if the same gap exists there
- Test: `backend/internal/infrastructure/config/logs_compose_guard_test.go` (extend — it
  already parses compose files for the loopback-bind guard)

**Why it matters here.** This is the box whose account was lost to non-payment and
rebuilt from nothing, shared with another production tenant, and CLAUDE.md already
forbids `docker system prune -af` on it. An unbounded json-file log is the remaining
way a LedgerGuard bug fills someone else's disk.

- [ ] **Step 1: Write the guard first, and make it DISCOVER.** Parse the compose file,
      enumerate every key under `services:`, and require each to carry a `logging:`
      block with `max-size` and `max-file`. Derive the service list from the file —
      never hardcode six names, or the seventh service added next month is unguarded.
      `t.Fatalf` if the file parses to zero services.
- [ ] **Step 2: Run it, watch it fail**, listing all six by name.
- [ ] **Step 3: Add the blocks.** Pick sizes from what the box can afford and say so in
      the file's header comment — this repo's compose files carry their reasoning
      inline, and a bare number is the thing the comment exists to prevent.
- [ ] **Step 4: Verify the guard passes** and `docker compose -f … config` still parses
      (no containers started).
- [ ] **Step 5: Mutate.** Delete the `logging:` block from ONE service → the guard fails
      naming that service. Then add a seventh dummy service with no `logging:` → the
      guard must fail on it too. The second mutation is the one that proves discovery;
      a hardcoded list passes it.
- [ ] **Step 6: Commit.**
