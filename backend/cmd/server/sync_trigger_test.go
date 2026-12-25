package main

import "testing"

// chooseSyncTriggerMode is the decision behind the fifth unguarded
// RebuildFromTransactions caller found after Task 12's first round:
// AppHandler.SetSyncTrigger used to fall back to the unlocked SyncService
// whenever queueSyncService was nil, which happens not only when
// cfg.Queue.Enabled is false but also when the queue is enabled and Redis is
// simply unavailable at boot (a Warn, not fatal). The critical case this
// pins is queueEnabled=true, haveQueueSyncService=false, haveSyncService=true
// -- that combination must refuse, not fall back.
func TestChooseSyncTriggerMode(t *testing.T) {
	cases := []struct {
		name                 string
		queueEnabled         bool
		haveQueueSyncService bool
		haveSyncService      bool
		want                 syncTriggerMode
	}{
		{
			name:                 "queue service present and queue enabled -> queue mode",
			queueEnabled:         true,
			haveQueueSyncService: true,
			haveSyncService:      true,
			want:                 syncTriggerModeQueue,
		},
		{
			// Belt-and-suspenders: prefer the queue trigger even if it
			// somehow exists while cfg.Queue.Enabled reads false.
			name:                 "queue service present even if queueEnabled false -> queue mode",
			queueEnabled:         false,
			haveQueueSyncService: true,
			haveSyncService:      true,
			want:                 syncTriggerModeQueue,
		},
		{
			// The critical, previously-wrong case: queue enabled, Redis
			// down (or syncJobRepo/appRepo/partnerRepo/encryptor nil) so
			// queueSyncService was never built, but the pre-queue
			// SyncService still exists. Must refuse, not fall back to the
			// unlocked path.
			name:                 "queue enabled but queue service unavailable, direct service exists -> refused",
			queueEnabled:         true,
			haveQueueSyncService: false,
			haveSyncService:      true,
			want:                 syncTriggerModeRefused,
		},
		{
			name:                 "queue enabled, nothing available at all -> refused",
			queueEnabled:         true,
			haveQueueSyncService: false,
			haveSyncService:      false,
			want:                 syncTriggerModeRefused,
		},
		{
			name:                 "queue disabled, direct service exists -> direct mode",
			queueEnabled:         false,
			haveQueueSyncService: false,
			haveSyncService:      true,
			want:                 syncTriggerModeDirect,
		},
		{
			name:                 "queue disabled, nothing exists -> none",
			queueEnabled:         false,
			haveQueueSyncService: false,
			haveSyncService:      false,
			want:                 syncTriggerModeNone,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := syncWiring{
				QueueEnabled:         c.queueEnabled,
				HaveQueueSyncService: c.haveQueueSyncService,
				HaveSyncService:      c.haveSyncService,
			}
			got := chooseSyncTriggerMode(w)
			if got != c.want {
				t.Errorf("chooseSyncTriggerMode(%+v) = %v, want %v", w, got, c.want)
			}
		})
	}
}
