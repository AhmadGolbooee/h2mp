#!/usr/bin/env python3
"""Verify backup failure/cleanup when the backup directory is out of space."""
import json
import os
import sys
import urllib.error
import urllib.request

BASE = sys.argv[1]
BACKUP_DIR = sys.argv[2]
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
            status, headers, raw = resp.status, resp.headers, resp.read()
        except urllib.error.HTTPError as e:
            status, headers, raw = e.code, e.headers, e.read()
        cookies = {}
        for header in headers.get_all("Set-Cookie") or []:
            first = header.split(";", 1)[0]
            if "=" in first:
                name, value = first.split("=", 1)
                cookies[name] = value
        if "h2mp_session" in cookies:
            self.session = cookies["h2mp_session"]
        if "h2mp_csrf" in cookies:
            self.csrf = cookies["h2mp_csrf"]
        try:
            payload = json.loads(raw) if raw else None
        except Exception:
            payload = raw.decode(errors="replace")
        return status, payload

c = Client()
status, body = c.req("POST", "/api/v1/auth/login", {"tenant_slug": "default", "username": "owner", "password": OWNER_PASSWORD}, auth=False)
if status != 200:
    raise RuntimeError(f"login failed: {status} {body}")
status, body = c.req("POST", "/api/v1/backups", {"scope": "control_plane", "recovery_key": RECOVERY_KEY})
if status < 400:
    raise RuntimeError(f"backup unexpectedly succeeded on tiny filesystem: {status} {body}")
entries = sorted(os.listdir(BACKUP_DIR)) if os.path.isdir(BACKUP_DIR) else []
partial = [e for e in entries if e.startswith(".snapshot-") or e.endswith(".h2mpbak")]
if partial:
    raise RuntimeError(f"backup failure left partial files: {partial}")
print(f"PASS: backup on tiny backup filesystem failed cleanly (HTTP {status}) with no partial files or archives")
status, listed = c.req("GET", "/api/v1/backups?limit=20")
if status == 200:
    items = listed.get("items") if isinstance(listed, dict) else listed
    failed = [b for b in (items or []) if b.get("status") == "failed"]
    if failed:
        print(f"PASS: failed backup recorded honestly status=failed count={len(failed)}")
print("RESULT: PASS")
