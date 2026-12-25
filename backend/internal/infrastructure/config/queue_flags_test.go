package config

import "testing"

// QUEUE_ENABLED is the existing operator-facing switch; it must keep setting
// both OwnsSync and RunsWorkers, so no deployment changes behaviour from this
// task alone (there is a live .env on Hetzner that sets only this var).
func TestQueueEnabledSetsBothMeanings(t *testing.T) {
	t.Setenv("QUEUE_ENABLED", "true")

	cfg := &Config{}
	applyEnvOverrides(cfg)

	if !cfg.Queue.OwnsSync || !cfg.Queue.RunsWorkers {
		t.Fatalf("OwnsSync=%v RunsWorkers=%v, want both true", cfg.Queue.OwnsSync, cfg.Queue.RunsWorkers)
	}
}

// The api role needs OwnsSync=true (refuse legacy routes) with
// RunsWorkers=false (no worker pools). One boolean cannot say that; the two
// new fields must be independently settable via their own env vars.
func TestOwnsSyncAndRunsWorkersAreIndependentlySettable(t *testing.T) {
	t.Setenv("QUEUE_OWNS_SYNC", "true")
	t.Setenv("QUEUE_RUNS_WORKERS", "false")

	cfg := &Config{}
	applyEnvOverrides(cfg)

	if !cfg.Queue.OwnsSync || cfg.Queue.RunsWorkers {
		t.Fatalf("OwnsSync=%v RunsWorkers=%v, want true/false", cfg.Queue.OwnsSync, cfg.Queue.RunsWorkers)
	}
}

// The inverse pairing of the above. Both fields default to false, so a test
// that only ever asks for RunsWorkers=false cannot tell "QUEUE_RUNS_WORKERS
// was read and set it false" apart from "QUEUE_RUNS_WORKERS was never read
// at all, and the zero value did the work" — the expected answer and the
// broken answer are the same value either way. This case sets
// RunsWorkers=true against OwnsSync=false, so a missing or deleted
// QUEUE_RUNS_WORKERS env block cannot hide behind the default.
func TestRunsWorkersAndOwnsSyncAreIndependentlySettable_InversePairing(t *testing.T) {
	t.Setenv("QUEUE_OWNS_SYNC", "false")
	t.Setenv("QUEUE_RUNS_WORKERS", "true")

	cfg := &Config{}
	applyEnvOverrides(cfg)

	if cfg.Queue.OwnsSync || !cfg.Queue.RunsWorkers {
		t.Fatalf("OwnsSync=%v RunsWorkers=%v, want false/true", cfg.Queue.OwnsSync, cfg.Queue.RunsWorkers)
	}
}
