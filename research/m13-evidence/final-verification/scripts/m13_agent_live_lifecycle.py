#!/usr/bin/env python3
"""Live Agent-only systemd lifecycle verification (M13 final campaign)."""
import grp
import hashlib
import http.cookiejar
import json
import os
import pwd
import secrets
import ssl
import stat
import subprocess
import time
import urllib.error
import urllib.request
from pathlib import Path

WORK = Path(os.environ["H2MP_LIFECYCLE_WORK"])
V1 = Path(os.environ["H2MP_LIFECYCLE_V1"])
V2 = Path(os.environ["H2MP_LIFECYCLE_V2"])
PUB = Path(os.environ["H2MP_LIFECYCLE_PUB"])
CP_CA = Path(os.environ["H2MP_LIFECYCLE_CP_CA"])
CP_URL = os.environ["H2MP_LIFECYCLE_CP_URL"]
API_URL = os.environ["H2MP_LIFECYCLE_API_URL"]
BOOTSTRAP = Path(os.environ["H2MP_LIFECYCLE_BOOTSTRAP"])
SUMMARY = Path(os.environ["H2MP_LIFECYCLE_SUMMARY"])
NS = os.environ["H2MP_LIFECYCLE_NS"]
VETH_HOST = os.environ["H2MP_LIFECYCLE_VETH_HOST"]
VETH_NS = os.environ["H2MP_LIFECYCLE_VETH_NS"]
CP_PORT = os.environ["H2MP_LIFECYCLE_CP_PORT"]

HELPER = "/usr/local/lib/h2mp/h2mp-helper"
summary = {
    "environment": {
        "os": "Ubuntu 24.04.5 LTS (WSL2)",
        "systemd": "255",
        "kernel": os.uname().release,
        "architecture": os.uname().machine,
        "topology": "live Agent-only systemd host; Control Plane in isolated network namespace via veth",
    },
    "checks": {},
}


def log(msg):
    print(f"[lifecycle] {msg}", flush=True)


def run(args, check=True, timeout=120):
    r = subprocess.run(args, capture_output=True, text=True, timeout=timeout)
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
            with self.opener.open(req, timeout=15) as resp:
                raw = resp.read()
                return resp.status, (json.loads(raw) if raw else None)
        except urllib.error.HTTPError as e:
            raw = e.read().decode(errors="replace")
            raise RuntimeError(f"{method} {path} -> {e.code} {raw[:300]}")


def server_view(api, server_id):
    _, data = api.request("GET", "/api/v1/servers")
    for item in data["items"]:
        if item["server_id"] == server_id:
            return item
    raise RuntimeError("server not found")


def agent_version(api, server_id):
    _, data = api.request("GET", f"/api/v1/servers/{server_id}/agent")
    return data.get("agent_version")


def server_online(api, server_id):
    item = server_view(api, server_id)
    return bool(item.get("agent_id") and item.get("status") == "online")


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def assert_owner_mode(path, mode, uid=None, gid=None):
    st = os.stat(path)
    got_mode = oct(stat.S_IMODE(st.st_mode))
    if got_mode != mode:
        raise RuntimeError(f"{path} mode {got_mode} want {mode}")
    if uid is not None and st.st_uid != uid:
        raise RuntimeError(f"{path} uid {st.st_uid} want {uid}")
    if gid is not None and st.st_gid != gid:
        raise RuntimeError(f"{path} gid {st.st_gid} want {gid}")


def helper_json(args, timeout=180, helper=HELPER):
    r = run([helper, *args, "--json"], timeout=timeout)
    try:
        return json.loads(r.stdout.strip())
    except Exception as exc:
        raise RuntimeError(f"invalid helper JSON for {args}: stdout={r.stdout[:500]} stderr={r.stderr[:500]} err={exc}")


def helper_doctor_ok():
    r = run([HELPER, "doctor", "--mode", "agent", "--json"])
    data = json.loads(r.stdout.strip())
    if not data.get("ok"):
        failed = [c for c in data.get("checks", []) if not c.get("ok")]
        raise RuntimeError(f"helper doctor failed: {failed}")
    return data


def active_units():
    for unit in ("h2mp-authd.service", "h2mp-helper.service", "h2mp-agent.service"):
        st = unit_state(unit)
        if st.get("ActiveState") != "active" or st.get("SubState") != "running":
            raise RuntimeError(f"{unit} not active/running: {st}")
        if st.get("UnitFileState") != "enabled":
            raise RuntimeError(f"{unit} not enabled: {st}")
    if unit_state("h2mp-server.service").get("LoadState") != "not-found":
        raise RuntimeError("h2mp-server unit unexpectedly present")


def main():
    text = BOOTSTRAP.read_text()
    one_time = next(line.split(":", 1)[1].strip() for line in text.splitlines() if line.startswith("one_time_password:"))
    BOOTSTRAP.unlink()
    api = API()
    _, login = api.request("POST", "/api/v1/auth/login", {"tenant_slug": "default", "username": "owner", "password": one_time}, auth=False)
    if login.get("must_change_password"):
        api.request("POST", "/api/v1/auth/password/change", {"current_password": one_time, "new_password": secrets.token_urlsafe(28)})
    del one_time

    _, srv = api.request("POST", "/api/v1/servers", {"name": "lifecycle-node"})
    server_id = srv["server_id"]
    _, tok = api.request("POST", f"/api/v1/servers/{server_id}/enrollment-tokens", {"ttl_seconds": 600})
    token = tok["token"]
    token_path = WORK / "enroll.token"
    token_path.write_text(token + "\n")
    os.chmod(token_path, 0o600)
    del tok

    # --- Fresh Agent-only installation ---
    res = helper_json([
        "install", "--mode", "agent", "--bundle", str(V1), "--public-key", str(PUB),
        "--control-plane-url", CP_URL, "--cp-ca-file", str(CP_CA),
        "--enrollment-token-file", str(token_path),
    ], helper=str(V1 / "bin" / "h2mp-helper"))
    if res.get("channel") != "agent" or res.get("version") != "1.0.0-m13" or not res.get("services_started"):
        raise RuntimeError(f"unexpected install result: {res}")
    agent_uid = pwd.getpwnam("h2mp-agent").pw_uid
    agent_gid = pwd.getpwnam("h2mp-agent").pw_gid
    h2mp_gid = grp.getgrnam("h2mp").gr_gid
    token_file = Path("/var/lib/h2mp-agent/enroll.token")
    wait_for("Agent enrollment/heartbeat online", lambda: server_online(api, server_id), timeout=45)
    wait_for("one-time enrollment token removed", lambda: not token_file.exists(), timeout=15)
    cert_path = Path("/var/lib/h2mp-agent/tls/agent.crt")
    key_path = Path("/var/lib/h2mp-agent/tls/agent.key")
    if not cert_path.exists() or not key_path.exists():
        raise RuntimeError("Agent mTLS cert/key missing after enrollment")
    if token in (WORK / "cp.log").read_text(errors="replace"):
        raise RuntimeError("enrollment token leaked to CP log")
    del token
    token_path.unlink(missing_ok=True)
    summary["checks"]["fresh_install_and_mtls_enrollment"] = True
    log("PASS fresh Agent-only signed install, services started, outbound mTLS enrollment and token removal")

    active_units()
    helper_doctor_ok()
    summary["checks"]["systemd_units_active_enabled"] = True
    summary["checks"]["doctor_ok"] = True
    log("PASS systemd units h2mp-authd/helper/agent active+enabled; doctor ok")

    if Path("/usr/local/lib/h2mp/h2mp-server").exists() or Path("/etc/systemd/system/h2mp-server.service").exists():
        raise RuntimeError("Control Plane artifact installed on Agent-only host")
    for path in ("/usr/local/lib/h2mp/h2mp-agent", "/etc/systemd/system/h2mp-agent.service"):
        if not Path(path).exists():
            raise RuntimeError(f"missing expected Agent asset {path}")
    assert_owner_mode("/etc/h2mp/agent.json", "0o600", agent_uid, agent_gid)
    assert_owner_mode("/etc/h2mp/agent-cp-ca.pem", "0o644", 0, 0)
    assert_owner_mode("/var/lib/h2mp-agent", "0o700", agent_uid, agent_gid)
    assert_owner_mode("/var/lib/h2mp-agent/tls", "0o700", agent_uid, agent_gid)
    assert_owner_mode(str(key_path), "0o600", agent_uid, agent_gid)
    st = os.stat(cert_path)
    if stat.S_IMODE(st.st_mode) & 0o077:
        raise RuntimeError(f"Agent cert mode too open: {oct(stat.S_IMODE(st.st_mode))}")
    assert_owner_mode("/usr/local/lib/h2mp/h2mp-agent", "0o755", 0, 0)
    assert_owner_mode("/etc/systemd/system/h2mp-agent.service", "0o644", 0, 0)
    summary["checks"]["agent_only_no_control_plane_and_modes"] = True
    log("PASS Agent-only layout: no h2mp-server binary/unit; 0600/0700 key/token/config modes verified")

    # Privilege separation: Agent unprivileged, helper root, fixed users nologin.
    agent_pid = int(unit_state("h2mp-agent.service")["MainPID"])
    helper_pid = int(unit_state("h2mp-helper.service")["MainPID"])
    agent_proc_user = run(["ps", "-o", "user=", "-p", str(agent_pid)]).stdout.strip()
    helper_proc_user = run(["ps", "-o", "user=", "-p", str(helper_pid)]).stdout.strip()
    if agent_proc_user != "h2mp-agent" or helper_proc_user != "root":
        raise RuntimeError(f"unexpected service users agent={agent_proc_user} helper={helper_proc_user}")
    for user in ("h2mp", "h2mp-agent", "h2mp-authd", "hysteria"):
        shell = pwd.getpwnam(user).pw_shell
        if not shell.endswith("nologin") and not shell.endswith("false"):
            raise RuntimeError(f"service user {user} has shell {shell}")
    connect = "import socket; s=socket.socket(socket.AF_UNIX); s.settimeout(2); s.connect('/run/h2mp/helper.sock')"
    run(["setpriv", f"--reuid={agent_uid}", f"--regid={agent_gid}", f"--groups={agent_gid},{h2mp_gid}", "python3", "-c", connect])
    denied = run(["setpriv", "--reuid=65534", "--regid=65534", "--clear-groups", "python3", "-c", connect], check=False)
    if denied.returncode == 0:
        raise RuntimeError("unprivileged nobody connected to helper socket")
    summary["checks"]["privilege_separation_and_helper_peercred"] = True
    log("PASS Agent runs unprivileged h2mp-agent, helper root; helper socket allows Agent group and denies nobody")

    # Listener/outbound exposure check on Agent host.
    listeners = run(["ss", "-lntup"]).stdout.splitlines()
    for line in listeners:
        if "h2mp-agent" in line or "h2mp-helper" in line:
            raise RuntimeError(f"unexpected TCP/UDP listener for Agent/helper: {line}")
        if "h2mp-authd" in line:
            fields = line.split()
            local = fields[4] if len(fields) > 4 else ""
            if not (local.startswith("127.0.0.1:") or local.startswith("[::1]:")):
                raise RuntimeError(f"h2mp-authd listener not loopback-only: {line}")
    estab = run(["ss", "-tnp"]).stdout
    if "h2mp-agent" not in estab or f"{VETH_NS}:{CP_PORT}" not in estab:
        raise RuntimeError(f"Agent outbound mTLS connection not observed: {estab[:1200]}")
    ns_listeners = run(["ip", "netns", "exec", NS, "ss", "-lntp"]).stdout
    if f"{VETH_NS}:{CP_PORT}" not in ns_listeners:
        raise RuntimeError(f"CP not listening in isolated namespace: {ns_listeners}")
    summary["checks"]["outbound_only_no_inbound_agent_listener"] = True
    log("PASS port scan/listeners: no h2mp-agent/helper listeners; h2mp-authd loopback-only; outbound ESTAB to isolated CP")
    summary["listener_scan"] = {"host_lines": listeners[:120], "agent_estab_sample": [l for l in estab.splitlines() if "h2mp-agent" in l][:10], "cp_namespace_lines": ns_listeners.splitlines()[:40]}

    verify = run(["systemd-analyze", "verify", "/etc/systemd/system/h2mp-agent.service", "/etc/systemd/system/h2mp-helper.service", "/etc/systemd/system/h2mp-authd.service", "/etc/systemd/system/h2mp-instance@.service"], check=False)
    if verify.returncode != 0:
        raise RuntimeError(f"systemd-analyze verify failed: {verify.stderr[:1000]}")
    summary["checks"]["systemd_analyze_verify"] = True
    log("PASS systemd-analyze verify clean for Agent-only units")

    # --- Agent restart preserves identity/certificate ---
    cert_hash = sha256_file(cert_path)
    agent_id = server_view(api, server_id).get("agent_id")
    sysctl(["restart", "h2mp-agent.service"])
    wait_for("Agent active after restart", lambda: unit_state("h2mp-agent.service").get("ActiveState") == "active", timeout=20)
    wait_for("Agent online after restart", lambda: server_online(api, server_id), timeout=45)
    if sha256_file(cert_path) != cert_hash or server_view(api, server_id).get("agent_id") != agent_id:
        raise RuntimeError("Agent identity/certificate changed across restart")
    if token_file.exists():
        raise RuntimeError("token file recreated after restart")
    summary["checks"]["agent_restart_recovery"] = True
    log("PASS Agent restart recovered online with same mTLS certificate/identity")

    # --- Upgrade to v1.0.0-m12.1 ---
    up = helper_json(["upgrade", "--mode", "agent", "--bundle", str(V2), "--public-key", str(PUB)])
    if up.get("version") != "1.0.0-m13.1" or up.get("upgraded_from") != "1.0.0-m13" or not up.get("services_started"):
        raise RuntimeError(f"unexpected upgrade result: {up}")
    active_units()
    wait_for("v2 Agent online", lambda: server_online(api, server_id), timeout=45)
    wait_for("v2 Agent version reported", lambda: agent_version(api, server_id) == "1.0.0-m13.1", timeout=45)
    meta = json.loads(Path("/var/lib/h2mp/install.json").read_text())
    if meta.get("version") != "1.0.0-m13.1" or meta.get("channel") != "agent":
        raise RuntimeError(f"unexpected v2 metadata: {meta}")
    if sha256_file("/usr/local/lib/h2mp/h2mp-agent") != sha256_file(V2 / "bin" / "h2mp-agent"):
        raise RuntimeError("v2 Agent binary hash mismatch")
    snaps = sorted(Path("/var/lib/h2mp/upgrade-snapshots").glob("pre-*"), key=lambda p: p.stat().st_mtime)
    if not snaps:
        raise RuntimeError("no pre-upgrade snapshot created")
    snapshot = snaps[-1]
    summary["checks"]["live_systemd_upgrade_newer_signed_artifact"] = True
    log("PASS live systemd upgrade 1.0.0-m13 -> 1.0.0-m13.1 with snapshot and new version heartbeat")

    # --- Rollback to previous valid artifact ---
    rb = helper_json(["upgrade", "--mode", "agent", "--rollback", "--snapshot-dir", str(snapshot), "--confirm"])
    if not rb.get("rolled_back") or rb.get("channel") != "agent":
        raise RuntimeError(f"unexpected rollback result: {rb}")
    active_units()
    wait_for("rolled-back Agent online", lambda: server_online(api, server_id), timeout=45)
    wait_for("rolled-back Agent version reported", lambda: agent_version(api, server_id) == "1.0.0-m13", timeout=45)
    meta = json.loads(Path("/var/lib/h2mp/install.json").read_text())
    if meta.get("version") != "1.0.0-m13":
        raise RuntimeError(f"unexpected rollback metadata: {meta}")
    if sha256_file("/usr/local/lib/h2mp/h2mp-agent") != sha256_file(V1 / "bin" / "h2mp-agent"):
        raise RuntimeError("rollback Agent binary hash mismatch")
    summary["checks"]["live_systemd_rollback"] = True
    log("PASS live systemd rollback restored 1.0.0-m13 binary/units and online heartbeat")

    # --- Uninstall preserving config/data, then reinstall with existing creds ---
    un = helper_json(["uninstall", "--mode", "agent"])
    if not un.get("uninstalled") or un.get("purge_config") or un.get("purge_data"):
        raise RuntimeError(f"unexpected uninstall result: {un}")
    for path in ("/usr/local/lib/h2mp/h2mp-agent", "/usr/local/lib/h2mp/h2mp-helper", "/usr/local/lib/h2mp/h2mp-authd", "/etc/systemd/system/h2mp-agent.service", "/etc/systemd/system/h2mp-helper.service", "/etc/systemd/system/h2mp-authd.service"):
        if Path(path).exists():
            raise RuntimeError(f"uninstall left application asset {path}")
    for path in ("/etc/h2mp/agent.json", "/etc/h2mp/agent-cp-ca.pem", str(cert_path), str(key_path)):
        if not Path(path).exists():
            raise RuntimeError(f"default uninstall removed preserved path {path}")
    for user in ("h2mp", "h2mp-agent", "h2mp-authd", "hysteria"):
        pwd.getpwnam(user)
    if unit_state("h2mp-agent.service").get("ActiveState") == "active":
        raise RuntimeError("h2mp-agent still active after uninstall")
    summary["checks"]["default_uninstall_preserves_config_data"] = True
    log("PASS default uninstall removed app/units/services but preserved config, credentials and users")

    reinstall = helper_json([
        "install", "--mode", "agent", "--bundle", str(V1), "--public-key", str(PUB),
        "--control-plane-url", CP_URL, "--cp-ca-file", str(CP_CA),
    ], helper=str(V1 / "bin" / "h2mp-helper"))
    if not reinstall.get("services_started"):
        raise RuntimeError(f"reinstall services not started: {reinstall}")
    active_units()
    wait_for("reinstalled Agent online with existing identity", lambda: server_online(api, server_id), timeout=45)
    if sha256_file(cert_path) != cert_hash or server_view(api, server_id).get("agent_id") != agent_id:
        raise RuntimeError("reinstall did not preserve Agent identity/certificate")
    summary["checks"]["reinstall_with_existing_identity"] = True
    log("PASS reinstall reconnected with preserved mTLS certificate/identity without a new enrollment token")

    # --- Final purge cleanup ---
    purge = helper_json(["uninstall", "--mode", "agent", "--purge-config", "--purge-data", "--remove-users", "--confirm-purge"])
    if not purge.get("uninstalled") or not purge.get("purge_config") or not purge.get("purge_data") or not purge.get("remove_users"):
        raise RuntimeError(f"unexpected purge result: {purge}")
    for path in ("/etc/h2mp", "/etc/h2mp-authd", "/var/lib/h2mp", "/var/lib/h2mp-agent", "/var/lib/h2mp-authd", "/usr/local/lib/h2mp", "/usr/local/bin/h2mp", "/run/h2mp", "/run/h2mp-authd", "/run/h2mp-agent"):
        if os.path.lexists(path):
            raise RuntimeError(f"purge left path {path}")
    for user in ("h2mp", "h2mp-agent", "h2mp-authd", "hysteria"):
        try:
            pwd.getpwnam(user)
            raise RuntimeError(f"purge left user {user}")
        except KeyError:
            pass
    for unit in ("h2mp-agent.service", "h2mp-helper.service", "h2mp-authd.service", "h2mp-server.service"):
        if Path("/etc/systemd/system/" + unit).exists():
            raise RuntimeError(f"purge left unit {unit}")
    summary["checks"]["purge_uninstall_cleanup"] = True
    log("PASS purge uninstall removed Agent binaries/units/config/data/users and left no Control Plane assets")

    summary["result"] = "PASS"
    SUMMARY.write_text(json.dumps(summary, indent=2) + "\n")
    log("ALL AGENT SYSTEMD LIFECYCLE CHECKS PASSED")


if __name__ == "__main__":
    main()
