# Persistence Design Freeze (M1 — G-B13 / G-B05 / G-B14)

- **Status:** M1 implementation documentation (2026-12-20). Applies to Mode A SQLite and Mode B PostgreSQL adapters.
- **Scope:** domain model, schema, migrations, repository contracts, audit chain, master-key custody and secret primitives. No M2+ service/API behavior is implemented here.

## 1. Persistence decisions frozen in M1

### G-B13 — Persistence design and dialect mapping

- **Single logical model, two adapters:** `internal/store` defines dialect-neutral repository interfaces (`Store`, `InstallationRepository`, `TenantRepository`, `AdministratorRepository`, `RoleRepository`, `AdminSessionRepository`, `APIKeyRepository`, `IdempotencyRepository`, `AuditRepository`, `OperationTaskRepository`, `AgentAssignmentRepository`, `UsageRepository`). All SQL lives in `internal/store/sqlite` and `internal/store/postgres`; no SQL in domain or command packages.
- **Identifiers:** UUIDv7 strings validated by `internal/domain` (`ID.Validate`); stored as `TEXT` in both dialects for portability and consistent scanning. This is a deliberate implementation choice; PostgreSQL native `uuid` may be considered later behind the same repository contract without changing the logical model.
- **Timestamps:** UTC everywhere. SQLite stores fixed-width `TEXT` (`2006-01-02T15:04:05.000000000Z`) so lexicographic/time order agree; PostgreSQL uses `TIMESTAMPTZ`. Go repositories convert to/from UTC.
- **JSON:** SQLite `TEXT` containing JSON objects/arrays; PostgreSQL `JSONB` with explicit `::jsonb` parameter casts. Repositories validate JSON where domain validation applies.
- **Booleans:** SQLite `INTEGER` `0/1` with `CHECK (col IN (0,1))`; PostgreSQL `BOOLEAN`.
- **Byte fields / ciphertext:** SQLite `BLOB`; PostgreSQL `BYTEA`.
- **Tenant scoping:** tenant-owned repository methods take `domain.TenantScope` and every query filters `tenant_id`; cross-tenant lookups return `domain.ProblemNotFound` (404 semantics at API layer). `Tenants` and `Installation` are installation-root repositories; `Roles`/`Permissions` include global templates where applicable. Audit supports nil scope for installation-level events (`tenant_id IS NULL`).
- **Migration rules:** embedded SQL files under `internal/store/migrations/{sqlite,postgres}`; filenames `NNNN_name.sql`; versions contiguous from 1 and names must match across dialects (parity test). Each file is split into individually executed statements by a line equal to `-- h2mp:statement` (preserves trigger/function semicolons). SHA-256 checksum of the raw file is stored in `schema_migrations`; startup/migration fails closed on checksum mismatch, unknown applied version, or database schema newer than the binary. Each migration runs in its own transaction; ledger insertion is in the same transaction, so failed migrations roll back DDL and ledger together. PostgreSQL migration runner takes a session advisory lock for single-migrator serialization.
- **SQLite pragmas / concurrency:** DSN applies `busy_timeout(15000)`, `journal_mode(WAL)`, `synchronous(FULL)`, `foreign_keys(1)`, and `_txlock=immediate` so write transactions acquire the write lock up front and honor busy timeout under concurrent writers (avoids deferred read→write upgrade `SQLITE_BUSY`). Single CP process per DB; no shared SQLite across hosts. DB directory `0700`, DB/WAL/SHM owner-only `0600` on POSIX (mode enforcement is a no-op on Windows); existing regular file required, symlink/dir rejected. Online backup uses `VACUUM INTO` to a `0600` destination.
- **PostgreSQL role preparation:** `internal/store/postgres/roles.sql` is a template for separate migration and application roles; application role has no DDL and no UPDATE/DELETE on `audit_events` (in addition to triggers). No default or embedded password; operator supplies credentials via environment/psql variables. Production packaging/TLS/PITR remains M12/M13 (C05 known limitation).
- **Constraint tests:** dual-dialect shared contract suite (`internal/store/storetest`) runs against SQLite and PostgreSQL (real server, schema-isolated) covering repositories, tenant isolation, transaction rollback, task claims/leases/transitions, usage dedupe/conflicts/concurrency/totals, audit chain/append-only/rollback, and migrations/checksum/newer/failure behavior. Adapter-specific tests cover SQLite pragmas/permissions/backup/lock waiting/short timeout and PostgreSQL lock timeout/blocking writer.

### G-B05 — Audit append-only and hash chain

- **Mandatory per-tenant hash chain** in baseline (resolves data-model "optional" ambiguity in favor of ADR-015):
  - Each event has `prev_hash` and `event_hash`; `event_hash = SHA-256` over length-prefixed canonical fields including `prev_hash`, `ts` (fixed UTC format), actor/resource/outcome, before/after hashes and canonicalized metadata JSON (keys sorted recursively). Empty `prev_hash` for the first event in a chain (per tenant, or installation-level when `tenant_id IS NULL`).
  - Append occurs in a transaction. PostgreSQL takes a transaction-scoped advisory lock keyed by the tenant/installation chain; SQLite serializes writes through `BEGIN IMMEDIATE`/WAL. `VerifyChain` recomputes the chain in `(ts, id)` order and reports `checksum_mismatch` on any break.
  - **Append-only enforcement:** SQLite triggers reject UPDATE/DELETE on `audit_events`; PostgreSQL trigger function rejects UPDATE/DELETE for every row; role template additionally removes UPDATE/DELETE privileges for the application role. SQLite has no role separation, so triggers + application discipline + hash-chain verification are the enforcement (documented limitation carried to M2/M11).
  - Audit has no cascade FKs to tenants/actors, so tenant/user purge does not delete audit history.

### G-B14 — Master-key custody and secret primitives

- **Baseline custody:** local `master.key` file at `/var/lib/h2mp/master.key` (`DefaultMasterKeyPath`), 32 bytes, owner-only `0600`, parent dir `0700`, generated on bootstrap/install (M3), never stored in DB/backups/logs. Offline escrow responsibility documented; `MasterKey` formatting/JSON redacts itself. Rotation uses envelope rewrap (below), so existing ciphertext does not need re-encryption in place.
- **Envelope encryption:** `internal/crypto.EnvelopeCipher`:
  - per-record random 32-byte DEK and 12-byte GCM nonces;
  - DEK wrapped with AES-256-GCM under the master key with AAD `h2mp:envelope:v1:dek`;
  - payload encrypted with AES-256-GCM under the DEK with caller-supplied record AAD (bind table/row/tenant/field);
  - versioned blob `1 || nonceWrap || wrappedDEK || noncePayload || ciphertext`; any malformed/truncated/wrong-version/wrong-key/wrong-AAD/tampered blob fails closed;
  - `Rewrap` validates/decrypts payload under old master and re-wraps DEK under new master while preserving payload nonce/ciphertext; old master fails after rewrap.
- **Keyed hash:** HMAC-SHA-256 helpers with constant-time verification for future session/API/subscription/enrollment tokens (M2+).
- **Not in M1:** Argon2id password hashing (M2 auth policy), full secret-store service/repository integration (M2), installer key custody/escrow automation (M3/M11). These are not claimed complete.

## 2. Schema/migration summary

Migration files (same versions/names in both dialects; SQLite/PostgreSQL checksums differ per file):

| Version | Name | Tables |
|---:|---|---|
| 1 | `identity_audit` | `installation`, `control_planes`, `tenants`, `administrators`, `admin_sessions`, `roles`, `permissions`, `role_bindings`, `role_permissions`, `api_keys`, `idempotency_keys`, `audit_events` (+ append-only triggers/function) |
| 2 | `servers_instances_ops` | `servers`, `server_agents`, `server_credentials`, `hysteria_core_versions`, `hysteria_instances`, `server_configurations`, `port_allocations`, `firewall_rules`, `operation_tasks`, `agent_assignments`, `scheduled_jobs` |
| 3 | `users_accounting` | `access_profiles`, `authentication_policies`, `users`, `user_credentials`, `client_devices`, `traffic_quotas`, `traffic_usage_events`, `traffic_usage_buckets`, `accounting_gaps`, `subscriptions`, `profile_instances` |
| 4 | `certs_backups_monitoring` | `dns_providers`, `domains`, `certificates`, `backups`, `restore_operations`, `monitoring_metrics`, `alerts`, `notification_channels` |

Ledger table `schema_migrations(version, name, checksum, applied_at)` is created by the runner with `CREATE TABLE IF NOT EXISTS`.

### Key constraints and indexes implemented

- Installation singleton unique index; control planes one active per installation (partial unique).
- Tenants unique slug; administrators unique `(tenant_id, username)`, unique email per tenant where non-null, status/version checks; sessions unique token hash; API keys unique prefix/key hash; roles unique per tenant and unique builtin template names where tenant null; permissions unique code; role bindings unique `(administrator_id, role_id)`; idempotency unique `(tenant_id, principal_id, endpoint_scope, key)`.
- Operation tasks: status/attempt/max_attempts checks; unique `(tenant_id, idempotency_key)` where non-null; **one active task per target** partial unique index (`status NOT IN terminal states`); assignment unique `(operation_task_id, attempt)`.
- Server configurations: unique `(instance_id, generation)`, **one active config per instance** partial unique; port ranges checks; firewall owner tag always `h2mp`.
- Users: unique `(tenant_id, username)`; credentials partial unique one active per `(user_id, kind)`; unique `(tenant_id, lookup_hash)`; quotas unique active per subject/period where enabled; usage events unique `(agent_id, agent_sequence)` and `(agent_id, event_id)`, non-negative bytes checks; usage buckets unique key; subscriptions unique token hash and partial unique active per user (schema choice: one active subscription per user, documented); alerts partial unique open fingerprint per tenant; audit triggers.
- Feature tables for later modules are created as skeleton persistence tables in M1 (per milestone plan); no M2+ service/API logic is implemented.

## 3. Known limitations (M1)

- PostgreSQL production packaging/TLS/role/backup/PITR and multi-version compatibility validation defer to M12/M13; M1 validates against PostgreSQL 16.2 portable server in WSL with trust auth.
- SQLite `-race` tests are not runnable on this host (no C compiler); see M1 completion report.
- Argon2id password hashing, secret-store repository integration, role seeding/RBAC service logic, API/CLI/UI are M2+.
- Full multi-tenant composite FKs are not added everywhere; repository signatures and service-layer checks enforce tenant scope (cross-tenant FK checks remain service responsibility; M2 tests must cover).
- PostgreSQL physical backup/PITR and crash-recovery drills are M12/M13; SQLite online backup is validated in M1.
- Audit chain ordering uses `(ts, id)`: callers supplying non-monotonic timestamps could make chain verification ordering surprising; application code should use the injected clock in order. M2 should enforce monotonic/canonical timestamps.

## 4. M2 persistence addendum (migration 0005)

- **Migration `0005_m2_identity_audit`** (both dialects):
  - `administrators.must_change_password` (+ `bootstrap_expires_at`) support first-login forced password change and one-time credential expiry.
  - `audit_events.chain_seq` (`INTEGER`/`BIGINT`) with partial unique indexes `uq_audit_events_tenant_chain_seq (tenant_id, chain_seq) WHERE tenant_id IS NOT NULL` and `uq_audit_events_global_chain_seq (chain_seq) WHERE tenant_id IS NULL`.
  - `admin_recovery_codes` (hashed single-use recovery codes) and `admin_totp_challenges` (hashed short-lived login challenges with attempt counters).
- **Existing-audit backfill:** because M1 `audit_events` is append-only via triggers, `0005` drops the append-only trigger(s), backfills `chain_seq` in `(ts, id)` order per tenant/installation chain, and recreates the M1 triggers in the same migration transaction. Upgrade tests on SQLite and PostgreSQL seed pre-M2 audit rows, migrate to v5, verify contiguous `chain_seq`, verify the chain, and confirm UPDATE/DELETE remain blocked.
- **Hash compatibility:** `ComputeAuditEventHash` is unchanged from M1 and does not include `chain_seq`; `VerifyChain` orders by `chain_seq` and checks contiguous sequence, `prev_hash`, and `event_hash`. New appends compute `chain_seq = last_seq + 1` inside the append transaction/chain lock.
- **Repository extensions:** `AdministratorRepository` recovery-code methods, `RoleRepository.ListAdministratorRoleIDs/ReplaceAdministratorRoles/CountRoleBindings`, `AdminSessionRepository` lookup/list/rotation/revoke-all, `ChallengeRepository`, `APIKeyRepository.List/MarkUsed`, and `AuditRepository.Query` with tenant-scoped keyset filters (`(ts, id)` descending). All are covered by the shared SQLite/PostgreSQL contract suite (`M2IdentityAndAuditContracts`).
- **Secret storage:** TOTP secrets are stored in the existing `administrators.totp_secret_ciphertext` BLOB/BYTEA using the M1 envelope format with AAD binding tenant/administrator/field. Rewrap is validated end-to-end in `TestTOTPSecretRewrapWithNewMasterKey`.
- **Retention defaults (G-B19):** exposed in `internal/config/retention.go` and `/api/v1/system/info`; purge jobs remain deferred to M11.
- **M2 limitations:** PostgreSQL least-privilege role runtime test with a non-owner application role remains to be run in production-profile validation (triggers are verified; role template unchanged from M1); SQLite remains single-process with triggers as append-only enforcement. See `docs/identity-api.md` for the service/API layer.

## 5. M7 persistence addendum (migration 0006)

- Forward-only `0006_accounting_quota` (same version/name in SQLite/PostgreSQL; 0001–0005 unchanged):
  - `traffic_quotas`: `limit_bytes` check relaxed to `>= 0` (SQLite table rebuild preserving rows/indexes; PostgreSQL constraint replacement) so zero quota is storable.
  - `traffic_usage_events`: `source` (default `core.traffic`) and `restart_id` columns; `(tenant_id,user_id,window_start)` and `(tenant_id,instance_id,window_start)` indexes.
  - `accounting_gaps`: `start_at`, `end_at`, `status` (`open|reconciled`), `gap_key` (partial unique per tenant where non-empty), `resolved_at`, `resolved_by`, `resolution`, `evidence_sha256`; status/attribution indexes. Gaps are never deleted.
  - New tables: `quota_reservations` (idempotency unique per tenant, source live/offline, status active/committed/released/held, amount/committed/released/held bytes, TTL/renew/resolve/evidence/version, user/status/expiry indexes), `usage_resets` (auditable admin reset markers), `agent_usage_checkpoints` (monotonic highest sequence per tenant/agent), `online_sessions` (Agent `/online` evidence), `offline_overruns`, `offline_conflicts`.
- Shared contract suite adds `M7AccountingQuotaContracts` (SQLite + PostgreSQL): zero quota, unique active period, versioned updates/disable, source/restart event insert + usage windows + bucket query, reset markers, reservation idempotency/sum/held/version conflict, gap idempotent key/open-affecting/evidence resolution/no delete, checkpoint monotonicity, online evidence, offline overrun/conflict idempotency.
- Upgrade/backup: SQLite and PostgreSQL tests migrate an M6 (v5) schema with existing quota rows to v6, verify preserved data/zero quota/new tables/rerun; SQLite `VACUUM INTO` backup restores schema v6 with integrity `ok`, preserved rows and M7 repository queries. SQLite online-backup format remains compatible with v6; PostgreSQL physical backup/PITR remains M12/M13.

## 6. M8 persistence addendum (migration 0007)

- **Forward-only `0007_subscription_version`** (same version/name in SQLite/PostgreSQL; migrations 0001-0006 unchanged byte-for-byte):
  - `subscriptions.updated_at` backfilled from `created_at` (SQLite adds a `NOT NULL` column with an epoch default then updates; PostgreSQL adds nullable, backfills, then sets `NOT NULL`).
  - `subscriptions.version` (`INTEGER`/`BIGINT`, `NOT NULL DEFAULT 1`, `CHECK (version >= 1)`) for optimistic concurrency on PATCH/rotate.
- **No other schema changes:** `profile_instances(profile_id, instance_id, priority)` from migration 0003 is now exposed through `ProfileInstanceRepository`; `subscriptions.token_hash UNIQUE` and `uq_subscriptions_active_user` remain the concurrency/one-active invariants.
- **Repository additions:** `SubscriptionRepository` (Create/Get/GetByTokenHash/GetActiveByUser/List with keyset pagination + user/status filters/Update with version check/Rotate atomic token replacement/IncrementFetch) and `ProfileInstanceRepository` (ListInstanceLinks ordered by priority, transactional ReplaceInstanceLinks with tenant + instance validation). User/instance/operation repositories gain `Query` methods for allowlisted keyset pagination/filter/sort.
- **Shared contract suite:** `M8SubscriptionAndPaginationContracts` on SQLite + PostgreSQL covers unique token hash, one active subscription per user, cross-tenant 404, version conflict, fetch metadata, atomic rotation invalidating old hash, keyset list filters, profile-instance links replace/list/isolation, and filtered user/instance/operation queries.
- **Upgrade/backup:** SQLite `TestSQLiteM8MigrationUpgradeAndBackupRestore` seeds an M7 (v6) schema with an active subscription, migrates to v7, verifies `updated_at` backfill/version=1/preserved fields, exercises versioned update, rerun no-op, and `VACUUM INTO` backup/restore with schema v7/integrity `ok`. PostgreSQL `TestPostgresM8MigrationUpgradeFromM7` performs the equivalent upgrade/update/rerun checks.

## 7. M9 persistence addendum (migration 0008)

- **Forward-only `0008_m9_platform`** (same version/name and statement split in SQLite/PostgreSQL; migrations 0001–0007 unchanged byte-for-byte):
  - `admin_preferences` — per-administrator dashboard configuration (`dashboard_json`, `refresh_seconds`, `version`, timestamps), unique per tenant/administrator; refresh range validated in the service (5–600).
  - `saved_views` — per-administrator resource views (`resource`, `name`, `filters_json`, `sort`, `columns_json`, `page_size`, `is_default`, `version`), tenant/administrator scoped; bounded count/default semantics enforced transactionally.
  - `user_groups` — organizational name/description/version/timestamps, tenant scoped, unique name per tenant.
  - `user_group_members` — composite `(tenant_id, group_id, user_id)` membership with FKs and indexes; groups carry no authorization semantics.
  - `user_notes` — user/author/body/version/timestamps, tenant scoped, bounded body length; notes are not authorization input.
  - `subscription_plans` — reusable non-billing templates: access profile, formats JSON, expiry days, quotas JSON, enabled/soft-delete/version; tenant scoped.
  - `subscription_delivery_stats` — aggregate hourly counters: subscription/format/outcome/hour/count, unique per tuple; **no raw IP, user agent, token or per-request data**.
  - `alert_rules` — category/metric/comparator/threshold/window/interval/cooldown/severity/enabled/params JSON/version; tenant scoped and validated.
  - `alert_user_states` — per-administrator read/dismiss/silence state for durable alerts; unique per tenant/alert/administrator.
  - `operation_templates` — typed operation template name/description/type/params JSON/enabled/soft-delete/version; no arbitrary command/URL fields.
- **Reused existing tables:** `monitoring_metrics` (local samples/metric query), `alerts` (existing durable alert rows with fingerprint/dedupe/status), `scheduled_jobs` (allowlisted job definitions/leases; cron/timezone fields already present), `backups` and `restore_operations` (archive metadata and isolated restore history), `tenants.settings` JSON `"m9"` object for validated system settings.
- **Repository additions:** `Store` exposes `Preferences()`, `UserAdmin()`, `Plans()`, `Alerts()`, `Templates()`, `Monitoring()`, `Backups()`, `Jobs()` and `Search()`; `UserFilter.GroupID`; `AccountingRepository` adds `ListCheckpoints`, `ListOfflineConflicts`, `UsageDirectionTotals`. SQLite and PostgreSQL implement the same interfaces in `internal/store/{sqlite,postgres}/platform.go`, with shared `storetest.M9PlatformContracts`.
- **Tenant/authorization invariants:** every new repository method takes `domain.TenantScope` and filters `tenant_id`; cross-tenant get/update/delete returns 404 semantics. Preferences/saved views are additionally per-administrator. Delivery stats are per tenant/subscription/format/hour. No usage-edit or billing tables are introduced.
- **Upgrade/backup/restore evidence:** SQLite `TestSQLiteM9MigrationUpgradeAndBackupRestore` migrates v7→v8, checks all ten tables, reruns migration (no-op), creates a `VACUUM INTO` backup, restores it into a fresh SQLite handle and verifies schema v8 + `PRAGMA integrity_check=ok` + M9 table presence. PostgreSQL `TestPostgresM9MigrationUpgradeFromM8` performs v7→v8 and table-presence/rerun checks. The full SQLite/PostgreSQL contract suites include `M9PlatformContracts`; the Linux WSL harness re-runs them against real PostgreSQL 16.2 and executes the full API/app/server/CLI/clientconfig regression tests.
- **M9 limitations:** PostgreSQL physical backup/PITR and live cutover remain M11/M12; retention/disk-full stress is G-C19/G-D08; groups remain organizational only; no approval workflow (documented extension point); no external notification channels; no arbitrary job/command execution.

## 8. M10 persistence addendum (migration 0009)

- **Forward-only `0009_m10_network`** (same version/name in SQLite/PostgreSQL;
  migrations 0001–0008 unchanged byte-for-byte):
  - `certificates` add `origin` (`self_signed|imported|acme`), `last_verified_at`,
    `renewal_status` (`none|pending|succeeded|failed`), `renewal_attempts`,
    `renewal_next_at`, `key_algorithm`; index `(tenant_id, origin, status)`.
    Existing public certificate material/key ciphertext columns and constraints
    are retained.
  - `firewall_rules` add `rule_group`, `description`, `priority`
    (`1..1000`, default 100); index `(tenant_id, rule_group)`. The existing row
    model remains the H2MP-owned desired state (`owner_tag=h2mp` enforced).
  - `port_allocations` add `last_checked_at` and `check_status`
    (`unknown|available|unavailable|unsupported`, default `unknown`). A DB row
    is an allocation record, not proof of OS availability.
  - New `acme_accounts` (tenant-scoped name/directory/email, encrypted account
    key, status, last-used/timestamps, unique `(tenant_id, directory_url,
    contact_email)`; metadata-only reads).
  - New `hopping_profiles` (tenant/server/instance, UDP range, fixed/random
    interval constraints, enabled/status/version, last error/applied time/
    last snapshot, soft delete, unique name per instance, partial unique active
    profile per instance where `enabled=1 AND deleted_at IS NULL`).
  - New `firewall_state` (server primary key, tenant, table presence, actual/
    desired SHA-256, observed time, source `none|apply|observe|rollback|
    apply_failed`, last error). Actual state is only written from successful
    Agent/Helper task results.
- **Repository additions:** `Store` exposes `Certificates()`,
  `ACMEAccounts()`, `Firewall()`, `FirewallStates()`, `PortInventory()` and
  `Hopping()`. SQLite/PostgreSQL implement identical interfaces in
  `internal/store/{sqlite,postgres}/network.go`, with shared
  `storetest.M10NetworkContracts`.
- **Tenant/authorization invariants:** every repository method takes
  `domain.TenantScope` and filters `tenant_id`; cross-tenant get/update/delete
  returns 404 semantics. Port range overlap checks run transactionally (SQLite
  immediate transactions; PostgreSQL transaction-scoped advisory locks keyed by
  protocol/server). Firewall state/profile reads are tenant-scoped; state rows
  are only mutated by terminal network task processing inside the operation
  completion transaction.
- **Upgrade/backup/restore evidence:** SQLite
  `TestSQLiteM10MigrationUpgradeAndBackupRestore` migrates v8→v9, verifies the
  three new tables and certificate columns, reruns migration (no-op), creates a
  `VACUUM INTO` backup, restores it into a fresh SQLite handle and verifies
  schema v9 + `PRAGMA integrity_check=ok` + M10 table presence. PostgreSQL
  `TestPostgresM10MigrationUpgradeFromM9` performs v8→v9 table/column/rerun
  checks against PostgreSQL 16.2. The Linux WSL harness runs the full
  SQLite/PostgreSQL contract suites including `M10NetworkContracts`.
- **M10 limitations (historical) / M13 update:** M13 implements encrypted DNS
  provider credential storage and ACME DNS-01 provider flow (schema 12 adds
  certificate provider reference and notification/step-up/retention tables).
  Remote Agent/multi-server state exists from M12; remote metrics aggregation
  remains backlog. Certificate CA revocation is not modeled; actual
  firewall/port state is unknown until a live Agent/Helper observation.
