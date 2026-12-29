# SoosisVpn Phase 0.2 — Independent Technical Readiness Review

**Review date:** 2026-12-29  
**Scope:** Independent, evidence-based review of the Phase 0.1 SoosisVpn design before Phase 1 implementation.  
**Activity type:** Documentation/review only. No application source, migration, schema, dependency, runtime configuration, service, production data or release was modified. No Phase 1 work was started. No tests were executed.

## 1. Method and evidence standard

1. Read the updated blueprint and all Phase 0.1 design documents under `docs/soosisvpn/`.
2. Re-inspected the actual H2MP source, migrations, repository implementations, Authd/Agent protocol code, installer/helper/service units, backup/restore code, transaction/idempotency/audit code, and existing tests.
3. Compared each Phase 0.1 claim against the actual implementation and schema.
4. Labeled every important finding as:
   - **Verified existing capability**
   - **Verified limitation**
   - **Proposed design**
   - **Unverified assumption**
   - **Blocking issue**
   - **Non-blocking risk**
5. Used only these area readiness statuses: `READY`, `READY WITH CONDITIONS`, `NOT READY`, `NOT VERIFIED`.

### Review limitations
- The requested original Phase 0 technical audit file (`SoosisVpn-H2MP-Phase0-Technical-Audit.md` or similar) was **not present** in the repository. This review relies on the Phase 0.1 documents, the updated blueprint, and direct source inspection; the missing audit file is itself documented as an evidence gap.
- No tests were executed in this review. Existing tests are cited only as static evidence of intended coverage; runtime behavior remains **NOT VERIFIED**.
- No runtime environment/VPS/Telegram bot/Linux systemd/Authd/Core integration was exercised.
- The review is based on repository content at the time of inspection; no production deployment was inspected.

## 2. Overall conclusion

**Overall status: `NOT READY` for Phase 1 implementation.**

The Phase 0.1 design has a sound high-level direction, and the owner business decisions are now clearly recorded. However, critical migration, protocol-compatibility, external-effect recovery, API-contract and schema-detail blockers remain. Starting Phase 1A (the multiple-subscription foundation) now would require inventing migration/protocol/database behavior during coding, which violates the readiness objective. The critical blockers are listed below and detailed in the area documents.

## 3. Area status summary

| Area | Status | Primary reason |
|---|---|---|
| Multiple subscriptions and legacy migration | **NOT READY** | Legacy migration mapping remains ambiguous for credentials, quotas, usage/online attribution, user status/expiry, and foreign-key/delete behavior. Design says "verify/decide" in several places rather than specifying exact transformations and preflight/rollback checks. |
| Authd/Agent compatibility | **NOT READY** | Existing snapshot validator rejects any format other than 1, rejects duplicate usernames, and supports only user/access-profile quota subjects. Proposed snapshot v2 has no complete wire/validation contract, no implemented capability negotiation/gating, and no exact migration/rollback boundary for old/new snapshots, auth IDs and Agent usage/online DTOs. |
| Financial transaction boundaries | **READY WITH CONDITIONS** | The DB-level settlement/ledger/idempotency design is directionally sound and aligns with SQLite/PostgreSQL capabilities, but requires concrete transaction-aware service APIs, exact constraints, locking/retry specification, and precise paid-versus-externally-enforced status semantics. |
| External-effect recovery | **NOT READY** | DB transactions cannot be atomic with Agent/Authd/Core/Telegram effects. The proposed `external_effect_outbox` is not integrated into a complete operation-state/worker/lease/retry/reconciliation/compensation contract; the design also makes an inaccurate "no externally visible paid-but-unfulfilled state" claim despite external effects being asynchronous. |
| Internal API and security | **NOT READY** | The bot API contract is conceptual rather than fully implementable: missing exact per-operation JSON schemas/bounds/status codes, timeout/cancellation behavior, protocol version negotiation, replay/confirmation token details, and precise error mapping. The second-confirmation mechanism needs a complete challenge lifecycle/atomic-consume specification. Residual bot-process trust risk is acknowledged but not fully bounded. |
| Installer and operations | **NOT READY** | No concrete token secret record/provisioning endpoint/state machine, no web-panel activation/routes/schema, no tmpfiles/helper/unit allowlist integration, no implemented bot lifecycle/doctor/health details; active token rotation/refresh while running is unspecified. Token unavailability policy is approved but implementation path remains "to be finalized". |
| Database compatibility | **NOT READY** | Proposed schema lacks complete dual-dialect DDL/constraint/index specification; nullable/primary-key changes for usage buckets, table-rebuild scope, FK delete actions, partial-index semantics, PostgreSQL locking/retry and role grants need exact definitions and parity tests. |
| Test and acceptance readiness | **READY WITH CONDITIONS** | This review supplies a measurable acceptance matrix, but baseline H2MP tests were not run, no new tests exist, and many critical criteria require concrete fixture/failure-injection/Linux/PostgreSQL evidence before PASS. |

## 4. Critical blockers (summary)

1. **Legacy multiple-subscription migration is not exact.** Phase 0.1 still leaves credential mapping, quota migration precedence, usage/online attribution, legacy user expiry/status/quota-exceeded mapping, and duplicate/inconsistent data handling as choices for implementation. Exact mapping, preflight checks, ordering, and rollback/recovery tests are required before Phase 1A.
2. **Authd snapshot v2 and Agent auth-ID protocol are not implementation-ready.** Current `authd.ValidateSnapshotPayload` requires `Format == 1` and rejects duplicate usernames; current `SnapshotCache` keys users by username; current `CPDecisionResponse.ID` and Core auth ID are user IDs; current `UsageEvent.UserID` and offline accounting DTOs are user-ID-centric. The proposed v2 fields/validation/capability gating/old-new compatibility are incomplete and untested.
3. **External-effect recovery is not fully designed.** The proposed outbox/recoverable operation state lacks exact state transitions, worker ownership/lease/retry/backoff, reconciliation queries, compensating actions for failed/lagged Authd/Agent/Core effects, and how orders/subscriptions are presented while external enforcement is pending. The statement that there is no paid-but-unfulfilled state is inaccurate without defining settlement vs external fulfillment states.
4. **Internal API contract is not complete enough for two independent services.** Missing exact schemas/bounds/timeouts/version negotiation/error/status mappings and full second-confirmation lifecycle/atomic-consumption contract; bot-process peer trust cannot by itself cryptographically authenticate a Telegram admin's click.
5. **Installer/token provisioning path is unresolved.** No concrete encrypted secret record/API, provisioning/validation/activation state model, web-panel routes, helper/user/unit/tmpfiles integration, token rotation refresh while active, or backup/restore stop/start check implementation is specified.
6. **Exact dual-dialect schema/migration DDL and locking/retry semantics are missing.** QT subject/status table rebuilds, usage-bucket primary-key changes, FK delete actions, unique/partial indexes, PostgreSQL grants and row/advisory locking/retry behavior need exact definitions and parity tests.

## 5. Document index

| Document | Area |
|---|---|
| [`01-multiple-subscriptions-and-migration-review.md`](01-multiple-subscriptions-and-migration-review.md) | Area A — multiple subscriptions and legacy migration |
| [`02-authd-agent-compatibility-review.md`](02-authd-agent-compatibility-review.md) | Area B — Authd/Agent protocol compatibility |
| [`03-financial-atomicity-and-recovery-review.md`](03-financial-atomicity-and-recovery-review.md) | Area C — financial transactions and external effects |
| [`04-internal-api-and-security-review.md`](04-internal-api-and-security-review.md) | Area D — internal bot API and security |
| [`05-installer-and-operations-review.md`](05-installer-and-operations-review.md) | Area E — installer, token provisioning and operations |
| [`06-database-compatibility-review.md`](06-database-compatibility-review.md) | Area F — SQLite/PostgreSQL compatibility |
| [`07-test-and-acceptance-matrix.md`](07-test-and-acceptance-matrix.md) | Area G — test and acceptance matrix |
| [`08-phase1-readiness-gate.md`](08-phase1-readiness-gate.md) | Final readiness gate, blockers, corrections, prerequisites and owner decisions |

## 6. What this review does not decide

- It does not authorize Phase 1.
- It does not modify Phase 0.1 design documents; proposed corrections are described in this review for later owner/design approval.
- It does not choose new business policies; genuinely owner-required decisions are listed in `08-phase1-readiness-gate.md`.
