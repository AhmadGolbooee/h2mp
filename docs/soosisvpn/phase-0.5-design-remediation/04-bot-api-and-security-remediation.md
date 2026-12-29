# 04 — Internal Bot API and Security Remediation (API)

> **Phase 0.7 authority note (normative):** Superseded/amended by `docs/soosisvpn/phase-0.7-final-design-remediation/06-bot-api-and-token-lifecycle-final-contract.md` where conflicting: token activation/deactivation `disabled` state and runtime-config/drain matrix (`NEW-03`, OPS-01), exact validation failure/ciphertext behavior (OPS-02), complete admin/customer detail/list DTOs/pagination/errors/authorization (`NEW-04`, API-04), withdrawal decision version binding (FIN-03/API-03). **Retention correction:** no seven-day deletion/sweep/scrub; support/idempotency/notification rows retained (`13-retention-policy-correction.md`); ignore "retention 7d" phrases below.

**Status:** Normative design correction (amended by Phase 0.7); not implemented/tested/runtime verified. Supersedes conflicting Phase 0.3 `04` and Phase 0.4 findings API-01..09 (incl. CRITICAL API-02). DDL in doc 01 is authoritative as amended by Phase 0.7 doc 05.

## 1. Transport, limits, peer auth, versions

| Property | Normative contract |
|---|---|
| Socket | `/run/h2mp-bot/control.sock`; dir `/run/h2mp-bot` `0750 h2mp:h2mp-bot`; socket `0660 h2mp:h2mp-bot`; no TCP/UDP listener. Server creates socket with stale-inode cleanup; tmpfiles creates dir at boot (doc 05). |
| Peer auth | Linux `SO_PEERCRED` before request handling: UID must equal `h2mp-bot` UID and GID must equal `h2mp-bot` primary GID (configured from helper/user lookup); wrong/missing/other OS -> 403 safe JSON; non-Linux boundary unsupported/fails startup. |
| HTTP/JSON | HTTP/1.1 Unix socket; `Content-Type: application/json` for bodies; UTF-8; strict JSON rejects duplicate keys/unknown fields/trailing data/depth>8; `Cache-Control: no-store`; no body in logs. |
| Headers | `X-Request-Id` optional `^[A-Za-z0-9_-]{1,64}$`; `Idempotency-Key` required on every mutation, `1..200` printable ASCII 0x21..0x7E; `If-Match` where versioned; `Content-Length` bounded. |
| Global limits/timeouts | header bytes ≤16 KiB; URL ≤2 KiB; default body ≤64 KiB; server `ReadHeaderTimeout=3s`, `ReadTimeout=5s`, `WriteTimeout=10s`, `IdleTimeout=30s`; per-connection concurrent requests 1; global in-flight ≤64; bot client timeout > server timeout (10s); rate limits per table §1.4. Per-operation body caps in §3 tables override lower. |
| Cancellation | Client disconnect cancels context; if DB tx commits, client must retry same idempotency key; server never rolls back committed financial state on disconnect; timeout returns `timeout` only when no commit occurred, otherwise retry idempotently. |
| Protocol version | `/internal/bot/v1/...`; `GET /health` returns `{ok,server_version,schema_version,bot_protocol_min:"1.0",bot_protocol_max:"1.0",commerce_enabled,multi_subscription_enabled,capabilities:["commerce","bot-token-v1","sensitive-confirm-v1"]}`; bot refuses mutations if min/max unsupported (426 `protocol_incompatible`), reads only if compatible. |

### 1.1 Runtime config and report (OPS-01/API-04)

`GET /internal/bot/v1/runtime-config` (peer bot only, no-store, audit `bot.runtime_config.read` no token) -> 200 always when server healthy:

```json
{"tenant_id":"uuid","protocol_version":"1.0","activation_state":"idle|pending_activation|activating|active|rolling_back|failed|disabled",
 "desired_token_version":2,"desired_token_version_id":"uuid|null","active_token_version":1,"active_token_version_id":"uuid|null",
 "previous_token_version":1,"previous_token_version_id":"uuid|null",
 "bot_token_version":2,"bot_token":"only-if-allowed|null","bot_username":"string|null",
 "public_subscription_base_url":"https://...","poll_interval_seconds":5,
 "drain_required":false,"activation_deadline":"RFC3339|null","failure_code":""}
```

`bot_token` is non-null only when `desired_token_version_id` refers to a version with status `validated_pending_activation`, `active`, or `previous_valid` (rollback) AND activation_state is `pending_activation|activating|active|rolling_back`; never for `pending_validation/failed/revoked/superseded` or when `drain_required=true`; `bot_token_version` matches returned token. `drain_required=true` when activation_state is `activating|rolling_back` and desired_token_version_id != active/previous token loaded by bot? Server cannot know loaded version; it returns `drain_required=true` whenever activation_state in `activating|rolling_back` and desired token version differs from the version last reported healthy/loaded by bot; bot compares `desired_token_version` to its loaded version and drains/restarts if different. If no valid token available, returns 200 with `bot_token:null`, `activation_state` idle/pending_activation/failed; bot remains idle/unconfigured (does not require 503). Server unavailable/socket missing -> bot retries/idle.

`POST /internal/bot/v1/runtime/report` peer bot only, body ≤4 KiB: `{token_version: int, token_version_id: uuid, state:"healthy|unhealthy|idle", telegram_bot_id?: string, telegram_username?: string, error_code?: string 0..64}`; validates version/id matches bot_token_versions; updates `bot_activation_state.last_bot_report_at`, `failure_code` (safe code only), audit `bot.runtime_report` no token; response `{ok:true, activation_state, desired_token_version_id, drain_required}`. H2MP activation worker (server ticker, exact component `app.BotActivationWorker`) checks `activating` rows every 1s: healthy report matching desired within 60s -> activate new version/old previous_valid/status active/audit; timeout/unhealthy -> status rolling_back, desired=previous_valid (or idle/failed if none), audit; activation failure never changes H2MP core health.

### 1.2 Actor model and audit mapping

Socket peer = `h2mp-bot` service. Every customer/admin operation carries `telegram_id` or `admin_telegram_id` resolved from Telegram update; H2MP validates against `telegram_customers.status='active'`/`telegram_admins.enabled=true` on every call (no cache; disabled immediately denied). Audit `actor_type='system'`, `actor_id='h2mp-bot'` for bot-originated requests; metadata `telegram_actor_kind` (`customer|telegram_admin`), `telegram_user_id`, `operation_id`, `request_id`; web panel admin actions `actor_type='admin'`, `actor_id=<administrator_id>`; ledger actor_type enum in doc 01 (`system`/`admin` etc.) with actor_id `h2mp-bot` or `admin:<id>`. No secrets/card/receipt content/token in audit. Bot residual trust: all mutating admin operations (including non-financial product/settings/texts/broadcast/block/reseller decisions) are **requests** creating `sensitive_operation_requests(action='admin_action'|specific action)` finalized only in web panel; bot cannot mutate commerce state directly; read-only admin queries allowed. Customer operations remain server-authorized; residual compromised-bot impersonation of known customer IDs accepted/controlled by audit/rate limits/alerting and owner decision OD-10; delivery endpoints only return data for validated telegram_id/ownership and are rate-limited/audited without secrets.

### 1.3 Idempotency contract (API-07)

- Canonical JSON: UTF-8, object keys sorted by Unicode code point, arrays order preserved, no whitespace; values only string/int (JSON numbers no fractional/exponent; reject float), boolean, null only where schema allows; omit absent optional fields; reject duplicate keys/unknown fields. `request_hash = sha256_hex("POST\n" + path + "\n" + tenant_id + "\n" + actor_kind + "\n" + actor_id + "\n" + route_scope + "\n" + canonical_json)`.
- Scope tuple `(tenant_id,actor_kind,actor_id,route_scope,idempotency_key)` unique in `commerce_idempotency`; `expires_at = created_at + 7 days`; `response_body` stores only redacted safe JSON (no tokens/card/receipt content/QR/secret), `status pending|completed`.
- Same key + same hash: completed -> replay original status/body + `Idempotent-Replayed: true`; pending -> wait up to 2s then 409 `idempotency_in_progress` (retryable); expired/absent row -> execute; per-operation permanent business unique keys (table below) prevent duplicate effects even after idempotency row purge; replay after expiry returns current idempotent result via business key/current state, never duplicates. Same key + different hash -> 409 `idempotency_conflict`. Secret-bearing responses never stored; replay returns resource ID/status and re-fetch via authorized delivery endpoint.
- Permanent business keys: order `(tenant,customer,client_request_id)`; payment/topup `(tenant,idempotency_key)`; refund `(tenant,idempotency_key)` + active refund per order; withdrawal `(tenant,idempotency_key)` + sensitive op unique `(tenant,idempotency_key)`; receipt new row per submission (no overwrite); payment decision `payment_id UNIQUE`; settlement/fulfillment `order_id UNIQUE`; ledger `(tenant,idempotency_key)` + settlement/refund unique indexes; gift claim `(tenant,customer,product_id)`; attribution `(tenant,customer_id)`; support message Telegram message unique; notification `(tenant,customer,dedupe_key)`; sensitive op `(tenant,idempotency_key)`.

### 1.4 Closed error codes/status/retryability

| Code | HTTP | Retryable | Meaning |
|---|---:|---|---|
| `validation_failed` | 422 | no | schema/field/enum/bounds; body `errors[]` |
| `invalid_query` | 422 | no | bad cursor/filter/limit |
| `unauthenticated` | 401 | no | service auth invalid |
| `forbidden` | 403 | no | peer/actor/ownership/blocked/disabled denied (no oracle) |
| `not_found` | 404 | no | absent or not owned |
| `conflict` | 409 | no | state conflict/duplicate final decision/claim |
| `precondition_failed` | 412 | no | If-Match/version/resource changed |
| `idempotency_conflict` | 409 | no | same key different payload |
| `idempotency_in_progress` | 409 | yes | pending request |
| `protocol_incompatible` | 426 | no | bot/server protocol mismatch |
| `confirmation_required` | 403 | no | sensitive op not confirmed |
| `confirmation_expired` | 409 | no | token expired/consumed/invalid |
| `confirmation_rate_limited` | 429 | yes | challenge/confirm attempts exceeded; Retry-After |
| `overpayment_review_required` | 409 | no | approval exceeds remaining/no auto credit |
| `insufficient_funds` | 409 | no | wallet balance insufficient |
| `gateway_disabled` | 403 | no | gateway disabled v1 |
| `receipt_unavailable` | 409 | no | receipt metadata unavailable; replacement allowed |
| `rate_limited` | 429 | yes | rate limit; Retry-After |
| `timeout` | 504 | yes | bounded op timeout, no commit |
| `unavailable` | 503 | yes | dependency temporarily unavailable |
| `internal_error` | 500 | yes bounded | safe internal error/request_id only |
| `bot_token_not_configured` | 503 | yes | no valid runtime token (not used by runtime-config; web/API status) |

Errors RFC 9457 `{type,title,status,code,detail?,request_id?,errors?}`; no secrets/stack/DB details. Rate limits default: customer mutations 30/min per telegram_id, reads 120/min; admin reads 120/min; bot global 600/min; challenge issuance 5/min per admin/op; confirm attempts 5/5min per admin/op; exceeding -> 429 `rate_limited`/`confirmation_rate_limited` with Retry-After. Server per-connection concurrency 1, global in-flight 64; excess -> 503 `unavailable` Retry-After 1.

## 2. Exact DTOs

All IDs UUIDv7 strings; Telegram IDs numeric `^[0-9]{1,20}$`; timestamps RFC3339 UTC; amounts integer toman; strings UTF-8 no NUL/CR/LF where noted; `?` optional, `null` only where marked.

```text
CustomerRef {telegram_id:string, username?:string<=64, first_name?:string<=128, last_name?:string<=128}
CustomerView {id,telegram_id,status:"active|blocked",h2mp_user_id?:uuid,created_at,updated_at}
ProductInput {name:string1..200, description?:string<=2000, kind:"paid|gift|volume_addon|time_addon", access_profile_id?:uuid,
 duration_days?:int1..36500, volume_limit_bytes?:int>=0, max_concurrent_connections?:int0..100000, price_irr:int>=0,
 active?:bool, total_capacity?:int>=1|null, display_order?:int, settings?:object}
ProductView {id,tenant_id,name,description,kind,access_profile_id?,duration_days?,volume_limit_bytes?,max_concurrent_connections,
 price_irr,active,deleted_at?,total_capacity?,sold_count,display_order,settings,created_at,updated_at,version}
OrderView {id,purpose,product_id?,product_snapshot:object,target_subscription_id?,target_user_id?,subtotal_irr,discount_irr=0,
 amount_irr,paid_amount_irr,status,payment_method?,fulfillment_status:"none|effect_pending|retrying|enforced|failed_retryable|dead_letter|manual_review|compensated|cancelled",
 service_status:"none|pending_activation|retrying|enforced|failed|manual_review|compensated|cancelled",client_request_id,created_at,updated_at,paid_at?,cancelled_at?,refunded_at?,version}
PaymentView {id,order_id?,purpose,method,status,amount_irr,currency:"IRR",idempotency_key,created_at,updated_at,approved_at?,rejected_at?,version}
WalletView {wallet_id,owner_type,owner_id,currency,balance_irr,version,updated_at}
LedgerEntryView {id,entry_type,amount_irr,balance_after_irr,reference_type?,reference_id?,order_id?,payment_id?,settlement_id?,refund_id?,withdrawal_id?,created_at,reason}
ReceiptView {id,payment_id,submitter_telegram_id,admin_chat_id,admin_message_id?,source_chat_id?,source_message_id?,receipt_caption_token?,status,reviewed_at?,rejection_reason?,note,created_at}
RefundView {id,order_id,payment_id?,customer_id,amount_irr,status,reason,requested_at,reviewed_at?,completed_at?,sensitive_operation_id?,version}
WithdrawalView {id,reseller_id,wallet_id,amount_irr,status:"processing|paid|rejected",first_name,last_name,card_last4,masked_card:"****<last4>",requested_at,reviewed_at?,paid_at?,reason}
SensitiveOperationView {id,action,resource_type,resource_id,resource_version?,parameters:object,card_last4?,
 status:"pending_confirmation|challenge_issued|completed|rejected|expired|failed|cancelled",requested_by_admin_telegram_id?,
 requested_by_telegram_id?,expires_at,created_at,challenge_expires_at?,confirmed_by_administrator_id?,completed_at?,result_code?,result_ref?,version:int}
SubscriptionSummary {id,user_id,label,status:"active|expired|quota_exceeded|revoked",effective_status,expires_at?,max_concurrent_connections,
 quota_summary?:[{quota_id,period,limit_bytes,used_bytes,reserved_bytes,remaining_bytes?,resets_at}],created_at,updated_at,version}
SubscriptionDetail {summary:SubscriptionSummary,usage:{upload_bytes:int,download_bytes:int,used_bytes:int,total_bytes?:int,remaining_bytes?:int,quota_state:string,expires_at?}}
DeliveryPackage {subscription_id,urls:{mihomo:string,xray:string,"singbox-full":string},qr?:{format:"png|svg",content_type,base64}}
CardInstructions {card_number?:string<=64,card_holder?:string<=128,bank_name?:string<=128,instructions?:string<=2000}
WalletTopupView {id,customer_id,payment_id,amount_irr,status:"pending|awaiting_review|approved|rejected|cancelled",created_at,reviewed_at?}
ResellerApplicationView {id,customer_id,status:"pending|approved|rejected",reason,reviewed_at?,created_at}
ResellerView {application?:ResellerApplicationView,reseller?:{id,status:"active|suspended",approved_at},wallet:WalletView,withdrawals:[WithdrawalView]}
CommerceSettings {card_number?:string<=64,card_holder?:string<=128,bank_name?:string<=128,card_instructions?:string<=2000,public_subscription_base_url?:string<=256,support_enabled?:bool,broadcast_rate_per_minute?:int1..60}
SettingsView {tenant_id,settings:CommerceSettings,updated_at,version}
TextTemplateView {key:string<=64,body:string<=4096,updated_at,version}
SupportMessageView {id,conversation_id,direction,message_type,text_body?,telegram_file_id?,admin_telegram_id?,telegram_message_id?,created_at,retention_expires_at}
SupportConversationView {id,customer_id,status:"open|closed",created_at,last_activity_at,closed_at?,retention_expires_at,messages?:[SupportMessageView]}
NotificationDue {id,customer_id,telegram_id,kind,payload:object,dedupe_key,attempts,attempt,lease_token,lease_expires_at}
ConfirmationChallenge {operation_id,token:string,expires_at,confirmation_channel:"web_panel|independent"}
ProductSnapshot {name,description,kind,access_profile_id?,duration_days?,volume_limit_bytes?,max_concurrent_connections,price_irr}
```

`OrderView.service_status` derivation exact: fulfillment status `effect_pending` -> `pending_activation`; `retrying` -> `retrying`; `enforced` -> `enforced`; `failed_retryable` -> `failed`; `dead_letter`/`manual_review` -> `manual_review`; `compensated` -> `compensated`; `cancelled` -> `cancelled`; no fulfillment -> `none`. `effective_status`: account disabled/deleted -> `blocked`; subscription active and expiry future and no exhausted disable quota -> `active`; subscription status expired or expiry past -> `expired`; quota_exceeded -> `quota_exceeded`; revoked -> `revoked`.

## 3. Operations (exact request/response/auth/validation/errors/idempotency/audit)

All list endpoints return `{items:[...],next_cursor?:string}`; limit default 50 max 200; cursor opaque HMAC-signed/expiring; filter lengths ≤128. Auth column: `C` customer validated active telegram_id; `A` admin validated enabled admin_telegram_id; `B` bot peer only; `W` web admin session/API key+RBAC+CSRF/Origin (step-up noted). Every mutation requires Idempotency-Key and writes audit with actor mapping §1.2; audit action names listed. Validation failure/error codes from §1.4 unless listed; auth failure 401/403.

### 3.1 Customer operations

| Method/Path | Request | Response | Auth/validation/errors/idempotency/audit |
|---|---|---|---|
| `POST /customers/upsert` | `CustomerRef` | `CustomerView` | C/B; upsert by `(tenant,telegram_id)`; blocked returns view for read/upsert idempotent, mutations forbidden; audit `customer.upserted`; body 4KiB |
| `GET /customers/{telegram_id}` | path | `CustomerView` + linked user/subscriptions summary | C/B; ownership; errors not_found; read |
| `GET /products?kind=&cursor=&limit=` | query | `{items:[ProductView],next_cursor?}` | B; active non-deleted only; kind enum optional; errors invalid_query |
| `POST /orders` | `{telegram_id,product_id,purpose,target_subscription_id?,client_request_id:string1..128}` | `OrderView` | C; server loads active product, validates purpose/kind/target ownership, capacity, computes prices (discount=0), snapshots ProductSnapshot; no client amount; idempotency key + business `(tenant,customer,client_request_id)`; audit `order.created`; body 8KiB; errors validation/forbidden/conflict/precondition |
| `GET /orders?status=&cursor=&limit=`, `GET /orders/{id}` | query/path | OrderView/list | C; ownership no oracle; read |
| `POST /orders/{id}/cancel` | `{telegram_id,idempotency_key?}` (key also header) | `OrderView` | C; only pending_payment with no approved payments; else 409 conflict; audit `order.cancelled`; body 4KiB |
| `POST /orders/{id}/payments` | `{telegram_id,method:"card_to_card",amount_irr?:int>0<=remaining,idempotency_key?}` | `{payment:PaymentView,card_instructions:CardInstructions}` | C; server validates order status pending/partially_paid, amount<=remaining, method card_to_card only (gateway 403 gateway_disabled, wallet use pay-wallet); creates payment status `pending` (receipt submission moves to `awaiting_review`); audit `payment.created`; body 8KiB; errors validation/conflict/overpayment_review_required/forbidden |
| `POST /payments/{id}/receipts` | `{telegram_id,admin_chat_id,admin_message_id,source_chat_id?,source_message_id?,receipt_caption_token?,telegram_file_id?,note?<=2000,replacement_of_receipt_id?}` | `ReceiptView` | C; payment owned, status pending/awaiting_review, no final decision; admin_chat_id must equal configured group; creates new row never overwrite; replacement_of_receipt_id must belong to same payment; max 20 receipts/payment else 409 conflict; no image bytes; sets payment awaiting_review; audit `receipt.submitted`; body 8KiB |
| `GET /payments/{id}/receipts?telegram_id=` | path/query | list ReceiptView | C; ownership; read |
| `POST /wallet/topups` | `{telegram_id,amount_irr:int>0,method:"card_to_card",idempotency_key?}` | `{payment:PaymentView,topup:WalletTopupView,card_instructions:CardInstructions}` | C; amount 1..1,000,000,000 toman; creates payment+wallet_topup; audit `topup.created`; body 8KiB; gateway disabled |
| `GET /wallet?telegram_id=`, `GET /wallet/ledger?telegram_id=&cursor=&limit=` | query | WalletView/list LedgerEntryView | C; own wallet only; read |
| `POST /orders/{id}/pay-wallet` | `{telegram_id,idempotency_key?}` | `{order:OrderView,payment:PaymentView,wallet:WalletView}` | C; pays full remaining in one tx; sufficient balance; no debt payment; audit `order.wallet_payment`; body 4KiB; errors insufficient_funds/conflict |
| `GET /subscriptions?telegram_id=&cursor=&limit=`, `GET /subscriptions/{id}?telegram_id=`, `/subscriptions/{id}/delivery?telegram_id=`, `/subscriptions/{id}/qr?telegram_id=&output=png|svg&size=64..2048` | query/path | SubscriptionSummary/list / SubscriptionDetail / DeliveryPackage / QR bytes | C; ownership; delivery exact formats `mihomo`,`xray`,`singbox-full`+QR; renderer eligibility active/not expired/no gaps/quota; no token in logs/audit; no-store; delivery audit `subscription.delivery`; body none |
| `POST /gifts/{product_id}/claim` | `{telegram_id,idempotency_key?}` | `SubscriptionSummary` | C; active gift, capacity/claim unique, creates/reuses H2MP user+subscription/credential atomically; no rewards; audit `gift.claimed`; body 4KiB; conflict second claim |
| `GET /gifts?telegram_id=` | query | active gifts + claim state | C; read |
| `GET /referrals/link?telegram_id=` | query | `{url:string,token:string}` | C; lazy create one active link; audit `referral.link` if created; read otherwise |
| `POST /attributions` | `{telegram_id,link_token:string<=128}` | `{attribution_type,owner_id,attributed_at}` | C; insert-only first valid, no reassignment; unique `(tenant,customer_id)`; audit `attribution.created`; body 4KiB |
| `POST /reseller/applications` | `{telegram_id,note?:string<=500}` | ResellerApplicationView | C; no pending/approved; unique active index; audit `reseller.application`; body 4KiB |
| `GET /reseller?telegram_id=` | query | ResellerView | C; own only; read |
| `POST /reseller/withdrawals` | `{telegram_id,amount_irr:int>0,first_name:string1..100,last_name:string1..100,card_number:string12..19 digits,idempotency_key?}` | `{operation:SensitiveOperationView,card_last4:string}` | C; active reseller; amount<=current wallet balance at request (revalidated at confirm); card encrypted in `encrypted_secrets` with AAD; parameters excludes card; creates pending sensitive op action `withdrawal_request`; **no reserve/ledger effect**; audit `withdrawal.requested` no card; body 8KiB; errors validation/forbidden/insufficient_funds |
| `GET /reseller/withdrawals?telegram_id=` | query | list WithdrawalView masked | C; own only; read |
| `POST /support/messages` | `{telegram_id,conversation_id?,message_type:"text|photo|file",text_body?:string<=4096,telegram_file_id?:string<=256,telegram_message_id?:string<=64}` | SupportMessageView | C; create/open conversation; `text` requires text_body; `photo/file` requires telegram_file_id; metadata/text only; no binary; resend creates new row; unique `(tenant,conversation,direction,telegram_message_id)` if present; conversation last_activity/retention updated same tx; retention message `created_at+7d`, conversation `max(last_activity,closed_at,created_at)+7d`; audit optional `support.message`; body 8KiB |
| `GET /support/conversations?telegram_id=` | query | list SupportConversationView (in-window only) | C; ownership; expired excluded; read |
| `GET /notifications/due?limit=` | query | `{items:[NotificationDue],next_cursor?}` | B; claims/leases rows transactionally (lease 60s, attempt++, lease_token UUID, attempt row); response includes lease_token/attempt/lease_expires_at; audit no content; read+lease mutation |
| `POST /notifications/{id}/result` | `{lease_token:string,attempt:int,status:"sent|failed|dead_letter",telegram_message_id?:string<=64,error_code?:string<=64}` | `{id,status,attempts,next_attempt_at}` | B; validates lease_token/attempt/current lease; idempotent same attempt/result -> existing; stale/duplicate different result -> 409 conflict; sent -> sent; failed -> failed/backoff; attempts>=8 -> dead_letter; no financial effect; body 4KiB |

### 3.2 Administrator operations

**Rule:** Every mutating admin operation below creates a `sensitive_operation_requests` row (action-specific or `admin_action`) and **does not mutate commerce state**; final execution occurs only via authenticated H2MP web-panel challenge+confirm (§4), except `POST /admins/refunds` which only creates a `refunds` row in `requested` status (no ledger/order/subscription effect; audited non-final request) so a refund can be referenced by the later `refund_decision` confirmation. Bot admin endpoints return `SensitiveOperationView` (or read-only views; `POST /admins/refunds` returns `RefundView`). Admin authorization checks `admin_telegram_id` enabled on every call; body limits ≤16 KiB unless noted.

| Method/Path | Request | Response / resulting action |
|---|---|---|
| `GET /admins/products`, `GET /admins/products/{id}` | query/path | list/ProductView incl inactive/deleted; read-only |
| `POST /admins/products`, `PATCH /admins/products/{id}`, `DELETE /admins/products/{id}` | `{admin_telegram_id,product:ProductInput,idempotency_key}` / `{admin_telegram_id,product_id,changes:ProductInput,version:int,idempotency_key}` / `{admin_telegram_id,product_id,reason,version:int,idempotency_key}` | `SensitiveOperationView` pending `admin_action` (`product.create|update|delete`); soft-delete; immutable product ID; no order/claim mutation |
| `GET /admins/orders?status=&customer_id=&cursor=&limit=`, `GET /admins/orders/{id}` | query/path | OrderView/detail+payments/settlement/fulfillment summary; read-only |
| `GET /admins/customers?telegram_id=&query=&cursor=&limit=`, `GET /admins/customers/{id}`, `GET /admins/customers/{id}/wallet`, `GET /admins/wallets/{id}/ledger?cursor=&limit=` | query/path | CustomerView+user/subscriptions/wallet summary / WalletView / LedgerEntryView list; read-only |
| `POST /admins/customers/{id}/block|unblock` | `{admin_telegram_id,reason:string1..200,idempotency_key}` | `SensitiveOperationView` pending `admin_action` (`customer.block|unblock`); does not delete H2MP user/sub |
| `GET /admins/wallet-topups?status=&cursor=&limit=`, `GET /admins/wallet-topups/{id}` | query/path | WalletTopupView/list; read-only |
| `GET /admins/withdrawals?status=&cursor=&limit=`, `GET /admins/withdrawals/{id}` | query/path | WithdrawalView/list; read-only (card masked; payout-card separate §4.2) |
| `GET /admins/receipts?status=&cursor=&limit=`, `GET /admins/receipts/{id}` | query/path | ReceiptView metadata; no binary; read-only |
| `POST /admins/receipts/{id}/unavailable` | `{admin_telegram_id,reason:string1..200,idempotency_key}` | pending `admin_action` (`receipt.unavailable`); no overwrite/delete |
| `POST /admins/payments/{id}/decision-request` | `{admin_telegram_id,receipt_id?,decision:"approved|rejected",reason?:string<=500,idempotency_key}` | pending sensitive op action `payment_decision`, resource_type `payment`, resource_id; validates payment/receipt ownership/no final decision; web confirm finalizes |
| `POST /admins/wallet-topups/{id}/decision-request` | `{admin_telegram_id,decision:"approved|rejected",reason?:string<=500,idempotency_key}` | pending `wallet_topup_decision`, resource `wallet_topup`; web confirm credits/rejects once |
| `POST /admins/wallets/{id}/adjustment-request` | `{admin_telegram_id,amount_irr:int!=0,reason:string1..500,idempotency_key}` | pending `wallet_adjustment`, resource `wallet`; web confirm posts ledger/debt settlement |
| `POST /admins/refunds` | `{admin_telegram_id,order_id,reason:string1..500,idempotency_key}` | creates `refunds` status requested for paid order (full amount; no ledger); returns RefundView (admin request is not financial effect; audit `refund.requested`) |
| `GET /admins/refunds?status=&cursor=&limit=`, `GET /admins/refunds/{id}` | query/path | RefundView; read-only |
| `POST /admins/refunds/{id}/decision-request` | `{admin_telegram_id,decision:"approved|rejected",reason?:string<=500,idempotency_key}` | pending `refund_decision`, resource `refund`; full-order only; web confirm executes FinalizeFullRefundTx |
| `GET /admins/overpayments?status=&cursor=&limit=`, `POST /admins/overpayments/{id}/resolve-request` | `{admin_telegram_id,resolution:"no_credit_writeoff|manual_wallet_adjustment|external_refund",reason:string1..500,idempotency_key}` | pending `overpayment_resolution`, resource `overpayment_case`; web confirm applies §03 FIN-04 default no auto credit/reward |
| `POST /admins/withdrawals/{id}/decision-request` | `{admin_telegram_id,decision:"paid|rejected",reason?:string<=500,idempotency_key}` | pending `withdrawal_decision`, resource `reseller_withdrawal`; valid only existing withdrawal status processing; web confirm executes Mark/Reject |
| `GET /admins/sensitive-operations/{id}` | path | SensitiveOperationView (no token/hash/encrypted secrets); bot polls status |
| `POST /admins/reseller-applications/{id}/decision` | `{admin_telegram_id,decision:"approved|rejected",reason?:string<=500,idempotency_key}` | `SensitiveOperationView` pending `admin_action` (`reseller_application.decide`); web confirm creates reseller+wallet transactionally/audit |
| `GET /admins/support/conversations?status=&cursor=&limit=`, `POST /admins/support/conversations/{id}/messages`, `POST /admins/support/conversations/{id}/close` | query / `{admin_telegram_id,message_type:"text|photo|file",text_body?:string<=4096,telegram_file_id?,telegram_message_id?,idempotency_key}` / `{admin_telegram_id,idempotency_key}` | `SensitiveOperationView` pending `admin_action` (`support.reply|close`) for mutations; read-only list; retention 7d |
| `POST /admins/broadcasts` | `{admin_telegram_id,text:string1..4096,filter?:{status?:"active|blocked"},idempotency_key}` | `SensitiveOperationView` pending `admin_action` (`broadcast.create`); web confirm enqueues bounded commerce_notifications dedupe `broadcast:<broadcastID>:<customerID>`; no sync mass send |
| `GET /admins/settings`, `PATCH /admins/settings`, `GET /admins/texts`, `GET /admins/texts/{key}`, `PATCH /admins/texts/{key}` | query / `{admin_telegram_id,changes:CommerceSettings,version:int,idempotency_key}` or `{admin_telegram_id,key,body:string<=4096,version:int,idempotency_key}` | `SettingsView`/`TextTemplateView` reads direct; mutations return `SensitiveOperationView` pending `admin_action` (`settings.update|texts.update`); version precondition; no token management |
| `GET /admins/subscriptions?customer_id=&status=&cursor=&limit=`, `GET /admins/subscriptions/{id}` | query/path | subscription detail/usage; read-only |
| `POST /admins/customers/{id}/subscriptions/{sub}/extend-request|add-volume-request|set-active-request|revoke-request|delete-gift-request` | `{admin_telegram_id,params:object,reason:string1..500,idempotency_key}` (extend: `{expires_at}`; add-volume:`{add_bytes>0}`; set-active/revoke:`{}`; delete-gift:`{confirm_subscription_id}`) | pending `subscription_financial_mutation` or `subscription_delete` sensitive op; server validates ownership/state/kind compatibility; web confirm executes transaction-aware subscription service + outbox/audit; delete uses DeleteSubscriptionTx (doc 01 §5) |

## 4. Independent confirmation and challenge lifecycle (API-01, API-02, API-03)

### 4.1 Data/security model

`sensitive_operation_requests` (doc 01 DDL): `parameters` contains non-secret fields only (never card_number/full secrets); `encrypted_secrets BYTEA NULL` contains envelope-encrypted JSON of sensitive fields (only `{card_number}` for `withdrawal_request`) with AAD `SecretAAD(tenantID, requestID, "sensitive_operation_secrets")`; `request_hash` SHA-256 of canonical full request (including card_number) computed before stripping; `confirmation_token_hash TEXT NULL` stores HMAC-SHA-256/hex (pepper derived from master key label `h2mp:confirmation-token:v1`) of challenge token, never plaintext; `challenge_issued_at`, `challenge_expires_at`, `token_consumed_at`, `confirmed_by_administrator_id`, `confirmation_channel`.

Web-panel challenge+confirm flow (minimum normative channel):

1. Bot request creates `sensitive_operation_requests` status `pending_confirmation` (no token, no plaintext card in parameters; encrypted_secrets stored). Returns `SensitiveOperationView` (no token; `card_last4` only).
2. Authenticated H2MP web admin (session + CSRF/Origin + RBAC `commerce:confirm` + step-up) opens operation and calls `POST /api/v1/commerce/sensitive-operations/{id}/challenge` (body `{channel:"web_panel"|"independent"}`; independent only if configured owner decision; default web_panel). Server transaction locks op, requires status `pending_confirmation` (or reissue from `challenge_issued` invalidating old hash/expiry), validates operation not expired (operation TTL default 24h configurable 1..168h; config `commerce.sensitive_operation_ttl_hours`), generates 32-byte CSPRNG token base64url (43 chars), stores HMAC hash + `challenge_expires_at = now+300s` (configurable 60..900s), sets status `challenge_issued`, audit `sensitive_operation.challenge_issued` (no token), returns `ConfirmationChallenge` with token **once** in response over HTTPS `Cache-Control:no-store`, no logging. Web UI holds token in memory and immediately posts confirm; independent channel (if configured) sends token via provider outside bot process and never via bot socket.
3. `POST /api/v1/commerce/sensitive-operations/{id}/confirm` (web session + CSRF/Origin + RBAC `commerce:confirm` + step-up; body `{confirmation_token,version}`; If-Match version) transaction:
   - lock operation row; verify tenant/status `challenge_issued`, `now < challenge_expires_at`, constant-time HMAC hash match, admin permission/step-up, `request_hash` and resource version/state unchanged, resource still valid, encrypted secrets decryptable; verify confirmation channel.
   - execute corresponding domain transaction method from doc 03 (payment/topup/refund/withdrawal/overpayment/wallet/subscription/admin_action) in **same DB transaction**; set `token_consumed_at=now`, `confirmed_by_administrator_id`, `confirmation_token_hash=NULL`, status `completed`, result_code/ref, clear `encrypted_secrets`; audit `sensitive_operation.confirmed` with initiator/confirmer/action/resource/result no token/card; commit. On any validation/domain error transaction rolls back (token remains until expiry; attempt counted); on success one-time consumed. Concurrent confirms: row lock/conditional update ensures one winner; others `confirmation_expired`/`conflict`; replay rejected; retry completed op idempotency key returns stored result/status, no duplicate effect.
4. `POST /api/v1/commerce/sensitive-operations/{id}/reject` (web session+step-up) body `{reason:string<=500,version}`: status `pending_confirmation|challenge_issued` -> `rejected`, clear token hash/encrypted secrets, audit, no effect; `POST .../cancel` same for pending/challenge; expired challenge sweep clears token hash and returns `pending_confirmation` (or status expired at operation TTL), audit; `token_hash` null/zero after expiry/consume/reject/cancel; `encrypted_secrets` cleared after any terminal state (card moved to withdrawal or discarded). Challenge/confirm attempts rate-limited 5/min/5min -> 429 `confirmation_rate_limited`.

### 4.2 Web-panel endpoints for withdrawal/refund and admin_action

- `POST /api/v1/commerce/withdrawals/{id}/reject` and `/mark-paid`: session+RBAC `commerce:confirm`+step-up; body `{confirmation_token?, version, reason?}`; if sensitive op challenge/confirm flow used, call through sensitive-op confirm; direct endpoint accepts `confirmation_token` bound to `withdrawal_decision` op or requires same challenge/confirm two-step; exact implementation: require a pending `withdrawal_decision` sensitive op for withdrawal ID (created by bot decision-request or web panel `POST /api/v1/commerce/withdrawals/{id}/decision-challenge` which creates sensitive op action `withdrawal_decision`); then challenge+confirm executes `Mark/RejectWithdrawalTx`. No state mutation without confirm.
- `GET /api/v1/commerce/withdrawals/{id}/payout-card`: session+RBAC `commerce:confirm`+step-up; status processing only; returns `{withdrawal_id, card_number:string, last4}` `no-store`, no logging/audit card value; audit `withdrawal.card_viewed`; never exposed to bot.
- Typed `admin_action` allowlist in `parameters`: `product.create` payload `{product:ProductInput}`, `product.update` `{product_id,changes:ProductInput,version}`, `product.delete` `{product_id,version,reason}`, `customer.block|unblock` `{customer_id,reason}`, `receipt.unavailable` `{receipt_id,reason}`, `reseller_application.decide` `{application_id,decision,reason}`, `support.reply` `{conversation_id,message_type,text_body?,telegram_file_id?,telegram_message_id?}`, `support.close` `{conversation_id}`, `broadcast.create` `{text,filter?}`, `settings.update` `{changes:CommerceSettings,version}`, `texts.update` `{key,body,version}`. Web confirmation dispatcher revalidates payload schema/resource version/state; unknown/mismatched action rejected 422.
- Master-key rotation: confirmation HMAC pepper derived from master key `h2mp:confirmation-token:v1`; during `RotateMasterKeyData` (same transaction) clear `confirmation_token_hash=NULL`, `challenge_issued_at=NULL`, `challenge_expires_at=NULL` for all `challenge_issued` sensitive ops and set status `pending_confirmation`; re-challenge required; audit; no plaintext token persisted. Add to doc 05 §4 rotation list.
- `POST /api/v1/commerce/refunds`: session+RBAC `commerce:confirm` creates refund requested for order (no ledger; admin request); or bot admin `/admins/refunds`; then decision-request/challenge/confirm.
- `POST /api/v1/commerce/sensitive-operations/{id}/challenge` and `/confirm` support all actions in DDL enum; `admin_action` dispatcher has closed typed handlers for exact allowed `admin_action` values and payload schemas; unknown action rejected 422.
- Web admin must be enabled H2MP administrator; Telegram admin list is independent; web confirmation actor recorded actual administrator ID; disabled web admin immediately denied; bot socket cannot call web session endpoints (public API session-only; peer socket not browser/session; CSRF/Origin).

## 5. Card/secret handling and residual risks (API-02, API-06, API-09)

- `withdrawal_request` request body card_number validated digits 12..19; server computes `card_last4`; `parameters` stores `{amount_irr,first_name,last_name,card_last4}` only; `encrypted_secrets` stores envelope ciphertext of `{card_number}` with exact AAD; `request_hash` canonical full request hash stored; response/audit/logs/errors never include card_number or token; DB/backup/secret-canary scans assert no card plaintext in parameters/response_body/logs/audit; at confirmation card ciphertext is decrypted in memory and re-encrypted into `reseller_withdrawals.card_number_ciphertext` with AAD `SecretAAD(tenant, withdrawalID, "card_number")`; sensitive op encrypted_secrets cleared; payout-card endpoint only authorized web session.
- Bot residual trust: all mutating admin operations are requests confirmed by web panel; bot cannot finalize financial/irreversible/admin mutations; bot can still relay customer operations (orders/card receipts/wallet payments/gifts/support/withdrawal requests) and read delivery artifacts; server-side ownership/rate/audit/confirmation controls limit impact. Owner risk acceptance OD-10 documented; recommended acceptance includes compromised-bot containment/monitoring/rotation; customer wallet payment/order actions can be spammed within rate limits, audit alerts; no claim bot compromise impossible.
- Receipt metadata: bot must only call receipts endpoint after Telegram forward/send API returns success for configured private admin group; it stores returned `admin_chat_id`/`admin_message_id`/source IDs/caption token; H2MP validates `admin_chat_id` equals configured group ID and payment ownership/status; cannot verify Telegram message without bot token, so residual bot-attested metadata risk is documented; replacements max 20/payment, new rows only, no binary bytes; admin web confirmation still required for payment decision; tests mock Telegram and tamper metadata.
- Response replay never returns secrets (tokens/card/QR body); delivery endpoint re-renders authorized; idempotency response_body stores safe JSON only.

## 6. Required tests

Contract tests for every DTO/endpoint/error/limit/timeout/idempotency/replay/audit; peer UID/GID/cross-UID/real socket/no TCP; card/secret canary scans DB/backup/audit/logs/params; challenge token delivery only web session, no token in bot API/logs/audit/plaintext storage, expiry/one-time/concurrent/wrong-admin/resource-changed/replay/rate-limit; withdrawal request→challenge/confirm→processing→reject/mark-paid/payout-card; refund/overpayment/payment/topup/admin_action flows; bot compromised cannot mutate admin state directly; all error/rate/body/timeout tests. None executed in Phase 0.5.
