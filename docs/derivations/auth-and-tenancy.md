# Authentication and tenancy

Verified against ledgerguard@0fefb4b, 2026-12-17.

**This chain explains how a Firebase sign-in becomes a user, an organization membership, a
partner account and finally permission to read one app's financial data — and why that
sentence is answered in fifteen different places, on six different keys, with three
different denial codes, beside two paths that resolve nothing at all.** The premise this
document was commissioned on — that there are *three* resolution points — is the count the
as-built designs imply; it is low by twelve, and the two paths that resolve nothing are
both inside code the security sprint's own documents quote. If you read one section, read
*How many places decide who may see what — fifteen, and two that do not*.

The chain crosses into the client in its last five steps. It depends on nothing else in
this corpus; `docs/derivations/demo-mode.md` defers tenant isolation on the metrics
endpoints to this document, and ⑩ is the answer.

```
① WANT: a developer signs in to LedgerGuard without LedgerGuard ever holding their
        password
        └─ need: an identity an outside party vouches for, verifiable on every request
                 without a server-side session store
           ⟹ ADD: FirebaseAuthService.VerifyIDToken — Firebase Admin SDK signature
                  verification, returning UID + email + email_verified
                  backend/internal/infrastructure/external/firebase_auth.go:54-74
                  ⚠ Reason recorded: DECISIONS.md ADR-003 (2025-02-26) — "Fast to
                    implement / Google OAuth included / Stateless verification / Vendor
                    lock-in (acceptable trade-off)". The whole of ⑰-⑲ is the cost of
                    "stateless".

② WANT: the same signer-in is the same row in LedgerGuard's own database every time
        └─ need: a local user keyed on something the identity provider guarantees stable
                 and unique, since email can change
           ⟹ ADD: AuthMiddleware.Authenticate — FindByFirebaseUID, then the *User in the
                  request context under one unexported key
                  backend/internal/interfaces/http/middleware/auth.go:86 (the lookup),
                  :125-126 (the context write), :141-147 (UserFromContext)
                  ⚠ Resolution point #1 of the fifteen the centrepiece enumerates.
                    Everything downstream that says "the caller" means this pointer.

③ WANT: someone who has just signed up can use the product on their first request, with
        no separate registration step
        └─ need: a user row to exist before any handler runs, created from the token alone
           ⟹ ADD: just-in-time provisioning — entity.NewUser + userRepo.Create inside the
                  not-found branch
                  backend/internal/interfaces/http/middleware/auth.go:88-94
                  backend/internal/domain/entity/user.go:31-40 (the constructor)
                  ⚠ NewUser sets Role = RoleOwner and PlanTier = FREE (user.go:36-37).
                    Recorded at docs/developer/02-firebase-auth-user-management.md:135.
                    This is the fact ⑮ turns into a dead gate.
                  ⚠ A create failure returns 503, not 500 — the three-state DB-outage
                    model (auth.go:92, ADR-042).

④ WANT: a team — co-founders, a VA, a bookkeeper — reads one partner's revenue, not one
        person
        └─ need: a data-owning entity above the user, with memberships pointing at it, or
                 ownership stays personal and cannot be shared
           ⟹ ADD: the organizations + org_members tables, with UNIQUE(org_id, user_id) and
                  a three-value role CHECK
                  backend/migrations/000036_create_organizations_tables.up.sql:5-18
                  (organizations), :21-35 (org_members)
                  ⚠ Reason recorded in full: DECISIONS.md ADR-034 (2026-05-07) — nine
                    numbered design choices, including "Organizations own data, not users"
                    and the X-Org-Id/auto-select rule ⑥ implements. This is the most
                    thoroughly recorded decision in the chain.

⑤ WANT: that new user has an org on their very first authenticated request, not after a
        setup wizard
        └─ need: the org and an OWNER membership created inside ③'s branch, because every
                 org-scoped route 400s without one
           ⟹ ADD: the OrgProvisioner hook calling OrgService.CreateOrganization, with the
                  name derived from the email local-part
                  backend/internal/interfaces/http/middleware/auth.go:110-117 (the call),
                  :28-30 (the interface), :134-139 (defaultOrgName)
                  backend/internal/application/service/org_service.go:63-88
                  wired at backend/cmd/server/main.go:899-902
                  ⚠ Two writes, no enclosing transaction: orgRepo.Create (:76) then
                    memberRepo.Create (:81). future.md:10 states this and is correct,
                    including its sting — migration 000042 keys on the *absence of an
                    org_members row* (migrations/000042_backfill_default_orgs.up.sql:9-11),
                    so a half-created org makes the backfill mint a second one. Verified
                    both halves.
                  ⚠ Failure is logged, not propagated, and the comment says why
                    (:106-109, :112-114): "log loudly rather than block login", leaving
                    the user org-less and "recoverable via the backfill migration". Pinned
                    by TestAuthMiddleware_ProvisionError_DoesNotBlockLogin.
                  ⚠ Duplicated name logic: Go defaultOrgName and SQL split_part in
                    migration 000042 must agree; the comment at :132-133 says so.

⑥ WANT: a request says which organization the caller is acting as
        └─ need: an org id on the request AND proof the caller belongs to it — a header
                 alone would be a self-asserted tenant
           ⟹ ADD: OrgContextMiddleware.RequireOrg — :orgId param, else X-Org-Id header,
                  else single-membership auto-select; then FindByOrgAndUser
                  backend/internal/interfaces/http/middleware/org_context.go:47-51 (the
                  two keys), :53-66 (the auto-select), :80-84 (the membership proof),
                  :91-98 (context + logger enrichment)
                  ⚠ Resolution point #4, and the only one whose key is a pair
                    (org_id, user_id). It proves membership and nothing else: it never
                    looks at what the request is asking for.
                  ⚠ Reason recorded: ADR-034 choice 2 — multi-org users pass the header,
                    single-org users are auto-selected so "existing single-user flow works
                    unchanged". The fallback ladder is a compatibility artefact, not a
                    convenience.
                  ⚠ Two memberships and no header is a 400 with instructions (:63), not a
                    guess. docs/designs/14-org-and-team.md:13 is the one design claim in
                    this subsystem whose *behaviour* has not gone stale — "Membership
                    isolation is enforced at the middleware, not header-trust" is still
                    exactly true. Its text has drifted: all three of its line refs
                    (org_context.go:36-91, :77-80, :83-85) are now off, and it omits the
                    single-membership auto-select entirely.

⑦ WANT: a teammate who has been suspended stops reading data at once
        └─ need: a membership *state* check, after ⑥ has produced the membership
           ⟹ ADD: !member.IsActive() → 403 "account_suspended"
                  backend/internal/interfaces/http/middleware/org_context.go:86-89
                  ⚠ Suspended members still count toward the plan's member limit
                    (ADR-034 choice 4), so this is an access gate, not a seat release.

⑧ WANT: the Shopify Partner token belongs to the organization, not to whoever pasted it
        └─ need: the partner_accounts row to carry an org id, set at creation from ⑥'s
                 context rather than from the request body
           ⟹ ADD: NewPartnerAccount(user.ID, org.ID, …) in ManualTokenHandler.AddToken,
                  behind a 400 when there is no org context
                  backend/internal/interfaces/http/handler/manual_token.go:89-99
                  column made NOT NULL at
                  backend/migrations/000037_backfill_organizations.up.sql:75
                  ⚠ Reason recorded as a bug fix, not a design: IMPLEMENTATION_LOG.md:317
                    — "Fix: 500 on POST /integrations/shopify/token — Missing OrgID". The
                    org-ownership of tokens arrived as a NOT NULL violation.
                  ⚠ Asymmetric keys on the same resource: AddToken resolves the existing
                    account through ⑨ (org-keyed), RevokeToken deletes by user_id
                    (manual_token.go:158 → partner_account_repository.go:127-128). A
                    teammate who did not paste the token cannot revoke it — 404, not 403.
                  ⚠ No UNIQUE constraint on partner_accounts.org_id or .user_id (000037:80
                    is a plain index) and FindByOrgID is an unordered single-row scan
                    (partner_account_repository.go:64-72). "One partner account per org" is
                    enforced nowhere — true only because AddToken updates rather than
                    inserts.

⑨ WANT: any handler can ask "which partner account is this request speaking for"
        └─ need: one resolution usable both on routes where ⑥ ran and on routes where it
                 did not, since OrgContextMW is wired conditionally
           ⟹ ADD: resolvePartnerAccount — FindByOrgID when an org is in context, else
                  FindByUserID
                  backend/internal/interfaces/http/handler/app_lookup.go:25-52 (:26-37 the
                  org path, :38-51 the user fallback)
                  ⚠ Resolution point #5. Reason recorded: ADR-035 (2026-05-08) —
                    "all 26 data endpoint call sites still resolved partner accounts via
                    FindByUserID. Multi-org data isolation was not enforced." The user
                    fallback is deliberate and its scope is recorded: routes without
                    OrgContextMW (:38).
                  ⚠ The fallback is not dead. Every `cfg.OrgContextMW != nil` guard in the
                    router (router.go:181, :190, :202, :212, :440, :485) means a
                    deployment without an org repo serves the same routes on the user key.

⑩ WANT: a partner reading /apps/{appID}/anything reads only their own app
        └─ need: an assertion tying the URL's appID to ⑨'s account — every repository
                 below filters on app_id alone, so nothing else can refuse
           ⟹ ADD: resolveAppFromRequest's ownership check — app.PartnerAccountID !=
                  account.ID → 404, with a WARN naming both accounts
                  backend/internal/interfaces/http/handler/app_lookup.go:86-94
                  53 call sites across 36 caller files
                  (55 grep occurrences = 53 calls + the definition + one doc-comment
                  mention, in 37 files counting app_lookup.go itself)
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft said 54 sites
                    across 37 files, and attached "58 {appID} routes" to this step. The 58
                    are real but they split — see ⑪ and the ⑩ ⑪ detail block.
                  ⚠ Three of the 53 are unreachable: export_handler.go:48, :119, :168. No
                    /export route and no ExportHandler field exist in router.go (grep: zero
                    occurrences), which docs/designs/17-export.md:54 already records as
                    dead code.
                  ⚠ CHOICE, not forced: 403 would satisfy the NEED, and the recorded
                    reason for 404 is in the code — "so we don't confirm the existence of
                    another org's app to an unauthorized caller" (:87-88), repeated in
                    docs/SECURITY_FINDINGS.md S1 ("else 404, to avoid confirming
                    existence"). It is a real reason, and it is NOT the project's settled
                    position: ADR-007 (2026-02-27) chose "Return 403 Forbidden if
                    mismatch" for the identical assertion, and ⑪'s three copies still do.
                  ⚠ Resolution point #6 — the chokepoint. Added by dbf1bdf (2026-09-26),
                    closing S1, a confirmed authenticated cross-tenant IDOR; the partnerRepo
                    parameter had been passed and unused since ee6f1bc.
                  ⚠ Pinned by TestResolveAppFromRequest_CrossOrg_Returns404 and
                    _SameOrg_Succeeds (app_lookup_test.go).
                    Corrected 2026-12-17 (review round 1): an earlier draft called these
                    "the only cross-tenant tests in the backend" and then named the Revenue
                    API's two (subscription_status_service_test.go:155, :168) in ㉑, two
                    steps later.
                  ⚠ It proves the app is yours, not that a nested object belongs to the
                    app. GET /{appID}/subscriptions/{subscriptionID} adds a second check of
                    its own — subscription.AppID != app.ID → 403 (subscription.go:283-287),
                    resolution point #8, which is also where this document's "404 under
                    /apps" framing breaks: one request, one question, two codes.
                    Added 2026-12-17 (review round 1).
                  ⚠ ADR-036 choice 4 states the opposite rule as a decision:
                    "Auth/ownership checks handled by router-level middleware, not in
                    resolveAppFromRequest()." Recorded, and wrong twice over — no
                    router-level middleware ever checked app ownership (⑥ checks
                    membership), and the check now lives exactly where the ADR says it
                    does not. See the centrepiece.

⑪ WANT: triggering a sync on someone else's app is impossible too
        └─ need: the same assertion on routes whose appID is not resolved through ⑩
           ⟹ ADD: three inline copies of app.PartnerAccountID != partnerAccount.ID → 403
                  backend/internal/interfaces/http/handler/sync.go:100-110
                  backend/internal/interfaces/http/handler/queue_sync.go:53-69 (enqueue),
                  :222-238 (list jobs)
                  ⚠ Reason recorded: ADR-007 "Tenant Isolation in Sync Handler" — the
                    four-step recipe, 403, "Tests added for forbidden case". It predates
                    ⑩ by seven months and was never folded into it.
                  ⚠ So the same question gets 404 under /apps and 403 under /sync, and
                    both codes carry a recorded rationale. An attacker probing for app
                    existence uses the sync route.
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft said "404 on
                    58 read routes and 403 on 3 write routes", which is wrong on both
                    halves. The 58 {appID} routes are 53 under /apps (two of which, the
                    reviews pair, reach no check at all — centrepiece finding 1), plus
                    POST /sync/{appID} (router.go:489), POST /sync/enqueue/{appID} (:493),
                    DELETE /admin/apps/{appID}/data (:532),
                    POST /admin/apps/{appID}/rebuild-read-model (:533) and
                    POST /internal/sync/transactions/{appID} (:575). Three of those five
                    carry ⑪'s inline 403; the two admin ones carry nothing (⑮).

⑫ WANT: a partner sees the progress of their own sync jobs and no one else's
        └─ need: a per-job owner check, because a job id is not an app id and ⑩ cannot
                 speak about it
           ⟹ ADD: job.UserID != user.ID → 403, in all three job-scoped handlers
                  backend/internal/interfaces/http/handler/queue_sync.go:141 (status),
                  :172 (progress), :284 (cancel)
                  ⚠ Resolution point #9, on its own key, and the only one keyed on
                    the *user* inside an org-shared resource: a teammate in the same org
                    cannot watch a sync their colleague started, although both read the
                    resulting data. Reason unrecorded.

⑬ WANT: only the organization's owner can rename it, delete it or re-point its webhook
        └─ need: a check of the member's role, which ⑥ already placed in context
           ⟹ ADD: RequireOrgRole, with RequireOrgOwner/RequireOrgAdmin wrappers, applied
                  at 10 routes
                  backend/internal/interfaces/http/middleware/org_context.go:105-141
                  backend/internal/interfaces/http/router/router.go:448-450 (OWNER: update,
                  delete, webhooks), :454 (OWNER: change role), :453, :455-456, :461-462,
                  :466 (ADMIN: remove/suspend/unsuspend, invite, revoke invite, audit log)
                  ⚠ Four OWNER-only and six ADMIN-or-OWNER; OWNER always passes inside
                    RequireOrgRole (:115-118). Pinned by TestRequireOrgOwner /
                    TestRequireOrgAdmin (org_role_test.go), owner/admin/viewer/no-member.
                  ⚠ The gate reads member.Role and never member.OrgID. The test's own
                    fixture gives the member a random OrgID (org_role_test.go:27) because
                    the gate cannot notice. ⑭ is the consequence this leaves open, and
                    the centrepiece's second half is where it bites.
                  ⚠ docs/designs/14-org-and-team.md:17 marks "RBAC middleware is unused"
                    as FACT (verified) and :97 makes wiring it "(highest priority)". That
                    was true when written and was closed by S2 on 2026-09-26. Recorded,
                    and now wrong.

⑭ WANT: a member may edit their own notification preferences but not a colleague's
        └─ need: a comparison between the caller's member id and the path parameter — a
                 relation the router cannot express, because it depends on the URL
           ⟹ ADD: an in-handler self-or-admin check, the only authorization gate in the
                  product enforced outside middleware
                  backend/internal/interfaces/http/handler/org_handler.go:405-416
                  route deliberately left ungated at
                  backend/internal/interfaces/http/router/router.go:458, under the comment
                  "self-or-admin enforced in the handler" (:457)
                  ⚠ Reason recorded, precisely, in the code: "Without this any member
                    could overwrite another member's prefs by passing their member ID"
                    (:406-407). Pinned by org_notification_prefs_test.go.
                  ⚠ It shares ⑬'s blind spot: caller.Role.CanManageMembers() proves ADMIN
                    *somewhere*, never ADMIN of the org that owns the target member.

⑮ WANT: LedgerGuard's own operators can look across every tenant to support customers
        └─ need: a route group an ordinary partner cannot enter
           ⟹ ADD (dead gate — denies no one): AdminMW = RequireRoles(ADMIN, OWNER) over
                  /api/v1/admin
                  backend/cmd/server/main.go:907 (constructed)
                  backend/internal/interfaces/http/router/router.go:523-537 (8 routes,
                  including DELETE /admin/apps/{appID}/data)
                  backend/internal/interfaces/http/middleware/role.go:34-37 (the predicate)
                  ⚠ users.role has a CHECK allowing only 'OWNER' or 'ADMIN'
                    (migrations/000001_create_users_table.up.sql:18); valueobject.Role
                    defines exactly those two (role.go:5-8); ③ assigns OWNER to every new
                    user; no code path writes any other value. hasRequiredRole therefore
                    returns true on its first branch for every account that exists, so
                    every signed-up partner can call GET /admin/users and
                    DELETE /api/v1/admin/apps/{appID}/data — which takes an appID straight
                    to adminRepo.ResetAppData with no ownership check at all
                    (handler/admin.go:111-129).
                  ⚠ The blast radius is wider than the appID. ResetAppData deletes
                    WHERE app_id = $1 from six tables and then runs an UNFILTERED
                    DELETE FROM shops, commented "shops table is a global cache (no
                    app_id) — clear all" (persistence/admin_repository.go:206-233, the
                    unfiltered delete at :232). So one call with ANY app UUID wipes the
                    shop cache for every tenant in the deployment. Same statement as the
                    one docs/derivations/ledger-rebuild.md covers; there it is reached by
                    a sync, here by an unauthenticated-in-effect HTTP DELETE.
                    Added 2026-12-17 (review round 1): the earlier draft's "parses the UUID
                    and deletes with no tenancy check" was true and understated.
                  ⚠ Both halves are recorded and the conclusion is nowhere.
                    docs/developer/02-firebase-auth-user-management.md:135 records the
                    OWNER default; :137 records "OWNER is a superset of ADMIN … This is
                    intentional but means you cannot restrict an endpoint to ADMIN-only
                    without OWNER access" — the right observation, one inference short.
                    docs/SECURITY_FINDINGS.md has no S-number for it.
                  ⚠ The same gate sits on the manual-token routes (AdminMW at
                    router.go:189, routes :193-195), called "ADMIN only" there and in
                    docs/developer/03-shopify-partner-integration.md:156. Harmless: ⑥ and
                    ⑧ scope those routes to the caller's own org regardless.
                    Corrected 2026-12-17 (review round 1): cited as :208-216, which is the
                    /apps block. AdminMW is mounted at exactly :189 and :527.

⑯ WANT: a scheduler or sibling service can trigger a sync with no user at all
        └─ need: a credential that is not an identity, because there is no person to
                 resolve
           ⟹ ADD: InternalKeyMiddleware — constant X-Internal-Key comparison, 503 when
                  unconfigured
                  backend/internal/interfaces/http/middleware/auth.go:187-207
                  mounted at backend/internal/interfaces/http/router/router.go:566-583
                  ⚠ Resolution point #3, and it resolves no tenancy at all:
                    POST /internal/sync/transactions/{appID} reaches
                    SyncHandler.SyncApp — the same handler as ⑪ — but with no user in
                    context, so the handler's own guard (sync.go:80-84) returns 401 before
                    resolvePartnerAccount is ever called at :94. The route is authenticated
                    and, in its per-app form, non-functional. Reason unrecorded.
                  ⚠ Corrected 2026-12-17 (review round 1): an earlier draft attributed the
                    401 to resolvePartnerAccount. It never executes on this route. The
                    conclusion is unchanged.
                  ⚠ Not a timing-safe comparison (:200, plain !=). Reason unrecorded; the
                    Razorpay webhook path, by contrast, uses hmac.Equal.

⑰ WANT: a signed-out or compromised session stops working before its token expires
        └─ need: verification to consult the provider's revocation state, not only the
                 signature, since ① chose stateless verification
           ⟹ ADD: VerifyIDTokenAndCheckRevoked behind a flag, defaulted on
                  backend/internal/infrastructure/external/firebase_auth.go:57-58
                  backend/internal/infrastructure/config/config.go:144 ("secure by
                  default; disable via FIREBASE_CHECK_REVOKED=false")
                  ⚠ Reason recorded on both sides: config.go:87-90 names the cost ("one
                    Firebase GetUser call per authenticated request"), firebase_auth.go:
                    15-18 names what it buys. S4 records the gap it closed.
                  ⚠ What it guarantees: a revoked *refresh token* invalidates ID tokens
                    within their ~1h TTL — not instantly. Nothing is revoked unless ⑱ is
                    called, and ⑱ is not called.

⑱ WANT: a partner can kill their own sessions from the server, not just locally
        └─ need: an endpoint that revokes the caller's refresh tokens
           ⟹ ADD (built, never called by the client): POST /api/v1/auth/logout
                  backend/internal/interfaces/http/handler/logout.go:24-37
                  backend/internal/infrastructure/external/firebase_auth.go:47-52
                  routed at backend/internal/interfaces/http/router/router.go:143
                  ⚠ Grepped all of frontend-flutter/lib: zero references to "auth/logout".
                    The shipped sign-out is FirebaseAuth.instance.signOut() alone
                    (providers/auth_provider.dart:134) and the 401 interceptor's copy
                    (㉖). So ⑰'s revocation check has nothing to
                    check: no path in the product revokes anything, and a stolen token
                    stays good for its full TTL exactly as before. Reason unrecorded.

⑲ WANT: unverified-email signups can be locked out once verification emails exist
        └─ need: a claim check whose default cannot lock out the users who already have
                 accounts
           ⟹ ADD: requireEmailVerified → 403 "email not verified", default false
                  backend/internal/interfaces/http/middleware/auth.go:81-84
                  backend/internal/infrastructure/config/config.go:92-96, toggle at
                  middleware/auth.go:52-57, wired at backend/cmd/server/main.go:897
                  ⚠ Reason recorded three times and consistently: the setter's comment
                    (:52-54), the config comment (:92-95) and S5 — "enabling it requires
                    the client to send verification emails AND existing users to verify,
                    or they lock out". Off is the honest default, and it means the gate
                    guarantees nothing today.
                  ⚠ Checked before the user lookup, so an unverified token never creates
                    a user row when the gate is on. Pinned by
                    TestAuthMiddleware_EmailVerificationGate.

⑳ WANT: an external integrator queries subscription status from their own backend, with
        no Firebase session
        └─ need: a long-lived credential presented per request and resolvable to an owner
           ⟹ ADD: APIKeyAuth.Middleware — X-API-Key or Bearer, hashed-key validation,
                  ValidatedAPIKey{ID, UserID, RateLimitPerMinute} into its own context key
                  backend/internal/revenue_api/interfaces/http/middleware/api_key_auth.go:
                  52-91
                  mounted at backend/internal/interfaces/http/router/router.go:539-564
                  ⚠ Resolution point #2, and it resolves to a USER, not an org — so an
                    org-scoped product has a credential that re-personalises ownership.
                    Recorded as a divergence at docs/designs/08-revenue-api.md (D1,
                    "per-user not per-key scoping").

㉑ WANT: an API key reads only the apps its owner owns
        └─ need: ⑩'s assertion again, starting from a userID with no HTTP org context to
                 resolve through ⑨
           ⟹ ADD: a second, independent implementation — verifyAppAccess and getUserApps,
                  user → partner account → app, returning ErrAppAccessDenied → 403
                  backend/internal/revenue_api/application/service/
                  subscription_status_service.go:126-167
                  backend/internal/revenue_api/application/service/
                  usage_status_service.go:167-203 (the same pair again)
                  ⚠ Resolution point #10. It does not share the chokepoint: different
                    key (user, not org), different code (403, not 404), different shape
                    (batch filters silently into a not_found[] list rather than erroring —
                    subscription_status_service.go:103-117). docs/SECURITY_FINDINGS.md's
                    summary calls this out as the thing the internal API lacked, which is
                    true of its history and is why there are two.
                  ⚠ Half-pinned. subscription_status_service_test.go carries
                    TestGetByShopifyGID_CrossOrg_Denied (:155) and
                    TestGetByShopifyGIDs_Batch_ExcludesOtherOrg (:168) — the only cross-org
                    *batch* test anywhere in the product. usage_status_service.go has no
                    test file at all, so the second copy of the same logic is unpinned.
                    Corrected 2026-12-17 (review round 1): an earlier draft said "pinned by
                    the S6 isolation suite", which covers one of the two files.

㉒ WANT: the Flutter app attaches a valid token to every request without managing refresh
        └─ need: the token read at request time, because an ID token expires hourly and a
                 captured one goes stale mid-session
           ⟹ ADD: _AuthInterceptor.onRequest — FirebaseAuth.instance.currentUser then
                  await user.getIdToken() per request
                  frontend-flutter/lib/core/network/api_client.dart:91-106
                  ⚠ getIdToken() without forceRefresh returns the cached token and
                    refreshes only when expired, so the per-request await is usually free.
                    A signed-out user yields no header at all and the request goes out
                    unauthenticated — to a 401, and therefore to ㉖.

㉓ WANT: the app tells the backend which organization the user has chosen
        └─ need: a header on every request from every service, since all services share
                 one client
           ⟹ ADD: ApiClient.setOrgId writing X-Org-Id into _dio.options.headers, called
                  from OrganizationProvider.selectOrganization
                  frontend-flutter/lib/core/network/api_client.dart:28-34
                  frontend-flutter/lib/providers/organization_provider.dart:111
                  one ApiClient for the process at frontend-flutter/lib/main.dart:97
                  ⚠ This is mutable process-global state behind every in-flight request.
                    Nothing clears it on sign-out: _onAuthChanged acts only when
                    authenticated (app.dart:409-414), and setOrgId(null) has no caller
                    anywhere in lib. See the centrepiece's second half.
                  ⚠ ⑥ makes this safe against forgery — the header is checked against
                    membership, never trusted — so the exposure is a wrong-but-own-org
                    read, or a 403, never another tenant's data.

㉔ WANT: a signed-out person cannot be looking at an app screen
        └─ need: the router to re-evaluate every route when the auth state changes
           ⟹ ADD: GoRouter with refreshListenable: authProvider and a two-line redirect
                  frontend-flutter/lib/app.dart:97-105
                  AuthProvider.notifyListeners driven by authStateChanges
                  (frontend-flutter/lib/providers/auth_provider.dart:33-34, :47-56)
                  ⚠ The redirect reads only isAuthenticated. There is no org gate and no
                    role gate on any client route: a VIEWER sees the Team screen's
                    owner-only controls and learns their role from a 403.

㉕ WANT: signing in lands the user on their own org's data, not an empty dashboard
        └─ need: a chain from auth → organizations → selected org → apps, each step firing
                 the next, since each depends on the previous one's result
           ⟹ ADD: two listener callbacks — _onAuthChanged → loadOrganizations, and
                  _onOrgChanged → AppsProvider.loadApps
                  frontend-flutter/lib/app.dart:403-421, registered at :87-88, plus the
                  persisted-session kick at :90-94
                  ⚠ Reason recorded in the commit that created it: 11c0c7b — "Fix
                    bootstrap chain in app.dart: replace _orgLoaded/_appsLoaded one-shot
                    booleans with idempotent listener callbacks", the same commit that
                    removed the _isLoading guard from nine providers because it
                    "prevented retry after errors".
                  ⚠ Both call sites carry the comment "Idempotent: provider's own
                    _isLoading guard prevents concurrent calls" (:406, :418). It is true
                    of AppsProvider.loadApps (apps_provider.dart:55 returns early on
                    _isLoading) and FALSE of OrganizationProvider.loadOrganizations
                    (organization_provider.dart:68-100 sets the flag and never reads it).
                    Recorded, and half wrong, in the file whose job it is.

㉖ WANT: a user whose session has expired is returned to the login screen instead of
        staring at errors
        └─ need: one reaction to 401 that every screen inherits, because any of ~40 screens
                 can be the one that discovers it
           ⟹ ADD: _ErrorInterceptor.onError — FirebaseAuth.instance.signOut() on any 401,
                  then a mapped human message
                  frontend-flutter/lib/core/network/api_client.dart:110-125
                  ⚠ Unconditional and un-awaited: every 401 signs the user out globally,
                    including one caused by a single malformed request, and the signOut
                    future is dropped. Via ㉔ it is also a navigation side effect fired
                    from an interceptor. Reason unrecorded.
                  ⚠ With ㉓ this is the client's one real race, and the centrepiece's
                    second half names what it can do.

CONSUMER: the 51 read routes under /apps that call ⑩ and then query on app_id alone,
trusting it absolutely; the two under /apps that do not (the reviews pair) and the two
under /admin that check nothing; the three sync routes carrying ⑪'s inline copy; the ten
privileged org routes, which trust ⑬; the external Revenue API, which trusts its own copy
in ㉑; and the Flutter client, which decides nothing about authorization at all and learns
every answer from a status code.
```

## How many places decide who may see what — fifteen, and two that do not

The brief said three. The as-built designs imply three, because they describe the three a
reader meets first (`OrgContextMW`, `resolveAppFromRequest`, `verifyAppAccess`). The real
count is **fifteen**.

*Corrected 2026-12-17 (review round 1): an earlier draft said twelve, called the
enumeration "mechanical rather than remembered" and called the list "closed". It is neither.
There are 98 non-test `UserFromContext(` reads, 14 `OrgFromContext(` reads and 23 context
reads inside `revenue_api`; what follows is a **curated partition** of the ones that gate
access, not the output of a grep. Three ownership comparisons were missed — #8, #11 and
#12 below — and two of those three return a status code my organising frame said that kind
of route does not return.*

Three of the fifteen (#8, #11, #12) have no step of their own in the chain: they guard one
user-owned object rather than a tenant's data, so they are named here only. The two
near-misses at the end are named so the list reads deliberately bounded rather than
exhaustive-by-assertion.

**Three authenticate** — they establish *who*:

| # | Where | Key | Denies with |
|---|---|---|---|
| 1 | `middleware/auth.go:64-128` | Firebase UID from a signed ID token | 401 |
| 2 | `revenue_api/.../api_key_auth.go:52-91` | hashed API key → its owner's user id | 401 |
| 3 | `middleware/auth.go:187-207` | a shared secret naming nobody | 401 / 503 |

**Nine authorize scope** — they establish *what*:

| # | Where | Key | Denies with | Step |
|---|---|---|---|---|
| 4 | `middleware/org_context.go:39-101` | (org_id, user_id) membership pair | 403 / 400 / 404 | ⑥ |
| 5 | `handler/app_lookup.go:25-52` | org_id, falling back to user_id | 404 / 503 | ⑨ |
| 6 | `handler/app_lookup.go:86-94` | app.partner_account_id vs the caller's | **404** | ⑩ |
| 7 | `handler/sync.go:107`, `queue_sync.go:66`, `:235` | the same field, inline, three times | **403** | ⑪ |
| 8 | `handler/subscription.go:284` | subscription.app_id vs the resolved app | **403** | — |
| 9 | `handler/queue_sync.go:141`, `:172`, `:284` | job.user_id vs the caller's user id | 403 | ⑫ |
| 10 | `revenue_api/.../subscription_status_service.go:148-167` + `usage_status_service.go:167-203` | user_id → partner account → app | 403 / `not_found[]` | ㉑ |
| 11 | `revenue_api/.../api_key_service.go:116` | key.user_id vs the caller's | 403 | — |
| 12 | `application/service/notification_service.go:135` | device token's user_id vs the caller's | 404 | — |

**#8 falsifies the frame.** `GET /apps/{appID}/subscriptions/{subscriptionID}` resolves the
app through ⑩ (404) and then checks the *subscription* against it with a **403**
(`subscription.go:283-287`, "subscription does not belong to this app"). So the
"404 under /apps, 403 under /sync" split I drew at ⑪ is not even true within a single
request: one route answers the existence question twice, in two codes. It is a
second-level object check, which is why ⑩ alone does not cover it — ⑩ proves the app is
yours, not that the subscription belongs to the app.

**#11 and #12 are user-owned-object checks**, both on DELETE: `DELETE /api/v1/api-keys/{id}`
(`api_key_service.go:109-120`) and `DELETE /api/v1/devices`
(`notification_service.go:128-140`, under the comment "Only allow deleting own tokens").
Neither consults an org, so a teammate cannot revoke a colleague's key — the same
user-keyed pattern as #9 and ⑧'s token revoke.

**Three gate privilege** — they establish *what may be done*:

| # | Where | Key | Denies with | Step |
|---|---|---|---|---|
| 13 | `middleware/org_context.go:105-141`, 10 routes | org member role | 403 | ⑬ |
| 14 | `middleware/role.go:13-48`, `/api/v1/admin` + manual token | global user role | 403, **never** | ⑮ |
| 15 | `handler/org_handler.go:405-416` | caller member id vs path param | 403 | ⑭ |

**And two that resolve nothing.** Both sit on routes that require authentication, so
neither is reachable anonymously; both take an app UUID from the caller and hand back
another tenant's data.

1. **`ReviewHandler.findApp`** (`handler/review.go:192-210`). When `appID` parses as a
   UUID it returns `appRepo.FindByID(appID)` and stops — no partner account, no
   comparison. Its two callers, `List` (`:51`) and `Scrape` (`:123`), add nothing. So
   `GET /api/v1/apps/{any_app_uuid}/reviews` returns that app's reviews to any
   authenticated user, and `POST …/reviews/scrape` writes rows against it. The non-UUID
   branch (`:200-209`) *is* scoped, via `FindByPartnerAppID(partnerAccount.ID, …)`;
   ADR-036 made UUIDs the only form the frontend sends, so the safe branch is the dead one.
   The function predates the S1 fix (`084ee34`, 2026-04-24) and was not migrated by it,
   although the same file's newer `GetReviewsReport` (`review_report.go:65`) uses the
   chokepoint correctly. **Someone has read these exact lines since:** `future.md:23`
   ("Reports — Reviews `List` findApp 404-on-infra", P3) files the complaint that it
   "blanket-returns **404** 'app not found' for any error including DB outages", and closes
   with "The new report path (`GetReviewsReport`) already avoids this via the shared
   `resolveAppFromRequest`". The error-code defect was recorded; the missing ownership
   check, three lines above it, was not. *Corrected 2026-12-17 (review round 1): cited as
   `future.md:14`, which is the Razorpay billing row — the wrong pointer on this
   document's single most load-bearing claim.*

2. **The internal chat GraphQL resolvers** (`internal/chat/graphql/schema.resolvers.go`).
   Ten query resolvers; exactly one consults identity — `Apps` (`:334-345`), which scopes
   through the caller's partner account. The other nine — `Subscriptions` (`:22`),
   `Subscription` (`:72`), `Metrics` (`:87`), `MetricsTrend` (`:112`), `StoreHealth`
   (`:148`), `Earnings` (`:188`), `Transactions` (`:229`), `RiskSummary` (`:298`) and
   `App` (`:364`) — parse an id from their arguments and query on it. `POST /graphql` sits
   behind `AuthMW` (`router.go:125-132`) and `POST /api/v1/chat` feeds the same executor
   with an `app_id` the caller supplies (`chat/handler.go:66`, `:281-282`). So any
   authenticated user holding any app UUID reads that app's subscriptions, transactions,
   metrics, earnings and risk summary through the chat API.
   `docs/designs/02-ai-chat.md:52` records this precisely and leaves it open: isolation
   "depends entirely on whether the repos scope by ctx-injected org — **UNVERIFIED
   (UNKNOWN)**". It is now verified: they do not. The repositories take an app UUID and
   filter on `app_id` only — which is the same evidence chain S1 used to confirm the REST
   IDOR (`docs/SECURITY_FINDINGS.md`, S1 evidence item 3). S1 fixed the REST half at one
   chokepoint and the GraphQL half was never given an S-number. Note that this one file
   therefore holds both a resolution point — `Apps`, which is not in the table above
   because it scopes a *list* rather than gating a requested object — and nine paths that
   gate nothing.

**What the count means, independent of the number.** Twelve of the fifteen decide a
different question on a different key, which is why no single read of the code answers "can
this person see this app" — and why the number itself moved by three under one review. A
reviewer who checks the chokepoint learns the answer for the 51 `/apps` routes that call it
and nothing about the six other surfaces. The commit message for the S1 fix says "single
chokepoint fixes all app-scoped handlers"; it fixed all app-scoped handlers *that call it*,
which was the honest claim and is not the one a reader takes away.

## The gate that proves role but not org

⑬ and ⑭ both ask "may this member do this", and neither asks "to a member of which org".
`RequireOrgRole` reads `member.Role` (`org_context.go:108-125`) and the self-or-admin check
reads `caller.Role.CanManageMembers()` (`org_handler.go:413`). The member in context comes
from ⑥, so it is always a membership of the org in the URL — the *caller* is correctly
scoped. The **target** is not.

Every member-management handler parses `{userId}` (which is in fact a member id) and passes
it to the service, which looks it up by primary key:

- `RemoveMember` → `org_service.go:249-269` — `memberRepo.FindByID(targetMemberID)`, then
  `Delete`. `orgID` is used only in the audit entry (`:263`).
- `SuspendMember` → `:272-289`, `UnsuspendMember` → `:292-305`, `ChangeRole` → `:308-330` —
  the same shape; `orgID` reaches only `LogAction`.
- `RevokeInvitation` → `:229-246` — looks the invitation up by id and audits it under
  `invitation.OrgID`, i.e. under the victim's org.
- `UpdateNotificationPrefs` → `:333-340` — `FindByID`, write.

There is no `member.OrgID == org.ID` assertion anywhere in the file. So the OWNER or ADMIN
of org A, holding a member UUID from org B, can remove, suspend, demote or re-configure
that member — and the audit trail records the action in **org B's** log with an org-A actor.
The owner-protection guards still hold (`ErrCannotRemoveOwner`, `:255`,
`ErrCannotSuspendOwner`, `:278`), so the org's owner cannot be removed this way; every other
member can.

This is ⑩'s problem exactly one domain over, and it survived the sprint that fixed ⑩.
`docs/designs/14-org-and-team.md:65` even specifies the test that would catch it —
"**Cross-org denial (must-hold):** member of A requesting B → 403 for every org/member/
invitation/audit route … **TODO — no such test exists**". S2 shipped `org_role_test.go`,
which tests the role matrix with a randomly-generated `OrgID` on the fixture member, and
the cross-org test is still absent. The design's own prediction of what would be missed
names what was missed.

## Detail

<details><summary>⑤ — org provisioning on first login, and the second org</summary>

`future.md:10` claims three things. All three are true, and the third needs a condition
spelling out.

1. **Two writes, no transaction.** `CreateOrganization` (`org_service.go:63-88`) calls
   `orgRepo.Create` then `memberRepo.Create`, each on the pool, with the audit entry a
   third fire-and-forget write (`:85`, error discarded). Confirmed: neither repository
   accepts a `pgx.Tx`, so there is no shared querier to wrap them in — which is also the
   recorded reason the fix is deferred ("once the repos support a shared querier/tx").
2. **Exercised on every signup.** The provisioner runs only in ③'s new-user branch
   (`auth.go:110`), which is once per Firebase account, and the branch is reached by *any*
   authenticated request, not a dedicated signup endpoint. Pinned both ways:
   `TestAuthMiddleware_NewUser_ProvisionsOrg` and
   `TestAuthMiddleware_ExistingUser_NoProvision`.
3. **A failure orphans an org and causes a second to be created — conditionally.** If
   `memberRepo.Create` fails, the org row persists with zero members and the user has zero
   memberships. The auth path does *not* retry: the user row exists, so ③'s branch never
   runs again, and the user gets "organization selection required" from ⑥ forever
   (`org_context.go:57`). The second org appears when the operator applies the documented
   remedy. Migration `000042` selects users where `NOT EXISTS (SELECT 1 FROM org_members
   …)` (`:7-12`) and inserts a fresh org plus membership — it cannot see the orphan,
   because the orphan is *defined* by having no membership. Sequence: partial failure →
   user stuck → operator re-applies the backfill the code comment recommends (`auth.go:109`,
   "recoverable via the backfill migration") → two orgs, the user owning the new one and
   the old one holding nothing. The migration's header asserts "re-running is safe (no new
   orgs once every user has a membership)" — true as stated, and the orphan is exactly the
   state where its premise does not hold.

The slug is handled defensively with the reason recorded in unusual detail
(`org_service.go:65-74`): an eight-character ID fragment appended so two `alice@…` signups
do not collide on the UNIQUE slug column, base capped at 91 chars to fit `VARCHAR(100)`,
and a note that slugs are cosmetic because orgs resolve by ID. Migration `000042` inserts
no slug at all; `organizations.slug` is UNIQUE but nullable (`000036:8`) and Postgres
permits many NULLs, so the backfill cannot collide either. Two paths, two different correct
answers, neither aware of the other.

</details>

<details><summary>⑩ ⑪ — 404 against 403, and which one is the project's position</summary>

Both codes are recorded decisions for the same assertion, eleven lines of logic apart.

- **403** — ADR-007, 2026-02-27, "Tenant Isolation in Sync Handler": a four-step recipe
  ending "4. Return 403 Forbidden if mismatch", with consequences listed and tests noted.
  Still the live behaviour at `sync.go:107`, `queue_sync.go:66` and `:235`.
- **404** — the S1 fix, 2026-09-26, with the reason inline at `app_lookup.go:87-88` and
  restated in `docs/SECURITY_FINDINGS.md` S1 ("else **404**, to avoid confirming
  existence"), which also notes that `appID` is an unguessable UUIDv4 and that the IDOR
  was therefore "gated by UUID knowledge, not a mass-scrapable hole".

The 404 is a genuine CHOICE and the recorded reason is a real one — but it is undermined by
its own deployment. An attacker who wants to know whether an app UUID exists sends it to
`POST /api/v1/sync/{appID}` and reads 403-vs-404 there; the existence oracle the 404
suppresses under `/apps` is published under `/sync`. Neither ADR-007 nor the S1 fix
mentions the other, and nothing reconciles them — the inconsistency itself has no recorded
reason.

*Corrected 2026-12-17 (review round 1): this paragraph said "suppresses on 58 routes is
published on 3". Both halves are wrong. The 58 `{appID}` routes are 53 under `/apps`, two
of which (the reviews pair) reach no check at all, plus five outside it — `POST
/sync/{appID}` (`router.go:489`), `POST /sync/enqueue/{appID}` (`:493`),
`DELETE /admin/apps/{appID}/data` (`:532`),
`POST /admin/apps/{appID}/rebuild-read-model` (`:533`) and
`POST /internal/sync/transactions/{appID}` (`:575`). Of those five, three carry ⑪'s inline
403, the two `/admin` ones carry nothing at all (⑮), and `GET /apps/{appID}/subscriptions/
{subscriptionID}` answers the same existence question **twice**, 404 then 403
(`subscription.go:284`, resolution point #8).*

A third shape exists in the external API: `ErrAppAccessDenied` → 403 for single lookups,
but a batch request silently drops the unauthorized ids into `not_found[]`
(`subscription_status_service.go:103-117`), which is the 404 philosophy arrived at
independently, on a different key — in the one of its two service files that has tests.

A fourth: 404-as-denial on `DELETE /api/v1/devices`, where an unowned device token returns
`ErrDeviceTokenNotFound` (`notification_service.go:135`, point #12). Four codes for one
question, each locally defensible.

The ownership check itself is one equality on a UUID already loaded by the preceding
`FindByID`, so the cost is one extra partner-account lookup per request (`:82`), cached
nowhere. ADR-007 priced it as "Additional database lookup per request (acceptable)".

</details>

<details><summary>⑮ — why AdminMW cannot deny anyone, and how to tell</summary>

Three facts, each individually unremarkable, whose conjunction is the finding:

1. `valueobject.Role` has exactly two values, `OWNER` and `ADMIN` (`role.go:5-8`), and
   `IsValid()` accepts both (`:14-20`).
2. The database agrees: `role VARCHAR(20) NOT NULL CHECK (role IN ('OWNER','ADMIN'))`
   (`migrations/000001_create_users_table.up.sql:18`). There is no third value to store.
3. `hasRequiredRole` short-circuits on `userRole == RoleOwner` (`role.go:34-37`), and ③
   assigns `RoleOwner` to every JIT-provisioned user (`entity/user.go:36`).

Grepping every write to `user.Role` outside org membership finds only
`user_repository.go:51`, `:85` (scan) and `:114` (update, writing back whatever was read).
Nothing demotes anyone, so branch 1 of `hasRequiredRole` is taken for every account that
exists. `role_test.go` has five cases and no insufficient-role denial, because no value
would produce one — `TestRoleMiddleware_AdminAccessingOwnerOnlyRoute` denies an ADMIN on an
OWNER-only route, the only denial the type system permits, and no route is registered that
way.

What it exposes, at `router.go:523-537`: `GET /admin/users` (every tenant's email, role,
plan tier, onboarding state), `/admin/onboarding`, `/admin/sync`, `/admin/billing`, two
scheduler triggers, `POST /admin/apps/{appID}/rebuild-read-model`, and
`DELETE /admin/apps/{appID}/data` → `AdminHandler.ResetAppData` (`handler/admin.go:111-129`),
which parses the UUID and deletes with no tenancy check — reasonably, since the route is
supposed to be operators-only.

Note what this is *not*: not a bypass of ⑥ or ⑩ for ordinary data routes, which remain
scoped. It is one route group whose only protection is a predicate that cannot return false.
A non-privileged role would close it and would need a migration widening the CHECK, a new
default in `NewUser`, and a decision about existing rows — presumably why it has not
happened, but no document says so. `docs/developer/02-firebase-auth-user-management.md:130`
tells a maintainer how to add a role, and :137 explains the OWNER superset as intentional,
without connecting it to :135's default.

</details>

<details><summary>㉓ ㉖ — what can actually race on the client</summary>

Three mechanisms interact: a per-request token read (㉒), a process-global mutable
`X-Org-Id` (㉓), and an unconditional global sign-out inside an interceptor (㉖).

**What cannot happen.** The header cannot forge a tenant. ⑥ checks `X-Org-Id` against
`FindByOrgAndUser` on every request, so a stale or hostile value yields that user's own
org, a 403, or a 404 — never another tenant's data. This is the single most important
property on the client side and it comes entirely from the server.

**What can.** Four observable states, in rough order of likelihood:

1. **Stale org across a user switch.** `setOrgId` has exactly one caller
   (`organization_provider.dart:111`) and `setOrgId(null)` has none. `_onAuthChanged`
   (`app.dart:403-409`) does nothing when `isAuthenticated` is false, so sign-out leaves
   both `_currentOrg` and the Dio header set. On a shared browser tab, user B's first
   requests after signing in carry user A's `X-Org-Id` until `loadOrganizations` →
   `selectOrganization` overwrites it. Each such request gets 403 "not a member of this
   organization" from ⑥ — correct, and indistinguishable in the UI from a permissions
   problem, because `_mapError` renders 403 as "You don't have permission to perform this
   action" (`api_client.dart:133-134`).
2. **Sign-out from any 401.** `_ErrorInterceptor.onError` calls `signOut()` on every 401
   with no inspection of which request failed (`api_client.dart:113-115`). One expired
   token, one malformed `Authorization` header, one route that 401s for its own reasons,
   and every provider's in-flight work is abandoned and the user is on `/login` via ㉔.
   The `signOut()` future is not awaited, so the navigation and the sign-out race each
   other.
3. **Concurrent org loads.** `loadOrganizations` is called from three places —
   `initState`'s post-frame callback (`app.dart:90-94`), `_onAuthChanged` (`:407`) and
   `createOrganization` (`organization_provider.dart:127`) — and has no re-entry guard,
   despite the comment at `app.dart:406` claiming one. Two overlapping calls both reach
   `selectOrganization`, which assigns `_currentOrg` and the header; last writer wins.
   Harmless when both resolve the same org, which is the normal case, and the reason this
   has never been noticed.
4. **Requests with no `Authorization` at all.** ㉒ emits no header when `currentUser` is
   null (`api_client.dart:97-103`), so a request issued in the window between sign-out and
   the router's redirect goes out bare, 401s, and re-enters ㉖.

Nothing on the client is pinned by a test: `grep -rln "setOrgId\|X-Org-Id"
frontend-flutter/test` returns nothing. `verification.md:93` and `:97` are the manual
checks — "check network tab: API calls include `X-Org-Id` header" and "Logout → login →
orgs reload, header set again". The second row is precisely state 1 above, written as the
expected behaviour, and it passes: the header *is* set again, a moment later than the first
requests go out.

</details>

<details><summary>Which recorded claims about this subsystem are now wrong</summary>

Separate from "reason unrecorded": these are reasons and facts that *are* recorded, which a
maintainer would act on, and which the code contradicts. A wrong recorded claim is the more
expensive kind, because it stops the search.

| Where | Says | Code says |
|---|---|---|
| `DECISIONS.md` ADR-036 choice 4 | "Auth/ownership checks handled by router-level middleware, not in `resolveAppFromRequest()`" | The ownership check is *in* `resolveAppFromRequest` (⑩), and no router middleware ever checked app ownership |
| `docs/designs/14-org-and-team.md:17`, `:39`, `:55`, `:97` | "**FACT (verified)** — RBAC middleware is unused"; wiring it is "(highest priority)" | Wired at 10 routes since S2 (⑬) |
| `docs/designs/14-org-and-team.md:65` | cross-org denial test "**TODO — no such test exists**" | Still true — and the test S2 added tests role, not org (see the second centrepiece section) |
| `docs/designs/03-forecasting.md:61`, `04-dashboard-kpis.md:55`, `05-risk-and-churn.md:53`, `07-fees-and-payouts.md:54`, `10-subscriptions.md:54`, `12-revenue-timeline.md:59`, `13-stores.md:51` + `07-fees-and-payouts-sequence.puml:13` and `04-dashboard-kpis-sequence.puml:40` | the systemic "`resolveAppFromRequest`, **no org-ownership check**" divergence, cross-referenced across the set | Closed by S1 (⑩). **Nine** documents still describe the hole |
| `docs/designs/02-ai-chat.md:52` | resolver isolation "**UNVERIFIED (UNKNOWN)**" | Verified open — the repos filter on `app_id` only (centrepiece, item 2) |
| `docs/SECURITY_FINDINGS.md` S1 status + commit `dbf1bdf` | "single chokepoint fixes all app-scoped handlers" | Fixes all that call it; `review.go:192` and the nine GraphQL resolvers do not |
| `frontend-flutter/lib/app.dart:406` | "Idempotent: provider's own `_isLoading` guard prevents concurrent calls" | `OrganizationProvider.loadOrganizations` has no such guard (㉕) |
| `docs/developer/02-firebase-auth-user-management.md:16` | `auth.go` is "~135" lines, with no mention of org provisioning, revocation or the email gate | 207 lines; ⑤, ⑰ and ⑲ all live there |
| `IMPLEMENTATION_LOG.md:311` | the bootstrap "uses a `_orgLoaded` flag to avoid redundant calls. Resets on logout so orgs reload on next login" | Both removed by `11c0c7b`; nothing resets on logout now (㉓ state 1) |

*Corrected 2026-12-17 (review round 1): the tally was nine files but listed only eight,
omitting `04-dashboard-kpis-sequence.puml:40`, and included `17-export.md:54`, which should
not be there — it states the gap conditionally ("shares the … gap **if wired**") and the
export routes are not wired (⑩, three unreachable call sites), so it is conditional and
true. `02-ai-chat-sequence.puml:27` was also proposed for this tally and is likewise
excluded, for the stronger reason: its "parses appID from ARGS / no org-ownership check
here (DIVERGENCE)" is attached to the GraphQL resolvers, where it remains exactly correct
(centrepiece finding 2). Not every document repeating the sentence is stale; the two that
scope it to code S1 never touched are the two that are still right.*

The pattern is consistent: the S1-S7 sprint fixed code and updated `SECURITY_FINDINGS.md`,
and left the eighteen as-built designs that sourced the findings describing the pre-fix
system. A reader who starts from the designs — which is what they are for — concludes that
the IDOR is open and the RBAC middleware is unwired, and will not look for the two paths
where something like the first is in fact still true.

</details>

<details><summary>Where the reasons were looked for</summary>

Every "reason unrecorded" above is a verdict after searching, not an absence of effort.

**Searched:** `DECISIONS.md` — all 52 ADRs read for this subsystem; five are load-bearing
(ADR-003 Firebase, ADR-007 sync tenant isolation/403, ADR-034 organizations, ADR-035
`resolvePartnerAccount`+`FindByOrgID`, ADR-036 UUID-first) and ADR-042 explains the
404/503/500 split in `app_lookup.go`. `IMPLEMENTATION_LOG.md` (`:304-315` the X-Org-Id
bootstrap, `:317-345` the missing-OrgID fix, `:348-395` the original org model,
`:2646-2695` the org-scoping of 26 endpoints, `:46-54` the three-state DB model).
`future.md` (`:10` transactional `CreateOrganization` — verified in ⑤; `:23` the
`review.go` `findApp` 404-on-infra item, which is where the missing ownership check hid —
cited as `:14` in the first draft, which is the Razorpay billing row).
`PROD_TEST_TRACKER.md` (no auth/tenancy row; `:199`/`:220` are client routing).
`verification.md` (`:7-17` org + default-app persistence, `:89-97` the org-context load
including the logout→login header row, `:257` auth-middleware 503).
`docs/SECURITY_FINDINGS.md` (S1-S7 in full, plus the "Already solid (do not regress)" list and the
remediation order). `docs/designs/` (`14-org-and-team.md`, `15-auth.md`,
`08-revenue-api.md`, `02-ai-chat.md`, and the eight files carrying the systemic D-cross-ref
tabulated above). `docs/prds/` (`15-auth.md:20` the OWNER/FREE default). `docs/developer/`
(`02-firebase-auth-user-management.md` in full — the only developer doc on this subsystem;
`03-shopify-partner-integration.md:156` on ADMIN-gating; `13-revenue-api.md`;
`32-admin-dashboard-mixpanel.md:11` on `AuthMW + AdminMW`). `docs/SEQUENCE_current.puml:53`,
`:1063-1076`; `docs/diagrams/puml/32-admin-dashboard-sequence.puml`;
`docs/diagrams/puml/41-backend-api-endpoint-map.puml:21`. `CLAUDE.md` (§12's endpoint auth
table). The migrations (`000001`, `000036`, `000037`, `000042`). Every code comment on the
path. And the commit log: `git log -S` on `findApp`, `setOrgId`, `statusCode == 401`,
`_orgLoaded`, and the full body of `dbf1bdf` (the S1 commit, which carries the entire
as-built backfill).

**Where the reasons actually live: ADRs and code comments, in that order.** This subsystem
is the best-documented one in the corpus — ADR-034's nine numbered choices and ADR-035's
five cover ⑥, ⑨ and ⑧ completely, and the defensive details carry comments naming the
failure they guard (`app_lookup.go:56-57` the IDOR, `org_handler.go:406-407` the prefs
overwrite, `org_service.go:181-182` the invite hijack, `org_service.go:65-69` the slug
collision, `config.go:92-95` the lockout). That is the opposite of the pattern the other
derivations in this series found, and it makes the unrecorded items stand out rather than
blend in.

**The eight unrecorded items, in full.** (1) Why ⑪'s three inline copies were never folded
into ⑩, or ADR-007's 403 reconciled with the chokepoint's 404. (2) Why `review.go`'s
`findApp` was left out of the S1 fix — and why a `future.md` item written about those exact
lines records only the error code. (3) Why the nine unscoped GraphQL resolvers never got an
S-number, when `02-ai-chat.md` ranked the same issue "highest stakes". (4) Why member-
management asserts role but not the target's org. (5) Why sync jobs are keyed to the user
rather than the org, inside an org-shared pipeline. (6) Why nothing in the client calls
`POST /auth/logout`, leaving ⑰'s revocation check with nothing to check. (7) Why a 401 on
any request signs the user out globally, and why `setOrgId(null)` is never called. (8) Why
`users.role` has no non-privileged value — the conjunction in ⑮.

**What is pinned by tests.** `app_lookup_test.go` (9 tests, including two cross-org
guards), `revenue_api/application/service/subscription_status_service_test.go`
(`TestGetByShopifyGID_CrossOrg_Denied` at `:155`, `TestGetByShopifyGIDs_Batch_
ExcludesOtherOrg` at `:168` — the only cross-org *batch* test in the product),
`auth_test.go` (12, covering JIT
provisioning, org provisioning, provisioning-failure-does-not-block, the email gate and
both DB-outage paths), `org_role_test.go` (the role matrix, with the org blind spot noted
above), `org_notification_prefs_test.go` (viewer-edits-other → 403), `role_test.go` (5,
none of which can deny an existing account), `org_context_logging_test.go` (tenant fields on
the request logger — not authorization), and the S6 Revenue API isolation suite. **Not
pinned anywhere:** `OrgContextMiddleware`'s membership denial itself (there is no test that
a non-member gets 403 from ⑥), any cross-org member-management attempt, `AdminMW` on a
non-privileged account (impossible to write), `usage_status_service.go` (no test file at
all, so half of ㉑ is unverified), `ResetAppData`'s unfiltered `DELETE FROM shops`, and
every client-side behaviour in ㉒-㉖.

</details>

## The reusable core = 7 pieces

Strip LedgerGuard out and this is the shape of any multi-tenant product with a hosted
identity provider.

1. **Authentication answers *who*; it never answers *what*.** Three mechanisms here
   establish an identity and none of them scopes a single row. Every place that reads an
   id out of a URL is a separate authorization decision, and the number of them is the
   number of places the system can be wrong.
2. **The object's owner must be compared to the caller's, at one place, and every path to
   the object must go through it.** A chokepoint is worth what its coverage is worth. Two
   paths here reach the same objects without it — one because it predates the chokepoint
   and nobody re-grepped, one because it lives in a different package. Both were visible to
   people who were looking at the surrounding lines.
3. **Count the resolution points from the code, and expect your first count to be low.**
   The diagram shows the three a designer intended; a careful read found twelve; a review
   of that read found fifteen, and two of the three it had missed returned a status code
   the read's own framing said that kind of route does not return. The extras are not
   duplicates — they are *different questions on different keys* — which is both why no
   single reading of the code reassures you and why no single reading finds them all. If
   the count matters, publish the partition and the method, so the next reader can falsify
   it instead of trusting it.
4. **A role gate proves a role; it does not prove the target is in scope.** `role == ADMIN`
   is one half of the question. `target.tenant == caller.tenant` is the other, it cannot be
   expressed in route middleware when the target is a path parameter, and so it is the half
   that gets skipped — in the same sprint that added the first half.
5. **An enum with no non-privileged value is not an access control.** Before trusting any
   role check, enumerate the values the type and the database schema permit, and the
   values any code path writes. If the deny branch is unreachable, the check is a comment.
   Both halves of that fact can be written down, in the same file, and still never be put
   together.
6. **Provision tenancy transactionally, or make the repair idempotent against partial
   state.** Two writes with no transaction gives a state defined by the absence of the
   second write — and a backfill that keys on exactly that absence cannot distinguish
   "never provisioned" from "half provisioned", so the documented repair doubles the
   damage.
7. **Revocation needs both halves, and the half in the client is the one that goes
   missing.** A server that checks revocation on every request and a client that never
   asks for a revocation gives you the cost of the check and none of its benefit — and the
   security document records the capability as shipped, because the endpoint exists.

The rule worth copying verbatim: **a tenancy check belongs at one place, and the thing that
proves it is a grep for every other path to the same object — not the existence of the
chokepoint.**

## What this does not include

- **Partner token encryption and the connect flow.** ⑧ records only that the partner
  account carries an org id. AES-256-GCM, key rotation, `/apps/available`, `/apps/select`
  and the plan-gated app limit (ADR-037) are `docs/prds/11-connect-onboard.md`.
- **The invitation flow's own security.** `AcceptInvitation`'s email binding
  (`org_service.go:183-226`, S3) closes invite-hijack and is tested; the 7-day expiry,
  the 256-bit token, the plan-limit arithmetic and the fact that the token is still
  returned in the API response because no `EmailSender` is wired (`main.go:708-710`) are
  that flow's story, not this chain's.
- **Rate limiting and the audit trail on the external API.** ⑳ and ㉑ cover who the key
  is and what it may read. The per-key limiter, its Redis store and fail-open default, and
  `api_audit_log` are S6/S7 and `docs/designs/08-revenue-api.md`.
- **Webhook authentication.** `/webhooks/shopify/*` and `/webhooks/razorpay` are mounted
  outside every middleware in this chain (`router.go:108-124`) and authenticate by HMAC
  over the body. Different mechanism, different document.
- **Billing and plan tiers.** `PlanTier` is assigned by ③ and moved to the organization by
  ADR-034, and plan gates (`MaxMembers`, `CanUseWebhooks`, `MaxApps`) refuse requests this
  chain would allow. They are an entitlement check, not an identity one.
- **Whether `/internal` and `/admin` should exist as HTTP surfaces at all.** ⑮ and ⑯
  explain what forced each given that they do, and record that one gate cannot deny and
  the other names nobody. Whether operator access belongs behind a network boundary rather
  than a role column is a decision no document in this repository has taken.
