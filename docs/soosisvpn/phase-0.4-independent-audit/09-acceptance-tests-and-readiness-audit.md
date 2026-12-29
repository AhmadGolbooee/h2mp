# 09 — Acceptance Tests and Implementation Readiness Audit

**Area verdict: `NOT READY`**  
**Evidence status:** static inspection of test/documentation only; no test executed. **NOT VERIFIED.**

## 1. Existing test baseline and Phase 0.3 matrix

- Existing repository tests cover migrations/parity/checksums, store contracts, authd snapshot/offline decisions, Agent WAL/accounting, connection limits, installer/unit validation, backup/restore, retention, etc.; Phase 0.2 review 07 lists them as static evidence only and notes they encode single-active/user-scoped assumptions. None were executed in Phase 0.0–0.3.
- Phase 0.3 `08-acceptance-test-matrix.md` consolidates rows `MIG-01/02`, `AUTH-01..04`, `FIN-01..07`, `SEC-01/02`, `OPS-01..04`, `NOTIF-01`, `RET-01..10`, `PAR-01`; all rows are marked “Specified; not implemented/tested/verified.” Phase 0.2 matrix `MS-01..MS-20` was broader/detailed in some areas (e.g., multi-node sync, independent connection limits, subscription deletion, notification dedupe/reset) but also not executed.
- Acceptance matrix is a useful direction, but does not satisfy “measurable, deterministic, reproducible, mapped to actual code components, capable of detecting identified failure modes, sufficient to establish release readiness.”

## 2. Findings

### TEST-01 — HIGH — Acceptance matrix is too coarse and omits identified failure modes
- **Affected document/section:** `08-acceptance-test-matrix.md` §1-§2; compare Phase 0.2 `07-test-and-acceptance-matrix.md`; all area findings.
- **Source evidence:** Rows are broad combined scenarios (e.g. `MIG-01` combines preflight, backup, DDL, backfill, all legacy status combinations, quota/usage equivalence, checksums/parity, warning report in one row; `AUTH-03` combines two subscriptions, limited/unlimited, CP up/down, WAL v1/v2, offline reports, expiry/revoke/delete, reconnect/reconcile). No exact fixture schemas, SQL rows, expected DB state/table snapshots, command lines, timeouts/thresholds, or mapping to specific code components/test files are provided. Missing explicit test rows for:
  - SQLite parent-table FK rebuild with populated child rows (`MIG-01/02` does not assert FK-off/transaction procedure);
  - `online_sessions` schema/backfill mismatch and `accounting_gaps` sibling isolation;
  - post-migration retention rollup `PruneUsageBefore` with new bucket PK and quota totals;
  - `PruneUsageBefore`/usage `ON CONFLICT` compatibility on SQLite/PostgreSQL;
  - capability advertisement rejection by `ops.Engine`/enrollment;
  - protocol version `2.0`/`2` validation/negotiation and old/new strict decoder paths;
  - credential hash v2 canonical/prefix/proxy lookup and multiple active credential kinds per subscription;
  - WAL v1/v2 mixed pending/acked events and offline ledger persisted-state migration;
  - independent confirmation token delivery (web-panel admin obtaining token), card plaintext in `sensitive_operation_requests.parameters`, withdrawal request/confirmation/paid lifecycle, overpayment resolution financial outcome;
  - refund/reversal DB uniqueness/cumulative cap, order/wallet topup status sync, transaction-aware service API;
  - outbox `dispatched` stuck/manual retry/ops idempotency, notification lease/attempt, `operation_task_id` FK;
  - PostgreSQL executable DDL (`GLOB`/bytea/jsonb/FK order) and actual role grants/triggers for ledger/audit;
  - backup scrub exact behavior/in-window vs expired data, SQLite/PG pre-upgrade/restore/PITR purge, service downtime max-retention semantics;
  - `bot_token_versions` master-key rotation coverage/AAD/getMe redaction, runtime-config/activation report handshake.
- **Failure scenario:** Implementer marks tests PASS by satisfying a broad prose row without exercising the specific failure mode; e.g. `MIG-01` passes a minimal fixture that does not populate `connection_reservations`/`offline_overruns`, so production migration fails; `SEC-02` passes token checks using a test token manually injected, never testing how web admin receives it; `PAR-01` runs logical contracts but not actual PG DDL/FK order.
- **Why insufficient:** Matrix is not deterministic/reproducible or mapped to code; it cannot detect the concrete defects found in this audit.
- **Required correction:** Expand into atomic test cases with exact preconditions/fixtures/SQL/setup/commands/expected DB/API/audit/state assertions and code-component mapping; include every identified failure mode above (and existing Phase 0.2 MS-01..20); provide separate positive/negative/concurrency/failure-injection/restore cases. Add evidence collection schema (OS/distro, Go/SQLite/PG versions, exact commands, logs, sanitized artifacts, pass/fail/NOT VERIFIED).
- **Owner decision needed:** No.

### TEST-02 — HIGH — No tests were executed; baseline H2MP tests and all new tests remain unverified
- **Affected document/section:** `08-acceptance-test-matrix.md` §3; Phase 0.2 `07`; Phase 0.3 README/09.
- **Source evidence:** Phase 0.3 explicitly states no tests executed; existing tests not run in Phase 0/0.1/0.2/0.3. Many existing tests encode single-active subscription assumptions (`storetest/contract_m8.go`, `api/subscriptions_test.go`, `app/connection_limits_test.go`, etc.) and must be updated; existing `migrations_test.go` expects 17 migrations and must change. No real Core/Authd/Agent/Telegram/systemd/PostgreSQL/WSL runtime evidence for new contracts.
- **Failure scenario:** Design assumptions (snapshot size, real Core auth ID behavior, real Telegram `getMe`/File ID/receipt group, PostgreSQL role/trigger/locking, systemd/tmpfiles, backup/restore/PITR) may be invalid; implementation may break baseline H2MP behavior; no evidence exists to authorize production/Phase 1 claims.
- **Why insufficient:** Static inspection cannot establish compatibility/runtime correctness; this is a readiness evidence gap, not a design correction alone.
- **Required correction:** After explicit authorization, run/record baseline H2MP tests on target Linux/WSL/CI and implement/execute new contract/fixture/failure-injection/runtime tests; do not mark any row Tested/Runtime verified until evidence attached. Re-audit design if assumptions contradicted (Phase 0.1 G4).
- **Owner decision needed:** No (evidence gate; owner authorization required to implement/test).

### TEST-03 — MEDIUM — Acceptance matrix lacks exact commands/fixtures/code mapping and deterministic assertions
- **Affected document/section:** `08-acceptance-test-matrix.md` §1-§3; Phase 0.2 `07`.
- **Source evidence:** Matrix rows have “Required evidence” prose such as “SQLite+PG migration test logs, before/after SQL/hash reports, preflight/postcheck output, backup restore” but no exact test commands, fixture data sets, expected row counts/checksums/state assertions, clock/UTC boundary values, concurrency counts/timeouts, or mapping to specific existing/new test files/components. Some expected results are conditional/vague (“warning report”, “no misattributed usage”, “bounded staleness” with no bound).
- **Failure scenario:** Different testers produce non-comparable results; a failure is not reproducible; reviewers cannot determine whether a row covers the required invariant; `AUTH-01` “size boundary” has no numeric threshold (see PROTO-01).
- **Why insufficient:** “Measurable, deterministic, reproducible” requirement not met; evidence standard in doc 08 is only a policy statement, not an executable plan.
- **Required correction:** Convert matrix into test specification with exact fixture setup (SQL/Go fixtures), commands/scripts, expected values/assertions, failure injection points, environment matrix, and code ownership mapping. Link each finding/test ID.
- **Owner decision needed:** No.

### TEST-04 — MEDIUM — Missing security/operations/retention tests for residual risks and integration boundaries
- **Affected document/section:** `08-acceptance-test-matrix.md` §1-§2; `05-installer...`, `06-security...`, `07-retention...`.
- **Source evidence:** Matrix has broad `SEC-01/02`, `OPS-01..04`, `RET-01..10`, but omits or leaves ambiguous: actual cross-UID peercred test on Linux with real `h2mp-bot` user/GID vs other users; bot cannot connect to helper/authd/agent sockets/DB/Core; tmpfiles/reboot/stale socket/unit hardening validation; `getMe` URL redaction/secret canary in errors/logs/proxy; web-panel confirmation token delivery/UI/CSRF/Origin/step-up; card/parameter redaction scans in DB/backups/audit; PostgreSQL app role ledger/audit update/delete/truncate attempts and trigger tests; backup scrub exact tests with in-window vs expired support data and PG PITR restore; service-down >7 days retention test; non-financial Telegram update replay after processed-update purge; card/withdrawal confirmation crash/retry; overpayment resolution concurrency.
- **Failure scenario:** Security/retention/ops defects pass coarse tests or remain untested; production incidents.
- **Why insufficient:** Required measurable evidence is incomplete.
- **Required correction:** Add explicit test cases with expected failure/success and evidence for each item; include disposable Linux/VM/Telegram/PostgreSQL test harnesses and secret scans.
- **Owner decision needed:** No.

### TEST-05 — MEDIUM — Phase 1 readiness gates/owner decisions remain unsatisfied
- **Affected document/section:** Phase 0.2 `08-phase1-readiness-gate.md` §7/§8; Phase 0.3 `09-remaining-owner-decisions-and-risks.md` §1-§3; this audit.
- **Source evidence:** Owner decisions OD-01..OD-12 (especially OD-01/02 legal retention, OD-03 backup/PITR scrub, OD-04 independent confirmation channel/token delivery, OD-06 legacy credentials, OD-10 bot residual trust) are documented as open; Phase 0.2 gates G-DESIGN/G-MIGRATION/G-PROTOCOL/G-FINANCIAL/G-API-SECURITY/G-INSTALLER/G-DATABASE/G-EVIDENCE remain unmet. No explicit owner authorization for Phase 1.
- **Failure scenario:** Implementation begins with unresolved security/legal/product assumptions, causing rework or non-compliant financial/payment behavior.
- **Why insufficient:** Readiness requires both design corrections and owner decisions/evidence; current state is design audit findings + open decisions.
- **Required correction:** Resolve/record owner decisions, correct CRITICAL/HIGH design findings, then update acceptance gates and obtain explicit authorization; no Phase 1 until then.
- **Owner decision needed:** Yes.

## 3. Area conclusion

The acceptance matrix is a starting checklist, not a deterministic, code-mapped, failure-mode-complete evidence plan, and no tests have been run. **NOT READY.**
