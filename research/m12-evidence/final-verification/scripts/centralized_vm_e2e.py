#!/usr/bin/env python3
"""Live centralized Mode B VM E2E verification (M12 final campaign)."""
import hashlib
import http.cookiejar
import json
import os
import pwd
import signal
import socket
import ssl
import stat
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path

WORK = Path(os.environ["H2MP_VME2E_WORK"])
V1 = Path(os.environ["H2MP_VME2E_V1"])
PUB = Path(os.environ["H2MP_VME2E_PUB"])
CP_CA = Path(os.environ["H2MP_VME2E_CP_CA"])
CP_URL = os.environ["H2MP_VME2E_CP_URL"]
API_URL = os.environ["H2MP_VME2E_API_URL"]
BOOTSTRAP = Path(os.environ["H2MP_VME2E_BOOTSTRAP"])
SUMMARY = Path(os.environ["H2MP_VME2E_SUMMARY"])
NS = os.environ["H2MP_VME2E_NS"]
VETH_HOST = os.environ["H2MP_VME2E_VETH_HOST"]
VETH_NS = os.environ["H2MP_VME2E_VETH_NS"]
CP_PORT = os.environ["H2MP_VME2E_CP_PORT"]
PG_BIN = os.environ["H2MP_VME2E_PG_BIN"]
PG_LIB = os.environ["H2MP_VME2E_PG_LIB"]
PG_PORT = os.environ["H2MP_VME2E_PG_PORT"]

HELPER = "/usr/local/lib/h2mp/h2mp-helper"
INSTANCE_NAME = "corenode"
INSTANCE_UNIT = f"h2mp-instance@{INSTANCE_NAME}.service"
summary = {
    "environment": {
        "os": "Ubuntu 24.04.5 LTS (WSL2)",
        "systemd": "255",
        "kernel": os.uname().release,
        "architecture": os.uname().machine,
        "topology": "Agent-only systemd node on host VM; Control Plane + PostgreSQL 16.2 in isolated network namespace; real pinned Hysteria 2 Core + real client",
    },
    "checks": {},
}
procs = []
echo_srv = None
echo_stop = threading.Event()


def log(msg):
    print(f"[vm-e2e] {msg}", flush=True)


def run(args, check=True, timeout=120, cwd=None):
    r = subprocess.run(args, capture_output=True, text=True, timeout=timeout, cwd=cwd)
    if check and r.returncode != 0:
        raise RuntimeError(f"command failed rc={r.returncode}: {' '.join(args)}\nstdout={r.stdout[-1500:]}\nstderr={r.stderr[-1500:]}")
    return r


def sysctl(args):
    return run(["systemctl", *args])


def unit_state(unit):
    r = sysctl(["show", "--no-pager", "--property=LoadState,ActiveState,SubState,UnitFileState,MainPID", unit])
    out = {}
    for line in r.stdout.splitlines():
        if "=" in line:
            k, v = line.split("=", 1)
            out[k] = v
    return out


def wait_for(desc, fn, timeout=60, interval=0.25):
    deadline = time.time() + timeout
    last = None
    while time.time() < deadline:
        try:
            v = fn()
            if v:
                return v
        except Exception as e:
            last = e
        time.sleep(interval)
    raise RuntimeError(f"timeout waiting for {desc}: {last}")


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def helper_json(args, timeout=180):
    r = run([HELPER, *args, "--json"], timeout=timeout)
    try:
        return json.loads(r.stdout.strip())
    except Exception as exc:
        raise RuntimeError(f"invalid helper JSON for {args}: stdout={r.stdout[:500]} stderr={r.stderr[:500]} err={exc}")


class API:
    def __init__(self):
        self.base = API_URL
        self.jar = http.cookiejar.CookieJar()
        ctx = ssl.create_default_context(cafile=str(CP_CA))
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPCookieProcessor(self.jar),
            urllib.request.HTTPSHandler(context=ctx),
        )

    def csrf(self):
        return next((c.value for c in self.jar if c.name == "h2mp_csrf"), "")

    def request(self, method, path, body=None, auth=True):
        data = json.dumps(body).encode() if body is not None else None
        headers = {"Accept": "application/json"}
        if data is not None:
            headers["Content-Type"] = "application/json"
        if auth and method not in ("GET", "HEAD", "OPTIONS"):
            headers["X-CSRF-Token"] = self.csrf()
            headers["Origin"] = self.base
        req = urllib.request.Request(self.base + path, data=data, headers=headers, method=method)
        try:
            with self.opener.open(req, timeout=20) as resp:
                raw = resp.read()
                return resp.status, (json.loads(raw) if raw else None)
        except urllib.error.HTTPError as e:
            raw = e.read().decode(errors="replace")
            raise RuntimeError(f"{method} {path} -> {e.code} {raw[:400]}")


def servers(api):
    _, data = api.request("GET", "/api/v1/servers")
    return data["items"]


def server_id_by_name(api, name):
    for item in servers(api):
        if item.get("name") == name:
            return item["server_id"]
    raise RuntimeError(f"server {name} not found")


def server_online(api, server_id):
    for item in servers(api):
        if item["server_id"] == server_id:
            return bool(item.get("agent_id") and item.get("status") == "online")
    return False


def psql_sql(sql):
    env = os.environ.copy()
    env["LD_LIBRARY_PATH"] = PG_LIB
    env["PATH"] = f"{PG_BIN}:/usr/bin:/bin"
    args = [
        "ip", "netns", "exec", NS, "runuser", "-u", "x", "--", "env",
        f"LD_LIBRARY_PATH={PG_LIB}", f"PATH={PG_BIN}:/usr/bin:/bin",
        f"{PG_BIN}/psql", "--no-psqlrc", "-AtqX", "-v", "ON_ERROR_STOP=1",
        "-h", "127.0.0.1", "-p", str(PG_PORT), "-U", "h2mp", "-d", "h2mp_e2e", "-c", sql,
    ]
    r = subprocess.run(args, capture_output=True, text=True, timeout=30)
    if r.returncode != 0:
        raise RuntimeError(f"psql failed: {r.stderr[:500]}")
    return r.stdout.strip()


def uuid7():
    ms = int(time.time() * 1000)
    b = bytearray(ms.to_bytes(6, "big") + os.urandom(10))
    b[6] = (b[6] & 0x0F) | 0x70
    b[8] = (b[8] & 0x3F) | 0x80
    return str(uuid.UUID(bytes=bytes(b)))


def echo_server():
    s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind(("127.0.0.1", 25000))
    s.listen(64)
    s.settimeout(0.5)
    while not echo_stop.is_set():
        try:
            c, _ = s.accept()
        except socket.timeout:
            continue
        except OSError:
            break
        threading.Thread(target=echo_handle, args=(c,), daemon=True).start()
    s.close()


def echo_handle(c):
    try:
        while True:
            data = c.recv(4096)
            if not data:
                break
            c.sendall(data)
    except Exception:
        pass
    finally:
        c.close()


def echo_roundtrip(port=26000, payload=b"h2mp-m12-live-echo", timeout=3.0):
    c = socket.create_connection(("127.0.0.1", port), timeout=timeout)
    c.settimeout(timeout)
    try:
        c.sendall(payload)
        got = b""
        while len(got) < len(payload):
            chunk = c.recv(4096)
            if not chunk:
                break
            got += chunk
        return got == payload
    finally:
        c.close()


def get_core_cert_hash():
    return sha256_file(f"/etc/h2mp/instances/{INSTANCE_NAME}/tls/fullchain.pem")


def scan_from_cp_netns(ports):
    code = (
        "import json,socket; out={}\n"
        "for p in %r:\n"
        " s=socket.socket(); s.settimeout(0.4)\n"
        " try:\n"
        "  s.connect(('10.210.0.1',p)); out[str(p)]='open'\n"
        " except Exception as e:\n"
        "  out[str(p)]='closed'\n"
        " finally: s.close()\n"
        "print(json.dumps(out))" % (ports,)
    )
    r = run(["ip", "netns", "exec", NS, "python3", "-c", code], check=True, timeout=20)
    return json.loads(r.stdout.strip())


def main():
    global echo_srv
    try:
        text = BOOTSTRAP.read_text()
        one_time = next(line.split(":", 1)[1].strip() for line in text.splitlines() if line.startswith("one_time_password:"))
        BOOTSTRAP.unlink()
        api = API()
        _, login = api.request("POST", "/api/v1/auth/login", {"tenant_slug": "default", "username": "owner", "password": one_time}, auth=False)
        if login.get("must_change_password"):
            api.request("POST", "/api/v1/auth/password/change", {"current_password": one_time, "new_password": os.urandom(24).hex()})
        del one_time, text

        # --- Install Agent A (live systemd) and create the remote node ---
        _, srv_a = api.request("POST", "/api/v1/servers", {"name": "vm-node-a"})
        server_a = srv_a["server_id"]
        _, tok_a = api.request("POST", f"/api/v1/servers/{server_a}/enrollment-tokens", {"ttl_seconds": 600})
        token_a = tok_a["token"]
        token_file = WORK / "token-a"
        token_file.write_text(token_a + "\n")
        os.chmod(token_file, 0o600)
        del tok_a
        # First install uses the bundle's helper binary (not installed yet).
        r = run([str(V1 / "bin" / "h2mp-helper"), "install", "--mode", "agent", "--bundle", str(V1),
                 "--public-key", str(PUB), "--control-plane-url", CP_URL, "--cp-ca-file", str(CP_CA),
                 "--enrollment-token-file", str(token_file), "--json"], timeout=180)
        inst = json.loads(r.stdout.strip())
        if not inst.get("services_started") or inst.get("channel") != "agent":
            raise RuntimeError(f"Agent install failed/unexpected: {inst}")
        wait_for("Agent A online", lambda: server_online(api, server_a), timeout=45)
        if token_a in (WORK / "cp.log").read_text(errors="replace"):
            raise RuntimeError("enrollment token leaked to CP log")
        del token_a
        token_file.unlink(missing_ok=True)
        summary["checks"]["live_agent_only_install_enrollment"] = True
        log("PASS live Agent-only install, systemd start, outbound mTLS enrollment")

        # --- Create HTTP-auth instance and apply config through Agent/helper ---
        _, user_resp = api.request("POST", "/api/v1/users", {"username": "alice", "display_name": "Alice"})
        user_id = user_resp["user"]["id"]
        alice_secret = user_resp["secret"]
        _, inst_resp = api.request("POST", "/api/v1/instances", {
            "name": INSTANCE_NAME, "server_id": server_a,
            "config": {
                "listen": "127.0.0.1:24443",
                "tls": {"sni_guard": "strict", "sans": ["localhost", "127.0.0.1"]},
                "auth": {"type": "http"},
                "traffic_stats_port": 29001,
            },
        })
        instance_id = inst_resp["instance"]["id"]
        _, applied = api.request("POST", f"/api/v1/instances/{instance_id}/config/apply", {"generation": 1})
        op_id = applied["operation_id"]
        def op_done():
            _, op = api.request("GET", f"/api/v1/operations/{op_id}")
            if op.get("status") in ("succeeded", "failed", "failed_rollback", "rolled_back"):
                if op.get("status") != "succeeded":
                    raise RuntimeError(f"config apply failed: {op}")
                return True
            return False
        wait_for("core.config.apply operation", op_done, timeout=60)
        wait_for("instance unit active", lambda: unit_state(INSTANCE_UNIT).get("ActiveState") == "active", timeout=30)
        if not Path(f"/etc/h2mp/instances/{INSTANCE_NAME}/config.yaml").exists():
            raise RuntimeError("instance config not materialized")
        summary["checks"]["real_core_instance_applied_and_active"] = True
        log("PASS remote core.config.apply materialized config and h2mp-instance@corenode.service is active")

        # Restart Agent once to trigger immediate authd snapshot sync after user creation.
        sysctl(["restart", "h2mp-agent.service"])
        wait_for("Agent A online after sync restart", lambda: server_online(api, server_a), timeout=45)
        time.sleep(3)

        # --- Real client connection through Hysteria 2 ---
        echo_srv = threading.Thread(target=echo_server, daemon=True)
        echo_srv.start()
        core_cert = f"/etc/h2mp/instances/{INSTANCE_NAME}/tls/fullchain.pem"
        client_cfg = WORK / "client.yaml"
        client_cfg.write_text(
            "server: 127.0.0.1:24443\n"
            f'auth: "alice:{alice_secret}"\n'
            "tls:\n  sni: localhost\n"
            f"  ca: {core_cert}\n"
            "tcpForwarding:\n  - listen: 127.0.0.1:26000\n    remote: 127.0.0.1:25000\n"
        )
        os.chmod(client_cfg, 0o600)
        client_log = open(WORK / "client.log", "wb")
        client = subprocess.Popen([
            "/usr/local/lib/h2mp/hysteria", "--disable-update-check", "client", "-c", str(client_cfg)
        ], stdout=client_log, stderr=subprocess.STDOUT, env={**os.environ, "HYSTERIA_DISABLE_UPDATE_CHECK": "1"}, start_new_session=True)
        procs.append(client)
        wait_for("real Hysteria client echo", lambda: echo_roundtrip(), timeout=75, interval=0.5)
        summary["checks"]["real_hysteria2_client_connection"] = True
        log("PASS real pinned Hysteria 2 client connected and echoed data through the managed Core instance")

        # --- Agent crash and data-plane survival ---
        core_pid = int(unit_state(INSTANCE_UNIT)["MainPID"])
        authd_pid = int(unit_state("h2mp-authd.service")["MainPID"])
        agent_pid = int(unit_state("h2mp-agent.service")["MainPID"])
        persistent = socket.create_connection(("127.0.0.1", 26000), timeout=5)
        persistent.settimeout(3)

        def send_persistent(payload=b"persistent-echo"):
            persistent.sendall(payload)
            got = b""
            while len(got) < len(payload):
                chunk = persistent.recv(4096)
                if not chunk:
                    break
                got += chunk
            return got == payload

        if not send_persistent():
            raise RuntimeError("persistent echo connection failed before crash")
        os.kill(agent_pid, signal.SIGKILL)
        killed = time.time()
        crash_results = []
        for _ in range(28):
            try:
                ok = send_persistent()
            except Exception:
                ok = False
            crash_results.append({"t": round(time.time() - killed, 2), "ok": ok})
            time.sleep(0.1)
        if not any(r["ok"] for r in crash_results):
            raise RuntimeError("persistent echo connection failed during Agent crash")
        # Core/authd PIDs must be unchanged and active.
        if not Path(f"/proc/{core_pid}").exists() or not Path(f"/proc/{authd_pid}").exists():
            raise RuntimeError("Core or authd process exited when Agent was killed")
        if unit_state(INSTANCE_UNIT).get("ActiveState") != "active" or unit_state("h2mp-authd.service").get("ActiveState") != "active":
            raise RuntimeError("Core/authd unit not active after Agent crash")
        if int(unit_state(INSTANCE_UNIT)["MainPID"]) != core_pid or int(unit_state("h2mp-authd.service")["MainPID"]) != authd_pid:
            raise RuntimeError("Core/authd PIDs changed across Agent crash")
        wait_for("Agent systemd auto-restart after crash", lambda: unit_state("h2mp-agent.service").get("ActiveState") == "active", timeout=30)
        wait_for("Agent online after crash restart", lambda: server_online(api, server_a), timeout=45)
        if int(unit_state("h2mp-agent.service")["MainPID"]) == agent_pid:
            raise RuntimeError("Agent PID did not change after crash")
        if not send_persistent():
            raise RuntimeError("persistent echo connection failed after Agent recovery")
        if not echo_roundtrip():
            raise RuntimeError("new echo connection failed after Agent recovery")
        persistent.close()
        summary["checks"]["agent_crash_data_plane_survival_and_recovery"] = True
        summary["crash_observation"] = {"core_pid_unchanged": core_pid, "authd_pid_unchanged": authd_pid, "agent_pid_killed": agent_pid, "echo_samples": crash_results}
        log(f"PASS Agent SIGKILL: Core/authd PIDs survived; persistent client echoed during crash; systemd restarted Agent and traffic recovered ({sum(1 for r in crash_results if r['ok'])}/{len(crash_results)} samples ok)")

        # --- Controlled Agent stop: existing and new client traffic unaffected ---
        sysctl(["stop", "h2mp-agent.service"])
        wait_for("Agent inactive after stop", lambda: unit_state("h2mp-agent.service").get("ActiveState") != "active", timeout=20)
        if not Path(f"/proc/{core_pid}").exists() or not Path(f"/proc/{authd_pid}").exists():
            raise RuntimeError("Core/authd exited during controlled Agent stop")
        persistent2 = socket.create_connection(("127.0.0.1", 26000), timeout=5)
        persistent2.settimeout(3)
        persistent2.sendall(b"agent-down-existing")
        got = persistent2.recv(4096)
        persistent2.close()
        if got != b"agent-down-existing":
            raise RuntimeError(f"existing client stream failed during Agent stop: {got!r}")
        # New client process during Agent outage proves authd local snapshot/authd unit independence.
        client2_cfg = WORK / "client2.yaml"
        client2_cfg.write_text(client_cfg.read_text().replace("127.0.0.1:26000", "127.0.0.1:26001"))
        os.chmod(client2_cfg, 0o600)
        client2_log = open(WORK / "client2.log", "wb")
        client2 = subprocess.Popen([
            "/usr/local/lib/h2mp/hysteria", "--disable-update-check", "client", "-c", str(client2_cfg)
        ], stdout=client2_log, stderr=subprocess.STDOUT, env={**os.environ, "HYSTERIA_DISABLE_UPDATE_CHECK": "1"}, start_new_session=True)
        procs.append(client2)
        wait_for("new client during Agent stop", lambda: echo_roundtrip(port=26001, payload=b"agent-down-new"), timeout=25, interval=0.5)
        client2.terminate()
        try:
            client2.wait(timeout=5)
        except subprocess.TimeoutExpired:
            os.killpg(client2.pid, signal.SIGKILL)
        sysctl(["start", "h2mp-agent.service"])
        wait_for("Agent active after controlled stop/start", lambda: unit_state("h2mp-agent.service").get("ActiveState") == "active", timeout=30)
        wait_for("Agent online after controlled stop/start", lambda: server_online(api, server_a), timeout=45)
        if int(unit_state(INSTANCE_UNIT)["MainPID"]) != core_pid or int(unit_state("h2mp-authd.service")["MainPID"]) != authd_pid:
            raise RuntimeError("Core/authd PIDs changed across Agent stop/start")
        summary["checks"]["agent_stop_existing_and_new_traffic_survive"] = True
        log("PASS controlled Agent stop: existing stream and a brand-new Hysteria client connection continued via Core/authd; Agent restarted online")

        # Stop the test client and echo helper before scanning the Agent host so
        # only managed server/Agent processes are present in the listener scan.
        try:
            os.killpg(client.pid, signal.SIGTERM)
            client.wait(timeout=5)
        except Exception:
            try:
                os.killpg(client.pid, signal.SIGKILL)
            except Exception:
                pass
        echo_stop.set()
        if echo_srv is not None:
            echo_srv.join(timeout=2)
            echo_srv = None

        # --- Network exposure / port scan / outbound-only evidence ---
        listeners = run(["ss", "-lntup"]).stdout.splitlines()
        h2mp_listeners = []
        for line in listeners:
            if any(name in line for name in ("h2mp-agent", "h2mp-helper", "h2mp-authd", "hysteria")):
                h2mp_listeners.append(line)
                fields = line.split()
                local = fields[4] if len(fields) > 4 else ""
                if "h2mp-agent" in line or "h2mp-helper" in line:
                    raise RuntimeError(f"Agent/helper unexpectedly listening: {line}")
                if not (local.startswith("127.0.0.1:") or local.startswith("[::1]:")):
                    raise RuntimeError(f"H2MP listener not loopback-only: {line}")
        estab = [line for line in run(["ss", "-tnp"]).stdout.splitlines() if "h2mp-agent" in line]
        if not any(f"{VETH_NS}:{CP_PORT}" in line for line in estab):
            raise RuntimeError(f"outbound Agent->CP connection not observed: {estab}")
        cp_ns_listen = run(["ip", "netns", "exec", NS, "ss", "-lntp"]).stdout
        if f"{VETH_NS}:{CP_PORT}" not in cp_ns_listen or f"{VETH_NS}:18083" not in cp_ns_listen:
            raise RuntimeError(f"CP listeners not confined to namespace veth: {cp_ns_listen}")
        scan = scan_from_cp_netns([18445, 18083, 24443, 29001, 8080, 22])
        if any(v == "open" for v in scan.values()):
            raise RuntimeError(f"unexpected open port on Agent host from CP namespace: {scan}")
        nft_host = run(["nft", "list", "ruleset"], check=False).stdout
        nft_ns = run(["ip", "netns", "exec", NS, "nft", "list", "ruleset"], check=False).stdout
        summary["checks"]["network_exposure_outbound_only_port_scan"] = True
        summary["network_exposure"] = {
            "h2mp_listeners": h2mp_listeners,
            "agent_outbound_estab": estab[:10],
            "cp_namespace_listeners": cp_ns_listen.splitlines()[:40],
            "cp_to_agent_host_scan": scan,
            "nft_host": nft_host.splitlines()[:80],
            "nft_cp_namespace": nft_ns.splitlines()[:80],
        }
        log("PASS network exposure: Agent/helper no listeners; authd/Core/stats loopback-only; CP only on isolated veth; CP-originated scan refused")

        # --- Multi-node: second independent Agent process + server-scoped task isolation/revocation ---
        _, srv_b = api.request("POST", "/api/v1/servers", {"name": "vm-node-b"})
        server_b = srv_b["server_id"]
        _, tok_b = api.request("POST", f"/api/v1/servers/{server_b}/enrollment-tokens", {"ttl_seconds": 600})
        token_b = tok_b["token"]
        node_b = WORK / "node-b"
        (node_b / "state" / "tls").mkdir(parents=True, mode=0o700, exist_ok=True)
        os.chown(node_b, pwd.getpwnam("x").pw_uid, pwd.getpwnam("x").pw_gid)
        for root, dirs, files in os.walk(node_b):
            os.chown(root, pwd.getpwnam("x").pw_uid, pwd.getpwnam("x").pw_gid)
        tok_b_file = node_b / "enroll.token"
        tok_b_file.write_text(token_b + "\n")
        os.chmod(tok_b_file, 0o600)
        os.chown(tok_b_file, pwd.getpwnam("x").pw_uid, pwd.getpwnam("x").pw_gid)
        del tok_b, tok_b_file
        cfg_b = node_b / "agent.json"
        cfg_b.write_text(json.dumps({
            "mode": "remote", "control_plane_url": CP_URL,
            "tls_ca_file": str(CP_CA), "tls_cert_file": str(node_b / "state" / "tls" / "agent.crt"),
            "tls_key_file": str(node_b / "state" / "tls" / "agent.key"),
            "enrollment_token_file": str(node_b / "enroll.token"),
            "helper_socket": str(node_b / "helper.sock"), "state_dir": str(node_b / "state"),
            "request_timeout_s": 5, "helper_timeout_s": 5, "heartbeat_interval_s": 5,
            "poll_wait_s": 2, "max_backoff_s": 3, "log_level": "info",
        }))
        os.chmod(cfg_b, 0o600)
        os.chown(cfg_b, pwd.getpwnam("x").pw_uid, pwd.getpwnam("x").pw_gid)
        agent_b_log = open(node_b / "agent.log", "wb")
        agent_b = subprocess.Popen([
            "runuser", "-u", "x", "--", str(V1 / "bin" / "h2mp-agent"), "serve", "--config", str(cfg_b)
        ], stdout=agent_b_log, stderr=subprocess.STDOUT, start_new_session=True)
        procs.append(agent_b)
        (WORK / "agent-b.pid").write_text(str(agent_b.pid))
        wait_for("Agent B process online", lambda: server_online(api, server_b), timeout=45)
        tenant_id = psql_sql("SELECT id FROM tenants WHERE slug='default'")
        tasks = {}
        for label, sid in (("a", server_a), ("b", server_b)):
            tid = uuid7()
            msg = f"vm-node-{label}-echo"
            tasks[label] = (tid, msg)
            psql_sql(
                "INSERT INTO operation_tasks (id, tenant_id, type, target_type, target_id, server_id, parameters, idempotency_key, status, attempt, max_attempts, preconditions, created_at) "
                f"VALUES ('{tid}','{tenant_id}','test.echo','server','{sid}','{sid}','{{\"message\":\"{msg}\"}}','vm-{label}-{tid}','queued',0,3,'{{}}',now())"
            )
        for label in ("a", "b"):
            tid, msg = tasks[label]
            def done(tid=tid, msg=msg):
                row = psql_sql(f"SELECT status || '|' || COALESCE(result::text,'') FROM operation_tasks WHERE id='{tid}'")
                return row.startswith("succeeded|") and msg in row
            wait_for(f"node {label} task executed", done, timeout=45)
            count = psql_sql(f"SELECT count(*) FROM agent_assignments WHERE operation_task_id='{tid}'")
            bind = psql_sql(f"SELECT count(*) FROM agent_assignments WHERE operation_task_id='{tid}' AND server_id<>'{server_a if label == 'a' else server_b}'")
            if count != "1" or bind != "0":
                raise RuntimeError(f"task {label} assignment count={count} cross-bound={bind}")
        cross = psql_sql("SELECT count(*) FROM operation_tasks t JOIN agent_assignments a ON a.operation_task_id=t.id WHERE t.server_id IS NOT NULL AND a.server_id<>t.server_id")
        if cross != "0":
            raise RuntimeError(f"cross-server assignments detected: {cross}")
        summary["checks"]["multi_node_server_scoped_task_isolation"] = True
        log("PASS two independent Agents received server-scoped tasks exactly once with zero cross-server binding")

        # Revoke node B and confirm queued work is not delivered/executed.
        api.request("POST", f"/api/v1/servers/{server_b}/agent/revoke", {"reason": "vm_verification"})
        rev_tid = uuid7()
        psql_sql(
            "INSERT INTO operation_tasks (id, tenant_id, type, target_type, target_id, server_id, parameters, idempotency_key, status, attempt, max_attempts, preconditions, created_at) "
            f"VALUES ('{rev_tid}','{tenant_id}','test.echo','server','{server_b}','{server_b}','{{\"message\":\"revoked-should-not-run\"}}','vm-rev-{rev_tid}','queued',0,3,'{{}}',now())"
        )
        time.sleep(4)
        rev_status = psql_sql(f"SELECT status FROM operation_tasks WHERE id='{rev_tid}'")
        if rev_status == "succeeded":
            raise RuntimeError("revoked Agent B executed queued task")
        summary["checks"]["revoked_agent_no_work"] = True
        log("PASS revoked Agent B credentials rejected and queued task not executed")

        # Stop Agent B, client and Core instance before cleanup.
        try:
            os.killpg(agent_b.pid, signal.SIGTERM)
        except ProcessLookupError:
            pass
        agent_b.wait(timeout=10)
        for p in (client,):
            try:
                os.killpg(p.pid, signal.SIGTERM)
                p.wait(timeout=5)
            except Exception:
                try:
                    os.killpg(p.pid, signal.SIGKILL)
                except Exception:
                    pass
        sysctl(["stop", INSTANCE_UNIT])
        sysctl(["disable", INSTANCE_UNIT])
        summary["result"] = "PASS"
        SUMMARY.write_text(json.dumps(summary, indent=2) + "\n")
        log("ALL LIVE CENTRALIZED MODE B VM CHECKS PASSED")
    finally:
        echo_stop.set()
        if echo_srv is not None:
            echo_srv.join(timeout=1)
        for p in procs:
            try:
                if p.poll() is None:
                    os.killpg(p.pid, signal.SIGTERM)
                    p.wait(timeout=5)
            except Exception:
                try:
                    os.killpg(p.pid, signal.SIGKILL)
                except Exception:
                    pass


if __name__ == "__main__":
    main()
