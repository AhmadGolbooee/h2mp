#!/usr/bin/env python3
"""Real-process M12 multi-node outage/reconnect/accounting/authd TTL drill.
Runs against disposable PostgreSQL 16.2 in WSL; never touches production VPS.
No secret values are printed or written to summary evidence."""
import http.client
import http.cookiejar
import http.server
import json
import os
import socket
import ssl
import subprocess
import threading
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path

ROOT = Path(os.environ["H2MP_RESILIENCE_ROOT"])
PG_SOCKET = os.environ["H2MP_PG_SOCKET"]
PG_PORT = int(os.environ["H2MP_PG_PORT"])
PG_CLIENT_BIN = Path(os.environ["H2MP_PG_CLIENT_BIN"])
BIN = Path(os.environ["H2MP_BIN_DIR"])
SUMMARY = Path(os.environ["H2MP_RESILIENCE_SUMMARY"])
API = "https://127.0.0.1:18080"
AGENT_PORT = 18443
STATS_PORT = 29111
LOG_DIR = Path(os.environ.get("H2MP_RESILIENCE_LOG_DIR", str(ROOT / "logs")))
LOG_DIR.mkdir(parents=True, mode=0o700, exist_ok=True)
procs = []
summary = {"environment": {"postgres": "16.2", "wsl": True, "agents": 2, "real_processes": True}, "checks": {}}
stats_file = ROOT / "stats.json"
stats_file.write_text(json.dumps({"tx": 0, "rx": 0}))
USER_ID = ""


def log(msg):
    print(f"[resilience] {msg}", flush=True)


def psql(sql, db="h2mp_resilience"):
    r = subprocess.run([str(PG_CLIENT_BIN / "psql"), "--no-psqlrc", "-AtqX", "-v", "ON_ERROR_STOP=1",
                        "-h", PG_SOCKET, "-p", str(PG_PORT), "-U", "x", "-d", db, "-c", sql],
                       capture_output=True, text=True)
    if r.returncode != 0:
        raise RuntimeError(f"psql failed rc={r.returncode}: {r.stderr.strip()[:300]}")
    return r.stdout.strip()


def uuid7():
    ms = int(time.time() * 1000)
    b = bytearray(ms.to_bytes(6, "big") + os.urandom(10))
    b[6] = (b[6] & 0x0f) | 0x70
    b[8] = (b[8] & 0x3f) | 0x80
    return str(uuid.UUID(bytes=bytes(b)))


def start_proc(name, args, env=None):
    logf = open(LOG_DIR / f"{name}.log", "wb")
    p = subprocess.Popen(args, stdout=logf, stderr=subprocess.STDOUT, env=env, start_new_session=True)
    procs.append((name, p, logf))
    return p


def stop_proc(p, timeout=10):
    if p.poll() is not None:
        return
    p.terminate()
    try:
        p.wait(timeout=timeout)
    except subprocess.TimeoutExpired:
        p.kill()
        p.wait(timeout=5)


def wait_for(desc, fn, timeout=35, interval=0.25):
    deadline = time.time() + timeout
    last = None
    while time.time() < deadline:
        try:
            v = fn()
            if v:
                return v
        except Exception as exc:
            last = exc
        time.sleep(interval)
    raise RuntimeError(f"timeout waiting for {desc}: {last}")


class APIError(RuntimeError):
    pass


class Client:
    def __init__(self, cafile=None):
        self.jar = http.cookiejar.CookieJar()
        handlers = [urllib.request.HTTPCookieProcessor(self.jar)]
        if cafile is not None:
            handlers.append(urllib.request.HTTPSHandler(context=ssl.create_default_context(cafile=str(cafile))))
        self.opener = urllib.request.build_opener(*handlers)

    def csrf(self):
        for c in self.jar:
            if c.name == "h2mp_csrf":
                return c.value
        return ""

    def request(self, method, path, body=None, auth=True):
        data = None
        headers = {"Accept": "application/json"}
        if body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        if auth and method not in ("GET", "HEAD", "OPTIONS"):
            headers["X-CSRF-Token"] = self.csrf()
            headers["Origin"] = API
        req = urllib.request.Request(API + path, data=data, headers=headers, method=method)
        try:
            with self.opener.open(req, timeout=15) as resp:
                raw = resp.read()
                return resp.status, json.loads(raw) if raw else None
        except urllib.error.HTTPError as exc:
            raw = exc.read()
            raise APIError(f"{method} {path} -> {exc.code} {raw[:400].decode(errors='replace')}")


class StatsHandler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        return

    def do_GET(self):
        if not self.headers.get("Authorization"):
            self.send_response(401); self.end_headers(); return
        if self.path == "/traffic":
            data = json.loads(stats_file.read_text())
            body = json.dumps({USER_ID: data}).encode()
        elif self.path == "/online":
            body = b"{}"
        else:
            self.send_response(404); self.end_headers(); return
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def authd_health(socket_path):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(3)
    s.connect(str(socket_path))
    s.sendall(b"GET /health HTTP/1.0\r\nHost: localhost\r\nConnection: close\r\n\r\n")
    chunks = []
    while True:
        chunk = s.recv(65536)
        if not chunk:
            break
        chunks.append(chunk)
    s.close()
    raw = b"".join(chunks)
    if b"\r\n\r\n" not in raw:
        raise RuntimeError("authd health malformed response")
    head, body = raw.split(b"\r\n\r\n", 1)
    status = int(head.split(b" ")[1])
    if status != 200:
        raise RuntimeError(f"authd health HTTP {status}")
    return json.loads(body)


def main():
    global USER_ID
    for name in ("h2mp-server-linux", "h2mp-agent-linux", "h2mp-authd-linux"):
        (BIN / name).chmod(0o755)
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                    "-keyout", str(ROOT / "cp.key"), "-out", str(ROOT / "cp.crt"),
                    "-days", "2", "-subj", "/CN=127.0.0.1",
                    "-addext", "subjectAltName=IP:127.0.0.1,DNS:localhost"],
                   check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    os.chmod(ROOT / "cp.key", 0o600)
    os.chmod(ROOT / "cp.crt", 0o644)
    subprocess.run([str(BIN / "h2mp-server-linux"), "keygen", "--path", str(ROOT / "master.key")],
                   check=True, stdout=subprocess.DEVNULL)
    secret_file = ROOT / "bootstrap.out"
    with open(secret_file, "wb") as sf:
        subprocess.run([str(BIN / "h2mp-server-linux"), "bootstrap", "--db-driver", "postgres",
                        "--postgres-dsn-file", str(ROOT / "db.dsn"), "--master-key", str(ROOT / "master.key")],
                       check=True, stdout=sf, stderr=subprocess.DEVNULL)
    os.chmod(secret_file, 0o600)
    bootstrap_text = secret_file.read_text()
    secret_file.unlink()
    one_time = None
    for line in bootstrap_text.splitlines():
        if line.startswith("one_time_password:"):
            one_time = line.split(":", 1)[1].strip()
    del bootstrap_text
    if not one_time:
        raise RuntimeError("bootstrap password missing")

    def make_cp_args():
        return [str(BIN / "h2mp-server-linux"), "serve", "--listen", "127.0.0.1:18080",
                "--db-driver", "postgres", "--postgres-dsn-file", str(ROOT / "db.dsn"),
                "--master-key", str(ROOT / "master.key"), "--agent-listen", f"127.0.0.1:{AGENT_PORT}",
                "--agent-ca-dir", str(ROOT / "agent-ca"), "--tls-cert", str(ROOT / "cp.crt"),
                "--tls-key", str(ROOT / "cp.key"), "--log-level", "info"]

    cp = start_proc("control-plane", make_cp_args())
    wait_for("CP health", lambda: Client(ROOT / "cp.crt").request("GET", "/healthz")[0] == 200)
    api = Client(ROOT / "cp.crt")
    _, login = api.request("POST", "/api/v1/auth/login", {"tenant_slug": "default", "username": "owner", "password": one_time})
    if login.get("must_change_password"):
        api.request("POST", "/api/v1/auth/password/change",
                    {"current_password": one_time, "new_password": "Resilience-Owner-Pass-2026!"})
    del one_time
    tenant_id = psql("SELECT id FROM tenants WHERE slug='default'")

    # Two independent remote nodes/tokens; tokens are written only to 0600 files.
    servers = {}
    for label in ("A", "B"):
        _, srv = api.request("POST", "/api/v1/servers", {"name": f"resilience-node-{label}"})
        sid = srv["server_id"]
        _, tok = api.request("POST", f"/api/v1/servers/{sid}/enrollment-tokens", {"ttl_seconds": 600})
        node = ROOT / f"node-{label}"
        (node / "state" / "tls").mkdir(parents=True, mode=0o700)
        (node / "state").chmod(0o700)
        tok_path = node / "enroll.token"
        tok_path.write_text(tok["token"] + "\n")
        os.chmod(tok_path, 0o600)
        del tok
        servers[label] = sid
    authd_sock = ROOT / "run-authd" / "control.sock"
    authd_runtime = ROOT / "run-authd"
    authd_state = ROOT / "authd-state"
    authd_runtime.mkdir(parents=True, mode=0o755)
    authd_state.mkdir(parents=True, mode=0o700)
    authd_cfg = {
        "control_socket": str(authd_sock), "state_dir": str(authd_state), "runtime_dir": str(authd_runtime),
        "cp_socket": str(ROOT / "run" / "authd.sock"), "max_concurrency": 32,
        "request_timeout_seconds": 2, "rate_limit_attempts": 60, "rate_limit_window_seconds": 60,
        "max_state_bytes": 4194304, "log_level": "info",
    }
    authd_cfg_path = ROOT / "authd.json"
    authd_cfg_path.write_text(json.dumps(authd_cfg))
    os.chmod(authd_cfg_path, 0o600)
    authd = start_proc("authd", [str(BIN / "h2mp-authd-linux"), "serve", "--config", str(authd_cfg_path),
                                 "--control-allowed-uid", str(os.getuid())])
    wait_for("authd control socket", lambda: authd_sock.exists())

    agents = {}
    for label in ("A", "B"):
        node = ROOT / f"node-{label}"
        cfg = {
            "mode": "remote", "control_plane_url": f"https://127.0.0.1:{AGENT_PORT}",
            "tls_ca_file": str(ROOT / "cp.crt"), "tls_cert_file": str(node / "state" / "tls" / "agent.crt"),
            "tls_key_file": str(node / "state" / "tls" / "agent.key"),
            "enrollment_token_file": str(node / "enroll.token"),
            "helper_socket": str(node / "helper.sock"), "state_dir": str(node / "state"),
            "request_timeout_s": 5, "helper_timeout_s": 5, "heartbeat_interval_s": 5,
            "poll_wait_s": 2, "max_backoff_s": 3, "log_level": "info",
        }
        if label == "A":
            cfg["authd_control_socket"] = str(authd_sock)
            cfg["authd_sync_interval_s"] = 5
        cfg_path = node / "agent.json"
        cfg_path.write_text(json.dumps(cfg))
        os.chmod(cfg_path, 0o600)
        p = start_proc(f"agent-{label}", [str(BIN / "h2mp-agent-linux"), "serve", "--config", str(cfg_path)])
        agents[label] = p

    def server_online(sid):
        _, data = api.request("GET", "/api/v1/servers")
        for item in data["items"]:
            if item["server_id"] == sid:
                return item["agent_id"] and item["status"] != "pending"
        return False
    for label in ("A", "B"):
        wait_for(f"Agent {label} enrollment/heartbeat", lambda sid=servers[label]: server_online(sid))

    # Create user, HTTP-auth instance on node A, short TTL policy and accounting target.
    _, user_resp = api.request("POST", "/api/v1/users", {"username": "alice", "display_name": "Alice"})
    USER_ID = user_resp["user"]["id"]
    _, inst_resp = api.request("POST", "/api/v1/instances", {
        "name": "resilience-edge", "server_id": servers["A"],
        "config": {
            "listen": ":24445", "tls": {"sni_guard": "strict", "sans": ["localhost", "127.0.0.1"]},
            "auth": {"type": "http"}, "traffic_stats_port": STATS_PORT,
        },
    })
    instance_id = inst_resp["instance"]["id"]
    # Test fixture: mark the generated revision active so the real accounting
    # target provider exposes it without running a Hysteria Core process.
    psql(f"UPDATE server_configurations SET status='active', applied_at=now() WHERE instance_id='{instance_id}' AND generation=1")
    psql(f"UPDATE hysteria_instances SET status='running', active_config_id=(SELECT id FROM server_configurations WHERE instance_id='{instance_id}' AND generation=1) WHERE id='{instance_id}'")
    api.request("POST", "/api/v1/auth-policies", {
        "name": "resilience-ttl", "instance_id": instance_id, "mode": "http",
        "offline_snapshot_ttl_seconds": 5, "fail_closed": True, "priority": 1,
    })
    stats_server = http.server.ThreadingHTTPServer(("127.0.0.1", STATS_PORT), StatsHandler)
    stats_server.daemon_threads = True
    threading.Thread(target=stats_server.serve_forever, daemon=True).start()

    def snapshot_fresh():
        h = authd_health(authd_sock)
        for inst in h.get("instances", []):
            if inst.get("instance_id") == instance_id:
                return bool(inst.get("snapshot_fresh"))
        return False
    wait_for("authd snapshot fresh before outage", snapshot_fresh, timeout=30)
    summary["checks"]["authd_initial_sync_fresh"] = True
    log("authd snapshot synchronized and fresh before outage")
    # First poll establishes a zero baseline; then increment cumulative counters.
    time.sleep(7)
    stats_file.write_text(json.dumps({"tx": 100, "rx": 50}))

    def usage_total():
        _, u = api.request("GET", f"/api/v1/users/{USER_ID}/usage")
        return int(u.get("accepted_total_bytes", u.get("used_bytes", 0)))
    wait_for("initial accounting upload", lambda: usage_total() == 150, timeout=40)
    summary["checks"]["accounting_initial_upload"] = True
    log("initial accounting upload observed (150 bytes)")

    # Control Plane outage: stop real CP process, buffer accounting, expire authd TTL.
    stop_proc(cp)
    cp = None
    if agents["A"].poll() is not None or agents["B"].poll() is not None:
        raise RuntimeError("Agent process exited during Control Plane outage")
    stats_file.write_text(json.dumps({"tx": 250, "rx": 90}))
    time.sleep(7)
    if snapshot_fresh():
        raise RuntimeError("authd snapshot remained fresh past configured TTL")
    summary["checks"]["authd_ttl_fail_closed_during_outage"] = True
    log("authd snapshot expired and fail-closed during CP outage")
    task_ids = {}
    for label in ("A", "B"):
        tid = uuid7()
        task_ids[label] = tid
        msg = f"outage-{label}"
        psql("INSERT INTO operation_tasks (id, tenant_id, type, target_type, target_id, server_id, parameters, idempotency_key, status, attempt, max_attempts, preconditions, created_at) "
             f"VALUES ('{tid}','{tenant_id}','test.echo','server','{servers[label]}','{servers[label]}','{{\"message\":\"{msg}\"}}','resilience-{label}','queued',0,3,'{{}}',now())")
    summary["checks"]["agents_survived_cp_outage"] = True
    log("independent Agents survived outage; pending tasks queued for both nodes")

    # Restart CP process; Agents reconnect, execute pending tasks once, upload WAL usage, refresh authd state.
    cp = start_proc("control-plane-restarted", make_cp_args())
    wait_for("CP health after restart", lambda: Client(ROOT / "cp.crt").request("GET", "/healthz")[0] == 200)
    for label in ("A", "B"):
        def task_done(tid=task_ids[label], msg=f"outage-{label}"):
            row = psql(f"SELECT status || '|' || COALESCE(result::text,'') FROM operation_tasks WHERE id='{tid}'")
            return row.startswith("succeeded|") and msg in row
        wait_for(f"pending task {label} executed after reconnect", task_done, timeout=35)
    for label in ("A", "B"):
        tid = task_ids[label]
        count = psql(f"SELECT count(*) FROM agent_assignments WHERE operation_task_id='{tid}'")
        if count != "1":
            raise RuntimeError(f"task {label} assignment count={count} want 1")
    cross = psql("SELECT count(*) FROM operation_tasks t JOIN agent_assignments a ON a.operation_task_id=t.id WHERE t.server_id IS NOT NULL AND a.server_id<>t.server_id")
    if cross != "0":
        raise RuntimeError(f"cross-server task bindings detected: {cross}")
    summary["checks"]["reconnect_executed_pending_tasks_once"] = True
    summary["checks"]["no_duplicate_or_cross_server_execution"] = True
    log("reconnect executed both pending tasks exactly once with correct server binding")
    wait_for("accounting reconciled after reconnect", lambda: usage_total() == 340, timeout=35)
    summary["checks"]["accounting_reconciled_no_double_charge"] = True
    log("accounting WAL reconciled after reconnect exactly once (340 bytes)")
    wait_for("authd snapshot recovery", snapshot_fresh, timeout=35)
    summary["checks"]["authd_recovered_after_reconnect"] = True
    log("authd snapshot recovered and fresh after CP recovery")

    # Revoked Agent cannot receive new work.
    _, revoked = api.request("POST", f"/api/v1/servers/{servers['B']}/agent/revoke", {"reason": "resilience_test"})
    if revoked.get("status") != "revoked":
        raise RuntimeError("server revoke response invalid")
    rev_tid = uuid7()
    psql("INSERT INTO operation_tasks (id, tenant_id, type, target_type, target_id, server_id, parameters, idempotency_key, status, attempt, max_attempts, preconditions, created_at) "
         f"VALUES ('{rev_tid}','{tenant_id}','test.echo','server','{servers['B']}','{servers['B']}','{{\"message\":\"revoked-should-not-run\"}}','resilience-revoked','queued',0,3,'{{}}',now())")
    time.sleep(4)
    rev_status = psql(f"SELECT status FROM operation_tasks WHERE id='{rev_tid}'")
    if rev_status == "succeeded":
        raise RuntimeError("revoked server executed a queued task")
    summary["checks"]["revoked_agent_rejected_no_dispatch"] = True
    log("revoked Agent credentials rejected and queued task not executed")
    stats_server.shutdown()
    summary["result"] = "PASS"
    SUMMARY.parent.mkdir(parents=True, exist_ok=True)
    SUMMARY.write_text(json.dumps(summary, indent=2) + "\n")
    log("ALL MULTI-NODE RESILIENCE CHECKS PASSED")


if __name__ == "__main__":
    try:
        main()
    finally:
        for _, p, f in reversed(procs):
            try:
                stop_proc(p)
            finally:
                f.close()
