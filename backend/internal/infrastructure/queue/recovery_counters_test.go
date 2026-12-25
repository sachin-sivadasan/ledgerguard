package queue

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2/server"
	"github.com/google/uuid"
	"go.uber.org/zap/zapcore"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// TestUnreadableHeartbeatIsNotCountedAsAlive: the startup sweep's summary is
// what an operator reads to decide whether a fleet is healthy, and
// `if err != nil || hasHB { aliveCount++ }` folded a Redis outage into the
// "alive" tally — a TOTAL failure to read any heartbeat reported a
// perfectly healthy fleet. The action (leave the job alone) is right and
// unchanged; the claim to know it is alive is not.
func TestUnreadableHeartbeatIsNotCountedAsAlive(t *testing.T) {
	mr, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)
	repo := newExtendedMockRepo()

	startedAt := time.Now().UTC().Add(-3 * time.Hour)
	job := &entity.SyncJob{
		ID: uuid.New(), AppID: uuid.New(), JobType: "full_sync",
		Status: entity.SyncJobStatusProcessing, CreatedAt: startedAt, StartedAt: &startedAt,
	}
	repo.jobs[job.ID] = job

	heartbeat := heartbeatKey(job.ID)
	mr.Server().SetPreHook(func(c *server.Peer, cmd string, args ...string) bool {
		if strings.EqualFold(cmd, "EXISTS") && len(args) == 1 && args[0] == heartbeat {
			c.WriteError("simulated redis error")
			return true
		}
		return false
	})

	logger, logs := observerLogger()
	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.RecoverOnStartup(logging.ContextWithLogger(ctx, logger))

	entries := logs.FilterMessageSnippet("processing jobs summary").All()
	if len(entries) != 1 {
		t.Fatalf("got %d summary entries, want 1: %+v", len(entries), logs.All())
	}
	fields := entries[0].ContextMap()
	if fields["alive"] != int64(0) {
		t.Errorf("alive = %v, want 0 — a heartbeat that could not be READ is not a heartbeat that is there", fields["alive"])
	}
	if fields["heartbeat_unreadable"] != int64(1) {
		t.Errorf("heartbeat_unreadable = %v, want 1", fields["heartbeat_unreadable"])
	}
}

// TestUnreadableQueueDepthIsNotLoggedAsZero: `regularLen, _ := LLen(...)`
// logged 0 on a Redis error — a fabricated fact, and the most misleading
// one available, since 0 is an operator's shorthand for a drained queue.
func TestUnreadableQueueDepthIsNotLoggedAsZero(t *testing.T) {
	mr, client := setupMiniredis(t)
	ctx := context.Background()
	lm := NewLockManager(client)
	repo := newExtendedMockRepo()

	mr.Server().SetPreHook(func(c *server.Peer, cmd string, args ...string) bool {
		if strings.EqualFold(cmd, "LLEN") {
			c.WriteError("simulated redis error")
			return true
		}
		return false
	})

	logger, logs := observerLogger()
	rs := NewRecoveryService(repo, client, lm, 10*time.Minute)
	rs.RecoverOnStartup(logging.ContextWithLogger(ctx, logger))

	for _, entry := range logs.FilterMessageSnippet("queue depth").All() {
		if entry.Level == zapcore.InfoLevel {
			t.Errorf("a queue depth was reported as fact although LLEN failed: %+v", entry.ContextMap())
		}
	}
	if n := logs.FilterMessageSnippet("could not read queue depth").Len(); n != 2 {
		t.Fatalf("got %d 'could not read queue depth' entries, want 2 (one per queue): %+v", n, logs.All())
	}
}
