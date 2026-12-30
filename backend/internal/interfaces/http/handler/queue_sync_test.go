package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// --- Mocks for QueueSyncHandler ---

type mockSyncJobRepoForHandler struct {
	jobs    map[uuid.UUID]*entity.SyncJob
	created []*entity.SyncJob
}

func newMockSyncJobRepoForHandler() *mockSyncJobRepoForHandler {
	return &mockSyncJobRepoForHandler{jobs: make(map[uuid.UUID]*entity.SyncJob)}
}

func (m *mockSyncJobRepoForHandler) Create(_ context.Context, job *entity.SyncJob) error {
	m.jobs[job.ID] = job
	m.created = append(m.created, job)
	return nil
}
func (m *mockSyncJobRepoForHandler) FindByID(_ context.Context, id uuid.UUID) (*entity.SyncJob, error) {
	if j, ok := m.jobs[id]; ok {
		return j, nil
	}
	return nil, fmt.Errorf("not found")
}
func (m *mockSyncJobRepoForHandler) FindByStatus(_ context.Context, status entity.SyncJobStatus) ([]*entity.SyncJob, error) {
	var result []*entity.SyncJob
	for _, j := range m.jobs {
		if j.Status == status {
			result = append(result, j)
		}
	}
	return result, nil
}
func (m *mockSyncJobRepoForHandler) FindActiveByAppIDAndType(_ context.Context, appID uuid.UUID, jobType string) (*entity.SyncJob, error) {
	for _, j := range m.jobs {
		if j.AppID == appID && j.JobType == jobType && !j.IsTerminal() {
			return j, nil
		}
	}
	return nil, nil
}
func (m *mockSyncJobRepoForHandler) FindByParentJobID(_ context.Context, _ uuid.UUID) ([]*entity.SyncJob, error) {
	return nil, nil
}
func (m *mockSyncJobRepoForHandler) ListByAppID(_ context.Context, appID uuid.UUID, status string, jobType string, limit, offset int) ([]*entity.SyncJob, int, error) {
	var result []*entity.SyncJob
	for _, j := range m.jobs {
		if j.AppID != appID {
			continue
		}
		if status != "" && string(j.Status) != status {
			continue
		}
		if jobType != "" && j.JobType != jobType {
			continue
		}
		result = append(result, j)
	}
	// Mirrors the real repository's ORDER BY created_at DESC — appSyncStatus
	// (F49) relies on "most recent" meaning something.
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	total := len(result)
	if offset >= len(result) {
		return nil, total, nil
	}
	end := offset + limit
	if end > len(result) {
		end = len(result)
	}
	if end < offset {
		end = offset
	}
	return result[offset:end], total, nil
}
func (m *mockSyncJobRepoForHandler) UpdateStatus(_ context.Context, id uuid.UUID, status entity.SyncJobStatus) error {
	if j, ok := m.jobs[id]; ok {
		j.Status = status
	}
	return nil
}
func (m *mockSyncJobRepoForHandler) UpdateProgress(_ context.Context, id uuid.UUID, total, completed int) error {
	if j, ok := m.jobs[id]; ok {
		j.TotalItems = total
		j.CompletedItems = completed
	}
	return nil
}
func (m *mockSyncJobRepoForHandler) MarkStarted(_ context.Context, id uuid.UUID, workerID string) error {
	if j, ok := m.jobs[id]; ok {
		j.Status = entity.SyncJobStatusProcessing
		j.WorkerID = workerID
		now := time.Now().UTC()
		j.StartedAt = &now
	}
	return nil
}
func (m *mockSyncJobRepoForHandler) MarkCompleted(_ context.Context, id uuid.UUID) error {
	if j, ok := m.jobs[id]; ok {
		j.Status = entity.SyncJobStatusCompleted
		now := time.Now().UTC()
		j.CompletedAt = &now
	}
	return nil
}
func (m *mockSyncJobRepoForHandler) MarkFailed(_ context.Context, id uuid.UUID, errMsg string) error {
	if j, ok := m.jobs[id]; ok {
		j.Status = entity.SyncJobStatusFailed
		j.ErrorMessage = errMsg
		now := time.Now().UTC()
		j.CompletedAt = &now
	}
	return nil
}
func (m *mockSyncJobRepoForHandler) MarkPendingIfProcessing(_ context.Context, id uuid.UUID) error {
	if j, ok := m.jobs[id]; ok {
		if j.Status == entity.SyncJobStatusProcessing {
			j.Status = entity.SyncJobStatusPending
			j.WorkerID = ""
			j.StartedAt = nil
		}
	}
	return nil
}

type mockAppRepoForQueueSync struct {
	apps map[uuid.UUID]*entity.App
}

func (m *mockAppRepoForQueueSync) Create(_ context.Context, _ *entity.App) error { return nil }
func (m *mockAppRepoForQueueSync) FindByID(_ context.Context, id uuid.UUID) (*entity.App, error) {
	if a, ok := m.apps[id]; ok {
		return a, nil
	}
	return nil, persistence.ErrAppNotFound
}
func (m *mockAppRepoForQueueSync) FindByPartnerAccountID(_ context.Context, _ uuid.UUID) ([]*entity.App, error) {
	return nil, nil
}
func (m *mockAppRepoForQueueSync) FindByPartnerAppID(_ context.Context, _ uuid.UUID, _ string) (*entity.App, error) {
	return nil, fmt.Errorf("not found")
}
func (m *mockAppRepoForQueueSync) FindAllByPartnerAppID(_ context.Context, _ string) ([]*entity.App, error) {
	return nil, nil
}
func (m *mockAppRepoForQueueSync) Update(_ context.Context, _ *entity.App) error { return nil }
func (m *mockAppRepoForQueueSync) Delete(_ context.Context, _ uuid.UUID) error   { return nil }

type mockPartnerRepoForQueueSync struct {
	accounts map[uuid.UUID]*entity.PartnerAccount // keyed by UserID
}

func (m *mockPartnerRepoForQueueSync) Create(_ context.Context, _ *entity.PartnerAccount) error {
	return nil
}
func (m *mockPartnerRepoForQueueSync) FindByID(_ context.Context, id uuid.UUID) (*entity.PartnerAccount, error) {
	for _, a := range m.accounts {
		if a.ID == id {
			return a, nil
		}
	}
	return nil, persistence.ErrPartnerAccountNotFound
}
func (m *mockPartnerRepoForQueueSync) FindByUserID(_ context.Context, userID uuid.UUID) (*entity.PartnerAccount, error) {
	if a, ok := m.accounts[userID]; ok {
		return a, nil
	}
	return nil, persistence.ErrPartnerAccountNotFound
}
func (m *mockPartnerRepoForQueueSync) FindByOrgID(_ context.Context, _ uuid.UUID) (*entity.PartnerAccount, error) {
	return nil, persistence.ErrPartnerAccountNotFound
}
func (m *mockPartnerRepoForQueueSync) FindByPartnerID(_ context.Context, _ string) (*entity.PartnerAccount, error) {
	return nil, persistence.ErrPartnerAccountNotFound
}
func (m *mockPartnerRepoForQueueSync) Update(_ context.Context, _ *entity.PartnerAccount) error {
	return nil
}
func (m *mockPartnerRepoForQueueSync) Delete(_ context.Context, _ uuid.UUID) error { return nil }
func (m *mockPartnerRepoForQueueSync) GetAllIDs(_ context.Context) ([]uuid.UUID, error) {
	return nil, nil
}

// --- Test helpers ---

func setupHandlerTest(t *testing.T) (
	*QueueSyncHandler,
	*mockSyncJobRepoForHandler,
	*mockAppRepoForQueueSync,
	*mockPartnerRepoForQueueSync,
	*entity.User,
	*entity.PartnerAccount,
	*entity.App,
) {
	t.Helper()

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)

	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { client.Close() })

	syncJobRepo := newMockSyncJobRepoForHandler()
	appRepo := &mockAppRepoForQueueSync{apps: make(map[uuid.UUID]*entity.App)}
	partnerRepo := &mockPartnerRepoForQueueSync{accounts: make(map[uuid.UUID]*entity.PartnerAccount)}

	userID := uuid.New()
	partnerAccountID := uuid.New()
	appID := uuid.New()

	user := &entity.User{ID: userID, Email: "test@test.com", Role: valueobject.RoleOwner}
	partner := &entity.PartnerAccount{
		ID:     partnerAccountID,
		UserID: userID,
	}
	app := &entity.App{
		ID:               appID,
		PartnerAccountID: partnerAccountID,
		Name:             "Test App",
		// entity.NewApp sets TrackingEnabled true; a struct literal defaults it to
		// false, and every sync entry point now refuses an untracked app (F121).
		TrackingEnabled: true,
	}

	appRepo.apps[appID] = app
	partnerRepo.accounts[userID] = partner

	lockManager := queue.NewLockManager(client)
	progressTracker := queue.NewProgressTracker(client, syncJobRepo, 0, 0)

	queueSyncService := service.NewQueueSyncService(
		syncJobRepo, appRepo, partnerRepo, client, lockManager, progressTracker,
	)

	handler := NewQueueSyncHandler(queueSyncService, partnerRepo, appRepo)

	return handler, syncJobRepo, appRepo, partnerRepo, user, partner, app
}

func makeRequest(t *testing.T, handler http.HandlerFunc, method, path string, user *entity.User, chiParams map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)

	// Set user context
	if user != nil {
		ctx := middleware.SetUserContext(req.Context(), user)
		req = req.WithContext(ctx)
	}

	// Set chi URL params
	if len(chiParams) > 0 {
		rctx := chi.NewRouteContext()
		for k, v := range chiParams {
			rctx.URLParams.Add(k, v)
		}
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	}

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

// --- Tests ---

func TestQueueSync_EnqueueSync_Success(t *testing.T) {
	h, syncJobRepo, _, _, user, _, app := setupHandlerTest(t)

	rr := makeRequest(t, h.EnqueueSync, "POST",
		"/api/v1/sync/enqueue/"+app.ID.String()+"?type=full",
		user, map[string]string{"appID": app.ID.String()})

	if rr.Code != http.StatusAccepted {
		t.Fatalf("Expected 202, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&resp)
	if resp["job_type"] != entity.SyncJobTypeFullSync {
		t.Errorf("Expected job_type %q, got %q", entity.SyncJobTypeFullSync, resp["job_type"])
	}
	if resp["status"] != string(entity.SyncJobStatusPending) {
		t.Errorf("Expected status pending, got %q", resp["status"])
	}

	// Verify job was created in repo
	if len(syncJobRepo.created) != 1 {
		t.Fatalf("Expected 1 created job, got %d", len(syncJobRepo.created))
	}
}

// F38: the client (SyncJob.fromJson, sync_status_service.dart) reads
// json['id'] from every sync-job response. EnqueueSync used to hand-roll its
// own map keyed "job_id" instead, so the one field the client actually
// parses was never in the response; job.id became the string "null" and
// Cancel posted to /sync/jobs/null/cancel, which 400s. This pins the "id"
// key existing and matching the created job, and "job_id" staying present
// for any pre-existing caller relying on it.
func TestQueueSync_EnqueueSync_ResponseHasIDKeyClientReads(t *testing.T) {
	h, syncJobRepo, _, _, user, _, app := setupHandlerTest(t)

	rr := makeRequest(t, h.EnqueueSync, "POST",
		"/api/v1/sync/enqueue/"+app.ID.String()+"?type=full",
		user, map[string]string{"appID": app.ID.String()})

	if rr.Code != http.StatusAccepted {
		t.Fatalf("Expected 202, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if len(syncJobRepo.created) != 1 {
		t.Fatalf("Expected 1 created job, got %d", len(syncJobRepo.created))
	}
	wantID := syncJobRepo.created[0].ID.String()

	id, ok := resp["id"].(string)
	if !ok {
		t.Fatalf(`response has no "id" key (the key SyncJob.fromJson reads) — got keys %v`, keysOf(resp))
	}
	if id != wantID {
		t.Errorf(`"id" = %q, want %q`, id, wantID)
	}
	if id == "null" {
		t.Fatalf(`"id" is the literal string "null" — this is exactly the F38 symptom`)
	}

	if jobID, ok := resp["job_id"].(string); !ok || jobID != wantID {
		t.Errorf(`"job_id" should still be present for back-compat, got %v`, resp["job_id"])
	}
}

func keysOf(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func TestQueueSync_EnqueueSync_Duplicate(t *testing.T) {
	h, syncJobRepo, _, _, user, partner, app := setupHandlerTest(t)

	// Pre-create an active job
	existingJob := entity.NewSyncJob(app.ID, user.ID, partner.ID, entity.SyncJobTypeFullSync, 0)
	syncJobRepo.jobs[existingJob.ID] = existingJob

	rr := makeRequest(t, h.EnqueueSync, "POST",
		"/api/v1/sync/enqueue/"+app.ID.String()+"?type=full",
		user, map[string]string{"appID": app.ID.String()})

	if rr.Code != http.StatusConflict {
		t.Fatalf("Expected 409, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestQueueSync_EnqueueSync_Unauthorized(t *testing.T) {
	h, _, _, _, _, _, app := setupHandlerTest(t)

	rr := makeRequest(t, h.EnqueueSync, "POST",
		"/api/v1/sync/enqueue/"+app.ID.String(),
		nil, map[string]string{"appID": app.ID.String()})

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401, got %d", rr.Code)
	}
}

func TestQueueSync_EnqueueSync_ForbiddenApp(t *testing.T) {
	h, _, appRepo, _, _, _, _ := setupHandlerTest(t)

	// Create a different user
	otherUser := &entity.User{ID: uuid.New(), Email: "other@test.com", Role: valueobject.RoleOwner}

	// App belongs to a different partner
	otherApp := &entity.App{
		ID:               uuid.New(),
		PartnerAccountID: uuid.New(), // Different partner
		Name:             "Other App",
		// entity.NewApp sets TrackingEnabled true; a struct literal defaults it to
		// false, and every sync entry point now refuses an untracked app (F121).
		TrackingEnabled: true,
	}
	appRepo.apps[otherApp.ID] = otherApp

	rr := makeRequest(t, h.EnqueueSync, "POST",
		"/api/v1/sync/enqueue/"+otherApp.ID.String(),
		otherUser, map[string]string{"appID": otherApp.ID.String()})

	// Should fail because otherUser has no partner account
	if rr.Code != http.StatusNotFound {
		t.Fatalf("Expected 404 (no partner), got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestQueueSync_GetJobStatus_Success(t *testing.T) {
	h, syncJobRepo, _, _, user, partner, app := setupHandlerTest(t)

	job := entity.NewSyncJob(app.ID, user.ID, partner.ID, entity.SyncJobTypeTransactionSync, 0)
	syncJobRepo.jobs[job.ID] = job

	rr := makeRequest(t, h.GetJobStatus, "GET",
		"/api/v1/sync/jobs/"+job.ID.String(),
		user, map[string]string{"jobID": job.ID.String()})

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&resp)
	if resp["id"] != job.ID.String() {
		t.Errorf("Expected job ID %s, got %s", job.ID, resp["id"])
	}
}

func TestQueueSync_GetJobStatus_TenantIsolation(t *testing.T) {
	h, syncJobRepo, _, _, _, partner, app := setupHandlerTest(t)

	// Job belongs to a different user
	otherUserID := uuid.New()
	job := entity.NewSyncJob(app.ID, otherUserID, partner.ID, entity.SyncJobTypeTransactionSync, 0)
	syncJobRepo.jobs[job.ID] = job

	// Try to access with the test user (different from job's user)
	testUser := &entity.User{ID: uuid.New(), Email: "test@test.com", Role: valueobject.RoleOwner}
	rr := makeRequest(t, h.GetJobStatus, "GET",
		"/api/v1/sync/jobs/"+job.ID.String(),
		testUser, map[string]string{"jobID": job.ID.String()})

	if rr.Code != http.StatusForbidden {
		t.Fatalf("Expected 403, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestQueueSync_GetJobProgress_Success(t *testing.T) {
	h, syncJobRepo, _, _, user, partner, app := setupHandlerTest(t)

	job := entity.NewSyncJob(app.ID, user.ID, partner.ID, entity.SyncJobTypeTransactionSync, 0)
	job.TotalItems = 100
	job.CompletedItems = 50
	syncJobRepo.jobs[job.ID] = job

	rr := makeRequest(t, h.GetJobProgress, "GET",
		"/api/v1/sync/jobs/"+job.ID.String()+"/progress",
		user, map[string]string{"jobID": job.ID.String()})

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&resp)
	if int(resp["total"].(float64)) != 100 {
		t.Errorf("Expected total 100, got %v", resp["total"])
	}
	if int(resp["completed"].(float64)) != 50 {
		t.Errorf("Expected completed 50, got %v", resp["completed"])
	}
}

func TestQueueSync_ListJobs_Success(t *testing.T) {
	h, syncJobRepo, _, _, user, partner, app := setupHandlerTest(t)

	// Create a few jobs
	for i := 0; i < 3; i++ {
		j := entity.NewSyncJob(app.ID, user.ID, partner.ID, entity.SyncJobTypeTransactionSync, 0)
		j.Status = entity.SyncJobStatusCompleted
		syncJobRepo.jobs[j.ID] = j
	}

	rr := makeRequest(t, h.ListJobs, "GET",
		"/api/v1/sync/jobs?app_id="+app.ID.String()+"&limit=10",
		user, nil)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&resp)
	jobs := resp["jobs"].([]interface{})
	if len(jobs) != 3 {
		t.Errorf("Expected 3 jobs, got %d", len(jobs))
	}
	if int(resp["total"].(float64)) != 3 {
		t.Errorf("Expected total 3, got %v", resp["total"])
	}
}

func TestQueueSync_ListJobs_MissingAppID(t *testing.T) {
	h, _, _, _, user, _, _ := setupHandlerTest(t)

	rr := makeRequest(t, h.ListJobs, "GET",
		"/api/v1/sync/jobs",
		user, nil)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("Expected 400, got %d", rr.Code)
	}
}

func TestQueueSync_CancelJob_Success(t *testing.T) {
	h, syncJobRepo, _, _, user, partner, app := setupHandlerTest(t)

	job := entity.NewSyncJob(app.ID, user.ID, partner.ID, entity.SyncJobTypeTransactionSync, 0)
	job.Status = entity.SyncJobStatusProcessing
	syncJobRepo.jobs[job.ID] = job

	rr := makeRequest(t, h.CancelJob, "POST",
		"/api/v1/sync/jobs/"+job.ID.String()+"/cancel",
		user, map[string]string{"jobID": job.ID.String()})

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d: %s", rr.Code, rr.Body.String())
	}

	// Verify job was cancelled
	if job.Status != entity.SyncJobStatusCancelled {
		t.Errorf("Expected cancelled, got %s", job.Status)
	}
}

func TestQueueSync_CancelJob_AlreadyCompleted(t *testing.T) {
	h, syncJobRepo, _, _, user, partner, app := setupHandlerTest(t)

	job := entity.NewSyncJob(app.ID, user.ID, partner.ID, entity.SyncJobTypeTransactionSync, 0)
	job.Status = entity.SyncJobStatusCompleted
	syncJobRepo.jobs[job.ID] = job

	rr := makeRequest(t, h.CancelJob, "POST",
		"/api/v1/sync/jobs/"+job.ID.String()+"/cancel",
		user, map[string]string{"jobID": job.ID.String()})

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("Expected 400, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestQueueSync_EnqueueSync_TypeMapping(t *testing.T) {
	tests := []struct {
		queryType   string
		wantJobType string
	}{
		{"full", entity.SyncJobTypeFullSync},
		{"transaction", entity.SyncJobTypeTransactionSync},
		{"snapshot", entity.SyncJobTypeSnapshotSync},
		{"event", entity.SyncJobTypeEventSync},
		{"review", entity.SyncJobTypeReviewSync},
		{"", entity.SyncJobTypeFullSync}, // default
	}

	for _, tt := range tests {
		t.Run(tt.queryType, func(t *testing.T) {
			h, _, _, _, user, _, app := setupHandlerTest(t)

			path := "/api/v1/sync/enqueue/" + app.ID.String()
			if tt.queryType != "" {
				path += "?type=" + tt.queryType
			}

			rr := makeRequest(t, h.EnqueueSync, "POST", path,
				user, map[string]string{"appID": app.ID.String()})

			if rr.Code != http.StatusAccepted {
				t.Fatalf("Expected 202, got %d: %s", rr.Code, rr.Body.String())
			}

			var resp map[string]interface{}
			_ = json.NewDecoder(rr.Body).Decode(&resp)
			if resp["job_type"] != tt.wantJobType {
				t.Errorf("Expected job_type %q, got %q", tt.wantJobType, resp["job_type"])
			}
		})
	}
}

// Suppress unused import warning
var _ repository.SyncJobRepository = (*mockSyncJobRepoForHandler)(nil)

func (m *mockAppRepoForQueueSync) UpdateInstallCount(ctx context.Context, appID uuid.UUID, count int) error {
	return nil
}

// TestQueueSync_EnqueueSync_PersistsRequestID is the origin-of-correlation guard: the
// request id on ctx (set by RequestLogger) must be written onto the enqueued Redis
// payload, so a sync's processor logs can later be tied back to the triggering request.
// A regression that dropped logging.RequestIDFromContext(ctx) or the RequestID json tag
// would otherwise pass every other test.
func TestQueueSync_EnqueueSync_PersistsRequestID(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { client.Close() })

	syncJobRepo := newMockSyncJobRepoForHandler()
	// The app has to exist in the repo: EnqueueSync now looks it up to refuse demo
	// apps, and reports a lookup failure rather than assuming "not a demo app".
	// In production the handler has already loaded and tenancy-checked this app
	// before calling through, so an empty repo here was the harness diverging from
	// the real caller, not a behaviour this test meant to pin.
	appID := uuid.New()
	appRepo := &mockAppRepoForQueueSync{apps: map[uuid.UUID]*entity.App{
		// TrackingEnabled must be set: a struct literal defaults it to false and
		// every sync entry point now refuses an untracked app (F121).
		appID: {ID: appID, Name: "Test App", TrackingEnabled: true},
	}}
	svc := service.NewQueueSyncService(
		syncJobRepo,
		appRepo,
		&mockPartnerRepoForQueueSync{accounts: make(map[uuid.UUID]*entity.PartnerAccount)},
		client,
		queue.NewLockManager(client),
		queue.NewProgressTracker(client, syncJobRepo, 0, 0),
	)

	const reqID = "req-corr-1"
	ctx := logging.ContextWithRequestID(context.Background(), reqID)
	if _, err := svc.EnqueueSync(ctx, appID, uuid.New(), uuid.New(), entity.SyncJobTypeFullSync, 1); err != nil {
		t.Fatalf("EnqueueSync: %v", err)
	}

	// Read the enqueued payload back out of Redis and assert it carries the request id.
	raw, err := client.LRange(context.Background(), queue.FullSyncQueueKey, 0, -1).Result()
	if err != nil || len(raw) != 1 {
		t.Fatalf("expected 1 enqueued payload, got %d (err=%v)", len(raw), err)
	}
	var payload queue.SyncJobPayload
	if err := json.Unmarshal([]byte(raw[0]), &payload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if payload.RequestID != reqID {
		t.Errorf("enqueued RequestID = %q, want %q", payload.RequestID, reqID)
	}
}

// A demo app must not be enqueueable for a sync, asserted at the layer the real
// caller uses.
//
// The guard added to SyncService.SyncApp does NOT cover this. Only three things
// call SyncApp — TriggerSync, SyncAllApps and SyncHandler.SyncApp — and the
// queue route is a separate pipeline end to end: QueueSyncHandler.EnqueueSync →
// QueueSyncService.EnqueueSync → TransactionProcessor.Process, which does its
// own RebuildFromTransactions and its own readModelBuilder.RebuildForApp. So if
// the client enqueues rather than calling the direct route, the demo app is
// re-aged against a stale seeding instant and its eight fake stores are
// published into api_subscription_status — the table the public Revenue API
// serves from.
//
// That is the fourth time on this project a check has been keyed to a path or
// identifier the real caller does not use, so this test deliberately goes
// through the HTTP handler rather than the service.
func TestQueueSyncHandler_EnqueueSync_RefusesADemoApp(t *testing.T) {
	handler, syncJobRepo, appRepo, _, user, _, app := setupHandlerTest(t)

	app.IsDemo = true
	app.Name = "[DEMO] Sample App"
	appRepo.apps[app.ID] = app

	rr := makeRequest(t, handler.EnqueueSync, http.MethodPost,
		"/api/v1/sync/enqueue/"+app.ID.String(), user,
		map[string]string{"appID": app.ID.String()})

	// 409, not just "any error". The first version of this asserted rr.Code < 400
	// and so passed on the 500 the handler actually returned — a deliberate policy
	// refusal reported identically to Postgres being down.
	if rr.Code != http.StatusConflict {
		t.Errorf("enqueueing a sync for a demo app returned %d, want 409; a queued job re-ages the demo and publishes its stores to the public Revenue API", rr.Code)
	}
	if n := len(syncJobRepo.jobs); n != 0 {
		t.Errorf("%d sync jobs were created for a demo app", n)
	}
}

// The queue path must honour TrackingEnabled too. Without it, switching tracking
// off stops nothing: the nightly catch-up enqueues the app regardless, and so
// does any "Sync now" that goes through the queue route (F121).
func TestQueueSyncHandler_EnqueueSync_HonoursTrackingEnabled(t *testing.T) {
	handler, syncJobRepo, appRepo, _, user, _, app := setupHandlerTest(t)

	app.TrackingEnabled = false
	appRepo.apps[app.ID] = app

	rr := makeRequest(t, handler.EnqueueSync, http.MethodPost,
		"/api/v1/sync/enqueue/"+app.ID.String(), user,
		map[string]string{"appID": app.ID.String()})

	if rr.Code != http.StatusConflict {
		t.Errorf("enqueued a sync for an app with tracking switched off: %d, want 409", rr.Code)
	}
	if n := len(syncJobRepo.jobs); n != 0 {
		t.Errorf("%d sync jobs were created for an untracked app", n)
	}
}

// Webhook identity (F74) is not exercised here: no token ever resolves and
// nothing mints one, which is the production default.
func (m *mockAppRepoForQueueSync) FindByWebhookTokenHash(context.Context, string) (*entity.App, error) {
	return nil, persistence.ErrAppNotFound
}
func (m *mockAppRepoForQueueSync) SetWebhookTokenHash(context.Context, uuid.UUID, string) error {
	return nil
}
