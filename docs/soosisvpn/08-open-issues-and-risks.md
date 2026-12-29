# 08 — Open Issues, Risks and Verification Items (Phase 0.1 Finalized)

**Status:** Updated after final owner decisions. Documentation/design only; no code, migration, runtime configuration or service was changed; no tests were executed. Runtime behavior remains **NOT VERIFIED** unless actual evidence is later attached.

## 0. Owner-approved decisions (resolved business policy — not open questions)

The following are now **RESOLVED owner decisions** and must not be reopened as questions. Technical verification items related to implementing them remain open where noted.

| ID | Decision | Status | Related open technical verification |
|---|---|---|---|
| D-1 | v1 supports **full-order refunds only**; partial refunds deferred to future version. | **RESOLVED (owner)** | Full-refund implementation/tests; reversal/debt behavior; external effect reconciliation. |
| D-2 | Payment approval exceeding remaining order amount is **rejected**; exceptional overpayments require explicit administrative review/resolution; overpayments never auto-credit wallets or generate rewards/commissions. | **RESOLVED (owner)** | `overpayment_cases` implementation/concurrency/admin review tests. |
| D-3 | No discount/coupon functionality in v1; preserve order discount fields for future compatibility; discount amount remains zero; calculation base remains actual paid amount after discounts. | **RESOLVED (owner)** | Schema/API validation tests that discount stays zero/no coupon path. |
| D-4 | One configured private Telegram group shared by all bot admins is the receipt destination. | **RESOLVED (owner)** | Telegram group configuration validation; real Telegram forwarding/copy behavior tests. |
| D-5 | H2MP stores relevant Telegram chat IDs, message IDs, receipt associations, submitter info and review status; never stores receipt images in H2MP DB or local filesystem; customer may submit replacement receipts if original unavailable; all previous receipt records/metadata preserved and new submissions never overwrite previous records; each payment has only one final approval/rejection decision enforced concurrency-safely server-side. | **RESOLVED (owner)** | Concurrency/duplicate decision tests; replacement history retention; Telegram message/File ID behavior verification. |
| D-6 | Customer notifications use H2MP authoritative `Used + Reserved` quota evaluation; UTC scheduling/calculations; dedupe resets appropriately for new quota periods, quota top-ups and expiration renewals; stop notifications for deleted/revoked subscriptions; expiration 3d/1d/at-expiry; traffic 80%/90%/quota exhaustion; each once per subscription and period. | **RESOLVED (owner)** | Quota boundary/reservation/top-up/renewal tests; actual H2MP quota evaluation integration; Telegram delivery retry/reconciliation. |
| D-7 | Support message text and relevant metadata stored in H2MP; attachments use Telegram File IDs; no permanent support-file storage in H2MP v1; never guarantee Telegram attachment availability; customer may resend unavailable attachments. | **RESOLVED (owner)** | Telegram File ID behavior/availability tests; resend metadata retention; no file storage assertion. |
| D-8 | Telegram admins independent of H2MP web admins; all registered Telegram admins initially have equal management permissions (no granular role system v1); sensitive financial operations including refunds and representative withdrawals require explicit second confirmation before finalization; bot token/admin-list management remain in H2MP web panel; server-side authorization and audit for all sensitive operations. | **RESOLVED (owner)** | Second-confirmation challenge implementation/replay tests; server-side auth/audit; web-panel admin/token management tests. |
| D-9 | Telegram unavailability must never prevent H2MP core installation; allow H2MP install without activating bot; never mark unvalidated token valid; provisioning retryable; later validation/activation and token replacement available via H2MP web panel. | **RESOLVED (owner)** | Installer/web-panel tests with Telegram offline/mock; token state tests; retry/activation tests. |
| D-10 | (Previously approved, remains applicable) Percentages 10%/10%/30%; floor to whole toman; base actual paid after discounts; rewards/commissions once per eligible settlement including split payments; no rewards on top-ups/free gifts; representative-attributed purchase gets 30% and no referral reward while customer gets 10% loyalty; negative balances/debt allowed and future credits settle debt first; ledger append-only/reconcilable; gift real subscription deletion preserving H2MP User/claims; permanent product identity/recreated product claimability; multiple independent subscriptions per H2MP User; exact output formats Mihomo complete/Xray normal/sing-box full/QR; atomic volume/time add-ons preserving link; Unix socket peer-auth bot boundary; bot token encrypted via Secret Store/getMe; default tenant only with future-ready schema; separate commerce outbox/no exactly-once Telegram delivery claim; DB transactions not atomic across Agent/Authd/Core external effects. | **RESOLVED (owner)** | Technical verification items below remain open until evidence exists. |

## 1. Previously open business-policy questions — marked resolved

1. **1.1 Partial refunds and overpayment handling:** **RESOLVED (owner D-1/D-2).** v1 full-order refunds only; partial deferred; approval > remaining rejected; overpayments explicit admin review/resolution with no auto wallet credit/rewards. Technical tests/implementation remain open (see 2.7/2.9).
2. **1.2 Discount feature scope:** **RESOLVED (owner D-3).** No discount/coupon v1; keep fields; discount amount zero; base rule unchanged.
3. **1.3 Receipt review UX/group/unavailability/copy:** **RESOLVED (owner D-4/D-5) at policy level** — one configured private admin group; preserve all replacement records; one final decision; allow replacement if unavailable; no permanent image guarantee. Technical Telegram behavior verification remains open (2.8).
4. **1.4 Notification threshold/reset semantics:** **RESOLVED (owner D-6) at policy level** — `Used + Reserved`, UTC, reset for new quota periods/top-ups/renewals, stop deleted/revoked. Technical integration verification remains open (2.10).
5. **1.5 Support attachment storage:** **RESOLVED (owner D-7)** — text/metadata + Telegram File IDs, no permanent H2MP file storage, no availability guarantee, resend allowed. Telegram File ID behavior verification remains open (2.11).
6. **1.6 Bot admin permissions/confirmation:** **RESOLVED (owner D-8)** — equal initial management permissions/no granular roles v1; explicit second confirmation for refunds/representative withdrawals; web-panel token/admin-list management; server-side auth/audit. Implementation/verification remains open (2.9/2.13).
7. **2.12 Bot token validation/offline installer behavior:** **RESOLVED (owner D-9) at policy level** — Telegram unavailability never blocks H2MP core install; install without bot activation; unvalidated token never valid; retryable provisioning; web-panel validation/activation/token replacement. Mock/offline installer tests remain open (2.12).

## 2. Remaining technical verification / implementation risks (OPEN until evidence)

These are technical/implementation risks or verification requirements, not open business-policy questions. Do not mark them resolved merely because related policy is approved.

### 2.1 Authd/Agent protocol migration and multi-node compatibility
- **Description:** Multiple subscriptions require Authd snapshot v2 and Agent usage/online auth-ID attribution. Existing `SnapshotFormat=1`, snapshot cache keyed by username/user ID, Agent WAL assumes Core auth ID is user ID; remote Agents update via signed bundle/waves.
- **Why it matters:** Mixing old/new CP/Authd/Agent can misattribute usage, break quota/connection enforcement, or reject snapshots/events; rolling upgrade across remote nodes is not verified.
- **Recommendation:** Capability handshake (`authd-snapshot-v2`, `usage-auth-id-v2`); CP accepts legacy events first; gate multi-subscription state/creation per node capability; upgrade CP then signed Agent/Authd bundles; test mixed versions/rollback.
- **Blocking?** **Yes** for Phase 1A production enablement on multi-node/remote deployments; local standalone needs coordinated component upgrade verification.
- **Evidence needed:** Protocol compatibility tests; real Agent/Authd/Core mixed-version/upgrade-wave evidence.

### 2.2 Existing credential migration and AuthID change for existing subscriptions
- **Description:** Preserve existing client links/passwords by attaching existing active credentials to the existing active subscription; AuthID changes from user ID to subscription ID for new connections/sessions/stats/kick; legacy no-active-sub users need mapping.
- **Why it matters:** Wrong mapping breaks logins/clients or loses/duplicates usage; AuthID change affects Core traffic keys/cursors/kick targeting.
- **Recommendation:** Backfill `subscription_id` on active credentials for single-active-sub users; preserve legacy user-bound fallback; handle new AuthID baseline/gaps honestly (no invented bytes); kick old/new identities during transition; test existing clients reconnecting.
- **Blocking?** **Yes** for Phase 1A migration; implementation-time verification required.
- **Evidence needed:** Migration tests with seeded credentials/users; real Core client reconnect/usage/gap evidence; legacy link continuity test.

### 2.3 User-level status/expiry vs subscription-level status/expiry migration
- **Description:** Current H2MP stores expiry/quota_exceeded on `users`; preserving that would block all subscriptions when one expires/exhausts. Existing users may have `users.expires_at`, status `expired`/`quota_exceeded`.
- **Why it matters:** Incorrect migration could re-enable disabled/deleted users or affect sibling subscriptions; owner requires independent subscription expiry/status while existing behavior preserved.
- **Recommendation:** Keep user account-level disabled/deleted/admin expiry semantics; move subscription-specific expiry/quota state to subscriptions/sweeps; explicit dry-run mapping for legacy `users.expires_at`/expired/quota_exceeded; never silently reactivate admin-disabled accounts.
- **Blocking?** **Yes** for Phase 1A migration design/implementation.
- **Evidence needed:** Approved dry-run mapping decision + migration/upgrade/restore test matrix.

### 2.4 Quota migration and access-profile quota semantics
- **Description:** Existing user/access-profile quotas are user/profile level; per-subscription independence requires cloning/migrating. `traffic_quotas.subject_type` CHECK and usage/reset/online schemas are user-level.
- **Why it matters:** Shared quotas would let one subscription exhaust another; double evaluation could block incorrectly.
- **Recommendation:** Clone/migrate active subscription quotas to subscription-subject quotas; keep legacy behavior only for legacy identities; define precedence/tests; update alerts/UI.
- **Blocking?** **Yes** for Phase 1A migration correctness.
- **Evidence needed:** Migration/backfill tests; quota isolation tests per subscription; pre/post quota behavior report.

### 2.5 Subscription deletion FK/audit/API semantics
- **Description:** Owner requires real subscription deletion for gift exhaustion. Existing `DELETE` API revokes; existing FKs (`subscription_delivery_stats`, `connection_reservations`, future commerce links) and history need delete behavior; external kick/Authd sync cannot be DB-atomic.
- **Why it matters:** Hard delete can fail on FKs/orphan history or break API compatibility; gift deletion must preserve H2MP User/claim/usage history; external lag possible.
- **Recommendation:** New explicit permanent-delete operation with `subscription:delete` and audit; delete credentials/reservations/ephemeral stats; retain usage/accounting history with nullable attribution; commerce claims/links retain snapshots; preserve existing DELETE=revoke; queue durable external-effect kick/sync with reconciliation.
- **Blocking?** **Yes** for gift cleanup/Phase 2.
- **Evidence needed:** FK migration tests; delete transaction/failure/concurrency tests; claim/history retention; external kick/reconciliation tests.

### 2.6 H2MP transaction-aware internal service refactor
- **Description:** Existing public app methods open their own transactions and authorize individually; commerce settlement needs atomic H2MP DB user/credential/quota/subscription/ledger/outbox changes.
- **Why it matters:** Without transaction-aware helpers, DB changes could partially commit; HTTP composition cannot fix. Separately, DB commits cannot include Agent/Authd/Core external effects.
- **Recommendation:** Extract/reuse validated domain/app primitives accepting `tx store.Store`; keep public wrappers; one DB transaction for DB state/settlement/outbox/audit/external-effect intents; failure injection; external effects dispatched/reconciled separately.
- **Blocking?** **Yes** for atomic commerce DB settlement.
- **Evidence needed:** Failure-injection tests showing rollback of DB wallet/ledger/order/subscription on any DB failure; external-effect outbox/reconciliation tests.

### 2.7 Financial settlement/refund/overpayment implementation correctness
- **Description:** Owner policy for full-order refunds, overpayment rejection/review, negative/debt, split settlement once, no auto wallet credit/rewards is approved, but code/tests do not exist.
- **Why it matters:** Duplicate/miscomputed rewards or overpayment auto-credit/reward would violate owner decisions; debt/reversal could corrupt ledger.
- **Recommendation:** Implement `order_settlements`, `payment_decisions`, `overpayment_cases`, ledger reversal/debt entries, idempotency/unique constraints, locking; exact tests for split payments, duplicate approvals, full refunds, overpayment, spent rewards/commissions, wallet reconciliation.
- **Blocking?** **Yes** for financial phases (Phase 3/4 acceptance).
- **Evidence needed:** SQLite/PostgreSQL concurrency/idempotency/failure tests; ledger reconciliation evidence.

### 2.8 Receipt metadata/Telegram group/availability verification
- **Description:** Owner policy approved (one configured private admin group, preserve replacement records, one final decision, no image storage, no availability guarantee), but actual Telegram forwarding/copy/message ID/deletion/file behavior and admin group configuration need live verification.
- **Why it matters:** Design must not promise image availability; admin review workflow must work with multiple admins and unavailable messages; group config must be secure/validated.
- **Recommendation:** Test `forwardMessage`/copy/send behavior, message IDs per chat, deletion handling, bot permissions in configured private group; store all returned IDs/caption token; mark unavailable/allow replacement new row; test duplicate/simultaneous final decisions.
- **Blocking?** Blocks Phase 3 final receipt UX/evidence; not architectural policy.
- **Evidence needed:** Recorded Telegram API test evidence on disposable bot/private group; admin review/retry/concurrency tests.

### 2.9 Second-confirmation challenge implementation/security
- **Description:** Owner requires explicit second confirmation for sensitive financial ops (refunds, representative withdrawals); challenge design exists in docs but not implemented/verified.
- **Why it matters:** Without server-side one-time bound challenge, duplicate/replayed/bot-UI-only confirmation could finalize financial action improperly.
- **Recommendation:** Implement `admin_confirmation_challenges` bound to admin/action/resource/request hash with short TTL, atomic consume, audit; require on finalization endpoints; test expiry/replay/wrong admin/wrong payload/concurrency.
- **Blocking?** **Yes** for Phase 4/5/7 sensitive ops acceptance.
- **Evidence needed:** API/DB concurrency/replay/security tests; audit evidence.

### 2.10 Notification implementation verification
- **Description:** Owner policy approved (`Used + Reserved`, UTC, dedupe reset new period/top-up/renewal, stop deleted/revoked, timings); H2MP integration needs implementation and actual quota/worker verification.
- **Why it matters:** Boundary/rounding/reservation/top-up/renewal behavior could miss/duplicate notifications; Telegram retries must not repeat business effects.
- **Recommendation:** Implement outbox dedupe cycle keys per policy; worker claims/retries/dead-letters; verify H2MP quota evaluation and reservation behavior; tests for edges/top-ups/renewals/deleted/revoked; no exactly-once Telegram claim.
- **Blocking?** Blocks Phase 6 notification acceptance.
- **Evidence needed:** Unit/integration/concurrency/worker crash tests; real/fixture Core usage threshold evidence; outbox audit.

### 2.11 Support Telegram File ID behavior verification
- **Description:** Owner policy approved (text/metadata + File IDs, no H2MP file storage, no availability guarantee, resend allowed), but Telegram File ID longevity/permissions/bot access behavior needs verification.
- **Why it matters:** Attachments may become unavailable; design must handle resend/new message records without claiming durability.
- **Recommendation:** Test File ID send/receive/availability with disposable bot; store metadata only; allow new message record on resend; no binary storage assertion tests.
- **Blocking?** Blocks Phase 6 support attachment acceptance evidence.
- **Evidence needed:** Telegram API/File ID availability test record; metadata/resend tests.

### 2.12 Installer/web-panel token validation with Telegram unavailable
- **Description:** Owner policy approved (Telegram unavailability never blocks H2MP core install; install without bot activation; never mark unvalidated token valid; retryable; web-panel validation/activation/token replacement), but implementation and offline/mock tests do not exist.
- **Why it matters:** Installer/wizard must not fail core install or misreport token validity; later activation/rotation must work.
- **Recommendation:** Implement explicit token states (`unconfigured|pending_validation|valid|failed`), validate via `getMe`, disable bot if unvalidated, allow retry/activation/replacement via web panel; document/test failure isolation.
- **Blocking?** Blocks Phase 1B/Phase 8 installer acceptance.
- **Evidence needed:** Mock/offline Telegram installer and web-panel tests; fresh install/reboot/retry/token replacement evidence.

### 2.13 Master-key rotation coverage for new secrets/card data
- **Description:** Existing master-key rotation rewraps known envelope-encrypted fields; new bot token/card number ciphertext must be registered/verified.
- **Why it matters:** Missing rewrap makes token/cards unreadable after rotation or leaves old-key data.
- **Recommendation:** Extend rotation inventory/rewrap tests for bot token/card/other commerce secrets; verify decrypt after rotation/old key failure.
- **Blocking?** **Yes** before production use of new encrypted secrets.
- **Evidence needed:** Master-key rotation test with new secrets; backup/restore with rotated key.

### 2.14 SQLite/PostgreSQL schema rebuild and migration verification
- **Description:** Adding quota subject/status enums, delete semantics, transaction-aware operations and commerce tables requires SQLite table rebuilds and PostgreSQL constraint swaps; runtime role grants/default privileges must work.
- **Why it matters:** Migration failures/checksum/parity/grants can break upgrade/backup/restore.
- **Recommendation:** Follow existing rebuild patterns (`0006`, `0013`, `0017`), update both dialect files/parity tests, test fresh/upgrade/rollback/backup on both, verify runtime role grants.
- **Blocking?** **Yes** for schema migration acceptance.
- **Evidence needed:** SQLite/PostgreSQL migration/contract/backup test logs.

### 2.15 External effect atomicity/reconciliation verification
- **Description:** DB transactions cannot be atomic with Agent/Authd/Core/Telegram operations. Design introduces `external_effect_outbox`/operation state/reconciliation; implementation/tests do not exist.
- **Why it matters:** False atomicity claims could hide external lag/failure; retries could duplicate financial effects or leave subscriptions enforced/disabled inconsistently.
- **Recommendation:** Implement durable recovery state/outbox, background worker with bounded retry/dead-letter, reconciliation comparing desired DB state with Authd/Agent/Core evidence, compensating actions where appropriate; never roll back committed financial DB state because external call failed; never call external services inside DB transaction.
- **Blocking?** **Yes** for production reliability acceptance of subscription/refund/delete/add-on flows.
- **Evidence needed:** Fault injection/crash-after-commit/external-failure/retry/reconciliation tests for Authd/Agent/Core; no duplicate financial effect; observed convergence.

### 2.16 Baseline H2MP tests and docs not executed/updated
- **Description:** Phase 0/0.1 did not run tests; many existing docs/tests encode one-active-subscription and old assumptions. Runtime status of current H2MP is **NOT VERIFIED** in this phase.
- **Why it matters:** No runtime compatibility claim can be made from static inspection; stale docs/tests will fail/mislead after Phase 1A.
- **Recommendation:** Run baseline tests on Linux/WSL/CI before Phase 1A; record results; update all multi-subscription/commerce docs/tests as part of implementation.
- **Blocking?** Baseline verification prerequisite for PASS labels; not for documentation.
- **Evidence needed:** Baseline `go test ./...`/race/static/contract suite logs on appropriate environment; updated docs/tests coverage.

### 2.17 Remote node/PostgreSQL production-profile verification
- **Description:** Existing docs acknowledge physical/VM/arm64/PG production-profile and live acceptance boundaries; multi-subscription and external-effect changes add remote Authd/Agent sync/usage/kick/fail-closed/reconciliation behavior.
- **Why it matters:** Control plane + remote agents may run mixed versions; quota/connection/reconciliation must work per subscription.
- **Recommendation:** Extend disposable VM acceptance with Control Plane + Remote Node, signed upgrade waves, offline/online reconciliation, SQLite and PostgreSQL; verify snapshot bounds/capabilities.
- **Blocking?** Blocks claiming multi-node production completion.
- **Evidence needed:** VM/PG/remote-node test logs and signed upgrade evidence.

### 2.18 Exact API path/permission/protocol naming freeze
- **Description:** This design proposes endpoint names/paths/permissions/protocol version; exact naming can be finalized before coding.
- **Why it matters:** Contract stability across bot/H2MP releases; avoid breaking existing `/api/v1`.
- **Recommendation:** Freeze contract before Phase 1B coding; additive versioned namespace; contract schema tests; keep existing public API semantics.
- **Blocking?** No for approval; must be frozen before implementation.
- **Evidence needed:** Approved API contract version and contract tests.

## 3. Blocking summary for future implementation

Immediate implementation blockers (before/within Phase 1 acceptance):

1. Authd/Agent v2 protocol compatibility/rollout plan and evidence (2.1).
2. Legacy migration mapping/evidence for credentials, quotas, usage, user status/expiry (2.2–2.4).
3. Transaction-aware H2MP helper design/implementation/tests (2.6).
4. Subscription deletion API/FK/durability semantics (2.5).
5. External-effect outbox/reconciliation design/implementation/tests (2.15).
6. Master-key rotation coverage for new secrets (2.13).
7. Baseline H2MP test evidence (2.16).
8. Exact API/protocol contract freeze (2.18).

Phase-specific blockers (business policy now resolved; implementation/evidence still required):

- Phase 3: receipt group/forwarding/replacement/one-decision implementation and Telegram verification (2.8); overpayment case flow (2.7).
- Phase 4: full-order-only refund/overpayment/no-auto-credit implementation/tests (2.7); second-confirmation challenge (2.9).
- Phase 5: withdrawal second-confirmation (2.9); reseller wallet/debt/reversal tests (2.7).
- Phase 6: notification implementation/verification (2.10); support File ID verification (2.11).
- Phase 1B/8: token validation with Telegram unavailable/web activation/rotation tests (2.12); installer/upgrade/backup evidence.
- Phase 7: equal admin permission model/no granular roles; second-confirmation; web-panel admin/token management tests (2.9/2.12).

No unresolved business-policy question from the previous Phase 0.1 list remains; all remaining items above are technical verification/implementation or deferred scope (future gateway/pricing add-on list).
