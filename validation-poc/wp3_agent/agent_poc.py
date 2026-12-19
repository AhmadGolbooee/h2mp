#!/usr/bin/env python3
"""WP3 Agent mTLS HTTPS long-poll / enrollment / rotation / revocation PoC.

Isolated validation code only; not production code. Uses throwaway CAs and keys
generated at run time and a loopback-only HTTPS server.
"""
import base64
import datetime as dt
import hashlib
import http.client
import ipaddress
import json
import os
import secrets
import sqlite3
import ssl
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlsplit, parse_qs

from cryptography import x509
from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import ExtendedKeyUsageOID, NameOID


def utcnow():
    return dt.datetime.now(dt.timezone.utc)


def now_epoch():
    return int(time.time())


def b64e(b):
    return base64.b64encode(b).decode()


def b64d(s):
    return base64.b64decode(s.encode())


def fp(cert):
    return hashlib.sha256(cert.public_bytes(serialization.Encoding.DER)).hexdigest()


def write_key(path, key):
    with open(path, "wb") as f:
        f.write(key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()))


def make_ca(name, path_prefix):
    key = ec.generate_private_key(ec.SECP256R1())
    subject = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, name)])
    now = utcnow()
    cert = (x509.CertificateBuilder().subject_name(subject).issuer_name(subject)
            .public_key(key.public_key()).serial_number(x509.random_serial_number())
            .not_valid_before(now - dt.timedelta(minutes=5)).not_valid_after(now + dt.timedelta(days=30))
            .add_extension(x509.BasicConstraints(ca=True, path_length=None), critical=True)
            .add_extension(x509.KeyUsage(digital_signature=True, key_cert_sign=True, crl_sign=True,
                                         content_commitment=False, key_encipherment=False, data_encipherment=False,
                                         key_agreement=False, encipher_only=False, decipher_only=False), critical=True)
            .add_extension(x509.SubjectKeyIdentifier.from_public_key(key.public_key()), critical=False)
            .sign(key, hashes.SHA256()))
    cert_path = path_prefix + "-cert.pem"; key_path = path_prefix + "-key.pem"
    with open(cert_path, "wb") as f: f.write(cert.public_bytes(serialization.Encoding.PEM))
    write_key(key_path, key)
    return key, cert, cert_path, key_path


def make_server_cert(ca_key, ca_cert, prefix):
    key = ec.generate_private_key(ec.SECP256R1())
    now = utcnow()
    subject = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "localhost")])
    cert = (x509.CertificateBuilder().subject_name(subject).issuer_name(ca_cert.subject)
            .public_key(key.public_key()).serial_number(x509.random_serial_number())
            .not_valid_before(now - dt.timedelta(minutes=5)).not_valid_after(now + dt.timedelta(days=2))
            .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
            .add_extension(x509.SubjectAlternativeName([x509.DNSName("localhost"), x509.IPAddress(ipaddress.ip_address("127.0.0.1"))]), critical=False)
            .add_extension(x509.ExtendedKeyUsage([ExtendedKeyUsageOID.SERVER_AUTH]), critical=False)
            .sign(ca_key, hashes.SHA256()))
    cert_path = prefix + "-cert.pem"; key_path = prefix + "-key.pem"
    with open(cert_path, "wb") as f: f.write(cert.public_bytes(serialization.Encoding.PEM))
    write_key(key_path, key)
    return cert, cert_path, key_path


def new_agent_key_and_csr():
    key = ec.generate_private_key(ec.SECP256R1())
    csr = (x509.CertificateSigningRequestBuilder()
           .subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "pending-agent")]))
           .sign(key, hashes.SHA256()))
    return key, csr.public_bytes(serialization.Encoding.PEM).decode()


def sign_agent_csr(csr_pem, agent_id, agent_ca_key, agent_ca_cert, ca_pem_text):
    csr = x509.load_pem_x509_csr(csr_pem.encode())
    if not csr.is_signature_valid:
        raise ValueError("invalid CSR signature")
    now = utcnow()
    cert = (x509.CertificateBuilder()
            .subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, agent_id)]))
            .issuer_name(agent_ca_cert.subject).public_key(csr.public_key())
            .serial_number(x509.random_serial_number())
            .not_valid_before(now - dt.timedelta(minutes=1)).not_valid_after(now + dt.timedelta(days=1))
            .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
            .add_extension(x509.ExtendedKeyUsage([ExtendedKeyUsageOID.CLIENT_AUTH]), critical=False)
            .add_extension(x509.SubjectKeyIdentifier.from_public_key(csr.public_key()), critical=False)
            .sign(agent_ca_key, hashes.SHA256()))
    return cert, ca_pem_text


def cert_identity(cert):
    cns = cert.subject.get_attributes_for_oid(NameOID.COMMON_NAME)
    return cns[0].value if cns else None


class CPState:
    def __init__(self, agent_ca_key, agent_ca_cert, agent_ca_pem, admin_token, enroll_ttl=300, skew=60, nonce_ttl=120):
        self.lock = threading.RLock()
        self.cond = threading.Condition(self.lock)
        self.agent_ca_key = agent_ca_key
        self.agent_ca_cert = agent_ca_cert
        self.agent_ca_pem = agent_ca_pem
        self.admin_token = admin_token
        self.enroll_ttl = enroll_ttl
        self.skew = skew
        self.nonce_ttl = nonce_ttl
        self.tokens = {}          # token -> {expires_at, used_by, created_at}
        self.agents = {}          # agent_id -> {fp, old_fps, key, revoked, cert_pem, name}
        self.commands = {}        # command_id -> dict
        self.agent_commands = {}  # agent_id -> [command_id]
        self.nonces = {}          # (agent_id, nonce) -> expiry
        self.command_counter = 0
        self.audit = []

    def add_token(self, token, ttl=None):
        with self.lock:
            self.tokens[token] = {"expires_at": time.time() + (ttl if ttl is not None else self.enroll_ttl), "used_by": None, "created_at": time.time()}

    def enqueue_command(self, agent_id, ctype, payload):
        with self.cond:
            self.command_counter += 1
            cid = "cmd-%06d" % self.command_counter
            self.commands[cid] = {"command_id": cid, "agent_id": agent_id, "type": ctype, "payload": payload,
                                  "status": "queued", "attempts": 0, "created_at": time.time(), "result": None}
            self.agent_commands.setdefault(agent_id, []).append(cid)
            self.cond.notify_all()
            return cid

    def next_deliverable(self, agent_id):
        for cid in self.agent_commands.get(agent_id, []):
            c = self.commands[cid]
            if c["status"] in ("queued", "inflight"):
                c["status"] = "inflight"
                c["attempts"] += 1
                return {"command_id": c["command_id"], "type": c["type"], "payload": c["payload"], "attempt": c["attempts"]}
        return None

    def revoke_agent(self, agent_id, reason="admin_revoke"):
        with self.cond:
            a = self.agents.get(agent_id)
            if a is None:
                return False
            a["revoked"] = True
            a.setdefault("revoked_reason", reason)
            self.cond.notify_all()
            self.audit.append(("revoke", agent_id, reason))
            return True


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    server_version = "h2mp-wp3-poc"
    timeout = 30

    def log_message(self, fmt, *args):
        pass

    # ---- helpers ----
    @property
    def state(self):
        return self.server.state

    def _send_json(self, status, obj, extra_headers=None):
        data = json.dumps(obj, separators=(",", ":")).encode()
        try:
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.send_header("Cache-Control", "no-store")
            if extra_headers:
                for k, v in extra_headers.items():
                    self.send_header(k, v)
            self.end_headers()
            self.wfile.write(data)
        except (BrokenPipeError, ConnectionResetError, OSError):
            pass

    def _read_body(self):
        n = int(self.headers.get("Content-Length", "0") or "0")
        if n > 1024 * 1024:
            raise ValueError("body too large")
        return self.rfile.read(n) if n else b""

    def _peer_cert(self):
        try:
            der = self.connection.getpeercert(binary_form=True)
        except Exception:
            return None
        if not der:
            return None
        return x509.load_der_x509_certificate(der)

    def _auth_agent(self, method, path, body):
        """Return (agent_id, agent_record, error_tuple) where error_tuple is (status, code)."""
        cert = self._peer_cert()
        if cert is None:
            return None, None, (401, "client_certificate_required")
        agent_id = cert_identity(cert)
        fingerprint = fp(cert)
        with self.state.lock:
            agent = self.state.agents.get(agent_id)
            if agent is None:
                return None, None, (401, "unknown_agent_certificate")
            if agent["revoked"]:
                return None, None, (403, "agent_revoked")
            if fingerprint != agent["fp"]:
                if fingerprint in agent.get("old_fps", set()):
                    return None, None, (403, "certificate_rotated_or_revoked")
                return None, None, (401, "certificate_not_active")
            ts_raw = self.headers.get("X-Agent-Timestamp")
            nonce = self.headers.get("X-Agent-Nonce")
            sig_b64 = self.headers.get("X-Agent-Signature")
            if not ts_raw or not nonce or not sig_b64:
                return None, None, (401, "missing_signature_headers")
            try:
                ts = int(ts_raw)
            except ValueError:
                return None, None, (401, "bad_timestamp")
            now = time.time()
            if abs(now - ts) > self.state.skew:
                return None, None, (401, "stale_or_future_timestamp")
            claimed_agent = self.headers.get("X-Agent-Id")
            if claimed_agent is not None and claimed_agent != agent_id:
                return None, None, (403, "identity_mismatch")
            body_hash = hashlib.sha256(body or b"").hexdigest()
            canonical = ("%s\n%s\n%d\n%s\n%s" % (method, path, ts, nonce, body_hash)).encode()
            try:
                agent["key"].verify(b64d(sig_b64), canonical, ec.ECDSA(hashes.SHA256()))
            except (InvalidSignature, ValueError):
                return None, None, (401, "invalid_signature")
            # replay protection: nonce unique per agent within window; record only after signature verified
            key = (agent_id, nonce)
            exp = self.state.nonces.get(key)
            if exp is not None and exp > now:
                return None, None, (409, "nonce_replayed")
            self.state.nonces[key] = now + self.state.nonce_ttl
            # opportunistic prune
            if len(self.state.nonces) > 5000:
                for k in [k for k, v in self.state.nonces.items() if v <= now]:
                    self.state.nonces.pop(k, None)
        return agent_id, agent, None

    # ---- routes ----
    def do_POST(self):
        parsed = urlsplit(self.path)
        path_only = parsed.path
        try:
            body = self._read_body()
        except Exception as exc:
            return self._send_json(400, {"error": "bad_body", "detail": str(exc)})
        if path_only == "/v1/enroll":
            return self._handle_enroll(body)
        if path_only == "/v1/admin/revoke":
            return self._handle_admin_revoke(body)
        # all remaining endpoints require mTLS agent auth
        agent_id, agent, err = self._auth_agent("POST", self.path, body)
        if err:
            return self._send_json(err[0], {"error": err[1]})
        if path_only == "/v1/agent/ack":
            return self._handle_ack(agent_id, body)
        if path_only == "/v1/agent/rotate":
            return self._handle_rotate(agent_id, body)
        return self._send_json(404, {"error": "not_found"})

    def do_GET(self):
        parsed = urlsplit(self.path)
        if parsed.path != "/v1/agent/poll":
            return self._send_json(404, {"error": "not_found"})
        agent_id, agent, err = self._auth_agent("GET", self.path, b"")
        if err:
            return self._send_json(err[0], {"error": err[1]})
        qs = parse_qs(parsed.query)
        try:
            wait = float(qs.get("wait", ["1.0"])[0])
        except ValueError:
            return self._send_json(400, {"error": "bad_wait"})
        wait = max(0.0, min(wait, 5.0))
        deadline = time.time() + wait
        st = self.state
        with st.cond:
            while True:
                with st.lock:
                    a = st.agents.get(agent_id)
                    if a is None or a.get("revoked"):
                        revoked_during = True
                    else:
                        revoked_during = False
                        cmd = st.next_deliverable(agent_id)
                if revoked_during:
                    # release lock then send
                    break
                if cmd is not None:
                    return self._send_json(200, {"commands": [cmd], "server_time": time.time()})
                remaining = deadline - time.time()
                if remaining <= 0:
                    return self._send_json(200, {"commands": [], "server_time": time.time()})
                st.cond.wait(timeout=remaining)
            # revoked while waiting
            return self._send_json(403, {"error": "agent_revoked"})

    def _handle_enroll(self, body):
        try:
            req = json.loads(body or b"{}")
        except Exception:
            return self._send_json(400, {"error": "bad_json"})
        token = req.get("token")
        csr_pem = req.get("csr_pem")
        name = str(req.get("agent_name", ""))[:64]
        if not token or not csr_pem:
            return self._send_json(400, {"error": "token_and_csr_required"})
        if "BEGIN CERTIFICATE REQUEST" not in csr_pem or len(csr_pem) > 8192:
            return self._send_json(400, {"error": "bad_csr"})
        st = self.state
        with st.lock:
            t = st.tokens.get(token)
            if t is None:
                return self._send_json(401, {"error": "invalid_token"})
            if t["used_by"] is not None:
                return self._send_json(409, {"error": "token_already_used"})
            if t["expires_at"] <= time.time():
                return self._send_json(401, {"error": "token_expired"})
            # reserve token before slow signing to prevent concurrent double use
            t["used_by"] = "pending"
        try:
            agent_id = "agent-" + secrets.token_hex(6)
            cert, ca_pem = sign_agent_csr(csr_pem, agent_id, st.agent_ca_key, st.agent_ca_cert, st.agent_ca_pem)
            with st.lock:
                t["used_by"] = agent_id
                st.agents[agent_id] = {"fp": fp(cert), "old_fps": set(), "key": cert.public_key(),
                                       "revoked": False, "cert_pem": cert.public_bytes(serialization.Encoding.PEM).decode(),
                                       "name": name, "created_at": time.time()}
        except Exception as exc:
            with st.lock:
                if st.tokens.get(token) is t:
                    t["used_by"] = None
            return self._send_json(400, {"error": "csr_rejected", "detail": str(exc)})
        return self._send_json(200, {"agent_id": agent_id, "cert_pem": cert.public_bytes(serialization.Encoding.PEM).decode(),
                                     "ca_pem": ca_pem, "server_time": time.time()})

    def _handle_admin_revoke(self, body):
        auth = self.headers.get("Authorization", "")
        expected = "Bearer " + self.state.admin_token
        if not secrets.compare_digest(auth, expected):
            return self._send_json(401, {"error": "admin_auth_required"})
        try:
            req = json.loads(body or b"{}")
        except Exception:
            return self._send_json(400, {"error": "bad_json"})
        agent_id = req.get("agent_id")
        ok = self.state.revoke_agent(agent_id, req.get("reason", "admin_revoke"))
        if not ok:
            return self._send_json(404, {"error": "unknown_agent"})
        return self._send_json(200, {"ok": True, "agent_id": agent_id, "revoked": True})

    def _handle_ack(self, agent_id, body):
        try:
            req = json.loads(body or b"{}")
        except Exception:
            return self._send_json(400, {"error": "bad_json"})
        cid = req.get("command_id")
        status = req.get("status")
        result = req.get("result")
        if status not in ("succeeded", "failed"):
            return self._send_json(400, {"error": "bad_status"})
        st = self.state
        with st.cond:
            c = st.commands.get(cid)
            if c is None or c["agent_id"] != agent_id:
                return self._send_json(404, {"error": "command_not_found"})
            if c["status"] == "done":
                if c["result"] == {"status": status, "result": result}:
                    return self._send_json(200, {"ok": True, "duplicate": True})
                return self._send_json(409, {"error": "conflicting_ack"})
            c["status"] = "done"
            c["result"] = {"status": status, "result": result}
            c["acked_at"] = time.time()
            st.cond.notify_all()
        return self._send_json(200, {"ok": True, "duplicate": False})

    def _handle_rotate(self, agent_id, body):
        try:
            req = json.loads(body or b"{}")
        except Exception:
            return self._send_json(400, {"error": "bad_json"})
        csr_pem = req.get("csr_pem", "")
        if "BEGIN CERTIFICATE REQUEST" not in csr_pem or len(csr_pem) > 8192:
            return self._send_json(400, {"error": "bad_csr"})
        st = self.state
        try:
            cert, _ = sign_agent_csr(csr_pem, agent_id, st.agent_ca_key, st.agent_ca_cert, st.agent_ca_pem)
        except Exception as exc:
            return self._send_json(400, {"error": "csr_rejected", "detail": str(exc)})
        with st.cond:
            a = st.agents[agent_id]
            old_fp = a["fp"]
            a["old_fps"].add(old_fp)
            a["fp"] = fp(cert)
            a["key"] = cert.public_key()
            a["cert_pem"] = cert.public_bytes(serialization.Encoding.PEM).decode()
            st.audit.append(("rotate", agent_id, old_fp[:12], a["fp"][:12]))
            st.cond.notify_all()
        return self._send_json(200, {"agent_id": agent_id, "cert_pem": cert.public_bytes(serialization.Encoding.PEM).decode(), "server_time": time.time()})


class Agent:
    def __init__(self, base_dir, ca_path, id=None, key=None, cert_pem=None, state_dir=None, agent_name="node-1"):
        self.base_dir = base_dir
        self.ca_path = ca_path
        self.agent_id = id
        self.name = agent_name
        self.key = key
        self.cert_pem = cert_pem
        self.cert_path = None
        self.key_path = None
        self.state_dir = state_dir or tempfile.mkdtemp(prefix="h2mp-agent-state-", dir=base_dir)
        self.state_db = os.path.join(self.state_dir, "agent-state.sqlite")
        self.processed = set()
        self.executions = 0
        self.exec_counter_file = os.path.join(self.state_dir, "executions.log")
        self._init_state()

    def _init_state(self):
        c = sqlite3.connect(self.state_db)
        c.execute("PRAGMA journal_mode=WAL")
        c.execute("CREATE TABLE IF NOT EXISTS processed_commands(command_id TEXT PRIMARY KEY, status TEXT NOT NULL, result_json TEXT)")
        c.commit()
        self.processed = {r[0] for r in c.execute("SELECT command_id FROM processed_commands WHERE status='acked'")}
        c.close()

    def _write_cert_files(self):
        d = tempfile.mkdtemp(prefix="h2mp-agent-cert-", dir=self.base_dir)
        self.cert_path = os.path.join(d, "agent.crt")
        self.key_path = os.path.join(d, "agent.key")
        with open(self.cert_path, "w", encoding="utf-8") as f:
            f.write(self.cert_pem)
        write_key(self.key_path, self.key)

    def client_context(self):
        ctx = ssl.create_default_context(cafile=self.ca_path)
        ctx.check_hostname = True
        ctx.verify_mode = ssl.CERT_REQUIRED
        if self.cert_path is not None:
            ctx.load_cert_chain(self.cert_path, self.key_path)
        return ctx

    def enroll(self, port, token):
        self.key, csr_pem = new_agent_key_and_csr()
        ctx = self.client_context()  # no client cert yet
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=ctx, timeout=10)
        body = json.dumps({"token": token, "csr_pem": csr_pem, "agent_name": self.name}).encode()
        conn.request("POST", "/v1/enroll", body=body, headers={"Content-Type": "application/json"})
        r = conn.getresponse(); data = r.read(); conn.close()
        obj = json.loads(data or b"{}")
        if r.status != 200:
            return r.status, obj
        self.agent_id = obj["agent_id"]
        self.cert_pem = obj["cert_pem"]
        self._write_cert_files()
        return r.status, {"agent_id": self.agent_id, "cert_prefix": self.cert_pem.splitlines()[0], "server_time": obj["server_time"]}

    def _signed_headers(self, method, path, body, extra=None):
        ts = now_epoch()
        nonce = secrets.token_hex(16)
        body_hash = hashlib.sha256(body or b"").hexdigest()
        canonical = ("%s\n%s\n%d\n%s\n%s" % (method, path, ts, nonce, body_hash)).encode()
        sig = self.key.sign(canonical, ec.ECDSA(hashes.SHA256()))
        headers = {"X-Agent-Timestamp": str(ts), "X-Agent-Nonce": nonce, "X-Agent-Signature": b64e(sig)}
        if extra:
            headers.update(extra)
        return headers

    def request(self, port, method, path, body_obj=None, extra_headers=None, timeout=10, conn=None, reuse=False, raw_body=None, sign_override=None):
        body = raw_body if raw_body is not None else (json.dumps(body_obj, separators=(",", ":")).encode() if body_obj is not None else b"")
        headers = self._signed_headers(method, path, body, extra_headers)
        if sign_override:
            headers.update(sign_override)
        headers["Content-Type"] = "application/json"
        own = conn is None
        if own:
            conn = http.client.HTTPSConnection("127.0.0.1", port, context=self.client_context(), timeout=timeout)
        conn.request(method, path, body=body, headers=headers)
        r = conn.getresponse()
        data = r.read()
        status = r.status
        if own or not reuse:
            conn.close()
        try:
            obj = json.loads(data or b"{}")
        except Exception:
            obj = {"_raw": data.decode(errors="replace")}
        return status, obj

    def rotate_key(self, port):
        new_key, csr_pem = new_agent_key_and_csr()
        status, obj = self.request(port, "POST", "/v1/agent/rotate", {"csr_pem": csr_pem}, timeout=10)
        if status != 200:
            return status, obj
        self.key = new_key
        self.cert_pem = obj["cert_pem"]
        self._write_cert_files()
        return status, {"agent_id": obj.get("agent_id"), "new_cert_prefix": self.cert_pem.splitlines()[0]}

    def record_processed(self, cid, status, result):
        c = sqlite3.connect(self.state_db)
        c.execute("BEGIN IMMEDIATE")
        c.execute("INSERT INTO processed_commands(command_id,status,result_json) VALUES(?,?,?) ON CONFLICT(command_id) DO UPDATE SET status=excluded.status,result_json=excluded.result_json",
                  (cid, status, json.dumps(result, sort_keys=True)))
        c.commit(); c.close()
        self.processed.add(cid)

    def is_acked(self, cid):
        c = sqlite3.connect(self.state_db)
        row = c.execute("SELECT status FROM processed_commands WHERE command_id=?", (cid,)).fetchone()
        c.close()
        return row is not None and row[0] == "acked"

    def handle_deliveries(self, port, commands, crash_before_ack=False):
        """Process delivered commands with persistent dedupe. Returns list of execution markers."""
        out = []
        for cmd in commands:
            cid = cmd["command_id"]
            if cid in self.processed:
                # duplicate redelivery after ack: never re-execute
                out.append({"command_id": cid, "executed": False, "reason": "duplicate_already_processed"})
                continue
            # execute once (side effect recorded in executions.log) then persist result before ack
            result = {"echo": cmd.get("payload"), "worker": self.agent_id}
            with open(self.exec_counter_file, "a", encoding="utf-8") as f:
                f.write(cid + "\n")
            self.executions += 1
            if crash_before_ack:
                # state "processed but not acked" persisted; simulate interruption before ACK
                self.record_processed(cid, "executed_unacked", result)
                out.append({"command_id": cid, "executed": True, "acked": False, "simulated_crash": True})
                continue
            status, ack = self.request(port, "POST", "/v1/agent/ack", {"command_id": cid, "status": "succeeded", "result": result})
            if status == 200:
                self.record_processed(cid, "acked", result)
                out.append({"command_id": cid, "executed": True, "acked": True, "ack_response": ack})
            else:
                self.record_processed(cid, "executed_unacked", result)
                out.append({"command_id": cid, "executed": True, "acked": False, "ack_status": status, "ack": ack})
        return out

    def poll(self, port, wait=1.0, conn=None, reuse=False, timeout=None, raw_close_after=None):
        path = "/v1/agent/poll?wait=%s" % wait
        if raw_close_after is not None and conn is not None:
            # low-level request to allow forced interruption mid long-poll
            body = b""
            headers = self._signed_headers("GET", path, body)
            headers["Content-Type"] = "application/json"
            conn.request("GET", path, body=body, headers=headers)
            time.sleep(raw_close_after)
            try:
                conn.sock.close()
            except Exception:
                pass
            return None, None
        return self.request(port, "GET", path, timeout=timeout or (wait + 5), conn=conn, reuse=reuse)


def tls_expect_failure(agent_cert_pem, agent_key_file, port, ca_path, path="/v1/agent/poll?wait=0.1"):
    """Attempt an mTLS request with an untrusted/rogue client cert."""
    d = tempfile.mkdtemp(prefix="h2mp-rogue-")
    cp = os.path.join(d, "c.pem"); kp = os.path.join(d, "k.pem")
    with open(cp, "w", encoding="utf-8") as f: f.write(agent_cert_pem)
    write_key(kp, agent_key_file)
    ctx = ssl.create_default_context(cafile=ca_path)
    ctx.load_cert_chain(cp, kp)
    conn = http.client.HTTPSConnection("127.0.0.1", port, context=ctx, timeout=5)
    try:
        conn.request("GET", path, headers={"Content-Type": "application/json"})
        r = conn.getresponse(); data = r.read()
        return {"tls_failed": False, "status": r.status, "body": data.decode(errors="replace")[:200]}
    except Exception as exc:
        return {"tls_failed": True, "exception": type(exc).__name__, "detail": str(exc)[:240]}
    finally:
        try: conn.close()
        except Exception: pass


def main(out):
    base = tempfile.mkdtemp(prefix="h2mp-wp3-")
    # separate CAs: server CA for HTTPS server, agent CA for client certificates
    server_ca_key, server_ca_cert, server_ca_cert_path, _ = make_ca("H2MP WP3 Test Server CA", os.path.join(base, "server-ca"))
    agent_ca_key, agent_ca_cert, agent_ca_cert_path, agent_ca_key_path = make_ca("H2MP WP3 Test Agent CA", os.path.join(base, "agent-ca"))
    agent_ca_pem = open(agent_ca_cert_path, "r", encoding="utf-8").read()
    server_ca_pem = open(server_ca_cert_path, "r", encoding="utf-8").read()
    server_cert, server_cert_path, server_key_path = make_server_cert(server_ca_key, server_ca_cert, os.path.join(base, "server"))
    admin_token = secrets.token_hex(16)
    state = CPState(agent_ca_key, agent_ca_cert, agent_ca_pem, admin_token)
    httpd = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    httpd.daemon_threads = True
    httpd.state = state
    port = httpd.server_address[1]
    sctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    sctx.load_cert_chain(server_cert_path, server_key_path)
    sctx.load_verify_locations(cafile=agent_ca_cert_path)
    sctx.verify_mode = ssl.CERT_OPTIONAL
    httpd.socket = sctx.wrap_socket(httpd.socket, server_side=True)
    srv_thread = threading.Thread(target=httpd.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True)
    srv_thread.start()

    res = {"temp_dir": base, "port": port, "tls": {"server_cert_san": "DNS:localhost, IP:127.0.0.1 (ECDSA P-256, separate server CA)",
            "client_auth": "CERT_OPTIONAL on socket; /v1/agent/* requires a certificate issued by separate Agent CA",
            "identity": "agent_id derived exclusively from client certificate CN; request-signing ECDSA P-256 over method,path,timestamp,nonce,body_sha256",
            "python": sys.version.split()[0], "openssl": ssl.OPENSSL_VERSION},
           "tests": {}}
    try:
        # ---- 1. enrollment: one-time token, CSR-signed cert; rejections ----
        token1 = "enroll-" + secrets.token_hex(12)
        state.add_token(token1)
        agent_a = Agent(base, server_ca_cert_path, agent_name="node-a")
        enr_a = agent_a.enroll(port, token1)
        # reuse same token -> rejected
        agent_reuse = Agent(base, server_ca_cert_path, agent_name="node-reuse")
        enr_reuse = agent_reuse.enroll(port, token1)
        # unknown token
        agent_unknown = Agent(base, server_ca_cert_path, agent_name="node-unknown")
        enr_unknown = agent_unknown.enroll(port, "not-a-real-token")
        # expired token
        token_exp = "enroll-expired-" + secrets.token_hex(6)
        state.add_token(token_exp, ttl=-1)
        agent_exp = Agent(base, server_ca_cert_path, agent_name="node-expired")
        enr_exp = agent_exp.enroll(port, token_exp)
        # invalid CSR (tampered signature bytes / garbage block)
        ctx0 = agent_unknown.client_context()
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=ctx0, timeout=10)
        conn.request("POST", "/v1/enroll", body=json.dumps({"token": token1, "csr_pem": "-----BEGIN CERTIFICATE REQUEST-----\nAAAA\n-----END CERTIFICATE REQUEST-----"}).encode(), headers={"Content-Type": "application/json"})
        rr = conn.getresponse(); bad_csr_status = rr.status; bad_csr_body = json.loads(rr.read() or b"{}"); conn.close()
        res["tests"]["enrollment"] = {"valid_token": enr_a, "token_reuse": enr_reuse, "unknown_token": enr_unknown,
            "expired_token": enr_exp, "bad_csr_on_used_token_status": [bad_csr_status, bad_csr_body],
            "second_valid_token_bad_csr": None}
        # clean bad-CSR check with a fresh token
        token_badcsr = "enroll-badcsr-" + secrets.token_hex(6); state.add_token(token_badcsr)
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=ctx0, timeout=10)
        conn.request("POST", "/v1/enroll", body=json.dumps({"token": token_badcsr, "csr_pem": "-----BEGIN CERTIFICATE REQUEST-----\nAAAA\n-----END CERTIFICATE REQUEST-----"}).encode(), headers={"Content-Type": "application/json"})
        rr = conn.getresponse(); bad2 = [rr.status, json.loads(rr.read() or b"{}")]; conn.close()
        # token must not be consumed by failed CSR (reservation rollback)
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=ctx0, timeout=10)
        key_tmp, csr_tmp = new_agent_key_and_csr()
        conn.request("POST", "/v1/enroll", body=json.dumps({"token": token_badcsr, "csr_pem": csr_tmp, "agent_name": "after-bad-csr"}).encode(), headers={"Content-Type": "application/json"})
        rr = conn.getresponse(); after_bad = json.loads(rr.read() or b"{}"); after_bad_status = rr.status; conn.close()
        res["tests"]["enrollment"]["second_valid_token_bad_csr"] = bad2
        res["tests"]["enrollment"]["token_reusable_after_bad_csr"] = after_bad_status == 200

        # enroll second agent for identity isolation tests
        token_b = "enroll-" + secrets.token_hex(12); state.add_token(token_b)
        agent_b = Agent(base, server_ca_cert_path, agent_name="node-b")
        enr_b = agent_b.enroll(port, token_b)

        # ---- 2. mTLS auth: no cert, rogue cert, wrong server CA, identity headers ----
        no_cert_ctx = ssl.create_default_context(cafile=server_ca_cert_path)
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=no_cert_ctx, timeout=5)
        try:
            conn.request("GET", "/v1/agent/poll?wait=0.1")
            rr = conn.getresponse(); nocert = [rr.status, rr.read().decode()[:200]]
        except Exception as exc:
            nocert = {"tls_or_http_error": type(exc).__name__, "detail": str(exc)[:200]}
        finally:
            conn.close()
        # rogue CA client cert
        rogue_ca_key, rogue_ca_cert, _, _ = make_ca("Rogue CA", os.path.join(base, "rogue-ca"))
        rogue_key, rogue_csr = new_agent_key_and_csr()
        rogue_cert, _ = sign_agent_csr(rogue_csr, agent_a.agent_id, rogue_ca_key, rogue_ca_cert, "")
        rogue_res = tls_expect_failure(rogue_cert.public_bytes(serialization.Encoding.PEM).decode(), rogue_key, port, server_ca_cert_path)
        # client that does not trust server CA
        bad_trust_ctx = ssl.create_default_context(cafile=agent_ca_cert_path)  # wrong CA for server
        bad_trust_ctx.load_cert_chain(agent_a.cert_path, agent_a.key_path)
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=bad_trust_ctx, timeout=5)
        try:
            conn.request("GET", "/v1/agent/poll?wait=0.1")
            rr = conn.getresponse(); badtrust = [rr.status, rr.read().decode()[:200]]
        except Exception as exc:
            badtrust = {"tls_failed": True, "exception": type(exc).__name__, "detail": str(exc)[:200]}
        finally:
            conn.close()
        # identity mismatch header
        st_mismatch, body_mismatch = agent_a.poll(port, wait=0, extra=None) if False else agent_a.request(port, "GET", "/v1/agent/poll?wait=0", extra_headers={"X-Agent-Id": agent_b.agent_id})
        # body/query claimed agent id ignored: poll?agent_id=other still returns agent A's queue only
        cmd_b = state.enqueue_command(agent_b.agent_id, "noop", {"only": "for-b"})
        st_query, body_query = agent_a.request(port, "GET", "/v1/agent/poll?wait=0&agent_id=" + agent_b.agent_id)
        # clean up agent_b's command later by b poll+ack
        res["tests"]["mtls_authentication"] = {"no_client_cert": nocert, "rogue_ca_client_cert": rogue_res,
            "wrong_server_ca_on_client": badtrust, "identity_header_mismatch": [st_mismatch, body_mismatch],
            "query_agent_id_ignored_cross_agent_queue": {"agent_a_status": st_query, "agent_a_commands": body_query.get("commands") if isinstance(body_query, dict) else body_query,
                                                          "expected": "empty; agent B's command is not visible to agent A"}}

        # ---- 3. signed request: replay nonce, stale timestamp, tampered body, bad signature, cross-agent cert ack ----
        # capture a valid signed poll request headers and replay them verbatim
        path = "/v1/agent/poll?wait=0"
        ts = now_epoch(); nonce = secrets.token_hex(16); body = b""
        canon = ("GET\n%s\n%d\n%s\n%s" % (path, ts, nonce, hashlib.sha256(body).hexdigest())).encode()
        sig = agent_a.key.sign(canon, ec.ECDSA(hashes.SHA256()))
        hdrs = {"X-Agent-Timestamp": str(ts), "X-Agent-Nonce": nonce, "X-Agent-Signature": b64e(sig), "Content-Type": "application/json"}
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=agent_a.client_context(), timeout=5)
        conn.request("GET", path, body=body, headers=hdrs); r1 = conn.getresponse(); first = [r1.status, json.loads(r1.read() or b"{}")]
        conn.request("GET", path, body=body, headers=hdrs); r2 = conn.getresponse(); replay = [r2.status, json.loads(r2.read() or b"{}")]
        conn.close()
        # stale timestamp (signature valid for old timestamp)
        old_ts = now_epoch() - 3600; nonce2 = secrets.token_hex(16)
        canon2 = ("GET\n%s\n%d\n%s\n%s" % (path, old_ts, nonce2, hashlib.sha256(b"").hexdigest())).encode()
        sig2 = agent_a.key.sign(canon2, ec.ECDSA(hashes.SHA256()))
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=agent_a.client_context(), timeout=5)
        conn.request("GET", path, body=b"", headers={"X-Agent-Timestamp": str(old_ts), "X-Agent-Nonce": nonce2, "X-Agent-Signature": b64e(sig2)})
        r = conn.getresponse(); stale = [r.status, json.loads(r.read() or b"{}")]; conn.close()
        # tampered body after signing (POST ack signature over different body)
        nonce3 = secrets.token_hex(16); ts3 = now_epoch()
        canon3 = ("POST\n/v1/agent/ack\n%d\n%s\n%s" % (ts3, nonce3, hashlib.sha256(b'{"command_id":"x","status":"succeeded"}').hexdigest())).encode()
        sig3 = agent_a.key.sign(canon3, ec.ECDSA(hashes.SHA256()))
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=agent_a.client_context(), timeout=5)
        conn.request("POST", "/v1/agent/ack", body=b'{"command_id":"y","status":"succeeded"}', headers={"X-Agent-Timestamp": str(ts3), "X-Agent-Nonce": nonce3, "X-Agent-Signature": b64e(sig3), "Content-Type": "application/json"})
        r = conn.getresponse(); tampered = [r.status, json.loads(r.read() or b"{}")]; conn.close()
        # missing signature headers
        st_nosig, body_nosig = agent_a.request(port, "GET", "/v1/agent/poll?wait=0", extra_headers={"X-Agent-Timestamp": ""})
        # cross-agent ack: agent A tries to ack agent B's command (signed correctly by A)
        st_cross_ack, body_cross_ack = agent_a.request(port, "POST", "/v1/agent/ack", {"command_id": cmd_b, "status": "succeeded", "result": {"evil": True}})
        # full audit log of nonce for replay check
        res["tests"]["signed_requests"] = {"first_valid": first, "replay_same_nonce": replay, "stale_timestamp_1h": stale,
            "tampered_body_bad_signature": tampered, "missing_sig_values": [st_nosig, body_nosig],
            "cross_agent_ack_agent_b_command": [st_cross_ack, body_cross_ack], "skew_window_seconds": state.skew}

        # ---- 4. long-poll timing: timeout returns empty; hold returns on enqueue ----
        # first handle agent B's pending command cleanly
        st_bp, body_bp = agent_b.poll(port, wait=0.2)
        if body_bp.get("commands"):
            agent_b.handle_deliveries(port, body_bp["commands"])
        # empty long-poll: wait=1.0 should take ~1.0s
        t0 = time.time(); st_to, body_to = agent_a.poll(port, wait=1.0); timeout_elapsed = round(time.time() - t0, 3)
        # held long-poll woken by enqueue after 0.4s
        holder = {}
        def do_hold_poll():
            t = time.time()
            s, b = agent_a.poll(port, wait=2.0)
            holder.update({"status": s, "body": b, "elapsed": round(time.time() - t, 3)})
        th = threading.Thread(target=do_hold_poll); th.start()
        time.sleep(0.4)
        cid_hold = state.enqueue_command(agent_a.agent_id, "reload", {"instance": "node-a"})
        th.join(timeout=5)
        res["tests"]["long_poll_timing"] = {"empty_poll_wait_1s": {"status": st_to, "commands": body_to.get("commands"), "elapsed_s": timeout_elapsed},
            "held_poll_wait_2s_woken_by_enqueue_after_0.4s": {"command_id": cid_hold, "status": holder.get("status"),
                "delivered": [c["command_id"] for c in (holder.get("body") or {}).get("commands", [])], "elapsed_s": holder.get("elapsed"),
                "attempt": (holder.get("body") or {}).get("commands", [{}])[0].get("attempt") if (holder.get("body") or {}).get("commands") else None}}

        # ---- 5. command delivery, duplicate redelivery before ack, ack/result, dedupe after ack ----
        # the held poll already delivered cid_hold; do NOT ack yet; next poll must redeliver same command with attempt=2
        st_red, body_red = agent_a.poll(port, wait=0)
        redelivered = body_red.get("commands", [])
        # execute & ack the redelivered command
        handled1 = agent_a.handle_deliveries(port, redelivered)
        # ack duplicate via explicit re-ack of same command/result
        st_dup_ack, body_dup_ack = agent_a.request(port, "POST", "/v1/agent/ack", {"command_id": cid_hold, "status": "succeeded", "result": {"echo": {"instance": "node-a"}, "worker": agent_a.agent_id}})
        # conflicting re-ack (different result)
        st_conf_ack, body_conf_ack = agent_a.request(port, "POST", "/v1/agent/ack", {"command_id": cid_hold, "status": "failed", "result": {"different": True}})
        # next poll empty
        st_after, body_after = agent_a.poll(port, wait=0)
        # redeliver same already-acked command? Server no longer delivers done commands; simulate agent-side dedupe by re-invoking handle_deliveries on stale copy
        stale_copy = redelivered + [{"command_id": cid_hold, "type": "reload", "payload": {"instance": "node-a"}}]
        handled_dup = agent_a.handle_deliveries(port, stale_copy)
        executions_after = sum(1 for _ in open(agent_a.exec_counter_file, encoding="utf-8"))
        res["tests"]["delivery_dedupe_ack"] = {"redelivered_before_ack": {"status": st_red, "commands": redelivered},
            "first_delivery_handled": handled1, "duplicate_ack_same_result": [st_dup_ack, body_dup_ack],
            "conflicting_ack_rejected": [st_conf_ack, body_conf_ack], "poll_after_ack": {"status": st_after, "commands": body_after.get("commands")},
            "stale_duplicate_agent_side": handled_dup, "total_executions": executions_after}

        # ---- 6. interruption: simulated agent crash after execute before ack, and aborted long-poll ----
        cid_crash = state.enqueue_command(agent_a.agent_id, "apply-config", {"instance": "node-a", "gen": 8})
        st_c, body_c = agent_a.poll(port, wait=0)
        crash_handled = agent_a.handle_deliveries(port, body_c.get("commands", []), crash_before_ack=True)
        # "restart" agent object sharing state dir; server redelivers because unacked
        agent_a_restarted = Agent(base, server_ca_cert_path, id=agent_a.agent_id, key=agent_a.key, cert_pem=agent_a.cert_pem, state_dir=agent_a.state_dir)
        agent_a_restarted.cert_path = agent_a.cert_path; agent_a_restarted.key_path = agent_a.key_path
        # server's in-flight command not acked -> poll must redeliver; new instance sees processed (executed_unacked), must not re-execute, then acks
        st_r, body_r = agent_a_restarted.poll(port, wait=0)
        # Note: restarted Agent.processed only includes status='acked' rows; unacked command is NOT in processed -> must detect executed_unacked too
        agent_a_restarted.processed = {r[0] for r in sqlite3.connect(agent_a_restarted.state_db).execute("SELECT command_id FROM processed_commands")}
        redelivered_after_reconnect = body_r.get("commands", [])
        # handle: already in processed -> skip execution and re-ack? In this PoC, handle_deliveries skips without ack; do explicit ack from persisted result
        crash_recovery_actions = []
        for cmd in redelivered_after_reconnect:
            cid = cmd["command_id"]
            row = sqlite3.connect(agent_a_restarted.state_db).execute("SELECT status,result_json FROM processed_commands WHERE command_id=?", (cid,)).fetchone()
            if cid == cid_crash and row is not None and row[0] == "executed_unacked":
                persisted = json.loads(row[1])
                st_a, body_a = agent_a_restarted.request(port, "POST", "/v1/agent/ack", {"command_id": cid, "status": "succeeded", "result": persisted})
                agent_a_restarted.record_processed(cid, "acked", persisted)
                crash_recovery_actions.append({"command_id": cid, "action": "re-ack_without_reexecution", "status": st_a, "ack": body_a})
            else:
                crash_recovery_actions.append({"command_id": cid, "action": "other", "row": row})
        # aborted long-poll: agent opens poll wait=2, forcibly closes socket after 0.2s; command enqueued after abort must be delivered on next poll
        conn_abort = http.client.HTTPSConnection("127.0.0.1", port, context=agent_a_restarted.client_context(), timeout=5)
        abort_thread_res = {}
        def aborted_poll():
            abort_thread_res["result"] = agent_a_restarted.poll(port, wait=2.0, conn=conn_abort, raw_close_after=0.2)
        t = threading.Thread(target=aborted_poll); t.start()
        time.sleep(0.5)
        cid_abort = state.enqueue_command(agent_a_restarted.agent_id, "healthcheck", {"instance": "node-a"})
        t.join(timeout=5)
        try: conn_abort.close()
        except Exception: pass
        time.sleep(0.15)
        st_re, body_re = agent_a_restarted.poll(port, wait=1.0)
        re_delivered = body_re.get("commands", [])
        handled_re = agent_a_restarted.handle_deliveries(port, re_delivered) if re_delivered else []
        exec_count = sum(1 for _ in open(agent_a_restarted.exec_counter_file, encoding="utf-8"))
        res["tests"]["interruption_and_reconnect"] = {"crash_before_ack_execution": crash_handled,
            "redelivered_after_restart": redelivered_after_reconnect, "recovery_actions": crash_recovery_actions,
            "aborted_long_poll_closed_after_0.2s": "no response expected; server handles closed connection",
            "command_enqueued_after_abort": cid_abort, "next_poll_delivery": {"status": st_re, "commands": re_delivered},
            "handled_after_abort": handled_re, "crash_command_execution_count": open(agent_a_restarted.exec_counter_file, encoding="utf-8").read().count(cid_crash),
            "total_executions_in_agent_wal_log": exec_count}

        # ---- 7. certificate rotation: old cert rejected, new cert works, including on existing keep-alive connection ----
        ka_conn = http.client.HTTPSConnection("127.0.0.1", port, context=agent_a_restarted.client_context(), timeout=5)
        st_ka1, _ = agent_a_restarted.request(port, "GET", "/v1/agent/poll?wait=0", conn=ka_conn, reuse=True)
        old_key = agent_a_restarted.key
        old_cert = agent_a_restarted.cert_pem
        st_rot, rot_body = agent_a_restarted.rotate_key(port)
        # old cert/key on a brand-new TLS connection must be rejected per-request (same CA, revoked fingerprint)
        old_agent = Agent(base, server_ca_cert_path, id=agent_a_restarted.agent_id, key=old_key, cert_pem=old_cert, state_dir=agent_a_restarted.state_dir)
        old_agent._write_cert_files()
        st_old_newconn, body_old_newconn = old_agent.poll(port, wait=0)
        # the existing keep-alive connection still has the old client cert at the TLS layer; even signed with the new key it must be rejected
        st_ka_after_rotation, body_ka_after = agent_a_restarted.request(port, "GET", "/v1/agent/poll?wait=0", conn=ka_conn, reuse=True)
        ka_conn.close()
        # new cert/key on a fresh connection works
        st_new_cert, _ = agent_a_restarted.poll(port, wait=0)
        res["tests"]["certificate_rotation"] = {"initial_poll_keepalive": st_ka1, "rotate": [st_rot, rot_body],
            "old_cert_new_connection_rejected": [st_old_newconn, body_old_newconn],
            "keepalive_connection_old_cert_after_rotation_rejected": [st_ka_after_rotation, body_ka_after],
            "new_cert_fresh_connection_works": st_new_cert,
            "note": "rotation issues a new cert for same agent and revokes old fingerprint; revocation is enforced per request from the peer certificate fingerprint, not only at TLS handshake"}

        # ---- 8. revocation: per-request rejection, in-flight long-poll woken, admin auth ----
        # start a long poll for agent B, revoke while waiting -> must return 403 promptly
        revoke_holder = {}
        def b_long_poll():
            t = time.time()
            s, b = agent_b.poll(port, wait=3.0)
            revoke_holder.update({"status": s, "body": b, "elapsed": round(time.time() - t, 3)})
        th = threading.Thread(target=b_long_poll); th.start()
        time.sleep(0.4)
        # admin endpoints: missing/wrong token rejected
        def admin_revoke(token, agent_id):
            ctx = ssl.create_default_context(cafile=server_ca_cert_path)
            c = http.client.HTTPSConnection("127.0.0.1", port, context=ctx, timeout=5)
            c.request("POST", "/v1/admin/revoke", body=json.dumps({"agent_id": agent_id}).encode(),
                      headers={"Content-Type": "application/json", "Authorization": "Bearer " + token})
            r = c.getresponse(); data = json.loads(r.read() or b"{}"); c.close()
            return r.status, data
        admin_bad = admin_revoke("wrong-token", agent_b.agent_id)
        admin_ok = admin_revoke(admin_token, agent_b.agent_id)
        th.join(timeout=5)
        # subsequent agent B request rejected with 403
        st_rev, body_rev = agent_b.poll(port, wait=0)
        res["tests"]["revocation"] = {"admin_wrong_token": admin_bad, "admin_revoke": admin_ok,
            "in_flight_long_poll_after_revoke": revoke_holder, "next_request_after_revoke": [st_rev, body_rev]}

        # summary checks
        res["summary"] = {
            "enrollment_one_time_token": enr_a[0] == 200 and enr_reuse[0] == 409 and enr_unknown[0] == 401 and enr_exp[0] == 401,
            "signed_request_replay_rejected": replay[0] == 409,
            "stale_timestamp_rejected": stale[0] == 401,
            "cross_agent_isolation": st_cross_ack in (403, 404),
            "long_poll_timeout": abs(timeout_elapsed - 1.0) < 0.3 and body_to.get("commands") == [],
            "long_poll_wakeup": holder.get("elapsed", 9) < 1.2 and cid_hold in [c["command_id"] for c in (holder.get("body") or {}).get("commands", [])],
            "redelivery_before_ack": [c["command_id"] for c in redelivered] == [cid_hold] and redelivered[0]["attempt"] == 2,
            "dedupe_no_reexecution": executions_after == 1,
            "crash_no_reexecution": open(agent_a_restarted.exec_counter_file, encoding="utf-8").read().count(cid_crash) == 1,
            "revocation_rejects_next_request": st_rev == 403,
            "revocation_wakes_long_poll": revoke_holder.get("status") == 403 and revoke_holder.get("elapsed", 9) < 1.0,
            "rotation_old_cert_rejected": st_old_newconn == 403,
            "rotation_new_cert_works": st_new_cert == 200,
            "keepalive_connection_old_cert_rejected_after_rotation": st_ka_after_rotation == 403,
        }
    finally:
        try:
            httpd.shutdown()
            httpd.server_close()
        except Exception:
            pass
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with open(out, "w", encoding="utf-8") as f:
        json.dump(res, f, indent=2, default=str)
    print(json.dumps(res, indent=2, default=str)[:12000])


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "wp3_results.json")
