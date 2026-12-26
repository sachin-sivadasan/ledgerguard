# Runbook: scale `worker` to 2, then `api` to 2 (Task 13, steps 1–3)

This is the written procedure for the measurement task 13 of multi-instance
phase 2/3 describes but does not itself run — steps 1–3 of
`.superpowers/sdd/2026-12-26-multi-instance-phase2-3/task-13-brief.md`. It
exists because the fleet runs on the operator's shared Hetzner VPS
(`deploy/cohost/`), and the session that wrote this file has no SSH, no
`docker compose`, and no access to that box. **Run every command below on
the box.** Nothing here has been executed; it is a procedure, not a report.

See `docs/derivations/rate-limit-budget.md` for WHY `childWaitTimeout` is 6h
and why that number rests on an unmeasured input — this runbook is what
produces the first real reading for it.

## Before you start — the prediction, written down now

The Shopify Partner API rate limiter (ADR-079) is now ONE Redis-shared
bucket per partner org, not one bucket per process. If that shared budget —
not worker count — is the binding constraint on how fast a wave finishes:

- **Wall-clock duration of a nightly full_sync wave will NOT improve** when
  `worker` goes from 1 to 2 replicas. Two workers draining the queue faster
  does not create more Partner API quota; it only lets two apps of the same
  org queue up against the SAME budget sooner.
- **`partner_api_rate_limit_wait_seconds_total` (the rate-limit wait
  counter) will RISE**, because more concurrent callers are now contending
  for one shared bucket than were contending for it before.

**This is the expected, correct result — not a failed experiment.** If step
2 instead shows wall-clock improving and wait time flat or falling, that is
the surprising outcome and deserves a second look (e.g. check whether the
two apps that synced during the window actually belong to different partner
orgs, in which case they were never sharing a budget to begin with and this
test measured nothing about the shared bucket).

Write down what was actually observed, in the table below, either way.
`docs/derivations/rate-limit-budget.md`'s own centrepiece section says this
plainly: a reinterpreted "it still worked" is the same failure mode this
whole programme has corrected twice already — do not let a good wall-clock
number be read as "the shared budget isn't a problem" without checking that
wait time didn't simply absorb the difference.

## Step 1: scale `worker` to 2, watch one night

```bash
cd /opt/ledgerguard
docker compose --env-file /opt/ledgerguard/.env -f deploy/cohost/docker-compose.cohost.yml \
  up -d --scale worker=2
docker compose -f deploy/cohost/docker-compose.cohost.yml ps worker   # expect 2 rows, both healthy
```

No image rebuild is needed for a pure scale (no code changed), so the
disk-hygiene step is not required here — it only matters after a `--build`
(see "Redeploy" below). Leave this running across one full nightly
catch-up window (the scheduler's `daily_catchup` — see
`docs/derivations/process-topology.md` ⑥) so at least one real wave runs
under contention.

**The new `worker` replica calls `migrator.Up()` on its own boot (I2,
2026-12-26)** — this is not special to `--scale`, every role does this on
every normal boot, and `depends_on: condition: service_completed_successfully`
on the `migrate` job only orders a *deploy's* first boot, not a replica added
afterwards like this one. Against a schema already at the binary's expected
version it is a fast no-op, which is what you should see here. If instead the
new replica's logs show "waiting for migration lock (pg_advisory_lock held by
golang-migrate)" and stay unhealthy, a migration is genuinely in flight
elsewhere — do not treat it as a hung scale-up.

### What to read, and where

`/metrics` is mounted on **every role**, gated by the internal key —
`router.go:167` for `api`, `health_only.go:70` for the health-only mux
`worker` and `scheduler` actually run (`ADR-078`, superseded entry). Each
process scrapes its OWN registry; nothing aggregates across replicas, so
read EACH worker replica separately.

**Worker has no published host port** (`docker-compose.cohost.yml` — no
`ports:` under `worker:`), and once scaled to 2 replicas neither container
has a predictable name to `docker exec` by (no `container_name` pinned on
`worker`, by design — see the README's note on why `ledgerguard-db` is
pinned and `worker` is not). Reach a specific replica's `/metrics` with
either of these:

```bash
# From inside the box, curl each worker container directly by its
# compose-assigned container name:
docker compose -f deploy/cohost/docker-compose.cohost.yml ps worker
#   NAME                       ...
#   cohost-worker-1            ...
#   cohost-worker-2            ...
docker exec cohost-worker-1 wget -qO- --header="X-Internal-Key: $INTERNAL_KEY" \
  http://localhost:8080/metrics | grep -E 'partner_api_rate_limit_wait_seconds_total|full_sync_duration_seconds'
docker exec cohost-worker-2 wget -qO- --header="X-Internal-Key: $INTERNAL_KEY" \
  http://localhost:8080/metrics | grep -E 'partner_api_rate_limit_wait_seconds_total|full_sync_duration_seconds'
```

(`$INTERNAL_KEY` is the same value as the `.env`'s `INTERNAL_KEY`; export it
in the shell you run this from, or substitute it inline.)

Series to read (both are `ledgerguard`-namespaced, per
`internal/infrastructure/metrics/metrics.go`):

- **`ledgerguard_partner_api_rate_limit_wait_seconds_total`** — a
  `CounterVec` labeled `partner_org_id`. Cumulative, not per-interval: read
  it once before the window and once after, and subtract, to get the
  seconds spent blocked during the window.
- **`ledgerguard_full_sync_duration_seconds`** — a `HistogramVec` labeled
  `app_id`, `status`. Prometheus histogram text exposition gives you
  `_bucket`, `_sum`, `_count` lines per label combination; `_sum / _count`
  for a given `app_id` across the window is its mean full_sync duration for
  that night.

If you have a real Prometheus scraping these (not required for this
one-off reading, but better if it exists): the same two metric names, and
`rate(ledgerguard_partner_api_rate_limit_wait_seconds_total[1h])` /
`histogram_quantile(0.95, ledgerguard_full_sync_duration_seconds_bucket)`
are the queries that correspond to the curl reads above.

### The baseline does not exist yet — capture it BEFORE scaling

No single-instance reading of either series has ever been recorded. This is
the first time these numbers will exist. **If you scale before reading the
single-instance baseline, you have nothing to compare the scaled reading
against and the whole exercise measures nothing.** Read both series at
`worker=1` (today's running state, before any `--scale` command) and fill
the first row below before touching anything.

| Field | worker=1 (baseline — read FIRST) | worker=2 (after one night) |
|---|---|---|
| Date/time window read | | |
| Apps synced in window (count, and whether any two share a partner org) | | |
| `partner_api_rate_limit_wait_seconds_total` — sum across both workers, delta over window, by `partner_org_id` | | |
| `full_sync_duration_seconds` — `_sum/_count` per `app_id` that ran in both windows | | |
| Any 429s logged (`"shopify API rate limited, backing off"` in worker logs) | | |
| `docker compose ... logs worker \| grep -c <something>` sanity check that BOTH replicas actually picked up jobs | | |

Record the worker=1 baseline **before running the scale command above**;
record the worker=2 row after the night completes (step 2).

## Step 2: compare against the baseline — write down what you see, not what you expected

Fill both rows above, then state the verdict against the prediction at the
top of this file, explicitly:

- Wall-clock (full_sync_duration_seconds) — improved / flat / worse, by how
  much, for which apps.
- Wait time (rate_limit_wait_seconds_total) — fell / flat / rose, by how
  much, for which `partner_org_id`.
- Does the result match "shared budget is the binding constraint" (wall
  clock flat-or-worse, wait time up) or not?

**This reading is also the first real value for
`singleAppWaveDurationAtN1`** (`full_sync_processor.go:85`,
`docs/derivations/rate-limit-budget.md`'s centrepiece) — the 40-minute
figure `childWaitTimeout`'s 6h bound is built on has never been measured; it
is a sentence from a planning doc, not a benchmark. Record the mean/95th
percentile `full_sync_duration_seconds` for whichever app ran the longest
status_sync wave in this window specifically so it can replace that guess.
If the observed figure is far from 40 minutes in either direction,
`childWaitTimeout` (and `maxConcurrentWavesPerOrg`'s multiplication of it)
should be re-derived — file that as a follow-up, do not silently edit the
constant without re-running the arithmetic in
`full_sync_processor.go:26-151`.

### Rollback for step 1–2

```bash
docker compose --env-file /opt/ledgerguard/.env -f deploy/cohost/docker-compose.cohost.yml \
  up -d --scale worker=1
```

**What "it went wrong" looks like here:** a worker replica's healthcheck
failing repeatedly (`docker compose ... ps worker` shows `unhealthy` or
restarting), a sustained climb in Postgres connection count toward the
budget ceiling documented at the top of `docker-compose.cohost.yml`
(worker's own `DB_MAX_CONNS=10` × 2 replicas = 20, well inside the 97
available, so this specific scale should not approach it — if it does,
something else is also holding connections open), or persistent 429s in
worker logs that do not stop once `Penalize` should have throttled the
fleet (would indicate the Redis-backed limiter is not actually being
installed — confirm `REDIS_ADDR` is reachable from both replicas and that
`redisClient != nil` held at boot, `cmd/server/main.go:376-384`).

## Step 3: scale `api` to 2, confirm nginx distributes

```bash
docker compose --env-file /opt/ledgerguard/.env -f deploy/cohost/docker-compose.cohost.yml \
  up -d --scale ledgerguard-api=2
docker compose -f deploy/cohost/docker-compose.cohost.yml ps ledgerguard-api   # expect 2 rows, both healthy
```

**Run the operator pre-check in `deploy/cohost/README.md` §4d BEFORE this
step, every time**, not only on first install: the nginx block that routes
`api.ledgerspear.com` to `ledgerguard-api` was changed (2026-12-26,
`201b20f`/`d06666a`) to re-resolve `ledgerguard-api` per request via a
`resolver 127.0.0.11 valid=10s;` + variable `proxy_pass` instead of a bare
literal (a bare literal is resolved once at config load and cached forever,
so it would never load-balance across replicas no matter how many you run).
**That change has never been checked against checkoutmate's actual nginx
config for a collision** — a duplicate `resolver` directive, a `$lg_api`
name clash, or a conflicting `server_name`. By this point LedgerGuard's
block is already appended, so this is always the **re-append** case in
§4d, not the first-install one — but don't assume that, **run §4d's
preflight first** (counts the live file's `BEGIN`/`END` markers and tells
you which branch applies); it should report RE-APPEND here, and if it
instead reports STOP, resolve that before doing anything else. Only then
run §4d's marker-strip-then-grep procedure (`sed
'/^# BEGIN ledgerguard[[:space:]]*$/,/^# END ledgerguard[[:space:]]*$/d' ... | grep ...`), including
its backup step and its post-strip sanity check (removed-lines vs.
expected-block-size) before the `cp` that overwrites the live file — not a
plain grep against the live file: a plain grep would hit on LedgerGuard's
own previous append every time, which is exactly the
always-true-and-useless failure mode §4d was rewritten to avoid (Finding 1,
2026-12-26). Run the pre-check, read the output, and resolve any hit before
re-appending the block — do not skip this because the block was appended
once before.

### Confirming distribution — and its limitation

```bash
docker compose -f deploy/cohost/docker-compose.cohost.yml logs -f ledgerguard-api &
for i in $(seq 1 20); do curl -s https://api.ledgerspear.com/health -o /dev/null; sleep 0.5; done
```

Watching combined logs while sending several requests is the only
confirmation method documented (README §4d: a `curl` from outside the box
cannot tell you which backend served it — nginx's variable `proxy_pass`
with `resolver ... valid=10s` round-robins across whatever `ledgerguard-api`
resolves to, re-resolved roughly every 10s, but the response carries no
backend identity). Confirm BOTH containers' log streams show request lines
during the test, not just one.

**The limitation to say out loud:** open-source nginx (no `nginx-plus`) has
no `health_check` directive for upstreams defined this way — there is no
active probing of `ledgerguard-api`'s replicas by nginx itself. An
up-but-broken replica (process alive, health endpoint flapping, or serving
500s on everything but `/health`) keeps receiving its share of traffic;
nginx only stops routing to a container once Docker's own DNS resolution
for the service name no longer returns that container's IP (i.e., once the
container actually exits/is removed), not because nginx detected it was
unhealthy. Confirming "nginx distributes" here answers a narrower question
than "nginx fails over" — it does not.

### Rollback for step 3

```bash
docker compose --env-file /opt/ledgerguard/.env -f deploy/cohost/docker-compose.cohost.yml \
  up -d --scale ledgerguard-api=1
```

If the nginx change itself needs to be rolled back (not just the replica
count), remove the `api.ledgerspear.com` blocks from
`/opt/checkoutmate/deploy/nginx.conf` per the Rollback/teardown section of
`deploy/cohost/README.md`, then `nginx -t && nginx -s reload`.

**What "it went wrong" looks like here:** `nginx -t` fails after appending
or re-appending the block (fix the config before reloading — a failed `-t`
means the reload never happened and checkoutmate kept running the OLD
config, so this is a safe failure, not an outage, but LedgerGuard's change
was not applied either); `curl https://api.ledgerspear.com/health` stops
responding after the reload (checkoutmate's entire shared nginx process
restarted — verify checkoutmate's own health endpoint too); or the combined
log test shows only ONE container's name across 20 requests (distribution
is not happening — re-check the `resolver`/`proxy_pass` block was actually
applied, and that DNS inside the container resolves `ledgerguard-api` to
more than one IP: `docker exec checkoutmate-nginx-1 getent hosts
ledgerguard-api` should list two addresses while both replicas are up).

## Disk hygiene (only after a `--build`)

A pure `--scale` does not rebuild the image, so this is not needed for steps
1 or 3 above as written. It IS needed any time a redeploy also pulls new
code (`git pull && ... up -d --build`), per `deploy/cohost/README.md`'s
"Redeploy" section:

```bash
docker builder prune -f && docker image prune -f
```

**Never run `docker system prune -af` on this box** — `-a` deletes images
not tied to a currently-running container, which can delete a STOPPED
service's base image (including checkoutmate's), not just LedgerGuard's
build leftovers.
