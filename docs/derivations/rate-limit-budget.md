# The Partner API rate-limit budget

Verified against ledgerguard `201b20f` (2026-12-26).

This chain explains why the Shopify Partner API rate limiter moved from a
private bucket per process to one bucket per partner org shared over Redis,
and why that move forced `childWaitTimeout` — the bound a `full_sync` parent
waits on its own children before giving up on them — to be re-derived rather
than left alone. Read the centrepiece first if you only read one section: it
is the one proportional relationship the whole chain turns on.

```
① WANT: an operator scales the `worker` role to more than one replica for
         throughput or failover, without two processes each granting a FULL
         Partner API budget against the ONE real Shopify quota their shared
         org actually has
        └─ need: every process holding a subscription of the same partner org
                 waits against the SAME budget, not a private in-process one
                 — the sync lock is keyed by APP (queue.LockManager), so two
                 apps of one org are already allowed to sync concurrently BY
                 DESIGN; only the limiter stood between that and two
                 processes each thinking they alone own the org's quota
           ⟹ ADD: PartnerRateLimiter (Wait(ctx, orgID) error) and
                  RedisRateLimiter, one Redis hash per org
                  (lg:ratelimit:partner:<orgID>), read and written by every
                  instance's Wait through one atomic Lua script
                  backend/internal/infrastructure/external/partner_rate_limiter.go:30-41
                  (interface), :68-70 (redisBucketKeyPrefix), :211-224
                  (NewRedisRateLimiter)
                  ⚠ legacyInProcessLimiter (same file, :323-360) is NOT
                    deleted — ROLE=all / local dev / no Redis configured
                    keeps the old per-process bucket unchanged, which is also
                    why a second worker is illegal specifically WHEN Redis is
                    configured, not universally.

② WANT: the shared bucket's refill math stays correct even though two
         instances' wall clocks can be skewed
        └─ need: one clock, consulted inside the same atomic operation that
                 reads and writes the bucket, rather than each caller's own
                 wall clock
           ⟹ ADD: waitScript calls Redis's own TIME command before computing
                  elapsed/refill, inside the same Lua script that reads and
                  writes the hash
                  backend/internal/infrastructure/external/partner_rate_limiter.go:104-105
                  (TIME call inside waitScript)

③ WANT: a caller blocked on a contended bucket does not round-trip to Redis
         on a tight poll loop, multiplying load on Redis by however many
         goroutines across the fleet are waiting on the same org
        └─ need: the exact wait-until computed once, so the caller can sleep
                 a single precise duration instead of polling
           ⟹ ADD: waitScript returns the number of seconds still owed as a
                  string; RedisRateLimiter.Wait sleeps that long (honoring
                  ctx.Done()) and then re-evaluates once more in a loop —
                  decision 4 in ADR-079
                  backend/internal/infrastructure/external/partner_rate_limiter.go:251-289
                  (Wait), :137-140 (waitScript's wait-seconds return line)
                  ⚠ A second round trip only recurs under genuine
                    cross-instance contention for the token that just became
                    available — the shared budget working as intended, not a
                    retry storm.

④ WANT: a real 429 from Shopify holds back EVERY instance sharing that org's
         bucket, not just the one process whose request happened to draw it
        └─ need: the 429 signal written into the shared bucket itself, so a
                 process that never saw the 429 still blocks
           ⟹ ADD: penalizeScript extends the bucket's penalty_until
                  monotonically; waitScript checks penalty_until before
                  granting a token even when ordinary refill would otherwise
                  allow one through; executeWithRetry's 429 branch calls
                  Penalize with Shopify's Retry-After (or BaseBackoff if
                  absent) — decision 5
                  backend/internal/infrastructure/external/partner_rate_limiter.go:160-176
                  (penalizeScript), :130-134 (waitScript's penalty check)
                  backend/internal/infrastructure/external/shopify_partner_client.go:371-392
                  (executeWithRetry's Penalize call site)

⑤ WANT: a Redis outage during a sync does not quietly let every call through
         unlimited and put the whole product's Partner API access at risk
        └─ need: a Wait failure propagate as a hard error the caller cannot
                 route around
           ⟹ ADD: RedisRateLimiter.Wait returns the Redis error verbatim
                  (wrapped) on any script failure; executeWithRetry aborts
                  the whole request on any non-nil Wait error — decision 1,
                  fail CLOSED
                  backend/internal/infrastructure/external/partner_rate_limiter.go:267-271
                  backend/internal/infrastructure/external/shopify_partner_client.go:326-328

⑥ WANT: know WHICH caller actually draws this budget down hardest during a
         sync, before sizing anything downstream of the budget
        └─ need: the long pole of a full_sync wave identified from the code,
                 not assumed
           ⟹ ADD (pre-existing, not new in this chain): status_sync's wave
                  makes one Partner API call per subscription, SERIALLY —
                  the loop that spends the budget one token at a time for
                  the whole length of an app's subscription list
                  backend/internal/infrastructure/queue/processors/status_processor.go:98
                  (FetchAppEvents call site, inside the per-subscription loop)

⑦ WANT: scaling `worker` to N does not make the full_sync ORCHESTRATOR
         (the parent job, not the limiter) abandon a wave that is merely
         queued behind other apps of the same org on the shared budget —
         correctness-safe concurrency should not look like a stuck job
        └─ need: childWaitTimeout, the bound waitForChildren gives up at
                 (ADR-060), sized against the budget's WORST case under the
                 fleet, not against the old per-process assumption it was
                 set against before ① existed
           ⟹ ADD: the re-derivation — fullSyncWorkersPerInstance (1) *
                  plannedInstances (3) = maxConcurrentWavesPerOrg (3);
                  singleAppWaveDurationAtN1 (40m, UNMEASURED — see centrepiece
                  below) * maxConcurrentWavesPerOrg = worstCaseContendedWave-
                  Duration (2h); * waitMarginFactor (3, preserving the OLD
                  value's own margin) = childWaitTimeout (6h) — ADR-080
                  backend/internal/infrastructure/queue/processors/full_sync_processor.go:34-151
                  (the whole constant block and its derivation comment)
                  DECISIONS.md ADR-080 (same arithmetic, same file)

⑧ WANT: whoever next changes the rate (SHOPIFY_RATE_LIMIT_RPS), the worker
         count (QUEUE_FULL_SYNC_WORKERS), or the fleet size has the
         arithmetic and its failure modes in the SAME place as the number,
         not scattered across a spec, a report and an ADR that can drift
        └─ need: the derivation and its stated invalidation conditions live
                 on the constant itself, not only in prose elsewhere
           ⟹ ADD: the "what makes this number wrong" list inside the same
                  comment block as childWaitTimeout — five named conditions,
                  each one a re-derivation trigger, not a redesign
                  backend/internal/infrastructure/queue/processors/full_sync_processor.go:116-138

CONSUMER: FullSyncProcessor.childTimeout() returns childWaitTimeout (overridable
only by a test via SetChildTimeout); waitForChildren uses it as the wall-clock
bound before treating an in-flight wave's children as abandoned.
backend/internal/infrastructure/queue/processors/full_sync_processor.go:200-205
(childTimeout), :457-458 (waitForChildren's doc comment), ADR-060 (abandonment
semantics this bound enforces).
```

## Why 40 minutes was the wrong number to trust, and the arithmetic is still the right arithmetic

`singleAppWaveDurationAtN1` — the baseline every downstream number in step ⑦
multiplies — has never been measured. Its only source is one illustrative
sentence in `docs/superpowers/specs/2026-12-25-multi-instance-architecture-design.md:187`
("a wave that took 40 minutes at N=1 can exceed 2h at N=3"), written to show
the SHAPE of the problem the fleet-wide bucket creates, with no benchmark,
log or profile behind it. The number then travelled spec → task-10 report →
ADR-080 → the code comment, acquiring the word "observed" along the way —
that word was never true, and `full_sync_processor.go`'s own comment
(`:67-69`) now says so and names the correction date (2026-12-26).

That does not make the arithmetic wrong. `maxConcurrentWavesPerOrg` (3) is a
real ceiling — `fullSyncWorkersPerInstance * plannedInstances`, the worker
pool's own hard cap on how many full_sync jobs can be RUNNING at once
fleet-wide — and `worstCaseContendedWaveDuration = singleAppWaveDurationAtN1
* maxConcurrentWavesPerOrg` is a real multiplication of whatever the
baseline turns out to be. What is unverified is the one input everything
else scales linearly with. If the true baseline is 10 minutes, the derived
`childWaitTimeout` should be 1.5h, not 6h; if it is 90 minutes, it should be
13.5h. `6h` is deliberately sized to fail SAFE against an unmeasured number
— generous enough not to abandon a healthy wave — not a value anyone should
treat as tight. **The runbook this task also produces
(`deploy/cohost/README.md` → "Scaling runbook: Task 13 steps 1–3") exists
to replace this one input with a real reading**, via
`metrics.Registry.FullSyncDuration` (task 8), the first time a nightly
under fleet contention is actually observed.

## Detail

<details><summary>① — the asymmetry between the lock (per-app) and the limiter (per-org)</summary>

The sync lock (`queue.LockManager`, keyed `(app_id, sync_type)`) and the rate
limiter (keyed by partner org) answer different questions on purpose: the
lock stops ONE app's own sync from running twice at once; the limiter
protects a quota Shopify grants per PARTNER ORGANIZATION, which can own many
apps. Two apps of the same org syncing concurrently is correct and intended
— `mutual-exclusion.md` covers the lock's own guarantees and does not
overlap with this chain. What is NOT intended is two processes each
believing they alone hold the org's quota, which is exactly what a private
in-process bucket per process does the moment there is more than one
process. This chain is about closing that gap, not about the lock.

</details>

<details><summary>⑥ — why status_sync and not event_sync or store_sync</summary>

`full_sync` runs three waves (`sync-pipeline.md`); `status_sync` is a Wave 2
child that makes one Partner API call per subscription, serially
(`status_processor.go:98`, inside a loop over the app's subscriptions). That
makes it the wave whose duration scales with an app's subscription COUNT,
not a fixed number of calls — the long pole `childWaitTimeout` is sized
against. If `event_sync` or `store_sync` ever also make one Partner API call
per subscription, step ⑦'s arithmetic undercounts, which is why this is
listed explicitly among the five re-derivation triggers on the constant
itself (`full_sync_processor.go:131-133`).

</details>

<details><summary>⑦ — `childWaitTimeout` and `queue.lockTTL` were equal by coincidence, and stay unequal on purpose</summary>

Both constants happened to be `2 * time.Hour` before ADR-080, but they
answer different questions: `lockTTL` bounds how stale a CRASHED worker's
lock may get before crash recovery reclaims it, and a live worker's
heartbeat renews it every `lockExtensionInterval` regardless of how long the
job's own work takes — so `lockTTL` was never actually coupled to wave
duration, even before this chain existed. `childWaitTimeout` bounds how long
THIS orchestrator waits on ITS OWN children, which the fleet-wide limiter's
contention does affect. ADR-080 decision 2 keeps them unequal and documents
the coincidence at both constants so a future reader does not "fix" them
back into equality.

</details>

## The reusable core = 3 pieces

Strip the project's names off and this is a general pattern for sharing a
third-party rate budget across N replicas of a worker that used to assume it
owned the budget alone:

1. **One shared bucket, arbitrated by one atomic script against one shared
   clock** — not a bucket per instance, and not refill math computed from
   each caller's own wall clock, which drifts across instances and makes
   "how much is left" a question with no single right answer.
2. **A precise wait-until returned once, not a poll loop** — the shared
   store already knows exactly how long a blocked caller must wait; handing
   that number back lets the caller sleep once, so N instances contending
   for one budget do not turn into N times the round trips to the store that
   arbitrates it.
3. **A downstream timeout re-derived against the SAME concurrency ceiling
   that now contends for the budget** — moving a budget from private to
   shared changes what "this is taking a long time" means for anything that
   waits on work drawing from it; a timeout set before the budget became
   shared is sized against an assumption the move just broke, and silently
   wrong until someone re-runs the arithmetic.

## What this does not include

- **Fencing or any other steal-path correctness.** Out of scope for this
  task's own brief; see `mutual-exclusion.md` for what the lock chain does
  and does not cover.
- **GraphQL cost-based accounting.** The bucket decrements by 1 per HTTP
  request, not by Shopify's per-query GraphQL cost points (ADR-079 decision
  8) — nothing in this codebase reads or tracks that cost today.
- **A per-org rate override table.** ADR-079 decision 7 makes this cheap to
  add later (the rate is passed per-call, not baked into the bucket at
  creation) but no such table exists.
- **Making `childWaitTimeout` read config at runtime.** It is a hand-derived
  Go constant; it does not recompute itself if `SHOPIFY_RATE_LIMIT_RPS`, the
  worker count, or the planned fleet size changes. Filed to `future.md`.
- **Confirming the 40-minute baseline, or replacing it with a measured one.**
  That is the runbook's job (`deploy/cohost/README.md`), not this
  document's — this chain only explains why the input matters and what it
  multiplies into.
