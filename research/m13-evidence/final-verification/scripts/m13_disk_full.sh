#!/bin/bash
# M13 real disk-full behavior test on a small tmpfs with the real M13 server.
set -euo pipefail
umask 077
REPO=/mnt/d/Project/hy
EVID="$REPO/research/m13-evidence/final-verification"
SERVER_BIN="${M13_SERVER_BIN:-/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/build-a/h2mp-1.0.0-m13-linux-amd64/bin/h2mp-server}"
API="$EVID/scripts/m13_disk_full.py"
MNT=/mnt/m13-diskfull
WORK="$MNT/work"
PORT=18090
status=0
cleanup() {
  set +e
  if [ -n "${PID:-}" ]; then kill "$PID" 2>/dev/null || true; wait "$PID" 2>/dev/null || true; fi
  umount "$MNT" 2>/dev/null || true
  rmdir "$MNT" 2>/dev/null || true
  rm -rf /tmp/m13-diskfull-logs 2>/dev/null || true
}
trap cleanup EXIT
if [ "$(id -u)" != "0" ]; then echo "must run as root for tmpfs mount" >&2; exit 1; fi
mkdir -p "$MNT"
mount -t tmpfs -o size=12M tmpfs "$MNT"
mkdir -p "$WORK/backups"
chmod 700 "$WORK" "$WORK/backups"
: > "$EVID/disk-full.log"
exec > >(tee "$EVID/disk-full.log") 2>&1
echo "===== M13 disk-full behavior test (tmpfs 12M) ====="
echo "server binary: $SERVER_BIN"
"$SERVER_BIN" keygen --path "$WORK/master.key" >/dev/null
chmod 600 "$WORK/master.key"
"$SERVER_BIN" bootstrap --db "$WORK/h2mp.db" --master-key "$WORK/master.key" > "$WORK/bootstrap.out" 2> "$WORK/bootstrap.err"
chmod 600 "$WORK/bootstrap.out"
grep -q '^one_time_password:' "$WORK/bootstrap.out" || { cat "$WORK/bootstrap.err" >&2; exit 1; }
"$SERVER_BIN" serve --listen "127.0.0.1:$PORT" --db "$WORK/h2mp.db" --master-key "$WORK/master.key" > "$WORK/server.log" 2>&1 &
PID=$!
for i in $(seq 1 80); do
  if curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.25
done
curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null || { cat "$WORK/server.log" >&2; exit 1; }
echo "PASS: real server started on tmpfs-backed SQLite DB"
python3 "$API" "http://127.0.0.1:$PORT" "$WORK" "$MNT/filler.bin"
# Backup-specific disk-full test: mount a tiny filesystem over the backup dir.
umount "$WORK/backups" 2>/dev/null || true
mount -t tmpfs -o size=256K tmpfs "$WORK/backups"
python3 "$EVID/scripts/m13_disk_fail_backup.py" "http://127.0.0.1:$PORT" "$WORK/backups"
umount "$WORK/backups"
# Restart server after disk-full to prove WAL/database recoverable.
kill -TERM "$PID"
wait "$PID" || true
PID=""
"$SERVER_BIN" serve --listen "127.0.0.1:$PORT" --db "$WORK/h2mp.db" --master-key "$WORK/master.key" > "$WORK/server-restart.log" 2>&1 &
PID=$!
for i in $(seq 1 80); do
  if curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.25
done
curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null || { cat "$WORK/server-restart.log" >&2; exit 1; }
python3 - "$WORK/h2mp.db" <<'PY'
import sqlite3,sys
con=sqlite3.connect(sys.argv[1])
assert con.execute("PRAGMA integrity_check").fetchone()[0]=="ok"
print("PASS: SQLite integrity_check ok after disk-full and server restart")
PY
echo "M13 DISK-FULL BEHAVIOR: PASS"
