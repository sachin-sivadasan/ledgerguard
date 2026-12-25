package config

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// composeFilePath is four levels up from this package
// (backend/internal/infrastructure/config/) to the repo root, then into
// deploy/cohost/. Three levels up resolves to backend/ — the file lives one
// level above that.
const composeFilePath = "../../../../deploy/cohost/docker-compose.cohost.yml"

// composeService is intentionally narrow: only the fields these guards
// check. yaml.v3 ignores keys we don't declare, so new compose fields never
// break parsing.
type composeService struct {
	Command         interface{} `yaml:"command"`
	StopGracePeriod string      `yaml:"stop_grace_period"`
}

type composeFile struct {
	Services map[string]composeService `yaml:"services"`
}

// loadComposeServices parses the cohost compose file and returns every
// service it declares. A guard that lists service names by hand stops
// catching new services the moment one is added — this discovers them
// instead.
func loadComposeServices(t *testing.T) map[string]composeService {
	t.Helper()

	data, err := os.ReadFile(composeFilePath)
	if err != nil {
		t.Fatalf("failed to read compose file at %q: %v", composeFilePath, err)
	}

	var cf composeFile
	if err := yaml.Unmarshal(data, &cf); err != nil {
		t.Fatalf("failed to parse compose file at %q: %v", composeFilePath, err)
	}

	if len(cf.Services) == 0 {
		t.Fatalf("no services found in compose file at %q — guard would silently pass vacuously", composeFilePath)
	}

	return cf.Services
}

// TestEveryComposeServiceDeclaresAStopGracePeriod guards against Docker's
// default shutdown grace period (10s, then SIGKILL): without an explicit
// stop_grace_period a slow shutdown sequence — worker pools draining, the
// audit flush — gets killed mid-flight.
func TestEveryComposeServiceDeclaresAStopGracePeriod(t *testing.T) {
	services := loadComposeServices(t)

	for name, svc := range services {
		if svc.StopGracePeriod == "" {
			t.Errorf("service %q has no stop_grace_period; Docker will SIGKILL at 10s", name)
		}
	}
}

// TestRedisPersistsWithAOF guards against an in-memory-only Redis: without
// AOF persistence, queued/in-flight sync-job state is lost on any container
// restart.
func TestRedisPersistsWithAOF(t *testing.T) {
	services := loadComposeServices(t)

	redis, ok := services["redis"]
	if !ok {
		t.Fatal("compose file has no \"redis\" service")
	}

	cmd, ok := redis.Command.(string)
	if !ok {
		t.Fatalf("redis service command is not a plain string: %#v", redis.Command)
	}

	if !strings.Contains(cmd, "--appendonly yes") {
		t.Errorf("redis command %q does not enable AOF persistence (--appendonly yes)", cmd)
	}
}
