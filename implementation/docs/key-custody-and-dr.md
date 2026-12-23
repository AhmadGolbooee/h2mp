# Key Custody, Escrow and Disaster Recovery Runbook (M13)

This runbook operationalizes the single-master-key and backup-recovery-key
model tested in M13. Loss of the master key or a manual backup recovery key is
unrecoverable by design (G-E11); custody and escrow must be exercised before an
incident.

## 1. Key inventory and custody

| Secret | Location / mode | Purpose | Custody |
|---|---|---|---|
| Master key (32 bytes CSPRNG) | `/var/lib/h2mp/master.key` (`h2mp:h2mp 0600`) | Envelope encryption of DB secrets (certs, ACME/client/Agent secrets), automated backup derivation, authd snapshot signing/pepper | Keep encrypted offline escrow copy separate from host and backups; never commit/log/argv |
| Manual backup recovery key | Operator-provided passphrase (not stored) | Argon2id wraps backup archive DEK | Store separately from `.h2mpbak` archives and master key |
| Automated backup key | Derived from master key via HMAC-SHA-256 (`master_hmac_sha256_v1`) | Scheduled/automated backups (incl. pre-upgrade) | Requires master key; cannot be used if master key is lost |
| Release signing private key | Offline, outside repository; Ed25519 seed hex mode `0600` | Signs release manifest | Offline/owner-controlled; public key distributed out-of-band (see `release-ceremony.md`) |
| Agent mTLS private key | `/var/lib/h2mp-agent/tls/agent.key` (`0600`) | Remote Agent authentication | Local host; rotate/revoke on compromise |
| Core/instance TLS private keys & ACME account keys | Envelope-encrypted in DB; instance key material under `/etc/h2mp/instances/.../tls/` (`0600`) | Core/ACME/site TLS | Protected by master key; write-only, never returned by API |
| PostgreSQL credentials | Operator DSN file `0600` (runtime/migration roles) | Mode B DB access | Separate least-privilege roles; never in argv/logs |

File/dir modes verified in M13: master key `0600 h2mp:h2mp` inside `0700`
state dir; configs `0600`/`0640`; helper-only roots; no world-readable secrets.
The installer refuses to loosen or overwrite an existing key.

## 2. Offline escrow procedure

1. Generate/verify master key on first install; record only a non-secret
   fingerprint/checksum in your inventory.
2. Copy `/var/lib/h2mp/master.key` onto encrypted offline media (two
   geographically/physically separate copies where practical) outside the
   host, outside backup archives, and outside the repository. Restrict access to
   the owner.
3. Store manual backup recovery keys separately from backup archives. For
   automated backups, retain the master key escrow (required to decrypt
   encrypted DB values after restore).
4. Periodically test restore of a backup onto a disposable clean host using the
   escrowed master key and recovery key; destroy the disposable host afterwards.
5. Never place keys in shell history, command arguments, tickets, chat, logs,
   task JSON or screenshots.

## 3. Rotation / rewrap

- **Master key rotation:** use the maintenance command introduced in M13:
  `h2mp-server rotate-key --db <path> --master-key /var/lib/h2mp/master.key
  --new-master-key <offline-new.key> [--dry-run]` (or `--db-driver postgres
  --postgres-dsn-file <0600 file>`). The command:
  1. validates that every persisted envelope-encrypted value (TOTP secrets,
     certificate/ACME keys, DNS-provider credentials, client credentials,
     notification webhook secrets, remote backup keys and instance config
     revisions) decrypts under the old key and re-wraps under the new key,
     verifying decryption under the new key before any write;
  2. runs all updates transactionally on SQLite or PostgreSQL (`--dry-run`
     validates without writing);
  3. writes the new key atomically to the old key path (`0600`) and preserves
     the previous key as `<old-path>.previous` (or `.previous.<timestamp>` if a
     backup already exists); a swap failure attempts rollback of DB rows to
     the old key;
  4. reports only counts (never key material) as JSON.
  Before running, take a verified fresh encrypted backup and confirm escrow of
  the current key. Generate the new 32-byte key offline via `h2mp-server keygen
  --path <new.key>`. Stop/restart services/authd after the swap and verify
  doctor/health and decrypt of certificates/Agent credentials. Keep old key
  escrow until old automated backups expire. Tests cover CLI dry-run/real swap
  and real SQLite secret rewrap; PostgreSQL/host drill execution remains an
  owner-environment step.
- **Recovery-key rotation:** create new manual backups with a new strong
  recovery key; verify them; securely retire old archives per retention.
- **Agent/client credentials:** rotate via Agent certificate rotation and user/
  subscription credential/token rotation; revoke on suspicion; TOTP replay
  counters and session rotation are covered by tests.
- **Release signing key rotation:** owner-controlled; publish new public key
  out-of-band and record key transition in ceremony record.

## 4. Break-glass and clean-host recovery (verified)

Prerequisites kept separately: release bundle + trusted public key, escrowed
master key, encrypted `.h2mpbak` archive, recovery key, Owner password custody.

1. On a clean host, install the matching signed release; stop fixed/instance
   units. The fresh install creates a new bootstrap DB/key; never overwrite an
   unescrowed key.
2. Replace `/var/lib/h2mp/master.key` with the escrowed original (`h2mp:h2mp
   0600`, 32 bytes).
3. Run local offline restore (refuses while services/socket active):
   `h2mp --yes --output json restore --backup <archive> --db
   /var/lib/h2mp/h2mp.db --master-key /var/lib/h2mp/master.key
   --recovery-key-env H2MP_RECOVERY_KEY`.
   It decrypts/validates without touching target on wrong/tampered input,
   preserves the old DB as `h2mp.db.pre-restore-<UTC>`, verifies SQLite
   integrity/schema/migrations and atomically replaces the DB.
4. Remove fresh-install Agent local state (`/var/lib/h2mp-agent/*`) so Agent
   re-establishes identity from restored DB; keep dir `h2mp-agent 0700`. Authd
   state is re-synchronized from CP.
5. Start fixed units; wait health; log in with original Owner password; verify
   pre-backup data exists and post-backup marker is absent.
6. Re-apply instance configuration via API/UI/CLI to re-materialize
   `/etc/h2mp/instances/<name>/` and TLS material; verify real Core client echo
   and `h2mp-helper doctor`.
7. Create a fresh encrypted backup; keep new master-key/recovery-key custody
   separate.

M13 executed this clean-host SQLite drill with separate escrowed master key and
manual recovery key (`research/m13-evidence/final-verification/standalone-e2e.log`)
and the PostgreSQL encrypted logical backup/restore/PITR drill against real
PostgreSQL 16.2 (`postgres-backup-restore-pitr.log`).

## 5. PostgreSQL DR

- Encrypted logical backup: `scripts/pg-backup.sh backup --dsn-file <0600 dsn>
  --backup-dir <0700 dir> --recovery-key-env <ENV> --h2mp-server
  <bundle/bin/h2mp-server>`; verify with `verify`; restore requires explicit
  `--confirm "RESTORE <archive-basename>"` and refuses non-empty targets unless
  `--allow-existing`.
- PITR: requires `archive_mode=on` and protected `archive_command`; use
  `base-backup` + `pitr-restore` into a fresh isolated data directory with
  recovery target time; missing/corrupt base/WAL fails closed.
- External `psql`/`pg_dump`/`pg_restore`/`pg_ctl` client tools are operational
  prerequisites.

## 6. Owner acknowledgement

By signing the M13 documentation sign-off checklist, the owner acknowledges
residual key-loss risk (G-E11): without the original master key and the
appropriate backup recovery key/escrow, encrypted secrets and manual backups
cannot be recovered.
