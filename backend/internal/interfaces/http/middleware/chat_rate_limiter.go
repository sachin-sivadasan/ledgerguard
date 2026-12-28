package middleware

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// ChatRateLimitStore is deliberately a LOCAL copy of
// revenue_api/interfaces/http/middleware.RateLimitStore's exact method signature,
// not an import of that type: internal/infrastructure/persistence already imports this
// package (user_repository.go, for ErrUserNotFound), and the revenue_api middleware
// package imports back down into revenue_api/application/service and from there into
// persistence — importing it here would close that cycle
// (persistence -> this package -> revenue_api middleware -> revenue_api service ->
// persistence). Go satisfies interfaces structurally, so the same concrete
// *revenueMiddleware.RedisRateLimitStore / *revenueMiddleware.InMemoryRateLimitStore
// values main.go already builds for the Revenue API limiter are passed in here
// unchanged — this is still "reusing the existing RateLimitStore interface and its
// Redis implementation," just without a second package depending on revenue_api's
// middleware package to say so.
type ChatRateLimitStore interface {
	Increment(ctx context.Context, key string, window time.Duration) (count int64, err error)
}

// ChatRateLimiter bounds POST /api/v1/chat per authenticated user. Every call through
// that route is a paid model call (up to maxToolIterations of them — see
// internal/chat/handler.go), and the route previously carried no limit of its own: only
// AuthMW gates it (router.go), and the API-key RateLimiter mounted on the Revenue API
// routes is a no-op here because chat callers authenticate with Firebase and never have
// an api key in context (see its APIKeyFromContext short-circuit in rate_limiter.go —
// that is the exact trap this type exists to avoid repeating: it deliberately keys on
// the authenticated USER, not an API key, so it actually limits anything).
//
// Reuses ratelimit.RateLimitStore (and, in production, ratelimit.RedisRateLimitStore)
// from the Revenue API middleware package rather than inventing a second counter
// implementation — the backend runs multiple api replicas, so the budget has to be
// fleet-wide (one Redis-backed counter), not per-process.
//
// Fail-closed by default (decision, not an accident): unlike the Shopify Partner API
// limiter (ADR-079), which fails closed because overspending there risks losing Partner
// API access entirely, this limiter's two outcomes are "deny one chat message" (fail
// closed, store error) vs. "let an unbounded number of paid model calls through while
// the rate-limit store is degraded" (fail open). A chat message is not a scarce
// external resource and the user can just retry; a decision whose main job is capping
// an operator's model bill should not go full-open exactly when its tracking store is
// unhealthy. SetFailOpen exists for an operator who disagrees for their deployment.
type ChatRateLimiter struct {
	store    ChatRateLimitStore
	limit    int
	window   time.Duration
	failOpen bool
}

// NewChatRateLimiter creates a per-user rate limiter. limit is the number of
// POST /api/v1/chat requests one user may make within window; both are meant to be
// configured (config.ChatConfig), not hardcoded at a call site. store is typically
// *revenueMiddleware.RedisRateLimitStore in production (fleet-wide) — see
// ChatRateLimitStore's doc comment for why it isn't imported by type name here.
func NewChatRateLimiter(store ChatRateLimitStore, limit int, window time.Duration) *ChatRateLimiter {
	return &ChatRateLimiter{
		store:  store,
		limit:  limit,
		window: window,
		// Fail closed by default — see type doc comment.
		failOpen: false,
	}
}

// SetFailOpen overrides the store-error behavior (true = allow the request through on a
// store error, false = 429/503 it). Default is fail-closed.
func (m *ChatRateLimiter) SetFailOpen(v bool) { m.failOpen = v }

// Middleware returns the HTTP middleware. It must run AFTER the auth middleware that
// populates UserFromContext — a request with no user in context is refused rather than
// silently let through or charged against a shared/empty key, which would be exactly
// the "guard present but blind" failure mode this exists to avoid (an unkeyed limiter
// is not a limiter).
func (m *ChatRateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := UserFromContext(r.Context())
		if user == nil {
			apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
			return
		}

		windowKey := "chat_ratelimit:" + user.ID.String() + ":" + strconv.FormatInt(time.Now().Truncate(m.window).Unix(), 10)

		count, err := m.store.Increment(r.Context(), windowKey, m.window)
		if err != nil {
			lg := logging.FromContext(r.Context())
			fields := []zap.Field{zap.String("window_key", windowKey), zap.Error(err), zap.Bool("fail_open", m.failOpen)}
			if m.failOpen {
				lg.Warn("chat rate limiter store error", fields...)
				next.ServeHTTP(w, r)
				return
			}
			lg.Error("chat rate limiter store error", fields...)
			apierror.WriteStatus(w, http.StatusServiceUnavailable, "rate limiter unavailable")
			return
		}

		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(m.limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(maxInt(0, m.limit-int(count))))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(m.window).Unix(), 10))

		if int(count) > m.limit {
			w.Header().Set("Retry-After", strconv.Itoa(int(m.window.Seconds())))
			apierror.WriteStatus(w, http.StatusTooManyRequests, "chat rate limit exceeded")
			return
		}

		next.ServeHTTP(w, r)
	})
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
