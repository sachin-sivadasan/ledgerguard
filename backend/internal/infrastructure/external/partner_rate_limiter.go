package external

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
)

// PartnerRateLimiter is the fleet-wide rate-limiting contract for Shopify
// Partner API calls, keyed by partner organization ID.
//
// Why this exists (task 10, multi-instance phase 2/3): the Shopify Partner
// API rate limiter is keyed by ORG (getLimiterForPartner, below), but the
// sync lock is keyed by APP (queue.LockManager). Two apps belonging to the
// same org are allowed to sync concurrently by design, so with one process
// they share c.limiters[orgID] and respect one budget; with two processes
// they are two private in-memory buckets spending one real Shopify budget.
// A second worker is illegal until every process sharing an org's budget
// waits against the SAME limiter. That limiter lives in Redis, behind this
// interface, so the choice of backing store is invisible to callers.
//
// Decision 7 (rate source is per-call, not baked into the limiter at
// construction): Wait takes only orgID, not a rate — RedisRateLimiter holds
// one fleet-wide rate/burst today, but passes it to the Lua script as
// arguments on every call rather than fixing it in Redis state at bucket
// creation, so a future per-org override table needs no interface change
// and no migration of already-created buckets.
type PartnerRateLimiter interface {
	// Wait blocks until a request for orgID may proceed, ctx is cancelled,
	// or the limiter's backing store fails. A non-nil error means the
	// caller MUST NOT make the request — decision 1 is fail CLOSED: phase 1
	// already made Redis a hard dependency for syncing, and letting
	// requests through unlimited on a Redis error risks the Partner API
	// access the whole product depends on.
	Wait(ctx context.Context, orgID string) error
}

// RateLimitPenalizer is implemented by a PartnerRateLimiter that supports a
// fleet-wide penalty applied when the real Shopify API answers 429 for an
// org (decision 5). It is a separate interface from PartnerRateLimiter,
// rather than a second required method, because a single in-process limiter
// IS the whole fleet and already backs off locally in executeWithRetry
// (Retry-After / exponential backoff) — it has nothing fleet-wide to do.
// Callers type-assert for it rather than requiring it everywhere.
type RateLimitPenalizer interface {
	// Penalize extends the org's shared bucket's penalty window by at least
	// d: every instance waiting on that org, on any process, is blocked for
	// at least d longer. Idempotent/monotonic — calling it twice only ever
	// moves the penalty further out, never back.
	Penalize(ctx context.Context, orgID string, d time.Duration) error
}

const (
	// redisBucketTTL bounds how long an idle org's bucket (and any pending
	// penalty) lives in Redis. Refreshed on every Wait/Penalize call, so an
	// active org's bucket never expires mid-use; an org that stops syncing
	// for an hour simply gets a fresh, full bucket next time (decision 3).
	redisBucketTTL = 1 * time.Hour

	// redisBucketKeyPrefix namespaces the limiter's keys the same way
	// queue.LockManager namespaces its own ("lg:sync:lock:...",
	// "lg:sweep:lease:..."). An empty orgID (decision 6 — executeWithRetry's
	// fallback path, taken by anything through AppHandler) is a valid,
	// intentional suffix: it is the one shared "no org known" bucket, the
	// Redis-backed analogue of the legacy process-global rateLimiter.
	redisBucketKeyPrefix = "lg:ratelimit:partner:"
)

// waitScript is the fleet-wide token bucket (decision 2: burst is
// fleet-global, not per-instance — that is the behavior change that makes a
// Redis-backed limiter mean anything over an in-process one). It uses
// Redis's own clock (TIME) rather than each caller's wall clock, so refill
// math is correct even if two instances' clocks are skewed — every
// evaluation of the script is a single atomic read-modify-write of one
// Redis key, so there is no cross-instance race on the refill arithmetic.
//
// KEYS[1] = bucket key
// ARGV[1] = max tokens (burst), decision 7: supplied per call
// ARGV[2] = refill rate, tokens/sec, decision 7: supplied per call
// ARGV[3] = bucket TTL in seconds
//
// Returns (as a string, parsed by the Go side): "0" if a token was consumed
// and the caller may proceed now, or the number of seconds the caller must
// wait before a token WILL be available — decision 4: a precise wait-until,
// not a poll interval, so the caller can sleep once instead of round-tripping
// to Redis every ~333ms per blocked goroutine.
//
// Decision 3: a bucket born now (HMGET finds nothing) starts FULL at max
// tokens, not empty — up to `burst` immediate requests per org per key birth.
//
// Decision 5: a pending fleet-wide 429 penalty (set by penalizeScript) is
// honored here even when ordinary refill would otherwise allow a token
// through — the script reports at least `penalty_until - now` in that case,
// without consuming a token, so the penalty actually withholds requests
// rather than just resetting the bucket.
var waitScript = redis.NewScript(`
local key = KEYS[1]
local max_tokens = tonumber(ARGV[1])
local refill_rate = tonumber(ARGV[2])
local ttl = tonumber(ARGV[3])

local t = redis.call('TIME')
local now = tonumber(t[1]) + tonumber(t[2]) / 1000000

local data = redis.call('HMGET', key, 'tokens', 'ts', 'penalty_until')
local tokens
if data[1] == false then
	tokens = max_tokens
else
	tokens = tonumber(data[1])
	local ts = tonumber(data[2])
	local elapsed = now - ts
	if elapsed > 0 then
		tokens = tokens + elapsed * refill_rate
		if tokens > max_tokens then
			tokens = max_tokens
		end
	end
end

local penalty_until = tonumber(data[3])
if penalty_until == nil then
	penalty_until = 0
end

if penalty_until > now then
	redis.call('HSET', key, 'tokens', tostring(tokens), 'ts', tostring(now))
	redis.call('EXPIRE', key, ttl)
	return tostring(penalty_until - now)
end

if tokens >= 1 then
	tokens = tokens - 1
	redis.call('HSET', key, 'tokens', tostring(tokens), 'ts', tostring(now))
	redis.call('EXPIRE', key, ttl)
	return "0"
end

local wait = (1 - tokens) / refill_rate
redis.call('HSET', key, 'tokens', tostring(tokens), 'ts', tostring(now))
redis.call('EXPIRE', key, ttl)
return tostring(wait)
`)

// penalizeScript implements decision 5's fleet-wide 429 feedback: it moves
// the bucket's penalty_until forward by at least d, atomically, so every
// instance sharing the bucket (not just the one that saw the 429) is held
// back. Without this a Redis-backed bucket is just a token bucket that
// happens to live in Redis, not a distributed limiter that reacts to what
// Shopify itself says.
//
// KEYS[1] = bucket key
// ARGV[1] = penalty duration in seconds
// ARGV[2] = bucket TTL in seconds
var penalizeScript = redis.NewScript(`
local key = KEYS[1]
local extra = tonumber(ARGV[1])
local ttl = tonumber(ARGV[2])

local t = redis.call('TIME')
local now = tonumber(t[1]) + tonumber(t[2]) / 1000000

local cur = tonumber(redis.call('HGET', key, 'penalty_until'))
if cur == nil then
	cur = 0
end

local new_val = now + extra
if new_val > cur then
	redis.call('HSET', key, 'penalty_until', tostring(new_val))
end
redis.call('EXPIRE', key, ttl)
return "OK"
`)

// RedisRateLimiter is the fleet-wide PartnerRateLimiter: every backend
// instance (any role, any count) pointed at the same Redis shares one bucket
// per partner org, closing the gap described on PartnerRateLimiter.
type RedisRateLimiter struct {
	client            *redis.Client
	requestsPerSecond float64
	burstSize         int
	// waitMetric, when set, is the SAME *prometheus.CounterVec
	// (WithRateLimitWaitMetric's "partner_api_rate_limit_wait_seconds_total",
	// labeled "partner_org_id") that the in-process tokenBucket already
	// reports to, so the series stays continuous across this change instead
	// of resetting to a new one under a new name.
	waitMetric *prometheus.CounterVec
}

// RedisRateLimiterOption configures a RedisRateLimiter.
type RedisRateLimiterOption func(*RedisRateLimiter)

// WithRedisRateLimiterMetric attaches the blocked-time counter. Pass the
// SAME CounterVec given to external.WithRateLimitWaitMetric so the metric
// stays continuous when switching from the in-process limiter to this one.
func WithRedisRateLimiterMetric(c *prometheus.CounterVec) RedisRateLimiterOption {
	return func(r *RedisRateLimiter) { r.waitMetric = c }
}

// NewRedisRateLimiter creates a fleet-wide limiter backed by client, at
// requestsPerSecond with the given burst (decision 8: GraphQL — the bucket
// decrements by 1 per HTTP request, the same unit the pre-existing
// in-process tokenBucket used; it does not read or account for Shopify's
// per-query GraphQL "cost" points, because nothing in this codebase tracks
// that today).
func NewRedisRateLimiter(client *redis.Client, requestsPerSecond float64, burstSize int, opts ...RedisRateLimiterOption) *RedisRateLimiter {
	if burstSize < 1 {
		burstSize = 1
	}
	r := &RedisRateLimiter{
		client:            client,
		requestsPerSecond: requestsPerSecond,
		burstSize:         burstSize,
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

func (r *RedisRateLimiter) bucketKey(orgID string) string {
	return redisBucketKeyPrefix + orgID
}

// waitCounterFor mirrors ShopifyPartnerClient.waitCounterFor: same "unknown"
// fallback for an empty org, so the label set does not fork between the two
// limiter implementations.
func (r *RedisRateLimiter) waitCounterFor(orgID string) prometheus.Counter {
	if r.waitMetric == nil {
		return nil
	}
	label := orgID
	if label == "" {
		label = "unknown"
	}
	return r.waitMetric.WithLabelValues(label)
}

// Wait implements PartnerRateLimiter. It never polls: waitScript returns a
// precise wait-until, so the common case is one Redis round trip plus (if
// blocked) exactly one sleep and one more round trip to confirm — not a
// fixed-interval poll loop. A second round trip can recur if another
// instance sharing the bucket wins the race for the token that just became
// available; that is expected fleet contention, not a bug, and is itself the
// proof that the budget is actually shared.
func (r *RedisRateLimiter) Wait(ctx context.Context, orgID string) error {
	start := time.Now()
	blocked := false
	defer func() {
		if !blocked {
			return
		}
		if c := r.waitCounterFor(orgID); c != nil {
			c.Add(time.Since(start).Seconds())
		}
	}()

	key := r.bucketKey(orgID)
	for {
		res, err := waitScript.Run(ctx, r.client, []string{key},
			r.burstSize, r.requestsPerSecond, int(redisBucketTTL.Seconds())).Result()
		if err != nil {
			// Decision 1: fail CLOSED — a Redis error must never let the
			// request through unlimited.
			return fmt.Errorf("partner rate limiter: redis wait failed: %w", err)
		}

		waitSecs, perr := parseLuaFloat(res)
		if perr != nil {
			return fmt.Errorf("partner rate limiter: unexpected wait reply %v: %w", res, perr)
		}
		if waitSecs <= 0 {
			return nil
		}

		blocked = true
		d := time.Duration(waitSecs * float64(time.Second))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
}

// Penalize implements RateLimitPenalizer.
func (r *RedisRateLimiter) Penalize(ctx context.Context, orgID string, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	key := r.bucketKey(orgID)
	if _, err := penalizeScript.Run(ctx, r.client, []string{key}, d.Seconds(), int(redisBucketTTL.Seconds())).Result(); err != nil {
		return fmt.Errorf("partner rate limiter: redis penalize failed: %w", err)
	}
	return nil
}

func parseLuaFloat(v interface{}) (float64, error) {
	switch s := v.(type) {
	case string:
		return strconv.ParseFloat(s, 64)
	case int64:
		return float64(s), nil
	default:
		return 0, fmt.Errorf("unsupported reply type %T", v)
	}
}

// legacyInProcessLimiter adapts ShopifyPartnerClient's pre-existing per-org
// in-memory tokenBucket map (kept so ROLE=all, local dev, and every
// deployment with no Redis still works) to PartnerRateLimiter, so
// executeWithRetry has exactly one call site regardless of which backing
// store is in play.
type legacyInProcessLimiter struct {
	c *ShopifyPartnerClient
}

func (l *legacyInProcessLimiter) Wait(ctx context.Context, orgID string) error {
	var tb *tokenBucket
	if orgID != "" && l.c.limiters != nil {
		tb = l.c.getLimiterForPartner(orgID)
	} else {
		// Decision 6: empty org falls back to the process-global limiter.
		tb = l.c.rateLimiter
		if tb != nil {
			tb.setWaitRecorder(l.c.waitCounterFor(""))
		}
	}
	if tb == nil {
		// Matches the pre-existing behavior for a zero-value
		// ShopifyPartnerClient (no rate limiter configured at all) —
		// many existing tests construct the struct literal directly.
		return nil
	}
	return tb.wait(ctx)
}

// Penalize is a no-op: a single process IS the whole fleet here, and
// executeWithRetry already backs off locally (Retry-After / exponential
// backoff) without touching the bucket. Implementing RateLimitPenalizer
// lets executeWithRetry treat both limiter kinds uniformly via one type
// assertion instead of branching on which concrete type it holds.
func (l *legacyInProcessLimiter) Penalize(ctx context.Context, orgID string, d time.Duration) error {
	return nil
}
