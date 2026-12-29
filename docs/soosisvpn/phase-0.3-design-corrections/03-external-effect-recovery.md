# 03 — Normative External-Effect Recovery and Financial State Separation

> **Phase 0.7 correction:** The seven-day retention/scrub policy referenced below is withdrawn (never owner-approved); resolved effect/attempt/notification payloads and rows are retained unless an owner-approved retention policy exists (`OD-14`). No automatic deletion. Phase 0.7 final contracts prevail.

> **Phase 0.5 authority note (retention portions withdrawn by Phase 0.7):** Superseded/amended by `docs/soosisvpn/phase-0.5-design-remediation/03-financial-and-external-effects-remediation.md` for outbox `dispatched` recovery/lease/fencing/generation retry, producer/dedupe/payload mapping, notification lease/attempt/worker schema, exact fulfillment/service status names, operator recovery API and compensation transitions. Phase 0.5 prevails on conflicts.

**Status:** Specified design correction. Not implemented, not tested, not runtime verified.

This resolves Phase 0.2 critical blocker 3 and corrects the inaccurate “no paid-but-unfulfilled state” claim. It preserves all approved financial rules and explicitly separates **commercial settlement**, **external fulfillment/enforcement**, and **notification delivery**.

## 1. Corrected state model

Three independent state dimensions:

1. **Commercial settlement state (H2MP DB transaction):** order/payment state, `order_settlements` (unique per order), `order_fulfillments` (unique per order), wallet balance + append-only ledger entries, rewards/commissions, refunds/debt, audit records, commerce notification outbox rows, external-effect intent rows.
   - `order.status='paid'` means **commercial settlement committed** (payment(s) approved and order amount fully settled; H2MP DB user/subscription/quota records created/updated per fulfillment row). It **does not** mean Authd/Agent/Core have already enforced the new subscription state.
2. **External fulfillment/enforcement state (not DB-transaction atomic):** Authd state propagation, Agent task execution, Core `/kick`/enforcement, Helper/Core config changes (if any). Represented by durable `external_effect_outbox` + existing operation tasks and observed-state evidence.
3. **Notification delivery state:** `commerce_notifications` outbox + bot Telegram delivery attempts; independent at-least-once delivery; never changes financial state.

### 1.1 Authoritative state rules

- DB tables are the authoritative desired state for H2MP subscriptions/users/quotas/connection limits.
- External systems converge to desired DB state via idempotent sync/kick/reconciliation; they are not part of the DB commit.
- Customer/admin UI must distinguish:
  - **Commercial status:** paid/settled, refunded, pending payment, etc.
  - **Service propagation status:** `pending_activation`, `enforced`, `retrying`, `failed`, `manual_review`, `compensating`, `compensated`.
- Delivery of subscription configuration/QR may occur once commercial fulfillment row exists, but UI/response must include `service_status` when not yet `enforced`; do not claim active service solely from `paid`. If delivery is blocked by policy until enforced, define product policy; default design exposes pending state and activates customer access after `enforced` or clearly marks pending activation.

## 2. Normative `external_effect_outbox` schema

Exact DDL in `06-database-ddl-parity.md`. Logical columns/constraints:

| Column | Normative definition |
|---|---|
| `id` | UUIDv7 PK |
| `tenant_id` | FK tenants(id) NOT NULL |
| `effect_type` | closed enum: `authd_sync`, `agent_kick`, `subscription_enforce`, `subscription_disable`, `other_allowlisted` |
| `aggregate_type` / `aggregate_id` | e.g. `subscription`/subscription ID, `user`/user ID, `instance`/instance ID |
| `dedupe_key` | NOT NULL deterministic idempotency key, `UNIQUE(tenant_id,dedupe_key)` |
| `payload` | JSON NOT NULL, versioned (`payload_version`), bounded, no secrets |
| `status` | `pending`, `leased`, `dispatched`, `succeeded`, `failed`, `dead_letter`, `cancelled`, `compensated` |
| `attempts` / `max_attempts` | int >=0 / >=1 default max_attempts 8 |
| `next_attempt_at` | timestamp UTC NOT NULL |
| `lease_owner` / `lease_expires_at` | nullable text / timestamp UTC |
| `operation_task_id` | nullable FK operation_tasks(id) (when effect maps to Agent task) |
| `last_error_code` / `last_error` | bounded safe code/message, no secrets |
| `created_at` / `updated_at` / `completed_at` | UTC timestamps |

Add `external_effect_attempts` (append-only-ish operational log): `id`, `effect_id` FK, `attempt`, `worker_id`, `status`, `error_code`, `error_detail` bounded, `started_at`, `finished_at`, `evidence` JSON (revision/ack/task ID), `UNIQUE(effect_id, attempt)`; retention per doc 07 (resolved effects may purge after 7 days; unresolved retained).

### 2.1 Dedupe key conventions (deterministic)

- Authd sync: `authd_sync:<tenant>:<server-or-local>:<desired_revision_or_subscription_event_id>`; payload contains reason/aggregate; multiple changes may coalesce via reconciliation, but each event intent unique.
- Kick: `kick:<tenant>:<instance_id>:<auth_id>:<reason>:<business_event_id>` (e.g. refund/delete/expiry/quota) — ensures one effect per business event/AuthID; retry reuses same outbox row; existing operation engine idempotency key uses same value.
- Subscription enforce/disable: `sub_enforce:<tenant>:<subscription_id>:<desired_status_version>`; payload includes desired status/version.
- Producer writes outbox rows inside same H2MP DB transaction as business state/ledger/audit; no external call inside transaction.

## 3. Worker contract (normative)

### 3.1 Worker identity/lease

- H2MP server owns background effect worker(s); existing server ticker pattern (`server/server.go:533-584`) may host it; single process SQLite; PostgreSQL supports multiple server replicas/workers with lease claim.
- Claim due rows (`status IN ('pending','failed') AND next_attempt_at <= now` or expired lease `status='leased' AND lease_expires_at <= now`) in bounded batch (default 50):
  - SQLite: single `BEGIN IMMEDIATE` transaction, select/update lease; serialization ensures one claimer.
  - PostgreSQL: `SELECT ... WHERE ... ORDER BY next_attempt_at, id FOR UPDATE SKIP LOCKED LIMIT $batch`, set `status='leased'`, `lease_owner`, `lease_expires_at=now+lease_ttl`, `updated_at`; commit claim before external call.
- Lease TTL default 60s; worker heartbeat extends lease while external task pending (bounded max); expired lease recoverable by another worker after `lease_expires_at`. Crash recovery: re-claim expired lease increments attempt (or records recovered attempt).
- No external network/system call while holding DB transaction/lock; claim commit then execute; update result in separate short transaction.

### 3.2 Idempotent handlers by effect type

- **`authd_sync`:**
  - Handler requests/records desired state sync. Local standalone: invoke authd coordinator sync (`BuildAuthdState`/push state) or set dirty flag consumed by coordinator ticker; success when authd control ack returns matching revision/ready; record evidence revision. For remote nodes: CP enqueues/updates server desired state; Agent fetches state via `/agent/v1/authd-state`/existing `RemoteHTTPClient.AuthdState` (`agent/remote_client.go:363-365`) and pushes to local authd control socket (`agent/authd_sync.go:81-145`); Agent heartbeat (v2) reports applied `authd_revision`; CP marks effect succeeded only when Agent reports expected revision (or reconciliation observes); if Agent unavailable, retry/backoff; handler idempotent because pushing same state/revision is safe (`authd_sync.go:117-119` skips identical revision).
  - On old node/v1: no v2 effect; legacy behavior; effect must not be enqueued for v2-only state unless node v2 compatible.
- **`agent_kick` / `subscription_disable`:**
  - Handler uses the existing operation engine task (`ops.Engine`/`agent_assignments`, existing task leases/retries) via an `enqueueKickTasksTx`-equivalent transaction-aware helper; the task idempotency key is bound to the outbox `dedupe_key`; `operation_task_id` is stored. Outbox status is `dispatched` while the task is queued/running. The handler does not create a second task while one is active; task retries happen within the operation engine contract. Outbox marks `succeeded` when the operation task reaches terminal `succeeded`. Task targets must use subscription AuthID(s) (doc 02). If the task permanently fails or dead-letters, the outbox becomes `failed`/`dead_letter` with alert/reconciliation visibility.
  - Kick is best-effort for existing connections; durable denial is DB/authd snapshot state; reconciliation re-syncs state and can re-kick if Core still online evidence shows identity.
- **`subscription_enforce`/`subscription_disable`:**
  - Ensure Authd snapshot desired state (`authd_sync`) and, when required, kick/connection cleanup. The producer writes both the `authd_sync` and `agent_kick` effects in the same DB transaction when both are needed; the handler never creates new effects during an external call. Reconciliation may create missing effects idempotently using the deterministic dedupe keys.
- **`other_allowlisted`:** must have typed handler/idempotency contract before implementation; no arbitrary shell/SQL/command.

### 3.3 Retry/backoff/dead-letter

- On transient failure: `status='failed'`, `attempts++`, `next_attempt_at=now + min(30s * 2^(attempts-1), 1h)` (bounded), `last_error_code` closed code; after `max_attempts` (default 8) → `dead_letter`.
- `dead_letter` is never deleted automatically while unresolved (retention exception doc 07) and is visible to admins. Recovery requires an explicit audited retry/cancel/compensate/reconcile action. Manual retry resets `status`, `attempts`, `next_attempt_at` and lease fields on the same effect row, preserving the original `dedupe_key`/idempotency and recording an audit event; it never creates a duplicate effect with a new dedupe key.
- Permanent/validation errors can go directly `failed`/`dead_letter` depending classification; never loop infinite without visibility.

### 3.4 Reconciliation

Periodic reconciliation job (bounded per tick; configurable interval; runs after startup/restore and at least once per minute when enabled):

1. For each active/expired/quota_exceeded/revoked/deleted subscription and pending effect, compare desired DB state (status/expiry/quota/credentials/AuthID/connection limit) with:
   - local authd current applied state/revision/health;
   - remote Agent heartbeat reported authd revision/capabilities;
   - `online_sessions`/connection reservations/observed Core `/online` evidence;
   - existing operation tasks status.
2. If desired state not applied:
   - enqueue missing `authd_sync` effect (dedupe by desired revision/event);
   - enqueue missing kick for active online identities that should be denied;
   - if external effect is `dead_letter`/permanent mismatch, create/refresh alert/manual review record (no silent success).
3. If external state has identity not in desired active state (e.g. deleted/revoked subscription still observed online), enqueue kick/sync and audit security/reconciliation event.
4. Record reconciliation run result/evidence in `external_effect_attempts`/audit; bounded; no financial mutations.
5. Startup/restore: run reconciliation after H2MP DB opens/health before declaring commerce fully ready; pending/dead-letter counts visible in health.

## 4. Every intermediate/failed state and recovery behavior

### 4.1 Order / fulfillment

| State | Meaning | Customer/admin behavior | Recovery |
|---|---|---|---|
| `pending_payment` / `partially_paid` | No full commercial settlement | No fulfillment/subscription effect; payments tracked | Payment/approval retries/idempotent; cancel/refund flow per policy |
| `paid` + `order_fulfillments` row `fulfillment_state=effect_pending` | Commercial settlement + DB subscription/user/quota state committed; external effects queued | Order shows paid; service shows `pending_activation`; delivery package may be available with pending notice; no claim service active | Outbox worker dispatches authd_sync/kick; reconciliation; if permanently fails → `manual_review`/compensation |
| `paid` + external `enforced` | Settlement committed and required Authd/Agent/Core effects observed/reconciled | Service active; delivery normal | None |
| `paid` + external `failed_retryable` / `dead_letter` | Commercial settlement committed; external enforcement not complete | Service `pending`/`failed`; admin alert; do not falsely mark active; customer support path | Retry/reconcile; if unrecoverable, admin compensation via full-order refund (approved policy) or manual resolution; financial records never silently reversed without refund |
| Refund completed + external disable pending/failed | Financial reversal/DB subscription disable committed; external Authd/Core may still allow existing streams | Refund/order shows refunded; admin alert pending enforcement; customer notification honest | Retry kick/authd sync; reconciliation; no rollback of financial reversal |
| Gift deletion completed + external kick pending/failed | Subscription DB row deleted/claim preserved; external Authd snapshot/kick lag | Gift claim stays; service enforcement converges | Outbox retry/reconcile; alert if dead-letter; no user deletion/claim deletion |

### 4.2 Subscription lifecycle external states

Per subscription/identity desired state:
- `desired_active` + `external_pending`: DB active, outbox/sync pending; auth may use prior snapshot/state; reconcile.
- `desired_expired/quota_exceeded/revoked/deleted` + `external_pending`: DB denies; Authd sync/kick queued; if Core still online evidence, retry kick; security alert if stale beyond threshold.
- `external_enforced`: observed snapshot/revision/online absence matches desired.
- `external_failed_manual`: dead-letter/permanent; admin UI shows; operator retry/compensate; financial records untouched.
- `external_compensated`: where compensation applied (e.g. order refunded because paid service cannot be enforced); ledger/refund records auditable; subscription DB state aligned.

### 4.3 Notification delivery states

- `pending` → `sent` (Telegram accepted) or `failed` retry → `dead_letter`; at-least-once Telegram delivery; duplicate Telegram messages possible; never affects ledger/order/subscription. Dead-letter visible; manual resend creates new attempt/effect; dedupe business key prevents duplicate business event generation.
- Receipt forwarding: bot forwards image to configured private admin group; metadata stored; image not stored H2MP; failure to forward means receipt not associated/awaiting review; bot retry/new forward metadata update; no financial effect until admin final decision; replacement preserves records.

## 5. Compensation and operator visibility

### 5.1 Compensation rules
- Financial DB state is authoritative; compensation is explicit audited operation, not silent rollback:
  - If commercial settlement committed but external service cannot be enforced permanently: admin chooses retry/reconcile, manual resolution, or full-order refund through approved refund flow; if refund, full-order refund reverses ledger/rewards/debt and updates DB subscription state; customer notified honestly. No automatic partial refunds.
  - If external effect applied then later business action reverses it (refund/delete), new desired state/effects supersede; do not "undo" DB financial records; convergence to latest desired state.
  - Failed notification has no financial compensation; retry/manual resend only.
- No external operation may directly mutate ledger/orders; all financial state changes go through H2MP DB service/audit.

### 5.2 Operator visibility/API
- Add admin/internal diagnostics (design):
  - `GET /api/v1/commerce/external-effects?status=pending|failed|dead_letter&cursor=&limit=` (RBAC permission e.g. `commerce:operations:read`; admin session) returns effect ID/type/aggregate/status/attempts/next_attempt/lease/last error/task ID; no secrets.
  - `POST /api/v1/commerce/external-effects/{id}/retry` / `/cancel` / `/reconcile` (RBAC `commerce:operations:write`, step-up/audit) invokes idempotent actions; retry dead-letter resets attempts/status with audit; cancel only for effects safe to cancel (e.g. notification/before dispatch; not financial DB state).
  - `GET /api/v1/commerce/reconciliation` summary; health `/api/v1/system/health` reports optional commerce outbox backlog/dead-letter without failing H2MP core health; alert rules/metrics for dead-letter/pending age.
- Audit events for enqueue/dispatch/retry/dead-letter/manual action/reconcile/compensation with actor/IDs/reason; no secrets; external effect payload bounded/no credentials.

## 6. Required corrections to Phase 0.1 statements

1. Replace `docs/soosisvpn/02-database-and-financial-design.md` claims “`paid` and fulfillment/settlement are committed atomically; there is no externally visible paid-but-unfulfilled state” with the three-dimension model above (historical doc preserved; this document authoritative).
2. Replace generic “transaction-aware subscription effect” language where it implies external enforcement is atomic; only H2MP DB rows are in DB transaction; external enforcement uses outbox/operation/reconciliation.
3. Ensure order/fulfillment schemas include explicit `fulfillment_state`/external effect linkage (`order_fulfillments` unique order, status fields; doc 06 DDL).
4. Ensure customer delivery/UI docs do not claim active service until external enforcement state is reconciled/declared; pending/failed states shown honestly.

## 7. Acceptance tests (summary; full matrix doc 08)

- DB failure injection at each settlement step → no partial DB state.
- External failure/lag after DB commit → pending/failed visible; retries/reconciliation converge; no duplicate financial effects.
- Worker crash after claim/before external call/after external call before result update → lease expiry/retry idempotent; no duplicate kick/reward.
- Dead-letter/manual retry/cancel/reconcile/compensation paths; operator API RBAC/audit.
- Refund/gift delete external lag; customer/admin honest states; no rollback of financial ledger.
- Notification worker crash/retry; duplicate Telegram possible; no financial effect.
- Restore/backup: pending/dead-letter effects restored/reconciled; no silent success; no deletion of unresolved effects by 7-day retention.
