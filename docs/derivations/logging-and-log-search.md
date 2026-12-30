# Logging and log search

Verified against ledgerguard@bbce19b, 2026-12-16.

> **Review changed this document's conclusion (2026-12-16).** The first draft's centrepiece
> listed five places correlation breaks and called the list "complete". It was not: review
> found **four more**, two of which fire on *every* request. The answer to the question this
> document exists for therefore changed from "complete story, with five known exceptions" to
> **"not a complete story — see the nine categories below."** Corrections are recorded in the
> steps they affect rather than rewritten away.

**This chain explains why LedgerGuard's logging has the shape it has: why a zap logger
alone was not enough, why the encoder is ECS and not zap's default, why a correlation id
has to exist in four separate forms to survive the hops it makes, and why four log lines
in the hottest code path in the product deliberately cannot carry it.** If you read one
section, read *Where request_id stops* — it is the question this document exists for, and
it is the thing a remembered summary of this system gets wrong.

Steps ① through ⑮ are built and merged. ⑯ is built but **unmerged** (PR #108). ⑰ and ⑱ are
not built: the chain is written through to the end because the unbuilt steps are what the
built ones were shaped for, and a reader who stops at ⑭ cannot tell why ② chose ECS.

> *Corrected 2026-12-16:* an earlier draft said "① through ⑭ built and merged, ⑮ built but
> unmerged, ⑯ through ⑱ not built" — off by one, and contradicting ⑯'s own annotation
> further down. ⑮ is on `main` at `bbce19b`; ⑯ is the unmerged one. This was the single
> most load-bearing status fact in the document and the first line a reader orients on.

> *Updated 2026-12-29 (`3a53721`):* ⑯, ⑰ and ⑱ now each have a second ADD — a **local,
> laptop-only rehearsal** of the same shape, built and merged to `main`. The Hetzner ADDs
> described above are exactly as unbuilt as this document already said; nothing below
> changes that half. What changed is that the WANTs for ⑯-⑱ are now also satisfied by a
> *different deployment* of the same pieces, on the machine that runs Claude. See the ⚠
> lines inside each of those three steps and the CONSUMER line, which now has two
> consumers with different reach instead of one hypothetical one.

```
① WANT: an operator can ask "show me every failure for this app" instead of
        eyeballing a wall of text
        └─ need: each line is a record with named fields, not a formatted sentence
           ⟹ ADD: a zap logger built by logging.New
                  internal/infrastructure/logging/logging.go:19-40
                  ⚠ CHOICE, not forced: the need is satisfied by Go 1.25's stdlib
                    log/slog with zero dependencies (go.mod:3; slog is unused in this
                    tree). zap is a decision, and its rationale is unrecorded — see
                    "What is a choice, not a consequence" below.

② WANT: the operator can run that question in whatever log database we stand up,
        without a translation layer in between
        └─ need: the field names on the wire are the search tool's schema, not zap's
           ⟹ ADD: the ecszap ECS encoder core, so lines carry @timestamp / log.level /
                  message / service.* verbatim
                  internal/infrastructure/logging/logging.go:30
                  ⚠ ecszap maintenance lags zap; smoke-test its output on upgrades.
                    Pins: zap v1.27.0, ecszap v1.0.2.
                  ⚠ PARTLY A CHOICE: "an encoder matching the store's schema" is forced;
                    ECS specifically is not. ECS follows from ⑯ being Elasticsearch,
                    which is itself a choice.

③ WANT: the operator can tell which build produced a line when two are live
        └─ need: service identity stamped once, not repeated at every call site
           ⟹ ADD: .With(service.name, service.version) on the base logger, version
                  being a -ldflags-stamped var
                  internal/infrastructure/logging/logging.go:31-34, cmd/server/main.go:47

④ WANT: the operator can raise detail during an incident without shipping a build
        └─ need: the level is read from the environment at startup
           ⟹ ADD: LOG_LEVEL -> cfg.Log.Level, passed into the logger at boot
                  internal/infrastructure/config/config.go:303, cmd/server/main.go:74
                  ⚠ A typo'd level warns to stderr rather than silently falling back to
                    info, which during an incident reads as "debug is on and quiet".
                    internal/infrastructure/logging/logging.go:24-29

⑤ WANT: the team gets structured output before anyone rewrites ~376 call sites
        └─ need: call sites written against the stdlib logger emit the new format
                 unchanged
           ⟹ ADD: zap.RedirectStdLog, installed globally by Init
                  internal/infrastructure/logging/logging.go:50-59
                  ⚠ The bridge logger has AddCaller disabled on purpose: for a bridged
                    line the only visible frame is zap's own bridge, not the real site.
                  ⚠ This step is still load-bearing, not a transitional crutch — see ⑮.
                  ⚠ The bridge catches ONLY the stdlib package-global logger
                    (zap@v1.27.0 global.go: "the standard library's package-global
                    logger"). A library holding its own log.New(...) instance is NOT
                    bridged — chi does exactly that, which is centrepiece category 1.

⑥ WANT: a function six frames deep logs with the request's fields, without every
        signature between here and there growing a logger parameter
        └─ need: the logger rides on something already threaded through every layer
           ⟹ ADD: ContextWithLogger / FromContext, carrying a logger on ctx and
                  falling back to the global logger when absent
                  internal/infrastructure/logging/logging.go:61-72

⑦ WANT: an operator can reconstruct one API call's whole story, in order
        └─ need: every line emitted during that call shares one id
           ⟹ ADD: lgmw.RequestLogger, which wraps the ctx logger with request_id from
                  chi and must run after chimw.RequestID
                  internal/interfaces/http/middleware/request_logger.go:16-26
                  wired at internal/interfaces/http/router/router.go:97-98

⑧ WANT: that spine line is structured and correlated, not just present
        └─ need: a terminal per-request record that carries request_id and parses as JSON
           ⟹ ADD: lgmw.ResponseLogger, logging method/path/status/duration/bytes via
                  the ctx logger so it inherits request_id
                  internal/interfaces/http/middleware/response_logger.go:31-43
                  wired at internal/interfaces/http/router/router.go:99
                  ⚠ The system emits TWO access lines per request. chimw.Logger
                    (router.go:95) already logged method/URL/status/bytes/elapsed, and
                    still does — unstructured, uncorrelated. See centrepiece category 1.
                  ⚠ Corrected 2026-12-16: an earlier draft framed this step's want as
                    needing "a single terminal record", which was false — the record
                    existed. The want is structure and correlation, not existence.

⑨ WANT: an operator can pull one customer's activity out of everyone else's
        └─ need: tenant identity on the lines, resolved once per request rather than
                 looked up at each log site
           ⟹ ADD: RequireOrg re-wraps the ctx logger with org_id + user_id after it
                  has resolved and authorised the member
                  internal/interfaces/http/middleware/org_context.go:91-98
                  ⚠ Enrichment happens after the membership checks, so a rejected
                    request's lines carry request_id but no tenant fields. Intentional:
                    an unauthorised caller does not get to stamp an org id on the log.

⑩ WANT: code below the HTTP layer can read the correlation id without the
        application and queue layers importing a web framework
        └─ need: the raw id is available under a framework-neutral key, separately
                 from the logger that formats it
           ⟹ ADD: ContextWithRequestID / RequestIDFromContext, set by RequestLogger
                  internal/infrastructure/logging/logging.go:74-90
                  internal/interfaces/http/middleware/request_logger.go:23

⑪ WANT: a sync a user triggered by clicking traces back to that click, although the
        sync runs later, in a worker, after a trip through Redis
        └─ need: the id is data that survives serialisation — ctx does not cross a queue
           ⟹ ADD: SyncJobPayload.RequestID, populated at enqueue time from ⑩
                  internal/infrastructure/queue/queue.go:31-34
                  internal/application/service/queue_sync_service.go:91,139
                  ⚠ Empty for scheduler- and recovery-enqueued jobs; there was no
                    request. The field is omitempty, so those lines carry no request_id
                    rather than an empty one.

⑫ WANT: an operator can reconstruct one sync's story across 17 processor log sites
        └─ need: job-scoped keys attached once and inherited by everything downstream
           ⟹ ADD: jobLogger, attaching processor / app_id / job_id (+ request_id from
                  ⑪) and putting the result back on ctx for ⑥ to find
                  internal/infrastructure/queue/processors/logging.go:18-31
                  ⚠ This is what replaced the hand-interpolated "for app %s (job %s)"
                    suffixes: the same facts, but queryable.

⑬ WANT: the child jobs a full sync fans out to belong to the same story as the parent
        └─ need: the id propagates across job boundaries, not just into the first job
           ⟹ ADD: RequestID copied onto each child payload the full-sync processor
                  enqueues
                  internal/infrastructure/queue/processors/full_sync_processor.go:80,137,176

⑭ WANT: a handler line never silently loses request_id, so the operator can trust
        that filtering by it returns the complete story
        └─ need: no handler-layer site logs through the global logger, including the
                 shared error/CSV/build helpers the handlers call
           ⟹ ADD: ctx threaded into those helpers, leaving zero zap.L() sites in the
                  handler package (117 call sites across 32 of its files log via
                  logging.FromContext)
                  verified: grep -rn "zap.L()" internal/interfaces/http/handler -> 0
                  ⚠ Guaranteed for the handler PACKAGE, which is not the same as for the
                    request — a handler's own request routinely loses correlation one
                    frame out. See the centrepiece.

⑮ WANT: domain services leave the same breadcrumbs, without the domain layer taking
        on an infrastructure dependency
        └─ need: a logging call the domain may legally make that still lands in the
                 same stream
           ⟹ ADD: the stdlib logger, retained on purpose in the ledger rebuild, relying
                  on ⑤'s bridge to render it as ECS JSON
                  internal/domain/service/ledger_service.go:86,93,97,101
                  rationale recorded in-file at ledger_service.go:17-19 (CLAUDE.md §3:
                  the domain layer has zero third-party dependencies)
                  ⚠ These four lines cannot carry request_id — the bridge has no ctx.
                    They fire on every sync. See the centrepiece.

⑯ WANT: an operator can search logs from last week, and from before the last container
        restart
        └─ need: a store that outlives the container, with its own retention
           ⟹ ADD (built, NOT merged, NOT deployed): a single-node Elasticsearch 8.15.3
                  service, bound 127.0.0.1:9200 only, heap and mem_limit capped for the
                  shared box, auth on, plus an lg_esdata volume
                  deploy/cohost/docker-compose.cohost.yml:105-133 (volume at :144)
                  on branch feat/logs-mcp-phase1 only (PR #108, open since 2026-09-27)
                  ⚠ Corrected 2026-12-16: cited as :105-144, which swept in the
                    unrelated networks stanza (:135-140). Service is :105-133.
                  ⚠ Not present on main: git grep elasticsearch main -- deploy/ -> no hits.
                  ⚠ CHOICE, not forced: "a store that outlives the container" is also
                    satisfied by Loki, ClickHouse, or logrotate + off-box copy. The
                    actual forcing reason is parity with the zoko-logs stack already
                    run on this machine (docs/LOGS_MCP_SETUP.md:3-8) — operational
                    familiarity and a working MCP server, not a property of ES.
                  ⚠ Updated 2026-12-29: a SEPARATE local ADD now exists and is merged
                    to main — the same image (8.15.3), loopback-only bind, auth on,
                    but 1g/2g heap sized for a laptop running the whole app stack
                    concurrently, not the Hetzner draft's 512m/1200m sized for a box
                    shared with checkoutmate (ADR-085).
                    docker-compose.logs.yml:54-79
                    The Hetzner service cited above is unaffected by this — still on
                    feat/logs-mcp-phase1 only, still unmerged.

⑰ WANT: the log volume cannot fill a disk shared with another product, and the fields
        from ② keep the types they were designed to have
        └─ need: retention and mappings exist before the first document is indexed
           ⟹ ADD (NOT built): an ILM policy deleting at 15 days and an index template
                  typing request_id / org_id / user_id / app_id / job_id as keyword
                  specified in docs/LOGS_MCP_SETUP.md, Phase 2
                  ⚠ Ordering is not cosmetic: index first and dynamic mapping types the
                    fields for you, and correcting it means a reindex.
                  ⚠ Updated 2026-12-29: a local analogue is built and merged —
                    scripts/logs-setup-local.sh:31-40 applies the same two-part shape
                    (ILM delete policy, then the index template) against the loopback
                    ES from ⑯'s local ADD, run manually by the operator before Vector's
                    first write. Retention is 7 days, not 15 — chosen for data
                    relevance on a laptop running code that changes every session, not
                    for disk pressure (scripts/logs-setup-local.sh:13-22). The Hetzner
                    ILM/template remain exactly as unbuilt as before.

⑱ WANT: the operator asks Claude "what happened to this org last Tuesday" and Claude
        answers from the real logs
        └─ need: logs reach the store, and a read-only path to it exists that puts no
                 port on the internet and no secret in a config file
           ⟹ ADD (NOT built): a Vector shipper reading the api container's Docker logs
                  under a write-only ES user (Phase 3), then a read-only API key scoped
                  to logs-ledgerguard-*, an SSH-tunnel wrapper script, and
                  @elastic/mcp-server-elasticsearch pinned at 0.1.1 (Phase 5)
                  specified in docs/LOGS_MCP_SETUP.md, Phases 3 and 5
                  ⚠ Pin is load-bearing: 0.2.0+ needs the ES v9 client, which ES 8.x
                    rejects.
                  ⚠ CHOICE, not forced (twice): Vector is unjustified against Filebeat /
                    Fluent Bit / Promtail. And "no open port, no secret in config" does
                    not force an SSH tunnel — Tailscale or WireGuard satisfy it too;
                    SSH is forced only by an unstated constraint, "add no new daemon to
                    the shared box". The MCP server itself IS forced by the want: Claude
                    answering from real logs requires some MCP server over the store.
                  ⚠ Verified absent (Hetzner, still true 2026-12-29): no Hetzner vector
                    config in the tree, no ~/.local/bin/ledgerguard-logs-mcp, no
                    ~/.config/ledgerguard-logs. See below — this is no longer true of
                    the repo tree as a whole, only of the Hetzner-targeted pieces.
                  ⚠ Updated 2026-12-29: a SEPARATE local ADD exists, built and merged —
                    deploy/logging/vector.toml (shipper; selects api/worker/scheduler/
                    migrate by the com.docker.compose.service Docker label rather than
                    by container name, which resolves this step's own Hetzner-draft
                    landmine — "a Vector shipper reading the api container's Docker
                    logs" by name was never going to match on this repo's local compose
                    project, where every container shares one name prefix — for the
                    LOCAL deployment only; porting the fix to Hetzner is still open, see
                    docs/LOGS_MCP_SETUP.md's Local rehearsal section) and
                    scripts/logs-mcp-local:1-42 (Phase 5 wrapper, no SSH tunnel — ES is
                    already loopback-local to the same machine running Claude, not a
                    relaxation of the loopback-only rule). Same MCP server pin,
                    0.1.1. Neither a container was started nor a key created by that
                    work — see its own "What could not be verified" section. The
                    Hetzner shipper/tunnel/MCP registration remain unbuilt.

CONSUMER: two consumers, two different reaches. Updated 2026-12-29 — the chain used to
          have one real consumer and one hypothetical one; it now has one real consumer
          with two different reaches, which is a different claim and the reason this
          line was rewritten rather than appended to.

          (a) A human reading `docker compose ... logs <service>` directly. True in
          BOTH deployments — `docker compose -f deploy/cohost/docker-compose.cohost.yml
          logs ledgerguard-api` on Hetzner (once a Hetzner host exists again;
          ledgerguard-api has no fixed container_name as of the Task 7 multi-instance
          compose, so a bare `docker logs ledgerguard-api` no longer resolves), or
          `docker compose -f docker-compose.yml -f docker-compose.logs.yml logs api` on
          a laptop. Either way this reader gets ECS JSON with correlation fields
          INTERLEAVED with chi's unstructured access lines and any raw panic stacks
          (centrepiece 6 and 7), and must grep it by hand — true everywhere ⑯-⑱'s store
          and shipper are not the thing actually being read.

          (b) Claude, querying Elasticsearch over MCP through the read-only key. True
          LOCAL-ONLY, today, and only once the operator has run the steps in
          docs/LOGS_MCP_SETUP.md's Local rehearsal section (no container was started,
          no key created, no MCP server registered by the work that built ⑯-⑱ locally —
          that is deliberately the operator's own action). Not true for Hetzner at all:
          there is no host, so there is no store, no shipper, and no MCP path to reach
          there, full stop — this is not "built but not running", it is "does not
          exist."

          The whole chain's payoff — a filter on one keyword field, request_id,
          returning one request's complete story, which is why ⑦ and ⑩-⑭ all exist to
          defend that one field — is realised for consumer (b) once those local operator
          steps are run. It remains entirely theoretical for Hetzner.
```

## Where request_id stops — nine places correlation breaks

`request_id` is the field the chain is built around, and the useful question about it is
not "where does it appear" but **what its absence means**. A line without `request_id` is
one of nine specific situations. Five are constraints — correct by construction, nothing
to fix. Four are gaps, and **two of those fire on every single request.**

> *Corrected 2026-12-16:* the first draft listed only categories 1-5 and stated the list
> was "complete as of bbce19b". Review found 6-9. The pattern was the predictable one —
> **every missed category is a line nobody writes on purpose**: framework output, panics,
> and contexts that get silently replaced. The loud ones, which are our own log calls, were
> the ones already known. An incomplete list here is worse than no list, because a reader
> uses it to decide whether to trust a `request_id` filter.

**The gaps, highest-volume first:**

**6. chi's own access log — every request, unstructured AND uncorrelated.**
`chimw.Logger` is registered at `router.go:95`, **before** `chimw.RequestID` (`:97`) and
`lgmw.RequestLogger` (`:98`). Two independent failures compound:
- chi's `DefaultLogger` holds **its own** `log.New(os.Stdout, ...)` instance
  (`chi/v5/middleware/logger.go:171`). `zap.RedirectStdLog` redirects only "the standard
  library's **package-global** logger" (`zap@v1.27.0/global.go`), so chi's instance is
  **not bridged**. These lines are plain text with ANSI colour codes, not ECS JSON.
- chi reads `GetReqID` when building its log entry, but `chimw.RequestID` has not run yet
  at `:95`, so the id would be empty even if it were bridged.

This is the highest-volume log line in the system and it satisfies neither ① nor ⑦. It is
also the one category that breaks step ⑱ outright: Vector's `parse_json` cannot parse it.
**Fixing it is a one-line move** — register `chimw.Logger` after `RequestLogger`, or drop
it entirely in favour of ⑧, which does the same job correctly.

**7. Panics — the event you most want correlated.** `chimw.Recoverer` (`router.go:96`)
calls `GetLogEntry(r)`, which is non-nil because `chimw.Logger` ran at `:95`, so it takes
the `logEntry.Panic(...)` branch and the stack is pretty-printed straight to
`os.Stderr` (`chi/v5/middleware/recoverer.go:32-37`, `:52-59`). It never touches zap, is
not JSON, is multi-line, and carries no `request_id`. A panic is invisible to a
`request_id` filter today.

**8. Work detached onto a fresh context.** `SyncService.TriggerSync`
(`application/service/sync_service.go:135-141`) spawns a goroutine and **replaces the
context**: `bgCtx := context.Background()`. It is called from the handler layer with
`r.Context()` (`handler/app.go:203`), so everything the resulting sync logs is
uncorrelated — *including*, via `sync_service.go:200`, the four category-1 domain lines
this document builds its centrepiece around. Same pattern at
`chat/modules/sync/executor.go:49,58`, inside a live `/api/v1/chat` request.
This is the subtlest of the nine: the ctx logger is not missing, it was **discarded two
frames up**, so the code reads as correctly threaded at the point of logging.

**9. `net/http`'s own request errors.** `cmd/server/main.go:1010-1016` builds the
`http.Server` with no `ErrorLog`, so connection-level errors (malformed requests, TLS
handshake failures, superfluous-WriteHeader warnings) go through the stdlib
package-global logger → bridged by ⑤ → ECS JSON, but with no ctx and so no `request_id`.
Genuinely request-associated lines with no correlation.

**The constraints, which need no fixing:**

1. **The domain layer, on purpose.** Four `log.Printf` lines in the ledger rebuild
   (`ledger_service.go:86,93,97,101`). The domain layer may not import zap, so these go
   through the stdlib bridge (⑤), which has no ctx and therefore no id. **These fire on
   every sync** — `RebuildFromTransactions` is called from
   `queue/processors/transaction_processor.go:131` and `application/service/sync_service.go:200` —
   so the blind spot sits in the most-travelled path in the product, and it covers exactly
   the step whose output the rest of the product is derived from.
2. **Before the logger exists.** `logging.go:26` warns about a bad `LOG_LEVEL` through the
   stdlib, because it runs while the logger is still being built.
3. **After the logger is gone.** `main.go:51`'s `log.Fatalf` runs after `logCleanup`
   has torn the logger down.
4. **Startup, where there is no request.** 93 `zap.L()` sites in `cmd/server/main.go`.
   Correct by construction: nothing correlates to a request that has not arrived.
5. **Functions that never had a ctx — plus two that had one and threw it away.**
   13 genuine ctx-less `zap.L()` sites outside `main.go`: `writeSSE`
   (`internal/chat/handler.go:343-346`), `ValidateHMAC`
   (`internal/application/service/webhook_service.go:113-125`), worker-pool shutdown
   (`internal/infrastructure/queue/worker.go:77`), the Shopify Partner and Mixpanel
   clients (4 each), and the dropped-audit-row error at
   `internal/revenue_api/infrastructure/persistence/audit_log_repository.go:83`, which
   fires from audit middleware **inside a live request**.
   Part of this category is a gap, not a constraint: `writeSSE` runs inside a live HTTP
   request and would carry the id if it took a ctx, so a chat-stream failure is invisible
   to a `request_id` filter today.

   *Corrected 2026-12-16 (twice over).* The first draft said "15 sites", which was a raw
   grep count including one **comment** (`logging.go:42`) and the chain's own `FromContext`
   fallback (`logging.go:71`) — 13 is the real number. It also enumerated only 11 of them.
   Worse, the category's own framing was wrong: `NoopEmailSender.Send`
   (`infrastructure/external/email_noop.go:20-23`) **takes `ctx` and discards it**
   (`_ context.Context`) before logging globally, called with the request ctx from
   `application/service/org_service.go:172`. That is a distinct and worse failure than
   "no ctx in the signature" — the correlation was available and was dropped — and the
   original taxonomy had no slot for it. This is the same defect this document accuses the
   runbook of: a count asserted flatly, and a category whose membership was never checked.

A tenth situation looks like these but is not: a sync job enqueued by the scheduler or
the crash-recovery path has an empty `payload.RequestID` (⑪), so `jobLogger` omits the
field. That is not lost correlation — there was no request. Those lines still carry
`job_id` and `app_id`, which is the correlation that applies to them.

**One more that is latent rather than live:** `internal/revenue_api/interfaces/http/router/router.go:32-47`
builds a complete second `chi.Mux` with `Logger`/`Recoverer`/`RequestID` and **no**
`RequestLogger`. Nothing imports it today — the Revenue API routes are mounted in the main
router (`router.go:541-556`), which does have `RequestLogger` — so it is dead code. It is
one `import` away from reintroducing category 6 wholesale.

**Two claims in `docs/LOGS_MCP_SETUP.md` are wrong on this point and this document
corrects them.** The runbook's Phase 4 says "only **two** deliberate stdlib `log` calls
remain" and describes `RedirectStdLog` as "a safety net for third-party libs, not a
crutch for our own code". The tree has **six** stdlib call sites, four of them ours, in
the domain layer — and they are there *because* of an architectural rule that is not
going to change, which makes the bridge a permanent, load-bearing part of our own logging
path rather than a leftover. The runbook's spirit is right (nothing is un-migrated by
neglect); its count and its characterisation of ⑤ are not.

## Detail

<details><summary>② — why ECS and not zap's default field names</summary>

zap's defaults (`ts`, `level`, `msg`, `caller`) are fine for human reading and wrong for
an Elasticsearch index template, which expects `@timestamp`, `log.level`, `message`.
Choosing the encoder at step ② rather than translating later in the shipper (⑱) means the
field contract lives in Go, next to the code that emits it, and the shipper stays a dumb
pipe. The cost is the `ecszap` dependency and its lag behind zap releases.

The practical consequence for a reader of ⑰: the index template's typed fields are a
restatement of what this encoder already emits. If the two ever disagree, the encoder is
the source of truth and the template is the thing to fix.
</details>

<details><summary>⑤ — what RedirectStdLog bought, and what it still costs</summary>

At inventory the backend had roughly 376 `log.Printf`/`Println` sites and no structured
logger (the runbook's own figure is "~376, approx., grep-counted" — treat it as an order
of magnitude, not a count). `RedirectStdLog` meant **our** stdlib calls emitted ECS JSON
the moment `Init` ran, so the store in ⑯ could have been stood up before a single call
site was converted. The conversion then happened opportunistically, hot paths first:
processors, then 117 handler sites across 32 files, then everything else.

The bridge is narrower than "the stdlib logger" suggests: it replaces the output of the
`log` package's **package-global** logger only. Any dependency that constructs its own
`log.New(...)` keeps writing wherever it was pointed — which is exactly how chi's access
log escapes the whole chain (centrepiece category 6).

The permanent cost is that a bridged line has no ctx, so it can carry none of ⑦/⑨/⑫'s
fields — which is exactly why the domain-layer lines in ⑮ are blind. The bridge converts
*format* for free and *correlation* not at all. A remembered version of this system that
says "RedirectStdLog made the old lines structured" is true and drops the qualifier that
matters.
</details>

<details><summary>⑦ and ⑩ — why the id exists twice on the same ctx</summary>

`RequestLogger` puts two things on the context: a `*zap.Logger` already carrying
`request_id` (⑥/⑦), and the bare string under a separate key (⑩). The duplication is
deliberate. A handler wants the first — it logs and the field is there. The sync enqueuer
wants the second, because it is not logging the id, it is *persisting* it onto a job
payload, and `queue_sync_service` sits in the application layer where importing chi to
call `chimw.GetReqID` would invert the dependency rule.

So the two forms answer two different needs: formatting versus transport. Collapsing them
would make the application layer either import a web framework or dig a field back out of
a logger.
</details>

<details><summary>⑪ and ⑬ — the id has to be data to cross Redis</summary>

A context does not serialise. The moment work is handed to a queue, anything that must
survive has to be a field on the payload, which is why `SyncJobPayload.RequestID` exists
at all and why it is `omitempty`. `FullSyncProcessor` then copies it onto each child
payload it enqueues (three sites), so a full sync's transaction/snapshot/status children
share the originating request's id rather than starting fresh stories.

Two tests pin the behaviour either side of the empty case:
`TestJobLogger_IncludesRequestID` and the assertion in `logging_test.go:52` that the
field is absent — not empty — when the payload has none.
</details>

<details><summary>⑭ — what "zero zap.L() in handlers" is actually a claim about</summary>

The guarantee is scoped to one package. It was not free: the shared helpers the handlers
call (`writeXRepoError`, the CSV writers, several `buildX` functions) had to take `ctx`,
because a handler that logs correctly but calls a helper that logs globally still drops
the id on the lines that matter most — the error ones.

State it as what it means, not as a count: **within the handler package, filtering by
`request_id` returns every line that package emitted for that request.** Review tried to
falsify that sentence and could not — no `zap.L()`, no injected loggers, no stdlib `log`,
no `context.Background()`, and the four goroutines in `mobile_reviews_handler.go:96,100,124,125`
all carry `r.Context()` under a `wg.Wait()`.

**But read the scope carefully, because it is narrower than it sounds.** The guarantee is
about *which package emitted the line*, not about *the request* — and a reader filtering
by `request_id` cares about the request. One frame outside the package the correlation
routinely dies: `handler/app.go:203` → `sync_service.go:137` (category 8),
`org_service.go:172` → `email_noop.go:21` (category 5), audit middleware →
`audit_log_repository.go:83` (category 5). A true sentence placed where it reassures past
its own scope is the failure mode this document is supposed to avoid.

*Corrected 2026-12-16:* this block previously promised "the count of remaining global
sites elsewhere will drift; that sentence will not" — and the draft then hard-coded that
drifting count twice anyway (in ⑭ and in centrepiece category 5), getting it wrong both
times. The principle was right and unheeded by its own author.
</details>

<details><summary>①-⑩ — why the cited line spans overlap, and what that means for the ordering claim</summary>

A derivation claims each step depends only on earlier ones. That claim is about
**dependency**, not about commit history, and in this system several steps shipped as one
unit — so their citations overlap. Stated plainly so no reader mistakes the chain for a
sequence of commits:

- ① cites `logging.go:19-40`, which **contains** ②'s ADD (`:30`, the `ecszap` core) and
  ④'s (`:24-29`). There is no state of this repo where ①'s logger exists without the ECS
  core — ① is the constructor, ② and ④ are refinements *inside* it.
- ③ and ④ cite `cmd/server/main.go:47` and `:74`, and `:74` is a call to `Init`, which is
  ⑤'s ADD. The dependency still runs the right way (⑤ does not need ③ or ④), but the
  *call site* that proves ③ and ④ is introduced by ⑤.
- ⑦ cites `request_logger.go:16-26`, whose line 23 is ⑩'s ADD.

None of these is a forward dependency — no step needs a later step to *work*. They are
citation-span overlaps, and pretending otherwise by narrowing the spans would make the
citations less useful. *Noted 2026-12-16 after review flagged them as forward references.*
</details>

<details><summary>⑯ — why a store this small, and what it is capped against</summary>

Single node, 512 MB heap, 1200 MB `mem_limit`. (The `replicas: 0` and the 15-day
retention are **⑰'s**, specified only in `docs/LOGS_MCP_SETUP.md:61-85` — nothing in the
compose file sets either. *Corrected 2026-12-16:* an earlier draft listed all four as
properties of ⑯, folding unbuilt facts into a description of what is built.) Not because
this is good Elasticsearch practice but because the box is shared with another product
(checkoutmate) and had already needed disk-hygiene rules (ADR-049: prune build cache and
dangling images on every deploy). A log store on a shared box is a disk-exhaustion risk
aimed at someone else's product as much as your own, which is why ⑰'s retention cliff is
ordered before ⑱'s shipper rather than after it.

The binding to `127.0.0.1:9200` rather than `0.0.0.0` is the security boundary the whole
of ⑱ is built on: there is no open port, so access is an SSH tunnel plus a read-only key,
and TLS can stay off inside the loopback.

**Deployment status, stated plainly:** this service has never run. The commit exists on
`feat/logs-mcp-phase1` (PR #108, open). It was written on 2026-09-27, hours before the
Hetzner host it was going to run on was lost — see `docs/DISASTER_RECOVERY.md`. Steps
⑯-⑱ are blocked on a host existing, not on the work being unclear.
</details>

## What is a choice, not a consequence

A derivation argues that each part is *forced* by the one before it. Four of this chain's
ADDs are not forced — they name a product where the need permits several — and saying so
is the difference between a dependency argument and a post-hoc justification.

*Added 2026-12-16, after review asked whether the chain explains why zap, ES, Vector and
the tunnel are needed. It did not; the needs were written narrowly enough to make four
decisions look inevitable.*

| Step | Named | What the need actually permits | Real reason |
|---|---|---|---|
| ① | zap | Go 1.25 ships `log/slog` in the stdlib, zero deps (`go.mod:3`; slog unused here) | Familiar default + parity with `zoko-logs` — **ADR-050** |
| ② | ecszap / ECS | Any encoder matching the chosen store's schema | Follows from ⑯ — **ADR-050** |
| ⑯ | Elasticsearch | Loki, ClickHouse, logrotate + off-box copy | Parity with the `zoko-logs` stack already running on this machine — familiarity + a working MCP server — **ADR-051** |
| ⑱ | Vector; SSH tunnel | Filebeat / Fluent Bit / Promtail; Tailscale / WireGuard | Same parity reason; tunnel forced by "add no new daemon to the shared box" — **ADR-051** |

*Updated 2026-12-29:* the local rehearsal's analogue of ⑱ (`scripts/logs-mcp-local`)
skips the SSH tunnel deliberately, not as a relaxation of the loopback-only rule —
ES is already bound to `127.0.0.1` on the same machine that runs Claude, so there is
no network hop for a tunnel to secure. The tunnel is still the right call for Hetzner,
where ES and the MCP client are on different hosts. Recorded as **ADR-085**, which also
records the broader local-first decision this whole update is about.

Genuinely forced, by contrast: ⑥, ⑦, ⑩, ⑪ and ⑬ (nothing but a payload field carries an id
across a queue) and ⑰'s ordering (forced by how ES dynamic mapping works).

**The finding this exposed was bigger than the document.** `DECISIONS.md` ran to ADR-049
with **no ADR for logging or observability at all** — not zap, not ecszap, not
Elasticsearch. The entire written rationale was one line in a runbook. Now recorded:

- **ADR-050** — structured logging library + encoder (zap + ecszap).
- **ADR-051** — log store, shipper, access path (single-node ES + Vector + MCP over SSH).

Both record the same honest answer, confirmed by the author on 2026-12-16: **the stack was
chosen for parity with the `zoko-logs` setup already running on this machine, and the
alternatives were not evaluated.** That is a legitimate decision — operational familiarity
is a real engineering input — and writing it down tells a future reader exactly how much
weight it can bear. In particular, `log/slog` has **no recorded counter-argument**, so
"why not the stdlib" is an open question, not a settled one.

Treat the four rows above as **choices made for familiarity**, not as conclusions this
chain established. Do not reconstruct reasoning from the code: the code shows what was
chosen, never why.

## The reusable core = 7 pieces

Strip the product out and this is the shape, liftable into any service in any language:

1. **One logger built in one place**, with the encoder chosen to match the schema of the
   store you intend to search — not the logger's defaults. Choose it on day one; it is
   cheap now and a reindex later.
2. **Service identity attached once** at construction (`service.name`, `service.version`),
   never at call sites.
3. **Level from the environment**, and a *loud* complaint when the level is unparseable.
   A silent fallback to info during an incident is the failure mode.
4. **A bridge from the language's default logger into the structured one**, so existing
   call sites emit the new format before anyone converts them. This decouples "we have
   structured logs" from "we have converted the codebase" — but know that it carries
   format, not correlation.
5. **A request-scoped logger carried on the request context**, so depth in the call stack
   costs nothing. Enrich it in layers as identity is established: correlation id at the
   edge, tenant identity after authorisation.
6. **The correlation id in two forms** — bound into the logger for anyone who logs, and
   available as a bare framework-neutral value for anyone who must transport it. Inner
   layers must never import the web framework to get it.
7. **The id as a payload field across every async boundary**, propagated to child jobs,
   absent rather than empty when there was no originating request. A context does not
   survive a queue; a field does.

The two ordering rules worth copying verbatim: **retention and mappings before the first
document**, and **the shipper last** — a store with no retention policy and a live
shipper is a disk-exhaustion incident with a timer on it.

The honest trade to copy with it: a layered architecture that forbids the domain from
importing a logger buys purity and pays for it in correlation. Decide that deliberately
and write down where the blind spots are, as the centrepiece above does, rather than
discovering them mid-incident.

## What this does not include

- **Metrics and traces.** This is logs only. No Prometheus, no OpenTelemetry, no spans.
  `request_id` is a correlation id, not a trace id, and nothing propagates it to an
  external service or accepts an inbound `traceparent`.
- **Alerting.** Nothing watches these logs. There is no rule that fires on an error rate,
  a sync `partial_failure`, or the 503 repo-error signature. The runbook's closing
  section anticipates a `/debug-ledgerguard` skill capturing query recipes after the
  first real debugging session; that session has not happened.
- **Frontend logs.** `frontend-flutter` is outside this chain entirely. Mixpanel analytics
  exists separately and is not part of this pipeline.
- **The audit log.** `audit_logs` is a product feature with its own retention
  (`AUDIT_RETENTION_DAYS`, default 0 = keep forever) and its own GDPR exposure — it
  stores request IPs. It is a database table, not a log stream, and the 15-day ILM cliff
  in ⑰ has nothing to do with it. Do not conflate them when reasoning about retention
  commitments.
- **Log-based access control.** The read-only ES key in ⑱ scopes to indices, not to
  tenants. Anyone who can query the store can read every org's lines; `org_id` is a filter
  for convenience, not an isolation boundary.
- **PII review of log contents.** Nothing audits what gets written into `message` fields
  or structured values. *Corrected 2026-12-16 — this is not a future risk, it is current
  behaviour:* **three sites already log plaintext email addresses** —
  `application/service/org_service.go:173`, `interfaces/http/middleware/auth.go:115` (which
  also logs `firebase_uid`), and `infrastructure/external/email_noop.go:21`
  (`zap.String("to", msg.To)`). Combined with the index-not-tenant scoping above, shipping
  ⑱ as specified turns the log store into a searchable email index. Decide before it ships.
  *Updated 2026-12-29:* this stopped being hypothetical for "ships" the moment the local
  rehearsal merged. Once an operator runs the steps in docs/LOGS_MCP_SETUP.md's Local
  rehearsal section, those three sites' output becomes searchable in a real ES index on
  this machine today — not in some future Hetzner store. Nothing about the local build
  reviews or redacts them first.
- **Any of ⑯-⑱ working, on Hetzner.** There is no Hetzner log store running, nothing
  shipping to one there, and no MCP connection to it — because there is no Hetzner host
  at all right now. *Updated 2026-12-29:* this is no longer true of the whole chain.
  Locally, ⑯-⑱ are now built and merged (`3a53721`) and are one set of manual operator
  steps away from actually running — see the CONSUMER line above for exactly what that
  local build does and does not prove by itself.
