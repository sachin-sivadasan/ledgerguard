package service

import (
	"context"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"go.uber.org/zap"
)

// NamedAuditPruner pairs an audit store's name with its prune function,
// satisfied by any audit repository's DeleteOlderThan.
//
// This comment used to name the two repositories that implemented it. The
// platform audit_log repository did not, and this — the one place the
// interface is documented — was where a reader would have gone to find that
// out. A list of today's implementers is a list that rots; the count is now
// deliberately absent.
type NamedAuditPruner struct {
	Name  string
	Prune func(ctx context.Context, cutoff time.Time) (int64, error)
}

// AuditRetentionService deletes audit-log rows older than a retention window.
// Disabled (no-op) when retentionDays <= 0 — audit logs are compliance records, so
// pruning is strictly opt-in; nothing is ever auto-deleted by default.
type AuditRetentionService struct {
	retentionDays int
	pruners       []NamedAuditPruner
}

// NewAuditRetentionService builds a retention service for the given stores.
func NewAuditRetentionService(retentionDays int, pruners ...NamedAuditPruner) *AuditRetentionService {
	return &AuditRetentionService{retentionDays: retentionDays, pruners: pruners}
}

// Enabled reports whether retention pruning is active.
func (s *AuditRetentionService) Enabled() bool {
	return s.retentionDays > 0 && len(s.pruners) > 0
}

// PruneOnce deletes audit rows older than retentionDays before now, across all
// stores. No-op when disabled. A failure on one store is logged and does not stop
// the others.
func (s *AuditRetentionService) PruneOnce(ctx context.Context, now time.Time) {
	if s.retentionDays <= 0 {
		return
	}
	cutoff := now.AddDate(0, 0, -s.retentionDays)
	for _, p := range s.pruners {
		n, err := p.Prune(ctx, cutoff)
		if err != nil {
			logging.FromContext(ctx).Warn("Audit retention prune failed", zap.String("store", p.Name), zap.Error(err))
			continue
		}
		if n > 0 {
			logging.FromContext(ctx).Info("Audit retention pruned rows", zap.Int64("rows", n), zap.String("store", p.Name), zap.String("cutoff", cutoff.Format("2006-01-02")))
		}
	}
}
