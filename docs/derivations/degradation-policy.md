# Degradation policy

Verified against ledgerguard@7ba3f53, 2026-12-17.
**Re-verified against HEAD (`df4d1ad`) 2027-01-01.** `cmd/server/main.go` grew from 1072
to 1811 lines between those two dates, so nearly every `main.go` citation below moved;
each has been re-read and re-cited. Four conclusions CHANGED, three of them because the
defect this document recorded was fixed: ⑮ (`/health`'s typed-nil panic) is **fixed**
(F52 — `3bfefe2`, `31672ca`, `7dbd5d0`, `df4d1ad`); ⑯ (`Config.Validate()` never called)
is **fixed** (F55 — `cddfd88`, `cb58b31`); ㉓ (the apps-empty gate running before the
error gate) is **half fixed** across 43 screens (F57 ordering half — `91d35c8`,
`cbb01c3`) with a not-yet-asked hole that remains open — permanent, not a flash, on every
screen that does not self-load (centrepiece row 1c); and centrepiece **row 1's status is
no longer always 404** — the no-Firebase cause now answers 503 with an explanatory body
(`router.go:121-134`, F88). Centrepiece **row 5 now has no live instance**: the metrics
fabrication was deleted (ADR-055). Each correction is dated in the step it belongs to.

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
                  backend/cmd/server/main.go:144-153
                  Corrected 2027-01-01: was cited main.go:83-87. The ADD is unchanged in
                  kind, but the branch now also writes an Error line of its own —
                  "schema guard did not run: no database connection…" (:152) — so it is
                  not wholly silent any more, though still silent about the capability
                  loss that ②–⑦ derive from it. ADR-068 is now named in the comment; the
                  "reason unrecorded" below was about the original commit and still holds.
                  ⚠ CHOICE, not forced: run() could have returned the error, which main()
                    already turns into a fatal exit — one line, and the box
                    never serves a half-system. Reason unrecorded. The branch is in the
                    repo's FIRST backend commit, 3f2b939 ("initialize Go backend with Clean
                    Architecture"), whose body does not mention it; no ADR, no entry in
                    DECISIONS.md, IMPLEMENTATION_LOG.md or future.md covers it. A
                    scaffolding convenience became the policy.
                  ⚠ Mostly unreachable as written. pgxpool.NewWithConfig does not connect:
                    it starts a goroutine and returns the pool (pgxpool/pool.go, the
                    "go func(){ createIdleResources … }" tail of NewWithConfig). Only an
                    UNPARSEABLE DSN errors — ParseConfig is the only call in
                    NewPostgresDB that can fail (postgres.go:21-37). A Postgres that is
                    simply down leaves db NON-nil and every repository call failing at
                    request time instead.
                    Re-verified 2027-01-01, unchanged in the code — and this is the
                    sentence two withdrawn plan drafts needed and did not read. Both
                    described F52's trigger as "Postgres unreachable"; the trigger is an
                    unparseable DSN. docs/OPEN_WORK.md carried the same wrong trigger
                    until 2027-01-01.

② WANT: no handler is ever built over a repository that cannot work
        └─ need: repositories must be all-present or all-absent as one unit, keyed on the
                 same nil the database left behind
           ⟹ ADD: the if db != nil blocks that construct every repository and otherwise
                  leave each one nil
                  backend/cmd/server/main.go:357 (the shared repos), :585, :771, :807,
                  :828, :890, :898, :907, :989, :1017, :1051, :1098, :1364
                  Corrected 2027-01-01: THIRTEEN such blocks now, not ten, and 29
                  persistence.NewPostgres* constructions, not 28. The shape is what the
                  step argues and the shape is unchanged; read the count as illustrative.
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft called this
                    "the single if db != nil block that constructs all fourteen
                    repositories" and said one nil "fans out to fourteen". The first block
                    is only the first of many; the rest construct repositories
                    inline at the point of use (revenue, mobile links, API keys, the four
                    Revenue API read-model repos, user prefs, notification prefs, device
                    tokens, daily insights, and the five organization repos). The fan-out
                    is 28, not 14.
                  ⚠ This is what makes ① a POLICY rather than one branch: one nil at the
                    top reaches every persistence adapter in the program.

③ WANT: a handler that needs four repositories must not be constructed with three
        └─ need: a per-handler precondition expressed at its construction site
           ⟹ ADD: the if <repoA> != nil && <repoB> != nil { xHandler = New…() } idiom,
                  repeated down the composition root
                  backend/cmd/server/main.go:442-443 (appHandler), :488-496 (syncService),
                  :643-644 (revenueAtRiskHandler)
                  Corrected 2027-01-01: 56 handler variables are now declared with var
                  (was 54). The earlier cites :225-229 / :254 / :383-386 / :853 are stale;
                  the first three are replaced above and the chat/GraphQL construction has
                  moved far past :853 — see ⑪.
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft said "exactly
                    two handlers are built unconditionally" and "54 declared nil and
                    conditionally filled". It is THREE and 53. metricsHandler is assigned
                    in BOTH arms of what is now main.go:455-473 (:459 with an aggregator,
                    :471 without; cited :233-243 before 2027-01-01) — so it is never nil,
                    and the cfg.MetricsHandler != nil test now at router.go:333 can never
                    fail. The falsifying evidence was
                    already in this document: row 7 of the centrepiece says trendProvider
                    is nil "exactly when main.go:241 takes the no-aggregator fallback",
                    which is a branch that still produces a handler.
                  ⚠ The three unconditional handlers: healthHandler (main.go:394),
                    meHandler (:395-398) and metricsHandler (:455-473, assigned in BOTH
                    arms). Re-cited 2027-01-01. The no-aggregator arm (:471) no longer
                    fabricates figures — every metrics route on it answers 503 (ADR-055).
                    See centrepiece row 5.
                  ⚠ Each successful construction logs "<X> handler initialized" at Info.
                    The load-bearing property is not the number but that the line is
                    written only on the SUCCESS path, so an absent line is the only
                    evidence of a missing handler.
                    Corrected 2026-12-17 (review round 1): an earlier draft said 54; the
                    count was 50 then and is 49 at 2027-01-01 — which is exactly why this
                    note now says what the lines are FOR instead of how many there are.
                  ⚠ Several handlers log nothing of their own and so cannot be missed even
                    in principle; logoutHandler (main.go:399-402) is the clearest — built
                    or not built, it is silent either way.
                    Corrected 2027-01-01: the earlier enumeration of six, citing
                    :713/:717/:566-568/:588/:826/:833, has NOT been re-derived against the
                    grown file. Treat it as withdrawn rather than verified. The claim that
                    survives is the one below.
                  ⚠ A handler that is NOT built logs nothing. The evidence an operator has
                    is a line that is absent from a wall of them.

④ WANT: the router must not register a route onto a handler pointer that is nil
        └─ need: route registration conditional on the handler existing
           ⟹ ADD: the != nil guards wrapping every route group in router.New — 96 cfg.X
                  != nil tests across 76 lines
                  backend/internal/interfaces/http/router/router.go:172, :192, :204, :208,
                  :220, :225, :230, :245, :305, :333, :340, :542, :552, :601, :622, :638,
                  :648, :668, :695 (and the rest)
                  Re-cited 2027-01-01; was 89 tests across 71 lines with a different cite
                  list, all of which had moved.
                  ⚠ Seven of the 96 are dead: every if cfg.OrgContextMW != nil
                    (router.go:264, :275, :287, :297, :308, :558, :603). OrgContextMW is
                    nil only when db or userRepo is nil, and that same condition nils
                    every handler those branches sit inside. The fallback they guard — an
                    org-scoped route registered WITHOUT org scoping — cannot be reached.
                    (Six before 2027-01-01; a seventh site was added since.)
                  ⚠ One route is registered with no guard at all: r.Get("/health", …) at
                    router.go:158. Safe only because ③ builds healthHandler unconditionally.

⑤ WANT: a client that calls a feature whose subsystem is absent is told so
        └─ need: a response that distinguishes "this deployment has no such subsystem" from
                 "no such URL"
           ⟹ ADD (built for ONE cause only, 2026-12 onward): a custom chi NotFound that
                  answers 503 with an explanatory JSON body for any /api/v1/ path when
                  cfg.AuthMW == nil, and a plain JSON 404 otherwise
                  backend/internal/interfaces/http/router/router.go:121-134
                  Corrected 2027-01-01. This step previously read "⟹ ADD (not built):
                  there is none", and that is no longer true: F88 built exactly this
                  response, for the missing-Firebase cause (⑥) and for nothing else. The
                  body even names the cause and the runbook section. grep for
                  StatusNotImplemented across backend/ still returns nothing.
                  ⚠ It covers one of the several ways to lose a subtree. A deployment
                    missing ENCRYPTION_MASTER_KEY (⑦) or a database (①) still falls to the
                    404 arm at :132-133, so for those causes the answer to "404, 503, or a
                    route that is not there?" is still: a route that is not there.
                  ⚠ Note what the 503 is keyed on. authUnavailable (:121) is captured once
                    at mux construction, so it states a property of the PROCESS, not of
                    the request — which is why it can say "this host", and why it cannot
                    be generalised to the per-subsystem causes without a per-subsystem
                    flag that does not exist.

⑥ WANT: the operator runs the server before wiring Firebase
        └─ need: the auth middleware itself must be optional, since it cannot verify a
                 token without a Firebase client
           ⟹ ADD: authMW left nil unless firebaseAuth AND userRepo both exist
                  backend/cmd/server/main.go:224-232 (the service), :1492-1501 (the middleware)
                  ⚠ This is the largest single deletion in the system. Re-counted
                    2027-01-01 (second pass, correcting the first): 122 of the 141 route
                    registrations in router.New sit under a group or a With() that names
                    cfg.AuthMW. The 19 that survive are
                    /health (:158), /metrics (:173), the five Shopify webhooks (:195-199),
                    the Razorpay webhook (:205), /api/v1/tiers (:596), the seven Revenue
                    API routes (:679-690) and the three /api/v1/internal routes (:702,
                    :703, :708). Was 115 of 133 with 18 survivors at 2026-12-17.
                    Corrected 2027-01-01 (second pass): the FIRST pass that day said
                    "99 of 118", which undercounted by 23. Its regex anchored on r
                    immediately before the method name, so it matched r.Get(…) and missed
                    every r.With(...).Method(…) form — router.go:173, :221, :226,
                    :246-247, :267, :278-280, :290, :300-301, :566-568, :571-574, :579-580,
                    :584, :591 (23 of them). It was also internally inconsistent: /metrics (:173) appeared in
                    the survivor list below while being absent from the 118 base. The
                    survivor SET and the conclusion were unaffected; only the totals were.
                  ⚠ Counting method, stated so the next re-derivation reproduces this
                    rather than re-inventing it. A "route registration" is one call to
                    Get / Post / Put / Patch / Delete / Head / Options / Handle /
                    HandleFunc / Method on a chi router value inside router.New —
                    INCLUDING the r.With(mw...).Method(…) forms, which are registrations
                    like any other and are easy to miss because the receiver is the value
                    returned by With(). Note that r.With(lgmw.RequireOrgOwner()) nests
                    parentheses, so a [^)]* inner match drops ten more of them. r.Use,
                    r.Route, r.Group and r.Mount are NOT registrations — they create or
                    decorate scopes. A registration counts as AuthMW-covered when it is
                    lexically inside a scope whose r.Use names cfg.AuthMW, or when its own
                    line names cfg.AuthMW or the local mws slice built from it. By that
                    method: 141 total, 122 covered, 19 not.
                  ⚠ "Unauthenticated" means only "not Firebase-authenticated", and the
                    number that is genuinely open is now TWO, not four: /health and
                    /tiers. Corrected 2027-01-01 — /metrics is behind InternalMW (:172-173),
                    the Revenue API routes behind an API key, the three internal routes
                    behind the internal key, the Razorpay webhook validates by HMAC, and
                    the five Shopify webhook routes now carry a path token that IS the
                    credential (lgmw.WebhookIdentity, :194) and are mounted only when
                    WEBHOOK_VERIFY_MODE=on.
                  ⚠ This one DOES warn when absent, and since F88 it warns at Error and
                    says what is lost, not just what is missing: main.go:238-240 logs
                    "Firebase Auth FAILED to initialize — every authenticated route will
                    be absent from this host" with the credentials path and the runbook
                    section. An empty credentials file falls through to
                    application-default credentials and app.Auth(ctx) fails
                    (firebase_auth.go:20-41), which is what triggers it. It is also the one cause ⑤'s 503 covers and ⑭'s /health now
                    reports.

⑦ WANT: the operator runs the server before minting an encryption key
        └─ need: anything that reads or writes a Partner API token must be absent, because
                 the token is stored encrypted
           ⟹ ADD: encryptor left nil unless ENCRYPTION_MASTER_KEY is non-empty, and
                  appHandler / syncService / manualTokenHandler each gated on it
                  backend/cmd/server/main.go:258-266, :405-406 (manual token),
                  :442-443 (appHandler), :488-496 (syncService)
                  ⚠ Absence is still SILENT at the encryptor itself. The guard is
                    if cfg.Encryption.MasterKey != "" (:259) — an empty key never reaches
                    NewAESEncryptor, so the Warn inside fires only for a key that is
                    present and malformed. Since F55 (⑯) the BOOT now logs it at Error
                    from a different place — cfg.Validate() names encryption.master_key as
                    a critical field — so the operator is no longer told nothing at all.
                    Corrected 2027-01-01; "absence is silent" was unqualified before.
                  ⚠ What disappears: the whole /api/v1/apps subtree (router.go:305-538 —
                    SIXTY route registrations, every report included), /api/v1/sync and
                    the five queue routes nested under it (:611-616) and /sync itself
                    (:600-618), the three manual-token routes (:272-280) and two of the
                    three /internal routes (:702-703, which hang off the same
                    SyncHandler).
                    Corrected 2027-01-01: the subtree is 60 registrations at
                    router.go:305-538, not 56 at :210-419. Both withdrawn plan drafts used
                    a third figure — one said 60, the other 59; the count at HEAD is 60,
                    of which exactly EIGHT name cfg.AppHandler (:311, :312, :313, :316,
                    :329, :330, :526, :529). The other 52 belong to 34 further handlers,
                    each already individually nil-checked inside the block.
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft listed what
                    remains as "/me, preferences, devices, /orgs, /billing, /api-keys,
                    /admin", which reads exhaustive and is not. Re-cited 2027-01-01, the
                    full set of survivors is those seven — /me (:221), /user/preferences
                    (:231-), /devices (:252-), /orgs (:552-), /billing (:542-),
                    /api-keys (:638-), /admin (:648-) — plus /auth/logout (:226),
                    /users/notification-preferences ×2 (:246-247),
                    /integrations/shopify/status (:267), /metrics/aggregate (:290),
                    /demo ×2 (:300-301), /invitations/{token}/accept (:591),
                    /tiers (:596), /chat and /chat/modules (:629, :633), the seven Revenue
                    API routes (:679-690), /internal/sync/daily-catchup (:708) and, outside
                    /api/v1 entirely, /health (:158), /metrics (:173), /graphql (:210-215)
                    and the six webhooks (:195-199, :205).
                  ⚠ A partner hitting that deployment gets a 404 on GET /api/v1/apps —
                    NOT the 503 of ⑤, which fires only for the missing-Firebase cause.
                    See ㉓ for what that renders as, and note that ㉓'s fix (2026-12-31)
                    changes the answer for the 23 report screens, because /orgs still
                    works under this cause so loadApps() is called and the gate sees a
                    real error. Contrast centrepiece row 1c, where the missing thing is
                    the DATABASE and /orgs 404s too.

⑧ WANT: sync work survives a restart, so it runs through a queue rather than in-process
        └─ need: Redis must exist for the queue, and the whole queue subsystem must be
                 skippable when it does not
           ⟹ ADD: redisClient left nil, and the entire queue block — lock manager,
                  processors, two worker pools, recovery, QueueSyncHandler, the daily
                  catch-up scheduler — gated on it
                  backend/cmd/server/main.go:269-277, :1192-1340
                  ⚠ Absence is silent in the same way: the outer guard is
                    cfg.Queue.Enabled && cfg.Redis.Addr != "" (:270), so an unset
                    REDIS_ADDR produces no log at all. A SET address that will not dial
                    does warn (:273-275).
                  ⚠ This subsystem is the ONE exception to the whole policy, and it is
                    worth reading as the counterexample: main.go:547 logs
                    "Sync scheduler skipped — queue enabled but Redis unavailable; no
                    background sync will run" — a line that names the USER-VISIBLE
                    consequence of a missing dependency rather than the dependency.
                    Corrected 2027-01-01: it is no longer the ONLY such line. main.go:1157
                    ("admin scheduler triggers disabled: no redis client (they answer
                    503)") and :568 ("Subscription detail service skipped … /history and
                    /risk-timeline will return 503") are two more, both added since. The
                    pattern spread; it is still not the default.
                  ⚠ What disappears: the five queue routes nested under /sync
                    (router.go:611-616 — /sync/enqueue/{appID} plus the four /sync/jobs
                    routes) and, per that log line, all background syncing. /sync itself
                    survives, since syncHandler needs no Redis. Also lost: the admin
                    trigger publisher, which makes admin.go:96 one of only two reachable
                    "not configured" 503s in the system — and the one whose nilling
                    dependency (Redis) differs from the one gating its route (Postgres),
                    which is precisely why it can fire (centrepiece row 7).
                    Corrected 2027-01-01: the reachable admin site used to be
                    admin.go:201 (catchupSched). The same argument now lands on the
                    trigger publisher at admin.go:96 — admin triggers are published to the
                    scheduler role through Redis rather than called in-process.

⑨ WANT: the product can be run by someone with no Razorpay account
        └─ need: the billing service and its webhook must be absent rather than
                 half-configured
           ⟹ ADD: billingHandler built only when RAZORPAY_KEY_ID is non-empty — and when
                  billingSubRepo and userRepo exist, so it needs the database too
                  backend/cmd/server/main.go:1000-1011 (re-cited 2027-01-01; was :678-691)
                  ⚠ The ONLY optional subsystem in this chain whose optionality has a
                    recorded reason: DECISIONS.md:452, ADR-020 §5 — "Billing routes are
                    optional — server starts gracefully without Razorpay config." It
                    records the what, not why silence was chosen over a startup check.
                  ⚠ What disappears: /webhooks/razorpay (router.go:205) and the
                    /api/v1/billing routes (:542-). Re-cited 2027-01-01.
                  ⚠ Not silent any more: main.go:1030-1032 logs at Error when the key IS
                    set but RAZORPAY_WEBHOOK_SECRET is not — again naming the consequence
                    ("every Razorpay webhook will be REJECTED, so no subscription will
                    ever activate"). The wholly-absent case is still silent.

⑩ WANT: service-to-service callers are rejected when no shared key is configured
        └─ need: the internal route group must not exist without a key
           ⟹ ADD: internalMW built only when INTERNAL_KEY is non-empty, and the whole
                  /api/v1/internal group gated on the middleware
                  backend/cmd/server/main.go:1532-1535, router.go:695-711
                  ⚠ Dead path: InternalKeyMiddleware.Authenticate opens with
                    if m.internalKey == "" → 503 "internal key not configured"
                    (auth.go:200). The middleware is only ever constructed with a
                    non-empty key, so that 503 is unreachable. It is the system's one
                    attempt at "tell the caller the subsystem is unconfigured", and the
                    guard above it makes sure no caller ever sees it.

⑪ WANT: the AI chat answers a caller honestly when no model key is set
        └─ need: a signal at request time rather than at wiring time
           ⟹ ADD: the chat routes stay registered with an empty provider registry, and
                  HandleChat answers 503 "AI provider not configured"
                  backend/cmd/server/main.go:1455-1460 (registry built either way),
                  backend/internal/chat/handler.go:114
                  Re-cited 2027-01-01; was main.go:881-888 and handler.go:88-91.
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
                    not the {error:{code,message}} envelope every other handler uses —
                    and since ⑳'s envelope moved into pkg/apierror, this is now the one
                    503 on the chat surface that does not go through it. Re-cited
                    2027-01-01; the earlier per-line enumeration of the http.Error calls
                    in internal/ has not been re-run. And frontend-flutter has no chat client at all (grep for
                    "api/v1/chat" under frontend-flutter/lib returns nothing; the chat UI
                    lives in the retired Bloc app), so no human has ever seen this 503.
                  ⚠ Recorded correctly: docs/designs/02-ai-chat.md:45 lists this row.

⑫ WANT: push notifications are simply not sent when Firebase Messaging is unavailable
        └─ need: the notification service must tolerate a nil push provider
           ⟹ ADD: a nil PushNotificationProvider interface passed into NewNotificationService
                  backend/cmd/server/main.go:911-919
                  ⚠ CHOICE, not forced, and WRONG: NotificationService never checks it.
                    pushToTokens calls s.pushProvider.SendPush directly
                    (notification_service.go:233). A method call on a nil interface panics.
                    The alternative was already in hand in the same file — the Noop tracker
                    (main.go:380). Reason unrecorded.
                    Re-verified 2027-01-01: still unguarded, still F54, still open.
                  ⚠ Reachable. The live scenario is a credentials file that Auth accepts
                    and Messaging rejects (main.go:246-254): auth works, POST
                    /api/v1/devices works, tokens accumulate, and at the daily-summary hour
                    NotificationScheduler calls SendDailySummary
                    (application/scheduler/notification_scheduler.go:230) → pushToTokens →
                    panic. Re-cited 2027-01-01; the scheduler moved from
                    application/service/ to application/scheduler/.
                  ⚠ The residual finding, and it is a degradation finding rather than an
                    availability one: the panic is CONTAINED. notification_scheduler.go
                    wraps each tick in defer logging.Recover(ctx, "notification-scheduler-tick")
                    (scheduler/notification_scheduler.go:117-118), so the schedule survives
                    and the outcome is: no push went
                    out, one structured Error line "panic recovered in goroutine" carrying
                    goroutine/panic/stack (infrastructure/logging/recover.go:35-39), and nothing else.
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
                    the policy in infrastructure/logging/recover.go:11-29 ("HTTP recovery middleware does
                    NOT cover goroutines it did not spawn … an availability bug wearing a
                    logging bug's clothes").

⑬ WANT: analytics are optional without any call site knowing
        └─ need: a substitute object that satisfies the same interface and does nothing
           ⟹ ADD: NewNoopTracker, selected when MIXPANEL_TOKEN is empty
                  backend/cmd/server/main.go:376-382
                  ⚠ The only optional dependency in the system handled by a null object
                    rather than a nil. It logs its own absence at Info ("Event tracker:
                    noop (MIXPANEL_TOKEN not set)", :381) — the one place a missing env
                    var produces a line that NAMES the variable.

⑭ WANT: an operator or a container runtime can ask whether this process is working
        └─ need: an endpoint that is always present and asserts something about the
                 process's dependencies
           ⟹ ADD: GET /health → HealthHandler.Health, registered unguarded
                  backend/internal/interfaces/http/handler/health.go:106-225, router.go:158
                  ⚠ What it actually asserts, exhaustively, re-read 2027-01-01:
                    (a) whether main.go said a database was configured
                    (WithDatabaseConfigured, health.go:71-75) — "configured but absent"
                    and "configured but the checker is nil" both give 503 "unreachable"
                    (:119-142);
                    (b) if a usable checker exists, Pool.Ping within 5s (:144-151) and,
                    because *PostgresDB also implements SchemaChecker, that
                    schema_migrations is readable, not dirty, and not BEHIND the binary
                    (:160-193) — failure of any gives 503 "degraded";
                    (c) since F88, whether Firebase auth came up (WithAuthConfigured,
                    :52-56, reported at :211-220) — absent auth is 503 with a sentence
                    naming the credentials file.
                    (d) Nothing else. Redis, the encryptor, the worker pools, the
                    schedulers, the Shopify client, OpenAI, Razorpay, and whether any
                    individual handler was constructed are all unexamined.
                  ⚠ Corrected 2027-01-01. This step previously said /health asserts
                    Postgres "and nothing else", and that a server with no auth middleware
                    answers 200. Both were true at 2026-12-17 and are false now: (c) is
                    the single most consequential degradation in the chain (⑥) and
                    /health reports it. The remaining silent ones are ⑦ (the encryptor,
                    which deletes 60 routes) and ⑧-⑩.
                  ⚠ Still true, and still the gap worth naming: a deployment missing
                    ENCRYPTION_MASTER_KEY — the whole /api/v1/apps subtree gone —
                    answers {"status":"ok","database":"connected","schema":"migrated
                    (vN)","auth":"configured"} with HTTP 200.

⑮ WANT: /health's "no database" answer is truthful
        └─ need: the handler's nil check must see the nil that main.go produced
           ⟹ ADD: an explicit WithDatabaseConfigured(db != nil) flag set at the
                  composition root, consulted BEFORE h.db is ever touched
                  backend/cmd/server/main.go:394,
                  backend/internal/interfaces/http/handler/health.go:71-75, :118-142
                  ⚠ FIXED 2026-12-31/2027-01-01 (F52 — 3bfefe2, 31672ca, 7dbd5d0, df4d1ad).
                    This step previously read "ADD (built, and inverted): the h.db != nil
                    check at health.go:43" and concluded "DEAD AND HARMFUL". That was
                    true as written: main.go passed a typed-nil *persistence.PostgresDB
                    into the DBChecker parameter, the interface was therefore non-nil,
                    h.db != nil was true, and Ping dereferenced db.Pool on a nil receiver
                    (postgres.go:40-41) → panic → chimw.Recoverer → HTTP 500, empty body.
                    The "not configured" string could not be produced by that binary.
                  ⚠ What the fix actually is, and why the shape matters: not a guard on
                    Ping (which would have had nowhere to report "unreachable" from except
                    by returning nil, i.e. reporting the database healthy) but a separate
                    fact supplied by the only code that knows it. The switch at :118-142
                    is exhaustive over (dbReported, dbConfigured, h.db) and assigns "ok"
                    only on a branch that positively established health, so an
                    uninterpretable combination cannot fall through to a zero-value 200.
                  ⚠ The residual, and it is narrow: isNilChecker (:87-93) special-cases
                    reflect.Ptr only. A DBChecker backed by a nil map, slice, func or chan
                    would read as usable. The only implementation in the tree is
                    *persistence.PostgresDB, so this is scope, not a defect — recorded
                    here and in the helper's own comment (narrowed 2027-01-01) so a future
                    second implementation does not inherit a silent assumption.
                  ⚠ The trap was known elsewhere in the same file all along: main.go
                    carries a comment "Guard against a typed-nil interface: only pass the
                    event repo when it was actually constructed, so the handler's nil
                    check behaves" — applied to appEventRepo and not to db.
                  ⚠ Why the old test was green: health_test.go called NewHealthHandler(nil)
                    with an UNTYPED nil literal, which really does make the interface nil,
                    and asserted "not configured". It passed and proved nothing about
                    main.go's wiring. That case is still covered, deliberately
                    (health_test.go:190), and the typed-nil case it could not see is now
                    pinned beside it (:146, :277).
                  ⚠ Consequence for the operator, unchanged: the compose healthcheck is
                    wget -qO- http://localhost:8080/health, so a non-200 marks the
                    container unhealthy — but restart: unless-stopped does not act on
                    unhealthy, so nothing happens except a status word in docker ps.

⑯ WANT: the operator is warned at boot about a critical value they forgot
        └─ need: a startup pass over the loaded config that names each missing value
           ⟹ ADD: a cfg.Validate() loop in run(), after logging.Init and before the
                  database connect, logging each warning at a severity that tracks
                  ValidationWarning.IsCritical()
                  backend/cmd/server/main.go:137-139,
                  backend/internal/infrastructure/config/config.go:529-552 (the single
                  criticalConfigFields list + IsCritical), :557 (Validate), :607
                  (HasCriticalWarnings)
                  ⚠ FIXED 2026-12-31 (F55 — cddfd88, cb58b31). This step previously read
                    "⟹ ADD (written, never called)" with "Zero WIRED callers", and that
                    was true: nothing outside config.go called either function. It is now
                    called on every boot.
                  ⚠ Severity is split, deliberately, and the reasoning belongs in this
                    chain: a uniform Error would fire on every healthy dev box that has no
                    Shopify OAuth credentials, which teaches an operator to scroll past
                    Error — recreating the silence ⑯ exists to remove, with extra noise.
                    Only database.password, firebase.credentials_file and
                    encryption.master_key are Error; the rest are Warn. The criticality
                    list lives in ONE package-level var so main.go cannot drift from it.
                  ⚠ Still open, and worth keeping visible: HasCriticalWarnings() has zero
                    PRODUCTION callers even now — only its own definition and a test
                    comment reference it. Nothing refuses to boot, by ADR-068's design;
                    the function that would let something do so is still unused.
                  ⚠ Recorded and WRONG at the time: future.md:129 listed "Config
                    validation | 2026-03-01 | Added Validate() and HasCriticalWarnings()
                    to config.go" under "## Completed" for nine months while it was
                    unwired. The Validate() half is now genuinely true; that entry's own
                    2026-12-30 correction is itself now stale and was re-corrected
                    2027-01-01.
                  ⚠ config.Load itself still validates almost nothing: it fills defaults,
                    optionally reads a YAML file, applies env overrides, and returns. The
                    warnings are Validate()'s job, not Load's — which is why wiring the
                    call, rather than writing new checks, was the whole fix.

⑰ WANT: a deploy that forgot a required secret fails before it serves traffic
        └─ need: the thing that starts the container must refuse when a variable is empty
           ⟹ ADD: compose's fail-fast ${VAR:?msg} form — used twice
                  deploy/cohost/docker-compose.cohost.yml:83 (DB_PASSWORD),
                  :114 (REDIS_PASSWORD)
                  ⚠ Re-counted 2027-01-01: TWENTY-FIVE distinct variables are now
                    interpolated in that file (was 21). Two use the fail-fast form. The
                    set that is only ever substituted silently is unchanged at ELEVEN:
                    ENCRYPTION_MASTER_KEY, INTERNAL_KEY, OPENAI_API_KEY, the five
                    RAZORPAY_*, SHOPIFY_CLIENT_ID, SHOPIFY_CLIENT_SECRET and
                    SHOPIFY_PARTNER_API_URL. The other twelve carry ${VAR:-default}
                    fallbacks. The four variables added since 2026-12-17 all carry
                    defaults, so the silent set did not grow.
                    Corrected 2026-12-17 (review round 1): an earlier draft said thirteen
                    variables were interpolated, which was the count of bare ones, not of
                    all of them.
                  ⚠ Unrelated to this chain but in the same file since 2026-12-31 (F45,
                    c9a414a): every service now carries a json-file logging block with
                    max-size 10m / max-file 3. That bounds OUR containers only; the host
                    default in /etc/docker/daemon.json is unverified and is the
                    operator's to confirm.
                  ⚠ So the deployment-level restatement of this whole chain is one line:
                    ENCRYPTION_MASTER_KEY missing from .env → compose starts → ⑦ fires →
                    the entire /api/v1/apps tree is absent → the client shows an onboarding
                    prompt.
                    Corrected 2027-01-01: "Nothing between those steps emits an error" is
                    no longer true — ⑯'s boot validation now logs encryption.master_key at
                    Error. Everything after that step is unchanged: /health still answers
                    200, the router still 404s, and the client still shows onboarding. The
                    operator has a log line; the customer has the same screen.

⑱ WANT: a client can tell "you have no such thing" from "we are broken"
        └─ need: distinct status codes, and a way for a handler to know which it is
                 holding, since a repository returns a plain error for both
           ⟹ ADD: sentinel errors at the persistence boundary — ErrPartnerAccountNotFound
                  and ErrAppNotFound — plus isNotFoundError matching them with errors.Is
                  backend/internal/infrastructure/persistence/partner_account_repository.go:14,
                  backend/internal/infrastructure/persistence/app_repository.go:14,
                  backend/internal/interfaces/http/handler/app_lookup.go:99-103
                  Re-verified 2027-01-01, all three unchanged.
                  ⚠ Reason recorded, fully and correctly: ADR-042 (DECISIONS.md:901-927) and
                    IMPLEMENTATION_LOG.md:46-54. The incident was a DB outage rendering as
                    $0 KPIs and a false onboarding wizard.
                  ⚠ isNotFoundError knows two sentinels. A third exists —
                    ErrSubscriptionNotFound (subscription_repository.go:18) — and is not in
                    the set, so a missing subscription reaching this helper reads as infra.
                    Re-verified 2027-01-01: still two sentinels, still three in existence.

⑲ WANT: the client reacts to a backend outage as an outage
        └─ need: one status code reserved for "the dependency is down", emitted wherever
                 the request path first touches the database
           ⟹ ADD: 503 "service temporarily unavailable" from the two shared resolvers and
                  from the auth middleware
                  backend/internal/interfaces/http/handler/app_lookup.go:30-34, :45-49,
                  :71-75 · backend/internal/interfaces/http/middleware/auth.go:95, :123
                  Re-cited 2027-01-01 (auth.go moved; app_lookup.go unchanged).
                  ⚠ ADR-042 names exactly these two places, and both do it. Everything a
                    handler does AFTER the lookup is outside the ADR's scope and was never
                    brought in.

⑳ WANT: a genuine bug is distinguishable from an outage in the logs and on the wire
        └─ need: a third code for unexpected errors, and one writer so the envelope is
                 uniform
           ⟹ ADD: one shared package emitting {"error":{"code":…,"message":…}} —
                  apierror.Write(w, status, code, message) and apierror.WriteStatus
                  backend/pkg/apierror/apierror.go:86, :98
                  ⚠ Corrected 2027-01-01. The ADD has CHANGED. This step previously cited
                    writeJSONError in handler/helpers.go:18-27 plus three duplicate copies
                    (middleware/auth.go, the Revenue API's api_key_handler.go and
                    api_key_auth.go). There is now no writeJSONError anywhere in the tree;
                    all four copies were replaced by pkg/apierror, which also carries a
                    two-way drift guard that fails on an undocumented code. The
                    four-copies hazard this step used to record is CLOSED.
                  ⚠ What the package did NOT fix, and is the actual subject of this step:
                    WHICH status a handler picks. Re-counted 2027-01-01 over the 65
                    non-test files in internal/interfaces/http/handler/: 32 emit at least
                    one 503, 27 emit at least one 500, 6 emit both. (Was 29 / 25 / 5 over
                    60 files.) Of the 27 that emit a 500, TWO are unroutable —
                    export_handler.go (ExportHandler) and onboarding_handler.go
                    (OnboardingHandler), both with zero cfg.<Type> references in
                    router.go — leaving **25 LIVE files that answer an outage as a bug**.
                    Re-derived 2027-01-01 (second pass): the first pass that day declined
                    to re-walk this and left the 2026-12-17 figure of 23 standing with a
                    disclaimer here — while centrepiece row 3 went on printing 23 with no
                    caveat at all. A caveat in one section does not travel to the number's
                    other uses, so the number was re-derived instead. The per-file method:
                    grep the non-test files for StatusInternalServerError, take each
                    file's handler type, and count its cfg.<Type> references in router.go;
                    zero means unroutable. webhook_token.go shares AppHandler with app.go
                    and is live.
                  ⚠ Recorded, as a known divergence, in exactly one place:
                    docs/designs/03-forecasting.md:52 — "FACT 500 — note reports use 503
                    (inconsistency)". forecast_handler.go:80 still returns 500.
                  ⚠ The whole external Revenue API bypasses the model: every repo error is
                    500 (subscription_status_handler.go). Line-level cites not re-verified
                    2027-01-01.

CLIENT-HALF CITATION NOTE, 2027-01-01. Steps ㉑-㉕ are cited by file and symbol rather
than by file:line wherever the symbol is unambiguous. The reason is concrete, not
stylistic: these files were under active patch while this re-verification ran — F57b's fix
changes appsOutageOrLoadingGate's signature (it now also takes the OrganizationProvider)
and shifts every line below it in 43 screens. A line number written into a file being
rewritten is stale before the commit lands. Where a line number IS given on this side, it
was read at df4d1ad and may already have moved by a few lines; the symbol is the part to
trust. Backend cites are unaffected and remain file:line.

㉑ WANT: a partner is not shown eleven different outage messages during one outage
        └─ need: a single place above every screen that can replace the content
           ⟹ ADD: the shell-wide override — orgProvider.isServiceUnavailable swaps the whole
                  navigation body for LgServiceUnavailable while keeping the chrome
                  frontend-flutter/lib/shell/app_shell.dart:81-85
                  Re-verified 2027-01-01, unchanged in mechanism.
                  ⚠ CHOICE, not forced: per-screen 503 handling, or a retry inside the
                    Dio interceptor, would both satisfy the NEED. Reason recorded, and
                    unusually fully — ADR-042's "Alternatives rejected"
                    (DECISIONS.md:917-919) names per-screen handling ("required changes to
                    every screen; shell-level is DRY"), interceptor-level retry ("too
                    aggressive") and health-check polling ("adds complexity").
                  ⚠ It is driven by ONE request: OrganizationProvider.loadOrganizations
                    (organization_provider.dart:68-), the only place the flag is set
                    (:89) or cleared (:71). GET /api/v1/orgs is a login-time call, so
                    the override is effectively a boot-time condition. A database that dies
                    mid-session never flips it.
                  ⚠ It cannot fire for most of the degradation this document is about: if
                    orgHandler is nil the /orgs route is absent (router.go:552) and the
                    client gets 404, which is not 503.
                    Corrected 2027-01-01, with one exception that is now real: if the
                    absent thing is FIREBASE, ⑤'s NotFound handler answers 503 for
                    /api/v1/orgs like every other /api/v1 path, so the shell override DOES
                    fire for that one cause — and is then the only place in the product
                    that states a host-level truth to the customer.

㉒ WANT: a screen that fails on its own still says so
        └─ need: the same flag per screen, since ㉑ only covers the org call
           ⟹ ADD: a _isServiceUnavailable field set on statusCode == 503 in each provider —
                  26 of the 39 providers carry it
                  frontend-flutter/lib/providers/churn_provider.dart:11, :22 (the idiom),
                  apps_provider.dart:148-149, dashboard_provider.dart:200
                  Re-counted 2027-01-01: still 26 of 39 providers carry the field.
                  ⚠ Per-screen 503 handling is exactly the alternative ADR-042 rejected in
                    ㉑. It was built anyway, afterwards, on **24 screens** — re-derived
                    2027-01-01 (second pass; 23 at 2026-12-17). The 26 files that render
                    LgServiceUnavailable are those 24 screens (the Dashboard, 22 reports
                    and plan_labels_screen), plus the shell (㉑) and the shared apps gate
                    (㉓), neither of which is a per-screen instance.
                  ⚠ Corrected 2027-01-01 — this ⚠ is now OBSOLETE, and ㉓'s fix is why. It
                    said "exactly two providers set the flag and have no reader —
                    AppsProvider and DashboardProvider", and that apps_screen.dart reads
                    neither. Both now have readers: AppsProvider's flag and error are read
                    by appsOutageOrLoadingGate at 43 call sites including apps_screen.dart
                    itself, and DashboardProvider's at dashboard_screen.dart's isServiceUnavailable branch (~:120).
                    LgServiceUnavailable now has 26 render sites, not 24.

㉓ WANT: a screen picks the right one of the three failure widgets
        └─ need: an ordering, since more than one condition can hold at once
           ⟹ ADD: one shared gate, appsOutageOrLoadingGate(appsProvider, orgProvider), called
                  FIRST in
                  each screen's build() and returning non-null when the ORG fetch or the
                  apps fetch failed or is in flight — org first, because the apps fetch is
                  downstream of it and never runs at all when the org load fails
                  frontend-flutter/lib/core/utils/apps_gate.dart, func
                  appsOutageOrLoadingGate · churn_screen.dart, the appsGate call at the
                  top of build() and the LgEmptyState / isServiceUnavailable / LgErrorState
                  branches below it
                  ⚠ Cited by SYMBOL, not by line, and deliberately — see the note at the
                    head of the client half below.
                  ⚠ CHANGED 2026-12-31 (F57 ordering half — 91d35c8, cbb01c3). This step
                    previously read "an early-return ladder in each screen's build():
                    apps-empty → service unavailable → error → loading → data", and its
                    whole point was that the ladder asked the wrong object first. 43
                    screens now call the shared gate before their own empty check, so the
                    first question is "did the apps fetch fail?" and not "is the apps list
                    empty?".
                  ⚠ The ordering is still a convention rather than a type, and as of
                    2027-01-01 the thing enforcing it is a TEST THAT RENDERS, not one that
                    reads source. error_before_empty_test.dart remains a discovering
                    presence check — it walks the screens and fails naming any that renders
                    the onboarding empty state without calling the gate in the same method
                    — but it deliberately no longer claims the gate's RESULT is rendered.
                    Six successive versions of that claim each passed a probe that dropped
                    the gate (line-position; then control flow; then braces inside string
                    literals; then a commented-out call; then a call whose result was
                    computed and discarded while the onboarding return below it satisfied
                    the check). Hand-parsing Dart source was not converging, so the claim
                    was narrowed to what it can support and the real protection moved to
                    apps_gate_archetype_org_failure_test.dart, which pumps one screen per
                    archetype with a failing OrganizationProvider and asserts the
                    onboarding copy is ABSENT. A test that runs the widget cannot be
                    defeated by a formatter, a comment or a brace in a string.
                  ⚠ CHANGED AGAIN 2027-01-01 (third pass, d85a3d8 + ae88338). The
                    PERMANENT half below is now FIXED and the text after this note is kept
                    as the record of what it was. Two things changed: the gate takes
                    orgProvider and consults org.isServiceUnavailable / .error / .isLoading
                    BEFORE the apps-level checks; and OrganizationService.listOrganizations
                    and .getOrganization no longer swallow non-503 DioExceptions into []
                    and null respectively — that swallow was the root cause, turning the
                    no-database boot's 404 into "this account has zero organizations"
                    before the signal ever reached the provider, where no gate could have
                    recovered it. WHAT REMAINS OPEN is only the narrow case: the client
                    still has no "not asked yet" state, so between a screen's first frame
                    and its load settling, apps == [] with no error and no loading is
                    indistinguishable from an empty account. With the org signal now
                    flowing that window is about one frame on self-loading screens rather
                    than a whole session on 23 of them.
                  ⚠ WAS (until 2027-01-01): STILL OPEN, and ordering alone cannot close it. The gate fires on
                    apps == [] AND error == null AND isLoading == false, which is also the
                    state before loadApps() has EVER run — the client has no "not asked
                    yet" state. apps_screen.dart SELF-loads from its initState via
                    addPostFrameCallback, so there the window is about one frame. The
                    Dashboard and all 22 report screens do NOT self-load: their apps come
                    only from app.dart:516-525, which calls loadApps() solely when
                    orgProvider.currentOrg != null && orgProvider.error == null (:521).
                    A non-503 failure of /orgs leaves that condition false for the rest of
                    the session, so those 23 screens render onboarding PERMANENTLY. See
                    centrepiece row 1c.
                    Corrected 2027-01-01 (second pass): a first write-up called this a
                    one-frame flash on apps_screen. apps_screen is the MILDEST case, not
                    the representative one.
                  ⚠ Superseded 2027-01-01. The 2026-12-17 evidence was that LgEmptyState
                    preceded isServiceUnavailable preceded LgErrorState in 23 of 23 files
                    (churn_screen 90 < 102 < 116, ledger_recon_screen 78 < 88 < 92,
                    customer_insights_screen 108 < 118 < 122). Those orderings still hold
                    within each screen's own provider; what changed is that the apps gate
                    now runs above all three.
                  ⚠ The bug was never a screen that got the order wrong; it was the order
                    itself. The old first gate read AppsProvider.apps.isEmpty — a
                    DIFFERENT provider, whose failure the gate could not see — so an empty
                    apps list from a 404 (⑦), a 503, or a real new account all rendered as
                    "No data yet · Connect your Shopify app to see churn."
                    Corrected 2027-01-01: the shared gate consults that provider's own
                    error and 503 flags first, so after the fetch has SETTLED the three
                    cases are distinguishable. Before it settles they are not, which is
                    the first-frame hole above. The lesson the step was written for is
                    unchanged: a precedence ladder must ask the object that can fail.

㉔ WANT: a partner whose backend was down for twenty seconds does not have to do anything
        └─ need: a timer that re-issues the failed request
           ⟹ ADD: DashboardProvider's bounded retry — 3 attempts, 15s apart, cancelled on
                  success and on dispose
                  frontend-flutter/lib/providers/dashboard_provider.dart:27 (_retryTimer),
                  :200-201 (set and scheduled on 503), :223-224 (_scheduleRetry),
                  :231-232 (_resetRetry). Re-cited 2027-01-01.
                  ⚠ It is the only one. Re-run 2027-01-01: grep Timer( across
                    frontend-flutter/lib still returns four non-periodic timers — this one
                    and three 300ms search debounces (store_provider.dart:205,
                    subscription_provider.dart:271, events_provider.dart:219; all three
                    moved). Every other retry in the app is a button.
                  ⚠ Recorded: ADR-042's consequences (DECISIONS.md:923) — "Auto-retry
                    (3x at 15s) recovers automatically when DB comes back" — and
                    IMPLEMENTATION_LOG.md:69. Both describe it as a property of the system;
                    it is a property of one provider.

㉕ WANT: the outage screen tells the partner what is happening
        └─ need: copy on LgServiceUnavailable describing the system's behaviour
           ⟹ ADD: "The backend service is unreachable. Retrying automatically..." plus an
                  optional "Retry Now" button
                  frontend-flutter/lib/widgets/lg_service_unavailable.dart:26, :30-37
                  ⚠ Corrected 2026-12-30 (F57, message half) and re-verified 2027-01-01.
                    The copy is no longer unconditional: LgServiceUnavailable takes an
                    autoRetrying bool defaulting to FALSE, and the message is "Retrying
                    automatically…" only when a caller passes true. The one caller that
                    does is dashboard_screen, whose provider has the only real Timer. The
                    sentence used to be false at every one of its render sites; it is now
                    true at the one that makes it.
                  ⚠ Corrected 2027-01-01, and this one is a straight reversal. The step
                    used to read: "the one provider that does retry never renders this
                    widget — dashboard_screen.dart:79-84 checks dp.error before any 503
                    test". It does not any more. dashboard_screen.dart tests
                    dp.isServiceUnavailable at :119, BEFORE dp.error at :130, and the
                    503 branch renders LgServiceUnavailable with autoRetrying: true. The
                    widget built to say "retrying automatically" is now rendered by the
                    one screen where the sentence is true.
                    Also corrected: the Dashboard's !hasApps gate at the old :57 is now
                    the shared apps gate at :72 (㉓), so it is no longer a 24th screen
                    rendering onboarding on an AppsProvider FAILURE. It still renders
                    onboarding when AppsProvider was never ASKED — centrepiece row 1c.

CONSUMER: the partner, who reads the result through three widgets — LgEmptyState,
          LgErrorState and LgServiceUnavailable, in 49 / 43 / 26 files at 2027-01-01
          (was 70 / 41 / 24 call sites at 2026-12-17, counted differently) — and the
          operator, who reads it through Info lines that are present, zero that are
          absent, and a /health that answers for Postgres and, since F88, for Firebase.
```

## Seven ways to be missing, and what each looks like to a partner

The seven are distinguished by *where* the dependency fails, not by which dependency it is.
This list is exhaustive over the paths in the slab; it does not cover data that is merely
stale, which is `freshness-and-refresh.md`'s subject.

*Corrected before publication:* a first draft listed six and omitted row 7 — the mode its
own step ⑪ describes. *Corrected again 2026-12-17 (review round 1):* rows 5 and 6 both
overstated. *Corrected again 2027-01-01:* **row 1 now has two statuses, not one**, and
**row 5 has no live instance left**. See the notes under the table.

| # | How it fails | Produced by | Status | What the partner sees |
|---|---|---|---|---|
| 1a | Subsystem never constructed → route absent, **cause is the encryptor (⑦)** | ③④⑦ | 404, JSON `{"error":"not found"}` | `/orgs` still works, so the apps fetch IS issued and fails: `LgErrorState` via the shared apps gate (㉓, fixed 2026-12-31), after about one frame of onboarding on `apps_screen` |
| 1c | Subsystem never constructed → route absent, **cause is the database (①, ADR-068's accepted boot)** | ①③④ | 404, and on `/orgs` too | **Permanent "Connect Your First App" / "No data yet" on the Dashboard and all 22 report screens.** They never self-load; `app.dart:521` gates `loadApps()` on `currentOrg != null && error == null`, and a 404 sets `error` without `isServiceUnavailable` (`organization_provider.dart:87-90`), so neither the shell override (㉑) nor the apps gate (㉓) ever fires. Added 2027-01-01 — the worst mode in this table, and it was not in the table |
| 1b | Route absent, **cause is a missing Firebase credential** | ⑥⑤ | **503**, JSON body naming the credentials file | `LgServiceUnavailable` — and because `/api/v1/orgs` 503s too, the shell-wide override (㉑) fires and replaces every screen at once. Added 2027-01-01; F88 built this |
| 2 | Subsystem present, dependency down, handler on the 503 path | ⑲ | 503 | `LgServiceUnavailable` — *"Service Temporarily Unavailable … Retrying automatically…"*, which is not happening (㉕) |
| 3 | Same outage, handler on the 500 path (**25 live files**, re-derived 2027-01-01; 23 at 2026-12-17) | ⑳ | 500 | `LgErrorState` — *"Something went wrong · Server error. Please try again later."* The interceptor maps 500, 502 and 503 to one string (`core/network/api_client.dart:136`, `:142`), so only the provider's own `statusCode == 503` test keeps 2 and 3 apart at all |
| 4 | Subsystem present, query returns no rows | — | 200 | `LgEmptyState`, or `$0`. The honest case |
| 5 | A substitute answers in place of real data | — | — | **No live instance as of 2027-01-01.** Both cited sites were deleted (ADR-055 / F15); `metrics.go:850-856` now carries a comment recording the branch that used to fabricate `50000 + hash(app.Name)%100000` cents. The mode is kept in this table because it is the one a reader should still look for — see `freshness-and-refresh.md` ⑩ |
| 6 | A nil interface is dereferenced | ⑫ | a recovered panic | Background path only since F52 closed ⑮'s request-path instance: `logging.Recover` contains it (`scheduler/notification_scheduler.go:117-118`) — the work silently does not happen and one Error line is written. The request-path 500 is gone |
| 7 | Route survives, but a collaborator was never injected → the handler says so | ⑪ | 503 with a specific message | Identical to row 2 — the provider only tests `statusCode == 503`, so "trend provider not configured" and "the database is down" are the same screen |

*Corrected 2027-01-01:* the summary below used to read "Three of the seven — 1 (when it
hits the apps list), 4 and 5 — render as a healthy, empty or normal product. Of those,
only 4 is telling the truth." At HEAD it is **one and a half**: row 4 (honest), and row 1a
only for the single frame before the apps fetch settles — and row **1c is worse than any
row in the 2026-12-17 table**, because it is permanent. Row 5 has no instance and row 1b
now states the cause. Row 7 is still the only mode in which the backend states the real
cause *in words* and the client throws the words away — and row 1b is the first mode in
which a cause reaches the customer at all.

**Row 5, emptied 2027-01-01.** Both fabrications the 2026-12-17 note settled on —
`metrics.go:259-265` (a fabricated period when the aggregator returned nothing) and
`:449-456` (a per-app summary hashed from the app's name when `SubscriptionCount == 0`) —
have been DELETED. `metrics.go:843-856` carries the record of the second one, and the
no-aggregator arm of `main.go:455-473` now produces a handler whose metrics routes answer
503 rather than invent figures (ADR-055, F15). The 2026-12-17 analysis is kept below
because its *argument* is the one this document most needs a reader to be able to run.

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

**Row 7 in full, re-derived 2027-01-01: the split is still two live / eight dead, but the
sites and the arguments have changed.** Ten sites still answer "<thing> not configured"
rather than removing the route, and ten is still the number — but only four of the ten are
the same lines. At HEAD they are `admin.go:96`, `:189`, `:437`, `app.go:102`,
`metrics.go:321`, `review.go:119`, `subscription.go:372`, `:426`, `:491`, and
`chat/handler.go:114`.

**The ten are the HANDLER-layer sites, and that scope is deliberate — the row is not
exhaustive over the whole tree.** There is an eleventh, in middleware:
`internal/interfaces/http/middleware/auth.go:200`, `"internal key not configured"`. It is
excluded here because ⑩ already settles it, and because it is the one instance where the
structural rule is enforced by construction rather than merely satisfied:
`InternalKeyMiddleware` is only ever built with a non-empty key, so the branch cannot run.
*Added 2027-01-01 — the row read as exhaustive and was not.*

**Two are reachable.** `admin.go:96` — `h.triggers` is attached only when
`redisClient != nil` (`main.go:1154-1155`), while the `/admin` routes are gated by
`adminRepo`, i.e. by Postgres. Different dependency, live 503. And `chat/handler.go:114`,
which needs only a missing `OPENAI_API_KEY`. `main.go:1157` now logs the first one at boot
("admin scheduler triggers disabled: no redis client (they answer 503)").

*What changed here, and it is worth stating:* the reachable admin site is no longer
`admin.go:201`'s `catchupSched`. Admin triggers are now PUBLISHED to the scheduler role
through Redis instead of being called in-process, so the same argument — "nil'd by Redis,
gated by Postgres" — lands on the publisher rather than the scheduler handle. The
conclusion survived the refactor; the citation did not.

**Eight cannot fire,** and all eight for the same structural reason as before: the
collaborator is derived from `db`, so its absence also removes the route.
- `app.go:102` (`partnerClient`) and `review.go:119` (`appStoreScraper`) guard
  collaborators built unconditionally (`main.go:439`, `:1084`).
- `admin.go:189` (`auditor`) and `:437` (`readModelBuilder`) are built from db-derived
  values only (`main.go:1102`, `:856`), so whenever `adminRepo` exists — the sole
  condition for `adminHandler` (`:1143`) — both exist too.
- `metrics.go:321` is in `GetMetricsTrend`, registered at `router.go:335` inside
  `if cfg.AppHandler != nil && cfg.AuthMW != nil`; a nil `trendProvider` means the
  no-aggregator arm ran, which means a db-derived repo was nil, which nils `appRepo` and
  removes the route.
- `subscription.go`'s three need re-reading, because **the old argument for them is
  dead**. They used to be dismissed as "no routes in `router.go`, and `SetDetailService`
  has no caller". Both halves are now false: F144/F145 routed `/history` and
  `/risk-timeline` (`router.go:351`, `:352`) and wired `SetDetailService`
  (`main.go:563`), and `main.go:568` even logs a warning predicting the 503. They are
  nonetheless still dead, by the structural rule: the detail service is nil only when
  `txRepo` (`main.go:361`) or `subscriptionEventRepo` (`:370`) is nil, and both are
  assigned inside the same `if db != nil` block (`:357`) as `subscriptionRepo`, whose
  absence nils `subscriptionHandler` and removes the routes. The guard and the warning
  are defensive, not reachable.

`subscription.go`'s three are the instructive ones now, for the same reason
`admin.go:136` was in 2026-12-17: they are the sites that LOOK reachable — routed, wired,
with a boot warning written specifically about them — and are not. The test is not
"does this look plausible" but "walk the collaborator to its leaves".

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

*Corrected 2027-01-01 (fourth pass, against a changed tree).* A fourth pass also gives
2/8, but it is not the same 2/8 — four of the ten sites moved or were replaced, and the
argument retiring `subscription.go`'s three was itself retired. That is the point of
re-walking rather than re-reading: the conclusion was stable and every citation under it
was not.

*Recorded and previously WRONG, now partly true:* `future.md` listed "Subscription detail
view | 2026-03-01 | GET /api/v1/subscriptions/{id}, /history, /risk-timeline" under
"## Completed" while the routes did not exist. F144/F145 since built them
(`router.go:344`, `:351`, `:352`), so the entry is now accurate — by the tree catching up
with the tracker rather than the other way round.

Taken together, rows 5 and 7 carry the same lesson, which is the one ①–④ make inevitable:
**a per-request fallback for a missing dependency is unreachable whenever that same
dependency also removes the route.** The composition root deletes the surface before the
handler gets a chance to apologise for it.

**The rule has a boundary, and the boundary is what makes it usable.** The dependency that
nils the collaborator must be the *same* one that gates the route. Where they differ, the
fallback is live, and the two survivors are exactly those cases: `admin.go:96`'s trigger
publisher is nil'd by Redis while its route is gated by `adminRepo`, i.e. by Postgres (⑧);
and `chat/handler.go:114`'s provider is nil'd by `OPENAI_API_KEY` while its route is gated
by Postgres and Firebase (⑪). So the test to apply to any new "not configured" branch is
one question: *is the thing that can make this collaborator nil also the thing that
decides whether this route is registered?* If yes, the branch is decoration.
`readModelBuilder` (`admin.go:437`) and `metrics.go:321` are the decorative instances;
`admin.go:96` and the chat 503 are the real ones. Re-cited 2027-01-01.

**What a partner cannot determine, from inside the product:** whether this deployment has
the feature at all. The difference between "the operator did not set
`ENCRYPTION_MASTER_KEY`" and "you have not connected an app yet" is, on screen, still
nothing — *corrected 2027-01-01* to "still nothing, but for a shorter moment and one cause
fewer". ㉓'s gate makes the settled state an error rather than an invitation, F88 makes
the Firebase cause say so outright, and ⑯ puts a line in the log. The encryptor cause —
60 routes, every report — remains a 404 that the client can only describe as "not found",
with `/health` answering 200 throughout.

## Detail

> **Toggle-level re-verification, 2027-01-01.** The ⑤ end-to-end trace and the ⑮ demo
> below were both re-walked and are marked inline. The ① optional-subsystem table has had
> its guard citations refreshed. The "Where the reasons were looked for" search log, the
> ⑳ per-file breakdown and the ㉓ per-screen line table are **2026-12-17 evidence, not
> re-run** — each says so in its own opening line. They are kept because the method is
> reusable; do not cite their numbers as current.

<details><summary>Where the reasons were looked for</summary>

*Searched 2026-12-17. NOT re-run 2027-01-01 — `future.md`'s two wrong entries have both
changed status since (see ⑯ and centrepiece row 7), and `main.go`'s comment inventory has
grown. Treat this as a record of the method.*

Searched, per the constraint, before writing any `reason unrecorded`:

- **`DECISIONS.md`** — ADR-042 in full (`:901-927`); grep for `graceful|degrade|start without|optional`. Two hits that bear on this chain: ADR-020 §5 (`:452`, billing routes optional) and ADR-042. Nothing on the nil-guard policy itself, `/health`, or startup validation.
- **`IMPLEMENTATION_LOG.md`** — `:46-72` is ADR-042's implementation note, accurate about the backend and split across **both** clients under explicit headings. `:59-63` is the Bloc half (`api_dashboard_repository.dart`, `dashboard_page.dart`, `dashboard_bloc_test.dart` — all in the retired `frontend/app/` tree; none of those filenames exists under `frontend-flutter/`), and `:65` heads "Frontend (`frontend-flutter/` — Provider):" with `:66-72` documenting the **live** client, including `:68` (the AppsProvider flag that ㉒ shows has no reader) and `:69` (the dashboard auto-retry of ㉔). *Corrected 2026-12-17 (review round 1):* an earlier draft characterised the whole block as describing "a client that no longer ships", which contradicted this document's own later citations of `:68` and `:69` as records about the live app.
- **`future.md`** — `:129` claims config validation shipped (⑯); `:126` claims the subscription detail endpoints shipped (centrepiece row 7). Both are in the "## Completed" table and both are false. No entry proposes wiring either, and the "Technical Debt / Code Quality" section below does not mention them.
- **`verification.md`** — `:253-259`, **seven** manual checks for ADR-042, every one of them `- [ ]`. *Corrected 2026-12-17 (review round 1): an earlier draft said six.* They include `:259` "AppShell intercepts 503 globally — no per-screen leaks to empty-state UI", which ㉓ falsifies on **24** screens (23 at 2026-12-17; re-derived 2027-01-01 with ㉒ — the other two of the 26 rendering files are the shell and the shared gate, neither a per-screen instance), and `:254` "confirm … UI with cloud_off icon across all screens (Dashboard, Stores, Subscriptions)" — *this next claim was true at 2026-12-17 and is now PARTLY FALSE, corrected 2027-01-01:* `screens/stores/` and `screens/subscriptions/` still contain no reference to the widget, but `screens/dashboard/dashboard_screen.dart` acquired one when F57's ordering fix landed, so one of the three checks `:254` asks for can now actually be performed. `:281` and `:284` do tick `/health` returning `{"status":"ok","database":"connected"}` against staging.
- **`PROD_TEST_TRACKER.md`** — no 503, health, or configuration entries.
- **`docs/developer/` (40 files)** — grep for `503|Service Unavailable|service temporarily unavailable`: no hits. The developer docs do not cover the error model.
- **`docs/designs/` (18 as-built docs)** — **seven** relevant cites across five files, all accurate: `01-reports-platform.md:46` (every report error is 503 per ADR-042), `02-ai-chat.md:45` (⑪), `03-forecasting.md:52` (the 500 divergence, ⑳), `15-auth.md:46` (DB error → 503), `:47` and `:53`, and `17-export.md:11` (the unrouted export handler). *Corrected 2026-12-17 (review round 1): an earlier draft said "four relevant hits" and then listed more than four.* The most important of them is `15-auth.md:47`, which records this chain's core mechanism verbatim — "Firebase unconfigured | `AuthMW == nil` | **FACT (verified)** routes not registered → 404 (fail-closed)" — i.e. ⑥ and centrepiece row 1 were already written down, once, in the one documentation set that got this subject right. `:53` records the absence of alerting on auth-path 503s, which ⑫ now shows applies to recovered background panics too.
- **Code comments** — five carry a recorded reason: `main.go:350-355` (the typed-nil guard applied to `appEventRepo`), `main.go:1018-1021` (the deliberate non-recovery of the serving loop), `health.go:54-56` (why the schema check exists beyond a ping), `notification_scheduler.go:62-63` (why recovery wraps each tick rather than `run()`) and `infrastructure/logging/recover.go:11-29` (the 20-line rationale for the whole goroutine-recovery policy). `main.go:836-838` records why audit pruning is opt-in. *Corrected 2026-12-17 (review round 1): an earlier draft said three and missed both recovery comments — see ⑫.*
- **Commit bodies** — `git log -S "db = nil"` and `-S "Server will start without database connection"` over `cmd/server/main.go` both return exactly one commit, `3f2b939`, whose body lists "Add PostgreSQL connection pool with health check" and says nothing about the fallback.

</details>

<details><summary>① — how many subsystems are really optional, and by what test</summary>

The test used: *a dependency whose absence is tolerated at boot by an explicit guard in
`cmd/server/main.go`, rather than aborting `run()`.* Ten satisfy it:

| # | Subsystem | Guard (re-cited 2027-01-01) | Removes HTTP surface? | Logs when the var is simply unset? |
|---|---|---|---|---|
| 1 | Postgres | `main.go:144-153` | yes — nearly everything | yes (but see ①: almost unreachable) |
| 2 | Firebase Auth | `:224-232`, `:1492-1501` | yes — 122 of 141 registrations | yes, at **Error**, and `/health` now reports it (F88) |
| 3 | Firebase Messaging | `:246-254` | no | no (`CredentialsFile != ""` short-circuits) |
| 4 | AES encryptor | `:258-266` | yes — the `/apps` tree (60 routes), `/sync`, manual token | no at the guard; **yes at boot since ⑯** (critical field, Error) |
| 5 | Redis | `:269-277` | yes — the 5 `/sync/jobs` routes, plus admin triggers answer 503 | no at the guard; `:1157` warns about the admin consequence |
| 6 | Mixpanel | `:376-382` | no — Noop substitute | **yes**, naming the variable |
| 7 | Razorpay | `:1000-1011` | yes — `/billing`, `/webhooks/razorpay` | no for the key; Error for a present key with no webhook secret (`:1030-1032`) |
| 8 | OpenAI | `:1455-1460` | no — 503 at request time | no |
| 9 | Internal key | `:1532-1535` | yes — `/api/v1/internal` ×3, and `/metrics` | no |
| 10 | Audit retention | `:1347-1352` | no — no pruning runs | no |

Six remove surface; four change behaviour behind an unchanged surface. *Corrected
2027-01-01:* the headline claim used to be "**Of the ten, one — Mixpanel, the least
consequential — logs the name of the variable it did not find.**" That is no longer the
shape of it. Firebase Auth now logs at Error and says what is lost; the encryptor and the
DB password are named at boot by ⑯'s validation loop; Redis's admin consequence is warned
at `:1157`. The honest current statement is: **three of the ten are now announced by name
at boot, and the other seven are still gated on `!= ""` and silent by construction** —
with the encryptor, the most consequential of them, announced only by ⑯'s generic
validation line and never by the guard that actually deletes the routes.
Dependency 9 also now gates `/metrics` (`router.go:172-173`), which it did not in
2026-12-17.

Deliberately excluded, and why: `QUEUE_ENABLED` (a mode toggle, not a dependency — it
selects between the in-process scheduler and the queue); `SHOPIFY_PARTNER_API_URL` (an
override of a default, the client at `main.go:439` is always built);
`cfg.Database.MigrationsPath` (an eleventh silent `!= ""` guard, and it does skip
migrations entirely when cleared, but it names a directory shipped in the image and
defaults to `"migrations"`, so it is not an external dependency; *added 2026-12-17, review
round 1*); the Noop email sender (not configurable — there is no real sender to
configure); and the per-repo optional wirings inside the first `db != nil` block
(`shopRepo`, `reviewRepo`, `appEventRepo`, `snapshotRepo`), which are all consequences of
dependency 1 rather than dependencies of their own.
*Line numbers in this paragraph dropped 2027-01-01 rather than refreshed: they name things
this table does NOT cover, so a stale cite here is pure maintenance cost. A new exclusion
since: `ROLE` and `WEBHOOK_VERIFY_MODE`, both mode toggles on the same grounds as
`QUEUE_ENABLED`.*

</details>

<details><summary>⑤ — tracing one missing variable end to end</summary>

*Re-walked 2027-01-01 against HEAD. Three of the eleven steps changed; the destination did
not, except on `apps_screen`'s one frame — and, for the no-database variant, not at all
(centrepiece row 1c).*

`ENCRYPTION_MASTER_KEY` absent from `.env` on the Hetzner box:

1. `docker-compose.cohost.yml:300` substitutes `""`. Compose does not object (⑰).
2. `config.Load` fills defaults and applies env overrides; `cfg.Encryption.MasterKey` is `""`.
3. **CHANGED.** `main.go:137-139` runs `cfg.Validate()`. `encryption.master_key` is in `criticalConfigFields` (`config.go:535-539`), so the boot writes an **Error** line naming it (⑯). *This step did not exist on 2026-12-17; it read "No validation runs".*
4. `main.go:259` — the `!= ""` guard is false. `encryptor` stays nil. Nothing is logged **here**.
5. `main.go:442` — `appHandler` requires `encryptor != nil`. Not built. Its "App handler initialized" Info line simply does not appear among the others.
6. **CHANGED.** `router.go:305` — `if cfg.AppHandler != nil && cfg.AuthMW != nil`. The whole `/api/v1/apps` subtree, **60** registrations (`router.go:305-538`), is never created. *Was 56 at `:210-419`.*
7. `/health` pings Postgres, reads `schema_migrations`, reports Firebase as configured, and returns 200 (⑭). The container is healthy.
8. The client calls `GET /api/v1/apps`. chi has no route. `AuthMW` is present, so the NotFound handler (⑤) takes its 404 arm: `{"error":"not found"}`.
9. `_ErrorInterceptor._mapError` turns 404 into `"The requested resource was not found."` (`core/network/api_client.dart:136`) and rewraps the `DioException`.
10. `AppsProvider.loadApps` catches it, finds `statusCode != 503`, sets `_error` (`apps_provider.dart:152`). The list stays `[]`.
11. **CHANGED.** `apps_screen.dart`'s `build()` calls `appsOutageOrLoadingGate`, which now reads `_error` and renders `LgErrorState` (㉓). *Was: "sees an empty list and renders Connect Your First App. It never reads `_error`."* `apps_screen` self-loads from its `initState`, so it only shows onboarding for about the one frame before `addPostFrameCallback` runs.
11b. **Not changed, and this is the trace's real tail for the no-DATABASE variant.** Under a missing encryptor `/orgs` still works, so step 11 holds everywhere. Under a missing DATABASE, `/orgs` 404s as well, `app.dart:521` never calls `loadApps()`, and the Dashboard and 22 report screens — none of which self-load — render onboarding for the whole session. *Added 2027-01-01 (second pass).*
12. Every report screen's first gate is the same shared gate, so they behave the same way.

Twelve steps, one missing variable. Two artefacts now change where none did: an Error line
at boot, and an error card instead of an invitation. `/health` is still green and the
customer still cannot tell an unconfigured deployment from an empty account.

</details>

<details><summary>⑮ — the typed-nil interface, demonstrated (the bug, now fixed)</summary>

*This toggle describes the defect as it stood until 2026-12-31. It is kept because the
mechanism is the thing worth knowing — the fix is in ⑮ itself.*

`NewHealthHandler(db DBChecker)` is called with `db` of static type
`*persistence.PostgresDB` (`main.go:394`). Go boxes a nil pointer into a non-nil interface:

```go
type P struct{ Pool *int }
func (p *P) Ping() error { _ = *p.Pool; return nil }
type C interface{ Ping() error }

var p *P
var c C = p
c == nil        // false
c.Ping()        // panic: invalid memory address or nil pointer dereference
```

`PostgresDB.Ping` is `return db.Pool.Ping(ctx)` (`postgres.go:40-41`) — reading field
`Pool` off a nil receiver, which is the panic. `chimw.Recoverer` (`router.go:146`)
converts it to a 500 with no body, so the response was neither the 200 `"not configured"`
the handler intended nor the 503 `"degraded"` it uses for a real DB failure.

Because ① shows `db` is almost never nil in the first place, this was a latent bug rather
than a live one — but it was the *only* code path that would have told an operator the
database was absent, and it was the one path a test certified.

**Why the fix is shaped the way it is.** Guarding `Ping` looks like the obvious repair and
is the wrong one: a guarded `Ping` has nowhere to report "unreachable" from except its
return value, and returning `nil` reports the database HEALTHY — an unreachable database
green forever, which is strictly worse than a 500. The fix therefore supplies the fact
from the only place that has it (`WithDatabaseConfigured`, `main.go:394`) and checks it
before `h.db` is touched at all. `isNilChecker` (`health.go:87-93`) remains as the
backstop for the case where the two disagree, and it is deliberately narrow: nil interface
or nil pointer, nothing else, because `*persistence.PostgresDB` is the only implementation
in the tree.

</details>

<details><summary>⑳ — which handlers bypass the three-state model</summary>

*Counted 2026-12-17 over the 60 non-test files then in
`internal/interfaces/http/handler/`. There are 65 now, and the file-level totals are 32 /
27 / 6 (see ⑳). The per-file breakdown below has NOT been re-walked; it is here for the
method and for the named examples, not for its numbers.*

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
  That leaves 23 live files. *Re-derived 2027-01-01: **25** live of 27 emitting files, the
  two unroutable ones still being `export_handler.go` and `onboarding_handler.go`. See ⑳
  for the method; this paragraph's 2026-12-17 figures are superseded by it.*

The split is chronological, not principled: the report handlers written after ADR-042
copied `writeJSONError(w, http.StatusServiceUnavailable, "service temporarily unavailable")`
from each other, and nothing went back to the handlers written before it. The shared
resolvers both sides call (`app_lookup.go`) do return 503 — so the *same request* can answer
503 if it fails during app resolution and 500 if it fails two lines later.

</details>

<details><summary>㉓ — proving the precedence, and why the first gate was the wrong one</summary>

*This is the 2026-12-17 evidence for the defect. It was fixed 2026-12-31 across 43 screens
(㉓); the line numbers below are from before that patch and will not match the files. Kept
because "first-occurrence line number per file" is the cheap proof technique that found
it, and because the fix's own guard is a machine-checkable version of exactly this table.*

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

The gate was correct in intent: a report about an app you have not connected is
meaningless. It was wrong in dependency: it asked a provider whose own failure it could
not observe, and `AppsProvider` was precisely the provider whose `isServiceUnavailable`
and `error` nothing read (㉒). The information needed to pick the right widget existed,
one object away, and the ladder never looked at it.

The two screens whose *own* provider failure was invisible for the same reason were the
two without a render site: `apps_screen` (always "Connect Your First App") and
`dashboard_screen` — so the empty-first precedence actually held on **24** screens.
*Corrected 2026-12-17 (review round 1).*

**What the fix did, 2026-12-31.** `appsOutageOrLoadingGate` reads exactly the three values
the ladder was missing, and it is called above the empty check on 43 screens — 20 more
than this table found, because a guard that DISCOVERS its subjects found screens a
hand-count did not. `dashboard_screen` now tests `isServiceUnavailable` before `error`
too. **What it did not do:** close the window before the first load is even scheduled. On
frame 1 all three values are falsy and the empty state is still the honest-looking answer,
so `apps_screen` flashes onboarding at an existing customer — and the 23 screens that do
not self-load show it for the whole session whenever `/orgs` fails with anything but a 503
(`app.dart:521`). Ordering cannot fix either; a "not yet attempted" state distinct from
"attempted and empty" fixes the first, and the second additionally needs an answer for a
screen whose data load is gated behind a DIFFERENT provider that failed.

</details>

## The reusable core = 7 pieces

1. **A composition root that tolerates nil dependencies** — each adapter constructed into a
   nullable slot, each consumer gated on its own preconditions. Cheap to write, and it
   converts a configuration error into a silent capability change.
2. **A router that skips groups whose handler is absent** — the mechanism that turns a nil
   into a 404, i.e. into a lie about the URL rather than a statement about the deployment.
3. **A liveness endpoint scoped to fewer dependencies than the deployment has** —
   asserting the datastore, later also the auth provider, and nothing about the rest of
   the wiring, while serving as the container's healthcheck. *Amended 2027-01-01: the
   piece is not "one dependency" but "an endpoint whose scope is chosen once and then
   grows only when an incident forces it". Firebase was added to this one by F88; the
   encryptor, which deletes more surface than Firebase does, still is not.*
4. **Written-but-unwired startup validation** — the code that would have closed the loop,
   present in the tree and recorded as shipped. *Amended 2027-01-01: wired on
   2026-12-31 (⑯), so the reusable lesson moves one step on — the validation's
   **severity policy** is now the load-bearing part, because a uniform Error on a healthy
   dev box rebuilds the same silence out of noise. And `HasCriticalWarnings()`, the half
   that would let something refuse to boot, is still unwired.*
5. **A three-state error model** (not-found / unavailable / bug) introduced at the two
   shared resolution points and never propagated to the handlers past them, so the state a
   client sees depends on how far into the request the failure occurred.
6. **A shell-level outage override** fed by a single boot-time call, plus the per-screen
   version of the same thing that the shell was supposed to make unnecessary.
7. **A precedence ladder that asks the wrong object first** — empty before broken, where
   "empty" is sourced from a different provider than the one that failed. *Amended
   2027-01-01: reordering it is necessary and not sufficient. An empty collection has
   THREE meanings — never asked, asked and failed, asked and genuinely empty — and a
   ladder built from `error`/`isLoading`/`isEmpty` can only tell apart the last two. The
   reusable piece is the missing state, not the order.*

Pieces 1–4 are the backend half: *absence is modelled, and absence is unannounced.*
Pieces 5–7 are the client half: *brokenness is modelled, and brokenness loses the tie-break.*

*2027-01-01:* three of the seven have been partly repaired and the shape of the system is
unchanged, which is the thing to notice. Every repair was to an **instance** — this
endpoint, these 43 screens, this one validation call — and none to the mechanism in
piece 1 that manufactures new instances on every boot. The next missing environment
variable will delete its surface exactly as silently as the last one did.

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
  to someone reading logs or diffing a route table — and ⑯'s new boot-time Error lines
  raise the value of closing that gap rather than closing it.
- **Log retention and volume.** Bounding the container logs on the shared host (F45,
  2026-12-31) is an operability change in the same area and deliberately not part of this
  chain: it governs whether the evidence survives, not whether it is written.
- **The Bloc client.** `frontend/app/` has its own `ServiceUnavailableException` and
  `ErrorStateWidget` (`IMPLEMENTATION_LOG.md:59-63`). It is not deployed and is not
  analysed here.
