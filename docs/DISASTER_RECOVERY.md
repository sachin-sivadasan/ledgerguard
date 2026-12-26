# Disaster Recovery — rebuild after host loss

**Context:** 2026-09 the Hetzner box (account K0387809126) was cancelled for non-payment and
its data (Postgres `lg_pgdata`, Redis) was lost. This runbook rebuilds LedgerGuard on a new
host. It doubles as the standing DR procedure — **and the backup routine (§5) so this can
never cost data again.**

## 0. What's safe vs lost vs rebuildable

Four classes, not three. The fourth — **re-derived differently** — is the one that
bit this table before (F92): data that comes back after a re-sync, but not with the
values it had.

| Asset | Status | Source of truth |
|---|---|---|
| All code (backend, frontend, docs) | ✅ safe | GitHub |
| Firebase Auth users, Hosting, FCM | ✅ safe | Firebase (separate from the host) |
| Transactions / subscriptions / ledger / earnings | ♻️ **rebuildable** | re-sync from Shopify Partner API (deterministic rebuild — TAD §8) |
| `daily_metrics_snapshot` history | ♻️ **rebuildable** | replayed in full from `transactions` by `BackfillHistoricalSnapshots` on every sync — see the caveat below |
| Partner-account Shopify tokens (encrypted) | ❌ lost | users **re-connect** their Partner account |
| Org/team/members, plan labels, notification prefs, device tokens | ❌ lost | re-provisioned (auto on login / manual) |
| `audit_log`, `org_audit_log`, `api_audit_log` | ❌ **lost, unrecoverable** | nothing re-derives an audit record. If anyone must be able to answer "who changed what, when" across the loss window, these are the tables that make it unanswerable |
| `subscription_events` | ❌ **lost, unrecoverable** | written by Shopify **webhooks**, which are not replayable. The sync rebuilds subscription *state*, never its event history |
| `daily_insight` | ❌ lost | AI-generated per day; regenerating costs model spend and yields different text |
| `sync_jobs` | ❌ lost | the record of what ran and when. Harmless to lose, but it means the first post-restore sync has no history to be "catching up" from |
| `org_invitations` + the invited (not-yet-joined) rows of `org_members` | ❌ lost | pending invites vanish silently; **re-send them**, nobody is notified that they disappeared |
| `api_keys` — the key VALUE | ❌ **lost, unrecoverable** | stored hashed. Even from a backup you cannot recover the plaintext: every API consumer must be **re-issued a key**, and their integrations break until they are |

> **The snapshot caveat.** The series is rebuildable, and
> `TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays` pins that. But the
> rebuild derives each day's risk from **charge recency only**, while live operation
> overwrites *today's* row with the status-reconciled value (`RefreshTodaySnapshot`,
> Wave 3). A restored series is therefore internally consistent and slightly different
> from what was on screen: stores that Shopify reported FROZEN or CANCELLED appear in
> history only once they are also late on a charge. This is the fourth class, and it is
> not a defect introduced by the restore — the nightly backfill already does it (ADR-062).

> **Corrected 2026-12-24 (F92).** This table used to call the snapshot history
> "❌ lost — point-in-time; not re-derivable — accepted loss", and listed none of the
> rows below it. It was wrong in both directions: it mourned a table that rebuilds
> itself, and said nothing about the audit logs, the webhook-written event history, or
> the API keys — which are the things that actually do not come back.

## 1. Provision a new host
- Ubuntu LTS VPS (Hetzner **new account**, or another provider). Install Docker + Compose plugin.
- Open only 80/443 publicly; keep Postgres/Redis/ES on the internal docker network (never public — see the logs-MCP loopback rule).
- **Set up auto-pay / a card on file** so a missed invoice can't terminate the box again.

## 2. Deploy from GitHub

> **Read §2a before filling `.env`.** Two values in it can cause silent, permanent damage,
> and both were previously mis-specified here (F87, F88).

```bash
git clone <repo> ledgerguard && cd ledgerguard
cp deploy/.env.example .env   # REPO ROOT — then fill every value (see below)
docker compose --env-file $PWD/.env -f deploy/cohost/docker-compose.cohost.yml up -d --build
docker builder prune -f && docker image prune -f   # disk hygiene (ADR-049)
```

> `.env` lives at the **repo root**, not `deploy/cohost/`. `--env-file` is required because
> Compose otherwise looks beside the `-f` file. `scripts/backup/install-backup.sh` reads
> `$REPO_DIR/.env` and exits `env file not found` otherwise, and `deploy/cohost/README.md`
> agrees. *This runbook said `deploy/cohost/.env` and contradicted both (F90).*

**`.env` values to set:** `DB_NAME/DB_USER/DB_PASSWORD`, `REDIS_PASSWORD`,
`ENCRYPTION_MASTER_KEY`, `INTERNAL_KEY`, `OPENAI_API_KEY/MODEL`,
`QUEUE_ENABLED/NUM_WORKERS/FULL_SYNC_WORKERS`, `RAZORPAY_*`, `SHOPIFY_*`.

Plus the five **`BACKUP_*`** values used by §5 — `BACKUP_DIR`, `BACKUP_REMOTE`,
`BACKUP_MIN_BYTES`, `BACKUP_RETENTION_DAYS`, `BACKUP_HEARTBEAT_URL`. They are read by the scripts,
appear in **no compose file**, and so "grep the compose for the full list" surfaces none of
them. **`BACKUP_REMOTE` is required** — `pg-backup.sh` refuses to run without it (see §5). Set
`BACKUP_ALLOW_LOCAL_ONLY=1` only if you genuinely want a backup that dies with the box.

- **Migrations run automatically** on API startup (`cmd/server/main.go` → `migrator.Up()` when
  `MigrationsPath` is set), so the schema is created on first boot. Confirm in the logs.

### 2a. The two values that can cause permanent, silent damage

**`ENCRYPTION_MASTER_KEY` — the branch depends on whether you are restoring.**

| Situation | What to do |
|---|---|
| **Fresh/empty database** (total loss, nothing to restore) | Generate a **fresh** key. The old ciphertext is gone; users re-enter tokens and they are encrypted with the new one. |
| **Restoring a dump from §5** | **Reuse the key the dump was encrypted with.** Nothing else will do. |

Generating a fresh key on top of a restored dump leaves every
`partner_accounts.encrypted_access_token` row **in place and permanently unreadable**. GCM
authenticates, so a wrong key is indistinguishable from corruption; there is no rotation or
re-encryption path, and the only recovery is every user re-pasting their Partner API token. The
symptom is that **every sync fails**, which points nowhere near the key — the decrypt error now
says so explicitly.

*This runbook previously said "generate a fresh key" unconditionally. That was written for total
loss and never revisited when §5 added backups (F87). `deploy/.env.example` always had it
right: "Only generate a new one for a fresh DB with no encrypted data."*

**`firebase-credentials.json` — not in any dump, and not in git.**

```bash
# bind-mounted by docker-compose.cohost.yml; the container will not have it otherwise
ls -l firebase-credentials.json   # repo root, gitignored
```

Get it from the Firebase console (project `ledgerguard-c7557`) → Project settings → Service
accounts → Generate new private key. It is **gitignored and in no database dump**, so a rebuild
from GitHub + a restore will not produce it.

Without it `NewFirebaseAuthService` fails, the API **continues to boot**, the auth middleware
stays nil, and **none of the authenticated route groups are registered**. Until 2026-12-23 that
was silent: `/health` answered `200 ok`, unregistered paths answered a bare `404 page not
found`, which the client renders as "Connect Your First App", and the Revenue API kept serving
because its key middleware has no Firebase dependency. So the host looked like a new account
(F88). It now fails loudly:

```bash
curl -s https://api.ledgerspear.com/health | jq
# {"status":"degraded","auth":"NOT configured — every authenticated route is absent ..."}  → 503
curl -s https://api.ledgerspear.com/api/v1/apps
# {"error":"authentication is not configured on this host ..."}                            → 503
```

## 3. DNS + TLS
- Point **`api.ledgerspear.com`** A record at the new host IP.
- Reverse proxy / TLS: reuse `deploy/cohost/nginx-ledgerguard.conf` (or `deploy/Caddyfile`) and
  re-issue the certificate (Let's Encrypt) for `api.ledgerspear.com`.
- Frontend (`app.ledgerspear.com`, Firebase Hosting) needs **no change** — once DNS resolves
  and the cert is live, the existing web/APK builds hit the new backend.

## 4. Re-provision + rebuild data
1. A user signs in (Firebase Auth works) → a default org is auto-provisioned on first login
   (`middleware/auth.go`).
2. The user **re-connects their Shopify Partner account** (re-enter the Partner API token via the
   integration screen) — this recreates the partner account + encrypted token.
3. Selecting an app **auto-triggers a full sync** (`handler/app.go` → `TriggerSync`), or trigger
   manually: `POST /api/v1/sync/enqueue/{appID}?type=full`. The sync pipeline **rebuilds
   transactions → ledger → subscriptions → risk → forward snapshots** from Shopify (idempotent,
   deterministic). Historical snapshots start accumulating again from now.
4. Re-create any API keys, plan labels, and notification preferences (small, manual).

**Verify:**
```bash
curl -s https://api.ledgerspear.com/health | jq
# status must be "ok" AND auth must be "configured".
# "degraded" with an auth message = firebase-credentials.json is missing (§2a).
curl -s -o /dev/null -w '%{http_code}\n' https://api.ledgerspear.com/api/v1/apps
# 401 = healthy (auth is on, you just have no token). 503 = no auth configured.
# 404 = you are on a build from before 2026-12-23; see §2a.
```
Then an app dashboard shows synced MRR/subscriptions after the full sync completes.

## 5. Backups going forward (so this never recurs)

> **This section used to be a sketch, and that is why there was nothing to restore.**
> The runbook specified a nightly `pg_dump`; nothing implemented it (finding F9). It is
> now implemented in `scripts/backup/`. Written 2026-12-17, **not yet installed** — the
> host does not exist yet. Install it as part of §1, not afterwards.

| Script | What it does | Run as |
|---|---|---|
| `scripts/backup/pg-backup.sh` | One backup: dump → verify → copy off-box → prune → ping | cron, nightly |
| `scripts/backup/install-backup.sh` | Installs the above to `/usr/local/sbin` + `/etc/cron.d` | you, once, as root |
| `scripts/backup/restore-check.sh` | Restores the newest archive into a throwaway DB and checks **every** table survived | you, quarterly |
| `scripts/backup/test-pg-backup.sh`, `test-restore-check.sh` | Tests, with docker stubbed — no DB needed | anyone, anytime |

### What the backup script refuses to do

The point is not the dump. **The point is that a backup nobody checks is not a backup**,
and a script that reports success on a broken dump is worse than no script, because it
also silences the monitor. So `pg-backup.sh` will not report success unless:

1. `pg_dump` itself exited 0 — checked via `PIPESTATUS`, because a dump that dies
   mid-stream still produces a perfectly valid gzip of a truncated file;
2. the archive passes `gzip -t`;
3. it is at least `BACKUP_MIN_BYTES`;
4. it actually contains `CREATE TABLE` — a dump with no schema restores clean and empty;
5. it reached `BACKUP_REMOTE`. **A local-only backup is the September failure**, so the
   heartbeat is not pinged if the off-box copy fails.

**And it refuses to start at all if `BACKUP_REMOTE` is unset.** Gate 5 used to live inside
`if [[ -n "$REMOTE" ]]`, so an *unset* remote skipped the copy, skipped the gate, and still
pinged the success heartbeat — with the archive on the box and nowhere else. That was the
shipped default, since `BACKUP_REMOTE` is empty in `.env.example`, and no test covered it
because the harness hardcoded a remote (F89). Local-only now requires saying so:
`BACKUP_ALLOW_LOCAL_ONLY=1`.

Any failure pings `<heartbeat>/fail` immediately rather than waiting for the grace period.

### Install it

```bash
# on the box, in the repo, with .env already filled in
sudo bash scripts/backup/install-backup.sh
# then prove it works once by hand, before trusting cron
sudo BACKUP_ENV_FILE=$PWD/.env /usr/local/sbin/lg-pg-backup
```

### Restore

> **Before restoring: `ENCRYPTION_MASTER_KEY` must be the key this dump was taken under.**
> Restoring with a different key leaves every encrypted Shopify token in place and permanently
> unreadable — see §2a. Check it *first*; there is no way back afterwards.

```bash
# non-destructive: restores into a throwaway database and drops it
sudo bash scripts/backup/restore-check.sh
# the real thing, into the live database
gunzip -c /var/backups/lg/lg-YYYY-MM-DD.sql.gz | \
  docker exec -i ledgerguard-db psql -U "$DB_USER" -d "$DB_NAME"
```

After restoring, confirm the key actually matches before telling anyone it worked — a
successful restore and an unreadable-token restore look identical until the first sync:

```bash
curl -s -X POST https://api.ledgerspear.com/api/v1/sync/enqueue/<appID>?type=full \
  -H "Authorization: Bearer <token>"
docker compose -f deploy/cohost/docker-compose.cohost.yml logs ledgerguard-api 2>&1 | grep -i "ENCRYPTION_MASTER_KEY"
# any hit here means the key is wrong and every token must be re-entered
```

**Do the restore test quarterly.** Put it in a calendar, because nothing else will remind
you — a backup that has never been restored is a hypothesis.

**What the restore test checks** (corrected 2026-12-23, F93 — it used to check five tables,
and `partner_accounts` was not one of them):

1. every table the **live** database has exists in the restore — the expected set is read from
   `pg_tables` rather than hardcoded, so a new migration is covered the day it ships;
2. the critical five — `partner_accounts`, `users`, `apps`, `subscriptions`, `transactions` —
   report row counts, because a table existing is not the same as it holding data;
3. `partner_accounts` specifically is non-empty whenever the live database has rows in it.
   Losing that one table means every developer re-connects their Shopify Partner account —
   the same outcome as restoring under the wrong `ENCRYPTION_MASTER_KEY` (§2a).

### Also, separately from any script

- **Billing auto-pay on a monitored email**, plus a low-balance/invoice alert. The
  September loss was a payment lapse, not a technical failure; no backup strategy
  addresses that. This is the highest-value item on the page.
- Logs are excluded from the dump (`--exclude-table-data=logs`) — schema kept, rows
  dropped. See ADR-052; restoring logs is not worth the dump size.

## 5a. Uptime monitoring

Two separate things, and both are needed:

| | Watches | Alerts when |
|---|---|---|
| **Uptime check** | `https://api.ledgerspear.com/health` | the API stops answering |
| **Backup heartbeat** | `BACKUP_HEARTBEAT_URL` | a night passes with no backup |

**It has to run off the box.** Nothing on the Hetzner VPS can tell you the Hetzner VPS is
gone — that is the whole lesson of September, when the box disappeared and no one noticed
for weeks. A free tier on any external monitor (Uptime Robot, Better Stack, healthchecks.io)
is sufficient; the choice matters far less than it existing.

Setup, once, in whichever you pick:

1. **HTTP monitor** → `GET https://api.ledgerspear.com/health`, expect HTTP 200 containing
   `"status":"ok"`, check every 5 minutes, alert after 2 consecutive failures.
2. **Heartbeat/cron monitor** → period 1 day, grace 2 hours. Copy its ping URL into
   `BACKUP_HEARTBEAT_URL` in `.env`.
3. **Send alerts to an address you actually read**, and not one hosted on this box.
4. Verify both fire: stop the API container briefly, and run
   `curl -fsS "$BACKUP_HEARTBEAT_URL/fail"` by hand. An alert you have never seen arrive
   is not an alert.

## 6. Accepted losses (document, don't chase)
- Historical `daily_metrics_snapshot` rows before the incident (trend/audit history).
- Org/team structure, API keys, prefs created before the incident (re-provisioned in §4).
Everything financial re-derives from Shopify; only the above are genuinely gone.
