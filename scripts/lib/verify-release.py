#!/usr/bin/env python3
"""Verify a signed H2MP standalone release bundle before executing anything.

Uses only Python 3 stdlib + the system `openssl` CLI (OpenSSL 3 Ed25519
verification) and a pinned Ed25519 public key supplied by the caller. Never
prints secret material. This is independent of the downloaded bundle binary;
the Go installer repeats full verification before host mutation.
"""
import argparse
import base64
import hashlib
import json
import os
import re
import stat
import subprocess
import sys
import tempfile

CORE_VERSION = "v2.14.1"
CORE_COMMIT = "9e099131c474a699d2c310bab676d0d717c497f0"
CORE_SHA256 = "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2"
CORE_SIZE = 25313440
EXPECTED_ARTIFACTS = {
    "bin/h2mp", "bin/h2mp-server", "bin/h2mp-agent", "bin/h2mp-helper", "bin/h2mp-authd",
    "core/hysteria-linux-amd64",
    "units/h2mp-helper.service", "units/h2mp-server.service", "units/h2mp-agent.service",
    "units/h2mp-authd.service", "units/h2mp-instance@.service",
    "docs/BUILD-INFO.txt", "docs/DEPENDENCY-INVENTORY.md", "docs/RELEASE-NOTES.md", "sbom.json",
}
ALLOWED_EXTRA = {"manifest.json", "manifest.sig", "public.key", "SHA256SUMS"}
ALLOWED_MODES = {"0755", "0644"}


def fail(msg):
    print("VERIFY_FAILED: " + msg, file=sys.stderr)
    sys.exit(1)


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as fh:
        for chunk in iter(lambda: fh.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def safe_relpath(p):
    if not isinstance(p, str) or not p or "\\" in p or "\x00" in p:
        return False
    if p.startswith("/") or p.endswith("/") or "//" in p:
        return False
    parts = p.split("/")
    if any(part in ("", ".", "..") for part in parts):
        return False
    return True


def verify_signature(bundle, pub_hex, manifest_path, sig_path):
    try:
        raw = bytes.fromhex(pub_hex)
    except ValueError:
        fail("pinned public key is not valid hex")
    if len(raw) != 32:
        fail("pinned public key must be 32 bytes")
    try:
        sig_hex = open(sig_path, "r", encoding="ascii").read().strip()
        sig = bytes.fromhex(sig_hex)
    except Exception:
        fail("manifest.sig is not valid hex")
    if len(sig) != 64:
        fail("manifest.sig must be a 64-byte Ed25519 signature")
    # SubjectPublicKeyInfo DER prefix for Ed25519 (RFC 8410)
    spki = bytes.fromhex("302a300506032b6570032100") + raw
    pem = "-----BEGIN PUBLIC KEY-----\n" + base64.b64encode(spki).decode("ascii") + "\n-----END PUBLIC KEY-----\n"
    with tempfile.TemporaryDirectory(prefix="h2mp-verify-") as td:
        pub_pem = os.path.join(td, "release.pem")
        sig_bin = os.path.join(td, "manifest.sig.bin")
        with open(pub_pem, "w", encoding="ascii") as fh:
            fh.write(pem)
        with open(sig_bin, "wb") as fh:
            fh.write(sig)
        try:
            proc = subprocess.run(
                ["openssl", "pkeyutl", "-verify", "-pubin", "-inkey", pub_pem,
                 "-rawin", "-in", manifest_path, "-sigfile", sig_bin],
                capture_output=True, text=True,
            )
        except FileNotFoundError:
            fail("openssl CLI is required for Ed25519 manifest verification")
        if proc.returncode != 0:
            fail("manifest Ed25519 signature verification failed")


def parse_timestamp(value):
    if not isinstance(value, str) or not value.endswith("Z"):
        return False
    try:
        import datetime
        datetime.datetime.fromisoformat(value[:-1] + "+00:00")
        return True
    except Exception:
        return False


def verify_sum_file(bundle, manifest_paths):
    sums_path = os.path.join(bundle, "SHA256SUMS")
    if not os.path.isfile(sums_path) or os.path.islink(sums_path):
        fail("SHA256SUMS missing or not a regular file")
    seen = set()
    with open(sums_path, "r", encoding="utf-8") as fh:
        for raw in fh:
            line = raw.rstrip("\n")
            if not line:
                continue
            m = re.match(r"^([0-9a-f]{64})  (.+)$", line)
            if not m:
                fail("SHA256SUMS contains a malformed line")
            digest, rel = m.group(1), m.group(2)
            if not safe_relpath(rel) or rel in seen:
                fail("SHA256SUMS contains an invalid/duplicate path")
            if rel not in manifest_paths and rel not in ALLOWED_EXTRA:
                fail("SHA256SUMS references an undeclared path: " + rel)
            full = os.path.join(bundle, rel)
            if not os.path.isfile(full) or os.path.islink(full):
                fail("SHA256SUMS file missing: " + rel)
            if sha256_file(full) != digest:
                fail("SHA256SUMS digest mismatch: " + rel)
            seen.add(rel)
    required = set(manifest_paths) | {"manifest.json"}
    if not required.issubset(seen):
        fail("SHA256SUMS does not cover all required artifacts")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--bundle", required=True)
    ap.add_argument("--public-key-hex", required=True)
    ap.add_argument("--expected-version", default="1.0.0-m11")
    args = ap.parse_args()
    bundle = os.path.abspath(args.bundle)
    pub_hex = args.public_key_hex.strip().lower()
    if not re.fullmatch(r"[0-9a-f]{64}", pub_hex):
        fail("pinned public key must be 64 lowercase hex chars")
    if not os.path.isdir(bundle) or os.path.islink(bundle):
        fail("bundle directory is missing or not a directory")
    manifest_path = os.path.join(bundle, "manifest.json")
    sig_path = os.path.join(bundle, "manifest.sig")
    if not os.path.isfile(manifest_path) or os.path.islink(manifest_path):
        fail("manifest.json missing or not a regular file")
    if not os.path.isfile(sig_path) or os.path.islink(sig_path):
        fail("manifest.sig missing or not a regular file")

    # 1. Ed25519 signature over exact manifest bytes using pinned key.
    verify_signature(bundle, pub_hex, manifest_path, sig_path)

    # 2. Manifest structure/fields/version/platform/Core pin.
    try:
        manifest_bytes = open(manifest_path, "rb").read()
        manifest = json.loads(manifest_bytes.decode("utf-8"))
    except Exception:
        fail("manifest.json is not valid UTF-8 JSON")
    if not isinstance(manifest, dict):
        fail("manifest.json must be an object")
    expected_top = {
        "format_version": 1,
        "version": args.expected_version,
        "channel": "standalone",
        "os": "linux",
        "arch": "amd64",
        "min_version": "1.0.0-m10",
        "core_version": CORE_VERSION,
        "core_commit": CORE_COMMIT,
        "core_sha256": CORE_SHA256,
        "core_size": CORE_SIZE,
    }
    for key, expected in expected_top.items():
        if manifest.get(key) != expected:
            fail("manifest %s mismatch (got %r, expected %r)" % (key, manifest.get(key), expected))
    if not isinstance(manifest.get("commit"), str) or not re.fullmatch(r"[0-9a-f]{40}", manifest["commit"]):
        fail("manifest commit is not a 40-char git SHA")
    for tf in ("build_date", "created_at"):
        if not parse_timestamp(manifest.get(tf)):
            fail("manifest %s is not RFC3339 UTC" % tf)

    # 3. Bundle public.key must match the pinned trusted key.
    pub_file = os.path.join(bundle, "public.key")
    if not os.path.isfile(pub_file) or os.path.islink(pub_file):
        fail("bundle public.key missing or not a regular file")
    bundle_pub = open(pub_file, "r", encoding="ascii").read().strip().lower()
    if bundle_pub != pub_hex:
        fail("bundle public.key does not match pinned trusted key")

    # 4. Artifact inventory/hashes/sizes/modes and no extra files.
    artifacts = manifest.get("artifacts")
    if not isinstance(artifacts, list) or not artifacts:
        fail("manifest artifacts missing")
    paths = {}
    for item in artifacts:
        if not isinstance(item, dict):
            fail("manifest artifact entry invalid")
        rel = item.get("path")
        if not safe_relpath(rel) or rel in paths:
            fail("manifest artifact path invalid or duplicate")
        if rel in ALLOWED_EXTRA:
            fail("manifest must not declare metadata file as artifact: " + rel)
        if not isinstance(item.get("sha256"), str) or not re.fullmatch(r"[0-9a-f]{64}", item["sha256"]):
            fail("artifact sha256 invalid: " + rel)
        if not isinstance(item.get("size"), int) or item["size"] < 0:
            fail("artifact size invalid: " + rel)
        mode = item.get("mode")
        if not isinstance(mode, str) or not re.fullmatch(r"0[0-7]{3}", mode) or mode not in ALLOWED_MODES:
            fail("artifact mode invalid: " + rel)
        paths[rel] = item
    if set(paths.keys()) != EXPECTED_ARTIFACTS:
        missing = sorted(EXPECTED_ARTIFACTS - set(paths.keys()))
        extra = sorted(set(paths.keys()) - EXPECTED_ARTIFACTS)
        fail("manifest artifact set mismatch (missing=%s extra=%s)" % (missing, extra))

    all_files = set()
    for root, dirs, files in os.walk(bundle):
        for name in dirs:
            full = os.path.join(root, name)
            if os.path.islink(full):
                fail("symlink directory inside bundle")
        for name in files:
            full = os.path.join(root, name)
            rel = os.path.relpath(full, bundle).replace(os.sep, "/")
            if os.path.islink(full) or not os.path.isfile(full):
                fail("non-regular file or symlink inside bundle: " + rel)
            all_files.add(rel)
    expected_files = set(paths.keys()) | ALLOWED_EXTRA
    if all_files != expected_files:
        fail("bundle file set mismatch (extra=%s missing=%s)" % (sorted(all_files - expected_files), sorted(expected_files - all_files)))

    for rel, item in paths.items():
        full = os.path.join(bundle, rel.replace("/", os.sep))
        if not os.path.isfile(full):
            fail("artifact missing: " + rel)
        actual_size = os.path.getsize(full)
        if actual_size != item["size"]:
            fail("artifact size mismatch: " + rel)
        if sha256_file(full) != item["sha256"]:
            fail("artifact sha256 mismatch: " + rel)
        actual_mode = format(stat.S_IMODE(os.stat(full).st_mode), "04o")
        if actual_mode != item["mode"]:
            fail("artifact mode mismatch: %s (got %s want %s)" % (rel, actual_mode, item["mode"]))
        if rel.startswith("bin/") or rel.startswith("core/"):
            if item["mode"] != "0755":
                fail("executable artifact mode must be 0755: " + rel)
        else:
            if item["mode"] != "0644":
                fail("non-executable artifact mode must be 0644: " + rel)

    # 5. Pinned Core identity.
    core = paths["core/hysteria-linux-amd64"]
    if core["sha256"] != CORE_SHA256 or core["size"] != CORE_SIZE:
        fail("Core artifact does not match pinned v2.14.1 identity")

    # 6. SHA256SUMS cross-check.
    verify_sum_file(bundle, set(paths.keys()))

    # 7. BUILD-INFO and SBOM consistency with manifest.
    try:
        build_info = open(os.path.join(bundle, "docs", "BUILD-INFO.txt"), "r", encoding="utf-8").read().splitlines()
        kv = dict(line.split("=", 1) for line in build_info if "=" in line and not line.startswith("["))
        if kv.get("version") != manifest["version"] or kv.get("commit") != manifest["commit"]:
            fail("BUILD-INFO version/commit mismatch")
        if kv.get("core_sha256") != CORE_SHA256 or kv.get("core_size") != str(CORE_SIZE):
            fail("BUILD-INFO Core identity mismatch")
        if kv.get("dirty") != "false":
            fail("BUILD-INFO reports a dirty build")
    except SystemExit:
        raise
    except Exception:
        fail("BUILD-INFO could not be validated")
    try:
        sbom = json.load(open(os.path.join(bundle, "sbom.json"), "r", encoding="utf-8"))
        core_sbom = sbom.get("core") or {}
        if sbom.get("version") != manifest["version"] or sbom.get("commit") != manifest["commit"]:
            fail("SBOM version/commit mismatch")
        if core_sbom.get("sha256") != CORE_SHA256 or core_sbom.get("size") != CORE_SIZE:
            fail("SBOM Core identity mismatch")
    except SystemExit:
        raise
    except Exception:
        fail("sbom.json could not be validated")

    fingerprint = hashlib.sha256(bytes.fromhex(pub_hex)).hexdigest()
    manifest_sha = sha256_file(manifest_path)
    print("VERIFIED version=%s commit=%s manifest_sha256=%s public_key_fingerprint_sha256=%s" % (
        manifest["version"], manifest["commit"], manifest_sha, fingerprint))


if __name__ == "__main__":
    main()
