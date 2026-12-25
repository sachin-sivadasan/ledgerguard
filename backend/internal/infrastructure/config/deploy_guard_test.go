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
	Volumes         []string    `yaml:"volumes"`
	// Build is non-nil exactly for services built from this app's own
	// source (a `build:` block), as opposed to postgres/redis, which pull a
	// published `image:` instead. TestEveryAppServiceWaitsForMigrate uses
	// this to DISCOVER which services are "app services" that must wait on
	// the migrate job, rather than listing them by name — the whole point
	// being that a new role service (api/worker/scheduler) added later,
	// which is also built from this same context, is covered automatically.
	Build interface{} `yaml:"build"`
	// DependsOn covers only the long form (`depends_on: { svc: { condition:
	// ... } }`), which is what this compose file uses throughout. The short
	// list form (`depends_on: [svc]`) would fail to unmarshal into this map
	// and fail the parse loudly rather than silently reporting "no
	// dependency" — the guard this struct serves needs the condition, which
	// only the long form carries.
	DependsOn map[string]composeDependsOnEntry `yaml:"depends_on"`
}

// composeDependsOnEntry is the long-form depends_on value: a condition such
// as service_healthy or service_completed_successfully.
type composeDependsOnEntry struct {
	Condition string `yaml:"condition"`
}

type composeFile struct {
	Services map[string]composeService `yaml:"services"`
	// Volumes is the top-level `volumes:` block. A service can name a
	// volume that is not declared there, which fails the deploy — the
	// mount and the declaration are two separate facts and this guard
	// needs both.
	Volumes map[string]interface{} `yaml:"volumes"`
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
//
// `--appendonly yes` alone does NOT give that, which is why this checks the
// volume too. With the flag and no mount, Redis writes its AOF into the
// container's writable layer, and `up -d --build` replaces the container
// and the file with it — queued jobs vanish exactly as they did before the
// flag, with this guard green. The declaration is checked separately from
// the mount because a service can name a volume the top-level `volumes:`
// block does not declare, which fails the deploy outright.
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

	// The AOF has to land on a named volume, or it lives in the container's
	// writable layer and dies with the container.
	const want = "lg_redisdata:/data"
	mounted := false
	for _, v := range redis.Volumes {
		if strings.TrimSpace(v) == want {
			mounted = true
			break
		}
	}
	if !mounted {
		t.Errorf("redis service does not mount %q (volumes: %v); AOF then writes to the "+
			"container's writable layer and is destroyed by the next `up -d --build`", want, redis.Volumes)
	}

	volumes := loadComposeVolumes(t)
	if _, declared := volumes["lg_redisdata"]; !declared {
		t.Errorf("the top-level volumes: block does not declare \"lg_redisdata\" (declares %v); "+
			"a service mounting an undeclared volume fails the deploy", keysOf(volumes))
	}
}

// TestEveryAppServiceWaitsForMigrate guards the multi-instance migration
// job: migrations run exactly once, in a dedicated "migrate" service, and
// every OTHER service built from this app's own source waits for it to
// exit 0 (condition: service_completed_successfully) before starting.
// Without this, N role instances (api/worker/scheduler) each race
// migrator.Up() at boot — safe (golang-migrate serialises them behind a
// Postgres advisory lock) but silent and slow, and nothing stops one of
// them from serving traffic before the schema it needs exists.
//
// "Every other service built from this app's own source" is discovered via
// composeService.Build (a `build:` block), NOT a hardcoded service list —
// postgres and redis are excluded because they pull a published `image:`,
// not because they are named "postgres"/"redis". A role service added
// later (Task 7's api/worker/scheduler split) is built from the same
// context and is picked up by this guard automatically, the same way a
// hardcoded ["api"] list would NOT be.
func TestEveryAppServiceWaitsForMigrate(t *testing.T) {
	services := loadComposeServices(t)

	if _, ok := services["migrate"]; !ok {
		t.Fatal(`compose file has no "migrate" service — migrations have no dedicated one-shot job`)
	}

	const wantCondition = "service_completed_successfully"

	for name, svc := range services {
		if name == "migrate" {
			// The subject of this guard, not one of the services it checks.
			continue
		}
		if svc.Build == nil {
			// Not built from this app's source (postgres, redis, or any
			// future service pulling a published image) — migrations are
			// not this service's concern.
			continue
		}

		dep, ok := svc.DependsOn["migrate"]
		if !ok {
			t.Errorf("service %q is built from this app's source but has no depends_on \"migrate\" "+
				"entry; it can start before migrations have run", name)
			continue
		}
		if dep.Condition != wantCondition {
			t.Errorf("service %q depends_on \"migrate\" with condition %q, want %q",
				name, dep.Condition, wantCondition)
		}
	}
}

// loadComposeVolumes returns the compose file's top-level volumes block.
func loadComposeVolumes(t *testing.T) map[string]interface{} {
	t.Helper()

	data, err := os.ReadFile(composeFilePath)
	if err != nil {
		t.Fatalf("failed to read compose file at %q: %v", composeFilePath, err)
	}
	var cf composeFile
	if err := yaml.Unmarshal(data, &cf); err != nil {
		t.Fatalf("failed to parse compose file at %q: %v", composeFilePath, err)
	}
	return cf.Volumes
}

func keysOf(m map[string]interface{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
