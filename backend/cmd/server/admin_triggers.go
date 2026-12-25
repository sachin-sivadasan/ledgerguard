package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
)

// Operator-initiated scheduler runs, across the role split.
//
// POST /api/v1/admin/notifications/daily-summary and
// POST /api/v1/admin/sync/daily-catchup used to call RunForHour / RunOnce
// in-process and return their counts. That only works while one process runs
// both the admin API and the schedulers. With ROLE=api serving /admin and
// ROLE=scheduler running the schedulers, those handles are nil in the process
// the operator is talking to, so the endpoints would answer 503 forever.
//
// The trigger is therefore published to Redis and consumed by the scheduler
// role. Two consequences worth stating, because both are deliberate:
//
//   - Publishing does not block on a consumer. LPUSH returns whether or not a
//     scheduler role is running, which is why the request can answer 202
//     promptly even on a deployment with no scheduler at all. The list is
//     bounded (queue.AdminTriggerQueueMaxDepth) precisely because of that, and
//     a publish at the cap is REFUSED (503) rather than made room for — see
//     adminTriggerPushScript.
//   - The response carries a job id, not a count. The count was the one thing a
//     published trigger cannot know, and returning a zero for it would have
//     been an invented number presented as a result.

// adminTriggerPublishTimeout bounds the Redis write so a wedged Redis cannot
// hold an admin HTTP request open to the server's 15s WriteTimeout.
const adminTriggerPublishTimeout = 3 * time.Second

// adminTriggerBlockTimeout is how long the consumer blocks on BRPOP before
// looping. It bounds how long Stop() takes to be noticed.
const adminTriggerBlockTimeout = 5 * time.Second

// adminTriggerPushScript enqueues a trigger only if the queue is below its cap,
// atomically, and reports which happened.
//
// This replaced an LPUSH + LTRIM pair, which was wrong twice over. LTRIM
// returns OK rather than a count, and nothing read LLEN first, so a drop was
// completely silent. Worse, LPUSH prepends and the consumer BRPOPs the tail, so
// `LTRIM 0 max-1` discarded the OLDEST entries — on a backlogged scheduler the
// entry dropped was the next one due to run, and the operator had already been
// told 202 with a job id. "Accepted, then silently discarded, starting with the
// one about to execute" is the worst available behaviour.
//
// Refusing at the cap means nothing is ever dropped, so there is nothing to
// report after the fact: the caller is told at the time, with a 503.
var adminTriggerPushScript = redis.NewScript(`
local depth = redis.call('LLEN', KEYS[1])
if depth >= tonumber(ARGV[2]) then
  return depth
end
redis.call('LPUSH', KEYS[1], ARGV[1])
return -1
`)

// adminTrigger is the wire payload. Field names match the queue package's
// SyncJobPayload conventions (snake_case JSON, an explicit enqueued_at).
type adminTrigger struct {
	JobID      string         `json:"job_id"`
	Kind       string         `json:"kind"`
	Params     map[string]any `json:"params,omitempty"`
	EnqueuedAt time.Time      `json:"enqueued_at"`
}

// publishAdminTrigger pushes an operator-initiated scheduler run onto the
// admin trigger queue and returns the id the operator can follow it by.
//
// It never waits for a consumer. See the file comment.
func publishAdminTrigger(ctx context.Context, rdb *redis.Client, kind string,
	params map[string]any) (string, error) {

	if rdb == nil {
		return "", fmt.Errorf("admin trigger %q not published: no redis client", kind)
	}

	trigger := adminTrigger{
		JobID:      uuid.NewString(),
		Kind:       kind,
		Params:     params,
		EnqueuedAt: time.Now().UTC(),
	}
	data, err := json.Marshal(trigger)
	if err != nil {
		return "", fmt.Errorf("marshal admin trigger: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, adminTriggerPublishTimeout)
	defer cancel()

	depth, err := adminTriggerPushScript.Run(ctx, rdb,
		[]string{queue.AdminTriggerQueueKey},
		data, queue.AdminTriggerQueueMaxDepth).Int64()
	if err != nil {
		return "", fmt.Errorf("enqueue admin trigger to %s: %w", queue.AdminTriggerQueueKey, err)
	}
	if depth >= 0 {
		// At the cap. Nothing was enqueued and nothing was dropped; say so
		// loudly here as well as in the response, because a full trigger queue
		// means the scheduler role is not draining it.
		logging.FromContext(ctx).Error("admin trigger refused: queue is full",
			zap.String("kind", kind), zap.String("job_id", trigger.JobID),
			zap.Int64("depth", depth), zap.Int("max_depth", queue.AdminTriggerQueueMaxDepth),
			zap.String("likely_cause", "no scheduler role is consuming "+queue.AdminTriggerQueueKey))
		return "", fmt.Errorf("%w: %d queued, cap %d",
			handler.ErrAdminTriggerQueueFull, depth, queue.AdminTriggerQueueMaxDepth)
	}

	return trigger.JobID, nil
}

// redisAdminTriggerPublisher adapts publishAdminTrigger to the narrow
// interface the admin handler depends on.
type redisAdminTriggerPublisher struct {
	rdb *redis.Client
}

func (p redisAdminTriggerPublisher) PublishAdminTrigger(ctx context.Context, kind string,
	params map[string]any) (string, error) {
	return publishAdminTrigger(ctx, p.rdb, kind, params)
}

// dailySummaryRunner is scheduler.NotificationScheduler's trigger entry point.
// Narrow interfaces rather than the concrete schedulers: the consumer is the
// thing under test here, and a *NotificationScheduler needs five repositories
// to construct.
type dailySummaryRunner interface {
	RunForHour(ctx context.Context, hour int, force bool) int
}

// dailyCatchupRunner is scheduler.DailyCatchupScheduler's trigger entry point.
type dailyCatchupRunner interface {
	RunOnce(ctx context.Context, lookbackDays int) int
}

// adminTriggerConsumer drains the admin trigger queue and runs the named
// scheduler. Only the scheduler role starts one.
type adminTriggerConsumer struct {
	rdb     *redis.Client
	summary dailySummaryRunner
	catchup dailyCatchupRunner
	stopCh  chan struct{}
}

func newAdminTriggerConsumer(rdb *redis.Client) *adminTriggerConsumer {
	return &adminTriggerConsumer{rdb: rdb, stopCh: make(chan struct{})}
}

// WithDailySummary supplies the notification scheduler.
//
// The caller nil-checks the CONCRETE pointer before calling this: a nil
// *NotificationScheduler boxed into dailySummaryRunner is a non-nil interface
// holding a nil pointer, so `c.summary != nil` in handle() would be true and
// the call would panic — the same trap appendDrain documents in main.go.
func (c *adminTriggerConsumer) WithDailySummary(r dailySummaryRunner) *adminTriggerConsumer {
	c.summary = r
	return c
}

// WithDailyCatchup supplies the daily catch-up scheduler. Same nil-check rule.
func (c *adminTriggerConsumer) WithDailyCatchup(r dailyCatchupRunner) *adminTriggerConsumer {
	c.catchup = r
	return c
}

// Start begins draining the queue in the background.
func (c *adminTriggerConsumer) Start(ctx context.Context) {
	go func() {
		for {
			select {
			case <-c.stopCh:
				return
			case <-ctx.Done():
				return
			default:
			}

			// Recovered PER TRIGGER, not around the loop: a top-level recover
			// would end admin triggers for the lifetime of the process after
			// one bad payload, and nothing would say so again.
			func() {
				defer logging.Recover(ctx, "admin-trigger-consumer")
				c.drainOnce(ctx)
			}()
		}
	}()
}

// Stop ends the drain loop. It returns without waiting for an in-flight
// trigger: the schedulers it calls have their own Stop, and the shutdown
// sequence drains those.
func (c *adminTriggerConsumer) Stop() {
	close(c.stopCh)
}

// drainOnce blocks for one trigger and handles it. Exposed separately from
// Start so the loop body is testable without a goroutine.
func (c *adminTriggerConsumer) drainOnce(ctx context.Context) {
	result, err := c.rdb.BRPop(ctx, adminTriggerBlockTimeout, queue.AdminTriggerQueueKey).Result()
	if err != nil {
		if err == redis.Nil || ctx.Err() != nil {
			return // idle timeout, or we are shutting down
		}
		logging.FromContext(ctx).Error("admin trigger dequeue failed", zap.Error(err))
		// Back off rather than spinning on a broken Redis.
		select {
		case <-time.After(adminTriggerBlockTimeout):
		case <-c.stopCh:
		case <-ctx.Done():
		}
		return
	}
	if len(result) < 2 {
		return
	}

	var trigger adminTrigger
	if err := json.Unmarshal([]byte(result[1]), &trigger); err != nil {
		logging.FromContext(ctx).Error("admin trigger payload is not readable — dropped",
			zap.String("raw", result[1]), zap.Error(err))
		return
	}

	c.handle(ctx, trigger)
}

// handle runs the scheduler the trigger names.
func (c *adminTriggerConsumer) handle(ctx context.Context, t adminTrigger) {
	log := logging.FromContext(ctx).With(
		zap.String("job_id", t.JobID), zap.String("kind", t.Kind))

	switch t.Kind {
	case handler.AdminTriggerKindDailySummary:
		if c.summary == nil {
			log.Error("admin trigger dropped: no notification scheduler in this process")
			return
		}
		hour := intParam(t.Params, "hour", time.Now().UTC().Hour())
		force := boolParam(t.Params, "force", false)
		n := c.summary.RunForHour(ctx, hour, force)
		log.Info("admin trigger ran", zap.Int("hour", hour), zap.Bool("force", force), zap.Int("users_notified", n))

	case handler.AdminTriggerKindDailyCatchup:
		if c.catchup == nil {
			log.Error("admin trigger dropped: no daily catchup scheduler in this process")
			return
		}
		lookback := intParam(t.Params, "lookback_days", 2)
		n := c.catchup.RunOnce(ctx, lookback)
		log.Info("admin trigger ran", zap.Int("lookback_days", lookback), zap.Int("jobs_enqueued", n))

	default:
		// Logged, not ignored: an unknown kind means the publisher and the
		// consumer disagree about the protocol, which is worth finding before
		// the next release rather than after.
		log.Error("admin trigger dropped: unknown kind")
	}
}

// intParam reads an integer parameter from a JSON round-tripped map, where an
// int published by the handler arrives as a float64. A missing or
// unrecognisable value falls back to def — the same default the handler
// applies, so the two cannot disagree about what "unspecified" means.
func intParam(params map[string]any, key string, def int) int {
	v, ok := params[key]
	if !ok {
		return def
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	}
	return def
}

// boolParam reads a boolean parameter from a JSON round-tripped map. Unlike
// intParam's float64 case, a Go bool marshalled to JSON and unmarshalled back
// into map[string]any stays a bool, so there is no numeric-widening trap here
// — only the "missing or wrong type" default to handle.
func boolParam(params map[string]any, key string, def bool) bool {
	v, ok := params[key]
	if !ok {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}
