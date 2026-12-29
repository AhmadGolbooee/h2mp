# SoosisVpn — Phase 0.1 Technical Design Set

**Status:** Phase 0.1 design/documentation only.  
**Implementation status:** No Phase 1 work has started. No application code, migrations, runtime configuration, or services were changed.

This directory contains the implementation-ready design set derived from:

- `SoosisVpn-H2MP-Project-Blueprint.md` (authoritative functional blueprint, updated with the Phase 0.1 owner decisions)
- the Phase 0 technical audit (read-only inspection of the existing H2MP repository; the requested separate `SoosisVpn-H2MP-Phase0-Technical-Audit.md` file was not present in the repository, so the Phase 0 report content from the preceding design discussion and direct source inspection were used)
- the existing H2MP architecture and implementation (`implementation/`)

## Phase 0.2 review and Phase 0.3/0.4/0.5/0.6/0.7 authority note

- **Phase 0.2 review:** independent readiness review under [`phase-0.2-review/`](phase-0.2-review/README.md) concluded **Overall NOT READY** with six critical design blockers. Those historical review documents are preserved unchanged.
- **Phase 0.3 design corrections:** normative corrections, new owner decisions, retention policy and acceptance matrix are under [`phase-0.3-design-corrections/`](phase-0.3-design-corrections/README.md). For any conflict in the areas they specify, the Phase 0.3 corrections are authoritative over older Phase 0.1/0.2 descriptions; see the conflict authority map in that directory's README. They remain **Specified / Not implemented / Not tested / Not runtime verified**.
- **Phase 0.4 independent audit:** preserved historical audit under [`phase-0.4-independent-audit/`](phase-0.4-independent-audit/README.md) concluded **NOT READY** and identified the remediation checklist.
- **Phase 0.5 design remediation:** [`phase-0.5-design-remediation/`](phase-0.5-design-remediation/README.md) resolves the Phase 0.4 findings at specification level and is authoritative over conflicting Phase 0.3/0.2/0.1 text where not superseded by Phase 0.7. It remains **Specified / Not implemented / Not tested / Not runtime verified**.
- **Phase 0.6 independent re-audit:** [`phase-0.6-independent-reaudit/`](phase-0.6-independent-reaudit/README.md) is preserved historical audit evidence; it concluded **NOT READY** with 15 partially resolved findings, 8 new findings (`NEW-01`–`NEW-08`) and identified the mistaken seven-day retention assumption.
- **Phase 0.7 final design remediation:** [`phase-0.7-final-design-remediation/`](phase-0.7-final-design-remediation/README.md) is the **final normative design authority** for all areas it specifies and supersedes conflicting Phase 0.5/0.3/0.2/0.1 text. It resolves all 15 partial findings and 8 NEW findings at design level, performs the full user/subscription identity audit and **withdraws the seven-day retention policy** (never owner-approved; no automatic deletion imposed; retention decision `OD-14`). It remains **Specified / Not implemented / Not tested / Not runtime verified**; Phase 1 is **not authorized**. Ready only for fresh independent Phase 0.8 design audit.

## Status labels used in these documents

- **PASS** — verified with actual evidence available in the repository or executed verification.
- **FAIL** — verified failure.
- **NOT VERIFIED** — insufficient evidence or runtime verification not performed.
- **BLOCKED** — cannot proceed without a prerequisite or decision.

Existing behavior is cited from source code, schema migrations, or project documentation. Proposed behavior is explicitly marked as proposed. Phase 0 and Phase 0.1 did not execute H2MP tests; runtime behavior remains **NOT VERIFIED** unless later evidence is attached.

## Document index

| Document | Deliverable |
|---|---|
| [`01-final-architecture.md`](01-final-architecture.md) | Final architecture: component boundaries, internal socket, service isolation, lifecycle, identity, notifications, recovery |
| [`02-database-and-financial-design.md`](02-database-and-financial-design.md) | Database/ER model, complete proposed schema, state machines, migrations, retention, ledger invariants, settlement, refunds, debt |
| [`03-multiple-subscriptions-design.md`](03-multiple-subscriptions-design.md) | Multiple subscriptions per H2MP User: assumptions, domain/authd/agent/accounting/API/UI impact, migration and concurrency |
| [`04-internal-api-contract.md`](04-internal-api-contract.md) | Proposed bot-to-H2MP Unix-socket API: operations, schemas, permissions, idempotency, errors, audit |
| [`05-installer-and-operations.md`](05-installer-and-operations.md) | Installer, service account, socket permissions, token provisioning, health, upgrade/rollback/uninstall, backup/restore, failure isolation |
| [`06-security-and-threat-model.md`](06-security-and-threat-model.md) | Threat model, controls, security test scenarios |
| [`07-implementation-roadmap.md`](07-implementation-roadmap.md) | Implementation-ready phases with dependencies, acceptance criteria, tests and evidence |
| [`08-open-issues-and-risks.md`](08-open-issues-and-risks.md) | Remaining business decisions, technical verification items, risks and blockers |
| [`09-owner-decisions-and-phase0.1-closure.md`](09-owner-decisions-and-phase0.1-closure.md) | Final Phase 0.1 owner decisions, traceability, remaining risks/blockers, acceptance gates and closure statement |
| [`phase-0.2-review/README.md`](phase-0.2-review/README.md) | Phase 0.2 independent technical readiness review (historical, preserved unchanged): critical blockers, area findings, acceptance matrix and readiness gate |
| [`phase-0.3-design-corrections/README.md`](phase-0.3-design-corrections/README.md) | Phase 0.3 design corrections: migration, Authd/Agent v2 protocol, external-effect recovery, bot API/security, installer/token operations, dual-dialect DDL/parity, acceptance matrix, remaining owner decisions/risks and authority map; its seven-day retention document is historical and withdrawn by Phase 0.7 |
| [`phase-0.4-independent-audit/README.md`](phase-0.4-independent-audit/README.md) | Phase 0.4 independent design audit (historical, preserved unchanged): NOT READY verdict, CRITICAL/HIGH/MEDIUM/LOW findings and readiness recommendation |
| [`phase-0.5-design-remediation/README.md`](phase-0.5-design-remediation/README.md) | Phase 0.5 design remediation: finding resolutions, paired DDL, protocol/financial/API/installer corrections, traceability matrix, owner decisions, deterministic acceptance tests and readiness gate; its seven-day retention/scrub policy is withdrawn/superseded by Phase 0.7 |
| [`phase-0.6-independent-reaudit/README.md`](phase-0.6-independent-reaudit/README.md) | Phase 0.6 independent re-audit (historical, preserved unchanged): NOT READY; 15 partial + 8 new findings and retention assumption challenge |
| [`phase-0.7-final-design-remediation/README.md`](phase-0.7-final-design-remediation/README.md) | Phase 0.7 final design remediation (normative): 15 partial + 8 new findings resolved, user/subscription identity audit, protocol/DB/API/installer/acceptance final contracts, retention correction (no seven-day policy; OD-14), owner decisions, traceability and closure; design-level only, Phase 1 not authorized |

## Confirmed owner decisions incorporated

The following are treated as fixed requirements and are not reopened as questions:

1. Loyalty 10%, referral 10%, representative 30%; calculated from actual paid amount after discounts; rounded down (floor) to whole toman.
2. Wallet top-ups and free gifts never earn loyalty, referral, or representative commissions.
3. Representative-attributed purchase receives 30% representative commission and no referral commission; customer loyalty 10% remains separate.
4. Financial calculations occur once per eligible order settlement, including split payments.
5. H2MP gains a real subscription deletion capability; gift volume exhaustion deletes the subscription record, keeps the H2MP User, and preserves gift claim history permanently.
6. Products have permanent unique identities; deleting a product preserves historical claims; recreating the same name/settings is a new product identity and is claimable once by a customer who claimed the deleted product.
7. Refunds may create explicit negative wallet balances or auditable debt for customer and representative wallets when credited rewards/commissions were already spent; future credits settle debt first; ledger history is never rewritten.
8. One H2MP User may own multiple independent subscriptions; no separate H2MP User per subscription; each subscription has independent link, status, quota, expiration and connection limit; existing users/subscriptions remain compatible.
9. Customer outputs are exactly Mihomo YAML complete (`mihomo`), Xray JSON normal (`xray`), sing-box JSON normal (`singbox-full`), and QR code. No other output formats are added in this version.
10. Volume-limited subscriptions receive additional volume while preserving the link; unlimited subscriptions receive additional time while preserving the link; operations are atomic and subscription-isolated.
11. Customer notifications: expiration at 3 days, 1 day, and at expiration; traffic at 80%, 90%, and full consumption; each once per subscription and notification period.
12. Telegram bot administrators are independent of H2MP web-panel administrators; numeric Telegram IDs are managed in the H2MP web panel; server-side authorization and audit are mandatory.
13. Bot-to-H2MP communication uses a dedicated Unix Domain Socket with peer-credentials authentication; no new public port; bot has no direct DB/Core/Helper/Authd access; narrowly scoped internal API.
14. **Receipts (owner-approved Phase 0.1 finalization):** one configured private Telegram group shared by all bot administrators is the receipt destination. Receipt images are never stored in H2MP DB/local filesystem; bot forwards images to that group; H2MP stores relevant chat IDs, message IDs, associations, submitter information and review status. Customers may submit replacement receipts if original becomes unavailable; all previous receipt records/metadata are preserved and new submissions never overwrite previous records. Each payment has only one final approval/rejection decision, enforced concurrency-safely server-side.
15. Installer obtains the Telegram bot token, stores it encrypted via H2MP Secret Store; authorized web-panel admins can change it; validate with Telegram `getMe`; never expose in logs/argv/ordinary config/errors; secure provisioning and runtime retrieval. Telegram unavailability must never prevent H2MP core installation; H2MP may be installed without activating the bot; an unvalidated token is never marked valid; provisioning is retryable; later validation/activation and token replacement are available via the H2MP web panel.
16. Initial version uses only the default H2MP tenant; schema remains tenant-scoped for future multi-tenancy; no multiple storefronts/tenant management in this version.
17. Existing H2MP administrative notification system stays unchanged; customer Telegram notifications use a separate Commerce Notification Outbox with retry and deduplication, distinguishing reliable business-event processing from Telegram delivery guarantees (no exactly-once Telegram delivery claim). Notifications use H2MP authoritative `Used + Reserved` quota evaluation, UTC scheduling, dedupe reset for new quota periods/topups/renewals, and stop for deleted/revoked subscriptions.
18. **Refunds/overpayments:** v1 supports full-order refunds only; partial refunds deferred. Payment approval above remaining order amount is rejected; overpayments require explicit admin review/resolution and are never automatically credited to a wallet or used to generate rewards/commissions.
19. **Discounts/coupons:** none implemented in v1; order discount fields remain for future compatibility and discount amount stays zero; financial base remains actual paid amount after discounts.
20. **Support attachments:** support text and relevant metadata live in H2MP; attachments use Telegram File IDs; no permanent support-file storage in H2MP v1; permanent Telegram availability is never guaranteed; customers may resend unavailable attachments.
21. **Telegram admins:** independent of H2MP web admins, all registered admins initially have equal management permissions (no granular roles in v1); refunds and representative withdrawals require explicit second confirmation before finalization; token/admin-list management remains in H2MP web panel; server-side authorization and audit for all sensitive operations.
22. **Database atomicity boundary:** DB transactions are atomic only for H2MP database state. Agent/Authd/Core and Telegram effects are external and cannot be atomic with DB commits; they are coordinated via transactional outbox, recoverable operation states, reconciliation, and compensating actions where appropriate.

Also record the owner-approved refinements from the Phase 0.1 owner review:
- **Refunds/overpayments:** full-order refunds only in v1, partial refunds deferred; payment approval exceeding remaining order amount rejected; overpayments require explicit administrative review/resolution and never auto-credit wallets or generate rewards/commissions.
- **Discounts/coupons:** no discount/coupon feature in v1; keep order discount fields; discount amount remains zero; calculation base remains actual paid after discounts.
- **Receipts:** one configured private Telegram admin group; preserve all replacement receipts/metadata; one final approval/rejection decision per payment with concurrency-safe server protection; no image in H2MP DB/local filesystem.
- **Notifications:** H2MP authoritative `Used + Reserved` evaluation; UTC; dedupe reset for new quota periods, quota top-ups and expiration renewals; stop notifications for deleted/revoked subscriptions.
- **Support attachments:** H2MP stores text/metadata; Telegram File IDs only, no permanent file storage; no availability guarantee; resend allowed.
- **Admin permissions:** equal initial management permissions, no granular roles in v1; sensitive financial operations (refunds, representative withdrawals) require explicit second confirmation; token/admin-list management stays in web panel; server-side auth/audit.
- **Installation with Telegram unavailable:** never block H2MP core install; install without activating bot; never mark unvalidated token valid; retryable provisioning; validate/activate/replace token in web panel.
