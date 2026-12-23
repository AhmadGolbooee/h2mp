#!/usr/bin/env bash
# M13 performance characterization on SQLite and real PostgreSQL 16.2.
set -euo pipefail
umask 077
REPO=/mnt/d/Project/hy
EVID="$REPO/research/m13-evidence/final-verification"
PG_SERVER_BIN=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable/pg/bin
PG_CLIENT_BIN=/usr/lib/postgresql/16/bin
export PATH="/opt/go/bin:$PG_CLIENT_BIN:$PG_SERVER_BIN:$PATH"
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
ROOT=/tmp/h2mp-m13-bench
PORT=55446
rm -rf "$ROOT"; mkdir -p "$ROOT/socket"; chmod 0700 "$ROOT" "$ROOT/socket"
cleanup() {
  set +e
  if [[ -d "$ROOT/pgdata" ]]; then "$PG_SERVER_BIN/pg_ctl" -D "$ROOT/pgdata" -m fast -w -t 20 stop >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT
cd "$REPO/implementation"
{
  echo "go=$(go version)"
  echo "cpu=$(grep -m1 'model name' /proc/cpuinfo | cut -d: -f2- | xargs)"
  echo "cpus=$(nproc)"
  echo "mem=$(free -m | awk '/Mem:/ {print $2\" MiB\"}')"
  echo "kernel=$(uname -a)"
} > "$EVID/benchmark-environment.txt"
echo "== SQLite benchmarks =="
go test -run '^$' -bench '^BenchmarkM13' -benchtime=100x -count=1 ./internal/agentremote ./internal/api | tee "$EVID/benchmark-sqlite.log"
"$PG_SERVER_BIN/initdb" -D "$ROOT/pgdata" -U x --auth=trust --no-locale -E UTF8 >/dev/null
cat >> "$ROOT/pgdata/postgresql.conf" <<EOF
listen_addresses = '127.0.0.1'
port = $PORT
unix_socket_directories = '$ROOT/socket'
EOF
"$PG_SERVER_BIN/pg_ctl" -D "$ROOT/pgdata" -l "$ROOT/postgres.log" -w -t 60 start >/dev/null
echo "== PostgreSQL 16.2 benchmarks =="
H2MP_BENCH_POSTGRES_DSN="postgres://x@127.0.0.1:$PORT/postgres?sslmode=disable" \
  go test -run '^$' -bench '^BenchmarkM13' -benchtime=100x -count=1 ./internal/agentremote ./internal/api | tee "$EVID/benchmark-postgres.log"
echo "M13 BENCHMARKS: PASS"
