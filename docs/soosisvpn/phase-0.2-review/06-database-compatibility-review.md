# 06 — Database and Platform Compatibility Review

**Area status: `NOT READY`**

## 1. Verified existing SQLite/PostgreSQL architecture

| Source | Verified behavior / limitation | Classification |
|---|---|---|
| `implementation/docs/persistence.md:8-20` | Single logical model/two adapters: UUIDv7 IDs as `TEXT` in both; UTC timestamps (SQLite fixed-width `TEXT`, PostgreSQL `TIMESTAMPTZ`); JSON (`TEXT` SQLite / `JSONB` PG); booleans (`INTEGER 0/1` / `BOOLEAN`); ciphertext (`BLOB`/`BYTEA`); tenant-scoped queries; migration rules. | Verified existing capability |
| `implementation/internal/store/migrations/migrations.go:41-109` | Embedded `NNNN_name.sql` migrations; versions contiguous from 1; SQLite/PostgreSQL names must match; checksum SHA-256 of raw file; `-- h2mp:statement` statement delimiter. | Verified existing capability |
| `implementation/internal/store/migrations/runner.go:30-197` | Forward-only migration runner; checksum tamper/newer schema fail closed; each migration transaction with ledger row; PostgreSQL session advisory lock; SQLite `BEGIN IMMEDIATE`/WAL serialization. | Verified existing capability |
| `implementation/internal/store/migrations/migrations_test.go:11-33` | Parity test currently expects 17 migrations/names and non-empty statements; future migration must update expectations. | Verified existing test (not executed) |
| `implementation/internal/store/sqlite/sqlite.go:61-107,177-201` | SQLite WAL, synchronous FULL, foreign_keys=1, busy_timeout 15000, `_txlock=immediate`; `WithTx` transactional; single-process expectation documented (`docs/persistence.md:18`). | Verified existing behavior/limitation |
| `implementation/internal/store/postgres/postgres.go:55-134` | PostgreSQL Open/connection pool/WithTx default read committed; no retry helper; existing schema runner/advisory locks. | Verified existing behavior/limitation |
| `implementation/internal/store/postgres/accounting.go:384-389` | Existing `LockUser` uses `SELECT ... FOR UPDATE`. | Verified existing pattern |
| `implementation/internal/store/postgres/roles.sql:23-45` | Separate migration/app roles; app role DML only; audit_events UPDATE/DELETE revoked; `ALTER DEFAULT PRIVILEGES` grants DML on future tables created by migration role, but re-running roles.sql needed for audit revoke; production TLS/DSN operational prerequisite. | Verified existing capability/limitation |
| `implementation/internal/store/migrations/sqlite/0006_accounting_quota.sql`; `0013_native_subscription_formats.sql`; `0017_panel_subdomain_firewall_verification.sql` | Existing SQLite table-rebuild patterns (create new table, copy, drop, rename, recreate indexes) with Postgres equivalents; demonstrates workable approach but each rebuild needs exact FK/trigger/index parity. | Verified existing pattern |
| `implementation/scripts/pg-backup.sh`; `docs/backup-and-recovery.md:140-167` | PostgreSQL logical encrypted backup/verify/restore and PITR scripts exist; operational external client tools/prerequisites; SQLite backup `VACUUM INTO` + encrypted archive. | Verified existing capability/limitation |
| `implementation/internal/install/restore.go:118-269` | SQLite offline restore verifies SQLite integrity/schema/migrates; PostgreSQL restore via scripts; no live cutover claim. | Verified existing capability/limitation |

## 2. Proposed schema portability review

### 2.1 Problems/ambiguities requiring correction

1. **Complete dual-dialect DDL is not provided.**
   - Phase 0.1 `02-database-and-financial-design.md` provides a conceptual column list and constraints/indexes, not executable SQLite/PostgreSQL DDL. Several details are dialect-sensitive: column types, `CHECK` constraint rebuilds, partial unique indexes, FK `ON DELETE` actions, JSONB casts, generated/default values, trigger syntax, and table rebuild/FK ordering.
   - Need exact paired DDL for every new/changed table and exact migration ordering (especially SQLite FK/table rebuild toggles and Postgres constraint replacement).

2. **Quota subject/status CHECK changes require table rebuilds.**
   - Existing `traffic_quotas.subject_type CHECK (subject_type IN ('user','access_profile'))` and `subscriptions.status CHECK (status IN ('active','revoked'))` (migrations `0003`, `0006`, `0015`) must be rebuilt/changed to include `subscription` and new lifecycle states. SQLite requires table rebuild preserving rows/triggers/indexes; PostgreSQL requires constraint drop/add. Phase 0.1 mentions rebuilds but does not specify exact SQL/order/data migration.
   - Need exact rebuild DDL for both dialects and tests for existing rows/constraints/indexes/triggers.

3. **Nullable `subscription_id` in primary keys/indexes is a portability trap.**
   - `traffic_usage_buckets` currently has PK `(tenant_id,user_id,instance_id,bucket_start,granularity)` (`0003:141-151`); `online_sessions` PK `(tenant_id,instance_id,user_id)` (`0006:117-124`). Adding nullable `subscription_id` to a PK/unique key is not portable/safe: PostgreSQL PK columns are NOT NULL, SQLite NULL semantics/legacy uniqueness differ; NULL values can create duplicate/ambiguous uniqueness. Phase 0.1 mentions using empty-string legacy marker as an option but does not lock down exact design.
   - Need exact canonical key design (e.g. non-null `subscription_key TEXT NOT NULL DEFAULT ''` or separate legacy table/identity key) with unique/PK constraints, indexes, migration/backfill, and both dialect tests.

4. **Foreign-key delete actions and history retention are not fully specified.**
   - Existing FKs: `subscription_delivery_stats.subscription_id REFERENCES subscriptions(id)` (`0013:9`), `connection_reservations.subscription_id REFERENCES subscriptions(id)` (`0015:10`), usage events reference `users(id)` not subscriptions. Phase 0.1 proposes real subscription deletion with nullable `subscription_id` history and deleting/cascading ephemeral stats/reservations, but exact FK clauses (`ON DELETE SET NULL`/`CASCADE`/explicit delete) and SQLite FK rebuilds are not enumerated.
   - Need exact per-table delete behavior, including composite tenant consistency (existing schema uses simple FKs and service-layer tenant checks; documents `docs/persistence.md:69` note composite FKs are not everywhere), plus tests for delete on both dialects.

5. **Locking/concurrency behavior diverges SQLite vs PostgreSQL.**
   - SQLite immediate transactions serialize all writes; PostgreSQL read committed requires explicit `SELECT ... FOR UPDATE`/advisory locks and retry on deadlock/serialization failures (`postgres.go:110-134`, existing `LockUser` pattern). Phase 0.1 financial design adds per-customer advisory lock/stable lock order/retry recommendation, but no exact key derivation, repository method signatures, retry helper/backoff/error mapping, or transaction isolation choices.
   - Need concrete locking/retry contract + concurrency tests on both SQLite and real PostgreSQL; note PostgreSQL advisory lock hash collisions must be considered for critical locks (existing role/audit locks use integer keys/hashes; design should define collision-safe key scheme or row locks).

6. **`CHECK amount = subtotal - discount` / money overflow / JSON validity.**
   - Proposed `orders` check uses arithmetic equality; SQLite/PG integer behavior/overflow and future discounts need exact semantics; `discount_irr` zero v1 should be enforced server-side and/or check; monetary sums need overflow bounds (existing domain uses `SafeAddBytes` for bytes, not generic money helper). Need exact constraints/tests.
   - JSON fields (`product_snapshot`, settings/payload) need SQLite `json_valid`/PG `jsonb` validation or service validation; existing migrations/repos vary. Need parity tests.

7. **Append-only ledger triggers/role grants.**
   - Existing audit append-only uses SQLite triggers and PostgreSQL trigger function + revoked grants (`0001:198-206`, `0005`, `0012`, `roles.sql`). Proposed ledger append-only must mirror both: SQLite `BEFORE UPDATE/DELETE` triggers, PostgreSQL trigger function + runtime role revoke; `roles.sql` re-run/grants after new tables must be verified. Phase 0.1 mentions append-only triggers/role revoke conceptually, no exact SQL.
   - Need exact triggers/functions/role revoke/grant statements and tests for both dialects, including test DB role behavior.

8. **Migration ordering/rollback/backup compatibility not exact.**
   - Need exact order: schema migration(s), data backfill, legacy authd/agent/state transition, bot/commerce migrations; forward-only means no down migration; old binary refuses newer schema (`ProblemSchemaNewer`), recovery via pre-upgrade backup/offline restore (`install/restore.go`). Phase 0.1 describes high-level but not concrete migration file plan/checksums/parity update/upgrade/restore tests.
   - Existing backup manifest carries schema/platform version; restore workspace/offline restore migrates forward; PostgreSQL scripts expect schema checks; test plan needed for both.
   - Need note `migrations_test.go` name/count expectations and `ValidateParity` must be updated in implementation.

9. **SQLite single-process and backup/restore assumptions.**
   - Existing docs state single CP process per SQLite DB (`docs/persistence.md:18`). Bot via socket preserves this; any design that opens DB elsewhere would violate it. Backup/restore of SQLite DB must include all new tables/triggers and preserve schema/integrity; receipt images/support files intentionally absent (Telegram only). Need concrete backup/restore tests for both SQLite and PostgreSQL.
   - PostgreSQL least-privilege role: new tables created by migration role get default DML grants if default privileges set; `audit_events` revoke is specific; new append-only ledger role revokes must be added/re-run. Verify on real PG role profile.

10. **Testing/parity gaps.**
   - Existing migration parity test checks names/checksums/statement presence, not execution parity of new DDL. Shared store contract tests exist for existing modules (`internal/store/storetest`), but no commerce/multi-subscription contracts. Need new shared contracts on SQLite and PostgreSQL (including lock contention/deadlock/retry, FK delete behavior, partial unique indexes, NULL legacy keys, append-only triggers/role restrictions, migration v17→latest and backup/restore).

## 3. Required corrections / evidence

- Normative dual-dialect DDL + backfill/ordering for all new/changed tables, constraints, indexes, FKs, triggers/functions, role grants.
- Exact resolution of nullable-subscription-key PK/unique design and quota/status CHECK rebuilds.
- Exact PostgreSQL locking/advisory key/retry contract and SQLite serialization semantics.
- Exact migration/upgrade/restore/backup tests for SQLite and real PostgreSQL; update `migrations_test.go` parity expectations.
- Verify runtime role grants/default privileges/append-only ledger revokes for new tables.
- Evidence: fresh install, v17→latest migration with seeded legacy data, checksum tamper/newer-schema failures, failed migration rollback, SQLite/PostgreSQL contract suites, backup/restore/PITR, app/API tests. **None executed in this review.**

## 4. Conclusion

**Area status: `NOT READY`.** The existing dual-dialect/migration infrastructure is mature and reusable, but the Phase 0.1 proposal is not yet an executable, dialect-exact schema/migration specification. Nullable-key/PK semantics, constraint rebuilds, FK delete actions, PostgreSQL locks/retries and role grants, and parity tests remain critical gaps.
