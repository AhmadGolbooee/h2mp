# 03 — Multiple Subscriptions per H2MP User (Phase 0.1)

**Status:** Technical design only; no schema/service/API changes implemented.  
**Owner decision E:** One H2MP `ClientUser` must be able to own multiple independent subscriptions; do **not** create a separate H2MP User per subscription. Each subscription independently maintains link, status, quota, expiration and connection limit. Existing H2MP users and subscriptions must remain compatible.

This document identifies every existing one-active-subscription assumption located in the repository and defines the complete cross-component design.

---

## 1. Current state — verified from source

### 1.1 Subscription schema and domain

| Finding | Evidence |
|---|---|
| Subscription belongs to one H2MP user; fields include `user_id`, `access_profile_id`, token prefix/hash/ciphertext, `status`, formats, `expires_at`, `max_concurrent_connections`, `created_at`, `updated_at`, `version` | `implementation/internal/domain/subscription.go:98-123`; migration `0003_users_accounting.sql:168-182`, `0007`, `0014`, `0015` |
| Status is a closed enum `active|revoked` | `domain/subscription.go:9-19` |
| **Database enforces one active subscription per user** via partial unique index `uq_subscriptions_active_user ON subscriptions(user_id) WHERE status='active'` | `store/migrations/sqlite/0003_users_accounting.sql:184`; `store/migrations/postgres/0003_users_accounting.sql:184` |
| Repository exposes `GetActiveByUser` returning one row | `store/subscription.go:23-35`; `store/sqlite/subscription.go:108-115`; `store/postgres/subscription.go:97` |
| Create path rejects a second active subscription (`user already has an active subscription`) | `app/subscriptions.go:233-235`; `store/sqlite/subscription.go:80-86` |
| Create path has one active credential per user/kind, and renderer selects one active credential for the user | `store/migrations/sqlite/0003_users_accounting.sql:66-81`; `app/authd.go:235-285`; `app/subscriptions.go:845-871` |
| Existing API documents one active subscription; UI explicitly says one active subscription per user and user detail shows one subscription | `implementation/docs/api-m8.md:11-17`; `web/src/views/SubscriptionsView.vue:199`; `web/src/views/UserDetailView.vue:46,270-302` |
| Existing tests assert duplicate active subscription conflict and single `GetActiveByUser` | `store/storetest/contract_m8.go:41-62`; `api/subscriptions_test.go:135` |
| Existing architecture data model chose “one active subscription per user” | `architecture/data-model.md:96,153` |

### 1.2 Authentication, Authd and credentials

| Finding | Evidence |
|---|---|
| Client auth identifies a **user** from credential; Core callback receives `auth` string only (`username:password` for userpass or single proxy password) | `authd/types.go:186-191`; `app/authd.go:1299-1341`; `authd/snapshot.go:204-244` |
| Live decision returns `CPDecisionResponse.ID = user.ID`; Core uses this `id` as the traffic/online auth key | `app/authd.go:1343-1346`; `authd/daemon.go:912-946,1071-1075`; `authd/snapshot.go:295-298` |
| `verifyDBUserpass` looks up one active userpass credential per user; `verifyDBProxy` looks up credential by password hash and returns user | `app/authd.go:1232-1263`; `store/store.go` credential repository; migration `0003:66-81` |
| Snapshot user contains one credential and one subscription (`SubscriptionID`, `MaxConcurrentConnections`) plus user-level quotas/reserved bytes | `authd/types.go:101-116`; `app/authd.go:1696-1769` |
| Snapshot cache maps users by username; proxy scan scans user credentials; decision returns user ID | `authd/snapshot.go:121-137,204-327` |
| Offline limited-subscription enforcement uses the single `SnapshotUser.SubscriptionID`/`MaxConcurrentConnections`; fails closed when live CP unavailable | `authd/snapshot.go:299-304`; `authd/types.go:57-63`; `authd/offline_test.go:13-59` |
| Authd state is pushed from CP (`BuildAuthdState`) and fetched by Agents for their server | `server/authd_internal.go:343-432`; `app/authd.go:1811-1824`; `agent/remote_client.go:363-365`; `agent/authd_sync_test.go` |
| Kick tasks target `AuthIDs: []string{userID}`; session kick endpoint validates `sessionID` as a user ID | `app/accounting.go:814-853,858-889` |
| Audit decision event carries `UserID` only (no subscription ID) | `authd/types.go:242-259`; `app/authd.go:1656-1673` |

### 1.3 Quotas, usage, online evidence, connection limits

| Finding | Evidence |
|---|---|
| Quota subject types are only `user` or `access_profile`; unique active quota per `(tenant, subject_type, subject_id, period)` | `domain/accounting_m7.go:12-22`; migration `0003:100-117`; `0006:5-29` |
| Quota evaluation loads quotas for user + access profile and usage summed by `user_id` | `app/accounting.go:336-363`; `store` accounting queries; `domain/accounting_m7.go:205-270` |
| Usage events have `user_id` (FK users) and instance; buckets PK is `(tenant_id,user_id,instance_id,bucket_start,granularity)` | migration `0003:119-151`; `0006:31-37` |
| Usage ingest validates `ev.UserID` as UUIDv7 user ID and checks user exists; unknown user records gap | `app/accounting_ingest.go:187-229,292-345` |
| Quota reservations are user-scoped (`user_id`) with user lock; `LockUser` serializes | `domain/accounting_m7.go:315-378`; `0006:63-91`; `store/postgres/accounting.go:384-389` |
| Online sessions PK is `(tenant_id,instance_id,user_id)`; online evidence is per user | `0006:117-128`; `app/accounting_ingest.go:515-570` |
| Connection reservations already have `subscription_id` and per-subscription limit enforcement, but live auth decision finds the subscription via `GetActiveByUser` and observed-deficit reconciliation also uses `GetActiveByUser` | `0003`/`0015` connection_reservations schema; `domain/connection_limits.go`; `app/connection_limits.go:19-112,194-205`; `app/authd.go:1387-1451` |
| Quota exhaustion with `disable` changes **user** status to `quota_exceeded`, kicks user; expiry sweep changes **user** status to `expired` and kicks user | `app/accounting_ingest.go:449-513,631-680,915-998`; `app/authd.go:1482-1510` |
| Monitoring live groups sessions/traffic by user ID; dashboard/quota alerts operate on users | `app/monitoring_live.go:130-160,187-188,287-293`; `app/alerts.go:580-648`; `app/dashboard.go` |

### 1.4 Other single-subscription assumptions

| Location | Assumption / impact |
|---|---|
| `app/platform.go:641-643` | `GetUserDetail` returns a single `Subscription *Subscription` (not a list) |
| `app/plans.go:327-345` | `ApplySubscriptionPlan` updates only the single `GetActiveByUser` subscription; applies user-level access profile/quotas |
| `app/alerts.go:621-633` | Subscription-expiry alert already lists subscriptions (multiple-safe), but user-expiry alert remains user-level |
| `app/accounting.go:428-480` | Usage resets are user-scoped (`usage_resets.user_id`) |
| `app/subscriptions.go:759-889` | Renderer loads user active credential/quotas by user; subscription output includes user username/credential |
| `web/src/views/UserDetailView.vue:46,270-302` | UI has one `activeSubscription`; create blocked when active exists |
| `web/src/views/SubscriptionsView.vue:199` | UI copy and creation modal imply one active per user |
| `web/src/views/PlansView.vue:157` | Plan application replaces user quotas and updates active subscription |
| `implementation/docs/{api-m8,operations-m8,persistence,subscriptions-and-client-config}.md`, `architecture/data-model.md` | Documented one-active invariant; must be updated during implementation |
| `store/storetest/contract_m8.go`, `api/subscriptions_test.go`, `app/connection_limits_test.go` | Tests encode one-active behavior and will need compatibility/multi-sub coverage |
| `app/accounting.go:893+` / `agentproto`/`agent/accounting_wal.go` | Accounting targets/usage pipeline treats Core auth ID as H2MP user ID; must become subscription-aware |

---

## 2. Proposed H2MP data model for multiple subscriptions

### 2.1 Subscription ownership and identity

- `subscriptions.user_id` remains the owning H2MP `ClientUser`. A user may have 0..N subscription rows.
- Remove partial unique index `uq_subscriptions_active_user`; replace with indexes `(tenant_id,user_id,status)`, `(tenant_id,user_id,created_at)`, and token unique index (existing `token_hash UNIQUE`).
- Each subscription has its own existing fields: `id`, `access_profile_id`, `token_prefix/hash/ciphertext`, `status`, `formats`, `expires_at`, `max_concurrent_connections`, `version`, timestamps. Each is independently mutable/rotatable/revocable/deleted.
- Add subscription lifecycle statuses needed for independent lifecycle:
  - `active` — eligible (subject to expiry/quota checks);
  - `expired` — expiry sweep marked expired (or derived; design stores explicit state to avoid user-wide expiry);
  - `quota_exceeded` — subscription-scoped quota action `disable` exhausted;
  - `revoked` — admin/customer revocation retained for history;
  - `deleted` is represented by actual row deletion (owner decision B), not a persisted status; audit/usage/commerce claim history retains evidence.
  - Existing rows with `active|revoked` remain valid. `SubscriptionStatus.Valid()` and UI/API enum are extended additively; migration does not rewrite existing statuses except optional backfill documented in §6.
- Optional H2MP subscription display metadata: `label`/`display_name` (nullable) so the panel/user can distinguish subscriptions. Commerce product snapshot/label lives in commerce tables; H2MP must not become commerce authority.
- `subscriptions` hard delete capability (owner B):
  - Add transaction-aware `DeleteSubscription` service with explicit admin/internal permission; does **not** delete `users` row.
  - In one DB transaction: validate ownership; revoke/delete subscription-bound credentials (only this subscription's credentials, not other subscriptions); release/delete active connection reservations for this subscription; delete subscription row; audit `subscription.deleted` with user/subscription/product snapshot references from caller; write `external_effect_outbox` intent for its auth identity (kick/enforcement target captured before row removal). External Authd/Agent/Core kick/enforcement is not atomic with the DB transaction: it is dispatched/retried/reconciled after commit; if it fails temporarily, DB state remains authoritative and the pending external effect is retried/reconciled, with no claim of cross-system atomicity.
  - Foreign keys/history:
    - `subscription_delivery_stats`: delete/cascade rows for deleted subscription (aggregate delivery stats only; no financial value) or make FK `ON DELETE CASCADE`; audit remains.
    - `connection_reservations`: delete/cascade for deleted subscription (ephemeral); no orphan.
    - Usage/accounting history (`traffic_usage_events`, `traffic_usage_buckets`, `quota_reservations`, `online_sessions`, `usage_resets`, `offline_overruns/conflicts`): retain historical rows with `subscription_id` set NULL/logical reference or leave nullable; do not cascade-delete accounting history. Historical user totals remain available; subscription-specific queries after deletion show history only if retained.
    - Commerce tables (`gift_claims`, `commerce_subscription_links`, `order_fulfillments`): store nullable logical `h2mp_subscription_id` with snapshot; `ON DELETE SET NULL` where FK is used; claim uniqueness/history remains permanent. Gift claim row is never deleted.
    - Audit events are immutable and not FK-linked.
  - Existing `DELETE /api/v1/subscriptions/{id}` remains revoke (backward compatibility). Add new explicit permanent-delete operation (e.g. `POST /api/v1/subscriptions/{id}/delete` or internal bot API operation) with `subscription:delete` permission/step-up/confirmation; exact API path to be finalized during implementation.

### 2.2 Per-subscription credentials and authentication identity

**Problem:** Existing H2MP authentication identifies a `ClientUser` from one credential; Core callback returns `id=user.ID`, and all traffic/online/kick uses that user ID. With multiple subscriptions sharing one user credential, H2MP cannot determine which subscription a connection belongs to, nor independently enforce quota/expiry/connection limits or attribute usage.

**Proposed design:**

1. Extend `user_credentials` with nullable `subscription_id` FK `subscriptions(id)` (NULL = legacy user-bound credential; non-null = subscription-bound credential).
   - Existing unique active per `(user_id,kind)` is replaced by:
     - legacy user-bound: at most one active per `(user_id,kind)` where `subscription_id IS NULL` (preserve legacy behavior);
     - subscription-bound: at most one active per `(subscription_id,kind)` (and unique `(tenant_id,lookup_hash)` remains global).
   - Domain `UserCredential` gains `SubscriptionID *ID`; validation requires subscription tenant/user consistency; secret AAD includes credential ID/tenant/subscription; lookup hash for HMAC credentials should include subscription ID (new credential version/format) while preserving legacy hash verification for existing rows.
   - New subscription creation generates/assigns a subscription-bound credential for the subscription (per kind chosen by profile/create flow; at minimum `userpass` or `proxy_password`); renderer selects the **subscription's** active credential, falling back to legacy user credential only for legacy rows not yet migrated.
2. **Stable subscription authentication identity:**
   - For subscription-bound credentials, the authenticated subject is the subscription; Core callback `id` (auth ID) must be a stable UUID unique per subscription. Use the **subscription ID itself** as `AuthID` (UUIDv7, already valid H2MP ID). For legacy user-bound credentials, `AuthID = user.ID` (preserve existing behavior).
   - Authd live decision returns `AuthID` (and `SubscriptionID` when subscription-bound) in `CPDecisionResponse`; `Decision` and `DecisionEvent` carry both `AuthID`/`SubscriptionID` and resolved `UserID`.
   - Core `/traffic` and `/online` stats keys are now opaque auth IDs: subscription ID for subscription identities, user ID for legacy identities.
3. **Credential lookup for multiple credentials per user:**
   - `userpass` (`username:password`): look up user by username, iterate active credentials for that user (subscription-bound and legacy), verify password; matching credential identifies subscription. Passwords must be unique per subscription/credential; never share one password across subscriptions.
   - `proxy_password` (single secret): global unique keyed lookup hash identifies credential directly (existing mechanism), then load subscription if `subscription_id` non-null.
   - If multiple subscriptions share same userpass username, verify only the matching credential; ambiguous/shared password must be rejected/rotated.
4. **Authd snapshot v2 (signed):**
   - Canonical proposed payload format `Format=2` adds `Identities []SnapshotIdentity` (and retains `Users []SnapshotUser` only as legacy compatibility data; new authd uses `Identities` when Format=2):
     ```text
     SnapshotIdentity {
       AuthID, UserID, Username, SubscriptionID?
       UserStatus, UserExpiresAt?          // account-level admin/account state
       SubscriptionStatus?, SubscriptionExpiresAt? // active|expired|quota_exceeded|revoked
       Credential {Kind,Version,Status,ExpiresAt?,VerifierType,Verifier}
       MaxConcurrentConnections, Quotas[], ReservedBytes, GapBlocked, AuthdQuotaState?
     }
     ```
   - Authd cache maps usernames to `[]SnapshotIdentity` for userpass verification and scans all proxy identities; offline decision returns matching `AuthID`/`SubscriptionID`/`UserID` and enforces subscription status/expiry/quota/connection-limit rules. Limited subscription identities fail closed offline when live authority unavailable (existing policy).
   - State builder (`BuildAuthdState`, `buildSnapshotUsersForInstance`) emits one identity per active subscription-bound credential plus legacy user-bound identity entries (AuthID=user ID). Snapshot size bound (currently `MaxSnapshotBytes = 2MB`, `authd/types.go:20`) must be tested with many subscriptions; bounded snapshot limits/large-install behavior must be verified or raised in a coordinated authd/Agent release.
   - Authd old/new rollout is capability-gated; do not send Format=2 to an authd that has not advertised `authd-snapshot-v2`.
5. **Backward compatibility/rollout:**
   - Existing single-active-subscription users: migration attaches their existing active credential(s) to that subscription without changing secret/password, so existing client links/credentials continue working; AuthID changes from user ID to subscription ID for new connections. Existing open connections remain under old Core auth ID until reconnect; stats cursor reset handled by Agent run/cursor logic (new auth ID is a new key; old key may stop appearing; no invented bytes). Verify kick behavior during transition.
   - Users with no active subscription / legacy admin-created standalone users keep legacy user-bound credential/AuthID behavior.
   - Agents/authd on remote nodes must support snapshot v2 and auth-ID usage attribution. Capability negotiation via existing heartbeat `Capabilities` (`agentproto/protocol.go:156-165`) is required; CP must not enable multiple subscription identities on a node whose authd/agent lacks v2 capability. Rolling upgrade order: CP/binary support first, upgrade node Agents/authd (signed update waves) then enable multi-subscription creation for affected users; exact gating must be implemented and tested.

### 2.3 Quotas and usage per subscription

- Extend quota subjects to include `subscription`: `traffic_quotas.subject_type CHECK ('user','access_profile','subscription')`; `subject_id` is subscription ID for subscription quotas. Keep `user`/`access_profile` for legacy compatibility.
- Each subscription owns independent enabled quota rows (period/limit/action/reset anchor). Creation/product/plan applies quota definitions by creating subscription-subject quotas; never shares one mutable quota row between subscriptions.
- Migration:
  - For users with one active subscription, migrate enabled user-subject quotas to subscription-subject rows for that subscription (preserving limit/reset/action), and clone access-profile quotas into subscription-subject rows if present so one subscription's usage cannot exhaust another. Keep legacy rows disabled/retained for legacy user-bound auth only if needed; migration must avoid double evaluation.
  - New subscriptions receive quotas derived from product/plan/access profile; each has its own row/version.
- Usage events/buckets:
  - Add `subscription_id` nullable (FK/logical, `ON DELETE SET NULL`) to `traffic_usage_events`; add `auth_id` or use resolved `subscription_id`/`user_id` fields. Usage ingestion resolves AuthID: if AuthID matches a subscription ID, set `subscription_id` and `user_id` from subscription; else if matches a user ID (legacy), set `user_id` with subscription_id NULL/legacy active mapping.
  - `traffic_usage_buckets` add `subscription_id`/`subscription_key` and include in PK/indexes for subscription-scoped rollups; retain user_id for user aggregate views. SQLite nullable PK issue: use `subscription_id TEXT NOT NULL DEFAULT ''` or composite with explicit legacy marker; design choice must be verified in both dialects.
  - `quota_reservations`: add `subscription_id` nullable; quota evaluation for subscription identity filters usage/reservations by subscription_id; lock per user/subscription as needed (PostgreSQL advisory lock keyed user/subscription; SQLite serialized).
  - `usage_resets`: add `subscription_id` nullable; subscription reset only affects that subscription; user reset legacy/all behavior must be defined/backward compatible.
  - `online_sessions`: add `subscription_id` nullable; PK becomes `(tenant_id,instance_id,auth_id/subscription_id)`; legacy rows keyed by user_id; monitoring/live and connection reconciliation group by subscription identity.
  - `offline_overruns`/`offline_conflicts` and authd offline accounting reports carry `AuthID`/`subscription_id` so offline enforcement can be per subscription; protocol DTOs extended additively/versioned.
  - Gaps remain user/instance-scoped but include optional subscription_id/auth_id in metadata where relevant; open gap affecting user/instance still fails closed for affected subscription/user per existing policy.
- Quota action semantics for subscription-scoped quotas:
  - `disable`: set **subscription** status `quota_exceeded` (not user status) and kick only that subscription's AuthID; other subscriptions of same User remain unaffected.
  - `block_auth`: deny auth for that subscription when quota exhausted; no status change/kick (preserve existing action meaning).
  - `notify_only`: record/audit, do not block.
  - Legacy user-level quotas continue to govern legacy user-bound auth; for users with subscription-scoped quotas, do not set global `users.status=quota_exceeded` because that would block sibling subscriptions.
- Expiry:
  - Subscription `expires_at` is authoritative for that subscription; sweep marks subscription `expired` and kicks its AuthID only.
  - `users.expires_at` remains an optional account-wide/legacy hard expiry (admin suspension/account expiry). For migration of existing users with `users.expires_at` and one active subscription, copy expiry to subscription if subscription expiry absent; do not let one subscription expiry set user `expired` and block other subscriptions. Existing user status `expired`/`quota_exceeded` migration mapping requires explicit backfill/verification (see §6 and open issues).

### 2.4 Connection limits

- `connection_reservations` already carries `subscription_id` and enforces per-subscription limit across linked interfaces (`app/connection_limits.go:14-112`).
- Change auth decision and observed-deficit reconciliation to use the authenticated subscription identity, not `GetActiveByUser`:
  - live decision: reserve for matched subscription; denied/expired/revoked subscription gets no slot; user account disabled/deleted still blocks all;
  - observed reconciliation: Core `/online` key is AuthID; resolve subscription identity; create/renew/release reservations for that subscription; legacy AuthID=user ID maps to legacy/active single subscription compatibility path only.
- Update `sweepConnectionReservationsTenant` to check subscription status/expiry/quota and release slots for only affected subscription; never release sibling subscriptions' slots.

### 2.5 Agent and Authd protocol changes

- `agentproto.UsageEvent`/`OnlineObservation`/`UsageGap` and agent WAL must carry AuthID/subscription identity:
  - Canonical proposed v2 wire change: add required `AuthID` (UUIDv7 string) to usage events, online counts remain keyed by AuthID strings, and user-scoped gaps add optional `AuthID`; keep legacy `UserID` field for backward event compatibility but new Agents set it empty/derive only on CP. CP resolves `AuthID` to `(user_id, subscription_id?)` inside the ingest transaction.
  - Core `/traffic` and `/online` maps are keyed by opaque AuthID; Agent must not assume key is a user ID. Persist WAL cursors keyed by `(instance_id, auth_id)`; migrate existing WAL state keys as legacy `auth_id = user_id`.
  - `agent/accounting_wal.go:295-335` currently treats Core key as `UserID`; update event/online/gap DTOs and add `UsagePayloadHashV2` (domain version includes `AuthID`; legacy v1 hash accepted for legacy events only). New Agent sends v2; CP accepts v1 legacy events (`AuthID` absent -> `UserID`).
  - `agentproto` capabilities `usage-auth-id-v2` and `authd-snapshot-v2` advertised via heartbeat/enroll (`agentproto/protocol.go:105-165`); CP gates multi-subscription authd state and subscription creation for users whose linked node lacks v2 capability. Upgrade order: CP first (accepts legacy), then signed Agent/authd bundles; old CP rejects new fields until upgraded.
  - Agent accounting target/usage upload remains bounded; new fields validated (`AuthID` UUIDv7, subscription resolution; reject forged/unknown AuthIDs with gap/denial, never invent user).
- CP `IngestUsageBatch` resolves AuthID to `(user_id, subscription_id)` inside transaction; rejects forged/invalid IDs/gaps; updates subscription-scoped quota evaluation; event uniqueness/idempotency retained.
- `authd` CP internal decision API (`/internal/authd/v1/decision` etc.) DTOs add `AuthID`, `SubscriptionID`, `UserID`; `DecisionEvent` audit includes subscription_id; existing fields retained for compatibility where possible.
- `BuildAuthdState`/`BuildAuthdStateForServer` emit v2 snapshots; local/remote Agent sync and authd control state apply must negotiate format/capabilities; `authd.SnapshotFormat` bump (from 1) and tests for old/new compatibility.
- Kick operations: `ops.CoreSessionsKickParams.AuthIDs` must use AuthID(s). Add subscription kick service (`KickSubscription`) targeting only that subscription's AuthID; `KickUser` targets all AuthIDs belonging to the user (all subscription identities + legacy user identity) with one task per instance/target. Update `TargetID` uniqueness to include auth ID; existing user kick API semantics preserved as all-connections-of-user.

### 2.6 API and UI impact

| API/area | Current behavior | Proposed change |
|---|---|---|
| `POST /api/v1/subscriptions` | Creates single active subscription; 409 if active exists; body `{user_id, formats?, expires_at?, max_concurrent_connections?}` (`api-m8.md:12`) | Allow multiple active subscriptions per user; create subscription-bound credential atomically in DB transaction; return token/links for the new subscription; add optional label/product reference (admin only); no user-wide conflict. Existing single-sub client compatibility must be verified by migration/runtime evidence, not assumed. |
| `GET /api/v1/subscriptions/{id}` | Single subscription metadata | Per-subscription; include subscription status/effective expiry/quota summary/auth identity metadata (non-secret). |
| `PATCH /api/v1/subscriptions/{id}` | Formats/expiry/limit with `If-Match` | Same per-subscription; add atomic renewal/add-time and quota add-volume operations via service/internal API; preserve link. |
| `DELETE /api/v1/subscriptions/{id}` | Revoke (retain row) | Preserve revoke semantics; add explicit permanent delete operation for gift/admin purge with permission/step-up; never delete H2MP User. |
| `GET /api/v1/users/{id}/detail` | Returns single `subscription` field | Return `subscriptions[]` (multiple); keep deprecated `subscription` field for backward compatibility if schema/API contract requires (e.g. first active) with documentation; update UI to list all. |
| User quota/usage endpoints | User-scoped `/users/{id}/quota`, `/users/{id}/usage` | Preserve user aggregate/legacy; add subscription-scoped quota/usage endpoints (e.g. `/subscriptions/{id}/quota`, `/subscriptions/{id}/usage`) and optional filters; ensure quota writes target one subscription atomically. |
| Subscription usage/render/QR/public endpoints | Render/usage already per subscription token/id; usage header uses user usage/quota | Per-subscription quota/usage calculation; public token delivery validates its own subscription status/expiry/quota; `Subscription-Userinfo` reports that subscription's total/used/expiry. |
| Subscription plans | Apply to user; replaces user quotas and updates single active sub (`app/plans.go:277-352`) | Keep legacy plan apply for user/legacy; add explicit target subscription/creation semantics; no implicit mutation of sibling subscriptions. |
| Credentials API | `POST /users/{id}/credentials/rotate` rotates user-level active credential(s) | Preserve legacy behavior for user-bound creds; add subscription credential rotation (per-subscription) so rotating one subscription link/credential does not break sibling subscriptions. User credential rotate must not revoke sibling subscription credentials unexpectedly; define admin UI. |
| `KickUser`/sessions API | Auth ID is user ID | Accept/return subscription AuthID for session records; user kick remains all identities; instance session list shows AuthID/subscription/user. |
| Dashboard/alerts/analytics/forecast | User/subscription aggregates; alert expiry per subscription partly works; quota alerts user-level | Update quota alerts to evaluate per subscription; expiry alerts per subscription; dashboard counts subscriptions (already); forecast lists all user subscriptions; avoid global user expiry alerts for subscription expiry. |
| Web UI | One active subscription on user detail; “One active subscription per user” copy; plans warning | User detail shows list with add/create/rotate/revoke/delete per subscription, per-subscription status/expiry/quota/usage/connections; SubscriptionsView updates copy/filters; PlansView updates target semantics; user account expiry label clarified. |
| Audit/events | Subscription events resource ID; user-level kick audit | Add `subscription.deleted`, per-subscription credential rotation/expiry/quota events; metadata includes `user_id` and `subscription_id`; audit actor/resource preserved. |
| Existing docs/tests | One-active docs/tests | Update `api-m8.md`, `operations-m8.md`, `persistence.md`, `subscriptions-and-client-config.md`, `architecture/data-model.md`, contract tests; add multi-sub tests. |

### 2.7 Backward compatibility

- **Target compatibility (must be proven by migration and runtime evidence; not yet verified):** existing users/subscriptions remain valid; existing subscription IDs, tokens, formats, links, expiry, max-connections and credentials are preserved through migration.
- Existing tokens do not encode user ID; renderer resolves subscription by token hash. Changing Core AuthID to subscription ID must not change subscription URLs/credentials; existing clients must reconnect and receive/attribute new AuthID stats correctly — requires real Core/Agent/Authd verification; no production compatibility claim without evidence.
- Legacy clients using user-bound credentials (users without subscription mapping) keep AuthID=user ID and user-scoped quota/usage behavior; migration/rollback tests required.
- Existing API responses: adding `subscriptions[]` is additive; retaining legacy `subscription` field prevents breaking existing UI/CLI consumers where feasible.
- Existing backups: schema version upgrades via forward-only migrations; restore migrates to current schema; pre-upgrade backup required. Older binary refuses newer schema (`ProblemSchemaNewer`).

---

## 3. Migration strategy for existing installations

No migration is created now. Proposed safe migration:

1. **Preflight/backup:** verify schema 17; create verified encrypted backup; test restore drill; snapshot list of users/subscriptions/credentials/quotas/usage.
2. **Schema phase (migration 0018+):**
   - drop `uq_subscriptions_active_user`;
   - extend `subscriptions.status` CHECK (table rebuild in SQLite / constraint replacement in PostgreSQL) to include `expired`,`quota_exceeded` if approved; add label;
   - add `subscription_id` columns/indexes to credentials, quotas, usage events/buckets, reservations, online sessions, resets, offline overruns/conflicts; add subscription quota subject CHECK; add deletion-safe FK actions;
   - update `agentproto`/authd/agent storage formats (code deploy coordinated; DB columns nullable during rollout).
3. **Backfill phase (same migration transaction(s) or bounded migration job before enabling multi-sub):**
   - For each user with exactly one active subscription:
     - attach existing active `user_credentials` to that subscription (preserve lookup hash/secret; update `subscription_id` only; verify unique constraints);
     - copy active user-subject quotas to subscription-subject quotas; clone access-profile quotas to subscription-subject if needed; preserve legacy rows but prevent double evaluation;
     - if subscription `expires_at` is NULL and user `expires_at` is set, copy expiry to subscription; map legacy user expired/quota_exceeded states per approved policy (must be explicit and tested; do not silently re-enable disabled/deleted accounts);
     - leave historical usage rows `subscription_id` NULL or backfill to that subscription when unambiguous (design decision/verification required; backfilling avoids loss of usage display for existing subscription but could affect quota window; test both).
   - Users with no active subscription retain legacy user-bound credentials/behavior; users with multiple? impossible before migration.
4. **Enable multi-subscription creation only after:**
   - all local/remote nodes running authd/agent protocol v2 (capability verified);
   - migration/backfill reconciliation checks pass;
   - legacy clients reconnect/validate;
   - rollback procedure tested (pre-upgrade backup + schema restore; old binary cannot run against newer schema).
5. **Verification evidence required:** migration upgrade v17→latest on SQLite/PostgreSQL with seeded existing users/subscriptions/credentials/quotas/usage; backup/restore; real Core/Authd/Agent tests for one legacy user + two subscriptions; offline snapshot/connection-limit/usage attribution; API/UI regression.

---

## 4. Failure and concurrency scenarios

| Scenario | Required behavior |
|---|---|
| Two concurrent `CreateSubscription` calls for same user | Both may succeed with distinct subscription IDs/tokens/credentials; no uniqueness conflict on user; tokens unique; no shared credential ambiguity. |
| Concurrent auth with two subscriptions same user | Each credential resolves its own subscription/AuthID; connection limits and quotas evaluated independently; one quota-exhausted subscription does not block the other. |
| Concurrent expiry sweep vs renewal/add-on | Row/transaction locking serializes; renewal reactivates only its subscription; sweep does not mark renewed subscription expired or kick other subscriptions. |
| Concurrent volume add-on vs usage ingestion/auth | Quota update and usage evaluation serialized/locked; volume increases remaining quota atomically; no lost update; existing link preserved. |
| Concurrent delete gift subscription vs auth/kick | Delete DB transaction removes row/credential/reservation and writes durable outbox intent; auth decision either before delete or after (deny); external Authd sync/Agent Core kick is async/retried/reconciled, so brief authorization lag is possible and must be handled/verified; no delete of H2MP User/sibling subscriptions/claims; kick targets captured AuthID; no claim of DB+external atomicity. |
| Credential rotation for one subscription | Only that subscription's credential/AuthID changes; sibling subscriptions remain unaffected; old link invalid immediately; new link/token works. |
| Offline Authd with multiple subscriptions | Snapshot contains all subscription identities; limited subscriptions fail closed as required; quotas/expiry per identity; offline accounting reports AuthID/subscription; reconnect reconciliation attributes correctly. |
| Agent with old protocol / mixed node versions | Capability gate rejects/limits multi-subscription identities; no silent misattribution of usage to wrong user/subscription. |
| Usage event replay/duplicate | Existing event uniqueness/idempotency retained; AuthID→subscription resolution deterministic; no duplicate quota charges. |
| H2MP user disabled/deleted | All subscription identities denied; admin delete user should revoke/disable credentials across all subscriptions; records/audit retained per policy. |
| Rollback to pre-migration binary | Refuse newer schema; operator restores pre-upgrade backup and binaries; no partial mixed schema. |

---

## 5. Impact summary checklist (implementation must cover)

- [ ] Schema: drop active-user unique index; add credential/usage/quota/online/reservation subscription columns; rebuild constraints for quota subject/status; FKs/indexes.
- [ ] Domain: subscription status enum/label; credential subscription binding; quota subject `subscription`; auth identity/event DTOs; usage/bucket/online/reservation models.
- [ ] Store: remove `GetActiveByUser` assumptions; add `ListByUser`/`GetActiveBySubscription`/credential-by-subscription methods; SQLite/PostgreSQL parity + contract tests.
- [ ] App services: CreateSubscription no user conflict + per-sub credential; subscription-scoped render/usage/quota/connection/auth; renew/add-volume/add-time atomic DB helpers; real DeleteSubscription; transaction-aware helpers; expiry/quota sweep per subscription; kick per subscription/all user; durable external-effect outbox/reconciliation for Authd/Agent/Core (not DB-atomic); plans/alerts/dashboard/forecast/monitoring updates; explicit verification that existing credentials/links/usage/quota/expiry are preserved (no unverified production compatibility claim).
- [ ] Authd: snapshot v2 per identity, credential lookup list, decision AuthID/SubscriptionID, offline accounting per identity, audit event fields, state size/format.
- [ ] Agent/agentproto: Core stats keyed AuthID, WAL cursor/event fields, online/gaps/usage payload hash version, capabilities/protocol compatibility, kick params.
- [ ] API/CLI/frontend: multiple subscription fields/list UI, per-subscription quotas/usage/credentials/actions, plan apply semantics, docs/OpenAPI schemas, backwards-compatible fields.
- [ ] Tests: replace/update one-active tests; add multi-sub isolation/concurrency/migration/rollback/offline/agent/real Core evidence.
- [ ] Docs: update all existing docs that state one active subscription per user.
