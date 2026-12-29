# Phase 1 Implementation Readiness Gate (Phase 0.5)

> **Phase 0.7 supersession:** This Phase 0.5 gate is historical. Phase 0.7 `12-phase-0.7-closure-report.md` and `08-acceptance-test-matrix.md` are authoritative; G-RETENTION no longer requires a seven-day policy (withdrawn; `OD-14`); Phase 1 remains NOT authorized pending fresh independent Phase 0.8 design audit and explicit owner authorization.

**Overall design status (historical Phase 0.5):** **`READY FOR INDEPENDENT RE-AUDIT`**  
**Implementation status:** Not implemented. Tests: not executed. Runtime: not verified. **Phase 1 is NOT authorized.**

This gate replaces Phase 0.2 §7 / Phase 0.3 §9 for the corrected design. Passing the design re-audit does not start Phase 1; explicit owner authorization is required.

## 1. Objective design prerequisites

1. **G-DESIGN:** Phase 0.5 documents `01`–`06` are the authoritative corrected specification; Phase 0.4 findings traceability matrix shows every CRITICAL/HIGH/MEDIUM correctness/security/compatibility finding resolved at design level or explicitly tied to a non-blocking owner/legal production gate; no unresolved CRITICAL/HIGH design issue; no undocumented architectural assumption.
2. **G-MIGRATION:** Exact SQLite/PostgreSQL DDL in doc 01 (paired files 0018–0020), FK-safe SQLite runner procedure, deterministic backfill, hard delete contract, gaps/baselines/online/buckets SQL updates, triggers/roles/parity and restore boundaries specified. Migration fixtures cover all legacy state combinations.
3. **G-PROTOCOL:** Exact Authd/Agent/Core v2 contract: bounded snapshot batches/limits, credential v1/v2/proxy/multiple-kind rules, capability registry/columns, per-endpoint version negotiation, WAL/offline v1→v2 migration, online/reservations/kick/gaps/sweeps, mixed-version matrix/rollout/rollback.
4. **G-FINANCIAL:** Transaction-aware service method contracts, lock order/retry/commit-ambiguity semantics, DDL constraints/triggers for refunds/reversals/orders/payments/wallets/topups, coherent withdrawal lifecycle/reserve/release/paid, overpayment default resolution, notification/outbox worker leases/fencing/retries/dead-letter/reconciliation/operator API specified.
5. **G-API-SECURITY:** Exact Bot API DTO/endpoint/limits/errors/idempotency/audit contract; web-panel challenge+confirm token delivery with no reusable plaintext storage; card in encrypted_secrets separated from parameters; all admin mutations web-confirmed; residual bot trust controls and OD-10 acceptance documented.
6. **G-INSTALLER:** Exact token state machine/provisioning/validation/retry/activation; runtime-config/report/drain worker; installer/helper/tmpfiles/unit/bundle/service-user/socket/server flags; restore/upgrade/rollback hooks, startup maintenance gate, master-key rotation AAD/coverage, getMe redaction, web endpoints/doctor/health.
7. **G-RETENTION (Phase 0.7 corrected):** No seven-day retention policy is imposed; safe default retain; no automatic deletion/sweep/scrub/post-restore purge; full-fidelity encrypted backups; financial/security/audit records and receipt/support metadata retained; support/receipt attachment architecture unchanged; non-financial retention is owner/legal decision `OD-14`; legal/owner decisions documented in Phase 0.7 register.
8. **G-TESTS:** Deterministic acceptance test matrix covers every finding/failure mode, fixtures/commands/assertions/source components; status distinction preserved; no test/runtime claim without evidence.

## 2. Evidence and owner gates before implementation/cutover

### Before any Phase 1 code is authorized/merged
- Owner explicitly reviews/accepts Phase 0.5 design and independent re-audit result, and authorizes Phase 1 scope in writing.
- Baseline H2MP tests are executed and recorded on target Linux/WSL/CI/SQLite/PostgreSQL environments (or any gap explicitly owner-accepted; no fabricated PASS).
- Implementation plan maps each Phase 0.5 document section/finding to code changes, migrations, tests and owners; no new design decisions invented during coding; any contradiction returns to design (G4).
- Owner/security acceptance of residual bot-process trust (OD-10) and confirmation/trust model; owner/legal acknowledgement of OD-01/02/03/11/12 for production; OD-13 policy default accepted/overridden; OD-09 deferred later phases.

### Before production/commerce enablement
- All acceptance tests in `acceptance-test-matrix.md` implemented and PASS with evidence on SQLite + real PostgreSQL 16 + Linux systemd/Agent/Authd/real Core + disposable Telegram; migration v17→20/restore/key rotation/backup scrub/PITR/installer/peercred/security/secret scans/retention/concurrency/failure-injection logs recorded.
- No CRITICAL/HIGH finding open; all traceability matrix rows `Resolved` with evidence references; legal/owner decisions recorded; audit chain/ledger reconciliation verified; no plaintext secrets/card/token in DB/backups/logs/audit; service failure isolation verified.
- Production signing key/release ceremony per existing H2MP controls (not changed by Phase 0.5).

## 3. Status ledger

| Item | Status |
|---|---|
| Phase 0.5 design corrections | Specified (all docs written); not implemented/tested/runtime verified |
| Phase 0.4 findings | All design-resolved (traceability matrix); no open CRITICAL/HIGH design issue |
| Owner/legal decisions | Documented in `owner-decisions.md`; production/legal/phase gates; safe defaults defined |
| Phase 1 code | Not started/authorized |
| Baseline/new tests | Not executed |
| Runtime verification | None |

**Gate decision:** Design is ready for independent re-audit (`READY FOR INDEPENDENT RE-AUDIT`), not an authorization to implement. Stop and await independent re-audit + explicit owner authorization before Phase 1.
