package queue

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2/server"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// TestCheckCancelledReportsAReadFailure: IsCancelled returns (false, err) on
// a Redis fault, and the processors' old `cancelled, _ :=` turned that into
// a confident "keep going" — a user who hit Cancel watched the sync run to
// completion with nothing logged anywhere. CheckCancelled keeps the action
// (continue) and makes it visible.
func TestCheckCancelledReportsAReadFailure(t *testing.T) {
	mr, client := setupMiniredis(t)
	lm := NewLockManager(client)
	jobID := uuid.New()

	core, logs := observer.New(zap.WarnLevel)
	ctx := logging.ContextWithLogger(context.Background(), zap.New(core))

	mr.Close()

	if lm.CheckCancelled(ctx, jobID) {
		t.Error("an unreadable cancellation flag reported as cancelled; a fault must not cancel real work either")
	}

	entries := logs.FilterMessageSnippet("could not read the cancellation flag")
	if entries.Len() != 1 {
		t.Fatalf("got %d log entries about the unreadable flag, want 1: %+v", entries.Len(), logs.All())
	}
	if got := entries.All()[0].ContextMap()["job_id"]; got != jobID.String() {
		t.Errorf("job_id = %v, want %v", got, jobID.String())
	}
}

// TestNoCancellationCheckDiscardsItsError discovers its own subjects rather
// than listing them: it walks every non-test .go file under the queue
// package tree and fails on any `x, _ := ....IsCancelled(...)`. Seven such
// call sites existed across six processor files, each one independently
// re-deciding the policy; a guard that named them would not have noticed
// the eighth.
func TestNoCancellationCheckDiscardsItsError(t *testing.T) {
	root := queuePackageRoot(t)

	var offenders []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		file, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return fmt.Errorf("parse %s: %w", path, perr)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for _, rhs := range assign.Rhs {
				call, ok := rhs.(*ast.CallExpr)
				if !ok {
					continue
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "IsCancelled" {
					continue
				}
				for _, lhs := range assign.Lhs {
					if ident, ok := lhs.(*ast.Ident); ok && ident.Name == "_" {
						offenders = append(offenders, fmt.Sprintf("%s:%d", path, fset.Position(assign.Pos()).Line))
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}

	if len(offenders) != 0 {
		t.Fatalf("these call sites discard IsCancelled's error, which reads a Redis fault as "+
			"\"not cancelled\" in silence — use LockManager.CheckCancelled, or handle the error "+
			"explicitly the way worker.go does:\n  %s", strings.Join(offenders, "\n  "))
	}
}

// queuePackageRoot returns the directory of this package, which the walk
// above descends from (so internal/infrastructure/queue/processors is
// covered too).
func queuePackageRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return wd
}

// TestCancelledJobIsNotMarkedFailedWhenTheFlagIsUnreadable is the worker's
// own, different policy (the processors' "continue as not cancelled" would
// be wrong here). "Not cancelled" selects MarkFailed, which is terminal and
// never corrected, so a Redis fault used to stamp the processor's error
// permanently onto a job the user cancelled. CancelJob writes the job row's
// status as well as the Redis flag, so the row is the fallback.
//
// Only EXISTS on the cancel key is faulted, so lock acquisition, the
// heartbeat and everything else in the run still work — a whole-Redis
// outage would stop the job before it ever reached the processor.
func TestCancelledJobIsNotMarkedFailedWhenTheFlagIsUnreadable(t *testing.T) {
	mr, client := setupMiniredis(t)
	ctx := context.Background()

	repo := newWorkerMockRepo()
	lm := NewLockManager(client)
	pt := NewProgressTracker(client, repo, 0, 0)
	registry := NewProcessorRegistry()

	job := &entity.SyncJob{
		ID: uuid.New(), AppID: uuid.New(), UserID: uuid.New(),
		PartnerAccountID: uuid.New(), JobType: "full_sync",
		Status: entity.SyncJobStatusPending, CreatedAt: time.Now().UTC(),
	}
	repo.jobs[job.ID] = job

	// The user cancels mid-run: CancelJob sets the Redis flag AND the row's
	// status. The processor then returns an error, as a cancelled run does.
	registry.Register(&mockProcessor{jobType: "full_sync", processFunc: func(context.Context, *SyncJobPayload) error {
		if err := lm.RequestCancellation(ctx, job.ID); err != nil {
			t.Errorf("RequestCancellation: %v", err)
		}
		if err := repo.UpdateStatus(ctx, job.ID, entity.SyncJobStatusCancelled); err != nil {
			t.Errorf("UpdateStatus: %v", err)
		}
		// ...and only now does Redis stop answering reads of that flag.
		cancelFlagKey := cancelKey(job.ID)
		mr.Server().SetPreHook(func(c *server.Peer, cmd string, args ...string) bool {
			if strings.EqualFold(cmd, "EXISTS") && len(args) == 1 && args[0] == cancelFlagKey {
				c.WriteError("simulated redis error")
				return true
			}
			return false
		})
		return fmt.Errorf("partner api 500")
	}})

	if err := Enqueue(ctx, client, &SyncJobPayload{
		JobID: job.ID, AppID: job.AppID, UserID: job.UserID,
		PartnerAccountID: job.PartnerAccountID, JobType: "full_sync",
		EnqueuedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	wp := NewWorkerPool("test", FullSyncQueueKey, 1, client, repo, lm, pt, registry)
	wp.Start(ctx)
	time.Sleep(500 * time.Millisecond)
	wp.Stop()

	repo.mu.Lock()
	got := repo.jobs[job.ID].Status
	repo.mu.Unlock()

	if got == entity.SyncJobStatusFailed {
		t.Fatal("a cancelled job was marked failed because the cancellation flag could not be read; " +
			"that status is terminal and never corrected, so the processor's error is now the permanent record")
	}
	if got != entity.SyncJobStatusCancelled {
		t.Errorf("status = %q, want cancelled", got)
	}
}
