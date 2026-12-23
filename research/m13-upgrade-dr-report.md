# M13 Upgrade, Downgrade, Migration and Backup/DR Report

## 1. Upgrade/downgrade/migration results

| Scenario | Evidence | Result |
|---|---|---|
| Supported prior standalone `1.0.0-m11.1` (schema 9) → `1.0.0-m13` (schema 11) using new signed bundle helper | `standalone-e2e.log`: pre-upgrade encrypted backup, data/instance/cert/user/subscription preserved, master key unchanged, schema 11, doctor/health ok, real pinned Core echo pre/post, full M13 API/Core E2E on upgraded state | PASS |
| M13 v1 `1.0.0-m13` → `1.0.0-m13.1` on all four distros | `distro-*-part1.log`: pre-upgrade encrypted backup mode 600, data/health/instance/Core echo preserved | PASS |
| Downgrade bundle refused | `standalone-e2e.log` (v1 refused from v13) and `distro-*-part1.log` (downgrade to m13 refused) with no metadata mutation/outage | PASS |
| `min_version` newer than installed refused | `standalone-e2e.log` signed variant min_version 1.0.0-m14 rejected | PASS |
| Wrong key / tampered / unsigned / non-root / unsupported OS / conflicting file / invalid existing config refused | `standalone-e2e.log`, `posture-tls-port-scan.log`, Go install tests in full suites | PASS |
| Failed update rollback (injected migration/health failure) | Go tests `TestUpgradeRollbackOnMigrationAndHealthFailure`, `TestUpgradeSuccess...` in Windows/race suites; explicit rollback remains restore-based per docs | PASS |
| Agent-only live systemd upgrade/rollback/reinstall | `agent-systemd-lifecycle.log`: v1→v1.1 upgrade with snapshot, rollback to v1 online, default uninstall preserve/reinstall same identity, purge clean | PASS |
| Schema-changing helper caveat | Old installed helper only embeds its own migrations; procedure updated to use extracted new bundle helper. Documented in `upgrade-and-rollback.md`/`known-limitations.md`/`defect-log.md`. | DOCUMENTED/MITIGATED |

## 2. Backup/restore/DR results

- SQLite manual backup create/verify/preview/isolated restore/offline separate
  DB restore and clean-host restore with separate escrowed master key + manual
  recovery key: PASS (`standalone-e2e.log`). Wrong key rejected before target
  mutation; post-backup marker excluded; old DB preserved; mode 600; instance/
  authd re-materialized; real Core echo/doctor ok; recovery/master key canary
  clean.
- Backup retention expiry deletes archive/audits; unremovable archive not
  falsely marked deleted: PASS (Go tests in full/race suites).
- Real PostgreSQL 16.2 encrypted `pg_dump` archive backup/verify, wrong-key/
  tamper rejection, transactional restore into fresh DB with schema 11 marker
  verification, `archive_mode=on` base backup + WAL PITR to target time
  (pre-target row present, post-target row excluded), missing-WAL PITR failure
  closed: PASS (`postgres-backup-restore-pitr.log`).
- PostgreSQL production profile TLS/SCRAM/least-privilege runtime role, denied
  DDL/audit mutations, private listener, runtime-role CP startup, immediate-stop
  crash recovery with committed rows durable/uncommitted rolled back, duplicate
  event rejection: PASS (`pg-profile-crash.log`).
- Remote node backup/restore/update lifecycle covered by Go integration tests
  (`TestRemoteNodeBackupRestoreAndSignedUpdateEndToEndLinux` in full/race
  suites) and Mode B Agent lifecycle/VM evidence.

## 3. Key custody/rotation/runbook

- Key/dir modes, no key in repo/logs/backups/args, rotation/rewrap tests
  (`TestEnvelopeRewrapMasterKeyRotation`, `TestTOTPSecretRewrapWithNewMasterKey`),
  clean-host separate-key drill and canary scans executed.
- Runbooks added/updated: `implementation/docs/key-custody-and-dr.md`,
  `backup-and-recovery.md`, `upgrade-and-rollback.md`. Owner must acknowledge
  residual key-loss risk (G-E11) in sign-off checklist.

## 4. Limitations

- Only prior supported standalone release `1.0.0-m11.1` exists; no earlier M10
  in-place installer release. M12 was Agent-only/centralized no standalone
  release artifact. M13→future migrations not applicable.
- arm64/physical hosts not verified. PostgreSQL client tools are external
  prerequisite; PITR requires operator archive configuration/retention.
- Rollback is restore-based; writes after pre-upgrade backup are lost by design.
- No public ACME/remote cloud DR; no active-active HA.
