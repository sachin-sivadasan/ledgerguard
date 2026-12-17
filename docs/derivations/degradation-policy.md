# Degradation policy

Verified against ledgerguard@7ba3f53, 2026-12-17.
Review round 1 folded in 2026-12-17. It changed one conclusion: ⑫ no longer claims that a
missing Firebase Messaging credential kills the process. `3c81394` (2026-12-16) had already
wrapped each scheduler tick in `logging.Recover`, so the failure is a silently-skipped daily
summary plus one unalerted Error line. Twelve corrections in all, each dated in the step or
note it belongs to; two of them (③, ⑫) are cases where the evidence against the draft was
already inside the draft or already inside the tree.

**This chain explains why a missing environment variable on this backend deletes API
surface instead of refusing to boot, why nothing — not a log line, not `/health`, not the
container healthcheck — tells an operator that it happened, and why the resulting 404s
arrive in the client as an invitation to connect a Shopify app.** The slab runs from the
first line of the composition root to the pixel. If you read one section, read *Seven ways to
be missing, and what each looks like to a partner*.

This chain does not re-derive the error/empty/unavailable widget ladder from the freshness
angle — `freshness-and-refresh.md` ⑯ and its closing section cover what a partner sees when
data is merely *old*. Here the question is what they see when a dependency is *gone*. It
also depends on `auth-and-tenancy.md` for the 404-not-403 rule, which is a different 404
from the one this document is about.

```
① WANT: an operator brings the server up on a box where Postgres is not ready yet
        └─ need: a failure to open the database must be survivable, so the rest of run()
                 has to be able to proceed with no database at all
           ⟹ ADD: the warn-and-continue branch — zap.L().Warn, then db = nil, and run()
                  keeps going
                  backend/cmd/server/main.go:83-87
                  ⚠ CHOICE, not forced: run() could have returned the error, which main()
                    already turns into log.Fatalf (main.go:50-52) — one line, and the box
                    never serves a half-system. Reason unrecorded. The branch is in the
                    repo's FIRST backend commit, 3f2b939 ("initialize Go backend with Clean
                    Architecture"), whose body does not mention it; no ADR, no entry in
                    DECISIONS.md, IMPLEMENTATION_LOG.md or future.md covers it. A
                    scaffolding convenience became the policy.
                  ⚠ Mostly unreachable as written. pgxpool.NewWithConfig does not connect:
                    it starts a goroutine and returns the pool (pgxpool/pool.go, the
                    "go func(){ createIdleResources … }" tail of NewWithConfig). Only an
                    UNPARSEABLE DSN errors. The DSN is fmt.Sprintf'd from defaults
                    (config.go:322-327), so it parses unless a password carries a URL
                    metacharacter. A Postgres that is simply down leaves db NON-nil and
                    every repository call failing at request time instead.

② WANT: no handler is ever built over a repository that cannot work
        └─ need: repositories must be all-present or all-absent as one unit, keyed on the
                 same nil the database left behind
           ⟹ ADD: the if db != nil blocks that construct every repository and otherwise
                  leave each one nil — ten such blocks, 28 NewPostgres* constructions
                  backend/cmd/server/main.go:168 (the fourteen shared repos), :325, :504,
                  :540, :557, :598, :606, :615, :670, :698
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft called this
                    "the single if db != nil block that constructs all fourteen
                    repositories" and said one nil "fans out to fourteen". main.go:168 is
                    only the first of ten; nine more db-gated blocks construct repositories
                    inline at the point of use (revenue, mobile links, API keys, the four
                    Revenue API read-model repos, user prefs, notification prefs, device
                    tokens, daily insights, and the five organization repos). The fan-out
                    is 28, not 14.
                  ⚠ This is what makes ① a POLICY rather than one branch: one nil at the
                    top reaches every persistence adapter in the program.

③ WANT: a handler that needs four repositories must not be constructed with three
        └─ need: a per-handler precondition expressed at its construction site
           ⟹ ADD: the if <repoA> != nil && <repoB> != nil { xHandler = New…() } idiom,
                  repeated down the composition root — 54 handler variables declared with
                  var, 53 of which can really stay nil
                  backend/cmd/server/main.go:225-229 (appHandler), :254 (syncService),
                  :383-386 (revenueAtRiskHandler), :853 (chat + GraphQL)
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft said "exactly
                    two handlers are built unconditionally" and "54 declared nil and
                    conditionally filled". It is THREE and 53. metricsHandler is assigned
                    in BOTH arms of main.go:233-243 — :236 with an aggregator, :241
                    without — so it is never nil, and the cfg.MetricsHandler != nil tests
                    at router.go:200 and :223 can never fail. The falsifying evidence was
                    already in this document: row 7 of the centrepiece says trendProvider
                    is nil "exactly when main.go:241 takes the no-aggregator fallback",
                    which is a branch that still produces a handler.
                  ⚠ The three unconditional handlers: healthHandler and meHandler
                    (main.go:196-197) and metricsHandler (:233-243).
                  ⚠ Each successful construction logs "<X> handler initialized" at Info.
                    There are 50 such lines; 49 are per-handler (:588 is shared across
                    three Revenue API handlers) and 48 can fire in one boot, since :238
                    and :242 are the two arms of one if/else.
                    Corrected 2026-12-17 (review round 1): an earlier draft said 54.
                  ⚠ At least six handlers log nothing of their own and so cannot be missed
                    even in principle: logoutHandler (main.go:198-200), orgAuditHandler
                    (:713, covered by "Organization handler initialized" at :717),
                    subscriptionStatusHandler / usageStatusHandler /
                    revenueAPIGraphQLHandler (:566-568, covered by :588) and
                    queueSyncHandler (:826, covered by "Queue-based sync system
                    initialized" at :833).
                  ⚠ A handler that is NOT built logs nothing. The evidence an operator has
                    is a line that is absent from a wall of 48.

④ WANT: the router must not register a route onto a handler pointer that is nil
        └─ need: route registration conditional on the handler existing
           ⟹ ADD: the != nil guards wrapping every route group in router.New — 89 nil
                  tests across 71 lines
                  backend/internal/interfaces/http/router/router.go:110, :121, :126, :137,
                  :200, :209, :230, :279, :482, :492, :503, :524, :540, :568 (and the rest)
                  ⚠ Six of the 89 are dead: every if cfg.OrgContextMW != nil
                    (router.go:181, :190, :202, :212, :440, :485). OrgContextMW is nil only
                    when db or userRepo is nil (main.go:698), and that same condition nils
                    every handler those branches sit inside. The fallback they guard — an
                    org-scoped route registered WITHOUT org scoping — cannot be reached.
                  ⚠ One route is registered with no guard at all: r.Get("/health", …) at
                    router.go:107. Safe only because ③ builds healthHandler unconditionally.

⑤ WANT: a client that calls a feature whose subsystem is absent is told so
        └─ need: a response that distinguishes "this deployment has no such subsystem" from
                 "no such URL"
           ⟹ ADD (not built): there is none. An unregistered route falls through to chi's
                  default NotFound — 404, body "404 page not found", no JSON envelope.
                  Nothing in router.go registers a 501 or a configuration-state response;
                  grep for StatusNotImplemented across backend/ returns nothing.
                  ⚠ So the answer to "404, 503, or a route that is not there?" is: a route
                    that is not there, which is indistinguishable from 404.

⑥ WANT: the operator runs the server before wiring Firebase
        └─ need: the auth middleware itself must be optional, since it cannot verify a
                 token without a Firebase client
           ⟹ ADD: authMW left nil unless firebaseAuth AND userRepo both exist
                  backend/cmd/server/main.go:110-116 (the service), :894-904 (the middleware)
                  ⚠ This is the largest single deletion in the system. 115 of the 133 route
                    registrations in router.go sit under a group or a With() that names
                    cfg.AuthMW. The 18 that survive are
                    /health (:107), the five Shopify webhooks (:112-116), the Razorpay
                    webhook (:122), /api/v1/tiers (:478), the seven Revenue API routes
                    (:551-561) and the three /api/v1/internal routes (:574, :575, :580).
                    Seven of those 18 demand a Revenue API key and three an internal key,
                    so "unauthenticated" means only "not Firebase-authenticated": four are
                    genuinely open (/health, /tiers and the two webhook groups validate by
                    HMAC).
                  ⚠ This one DOES warn when absent: an empty credentials file falls through
                    to application-default credentials, app.Auth(ctx) fails, and
                    main.go:112-113 logs "Firebase Auth not configured" plus
                    "Authentication will not work without Firebase configuration"
                    (firebase_auth.go:25-39).

⑦ WANT: the operator runs the server before minting an encryption key
        └─ need: anything that reads or writes a Partner API token must be absent, because
                 the token is stored encrypted
           ⟹ ADD: encryptor left nil unless ENCRYPTION_MASTER_KEY is non-empty, and
                  appHandler / syncService / manualTokenHandler each gated on it
                  backend/cmd/server/main.go:132-139, :204, :225, :254
                  ⚠ Absence is SILENT. The guard is if cfg.Encryption.MasterKey != ""
                    (:132) — an empty key never reaches NewAESEncryptor, so the Warn at
                    :135 fires only for a key that is present and malformed.
                  ⚠ What disappears: the whole /api/v1/apps subtree (router.go:210-419 —
                    56 registrations, every report included), /api/v1/sync and the five
                    queue routes nested under it (:482-499), the manual-token routes
                    (:188-196) and two of the three /internal routes (:574-575, which hang
                    off the same SyncHandler).
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft listed what
                    remains as "/me, preferences, devices, /orgs, /billing, /api-keys,
                    /admin", which reads exhaustive and is not. The full set of survivors
                    is those seven plus /auth/logout (:143),
                    /users/notification-preferences ×2 (:163-164),
                    /integrations/shopify/status (:184), /metrics/aggregate (:205),
                    /tiers (:478), /chat and /chat/modules (:506-508), the seven Revenue
                    API routes (:551-561), /internal/sync/daily-catchup (:580) and, outside
                    /api/v1 entirely, /health, /graphql and the six webhooks.
                  ⚠ A partner hitting that deployment gets a 404 on GET /api/v1/apps. See
                    ㉓ for what that renders as.

⑧ WANT: sync work survives a restart, so it runs through a queue rather than in-process
        └─ need: Redis must exist for the queue, and the whole queue subsystem must be
                 skippable when it does not
           ⟹ ADD: redisClient left nil, and the entire queue block — lock manager,
                  processors, two worker pools, recovery, QueueSyncHandler, the daily
                  catch-up scheduler — gated on it
                  backend/cmd/server/main.go:143-150, :749-834
                  ⚠ Absence is silent in the same way: the outer guard is
                    cfg.Queue.Enabled && cfg.Redis.Addr != "" (:143), so an unset
                    REDIS_ADDR produces no log at all. A SET address that will not dial
                    does warn (:146-147).
                  ⚠ This subsystem is the ONE exception to the whole policy, and it is
                    worth reading as the counterexample: main.go:296-297 logs
                    "Sync scheduler skipped — queue enabled but Redis unavailable; no
                    background sync will run". That is the only line in the 1072-line
                    composition root that names the user-visible consequence of a missing
                    dependency rather than the missing dependency itself.
                  ⚠ What disappears: the five queue routes nested under /sync
                    (router.go:493-497 — /sync/enqueue/{appID} plus the four /sync/jobs
                    routes) and, per that log line, all background syncing. /sync itself
                    survives, since syncHandler needs no Redis. Also lost: the daily
                    catch-up scheduler, which makes admin.go:201 one of only two reachable
                    "not configured" 503s in the system — and the one whose nilling
                    dependency (Redis) differs from the one gating its route (Postgres),
                    which is precisely why it can fire (centrepiece row 7).

⑨ WANT: the product can be run by someone with no Razorpay account
        └─ need: the billing service and its webhook must be absent rather than
                 half-configured
           ⟹ ADD: billingHandler built only when RAZORPAY_KEY_ID is non-empty — and when
                  billingSubRepo and userRepo exist, so it needs the database too
                  backend/cmd/server/main.go:678-691
                  ⚠ The ONLY optional subsystem in this chain whose optionality has a
                    recorded reason: DECISIONS.md:452, ADR-020 §5 — "Billing routes are
                    optional — server starts gracefully without Razorpay config." It
                    records the what, not why silence was chosen over a startup check.
                  ⚠ What disappears: /webhooks/razorpay (router.go:122) and the two
                    /api/v1/billing routes (:426-427).

⑩ WANT: service-to-service callers are rejected when no shared key is configured
        └─ need: the internal route group must not exist without a key
           ⟹ ADD: internalMW built only when INTERNAL_KEY is non-empty, and the whole
                  /api/v1/internal group gated on the middleware
                  backend/cmd/server/main.go:911-915, router.go:568
                  ⚠ Dead path: InternalKeyMiddleware.Authenticate opens with
                    if m.internalKey == "" → 503 "internal key not configured"
                    (auth.go:189-191). The middleware is only ever constructed with a
                    non-empty key, so that 503 is unreachable. It is the system's one
                    attempt at "tell the caller the subsystem is unconfigured", and the
                    guard above it makes sure no caller ever sees it.

⑪ WANT: the AI chat answers a caller honestly when no model key is set
        └─ need: a signal at request time rather than at wiring time
           ⟹ ADD: the chat routes stay registered with an empty provider registry, and
                  HandleChat answers 503 "AI provider not configured"
                  backend/cmd/server/main.go:881-888 (registry built either way),
                  backend/internal/chat/handler.go:88-91
                  ⚠ CHOICE, not forced: the other nine subsystems of ① delete their
                    routes; this one keeps them and answers. Reason unrecorded — no ADR,
                    no commit body. It is the behaviour the rest of the chain should
                    arguably have.
                  ⚠ It is not unique, only the clearest. Nine more sites answer
                    "<thing> not configured" with a 503 instead of vanishing — see row 7 of
                    the centrepiece table — but eight of those nine are unreachable, leaving
                    admin.go:201 as the only other live one. The pattern was never
                    generalised to a missing SUBSYSTEM, only to a missing collaborator
                    inside a handler that exists — and a collaborator nil'd by the same
                    dependency that gates the route cannot be reported at all.
                  ⚠ Two caveats. It writes with http.Error, so the body is text/plain and
                    not the {error:{code,message}} envelope every other handler uses
                    (handler.go:72, :78, :83, :90, :97 — the only five http.Error calls in
                    internal/). And frontend-flutter has no chat client at all (grep for
                    "api/v1/chat" under frontend-flutter/lib returns nothing; the chat UI
                    lives in the retired Bloc app), so no human has ever seen this 503.
                  ⚠ Recorded correctly: docs/designs/02-ai-chat.md:45 lists this row.

⑫ WANT: push notifications are simply not sent when Firebase Messaging is unavailable
        └─ need: the notification service must tolerate a nil push provider
           ⟹ ADD: a nil PushNotificationProvider interface passed into NewNotificationService
                  backend/cmd/server/main.go:619-628
                  ⚠ CHOICE, not forced, and WRONG: NotificationService never checks it.
                    pushToTokens calls s.pushProvider.SendPush directly
                    (notification_service.go:203). A method call on a nil interface panics.
                    The alternative was already in hand twice in the same file — the Noop
                    tracker (main.go:191) and NewNoopEmailSender (main.go:710). Reason
                    unrecorded.
                  ⚠ Reachable. The live scenario is a credentials file that Auth accepts
                    and Messaging rejects (main.go:120-127): auth works, POST
                    /api/v1/devices works, tokens accumulate, and at the daily-summary hour
                    NotificationScheduler calls SendDailySummary
                    (notification_scheduler.go:145) → pushToTokens → panic.
                  ⚠ The residual finding, and it is a degradation finding rather than an
                    availability one: the panic is CONTAINED. notification_scheduler.go
                    wraps each tick in defer logging.Recover(ctx, "notification-scheduler-tick")
                    (:62-67), so the schedule survives and the outcome is: no push went
                    out, one structured Error line "panic recovered in goroutine" carrying
                    goroutine/panic/stack (logging/recover.go:35-39), and nothing else.
                    There is no alerting on that line (same gap docs/designs/15-auth.md:53
                    records for the auth path), so a deployment can silently send zero
                    push notifications for as long as the credential is wrong — with
                    /health green throughout (⑭).
                  ⚠ Corrected 2026-12-17 (review round 1). An earlier version of this step
                    said the scheduler "is started with a bare go s.run(ctx) and no recover
                    … so the panic kills the process", and added that the non-recovery
                    reasoning at main.go:1018-1021 "is recorded for the one goroutine that
                    was thought about and absent for this one". Both halves were false when
                    written. Recovery had already landed in 3c81394, "fix(reliability):
                    recover the 12 goroutines the first pass missed" (2026-12-16, an
                    ancestor of this document's 7ba3f53), which brought the backend to 23
                    logging.Recover sites — so the repository was a day ahead of the draft,
                    not changing under it. The draft missed it for a mechanical reason worth
                    recording: the greps were "recover()" and "go func", and the code reads
                    "defer logging.Recover(ctx, …)" inside "tick := func()". Neither pattern
                    matches, and a file that HAS recovery looked exactly like one that does
                    not. The reasoning is likewise recorded twice over — the per-iteration
                    choice at notification_scheduler.go:62-63 ("a recover at the top of
                    run() would RETURN, silently ending the schedule after one panic") and
                    the policy in logging/recover.go:11-29 ("HTTP recovery middleware does
                    NOT cover goroutines it did not spawn … an availability bug wearing a
                    logging bug's clothes").

⑬ WANT: analytics are optional without any call site knowing
        └─ need: a substitute object that satisfies the same interface and does nothing
           ⟹ ADD: NewNoopTracker, selected when MIXPANEL_TOKEN is empty
                  backend/cmd/server/main.go:187-193
                  ⚠ The only optional dependency in the system handled by a null object
                    rather than a nil. It logs its own absence at Info ("Event tracker:
                    noop (MIXPANEL_TOKEN not set)", :192) — the one place a missing env
                    var produces a line that NAMES the variable.

⑭ WANT: an operator or a container runtime can ask whether this process is working
        └─ need: an endpoint that is always present and asserts something about the
                 process's dependencies
           ⟹ ADD: GET /health → HealthHandler.Health, registered unguarded
                  backend/internal/interfaces/http/handler/health.go:36-78, router.go:107
                  ⚠ What it actually asserts, exhaustively: (a) if the DB field is non-nil,
                    Pool.Ping within 5s (:43-50) and, because *PostgresDB also implements
                    SchemaChecker, that schema_migrations is readable and not dirty
                    (:57-71); failure of either gives 503 and status "degraded".
                    (b) Nothing else. Firebase, Redis, the encryptor, the worker pools, the
                    schedulers, the Shopify client, OpenAI, Razorpay, and whether ANY of
                    the 56 handlers was constructed are all unexamined.
                  ⚠ A server with no auth middleware and eighteen reachable routes answers
                    {"status":"ok","database":"connected","schema":"migrated (vN)"} with
                    HTTP 200.

⑮ WANT: /health's "no database" answer is truthful
        └─ need: the handler's nil check must see the nil that main.go produced
           ⟹ ADD (built, and inverted): the h.db != nil check at health.go:43, whose false
                  branch reports {"status":"ok","database":"not configured"} at :37-40
                  ⚠ DEAD AND HARMFUL. main.go:196 passes a *persistence.PostgresDB into the
                    DBChecker interface parameter. A nil *PostgresDB in an interface is a
                    NON-nil interface, so h.db != nil is true, and Ping dereferences
                    db.Pool on a nil receiver (postgres.go:34-36) → panic → caught by
                    chimw.Recoverer (router.go:95) → HTTP 500 with an empty body. The
                    "not configured" string cannot be produced by this binary.
                  ⚠ The trap is known elsewhere in the same file: main.go:350-355 carries
                    the comment "Guard against a typed-nil interface: only pass the event
                    repo when it was actually constructed, so the handler's nil check
                    behaves". It was applied to appEventRepo and not to db.
                  ⚠ A green test covers the dead branch: health_test.go:139 calls
                    NewHealthHandler(nil) with an untyped nil literal, which really does
                    make the interface nil, and asserts "not configured" at :159-161. The
                    test passes and proves nothing about the wiring in main.go.
                  ⚠ Consequence for the operator: deploy/cohost/docker-compose.cohost.yml:95-96
                    is wget -qO- http://localhost:8080/health, so a 500 marks the container
                    unhealthy — but restart: unless-stopped (:49) does not act on
                    unhealthy, so nothing happens except a status word in docker ps.

⑯ WANT: the operator is warned at boot about a critical value they forgot
        └─ need: a startup pass over the loaded config that names each missing value
           ⟹ ADD (written, never called): Config.Validate() returning five named warnings
                  and Config.HasCriticalWarnings() over
                  {database.password, firebase.credentials_file, encryption.master_key}
                  backend/internal/infrastructure/config/config.go:337-384, :387-400
                  ⚠ Zero WIRED callers. grep -rn "Validate()\|HasCriticalWarnings" over
                    the whole Go tree matches three lines, all inside config.go: the two
                    definitions and config.go:394, where HasCriticalWarnings calls
                    Validate. Nothing in main.go, nothing in config_test.go, nothing
                    anywhere else calls either one.
                    Corrected 2026-12-17 (review round 1): an earlier draft said the grep
                    "matches only the definitions". The finding is unchanged; the
                    enumeration was wrong.
                  ⚠ Recorded and WRONG: future.md:129 lists "Config validation | 2026-03-01
                    | Added Validate() and HasCriticalWarnings() to config.go" under
                    "## Completed". It was written and never wired, and the tracker has
                    said otherwise for nine months.
                  ⚠ config.Load itself validates nothing: it fills defaults, optionally
                    reads a YAML file, applies env overrides, and returns (config.go:115-162).
                    The only error it can return is a missing or unparseable config FILE.

⑰ WANT: a deploy that forgot a required secret fails before it serves traffic
        └─ need: the thing that starts the container must refuse when a variable is empty
           ⟹ ADD: compose's fail-fast ${VAR:?msg} form — used twice
                  deploy/cohost/docker-compose.cohost.yml:16 (DB_PASSWORD),
                  :33 (REDIS_PASSWORD)
                  ⚠ Twenty-one distinct variables are interpolated in that file. Thirteen
                    appear in the bare ${VAR} form, which substitutes empty and starts
                    anyway; two of those thirteen (DB_PASSWORD, REDIS_PASSWORD) also appear
                    in the fail-fast form above, leaving ELEVEN that are only ever
                    substituted silently: ENCRYPTION_MASTER_KEY (:74), INTERNAL_KEY (:54),
                    OPENAI_API_KEY (:75), the five RAZORPAY_* (:77-81), SHOPIFY_CLIENT_ID,
                    SHOPIFY_CLIENT_SECRET and SHOPIFY_PARTNER_API_URL. The remaining eight
                    carry ${VAR:-default} fallbacks (DB_NAME, DB_USER, OPENAI_MODEL, the
                    three QUEUE_*, SHOPIFY_REDIRECT_URI, SHOPIFY_SCOPES).
                    Corrected 2026-12-17 (review round 1): an earlier draft said thirteen
                    variables were interpolated, which was the count of bare ones, not of
                    all of them.
                  ⚠ So the deployment-level restatement of this whole chain is one line:
                    ENCRYPTION_MASTER_KEY missing from .env → compose starts → ⑦ fires →
                    the entire /api/v1/apps tree is absent → the client shows an onboarding
                    prompt. Nothing between those steps emits an error.

⑱ WANT: a client can tell "you have no such thing" from "we are broken"
        └─ need: distinct status codes, and a way for a handler to know which it is
                 holding, since a repository returns a plain error for both
           ⟹ ADD: sentinel errors at the persistence boundary — ErrPartnerAccountNotFound
                  and ErrAppNotFound — plus isNotFoundError matching them with errors.Is
                  backend/internal/infrastructure/persistence/partner_account_repository.go:14,
                  backend/internal/infrastructure/persistence/app_repository.go:14,
                  backend/internal/interfaces/http/handler/app_lookup.go:99-103
                  ⚠ Reason recorded, fully and correctly: ADR-042 (DECISIONS.md:901-927) and
                    IMPLEMENTATION_LOG.md:46-54. The incident was a DB outage rendering as
                    $0 KPIs and a false onboarding wizard.
                  ⚠ isNotFoundError knows two sentinels. A third exists —
                    ErrSubscriptionNotFound (subscription_repository.go:18) — and is not in
                    the set, so a missing subscription reaching this helper reads as infra.

⑲ WANT: the client reacts to a backend outage as an outage
        └─ need: one status code reserved for "the dependency is down", emitted wherever
                 the request path first touches the database
           ⟹ ADD: 503 "service temporarily unavailable" from the two shared resolvers and
                  from the auth middleware
                  backend/internal/interfaces/http/handler/app_lookup.go:30-34, :45-49,
                  :71-75 · backend/internal/interfaces/http/middleware/auth.go:88-92, :119-120
                  ⚠ ADR-042 names exactly these two places, and both do it. Everything a
                    handler does AFTER the lookup is outside the ADR's scope and was never
                    brought in.

⑳ WANT: a genuine bug is distinguishable from an outage in the logs and on the wire
        └─ need: a third code for unexpected errors, and one writer so the envelope is
                 uniform
           ⟹ ADD: writeJSONError(w, status, message) emitting
                  {"error":{"code":<status text>,"message":…}}, with 500 for the
                  unexpected case
                  backend/internal/interfaces/http/handler/helpers.go:18-27
                  (middleware has its own identical copy at auth.go:163-172; the Revenue API
                  has a third at revenue_api/.../api_key_handler.go:198 and a fourth at
                  revenue_api/.../middleware/api_key_auth.go:94)
                  ⚠ The model is applied consistently only in the report layer. Of the 60
                    non-test handler files, 29 emit a 503 and 25 answer a repository or
                    service error with 500 — two of those 25 (export_handler.go,
                    onboarding_handler.go) are unrouted dead code, leaving 23 live files
                    that treat an outage as a bug. They include org_handler.go (14 sites),
                    user_preferences.go, revenue_handler.go, transaction_handler.go,
                    store_handler.go, risk_handler.go, event_handler.go, insight.go,
                    fee_handler.go, subscription.go, store_health.go, sync.go and
                    forecast_handler.go.
                  ⚠ Recorded, as a known divergence, in exactly one place:
                    docs/designs/03-forecasting.md:52 — "FACT 500 (:79) — note reports use
                    503 (inconsistency)". forecast_handler.go:79 still returns 500.
                  ⚠ The whole external Revenue API bypasses the model: every repo error is
                    500 (subscription_status_handler.go:44, :76, :117).

㉑ WANT: a partner is not shown eleven different outage messages during one outage
        └─ need: a single place above every screen that can replace the content
           ⟹ ADD: the shell-wide override — orgProvider.isServiceUnavailable swaps the whole
                  navigation body for LgServiceUnavailable while keeping the chrome
                  frontend-flutter/lib/shell/app_shell.dart:79-85
                  ⚠ CHOICE, not forced: per-screen 503 handling, or a retry inside the
                    Dio interceptor, would both satisfy the NEED. Reason recorded, and
                    unusually fully — ADR-042's "Alternatives rejected"
                    (DECISIONS.md:917-919) names per-screen handling ("required changes to
                    every screen; shell-level is DRY"), interceptor-level retry ("too
                    aggressive") and health-check polling ("adds complexity").
                  ⚠ It is driven by ONE request: OrganizationProvider.loadOrganizations
                    (organization_provider.dart:68-100), the only place the flag is set
                    (:88-90) or cleared (:71). GET /api/v1/orgs is a login-time call, so
                    the override is effectively a boot-time condition. A database that dies
                    mid-session never flips it.
                  ⚠ It cannot fire for the degradation this document is about: if orgHandler
                    is nil the /orgs route is absent (router.go:432) and the client gets 404,
                    which is not 503.

㉒ WANT: a screen that fails on its own still says so
        └─ need: the same flag per screen, since ㉑ only covers the org call
           ⟹ ADD: a _isServiceUnavailable field set on statusCode == 503 in each provider —
                  26 of the 39 providers carry it
                  frontend-flutter/lib/providers/churn_provider.dart:83-85 (the idiom),
                  apps_provider.dart:78-81, dashboard_provider.dart:160-162
                  ⚠ Per-screen 503 handling is exactly the alternative ADR-042 rejected in
                    ㉑. It was built anyway, afterwards, 23 times.
                  ⚠ 24 render sites exist: 23 screens plus the shell. Mapping them to
                    providers leaves exactly two providers that set the flag and have no
                    reader — AppsProvider and DashboardProvider. apps_screen.dart reads
                    neither provider.error nor provider.isServiceUnavailable anywhere
                    (grep: the file's only error reference is syncState.error at :254).

㉓ WANT: a screen picks the right one of the three failure widgets
        └─ need: an ordering, since more than one condition can hold at once
           ⟹ ADD: an early-return ladder in each screen's build(): apps-empty → service
                  unavailable → error → loading → data
                  frontend-flutter/lib/screens/reports/churn_screen.dart:85-98 (empty),
                  :102-109 (unavailable), :111-118 (error), :120-127 (loading)
                  ⚠ The ordering is a convention enforced nowhere: no base class, no mixin,
                    no lint, no widget test asserting precedence. It is 23 hand-written
                    copies of the same five ifs.
                  ⚠ All 23 are consistent — and all 23 put the EMPTY check first. Verified
                    by first-occurrence line number in every file that renders
                    LgServiceUnavailable: LgEmptyState precedes isServiceUnavailable
                    precedes LgErrorState in 23 of 23, e.g. churn_screen 90 < 102 < 116,
                    ledger_recon_screen 78 < 88 < 92, customer_insights_screen 108 < 118 < 122.
                  ⚠ So the bug is not a screen that gets the order wrong; it is the order
                    itself. The first gate reads AppsProvider.apps.isEmpty — a DIFFERENT
                    provider, whose failure the gate cannot see. An empty apps list from a
                    404 (⑦), a 503, or a real new account all render as
                    "No data yet · Connect your Shopify app to see churn."

㉔ WANT: a partner whose backend was down for twenty seconds does not have to do anything
        └─ need: a timer that re-issues the failed request
           ⟹ ADD: DashboardProvider's bounded retry — 3 attempts, 15s apart, cancelled on
                  success and on dispose
                  frontend-flutter/lib/providers/dashboard_provider.dart:31-32 (constants),
                  :163 (scheduled on 503), :176-182 (_scheduleRetry), :185-189 (_resetRetry)
                  ⚠ It is the only one. grep Timer( across frontend-flutter/lib returns four
                    non-periodic timers: this one and three 300ms search debounces
                    (store_provider.dart:239, subscription_provider.dart:258,
                    events_provider.dart:234). Every other retry in the app is a button.
                  ⚠ Recorded: ADR-042's consequences (DECISIONS.md:923) — "Auto-retry
                    (3x at 15s) recovers automatically when DB comes back" — and
                    IMPLEMENTATION_LOG.md:69. Both describe it as a property of the system;
                    it is a property of one provider.

㉕ WANT: the outage screen tells the partner what is happening
        └─ need: copy on LgServiceUnavailable describing the system's behaviour
           ⟹ ADD: "The backend service is unreachable. Retrying automatically..." plus an
                  optional "Retry Now" button
                  frontend-flutter/lib/widgets/lg_service_unavailable.dart:26, :30-37
                  ⚠ False at every one of its 24 render sites. Nothing retries on any of the
                    23 screens (their onRetry is the mixin's retryLoad, a one-shot) and
                    nothing retries in the shell (onRetry calls loadOrganizations once,
                    app_shell.dart:83).
                  ⚠ And the one provider that does retry never renders this widget:
                    dashboard_screen.dart:79-84 checks dp.error before any 503 test and
                    shows LgErrorState, so the Dashboard's 503 appears as the red
                    "Something went wrong" card carrying the provider's own string,
                    "Service temporarily unavailable. Retrying..." (dashboard_provider.dart:162).
                    The sentence is true there and the widget built to say it is absent.
                    Corrected 2026-12-17 (review round 1): an earlier draft said the error
                    check comes "before anything else". It does not — dashboard_screen.dart:57
                    gates on !hasApps first, exactly as ㉓'s 23 do, so the Dashboard is a
                    24th screen that shows an onboarding prompt when AppsProvider fails.
                    The load-bearing claim, that no 503 test precedes dp.error, holds.

CONSUMER: the partner, who reads the result through three widgets — LgEmptyState (70 call
          sites), LgErrorState (41) and LgServiceUnavailable (24) — and the operator, who
          reads it through 48 Info lines that are present, zero that are absent, and a
          /health that answers only for Postgres.
```

## Seven ways to be missing, and what each looks like to a partner

The seven are distinguished by *where* the dependency fails, not by which dependency it is.
This list is exhaustive over the paths in the slab; it does not cover data that is merely
stale, which is `freshness-and-refresh.md`'s subject.

*Corrected before publication:* a first draft listed six and omitted row 7 — the mode its
own step ⑪ describes. *Corrected again 2026-12-17 (review round 1):* rows 5 and 6 both
overstated. See the notes under the table.

| # | How it fails | Produced by | Status | What the partner sees |
|---|---|---|---|---|
| 1 | Subsystem never constructed → route absent | ③④ | 404 (chi default, plain text) | If the absent route is `/api/v1/apps`: **"Connect Your First App"** or **"No data yet · Connect your Shopify app"**. If it is a single report: `LgErrorState` reading *"The requested resource was not found."* |
| 2 | Subsystem present, dependency down, handler on the 503 path | ⑲ | 503 | `LgServiceUnavailable` — *"Service Temporarily Unavailable … Retrying automatically…"*, which is not happening (㉕) |
| 3 | Same outage, handler on the 500 path (23 live files) | ⑳ | 500 | `LgErrorState` — *"Something went wrong · Server error. Please try again later."* The interceptor maps 500, 502 and 503 to one string (`api_client.dart:139-142`), so only the provider's own `statusCode == 503` test keeps 2 and 3 apart at all |
| 4 | Subsystem present, query returns no rows | — | 200 | `LgEmptyState`, or `$0`. The honest case |
| 5 | A substitute answers in place of real data | metrics fallback | 200 | Invented numbers presented as data (`metrics.go:259-265` when the window is empty, `:449-456` for the aggregate view) — see `freshness-and-refresh.md` ⑩ |
| 6 | A nil interface is dereferenced | ⑫⑮ | 500, or a recovered panic | Request path: 500 with an empty body via `chimw.Recoverer`. Background path: `logging.Recover` contains it (`notification_scheduler.go:62-67`) — the work silently does not happen and one Error line is written |
| 7 | Route survives, but a collaborator was never injected → the handler says so | ⑪ | 503 with a specific message | Identical to row 2 — the provider only tests `statusCode == 503`, so "trend provider not configured" and "the database is down" are the same screen |

Three of the seven — 1 (when it hits the apps list), 4 and 5 — render as a healthy, empty or
normal product. Of those, only 4 is telling the truth. Row 7 is the only mode in which the
backend states the real cause in words, and the client throws the words away.

**Row 5, corrected 2026-12-17 (review round 1).** An earlier draft headed this row
"Subsystem absent, a substitute answers" and cited `metrics.go:245-248`, the arm that fires
when `h.aggregator == nil`. That arm is unreachable, by this document's own ①–④: the
aggregator is nil only when `main.go:233` fails, which (all fourteen shared repos being
built together at `:168`) requires `db == nil`, and a nil `appRepo` nils `appHandler`, which
deletes `router.go:226` along with the rest of the `/apps` subtree. So no request can reach
the fallback that exists for it. What survives is not a *missing dependency* at all but a
*missing row*: `:259-265` fabricates a period when the aggregator returns nothing, and
`:449-456` fabricates a per-app summary from a hash of the app's name when
`SubscriptionCount == 0`. `/metrics/aggregate` is reachable because `metricsHandler` is
never nil (③).

**Row 7 in full, corrected 2026-12-17 (review round 1): the split is two live / eight dead.**
The first draft said five / five; the review that caught it said four / six, then three /
seven; re-deriving each site argument by argument against `main.go` gives two. Ten sites answer "<thing> not configured" rather than
removing the route: `admin.go:136`, `:174`, `:201`, `app.go:79`, `metrics.go:133`,
`review.go:119`, `subscription.go:371`, `:405`, `:450`, and `chat/handler.go:90`.

**Two are reachable.** `admin.go:201` — `catchupSched` is attached only when the queue block
ran (`main.go:846-848`), which needs Redis, the queue flag and the encryptor, none of them
implied by the database that `adminHandler` needs. And `chat/handler.go:90`, which needs only
a missing `OPENAI_API_KEY`.

**Eight cannot fire,** and all eight for the same structural reason: the collaborator is
derived from `db`, so its absence also removes the route. `app.go:79` and `review.go:119`
guard collaborators that `main.go:222` and `:722` build unconditionally.
`subscription.go`'s three sit in `GetDetail` / `GetPaymentHistory` / `GetRiskTimeline`,
which have no routes in `router.go` and whose `SetDetailService` has no caller.
`metrics.go:133` is in `GetMetricsTrend`, registered only at `router.go:225` inside
`if cfg.AppHandler != nil && cfg.AuthMW != nil`, and a nil `trendProvider` implies a nil
`appRepo` implies no such route. `admin.go:136` and `:174` are the two that every earlier
pass got wrong: `notificationScheduler` (`main.go:639-648`) and `readModelBuilder`
(`:584-586`) are each built from nothing but db-derived values, so whenever `adminRepo`
exists — the sole condition for `adminHandler` (`:730`) — both exist too, and the guards at
`:732` and `:735` always pass.

`admin.go:136` is worth spelling out, because it is the site that looks reachable and is
not. `NewNotificationScheduler` takes five arguments. Four — `notificationPrefsRepo`
(`:607`), `snapshotRepo` (`:175`), `appRepo` (`:171`), `partnerRepo` (`:170`) — are
assigned only inside a `db != nil` block. The fifth, `notificationService`, is **not gated
on Firebase**: `main.go:619-622` declares `pushProvider` and assigns it *only if*
`firebaseMessaging != nil`, then passes it — nil or not — into
`NewNotificationService` at `:624-628`, which is constructed unconditionally under
`if db != nil && notificationPrefsRepo != nil` (`:615`). That is step ⑫'s entire subject:
the service exists **because** it tolerates a nil push provider. If Firebase gated the
service, ⑫'s nil-interface dereference could not happen. So an absent Firebase changes
nothing about whether the scheduler is built, and `notificationScheduler == nil` still
implies `db == nil` implies no `/api/v1/admin` route at all.

*Corrected 2026-12-17 (review round 1, third pass).* Three passes produced four answers to
this one question — 5 live / 5 dead (first draft), 4/6 (review), 3/7 (review, second
attempt), and 2/8 (this, derived argument by argument). The drift is worth recording
because the cause is structural: **"db-derived" and "implied by `adminRepo`" are not the
same predicate**, and the dependency graph is not a tree, so each site has to be walked to
its leaves rather than classified by the subsystem it appears to belong to. The 3/7 attempt
failed on exactly that — it read `notificationService` as "built from the Firebase messaging
client" when Firebase only selects one of its arguments. The 4/6 attempt failed the opposite
way, taking both admin triggers as reachable because `adminHandler` and the schedulers look
like separate subsystems.

*Recorded and WRONG:*
`future.md:126` lists "Subscription detail view | 2026-03-01 | GET /api/v1/subscriptions/{id},
/history, /risk-timeline" under "## Completed".

Taken together, rows 5 and 7 carry the same lesson, which is the one ①–④ make inevitable:
**a per-request fallback for a missing dependency is unreachable whenever that same
dependency also removes the route.** The composition root deletes the surface before the
handler gets a chance to apologise for it.

**The rule has a boundary, and the boundary is what makes it usable.** The dependency that
nils the collaborator must be the *same* one that gates the route. Where they differ, the
fallback is live, and the two survivors are exactly those cases: `admin.go:201`'s
`catchupSched` is nil'd by Redis, the queue flag or the encryptor while its route is gated
by `adminRepo`, i.e. by Postgres (⑧); and `chat/handler.go:90`'s provider is nil'd by
`OPENAI_API_KEY` while its route is gated by Postgres and Firebase (⑪). So the test to
apply to any new "not configured" branch is one question: *is the thing that can make this
collaborator nil also the thing that decides whether this route is registered?* If yes, the
branch is decoration. `readModelBuilder` and `metrics.go:133` are the decorative instances;
`admin.go:201` and the chat 503 are the real ones.

**What a partner cannot determine, from inside the product:** whether this deployment has
the feature at all. The difference between "the operator did not set `ENCRYPTION_MASTER_KEY`"
and "you have not connected an app yet" is, on screen, nothing.

## Detail

<details><summary>Where the reasons were looked for</summary>

Searched, per the constraint, before writing any `reason unrecorded`:

- **`DECISIONS.md`** — ADR-042 in full (`:901-927`); grep for `graceful|degrade|start without|optional`. Two hits that bear on this chain: ADR-020 §5 (`:452`, billing routes optional) and ADR-042. Nothing on the nil-guard policy itself, `/health`, or startup validation.
- **`IMPLEMENTATION_LOG.md`** — `:46-72` is ADR-042's implementation note, accurate about the backend and split across **both** clients under explicit headings. `:59-63` is the Bloc half (`api_dashboard_repository.dart`, `dashboard_page.dart`, `dashboard_bloc_test.dart` — all in the retired `frontend/app/` tree; none of those filenames exists under `frontend-flutter/`), and `:65` heads "Frontend (`frontend-flutter/` — Provider):" with `:66-72` documenting the **live** client, including `:68` (the AppsProvider flag that ㉒ shows has no reader) and `:69` (the dashboard auto-retry of ㉔). *Corrected 2026-12-17 (review round 1):* an earlier draft characterised the whole block as describing "a client that no longer ships", which contradicted this document's own later citations of `:68` and `:69` as records about the live app.
- **`future.md`** — `:129` claims config validation shipped (⑯); `:126` claims the subscription detail endpoints shipped (centrepiece row 7). Both are in the "## Completed" table and both are false. No entry proposes wiring either, and the "Technical Debt / Code Quality" section below does not mention them.
- **`verification.md`** — `:253-259`, **seven** manual checks for ADR-042, every one of them `- [ ]`. *Corrected 2026-12-17 (review round 1): an earlier draft said six.* They include `:259` "AppShell intercepts 503 globally — no per-screen leaks to empty-state UI", which ㉓ falsifies 23 times over, and `:254` "confirm … UI with cloud_off icon across all screens (Dashboard, Stores, Subscriptions)" — **none of those three screens has a `LgServiceUnavailable` render site**: `screens/dashboard/`, `screens/stores/` and `screens/subscriptions/` contain no reference to the widget (the 23 that do are the reports screens plus plan-labels, ㉓). `:281` and `:284` do tick `/health` returning `{"status":"ok","database":"connected"}` against staging.
- **`PROD_TEST_TRACKER.md`** — no 503, health, or configuration entries.
- **`docs/developer/` (40 files)** — grep for `503|Service Unavailable|service temporarily unavailable`: no hits. The developer docs do not cover the error model.
- **`docs/designs/` (18 as-built docs)** — **seven** relevant cites across five files, all accurate: `01-reports-platform.md:46` (every report error is 503 per ADR-042), `02-ai-chat.md:45` (⑪), `03-forecasting.md:52` (the 500 divergence, ⑳), `15-auth.md:46` (DB error → 503), `:47` and `:53`, and `17-export.md:11` (the unrouted export handler). *Corrected 2026-12-17 (review round 1): an earlier draft said "four relevant hits" and then listed more than four.* The most important of them is `15-auth.md:47`, which records this chain's core mechanism verbatim — "Firebase unconfigured | `AuthMW == nil` | **FACT (verified)** routes not registered → 404 (fail-closed)" — i.e. ⑥ and centrepiece row 1 were already written down, once, in the one documentation set that got this subject right. `:53` records the absence of alerting on auth-path 503s, which ⑫ now shows applies to recovered background panics too.
- **Code comments** — five carry a recorded reason: `main.go:350-355` (the typed-nil guard applied to `appEventRepo`), `main.go:1018-1021` (the deliberate non-recovery of the serving loop), `health.go:54-56` (why the schema check exists beyond a ping), `notification_scheduler.go:62-63` (why recovery wraps each tick rather than `run()`) and `logging/recover.go:11-29` (the 20-line rationale for the whole goroutine-recovery policy). `main.go:836-838` records why audit pruning is opt-in. *Corrected 2026-12-17 (review round 1): an earlier draft said three and missed both recovery comments — see ⑫.*
- **Commit bodies** — `git log -S "db = nil"` and `-S "Server will start without database connection"` over `cmd/server/main.go` both return exactly one commit, `3f2b939`, whose body lists "Add PostgreSQL connection pool with health check" and says nothing about the fallback.

</details>

<details><summary>① — how many subsystems are really optional, and by what test</summary>

The test used: *a dependency whose absence is tolerated at boot by an explicit guard in
`cmd/server/main.go`, rather than aborting `run()`.* Ten satisfy it:

| # | Subsystem | Guard | Removes HTTP surface? | Logs when the var is simply unset? |
|---|---|---|---|---|
| 1 | Postgres | `main.go:83-87` | yes — nearly everything | yes (but see ①: almost unreachable) |
| 2 | Firebase Auth | `:110-116`, `:894` | yes — 115 of 133 registrations | yes |
| 3 | Firebase Messaging | `:120-128` | no | no (`CredentialsFile != ""` short-circuits) |
| 4 | AES encryptor | `:132-139` | yes — the `/apps` tree, `/sync`, manual token | no |
| 5 | Redis | `:143-150` | yes — the 5 `/sync/jobs` routes | no |
| 6 | Mixpanel | `:187-193` | no — Noop substitute | **yes**, naming the variable |
| 7 | Razorpay | `:678-691` | yes — `/billing` ×2, `/webhooks/razorpay` | no |
| 8 | OpenAI | `:882-886` | no — 503 at request time | no |
| 9 | Internal key | `:911-915` | yes — `/api/v1/internal` ×3 | no |
| 10 | Audit retention | `:839-843` | no — no pruning runs | no |

Six remove surface; four change behaviour behind an unchanged surface. **Of the ten, one —
Mixpanel, the least consequential — logs the name of the variable it did not find.** Two
more (Postgres, Firebase Auth) warn because they attempt the connection and fail; the other
seven are gated on `!= ""` and are silent by construction.

Deliberately excluded, and why: `QUEUE_ENABLED` (a mode toggle, not a dependency — it
selects between the in-process scheduler at `:292-295` and the queue at `:749`);
`SHOPIFY_PARTNER_API_URL` (`:219-221`, an override of a default, the client is always
built); `cfg.Database.MigrationsPath` (`main.go:93` — an eleventh silent `!= ""` guard, and
it does skip migrations entirely when cleared, but it names a directory shipped in the image
and defaults to `"migrations"` at `config.go:127`, so it is not an external dependency;
*added 2026-12-17, review round 1, having been neither counted nor excluded before*); the
Noop email sender (`:710`, not configurable — there is no real sender to configure); and the
per-repo optional wirings inside the first `db != nil` block (`shopRepo` `:275`,
`reviewRepo` `:282`, `appEventRepo` `:353`, `snapshotRepo` `:257`), which are all
consequences of dependency 1 rather than dependencies of their own.

</details>

<details><summary>⑤ — tracing one missing variable end to end</summary>

`ENCRYPTION_MASTER_KEY` absent from `.env` on the Hetzner box:

1. `docker-compose.cohost.yml:74` substitutes `""`. Compose does not object (⑰).
2. `config.Load` fills defaults and applies env overrides; `cfg.Encryption.MasterKey` is `""`. No validation runs (⑯).
3. `main.go:132` — the `!= ""` guard is false. `encryptor` stays nil. **Nothing is logged.**
4. `main.go:225` — `appHandler` requires `encryptor != nil`. Not built. The Info line "App handler initialized with Partner client" (`:228`) does not appear among the other 47. (*Corrected 2026-12-17, review round 1:* "the other 53" — the Info lines number 48 in one boot, not 54; see ③.)
5. `router.go:209` — `if cfg.AppHandler != nil && cfg.AuthMW != nil`. The whole `/api/v1/apps` subtree, 56 registrations (`router.go:210-419`), is never created.
6. `/health` pings Postgres, reads `schema_migrations`, and returns 200 `{"status":"ok","database":"connected","schema":"migrated (vN)"}` (⑭). The container is healthy.
7. The client calls `GET /api/v1/apps`. chi has no route; 404, `"404 page not found"`.
8. `_ErrorInterceptor._mapError` turns 404 into `"The requested resource was not found."` (`api_client.dart:135-136`) and rewraps the `DioException`.
9. `AppsProvider.loadApps` catches it, finds `statusCode != 503`, sets `_error` (`apps_provider.dart:82`). `_liveApps` stays `[]`.
10. `apps_screen.dart:45` sees an empty list and renders **"Connect Your First App — Link your Shopify Partner account to start tracking app revenue."** It never reads `_error`.
11. Every report screen's first gate (㉓) sees the same empty list and renders **"No data yet · Connect your Shopify app…"**.

Eleven steps, one missing variable, and the only artefact that changed is a log line that
was never written.

</details>

<details><summary>⑮ — the typed-nil interface, demonstrated</summary>

`NewHealthHandler(db DBChecker)` is called with `db` of static type
`*persistence.PostgresDB` (`main.go:196`). Go boxes a nil pointer into a non-nil interface:

```go
type P struct{ Pool *int }
func (p *P) Ping() error { _ = *p.Pool; return nil }
type C interface{ Ping() error }

var p *P
var c C = p
c == nil        // false
c.Ping()        // panic: invalid memory address or nil pointer dereference
```

`PostgresDB.Ping` is `return db.Pool.Ping(ctx)` (`postgres.go:34-36`) — reading field `Pool`
off a nil receiver, which is the panic. `chimw.Recoverer` (`router.go:95`) converts it to a
500 with no body, so the response is neither the 200 `"not configured"` the handler intends
nor the 503 `"degraded"` it uses for a real DB failure.

Because ① shows `db` is almost never nil in the first place, this is a latent bug rather
than a live one — but it is the *only* code path that would tell an operator the database
was absent, and it is the one path a test certifies (`health_test.go:139-161`).

</details>

<details><summary>⑳ — which handlers bypass the three-state model</summary>

Counted over the 60 non-test files in `internal/interfaces/http/handler/`:

- 29 files emit at least one 503; 25 emit at least one 500; 5 emit both
  (`admin.go`, `app.go`, `metrics.go`, `review.go`, `subscription.go`); 11 emit neither.
- In every one of the 25, the 500 follows a call to a collaborator rather than a logic
  branch — verified by reading the lines above each `StatusInternalServerError`. None is
  reserved for a genuine programming error, which is what ADR-042 assigns 500 to.
  *Corrected 2026-12-17 (review round 1):* an earlier draft said all 25 follow "a
  repository or application-service call". Three follow an **encryptor** call instead —
  `app.go:93` (`Decrypt`), `manual_token.go:59` (`Encrypt`) and `:134` (`Decrypt`) — which
  are infrastructure failures of a different subsystem (⑦) and equally not bugs.
- Two of the 25 are unroutable: `export_handler.go` (recorded as dead in
  `docs/designs/17-export.md:11` — "no `export` routes in `router.go`… no `ExportHandler`
  instantiation in `main.go`") and `onboarding_handler.go` (never constructed either).
  That leaves 23 live files.

The split is chronological, not principled: the report handlers written after ADR-042
copied `writeJSONError(w, http.StatusServiceUnavailable, "service temporarily unavailable")`
from each other, and nothing went back to the handlers written before it. The shared
resolvers both sides call (`app_lookup.go`) do return 503 — so the *same request* can answer
503 if it fails during app resolution and 500 if it fails two lines later.

</details>

<details><summary>㉓ — proving the precedence, and why the first gate is the wrong one</summary>

For each of the 23 files that render `LgServiceUnavailable`, the first occurrence of
`LgEmptyState`, of `isServiceUnavailable` and of `LgErrorState`:

```
plan_labels_screen      90 < 100 < 106      installs_screen            90 < 102 < 116
revenue_mix_screen      89 < 101 < 115      customer_insights_screen  108 < 118 < 122
retention_screen        91 < 103 < 117      reviews_screen             92 < 104 < 118
ledger_recon_screen     78 <  88 <  92      payout_history_screen      90 < 102 < 116
uninstall_context       90 < 102 < 116      activation_screen          88 < 101 < 115
churn_screen            90 < 102 < 116      earnings_report_screen     90 < 102 < 116
cohorts_screen          87 <  99 < 113      active_customers_screen    91 < 103 < 117
mobile_reviews_screen   68 <  78 <  82      net_new_subs_screen        91 < 103 < 117
usage_screen            90 < 102 < 116      usage_trends_screen        91 < 103 < 117
subscriptions_screen    90 < 102 < 116      mrr_report_screen          91 < 103 < 117
fee_audit_screen        77 <  87 <  91      revenue_at_risk_screen     82 <  94 < 108
                                            payout_schedule_screen     90 < 102 < 116
```

23 of 23. Every first `LgEmptyState` is the apps gate — `appsProvider.apps.isEmpty` or
`context.watch<AppsProvider>().apps` — verified by reading the top of `build()` in each.

The gate is correct in intent: a report about an app you have not connected is meaningless.
It is wrong in dependency: it asks a provider whose own failure it cannot observe, and
`AppsProvider` is precisely the provider whose `isServiceUnavailable` and `error` nothing
reads (㉒). The information needed to pick the right widget exists, one object away, and
the ladder never looks at it.

The two screens whose *own* provider failure is invisible for the same reason are the two
without a render site: `apps_screen` (always "Connect Your First App") and
`dashboard_screen`, which does read `error` but tests no status code, and which gates on
`!hasApps` at `:57` before it — so the empty-first precedence actually holds on **24**
screens, the 23 counted above plus the Dashboard. *Corrected 2026-12-17 (review round 1).*

</details>

## The reusable core = 7 pieces

1. **A composition root that tolerates nil dependencies** — each adapter constructed into a
   nullable slot, each consumer gated on its own preconditions. Cheap to write, and it
   converts a configuration error into a silent capability change.
2. **A router that skips groups whose handler is absent** — the mechanism that turns a nil
   into a 404, i.e. into a lie about the URL rather than a statement about the deployment.
3. **A liveness endpoint scoped to one dependency** — asserting the datastore and nothing
   about the wiring, while serving as the container's healthcheck.
4. **Written-but-unwired startup validation** — the code that would have closed the loop,
   present in the tree and recorded as shipped.
5. **A three-state error model** (not-found / unavailable / bug) introduced at the two
   shared resolution points and never propagated to the handlers past them, so the state a
   client sees depends on how far into the request the failure occurred.
6. **A shell-level outage override** fed by a single boot-time call, plus the per-screen
   version of the same thing that the shell was supposed to make unnecessary.
7. **A precedence ladder that asks the wrong object first** — empty before broken, where
   "empty" is sourced from a different provider than the one that failed.

Pieces 1–4 are the backend half: *absence is modelled, and absence is unannounced.*
Pieces 5–7 are the client half: *brokenness is modelled, and brokenness loses the tie-break.*

## What this does not include

- **Staleness.** A number that is old but correct is `freshness-and-refresh.md`; this chain
  starts where the number cannot be produced at all.
- **Retries and backoff against Shopify.** The Partner API client's rate limiting
  (`main.go:216-222`) and the sync pipeline's crash recovery are `sync-pipeline.md`.
- **Authorization denials.** 401, 403 and the 404-not-403 rule for cross-tenant access
  (`app_lookup.go:86-94`) are `auth-and-tenancy.md`. The 404 in ⑤ is a different 404 and
  the two are indistinguishable on the wire.
- **Demo mode.** The client's other way of showing data that is not real is `demo-mode.md`;
  the backend's (⑤ mode 5, the metrics mock) is noted here only by cross-reference.
- **Alerting.** There is none. `docs/designs/15-auth.md:53` records the gap for the auth
  path; the same is true everywhere else. Every finding in this document is visible only
  to someone reading logs or diffing a route table.
- **The Bloc client.** `frontend/app/` has its own `ServiceUnavailableException` and
  `ErrorStateWidget` (`IMPLEMENTATION_LOG.md:59-63`). It is not deployed and is not
  analysed here.
