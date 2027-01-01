// Guards for docker-compose.logs.yml — the local rehearsal of the logging
// store planned in docs/LOGS_MCP_SETUP.md. See deploy_guard_test.go's file
// comment: these guards read the compose file from disk with os.ReadFile,
// which `go test` run with no flags can serve as a cached PASS from before
// an edit — always `-count=1` when iterating on docker-compose.logs.yml.
package config

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

// logsComposeFilePath is the root docker-compose.logs.yml — four levels up
// from this package, same shape as localComposeFilePath in
// deploy_guard_test.go.
const logsComposeFilePath = "../../../../docker-compose.logs.yml"

// logsComposePort is the long-form port mapping
// (`host_ip:published:target/protocol` as a short string, OR the long map
// form). This file uses the short string form ("127.0.0.1:9200:9200"), so
// that is the only shape this guard needs to parse.
type logsComposeService struct {
	Ports   []string            `yaml:"ports"`
	Logging *logsComposeLogging `yaml:"logging"`
}

// logsComposeLogging is the map form of a service's `logging:` key — same
// shape as composeLogging in deploy_guard_test.go, kept as its own type in
// this file rather than shared, because logsComposeService is this file's
// own narrow parser (see its comment) and not deploy_guard_test.go's.
type logsComposeLogging struct {
	Driver  string            `yaml:"driver"`
	Options map[string]string `yaml:"options"`
}

type logsComposeFile struct {
	Services map[string]logsComposeService `yaml:"services"`
}

// loadLogsComposeServices parses docker-compose.logs.yml and returns every
// service it declares. Discovering services by name, rather than hardcoding
// "elasticsearch", means a future service added to this file with its own
// `ports:` block is covered by the same guard without an edit here.
func loadLogsComposeServices(t *testing.T) map[string]logsComposeService {
	t.Helper()

	data, err := os.ReadFile(logsComposeFilePath)
	if err != nil {
		t.Fatalf("failed to read compose file at %q: %v", logsComposeFilePath, err)
	}

	var cf logsComposeFile
	if err := yaml.Unmarshal(data, &cf); err != nil {
		t.Fatalf("failed to parse compose file at %q: %v", logsComposeFilePath, err)
	}

	if len(cf.Services) == 0 {
		t.Fatalf("no services found in compose file at %q — guard would silently pass vacuously", logsComposeFilePath)
	}

	return cf.Services
}

// TestLogsComposePublishedPortsBindLoopbackOnly guards the one rule
// docs/LOGS_MCP_SETUP.md repeats for both the Hetzner box and this laptop
// rehearsal: a published port on the logging store must bind
// 127.0.0.1, never 0.0.0.0 (and never a bare container port, which Docker
// defaults to 0.0.0.0). An Elasticsearch with xpack.security on is still a
// bad afternoon on a café wifi network if the port is reachable from
// anywhere but the box itself.
//
// Discovers its subject (every service that declares a `ports:` block)
// rather than hardcoding "elasticsearch", and fails loudly if that
// discovery finds nothing — a guard that silently passes because no
// service happened to publish a port is not a guard.
func TestLogsComposePublishedPortsBindLoopbackOnly(t *testing.T) {
	services := loadLogsComposeServices(t)

	type publishedPort struct {
		service string
		spec    string
	}
	var found []publishedPort

	for name, svc := range services {
		for _, p := range svc.Ports {
			found = append(found, publishedPort{service: name, spec: p})
		}
	}

	if len(found) == 0 {
		t.Fatalf("no service in %q declares a `ports:` block — guard would silently pass vacuously; "+
			"if the logging store no longer publishes a host port at all, delete this guard instead "+
			"of leaving it green for the wrong reason", logsComposeFilePath)
	}

	for _, pp := range found {
		hostIP, ok := loopbackHostIP(pp.spec)
		if !ok {
			t.Errorf("service %q publishes port %q with no host_ip, which Docker defaults to "+
				"0.0.0.0 — every published port on the logging store must bind 127.0.0.1 explicitly",
				pp.service, pp.spec)
			continue
		}
		if hostIP != "127.0.0.1" {
			t.Errorf("service %q publishes port %q bound to %q, not 127.0.0.1 — the logging "+
				"store must never be reachable from outside the host", pp.service, pp.spec, hostIP)
		}
	}
}

// loopbackHostIP parses the short port-mapping syntax
// ("host_ip:published:target" or "published:target" or "published") and
// returns the host_ip segment, if present. A two-or-one-part spec has no
// host_ip segment at all (ok=false) — that is itself the finding the test
// above reports, not something this helper should paper over by guessing.
func loopbackHostIP(spec string) (string, bool) {
	parts := splitPortSpec(spec)
	if len(parts) < 3 {
		return "", false
	}
	return parts[0], true
}

// splitPortSpec splits a port spec on ":". Splitting from the right is not
// needed here because none of this file's port specs contain IPv6 host
// addresses (which would need bracket-aware splitting) — a plain split is
// sufficient and avoids pulling in net/netip for a format this file never uses.
func splitPortSpec(spec string) []string {
	var parts []string
	cur := ""
	for _, r := range spec {
		if r == ':' {
			parts = append(parts, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	parts = append(parts, cur)
	return parts
}

// TestEveryLogsComposeServiceBoundsItsLogs guards the same gap as
// TestEveryComposeServiceBoundsItsLogs in deploy_guard_test.go (Task 2,
// F45), applied to this file: Docker's default json-file driver has no
// size cap, and Elasticsearch in particular is exactly the kind of service
// that can write a lot very fast (bulk indexing errors, GC logging) if
// something upstream misbehaves. This file is a local-only rehearsal, not
// the shared Hetzner box, but it is still meant to mirror
// docs/LOGS_MCP_SETUP.md's eventual production config, and an unbounded
// log here would go uncaught until it was copied onto the shared box.
func TestEveryLogsComposeServiceBoundsItsLogs(t *testing.T) {
	services := loadLogsComposeServices(t)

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
}

// TestLogsComposeServicesAreProfileGated guards the "opt-in" invariant the
// file comment in docker-compose.logs.yml asserts: every service in this
// file must declare `profiles: [logs]` (or at least a non-empty profiles
// list), so that including this file alongside docker-compose.yml never
// starts anything unless `--profile logs` is also passed.
func TestLogsComposeServicesAreProfileGated(t *testing.T) {
	data, err := os.ReadFile(logsComposeFilePath)
	if err != nil {
		t.Fatalf("failed to read compose file at %q: %v", logsComposeFilePath, err)
	}

	var raw struct {
		Services map[string]struct {
			Profiles []string `yaml:"profiles"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatalf("failed to parse compose file at %q: %v", logsComposeFilePath, err)
	}

	if len(raw.Services) == 0 {
		t.Fatalf("no services found in compose file at %q — guard would silently pass vacuously", logsComposeFilePath)
	}

	for name, svc := range raw.Services {
		if len(svc.Profiles) == 0 {
			t.Errorf("service %q declares no `profiles:` — it would start on any `docker compose "+
				"-f docker-compose.yml -f %s up` with no --profile flag, defeating the file's "+
				"opt-in design", name, logsComposeFilePath)
		}
	}
}
