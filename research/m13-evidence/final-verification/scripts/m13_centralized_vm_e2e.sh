#!/usr/bin/env bash
# Live centralized Mode B VM verification: Agent-only systemd node, isolated
# NAT-like CP network namespace with PostgreSQL 16.2, real Hysteria Core/client,
# Agent crash data-plane survival, network exposure and second independent Agent.
set -euo pipefail
umask 077

REPO=/mnt/d/Project/hy
WORK=/tmp/h2mp-m13-vm-e2e
REL=/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/agent-v1
KEYPUB=/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/keys/release-signing.pub
SERVER_BIN="/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/build-a/h2mp-1.0.0-m13-linux-amd64/bin/h2mp-server"
PG_SERVER_BIN=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable/pg/bin
PG_CLIENT_BIN=/usr/lib/postgresql/16/bin
PGLIB=/usr/lib/x86_64-linux-gnu
NS=h2mp-m13-vme2e-ns
VETH_HOST=10.210.0.1
VETH_NS=10.210.0.2
CP_PORT=18445
PANEL_PORT=18083
PG_PORT=55461
SUMMARY="/mnt/d/Project/hy/research/m13-evidence/final-verification/centralized-vm-e2e-summary.json"
PY="/mnt/d/Project/hy/research/m13-evidence/final-verification/scripts/m13_centralized_vm_e2e.py"

log() { printf '[vm-e2e] %s\n' "$*"; }
cleanup() {
  set +e
  for u in 'h2mp-instance@*.service' h2mp-agent.service h2mp-helper.service h2mp-authd.service; do
    systemctl stop "$u" 2>/dev/null || true
    systemctl disable "$u" 2>/dev/null || true
  done
  if [[ -x /usr/local/lib/h2mp/h2mp-helper ]]; then
    /usr/local/lib/h2mp/h2mp-helper uninstall --mode agent --purge-config --purge-data --remove-users --confirm-purge --json >/dev/null 2>&1 || true
  fi
  if [[ -f "$WORK/cp.pid" ]]; then kill "$(cat "$WORK/cp.pid" 2>/dev/null)" 2>/dev/null || true; fi
  if [[ -f "$WORK/agent-b.pid" ]]; then kill "$(cat "$WORK/agent-b.pid" 2>/dev/null)" 2>/dev/null || true; fi
  if [[ -d "$WORK/pgdata" ]]; then
    ip netns exec "$NS" runuser -u x -- env LD_LIBRARY_PATH="$PGLIB" PATH="$PG_CLIENT_BIN:$PG_SERVER_BIN:/usr/bin:/bin" "$PG_SERVER_BIN/pg_ctl" -D "$WORK/pgdata" -m fast -w -t 20 stop >/dev/null 2>&1 || true
  fi
  ip link del veth-h2mp-vme2e 2>/dev/null || true
  ip netns del "$NS" 2>/dev/null || true
  rm -rf "$WORK/bootstrap.out" "$WORK/cp.key" 2>/dev/null || true
}
trap cleanup EXIT

[[ -x "$SERVER_BIN" && -x "$PG_SERVER_BIN/initdb" && -x "$PG_CLIENT_BIN/psql" ]] || { echo "missing binaries" >&2; exit 1; }
if [[ -x /usr/local/lib/h2mp/h2mp-helper ]]; then /usr/local/lib/h2mp/h2mp-helper uninstall --mode agent --purge-config --purge-data --remove-users --confirm-purge --json >/dev/null 2>&1 || true; fi
for u in 'h2mp-instance@*.service' h2mp-agent.service h2mp-helper.service h2mp-authd.service; do systemctl stop "$u" 2>/dev/null || true; systemctl disable "$u" 2>/dev/null || true; done
ip link del veth-h2mp-vme2e 2>/dev/null || true
ip netns del "$NS" 2>/dev/null || true
rm -rf "$WORK"
mkdir -p "$WORK/releases/v1" "$WORK/cp" "$WORK/pgdata" "$WORK/node-b"
chmod 0700 "$WORK"
chown -R x:x "$WORK"
tar -xzf "$REL/h2mp-agent-1.0.0-m13-linux-amd64.tar.gz" -C "$WORK/releases/v1"
V1="$WORK/releases/v1/h2mp-agent-1.0.0-m13-linux-amd64"
cp "$KEYPUB" "$WORK/release.pub"
chmod 0644 "$WORK/release.pub"
chown x:x "$WORK/release.pub"

log "create isolated CP network namespace ($VETH_HOST <-> $VETH_NS)"
ip netns add "$NS"
ip link add veth-h2mp-vme2e type veth peer name veth-cp-vme2e
ip link set veth-cp-vme2e netns "$NS"
ip addr add "$VETH_HOST/24" dev veth-h2mp-vme2e
ip link set veth-h2mp-vme2e up
ip netns exec "$NS" ip addr add "$VETH_NS/24" dev veth-cp-vme2e
ip netns exec "$NS" ip link set lo up
ip netns exec "$NS" ip link set veth-cp-vme2e up

log "start disposable PostgreSQL 16.2 inside CP namespace"
chown x:x "$WORK/pgdata"
ip netns exec "$NS" runuser -u x -- env LD_LIBRARY_PATH="$PGLIB" PATH="$PG_CLIENT_BIN:$PG_SERVER_BIN:/usr/bin:/bin" "$PG_SERVER_BIN/initdb" -D "$WORK/pgdata" -U h2mp --auth=trust --no-locale -E UTF8 >/dev/null
cat >> "$WORK/pgdata/postgresql.conf" <<EOF
listen_addresses = '127.0.0.1'
port = $PG_PORT
unix_socket_directories = '$WORK/pgdata'
logging_collector = off
EOF
ip netns exec "$NS" runuser -u x -- env LD_LIBRARY_PATH="$PGLIB" PATH="$PG_CLIENT_BIN:$PG_SERVER_BIN:/usr/bin:/bin" "$PG_SERVER_BIN/pg_ctl" -D "$WORK/pgdata" -l "$WORK/postgres.log" -w -t 60 start >/dev/null
ip netns exec "$NS" runuser -u x -- env LD_LIBRARY_PATH="$PGLIB" PATH="$PG_CLIENT_BIN:$PG_SERVER_BIN:/usr/bin:/bin" "$PG_CLIENT_BIN/psql" --no-psqlrc -AtqX -h 127.0.0.1 -p "$PG_PORT" -U h2mp -d postgres -c 'CREATE DATABASE h2mp_e2e' >/dev/null
printf 'postgres://h2mp@127.0.0.1:%d/h2mp_e2e?sslmode=disable\n' "$PG_PORT" > "$WORK/cp/pg.dsn"
chmod 0600 "$WORK/cp/pg.dsn"
chown x:x "$WORK/cp/pg.dsn"
log "PostgreSQL 16.2 ready inside namespace"

openssl req -x509 -newkey rsa:2048 -nodes -keyout "$WORK/cp.key" -out "$WORK/cp.crt" -days 2 \
  -subj "/CN=$VETH_NS" -addext "subjectAltName=IP:$VETH_NS,DNS:localhost" >/dev/null 2>&1
chmod 0600 "$WORK/cp.key"; chmod 0644 "$WORK/cp.crt"; chown x:x "$WORK/cp.key" "$WORK/cp.crt"
cp "$WORK/cp.crt" "$WORK/cp-ca.pem"; chmod 0644 "$WORK/cp-ca.pem"; chown x:x "$WORK/cp-ca.pem"
chown x:x "$WORK/cp"

log "bootstrap and start PostgreSQL-backed Control Plane inside namespace"
ip netns exec "$NS" runuser -u x -- "$SERVER_BIN" keygen --path "$WORK/cp/master.key" >/dev/null
ip netns exec "$NS" runuser -u x -- "$SERVER_BIN" bootstrap --db-driver postgres --postgres-dsn-file "$WORK/cp/pg.dsn" --master-key "$WORK/cp/master.key" > "$WORK/bootstrap.out" 2> "$WORK/bootstrap.err"
chmod 0600 "$WORK/bootstrap.out"
grep -q '^one_time_password:' "$WORK/bootstrap.out" || { cat "$WORK/bootstrap.err" >&2; exit 1; }
ip netns exec "$NS" runuser -u x -- bash -c "echo \$\$ > '$WORK/cp.pid'; exec '$SERVER_BIN' serve --listen '$VETH_NS:$PANEL_PORT' --tls-cert '$WORK/cp.crt' --tls-key '$WORK/cp.key' --db-driver postgres --postgres-dsn-file '$WORK/cp/pg.dsn' --master-key '$WORK/cp/master.key' --agent-listen '$VETH_NS:$CP_PORT' --agent-ca-dir '$WORK/cp/agent-ca' --log-level info" > "$WORK/cp.log" 2>&1 &
for i in $(seq 1 120); do
  if curl -fsS --cacert "$WORK/cp.crt" "https://$VETH_NS:$PANEL_PORT/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.25
done
curl -fsS --cacert "$WORK/cp.crt" "https://$VETH_NS:$PANEL_PORT/healthz" >/dev/null || { cat "$WORK/cp.log" >&2; exit 1; }
log "Control Plane + PostgreSQL ready in isolated namespace"

export H2MP_VME2E_WORK="$WORK" H2MP_VME2E_V1="$V1" H2MP_VME2E_PUB="$WORK/release.pub" \
  H2MP_VME2E_CP_CA="$WORK/cp-ca.pem" H2MP_VME2E_CP_URL="https://$VETH_NS:$CP_PORT" \
  H2MP_VME2E_API_URL="https://$VETH_NS:$PANEL_PORT" H2MP_VME2E_BOOTSTRAP="$WORK/bootstrap.out" \
  H2MP_VME2E_SUMMARY="$SUMMARY" H2MP_VME2E_NS="$NS" H2MP_VME2E_VETH_HOST="$VETH_HOST" \
  H2MP_VME2E_VETH_NS="$VETH_NS" H2MP_VME2E_CP_PORT="$CP_PORT" \
  H2MP_VME2E_PG_BIN="$PG_CLIENT_BIN" H2MP_VME2E_PG_LIB="$PGLIB" H2MP_VME2E_PG_PORT="$PG_PORT"
python3 "$PY"
