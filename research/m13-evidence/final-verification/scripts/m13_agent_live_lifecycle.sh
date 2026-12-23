#!/usr/bin/env bash
# Live Agent-only systemd lifecycle verification on disposable WSL2 Ubuntu 24.04 VM.
# Control Plane runs in an isolated network namespace; no production VPS is used.
set -euo pipefail
umask 077

REPO=/mnt/d/Project/hy
WORK=/tmp/h2mp-m13-lifecycle
REL=/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/agent-v1
KEYPUB=/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/keys/release-signing.pub
SERVER_BIN="/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/build-a/h2mp-1.0.0-m13-linux-amd64/bin/h2mp-server"
NS=h2mp-m13-cpns
VETH_HOST=10.200.0.1
VETH_NS=10.200.0.2
CP_PORT=18443
PANEL_PORT=18082
SUMMARY="/mnt/d/Project/hy/research/m13-evidence/final-verification/agent-systemd-lifecycle-summary.json"
PY="/mnt/d/Project/hy/research/m13-evidence/final-verification/scripts/m13_agent_live_lifecycle.py"

log() { printf '[lifecycle] %s\n' "$*"; }
cleanup() {
  set +e
  if [[ -f "$WORK/cp.pid" ]]; then kill "$(cat "$WORK/cp.pid" 2>/dev/null)" 2>/dev/null || true; fi
  # Ensure disposable Agent-only installation is removed if a test failed.
  if [[ -x /usr/local/lib/h2mp/h2mp-helper ]]; then
    /usr/local/lib/h2mp/h2mp-helper uninstall --mode agent --purge-config --purge-data --remove-users --confirm-purge --json >/dev/null 2>&1 || true
  fi
  for u in h2mp-agent.service h2mp-helper.service h2mp-authd.service; do
    systemctl stop "$u" 2>/dev/null || true; systemctl disable "$u" 2>/dev/null || true
  done
  rm -f /etc/systemd/system/h2mp-*.service
  systemctl daemon-reload 2>/dev/null || true
  ip link del veth-h2mp-life 2>/dev/null || true
  ip netns del "$NS" 2>/dev/null || true
  rm -rf "$WORK/token" "$WORK/bootstrap.out" "$WORK/cp.key" 2>/dev/null || true
}
trap cleanup EXIT

[[ -x "$SERVER_BIN" ]] || { echo "missing $SERVER_BIN" >&2; exit 1; }
[[ -f "$REL/h2mp-agent-1.0.0-m13-linux-amd64.tar.gz" ]] || { echo "missing v1 artifact" >&2; exit 1; }
[[ -f "/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/agent-v2/h2mp-agent-1.0.0-m13.1-linux-amd64.tar.gz" ]] || { echo "missing v2 artifact" >&2; exit 1; }

# Clean any stale disposable install/netns from a previous failed run.
if [[ -x /usr/local/lib/h2mp/h2mp-helper ]]; then /usr/local/lib/h2mp/h2mp-helper uninstall --mode agent --purge-config --purge-data --remove-users --confirm-purge --json >/dev/null 2>&1 || true; fi
ip link del veth-h2mp-life 2>/dev/null || true
ip netns del "$NS" 2>/dev/null || true
rm -rf "$WORK"
mkdir -p "$WORK/releases/v1" "$WORK/releases/v2" "$WORK/cp"
chmod 0700 "$WORK"
chown -R x:x "$WORK"
tar -xzf "$REL/h2mp-agent-1.0.0-m13-linux-amd64.tar.gz" -C "$WORK/releases/v1"
tar -xzf "/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/agent-v2/h2mp-agent-1.0.0-m13.1-linux-amd64.tar.gz" -C "$WORK/releases/v2"
V1="$WORK/releases/v1/h2mp-agent-1.0.0-m13-linux-amd64"
V2="$WORK/releases/v2/h2mp-agent-1.0.0-m13.1-linux-amd64"
cp "$KEYPUB" "$WORK/release.pub"
chmod 0644 "$WORK/release.pub"
chown x:x "$WORK/release.pub"

log "create isolated Control Plane network namespace ($VETH_HOST <-> $VETH_NS)"
ip netns add "$NS"
ip link add veth-h2mp-life type veth peer name veth-cp-life
ip link set veth-cp-life netns "$NS"
ip addr add "$VETH_HOST/24" dev veth-h2mp-life
ip link set veth-h2mp-life up
ip netns exec "$NS" ip addr add "$VETH_NS/24" dev veth-cp-life
ip netns exec "$NS" ip link set lo up
ip netns exec "$NS" ip link set veth-cp-life up

openssl req -x509 -newkey rsa:2048 -nodes -keyout "$WORK/cp.key" -out "$WORK/cp.crt" -days 2 \
  -subj "/CN=$VETH_NS" -addext "subjectAltName=IP:$VETH_NS,DNS:localhost" >/dev/null 2>&1
chmod 0600 "$WORK/cp.key"
chmod 0644 "$WORK/cp.crt"
chown x:x "$WORK/cp.key" "$WORK/cp.crt"
cp "$WORK/cp.crt" "$WORK/cp-ca.pem"
chmod 0644 "$WORK/cp-ca.pem"

log "bootstrap SQLite Control Plane inside isolated namespace"
ip netns exec "$NS" runuser -u x -- "$SERVER_BIN" keygen --path "$WORK/cp/master.key" >/dev/null
ip netns exec "$NS" runuser -u x -- "$SERVER_BIN" bootstrap --db "$WORK/cp/h2mp.db" --master-key "$WORK/cp/master.key" > "$WORK/bootstrap.out" 2> "$WORK/bootstrap.err"
chmod 0600 "$WORK/bootstrap.out"
grep -q '^one_time_password:' "$WORK/bootstrap.out" || { cat "$WORK/bootstrap.err" >&2; exit 1; }
ip netns exec "$NS" runuser -u x -- bash -c "echo \$\$ > '$WORK/cp.pid'; exec '$SERVER_BIN' serve --listen '$VETH_NS:$PANEL_PORT' --tls-cert '$WORK/cp.crt' --tls-key '$WORK/cp.key' --db '$WORK/cp/h2mp.db' --master-key '$WORK/cp/master.key' --agent-listen '$VETH_NS:$CP_PORT' --agent-ca-dir '$WORK/cp/agent-ca' --log-level info" > "$WORK/cp.log" 2>&1 &
CP_WRAPPER=$!
for i in $(seq 1 120); do
  if curl -fsS --cacert "$WORK/cp.crt" "https://$VETH_NS:$PANEL_PORT/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.25
done
curl -fsS --cacert "$WORK/cp.crt" "https://$VETH_NS:$PANEL_PORT/healthz" >/dev/null || { cat "$WORK/cp.log" >&2; exit 1; }
log "Control Plane healthz ready in namespace; host Agent will connect outbound to https://$VETH_NS:$CP_PORT"

export H2MP_LIFECYCLE_WORK="$WORK" H2MP_LIFECYCLE_V1="$V1" H2MP_LIFECYCLE_V2="$V2" \
  H2MP_LIFECYCLE_PUB="$WORK/release.pub" H2MP_LIFECYCLE_CP_CA="$WORK/cp-ca.pem" \
  H2MP_LIFECYCLE_CP_URL="https://$VETH_NS:$CP_PORT" H2MP_LIFECYCLE_API_URL="https://$VETH_NS:$PANEL_PORT" \
  H2MP_LIFECYCLE_BOOTSTRAP="$WORK/bootstrap.out" H2MP_LIFECYCLE_SUMMARY="$SUMMARY" \
  H2MP_LIFECYCLE_NS="$NS" H2MP_LIFECYCLE_VETH_HOST="$VETH_HOST" H2MP_LIFECYCLE_VETH_NS="$VETH_NS" \
  H2MP_LIFECYCLE_CP_PORT="$CP_PORT"
python3 "$PY"
