# 04 — Normative Internal Bot API, Authorization and Independent Confirmation

> **Phase 0.5 authority note:** Superseded/amended by `docs/soosisvpn/phase-0.5-design-remediation/04-bot-api-and-security-remediation.md` for exact DTO/endpoint/limits/errors/idempotency/audit contracts, card secrets separated into `encrypted_secrets`, challenge-at-web one-time confirmation token delivery (hash only stored), all admin mutations web-confirmed (`admin_action`), withdrawal request/decision split, runtime-config/report schemas and receipt metadata handling. Phase 0.5 prevails on conflicts (including `parameters` containing card and token-undeliverable flow).

**Status:** Specified design correction. Not implemented, not tested, not runtime verified.

This resolves Phase 0.2 critical blocker 4 and incorporates the owner decision on sensitive operations (option 3): sensitive operations may be initiated via Telegram bot, but **final confirmation must occur through the H2MP web panel or an independent confirmation channel**; the bot process alone must never finalize refunds, representative withdrawals, or other sensitive financial operations.

## 1. Transport and security baseline

| Property | Normative requirement |
|---|---|
| Socket | `/run/h2mp-bot/control.sock`; runtime dir `/run/h2mp-bot` owned `h2mp:h2mp-bot` mode `0750`; socket mode `0660`; no TCP/UDP listener |
| Boot creation | Installer-managed `/etc/tmpfiles.d/h2mp-bot.conf` (or fixed helper equivalent) creates dir; `h2mp-server` creates socket with same-inode stale cleanup; bot has group traverse/connect only |
| Peer auth | Linux `SO_PEERCRED` UID/GID allowlist (`h2mp-bot` only) checked before request handling; non-Linux unsupported for this boundary |
| Protocol | HTTP/1.1 over Unix socket; JSON UTF-8; `Content-Type: application/json` for bodies; strict JSON duplicate-key/unknown-field rejection; `Cache-Control: no-store` |
| Path | `/internal/bot/v1/...`; version negotiation via `GET /internal/bot/v1/health` |
| Headers | `X-Request-Id` optional bounded `[A-Za-z0-9_-]{1,64}`; `Idempotency-Key` required on all mutations (1..200 printable ASCII); optional `If-Match` version where defined |
| Limits | default max body 64 KiB; per-operation limits below; header size ≤ 16 KiB; max URL ≤ 2 KiB; server read header timeout 3s, read timeout 5s, write timeout 10s (longer only explicitly bounded operations); idle timeout 30s; bot client timeout must be > server op timeout; server per-connection concurrency bounded; 429 on rate limit |
| Cancellation | Client disconnect cancels request context; if a DB transaction has committed, client must retry with same idempotency key to read result; server does not roll back committed financial state due to disconnect |
| Timeouts | No external Telegram/Agent/Authd calls inside request DB transaction; outbox dispatch async; request timeout returns retryable `timeout` only if no commit, otherwise client retries idempotently |
| Secrets | No token/card/receipt image/subscription token/QR body in logs/errors/audit; responses only return subscription delivery artifacts for authorized delivery endpoint; no bot token except runtime-config over peer-auth |

### 1.1 Health/capability handshake

`GET /internal/bot/v1/health` (no body) → 200:

```json
{
  "ok": true,
  "server_version": "string",
  "schema_version": 18,
  "bot_protocol_min": "1.0",
  "bot_protocol_max": "1.0",
  "commerce_enabled": true,
  "multi_subscription_enabled": true,
  "capabilities": ["commerce", "bot-token-v1", "sensitive-confirm-v1"]
}
```

- Bot must refuse mutations if protocol unsupported; reads/queries safe only if compatible. Version mismatch returns 426/`protocol_incompatible` or health handshake fails; bot reports degraded, no local state changes.
- `runtime-config` (`GET /internal/bot/v1/runtime-config`): response includes `tenant_id`, `bot_token_version`, `bot_token` (only when current desired token status permits activation; see doc 05), `bot_username`, `public_subscription_base_url`, `poll_interval_seconds`; no-store; audit `bot.runtime_config.read` (no token). If no valid token configured returns `bot_token_not_configured` (503) and bot remains inactive.

### 1.2 Actor model and audit mapping

- Socket peer identity = `h2mp-bot` service; every customer/admin operation must carry `telegram_id` (customer) or `admin_telegram_id` (admin) resolved from Telegram update; H2MP validates against `telegram_customers`/`telegram_admins` on every call (no long-lived authorization cache; disabled immediately denied).
- H2MP audit `audit_events.actor_type` CHECK currently allows `admin|api_key|agent|system|cli|public_subscription` (`0001:173`). **Normative mapping without changing audit schema:** bot-originated operations append audit with `actor_type='system'`, `actor_id='h2mp-bot'`, and metadata fields `telegram_actor_kind` (`customer|telegram_admin`), `telegram_user_id`, `operation_id`, `request_id`; web-panel confirmation actions use existing session actor (`actor_type='admin'`, actual `administrator_id`). Financial ledger entries record `actor_type='system'`/`actor_id='h2mp-bot'` or `admin:<id>` plus references; no PII/secrets beyond Telegram ID where needed. If a distinct `bot` actor type is desired later, that is a separate schema/audit migration decision.
- Audit all sensitive customer/admin mutations, admin authorization failures, confirmation issuance/consumption/rejection/expiry, external effect retry/dead-letter, token changes (no token value), retention deletions summary; metadata sanitized via existing redactor; no card number/receipt content/token/config.

### 1.3 Idempotency contract

- Every mutation requires `Idempotency-Key`; canonical request fingerprint = SHA-256 of canonical JSON body (object keys sorted recursively, arrays ordered, no whitespace, UTF-8) plus method/path/tenant/actor/resource; request hash stored in durable operation/table (e.g. `commerce_idempotency` or per-domain unique key) with response status/body or resource ID and expiration. Existing 24h `idempotency_keys` middleware is not sufficient for permanent financial uniqueness; commerce business unique constraints remain authoritative.
- Same key + same fingerprint: replay stored result if completed (status/body/resource); if pending, wait bounded 2s then `idempotency_in_progress` (retryable); if expired retention, apply business state/current result rules defined per operation but never duplicate effect.
- Same key + different fingerprint: 409 `idempotency_conflict`.
- Scope: `(tenant_id, actor_kind, telegram_actor_id_or_service, route_scope, idempotency_key)`; keys bounded 1..200.
- Response replay includes the original HTTP status/body and header `Idempotent-Replayed: true`, except secrets are never stored/replayed: `commerce_idempotency` stores no plaintext subscription tokens, card data, receipt content or bot tokens. Creation replay returns the subscription ID/status without a token; the bot re-fetches delivery from the authorized `/subscriptions/{id}/delivery` endpoint. Secret-bearing responses are redacted/omitted on replay and in stored response bodies.

### 1.4 Closed error codes/status/retryability

| Code | HTTP | Retryable | Meaning |
|---|---:|---|---|
| `validation_failed` | 422 | no | field/schema/enum/bounds failure (`errors[]` field errors) |
| `invalid_query` | 422 | no | invalid filter/cursor/limit |
| `unauthenticated` | 401 | no | invalid peer/bot auth (peer denial is 403; this for service auth if applicable) |
| `forbidden` | 403 | no | disabled/blocked customer/admin not authorized/ownership denied without oracle |
| `not_found` | 404 | no | resource absent or not owned (no existence oracle) |
| `conflict` | 409 | no | state conflict/duplicate final decision/duplicate claim |
| `precondition_failed` | 412 | no | `If-Match`/version mismatch |
| `idempotency_conflict` | 409 | no | same key different payload |
| `idempotency_in_progress` | 409 | yes | pending idempotent operation |
| `protocol_incompatible` | 426 | no | bot/H2MP or node/authd protocol mismatch |
| `confirmation_required` | 403 | no | sensitive operation requires web/independent confirmation |
| `confirmation_expired` | 409 | no | confirmation token expired/consumed/invalid |
| `overpayment_review_required` | 409 | no | overpayment case requires admin review; no auto credit/reward |
| `insufficient_funds` | 409 | no | wallet balance insufficient |
| `gateway_disabled` | 403 | no | gateway method disabled |
| `receipt_unavailable` | 409 | no | receipt message unavailable/operation conflict; submit replacement via a new receipt record |
| `rate_limited` | 429 | yes | rate limit; `Retry-After` |
| `timeout` | 504 | yes | bounded operation timeout; retry idempotently |
| `unavailable` | 503 | yes | dependency temporarily unavailable (DB/authd/Telegram/outbox) |
| `internal_error` | 500 | yes (bounded) | safe internal error, request ID only |
| `bot_token_not_configured` | 503 | yes | runtime token not valid/active |

All error bodies RFC 9457-style `{type,title,status,code,detail?,request_id?,errors?}`; no secrets/stack/DB details. Unknown errors log request ID, return generic internal_error.

## 2. Normative API operations and schemas

DTO definitions (all fields exact names; types; required unless `?`; bounded lengths in parentheses):

```text
CustomerRef { telegram_id: string numeric (<=20), username?, first_name?, last_name? }
AdminRef { admin_telegram_id: string numeric (<=20) }
ProductView { id, name(<=200), description(<=2000), kind, duration_days?, volume_limit_bytes?, max_concurrent_connections>=0, price_irr>=0, active, capacity?, display_order, settings? }
OrderView { id, purpose, product_id?, product_snapshot, subtotal_irr, discount_irr=0, amount_irr, paid_amount_irr, status, fulfillment_status, created_at, paid_at?, cancelled_at?, refunded_at?, version }
PaymentView { id, order_id?, purpose, method, status, amount_irr, currency, receipt_summary?, created_at, approved_at?, rejected_at?, version }
ReceiptView { id, payment_id, submitter_telegram_id, admin_chat_id, admin_message_id?, source_chat_id?, source_message_id?, receipt_caption_token?, status, reviewed_at?, rejection_reason?, created_at }
WalletView { wallet_id, owner_type, owner_id, balance_irr, currency, version }
LedgerEntryView { id, entry_type, amount_irr, balance_after_irr, reference_type?, reference_id?, created_at, reason? }
SubscriptionSummary { id, user_id, label?, status, effective_status, expires_at?, max_concurrent_connections, quota_summary?, created_at }
DeliveryPackage { subscription_id, urls: {mihomo, xray, singbox-full}, qr?: {format:"png|svg", content_type, base64} }
SensitiveOperationView { id, action, resource_type, resource_id, status, requested_by_admin_telegram_id, request_hash, expires_at, created_at, confirmed_by_admin_id?, completed_at?, result_code? }
```

All string IDs UUIDv7 except Telegram IDs numeric strings; timestamps RFC3339 UTC; amounts integer toman; all list endpoints `{items:[], next_cursor?}` with limit default 50 max 200.

### 2.1 Customer operations

| Method/Path | Request | Response | Validation/auth | Idempotency/audit/errors |
|---|---|---|---|---|
| `POST /internal/bot/v1/customers/upsert` | `CustomerRef` | `{customer:{id,telegram_id,status,h2mp_user_id?}}` | Telegram ID unique upsert; blocked customer returns forbidden on mutations | Idem key; audit `customer.registered/updated`; errors validation/forbidden |
| `GET /internal/bot/v1/customers/{telegram_id}` | path telegram_id | customer profile + linked user summary | ownership; no secrets | errors not_found |
| `GET /internal/bot/v1/products?kind=&cursor=&limit=` | query | `{items:[ProductView],next_cursor?}` | active non-deleted only | read-only |
| `POST /internal/bot/v1/orders` | `{telegram_id,product_id,purpose,target_subscription_id?,client_request_id}` | `OrderView` | server price; discount_irr=0; capacity; target ownership/kind compatibility; no client amount | idempotency `(tenant,customer,client_request_id)`; audit order.created; errors validation/conflict/precondition/forbidden |
| `GET /internal/bot/v1/orders?status=&cursor=&limit=`, `GET /orders/{id}` | — | list/OrderView | ownership; no existence oracle | read-only |
| `POST /internal/bot/v1/orders/{id}/cancel` | `{telegram_id,idempotency_key}` | `OrderView` | only pending_payment no approved payments; partial approved requires admin/refund | state guard/idem; audit; conflict |
| `POST /internal/bot/v1/orders/{id}/payments` | `{telegram_id,method:"card_to_card",amount_irr?,idempotency_key}` | `PaymentView` + card instructions | remaining amount; approve > remaining rejected; no gateway | idem; audit payment.created; overpayment review path |
| `POST /internal/bot/v1/payments/{id}/receipts` | `{telegram_id,admin_chat_id,admin_message_id,source_chat_id?,source_message_id?,receipt_caption_token?,telegram_file_id?,note?,replacement_of_receipt_id?}` | `ReceiptView` | configured private admin group only; new row, never overwrite; allowed while no final decision; no image bytes | idem; audit receipt.submitted; conflict if final decision exists |
| `GET /internal/bot/v1/payments/{id}/receipts?telegram_id=` | — | list ReceiptView | ownership | read-only |
| `POST /internal/bot/v1/wallet/topups` | `{telegram_id,amount_irr,method:"card_to_card",idempotency_key}` | payment/topup view + card instructions | amount bounds; no gateway | idem; audit |
| `GET /internal/bot/v1/wallet?telegram_id=`, `/wallet/ledger?telegram_id=&cursor=&limit=` | — | WalletView / LedgerEntryView list | own wallet only | read-only |
| `POST /internal/bot/v1/orders/{id}/pay-wallet` | `{telegram_id,idempotency_key}` | `OrderView` + PaymentView + WalletView | DB transaction; sufficient non-negative balance; no overpay; partial allowed no reward until settlement | idem; audit order.wallet_payment; errors insufficient_funds/conflict |
| `GET /internal/bot/v1/subscriptions?telegram_id=&cursor=&limit=`, `GET /subscriptions/{id}?telegram_id=`, `/subscriptions/{id}/delivery?telegram_id=`, `/subscriptions/{id}/qr?telegram_id=&output=png|svg&size=64..2048` | — | SubscriptionSummary / detail+usage / DeliveryPackage / QR bytes | ownership; delivery exact formats mihomo/xray/singbox-full + QR only; eligibility via H2MP renderer | read/delivery audit without token; no-store |
| `POST /internal/bot/v1/gifts/{product_id}/claim` | `{telegram_id,idempotency_key}` | SubscriptionSummary | active non-deleted gift, unique claim, capacity; DB transaction; no rewards | idem; audit gift.claimed; conflict second claim |
| `GET /internal/bot/v1/gifts?telegram_id=` | — | active gifts + claim state | read-only | |
| `GET /internal/bot/v1/referrals/link?telegram_id=` | — | `{url, token?}` | one link per customer, lazy create | idem; audit link.created if created |
| `POST /internal/bot/v1/attributions` | `{telegram_id,link_token}` | attribution result | first valid insert-only; no reassignment; race-safe unique | idem; audit attribution.created |
| `POST /internal/bot/v1/reseller/applications` | `{telegram_id,note?}` | application view | no active/pending reseller; unique pending | idem; audit/outbox |
| `GET /internal/bot/v1/reseller?telegram_id=` | — | application/reseller + separate reseller wallet summary + withdrawals (masked) | own only | read-only |
| `POST /internal/bot/v1/reseller/withdrawals` | `{telegram_id,amount_irr,first_name,last_name,card_number,idempotency_key}` | withdrawal request view (masked card) + **SensitiveOperationView** (pending web confirmation) | Active reseller; amount >0 and <= available at request time; card encrypted; **no financial effect or reservation by the bot**. The bot creates only a `sensitive_operation_requests` row (plus an audited non-final withdrawal request view); it does not reserve funds. On web-panel confirmation, one DB transaction locks the wallet, re-validates available balance, creates the withdrawal and `withdrawal_reserve` ledger entry, and records audit; insufficient/concurrent confirmation fails without effect. Bot cannot consume confirmation. | idem; audit request/confirmation separately; no final effect until web confirmation |
| `GET /internal/bot/v1/reseller/withdrawals?telegram_id=` | — | own withdrawal history masked | read-only | |
| `POST /internal/bot/v1/support/messages` | `{telegram_id,conversation_id?,message_type,text_body?,telegram_file_id?,telegram_message_id?}` | message view | text/metadata only; File ID metadata only; no binary storage; no availability guarantee; resend new record | idem; audit optional; retention 7d |
| `GET /internal/bot/v1/support/conversations?telegram_id=` | — | own conversation/messages within retention | read-only | |
| `GET /internal/bot/v1/notifications/due?limit=` | — | due notification rows + lease/token | peer bot only; lease rows in DB | no financial mutation |
| `POST /internal/bot/v1/notifications/{id}/result` | `{status:"sent|failed|dead_letter",telegram_message_id?,error_code?}` | notification status | validates lease/attempt; retry/backoff; never financial effect | idem by attempt |

### 2.2 Administrator operations (initiated via bot, server-side admin verified)

All admin endpoints require `admin_telegram_id` validated enabled; equal initial management permissions (no granular roles v1). Sensitive financial finalization endpoints are **not** callable to finalize from bot: they create `SensitiveOperationView`/pending request and require web/independent confirmation.

| Method/Path | Request | Response | Notes |
|---|---|---|---|
| `POST /internal/bot/v1/admins/products`, `PATCH /admins/products/{id}`, `DELETE /admins/products/{id}` | product fields + admin_telegram_id + idempotency | ProductView | soft-delete; immutable IDs; no order/claim mutation |
| `GET /internal/bot/v1/admins/products...`, `/admins/orders...`, `/admins/customers...` | query | admin views | bounded; no secrets |
| `POST /internal/bot/v1/admins/payments/{id}/decision-request` | `{admin_telegram_id,receipt_id,decision:"approved|rejected",reason?,idempotency_key}` | `SensitiveOperationView` | **Does not finalize**; creates pending confirmation request bound to action/resource/receipt/decision; web panel finalizes (owner option 3; receipt approval is financial) |
| `POST /internal/bot/v1/admins/receipts/{id}/unavailable` | `{admin_telegram_id,reason}` | ReceiptView | metadata status unavailable; no overwrite; customer replacement allowed while no final decision |
| `GET /internal/bot/v1/admins/overpayments?status=`, `POST /admins/overpayments/{id}/resolve-request` | resolution request | SensitiveOperationView | explicit web confirmation; no auto credit/reward |
| `POST /internal/bot/v1/admins/wallet-topups/{id}/decision-request` | `{admin_telegram_id,decision,reason?,idempotency_key}` | SensitiveOperationView | finalization web-confirmed (financial) |
| `POST /internal/bot/v1/admins/wallets/{id}/adjustment-request` | `{admin_telegram_id,amount_irr,reason,idempotency_key}` | SensitiveOperationView | web confirmation required for financial adjustment |
| `POST /internal/bot/v1/admins/refunds/{id}/decision-request` | `{admin_telegram_id,decision,reason?,idempotency_key}` | SensitiveOperationView | full-order refund only; partial rejected; finalization web-confirmed |
| `POST /internal/bot/v1/admins/withdrawals/{id}/decision-request` | `{admin_telegram_id,decision,reason?,idempotency_key}` | SensitiveOperationView | finalization web-confirmed |
| `GET /internal/bot/v1/admins/sensitive-operations/{id}` | — | SensitiveOperationView | bot polls status; no token/hash |
| `POST /internal/bot/v1/admins/reseller-applications/{id}/decision` | `{admin_telegram_id,decision:\"approved|rejected\",reason?,idempotency_key}` | application view | Direct audited admin action (non-financial; no ledger/commission effect); owner may later require confirmation for this action (OD-08). |
| `GET /internal/bot/v1/admins/support/conversations`, `POST .../messages`, `POST .../close` | text/metadata only | message/status | admin verified; support retention |
| `POST /internal/bot/v1/admins/broadcasts` | `{admin_telegram_id,text,filter?}` | broadcast job | enqueue outbox; bounded; audit |
| `GET/PATCH /internal/bot/v1/admins/settings`, `/admins/texts` | settings/texts | settings view | no token management here; web panel only |
| `POST /internal/bot/v1/admins/customers/{id}/block|unblock` | reason | customer | admin verified; audit |
| Admin subscription actions | `POST .../admins/customers/{id}/subscriptions/{sub}/extend-request\|add-volume-request\|set-active-request\|revoke-request\|delete-gift-request` | `SensitiveOperationView` for all listed mutations | Financial/irreversible subscription mutations are requests only and are finalized via web-panel confirmation (doc §3); server verifies ownership/state/version; no final effect until confirmation. Read-only diagnostics remain direct. |

**Rule:** Any operation that changes money/wallet/ledger/refund/withdrawal/overpayment or irreversibly deletes a subscription must be created as a `sensitive_operation_request` and finalized only by authenticated H2MP web-panel session (or independent channel) with step-up; bot internal API has no endpoint that consumes confirmation or directly performs those effects. This supersedes earlier Phase 0.1/0.2 bot finalization endpoints.

## 3. Independent final confirmation (option 3) — normative design

### 3.1 Data model
`sensitive_operation_requests` (exact DDL doc 06): `id`, `tenant_id`, `action` (closed: `payment_decision`, `wallet_topup_decision`, `wallet_adjustment`, `refund_decision`, `withdrawal_decision`, `overpayment_resolution`, `subscription_financial_mutation`, `subscription_delete`), `resource_type`, `resource_id`, `resource_version`, `parameters` JSON snapshot, `request_hash` (SHA-256 canonical), `requested_by_admin_telegram_id`, `status` (`pending_confirmation`,`confirmed`,`rejected`,`expired`,`executing`,`completed`,`failed`,`cancelled`), `confirmation_token_hash` (HMAC/SHA-256 of 32-byte random token; never plaintext), `token_expires_at`, `token_consumed_at`, `confirmed_by_administrator_id?`, `confirmation_channel` (`web_panel`|`independent`), `result_code?`, `result_ref?`, `idempotency_key`, timestamps, version; unique `(tenant_id,idempotency_key)`; index status/expires/resource.

### 3.2 Flow
1. Bot admin calls `.../decision-request` (or action request) over peer-auth socket. H2MP verifies admin enabled, RBAC/action allowed, resource/state/version, validates params/server prices/limits; **does not mutate financial state**. Creates `sensitive_operation_requests` `pending_confirmation`, generates 32-byte CSPRNG token, stores hash, expires at now + TTL (default 15 minutes, configurable 5..60; owner/operator config; expired sweep), returns `SensitiveOperationView` (no token). Audit `sensitive_operation.requested` with initiator admin Telegram ID/action/resource/hash/expiry.
2. H2MP web panel shows pending operations to authenticated H2MP administrators with required RBAC permission (e.g. `commerce:confirm` or existing settings/finance permission; all web admins authorized by role) and requires recent step-up (`POST /api/v1/auth/step-up`, existing `StepUp` middleware). Bot process cannot authenticate as web admin; no bot API can retrieve token/confirm.
3. Web confirmation endpoint (H2MP public API, session+CSRF+step-up): `POST /api/v1/commerce/sensitive-operations/{id}/confirm` with `{confirmation_token, If-Match/version}` (token delivered only through authenticated web confirmation UI/independent channel; token input over HTTPS; not logged). Server transaction:
   - lock operation row; verify tenant, status pending, not expired, token hash constant-time match, `request_hash`/resource version unchanged, confirmer has permission/step-up; verify resource still valid;
   - set token_consumed_at/status executing/confirmed; execute domain financial operation in same DB transaction (full-order refund/withdrawal reserve/ledger/etc + DB state + outbox/audit) — **or** for withdrawal request create withdrawal+reserve only at confirmation; no partial;
   - mark completed/failed; commit; audit `sensitive_operation.confirmed` with initiator/confirmer IDs, action, resource, request ID, result; no token.
   - Concurrent confirms: row lock/conditional update ensures one consumes; others get `confirmation_expired`/`conflict`/current state; replay same token after consume rejected; retry same operation idempotency key returns final result not duplicate effect.
   - Reject endpoint (`POST .../reject`) marks rejected/audit; no financial effect. Cancel/expire mark cancelled/expired; token invalid; bot notified via notification outbox.
4. Independent confirmation channel (optional/alternative): must implement equivalent authentication independent of bot process (e.g. H2MP web session/step-up; future email/TOTP channel with server-issued single-use token bound same fields); never trust bot-provided confirmation assertion. Exact additional channel provider is owner decision; web panel is minimum normative implementation.

### 3.3 Token/binding/replay properties
- Token: ≥256-bit CSPRNG, base64url; only hash stored; constant-time compare; one-time consumption; TTL; invalidated on operation reject/cancel/expire/new request/supersede.
- Binding: operation ID + tenant + action + resource type/ID/version + canonical parameters/request_hash + requested admin Telegram ID + token expiry; any mismatch → 409/403, no effect, audit denied.
- Replay: consumed/expired token rejected; concurrent consumes one winner; idempotent retry of completed operation returns stored result only via authenticated admin/bot status, no repeat effect.
- Unauthorized: wrong/disabled web admin, missing permission/step-up, wrong tenant/resource, CSRF/origin failure → denied/audited; bot socket cannot call web confirmation endpoints (peer not browser/session; public API session-only/step-up).

## 4. Required tests

- API schema/contract tests for every DTO/endpoint/error/limit/timeout/idempotency/replay; strict JSON/bounds.
- Peer auth wrong UID/GID/socket perms; bot cannot connect helper/authd/agent/DB; no TCP listener.
- Admin/customer authorization, disabled admin immediate denial, cross-customer/tenant isolation, client-side UI bypass impossible.
- Independent confirmation: no finalization via bot; token binding/expiry/one-time/replay/wrong admin/wrong payload/resource change/concurrent confirm; audit without token; refund/withdrawal/overpayment/payment decision/ledger effects exact.
- Idempotency concurrent/replay/different payload; no plaintext secrets in stored responses/logs/audit.
- Request limits/timeouts/cancellation/backpressure; rate limits/spam.
- Audit actor mapping/chain verification; no sensitive metadata; secret canary scans.
- Bot-process trust residual risk acceptance/controls documented/tested.
