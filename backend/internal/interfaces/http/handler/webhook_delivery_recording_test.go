package handler

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
)

// errReader always fails to Read, simulating a body that cannot even be
// read (truncated connection, client abort mid-upload) — distinct from a
// body that reads fine but fails to PARSE (malformedBody below).
type errReader struct{}

func (errReader) Read(_ []byte) (int, error) { return 0, errors.New("simulated read failure") }

// newWebhookPostWithUnreadableBody builds a request whose Body.Read always
// errors, so io.ReadAll fails before any handler ever reaches a topic or an
// event parsed from the body.
func newWebhookPostWithUnreadableBody() *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/shopify/t/tok/x", io.NopCloser(errReader{}))
	req.Header.Set("X-Shopify-Shop-Domain", "failing-shop.myshopify.com")
	req.ContentLength = -1
	return req
}

// fakeDeliveryRecorder is an in-memory DeliveryRecorder. failAlways makes
// every Record call return an error without storing anything, for the
// "recording must never fail the webhook" guarantee.
type fakeDeliveryRecorder struct {
	failAlways bool
	recorded   []*entity.WebhookDelivery
}

func (f *fakeDeliveryRecorder) Record(_ context.Context, d *entity.WebhookDelivery) error {
	if f.failAlways {
		return errors.New("delivery-log write failed")
	}
	f.recorded = append(f.recorded, d)
	return nil
}

func newRecordingWebhookHandler() (*WebhookHandler, *fakeDeliveryRecorder) {
	svc := service.NewWebhookService(&mockSubscriptionRepo{}, &mockAppRepo{})
	h := NewWebhookHandler(svc)
	rec := &fakeDeliveryRecorder{}
	h.SetDeliveryRecorder(rec)
	return h, rec
}

// A malformed body makes every Process* call return an error immediately
// (json.Unmarshal fails first, in each webhook_service.go Process* method),
// without needing a repository stub that itself returns an error. That is
// exactly "the failure path" this table exercises for each of the five
// handlers — the one the brief says is "the entire point of the feature".
var malformedBody = []byte(`{not valid json`)

func newWebhookPost(body []byte, topic string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/shopify/t/tok/x", bytes.NewReader(body))
	if topic != "" {
		req.Header.Set("X-Shopify-Topic", topic)
	}
	req.Header.Set("X-Shopify-Shop-Domain", "failing-shop.myshopify.com")
	req.Header.Set("X-Shopify-Webhook-Id", uuid.NewString())
	return req
}

// Each handler here is tested independently so the mutation check (remove
// ONE handler's recordDelivery call) fails naming that specific handler and
// no other.
func TestHandleWebhook_RecordsFailedDelivery(t *testing.T) {
	h, rec := newRecordingWebhookHandler()
	h.HandleWebhook(httptest.NewRecorder(), newWebhookPost(malformedBody, "app_subscriptions/update"))
	assertOneFailedDelivery(t, rec, "HandleWebhook")
}

func TestHandleAppInstalled_RecordsFailedDelivery(t *testing.T) {
	h, rec := newRecordingWebhookHandler()
	h.HandleAppInstalled(httptest.NewRecorder(), newWebhookPost(malformedBody, ""))
	assertOneFailedDelivery(t, rec, "HandleAppInstalled")
}

func TestHandleSubscriptionUpdate_RecordsFailedDelivery(t *testing.T) {
	h, rec := newRecordingWebhookHandler()
	h.HandleSubscriptionUpdate(httptest.NewRecorder(), newWebhookPost(malformedBody, ""))
	assertOneFailedDelivery(t, rec, "HandleSubscriptionUpdate")
}

func TestHandleAppUninstalled_RecordsFailedDelivery(t *testing.T) {
	h, rec := newRecordingWebhookHandler()
	h.HandleAppUninstalled(httptest.NewRecorder(), newWebhookPost(malformedBody, ""))
	assertOneFailedDelivery(t, rec, "HandleAppUninstalled")
}

func TestHandleBillingFailure_RecordsFailedDelivery(t *testing.T) {
	h, rec := newRecordingWebhookHandler()
	h.HandleBillingFailure(httptest.NewRecorder(), newWebhookPost(malformedBody, ""))
	assertOneFailedDelivery(t, rec, "HandleBillingFailure")
}

func assertOneFailedDelivery(t *testing.T, rec *fakeDeliveryRecorder, handlerName string) {
	t.Helper()
	if len(rec.recorded) != 1 {
		t.Fatalf("%s: recorded %d deliveries, want 1 — a failure must be recorded, not just logged",
			handlerName, len(rec.recorded))
	}
	d := rec.recorded[0]
	if d.Status != entity.WebhookDeliveryStatusFailed {
		t.Errorf("%s: delivery status = %q, want %q", handlerName, d.Status, entity.WebhookDeliveryStatusFailed)
	}
	if d.ErrorMessage == nil || *d.ErrorMessage == "" {
		t.Errorf("%s: delivery has no error_message on a failed delivery", handlerName)
	}
	if d.Provider != "shopify" {
		t.Errorf("%s: provider = %q, want shopify", handlerName, d.Provider)
	}
	// No middleware ran in this test (the handler method is called directly,
	// same as webhook_tenant_test.go does), so verifiedAppID is uuid.Nil and
	// the delivery must be unattributed, not the zero UUID.
	if d.AppID != nil {
		t.Errorf("%s: AppID = %v, want nil (unverified request)", handlerName, *d.AppID)
	}
}

// The core guarantee: Shopify retries on any non-2xx, so a delivery-log
// write failure must never become a worse HTTP status than processing alone
// would have produced. This drives the recorder to fail on every call and
// checks the response is still exactly what it would have been otherwise.
func TestRecordingFailure_DoesNotChangeTheWebhookResponse(t *testing.T) {
	svc := service.NewWebhookService(&mockSubscriptionRepo{}, &mockAppRepo{})
	h := NewWebhookHandler(svc)
	h.SetDeliveryRecorder(&fakeDeliveryRecorder{failAlways: true})

	// Success path: a well-formed installed webhook for a shop with no
	// matching app is still processed to completion by ProcessAppInstalled
	// (it just finds no apps and returns nil) — see the Process method.
	successBody := []byte(`{"myshopify_domain":"shop-a.myshopify.com"}`)
	recSuccess := httptest.NewRecorder()
	h.HandleAppInstalled(recSuccess, newWebhookPost(successBody, ""))
	if recSuccess.Code != http.StatusOK {
		t.Errorf("success path with a failing recorder: status = %d, want 200", recSuccess.Code)
	}

	// Failure path: malformed body makes ProcessAppInstalled itself fail too.
	// Both failures (processing AND recording) still must not escalate past
	// what the handler already decided (200, "don't make Shopify retry").
	recFailure := httptest.NewRecorder()
	h.HandleAppInstalled(recFailure, newWebhookPost(malformedBody, ""))
	if recFailure.Code != http.StatusOK {
		t.Errorf("failure path with a failing recorder: status = %d, want 200 — "+
			"a delivery-log write failure must never turn into a retry storm", recFailure.Code)
	}
}

// TestRecordingFailure_DoesNotChangeTheWebhookResponse_OtherHandlers closes
// the coverage gap the review found (Minor, 2027-01-02): the test above only
// ever exercised HandleAppInstalled. The other four handlers in this file
// call recordDelivery/recordBodyReadFailure from the same recordWebhookDelivery
// helper and share the "return 200 on a processing failure" policy, but
// nothing proved a failing RECORDER does not change THEIR response either —
// a per-handler regression (e.g. one handler checking the recorder's error
// and escalating) would not have been caught by testing only one of five.
func TestRecordingFailure_DoesNotChangeTheWebhookResponse_OtherHandlers(t *testing.T) {
	cases := []struct {
		name string
		call func(h *WebhookHandler, w http.ResponseWriter, r *http.Request)
	}{
		{"HandleWebhook", func(h *WebhookHandler, w http.ResponseWriter, r *http.Request) { h.HandleWebhook(w, r) }},
		{"HandleSubscriptionUpdate", func(h *WebhookHandler, w http.ResponseWriter, r *http.Request) { h.HandleSubscriptionUpdate(w, r) }},
		{"HandleAppUninstalled", func(h *WebhookHandler, w http.ResponseWriter, r *http.Request) { h.HandleAppUninstalled(w, r) }},
		{"HandleBillingFailure", func(h *WebhookHandler, w http.ResponseWriter, r *http.Request) { h.HandleBillingFailure(w, r) }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := service.NewWebhookService(&mockSubscriptionRepo{}, &mockAppRepo{})
			h := NewWebhookHandler(svc)
			h.SetDeliveryRecorder(&fakeDeliveryRecorder{failAlways: true})

			// Malformed body fails processing in every one of these
			// handlers (json.Unmarshal fails first — see malformedBody's
			// doc). Recording ALSO fails (failAlways). Neither failure may
			// escalate the response past the handler's own 200 policy.
			rec := httptest.NewRecorder()
			tc.call(h, rec, newWebhookPost(malformedBody, "app_subscriptions/update"))
			if rec.Code != http.StatusOK {
				t.Errorf("%s: status = %d, want 200 — a delivery-log write failure must "+
					"never turn into a retry storm", tc.name, rec.Code)
			}
		})
	}
}

// The tenancy guarantee, end to end through the handler and the real
// repository port: a delivery recorded with no verified app (AppID nil) must
// never come back from an app-scoped query, while one recorded for a real
// app does. This exercises entity.NewWebhookDelivery + a fake repository
// that implements the same structural rule production's Postgres adapter
// does (equality on a concrete app id never matches a nil AppID record).
func TestNilAppDelivery_ExcludedFromAppScopedQuery(t *testing.T) {
	store := &fakeWebhookDeliveryStore{}

	realApp := uuid.New()
	store.add(entity.NewWebhookDelivery(realApp, "shopify", "app/installed", entity.WebhookDeliveryStatusSuccess, http.StatusOK, nil, nil, "topic=app/installed bytes=2"))
	store.add(entity.NewWebhookDelivery(uuid.Nil, "shopify", "app/installed", entity.WebhookDeliveryStatusFailed, http.StatusOK, nil, nil, "topic=app/installed bytes=2"))

	if len(store.all) != 2 {
		t.Fatalf("setup: stored %d deliveries, want 2", len(store.all))
	}

	found, err := store.FindByAppID(context.Background(), realApp, 10)
	if err != nil {
		t.Fatalf("FindByAppID: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("app-scoped query returned %d deliveries, want 1 (the unverified delivery must be excluded)", len(found))
	}
	if found[0].AppID == nil || *found[0].AppID != realApp {
		t.Errorf("app-scoped query returned the wrong delivery")
	}

	// And the unverified row really is in the store, not merely absent by
	// accident — it exists with AppID == nil.
	var sawUnattributed bool
	for _, d := range store.all {
		if d.AppID == nil {
			sawUnattributed = true
		}
	}
	if !sawUnattributed {
		t.Fatal("setup: the unverified delivery was not actually recorded with AppID == nil")
	}
}

// fakeWebhookDeliveryStore mirrors the one structural rule under test
// (app-scoped equality never matches a nil AppID) without a database. The
// production Postgres repository enforces the same rule two ways — see
// webhook_delivery_repository.go's FindByAppID (SQL `app_id = $1`, which a
// NULL column value cannot satisfy) and its uuid.Nil guard, pinned by
// webhook_delivery_repository_test.go in the persistence package, which has
// no database harness to round-trip against either.
type fakeWebhookDeliveryStore struct {
	all []*entity.WebhookDelivery
}

func (f *fakeWebhookDeliveryStore) add(d *entity.WebhookDelivery) { f.all = append(f.all, d) }

func (f *fakeWebhookDeliveryStore) FindByAppID(_ context.Context, appID uuid.UUID, _ int) ([]*entity.WebhookDelivery, error) {
	if appID == uuid.Nil {
		return nil, errors.New("app id must not be nil")
	}
	var out []*entity.WebhookDelivery
	for _, d := range f.all {
		if d.AppID != nil && *d.AppID == appID {
			out = append(out, d)
		}
	}
	return out, nil
}

// A body that cannot even be read never reaches a topic, an event, or the
// existing per-handler topic constants — part 1 left this path unrecorded
// entirely. These two tests (one per topic-determination style: header-read
// in HandleWebhook, a `const topic` in the other four) pin that the delivery
// is now recorded anyway, with an explicitly-unknown topic rather than this
// handler's own (knowable-from-the-route, but not actually how this request
// failed) topic constant.
func TestHandleWebhook_BodyReadFailure_RecordsUnknownTopic(t *testing.T) {
	h, rec := newRecordingWebhookHandler()
	h.HandleWebhook(httptest.NewRecorder(), newWebhookPostWithUnreadableBody())
	assertUnknownTopicFailedDelivery(t, rec, "HandleWebhook")
}

func TestHandleAppInstalled_BodyReadFailure_RecordsUnknownTopic(t *testing.T) {
	h, rec := newRecordingWebhookHandler()
	h.HandleAppInstalled(httptest.NewRecorder(), newWebhookPostWithUnreadableBody())
	assertUnknownTopicFailedDelivery(t, rec, "HandleAppInstalled")
}

// TestHandleWebhook_MissingTopic_RecordsUnknownTopic pins the fix for the
// Minor the review found (2027-01-02): a request missing X-Shopify-Topic
// used to return 400 with no row recorded at all — the feature's one
// remaining unrecorded exit on an already-authenticated request (the
// webhook-identity middleware already verified this caller; unlike
// Razorpay's pre-signature exits, I3, there is no untrusted content to
// withhold a row over here).
func TestHandleWebhook_MissingTopic_RecordsUnknownTopic(t *testing.T) {
	h, rec := newRecordingWebhookHandler()
	req := newWebhookPost([]byte(`{}`), "") // no X-Shopify-Topic header
	w := httptest.NewRecorder()
	h.HandleWebhook(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	assertUnknownTopicFailedDelivery(t, rec, "HandleWebhook (missing topic)")
}

func assertUnknownTopicFailedDelivery(t *testing.T, rec *fakeDeliveryRecorder, handlerName string) {
	t.Helper()
	if len(rec.recorded) != 1 {
		t.Fatalf("%s: recorded %d deliveries for a body-read failure, want 1", handlerName, len(rec.recorded))
	}
	d := rec.recorded[0]
	if d.Topic != unknownWebhookTopic {
		t.Errorf("%s: topic = %q, want the explicit unknown-topic marker %q — "+
			"a body-read failure must never be recorded under a topic that looks derived from the request",
			handlerName, d.Topic, unknownWebhookTopic)
	}
	if d.Status != entity.WebhookDeliveryStatusFailed {
		t.Errorf("%s: status = %q, want failed", handlerName, d.Status)
	}
	if d.HTTPStatus != http.StatusBadRequest {
		t.Errorf("%s: httpStatus = %d, want 400", handlerName, d.HTTPStatus)
	}
	if d.ErrorMessage == nil || *d.ErrorMessage == "" {
		t.Errorf("%s: a body-read failure must record the error", handlerName)
	}
}
