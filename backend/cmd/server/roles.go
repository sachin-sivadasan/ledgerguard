package main

import (
	"fmt"
	"strings"
)

type Role string

const (
	RoleAPI       Role = "api"
	RoleWorker    Role = "worker"
	RoleScheduler Role = "scheduler"
	RoleAll       Role = "all"
)

// allRoles returns every role this process understands.
//
// It is the single enumeration of the roles: parseRole matches against it, and
// the tests iterate it. Before this existed, parseRole had its own switch and
// each test had its own literal []Role{...}, so adding a fifth role meant
// remembering three places — and a test iterating a stale literal passes while
// checking nothing about the new role. A role declared in the const block above
// and missing here is caught by TestAllRolesCoversEveryDeclaredRole, which
// discovers the declarations from the source rather than trusting this slice.
func allRoles() []Role {
	return []Role{RoleAPI, RoleWorker, RoleScheduler, RoleAll}
}

// parseRole parses a role string and returns a Role and an error.
// Empty string returns RoleAll (default).
// An unrecognised non-empty string returns an error.
func parseRole(s string) (Role, error) {
	s = strings.TrimSpace(strings.ToLower(s))

	// Empty defaults to "all"
	if s == "" {
		return RoleAll, nil
	}

	known := allRoles()
	for _, r := range known {
		if string(r) == s {
			return r, nil
		}
	}

	names := make([]string, 0, len(known))
	for _, r := range known {
		names = append(names, string(r))
	}
	return "", fmt.Errorf("unrecognised role: %q (expected: %s)", s, strings.Join(names, ", "))
}

// ServesHTTP reports whether this role should start the HTTP server.
func (r Role) ServesHTTP() bool {
	switch r {
	case RoleAPI, RoleAll:
		return true
	case RoleWorker, RoleScheduler:
		return false
	default:
		return false
	}
}

// ServesOnlyHealth reports whether this role serves only the /health endpoint
// (no authenticated routes).
//
// Over the roles allRoles() lists, this is true wherever ServesHTTP is false —
// not because the two are complementary by construction (they are not: an
// unparsed Role answers false to both, like every other predicate here), but
// because EVERY role needs a listener and these are the only two that provide
// one. parseRole is what keeps an unparsed Role out of run(): it refuses an
// unrecognised value rather than defaulting, so the process does not boot with
// a Role that answers false to everything. The invariant is asserted over
// allRoles() by TestEveryRoleHasAListener, which is where to add a sixth role.
// It is load-bearing rather than tidy:
// deploy/cohost/docker-compose.cohost.yml:146 probes
// `wget http://localhost:8080/health` and every service is
// `restart: unless-stopped`, so a role with no listener at all is permanently
// unhealthy and restarts forever.
//
// RoleWorker returned false here until this task, alongside ServesHTTP() ==
// false — i.e. the worker role was wired to serve nothing, which is that
// restart loop. Fixed by answering true for both non-api roles.
func (r Role) ServesOnlyHealth() bool {
	switch r {
	case RoleWorker, RoleScheduler:
		return true
	case RoleAPI, RoleAll:
		return false
	default:
		return false
	}
}

// RunsWorkers reports whether this role should start the queue worker pools and recovery service.
func (r Role) RunsWorkers() bool {
	switch r {
	case RoleWorker, RoleAll:
		return true
	case RoleAPI, RoleScheduler:
		return false
	default:
		return false
	}
}

// RunsSchedulers reports whether this role should start background schedulers
// (sync, notifications, etc.).
func (r Role) RunsSchedulers() bool {
	switch r {
	case RoleScheduler, RoleAll:
		return true
	case RoleAPI, RoleWorker:
		return false
	default:
		return false
	}
}

// requireSchedulerOwnsSync refuses to boot a dedicated scheduler process that
// is configured in a way that makes its nightly catch-up sync silently never
// run.
//
// cfg.Queue.OwnsSync and cfg.Queue.RunsWorkers (main.go's construction gate
// for queueSyncService / queueSyncHandler / dailyCatchupScheduler) are
// independently operator-set env vars with nothing deriving them from ROLE.
// So ROLE=scheduler without QUEUE_OWNS_SYNC=true boots healthy, passes its
// health probe, and acquires the scheduler lease — but dailyCatchupScheduler
// is never constructed, so the nightly catch-up silently never fires. That is
// exactly the silent-failure shape this whole programme (multi-instance
// phase 2) exists to remove, so it is refused at boot instead.
//
// The predicate deliberately checks `role == RoleScheduler`, NOT
// `role.RunsSchedulers()`. This is NOT an oversight and must not be
// "corrected" to use the predicate:
//   - RoleAll also answers true to RunsSchedulers().
//   - The live single-server Hetzner deploy sets no ROLE at all, so it
//     parses to RoleAll (parseRole's documented default).
//   - config.go defaults cfg.Queue.OwnsSync to false.
//
// Keying this check on RunsSchedulers() would therefore make today's
// production configuration refuse to boot. RoleAll with the queue off is the
// legitimate legacy in-process sync path (SyncScheduler, gated elsewhere on
// !OwnsSync && !RunsWorkers) — it has a fallback a dedicated scheduler
// process does not, which is exactly why only RoleScheduler is refused here.
func requireSchedulerOwnsSync(role Role, ownsSync bool) error {
	if role == RoleScheduler && !ownsSync {
		return fmt.Errorf("ROLE=scheduler requires QUEUE_OWNS_SYNC=true: without it, " +
			"the dailyCatchupScheduler is never constructed, so this process boots " +
			"healthy, passes its health probe, and acquires the scheduler lease, but " +
			"the nightly catch-up sync silently never runs; set QUEUE_OWNS_SYNC=true")
	}
	return nil
}
