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
