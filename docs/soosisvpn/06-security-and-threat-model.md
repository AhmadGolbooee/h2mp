# 06 — Security Assessment and Threat Model (Phase 0.1)

**Status:** Proposed controls and required security tests. No security control described as implemented unless it already exists in H2MP and is cited. Existing tests were not executed in Phase 0/0.1; runtime security remains **NOT VERIFIED**.

## 1. Trust boundaries and assets

### Assets

- Telegram bot token; H2MP master key and encrypted secrets (bot token, card numbers, subscription/client credentials).
- Financial records: orders, payments/settlements, wallets, ledger, rewards/commissions, refunds/debt, withdrawals.
- H2MP subscription tokens/links/configs/QR; client credentials; connection/quota state.
- Telegram admin IDs; customer identities/profile; support messages; receipt association metadata.
- H2MP admin sessions/API keys; Agent mTLS keys; helper socket/root boundary; Authd snapshots/keys.
- Backups and restore path.

### Trust boundaries

1. **Telegram ↔ bot:** Telegram updates are delivered to bot over TLS using bot token; Telegram user IDs in updates are asserted by Telegram. Bot must treat all message/callback text/data as untrusted.
2. **Bot ↔ H2MP:** dedicated Unix socket with peer credentials. Bot process is trusted transport but has narrow API; H2MP independently authorizes every customer/admin operation. A compromised bot process can attempt requests as any Telegram ID because it relays updates; this is a residual trust-boundary risk (see §2.1).
3. **H2MP internal components:** server/Agent/Authd/Helper existing boundaries; bot must have no access to Agent/Authd/Helper sockets, Core files, or DB.
4. **External side effects:** Telegram APIs, future payment gateway (disabled), configured private admin Telegram group history for receipts, Telegram File IDs for support attachments.

## 2. Threat analysis and mitigations

### 2.1 Telegram identity spoofing, callback manipulation, compromised bot

| Threat | Mitigation | Residual / verification |
|---|---|---|
| User crafts callback data pretending another customer/admin/price | Callback payload contains only opaque IDs/selections; server resolves actor from `telegram_id` supplied from Telegram update and verifies customer/admin in H2MP DB; server recomputes price/rewards/ownership; never trust `is_admin`, amount, discount, subscription status from callback | Tests for forged callback fields, cross-customer IDs, non-admin admin operations |
| Admin UI-only authorization bypass | Every sensitive admin operation independently rechecks `telegram_admins.enabled=true` server-side; bot UI check is convenience only | Integration tests calling internal API directly with non-admin IDs |
| Admin Telegram ID guessed/known | Numeric IDs are not secrets; server list controls authorization; bot process compromise remains trust issue; rate limit/admin action audit. **Owner decision:** all registered admins initially equal management permissions (no granular roles in v1); refunds and representative withdrawals require an explicit server-issued one-time second-confirmation challenge before finalization; token/admin-list management stays in H2MP web panel. | Threat-model review; audit/anomaly/confirmation tests |
| Bot process compromised | Bot has no DB/Core/Helper/Authd access; dedicated user/unit hardening; narrow socket API; server-side auth/admin checks; outbound Telegram only; no admin API key; token encrypted and only delivered over peer-auth socket; audit actions | Residual: compromised bot can use its token and relaying capability to attempt requests as known Telegram IDs it observes; minimize privileges, isolate service, rotate bot token, monitor audit. Document accepted risk / consider step-up mechanism for high-value admin actions |
| Telegram update replay/duplicate | `processed_telegram_updates` unique `(tenant_id,update_id)`; business idempotency keys; state transitions | Crash/replay tests |
| Callback data tampering/receipt ID guessing | Opaque random receipt/order/subscription IDs; server ownership check; caption token random, hashed/stored; no sequential IDs | Guess/cross-customer tests |

### 2.2 Administrator authorization and audit

- `telegram_admins` managed only via H2MP web panel using existing administrator session/RBAC/step-up for sensitive endpoints; bot cannot modify its own admin list.
- Every bot admin mutation calls H2MP internal API with `admin_telegram_id`; server verifies enabled row and operation permission; disabled/deleted admin denied immediately (DB lookup, no long-lived cache).
- Sensitive actions audited into existing append-only `audit_events` inside transaction where possible; metadata includes verified `telegram_admin_id`, action, topic/result, request ID; no secrets/card/receipt content.
- Existing audit chain hash/sequence verification (`0005`, `app/service.go`) remains authoritative; commerce financial ledger permanent even if audit retention prunes older events.
- Bot admin management and commerce settings web-panel endpoints use existing CSRF/Origin/RBAC protections.

### 2.3 Internal socket and service isolation

| Control | Design |
|---|---|
| Socket path/perms | `/run/h2mp-bot/control.sock`, `0660 h2mp:h2mp-bot`; dir `0750 h2mp:h2mp-bot`; no network port |
| Peer auth | `SO_PEERCRED` UID/GID allowlist; reject missing/mismatched peer before handler |
| Least privilege | Narrow operation allowlist; no generic SQL/command/file/systemd/helper operations; customer/admin scope enforced per call |
| Service harden | `NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`, no capabilities, `RestrictAddressFamilies`, read/write only non-authoritative bot state |
| Isolation from H2MP sockets | Bot not in `h2mp` group and no access to `/run/h2mp/agent.sock` or `/run/h2mp/authd.sock`; separate runtime dir |
| Failure isolation | H2MP server doesn't require bot; bot crash/CPU/network abuse cannot stop panel/Core/Authd/Agent |
| Test scenarios | Wrong UID/GID denied; socket perms verified; bot cannot connect to helper/authd/agent/DB; kill/restart/hang bot leaves H2MP health/Core intact |

### 2.4 Secret handling (bot token, master key, credentials)

- Token collected by installer via secret FD/TTY/env-name (never argv/ordinary config/log/wizard-state); validated via `getMe`; stored encrypted under H2MP master key with record-bound AAD; backup contains ciphertext only. **Owner-approved installation policy:** Telegram unavailability never blocks H2MP core installation; H2MP may install without activating bot; unvalidated token never marked valid; provisioning retryable; validation/activation/token replacement remain available via H2MP web panel.
- Runtime token fetch over peer-auth socket into bot memory; no persistence/logging; no token in error messages.
- Web panel token change requires authorized H2MP admin + step-up as appropriate, validates `getMe`, re-encrypts/replaces, audits without value; old token revoked by operator/Telegram if compromised.
- Existing H2MP master key custody (`/var/lib/h2mp/master.key` 0600, separate from backups), envelope encryption/rewrap (`internal/crypto`, `app/service.go:408-429`, `rotate-key`) reused; token ciphertext must be included in master-key rotation rewrap (add field to rotation coverage and test).
- Never log/return: H2MP admin password/session/API keys, subscription/client secrets, card numbers, receipt images/metadata beyond authorized admins, Telegram token.
- Tests: secret scans over logs/audit metadata/errors/state/config/argv; grep repository test constraints; master-key rotation decrypts token correctly.

### 2.5 Payment and receipt manipulation

| Threat | Mitigation |
|---|---|
| Client changes order price/amount/quantity | Server computes from active product and immutable snapshot; client amount is only a requested payment amount bounded by remaining order amount; server rejects mismatch/overpay |
| Fake/edited receipt image or receipt association | Bot forwards image to **one configured private Telegram group shared by all bot admins**; H2MP stores relevant chat IDs/message IDs/association/submitter/review status; admin reviews in Telegram and finalizes via server-verified admin command/receipt ID; customer cannot mark paid; reject/approve state locked; audit |
| Duplicate/simultaneous approval/receipt decision | `payment_decisions UNIQUE(payment_id)` = one final approval/rejection per payment; server locks payment/order/receipt rows, idempotency key + state guard; duplicate returns existing/conflict; no double credit/fulfillment/reward |
| Receipt message forwarded/copied/deleted/unavailable | Receipt ID/caption token authoritative, not message ID alone; store all known chat/message IDs and **all previous replacement receipt records without overwriting**; if unavailable mark unavailable and allow customer replacement receipt (new row) while no final decision; do not claim Telegram permanence |
| Receipt screenshots stored in H2MP | Prohibited: no image BLOB/file path in H2MP DB/filesystem; only metadata; image remains in configured private admin Telegram group (Telegram retention caveat) |
| Over/under payment; split payment manipulation | Payments linked to order; **approval exceeding remaining order amount rejected**; overpayment case requires explicit admin review/resolution and **never auto-credits wallet or generates rewards/commissions**; no reward until full settlement; split components don't duplicate settlement |
| Wallet/top-up manipulation | Top-up approval admin-only, exact payment amount, topup no rewards, wallet ledger idempotency/append-only, server-side balance/locks |
| Gateway bypass | Gateway method hard-rejected server-side; no provider credentials/callback route; UI hides option; tests attempt direct gateway initiation |

### 2.6 Financial replay, duplicate operations and race conditions

| Threat | Mitigation |
|---|---|
| Duplicate payment approval/webhook retry | Durable idempotency keys + state guards + `order_settlements`/`order_fulfillments` unique + ledger unique keys; no reliance on 24h middleware alone |
| Duplicate loyalty/referral/commission on split payments/retries | Calculation once at `order_settlements`; ledger unique per settlement/beneficiary/type |
| Concurrent wallet debit/withdrawals | PostgreSQL advisory/row locks + conditional balance update + transaction; SQLite immediate serialization; retry policy; overdraft checked in tx |
| Concurrent renewal/add-on vs usage/expiry | Lock subscription/quota rows; atomic DB delta/time update; sweep sync/locks; tests for lost updates. External Authd/Agent/Core effects are durable outbox/operation state and reconciled/retried, not claimed atomic with DB commit |
| External effect failure/lag after DB commit | Durable `external_effect_outbox`/operation state records intent; worker retries/reconciles Authd state and Agent/Core kicks; permanent failure requires compensating/operator resolution; DB financial state never silently rolled back or duplicated by retry |
| Refund/negative balance double reversal | Unique refund idempotency + reversal link `(refund_id, original_entry_id)` + cumulative cap; append-only ledger; explicit debt; tests for duplicate approval/crash |
| Gift claim race | Unique `(customer, product)` insert + transaction; deletion preserves claim; concurrent claims one wins |
| Attribution reassignment race | Insert-only unique `(customer)`; first valid wins; no update endpoint; concurrency test |
| Notification retry repeating financial effect | Notification send path has no financial mutation; outbox dedupe; at-least-once Telegram only |
| Restore replay | DB restore preserves unique constraints/ledger; bot stopped during restore; post-restore reconciliation/idempotency tests |

### 2.7 SQL injection and input validation

- All DB access through parameterized H2MP store repositories; never string-concatenate user input into SQL; new commerce repositories mirrored in `store/sqlite`/`store/postgres` with tenant-scoped queries.
- Strict JSON decoding, duplicate/unknown field rejection, bounded body sizes, bounded string lengths/collections, closed enums/state transitions, UUIDv7 validation, integer overflow checks for amounts/bytes.
- No arbitrary file paths, URLs, shell commands, systemd units, SQL, or helper RPC in bot API.
- Existing API security headers/CSRF/Origin/RBAC/rate limits reused for web panel; internal socket not exposed to browser/session.

### 2.8 Personal, bank and receipt data

- Card number encrypted at rest with envelope encryption/record-bound AAD; display masked (`last4`) except authorized admin review; never logs/audit metadata.
- Reseller identity data/support messages minimize collection; access only to authorized admin/customer. **Owner-approved support attachments:** H2MP stores support text and relevant metadata and uses Telegram File IDs; no permanent support-file storage in H2MP v1; never guarantee Telegram attachment availability; customer may resend unavailable attachment. Retention/erasure duration for closed accounts remains an open policy item.
- Receipt images remain in the configured private admin Telegram group (third-party retention); H2MP stores only association metadata and all receipt submission records; admins must handle group exports/retention appropriately; no claim of erasure from Telegram.
- Cross-customer isolation tests for every customer API; cross-tenant isolation tests.

### 2.9 Log redaction

- Existing H2MP logger redacts password/secret/token/API key/authorization patterns (`internal/logging/logging.go`, `internal/config/config.go:124-143`) and API path redacts subscription tokens (`api/handler.go:508-518`); audit metadata sanitizer (`app/service.go:45-130`) reused.
- Bot and internal API must never log request/response bodies containing token, cards, receipts, subscription tokens/config/QR, client credentials; log IDs/status/reason only. Add explicit redaction for Telegram token format, card numbers, deep-link tokens where needed.
- Tests scan logs/audit/errors for canary secrets.

### 2.10 Rate limiting and abuse

- Existing H2MP public subscription/login/TOTP rate limits exist (`api/handler.go`); add bot/internal API per-customer/admin/operation rate limits and bounded pending order/receipt/topup/support/application counts to prevent spam/abuse.
- Telegram update processing dedupe (`processed_telegram_updates`); reject malformed/burst admin commands; bounded receipt submissions; block accounts don't bypass admin review.
- Ensure rate-limit failures return safe errors and do not affect H2MP core services.

### 2.11 Backup and restore integrity

- Existing H2MP backup encryption: AES-256-GCM, master-key/recovery-key modes, checksum/integrity/schema verification; master key separate (`backup/archive.go`, `app/backup.go`, `docs/backup-and-recovery.md`).
- Commerce data in same DB automatically covered; token/receipt records/metadata (all replacements)/support text metadata/card ciphertext/overpayment/confirmation state/external-effect outbox covered; receipt images and support attachments are not in H2MP backup (stored in Telegram; metadata/File IDs only; availability not guaranteed; clearly documented).
- Restore verifies schema/integrity/version compatibility; offline restore requires services stopped (extend to bot); no live cutover claim; preserve previous DB; restore requires original master key to decrypt secrets.
- Post-restore: ledger reconciliation; idempotency/claims/outbox preserved; no financial replay; bot starts only after H2MP health; pending outbox may deliver duplicate Telegram messages (acceptable) but no duplicate financial effect.
- PostgreSQL backup/restore/PITR operational scripts existing (`scripts/pg-backup.sh`); extend verification for commerce tables/migrations; master key custody remains separate.

## 3. Required security test scenarios (acceptance)

1. Peercred wrong UID/GID, socket perms, direct TCP attempt fails; bot cannot connect to helper/authd/agent/DB paths.
2. Client callback/admin field tampering, forged `telegram_id`/`admin_telegram_id`, disabled admin immediate rejection.
3. Cross-customer/cross-tenant access to orders/subscriptions/receipts/wallets/support denied without existence oracle.
4. Server-side price/reward enforcement (discount/coupon rejected/absent in v1); gateway initiation rejected; receipt approval cannot be triggered by customer; receipt destination is configured private admin group; replacement receipt rows preserved; one final decision per payment; overpayment case never auto-credits wallet/rewards.
5. Duplicate/simultaneous approval/payment callback/idempotency key: exactly one settlement, subscription effect, reward/commission, withdrawal reserve/release/refund; explicit second confirmation required for refund/withdrawal finalization and one-time challenge replay rejected.
6. Concurrent wallet debit/withdraw/refund/add-on vs usage; no lost update/overdraft/negative except explicit debt; ledger sum equals wallet balance; external Agent/Authd/Core effects reconciled/retried without duplicate financial effects.
7. Gift claim concurrent/second claim after deletion rejected while claim persists; deleting gift subscription keeps user/sibling subscriptions/usage/claim history.
8. Multiple subscriptions per user: independent auth/quota/expiry/connection/usage/kick; one sub expiry/quota exhaustion does not affect sibling; old legacy subscription links still work.
9. Bot stopped/crashed/hung: H2MP panel/API/Authd/Agent/Core health unaffected; H2MP restart makes bot retry safely without fake state.
10. Secret canary scans: bot token never in logs/argv/config/wizard-state/errors/plaintext DB; card/receipt/subscription credentials redacted; audit metadata sanitized.
11. Backup/restore/PITR: encrypted token/ledger/claims/receipt records/confirmation state restored, master key required, no duplicate financial effects; reconciliation passes; unavailable receipt metadata handled honestly; support attachments File ID metadata only.
12. Installation with Telegram unavailable/token invalid: H2MP core installs and runs; bot unactivated; token never marked valid; provisioning retry; web-panel validation/activation/token replacement.
13. Rate-limit/spam/oversized/deeply nested/malformed JSON/SQL injection payload tests; no panic/secret leak.
