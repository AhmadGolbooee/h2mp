# 09 — Owner Decisions and Phase 0.1 Closure

**Status:** Phase 0.1 documentation finalized after owner review. Documentation/design only. No code, migration, runtime configuration, service, dependency, production data or infrastructure was changed or deployed. No tests were executed. **Phase 1 has not been authorized or started.**

## 1. Newly approved owner decisions

### 1.1 Refunds and overpayments
- Version 1 supports **full-order refunds only**.
- Partial refunds are deferred to a future version.
- Payment approval exceeding the remaining order amount must be **rejected**.
- Overpayments require **explicit administrative review and resolution**.
- Overpayments must **never** be automatically credited to a wallet or generate rewards or commissions.

### 1.2 Discounts and coupons
- No discount or coupon functionality will be implemented in the current version.
- Keep discount-related order fields for future compatibility.
- Discount amounts remain zero in version 1.
- Existing financial calculation rule remains based on the actual amount paid after discounts.

### 1.3 Card-to-card payment receipts
- Use **one configured private Telegram group shared by all bot administrators** as the receipt destination.
- Store relevant Telegram chat IDs, message IDs, receipt associations, submitter information and review status in H2MP.
- Never store payment receipt images in the H2MP database or local filesystem.
- Allow customers to submit replacement receipts if the original becomes unavailable.
- Preserve all previous receipt records and metadata; new submissions must not overwrite previous records.
- Each payment must have only one final approval/rejection decision.
- Enforce concurrency-safe server-side protection against simultaneous or duplicate administrative decisions.

### 1.4 Notifications
- Existing approved thresholds remain: expiration at 3 days before, 1 day before, and at expiration; traffic at 80%, 90%, and quota exhaustion.
- Use H2MP's authoritative `Used + Reserved` quota evaluation.
- Use UTC for notification scheduling and time calculations.
- Reset notification deduplication appropriately for new quota periods, quota top-ups, and expiration renewals.
- Stop sending notifications for deleted or revoked subscriptions.

### 1.5 Support attachments
- Store support message text and relevant message metadata in H2MP.
- Use Telegram File IDs for attachments.
- Do not implement permanent support-file storage in H2MP for version 1.
- Never guarantee that Telegram attachments will remain permanently available.
- Allow customers to resend unavailable attachments.

### 1.6 Telegram administrator permissions
- Telegram bot administrators remain independent of H2MP web-panel administrators.
- All registered Telegram administrators initially have the same management permissions.
- Do not introduce a granular role system in the current version.
- Sensitive financial operations, including refunds and representative withdrawals, require an explicit second confirmation before finalization.
- Bot token management and Telegram administrator-list management remain available through the H2MP web panel.
- Enforce authorization server-side and audit all sensitive operations.

### 1.7 Telegram unavailability during installation
- Telegram unavailability must never prevent installation of the H2MP core platform.
- Allow H2MP to be installed without activating the Telegram bot.
- Never mark an unvalidated bot token as valid.
- Bot provisioning must remain retryable.
- Allow subsequent token validation and bot activation through the H2MP web panel.
- Allow token replacement through the web panel.

## 2. Traceability to Open Issues references

| Owner decision | Open issue reference | Status after finalization |
|---|---|---|
| Full-order refunds only / partial deferred / overpayment rejection/review/no auto-credit/reward | `08-open-issues-and-risks.md` D-1, D-2, §1 items 1.1, 2.7, 2.9 | Business policy **RESOLVED**; implementation/concurrency/evidence **OPEN** |
| No discounts/coupons v1; keep fields; discount zero; base rule unchanged | `08-open-issues-and-risks.md` D-3, §1 item 1.2 | Business policy **RESOLVED**; validation tests **OPEN** |
| Receipt private admin group; preserve replacement records/metadata; no image storage; one final decision | `08-open-issues-and-risks.md` D-4, D-5, §1 item 1.3, 2.8 | Business policy **RESOLVED**; Telegram/concurrency verification **OPEN** |
| Notifications Used+Reserved, UTC, reset dedupe, stop deleted/revoked, thresholds | `08-open-issues-and-risks.md` D-6, §1 item 1.4, 2.10 | Business policy **RESOLVED**; integration/worker/boundary evidence **OPEN** |
| Support text/metadata + Telegram File IDs; no permanent H2MP files; no availability guarantee; resend | `08-open-issues-and-risks.md` D-7, §1 item 1.5, 2.11 | Business policy **RESOLVED**; Telegram File ID verification **OPEN** |
| Equal initial admin permissions; no granular roles v1; second confirmation for refunds/withdrawals; web-panel token/admin-list management; server-side auth/audit | `08-open-issues-and-risks.md` D-8, §1 item 1.6, 2.9, 2.13 | Business policy **RESOLVED**; challenge implementation/security tests **OPEN** |
| Telegram unavailability does not block H2MP install; install without bot; unvalidated token never valid; retryable; web-panel validation/activation/token replacement | `08-open-issues-and-risks.md` D-9, §1 item 2.12 | Business policy **RESOLVED**; installer/web-panel/mock tests **OPEN** |

## 3. Previously approved decisions that remain relevant

The following owner-approved decisions from the previous Phase 0.1 baseline remain in force and are not reopened:

1. **Financial calculations:** loyalty 10%, referral 10%, representative 30%; base = actual paid amount after discounts; floor to whole toman; wallet top-ups and free gifts earn no rewards/commissions; financial calculation once per eligible order settlement including split payments.
2. **Reward precedence:** representative-attributed customer gets 30% representative commission and no referral reward; customer loyalty 10% remains separate; referred customer gets 10% referral + 10% loyalty; unattributed gets only 10% loyalty; one reward/commission per event/settlement.
3. **Refund/debt:** negative balances or auditable debt allowed when rewards/commissions were spent; future credits settle debt first for customer and representative wallets; historical ledger entries never erased/rewritten; corrections/reversals auditable and idempotent.
4. **Gift lifecycle:** real H2MP subscription deletion on gift volume exhaustion; H2MP User not deleted; claim history preserved permanently; product permanent identity; deleted product claims preserved; recreated product new identity claimable once by previous claimant.
5. **Multiple subscriptions per H2MP User:** one User owns multiple independent subscriptions; no separate H2MP User per subscription; each has independent link/status/quota/expiry/connection limit; changes isolated; existing users/subscriptions remain compatible through migration (verification required).
6. **Customer outputs:** exactly complete Mihomo YAML (`mihomo`), normal Xray JSON (`xray`), normal sing-box JSON (`singbox-full`), and QR Code; no other formats unless authorized; reuse H2MP generation capabilities.
7. **Renewal/add-ons:** volume-limited additional volume increases remaining quota preserving link; unlimited additional time extends expiration preserving link; atomic, concurrency-safe, subscription-isolated.
8. **Bot/H2MP boundary:** same VPS; dedicated Unix Domain Socket with Peer Credentials; no new public network port; bot no direct DB/Core/Helper/Authd access; narrowly scoped internal API explicit permissions.
9. **Bot token (previous baseline):** obtained by installer, encrypted via existing H2MP Secret Store, web-panel rotation, Telegram `getMe` validation, never exposed in logs/argv/ordinary config/errors; secure provisioning/runtime retrieval.
10. **Multi-tenancy:** initial version default H2MP tenant only; tenant-scoped schema for future feasibility; no multiple storefronts/tenant management in this version.
11. **Notifications architecture:** existing H2MP administrative notification system unchanged; separate Commerce Notification Outbox with retry/dedupe; distinguish reliable business-event processing from Telegram delivery guarantees; no exactly-once Telegram delivery claim.
12. **Atomicity boundary:** H2MP database transactions are atomic only for H2MP database state; Agent/Authd/Core/Telegram external effects cannot be atomic with DB commits and require transactional outbox/recoverable operation state, reconciliation and compensating actions.

## 4. Remaining technical risks and verification requirements

All are detailed in `08-open-issues-and-risks.md`. Summary:

- Authd/Agent v2 protocol compatibility for multiple subscriptions across local/remote nodes (snapshot v2, AuthID attribution, capability gating, rollout/rollback).
- Legacy migration mapping for credentials, per-subscription quotas, usage attribution, user status/expiry; preserving existing credentials/client links/usage/quota/expiry through migration must be proven, not assumed.
- Subscription deletion FK/history/API semantics and external kick/Authd reconciliation.
- Transaction-aware H2MP internal service helpers for atomic H2MP DB settlement; no claimed atomicity across external Agent/Authd/Core/Telegram.
- External-effect outbox/operation state/reconciliation implementation and failure tests.
- Financial settlement/refund/overpayment/negative-debt implementation correctness and concurrency/reconciliation tests.
- Receipt Telegram private admin group forwarding/copy/message ID/unavailability behavior and concurrency-safe one-final-decision tests.
- Second-confirmation challenge implementation/security/replay tests.
- Notification Used+Reserved/UTC/reset/stop implementation and worker retry tests.
- Support Telegram File ID behavior, no permanent storage, resend tests.
- Installer/web-panel token validation with Telegram unavailable, activation/retry/replacement tests.
- Master-key rotation coverage for new encrypted secrets/card data.
- SQLite/PostgreSQL schema rebuild/parity/grants/migration/backup/restore tests.
- Baseline H2MP tests not run in Phase 0/0.1; remote node/PostgreSQL production-profile verification.
- Exact API path/permission/protocol naming freeze before coding.
- Deferred: future gateway provider/callback details; pricing/add-on package list.

## 5. Implementation blockers and phase-specific acceptance gates

### Phase 1 entry/acceptance gates (before implementation is considered ready)
- Owner approval to begin Phase 1 (not yet granted).
- Baseline H2MP test execution/evidence on appropriate Linux/WSL/CI environment.
- Frozen internal API/socket contract and Phase 1A multiple-subscription migration/design decisions for legacy status/expiry/quota/credential mapping.
- Authd/Agent v2 compatibility/rollout plan verified sufficiently for local and target deployment.
- Transaction-aware H2MP DB helper design and external-effect outbox/reconciliation design accepted.
- Master-key rotation coverage plan for new secrets.
- No code/migration changes may be made before those gates and authorization.

### Phase-specific gates
- **Phase 1A (H2MP multi-subscription foundation):** migration/backfill/rollback + real Core/Authd/Agent multi-sub isolation + existing client link/credential compatibility evidence.
- **Phase 1B/8 (bot runtime/installer):** Telegram-unavailable install/retry/web-panel validation/activation/token replacement; independent bot failure isolation; backup/restore; token secrecy/redaction; socket permissions/peer auth.
- **Phase 2 (products/orders/gifts):** one subscription effect per paid order; gift deletion claim retention/recreated product claim; exact outputs/QR real client validation; external-effect reconciliation.
- **Phase 3 (payments/receipts/overpayments):** split payment settlement once; approval > remaining rejected; overpayment review/no auto credit/reward; receipt group/replacement record preservation/one final decision concurrency tests; no image storage.
- **Phase 4 (wallets/loyalty/refunds):** floor 10%/30% rules; wallet/ledger reconciliation; full-order-only refund; negative/debt settlement; second confirmation; no duplicate reward/commission; DB vs external effect reconciliation.
- **Phase 5 (referral/reseller/withdrawals):** permanent first attribution; precedence; separate reseller wallet; withdrawal reserve/release/paid idempotency; second confirmation.
- **Phase 6 (add-ons/notifications/support):** atomic isolated add-ons preserving link; notification Used+Reserved/UTC/reset/stop; support File ID/no permanent storage/resend.
- **Phase 7 (admin panel/web):** equal initial admin permission model/no granular roles; server-side authorization/audit; second confirmation; web-panel token/admin-list management.
- **Phase 9 (validation):** independent end-to-end evidence with real Telegram test bot, disposable VPS, real Core/Authd/Agent, SQLite/PostgreSQL, install/reinstall/upgrade/reboot/backup/restore/concurrency/failure drills.

## 6. Required evidence before Phase 1 can be considered ready

- Recorded baseline test results (or explicit NOT VERIFIED/BLOCKED status with reasons) — no fabricated PASS.
- Approved/frozen Phase 0.1 design decisions and API/socket contract version.
- Documented migration/backfill/rollback plan for multiple subscriptions including legacy credential/link/usage/quota/expiry preservation and verification criteria.
- Authd/Agent protocol capability/rollout compatibility plan with test plan.
- External-effect outbox/reconciliation design accepted with failure-injection test plan.
- Master-key rotation and secret coverage plan accepted.
- Owner explicit authorization to start Phase 1 (not yet given).
- No production compatibility or runtime success claim without actual evidence.

## 7. Closure statement

Phase 0.1 documentation is **complete for the approved scope** and has been updated for consistency with all owner-approved decisions. **Phase 1 has not been authorized or started.** No application source, database migration, dependency, runtime configuration, service or production data/infrastructure was modified. Stop after Phase 0.1 and wait for explicit owner authorization before implementing anything.
