#!/usr/bin/env bash
#
# Tests for restore-check.sh, with docker stubbed. The case that matters is the
# last one: a restore that succeeds into an empty database. It exits 0 on every
# naive implementation, and that is how a worthless backup gets trusted.
#
#   bash scripts/backup/test-restore-check.sh

set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPT="$HERE/restore-check.sh"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

PASS=0
FAIL=0

# $1 case name, $2 exit status for the restore psql, $3 row count every
# "SELECT count(*)" reports back.
setup_case() {
	CASE_DIR="$WORK/$1"
	mkdir -p "$CASE_DIR/bin" "$CASE_DIR/backups"
	printf 'CREATE TABLE t (id uuid);\n' | gzip -c >"$CASE_DIR/backups/lg-2026-12-01.sql.gz"
	printf 'CREATE TABLE t (id uuid);\n' | gzip -c >"$CASE_DIR/backups/lg-2026-12-02.sql.gz"

	cat >"$CASE_DIR/bin/docker" <<EOF
#!/usr/bin/env bash
args="\$*"
# The restore is the only invocation that reads stdin without -c.
if [[ "\$args" != *" -c "* ]]; then
  cat >/dev/null
  echo "\$args" >>"$CASE_DIR/restore.log"
  exit $2
fi
if [[ "\$args" == *"SELECT count("* ]]; then echo "$3"; exit 0; fi
exit 0
EOF
	chmod +x "$CASE_DIR/bin/docker"
}

run_case() {
	PATH="$CASE_DIR/bin:$PATH" \
		BACKUP_ENV_FILE=/nonexistent \
		BACKUP_DIR="$CASE_DIR/backups" \
		bash "$SCRIPT" ${1:+"$1"} >"$CASE_DIR/out.log" 2>&1
	echo $?
}

check() {
	local name=$1 got=$2 want=$3
	if [[ "$got" == "$want" ]]; then
		PASS=$((PASS + 1))
	else
		FAIL=$((FAIL + 1))
		printf 'FAIL  %s\n      got:  %s\n      want: %s\n' "$name" "$got" "$want"
	fi
}

echo "== healthy backup: restores, tables present, rows present =="
setup_case healthy 0 42
check "exit code" "$(run_case)" "0"
check "picked the newest archive" \
	"$(grep -c 'lg_restore_check' "$CASE_DIR/restore.log")" "1"
check "reported PASSED" \
	"$(grep -c 'restore test PASSED' "$CASE_DIR/out.log")" "1"

echo "== restore itself errors =="
setup_case broken 1 42
check "exit code" "$(run_case)" "1"
check "says the backup is not usable" \
	"$(grep -c 'NOT USABLE' "$CASE_DIR/out.log")" "1"

echo "== restores cleanly but holds no data =="
setup_case empty 0 0
check "exit code" "$(run_case)" "1"
check "warns rather than passing" \
	"$(grep -c 'no subscriptions and no transactions' "$CASE_DIR/out.log")" "1"

echo "== no archives to test =="
setup_case none 0 42
rm -f "$CASE_DIR/backups/"*.gz
check "exit code" "$(run_case)" "1"
check "says why" "$(grep -c 'no archives in' "$CASE_DIR/out.log")" "1"

echo "== explicit archive argument that does not exist =="
setup_case badarg 0 42
check "exit code" "$(run_case /no/such/file.sql.gz)" "1"
check "says why" "$(grep -c 'not a file' "$CASE_DIR/out.log")" "1"

# ---- F93: the restore must be checked against EVERY table, not five ----
#
# This stub tells live and scratch apart by the -d database name, so a case
# can say "the live database has these tables" and "the restore is missing
# this one". The old harness could not express that, which is part of why the
# five-table check went unexamined.
#
# $1 case name, $2 newline-separated live tables, $3 table missing from the
# restore (or empty), $4 partner_accounts count in the restore.
setup_coverage_case() {
	CASE_DIR="$WORK/$1"
	mkdir -p "$CASE_DIR/bin" "$CASE_DIR/backups"
	printf 'CREATE TABLE t (id uuid);\n' | gzip -c >"$CASE_DIR/backups/lg-2026-12-02.sql.gz"
	local live_tables=$2 missing=$3 pa_count=$4

	cat >"$CASE_DIR/bin/docker" <<EOF
#!/usr/bin/env bash
args="\$*"
if [[ "\$args" != *" -c "* ]]; then cat >/dev/null; exit 0; fi

# The live database is addressed by name; the scratch one is lg_restore_check_*.
if [[ "\$args" == *"-d ledgerguard "* || "\$args" == *"-d ledgerguard -c"* ]]; then
  if [[ "\$args" == *"pg_tables"* ]]; then printf '%s\n' "$live_tables"; exit 0; fi
  if [[ "\$args" == *"count(*) FROM partner_accounts"* ]]; then echo 7; exit 0; fi
  echo 0; exit 0
fi

# Scratch database.
if [[ -n "$missing" && "\$args" == *" FROM $missing"* ]]; then exit 1; fi
if [[ "\$args" == *"count(*) FROM partner_accounts"* ]]; then echo "$pa_count"; exit 0; fi
if [[ "\$args" == *"SELECT count("* ]]; then echo 42; exit 0; fi
exit 0
EOF
	chmod +x "$CASE_DIR/bin/docker"
}

echo "== every live table must survive the round trip =="
setup_coverage_case allpresent "users
apps
subscriptions
transactions
partner_accounts
api_keys
org_members" "" 7
check "exit code" "$(run_case)" "0"
check "counted every table" \
	"$(grep -qE 'tables: 7 present, 0 missing' "$CASE_DIR/out.log" && echo yes || echo no)" "yes"

echo "== a table the live DB has and the restore does not =="
# The hardcoded five would never have noticed api_keys going missing.
setup_coverage_case onemissing "users
apps
subscriptions
transactions
partner_accounts
api_keys" "api_keys" 7
check "exit code" "$(run_case)" "1"
check "names the missing table" \
	"$(grep -q 'MISSING table: api_keys' "$CASE_DIR/out.log" && echo yes || echo no)" "yes"

echo "== partner_accounts empty while the live DB has rows =="
# The table F87 can render permanently unreadable, and the one the old
# five-table check omitted entirely (F93).
setup_coverage_case nopartners "users
apps
subscriptions
transactions
partner_accounts" "" 0
check "exit code" "$(run_case)" "1"
check "warns that tokens are gone" \
	"$(grep -q 're-connect their Shopify Partner account' "$CASE_DIR/out.log" && echo yes || echo no)" "yes"

printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
[[ "$FAIL" -eq 0 ]]
