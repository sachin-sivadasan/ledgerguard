# Disaster Recovery — rebuild after host loss

**Context:** 2026-09 the Hetzner box (account K0387809126) was cancelled for non-payment and
its data (Postgres `lg_pgdata`, Redis) was lost. This runbook rebuilds LedgerGuard on a new
host. It doubles as the standing DR procedure — **and the backup routine (§5) so this can
never cost data again.**

## 0. What's safe vs lost vs rebuildable

| Asset | Status | Source of truth |
|---|---|---|
| All code (backend, frontend, docs) | ✅ safe | GitHub |
| Firebase Auth users, Hosting, FCM | ✅ safe | Firebase (separate from the host) |
| Transactions / subscriptions / ledger / earnings | ♻️ **rebuildable** | re-sync from Shopify Partner API (deterministic rebuild — TAD §8) |
| `daily_metrics_snapshot` history | ❌ lost | point-in-time; not re-derivable — accepted loss |
| Partner-account Shopify tokens (encrypted) | ❌ lost | users **re-connect** their Partner account |
| Org/team/members, API keys, plan labels, notification prefs, device tokens | ❌ lost | re-provisioned (auto on login / manual) |

## 1. Provision a new host
- Ubuntu LTS VPS (Hetzner **new account**, or another provider). Install Docker + Compose plugin.
- Open only 80/443 publicly; keep Postgres/Redis/ES on the internal docker network (never public — see the logs-MCP loopback rule).
- **Set up auto-pay / a card on file** so a missed invoice can't terminate the box again.

## 2. Deploy from GitHub
```bash
git clone <repo> ledgerguard && cd ledgerguard
cp deploy/.env.example deploy/cohost/.env   # then fill every value (see below)
docker compose --env-file deploy/cohost/.env -f deploy/cohost/docker-compose.cohost.yml up -d --build
docker builder prune -f && docker image prune -f   # disk hygiene (ADR-049)
```
**`.env` values to set** (grep the compose for the full list): `DB_NAME/DB_USER/DB_PASSWORD`,
`REDIS_PASSWORD`, `ENCRYPTION_MASTER_KEY`, `INTERNAL_KEY`, `OPENAI_API_KEY/MODEL`,
`QUEUE_ENABLED/NUM_WORKERS/FULL_SYNC_WORKERS`, `RAZORPAY_*`, `SHOPIFY_*`, `ELASTIC_PASSWORD`.
- **`ENCRYPTION_MASTER_KEY`:** generate a **fresh** key — the old ciphertext (Shopify tokens)
  is gone anyway; users re-enter tokens, which get encrypted with the new key.
- **Migrations run automatically** on API startup (`cmd/server/main.go` → `migrator.Up()` when
  `MigrationsPath` is set), so the schema is created on first boot. Confirm in the logs.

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

**Verify:** `curl -sf https://api.ledgerspear.com/health` → ok; an app dashboard shows synced
MRR/subscriptions after the full sync completes.

## 5. Backups going forward (so this never recurs)

> **This section used to be a sketch, and that is why there was nothing to restore.**
> The runbook specified a nightly `pg_dump`; nothing implemented it (finding F9). It is
> now implemented in `scripts/backup/`. Written 2026-12-17, **not yet installed** — the
> host does not exist yet. Install it as part of §1, not afterwards.

| Script | What it does | Run as |
|---|---|---|
| `scripts/backup/pg-backup.sh` | One backup: dump → verify → copy off-box → prune → ping | cron, nightly |
| `scripts/backup/install-backup.sh` | Installs the above to `/usr/local/sbin` + `/etc/cron.d` | you, once, as root |
| `scripts/backup/restore-check.sh` | Restores the newest archive into a throwaway DB and checks it | you, quarterly |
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

Any failure pings `<heartbeat>/fail` immediately rather than waiting for the grace period.

### Install it

```bash
# on the box, in the repo, with .env already filled in
sudo bash scripts/backup/install-backup.sh
# then prove it works once by hand, before trusting cron
sudo BACKUP_ENV_FILE=$PWD/.env /usr/local/sbin/lg-pg-backup
```

### Restore

```bash
# non-destructive: restores into a throwaway database and drops it
sudo bash scripts/backup/restore-check.sh
# the real thing, into the live database
gunzip -c /var/backups/lg/lg-YYYY-MM-DD.sql.gz | \
  docker exec -i ledgerguard-db psql -U "$DB_USER" -d "$DB_NAME"
```

**Do the restore test quarterly.** Put it in a calendar, because nothing else will remind
you — a backup that has never been restored is a hypothesis.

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
