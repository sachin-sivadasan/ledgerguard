package queue

import (
	"testing"

	"github.com/stretchr/testify/require"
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
		require.NotContains(t, b, id, "worker id %q collides across instances", id)
	}
}

func TestWorkerIDCarriesPoolNameAndOrdinal(t *testing.T) {
	ids := workerIDsFor("regular", 2)
	require.Len(t, ids, 2)
	require.Contains(t, ids[0], "regular-worker-0")
	require.Contains(t, ids[1], "regular-worker-1")
}
