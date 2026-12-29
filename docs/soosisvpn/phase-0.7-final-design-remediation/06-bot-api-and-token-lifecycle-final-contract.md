# 06 — Bot API and Token Lifecycle Final Contract

**Status:** Normative design; **NOT IMPLEMENTED / NOT TESTED / NOT RUNTIME VERIFIED**.  
**Supersedes:** Phase 0.5 doc 04/05 sections and answers all Phase 0.6 findings `NEW-03`, `NEW-04`, `API-03`, `API-04`, `FIN-03`, `OPS-01`, `OPS-02`, `OPS-09`, `API-07` retention corrections. Phase 0.5 doc 04 limits/errors/audit/idempotency/confirmation/card security remain except where amended here.

## 1. Bot token, activation, runtime-config, restart, drain (NEW-03 / OPS-01 / OPS-02)

### 1.1 Token version statuses and activation states (closed)

`bot_token_versions.status`:
`pending_validation | validated_pending_activation | activating | active | previous_valid | superseded | failed | revoked`
Exact transitions: `pending_validation→validated_pending_activation|failed`; `validated_pending_activation→activating|failed|superseded|revoked`; `activating→active|validated_pending_activation|failed|revoked`; `active→previous_valid|superseded|failed|revoked`; `previous_valid→activating|active|superseded|revoked`; `superseded→revoked`; `failed→revoked`; `revoked` terminal. A token in `validated_pending_activation` is never served; only explicit activation transitions the candidate to `activating` (or rollback of a `previous_valid` target uses `previous_valid`/`active` as stated below).

`bot_activation_state.status` (DDL corrected to include `disabled`):
`disabled | idle | pending_activation | activating | active | rolling_back | failed`

| State | Meaning | Runtime-config token visibility |
|---|---|---|
| `disabled` | Admin deactivated bot or token revoked; bot must stop polling and stay idle | **Never** (`bot_token:null`) |
| `idle` | Bot component installed, no validated candidate/active token | **Never** |
| `pending_activation` | A `validated_pending_activation` token exists; explicit activation not yet requested | **Never** |
| `activating` | Activation/rotation requested; `desired_token_version_id` is candidate with status `activating`; waiting for Bot healthy report | Only desired candidate token with status `activating` |
| `active` | Desired==active version with matching healthy report | Active token (`status=active`) |
| `rolling_back` | Activation failed/timed out or manual rollback; desired restore target is `previous_valid` (or old `active` retained during timeout rollback); waiting for healthy report | Only desired restore-target token with status `previous_valid` or `active` |
| `failed` | Activation/rollback failed with no restore target; no token served | **Never** |

Invariant: at most one `active` and one `previous_valid` per tenant (partial unique indexes unchanged); `desired_token_version_id` references a version eligible for current state only; unvalidated (`pending_validation`), `failed`, `revoked`, or `superseded` tokens are never returned by runtime-config and never accepted as active/previous.

### 1.2 Token validation/ciphertext exact behavior (OPS-02)

- `POST /api/v1/system/bot/token` body `{token:string 20..200 no whitespace, idempotency_key:string 1..200}`. Validate format `^[0-9]{6,12}:[A-Za-z0-9_-]{20,120}$`; invalid → 422 `validation_failed` with safe code `token_format_invalid`, no row.
- Format valid: insert `pending_validation` version (tenant version monotonic under activation row lock), encrypt `token_ciphertext` with `SecretAAD(tenantID, versionID, "bot_token")`, fingerprint `hex(HMAC-SHA256("h2mp:bot-token-fingerprint:v1", token))`; never store plaintext.
- Perform dedicated `getMe` (10s timeout, TLS verify, no redirects, response ≤64 KiB, default no proxy, errors sanitized):
  - success → status `validated_pending_activation`, store `telegram_bot_id`/`telegram_username`/`validated_at`; if activation state currently `idle` or `failed` with no active/desired token → set activation state `pending_activation`; response 200 token status view (no ciphertext/token).
  - network/timeout/429/5xx → remain `pending_validation`, `failure_code` in `telegram_unavailable|telegram_rate_limited`, ciphertext retained encrypted; response 200 status `pending_validation` retryable.
  - 401/403 or Telegram invalid token response → status `failed`, `failure_code='telegram_unauthorized'`; ciphertext set to zero-length blob (`X''` SQLite / `'\x'::bytea` PG), fingerprint retained; response 422 `validation_failed` with safe `failure_code`, no ciphertext. No retry on failed row.
- Same token resubmission (fingerprint match): if existing status `pending_validation|validated_pending_activation|activating|active|previous_valid` return existing version/status idempotently (no duplicate; no duplicate getMe if validated); if existing `failed|revoked|superseded` return 409 `conflict` with safe existing version only.
- `POST /api/v1/system/bot/token/{version}/validate` body `{idempotency_key:string 1..200}`: lock version; only `pending_validation` eligible; if `validated_pending_activation|activating|active|previous_valid` return 200 current status (idempotent); `failed|revoked|superseded` → 409 `conflict`; executes same getMe outcomes as above; audit `bot.token.validated` with version/fingerprint prefix only. No token/ciphertext in response/logs/audit.
- `POST /api/v1/system/bot/revoke-token/{version}` body `{idempotency_key}`: lock; set status `revoked`, ciphertext zero-length; if version was active/desired/previous clear all activation refs to it (if active/desired → activation state `disabled`, `drain_required` computed, active/desired null; if previous only clear previous); audit; runtime-config never serves. Idempotent same result on retry.

### 1.3 Activation/deactivation/rollback transitions exact

Endpoints (web session + CSRF/Origin + RBAC `system:bot:manage` + step-up; API key disallowed; all bodies strict; all mutations idempotency key):

- `POST /api/v1/system/bot/activate` body `{version:int>=1, idempotency_key:string 1..200}`:
  - Requires bot component installed (`installed=true`), version status in `validated_pending_activation|previous_valid`, version not revoked/failed/superseded. Otherwise 409 `conflict` (or 404 version missing/422 validation).
  - Lock activation/version rows; if already `active` with active version=requested and desired=requested, or already `activating` with desired=requested, return 200 idempotent; set candidate version status `activating`; set `desired_token_version_id=version`, `activation_deadline=now+60s`, `failure_code=''`, `activation_state='activating'`; preserve current `active_token_version_id`/`previous_token_version_id` as-is during activation (if candidate was previous_valid, its previous_valid slot is replaced by the same row now activating; old previous ref is cleared/superseded on success as defined below); set version `activation_started_at=now` if null; audit `bot.token.activation_requested`; response status view.
- `POST /api/v1/system/bot/rollback` body `{version?:int>=1, idempotency_key:string 1..200}`:
  - Target default `previous_token_version_id`; explicit version must exist and have status `previous_valid`; any other status including `active` returns 409 `conflict`; lock; set `activation_state='rolling_back'`, `desired_token_version_id=target`, `activation_deadline=now+60s`, `failure_code=''`; audit `bot.token.rollback_requested`; preserve current active until healthy rollback report.
- `POST /api/v1/system/bot/deactivate` body `{idempotency_key}`:
  - Lock; let `oldActive=active_token_version_id`, `oldPrev=previous_token_version_id`; if oldActive exists: set oldPrev (if any and different and status previous_valid) → `superseded`; set oldActive status `previous_valid` (retire old previous first); set `previous_token_version_id=oldActive`; else keep oldPrev if previous_valid; set `active_token_version_id=NULL`, `desired_token_version_id=NULL`, `activation_state='disabled'`, `activation_deadline=NULL`, `failure_code=''`; audit `bot.token.deactivated`; compute `drain_required` from report; response status view. If already disabled with null refs return 200 idempotent.
  - Deactivation does not revoke token; future activate of `previous_valid` or new validated token allowed.
- `POST /api/v1/system/bot/activate` after `disabled`/`failed`: same as activation with candidate; if no validated candidate 409 `conflict`.
- `POST /api/v1/system/bot/token/{version}/validate` success when activation state `disabled|idle|failed` and no active/desired token sets `pending_activation` (never directly activating); if active/desired exists, leaves activation state unchanged.

`app.BotActivationWorker` ticker 1s (server single-active owner; SQLite `BEGIN IMMEDIATE`/PG row lock):
- In `activating` or `rolling_back`, if `activation_deadline < now`:
  - If `bot_activation_state.active_token_version_id` exists and is not the desired token (old active still valid): transition to `rolling_back` if not already, `desired_token_version_id=oldActive`, `activation_deadline=now+60s`, `failure_code='activation_timeout'`; candidate version status `activating` reverts to `validated_pending_activation` (retryable) when it was a new candidate, or to `previous_valid` when it was previously_valid; old active remains `active`.
  - If the `rolling_back` target itself times out: state=`failed`, desired=NULL, active=NULL, previous=`oldActive` when its status is `previous_valid` else the existing `previous_token_version_id`; target token status is `previous_valid`/`active` preserved (no silent revocation).
  - If no active/previous restore target: state=`failed`, desired=NULL, active=NULL, previous existing `previous_token_version_id` if any; candidate `activating` reverts to `validated_pending_activation` on timeout/unhealthy (retryable) or becomes `failed` on permanent failure; failure_code `activation_timeout|activation_unhealthy|no_valid_restore_target`.
- In `failed`: no automatic retry; runtime-config returns no token; Bot drains/stops.
- In `active`: a healthy report with token_version matching active keeps state. If report is unhealthy or token version mismatches active for >60s, set `failure_code='bot_unhealthy'`, keep active version/state (no auto-rollback on transient), and require admin rollback/deactivate; if report is healthy with a different loaded version (unexpected), audit `bot.runtime_version_mismatch` and return `drain_required=true` until report matches active.
- In `disabled`/`idle`/`pending_activation`: no automatic activation; only explicit API transitions; if bot reports healthy with token in these states, audit `bot.unexpected_active_report`, set `drain_required=true`, failure_code `unexpected_active_bot`; bot must stop.
- Success when report state `healthy` with `token_version_id == desired_token_version_id` and `activation_state in (activating, rolling_back)`:
  - `activating`: desired version status `activating` → `active`; if old `active_token_version_id` exists and differs: set old active status `previous_valid` (if old previous_valid differs, set older previous `superseded`); set `active_token_version_id=desired`, `previous_token_version_id=oldActive or existing previous`, `desired=desired`, state `active`, deadline null, failure_code ''; version status active/activated_at now; audit `bot.token.activated`.
  - `rolling_back`: desired target status `previous_valid` → `active`; current active (if differs) status `superseded`; set `active=desired`, `previous_token_version_id=NULL` (other previous non-target set `superseded`); state `active`; audit `bot.token.rolled_back`.
- All transitions conditional update with version increment/row lock; concurrent activate/deactivate/revoke/worker one winner; stale worker update affected 0 rows ignored.

### 1.4 Runtime-config and runtime report exact

`GET /internal/bot/v1/runtime-config` (peer `h2mp-bot` only; no-store; peer cred UID/GID exact; audit read no token):
Response 200 always when H2MP healthy, exact JSON:
```json
{
  "tenant_id": "uuidv7",
  "protocol_version": "1.0",
  "component_state": "installed|not_installed|degraded|failed",
  "activation_state": "disabled|idle|pending_activation|activating|active|rolling_back|failed",
  "desired_token_version_id": "uuidv7|null",
  "desired_token_version": 1,
  "active_token_version_id": "uuidv7|null",
  "active_token_version": 1,
  "previous_token_version_id": "uuidv7|null",
  "bot_token": "string|null",
  "bot_token_version": 1,
  "bot_token_version_id": "uuidv7|null",
  "drain_required": false,
  "activation_deadline": "RFC3339|null",
  "failure_code": "string<=64"
}
```
`bot_token` non-null **iff**:
- activation_state=`activating` AND desired_token_version_id refers to version status `activating`; OR
- activation_state=`active` AND desired/active version status `active`; OR
- activation_state=`rolling_back` AND desired version status `previous_valid|active` (old active retained during timeout rollback).
Otherwise `bot_token:null`, `bot_token_version`/id null. Never when state `pending_activation|disabled|idle|failed` or version status `pending_validation|validated_pending_activation|failed|revoked|superseded`.
`drain_required=true` iff:
- activation_state in `activating|rolling_back` AND (last bot report token_version_id differs from desired_token_version_id OR last report state not `healthy` OR no report yet with loaded different version); OR
- activation_state in `disabled|failed` AND last report indicates bot loaded a token (state healthy/draining with token_version_id non-null or last_loaded_token_version_id non-null); OR
- activation_state=`active` AND last report token_version_id differs from active_token_version_id; OR
- activation_state in `pending_activation|idle` AND last report token_version_id non-null (unexpected token loaded).
`drain_required=false` otherwise (including `pending_activation`/`idle` with bot idle/no token, `disabled`/`failed` with bot idle). Server tracks last reported `token_version_id`/state in `bot_activation_state.last_bot_report_at`/derived fields (add storage fields `last_bot_report_state`, `last_bot_token_version_id` nullable; exact design delta).

Bot behavior:
- On start or runtime-config error: idle, retry every 5s, no Telegram polling; report state `idle` with token_version_id null.
- If runtime-config returns `bot_token:null`: stop polling if currently polling; finish/abort in-flight safely (no new updates; in-flight idempotent DB API completes/retries server-side); report `idle`; keep process alive checking runtime-config every 5s.
- If activation_state=`activating`/`active`/`rolling_back` and `bot_token` present:
  - If no token loaded in this process: load token in memory (never write token to disk/config/log), start Telegram polling, report `healthy` with server's `bot_token_version_id`/version; if state requires token and this is initial activation no old token to drain, proceed in-process (no hot swap; process was idle).
  - If loaded token version differs from served version OR `drain_required=true`: stop accepting new updates, finish in-flight operations up to `drain_timeout_seconds` (10s max), persist non-authoritative offset/cache atomically, report `draining` with loaded version, then exit process with code **75** to trigger systemd `Restart=on-failure`. Bot never swaps token in-process.
- If `drain_required=true` and next state is disabled/failed/pending/idle/no token: drain similarly, report `idle` (token_version_id null), stay process idle (no exit loop), do not poll Telegram.
- On SIGTERM: same drain up to 10s, persist state, report `idle`/stop best effort, exit 0.
- Bot never stores token in `/var/lib/h2mp-bot` or logs; offsets/cache only non-authoritative data and no token.

`POST /internal/bot/v1/runtime/report` (peer bot only, body ≤4 KiB, strict):
Request `{token_version:int|null, token_version_id:uuid|null, state:"healthy|draining|idle|unhealthy", telegram_bot_id?:string, telegram_username?:string, error_code?:string<=64}`. Validation: if state healthy/draining, token_version/id required and must match a token version in tenant; idle requires null/idle; unhealthy may include loaded version or null. Updates last report fields/state/timestamp; audit `bot.runtime_report` no token/secret; response `{ok:true, activation_state, desired_token_version_id, drain_required}`. Worker evaluates transitions after report; report itself never mutates token statuses except derived last-report fields.

### 1.5 `GET /api/v1/system/bot` exact DTO (OPS-09)

Web session + RBAC `system:bot:read` (or admin); no secrets. Response:
```json
{
  "installed": true,
  "component_state": "installed|not_installed|degraded|failed",
  "activation_state": "disabled|idle|pending_activation|activating|active|rolling_back|failed",
  "desired_token_version": 1,
  "desired_token_version_id": "uuid|null",
  "active_token_version": 1,
  "active_token_version_id": "uuid|null",
  "previous_token_version": 1,
  "previous_token_version_id": "uuid|null",
  "tokens": [{
    "version": 1,
    "status": "pending_validation|validated_pending_activation|activating|active|previous_valid|superseded|failed|revoked",
    "fingerprint_prefix": "string<=12",
    "telegram_bot_id": "string|null",
    "telegram_username": "string|null",
    "validated_at": "RFC3339|null",
    "activated_at": "RFC3339|null",
    "failure_code": "string<=64",
    "created_at": "RFC3339"
  }],
  "health": {
    "bot_service_active": "bool|null",
    "socket_ok": "bool",
    "last_report_at": "RFC3339|null",
    "last_error_code": "string<=64",
    "outbox_backlog": "int>=0"
  },
  "schema_version": "int (store.SchemaVersion)"
}
```
Fields nullable are always present as `null` when absent. `bot_token`/ciphertext/hash/encrypted secrets never present. `component_state` derivation: not installed if binary/unit missing; degraded if installed but last report stale >60s or socket unavailable/error; failed if activation_state=failed; installed otherwise.

## 2. Bot admin verification and web confirmation (carried forward)

`POST /internal/bot/v1/...` admin authorization checks `telegram_admins.enabled=true` numeric Telegram ID each call; all mutating admin operations create `sensitive_operation_requests` pending and never mutate commerce state until web/independent challenge+confirm; read-only queries permitted; audit actor mapping exact as Phase 0.5 doc 04 §1.2. Bot peer socket `h2mp-bot` UID/GID exact; no DB/Core/Helper/Authd access; residual bot trust OD-10 documented.

## 3. Complete DTOs for affected admin/customer detail/list APIs (NEW-04 / API-04)

All IDs UUIDv7 strings unless noted; timestamps RFC3339 UTC; amounts integer toman; `string` UTF-8 no NUL; `?` means optional omitted when absent; `|null` nullable always serialized as null; max field lengths specified; strict JSON (unknown/duplicate fields rejected); response DTOs never contain token/card/ciphertext/hash/password/secret/file bytes.

### 3.1 Common building blocks

```
Page<T> {items:[T], next_cursor:string|null}
Problem {code:string<=64, message:string<=256, request_id:string<=64, retryable:bool}
Cursor encoding: base64url(no padding) of canonical JSON {"k":string<=128,"id":uuid}; max 256 chars; invalid -> 422 validation_failed
Pagination query: cursor?:string<=256, limit?:int 1..100 default 20; response sort exact per endpoint below; next_cursor null if no more.
```

```
UserSummary {id:uuid, status:"active|disabled|expired|quota_exceeded|deleted", access_profile_id:uuid, expires_at:string|null, created_at:string, updated_at:string}
AccessProfileSummary {id:uuid, name:string<=200}
CredentialSummary {active_userpass:bool, active_proxy_password:bool, active_count:int 0..2}
OnlineSummary {online_count:int>=0, last_observed_at:string|null}
ReservationSummary {active_count:int>=0, reserved_bytes:int>=0}
CustomerView {id:uuid, telegram_id:string digits1..20, status:"active|blocked", h2mp_user_id:uuid|null, created_at:string, updated_at:string}
WalletView {wallet_id:uuid, owner_type:"customer|reseller", owner_id:uuid, currency:"IRR", balance_irr:int, version:int, updated_at:string}
PaymentView {id:uuid, order_id:uuid|null, purpose:"order_payment|wallet_topup", method:"card_to_card|wallet|gateway", status:"pending|awaiting_review|approved|rejected|failed|cancelled|refunded", amount_irr:int>0, currency:"IRR", idempotency_key:string<=200, created_at:string, updated_at:string, approved_at:string|null, rejected_at:string|null, version:int>=1}
OrderSettlementView {id:uuid, order_id:uuid, qualified_amount_irr:int>=0, loyalty_amount_irr:int>=0, referral_amount_irr:int>=0, commission_amount_irr:int>=0, attribution_snapshot:AttributionSnapshot, settled_at:string, created_at:string}
AttributionSnapshot {kind:"none|referral|reseller", referrer_customer_id:uuid|null, reseller_id:uuid|null}
OrderFulfillmentView {id:uuid, order_id:uuid, action:"create_subscription|renew_subscription|create_independent_subscription|add_volume|add_time", status:"effect_pending|retrying|enforced|failed_retryable|dead_letter|manual_review|compensated|cancelled", target_user_id:uuid, target_subscription_id:uuid|null, created_at:string, updated_at:string, completed_at:string|null}
ProductSettings {}
ProductSnapshot {name:string<=200, description:string<=2000, kind:"paid|gift|volume_addon|time_addon", access_profile_id:uuid|null, duration_days:int|null, volume_limit_bytes:int|null, max_concurrent_connections:int, price_irr:int>=0}
OrderView {id:uuid, purpose:"new_subscription|renewal|new_independent_subscription|volume_addon|time_addon", product_id:uuid|null, product_snapshot:ProductSnapshot, target_subscription_id:uuid|null, target_user_id:uuid|null, subtotal_irr:int>=0, discount_irr:int=0, amount_irr:int>=0, paid_amount_irr:int>=0, status:"pending_payment|partially_paid|paid|cancelled|failed|refund_requested|refunded", payment_method:"card_to_card|wallet|gateway"|null, fulfillment_status:OrderFulfillmentStatus, service_status:"none|pending_activation|retrying|enforced|failed|manual_review|compensated|cancelled", client_request_id:string<=128, created_at:string, updated_at:string, paid_at:string|null, cancelled_at:string|null, refunded_at:string|null, version:int>=1}
SubscriptionSummary {id:uuid, user_id:uuid, label:string<=128, status:"active|expired|quota_exceeded|revoked", effective_status:"active|expired|quota_exceeded|revoked|blocked", expires_at:string|null, max_concurrent_connections:int>=0, quota_summary:QuotaSummary[], created_at:string, updated_at:string, version:int>=1}
QuotaSummary {quota_id:uuid, origin:"explicit|legacy_user|access_profile", period:"daily|weekly|monthly|total", limit_bytes:int>0, used_bytes:int>=0, reserved_bytes:int>=0, remaining_bytes:int|null, resets_at:string|null, action:"disable|block_auth|notify_only", state:"ok|exhausted"}
SubscriptionDetail {summary:SubscriptionSummary, usage:{upload_bytes:int>=0, download_bytes:int>=0, used_bytes:int>=0, reserved_bytes:int>=0, total_bytes:int|null, remaining_bytes:int|null, quota_state:"ok|exhausted|unlimited", expires_at:string|null}}
```

`ProductSettings` is `{}` in v1; any key rejected 422; `ProductSnapshot` exact typed fields; `SensitiveOperationView.parameters` is a closed discriminated union by `action` (listed in §3.5); no open `object` in responses.

### 3.2 Customer endpoints

- `GET /customers/{telegram_id}` query `subscription_cursor?:string<=256`, `subscription_limit?:int 1..100 default 20`; auth: bot peer `h2mp-bot` where the path `telegram_id` is validated active and the request actor is that same customer, or authenticated customer-equivalent web session for that same `telegram_id`. Admin reads use `/admins/customers` only; no other customer may be read via this endpoint. Response `CustomerDetailView`:
```
CustomerDetailView {
  customer: CustomerView,
  user: UserSummary|null,
  subscriptions: Page<SubscriptionSummary>,   // sort created_at DESC,id DESC
  wallet: WalletView|null
}
```
`user=null` if unlinked; `wallet=null` if no customer wallet; subscriptions max `limit`; cursor binds telegram_id/customer_id; errors 400/401/403/404 `customer_not_found`/422/429/500. Never includes other customer or admin fields/secrets.
- `GET /subscriptions?telegram_id=&cursor=&limit=` → `Page<SubscriptionSummary>` (same ownership; sort created_at DESC,id DESC); `GET /subscriptions/{id}?telegram_id=` → `SubscriptionDetail` target subscription only; ownership `subscription.user_id == customer.h2mp_user_id` and target ID; 404 no oracle if not owned; no sibling.
- `GET /orders?status=&cursor=&limit=`, `GET /orders/{id}` → `Page<OrderView>` / `OrderView` ownership; status enum exact order statuses; limit default 20 max 100; sort created_at DESC,id DESC.

### 3.3 Admin endpoints (web admin session or enabled Telegram admin read-only via bot peer; all read-only, no mutations)

- `GET /admins/orders?status=&customer_id=&cursor=&limit=`:
  - `status?` enum `pending_payment|partially_paid|paid|cancelled|failed|refund_requested|refunded`; `customer_id?` UUID; `cursor/limit 1..100 default 20`; response `Page<OrderView>` sort `created_at DESC,id DESC`; invalid filter 422.
  - `GET /admins/orders/{id}?payment_cursor=&payment_limit=` query `payment_limit 1..100 default 50`, `payment_cursor <=256`; response `AdminOrderDetailView`:
```
AdminOrderDetailView {
  order: OrderView,
  payments: Page<PaymentView>,          // sort created_at ASC,id ASC
  settlement: OrderSettlementView|null,
  fulfillment: OrderFulfillmentView|null
}
```
  404 `order_not_found`; no other order data.
- `GET /admins/customers?telegram_id=&query=&cursor=&limit=`:
  - `telegram_id?` digits 1..20 exact; `query?` string 1..100, case-insensitive substring match on telegram_id/username/first_name/last_name; `limit 1..100 default 20`; response `Page<AdminCustomerSummary>` sort `created_at DESC,id DESC`:
```
AdminCustomerSummary {customer:CustomerView, user:UserSummary|null, subscription_count:int>=0, wallet_balance_irr:int|null}
```
  - `GET /admins/customers/{id}?subscription_cursor=&subscription_limit=` (`id` = telegram_customers.id UUID; `subscription_limit 1..100 default 20`; response `AdminCustomerDetailView`:
```
AdminCustomerDetailView {
  customer: CustomerView,
  user: UserSummary|null,
  subscriptions: Page<SubscriptionSummary>,  // sort created_at DESC,id DESC
  wallet: WalletView|null,
  subscription_count: int>=0
}
```
  - 404 `customer_not_found`; no secrets/cards.
- `GET /admins/subscriptions?customer_id=&status=&cursor=&limit=`:
  - `customer_id?` UUID (telegram_customers.id), `status?` enum `active|expired|quota_exceeded|revoked`, limit default 20 max 100; response `Page<AdminSubscriptionSummary>` sort `created_at DESC,id DESC`:
```
AdminSubscriptionSummary {subscription:SubscriptionSummary, customer_id:uuid, telegram_id:string, access_profile_id:uuid}
```
  - `GET /admins/subscriptions/{id}` → `AdminSubscriptionDetailView`:
```
AdminSubscriptionDetailView {
  subscription: SubscriptionDetail,
  user: UserSummary,
  access_profile: AccessProfileSummary,
  credential_summary: CredentialSummary,
  online_summary: OnlineSummary,
  reservation_summary: ReservationSummary
}
```
  404 `subscription_not_found`; no token/password/ciphertext/snapshot secret; read-only.
- Existing admin list endpoints (wallet topups/withdrawals/receipts/refunds/overpayments/support/sensitive ops) keep Phase 0.5 filters plus exact enum/limit/cursor contract from §3.1; responses `Page<...>` (not bare lists).

### 3.4 Sensitive-operation parameters exact union (excerpt; all actions closed)

`SensitiveOperationView.parameters` must validate per `action` (JSON strict; no card/CVV/full secret):
- `payment_decision`: `{payment_id:uuid, receipt_id?:uuid, decision:"approved|rejected", reason?:string<=500}`
- `wallet_topup_decision`: `{wallet_topup_id:uuid, decision:"approved|rejected", reason?:string<=500}`
- `wallet_adjustment`: `{wallet_id:uuid, amount_irr:int !=0, direction:"credit|debit", reason:string1..500}`
- `refund_decision`: `{refund_id:uuid, decision:"approved|rejected", reason?:string<=500, amount_irr:int>0}`
- `withdrawal_request`: `{amount_irr:int>0, first_name:string1..100, last_name:string1..100, card_last4:string4 digits}` (full card only `encrypted_secrets`)
- `withdrawal_decision`: `{withdrawal_id:uuid, decision:"paid|rejected", reason?:string<=500, expected_version:int>=1, amount_irr:int>0}`
- `overpayment_resolution`: `{case_id:uuid, resolution:"no_credit_writeoff|manual_wallet_adjustment|external_refund", reason:string1..500}`
- `subscription_financial_mutation`: `{subscription_id:uuid, product_id:uuid, action:"renew|add_volume|add_time", amount_irr:int>=0, expected_version:int>=1}`
- `subscription_delete`: `{subscription_id:uuid, reason:string1..200, expected_version:int>=1}`
- `admin_action`: discriminated nested `{action: AdminActionType, payload: exact typed object}` where AdminActionType list and payload shapes are Phase 0.5 doc 04 §6 exact (`product.create/update/delete`, `customer.block/unblock`, `receipt.unavailable`, `reseller_application.decide`, `support.reply/close`, `broadcast.create`, `settings.update`, `texts.update`) with `ProductInput` typed fields and `settings: ProductSettings {}`.

`SensitiveOperationView` exact:
```
{id:uuid, action:closed enum, resource_type:string<=64, resource_id:uuid, resource_version:int|null, parameters:typed union above, card_last4:string|null, status:closed enum, requested_by_admin_telegram_id:string|null, requested_by_telegram_id:string|null, expires_at:string, created_at:string, challenge_expires_at:string|null, confirmed_by_administrator_id:uuid|null, completed_at:string|null, result_code:string<=64, result_ref:string<=128|null, version:int>=1}
```
No token/hash/encrypted secrets.

### 3.5 Error/status/auth/exclusion rules

- All endpoint errors use `Problem` envelope; status mapping: 400 `validation_failed` (malformed JSON/unknown field/duplicate key/pattern/range); 401 unauthenticated; 403 `forbidden` (peer/actor/ownership/blocked/disabled, no oracle); 404 `*_not_found`; 409 `conflict|version_conflict|resource_changed|idempotency_conflict`; 422 semantic validation/foreign reference; 429 rate limit with `Retry-After`; 500 internal; 503 temporarily unavailable (no token/secret detail).
- Cursor binds route/filter/tenant; tampered/wrong-route cursor → 422.
- Sensitive-field exclusion: tokens, `bot_token`, confirmation token/hash, `encrypted_secrets`, full card number, card CVV, password/credential secret/ciphertext, authd public/private keys, Telegram file binary, internal filesystem paths, SQL/stack traces must never appear in any response DTO, audit, log or error; `card_last4`/masked only; `bot_token` only runtime-config peer endpoint.
- Authorization: customer endpoints ownership; admin endpoints require authenticated H2MP web administrator session with RBAC read permissions OR enabled Telegram admin via bot peer read-only (no mutations); tenant scoping enforced in every query; disabled admin/customer immediately denied; no cross-tenant or cross-user enumeration.

## 4. Withdrawal decision version binding (FIN-03 / API-03)

- Bot `POST /admins/withdrawals/{id}/decision-request` body `{admin_telegram_id:string digits, decision:"paid|rejected", reason?:string<=500, expected_version:int>=1, idempotency_key:string 1..200}`; server locks withdrawal (`FOR UPDATE`/`BEGIN IMMEDIATE`), requires status `processing` and `version == expected_version`; else 409 `conflict`/`version_conflict`; creates `sensitive_operation_requests(action='withdrawal_decision', resource_type='reseller_withdrawal', resource_id=id, resource_version=withdrawal.version, parameters={withdrawal_id,decision,reason,expected_version,amount_irr}, request_hash=canonical full request)` pending_confirmation; no ledger mutation; returns SensitiveOperationView.
- Web challenge/confirm (`06`/Phase 0.5 confirmation flow): challenge requires web admin session+RBAC+step-up; creates one-time token (32 random bytes base64url, hash HMAC stored, TTL 300s) returned once; confirm requires token + `version` of sensitive op + admin + step-up; in one tx lock sensitive op, verify token hash/expiry/request hash/resource; lock withdrawal, require status processing and `withdrawal.version == op.resource_version`; if changed set op status `cancelled`, result_code `resource_changed`, clear token hash/encrypted secrets, audit `sensitive_operation.resource_changed`, return 409 `resource_changed`; else insert ledger (`withdrawal_paid` amount 0 or `withdrawal_release` +amount), update withdrawal status/paid_at/reviewed fields/`version=version+1`, set op completed/result_ref, clear token hash/encrypted secrets, audit, commit. One winner under lock; concurrent second sees status no longer processing/version mismatch → 409/conflict; idempotent same key/token replay returns stored result only if completed; token consumed once.
- Direct web endpoints `/api/v1/commerce/withdrawals/{id}/reject|mark-paid` require an existing pending `withdrawal_decision` sensitive op (or web `decision-challenge` creates one with expected_version from body) and execute same challenge/confirm flow; no direct unconfirmed mutation.
- `withdrawal_request` confirm creates withdrawal `status='processing', version=1` + reserve ledger as Phase 0.5 doc 03; card re-encrypted with withdrawal AAD, sensitive op secrets/token hash cleared. Full details from doc 03 retained.

## 5. Shared contract tests

`API-T02` (all DTO/fields/bounds/errors/idempotency), `API-T04` (detail/list/pagination/authorization/IDOR/sensitive exclusions), `API-T05` (schema/sensitive union), `OPS-T01` (token states), `OPS-T05` (getMe/redaction), `FIN-T03` (withdrawal version/concurrency). All not implemented/executed.

**Retention correction:** no seven-day deletion of idempotency rows, notifications, support records, processed updates or audit; fields retained; token/secret clearing only security cleanup. See `13-retention-policy-correction.md`.
