#!/usr/bin/env bash
set -euo pipefail
umask 077
REPO=/mnt/d/Project/hy
PG_SERVER_BIN=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable/pg/bin
PG_CLIENT_ROOT=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgclient/root
PG_CLIENT_BIN="$PG_CLIENT_ROOT/usr/lib/postgresql/16/bin"
export LD_LIBRARY_PATH="$PG_CLIENT_ROOT/usr/lib/x86_64-linux-gnu"
export PATH="$PG_CLIENT_BIN:$PATH"
ROOT=/tmp/h2mp-m12-resilience
PORT=55442
rm -rf "$ROOT"
mkdir -p "$ROOT/socket"
chmod 0700 "$ROOT" "$ROOT/socket"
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
psql -h "$ROOT/socket" -p "$PORT" -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE h2mp_resilience" >/dev/null
printf 'host=%s port=%d user=x dbname=h2mp_resilience sslmode=disable\n' "$ROOT/socket" "$PORT" > "$ROOT/db.dsn"
chmod 0600 "$ROOT/db.dsn"
export H2MP_RESILIENCE_ROOT="$ROOT"
export H2MP_RESILIENCE_LOG_DIR="/mnt/c/Users/X/AppData/Local/Temp/opencode/m12-resilience-logs"
export H2MP_PG_SOCKET="$ROOT/socket"
export H2MP_PG_PORT="$PORT"
export H2MP_PG_CLIENT_BIN="$PG_CLIENT_BIN"
export H2MP_BIN_DIR="$REPO/implementation/dist"
export H2MP_RESILIENCE_SUMMARY="/mnt/d/Project/hy/research/m12-evidence/closure/resilience-summary.json"
python3 "$REPO/research/m12-evidence/closure/m12_resilience.py"
