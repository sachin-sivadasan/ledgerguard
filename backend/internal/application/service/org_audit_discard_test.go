package service

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// Every audit write in org_service.go discarded its error with `_ =`.
//
// OrgAuditService.LogAction already returns an error (org_audit_service.go:23)
// — nothing had to change for the caller to see it. The errors were simply
// thrown away, 11 times, so an audit write could fail on every org operation
// and nothing anywhere would say so. That is the weak end of an audit trail: a
// row that may never have been written, with nobody told.
//
// A discovering guard, not a list of line numbers. The lesson from F73 is that
// a guard written per known case cannot catch the case nobody named — there,
// two of three finders were guarded and the third stayed broken.
func TestOrgServiceDoesNotDiscardAuditErrors(t *testing.T) {
	src, err := os.ReadFile("org_service.go")
	if err != nil {
		t.Fatalf("read org_service.go: %v", err)
	}

	var offenders []string
	var auditCalls int
	for i, line := range strings.Split(string(src), "\n") {
		if strings.Contains(line, "auditService.LogAction") {
			auditCalls++
			if strings.Contains(line, "_ =") {
				offenders = append(offenders, strings.TrimSpace(line)+"  (line "+itoa(i+1)+")")
			}
		}
	}

	if auditCalls == 0 {
		t.Fatal("found no audit calls at all; the guard would pass vacuously — either " +
			"the service was renamed or auditing was removed")
	}

	if len(offenders) > 0 {
		t.Errorf("%d of %d audit writes discard their error:\n  %s\n\n"+
			"LogAction returns an error. Discarding it means an audit write can fail on "+
			"every org operation and nothing anywhere says so. Log at Error with the "+
			"action name.", len(offenders), auditCalls, strings.Join(offenders, "\n  "))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// The source guard above proves no call site discards the error. This proves
// the handling is real: a failed audit write is reported, with enough in it to
// say which action went unrecorded.
func TestRecordAudit_ReportsAFailedWrite(t *testing.T) {
	core, logs := observer.New(zapcore.ErrorLevel)
	ctx := logging.ContextWithLogger(context.Background(), zap.New(core))

	svc := &OrgService{
		auditService: NewOrgAuditService(&failingOrgAuditRepo{}),
	}
	orgID, actorID := uuid.New(), uuid.New()

	svc.recordAudit(ctx, orgID, actorID, "org.updated", "org", &orgID, nil)

	if logs.Len() == 0 {
		t.Fatal("a failed audit write produced no log at all — the action proceeded and " +
			"nothing anywhere records that it went unaudited, which is the condition " +
			"this change exists to end")
	}
	fields := logs.All()[0].ContextMap()
	if fields["action"] != "org.updated" {
		t.Errorf("the log does not name the action that went unrecorded: %v", fields)
	}
	if fields["org_id"] != orgID.String() {
		t.Errorf("the log does not name the org: %v", fields)
	}
}

type failingOrgAuditRepo struct{ repository.OrgAuditRepository }

func (f *failingOrgAuditRepo) Append(context.Context, *entity.OrgAuditEntry) error {
	return errors.New("audit table unavailable")
}
