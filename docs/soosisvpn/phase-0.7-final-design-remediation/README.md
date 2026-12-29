# SoosisVpn / H2MP — Phase 0.7 Final Design Remediation

**Phase:** 0.7 — final documentation-only design remediation  
**Date:** 2026-12-29  
**Authority:** Phase 0.7 is the final normative design authority for all areas it specifies. It supersedes conflicting Phase 0.5, Phase 0.3, Phase 0.2 and Phase 0.1 text. Phase 0.4 and Phase 0.6 independent audit reports remain preserved unchanged as historical evidence.

## 1. Mandatory boundaries observed

- No application code, Go/TypeScript/Vue source, SQL migration, shell script, systemd unit, installer, dependency, configuration, database, service or production state was created or modified.
- No migrations, tests, PostgreSQL execution, installer, systemd validation, Telegram integration or runtime verification was executed.
- No commits, tags, releases or pushes were created.
- Phase 1 was not started and is **not authorized**.
- Only project documentation under `docs/soosisvpn/` and the required Blueprint/index corrections were created or modified.
- Existing historical audit reports (`phase-0.4-independent-audit/`, `phase-0.6-independent-reaudit/`) were preserved unchanged.

## 2. Purpose and method

Phase 0.6 identified 15 partially resolved Phase 0.4 findings and 8 new material findings (`NEW-01`–`NEW-08`), and raised a separate owner correction: the so-called seven-day retention policy was introduced by assistant misunderstanding, was never an owner-approved requirement, and must not be imposed.

Phase 0.7:

1. Re-read the Blueprint, Phase 0.1–0.5 normative documents, Phase 0.6 audit and actual H2MP source/migrations as static evidence.
2. Resolved every one of the 15 partial findings with explicit contracts: data structures, constraints, state transitions, error behavior, recovery and acceptance tests.
3. Resolved all 8 new findings with complete implementation-level specifications.
4. Performed a systematic user-ID/subscription identity dependency audit across every affected path.
5. Corrected the mistaken seven-day retention policy across project documentation: removed owner-approval claims, withdrew all seven-day deletion/scrub/post-restore-purge requirements, imposed no retention period or automatic deletion, and recorded retention as an explicit owner/legal decision.
6. Completed the acceptance-test specification, cross-document consistency review, owner-decision register, traceability matrix and closure report.

All resolutions are design-level only. **Runtime and implementation verification remain NOT VERIFIED.**

## 3. Final finding status summary

| Category | Count | Final design status |
|---|---:|---|
| Phase 0.6 partially resolved Phase 0.4 findings | 15 | **RESOLVED** at design level |
| Phase 0.6 new findings (`NEW-01`–`NEW-08`) | 8 | **RESOLVED** at design level |
| Phase 0.6 verified-resolved Phase 0.4 findings (carried forward, including retention-affected re-baseline) | 63 | **RESOLVED** at design level |
| Retention correction (withdrawn seven-day policy) | 1 | **RESOLVED** design correction; retention period itself **OWNER DECISION REQUIRED** (`OD-14`) |
| Remaining owner/legal decisions | 9 | **OWNER DECISION REQUIRED** / production or later-phase gates |

### 15 partial findings now resolved

`MIG-04`, `MIG-08`, `PROTO-01`, `PROTO-05`, `PROTO-06`, `FIN-03`, `API-03`, `API-04`, `OPS-01`, `OPS-02`, `OPS-03`, `OPS-06`, `OPS-09`, `TEST-01`, `TEST-04`.

### 8 new findings now resolved

- **NEW-01 (HIGH):** quota migration coexistence/new-subscription initialization — resolved with `origin_key` quota identity, deterministic preservation of both user and access-profile quotas, idempotent backfill and subscription quota cloning.
- **NEW-02 (HIGH):** protocol v2 negotiation deadlock — resolved with v1-compatible HTTP header capability advertisement/opt-in bootstrap; no old component ever receives new JSON fields before negotiation.
- **NEW-03 (HIGH):** bot token activation/deactivation — resolved with `disabled` state added to DDL, no token served in `pending_activation`, exact runtime-config/token-serving matrix, controlled restart/drain behavior and deterministic rollback.
- **NEW-04 (HIGH):** admin/customer detail API DTOs — resolved with complete typed DTOs, pagination, authorization, errors and sensitive-field exclusion.
- **NEW-05 (MEDIUM):** offline state 4 MiB/WAL 16 MiB limits — resolved with bounded sharded offline state, split v1/v2 WAL files, explicit caps, backpressure and fail-closed behavior.
- **NEW-06 (HIGH):** unresolved normative questions — all identified tentative text replaced with definitive rules; retention text withdrawn; historical docs marked superseded.
- **NEW-07 (MEDIUM):** systemd directives — `StartLimit*` moved to `[Unit]`, complete unit/ordering/restart/shutdown contract and validation requirements defined.
- **NEW-08 (MEDIUM):** remote authd-state transport — resolved with v2 manifest + bounded batch endpoints, route-specific limits, timeouts, integrity and all-or-nothing apply; legacy v1 remains 64 KiB compatible.

## 4. Retention policy correction (owner correction)

The seven-day application-data retention policy is **withdrawn**. It was not an owner-approved requirement. Phase 0.7:

- Removed statements claiming owner approval from the Blueprint, Phase 0.3 and Phase 0.5 documents and added explicit withdrawal/supersession notes.
- Imposes **no retention period, no automatic deletion rule, and no backup scrub/post-restore purge**.
- Preserves financial, security and audit records and does not propose deleting them without an approved requirement.
- Retains the existing receipt/support attachment architecture unchanged (receipt images never stored in H2MP; support attachments by Telegram File ID only; metadata retained).
- Records non-financial data retention/deletion as unresolved owner/legal decision **`OD-14`**, with safe default **retain**.
- Clears confirmation token hashes/encrypted card secrets on terminal/expiry as a security requirement (not a data-retention schedule).

See [`13-retention-policy-correction.md`](13-retention-policy-correction.md) and [`10-owner-decisions-and-unresolved-items.md`](10-owner-decisions-and-unresolved-items.md).

## 5. Preserved owner-approved business decisions

Not reopened or changed: H2MP single source of truth; multiple independent subscriptions per H2MP User; approved product/gift/payment/wallet/commission/refund/representative rules; two-step confirmation for sensitive financial operations via web panel or independent channel; controlled `h2mp-bot` service restart for v1 token rotation; dedicated Unix socket + Peer Credentials; independent unprivileged bot service; payment gateway disabled in v1; receipt images remain in Telegram and are never stored permanently in H2MP; existing H2MP notification system unchanged; legacy user-bound credentials preserved; financial and essential audit records retained.

## 6. Final status

| Dimension | Status |
|---|---|
| Design remediation (15 partial + 8 new findings) | **RESOLVED** at specification level |
| Retention correction | **RESOLVED** (policy withdrawn); retention decision **OWNER DECISION REQUIRED** (`OD-14`) |
| Implementation | **NOT IMPLEMENTED** |
| Tests | **SPECIFIED ONLY — NOT IMPLEMENTED / NOT EXECUTED** |
| Runtime / PostgreSQL / systemd / Telegram / installer | **NOT VERIFIED** |
| Phase 1 | **NOT AUTHORIZED** |
| Readiness for fresh independent Phase 0.8 audit | **READY FOR INDEPENDENT PHASE 0.8 DESIGN AUDIT** (design level only) |

**This is not a declaration of implementation readiness.** Phase 0.8 must independently re-audit the Phase 0.7 contracts and retention correction; Phase 1 remains unauthorized until explicit owner authorization after that audit.

## 7. Documents

1. [`01-partial-findings-remediation.md`](01-partial-findings-remediation.md)
2. [`02-new-findings-remediation.md`](02-new-findings-remediation.md)
3. [`03-user-subscription-identity-audit.md`](03-user-subscription-identity-audit.md)
4. [`04-protocol-and-transport-final-contract.md`](04-protocol-and-transport-final-contract.md)
5. [`05-database-and-migration-final-contract.md`](05-database-and-migration-final-contract.md)
6. [`06-bot-api-and-token-lifecycle-final-contract.md`](06-bot-api-and-token-lifecycle-final-contract.md)
7. [`07-installer-and-operations-final-contract.md`](07-installer-and-operations-final-contract.md)
8. [`08-acceptance-test-matrix.md`](08-acceptance-test-matrix.md)
9. [`09-cross-document-consistency-review.md`](09-cross-document-consistency-review.md)
10. [`10-owner-decisions-and-unresolved-items.md`](10-owner-decisions-and-unresolved-items.md)
11. [`11-finding-traceability-matrix.md`](11-finding-traceability-matrix.md)
12. [`12-phase-0.7-closure-report.md`](12-phase-0.7-closure-report.md)
13. [`13-retention-policy-correction.md`](13-retention-policy-correction.md)
