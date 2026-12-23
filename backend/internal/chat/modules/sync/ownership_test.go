package sync

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/chat"
)

// gqlStub stands in for the internal GraphQL endpoint. The real one runs
// authorizeApp on every app-scoped field and answers `app not found` for an
// app the caller's orgs do not own, so refusing here is exactly what a
// cross-tenant app_id produces in production.
func gqlStub(t *testing.T, authorized bool) (*chat.GraphQLExecutor, *int) {
	t.Helper()
	calls := 0
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if authorized {
			_, _ = w.Write([]byte(`{"data":{"app":{"id":"a","name":"Mine","trackingEnabled":true,"installCount":3,"isDemo":false}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"errors":[{"message":"app not found"}]}`))
	})
	return chat.NewGraphQLExecutor(h), &calls
}

const someAppID = "11111111-1111-1111-1111-111111111111"

type recordingTrigger struct{ apps chan string }

func (r *recordingTrigger) TriggerSync(_ context.Context, appID string) error {
	r.apps <- appID
	return nil
}

// trigger_sync took a client-supplied app_id and handed it straight to
// TriggerSync. Every other chat tool routes through the internal GraphQL,
// which runs authorizeApp — this one called the sync service directly, so it
// was the single tool on the whole chat surface with no ownership check
// (F72). A sync is a write: it rebuilds another tenant's ledger and burns
// their Partner API rate limit.
func TestTriggerSync_RefusesAnAppTheCallerDoesNotOwn(t *testing.T) {
	gql, gqlCalls := gqlStub(t, false)
	trig := &recordingTrigger{apps: make(chan string, 1)}
	e := &executor{gql: gql, trigger: trig}

	res := e.triggerSync(context.Background(), chat.ToolCall{
		ID: "call-1", Arguments: `{"app_id":"` + someAppID + `"}`,
	})

	if !res.IsError {
		t.Errorf("result is not an error: %s", res.Content)
	}
	if *gqlCalls == 0 {
		t.Error("no ownership check was performed at all")
	}

	select {
	case app := <-trig.apps:
		t.Fatalf("a sync was triggered for app %s, which the caller does not own", app)
	case <-time.After(300 * time.Millisecond):
		// Nothing fired — correct.
	}
}

func TestTriggerSync_AllowsAnAppTheCallerOwns(t *testing.T) {
	gql, _ := gqlStub(t, true)
	trig := &recordingTrigger{apps: make(chan string, 1)}
	e := &executor{gql: gql, trigger: trig}

	res := e.triggerSync(context.Background(), chat.ToolCall{
		ID: "call-1", Arguments: `{"app_id":"` + someAppID + `"}`,
	})
	if res.IsError {
		t.Fatalf("an owned app was refused: %s", res.Content)
	}

	select {
	case app := <-trig.apps:
		if app != someAppID {
			t.Errorf("triggered %s, want %s", app, someAppID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the sync was never triggered")
	}
}

// Omitting app_id used to mean "sync every app in the database" — from one
// tenant's chat message, with no scoped alternative to fall back to, and
// TriggerSyncAll had no implementation anywhere so it could never have been
// wired. It is gone; app_id is required.
func TestTriggerSync_RequiresAnAppID(t *testing.T) {
	gql, _ := gqlStub(t, true)
	trig := &recordingTrigger{apps: make(chan string, 1)}
	e := &executor{gql: gql, trigger: trig}

	res := e.triggerSync(context.Background(), chat.ToolCall{ID: "call-1", Arguments: `{}`})

	if !res.IsError {
		t.Fatalf("an omitted app_id was accepted: %s", res.Content)
	}
	if !strings.Contains(strings.ToLower(res.Content), "app_id") {
		t.Errorf("the refusal does not name app_id: %s", res.Content)
	}

	select {
	case app := <-trig.apps:
		t.Fatalf("a sync was triggered (app %q) with no app_id supplied", app)
	case <-time.After(300 * time.Millisecond):
	}
}

// The tool schema must not advertise the removed behaviour, or the model will
// keep emitting calls without an app_id and every one becomes an error.
func TestToolDefinition_RequiresAppID(t *testing.T) {
	for _, d := range toolDefinitions() {
		if d.Name != "trigger_sync" {
			continue
		}
		params := string(d.Parameters)
		if !strings.Contains(params, `"required"`) {
			t.Error("trigger_sync does not mark app_id required")
		}
		if strings.Contains(strings.ToLower(d.Description+params), "all apps") {
			t.Errorf("trigger_sync still advertises syncing all apps:\n%s\n%s", d.Description, params)
		}
	}
}

// A demo app's data is seeded, not synced, and the sync service refuses it
// (refuseUnsyncableApp). Reporting "sync_started" for a sync that is then
// dropped is the kind of confident-but-false answer the demo work existed to
// remove, so the probe reads isDemo and says what is actually true.
func TestTriggerSync_DemoAppIsNotSynced(t *testing.T) {
	demoGQL := chat.NewGraphQLExecutor(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"app":{"id":"a","isDemo":true}}}`))
	}))
	trig := &recordingTrigger{apps: make(chan string, 1)}
	e := &executor{gql: demoGQL, trigger: trig}

	res := e.triggerSync(context.Background(), chat.ToolCall{
		ID: "call-1", Arguments: `{"app_id":"` + someAppID + `"}`,
	})

	if strings.Contains(res.Content, "sync_started") {
		t.Errorf("reported a sync as started for the sample app: %s", res.Content)
	}
	select {
	case app := <-trig.apps:
		t.Fatalf("a sync was triggered for demo app %s", app)
	case <-time.After(300 * time.Millisecond):
	}
}
