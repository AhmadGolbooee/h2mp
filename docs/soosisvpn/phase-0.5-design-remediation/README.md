# SoosisVpn Phase 0.5 — Design Remediation and Closure

> **Phase 0.7 authority note (normative):** Phase 0.7 (`../phase-0.7-final-design-remediation/`) is the final normative design authority and supersedes conflicting Phase 0.5 text (quota `origin_key`, hard delete, withdrawal version, activation `disabled`, protocol negotiation/transport limits, API DTOs, installer/systemd, acceptance tests). **Retention correction:** the seven-day retention policy was an assistant misunderstanding, never owner-approved, and is withdrawn; no automatic deletion/scrub is imposed; see Phase 0.7 `13-retention-policy-correction.md` and `OD-14`. Phase 0.6 audit is preserved unchanged; Phase 1 remains unauthorized.

**Status:** Documentation/design remediation only. No application source, migration, schema, dependency, runtime configuration, service, database or production data was changed. No tests or migrations were executed. Runtime remains **NOT VERIFIED**. Phase 1 is **not authorized**.

**Final Phase 0.5 verdict: `READY FOR INDEPENDENT RE-AUDIT`**

## 1. Purpose and scope

Phase 0.5 resolves every Phase 0.4 independent audit finding at specification level and produces a coherent, implementation-oriented contract for SoosisVpn integration with H2MP. The Phase 0.4 audit documents under `docs/soosisvpn/phase-0.4-independent-audit/` are preserved unchanged.

Scope of this remediation:

- Exact SQLite/PostgreSQL schema and migration procedure, including FK-safe rebuilds, retention/usage SQL changes, hard-delete contract, subscription-aware gaps/baselines, deterministic backfill, constraints and triggers.
- Complete Authd/Agent/Core protocol v2: bounded snapshot batches, credential hash v2/versioning/proxy lookup, multiple credential kinds, capability registry, per-endpoint version negotiation, WAL v1/v2 migration, offline ledger v2, online/reservation/kick/gap/sweep isolation.
- Financial correctness: transaction-aware service contracts, refund/reversal constraints, split-payment invariants, coherent withdrawal lifecycle, overpayment resolution defaults, notification/outbox state machines.
- Bot API/security: deliverable independent confirmation without reusable plaintext storage, encrypted card secrets separated from generic parameters, complete API/DTO/limits/errors/idempotency/audit contract, residual bot trust controls.
- Installer/token/operations: exact token state machine, runtime-config/runtime-report/drain handshake, tmpfiles/unit/bundle/helper/service-user/socket changes, restore/rollback/upgrade hooks, master-key rotation and getMe redaction.
- Retention/backup: historical Phase 0.5 seven-day policy/scrub/guarantee scope is **withdrawn by Phase 0.7** (never owner-approved; no automatic deletion/scrub/purge; safe default retain; `OD-14`); Phase 0.7 doc 13/07 §3 are authoritative.
- Deterministic acceptance matrix mapped to requirements/source components and readiness gate.

## 2. Authority map and conflict handling

| Area | Authoritative Phase 0.5 document | Supersedes / amends |
|---|---|---|
| Migration, schema, DDL, backfill, hard delete, gaps/baselines | [`01-migration-and-database-remediation.md`](01-migration-and-database-remediation.md) | Phase 0.3 `01`, `06`; Phase 0.1 `02`/`03` migration sections |
| Authd/Agent/Core protocol v2 | [`02-authd-agent-protocol-remediation.md`](02-authd-agent-protocol-remediation.md) | Phase 0.3 `02`; Phase 0.3 `06` online/gap/bucket changes |
| Financial contracts, withdrawal/refund/overpayment, outbox/notifications | [`03-financial-and-external-effects-remediation.md`](03-financial-and-external-effects-remediation.md) | Phase 0.3 `03`, `04`; Phase 0.3 `06` financial/outbox tables |
| Bot API, security, confirmation, API schemas | [`04-bot-api-and-security-remediation.md`](04-bot-api-and-security-remediation.md) | Phase 0.3 `04`; conflicting Phase 0.3 `05`/`07` token/card flow |
| Installer, token, operations, backup/restore hooks | [`05-installer-token-operations-remediation.md`](05-installer-token-operations-remediation.md) | Phase 0.3 `05`; conflicting Phase 0.3 `04` runtime-config |
| Seven-day retention, scrub, backup/restore/PITR | [`06-retention-and-backup-remediation.md`](06-retention-and-backup-remediation.md) | **Withdrawn by Phase 0.7** (never owner-approved); no automatic deletion/scrub/purge; safe default retain per `OD-14`; Phase 0.7 `13-retention-policy-correction.md` and `07` §3 prevail |
| Finding disposition | [`finding-traceability-matrix.md`](finding-traceability-matrix.md) | All Phase 0.4 audit findings |
| Genuine owner/legal decisions | [`owner-decisions.md`](owner-decisions.md) | Phase 0.4 OD-01..OD-15 |
| Deterministic tests | [`acceptance-test-matrix.md`](acceptance-test-matrix.md) | Phase 0.3 `08`; Phase 0.2 `07` |
| Phase 1 prerequisites | [`implementation-readiness-gate.md`](implementation-readiness-gate.md) | Phase 0.2 `08`; Phase 0.3 `09` |

**Conflict rule:** For any conflict in a specified area, the Phase 0.5 document prevails over Phase 0.3, Phase 0.2 and Phase 0.1 documents. Phase 0.3 documents receive a top-level Phase 0.5 authority note where modified; their historical content is not silently rewritten except for direct contradiction notes. Phase 0.4 audit findings remain preserved as historical evidence.

## 3. Owner decisions preserved (not reopened)

- H2MP remains the sole source of truth for users, subscriptions, quotas and usage.
- One H2MP User may own multiple independent subscriptions.
- Sensitive operations may be initiated through Bot but final confirmation must occur through the H2MP web panel or an independent channel.
- Bot token rotation uses a controlled service restart in v1 (no hot reload).
- **RETENTION CORRECTION (Phase 0.7):** The seven-day retention policy was an assistant misunderstanding, was never owner-approved, and is withdrawn. No retention period or automatic deletion/scrub is imposed; non-financial retention/deletion is unresolved owner/legal decision `OD-14` (safe default retain).
- User accounts, subscriptions/orders/payments/financial ledger/rewards/commissions/refunds/withdrawals and essential audit records are retained; receipt/support attachment architecture is unchanged.
- Receipt images are never stored permanently in H2MP.
- Internet payment gateway remains disabled in v1.
- Approved financial calculation/settlement rules remain unchanged (10%/10%/30%, floor toman, actual paid after discount, split settlement once, no rewards on top-ups/gifts, full-order refunds only v1, overpayment never auto-credited/rewarded, negative/debt settlement, etc.).

## 4. Closure status

- **Specified:** Yes — all Phase 0.4 CRITICAL/HIGH findings and correctness/security/compatibility MEDIUM findings are resolved in the Phase 0.5 normative documents; LOW/terminology items addressed in consistency cleanup.
- **Implemented:** No.
- **Tested:** No.
- **Runtime verified:** No.
- **Remaining unresolved owner/legal decisions:** documented in `owner-decisions.md`; they do not require reopening approved decisions and are production/phase gates, not design blockers.
- **Phase 1:** Not authorized. `READY FOR INDEPENDENT RE-AUDIT` does not authorize implementation; explicit owner approval after independent re-audit is required.

## 5. Documents

1. [`01-migration-and-database-remediation.md`](01-migration-and-database-remediation.md)
2. [`02-authd-agent-protocol-remediation.md`](02-authd-agent-protocol-remediation.md)
3. [`03-financial-and-external-effects-remediation.md`](03-financial-and-external-effects-remediation.md)
4. [`04-bot-api-and-security-remediation.md`](04-bot-api-and-security-remediation.md)
5. [`05-installer-token-operations-remediation.md`](05-installer-token-operations-remediation.md)
6. [`06-retention-and-backup-remediation.md`](06-retention-and-backup-remediation.md)
7. [`finding-traceability-matrix.md`](finding-traceability-matrix.md)
8. [`owner-decisions.md`](owner-decisions.md)
9. [`acceptance-test-matrix.md`](acceptance-test-matrix.md)
10. [`implementation-readiness-gate.md`](implementation-readiness-gate.md)
