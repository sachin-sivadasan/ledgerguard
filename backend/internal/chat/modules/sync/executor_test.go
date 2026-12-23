package sync

import (
	"context"
	"testing"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/chat"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// fakeTrigger captures the context the executor hands the sync service.
type fakeTrigger struct{ got chan context.Context }

func (f *fakeTrigger) TriggerSync(ctx context.Context, appID string) error {
	f.got <- ctx
	return nil
}

// The chat tool fires sync in a goroutine from inside a live /api/v1/chat request, so it
// must detach from cancellation WITHOUT discarding the request's correlation id —
// context.Background() dropped it, leaving the triggered sync's logs unattributable to
// the chat request that asked for it.
func TestTriggerSync_KeepsRequestIDWhenFiredFromChat(t *testing.T) {
	// The "all apps" case this used to cover is gone — omitting app_id meant
	// syncing every app in the database, which is now refused (F72).
	appID := "11111111-1111-1111-1111-111111111111"
	tests := []struct {
		name string
		args string
	}{
		{name: "single app", args: `{"app_id":"` + appID + `"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ft := &fakeTrigger{got: make(chan context.Context, 1)}
			// triggerSync now checks ownership through GraphQL before firing,
			// so the executor needs one even in this test.
			gql, _ := gqlStub(t, true)
			e := &executor{gql: gql, trigger: ft}

			parent := logging.ContextWithRequestID(context.Background(), "req-chat-9")
			parent, cancel := context.WithCancel(parent)

			res := e.triggerSync(parent, chat.ToolCall{ID: "call-1", Arguments: tc.args})
			if res.Content == "" {
				t.Fatalf("expected a tool result, got %+v", res)
			}
			// The chat request finishes while the sync is still starting.
			cancel()

			select {
			case got := <-ft.got:
				if id := logging.RequestIDFromContext(got); id != "req-chat-9" {
					t.Errorf("sync lost the chat request id: got %q, want %q", id, "req-chat-9")
				}
				if err := got.Err(); err != nil {
					t.Errorf("sync context cancelled with the chat request: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("trigger was never called")
			}
		})
	}
}
