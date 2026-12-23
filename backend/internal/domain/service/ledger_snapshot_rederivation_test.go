package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// daily_metrics_snapshot is a DERIVED CACHE, not an audit trail (F92, ADR-062).
// Every sync replays the whole series from transactions and overwrites it. That is
// only safe — and the table is only cheap to lose — if a LATER replay reproduces an
// EARLIER day exactly. This test is the evidence for that claim, and the reason the
// disaster-recovery plan is allowed to say "re-sync it" instead of "restore it".
//
// The hazard it guards is LEAKAGE: a later transaction changing an earlier day's
// numbers. The second run deliberately carries MORE transactions than the first --
// that is what a real later sync looks like, and a naive "sum everything, divide by
// days" implementation passes a same-input determinism check while failing this one.
// TestBackfillOptimized_ProducesSameResults runs identical input twice and compares
// only MRR and date; it does not cover this.
//
// What this test does NOT cover, and an earlier version of this comment wrongly
// claimed it did: a wall-clock read creeping into the historical path. Both replays
// run milliseconds apart, so a snapshotDate silently replaced by time.Now() produces
// the SAME wrong answer twice and this test stays green -- confirmed by mutation.
// That hazard is real (it would make yesterday's row change every rebuild) and
// catching it needs an injectable clock on LedgerService, which there is not one of.
// Logged in future.md. Until then the only defence is review of the historical path.

func TestSnapshotsAreReDerivable_LaterReplayReproducesEarlierDays(t *testing.T) {
	appID := uuid.New()
	// Anchored in the past so neither run's loop is clipped by the today cap.
	day0 := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)

	tx := func(domain string, day int, cents int64, ct valueobject.ChargeType) *entity.Transaction {
		return &entity.Transaction{
			ID: uuid.New(), AppID: appID,
			ShopifyGID:      "gid://shopify/Transaction/" + domain + time.Duration(day).String(),
			MyshopifyDomain: domain, ChargeType: ct,
			NetAmountCents: cents, Currency: "USD",
			TransactionDate: day0.AddDate(0, 0, day),
		}
	}

	// The first sync: two stores, a refund and a usage charge, spread over 40 days
	// so the trailing-30-day revenue window actually slides.
	first := []*entity.Transaction{
		tx("alpha.myshopify.com", 0, 2999, valueobject.ChargeTypeRecurring),
		tx("beta.myshopify.com", 3, 4999, valueobject.ChargeTypeRecurring),
		tx("alpha.myshopify.com", 12, 800, valueobject.ChargeTypeUsage),
		tx("beta.myshopify.com", 33, 4999, valueobject.ChargeTypeRecurring),
		tx("alpha.myshopify.com", 35, -2999, valueobject.ChargeTypeRefund),
		tx("alpha.myshopify.com", 40, 2999, valueobject.ChargeTypeRecurring),
	}

	// The later sync: everything above, plus ten more days of history. A third store
	// appears, which is what makes this more than a repeat — if any historical day's
	// numbers are computed from the full transaction set rather than from the
	// transactions up to that day, gamma leaks backwards and the comparison fails.
	later := append(append([]*entity.Transaction{}, first...),
		tx("gamma.myshopify.com", 44, 9999, valueobject.ChargeTypeRecurring),
		tx("alpha.myshopify.com", 47, 1500, valueobject.ChargeTypeUsage),
		tx("beta.myshopify.com", 50, 4999, valueobject.ChargeTypeRecurring),
	)

	run := func(txs []*entity.Transaction) map[string]entity.DailyMetricsSnapshot {
		repo := &mockSnapshotRepoForLedger{}
		svc := NewLedgerService(&mockTxRepoForLedger{transactions: txs}, &mockSubRepoForLedger{}).
			WithSnapshotRepository(repo)
		if _, err := svc.BackfillHistoricalSnapshots(context.Background(), appID, txs); err != nil {
			t.Fatalf("backfill: %v", err)
		}
		byDate := make(map[string]entity.DailyMetricsSnapshot, len(repo.snapshots))
		for _, s := range repo.snapshots {
			// ID/CreatedAt/UpdatedAt are per-row bookkeeping, not derived values:
			// a fresh row legitimately carries a new id and a new write time.
			c := *s
			c.ID = uuid.Nil
			c.CreatedAt = time.Time{}
			c.UpdatedAt = time.Time{}
			byDate[s.Date.Format("2006-01-02")] = c
		}
		return byDate
	}

	before := run(first)
	after := run(later)

	if len(before) < 30 {
		t.Fatalf("only %d snapshots in the first run; the comparison below would be "+
			"near-vacuous and would not cross the 30-day revenue window", len(before))
	}
	if len(after) <= len(before) {
		t.Fatalf("the later run produced %d days and the earlier %d; the later run is "+
			"supposed to EXTEND the series, so this test is not testing what it claims",
			len(after), len(before))
	}

	for date, want := range before {
		got, ok := after[date]
		if !ok {
			t.Errorf("%s: present in the first replay, missing from the later one — "+
				"a re-sync would silently drop this day", date)
			continue
		}
		if got != want {
			t.Errorf("%s: the later replay derived a DIFFERENT snapshot for a day whose "+
				"transactions did not change.\n  first run: %+v\n  later run: %+v\n"+
				"daily_metrics_snapshot is documented as re-derivable (ADR-062) and the DR "+
				"plan relies on that. Either the historical path now reads a wall clock, or "+
				"later transactions are leaking into earlier days.", date, want, got)
		}
	}
}
