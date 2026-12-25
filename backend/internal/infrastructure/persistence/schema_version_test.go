package persistence

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// highestMigrationNumber discovers the real migration head by reading the
// migrations directory, rather than trusting a hardcoded number here. A
// migration added without bumping ExpectedSchemaVersion in the same commit
// must fail TestExpectedSchemaVersionMatchesTheMigrationsOnDisk below.
func highestMigrationNumber(t *testing.T, dir string) int64 {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read migrations dir %s: %v", dir, err)
	}

	numRe := regexp.MustCompile(`^(\d+)_`)
	var head int64 = -1
	for _, e := range entries {
		m := numRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			t.Fatalf("parse migration number from %s: %v", e.Name(), err)
		}
		if n > head {
			head = n
		}
	}
	if head < 0 {
		t.Fatalf("found no numbered migration files in %s", dir)
	}
	return head
}

func TestExpectedSchemaVersionMatchesTheMigrationsOnDisk(t *testing.T) {
	head := highestMigrationNumber(t, filepath.Join("..", "..", "..", "migrations"))
	if head != ExpectedSchemaVersion {
		t.Fatalf("migrations dir head = %d, ExpectedSchemaVersion = %d; add a migration and bump ExpectedSchemaVersion in the same commit",
			head, ExpectedSchemaVersion)
	}
}

func TestSchemaBehindBinaryIsAnError(t *testing.T) {
	err := verifyVersion(ExpectedSchemaVersion-1, false)
	if err == nil {
		t.Fatal("expected an error for a schema version behind the binary, got nil")
	}
	var behind *SchemaBehindError
	if !errors.As(err, &behind) {
		t.Fatalf("expected *SchemaBehindError, got %T: %v", err, err)
	}
	if behind.Expected != ExpectedSchemaVersion || behind.Actual != ExpectedSchemaVersion-1 {
		t.Fatalf("got Expected=%d Actual=%d, want Expected=%d Actual=%d",
			behind.Expected, behind.Actual, ExpectedSchemaVersion, ExpectedSchemaVersion-1)
	}
}

// TestSchemaAheadOfBinaryIsAccepted pins `>=`, not `==`. A rolling deploy
// necessarily runs old binaries against a newer schema for the duration of
// the rollout — equality would make every old replica refuse to serve the
// instant a new migration lands.
func TestSchemaAheadOfBinaryIsAccepted(t *testing.T) {
	if err := verifyVersion(ExpectedSchemaVersion+1, false); err != nil {
		t.Fatalf("expected no error for a schema ahead of the binary, got: %v", err)
	}
}

func TestSchemaAtExactlyExpectedIsAccepted(t *testing.T) {
	if err := verifyVersion(ExpectedSchemaVersion, false); err != nil {
		t.Fatalf("expected no error for a schema exactly at the expected version, got: %v", err)
	}
}

func TestDirtySchemaDoesNotReportBehindEvenIfOld(t *testing.T) {
	// Dirty is handled upstream (health.go, migrate.go callers) as its own
	// failure mode; verifyVersion must not pile a second error on top.
	if err := verifyVersion(ExpectedSchemaVersion-1, true); err != nil {
		t.Fatalf("expected verifyVersion to defer to the dirty check, got: %v", err)
	}
}
