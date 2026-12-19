#!/usr/bin/env python3
"""WP8 encrypted backup / recovery key / staged restore validation PoC (isolated)."""
import base64
import hashlib
import hmac
import io
import json
import os
import secrets
import shutil
import sqlite3
import sys
import tarfile
import tempfile
import time

from cryptography.exceptions import InvalidTag
from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
from cryptography.hazmat.primitives.kdf.argon2 import Argon2id

KDF_ITER = 2
KDF_LANES = 1
KDF_MEM_KIB = 65536  # 64 MiB
ARCHIVE_MAGIC = b"H2MPBK1\0"


def b64e(b):
    return base64.b64encode(b).decode()


def b64d(s):
    return base64.b64decode(s.encode())


def canonical(obj):
    return json.dumps(obj, sort_keys=True, separators=(",", ":")).encode()


def new_recovery_key():
    raw = secrets.token_bytes(32)
    return "H2MP-RK-" + base64.b32encode(raw).decode().rstrip("=")


def parse_recovery_key(s):
    if not s.startswith("H2MP-RK-"):
        raise ValueError("bad recovery key prefix")
    pad = "=" * ((8 - len(s[8:]) % 8) % 8)
    raw = base64.b32decode(s[8:] + pad)
    if len(raw) != 32:
        raise ValueError("bad recovery key length")
    return raw


def derive_keys(recovery_key_str, salt, params):
    raw = parse_recovery_key(recovery_key_str)
    k = Argon2id(salt=salt, length=64, iterations=params["iterations"], lanes=params["lanes"], memory_cost=params["memory_kib"])
    out = k.derive(raw)
    return out[:32], out[32:]


def manifest_core(m):
    return {k: v for k, v in m.items() if k != "manifest_hmac"}


def sign_manifest(m, mac_key):
    m2 = dict(m)
    m2.pop("manifest_hmac", None)
    m2["manifest_hmac"] = hmac.new(mac_key, canonical(m2), hashlib.sha256).hexdigest()
    return m2


def verify_manifest(m, recovery_key_str):
    params = m["kdf"]
    enc_key, mac_key = derive_keys(recovery_key_str, b64d(params["salt"]), params)
    core = manifest_core(m)
    expected = hmac.new(mac_key, canonical(core), hashlib.sha256).hexdigest()
    if not hmac.compare_digest(expected, m.get("manifest_hmac", "")):
        raise ValueError("manifest authentication failed (wrong recovery key or tampered manifest)")
    return enc_key, mac_key


def encrypt_archive(files, manifest_meta, recovery_key_str, recovery_kdf_params=None):
    """files: dict relpath -> bytes. Returns archive bytes and manifest dict."""
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w") as tf:
        for path, data in files.items():
            info = tarfile.TarInfo(path)
            info.size = len(data); info.mode = 0o600; info.mtime = 1700000000
            tf.addfile(info, io.BytesIO(data))
    tar_bytes = buf.getvalue()
    dek = secrets.token_bytes(32)
    salt = secrets.token_bytes(16)
    params = {"alg": "Argon2id", "salt": b64e(salt), "iterations": KDF_ITER, "lanes": KDF_LANES, "memory_kib": KDF_MEM_KIB, "key_len": 64}
    if recovery_kdf_params:
        # used when rewrapping existing DEK under a new recovery key with explicit salt
        params.update(recovery_kdf_params)
    enc_key, mac_key = derive_keys(recovery_key_str, b64d(params["salt"]), params)
    manifest = {
        "format_version": 1,
        "backup_id": manifest_meta["backup_id"],
        "created_at": manifest_meta["created_at"],
        "scope": manifest_meta["scope"],
        "schema_version": manifest_meta["schema_version"],
        "app_version": manifest_meta["app_version"],
        "files": [{"path": p, "sha256": hashlib.sha256(d).hexdigest(), "size": len(d)} for p, d in files.items()],
        "kdf": params,
        "encryption": {"alg": "AES-256-GCM", "nonce": b64e(secrets.token_bytes(12)), "aad": "manifest_core"},
        "wrapped_dek": {"nonce": b64e(secrets.token_bytes(12)), "ciphertext": b64e(AESGCM(enc_key).encrypt(secrets.token_bytes(12), dek, b"dek|" + manifest_meta["backup_id"].encode()))},
    }
    # repair wrapped_dek nonce/ciphertext consistent pair
    wrap_nonce = secrets.token_bytes(12)
    manifest["wrapped_dek"] = {"nonce": b64e(wrap_nonce), "ciphertext": b64e(AESGCM(enc_key).encrypt(wrap_nonce, dek, b"dek|" + manifest_meta["backup_id"].encode()))}
    aad = canonical({"backup_id": manifest["backup_id"], "created_at": manifest["created_at"], "scope": manifest["scope"],
                     "schema_version": manifest["schema_version"], "app_version": manifest["app_version"], "files": manifest["files"]})
    nonce = secrets.token_bytes(12)
    manifest["encryption"] = {"alg": "AES-256-GCM", "nonce": b64e(nonce), "aad": "manifest_core"}
    ct = AESGCM(dek).encrypt(nonce, tar_bytes, hashlib.sha256(aad).digest())
    archive = ARCHIVE_MAGIC + nonce + ct
    manifest["archive_sha256"] = hashlib.sha256(archive).hexdigest()
    manifest = sign_manifest(manifest, mac_key)
    return archive, manifest, dek


def decrypt_archive(archive, manifest, recovery_key_str):
    enc_key, _ = verify_manifest(manifest, recovery_key_str)
    if hashlib.sha256(archive).hexdigest() != manifest["archive_sha256"]:
        raise ValueError("archive hash does not match authenticated manifest")
    if not archive.startswith(ARCHIVE_MAGIC):
        raise ValueError("bad archive magic")
    nonce = archive[len(ARCHIVE_MAGIC):len(ARCHIVE_MAGIC) + 12]
    ct = archive[len(ARCHIVE_MAGIC) + 12:]
    wrap_nonce = b64d(manifest["wrapped_dek"]["nonce"])
    dek = AESGCM(enc_key).decrypt(wrap_nonce, b64d(manifest["wrapped_dek"]["ciphertext"]), b"dek|" + manifest["backup_id"].encode())
    aad = canonical({"backup_id": manifest["backup_id"], "created_at": manifest["created_at"], "scope": manifest["scope"],
                     "schema_version": manifest["schema_version"], "app_version": manifest["app_version"], "files": manifest["files"]})
    return AESGCM(dek).decrypt(nonce, ct, hashlib.sha256(aad).digest())


def safe_extract_and_verify(tar_bytes, manifest, selection=None):
    """Extract only regular files with safe relative paths, verify hashes against manifest."""
    wanted = {f["path"]: f for f in manifest["files"]}
    if selection is not None:
        wanted = {p: wanted[p] for p in selection}
    out = {}
    with tarfile.open(fileobj=io.BytesIO(tar_bytes), mode="r:") as tf:
        for member in tf.getmembers():
            name = member.name
            if name.startswith("/") or "\\" in name or any(part == ".." for part in name.split("/")):
                raise ValueError("unsafe archive path rejected: %r" % name)
            if not member.isfile():
                raise ValueError("non-regular archive member rejected: %r" % name)
            if name not in wanted:
                continue
            data = tf.extractfile(member).read()
            meta = wanted[name]
            if len(data) != meta["size"] or hashlib.sha256(data).hexdigest() != meta["sha256"]:
                raise ValueError("file hash mismatch: " + name)
            out[name] = data
    missing = sorted(set(wanted) - set(out))
    if missing:
        raise ValueError("archive missing selected files: %r" % missing)
    return out


def restore_to_target(archive, manifest, recovery_key, target_dir, selection=None, health_check=None):
    """Verify -> stage -> pre-restore snapshot -> apply -> health -> rollback on failure."""
    tar_bytes = decrypt_archive(archive, manifest, recovery_key)
    files = safe_extract_and_verify(tar_bytes, manifest, selection)
    parent = os.path.dirname(os.path.abspath(target_dir))
    os.makedirs(parent, exist_ok=True)
    stage = tempfile.mkdtemp(prefix="h2mp-restore-stage-", dir=parent)
    pre = None
    try:
        for rel, data in files.items():
            dst = os.path.join(stage, rel)
            os.makedirs(os.path.dirname(dst), exist_ok=True)
            with open(dst, "wb") as f:
                f.write(data)
        if os.path.isdir(target_dir):
            pre = tempfile.mkdtemp(prefix="h2mp-prerestore-", dir=parent)
            for rel in files:
                src = os.path.join(target_dir, rel)
                if os.path.exists(src):
                    dst = os.path.join(pre, rel); os.makedirs(os.path.dirname(dst), exist_ok=True); shutil.copy2(src, dst)
        os.makedirs(target_dir, exist_ok=True)
        for rel in files:
            dst = os.path.join(target_dir, rel)
            os.makedirs(os.path.dirname(dst), exist_ok=True)
            shutil.copy2(os.path.join(stage, rel), dst)
        ok = True if health_check is None else bool(health_check(target_dir))
        if not ok:
            raise RuntimeError("post-restore health check failed")
        return {"restored_files": sorted(files.keys()), "pre_restore_dir": pre}
    except Exception:
        if pre:
            for rel in files:
                src = os.path.join(pre, rel)
                dst = os.path.join(target_dir, rel)
                if os.path.exists(src):
                    os.makedirs(os.path.dirname(dst), exist_ok=True); shutil.copy2(src, dst)
                elif os.path.exists(dst):
                    os.remove(dst)
        raise
    finally:
        shutil.rmtree(stage, ignore_errors=True)


# ---- envelope encryption (master key outside DB) ----
def wrap_dek(master_key, dek, aad):
    n = secrets.token_bytes(12)
    return {"nonce": b64e(n), "wrapped": b64e(AESGCM(master_key).encrypt(n, dek, aad.encode()))}


def envelope_encrypt(master_key, plaintext, aad):
    dek = secrets.token_bytes(32)
    n = secrets.token_bytes(12)
    ct = AESGCM(dek).encrypt(n, plaintext, aad.encode())
    return {"dek": wrap_dek(master_key, dek, "dek|" + aad), "nonce": b64e(n), "ciphertext": b64e(ct)}


def envelope_decrypt(master_key, env, aad):
    d = env["dek"]
    dek = AESGCM(master_key).decrypt(b64d(d["nonce"]), b64d(d["wrapped"]), ("dek|" + aad).encode())
    return AESGCM(dek).decrypt(b64d(env["nonce"]), b64d(env["ciphertext"]), aad.encode())


def main(out):
    d = tempfile.mkdtemp(prefix="h2mp-wp8-")
    res = {"temp_dir": d, "tests": {}, "openssl_note": "PoC uses cryptography 50.0.2 AESGCM/Argon2id; not a production implementation"}
    canary = b"CANARY-SECRET-h2mp-wp8-7f3a9c"
    try:
        # master key custody separate from backups
        master_dir = os.path.join(d, "master-custody"); os.makedirs(master_dir)
        master_key = secrets.token_bytes(32)
        master_path = os.path.join(master_dir, "master.key")
        with open(master_path, "wb") as f: f.write(master_key)
        os.chmod(master_path, 0o600)
        res["tests"]["master_key_custody"] = {"path": "master-custody/master.key", "size": os.path.getsize(master_path),
            "mode_octal_windows_note": oct(os.stat(master_path).st_mode & 0o777),
            "note": "Windows chmod does not enforce POSIX 0600; Linux installer/helper must create 0600 and directory 0700"}

        # build a small DB + config payload
        src = os.path.join(d, "source")
        os.makedirs(os.path.join(src, "config")); os.makedirs(os.path.join(src, "secrets")); os.makedirs(os.path.join(src, "db"))
        dbp = os.path.join(src, "db", "h2mp.sqlite")
        db = sqlite3.connect(dbp)
        db.execute("CREATE TABLE tenants(id TEXT PRIMARY KEY, name TEXT)")
        db.execute("CREATE TABLE secrets(id TEXT PRIMARY KEY, field TEXT, env_json TEXT)")
        db.execute("INSERT INTO tenants VALUES('t1','default')")
        env = envelope_encrypt(master_key, canary, "secrets|row-1|api_token")
        db.execute("INSERT INTO secrets VALUES('row-1','api_token',?)", (json.dumps(env),))
        db.commit(); db.close()
        open(os.path.join(src, "config", "node1.yaml"), "wb").write(b"listen: 127.0.0.1:443\n# config generation 7\n")
        open(os.path.join(src, "secrets", "tls.key"), "wb").write(b"-----BEGIN THROWAWAY KEY-----\n" + canary + b"\n-----END THROWAWAY KEY-----\n")
        files = {"db/h2mp.sqlite": open(dbp, "rb").read(), "config/node1.yaml": open(os.path.join(src, "config", "node1.yaml"), "rb").read(),
                 "secrets/tls.key": open(os.path.join(src, "secrets", "tls.key"), "rb").read()}
        recovery_key = new_recovery_key()
        t0 = time.time()
        archive, manifest, dek = encrypt_archive(files, {"backup_id": "bk-20261219-001", "created_at": "2026-12-19T15:00:00Z",
                                                          "scope": "cp", "schema_version": 2, "app_version": "0.1.0-poc"}, recovery_key)
        enc_ms = round((time.time() - t0) * 1000, 1)
        manifest_bytes = canonical(manifest)
        res["tests"]["backup_creation"] = {"archive_bytes": len(archive), "manifest_bytes": len(manifest_bytes), "encrypt_ms_including_kdf": enc_ms,
            "manifest_fields": sorted(manifest.keys()), "files": [f["path"] for f in manifest["files"]],
            "recovery_key_not_in_archive": recovery_key.encode() not in archive and recovery_key.encode() not in manifest_bytes,
            "plaintext_canary_not_in_archive_or_manifest": canary not in archive and canary not in manifest_bytes,
            "manifest_hmac_alg": "HMAC-SHA-256 over canonical manifest using Argon2id-derived MAC key"}

        # restore to clean environment
        clean = os.path.join(d, "clean-restore")
        rr = restore_to_target(archive, manifest, recovery_key, clean)
        db2 = sqlite3.connect(os.path.join(clean, "db", "h2mp.sqlite"))
        rows = db2.execute("SELECT id, field, env_json FROM secrets").fetchall()
        dec = envelope_decrypt(master_key, json.loads(rows[0][2]), "secrets|row-1|api_token")
        db2.close()
        cfg_ok = open(os.path.join(clean, "config", "node1.yaml"), "rb").read() == files["config/node1.yaml"]
        res["tests"]["clean_restore"] = {"success": True, "restored_files": rr["restored_files"], "config_matches": cfg_ok,
            "db_secret_decrypts_with_escrowed_master_key": dec == canary, "db_secret_plaintext_absent_from_archive": canary not in archive}
        # missing master key on clean restore (backup does not carry master key)
        wrong_master = secrets.token_bytes(32)
        try:
            envelope_decrypt(wrong_master, json.loads(rows[0][2]), "secrets|row-1|api_token")
            no_master = "UNEXPECTEDLY_DECRYPTED"
        except Exception as exc:
            no_master = type(exc).__name__
        res["tests"]["missing_or_wrong_master_key"] = {"decrypt_result": no_master, "note": "backup archive contains no master key; disaster recovery requires separate master-key escrow"}

        # partial restore: only config/node1.yaml to existing target; preserve DB and other files
        target = os.path.join(d, "partial-target"); os.makedirs(os.path.join(target, "db")); os.makedirs(os.path.join(target, "config"))
        open(os.path.join(target, "config", "node1.yaml"), "wb").write(b"old config\n")
        open(os.path.join(target, "db", "h2mp.sqlite"), "wb").write(b"existing-local-db-placeholder")
        open(os.path.join(target, "config", "node2.yaml"), "wb").write(b"untouched node2\n")
        pr = restore_to_target(archive, manifest, recovery_key, target, selection=["config/node1.yaml"])
        res["tests"]["partial_restore"] = {"restored": pr["restored_files"],
            "config_replaced": open(os.path.join(target, "config", "node1.yaml"), "rb").read() == files["config/node1.yaml"],
            "db_untouched": open(os.path.join(target, "db", "h2mp.sqlite"), "rb").read() == b"existing-local-db-placeholder",
            "other_file_untouched": open(os.path.join(target, "config", "node2.yaml"), "rb").read() == b"untouched node2\n"}

        # failed restore rolls back to pre-restore state (health check fails after files were written)
        target2 = os.path.join(d, "rollback-target"); os.makedirs(os.path.join(target2, "config")); os.makedirs(os.path.join(target2, "db"))
        open(os.path.join(target2, "config", "node1.yaml"), "wb").write(b"previous-good-config\n")
        open(os.path.join(target2, "db", "h2mp.sqlite"), "wb").write(files["db/h2mp.sqlite"])
        def fail_health(tdir):
            return False
        try:
            restore_to_target(archive, manifest, recovery_key, target2, health_check=fail_health)
            rb = {"raised": False}
        except Exception as exc:
            rb = {"raised": True, "error": str(exc),
                  "config_restored_to_previous": open(os.path.join(target2, "config", "node1.yaml"), "rb").read() == b"previous-good-config\n",
                  "db_unchanged": open(os.path.join(target2, "db", "h2mp.sqlite"), "rb").read() == files["db/h2mp.sqlite"]}
        res["tests"]["failed_restore_rolls_back"] = rb

        # corruption and tamper detection
        tamper = {}
        flip_idx = len(archive) // 2
        bad_arch = archive[:flip_idx] + bytes([archive[flip_idx] ^ 0xFF]) + archive[flip_idx + 1:]
        try:
            decrypt_archive(bad_arch, manifest, recovery_key); tamper["archive_byte_flip"] = "UNEXPECTEDLY_OK"
        except Exception as exc:
            tamper["archive_byte_flip"] = "detected: " + str(exc)
        try:
            decrypt_archive(archive, manifest, new_recovery_key()); tamper["wrong_recovery_key"] = "UNEXPECTEDLY_OK"
        except Exception as exc:
            tamper["wrong_recovery_key"] = "detected: " + str(exc)
        m_bad = json.loads(json.dumps(manifest)); m_bad["schema_version"] = 99
        try:
            decrypt_archive(archive, m_bad, recovery_key); tamper["manifest_field_tamper"] = "UNEXPECTEDLY_OK"
        except Exception as exc:
            tamper["manifest_field_tamper"] = "detected: " + str(exc)
        try:
            decrypt_archive(archive[:-10], manifest, recovery_key); tamper["archive_truncation"] = "UNEXPECTEDLY_OK"
        except Exception as exc:
            tamper["archive_truncation"] = "detected: " + type(exc).__name__
        # ciphertext flip with archive hash updated in manifest (only possible if manifest MAC also forged; test decrypt tag alone)
        m_bad2 = json.loads(json.dumps(manifest)); m_bad2["archive_sha256"] = hashlib.sha256(bad_arch).hexdigest()
        # Without MAC key an attacker cannot re-sign; verify manifest MAC catches this
        try:
            decrypt_archive(bad_arch, m_bad2, recovery_key); tamper["archive_flip_with_hash_reforged_without_mac"] = "UNEXPECTEDLY_OK"
        except Exception as exc:
            tamper["archive_flip_with_hash_reforged_without_mac"] = "detected: " + str(exc)
        res["tests"]["corruption_and_tamper_detection"] = tamper

        # unsafe archive path (path traversal) rejected even with valid encryption
        buf = io.BytesIO()
        with tarfile.open(fileobj=buf, mode="w") as tf:
            info = tarfile.TarInfo("../evil.txt"); data = b"evil"; info.size = len(data); tf.addfile(info, io.BytesIO(data))
        # build an encrypted archive with malicious tar using valid key path
        malicious_files = {"../evil.txt": b"evil"}
        # helper encrypt directly from tar bytes is not exposed; construct with safe_extract check using a manifest for ../evil.txt
        # Instead craft via the same encrypt_archive API (it accepts keys) and show extraction rejects it.
        try:
            ma, mm, _ = encrypt_archive(malicious_files, {"backup_id": "bk-evil", "created_at": "2026-12-19T15:00:00Z", "scope": "cp", "schema_version": 2, "app_version": "x"}, recovery_key)
            tb = decrypt_archive(ma, mm, recovery_key)
            safe_extract_and_verify(tb, mm)
            pt = "UNEXPECTEDLY_ACCEPTED"
        except Exception as exc:
            pt = "rejected: " + str(exc)
        res["tests"]["path_traversal_archive_rejected"] = pt

        # backup key rotation: rewrap DEK under new recovery key (no payload re-encryption)
        rk2 = new_recovery_key()
        m_rot = json.loads(json.dumps(manifest))
        salt2 = secrets.token_bytes(16)
        params2 = {"alg": "Argon2id", "salt": b64e(salt2), "iterations": KDF_ITER, "lanes": KDF_LANES, "memory_kib": KDF_MEM_KIB, "key_len": 64}
        enc2, mac2 = derive_keys(rk2, salt2, params2)
        # unwrap DEK with old key then wrap under new key
        enc_old, _ = verify_manifest(manifest, recovery_key)
        idx = manifest["kdf"]
        wrap_nonce2 = secrets.token_bytes(12)
        m_rot["kdf"] = params2
        m_rot["wrapped_dek"] = {"nonce": b64e(wrap_nonce2), "ciphertext": b64e(AESGCM(enc2).encrypt(wrap_nonce2, dek, b"dek|" + m_rot["backup_id"].encode()))}
        # remove old manifest hmac before signing
        m_rot.pop("manifest_hmac", None)
        m_rot = sign_manifest(m_rot, mac2)
        try:
            decrypt_archive(archive, m_rot, recovery_key); old_after = "UNEXPECTEDLY_OK"
        except Exception as exc:
            old_after = "rejected: " + str(exc)
        try:
            tb_rot = decrypt_archive(archive, m_rot, rk2); new_after = (tb_rot == decrypt_archive(archive, manifest, recovery_key))
        except Exception as exc:
            new_after = "error: " + str(exc)
        res["tests"]["backup_key_rotation_rewrap"] = {"archive_bytes_unchanged": True, "old_key_after_rewrap": old_after, "new_key_decrypts_same_payload": new_after}

        # master key rotation (envelope rewrap per record)
        master_key2 = secrets.token_bytes(32)
        env_old = json.loads(rows[0][2])
        d_old = env_old["dek"]
        record_dek = AESGCM(master_key).decrypt(b64d(d_old["nonce"]), b64d(d_old["wrapped"]), b"dek|secrets|row-1|api_token")
        env_new = {"dek": wrap_dek(master_key2, record_dek, "dek|secrets|row-1|api_token"), "nonce": env_old["nonce"], "ciphertext": env_old["ciphertext"]}
        try:
            envelope_decrypt(master_key, env_new, "secrets|row-1|api_token"); oldm = "UNEXPECTEDLY_OK"
        except Exception as exc:
            oldm = "rejected: " + type(exc).__name__
        res["tests"]["master_key_rotation_rewrap"] = {"old_master_after_rewrap": oldm,
            "new_master_decrypts_same_secret": envelope_decrypt(master_key2, env_new, "secrets|row-1|api_token") == canary,
            "ciphertext_unchanged": env_new["ciphertext"] == env_old["ciphertext"]}
    finally:
        res["temp_dir_kept"] = d
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with open(out, "w", encoding="utf-8") as f:
        json.dump(res, f, indent=2)
    print(json.dumps(res, indent=2)[:7000])


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "wp8_results.json")
