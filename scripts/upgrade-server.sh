#!/usr/bin/env bash
# H2MP Standalone (Mode A) server upgrade/rollback wrapper.
# Downloads/verifies the signed release bundle, then reuses the approved
# h2mp-helper upgrade lifecycle (pre-upgrade encrypted backup + snapshot +
# automatic rollback on failure). Explicit rollback is break-glass recovery.
set -euo pipefail
umask 077
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=lib/common.sh
source "$SCRIPT_DIR/lib/common.sh"
trap cleanup EXIT

ARCHIVE=""
VERIFY_ONLY=0
ROLLBACK=0
BACKUP_PATH=""
SNAPSHOT_DIR=""
CONFIRM=""

usage() {
  cat <<'EOF'
Usage: sudo bash scripts/upgrade-server.sh [options]

Upgrade an installed H2MP standalone host to verified release 1.0.0-m11.1 using
the approved h2mp-helper upgrade workflow (pre-upgrade encrypted backup,
binary/unit/metadata snapshot, forward-only migrations, health checks and
automatic rollback on failure).

Upgrade options:
  --archive PATH            Use a pre-downloaded signed release .tar.gz.
  --verify-only             Verify release only; do not upgrade (non-root ok).

Explicit rollback (break-glass recovery to a pre-upgrade snapshot/backup):
  --rollback --backup PATH --snapshot-dir DIR --confirm
                            Restore the previous binaries/units/DB from the
                            verified pre-upgrade artifacts using the installed
                            master key. Requires explicit --confirm.

GitHub Release download: public releases need no credential. If you use a
private fork/mirror, export H2MP_GITHUB_READ_TOKEN with a least-privilege
read-only token or enter it at the hidden prompt. Never use a write-capable
token on a production server.
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --archive) [[ $# -ge 2 ]] || die "--archive requires a path"; ARCHIVE="$2"; shift 2 ;;
    --verify-only) VERIFY_ONLY=1; shift ;;
    --rollback) ROLLBACK=1; shift ;;
    --backup) [[ $# -ge 2 ]] || die "--backup requires a path"; BACKUP_PATH="$2"; shift 2 ;;
    --snapshot-dir) [[ $# -ge 2 ]] || die "--snapshot-dir requires a path"; SNAPSHOT_DIR="$2"; shift 2 ;;
    --confirm) CONFIRM="yes"; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "unknown option: $1 (use --help)" ;;
  esac
done

[[ -x /usr/local/lib/h2mp/h2mp-helper ]] || die "H2MP is not installed (missing /usr/local/lib/h2mp/h2mp-helper)"

if [[ "$ROLLBACK" -eq 1 ]]; then
  require_root
  check_platform
  check_dependencies
  [[ -n "$BACKUP_PATH" ]] || die "--rollback requires --backup PATH"
  [[ -n "$SNAPSHOT_DIR" ]] || die "--rollback requires --snapshot-dir DIR"
  [[ "$CONFIRM" == "yes" ]] || die "explicit rollback requires --confirm"
  [[ -f "$BACKUP_PATH" && ! -L "$BACKUP_PATH" ]] || die "backup archive is missing or a symlink"
  [[ -d "$SNAPSHOT_DIR" && ! -L "$SNAPSHOT_DIR" ]] || die "snapshot directory is missing or a symlink"
  log "invoking approved explicit rollback (restores pre-upgrade snapshot and encrypted DB backup)"
  /usr/local/lib/h2mp/h2mp-helper upgrade --rollback --backup "$BACKUP_PATH" --snapshot-dir "$SNAPSHOT_DIR" --confirm --json
  for unit in h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service; do
    systemctl is-active --quiet "$unit" || die "unit not active after rollback: $unit"
  done
  /usr/local/lib/h2mp/h2mp-helper doctor >/dev/null || die "doctor failed after rollback"
  log "explicit rollback completed and doctor passed"
  exit 0
fi

check_platform
check_dependencies
check_disk_space
if [[ "$VERIFY_ONLY" -eq 0 ]]; then require_root; fi

resolve_archive_and_bundle "$ARCHIVE"
if [[ "$VERIFY_ONLY" -eq 1 ]]; then
  log "verify-only complete: release signature, hashes, Core pin and version verified; host not modified"
  exit 0
fi

RESULT_JSON="$WORK_DIR/upgrade-result.json"
HELPER_LOG="$WORK_DIR/upgrade-helper.log"
SNAP_PARENT="/var/lib/h2mp/upgrade-snapshots"
snap_before=""
if [[ -d "$SNAP_PARENT" ]]; then
  snap_before=$(find "$SNAP_PARENT" -mindepth 1 -maxdepth 1 -type d -name 'pre-*' -printf '%f\n' 2>/dev/null | sort | tail -n1 || true)
fi

log "invoking approved signed-bundle upgrade (h2mp-helper upgrade)"
if ! /usr/local/lib/h2mp/h2mp-helper upgrade --bundle "$BUNDLE_DIR" --public-key "$PUBLIC_KEY_FILE" --json > "$RESULT_JSON" 2> "$HELPER_LOG"; then
  cat "$HELPER_LOG" >&2 || true
  die "H2MP upgrade failed; automatic rollback is performed by h2mp-helper on mid-upgrade failures; inspect the error above"
fi

python3 - "$RESULT_JSON" <<'PY' || die "upgrade returned an invalid result"
import json, sys
d = json.load(open(sys.argv[1], encoding="utf-8"))
assert d.get("version") == "1.0.0-m11.1", d
assert d.get("schema_version") == 9, d
assert d.get("services_started") is True, d
assert d.get("core_installed_sha256") == "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2", d
assert d.get("pre_upgrade_backup"), d
print("UPGRADED from=%s to=%s schema=%d pre_upgrade_backup=%s" % (
    d.get("upgraded_from"), d["version"], d["schema_version"], d["pre_upgrade_backup"]))
PY

healthy=0
for _ in $(seq 1 20); do
  if curl -fsS --max-time 5 http://127.0.0.1:8080/healthz >/dev/null 2>&1 && \
     curl -fsS --max-time 5 http://127.0.0.1:8080/readyz >/dev/null 2>&1; then
    healthy=1
    break
  fi
  sleep 1
done
[[ "$healthy" -eq 1 ]] || die "services did not pass independent /healthz and /readyz checks after upgrade"
for unit in h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service; do
  systemctl is-active --quiet "$unit" || die "unit not active after upgrade: $unit"
done
/usr/local/lib/h2mp/h2mp-helper doctor >/dev/null || die "doctor failed after upgrade"

snap_after=""
if [[ -d "$SNAP_PARENT" ]]; then
  snap_after=$(find "$SNAP_PARENT" -mindepth 1 -maxdepth 1 -type d -name 'pre-*' -printf '%f\n' 2>/dev/null | sort | tail -n1 || true)
fi
if [[ -n "$snap_after" && "$snap_after" != "$snap_before" ]]; then
  log "pre-upgrade snapshot: $SNAP_PARENT/$snap_after"
fi
log "upgrade completed: H2MP 1.0.0-m11.1 schema 9; Core pinned v2.14.1 verified; doctor passed"
