package queue

import (
	"strings"
	"testing"
)

// workerIDsFor is defined in worker.go and used by Start — tests call the
// production function directly rather than re-deriving the format, so a
// mutation of the real format string is caught here.

func TestWorkerIDsAreUniquePerInstance(t *testing.T) {
	original := instanceID
	defer func() { instanceID = original }()

	instanceID = func() string { return "host-a" }
	a := workerIDsFor("regular", 3)

	instanceID = func() string { return "host-b" }
	b := workerIDsFor("regular", 3)

	for _, id := range a {
		for _, other := range b {
			if id == other {
				t.Fatalf("worker id %q collides across instances", id)
			}
		}
	}
}

func TestWorkerIDCarriesPoolNameAndOrdinal(t *testing.T) {
	ids := workerIDsFor("regular", 2)
	if len(ids) != 2 {
		t.Fatalf("got %d worker ids, want 2", len(ids))
	}
	if !strings.Contains(ids[0], "regular-worker-0") {
		t.Errorf("worker id %q does not contain %q", ids[0], "regular-worker-0")
	}
	if !strings.Contains(ids[1], "regular-worker-1") {
		t.Errorf("worker id %q does not contain %q", ids[1], "regular-worker-1")
	}
}
