# PRD: Org & Team (multi-tenancy) (as-built)

**Date:** 2026-09-26 · **Author:** sachin.s · **Status:** Draft (backfilled from implementation)
**Security sections re-verified against the code 2026-12-24** (`8157cf1`): four open questions
and one non-goal were closed in the intervening three months and the lists still said otherwise.
Nothing else in this document has been re-checked, so treat the rest as of 2026-09-26.

> **As-built PRD**, reverse-derived from code. Markers: **FACT** / **INFERRED** / **UNKNOWN**.
> Success metrics are **PROPOSED** (future), not historical. Sources:
> `handler/{org_handler,audit_handler}.go`, `application/service/{org_service,org_audit_service}.go`,
> `middleware/org_context.go`, `middleware/auth.go`, `valueobject/org_role.go`,
> `frontend-flutter/lib/screens/settings/{team,audit_log}`, `providers/organization_provider.dart`.
> ⚠️ Security-sensitive; the RBAC/isolation findings below are verified against code in the design doc.

## Problem & evidence

LedgerGuard is multi-tenant: a partner's data belongs to an **organization**, and teammates collaborate with different privilege levels. The product needs orgs, membership, roles, invitations, and an audit trail — with hard isolation between tenants.

- **FACT:** a full org/member/invitation/role/audit system exists, with membership-verified org-context middleware and a comprehensive `org_service` test suite.
- **UNKNOWN — original demand evidence not recorded.** Open question — owner: Product.

## Target users

**INFERRED:** the workspace **OWNER/ADMIN** managing a team, and **VIEWER** teammates with read-only access. One user may belong to multiple orgs.
- **Not the target:** merchants; external collaborators without an account.

## Proposed solution (as-built behavior)

**FACT — orgs & membership.** On first login, a **personal org is auto-provisioned** (name from the email local-part), creator added as **OWNER** (`auth.go:93-99`, `org_service.go`). Users can create/list/switch orgs; the frontend has an org switcher + role-gated UI (`organization_provider.dart`).

**FACT — org-context & isolation.** `OrgContextMiddleware` resolves the org from `:orgId`/`X-Org-Id`, **verifies the caller is a member** (`FindByOrgAndUser` → 403 if not), rejects suspended members, and injects org+member into context (`org_context.go:36-91`). **This is real tenant isolation at the org layer** — not header trust.

**FACT — roles (3):** OWNER / ADMIN / VIEWER (`org_role.go`), with a permission matrix (OWNER: everything; ADMIN: manage members/sync/audit, but not admins/org-settings; VIEWER: read-only). A `RequireOrgRole` middleware exists.

**FACT — invitations.** Invite by email+role, **256-bit crypto/rand token**, 7-day expiry (`org_service.go`); accept while logged in via `/invitations/:token/accept`; owner-protection on remove/suspend/role-change; plan member-limits enforced. Actions audited.

**FACT — audit log.** Org-level `org_audit_log` captures org.created/updated/deleted, member.invited/joined/removed/suspended, role.changed, invitation.revoked, webhook.configured (actor, action, target, metadata, IP).

### Key screens

**No new wireframe** (as-built). Real surfaces: `settings/team_screen.dart` (members, invite, role change), audit-log screen, org switcher.

## Platform & policy constraints

**FACT.** Auth is Firebase (`auth.go`); org membership is the authorization boundary. Plan **member-limits** enforced at invite. Invitation **email delivery is not implemented** (the token is returned in the API response for the frontend to deliver).

## Pricing-tier impact

**FACT:** member count is plan-limited (enforced at invite). **UNKNOWN** whether roles/audit are tier-gated. Open question — owner: Product.

## Migration for existing users

**FACT/INFERRED:** a backfill migration (000042) recovers users created without an org (provisioning-failure path, `auth.go:98`). Otherwise additive.

## Success metrics (PROPOSED — future-facing)

None measured today. Proposed:
1. **Isolation (must-hold):** 100% of cross-org access attempts (member of A requesting B) are
   refused. *Updated 2026-12-24:* the refusal is **404, not 403** — deliberately, so it does not
   confirm another org's app exists (`app_lookup.go`). Coverage is now partly mechanical: a
   discovering test asserts every `{appID}` route reaches the ownership check. Still unverified:
   the ~50 routes that take no resource id.
2. **RBAC correctness:** 100% of privileged actions (org update/delete, role change, audit read,
   invitation revoke) are rejected for insufficient roles. *Updated 2026-12-24:* each is gated at
   the route and, for role changes, re-checked in the service — but **no test asserts the gates
   are present**, so this metric is argued from reading, not measured. See the open question.
3. **Invite integrity:** an invitation can only be accepted by the invited email — **enforced**
   (`org_service.go:223-226`), checked before invitation state is read.

## Non-goals (deliberately absent in code)

1. **No SSO/SAML** — Firebase email/password auth only. **INFERRED.**
2. **No custom roles/granular permissions** — three fixed roles. **FACT.**
3. **No backend invitation email delivery** — token returned to the client. **FACT.**
4. ~~**No audit-log retention/rollup** — unbounded.~~ **CLOSED 2026-12-24** — 180 days, and the
   platform `audit_log` had no pruner at all until then (PR #174, ADR-065).

## Open questions (several are security items — see the design doc's DIVERGENCE list)

> **Four of these were closed and the list had not been updated (corrected 2026-12-24).** They
> are struck through rather than deleted: a reader who met the old list needs to see which
> claims were retired and on what evidence, and a document that lists a closed hole as open
> gets someone to "fix" what is not broken — or to assume the rest of the list is equally
> stale.

- ~~**RBAC middleware is largely unused** — privileged handlers (UpdateOrg, DeleteOrg,
  ChangeRole, RevokeInvitation, ListAuditLog, UpdateNotificationPrefs) appear to lack
  role/org-context gating, risking self-escalation or cross-org mutation via guessed UUIDs.~~
  **CLOSED — verified in the routes 2026-12-24, and it is defence in depth, not a single gate.**
  `UpdateOrg`, `DeleteOrg`, `ChangeRole` sit behind `RequireOrgOwner()`
  (`router.go:536,537,542`); `RemoveMember` and `RevokeInvitation` behind `RequireOrgAdmin()`
  (`:541,:550`); `ListAuditLog` behind `RequireOrgAdmin()` (`:554`). **Independently**, the
  service re-checks: `ChangeRole` confirms the target is in the caller's org and refuses to
  demote an owner (`org_service.go:364-370`). `UpdateNotificationPrefs` is self-or-admin in the
  handler (`caller.ID != memberID && !caller.Role.CanManageMembers()`).
- ~~**Invitation acceptance doesn't verify the accepting user's email** matches the invite →
  invite-hijack.~~ **CLOSED** — `AcceptInvitation` compares the invite's email to the
  authenticated caller's, case- and whitespace-insensitively, **before** reading invitation
  state, so a wrong-email caller cannot probe whether an invite exists
  (`org_service.go:223-226`).
- ~~**Residual app-scoping gap:** app-scoped endpoints don't cross-check `appID` belongs to the
  caller's org.~~ **CLOSED** — `resolveAppFromRequest` compares `app.PartnerAccountID` to the
  caller's account and returns 404 (not 403) so it does not confirm another org's app exists.
  Swept mechanically 2026-12-24: 60 of 62 `{appID}` routes reach it, and the two that do not are
  the `/admin` pair, cross-tenant by design with their own controls (ADR-064, ADR-065).
- ~~**Audit retention** unbounded.~~ **CLOSED** — see non-goal 4 above.
- **No email delivery** for invitations — implement backend send? Owner: Eng/Product. **STILL
  OPEN** (`NewNoopEmailSender`, `main.go:778` — the token is returned in the API response).
- **Missing tests: no cross-org-denial or handler-RBAC tests.** Owner: Eng. **STILL OPEN, and it
  is the one that matters most now.** The gates above are correct *today*; nothing fails when a
  future route or handler omits one. A route-level guard for the `{appID}` family exists
  (`route_ownership_test.go`); there is **no** equivalent asserting that each privileged org
  route carries its `RequireOrgOwner`/`RequireOrgAdmin` middleware, and no test that a VIEWER is
  actually refused. Three times in this repo a server-side check existed but was keyed to an
  identifier the real caller never supplies — reaching a gate is necessary, not sufficient.
- Role/audit tiering by plan? Owner: Product.
- **Granular/custom permissions — considered and rejected 2026-12-24.** Prompted by reviewing a
  prior project's CanCan + rolify model (DB-stored permissions: profile + polymorphic resource +
  action + serialized conditions). Rejected for now: it moves authorization from code — typed,
  unit-tested, mutation-tested, CI-gated — into database rows with none of that, and that
  implementation's failure modes were all **fail-open** (a conditions check that returned `true`
  unconditionally; `.last` over unordered matches; `.any?`, so adding a condition *widened*
  access). The current model fails closed. **Reverses when** a customer asks to grant a person
  access to some apps but not others — org-wide VIEWER is the current answer to that and it is
  all-or-nothing.
