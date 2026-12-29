# SoosisVpn Phase 0.3 — Design Corrections and Closure Index

> **Phase 0.7 retention correction (authoritative):** The seven-day retention policy in this directory was an assistant misunderstanding, was **never owner-approved**, and is **withdrawn**. No retention period or automatic deletion/scrub/post-restore purge is imposed; retention is unresolved owner/legal decision `OD-14` with safe default retain. `07-retention-data-erasure-policy.md` is historical only and has no normative effect. See `../phase-0.7-final-design-remediation/13-retention-policy-correction.md`. Phase 0.7 also supersedes conflicting Phase 0.3 text in the areas it specifies (quota origin_key, hard delete, withdrawal version, activation states, protocol negotiation/transport, API DTOs, installer/systemd, acceptance tests).

> **Phase 0.5 authority note (added 2026-12-29; retention portions withdrawn by Phase 0.7):** Phase 0.4 independent audit findings are remediated in `docs/soosisvpn/phase-0.5-design-remediation/`. For any conflict in a specified area, the Phase 0.5 remediation documents prevail over this Phase 0.3 document set. Specific superseded sections: `01` §4-§6 (FK-safe migration, gaps/baselines, hard delete, deterministic clone); `02` (snapshot batching/limits, credential hash v2/multiple credentials, capability registry, version `1.0`/`2.0`, WAL/offline v1/v2, online/gap/sweep); `03`/`04` (outbox/notification leases, withdrawal/refund/overpayment lifecycle, confirmation delivery, card encryption, exact API); `05` (token state machine, runtime-config/report, installer/helper/tmpfiles/bundle/restore hooks); `06` (complete paired SQLite/PostgreSQL DDL/constraints/triggers); `07` (backup scrub/retention guarantee/token purge); `08` (deterministic test matrix); `09` (owner decisions). Historical content is preserved; do not use conflicting Phase 0.3 text as implementation authority.

**Activity type:** Documentation/design correction only. No application source, migration, schema, dependency, runtime configuration, service, production data or release was modified. No Phase 1 work started. No tests were executed.

**Status in this set:** every deliverable is **Specified**, **Not implemented**, **Not tested**, and **Not verified** at runtime. Existing source references are static evidence of current behavior only.

## 1. Purpose and scope

Phase 0.2 independent review (`../phase-0.2-review/`) concluded **Overall NOT READY** due to six critical design blockers. Phase 0.3 produces normative, implementable corrections for those blockers, incorporates the new owner decisions, and provides measurable acceptance tests. It does not implement any part of Phase 1.

New owner decisions incorporated in Phase 0.3:

1. **Independent confirmation for sensitive operations:** the Telegram bot may initiate sensitive operations, but final confirmation must occur through the H2MP web panel or an independent confirmation channel; the bot alone cannot finalize refunds, representative withdrawals, overpayment resolution, payment decisions, wallet adjustments or other financial/irreversible subscription operations. Minimum v1 implementation uses authenticated H2MP web panel session + step-up + bound one-time confirmation token with expiry, replay protection and audit (doc 04).
2. **Token rotation v1:** controlled `h2mp-bot` service restart (drain, exit, systemd restart), no hot reload; old active token remains authoritative until new token reports healthy; safe in-flight handling and rollback to previous valid token when still valid (doc 05).
3. **Retention correction (Phase 0.7):** The seven-day temporary/support retention policy previously listed here was an assistant misunderstanding, was **never owner-approved**, and is **withdrawn**. No automatic deletion, sweep, backup scrub or post-restore purge is imposed; no retention period is invented. Financial/security/audit records and receipt metadata are retained; receipt images are never stored in H2MP; support attachment architecture is unchanged. Non-financial retention/deletion is unresolved owner/legal decision `OD-14`. The Phase 0.3 doc 07 text is historical/withdrawn.

Previously approved owner decisions remain unchanged and are treated as fixed requirements (see `../README.md` and active decisions in `../09-owner-decisions-and-phase0.1-closure.md`).

## 2. Conflict authority map (do not silently rewrite prior findings)

Historical Phase 0.1 design docs and Phase 0.2 review docs are preserved unchanged. Where a Phase 0.1/0.2 statement conflicts with a more precise Phase 0.3 correction, the Phase 0.3 correction is authoritative for that specified area, and the conflict is identified below.

| Area | Authoritative Phase 0.3 document | Supersedes / clarifies | Conflict note |
|---|---|---|---|
| Legacy migration | [`01-legacy-migration.md`](01-legacy-migration.md) | `../03-multiple-subscriptions-design.md` ambiguous migration/credential/quota/status mapping; Phase 0.2 review Area A | Exact preflight, deterministic mapping (status/expiry/quota/credential/usage/online/reservation), idempotent Go backfill in `data_migrations`, post-checks and restore-only rollback |
| Authd/Agent v2 protocol | [`02-authd-agent-v2-protocol.md`](02-authd-agent-v2-protocol.md) | `../03-multiple-subscriptions-design.md` protocol sketches; `../01-final-architecture.md` conceptual identity; Phase 0.2 review Area B | Exact snapshot/CP decision/usage/online/offline/kick v2 schemas and validators; duplicate usernames allowed with distinct verifiers; AuthID=subscription ID; capability gating; CP-first rollout + legacy compatibility adapter; no in-place downgrade |
| External-effect recovery | [`03-external-effect-recovery.md`](03-external-effect-recovery.md) | `../02-database-and-financial-design.md` claim of no paid-but-unfulfilled state; generic transaction-aware effect language | Separates commercial settlement, external enforcement, notification delivery; `external_effect_outbox` schema/worker/lease/backoff/dead-letter/reconciliation/compensation/operator API |
| Bot API and security | [`04-internal-bot-api-security.md`](04-internal-bot-api-security.md) | `../04-internal-api-contract.md` conceptual endpoints; `../06-security-and-threat-model.md`; Phase 0.2 review Area D | Exact schemas/bounds/limits/errors/idempotency/audit actor mapping; sensitive operations only finalized through independent web/independent confirmation; bot API has no finalization endpoint |
| Installer/token/operations | [`05-installer-token-operations.md`](05-installer-token-operations.md) | `../05-installer-and-operations.md` token/lifecycle outlines; Phase 0.2 review Area E | Encrypted token versions/state, wizard/web provisioning without argv/env/log, controlled restart rotation/rollback, tmpfiles/unit/helper/bundle/doctor/health/backup-restore/upgrade/uninstall changes |
| Database DDL/parity | [`06-database-ddl-parity.md`](06-database-ddl-parity.md) | `../02-database-and-financial-design.md` conceptual schema; Phase 0.2 review Area F | Exact SQLite/PostgreSQL DDL/constraints/indexes/rebuilds for all changed and new tables; non-null subscription key; append-only triggers/role revokes; locking/retry contract; parity tests |
| Retention/erasure | [`07-retention-data-erasure-policy.md`](07-retention-data-erasure-policy.md) | Historical only; seven-day policy withdrawn by Phase 0.7 | **Withdrawn:** never owner-approved; no automatic deletion/scrub/purge; safe default retain; owner decision `OD-14`; financial/essential records retained; receipt/support architecture unchanged |
| Acceptance tests | [`08-acceptance-test-matrix.md`](08-acceptance-test-matrix.md) | Consolidates Phase 0.2 `../phase-0.2-review/07-test-and-acceptance-matrix.md` plus retention tests | All scenarios Specified / not implemented / not tested / not runtime verified |
| Remaining decisions/risks | [`09-remaining-owner-decisions-and-risks.md`](09-remaining-owner-decisions-and-risks.md) | Extends `../08-open-issues-and-risks.md` | Owner/legal decisions and residual technical risks; Phase 0.3 closure gates |

## 3. Critical blocker closure status (design level vs evidence)

| Phase 0.2 blocker | Phase 0.3 resolution | Specified | Implemented | Tested | Runtime verified |
|---|---|---|---|---|---|
| 1. Legacy multi-subscription migration | Doc 01 exact preflight/mapping/backfill/post-check/rollback | Yes | No | No | No |
| 2. Authd/Agent subscription-aware v2 protocol | Doc 02 exact wire contracts, validation, capabilities, mixed-version matrix, rollout/rollback | Yes | No | No | No |
| 3. External-effect outbox/recovery/reconciliation/compensation | Doc 03 three-state model, outbox, lease/retry/dead-letter, reconciliation, operator API, compensation | Yes | No | No | No |
| 4. Internal bot API/security/idempotency/audit/independent confirmation | Doc 04 exact schemas/limits/errors/idempotency, audit mapping, confirmation token lifecycle | Yes | No | No | No |
| 5. Installer/token provisioning/validation/rotation/isolation/backup/restore | Doc 05 token versions, provisioning paths, controlled restart rotation/rollback, service/ops changes | Yes | No | No | No |
| 6. Exact SQLite/PostgreSQL DDL/constraints/locking/append-only/parity | Doc 06 exact DDL/rebuilds/indexes/triggers/grants/locking/retry/parity tests | Yes | No | No | No |

**Design blocker status:** resolved at specification level by Phase 0.3. **Implementation readiness / production readiness:** remains **NOT READY / NOT VERIFIED** because no code, migrations, tests or runtime evidence exist. Phase 0.3 completion does not authorize Phase 1; explicit owner approval is required.

## 4. Document index

| Document | Deliverable |
|---|---|
| [`01-legacy-migration.md`](01-legacy-migration.md) | Normative v17→multi-subscription preflight, deterministic mapping, idempotent backfill (`data_migrations`), post-checks, rollback/recovery |
| [`02-authd-agent-v2-protocol.md`](02-authd-agent-v2-protocol.md) | Normative Authd snapshot v2, CP decision v2, Agent usage/online/offline/kick v2, validation, capabilities, mixed-version/rollout/rollback |
| [`03-external-effect-recovery.md`](03-external-effect-recovery.md) | Normative commercial/external/notification state separation, outbox worker/lease/retry/dead-letter/reconciliation/compensation/operator visibility |
| [`04-internal-bot-api-security.md`](04-internal-bot-api-security.md) | Normative bot Unix-socket API schemas/limits/errors/idempotency/audit actor mapping and independent confirmation lifecycle |
| [`05-installer-token-operations.md`](05-installer-token-operations.md) | Normative token store/validation/provisioning, web-panel routes, controlled restart rotation/rollback, service isolation, ops lifecycle |
| [`06-database-ddl-parity.md`](06-database-ddl-parity.md) | Normative SQLite/PostgreSQL DDL, constraints, indexes, rebuilds, triggers/grants, locking/retry, parity requirements |
| [`07-retention-data-erasure-policy.md`](07-retention-data-erasure-policy.md) | Historical seven-day retention document — **withdrawn by Phase 0.7** (never owner-approved; no automatic deletion; see `../phase-0.7-final-design-remediation/13-retention-policy-correction.md`) |
| [`08-acceptance-test-matrix.md`](08-acceptance-test-matrix.md) | Consolidated measurable acceptance matrix (migration, auth, finance, security, ops, notifications, retention, parity) and evidence/status rules |
| [`09-remaining-owner-decisions-and-risks.md`](09-remaining-owner-decisions-and-risks.md) | Remaining owner/legal decisions, residual technical risks, closure status and Phase 1 gate |

## 5. Historical documents and evidence limitations

- `../phase-0.2-review/` remains untouched historical review evidence.
- `../01`–`../09` Phase 0.1 design documents were not edited during Phase 0.3; where they conflict, this set is authoritative as mapped in §2.
- `SoosisVpn-H2MP-Project-Blueprint.md` is updated with an English Section 30 pointer/owner decisions only; original blueprint body remains.
- The original separate Phase 0 technical audit file was not present in the repository; this limitation remains documented.
- No tests were executed in Phase 0.0/0.1/0.2/0.3. No runtime verification of SQLite/PostgreSQL migrations, locking, Linux sockets/systemd, Authd/Agent/Core, Telegram or backups exists. Static source inspection does not constitute runtime verification.

## 6. Next gate

1. Owner reviews Phase 0.3 corrections and decides remaining owner/legal items (notably retention/legal periods, backup/PITR residual policy, delivery-while-pending policy, legacy credential/new-subscription behavior, independent channel beyond web panel, bot residual trust acceptance, add-on/gateway pricing).
2. Owner explicitly authorizes Phase 1 scope. Until then, no implementation starts.
3. Implementation must pair each contract with automated tests and runtime evidence specified in doc 08; statuses may only be upgraded with evidence.
