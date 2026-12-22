#!/usr/bin/env bash
# Isolated PostgreSQL 16.2 backup/restore and WAL PITR verification for M12 closure.
# Runs in WSL2 as a non-root user against disposable local data directories only.
set -euo pipefail
umask 077

REPO=/mnt/d/Project/hy
PG_SERVER_BIN=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable/pg/bin
PG_CLIENT_ROOT=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgclient/root
PG_CLIENT_BIN="$PG_CLIENT_ROOT/usr/lib/postgresql/16/bin"
export LD_LIBRARY_PATH="$PG_CLIENT_ROOT/usr/lib/x86_64-linux-gnu"
export PATH="$PG_CLIENT_BIN:$PATH"
H2MP_SERVER="$REPO/implementation/dist/h2mp-server-linux"
SCRIPT="$REPO/scripts/pg-backup.sh"
ROOT=/tmp/h2mp-pg-closure
PORT=55432
PITR_PORT=55433
LOG="$ROOT/closure.log"

rm -rf "$ROOT"
mkdir -p "$ROOT/socket" "$ROOT/wal_archive" "$ROOT/backups"
chmod 0700 "$ROOT" "$ROOT/socket" "$ROOT/wal_archive" "$ROOT/backups"
chmod +x "$H2MP_SERVER" "$SCRIPT"
: > "$LOG"
exec > >(tee -a "$LOG") 2>&1

log() { printf '[pg-closure] %s\n' "$*"; }
fail() { printf '[pg-closure] FAIL: %s\n' "$*" >&2; exit 1; }
psql_src() { psql --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -h "$ROOT/socket" -p "$PORT" -d h2mp_src "$@"; }

cleanup() {
  set +e
  if [[ -n "${PITR_DATA:-}" && -d "$PITR_DATA" ]]; then
    "$PG_SERVER_BIN/pg_ctl" -D "$PITR_DATA" -m immediate stop >/dev/null 2>&1 || true
  fi
  if [[ -d "$ROOT/data" ]]; then
    "$PG_SERVER_BIN/pg_ctl" -D "$ROOT/data" -m fast -w -t 30 stop >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

log "PostgreSQL server: $("$PG_SERVER_BIN/postgres" --version)"
log "pg_dump client: $(pg_dump --version)"
log "initdb portable cluster"
"$PG_SERVER_BIN/initdb" -D "$ROOT/data" -U x --auth=trust --no-locale -E UTF8 >/dev/null
cat >> "$ROOT/data/postgresql.conf" <<EOF
listen_addresses = '127.0.0.1'
port = $PORT
unix_socket_directories = '$ROOT/socket'
wal_level = replica
archive_mode = on
archive_command = 'cp "%p" "$ROOT/wal_archive/%f"'
max_wal_senders = 4
logging_collector = off
EOF
"$PG_SERVER_BIN/pg_ctl" -D "$ROOT/data" -l "$ROOT/postgres.log" -w -t 60 start >/dev/null
psql -h "$ROOT/socket" -p "$PORT" -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE h2mp_src" >/dev/null
psql -h "$ROOT/socket" -p "$PORT" -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE h2mp_restore" >/dev/null
printf 'host=%s port=%d user=x dbname=h2mp_src sslmode=disable\n' "$ROOT/socket" "$PORT" > "$ROOT/src.dsn"
printf 'host=%s port=%d user=x dbname=h2mp_restore sslmode=disable\n' "$ROOT/socket" "$PORT" > "$ROOT/restore.dsn"
chmod 0600 "$ROOT/src.dsn" "$ROOT/restore.dsn"

log "bootstrap real H2MP PostgreSQL schema v11"
"$H2MP_SERVER" keygen --path "$ROOT/master.key" >/dev/null
"$H2MP_SERVER" bootstrap --db-driver postgres --postgres-dsn-file "$ROOT/src.dsn" --master-key "$ROOT/master.key" > "$ROOT/bootstrap-secret.txt" 2> "$ROOT/bootstrap.err" || { cat "$ROOT/bootstrap.err" >&2; fail "bootstrap failed"; }
rm -f "$ROOT/bootstrap-secret.txt"
schema=$(psql_src -c "SELECT COALESCE(MAX(version),0) FROM schema_migrations")
[[ "$schema" == "11" ]] || fail "source schema=$schema want 11"
psql_src -c "CREATE TABLE closure_backup (id integer PRIMARY KEY, note text NOT NULL)" >/dev/null
psql_src -c "INSERT INTO closure_backup VALUES (1, 'baseline-before-backup')" >/dev/null
psql_src -c "CREATE TABLE closure_pitr (id integer PRIMARY KEY, note text NOT NULL)" >/dev/null
psql_src -c "INSERT INTO closure_pitr VALUES (0, 'base-row')" >/dev/null

export PG_RECOVERY_KEY="$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')"
log "1) pg_dump + encrypted archive + verify"
backup_json=$("$SCRIPT" backup --dsn-file "$ROOT/src.dsn" --backup-dir "$ROOT/backups" --recovery-key-env PG_RECOVERY_KEY --h2mp-server "$H2MP_SERVER" --pg-bin "$PG_CLIENT_BIN" --backup-id pg-closure-0001 --platform-version 1.0.0-m12)
printf '%s\n' "$backup_json" > "$ROOT/backup-meta.json"
archive="$ROOT/backups/pg-closure-0001.h2mpbak"
[[ -s "$archive" ]] || fail "backup archive missing"
[[ "$(stat -c '%a' "$archive")" == "600" ]] || fail "backup archive mode is not 0600"
[[ "$(stat -c '%a' "$ROOT/backups")" == "700" ]] || fail "backup directory mode is not 0700"
verify_json=$("$SCRIPT" verify --archive "$archive" --recovery-key-env PG_RECOVERY_KEY --h2mp-server "$H2MP_SERVER" --pg-bin "$PG_CLIENT_BIN")
printf '%s\n' "$verify_json" > "$ROOT/verify-meta.json"
log "verify PASS: $(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print("pg_major=%s schema=%s" % (d["pg_server_major"], d["schema_version"]))' "$ROOT/verify-meta.json")"
# Wrong key and tamper must fail closed.
if PG_RECOVERY_KEY=wrong-recovery-key-000 "$SCRIPT" verify --archive "$archive" --recovery-key-env PG_RECOVERY_KEY --h2mp-server "$H2MP_SERVER" --pg-bin "$PG_CLIENT_BIN" >/dev/null 2>&1; then
  fail "wrong recovery key verified archive"
fi
cp "$archive" "$ROOT/backups/tampered.h2mpbak"
python3 - "$ROOT/backups/tampered.h2mpbak" <<'PY'
import sys
p=sys.argv[1]
b=bytearray(open(p,'rb').read())
b[-1]^=0xff
open(p,'wb').write(b)
PY
if "$SCRIPT" verify --archive "$ROOT/backups/tampered.h2mpbak" --recovery-key-env PG_RECOVERY_KEY --h2mp-server "$H2MP_SERVER" --pg-bin "$PG_CLIENT_BIN" >/dev/null 2>&1; then
  fail "tampered archive verified"
fi
log "negative archive checks PASS (wrong key and tamper rejected)"

log "2) transactional restore into fresh isolated database + data verification"
psql_src -c "INSERT INTO closure_backup VALUES (2, 'after-backup-must-not-restore')" >/dev/null
restore_json=$("$SCRIPT" restore --archive "$archive" --target-dsn-file "$ROOT/restore.dsn" --recovery-key-env PG_RECOVERY_KEY --h2mp-server "$H2MP_SERVER" --pg-bin "$PG_CLIENT_BIN" --confirm "RESTORE $(basename "$archive")")
printf '%s\n' "$restore_json" > "$ROOT/restore-meta.json"
restored_schema=$(psql -h "$ROOT/socket" -p "$PORT" -d h2mp_restore -AtqX -c "SELECT COALESCE(MAX(version),0) FROM schema_migrations")
[[ "$restored_schema" == "11" ]] || fail "restored schema=$restored_schema want 11"
rows=$(psql -h "$ROOT/socket" -p "$PORT" -d h2mp_restore -AtqX -c "SELECT string_agg(id::text || ':' || note, ',' ORDER BY id) FROM closure_backup")
[[ "$rows" == "1:baseline-before-backup" ]] || fail "restored marker rows=$rows"
tables=$(psql -h "$ROOT/socket" -p "$PORT" -d h2mp_restore -AtqX -c "SELECT count(*) FROM pg_tables WHERE schemaname='public'")
log "restore PASS: schema=$restored_schema marker=$rows public_tables=$tables"
# Restore into non-empty target must be refused without --allow-existing.
if "$SCRIPT" restore --archive "$archive" --target-dsn-file "$ROOT/restore.dsn" --recovery-key-env PG_RECOVERY_KEY --h2mp-server "$H2MP_SERVER" --pg-bin "$PG_CLIENT_BIN" --confirm "RESTORE $(basename "$archive")" >/dev/null 2>&1; then
  fail "restore into non-empty database was accepted"
fi

log "3) archive_mode base backup + WAL PITR to selected recovery time"
base_out=$("$SCRIPT" base-backup --dsn-file "$ROOT/src.dsn" --out-dir "$ROOT/base" --pg-bin "$PG_CLIENT_BIN" --pg-server-bin "$PG_SERVER_BIN")
[[ -f "$ROOT/base/base.tar.gz" ]] || fail "base backup missing base.tar.gz"
psql_src -c "INSERT INTO closure_pitr VALUES (1, 'before-target')" >/dev/null
target_time=$(psql_src -c "SELECT to_char(clock_timestamp() + interval '2 seconds', 'YYYY-MM-DD HH24:MI:SS.US')")
sleep 3
psql_src -c "INSERT INTO closure_pitr VALUES (2, 'after-target')" >/dev/null
wal=$(psql_src -c "SELECT pg_walfile_name(pg_switch_wal())")
for _ in $(seq 1 30); do
  [[ -f "$ROOT/wal_archive/$wal" ]] && break
  sleep 0.5
done
[[ -f "$ROOT/wal_archive/$wal" ]] || fail "WAL file $wal was not archived"
log "PITR target_time=$target_time archived_wal=$wal archive_files=$(find "$ROOT/wal_archive" -type f | wc -l)"
PITR_DATA="$ROOT/pitr-data"
pitr_json=$("$SCRIPT" pitr-restore --base-dir "$ROOT/base" --wal-archive "$ROOT/wal_archive" --target-time "$target_time" --data-dir "$PITR_DATA" --port "$PITR_PORT" --socket-dir "$ROOT/pitr-socket" --pg-bin "$PG_CLIENT_BIN" --pg-server-bin "$PG_SERVER_BIN" --confirm "PITR RESTORE $PITR_DATA" --keep-running)
printf '%s\n' "$pitr_json" > "$ROOT/pitr-meta.json"
pitr_rows=$(psql --no-psqlrc -AtqX -h "$ROOT/pitr-socket" -p "$PITR_PORT" -d h2mp_src -c "SELECT string_agg(id::text || ':' || note, ',' ORDER BY id) FROM closure_pitr")
[[ "$pitr_rows" == "0:base-row,1:before-target" ]] || fail "PITR recovered rows=$pitr_rows (want base+1 only)"
in_recovery=$(psql --no-psqlrc -AtqX -h "$ROOT/pitr-socket" -p "$PITR_PORT" -d h2mp_src -c "SELECT pg_is_in_recovery()")
[[ "$in_recovery" == "f" ]] || fail "PITR server did not promote"
"$PG_SERVER_BIN/pg_ctl" -D "$PITR_DATA" -m fast -w -t 60 stop >/dev/null
unset PITR_DATA
log "PITR PASS: promoted, rows=$pitr_rows (post-target row excluded)"

# Test PITR failure handling: missing WAL/base must fail, never claim success.
if "$SCRIPT" pitr-restore --base-dir "$ROOT/base" --wal-archive "$ROOT/empty-wal" --target-time "$target_time" --data-dir "$ROOT/pitr-bad" --port 55434 --socket-dir "$ROOT/pitr-bad-socket" --pg-bin "$PG_CLIENT_BIN" --pg-server-bin "$PG_SERVER_BIN" --confirm "PITR RESTORE $ROOT/pitr-bad" >/dev/null 2>&1; then
  fail "PITR with missing archive succeeded"
fi
unset PG_RECOVERY_KEY
log "ALL POSTGRESQL BACKUP/RESTORE/PITR CHECKS PASSED"
