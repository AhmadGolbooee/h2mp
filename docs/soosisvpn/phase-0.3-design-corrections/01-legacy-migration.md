# 01 — Normative Legacy Migration Specification (Phase 0.3)

> **Phase 0.5 authority note:** Superseded/amended by `docs/soosisvpn/phase-0.5-design-remediation/01-migration-and-database-remediation.md` for FK-safe SQLite rebuild, deterministic clone backfill, `online_sessions` canonical schema (`auth_id`/`subscription_id`, not `subscription_key`), `accounting_gaps`/`usage_retention_baselines` subscription scope, historical usage mapping, hard deletion contract, and post-checks. Phase 0.5 prevails on conflicts.

**Status:** Specified design correction. Not implemented, not tested, not runtime verified.

This document resolves Phase 0.2 critical blocker 1 (legacy migration from one active subscription per User to multiple independent subscriptions per User). It is normative and supersedes ambiguous migration statements in the historical Phase 0.1 documents (notably `docs/soosisvpn/03-multiple-subscriptions-design.md` §6). It does not modify any migration/code file.

## 1. Source-of-truth legacy state (verified)

- Schema version 17, forward-only embedded migrations (`implementation/internal/store/migrations/{sqlite,postgres}/`).
- At most one active subscription per user is enforced by `uq_subscriptions_active_user ON subscriptions(user_id) WHERE status='active'` (`0003_users_accounting.sql:184`, both dialects).
- Users have 0..N rows in `subscriptions` (`active|revoked` only); `users.status` is `active|disabled|expired|quota_exceeded|deleted`; `users.expires_at` is user-wide.
- `user_credentials` has at most one active credential per `(user_id, kind)` (`uq_user_credentials_active`, `0003:81`) and one unique `lookup_hash` per tenant (`0003:78`).
- `traffic_quotas` subjects are `user` or `access_profile` (`0003:100-117`, `0006:5-29`); enabled quotas are evaluated from both (`store/sqlite/accounting.go:149-156`; PG equivalent).
- Usage events/buckets, quota reservations, resets, online sessions, offline overruns/conflicts are user-scoped (`0003:119-163`, `0006:31-154`, `0015:5-28`); `connection_reservations` is already subscription-scoped.
- Existing public behavior: duplicate active subscription creation is rejected (`app/subscriptions.go:233-235`); revocation retains row (`app/subscriptions.go:444-478`); user deletion is soft-delete (`app/authd.go:648-699`); `DELETE /api/v1/subscriptions/{id}` is revoke.

## 2. Migration goals and non-goals

**Goals:** preserve existing user IDs, subscription IDs, token hashes/ciphertexts/links, credentials/authentication behavior, used/reserved traffic, quota limits/windows, expiration timestamps, subscription status, concurrent connection limits, online/accounting attribution where determinable, audit/backups and existing admin behavior.

**Non-goals:** do not auto-create subscriptions for users without one; do not split legacy data that cannot be attributed; do not invent prior subscription history; do not delete users; do not rewrite financial/ledger history (commerce begins empty); do not silently reactivate disabled/deleted/expired accounts.

## 3. Preflight checks (read-only, before any schema mutation)

The upgrade command must run preflight against the existing v17 DB and write a machine-readable report. The migration must **abort before DDL** on blocking findings; no automatic destructive repair.

### 3.1 Blocking checks (must be zero rows)

| Check | Query intent |
|---|---|
| Active subscriptions per user > 1 | `SELECT user_id, count(*) FROM subscriptions WHERE status='active' GROUP BY user_id HAVING count(*)>1` (should be impossible by index; verify index exists/valid) |
| Invalid subscription status/user FK | any `subscriptions.status NOT IN ('active','revoked')`, missing user (FK), invalid `tenant_id` mismatch |
| Duplicate active credential per user/kind | Should be impossible by partial unique index; verify index exists |
| Duplicate credential lookup hash | Existing unique constraint; verify |
| Duplicate enabled quota per subject/period | Existing partial unique index; verify |
| Orphan quota subject | enabled `subject_type='user'` subject missing in `users`, or `access_profile` missing |
| Usage events/buckets/reservations referencing missing user/instance or invalid tenant | FK/integrity checks; report any corruption |
| Schema version != 17; integrity check failure; backup failure | fail before migration |
| Existing `subscriptions` row with unknown columns/null required values | fail |
| Existing `traffic_quotas` with duplicate `(subject_type,subject_id,period)` among enabled rows | fail |

### 3.2 Warning/report findings (proceed only with explicit recorded disposition)

- User has active subscription but zero active credentials (existing renderer/auth cannot authenticate; preserve rows, do not auto-create credential).
- User has no active subscription but active credentials/user quotas/expiry (legacy user-bound identity; preserve legacy behavior).
- User has active subscription with `expires_at <= now` or user status `expired`/`quota_exceeded` while subscription `active` (mapping per §5.3).
- User status `disabled`/`deleted` with active subscription (preserve account denial; preserve subscription row/status unless policy says otherwise per §5.4).
- Revoked subscriptions are never attachment targets: backfill attaches credentials only to the single active subscription; if no active subscription exists, active legacy credentials remain user-bound (`subscription_id NULL`).
- Multiple revoked subscriptions, no active subscription; no auto-create.
- Existing rows with legacy empty `subscriptions.token_ciphertext` (pre-0014) → preserve; remain un-displayable until rotate; do not fabricate token.

### 3.3 Pre-migration backup

Create verified encrypted pre-upgrade backup with the existing backup mechanism (`internal/backup/archive.go`, `app/backup.go`, `install/install.go` upgrade pre-backup flow) and verify decrypt/integrity/schema before DDL. Record backup path/hash in migration evidence. Master key must remain separate; restore drill required before production.

## 4. Migration ordering and schema/data split

Because UUIDv7 IDs and conditional data transformations are required for cloned quota/reset rows, the migration has two phases executed by the H2MP installer/service startup:

1. **Schema DDL migrations** (embedded SQL, dialect-specific, contiguous after `0017`; exact DDL in `06-database-ddl-parity.md`):
   - add nullable `subscription_id`/new key columns and `data_migrations` ledger;
   - drop/replace `uq_user_credentials_active`;
   - add new indexes (non-unique initially where backfill needed, then unique after backfill verification);
   - create new tables for commerce/migration/outbox/confirmation/retention as in doc 06.
2. **Idempotent data backfill** executed by the H2MP binary/installer in bounded transactions, recorded in `data_migrations` (name/version/status/checksum/started/completed/error), before H2MP server accepts traffic or authd multi-sub mode is enabled:
   - `0001_multisub_backfill_v17` (exact algorithm §5);
   - verify postconditions §6; only then enable unique subscription/credential/quota indexes and multi-sub feature flag.
   - If process crashes: on restart, backfill resumes/rechecks completed rows idempotently; H2MP server startup fails closed with `migration_incomplete` until backfill completes. Old server binaries must not start against newer schema (`ProblemSchemaNewer`).

No migration/backfill is authorized or implemented in Phase 0.3.

## 5. Exact legacy record mapping

### 5.1 Subscription records and ownership

- Keep every existing `subscriptions` row exactly: same `id`, `tenant_id`, `user_id`, `access_profile_id`, `token_prefix`, `token_hash`, `token_ciphertext`, `formats`, `expires_at`, `last_fetched_at`, `fetch_count`, `rotated_at`, `max_concurrent_connections`, `created_at`, `updated_at`, `version`.
- Remove only the one-active-per-user uniqueness restriction after mapping; no subscription rows are created or deleted by migration.
- Existing `active` subscription remains the user's subscription (if any). Existing `revoked` rows remain revoked and never become active.
- Users with zero subscriptions remain zero; **no default subscription is auto-created**.
- AuthID mapping:
  - migrated active subscription-bound credential → AuthID = `subscriptions.id`;
  - legacy user-bound credential (no active subscription) → AuthID = `users.id` (preserves legacy behavior);
  - rejected/revoked subscriptions have no active credential/auth identity.

### 5.2 Credential mapping

For each user with exactly one active subscription `S`:

1. For every `user_credentials` row of that user with `status='active'` (including both `userpass` and `proxy_password` kinds): set `subscription_id = S.id`, preserve `id`, `kind`, `secret_ciphertext`, `lookup_hash`, `version`, `status`, `rotated_at`, `expires_at`, `created_at`. **Do not change credentials/secrets/hashes**. Existing userpass `username:password` and proxy password behavior continues.
2. Do not create new credentials during migration. Do not attach revoked/expired credential rows (only active rows); expired/revoked history rows stay `subscription_id NULL` or may be associated for provenance only if no uniqueness conflict — normative rule: leave non-active historical credentials `subscription_id NULL` to avoid changing their semantics.
3. For users with no active subscription: leave all credential rows `subscription_id NULL` (legacy user-bound identity). Existing active user credential behavior remains legacy; no subscription is created.
4. For users with active subscription and zero active credentials: record warning; leave subscription active, no credential; existing delivery/auth fails closed; admin must rotate/add credential later; no automatic credential generation.
5. Constraint replacement:
   - drop `uq_user_credentials_active (user_id, kind) WHERE status='active'`;
   - create partial unique `uq_user_credentials_active_legacy (tenant_id,user_id,kind) WHERE status='active' AND subscription_id IS NULL`;
   - create partial unique `uq_user_credentials_active_subscription (tenant_id,subscription_id,kind) WHERE status='active' AND subscription_id IS NOT NULL`;
   - retain `UNIQUE(tenant_id, lookup_hash)`.
   - `user_credentials.subscription_id` FK `subscriptions(id) ON DELETE CASCADE` (deleting a subscription deletes its subscription-bound credentials); legacy null unaffected.
6. Verification compatibility: credential verifier code must accept existing `lookup_hash` values unchanged. New hash input/version for subscription-bound HMAC credentials is defined in `02-authd-agent-v2-protocol.md`; legacy hashes remain verifiable via legacy format marker/derivation; do not rehash all credentials (no plaintext available anyway).

### 5.3 Quota mapping (exact)

For each user with exactly one active subscription `S`:

1. **User-subject quotas:** every enabled `traffic_quotas` row with `subject_type='user'` and `subject_id=user.id`:
   - update in place to `subject_type='subscription'`, `subject_id=S.id`; preserve `id`, `period`, `limit_bytes`, `reset_anchor`, `action`, `enabled`, `version`, `created_at`; set `updated_at=now`. (No duplicate subscription-subject row for same period may exist pre-migration; preflight blocks conflicts.)
   - disabled user-subject quota rows (historical) remain unchanged (`subject_type='user'`) and are not evaluated.
2. **Access-profile quotas:** for each enabled `traffic_quotas` row with `subject_type='access_profile'` and `subject_id=user.access_profile_id`:
   - create a new enabled `subscription`-subject quota row for `S` with same `period`, `limit_bytes`, `reset_anchor`, `action`, `enabled=1`, `version=1`, new UUIDv7 ID generated by H2MP ID generator, `created_at=updated_at=now`;
   - keep the original access-profile row untouched for legacy/no-sub identities and for cloning to future subscriptions. Prevent double evaluation for S: new subscription identity evaluation queries only `subject_type='subscription'` rows for S (never user/access-profile rows). For users with no active subscription, legacy evaluation continues to use user/access-profile rows.
   - if user has active subscription and profile quota and a subscription-subject row already exists pre-migration (should not), preflight blocks.
3. **Usage resets:** for every `usage_resets` row of user, set `subscription_id=S.id` (preserve `user_id`, `reset_at`, `window_start/end`, `prior_used_bytes`, `actor_id`, `reason`, `created_at`). For users with no active subscription leave `subscription_id NULL` (legacy user reset). Subscription quota evaluation filters resets by `subscription_id=S.id`; legacy identity by `subscription_id IS NULL` and user_id.
4. **Quota window/period preservation:** existing `reset_anchor`, `limit_bytes`, `period`, `action` unchanged; migration does not perform a usage reset or create new windows. `UpdatedAt` changes only timestamp.
5. **Status mapping for quota-exhausted users:** see §5.5.

### 5.4 Usage, buckets, reservations, online, offline records

For each user with exactly one active subscription `S`:

1. **`traffic_usage_events`:** set `subscription_id=S.id` for all existing events of that user (all history/windows), because current user-scoped quota/usage totals counted all user bytes; preserve `user_id`, event fields, uniqueness keys, payload hashes unchanged. Users with no active subscription keep `subscription_id NULL` (legacy user-attributed events).
2. **`traffic_usage_buckets`:** add non-null `subscription_key` (empty string for legacy; S.id for migrated active subscription); for user's existing bucket rows set `subscription_key=S.id`; rebuild PK to include `subscription_key` (exact DDL doc 06); preserve bucket times/bytes/granularity. Users with no active subscription keep `''`.
3. **`quota_reservations`:** for active/held reservations of user (statuses active/held; released/committed historical rows too for attribution consistency) set `subscription_id=S.id`; for users with no active subscription leave NULL. Preserve `idempotency_key`, amounts, status, expiry.
4. **`online_sessions`:** rebuild key to include `subscription_key`; for user rows set `subscription_key=S.id`, preserve `online_count`, `observed_at`, `updated_at`; users no active sub use `''`. (Ephemeral pre-migration rows may be stale; migration preserves them for continuity and normal online reconciliation will overwrite/release).
5. **`offline_overruns`/`offline_conflicts`:** set `subscription_id=S.id` for user rows; `subscription_id NULL` for no-active-sub users.
6. **`connection_reservations`:** already has `subscription_id`; validate each row references a subscription owned by same tenant/user; preserve all rows. No remapping needed except consistency check.
7. **`subscription_delivery_stats`:** already subscription-scoped; preserve rows.
8. **`agent_usage_checkpoints` / Agent WAL / authd offline state:** DB checkpoints remain; Agent local WAL/authd offline state migration is defined in doc 02 (legacy events/auth IDs remain user-ID-shaped until Agent/authd v2 upgrade; no DB rewrite of external agent files). Migration must not claim bytes from old auth ID twice; doc 02 defines compatibility boundary.

### 5.5 User status, expiry, quota-exceeded and subscription status mapping

Legacy rows can have status combinations not possible in the new model. The following deterministic mapping preserves current denial semantics for existing subscription/base behavior and keeps account-level disabled/deleted security intact:

| Legacy state | Target mapping |
|---|---|
| `users.status='disabled'` or `'deleted'` | Preserve user status/expiry/deleted_at unchanged. Preserve subscription rows/status unchanged (no silent unrevoke/activation). Account-level auth denies all identities regardless of subscription state. |
| `users.status='active'`, active subscription `S`, `S.expires_at` in past | Set `S.status='expired'`; keep `S.expires_at`; user remains `active` unless separate `users.expires_at` is in past (see next rows). |
| `users.status='active'`, active subscription `S`, `S.expires_at` NULL/future, `users.expires_at` NULL/future | Keep `S.status='active'`; move any `users.expires_at` into subscription expiry as `S.expires_at = min_non_null(S.expires_at, users.expires_at)`, then set `users.expires_at=NULL`. This preserves prior denial when account expiry was the limiting factor while allowing independent subscription behavior. |
| `users.status='expired'`, active subscription `S` | Set `S.status='expired'`; set `S.expires_at = min_non_null(S.expires_at, users.expires_at)` when either timestamp exists (if both are NULL, keep `S.expires_at=NULL` with status `expired` to preserve denial); set `users.status='active'` and `users.expires_at=NULL` so the legacy expired service does not block future independent subscriptions. If no active subscription exists, preserve user `expired`/`users.expires_at` unchanged (legacy user-bound identity). |
| `users.status='quota_exceeded'`, active subscription `S` | Set `S.status='quota_exceeded'`; migrate quotas per §5.3; set `users.status='active'`, keep `users.expires_at` handled by expiry rule; if no enabled subscription quota exists, still set `S.status='quota_exceeded'` to preserve denial until admin/renewal (warn report). If no active subscription, keep user `quota_exceeded` legacy. |
| `users.status='active'`, active subscription `S`, `users.expires_at` in past | Set `S.status='expired'`, `S.expires_at = min_non_null(S.expires_at, users.expires_at)`, clear `users.expires_at`, keep user active. This preserves prior denial due user expiry. |
| `users.status='active'`, active subscription `S` future-expiry, `S.status='revoked'` (not active) | Revoked rows remain revoked; not considered active subscription. Do not attach credentials to revoked. |
| User has no active subscription (active/expired/quota_exceeded/disabled/deleted) | Preserve `users.status` and `users.expires_at` unchanged (legacy user-bound identity); active credential remains user-bound; user quotas/resets/usage remain user-scoped (`subscription_id NULL`/`subscription_key=''`). |
| Multiple active subscriptions per user | Preflight blocks (impossible under unique index). Do not auto-resolve. |
| Active subscription row references deleted/disabled user | Preserve both; account denial remains; subscription row/status untouched; warning report. |

Notes:
- Account-wide administrative expiry for multi-sub users is represented by `users.status='disabled'` (not by subscription expiry); admin UI must make this distinction explicit. This is a technical design mapping preserving existing denial without making one subscription block siblings.
- All transitions above are written by the idempotent backfill; repeated backfill must be no-op based on `data_migrations` state/checksums. Record counts/categories in migration report and audit migration event (actor `system`, resource `migration`).

### 5.6 Default subscription creation rules

- No subscription is created for any user without an existing active subscription.
- Existing active subscriptions become the single subscription; existing revoked subscriptions stay revoked.
- New subscriptions (purchase/gift/admin) after migration always create per-subscription credentials; no new H2MP User per subscription.
- Legacy users with no active subscription keep their user-bound credential and user-scoped quotas/usage. When any new subscription is created for such a user, H2MP creates a new subscription-bound credential; it does not automatically convert or revoke the existing legacy user-bound credential unless an administrator explicitly rotates/removes it. Storefront/customer-created users receive subscription-bound credentials only and never receive legacy user-bound credentials. Legacy user-bound credentials remain usable only for a legacy user-bound identity when the user has no active subscription (or under CP legacy compatibility mode for a single migrated active subscription); after a v2 node switches to subscription AuthID, the migrated active subscription authenticates with its subscription-bound credential. The owner/security decision on keeping or removing legacy user-bound credentials after a user acquires a first new subscription is recorded as OD-06 in `09-remaining-owner-decisions-and-risks.md`; default safety behavior is as stated here.

## 6. Post-migration verification checks (before enabling server/authd multi-sub)

1. Schema version latest; `data_migrations` row completed; all unique indexes created successfully (would fail if duplicates).
2. Existing subscription IDs/token hashes/ciphertext equivalent checksum before/after (counts + hash aggregations per tenant).
3. Active credential binding: for each migrated active-sub user, any active credential has subscription_id=S.id; no subscription has >1 active credential per kind; legacy credentials remain null; userpass/proxy auth test using preserved secret fixture matches expected.
4. Quota equivalence: for migrated active-sub user, effective limits/actions/period/reset anchors for S equal pre-migration user+profile effective quotas for current window; no duplicate evaluation; `used_bytes` for each quota window equals pre-migration quota used bytes (including events + day buckets/resets/reservations logic); `SUM(reservations)` preserved; reset markers mapped.
5. Usage equivalence: per-user totals/events/buckets unchanged; each migrated event/bucket has subscription attribution; no double count; `Subscription-Userinfo` values for existing subscriptions equal pre-migration values where eligibility/state preserved.
6. Expiry/status equivalence: each migrated existing user's effective auth/delivery denial/allow outcome equals pre-migration for the active subscription (document deliberate account-level change: per-sub status instead of global user status; disabled/deleted remain denied).
7. Connection reservations preserved/counts match; online session rows preserved/current observed evidence reconciles.
8. Audit chain verification passes (`audit.VerifyChain`); backup archive verification passes; restore into isolated workspace/schema integrity passes.
9. Runtime smoke (after enabling new binary): existing subscription link render/QR/usage works, existing credential authenticates with real Core/Authd/Agent in disposable environment; sibling subscriptions not applicable pre-migration but new multi-sub smoke tests required.
10. Report counts of blockers/warnings/migrations; no unresolved warnings ignored.

## 7. Duplicate/inconsistent legacy data handling

- Blocking duplicates/integrity anomalies abort before DDL/backfill with report; no silent dedupe/deletion.
- Warnings (active sub no credential, user disabled/deleted with active sub, legacy empty token ciphertext, inconsistent status/expiry) proceed only with deterministic mapping §5.5 and report; no auto-create credentials/subscriptions, no reactivation.
- Migration must never drop/rewrite subscription tokens or credentials; if data corruption prevents mapping, stop and require operator/backup recovery.

## 8. Rollback limitations and recovery strategy

- Migrations are forward-only; old H2MP binaries refuse a newer schema (`ProblemSchemaNewer`). **There is no in-place schema rollback.**
- Before migration: verified pre-upgrade encrypted backup + master key custody; test offline restore.
- Recovery from failed migration/backfill/validation:
  1. Stop `h2mp-bot` and H2MP services (installer/restore order); do not start new binary.
  2. Restore pre-upgrade backup using existing offline restore (`install/restore.go` for SQLite; PostgreSQL restore/PITR scripts) into DB; preserve previous DB; verify integrity/schema v17; restore old binaries/units from snapshot; restore old master key if needed; clear/re-sync Agent/authd local state as required by doc 02; run post-restore verification.
  3. If migration/backfill partially ran but failure occurred before enabling multi-sub, restoring pre-upgrade backup is still required because schema may be newer; no downgrade script is claimed.
- After enabling multi-sub/creating new subscriptions, restoring a pre-migration backup discards those new records; that is an explicit disaster-recovery decision requiring owner/admin confirmation and backup archive retention.
- Backup/restore must also apply retention policy (`07-retention-data-erasure-policy.md`) and must not resurrect deleted temporary/support data indefinitely; see doc 07.

## 9. Acceptance evidence required

- Preflight/post-check report tests for blocked/warning fixtures.
- SQLite and PostgreSQL migration v17→latest fixtures covering all §5 mappings; checksum/parity tests updated; failed migration/backfill restart idempotency; pre-upgrade backup/restore/rollback drill.
- Real Core/Authd/Agent compatibility smoke for legacy credential/link/usage/quota/expiry preservation; exact assertions on effective allow/deny and quota values.
- No claim of production compatibility until these tests execute and PASS.
