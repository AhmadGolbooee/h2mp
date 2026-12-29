# 07 — SQLite / PostgreSQL Parity Audit

**Area verdict: `NOT READY`**  
**Evidence status:** static source/document inspection only; no migration or database test executed. **NOT VERIFIED.**

## 1. Verified database/migration architecture

- Migrations embedded with contiguous `NNNN_name.sql`, same version/name both dialects, checksum SHA-256, `-- h2mp:statement` delimiter; runner applies each migration in one transaction and PG session advisory lock (`implementation/internal/store/migrations/migrations.go:41-149`, `runner.go:57-197`). Existing parity test expects 17 migrations (`migrations_test.go:11-33`).
- SQLite DSN enables WAL, synchronous FULL, `foreign_keys(1)`, busy_timeout 15000, `_txlock=immediate` (`store/sqlite/sqlite.go:93-106`). PostgreSQL `WithTx` uses default read committed and no automatic retry (`store/postgres/postgres.go:110-134`). Existing row-lock pattern `LockUser` uses `FOR UPDATE` (`store/postgres/accounting.go:384-389`); some ports use `pg_advisory_xact_lock(hashtext(...))` (`store/postgres/network.go:792-795`, `authd.go:584-587`).
- Existing PostgreSQL role template grants DML on all tables/default privileges and revokes `audit_events` update/delete/truncate (`store/postgres/roles.sql:32-45`). Existing audit append-only triggers/functions exist (`0012_m13_hardening.sql:51+`; `0001`/`0005`).
- Existing SQLite rebuild migrations (`0006`, `0013`, `0017`) rebuild leaf/independent tables; `traffic_quotas`/`subscriptions` now have populated child FKs (`0013:9`, `0015:10`, `0006:134,147`). Existing retention/usage SQL uses old bucket PK/columns (see MIG-03/DB-04).
- Existing schema has `usage_retention_baselines (tenant_id,user_id)` (`0012:31-39`) and user-scoped `accounting_gaps` (`0003:155-164`, `0006:39-61`).

## 2. Findings

### DB-01 — HIGH — SQLite parent-table rebuilds (`subscriptions`, `traffic_quotas`) are not executable under the existing migration runner/FK settings
- **Affected document/section:** `06-database-ddl-parity.md` §1, §2.2, §2.4; `01-legacy-migration.md` §4.
- **Source evidence:** Same as MIG-01: `runner.go:161-176` wraps migration in one transaction; `sqlite.go:103` sets foreign_keys=1; populated child tables `subscription_delivery_stats.subscription_id`, `connection_reservations.subscription_id` reference `subscriptions`, and `offline_overruns.quota_id`/`offline_conflicts.quota_id` reference `traffic_quotas`. Doc 06 says “rebuild order must respect child FKs (drop/rebuild parents in order or use existing tested pattern)” but leaves child tables unchanged and gives no safe FK-off procedure; `PRAGMA foreign_keys` cannot be changed inside the transaction (`runner.go` transaction starts before statements). SQLite `DROP TABLE` performs implicit delete and will fail on referencing rows when FK enforcement is on; if an implementer disables FK unsafely, FK check/orphan risk.
- **Failure scenario:** Upgrade of any populated v17 SQLite installation fails at migration 0018 with `FOREIGN KEY constraint failed` and rolls back; repeated retry/stuck upgrade; or unsafe FK-off rebuild leaves child references broken/missing after rename.
- **Why insufficient:** The core schema migration path for the largest existing tables is not implementable from the “respect child FKs” note; no exact safe sequence or migration-runner change is normative.
- **Required correction:** Provide exact SQLite rebuild procedure including FK-off/connection handling (`PRAGMA foreign_keys=OFF` outside transaction or migration runner support), child table copy/rename/drop order, index/trigger recreation, `PRAGMA foreign_key_check`, and fixture tests with rows in all referencing tables; or rebuild all referencing child tables in a defined order with exact SQL. Do not rely on “verify after.”
- **Owner decision needed:** No.

### DB-02 — HIGH — PostgreSQL DDL is not executable as written; SQLite-only syntax and invalid table creation order remain
- **Affected document/section:** `06-database-ddl-parity.md` §3.1-§3.3, §4, §5, §6.
- **Source evidence:** Doc 06 gives SQLite DDL blocks and says PG conversions apply “as §1,” but concrete conflicts include:
  - `telegram_customers.telegram_user_id CHECK (telegram_user_id GLOB '[0-9]*' ...)` (`:167`) is SQLite-only; no PostgreSQL regex/check equivalent is specified.
  - `token_ciphertext BLOB NOT NULL DEFAULT X''` (`:50`) and `BLOB` ciphertext columns; PG `BYTEA` default expression not defined (X'' is SQLite literal).
  - JSON columns use `TEXT NOT NULL DEFAULT '{}'` in SQLite; PG mapping says `JSONB` but defaults must be `'{}'::jsonb` / exact type; no explicit PG DDL is provided for most tables.
  - `wallet_ledger_entries` (`:389-405`) has FKs `REFERENCES refunds(id)` and `REFERENCES reseller_withdrawals(id)`, but `refunds` (`:449`) and `reseller_withdrawals` (`:437`) are created later in the same script/order. PostgreSQL rejects `CREATE TABLE` with FK to a non-existent table unless constraints are added after all tables; SQLite may tolerate deferred resolution, creating dialect divergence.
  - `enabled` mapping SQLite `INTEGER CHECK IN (0,1)` vs PG `BOOLEAN` must adjust CHECK expressions (`=1`/partial predicate); doc 06 only gives PG mapping for some tables, not all.
  - `external_effect_outbox.operation_task_id` is plain `TEXT` despite logical FK claim in doc 03; no PG/SQLite FK.
  - PostgreSQL trigger function only provided for ledger; audit triggers/role grants need exact migration ordering; doc 06 says `0020_retention_and_audit_grants` optional/can fold, not exact SQL.
- **Failure scenario:** Applying proposed PG migration fails at first SQLite-only expression or forward FK reference; or implementer manually translates differently, causing schema drift between dialects; backup/restore/role tests fail; SQLite-only CHECK function accepted on one dialect not other.
- **Why insufficient:** The document titled “exact SQLite/PostgreSQL DDL” does not contain complete executable PostgreSQL DDL; dialect translation notes are insufficient for dialect-specific defaults/checks/FK ordering/triggers/grants.
- **Required correction:** Provide complete paired executable DDL for both dialects (or exact per-statement PG forms), correct table creation/dependency order or add FKs after creation, define PG GLOB/check replacements, bytea/jsonb/boolean defaults/checks, trigger/function/grant statements, and run migration parity tests against both real engines.
- **Owner decision needed:** No.

### DB-03 — HIGH — Critical financial/outbox/retention constraints and consistency checks are missing from normative DDL
- **Affected document/section:** `06-database-ddl-parity.md` §3.1-§3.3; `03-external-effect-recovery.md` §2/§3; `04-internal-bot-api-security.md` §3; `07-retention-data-erasure-policy.md` §4.
- **Source evidence:**
  - `refunds` (`06:449-458`) no unique order/one completed refund/full-order amount constraint; `wallet_ledger_entries` (`:389-405`) no unique `(refund_id, reversal_of_entry_id)` or cumulative reversal cap (FIN-01).
  - `wallets` (`:380-386`) has no FK for polymorphic `owner_id` and no ownership validation constraint; `resellers.customer_id` unique but no tenant composite.
  - `commerce_notifications` (`:478-487`) has no lease/worker/attempt token columns/table required by doc 04; `external_effect_outbox.operation_task_id` no FK despite doc 03 logical schema; `external_effect_outbox` `dispatched` rows have no lease/state constraints.
  - `sensitive_operation_requests.confirmation_token_hash TEXT NOT NULL` (`:231`) conflicts with doc 07 §4 requirement to delete/zero token hash after finalization/expiry+≤7d; `parameters TEXT NOT NULL DEFAULT '{}'` (`:228`) has no encryption/redaction constraint for card data (API-02).
  - `orders`/`payments`/`wallet_topups` lack cross-table consistency constraints/triggers (order_payment requires order; wallet_topup payment/status sync; `paid_amount_irr` vs sum/order amount) (FIN-02).
  - `sensitive_operation_requests` resource_version nullable and no check `action` matches resource/parameters; `request_hash` no length/format check; `commerce_idempotency` no cleanup/retention fields constraints.
- **Failure scenario:** Financial/security state can be inconsistent at DB layer; duplicate refund/reversal, orphan wallets, notification race, token hash purge failure, card data in parameters, invalid action/resource combination, order/wallet topup status divergence; incident recovery relies entirely on service code with no constraints.
- **Why insufficient:** Phase 0.2 blocker 6 required exact constraints/indexes; these are absent or conflicting.
- **Required correction:** Specify exact constraints/partial indexes/triggers/checks for each invariant above (respecting SQLite/PostgreSQL parity), including nullable token hash/redaction policy, encrypted parameter fields, lease/attempt model, FK actions, and add negative tests for each constraint.
- **Owner decision needed:** No.

### DB-04 — HIGH — Existing retention/accounting SQL is incompatible with new bucket PK/columns
- **Affected document/section:** `06-database-ddl-parity.md` §2.5; `01-legacy-migration.md` §5.4; acceptance `MIG-01`.
- **Source evidence:** `store/sqlite/retention.go:85-95` / `store/postgres/retention.go:81-90` `INSERT INTO traffic_usage_buckets (tenant_id,user_id,instance_id,bucket_start,granularity,tx_bytes,rx_bytes,updated_at)` with `ON CONFLICT (tenant_id,user_id,instance_id,bucket_start,granularity)`; `store/sqlite/usage.go:60-68`, `store/postgres/usage.go:59-67`, `store/sqlite/accounting.go:613-619`, `store/postgres/accounting.go:596-603` same old conflict target; quota `UsageBytes` sums day buckets by `user_id` only (`store/sqlite/accounting.go:179-181`; `store/postgres/accounting.go:173-175`); new PK includes `subscription_key` and DDL adds `subscription_id` to events/reservations. Doc 06 does not list these SQL updates; doc 01 post-check does not exercise post-retention rollup.
- **Failure scenario:** As MIG-03: retention job fails on `ON CONFLICT` target mismatch or writes raw usage to legacy `''` bucket; quota totals/UsageBytes become wrong after 30-day retention; `traffic_usage_events` inserts/aggregations omit `subscription_id` or mix user totals; SQLite/PostgreSQL behavior may diverge.
- **Why insufficient:** DDL is incompatible with existing repository SQL; implementer must invent migration/query changes; parity tests would fail or be incomplete.
- **Required correction:** Add deterministic SQL/repository change list and tests for every bucket/event/usage query and retention rollup; include subscription_key/subscription_id in conflict targets/grouping/filters; define rollup behavior for legacy vs subscription keys; test raw→day rollup and quota totals after migration on both dialects.
- **Owner decision needed:** No.

### DB-05 — HIGH — Existing `accounting_gaps` and `usage_retention_baselines` are absent from subscription-aware schema/backfill
- **Affected document/section:** `06-database-ddl-parity.md` §2/§3; `01-legacy-migration.md` §3/§5; `02-authd-agent-v2-protocol.md` §3/§5.
- **Source evidence:** `accounting_gaps` (`0003:155-164`, `0006:39-61`) has `user_id`/`instance_id` only and is used by auth/snapshot gap checks (`app/authd.go:1366-1373,1756-1760`); `usage_retention_baselines (tenant_id,user_id)` exists from `0012:31-39` (currently not referenced in Go code but must be migrated/deprecated/parity-checked). Doc 01/06 add no subscription/auth columns to `accounting_gaps` or `usage_retention_baselines`; doc 02 identity has per-identity `gap_blocked` without DB support.
- **Failure scenario:** Per-subscription gap isolation impossible (sibling blocked by user gap); if future/retention code uses `usage_retention_baselines`, subscription quotas wrong; schema parity/backfill leaves user-scoped tables inconsistent with new model.
- **Why insufficient:** Hidden existing tables are omitted from the normative schema/migration/post-check plan.
- **Required correction:** Add `accounting_gaps` subscription/auth scope + migration/backfill/index/FK/delete rules and exact `OpenGapsAffecting` query semantics; define `usage_retention_baselines` migration/replacement/removal and parity tests.
- **Owner decision needed:** Possibly for legacy user-level gap semantics; otherwise technical.

### DB-06 — MEDIUM — PostgreSQL locking/retry contract is prose only; existing `WithTx` has no retry/SQLSTATE helper
- **Affected document/section:** `06-database-ddl-parity.md` §5; `03-external-effect-recovery.md` §3.1.
- **Source evidence:** `postgres.WithTx` begins default read committed, reuses nested tx, no retry (`store/postgres/postgres.go:110-134`); doc 06 specifies `pg_advisory_xact_lock(hashtextextended('h2mp:commerce:'||tenant_id||':'||customer_id,0))`, deterministic row lock order, retry SQLSTATE 40001/40P01 up to 3 attempts 25/50/100ms+jitter, `FOR UPDATE SKIP LOCKED` worker claims. No helper API, SQLSTATE extraction/mapping in existing `store.MapError`, commit-ambiguous handling, advisory lock collision/over-serialization acceptance or test is specified. Existing architecture says single active CP/no active-active HA (`implementation/docs/known-limitations.md` §1), while doc 03 says PG supports multiple server replicas/workers.
- **Failure scenario:** Deadlock/serialization errors return non-retryable internal errors; retries duplicate effects after ambiguous commit; advisory lock collision causes unexpected serialization; nested transaction retries re-run side effects; worker claims race.
- **Why insufficient:** Locking/retry is a core financial correctness condition and cannot be left to ad-hoc implementation; deployment assumptions conflict.
- **Required correction:** Provide exact retry wrapper/repository contract/error mapping, commit-ambiguity/idempotency rules, nested tx behavior, advisory key collision acceptance/row-lock fallback, worker fencing SQL, and concurrency/deadlock tests on real PG; clarify single vs multi-replica scope.
- **Owner decision needed:** No (confirm scope if multi-replica desired).

### DB-07 — MEDIUM — Migration ordering/rebuild procedure lacks exact safe pattern and test plan for trigger/index/FK recreation
- **Affected document/section:** `06-database-ddl-parity.md` §1/§2/§4/§6.
- **Source evidence:** Existing rebuild patterns (`0006`, `0013`, `0017`) drop/rename leaf tables and recreate indexes; doc 06 says “existing pattern” and later `0020_retention_and_audit_grants` can be folded/optional; it does not enumerate all indexes/triggers that must be recreated for `subscriptions` (existing indexes `uq_subscriptions_active_user` to drop, `idx_subscriptions_user_status`, `idx_subscriptions_tenant_status`, `idx_subscriptions_user_created`), `traffic_quotas` indexes, `online_sessions` indexes, and new/old audit/ledger triggers; `data_migrations` immutability trigger/service check left optional (“trigger or service check”); SQLite FK-off procedure absent (DB-01).
- **Failure scenario:** Rebuild loses index/trigger, slow queries/constraint failures, old `uq_subscriptions_active_user` remains or unique constraint not dropped; `data_migrations` row mutated; migration parity passes names but schema differs.
- **Why insufficient:** Migration safety requires exact ordered statement list/drop/recreate/test; current doc leaves choices to implementation.
- **Required correction:** Provide exact ordered migration statements including drop/recreate of indexes/triggers/FKs, data_migrations immutability enforcement, fresh install vs v17 upgrade tests, FK check, and schema parity assertions; mark optional items normative.
- **Owner decision needed:** No.

### DB-08 — MEDIUM — Append-only ledger role revokes/GRANTs and trigger scope need exact migration integration
- **Affected document/section:** `06-database-ddl-parity.md` §4; `store/postgres/roles.sql`.
- **Source evidence:** Existing `roles.sql` grants `SELECT,INSERT,UPDATE,DELETE ON ALL TABLES` and default privileges for future tables; only revokes UPDATE/DELETE/TRUNCATE on `audit_events` (lines 33-45). Doc 06 says “extend roles.sql to revoke UPDATE, DELETE, TRUNCATE on wallet_ledger_entries ... explicit revoke must run after migration,” but does not specify exact SQL/order relative to migration role ownership/default privileges, whether `DELETE` is blocked for all roles (trigger handles but role revoke required for defense), `commerce_idempotency`/`external_effect_attempts` retention deletes, or PostgreSQL function names/schema search_path. SQLite trigger only blocks UPDATE/DELETE, not `INSERT OR REPLACE`? `INSERT OR REPLACE` may delete existing row triggering delete trigger? Need test.
- **Failure scenario:** Runtime app role can DELETE/UPDATE ledger via some path if revoke not applied; default privileges re-grant to new tables; migration role vs app role confusion; trigger bypass via `INSERT OR REPLACE`/drop triggers; backup restore role missing/overprivileged.
- **Why insufficient:** Roles/grants are part of append-only guarantee; exact statements/test role matrix absent.
- **Required correction:** Provide exact SQL for roles.sql/migration grant/revoke order, default privilege adjustments, trigger function with schema-qualified behavior, tests with runtime app role on all write attempts and backup/restore role.
- **Owner decision needed:** No.

### DB-09 — MEDIUM — Foreign-key delete actions/history semantics and hard-delete ordering not fully enumerated
- **Affected document/section:** `06-database-ddl-parity.md` §2.5/§3; `01-legacy-migration.md` §5/§7.
- **Source evidence:** Doc 06 says `connection_reservations`/`subscription_delivery_stats` keep existing DDL and DeleteSubscription explicitly deletes child rows; `user_credentials` cascade; usage history `ON DELETE SET NULL`; commerce gift/order snapshots classes; but no exact table-by-table FK matrix for all new tables referencing `subscriptions`/`users`/`commerce_products`/`telegram_customers`/`wallets`/`orders` (e.g., `orders.target_h2mp_subscription_id` no FK; `gift_claims.h2mp_subscription_id` no FK; `order_fulfillments.h2mp_subscription_id` no FK; `payment_receipts.payment_id` FK no delete action; `wallets.owner_id` no FK; `customer_attributions.reseller_id` no FK; `reseller_withdrawals` etc.). Existing FK `offline_overruns.quota_id`/`offline_conflicts.quota_id` reference rebuilt quota table.
- **Failure scenario:** Hard delete transaction fails due forgotten FK child; or deletes history that should be retained; or leaves orphan references after user/customer/product/wallet deletion; SQLite/PG behavior differs if `ON DELETE` omitted.
- **Why insufficient:** Delete semantics are core owner requirement and schema parity; table-by-table actions not exact.
- **Required correction:** Provide exact FK delete-action matrix for every table/reference, explicit child deletion order in hard-delete transaction, snapshot/retention rules, and SQLite/PG delete tests.
- **Owner decision needed:** No.

## 3. Area conclusion

The existing schema/migration infrastructure is mature, but Phase 0.3's DDL is not executable/parity-safe across SQLite and PostgreSQL and omits critical constraints/integration changes. **NOT READY.**
