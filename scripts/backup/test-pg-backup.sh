#!/usr/bin/env bash
#
# Tests for pg-backup.sh. Stubs docker, rclone and curl on PATH so the whole
# script runs — including the verification branches — with no database and no
# network. Run: bash scripts/backup/test-pg-backup.sh
#
# The branches here are the reason the script exists. A backup script that
# reports success on a truncated dump is worse than no script, because it also
# silences the monitor.

set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPT="$HERE/pg-backup.sh"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

PASS=0
FAIL=0

# shellcheck disable=SC2317
setup_case() {
	CASE_DIR="$WORK/$1"
	mkdir -p "$CASE_DIR/bin" "$CASE_DIR/backups"
	DUMP_BODY="$2"      # what fake pg_dump writes
	DUMP_STATUS="$3"    # what fake pg_dump exits with
	RCLONE_STATUS="$4"  # what fake rclone exits with

	cat >"$CASE_DIR/bin/docker" <<EOF
#!/usr/bin/env bash
if [[ "\$1" == "inspect" ]]; then echo true; exit 0; fi
if [[ "\$1" == "exec" ]]; then printf '%s' '$DUMP_BODY'; exit $DUMP_STATUS; fi
exit 0
EOF

	cat >"$CASE_DIR/bin/rclone" <<EOF
#!/usr/bin/env bash
echo "rclone \$*" >>"$CASE_DIR/rclone.log"
exit $RCLONE_STATUS
EOF

	cat >"$CASE_DIR/bin/curl" <<EOF
#!/usr/bin/env bash
echo "\${@: -1}" >>"$CASE_DIR/curl.log"
exit 0
EOF

	chmod +x "$CASE_DIR/bin/"*
}

run_case() {
	PATH="$CASE_DIR/bin:$PATH" \
		BACKUP_ENV_FILE=/nonexistent \
		BACKUP_DIR="$CASE_DIR/backups" \
		BACKUP_REMOTE="remote:lg" \
		BACKUP_HEARTBEAT_URL="https://hc.example/abc" \
		BACKUP_MIN_BYTES=120 \
		bash "$SCRIPT" >"$CASE_DIR/out.log" 2>&1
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

archives() { find "$CASE_DIR/backups" -name 'lg-*.sql.gz' | wc -l | tr -d ' '; }
count_pings() {
	# grep -c prints 0 and exits 1 when nothing matches, so `|| echo 0` would
	# print 0 twice. Swallow the status instead.
	[[ -f "$CASE_DIR/curl.log" ]] || { echo 0; return; }
	grep -c "$1" "$CASE_DIR/curl.log" || true
}
heartbeats() { count_pings 'hc.example/abc$'; }
failpings() { count_pings 'hc.example/abc/fail$'; }
partials() { find "$CASE_DIR/backups" -name '*.part' | wc -l | tr -d ' '; }

# A dump big enough to clear the floor once gzipped, and containing schema.
# The padding has to be incompressible — 400 repeated bytes gzip to ~30, which
# is how an early version of this test fooled itself.
PADDING="$(head -c 600 /dev/urandom | base64 | tr -d '\n' | tr -d "'")"
GOOD_DUMP="CREATE TABLE transactions (id uuid); COPY transactions FROM stdin; $PADDING"

echo "== happy path: dump verified, copied off-box, heartbeat pinged =="
setup_case happy "$GOOD_DUMP" 0 0
rc=$(run_case)
check "exit code" "$rc" "0"
check "one archive kept" "$(archives)" "1"
check "no .part left behind" "$(partials)" "0"
check "heartbeat pinged once" "$(heartbeats)" "1"
check "no failure ping" "$(failpings)" "0"
check "off-box copy attempted" "$([[ -s "$CASE_DIR/rclone.log" ]] && echo yes || echo no)" "yes"

echo "== pg_dump fails mid-stream: gzip still succeeds, so the archive must be rejected =="
setup_case dumpfail "CREATE TABLE transactions (id uuid); truncated $PADDING" 1 0
rc=$(run_case)
check "exit code" "$rc" "1"
check "no archive kept" "$(archives)" "0"
check "no .part left behind" "$(partials)" "0"
check "failure ping sent" "$(failpings)" "1"
check "success heartbeat NOT sent" "$(heartbeats)" "0"

echo "== dump under the size floor =="
setup_case tiny "CREATE TABLE t(i int);" 0 0  # gzips to well under the 120-byte floor
rc=$(run_case)
check "exit code" "$rc" "1"
check "no archive kept" "$(archives)" "0"
check "success heartbeat NOT sent" "$(heartbeats)" "0"

echo "== dump with no schema: restores clean and empty, must be rejected =="
setup_case noschema "-- comment only, no schema $PADDING" 0 0
rc=$(run_case)
check "exit code" "$rc" "1"
check "no archive kept" "$(archives)" "0"
check "success heartbeat NOT sent" "$(heartbeats)" "0"

echo "== off-box copy fails: a local-only backup is the September failure =="
setup_case remotefail "$GOOD_DUMP" 0 1
rc=$(run_case)
check "exit code" "$rc" "1"
check "success heartbeat NOT sent" "$(heartbeats)" "0"
check "failure ping sent" "$(failpings)" "1"

printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
[[ "$FAIL" -eq 0 ]]
