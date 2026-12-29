# 08 — Phase 1 Readiness Gate

**Overall status: `NOT READY`**  
**Recommendation:** Do **not** authorize or start Phase 1 yet. Complete the prerequisite design corrections and evidence below first. No implementation was performed in Phase 0.2.

## 1. Final area readiness assessment

| Area | Status | Basis |
|---|---|---|
| Multiple subscriptions and migration | **NOT READY** | Legacy credential/unique-index mapping, quota conversion/precedence, usage/online/offline attribution, user status/expiry/quota-exceeded mapping, delete FK/history semantics, and exact migration/preflight/rollback specification remain unresolved. |
| Authd/Agent compatibility | **NOT READY** | Current snapshot validator requires Format=1 and rejects duplicate usernames/quota subject `subscription`; current cache/decision/usage/offline DTOs are user-ID-centric; proposed v2 schemas, validation, capability gating, mixed-version behavior and rollback boundary are incomplete. |
| Financial transaction boundaries | **READY WITH CONDITIONS** | DB-level settlement/ledger/idempotency direction is sound but requires exact transaction-aware helpers, DDL constraints/indexes, locking/retry contract, and settlement-vs-external-fulfillment state definition. |
| External-effect recovery | **NOT READY** | `external_effect_outbox` is not specified as a complete worker/lease/retry/reconciliation/compensation system; the claim of no paid-but-unfulfilled state contradicts asynchronous external effects. |
| Internal API and security | **NOT READY** | No complete per-operation JSON schemas/bounds/timeouts/versioning/error/audit mapping; second-confirmation lifecycle/atomic-consume contract incomplete; bot-process trust residual risk not fully bounded. |
| Installer and operations | **NOT READY** | Token secret record/provisioning/activation/rotation state machine and web-panel endpoints are not concrete; helper/user/unit/tmpfiles/server access integration and backup/restore/upgrade orchestration details missing. |
| Database compatibility | **NOT READY** | Exact dual-dialect DDL/constraint rebuilds, nullable subscription-key PK design, FK delete actions, append-only triggers/grants, PostgreSQL locking/retry and parity tests are incomplete. |
| Test and acceptance readiness | **READY WITH CONDITIONS** | Measurable acceptance matrix defined in `07-test-and-acceptance-matrix.md`; no baseline/new tests executed and all runtime evidence is `NOT VERIFIED`. |

**No area is `READY`; overall status is `NOT READY`.** Because critical migration, protocol-compatibility, external-effect, security and schema blockers remain, an overall READY recommendation is prohibited.

## 2. Critical blockers

1. **Legacy multiple-subscription migration is not exact** (Blocking): missing normative mapping/preflight/backfill/post-check/rollback specification for existing credentials, quotas, usage/reservations/online, status/expiry/quota-exceeded, and delete FKs.
2. **Authd/Agent protocol v2 is not implementation-ready** (Blocking): closed Format=1 validator, duplicate-username rejection, user-ID-centric decision/usage/offline DTOs, no exact v2 schemas/validation/capability negotiation/mixed-version/rollback contract.
3. **External-effect recovery is not fully designed** (Blocking): outbox/worker/lease/retry/reconciliation/compensation and paid-vs-external-fulfillment state are incomplete/inconsistent.
4. **Internal bot API contract is incomplete** (Blocking): exact operation schemas, bounds/timeouts/versioning/error/idempotency/audit mapping and complete second-confirmation lifecycle/atomic-consume/replay/concurrency design missing.
5. **Installer/token provisioning/operations path unresolved** (Blocking): concrete encrypted secret record/API/state machine, web-panel validation/activation/rotation endpoints/UI, helper/user/unit/tmpfiles integration, active token rotation refresh, backup/restore/upgrade bot lifecycle missing.
6. **Dual-dialect schema/migration/locking specification incomplete** (Blocking): nullable subscription key PK design, quota/status CHECK rebuilds, FK delete actions, triggers/grants, PostgreSQL locking/retry and parity tests missing.
7. **Missing Phase 0 audit file** (Evidence gap): the requested original Phase 0 technical audit file is not present in the repository; this review relied on Phase 0.1 docs and direct source inspection. Not a design blocker by itself, but the missing artifact should be resolved/acknowledged if it was expected as project evidence.

## 3. Required design corrections (do not implement until approved)

1. Write a normative legacy migration/backfill/preflight/post-check/rollback specification with exact SQLite/PostgreSQL DDL, including:
   - credential binding/unique indexes/hash compatibility;
   - quota conversion/cloning/precedence and window usage/reset/reservation mapping;
   - explicit user status/expiry/quota-exceeded mapping preserving disabled/deleted security;
   - usage/online/bucket/offline/gap attribution and AuthID transition;
   - hard-delete FK/API/audit/external kick semantics;
   - default no-auto-create rules and inconsistent legacy data handling;
   - exact rollback/restore limitations and recovery drills.
2. Complete Authd/Agent v2 protocol contract:
   - exact SnapshotPayload/Identity/quota/credential JSON schema, validation, bounds, duplicate rules, signature/format/capability versioning;
   - exact CP decision/audit DTO and Agent usage/online/gap/offline/WAL/hash v2 schemas;
   - exact capability advertisement/storage/gating, mixed-version compatibility matrix, upgrade order, rollback boundary and tests.
3. Complete external-effect recovery design:
   - concrete `external_effect_outbox` state machine, producer/consumer contracts, worker lease/claim (SQLite/PG), retry/backoff/dead-letter, idempotent handlers, reconciliation queries, compensating actions, operator visibility;
   - define commercial settlement vs external fulfillment/propagation state; remove/correct "no paid-but-unfulfilled state" claim; define customer/admin behavior and refund/compensation if permanently unfulfillable;
   - integrate with existing `ops.Engine`/Agent assignments/Authd sync.
4. Complete internal API contract:
   - exact JSON schemas/field bounds/status codes/errors/retryability for every operation;
   - protocol version/capability handshake, timeouts/cancellation/limits/backpressure;
   - canonical idempotency fingerprint/replay/conflict/pending/retention contract;
   - complete second-confirmation challenge schema/endpoints/TTL/binding/atomic consumption/concurrency/replay/audit/UX flow;
   - audit actor_type/actor_id mapping compatible with existing `audit_events` CHECK;
   - explicit residual bot-process trust acceptance/controls.
5. Complete installer/operations design:
   - exact encrypted token record/schema/AAD/state machine/installer handoff/web-panel APIs/UI/audit/`getMe` error/timeout/retry behavior;
   - exact helper/user/unit/tmpfiles/server runtime-dir/bundle/doctor/health changes;
   - active token rotation refresh/revocation behavior; master-key rotation coverage;
   - backup/restore stop/start/check/reconciliation, upgrade/rollback orchestration for H2MP+bot+protocol v2, uninstall/reinstall preservation and tests.
6. Complete dual-dialect database specification:
   - exact paired DDL/constraint rebuilds/FK actions/triggers/functions/indexes/grants;
   - resolve nullable subscription key/PK uniqueness design;
   - exact PostgreSQL locking/advisory key/retry contract vs SQLite serialization;
   - update migration parity expectations and test plan.
7. Resolve test baseline: run/record baseline H2MP tests on target Linux/WSL/CI environment; provide fixture/failure-injection/real Core/Authd/Agent/PostgreSQL/VM test plan evidence.

## 4. Non-blocking risks (should be tracked; not necessarily Phase 1 blockers if bounded)

- Bot-process compromise can assert Telegram IDs to the peer-authenticated internal API; needs owner/security acceptance and compensating controls (monitor/audit/restrict high-risk operations/web-panel-only token/admin management). This may become blocking for high-risk admin ops if owner does not accept residual risk.
- Stale authd snapshot/in-flight authorization lag for revoked/deleted subscriptions bounded by TTL/sync/kick; must be quantified/tested; security acceptance needed.
- Telegram receipt/attachment unavailability and privacy/retention (third-party Telegram); owner policy accepted no H2MP image/file storage/no permanence guarantee; UX/operational handling still must be validated.
- Manual bank payout/withdrawal external process; second confirmation/audit mitigates but no automated proof of bank transfer.
- Large-install snapshot size/control body limits and performance; verify or adjust with coordinated releases.
- SQLite single-process/WAL concurrency and PostgreSQL production-profile operational prerequisites; document/verify in target environment.
- Receipt/support PII retention and closed-account erasure duration not yet specified; owner may need policy later.
- Future gateway and add-on package pricing are deferred; not Phase 1 blockers.

## 5. Missing evidence

- Original Phase 0 technical audit file absent.
- No executed baseline test logs; no test results at all in Phase 0.2.
- No migration fixture/upgrade/restore evidence on SQLite/PostgreSQL.
- No real Core/Authd/Agent multi-subscription or mixed-version evidence.
- No Telegram disposable-bot/group/File ID/installer-unavailability evidence.
- No installer/systemd/tmpfiles/helper/doctor/bot lifecycle evidence.
- No concurrency/failure-injection/reconciliation evidence for commerce/external effects.
- No PostgreSQL role/grant/PITR/backup evidence for new schema/ledger.
- No audit/secret-canary/security test evidence for new API/confirmation/challenges.

## 6. Recommended order of prerequisite work (documentation/design and verification only; no Phase 1 code until approved)

1. **Fix design blockers first:** normative legacy migration specification + Authd/Agent v2 contract + external-effect recovery state machine + internal API/schema/second-confirmation contract + installer token state/API/helper/unit/tmpfiles spec + dual-dialect DDL/locking contract.
2. **Owner/security decisions:** accept/control residual bot-process trust risk; decide any remaining operational policy (receipt/support retention duration, token rotation refresh behavior, offline-install token entry behavior if any) only if genuinely needed.
3. **Baseline verification:** run existing H2MP tests on target environment and record results; fix/update stale docs/tests expectations only when Phase 1 authorized (documentation corrections can be approved separately).
4. **Protocol/migration proof-of-design tests** (can be non-production proof-of-concept only after authorization; in Phase 0.2 only define them): seeded migration fixtures, SQLite/PG parity, mixed-version Authd/Agent matrix, external-effect failure/reconciliation, real Core/Authd/Agent multi-subscription.
5. **Re-review Phase 0.2/0.3 readiness** with evidence; only then consider Phase 1 authorization.

## 7. Exact acceptance gates for Phase 1

Phase 1 must not start unless all gates are satisfied and owner explicitly authorizes:

- **G-DESIGN:** All critical design corrections above reviewed/approved; Phase 0.1 documents updated or superseded by approved review corrections (not modified by this review itself).
- **G-MIGRATION:** Exact migration/backfill/preflight/post-check/rollback spec approved; fixture/test plan covers all legacy states; no unresolved legacy mapping choices.
- **G-PROTOCOL:** Authd/Agent v2 exact contract/capability/rollout/rollback design approved; old/new compatibility boundary explicit.
- **G-FINANCIAL:** Transaction-aware DB helper/DDL/locking/retry contract and external-effect outbox/recovery/reconciliation design approved; paid-vs-external fulfillment semantics explicit.
- **G-API-SECURITY:** Internal API exact contract/timeouts/idempotency/error/audit/second-confirmation design approved; residual bot trust decision/controls accepted.
- **G-INSTALLER:** Token secret/provisioning/activation/rotation/web-panel/helper/unit/tmpfiles/backup/restore/upgrade design approved.
- **G-DATABASE:** Exact SQLite/PostgreSQL DDL/migration/grants/triggers/FK/locking contract approved; parity test plan defined.
- **G-EVIDENCE:** Baseline tests executed/recorded (or explicitly accepted gaps); no Phase 1 coding without owner approval. No runtime compatibility claim without later evidence.

Phase 1 entry itself should include only authorized Phase 1A scope; Phase 1B/commerce phases require their own gate evidence (`07-test-and-acceptance-matrix.md`, `09-owner-decisions-and-phase0.1-closure.md`, and this document).

## 8. Additional owner decisions genuinely necessary

Most business policies are now resolved. The only owner-level decisions that may be genuinely needed before certain phases (not necessarily before all design work) are:

1. **Residual bot-process trust risk:** whether to accept that a compromised bot process can assert known Telegram admin IDs over the peer-authenticated socket, and which compensating controls (e.g. web-panel-only high-risk actions, additional out-of-band confirmation) are required. This is security acceptance, not a business policy reversal.
2. **Token rotation refresh behavior:** confirm whether token replacement may restart bot (brief downtime) or must be hot-refreshed; design can support both but exact UX/operational policy needs confirmation.
3. **Retention/erasure duration for customer/support PII** (owner policy not specified; receipts/support images remain in Telegram; H2MP metadata retention duration).
4. **Add-on package pricing/list and future gateway provider/callback details** remain deferred by prior owner decision; not Phase 1 blockers.
5. **Receipt/support unavailable fallback UX** if policy details (e.g. how many replacements/retention) need owner preference; core policy already approved.

No other business policy is reopened by this review.

## 9. Final statement

- This is an independent readiness review, **not** an authorization to implement.
- Phase 0.1 design documents were **not modified**.
- No application source, migration, schema, dependency, runtime configuration, service, production data or release was changed.
- No tests were executed.
- **Overall status: `NOT READY`. Phase 1 must not start until the critical blockers/corrections and acceptance gates above are resolved and the owner explicitly authorizes implementation.**
