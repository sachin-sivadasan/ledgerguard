# Logs-over-MCP setup — LedgerGuard

**Decision (3 lines):** LedgerGuard has no centralized log store (Go stdlib `log`
→ Docker `json-file` → `docker logs` on the shared Hetzner box). We stand up a
**single-node Elasticsearch 8.x** (loopback-only) + **Vector** shipper + the
**`@elastic/mcp-server-elasticsearch` @0.1.1** MCP server — parity with the
existing `zoko-logs` setup. Access is a read-only ES API key over an SSH tunnel;
no ports exposed, no secrets in Claude config.

> **Local rehearsal exists (2026-12-29) and is BUILT, not just planned.** The
> same shape as below — ES + Vector + retention + the MCP path — now has a
> laptop analogue: `docker-compose.logs.yml` (repo root), `deploy/logging/vector.toml`,
> `scripts/logs-setup-local.sh`, `scripts/logs-mcp-local`. It is the local
> counterpart to `docker-compose.yml`, the way `docker-compose.yml` is the
> local rehearsal of `deploy/cohost/docker-compose.cohost.yml` (see that
> file's own header comment) — same reasoning, scaled to one laptop instead
> of a shared VPS. **Read the "Local rehearsal" section near the end of this
> doc before touching the Hetzner phases below**; it resolves the
> `include_containers` landmine Phase 3 flags next, with a verified source,
> and the fix applies to the Hetzner copy too when that gets built.

> Governing rule honored: nothing centralized existed, so this is the minimal store
> that gives ES parity. **Resource note (shared box):** ES heap is capped at 512 MB
> (`ES_JAVA_OPTS`); the box co-hosts checkoutmate and already needs disk hygiene
> ([[hetzner-migration]], DECISIONS ADR-049) — watch RAM/disk after Phase 1, and keep
> ILM retention short (15d) so log data can't fill the volume.

Phase order is fixed: **1 → 2 → 3 → 4 → 5**, verify each before the next. Phase 2
(retention + schema) MUST land before any data or dynamic mappings win and you'll
reindex. Run these **on the Hetzner box** (you run them — I don't SSH in;
see [[no-ssh-to-servers]]).

---

## Phase 0 — inventory (done, from the codebase)
- **Deploy:** `deploy/cohost/docker-compose.cohost.yml` — `ledgerguard-api` (Go), `ledgerguard-db` (pg16), `ledgerguard-redis`, nginx front; networks `lg-internal` + `checkoutmate_default`. **FACT.**
- **Logging (at inventory time, pre-migration):** Go **stdlib `log`** — ~376 `log.Printf`/`Println` (approx., grep-counted), **no structured logger**. *(Now migrated to zap/ecszap — Phase 4 below; only ~2 deliberate stdlib `log` calls remain.)* **FACT.**
- **Correlation:** chi `RequestID` middleware + `lgmw.ResponseLogger` are wired in `router.go`, but the request ID is **not** in the `log.Printf` lines. **FACT** — this is the highest-leverage gap (Phase 4).
- **Logs today:** default `json-file` driver → `docker compose -f deploy/cohost/docker-compose.cohost.yml logs ledgerguard-api` (ledgerguard-api has no fixed `container_name` as of the Task 7 multi-instance compose, so `docker logs <name>` by itself no longer resolves — see deploy/cohost/README.md). No ES/Loki/Datadog. **FACT.**
- **Tenant fields available:** every request has an org (`X-Org-Id`, `OrgContextMW`) and most an `appID` — these become the keyword fields that make "one org's / one app's story" queryable.

---

## Phase 1 — Store (single-node ES, loopback only)
Add to `deploy/cohost/docker-compose.cohost.yml` (on `lg-internal`, bound to **127.0.0.1**):

```yaml
  elasticsearch:
    container_name: ledgerguard-es
    image: docker.elastic.co/elasticsearch/elasticsearch:8.15.3   # pin; 8.x line
    restart: unless-stopped
    environment:
      - discovery.type=single-node
      - ES_JAVA_OPTS=-Xms512m -Xmx512m          # heap cap — shared box
      - xpack.security.enabled=true              # auth ON (read-only API key below)
      - xpack.security.http.ssl.enabled=false    # TLS off on loopback HTTP (127.0.0.1 + SSH tunnel is the boundary)
      - xpack.license.self_generated.type=basic
    ulimits: { memlock: { soft: -1, hard: -1 } }
    volumes:
      - lg_esdata:/usr/share/elasticsearch/data
    ports:
      - "127.0.0.1:9200:9200"                    # NEVER 0.0.0.0
    networks: [lg-internal]
```
Add `lg_esdata:` under `volumes:`. Set the `elastic` bootstrap password once:
`docker exec -it ledgerguard-es bin/elasticsearch-reset-password -u elastic` (save it to the cred file below).

**Verify:** `curl -su elastic:PASS http://127.0.0.1:9200/_cluster/health` → `status` green/yellow (yellow is fine, single node).

---

## Phase 2 — Retention + schema (BEFORE any data)
**ILM — delete at 15 days** (retention cliff so logs can't fill the shared disk):
```bash
curl -su elastic:PASS -XPUT http://127.0.0.1:9200/_ilm/policy/logs-ledgerguard \
 -H 'content-type: application/json' -d '{"policy":{"phases":{
   "hot":{"actions":{"rollover":{"max_age":"1d","max_primary_shard_size":"5gb"}}},
   "delete":{"min_age":"15d","actions":{"delete":{}}}}}}'
```
**Index template** — type the core fields (single node → `replicas: 0`):
```bash
curl -su elastic:PASS -XPUT http://127.0.0.1:9200/_index_template/logs-ledgerguard \
 -H 'content-type: application/json' -d '{
  "index_patterns":["logs-ledgerguard-*"],
  "template":{
    "settings":{"number_of_replicas":0,"index.lifecycle.name":"logs-ledgerguard"},
    "mappings":{"properties":{
      "@timestamp":{"type":"date"},
      "log.level":{"type":"keyword"},
      "service.name":{"type":"keyword"},
      "request_id":{"type":"keyword"},        // ← correlation id — the highest-leverage field
      "org_id":{"type":"keyword"},
      "user_id":{"type":"keyword"},
      "app_id":{"type":"keyword"},
      "job_id":{"type":"keyword"},
      "message":{"type":"text"}
    }}}}'
```
**Verify:** `curl -su elastic:PASS http://127.0.0.1:9200/_index_template/logs-ledgerguard` returns it.

---

## Phase 3 — Shipper (Vector reads Docker logs → ES)
Add a `vector` service (pin `timberio/vector:0.41.X-debian`) to the compose, mount
the Docker socket read-only + a config:
```toml
# vector.toml
[sources.docker]
type = "docker_logs"
include_containers = ["ledgerguard-api"]     # ⚠ AS WRITTEN THIS LIKELY MATCHES NOTHING.
                                              # ledgerguard-api has no container_name
                                              # (it must stay scalable), so its real
                                              # name is compose-project-derived:
                                              # "cohost-ledgerguard-api-1". Review
                                              # reports Vector's docker_logs
                                              # include_containers is a PREFIX match,
                                              # and "ledgerguard-api" is not a prefix of
                                              # "cohost-ledgerguard-api-1" — it starts
                                              # with "cohost-". An earlier comment here
                                              # claimed substring matching and concluded
                                              # it "still matches"; that premise is the
                                              # thing in doubt, so treat the reassurance
                                              # as withdrawn.
                                              # RESOLVED 2026-12-29, against the local
                                              # rehearsal (see "Local rehearsal" below):
                                              # prefix match is FACT, confirmed by
                                              # fetching vector.dev's docker_logs
                                              # reference page directly ("Matching is
                                              # prefix first... a container whose name
                                              # started with `foo`") — not taken from
                                              # this doc's own earlier (wrong) comment
                                              # and not taken from the task that asked
                                              # for this fix. The chosen resolution is
                                              # include_labels on
                                              # com.docker.compose.service, not anchoring
                                              # to a project-name prefix — a label
                                              # survives --scale, project renames, AND
                                              # (the case that actually bit this repo)
                                              # a project where every service already
                                              # shares one prefix, which no name-prefix
                                              # fix can route around. See
                                              # deploy/logging/vector.toml's own header
                                              # comment for the full reasoning, including
                                              # how multiple include_labels entries
                                              # combine (OR — confirmed by reading
                                              # vectordotdev/vector's source, which
                                              # vector.dev's prose does not state).
                                              # This fix is written for the LOCAL file;
                                              # porting it to this Hetzner draft (swap
                                              # the include_containers block below for
                                              # the include_labels block in
                                              # deploy/logging/vector.toml) is still open —
                                              # see the Local rehearsal section's status
                                              # table.

[transforms.parse]
type = "remap"
inputs = ["docker"]
source = '''
  . = parse_json(.message) ?? { "message": .message }   # zap/ecszap JSON (Phase 4); plain text tolerated during migration
  ."@timestamp" = to_timestamp(.time) ?? now()
  .service.name = "ledgerguard-api"
'''

[sinks.es]
type = "elasticsearch"
inputs = ["parse"]
endpoints = ["http://elasticsearch:9200"]
auth = { strategy = "basic", user = "vector_writer", password = "${ES_WRITER_PASS}" }
mode = "data_stream"
bulk.index = "logs-ledgerguard-%Y.%m.%d"
```
Use a **separate write-only** user for Vector (not the read-only MCP key).
**Verify:** hit the API, then `curl -su elastic:PASS 'http://127.0.0.1:9200/logs-ledgerguard-*/_count'` → count > 0.

---

## Phase 4 — Structured logging (zap + ecszap) — ✅ IMPLEMENTED (foundation)
Chosen logger: **zap** with the **`go.elastic.co/ecszap`** encoder, so field names
(`@timestamp`, `log.level`, `message`, `service.name`) match the Phase-2 index template.
Pins: `zap v1.27.0`, `ecszap v1.0.2` (ecszap maintenance lags zap — smoke-test its output
on upgrades). Implemented:

1. **`internal/infrastructure/logging`** — `New`/`Init` build the ECS logger; `Init`
   installs it globally **and calls `zap.RedirectStdLog`** so the **remaining stdlib
   `log.Printf` sites emit structured JSON immediately** (no big-bang rewrite). Wired in
   `cmd/server/main.go` (level from `LOG_LEVEL` / `cfg.Log.Level`).
2. **`request_id` context logger** — `lgmw.RequestLogger` (added after `chimw.RequestID`)
   attaches a request-scoped logger carrying `request_id`; handlers/services log via
   `logging.FromContext(ctx)` and get the correlation id for free. Demo conversion:
   `middleware/auth.go` token-verification failure.
   > **Emitted fields (current):** `request_id` on every request line (via `RequestLogger`),
   > `org_id` + `user_id` on org-scoped routes (via `OrgContextMW`), and `app_id`/`job_id`
   > (+ inherited `request_id`) on sync-job lines (via `jobLogger`). All are typed in the
   > Phase-2 index template (add `user_id` there too — see below).
3. **Opportunistic migration:** convert hot paths off `log.Printf` to
   `logging.FromContext(ctx).Info/Error(...)`.
   - ✅ **Sync pipeline processors** (`internal/infrastructure/queue/processors/*`) — DONE.
     A `jobLogger(ctx, name, payload)` helper attaches a job-scoped logger carrying
     `processor` / `app_id` / `job_id` structured fields (the "one sync's story"
     correlation keys) and puts it on ctx; all 17 processor `log.Printf` sites now log
     via it. Hand-interpolated `"for app %s (job %s)"` suffixes became queryable fields.
   - ✅ **HTTP handlers** (117 sites across 33 files) — DONE. Request handlers log via
     `logging.FromContext(r.Context())` (so `request_id` flows onto every line);
     interpolated ids/errors became structured fields (`app_id`, `user_id`, `partner_id`,
     `topic`, `zap.Error(err)`, …). The shared helpers (repo-error / CSV writers, some
     `buildX`) were also ctx-threaded (follow-up, now DONE), so the handler package has
     **zero** `zap.L()` calls left — every handler line carries `request_id`.
   - ✅ **Everything else** — DONE. `cmd/server/main.go` (startup → `zap.L()`),
     `application/service`, `application/scheduler`, `infrastructure/queue` core (worker /
     recovery / client), `infrastructure/external` clients, `revenue_api`,
     `domain/service`, `chat`, and the remaining middleware. Background code with a
     `ctx` uses `logging.FromContext(ctx)` (inherits `request_id`/`job_id` when set);
     ctx-less spots use `zap.L()`.
   - **Net result:** the whole non-test backend now emits ECS JSON directly. Only **two**
     deliberate stdlib `log` calls remain — a pre-`Init` warning in `logging.go` (logger not
     built yet) and the top-level `log.Fatalf` in `main()` (runs after `logCleanup` tears the
     logger down). The `RedirectStdLog` bridge is now a safety net for third-party libs, not
     a crutch for our own code.

   Enrichment follow-ups — all ✅ DONE:
   - ✅ **`request_id` into the job payload:** `SyncJobPayload.RequestID` is populated at
     enqueue time (`chimw.GetReqID(ctx)` in `QueueSyncService`), inherited by child/snapshot
     jobs in `FullSyncProcessor`, and emitted by `jobLogger` — so a sync ties back to the
     HTTP request that triggered it. Empty for background/recovery-enqueued jobs.
   - ✅ **`org_id`/`user_id` on HTTP lines:** `OrgContextMW.RequireOrg` wraps the request
     logger with `org_id` + `user_id` after resolving the tenant, so every downstream
     handler line carries them ("one org's story").
   - ✅ **ctx into the report-handler shared helpers:** every `writeXRepoError` / `writeXCSV`
     / logging `buildX` helper now takes `ctx` and logs via `logging.FromContext(ctx)`; the
     handler package has **zero** `zap.L()` calls left — all handler-layer logs carry
     `request_id` (+ `org_id`/`user_id` for org-scoped routes).

**Verify:** `logging` unit tests assert ECS field names + `request_id`; end-to-end, one
API request produces N log lines sharing one `request_id` in ES.

---

## Phase 5 — Access, MCP wiring, end-to-end
**Read-only API key** scoped to the log indices only:
```bash
curl -su elastic:PASS -XPOST http://127.0.0.1:9200/_security/api_key \
 -H 'content-type: application/json' -d '{
  "name":"ledgerguard-logs-mcp-ro",
  "role_descriptors":{"logs_ro":{
    "indices":[{"names":["logs-ledgerguard-*"],"privileges":["read","view_index_metadata"]}]}}}'
```
Save the returned `encoded` value to `~/.config/ledgerguard-logs/es.key` and **`chmod 600`** it. Secrets never go in Claude config.

**Private network path — SSH tunnel** (ES is 127.0.0.1-only on the box), reused if already up:
```bash
# ~/.local/bin/ledgerguard-logs-mcp   (chmod +x)
#!/usr/bin/env bash
set -euo pipefail
nc -z 127.0.0.1 19200 2>/dev/null || \
  ssh -f -N -L 19200:127.0.0.1:9200 <you>@<hetzner-host>
export ES_URL="http://127.0.0.1:19200"
export ES_API_KEY="$(cat ~/.config/ledgerguard-logs/es.key)"   # chmod 600
exec npx -y @elastic/mcp-server-elasticsearch@0.1.1            # PIN: 0.2.0+ needs the ES v9 client; ES 8.x rejects it
```
Register (user scope):
`claude mcp add ledgerguard-logs ~/.local/bin/ledgerguard-logs-mcp`

**Verify (fresh session):** `list_indices` → `logs-ledgerguard-*` present → mappings show the **typed** fields (not just a `message` blob — if blob-only, Phase 4 wasn't done) → one real query filtering `request_id` returns the full story of one request.

---

---

## Local rehearsal (laptop, not Hetzner) — BUILT 2026-12-29

Everything in Phases 1-3 and 5 now has a laptop analogue, built and
verified to the extent a laptop that never starts the containers can be
verified. This section is the rehearsal; the phases above remain the
target for the actual Hetzner box, and nothing here changes them — when
someone does build the Hetzner copy, copy the `include_labels` fix from
here into it (see the Phase 3 comment above) rather than re-deriving it.

**Files:**
| File | Purpose |
|---|---|
| `docker-compose.logs.yml` (repo root) | ES 8.15.3 + Vector, `profiles: [logs]`, loopback-only ES port. Bring up alongside the main stack: `docker compose -f docker-compose.yml -f docker-compose.logs.yml --profile full --profile logs up -d` |
| `deploy/logging/vector.toml` | Shipper config — selects api/worker/scheduler/migrate by `com.docker.compose.service` label, parses the ECS JSON stdout into typed fields |
| `scripts/logs-setup-local.sh` | Phase 2 — ILM (7d) + index template, run against `127.0.0.1:9200` before Vector starts |
| `scripts/logs-mcp-local` | Phase 5 wrapper — no SSH tunnel (ES is already loopback-local), reads the API key from a `chmod 600` file, execs the pinned MCP server |

**Status vs the Hetzner phases:**
- **Phase 1 (store):** done for local. `docker-compose.logs.yml` pins the
  same ES image (8.15.3) and the same security posture (`xpack.security.enabled`,
  TLS off on loopback HTTP). **Heap: 1g (not the Hetzner doc's 512m)** —
  reasoning in the compose file's header comment: the Hetzner box is
  *shared* with checkoutmate production and already runs tight
  (ADR-049); this laptop isn't shared with another tenant's workload, but
  it does run `docker-compose.yml`'s full --profile full stack (4 Go
  processes + Postgres + Redis) at the same time, plus an IDE and a
  browser — 1g heap / 2g container cap is ES's own documented floor for
  "testing, not toy" use and still a small slice of a modern dev laptop's
  RAM.
- **Phase 2 (retention + schema):** done for local, via
  `scripts/logs-setup-local.sh`, run manually against the started ES
  before Vector's first write. **Retention: 7 days** (shorter than
  Hetzner's 15d) — chosen for data relevance (local log data goes stale
  as fast as the code under active development, not for disk pressure,
  which is a much smaller concern on an unshared laptop disk than on the
  shared Hetzner box).
- **Phase 3 (shipper):** done for local, and this is where the actual
  fix lives — see `deploy/logging/vector.toml`'s header comment. Short
  version: Vector's `docker_logs` `include_containers` is a **prefix**
  match (FACT, verified against vector.dev's own reference page for this
  pinned line, not inferred or taken on faith from this doc's earlier,
  wrong comment). On this repo's local compose project **every container
  name shares the same prefix** (`ledgerguard-<service>-<n>`, because the
  compose project name is the repo directory name) — worse than the
  Hetzner case, where at least `cohost-` vs non-`cohost-` was a candidate
  fix. No name-based filter can separate api/worker/scheduler/migrate
  from postgres/redis/elasticsearch/vector here. The fix is
  **`include_labels` on `com.docker.compose.service`**, a label Compose
  sets automatically with the service name as its value, independent of
  project name, container-name scheme, or `--scale` replica count. Four
  entries (`api`/`worker`/`scheduler`/`migrate`) are combined with OR —
  confirmed by reading `vectordotdev/vector`'s source
  (`src/sources/docker_logs/mod.rs`), which plumbs multiple
  `include_labels` values into one Docker Engine API filter list, and the
  Docker Engine API's documented filter semantics are OR across multiple
  values for the same filter key. (vector.dev's prose does not state this
  explicitly — flagging that half as "read from source," not
  "FACT-from-the-docs-page.") The ECS JSON parse step (Phase 4 output →
  typed fields, not a message blob) is also in `vector.toml`, with a
  fallback to a message-only event on parse failure (startup banners,
  pre-`Init` lines) rather than dropping those lines.
  - **Known limitation, not fixed:** `migrate` is a one-shot job that
    typically exits before Vector/ES are even healthy on a fresh `up`.
    `docker_logs` does not replay a container that exited before Vector
    connected to the Docker daemon, so migrate's own run is only captured
    if migrate re-runs on a later deploy while the logs stack is already
    up. Its output remains visible directly via `docker compose logs
    migrate` regardless.
- **Phase 5 (access/MCP), minus the SSH tunnel:** done for local.
  `scripts/logs-mcp-local` is the wrapper; it skips the tunnel because ES
  is already `127.0.0.1`-only on the same machine running Claude — not
  because the loopback-only rule is relaxed. The registration command and
  key-creation command are below; neither has been run — creating a key
  or registering an MCP server are the operator's own actions per this
  repo's scope rules.

**Operator steps (none run by this agent — commands only):**

**Prerequisite:** Docker Desktop needs **≥6 GB** of memory. Elasticsearch is
configured for a 1 GB heap with a 2 GB container cap, and the app stack runs
alongside it. Checked on this machine at 1.9 GB, where ES will not start — raise
it in Settings → Resources first, or the first symptom is an ES container that
dies without a clear reason.

1. Pick both passwords once and export them — the same `elastic` password is used
   to bootstrap ES, by its healthcheck, and by the setup script in step 3:
   ```bash
   export ELASTIC_PASSWORD=<pick one>
   export ES_WRITER_PASS=<pick another>
   ```
   *(Changed 2026-12-30: ES now bootstraps `ELASTIC_PASSWORD` on first init, so
   the manual `elasticsearch-reset-password` step is gone. The healthcheck needs
   a credential, which is why the password has to exist before ES starts rather
   than being set afterwards.)*

2. Bring up Postgres/Redis/app roles as usual, then the logs stack:
   ```bash
   docker compose -f docker-compose.yml -f docker-compose.logs.yml \
     --profile full --profile logs up -d
   ```
   Vector waits on Elasticsearch's **healthcheck**, not merely on its container
   existing, so it will not start until ES is actually answering queries. On a
   cold start that is 20–30 seconds; `docker compose ps` shows ES as `starting`
   until then, which is expected rather than a fault.

3. Apply retention + schema **before** any real traffic:
   ```bash
   ES_PASS="$ELASTIC_PASSWORD" ./scripts/logs-setup-local.sh
   ```
4. Create the write-only user Vector authenticates as
   (`vector_writer`, referenced in `vector.toml`) via Kibana/ES security
   API with index privileges scoped to `logs-ledgerguard-*` only — same
   "separate write-only user, not the read-only MCP key" rule as Phase 3
   above.
5. Create the **read-only** API key for MCP, scoped to the log indices
   only:
   ```bash
   curl -su elastic:<password> -XPOST http://127.0.0.1:9200/_security/api_key \
    -H 'content-type: application/json' -d '{
     "name":"ledgerguard-logs-mcp-ro-local",
     "role_descriptors":{"logs_ro":{
       "indices":[{"names":["logs-ledgerguard-*"],"privileges":["read","view_index_metadata"]}]}}}'
   ```
   Save the returned `encoded` value to `~/.config/ledgerguard-logs/es.key`
   and `chmod 600` it. Never in this repo, never in Claude config.
6. Register the MCP server (user's own action):
   ```bash
   chmod +x scripts/logs-mcp-local
   claude mcp add ledgerguard-logs-local /Users/sachins/development/ai_projects/ledgerguard/scripts/logs-mcp-local
   ```
7. Verify (fresh Claude session): `list_indices` shows `logs-ledgerguard-*`
   → mappings show typed fields, not a `message` blob → a query filtering
   `service.name` across api/worker/scheduler/migrate, and a second
   filtering one `request_id`, both return results spanning more than one
   service.

**What could not be verified (honest boundary — no containers were
started):**
- `docker compose -f docker-compose.logs.yml config` parses cleanly
  (checked, including the merged form with `docker-compose.yml` and both
  `--profile` flags) — this confirms YAML/compose syntax and the
  `127.0.0.1` host-ip binding, nothing about runtime behavior.
- `deploy/logging/vector.toml` parses as valid TOML (checked with Python's
  `tomllib`) — this does **not** confirm Vector accepts the schema
  (`docker_logs` source options, the VRL in the `remap` transform, the
  `elasticsearch` sink's `mode = "data_stream"` field names). No `vector`
  binary is installed on this machine and none was installed or run to
  check further, per the no-containers / no-new-installs scope for this
  task. **UNVERIFIED** until the operator runs `vector validate
  deploy/logging/vector.toml` (or starts the stack) themselves.
- The VRL `parse_json`/`to_timestamp!`/`get!` call shapes are written to
  match Vector 0.41's documented VRL stdlib at the time of writing, but
  were not run against an interpreter. **UNVERIFIED.**
- Whether 1g heap is actually sufficient under real Vector bulk-indexing
  load on a real laptop — reasoned from ES's own sizing guidance, not
  measured. **UNVERIFIED**, and the easiest of these to close: run it and
  watch `docker stats` / ES's circuit-breaker metrics.

**Guard added:** `TestLogsComposePublishedPortsBindLoopbackOnly` and
`TestLogsComposeServicesAreProfileGated` in
`backend/internal/infrastructure/config/logs_compose_guard_test.go` —
both discover their subject (every service in `docker-compose.logs.yml`
with a `ports:`/`profiles:` key) rather than hardcoding "elasticsearch",
and both were confirmed to fail under a real mutation (temporarily
rebinding the ES port to `0.0.0.0`) before being left in their passing
state.

---

## After the first real debugging session
Capture tribal knowledge as a `/debug-ledgerguard` skill: which query answers which
question, the `service.name` vocabulary, top incident signatures (sync `partial_failure`,
503 repo errors, risk-convergence drift), and the 15-day retention cliff. Add the index
name + field list to the **Observability** sections of the as-built tech-designs
(`docs/designs/06-sync-pipeline.md`, `08-revenue-api.md`, `14-org-and-team.md` all have
"no log index" divergence notes to update).

## Invariants checklist (all enforced above)
- [ ] Wrapper launches the MCP server; creds from a `chmod 600` file — never in Claude config
- [ ] **Read-only** API key scoped to `logs-ledgerguard-*` (separate write user for Vector)
- [ ] Private path: ES bound `127.0.0.1` + SSH tunnel — no open port
- [ ] `request_id` is a typed keyword and flows through every hop (Phase 4) — the leverage field
- [ ] MCP server pinned `@0.1.1` (ES 8.x); ES image + Vector pinned

## Invariants checklist — local rehearsal (built 2026-12-29)
- [x] `scripts/logs-mcp-local` reads the key from a `chmod 600` file outside the repo — never in Claude config (enforced by the script, not by a test; nothing automated re-checks this)
- [x] Read-only API key command scoped to `logs-ledgerguard-*` only — documented above, not yet run (operator action)
- [x] Private path: ES bound `127.0.0.1` only in `docker-compose.logs.yml`, no tunnel needed (same host) — guarded by `TestLogsComposePublishedPortsBindLoopbackOnly`
- [ ] `request_id` typed + flowing through every hop — inherited from Phase 4 (already done backend-side); not re-verified end-to-end here because that needs a running stack
- [x] MCP server pinned `@0.1.1`; ES image (`8.15.3`) and Vector (`0.41.1-debian`) pinned in `docker-compose.logs.yml`
- [x] Opt-in: `docker-compose.logs.yml` is a separate file AND every service is `profiles: [logs]`-gated — guarded by `TestLogsComposeServicesAreProfileGated`
```
