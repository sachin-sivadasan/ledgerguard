# Co-Host Deployment — LedgerGuard alongside checkoutmate

Run LedgerGuard on the **existing checkoutmate Hetzner VPS** (`46.224.203.174`) as a POC,
without disrupting checkoutmate production. Graduate to a dedicated box later using the
standalone `docker-compose.prod.yml` (nothing here creates lock-in — though see the caveat
below, as of 2026-12-28 that file is not ready for the multi-instance roles this one runs).

**Setting up a brand-new box with no running stack at all?** Start at
[`docs/runbooks/hetzner-host-setup.md`](../../docs/runbooks/hetzner-host-setup.md) instead
of this file directly — it says which sections of this README to skip on a fresh box (the
"Cutover" section below does not apply) and adds the post-install verification that proves
each of the three roles (api/worker/scheduler) is actually doing its job, not just
answering `/health`. It reuses this README's commands by reference rather than duplicating
them.

**Isolation guarantees:** own containers (`ledgerguard-*`), own volumes (`lg_*`), own
internal network (`lg-internal`). Teardown removes only LedgerGuard. The *only* change to
checkoutmate is appending a vhost to its nginx config + one cert — both additive/reversible.

---

## Prerequisites
- DNS: `A  api.ledgerspear.com → 46.224.203.174`  (verify: `dig +short api.ledgerspear.com`)
- Local `firebase-credentials.json` to copy to the box
- A filled `.env` (see `deploy/.env.example`)

---

## Cutover from the pre-rename stack (ONE-TIME — NOT YET PERFORMED)

**Read this before running §3 on a box that already has a running LedgerGuard stack from
before the service-key rename (Finding 1, 2026-12-26: `postgres`/`redis`/`api` →
`ledgerguard-db`/`ledgerguard-redis`/`ledgerguard-api`).** This section has not been run
against the real box — it is written ahead of that cutover, not a record of it. Skip it
entirely on a fresh install with no prior LedgerGuard containers; go straight to §1.

**Why the plain redeploy in §3 fails on the first command, mid-deploy, with no
instructions.** Compose matches "existing container for this service" by the
`com.docker.compose.service` label, not by `container_name`. `main`'s compose put
`container_name: ledgerguard-db` on the service key `postgres`; this branch puts the
*same* `container_name` on the service key `ledgerguard-db`. Compose looks for a container
labelled `com.docker.compose.service=ledgerguard-db`, finds none (the running container is
labelled `postgres`), and tries to **create** a new container literally named
`ledgerguard-db` — which the Docker daemon refuses because a container by that name already
exists (the old `postgres`-keyed one). Nothing starts. The same shape applies to
`redis`→`ledgerguard-redis` and `api`→`ledgerguard-api`.

**What the conflict looks like**, so you recognise it if you hit it without having read
this section first:
```
Error response from daemon: Conflict. The container name "/ledgerguard-db" is already in
use by container "<id>". You have to remove (or rename) that container to be able to reuse
that name.
```

**Do NOT reach for `down && up` as the fix without `--remove-orphans`.** `docker compose
down` removes only services declared **in the compose file you pass it** — the file on
disk *now* says `ledgerguard-db`/`ledgerguard-redis`/`ledgerguard-api`/`migrate`/`worker`/
`scheduler`, so a plain `down` on the renamed file has nothing to match the still-running
`postgres`/`redis`/`api` containers against and leaves them running as orphans. A stale
orphaned `api` container keeps its network alias `ledgerguard-api` on
`checkoutmate_default` (set by the pre-rename compose file, which also pinned that alias),
so nginx's per-request DNS resolution (§4d) would round-robin between the new `api`
container and the stale one still running old code against the old schema — silently,
since both answer `/health`.

**The correct sequence:**
```bash
cd /opt/ledgerguard
docker volume ls | grep lg_                                    # before: note what exists
docker compose --env-file /opt/ledgerguard/.env \
  -f deploy/cohost/docker-compose.cohost.yml down --remove-orphans   # explicitly WITHOUT -v
docker ps -a --filter "name=ledgerguard-" --format '{{.Names}}'      # expect: empty
docker volume ls | grep lg_                                    # after: unchanged from above
docker compose --env-file /opt/ledgerguard/.env \
  -f deploy/cohost/docker-compose.cohost.yml up -d --build
docker builder prune -f && docker image prune -f
```
This `up -d --build` is itself a `--build`, same as the plain redeploy in "Redeploy
(update to latest)" below, so it leaves the same orphaned build cache and dangling images
behind — the two prunes above are that section's disk hygiene, repeated here because this
section is written to be run on its own, not only after reading further down. **Never**
`docker system prune -af` on this box — `-a` deletes images not tied to a *running*
container, which can wipe a stopped **checkoutmate** service's base image; this is a
shared box and that prohibition applies regardless of which section you got the prune
command from.

`--remove-orphans` is what removes the pre-rename `postgres`/`redis`/`api` containers (no
longer declared in the current file) along with whatever the current file's own services
leave behind. **Explicitly without `-v`** — see below for why `-v` is the one flag that
would destroy data here.

**The data survives the rename. Three facts make that true, each verified against the
files in this repo before writing this paragraph, not assumed:**
1. **The volume keys are unchanged.** `docker-compose.cohost.yml`'s `volumes:` block still
   declares `lg_pgdata:` and `lg_redisdata:` — identical to `main`'s compose file — and
   `ledgerguard-db`/`ledgerguard-redis`'s own `volumes:` entries still mount
   `lg_pgdata:/var/lib/postgresql/data` and the redis equivalent. Only the *service key*
   (`postgres` → `ledgerguard-db`) changed; the volume name a service mounts is independent
   of the service's own key.
2. **The compose project name is still derived from the `cohost` directory.** Nothing in
   this repo passes `-p`/`--project-name` or sets `COMPOSE_PROJECT_NAME` in the deploy
   commands shown in this file. Compose's default project name is the basename of the
   directory containing the compose file you pass to `-f` — here, `deploy/cohost/`, i.e.
   `cohost` — regardless of where `--env-file` points. That project name has not changed
   across the rename (the compose file is still at the same path), so Compose still prefixes
   volumes the same way it always did.
3. **No top-level `name:` key was added.** `docker-compose.cohost.yml` has no top-level
   `name:` field (checked: the file's only top-level keys are `services:`, `networks:`, and
   `volumes:`). A top-level `name:` would override the directory-derived project name
   above and change the volume prefix; its absence is what makes fact 2 actually hold.

Put together: the real volume on disk is `cohost_lg_pgdata` (project `cohost` + volume key
`lg_pgdata`) both before and after this rename, because none of the three things that could
have changed it — the volume key, the project name, or an explicit override — did. **This is
exactly why `-v` must not be added to the `down` above**: `-v` drops every volume declared
in the compose file, including `lg_pgdata`/`lg_redisdata`, and there is no renamed-service
reason to need it — the data the renamed services need is the same `cohost_lg_pgdata` they
already have.

**Caveat — this reasoning assumes `COMPOSE_PROJECT_NAME` is not set in the operator's
shell.** If it is, the project name (and therefore the volume prefix) is that value
instead of `cohost`, independent of which directory the compose file lives in, and fact 2
above does not hold as written. Check before running any of the above:
```bash
echo "COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-<unset>}"
```
If it prints anything other than `<unset>`, stop and work out what project name is actually
in play (e.g. `docker compose -f deploy/cohost/docker-compose.cohost.yml config
--format json | jq -r .name` once the file parses) before trusting that the volumes line up
the way this section describes.

**This is one-time.** Once the stack has been cut over to the renamed services, this
section does not apply again — the normal redeploy in §3 and "Redeploy (update to latest)"
below are what to use from then on.

---

## Steps (run on the box unless noted)

### 1. Safety net — add 2 GB swap (box currently has none)
```bash
fallocate -l 2G /swapfile && chmod 600 /swapfile && mkswap /swapfile && swapon /swapfile
echo '/swapfile none swap sw 0 0' >> /etc/fstab
free -m   # confirm Swap: 2048
```

### 2. Clone LedgerGuard + configure
```bash
git clone https://github.com/sachin-sivadasan/ledgerguard.git /opt/ledgerguard
cd /opt/ledgerguard
cp deploy/.env.example .env && nano .env          # fill all secrets
# from local:  scp firebase-credentials.json checkoutmate-prod:/opt/ledgerguard/
```

### 3. Bring up LedgerGuard services (ledgerguard-db + ledgerguard-redis + migrate + api + worker + scheduler)
```bash
cd /opt/ledgerguard
# --env-file is REQUIRED: with -f pointing at deploy/cohost/, Compose looks for
# .env in that dir, not the repo root, so point it at the root .env explicitly.
docker compose --env-file /opt/ledgerguard/.env -f deploy/cohost/docker-compose.cohost.yml up -d --build
# `migrate` runs migrations to completion and exits; every role service
# (api/worker/scheduler) waits on it (depends_on: condition:
# service_completed_successfully) before its first boot in THIS `up -d`.
#
# Corrected 2026-12-26 (I2): this used to say role services wait on
# `migrate` "instead of racing Up() at its own boot" — false. Every role
# still calls migrator.Up() itself on every normal boot; the wait above
# only orders this one-shot job's completion before that first boot within
# a single deploy. A replica added later with `docker compose --scale
# ledgerguard-api=2` calls Up() on its own boot with nothing ordering it
# against anything else. Against an already-current schema that call is a
# fast no-op; against one mid-migration it blocks on Postgres's
# pg_advisory_lock, and now logs that it is waiting before it does (see
# cmd/server/main.go, I2) instead of just looking hung.
# confirm from inside the shared network:
docker exec checkoutmate-nginx-1 wget -qO- http://ledgerguard-api:8080/health
# expect {"status":"ok","database":"connected"}
```
Service keys (also the DNS names other containers resolve, independently of
`container_name`): `ledgerguard-db`, `ledgerguard-redis`, `migrate`, `ledgerguard-api`,
`worker`, `scheduler`. `ledgerguard-db`/`ledgerguard-redis`/`ledgerguard-api` are intentionally
*not* the short `postgres`/`redis`/`api` — the shared `checkoutmate_default` network already
has services by those short names, and plain service-name DNS would have routed LedgerGuard
at checkoutmate's own datastores (see the connection-budget comment at the top of the compose
file for related arithmetic). `worker` drains the Redis-backed sync queue; `scheduler` runs
the background schedulers with exactly one instance active via a Redis lease — neither needs
a unique name since nothing outside this compose project addresses them by hostname.

**`container_name` is pinned on `ledgerguard-db`/`ledgerguard-redis` only**, restored after
the rename above (Finding 1, 2026-12-26) because `scripts/backup/pg-backup.sh` and
`scripts/backup/restore-check.sh` resolve the Postgres container by that exact literal name
(`BACKUP_DB_CONTAINER` default `ledgerguard-db`), not by the compose-project-derived name
(`cohost-ledgerguard-db-1`) a service gets once `container_name` is absent — and these two
never scale, so pinning them costs nothing. `migrate`/`ledgerguard-api`/`worker`/`scheduler`
still have none, because they do (or, for `migrate`, legitimately could) run as multiple
instances, and a fixed name blocks `docker compose --scale <service>=N`. One consequence:
**`docker logs ledgerguard-api` and `docker exec ledgerguard-api ...` no longer resolve by
that bare name** — use `docker compose -f deploy/cohost/docker-compose.cohost.yml logs
ledgerguard-api` / `... exec ledgerguard-api sh` instead. `docker exec -i ledgerguard-db ...`
and `docker logs ledgerguard-db` still work as written, because `ledgerguard-db` keeps its
pinned name.

### 4. Issue the TLS cert (webroot via checkoutmate's nginx) — two-phase
**4a.** Append ONLY the `listen 80` (ACME) block from `nginx-ledgerguard.conf` to
`/opt/checkoutmate/deploy/nginx.conf`, then reload:
```bash
docker exec checkoutmate-nginx-1 nginx -t && docker exec checkoutmate-nginx-1 nginx -s reload
```
**4b.** Obtain the certificate:
```bash
# --entrypoint certbot is REQUIRED: checkoutmate's certbot service has a custom
# auto-renew-loop entrypoint, so without this override the certonly args are
# ignored and it just runs `certbot renew`.
docker compose -f /opt/checkoutmate/docker-compose.prod.yml run --rm --entrypoint certbot certbot \
  certonly --webroot -w /var/www/certbot -d api.ledgerspear.com \
  --email sachinkarunagappally@gmail.com --agree-tos --non-interactive
```
**4c.** Append the `listen 443 ssl` block from `nginx-ledgerguard.conf`, then reload:
```bash
docker exec checkoutmate-nginx-1 nginx -t && docker exec checkoutmate-nginx-1 nginx -s reload
```

**4d. (multi-instance / Task 12) A reload is required any time `nginx-ledgerguard.conf`
changes, not just on first install.** As of 2026-12-26 the `location /` block inside the
`listen 443 ssl` server resolves `ledgerguard-api` through a `resolver 127.0.0.11
valid=10s;` directive and a variable `proxy_pass` (`set $lg_api ledgerguard-api; proxy_pass
http://$lg_api:8080$request_uri;`) instead of a bare `http://ledgerguard-api:8080;`
literal — a bare literal is resolved once at config load and cached forever, so scaling
`ledgerguard-api` to more than one container with `docker compose --scale` would otherwise
never be load-balanced: nginx would keep sending every request to whichever single IP it
resolved first, dangling if that container is later replaced.

**This change has NOT been checked against checkoutmate's real nginx config** for a
collision — a duplicate `resolver` directive, a `$lg_api` variable-name clash, or a
conflicting `server_name api.ledgerspear.com`. That file (`/opt/checkoutmate/deploy/nginx.conf`)
exists only on the box, not in this repo, so the check could not be done here and was not
done.

**The pre-check below is NOT the same procedure on first install vs. a later re-append,
and treating it as one procedure is a bug (Finding 1, 2026-12-26).** After the first
append, the real file permanently contains LedgerGuard's own `resolver`, `$lg_api`, and
`server_name api.ledgerspear.com` lines — indistinguishable from a genuine checkoutmate
collision to a plain grep. From the second run on, the three greps below would hit on
every run regardless of whether a real collision exists, training whoever runs this to
treat "any output" as normal noise instead of a stop signal. To keep the check meaningful
on every run, `nginx-ledgerguard.conf`'s re-appendable block (the `listen 443 ssl` server,
which is also the only part §4d ever re-applies) is bracketed with `# BEGIN ledgerguard`
/ `# END ledgerguard` markers — see the comment at the top of that block in
`nginx-ledgerguard.conf`. `backend/internal/infrastructure/config/deploy_guard_test.go`'s
`TestNginxConfHasPairedLedgerguardMarkers` guards that these markers stay present and
correctly paired (exactly one BEGIN, exactly one END, BEGIN before END) in the committed
file, since a missing or unpaired marker makes the strip step below either a no-op or a
deletion of the wrong range.

**Which branch to run is NOT operator memory — run the preflight below first, every
time (Finding 2, 2026-12-26).** First-install vs. re-append used to be a judgment call
("has it already been appended?"); getting that call wrong either restores the
always-hits-on-nothing cry-wolf behaviour the marker scheme above exists to prevent
(running first-install's plain greps after the block was already appended), or is a
harmless no-op (running re-append before first install, where there is nothing to
strip). Worse: **the strip itself is only safe when the markers in the live file are
exactly one well-paired `BEGIN`/`END` set.** If a previous append went wrong and left the
live file with unbalanced markers — e.g. `BEGIN`, a real checkoutmate line, `BEGIN`,
`END` — `sed '/^# BEGIN ledgerguard[[:space:]]*$/,/^# END ledgerguard[[:space:]]*$/d'` deletes from the **first**
`BEGIN` through the **only** `END` it finds, silently swallowing the real checkoutmate
line sitting between the two `BEGIN`s. No error, no non-zero exit, nothing visible in the
grep output that follows — the stripped copy the collision greps run against never saw
that line, so a genuine collision there is masked, and the subsequent `cp` commits the
loss to the file serving checkoutmate's production. Two *complete, well-paired* marker
sets delete cleanly and are benign; it is specifically an unbalanced live file that
destroys data. The preflight below exists to catch that case before any mutation, not
just to pick a branch.

**Preflight — run this first, every time, before 4a/4c or the re-append procedure:**
```bash
LIVE=/opt/checkoutmate/deploy/nginx.conf
begin_n=$(grep -c '^# BEGIN ledgerguard[[:space:]]*$' "$LIVE")
end_n=$(grep -c '^# END ledgerguard[[:space:]]*$' "$LIVE")
echo "BEGIN markers: $begin_n"
echo "END markers:   $end_n"

if [ "$begin_n" -eq 0 ] && [ "$end_n" -eq 0 ]; then
  echo "VERDICT: FIRST INSTALL -- nothing of LedgerGuard's is in the live file yet."
  echo "  -> run the 'First install' greps below (plain, directly against \$LIVE)."
elif [ "$begin_n" -eq 1 ] && [ "$end_n" -eq 1 ] \
  && [ "$(grep -n '^# BEGIN ledgerguard[[:space:]]*$' "$LIVE" | head -1 | cut -d: -f1)" \
     -lt "$(grep -n '^# END ledgerguard[[:space:]]*$' "$LIVE" | head -1 | cut -d: -f1)" ]; then
  echo "VERDICT: RE-APPEND -- exactly one well-paired marker set; the strip is safe."
  echo "  -> run the 'Re-append / update' procedure below."
else
  echo "VERDICT: STOP -- do not strip, do not append."
  echo "  BEGIN=$begin_n END=$end_n is not 0/0 (first install) or a single BEGIN"
  echo "  strictly before a single END (re-append)."
  echo "  A count that matches on both sides (e.g. 2 and 2) is NOT 'balanced' --"
  echo "  interleaved or duplicated markers still stop here, because which BEGIN"
  echo "  pairs with which END is exactly the ambiguity that makes the strip unsafe."
  echo "  Blindly running the strip in this state can silently delete unrelated"
  echo "  checkoutmate lines sitting between two stray markers -- no error, no"
  echo "  non-zero exit, nothing visible in the grep output that follows -- and the"
  echo "  subsequent cp commits that loss to checkoutmate's production file."
  echo "  Inspect by hand first: grep -n '# BEGIN ledgerguard\\|# END ledgerguard' \$LIVE"
  echo "  Repair \$LIVE to exactly one well-paired BEGIN/END set around LedgerGuard's"
  echo "  own block, THEN re-run this preflight. Do not proceed on this result."
fi
```
Read the verdict, not just the two numbers — the script's job is to tell you what to do
next, not to make you interpret `begin_n`/`end_n` yourself.

**This is manual discipline, not a technical gate.** Nothing stops you appending without
running the preflight; no hook, no CI check, nothing on the box enforces it. The repo's
`TestNginxConfHasPairedLedgerguardMarkers` guards only the template in this repo, which
is not the file any of this operates on. The live file cannot be checked from the repo
at all, so these commands are the whole of the protection.

**If the verdict and a later grep disagree, trust the grep and stop.** The marker match
tolerates trailing whitespace (`[[:space:]]*$`), but a marker that has been reflowed,
re-indented, or had a character changed stops matching entirely — and then the preflight
says FIRST INSTALL while LedgerGuard's block is in fact still present. The first-install
greps run against the unmodified live file and will hit on that stale block's body, which
is the inconsistency to act on: a FIRST INSTALL verdict followed by grep hits means the
markers are damaged, not that checkoutmate has a collision. Repair the markers by hand
and re-run the preflight.

**Back up the live file before any mutation below** — there is currently no way to
undo the `cp` in either branch once it has run:
```bash
cp /opt/checkoutmate/deploy/nginx.conf /opt/checkoutmate/deploy/nginx.conf.bak-$(date +%s)-$$
```
The `$$` (shell PID) is there because `date +%s` has one-second resolution: two runs
inside the same second would otherwise overwrite the same backup file, silently losing
the earlier one — which is the state you most want to keep if the first attempt is what
went wrong.
Restore with `cp /opt/checkoutmate/deploy/nginx.conf.bak-<timestamp>-<pid> /opt/checkoutmate/deploy/nginx.conf && docker exec checkoutmate-nginx-1 nginx -t && docker exec checkoutmate-nginx-1 nginx -s reload`. List the backups with `ls -lt /opt/checkoutmate/deploy/nginx.conf.bak-*` and take the newest that predates the change you are undoing.

**First install** (preflight said FIRST INSTALL): run the three greps
directly against `/opt/checkoutmate/deploy/nginx.conf`, unmodified. Any hit here can only
mean a genuine checkoutmate collision, because there is nothing of LedgerGuard's to
produce a false one.
```bash
# 1. An existing `resolver` directive would mean checkoutmate's own nginx already
#    declares one (at http{} or server{} scope) — two `resolver` directives in scope of
#    the same server block is at minimum redundant and, depending on where the existing
#    one lives relative to where this block gets appended, can shadow or conflict with
#    the one ledgerguard's block adds. A hit means read the surrounding context and
#    decide whether ledgerguard's `resolver 127.0.0.11 valid=10s;` line is even needed,
#    or needs to move/merge.
grep -n 'resolver' /opt/checkoutmate/deploy/nginx.conf

# 2. An existing `$lg_api` means checkoutmate already uses that variable name somewhere
#    in its own server blocks. nginx variables set with `set` are per-request but their
#    names are config-wide, so a clash risks one block's `set $lg_api ...;` clobbering or
#    being clobbered by the other's, depending on processing order. A hit means rename
#    the variable in `nginx-ledgerguard.conf` (and in the guard test/comments that
#    reference it) to something unambiguous, e.g. `$lg_api_upstream`.
grep -n '\$lg_api' /opt/checkoutmate/deploy/nginx.conf

# 3. An existing `server_name api.ledgerspear.com` means some other server block already
#    claims this hostname — nginx will pick one by its own matching rules (exact match
#    wins, but among two identical exact matches it's whichever appears first / last
#    loaded, which is not something to rely on), so requests meant for ledgerguard could
#    be served by the wrong block, or vice versa. A hit means find and remove/update the
#    stale block before appending ledgerguard's, rather than appending on top of it.
grep -n 'server_name api.ledgerspear.com' /opt/checkoutmate/deploy/nginx.conf
```
No output from any of the three greps means those three specific collisions are absent;
proceed with 4a–4c above. **A clean result is not a general safety guarantee** — it rules
out only these three named collisions, nothing else about the appended block. Any output
means stop and resolve it first; do not append on top of a hit.

**Re-append / update** (preflight said RE-APPEND — exactly one well-paired marker set):
grepping the real file directly would now always hit on LedgerGuard's own previous
append, so strip that marked range first — into a *temporary* copy, not the real file —
and run the same three greps against the stripped copy instead:
```bash
# Produces a copy of checkoutmate's real config with LedgerGuard's own previously
# appended block removed, WITHOUT touching the real file yet.
sed '/^# BEGIN ledgerguard[[:space:]]*$/,/^# END ledgerguard[[:space:]]*$/d' \
  /opt/checkoutmate/deploy/nginx.conf > /tmp/checkoutmate-nginx-stripped.conf

grep -n 'resolver' /tmp/checkoutmate-nginx-stripped.conf
grep -n '\$lg_api' /tmp/checkoutmate-nginx-stripped.conf
grep -n 'server_name api.ledgerspear.com' /tmp/checkoutmate-nginx-stripped.conf
```
A hit here means the same thing it would on first install — a genuine checkoutmate
collision — because LedgerGuard's own block has already been excluded before the grep
runs. **It still only rules out these three named collisions, not general safety.**

**Post-strip sanity check — run this BEFORE the `cp` below, every time.** The preflight
above already gates this branch on exactly one well-paired marker set, but this is the
check that would have caught the Critical if that gate were ever wrong or skipped: it
compares how many lines the strip actually removed against how many lines LedgerGuard's
own block is supposed to be, so a strip that ate more than LedgerGuard's block is visible
**before** the real file is overwritten, not after.
`expected` is measured from **this repo's current** `nginx-ledgerguard.conf`, not from
the version last deployed to the box. If the template has been edited since the last
append — which a routine update is — a legitimate re-append reports a mismatch and
stops. That is a false STOP, not a false pass, so it fails in the safe direction: read
the two numbers, confirm the difference is the template edit you just made, and
proceed deliberately rather than treating the check as broken.

```bash
orig_lines=$(wc -l < /opt/checkoutmate/deploy/nginx.conf)
stripped_lines=$(wc -l < /tmp/checkoutmate-nginx-stripped.conf)
removed=$((orig_lines - stripped_lines))
expected=$(sed -n '/^# BEGIN ledgerguard[[:space:]]*$/,/^# END ledgerguard[[:space:]]*$/p' \
  /opt/ledgerguard/deploy/cohost/nginx-ledgerguard.conf | wc -l)
echo "removed=$removed expected=$expected"
if [ "$removed" -ne "$expected" ]; then
  echo "STOP: strip removed $removed lines, expected exactly $expected (LedgerGuard's"
  echo "own marked block). Do NOT cp /tmp/checkoutmate-nginx-stripped.conf over the"
  echo "real file -- inspect it by hand against /opt/checkoutmate/deploy/nginx.conf"
  echo "(e.g. diff) to see what else was removed, restore from the .bak- backup if"
  echo "anything of checkoutmate's is missing, and repair the live file's markers"
  echo "before trying again."
fi
```
Only if that check passes AND all three greps above were clean is it safe to replace the
real file's marked range and re-append the fresh block:
```bash
cp /tmp/checkoutmate-nginx-stripped.conf /opt/checkoutmate/deploy/nginx.conf
cat /opt/ledgerguard/deploy/cohost/nginx-ledgerguard.conf >> /opt/checkoutmate/deploy/nginx.conf
docker exec checkoutmate-nginx-1 nginx -t && docker exec checkoutmate-nginx-1 nginx -s reload
```
If `nginx -t` fails after this, restore from the `.bak-<timestamp>` copy made above
before investigating further — don't leave the live file in a half-applied state while
debugging.
This is also the correct way to re-apply an edited vhost in general, independent of the
collision check — it replaces the stale block rather than appending a second copy
alongside it, which duplicating `server_name api.ledgerspear.com` (and everything else in
the block) on top of the old one would otherwise do.

**After reloading, check:**
- `nginx -t` printed `syntax is ok` / `test is successful` — if it didn't, the reload did
  not happen (nginx refuses `-s reload` on an invalid config and keeps running the old one,
  so checkoutmate stays up, but LedgerGuard's change was not picked up either).
- `curl -s https://api.ledgerspear.com/health` still returns
  `{"status":"ok","database":"connected"}` immediately after the reload.
- With more than one `ledgerguard-api` replica running (`docker compose ... ps
  ledgerguard-api`), repeated requests are actually reaching more than one container —
  e.g. `for i in $(seq 1 10); do curl -s https://api.ledgerspear.com/health -o /dev/null -w
  '%{remote_ip}\n'; done` won't show which *backend* served it, so instead tail each
  replica's logs (`docker compose -f deploy/cohost/docker-compose.cohost.yml logs -f
  ledgerguard-api`) while sending a few requests and confirm more than one container
  emits request lines.
- Checkoutmate itself is unaffected — hit whatever health/smoke endpoint checkoutmate
  exposes before and after the reload, since this reload restarts the **entire** shared
  nginx process, not just LedgerGuard's server block.

### 5. Verify end-to-end
```bash
curl -s https://api.ledgerspear.com/health     # {"status":"ok","database":"connected"}
```
Then repoint the frontend (`main_staging.dart` → `https://api.ledgerspear.com`),
rebuild, `firebase deploy`, and log in with the test account.

---

## Redeploy (update to latest) — with disk hygiene
```bash
cd /opt/ledgerguard
git pull && \
  docker compose --env-file /opt/ledgerguard/.env -f deploy/cohost/docker-compose.cohost.yml up -d --build && \
  docker builder prune -f && docker image prune -f
```
The two prunes keep the shared box from filling with orphaned **build cache** and
**dangling images** left by each `--build` (mirrors checkoutmate — which had 20+
deploys accumulate ~56 GB / 78% disk before adding `docker builder prune -f` to its
deploy). Scoped on purpose: `builder prune` = cache only; `image prune` (no `-a`) =
untagged images only, so no running/tagged image (LedgerGuard's or checkoutmate's) is
touched. **Never** `docker system prune -af` here — `-a` deletes images not tied to a
*running* container, which can wipe a stopped service's base image.

One-time reclaim if disk is already high: `docker builder prune -f && docker image prune -f`
(check first with `docker system df`).

---

## Rollback / teardown (LedgerGuard only — checkoutmate untouched)
```bash
cd /opt/ledgerguard
docker compose --env-file /opt/ledgerguard/.env -f deploy/cohost/docker-compose.cohost.yml down   # add -v to also drop data
# remove the api.ledgerspear.com blocks from /opt/checkoutmate/deploy/nginx.conf
docker exec checkoutmate-nginx-1 nginx -t && docker exec checkoutmate-nginx-1 nginx -s reload
```

## Scaling runbook (multi-instance phase 2/3, Task 13)
Raising `worker` to 2 replicas, reading the rate-limit/full-sync metrics across
a night, and raising `api` to 2 replicas to confirm nginx distributes is a
one-time measurement exercise, not a standing deploy step — it has its own
baseline table to fill in and a prediction to confirm or contradict. Kept as
a separate file rather than inlined here so it does not get lost among the
steps above the next time this README is skimmed for "how do I deploy":
see **[`docs/runbooks/scale-worker-and-api.md`](../../docs/runbooks/scale-worker-and-api.md)**.
It reuses the exact commands and prerequisites below (§4d's nginx pre-check
in particular) rather than restating them.

## Notes
- Keep GCP running in parallel during the POC — instant rollback, zero downtime.
- Memory caps (api 768m / worker 512m / scheduler 384m / pg 512m / redis 256m) protect
  checkoutmate from a heavy "whale" sync.
- Graduation: on a new VPS use `docker-compose.prod.yml` (includes its own nginx+certbot),
  copy `.env` + creds, `up -d`, repoint DNS, then teardown here.
