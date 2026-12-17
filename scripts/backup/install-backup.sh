#!/usr/bin/env bash
#
# Installs the nightly backup on the Hetzner host. Run as root ON THE BOX:
#   sudo bash scripts/backup/install-backup.sh
#
# Idempotent: re-running updates the script and the cron entry in place.

set -Eeuo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SBIN=/usr/local/sbin/lg-pg-backup
CRON=/etc/cron.d/ledgerguard-pgbackup
ENV_FILE="${BACKUP_ENV_FILE:-$REPO_DIR/.env}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/lg}"
LOG=/var/log/lg-pg-backup.log

[[ $EUID -eq 0 ]] || { echo "run as root (sudo)" >&2; exit 1; }
[[ -f "$ENV_FILE" ]] || { echo "env file not found: $ENV_FILE" >&2; exit 1; }

install -m 0750 "$REPO_DIR/scripts/backup/pg-backup.sh" "$SBIN"
install -d -m 0700 "$BACKUP_DIR"
touch "$LOG" && chmod 0640 "$LOG"

# 02:30 UTC. PATH is set explicitly because cron's default does not include
# /usr/local/bin, where rclone usually lands — a missing rclone would otherwise
# look like a backup that silently stopped copying off-box.
cat >"$CRON" <<EOF
# LedgerGuard nightly Postgres backup — installed by scripts/backup/install-backup.sh
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
BACKUP_ENV_FILE=$ENV_FILE
30 2 * * * root $SBIN >>$LOG 2>&1
EOF
chmod 0644 "$CRON"

echo "installed:"
echo "  script  $SBIN"
echo "  cron    $CRON  (02:30 UTC daily)"
echo "  dir     $BACKUP_DIR"
echo "  log     $LOG"
echo
echo "validating config (does not touch the database):"
BACKUP_ENV_FILE="$ENV_FILE" BACKUP_DIR="$BACKUP_DIR" "$SBIN" --check
echo
echo "Now run one backup by hand before trusting the schedule:"
echo "  sudo BACKUP_ENV_FILE=$ENV_FILE $SBIN"
