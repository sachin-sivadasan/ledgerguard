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

# REMOTE_OVERRIDE / EXTRA_ENV let a case exercise configurations this harness
# used to make unreachable: run_case hardcoded BACKUP_REMOTE, which is why the
# unset-remote path — the SHIPPED DEFAULT — had never been executed by any
# test (F89).
run_case() {
	local remote=${REMOTE_OVERRIDE-remote:lg}
	# shellcheck disable=SC2086
	env PATH="$CASE_DIR/bin:$PATH" \
		BACKUP_ENV_FILE=/nonexistent \
		BACKUP_DIR="$CASE_DIR/backups" \
		${remote:+BACKUP_REMOTE="$remote"} \
		BACKUP_HEARTBEAT_URL="https://hc.example/abc" \
		BACKUP_MIN_BYTES=120 \
		${EXTRA_ENV:-} \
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

echo "== BACKUP_REMOTE unset — the SHIPPED DEFAULT — must refuse, not succeed =="
# .env.example ships BACKUP_REMOTE empty. The off-box gate lived inside
# `if [[ -n "$REMOTE" ]]`, so unset skipped the copy, skipped the gate's die,
# and reached the success heartbeat with nothing copied anywhere — the exact
# state the gate exists to refuse (F89).
setup_case noremote "$GOOD_DUMP" 0 0
rc=$(REMOTE_OVERRIDE= run_case)
check "exit code" "$rc" "1"
check "success heartbeat NOT sent" "$(heartbeats)" "0"
check "failure ping sent" "$(failpings)" "1"
check "no off-box copy attempted" "$([[ -s "$CASE_DIR/rclone.log" ]] && echo yes || echo no)" "no"
check "refusal names BACKUP_REMOTE" \
	"$(grep -qi 'BACKUP_REMOTE is unset' "$CASE_DIR/out.log" && echo yes || echo no)" "yes"

echo "== BACKUP_ALLOW_LOCAL_ONLY: an explicit opt-out still works =="
# Unset is not an opt-out; saying so out loud is.
setup_case localonly "$GOOD_DUMP" 0 0
rc=$(REMOTE_OVERRIDE= EXTRA_ENV='BACKUP_ALLOW_LOCAL_ONLY=1' run_case)
check "exit code" "$rc" "0"
check "one archive kept" "$(archives)" "1"
check "heartbeat pinged" "$(heartbeats)" "1"
check "no off-box copy attempted" "$([[ -s "$CASE_DIR/rclone.log" ]] && echo yes || echo no)" "no"
check "warns that it is local-only" \
	"$(grep -qi 'no off-box copy' "$CASE_DIR/out.log" && echo yes || echo no)" "yes"

echo "== gate 2: the archive fails gzip -t =="
# This gate had NO test, while the runbook claimed every gate was covered
# (F89). It guards corruption between writing and verifying, so the stub
# compresses normally and fails only the integrity check.
setup_case gziptest "$GOOD_DUMP" 0 0
# Absolute path to the real gzip: `env gzip` would re-resolve through PATH,
# which starts with this stub directory, and recurse forever.
REAL_GZIP="$(PATH=/usr/bin:/bin command -v gzip)"
cat >"$CASE_DIR/bin/gzip" <<EOS
#!/usr/bin/env bash
for a in "\$@"; do
	[[ "\$a" == "-t" ]] && exit 1   # the archive is corrupt
done
exec "$REAL_GZIP" "\$@"
EOS
chmod +x "$CASE_DIR/bin/gzip"
rc=$(run_case)
check "exit code" "$rc" "1"
check "no archive kept" "$(archives)" "0"
check "no .part left behind" "$(partials)" "0"
check "success heartbeat NOT sent" "$(heartbeats)" "0"
check "failure ping sent" "$(failpings)" "1"
check "names the integrity check" \
	"$(grep -qi 'integrity check' "$CASE_DIR/out.log" && echo yes || echo no)" "yes"

printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
[[ "$FAIL" -eq 0 ]]
