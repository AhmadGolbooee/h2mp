#!/usr/bin/env bash
# Real PostgreSQL 16.2 Mode B regression suite for M12 final verification.
set -euo pipefail
umask 077

REPO=/mnt/d/Project/hy
PG_SERVER_BIN=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable/pg/bin
PG_CLIENT_BIN=/usr/lib/postgresql/16/bin
export PATH="/opt/go/bin:$PG_CLIENT_BIN:$PG_SERVER_BIN:$PATH"
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
ROOT=/tmp/h2mp-m12-pg-suite
PORT=55443

rm -rf "$ROOT"
mkdir -p "$ROOT/socket"
chmod 0700 "$ROOT" "$ROOT/socket"
cleanup() {
  set +e
  if [[ -d "$ROOT/pgdata" ]]; then "$PG_SERVER_BIN/pg_ctl" -D "$ROOT/pgdata" -m fast -w -t 20 stop >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT

"$PG_SERVER_BIN/initdb" -D "$ROOT/pgdata" -U x --auth=trust --no-locale -E UTF8 >/dev/null
cat >> "$ROOT/pgdata/postgresql.conf" <<EOF
listen_addresses = '127.0.0.1'
port = $PORT
unix_socket_directories = '$ROOT/socket'
EOF
"$PG_SERVER_BIN/pg_ctl" -D "$ROOT/pgdata" -l "$ROOT/postgres.log" -w -t 60 start >/dev/null
export H2MP_TEST_POSTGRES_DSN="postgres://x@127.0.0.1:$PORT/postgres?sslmode=disable"
cd "$REPO/implementation"
go test -count=1 ./internal/store/postgres
