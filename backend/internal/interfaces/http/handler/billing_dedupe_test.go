package handler

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"
	appservice "github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// fakeDeliveryClaimer mimics ON CONFLICT (provider, delivery_id) DO NOTHING:
// the first claim for a key wins and every later one for the same key loses.
// The real statement's atomicity is pinned at the SQL-shape level
// (TestClaimDeliveryUsesOnConflictDoNothing, internal/infrastructure/persistence)
// — this fake only needs to be correct enough to exercise how the HANDLER
// wires a claimer in, not to re-prove the database's own guarantee.
type fakeDeliveryClaimer struct {
	mu      sync.Mutex
	claimed map[string]bool
}

func newFakeDeliveryClaimer() *fakeDeliveryClaimer {
	return &fakeDeliveryClaimer{claimed: map[string]bool{}}
}

func (f *fakeDeliveryClaimer) ClaimDelivery(_ context.Context, provider, deliveryID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := provider + ":" + deliveryID
	if f.claimed[key] {
		return false, nil
	}
	f.claimed[key] = true
	return true, nil
}

func signedWebhookRequest(t *testing.T, secret, deliveryID string, payload map[string]interface{}) *http.Request {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", sig)
	if deliveryID != "" {
		req.Header.Set("X-Razorpay-Event-Id", deliveryID)
	}
	return req
}

func activatedPayload(rzpSubID string) map[string]interface{} {
	return map[string]interface{}{
		"event": "subscription.activated",
		"payload": map[string]interface{}{
			"subscription": map[string]interface{}{
				"entity": map[string]interface{}{
					"id":            rzpSubID,
					"status":        "active",
					"current_start": 1700000000,
					"current_end":   1702592000,
				},
			},
		},
	}
}

// TestRazorpayWebhookProcessedOnlyOnce is the test this task exists to write.
// Two IDENTICAL deliveries of the same event arrive — Razorpay delivers
// at-least-once — and the plan tier must be WRITTEN exactly once.
//
// The assertion is on users.planUpdates: a counter the mock user repository
// increments inside UpdatePlanTier, which is the exact method production
// updateUserPlanTier calls to make the write. It is deliberately NOT an
// assertion on anything the fake claimer reports about its own claims —
// that would only prove the fake's conditional logic works, the mistake
// that let a badly broken production path through two tasks ago.
func TestRazorpayWebhookProcessedOnlyOnce(t *testing.T) {
	const secret = "whsec_dedupe"
	userID := uuid.New()
	bs := &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 userID,
		RazorpaySubscriptionID: "sub_dedupe",
		Plan:                   valueobject.BillingPlanStarter,
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}
	repo := &forgeryRepo{sub: bs}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}}
	svc := appservice.NewBillingService(nil, repo, users, secret, "", "")
	h := NewBillingHandler(svc)
	h.SetDeliveryClaimer(newFakeDeliveryClaimer())

	payload := activatedPayload("sub_dedupe")

	first := httptest.NewRecorder()
	h.HandleWebhook(first, signedWebhookRequest(t, secret, "evt_dup_1", payload))
	if first.Code != http.StatusOK {
		t.Fatalf("first delivery status = %d, want 200", first.Code)
	}

	second := httptest.NewRecorder()
	h.HandleWebhook(second, signedWebhookRequest(t, secret, "evt_dup_1", payload))
	if second.Code != http.StatusOK {
		t.Errorf("second.Code = %d, want 200 — a duplicate still gets 200 so Razorpay does not retry", second.Code)
	}

	if users.planUpdates != 1 {
		t.Errorf("planUpdates = %d, want 1 — the plan tier was written for one logical delivery "+
			"the number of times the duplicate was allowed through", users.planUpdates)
	}
}

// An absent X-Razorpay-Event-Id must fail closed: logged, not processed, and
// still 200 — Razorpay must not retry something refused on purpose.
func TestRazorpayWebhookWithNoDeliveryIDIsRefused(t *testing.T) {
	const secret = "whsec_no_id"
	userID := uuid.New()
	bs := &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 userID,
		RazorpaySubscriptionID: "sub_no_id",
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}
	repo := &forgeryRepo{sub: bs}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}}
	svc := appservice.NewBillingService(nil, repo, users, secret, "", "")
	h := NewBillingHandler(svc)
	h.SetDeliveryClaimer(newFakeDeliveryClaimer())

	rec := httptest.NewRecorder()
	h.HandleWebhook(rec, signedWebhookRequest(t, secret, "", activatedPayload("sub_no_id")))

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if users.planUpdates != 0 {
		t.Errorf("planUpdates = %d, want 0 — an unidentifiable delivery must not be processed", users.planUpdates)
	}
	if repo.updated {
		t.Error("the billing subscription was updated for a delivery with no event id")
	}
}

// Without a claimer wired up at all, the handler must still process the
// delivery: SetDeliveryClaimer is additive, not a new hard requirement that
// would break any construction site that has not called it.
func TestRazorpayWebhookWithNoClaimerConfiguredStillProcesses(t *testing.T) {
	const secret = "whsec_no_claimer"
	userID := uuid.New()
	bs := &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 userID,
		RazorpaySubscriptionID: "sub_no_claimer",
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}
	repo := &forgeryRepo{sub: bs}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}}
	svc := appservice.NewBillingService(nil, repo, users, secret, "", "")
	h := NewBillingHandler(svc)
	// No SetDeliveryClaimer call.

	rec := httptest.NewRecorder()
	h.HandleWebhook(rec, signedWebhookRequest(t, secret, "evt_no_claimer", activatedPayload("sub_no_claimer")))

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if users.planUpdates != 1 {
		t.Errorf("planUpdates = %d, want 1", users.planUpdates)
	}
}
