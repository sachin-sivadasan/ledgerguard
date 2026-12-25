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

// TestRolePredicates tests all five predicates across all four roles.
// This is the comprehensive table test covering 4 roles × 5 predicates = 20 cases.
func TestRolePredicates(t *testing.T) {
	tests := []struct {
		role           Role
		servesHTTP     bool
		servesOnlyHealth bool
		runsWorkers    bool
		runsSchedulers bool
		runsRecovery   bool
	}{
		// RoleAPI: serves HTTP (authenticated routes), runs nothing else
		{
			role:             RoleAPI,
			servesHTTP:       true,
			servesOnlyHealth: false,
			runsWorkers:      false,
			runsSchedulers:   false,
			runsRecovery:     false,
		},
		// RoleWorker: runs workers and recovery, no HTTP
		{
			role:             RoleWorker,
			servesHTTP:       false,
			servesOnlyHealth: false,
			runsWorkers:      true,
			runsSchedulers:   false,
			runsRecovery:     true,
		},
		// RoleScheduler: serves only health, runs schedulers
		{
			role:             RoleScheduler,
			servesHTTP:       false,
			servesOnlyHealth: true,
			runsWorkers:      false,
			runsSchedulers:   true,
			runsRecovery:     false,
		},
		// RoleAll: serves HTTP, runs workers, schedulers, and recovery
		{
			role:             RoleAll,
			servesHTTP:       true,
			servesOnlyHealth: false,
			runsWorkers:      true,
			runsSchedulers:   true,
			runsRecovery:     true,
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
			if got := tt.role.RunsRecovery(); got != tt.runsRecovery {
				t.Errorf("%s.RunsRecovery() = %v, want %v", tt.role, got, tt.runsRecovery)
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
	if unrecognised.RunsRecovery() {
		t.Error("unrecognised role.RunsRecovery() = true, want false")
	}
}
