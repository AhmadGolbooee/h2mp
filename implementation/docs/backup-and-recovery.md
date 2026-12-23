# Backup and Recovery (M11)

## Recovery model

M11 preserves the M9 encrypted backup format and single master-key custody
model:

- **Manual backup:** AES-256-GCM encrypted `.h2mpbak` archive; encryption key
  derived from an operator recovery key via Argon2id (never stored/returned).
- **Scheduled/automated backup:** encryption key derived from
  `/var/lib/h2mp/master.key` via HMAC-SHA-256 (`master_hmac_sha256_v1`).
- **Master key:** `/var/lib/h2mp/master.key` (32 bytes, `h2mp:h2mp 0600`) is
  never in the archive. Encrypted DB values (certs/ACME/client secrets) need
  the original master key back in place to decrypt.
- **Archive contents:** SQLite control-plane database consistent snapshot
  (`VACUUM INTO`), manifest with scope `control_plane`, schema/platform
  version, key mode/KDF params, nonce, plaintext SHA-256/size, archive hash.
  The archive never contains the recovery key or master key.

**Full-node recovery is not claimed.** `/etc/h2mp/instances` runtime files
(materialized Core configs/certs) and authd's local CA/pki state are outside
the DB archive; they must be re-materialized after a clean-host restore.
PostgreSQL/node DR remains M12/M13.

## CLI workflows (authenticated API)

Recovery keys are accepted only via environment/FD/stdin/TTY, never argv.

```bash
export H2MP_CONFIG=/root/.config/h2mp/config.json
export H2MP_RECOVERY_KEY='<operator-recovery-key>'

h2mp --output json backup list
h2mp --output json backup show --id <backup-id>
h2mp --output json backup create --recovery-key-env H2MP_RECOVERY_KEY
h2mp --output json backup verify --id <id> --recovery-key-env H2MP_RECOVERY_KEY
h2mp --output json backup verify --id <id> --recovery-key-env WRONG_KEY_VAR
h2mp --output json backup preview --id <id> --recovery-key-env H2MP_RECOVERY_KEY
h2mp --output json backup restore --id <id> \
  --recovery-key-env H2MP_RECOVERY_KEY --confirm "RESTORE <id>"
h2mp --output json backup restore-history
h2mp --yes backup delete --id <id>
```

- `verify` checks archive hash, decrypts, and verifies SQLite integrity/schema;
  wrong/missing/tampered keys return `verified=false` without leaking material.
- `preview` reports compatibility/key verification/impact; it never modifies
  the live DB or workspace.
- `restore` writes and verifies a **new isolated restore workspace** copy and
  reports `live_cutover=false`; it never overwrites the live DB in-process.
- Restore history is stored as restore operations (`succeeded` etc.).
- Scheduled M9 backup jobs use automated master-derived archives; manual CLI
  backups require the recovery key.

## Local break-glass offline restore-to-DB

Use when the control plane cannot start or you are recovering a clean host.
The command **refuses while any fixed H2MP service is active or
`/run/h2mp/agent.sock` exists**.

```bash
sudo systemctl stop h2mp-instance@<name>.service  # if present
sudo systemctl stop h2mp-agent h2mp-helper h2mp-server h2mp-authd

sudo h2mp --yes --output json restore \
  --backup /var/lib/h2mp/backups/<id>.h2mpbak \
  --db /var/lib/h2mp/h2mp.db \
  --master-key /var/lib/h2mp/master.key \
  --recovery-key-env H2MP_RECOVERY_KEY
```

- Decrypts only with recovery key (manual archives) or master key (automated
  archives); wrong/missing/tampered key fails before touching the target.
- Writes to a temp file, verifies SQLite integrity/schema/migrations, preserves
  any existing DB as `<db>.pre-restore-<UTC>` (`0600 h2mp:h2mp`), removes stale
  WAL/SHM, atomically renames the restored DB with `0600` ownership, and
  reports `integrity_ok`, `schema_version`, `previous_db_path`.
- It also works into a separate target DB path for verification drills; active
  services must still be stopped.
- The original master key must be in place to decrypt stored secrets.

## Clean-host recovery procedure (verified)

Prerequisites kept separately from the host:

1. Offline escrow of the original `/var/lib/h2mp/master.key` (encrypted/secure
   storage, never in the DB archive).
2. Encrypted `.h2mpbak` archive (manual recovery key stored separately) and
   the trusted release bundle + public key.
3. Operator password/secret custody (Owner password, client credentials,
   subscription tokens are not recoverable in plaintext from the archive).

Steps:

1. Install the matching signed release on the clean host
   (`standalone-installation.md`). This installs binaries/units/users and
   starts a fresh bootstrap DB/master key.
2. Stop all fixed units and any instance unit.
3. Replace the fresh `/var/lib/h2mp/master.key` with the escrowed original
   (`h2mp:h2mp 0600`, 32 bytes). Never overwrite a key without a verified
   escrow copy.
4. Run the offline restore above against `/var/lib/h2mp/h2mp.db` (the fresh
   DB is preserved as `pre-restore-*`).
5. Remove the fresh-install Agent local state (`/var/lib/h2mp-agent/*`) so the
   Agent re-establishes the restored local-agent identity from the DB; keep
   the directory `h2mp-agent:h2mp-agent 0700`. The bundled fresh authd CA/state
   under `/var/lib/h2mp-authd` may be retained; authd is re-synchronised by the
   restored control plane.
6. Start fixed units, wait for `/healthz`/`/readyz`, log in with the original
   Owner password, confirm pre-backup data is present and post-backup test data
   is absent.
7. Re-materialize instance configuration/certificates by applying instance
   configuration again (create a new revision via API `PUT
   /api/v1/instances/{id}/config` with the config and `POST .../config/apply`,
   or the equivalent UI/CLI workflow). The Helper writes
   `/etc/h2mp/instances/<name>/config.yaml` and TLS material from the encrypted
   DB records; authd recreates per-instance listeners/snapshot and local CA.
8. Verify a real Core client connection (or instance health/status) and run
   `h2mp-helper doctor`.
9. Create a fresh encrypted backup and keep the master key/archive/recovery
   key custody separate.

M11 evidence executed this entire drill on a disposable WSL2 host: clean-host
install after purge → escrowed master key → offline restore preserving the new
DB → Agent identity re-bootstrap → instance config re-apply generation →
real pinned Core echo → doctor ok.

## Operational guidance

- Store recovery keys and the master key separately from backups; a backup
  without the right key(s) is intentionally unusable.
- Verify backups after creation (`backup verify`) and periodically test
  restore previews/isolated workspace restores; monitor scheduled backup job
  results and retention/disk space (G-B19/G-D08 remain M13).
- Do not delete `backup-*`/`pre-upgrade-*` archives until verification and
  retention policy permit.
- PostgreSQL/node backup and cross-node DR are not implemented in Mode A M11.


## M12 additions: PostgreSQL backup/PITR and remote node lifecycle

### PostgreSQL backup and PITR (`scripts/pg-backup.sh`)

Operational prerequisites: PostgreSQL client tools matching the server major
version (`pg_dump`, `pg_restore`, `psql`), `pg_basebackup`/`pg_ctl` for PITR,
and a least-privilege DSN supplied from a `0600` file. Recovery keys are
supplied via an environment variable name (`--recovery-key-env`), never argv or
logs.

- `backup`: consistent `pg_dump --format=custom --no-owner --no-privileges`,
  `pg_restore --list` validation, AES-256-GCM/Argon2id encrypted archive with
  metadata (schema/platform/PG server/dump versions, source DB, hashes) written
  `0600` in a `0700` directory, then re-verified by decrypt/inspect.
- `verify`: decrypts with recovery key, checks hashes/authenticated encryption
  and `pg_restore --list`.
- `restore`: requires `--confirm "RESTORE <archive-basename>"`; decrypts to a
  `0600` staging file, verifies PostgreSQL major/schema compatibility, refuses
  non-empty target databases unless `--allow-existing`, restores with
  `--single-transaction --exit-on-error --no-owner --no-privileges`, and
  verifies restored schema version/tables. Wrong key/tampered archive fails
  before target mutation.
- `base-backup` + `pitr-restore`: requires `archive_mode=on` and a protected
  `archive_command`; `base-backup` takes a gzip tar base backup; `pitr-restore`
  extracts to a fresh isolated data directory, creates `recovery.signal`,
  configures `restore_command`, `recovery_target_time` and
  `recovery_target_action=promote`, waits for promotion, and reports JSON
  evidence. Missing/corrupt base/WAL fails closed and never claims success.

Real PostgreSQL 16.2 verification (isolated WSL): encrypted logical backup +
verify, wrong-key/tamper rejection, transactional restore into fresh database
with schema v11 and marker row comparison, and WAL PITR recovering a row before
the selected target time while excluding a post-target row. Evidence:
`research/m12-evidence/postgres-backup-restore-pitr.log`; harness:
`research/m12-evidence/closure/run_pg_closure.sh`.

### Remote node backup/restore and signed updates

- CP routes/CLI queue typed durable `backup.node.create`, `backup.node.restore`
  and `update.node.apply` tasks; keys are wrapped with the master key in
  `remote_lifecycle_records`, never stored in task parameters/logs.
- Helper typed RPCs `backup.create|verify|restore` snapshot only fixed node
  files into encrypted `h2mp-nodebackup-v1` archives (`0600` in helper state),
  verify manifests/hashes/allowlisted paths, create a durable encrypted
  pre-restore snapshot and roll back atomically on write failure.
- Signed Agent-only update bundles are verified by CP on upload and by the
  Agent/Helper again on target before applying via existing installer logic;
  plans execute canary -> percentage -> rest waves, halt on any target failure,
  and advance only after target task success plus Agent heartbeat version
  verification. Abort cancels safely cancelable queued tasks.
- Verified end-to-end on Linux with real signed bundle, installer, helper,
  Agent runtime and mTLS gateway
  (`research/m12-evidence/closure/remote-lifecycle-integration.log`). Full VM
  matrix live systemd activation remains M13 scope.

## M13 DR verification addendum (2026-12-23)

- Clean-host SQLite restore was repeated on Ubuntu 24.04 with separate
  escrowed master key and manual recovery key, restoring pre-backup data,
  excluding a post-backup marker, re-materializing instance/authd state and
  passing a real pinned Core echo and doctor check. Key custody, rotation/
  rewrap tests, file modes and canary scans are recorded in
  `key-custody-and-dr.md` and `research/m13-upgrade-dr-report.md`.
- PostgreSQL 16.2 logical encrypted backup/verify, wrong-key/tamper rejection,
  transactional restore into a fresh DB, `archive_mode=on` base backup and
  WAL PITR to a selected recovery time were rerun with the M13 server binary
  (schema 12); results are in
  `research/m13-evidence/final-verification/postgres-backup-restore-pitr.log`.
- PostgreSQL production-profile TLS/SCRAM/least-privilege runtime role,
  migration-role DDL, denied DDL/audit mutations and immediate-stop crash
  recovery were rerun in `pg-profile-crash.log`. External client tools remain
  an operational prerequisite.
- Storage/retention sizing and disk-full behavior are documented in
  `storage-and-retention.md`.