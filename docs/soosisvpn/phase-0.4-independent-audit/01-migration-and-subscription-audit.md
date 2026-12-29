# 01 — Migration and Multiple-Subscription Audit

**Area verdict: `NOT READY`**  
**Evidence status:** static source/document inspection only; no migration or test executed. Runtime remains **NOT VERIFIED**.

## 1. Verified existing behavior and affected locations

| Location | Verified behavior |
|---|---|
| `implementation/internal/store/migrations/sqlite/0003_users_accounting.sql:66-81,168-188` (PG equivalent `postgres/0003...:66-81,168-188`) | `user_credentials` has partial unique `uq_user_credentials_active(user_id, kind) WHERE status='active'` and `UNIQUE(tenant_id, lookup_hash)`; `subscriptions` has `uq_subscriptions_active_user(user_id) WHERE status='active'`; `subscriptions.status CHECK ('active','revoked')`. |
| `implementation/internal/store/migrations/sqlite/0007_subscription_version.sql` | Adds `subscriptions.updated_at` and `version`; doc 06's new table columns must copy these existing values. |
| `implementation/internal/store/migrations/sqlite/0013_native_subscription_formats.sql:9`; `0015_domain_accounting_limits.sql:10` | `subscription_delivery_stats.subscription_id` and `connection_reservations.subscription_id` reference `subscriptions(id)`; these child tables can contain rows during a `subscriptions` rebuild. |
| `implementation/internal/store/migrations/sqlite/0003_users_accounting.sql:100-154`; `0006_accounting_quota.sql:5-154` | `traffic_quotas` subject CHECK is `user|access_profile`; usage events/buckets, reservations, resets, online sessions, offline overruns/conflicts are user-scoped; `accounting_gaps` is user/instance-scoped with no subscription/auth field; `offline_overruns`/`offline_conflicts.quota_id` reference `traffic_quotas(id)`. |
| `implementation/internal/store/migrations/sqlite/0006_accounting_quota.sql:117-124`; `0015_domain_accounting_limits.sql:5` | `online_sessions` PK is `(tenant_id, instance_id, user_id)`; no `subscription_key`/`subscription_id` exists pre-migration. `subscriptions.max_concurrent_connections` exists. |
| `implementation/internal/store/migrations/runner.go:161-176` | Each migration runs all statements in one database transaction; SQLite DSN sets `foreign_keys(1)` and `_txlock=immediate` (`implementation/internal/store/sqlite/sqlite.go:100-104`). |
| `implementation/internal/app/subscriptions.go:233-235`; `api/routes.go:341` | Existing app rejects a second active subscription per user; `DELETE /api/v1/subscriptions/{id}` calls `RevokeSubscription` (retains row), not hard delete. |
| `implementation/internal/app/authd.go:1696-1769`; `app/accounting_ingest.go:515-570,631-680,915-998`; `app/connection_limits.go:194-205` | Snapshot/usage/online/sweep/connection paths use `GetActiveByUser` or user IDs; hidden single-active/user-scoped dependencies exist across app/UI/domain. |
| `implementation/internal/domain/subscription.go:9-19,193-217` | Domain status enum/validator accepts only `active|revoked`; UI/docs/tests also encode one active subscription. |

## 2. Findings

### MIG-01 — HIGH — SQLite rebuild procedure is incompatible with the existing migration runner and FK-enforced child rows
- **Affected document/section:** Phase 0.3 `06-database-ddl-parity.md` §1, §2.2, §2.4; `01-legacy-migration.md` §4.
- **Source evidence:** `migrations/runner.go:161-176` wraps the entire migration file in one `BeginTx`; SQLite connection always has `PRAGMA foreign_keys=1` (`store/sqlite/sqlite.go:103`). Existing child rows can exist in `subscription_delivery_stats` and `connection_reservations` (FKs to `subscriptions`) and `offline_overruns`/`offline_conflicts` (FKs to `traffic_quotas`). Doc 06 says “PRAGMA foreign_keys=1 is per connection and cannot be toggled inside a transaction, rebuild order must respect child FKs (drop/rebuild parents in order or use existing tested pattern)” but does not specify how to drop/recreate a parent table with populated child rows, nor that child tables are unchanged.
- **Failure scenario:** On a populated v17 SQLite DB, migration `0018` attempts `DROP TABLE subscriptions` / `DROP TABLE traffic_quotas` while child rows reference them with FK enforcement enabled. The implicit delete in `DROP TABLE` triggers a foreign-key violation; migration fails and rolls back (or, if an implementer uses an unsafe FK-off workaround, child FKs/rows can be orphaned/lost). No exact tested procedure is normative.
- **Why insufficient:** The spec acknowledges the constraint but delegates the hard part to implementation (“verify foreign_key_check after”). Existing rebuild migrations (`0006`, `0013`, `0017`) did not rebuild parent tables with pre-existing referencing child tables, so they are not a proven pattern for this case.
- **Required correction:** Specify the exact SQLite rebuild algorithm: e.g. connection-level `PRAGMA foreign_keys=OFF` outside the migration transaction (requires runner support or dedicated migration connection), explicit copy/rename/drop/rename order, child FK integrity validation via `PRAGMA foreign_key_check`, re-enable/verify, and tests on populated SQLite fixtures with child rows. Alternatively rebuild all referencing child tables as part of `0018` with exact ordering. Add migration-runner tests for FK-off/transaction boundaries.
- **Owner decision needed:** No (technical design correction).

### MIG-02 — HIGH — `online_sessions` migration/schema contradiction across docs 01, 02, 06
- **Affected document/section:** `01-legacy-migration.md` §5.4(4); `02-authd-agent-v2-protocol.md` §5.1; `06-database-ddl-parity.md` §2.5.
- **Source evidence:** Doc 01 says “`online_sessions`: rebuild key to include `subscription_key`; for user rows set `subscription_key=S.id`” (line 123); doc 02 says “upsert `online_sessions` keyed auth_id/subscription_key” (line 180); doc 06 defines `online_sessions_new` columns `(tenant_id, instance_id, auth_id, user_id, subscription_id, online_count, observed_at, updated_at)` with PK `(tenant_id, instance_id, auth_id)` and no `subscription_key` (lines 141-154). Actual pre-migration table has `user_id` PK and no `subscription_key` (`0006:117-124`).
- **Failure scenario:** Implementers following doc 01 add a `subscription_key` column and PK that does not exist in the normative DDL; following doc 06 loses the claimed `subscription_key` semantics and makes online observation/auth reconciliation ambiguous. Acceptance `AUTH-01/03` cannot have a single expected schema.
- **Why insufficient:** Three normative documents define mutually incompatible keys/columns; backfill mapping cannot be implemented deterministically.
- **Required correction:** Choose one canonical schema (recommended: doc 06's `auth_id` PK plus `user_id`/`subscription_id`, with `auth_id = subscription_id` for migrated active subscriptions and `user_id` for legacy identities), update doc 01 §5.4 and doc 02 §5.1, define exact backfill/unique/FK behavior and tests.
- **Owner decision needed:** No.

### MIG-03 — HIGH — Existing retention rollup SQL and usage upserts break under the new `traffic_usage_buckets` PK
- **Affected document/section:** `06-database-ddl-parity.md` §2.5; `01-legacy-migration.md` §5.4; acceptance matrix `MIG-01`.
- **Source evidence:** `store/sqlite/retention.go:85-95` and `store/postgres/retention.go:81-90` insert into `traffic_usage_buckets (tenant_id,user_id,instance_id,bucket_start,granularity,tx_bytes,rx_bytes,updated_at)` and use `ON CONFLICT (tenant_id,user_id,instance_id,bucket_start,granularity)`. `store/sqlite/usage.go:60-68` / `store/postgres/usage.go:59-67` and `store/sqlite/accounting.go:613-619` / `store/postgres/accounting.go:596-603` use the same old column list/conflict target. Doc 06 changes the PK to `(tenant_id,user_id,instance_id,subscription_key,bucket_start,granularity)` with `subscription_key NOT NULL DEFAULT ''`, but does not specify updating these queries.
- **Failure scenario:** After migration, the existing retention job runs `PruneUsageBefore`; PostgreSQL/SQLite reject the `ON CONFLICT` target because no matching unique index exists (or SQLite may insert with default `''` if conflict syntax allowed), causing retention job failure or rolling raw usage into legacy `''` buckets instead of subscription buckets. Quota windows and `Subscription-Userinfo` then lose/misattribute usage after raw retention pruning. Existing quota `UsageBytes` queries also sum day buckets by `user_id` only.
- **Why insufficient:** Schema migration cannot be deployed safely without an exact repository/query update plan; doc 01 post-checks only check migration-time equivalence, not post-30-day retention rollup behavior.
- **Required correction:** Add a normative repository change list and exact SQL updates for every bucket/usage query (`PruneUsageBefore`, `InsertUsageEvent`, `UsageBytes`, export/analytics, quota evaluation) to include `subscription_key`/`subscription_id` in column lists, `ON CONFLICT`, grouping and filters; include post-migration retention rollup/quota tests. Decide fate of existing `usage_retention_baselines` (user-scoped, `0012`).
- **Owner decision needed:** No.

### MIG-04 — HIGH — Hard subscription deletion has no exact operation/API/permission/transaction contract
- **Affected document/section:** `01-legacy-migration.md` §5/§7; `02-authd-agent-v2-protocol.md` §5.1; `04-internal-bot-api-security.md` §2.2; `06-database-ddl-parity.md` §2.5/§3.3.
- **Source evidence:** Actual code has no `DeleteSubscription`; `api/routes.go:341` routes `DELETE /api/v1/subscriptions/{id}` to `RevokeSubscription` (`app/subscriptions.go:444-478`), which retains the row. Existing FKs from `subscription_delivery_stats`, `connection_reservations` and new `user_credentials` reference `subscriptions`; doc 06 says explicit child deletes in a transaction but does not define the H2MP public/admin API path, permission code, exact transaction steps, idempotency/version precondition, audit event schema, or interaction with external effects for the new real-delete operation. Doc 04 mentions `delete-gift-request` only as a bot request returning `SensitiveOperationView`, not the H2MP execution API/service contract.
- **Failure scenario:** Implementers either repurpose `DELETE /api/v1/subscriptions/{id}` (breaking existing revoke semantics/UI), or delete rows without deleting all children (FK failure), or leave sibling/user/claim behavior unspecified. Refund-triggered disable vs gift-exhaustion hard delete can diverge.
- **Why insufficient:** Owner requires real deletion preserving User/claims/history and external reconciliation; the exact DB/API contract is still missing.
- **Required correction:** Define a distinct H2MP operation (e.g. `DeleteSubscription` with exact permission/route/version/idempotency/audit), exact transaction order for credentials/reservations/delivery stats/claims/usage history/FK `ON DELETE` actions, external outbox effects (AuthID kick + authd sync), concurrency with auth/usage, and tests including sibling subscriptions.
- **Owner decision needed:** No (confirm API naming/permission maybe).

### MIG-05 — HIGH — `accounting_gaps` has no subscription/auth scope; a user-level gap can block sibling subscriptions
- **Affected document/section:** `01-legacy-migration.md` §5.4 (omits `accounting_gaps`); `02-authd-agent-v2-protocol.md` §3.2/§5.1; `06-database-ddl-parity.md` §2.5.
- **Source evidence:** `0003_users_accounting.sql:155-164` and `0006:39-61` define `accounting_gaps` with `user_id`, `instance_id`, `kind`, `status`, no subscription/auth field. `app/authd.go:1366-1373` checks `OpenGapsAffecting(user.ID, inst.ID)` for every auth; snapshot builder sets `GapBlocked` from same user/instance check (`app/authd.go:1756-1760`). Phase 0.3 adds no `subscription_id`/`auth_id` column to `accounting_gaps` and does not map gaps in doc 01 §5.4.
- **Failure scenario:** A sequence gap/unknown-auth/overflow gap recorded while one subscription of a user is active causes `GapBlocked`/auth denial for all subscriptions of that user (and legacy identity), violating owner isolation; alternatively gaps cannot be attributed to the affected subscription and reconciliation remains unsafe.
- **Why insufficient:** The snapshot v2 identity has per-identity `gap_blocked`, but the DB/source data model cannot represent per-subscription gap scope; migration and v2 decision algorithms omit it.
- **Required correction:** Add `subscription_id`/`auth_id` (nullable legacy) to `accounting_gaps` (and indexes/FK/ON DELETE), define how existing user-scoped gaps migrate (e.g. apply to migrated active subscription or keep account-level only by explicit policy), define `OpenGapsAffecting` per auth ID, snapshot/decision behavior and tests for sibling isolation.
- **Owner decision needed:** Possibly for legacy user-level gap semantics; otherwise technical.

### MIG-06 — HIGH — Backfill idempotency for cloned access-profile quotas is not exact
- **Affected document/section:** `01-legacy-migration.md` §4/§5.3; `06-database-ddl-parity.md` §2.1/§2.4.
- **Source evidence:** Doc 01 §5.3(2) creates a new UUIDv7 `traffic_quotas` row for each active subscription from each enabled access-profile quota, while doc 06 creates a unique index `uq_traffic_quotas_active(tenant_id,subject_type,subject_id,period) WHERE enabled=1`. Doc 01 §4 says backfill resumes idempotently and uses `data_migrations`, but gives no per-row guard/deterministic ID/unique marker for cloned rows; a crash after inserting some clones but before marking `data_migrations` completed causes rerun to attempt the same inserts and hit the unique constraint (or duplicate if no unique conflict).
- **Failure scenario:** Migration/backfill crash/restart on a profile-quota user fails with unique violation or aborts; operator cannot resume; or an implementer skips on error without verifying full state.
- **Why insufficient:** “Idempotent backfill” is asserted, not algorithmically defined for row-creating operations; migration tests do not specify per-row restart injection.
- **Required correction:** Define deterministic generated IDs or idempotency lookup (`SELECT existing subscription quota by tenant/subject/period`) and per-user transaction/checkpoint semantics; specify exact behavior for partially cloned users and add crash/restart fixtures.
- **Owner decision needed:** No.

### MIG-07 — MEDIUM — Legacy historical usage/reservation attribution to current active subscription is not semantically defined for revoked subscriptions
- **Affected document/section:** `01-legacy-migration.md` §5.4(1)-(3); §6 post-check 5.
- **Source evidence:** Doc 01 sets `subscription_id=S.id` for *all* existing user usage events/reservations/resets for a user with one active subscription S. Pre-migration users can also have revoked subscriptions (`subscriptions` rows with status revoked; user-scoped usage may include bytes from those prior services). Post-migration queries filter by `subscription_id`/`subscription_key`; historical bytes from revoked subscriptions become attributed to S.
- **Failure scenario:** Per-subscription usage history/UI for S includes usage from old revoked subscription(s); if an old revoked subscription is restored/queried or analytics expect per-subscription history, attribution is misleading. Quota totals are preserved (intended) but historical semantics differ.
- **Why insufficient:** The spec chooses a mapping but does not explicitly state this consequence/owner acceptance or separate quota-preserving baseline from historical attribution.
- **Required correction:** Document explicitly whether all historical user usage maps to the current active subscription (and why), or define separate quota-baseline vs subscription-history attribution; add tests for users with revoked + active subscriptions and post-migration per-sub reports.
- **Owner decision needed:** Yes (historical attribution semantics may be product/owner decision).

### MIG-08 — MEDIUM — Hidden user-ID dependencies and single-active assumptions are not enumerated as an exact implementation inventory
- **Affected document/section:** `01-legacy-migration.md` §5; `02-authd-agent-v2-protocol.md` §5; `03-multiple-subscriptions-design.md` §5 (Phase 0.1 checklist not repeated in Phase 0.3).
- **Source evidence:** `app/platform.go:641`, `app/plans.go:327`, `app/connection_limits.go:195`, `app/accounting.go` export/reset APIs, `app/alerts.go`, `app/monitoring_live.go`, `domain/subscription.go:9-19`, UI/API/docs/tests still use user-scoped/one-active assumptions (Phase 0.2 review 01 §1.1; direct source confirms `GetActiveByUser` calls and domain status enum). Phase 0.3 documents state the intended subscription model but do not enumerate the complete file/function/test migration contract or exact UI/API additive compatibility rules.
- **Failure scenario:** Implementation follows only the DB/authd changes and leaves a secondary path (alerts, monitoring, plan apply, user detail, export, UI) using user-level status/active subscription; cross-sub leakage or incorrect admin UI remains.
- **Why insufficient:** Blueprint needs a verifiable change inventory; acceptance matrix does not map each secondary path.
- **Required correction:** Add an explicit file/function/test/UI change inventory with expected behavior for user-aggregate vs subscription-detail views; map tests to each path.
- **Owner decision needed:** No.

### MIG-09 — MEDIUM — Migration preflight/post-check omits `accounting_gaps`, `usage_retention_baselines`, `subscription_delivery_stats`/connection-reservation consistency checks
- **Affected document/section:** `01-legacy-migration.md` §3.1/§6.
- **Source evidence:** Preflight list covers active subs/credentials/quotas/usage/reservations/online/offline but not `accounting_gaps` (user/instance references), `usage_retention_baselines` (existing user-scoped table from `0012`), or integrity/ownership checks for `subscription_delivery_stats`/`connection_reservations` beyond a note. Post-check 7 only says reservations preserved; no explicit checks for `accounting_gaps`/baselines/retention rollup.
- **Failure scenario:** Corrupt/orphan gap or baseline rows survive migration; subscription-scoped quota/usage checks miss stale data; retention rollup produces wrong totals after migration.
- **Why insufficient:** Migration acceptance claims no duplicates/orphans but check list is incomplete against actual schema.
- **Required correction:** Add explicit checks and handling/migration policy for these tables; include in fixture tests.
- **Owner decision needed:** No.

## 3. Area conclusion

Phase 0.3's deterministic status/expiry/credential/quota mapping is a meaningful improvement, but migration implementability is blocked by FK/transaction rebuild incompatibility, schema contradictions, broken existing retention/quota SQL, missing gap/deletion contracts and incomplete idempotency/preflight coverage. **NOT READY.**
