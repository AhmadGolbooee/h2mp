#!/usr/bin/env bash
# H2MP Standalone encrypted manual backup wrapper using the existing CLI/API.
# Recovery key is read from an env var (name only in argv), a file descriptor,
# or a hidden TTY prompt and never appears in argv or logs.
set -euo pipefail
umask 077
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=lib/common.sh
source "$SCRIPT_DIR/lib/common.sh"

RECOVERY_ENV=""
RECOVERY_FD=""
VERIFY_AFTER=0
CONTEXT_NAME=""

usage() {
  cat <<'EOF'
Usage: bash scripts/backup-server.sh [options]

Creates a manual encrypted control-plane backup through the existing `h2mp`
CLI/API (authenticated context required; ordinary admin user, not root).

Options:
  --recovery-key-env VAR   Read the recovery key from environment variable VAR.
  --recovery-key-fd N      Read the recovery key from file descriptor N.
  --verify                 Also call `h2mp backup verify` using the same key.
  --context NAME           CLI context name (passed as --context).
  -h, --help               Show this help.

If neither --recovery-key-env nor --recovery-key-fd is supplied, the recovery
key is read with hidden input and passed to the CLI through stdin. The recovery
key is never accepted as a literal argument and is never printed. Store the
recovery key separately from the encrypted archive; losing it makes manual
backups unrecoverable.
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --recovery-key-env) [[ $# -ge 2 ]] || die "--recovery-key-env requires a variable name"; RECOVERY_ENV="$2"; shift 2 ;;
    --recovery-key-fd) [[ $# -ge 2 ]] || die "--recovery-key-fd requires a number"; RECOVERY_FD="$2"; shift 2 ;;
    --verify) VERIFY_AFTER=1; shift ;;
    --context) [[ $# -ge 2 ]] || die "--context requires a name"; CONTEXT_NAME="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) die "unknown option: $1 (use --help)" ;;
  esac
done

H2MP_BIN=/usr/local/bin/h2mp
[[ -x "$H2MP_BIN" ]] || die "h2mp CLI not found at $H2MP_BIN"
[[ -z "$RECOVERY_ENV" || "$RECOVERY_ENV" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]] || die "invalid --recovery-key-env name"
[[ -z "$RECOVERY_FD" || "$RECOVERY_FD" =~ ^[0-9]+$ ]] || die "invalid --recovery-key-fd number"
[[ -z "$RECOVERY_ENV" || -z "$RECOVERY_FD" ]] || die "use only one of --recovery-key-env or --recovery-key-fd"

common_args=(--output json)
[[ -z "$CONTEXT_NAME" ]] || common_args+=(--context "$CONTEXT_NAME")

WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/h2mp-backup.XXXXXX")
chmod 0700 "$WORK_DIR"
cleanup_backup() { rm -rf -- "$WORK_DIR"; }
trap cleanup_backup EXIT

CREATE_OUT="$WORK_DIR/create.json"

run_cli_with_stdin_key() {
  local key="$1"; shift
  printf '%s\n' "$key" | "$H2MP_BIN" "${common_args[@]}" "$@" --recovery-key-stdin
}

# Create the backup. Never put the recovery key in argv/logs/files.
if [[ -n "$RECOVERY_ENV" ]]; then
  [[ -n "${!RECOVERY_ENV:-}" ]] || die "environment variable $RECOVERY_ENV is empty or unset"
  "$H2MP_BIN" "${common_args[@]}" backup create --scope control_plane --recovery-key-env "$RECOVERY_ENV" > "$CREATE_OUT"
  if [[ "$VERIFY_AFTER" -eq 1 ]]; then
    backup_id=$(python3 - "$CREATE_OUT" <<'PY'
import json, sys
try:
    d = json.load(open(sys.argv[1], encoding="utf-8"))
except Exception:
    raise SystemExit("backup create returned invalid JSON")
bid = d.get("id")
if not isinstance(bid, str) or not bid:
    raise SystemExit("backup create response has no id")
print(bid)
PY
    ) || die "could not determine created backup id"
    "$H2MP_BIN" "${common_args[@]}" backup verify --id "$backup_id" --recovery-key-env "$RECOVERY_ENV" >/dev/null || die "backup verify failed"
    cat "$CREATE_OUT"
    log "backup verified successfully (id=$backup_id)"
  else
    cat "$CREATE_OUT"
  fi
else
  if [[ -n "$RECOVERY_FD" ]]; then
    RECOVERY_KEY=$(cat <&"$RECOVERY_FD") || { unset RECOVERY_KEY; die "failed to read recovery key from fd $RECOVERY_FD"; }
  else
    if [[ ! -r /dev/tty ]]; then die "no TTY available for hidden recovery-key input; use --recovery-key-env or --recovery-key-fd"; fi
    printf 'Backup recovery key (input hidden): ' > /dev/tty
    IFS= read -r -s RECOVERY_KEY < /dev/tty || true
    printf '\n' > /dev/tty
  fi
  [[ -n "$RECOVERY_KEY" ]] || die "empty recovery key"
  run_cli_with_stdin_key "$RECOVERY_KEY" backup create --scope control_plane > "$CREATE_OUT" || { unset RECOVERY_KEY; die "backup create failed"; }
  if [[ "$VERIFY_AFTER" -eq 1 ]]; then
    backup_id=$(python3 - "$CREATE_OUT" <<'PY'
import json, sys
d = json.load(open(sys.argv[1], encoding="utf-8"))
bid = d.get("id")
if not isinstance(bid, str) or not bid:
    raise SystemExit("backup create response has no id")
print(bid)
PY
    ) || { unset RECOVERY_KEY; die "could not determine created backup id"; }
    run_cli_with_stdin_key "$RECOVERY_KEY" backup verify --id "$backup_id" >/dev/null || { unset RECOVERY_KEY; die "backup verify failed"; }
    unset RECOVERY_KEY
    cat "$CREATE_OUT"
    log "backup verified successfully (id=$backup_id)"
  else
    unset RECOVERY_KEY
    cat "$CREATE_OUT"
  fi
fi
log "store the recovery key separately from the encrypted archive; verify with 'h2mp --output json backup verify --id <id> --recovery-key-env <VAR>'"
