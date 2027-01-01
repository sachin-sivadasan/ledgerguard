package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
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

// isNilChecker reports whether db is unusable as a DBChecker in either of the
// two forms this binary can actually produce: a plain nil interface (nobody
// supplied one), or a non-nil interface wrapping a nil POINTER — the F52 trap.
// A typed nil such as a `(*persistence.PostgresDB)(nil)` stored in a DBChecker
// makes the interface itself non-nil, so a plain `db == nil` comparison misses
// it and a plain `db != nil` comparison wrongly treats it as usable, letting
// Ping run on a nil receiver.
//
// Scope, stated so nobody reads more into it: this covers nil interfaces and
// nil pointers and NOTHING else. A DBChecker backed by a nil map, slice, func
// or chan is also unusable and would NOT be detected here — those kinds are
// deliberately out of scope, because the only implementation in this tree is
// *persistence.PostgresDB and generalising for implementations that do not
// exist is speculation, not safety. If a second implementation ever arrives
// on a non-pointer nilable kind, this is the function to widen.
//
// Within that scope it is the single decision point: every nil-ness check on
// h.db below goes through it rather than re-deriving its own comparison, which
// is exactly how round 2's `h.db == nil` case failed to catch a typed nil.
func isNilChecker(db DBChecker) bool {
	if db == nil {
		return true
	}
	v := reflect.ValueOf(db)
	return v.Kind() == reflect.Ptr && v.IsNil()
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
	// resp.Status/resp.Database/statusCode are deliberately NOT given an
	// optimistic zero-value default here (F52 round 2): the switch below is
	// exhaustive over every (dbReported, dbConfigured, h.db) combination, and
	// "ok" is assigned ONLY on the branch that positively established
	// health (a genuine Ping, or the documented "nobody told us about a
	// database" compatibility case). A combination this handler cannot
	// interpret must never silently read as the zero value "ok"/200 — that
	// is the exact failure this round exists to close.
	var resp HealthResponse
	var statusCode int

	switch {
	case h.dbReported && !h.dbConfigured:
		// Told explicitly that database construction never produced a
		// usable pool (e.g. an unparseable DSN at boot).
		resp.Status = "degraded"
		resp.Database = "unreachable"
		statusCode = http.StatusServiceUnavailable

	case h.dbReported && h.dbConfigured && isNilChecker(h.db):
		// Inconsistent wiring: told us a database WAS configured, but no
		// usable DBChecker is actually present — including the typed-nil
		// form (F52 round 3): isNilChecker, not a bare h.db == nil, is what
		// catches a (*persistence.PostgresDB)(nil) here. Nothing enforces
		// that dbConfigured and h.db agree — a future call site could
		// decouple "we intend to have a database" from "we actually got a
		// working pointer" — so this combination must fail closed rather
		// than fall through to the Ping case below (which a bare h.db != nil
		// would wrongly enter for a typed nil) and then to an unguarded
		// default: that is the 200-while-everything-is-broken outcome F52
		// exists to prevent, just moved from Ping's nil receiver into the
		// wiring layer instead of being eliminated.
		zap.L().Error("health: WithDatabaseConfigured(true) called but DBChecker is nil; reporting degraded")
		resp.Status = "degraded"
		resp.Database = "unreachable"
		statusCode = http.StatusServiceUnavailable

	case !isNilChecker(h.db):
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		if err := h.db.Ping(ctx); err != nil {
			resp.Status = "degraded"
			resp.Database = "disconnected"
			statusCode = http.StatusServiceUnavailable
		} else {
			resp.Status = "ok"
			resp.Database = "connected"
			statusCode = http.StatusOK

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

	default:
		// Nobody told us about a database at all: WithDatabaseConfigured was
		// never called and isNilChecker(h.db) is true (ordinarily a
		// genuinely nil interface; main.go never exercises the typed-nil
		// form without also calling the setter, but isNilChecker catches
		// that combination here too rather than silently misreporting it).
		// This is "no database configured", not "configured and
		// unreachable" — the pre-F52 compatibility case existing
		// deployments and monitors depend on.
		resp.Status = "ok"
		resp.Database = "not configured"
		statusCode = http.StatusOK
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
