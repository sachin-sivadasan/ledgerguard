package sync

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sachin-sivadasan/ledgerguard/internal/chat"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// SyncTrigger abstracts the sync service so the module doesn't import application layer.
//
// TriggerSyncAll was removed: from one tenant's chat message it synced every
// app in the database, there is no per-caller scoped equivalent to narrow it
// to, and nothing in the repository ever implemented it — so no SyncTrigger
// could be satisfied and the module could not be wired at all (F72).
type SyncTrigger interface {
	TriggerSync(ctx context.Context, appID string) error
}

type executor struct {
	gql     *chat.GraphQLExecutor
	trigger SyncTrigger
}

func (e *executor) execute(ctx context.Context, call chat.ToolCall) chat.ToolResult {
	switch call.Name {
	case "trigger_sync":
		return e.triggerSync(ctx, call)
	case "get_sync_status":
		return e.getSyncStatus(ctx, call)
	default:
		return errorResult(call.ID, fmt.Sprintf("unknown sync tool: %s", call.Name))
	}
}

type triggerSyncArgs struct {
	AppID *string `json:"app_id,omitempty"`
}

func (e *executor) triggerSync(ctx context.Context, call chat.ToolCall) chat.ToolResult {
	var args triggerSyncArgs
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return errorResult(call.ID, "invalid arguments: "+err.Error())
	}

	if args.AppID == nil || *args.AppID == "" {
		// Omitting it used to mean "every app in the database" — see SyncTrigger.
		return errorResult(call.ID, "app_id is required")
	}

	if e.trigger == nil {
		return errorResult(call.ID, "sync service not available")
	}

	// Ownership, before anything is started.
	//
	// app_id arrives from the model, which got it from the conversation, so it
	// is caller-supplied input. Every other tool on the chat surface routes
	// through the internal GraphQL and therefore inherits authorizeApp; this
	// one called the sync service directly and was the only tool with no
	// ownership check at all (F72). A sync is a write — it rebuilds the
	// ledger and spends the owner's Partner API rate limit.
	//
	// The check is this query rather than a new code path precisely so it
	// cannot drift from the gate the rest of the surface uses: `app(id:)`
	// resolves through authorizeApp and answers "app not found" for an app the
	// caller's orgs do not own.
	// isDemo comes back too: the sync service refuses a demo app
	// (refuseUnsyncableApp), so firing one would report "sync_started" for a
	// sync that is then silently dropped. Say so instead.
	probe, err := e.gql.Execute(ctx, `query($id: ID!) { app(id: $id) { id isDemo } }`,
		map[string]any{"id": *args.AppID})
	if err != nil {
		return errorResult(call.ID, err.Error())
	}
	var probed struct {
		App struct {
			IsDemo bool `json:"isDemo"`
		} `json:"app"`
	}
	if err := json.Unmarshal(probe, &probed); err == nil && probed.App.IsDemo {
		return chat.ToolResult{
			ToolCallID: call.ID,
			Content:    `{"status": "not_started", "message": "This is the sample app. Its data is seeded, not synced from Shopify, so there is nothing to refresh."}`,
		}
	}

	// Fire and forget — sync runs in background. Detach from the chat request's
	// cancellation but keep its values (request-scoped logger + request_id), so the
	// triggered sync's logs stay attributable to the chat request that asked for it.
	bgCtx := context.WithoutCancel(ctx)

	go func() {
		defer logging.Recover(bgCtx, "chat-trigger-sync")
		_ = e.trigger.TriggerSync(bgCtx, *args.AppID)
	}()
	return chat.ToolResult{
		ToolCallID: call.ID,
		Content:    fmt.Sprintf(`{"status": "sync_started", "message": "Sync triggered for app %s. Use get_sync_status to check progress."}`, *args.AppID),
	}
}

type statusArgs struct {
	AppID string `json:"app_id"`
}

func (e *executor) getSyncStatus(ctx context.Context, call chat.ToolCall) chat.ToolResult {
	var args statusArgs
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return errorResult(call.ID, "invalid arguments: "+err.Error())
	}

	// Get app details which include tracking status
	query := `query($id: ID!) {
		app(id: $id) {
			id name trackingEnabled installCount isDemo
		}
	}`

	data, err := e.gql.Execute(ctx, query, map[string]any{"id": args.AppID})
	if err != nil {
		return errorResult(call.ID, err.Error())
	}
	return chat.ToolResult{ToolCallID: call.ID, Content: string(data)}
}

func errorResult(toolCallID, msg string) chat.ToolResult {
	return chat.ToolResult{
		ToolCallID: toolCallID,
		Content:    fmt.Sprintf(`{"error": %q}`, msg),
		IsError:    true,
	}
}
