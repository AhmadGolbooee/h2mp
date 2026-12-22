#!/usr/bin/env bash
# H2MP PostgreSQL backup, verification, restore and PITR operational wrapper.
# Requires external PostgreSQL client/server tools (pg_dump, pg_restore, psql,
# pg_basebackup, pg_ctl). DSNs are read from 0600 files and never printed or
# placed in process arguments; recovery keys are supplied via an env var name.
set -euo pipefail
umask 077

log() { printf '[h2mp-pg] %s\n' "$*" >&2; }
die() { printf '[h2mp-pg] ERROR: %s\n' "$*" >&2; exit 1; }
require_recovery_env() {
  [[ "$RECOVERY_ENV" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]] || die "invalid recovery key environment variable name"
  local value=""
  eval "value=\${$RECOVERY_ENV-}"
  [[ -n "$value" ]] || die "environment variable $RECOVERY_ENV is empty or unset"
  unset value
}
need_cmd() {
  local name="$1" dir="${2:-}" p
  if [[ -n "$dir" && -x "$dir/$name" ]]; then return 0; fi
  p=$(command -v "$name" 2>/dev/null || true)
  [[ -n "$p" && -x "$p" ]] || die "required PostgreSQL tool missing: $name"
}

WORK_DIR=""
cleanup() {
  if [[ -n "${WORK_DIR:-}" && -d "$WORK_DIR" ]]; then rm -rf -- "$WORK_DIR"; fi
  WORK_DIR=""
}
trap cleanup EXIT

check_secret_file() {
  local path="$1" label="$2"
  [[ -f "$path" && ! -L "$path" && -r "$path" ]] || die "$label must be a regular readable non-symlink file"
  local mode
  mode=$(stat -c '%a' "$path")
  if (( (8#$mode & 8#077) != 0 )); then
    die "$label mode must not grant group/world access (use 0600)"
  fi
}

# Convert a URI or keyword DSN file into a temporary 0600 libpq service file
# so no password/DSN appears in argv or logs.
make_service_file() {
  local dsn_file="$1" out_file="$2"
  python3 - "$dsn_file" "$out_file" <<'PY'
import shlex, sys
from pathlib import Path
from urllib.parse import urlparse, parse_qsl, unquote

src = Path(sys.argv[1]).read_text(encoding="utf-8").strip()
out = Path(sys.argv[2])
params = {}
if src.startswith("postgres://") or src.startswith("postgresql://"):
    u = urlparse(src)
    if u.hostname: params["host"] = u.hostname
    if u.port: params["port"] = str(u.port)
    if u.username: params["user"] = unquote(u.username)
    if u.password: params["password"] = unquote(u.password)
    db = unquote((u.path or "").lstrip("/"))
    if db: params["dbname"] = db
    for k, v in parse_qsl(u.query):
        params[k] = v
else:
    for token in shlex.split(src):
        if "=" not in token:
            raise SystemExit("DSN must be a PostgreSQL URI or keyword=value string")
        k, v = token.split("=", 1)
        if not k:
            raise SystemExit("invalid DSN keyword")
        params[k.strip()] = v.strip().strip("'")
if not params.get("dbname") and not params.get("service"):
    raise SystemExit("DSN must select a database")
if any(any(c in v for c in "\r\n\x00") for v in params.values()):
    raise SystemExit("DSN contains invalid control characters")
lines = ["[h2mp]"]
for k, v in params.items():
    if not k.replace("_", "").isalnum():
        raise SystemExit("invalid DSN keyword")
    lines.append(f"{k}={v}")
out.write_text("\n".join(lines) + "\n", encoding="utf-8")
out.chmod(0o600)
PY
}

set_pg_env() {
  export PGSERVICEFILE="$1"
  export PGSERVICE=h2mp
  unset PGPASSWORD PGDATABASE PGHOST PGPORT PGUSER || true
}

query_scalar() {
  local sql="$1"
  psql --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -c "$sql"
}

safe_json_field() {
  python3 - "$1" <<'PY'
import json, sys
print(json.dumps(sys.argv[1]))
PY
}

parse_common() {
  # positional parser for --key value options
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --dsn-file) DSN_FILE="$2"; shift 2 ;;
      --target-dsn-file) TARGET_DSN_FILE="$2"; shift 2 ;;
      --backup-dir) BACKUP_DIR="$2"; shift 2 ;;
      --archive) ARCHIVE="$2"; shift 2 ;;
      --backup-id) BACKUP_ID="$2"; shift 2 ;;
      --recovery-key-env) RECOVERY_ENV="$2"; shift 2 ;;
      --pg-bin) PG_BIN="$2"; shift 2 ;;
      --pg-server-bin) PG_SERVER_BIN="$2"; shift 2 ;;
      --h2mp-server) H2MP_SERVER="$2"; shift 2 ;;
      --platform-version) PLATFORM_VERSION="$2"; shift 2 ;;
      --platform-schema-version) PLATFORM_SCHEMA_VERSION="$2"; shift 2 ;;
      --confirm) CONFIRM="$2"; shift 2 ;;
      --allow-existing) ALLOW_EXISTING=1; shift ;;
      --base-dir) BASE_DIR="$2"; shift 2 ;;
      --wal-archive) WAL_ARCHIVE="$2"; shift 2 ;;
      --target-time) TARGET_TIME="$2"; shift 2 ;;
      --data-dir) DATA_DIR="$2"; shift 2 ;;
      --port) PORT="$2"; shift 2 ;;
      --socket-dir) SOCKET_DIR="$2"; shift 2 ;;
      --keep-running) KEEP_RUNNING=1; shift ;;
      --out-dir) OUT_DIR="$2"; shift 2 ;;
      -h|--help) usage; exit 0 ;;
      *) die "unknown option: $1" ;;
    esac
  done
}

usage() {
  cat <<'EOF'
Usage:
  pg-backup.sh backup --dsn-file FILE --backup-dir DIR --recovery-key-env VAR --h2mp-server BIN [--pg-bin DIR] [--backup-id ID] [--platform-version V]
  pg-backup.sh verify --archive FILE --recovery-key-env VAR --h2mp-server BIN [--pg-bin DIR]
  pg-backup.sh restore --archive FILE --target-dsn-file FILE --recovery-key-env VAR --h2mp-server BIN --confirm "RESTORE <archive-basename>" [--pg-bin DIR] [--platform-schema-version N] [--allow-existing]
  pg-backup.sh base-backup --dsn-file FILE --out-dir DIR [--pg-bin DIR] [--pg-server-bin DIR]
  pg-backup.sh pitr-restore --base-dir DIR --wal-archive DIR --target-time RFC3339 --data-dir DIR --port N --socket-dir DIR [--pg-bin DIR] [--pg-server-bin DIR] [--confirm "PITR RESTORE <data-dir>"] [--keep-running]
EOF
}

cmd="${1:-}"
[[ -n "$cmd" ]] || { usage; exit 2; }
shift

DSN_FILE=""; TARGET_DSN_FILE=""; BACKUP_DIR=""; ARCHIVE=""; BACKUP_ID=""; RECOVERY_ENV=""
PG_BIN=""; PG_SERVER_BIN=""; H2MP_SERVER="${H2MP_SERVER:-}"; PLATFORM_VERSION="${H2MP_PLATFORM_VERSION:-m12}"
PLATFORM_SCHEMA_VERSION="${H2MP_SCHEMA_VERSION:-11}"; CONFIRM=""; ALLOW_EXISTING=0; BASE_DIR=""
WAL_ARCHIVE=""; TARGET_TIME=""; DATA_DIR=""; PORT=""; SOCKET_DIR=""; KEEP_RUNNING=0; OUT_DIR=""
parse_common "$@"

tool() {
  local name="$1"
  if [[ -n "$PG_BIN" && -x "$PG_BIN/$name" ]]; then printf '%s\n' "$PG_BIN/$name"; return 0; fi
  command -v "$name" 2>/dev/null || die "required PostgreSQL tool missing: $name"
}
server_tool() {
  local name="$1"
  if [[ -n "$PG_SERVER_BIN" && -x "$PG_SERVER_BIN/$name" ]]; then printf '%s\n' "$PG_SERVER_BIN/$name"; return 0; fi
  if [[ -n "$PG_BIN" && -x "$PG_BIN/$name" ]]; then printf '%s\n' "$PG_BIN/$name"; return 0; fi
  command -v "$name" 2>/dev/null || die "required PostgreSQL server tool missing: $name"
}
new_workdir() {
  WORK_DIR=$(mktemp -d "${TMPDIR:-/tmp}/h2mp-pg.XXXXXX")
  chmod 0700 "$WORK_DIR"
}

case "$cmd" in
  backup)
    [[ -n "$DSN_FILE" && -n "$BACKUP_DIR" && -n "$RECOVERY_ENV" && -n "$H2MP_SERVER" ]] || die "backup requires --dsn-file, --backup-dir, --recovery-key-env and --h2mp-server"
    require_recovery_env
    check_secret_file "$DSN_FILE" "DSN file"
    [[ -x "$H2MP_SERVER" ]] || die "h2mp-server binary not executable: $H2MP_SERVER"
    PG_DUMP=$(tool pg_dump); PG_RESTORE=$(tool pg_restore); PSQL=$(tool psql)
    need_cmd python3
    new_workdir
    svc="$WORK_DIR/service.conf"; make_service_file "$DSN_FILE" "$svc"; set_pg_env "$svc"
    mkdir -p "$BACKUP_DIR"; chmod 0700 "$BACKUP_DIR"
    [[ -d "$BACKUP_DIR" && ! -L "$BACKUP_DIR" ]] || die "backup directory is unsafe"
    server_version_num=$("$PSQL" --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -c "SHOW server_version_num")
    server_version=$("$PSQL" --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -c "SHOW server_version")
    [[ "$server_version_num" =~ ^[0-9]+$ ]] || die "could not determine PostgreSQL server version"
    pg_major=$((server_version_num / 10000))
    schema_version=$("$PSQL" --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -c "SELECT COALESCE(MAX(version),0) FROM schema_migrations" 2>/dev/null || echo 0)
    [[ "$schema_version" =~ ^[0-9]+$ ]] || schema_version=0
    dbname=$("$PSQL" --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -c "SELECT current_database()")
    dump="$WORK_DIR/dump.pgdump"
    "$PG_DUMP" --format=custom --no-owner --no-privileges --file "$dump" --dbname "service=$PGSERVICE"
    [[ -s "$dump" ]] || die "pg_dump produced no output"
    "$PG_RESTORE" --list "$dump" >/dev/null || die "pg_restore archive listing failed"
    if [[ -z "$BACKUP_ID" ]]; then
      BACKUP_ID="pg-$(date -u +%Y%m%dT%H%M%SZ)-$(python3 -c 'import secrets; print(secrets.token_hex(4))')"
    fi
    [[ "$BACKUP_ID" =~ ^[A-Za-z0-9][A-Za-z0-9._-]{7,63}$ ]] || die "invalid backup id"
    archive="$BACKUP_DIR/$BACKUP_ID.h2mpbak"
    [[ ! -e "$archive" ]] || die "backup archive already exists: refusing to overwrite"
    meta=$("$H2MP_SERVER" pg-archive encrypt --in "$dump" --out "$archive" \
      --recovery-key-env "$RECOVERY_ENV" --backup-id "$BACKUP_ID" --json \
      --pg-dump-version "$("$PG_DUMP" --version)" --pg-server-version "$server_version" \
      --pg-server-major "$pg_major" --schema-version "$schema_version" \
      --platform-version "$PLATFORM_VERSION" --source-database "$dbname")
    [[ -s "$archive" ]] || die "encrypted archive missing"
    chmod 0600 "$archive" "${archive%.h2mpbak}.meta.json" 2>/dev/null || true
    "$H2MP_SERVER" pg-archive inspect --in "$archive" --recovery-key-env "$RECOVERY_ENV" --json >/dev/null || die "backup verification after encryption failed"
    printf '%s\n' "$meta"
    log "PostgreSQL backup completed and verified: $archive"
    ;;
  verify)
    [[ -n "$ARCHIVE" && -n "$RECOVERY_ENV" && -n "$H2MP_SERVER" ]] || die "verify requires --archive, --recovery-key-env and --h2mp-server"
    require_recovery_env
    check_secret_file "$ARCHIVE" "archive"
    PG_RESTORE=$(tool pg_restore)
    new_workdir
    dump="$WORK_DIR/verify.dump"
    "$H2MP_SERVER" pg-archive decrypt --in "$ARCHIVE" --out "$dump" --recovery-key-env "$RECOVERY_ENV" --json >/dev/null || die "archive decryption/integrity verification failed"
    chmod 0600 "$dump"
    "$PG_RESTORE" --list "$dump" >/dev/null || die "decrypted dump is not a valid pg_restore archive"
    "$H2MP_SERVER" pg-archive inspect --in "$ARCHIVE" --recovery-key-env "$RECOVERY_ENV" --json
    log "PostgreSQL backup verification PASS (encrypted archive, key, checksum, pg_restore listing)"
    ;;
  restore)
    [[ -n "$ARCHIVE" && -n "$TARGET_DSN_FILE" && -n "$RECOVERY_ENV" && -n "$H2MP_SERVER" && -n "$CONFIRM" ]] || die "restore requires --archive, --target-dsn-file, --recovery-key-env, --h2mp-server and --confirm"
    require_recovery_env
    check_secret_file "$ARCHIVE" "archive"; check_secret_file "$TARGET_DSN_FILE" "target DSN file"
    expected="RESTORE $(basename "$ARCHIVE")"
    [[ "$CONFIRM" == "$expected" ]] || die "restore requires --confirm \"$expected\""
    PG_RESTORE=$(tool pg_restore); PSQL=$(tool psql)
    new_workdir
    dump="$WORK_DIR/restore.dump"
    meta_json=$("$H2MP_SERVER" pg-archive decrypt --in "$ARCHIVE" --out "$dump" --recovery-key-env "$RECOVERY_ENV" --json)
    chmod 0600 "$dump"
    "$PG_RESTORE" --list "$dump" >/dev/null || die "decrypted dump is not a valid pg_restore archive"
    svc="$WORK_DIR/target.conf"; make_service_file "$TARGET_DSN_FILE" "$svc"; set_pg_env "$svc"
    target_version_num=$("$PSQL" --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -c "SHOW server_version_num")
    target_major=$((target_version_num / 10000))
    archive_major=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["pg_server_major"])' "$meta_json")
    archive_schema=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["schema_version"])' "$meta_json")
    [[ "$archive_major" == "$target_major" ]] || die "PostgreSQL major mismatch: archive=$archive_major target=$target_major"
    if (( ALLOW_EXISTING == 0 )); then
      tables=$("$PSQL" --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -c "SELECT count(*) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema')")
      [[ "$tables" == "0" ]] || die "target database is not empty ($tables tables); use a fresh isolated database or --allow-existing"
    fi
    "$PG_RESTORE" --no-owner --no-privileges --exit-on-error --single-transaction --dbname "service=$PGSERVICE" "$dump"
    restored_schema=$("$PSQL" --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -c "SELECT COALESCE(MAX(version),0) FROM schema_migrations")
    [[ "$restored_schema" == "$archive_schema" ]] || die "restored schema version $restored_schema != archive metadata $archive_schema"
    table_count=$("$PSQL" --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -c "SELECT count(*) FROM pg_tables WHERE schemaname='public'")
    archive_sha=$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["archive_sha256"])' "$meta_json")
    python3 - "$archive_sha" "$restored_schema" "$target_major" "$table_count" <<'PY'
import json, sys
print(json.dumps({"restored": True, "verified": True, "archive_sha256": sys.argv[1], "schema_version": int(sys.argv[2]), "pg_major": int(sys.argv[3]), "public_tables": int(sys.argv[4])}))
PY
    log "PostgreSQL restore PASS (transactional restore into isolated target database verified)"
    ;;
  base-backup)
    [[ -n "$DSN_FILE" && -n "$OUT_DIR" ]] || die "base-backup requires --dsn-file and --out-dir"
    check_secret_file "$DSN_FILE" "DSN file"
    PG_BASEBACKUP=$(tool pg_basebackup); PSQL=$(tool psql)
    new_workdir
    svc="$WORK_DIR/service.conf"; make_service_file "$DSN_FILE" "$svc"; set_pg_env "$svc"
    archive_mode=$("$PSQL" --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -c "SHOW archive_mode")
    [[ "$archive_mode" == "on" || "$archive_mode" == "always" ]] || die "PostgreSQL archive_mode must be on for PITR base backups"
    [[ ! -e "$OUT_DIR" ]] || die "base backup output directory already exists"
    mkdir -p "$OUT_DIR"; chmod 0700 "$OUT_DIR"
    "$PG_BASEBACKUP" --pgdata "$OUT_DIR" --format=tar --gzip --wal-method=none --checkpoint=fast --label=h2mp-pitr --dbname "service=$PGSERVICE"
    chmod -R go-rwx "$OUT_DIR"
    ls -1 "$OUT_DIR"
    log "PostgreSQL base backup completed with archive_mode=on"
    ;;
  pitr-restore)
    [[ -n "$BASE_DIR" && -n "$WAL_ARCHIVE" && -n "$TARGET_TIME" && -n "$DATA_DIR" && -n "$PORT" && -n "$SOCKET_DIR" ]] || die "pitr-restore requires --base-dir, --wal-archive, --target-time, --data-dir, --port and --socket-dir"
    expected="PITR RESTORE $DATA_DIR"
    [[ "$CONFIRM" == "$expected" ]] || die "pitr-restore requires --confirm \"$expected\""
    [[ "$PORT" =~ ^[0-9]+$ ]] && (( PORT >= 1024 && PORT <= 65535 )) || die "invalid port"
    [[ -f "$BASE_DIR/base.tar.gz" ]] || die "base backup base.tar.gz missing"
    [[ -d "$WAL_ARCHIVE" && -r "$WAL_ARCHIVE" ]] || die "WAL archive directory missing"
    [[ ! -e "$DATA_DIR" ]] || die "PITR data directory already exists; refusing to overwrite"
    PG_CTL=$(server_tool pg_ctl); PSQL=$(tool psql)
    [[ -x "$(server_tool postgres)" ]] || die "postgres server binary missing"
    mkdir -p "$DATA_DIR" "$SOCKET_DIR"; chmod 0700 "$DATA_DIR" "$SOCKET_DIR"
    tar --no-same-owner -xzf "$BASE_DIR/base.tar.gz" -C "$DATA_DIR"
    touch "$DATA_DIR/recovery.signal"
    chmod 0600 "$DATA_DIR/recovery.signal"
    wal_escaped=${WAL_ARCHIVE//\'/\'\\\'\'}
    cat >> "$DATA_DIR/postgresql.conf" <<EOF
# H2MP isolated PITR recovery configuration
archive_mode = off
listen_addresses = '127.0.0.1'
port = $PORT
unix_socket_directories = '$SOCKET_DIR'
restore_command = 'cp "$wal_escaped/%f" "%p"'
recovery_target_time = '$TARGET_TIME'
recovery_target_action = 'promote'
recovery_target_inclusive = on
EOF
    new_workdir
    logfile="$WORK_DIR/pitr-postgres.log"
    "$PG_CTL" -D "$DATA_DIR" -l "$logfile" -w -t 90 start
    ready=0
    for _ in $(seq 1 120); do
      in_recovery=$("$PSQL" --no-psqlrc -AtqX -h "$SOCKET_DIR" -p "$PORT" -d postgres -c "SELECT pg_is_in_recovery()" 2>/dev/null || true)
      if [[ "$in_recovery" == "f" ]]; then ready=1; break; fi
      sleep 1
    done
    if [[ "$ready" -ne 1 ]]; then
      tail -n 40 "$logfile" >&2 || true
      "$PG_CTL" -D "$DATA_DIR" -m immediate stop >/dev/null 2>&1 || true
      die "PITR recovery did not reach promote/ready state"
    fi
    python3 - "$TARGET_TIME" "$PORT" "$SOCKET_DIR" "$DATA_DIR" <<'PY'
import json, sys
print(json.dumps({"pitr_restored": True, "recovery_target_time": sys.argv[1], "port": int(sys.argv[2]), "socket_dir": sys.argv[3], "data_dir": sys.argv[4], "promoted": True}))
PY
    if (( KEEP_RUNNING == 0 )); then
      "$PG_CTL" -D "$DATA_DIR" -m fast -w -t 60 stop >/dev/null
      log "PITR isolated recovery verified and stopped"
    else
      log "PITR isolated recovery verified and left running on port $PORT (socket $SOCKET_DIR)"
    fi
    ;;
  *) usage; die "unknown command: $cmd" ;;
esac
