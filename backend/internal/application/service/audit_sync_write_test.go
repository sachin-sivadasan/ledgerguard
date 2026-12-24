package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
)

// AuditService has two write paths and the difference between them is the whole
// reason the admin surface can be audited at all.
//
// Log spawns a goroutine with context.Background() and swallows the error
// (audit_service.go:43-49). That is fine for a page view and wrong for a
// destructive action: the record can be dropped on shutdown and the caller is
// told nothing, so "the action succeeded" and "we recorded who did it" stop
// being the same statement.
//
// LogSync is the synchronous path. It already existed and had no test, which is
// how an audit path that nothing exercised came to be the one load-bearing
// piece of ADR-064's successor work. These two tests pin the only two
// properties the admin handlers rely on.
func TestLogSync_ReturnsTheRepositoryError(t *testing.T) {
	boom := errors.New("audit table is gone")
	repo := &failingAuditRepo{err: boom}
	svc := NewAuditService(repo)

	userID := uuid.New()
	err := svc.LogSync(context.Background(), &userID, entity.AuditActionAppDataReset,
		entity.AuditResourceApp, nil, nil, "1.2.3.4", "test-agent")

	if !errors.Is(err, boom) {
		t.Fatalf("LogSync swallowed the write failure (got %v).\n"+
			"A caller that must refuse to act when it cannot record the action has "+
			"no way to know. That is what separates it from Log.", err)
	}
}

func TestLogSync_WritesBeforeReturning(t *testing.T) {
	repo := &failingAuditRepo{}
	svc := NewAuditService(repo)

	userID := uuid.New()
	if err := svc.LogSync(context.Background(), &userID, entity.AuditActionAppDataReset,
		entity.AuditResourceApp, nil, nil, "1.2.3.4", "test-agent"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// No sleep, no channel, no poll: if this path ever grows a goroutine the
	// row will not be here yet and this fails. That is the point — an
	// asynchronous LogSync would still satisfy the error test above by
	// returning nil, and would silently stop being the durable path.
	if len(repo.written) != 1 {
		t.Fatalf("LogSync had not written the row when it returned (%d rows). "+
			"It is the synchronous path; if it spawns, callers that gate on it "+
			"are gating on nothing.", len(repo.written))
	}
	if repo.written[0].Action != entity.AuditActionAppDataReset {
		t.Errorf("wrong action recorded: %v", repo.written[0].Action)
	}
}

// Embeds the interface so this fake declares only what these tests use. A
// method it does not override panics rather than silently returning a zero
// value, which is the honest failure for a fake.
type failingAuditRepo struct {
	repository.AuditLogRepository
	err     error
	written []*entity.AuditLog
}

func (f *failingAuditRepo) Create(_ context.Context, log *entity.AuditLog) error {
	if f.err != nil {
		return f.err
	}
	f.written = append(f.written, log)
	return nil
}
