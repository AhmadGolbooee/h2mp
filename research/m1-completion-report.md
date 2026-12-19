# H2MP — M1 Completion Report (Domain Model & Persistence)

- **Status:** M1 IMPLEMENTATION COMPLETE within authorized scope; **`go test -race` NOT VERIFIED** locally (no C compiler); PostgreSQL production packaging/TLS/role/PITR and M2+ functionality are explicitly out of M1 scope. **M2 NOT STARTED; awaiting explicit user approval.**
- **Date:** 2026-12-20
- **Authorization:** User-approved M1 execution only (`M1 — Domain Model & Persistence`), following accepted M0.
- **Workspace:** `D:\Project\hy`; product root `implementation/`; evidence under `research/m1-evidence/`.
- **Baseline:** M0 implementation (commit `0548e7b3058c1648e6b6a34de2296b3eb09cae3a`), Phase 3 architecture / Phase 4 validation / Phase 5 planning docs.

## 1. Exact implemented scope

Implemented M1 only per `architecture/implementation/milestone-plan.md` M1, `component-strategy.md` C02–C05, `gate-matrix.md` G-B05/G-B13/G-B14/G-C08/G-C09, `data-model.md`, `testing-strategy.md` and `security-implementation-plan.md` (M1 items):

- **Shared domain model (`internal/domain`):** UUIDv7 IDs/generator/time decode; typed `ProblemCode`/`Error`; fixed-width UTC timestamp formatting/parsing; validators (username, tenant slug, instance name, unit name, POSIX path, SHA-256 digest, byte sizes, time ranges, port ranges, JSON objects); `TenantScope`; redacted `Secret`; core entities (`Installation`, `Tenant`, `Administrator`, `AdminSession`, `Role`, `Permission`, `RoleBinding`, `APIKey`, `IdempotencyRecord`, `OperationTask`, `AgentAssignment`, `TrafficUsageEvent`, `TrafficUsageBucket`, `AuditEvent`/`AuditAppend`); state machines for operation tasks, credentials, backups, restores; quota window calculations (daily/weekly/monthly/total, UTC, month-end clamps); deterministic audit hash computation with canonical metadata JSON.
- **Crypto foundation (`internal/crypto`):** master-key custody (32-byte key, `SaveMasterKeyFile`/`GenerateMasterKeyFile`/`LoadMasterKeyFile`, `0600`/`0700` POSIX enforcement, symlink/non-regular rejection, redaction); AES-256-GCM envelope encryption with per-record random DEK/nonces and AAD binding; fail-closed decryption; master-key rewrap preserving payload ciphertext/nonce; constant-time keyed HMAC-SHA-256 helpers.
- **Persistence contracts (`internal/store`):** dialect-neutral `Store` and repository interfaces (`Installation`, `Tenant`, `Administrator`, `Role/Permission/RoleBinding`, `AdminSession`, `APIKey`, `Idempotency`, `Audit`, `OperationTask`, `AgentAssignment`, `Usage`); `WithTx`, migrate/schema-version, error mapping, usage outcomes/totals.
- **Migrations (`internal/store/migrations`):** embedded SQLite/PostgreSQL migration files (4 versions each, 42 tables each + ledger), statement delimiter for triggers/functions, SHA-256 checksums, parity validation, transactional runner, schema-migration ledger, checksum tamper/newer-schema refusal, failed-migration rollback, PostgreSQL advisory lock.
- **SQLite adapter (`internal/store/sqlite`):** WAL/FULL/foreign_keys/busy_timeout/immediate transaction DSN, private DB dir/file creation and symlink rejection, repository implementations, transactional usage ingest/dedupe/conflict/bucket rollup, append-only audit triggers/hash chain, task claim `UPDATE … RETURNING`, lease reclaim/transitions, `VACUUM INTO` online backup, integrity check, PRAGMA inspection.
- **PostgreSQL adapter (`internal/store/postgres`):** `pgx/v5/stdlib` `database/sql` adapter, repository implementations with `$n` placeholders/JSONB casts, task claim `FOR UPDATE SKIP LOCKED`, transactional usage dedupe, transaction-scoped advisory lock for audit chain append, append-only trigger/function, migration runner, lock timeout/blocking behavior; `roles.sql` least-privilege role template (no default password).
- **Shared/test coverage:** SQLite and PostgreSQL contract suite (`internal/store/storetest`), migration tests, SQLite backup/locking/PRAGMA tests, PostgreSQL schema-isolated tests/migration/lock tests, domain/crypto tests, static dependency/import allowlist/secret/provenance/M1-layout constraints.
- **Documentation/CI:** `docs/persistence.md` (G-B13/G-B05/G-B14 decisions), updated development/provenance/threat-model docs, migrations README, CI template with PostgreSQL service, static-check scripts include M1 layout.

**Explicitly NOT implemented (M2+):** HTTP/API server, auth/session/Argon2id/TOTP/RBAC/API-key services, audit service/retention/jobs, operations engine/Agent/helper/authd/core integration, certificates/ACME/firewall/backup/update services, frontend, installer/systemd units, production deployment. Feature tables are skeleton schema only; no M2+ business logic.

## 2. Files created and modified

**Commits (see §11):**

- **Created (M1):** `internal/domain/{errors,ids,validation,identity,operations,accounting,audit,domain_m1_test}.go`; `internal/crypto/{masterkey,envelope,crypto_test}.go`; `internal/store/{store,errors}.go`; `internal/store/migrations/{migrations,runner,migrations_test}.go`; `internal/store/migrations/{sqlite,postgres}/000{1..4}_*.sql` (8 SQL files); `internal/store/sqlite/{sqlite,repositories,usage,sqlite_test}.go`; `internal/store/postgres/{postgres,repositories,usage,postgres_test}.go`, `roles.sql`; `internal/store/storetest/contract.go`; `docs/persistence.md`; `research/m1-evidence/{README.md,ci-local.log,local-tests-verbose.log,linux-vm-tests.log}`; `research/m1-completion-report.md`.
- **Modified (M0 files):** `go.mod`, `go.sum` (new), `internal/domain/domain.go`, `internal/store/doc.go`, `internal/testutil/repo_constraints_test.go`, `docs/development.md`, `docs/provenance-and-dependencies.md`, `docs/threat-model.md`, `migrations/README.md`, `ci/README.md`, `ci/m0-ci.yml.example`, `scripts/static-check.ps1`, `scripts/static-check.sh`, `research/progress.md`.
- **Unchanged:** existing Phase 1–5 architecture/validation/research docs, PoCs, research repositories; M0 CLI/version/config/logging/release implementation and M0 evidence logs (except `docs/development.md` etc. noted above). `dist/` build/test artifacts are gitignored.

## 3. Database schema and migration summary

Embedded migrations (`internal/store/migrations/{sqlite,postgres}`, same version/name sequence; dialect-specific checksums; 42 tables per dialect + `schema_migrations` ledger):

| Version | Name | Tables created |
|---:|---|---|
| 1 | `identity_audit` | `installation`, `control_planes`, `tenants`, `administrators`, `admin_sessions`, `roles`, `permissions`, `role_bindings`, `role_permissions`, `api_keys`, `idempotency_keys`, `audit_events` (+ SQLite UPDATE/DELETE triggers; PostgreSQL trigger function/trigger) |
| 2 | `servers_instances_ops` | `servers`, `server_agents`, `server_credentials`, `hysteria_core_versions`, `hysteria_instances`, `server_configurations`, `port_allocations`, `firewall_rules`, `operation_tasks`, `agent_assignments`, `scheduled_jobs` |
| 3 | `users_accounting` | `access_profiles`, `authentication_policies`, `users`, `user_credentials`, `client_devices`, `traffic_quotas`, `traffic_usage_events`, `traffic_usage_buckets`, `accounting_gaps`, `subscriptions`, `profile_instances` |
| 4 | `certs_backups_monitoring` | `dns_providers`, `domains`, `certificates`, `backups`, `restore_operations`, `monitoring_metrics`, `alerts`, `notification_channels` |

**Migration integrity/runner:** embedded file checksum SHA-256 stored in `schema_migrations`; checksum mismatch, unknown applied version, and schema newer than binary fail closed (`checksum_mismatch`, `schema_newer`); statements split by `-- h2mp:statement` so triggers/functions with semicolons execute as single statements; each migration and ledger insert run in one transaction (failed migration leaves no partial DDL or ledger row); PostgreSQL runner takes session advisory lock `727274001`; `Migrate(ctx, target)` supports fresh/target/latest and rerun no-op.

**Key constraints/indexes verified:** singleton installation; one active control plane per installation; unique tenant slug; unique admin username per tenant/email per tenant; unique permission code; unique role name per tenant and unique built-in template name; unique role bindings; unique session token hash; unique API key prefix/key hash; idempotency unique key tuple; operation task `(tenant_id, idempotency_key)` unique and one-active-task-per-target partial unique index; assignment `(operation_task_id, attempt)` unique; one active server configuration per instance partial unique; port range CHECKs; one active user credential per `(user_id,kind)` partial unique; unique lookup hash per tenant; active quota partial unique; usage event unique `(agent_id,agent_sequence)` and `(agent_id,event_id)` with non-negative byte CHECKs; bucket unique key; subscription token hash unique + one active subscription per user partial unique (schema choice); alert open-fingerprint partial unique; foreign keys and status CHECKs; append-only audit triggers.

**Documented implementation choices:** UUIDv7 stored as `TEXT` in both dialects (portable scanning; native PostgreSQL `uuid` deferred); SQLite timestamps fixed-width UTC `TEXT`; PostgreSQL `TIMESTAMPTZ`/`JSONB`/`BYTEA`; audit hash chain mandatory per tenant (nil tenant for installation-level) per ADR-015/G-B05 resolution; audit chain ordered by `(ts, id)`; SQLite `_txlock=immediate` so write transactions honor busy timeout; one active subscription per user. Details in `implementation/docs/persistence.md`.

## 4. SQLite and PostgreSQL validation results

### SQLite (Windows local + Linux test binary)

- **Contract suite:** `IdentityPersistenceAndTenantIsolation`, `OperationTasksClaimLeaseAndTransitions`, `UsageDedupeConcurrencyAndTotals`, `AuditAppendChainAndAppendOnly` — all PASS on Windows and Linux.
  - 8 workers claimed 20 tasks uniquely (20/20); expired lease reclaimed with attempt 2; status transitions enforced; terminal immutability; duplicate active target rejected and released after terminal; duplicate assignment attempt rejected.
  - Usage: applied 100/200 + 80/100 = 180/300; duplicate/conflict unchanged totals; 8 concurrent same-event inserts = 1 applied + 7 duplicate; 8 concurrent writers × 5 distinct events all applied with exact totals; negative bytes validation; tenant B isolated from tenant A; FK/CHECK/partial-index raw constraint checks rejected as expected.
  - Audit: chain linkage verified, separate tenant/installation chains, invalid metadata rejected, UPDATE/DELETE blocked by triggers, forged row detected as `checksum_mismatch`, outer transaction rollback removes audit append.
- **PRAGMAs/modes:** `journal_mode=wal`, `synchronous=2 (FULL)`, `foreign_keys=1`, busy timeout configured (15000); Linux POSIX test verified DB dir `0700`, DB/WAL/SHM files owner-only; Windows test skips POSIX mode check (documented).
- **Migrations:** fresh schema version 0 → 1 → 4, rerun no-op; checksum tamper `checksum_mismatch`; newer schema version 999 `schema_newer`; failed migration rolled back DDL and ledger (version remained 1).
- **Backup/locking:** `BackupTo` via `VACUUM INTO` during concurrent writes → backup integrity `ok`, FK check clean, consistent tenant rows; second writer waited for held write lock (~0.5 s release) and succeeded; short busy timeout returned `database is locked`.
- **Windows verbose run:** `TestSQLiteFilePermissionsOnPOSIX` SKIP (Windows); Linux binary executed it PASS.

### PostgreSQL (portable PostgreSQL 16.2 in WSL, Linux test binary)

- Server: `postgres (PostgreSQL) 16.2`; per-test temporary schema created/dropped; trust auth on loopback temporary cluster; test-only, not production deployment.
- **Contract suite:** all four subtests PASS against real PostgreSQL: identity/isolation/transaction rollback/constraints; task claim 20/20 via `FOR UPDATE SKIP LOCKED`, lease expiry reclaim/attempt 2, transitions; usage dedupe/conflicts/8 concurrent duplicate (1 applied/7 duplicate)/8 concurrent writers exact totals/tenant isolation/negative bucket CHECK; audit hash chain, triggers rejecting UPDATE/DELETE (`audit_events is append-only`), forged row `checksum_mismatch`, rollback; JSONB task result compared semantically.
- **Migrations:** fresh 0→1→4, rerun no-op, checksum tamper `checksum_mismatch`, newer schema `schema_newer`, failed migration rolled back DDL + ledger (version 1); advisory lock path executed.
- **Lock contention:** holder transaction `SELECT … FOR UPDATE`; contender with `lock_timeout=150ms` returned lock-timeout error; blocking contender with `lock_timeout=5s` completed after holder release and tenant row updated.
- **Local Windows note:** `go test ./internal/store/postgres` without `H2MP_TEST_POSTGRES_DSN` explicitly SKIPS (not failed); CI template provides PostgreSQL 16 service/DSN so CI runs them. Evidence for actual PostgreSQL execution is `research/m1-evidence/linux-vm-tests.log`.

## 5. Dependency changes and justification

- Added **`modernc.org/sqlite` v1.64.0** (BSD-3-Clause): pure-Go SQLite driver, supports `database/sql`, WAL/pragmas, no cgo/C compiler requirement, consistent with static `CGO_ENABLED=0` builds. Import restricted to `internal/store/sqlite/`.
- Added **`github.com/jackc/pgx/v5` v5.13.0** (MIT; `pgx/v5/stdlib`): maintained PostgreSQL `database/sql` driver supporting transactions, advisory locks, `FOR UPDATE SKIP LOCKED`. Import restricted to `internal/store/postgres/`.
- Transitive modules pinned in `go.mod`/`go.sum`: `github.com/dustin/go-humanize`, `github.com/google/uuid`, `github.com/jackc/pgpassfile`, `github.com/jackc/pgservicefile`, `github.com/jackc/puddle/v2`, `github.com/mattn/go-isatty`, `github.com/ncruces/go-strftime`, `github.com/remyoudompheng/bigfft`, `golang.org/x/sync`, `golang.org/x/sys`, `golang.org/x/text`, `modernc.org/libc`, `modernc.org/mathutil`, `modernc.org/memory`.
- No other dependency added. `internal/testutil/repo_constraints_test.go` enforces the module allowlist, restricts third-party imports to the matching adapter subtree, forbids `os/exec`/shell/network-server/cgo imports, and continues secret/provenance checks. `docs/provenance-and-dependencies.md` updated.

## 6. Build, test, and static-analysis results

Full logs: `research/m1-evidence/{ci-local.log,local-tests-verbose.log,linux-vm-tests.log}`.

| Command | Actual result |
|---|---|
| `gofmt -l .` | empty output, exit 0 — PASS |
| `go vet ./...` | exit 0 — PASS |
| `go test -count=1 ./...` (Windows) | all packages PASS (`cli`, `config`, `crypto`, `domain`, `logging`, `release`, `migrations`, `postgres` skipped w/o DSN, `sqlite`, `testutil`, `version`); exit 0 |
| `go test -count=1 -v ./internal/domain ./internal/crypto ./internal/store/migrations ./internal/store/sqlite ./internal/testutil` | all PASS; `TestSQLiteFilePermissionsOnPOSIX` SKIP on Windows (PASS on Linux binary) |
| Linux `sqlite.test` (WSL) | all SQLite tests PASS including POSIX permissions and backup/locking |
| Linux `crypto.test` (WSL) | all crypto tests PASS including POSIX mode/loose-permission rejection and envelope/rewrap |
| Linux `postgres.test` (WSL + PostgreSQL 16.2) | all PostgreSQL contract/migration/lock tests PASS |
| `go test -race ./...` | **NOT VERIFIED** — `cgo: C compiler "gcc" not found` (Windows host and WSL lack gcc); CI Linux template runs race with gcc |
| `scripts/static-check.ps1` | M0/M1 layout/constraints/secret/provenance tests PASS |
| `scripts/ci.ps1` | `CI: PASS` (exit 0; race explicitly NOT VERIFIED; M0 regression build/manifest/acceptance PASS) |
| `scripts/build.ps1` | M0 placeholder Windows + Linux build and placeholder manifest verify still PASS |

## 7. Gate-by-gate status

| Gate | Requirement | Implementation status | Tests performed / evidence | Status | Remaining limitations / dependencies |
|---|---|---|---|---|---|
| **G-B13** | Persistence design freeze: full schema, migration rules, SQLite pragmas/single-writer, dialect mapping | Implemented/documented: `docs/persistence.md`, 4 migrations × 2 dialects, 42 tables each, repository contracts/adapters | Dual-dialect contract suite, migration lifecycle, checksum/newer/failed rollback, SQLite pragmas/modes/locks/backup, PG lock/locks; `ci-local.log`, `local-tests-verbose.log`, `linux-vm-tests.log` | **PASS** (M1 design freeze + M1 tests) | M2+/feature-specific repository integration tests continue per milestone; PostgreSQL production packaging/TLS/PITR remain M12/M13 |
| **G-B05** | Audit append-only/hash-chain decision for SQLite & PostgreSQL; tamper detection, UPDATE/DELETE rejection | Implemented decision + schema triggers + per-tenant/installation hash chain + `VerifyChain`; PG role template prepared | Audit contract tests both engines: append chain, tamper/forged detection, UPDATE/DELETE rejected, rollback, cross-tenant; `linux-vm-tests.log`, `local-tests-verbose.log` | **PARTIAL** (M1 foundation/tests PASS; full gate not closed) | M2 audit service/query/retention/hash-chain verification job and least-privilege role privilege execution tests still required; do not mark M2 complete prematurely |
| **G-B14** | Master-key custody/escrow and key file location decision + fail-closed tests | Decision recorded in `docs/persistence.md` (local `/var/lib/h2mp/master.key`, 32 bytes, `0600`/`0700`, offline escrow); crypto implemented | Crypto tests: missing/wrong-size/non-regular key fail, POSIX `0600`/`0700` and loose-permission rejection (Linux), generation/save/load, redaction, rewrap/rotation; `linux-vm-tests.log` | **PARTIAL** (M1 decision + crypto tests PASS) | CP startup master-key load fail-closed integration, DB secret-store integration, escrow/rotation runbook/bootstrap (M2/M3/M11) not built; DB/backup canary integration pending |
| **G-C08** | Complete schema and dual-dialect migration parity | Full data-model table schema created on both engines (42 tables each) + ledger; migrations parity/checksum/rollback | `TestEmbeddedMigrationParityAndChecksums`, fresh/upgrade/rerun/checksum/newer/failure both engines; contract suite covers core tables/constraints/partial indexes/FKs/tenant scope; raw CHECK/FK/partial index tests | **PARTIAL** (M1 schema/migration parity PASS) | Feature-specific repository tests for all later-module tables, full CRUD/integration, M2 auth/audit service tests, production PG role/TLS/PITR not yet done |
| **G-C09** | Audit append-only and hash-chain tamper detection both engines | Schema triggers/hash chain + `Append`/`VerifyChain` + SQLite triggers; PG trigger function; role SQL prepared | Both engines: UPDATE/DELETE rejected, forged row detected, chain verification/rollback isolation PASS | **PARTIAL** (triggers/chain tests PASS) | Least-privilege role privilege test (actual role, not superuser) and M2 audit service/retention/job tests pending; role template not executed |
| **G-C12** | Envelope encryption/rotation integrated with real CP DB | Crypto primitives implemented; not yet integrated into DB secret fields/repositories | Crypto unit tests only (wrong key/AAD/tamper/rewrap) | **NOT STARTED for DB integration** (do not close) | M2 secret-store integration and M11 backup/DR tests required |
| **G-C15** | Secret redaction/canary across full product | Only logger/config/crypto redaction helpers tested; full product not built | Unit canary redaction tests; static secret scan | **NOT STARTED for full product** (do not close) | M2+ product surface/canary scan tests required |
| Other B/C gates (G-B01..B04, B06..B12, B15..B24; C01..C07, C10..C11, C13..C19) | Future milestones | Not implemented in M1 | — | **NOT APPLICABLE / OPEN** | Do not close prematurely |

## 8. Security review

- **SQL injection prevention:** all runtime SQL in adapters uses bound parameters (`?` SQLite, `$n` PostgreSQL); no user input concatenated into SQL. Migration SQL is embedded/trusted; SQLite `VACUUM INTO` escapes single quotes and rejects NUL in destination; identifiers/schema names in PG tests are generated hex, not user input.
- **Transaction boundaries:** multi-step invariants use transactions: usage event + bucket update atomic; audit append + ledger? audit append chain read/insert inside transaction with PG advisory lock/SQLite immediate tx; task status transitions check/update in tx with optimistic status predicate; repository `WithTx` rollback verified.
- **Migration integrity:** embedded checksums, newer-schema refusal, unknown-version refusal, transactional DDL+ledger rollback verified; PG advisory lock prevents concurrent migrators; SQLite immediate tx serializes writes.
- **Secret storage/key handling:** envelope AES-256-GCM with random DEK/nonces, AAD binding, versioned blob, authenticated decrypt; wrong key/AAD/tamper/truncation/unsupported version fail closed without partial plaintext; master key `0600`/dir `0700` on POSIX, loose permissions rejected on Linux, missing/wrong-size/non-regular fail closed, key redacted in formatting/JSON; rewrap preserves payload ciphertext; no master key in ciphertext; keyed HMAC verification constant-time. No production keys/credentials used.
- **Database permissions/safe initialization:** SQLite creates/rejects symlink/non-regular DB path, tightens dir `0700`/file `0600` on POSIX; avoids world-readable DB/WAL; WAL/FULL/FK/busy timeout/immediate tx configured; PG role template prepared without embedded default password.
- **Audit integrity:** append-only triggers SQLite/PostgreSQL; per-tenant/installation hash chain; forged row detection; UPDATE/DELETE tested rejected; no cascade FKs on audit. Installed PG app role template revokes UPDATE/DELETE on audit (not runtime-tested).
- **Constraint/tenant isolation:** validated repository scoping returns not found across tenants; FK/CHECK/partial unique constraints tested; transaction rollback tested.
- **Static constraints:** allowlisted modules only; third-party imports restricted to adapter packages; no `os/exec`, shell patterns, `os/signal`, `syscall`, cgo, network server packages; secret-pattern scan and provenance scan clean.
- **Unresolved/security notes:** (1) not all tenant-owned tables have composite `(tenant_id, id)` FKs; service-layer/repository checks enforce tenant scope and M2 must test cross-tenant references; (2) audit chain order relies on monotonic `(ts,id)` timestamps; M2 must use injected clock/order and consider monotonic sequence; (3) SQLite has no role-level privileges — triggers + app discipline + hash chain are enforcement; (4) PG least-privilege role template is not executed/tested in M1; (5) Argon2id password hashing/keyed token use in auth not implemented yet; (6) race detector not run locally. None is a Critical unfixed defect in M1 implementation, but items 1–6 must be addressed at M2/M11 gates.

## 9. Known limitations and NOT VERIFIED items

- **NOT VERIFIED:** `go test -race ./...` — no C compiler (`gcc`) on Windows host or WSL; tests were not instrumented with race detector. Required on Linux CI with gcc before M1 final acceptance/M2.
- **NOT VERIFIED locally:** POSIX shell scripts (`scripts/ci.sh`) and Makefile not executed (no Go in WSL shell); PowerShell gates executed; Linux test binaries executed directly in WSL.
- **PostgreSQL production profile:** portable PostgreSQL 16.2 trust-auth test cluster only; no distro package, least-privilege role execution, TLS, SCRAM/password, backup/PITR, crash recovery drill, or performance benchmark (M12/M13 per plan).
- **Windows POSIX modes:** SQLite/crypto POSIX permission tests skip on Windows; Linux test binaries verified mode enforcement separately.
- **M1 scope limits:** Argon2id password hashing, secret-store repository integration, auth/session/audit service/API, job retention, all feature CRUD, composite tenant FKs, full audit role test, backup encryption workflow are not implemented in M1.
- **SQLite** is single-host single-process only; busy timeout tested; no multi-process filesystem/network FS tests; short timeout test uses a pragma override.

## 10. Deviations from architecture or ADRs

- **No ADR/architecture decision changed.** No ADR silently modified; no M2+ functionality implemented.
- Implementation choices within approved architecture:
  - UUIDv7 stored as `TEXT` in both dialects instead of native PostgreSQL `uuid` (documented; portability/scanning; repository contract unchanged).
  - G-B05 ambiguity resolved in favor of ADR-015: per-tenant/installation audit hash chain mandatory; SQLite triggers + PG trigger/role template.
  - Subscription schema choice: one active subscription per user (partial unique), per data-model option text.
  - SQLite DSN includes `_txlock=immediate` to make busy timeout effective for write transactions (reliability fix validated by concurrency tests).
  - G-B14 baseline key path `/var/lib/h2mp/master.key` (documented decision; installer integration M3).
  - Added `roles.sql` template and updated CI template with PostgreSQL service (preparation only; no deployment).

## 11. Git baseline and commit references

- Workspace root `D:\Project\hy` initialized as Git repository in M1 before changes; `.git/info/exclude` excludes `repositories/` nested research clones (their history unchanged); `implementation/dist/` gitignored.
- **M0 baseline commit:** `0548e7b3058c1648e6b6a34de2296b3eb09cae3a` — `M0 baseline: foundation and engineering skeleton` (148 files, M0 implementation + Phase 1–5 docs/evidence).
- **M1 code commits:**
  - `153fffa` — `M1: add domain model and crypto foundation` (domain model + crypto + tests, `go.mod`/`go.sum`)
  - `f6416f8` — `M1: add migrations and SQLite/PostgreSQL persistence adapters` (42-table dual-dialect schema/migrations/runner, contracts/adapters/contract suite, persistence docs/roles template)
  - `5c42522` — `M1: update docs, CI template and repository constraints` (allowlist/M1 constraints, docs, CI template)
- **M1 docs/evidence commit:** created after the three code commits; contains `research/m1-completion-report.md`, `research/m1-evidence/*`, updated `research/progress.md` (see `git log --oneline`; HEAD). No commits rewritten or discarded.

## 12. M2 dependencies and readiness

- **M2 NOT STARTED.** M1 provides the persistence/domain foundation M2 consumes (repositories, transactional primitives, migrations, audit chain foundation, crypto envelope/keyed HMAC, UUIDv7/error/validation).
- **Before/during M2:**
  - Close/complete **G-B05** M2 audit service tests (append/list/verify/retention, PG least-privilege role test).
  - Decide/record **G-B18** trusted proxy defaults and **G-B19** retention defaults before API middleware/retention implementation.
  - Implement Argon2id password hashing + keyed token helpers in `internal/crypto` (M2 auth) and secret-store repository integration (G-C12) where needed.
  - Implement identity/session/role/permission/API-key/TOTP/audit application services and API framework over existing repositories; do not alter schema without new forward migration (0005+), and add tests for cross-tenant/composite reference checks noted in §8.
  - Resolve/record M1 limitations: race detector run on Linux CI with gcc; run PostgreSQL CI service tests; test PG role template; POSIX shell CI execution.
  - Keep M1 repositories/schema contracts compatible for SQLite Mode A and PostgreSQL Mode B; no new datastore/broker.
- Explicit user approval required before starting M2; **do not claim release readiness** (Release Readiness remains NOT READY; Mode A release requires M0–M11 + G-D01; MCPR M0–M13 + G-D02–G-D12).

## Final stop state

M1 implementation and evidence are complete within authorized scope; M1 limitations/NOT VERIFIED items are recorded above; **M2 is NOT STARTED**; stop and await explicit user approval.
