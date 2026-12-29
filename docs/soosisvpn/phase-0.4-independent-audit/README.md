# SoosisVpn / H2MP — Phase 0.4 Independent Design Audit

**Audit date:** 2026-12-29  
**Activity:** Independent, read-only design audit of the completed Phase 0.3 design corrections.  
**Authorization boundary:** No application source, migration, schema, dependency, runtime configuration, service, production data or existing Phase 0.1/0.2/0.3 document was modified. No tests, migrations, database operations or services were run. No Phase 1 work was started. Only files under `docs/soosisvpn/phase-0.4-independent-audit/` were created.

## 1. Final verdict

**Verdict: `NOT READY`**

Phase 0.3 resolved several Phase 0.2 gaps at a conceptual level, but it does **not** yet meet the Phase 0.4 readiness bar:

- Phase 0.3 is **not internally consistent** in several normative areas (online-session schema, confirmation-token delivery, withdrawal lifecycle, external-effect states, backup scrub policy, retention guarantees).
- Several Phase 0.3 contracts are **not directly compatible with the actual H2MP implementation** (capability validation, SQLite migration runner/FK rebuilds, existing retention/quota SQL, installer/helper/bundle allowlists, backup architecture).
- Several required specifications remain **under-specified or delegated to implementation** (exact credential-hash v2 encoding and proxy lookup, WAL v1/v2 mixed-upload and offline-state migration, exact Bot API schemas, hard-delete operation contract, exact PostgreSQL DDL/dialect translation, deterministic acceptance fixtures).
- No implementation, tests or runtime evidence exists. Runtime behavior remains **NOT VERIFIED**.

**Recommendation:** Do **not** authorize or start Phase 1 implementation from the Phase 0.3 specifications as written. Perform another focused design-correction pass (or explicitly accept/modify the affected decisions), resolve the CRITICAL/HIGH findings below, then re-audit. No runtime compatibility claim should be made.

## 2. Scope and methodology

Audited material:

- `SoosisVpn-H2MP-Project-Blueprint.md` (including Section 29/30 and original body)
- `docs/soosisvpn/README.md`
- All Phase 0.1 authoritative design documents `docs/soosisvpn/01`–`09`
- All Phase 0.2 independent review documents `docs/soosisvpn/phase-0.2-review/README.md` and `01`–`08`
- All Phase 0.3 correction documents `docs/soosisvpn/phase-0.3-design-corrections/README.md` and `01`–`09`
- Actual repository source, migrations, Authd/Agent/Core/Helper/installer/server/store/backup code and implementation docs under `implementation/` and `scripts/`

For every specification examined, the audit recorded the normative requirement, located the actual implementation or migration behavior, compared the proposed design, and tested it conceptually against failure, race, rollback, security and dialect scenarios. Evidence labels used throughout:

- **Verified existing behavior:** directly observed in source/migration code; not runtime executed.
- **Specification-only decision:** stated in Phase 0.3/earlier docs, not implemented.
- **Inference:** reasoned conclusion from the cited evidence.
- **Unverified assumption:** asserted without source/runtime evidence.
- **Missing evidence:** requires execution or an owner decision.

No tests were executed in this audit. Existing tests are cited only as static evidence of intended behavior. Source line references are to the repository state inspected during this audit.

## 3. Critical and high findings (summary)

### CRITICAL

1. **API-02 — Sensitive-operation parameters can store plaintext card data.** Phase 0.3 defines `sensitive_operation_requests.parameters` as a JSON snapshot and accepts `card_number` in the withdrawal request, while only `reseller_withdrawals.card_number_ciphertext` is encrypted. No rule excludes/encrypts card data in `parameters`; this conflicts with the explicit card-encryption requirement and exposes payment/card data in DB/backups/audit tooling. See [`05-bot-api-and-security-audit.md`](05-bot-api-and-security-audit.md).

### HIGH (grouped; detailed in area reports)

- **MIG-01:** SQLite rebuilds of `subscriptions`/`traffic_quotas` are incompatible with the migration runner's single transaction and `foreign_keys=1` when existing child rows reference them; the required FK-safe procedure is not specified.
- **MIG-02:** `online_sessions` schema/migration is contradictory across docs 01, 02 and 06 (`subscription_key` vs `auth_id`/`subscription_id`).
- **MIG-03 / DB-04:** Existing retention rollup SQL (`PruneUsageBefore`) and usage upserts use the old bucket PK/column list without `subscription_key`; after the proposed PK change they fail on `ON CONFLICT` or lose subscription attribution, breaking quota totals.
- **MIG-04:** Hard subscription deletion has no exact API/permission/transaction/FK-order/audit contract despite being required for gifts/refunds.
- **MIG-05:** `accounting_gaps` has no subscription/auth scope; a user-level gap can block all sibling subscriptions, violating isolation; not addressed by Phase 0.3.
- **MIG-06:** Backfill idempotency for cloned access-profile quotas is not exact (new UUIDs/unique indexes; rerun can fail/duplicate).
- **PROTO-01:** Snapshot v2 permits 50,000 identities while existing `MaxSnapshotBytes=2 MiB`, authd `MaxStateBytes=4 MiB`, and control/response limits remain; normative size/batching bound is unresolved.
- **PROTO-02:** Credential hash v2 canonical form/prefix/verifier-version selection and proxy lookup algorithm are left to implementation; existing verifier derivation is user-ID based and authd proxy auth has no subscription ID in the request.
- **PROTO-03:** Agent capability advertisement (`authd-snapshot-v2`, `usage-auth-id-v2`) is rejected by existing `ops.Engine.Heartbeat`/remote enrollment validation (`KnownTaskType` only), with no registry/namespace/schema change specified.
- **PROTO-04:** Protocol version `"2"`/`2.0` conflicts with existing `agentproto.ValidateProtocol` (accepts only `1.x`) and no exact mixed-version negotiation per endpoint is defined.
- **PROTO-05:** Agent WAL v1/v2 mixed upload, cursor transition, offline ledger persistence migration and hash selection are not implementable from the spec.
- **PROTO-06:** Online observation, connection reservation reconciliation, kick target/idempotency and gap isolation remain user-ID-centric in actual code with no exact v2 algorithm/data contract.
- **FIN-01:** Refund/reversal uniqueness and full-order amount constraints are missing from DDL (`refunds` has no per-order uniqueness; ledger has no unique `(refund_id, reversal_of_entry_id)` or cumulative cap).
- **FIN-02:** Split-payment/order/payment/wallet-topup state invariants and exact transaction-aware service APIs/locks are still not fully specified or enforced by DDL.
- **FIN-03:** Withdrawal lifecycle is inconsistent: bot request creates no withdrawal/reserve until web confirmation, yet admin withdrawal decision endpoints require an existing withdrawal ID and post-confirmation processing/paid transitions are not specified.
- **EXT-01:** Outbox `dispatched` rows have no lease/recovery/transition path when an operation task is stuck/failed/cancelled; manual dead-letter retry conflicts with existing `ops` idempotency semantics.
- **EXT-02:** `commerce_notifications` lacks lease/worker/attempt fields while the API requires lease/token/attempt idempotency; notification recovery cannot be implemented as specified.
- **API-01:** Minimum web-panel independent confirmation flow cannot deliver the confirmation token: server stores only hash, returns no token, and requires a token at confirm; no web/independent delivery mechanism is specified.
- **API-04:** Bot API still lacks exact per-operation schemas/types/bounds/limits/errors/audit/idempotency details for many endpoints, despite the claim of exact contracts.
- **OPS-01:** Token rotation `runtime-config` contract is inconsistent (withholding token/desired version vs bot needing to observe desired change/drain) and `runtime/report` is not defined in the API.
- **OPS-02:** Token validation/storage failure/retry state machine is ambiguous (storing unvalidated token vs pending/failed, version creation, fingerprint uniqueness, retry endpoints).
- **OPS-03:** Installer/helper/tmpfiles/unit/bundle/service-user changes remain conceptual; existing release channels/fixed lists/tmpfiles absence and exact file changes are not specified.
- **OPS-04:** Restore/rollback/upgrade orchestration for bot + retention purge/reconciliation is not integrated with actual `RestoreOffline`/`RollbackUpgrade` code paths.
- **DB-01:** SQLite FK/transaction rebuild problem (same as MIG-01; primary database-parity report).
- **DB-02:** PostgreSQL DDL is not executable as written (`GLOB`, `X''`, JSONB casts, forward FK references to `refunds`/`reseller_withdrawals`, missing exact dialect statements).
- **DB-03:** Missing critical DDL constraints/invariants for refunds/reversals, wallet owner integrity, notification leases, outbox task FK, confirmation-token purge semantics and sensitive parameters.
- **DB-05:** Existing `usage_retention_baselines` (user-scoped) and `accounting_gaps` (user-scoped) are not covered by the subscription-aware schema/backfill/parity design.
- **DB-06:** PostgreSQL locking/retry contract is prose only; existing `WithTx` has no retry helper or SQLSTATE mapping and commit-ambiguous semantics are unspecified.
- **RET-01:** Backup scrub policy is contradictory (scrub all seven-day data vs backup may contain in-window data) and no concrete scrub hook exists in actual SQLite `VACUUM INTO` or PostgreSQL `pg-backup.sh` paths.
- **RET-02:** Seven-day maximum retention is not guaranteed across service downtime, backups, WAL/PITR and unresolved operational rows; the policy acknowledges residual retention but still presents a maximum guarantee.
- **RET-03:** Sensitive-operation token-hash purge conflicts with `confirmation_token_hash TEXT NOT NULL`; parameters/card and token/attempt retention semantics are inconsistent.
- **TEST-01:** Acceptance matrix is too coarse/non-deterministic and omits tests for the newly identified failure modes (FK rebuild, retention SQL/PK, capability validation, token delivery, plaintext card parameters, refund uniqueness, notification leases, backup scrub/PITR).

## 4. Area readiness summary

| Audit area | Report | Audit assessment |
|---|---|---|
| A. Legacy migration and multiple subscriptions | [`01-migration-and-subscription-audit.md`](01-migration-and-subscription-audit.md) | **NOT READY** — exact schema/backfill/FK/idempotency/API gaps |
| B. Authd / Agent / Core protocol v2 | [`02-authd-agent-core-protocol-audit.md`](02-authd-agent-core-protocol-audit.md) | **NOT READY** — capability/version/credential/WAL/offline/online gaps |
| C. Financial correctness and transaction boundaries | [`03-financial-correctness-audit.md`](03-financial-correctness-audit.md) | **NOT READY** — DDL constraints/lifecycle/transaction-aware API gaps |
| D. External-effect outbox and recovery | [`04-external-effects-and-recovery-audit.md`](04-external-effects-and-recovery-audit.md) | **NOT READY** — dispatched/notification lease/retry/state machine gaps |
| E. Internal Bot API and security | [`05-bot-api-and-security-audit.md`](05-bot-api-and-security-audit.md) | **NOT READY** — token delivery, card parameter exposure, exact contract gaps |
| F. Installer, secrets and service operations | [`06-installer-secrets-and-operations-audit.md`](06-installer-secrets-and-operations-audit.md) | **NOT READY** — runtime-config/rotation, tmpfiles/helper/bundle/restore gaps |
| G. SQLite / PostgreSQL parity | [`07-database-parity-audit.md`](07-database-parity-audit.md) | **NOT READY** — dialect DDL, FK rebuilds, constraints, locking/retry gaps |
| H. Seven-day retention and data erasure | [`08-retention-and-data-erasure-audit.md`](08-retention-and-data-erasure-audit.md) | **NOT READY** — backup/WAL guarantee, token/parameter retention, scrub contradictions |
| I. Acceptance tests and readiness | [`09-acceptance-tests-and-readiness-audit.md`](09-acceptance-tests-and-readiness-audit.md) | **NOT READY** — coarse matrix, missing failure-mode tests, no evidence |

Consolidated findings and owner decisions are in [`10-consolidated-findings-and-owner-decisions.md`](10-consolidated-findings-and-owner-decisions.md).

## 5. Key conclusions requested by the mission

- **Are Phase 0.3 specifications internally consistent?** **No.** See MIG-02, EXT-01/EXT-02, API-01/API-03, RET-01/RET-03, DB-03/DB-04, PROTO-01/PROTO-05.
- **Do they match the existing H2MP architecture?** **Partially, not sufficiently.** Direction is compatible, but exact contracts conflict with actual code in capability validation (PROTO-03), protocol version validation (PROTO-04), SQLite migration/FK behavior (MIG-01/DB-01), existing retention/accounting SQL (MIG-03/DB-04), installer/helper/bundle fixed lists (OPS-03), and backup/restore paths (OPS-04/RET-01).
- **Is design correction still needed?** **Yes.** Resolve all CRITICAL/HIGH findings and owner/legal decisions before implementation.
- **Is Phase 1 recommended?** **No.** Not from these specifications. Re-audit after corrections; runtime evidence remains a separate gate.
- **Any changes made to source/migrations/runtime/services/data?** **No.** Only this audit directory was created.

## 6. Audit reports

1. [`01-migration-and-subscription-audit.md`](01-migration-and-subscription-audit.md)
2. [`02-authd-agent-core-protocol-audit.md`](02-authd-agent-core-protocol-audit.md)
3. [`03-financial-correctness-audit.md`](03-financial-correctness-audit.md)
4. [`04-external-effects-and-recovery-audit.md`](04-external-effects-and-recovery-audit.md)
5. [`05-bot-api-and-security-audit.md`](05-bot-api-and-security-audit.md)
6. [`06-installer-secrets-and-operations-audit.md`](06-installer-secrets-and-operations-audit.md)
7. [`07-database-parity-audit.md`](07-database-parity-audit.md)
8. [`08-retention-and-data-erasure-audit.md`](08-retention-and-data-erasure-audit.md)
9. [`09-acceptance-tests-and-readiness-audit.md`](09-acceptance-tests-and-readiness-audit.md)
10. [`10-consolidated-findings-and-owner-decisions.md`](10-consolidated-findings-and-owner-decisions.md)
