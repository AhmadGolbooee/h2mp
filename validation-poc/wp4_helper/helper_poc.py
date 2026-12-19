#!/usr/bin/env python3
"""WP4 privileged-helper boundary PoC: Unix socket, peer credentials, strict typed RPC.

Isolated validation code only; NOT production code. Runs unprivileged (uid 1000)
on Linux/WSL. Privileged systemd/nftables operations are intentionally NOT executed;
the PoC validates the protocol boundary and allowlists that a root helper would use.
"""
import ast
import hashlib
import json
import os
import re
import socket
import struct
import sys
import tempfile
import threading
import time

MAX_FRAME = 4096
MAX_CONTENT = 16384
HELPER_VERSION = "0.1.0-poc"
OPS = ("ping", "status.get", "config.write", "service.reload")
INSTANCE_RE = re.compile(r"^[a-z0-9][a-z0-9-]{0,31}$")
ID_RE = re.compile(r"^[A-Za-z0-9_-]{1,64}$")
HEX64_RE = re.compile(r"^[0-9a-f]{64}$")
REL_PATH_RE = re.compile(r"^(instances|certs)/[A-Za-z0-9][A-Za-z0-9._-]{0,63}\.(yaml|yml|crt)$")
ERROR_CODES = ("bad_frame", "frame_too_large", "bad_json", "bad_request", "unknown_op", "invalid_params", "permission_denied", "internal_error")


def is_int(v):
    return isinstance(v, int) and not isinstance(v, bool)


def is_str(v, max_len=None, min_len=0):
    if not isinstance(v, str):
        return False
    if len(v) < min_len or (max_len is not None and len(v) > max_len):
        return False
    return True


def err(code, message):
    return {"ok": False, "error": {"code": code, "message": message}}


def parse_json_strict(text):
    def no_dupes(pairs):
        d = {}
        for k, v in pairs:
            if k in d:
                raise ValueError("duplicate key")
            d[k] = v
        return d

    def depth_limit_hook(obj):
        return obj
    val = json.loads(text, object_pairs_hook=no_dupes)
    # explicit depth check
    def depth(x):
        if isinstance(x, dict):
            return 1 + max([depth(v) for v in x.values()] or [0])
        if isinstance(x, list):
            return 1 + max([depth(v) for v in x] or [0])
        return 0
    if depth(val) > 5:
        raise ValueError("nesting too deep")
    return val


class HelperServer:
    def __init__(self, root, sock_path, allowed_uid=None, allowed_gid=None, max_frame=MAX_FRAME):
        self.root = os.path.abspath(root)
        self.sock_path = sock_path
        self.allowed_uid = os.getuid() if allowed_uid is None else allowed_uid
        self.allowed_gid = allowed_gid
        self.max_frame = max_frame
        self.stop_event = threading.Event()
        self.accept_log = []
        self.log_lock = threading.Lock()
        self.write_lock = threading.Lock()
        self.sock = None
        self.thread = None
        self._allowed_dirs = {}
        for d in ("instances", "certs"):
            p = os.path.join(self.root, d)
            os.makedirs(p, exist_ok=True)
            os.chmod(p, 0o700)
            self._allowed_dirs[d] = p

    def start(self):
        os.makedirs(os.path.dirname(self.sock_path), exist_ok=True)
        old_umask = os.umask(0o077)
        try:
            self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            self.sock.bind(self.sock_path)
            os.chmod(self.sock_path, 0o600)
            self.sock.listen(32)
            self.sock.settimeout(0.2)
        finally:
            os.umask(old_umask)
        self.thread = threading.Thread(target=self._accept_loop, daemon=True)
        self.thread.start()

    def stop(self):
        self.stop_event.set()
        try:
            if self.sock:
                self.sock.close()
        except Exception:
            pass
        if self.thread:
            self.thread.join(timeout=2)
        try:
            if os.path.exists(self.sock_path):
                os.unlink(self.sock_path)
        except Exception:
            pass

    def _accept_loop(self):
        while not self.stop_event.is_set():
            try:
                conn, _ = self.sock.accept()
            except socket.timeout:
                continue
            except OSError:
                break
            t = threading.Thread(target=self._handle_conn, args=(conn,), daemon=True)
            t.start()

    def _peer_creds(self, conn):
        raw = conn.getsockopt(socket.SOL_SOCKET, socket.SO_PEERCRED, struct.calcsize("3i"))
        pid, uid, gid = struct.unpack("3i", raw)
        return {"pid": pid, "uid": uid, "gid": gid}

    def _send(self, conn, obj):
        data = (json.dumps(obj, separators=(",", ":")) + "\n").encode("utf-8")
        try:
            conn.sendall(data)
        except OSError:
            pass

    def _handle_conn(self, conn):
        try:
            conn.settimeout(10)
            creds = self._peer_creds(conn)
            allowed = (creds["uid"] == self.allowed_uid) and (self.allowed_gid is None or creds["gid"] == self.allowed_gid)
            with self.log_lock:
                self.accept_log.append({**creds, "allowed": allowed})
            if not allowed:
                self._send(conn, err("permission_denied", "peer credentials do not match helper policy"))
                return
            buf = b""
            while not self.stop_event.is_set():
                try:
                    chunk = conn.recv(1024)
                except socket.timeout:
                    break
                except OSError:
                    break
                if not chunk:
                    break
                buf += chunk
                if b"\n" not in buf:
                    if len(buf) > self.max_frame:
                        self._send(conn, err("frame_too_large", "request frame exceeds limit"))
                        break
                    continue
                line, _, rest = buf.partition(b"\n")
                buf = rest
                if len(line) > self.max_frame:
                    self._send(conn, err("frame_too_large", "request frame exceeds limit"))
                    break
                resp = self._process_frame(line)
                self._send(conn, resp)
                if len(buf) > self.max_frame and b"\n" not in buf:
                    self._send(conn, err("frame_too_large", "request frame exceeds limit"))
                    break
        finally:
            try:
                conn.close()
            except Exception:
                pass

    def _process_frame(self, line):
        if not line:
            return err("bad_frame", "empty request frame")
        try:
            text = line.decode("utf-8", errors="strict")
        except UnicodeDecodeError:
            return err("bad_frame", "request is not valid UTF-8")
        try:
            obj = parse_json_strict(text)
        except Exception:
            # distinguish duplicate key/deep from syntax without echoing input
            return err("bad_json", "request is not valid strict JSON object")
        if not isinstance(obj, dict):
            return err("bad_request", "request must be a JSON object")
        req_id = obj.get("id") if isinstance(obj.get("id"), str) else None
        try:
            resp = self._validate_and_dispatch(obj)
        except Exception:
            resp = err("internal_error", "request failed")
        if req_id is not None and isinstance(resp, dict):
            resp = {"id": req_id, **resp}
        return resp

    def _validate_and_dispatch(self, obj):
        keys = set(obj.keys())
        if keys != {"id", "op", "params"}:
            return err("bad_request", "request must contain exactly id, op, params")
        req_id, op, params = obj["id"], obj["op"], obj["params"]
        if not (isinstance(req_id, str) and ID_RE.match(req_id)):
            return err("bad_request", "invalid request id")
        if not isinstance(op, str):
            return err("bad_request", "invalid op type")
        if op not in OPS:
            return err("unknown_op", "operation not allowed")
        if not isinstance(params, dict):
            return err("invalid_params", "params must be an object")
        if op == "ping":
            if params:
                return err("invalid_params", "ping takes no params")
            return {"ok": True, "result": {"pong": True, "protocol": 1, "helper_version": HELPER_VERSION}}
        if op == "status.get":
            if set(params.keys()) != {"instance"}:
                return err("invalid_params", "status.get requires exactly instance")
            inst = params.get("instance")
            if not (isinstance(inst, str) and INSTANCE_RE.match(inst)):
                return err("invalid_params", "invalid instance identifier")
            return {"ok": True, "result": {"instance": inst, "state": "ready", "mode": "unprivileged-poc"}}
        if op == "service.reload":
            if set(params.keys()) != {"instance", "unit"}:
                return err("invalid_params", "service.reload requires exactly instance and unit")
            inst, unit = params.get("instance"), params.get("unit")
            if not (isinstance(inst, str) and INSTANCE_RE.match(inst)):
                return err("invalid_params", "invalid instance identifier")
            expected_unit = "h2mp-instance@%s.service" % inst
            if not isinstance(unit, str) or unit != expected_unit:
                return err("invalid_params", "unit not in helper allowlist for this instance")
            # Typed, argv-only plan; no shell and no actual privileged invocation in this unprivileged PoC.
            return {"ok": True, "result": {"validated": True, "executed": False, "argv_plan": ["/usr/bin/systemctl", "reload", expected_unit],
                                            "reason": "unprivileged PoC: systemd reload integration not executed"}}
        if op == "config.write":
            if set(params.keys()) != {"path", "content", "sha256"}:
                return err("invalid_params", "config.write requires exactly path, content, sha256")
            path, content, digest = params.get("path"), params.get("content"), params.get("sha256")
            if not (isinstance(path, str) and 1 <= len(path) <= 80 and "\x00" not in path and "\\" not in path):
                return err("invalid_params", "invalid path")
            if not REL_PATH_RE.match(path) or ".." in path.split("/"):
                return err("invalid_params", "path not in helper allowlist")
            if not (isinstance(content, str) and len(content) <= MAX_CONTENT):
                return err("invalid_params", "invalid content")
            if not (isinstance(digest, str) and HEX64_RE.match(digest)):
                return err("invalid_params", "invalid content digest format")
            data = content.encode("utf-8")
            if hashlib.sha256(data).hexdigest() != digest:
                return err("invalid_params", "content digest does not match content")
            if ".." in path.split("/"):
                return err("invalid_params", "path traversal rejected")
            dirname, filename = path.split("/", 1)
            if dirname not in ("instances", "certs"):
                return err("invalid_params", "directory not allowlisted")
            if os.path.islink(self.root) or not os.path.isdir(self.root):
                return err("internal_error", "request failed")
            base = self._allowed_dirs[dirname]
            if os.path.islink(base) or not os.path.isdir(base):
                return err("invalid_params", "allowlisted directory is not a safe directory")
            target = os.path.join(base, filename)
            if os.path.lexists(target) and (os.path.islink(target) or not os.path.isfile(target)):
                return err("invalid_params", "target is not a regular file")
            if os.path.islink(target):
                return err("invalid_params", "symlink target rejected")
            real_base = os.path.realpath(base)
            real_target = os.path.realpath(target)
            if not (real_target == real_base or real_target.startswith(real_base + os.sep)):
                return err("invalid_params", "resolved path escapes allowlisted directory")
            with self.write_lock:
                tmp = os.path.join(base, ".tmp-%s-%s" % (os.getpid(), threading.get_ident()))
                fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
                try:
                    os.write(fd, data)
                    os.fsync(fd)
                finally:
                    os.close(fd)
                os.replace(tmp, target)
                try:
                    dfd = os.open(base, os.O_RDONLY)
                    try:
                        os.fsync(dfd)
                    finally:
                        os.close(dfd)
                except OSError:
                    pass
            return {"ok": True, "result": {"written": path, "bytes": len(data), "sha256": digest}}
        return err("unknown_op", "operation not allowed")


def wrap_ipc_frame(raw_bytes):
    """Client-side helper: bytes to send as one newline-delimited frame."""
    return raw_bytes


def rpc(sock_path, obj=None, raw=None, timeout=3.0, close_after_send=False):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(timeout)
    s.connect(sock_path)
    payload = raw if raw is not None else (json.dumps(obj, separators=(",", ":")) + "\n").encode("utf-8")
    s.sendall(payload)
    if close_after_send:
        s.close()
        return None
    buf = b""
    try:
        while b"\n" not in buf:
            chunk = s.recv(1024)
            if not chunk:
                break
            buf += chunk
    except socket.timeout:
        pass
    finally:
        s.close()
    if not buf.strip():
        return {"_no_response": True}
    try:
        return json.loads(buf.split(b"\n", 1)[0].decode("utf-8"))
    except Exception:
        return {"_raw": buf.decode("utf-8", errors="replace")}


def req(req_id, op, params):
    return {"id": req_id, "op": op, "params": params}


def main(out):
    # privilege context (WSL unprivileged)
    uid, euid, gid, egid = os.getuid(), os.geteuid(), os.getgid(), os.getegid()
    base = tempfile.mkdtemp(prefix="h2mp-wp4-")
    os.chmod(base, 0o700)
    root = os.path.join(base, "etc-h2mp")
    os.makedirs(root, mode=0o700)
    sock_path = os.path.join(base, "h.sock")
    res = {"privilege_context": {"uid": uid, "euid": euid, "gid": gid, "egid": egid,
                                  "note": "PoC executed unprivileged; root-only systemd/nftables/filesystem ownership changes were NOT executed"},
           "tests": {}}
    srv = HelperServer(root, sock_path)
    srv.start()
    try:
        st = os.stat(sock_path)
        dst = os.stat(base)
        res["tests"]["socket_permissions"] = {"socket_path_mode": oct(st.st_mode & 0o777), "socket_uid": st.st_uid,
            "parent_dir_mode": oct(dst.st_mode & 0o777), "parent_dir_uid": dst.st_uid,
            "socket_is_unix_socket": __import__("stat").S_ISSOCK(st.st_mode),
            "world_or_group_accessible": bool((st.st_mode & 0o077) != 0)}

        # --- peer credentials accepted / rejected by policy ---
        pong = rpc(sock_path, req("r1", "ping", {}))
        creds_after_ok = list(srv.accept_log)
        # wrong allowed uid: spin a second server configured to only allow root (uid 0)
        sock2 = os.path.join(base, "h-uid0.sock"); root2 = os.path.join(base, "root2"); os.makedirs(root2, mode=0o700)
        srv_uid0 = HelperServer(root2, sock2, allowed_uid=0); srv_uid0.start()
        uid0_deny = rpc(sock2, req("r2", "ping", {}))
        uid0_log = list(srv_uid0.accept_log); srv_uid0.stop()
        # wrong allowed gid
        sock3 = os.path.join(base, "h-gid.sock"); root3 = os.path.join(base, "root3"); os.makedirs(root3, mode=0o700)
        srv_gid = HelperServer(root3, sock3, allowed_uid=uid, allowed_gid=(gid + 12345) % 100000 + 1); srv_gid.start()
        gid_deny = rpc(sock3, req("r3", "ping", {}))
        gid_log = list(srv_gid.accept_log); srv_gid.stop()
        res["tests"]["peer_credentials"] = {"allowed_uid_current": pong, "accepted_peer_record": creds_after_ok,
            "configured_allowed_uid_0_response": uid0_deny, "configured_allowed_uid_0_peer_log": uid0_log,
            "configured_wrong_gid_response": gid_deny, "configured_wrong_gid_peer_log": gid_log,
            "so_peercred_struct": "pid,uid,gid (3 x int) via SO_PEERCRED"}

        # --- typed RPC positive cases ---
        status_resp = rpc(sock_path, req("r4", "status.get", {"instance": "node-1"}))
        reload_resp = rpc(sock_path, req("r5", "service.reload", {"instance": "node-1", "unit": "h2mp-instance@node-1.service"}))
        res["tests"]["typed_rpc_valid"] = {"ping": pong, "status_get": status_resp, "service_reload_dry_run": reload_resp}

        # --- strict validation / unknown ops / injection attempts ---
        validation = {}
        cases = {
            "unknown_op_exec": req("v1", "exec", {"argv": ["/bin/sh", "-c", "id"]}),
            "unknown_op_shell_run": req("v1", "shell.run", {"command": "id"}),
            "unknown_extra_top_level": {"id": "v1", "op": "ping", "params": {}, "command": "id"},
            "missing_params": {"id": "v1", "op": "ping"},
            "id_numeric": {"id": 42, "op": "ping", "params": {}},
            "id_bad_chars": {"id": "bad id!", "op": "ping", "params": {}},
            "params_list": {"id": "v1", "op": "ping", "params": []},
            "ping_extra_param": req("v1", "ping", {"timeout": 1}),
            "instance_traversal": req("v1", "status.get", {"instance": "../etc"}),
            "instance_injection": req("v1", "status.get", {"instance": "node-1; rm -rf /"}),
            "instance_bool": req("v1", "status.get", {"instance": True}),
            "instance_too_long": req("v1", "status.get", {"instance": "a" * 40}),
            "reload_unit_not_allowlisted": req("v1", "service.reload", {"instance": "node-1", "unit": "ssh.service"}),
            "reload_unit_injection": req("v1", "service.reload", {"instance": "node-1", "unit": "h2mp-instance@node-1.service; rm -rf /"}),
            "reload_unit_cross_instance": req("v1", "service.reload", {"instance": "node-1", "unit": "h2mp-instance@node-2.service"}),
            "reload_extra_argv": req("v1", "service.reload", {"instance": "node-1", "unit": "h2mp-instance@node-1.service", "argv": ["--now"]}),
            "config_write_extra_field": req("v1", "config.write", {"path": "instances/a.yaml", "content": "x", "sha256": hashlib.sha256(b"x").hexdigest(), "mode": "0777"}),
            "config_write_bad_digest_format": req("v1", "config.write", {"path": "instances/a.yaml", "content": "x", "sha256": "zz"}),
            "config_write_digest_mismatch": req("v1", "config.write", {"path": "instances/a.yaml", "content": "x", "sha256": hashlib.sha256(b"y").hexdigest()}),
            "config_write_path_traversal": req("v1", "config.write", {"path": "instances/../certs/a.crt", "content": "x", "sha256": hashlib.sha256(b"x").hexdigest()}),
            "config_write_absolute": req("v1", "config.write", {"path": "/etc/passwd", "content": "x", "sha256": hashlib.sha256(b"x").hexdigest()}),
            "config_write_wrong_ext": req("v1", "config.write", {"path": "instances/a.sh", "content": "x", "sha256": hashlib.sha256(b"x").hexdigest()}),
            "config_write_nul": req("v1", "config.write", {"path": "instances/a.yaml\\u0000.sh", "content": "x", "sha256": hashlib.sha256(b"x").hexdigest()}),
            "config_write_backslash": req("v1", "config.write", {"path": "instances\\a.yaml", "content": "x", "sha256": hashlib.sha256(b"x").hexdigest()}),
            "config_write_oversized_content": req("v1", "config.write", {"path": "instances/big.yaml", "content": "x" * (MAX_CONTENT + 1), "sha256": hashlib.sha256(b"x" * (MAX_CONTENT + 1)).hexdigest()}),
        }
        for name, obj in cases.items():
            validation[name] = rpc(sock_path, obj)
        res["tests"]["strict_validation"] = validation

        # --- malformed frames ---
        malformed = {}
        malformed["empty_line"] = rpc(sock_path, raw=b"\n")
        malformed["garbage"] = rpc(sock_path, raw=b"not json at all\n")
        malformed["invalid_utf8"] = rpc(sock_path, raw=b"\xff\xfe{\"id\":\"x\"}\n")
        malformed["duplicate_key"] = rpc(sock_path, raw=b'{"id":"m1","op":"ping","params":{},"id":"m2"}\n')
        malformed["top_level_array"] = rpc(sock_path, raw=b'[{"id":"m1","op":"ping","params":{}}]\n')
        malformed["deep_nesting"] = rpc(sock_path, raw=(b'{"id":"m1","op":"ping","params":{"a":{"b":{"c":{"d":{"e":1}}}}}}\n'))
        big = b'{"id":"m1","op":"ping","params":{"x":"' + b"a" * 5000 + b'"}}\n'
        malformed["oversized_frame_5000"] = rpc(sock_path, raw=big)
        # partial frame then disconnect: server must survive and keep serving
        rpc(sock_path, raw=b'{"id":"m2","op":"ping"', close_after_send=True)
        time.sleep(0.15)
        malformed["after_partial_disconnect_ping"] = rpc(sock_path, req("m3", "ping", {}))
        # many bytes without newline -> frame_too_large
        malformed["no_newline_oversized"] = rpc(sock_path, raw=b"x" * 5000, timeout=1.0)
        res["tests"]["malformed_frames"] = malformed

        # --- allowlisted file writes, symlink and escape attempts ---
        ok_content = "listen: 127.0.0.1:443\n# generated\n"
        ok_path = "instances/node-1.yaml"
        write_ok = rpc(sock_path, req("w1", "config.write", {"path": ok_path, "content": ok_content, "sha256": hashlib.sha256(ok_content.encode()).hexdigest()}))
        cert_content = "-----BEGIN CERTIFICATE-----\nTHROWAWAY\n-----END CERTIFICATE-----\n"
        cert_path = "certs/node-1.crt"
        cert_ok = rpc(sock_path, req("w2", "config.write", {"path": cert_path, "content": cert_content, "sha256": hashlib.sha256(cert_content.encode()).hexdigest()}))
        # overwrite existing regular file via atomic replace
        content2 = "listen: 127.0.0.1:8443\n# updated\n"
        overwrite_ok = rpc(sock_path, req("w3", "config.write", {"path": ok_path, "content": content2, "sha256": hashlib.sha256(content2.encode()).hexdigest()}))
        outside = os.path.join(base, "outside-secret.txt")
        with open(outside, "w", encoding="utf-8") as f: f.write("OUTSIDE-UNTOUCHED\n")
        # symlink file inside allowlisted dir -> outside file
        link_target = os.path.join(root, "instances", "link.yaml")
        os.symlink(outside, link_target)
        symlink_file_write = rpc(sock_path, req("w4", "config.write", {"path": "instances/link.yaml", "content": "pwn", "sha256": hashlib.sha256(b"pwn").hexdigest()}))
        symlink_file_content = open(outside, encoding="utf-8").read()
        # symlink directory: replace certs dir with symlink to outside dir
        certs_real = os.path.join(root, "certs-real")
        os.rename(os.path.join(root, "certs"), certs_real)
        outside_dir = os.path.join(base, "outside-dir"); os.makedirs(outside_dir, mode=0o700)
        os.symlink(outside_dir, os.path.join(root, "certs"))
        srv._allowed_dirs["certs"] = os.path.join(root, "certs")
        symlink_dir_write = rpc(sock_path, req("w5", "config.write", {"path": "certs/escaped.crt", "content": "pwn", "sha256": hashlib.sha256(b"pwn").hexdigest()}))
        escaped_exists = os.path.exists(os.path.join(outside_dir, "escaped.crt"))
        # restore certs dir for cleanliness
        os.unlink(os.path.join(root, "certs"))
        os.rename(certs_real, os.path.join(root, "certs"))
        srv._allowed_dirs["certs"] = os.path.join(root, "certs")
        # verify legit file contents
        disk_instances = open(os.path.join(root, "instances", "node-1.yaml"), encoding="utf-8").read()
        disk_cert = open(os.path.join(root, "certs", "node-1.crt"), encoding="utf-8").read()
        # ensure no temp files remain
        leftovers = sorted(os.listdir(os.path.join(root, "instances")))
        res["tests"]["file_allowlist_and_symlinks"] = {"write_ok": write_ok, "cert_write_ok": cert_ok, "overwrite_ok": overwrite_ok,
            "disk_content_matches_updated": disk_instances == content2, "disk_cert_matches": disk_cert == cert_content,
            "symlink_target_write": symlink_file_write, "outside_file_untouched": symlink_file_content == "OUTSIDE-UNTOUCHED\n",
            "symlink_dir_write": symlink_dir_write, "file_created_outside_after_symlink_dir": escaped_exists,
            "instances_dir_entries": leftovers}

        # --- no shell / argv-only plan; concurrency ---
        src = open(__file__, "r", encoding="utf-8").read()
        tree = ast.parse(src)
        imports = set()
        calls = []
        for node in ast.walk(tree):
            if isinstance(node, ast.Import):
                imports.update(a.name.split(".")[0] for a in node.names)
            elif isinstance(node, ast.ImportFrom) and node.module:
                imports.add(node.module.split(".")[0])
            elif isinstance(node, ast.Call) and isinstance(node.func, ast.Attribute):
                if node.func.attr in ("system", "popen", "spawn", "execv", "execve"):
                    calls.append(node.func.attr)
        shell_symbols = sorted((imports & {"subprocess", "popen2", "commands", "pty", "shlex"}) | set(calls))
        conc = []
        def ping_worker(i):
            conc.append(rpc(sock_path, req("c%d" % i, "ping", {})))
        ts = [threading.Thread(target=ping_worker, args=(i,)) for i in range(8)]
        [t.start() for t in ts]; [t.join() for t in ts]
        res["tests"]["no_shell_and_concurrency"] = {"shell_related_imports_or_calls_in_poc_source": shell_symbols,
            "exec_ops_rejected": validation["unknown_op_exec"], "shell_run_rejected": validation["unknown_op_shell_run"],
            "reload_argv_plan": reload_resp, "actual_systemctl_invoked": False,
            "concurrent_pings_total": len(conc), "concurrent_pings_ok": sum(1 for x in conc if x.get("ok") is True)}

        # --- safe errors and leak scan ---
        err_text = json.dumps({k: v for k, v in validation.items()} | {"malformed": malformed} | {"symlink": symlink_file_write, "symlink_dir": symlink_dir_write})
        leaks = [needle for needle in ("Traceback", base, "/tmp/", "/etc/passwd\n", "File \"") if needle in err_text]
        codes = set()
        def collect_codes(x):
            if isinstance(x, dict):
                if isinstance(x.get("error"), dict) and "code" in x["error"]:
                    codes.add(x["error"]["code"])
                for v in x.values(): collect_codes(v)
            elif isinstance(x, list):
                for v in x: collect_codes(v)
        collect_codes(json.loads(err_text))
        res["tests"]["safe_errors"] = {"error_codes_observed": sorted(codes), "error_codes_defined": sorted(ERROR_CODES),
            "unknown_error_code_observed": sorted(codes - set(ERROR_CODES)),
            "leak_markers_found": leaks, "note": "error responses contain closed-set codes and generic messages; no stack traces or filesystem paths"}

        # --- privileged integration explicitly not executed ---
        res["limitations"] = [
            "Helper ran as uid %d without root; it could not perform real privileged systemd reload or nftables changes." % uid,
            "SO_PEERCRED enforcement was validated by rejecting a mismatched configured uid/gid; no second OS user was available to test a real cross-user connection.",
            "Socket path/mode 0600 and parent dir 0700 were verified on the filesystem, but installation into a root-owned directory with fixed UID/GID ownership is a production packaging step and remains unvalidated.",
            "The service.reload op returns a typed allowlisted argv plan only; actual exec of a fixed absolute binary as root and its failure handling require privileged integration tests.",
        ]
    finally:
        srv.stop()
        res["socket_removed_after_stop"] = not os.path.exists(sock_path)
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with open(out, "w", encoding="utf-8") as f:
        json.dump(res, f, indent=2, default=str)
    print(json.dumps(res, indent=2, default=str)[:8000])


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "wp4_helper_results.json")
