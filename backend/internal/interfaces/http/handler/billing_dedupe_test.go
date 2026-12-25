package handler

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	mu         sync.Mutex
	claimed    map[string]bool
	calls      int
	releases   int
	releaseErr error
}

func newFakeDeliveryClaimer() *fakeDeliveryClaimer {
	return &fakeDeliveryClaimer{claimed: map[string]bool{}}
}

func (f *fakeDeliveryClaimer) ClaimDelivery(_ context.Context, provider, deliveryID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	key := provider + ":" + deliveryID
	if f.claimed[key] {
		return false, nil
	}
	f.claimed[key] = true
	return true, nil
}

// ReleaseDelivery undoes a claim, exactly as the DELETE in
// PostgresProcessedWebhookRepository.ReleaseDelivery does: afterwards the
// key is claimable again, which is the whole point — a released delivery
// must be able to be retried.
func (f *fakeDeliveryClaimer) ReleaseDelivery(_ context.Context, provider, deliveryID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases++
	if f.releaseErr != nil {
		return f.releaseErr
	}
	delete(f.claimed, provider+":"+deliveryID)
	return nil
}

// held reports whether a claim row for this key currently exists.
func (f *fakeDeliveryClaimer) held(provider, deliveryID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.claimed[provider+":"+deliveryID]
}

// erroringClaimer always fails — a pool exhausted, a failover in progress, a
// statement timeout. The point under test is that this is NOT the same as a
// duplicate: we do not know whether the delivery was ever processed, so the
// handler must tell Razorpay to retry rather than reporting success.
type erroringClaimer struct{ err error }

func (e *erroringClaimer) ClaimDelivery(_ context.Context, _, _ string) (bool, error) {
	return false, e.err
}

func (e *erroringClaimer) ReleaseDelivery(_ context.Context, _, _ string) error { return e.err }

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

// A claim ERROR (pool exhausted, failover, statement timeout) is NOT the
// same as a duplicate or a missing-id refusal — in both of those we KNOW
// what happened. A claim error means we do not know whether this delivery
// was ever processed, so Razorpay must retry it: before this task the same
// outage was survivable because processing did not depend on a prior write,
// so this endpoint must now answer with a non-2xx on this path specifically,
// not with the blanket 200 the rest of the handler deliberately uses.
func TestRazorpayWebhookClaimErrorReturnsNonSuccessStatus(t *testing.T) {
	const secret = "whsec_claim_error"
	userID := uuid.New()
	bs := &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 userID,
		RazorpaySubscriptionID: "sub_claim_error",
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}
	repo := &forgeryRepo{sub: bs}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}}
	svc := appservice.NewBillingService(nil, repo, users, secret, "", "")
	h := NewBillingHandler(svc)
	h.SetDeliveryClaimer(&erroringClaimer{err: errors.New("pool exhausted")})

	rec := httptest.NewRecorder()
	h.HandleWebhook(rec, signedWebhookRequest(t, secret, "evt_claim_error", activatedPayload("sub_claim_error")))

	if rec.Code < 500 || rec.Code >= 600 {
		t.Errorf("status = %d, want a 5xx — a claim error must make Razorpay retry, not believe the delivery was handled", rec.Code)
	}
	if users.planUpdates != 0 {
		t.Errorf("planUpdates = %d, want 0 — a delivery whose claim errored must not be processed", users.planUpdates)
	}
	if repo.updated {
		t.Error("the billing subscription was updated despite a claim error")
	}
}

// The signature MUST be verified before the delivery is claimed. This
// endpoint is unauthenticated and unrate-limited: without this ordering, any
// caller who learns a real delivery id can pre-claim it and suppress the
// genuine delivery, on top of writing an unbounded number of rows to
// processed_webhooks with no authentication at all. A forged signature must
// write NO claim row.
func TestRazorpayWebhookForgedSignatureNeverClaimsDelivery(t *testing.T) {
	const secret = "whsec_order_check"
	userID := uuid.New()
	bs := &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 userID,
		RazorpaySubscriptionID: "sub_order_check",
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}
	repo := &forgeryRepo{sub: bs}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}}
	svc := appservice.NewBillingService(nil, repo, users, secret, "", "")
	h := NewBillingHandler(svc)
	claimer := newFakeDeliveryClaimer()
	h.SetDeliveryClaimer(claimer)

	payload := activatedPayload("sub_order_check")
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", bytes.NewReader(body))
	req.Header.Set("X-Razorpay-Signature", "not_the_real_signature")
	req.Header.Set("X-Razorpay-Event-Id", "evt_order_check_1")

	rec := httptest.NewRecorder()
	h.HandleWebhook(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 — a rejected signature says nothing about what happened", rec.Code)
	}
	if claimer.calls != 0 {
		t.Errorf("ClaimDelivery was called %d time(s) for a forged signature — the delivery id must never "+
			"be written to processed_webhooks before the signature is verified, or an attacker who learns "+
			"a real delivery id could pre-claim and suppress it", claimer.calls)
	}
	if users.planUpdates != 0 {
		t.Errorf("planUpdates = %d, want 0", users.planUpdates)
	}

	// The companion case: the SAME delivery id, correctly signed, must
	// still be claimed and processed — proving the rejection above is about
	// the signature and not about the claimer being broken.
	validReq := signedWebhookRequest(t, secret, "evt_order_check_1", payload)
	validRec := httptest.NewRecorder()
	h.HandleWebhook(validRec, validReq)

	if validRec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 for the correctly signed delivery", validRec.Code)
	}
	if claimer.calls != 1 {
		t.Errorf("ClaimDelivery was called %d time(s), want 1 — the valid delivery must still be claimed", claimer.calls)
	}
	if users.planUpdates != 1 {
		t.Errorf("planUpdates = %d, want 1 for the correctly signed delivery", users.planUpdates)
	}
}

// failingBillingRepo makes Update fail, which is how a DB blip reaches
// BillingService.handleActivated in production (a pool timeout on the
// billing_subscriptions UPDATE). Everything downstream of it — the plan
// tier write and the audit row — never happens.
type failingBillingRepo struct {
	mockBillingSubRepoForHandler
	sub *entity.BillingSubscription
}

func (r *failingBillingRepo) FindByRazorpaySubscriptionID(_ context.Context, _ string) (*entity.BillingSubscription, error) {
	return r.sub, nil
}

func (r *failingBillingRepo) Update(_ context.Context, _ *entity.BillingSubscription) error {
	return errors.New("pool timeout on UPDATE billing_subscriptions")
}

// TestRazorpayWebhookProcessingFailureReleasesTheClaim is the regression for
// the worst shape this endpoint had: the claim row is committed BEFORE
// processing, so a processing failure that still answered 200 made the loss
// permanent — Razorpay's retry and any manual replay are both deduped away
// by the row the failed attempt left behind, and a paying user stays on
// plan_tier=free behind one log line.
//
// Two assertions, both load-bearing: no claim row survives a failure (so a
// retry can actually run), and the status is a 5xx (so a retry is actually
// asked for).
func TestRazorpayWebhookProcessingFailureReleasesTheClaim(t *testing.T) {
	const secret = "whsec_processing_fail"
	userID := uuid.New()
	repo := &failingBillingRepo{sub: &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 userID,
		RazorpaySubscriptionID: "sub_processing_fail",
		Plan:                   valueobject.BillingPlanStarter,
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}}
	svc := appservice.NewBillingService(nil, repo, users, secret, "", "")
	h := NewBillingHandler(svc)
	claimer := newFakeDeliveryClaimer()
	h.SetDeliveryClaimer(claimer)

	rec := httptest.NewRecorder()
	h.HandleWebhook(rec, signedWebhookRequest(t, secret, "evt_fail_1", activatedPayload("sub_processing_fail")))

	if rec.Code < 500 || rec.Code >= 600 {
		t.Errorf("status = %d, want a 5xx — a processing failure must make Razorpay retry", rec.Code)
	}
	if claimer.held("razorpay", "evt_fail_1") {
		t.Error("the claim row survived a processing failure; the retry will be deduped away and the delivery is lost permanently")
	}

	// And prove the release actually restored retryability: a second
	// delivery of the same id must now be admitted, not deduped.
	repo2 := &forgeryRepo{sub: &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 userID,
		RazorpaySubscriptionID: "sub_processing_fail",
		Plan:                   valueobject.BillingPlanStarter,
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}}
	svc2 := appservice.NewBillingService(nil, repo2, users, secret, "", "")
	h2 := NewBillingHandler(svc2)
	h2.SetDeliveryClaimer(claimer)

	retry := httptest.NewRecorder()
	h2.HandleWebhook(retry, signedWebhookRequest(t, secret, "evt_fail_1", activatedPayload("sub_processing_fail")))
	if retry.Code != http.StatusOK {
		t.Errorf("retry status = %d, want 200", retry.Code)
	}
	if users.planUpdates != 1 {
		t.Errorf("planUpdates = %d, want 1 — the retry of a released delivery must actually run", users.planUpdates)
	}
}

// The success path is the other half of the same contract: the claim row
// STAYS, so the next delivery of the same id is deduped, and the status is
// 200.
func TestRazorpayWebhookSuccessKeepsTheClaim(t *testing.T) {
	const secret = "whsec_processing_ok"
	userID := uuid.New()
	repo := &forgeryRepo{sub: &entity.BillingSubscription{
		ID:                     uuid.New(),
		UserID:                 userID,
		RazorpaySubscriptionID: "sub_processing_ok",
		Plan:                   valueobject.BillingPlanStarter,
		Status:                 valueobject.BillingSubscriptionStatusCreated,
	}}
	users := &mockUserRepoForBillingHandler{user: &entity.User{ID: userID, PlanTier: valueobject.PlanTierFree}}
	svc := appservice.NewBillingService(nil, repo, users, secret, "", "")
	h := NewBillingHandler(svc)
	claimer := newFakeDeliveryClaimer()
	h.SetDeliveryClaimer(claimer)

	rec := httptest.NewRecorder()
	h.HandleWebhook(rec, signedWebhookRequest(t, secret, "evt_ok_1", activatedPayload("sub_processing_ok")))

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if !claimer.held("razorpay", "evt_ok_1") {
		t.Error("the claim row was released after a SUCCESSFUL delivery; the next duplicate would be processed again")
	}
	if claimer.releases != 0 {
		t.Errorf("releases = %d, want 0 on the success path", claimer.releases)
	}
}
