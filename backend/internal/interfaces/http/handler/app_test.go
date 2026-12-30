package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/external"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
)

// Mock implementations
type mockPartnerClient struct {
	apps         []external.PartnerApp
	err          error
	installCount int
	installErr   error
}

func (m *mockPartnerClient) FetchApps(ctx context.Context, organizationID, accessToken string) ([]external.PartnerApp, error) {
	return m.apps, m.err
}

func (m *mockPartnerClient) FetchInstallCount(ctx context.Context, organizationID, accessToken, partnerAppID string) (int, error) {
	return m.installCount, m.installErr
}

type mockAppRepo struct {
	apps       []*entity.App
	app        *entity.App
	createErr  error
	findErr    error
	findAllErr error
}

func (m *mockAppRepo) Create(ctx context.Context, app *entity.App) error {
	if m.createErr != nil {
		return m.createErr
	}
	m.app = app
	return nil
}

func (m *mockAppRepo) FindByID(ctx context.Context, id uuid.UUID) (*entity.App, error) {
	return m.app, m.findErr
}

func (m *mockAppRepo) FindByPartnerAccountID(ctx context.Context, partnerAccountID uuid.UUID) ([]*entity.App, error) {
	return m.apps, m.findAllErr
}

func (m *mockAppRepo) FindByPartnerAppID(ctx context.Context, partnerAccountID uuid.UUID, partnerAppID string) (*entity.App, error) {
	return m.app, m.findErr
}

func (m *mockAppRepo) Update(ctx context.Context, app *entity.App) error {
	return nil
}

func (m *mockAppRepo) Delete(ctx context.Context, id uuid.UUID) error {
	return nil
}

func (m *mockAppRepo) FindAllByPartnerAppID(ctx context.Context, partnerAppID string) ([]*entity.App, error) {
	if m.app != nil {
		return []*entity.App{m.app}, nil
	}
	return nil, m.findErr
}

type mockPartnerRepoForApp struct {
	account *entity.PartnerAccount
	findErr error
}

func (m *mockPartnerRepoForApp) Create(ctx context.Context, account *entity.PartnerAccount) error {
	return nil
}

func (m *mockPartnerRepoForApp) FindByID(ctx context.Context, id uuid.UUID) (*entity.PartnerAccount, error) {
	return m.account, m.findErr
}

func (m *mockPartnerRepoForApp) FindByUserID(ctx context.Context, userID uuid.UUID) (*entity.PartnerAccount, error) {
	return m.account, m.findErr
}

func (m *mockPartnerRepoForApp) FindByOrgID(ctx context.Context, orgID uuid.UUID) (*entity.PartnerAccount, error) {
	return m.account, m.findErr
}

func (m *mockPartnerRepoForApp) FindByPartnerID(ctx context.Context, partnerID string) (*entity.PartnerAccount, error) {
	return nil, nil
}

func (m *mockPartnerRepoForApp) Update(ctx context.Context, account *entity.PartnerAccount) error {
	return nil
}

func (m *mockPartnerRepoForApp) Delete(ctx context.Context, userID uuid.UUID) error {
	return nil
}

func (m *mockPartnerRepoForApp) GetAllIDs(ctx context.Context) ([]uuid.UUID, error) {
	if m.account != nil {
		return []uuid.UUID{m.account.ID}, nil
	}
	return []uuid.UUID{}, nil
}

type mockDecryptor struct {
	decrypted []byte
	err       error
}

func (m *mockDecryptor) Encrypt(plaintext []byte) ([]byte, error) {
	return plaintext, nil
}

func (m *mockDecryptor) Decrypt(ciphertext []byte) ([]byte, error) {
	return m.decrypted, m.err
}

func TestAppHandler_GetAvailableApps_Success(t *testing.T) {
	partnerAccount := &entity.PartnerAccount{
		ID:                   uuid.New(),
		UserID:               uuid.New(),
		PartnerID:            "org123",
		EncryptedAccessToken: []byte("encrypted"),
	}

	partnerRepo := &mockPartnerRepoForApp{account: partnerAccount}
	decryptor := &mockDecryptor{decrypted: []byte("decrypted-token")}
	partnerClient := &mockPartnerClient{
		apps: []external.PartnerApp{
			{ID: "gid://partners/App/123", Name: "App One"},
			{ID: "gid://partners/App/456", Name: "App Two"},
		},
	}
	appRepo := &mockAppRepo{}

	handler := NewAppHandler(partnerClient, partnerRepo, appRepo, decryptor)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/available", nil)
	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.GetAvailableApps(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var resp map[string]interface{}
	_ = json.NewDecoder(rec.Body).Decode(&resp)

	apps, ok := resp["apps"].([]interface{})
	if !ok {
		t.Fatal("expected apps array in response")
	}

	if len(apps) != 2 {
		t.Errorf("expected 2 apps, got %d", len(apps))
	}
}

func TestAppHandler_GetAvailableApps_NoPartnerClient(t *testing.T) {
	partnerRepo := &mockPartnerRepoForApp{}
	handler := NewAppHandler(nil, partnerRepo, nil, nil) // nil partnerClient

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/available", nil)
	user := &entity.User{ID: uuid.New(), Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.GetAvailableApps(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status %d, got %d", http.StatusServiceUnavailable, rec.Code)
	}
}

func TestAppHandler_GetAvailableApps_NoPartnerAccount(t *testing.T) {
	partnerRepo := &mockPartnerRepoForApp{findErr: persistence.ErrPartnerAccountNotFound}
	partnerClient := &mockPartnerClient{} // Need to provide a mock client to pass nil check
	handler := NewAppHandler(partnerClient, partnerRepo, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/available", nil)
	user := &entity.User{ID: uuid.New(), Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.GetAvailableApps(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestAppHandler_GetAvailableApps_NoUser(t *testing.T) {
	handler := NewAppHandler(nil, nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/available", nil)
	rec := httptest.NewRecorder()
	handler.GetAvailableApps(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected status %d, got %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestAppHandler_SelectApp_Success(t *testing.T) {
	partnerAccount := &entity.PartnerAccount{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		PartnerID: "org123",
	}

	partnerRepo := &mockPartnerRepoForApp{account: partnerAccount}
	appRepo := &mockAppRepo{findErr: errors.New("not found")} // App doesn't exist yet

	handler := NewAppHandler(nil, partnerRepo, appRepo, nil)

	body := `{"partner_app_id": "gid://partners/App/123", "name": "My App"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/select", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.SelectApp(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("expected status %d, got %d", http.StatusCreated, rec.Code)
	}

	if appRepo.app == nil {
		t.Fatal("expected app to be created")
	}

	if appRepo.app.PartnerAppID != "gid://partners/App/123" {
		t.Errorf("expected partner_app_id 'gid://partners/App/123', got %s", appRepo.app.PartnerAppID)
	}

	if appRepo.app.Name != "My App" {
		t.Errorf("expected name 'My App', got %s", appRepo.app.Name)
	}
}

func TestAppHandler_SelectApp_AlreadyExists(t *testing.T) {
	partnerAccount := &entity.PartnerAccount{
		ID:     uuid.New(),
		UserID: uuid.New(),
	}

	existingApp := &entity.App{
		ID:               uuid.New(),
		PartnerAccountID: partnerAccount.ID,
		PartnerAppID:     "gid://partners/App/123",
		Name:             "Existing App",
	}

	partnerRepo := &mockPartnerRepoForApp{account: partnerAccount}
	appRepo := &mockAppRepo{app: existingApp} // App already exists

	handler := NewAppHandler(nil, partnerRepo, appRepo, nil)

	body := `{"partner_app_id": "gid://partners/App/123", "name": "My App"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/select", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.SelectApp(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
}

func TestAppHandler_SelectApp_MissingFields(t *testing.T) {
	partnerRepo := &mockPartnerRepoForApp{account: &entity.PartnerAccount{}}
	handler := NewAppHandler(nil, partnerRepo, nil, nil)

	body := `{"name": "My App"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/select", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	user := &entity.User{ID: uuid.New(), Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.SelectApp(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestAppHandler_SelectApp_NoUser(t *testing.T) {
	handler := NewAppHandler(nil, nil, nil, nil)

	body := `{"partner_app_id": "123", "name": "My App"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/select", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	handler.SelectApp(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected status %d, got %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestAppHandler_SelectApp_StarterAtLimit(t *testing.T) {
	partnerAccount := &entity.PartnerAccount{
		ID:     uuid.New(),
		UserID: uuid.New(),
	}

	// Already has 1 app
	existingApps := []*entity.App{
		{ID: uuid.New(), PartnerAccountID: partnerAccount.ID, Name: "Existing"},
	}

	partnerRepo := &mockPartnerRepoForApp{account: partnerAccount}
	appRepo := &mockAppRepo{apps: existingApps, findErr: errors.New("not found")}

	handler := NewAppHandler(nil, partnerRepo, appRepo, nil)

	body := `{"partner_app_id": "gid://partners/App/999", "name": "New App"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/select", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	ctx := contextWithUser(req.Context(), user)
	org := &entity.Organization{ID: uuid.New(), PlanTier: valueobject.PlanTierStarter}
	ctx = contextWithOrg(ctx, org)
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	handler.SelectApp(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}

	var resp map[string]interface{}
	_ = json.NewDecoder(rec.Body).Decode(&resp)
	errObj, _ := resp["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatal("expected error object in response")
	}
	if msg, _ := errObj["message"].(string); msg == "" {
		t.Error("expected error message about app limit")
	}
}

func TestAppHandler_SelectApp_ProUnlimited(t *testing.T) {
	partnerAccount := &entity.PartnerAccount{
		ID:     uuid.New(),
		UserID: uuid.New(),
	}

	// Already has 5 apps
	existingApps := make([]*entity.App, 5)
	for i := range existingApps {
		existingApps[i] = &entity.App{ID: uuid.New(), PartnerAccountID: partnerAccount.ID}
	}

	partnerRepo := &mockPartnerRepoForApp{account: partnerAccount}
	appRepo := &mockAppRepo{apps: existingApps, findErr: errors.New("not found")}

	handler := NewAppHandler(nil, partnerRepo, appRepo, nil)

	body := `{"partner_app_id": "gid://partners/App/999", "name": "Sixth App"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/select", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")

	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	ctx := contextWithUser(req.Context(), user)
	org := &entity.Organization{ID: uuid.New(), PlanTier: valueobject.PlanTierPro}
	ctx = contextWithOrg(ctx, org)
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	handler.SelectApp(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("expected status %d, got %d (body: %s)", http.StatusCreated, rec.Code, rec.Body.String())
	}
}

func TestAppHandler_ListApps_Success(t *testing.T) {
	partnerAccount := &entity.PartnerAccount{
		ID:     uuid.New(),
		UserID: uuid.New(),
	}

	apps := []*entity.App{
		{
			ID:               uuid.New(),
			PartnerAccountID: partnerAccount.ID,
			PartnerAppID:     "gid://partners/App/123",
			Name:             "App One",
			TrackingEnabled:  true,
			CreatedAt:        time.Now(),
		},
		{
			ID:               uuid.New(),
			PartnerAccountID: partnerAccount.ID,
			PartnerAppID:     "gid://partners/App/456",
			Name:             "App Two",
			TrackingEnabled:  true,
			CreatedAt:        time.Now(),
		},
	}

	partnerRepo := &mockPartnerRepoForApp{account: partnerAccount}
	appRepo := &mockAppRepo{apps: apps}

	handler := NewAppHandler(nil, partnerRepo, appRepo, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.ListApps(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var resp map[string]interface{}
	_ = json.NewDecoder(rec.Body).Decode(&resp)

	appsResp, ok := resp["apps"].([]interface{})
	if !ok {
		t.Fatal("expected apps array in response")
	}

	if len(appsResp) != 2 {
		t.Errorf("expected 2 apps, got %d", len(appsResp))
	}
}

func TestAppHandler_ListApps_NoPartnerAccount(t *testing.T) {
	partnerRepo := &mockPartnerRepoForApp{findErr: persistence.ErrPartnerAccountNotFound}
	handler := NewAppHandler(nil, partnerRepo, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	user := &entity.User{ID: uuid.New(), Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.ListApps(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestAppHandler_ListApps_NoUser(t *testing.T) {
	handler := NewAppHandler(nil, nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	rec := httptest.NewRecorder()
	handler.ListApps(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected status %d, got %d", http.StatusUnauthorized, rec.Code)
	}
}

// TestAppHandler_UpdateStoreSlug covers the slug endpoint that unblocks review sync
// (RPT-REVIEWS-1): a plain slug is accepted, a pasted App Store URL is normalized to
// its slug segment, and garbage is rejected 400.
func TestAppHandler_UpdateStoreSlug(t *testing.T) {
	pa := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	appID := uuid.New()
	app := &entity.App{ID: appID, PartnerAccountID: pa.ID, Name: "Zoko"}
	h := NewAppHandler(nil, &mockPartnerRepoForSub{account: pa}, &mockAppRepoForSub{app: app}, nil)

	do := func(body string) (*httptest.ResponseRecorder, map[string]interface{}) {
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/apps/"+appID.String()+"/store-slug", bytes.NewBufferString(body))
		req = withURLParam(req, "appID", appID.String())
		req = req.WithContext(contextWithUser(req.Context(), &entity.User{ID: pa.UserID, Role: valueobject.RoleOwner}))
		rec := httptest.NewRecorder()
		h.UpdateStoreSlug(rec, req)
		var resp map[string]interface{}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return rec, resp
	}

	// Plain slug accepted + persisted onto the app.
	rec, resp := do(`{"app_store_slug":"zoko"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid slug: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if resp["app_store_slug"] != "zoko" || app.AppStoreSlug != "zoko" {
		t.Errorf("slug not set: resp=%v app=%q", resp["app_store_slug"], app.AppStoreSlug)
	}

	// A pasted App Store URL is normalized to just the slug segment.
	rec, resp = do(`{"app_store_slug":"https://apps.shopify.com/klaviyo-email-marketing/reviews?foo=1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("url slug: expected 200, got %d", rec.Code)
	}
	if resp["app_store_slug"] != "klaviyo-email-marketing" {
		t.Errorf("url not normalized: got %v", resp["app_store_slug"])
	}

	// Garbage (spaces/punctuation) is rejected.
	if rec, _ := do(`{"app_store_slug":"Not A Slug!"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid slug: expected 400, got %d", rec.Code)
	}
	// Empty is rejected too.
	if rec, _ := do(`{"app_store_slug":"  "}`); rec.Code != http.StatusBadRequest {
		t.Errorf("empty slug: expected 400, got %d", rec.Code)
	}
}

func (m *mockAppRepo) UpdateInstallCount(ctx context.Context, appID uuid.UUID, count int) error {
	return nil
}

// ListApps must tell the client which app is the demo app. The toggle is
// client-side and unpersisted today, so after Stage A the demo app's EXISTENCE
// is the only state there is — and the client cannot label, banner or
// special-case an app it cannot identify. Stage B's banner reads this field, so
// without it Stage B cannot begin, and in the meantime a demo app appears in the
// switcher as an ordinary store with real-looking revenue.
func TestAppHandler_ListApps_ExposesIsDemo(t *testing.T) {
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}

	apps := []*entity.App{
		{ID: uuid.New(), PartnerAccountID: partnerAccount.ID, PartnerAppID: "gid://partners/App/123", Name: "App One", TrackingEnabled: true, CreatedAt: time.Now()},
		{ID: uuid.New(), PartnerAccountID: partnerAccount.ID, PartnerAppID: "gid://partners/App/lg-demo", Name: "[DEMO] Sample App", IsDemo: true, CreatedAt: time.Now()},
	}

	handler := NewAppHandler(nil, &mockPartnerRepoForApp{account: partnerAccount}, &mockAppRepo{apps: apps}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.ListApps(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}

	var resp struct {
		Apps []struct {
			Name   string `json:"name"`
			IsDemo bool   `json:"is_demo"`
		} `json:"apps"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Apps) != 2 {
		t.Fatalf("expected both apps listed (the demo app belongs in the switcher), got %d", len(resp.Apps))
	}
	if resp.Apps[0].IsDemo {
		t.Errorf("real app %q reported is_demo=true", resp.Apps[0].Name)
	}
	if !resp.Apps[1].IsDemo {
		t.Errorf("demo app %q reported is_demo=false; the client cannot label it", resp.Apps[1].Name)
	}
}

// F49: the sync badge was always green because no endpoint emitted
// sync_status/last_sync_at and the Flutter client defaulted them to
// 'synced'/null. ListApps must now populate both from the latest full_sync
// job for the app — this pins the server-side writer, not just the client
// default (per the plan's required mutation #2: removing the writer must
// make THIS test fail, naming sync_status).
func TestAppHandler_ListApps_SyncStatus(t *testing.T) {
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{
		ID: uuid.New(), PartnerAccountID: partnerAccount.ID,
		PartnerAppID: "gid://partners/App/123", Name: "App One",
		TrackingEnabled: true, CreatedAt: time.Now(),
	}

	syncJobRepo := newMockSyncJobRepoForHandler()
	completedAt := time.Now().Add(-1 * time.Hour).UTC()
	completedJob := entity.NewSyncJob(app.ID, partnerAccount.UserID, partnerAccount.ID, entity.SyncJobTypeFullSync, 0)
	completedJob.Status = entity.SyncJobStatusCompleted
	completedJob.CreatedAt = time.Now().Add(-2 * time.Hour).UTC()
	completedJob.CompletedAt = &completedAt
	syncJobRepo.jobs[completedJob.ID] = completedJob

	handler := NewAppHandler(nil, &mockPartnerRepoForApp{account: partnerAccount}, &mockAppRepo{apps: []*entity.App{app}}, nil)
	handler.SetSyncJobRepo(syncJobRepo)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.ListApps(rec, req)

	var resp struct {
		Apps []struct {
			SyncStatus string `json:"sync_status"`
			LastSyncAt string `json:"last_sync_at"`
		} `json:"apps"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Apps) != 1 {
		t.Fatalf("expected 1 app, got %d", len(resp.Apps))
	}
	if resp.Apps[0].SyncStatus != "synced" {
		t.Errorf(`sync_status = %q, want "synced" (latest full_sync job completed)`, resp.Apps[0].SyncStatus)
	}
	if resp.Apps[0].LastSyncAt == "" {
		t.Errorf("last_sync_at is empty; expected the completed job's completion time")
	}

	// Now a newer full_sync job fails. sync_status must reflect the failure,
	// not stay "synced" from the older completed job — and last_sync_at must
	// still report the LAST SUCCESSFUL sync (not go blank), since that is
	// what "when did data here last actually update" means.
	failedJob := entity.NewSyncJob(app.ID, partnerAccount.UserID, partnerAccount.ID, entity.SyncJobTypeFullSync, 0)
	failedJob.Status = entity.SyncJobStatusFailed
	failedJob.CreatedAt = time.Now().UTC()
	syncJobRepo.jobs[failedJob.ID] = failedJob

	rec2 := httptest.NewRecorder()
	handler.ListApps(rec2, req)
	var resp2 struct {
		Apps []struct {
			SyncStatus string `json:"sync_status"`
			LastSyncAt string `json:"last_sync_at"`
		} `json:"apps"`
	}
	if err := json.NewDecoder(rec2.Body).Decode(&resp2); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp2.Apps[0].SyncStatus != "failed" {
		t.Errorf(`sync_status = %q, want "failed" after the latest full_sync job failed`, resp2.Apps[0].SyncStatus)
	}
	if resp2.Apps[0].LastSyncAt == "" {
		t.Errorf("last_sync_at went blank after a later sync failed; it should still report the last successful sync")
	}
}

// F49, never-synced case: an app with no full_sync job at all must report
// sync_status "never" (and no last_sync_at) rather than the client's old
// default of "synced" — which would have shown a green badge for an app that
// has never completed a sync.
func TestAppHandler_ListApps_SyncStatusNeverSynced(t *testing.T) {
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{
		ID: uuid.New(), PartnerAccountID: partnerAccount.ID,
		PartnerAppID: "gid://partners/App/999", Name: "Never Synced",
		TrackingEnabled: true, CreatedAt: time.Now(),
	}

	handler := NewAppHandler(nil, &mockPartnerRepoForApp{account: partnerAccount}, &mockAppRepo{apps: []*entity.App{app}}, nil)
	handler.SetSyncJobRepo(newMockSyncJobRepoForHandler())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))

	rec := httptest.NewRecorder()
	handler.ListApps(rec, req)

	var resp struct {
		Apps []struct {
			SyncStatus string          `json:"sync_status"`
			LastSyncAt *string         `json:"last_sync_at"`
			Raw        json.RawMessage `json:"-"`
		} `json:"apps"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Apps[0].SyncStatus != "never" {
		t.Errorf(`sync_status = %q, want "never" for an app with no full_sync job`, resp.Apps[0].SyncStatus)
	}
	if resp.Apps[0].LastSyncAt != nil {
		t.Errorf("last_sync_at = %v, want absent for a never-synced app", *resp.Apps[0].LastSyncAt)
	}
}

// Webhook identity (F74) is not exercised here: no token ever resolves and
// nothing mints one, which is the production default.
func (m *mockAppRepo) FindByWebhookTokenHash(context.Context, string) (*entity.App, error) {
	return nil, persistence.ErrAppNotFound
}
func (m *mockAppRepo) SetWebhookTokenHash(context.Context, uuid.UUID, string) error { return nil }
