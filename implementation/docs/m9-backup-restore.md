# M9 Encrypted Control-Plane Backup, Verify and Isolated Restore

## 1. Supported scope

- M9 supports **local SQLite control-plane backups** in standalone mode (`scope=control_plane`, storage `local_cp`). The database is snapshotted with the existing SQLite online backup mechanism into a server-controlled backup directory (under the DB directory by default; configurable via `app.Config.BackupDir`/`RestoreDir`).
- PostgreSQL backups, live control-plane cutover, PITR, node/Agent backups and remote backup targets are **not** implemented in M9; they remain M11/M12 deferred work (see `future-platform-capabilities.md` F-03). No endpoint claims those capabilities.

## 2. Archive format and cryptography

- Archive magic `H2MPBK1\n`, followed by a JSON manifest and AES-256-GCM encrypted payload; manifest binds version, creation time, scope, key mode/KDF params (salt for Argon2id), schema version, platform version, database dialect and plaintext/archive hashes.
- **Manual backups:** operator supplies a recovery key (12–1024 characters) on create. Key derivation is Argon2id (64 MiB memory, 2 iterations, 1 lane, 16-byte random salt, 32-byte key). The recovery key is write-only: it is never stored in the DB, archive metadata, logs, audit or responses. A non-secret key fingerprint (SHA-256 of domain-separated key material) is stored for diagnostics.
- **Automated/scheduled backups:** archive key is HMAC-SHA-256(master key, `h2mp:backup:automated:v1`). Restore/verify requires the same master key; no operator key is needed. `key_mode` is `automated_master_key`.
- Archive integrity: SHA-256 archive hash stored in backup metadata; decrypted plaintext SHA-256 verified; SQLite `PRAGMA integrity_check` and schema version compatibility checked before declaring success.
- Wrong key or tampered ciphertext fails decryption/verification; verify returns `verified:false` rather than leaking details. Backup create/list/get never returns the key or archive path (only server-side location metadata/ID).

## 3. Lifecycle and API

- `POST /api/v1/backups` creates a backup (manual key required; key length validated). `GET /api/v1/backups` lists metadata (no secrets). `GET/DELETE /api/v1/backups/{id}` metadata lookup/soft delete.
- `POST /api/v1/backups/{id}/verify` performs structural checks; with a key (or automated mode) decrypts and runs integrity/schema verification.
- `POST /api/v1/backups/{id}/restore/preview` returns compatibility, key requirement/verification, checksum status, size, expiry and impact text; side-effect free.
- `POST /api/v1/backups/{id}/restore` requires typed confirmation `RESTORE <backup-id>`. It decrypts into a unique isolated server-managed workspace directory, writes the restored SQLite file with owner-only permissions, verifies integrity/schema and records an immutable `restore_operations` row (`status`, `schema_version`, `integrity_ok`, `workspace_file`, note). It **does not overwrite the live database** (`live_cutover:false`); operators must follow the documented manual cutover procedure (stop server, swap DB file, restart) or wait for M11 DR automation.
- `GET /api/v1/restore-operations` returns restore history. Expired backups are cleaned by the `retention`/scheduled job; backup retention days are configurable in M9 system settings (1–365).
- Scheduled job kind `backup` creates an automated backup; `retention` cleans expired backups. Both are bounded/audited.

## 4. UI (`BackupsView.vue`)

- Backups tab lists ID/scope/status/size/schema/created/expires/verified and actions Verify, Restore preview, Restore, Delete. Restore history tab lists restore operations and results.
- Create modal: scope selector (control plane), recovery-key password input with write-only custody guidance; error banner for validation. Verify modal: optional/required key depending on mode, shows verified/checksum/decrypted/SQLite integrity/key mode/message. Preview modal shows impact/compatibility/key verification. Restore modal shows destructive impact warning, recovery key if required, typed confirmation input and result banner. Recovery keys are never displayed in the list or after submission.
- Playwright verifies create → verify → preview → isolated restore → close through the real UI and asserts the recovery key is not present in the DOM/response.

## 5. Verification and limitations

- Unit: `internal/backup/archive_test.go` covers archive create/inspect/decrypt/wrong-key/tamper/invalid magic/scope validation and restored file write; `internal/crypto/backup_key_test.go` covers Argon2id determinism/salt/key variation/invalid lengths, automated HMAC key determinism/master variation/zero master, non-secret fingerprints.
- API tests cover manual create/verify wrong+right key/restore preview/restore/history/delete, scheduled backup with master key verify/preview/restore without operator key, manual key length validation, recovery-key redaction in responses/logs/audit, RBAC/tenant isolation. SQLite `TestSQLiteM9MigrationUpgradeAndBackupRestore` upgrades M8→M9 and restores a `VACUUM INTO` backup with schema v8/integrity ok; PostgreSQL `TestPostgresM9MigrationUpgradeFromM8` verifies the equivalent migration.
- Limitations: no live cutover automation, no PostgreSQL/remote/node backup, no cross-master restore without the original master key, backup directory is local server filesystem only; retention cleanup and disk-full behavior remain to be stress-tested in M11 (G-C19).