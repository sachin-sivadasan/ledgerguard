# Process topology

Verified against ledgerguard `67e9d08` (2026-12-26).

This chain explains why phase 2 split one binary into three named roles (`api`,
`worker`, `scheduler`) plus a one-shot migration job, and why only one of those
roles — the scheduler — needed a distributed lock to be safe at more than one
instance. Read the centrepiece first if you only read one section: it is the
asymmetry that decides which role needed new machinery and which did not.

```
① WANT: an operator runs more than one instance of the backend (for capacity or
         failover) without every instance doing every job
        └─ need: each process to know, at boot, which responsibilities it owns
           ⟹ ADD: a Role type with four values (api, worker, scheduler, all) and
                  parseRole, which refuses an unrecognised value rather than
                  defaulting
                  backend/cmd/server/roles.go:10-15 (consts), :26-28 (allRoles),
                  :33-53 (parseRole)
                  ⚠ RoleAll exists so today's single-host Hetzner deploy, which
                    sets no ROLE at all, keeps parsing to the pre-split
                    behaviour (parseRole's documented empty-string default).

② WANT: an api-role instance never starts the queue's worker pools, and a
         worker-role instance never serves the authenticated HTTP surface, by
         construction rather than by an operator remembering to leave a flag off
        └─ need: a predicate per subsystem, keyed on the parsed Role, consulted at
                 every construction/startup site that used to run unconditionally
           ⟹ ADD: Role.ServesHTTP, Role.RunsWorkers, Role.RunsSchedulers —
                  backend/cmd/server/roles.go:56-65, :99-109, :112-121 — consulted
                  at the worker-pool start (role.RunsWorkers(),
                  backend/cmd/server/main.go:1181) and every scheduler's start
                  (role.RunsSchedulers(), main.go:871, :1230, :1251, :1275, :1313)

③ WANT: a worker- or scheduler-role instance still passes the Compose healthcheck
         that every service in this deployment is probed by
        └─ need: a listener on every role, including the two that serve no
                 authenticated API — `restart: unless-stopped` plus
                 `wget http://localhost:8080/health` on a role with no listener
                 at all is a permanent, silent restart loop, not a visible crash
           ⟹ ADD: Role.ServesOnlyHealth and router.NewHealthOnly — a separate
                  mux with exactly one route, so the authenticated surface
                  cannot reappear on a worker by a future handler being added to
                  router.New without a nil check
                  backend/cmd/server/roles.go:87-97 (ServesOnlyHealth)
                  backend/internal/interfaces/http/router/health_only.go:29-53
                  backend/cmd/server/main.go:1539-1543 (role.ServesOnlyHealth()
                  branch, mounted in run())
                  deploy/cohost/docker-compose.cohost.yml:280 (api's
                  healthcheck probe; worker's own copy at :352, scheduler's
                  at :422)

④ WANT: N worker-role instances drain the same Redis-backed sync queue without
         each of them running every queued job
        └─ need: exactly one consumer receives each queued item, decided by
                 something other than this plan — because if nothing already
                 arbitrated delivery, worker-role N would need the same kind of
                 lock scheduler-role N gets in ⑥-⑨
           ⟹ ADD (pre-existing, phase 1 — nothing new): BRPOP against the shared
                  queue key. Redis hands each list element to exactly one
                  blocking caller; two workers calling BRPOP on the same key
                  split the stream between them, they do not both receive every
                  item.
                  backend/internal/infrastructure/queue/queue.go:86 (the sync
                  job queue's BRPop call)
                  backend/cmd/server/admin_triggers.go:212 (the admin-trigger
                  queue's BRPop call — same primitive, second queue)
                  ⚠ This is the load-bearing asymmetry the centrepiece below is
                    about: ④ required no ADD in this plan because the
                    arbitration already existed. ⑥ could not reuse it.

⑤ WANT: operator triggers a scheduler run (admin daily-summary or daily-catchup)
         from the api role, where the scheduler objects do not live in-process
        └─ need: a channel from the api process to the scheduler process that
                 does not block the HTTP request on a scheduler instance being up
           ⟹ ADD: publishAdminTrigger (LPUSH via a capped Lua script,
                  adminTriggerPushScript) called from AdminHandler, and
                  adminTriggerConsumer (the same BRPOP primitive as ④) started
                  only when role.RunsSchedulers() && redisClient != nil
                  backend/cmd/server/admin_triggers.go:42 (adminTriggerPublishTimeout),
                  :46 (adminTriggerBlockTimeout), :60-65 (push script),
                  :81-122 (publishAdminTrigger)
                  backend/cmd/server/main.go:1059-1060 (publisher wired into
                  AdminHandler when redisClient != nil), :1313-1321 (consumer
                  built and started only on the scheduler role)
                  ⚠ The response is a job id and a 202, never a count: the
                    count is the one thing a published trigger cannot know
                    (ADR-075).

⑥ WANT: operator runs N scheduler-role instances for failover without N nightly
         syncs, N duplicate daily-summary pushes, or N duplicate FX-rate rows
        └─ need: exactly one of the N scheduler instances actually executing
                 each tick — and unlike ④, there is no consumer-side primitive to
                 arbitrate this: a scheduler's tick is not a message taken off a
                 queue, it is a timer firing independently inside every
                 instance that holds it. Nothing downstream can arbitrate a tick
                 that was never meant to exist in the first place.
           ⟹ ADD: scheduler.LeasedScheduler — wraps one pass of a scheduler's
                  work behind a named Redis lease; only the instance holding the
                  lease runs the work
                  backend/internal/application/scheduler/lease.go:134-165
                  (LeasedScheduler struct)
                  backend/cmd/server/main.go:272-285 (startLeased, the one
                  construction-site wrapper every scheduler goes through)

⑦ WANT: the lease's failover time is not coupled to the slowest scheduler's own
         work interval (24h for audit retention) — a standby should not wait up
         to a day to notice the holder is gone
        └─ need: the lease has its own expiry and its own renewal cadence,
                 independent of how often the wrapped scheduler's work actually
                 runs
           ⟹ ADD: defaultLeaseTTL (90s) and leaseRenewalDivisor (3), producing a
                  30s renewal tick regardless of whether the wrapped scheduler's
                  own interval is 15 minutes or 24 hours
                  backend/internal/application/scheduler/lease.go:112
                  (defaultLeaseTTL), :117 (leaseRenewalDivisor), :188-195
                  (WithLeaseTTL deriving renewInterval from ttl)

⑧ WANT: a standby that just won failover does not sit idle until its own next
         boot-relative tick, which could be up to a full work interval after the
         failover it just absorbed
        └─ need: a pass runs immediately on acquiring the lease, independent of
                 the work ticker's own schedule
           ⟹ ADD: renewOrAcquire pushes to a buffered runNow channel the moment
                  AcquireSweepLease succeeds; workLoop selects on runNow ahead of
                  its own ticker
                  backend/internal/application/scheduler/lease.go:307
                  (holder minted), :321-323 (holder stored, held set true),
                  :331 (the runNow push)
                  backend/internal/application/scheduler/lease.go:336-357
                  (workLoop selecting on runNow and the ticker)

⑨ WANT: a scheduler whose multi-item pass (every partner, every app, every user)
         loses the lease partway through does not keep writing after a new
         holder has already started its own pass
        └─ need: the lease is consulted BETWEEN units of work inside a pass, not
                 only once at the pass's entry
           ⟹ ADD: HoldsLease, read by the wrapped scheduler's own loop body
                  (installed via startLeased's installGate parameter) as well as
                  by runPass's own held check at the top of each pass
                  backend/internal/application/scheduler/lease.go:205
                  (HoldsLease), :365-380 (runPass's held.Load() gate)
                  backend/cmd/server/main.go:272-285 (startLeased installs the
                  gate via installGate(ls.HoldsLease) before Start)

⑩ WANT: a Redis hiccup during a renewal attempt does not make a legitimate
         holder stand down and leave no one active, when no one else actually
         took the lease
        └─ need: "the renewal call errored" and "the renewal call explicitly
                 reported someone else now owns it" to be told apart and handled
                 differently
           ⟹ ADD: renewOrAcquire's two branches — an error from RenewSweepLease
                  logs and keeps the held flag set (retry next interval); a
                  clean `renewed == false` is what clears it
                  backend/internal/application/scheduler/lease.go:290-303

⑪ WANT: today's single-host deployment (ROLE unset, parses to RoleAll, Redis
         absent) keeps working exactly as before this plan, with no lease
         dependency forced onto a configuration that has nothing to exclude
        └─ need: a fallback to each scheduler's own unleased loop when there is
                 no lock manager to lease against
           ⟹ ADD: startLeased's schedulerLocks == nil branch, which calls the
                  scheduler's own fallback() instead of wrapping it, logging a
                  Warn that this is safe for one instance only
                  backend/cmd/server/main.go:272-279

⑫ WANT: a dedicated scheduler-role instance that boots without QUEUE_OWNS_SYNC
         does not pass its health probe and acquire the lease while silently
         never running the nightly catch-up sync it exists to run
        └─ need: that specific misconfiguration refused at boot, not merely
                 logged
           ⟹ ADD: requireSchedulerOwnsSync(role, ownsSync), called in run()
                  before logging is even initialised
                  backend/cmd/server/roles.go:149-165
                  backend/cmd/server/main.go:99 (call site, before
                  logging.Init at :105)

⑬ WANT: N replicas across three roles, plus the one-shot migration job, apply
         the same migrations exactly once and never race migrator.Up() against
         each other at boot
        └─ need: migrations run to completion by exactly one process before any
                 role's replicas start serving, with every replica waiting on
                 that completion rather than each attempting it
           ⟹ ADD: the --migrate-only flag (runMigrateOnly) backing a dedicated
                  one-shot "migrate" Compose service, which every app service
                  depends_on with condition: service_completed_successfully
                  backend/cmd/server/main.go:81-91 (migrateOnly flag short-
                  circuiting run())
                  backend/cmd/server/migrate_only.go:24-57 (runMigrateOnly)
                  deploy/cohost/docker-compose.cohost.yml:123-162 (migrate
                  service, restart: "no"), :240-242 (ledgerguard-api's
                  depends_on migrate: condition: service_completed_successfully)

CONSUMER: deploy/cohost/docker-compose.cohost.yml defines one migrate job and
three role services (ledgerguard-api ROLE=api, worker ROLE=worker, scheduler
ROLE=scheduler — :183, :299, :368), each built from the identical image
(ledgerguard-backend:latest) via image: alone, no build: of its own on
worker/scheduler, and each sized against a stated Postgres connection budget
(:9-20; api=15, worker=10, scheduler=5 DB_MAX_CONNS, planned replica counts
api×2, worker×2, scheduler×1 against max_connections=100).
```

## Why the worker role needed nothing and the scheduler role needed a lease

Both roles run N copies of the same loop against shared Redis state. Only one
of them got new machinery (⑥-⑩) in this plan. The reason is not that workers
are simpler — it is where the arbitration lives.

A worker's unit of work is a **job already sitting in a Redis list**. `BRPOP`
against that list is itself the arbitration: Redis hands each list element to
exactly one blocking caller, so two or ten workers calling `BRPOP` on
`lg:queue:sync` simply split the stream between them (④). Nothing about
running two workers instead of one creates a new job that should not exist —
it only changes who picks up each job that was already going to run. The
mutual-exclusion chain (`mutual-exclusion.md`) picks up from exactly this
point: once a worker has a job, a *different* lock (keyed on appID+syncType,
not on "which worker gets to run at all") stops two workers from rebuilding
the same app concurrently. That chain is about **which worker owns a given
job**; this one is about **whether a tick should produce a job at all**. A
queue consumer can therefore be made safe at N *after the fact*, by adding
instance-unique worker ids (`mutual-exclusion.md` step ②) on top of a delivery
guarantee that was already exclusive.

A scheduler's unit of work is a **timer firing inside the process itself**.
`time.NewTicker(workInterval)` does not consult Redis, a queue, or any other
instance before firing — it is local state, and every instance that
constructs one gets its own copy, ticking on its own clock from its own boot
time. There is no list for a second instance's tick to be excluded from: by
the time ANY arbitration could run, N instances already have N independent
ticks each about to produce N independent passes of "send every user's daily
summary" or "insert today's ECB rate." A scheduler is a **producer**, not a
consumer, and nothing downstream can arbitrate a tick that was never meant to
exist — there is no BRPOP-equivalent primitive to inherit, because there is no
shared queue for the tick to be drawn from. The lease (⑥-⑩) is therefore not a
belated version of ④'s delivery guarantee; it is the thing that has to exist
*upstream*, before the tick is allowed to turn into work at all, precisely
because nothing exists downstream that could have caught it.

## Detail

<details><summary>④ — the two queues this plan's BRPOP covers</summary>

Two Redis lists use the same blocking-pop shape in this codebase: the
pre-existing sync job queue (`queue.go:86`, phase 1) and the admin-trigger
queue this plan's ⑤ adds (`admin_triggers.go:212`). Both are consumer-arbitrated
the same way, which is why ⑤'s admin trigger needed no lease of its own even
though it is new in this plan — it rides the same primitive ④ already
established, not a second instance of ⑥'s problem. The admin trigger's
`adminTriggerConsumer` is still gated to the scheduler role
(`main.go:1313`), but that gate is about WHERE the consumer should exist (the
scheduler objects it calls live only there), not about excluding N consumers
from each other.

</details>

<details><summary>⑥-⑨ — which schedulers actually needed the lease, and which didn't</summary>

`AllLeaseNeeds()` (`backend/internal/application/scheduler/lease.go`) records,
per scheduler, whether running it twice produces a WRONG result or merely a
wasteful one: notification and daily-catchup are wrong (duplicate real
sends; a read-then-write watermark race), fx_rate is wrong for a non-obvious
reason (the primary key includes `observed_at DEFAULT NOW()`, so two inserts
of the "same" rate produce two different rows and `ON CONFLICT DO NOTHING`
never fires), and audit_retention is merely wasteful (an idempotent `DELETE
WHERE`, wrapped for uniformity). All four go through the identical
`LeasedScheduler` wrapper regardless of which category they are in — the
lease does not discriminate between "would be wrong" and "would be wasteful,"
it excludes concurrency for both. See ADR-076 for the full per-scheduler table
and the correction that the notification lease closes the CONCURRENT case
only, not the HANDOVER case (that gap is closed by the separate
`sent_notifications` claim table, not by this chain).

</details>

## The reusable core = 3 pieces

Strip the project's names off and this is a general pattern for splitting one
process into role-scoped replicas:

1. **A role predicate per subsystem**, derived once from a single parsed
   enum and consulted at every construction/startup site that used to run
   unconditionally — not a second ad hoc flag per subsystem, which is how a
   fifth role silently stops gating a sixth subsystem.
2. **A listener on every role**, even the ones with no public API, whenever
   the deployment's own health-probe or restart policy assumes one exists.
   Skipping this on the subset of roles that "don't need HTTP" turns a wiring
   decision into a permanent restart loop that looks like a crash.
3. **A lease, scoped to the work and independent of the work's own interval**,
   for exactly the subset of replicated work that is a PRODUCER rather than a
   CONSUMER of its own trigger — a timer, a poll loop, anything that decides
   on its own to start a pass rather than being handed one by something that
   already arbitrates delivery. Consumer-side replicated work (anything
   pulling from a shared queue) does not need this piece at all, which is the
   discriminating test for whether a given subsystem needs 3 or can skip it:
   ask whether something downstream already decides who gets the next unit of
   work.

## What this does not include

- **Fencing for a scheduler that loses its lease mid-pass.** ⑨'s gate is
  checked between units of work, so a lost lease stops the NEXT unit from
  starting on the old holder — but the unit of work already in flight when
  the lease was lost is not interrupted. This is the same unfenced shape
  `mutual-exclusion.md` describes for the sync lock's own `ExtendLockIfOwner`
  (its ④), recorded there as explicitly out of scope.
- **The notification lease's handover gap.** The lease in ⑥-⑩ closes the
  case of two instances holding the lease at once. It does nothing for a
  clean handover — a new holder starts at `lastCheckedHour == -1` and runs
  immediately (⑧), so a scheduler rolled mid-hour re-sends that hour's
  summary. ADR-076 records this and names the closer: the durable
  `sent_notifications` claim table, which is a different mechanism (a
  per-user-per-hour marker, not a lease) and is out of scope for this chain.
- **Connection-pool sizing math beyond the one comment cited at the
  CONSUMER line.** This chain establishes that the three roles exist as
  separate Compose services with independent `DB_MAX_CONNS`; it does not
  re-derive the arithmetic or argue for the specific numbers chosen.
- **Fairness or ordering across workers draining the same queue (④).** BRPOP
  guarantees each item goes to exactly one caller; it says nothing about
  which caller, or about ordering guarantees beyond LIFO/FIFO list semantics.
  That is `sync-pipeline.md`'s territory, not this chain's.
- **What happens inside a worker once it has a job**, including the
  (appID, syncType) lock, the heartbeat, the steal, and the sweep. That is
  `mutual-exclusion.md` in full; this chain only establishes that workers at
  the queue-delivery level needed no new machinery in this plan.
