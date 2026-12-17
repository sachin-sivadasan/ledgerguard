#!/usr/bin/env bash
#
# Quarterly restore test. An untested backup is a hypothesis — this is the only
# thing that turns it into a fact.
#
# Restores the newest archive into a throwaway database inside the same Postgres
# container, counts rows in the tables that matter, and drops it again. Reads
# nothing and writes nothing in the live database.
#
#   sudo bash scripts/backup/restore-check.sh [path-to-archive.sql.gz]

set -Eeuo pipefail

ENV_FILE="${BACKUP_ENV_FILE:-/opt/ledgerguard/.env}"
if [[ -f "$ENV_FILE" ]]; then
	set -a
	# shellcheck disable=SC1090
	. "$ENV_FILE"
	set +a
fi

DB_CONTAINER="${BACKUP_DB_CONTAINER:-ledgerguard-db}"
DB_USER="${DB_USER:-ledgerguard}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/lg}"
SCRATCH_DB="lg_restore_check_$(date -u +%Y%m%d%H%M%S)"

log() { printf '%s restore-check: %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*"; }
die() { log "FATAL: $*"; exit 1; }

ARCHIVE="${1:-}"
if [[ -z "$ARCHIVE" ]]; then
	ARCHIVE="$(find "$BACKUP_DIR" -name 'lg-*.sql.gz' -type f | sort | tail -1)"
	[[ -n "$ARCHIVE" ]] || die "no archives in $BACKUP_DIR"
fi
[[ -f "$ARCHIVE" ]] || die "not a file: $ARCHIVE"

log "archive: $ARCHIVE ($(wc -c <"$ARCHIVE" | tr -d ' ') bytes)"
gzip -t "$ARCHIVE" || die "archive fails its integrity check"

psql_scratch() { docker exec -i "$DB_CONTAINER" psql -qtAX -U "$DB_USER" -d "$SCRATCH_DB" -c "$1"; }

cleanup() {
	docker exec -i "$DB_CONTAINER" psql -qtAX -U "$DB_USER" -d postgres \
		-c "DROP DATABASE IF EXISTS $SCRATCH_DB" >/dev/null 2>&1 || true
	log "dropped $SCRATCH_DB"
}
trap cleanup EXIT

log "creating $SCRATCH_DB"
docker exec -i "$DB_CONTAINER" psql -qtAX -U "$DB_USER" -d postgres \
	-c "CREATE DATABASE $SCRATCH_DB" >/dev/null || die "could not create the scratch database"

log "restoring"
if ! gzip -dc "$ARCHIVE" | docker exec -i "$DB_CONTAINER" psql -qX -v ON_ERROR_STOP=1 \
	-U "$DB_USER" -d "$SCRATCH_DB" >/dev/null; then
	die "restore failed — THIS BACKUP IS NOT USABLE"
fi

FAILED=0
for table in users apps subscriptions transactions daily_metrics_snapshot; do
	if ! count=$(psql_scratch "SELECT count(*) FROM $table" 2>/dev/null); then
		log "MISSING table: $table"
		FAILED=1
		continue
	fi
	log "  $table: $count rows"
done

# An empty restore succeeds. The tables existing is not the same as the data
# being there, which is the mistake that makes people trust a bad backup.
subs=$(psql_scratch "SELECT count(*) FROM subscriptions" 2>/dev/null || echo 0)
txs=$(psql_scratch "SELECT count(*) FROM transactions" 2>/dev/null || echo 0)
if [[ "$subs" -eq 0 && "$txs" -eq 0 ]]; then
	log "WARNING: restored cleanly but holds no subscriptions and no transactions."
	log "WARNING: If the live database is not empty too, this backup is worthless."
	FAILED=1
fi

[[ "$FAILED" -eq 0 ]] || die "restore test FAILED — see above"
log "restore test PASSED"
