# Phase 4 — Encrypted Backup and Recovery Validation (WP8)

- **Status:** COMPLETE (2026-12-19). Isolated cryptographic/backup/restore PoC; no production backup service or CP/node integration.
- **PoC source:** `validation-poc/wp8_backup/backup_poc.py` (Python 3.12.10, `cryptography` 50.0.2: AESGCM, Argon2id, HMAC-SHA-256).
- **Evidence:** `validation-poc/results/wp8_backup_results.json`.
- **Design validated:** per-backup random 32-byte DEK; AES-256-GCM encrypted archive with AAD bound to manifest core hash; DEK wrapped under Argon2id-derived key (64 MiB memory, 2 iterations, 1 lane in PoC); manifest authenticated with HMAC-SHA-256 using Argon2id-derived MAC key; `H2MP-RK-` Base32 recovery key; manifest includes format/schema/app versions, backup id, created_at, scope, file list, encryption/KDF parameters, archive SHA-256, wrapped DEK, manifest HMAC.

## 1. Results

| Area | Observed | Verdict |
|---|---|---|
| Backup creation | Archive **30,756 bytes**, manifest **987 bytes**, encryption incl. KDF **134.8 ms**; files `db/h2mp.sqlite`, `config/node1.yaml`, `secrets/tls.key`; manifest fields include `app_version`, `archive_sha256`, `backup_id`, `created_at`, `encryption`, `files`, `format_version`, `kdf`, `manifest_hmac`, `schema_version`, `scope`, `wrapped_dek` | Passed |
| Secret containment | Recovery key not present in archive or manifest; plaintext canary not present in archive or manifest; DB secret plaintext absent from archive | Passed |
| Clean restore | Success; restored `config/node1.yaml`, `db/h2mp.sqlite`, `secrets/tls.key`; config matched; DB secret decrypts with escrowed master key | Passed |
| Missing/wrong master key | Decrypt failed `InvalidTag`; archive contains no master key (separate master-key escrow required for DR) | Passed (fail-closed) |
| Partial restore | Selected `config/node1.yaml` only: config replaced; DB and other file untouched | Passed |
| Failed restore rollback | Simulated post-restore health check failure raised; config restored to previous; DB unchanged | Passed |
| Corruption/tamper | Archive byte flip detected ("archive hash does not match authenticated manifest"); wrong recovery key detected ("manifest authentication failed"); manifest field tamper detected; archive truncation detected; archive flip with recomputed archive hash but without MAC detected ("manifest authentication failed") | Passed |
| Path traversal archive | Archive entry `../evil.txt` rejected ("unsafe archive path rejected") | Passed |
| Backup key rotation | Rewrapped DEK: archive bytes unchanged; old key rejected; new key decrypts same payload | Passed |
| Master key rotation | Rewrapped record DEK: old master rejected; new master decrypts same secret; ciphertext unchanged | Passed |

## 2. Findings and implications

1. **Layered authentication is necessary and worked.** Archive hash alone is not a trust anchor; binding the manifest HMAC and archive AAD to the recovery-key-derived keys detects archive tampering, manifest field tampering, truncation, wrong key, and hash-recompute attacks without MAC.
2. **Recovery key must remain outside the backup.** The PoC archive/manifest contained no recovery key; losing the recovery key makes the archive unrecoverable, and losing the master key makes encrypted DB fields inside the backup unrecoverable. Disaster recovery requires **two separate custodial secrets**: recovery key (backup decryption) and master-key escrow (DB secret decryption). This is an operational prerequisite, not an implementation detail.
3. **Master-key rotation and backup-key rotation are independent rewrap operations.** Both preserved ciphertext/archive bytes while changing only wrapped keys, matching ADR-012/ADR-013. Key rotation must be atomic and audited in production.
4. **Restore must be staged and transactional with pre-restore snapshot.** Partial restore touched only selected files; failed health check rolled back previous files and left DB unchanged. Production restore must additionally create a pre-restore backup and enforce step-up auth/`backup:restore` permission.
5. **Archive extraction must reject traversal/symlinks and enforce size limits.** Path traversal rejection worked in the PoC; production must use confined extraction (no absolute paths, no `..`, no symlink/hardlink escape, bounded size/count) and verify every file hash from manifest before apply.
6. **AES-256-GCM + Argon2id envelope is suitable; parameter review remains.** PoC used 64 MiB/2 iterations/1 lane (fast at 134.8 ms total) and per-backup random DEK. Production should select Argon2id parameters appropriate for operator devices (OQ-15) and keep manifest format versioned for future changes.

## 3. Limitations

- **POSIX permissions not enforced on Windows:** `master-custody/master.key` was 32 bytes but mode reported `0o666`; Windows `chmod` does not enforce `0600`. Production Linux installer/helper must create key file `0600` and directory `0700` (and verify ownership/mode), and restore must preserve secure modes. This is a **readiness condition**.
- Python PoC with `cryptography` library, not production Go crypto; Go implementation must use audited standard/X libraries with AES-256-GCM, Argon2id, HMAC, CSPRNG, constant-time comparisons, and no custom crypto.
- No real CP SQLite/PostgreSQL backup integration, no online backup coordination with DB writers (WP7 validated DB-level backup consistency), no remote/S3 upload, no retention/expiry job, no encryption-at-rest storage layer.
- No multi-recipient/split recovery key, no hardware token/KMS/HSM integration, no recovery key reissue/escrow workflow.
- Partial restore was file-scope only; database partial restore/selective table restore not tested.
- The PoC keeps temp dir under OS temp (`h2mp-wp8-*`); not part of deliverables.

## 4. Implementation gates

- Go backup/restore implementation with versioned manifest, Argon2id params approved (OQ-15), AES-256-GCM AAD binding, HMAC verification before decryption/apply, constant-time comparisons.
- Linux file/dir permissions (`0600` key, `0700` dirs) enforced by installer/helper and verified by posture check; no Windows assumptions.
- Full restore workflow: validate manifest/hashes/version → pre-restore backup → staged extraction → transactional apply → health check → rollback on failure; audit + step-up authorization.
- Separate master-key escrow and recovery-key custody procedure documented and tested (DR drill); key rotation/re-wrap tests; corrupt/truncated archive tests; path traversal/symlink archive fuzz tests.
- CP/node scope integration with DB online backup (SQLite backup API / PostgreSQL consistent export) and remote upload security.
