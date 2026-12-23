#!/usr/bin/env bash
# Final M12 regression of the real multi-process two-Agent/PostgreSQL/authd
# outage/reconnect/TTL/accounting/revocation harness using final source binaries.
set -euo pipefail
umask 077

REPO=/mnt/d/Project/hy
PG_SERVER_BIN=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable/pg/bin
PG_CLIENT_BIN=/usr/lib/postgresql/16/bin
export PATH="/opt/go/bin:$PG_CLIENT_BIN:$PG_SERVER_BIN:$PATH"
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
ROOT=/tmp/h2mp-m13-resilience-final
BIN=/tmp/h2mp-m13-final-bin
PORT=55442

rm -rf "$ROOT" "$BIN"
mkdir -p "$ROOT/socket" "$ROOT/logs" "$BIN"
chmod 0700 "$ROOT" "$ROOT/socket" "$ROOT/logs"

for pair in "server:./cmd/h2mp-server" "agent:./cmd/h2mp-agent" "authd:./cmd/h2mp-authd"; do
  name="${pair%%:*}"
  pkg="${pair#*:}"
  (cd "$REPO/implementation" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -o "$BIN/h2mp-$name-linux" "$pkg")
done
chmod 0755 "$BIN"/h2mp-*-linux

cleanup() {
  set +e
  if [[ -d "$ROOT/pgdata" ]]; then "$PG_SERVER_BIN/pg_ctl" -D "$ROOT/pgdata" -m immediate stop >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT

"$PG_SERVER_BIN/initdb" -D "$ROOT/pgdata" -U x --auth=trust --no-locale -E UTF8 >/dev/null
cat >> "$ROOT/pgdata/postgresql.conf" <<EOF
listen_addresses = '127.0.0.1'
port = $PORT
unix_socket_directories = '$ROOT/socket'
EOF
"$PG_SERVER_BIN/pg_ctl" -D "$ROOT/pgdata" -l "$ROOT/postgres.log" -w -t 60 start >/dev/null
"$PG_CLIENT_BIN/psql" -h "$ROOT/socket" -p "$PORT" -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE h2mp_resilience" >/dev/null
printf 'host=%s port=%d user=x dbname=h2mp_resilience sslmode=disable\n' "$ROOT/socket" "$PORT" > "$ROOT/db.dsn"
chmod 0600 "$ROOT/db.dsn"

export H2MP_RESILIENCE_ROOT="$ROOT"
export H2MP_RESILIENCE_LOG_DIR="$ROOT/logs"
export H2MP_PG_SOCKET="$ROOT/socket"
export H2MP_PG_PORT="$PORT"
export H2MP_PG_CLIENT_BIN="$PG_CLIENT_BIN"
export H2MP_BIN_DIR="$BIN"
export H2MP_RESILIENCE_SUMMARY="/mnt/d/Project/hy/research/final-closure-evidence/m12-live/resilience-summary.json"
python3 "/mnt/d/Project/hy/research/m13-evidence/final-verification/scripts/m13_resilience.py"
