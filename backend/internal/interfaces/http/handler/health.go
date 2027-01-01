package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
)

type DBChecker interface {
	Ping(ctx context.Context) error
}

// SchemaChecker is optionally implemented by the DB to report migration state.
// When available, the health check also fails on a dirty or unapplied schema
// (a pool ping alone can't detect a half-migrated database).
type SchemaChecker interface {
	MigrationStatus(ctx context.Context) (version int64, dirty bool, err error)
}

type HealthHandler struct {
	db DBChecker

	// authReported is set once WithAuthConfigured has been called; handlers
	// built without it keep the previous response shape exactly, so an
	// existing deployment's health check does not change meaning on upgrade.
	authReported   bool
	authConfigured bool

	// dbReported is set once WithDatabaseConfigured has been called; handlers
	// built without it (e.g. the existing tests that pass a DBChecker or a
	// literal nil directly) keep the previous response shape exactly.
	dbReported   bool
	dbConfigured bool
}

// WithAuthConfigured tells the health check whether Firebase auth came up.
//
// It matters because when it did not, main.go continues with a nil auth
// middleware and the router never registers ANY of the authenticated route
// groups. The host then serves /health 200 while every human-facing endpoint
// answers 404, and the Revenue API keeps working because its key middleware
// has no Firebase dependency — so nothing looks broken from the outside
// (F88). This is the same reasoning as the dirty-schema check below: the
// monitor is the only thing watching.
func (h *HealthHandler) WithAuthConfigured(ok bool) *HealthHandler {
	h.authReported = true
	h.authConfigured = ok
	return h
}

// WithDatabaseConfigured tells the health check whether database
// construction actually produced a usable connection pool.
//
// main.go passes its `*persistence.PostgresDB` straight into NewHealthHandler
// even when that pointer is nil (the unparseable-DSN boot path) — a typed nil
// pointer stored in the DBChecker interface makes the interface itself
// non-nil, so Health's old `h.db != nil` check was true and Ping ran on a
// nil receiver (F52). Rather than guard Ping itself — which would have
// nowhere to report "unreachable" from except returning nil, i.e. reporting
// the database healthy — Health now checks dbReported/dbConfigured *before*
// ever touching h.db, so a configured-but-absent database short-circuits
// around Ping (and the nil receiver) entirely. We report it the same way
// WithAuthConfigured does for "not configured": degraded, not silently ok.
func (h *HealthHandler) WithDatabaseConfigured(ok bool) *HealthHandler {
	h.dbReported = true
	h.dbConfigured = ok
	return h
}

type HealthResponse struct {
	Status   string `json:"status"`
	Database string `json:"database"`
	Schema   string `json:"schema,omitempty"`
	Auth     string `json:"auth,omitempty"`
}

func NewHealthHandler(db DBChecker) *HealthHandler {
	return &HealthHandler{db: db}
}

func (h *HealthHandler) Health(w http.ResponseWriter, r *http.Request) {
	resp := HealthResponse{
		Status:   "ok",
		Database: "not configured",
	}
	statusCode := http.StatusOK

	if h.dbReported && !h.dbConfigured {
		resp.Status = "degraded"
		resp.Database = "unreachable"
		statusCode = http.StatusServiceUnavailable
	} else if h.db != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		if err := h.db.Ping(ctx); err != nil {
			resp.Status = "degraded"
			resp.Database = "disconnected"
			statusCode = http.StatusServiceUnavailable
		} else {
			resp.Database = "connected"

			// If the DB can report migration state, fail on a dirty or
			// unapplied schema — a half-migrated DB pings fine but errors on
			// real queries, so a pool ping alone would falsely report healthy.
			if sc, ok := h.db.(SchemaChecker); ok {
				version, dirty, err := sc.MigrationStatus(ctx)
				switch {
				case err != nil:
					resp.Status = "degraded"
					resp.Schema = "migrations not applied"
					statusCode = http.StatusServiceUnavailable
				case dirty:
					resp.Status = "degraded"
					resp.Schema = fmt.Sprintf("dirty at version %d", version)
					statusCode = http.StatusServiceUnavailable
				case version < persistence.ExpectedSchemaVersion:
					// The schema is clean but behind the binary: a sync
					// re-run won't fix it and serving would fail on
					// whatever shipped most recently. /health is
					// unauthenticated and publicly reachable (router.go,
					// proxied by nginx at `location /`), so THIS branch's
					// public body stays status-only — no version numbers, no
					// "behind" wording — and the expected-vs-actual pair
					// goes to the log instead, where only operators can see
					// it. The dirty and default branches above/below this
					// one are not status-only — they put the raw version
					// number in resp.Schema on the same unauthenticated
					// route; that broader disclosure is a known, separately
					// tracked item (see future.md), not something this
					// branch's comment should be read as describing.
					zap.L().Error("schema behind binary",
						zap.Int64("expected", persistence.ExpectedSchemaVersion),
						zap.Int64("actual", version))
					resp.Status = "degraded"
					statusCode = http.StatusServiceUnavailable
				default:
					resp.Schema = fmt.Sprintf("migrated (v%d)", version)
				}
			}
		}
	}

	if h.authReported {
		if h.authConfigured {
			resp.Auth = "configured"
		} else {
			resp.Status = "degraded"
			resp.Auth = "NOT configured — every authenticated route is absent from this host; " +
				"check that firebase-credentials.json is present and mounted"
			statusCode = http.StatusServiceUnavailable
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(resp)
}
