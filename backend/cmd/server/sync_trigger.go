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

// syncWiring is what chooseSyncTriggerMode decides from, as named fields
// rather than three positional bools of the same type.
//
// The old signature was chooseSyncTriggerMode(queueEnabled,
// haveQueueSyncService, haveSyncService bool). Transposing any two
// arguments compiled silently, and the specific transposition of the first
// two makes syncTriggerModeRefused unreachable — so the fifth unlocked
// rebuild route reopens, and a nil *SyncService gets boxed into the
// handler.SyncTrigger interface where a nil check no longer sees it. Keyed
// literals cannot be transposed.
//
// QueueEnabled must be cfg.Queue.Enabled — the same flag SyncHandler's
// WithQueueEnabled guard checks and the same flag SyncScheduler checks
// before deciding whether to start. The two Have* fields are PRESENCE, not
// the pointers themselves, so a typed-nil *T boxed into an interface can
// never be mistaken for "present" here, and so the decision is callable
// from a table test with no server construction at all.
type syncWiring struct {
	QueueEnabled         bool
	HaveQueueSyncService bool
	HaveSyncService      bool
}

// chooseSyncTriggerMode is the pure decision behind main.go's "Wire auto-sync
// trigger on app selection" step.
func chooseSyncTriggerMode(w syncWiring) syncTriggerMode {
	switch {
	case w.HaveQueueSyncService:
		return syncTriggerModeQueue
	case w.QueueEnabled:
		return syncTriggerModeRefused
	case w.HaveSyncService:
		return syncTriggerModeDirect
	default:
		return syncTriggerModeNone
	}
}
