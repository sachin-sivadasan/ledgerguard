package logging

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// A panic inside a detached goroutine is not covered by HTTP recovery middleware:
// it unwinds past the goroutine and takes the whole process down. These tests pin
// that Recover (a) stops the panic, and (b) leaves a searchable, correlated record
// — a crash whose only trace is a raw stderr stack is the worst of both worlds.
func TestRecover_StopsPanicAndLogsCorrelatedEntry(t *testing.T) {
	var b strings.Builder
	lg := newLogger(bufSyncer{b: &b}, "info", "test").With(zap.String("request_id", "req-7"))
	ctx := ContextWithLogger(context.Background(), lg)

	func() { // stands in for the goroutine body
		defer Recover(ctx, "sync-worker")
		panic("kaboom")
	}() // must return normally — if Recover is broken this test panics and fails

	var entry map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(b.String())), &entry); err != nil {
		t.Fatalf("expected one JSON log entry, got %q (err %v)", b.String(), err)
	}
	if entry["log.level"] != "error" {
		t.Errorf("a recovered panic must log at error, got %v", entry["log.level"])
	}
	if entry["request_id"] != "req-7" {
		t.Errorf("recovered panic lost correlation: request_id=%v, want req-7", entry["request_id"])
	}
	if entry["goroutine"] != "sync-worker" {
		t.Errorf("goroutine name missing: got %v", entry["goroutine"])
	}
	if p, _ := entry["panic"].(string); !strings.Contains(p, "kaboom") {
		t.Errorf("panic value not recorded: got %v", entry["panic"])
	}
	if s, _ := entry["stack"].(string); !strings.Contains(s, "TestRecover_StopsPanic") {
		t.Errorf("stack trace missing or useless: got %v", entry["stack"])
	}
}

// The overwhelmingly common case: no panic. Recover must be free of side effects.
func TestRecover_SilentWhenNoPanic(t *testing.T) {
	var b strings.Builder
	lg := newLogger(bufSyncer{b: &b}, "info", "test")
	ctx := ContextWithLogger(context.Background(), lg)

	func() { defer Recover(ctx, "quiet") }()

	if got := strings.TrimSpace(b.String()); got != "" {
		t.Errorf("Recover logged on a clean return: %q", got)
	}
}

// Without a ctx logger it must still not crash, and must still record the panic.
func TestRecover_FallsBackToGlobalLogger(t *testing.T) {
	var b strings.Builder
	undo := zap.ReplaceGlobals(newLogger(bufSyncer{b: &b}, "info", "test"))
	defer undo()

	func() {
		defer Recover(context.Background(), "no-ctx-logger")
		panic("orphan")
	}()

	if !strings.Contains(b.String(), "orphan") {
		t.Errorf("panic not recorded via global logger: %q", b.String())
	}
}

var _ = zapcore.InfoLevel

// The per-iteration pattern used by every ticker loop and queue consumer in this
// codebase: recovery must wrap the WORK, not the loop. A recover placed at the top
// of the goroutine returns when it fires, silently ending the schedule for the
// process's lifetime — a stall that is harder to notice than a crash.
func TestRecover_PerIterationKeepsLoopAlive(t *testing.T) {
	var b strings.Builder
	ctx := ContextWithLogger(context.Background(), newLogger(bufSyncer{b: &b}, "info", "test"))

	runs := 0
	tick := func() {
		defer Recover(ctx, "test-tick")
		runs++
		if runs == 2 {
			panic("bad item on the second tick")
		}
	}
	for i := 0; i < 4; i++ {
		tick()
	}

	if runs != 4 {
		t.Errorf("loop stopped after the panic: ran %d of 4 iterations", runs)
	}
	if n := strings.Count(b.String(), "panic recovered in goroutine"); n != 1 {
		t.Errorf("expected exactly 1 recovered-panic line, got %d", n)
	}
}
