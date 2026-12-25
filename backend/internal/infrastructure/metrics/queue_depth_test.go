package metrics

import (
	"context"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/redis/go-redis/v9"
)

func newTestRedis(t *testing.T) *redis.Client {
	t.Helper()
	mr := miniredis.RunT(t)
	return redis.NewClient(&redis.Options{Addr: mr.Addr()})
}

// collectQueueDepth drives the Collector exactly as promhttp would at scrape
// time (Collect into a channel) and returns the "queue" label -> value map
// it actually emitted, so the test discovers behaviour by exercising the
// real Collect path rather than reading internal fields.
func collectQueueDepth(t *testing.T, c *QueueDepthCollector) map[string]float64 {
	t.Helper()
	ch := make(chan prometheus.Metric, 16)
	c.Collect(ch)
	close(ch)

	out := map[string]float64{}
	for m := range ch {
		var pb dto.Metric
		if err := m.Write(&pb); err != nil {
			t.Fatalf("Write: %v", err)
		}
		label := ""
		for _, l := range pb.GetLabel() {
			if l.GetName() == "queue" {
				label = l.GetValue()
			}
		}
		out[label] = pb.GetGauge().GetValue()
	}
	return out
}

// "Queue depth per role": the collector must report each queue's CURRENT
// length at scrape time, discovered from redis itself — not a cached or
// zero-defaulted value — and must label it with the caller-supplied name,
// not the raw redis key.
func TestQueueDepthCollector_ReportsLiveLengthPerQueue(t *testing.T) {
	client := newTestRedis(t)
	ctx := context.Background()

	if err := client.RPush(ctx, "lg:sync:queue", "a", "b", "c").Err(); err != nil {
		t.Fatalf("seed regular queue: %v", err)
	}
	if err := client.RPush(ctx, "lg:sync:queue:full", "x").Err(); err != nil {
		t.Fatalf("seed full_sync queue: %v", err)
	}

	collector := newQueueDepthCollector(client, map[string]string{
		"lg:sync:queue":      "regular",
		"lg:sync:queue:full": "full_sync",
	})

	got := collectQueueDepth(t, collector)
	if len(got) == 0 {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: Collect() emitted no metrics at all for two seeded, non-empty queues")
	}
	if got["regular"] != 3 {
		t.Fatalf("queue=regular depth = %v, want 3 (seeded 3 entries)", got["regular"])
	}
	if got["full_sync"] != 1 {
		t.Fatalf("queue=full_sync depth = %v, want 1", got["full_sync"])
	}

	// The depth must track redis live, not a value captured at construction
	// — Collect() must be called again to see the change, with no caching
	// in between.
	if err := client.RPush(ctx, "lg:sync:queue", "d").Err(); err != nil {
		t.Fatalf("push: %v", err)
	}
	gotAfter := collectQueueDepth(t, collector)
	if gotAfter["regular"] != 4 {
		t.Fatalf("queue=regular depth after a second push = %v, want 4 — collector is stale, not reading redis at scrape time", gotAfter["regular"])
	}
}

// An empty queue must report 0, not be silently omitted — a report's
// absence from a dashboard looks identical to "no data available", which is
// a different and worse signal than "confirmed zero".
func TestQueueDepthCollector_ReportsZeroForEmptyQueue(t *testing.T) {
	client := newTestRedis(t)

	collector := newQueueDepthCollector(client, map[string]string{
		"lg:sync:queue": "regular",
	})

	got := collectQueueDepth(t, collector)
	val, ok := got["regular"]
	if !ok {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: an empty, reachable queue was omitted from Collect() output entirely")
	}
	if val != 0 {
		t.Fatalf("queue=regular depth = %v, want 0", val)
	}
}

// Registry.RegisterQueueDepth with a nil reader must not panic and must
// leave QueueDepth nil — "no queue configured" must stay silent, not crash
// the process that built an otherwise-working Registry.
func TestRegistry_RegisterQueueDepthWithNilReaderIsNoop(t *testing.T) {
	r := NewRegistry()
	r.RegisterQueueDepth(nil, map[string]string{"lg:sync:queue": "regular"})
	if r.QueueDepth != nil {
		t.Fatalf("RegisterQueueDepth(nil, ...) set QueueDepth to %#v, want nil", r.QueueDepth)
	}
}
