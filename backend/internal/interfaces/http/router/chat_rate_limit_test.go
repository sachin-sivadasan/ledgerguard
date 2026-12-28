package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	revenueMiddleware "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/interfaces/http/middleware"
)

// --- Fakes: a real AuthMW, driven by a real Firebase-shaped token, not a stub ---
//
// These exist so the tests below exercise the ACTUAL chain mounted at
// POST /api/v1/chat (AuthMW -> ChatRateLimiterMW -> ChatHandler), not a handler called
// directly and not the rate limiter tested in isolation. Both of those are necessary
// per the task brief, and this file covers the one that proves the wiring: a request
// built with httptest.NewRequest, routed through New(Config{...}), carrying a bearer
// token this AuthMW actually verifies into a real *entity.User in context.

// fakeTokenVerifier maps a bearer token string directly to Firebase claims, so two
// different "users" in a test are two different tokens — exactly how two different
// signed-in people would look to AuthMW in production.
type fakeTokenVerifier struct {
	claimsByToken map[string]*service.TokenClaims
}

func (f *fakeTokenVerifier) VerifyIDToken(ctx context.Context, idToken string) (*service.TokenClaims, error) {
	c, ok := f.claimsByToken[idToken]
	if !ok {
		return nil, context.DeadlineExceeded // any non-nil error; AuthMW maps it to 401
	}
	return c, nil
}

// fakeUserRepo resolves a Firebase UID to a stable *entity.User, created lazily on
// first lookup (mirrors how AuthMiddleware provisions a user on first login) so each
// UID consistently maps to one uuid for the lifetime of the test.
type fakeUserRepo struct {
	byUID map[string]*entity.User
}

func newFakeUserRepo() *fakeUserRepo { return &fakeUserRepo{byUID: map[string]*entity.User{}} }

func (r *fakeUserRepo) FindByID(ctx context.Context, id uuid.UUID) (*entity.User, error) {
	for _, u := range r.byUID {
		if u.ID == id {
			return u, nil
		}
	}
	return nil, middleware.ErrUserNotFound
}

func (r *fakeUserRepo) FindByFirebaseUID(ctx context.Context, firebaseUID string) (*entity.User, error) {
	u, ok := r.byUID[firebaseUID]
	if !ok {
		return nil, middleware.ErrUserNotFound
	}
	return u, nil
}

func (r *fakeUserRepo) Create(ctx context.Context, user *entity.User) error {
	r.byUID[user.FirebaseUID] = user
	return nil
}

func (r *fakeUserRepo) Update(ctx context.Context, user *entity.User) error { return nil }

func (r *fakeUserRepo) UpdatePlanTier(ctx context.Context, id uuid.UUID, tier valueobject.PlanTier) (valueobject.PlanTier, error) {
	return valueobject.PlanTierFree, nil
}

// buildChatRouterConfig assembles a real AuthMW (backed by fakeTokenVerifier +
// fakeUserRepo, so UserFromContext is populated by the SAME code path production
// uses) plus whatever rate-limiter middleware the caller wants mounted at
// cfg.ChatRateLimiterMW, and a trivial 200-OK ChatHandler. "userA"/"userB" are bearer
// tokens the verifier recognizes as two distinct Firebase users.
func buildChatRouterConfig(t *testing.T, rateLimiterMW func(http.Handler) http.Handler) http.Handler {
	t.Helper()

	verifier := &fakeTokenVerifier{claimsByToken: map[string]*service.TokenClaims{
		"userA-token": {UID: "firebase-user-a", Email: "a@example.com", EmailVerified: true},
		"userB-token": {UID: "firebase-user-b", Email: "b@example.com", EmailVerified: true},
	}}
	userRepo := newFakeUserRepo()
	// Pre-provision both users with deterministic IDs so assertions are stable.
	_ = userRepo.Create(context.Background(), &entity.User{ID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), FirebaseUID: "firebase-user-a", Email: "a@example.com"})
	_ = userRepo.Create(context.Background(), &entity.User{ID: uuid.MustParse("22222222-2222-2222-2222-222222222222"), FirebaseUID: "firebase-user-b", Email: "b@example.com"})

	authMiddleware := middleware.NewAuthMiddleware(verifier, userRepo)

	chatHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	return New(Config{
		ChatHandler:       chatHandler.ServeHTTP,
		AuthMW:            authMiddleware.Authenticate,
		ChatRateLimiterMW: rateLimiterMW,
	})
}

func doChatPost(mux http.Handler, bearer string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat/", nil)
	req.Header.Set("Authorization", "Bearer "+bearer)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func newRedisStoreForTest(t *testing.T, addr string) *revenueMiddleware.RedisRateLimitStore {
	t.Helper()
	client := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { client.Close() })
	return revenueMiddleware.NewRedisRateLimitStore(client)
}

// TestChatRoute_PerUserRateLimit_FiresOnTheRealRoute drives real requests through
// New(Config{...}) — the actual router, the actual AuthMW, the actual
// ChatRateLimiter.Middleware — and proves the limit fires once a Firebase-authenticated
// user exceeds it on POST /api/v1/chat.
func TestChatRoute_PerUserRateLimit_FiresOnTheRealRoute(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)

	const limit = 3
	store := newRedisStoreForTest(t, mr.Addr())
	limiter := middleware.NewChatRateLimiter(store, limit, time.Minute)

	mux := buildChatRouterConfig(t, limiter.Middleware)

	for i := 1; i <= limit; i++ {
		rec := doChatPost(mux, "userA-token")
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200 (within limit)", i, rec.Code)
		}
	}

	rec := doChatPost(mux, "userA-token")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("request %d (over limit): status = %d, want 429", limit+1, rec.Code)
	}
}

// TestChatRoute_PerUserRateLimit_IsPerUser proves user A exhausting the budget does
// NOT block user B — the key must be the authenticated user, not e.g. a global or
// IP-based counter.
func TestChatRoute_PerUserRateLimit_IsPerUser(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)

	const limit = 2
	store := newRedisStoreForTest(t, mr.Addr())
	limiter := middleware.NewChatRateLimiter(store, limit, time.Minute)

	mux := buildChatRouterConfig(t, limiter.Middleware)

	// Exhaust user A's budget.
	for i := 1; i <= limit; i++ {
		if rec := doChatPost(mux, "userA-token"); rec.Code != http.StatusOK {
			t.Fatalf("userA request %d: status = %d, want 200", i, rec.Code)
		}
	}
	if rec := doChatPost(mux, "userA-token"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("userA over-limit request: status = %d, want 429", rec.Code)
	}

	// User B must be unaffected.
	if rec := doChatPost(mux, "userB-token"); rec.Code != http.StatusOK {
		t.Fatalf("userB request after userA exhausted their budget: status = %d, want 200 "+
			"(the limit must be per-user, not shared)", rec.Code)
	}
}

// TestChatRoute_RateLimit_SharesBudgetAcrossInstances mirrors how
// partner_rate_limiter_test.go proves fleet-wide sharing: two ChatRateLimiter values
// built from two separate redis.Client connections to ONE miniredis (standing in for
// two api replicas) must see one combined budget for the same user, not two private
// ones.
func TestChatRoute_RateLimit_SharesBudgetAcrossInstances(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)

	const limit = 2
	storeA := newRedisStoreForTest(t, mr.Addr())
	storeB := newRedisStoreForTest(t, mr.Addr())
	limiterA := middleware.NewChatRateLimiter(storeA, limit, time.Minute)
	limiterB := middleware.NewChatRateLimiter(storeB, limit, time.Minute)

	muxA := buildChatRouterConfig(t, limiterA.Middleware)
	muxB := buildChatRouterConfig(t, limiterB.Middleware)

	// "Instance A" consumes the whole budget.
	for i := 1; i <= limit; i++ {
		if rec := doChatPost(muxA, "userA-token"); rec.Code != http.StatusOK {
			t.Fatalf("instance A request %d: status = %d, want 200", i, rec.Code)
		}
	}

	// "Instance B" — a different process sharing the same Redis — must see the budget
	// already exhausted for the SAME user.
	rec := doChatPost(muxB, "userA-token")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("GUARD FAILED TO DISCOVER ITS SUBJECT: instance B answered %d for a user "+
			"whose budget instance A already exhausted — the two instances are not sharing "+
			"one fleet-wide counter", rec.Code)
	}
}

// TestChatRoute_NoRateLimiterMounted_AllowsUnboundedRequests is the negative control
// for mutation 1 (documented in verification.md / the task report): removing
// ChatRateLimiterMW from the route must let requests through without limit. It is
// kept here, permanently green, as a lock on the "no limiter" baseline the other tests
// in this file are contrasted against — it is NOT exercising the fix, it is showing
// what the exposure looked like before it.
func TestChatRoute_NoRateLimiterMounted_AllowsUnboundedRequests(t *testing.T) {
	mux := buildChatRouterConfig(t, nil)

	for i := 1; i <= 10; i++ {
		if rec := doChatPost(mux, "userA-token"); rec.Code != http.StatusOK {
			t.Fatalf("request %d with no rate limiter mounted: status = %d, want 200", i, rec.Code)
		}
	}
}
