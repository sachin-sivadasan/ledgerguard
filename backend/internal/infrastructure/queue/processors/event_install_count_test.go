package processors

import (
	"context"
	"testing"
	"time"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/external"
)

// runEventSync drives EventProcessor with the given events and returns the
// app repo so a test can see every install-count write.
func runEventSync(t *testing.T, startingInstalls int, events []external.AppEvent) *mockAppRepo {
	t.Helper()
	_, lm, pt := setupRedis(t)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	// setupProcessorContext builds the app; give it the install count under test.
	appRepo.apps[appID].InstallCount = startingInstalls

	syncJobRepo := newMockSyncJobRepo()
	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeEventSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeEventSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewEventProcessor(
		&mockEventFetcher{events: events},
		&mockAppEventRepo{},
		&mockSubRepo{},
		appRepo, partnerRepo, decryptor, syncJobRepo, lm, pt,
	)
	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process: %v", err)
	}
	return appRepo
}

// An empty event response ZEROED the app's install count, on a sync that then
// reported `completed`.
//
// CountInstalls([]) returns (0,0) by construction — CountLifecycle over an
// empty slice yields a zero-valued struct — and the processor wrote that
// whenever it differed from the stored value. So one empty fetch (a rate
// limit, an API hiccup, an out-of-support version returning nothing) turned
// "500 installs" into "0 installs" and looked like a clean sync.
//
// The irony the finding names: the comment beside that write explains the
// targeted single-column update exists so a minutes-long job cannot clobber a
// user-set column. This is the column it failed to protect (F100c).
func TestEventSync_EmptyEventsDoesNotZeroInstallCount(t *testing.T) {
	appRepo := runEventSync(t, 500, nil)

	for _, w := range appRepo.installWrites {
		if w == 0 {
			t.Errorf("an empty event fetch wrote install_count = 0 over a stored 500; writes: %v", appRepo.installWrites)
		}
	}
	if len(appRepo.installWrites) != 0 {
		t.Errorf("an empty event fetch wrote the install count at all: %v — zero events is not evidence of zero installs", appRepo.installWrites)
	}
}

// A real event set must still be persisted — otherwise the fix above is just
// "never write the install count".
func TestEventSync_RealEventsStillPersistTheCount(t *testing.T) {
	now := time.Now().UTC()
	shop := func(id string) string { return "gid://shopify/Shop/" + id }
	appRepo := runEventSync(t, 0, []external.AppEvent{
		{Type: "RELATIONSHIP_INSTALLED", ShopID: shop("1"), OccurredAt: now.Add(-48 * time.Hour)},
		{Type: "RELATIONSHIP_INSTALLED", ShopID: shop("2"), OccurredAt: now.Add(-24 * time.Hour)},
		{Type: "RELATIONSHIP_UNINSTALLED", ShopID: shop("2"), OccurredAt: now.Add(-1 * time.Hour)},
	})

	if len(appRepo.installWrites) == 0 {
		t.Fatal("a real event set did not persist the install count at all")
	}
	if got := appRepo.installWrites[len(appRepo.installWrites)-1]; got != 1 {
		t.Errorf("install count = %d, want 1 (shop 1 installed, shop 2 installed then uninstalled)", got)
	}
}

// A brand-new app genuinely has zero installs and zero events. Nothing
// changed, so nothing should be written — and the guard above must not be the
// reason, or it would mask a real first write.
func TestEventSync_NewAppWithNoEventsWritesNothing(t *testing.T) {
	appRepo := runEventSync(t, 0, nil)

	if len(appRepo.installWrites) != 0 {
		t.Errorf("wrote the install count for an app with nothing to record: %v", appRepo.installWrites)
	}
}
