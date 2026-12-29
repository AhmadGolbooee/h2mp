# 02 — Database and Financial Design (Phase 0.1)

**Status:** Proposed schema/financial design. No migration or code was created in Phase 0.1.  
**Authority:** Owner decisions in `README.md`; existing H2MP schema and services were inspected from `implementation/internal/store/` and `implementation/internal/store/migrations/`.

## 1. Design principles

1. Commerce data lives in the **same H2MP database** (SQLite for Mode A/standalone, PostgreSQL for Mode B/centralized), using the same `store.Store` / embedded migration conventions (`implementation/docs/persistence.md`).
2. Existing H2MP entities remain authoritative: `users`, `user_credentials`, `subscriptions`, `traffic_quotas`, usage events/buckets, connection reservations, audit events. Commerce tables reference them; they do not duplicate mutable subscription/usage state.
3. All tenant-owned tables carry `tenant_id`; initial deployment uses only the default H2MP tenant, but unique keys are tenant-scoped for future multi-tenancy.
4. Money is integer **toman** (`INTEGER` SQLite / `BIGINT` PostgreSQL), never floating point. Percentages are centralized and rounded **down (floor)** to whole toman on the actual paid amount after discounts. **Owner decision: no discount/coupon functionality exists in v1; discount order fields are retained for future compatibility and `discount_irr` remains zero; the calculation base remains actual paid amount after discounts.**
5. Financial business effects are idempotent through durable unique constraints and transaction boundaries, not only through the existing 24h `idempotency_keys` middleware (`internal/app/idempotency.go:10-15`, `internal/api/handler.go:401-407`).
6. Ledger entries are append-only and never rewritten or deleted. Corrections/refunds/debt are new entries referencing prior entries. Wallet balance must always reconcile to the append-only ledger.
7. Telegram delivery is outside financial transactions. H2MP commits business state + outbox in one DB transaction; bot delivers afterwards. **Atomicity boundary:** DB transactions are atomic only for H2MP database state; external Agent, Authd, Hysteria Core and Telegram operations cannot be atomic with DB commits and are coordinated via transactional outbox/recoverable operation state, reconciliation and compensating actions.

## 2. Entity relationship overview

```text
telegram_customers 1─────N orders 1─────N payments 1─────0..N payment_receipts
        │  │                 │               │
        │  │                 │               └──────1 wallet_topups (payment purpose)
        │  │                 ├──────1 order_settlements (unique)
        │  │                 ├──────1 order_fulfillments (unique)
        │  │                 └──────N refunds
        │  ├─────1 wallets (owner_type=customer)
        │  ├─────N gift_claims N─────1 commerce_products
        │  ├─────N commerce_subscription_links N──1 H2MP users / subscriptions
        │  ├─────N support_conversations 1────N support_messages
        │  └─────1 customer_attributions (insert-only; referral or reseller)
        │
        ├─────1 reseller_applications 0..1 resellers
        │                                  ├──1 wallets (owner_type=reseller)
        │                                  └──N reseller_withdrawals
        │
commerce_products 1─────N orders/gift_claims (product ID permanent; claims survive soft-delete)
wallets 1─────N wallet_ledger_entries 1─────0..N reversal links
commerce_notifications (outbox) 1─────delivery attempts/status (bot worker)
telegram_admins, commerce_settings, bot_text_templates, processed_telegram_updates
```

H2MP-existing tables linked from commerce:

- `users(id)` — one H2MP User can own multiple subscriptions (see `03-multiple-subscriptions-design.md`).
- `subscriptions(id,user_id,...)` — H2MP authoritative subscription; commerce links reference it with `ON DELETE SET NULL` semantics for hard-deletion history.
- `access_profiles(id)` — product/plan rendering profile.
- `user_credentials(id,subscription_id?)` — per-subscription authentication identity extension (see doc 03).
- `traffic_quotas`, `traffic_usage_events`, `traffic_usage_buckets`, `quota_reservations`, `online_sessions`, `usage_resets`, `offline_overruns`, `offline_conflicts` — subscription-scoped extensions (doc 03).
- `audit_events` — append-only hash chain; used for commerce/admin audit (not a substitute for permanent ledger because audit retention is configurable).

## 3. Complete proposed commerce schema

Schema below is **proposed** and would be applied as new migration(s) in both SQLite and PostgreSQL (`internal/store/migrations/{sqlite,postgres}/NNNN_name.sql`), with matching versions/names and checksums. Fields/types follow existing conventions: IDs UUIDv7 `TEXT`/`TEXT`, timestamps UTC (`TEXT` SQLite / `TIMESTAMPTZ` Postgres), JSON (`TEXT` / `JSONB`), booleans (`INTEGER 0/1` / `BOOLEAN`), ciphertext (`BLOB` / `BYTEA`).

### 3.1 Customer and administrator identity

| Table | Columns and constraints |
|---|---|
| `telegram_customers` | `id` PK; `tenant_id` FK `tenants(id)`; `telegram_user_id` numeric-text NOT NULL; `telegram_username`, `first_name`, `last_name` text; `status` CHECK (`active`,`blocked`); `blocked_at`, `created_at`, `updated_at`; `UNIQUE(tenant_id, telegram_user_id)`; index `(tenant_id,status)` |
| `telegram_admins` | `id` PK; `tenant_id` FK; `telegram_user_id` numeric-text NOT NULL; `enabled` not null default true; `note` text; `created_by_admin_id` nullable; `created_at`,`updated_at`; `UNIQUE(tenant_id, telegram_user_id)`; index `(tenant_id,enabled)` |
| `processed_telegram_updates` | `tenant_id` FK; `update_id` integer/text NOT NULL; `status` (`processed`,`failed`); `response_code` nullable; `created_at`; `PRIMARY KEY(tenant_id, update_id)`; index created_at for retention (recommended 30 days) |

Notes:
- `telegram_customers.telegram_user_id` is the only customer identity; never create duplicate rows for a Telegram ID.
- `telegram_admins` is independent from `administrators`; web-panel admin accounts are not implicitly bot admins.
- Do not store Telegram bot token in these tables; token belongs in H2MP encrypted secret store (see architecture/security docs).

### 3.2 Products and gifts

| Table | Columns and constraints |
|---|---|
| `commerce_products` | `id` PK (immutable product identity); `tenant_id` FK; `name` text; `description` text; `kind` CHECK (`paid`,`gift`,`volume_addon`,`time_addon`); `access_profile_id` FK `access_profiles(id)` nullable (required for paid/gift; optional/inherited for add-ons); `duration_days` nullable integer >0; `volume_limit_bytes` nullable bigint >=0 (NULL = unlimited); `max_concurrent_connections` integer >=0 default 0; `price_irr` bigint >=0 (gift must be 0); `active` boolean default true; `deleted_at` nullable; `total_capacity` nullable integer >0; `sold_count` integer default 0 >=0; `display_order` integer default 0; `settings` JSON; `created_at`,`updated_at`,`version`; partial unique `(tenant_id,name) WHERE deleted_at IS NULL`; index `(tenant_id,active,kind,display_order)`; constraint capacity `total_capacity IS NULL OR sold_count <= total_capacity` (service + conditional update) |
| `gift_claims` | `id` PK; `tenant_id`; `customer_id` FK; `product_id` FK `commerce_products(id)` (RESTRICT; soft-delete product never row-deleted); `h2mp_user_id` FK `users(id)` (do not delete user); `h2mp_subscription_id` nullable text (logical reference to H2MP subscription; set NULL/keep on deletion); `claimed_at`; `status` CHECK (`active`,`expired`,`deleted`); `product_snapshot` JSON; `deleted_at` nullable; `UNIQUE(tenant_id, customer_id, product_id)`; indexes `(tenant_id, customer_id, claimed_at)`, `(tenant_id, status)` |

Gift behavior:
- Product deletion is a **soft delete** (`deleted_at` set) so historical claims/FKs remain valid. Permanent identity is never reused; creating a new product with the same name/settings creates a new ID. `UNIQUE(tenant_id,name) WHERE deleted_at IS NULL` allows recreation and preserves old identity.
- Claim row is permanent; even when subscription is hard-deleted, `gift_claims` row remains with `status='deleted'`/`deleted_at` and claim identity key intact. Claim uniqueness is on product ID, so a newly created product ID is claimable once by a previous claimant of the deleted product.

### 3.3 Orders, discounts and settlement

| Table | Columns and constraints |
|---|---|
| `orders` | `id` PK; `tenant_id`; `customer_id` FK; `purpose` CHECK (`new_subscription`,`renewal`,`new_independent_subscription`,`volume_addon`,`time_addon`); `product_id` nullable FK; `product_snapshot` JSON NOT NULL; `target_h2mp_subscription_id` nullable text/FK; `target_h2mp_user_id` nullable FK; `subtotal_irr` bigint >=0; `discount_irr` bigint >=0 default 0; `amount_irr` bigint >=0 (actual paid after discounts; CHECK amount = subtotal - discount); `status` CHECK (`pending_payment`,`partially_paid`,`paid`,`cancelled`,`failed`,`refund_requested`,`refunded`); `payment_method` nullable CHECK (`card_to_card`,`wallet`,`gateway`); `paid_amount_irr` bigint >=0 default 0; `client_request_id` text; `created_at`,`updated_at`,`paid_at`,`cancelled_at`,`refunded_at`,`version`; `UNIQUE(tenant_id, customer_id, client_request_id)`; indexes `(tenant_id, customer_id, created_at)`, `(tenant_id,status)` |
| `order_settlements` | `id` PK; `tenant_id`; `order_id` UNIQUE FK `orders(id)`; `qualified_amount_irr` bigint >=0; `loyalty_amount_irr`, `referral_amount_irr`, `commission_amount_irr` bigint >=0 default 0; `attribution_snapshot` JSON; `settled_at`; `created_at`; `UNIQUE(tenant_id, order_id)` |
| `order_fulfillments` | `id` PK; `tenant_id`; `order_id` UNIQUE FK; `action` CHECK (`create_subscription`,`renew_subscription`,`create_independent_subscription`,`add_volume`,`add_time`); `h2mp_user_id` FK `users(id)`; `h2mp_subscription_id` nullable; `h2mp_subscription_snapshot` JSON; `created_at`; unique order_id ensures one subscription effect per order |
| `payments` | `id` PK; `tenant_id`; `customer_id` FK; `order_id` nullable FK `orders(id)`; `purpose` CHECK (`order_payment`,`wallet_topup`); `method` CHECK (`card_to_card`,`wallet`,`gateway`); `status` CHECK (`pending`,`awaiting_review`,`approved`,`rejected`,`failed`,`cancelled`,`refunded`); `amount_irr` bigint >0; `currency` fixed `IRR`/toman representation; `idempotency_key` text; `gateway_provider` nullable, `gateway_payment_id` nullable, `gateway_payload` JSON nullable (reserved; disabled); `approved_at`,`rejected_at`,`created_at`,`updated_at`,`version`; `UNIQUE(tenant_id,idempotency_key)`; indexes `(tenant_id,order_id)`, `(tenant_id,customer_id,created_at)`, `(tenant_id,status)` |
| `wallet_topups` | `id` PK; `tenant_id`; `customer_id` FK; `payment_id` UNIQUE FK `payments(id)`; `amount_irr` bigint >0; `status` CHECK (`pending`,`awaiting_review`,`approved`,`rejected`,`cancelled`); `created_at`,`reviewed_at`; indexes `(tenant_id,status,created_at)` |
| `payment_receipts` | `id` PK; `tenant_id`; `payment_id` FK `payments(id)`; `submitter_customer_id` FK; `admin_chat_id` text NOT NULL (configured private admin group chat ID where forwarded); `admin_message_id` text nullable (Telegram message ID in that group); `source_chat_id`/`source_message_id` nullable metadata; `receipt_caption_token` text nullable (opaque lookup token embedded in caption); `telegram_file_id` nullable metadata only; `status` CHECK (`pending`,`available`,`unavailable`,`superseded`); `reviewed_by_telegram_admin_id` nullable; `reviewed_at`; `rejection_reason`; `note`; `created_at`,`updated_at`; indexes `(tenant_id,payment_id,created_at)`, `(tenant_id,status,created_at)`. Every replacement is a new row; previous rows are never updated in place or deleted. |
| `payment_decisions` | `id` PK; `tenant_id`; `payment_id` **UNIQUE** FK `payments(id)`; `receipt_id` nullable FK `payment_receipts(id)`; `decision` CHECK (`approved`,`rejected`); `decided_by_telegram_admin_id`; `decided_at`; `reason`; `idempotency_key`; `confirmation_id` FK `admin_confirmation_challenges(id)`; `created_at`; `UNIQUE(tenant_id,payment_id)` = one final decision per payment; `UNIQUE(tenant_id,idempotency_key)` |
| `overpayment_cases` | `id` PK; `tenant_id`; `order_id` FK `orders(id)`; `customer_id` FK; `payment_id` nullable FK; `excess_amount_irr` >0; `status` CHECK (`pending_review`,`resolved`,`rejected`); `resolution` text nullable; `resolved_by_admin_telegram_id` nullable; `resolved_at`; `idempotency_key`; `created_at`,`updated_at`; `UNIQUE(tenant_id,idempotency_key)`; index `(tenant_id,status)` |
| `admin_confirmation_challenges` | `id` PK; `tenant_id`; `admin_telegram_id`; `action` text; `resource_type`/`resource_id`; `request_hash`; `status` CHECK (`issued`,`consumed`,`expired`,`cancelled`); `expires_at`; `consumed_at`; `created_at`; `UNIQUE(tenant_id,idempotency_key)` optional; indexes admin/status/expires. Second confirmation for sensitive financial operations is issued by server, bound to admin/action/resource/payload hash, one-time with short TTL. |

Receipt requirements honored (owner-approved final decisions):
- **No image bytes, no local file path, no BLOB/BYTEA screenshot.** H2MP stores association + Telegram chat/message IDs + submitter + review status as required.
- **One configured private Telegram group shared by all bot administrators** is the receipt destination; configuration lives in H2MP settings (chat ID validated/authorized, not stored as receipt image).
- A payment may have multiple receipt submissions (`payment_receipts` rows) for replacement of an unavailable original; every previous record/metadata is preserved and new submissions never overwrite previous rows. Service allows a new pending/available replacement while a payment has no final `payment_decisions` row; `payment_decisions` has `UNIQUE(payment_id)` so **each payment has exactly one final approval/rejection decision**. Simultaneous/duplicate admin decisions are serialized/locked and rejected/idempotent server-side; `receipt_id` records which final receipt was selected.
- If Telegram message is deleted/unavailable, admin marks/observes `unavailable`; customer may submit a replacement receipt/new row; previous rows remain; no permanent image availability guarantee is claimed.
- Forwarding/copying in Telegram can create new message IDs; receipt ID/caption token is authoritative. `admin_chat_id`/`admin_message_id` record the known destination group/message, not a promise about later copies/availability.
- Overpayments: payment approval exceeding remaining order amount is rejected; any exceptional overpayment creates `overpayment_cases` requiring explicit admin review/resolution. **Never automatically credited to a wallet and never used to generate rewards/commissions.**

### 3.4 Wallets and ledger

| Table | Columns and constraints |
|---|---|
| `wallets` | `id` PK; `tenant_id`; `owner_type` CHECK (`customer`,`reseller`); `owner_id` text NOT NULL (customer ID or reseller ID); `currency` fixed; `balance_irr` signed bigint NOT NULL default 0; `version` bigint >=1; `created_at`,`updated_at`; `UNIQUE(tenant_id, owner_type, owner_id)`; index `(tenant_id, owner_type)` |
| `wallet_ledger_entries` | `id` PK; `tenant_id`; `wallet_id` FK `wallets(id)`; `entry_type` CHECK (`topup`,`order_payment`,`loyalty_reward`,`referral_reward`,`reseller_commission`,`manual_adjustment`,`refund_reversal`,`reward_reversal`,`commission_reversal`,`withdrawal_reserve`,`withdrawal_release`,`withdrawal_paid`,`debt_settlement`); `amount_irr` signed bigint CHECK `amount_irr <> 0`; `balance_after_irr` signed bigint NOT NULL; `reference_type`, `reference_id` nullable; `order_id`/`payment_id`/`settlement_id`/`refund_id`/`withdrawal_id` nullable; `reversal_of_entry_id` nullable self-FK; `idempotency_key` text NOT NULL; `reason` text; `actor_type`, `actor_id`; `metadata` JSON; `created_at`; `UNIQUE(tenant_id, idempotency_key)`; indexes `(tenant_id,wallet_id,created_at)`, `(tenant_id,reference_type,reference_id)`, `(tenant_id,reversal_of_entry_id)`; append-only triggers/role revoke (UPDATE/DELETE forbidden) |

Ledger invariants:
1. Every wallet balance change has exactly one ledger entry inserted in the same transaction as `wallets.balance_irr` update; `balance_after_irr` must equal prior balance + signed `amount_irr` (locked wallet row).
2. `SUM(amount_irr)` for a wallet reconciles to `wallets.balance_irr` at transaction boundaries; reconciliation job reports mismatch without mutating history.
3. No entry is updated/deleted; SQLite triggers and PostgreSQL trigger/role privileges enforce append-only (model after existing `audit_events` pattern in migrations `0001`, `0012` and `roles.sql`).
4. Negative balances are allowed only through explicit refund/reversal entries or auditable debt-settlement rules; normal order payment/withdrawal requires sufficient non-negative available balance.
5. Every economic event has a deterministic idempotency key; duplicates conflict/return existing result.

### 3.5 Attribution, resellers, withdrawals, refunds, support

| Table | Columns and constraints |
|---|---|
| `attribution_links` | `id` PK; `tenant_id`; `owner_type` CHECK (`customer`,`reseller`); `owner_id`; `token_hash` text UNIQUE (opaque deep-link token; AI-style hash or unique token depending link secrecy); `active`; `created_at`,`disabled_at`; unique active link per owner via service/partial index |
| `customer_attributions` | `tenant_id`; `customer_id` PK/FK; `attribution_type` CHECK (`referral`,`reseller`); `referrer_customer_id` nullable FK; `reseller_id` nullable FK; `attributed_at`; `link_id` nullable; `UNIQUE(tenant_id, customer_id)`; CHECK exactly one target consistent with type; insert-only repository (no update) |
| `reseller_applications` | `id` PK; `tenant_id`; `customer_id` FK; `status` CHECK (`pending`,`approved`,`rejected`); `reason`; `reviewed_by_telegram_admin_id`; `reviewed_at`; `created_at`; partial unique pending/approved per customer |
| `resellers` | `id` PK; `tenant_id`; `customer_id` UNIQUE FK; `status` CHECK (`active`,`suspended`); `approved_at`; `created_at`,`updated_at` |
| `reseller_withdrawals` | `id` PK; `tenant_id`; `reseller_id` FK; `wallet_id` FK `wallets(id)`; `amount_irr` >0; `status` CHECK (`pending_review`,`processing`,`paid`,`rejected`); `first_name`,`last_name`; `card_number_ciphertext` BLOB (envelope-encrypted; never plaintext/log); `card_last4` nullable for display; `idempotency_key`; `requested_at`,`reviewed_at`,`paid_at`,`reviewed_by_admin_id`,`reason`; `UNIQUE(tenant_id,idempotency_key)`; indexes `(tenant_id,status,created_at)`, reseller |
| `refunds` | `id` PK; `tenant_id`; `order_id` FK; `payment_id` nullable FK; `customer_id` FK; `amount_irr` >0; `status` CHECK (`requested`,`approved`,`rejected`,`completed`); `reason`; `requested_at`,`reviewed_at`,`completed_at`,`processed_by_admin_id`; `idempotency_key`; `UNIQUE(tenant_id,idempotency_key)`; index `(tenant_id,status,created_at)` |
| `support_conversations` | `id` PK; `tenant_id`; `customer_id` FK; `status` CHECK (`open`,`closed`); `created_at`,`updated_at`,`closed_at`; index `(tenant_id,customer_id,status)` |
| `support_messages` | `id` PK; `tenant_id`; `conversation_id` FK; `direction` CHECK (`customer_to_admin`,`admin_to_customer`); `message_type` CHECK (`text`,`photo`,`file`); `text_body` nullable; `telegram_file_id` nullable metadata; `admin_telegram_id` nullable; `telegram_message_id` nullable; `created_at`; index `(tenant_id,conversation_id,created_at)`. **No binary/file storage in H2MP v1**; Telegram File IDs are metadata only, availability never guaranteed, customer may resend unavailable attachment as a new message record. |

Withdrawal reserve semantics:
- On request: one transaction locks reseller wallet, checks `balance_irr >= amount`, inserts withdrawal (`pending_review`) and ledger entry `withdrawal_reserve` with negative amount (balance decreases; reserved amount is no longer available). No second reserve can be created for same request/idempotency key.
- On reject: lock withdrawal/wallet; enforce status transition `pending_review|processing -> rejected`; post `withdrawal_release` positive ledger entry returning amount; commit.
- On mark paid: lock withdrawal; enforce status transition; mark `paid`; no second debit (reserve already debited); audit/outbox.
- `withdrawal_paid` entry type is available for explicit reconciliation if design chooses to separate reserve from settlement; the implementation must choose one consistent convention and test no double debit/credit. This design uses reserve-debit + release-credit, with `withdrawal_paid` reserved for explicit posting documentation/reporting.

### 3.6 Notifications, settings, texts

| Table | Columns and constraints |
|---|---|
| `commerce_notifications` | `id` PK; `tenant_id`; `customer_id` FK; `kind` CHECK closed (`order_created`,`payment_pending_review`,`receipt_approved`,`receipt_rejected`,`subscription_activated`,`subscription_renewed`,`addon_purchased`,`expiry_3d`,`expiry_1d`,`expiry_at`,`traffic_80`,`traffic_90`,`traffic_full`,`loyalty_reward`,`referral_reward`,`reseller_commission`,`reseller_application_approved`,`reseller_application_rejected`,`withdrawal_submitted`,`withdrawal_approved`,`withdrawal_rejected`,`withdrawal_paid`,`support_reply`,...); `dedupe_key` text NOT NULL; `payload` JSON NOT NULL; `status` CHECK (`pending`,`sent`,`failed`,`dead_letter`); `attempts` int >=0; `next_attempt_at`; `last_error`; `telegram_message_id` nullable; `created_at`,`updated_at`,`sent_at`; `UNIQUE(tenant_id, customer_id, dedupe_key)`; indexes `(status,next_attempt_at)`, `(tenant_id,customer_id,created_at)`. **Dedupe key includes subscription + cycle:** expiry cycle/expiry timestamp or renewal generation; quota period/window anchor plus top-up generation; no notifications generated or sent for deleted/revoked subscriptions. UTC scheduling.** |
| `external_effect_outbox` (proposed H2MP coordination) | `id` PK; `tenant_id`; `kind` CHECK (`authd_sync`,`agent_kick`,`core_enforcement`,`other_allowlisted`); `aggregate_type`/`aggregate_id`; `dedupe_key`; `payload` JSON; `status` CHECK (`pending`,`dispatched`,`succeeded`,`failed`,`dead_letter`); `attempts` int; `next_attempt_at`; `last_error`; `operation_task_id` nullable; `created_at`,`updated_at`,`completed_at`; `UNIQUE(tenant_id,dedupe_key)`; indexes due status. Durable recoverable state for external Agent/Authd/Core effects; H2MP background worker enqueues/retries existing operation tasks or state sync, reconciles observed state, and records compensating/retry actions. **Never atomic with DB business commit; processed idempotently and not tied to ledger mutations.** |
| `commerce_settings` | `tenant_id`; `key` text; `value` JSON; `updated_by`; `updated_at`; `version`; `PRIMARY KEY(tenant_id,key)` (card destination/instructions/payment settings/timings; no bot token here) |
| `bot_text_templates` | `tenant_id`; `key` text; `body_fa` text; `updated_by`; `updated_at`; `version`; `PRIMARY KEY(tenant_id,key)`; Persian/RTL content only in initial version |

### 3.7 H2MP schema extensions (summary; details in doc 03)

Proposed dependency migration before/with commerce:

- `subscriptions`: drop `uq_subscriptions_active_user`; add lifecycle/status extensions and deletion-safe indexes; optional `label`/display metadata (commerce product name snapshot can live in commerce links; H2MP should not duplicate commerce state).
- `user_credentials`: add nullable `subscription_id` FK; unique active credential scoping per user/subscription/kind; preserve legacy user-bound credentials.
- `traffic_quotas`: add `subscription` subject type (SQLite/Postgres CHECK rebuild); enforce independent per-subscription quotas.
- `traffic_usage_events`, `traffic_usage_buckets`, `quota_reservations`, `online_sessions`, `usage_resets`, `offline_overruns`, `offline_conflicts`: add nullable `subscription_id`/auth identity for subscription attribution; usage history retained on subscription delete via `ON DELETE SET NULL` or logical reference.
- `subscription_delivery_stats`, `connection_reservations`: define delete behavior for real subscription deletion (cascade ephemeral counters/reservations or delete explicitly in delete transaction; usage/history retained separately).
- No new separate authd DB; signed snapshot contains per-subscription identities.

## 4. Financial settlement and reward rules

### 4.1 Central calculation rule

Implement one domain-level money/percentage helper (proposed, not existing) with signature equivalent to:

```text
floor_percent(amount_irr, basis_points) = (amount_irr * basis_points) / 10000
```

using integer arithmetic and overflow checks (basis points: loyalty 1000, referral 1000, representative 3000). Calculation base is the **eligible order settlement amount after discounts** (`order_settlements.qualified_amount_irr` = `orders.amount_irr` for a paid paid-product order). **Owner decision: v1 implements no discount/coupon feature; `discount_irr` remains zero and fields are retained for future compatibility; the base rule still uses actual paid amount after discounts.** Wallet top-ups, free gifts, and failed/rejected/unpaid orders are not eligible.

### 4.2 One settlement per order, including split payments

- Multiple approved payments may contribute to one order (`payments.order_id`). Partial payments leave order `partially_paid`; no fulfillment or rewards until the order is fully paid/settled.
- On the transaction that makes total approved payments reach `orders.amount_irr`, create `order_settlements` exactly once (`UNIQUE(tenant_id, order_id)`) and compute all reward amounts **once** from the settlement amount/attribution snapshot.
- Reward/commission ledger entries uniquely keyed by `(tenant_id, settlement_id, entry_type, beneficiary_wallet_id)` (plus idempotency key) ensure split components/approval retries cannot create duplicate rewards.
- **Owner-approved overpayment rules:** payment approval exceeding the remaining order amount must be **rejected** (server-side, inside the locked approval transaction). Any exceptional overpayment (e.g. legacy/manual edge) creates an `overpayment_cases` row requiring explicit administrative review/resolution; it is **never automatically credited to a wallet** and **never generates rewards or commissions**. Overpayment resolution is an explicit audited admin operation; no second settlement/reward is created.

### 4.3 Reward/commission precedence

At settlement time, inside the order transaction:

1. Customer loyalty: 10% of `qualified_amount_irr` to the customer's normal wallet.
2. If customer has a `customer_attributions` row of type `reseller`: 30% to representative/reseller wallet; **no** referral reward; customer loyalty still applies.
3. Else if customer has `customer_attributions` row of type `referral`: 10% to referrer customer's normal wallet; customer loyalty applies.
4. Else: only customer loyalty.
5. No reward/commission for wallet top-up or gift claim/settlement.

Attribution is resolved server-side from `customer_attributions` locked/read in transaction; first valid attribution is permanent and insert-only (`UNIQUE(tenant_id, customer_id)`). If no attribution exists at settlement, later attribution does not retroactively alter settled rewards.

### 4.4 Wallet payment

For a wallet-paid order:
- Debit customer wallet `order_payment` and credit loyalty/referral/reseller wallets in the same H2MP DB transaction as H2MP database subscription/user/quota state, settlement, audit, notification outbox and external-effect intent rows; external Agent/Authd/Core enforcement is queued/reconciled outside the DB transaction.
- If customer wallet has a negative balance (debt), a new order payment is not allowed until debt is cleared/top-up/applicable credits settle it; a new wallet top-up/loyalty credit applied to debt follows debt-settlement rules below.
- Net effect example (100,000 toman order, no attribution): debit customer wallet 100,000; loyalty credit 10,000 to same wallet (subject to debt settlement first); final balance decreases 90,000; both ledger entries remain separately auditable.

### 4.5 Negative balances, debt, and future credits

- Negative `wallets.balance_irr` is allowed only via refund/reversal/debt-settlement entries; it is explicit auditable debt.
- Future credits to a wallet with negative balance first settle debt:
  - `debt_to_settle = min(abs(balance_irr), credit_amount)` when `balance_irr < 0`;
  - post `debt_settlement` ledger entry for that amount (reference = original debt/reversal/refund or settlement as appropriate), reducing negative balance toward 0;
  - post remaining credit under its original type (e.g. `topup`, `loyalty_reward`) if any.
- Apply this rule to customer and reseller wallets on top-ups, manual credits, loyalty, referral, commission, refund credits, withdrawal releases (where applicable), and other credits. Debt settlement entries are idempotent with the credit entry's idempotency key.
- Withdrawal requests require `balance_irr > 0` and `amount <= balance_irr`; negative/debt wallets cannot withdraw until settled.

### 4.6 Notification business rules (owner-approved finalization)

- Expiration notifications: 3 days before, 1 day before, at expiration; traffic notifications: 80%, 90%, quota exhaustion/full consumption. Use H2MP authoritative `Used + Reserved` quota evaluation and UTC for schedule/calculations.
- `commerce_notifications.dedupe_key` includes subscription + relevant cycle: expiration cycle/renewal generation/expiry timestamp; quota period/window anchor plus quota top-up generation. Reset dedupe appropriately for new quota periods, quota top-ups and expiration renewals. Stop generating/sending notifications for deleted or revoked subscriptions.
- Duplicate business event insertion is prevented by unique `(tenant_id,customer_id,dedupe_key)`; Telegram delivery retry is at-least-once and never repeats financial effects.

### 4.7 Refunds and reversals

- **Owner-approved scope:** v1 supports **full-order refunds only**; partial refunds are deferred to a future version. Refund requests for partial amounts must be rejected in v1.
- Refund record is created with unique idempotency key; admin approval/rejection has state guards and requires explicit second confirmation (`admin_confirmation_challenges`) before finalization; duplicate approval/refund must fail/return existing, never double-reverse.
- On approved full-order refund:
  1. Lock order/payment/refund/wallet rows; update order/payment/refund state.
  2. Reverse related financial effects:
     - Identify original settlement ledger entries (loyalty/referral/commission) and post reversal entries (`reward_reversal`, `commission_reversal`, `refund_reversal`) keyed by refund ID and original entry/reference; never edit/delete original entries.
     - Full refund reverses all remaining reward/commission amounts for the settlement. Reversal entry `reversal_of_entry_id` references original; `(refund_id, reversal_of_entry_id)` unique; cumulative reversals cannot exceed original amount (service invariant; DB check where feasible).
     - H2MP database subscription deactivation/deletion/disable is written in the same DB transaction when required by refund policy; external Agent/Authd/Core enforcement is **not** in that DB transaction — it is queued as durable `external_effect_outbox`/operation state and reconciled/retried, with compensating/reconciliation handling if external enforcement lags or fails.
  3. If wallet balance is insufficient to absorb reversal (because reward was spent), the negative entry produces/extends negative balance/debt; no ledger rewriting.
  4. Mark refund completed; audit/outbox.
- Refund of a split-payment order: all component payments/order are marked refunded; reward/commission reversal is full (v1 full-order only). Partial refunds are not accepted.
- Repeating approval/callback with same idempotency key returns existing result; a new refund request for an already fully refunded order is rejected.

## 5. State machines

### Orders
```text
pending_payment ──partial approved payment──► partially_paid
pending_payment|partially_paid ──full settlement transaction──► paid
pending_payment|partially_paid ──cancel/fail──► cancelled|failed
paid ──refund requested──► refund_requested ──approved──► refunded
refund_requested ──rejected──► paid
```
`paid`, settlement and H2MP DB fulfillment state are committed in one H2MP DB transaction; external Agent/Authd/Core effects are queued via durable outbox/operation state and reconciled/retried, not claimed DB-atomic. There is no externally visible paid-but-unsettled DB state; external enforcement may lag and is tracked as pending/reconciliation state.

### Payments / receipts
```text
payment: pending ──card submit──► awaiting_review ──admin approve──► approved
                         │                     └──admin reject──► rejected
                         └──wallet debit/system──► approved (H2MP DB settlement; external effects outboxed/reconciled)
approved ──refund──► refunded
receipt submission: pending ──replacement/new row──► available/superseded (all records retained)
payment decision: no decision ──locked admin approve/reject──► one final payment_decisions row (UNIQUE payment_id)
payment: awaiting_review ──final approve──► approved | final reject──► rejected
```
A receipt marked unavailable does not delete its row; a replacement submission creates a new row. Only `payment_decisions` (unique per payment) records the final approval/rejection, preventing simultaneous/duplicate decisions.

### Gift claims / withdrawals / reseller applications
```text
gift_claim: active ──volume exhausted + deletion sweep──► deleted (claim retained)
withdrawal: pending_review ──processing──► paid
pending_review|processing ──reject──► rejected (release reserved ledger entry)
application: pending ──approve──► approved (reseller created) | reject──► rejected
```

### Subscription (H2MP, see doc 03)
```text
active ──expiry sweep──► expired ──renewal/time add-on──► active
active ──quota disable──► quota_exceeded ──volume add-on/renewal/admin──► active
active|expired|quota_exceeded ──revoke──► revoked
active|expired|quota_exceeded ──real delete (gift/admin purge)──► deleted (row removed; audit/history retained)
```

## 6. Transaction boundaries and concurrency

### 6.1 Boundary rules

- **All-in-one H2MP DB transaction:** order payment approval/wallet settlement + settlement row + H2MP database subscription/user/quota effect (create/renew/add-on) + ledger entries + order/product counters + audit + commerce notification outbox + `external_effect_outbox` intent rows.
- **No external I/O inside DB transaction:** no Telegram API, no HTTP calls, no filesystem writes. Receipt forwarding is bot-side after payment/receipt metadata transaction commits; notifications are outboxed.
- **Atomicity boundary:** database transactions cannot provide atomicity across external Agent, Authd, or Hysteria Core operations. External effects (Authd state sync, Agent/Core kick/enforcement) are represented by durable `external_effect_outbox` rows/operation tasks committed with the DB state, then executed asynchronously with retry/reconciliation/compensating actions. If an external effect fails or lags, DB state remains authoritative and the external effect remains pending/failed/reconciled; financial DB effects are not rolled back or duplicated.
- **After commit:** background worker/reconciler dispatches authd sync/kick tasks (existing operation engine/coordinator patterns) and bot worker delivers notifications; reconcile observed state with desired DB state.
- **Required H2MP refactor boundary:** add transaction-aware app helpers accepting `tx store.Store` for user/credential/quota/subscription DB mutations; existing public methods each open their own transaction and authorize independently (`app/authd.go`, `app/subscriptions.go`, `app/accounting.go`), so they must not be composed as separate transactions for financial settlement.

### 6.2 Locking/isotlation

- SQLite: `WithTx` uses DSN `_txlock=immediate`, WAL, `busy_timeout(15000)`, `synchronous(FULL)`, foreign_keys (`sqlite.go:93-106,177-201`); write transactions serialize.
- PostgreSQL: current `WithTx` uses default read committed (`postgres.go:110-134`) with existing row-lock pattern `SELECT ... FOR UPDATE` (`postgres/accounting.go:384-389`). Commerce must add explicit locks:
  - canonical lock order: acquire per-customer transaction advisory lock for financial mutations (PostgreSQL `pg_advisory_xact_lock` keyed by tenant+customer), then lock rows in stable order (order/payments → user → subscription → wallets sorted by wallet ID); always sort wallet IDs when multiple reward wallets are locked;
  - conditional balance updates (`UPDATE wallets SET balance=balance+? ... WHERE id=? AND version=?`) and re-read; retry serialization/deadlock errors with bounded attempts (new helper; existing `WithTx` has no automatic retry).
- Idempotency/unique constraints are last line of defense; never rely on client retries alone.

## 7. Idempotency keys and uniqueness matrix

| Operation/effect | Durable unique key | Notes |
|---|---|---|
| Order creation | `(tenant_id, customer_id, client_request_id)` | Client retry returns same order; body hash binding recommended |
| Payment creation | `(tenant_id, idempotency_key)` | Same key+different payload -> conflict |
| Receipt submission/review | New `payment_receipts` row per replacement; `payment_decisions UNIQUE(payment_id)`; review idempotency key; confirmation challenge | All previous receipt records retained; one final decision per payment; duplicate/simultaneous decisions reject/idempotent; no second effects |
| Overpayment case | `UNIQUE(tenant_id,idempotency_key)` + `overpayment_cases` state | Never auto-credit/reward; explicit admin review/resolution |
| Sensitive admin finalization (refund/withdrawal) | `admin_confirmation_challenges` one-time token bound to admin/action/resource/request hash; TTL; consumed atomically + operation idempotency | Explicit second confirmation required; duplicate/replayed confirmation rejected |
| Order settlement | `order_settlements UNIQUE(tenant_id, order_id)` | Financial calc once even with split payments |
| Order fulfillment | `order_fulfillments UNIQUE(tenant_id, order_id)` | One subscription effect per order |
| Ledger posting | `wallet_ledger_entries UNIQUE(tenant_id, idempotency_key)` | Semantic unique keys for rewards/commissions per settlement |
| Loyalty/referral/commission | `(settlement_id, entry_type, beneficiary_wallet_id)` unique (modeled as ledger unique/reference table) | One per eligible settlement |
| Refund | `(tenant_id, idempotency_key)` + refund state/one active per order/payment policy | Reversal links unique `(refund_id, reversal_of_entry_id)` |
| Withdrawal request | `(tenant_id, idempotency_key)` | State transition guard prevents double reserve/release |
| Gift claim | `(tenant_id, customer_id, product_id)` | Permanent even after subscription deletion |
| Attribution | `(tenant_id, customer_id)` insert-only | First valid wins; no update |
| Notification | `(tenant_id, customer_id, dedupe_key)` | One business event/period; Telegram delivery may duplicate |
| Processed Telegram update | `(tenant_id, update_id)` | Avoid duplicate handling on bot restart |

## 8. Migration strategy

No migration was written in Phase 0.1. Proposed implementation sequence:

1. **Baseline backup/verification:** pre-upgrade encrypted H2MP backup and schema v17 verification; verify backup/restore drill before destructive migration.
2. **Migration 0018 (or split per phase, contiguous):**
   - H2MP multiple-subscription foundation (doc 03) + commerce tables/constraints/indexes/triggers in separate logical migrations if phased; both SQLite/PostgreSQL versions/names must match; keep 0001–0017 byte-for-byte unchanged.
   - Rebuild tables where CHECK/PK constraints change (SQLite pattern used in migrations `0006`, `0013`, `0017`; PostgreSQL constraint swaps), preserving rows/indexes.
3. **Backfill:**
   - existing subscriptions/credentials/quota/usage per doc 03 backfill;
   - no invented financial history; commerce starts empty except maybe migration import if later requested (not in scope);
   - existing H2MP audit and backups preserved.
4. **Startup/rollback:**
   - new binary applies forward-only migrations; old binary refuses newer schema (`ProblemSchemaNewer`);
   - binary rollback requires pre-upgrade backup/archive restore (existing upgrade pre-backup/restore mechanism);
   - test fresh install, v17→latest upgrade, idempotent rerun, checksum/parity, failed migration rollback, SQLite/PostgreSQL contract suites.

## 9. Retention rules

| Data | Proposed retention |
|---|---|
| Orders, settlements, fulfillments, payments, receipts metadata, refunds, ledger entries, wallets, gift claims, attribution, reseller/withdrawal financial records | Permanent/indefinite in initial version (financial/audit history); no automatic purge. Product rows soft-deleted forever to keep stable product identity/claims. |
| Telegram profile fields/support messages | Retain while customer active; support text/metadata retained in H2MP; support attachments use Telegram File IDs only (no H2MP file storage, no availability guarantee, resend allowed). Retention/erasure duration for closed accounts remains a policy item; receipt images remain in the configured admin Telegram group, not H2MP. |
| `processed_telegram_updates` | Bounded e.g. 30 days (dedupe window beyond Telegram redelivery); configurable and indexed. |
| `commerce_notifications` | Keep pending/failed until delivered/dead-letter; retain sent/dead-letter e.g. 90 days for support then purge payload (not financial ledger). |
| Bot token/encrypted secrets | Lifetime of bot configuration/rotation versions; never in plaintext logs/backups outside encrypted DB; audit key changes. |
| `idempotency_keys` existing | Existing 24h TTL; commerce durable business keys/ledger constraints remain permanent for financial effects. |
| Audit events | Existing H2MP retention/verification rules (`internal/config/retention.go`, `0012`); do not rely on audit retention for financial truth. |

## 10. Wallet reconciliation

- Add a read-only reconciliation procedure/command (no mutation): per wallet compare `SUM(wallet_ledger_entries.amount_irr)` to `wallets.balance_irr` and verify `balance_after_irr` chain; report discrepancies without deleting/rewriting entries. Run in tests and operational doctor; repair requires explicit audited adjustment ledger entry.
- Check no `balance_after_irr` chain mismatch, no orphan ledger entries, no duplicate reward/commission/settlement keys, no negative balance without corresponding reversal/debt evidence.
- Backup/restore verification reruns reconciliation after restoring isolated DB and confirms no duplicate replay.

## 11. External side-effect coordination summary

| Side effect | Coordination mechanism |
|---|---|
| H2MP subscription/user/quota database changes | Same H2MP DB transaction via transaction-aware service; DB state only, not external Agent/Authd/Core effects |
| Authd live/offline state convergence | `external_effect_outbox` intent inside DB transaction; after commit worker triggers sync (`BuildAuthdState`/coordinator + Agent sync) with retry/reconciliation; external failure never rolls back committed DB state |
| Agent kicks (Core `/kick`) | Durable outbox/operation task enqueue in DB transaction (`external_effect_outbox` + existing operation task patterns), executed asynchronously with retry/reconciliation; kick target must be subscription auth ID(s); no claim of cross-system atomicity |
| External permanent failure | Recoverable operation state remains failed/dead_letter and requires reconciliation/compensating action/operator resolution; no silent financial replay |
| Telegram notifications | Commerce outbox row inside transaction; bot worker sends after commit; retry/dead-letter; no financial effects in worker |
| Receipt image forwarding | Bot forwards Telegram image after receipt metadata/payment creation/update; H2MP stores metadata only; no image in DB/files |
| Payment gateway (future) | Disabled in this version; future verified callback + idempotent payment intent state, never trusting client amount |
