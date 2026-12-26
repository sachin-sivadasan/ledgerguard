package main

import (
	"fmt"
	"strings"
)

type Role string

const (
	RoleAPI       Role = "api"
	RoleWorker    Role = "worker"
	RoleScheduler Role = "scheduler"
	RoleAll       Role = "all"
)

// allRoles returns every role this process understands.
//
// It is the single enumeration of the roles: parseRole matches against it, and
// the tests iterate it. Before this existed, parseRole had its own switch and
// each test had its own literal []Role{...}, so adding a fifth role meant
// remembering three places — and a test iterating a stale literal passes while
// checking nothing about the new role. A role declared in the const block above
// and missing here is caught by TestAllRolesCoversEveryDeclaredRole, which
// discovers the declarations from the source rather than trusting this slice.
func allRoles() []Role {
	return []Role{RoleAPI, RoleWorker, RoleScheduler, RoleAll}
}

// parseRole parses a role string and returns a Role and an error.
// Empty string returns RoleAll (default).
// An unrecognised non-empty string returns an error.
func parseRole(s string) (Role, error) {
	s = strings.TrimSpace(strings.ToLower(s))

	// Empty defaults to "all"
	if s == "" {
		return RoleAll, nil
	}

	known := allRoles()
	for _, r := range known {
		if string(r) == s {
			return r, nil
		}
	}

	names := make([]string, 0, len(known))
	for _, r := range known {
		names = append(names, string(r))
	}
	return "", fmt.Errorf("unrecognised role: %q (expected: %s)", s, strings.Join(names, ", "))
}

// ServesHTTP reports whether this role should start the HTTP server.
func (r Role) ServesHTTP() bool {
	switch r {
	case RoleAPI, RoleAll:
		return true
	case RoleWorker, RoleScheduler:
		return false
	default:
		return false
	}
}

// ServesOnlyHealth reports whether this role serves only the /health endpoint
// (no authenticated routes).
//
// Over the roles allRoles() lists, this is true wherever ServesHTTP is false —
// not because the two are complementary by construction (they are not: an
// unparsed Role answers false to both, like every other predicate here), but
// because EVERY role needs a listener and these are the only two that provide
// one. parseRole is what keeps an unparsed Role out of run(): it refuses an
// unrecognised value rather than defaulting, so the process does not boot with
// a Role that answers false to everything. The invariant is asserted over
// allRoles() by TestEveryRoleHasAListener, which is where to add a sixth role.
// It is load-bearing rather than tidy:
// deploy/cohost/docker-compose.cohost.yml:146 probes
// `wget http://localhost:8080/health` and every service is
// `restart: unless-stopped`, so a role with no listener at all is permanently
// unhealthy and restarts forever.
//
// RoleWorker returned false here until this task, alongside ServesHTTP() ==
// false — i.e. the worker role was wired to serve nothing, which is that
// restart loop. Fixed by answering true for both non-api roles.
func (r Role) ServesOnlyHealth() bool {
	switch r {
	case RoleWorker, RoleScheduler:
		return true
	case RoleAPI, RoleAll:
		return false
	default:
		return false
	}
}

// RunsWorkers reports whether this role should start the queue worker pools and recovery service.
func (r Role) RunsWorkers() bool {
	switch r {
	case RoleWorker, RoleAll:
		return true
	case RoleAPI, RoleScheduler:
		return false
	default:
		return false
	}
}

// RunsSchedulers reports whether this role should start background schedulers
// (sync, notifications, etc.).
func (r Role) RunsSchedulers() bool {
	switch r {
	case RoleScheduler, RoleAll:
		return true
	case RoleAPI, RoleWorker:
		return false
	default:
		return false
	}
}

// requireBootableRoleConfig refuses to boot a process role that is
// configured in a way that makes it silently fail to do its one job, or
// crash-loop with no diagnostic. Three independent cases, over the two
// operator-set queue flags QUEUE_OWNS_SYNC and QUEUE_RUNS_WORKERS:
//
//   - ROLE=scheduler without QUEUE_OWNS_SYNC=true: a dedicated scheduler
//     process is configured in a way that makes its nightly catch-up sync
//     silently never run.
//
//     cfg.Queue.OwnsSync and cfg.Queue.RunsWorkers (main.go's construction
//     gate for queueSyncService / queueSyncHandler / dailyCatchupScheduler)
//     are independently operator-set env vars with nothing deriving them
//     from ROLE. So ROLE=scheduler without QUEUE_OWNS_SYNC=true boots
//     healthy, passes its health probe, and acquires the scheduler lease —
//     but dailyCatchupScheduler is never constructed, so the nightly
//     catch-up silently never fires.
//
//   - ROLE=api without QUEUE_OWNS_SYNC=true (I4, 2026-12-26): an api
//     instance's RunsWorkers is never true (queue_flags_test.go pins
//     OwnsSync=true/RunsWorkers=false for the api role's QUEUE_OWNS_SYNC-only
//     configs), so OwnsSync=false here also makes RunsWorkers=false, and
//     main.go's queue-wiring gate `!cfg.Queue.OwnsSync &&
//     !cfg.Queue.RunsWorkers` falls through to the legacy SyncScheduler.
//     SyncScheduler.Start always errors (ADR-073 — SyncService has no lock
//     manager), run() returns that error, the process exits non-zero, and
//     restart: unless-stopped crash-loops it forever with nothing in the log
//     naming the missing variable.
//
//   - ROLE=worker with neither QUEUE_OWNS_SYNC=true nor
//     QUEUE_RUNS_WORKERS=true (I-last, 2026-12-26): main.go's queue
//     construction gate (main.go:1134) is `cfg.Queue.OwnsSync ||
//     cfg.Queue.RunsWorkers` — an OR, because a worker legitimately runs
//     with OwnsSync=false and RunsWorkers=true (it drains the queue but does
//     not enqueue the nightly catch-up itself). So the condition that makes
//     a worker useless is NOT "OwnsSync false" the way it is for scheduler
//     and api above — it is both flags false at once. With both false, the
//     entire gate is skipped: no worker pools, no recovery service, nothing
//     constructed. Unlike the api case, there is no legacy fallback to
//     crash on — the process just serves /health forever, passes its
//     health probe, and drains nothing, with nothing in the log naming
//     either missing variable. Production's compose sets
//     QUEUE_RUNS_WORKERS: "true" on the worker service, so this is not hit
//     today, but nothing before this refused the misconfiguration.
//
// All three are exactly the silent/undiagnosed-failure shape this whole
// programme (multi-instance phase 2) exists to remove, so all three are
// refused at boot instead, before any of the construction that would
// otherwise paper over, silently no-op, or crash on the misconfiguration.
//
// All three predicates deliberately check the role by exact value — `role ==
// RoleScheduler`, `role == RoleAPI`, `role == RoleWorker` — NOT a predicate
// like `role.RunsSchedulers()`, `role.ServesHTTP()`, or `role.RunsWorkers()`.
// This is NOT an oversight and must not be "corrected" to use any of them:
//   - RoleAll answers true to RunsSchedulers(), RunsWorkers(), AND
//     ServesHTTP() — there is no predicate here RoleAll does not satisfy.
//   - The live single-server Hetzner deploy sets no ROLE at all, so it
//     parses to RoleAll (parseRole's documented default) with no
//     QUEUE_OWNS_SYNC or QUEUE_RUNS_WORKERS set either.
//   - config.go defaults cfg.Queue.OwnsSync and cfg.Queue.RunsWorkers to
//     false.
//
// Keying any of the three checks on a predicate RoleAll also satisfies would
// therefore refuse a RoleAll process over a variable it does not need.
//
// Corrected 2026-12-26. Two claims that stood here until now were false, and
// both were mine:
//
//   - "RoleAll with the queue off is the legitimate legacy in-process sync
//     path … a fallback neither a dedicated scheduler nor a dedicated api
//     process has." There is no fallback. RoleAll with the queue off takes
//     the SAME `!OwnsSync && !RunsWorkers` branch in main.go, constructs the
//     legacy SyncScheduler, and SyncScheduler.Start unconditionally returns
//     an error (sync_scheduler.go:57-59, ADR-073) — so that process does not
//     boot either. The path was deliberately closed, not preserved.
//
//   - "today's production configuration" meaning RoleAll with OwnsSync=false.
//     The CURRENTLY RUNNING co-host stack is main's compose, which sets no
//     ROLE at all and sets QUEUE_ENABLED with a default of true
//     (`${QUEUE_ENABLED:-true}`; deploy/.env.example sets it explicitly).
//     QUEUE_ENABLED sets BOTH OwnsSync and RunsWorkers, so the box today runs
//     RoleAll with OwnsSync=TRUE and never reaches any of this.
//
//     Sharpened 2026-12-26 after a reviewer read "production" as THIS
//     branch's compose and concluded the opposite: after the cutover, none of
//     this concerns RoleAll either, because HEAD's compose sets ROLE
//     explicitly on all three services (:199, :315, :384) and no co-host
//     process parses to RoleAll any more. Both readings are true of different
//     moments; the word "production" was doing the damage.
//
// The exclusion of RoleAll is still right, for a reason neither claim gave:
// a RoleAll process misconfigured this way already fails loudly, at
// SyncScheduler.Start, with a message naming the variable an operator of a
// single-server deploy actually sets (QUEUE_ENABLED). Refusing it a second
// time here, under a different variable name (QUEUE_OWNS_SYNC), would send
// that operator after the wrong setting. RoleScheduler and RoleAPI get this
// guard because their failures are NOT loud: the scheduler's is silent
// (boots healthy, never runs the nightly) and the api's is a crash loop with
// nothing naming the cause.
//
// See TestRequireBootableRoleConfig's "all/ownsSync=false/runsWorkers=false"
// case: it pins that RoleAll is not refused HERE. It does not pin a bootable
// configuration, and it is not a production config.
//
// Named requireBootableRoleConfig, not requireSchedulerOwnsSync (its name
// through I4): the function now covers three roles and two independent
// flags, and "SchedulerOwnsSync" named only the first case it ever had.
func requireBootableRoleConfig(role Role, ownsSync, runsWorkers bool) error {
	if role == RoleScheduler && !ownsSync {
		return fmt.Errorf("ROLE=scheduler requires QUEUE_OWNS_SYNC=true: without it, " +
			"the dailyCatchupScheduler is never constructed, so this process boots " +
			"healthy, passes its health probe, and acquires the scheduler lease, but " +
			"the nightly catch-up sync silently never runs; set QUEUE_OWNS_SYNC=true")
	}
	if role == RoleAPI && !ownsSync {
		return fmt.Errorf("ROLE=api requires QUEUE_OWNS_SYNC=true: without it, this " +
			"process falls through to the legacy SyncScheduler, whose Start() always " +
			"errors (ADR-073 — SyncService has no lock manager); run() returns that " +
			"error, the process exits non-zero, and it crash-loops forever under " +
			"restart: unless-stopped with no diagnostic naming the missing variable; " +
			"set QUEUE_OWNS_SYNC=true")
	}
	if role == RoleWorker && !ownsSync && !runsWorkers {
		return fmt.Errorf("ROLE=worker requires QUEUE_OWNS_SYNC=true or " +
			"QUEUE_RUNS_WORKERS=true: without either, main.go's queue construction " +
			"gate is skipped entirely, so this process boots healthy, passes its " +
			"health probe, and drains nothing — no worker pools, no recovery service; " +
			"set QUEUE_RUNS_WORKERS=true (or QUEUE_OWNS_SYNC=true if this instance " +
			"should also own the nightly catch-up sync)")
	}
	return nil
}
