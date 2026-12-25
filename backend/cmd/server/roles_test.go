package main

import (
	"testing"
)

// TestParseRole tests the parseRole function.
func TestParseRole_EmptyDefaultsToAll(t *testing.T) {
	r, err := parseRole("")
	if err != nil {
		t.Fatalf("parseRole(\"\") returned error: %v", err)
	}
	if r != RoleAll {
		t.Errorf("parseRole(\"\") = %q, want %q", r, RoleAll)
	}
}

func TestParseRole_UnrecognisedReturnsError(t *testing.T) {
	_, err := parseRole("nonsense")
	if err == nil {
		t.Error("parseRole(\"nonsense\") returned nil error, want an error")
	}
}

func TestParseRole_CaseInsensitive(t *testing.T) {
	for _, variant := range []string{"api", "API", "Api", " api "} {
		r, err := parseRole(variant)
		if err != nil {
			t.Errorf("parseRole(%q) returned error: %v", variant, err)
		}
		if r != RoleAPI {
			t.Errorf("parseRole(%q) = %q, want %q", variant, r, RoleAPI)
		}
	}
}

// TestRolePredicates tests all four predicates across all four roles.
// This is the comprehensive table test covering 4 roles × 4 predicates = 16 cases.
func TestRolePredicates(t *testing.T) {
	tests := []struct {
		role             Role
		servesHTTP       bool
		servesOnlyHealth bool
		runsWorkers      bool
		runsSchedulers   bool
	}{
		// RoleAPI: serves HTTP (authenticated routes), runs nothing else
		{
			role:             RoleAPI,
			servesHTTP:       true,
			servesOnlyHealth: false,
			runsWorkers:      false,
			runsSchedulers:   false,
		},
		// RoleWorker: runs workers and recovery, serves /health only.
		// servesOnlyHealth is TRUE: a worker instance still needs a listener,
		// because the compose health check probes /health on every service
		// under restart: unless-stopped.
		{
			role:             RoleWorker,
			servesHTTP:       false,
			servesOnlyHealth: true,
			runsWorkers:      true,
			runsSchedulers:   false,
		},
		// RoleScheduler: serves only health, runs schedulers
		{
			role:             RoleScheduler,
			servesHTTP:       false,
			servesOnlyHealth: true,
			runsWorkers:      false,
			runsSchedulers:   true,
		},
		// RoleAll: serves HTTP, runs workers, schedulers, and recovery
		{
			role:             RoleAll,
			servesHTTP:       true,
			servesOnlyHealth: false,
			runsWorkers:      true,
			runsSchedulers:   true,
		},
	}

	for _, tt := range tests {
		t.Run(string(tt.role), func(t *testing.T) {
			if got := tt.role.ServesHTTP(); got != tt.servesHTTP {
				t.Errorf("%s.ServesHTTP() = %v, want %v", tt.role, got, tt.servesHTTP)
			}
			if got := tt.role.ServesOnlyHealth(); got != tt.servesOnlyHealth {
				t.Errorf("%s.ServesOnlyHealth() = %v, want %v", tt.role, got, tt.servesOnlyHealth)
			}
			if got := tt.role.RunsWorkers(); got != tt.runsWorkers {
				t.Errorf("%s.RunsWorkers() = %v, want %v", tt.role, got, tt.runsWorkers)
			}
			if got := tt.role.RunsSchedulers(); got != tt.runsSchedulers {
				t.Errorf("%s.RunsSchedulers() = %v, want %v", tt.role, got, tt.runsSchedulers)
			}
		})
	}
}

// TestUnrecognisedRolePredicates tests that unrecognised roles (empty string as Role) have all false predicates
func TestUnrecognisedRolePredicates(t *testing.T) {
	unrecognised := Role("")
	if unrecognised.ServesHTTP() {
		t.Error("unrecognised role.ServesHTTP() = true, want false")
	}
	if unrecognised.ServesOnlyHealth() {
		t.Error("unrecognised role.ServesOnlyHealth() = true, want false")
	}
	if unrecognised.RunsWorkers() {
		t.Error("unrecognised role.RunsWorkers() = true, want false")
	}
	if unrecognised.RunsSchedulers() {
		t.Error("unrecognised role.RunsSchedulers() = true, want false")
	}
}

// TestRoleAllStartsEverySubsystemAnyOtherRoleStarts is the "nothing changed"
// test for the single-process deployment.
//
// ROLE defaults to "all" (config.go) and the live Hetzner box sets no ROLE at
// all, so every gate added in run() is evaluated against RoleAll in
// production TODAY. A role split that quietly stops a subsystem starting on
// the only deployment that exists is worse than no split, and it would show up
// as a feature silently not working — no nightly catch-up, no daily summary —
// rather than as a failure.
//
// Asserted as a relation, not as a copy of the table above: RoleAll must
// answer true to every subsystem predicate that ANY other role answers true
// to. A fifth role, or a fifth predicate, is covered without editing this.
func TestRoleAllStartsEverySubsystemAnyOtherRoleStarts(t *testing.T) {
	// Only the predicates that START something. ServesOnlyHealth is a
	// narrowing of the HTTP surface, not a subsystem, and is asserted
	// separately below.
	subsystemPredicates := map[string]func(Role) bool{
		"ServesHTTP":     Role.ServesHTTP,
		"RunsWorkers":    Role.RunsWorkers,
		"RunsSchedulers": Role.RunsSchedulers,
	}

	for name, pred := range subsystemPredicates {
		for _, other := range []Role{RoleAPI, RoleWorker, RoleScheduler} {
			if pred(other) && !pred(RoleAll) {
				t.Errorf("%s() is true for %s but false for %s; the single-process "+
					"deployment (ROLE unset => all) would stop running it",
					name, other, RoleAll)
			}
		}
	}

	// And the complement: "all" serves the full API, not the health-only mux.
	if RoleAll.ServesOnlyHealth() {
		t.Error("RoleAll.ServesOnlyHealth() = true; the default deployment would " +
			"serve /health and nothing else")
	}
}

// TestEveryRoleHasAListener: a role that serves neither the full API nor
// /health has no HTTP listener at all, and compose probes
// `wget http://localhost:8080/health` on every service under
// restart: unless-stopped — so such a role restarts forever while looking
// like a crash. RoleWorker WAS exactly that until this task.
func TestEveryRoleHasAListener(t *testing.T) {
	for _, r := range []Role{RoleAPI, RoleWorker, RoleScheduler, RoleAll} {
		if !r.ServesHTTP() && !r.ServesOnlyHealth() {
			t.Errorf("role %q serves neither the API nor /health: it has no listener, "+
				"so its container health check fails forever", r)
		}
	}
}
