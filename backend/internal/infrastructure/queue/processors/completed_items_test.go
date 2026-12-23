package processors

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
)

// setupRedisWithRepo is setupRedis with the ProgressTracker bound to the SAME
// sync-job repo the processor is given.
//
// setupRedis builds the tracker with its own newMockSyncJobRepo(), so progress
// writes land in an object the test never reads — every assertion on persisted
// progress then compares 0 against 0 and passes. All three mutations for F98
// passed because of exactly that, and only the mutation run revealed it.
func setupRedisWithRepo(t *testing.T, repo *mockSyncJobRepo) (*queue.LockManager, *queue.ProgressTracker) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { client.Close() })
	return queue.NewLockManager(client), queue.NewProgressTracker(client, repo, 0, 0)
}

// completed_items is what every progress surface reports as work done. Three
// of seven processors wrote a number that was not a count of work (F98), and
// store_sync had no failure counter at all (F100b).

// A store_sync in which every brand fetch fails persisted 500/500 and
// `completed`. The real count went only to the message and the log.
func TestStoreSync_EveryFetchFailingIsNotFullCompletion(t *testing.T) {
	syncJobRepo := newMockSyncJobRepo()
	lm, pt := setupRedisWithRepo(t, syncJobRepo)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	domains := []*entity.Subscription{}
	for i := 0; i < 3; i++ {
		domains = append(domains, &entity.Subscription{
			ID: uuid.New(), AppID: appID,
			MyshopifyDomain: "shop" + string(rune('a'+i)) + ".myshopify.com",
			Status:          "ACTIVE", RiskState: valueobject.RiskStateSafe,
		})
	}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeStoreSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeStoreSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewStoreProcessor(
		&mockBrandFetcher{err: errors.New("storefront 503")},
		newMockShopRepo(), &mockSubRepo{subs: domains},
		appRepo, partnerRepo, decryptor, syncJobRepo, lm, pt,
	)
	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process: %v", err)
	}

	total, completed := syncJobRepo.progressFor(payload.JobID)
	if total == 0 {
		t.Fatalf("total is 0, so every assertion below is vacuous")
	}
	if completed == total {
		t.Errorf("persisted %d/%d completed while every brand fetch failed", completed, total)
	}
	if completed != 0 {
		t.Errorf("completed = %d, want 0 — nothing was fetched", completed)
	}

	// The failure counter's only observable effect today is the message —
	// Progress.Message has no DB column (F97, fixed in the next commit), so
	// this reads it from Redis while it is still there. Without the counter
	// store_sync reported nothing at all about the failures (F100b).
	prog, err := pt.GetProgress(context.Background(), payload.JobID)
	if err != nil || prog == nil {
		t.Fatalf("no progress in Redis (err=%v)", err)
	}
	if !strings.Contains(prog.Message, "3 failed") {
		t.Errorf("the message does not report the failures: %q", prog.Message)
	}
}

// And a store_sync where everything succeeds must still report full completion,
// or the fix above is just "always report less".
func TestStoreSync_AllSucceedingReportsFullCompletion(t *testing.T) {
	syncJobRepo := newMockSyncJobRepo()
	lm, pt := setupRedisWithRepo(t, syncJobRepo)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	subs := []*entity.Subscription{{
		ID: uuid.New(), AppID: appID, MyshopifyDomain: "shop.myshopify.com",
		Status: "ACTIVE", RiskState: valueobject.RiskStateSafe,
	}}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeStoreSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeStoreSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewStoreProcessor(
		&mockBrandFetcher{shop: &entity.Shop{ID: uuid.New(), MyshopifyDomain: "shop.myshopify.com"}},
		newMockShopRepo(), &mockSubRepo{subs: subs},
		appRepo, partnerRepo, decryptor, syncJobRepo, lm, pt,
	)
	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process: %v", err)
	}

	total, completed := syncJobRepo.progressFor(payload.JobID)
	if total > 0 && completed != total {
		t.Errorf("persisted %d/%d with every fetch succeeding", completed, total)
	}
}

// status_sync wrote len(subscriptions) regardless of its own updated/failed
// tallies, so a wave in which every event fetch failed still persisted "all
// subscriptions completed".
func TestStatusSync_FailedShopsAreNotCountedAsCompleted(t *testing.T) {
	syncJobRepo := newMockSyncJobRepo()
	lm, pt := setupRedisWithRepo(t, syncJobRepo)
	appID, userID, partnerID, appRepo, partnerRepo, decryptor := setupProcessorContext(t)

	subs := []*entity.Subscription{}
	for i := 0; i < 3; i++ {
		subs = append(subs, &entity.Subscription{
			ID: uuid.New(), AppID: appID,
			ShopifyShopGID:  "gid://shopify/Shop/" + string(rune('1'+i)),
			MyshopifyDomain: "s.myshopify.com",
			Status:          "ACTIVE", RiskState: valueobject.RiskStateSafe,
		})
	}

	payload := makePayload(appID, userID, partnerID, entity.SyncJobTypeStatusSync)
	syncJobRepo.jobs[payload.JobID] = entity.NewSyncJob(appID, userID, partnerID, entity.SyncJobTypeStatusSync, 0)
	syncJobRepo.jobs[payload.JobID].ID = payload.JobID

	p := NewStatusProcessor(
		&mockEventFetcher{err: errors.New("partner api 500")},
		&mockSubRepo{subs: subs}, appRepo, partnerRepo, decryptor, syncJobRepo, lm, pt,
	)
	if err := p.Process(context.Background(), payload); err != nil {
		t.Fatalf("Process: %v", err)
	}

	total, completed := syncJobRepo.progressFor(payload.JobID)
	if total == 0 {
		t.Fatalf("total is 0, so every assertion below is vacuous")
	}
	if completed == total {
		t.Errorf("persisted %d/%d completed while every shop's event fetch failed", completed, total)
	}
}
