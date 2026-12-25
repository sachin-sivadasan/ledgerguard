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
