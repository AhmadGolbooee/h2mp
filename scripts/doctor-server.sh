#!/usr/bin/env bash
# H2MP Standalone host posture/health doctor wrapper (read-only).
set -euo pipefail
umask 077
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=lib/common.sh
source "$SCRIPT_DIR/lib/common.sh"

JSON_MODE=0
case "${1:-}" in
  "") ;;
  --json) JSON_MODE=1 ;;
  -h|--help)
    cat <<'EOF'
Usage: sudo bash scripts/doctor-server.sh [--json]

Runs the approved local posture doctor (h2mp-helper doctor), verifies the four
fixed units are active, verifies loopback panel /healthz and /readyz, and
reports clearly without printing secret material. Exit code is non-zero on any
failed check.
EOF
    exit 0 ;;
  *) die "unknown option: $1 (use --help)" ;;
esac
[[ $# -le 1 ]] || die "unexpected arguments"

require_root
check_platform

HELPER=/usr/local/lib/h2mp/h2mp-helper
[[ -x "$HELPER" ]] || die "H2MP is not installed (missing $HELPER)"
if [[ "$JSON_MODE" -eq 1 ]]; then
  "$HELPER" doctor --json
else
  "$HELPER" doctor
fi

failed=0
for unit in h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service; do
  if systemctl is-active --quiet "$unit"; then
    log "unit active: $unit"
  else
    log "unit NOT active: $unit"
    failed=1
  fi
done
if curl -fsS --max-time 5 http://127.0.0.1:8080/healthz >/dev/null 2>&1 && \
   curl -fsS --max-time 5 http://127.0.0.1:8080/readyz >/dev/null 2>&1; then
  log "loopback panel health endpoints reachable on 127.0.0.1:8080"
else
  log "loopback panel health endpoints are NOT reachable on 127.0.0.1:8080"
  failed=1
fi
if [[ "$failed" -ne 0 ]]; then
  exit 1
fi
log "doctor wrapper checks passed"
