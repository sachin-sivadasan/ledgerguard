# Admin security checklist

**Status as of 2026-12-24.** Verified by reading the code, not by running a scanner or a
pentest. Where a row says "unknown" it means nobody has checked, which is different from
"no".

The checklist itself came from a conversation, not from a standard. It is narrower than
OWASP ASVS and sharper than ISO 27001 Annex A for a product of this size, which is why it is
the one being tracked. See *Framework mapping* at the end.

Legend: ✅ done · ⚠️ partial · ❌ not done · ➖ not meaningful yet

---

## Login

| | Item | Evidence |
|---|---|---|
| ❌ | **Two-factor for every admin** — passkeys or an authenticator app over SMS | No MFA anywhere in the tree. Sign-in is **email + password only** (`auth_provider.dart:64`), so there is no second factor inherited from a Google account either. **The platform admin can list every user and reset any app's data, behind one password.** Needs a Firebase **Identity Platform** upgrade — a console change with its own pricing, not a code change. |
| ❌ | **Two-factor for customers** | Same mechanism, same blocker. Shopify requires 2FA on Partner accounts *(verify)*; if so, a password-only mirror of the same revenue data is the weaker door. |
| ✅ | **Individual accounts, no shared logins** | `PLATFORM_ADMIN_EMAILS` is an allowlist of individual addresses |
| ⚠️ | **Rate limiting on login** | Per-API-key limiting exists (`router.go:628`). **Login itself is not rate-limited by us** — Firebase applies its own, which we do not control or observe. |
| ❌ | **Short idle timeout, re-login before sensitive actions** | Neither |
| ⚠️ | **Access removed promptly when someone leaves** | Member removal exists; no process, and untested with one person |

## Access

| | Item | Evidence |
|---|---|---|
| ✅ | **Deny by default** | The `/admin` group is not mounted at all unless both `AuthMW` and `AdminMW` exist (`router.go:609`) — the route fails to exist rather than failing open |
| ⚠️ | **Permissions checked server-side for every action** | Mostly — **and this is the category that keeps failing.** F6, F7, F8, F72, F83 were all the same bug, and all were found by reading code, not by a test. |
| ⚠️ | **Exports and bulk deletes restricted separately** | **Partly, 2026-12-24.** `ResetAppData` now requires the app id to be **repeated in the request body** — a mistyped or stale id in a URL is a 400 rather than an unrecoverable wipe. Not a separate *gate* (it is still in the admin group), and not a security control: it guards the operator's own slip, which is the realistic failure for a single-operator tool. Exports still have no separate restriction. |
| ❌ | **Admin behind VPN, SSO or IP allowlist** | Public, protected by auth alone |
| ✅ | **Email verification actually reachable** | **Fixed 2026-12-24.** The client never sent a verification email, so no account could become verified through the product — which meant `FIREBASE_REQUIRE_EMAIL_VERIFIED` could never be enabled, **and** the platform-admin gate (which requires verification independently) was passable only by verifying out of band. Signup now sends one, with resend and refresh. |
| ❌ | **Least privilege for the application database role** | **Found 2026-12-24.** The app connects as the Postgres **cluster superuser** — `POSTGRES_USER` in the official image is the superuser (`docker-compose.cohost.yml:15`) and the code default is literally `postgres` (`config.go:134`). It can disable any trigger, drop any table, read anything. This is a bigger gap than most rows above it and the checklist did not have it. |
| ➖ | **Roles reviewed quarterly** | One person |

## Logging

| | Item | Evidence |
|---|---|---|
| ⚠️ | **Who, what, when, from where, old and new values** | **Partly fixed 2026-12-24.** `ResetAppData` now writes an audit row inside its own transaction, carrying the actor and the per-table counts — the gap below is closed. Still missing: old/new values (deferred), and `org_audit_log` rows are still cascade-deleted with their org. *Previously:* was ⚠️; **downgraded on review**, for two reasons the ⚠️ hid. **(a) The most destructive action in the product writes no audit row at all** — `AdminHandler.ResetAppData` (`admin.go:112`) deletes every subscription, transaction, snapshot and event for any app, cross-tenant, and its entire trail is two `zap.Warn` lines; the comment at `admin.go:120` even says *"This is the only audit trail for the deletion"*. **(b) Audit rows are cascade-deleted with their subject** — `org_audit_log.org_id … ON DELETE CASCADE` (`000036:59`), so deleting an org erases its own history including the `org.deleted` row written a statement earlier. Also no old/new values. |
| ⚠️ | **Audit writes are guaranteed** | **Partly fixed 2026-12-24:** the 11 discarded errors in `org_service.go` now report, and `ResetAppData` refuses to delete if it cannot record. Still async-and-undrained for `AuditService.Log`. *Previously:* | Every call site is `_ = s.auditService.LogAction(...)` (14 in `org_service.go`); `AuditService.Log` writes in a detached goroutine on `context.Background()`, lost on shutdown; the API-key logger drops rows when its channel fills. A row that may never have been written, with nobody told, is the weak end. |
| ⚠️ | **Failed logins, permission changes and exports logged** | Partial, no systematic coverage |
| ⚠️ | **Never log passwords, tokens or card numbers** | Was ✅; **downgraded 2026-12-24 on review.** One path is guarded (the webhook URL token, by `TestWebhookTokenIsNotLogged`). But `LogSyncFailed` writes a **raw error string** into `audit_log.details` (`audit_service.go:137`), and Partner API errors carry request URLs — the standard way a token reaches a log. Nothing checks it. One tested path is not the claim. |
| ❌ | **Admins can't edit or delete the logs** | **Deliberately not attempted — see ADR.** The app connects as Postgres cluster superuser, so no in-database control binds it; a trigger was planned, found bypassable in one statement, and would also have broken org/user/API-key deletion via FK cascades. Blocked on least privilege, which needs the host rebuild. *Previously:* Nothing prevents it. The app owns the tables, and a Postgres owner cannot be `REVOKE`d from their own. *Planned: Tasks 1-3 of the append-only plan — a trigger, then taking ownership away from the app.* |
| ❌ | **Alerts on unusual activity** | None |
| ⚠️ | **Audit logs can be reviewed** (CIS 8.11) | **Added 2026-12-24:** `GET /api/v1/admin/audit`, platform-admin gated — the platform `audit_log`'s first reader ever. `org_audit_log` already had one. `api_audit_log` still has none, and its `request_params` column is never parsed back. |
| ✅ | **Cross-tenant admin actions are recorded** | **Done 2026-12-24 (ADR-065).** All eight `/admin` handlers now audit; previously one did. Mutations refuse when they cannot be recorded; reads proceed and log. `details` carries the query shape, never the results. |
| ⚠️ | **Audit writes are durable** | **Admin actions only.** `AuditService.Log` is a fire-and-forget goroutine that swallows its error, so a non-admin row can be lost on shutdown with nobody told. The honest description of this table is *best-effort activity, retained 180 days, with a durable record of admin actions inside it* — not "an audit trail". Fixing it needs an outbox or a transactional write. |
| ❌ | **Failed logins are visible** | **Not possible from the backend.** Firebase authenticates the client directly; `auth.go:75` only ever sees an already-minted token. A wrong password never reaches this process. Needs Firebase Identity Platform logging. Nothing here may be named a "failed login". |
| ✅ | **Audit log retention is chosen** (CIS 8.10, *Retain Audit Logs*) | **180 days, chosen 2026-12-24**, set in `deploy/cohost/` and `docker-compose.prod.yml`. Local dev (`docker-compose.yml`) is left on the code default and prunes nothing — deliberate. Was `0 = keep forever` with **no pruner on `audit_log` at all**, so the platform log grew without bound whatever the setting said. There is no cold tier: backups default to 14 days, so the prune is the whole of retention. Not 90 (thin, when it is all there is), not 365 (nothing requires it; less personal data is the better default). CIS 8.10 is commonly cited at a 90-day minimum — the "90 hot + 1 year cold" split is a best-practice overlay, not the safeguard's text, so it is not load-bearing here. |

---

## What is actually adopted

**Nothing from this list has been adopted as a result of this review.** Three rows are ✅
because the code already happened to do them.

Three rows are planned and not built:
`docs/superpowers/plans/2026-12-24-append-only-audit-logs.md` covers *old/new values* and
*admins can't edit the logs*.

**The highest-value *blocked* item is admin MFA** — a Firebase console upgrade, not engineering.

**The highest-value *actionable* item is audit completeness for admin actions**, and it is not
what the append-only plan was written to do. A security review of that plan on 2026-12-24
found the priority inverted: nothing in this codebase has ever issued an `UPDATE` or an
unguarded `DELETE` against an audit table, so the plan hardened a bug that does not exist —
while the most destructive action in the product writes no audit row at all, audit writes are
fire-and-forget, and the rows that do exist are cascade-deleted with their subject.

Distinguishing blocked from actionable matters: otherwise the blocked item becomes the reason
nothing moves.

## Framework mapping

| Framework | What it is | Where this checklist sits in it |
|---|---|---|
| **OWASP ASVS** | Free, testable requirements for a web app. Developer-level. | This checklist touches its access-control and logging chapters and ignores the rest (input handling, crypto, session management). |
| **ISO 27001:2022 Annex A** | Organisational controls. **Certifiable** — and only meaningful as a certificate, which requires a paid accredited auditor and annual re-audit. | The technical half overlaps; the organisational half (HR screening, supplier management, separation of duties) is meaningless with one person. Not a goal until a customer asks. |
| **CIS Controls v8** | Free, prioritised operational safeguards, tiered so a small team can do the first tier. | Control 8 (audit log management) is the overlap. Tier 1 is worth running through during the Hetzner rebuild. |

**Category names above are reliable; sub-clause numbers are not.** ASVS 5.0 reorganised
chapters relative to 4.0.3. Check the current published spec before putting a clause number
in front of a customer.

## How to use this file

Update the row, not a summary. A count in a heading ("7 of 15 done") is the statement that
decays first — three separate places in this repo have carried a count that disagreed with
its own rows.
