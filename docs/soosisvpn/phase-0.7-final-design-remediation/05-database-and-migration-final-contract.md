# 05 — Database and Migration Final Contract

**Status:** Normative design; **NOT IMPLEMENTED / NOT TESTED / NOT RUNTIME VERIFIED**.  
**Scope:** Supersedes/amends Phase 0.5 doc 01 and Phase 0.3 doc 06 where conflicting. Base DDL from Phase 0.5 doc 01 remains authoritative except for the exact deltas below. No SQL migration file was modified or executed.

## 1. Corrected `traffic_quotas` contract (NEW-01)

### 1.1 DDL delta (both dialects)

Amend migration 0018/0019 `traffic_quotas` rebuild (design-time source; no migration applied):

SQLite:
```sql
CREATE TABLE traffic_quotas_new (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL REFERENCES tenants(id),
  subject_type TEXT NOT NULL CHECK (subject_type IN ('user','access_profile','subscription')),
  subject_id TEXT NOT NULL,
  period TEXT NOT NULL CHECK (period IN ('daily','weekly','monthly','total')),
  limit_bytes INTEGER NOT NULL CHECK (limit_bytes > 0),
  reset_anchor TEXT NOT NULL,
  action TEXT NOT NULL CHECK (action IN ('disable','block_auth','notify_only')),
  enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
  origin_key TEXT NOT NULL DEFAULT 'explicit' CHECK (length(origin_key) BETWEEN 1 AND 128),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
);
INSERT INTO traffic_quotas_new (id,tenant_id,subject_type,subject_id,period,limit_bytes,reset_anchor,action,enabled,origin_key,created_at,updated_at,version)
SELECT id,tenant_id,subject_type,subject_id,period,limit_bytes,reset_anchor,action,enabled,'explicit',created_at,updated_at,version FROM traffic_quotas;
DROP TABLE traffic_quotas;
ALTER TABLE traffic_quotas_new RENAME TO traffic_quotas;
CREATE UNIQUE INDEX uq_traffic_quotas_active ON traffic_quotas(tenant_id,subject_type,subject_id,period,origin_key) WHERE enabled=1;
CREATE INDEX idx_traffic_quotas_subject ON traffic_quotas(tenant_id,subject_type,subject_id);
```

PostgreSQL:
```sql
-- in 0019 traffic_quotas rebuild
origin_key TEXT NOT NULL DEFAULT 'explicit' CHECK (char_length(origin_key) BETWEEN 1 AND 128)
-- existing rows copied with origin_key='explicit'
CREATE UNIQUE INDEX uq_traffic_quotas_active
  ON traffic_quotas(tenant_id,subject_type,subject_id,period,origin_key) WHERE enabled=TRUE;
```

- `origin_key` is immutable for an existing row; changing quota fields keeps same origin key and increments `version`.
- On creation, `subject_type='subscription'` requires `subject_id` = existing subscription ID; no FK on polymorphic subject (service invariant + tests).
- The old `uq_traffic_quotas_active` name is reused with the new five-column key; migration tests must assert the definition includes `origin_key`.

### 1.2 Migration backfill (deterministic, idempotent)

Preflight (before DDL/backfill, fail closed on anomaly):

1. Verify migration source schema v17 and data checksums/backup as Phase 0.5 doc 01 §4.
2. For each user with an active subscription (must be exactly one active per preflight; multi-active anomaly aborts):
   - Count enabled user-subject rows per `(user,period)` ≤1 (old unique index).
   - For `subscriptions.access_profile_id`, count enabled access-profile rows per `(profile,period)` ≤1.
   - Reject if any target subscription quota with `origin_key='legacy_user'` or `origin_key='access_profile:<profileID>'` already exists with fields not matching source; reject if duplicate same target origin exists.
   - Verify existing subscription-subject quotas (if any) have valid `origin_key` and no duplicate active key.
3. Preflight report records per-user quota source IDs/period/limit/action/anchor; no destructive changes before all preflight checks pass.

Backfill per user in one DB transaction (SQLite `BEGIN IMMEDIATE`, PG transaction; lock user/subscription rows; record `data_migrations` row key `multisub_backfill_v17` per user/status/checksum; crash/resume safe):

- User-subject enabled rows: `UPDATE traffic_quotas SET subject_type='subscription', subject_id=:subID, origin_key='legacy_user', updated_at=:now WHERE tenant_id=:t AND subject_type='user' AND subject_id=:userID AND enabled=1 AND origin_key='explicit'` (if origin already legacy_user, it is a resumed/retry row; verify fields/subject/subscription match and skip). Affects ≤1 per period.
- Profile quotas: for each enabled `subject_type='access_profile'`, `subject_id=:profileID` row `Q`:
  - `origin = 'access_profile:' || Q.id`.
  - Lookup target `(tenant_id,'subscription',:subID,Q.period,origin)`. If absent: insert UUIDv7 row with `period=Q.period, limit_bytes=Q.limit_bytes, reset_anchor=Q.reset_anchor, action=Q.action, enabled=1, origin_key=origin, version=1, created_at=:now, updated_at=:now`. If present: require exact equality of `period/limit_bytes/reset_anchor/action/enabled`; else abort migration (`quota_clone_mismatch`).
  - Old profile row remains unchanged for legacy/profile reuse; never delete.
- Existing explicit subscription quota (`origin_key='explicit'`) remains unchanged.
- Usage buckets/events/resets/reservations/online/offline gaps/baselines mapping from Phase 0.5 doc 01 §4 remains; no usage bytes changed; `subscription_id`/`subscription_key` mapped to `S.id`; existing account-level user status/expiry preservation unchanged.
- On any error: transaction rolls back for that user; migration fails closed `migration_incomplete`; restart reruns from `data_migrations` state; no duplicate rows due unique key + existence checks.

Post-checks (abort if any fail): for every migrated user, enabled quota multiset `(period,limit_bytes,reset_anchor,action)` over subscription rows equals the preflight union of user-subject + profile-subject enabled quotas; each target origin row count ≤1; no enabled duplicate `(subject_type,subject_id,period,origin_key)`; usage event/bucket/reservation totals per identity preserved; `foreign_key_check` clean (SQLite) / FK validation (PG); SQLite and PG logical row sets equal for fixtures.

### 1.3 Subscription quota evaluation contract

- Subscription identity (`auth_id=subscription_id`) lists all enabled `traffic_quotas` where `tenant_id=:t AND subject_type='subscription' AND subject_id=:subID` (all origins; max 32); evaluates all quotas with `EvaluateQuotaSet` over shared subscription usage/reservations; any exhausted `block_auth`/`disable` quota sets decision deny and appropriate subscription status/quota action; `notify_only` state does not block; quota disable updates only subscription status `quota_exceeded` (not user).
- Legacy identity (`auth_id=user_id`, no active subscription/legacy credential) lists only enabled `subject_type IN ('user','access_profile')` for the user/profile; never subscription rows.
- `UsageBytes`, reservation sums, resets, buckets, baselines filter by identity (`subscription_id` or legacy predicate); no user-wide sum for subscription identity.
- Multiple enabled quotas same period are legal if origin keys differ; UI/API must display list/effective summary per quota; notification evaluation uses each quota ID/window/limit as keyed.

### 1.4 New subscription quota initialization

Inside the same transaction as subscription creation (order settlement create paths, gift claim, admin creation) after `subscriptions` insert and before outbox/audit commit:

```sql
-- for each enabled access_profile quota Q of selected profile:
INSERT INTO traffic_quotas(id,tenant_id,subject_type,subject_id,period,limit_bytes,reset_anchor,action,enabled,origin_key,created_at,updated_at,version)
VALUES (:newID,:t,'subscription',:subID,:period,:limit,:anchor,:action,1,'access_profile:'||:qID,:now,:now,1);
```

The exact origin key is `'access_profile:' || Q.id` (52 characters for UUIDv7; column length 128). Correct exact SQL uses `'access_profile:' || :qID`. If an identical target row already exists (idempotent replay), verify equality and skip; non-identical → abort transaction `quota_conflict`. Renames/edits of profile quotas do not retroactively mutate existing subscription quotas; subscriptions keep copied values until explicit admin quota update/renewal policy. Subscription creation does not clone user-subject quotas and never deletes legacy user/profile rows. If access profile has no enabled quotas, subscription starts with explicit quotas only (none by default). Explicit admin-created subscription quota uses `origin_key='explicit'`; at most one per period.

### 1.5 Idempotency/retry and SQLite/PG consistency

- Migration rerun per user uses `data_migrations` (`status`, `checksum` of source report) and idempotent predicates; duplicate clone prevented by unique key and equality check.
- Subscription creation retry uses order/gift idempotency + unique quota key; a retried transaction after crash either commits once or sees existing identical row.
- Both dialects enforce identical constraints/indexes/checks; migration fixture test must compare normalized rows/constraint errors. No runtime execution performed.

## 2. Other exact DDL deltas

### 2.1 `reseller_withdrawals.version` (FIN-03 / API-03)

SQLite and PostgreSQL `reseller_withdrawals` add:
```sql
version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
```
Use PostgreSQL `INTEGER` matching existing convention. Row version lifecycle: insert processing `version=1`; every transition `processing→paid` or `processing→rejected` increments `version=version+1` with `WHERE id=? AND tenant_id=? AND status='processing' AND version=?`; sensitive op `resource_version` equals the locked version at decision request; confirm requires exact match; any mismatch cancellation/409 as doc 06 §4. No trigger required; service transaction + check.

### 2.2 Token/activation state corrections (OPS-01 / NEW-03)

Corrected `bot_token_versions.status` CHECK in both dialects:
```sql
status TEXT NOT NULL CHECK (status IN ('pending_validation','validated_pending_activation','activating','active','previous_valid','superseded','failed','revoked'))
```
`activating` is a token-version status distinct from `validated_pending_activation`: a validated pending token is never served to Bot; only an explicit activation request moves the candidate to `activating`, making it eligible for runtime-config during `activation_state='activating'`.

Corrected `bot_activation_state.status` CHECK in both dialects:
```sql
status TEXT NOT NULL CHECK (status IN ('disabled','idle','pending_activation','activating','active','rolling_back','failed'))
```
PostgreSQL uses identical strings. Add derived report columns to `bot_activation_state` in both dialects (needed by runtime-config drain logic in doc 06 §1.4):
```sql
last_bot_report_state TEXT CHECK (last_bot_report_state IS NULL OR last_bot_report_state IN ('healthy','draining','idle','unhealthy')),
last_bot_token_version_id TEXT REFERENCES bot_token_versions(id)
```
Both nullable; updated on every `runtime/report`; no secrets. Existing Phase 0.5 schema migration is design-only; if implemented before this correction, migration 0021 must rebuild SQLite table/SQLite FK-safe and `ALTER TABLE ... DROP CONSTRAINT ... ADD CONSTRAINT ...` PostgreSQL. Since no migration is implemented, corrected 0018/0020 definitions are the target.

### 2.3 Retention fields correction (OD-14)

No automatic retention deletion is imposed. `support_conversations.retention_expires_at`, `support_messages.retention_expires_at`, `processed_telegram_updates.expires_at`, `commerce_idempotency.expires_at`, `processed`/notification/outbox retention fields that Phase 0.5 made NOT NULL solely for seven-day sweep are **not used to delete data**. Corrected DDL: make `support_conversations.retention_expires_at`, `support_messages.retention_expires_at`, `processed_telegram_updates.expires_at`, and `commerce_idempotency.expires_at` nullable (or leave populated as informational only; nullable is exact target) and do not create/run deletion jobs based on them. Existing indexes may remain. `token_consumed_at` remains nullable and is **retained** as security audit timestamp. Confirm token hash/encrypted card secrets clearing at terminal remains security rule (not retention schedule) and DDL nullable fields from Phase 0.5 remain.

### 2.4 `sensitive_operation_requests` resource/version

DDL already has `resource_version INTEGER` nullable and `version INTEGER NOT NULL DEFAULT 1`; Phase 0.7 requires `resource_version` populated for resource-bound actions (except creation-only actions where a new resource is created; then resource_version may be null and request hash binds payload). `reseller_withdrawals` added version enables exact binding.

### 2.5 Other Phase 0.5/0.3 DDL

All other tables, constraints, indexes, triggers, FK delete actions, roles, audit/ledger append-only protections, `online_sessions`, buckets, gaps/baselines, refunds/reversals, orders/payments/wallets, notifications/outbox, idempotency, sensitive ops remain as in Phase 0.5 doc 01 unless a Phase 0.7 retention correction removes a retention column nullability. No SQLite-only syntax may enter PostgreSQL DDL; no runtime PG execution was performed.

## 3. Subscription-scoped accounting migration fields (summary)

From Phase 0.5 doc 01 §4 retained: credentials update `subscription_id=S.id` for active-sub users; usage events/buckets/quotas/reservations/resets/online/offline gaps/baselines mapped to S as specified with `subscription_key` and `subscription_id`; instance-level gaps `user_id NULL` remain; legacy no-active-sub users keep legacy data; post-checks fail closed. Phase 0.7 adds quota `origin_key` mapping above and exact `accounting_gaps` scope from doc 03/04.

## 4. Hard subscription deletion final contract (MIG-04)

### 4.1 API/auth/error/idempotency

- `POST /api/v1/subscriptions/{id}/delete` (web/API; bot may initiate `sensitive_operation_requests(action='subscription_delete')` but web confirm calls same transaction). Auth: admin session or API key with RBAC `subscription:delete`; session requires step-up + CSRF/Origin; API key step-up-protected endpoints disallowed as existing; tenant from session/principal.
- Request JSON strict: `{reason:string 1..200, confirm:"DELETE <id>", idempotency_key:string 1..200}`; optional header `Idempotency-Key` must equal body key if both; optional `If-Match: <version>` integer string.
- Response 200 exact fields in `01-partial-findings-remediation.md` §1; includes `effect_ids` sorted.
- Errors closed:
  - 400 `validation_failed` for malformed body, schema/bounds error, or confirm mismatch.
  - 401/403 auth/permission/step-up.
  - 404 `subscription_not_found` unknown/wrong tenant/already deleted with no completed idempotency entry.
  - 409 `version_conflict` If-Match mismatch.
  - 409 `subscription_delete_conflict` + `blocking_reason` closed enum (see matrix §4.2).
  - 409 `idempotency_conflict` same key different canonical hash. Concurrent deletes serialize on the subscription lock; the second sees deleted with no completed idempotency entry and returns 404 `subscription_not_found`. No `subscription_busy` code exists.
- Idempotency: completed `commerce_idempotency` scope `subscriptions.delete`, actor principal kind/id, key; canonical hash over reason+confirm+If-Match; replay returns stored 200; no auto expiry under OD-14; direct repeat without key returns 404.

### 4.2 Allowed/conflict matrix

| Condition | Result |
|---|---|
| Subscription status `active`/`expired`/`quota_exceeded`/`revoked` and no blocker | Allowed |
| `order_fulfillments.h2mp_subscription_id = :id` status in `effect_pending|retrying|failed_retryable|dead_letter|manual_review` | 409 `subscription_delete_conflict`, `blocking_reason='order_fulfillment_active'` |
| Any `refunds` joined through orders targeting this subscription status `requested|approved` | 409 `subscription_delete_conflict`, `blocking_reason='refund_active'` |
| Any `sensitive_operation_requests` resource `subscription`/`order` for this subscription status `pending_confirmation|challenge_issued` | 409 `subscription_delete_conflict`, `blocking_reason='sensitive_operation_pending'` |
| Order fulfillment terminal `enforced|compensated|cancelled` | Does not block |
| Gift exhaustion internal path with any blocker | No delete; insert/update `gift_delete_deferred` reconciliation intent + audit `subscription.delete_deferred`; retry later; no override |
| `If-Match` mismatch | 409 `version_conflict` |
| Unknown/already gone | 404 `subscription_not_found` |

### 4.3 Transaction exact order (SQLite `BEGIN IMMEDIATE`; PG normal tx; lock subscription row `SELECT ... FOR UPDATE`)

1. Verify tenant/ownership/subscription exists; check `If-Match`; check blockers (lock/read under tx).
2. Capture evidence: `user_id`, `access_profile_id`, `status`, `expires_at`, `max_concurrent_connections`, `version`, `token_prefix`; generate `business_event_id` UUIDv7.
3. Delete ephemeral/subscription-owned rows:
   - `DELETE FROM connection_reservations WHERE tenant_id=:t AND subscription_id=:id`;
   - `DELETE FROM subscription_delivery_stats WHERE tenant_id=:t AND subscription_id=:id`;
   - `DELETE FROM online_sessions WHERE tenant_id=:t AND (subscription_id=:id OR auth_id=:id)`;
   - `DELETE FROM quota_reservations WHERE tenant_id=:t AND subscription_id=:id`;
   - `DELETE FROM user_credentials WHERE tenant_id=:t AND subscription_id=:id` (never `subscription_id IS NULL` legacy credentials).
4. Preserve history by detaching/retaining:
   - `UPDATE traffic_usage_events SET subscription_id=NULL WHERE tenant_id=:t AND subscription_id=:id` (user_id remains);
   - `UPDATE usage_resets SET subscription_id=NULL WHERE tenant_id=:t AND subscription_id=:id`;
   - `UPDATE offline_overruns SET subscription_id=NULL WHERE tenant_id=:t AND subscription_id=:id`;
   - `UPDATE offline_conflicts SET subscription_id=NULL WHERE tenant_id=:t AND subscription_id=:id`;
   - `UPDATE accounting_gaps SET subscription_id=NULL WHERE tenant_id=:t AND subscription_id=:id`;
   - retain `traffic_usage_buckets`/`usage_retention_baselines` rows with `subscription_key=:id` (historical accounting, no FK);
   - retain orders/order_fulfillments/order_settlements/payments snapshots, gift_claims snapshot, ledger references (no subscription FK).
5. `DELETE FROM subscriptions WHERE tenant_id=:t AND id=:id`.
6. Insert outbox rows in same tx:
   - `subscription_disable` dedupe `sub_disable:<t>:<id>:delete:<business_event_id>`, payload `{subscription_id,user_id,auth_id,desired_status:"deleted",reason,business_event_id}`;
   - `authd_sync` dedupe `authd_sync:<t>:<server-or-local>:delete:<business_event_id>` per applicable server/local, payload `{reason:"subscription_deleted",subscription_id,user_id,auth_id}`;
   - `agent_kick` per active instance where subscription identity/online or desired session may exist: dedupe `kick:<t>:<instanceID>:<id>:delete:<business_event_id>`, payload `{instance_id,instance_name,auth_ids:[id],reason:"subscription_deleted",business_event_id}`.
7. Insert audit `subscription.deleted` actor/confirmedBy, metadata listed in §1 (no secrets/token/card); insert idempotency completed response row.
8. Commit. External work only in outbox worker; rollback on any error leaves no partial DB/outbox/idempotency.

### 4.4 Sibling/FK/rollback tests

Tests `MIG-T04`, `API-T04`, `ID-T02`, `ID-T08`: user with subscriptions A/B, credentials both, reservations, delivery stats, usage/buckets/resets/online/gaps/baselines, gift claim, orders; delete A; assert A gone/credentials gone/ephemeral gone/history detached/outbox/audit exact, B rows and credentials untouched, user/claims/orders/ledger preserved; injected error at each statement rolls back all; concurrent delete/auth/usage serialized; both SQLite/PG.

## 5. Subscription reactivation / extension contract (final)

- **Renewal of expired subscription:** allowed in place; lock subscription, verify status `expired`, set `status='active'`, `expires_at` extended per order/product, increment `version`; preserve ID/auth_id/history/credentials/existing quotas; quota period resets per existing rule; sibling untouched; outbox authd_sync; no new quota clone (profile changes require explicit admin quota update).
- **Revoked subscription:** not reactivated in place; admin/new order creates new subscription with new UUID/auth_id, new subscription-bound credentials, profile quotas cloned; old revoked row/history preserved; user may own both.
- **Deleted subscription:** ID never reused; new subscription new UUID.
- **Volume/time add-ons:** lock target subscription; apply only to target; preserve link; atomic; idempotent; outbox sync; no sibling.

## 6. Transaction boundaries (summary)

DB transactions cover only H2MP DB state (subscription/order/payment/wallet/ledger/outbox/audit/idempotency). External Authd/Agent/Core/Telegram effects are never inside DB transaction; every mutation writes outbox/desired state in the same DB tx and external workers reconcile idempotently (Phase 0.5 doc 03 + Phase 0.7 consistency review). No distributed transaction claim.

## 7. Verification requirements

- Both SQLite and real PostgreSQL 16 migration/DDL/trigger/role/constraint tests (`MIG-T08`, `DB-T01`, `DB-T02`, `DB-T03`), quota fixtures (`MIG-T06`, `MIG-T08`, `MIG-T09`), hard delete (`MIG-T04`), withdrawal version (`FIN-T03`), activation disabled (`OPS-T01`).
- No SQL/migration executed in Phase 0.7. All remain **Specified / Not implemented / Not tested / Not runtime verified**.
