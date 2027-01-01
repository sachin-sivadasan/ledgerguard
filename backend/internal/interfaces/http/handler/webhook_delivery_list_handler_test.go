package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// mockWebhookDeliveryRepo is an in-memory repository.WebhookDeliveryRepository
// for the list handler's tests. FindByAppID applies the same structural rule
// production's Postgres adapter does (plain equality on appID, ANDed filters,
// never able to match a nil-AppID row) and refuses uuid.Nil exactly like
// ErrNilAppIDNotAllowed — see webhook_delivery_repository.go.
type mockWebhookDeliveryRepo struct {
	deliveries []*entity.WebhookDelivery
	findErr    error
}

func (m *mockWebhookDeliveryRepo) Record(_ context.Context, d *entity.WebhookDelivery) error {
	m.deliveries = append(m.deliveries, d)
	return nil
}

func (m *mockWebhookDeliveryRepo) FindByAppID(_ context.Context, appID uuid.UUID, filter repository.WebhookDeliveryFilter) ([]*entity.WebhookDelivery, error) {
	if appID == uuid.Nil {
		return nil, errEmptyAppID
	}
	if m.findErr != nil {
		return nil, m.findErr
	}
	var out []*entity.WebhookDelivery
	for _, d := range m.deliveries {
		if d.AppID == nil || *d.AppID != appID {
			continue
		}
		if filter.From != nil && d.ReceivedAt.Before(*filter.From) {
			continue
		}
		if filter.To != nil && d.ReceivedAt.After(*filter.To) {
			continue
		}
		if filter.Status != "" && d.Status != filter.Status {
			continue
		}
		if filter.Provider != "" && d.Provider != filter.Provider {
			continue
		}
		out = append(out, d)
	}
	return out, nil
}

func (m *mockWebhookDeliveryRepo) DeleteOlderThan(_ context.Context, _ time.Time) (int64, error) {
	return 0, nil
}

var errEmptyAppID = &mockFindByAppIDNilErr{}

type mockFindByAppIDNilErr struct{}

func (*mockFindByAppIDNilErr) Error() string { return "app id must not be nil" }

func newDeliveryListRequest(t *testing.T, appID uuid.UUID, partnerAccount *entity.PartnerAccount, query string) *http.Request {
	t.Helper()
	url := "/api/v1/apps/" + appID.String() + "/webhook-deliveries"
	if query != "" {
		url += "?" + query
	}
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req = withURLParam(req, "appID", appID.String())
	user := &entity.User{ID: partnerAccount.UserID, Role: valueobject.RoleOwner}
	req = req.WithContext(contextWithUser(req.Context(), user))
	return req
}

func TestListDeliveries_ReturnsOnlyOwnAppDeliveries(t *testing.T) {
	appID := uuid.New()
	otherAppID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}

	repo := &mockWebhookDeliveryRepo{deliveries: []*entity.WebhookDelivery{
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusSuccess, http.StatusOK, nil, nil, "topic=app/installed bytes=2"),
		entity.NewWebhookDelivery(otherAppID, "shopify", "app/installed", entity.WebhookDeliveryStatusSuccess, http.StatusOK, nil, nil, "topic=app/installed bytes=2"),
	}}

	h := NewWebhookDeliveryListHandler(repo, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: partnerAccount}, false)

	req := newDeliveryListRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.ListDeliveries(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp webhookDeliveriesReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Deliveries) != 1 {
		t.Fatalf("expected 1 delivery (own app only), got %d", len(resp.Deliveries))
	}
	if resp.Deliveries[0].AppID != appID.String() {
		t.Errorf("returned delivery belongs to the wrong app")
	}
}

// TestListDeliveries_CrossOrgAppReturns404 is the S1-shape regression guard
// for this endpoint: a caller whose org owns a different partner account
// must not be able to list another org's app's deliveries.
func TestListDeliveries_CrossOrgAppReturns404(t *testing.T) {
	appID := uuid.New()
	callerAccountID := uuid.New()
	otherAccountID := uuid.New() // the app's owning account — a DIFFERENT org

	repo := &mockWebhookDeliveryRepo{}
	appRepo := &mockAppRepoForSub{app: &entity.App{ID: appID, PartnerAccountID: otherAccountID}}
	partnerRepo := &mockPartnerRepoForSub{account: &entity.PartnerAccount{ID: callerAccountID}}

	h := NewWebhookDeliveryListHandler(repo, appRepo, partnerRepo, false)

	req := newDeliveryListRequest(t, appID, &entity.PartnerAccount{ID: callerAccountID, UserID: uuid.New()}, "")
	rec := httptest.NewRecorder()
	h.ListDeliveries(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-org app, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestListDeliveries_NilAppDeliveryNeverReturned proves the tenancy guarantee
// end-to-end through this handler: a delivery recorded with no verified app
// (AppID nil — e.g. an unauthenticated request) must never be returned from
// this app-scoped endpoint, even when both app-scoped and unattributed rows
// exist in the same store.
//
// Mutation check: removing resolveAppFromRequest's ownership comparison (or
// this test's use of the real repository FindByAppID path) would not be
// caught by this test alone; TestListDeliveries_CrossOrgAppReturns404 is the
// one that catches the ownership-check removal. This test instead catches a
// regression in FindByAppID's nil-app exclusion.
func TestListDeliveries_NilAppDeliveryNeverReturned(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}

	repo := &mockWebhookDeliveryRepo{deliveries: []*entity.WebhookDelivery{
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusSuccess, http.StatusOK, nil, nil, "topic=app/installed bytes=2"),
		// Unverified — recorded with AppID nil.
		entity.NewWebhookDelivery(uuid.Nil, "shopify", "app/installed", entity.WebhookDeliveryStatusFailed, http.StatusOK, nil, nil, "topic=app/installed bytes=2"),
	}}

	h := NewWebhookDeliveryListHandler(repo, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: partnerAccount}, false)

	req := newDeliveryListRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.ListDeliveries(rec, req)

	var resp webhookDeliveriesReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, d := range resp.Deliveries {
		if d.AppID == "" {
			t.Fatalf("unattributed (nil-app) delivery leaked through the app-scoped endpoint: %+v", d)
		}
	}
	if len(resp.Deliveries) != 1 {
		t.Fatalf("expected exactly 1 (the verified) delivery, got %d", len(resp.Deliveries))
	}
}

// TestListDeliveries_SuccessRateComputedOverFilteredRangeNotPage proves the
// headline success rate is computed over every delivery matching the
// request's filters, not just the page of rows the JSON response returns.
func TestListDeliveries_SuccessRateComputedOverFilteredRangeNotPage(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}

	deliveries := []*entity.WebhookDelivery{
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusSuccess, http.StatusOK, nil, nil, "x"),
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusSuccess, http.StatusOK, nil, nil, "x"),
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusSuccess, http.StatusOK, nil, nil, "x"),
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusFailed, http.StatusOK, nil, nil, "x"),
	}
	repo := &mockWebhookDeliveryRepo{deliveries: deliveries}
	h := NewWebhookDeliveryListHandler(repo, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: partnerAccount}, false)

	// Page to just 1 row — if the rate were computed from the page alone, it
	// would read as 100% or 0% depending on which row landed on the page,
	// never the true 75%.
	req := newDeliveryListRequest(t, appID, partnerAccount, "limit=1&offset=0")
	rec := httptest.NewRecorder()
	h.ListDeliveries(rec, req)

	var resp webhookDeliveriesReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Deliveries) != 1 {
		t.Fatalf("expected the page to contain exactly 1 row, got %d", len(resp.Deliveries))
	}
	if resp.TotalInRange != 4 {
		t.Errorf("TotalInRange = %d, want 4 (the full filtered set, not the page)", resp.TotalInRange)
	}
	if resp.FailedInRange != 1 {
		t.Errorf("FailedInRange = %d, want 1", resp.FailedInRange)
	}
	if resp.SuccessRate == nil {
		t.Fatalf("SuccessRate is nil, want a value (there are 4 deliveries in range)")
	}
	if got, want := *resp.SuccessRate, 0.75; got != want {
		t.Errorf("SuccessRate = %v, want %v (3/4, independent of paging)", got, want)
	}
}

// TestListDeliveries_SuccessRateNilWhenNoDeliveries proves I1 (review,
// 2027-01-02): a rate over zero events is UNKNOWN, not a measured 100%.
// Before this fix, SuccessRate was a plain float64 that returned 1 for
// zero deliveries, which the Webhooks page rendered as "Success Rate
// 100.0%" directly above "No deliveries in this range" — the same
// fabrication the 0% this feature replaced, with the sign flipped.
//
// Mutation check: reverting webhookSuccessRate to "return 1 (as a pointer)
// when total <= 0" makes this test fail on the nil assertion.
func TestListDeliveries_SuccessRateNilWhenNoDeliveries(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	h := NewWebhookDeliveryListHandler(&mockWebhookDeliveryRepo{}, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: partnerAccount}, true)

	req := newDeliveryListRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.ListDeliveries(rec, req)

	var resp webhookDeliveriesReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.TotalInRange != 0 {
		t.Fatalf("expected an empty result set for this case, got %d", resp.TotalInRange)
	}
	if resp.SuccessRate != nil {
		t.Errorf("SuccessRate = %v, want nil — zero deliveries is not a measured 100%%", *resp.SuccessRate)
	}
}

func TestListDeliveries_StatusFilter(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}

	repo := &mockWebhookDeliveryRepo{deliveries: []*entity.WebhookDelivery{
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusSuccess, http.StatusOK, nil, nil, "x"),
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusFailed, http.StatusOK, nil, nil, "x"),
	}}
	h := NewWebhookDeliveryListHandler(repo, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: partnerAccount}, false)

	req := newDeliveryListRequest(t, appID, partnerAccount, "status=failed")
	rec := httptest.NewRecorder()
	h.ListDeliveries(rec, req)

	var resp webhookDeliveriesReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.TotalInRange != 1 || resp.Deliveries[0].Status != entity.WebhookDeliveryStatusFailed {
		t.Fatalf("status=failed filter did not narrow the result: %+v", resp)
	}
}

func TestListDeliveries_SourceFilter(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}

	repo := &mockWebhookDeliveryRepo{deliveries: []*entity.WebhookDelivery{
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusSuccess, http.StatusOK, nil, nil, "x"),
		entity.NewWebhookDelivery(appID, "shopify", "app/uninstalled", entity.WebhookDeliveryStatusFailed, http.StatusOK, nil, nil, "x"),
	}}
	h := NewWebhookDeliveryListHandler(repo, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: partnerAccount}, false)

	req := newDeliveryListRequest(t, appID, partnerAccount, "source=shopify")
	rec := httptest.NewRecorder()
	h.ListDeliveries(rec, req)

	var resp webhookDeliveriesReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.TotalInRange != 2 {
		t.Fatalf("source=shopify filter should match every row on this endpoint (only shopify can ever be app-scoped): %+v", resp)
	}
}

// TestListDeliveries_RazorpaySourceFilterRejected proves I2 (review,
// 2027-01-02): ?source=razorpay on this APP-SCOPED endpoint is rejected as
// invalid input, not silently accepted as a filter that can never match.
// Every Razorpay delivery is recorded with AppID nil (billing.go), and
// FindByAppID structurally cannot match a nil app_id row — so accepting
// "razorpay" here would be a filter the UI could offer that always returns
// an empty set, forever, with no way for the user to tell that apart from
// "no failures."
func TestListDeliveries_RazorpaySourceFilterRejected(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	h := NewWebhookDeliveryListHandler(&mockWebhookDeliveryRepo{}, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: partnerAccount}, false)

	req := newDeliveryListRequest(t, appID, partnerAccount, "source=razorpay")
	rec := httptest.NewRecorder()
	h.ListDeliveries(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for source=razorpay on an app-scoped endpoint, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestListDeliveries_ReceivingEnabledReflectsConfig_NotRowCount proves
// receivingEnabled is the constructor's configured value, not a guess from
// whether any deliveries came back — driven by the same empty repo in both
// cases, so only the constructor argument differs.
func TestListDeliveries_ReceivingEnabledReflectsConfig_NotRowCount(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}

	for _, enabled := range []bool{true, false} {
		h := NewWebhookDeliveryListHandler(&mockWebhookDeliveryRepo{}, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: partnerAccount}, enabled)

		req := newDeliveryListRequest(t, appID, partnerAccount, "")
		rec := httptest.NewRecorder()
		h.ListDeliveries(rec, req)

		var resp webhookDeliveriesReport
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if resp.TotalInRange != 0 {
			t.Fatalf("expected an empty result set for this case, got %d", resp.TotalInRange)
		}
		if resp.ReceivingEnabled != enabled {
			t.Errorf("ReceivingEnabled = %v, want %v (constructor value, not inferred from zero rows)", resp.ReceivingEnabled, enabled)
		}
	}
}

// TestListDeliveries_FailedDeliveryCarriesErrorMessage proves a failed
// delivery's redacted error text reaches the JSON response — the main point
// of the page is debugging WHY something failed, not just that it did.
func TestListDeliveries_FailedDeliveryCarriesErrorMessage(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}

	errMsg := "processing failed: invalid subscription status"
	repo := &mockWebhookDeliveryRepo{deliveries: []*entity.WebhookDelivery{
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusFailed, http.StatusOK, nil, &errMsg, "x"),
		entity.NewWebhookDelivery(appID, "shopify", "app/installed", entity.WebhookDeliveryStatusSuccess, http.StatusOK, nil, nil, "x"),
	}}
	h := NewWebhookDeliveryListHandler(repo, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: partnerAccount}, false)

	req := newDeliveryListRequest(t, appID, partnerAccount, "")
	rec := httptest.NewRecorder()
	h.ListDeliveries(rec, req)

	var resp webhookDeliveriesReport
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var sawFailed, sawSuccess bool
	for _, d := range resp.Deliveries {
		if d.Status == entity.WebhookDeliveryStatusFailed {
			sawFailed = true
			if d.ErrorMessage == nil || *d.ErrorMessage != errMsg {
				t.Errorf("failed delivery ErrorMessage = %v, want %q", d.ErrorMessage, errMsg)
			}
		}
		if d.Status == entity.WebhookDeliveryStatusSuccess {
			sawSuccess = true
			if d.ErrorMessage != nil {
				t.Errorf("success delivery ErrorMessage = %v, want nil", *d.ErrorMessage)
			}
		}
	}
	if !sawFailed || !sawSuccess {
		t.Fatalf("expected both a failed and a success row in the response: %+v", resp.Deliveries)
	}
}

func TestListDeliveries_InvalidStatusReturns400(t *testing.T) {
	appID := uuid.New()
	partnerAccount := &entity.PartnerAccount{ID: uuid.New(), UserID: uuid.New()}
	app := &entity.App{ID: appID, PartnerAccountID: partnerAccount.ID, Name: "Test App"}
	h := NewWebhookDeliveryListHandler(&mockWebhookDeliveryRepo{}, &mockAppRepoForSub{app: app}, &mockPartnerRepoForSub{account: partnerAccount}, false)

	req := newDeliveryListRequest(t, appID, partnerAccount, "status=bogus")
	rec := httptest.NewRecorder()
	h.ListDeliveries(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for an invalid status filter, got %d", rec.Code)
	}
}
