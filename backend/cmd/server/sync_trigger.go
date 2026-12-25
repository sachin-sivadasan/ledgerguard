package main

// syncTriggerMode is the auto-sync wiring decision made once at boot for the
// "run an initial sync when a new app is selected" trigger
// (AppHandler.SetSyncTrigger).
type syncTriggerMode int

const (
	// syncTriggerModeNone: neither a queue-backed nor a direct sync service
	// exists. Nothing is wired.
	syncTriggerModeNone syncTriggerMode = iota
	// syncTriggerModeQueue: wire the queue-backed trigger (QueueSyncService),
	// which has a lock manager.
	syncTriggerModeQueue
	// syncTriggerModeDirect: wire SyncService directly. SyncService has no
	// lock manager (ADR-073), so this is only safe when the queue is not
	// meant to own syncing at all for this deployment.
	syncTriggerModeDirect
	// syncTriggerModeRefused: the queue is supposed to own syncing in this
	// deployment (cfg.Queue.Enabled) but the queue sync service could not be
	// built — e.g. Redis is unavailable, which main.go's scheduler wiring
	// logs as a Warn, not a fatal error. Falling back to SyncService here
	// would reopen, through this fire-and-forget goroutine
	// (SyncService.TriggerSync), the exact unlocked-rebuild hazard ADR-073
	// closed on the HTTP routes (POST /api/v1/sync/{appID} etc). No
	// auto-sync is safer than an unlocked one, so this mode wires nothing.
	syncTriggerModeRefused
)

// chooseSyncTriggerMode is the pure decision behind main.go's "Wire auto-sync
// trigger on app selection" step. It takes presence as bools, not the
// pointers themselves, so a typed-nil *T boxed into the handler.SyncTrigger
// interface can never be mistaken for "present" here, and so the decision is
// callable from a table test with no server construction at all.
//
// queueEnabled must be cfg.Queue.Enabled — the same flag SyncHandler's
// WithQueueEnabled guard checks and the same flag SyncScheduler checks before
// deciding whether to start.
func chooseSyncTriggerMode(queueEnabled, haveQueueSyncService, haveSyncService bool) syncTriggerMode {
	switch {
	case haveQueueSyncService:
		return syncTriggerModeQueue
	case queueEnabled:
		return syncTriggerModeRefused
	case haveSyncService:
		return syncTriggerModeDirect
	default:
		return syncTriggerModeNone
	}
}
