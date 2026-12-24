# Authentication

Verified against ledgerguard@383a92c, 2026-12-24.

**This chain explains how a request proves who it is, and why a stolen password is currently
enough to prove anything the product can be asked.** If you read one section, read *What a
password gets you* — the answer is "everything the account can do", and for one particular
account that includes wiping any customer's data.

Who is allowed to see *which* data, once identity is established, is a separate chain:
[`auth-and-tenancy.md`](auth-and-tenancy.md). This one stops at identity.

```
① WANT: a developer can get into their own account without us storing a password
        └─ need: an identity provider, because a password store is a liability we would
                 then own — hashing, resets, breach notification, rotation
           ⟹ ADD: Firebase Authentication, email + password
                  frontend-flutter/lib/providers/auth_provider.dart:64
                  (signInWithEmailAndPassword), :86 (createUserWithEmailAndPassword),
                  :111 (sendPasswordResetEmail)
                  ⚠ Email and password is the ONLY method. There is no Google or OAuth
                    provider, so there is also no second factor inherited from one — a
                    point that matters in ⑦.

② WANT: the server can trust a request without asking Firebase every time
        └─ need: a token the server can verify on its own, since a round trip per request
                 would put an external dependency in the hot path
           ⟹ ADD: Firebase ID token verification
                  backend/internal/infrastructure/external/firebase_auth.go:54-74
                  behind the AuthTokenVerifier port
                  backend/internal/domain/service/auth_service.go:11-13
                  ⚠ checkRevoked is OPTIONAL (:57-61). With it off, a token stays good for
                    its lifetime even after a server-side sign-out — which is the lever ⑦
                    would need to force re-authentication.

③ WANT: the domain does not know what Firebase is
        └─ need: the claims reduced to what the product actually uses, because the token
                 carries far more and every field read is a coupling
           ⟹ ADD: TokenClaims — UID, Email, EmailVerified. Three fields.
                  backend/internal/domain/service/auth_service.go:5-9
                  ⚠ The token carries more than this, including
                    firebase.sign_in_second_factor when a second factor was used. Nothing
                    reads it, because ⑦ is not built — see that step.

④ WANT: an authenticated request carries a user the rest of the code can use
        └─ need: a local row, because a Firebase UID is not a foreign key and every
                 audit, membership and ownership record needs one that is
           ⟹ ADD: AuthMiddleware — verify, then find-or-create the local user, then put
                  it on the context
                  backend/internal/interfaces/http/middleware/auth.go:84-105
                  ⚠ It CREATES the user on first sight (:91-93). That is why
                    audit_log.user_id can be a live FK — the row exists by the time any
                    handler runs (see audit-trail.md ⑥).
                  ⚠ It is also why the email allowlist in ⑥ has to care about verification:
                    anyone can self-register any address they can receive mail at, and
                    without verification, an address they cannot.

⑤ WANT: an unverified address cannot act
        └─ need: a check on a claim the provider sets, not on anything the client sends
           ⟹ ADD: requireEmailVerified — rejects a request whose token lacks
                  email_verified
                  backend/internal/interfaces/http/middleware/auth.go:40, :58, :84-87
                  ⚠ It DEFAULTS TO FALSE and is not set in deploy/ — so on the real
                    deployment this gate is off. ⑥ is why that is survivable.
                  ⚠ This step is the shape ⑦ takes. The enforcement point for a second
                    factor is this line with a different claim.

⑥ WANT: the operator surface is not reachable by anyone who can register an email
        └─ need: an allowlist, plus proof the address is really theirs — the allowlist
                 matches a string, and ④ lets anyone create an account with any address
           ⟹ ADD: RequirePlatformAdmin — 401 without a user, 403 if not allowlisted,
                  and a SEPARATE 403 unless the email is verified
                  backend/internal/interfaces/http/middleware/platform_admin.go:20-50
                  ⚠ The verification check is made HERE rather than relying on ⑤, and the
                    code says why: ⑤ defaults to false and deploy/ does not set it. Without
                    this, anyone who can self-register as the allowlisted address takes the
                    whole operator surface.
                  ⚠ An empty allowlist denies everyone, which is the right direction.
                  ⚠ It replaced RequireRoles(ADMIN, OWNER), which was a no-op: every signup
                    is RoleOwner.

⑦ WANT: a stolen password is not enough
        └─ need: a second factor, and a server-side check that one was used — a client-side
                 prompt proves nothing to an API
           ⟹ ADD (NOT BUILT): nothing. There is no second factor of any kind.
                  ⚠ The enforcement half is nearly free and is NOT the blocker: a Firebase
                    ID token already carries firebase.sign_in_second_factor, ③ would gain
                    one field, and ⑤ is already the pattern for checking a claim. The
                    blockers are enrolment and a Firebase **Identity Platform** upgrade,
                    which is a console change with its own pricing.
                  ⚠ Nor is there an inherited factor. ① is email and password only, so
                    unlike a product with Google sign-in there is no identity provider whose
                    own 2FA applies.
                  ⚠ Options and the recommendation are weighed in
                    docs/superpowers/plans/2026-12-24-mfa.md. A derivation does not weigh
                    alternatives; that is what the plan is for.

⑧ WANT: a compromised session can be ended
        └─ need: server-side revocation, because deleting a client's copy of a token does
                 not stop anyone holding another copy
           ⟹ ADD (PARTIALLY BUILT): TokenRevoker exists as a port
                  backend/internal/domain/service/auth_service.go:15
                  and ② can check revocation (firebase_auth.go:57-61)
                  ⚠ checkRevoked is configurable and the revoker's reach is not derived
                    here. What matters for ⑦ is that this is the lever for forcing
                    re-authentication after a policy change — a token minted before a new
                    requirement exists does not carry the claim that requirement checks for.

CONSUMER: every authenticated route. ④ puts the user on the context and
          auth-and-tenancy.md takes over from there: resolvePartnerAccount, the org
          membership checks, and the per-app ownership checks that F6, F7, F8, F72 and F83
          were all defects in.
```

## What a password gets you

Everything the account can do, because there is no second factor anywhere (⑦).

For an ordinary customer that is their own revenue figures, their store list, their Partner
account's sync state — commercially sensitive, not catastrophic.

For the **platform admin** it is the whole product:

| Reachable with the admin's password alone | Where |
|---|---|
| Every user in the system | `/admin/users` |
| Delete every subscription, transaction, snapshot and event for **any** app, cross-tenant | `/admin/apps/{appID}/data` — and there is no confirmation step and no restore path |
| The entire platform audit log, including the record of the above | `/admin/audit` (added 2026-12-24) |

Three things narrow it, and none is a second factor: the email allowlist (⑥), the separate
verified-email check (⑥), and the fact that an empty allowlist denies everyone. All three
assume whoever holds the password is the person named.

**And the asymmetry worth stating plainly:** these customers are Shopify app developers, and
Shopify requires 2FA on Partner accounts. The data LedgerGuard holds is derived from accounts
Shopify insists on protecting with two factors, and LedgerGuard protects it with one. Whatever
the right answer is, the current state is that this product is the weaker door to the same
information.

## Detail

<details><summary>⑤ — a gate that defaults off, and the gate that compensates</summary>

`requireEmailVerified` is a real check and it is **off by default**
(`middleware/auth.go:40`), with nothing in `deploy/` setting it. So on the live deployment an
unverified address can act.

That is survivable only because ⑥ makes the check again, independently, for the operator
surface — and the code there says exactly why: *"Checked here rather than relying on
FIREBASE_REQUIRE_EMAIL_VERIFIED, which defaults to false and is not set in deploy/."*

Two lessons sit in that comment. The narrow one: a default-off security toggle is off. The
general one: the author of ⑥ did not trust ⑤ to be enabled, and wrote the check twice rather
than assume. That is the right instinct, and it is also a sign that the toggle should not be
default-off.

</details>

<details><summary>⑦ — why enforcement is the easy half</summary>

The instinct is that adding MFA is a large change. For the **server**, it is not: a Firebase
ID token already carries `firebase.sign_in_second_factor`, ③ reads exactly three claims and
would read four, and ⑤ already demonstrates the pattern of refusing a request whose token
lacks a claim.

What is actually hard is everything around it — enrolment UI, recovery when the only admin
locks themselves out of the account the enrolment lives behind, deciding what happens to
sessions minted before the requirement existed, and a Firebase console upgrade nobody can
make from code.

One trap is worth naming because this repository has fallen into its shape before: the claim
is **absent** when no factor was used, not `false`. A check that reads it as a boolean cannot
distinguish "no second factor" from "we did not look" — the same defect as the Fee Guard's
`?? true`, which rendered a green audit verdict for an audit that never ran.

</details>

## The reusable core = 5 pieces

1. **An identity provider**, so no password store is owned.
2. **A locally-verifiable token**, so identity costs no round trip per request.
3. **A local user row created on first sight**, because an external UID cannot be a foreign
   key and everything downstream needs one that can.
4. **Claims reduced to what is used** — and the knowledge that the unread ones exist, because
   the next requirement is usually already in the token.
5. **A second factor, checked server-side.** A client-side prompt proves nothing to an API,
   and the enforcement point is the same line as any other claim check.

The ordering is the argument: (5) is last to build and first in value, and (4) is what makes
it cheap when its turn comes.

## What this does not include

- **Authorization.** Who may see which data: [`auth-and-tenancy.md`](auth-and-tenancy.md).
- **API-key authentication** for the public Revenue API — a different credential, a different
  chain, and it *is* hashed and rate-limited.
- **Login rate limiting.** Firebase applies its own; we neither control nor observe it.
- **Session lifetime and idle timeout.** Neither exists. `SECURITY_CHECKLIST.md`.
- **Which MFA option to choose.** A derivation weighs no alternatives —
  `docs/superpowers/plans/2026-12-24-mfa.md`.
