package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

func feeTx(appID uuid.UUID, grossCents, shopifyFeeCents int64) *entity.Transaction {
	return &entity.Transaction{
		ID:               uuid.New(),
		AppID:            appID,
		GrossAmountCents: grossCents,
		NetAmountCents:   grossCents - shopifyFeeCents,
		ShopifyFeeCents:  shopifyFeeCents,
		TransactionDate:  time.Now().UTC(),
		Currency:         "USD",
	}
}

func doMonthlyFees(t *testing.T, tier valueobject.RevenueShareTier, txs []*entity.Transaction) map[string]any {
	t.Helper()
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	appID := uuid.New()
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Test App", RevenueShareTier: tier}
	h := NewFeeHandler(
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: pa},
		&mockTxRepo{transactions: txs},
		domainservice.NewFeeVerificationService(),
	)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/"+appID.String()+"/fees/monthly?months=1", nil)
	req = withURLParam(req, "appID", appID.String())
	req = req.WithContext(contextWithUser(req.Context(), &entity.User{ID: pa.UserID, Role: valueobject.RoleOwner}))
	rec := httptest.NewRecorder()
	h.GetMonthlyProfitBreakdown(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return resp
}

// TestMonthlyFees_GuardMatches: actual shopifyFee equals the tier's revenue share
// (15% of gross) → guard consistent, real shopify_cut populated (RPT-FEES-1).
func TestMonthlyFees_GuardMatches(t *testing.T) {
	appID := uuid.New()
	resp := doMonthlyFees(t, valueobject.RevenueShareTierSmallDev15,
		[]*entity.Transaction{feeTx(appID, 10000, 1500)})

	if resp["detected_fee_pct"].(float64) != 15 {
		t.Errorf("detected_fee_pct = %v, want 15", resp["detected_fee_pct"])
	}
	m := resp["months"].([]any)[0].(map[string]any)
	if m["shopify_cut_cents"].(float64) != 1500 {
		t.Errorf("shopify_cut_cents = %v, want 1500 (real, from shopifyFee)", m["shopify_cut_cents"])
	}
	if m["fee_guard_ok"] != true {
		t.Errorf("fee_guard_ok = %v, want true (consistent 15%%)", m["fee_guard_ok"])
	}
	// Compat contract: the P&E frontend still reads these deprecated fields; the
	// buildFeeAudit refactor must keep emitting them (0, since Shopify doesn't break
	// out processing/tax).
	if _, ok := m["processing_fee_cents"]; !ok {
		t.Error("processing_fee_cents dropped from response (P&E frontend depends on it)")
	}
	if _, ok := m["tax_cents"]; !ok {
		t.Error("tax_cents dropped from response (P&E frontend depends on it)")
	}
}

// TestMonthlyFees_DetectsActualTierAndFlagsMismatch is the RPT-FEES-2 guard: when the
// CONFIGURED tier (0%) doesn't match what Shopify actually retains (~15%), the report
// detects the real rate from the data and reports the configured-vs-actual mismatch
// (tier_matches=false).
//
// F64 (audit 2026-12-30): the per-month guard used to compare against the DETECTED
// rate — the observed rate snapped to the nearest tier — which is circular: it is
// compared against itself and so can never flag a month that is internally
// consistent, including a consistent OVERcharge at a real tier rate. With an
// independently-configured tier on file (the override here), expected_cut_cents
// now comes from THAT tier, so a configured-0% app being charged a steady 15% is
// correctly flagged, not waved through as "self-consistent".
func TestMonthlyFees_DetectsActualTierAndFlagsMismatch(t *testing.T) {
	appID := uuid.New()
	// App configured 0%, but Shopify actually retained 15% ($15 of $100), every month.
	resp := doMonthlyFees(t, valueobject.RevenueShareTierSmallDev0,
		[]*entity.Transaction{feeTx(appID, 10000, 1500)})

	if resp["configured_fee_pct"].(float64) != 0 {
		t.Errorf("configured_fee_pct = %v, want 0", resp["configured_fee_pct"])
	}
	if resp["detected_fee_pct"].(float64) != 15 {
		t.Errorf("detected_fee_pct = %v, want 15 (snapped from the 15%% actual)", resp["detected_fee_pct"])
	}
	if resp["tier_matches"] != false {
		t.Errorf("tier_matches = %v, want false (configured 0%% ≠ actual 15%%)", resp["tier_matches"])
	}
	m := resp["months"].([]any)[0].(map[string]any)
	if m["expected_cut_cents"].(float64) != 0 {
		t.Errorf("expected_cut_cents = %v, want 0 (gross × the CONFIGURED 0%% tier, an independent "+
			"expectation — not the detected 15%% snapped from the very deductions being audited)", m["expected_cut_cents"])
	}
	if m["fee_guard_ok"] != false {
		t.Errorf("fee_guard_ok = %v, want false (configured 0%% but charged 15%% is a real mismatch; "+
			"comparing against the detected rate would wrongly read this as clean)", m["fee_guard_ok"])
	}
	if m["fee_guard_independent"] != true {
		t.Errorf("fee_guard_independent = %v, want true (a configured override tier is on file)", m["fee_guard_independent"])
	}
}

// TestMonthlyFees_SteadyOvercharge_f64: the case F64 names explicitly — a developer
// entitled to 15% (configured) is charged 20% every month, which snaps cleanly to a
// real Shopify tier and so is invisible to a guard that compares the observed rate
// against itself. With the independent configured tier, the Fee Guard catches it.
func TestMonthlyFees_SteadyOvercharge_f64(t *testing.T) {
	appID := uuid.New()
	// Entitled to 15%, charged 20% ($20 of $100) — a legal-looking rate, every month.
	resp := doMonthlyFees(t, valueobject.RevenueShareTierSmallDev15,
		[]*entity.Transaction{feeTx(appID, 10000, 2000)})

	m := resp["months"].([]any)[0].(map[string]any)
	if m["fee_guard_independent"] != true {
		t.Fatalf("fee_guard_independent = %v, want true", m["fee_guard_independent"])
	}
	if m["expected_cut_cents"].(float64) != 1500 {
		t.Errorf("expected_cut_cents = %v, want 1500 (gross × configured 15%%)", m["expected_cut_cents"])
	}
	if m["fee_guard_ok"] != false {
		t.Errorf("fee_guard_ok = %v, want false — a steady 20%% overcharge against a 15%% entitlement "+
			"must not read as clean just because 20%% is itself a real Shopify tier", m["fee_guard_ok"])
	}
}

// TestMonthlyFees_NoIndependentTier_FallsBackToSelfReferential_f64: without any
// configured tier on file (Unset), there is no independent source to check against,
// so the guard falls back to the old self-referential snap and says so via
// fee_guard_independent=false — it must not silently claim independence it doesn't have.
func TestMonthlyFees_NoIndependentTier_FallsBackToSelfReferential_f64(t *testing.T) {
	appID := uuid.New()
	resp := doMonthlyFees(t, valueobject.RevenueShareTierUnset,
		[]*entity.Transaction{feeTx(appID, 10000, 2000)})

	m := resp["months"].([]any)[0].(map[string]any)
	if m["fee_guard_independent"] != false {
		t.Errorf("fee_guard_independent = %v, want false (no tier configured)", m["fee_guard_independent"])
	}
	if m["fee_guard_ok"] != true {
		t.Errorf("fee_guard_ok = %v, want true — the self-referential fallback snaps the observed 20%% "+
			"to itself and reads consistent; this pins the documented limitation, not a success", m["fee_guard_ok"])
	}
}

// TestMonthlyFees_ConfiguredMatchesActual: a correctly-configured 15% app whose data is
// 15% → tier_matches true.
func TestMonthlyFees_ConfiguredMatchesActual(t *testing.T) {
	appID := uuid.New()
	resp := doMonthlyFees(t, valueobject.RevenueShareTierSmallDev15,
		[]*entity.Transaction{feeTx(appID, 10000, 1500)})
	if resp["tier_matches"] != true {
		t.Errorf("tier_matches = %v, want true (configured 15%% == actual 15%%)", resp["tier_matches"])
	}
}

// TestSnapToTierRate pins the rate→tier snapping to the nearest real Shopify rate.
func TestSnapToTierRate(t *testing.T) {
	cases := map[float64]float64{
		0: 0, 3.1: 0, 9.7: 15, 14: 15, 15.02: 15, 17: 15, 18.5: 20, 20: 20, 22: 20,
	}
	for in, want := range cases {
		if got := snapToTierRate(in); got != want {
			t.Errorf("snapToTierRate(%v) = %v, want %v", in, got, want)
		}
	}
}

// TestFeeSummary_NoTaxOnFeesField_f67: no writer anywhere sets a real transaction's
// TaxOnFeesCents (NewTransactionWithFees, the only constructor that would, has zero
// callers), so summing it always produced a hardcoded zero presented as a measured
// total alongside real gross/revenue-share/processing figures (F67). The summary must
// not claim to report a tax-on-fees figure it has no way to measure.
func TestFeeSummary_NoTaxOnFeesField_f67(t *testing.T) {
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	appID := uuid.New()
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Test App", RevenueShareTier: valueobject.RevenueShareTierSmallDev15}
	txs := []*entity.Transaction{feeTx(appID, 10000, 1500)}
	h := NewFeeHandler(
		&mockAppRepoForSub{app: app},
		&mockPartnerRepoForSub{account: pa},
		&mockTxRepo{transactions: txs},
		domainservice.NewFeeVerificationService(),
	)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/"+appID.String()+"/fees/summary", nil)
	req = withURLParam(req, "appID", appID.String())
	req = req.WithContext(contextWithUser(req.Context(), &entity.User{ID: pa.UserID, Role: valueobject.RoleOwner}))
	rec := httptest.NewRecorder()
	h.GetFeeSummary(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	summary, ok := resp["summary"].(map[string]any)
	if !ok {
		t.Fatalf("summary missing or wrong shape: %v", resp["summary"])
	}
	if _, present := summary["total_tax_on_fees_cents"]; present {
		t.Errorf("summary contains total_tax_on_fees_cents = %v; this field has no writer "+
			"on real transactions and must not be presented as a measurement", summary["total_tax_on_fees_cents"])
	}
}
