#!/usr/bin/env python3
"""Drive the real Control Plane API during the M13 disk-full test."""
import json
import os
import sys
import urllib.error
import urllib.request

BASE = sys.argv[1]
WORK = sys.argv[2]
FILLER = sys.argv[3]
OWNER_PASSWORD = "M13-DiskFull-Owner-2026!"
RECOVERY_KEY = "M13-DiskFull-Recovery-Key-2026!"

class Client:
    def __init__(self):
        self.session = ""
        self.csrf = ""

    def req(self, method, path, body=None, auth=True):
        data = json.dumps(body).encode() if body is not None else None
        headers = {"Accept": "application/json", "Origin": BASE}
        if data is not None:
            headers["Content-Type"] = "application/json"
        if auth and self.session:
            headers["Cookie"] = "h2mp_session=%s; h2mp_csrf=%s" % (self.session, self.csrf)
        if auth and method not in ("GET", "HEAD"):
            headers["X-CSRF-Token"] = self.csrf
        r = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
        try:
            resp = urllib.request.urlopen(r, timeout=30)
            status = resp.status
            resp_headers = resp.headers
            raw = resp.read()
        except urllib.error.HTTPError as e:
            status = e.code
            resp_headers = e.headers
            raw = e.read()
        cookies = {}
        for header in resp_headers.get_all("Set-Cookie") or []:
            first = header.split(";", 1)[0]
            if "=" in first:
                name, value = first.split("=", 1)
                cookies[name] = value
        if "h2mp_session" in cookies:
            self.session = cookies["h2mp_session"]
        if "h2mp_csrf" in cookies:
            self.csrf = cookies["h2mp_csrf"]
        if path in ("/api/v1/auth/login", "/api/v1/auth/password/change") and status == 200 and (not self.session or not self.csrf):
            raise RuntimeError("auth response did not set session/CSRF cookies")
        payload = json.loads(raw) if raw else None
        return status, payload

def fill_disk(path):
    chunk = b"x" * 65536
    written = 0
    with open(path, "wb") as fh:
        while True:
            try:
                fh.write(chunk)
                fh.flush()
                written += len(chunk)
            except OSError:
                break
    return written

def free_disk(path):
    try:
        os.remove(path)
        return True
    except FileNotFoundError:
        return False

def main():
    boot = open(os.path.join(WORK, "bootstrap.out"), encoding="utf-8").read()
    one_time = next(line.split(":", 1)[1].strip() for line in boot.splitlines() if line.startswith("one_time_password:"))
    os.remove(os.path.join(WORK, "bootstrap.out"))
    c = Client()
    status, body = c.req("POST", "/api/v1/auth/login", {"tenant_slug": "default", "username": "owner", "password": one_time}, auth=False)
    if status != 200:
        raise RuntimeError(f"login failed: {status} {body}")
    if body.get("must_change_password"):
        status, body = c.req("POST", "/api/v1/auth/password/change", {"current_password": one_time, "new_password": OWNER_PASSWORD})
        if status != 200:
            raise RuntimeError(f"password change failed: {status} {body}")
    del one_time
    status, body = c.req("POST", "/api/v1/users", {"username": "baseline", "display_name": "Baseline"})
    if status != 201:
        raise RuntimeError(f"baseline user create failed: {status} {body}")
    print("PASS: baseline API mutation before disk fill")

    written = fill_disk(FILLER)
    print(f"INFO: filler wrote {written} bytes before ENOSPC")

    status, body = c.req("POST", "/api/v1/users", {"username": "diskfullfail", "display_name": "Disk Full"})
    if status < 400:
        raise RuntimeError(f"mutation unexpectedly succeeded while disk full: {status} {body}")
    print(f"PASS: state-changing write failed cleanly during disk-full (HTTP {status})")

    with urllib.request.urlopen(BASE + "/healthz", timeout=10) as resp:
        if resp.status != 200:
            raise RuntimeError(f"healthz status {resp.status}")
    print("PASS: server process remained alive during disk-full (healthz=200)")

    status, body = c.req("POST", "/api/v1/backups", {"scope": "control_plane", "recovery_key": RECOVERY_KEY})
    if status < 400:
        raise RuntimeError(f"backup unexpectedly succeeded during disk-full: {status} {body}")
    backup_dir = os.path.join(WORK, "backups")
    entries = sorted(os.listdir(backup_dir)) if os.path.isdir(backup_dir) else []
    partial = [e for e in entries if e.startswith(".snapshot-") or e.endswith(".h2mpbak")]
    if partial:
        raise RuntimeError(f"disk-full failure left partial backup files: {partial}")
    print(f"PASS: backup creation failed cleanly during disk-full without partial files (HTTP {status})")

    free_disk(FILLER)
    status, body = c.req("POST", "/api/v1/users", {"username": "afterfree", "display_name": "After Free"})
    if status != 201:
        import time
        time.sleep(1)
        status, body = c.req("POST", "/api/v1/users", {"username": "afterfree", "display_name": "After Free"})
    if status != 201:
        raise RuntimeError(f"mutation failed after freeing disk: {status} {body}")
    print("PASS: state-changing write succeeded after freeing disk space")

    status, body = c.req("POST", "/api/v1/backups", {"scope": "control_plane", "recovery_key": RECOVERY_KEY})
    if status != 201 or not isinstance(body, dict) or not body.get("id"):
        raise RuntimeError(f"backup failed after freeing disk: {status} {body}")
    backup_id = body["id"]
    status, verify = c.req("POST", f"/api/v1/backups/{backup_id}/verify", {"recovery_key": RECOVERY_KEY})
    if status != 200 or not verify.get("verified") or not verify.get("integrity_ok"):
        raise RuntimeError(f"backup verify after freeing disk failed: {status} {verify}")
    print("PASS: backup create/verify succeeded after freeing disk space")
    print("RESULT: PASS")

if __name__ == "__main__":
    main()
