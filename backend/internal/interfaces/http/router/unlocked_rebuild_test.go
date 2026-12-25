package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
)

// SyncService holds no lock manager. Task 8 made SyncScheduler refuse to
// start over exactly this property; these tests pin the HTTP route to the
// same unlocked service.
//
// postTo issues a POST with no body against the given mux and returns the
// recorded response.
func postTo(t *testing.T, mux http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
	return rec
}

// routerWithQueueEnabled builds a router whose SyncHandler was constructed
// the way main.go constructs it when cfg.Queue.Enabled is true: the legacy
// sync routes exist (so operators hitting them get an explanation, not a
// 404) but refuse to run.
func routerWithQueueEnabled(t *testing.T) http.Handler {
	t.Helper()
	pass := func(next http.Handler) http.Handler { return next }
	syncHandler := handler.NewSyncHandler(nil, nil, nil).WithQueueEnabled(true)
	return New(Config{
		SyncHandler: syncHandler,
		AuthMW:      pass,
	})
}

// routerWithQueueDisabled mirrors main.go's construction when
// cfg.Queue.Enabled is false: there is no /enqueue alternative, and
// SyncScheduler already refuses to boot in that configuration, so this
// route is the only sync path that exists. It must keep working.
func routerWithQueueDisabled(t *testing.T) http.Handler {
	t.Helper()
	pass := func(next http.Handler) http.Handler { return next }
	syncHandler := handler.NewSyncHandler(nil, nil, nil).WithQueueEnabled(false)
	return New(Config{
		SyncHandler: syncHandler,
		AuthMW:      pass,
	})
}

const testSyncAppID = "11111111-1111-1111-1111-111111111111"

func TestLegacySyncRoutesRefuseWhenQueueEnabled(t *testing.T) {
	// The unlocked rebuild path must not be reachable while the queue owns syncing.
	// 409 Conflict: the request is well-formed, the server state forbids it.
	rec := postTo(t, routerWithQueueEnabled(t), "/api/v1/sync/"+testSyncAppID)
	if rec.Code != http.StatusConflict {
		t.Fatalf("legacy sync route returned %d, want 409 while QUEUE_ENABLED is true", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "enqueue") {
		t.Error("the refusal must name the endpoint to use instead")
	}
}

func TestLegacySyncAllAppsRefusesWhenQueueEnabled(t *testing.T) {
	rec := postTo(t, routerWithQueueEnabled(t), "/api/v1/sync/")
	if rec.Code != http.StatusConflict {
		t.Fatalf("legacy sync-all route returned %d, want 409 while QUEUE_ENABLED is true", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "enqueue") {
		t.Error("the refusal must name the endpoint to use instead")
	}
}

func TestLegacySyncRoutesStillWorkWhenQueueDisabled(t *testing.T) {
	// With the queue off there is no alternative, and SyncScheduler already
	// refuses to boot — so the route is the only sync there is. It must not
	// be refused. (It will still fail downstream here because the handler
	// was built with nil repos/service — that failure must not be 409.)
	rec := postTo(t, routerWithQueueDisabled(t), "/api/v1/sync/"+testSyncAppID)
	if rec.Code == http.StatusConflict {
		t.Fatal("refused with no queue to fall back on")
	}
}
