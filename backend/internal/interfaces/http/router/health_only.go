package router

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
	lgmw "github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
)

// NewHealthOnly builds the router for a process that is not the api role: a
// listener that serves /health and nothing else.
//
// A worker or scheduler instance needs a listener even though it serves no
// API. deploy/cohost/docker-compose.cohost.yml probes
// `wget http://localhost:8080/health` for every service, and every service is
// `restart: unless-stopped` — so a role with no listener is permanently
// unhealthy and restarts forever, which looks like a crash loop and is in fact
// a wiring decision.
//
// This is a SEPARATE mux rather than New() with the handlers left nil, and
// deliberately so: New() mounts whatever handlers it is given, and a future
// handler added there without a nil check would appear on every worker and
// scheduler instance. Here the surface cannot grow by accident — there is
// exactly one unconditional route (/health) and one conditional one
// (/metrics, see below), and the NotFound answer says what this process is
// rather than implying the resource is missing.
//
// prometheusHandler and internalMW mirror router.New's /metrics gating
// exactly (router.go: both must be non-nil, or the route is not registered
// at all — a deployment with no INTERNAL_KEY configured gets no /metrics
// here either, rather than an unauthenticated one). This exists because two
// of the three Prometheus instruments (internal/infrastructure/metrics)
// are produced IN a worker process — FullSyncDuration inside the full-sync
// queue processor, RateLimitWaitSeconds inside the Shopify Partner client
// calls queue jobs make — and worker/scheduler are exactly the roles that
// get this mux instead of router.New. Without this, those two series are
// produced on a process whose only listener cannot expose them, so they
// read as permanently zero on the one surface anyone can scrape.
func NewHealthOnly(healthHandler *handler.HealthHandler, role string, prometheusHandler http.Handler, internalMW func(http.Handler) http.Handler) *chi.Mux {
	r := chi.NewRouter()

	r.Use(chimw.Recoverer)
	r.Use(chimw.RequestID)
	r.Use(lgmw.RequestLogger)
	r.Use(lgmw.ResponseLogger)

	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error": "this process runs the " + role + " role and serves only /health; " +
				"the API is served by the api role",
			"role": role,
		})
	})

	// Registered unconditionally. The whole point of this mux is that the
	// route exists; making it conditional would reintroduce the restart loop
	// for exactly the case the caller cannot check.
	r.Get("/health", healthHandler.Health)

	// Prometheus metrics — gated identically to router.New's /metrics (see
	// its comment above that mount). Both prometheusHandler and internalMW
	// must be present, or the route is simply absent: a process with no
	// INTERNAL_KEY configured must not expose metrics unauthenticated just
	// because it happens to be the process that produced them.
	if prometheusHandler != nil && internalMW != nil {
		r.With(internalMW).Get("/metrics", prometheusHandler.ServeHTTP)
	}

	return r
}
