# 01 — Final Architecture (Phase 0.1)

**Status:** Proposed design. Existing behavior citations are from the repository; proposed components are not implemented.

## 1. Purpose and authority

SoosisVpn is a Persian-language Telegram sales/customer-management front end for H2MP. H2MP remains the single authority for:

- H2MP `ClientUser` identities and account-level lifecycle;
- subscriptions, subscription tokens/links, formats, expiry, quotas, connection limits, traffic accounting and delivery eligibility;
- Hysteria 2 configuration generation and Core/Agent/Authd/Helper orchestration;
- audit, secret encryption, backup/restore and installer lifecycle.

The bot owns only Telegram interaction and presentation. It must never read/write the H2MP database, read/write Core files, call the Helper socket, call the Authd socket, or manage Hysteria accounting independently.

Sources inspected for this design:

- `implementation/internal/server/server.go` — server composition, Unix sockets, background tickers
- `implementation/internal/api/routes.go`, `handler.go`, `idempotency.go`, `problem.go`
- `implementation/internal/app/{service,subscriptions,authd,accounting,connection_limits,notifications,backup,plans}.go`
- `implementation/internal/domain/`
- `implementation/internal/store/` and `internal/store/migrations/`
- `implementation/internal/authd/`, `internal/agent/`, `internal/agentproto/`, `internal/agentgw/`, `internal/helper/`
- `implementation/internal/install/`, `internal/release/`, `internal/helper/install.go`, `internal/helper/units/`
- `implementation/docs/` (including `persistence.md`, `service-lifecycle.md`, `subscriptions-and-client-config.md`, `backup-and-recovery.md`, `authd.md`)

## 2. System context

```text
                         ┌──────────────────────────────┐
                         │        Telegram API          │
                         │  (updates / send messages)   │
                         └──────────────┬───────────────┘
                                        │ outbound HTTPS/WSS
                                        ▼
             ┌──────────────────────────────────────────────────┐
             │        SoosisVpn bot (h2mp-bot)                  │
             │  non-root user h2mp-bot, independent unit        │
             │  Telegram adapter + bot app services + worker    │
             │  no H2MP DB/Core/Helper/Authd access             │
             └──────────────────────┬───────────────────────────┘
                                    │ Unix socket
                                    │ /run/h2mp-bot/control.sock
                                    │ mode 0660 h2mp:h2mp-bot
                                    │ SO_PEERCRED authentication
                                    ▼
┌──────────────────────────────────────────────────────────────────────┐
│                     h2mp-server (user h2mp)                           │
│  existing /api/v1 + /sub/v1 + embedded Vue panel                     │
│  + new internal bot API handler (narrow, typed operations)            │
│  + new commerce application service                                   │
│  + existing subscription/user/quota/accounting/authd services        │
│  + existing audit chain / secret envelope encryption                 │
│  + separate Commerce Notification Outbox (customer Telegram)         │
└───────────────┬─────────────────────┬───────────────────┬────────────┘
                │                     │                   │
                ▼                     ▼                   ▼
        SQLite / PostgreSQL    authd socket         Agent socket
        (same H2MP DB;         (/run/h2mp/          (/run/h2mp/
         commerce + H2MP        authd.sock)          agent.sock)
         tables)                     │                   │
                                     ▼                   ▼
                              h2mp-authd          h2mp-agent ──► h2mp-helper (root, typed)
                                                                     └─► Hysteria 2 Core v2.14.1
```

## 3. Component ownership

| Component | Owner | Responsibilities | Must not do |
|---|---|---|---|
| `h2mp-bot` (`soosisvpn`) | New SoosisVpn service | Telegram update polling/handling, Persian RTL UI, callback routing, receipt forwarding to the configured private admin Telegram group, notification sender, local rate limiting, retrying transient socket/Telegram failures | Direct DB/Core/Helper/Authd access; implementing subscription/quota/usage logic; trusting client-supplied price/admin flags; storing authoritative financial state locally |
| H2MP internal bot API | H2MP `h2mp-server` | Peer-authenticated typed command/query boundary; server-side permissions/admin checks; strict validation; idempotency; RFC 9457-style errors | Public network listener; passing through arbitrary SQL/commands; exposing admin API keys |
| H2MP commerce service | H2MP | Products, orders, payments, settlement, wallets/ledger, rewards/commissions, refunds/debt, gifts, attribution, resellers/withdrawals, support, settings, notification outbox | Duplicating H2MP subscription/usage authority |
| Existing H2MP user/subscription services | H2MP | User credentials/status, subscription lifecycle, link/token/format/QR rendering, quota/accounting, connection limits, authd sync/kicks, audit | Being bypassed by bot |
| H2MP admin notification system | H2MP | Existing alert rules/alerts/webhook notification channels/deliveries | Being mixed with customer Telegram outbox; changing existing behavior |
| H2MP installer/helper | H2MP | Signed bundle install/upgrade/rollback/uninstall/restore/doctor; fixed service users/units/socket permissions | Letting bot call helper or arbitrary systemd operations |

## 4. Internal API architecture

### 4.1 Why an internal API instead of direct DB or public API

Existing facts:

- `h2mp-server` owns database access; SQLite is documented as a single control-plane process per DB (`implementation/docs/persistence.md:18`, `implementation/internal/store/sqlite/sqlite.go:61-107`).
- Existing admin API authenticates sessions/API keys and applies RBAC (`implementation/internal/api/handler.go:687-710`, `implementation/internal/app/rbac.go:282-369`). Giving the bot an admin API key would over-privilege it and expose many unrelated operations.
- Existing application methods such as `CreateUser`, `ReplaceUserQuotas`, `CreateSubscription` each start their own `WithTx` transaction (`implementation/internal/app/authd.go:316-419`, `accounting.go:176-292`, `subscriptions.go:184-277`). Composing them over ordinary HTTP calls is not atomic.
- Existing authd internal Unix socket already demonstrates the peer-credential pattern (`implementation/internal/server/authd_internal.go:49-182,212-249`).

Therefore the bot uses a dedicated H2MP-owned internal API over a Unix domain socket. All financial and subscription mutations execute inside H2MP application services and database transactions.

### 4.2 Socket path, permissions and lifecycle

Proposed:

| Property | Value |
|---|---|
| Runtime directory | `/run/h2mp-bot` owned `h2mp:h2mp-bot`, mode `0750`; created at boot by installer-managed systemd-tmpfiles (`/etc/tmpfiles.d/h2mp-bot.conf`) or equivalent fixed-path helper mechanism so server owns directory/write access while bot has group traverse-only access (do not use bot-unit `RuntimeDirectory=` with wrong ownership) |
| Socket | `/run/h2mp-bot/control.sock` |
| Socket owner/group/mode | `h2mp:h2mp-bot`, `0660` |
| Listener creator | `h2mp-server` (new internal server; starts before serving requests) |
| Client | `h2mp-bot` (`h2mp-bot` user/group) |
| Additional access | None; no network bind; no TCP port |
| Stale socket handling | Bind-after-liveness-check / safe stale-inode cleanup, matching existing socket patterns (`server/authd_internal.go:130-170`, `agentgw/server.go:199-218`) |
| Shutdown | Listener closes on server shutdown; only removes its own socket inode if same file |

`h2mp-server`'s systemd unit must be extended with write access to the dedicated runtime directory while keeping existing `/run/h2mp` permissions intact. The `h2mp-bot` unit must not join the `h2mp` group merely to traverse `/run/h2mp`, because that would expose agent/authd sockets. `h2mp-bot` must not receive access to `/run/h2mp/agent.sock` or `/run/h2mp/authd.sock`.

Startup ordering:

1. `h2mp-authd`, `h2mp-server`, `h2mp-helper`, `h2mp-agent` (existing H2MP order; see `internal/docs/service-lifecycle.md`).
2. `h2mp-server` creates `/run/h2mp-bot/control.sock` and reports healthy.
3. `h2mp-bot` starts after `h2mp-server` (`After=network-online.target h2mp-server.service`, `Wants=h2mp-server.service`; H2MP server must **not** require/want the bot).
4. If bot starts before socket exists (e.g. manual restart race), it retries with bounded backoff and reports degraded health; it must not create a fake socket or modify H2MP state.

### 4.3 Peer authentication

Every request must pass:

1. OS-level socket permissions (0660, dedicated directory).
2. Linux `SO_PEERCRED` verification: allowed UID = `h2mp-bot`, allowed GID = `h2mp-bot` (configuration supplied to server; reject on inability to read credentials).
3. Strict HTTP method/path/body bounds; JSON parsing with duplicate-key/unknown-field protection comparable to existing internal handlers.
4. Service request ID (`X-Request-Id`) and server-generated IDs; no client cookies/CSRF because there is no browser session, but mutating operations still require explicit operation idempotency key.

Authorization is layered:

- Transport authenticates the trusted bot process.
- H2MP internal API resolves the acting Telegram identity and verifies customer status or enabled `telegram_admins` row server-side for each operation.
- H2MP RBAC-style operation allowlist is fixed in code; the bot cannot request arbitrary internal/admin operations.
- Bot-provided `is_admin`, price, reward amounts, wallet balances, or subscription status are never trusted.

### 4.4 Interaction model

- Bot sends commands (`POST`/`PUT` semantics) or bounded queries; no direct SQL.
- Every mutating operation carries an `Idempotency-Key` and request hash semantics; see `02-database-and-financial-design.md` and `04-internal-api-contract.md`.
- Internal API returns authoritative state plus revision/version fields. Bot renders UI from that response only.
- H2MP server triggers `authd` sync / Agent kick tasks after commit using existing application patterns (`triggerAuthdSync()`, `enqueueKickTasksTx` in `app/authd.go`, `app/accounting.go:814-853`).
- No Telegram HTTP calls are made inside H2MP DB transactions. Customer notifications are inserted into the commerce outbox in the same transaction; bot sends after commit.

## 5. Bot process and service isolation

Proposed service identity:

- User/group `h2mp-bot` (`nologin`, no home).
- Binary `/usr/local/lib/h2mp/h2mp-bot` (or explicit versioned component path; installer-managed).
- Unit `h2mp-bot.service`, independent of H2MP units.
- Hardening: `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `PrivateDevices=yes`, `ProtectProc=invisible`, `RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6` (outbound Telegram only), no Linux capabilities, `UMask=0077`, `Restart=on-failure`, bounded timeouts.
- `ReadWritePaths` limited to non-authoritative bot state/cache directory (`/var/lib/h2mp-bot`, mode 0700); no access to `/var/lib/h2mp`, `/etc/h2mp`, `/var/lib/h2mp-authd`, `/var/lib/h2mp-agent`, Core config directories, or helper/authd sockets.
- Bot has no root helper RPC permissions and no direct H2MP DB credentials.

Failure isolation contract:

- H2MP Panel/API, Control Plane, Agent, Authd, Helper and Core must remain unaffected by bot crash, restart, resource exhaustion, Telegram outage or socket disconnect.
- `h2mp-server` has no hard dependency on bot; `h2mp-bot` treats H2MP unavailability as retryable and never fabricates approval/fulfillment.
- A bot process compromise must be contained to Telegram interaction and the narrowly scoped internal API; H2MP internal permissions/admin checks remain authoritative.

## 6. Customer identity mapping

Proposed default-tenant model:

- `telegram_customers`: unique `(tenant_id, telegram_user_id)` numeric Telegram ID; profile fields are Telegram-provided metadata; status `active|blocked`.
- A Telegram customer may own multiple H2MP `ClientUser`s? **No** — owner decision E says one H2MP User may own multiple subscriptions; this design maps one Telegram customer account to one H2MP `ClientUser` (the account identity), and that User owns 0..N H2MP `Subscription`s. Commerce links reference both `h2mp_user_id` and `h2mp_subscription_id`; the mapping must be unique by subscription and preserve history after gift subscription deletion.
- If a legacy customer already has an H2MP User/subscription, the commerce mapping links to it rather than creating a duplicate identity for the same Telegram ID. Existing H2MP client users without Telegram mapping remain valid.
- `telegram_admins` is independent of H2MP `administrators`; it stores numeric Telegram IDs, enabled state, and web-panel audit provenance. H2MP web administrators do not automatically become bot admins and vice versa.

## 7. Product, order, payment and subscription lifecycle

### 7.1 Product and order

- H2MP commerce owns product definitions and snapshots:
  - product kind: paid, gift, volume add-on, time add-on;
  - price in integer toman, duration/volume/connection limits, active/soft-deleted, optional total capacity;
  - permanent product ID; name/settings recreation produces a new ID.
- Order creation is server-priced:
  - server loads active product, validates capacity and inputs;
  - snapshots product terms/price into the order (`product_snapshot`);
  - computes `subtotal`; discount fields are retained for future compatibility but **no discount/coupon feature exists in v1 and `discount_irr` stays zero**; `amount_irr` remains actual paid amount after discounts (equal to subtotal in v1);
  - returns order ID/status/payment options. Bot cannot submit price or reward amounts.

### 7.2 Orders, payments and settlement (including split payments)

- An order may have 1..N payments (split payments), each with its own method and amount; payments are bound to one order or one wallet top-up.
- Payment approval exceeding the remaining order amount is **rejected**. Any overpayment (e.g. exceptional/manual edge) creates a separate overpayment case requiring explicit administrative review and resolution; it is **never** automatically credited to a wallet and never generates rewards or commissions.
- Card-to-card payment review is manual. **One configured private Telegram group shared by all bot administrators is the receipt destination.** Receipt images are never stored by H2MP DB or local filesystem; bot forwards images to that group and H2MP stores metadata (relevant chat IDs, message IDs, receipt association, submitter info, review status). Customers may submit replacement receipts when an original is unavailable; all previous receipt records/metadata are preserved and new submissions never overwrite previous records. Each payment has **only one final approval/rejection decision**, enforced concurrency-safely server-side (unique payment decision + confirmation protocol).
- Wallet payment debits customer wallet inside the order settlement transaction.
- When total approved payment allocation reaches the order amount, H2MP creates exactly one `order_settlement` for the order. Financial calculations (loyalty, referral, representative commission) run **once** on the settlement using:
  - qualifying amount = actual paid order amount after discounts (`orders.amount_irr`; in v1 discounts/coupons are not implemented and discount amount stays zero);
  - floor rounding to whole toman;
  - no rewards for wallet top-ups or free gifts;
  - split components do not cause repeated rewards.
- Fulfillment (create/renew/add-on subscription) and settlement ledger entries occur in one H2MP DB transaction. Exactly one subscription effect per paid order is enforced by unique order/settlement keys.
- **Refunds:** v1 supports full-order refunds only; partial refunds are deferred. Full-order refund reverses the associated financial effects via new ledger entries/debt and queues H2MP subscription deactivation/disable through recoverable DB state and external-effect reconciliation (not via an impossible transaction spanning Core/Agent/Authd).
- Gateway payment method exists only as a disabled server-side rejection path in this version; no provider credentials, callback handler, or customer UI initiation.
- **Sensitive admin financial operations** (refunds and representative withdrawals) require an **explicit second confirmation** server-side via a one-time confirmation challenge before finalization; bot UI confirmation alone is insufficient.

### 7.3 Subscription mutation transaction

For paid order, renewal, volume add-on, time add-on, or gift claim:

1. H2MP locks order/customer/user/subscription rows (PostgreSQL `SELECT ... FOR UPDATE`/advisory lock; SQLite immediate transaction serialization).
2. H2MP revalidates product/order/payment/subscription state, server prices, capacity, and idempotency.
3. H2MP performs the H2MP database subscription/user/quota mutation through transaction-aware internal services (not separate public app calls that open their own transactions).
4. H2MP posts ledger entries / settlement / outbox / audit / recoverable external-effect state in the same DB transaction.
5. Commit; then external effects (Authd state sync, Agent/Core kick, Telegram outbox delivery) are executed asynchronously/retried/reconciled. **Database transactions cannot provide atomicity across external Agent, Authd or Core operations**; these effects use durable outbox/operation records, reconciliation and compensating actions where appropriate. If external enforcement fails temporarily, the committed DB state remains authoritative and the pending external effect is retried/reconciled; financial DB effects must not be rolled back by a later external failure or duplicated by retry.

Subscription outputs are exactly:

| Output | H2MP format ID | Existing capability |
|---|---|---|
| Mihomo YAML complete | `mihomo` | Existing `clientconfig.Render` (`render.go:503-505`, `renderMihomo`) |
| Xray JSON normal | `xray` | Existing `clientconfig.Render` (`render.go:497-499`, `renderXray`) |
| sing-box JSON normal | `singbox-full` | Existing `clientconfig.Render` (`render.go:500-502`, `renderSingBoxFull`) |
| QR code | URI-derived QR | Existing `QRPNG`/`QRSVG` (`render.go:681,705`); public/authenticated QR endpoints (`handlers_subscriptions.go:336-439`) |

The bot must not add formats outside this confirmed list. H2MP's existing renderer remains the source; proposed API returns the generated bytes/QR only for the authoritative subscription and enforces eligibility (active subscription/user, not expired, no open accounting gaps, quota allowed, renderable instances/credential).

## 8. Gift lifecycle

- Gift product has permanent product ID. Claim recorded in `gift_claims` unique by `(tenant_id, customer_id, product_id)` and never deleted.
- Free gift claim creates/uses H2MP User and a gift subscription; claim history links to H2MP subscription ID without cascade deletion.
- When volume limit reached, H2MP enforcement stops access and a commerce lifecycle operation deletes the H2MP subscription record (real deletion capability; does **not** delete the H2MP User) while retaining `gift_claims` and historical snapshots.
- Deleting a gift product preserves claims; recreating same name/settings creates new product ID, so a customer may claim the new product once (and still cannot reclaim the deleted product ID).
- Deletion semantics and FK actions are defined in `02-database-and-financial-design.md` and `03-multiple-subscriptions-design.md`.

## 9. Notification architecture

Existing H2MP administrative alerts/channels/deliveries remain unchanged (`internal/app/notifications.go:58-78,348-428`; migration `0012_m13_hardening.sql:9-29`).

New separate **Commerce Notification Outbox**:

- H2MP transaction inserts outbox row for business events (order created/paid, receipt pending/approved/rejected, subscription activation/renewal/add-on, expiry/traffic thresholds, wallet/reward/commission, reseller/withdrawal, support reply).
- Unique `(tenant_id, customer_id, dedupe_key)` ensures one business notification per subscription/period/event. Threshold periods use explicit cycle keys including quota period/window anchor, top-up generation, or expiration renewal cycle: `expiry:<subscription_id>:<expiry_cycle>:3d|1d|at`, `traffic:<subscription_id>:<quota_period_key>:80|90|full`.
- **Owner-approved policy:** use H2MP authoritative `Used + Reserved` quota evaluation; schedule/calculate times in **UTC**; reset notification deduplication appropriately for new quota periods, quota top-ups and expiration renewals; stop sending notifications for deleted or revoked subscriptions. Thresholds: expiration 3 days before, 1 day before, at expiration; traffic 80%, 90%, quota exhaustion/full consumption. Each once per subscription and relevant period/cycle.
- Bot worker pulls due rows over Unix socket, sends Telegram message, reports sent/failed; temporary failures use bounded exponential backoff and dead-letter; no financial side effect is tied to sending.
- **Reliable business-event processing** is guaranteed by H2MP DB transaction + unique outbox/dedupe constraints. **Telegram delivery is at-least-once, not exactly-once**: a crash after Telegram accepts a message but before acknowledgement may cause a duplicate message on retry; that is acceptable and must not repeat financial operations.
- Support attachments (owner-approved): H2MP stores text and relevant message metadata, uses Telegram File IDs for attachments, does **not** implement permanent support-file storage in H2MP v1, never guarantees Telegram attachment permanence, and allows customers to resend unavailable attachments.

## 10. Error handling and recovery

- **Strict error contract:** internal API uses typed problem responses (reuse existing codes/format from `api/problem.go`, `domain/errors.go`); no secret/DB/internal detail in responses.
- **Idempotency:** every mutation requires client idempotency key + request fingerprint; durable business keys/constraints prevent duplicate effects even after 24h `idempotency_keys` expiry or restore. Repeated approval/callback/payment returns current state/idempotent result, never duplicate subscription/wallet/reward/commission.
- **Recovery points:**
  - H2MP unavailable/socket absent → bot retries queries/mutations with same idempotency key; shows temporary error; never locally approves payment.
  - Bot crashes before sending outbox → outbox remains pending; new worker sends.
  - Bot crashes after Telegram send before ack → outbox retried; duplicate Telegram message possible, no financial duplication.
  - H2MP crashes mid-transaction → DB rolls back all H2MP database commerce/subscription/ledger/outbox/external-effect-intent changes; no partial DB effect. External Agent/Authd/Core effects are not part of that DB transaction.
  - H2MP crashes after commit before external effects complete → durable outbox/operation state remains pending; reconciliation/retry sweeps converge Authd state and Agent/Core kicks; DB state remains authoritative. No financial effect is duplicated; external lag is reported/handled rather than claimed atomically committed.
  - External operation fails permanently → recoverable operation state remains failed/needs_reconciliation; compensating action or admin intervention is defined per operation; financial DB transaction is not silently re-run.
  - Restore → schema/integrity checks; ledger/orders/idempotency/outbox restored; bot stopped during offline restore; no financial replay because business keys remain unique.
- **Audit:** every sensitive admin/customer financial action appended to existing hash-chained `audit_events` inside the same transaction where possible; metadata sanitized by existing redactor (`app/service.go:45-130`); no token/card/receipt content in audit.

## 11. Existing H2MP capabilities reused vs new

| Capability | Reuse status | Design use |
|---|---|---|
| Envelope encryption/master key (`internal/crypto/envelope.go`, `app/service.go:408-429`) | Existing | Encrypt bot token, card numbers, any sensitive commerce fields |
| Hash-chained audit (`audit_events`, migrations 0001/0005/0012) | Existing | Append commerce/admin audit; sanitize metadata |
| Transactions (`store.WithTx`) | Existing | All commerce+subscription mutations; requires new transaction-aware helpers |
| User/subscription/quota/accounting/connection-limit services | Existing, must extend | Reuse domain/rendering/accounting; add multiple-subscription foundation |
| Subscription renderer + QR | Existing | Mihomo/Xray/sing-box full/QR outputs; no duplicate renderer |
| Backup/restore | Existing | Covers commerce tables in same DB; gift claims/wallet ledger/outbox preserved; receipt images remain in Telegram |
| Installer/helper/systemd | Existing | Extend for independent bot service and token provisioning without breaking H2MP |
| Administrative notification system | Existing | Leave unchanged; separate commerce outbox |

## 12. Architecture acceptance criteria

Before any implementation phase is marked complete, evidence must show:

1. Bot cannot influence H2MP without peer-authenticated internal API; wrong peer rejected.
2. H2MP server/panel/Core/Authd/Agent remain healthy when bot is stopped/crashing.
3. No direct bot DB/Core/helper/authd access exists in process configuration/code/tests.
4. H2MP database business state changes and outbox/ledger/order effects commit atomically in the DB transaction; external Agent/Authd/Core/Telegram effects are not claimed atomic with DB commits and are verified through outbox/recoverable operation/reconciliation tests; no Telegram/network call inside DB transaction.
5. Multiple subscriptions per H2MP User work independently end-to-end with real Authd/Core/Agent and existing legacy subscriptions remain compatible.
6. All tests listed in `07-implementation-roadmap.md` run with recorded evidence; no runtime claim is made from static reading alone.
