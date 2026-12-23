#!/usr/bin/env bash
#
# Quarterly restore test. An untested backup is a hypothesis — this is the only
# thing that turns it into a fact.
#
# Restores the newest archive into a throwaway database inside the same Postgres
# container, checks EVERY table the live database has survived the round trip,
# counts rows in the critical ones, and drops the scratch database again. Reads
# the live database (table list and one count) and writes nothing to it.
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
DB_NAME="${DB_NAME:-ledgerguard}"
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
psql_live() { docker exec -i "$DB_CONTAINER" psql -qtAX -U "$DB_USER" -d "$DB_NAME" -c "$1"; }

# Tables whose absence makes a restore worthless even if everything else is
# there. partner_accounts is first for a reason: it holds the encrypted
# Shopify tokens, it is what F87 can render permanently unreadable, and it was
# NOT among the five tables this script used to check (F93).
CRITICAL_TABLES="partner_accounts users apps subscriptions transactions"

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

# EVERY table, not a hand-picked five.
#
# This checked users/apps/subscriptions/transactions/daily_metrics_snapshot —
# 5 of 27 — and partner_accounts, the table holding the encrypted Shopify
# tokens, was not among them (F93). A hardcoded list also rots: every new
# migration adds a table the list does not know about.
#
# So the expected set comes from the LIVE database. A table that exists there
# and not in the restore means the dump is incomplete, which is the failure
# this script exists to catch.
EXPECTED="$(psql_live "SELECT tablename FROM pg_tables WHERE schemaname = 'public' ORDER BY tablename" 2>/dev/null || true)"
if [[ -z "$EXPECTED" ]]; then
	log "WARNING: could not list tables in the live database; falling back to the critical set only"
	EXPECTED="$(printf '%s\n' $CRITICAL_TABLES)"
fi

missing=0
present=0
while read -r table; do
	[[ -n "$table" ]] || continue
	if ! psql_scratch "SELECT 1 FROM $table LIMIT 1" >/dev/null 2>&1; then
		log "MISSING table: $table"
		missing=$((missing + 1))
		FAILED=1
		continue
	fi
	present=$((present + 1))
done <<<"$EXPECTED"
log "tables: $present present, $missing missing"

# The critical ones get a row count, because existing is not the same as
# holding data.
for table in $CRITICAL_TABLES; do
	if ! count=$(psql_scratch "SELECT count(*) FROM $table" 2>/dev/null); then
		log "MISSING critical table: $table"
		FAILED=1
		continue
	fi
	log "  $table: $count rows"
done

# partner_accounts specifically. Restoring every other table and losing this
# one means every developer has to re-connect their Shopify Partner account —
# the same outcome as the wrong ENCRYPTION_MASTER_KEY (F87).
pa=$(psql_scratch "SELECT count(*) FROM partner_accounts" 2>/dev/null || echo 0)
if [[ "$pa" -eq 0 ]]; then
	live_pa=$(psql_live "SELECT count(*) FROM partner_accounts" 2>/dev/null || echo 0)
	if [[ "$live_pa" -gt 0 ]]; then
		log "WARNING: the restore holds NO partner_accounts while the live database has $live_pa."
		log "WARNING: every developer would have to re-connect their Shopify Partner account."
		FAILED=1
	fi
fi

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
