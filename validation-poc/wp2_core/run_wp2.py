#!/usr/bin/env python3
"""WP2 controlled validation of the pinned official Hysteria core (Linux binary under WSL).

All artifacts are throwaway loopback test fixtures. This is an isolated PoC, not product code.
"""
import argparse
import hashlib
import http.server
import json
import os
import shutil
import signal
import socket
import socketserver
import ssl
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request

HOLDER = {"dir": None}
RESULTS = {"tests": {}, "auth_callbacks": [], "notes": []}


USED_PORTS = set()


def free_port(kind=socket.SOCK_STREAM):
    for _ in range(50):
        s = socket.socket(socket.AF_INET, kind)
        s.bind(("127.0.0.1", 0))
        p = s.getsockname()[1]
        s.close()
        if p not in USED_PORTS:
            USED_PORTS.add(p)
            return p
    raise RuntimeError("could not allocate unique port")


def run(cmd, timeout=80, env=None):
    e = os.environ.copy()
    e["HYSTERIA_DISABLE_UPDATE_CHECK"] = "1"
    if env:
        e.update(env)
    p = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout, env=e)
    return {"cmd": cmd, "rc": p.returncode, "stdout": p.stdout[-4000:], "stderr": p.stderr[-4000:]}


def openssl(args):
    r = run(["openssl"] + args, timeout=30)
    if r["rc"] != 0:
        raise RuntimeError("openssl failed: %s\n%s\n%s" % (args, r["stdout"], r["stderr"]))
    return r


def make_ca(dirp, name, cn):
    key = os.path.join(dirp, name + ".key")
    crt = os.path.join(dirp, name + ".crt")
    openssl(["req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes",
             "-keyout", key, "-out", crt, "-days", "2", "-subj", "/CN=" + cn,
             "-addext", "basicConstraints=critical,CA:TRUE", "-addext", "keyUsage=critical,keyCertSign,cRLSign"])
    return crt, key


def make_leaf(dirp, name, cn, ca_crt, ca_key, san="DNS:localhost,IP:127.0.0.1", eku="serverAuth"):
    key = os.path.join(dirp, name + ".key")
    csr = os.path.join(dirp, name + ".csr")
    crt = os.path.join(dirp, name + ".crt")
    ext = os.path.join(dirp, name + ".ext")
    with open(ext, "w", encoding="utf-8") as f:
        f.write("subjectAltName=%s\nbasicConstraints=CA:FALSE\nextendedKeyUsage=%s\nkeyUsage=digitalSignature\n" % (san, eku))
    openssl(["req", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes",
             "-keyout", key, "-out", csr, "-subj", "/CN=" + cn])
    openssl(["x509", "-req", "-in", csr, "-CA", ca_crt, "-CAkey", ca_key, "-CAcreateserial",
             "-out", crt, "-days", "2", "-extfile", ext])
    with open(crt, "r", encoding="ascii") as f:
        pem = f.read()
    der = ssl.PEM_cert_to_DER_cert(pem)
    return crt, key, hashlib.sha256(der).hexdigest()


class Echo(socketserver.StreamRequestHandler):
    def handle(self):
        while True:
            try:
                data = self.request.recv(65536)
            except OSError:
                return
            if not data:
                return
            try:
                self.request.sendall(data)
            except OSError:
                return


class ThreadingTCPServer(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


class AuthHandler(http.server.BaseHTTPRequestHandler):
    def log_message(self, fmt, *args):
        return

    def do_POST(self):
        if self.path not in ("/auth", "/auth-https"):
            self.send_response(404); self.end_headers(); return
        n = int(self.headers.get("Content-Length", "0"))
        raw = self.rfile.read(n)
        try:
            body = json.loads(raw)
        except Exception as exc:
            body = {"_invalid": str(exc), "_raw": raw.decode("utf-8", "replace")}
        rec = {"path": self.path, "at": round(time.time(), 3), "keys": sorted(body.keys()) if isinstance(body, dict) else None,
               "body": body, "content_type": self.headers.get("Content-Type"),
               "remote_addr_seen_by_auth_http": self.client_address[0]}
        RESULTS["auth_callbacks"].append(rec)
        ok = isinstance(body, dict) and body.get("auth") == "good-token"
        resp = json.dumps({"ok": ok, "id": "user-001" if ok else ""}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(resp)))
        self.end_headers()
        self.wfile.write(resp)


def auth_server():
    l = http.server.ThreadingHTTPServer(("127.0.0.1", 18080), AuthHandler)
    t = threading.Thread(target=l.serve_forever, daemon=True)
    t.start()
    return l


def echo_server():
    l = ThreadingTCPServer(("127.0.0.1", 19091), Echo)
    t = threading.Thread(target=l.serve_forever, daemon=True)
    t.start()
    return l


def wait_port(port, timeout=8.0):
    end = time.time() + timeout
    while time.time() < end:
        try:
            s = socket.create_connection(("127.0.0.1", port), timeout=0.3)
            s.close()
            return True
        except OSError:
            time.sleep(0.1)
    return False


def echo_once(port, payload=b"hello-wp2", timeout=3.0, wait=0.0):
    end = time.time() + wait
    last = "not attempted"
    while True:
        try:
            s = socket.create_connection(("127.0.0.1", port), timeout=timeout)
            s.settimeout(timeout)
            s.sendall(payload)
            received = b""
            while len(received) < len(payload):
                chunk = s.recv(len(payload) - len(received))
                if not chunk:
                    break
                received += chunk
            s.close()
            if received == payload:
                return True, {"bytes_echoed": len(received)}
            last = "short/empty read: %r" % (received[:80],)
        except Exception as exc:
            last = "%s: %s" % (type(exc).__name__, exc)
        if time.time() >= end:
            return False, last
        time.sleep(0.25)


def http_get(port, path, secret=None, timeout=3.0):
    headers = {}
    if secret is not None:
        headers["Authorization"] = secret
    req = urllib.request.Request("http://127.0.0.1:%d%s" % (port, path), headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return r.status, r.read().decode("utf-8", "replace"), dict(r.headers)
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode("utf-8", "replace"), dict(e.headers)


def http_post_json(port, path, obj, secret, timeout=3.0):
    data = json.dumps(obj).encode()
    headers = {"Content-Type": "application/json", "Authorization": secret}
    req = urllib.request.Request("http://127.0.0.1:%d%s" % (port, path), data=data, headers=headers, method="POST")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return r.status, r.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode("utf-8", "replace")


def start_proc(binary, args, logname):
    logp = os.path.join(HOLDER["dir"], logname)
    f = open(logp, "w", encoding="utf-8")
    env = os.environ.copy()
    env["HYSTERIA_DISABLE_UPDATE_CHECK"] = "1"
    p = subprocess.Popen([binary] + args, stdout=f, stderr=subprocess.STDOUT, env=env)
    p._wp2_logf = f
    p._wp2_logp = logp
    return p


def stop_proc(p):
    if p is None:
        return
    if p.poll() is None:
        p.terminate()
        try:
            p.wait(timeout=4)
        except subprocess.TimeoutExpired:
            p.kill(); p.wait(timeout=3)
    try:
        p._wp2_logf.close()
    except Exception:
        pass


def read_log(p):
    try:
        with open(p._wp2_logp, "r", encoding="utf-8", errors="replace") as f:
            return f.read()[-4000:]
    except Exception:
        return ""


def server_yaml(paths, listen_port, stats_port, auth_url, mtls_ca=None, cert="server"):
    lines = [
        "listen: 127.0.0.1:%d" % listen_port,
        "tls:",
        "  cert: %s" % paths[cert + "_crt"],
        "  key: %s" % paths[cert + "_key"],
        "  sniGuard: dns-san",
    ]
    if mtls_ca:
        lines.append("  clientCA: %s" % mtls_ca)
    lines += [
        "auth:",
        "  type: http",
        "  http:",
        "    url: %s" % auth_url,
        "    insecure: false",
        "trafficStats:",
        "  listen: 127.0.0.1:%d" % stats_port,
        "  secret: stats-secret-wp2",
    ]
    return "\n".join(lines) + "\n"


def client_yaml(server_port, listen_port, ca_crt=None, insecure=False, pin=None, sni="localhost",
                client_crt=None, client_key=None, auth="good-token"):
    lines = [
        "server: 127.0.0.1:%d" % server_port,
        "auth: %s" % auth,
        "tls:",
        "  sni: %s" % sni,
    ]
    if ca_crt:
        lines.append("  ca: %s" % ca_crt)
    if insecure:
        lines.append("  insecure: true")
    if pin:
        lines.append("  pinSHA256: %s" % pin)
    if client_crt:
        lines.append("  clientCertificate: %s" % client_crt)
        lines.append("  clientKey: %s" % client_key)
    lines += [
        "tcpForwarding:",
        "  - listen: 127.0.0.1:%d" % listen_port,
        "    remote: 127.0.0.1:19091",
    ]
    return "\n".join(lines) + "\n"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--binary", required=True)
    ap.add_argument("--out", required=True)
    args = ap.parse_args()

    d = tempfile.mkdtemp(prefix="h2mp-wp2-")
    HOLDER["dir"] = d
    binary = os.path.join(d, "hysteria")
    shutil.copy2(args.binary, binary)
    os.chmod(binary, 0o755)
    RESULTS["binary_sha256"] = hashlib.sha256(open(args.binary, "rb").read()).hexdigest()

    procs = []
    servers = []
    try:
        RESULTS["tests"]["version"] = run([binary, "version"], timeout=15)
        RESULTS["tests"]["server_help"] = run([binary, "server", "--help"], timeout=15)
        RESULTS["tests"]["root_help"] = run([binary, "--help"], timeout=15)

        paths = {"dir": d}
        paths["ca_crt"], paths["ca_key"] = make_ca(d, "ca", "H2MP PoC CA 1")
        paths["server_crt"], paths["server_key"], paths["server_pin"] = make_leaf(d, "server", "localhost", paths["ca_crt"], paths["ca_key"])
        paths["client_crt"], paths["client_key"], _ = make_leaf(d, "client", "agent-1", paths["ca_crt"], paths["ca_key"],
                                                               san="DNS:agent-1", eku="clientAuth")
        paths["ca2_crt"], paths["ca2_key"] = make_ca(d, "ca2", "H2MP PoC CA 2")
        paths["server_crt_new"], paths["server_key_new"], paths["server_pin_new"] = make_leaf(d, "server2", "localhost", paths["ca2_crt"], paths["ca2_key"])

        auth = auth_server(); servers.append(auth)
        echo = echo_server(); servers.append(echo)

        # ---- OQ-06: config validation at process startup; no `check` subcommand ----
        bad_cases = {
            "missing_tls_and_acme": "listen: 127.0.0.1:0\nauth:\n  type: password\n  password: x\n",
            "both_tls_and_acme": "listen: 127.0.0.1:0\ntls:\n  cert: a\n  key: b\nacme:\n  domains: [example.com]\nauth:\n  type: password\n  password: x\n",
            "invalid_sni_guard": server_yaml(paths, 19443, 19444, "http://127.0.0.1:18080/auth").replace("sniGuard: dns-san", "sniGuard: bogus"),
            "missing_auth_type": server_yaml(paths, 19443, 19444, "http://127.0.0.1:18080/auth").split("auth:")[0] + "trafficStats:\n  listen: 127.0.0.1:19444\n",
            "auth_http_missing_url": "listen: 127.0.0.1:0\ntls:\n  cert: %s\n  key: %s\nauth:\n  type: http\n  http:\n    insecure: false\n" % (paths["server_crt"], paths["server_key"]),
            "missing_cert_file": "listen: 127.0.0.1:0\ntls:\n  cert: /nonexistent/nope.crt\n  key: /nonexistent/nope.key\nauth:\n  type: password\n  password: x\n",
        }
        val = {}
        for name, text in bad_cases.items():
            p = os.path.join(d, "bad_" + name + ".yaml")
            open(p, "w", encoding="utf-8").write(text)
            r = run([binary, "--disable-update-check", "server", "-c", p], timeout=10)
            # keep only concise error evidence
            combined = (r["stdout"] + "\n" + r["stderr"]).strip()
            val[name] = {"rc": r["rc"], "excerpt": combined[-500:]}
        RESULTS["tests"]["config_validation_negative_cases"] = val

        # ---- main server ----
        srv_port = free_port(); stats_port = free_port(); fwd_port = free_port()
        paths["srv_cfg"] = os.path.join(d, "server.yaml")
        open(paths["srv_cfg"], "w", encoding="utf-8").write(server_yaml(paths, srv_port, stats_port, "http://127.0.0.1:18080/auth"))
        srv = start_proc(binary, ["--disable-update-check", "server", "-c", paths["srv_cfg"]], "server.log")
        procs.append(srv)
        if not wait_port(stats_port, 10):
            raise RuntimeError("traffic stats port did not open: " + read_log(srv))
        time.sleep(0.6)
        RESULTS["tests"]["server_started"] = {"pid": srv.pid, "alive": srv.poll() is None, "listen": "127.0.0.1:%d" % srv_port,
                                              "stats": "127.0.0.1:%d" % stats_port, "log": read_log(srv)}
        if srv.poll() is not None:
            raise RuntimeError("server exited early: " + read_log(srv))

        # ---- happy path client ----
        paths["cli_cfg"] = os.path.join(d, "client.yaml")
        open(paths["cli_cfg"], "w", encoding="utf-8").write(client_yaml(srv_port, fwd_port, ca_crt=paths["ca_crt"]))
        cli = start_proc(binary, ["--disable-update-check", "client", "-c", paths["cli_cfg"]], "client.log")
        procs.append(cli)
        time.sleep(1.5)
        RESULTS["tests"]["client_start_log"] = {"alive": cli.poll() is None, "rc": cli.poll(), "log": read_log(cli), "cfg": open(paths["cli_cfg"]).read()}
        ok, detail = echo_once(fwd_port, b"hello-wp2-hysteria", wait=7.0)
        RESULTS["tests"]["echo_via_official_core"] = {"ok": ok, "detail": detail, "forward_listen": fwd_port}
        time.sleep(0.4)

        # auth callback evidence
        cbs = list(RESULTS["auth_callbacks"])
        RESULTS["tests"]["auth_callback_first"] = {
            "count": len(cbs), "callbacks": cbs,
            "fields": cbs[0]["keys"] if cbs else None,
            "addr_is_loopback_peer": bool(cbs and str(cbs[0]["body"].get("addr", "")).startswith("127.0.0.1:")),
        }
        srv_addr_in_cb = cbs[0]["body"]["addr"] if cbs else None
        RESULTS["tests"]["auth_callback_first"]["server_listen"] = "127.0.0.1:%d" % srv_port
        RESULTS["tests"]["auth_callback_first"]["callback_addr_source"] = "core h.conn.RemoteAddr(); no client-supplied addr exists in callback JSON"

        # traffic stats auth + no-clear semantics
        unauth = http_get(stats_port, "/traffic")
        RESULTS["tests"]["stats_without_secret"] = {"status": unauth[0], "body": unauth[1].strip()}
        t1 = http_get(stats_port, "/traffic", "stats-secret-wp2")
        t2 = http_get(stats_port, "/traffic", "stats-secret-wp2")
        online1 = http_get(stats_port, "/online", "stats-secret-wp2")
        RESULTS["tests"]["traffic_poll_without_clear"] = {"poll1": {"status": t1[0], "body": t1[1]}, "poll2": {"status": t2[0], "body": t2[1]},
                                                          "online": {"status": online1[0], "body": online1[1]}}
        tc = http_get(stats_port, "/traffic?clear=true", "stats-secret-wp2")
        t_after_clear = http_get(stats_port, "/traffic", "stats-secret-wp2")
        online_after_clear = http_get(stats_port, "/online", "stats-secret-wp2")
        RESULTS["tests"]["traffic_clear_semantics"] = {"clear_poll": {"status": tc[0], "body": tc[1]}, "next_poll": {"status": t_after_clear[0], "body": t_after_clear[1]},
                                                       "online_after_clear": {"status": online_after_clear[0], "body": online_after_clear[1]}}
        # second sample after clear
        ok2, detail2 = echo_once(fwd_port, b"second-sample-payload-0123456789", wait=2.0)
        time.sleep(0.3)
        t3 = http_get(stats_port, "/traffic", "stats-secret-wp2")
        RESULTS["tests"]["traffic_after_more_data"] = {"echo_ok": ok2, "poll": {"status": t3[0], "body": t3[1]}}
        RESULTS["tests"]["auth_callback_after_new_streams"] = {"count": len(RESULTS["auth_callbacks"]),
                                                               "note": "new TCP forwarding connections on the existing QUIC connection"}

        # /dump/streams loopback check
        ds = http_get(stats_port, "/dump/streams", "stats-secret-wp2")
        RESULTS["tests"]["dump_streams"] = {"status": ds[0], "body": ds[1][:800]}

        # ---- kick semantics ----
        kick = {}
        try:
            ks = socket.create_connection(("127.0.0.1", fwd_port), timeout=3)
            ks.settimeout(3)
            ks.sendall(b"before-kick")
            before = ks.recv(64)
            kick["before_kick_echo"] = before.decode("utf-8", "replace")
            st, body = http_post_json(stats_port, "/kick", ["user-001"], "stats-secret-wp2")
            kick["kick_http"] = {"status": st, "body": body}
            time.sleep(0.2)
            kick["online_immediately_after_kick"] = http_get(stats_port, "/online", "stats-secret-wp2")[1]
            after_result = {"error": None, "data": None}
            try:
                ks.sendall(b"after-kick")
                data = ks.recv(64)
                after_result = {"error": None, "data": data.decode("utf-8", "replace"), "empty_means_closed": data == b""}
            except Exception as exc:
                after_result = {"error": "%s: %s" % (type(exc).__name__, exc), "data": None}
            kick["same_connection_after_kick"] = after_result
            try:
                ks.close()
            except Exception:
                pass
            time.sleep(0.4)
            ok_after, det_after = echo_once(fwd_port, b"new-stream-after-kick", wait=1.5)
            kick["new_tcp_connection_after_kick"] = {"ok": ok_after, "detail": det_after}
            kick["online_after_kick"] = http_get(stats_port, "/online", "stats-secret-wp2")[1]
            kick["auth_callback_count_after_kick"] = len(RESULTS["auth_callbacks"])
            kick["traffic_after_kick"] = http_get(stats_port, "/traffic", "stats-secret-wp2")[1]
            kick["source_observation"] = "KickMap entry is consumed and deleted on the first LogTraffic call; kick is one-shot stream termination, not a ban."
        except Exception as exc:
            kick["error"] = "%s: %s" % (type(exc).__name__, exc)
        RESULTS["tests"]["kick_semantics"] = kick

        # ---- disconnect -> online state ----
        stop_proc(cli)
        time.sleep(0.8)
        RESULTS["tests"]["online_after_client_disconnect"] = http_get(stats_port, "/online", "stats-secret-wp2")[1]

        # ---- wrong auth ----
        bad_fwd = free_port()
        bad_cfg = os.path.join(d, "client_badauth.yaml")
        open(bad_cfg, "w", encoding="utf-8").write(client_yaml(srv_port, bad_fwd, ca_crt=paths["ca_crt"], auth="wrong-token"))
        c_bad = start_proc(binary, ["--disable-update-check", "client", "-c", bad_cfg], "client_badauth.log")
        procs.append(c_bad)
        time.sleep(2.0)
        ok_bad, det_bad = echo_once(bad_fwd, b"should-not-pass", timeout=1.5, wait=0.0)
        RESULTS["tests"]["wrong_auth"] = {"echo_ok": ok_bad, "detail": det_bad, "log_excerpt": read_log(c_bad)[-700:]}
        stop_proc(c_bad)

        # ---- TLS CA trust failure ----
        tl_fwd = free_port()
        tl_cfg = os.path.join(d, "client_wrongca.yaml")
        open(tl_cfg, "w", encoding="utf-8").write(client_yaml(srv_port, tl_fwd, ca_crt=paths["ca2_crt"]))
        c_tl = start_proc(binary, ["--disable-update-check", "client", "-c", tl_cfg], "client_wrongca.log")
        procs.append(c_tl)
        time.sleep(2.2)
        ok_tl, det_tl = echo_once(tl_fwd, b"should-not-pass-tls", timeout=1.5, wait=0.0)
        RESULTS["tests"]["tls_wrong_ca"] = {"echo_ok": ok_tl, "detail": det_tl, "log_excerpt": read_log(c_tl)[-700:]}
        stop_proc(c_tl)

        # ---- pinSHA256 ----
        pin_fwd = free_port()
        pin_cfg = os.path.join(d, "client_pin.yaml")
        open(pin_cfg, "w", encoding="utf-8").write(client_yaml(srv_port, pin_fwd, insecure=True, pin=paths["server_pin"]))
        c_pin = start_proc(binary, ["--disable-update-check", "client", "-c", pin_cfg], "client_pin_ok.log")
        procs.append(c_pin)
        ok_pin, det_pin = echo_once(pin_fwd, b"pin-good", timeout=2.0, wait=6.0)
        RESULTS["tests"]["tls_pin_sha256_correct"] = {"echo_ok": ok_pin, "detail": det_pin, "pin": paths["server_pin"]}
        stop_proc(c_pin)

        wrong_pin = ("0" * 64)
        wp_fwd = free_port()
        wp_cfg = os.path.join(d, "client_wrongpin.yaml")
        open(wp_cfg, "w", encoding="utf-8").write(client_yaml(srv_port, wp_fwd, insecure=True, pin=wrong_pin, sni="localhost"))
        c_wp = start_proc(binary, ["--disable-update-check", "client", "-c", wp_cfg], "client_wrongpin.log")
        procs.append(c_wp)
        time.sleep(2.2)
        ok_wp, det_wp = echo_once(wp_fwd, b"pin-bad", timeout=1.5, wait=0.0)
        RESULTS["tests"]["tls_pin_sha256_wrong"] = {"echo_ok": ok_wp, "detail": det_wp, "pin": wrong_pin, "log_excerpt": read_log(c_wp)[-700:]}
        stop_proc(c_wp)

        # ---- cert reload without restart (local cert loader checks mtime each handshake) ----
        reload_probe = {}
        # First confirm old CA works on a new client before replacement
        pre_fwd = free_port(); pre_cfg = os.path.join(d, "client_pre_reload.yaml")
        open(pre_cfg, "w", encoding="utf-8").write(client_yaml(srv_port, pre_fwd, ca_crt=paths["ca_crt"]))
        c_pre = start_proc(binary, ["--disable-update-check", "client", "-c", pre_cfg], "client_pre_reload.log")
        procs.append(c_pre)
        ok_pre, det_pre = echo_once(pre_fwd, b"pre-reload", timeout=2.0, wait=6.0)
        reload_probe["before_reload_ca1_ok"] = {"ok": ok_pre, "detail": det_pre}
        stop_proc(c_pre)
        time.sleep(1.1)
        shutil.copy2(paths["server_crt_new"], paths["server_crt"])
        shutil.copy2(paths["server_key_new"], paths["server_key"])
        now = time.time() + 2
        os.utime(paths["server_crt"], (now, now)); os.utime(paths["server_key"], (now, now))
        time.sleep(0.3)
        post_fwd = free_port(); post_cfg = os.path.join(d, "client_post_reload.yaml")
        open(post_cfg, "w", encoding="utf-8").write(client_yaml(srv_port, post_fwd, ca_crt=paths["ca2_crt"]))
        c_post = start_proc(binary, ["--disable-update-check", "client", "-c", post_cfg], "client_post_reload.log")
        procs.append(c_post)
        ok_post, det_post = echo_once(post_fwd, b"post-reload-new-ca", timeout=2.0, wait=7.0)
        reload_probe["after_file_replace_ca2_ok_same_server_pid"] = {"ok": ok_post, "detail": det_post, "server_pid": srv.pid, "server_alive": srv.poll() is None}
        stop_proc(c_post)
        # Old CA must now fail on a fresh handshake
        old_fwd = free_port(); old_cfg = os.path.join(d, "client_oldca_after_reload.yaml")
        open(old_cfg, "w", encoding="utf-8").write(client_yaml(srv_port, old_fwd, ca_crt=paths["ca_crt"]))
        c_old = start_proc(binary, ["--disable-update-check", "client", "-c", old_cfg], "client_oldca_after_reload.log")
        procs.append(c_old)
        time.sleep(2.2)
        ok_old, det_old = echo_once(old_fwd, b"old-ca-after-reload", timeout=1.5, wait=0.0)
        reload_probe["after_reload_ca1_fails"] = {"echo_ok": ok_old, "detail": det_old, "log_excerpt": read_log(c_old)[-500:]}
        stop_proc(c_old)
        reload_probe["mechanism"] = "LocalCertificateLoader checks cert/key mtime on each TLS handshake; source has no SIGHUP handler (signals: SIGINT, SIGTERM only)."
        RESULTS["tests"]["cert_reload_without_restart"] = reload_probe

        # ---- restart resets in-memory stats ----
        stop_proc(srv)
        srv2 = start_proc(binary, ["--disable-update-check", "server", "-c", paths["srv_cfg"]], "server_restart.log")
        procs.append(srv2)
        wait_port(stats_port, 8)
        time.sleep(0.3)
        RESULTS["tests"]["restart_counter_reset"] = {
            "new_pid": srv2.pid,
            "traffic_after_restart": http_get(stats_port, "/traffic", "stats-secret-wp2")[1],
            "online_after_restart": http_get(stats_port, "/online", "stats-secret-wp2")[1],
        }

        # ---- mTLS client-cert enforcement (server with tls.clientCA) ----
        mtls_port = free_port(); mtls_stats = free_port()
        mtls_cfg = os.path.join(d, "server_mtls.yaml")
        # server_yaml resolves paths[cert + "_crt"] / paths[cert + "_key"]
        paths_m = {"server_crt_new_crt": paths["server_crt_new"], "server_crt_new_key": paths["server_key_new"]}
        open(mtls_cfg, "w", encoding="utf-8").write(server_yaml(paths_m, mtls_port, mtls_stats, "http://127.0.0.1:18080/auth", mtls_ca=paths["ca_crt"], cert="server_crt_new"))
        srv_m = start_proc(binary, ["--disable-update-check", "server", "-c", mtls_cfg], "server_mtls.log")
        procs.append(srv_m)
        if wait_port(mtls_stats, 10):
            time.sleep(0.3)
            # no client cert -> must fail
            m1_fwd = free_port(); m1_cfg = os.path.join(d, "client_mtls_nocert.yaml")
            open(m1_cfg, "w", encoding="utf-8").write(client_yaml(mtls_port, m1_fwd, ca_crt=paths["ca2_crt"]))
            c_m1 = start_proc(binary, ["--disable-update-check", "client", "-c", m1_cfg], "client_mtls_nocert.log")
            procs.append(c_m1)
            time.sleep(2.3)
            ok_m1, det_m1 = echo_once(m1_fwd, b"no-client-cert", timeout=1.5, wait=0.0)
            stop_proc(c_m1)
            # with client cert signed by CA1 -> success
            m2_fwd = free_port(); m2_cfg = os.path.join(d, "client_mtls_cert.yaml")
            open(m2_cfg, "w", encoding="utf-8").write(client_yaml(mtls_port, m2_fwd, ca_crt=paths["ca2_crt"], client_crt=paths["client_crt"], client_key=paths["client_key"]))
            c_m2 = start_proc(binary, ["--disable-update-check", "client", "-c", m2_cfg], "client_mtls_cert.log")
            procs.append(c_m2)
            ok_m2, det_m2 = echo_once(m2_fwd, b"with-client-cert", timeout=2.0, wait=7.0)
            stop_proc(c_m2)
            RESULTS["tests"]["mtls_client_certificate"] = {
                "missing_client_cert": {"echo_ok": ok_m1, "detail": det_m1, "log_excerpt": read_log(c_m1)[-500:] if False else None},
                "with_valid_client_cert": {"echo_ok": ok_m2, "detail": det_m2},
                "enforcement_source": "core/server/server.go:32-46 sets tls.RequireAndVerifyClientCert when ClientCAs is non-nil",
            }
        else:
            RESULTS["tests"]["mtls_client_certificate"] = {"error": "mtls server failed to start", "log": read_log(srv_m)[-1200:]}
        stop_proc(srv_m)

        RESULTS["notes"] = [
            "All tests executed against the official binary built from pinned commit 9e099131c474a699d2c310bab676d0d717c497f0; no source edits.",
            "Stats endpoints are plain HTTP on the configured listen address with a static Authorization header equal to secret (not Bearer); loopback bind is a deployment responsibility.",
            "Kick is one-shot and consumed by the next LogTraffic call; architecture must not equate /kick with durable revocation.",
            "No SIGHUP reload; cert files reload per-handshake via mtime check; other config changes require process restart.",
        ]

    finally:
        for p in procs:
            stop_proc(p)
        for s in servers:
            try:
                s.shutdown(); s.server_close()
            except Exception:
                pass
        RESULTS["temp_dir"] = d

    os.makedirs(os.path.dirname(args.out), exist_ok=True)
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump(RESULTS, f, indent=2)
    print(json.dumps(RESULTS, indent=2)[:12000])


if __name__ == "__main__":
    main()
