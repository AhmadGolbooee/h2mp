# Storage Sizing, Retention and Disk-Full Behavior (M13)

## 1. Measured storage growth (M13)

Measured with the real service/store on SQLite and PostgreSQL 16.2 using
`internal/app` storage harness (`storage-growth-sqlite.json`,
`storage-growth-postgres.json` under
`research/m13-evidence/final-verification/`):

| Row type | SQLite bytes/row (approx.) | PostgreSQL 16.2 bytes/row (approx.) | Notes |
|---|---|---|---|
| Monitoring metric | ~625 B | ~647 B | ~15+ metric rows per local sample; retention deletes rows older than `metrics_retention_days` (default 15, allowed 1–365) |
| Audit event | ~683 B | ~573 B | Append-only hash-chained; retention prunes by policy with tombstones preserving chain verification |
| Raw usage event | ~1008 B | ~1835 B | Includes rollup/update overhead; raw retention rolls events into day buckets before pruning to preserve quota totals |

The 300-event audit and 500-event usage samples plus 2000 metrics were measured
on an 8-vCPU/3.7 GiB WSL2 host; actual bytes depend on metadata/labels,
JSON payloads and index/WAL overhead. Always size with margin.

### Sizing examples (planning, not a guarantee)

- Local host metrics at one sample per 15 s with ~15 metrics: ~86,400 rows/day
  ≈ 54 MB/day (PostgreSQL/SQLite similar); retention deletes beyond configured
  metrics days. Larger retention multiplies linearly.
- Audit at 100 events/day: ~20 MB/year (SQLite ~25 MB/year). High-traffic
  sites scale linearly; plan monitoring/archival or database maintenance.
- Raw usage: each `(user, instance)` poll with changed bytes can create an
  event; 100 active user-instance pairs polled every 5 s ≈ 17,000 events/day
  (~17 MB/day SQLite, ~31 MB/day PG) plus bucket rows. Batch/aggregate where
  possible and monitor growth.
- Backups: each encrypted SQLite archive is roughly the snapshot DB size plus
  small manifest/overhead; automated pre-upgrade backups accumulate. Default
  `backup_retention_days` is 30; retention cleanup deletes expired archives.
  Keep free disk space for temporary snapshot(s) during backup/restore.
- PostgreSQL WAL/PITR: archived WAL grows with write volume; operator must
  configure archive retention/offload and disk alerts. Base backups are gzip
  tar files.

## 2. Retention job behavior

Default scheduled jobs per tenant include `retention` (`0 3 * * *` UTC), plus
alert evaluation, quota/expiry sweeps, health check and scheduled backup.
The retention job (`internal/app/jobs_m9.go` + `backup.go`):

- deletes monitoring metrics older than `metrics_retention_days`;
- deletes resolved alerts older than one year;
- deletes expired backup archives (older than `backup_retention_days`) and marks
  rows deleted with an audit event (`backup.expired`);
- prunes audit events older than 365 days and security/admin events older than
  730 days (`internal/config/retention.go`), recording hash tombstones in
  `audit_pruned_events` so `VerifyChain` remains verifiable without the pruned
  rows; direct DELETE/UPDATE stays blocked for unapproved rows;
- rolls raw usage older than 30 days into day buckets before deleting raw
  events, prunes hourly buckets older than 90 days, and prunes day/month
  rollups older than 395 days; `UsageBytes`/`UsageDirectionTotals` include day
  rollups so quota windows and all-time totals survive raw/hourly pruning;
- audits the retention run and returns errors honestly (disk/removal failures
  never silently succeed).

M13 hardening: backup deletion/expiry now returns an error and leaves the backup
row unchanged if archive removal or metadata update fails; a partial/unremovable
archive is never falsely marked deleted. Regression tests:
`TestM13RetentionJobExpiresBackupsAndPreservesUnexpired`,
`TestM13RetentionJobDoesNotMarkBackupDeletedWhenArchiveRemovalFails`.
M13 storage harness verified `DeleteMetricsBefore` removes the expected rows.

**Documented limitations:** retention windows are fixed by
`internal/config/retention.go` (owner overrides are a future enhancement) and
audit tombstones/indexes remain after pruning. Schedule capacity/DB maintenance
or offline archival as needed. SQLite frees pages for
reuse but does not shrink the database file without `VACUUM`; PostgreSQL
`pg_database_size` may not shrink until `VACUUM`/autovacuum. The M13 deletion
tests showed row counts decreasing while file/database-size readouts stayed flat
for these reasons.

## 3. Disk-full behavior (verified)

Tested on a 12 MiB tmpfs with the real M13 server and SQLite DB
(`m13_disk_full.sh` / `m13_disk_full.py`):

- Filling the filesystem to ENOSPC: state-changing API write fails cleanly (no
  fabricated success; HTTP failure), server process remains alive and `/healthz`
  still responds; freeing space allows the write to succeed again.
- Backup creation on a tiny backup filesystem: fails cleanly with HTTP 500,
  records the backup row as `failed` honestly, leaves no partial
  `.snapshot-*`/`.h2mpbak` archives; successful create/verify works after space
  is restored.
- After freeing space and restarting the server, SQLite
  `PRAGMA integrity_check` returns `ok`.

Operational guidance: alert on low disk (in-app alert rules include low-disk),
reserve space for DB/WAL growth and backup temp snapshots, avoid backups on a
separate tiny filesystem, and keep audit/usage growth in capacity planning.
Under exhaustion, DB-dependent auth/session writes may surface as 401/500;
the system fails closed rather than serving unauthenticated state.

## 4. Logs and diagnostics

- Application logs go to journald and a bounded in-memory ring (max 5000
  entries, default 500) exposed via `/api/v1/system/logs`; redacted by
  construction. Configure journald rotation externally (system defaults).
- Diagnostics/log responses are bounded and redacted; canary tests verify no
  secrets in logs/audit/exports/backups.
- Audit is separate from operational logs and is append-only/hash-chained.
