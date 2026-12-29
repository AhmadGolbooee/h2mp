# 07 — Implementation Roadmap (Phase 0.1)

**Status:** Proposed implementation plan. **No implementation phase has started.** Phase 0.1 is documentation only.

This roadmap refines the blueprint phases (§26) and inserts the mandatory technical prerequisite of **multiple subscriptions per H2MP User** (owner decision E) before commerce/subscription functionality that depends on it. Every phase must end with automated + failure/recovery evidence and PASS labels; static inspection or agent claims are never sufficient.

## Phase 1A — H2MP multi-subscription and subscription-scoped auth/accounting foundation

**Why first:** Owner decision E changes H2MP's domain/data/authd/agent/accounting semantics. Commerce fulfillment, gift deletion, renewal/add-ons and customer notifications cannot be built safely on the current single-active-subscription, user-scoped auth/quota model. This phase is H2MP-only; no bot UI/business features yet.

**Dependencies:** Phase 0.1 approval; H2MP schema v17 baseline; decision/verification on section 8 open items affecting migration (user status/expiry mapping, credential migration, agent/authd protocol rollout).

**Expected changes (implementation, not now):**
- Schema migration(s): drop `uq_subscriptions_active_user`; subscription status/identity fields; credential `subscription_id`; quota subject `subscription`; usage/online/reservation/reset/conflict/overrun subscription attribution; deletion-safe FK/indexes; authd/agent protocol fields.
- Domain/store: credential/subscription binding; multiple subscriptions; quota subject/status; auth identity DTOs; repository methods removing `GetActiveByUser` assumptions; SQLite/PostgreSQL parity.
- App services: multiple subscription CRUD/creation; per-sub credential generation/resolution; atomic renew/add-volume/add-time helpers; real subscription deletion (gift/admin) preserving user/claim/history; per-subscription expiry/quota/connection sweep/eligibility; kick per subscription/all user; transaction-aware internal helpers; plan/alert/dashboard/forecast/user detail/API updates; credential rotation scoped per subscription.
- Authd: snapshot v2 per identity, offline decision/authd audit DTOs, credential lookup list, quota/limit/expiry per subscription, capability/format compatibility.
- Agent/agentproto: Core auth ID as opaque/subscription identity; usage/online/gap/WAL cursor/payload hash v2; capability negotiation; kick AuthIDs; signed agent update compatibility.
- API/UI/docs/tests: additive API fields/endpoints, UserDetail multi-sub list, SubscriptionsView copy/actions, quota/usage per subscription, update stale docs/tests (`api-m8`, `data-model`, etc.).

**Acceptance criteria:**
- One H2MP User can create/own multiple active subscriptions; each has independent token/link/formats/expiry/status/quota/max-connections; deleting/revoking/expiring/modifying one does not affect siblings.
- Existing migrated single-subscription users retain working credentials/links and schema/audit/backup compatibility.
- Authd live/offline decisions resolve correct subscription AuthID; connection limits/quota/expiry per subscription; legacy user-bound credentials still work.
- Agent usage/online/kick attribution isolates subscriptions; Core traffic updates correct subscription quota/notifications without cross-sub leakage.
- Hard subscription deletion removes subscription/credentials/reservations but not H2MP User; historical usage/commerce claim links remain valid or null safely.
- Migration v17→latest safe/idempotent; rollback via pre-upgrade backup tested.

**Required automated tests:**
- SQLite/PostgreSQL shared store contracts: multiple active subs, per-sub credentials, quota subject, usage/online/reservations, delete semantics/FKs, transaction rollback, version conflicts, migration/checksum/parity.
- App/API tests: concurrent create subs, per-sub render/QR/usage/quota/connection, expiry/quota sweep per sub, kick per sub/user, legacy compatibility, user detail/list, plans/alerts/dashboard/forecast.
- Authd snapshot v2/live/offline tests: multiple identities/credentials, offline limited fail closed, quota/expiry per identity, large snapshot bounds.
- Agent WAL/usage/online tests: auth ID mapping, replay/idempotency, counter reset/gaps, capability gating, legacy event compatibility.
- Real Core/Authd/Agent integration on Linux (WSL/disposable VM) with two subscriptions same user, separate quotas/links/connection limits; real client reconnect/usage/kick evidence.
- Failure/recovery: migration crash/rollback, concurrent auth during delete/expiry/renew, bot-free (not applicable), Agent offline/online reconciliation, restore/backup.

**Evidence required:** test logs; migration upgrade/restore evidence SQLite/PostgreSQL; real Core/authd/agent E2E log; no claim without PASS; update docs.

---

## Phase 1B — Bot runtime, authenticated internal API foundation, and installer skeleton

**Dependencies:** Phase 1A schema/service contract; owner-approved API/socket design; installer changes.

**Scope:**
- Signed `h2mp-bot` artifact/unit in standalone/control-plane bundle; `h2mp-bot` service user/dirs/runtime/socket perms; helper/doctor/installer integration with optional failure isolation.
- H2MP internal bot Unix socket server with peercred auth, strict JSON/body/error conventions, health/capabilities, runtime config/token endpoint.
- Encrypted bot token provisioning: installer secret channel → validation via Telegram `getMe` → H2MP envelope-encrypted storage → peer-auth runtime fetch; web-panel token validation/activation/rotation API/UI. **Owner decision:** Telegram unavailability must never block H2MP core install; install without activating bot is allowed; unvalidated token never marked valid; provisioning retryable; later validation/activation/token replacement via H2MP web panel.
- Bot skeleton: Telegram polling/webhook-free adapter, Persian RTL shell/menu, customer `/start` registration/upsert, admin verify, rate limiting/update dedupe, structured redacted logs, health.
- Database migration base for telegram customers/admins/settings/processed updates/outbox skeleton as needed (or combined with Phase 1A migration if approved).
- No commerce purchases/rewards/resellers yet.

**Acceptance:** bot installs/updates/uninstalls independently; H2MP unaffected by bot failure; token no leakage; socket auth denies wrong peers; customer registration unique Telegram ID; admin ID list server-side check; reboot persistence; backup/restore token/customer data; docs updated.

**Automated tests:** installer/unit/doctor/socket perms; peercred wrong UID/GID; token `getMe` mock/validation/redaction/argv config scan; customer upsert/concurrency; bot outage isolation; upgrade/rollback/reinstall/backup restore; internal API contract/error tests.

**Failure/recovery:** bot stage failure leaves H2MP healthy; token validation failure; crash before/after socket; H2MP restart; reboot; restore with bot stopped.

---

## Phase 2 — Products, orders, subscription purchase/renewal/new-independent, delivery and gifts

**Dependencies:** Phase 1A/1B; transaction-aware H2MP subscription helpers; H2MP renderer/QR.

**Scope:**
- Commerce products CRUD (admin bot/web if included in phase; at minimum service/internal API), immutable IDs/soft-delete/recreation, capacity, snapshots.
- Server-priced order creation; product snapshots; order states; order fulfillment uniqueness.
- New subscription/new independent/renewal flows via order settlement (initially only payment method can be wallet? Payment methods arrive Phase 3; design allow internal/admin/manual test payment path or build order+card in Phase 3; keep dependency explicit: purchase fulfillment can land with Phase 3 or use fully tested internal settlement service; acceptance for Phase 2 may use test-only internal settlement fixtures but no production unauthenticated path).
- Exact delivery outputs: Mihomo YAML complete (`mihomo`), Xray JSON normal (`xray`), sing-box JSON normal (`singbox-full`), QR; no other formats; eligibility enforcement.
- Gift products/claims: one claim per customer/product; gift subscription create; volume exhaustion detection -> H2MP real delete subscription preserving user & claim; product delete preserves claims; recreation new product ID claimable once.
- Migration for commerce tables relevant to products/orders/claims; admin/customer API operations.

**Acceptance:** product edit/delete doesn't alter old order/claim snapshots; one order success creates exactly one H2MP DB subscription effect and external enforcement is reconciled without duplicate financial effects; gift claim once even after deletion; delivery exact formats/QR work; real Core client can use generated Mihomo/Xray/sing-box config; DB failure rolls back atomically; external effect failure is tracked/retried/reconciled (not claimed DB-atomic).

**Tests:** product/gift/claim/order/fulfillment contracts SQLite/PostgreSQL; authd/renderer/QR tests; concurrent duplicate order settlement/claim; gift exhaustion/delete/claim retention; product recreate; real Core client config validation/E2E; failure injection; backup restore claims/subscriptions.

---

## Phase 3 — Orders, card-to-card payments, split payments, receipts and wallet top-ups

**Dependencies:** Phase 2 order/product; audit/secret encryption; bot receipts forwarding UI; internal API payments/receipts; settings card destination.

**Scope:**
- Multi-payment split support per order (1..N payments; sum limits; settlement once); wallet payment may be introduced Phase 4 but schema/service settlement supports mixed methods.
- Card-to-card receipts: bot forwards image to **one configured private Telegram group shared by all bot admins**; H2MP stores relevant chat/message IDs, association, caption token, submitter/review status; replacement receipts allowed if original unavailable and **all previous receipt records/metadata preserved (new rows, no overwrite)**; one final approval/rejection decision per payment enforced concurrency-safely server-side; no image storage in H2MP DB/filesystem.
- Manual approval settlement (order paid/fulfilled + settlement once in H2MP DB transaction); rejection no fulfillment; duplicate/callback idempotent; **payment approval exceeding remaining order amount rejected; overpayments require explicit admin review/resolution and never auto-credit wallet/rewards**; wallet top-up request/approval/rejection (credits wallet once, no rewards). Discounts/coupons not implemented v1; discount fields stay zero/shape retained.
- Gateway method server-side disabled rejection; no provider route/UI.
- Admin/customer internal API endpoints and bot flows; audit.

**Acceptance:** split payments create one settlement/reward once; receipt forwarding/review works; unavailable message handled; duplicate approval no duplicate credit/sub; wallet topup no loyalty; gateway impossible; order never partially fulfilled; H2MP failure isolation.

**Tests:** receipt metadata/state machine/group config; no binary/file/BLOB storage assertion; replacement receipt preserves previous rows; single final decision + concurrent approval tests; overpayment rejection/case/no auto credit/reward; split-payment settlement/idempotency; message unavailable; topup idempotency; gateway rejection; audit redaction; failure recovery at every DB transaction step and external-effect retry/reconciliation; backup restore metadata (not images).

---

## Phase 4 — Wallets, ledger, loyalty, refunds, negative balances/debt

**Dependencies:** Phase 3 settlement; ledger schema; H2MP transaction-aware subscription deactivation for refunds.

**Scope:**
- Customer wallet/ledger CRUD read; wallet payment atomic fulfillment; loyalty 10% floor after discounts per settlement (not per split component); referral/commission rules prepared (Phase 5 integration).
- Refunds: v1 **full-order refunds only** (partial refunds deferred and rejected); admin request/review/approve/reject with **explicit second confirmation**; ledger reversal entries; H2MP DB subscription deactivation/delete state + durable external-effect outbox/reconciliation for Authd/Agent/Core (not DB-atomic); negative balance/debt; future credits settle debt first; append-only ledger; overpayment case admin review/resolution (no auto credit/reward).
- Wallet/ledger reconciliation job/report; manual admin adjustment with audit; consumer top-up/wallet payment UI.
- Outbox notifications for payment/wallet/reward/refund events.

**Acceptance:** 10% floor exact; no loyalty on topup/gift/refund/duplicate; wallet payment rewards/commissions once; refunds reverse all associated effects idempotently; debt settlement first on future credits; negative balances auditable; ledger never rewritten; concurrent operations safe.

**Tests:** money rounding/floor cases and zero-discount v1; ledger invariants/reconciliation; concurrent wallet debit/credit/refund/withdraw-like; duplicate settlement/refund; full-order-only refund; overpayment no wallet credit/reward; negative balance/debt settlement; refund spent reward/commission; H2MP DB deactivation commits with external effect pending/reconciled (no false DB+external atomicity); outbox; restore ledger integrity/no replay.

---

## Phase 5 — Referral attribution, resellers, commissions, separate reseller wallet and withdrawals

**Dependencies:** Phase 4 ledger/wallet/settlement/refund reversal; attribution tables; admin/web/IB.

**Scope:**
- Referral links (only link, no manual code), first valid permanent attribution, 10% referral reward; exclusion when representative-attributed; race-safe server enforcement.
- Reseller application approve/reject; reseller profile/link; permanent customer attribution to reseller; 30% commission fixed; separate reseller wallet; no referral reward on reseller-attributed purchase; customer loyalty still 10%.
- Reseller withdrawals: any positive available amount (no minimum), name/card (encrypted), reserve ledger on request, admin reject release/mark paid, statuses, audit/confidential access.
- Admin/customer API + bot UI; notification outbox events.

**Acceptance:** attribution immutable/concurrent; referral/reseller precedence exact; commission/referral exactly once per settlement; wallets isolated/no transfer; withdrawal reserve/release/no double debit; debt settlement applies to reseller wallet; encryption/redaction.

**Tests:** attribution concurrency/idempotency; reward precedence/floor; reseller wallet isolation; withdrawal concurrency/reject/paid/retry; refund reversal of referral/commission with debt; confidential field scans; cross-customer isolation.

---

## Phase 6 — Customer extras: add-ons, notifications, support, subscriptions center

**Dependencies:** Phase 1A atomic subscription ops; Phase 2/4 orders/ledger; outbox.

**Scope:**
- Volume add-on for volume-limited subscriptions (increase remaining quota preserving link, atomic); time add-on for unlimited (extend expiry preserving link, atomic); subscription-isolation; independent orders/payments/rewards.
- Subscription center/list/expired renewal; expired subscription reactivation via renewal preserving identity.
- Customer notifications outbox/scheduler: expiry 3d/1d/at-expiry; traffic 80/90/quota exhaustion using H2MP authoritative `Used + Reserved` evaluation; UTC scheduling/calculations; dedupe reset for new quota periods, quota top-ups and expiration renewals; stop notifications for deleted/revoked subscriptions; once per subscription/period; retries/dead-letter; manual admin broadcast/disruption notice.
- Support conversations/messages, admin reply/customer notification, close; store support text/relevant metadata; attachments use Telegram File IDs only, no permanent H2MP file storage, no availability guarantee, allow customer resend unavailable attachment as new record.
- H2MP admin notification system remains unchanged.

**Acceptance:** add-ons preserve link/atomic/concurrent-safe and don't affect sibling subscriptions; notifications trigger exactly once business key even with retries/crash; Telegram delivery may duplicate but no financial effect; support flows work; expired subscriptions renew correctly.

**Tests:** add-on concurrency vs usage/expiry; notification Used+Reserved/UTC boundary cases; dedupe/reset on new quota period/top-up/renewal; stop after delete/revoke; worker crash/retry (Telegram may duplicate, no financial effect); support text/File ID metadata/no file storage/resend unavailable; real Core usage thresholds via test fixtures/Agent; failure/restore.

---

## Phase 7 — Admin panel, web admin management, operational controls

**Dependencies:** Phases 1–6 operations; H2MP web panel/RBAC; existing admin APIs.

**Scope:**
- Bot admin UI for products, orders, receipts, users search, subscriptions, wallets, reseller applications, withdrawals, support, settings/texts, broadcasts; all registered Telegram admins initially equal management permissions (no granular roles v1); refunds and representative withdrawals require explicit second confirmation via server-issued one-time challenge before finalization.
- H2MP web panel section for Telegram admin IDs (add/remove/enable/disable) and bot token validation/activation/replacement using existing RBAC/session/step-up/audit; single source; no bot-local list; token management stays web-panel only.
- Web panel commerce settings/texts/card info management; perhaps reports minimal as blueprint (no advanced Excel/CSV).
- Audit coverage/redaction, permission checks, rate limits.

**Acceptance:** every sensitive admin operation server-side authorized/audited; web-managed admin list effective immediately; texts/settings Persian RTL; no client-side-only trust; UI accessible/usable.

**Tests:** API auth/cross-tenant/admin disable; web panel routes/RBAC/CSRF; bot admin operations; UI unit/e2e/a11y; audit assertions.

---

## Phase 8 — Operations completion: upgrade, backup/restore, health, observability

**Dependencies:** All components; Phase 1B installer baseline; signed release process.

**Scope:**
- Complete installer/wizard bot stage/token provisioning/validation/getMe/web validation/activation/rotation with Telegram-unavailable install path (H2MP core unaffected, bot unactivated, token never marked valid, retryable); helper allowlist/service account/unit/doctor; health checks/reporting; logs; independent restart/stop; reboot; upgrade/rollback compatibility; backup/restore including commerce/claims/ledger/token/receipt records/support metadata/outbox/confirmation state; reinstall/uninstall preservation; failure isolation drills; external-effect outbox/reconciliation operations.
- PostgreSQL backup/restore/PITR verification for commerce; SQLite backup/restore drill; master-key rotation rewraps bot token/card secrets (add coverage).
- Operational runbooks/docs.

**Acceptance:** full lifecycle drills pass on disposable host; bot failure never affects H2MP panel/core/authd/agent; data preserved through reinstall/upgrade; restore no replay/duplicate; receipts image limitation documented (metadata only; Telegram availability not guaranteed).

**Tests/evidence:** installer fresh/reinstall/upgrade/rollback/reboot/uninstall; backup verify/restore/preview; PostgreSQL PITR; master-key rotation; secret scans; log rotation; failure injection; doctor output; documentation update.

---

## Phase 9 — Independent validation and acceptance

**Dependencies:** All phases; owner-provided test VPS/Telegram test bot/data; independent verifier.

**Scope/acceptance:** Execute blueprint §27 acceptance criteria and Phase 0.1 additions end-to-end with real Telegram test bot/users/admin, disposable VPS, real Core/Authd/Agent clients, SQLite and PostgreSQL, fresh install/reinstall/upgrade/reboot/backup/restore, concurrency/failure drills. Record PASS/FAIL/NOT VERIFIED/BLOCKED with logs/evidence. No stage marked complete without evidence; owner approval required.

**Required tests:** all end-to-end customer flows (registration, products, gifts, card payment/receipt, wallet, loyalty/referral/reseller/withdrawals, refund/debt, renew/add-ons, notifications timings, support, admin/web controls, token rotation), concurrency replays, failure recovery, security scans, backup/restore integrity, multiple subscriptions isolation, legacy compatibility.

**Failure/recovery/evidence:** crash/restart bot/H2MP; duplicate callbacks; Telegram outage; dev/staging test bot; sanitized evidence artifacts stored under project research/evidence path; no sensitive tokens/receipts in evidence.

## Cross-phase gates

- **G0:** No phase may claim atomicity across H2MP DB and external Agent/Authd/Core/Telegram effects. External effects require durable outbox/recoverable operation state, retry, reconciliation and compensating-action tests/evidence.
- **G1:** No commerce implementation starts until Phase 1A multiple-subscription foundation is implemented/tested (or explicitly approved split where commerce tables are built but not enabled; no multi-sub-dependent behavior enabled before G1).
- **G2:** No financial effects enabled until ledger/idempotency/settlement tests pass on SQLite+PostgreSQL.
- **G3:** No production enablement until installer/token/socket security/lifecycle/backup/restore evidence passes and owner approves phase.
- **G4:** Every phase requires independent verification evidence; **return to Phase 0.1 design if an assumption is contradicted** rather than silently changing requirements.
