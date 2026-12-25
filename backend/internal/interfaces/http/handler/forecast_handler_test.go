package handler

import (
	"context"
	"encoding/json"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

// mockSnapshotRepoForForecast implements DailyMetricsSnapshotRepository
type mockSnapshotRepoForForecast struct {
	snapshots []*entity.DailyMetricsSnapshot
	rangeErr  error
}

func (m *mockSnapshotRepoForForecast) Upsert(ctx context.Context, s *entity.DailyMetricsSnapshot) error {
	return nil
}
func (m *mockSnapshotRepoForForecast) UpsertBatch(ctx context.Context, snapshots []*entity.DailyMetricsSnapshot) error {
	return nil
}
func (m *mockSnapshotRepoForForecast) FindByAppIDAndDate(ctx context.Context, appID uuid.UUID, date time.Time) (*entity.DailyMetricsSnapshot, error) {
	return nil, nil
}
func (m *mockSnapshotRepoForForecast) FindByAppIDRange(ctx context.Context, appID uuid.UUID, from, to time.Time) ([]*entity.DailyMetricsSnapshot, error) {
	if m.rangeErr != nil {
		return nil, m.rangeErr
	}
	return m.snapshots, nil
}
func (m *mockSnapshotRepoForForecast) FindLatestByAppID(ctx context.Context, appID uuid.UUID) (*entity.DailyMetricsSnapshot, error) {
	if len(m.snapshots) == 0 {
		return nil, nil
	}
	return m.snapshots[len(m.snapshots)-1], nil
}

// mockPartnerRepoForForecast implements PartnerAccountRepository
type mockPartnerRepoForForecast struct {
	account *entity.PartnerAccount
}

func (m *mockPartnerRepoForForecast) Create(ctx context.Context, a *entity.PartnerAccount) error {
	return nil
}
func (m *mockPartnerRepoForForecast) FindByID(ctx context.Context, id uuid.UUID) (*entity.PartnerAccount, error) {
	return m.account, nil
}
func (m *mockPartnerRepoForForecast) FindByUserID(ctx context.Context, userID uuid.UUID) (*entity.PartnerAccount, error) {
	return m.account, nil
}
func (m *mockPartnerRepoForForecast) FindByOrgID(ctx context.Context, orgID uuid.UUID) (*entity.PartnerAccount, error) {
	return m.account, nil
}
func (m *mockPartnerRepoForForecast) FindByPartnerID(ctx context.Context, partnerID string) (*entity.PartnerAccount, error) {
	return m.account, nil
}
func (m *mockPartnerRepoForForecast) Update(ctx context.Context, a *entity.PartnerAccount) error {
	return nil
}
func (m *mockPartnerRepoForForecast) Delete(ctx context.Context, userID uuid.UUID) error {
	return nil
}
func (m *mockPartnerRepoForForecast) GetAllIDs(ctx context.Context) ([]uuid.UUID, error) {
	return nil, nil
}

// mockAppRepoForForecast implements AppRepository
type mockAppRepoForForecast struct {
	app *entity.App
}

func (m *mockAppRepoForForecast) Create(ctx context.Context, app *entity.App) error { return nil }
func (m *mockAppRepoForForecast) FindByID(ctx context.Context, id uuid.UUID) (*entity.App, error) {
	return m.app, nil
}
func (m *mockAppRepoForForecast) FindByPartnerAccountID(ctx context.Context, partnerAccountID uuid.UUID) ([]*entity.App, error) {
	return []*entity.App{m.app}, nil
}
func (m *mockAppRepoForForecast) FindByPartnerAppID(ctx context.Context, partnerAccountID uuid.UUID, partnerAppID string) (*entity.App, error) {
	return m.app, nil
}
func (m *mockAppRepoForForecast) Update(ctx context.Context, app *entity.App) error { return nil }
func (m *mockAppRepoForForecast) Delete(ctx context.Context, id uuid.UUID) error    { return nil }
func (m *mockAppRepoForForecast) FindAllByPartnerAppID(ctx context.Context, partnerAppID string) ([]*entity.App, error) {
	return []*entity.App{m.app}, nil
}

func TestForecastHandler_InsufficientData(t *testing.T) {
	userID := uuid.New()
	partnerID := uuid.New()
	appID := uuid.New()
	app := &entity.App{ID: appID, PartnerAccountID: partnerID, Name: "Test App"}

	// Only 30 snapshots (need 90)
	snapshots := make([]*entity.DailyMetricsSnapshot, 30)
	for i := range snapshots {
		snapshots[i] = &entity.DailyMetricsSnapshot{
			ID: uuid.New(), AppID: appID,
			Date: time.Now().AddDate(0, 0, -30+i), ActiveMRRCents: 500000 + int64(i)*1000,
		}
	}

	h := NewForecastHandler(
		&mockSnapshotRepoForForecast{snapshots: snapshots},
		&mockAppRepoForForecast{app: app},
		&mockPartnerRepoForForecast{account: &entity.PartnerAccount{ID: partnerID, UserID: userID}},
	)

	req := httptest.NewRequest("GET", "/api/v1/apps/"+appID.String()+"/forecast", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("appID", appID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	req = req.WithContext(middleware.SetUserContext(req.Context(), &entity.User{ID: userID}))

	w := httptest.NewRecorder()
	h.GetForecast(w, req)

	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("expected 422, got %d: %s", w.Code, w.Body.String())
	}
}

func TestForecastHandler_LinearModel(t *testing.T) {
	userID := uuid.New()
	partnerID := uuid.New()
	appID := uuid.New()
	app := &entity.App{ID: appID, PartnerAccountID: partnerID, Name: "Test App"}

	snapshots := make([]*entity.DailyMetricsSnapshot, 120)
	for i := range snapshots {
		snapshots[i] = &entity.DailyMetricsSnapshot{
			ID: uuid.New(), AppID: appID,
			Date: time.Now().AddDate(0, 0, -120+i), ActiveMRRCents: 500000 + int64(i)*1000,
		}
	}

	h := NewForecastHandler(
		&mockSnapshotRepoForForecast{snapshots: snapshots},
		&mockAppRepoForForecast{app: app},
		&mockPartnerRepoForForecast{account: &entity.PartnerAccount{ID: partnerID, UserID: userID}},
	)

	req := httptest.NewRequest("GET", "/api/v1/apps/"+appID.String()+"/forecast?model=linear&months=6", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("appID", appID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	req = req.WithContext(middleware.SetUserContext(req.Context(), &entity.User{ID: userID}))

	w := httptest.NewRecorder()
	h.GetForecast(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if resp["model"] != "linear" {
		t.Errorf("expected model 'linear', got %v", resp["model"])
	}
	forecast := resp["forecast"].([]interface{})
	if len(forecast) != 6 {
		t.Errorf("expected 6 forecast points, got %d", len(forecast))
	}
}

func TestForecastHandler_InvalidModel(t *testing.T) {
	userID := uuid.New()
	partnerID := uuid.New()
	appID := uuid.New()
	app := &entity.App{ID: appID, PartnerAccountID: partnerID, Name: "Test App"}

	h := NewForecastHandler(
		&mockSnapshotRepoForForecast{},
		&mockAppRepoForForecast{app: app},
		&mockPartnerRepoForForecast{account: &entity.PartnerAccount{ID: partnerID, UserID: userID}},
	)

	req := httptest.NewRequest("GET", "/api/v1/apps/"+appID.String()+"/forecast?model=invalid", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("appID", appID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	req = req.WithContext(middleware.SetUserContext(req.Context(), &entity.User{ID: userID}))

	w := httptest.NewRecorder()
	h.GetForecast(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func (m *mockAppRepoForForecast) UpdateInstallCount(ctx context.Context, appID uuid.UUID, count int) error {
	return nil
}

// Webhook identity (F74) is not exercised here: no token ever resolves and
// nothing mints one, which is the production default.
func (m *mockAppRepoForForecast) FindByWebhookTokenHash(context.Context, string) (*entity.App, error) {
	return nil, persistence.ErrAppNotFound
}
func (m *mockAppRepoForForecast) SetWebhookTokenHash(context.Context, uuid.UUID, string) error {
	return nil
}

// C3: the forecast endpoint is deliberately excluded from ?display_currency=
// (ADR-067 section 7), so its figures are always NATIVE -- and it has to say
// so. Without this field the Flutter card formatted the forecast with the
// DASHBOARD's currency, so a user with INR selected saw a native-USD
// forecast rendered as rupees.
//
// The LATEST snapshot's currency wins: the two below disagree, so a mutant
// taking the first would fail.
func TestForecastHandler_ReportsTheNativeCurrencyOfItsSnapshots(t *testing.T) {
	userID := uuid.New()
	partnerID := uuid.New()
	appID := uuid.New()
	app := &entity.App{ID: appID, PartnerAccountID: partnerID, Name: "Test App"}

	snapshots := make([]*entity.DailyMetricsSnapshot, 120)
	for i := range snapshots {
		cur := "USD"
		if i == len(snapshots)-1 {
			cur = "EUR"
		}
		snapshots[i] = &entity.DailyMetricsSnapshot{
			ID: uuid.New(), AppID: appID, Currency: cur,
			Date: time.Now().AddDate(0, 0, -120+i), ActiveMRRCents: 500000 + int64(i)*1000,
		}
	}

	h := NewForecastHandler(
		&mockSnapshotRepoForForecast{snapshots: snapshots},
		&mockAppRepoForForecast{app: app},
		&mockPartnerRepoForForecast{account: &entity.PartnerAccount{ID: partnerID, UserID: userID}},
	)

	req := httptest.NewRequest("GET", "/api/v1/apps/"+appID.String()+"/forecast", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("appID", appID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	req = req.WithContext(middleware.SetUserContext(req.Context(), &entity.User{ID: userID}))

	w := httptest.NewRecorder()
	h.GetForecast(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	v, present := resp["currency"]
	if !present {
		t.Fatalf("forecast response carries no currency: %s", w.Body.String())
	}
	if v != "EUR" {
		t.Errorf("currency = %v, want EUR (the LATEST snapshot's)", v)
	}

	// Asking for a display currency must change NOTHING here: this endpoint
	// does not convert, and must not relabel either.
	req2 := httptest.NewRequest("GET", "/api/v1/apps/"+appID.String()+"/forecast?display_currency=INR", nil)
	rctx2 := chi.NewRouteContext()
	rctx2.URLParams.Add("appID", appID.String())
	req2 = req2.WithContext(context.WithValue(req2.Context(), chi.RouteCtxKey, rctx2))
	req2 = req2.WithContext(middleware.SetUserContext(req2.Context(), &entity.User{ID: userID}))

	w2 := httptest.NewRecorder()
	h.GetForecast(w2, req2)
	var resp2 map[string]any
	if err := json.Unmarshal(w2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp2["currency"] != "EUR" {
		t.Errorf("currency = %v with display_currency=INR, want EUR: the forecast never converts", resp2["currency"])
	}
}

// Snapshots that record no currency report "" -- never a guessed USD.
func TestForecastHandler_UnknownCurrencyIsEmptyNotUSD(t *testing.T) {
	userID := uuid.New()
	partnerID := uuid.New()
	appID := uuid.New()
	app := &entity.App{ID: appID, PartnerAccountID: partnerID, Name: "Test App"}

	snapshots := make([]*entity.DailyMetricsSnapshot, 120)
	for i := range snapshots {
		snapshots[i] = &entity.DailyMetricsSnapshot{
			ID: uuid.New(), AppID: appID,
			Date: time.Now().AddDate(0, 0, -120+i), ActiveMRRCents: 500000 + int64(i)*1000,
		}
	}

	h := NewForecastHandler(
		&mockSnapshotRepoForForecast{snapshots: snapshots},
		&mockAppRepoForForecast{app: app},
		&mockPartnerRepoForForecast{account: &entity.PartnerAccount{ID: partnerID, UserID: userID}},
	)

	req := httptest.NewRequest("GET", "/api/v1/apps/"+appID.String()+"/forecast", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("appID", appID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	req = req.WithContext(middleware.SetUserContext(req.Context(), &entity.User{ID: userID}))

	w := httptest.NewRecorder()
	h.GetForecast(w, req)

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["currency"] != "" {
		t.Errorf("currency = %v, want \"\" when the snapshots do not say", resp["currency"])
	}
}
