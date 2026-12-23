#!/usr/bin/env bash
#
# Nightly Postgres backup for LedgerGuard, with off-box copy and a dead-man's
# switch. Implements docs/DISASTER_RECOVERY.md §5 (finding F9).
#
# Why this exists: the September 2026 data loss happened because the runbook
# specified a nightly pg_dump and nothing implemented it. The lesson is not
# "write a dump script" — it is that a backup nobody checks is not a backup.
# So this script refuses to report success unless the dump is readable AND it
# reached another machine, and only then pings the heartbeat URL. Silence from
# the heartbeat is what tells you backups have stopped.
#
# Usage:
#   pg-backup.sh            run a backup
#   pg-backup.sh --check    validate config, tools and paths; touch no database
#
# Config comes from the environment, or from --env-file / $BACKUP_ENV_FILE.

set -Eeuo pipefail

ENV_FILE="${BACKUP_ENV_FILE:-/opt/ledgerguard/.env}"
MODE="run"

while [[ $# -gt 0 ]]; do
	case "$1" in
	--check) MODE="check"; shift ;;
	--env-file) ENV_FILE="$2"; shift 2 ;;
	-h | --help) sed -n '2,20p' "$0"; exit 0 ;;
	*) echo "unknown argument: $1" >&2; exit 2 ;;
	esac
done

log() { printf '%s backup[%s] %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$$" "$*"; }

# A failure must be loud. The heartbeat's /fail endpoint (healthchecks.io,
# Better Stack and cronitor all support it) alerts immediately instead of
# waiting for the grace period to lapse. This lives in die() rather than in an
# ERR trap because most failures here are raised as `cmd || die "..."`, which
# does not trigger ERR — an earlier version pinged /fail for some failures and
# silently skipped it for others, including the off-box copy.
NOTIFIED=0
notify_fail() {
	[[ "$NOTIFIED" -eq 1 ]] && return 0
	NOTIFIED=1
	if [[ -n "${BACKUP_HEARTBEAT_URL:-}" ]] && command -v curl >/dev/null 2>&1; then
		curl -fsS -m 20 --retry 3 -o /dev/null "${BACKUP_HEARTBEAT_URL%/}/fail" ||
			log "could not reach the heartbeat /fail endpoint"
	fi
}
die() {
	log "FATAL: $*"
	notify_fail
	exit 1
}
trap 'die "unexpected failure at line $LINENO"' ERR

if [[ -f "$ENV_FILE" ]]; then
	set -a
	# shellcheck disable=SC1090
	. "$ENV_FILE"
	set +a
	log "loaded env from $ENV_FILE"
else
	log "no env file at $ENV_FILE; using the ambient environment"
fi

DB_CONTAINER="${BACKUP_DB_CONTAINER:-ledgerguard-db}"
DB_USER="${DB_USER:-ledgerguard}"
DB_NAME="${DB_NAME:-ledgerguard}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/lg}"
RETENTION_DAYS="${BACKUP_RETENTION_DAYS:-14}"
MIN_BYTES="${BACKUP_MIN_BYTES:-10240}"
REMOTE="${BACKUP_REMOTE:-}"
# An explicit, deliberate opt-out. Unset BACKUP_REMOTE is NOT an opt-out — see
# the preflight check.
ALLOW_LOCAL_ONLY="${BACKUP_ALLOW_LOCAL_ONLY:-}"
HEARTBEAT_URL="${BACKUP_HEARTBEAT_URL:-}"

# Log rows are not worth restoring and would dominate the dump size if the
# ADR-052 Postgres sink is ever enabled. Schema is kept, data is not.
EXCLUDE_ARGS=(--exclude-table-data=logs)

require_tool() {
	command -v "$1" >/dev/null 2>&1 || die "required command not found: $1"
}

preflight() {
	require_tool docker
	require_tool gzip
	require_tool find
	if [[ -n "$HEARTBEAT_URL" || -n "$REMOTE" ]]; then
		require_tool curl
	fi
	if [[ -n "$REMOTE" ]]; then
		require_tool rclone
	elif [[ -n "$ALLOW_LOCAL_ONLY" ]]; then
		log "WARNING: BACKUP_ALLOW_LOCAL_ONLY is set — this backup stays on this box."
		log "WARNING: If the box is lost, so is the backup. This is the September failure."
	else
		# Refuse, rather than warn and continue.
		#
		# This script will not report success unless the archive reached
		# BACKUP_REMOTE, because a local-only backup is what lost the data in
		# September. But that gate lived INSIDE `if [[ -n "$REMOTE" ]]`, so an
		# unset remote skipped the copy, skipped the gate, and still reached the
		# success heartbeat — the exact state the gate exists to refuse, and the
		# shipped default, since BACKUP_REMOTE is empty in .env.example (F89).
		die "BACKUP_REMOTE is unset — refusing to run. A backup that never leaves the box is not a backup; it is the September failure with extra steps. Set BACKUP_REMOTE, or set BACKUP_ALLOW_LOCAL_ONLY=1 if you really mean local-only."
	fi
	if [[ -z "$HEARTBEAT_URL" ]]; then
		log "WARNING: BACKUP_HEARTBEAT_URL is unset — nothing will notice when backups stop."
	fi

	mkdir -p "$BACKUP_DIR"
	[[ -w "$BACKUP_DIR" ]] || die "backup dir is not writable: $BACKUP_DIR"

	[[ "$RETENTION_DAYS" =~ ^[0-9]+$ ]] || die "BACKUP_RETENTION_DAYS must be a number"
	[[ "$MIN_BYTES" =~ ^[0-9]+$ ]] || die "BACKUP_MIN_BYTES must be a number"
}

preflight

if [[ "$MODE" == "check" ]]; then
	log "config OK — container=$DB_CONTAINER db=$DB_NAME dir=$BACKUP_DIR retention=${RETENTION_DAYS}d"
	log "remote=${REMOTE:-<unset>} heartbeat=$([[ -n "$HEARTBEAT_URL" ]] && echo set || echo "<unset>")"
	log "--check does not contact the database. Run without --check for a real backup."
	exit 0
fi

docker inspect -f '{{.State.Running}}' "$DB_CONTAINER" >/dev/null 2>&1 ||
	die "container $DB_CONTAINER is not running"

STAMP="$(date -u +%F)"
TARGET="$BACKUP_DIR/lg-$STAMP.sql.gz"
PARTIAL="$TARGET.part"
ERR_FILE="$(mktemp "${TMPDIR:-/tmp}/lg-pgdump-err.XXXXXX")"

# Clean up on every exit path, successful or not. An earlier version removed the
# partial file at each failure site and missed one, leaving a half-written
# archive next to the real ones where the next run's glob would find it.
# shellcheck disable=SC2064
trap "rm -f '$PARTIAL' '$ERR_FILE'" EXIT

log "dumping $DB_NAME from $DB_CONTAINER"

# pipefail alone reports the pipeline's failure but not which side failed, and a
# pg_dump that dies mid-stream still produces a valid gzip of a truncated dump.
# Capture pg_dump's own status, then verify the archive.
set +e
docker exec "$DB_CONTAINER" pg_dump -U "$DB_USER" -d "$DB_NAME" \
	--no-owner --no-privileges "${EXCLUDE_ARGS[@]}" 2>"$ERR_FILE" |
	gzip -c >"$PARTIAL"
STATUS=("${PIPESTATUS[@]}")
set -e

if [[ "${STATUS[0]}" -ne 0 ]]; then
	# Read the stderr file defensively: if reporting the error can itself fail,
	# the ERR trap fires on the reporting line and the real cause is lost.
	log "pg_dump exited ${STATUS[0]}: $(tr '\n' ' ' <"$ERR_FILE" 2>/dev/null || true)"
	die "pg_dump failed"
fi
[[ "${STATUS[1]}" -eq 0 ]] || die "gzip failed"

gzip -t "$PARTIAL" || die "archive failed its integrity check"

SIZE=$(wc -c <"$PARTIAL" | tr -d ' ')
[[ "$SIZE" -ge "$MIN_BYTES" ]] ||
	die "archive is $SIZE bytes, under the $MIN_BYTES floor — treating as a failed dump"

# A dump without the schema is worse than useless: it restores clean and empty.
if ! gzip -dc "$PARTIAL" | grep -q 'CREATE TABLE'; then
	die "archive contains no CREATE TABLE — not a usable dump"
fi

mv "$PARTIAL" "$TARGET"
log "wrote $TARGET ($SIZE bytes)"

if [[ -n "$REMOTE" ]]; then
	log "copying to $REMOTE"
	rclone copy --no-traverse "$TARGET" "$REMOTE" ||
		die "off-box copy failed — NOT pinging the heartbeat, because a local-only backup is what failed last time"
	log "off-box copy done"
else
	# Only reachable with BACKUP_ALLOW_LOCAL_ONLY; preflight refuses otherwise.
	log "WARNING: no off-box copy — BACKUP_ALLOW_LOCAL_ONLY is set"
fi

# Prune only after the new backup is safely written and copied, so a failed run
# never shortens the history.
find "$BACKUP_DIR" -name 'lg-*.sql.gz' -mtime "+$RETENTION_DAYS" -delete
log "pruned archives older than ${RETENTION_DAYS}d"

if [[ -n "$HEARTBEAT_URL" ]]; then
	curl -fsS -m 20 --retry 3 -o /dev/null "$HEARTBEAT_URL" ||
		die "backup succeeded but the heartbeat ping failed — fix the monitor, the backup is fine"
	log "heartbeat pinged"
fi

log "OK"
