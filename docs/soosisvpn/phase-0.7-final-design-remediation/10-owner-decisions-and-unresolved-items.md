# 10 — Owner Decisions and Unresolved Items (Phase 0.7)

**Status:** Phase 0.7 register is authoritative over Phase 0.5/0.3 owner-decision documents. Confirmed owner decisions are not reopened. All remaining items are owner/legal production or later-phase gates unless specifically noted as retention policy.

## 1. Confirmed owner-approved business decisions (preserved, not reopened)

1. **H2MP is the sole source of truth** for users, subscriptions, credentials, quotas, usage, commerce, financial state and audit.
2. **Multiple independent subscriptions per H2MP User:** no separate H2MP User per subscription; each subscription has independent ID/auth_id, link, status, quota, expiration, connection limit and credentials; operations on one must not affect sibling subscriptions.
3. **Existing financial/product/gift/payment/wallet/commission/refund/representative rules unchanged:** loyalty 10%, referral 10%, representative 30%; floor toman; actual paid after discounts; one settlement per order incl. split payments; no rewards on top-ups/gifts; full-order refunds only v1; overpayment never auto-credited/rewarded; negative/debt settlement with append-only ledger; permanent product identity; gift subscription deletion preserving user/claims; exact output formats `mihomo`/`xray`/`singbox-full`/QR; volume/time add-ons atomic/subscription-isolated; support attachments via Telegram File IDs only; no discounts/coupons v1.
4. **Two-step confirmation for sensitive financial/irreversible operations:** Bot may initiate, final confirmation only via authenticated H2MP web panel (or optional independent channel with same binding); one-time bound token; bot alone cannot finalize; refunds/withdrawals/overpayments/payment decisions/wallet adjustments/sensitive subscription mutations covered.
5. **Controlled `h2mp-bot` service restart for v1 token rotation:** drain, process exit/restart via systemd, no hot reload; previous valid token available for explicit rollback until new token healthy; no ambiguous active state.
6. **Dedicated Unix Domain Socket + Peer Credentials:** no new public port; bot has no DB/Core/Helper/Authd access; narrowly scoped internal API.
7. **Independent, unprivileged Bot service:** `h2mp-bot` system user/group, hardening, no capabilities, no direct access to other sockets.
8. **Internet payment gateway disabled in v1:** card-to-card/wallet only; future gateway details deferred (`OD-09`).
9. **Receipt images remain in Telegram, never stored permanently in H2MP:** one private admin group; H2MP stores metadata/associations/submitter/review status; replacements preserved; one final decision per payment; no image binary.
10. **Existing H2MP administrative notification system remains unchanged;** customer Telegram notifications use separate Commerce Notification Outbox with retry/dedupe/lease; no exactly-once Telegram claim; authoritative Used+Reserved evaluation.
11. **Legacy user-bound credentials preserved**; new subscriptions get subscription-bound credentials; no automatic conversion/revocation.
12. **DB transactions atomic only for H2MP DB state;** external Authd/Agent/Core/Telegram effects use transactional outbox, recoverable states, idempotency, reconciliation and compensation.
13. **Receipt/support attachment architecture unchanged by retention correction:** support text/metadata and Telegram File IDs in H2MP, no permanent file storage; receipt/payment metadata retained per default; no change to what is stored; only the erroneous seven-day deletion policy is withdrawn.

## 2. Retention correction — ownership and status

- **Withdrawn:** seven-day application-data retention policy (support conversations/messages/attachment metadata/File IDs, processed updates, notifications/outbox payloads/attempts, idempotency rows, bot state, etc.).
- **Reason:** introduced by assistant misunderstanding; **never owner-approved**.
- **Safe default now:** **retain** all records; no automatic deletion, sweep, backup scrub, or post-restore purge; no invented retention period. Security cleanup of confirmation token hashes/encrypted card secrets at terminal/expiry remains a security requirement, not a retention schedule.
- **Financial/security/audit records:** retained; no deletion proposed without an approved requirement.
- **Support/receipt architecture:** unchanged.
- **Owner decision:** `OD-14` below must be answered before any non-financial data deletion/scrub policy is implemented.

## 3. Remaining owner/legal decisions (unresolved; no invented answers)

| ID | Decision needed | Why owner/legal | Safe default/current design | Blocking scope |
|---|---|---|---|---|
| OD-01 | Legal retention periods/legal holds for financial, order, payment, receipt metadata, ledger, refund/withdrawal, audit, security records | Accounting/tax/consumer/legal periods not provided; must not invent | Retain financial/security/audit records per existing H2MP audit retention configuration (365/730-day tombstones unchanged) and applicable law; no deletion imposed | Production legal compliance sign-off; not design implementation |
| OD-02 | Closed-account/customer PII erasure vs financial/audit retention and data-subject deletion rules | Privacy/consumer law and retention conflict not specified | Retain minimal account/financial identity needed for integrity; do not delete financial/audit records; route deletion requests to legal review; owner/legal sets policy | Production privacy compliance |
| OD-03 | Backup/archive/WAL/PITR retention, encryption, and archive acceptance after withdrawal of scrub policy | Backups now full-fidelity; WAL/PITR/archives retain data until operator policy; legal/owner required | Full consistent encrypted backups with integrity verification; no scrub/scratch DB/`--allow-unscrubbed`/post-restore purge; operator encryption/retention; safe default retain | Production backup/DR policy |
| OD-09 | Add-on package pricing/list and future online gateway provider/callback details | Deferred business details; gateway disabled v1 | v1 supports card-to-card/wallet only; add-ons are ordinary commerce products server-priced; details before later commercial phase | Later Phase 3/4/future gateway |
| OD-10 | Bot-process residual trust acceptance and security review/penetration/monitoring policy | Peer socket authenticates bot process not human Telegram click; all admin mutations web-confirmed, card/confirmation separated, rate/audit controls; compromised bot can still relay customer operations/read authorized delivery data | Accept residual risk with least privilege/isolation/rate limits/audit/alerting/secret encryption; security review/penetration before production; rotate bot token on suspicion | Production security sign-off |
| OD-11 | journald/operational log retention policy | OS logs outside H2MP DB; safe metadata may remain; legal/privacy determination | Application logs only safe IDs/errors, never support text/File IDs/card/token; no bodies; owner/legal sets journald retention/rotation | Production privacy/ops policy |
| OD-12 | Telegram-side receipt/support retention/deletion obligations; whether receipt `telegram_file_id`/caption/source IDs should be redacted after review | H2MP cannot delete Telegram copies/File IDs; receipt metadata retention vs privacy deletion policy | Never store image binaries; retain receipt/payment metadata incl Telegram references as financial records per default; support metadata retained (no 7-day deletion); owner/legal may require redaction of Telegram reference columns | Production privacy/legal policy |
| OD-13 | Whether overpayment resolution may ever use `manual_wallet_adjustment` (explicit web-confirmed audited admin credit) or only `no_credit_writeoff`/`external_refund` | Approved policy says never auto-credit/reward; does not explicitly permit manual credit | Safe default `no_credit_writeoff` for UI/default; schema supports manual adjustment only via explicit web-confirmed/step-up/audited adjustment with no rewards/auto credit; if owner disallows, disable enum value/UI | Commerce policy before Phase 3/4 UI; not design blocker |
| OD-14 | **Retention/deletion policy for non-financial application data** (support conversations/messages/attachment metadata/File IDs, processed Telegram updates, notification/outbox payloads/attempts, idempotency response rows, bot non-authoritative state, logs/backups interplay) | Seven-day policy was never approved; no legal/operational period supplied; must not invent deletion rules or delete financial/security/audit records | **Retain all data**; no automatic deletion/sweep/scrub/post-restore purge; no retention period; wait for owner/legal approved schedule and scope; any future policy must preserve financial/security/audit records and receipt/support architecture | Any deletion/scrub implementation; production privacy/storage policy; not a design blocker for Phase 1 foundation if no deletion implemented |

## 4. Decisions resolved by earlier defaults (not reopened)

- Independent confirmation channel: v1 minimum authenticated web-panel challenge+confirm; optional non-web independent channel with same binding/token model.
- Pending enforcement delivery policy (`service_status=pending_activation` / honest pending notice; no false active from paid).
- Legacy credentials preserved; new subscriptions subscription-bound.
- Operation/lease/confirmation defaults retained from Phase 0.5 except no seven-day deletion (e.g., challenge TTL 300s, operation pending TTL 24h status expiry, outbox/notification lease 60s/backoff/max attempts 8; these are ETA/retry/security statuses, not data deletion schedules; records are retained after status expiry).
- All mutating admin bot operations require web confirmation (`admin_action` or specific sensitive op).
- Historical usage attribution default maps legacy user history to active subscription (migration consequence documented; no deletion).
- Both credential kinds supported via v2 `credentials` array.
- Product `settings` closed `{}` in v1; product snapshot typed.
- Quota migration preserves both user and access-profile quotas via `origin_key`; no precedence/drop.
- Protocol negotiation via v1-safe headers; no old-component JSON incompatibility.
- Token activation: `pending_activation` never serves token; `disabled` state exists; controlled restart/drain exact.
- Retention correction: no seven-day policy; safe default retain.

## 5. Statement on unresolved contradictions

No unresolved design contradiction remains in Phase 0.7 normative documents. All remaining items are deliberate owner/legal decisions above; historical audit reports were not rewritten. The only unresolved policy area is retention/deletion (`OD-14`) which is explicitly left to owner and imposes no default deletion.
