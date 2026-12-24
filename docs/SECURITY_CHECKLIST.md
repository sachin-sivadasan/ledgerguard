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
| ❌ | **Exports and bulk deletes restricted separately** | `ResetAppData` is admin-gated but sits in the same group as the read endpoints. No separate gate for destructive or bulk-export actions. |
| ❌ | **Admin behind VPN, SSO or IP allowlist** | Public, protected by auth alone |
| ➖ | **Roles reviewed quarterly** | One person |

## Logging

| | Item | Evidence |
|---|---|---|
| ⚠️ | **Who, what, when, from where, old and new values** | Three tables carry actor, action, resource, IP and user-agent (`migrations/000024`, `000036:58`, `000015`). **No old/new values** — only a free-form `details`/`metadata` JSONB. *Planned: Task 4 of the append-only plan.* |
| ⚠️ | **Failed logins, permission changes and exports logged** | Partial, no systematic coverage |
| ✅ | **Never log passwords, tokens or card numbers** | Tightened 2026-12-24 — the webhook URL token is redacted from request paths, guarded by `TestWebhookTokenIsNotLogged`, which checks the whole log record rather than the path field |
| ❌ | **Admins can't edit or delete the logs** | Nothing prevents it. The app owns the tables, and a Postgres owner cannot be `REVOKE`d from their own. *Planned: Tasks 1-3 of the append-only plan — a trigger, then taking ownership away from the app.* |
| ❌ | **Alerts on unusual activity** | None |

---

## What is actually adopted

**Nothing from this list has been adopted as a result of this review.** Three rows are ✅
because the code already happened to do them.

Three rows are planned and not built:
`docs/superpowers/plans/2026-12-24-append-only-audit-logs.md` covers *old/new values* and
*admins can't edit the logs*.

**The highest-value open item is admin MFA**, and it is blocked on a Firebase console upgrade
rather than on engineering.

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
