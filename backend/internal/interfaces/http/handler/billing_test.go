package handler

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	appservice "github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/external"
)

// --- Mocks for BillingService dependencies ---

type mockBillingSubRepoForHandler struct {
	created *entity.BillingSubscription
}

func (m *mockBillingSubRepoForHandler) Create(ctx context.Context, bs *entity.BillingSubscription) error {
	m.created = bs
	return nil
}
func (m *mockBillingSubRepoForHandler) Update(ctx context.Context, bs *entity.BillingSubscription) error {
	return nil
}
func (m *mockBillingSubRepoForHandler) FindByID(ctx context.Context, id uuid.UUID) (*entity.BillingSubscription, error) {
	return nil, fmt.Errorf("not found")
}
func (m *mockBillingSubRepoForHandler) FindByUserID(ctx context.Context, userID uuid.UUID) ([]*entity.BillingSubscription, error) {
	return nil, nil
}
func (m *mockBillingSubRepoForHandler) FindByRazorpaySubscriptionID(ctx context.Context, rzpSubID string) (*entity.BillingSubscription, error) {
	return nil, fmt.Errorf("not found")
}
func (m *mockBillingSubRepoForHandler) FindActiveByUserID(ctx context.Context, userID uuid.UUID) (*entity.BillingSubscription, error) {
	return nil, fmt.Errorf("not found")
}

type mockUserRepoForBillingHandler struct {
	user        *entity.User
	planUpdates int
	oldTier     valueobject.PlanTier
	newTier     valueobject.PlanTier
}

func (m *mockUserRepoForBillingHandler) FindByID(ctx context.Context, id uuid.UUID) (*entity.User, error) {
	return m.user, nil
}
func (m *mockUserRepoForBillingHandler) FindByFirebaseUID(ctx context.Context, uid string) (*entity.User, error) {
	return nil, nil
}
func (m *mockUserRepoForBillingHandler) Create(ctx context.Context, user *entity.User) error {
	return nil
}
func (m *mockUserRepoForBillingHandler) Update(ctx context.Context, user *entity.User) error {
	return nil
}

// UpdatePlanTier is the method production code calls to write a plan tier.
// planUpdates is incremented here, by the real updateUserPlanTier call path —
// not by anything a fake claimer reports about itself — so tests asserting
// on it are asserting on what the handler actually wrote, not on a property
// of the test double's own bookkeeping.
func (m *mockUserRepoForBillingHandler) UpdatePlanTier(ctx context.Context, id uuid.UUID, tier valueobject.PlanTier) (valueobject.PlanTier, error) {
	old := valueobject.PlanTierFree
	if m.user != nil {
		old = m.user.PlanTier
		m.user.PlanTier = tier
	}
	m.planUpdates++
	m.oldTier = old
	m.newTier = tier
	return old, nil
}

func TestBillingHandler_CreateCheckout_Success(t *testing.T) {
	userID := uuid.New()
	user := &entity.User{ID: userID, Email: "test@example.com"}

	// Mock Razorpay API
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/customers":
			json.NewEncoder(w).Encode(external.RazorpayCustomer{ID: "cust_1", Email: user.Email})
		case "/subscriptions":
			json.NewEncoder(w).Encode(external.RazorpaySubscription{
				ID: "sub_1", ShortURL: "https://rzp.io/i/test", Status: "created",
			})
		}
	}))
	defer server.Close()

	rzpClient := external.NewRazorpayClientWithHTTPClient("key", "secret", server.Client(), server.URL)
	billingRepo := &mockBillingSubRepoForHandler{}
	userRepo := &mockUserRepoForBillingHandler{user: user}
	svc := appservice.NewBillingService(rzpClient, billingRepo, userRepo, "secret", "plan_starter", "plan_pro")
	h := NewBillingHandler(svc)

	body := bytes.NewBufferString(`{"plan":"STARTER"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/billing/checkout", body)
	req = req.WithContext(contextWithUser(req.Context(), user))
	rec := httptest.NewRecorder()

	h.CreateCheckout(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
	}

	var resp appservice.CheckoutResult
	_ = json.NewDecoder(rec.Body).Decode(&resp)
	if resp.SubscriptionID != "sub_1" {
		t.Errorf("SubscriptionID = %q, want sub_1", resp.SubscriptionID)
	}
	if resp.ShortURL != "https://rzp.io/i/test" {
		t.Errorf("ShortURL = %q, want https://rzp.io/i/test", resp.ShortURL)
	}
}

func TestBillingHandler_CreateCheckout_Unauthorized(t *testing.T) {
	h := NewBillingHandler(nil)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/billing/checkout", nil)
	rec := httptest.NewRecorder()

	h.CreateCheckout(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestBillingHandler_CreateCheckout_InvalidPlan(t *testing.T) {
	user := &entity.User{ID: uuid.New(), Email: "test@example.com"}
	h := NewBillingHandler(nil)

	body := bytes.NewBufferString(`{"plan":"INVALID"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/billing/checkout", body)
	req = req.WithContext(contextWithUser(req.Context(), user))
	rec := httptest.NewRecorder()

	h.CreateCheckout(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestBillingHandler_GetStatus_Unauthorized(t *testing.T) {
	h := NewBillingHandler(nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/billing/status", nil)
	rec := httptest.NewRecorder()

	h.GetStatus(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestBillingHandler_HandleWebhook_InvalidSignature(t *testing.T) {
	svc := appservice.NewBillingService(nil, nil, nil, "webhook_secret", "", "")
	h := NewBillingHandler(svc)

	body := []byte(`{"event":"subscription.activated"}`)
	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", "bad_signature")
	rec := httptest.NewRecorder()

	h.HandleWebhook(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (always 200 to prevent Razorpay retries)", rec.Code)
	}
}

func TestBillingHandler_HandleWebhook_ValidSignature(t *testing.T) {
	secret := "webhook_secret"
	svc := appservice.NewBillingService(nil, &mockBillingSubRepoForHandler{}, nil, secret, "", "")
	h := NewBillingHandler(svc)

	payload := map[string]interface{}{
		"event": "subscription.activated",
		"payload": map[string]interface{}{
			"subscription": map[string]interface{}{
				"entity": map[string]interface{}{"id": "sub_unknown", "status": "active"},
			},
		},
	}
	body, _ := json.Marshal(payload)

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", sig)
	rec := httptest.NewRecorder()

	h.HandleWebhook(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
}

// forgeryRepo FINDS the subscription a forged event names. The shared
// mockBillingSubRepoForHandler returns "not found" from
// FindByRazorpaySubscriptionID, so a test using it would pass at the lookup
// rather than at the signature check — proving nothing about the signature.
type forgeryRepo struct {
	mockBillingSubRepoForHandler
	sub     *entity.BillingSubscription
	updated bool
}

func (r *forgeryRepo) FindByRazorpaySubscriptionID(_ context.Context, _ string) (*entity.BillingSubscription, error) {
	return r.sub, nil
}
func (r *forgeryRepo) Update(_ context.Context, bs *entity.BillingSubscription) error {
	r.updated = true
	r.sub = bs
	return nil
}

// An unconfigured webhook secret must reject, not verify against "".
//
// The handler is constructed on RAZORPAY_KEY_ID plus two repository
// nil-guards; the secret is not among them, and .env.example ships it empty —
// so this was the shipped configuration. CreateCheckout persists the row
// before payment and returns the subscription id, so an abandoned checkout
// supplies everything a forged subscription.activated needs (F102).
func TestBillingHandler_HandleWebhook_EmptySecretRejectsForgedEvent(t *testing.T) {
	repo := &forgeryRepo{sub: &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 uuid.New(),
		RazorpaySubscriptionID: "sub_abandoned",
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: uuid.New()}}
	svc := appservice.NewBillingService(nil, repo, users, "", "", "") // no webhook secret
	h := NewBillingHandler(svc)

	body := []byte(`{"event":"subscription.activated","payload":{"subscription":{"entity":{"id":"sub_abandoned"}}}}`)

	// What an attacker signs, knowing the secret is empty.
	mac := hmac.New(sha256.New, []byte(""))
	mac.Write(body)
	forged := hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", forged)
	req.Header.Set("X-Razorpay-Event-Id", "evt_forged_1")
	rec := httptest.NewRecorder()

	h.HandleWebhook(rec, req)

	// Still 200 — Razorpay must not retry — so the status says nothing. What
	// matters is that the event was not acted on.
	if repo.updated {
		t.Error("a forged subscription.activated was processed: the subscription was activated")
	}
}

// The same forged event, against a CONFIGURED secret, must also be rejected —
// and this proves the test above fails for the signature and not because the
// plumbing never reaches Update.
func TestBillingHandler_HandleWebhook_ValidSignatureIsProcessed(t *testing.T) {
	const secret = "whsec_real"
	repo := &forgeryRepo{sub: &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 uuid.New(),
		RazorpaySubscriptionID: "sub_abandoned",
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: uuid.New()}}
	svc := appservice.NewBillingService(nil, repo, users, secret, "", "")
	h := NewBillingHandler(svc)

	body := []byte(`{"event":"subscription.activated","payload":{"subscription":{"entity":{"id":"sub_abandoned"}}}}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	good := hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", good)
	req.Header.Set("X-Razorpay-Event-Id", "evt_valid_1")
	h.HandleWebhook(httptest.NewRecorder(), req)

	if !repo.updated {
		t.Fatal("a correctly signed event was NOT processed — the rejection test above would pass for the wrong reason")
	}
}

// TestBillingHandler_HandleWebhook_RecordsRazorpayDelivery proves the
// Webhooks page gap part 1 left open (BillingHandler not instrumented at
// all) is closed, AND that the provider comes from this handler rather than
// a hardcoded "shopify" (the literal part 1 put directly in the recording
// path this now shares with webhook.go via recordWebhookDelivery).
//
// Mutation check: re-hardcoding that shared helper's provider parameter to
// the literal "shopify" makes this test fail on the Provider assertion
// below, and no other test in this file depends on it passing.
func TestBillingHandler_HandleWebhook_RecordsRazorpayDelivery(t *testing.T) {
	const secret = "whsec_real"
	repo := &forgeryRepo{sub: &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 uuid.New(),
		RazorpaySubscriptionID: "sub_abandoned",
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: uuid.New()}}
	svc := appservice.NewBillingService(nil, repo, users, secret, "", "")
	h := NewBillingHandler(svc)
	rec := &fakeDeliveryRecorder{}
	h.SetDeliveryRecorder(rec)

	body := []byte(`{"event":"subscription.activated","payload":{"subscription":{"entity":{"id":"sub_abandoned"}}}}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", sig)
	req.Header.Set("X-Razorpay-Event-Id", "evt_valid_2")
	h.HandleWebhook(httptest.NewRecorder(), req)

	if len(rec.recorded) != 1 {
		t.Fatalf("recorded %d deliveries, want 1", len(rec.recorded))
	}
	d := rec.recorded[0]
	if d.Provider != "razorpay" {
		t.Errorf("Provider = %q, want %q — the provider must come from the caller, not a hardcoded constant", d.Provider, "razorpay")
	}
	if d.Topic != "subscription.activated" {
		t.Errorf("Topic = %q, want %q (parsed from the event body)", d.Topic, "subscription.activated")
	}
	if d.Status != entity.WebhookDeliveryStatusSuccess {
		t.Errorf("Status = %q, want success", d.Status)
	}
	if d.AppID != nil {
		t.Errorf("AppID = %v, want nil — a Razorpay billing event is not scoped to any Shopify app", *d.AppID)
	}
}

// TestBillingHandler_HandleWebhook_BodyReadFailure_RecordsNoDelivery pins
// the corrected policy from I3 (review, 2027-01-02): a body that cannot even
// be read cannot be signature-verified either, so it is not a delivery — no
// DB write, same as an invalid signature or a missing delivery id checked
// before the signature verifies.
//
// This replaces TestBillingHandler_HandleWebhook_BodyReadFailure_RecordsUnknownTopic
// (webhook-deliveries part 1/2), which asserted the opposite: that this
// exact path recorded a row with the unknownWebhookTopic marker. That was
// not itself attacker-controlled content, but it was still an
// unauthenticated DB write reachable by spamming a body read to fail — the
// same "unverified is not a delivery" principle this file's other
// pre-verification exits (invalid signature, below) now also follow.
func TestBillingHandler_HandleWebhook_BodyReadFailure_RecordsNoDelivery(t *testing.T) {
	svc := appservice.NewBillingService(nil, nil, nil, "secret", "", "")
	h := NewBillingHandler(svc)
	rec := &fakeDeliveryRecorder{}
	h.SetDeliveryRecorder(rec)

	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", io.NopCloser(errReader{}))
	req.ContentLength = -1
	h.HandleWebhook(httptest.NewRecorder(), req)

	if len(rec.recorded) != 0 {
		t.Fatalf("recorded %d deliveries, want 0 — an unreadable body cannot be "+
			"signature-verified, so it must not be recorded as a delivery", len(rec.recorded))
	}
}

// TestBillingHandler_HandleWebhook_RecordingFailureDoesNotChangeResponse
// closes the coverage gap the review found (Minor, 2027-01-02):
// TestRecordingFailure_DoesNotChangeTheWebhookResponse in webhook.go's test
// file only ever exercised HandleAppInstalled, leaving BillingHandler's
// HandleWebhook — which shares the same "a delivery-log write failure must
// never change the HTTP response" guarantee via recordWebhookDelivery —
// completely untested for it.
func TestBillingHandler_HandleWebhook_RecordingFailureDoesNotChangeResponse(t *testing.T) {
	const secret = "whsec_recording_failure"
	repo := &forgeryRepo{sub: &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 uuid.New(),
		RazorpaySubscriptionID: "sub_abandoned",
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: uuid.New()}}
	svc := appservice.NewBillingService(nil, repo, users, secret, "", "")
	h := NewBillingHandler(svc)
	h.SetDeliveryRecorder(&fakeDeliveryRecorder{failAlways: true})

	// Success path: a correctly signed, processable event.
	body := []byte(`{"event":"subscription.activated","payload":{"subscription":{"entity":{"id":"sub_abandoned"}}}}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))
	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", sig)
	req.Header.Set("X-Razorpay-Event-Id", "evt_recording_failure_1")
	recSuccess := httptest.NewRecorder()
	h.HandleWebhook(recSuccess, req)
	if recSuccess.Code != http.StatusOK {
		t.Errorf("success path with a failing recorder: status = %d, want 200", recSuccess.Code)
	}

	// Missing-delivery-id refusal path: still recorded (signature verified),
	// and the recorder still fails — must not escalate past 200.
	reqNoID := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(body))
	reqNoID.Header.Set("X-Razorpay-Signature", sig)
	recNoID := httptest.NewRecorder()
	h.HandleWebhook(recNoID, reqNoID)
	if recNoID.Code != http.StatusOK {
		t.Errorf("missing-delivery-id path with a failing recorder: status = %d, want 200", recNoID.Code)
	}
}

// TestBillingHandler_HandleWebhook_OversizedBodyIsRejected pins the
// MaxBytesReader added in I3 (review, 2027-01-02): before it, this
// unauthenticated route read an unbounded body into memory on every
// request, signature valid or not.
func TestBillingHandler_HandleWebhook_OversizedBodyIsRejected(t *testing.T) {
	svc := appservice.NewBillingService(nil, nil, nil, "secret", "", "")
	h := NewBillingHandler(svc)
	rec := &fakeDeliveryRecorder{}
	h.SetDeliveryRecorder(rec)

	oversized := bytes.Repeat([]byte("a"), razorpayWebhookMaxBodyBytes+1)
	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(oversized))
	rw := httptest.NewRecorder()

	h.HandleWebhook(rw, req)

	if len(rec.recorded) != 0 {
		t.Errorf("recorded %d deliveries for an oversized body, want 0", len(rec.recorded))
	}
}

// TestBillingHandler_HandleWebhook_InvalidSignature_RecordsNoDelivery pins
// I3 (review, 2027-01-02): before this fix, an invalid signature still
// recorded a row — with the attacker's own body parsed into topic and
// payload_summary, since topic/payloadSummary were derived BEFORE
// VerifySignature ran. An unverified request must not reach the DB at all.
//
// Mutation check: moving the recordDelivery call (or the topic/payloadSummary
// derivation it depends on) back above VerifySignature makes this test fail
// on the recorded-count assertion.
func TestBillingHandler_HandleWebhook_InvalidSignature_RecordsNoDelivery(t *testing.T) {
	svc := appservice.NewBillingService(nil, nil, nil, "webhook_secret", "", "")
	h := NewBillingHandler(svc)
	rec := &fakeDeliveryRecorder{}
	h.SetDeliveryRecorder(rec)

	// An attacker-chosen event name, which must never reach topic/payload_summary.
	body := []byte(`{"event":"attacker_controlled_event_name"}`)
	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", "bad_signature")
	req.Header.Set("X-Razorpay-Event-Id", "evt_attacker_1")

	h.HandleWebhook(httptest.NewRecorder(), req)

	if len(rec.recorded) != 0 {
		t.Fatalf("recorded %d deliveries for an invalid signature, want 0 — "+
			"got: %+v", len(rec.recorded), rec.recorded)
	}
}
