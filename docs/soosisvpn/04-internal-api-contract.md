# 04 — Internal API Contract (Proposed, Phase 0.1)

**Status:** Proposed contract. None of these endpoints currently exists in H2MP. Existing public/admin APIs are cited for reuse only; they are not the bot contract.

## 1. Transport, authentication and common conventions

| Item | Proposal |
|---|---|
| Listener | Unix domain socket `/run/h2mp-bot/control.sock`; dedicated runtime dir `/run/h2mp-bot` (`0750 h2mp:h2mp-bot`), socket `0660` |
| Peer auth | Linux `SO_PEERCRED`; allow only UID/GID of `h2mp-bot`; reject all others before parsing business request |
| Network | No TCP/UDP listener; no public port |
| Protocol | HTTP/1.1 over Unix socket, JSON request/response, strict content type `application/json`, bounded body size (proposed 1 MiB default; per-operation smaller where applicable), UTF-8, strict JSON (duplicate/unknown field rejection) |
| Base path | `/internal/bot/v1/...` |
| Request headers | `X-Request-Id` optional correlation (bounded, safe charset); `Idempotency-Key` required for all mutations (bounded 1-200 printable ASCII); optional `If-Match` for versioned resources where applicable |
| Errors | RFC 9457-style Problem JSON: `{type,title,status,code,detail?,request_id?,errors?}`; reuse existing codes (`validation_failed`, `forbidden`, `not_found`, `conflict`, `precondition_failed`, `idempotency_conflict`, `rate_limited`, `unavailable`, `internal_error`) and add commerce codes where needed (e.g. `insufficient_funds`, `order_already_settled`, `receipt_unavailable`, `gateway_disabled`) |
| Idempotency | Mutation semantics: same key + same canonical request hash → original response (or current idempotent result); same key + different payload → `idempotency_conflict`; durable business constraints enforce financial uniqueness independently of 24h `idempotency_keys` |
| Audit | Every sensitive admin/customer mutation writes H2MP `audit_events` in the same DB transaction (or for bot-only Telegram updates, metadata record); metadata sanitized; never tokens/card numbers/receipt content/QR config |
| Concurrency | Mutations lock rows per doc 02; responses include current resource `version` where applicable; version mismatch returns `precondition_failed` |
| Secrets | Responses never include bot token, H2MP API keys, client credentials except subscription delivery output explicitly required, card numbers, receipt images; log redaction mandatory |

### 1.1 Trust model for identity fields

The socket authenticates the **bot process**. Because the bot relays Telegram identities, every request must include the Telegram actor ID resolved from the Telegram update; H2MP validates that ID against its own database:

- customer operation: `telegram_id` must map to an existing `telegram_customers` row and status `active` (blocked customers get `forbidden` with safe buyer message key); no client-chosen H2MP user/subscription ID is trusted beyond ownership checks;
- admin operation: `admin_telegram_id` must map to `telegram_admins.enabled=true`; checked server-side for every call; bot UI checks are UX only;
- H2MP never trusts `is_admin`, price, discount, reward, balance, subscription status, or receipt approval from the bot;
- a compromised bot process is a trust-boundary risk (see `06-security-and-threat-model.md`); server-side checks prevent spoofed non-admin callbacks/UI bypass but cannot cryptographically prove a human's Telegram click once the bot process is compromised. Mitigations: process isolation, least-privilege socket API, no helper/authd/DB access, audit and anomaly/rate controls.

### 1.2 Shared response envelope

List endpoints return `{items: [...], next_cursor?: string}` (bounded page size default 50, max 200) or operation-specific object. Timestamps are RFC3339 UTC; amounts integer toman; IDs UUIDv7 unless otherwise noted.

---

## 2. Runtime and authorization operations

| Operation | Method/Path | Purpose / request / response | Permission / validation / idempotency / audit / errors |
|---|---|---|---|
| Health/capabilities | `GET /internal/bot/v1/health` | No body. Response: `{ok, server_version, schema_version, bot_protocol_min, commerce_enabled, capabilities[]}` | Peer auth only. Not audited (or rate-limited debug audit). Errors: `unavailable`. |
| Runtime config | `GET /internal/bot/v1/runtime-config` | No sensitive query. Response: `{tenant_id, bot_token, bot_username?, public_subscription_base_url, max_body?}`; token decrypted in H2MP memory and returned only over peer-authenticated socket; `Cache-Control: no-store` | Peer auth only; call audited `bot.token.runtime_read` with actor service/bot (no token value). Token must never be logged/cached by bot beyond memory. Errors: `unavailable`, `bot_token_not_configured`. |
| Admin verify | `POST /internal/bot/v1/admins/verify` | Body `{telegram_id}`. Response `{is_admin: bool, enabled: bool}` (or `forbidden` for operations); used by bot before showing admin UI | Server queries `telegram_admins`; no mutation. Any admin command still independently rechecks; do not rely solely on this call. Errors: `validation_failed`. |
| Admin list (bot optional) | `GET /internal/bot/v1/admins` | Response minimal `{items:[{telegram_id,enabled,note?}]}`; management itself is via H2MP web panel, not bot | Requires verified enabled admin; read-only; audited? optional read; no mutation. |

---

## 3. Customer identity operations

| Operation | Method/Path | Request | Response / validation / idempotency / audit / errors |
|---|---|---|---|
| Register/upsert customer | `POST /internal/bot/v1/customers/upsert` | `{telegram_id, username?, first_name?, last_name?}` | Upserts `telegram_customers` by `(tenant_id,telegram_id)`, creates H2MP user/link only when needed? **Design:** creates/returns customer profile; does not create paid subscription. Response `{customer:{id,telegram_id,status,h2mp_user_id?}}`. Server ignores client status/role. Idempotent key required (or update is naturally idempotent; still use key). Audit `customer.registered`/`profile_updated`. Errors `validation_failed`, `forbidden` (blocked). |
| Get customer profile | `GET /internal/bot/v1/customers/{telegram_id}` or query | Response customer + linked H2MP user summary + subscription count (no secrets) | Customer ownership; blocked maybe limited. Errors `not_found`. |
| Customer self block/unblock | Not customer-authorized; **admin only** `POST /internal/bot/v1/admins/customers/{customer_id}/block|unblock` | Body `{admin_telegram_id, reason}` | Admin verified; status transition; idempotent/audit; cannot block admin? Business may allow; no H2MP user deletion automatically. |
| Admin search customer | `GET /internal/bot/v1/admins/customers?telegram_id=&query=&limit=&cursor=` | Response profile/list with H2MP user id/subscriptions summary | Admin verified; bounded search; no secrets. |
| Get customer detail | `GET /internal/bot/v1/admins/customers/{id}` | Response profile, H2MP user connection, subscriptions summary, orders/wallet summary, block status | Admin verified; read audit optional. |

Customer identity mapping rule: one `telegram_customers` row per Telegram ID; one H2MP `ClientUser` per customer account; multiple H2MP subscriptions belong to that user (doc 03). Never create duplicate H2MP user for same Telegram ID.

---

## 4. Customer actions — products, orders, payments, receipts

| Operation | Method/Path | Request | Response / validation / idempotency / audit / errors |
|---|---|---|---|
| List products | `GET /internal/bot/v1/products?kind=paid|gift|volume_addon|time_addon&cursor=&limit=` | Only active, non-deleted products; server returns current server price/specs/capacity state; customer request cannot pass price | Customer/peer public catalog; read-only. |
| Get product | `GET /internal/bot/v1/products/{id}` | Response full product view/spec/snapshot policy | `not_found` if inactive/deleted. |
| Quote/create order | `POST /internal/bot/v1/orders` | Body `{telegram_id, product_id, purpose, target_subscription_id?, client_request_id}` | Server loads product, validates active/capacity, computes `subtotal_irr`; **no discount/coupon feature in v1** (discount fields retained for future compatibility, `discount_irr=0`, `amount_irr=subtotal_irr`); stores product snapshot; creates order `pending_payment`. Never accept amount/price from client. `client_request_id` unique per customer → idempotent replay. Response order DTO. Audit `order.created`. Errors `validation_failed`, `conflict` (capacity), `precondition_failed`, `idempotency_conflict`. |
| Get/list own orders | `GET /internal/bot/v1/orders/{id}`, `GET /internal/bot/v1/orders?...` | Customer ownership check by telegram_id; response order status, server amount, payments/settlement summary, fulfillment/subscription reference (no secrets) | Read-only; pagination; errors `not_found` (hide others). |
| Cancel own pending order | `POST /internal/bot/v1/orders/{id}/cancel` | `{telegram_id, idempotency_key}` | Allowed only `pending_payment` with no approved payments. If approved partial payments exist, cancellation requires admin/refund flow; server enforces. State guard; idempotent; audit; `conflict`/`precondition_failed`. |
| Create card-to-card payment | `POST /internal/bot/v1/orders/{id}/payments` | `{telegram_id, method:"card_to_card", amount_irr?, idempotency_key}`; server computes remaining amount; client may request partial amount bounded ≤ remaining; server validates; **approval exceeding remaining amount is rejected** | Creates payment linked to order, status `awaiting_review` when receipt submitted or `pending` until receipt; returns destination card/instructions from H2MP settings + payment ID. No receipt image in request. Idempotent key; audit `payment.created`. Overpayment (exceptional edge) creates `overpayment_cases` requiring explicit admin review; never auto-credit/reward. |
| Submit receipt metadata (new/replacement) | `POST /internal/bot/v1/payments/{id}/receipts` | `{telegram_id, admin_chat_id, admin_message_id, source_chat_id?, source_message_id?, receipt_caption_token?, telegram_file_id?, note?, replacement_of_receipt_id?}` | Validate payment belongs to customer/order, amount/method; **destination is the one configured private admin group**; record a **new** `payment_receipts` row; never overwrite/delete previous records. Allowed while payment has no final `payment_decisions` row; replacement allowed if original unavailable. No image bytes/files accepted. Idempotent key; audit `receipt.submitted` (no image); errors `validation_failed`, `conflict` (final decision exists), `forbidden`. |
| Receipt state/list own | `GET /internal/bot/v1/payments/{id}/receipts?telegram_id=` | Own receipt records metadata/status; previous submissions preserved | Customer ownership; no image bytes. |
| Create wallet top-up request | `POST /internal/bot/v1/wallet/topups` | `{telegram_id, amount_irr, method:"card_to_card", idempotency_key}` | Validate amount positive/bounded; creates wallet_topup + payment awaiting review; returns card instructions/payment ID. No loyalty on approval. Audit. |
| Get wallet overview | `GET /internal/bot/v1/wallet` | Response balance_irr, ledger summary/recent bounded entries, pending topups/withdrawals? (customer only own) | Customer ownership; no other customer data; errors `not_found`. |
| List wallet ledger | `GET /internal/bot/v1/wallet/ledger?cursor=&limit=` | Response ledger entries (type, signed amount, balance_after, reference summary, created_at) | Own wallet only; bounded; no internal metadata secrets. |
| Pay order with wallet | `POST /internal/bot/v1/orders/{id}/pay-wallet` | `{telegram_id, idempotency_key}` | H2MP DB transaction: lock wallet/order; validate sufficient balance (negative/debt not allowed for new payment), order pending/partial, amount remaining; debit; if remaining becomes 0 create settlement + H2MP DB fulfillment state + rewards/commission + outbox/external-effect intents; otherwise partial paid (no reward yet). External Authd/Agent/Core effects queued/reconciled outside DB transaction. Must not permit duplicate payment/overpay. Response order + payment summary + updated wallet balance. Audit `order.wallet_payment`. Errors `insufficient_funds`, `conflict`, `idempotency_conflict`, `not_found`. |
| List/add split card payments | Same as create payment for order; `GET /orders/{id}/payments` | Multiple payments per order; each idempotency key; sum approved validated against order amount; no settlement/reward until total paid | Server enforces no overpayment; repeated approval/callback idempotent; settlement once. |

---

## 5. Customer subscription delivery and actions

| Operation | Method/Path | Request | Response / validation / idempotency / audit / errors |
|---|---|---|---|
| List own subscriptions | `GET /internal/bot/v1/subscriptions?telegram_id=&cursor=&limit=` | Response non-secret subscription summaries for all H2MP subscriptions owned by customer's H2MP User: `{id,label?,status,effective_status,expires_at,quota_summary,max_concurrent_connections,created_at}` | Ownership via `commerce_subscription_links`/H2MP user; includes gift/paid; no tokens/secrets. |
| Get subscription detail/usage | `GET /internal/bot/v1/subscriptions/{id}?telegram_id=` | Response summary + H2MP usage/quota state (upload/download/used/total/remaining/expires_at; per subscription) | Ownership; server calculates from authoritative H2MP usage/quota; no secrets. Error `not_found` if not owned/deleted. |
| Get delivery package | `GET /internal/bot/v1/subscriptions/{id}/delivery?telegram_id=` | Query/body selects exact allowed formats? Provide links for `mihomo`,`xray`,`singbox-full`, QR; response `{subscription_id, urls:{mihomo,xray,singbox-full}, qr?}`. For QR, endpoint returns QR PNG/SVG bytes/base64 or bot requests `/internal/bot/v1/subscriptions/{id}/qr?format=png|svg&size=...`. | Server invokes existing H2MP renderer/QR and eligibility checks; only allowed three formats + QR; no other formats. Returns relative/absolute URLs per H2MP public base or rendered bytes (avoid logging tokens/content). Customer ownership. Errors `not_found`/`conflict` if ineligible; audit `subscription.delivery_accessed` maybe without token. |
| Generate QR | `GET /internal/bot/v1/subscriptions/{id}/qr?telegram_id=&output=png|svg&size=` | Same eligibility/ownership; returns image bytes/content-type/no-store | Reuse `clientconfig.QRPNG/QRSVG`; no external QR service; bounded size. |
| Request renewal / add-on order | Handled via `POST /internal/bot/v1/orders` with purpose and `target_subscription_id` | Server validates subscription ownership and product kind compatibility: volume_addon only for volume-limited, time_addon only for unlimited (policy per blueprint/owner G); renewal product; no mutation until paid settlement | Atomic fulfillment in settlement transaction; link preserved; other subscriptions of same User untouched. Idempotent via order key. |
| Customer gift claim | `POST /internal/bot/v1/gifts/{product_id}/claim` | `{telegram_id, idempotency_key}` | Validate product active kind=gift, not deleted, no existing claim unique `(customer,product)`, capacity; create/reuse H2MP user and gift subscription/quota atomically; insert claim; no financial rewards; outbox notification. Response subscription summary + delivery availability. Repeated claim rejected `conflict` even if old subscription deleted because claim row remains. Audit `gift.claimed`. |
| Customer list gift products | `GET /internal/bot/v1/gifts` | Active gift products + whether current telegram_id already claimed each (claims remain after deletion/recreation semantics) | Server computes claim state; no price. |

---

## 6. Customer actions — referrals, reseller, support, notifications

| Operation | Method/Path | Request | Response / validation / idempotency / audit / errors |
|---|---|---|---|
| Get/generate own referral link | `GET /internal/bot/v1/referrals/link?telegram_id=` | Returns one opaque Telegram deep-link URL/token for customer; link created lazily/idempotently | Customer; token non-secret but unguessable; only link mechanism (no manual code). |
| Resolve attribution on start | `POST /internal/bot/v1/attributions` | `{telegram_id, link_token}` | Server validates token → owner customer/reseller; if customer has no existing `customer_attributions`, insert first attribution permanently; if already attributed, return existing unchanged (no reassignment). Race-safe unique insert; audit `attribution.created`; no duplicate on retry. |
| Apply for reseller | `POST /internal/bot/v1/reseller/applications` | `{telegram_id, note?}` | Only customer without active/pending reseller; creates pending application; idempotent/unique pending; audit; outbox/admin notification. |
| Get own reseller status/summary | `GET /internal/bot/v1/reseller?telegram_id=` | Response application/reseller status, separate reseller wallet balance, commission summary, withdrawal history (own only) | Customer/reseller ownership; never expose card data/history of others. |
| Create reseller withdrawal | `POST /internal/bot/v1/reseller/withdrawals` | `{telegram_id, amount_irr, first_name, last_name, card_number, idempotency_key}` | Verify active reseller; amount >0 and <= wallet available (no minimum per blueprint); validate fields; encrypt card number at rest (never log); transaction inserts withdrawal pending + reserve ledger debit; returns withdrawal status/ID (masked card). Repeated same idempotency key returns existing; duplicate reserve prevented. Audit `withdrawal.requested` (masked card). |
| List own withdrawals | `GET /internal/bot/v1/reseller/withdrawals` | Own records; masked card, status, amounts | Read-only. |
| Support start/send | `POST /internal/bot/v1/support/messages` | `{telegram_id, conversation_id?, message_type:"text|photo|file", text_body?, telegram_file_id?, telegram_message_id?}` | Customer; creates/open conversation if none; stores support text and relevant message metadata; **attachments use Telegram File IDs only; no binary/permanent file storage in H2MP v1**; bounded text; never guarantees Telegram attachment availability; customer can resend unavailable attachment as a new message record; idempotency via Telegram message/update. |
| List own conversation | `GET /internal/bot/v1/support/conversations?telegram_id=` and messages | Customer ownership; bounded | Read-only. |
| Get due outbox notifications | `GET /internal/bot/v1/notifications/due?limit=` | Peer bot; response pending/failed due rows (customer telegram_id, kind, payload, dedupe_key, attempts) | Server marks lease? To prevent multiple bot instances sending duplicates, claim/lease outbox rows in H2MP transaction; response includes delivery token/version. Only bot peer; no customer data beyond needed; no financial mutation. |
| Mark notification result | `POST /internal/bot/v1/notifications/{id}/result` | `{telegram_message_id?, status:"sent|failed|dead_letter", error_code?}` | Peer bot; state/receipt validation; on failure schedule retry/backoff; **never creates financial effect**. Idempotent by notification/attempt; audit optional debug. |

---

## 7. Administrator actions (all require verified enabled Telegram admin)

Every operation requires `admin_telegram_id` validated against `telegram_admins.enabled=true` in H2MP DB on the server; bot must also hide UI, but server enforcement is authoritative. All registered Telegram admins initially have equal management permissions (no granular role system in v1). Sensitive financial operations (including refunds and representative withdrawals) require an **explicit second confirmation** before finalization: H2MP issues a one-time `admin_confirmation_challenges` token bound to admin/action/resource/request hash with short TTL; finalization request must present the token, which is consumed atomically server-side. Bot UI confirmation alone is insufficient. Sensitive actions audit actor with service identity + `telegram_admin_id` and result; do not include secrets/receipt images/card full numbers.

| Operation | Method/Path | Request | Response / validation / idempotency / audit / errors |
|---|---|---|---|
| Products CRUD | `POST /internal/bot/v1/admins/products`, `PATCH .../{id}`, `DELETE .../{id}` | Product fields per schema (name, description, kind, profile, duration/volume/connections, price, active, capacity, settings, display order); `If-Match`/version | Admin verified; validation price >=0, gift price=0, kind-specific rules; create returns permanent ID; delete soft-deletes; edit never mutates existing orders/claims; idempotent mutations/audit `product.*`. |
| List/get products/admin | `GET /internal/bot/v1/admins/products...` | Includes inactive/deleted flag; bounded | Admin. |
| List/get orders | `GET /internal/bot/v1/admins/orders?...`, `GET .../orders/{id}` | Filters by status/customer/date; response full order/payments/settlement/fulfillment summary | Admin; bounded pagination; no secrets. |
| List pending receipts | `GET /internal/bot/v1/admins/receipts?status=pending|available|unavailable|superseded&cursor=&limit=` | Response receipt metadata + payment/order/customer/TG IDs/message IDs/caption token/amount; previous replacement records included | Admin; only metadata; image remains in configured private admin group in Telegram. |
| Get receipt detail | `GET /internal/bot/v1/admins/receipts/{id}` | Same metadata + payment/order summary; no binary | Admin. |
| Issue confirmation challenge | `POST /internal/bot/v1/admins/confirmations` | `{admin_telegram_id, action, resource_type, resource_id, request_hash?}` | Admin verified; server issues one-time challenge ID/token bound to admin/action/resource/request hash, short TTL; sensitive financial finalizations require it; audit `admin.confirmation.issued`; no financial effect. |
| Finalize receipt decision (approve/reject) | `POST /internal/bot/v1/admins/payments/{id}/decision` | Body `{admin_telegram_id, receipt_id, decision:"approved|rejected", reason?, confirmation_id, idempotency_key}` | Admin verified; require confirmation challenge for financial finalization; lock payment/order/receipts; **only one final decision per payment** via `payment_decisions UNIQUE(payment_id)`; reject if decision exists; approval rejects amount > remaining (overpayment case, no auto credit/reward), updates payment, and if fully paid creates settlement/fulfillment/ledger/outbox in same DB transaction; rejection no fulfillment; all previous receipt records retained; duplicate/simultaneous decisions return idempotent/conflict, never double effects; audit `payment.approved/rejected`. Errors `conflict`, `precondition_failed`, `idempotency_conflict`, `overpayment_review_required`. |
| Mark receipt unavailable | `POST /internal/bot/v1/admins/receipts/{id}/unavailable` | Body `{admin_telegram_id, reason}` | Admin; records Telegram message/image unavailable without deleting prior record; does not approve/reject; customer may submit replacement receipt (new row); audit. |
| Overpayment cases list/resolve | `GET /internal/bot/v1/admins/overpayments?status=pending_review`; `POST /internal/bot/v1/admins/overpayments/{id}/resolve` | `{admin_telegram_id, resolution, reason, confirmation_id, idempotency_key}` | Admin; explicit review/resolution only; **never auto-credit wallet or generate rewards/commissions**; no second settlement; audit; idempotent. |
| Approve/reject wallet top-up | `POST /internal/bot/v1/admins/wallet-topups/{id}/approve|reject` | Admin + reason/idempotency + confirmation for final financial decision | Transaction locks topup/payment/wallet; approval credits `topup` (settling debt first per rules), no loyalty/commission; reject no credit; idempotent; audit. |
| Manual wallet adjustment | `POST /internal/bot/v1/admins/wallets/{id}/adjustments` | `{admin_telegram_id, amount_irr, reason, idempotency_key}` | Admin; signed amount nonzero; insert `manual_adjustment` ledger entry + balance; debt settlement rule for positive credits; audit with reason; never overwrite entries; no automatic overpayment credit. |
| View customer wallet | `GET /internal/bot/v1/admins/customers/{id}/wallet` | Admin; balance/ledger/withdrawals/pending; no secrets beyond authorized admin view (mask card). |
| Refund list/get | `GET /internal/bot/v1/admins/refunds...` | Admin; metadata/status. |
| Approve/reject refund (full-order only) | `POST /internal/bot/v1/admins/refunds/{id}/approve|reject` | Body includes `admin_telegram_id, confirmation_id, reason?, idempotency_key`; **partial refund requests rejected in v1** | Admin verified; confirmation required; transaction lock/order/payment/refund, reverse all associated ledger/effects, write H2MP DB subscription deactivation state + `external_effect_outbox`/outbox; external Authd/Agent/Core enforcement async/reconciled (not DB-atomic); idempotent; audit; duplicate refund rejected. Errors `conflict`, `precondition_failed`, `confirmation_required`. |
| Reseller applications list/review | `GET /internal/bot/v1/admins/reseller-applications`; `POST .../{id}/approve|reject` | Admin; state guard; approval creates reseller + reseller wallet (unique) transactionally; audit/outbox. |
| Reseller withdrawals list/review | `GET /internal/bot/v1/admins/withdrawals`; `POST .../{id}/reject|mark-paid` | Requires `confirmation_id` for finalization (approve/pay/reject as defined); returns decryptable card number only to authorized admin (no logs), masked otherwise; state transitions/reserve release/audit/outbox; no double debit/credit; external payment remains manual. |
| Admin subscription view/actions | `GET /internal/bot/v1/admins/customers/{id}/subscriptions`, `POST .../subscriptions/{id}/extend|add-volume|set-active|revoke|delete-gift` | Admin verified; uses H2MP transaction-aware services for DB state; per-subscription only; real delete preserves user/claim/usage history; external Authd/Agent/Core effects queued via recoverable outbox/reconciled, not claimed DB-atomic; audit with reason; idempotency required. |
| Admin block/unblock customer | `POST .../admins/customers/{id}/block|unblock` | Admin; audit; does not silently delete H2MP user/sub. |
| List pending support conversations | `GET /internal/bot/v1/admins/support/conversations?status=open` | Admin; metadata/last message; bounded. |
| Reply support | `POST /internal/bot/v1/admins/support/conversations/{id}/messages` | `{admin_telegram_id, text_body, message_type?}` | Admin; appends message `admin_to_customer`; outbox/support delivery; audit; idempotency key; no client-side authorization. |
| Close support | `POST .../conversations/{id}/close` | Admin; state guard; audit. |
| Broadcast/manual disruption message | `POST /internal/bot/v1/admins/broadcasts` | `{admin_telegram_id, text, customer_filter?}` | Admin; bounded; enqueues outbox rows with unique broadcast ID/customer/dedupe; never synchronous mass send in DB tx; audit; idempotency key. |
| Settings/card/bot texts | `GET/PATCH /internal/bot/v1/admins/settings`, `/admins/texts` | Admin; update card destination/instructions/timings/text templates (Persian RTL), versioned; audit; no token changes here (web panel token endpoint separate). |
| Web-panel Telegram admin management | Existing H2MP `/api/v1` new endpoints (proposed; not bot socket) | Web admin with H2MP RBAC adds/removes/enables numeric Telegram IDs; all registered admins initially equal management permissions; audit. Bot reads via `telegram_admins`; no separate bot-local list. |
| Web-panel bot token/activation management | Proposed H2MP web API (not bot socket) | H2MP web admin with appropriate permission/step-up validates token via Telegram `getMe`, replaces encrypted token, activates bot; installation may complete without activating bot; unvalidated token never marked valid; provisioning retryable; audit token update without token value. |

---

## 8. Error handling and authorization test requirements

- Wrong peer UID/GID -> 403 before handler; no info leak.
- Forged `telegram_id`/`admin_telegram_id` not in DB -> 403/404 safe error; admin disabled immediately rejected without caching.
- Customer A referencing customer B's order/subscription/receipt -> `not_found`/`forbidden` with no existence oracle; tests for cross-customer isolation.
- Request body contains price/amount/reward/admin flag ignored or rejected; server recomputes; tests.
- Duplicate approval/payment callback/idempotency key repeated/concurrent -> one business effect; tests across SQLite/PostgreSQL and handler instances.
- Every mutation response/audit metadata scanned for secrets/tokens/card numbers/receipt content.
