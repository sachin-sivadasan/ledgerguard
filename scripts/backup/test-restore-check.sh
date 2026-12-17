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

printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
[[ "$FAIL" -eq 0 ]]
