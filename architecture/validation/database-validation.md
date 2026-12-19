# Phase 4 — Database Validation: SQLite WAL and PostgreSQL (WP7)

- **Status:** COMPLETE (2026-12-19). Both persistence modes validated on isolated schema subsets, migrations, constraints, concurrency, locking, backup consistency, and recovery.
- **PoC sources:** `validation-poc/wp7_database/sqlite_poc.py` (Windows Python 3.12, SQLite 3.49.1) and `validation-poc/wp7_database/postgres_poc.py` (WSL2, portable PostgreSQL 16.2, psycopg 3.3.10).
- **Evidence:** `validation-poc/results/wp7_sqlite_results.json`, `validation-poc/results/wp7_postgres_results.json`, `validation-poc/results/wp7_postgres_run.log`.
- **Scope:** representative tables from `data-model.md` — `servers`, `traffic_usage_events` (dedupe constraints), `traffic_usage_buckets`, `operation_tasks` (leases + partial unique active task per target), `schema_migrations` (version + checksum), plus backup/recovery checks.
- **Not validated:** the complete ~30-table schema, every partial unique index, tenant/RLS policies, PostgreSQL partitioning/BRIN indexes, Go SQL drivers, TLS DB connections, production PostgreSQL packaging/service setup, or large-scale performance.

## 1. SQLite WAL results (`sqlite_poc.py`)

| Area | Observed | Verdict |
|---|---|---|
| Pragmas | `journal_mode=wal`, `synchronous=2` (FULL), `foreign_keys=1`; compile options include FTS3/4/5, `THREADSAFE=1`, `MAX_VARIABLE_NUMBER=32766` | Passed |
| Migrations | v1 applied `[1]`; v2 applied `[1,2]`; rerun no-op `[1,2]`; checksummed migrations; newer schema rejected: `database schema version 2 is newer than binary supports (1)` | Passed |
| Transaction atomicity | Insert with negative bucket bytes failed `CHECK constraint failed: tx_bytes >= 0`; event count before/after `0/0`; rolled back | Passed |
| Constraints | Negative bytes rejected; bad task status rejected; duplicate active task same target rejected by partial unique index; FK to missing server rejected | Passed |
| Concurrent job claim (8 workers, 20 tasks) | Claimed 20/20, unique 20, missing 0, duplicates 0 | Passed |
| Lease expiry reclaim | Expired task reclaimed with attempt 2 | Passed |
| Concurrent same event (8 workers) | 1 `applied`, 7 `duplicate`; events `n=1, tx=111, rx=222`; bucket `111/222` | Passed |
| Lock contention | Second writer waited while first held write lock ~0.8 s: succeeded after **869.3 ms**; short-timeout attempt returned `database is locked` after **284.2 ms** | Observed; `busy_timeout` and short transactions required |
| Online backup consistency | SQLite backup API during concurrent writes: backup events 23, buckets 2, `integrity_check=ok`, bucket/event mismatches 0; background writer errors none | Passed |
| Corruption detection | Corrupted DB failed with `database disk image is malformed` | Passed |

## 2. PostgreSQL results (`postgres_poc.py`)

| Area | Observed | Verdict |
|---|---|---|
| Server | PostgreSQL 16.2 on x86_64-pc-linux-gnu (portable binaries in WSL, loopback only) | Info |
| Isolation/version | `transaction_isolation=read committed`, `server_version_num=160002` | Info |
| Migrations | v1 `[1]`; v2 `[1,2]`; rerun `[1,2]`; checksum tamper rejected `migration checksum mismatch for version 1`; newer schema v2 vs binary v1 rejected | Passed |
| Transaction atomicity | Negative bucket insert failed check constraint; event count before/after `0/0`; rolled back | Passed |
| Constraints | `CheckViolation` negative bytes; `CheckViolation` bad status; `UniqueViolation` duplicate active task via `one_active_task_per_target`; `ForeignKeyViolation` missing tenant FK | Passed |
| Concurrent job claim via `FOR UPDATE SKIP LOCKED` (8 workers, 20 tasks) | Claimed 20/20, unique 20, missing 0, duplicates 0 | Passed |
| Lease expiry reclaim | Expired task reclaimed (`reclaimed_id=1`) | Passed |
| Partial unique release after terminal | Completed task 1 on target `i0`; new task 23 allowed for same target after terminal | Passed |
| Concurrent same event (8 workers) | 1 `applied`, 7 `duplicate`; events count 1, tx 111, rx 222; bucket 111/222 | Passed |
| Row lock contention | `SELECT ... FOR UPDATE NOWAIT` / lock timeout failed `LockNotAvailable: canceling statement due to lock timeout` at **203.3 ms**; blocking writer waiting on row updated after **795.2 ms** | Passed |
| Consistent logical backup/restore under `REPEATABLE READ` | 60 source events, 2 buckets, no writer errors; restored 60 events, 2 buckets; source and restored tx sums equal **170/170**; bucket/event mismatches 0 | Passed |
| Crash recovery | Immediate stop (`pg_ctl -m immediate`) then restart: marker `("crash-marker", 77, 88)` preserved; recovery log shows "database system was not properly shut down; automatic recovery in progress", redo start/done, "database system is ready to accept connections" | Passed |

## 3. Conclusions

1. **Both engines enforce the same logical invariants** used by the architecture: versioned checksummed migrations, transactional event insert + bucket update, unique `(agent_id, agent_sequence)` / `(agent_id, event_id)` dedupe, check constraints, foreign keys, and a partial unique index ensuring one active operation task per target.
2. **Dialect-specific job claiming is sound.** SQLite's atomic conditional update/transaction and PostgreSQL's `FOR UPDATE SKIP LOCKED` both claimed 20 tasks across 8 workers with no duplicates or omissions; expired leases were reclaimable in both.
3. **SQLite single-writer contention is observable and must be designed for.** Writers waited ~869 ms and short timeouts returned `database is locked`; Mode A must keep transactions short, set `busy_timeout`, avoid long read-modify-write transactions, and never share the SQLite file across hosts/processes beyond the single CP process policy.
4. **PostgreSQL row locks/timeouts behave as required for leases and per-target locking.** `lock_timeout`/`NOWAIT` yields `LockNotAvailable`; blocking writers proceed after wait. Lease and target-lock queries must use explicit timeouts and retry/backoff.
5. **Backup and crash recovery are credible.** SQLite online backup API produced an integrity-checked consistent copy during concurrent writes; PostgreSQL logical export under `REPEATABLE READ` restored with matching aggregate totals and zero mismatches; immediate-stop crash recovery preserved committed rows. Backup encryption/wrapping is separately validated in WP8; production backup orchestration must still be built.
6. **Schema compatibility checks work.** Both engines reject a database schema newer than the binary and PostgreSQL rejects migration checksum tampering. Migration runner must be single-lease/serialized in Mode B.

## 4. Limitations

- PostgreSQL was **portable 16.2 binaries** extracted in WSL, initialized with `--auth=trust` on loopback, not a distro-packaged production service; no TLS, SCRAM/password role, or production tuning. Mode B production packaging remains an implementation/sysadmin requirement.
- SQLite tests used Python `sqlite3` (3.49.1), not the Go driver/cgo or pure-Go SQLite implementation; driver behavior (busy timeout, transaction modes, DSN pragmas) must be tested in Go.
- Schema is a representative subset; not all tables, FKs, composite tenant constraints, partial indexes, RLS policies, partitioning, BRIN indexes, or retention jobs were tested.
- No multi-process SQLite test, no network filesystem test, no large-data volume/latency benchmark, no disk-full test.
- Backup tests cover DB-level consistency, not the full encrypted backup/restore workflow (WP8); PostgreSQL physical backup/PITR (WAL archiving) was not tested.
- Crash recovery tested committed data preservation, not failure during migration or half-applied DDL.

## 5. Implementation gates

- Go SQLite/PostgreSQL adapters with identical repository contract tests; DSN pragmas (`WAL`, `synchronous=FULL`, `foreign_keys=ON`, `busy_timeout`); single migration lease.
- Full schema migrations on both engines with checksum verification, newer-schema refusal, and pre-migration backup.
- Dialect-specific claim/lease/target-lock queries with timeout/retry tests under concurrency.
- Production PostgreSQL packaging, least-privilege role, password/TLS, and backup/PITR procedure; SQLite file permissions `0700` dir / `0600` DB.
- Optional later: PostgreSQL RLS/partitioning performance tests before scale claims.
