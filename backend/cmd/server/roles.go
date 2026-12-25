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

// parseRole parses a role string and returns a Role and an error.
// Empty string returns RoleAll (default).
// An unrecognised non-empty string returns an error.
func parseRole(s string) (Role, error) {
	s = strings.TrimSpace(strings.ToLower(s))

	// Empty defaults to "all"
	if s == "" {
		return RoleAll, nil
	}

	switch s {
	case "api":
		return RoleAPI, nil
	case "worker":
		return RoleWorker, nil
	case "scheduler":
		return RoleScheduler, nil
	case "all":
		return RoleAll, nil
	default:
		return "", fmt.Errorf("unrecognised role: %q (expected: api, worker, scheduler, all)", s)
	}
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
func (r Role) ServesOnlyHealth() bool {
	switch r {
	case RoleScheduler:
		return true
	case RoleAPI, RoleWorker, RoleAll:
		return false
	default:
		return false
	}
}

// RunsWorkers reports whether this role should start the queue worker pools.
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

// RunsRecovery reports whether this role should start the queue recovery service.
func (r Role) RunsRecovery() bool {
	switch r {
	case RoleWorker, RoleAll:
		return true
	case RoleAPI, RoleScheduler:
		return false
	default:
		return false
	}
}
