#!/usr/bin/env bash
# Disposable PostgreSQL 16.2 production-profile + crash-recovery drill (M13).
# Runs as non-root WSL user against isolated /tmp cluster only. No secrets are
# printed or written to the repository evidence directory.
set -euo pipefail
umask 077

REPO=/mnt/d/Project/hy
ROOT=/tmp/h2mp-m13-pg
PG_SERVER_BIN=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable/pg/bin
PG_CLIENT_BIN=/usr/lib/postgresql/16/bin
export LD_LIBRARY_PATH=/usr/lib/x86_64-linux-gnu
export PATH="$PG_CLIENT_BIN:$PATH"
H2MP_SERVER="/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/build-a/h2mp-1.0.0-m13-linux-amd64/bin/h2mp-server"
PORT=55440
DB=h2mp_prod
PIDS=()

cleanup() {
  set +e
  for pid in "${PIDS[@]}"; do kill "$pid" 2>/dev/null || true; done
  if [[ -f "$ROOT/cp.pid" ]]; then kill "$(cat "$ROOT/cp.pid" 2>/dev/null)" 2>/dev/null || true; fi
  if [[ -d "$ROOT/data" ]]; then "$PG_SERVER_BIN/pg_ctl" -D "$ROOT/data" -m fast -w -t 20 stop >/dev/null 2>&1 || true; fi
  rm -f "$ROOT"/*.pw "$ROOT"/*.dsn "$ROOT/bootstrap.out" "$ROOT/roles.sql" "$ROOT"/psql* 2>/dev/null || true
}
trap cleanup EXIT

log() { printf '[pg-profile] %s\n' "$*"; }
fail() { printf '[pg-profile] FAIL: %s\n' "$*" >&2; exit 1; }
psql_admin() { psql --no-psqlrc -AtqX -v ON_ERROR_STOP=1 -h "$ROOT/socket" -p "$PORT" -U pgadmin -d "$1" "${@:2}"; }
# App/migrator connections use hostssl + SCRAM + verify-full, credentials via env.
app_psql() {
  PGHOST=127.0.0.1 PGPORT="$PORT" PGUSER=h2mp_app PGPASSWORD="$(cat "$ROOT/app.pw")" PGDATABASE="$DB" \
  PGSSLMODE=verify-full PGSSLROOTCERT="$ROOT/tls/pg.crt" \
  psql --no-psqlrc -AtqX -v ON_ERROR_STOP=1 "$@"
}
mig_psql() {
  PGHOST=127.0.0.1 PGPORT="$PORT" PGUSER=h2mp_migrator PGPASSWORD="$(cat "$ROOT/mig.pw")" PGDATABASE="$DB" \
  PGSSLMODE=verify-full PGSSLROOTCERT="$ROOT/tls/pg.crt" \
  psql --no-psqlrc -AtqX -v ON_ERROR_STOP=1 "$@"
}
expect_app_fail() {
  local label="$1" sql="$2"
  if app_psql -c "$sql" >/tmp/h2mp-pg-fail.out 2>&1; then
    fail "expected app role denial: $label"
  fi
  log "DENIED $label: $(tr '\n' ' ' </tmp/h2mp-pg-fail.out | cut -c1-180)"
}
wait_for() {
  local desc="$1"; shift
  local i
  for i in $(seq 1 120); do
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 0.25
  done
  fail "timeout waiting for $desc"
}

[[ -x "$H2MP_SERVER" ]] || fail "missing $H2MP_SERVER"
[[ -x "$PG_SERVER_BIN/initdb" ]] || fail "missing portable PostgreSQL server"
[[ -x "$PG_CLIENT_BIN/psql" ]] || fail "missing PostgreSQL client"

rm -rf "$ROOT"
mkdir -p "$ROOT/socket" "$ROOT/tls" "$ROOT/backups"
chmod 0700 "$ROOT" "$ROOT/socket" "$ROOT/tls" "$ROOT/backups"
log "PostgreSQL server: $("$PG_SERVER_BIN/postgres" --version)"
log "psql client: $(psql --version)"
log "go binary: $H2MP_SERVER"

# TLS server certificate (self-signed CA cert with IP SAN 127.0.0.1).
openssl req -x509 -newkey rsa:2048 -nodes \
  -keyout "$ROOT/tls/pg.key" -out "$ROOT/tls/pg.crt" -days 2 \
  -subj "/CN=127.0.0.1" -addext "subjectAltName=IP:127.0.0.1,DNS:localhost" >/dev/null 2>&1
chmod 0600 "$ROOT/tls/pg.key"
chmod 0644 "$ROOT/tls/pg.crt"

log "initialize disposable PostgreSQL cluster (scram host auth, local trust admin socket)"
"$PG_SERVER_BIN/initdb" -D "$ROOT/data" -U pgadmin --auth-local=trust --auth-host=scram-sha-256 --no-locale -E UTF8 >/dev/null
cat >> "$ROOT/data/postgresql.conf" <<EOF
listen_addresses = '127.0.0.1'
port = $PORT
unix_socket_directories = '$ROOT/socket'
ssl = on
ssl_cert_file = '$ROOT/tls/pg.crt'
ssl_key_file = '$ROOT/tls/pg.key'
password_encryption = 'scram-sha-256'
max_connections = 60
logging_collector = off
EOF
cat > "$ROOT/data/pg_hba.conf" <<EOF
local   all   all                         trust
hostssl all   all   127.0.0.1/32          scram-sha-256
hostnossl all all   127.0.0.1/32          reject
EOF
"$PG_SERVER_BIN/pg_ctl" -D "$ROOT/data" -l "$ROOT/postgres.log" -w -t 60 start >/dev/null
psql_admin postgres -c "CREATE DATABASE $DB" >/dev/null

# Generate non-default credentials and create roles via psql stdin (not argv).
python3 -c 'import secrets; print(secrets.token_urlsafe(32))' > "$ROOT/app.pw"
python3 -c 'import secrets; print(secrets.token_urlsafe(32))' > "$ROOT/mig.pw"
chmod 0600 "$ROOT/app.pw" "$ROOT/mig.pw"
log "apply least-privilege role template (pre-migration roles/default grants)"
{
  printf "\\set migration_role h2mp_migrator\n"
  printf "\\set app_role h2mp_app\n"
  printf "\\set app_password '%s'\n" "$(cat "$ROOT/app.pw")"
  cat "$REPO/implementation/internal/store/postgres/roles.sql"
  printf "ALTER ROLE :\"migration_role\" LOGIN PASSWORD '%s';\n" "$(cat "$ROOT/mig.pw")"
} | psql --no-psqlrc -X -v ON_ERROR_STOP=1 -h "$ROOT/socket" -p "$PORT" -U pgadmin -d "$DB" >/dev/null

cat > "$ROOT/mig.dsn" <<EOF
host=127.0.0.1 port=$PORT user=h2mp_migrator password=$(cat "$ROOT/mig.pw") dbname=$DB sslmode=verify-full sslrootcert=$ROOT/tls/pg.crt
EOF
cat > "$ROOT/app.dsn" <<EOF
host=127.0.0.1 port=$PORT user=h2mp_app password=$(cat "$ROOT/app.pw") dbname=$DB sslmode=verify-full sslrootcert=$ROOT/tls/pg.crt
EOF
chmod 0600 "$ROOT/mig.dsn" "$ROOT/app.dsn"

log "run bootstrap/migrations with migration role over TLS"
"$H2MP_SERVER" keygen --path "$ROOT/master.key" >/dev/null
"$H2MP_SERVER" bootstrap --db-driver postgres --postgres-dsn-file "$ROOT/mig.dsn" --master-key "$ROOT/master.key" > "$ROOT/bootstrap.out" 2> "$ROOT/bootstrap.err"
chmod 0600 "$ROOT/bootstrap.out"
grep -q '^one_time_password:' "$ROOT/bootstrap.out" || fail "bootstrap password missing"
psql_admin "$DB" -c "SELECT COALESCE(MAX(version),0) FROM schema_migrations" | grep -qx 11 || fail "schema version not 11"

# Re-run the idempotent role template after migration so runtime grants and the
# audit_events append-only revoke apply to the real migrated tables.
log "re-run idempotent role template after migration for runtime grants/revoke"
{
  printf "\\set migration_role h2mp_migrator\n"
  printf "\\set app_role h2mp_app\n"
  printf "\\set app_password '%s'\n" "$(cat "$ROOT/app.pw")"
  cat "$REPO/implementation/internal/store/postgres/roles.sql"
} | psql --no-psqlrc -X -v ON_ERROR_STOP=1 -h "$ROOT/socket" -p "$PORT" -U pgadmin -d "$DB" >/dev/null

log "verify PostgreSQL TLS, role privileges and private listener"
[[ "$(app_psql -c 'SELECT current_user')" == "h2mp_app" ]] || fail "app role current_user"
[[ "$(app_psql -c 'SELECT ssl FROM pg_stat_ssl WHERE pid=pg_backend_pid()')" == "t" ]] || fail "app connection not TLS"
[[ "$(app_psql -c 'SHOW ssl')" == "on" ]] || fail "ssl not on"
[[ "$(app_psql -c 'SHOW listen_addresses')" == "127.0.0.1" ]] || fail "listen_addresses not private"
[[ "$(app_psql -c "SELECT has_schema_privilege(current_user,'public','CREATE')")" == "f" ]] || fail "app role has schema CREATE"
[[ "$(app_psql -c "SELECT has_table_privilege(current_user,'public.audit_events','UPDATE')")" == "f" ]] || fail "app role can UPDATE audit_events"
[[ "$(app_psql -c "SELECT has_table_privilege(current_user,'public.audit_events','DELETE')")" == "f" ]] || fail "app role can DELETE audit_events"
[[ "$(app_psql -c "SELECT has_table_privilege(current_user,'public.audit_events','TRUNCATE')")" == "f" ]] || fail "app role can TRUNCATE audit_events"
[[ "$(app_psql -c "SELECT has_table_privilege(current_user,'public.audit_events','INSERT')")" == "t" ]] || fail "app role cannot INSERT audit_events"
expect_app_fail "CREATE TABLE DDL" "CREATE TABLE m13_should_fail(id int)"
expect_app_fail "UPDATE audit_events" "UPDATE audit_events SET action = action WHERE false"
expect_app_fail "DELETE audit_events" "DELETE FROM audit_events WHERE false"
if PGHOST=127.0.0.1 PGPORT="$PORT" PGUSER=h2mp_app PGPASSWORD="$(cat "$ROOT/app.pw")" PGDATABASE="$DB" PGSSLMODE=disable psql --no-psqlrc -AtqX -c 'SELECT 1' >/dev/null 2>&1; then
  fail "plaintext PostgreSQL connection was accepted"
fi
log "DENIED plaintext host connection (hostnossl reject)"
LOCAL_BINDS=$(ss -lntp 2>/dev/null | awk -v p=":$PORT" '$1=="LISTEN" && index($4,p)>0 {print $4}' | sort -u)
[[ "$LOCAL_BINDS" == "127.0.0.1:$PORT" ]] || fail "PostgreSQL listener local binds unexpected: $LOCAL_BINDS"
if printf '%s\n' "$LOCAL_BINDS" | grep -Eq '0\.0\.0\.0|\*:|\[::\]'; then
  fail "PostgreSQL exposed on wildcard listener"
fi
log "listener check PASS: TCP local bind(s) $LOCAL_BINDS; no wildcard binding"
# Migration role can DDL while app role cannot.
mig_psql -c "CREATE TABLE m13_migration_role_probe(id int PRIMARY KEY); DROP TABLE m13_migration_role_probe;" >/dev/null
log "PASS migration role DDL allowed; app role DDL denied"

# Generate CP TLS certificate for panel/agent listener.
openssl req -x509 -newkey rsa:2048 -nodes -keyout "$ROOT/cp.key" -out "$ROOT/cp.crt" -days 2 \
  -subj "/CN=127.0.0.1" -addext "subjectAltName=IP:127.0.0.1,DNS:localhost" >/dev/null 2>&1
chmod 0600 "$ROOT/cp.key"

log "start Control Plane with runtime-role DSN file (no password in argv)"
"$H2MP_SERVER" serve --listen 127.0.0.1:18081 --db-driver postgres \
  --postgres-dsn-file "$ROOT/app.dsn" --master-key "$ROOT/master.key" \
  --agent-listen 127.0.0.1:18444 --agent-ca-dir "$ROOT/agent-ca" \
  --tls-cert "$ROOT/cp.crt" --tls-key "$ROOT/cp.key" > "$ROOT/cp.log" 2>&1 &
CP_PID=$!
echo "$CP_PID" > "$ROOT/cp.pid"
wait_for "CP health" curl -fsS --cacert "$ROOT/cp.crt" https://127.0.0.1:18081/healthz
cp -p /proc/$CP_PID/cmdline "$ROOT/cp.cmdline" 2>/dev/null || true
if tr '\0' ' ' < "$ROOT/cp.cmdline" 2>/dev/null | grep -q "password="; then fail "password present in CP argv"; fi
log "PASS CP started with runtime role and healthz 200"

# Login/change password and create durable app state via API.
python3 - "$ROOT" "$CP_PID" <<'PY'
import http.cookiejar, json, os, ssl, sys, urllib.request, urllib.error
root, cp_pid = sys.argv[1], int(sys.argv[2])
bootstrap = open(root + "/bootstrap.out").read()
one_time = next(line.split(":", 1)[1].strip() for line in bootstrap.splitlines() if line.startswith("one_time_password:"))
os.remove(root + "/bootstrap.out")
base = "https://127.0.0.1:18081"
ctx = ssl.create_default_context(cafile=root + "/cp.crt")
jar = http.cookiejar.CookieJar()
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar), urllib.request.HTTPSHandler(context=ctx))
def req(method, path, body=None, need_csrf=True):
    data = json.dumps(body).encode() if body is not None else None
    headers = {"Accept": "application/json"}
    if data is not None: headers["Content-Type"] = "application/json"
    if need_csrf and method not in ("GET", "HEAD"):
        csrf = next((c.value for c in jar if c.name == "h2mp_csrf"), "")
        headers["X-CSRF-Token"] = csrf
        headers["Origin"] = base
    r = urllib.request.Request(base + path, data=data, headers=headers, method=method)
    try:
        with op.open(r, timeout=15) as resp:
            raw = resp.read()
            return resp.status, (json.loads(raw) if raw else None)
    except urllib.error.HTTPError as e:
        raw = e.read().decode(errors="replace")
        raise RuntimeError(f"{method} {path} -> {e.code} {raw[:200]}")
status, login = req("POST", "/api/v1/auth/login", {"tenant_slug": "default", "username": "owner", "password": one_time}, False)
if login.get("must_change_password"):
    req("POST", "/api/v1/auth/password/change", {"current_password": one_time, "new_password": "PG-Profile-Owner-Pass-2026!"})
del one_time
_, server = req("POST", "/api/v1/servers", {"name": "pg-crash-node"})
open(root + "/server_id", "w").write(server["server_id"])
_, tok = req("POST", f"/api/v1/servers/{server['server_id']}/enrollment-tokens", {})
assert tok.get("token")
# Verify CP is actually connected to PostgreSQL by listing servers.
_, listed = req("GET", "/api/v1/servers")
assert any(item.get("server_id") == server["server_id"] for item in listed.get("items", listed if isinstance(listed, list) else [])), listed
# Persist login session cookies for post-crash reconnect check.
open(root + "/cookies.json", "w").write(json.dumps([{c.name: c.value for c in jar if c.name == "h2mp_session"}, {c.name: c.value for c in jar if c.name == "h2mp_csrf"}]))
print("[pg-profile] PASS API bootstrap/login/create remote server over runtime role")
PY

TENANT_ID=$(psql_admin "$DB" -c "SELECT id FROM tenants WHERE slug='default'")
SERVER_ID=$(cat "$ROOT/server_id")
# Seed valid parent rows + one committed operation task and one committed accounting event via app role.
NOW=$(date -u +%Y-%m-%dT%H:%M:%SZ)
CORE_ID="00000000-0000-7000-8000-000000000101"
PROFILE_ID="00000000-0000-7000-8000-000000000102"
USER_ID="00000000-0000-7000-8000-000000000103"
INSTANCE_ID="00000000-0000-7000-8000-000000000104"
TASK_ID="00000000-0000-7000-8000-000000000105"
EVENT_ROW_ID="00000000-0000-7000-8000-000000000106"
UNCOMMITTED_TASK="00000000-0000-7000-8000-000000000107"
UNCOMMITTED_EVENT="00000000-0000-7000-8000-000000000108"
app_psql -c "
INSERT INTO hysteria_core_versions(id,version,channel,os,arch,artifact_url,sha256,signature,manifest,released_at,status,created_at)
VALUES ('$CORE_ID','v2.14.1','stable','linux','amd64','https://invalid/core','$(printf 'a%.0s' {1..64})','sig','{}'::jsonb,'$NOW','available','$NOW');
INSERT INTO access_profiles(id,tenant_id,name,created_at,updated_at) VALUES ('$PROFILE_ID','$TENANT_ID','pg-profile','$NOW','$NOW');
INSERT INTO users(id,tenant_id,username,status,access_profile_id,created_at,updated_at) VALUES ('$USER_ID','$TENANT_ID','pg-user','active','$PROFILE_ID','$NOW','$NOW');
INSERT INTO hysteria_instances(id,tenant_id,server_id,name,core_version_id,status,auth_mode,unit_name,created_at,updated_at)
VALUES ('$INSTANCE_ID','$TENANT_ID','$SERVER_ID','pg-inst','$CORE_ID','stopped','http','h2mp-instance@pg.service','$NOW','$NOW');
INSERT INTO operation_tasks(id,tenant_id,type,target_type,target_id,server_id,parameters,status,attempt,max_attempts,preconditions,created_at)
VALUES ('$TASK_ID','$TENANT_ID','test.echo','server','$SERVER_ID','$SERVER_ID','{}'::jsonb,'queued',0,3,'{}'::jsonb,'$NOW');
INSERT INTO traffic_usage_events(id,tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,payload_hash,window_start,window_end,received_at)
VALUES ('$EVENT_ROW_ID','$TENANT_ID','$USER_ID','$INSTANCE_ID','$SERVER_ID','agent-pg-crash',1,'evt-pg-1',100,250,'$(printf 'b%.0s' {1..64})','$NOW','$NOW','$NOW');
" >/dev/null
log "seeded committed operation task and accounting event via runtime role"
BEFORE_TASK=$(app_psql -c "SELECT count(*) FROM operation_tasks WHERE id='$TASK_ID'")
BEFORE_EVENT=$(app_psql -c "SELECT count(*) FROM traffic_usage_events WHERE event_id='evt-pg-1'")
[[ "$BEFORE_TASK" == "1" && "$BEFORE_EVENT" == "1" ]] || fail "seed rows missing"

# Start an uncommitted transaction containing a task and accounting event, signal, then crash PostgreSQL.
cat > "$ROOT/app.pgpass" <<EOF
127.0.0.1:$PORT:*:h2mp_app:$(cat "$ROOT/app.pw")
EOF
chmod 0600 "$ROOT/app.pgpass"
export PGHOST=127.0.0.1 PGPORT="$PORT" PGUSER=h2mp_app PGDATABASE="$DB" PGSSLMODE=verify-full PGSSLROOTCERT="$ROOT/tls/pg.crt" PGPASSFILE="$ROOT/app.pgpass"
(
  psql --no-psqlrc -X -v ON_ERROR_STOP=1 > "$ROOT/uncommitted.log" 2>&1 <<SQL
BEGIN;
INSERT INTO operation_tasks(id,tenant_id,type,target_type,target_id,server_id,parameters,status,attempt,max_attempts,preconditions,created_at)
VALUES ('$UNCOMMITTED_TASK','$TENANT_ID','test.echo','server','pg-uncommitted-target','$SERVER_ID','{}'::jsonb,'queued',0,3,'{}'::jsonb,'$NOW');
INSERT INTO traffic_usage_events(id,tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,payload_hash,window_start,window_end,received_at)
VALUES ('$UNCOMMITTED_EVENT','$TENANT_ID','$USER_ID','$INSTANCE_ID','$SERVER_ID','agent-pg-crash',2,'evt-pg-2',11,22,'$(printf 'c%.0s' {1..64})','$NOW','$NOW','$NOW');
\! touch '$ROOT/uncommitted.ready'
SELECT pg_sleep(60);
COMMIT;
SQL
) &
UNCOMMITTED_PID=$!
PIDS+=("$UNCOMMITTED_PID")
for i in $(seq 1 80); do [[ -f "$ROOT/uncommitted.ready" ]] && break; sleep 0.1; done
[[ -f "$ROOT/uncommitted.ready" ]] || fail "uncommitted transaction did not become ready"

log "crash PostgreSQL immediately while uncommitted transaction is open"
"$PG_SERVER_BIN/pg_ctl" -D "$ROOT/data" -m immediate -w -t 20 stop >/dev/null
wait "$UNCOMMITTED_PID" 2>/dev/null || true
# App must remain alive while PostgreSQL is unavailable; an API call that needs DB must fail, not fabricate success.
kill -0 "$CP_PID" 2>/dev/null || fail "CP exited unexpectedly during PostgreSQL outage"
OUTAGE_HTTP=$(python3 - "$ROOT" <<'PY'
import http.cookiejar, json, ssl, sys, urllib.request, urllib.error
root = sys.argv[1]
ctx = ssl.create_default_context(cafile=root + "/cp.crt")
jar = http.cookiejar.CookieJar()
for pair in json.load(open(root + "/cookies.json")):
    for name, value in pair.items():
        jar.set_cookie(http.cookiejar.Cookie(0, name, value, None, False, "127.0.0.1", False, False, "/", True, False, None, False, None, None, {}))
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar), urllib.request.HTTPSHandler(context=ctx))
r = urllib.request.Request("https://127.0.0.1:18081/api/v1/servers", headers={"Accept": "application/json"})
try:
    with op.open(r, timeout=10) as resp:
        print(resp.status)
except urllib.error.HTTPError as e:
    print(e.code)
except Exception:
    print("000")
PY
)
if [[ "$OUTAGE_HTTP" == "200" ]]; then fail "DB-backed API fabricated success during PostgreSQL outage"; fi
log "PASS CP alive during DB outage; DB-backed authenticated API returned HTTP $OUTAGE_HTTP (no fabricated success)"

log "restart PostgreSQL after crash; verify recovery, integrity, and CP reconnection"
if ! "$PG_SERVER_BIN/pg_ctl" -D "$ROOT/data" -l "$ROOT/postgres.log" -w -t 60 start >"$ROOT/pgstart.out" 2>&1; then
  cat "$ROOT/pgstart.out" >&2 || true
  tail -40 "$ROOT/postgres.log" >&2 || true
  fail "pg_ctl start after crash failed"
fi
READY=0
for i in $(seq 1 120); do
  if "$PG_CLIENT_BIN/pg_isready" -h "$ROOT/socket" -p "$PORT" -U pgadmin -d "$DB" >/dev/null 2>&1; then READY=1; break; fi
  sleep 0.25
done
if [[ "$READY" != "1" ]]; then
  cat "$ROOT/pgstart.out" >&2 || true
  tail -80 "$ROOT/postgres.log" >&2 || true
  fail "PostgreSQL not ready after crash"
fi
unset PGPASSFILE PGPASSWORD
SCHEMA=$(psql_admin "$DB" -c "SELECT COALESCE(MAX(version),0) FROM schema_migrations")
MIGCOUNT=$(psql_admin "$DB" -c "SELECT count(*) FROM schema_migrations")
[[ "$SCHEMA" == "11" && "$MIGCOUNT" == "11" ]] || fail "schema ledger after crash schema=$SCHEMA count=$MIGCOUNT"
AFTER_TASK=$(app_psql -c "SELECT count(*) FROM operation_tasks WHERE id='$TASK_ID'")
AFTER_EVENT=$(app_psql -c "SELECT count(*) FROM traffic_usage_events WHERE event_id='evt-pg-1'")
UNCOMMITTED_TASK_COUNT=$(app_psql -c "SELECT count(*) FROM operation_tasks WHERE id='$UNCOMMITTED_TASK'")
UNCOMMITTED_EVENT_COUNT=$(app_psql -c "SELECT count(*) FROM traffic_usage_events WHERE event_id='evt-pg-2'")
[[ "$AFTER_TASK" == "1" && "$AFTER_EVENT" == "1" ]] || fail "committed rows lost after crash"
[[ "$UNCOMMITTED_TASK_COUNT" == "0" && "$UNCOMMITTED_EVENT_COUNT" == "0" ]] || fail "uncommitted rows survived crash"
# Duplicate accounting event insertion must be rejected by the DB unique constraint.
if app_psql -c "INSERT INTO traffic_usage_events(id,tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,payload_hash,window_start,window_end,received_at) VALUES ('00000000-0000-7000-8000-000000000109','$TENANT_ID','$USER_ID','$INSTANCE_ID','$SERVER_ID','agent-pg-crash',3,'evt-pg-1',1,1,'$(printf 'd%.0s' {1..64})','$NOW','$NOW','$NOW')" >/dev/null 2>&1; then
  fail "duplicate accounting event accepted"
fi
log "PASS crash recovery: committed task/accounting row exactly once; uncommitted rows rolled back; duplicate accounting event rejected"
# Verify CP reconnects and serves DB-backed API using the original admin session cookie.
python3 - "$ROOT" <<'PY'
import http.cookiejar, json, os, ssl, sys, urllib.request, urllib.error
root = sys.argv[1]
base = "https://127.0.0.1:18081"
ctx = ssl.create_default_context(cafile=root + "/cp.crt")
jar = http.cookiejar.CookieJar()
cookies = json.load(open(root + "/cookies.json"))
for pair in cookies:
    for name, value in pair.items():
        jar.set_cookie(http.cookiejar.Cookie(0, name, value, None, False, "127.0.0.1", False, False, "/", True, False, None, False, None, None, {}))
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar), urllib.request.HTTPSHandler(context=ctx))
r = urllib.request.Request(base + "/api/v1/servers", headers={"Accept": "application/json"})
with op.open(r, timeout=15) as resp:
    data = json.loads(resp.read())
items = data.get("items", data) if isinstance(data, dict) else data
assert any(i.get("server_id") == open(root + "/server_id").read().strip() for i in items), data
print("[pg-profile] PASS CP reconnected after PostgreSQL recovery and served DB-backed API")
PY

# Secret scan: CP logs/argv/harness files must not contain generated credentials.
if grep -R -F -q "$(cat "$ROOT/app.pw")" "$ROOT/cp.log" "$ROOT/cp.cmdline" 2>/dev/null; then fail "app password leaked to CP log/argv"; fi
if grep -R -F -q "$(cat "$ROOT/mig.pw")" "$ROOT/cp.log" "$ROOT/cp.cmdline" 2>/dev/null; then fail "migration password leaked to CP log/argv"; fi
log "PASS no generated password in CP argv/log"
kill "$CP_PID" 2>/dev/null || true
wait "$CP_PID" 2>/dev/null || true
log "ALL POSTGRESQL PRODUCTION PROFILE + CRASH CHECKS PASSED"
