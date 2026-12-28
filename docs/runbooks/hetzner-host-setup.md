# Runbook: setting up the Hetzner host from scratch

**Who this is for:** an operator (possibly a future session with no memory of this one)
rebuilding the Hetzner host that runs LedgerGuard, starting from **nothing** — no running
stack, no data, a brand-new box (or a box that has never run LedgerGuard before). This is
not an incremental deploy and not the cutover of an already-running stack; those are
covered elsewhere and explicitly excluded below.

> ## ⛔ Before anything else — if the OLD box still exists, dump the database now
>
> This is the only step in this runbook that cannot be done later. Everything else waits;
> this does not. Once the old host is gone, the items under
> [NOT re-derivable](#not-re-derivable--needs-a-backup-or-has-to-be-re-created-by-hand)
> are gone with it — connected Partner API tokens, org/team membership, audit history,
> subscription event history.
>
> ```bash
> # on the OLD box, before retiring it
> cd /opt/ledgerguard
>
> # pg-backup.sh REFUSES to run with BACKUP_REMOTE unset (scripts/backup/pg-backup.sh:108)
> # — deliberately, because a backup that never leaves the box is how the September 2026
> # loss happened. .env.example ships it empty, so on an old box it may never have been
> # set. Check first, at a moment when you can still fix it:
> grep -E '^BACKUP_REMOTE=' .env
>
> # If it is set and reachable:
> ./scripts/backup/pg-backup.sh
>
> # If it is NOT set, do NOT just unset the guard and walk away. Either set BACKUP_REMOTE
> # to a real destination, or take the local dump explicitly and copy it off yourself:
> BACKUP_ALLOW_LOCAL_ONLY=1 ./scripts/backup/pg-backup.sh
> #   ... then scp the archive somewhere that is not this box, before retiring it.
>
> # Verify whatever you produced actually restores:
> ./scripts/backup/restore-check.sh
> ```
>
> A dump you have not restore-checked is not a backup. `restore-check.sh` restores it into
> a throwaway database and confirms the tables came back.
>
> **If the old box is already gone**, that is survivable but not free: read the data
> section before you promise anyone a timeline. A re-sync rebuilds the ledger and the
> snapshots by itself; it does not rebuild a Partner API token somebody typed in, and
> every issued API key has to be re-issued because the stored value is a hash.

**Two paths exist. Only one is ready to run.**

| Path | Status | Why |
|---|---|---|
| **A — co-hosted** (on the existing checkoutmate VPS) | **CHOSEN, ready** | Budget — see ADR-082 in `DECISIONS.md` |
| **B — dedicated box** | **NOT READY** | `docker-compose.prod.yml` has none of the multi-instance machinery (phases 2/3). See [Path B](#path-b--dedicated-box-not-ready) before touching it |

Do Path A unless someone has explicitly decided to fund and build Path B first — and if
so, read Path B's gap list before starting, because today it silently produces a
single-instance deployment that looks like the real thing.

---

## Path A — co-hosted (CHOSEN, for budget)

This path puts LedgerGuard on the existing checkoutmate Hetzner VPS, reusing
checkoutmate's nginx and certbot. The full command-by-command procedure already lives in
**[`deploy/cohost/README.md`](../../deploy/cohost/README.md)** — this section does not
duplicate it. It tells you the order to read that file in, the two things a *fresh* box
changes about it, and the verification that proves the three roles are actually working
(not just that `/health` answers).

### Two things a fresh box changes

**1. Skip "Cutover from the pre-rename stack" entirely.** It is the first section in
`deploy/cohost/README.md` after Prerequisites, and on a fresh box **it does not apply —
go straight to its own "Steps" section (§1 onward)**. That section exists only to rename
containers from a pre-existing LedgerGuard stack that used the old `postgres`/`redis`/`api`
service keys to the current `ledgerguard-db`/`ledgerguard-redis`/`ledgerguard-api` keys
(Finding 1, 2026-12-26). A fresh box has no prior LedgerGuard containers, so its `down
--remove-orphans` finds nothing to remove and its volume-safety reasoning (about
`cohost_lg_pgdata` surviving the rename) is reasoning about a rename that never happened
here. The README itself says this ("Skip it entirely on a fresh install... go straight to
§1") — it is called out again here because it is the first thing on the page and the
natural thing to do top-to-bottom is run it, find nothing, and wonder whether something is
already wrong.

**2. The nginx preflight takes the FIRST INSTALL branch.** `deploy/cohost/README.md` §4d
has a preflight script that decides between two branches before touching checkoutmate's
live nginx config: FIRST INSTALL (plain greps against the live file) or RE-APPEND (strip
LedgerGuard's own previously-appended block first, then grep). On a fresh box, nothing of
LedgerGuard's has ever been appended to checkoutmate's `nginx.conf`, so the preflight's
`begin_n=0, end_n=0` case is the one that fires, and the three collision greps run
**directly** against the real file — any hit there is a genuine checkoutmate collision,
not noise from LedgerGuard's own prior block. The RE-APPEND branch (the awkward one, with
the strip-then-grep dance and the post-strip line-count sanity check) never applies here;
you will only need it on a *later* update to `nginx-ledgerguard.conf` after this install.
Still **run the preflight script itself** rather than assuming FIRST INSTALL by
inspection — that is the point of Finding 2 in the README ("which branch to run is NOT
operator memory").

### Order of operations

0. **Account survival** — see [Account survival](#account-survival--the-failure-that-actually-happened).
   Billing notifications and off-provider backups are step zero, not an afterthought:
   the 2026-12 loss was an account suspension, not a server fault, and it took every
   on-box backup with it.

1. **Prerequisites** — before touching the box:
   - **Swap**: the box needs 2 GB added; see `deploy/cohost/README.md` §1 for the exact
     commands (fallocate + mkswap + fstab entry).
   - **DNS**: `api.ledgerspear.com` A record must point at the **new** box's IP (this is
     the thing most likely to be stale on a from-scratch rebuild — the old record pointed
     at whatever IP the previous box had). Verify with `dig +short api.ledgerspear.com`
     and compare against the new box's IP before issuing any certificate — a cert
     issuance or an nginx reload against the wrong DNS state wastes a Let's Encrypt
     attempt and doesn't tell you why it failed.
   - **`.env`**: copy from `deploy/.env.example` to the **repo root** (not
     `deploy/cohost/`) and fill every value — see `docs/DISASTER_RECOVERY.md` §2 for the
     full list including the five `BACKUP_*` values that appear in no compose file and so
     won't show up if you grep the compose file for "what do I need to set". Read §2a of
     that same doc before setting `ENCRYPTION_MASTER_KEY` — on a true from-scratch rebuild
     with nothing to restore, generate a **fresh** key; only reuse an old key if you are
     about to restore a backup dump (see [Data](#data--what-comes-back-and-what-does-not)
     below).
   - **`firebase-credentials.json`**: not in git, not in any database dump. Get it fresh
     from the Firebase console (project `ledgerguard-c7557` → Project settings → Service
     accounts → Generate new private key) and copy it to the repo root on the box. Without
     it the API boots in a degraded state with no authenticated routes registered — see
     `docs/DISASTER_RECOVERY.md` §2a for the exact symptom and the `/health` response that
     reveals it.

2. **Bring-up** — `deploy/cohost/README.md` §2 (clone + configure) and §3 (bring up
   `ledgerguard-db` + `ledgerguard-redis` + `migrate` + `ledgerguard-api` + `worker` +
   `scheduler`). Follow those sections verbatim; nothing about them changes on a fresh
   box.

3. **Collision check and backup — BEFORE you touch checkoutmate's config at all.**
   `deploy/cohost/README.md` §4d: run the preflight (on a fresh box it answers
   **FIRST INSTALL**), then the First-install branch's three collision greps (`resolver`,
   `$lg_api`, `server_name api.ledgerspear.com`) directly against
   `/opt/checkoutmate/deploy/nginx.conf`, then back up that file with the README's exact
   `cp ... .bak-$(date +%s)-$$` command. There is no undo otherwise.

   > **The README's section numbers are not its execution order, and that is the trap.**
   > §4d is printed *after* §4a–4c, but its own text says "run this first, every time,
   > **before 4a/4c**" (`deploy/cohost/README.md:275`) and the First-install branch ends
   > with "proceed with 4a–4c above" (`:367`). §4a and §4c each append a block to
   > checkoutmate's live config and reload it. Doing those before the greps means you have
   > already modified another product's production nginx twice by the time you check
   > whether your directives collide with theirs — which is the single risk ADR-082 names
   > as the accepted cost of co-hosting. **Corrected 2026-12-28:** an earlier version of
   > this very list had §4a–4c as step 3 and the preflight as step 4, i.e. it instructed
   > the mutation-before-check order the README exists to prevent.

4. **TLS certificate and the vhost** — now run `deploy/cohost/README.md` §4a–4c in order:
   append the `listen 80` ACME block → obtain the cert via checkoutmate's certbot
   container with `--entrypoint certbot` → append the `listen 443 ssl` block. Two-phase
   because the cert cannot be issued until the ACME webroot block is live, and the TLS
   block cannot be appended until the cert exists to reference.

5. **Post-install verification that each role is actually doing its job** — see below.
   `deploy/cohost/README.md` §5 only checks `/health`; that is necessary but not
   sufficient, per the task's own warning: a worker that boots and drains nothing still
   passes a health check, because `worker`/`scheduler` run the health-only mux
   (`backend/internal/interfaces/http/router/health_only.go`) which answers `/health`
   unconditionally regardless of whether anything behind it works.

### Verifying all three roles, not just `/health`

**`api`** — already covered by the README's §5 `curl -s
https://api.ledgerspear.com/health`, but also confirm auth is actually configured (the
degraded-but-200-ish failure mode from a missing `firebase-credentials.json`, per
`docs/DISASTER_RECOVERY.md` §2a):
```bash
curl -s https://api.ledgerspear.com/health | jq
# must show "status":"ok" AND an auth field that does NOT say "NOT configured"
```

**`worker`** — prove it is draining the Redis-backed sync queue, not merely healthy.
Trigger a real sync and watch the metrics move:
```bash
# trigger a full sync for a real app (needs a real appID and bearer token once a user
# exists — see "Re-provision" below if this is a true from-scratch rebuild with no apps
# yet synced)
curl -s -X POST "https://api.ledgerspear.com/api/v1/sync/enqueue/<appID>?type=full" \
  -H "Authorization: Bearer <token>"

# find the worker's compose-assigned container name (no container_name is pinned on
# worker — see deploy/cohost/docker-compose.cohost.yml's comment on why), then read its
# /metrics (gated by INTERNAL_KEY, same as api):
docker compose -f deploy/cohost/docker-compose.cohost.yml ps worker
# NOTE: $INTERNAL_KEY is expanded by YOUR shell, not the container's. Export it first
# (same value as .env's INTERNAL_KEY) or substitute it inline — unset, the header is sent
# empty and InternalKeyMiddleware answers 401
# (backend/internal/interfaces/http/middleware/auth.go:215), which looks like a broken
# worker rather than a missing variable.
export INTERNAL_KEY="$(grep -E '^INTERNAL_KEY=' .env | cut -d= -f2-)"
docker exec <worker-container-name> wget -qO- --header="X-Internal-Key: $INTERNAL_KEY" \
  http://localhost:8080/metrics | grep -E 'full_sync_duration_seconds|partner_api_rate_limit_wait_seconds_total'
```
`ledgerguard_full_sync_duration_seconds_count` for that app's label should increase
after the sync completes. If it stays at zero, the worker accepted the health probe but
never drained the job — check `docker compose -f deploy/cohost/docker-compose.cohost.yml
logs worker` for why (commonly: `QUEUE_RUNS_WORKERS` not set to `true`, or the
`requireBootableRoleConfig` boot guard refusing to start — see `backend/cmd/server/roles.go`).
See `docs/runbooks/scale-worker-and-api.md` for the fuller metrics-reading procedure this
reuses.

**`scheduler`** — prove the lease-holding scheduler process is actually running its
schedulers, not just holding `/health` open. Use the admin trigger endpoints
(`backend/cmd/server/admin_triggers.go`), which publish to a Redis queue the scheduler
role drains — this exercises the real wiring, not a direct function call:

> There is no standalone admin secret to go looking for. The `/admin` surface is gated by
> `AuthMW` **plus** `RequirePlatformAdmin`
> (`backend/internal/interfaces/http/middleware/platform_admin.go:20`), so the bearer
> token is an ordinary **Firebase ID token** belonging to a signed-in user whose email is
> listed in the `PLATFORM_ADMIN_EMAILS` env var. Sign in to the app as that user and take
> the token from the session. `INTERNAL_KEY` is a different thing and does not work here.
```bash
curl -s -X POST "https://api.ledgerspear.com/api/v1/admin/sync/daily-catchup?lookback_days=1" \
  -H "Authorization: Bearer <firebase-id-token-of-a-PLATFORM_ADMIN_EMAILS-user>"
# then tail the scheduler's logs for the trigger being picked up and run:
docker compose -f deploy/cohost/docker-compose.cohost.yml logs scheduler | grep -i "admin trigger ran"
```
If nothing in the scheduler's logs shows the trigger being consumed, check that exactly
one scheduler replica holds the Redis lease (`ADR-076` — one active scheduler per
deployment) and that `QUEUE_OWNS_SYNC=true` is set (the scheduler role refuses to boot at
all without it — `requireBootableRoleConfig` in `backend/cmd/server/roles.go`).

---

## Path B — dedicated box (NOT READY)

**Do not attempt a dedicated-box deployment today and expect multi-instance behavior.**
`docker-compose.prod.yml` (repo root) is the standalone target this would use, and it
predates phases 2 and 3 of the multi-instance programme. It was read in full while writing
this runbook, and it is missing, concretely:

- **No `worker` or `scheduler` services at all.** It defines only `postgres`, `redis`,
  `api`, `nginx`, `certbot`. There is nothing to drain the Redis-backed sync queue outside
  the `api` process and nothing to run the background schedulers under a lease — the
  entire role-split (`cmd/server/roles.go`) this programme built has no compose service to
  run it on.
- **No one-shot `migrate` job.** `deploy/cohost/docker-compose.cohost.yml` runs migrations
  to completion in a dedicated `migrate` service that every role service waits on before
  its first boot in a deploy; `docker-compose.prod.yml` has no such service, so there is no
  ordering between a fresh schema and the first role to need it beyond each process's own
  `migrator.Up()` call at boot.
- **No `ROLE` environment variable anywhere in the file.** Every service that builds from
  `backend/Dockerfile` needs `ROLE` set (`api`/`worker`/`scheduler`) for
  `cmd/server/roles.go` to know what to run; `docker-compose.prod.yml`'s `api` service sets
  no `ROLE`, which means it runs whatever the binary's default role resolves to — not a
  deliberate multi-role topology.
- **No connection-budget variables.** `docker-compose.cohost.yml` sets `DB_MAX_CONNS` /
  `DB_MIN_CONNS` per role (api=15, worker=10, scheduler=5) against Postgres's
  `max_connections` default of 100, with the arithmetic written out in a comment at the
  top of that file. `docker-compose.prod.yml`'s `api` service sets neither variable, so
  there is no derived budget to scale a second `api` or any `worker`/`scheduler` replica
  against — adding replicas on this file today would be flying blind on connection count.
- **`api` keeps `container_name: ledgerguard-api` pinned.** A pinned `container_name`
  collides the moment `docker compose --scale api=2` tries to start a second container
  under the same literal name — Compose refuses it. `docker-compose.cohost.yml` removed
  `container_name` from exactly the services that need to scale (`ledgerguard-api`,
  `worker`, `migrate`) while deliberately keeping it on the two singletons
  (`ledgerguard-db`, `ledgerguard-redis`) that the backup scripts address by fixed name —
  see the comment on `container_name` in `docker-compose.cohost.yml`. None of that
  surgery has been done on `docker-compose.prod.yml`.
- **Its own nginx and certbot, not checkoutmate's.** This is also the one piece of
  infrastructure Path A does not need at all: Path B runs its own `nginx`/`certbot`
  services (`docker-compose.prod.yml` defines both), so none of `deploy/cohost/README.md`
  §4's reuse-checkoutmate's-nginx choreography applies. But that cuts the other way too —
  the `resolver 127.0.0.11 valid=10s;` directive and the variable `proxy_pass` (`set
  $lg_api ledgerguard-api; proxy_pass http://$lg_api:8080$request_uri;`) that
  `deploy/cohost/nginx-ledgerguard.conf` added so a scaled `ledgerguard-api` gets
  load-balanced instead of nginx caching one container's IP forever
  (`deploy/cohost/README.md` §4d) have no equivalent in whatever config
  `docker-compose.prod.yml`'s own `nginx` service mounts
  (`./deploy/nginx.conf:/etc/nginx/conf.d/default.conf:ro` — not read as part of this
  runbook, but nothing in `docker-compose.prod.yml` itself suggests it was ever updated
  for multi-instance). That work — porting the resolver + variable `proxy_pass` pattern
  into this stack's own nginx config — has to happen before scaling `api` here would do
  anything but round-robin into one cached backend.

**What this means in practice:** anyone who runs `docker compose -f docker-compose.prod.yml
up -d` today gets a working single-instance LedgerGuard — `api` alone, talking to its own
Postgres/Redis, behind its own nginx — with none of the worker/scheduler split, none of the
connection budgeting, and no ability to scale `api` itself without first doing the
`container_name` and nginx-resolver work above. That is a regression relative to what Path
A already runs, not a parallel option with a different hosting story. **Before Path B is
usable, someone has to port this list's five items from `deploy/cohost/` into
`docker-compose.prod.yml` and its nginx config, test it, and update this runbook from "not
ready" to a real procedure.** Until then, this section is a gap list to hand to whoever
picks up that work, not a sequence to follow.

---

## Account survival — the failure that actually happened

The 2026-12 loss was not technical. **The Hetzner account was suspended for
non-payment**, and the servers and every backup on them went with it. No amount of
in-process fault tolerance covers that: retries, leases, crash recovery and graceful
degradation all protect against a process or a dependency failing, not against the
infrastructure ceasing to exist.

Two things would have prevented it, and neither is code. Do both while the box is new,
because both are the sort of task that never gets done later.

### 1. Billing cannot be allowed to lapse silently

- **Add a payment method that does not expire soon**, and check its expiry date now
  rather than assuming. A card expiring mid-year is the same failure with a delay on it.
- **Turn on Hetzner's own invoice and payment-failure email notifications** in the
  Cloud Console (Account → Billing / Notifications — ⚠ unverified against the current
  console layout; find the equivalent and note what it is actually called when you do).
  Send them somewhere that is read, not an address only used for signups.
- **Add a second recipient.** A single mailbox that goes unread for a fortnight is how
  a suspension notice gets missed. A shared or forwarded address survives one person
  being on holiday.
- **Put a calendar reminder on the renewal date** as the backstop that does not depend
  on an email arriving or being seen.

The point of four overlapping measures for one problem: each is individually weak —
an email can go to spam, a card can expire, a reminder can be dismissed — and the
failure mode is total.

### 2. Backups must live somewhere that is not Hetzner

`BACKUP_REMOTE` pointing at another Hetzner box, volume or Storage Box would **not have
survived this**: an account suspension takes everything under that account at once.
Point it at a different provider, or at local/offline storage you control.

Install the backups during setup, not after. See
[Where the backups are](#where-the-backups-are-and-whether-they-work-against-this-compose)
below for the scripts, and note `scripts/backup/install-backup.sh` reads `.env` from the
**repo root** and fails loudly if it is missing. `docs/DISASTER_RECOVERY.md` records a
**September 2026** loss caused by backups that were specified but never installed — so
this has now failed twice, for two different reasons. Treat "the backup script exists"
and "a backup exists off-provider, restored at least once" as unrelated claims.

## Data — what comes back and what does not

A fresh box starts with an **empty database**. Some of what was on the old box comes back
automatically from a re-sync; some of it is gone unless it was backed up, or has to be
re-created by hand. This is the part of a rebuild most likely to be treated as "just
re-sync and it's fine" — it is not entirely true, and getting it wrong is the difference
between a two-hour rebuild and a customer's configuration quietly not coming back.

The authoritative breakdown already exists in `docs/DISASTER_RECOVERY.md` §0 (a table of
four classes: safe / rebuildable / re-derived differently / lost) and is cross-referenced
by `CLAUDE.md` §8 (ledger rebuild strategy) and §9 (daily snapshots). This section
restates the two halves that matter for a from-scratch setup; `docs/DISASTER_RECOVERY.md`
§0 is the source of truth if the two disagree.

### Re-derived automatically by a re-sync — nothing to restore

- **Transactions, the ledger, subscriptions, earnings.** Every sync fetches the full
  history from the Shopify Partner API and rebuilds the ledger from scratch inside one DB
  transaction (`CLAUDE.md` §8, `ReplaceForApp` in `subscription_repository.go`) —
  deterministic and idempotent by design.
- **`daily_metrics_snapshot` history.** Replayed in full from `transactions` on every sync
  by `BackfillHistoricalSnapshots` (`CLAUDE.md` §9) — losing the table costs a re-sync and
  nothing else. One caveat carried over from `docs/DISASTER_RECOVERY.md` §0: the replay
  derives each day's risk from charge timing only, while live operation additionally
  corrects *today's* row from reconciled subscription status
  (`RefreshTodaySnapshot`). A freshly rebuilt history is internally consistent but not
  byte-identical to what was on screen before the loss — see `CLAUDE.md` §9's "one value
  is genuinely not re-derived" note.

### NOT re-derivable — needs a backup, or has to be re-created by hand

Read from `docs/DISASTER_RECOVERY.md` §0 (its row-by-row table is the authoritative list;
summarized here):

- **Partner API credentials** — `partner_accounts`' encrypted Shopify Partner API tokens.
  Not in any dump's decryptable form unless `ENCRYPTION_MASTER_KEY` is also the exact key
  the dump was encrypted under (§2a of that doc). Without a matching backup, every user
  must **re-connect their Partner account** by re-entering the token.
- **Users and org structure** — Firebase Auth users themselves are safe (Firebase is
  separate from the host), but org/team membership, plan tier labels, and notification
  preferences live in Postgres and are gone without a restore; they re-provision
  automatically on next login or have to be re-entered manually.
- **`api_keys`** — the key **value** is stored hashed, so even a successful restore from a
  dump does not recover the plaintext. Every API consumer must be **re-issued a new key**;
  their integrations break until they are.
- **Audit trails** — `audit_log`, `org_audit_log`, `api_audit_log`. Nothing re-derives an
  audit record; these are gone for the loss window unless restored from a dump.
- **`subscription_events`** — written only by Shopify webhooks, which are not replayable.
  The sync rebuilds subscription *state*; it never reconstructs the event history that
  produced it.
- **`daily_insight`** — AI-generated per day; regenerating costs model spend and produces
  different text, so a restored dump is the only way to get the same words back.
- **`sync_jobs`**, **`org_invitations`** (and any not-yet-joined `org_members` rows) —
  harmless-ish to lose but silent: pending invites vanish with no notification to the
  inviter, and the first post-restore sync has no "catching up from" history. Re-send
  invites by hand.

**This is the list that decides whether a backup is needed before going live again.** If
any customer-entered configuration — a connected Partner account, an issued API key, an
org's team membership — matters, a database dump taken before the old box is retired (or a
working nightly backup already running) is the difference between restoring it and asking
every affected user to redo it by hand.

### Where the backups are, and whether they work against this compose

- `scripts/backup/pg-backup.sh` — the nightly dump: `pg_dump` → verify (gzip integrity,
  minimum size, contains `CREATE TABLE`) → copy off-box → prune → heartbeat ping. Refuses
  to report success on a broken dump or a local-only copy (`BACKUP_ALLOW_LOCAL_ONLY=1`
  required to opt out of the off-box copy).
- `scripts/backup/install-backup.sh` — installs the above to cron. Reads `.env` from the
  **repo root** and fails loudly (`env file not found`) if it is missing there.
- `scripts/backup/restore-check.sh` — restores the newest archive into a throwaway
  database and checks every table came back, with row counts on the critical five
  (`partner_accounts`, `users`, `apps`, `subscriptions`, `transactions`). Run quarterly.
- **Container-name assumption**: both `pg-backup.sh` and `restore-check.sh` default
  `BACKUP_DB_CONTAINER` to the literal string `ledgerguard-db` (overridable via the
  env var of the same name) and reach Postgres with `docker exec`/`docker inspect` against
  that exact name. This matches `deploy/cohost/docker-compose.cohost.yml`, which
  deliberately keeps `container_name: ledgerguard-db` pinned for exactly this reason (see
  the comment on that line in the compose file) — **the scripts work against the current
  cohost compose unmodified.** They would NOT work unmodified against
  `docker-compose.prod.yml`'s `postgres` service without `BACKUP_DB_CONTAINER` pointed at
  its `container_name: ledgerguard-db` (which, note, is the same literal name there too —
  so actually compatible by coincidence, not because `docker-compose.prod.yml` was updated
  for these scripts; verify this if Path B is ever brought up to date, since that work
  might rename things).
- **Install it as part of setup, not after.** `docs/DISASTER_RECOVERY.md` §5 is explicit
  that the September 2026 loss happened because backups were specified but never
  installed. Run `install-backup.sh` during Path A's bring-up, before calling the box
  "done" — see that section for the exact commands and the quarterly restore-test
  discipline.

---

## Unverified — check these on the actual box before trusting this runbook

- **checkoutmate's real `nginx.conf`** (`/opt/checkoutmate/deploy/nginx.conf`) — exists
  only on the box, not in this repo. The FIRST INSTALL collision greps in
  `deploy/cohost/README.md` §4d are the check; nothing here can confirm in advance that
  checkoutmate's config has no `resolver`, `$lg_api`, or
  `server_name api.ledgerspear.com` collision.
- **The new box's actual IP** and whether DNS has been updated to it — both are
  by-definition unknown until the box exists; see Prerequisites above.
- **Whether checkoutmate's certbot container name is still `certbot`** and its compose
  file is still at `/opt/checkoutmate/docker-compose.prod.yml` — `deploy/cohost/README.md`
  §4b assumes both; if checkoutmate's own deployment has changed shape since that README
  was written, the `--entrypoint certbot` override command needs the new path/name.
- **Live disk/memory headroom on the shared box** for LedgerGuard's memory caps (api
  768m / worker 512m / scheduler 384m / pg 512m / redis 256m) on top of whatever
  checkoutmate is already using — not something this repo can see.
- **Whether `docker-compose.prod.yml`'s own `nginx.conf`** (mounted at
  `./deploy/nginx.conf`) already has any multi-instance-aware changes — not read as part of
  this runbook (see Path B above); confirm before assuming the gap list is exhaustive.
