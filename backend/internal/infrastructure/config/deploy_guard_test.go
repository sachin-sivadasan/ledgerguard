// Run with `go test -count=1 ./internal/infrastructure/config/...` (or
// `make test` / CI, which already pass -count=1 for this reason) when
// iterating on deploy/cohost/nginx-ledgerguard.conf,
// docker-compose.cohost.yml, or the root docker-compose.yml.
// loadNginxConf/loadComposeServices read those files with os.ReadFile,
// which Go's build/test system does not track as a dependency the way it
// tracks source files it compiled — so `go test` run bare can replay a
// cached PASS from before you edited the file. Confirmed 2026-12-26
// (Finding 3): break TestNginxConfHasResolverForDynamicProxyPass by
// hand-editing the nginx conf, run `go test ./...` with no flags, and it
// still prints `ok ... (cached)`; `-count=1` reruns it for real and
// reports the failure. The same trap applies to the root
// docker-compose.yml once the guards below were extended to cover it.
package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// composeFilePath is four levels up from this package
// (backend/internal/infrastructure/config/) to the repo root, then into
// deploy/cohost/. Three levels up resolves to backend/ — the file lives one
// level above that.
const composeFilePath = "../../../../deploy/cohost/docker-compose.cohost.yml"

// localComposeFilePath is the root docker-compose.yml — the laptop
// rehearsal of docker-compose.cohost.yml above. Same four-levels-up path
// shape, landing directly in the repo root instead of descending into
// deploy/cohost/.
const localComposeFilePath = "../../../../docker-compose.yml"

// localAppBackendBuildContext is appBackendBuildContext's local-file
// equivalent (see that constant below): the root compose file's `migrate`/
// `api` services build from `./backend`, not cohost's `../../backend`,
// because the root compose file lives in the repo root rather than
// deploy/cohost/.
const localAppBackendBuildContext = "./backend"

// composeService is intentionally narrow: only the fields these guards
// check. yaml.v3 ignores keys we don't declare, so new compose fields never
// break parsing.
type composeService struct {
	Command         interface{} `yaml:"command"`
	StopGracePeriod string      `yaml:"stop_grace_period"`
	Volumes         []string    `yaml:"volumes"`
	// ContainerName, if set, pins a fixed container name — which blocks
	// `docker compose --scale <service>=N`, Compose refuses to start a
	// second container under a name every replica would collide on. A
	// multi-instance deployment needs every service scalable, so this must
	// stay empty everywhere.
	ContainerName string `yaml:"container_name"`
	// Environment covers the long form (`environment: { KEY: value }`),
	// which is what this compose file uses throughout. Values come through
	// as strings because every value in this file is a quoted string or a
	// `${VAR:-default}` expansion.
	Environment map[string]string `yaml:"environment"`
	// Build is non-nil for a service with a `build:` block (map form:
	// `build: {context: ..., dockerfile: ...}`, which is the only form this
	// compose file uses). On its own this is NOT "is an app service" — see
	// discoverAppServices, which cross-references Build.Context and Image
	// across every service rather than trusting one service's own Build key.
	Build *composeBuild `yaml:"build"`
	// Image is the service's `image:` tag. A service can have Build and
	// Image together (the tag the build produces) or Image alone (a
	// service that runs an image some OTHER service in the file builds,
	// e.g. a worker reusing api's built image instead of repeating an
	// identical build: block).
	Image string `yaml:"image"`
	// DependsOn covers only the long form (`depends_on: { svc: { condition:
	// ... } }`), which is what this compose file uses throughout. The short
	// list form (`depends_on: [svc]`) would fail to unmarshal into this map
	// and fail the parse loudly rather than silently reporting "no
	// dependency" — the guard this struct serves needs the condition, which
	// only the long form carries.
	DependsOn map[string]composeDependsOnEntry `yaml:"depends_on"`
	// Logging is nil for a service with no `logging:` block at all, which
	// leaves Docker's default json-file driver unbounded — the exact gap
	// TestEveryComposeServiceBoundsItsLogs exists to catch.
	Logging *composeLogging `yaml:"logging"`
}

// composeLogging is the map form of a service's `logging:` key. Only
// json-file's two rotation options are modeled — the only driver and
// options any of these compose files use.
type composeLogging struct {
	Driver  string            `yaml:"driver"`
	Options map[string]string `yaml:"options"`
}

// composeBuild is the map form of a service's `build:` key.
type composeBuild struct {
	Context string `yaml:"context"`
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

// loadComposeServices parses the compose file at path and returns every
// service it declares. A guard that lists service names by hand stops
// catching new services the moment one is added — this discovers them
// instead.
func loadComposeServices(t *testing.T, path string) map[string]composeService {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read compose file at %q: %v", path, err)
	}

	var cf composeFile
	if err := yaml.Unmarshal(data, &cf); err != nil {
		t.Fatalf("failed to parse compose file at %q: %v", path, err)
	}

	if len(cf.Services) == 0 {
		t.Fatalf("no services found in compose file at %q — guard would silently pass vacuously", path)
	}

	return cf.Services
}

// TestEveryComposeServiceDeclaresAStopGracePeriod guards against Docker's
// default shutdown grace period (10s, then SIGKILL): without an explicit
// stop_grace_period a slow shutdown sequence — worker pools draining, the
// audit flush — gets killed mid-flight.
func TestEveryComposeServiceDeclaresAStopGracePeriod(t *testing.T) {
	services := loadComposeServices(t, composeFilePath)

	for name, svc := range services {
		if svc.StopGracePeriod == "" {
			t.Errorf("service %q has no stop_grace_period; Docker will SIGKILL at 10s", name)
		}
	}
}

// TestEveryComposeServiceBoundsItsLogs guards against Docker's default
// json-file log driver, which has no size cap at all: a chatty container
// (or one wedged in a crash-restart loop writing the same error every
// second) can grow its log file without bound. On
// deploy/cohost/docker-compose.cohost.yml that disk is SHARED with another
// tenant's production (checkoutmate) — a LedgerGuard container filling it
// takes checkoutmate down too, not just LedgerGuard (F45).
//
// Modeled on TestEveryComposeServiceDeclaresAStopGracePeriod immediately
// above: enumerate every service the file declares (loadComposeServices
// already t.Fatalf's on an empty set) and require each one to bound its
// own logs, rather than trusting an operator-set Docker daemon default
// that this repo cannot see or verify (see both compose files' header
// comments on that point).
func TestEveryComposeServiceBoundsItsLogs(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
	}{
		{"cohost", composeFilePath},
		{"local", localComposeFilePath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services := loadComposeServices(t, tc.path)

			for name, svc := range services {
				if svc.Logging == nil {
					t.Errorf("service %q has no logging: block; Docker's default json-file driver "+
						"is unbounded and can fill the disk", name)
					continue
				}
				if svc.Logging.Driver != "json-file" {
					t.Errorf("service %q sets logging.driver=%q, not \"json-file\" — "+
						"max-size/max-file below are json-file-specific options", name, svc.Logging.Driver)
					continue
				}
				if svc.Logging.Options["max-size"] == "" {
					t.Errorf("service %q declares logging: but no options.max-size; "+
						"json-file rotates on size, so without it there is still no cap", name)
				}
				if svc.Logging.Options["max-file"] == "" {
					t.Errorf("service %q declares logging: but no options.max-file; "+
						"without it Docker keeps only the single current file (no history) rather "+
						"than rotating, which is a deliberate choice this repo has not made", name)
				}
			}
		})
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
	services := loadComposeServices(t, composeFilePath)

	redis, ok := services["ledgerguard-redis"]
	if !ok {
		t.Fatal("compose file has no \"ledgerguard-redis\" service")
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

	volumes := loadComposeVolumes(t, composeFilePath)
	if _, declared := volumes["lg_redisdata"]; !declared {
		t.Errorf("the top-level volumes: block does not declare \"lg_redisdata\" (declares %v); "+
			"a service mounting an undeclared volume fails the deploy", keysOf(volumes))
	}
}

// testErrorer is the subset of *testing.T that discoverAppServices /
// assertAppServicesWaitForMigrate need. *testing.T satisfies it directly,
// so production tests pass t unchanged. A fake implementation lets
// TestAppServiceDiscoveredByImageMustWaitForMigrate feed the SAME logic a
// synthetic compose fragment and capture its Errorf/Fatalf calls instead of
// failing the real test run — the whole point being a permanent regression
// test against the parsing+discovery helper, not a one-off mutation of the
// real compose file.
type testErrorer interface {
	Helper()
	Errorf(format string, args ...interface{})
	Fatalf(format string, args ...interface{})
}

// errorRecorder is a testErrorer that records instead of failing. Fatalf
// panics with itself as the payload so the caller can recover and still
// observe "this would have been fatal" rather than the panic unwinding the
// whole test.
type errorRecorder struct {
	errors []string
	fatal  string
}

func (r *errorRecorder) Helper() {}
func (r *errorRecorder) Errorf(format string, args ...interface{}) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}
func (r *errorRecorder) Fatalf(format string, args ...interface{}) {
	r.fatal = fmt.Sprintf(format, args...)
	panic(r)
}

// runAssertCapturingErrors runs assertAppServicesWaitForMigrate against a
// synthetic service set and returns what it would have reported, instead of
// failing the enclosing test.
func runAssertCapturingErrors(services map[string]composeService) (errs []string, fatal string) {
	rec := &errorRecorder{}
	defer func() {
		recover() //nolint:errcheck // deliberately swallowed: rec already has the Fatalf message.
		errs = rec.errors
		fatal = rec.fatal
	}()
	assertAppServicesWaitForMigrate(rec, services)
	return
}

// appBackendBuildContext is the build context every service that builds
// this app's binary uses in the real compose file. It is deliberately the
// one concrete string rather than "any build: block" — a service building
// something else entirely (there is none today, but nothing stops one)
// should not be swept into this requirement.
const appBackendBuildContext = "../../backend"

// TestAppServicesBuildingFromBackendDeclareAnImageTag guards the anchor
// discoverAppServices() depends on: it decides "runs this app's binary" by
// cross-referencing `image:` values, which only works if every service
// that builds from the backend context ALSO declares an explicit `image:`
// tag. Without an explicit tag, compose still runs the container fine (it
// falls back to a generated default name), but that generated name is
// nothing this guard can predict or match against — so a worker/scheduler
// added later that references the built image via `image:` alone (no
// build: of its own) would have no tag to match, discoverAppServices'
// cross-reference set would be empty, and TestEveryAppServiceWaitsForMigrate
// would silently stop checking that service. This test is what keeps that
// anchor from rotting away one dropped `image:` key at a time.
func TestAppServicesBuildingFromBackendDeclareAnImageTag(t *testing.T) {
	cases := []struct {
		name         string
		path         string
		buildContext string
	}{
		{"cohost", composeFilePath, appBackendBuildContext},
		// Local rehearsal file: same anchor property matters for the same
		// reason — discoverAppServices() must find worker/scheduler via
		// their image: tag, the same way it does in the cohost file.
		{"local", localComposeFilePath, localAppBackendBuildContext},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			services := loadComposeServices(t, tc.path)

			checked := 0
			for name, svc := range services {
				if svc.Build == nil || svc.Build.Context != tc.buildContext {
					continue
				}
				checked++
				if svc.Image == "" {
					t.Errorf("service %q builds from %q but declares no image: tag; "+
						"discoverAppServices() cross-references image: names to find services "+
						"that reuse a built image without their own build: block, and an "+
						"untagged build gives it nothing to match against", name, tc.buildContext)
				}
			}

			if checked == 0 {
				t.Fatalf("no service in the compose file builds from %q — guard would silently "+
					"pass vacuously", tc.buildContext)
			}
		})
	}
}

// discoverAppServices decides "is this an app service?" by resolved image,
// cross-referenced across every service in the file — NOT by whether a
// service's own entry happens to have a `build:` block. That property
// belongs to whichever single service owns the Dockerfile invocation, not
// to "runs this app's binary": a worker/scheduler added later in the
// standard compose shape reuses api's built image via `image:` and has no
// `build:` of its own, so a guard keyed on Build != nil goes quiet on
// exactly the services it exists to cover.
//
// The property implemented here: a service qualifies if EITHER (a) it has
// a `build:` block whose context is one that some service in this file
// builds from, or (b) its `image:` matches the image some such build
// produces. postgres/redis are excluded because nothing in the file builds
// from their image — not because of their names.
func discoverAppServices(services map[string]composeService) map[string]bool {
	appBuildContexts := map[string]bool{}
	for _, svc := range services {
		if svc.Build != nil && svc.Build.Context != "" {
			appBuildContexts[svc.Build.Context] = true
		}
	}

	appImages := map[string]bool{}
	for _, svc := range services {
		if svc.Build != nil && appBuildContexts[svc.Build.Context] && svc.Image != "" {
			appImages[svc.Image] = true
		}
	}

	appServices := map[string]bool{}
	for name, svc := range services {
		builtFromAppContext := svc.Build != nil && appBuildContexts[svc.Build.Context]
		runsAppImage := svc.Image != "" && appImages[svc.Image]
		if builtFromAppContext || runsAppImage {
			appServices[name] = true
		}
	}
	return appServices
}

// isMigratorCommand reports whether svc's command carries --migrate-only —
// the property that makes a service THE migrator, used to exempt it from
// having to wait on itself. This replaces a hardcoded `name == "migrate"`
// check: the consequence, intended, is that a seed/backfill one-shot job
// added later INHERITS the requirement to wait for migrate instead of
// silently getting the same free pass a name-based exemption would hand
// every future one-shot job.
func isMigratorCommand(cmd interface{}) bool {
	const flag = "--migrate-only"
	switch c := cmd.(type) {
	case string:
		return strings.Contains(c, flag)
	case []interface{}:
		for _, item := range c {
			if s, ok := item.(string); ok && strings.Contains(s, flag) {
				return true
			}
		}
	}
	return false
}

// TestEveryAppServiceWaitsForMigrate guards the multi-instance migration
// job: migrations run exactly once, in a dedicated one-shot job, and every
// OTHER service that runs this app's binary waits for it to exit 0
// (condition: service_completed_successfully) before starting. Without
// this, N role instances (api/worker/scheduler) each race migrator.Up() at
// boot — safe (golang-migrate serialises them behind a Postgres advisory
// lock) but silent and slow, and nothing stops one of them from serving
// traffic before the schema it needs exists.
//
// "Runs this app's binary" is discovered by discoverAppServices (resolved
// image, cross-referenced across all services), NOT a hardcoded service
// list and NOT solely "has its own build: block" — see that function's
// doc. A role service added later (Task 7's api/worker/scheduler split) is
// picked up automatically whether it has its own build: or reuses api's
// image, the same way a hardcoded ["api"] list would NOT be.
func TestEveryAppServiceWaitsForMigrate(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
	}{
		{"cohost", composeFilePath},
		// Local rehearsal file: the whole reason it exists is to exercise
		// the one-shot migrate job and the role split locally, so a role
		// service that can start before migrate finishes is exactly the
		// defect this file is meant to let the operator catch before it
		// ever reaches the real host.
		{"local", localComposeFilePath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services := loadComposeServices(t, tc.path)
			assertAppServicesWaitForMigrate(t, services)
		})
	}
}

// assertAppServicesWaitForMigrate is the guard's logic, factored out of
// TestEveryAppServiceWaitsForMigrate so TestAppServiceDiscoveredByImageMustWaitForMigrate
// can run the SAME logic against a synthetic compose fragment via a fake
// testErrorer, instead of duplicating the discovery/assertion code against
// a hand-rolled check.
func assertAppServicesWaitForMigrate(t testErrorer, services map[string]composeService) {
	t.Helper()

	appServices := discoverAppServices(services)
	if len(appServices) == 0 {
		t.Fatalf("no service in the compose file builds from (or runs the image of a build from) " +
			"this app's source — discoverAppServices found zero app services to check; a guard that " +
			"passes on an empty subject set is a vacuous pass, not a clean bill of health")
	}

	const wantCondition = "service_completed_successfully"

	for name := range appServices {
		svc := services[name]

		if isMigratorCommand(svc.Command) {
			// The migrator itself: exempted because it IS the migrate job
			// (its command carries --migrate-only), not because of its
			// name. It is the subject of this guard, not one of the
			// services checked against it.
			continue
		}

		dep, ok := svc.DependsOn["migrate"]
		if !ok {
			t.Errorf("service %q runs this app's binary but has no depends_on \"migrate\" "+
				"entry; it can start before migrations have run", name)
			continue
		}
		if dep.Condition != wantCondition {
			t.Errorf("service %q depends_on \"migrate\" with condition %q, want %q",
				name, dep.Condition, wantCondition)
		}
	}
}

// TestAppServiceDiscoveredByImageMustWaitForMigrate is the permanent
// regression test for the Important finding: a service with NO build:
// block of its own, whose image: is the one some other service in the file
// builds, must still be required to wait for migrate. It is exactly the
// shape a worker/scheduler role service takes in the standard compose
// pattern (reuse the built image via image:, no second identical build:),
// and exactly the shape the old `svc.Build == nil → skip` logic filed
// alongside postgres/redis and never checked.
func TestAppServiceDiscoveredByImageMustWaitForMigrate(t *testing.T) {
	const fragment = `
services:
  migrate:
    build:
      context: ../../backend
      dockerfile: Dockerfile
    command: ["--migrate-only"]
  api:
    build:
      context: ../../backend
      dockerfile: Dockerfile
    image: ledgerguard-api:latest
    depends_on:
      migrate:
        condition: service_completed_successfully
  worker:
    image: ledgerguard-api:latest
    command: ["--role=worker"]
`
	var cf composeFile
	if err := yaml.Unmarshal([]byte(fragment), &cf); err != nil {
		t.Fatalf("failed to parse synthetic compose fragment: %v", err)
	}

	errs, fatal := runAssertCapturingErrors(cf.Services)
	if fatal != "" {
		t.Fatalf("guard fataled instead of flagging the offending service by name: %s", fatal)
	}

	flagged := false
	for _, e := range errs {
		if strings.Contains(e, `"worker"`) {
			flagged = true
		}
	}
	if !flagged {
		t.Fatalf("guard did not flag %q (declares the image api's build produces, has no build: "+
			"block of its own, and has no depends_on migrate); errors seen: %v", "worker", errs)
	}
}

// TestNoComposeServiceDeclaresContainerName guards against a fixed
// container_name: it pins one container to that exact name, so a second
// replica under `docker compose --scale <service>=N` collides on the name
// and refuses to start.
//
// Scope (Finding 1, 2026-12-26): app services only, discovered via the
// existing discoverAppServices() — NOT every service in the file. The two
// infra singletons (ledgerguard-db/ledgerguard-redis) deliberately DO
// declare container_name now (scripts/backup/pg-backup.sh and
// restore-check.sh `docker exec`/`docker inspect` them by that literal
// name, and they never scale), so a blanket "no service may declare
// container_name" guard would fail permanently against the real compose
// file. ledgerguard-api/worker/scheduler (and migrate — see below) must
// still have none, because they must scale.
//
// migrate-scope decision: migrate IS included here, because
// discoverAppServices() already includes it (it builds from the backend
// context) and excluding it would need a second carve-out for no benefit
// — migrate has no container_name today and gains nothing from one (see
// the comment on the migrate service in the compose file), so leaving it
// in scope just means this guard also catches an accidental one on it.
func TestNoComposeServiceDeclaresContainerName(t *testing.T) {
	t.Run("cohost", func(t *testing.T) {
		services := loadComposeServices(t, composeFilePath)
		appServices := discoverAppServices(services)
		if len(appServices) == 0 {
			t.Fatal("no app service found in the compose file — guard would silently pass vacuously")
		}

		for name := range appServices {
			svc := services[name]
			if svc.ContainerName != "" {
				t.Errorf("service %q declares container_name: %q; this blocks `docker compose "+
					"--scale %s=N` — Compose refuses to start a second replica under a name "+
					"every instance would collide on", name, svc.ContainerName, name)
			}
		}
	})

	// Local rehearsal file: scope is EVERY service, not just the discovered
	// app services. Unlike cohost, the local file's postgres/redis have no
	// backup-script consumer that depends on a fixed literal name (those
	// scripts are production/Hetzner-specific — see the comment at the top
	// of docker-compose.yml), so there is no reason for them to carry
	// container_name here, and every reason for them not to: keeping
	// "nothing in this file has a fixed name" uniform is one less thing an
	// operator has to remember when deciding whether `--scale <x>=N` is
	// safe to try on a given service.
	t.Run("local", func(t *testing.T) {
		services := loadComposeServices(t, localComposeFilePath)

		for name, svc := range services {
			if svc.ContainerName != "" {
				t.Errorf("service %q declares container_name: %q; the local compose file keeps "+
					"no service pinned to a fixed name (not even postgres/redis — no backup "+
					"script here depends on one, unlike cohost's ledgerguard-db/ledgerguard-redis), "+
					"so this blocks `docker compose --scale %s=N` for no offsetting benefit",
					name, svc.ContainerName, name)
			}
		}
	})
}

// TestInfraSingletonsDeclareContainerName is the cheap complementary guard
// for Finding 1: it protects the restored container_name pins on
// ledgerguard-db/ledgerguard-redis with something stronger than the code
// comment next to them. Scope is "every service that is NOT an app
// service" (discoverAppServices()'s complement) — which also excludes
// migrate automatically, since migrate qualifies as an app service by
// build context. Without this, pg-backup.sh/restore-check.sh's dependency
// on the literal name "ledgerguard-db" is enforced by nothing but a
// comment, and a future "remove container_name for scaling" sweep could
// silently remove it again.
//
// Deliberately cohost-only — not extended to the local rehearsal file. The
// property this guards (pg-backup.sh/restore-check.sh resolving a
// container by the literal name "ledgerguard-db") is specific to those two
// production/Hetzner scripts, which are never pointed at the local
// compose file (default env file /opt/ledgerguard/.env, an off-box copy, a
// heartbeat URL — none of which make sense on a laptop). Running this
// guard against the local file would demand a container_name it has no
// consumer for, in direct tension with
// TestNoComposeServiceDeclaresContainerName's local/"every service" case
// above, which requires the opposite. Extending it would be mirroring
// cohost's file shape for its own sake, not for a reason that holds up
// locally.
func TestInfraSingletonsDeclareContainerName(t *testing.T) {
	services := loadComposeServices(t, composeFilePath)
	appServices := discoverAppServices(services)

	infra := map[string]composeService{}
	for name, svc := range services {
		if appServices[name] {
			continue
		}
		infra[name] = svc
	}
	if len(infra) == 0 {
		t.Fatal("no infra service found (every service discovered as an app service) — " +
			"guard would silently pass vacuously")
	}

	for name, svc := range infra {
		if svc.ContainerName == "" {
			t.Errorf("infra service %q has no container_name; scripts/backup/pg-backup.sh "+
				"and restore-check.sh resolve the postgres container by this literal name, "+
				"not by the compose-project-derived name that appears once container_name "+
				"is absent", name)
		}
	}
}

// roleServiceDiscriminator is the env var every role instance
// (api/worker/scheduler) must declare. It is no longer what discovers the
// role-service set — discoverRoleServices does that via
// discoverAppServices() minus the migrator (Finding 2) — but it is still
// the exact key TestEveryRoleServiceDeclaresRole checks for, and the key
// TestEveryRoleServiceSetsConnectionBudget/TestEveryRoleServiceOwnsSync
// read values out of once a service is in scope.
const roleServiceDiscriminator = "ROLE"

// discoverRoleServices finds every role-service candidate — every compose
// service that runs this app's binary (discoverAppServices()) and is not
// the migrator (isMigratorCommand) — and returns it keyed by name.
//
// Finding 2 (2026-12-26): this used to select by presence of a ROLE env
// key, which meant a service templated without ROLE was silently OUT of
// scope for TestEveryRoleServiceSetsConnectionBudget and
// TestEveryRoleServiceOwnsSync, at the exact moment main.go's own default
// for an unset ROLE is "all" — the most privileged role. The guard most
// likely to catch that misconfiguration was the one it made invisible to.
// Scope is now a property a role service cannot omit (it runs this app's
// binary and isn't the one-shot migrate job), not a property someone has
// to remember to write. TestEveryRoleServiceDeclaresRole below is what
// makes "no ROLE" fail loudly, by name, instead of silently narrowing
// this function's result.
func discoverRoleServices(services map[string]composeService) map[string]composeService {
	appServices := discoverAppServices(services)
	out := map[string]composeService{}
	for name := range appServices {
		svc := services[name]
		if isMigratorCommand(svc.Command) {
			continue
		}
		out[name] = svc
	}
	return out
}

// TestEveryRoleServiceDeclaresRole guards the scope discoverRoleServices
// now uses (Finding 2): every service that runs this app's binary and is
// not the migrator MUST declare ROLE explicitly. A service in that set
// with no ROLE key is a real misconfiguration — main.go defaults an unset
// ROLE to "all", the most privileged role — and must fail BY NAME here
// rather than being quietly excluded from
// TestEveryRoleServiceSetsConnectionBudget / TestEveryRoleServiceOwnsSync.
func TestEveryRoleServiceDeclaresRole(t *testing.T) {
	// Extended to the local rehearsal file for the same reason it exists on
	// cohost: that file's whole point is exercising the role split, and a
	// role service silently defaulting to RoleAll (the most privileged
	// role) would make the rehearsal pass without ever testing the thing
	// it is for.
	for _, tc := range []struct {
		name string
		path string
	}{
		{"cohost", composeFilePath},
		{"local", localComposeFilePath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services := loadComposeServices(t, tc.path)
			candidates := discoverRoleServices(services)
			if len(candidates) == 0 {
				t.Fatal("no role-service candidate found (every app service is the migrator?) — " +
					"guard would silently pass vacuously")
			}

			for name, svc := range candidates {
				if svc.Environment == nil {
					t.Errorf("service %q runs this app's binary but has no environment block at all, "+
						"so no ROLE; an unset ROLE defaults to \"all\", the most privileged role", name)
					continue
				}
				if _, ok := svc.Environment[roleServiceDiscriminator]; !ok {
					t.Errorf("service %q runs this app's binary but declares no ROLE env var; an unset "+
						"ROLE defaults to \"all\", the most privileged role, and this service would "+
						"otherwise be silently excluded from TestEveryRoleServiceSetsConnectionBudget "+
						"and TestEveryRoleServiceOwnsSync", name)
				}
			}
		})
	}
}

// TestEveryRoleServiceSetsConnectionBudget guards Task 7's connection-budget
// requirement: every role service must set DB_MAX_CONNS/DB_MIN_CONNS
// explicitly, so a deploy that adds a replica or a new role is forced to
// re-examine the compose file's connection-budget arithmetic rather than
// silently inheriting postgres.go's package defaults (25/5), which were
// sized for a single ROLE=all instance and would blow past
// max_connections once N role services each open their own pool.
func TestEveryRoleServiceSetsConnectionBudget(t *testing.T) {
	// Extended to the local file. This only checks that the values are
	// SET, not what they are — the actual numbers are file-specific
	// arithmetic (see each compose file's own connection-budget comment,
	// derived against that file's own planned replica count), and this
	// guard deliberately does not assert any particular number so the two
	// files can state different arithmetic without one of them failing
	// the other's guard.
	for _, tc := range []struct {
		name string
		path string
	}{
		{"cohost", composeFilePath},
		{"local", localComposeFilePath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services := loadComposeServices(t, tc.path)
			roleServices := discoverRoleServices(services)
			if len(roleServices) == 0 {
				t.Fatal("no compose service sets ROLE in its environment — guard would silently " +
					"pass vacuously")
			}

			for name, svc := range roleServices {
				if svc.Environment["DB_MAX_CONNS"] == "" {
					t.Errorf("role service %q has no DB_MAX_CONNS set; it would fall back to "+
						"postgres.go's package default (25), sized for one ROLE=all instance, not "+
						"for N role replicas sharing Postgres's max_connections", name)
				}
				if svc.Environment["DB_MIN_CONNS"] == "" {
					t.Errorf("role service %q has no DB_MIN_CONNS set; it would fall back to "+
						"postgres.go's package default (5)", name)
				}
			}
		})
	}
}

// TestEveryRoleServiceOwnsSync guards the hard requirement carried from
// Task 5b: QUEUE_OWNS_SYNC=true on every role service. main.go only
// constructs the queue wiring when (OwnsSync || RunsWorkers), so
// ROLE=scheduler without it never constructs the nightly catch-up
// scheduler and requireBootableRoleConfig (cmd/server/roles.go, formerly
// requireSchedulerOwnsSync) refuses to boot in that exact case — loudly
// for scheduler. For api, a missing flag is NOT loud: api
// needs OwnsSync=true to refuse the legacy sync routes, and nothing else
// enforces that one, so this guard covers all three role services rather
// than relying on scheduler's own boot-time refusal to catch the mistake
// everywhere.
func TestEveryRoleServiceOwnsSync(t *testing.T) {
	// Extended to the local file: QUEUE_OWNS_SYNC=true is a hard
	// requirement enforced by requireBootableRoleConfig
	// (backend/cmd/server/roles.go) regardless of which compose file
	// boots the process — ROLE=scheduler refuses to start without it
	// everywhere, not just on the real host — so the rehearsal must carry
	// the same value or it rehearses a configuration that cannot boot.
	for _, tc := range []struct {
		name string
		path string
	}{
		{"cohost", composeFilePath},
		{"local", localComposeFilePath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services := loadComposeServices(t, tc.path)
			roleServices := discoverRoleServices(services)
			if len(roleServices) == 0 {
				t.Fatal("no compose service sets ROLE in its environment — guard would silently " +
					"pass vacuously")
			}

			for name, svc := range roleServices {
				got := svc.Environment["QUEUE_OWNS_SYNC"]
				if got != "true" {
					t.Errorf("role service %q has QUEUE_OWNS_SYNC=%q, want \"true\"; main.go only "+
						"constructs the queue wiring when (OwnsSync || RunsWorkers), so a role "+
						"service missing this either never refuses the legacy sync routes (api) or "+
						"never runs the nightly catch-up scheduler (scheduler)", name, got)
				}
			}
		})
	}
}

// loadComposeVolumes returns the compose file's top-level volumes block.
func loadComposeVolumes(t *testing.T, path string) map[string]interface{} {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read compose file at %q: %v", path, err)
	}
	var cf composeFile
	if err := yaml.Unmarshal(data, &cf); err != nil {
		t.Fatalf("failed to parse compose file at %q: %v", path, err)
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

// nginxConfPath is four levels up from this package to the repo root, then
// into deploy/cohost/ — same shape as composeFilePath above.
const nginxConfPath = "../../../../deploy/cohost/nginx-ledgerguard.conf"

// proxyPassLineRE discovers every `proxy_pass ...;` directive in the nginx
// config, instead of checking one known line number. A guard pinned to
// ":31" stops meaning anything the moment a comment is added above it (as
// Task 12 itself did), and would also miss a second proxy_pass added later
// in some other location block.
var proxyPassLineRE = regexp.MustCompile(`proxy_pass\s+([^;]+);`)

// loadNginxConf reads the cohost nginx config and returns every
// proxy_pass directive's target found in it (trimmed, pre-semicolon).
// Fails loudly — not vacuously — if the file has no proxy_pass at all,
// since a config meant to proxy to the backend with none would be a
// silent pass for every guard built on top of this helper.
func loadNginxConf(t *testing.T) (raw string, proxyPassTargets []string) {
	t.Helper()

	data, err := os.ReadFile(nginxConfPath)
	if err != nil {
		t.Fatalf("failed to read nginx config at %q: %v", nginxConfPath, err)
	}
	raw = string(data)

	// Strip full-line `#` comments before scanning for proxy_pass: this
	// file documents the exact defect/fix in prose right above the
	// directive, and that prose contains the literal text "proxy_pass
	// http://ledgerguard-api:8080;" as an example — matching inside
	// comments would misreport the commentary itself as a bare-literal
	// directive.
	var codeOnly strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		codeOnly.WriteString(line)
		codeOnly.WriteByte('\n')
	}

	raw = codeOnly.String()

	matches := proxyPassLineRE.FindAllStringSubmatch(raw, -1)
	if len(matches) == 0 {
		t.Fatalf("no proxy_pass directive found in %q — guard would silently pass vacuously", nginxConfPath)
	}
	for _, m := range matches {
		proxyPassTargets = append(proxyPassTargets, strings.TrimSpace(m[1]))
	}
	return raw, proxyPassTargets
}

// TestNginxConfHasResolverForDynamicProxyPass guards against nginx's
// bare-literal proxy_pass trap: `proxy_pass http://ledgerguard-api:8080;`
// with no `resolver` directive is resolved ONCE at config load and cached
// for the life of the worker process. Docker's embedded DNS round-robins
// ledgerguard-api across however many replicas are scaled up, but a
// cached-forever resolution means nginx keeps sending every request to
// whichever single IP it resolved first — load balancing that looks
// configured and is not, and a dangling IP if that first container is the
// one a rolling deploy replaces.
//
// Every proxy_pass target is checked, not just one: a target built from a
// variable (e.g. `http://$lg_api:8080...`) is the only way nginx
// re-resolves per request, and that only happens with a `resolver`
// directive in scope. A bare host:port literal anywhere is the defect this
// guard exists to catch, named by the target itself in the failure.
//
// A variable target that drops `$request_uri` is the other defect this
// guard exists to catch (and the one most likely to be reintroduced — it
// is one `sed` away from the fixed form, keeps the `$`, parses fine, and
// still "has a resolver"). Per the ngx_http_proxy_module docs, nginx's
// automatic original-URI passthrough — the thing a bare literal
// `proxy_pass http://host:port;` gives you for free — does not apply once
// the proxy_pass target contains a variable, because the URI isn't known
// at config-parse time. Without `$request_uri` appended explicitly, every
// request is sent to the upstream's `/` regardless of what the client
// requested. The required form is therefore: a target with a variable (has
// `$`) MUST also carry `$request_uri` as its TRAILING element — i.e. the
// target string must end with the literal text `$request_uri`, with
// nothing appended after it. A substring check (`strings.Contains`) is not
// enough: it would accept `$request_uri/extra`, which still has the
// re-resolve behavior but appends `/extra` to every request path — a
// correctly-detected-resolver, correctly-present-substring config that is
// nonetheless broken. Requiring the trailing position permits any prefix
// before it (host, port, path segments the location itself adds) but
// forbids anything after, which is exactly the shape that reproduces the
// bare-literal form's passthrough byte-for-byte — see the file's own
// comment above `set $lg_api` for why `$uri` is not an acceptable
// substitute.
//
// That `$uri` rejection is a property of THIS config, not a general
// nginx-correctness rule: `$uri$is_args$args` is a legitimate, widely used
// nginx idiom in general, and the general-correctness objection to it
// (percent-decoding the path) is often an acceptable trade elsewhere. It
// is wrong HERE specifically because two routes this file proxies
// (`/api/v1/sync/enqueue/{appID}` and `/api/v1/apps/{appID}/metrics/trend?...`)
// need an unmodified, non-percent-decoded path with the query string
// intact — see the conf's own comment for the reasoning. Do not lift this
// test's rejection of `$uri$is_args$args` as a general nginx lint; it is
// scoped to this file's two routes, not a universal rule.
func TestNginxConfHasResolverForDynamicProxyPass(t *testing.T) {
	raw, targets := loadNginxConf(t)

	hasResolver := regexp.MustCompile(`(?m)^\s*resolver\s+\S+`).MatchString(raw)
	if !hasResolver {
		t.Errorf("nginx config %q has no `resolver` directive; a variable proxy_pass target "+
			"needs one to re-resolve per request — without it nginx falls back to resolving "+
			"at config load like a bare literal would", nginxConfPath)
	}

	for _, target := range targets {
		// A bare literal target has no nginx variable in it at all (no
		// `$`). nginx resolves that literal once, at config load, and
		// never again — resolver or no resolver, since resolver only
		// affects variable lookups.
		if !strings.Contains(target, "$") {
			t.Errorf("proxy_pass target %q in %q is a bare literal with no nginx variable; "+
				"nginx resolves it once at config load and caches that IP forever, so "+
				"Docker's DNS round-robin across scaled replicas is never seen", target, nginxConfPath)
			continue
		}

		// A variable target with no trailing `$request_uri` keeps the
		// re-resolve behavior but either drops the client's path entirely
		// (no `$request_uri` at all — upstream sees `/` for every request)
		// or appends extra text after it (`$request_uri/extra` — upstream
		// sees the right path plus junk). `strings.HasSuffix`, not
		// `strings.Contains`, is the check: $request_uri must be the last
		// thing in the target, with nothing after it.
		if !strings.HasSuffix(target, "$request_uri") {
			t.Errorf("proxy_pass target %q in %q routes through a variable but does not end "+
				"with `$request_uri`; nginx's automatic original-URI passthrough does not apply "+
				"once the target contains a variable, so the client's actual path and query "+
				"string must be reproduced by appending $request_uri as the target's trailing "+
				"element — either it is missing (every request would be sent to the upstream's "+
				"`/`) or something follows it (every request would have that extra text appended "+
				"to its path)",
				target, nginxConfPath)
		}
	}
}

// ledgerguardBeginMarkerRE and ledgerguardEndMarkerRE find the managed-block
// markers documented in nginx-ledgerguard.conf's own header comment and in
// README.md §4d: `# BEGIN ledgerguard` / `# END ledgerguard`. §4d's
// re-append procedure strips everything between them (`sed '/# BEGIN
// ledgerguard/,/# END ledgerguard/d'`) from checkoutmate's real nginx
// config before running the three collision greps, so that LedgerGuard's
// own previous append of this block is never mistaken for a genuine
// checkoutmate collision. That procedure is only sound if the markers
// are (a) present and (b) correctly paired — exactly one BEGIN, exactly
// one END, BEGIN before END — in the file that actually gets appended.
// An unpaired or missing marker makes the strip either a no-op (a real
// LedgerGuard block stays in and keeps tripping the greps, reproducing
// Finding 1) or silently deletes the wrong range (everything from an
// orphaned BEGIN to EOF, or everything up to an orphaned END).
var (
	ledgerguardBeginMarkerRE = regexp.MustCompile(`(?m)^# BEGIN ledgerguard\s*$`)
	ledgerguardEndMarkerRE   = regexp.MustCompile(`(?m)^# END ledgerguard\s*$`)
)

func TestNginxConfHasPairedLedgerguardMarkers(t *testing.T) {
	raw := loadRawNginxConfIncludingComments(t)

	begins := ledgerguardBeginMarkerRE.FindAllStringIndex(raw, -1)
	ends := ledgerguardEndMarkerRE.FindAllStringIndex(raw, -1)

	if len(begins) != 1 {
		t.Fatalf("expected exactly one `# BEGIN ledgerguard` marker in %q, found %d — "+
			"the re-append procedure in README.md §4d strips everything between BEGIN/END "+
			"and cannot do that safely with zero or more than one BEGIN", nginxConfPath, len(begins))
	}
	if len(ends) != 1 {
		t.Fatalf("expected exactly one `# END ledgerguard` marker in %q, found %d — "+
			"same reasoning as the BEGIN check above", nginxConfPath, len(ends))
	}
	if begins[0][0] >= ends[0][0] {
		t.Fatalf("`# BEGIN ledgerguard` must appear before `# END ledgerguard` in %q; "+
			"found BEGIN at byte offset %d and END at %d", nginxConfPath, begins[0][0], ends[0][0])
	}
}

// loadRawNginxConfIncludingComments reads nginx-ledgerguard.conf without
// stripping comments — unlike loadNginxConf, the marker guard above needs
// to see the `#`-prefixed marker lines themselves.
func loadRawNginxConfIncludingComments(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(nginxConfPath)
	if err != nil {
		t.Fatalf("failed to read nginx config at %q: %v", nginxConfPath, err)
	}
	return string(data)
}
