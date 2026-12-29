# 01 — Multiple Subscriptions and Legacy Migration Review

**Area status: `NOT READY`**

## 1. Verified existing capability and limitation map

### 1.1 One-subscription-per-User constraints and code locations

All findings below are from direct source inspection.

| Location | Finding | Classification |
|---|---|---|
| `implementation/internal/store/migrations/sqlite/0003_users_accounting.sql:168-186`; same in `postgres/0003_users_accounting.sql:184` | `subscriptions` table has `user_id` FK, token hash unique, and partial unique index `uq_subscriptions_active_user ON subscriptions(user_id) WHERE status='active'`. This enforces at most one active subscription per user at DB level. | Verified limitation |
| `implementation/internal/domain/subscription.go:9-19,98-123` | `Subscription` carries `UserID`, `AccessProfileID`, `TokenPrefix/TokenHash/TokenCiphertext`, `Status` (`active|revoked` only), formats, expiry, fetch/rotation metadata, `MaxConcurrentConnections`, timestamps, version. No per-subscription credential or auth identity field. | Verified limitation |
| `implementation/internal/store/subscription.go:21-35` | Repository contract exposes singular `GetActiveByUser(userID)`, no list-active-by-user/credential-by-subscription contract. | Verified limitation |
| `implementation/internal/store/sqlite/subscription.go:80-86,108-115`; `store/postgres/subscription.go:74-97` | Create maps uniqueness errors to `user already has an active subscription`; `GetActiveByUser` queries one active row. | Verified limitation |
| `implementation/internal/app/subscriptions.go:233-235` | `CreateSubscription` explicitly rejects a user who already has an active subscription. | Verified limitation |
| `implementation/internal/store/migrations/sqlite/0003_users_accounting.sql:66-81` | `user_credentials` has partial unique index `uq_user_credentials_active ON user_credentials(user_id, kind) WHERE status='active'` (one active credential per user/kind); lookup hash is unique per tenant. | Verified limitation |
| `implementation/internal/app/authd.go:1232-1263` | `verifyDBUserpass` calls `Credentials().GetActiveForUser(user, userpass)`; `verifyDBProxy` looks up one credential by lookup hash and returns owning user. Credential lookup does not identify a subscription. | Verified limitation |
| `implementation/internal/app/authd.go:1343-1346` | Live decision returns `CPDecisionResponse.ID = matchedUser.ID`; Core receives the user ID as auth ID. | Verified limitation |
| `implementation/internal/app/authd.go:1387-1401` | Connection limit enforcement finds the subscription via `Subscriptions().GetActiveByUser(ctx, scope, user.ID)`. | Verified limitation |
| `implementation/internal/app/authd.go:1696-1769` | Authd snapshot builder emits one `SnapshotUser` per user with one chosen active credential, one `SubscriptionID`/`MaxConcurrentConnections` from `GetActiveByUser`, user-subject/profile quotas, and user-level reserved bytes/gap state. | Verified limitation |
| `implementation/internal/app/authd.go:1452-1579` | Live auth evaluates `ListEnabledQuotasForUser` (user + access-profile quotas), user-level reservations and quota actions; quota disable changes `user.Status = quota_exceeded`. | Verified limitation |
| `implementation/internal/app/authd.go:1482-1510` | On quota `disable`, user status is set `quota_exceeded`, user-level quota exhausted event written, kick enqueued for user ID. | Verified limitation |
| `implementation/internal/app/accounting.go:336-363` | `evaluateUserQuotasTx` loads enabled quotas for user/access profile, computes usage by `user.ID`, sums reservations by `user.ID`. | Verified limitation |
| `implementation/internal/store/sqlite/accounting.go:149-199` (and PG equivalent) | `ListEnabledQuotasForUser` SQL selects `subject_type='user'` or `'access_profile'`; `UsageBytes` sums `traffic_usage_events` and day rollups by `user_id` only. | Verified limitation |
| `implementation/internal/store/migrations/sqlite/0003_users_accounting.sql:119-154`; `0006_accounting_quota.sql:31-37` | `traffic_usage_events` keyed by user_id/instance; `traffic_usage_buckets` PK `(tenant_id,user_id,instance_id,bucket_start,granularity)`; no subscription_id. Event uniqueness is `(agent_id,agent_sequence)` and `(agent_id,event_id)`. | Verified limitation |
| `implementation/internal/store/migrations/sqlite/0006_accounting_quota.sql:63-127` | `quota_reservations` user-scoped (`user_id`), `usage_resets` user-scoped, `online_sessions` PK `(tenant_id,instance_id,user_id)`. | Verified limitation |
| `implementation/internal/store/migrations/sqlite/0015_domain_accounting_limits.sql:5-28` | `subscriptions.max_concurrent_connections`; `connection_reservations` already includes `subscription_id` and user/instance, with uniqueness `(tenant_id, decision_id)`. | Verified existing capability (partially) |
| `implementation/internal/app/connection_limits.go:19-112,114-241,246-384` | Per-subscription slot reservation/reconciliation exists, but observed-deficit path uses `GetActiveByUser` (`connection_limits.go:194-205`) and sweep checks user status/expiry globally (`connection_limits.go:267-291`). | Verified limitation |
| `implementation/internal/app/accounting_ingest.go:449-513,631-680,915-998` | Sweep changes user status to `quota_exceeded` or `expired`, kicks user, and quota checks use user-scoped quotas. | Verified limitation |
| `implementation/internal/app/accounting_ingest.go:515-570` | Online observation maps Core auth IDs to `UserID` by `Users().Get`; `online_sessions` upserts by user. | Verified limitation |
| `implementation/internal/app/accounting_ingest.go:292-365` | Usage ingest parses `ev.UserID` as user ID, resolves `Users().Get`, locks user, writes user-scoped event, applies user-level quota. Unknown auth IDs create `unknown_user` gap and no bytes. | Verified limitation |
| `implementation/internal/agent/accounting_wal.go:266-335` | Agent WAL treats Core `/traffic` map key as `UserID`, emits `UsageEvent.UserID`; cursor map keyed by that ID. | Verified limitation |
| `implementation/internal/agentproto/protocol.go:296-365` | `UsageEvent.UserID`, `UsageGap.UserID`, `OnlineObservation.Counts map[string]int64`, `LocalUsageDelta.UserID`; no auth/subscription field. | Verified limitation |
| `implementation/internal/authd/types.go:101-130`; `authd/keys.go:104-224` | `SnapshotUser` has one credential + one `SubscriptionID`; `ValidateSnapshotPayload` rejects duplicate usernames (`seen` map) and only allows quota `SubjectType` `user`/`access_profile`, and `Format != 1`. | Verified limitation |
| `implementation/internal/authd/snapshot.go:121-137,204-327` | Snapshot cache indexes users by lowercased username; userpass lookup fetches one user; proxy scan scans user credentials; decision returns `UserID`. | Verified limitation |
| `implementation/internal/app/accounting.go:428-480`; `app/accounting.go:533-655` | Usage queries/aggregations and resets are user-scoped. | Verified limitation |
| `implementation/internal/app/platform.go:641-643` | User detail returns one `Subscription` (`GetActiveByUser`). | Verified limitation |
| `implementation/internal/app/plans.go:277-352` | `ApplySubscriptionPlan` updates user access profile/quotas and the single `GetActiveByUser` subscription. | Verified limitation |
| `implementation/internal/app/alerts.go:580-648` | Quota alerts evaluate user quotas; subscription expiry alert already lists subscriptions; user expiry alert is user-level. | Verified limitation |
| `implementation/internal/app/monitoring_live.go:130-160,187-188,287-293` | Live monitoring groups sessions/traffic by user ID. | Verified limitation |
| `implementation/web/src/views/UserDetailView.vue:46,270-302`; `SubscriptionsView.vue:199`; `PlansView.vue:157` | UI assumes one `activeSubscription`, blocks creation if active exists, and documents "One active subscription per user". | Verified limitation |
| `implementation/docs/{api-m8,operations-m8,persistence,subscriptions-and-client-config}.md`; `architecture/data-model.md:96,153` | Documentation encodes one-active-subscription invariant. | Verified limitation |
| `implementation/internal/store/storetest/contract_m8.go:41-62`; `api/subscriptions_test.go:135` | Existing contract/API tests assert duplicate active subscription conflicts. | Verified existing tests (not executed in this review) |

### 1.2 Existing request/control paths affected

- Creating a user creates one active user credential (`app/authd.go:316-419`) and optional user-subject quotas (`app/accounting.go:79-147`).
- Creating a subscription generates one token and returns URL paths (`app/subscriptions.go:184-277`); rendering selects one active user credential (`app/subscriptions.go:845-871`), selects user quotas/usage (`app/accounting.go:336-363`), and uses subscription token itself.
- Authd snapshot builder pushes full state every second via local coordinator (`server/authd_internal.go:416-449`); Agents pull state by server and push to node authd (`agent/authd_sync.go:81-145`).
- Agent usage/online/kick paths are all user-auth-ID-centric; `KickUser` enqueues `ops.CoreSessionsKickParams{AuthIDs: []string{userID}}` (`app/accounting.go:814-853`), and session kick validates `sessionID` as user (`app/accounting.go:858-889`).
- Backup/restore and master-key rotation assume existing schema/tables; new nullable columns and subscription-aware data affect backup restore/migration (`app/backup.go`, `install/restore.go`, `server/rotate_key.go`/tests).

## 2. Review of Phase 0.1 multiple-subscription design

### 2.1 Sound parts

- **Proposed design:** Keep `subscriptions.user_id` ownership; drop `uq_subscriptions_active_user`; add subscription-scoped status/expiry/quota/credentials/AuthID; make AuthID = subscription ID for subscription-bound credentials and preserve user ID for legacy user-bound identities; add snapshot v2 identities; subscription-scoped quotas/usage/online/reservations; add `KickSubscription` while preserving user kick; API/UI additive changes. This is directionally coherent.

### 2.2 Critical gaps / blocking issues

#### Blocking 1 — Legacy credential mapping and unique constraints are not exact
- **Verified limitation:** current `user_credentials` has `UNIQUE(tenant_id, lookup_hash)` and partial unique `uq_user_credentials_active (user_id, kind) WHERE status='active'` (`0003:66-81`). Existing H2MP can have at most one active `userpass` and one active `proxy_password` per user.
- **Phase 0.1 design:** says attach existing active credentials to the existing active subscription without changing secret/password, but does not specify:
  - whether both active credential kinds are attached to the same subscription (likely yes);
  - exact replacement unique indexes for legacy user-bound vs subscription-bound credentials (e.g. partial unique per subscription/kind and per user/kind legacy);
  - conflict policy if a user has active credential but no active subscription, or has an active subscription with no active credential;
  - how legacy `lookup_hash` values (computed with `tenant,user,kind,version`, not subscription) remain valid while new `lookup_hash` includes subscription ID; hash verification compatibility;
  - how `RotateUserCredential` and `GetActiveForUser` APIs change without breaking existing user credential rotation or accidentally rotating sibling subscription credentials.
- **Required correction:** provide exact before/after DDL, domain/repo validation, Authd hash verification compatibility rules, and migration mapping matrix with SQLite/PostgreSQL tests.

#### Blocking 2 — Quota migration/cloning precedence is not exact
- **Verified limitation:** quotas are user-subject or access-profile-subject (`domain/accounting_m7.go:12-22`; `store/migrations/sqlite/0003:100-117`), and `ListEnabledQuotasForUser` selects both (`store/sqlite/accounting.go:149-156`). `access_profile` quotas can affect many users/subscriptions.
- **Phase 0.1 design:** says migrate active user-subject quotas to subscription-subject and clone access-profile quotas "if needed", preserve legacy rows but prevent double evaluation; exact rule not specified.
- **Required correction:** exact rule per quota source:
  - existing user-subject quota for user with active subscription: move or clone to subscription-subject; decide whether legacy row stays disabled or retained for no-sub legacy auth;
  - existing access-profile quota: clone to subscription-subject for each active subscription (or define shared semantics, but owner requires independent per-subscription quota); preserve profile row for legacy/no-sub identity; prevent double evaluation;
  - existing users with no active subscription and user quotas: preserve legacy user-scoped behavior;
  - `usage_resets`/window anchor semantics: exact mapping of user resets to subscription resets; decide whether current-period usage is counted from original reset or reset at migration; preserve used/reserved traffic;
  - quota period/window usage backfill (see Blocking 4).
- Without this, quota isolation and existing user quota behavior cannot be guaranteed.

#### Blocking 3 — Legacy user status/expiry/quota-exceeded mapping is not exact
- **Verified limitation:** `users.status` supports `active|disabled|expired|quota_exceeded|deleted`; `users.expires_at` and status are enforced globally in auth (`app/authd.go:1206-1230`); sweep sets user expired/quota-exceeded and kicks user (`app/accounting_ingest.go:631-680,915-998`); subscription status only `active|revoked`.
- **Phase 0.1 design:** says copy `users.expires_at` to subscription expiry if absent and do not let one subscription expiry block others, but explicitly says existing user `expired`/`quota_exceeded` mapping "requires explicit backfill/verification" and remains open in doc 08 §2.3.
- **Required correction:** an exact mapping table for all combinations:
  - `disabled`/`deleted` user → remain account-level disabled/deleted; all subscriptions denied; do not silently reactivate; define whether existing active subscriptions remain active or become revoked/disabled in DB? likely remain rows but account-denied; explicit;
  - `expired` user with active subscription → preserve non-service state; likely set subscription `expired`/expiry boundary while keeping user account active for admin/other future subscriptions; or preserve user-level account expiry separately. Must define exact target fields and notification/audit;
  - `quota_exceeded` user with active subscription and user quota → migrate quota to subscription and set subscription quota_exceeded (or preserve effective denial) while not setting user account status blocking siblings; exact;
  - active subscription with past `subscriptions.expires_at` vs user active → preserve effective expired service and show/handle states;
  - active subscription with `users.expires_at` in past/future; expired user with no active subscription; user with no active subscription but legacy credentials (keep legacy AuthID behavior);
  - existing `subscription status revoked` rows remain revoked; no active subscription creation automatically for users with no subscription.
- Blocking because wrong mapping either breaks existing accounts or changes security behavior.

#### Blocking 4 — Usage/online/reservation/accounting attribution migration is not exact
- **Verified limitation:** `traffic_usage_events` has `user_id` only; buckets PK includes user; `online_sessions` PK user; `quota_reservations` user; `usage_resets` user; `offline_overruns/conflicts` user; connection reservations already subscription-scoped (`0006`, `0015`). Existing usage/reservation totals must be preserved for quotas and client `Subscription-Userinfo`.
- **Phase 0.1 design:** proposes nullable subscription columns and says historical rows may remain null or be backfilled when unambiguous; "design decision/verification required"; does not give exact SQL/backfill windows or handling for events spanning old/new auth IDs, counters/cursors, existing reservations/online evidence, or quota windows.
- **Required correction:**
  - define exact new columns/PK/indexes (SQLite/PostgreSQL) including nullable legacy marker (empty string vs null), no nullable PK issue;
  - exact backfill: for each user with one active subscription, map existing current-window usage/resets/reservations to that subscription; all-time/total quota usage must include historical bytes as needed; offline overruns/conflicts mapping;
  - online sessions: ephemeral; define mapping to active subscription or expiration/reconciliation at migration; existing connection reservations already point to subscription IDs; verify;
  - existing `traffic_usage_buckets` rollups/PK rebuild preserving all rows and queries; `UsageBytes` now sums events + day rollups; if both are migrated carefully avoid double count (note existing query already sums events + day granularity buckets; migration must preserve exact semantics);
  - `agent_usage_checkpoints`/WAL cursors: old Core auth ID = user ID, new AuthID = subscription ID; define migration/reset behavior and gaps so no bytes are invented/lost; offline agent state handling.
- Without exact migration, quota preservation and `Subscription-Userinfo` correctness cannot be proven.

#### Blocking 5 — Subscription deletion FK/API/audit/history semantics and external effects
- **Verified limitation:** `subscriptions` is referenced by `subscription_delivery_stats` (`0013:9`), `connection_reservations` (`0015:10`), and commerce future tables; `DELETE /api/v1/subscriptions/{id}` revokes (retains row) (`app/subscriptions.go:444-478`); `DeleteUser` soft-deletes only (`app/authd.go:648-699`). No hard-delete service. Existing usage/accounting rows reference user/instance, not subscription.
- **Phase 0.1 design:** proposes real `DeleteSubscription` with nullable usage history, cascading ephemeral stats/reservations, preserving user/claim, plus outbox kick; but exact FK constraints/indexes/delete actions, handling active credentials (`user_credentials.subscription_id`), existing active connection reservations/kick targeting, and audit/history semantics are not fully specified; existing API path/permission naming is left open.
- **Required correction:** exact DDL FK actions and deletion transaction steps; distinct operation/path/permission; behavior if deletion races with auth/usage/kick; treatment of delivery stats/accounting history; external Authd/Agent kick outbox/reconciliation; tests.

#### Blocking 6 — Existing APIs/workers/UI assumptions incomplete
- **Verified locations:** `GetActiveByUser` used in `app/subscriptions.go:233`, `app/connection_limits.go:195`, `app/authd.go:1391`, `app/authd.go:1723`, `app/platform.go:641`, `app/plans.go:327`; docs/tests/UI references listed in §1.1. Phase 0.1 identifies most but not all secondary effects:
  - `app/accounting.go` usage query/export/reset APIs are user-scoped; `app/alerts.go` quota alerts user-level; `app/monitoring_live.go` user-grouped; `app/dashboard.go`/analytics user-level; `app/plans.go` bulk subscription actions may need per-sub verification; `app/accounting_ingest.go` `applyQuotaAfterUsageTx` sets user quota_exceeded; `app/accounting_ingest.go:515-570` online; `app/accounting.go:814-853` kick uses user ID; `app/accounting.go:893+` accounting targets; `agent` WAL/local offline accounting; `web` UserDetail/Subscriptions/Plans views; `internal/docs` stale docs; `api/subscriptions_test.go`, `storetest/contract_m8.go`, `app/connection_limits_test.go`, `app/accounting_test.go` encode assumptions.
  - `app/accounting_ingest.go:605-1007` sweep operates per user statuses and must split account-level vs subscription-level transitions.
  - `app/authd.go:1811-1920` state builder loads users/credentials and one subscription; needs replace with identities.
  - `app/monitoring_live.go`, `app/analytics.go`, `app/dashboard.go`, `app/alerts.go` require subscription-aware filters/aggregations for independent visibility (or explicit user-aggregate + subscription detail semantics).
- **Required correction:** complete file/function-level change inventory with acceptance tests; do not assume only DB constraint change.

### 2.3 Legacy migration review — what is missing for an exact strategy

The Phase 0.1 document gives a reasonable high-level sequence (preflight backup, schema, backfill, enable multi-sub, verify) but is not yet an exact migration specification:
- No exact preflight SQL/integrity query list; no handling for inconsistent legacy rows (e.g. user `status='active'` with expired subscription, `status='expired'` with future subscription, active/referenced subscription with deleted user, missing/duplicate active credentials, orphan/disabled quota rows, usage/reservation rows for deleted users).
  - Existing FKs reduce some orphans but do not prevent status inconsistency; FKs and checks verified in `0003`/`0006`/`0015`.
- No exact migration ordering with table rebuilds and FK disable/rebuild behavior on SQLite vs PostgreSQL; no transaction boundaries per migration/backfill batch or restart safety; no exact handling of huge usage tables (batch/backfill strategy).
- No exact data integrity post-checks and acceptance queries (counts of active subscriptions per user, credential binding, quota equivalence, used bytes equivalence per quota window, reservation sums, expiry equivalence, auth/usage smoke tests).
- No exact rollback/recovery strategy: forward-only migrations mean old binary refuses newer schema (`ProblemSchemaNewer`); recovery requires pre-upgrade backup + binary rollback/offline restore; the design should specify restore procedure with bot stopped, master key custody, and post-restore validation. Backup/restore mechanisms exist (`backup/archive.go`, `install/restore.go`, `docs/backup-and-recovery.md`) but no migration-specific test plan.
- No exact default subscription creation rule; correctly, Phase 0.1 says do not simply create one for every User. Need explicit rule:
  - existing active subscription remains; no new subscription for users without one;
  - existing revoked subscriptions remain;
  - no auto-create for legacy standalone users; legacy user-bound credential remains.
- **Classification:** **Blocking issue** — cannot safely implement Phase 1A migration until exact mapping/preflight/rollback/tests are specified.

## 3. Proposed correction summary

1. Add a normative migration specification (tables/columns/constraints/FK actions/order/preflight/post-check SQL) with separate SQLite/PostgreSQL DDL and data backfill rules.
2. Resolve legacy credential binding/unique-index/hash compatibility explicitly.
3. Resolve quota conversion/cloning/window usage/reset/reservation exact mapping.
4. Resolve user status/expiry/quota-exceeded mapping with explicit security-preserving behavior.
5. Resolve usage/online/bucket/offline/Gap migration and auth-ID transition.
6. Resolve hard-delete FK/API/audit/external kick semantics and exact tests.
7. Provide exact affected function/file/UI/doc/test inventory and update tests from one-active expectations to multi-sub isolation plus legacy compatibility.

## 4. Evidence required before Phase 1A can start

- Approved normative migration/backfill/rollback specification.
- Seeded migration fixtures covering all legacy combinations (active/expired/revoked/quota-exceeded/disabled/deleted users, credentials kinds, quotas user/profile, usage/reservations/online, expired subscriptions) on SQLite and PostgreSQL.
- Preflight/post-check scripts/tests and recorded results.
- Evidence that existing credential secrets/lookup hashes remain valid and existing client links continue to work after migration (real Core/client tests).
- Explicit rollback/restore drill evidence from pre-migration backup.
- No claim of production compatibility without these results; currently **NOT VERIFIED**.
