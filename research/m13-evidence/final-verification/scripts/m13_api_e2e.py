#!/usr/bin/env python3
"""M11 installed-standalone API/core E2E checks (stdlib only).

Runs against the real installed services on 127.0.0.1:8080:
  * authenticated health dependencies
  * real pinned Core client echo via the running instance unit
  * traffic accounting usage + quota read/write
  * certificate generate/verify/assign with real Core hot reload (PID unchanged)
  * firewall managed rule apply/observe/rollback on real nftables
  * port allocation/check/release
  * hopping profile preview/apply/disable
Secrets are read from files and never printed.
"""
import hashlib
import json
import os
import socket
import ssl
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request


def log(msg):
    print(msg, flush=True)


def fail(msg):
    print("FAIL: " + msg, flush=True)
    sys.exit(1)


class APIClient:
    def __init__(self, base):
        self.base = base.rstrip("/")
        self.session = ""
        self.csrf = ""

    def raw(self, method, path, body=None, expect=None, timeout=20):
        data = None
        headers = {"Accept": "application/json", "Origin": self.base}
        if body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        if self.session:
            headers["Cookie"] = "h2mp_session=%s; h2mp_csrf=%s" % (self.session, self.csrf)
        if method not in ("GET", "HEAD"):
            headers["X-CSRF-Token"] = self.csrf
        req = urllib.request.Request(self.base + path, data=data, headers=headers, method=method)
        try:
            resp = urllib.request.urlopen(req, timeout=timeout)
            status = resp.status
            resp_headers = resp.headers
            payload = resp.read()
        except urllib.error.HTTPError as exc:
            status = exc.code
            resp_headers = exc.headers
            payload = exc.read()
        if expect is not None and status not in expect:
            raise AssertionError("%s %s returned HTTP %d: %s" % (method, path, status, payload[:500]))
        parsed = None
        if payload:
            try:
                parsed = json.loads(payload)
            except Exception:
                parsed = payload
        return status, resp_headers, parsed

    def login(self, username, password):
        status, headers, body = self.raw(
            "POST", "/api/v1/auth/login",
            {"tenant_slug": "default", "username": username, "password": password},
            expect=(200,),
        )
        cookies = {}
        for header in headers.get_all("Set-Cookie") or []:
            first = header.split(";", 1)[0]
            if "=" in first:
                name, value = first.split("=", 1)
                cookies[name] = value
        self.session = cookies.get("h2mp_session", "")
        self.csrf = cookies.get("h2mp_csrf", "")
        if not self.session or not self.csrf:
            fail("login did not return session/CSRF cookies")
        if body.get("totp_required"):
            fail("unexpected TOTP challenge in M11 test")
        log("PASS: API owner login (session/CSRF cookies received)")

    def request(self, method, path, body=None, expect=(200,)):
        return self.raw(method, path, body, expect=expect)[2]

    def wait_operation(self, op_id, timeout=45):
        deadline = time.time() + timeout
        last = None
        while time.time() < deadline:
            op = self.request("GET", "/api/v1/operations/" + op_id)
            last = op
            status = op.get("status")
            if status == "succeeded":
                return op
            if status in ("failed", "cancelled", "expired"):
                raise AssertionError("operation %s ended %s: error=%s result=%s" % (op_id, status, op.get("error_code"), op.get("result")))
            time.sleep(0.4)
        raise AssertionError("operation %s timed out: %s" % (op_id, last))

    def accepted(self, method, path, body=None, expect=(202,)):
        accepted = self.request(method, path, body, expect=expect)
        op_id = accepted.get("operation_id")
        if not op_id:
            raise AssertionError("response missing operation_id: %s" % accepted)
        return self.wait_operation(op_id)


def start_echo_server(port, stop_event, ready_event):
    srv = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    srv.bind(("127.0.0.1", port))
    srv.listen(16)
    srv.settimeout(0.3)
    ready_event.set()

    def handle(conn):
        try:
            conn.settimeout(3)
            while True:
                data = conn.recv(4096)
                if not data:
                    break
                conn.sendall(data)
        except Exception:
            pass
        finally:
            try:
                conn.close()
            except Exception:
                pass

    def loop():
        while not stop_event.is_set():
            try:
                conn, _ = srv.accept()
            except socket.timeout:
                continue
            except OSError:
                break
            threading.Thread(target=handle, args=(conn,), daemon=True).start()
        try:
            srv.close()
        except Exception:
            pass

    threading.Thread(target=loop, daemon=True).start()


def core_echo(secret, cert_path, label, echo_port, forward_port, workdir):
    os.makedirs(workdir, mode=0o700, exist_ok=True)
    stop_event = threading.Event()
    ready = threading.Event()
    start_echo_server(echo_port, stop_event, ready)
    if not ready.wait(5):
        fail("echo server did not start")
    cfg_path = os.path.join(workdir, "client-%s.yaml" % label)
    client_log = os.path.join(workdir, "client-%s.log" % label)
    with open(cfg_path, "w", encoding="utf-8") as fh:
        fh.write("server: 127.0.0.1:24443\n")
        fh.write('auth: "alice:%s"\n' % secret)
        fh.write("tls:\n  sni: vpn.example.com\n  ca: %s\n" % cert_path)
        fh.write("tcpForwarding:\n  - listen: 127.0.0.1:%d\n    remote: 127.0.0.1:%d\n" % (forward_port, echo_port))
    os.chmod(cfg_path, 0o600)
    env = dict(os.environ)
    env["HYSTERIA_DISABLE_UPDATE_CHECK"] = "1"
    logfile = open(client_log, "wb")
    proc = subprocess.Popen(
        ["/usr/local/lib/h2mp/hysteria", "--disable-update-check", "client", "-c", cfg_path],
        stdout=logfile, stderr=subprocess.STDOUT, env=env,
    )
    payload = ("hello-m11-real-core-%s" % label).encode()
    last_err = None
    try:
        deadline = time.time() + 40
        while time.time() < deadline:
            try:
                conn = socket.create_connection(("127.0.0.1", forward_port), timeout=1.5)
                conn.settimeout(4)
                conn.sendall(payload)
                got = b""
                while len(got) < len(payload):
                    chunk = conn.recv(4096)
                    if not chunk:
                        break
                    got += chunk
                conn.close()
                if got == payload:
                    log("PASS: real pinned Core client echo (%s)" % label)
                    return
                last_err = "short echo %r" % got
            except Exception as exc:  # noqa: BLE001
                last_err = repr(exc)
            if proc.poll() is not None:
                last_err = "client exited with %s" % proc.returncode
                break
            time.sleep(0.25)
    finally:
        try:
            proc.terminate()
            proc.wait(timeout=5)
        except Exception:
            try:
                proc.kill()
            except Exception:
                pass
        stop_event.set()
        logfile.close()
        try:
            os.remove(cfg_path)
        except Exception:
            pass
    try:
        with open(client_log, "r", encoding="utf-8", errors="replace") as fh:
            tail = fh.read()[-1500:]
    except Exception:
        tail = ""
    fail("real Core client echo (%s) failed: %s\nclient log tail:\n%s" % (label, last_err, tail))


def main():
    if len(sys.argv) == 6 and sys.argv[1] == "echo-only":
        secret = open(sys.argv[2], "r", encoding="utf-8").read().strip()
        core_echo(secret, sys.argv[3], sys.argv[4], 25002, 26002, sys.argv[5])
        return
    if len(sys.argv) == 6 and sys.argv[1] == "reapply":
        base, owner_pw_file, instance_id, config_file = sys.argv[2:6]
        client = APIClient(base)
        client.login("owner", open(owner_pw_file, "r", encoding="utf-8").read().strip())
        cfg = json.load(open(config_file, "r", encoding="utf-8"))
        meta = client.request("PUT", "/api/v1/instances/%s/config" % instance_id, cfg, expect=(201,))
        generation = meta.get("generation")
        if not generation:
            fail("PUT config did not return a generation: %s" % meta)
        op = client.accepted("POST", "/api/v1/instances/%s/config/apply" % instance_id, {"generation": generation})
        result = op.get("result") or {}
        if not result.get("applied") or not result.get("healthy"):
            fail("re-applied config not healthy: %s" % op)
        log("PASS: re-materialized instance config generation=%s via PUT config + apply (applied=true healthy=true)" % generation)
        return
    if len(sys.argv) != 8:
        fail("usage: m11_api_e2e.py BASE URL_INSTANCE_ID INSTANCE_NAME USER_ID USER_SECRET_FILE CERT_PATH OWNER_PASSWORD_FILE | echo-only SECRET_FILE CERT_PATH LABEL WORKDIR")
    base, instance_id, instance_name, user_id, user_secret_file, cert_path, owner_pw_file = sys.argv[1:8]
    workdir = os.environ.get("H2MP_M11_WORKDIR", "/var/tmp/m11-e2e")
    os.makedirs(workdir, exist_ok=True)
    owner_pw = open(owner_pw_file, "r", encoding="utf-8").read().strip()
    user_secret = open(user_secret_file, "r", encoding="utf-8").read().strip()
    client = APIClient(base)
    client.login("owner", owner_pw)

    # Health/dependencies must show real authd coordination and agent heartbeat.
    health = client.request("GET", "/api/v1/system/health")
    deps = health.get("dependencies") or {}
    if health.get("status") != "ok" or deps.get("database") != "ok" or deps.get("authd") != "ok" or deps.get("local_agent") != "online":
        deadline = time.time() + 20
        while time.time() < deadline:
            health = client.request("GET", "/api/v1/system/health")
            deps = health.get("dependencies") or {}
            if health.get("status") == "ok" and deps.get("database") == "ok" and deps.get("authd") == "ok" and deps.get("local_agent") == "online":
                break
            time.sleep(0.5)
    if health.get("status") != "ok" or deps.get("database") != "ok" or deps.get("authd") != "ok" or deps.get("local_agent") != "online":
        fail("health dependencies not healthy: status=%s deps=%s" % (health.get("status"), deps))
    log("PASS: system health status=ok database=ok authd=ok local_agent=online")

    # Real pinned Core traffic through the installed instance. The first
    # nonzero sample after startup is conservatively classified as
    # initial_nonzero_counter (gap, not charged) by design; allow one Agent
    # poll interval to advance the cursor, then send the measured echo.
    core_echo(user_secret, cert_path, "pre-cert", 25000, 26000, workdir)
    time.sleep(8)
    # The first nonzero observation is deliberately recorded as an audited
    # initial_nonzero_counter gap (not charged) and blocks that user's auth
    # until reconciled. Resolve it with explicit evidence so later connections
    # and quota/accounting checks remain deterministic.
    gaps_resp = client.request("GET", "/api/v1/accounting/gaps?status=open&limit=50")
    gap_items = gaps_resp.get("items") if isinstance(gaps_resp, dict) else gaps_resp
    for gap in gap_items or []:
        if gap.get("kind") == "initial_nonzero_counter":
            resolved = client.request("POST", "/api/v1/accounting/gaps/%s/resolve" % gap["id"], {
                "resolution": "M13 E2E verified initial sample baseline; bytes intentionally uncharged",
                "evidence_sha256": "ab" * 32,
            })
            if resolved.get("status") != "reconciled":
                fail("gap resolution failed: %s" % resolved)
            log("PASS: initial accounting gap resolved with audited evidence")
    time.sleep(2)
    core_echo(user_secret, cert_path, "accounted", 25003, 26003, workdir)

    # Quota read/write and usage accounting.
    quota = client.request("PUT", "/api/v1/users/%s/quota" % user_id, {
        "quotas": [{"period": "daily", "limit_bytes": 1073741824, "reset_anchor": "2026-01-01T00:00:00Z", "action": "block_auth"}],
    })
    quota_items = quota.get("items") if isinstance(quota, dict) else quota
    if not quota_items or quota_items[0].get("limit_bytes") != 1073741824:
        fail("quota write failed: %s" % quota)
    quota_get = client.request("GET", "/api/v1/users/%s/quota" % user_id)
    quota_get_items = quota_get.get("items") if isinstance(quota_get, dict) else quota_get
    if not quota_get_items or quota_get_items[0].get("limit_bytes") != 1073741824:
        fail("quota read failed: %s" % quota_get)
    log("PASS: user quota write/read")
    usage = None
    deadline = time.time() + 75
    while time.time() < deadline:
        usage = client.request("GET", "/api/v1/users/%s/usage" % user_id)
        if (usage.get("accepted_total_bytes") or 0) > 0 and (usage.get("event_count") or 0) > 0:
            break
        time.sleep(2)
    if not usage or (usage.get("accepted_total_bytes") or 0) <= 0 or (usage.get("event_count") or 0) <= 0:
        fail("real Core traffic was not accounted: %s" % usage)
    log("PASS: traffic accounting recorded accepted_total_bytes=%s event_count=%s" % (usage.get("accepted_total_bytes"), usage.get("event_count")))

    # Certificate hot reload: PID unchanged, config hash unchanged, cert fingerprint updated.
    pid_before = subprocess.check_output(
        ["systemctl", "show", "-p", "MainPID", "--value", "h2mp-instance@%s.service" % instance_name],
        text=True,
    ).strip()
    if not pid_before or pid_before == "0":
        fail("instance unit has no main PID")
    cert = client.request("POST", "/api/v1/certificates/generate", {
        "name": "M11 runtime cert", "sans": ["vpn.example.com"], "auto_renew": False,
    }, expect=(201,))
    cert_id = cert.get("id")
    fingerprint = cert.get("fingerprint_sha256")
    if not cert_id or not fingerprint or "key_pem" in cert or "private" in cert:
        fail("generated certificate response invalid/leaked: %s" % cert)
    verified = client.request("POST", "/api/v1/certificates/%s/verify" % cert_id)
    if not verified.get("valid") or not verified.get("key_match"):
        fail("certificate verify failed: %s" % verified)
    preview = client.request("POST", "/api/v1/certificates/%s/assignment/preview" % cert_id, {"instance_id": instance_id})
    if not preview.get("compatible"):
        fail("certificate assignment preview not compatible: %s" % preview)
    op = client.accepted("POST", "/api/v1/certificates/%s/assign" % cert_id, {"instance_id": instance_id, "confirm": True})
    result = op.get("result") or {}
    if not result.get("applied", True) or result.get("certificate_reloaded") is False:
        fail("certificate assignment did not hot reload: %s" % op)
    revisions = client.request("GET", "/api/v1/instances/%s/config/revisions" % instance_id)
    revs = revisions.get("revisions") if isinstance(revisions, dict) else revisions
    if not revs or len(revs) < 2:
        fail("expected certificate-only revision: %s" % revisions)
    first = sorted(revs, key=lambda r: r.get("generation", 0))[0]
    latest = sorted(revs, key=lambda r: r.get("generation", 0))[-1]
    latest_fp = (latest.get("certificate") or {}).get("fingerprint_sha256")
    if latest_fp != fingerprint or latest.get("config_sha256") != first.get("config_sha256"):
        fail("certificate-only revision mismatch: first=%s latest=%s want_fp=%s" % (first, latest, fingerprint))
    pid_after = subprocess.check_output(
        ["systemctl", "show", "-p", "MainPID", "--value", "h2mp-instance@%s.service" % instance_name],
        text=True,
    ).strip()
    if pid_after != pid_before:
        fail("Core PID changed during certificate hot reload: %s -> %s" % (pid_before, pid_after))
    # Materialized certificate file matches the generated fingerprint.
    with open(cert_path, "r", encoding="utf-8") as fh:
        pem = fh.read()
    der = ssl.PEM_cert_to_DER_cert(pem)
    materialized_fp = hashlib.sha256(der).hexdigest()
    if materialized_fp != fingerprint:
        fail("materialized certificate fingerprint %s != generated %s" % (materialized_fp, fingerprint))
    log("PASS: certificate generate/verify/assign hot reload (PID %s unchanged, config hash stable, fingerprint updated)" % pid_before)
    # New client connection using the reloaded certificate continues to work.
    core_echo(user_secret, cert_path, "post-cert", 25001, 26001, workdir)

    # Managed firewall rule: apply, observe, real nftables check, rollback.
    rule = client.request("POST", "/api/v1/firewall-rules", {
        "rule_group": "m11e2e", "description": "M11 listener rule", "priority": 100,
        "family": "ipv4", "protocol": "udp", "port_start": 24443, "port_end": 24443,
        "action": "accept", "enabled": True,
    }, expect=(201,))
    rule_id = rule.get("id")
    if not rule_id:
        fail("firewall rule create returned no id")
    plan = client.request("GET", "/api/v1/firewall")
    plan_text = json.dumps(plan)
    if "table inet h2mp" not in plan_text or "udp dport 24443 accept" not in plan_text:
        fail("firewall plan missing desired rule: %s" % plan_text[:500])
    apply_op = client.accepted("POST", "/api/v1/firewall/apply", {"confirm": True})
    apply_result = apply_op.get("result") or {}
    if not apply_result.get("applied"):
        fail("firewall apply did not report applied: %s" % apply_op)
    nft_out = subprocess.check_output(["/usr/sbin/nft", "list", "table", "inet", "h2mp"], text=True)
    if "udp dport 24443 accept" not in nft_out:
        fail("real nftables missing applied rule:\n%s" % nft_out)
    client.accepted("POST", "/api/v1/firewall/observe", {})
    observed = client.request("GET", "/api/v1/firewall")
    if not observed.get("actual_known"):
        fail("firewall observe did not mark actual known: %s" % observed)
    snapshot_id = apply_result.get("snapshot_id")
    if not snapshot_id:
        fail("firewall apply result missing snapshot_id: %s" % apply_result)
    rollback_op = client.accepted("POST", "/api/v1/firewall/rollback", {"snapshot_id": snapshot_id, "confirm": True})
    if not (rollback_op.get("result") or {}).get("restored"):
        fail("firewall rollback did not restore: %s" % rollback_op)
    probe = subprocess.run(["/usr/sbin/nft", "list", "table", "inet", "h2mp"], text=True, capture_output=True)
    if probe.returncode == 0 and "udp dport 24443 accept" in probe.stdout:
        fail("firewall rollback left applied rule behind:\n%s" % probe.stdout)
    client.request("DELETE", "/api/v1/firewall-rules/%s" % rule_id, expect=(204,))
    log("PASS: managed firewall rule create/plan/apply/observe/real-nftables/rollback")

    # Port inventory: allocate, real bind probe through Agent/Helper, release.
    alloc = client.request("POST", "/api/v1/ports", {
        "instance_id": instance_id, "protocol": "udp", "purpose": "core",
        "port_start": 31010, "port_end": 31012,
    }, expect=(201,))
    alloc_id = alloc.get("id")
    if not alloc_id or alloc.get("check_status") != "unknown":
        fail("port allocation invalid: %s" % alloc)
    check_op = client.accepted("POST", "/api/v1/ports/%s/check" % alloc_id)
    check_result = check_op.get("result") or {}
    results = check_result.get("results") or []
    if len(results) != 3 or any(r.get("state") not in ("available", "unavailable") for r in results):
        fail("port check result invalid: %s" % check_op)
    listed = client.request("GET", "/api/v1/ports?instance_id=%s" % instance_id)
    listed_items = listed.get("items") if isinstance(listed, dict) else listed
    if alloc_id not in json.dumps(listed_items):
        fail("allocated port not listed")
    client.request("DELETE", "/api/v1/ports/%s" % alloc_id, expect=(204,))
    log("PASS: port allocate/real-helper-check/release")

    # Hopping profile: preview, apply on real nftables, disable.
    profile = client.request("POST", "/api/v1/hopping-profiles", {
        "name": "M11 hopping", "instance_id": instance_id, "port_start": 22010, "port_end": 22015,
        "interval_mode": "fixed", "interval_seconds": 30, "enabled": True,
    }, expect=(201,))
    profile_id = profile.get("id")
    if not profile_id:
        fail("hopping profile create returned no id")
    hop_preview = client.request("POST", "/api/v1/hopping-profiles/%s/preview" % profile_id, {})
    if hop_preview.get("base_port") != 24443 or "redirect" not in json.dumps(hop_preview):
        fail("hopping preview invalid: %s" % hop_preview)
    hop_apply = client.accepted("POST", "/api/v1/hopping-profiles/%s/apply" % profile_id, {"confirm": True})
    if not (hop_apply.get("result") or {}).get("applied"):
        fail("hopping apply failed: %s" % hop_apply)
    nft_hop = subprocess.check_output(["/usr/sbin/nft", "list", "table", "inet", "h2mp"], text=True)
    if "22010" not in nft_hop or "24443" not in nft_hop:
        fail("real nftables missing hopping redirect rules:\n%s" % nft_hop)
    hop_profile = client.request("GET", "/api/v1/hopping-profiles/%s" % profile_id)
    if hop_profile.get("status") != "active":
        fail("hopping profile not active: %s" % hop_profile)
    hop_disable = client.accepted("POST", "/api/v1/hopping-profiles/%s/disable" % profile_id, {"confirm": True})
    if not (hop_disable.get("result") or {}).get("applied"):
        fail("hopping disable failed: %s" % hop_disable)
    client.request("DELETE", "/api/v1/hopping-profiles/%s" % profile_id, expect=(204,))
    log("PASS: hopping profile preview/apply-real-nftables/disable/delete")

    # Audit trail contains security-relevant actions without secret material.
    audit = client.request("GET", "/api/v1/audit-events?limit=100")
    audit_text = json.dumps(audit)
    if owner_pw in audit_text or user_secret in audit_text:
        fail("audit response leaked a credential")
    log("PASS: audit query redaction")
    log("M11 API/CORE E2E: PASS")


if __name__ == "__main__":
    main()
