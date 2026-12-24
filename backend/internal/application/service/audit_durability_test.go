package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

// Log writes in a goroutine so it never blocks a request. The cost is that the
// handler returns "done" before the row exists, and nothing joins those
// goroutines — so on SIGTERM the process exits and every in-flight audit write
// is lost, silently. The log then looks complete and has holes, which is worse
// than a log known to be lossy.
//
// These pin the two properties that make the asynchrony survivable: a flush
// that shutdown can wait on, and a deadline so a hung database cannot hold the
// process open instead.

// TestFlush_WaitsForInFlightWrites: after Flush returns, the row is there.
func TestFlush_WaitsForInFlightWrites(t *testing.T) {
	repo := &slowAuditRepo{delay: 80 * time.Millisecond}
	svc := NewAuditService(repo)

	userID := uuid.New()
	for i := 0; i < 3; i++ {
		svc.Log(context.Background(), &userID, entity.AuditActionAppSelect,
			entity.AuditResourceApp, nil, nil, "1.2.3.4", "agent")
	}

	if err := svc.Flush(context.Background()); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	if got := repo.count(); got != 3 {
		t.Errorf("Flush returned with %d of 3 rows written.\n"+
			"Shutdown has nothing to wait on, so SIGTERM drops whatever is in flight "+
			"and tells nobody.", got)
	}
}

// TestFlush_GivesUpWhenTheContextExpires: a hung database must not hold the
// process open. Flush reports that it gave up — losing rows loudly beats
// hanging, and beats losing them silently.
func TestFlush_GivesUpWhenTheContextExpires(t *testing.T) {
	repo := &slowAuditRepo{delay: 10 * time.Second}
	svc := NewAuditService(repo)

	userID := uuid.New()
	svc.Log(context.Background(), &userID, entity.AuditActionAppSelect,
		entity.AuditResourceApp, nil, nil, "1.2.3.4", "agent")

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := svc.Flush(ctx)
	elapsed := time.Since(start)

	if err == nil {
		t.Error("Flush reported success while a write was still in flight; the caller " +
			"cannot tell a completed flush from an abandoned one")
	}
	if elapsed > 2*time.Second {
		t.Errorf("Flush blocked for %v despite a 50ms context — a hung audit write holds "+
			"the whole process open", elapsed)
	}
}

// TestLog_WriteCarriesADeadline: the goroutine used context.Background() with
// no deadline, so a write against a wedged connection lived forever. The
// request's own context is wrong here (it is cancelled when the response is
// written, which would cancel the audit write), so it needs its own bounded
// one.
func TestLog_WriteCarriesADeadline(t *testing.T) {
	repo := &deadlineCapturingRepo{done: make(chan struct{})}
	svc := NewAuditService(repo)

	userID := uuid.New()
	svc.Log(context.Background(), &userID, entity.AuditActionAppSelect,
		entity.AuditResourceApp, nil, nil, "1.2.3.4", "agent")

	select {
	case <-repo.done:
	case <-time.After(2 * time.Second):
		t.Fatal("the audit write never reached the repository")
	}

	if !repo.hadDeadline {
		t.Error("the audit write ran on a context with no deadline. A write against a " +
			"wedged connection never returns, so the goroutine leaks and Flush can only " +
			"ever time out.")
	}
}

type slowAuditRepo struct {
	repository.AuditLogRepository
	delay time.Duration
	mu    sync.Mutex
	rows  int
}

func (s *slowAuditRepo) Create(ctx context.Context, _ *entity.AuditLog) error {
	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows++
	return nil
}

func (s *slowAuditRepo) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rows
}

type deadlineCapturingRepo struct {
	repository.AuditLogRepository
	hadDeadline bool
	done        chan struct{}
}

func (d *deadlineCapturingRepo) Create(ctx context.Context, _ *entity.AuditLog) error {
	_, d.hadDeadline = ctx.Deadline()
	close(d.done)
	return nil
}
