package metrics

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
)

// LLener is the one redis.Client method QueueDepthCollector needs. Satisfied
// by *redis.Client directly (go-redis already returns this exact signature),
// and by a fake in tests.
type LLener interface {
	LLen(ctx context.Context, key string) *redis.IntCmd
}

// QueueDepthCollector reports the live length of each configured queue at
// scrape time, labeled "queue" (the map value for that key). It is a
// prometheus.Collector rather than a Gauge updated on a timer: Collect()
// reads redis itself, so the value is never stale between scrapes and there
// is no background goroutine to leak or race against shutdown.
type QueueDepthCollector struct {
	desc   *prometheus.Desc
	reader LLener
	// queues maps a redis list key (e.g. queue.RegularQueueKey) to the
	// "queue" label value reported for it.
	queues map[string]string
}

func newQueueDepthCollector(reader LLener, queues map[string]string) *QueueDepthCollector {
	return &QueueDepthCollector{
		desc: prometheus.NewDesc(
			namespace+"_queue_depth",
			"Current number of jobs waiting in a sync queue.",
			[]string{"queue"},
			nil,
		),
		reader: reader,
		queues: queues,
	}
}

// Describe implements prometheus.Collector.
func (c *QueueDepthCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.desc
}

// Collect implements prometheus.Collector. A key that fails to read (redis
// unreachable at scrape time) is skipped rather than reported as zero —
// zero would be indistinguishable from "actually empty".
func (c *QueueDepthCollector) Collect(ch chan<- prometheus.Metric) {
	if c.reader == nil {
		return
	}
	ctx := context.Background()
	for key, label := range c.queues {
		depth, err := c.reader.LLen(ctx, key).Result()
		if err != nil {
			continue
		}
		ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, float64(depth), label)
	}
}
