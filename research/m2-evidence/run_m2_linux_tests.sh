#!/usr/bin/env bash
set -u
BASE=/mnt/d/Project/hy/implementation/dist
PG=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable/pg/bin
RC=0

echo "=== Linux SQLite tests (M2 contracts + POSIX mode checks) ==="
"$BASE/sqlite.test" -test.v -test.count=1 || RC=1

echo "=== Linux crypto tests (M2 Argon2id/TOTP/token + POSIX master key checks) ==="
"$BASE/crypto.test" -test.v -test.count=1 || RC=1

echo "=== Linux PostgreSQL integration tests (portable PostgreSQL 16.2 in WSL) ==="
D=$(mktemp -d /tmp/h2mp-m2-pg-XXXXXX)
mkdir -p "$D/data" "$D/sock"
if ! "$PG/initdb" -D "$D/data" -U h2mp --auth=trust --no-locale --encoding=UTF8 >"$D/init.log" 2>&1; then
  cat "$D/init.log"
  rm -rf "$D"
  exit 1
fi
PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')
if ! "$PG/pg_ctl" -D "$D/data" -l "$D/pg.log" -o "-p $PORT -h 127.0.0.1 -k $D/sock" -w -t 30 start >"$D/start.log" 2>&1; then
  cat "$D/start.log"
  cat "$D/pg.log"
  rm -rf "$D"
  exit 1
fi
H2MP_TEST_POSTGRES_DSN="postgres://h2mp@127.0.0.1:$PORT/postgres?sslmode=disable" "$BASE/postgres.test" -test.v -test.count=1 || RC=1
"$PG/pg_ctl" -D "$D/data" -m fast stop >/dev/null 2>&1 || true
if [ "$RC" -ne 0 ]; then
  echo "--- postgres log tail ---"
  tail -n 80 "$D/pg.log"
fi
rm -rf "$D"
echo "LINUX_TEST_RC=$RC"
exit "$RC"
