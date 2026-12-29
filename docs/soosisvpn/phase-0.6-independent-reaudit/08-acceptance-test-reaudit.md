# 08 — Acceptance Test Re-Audit

**Area verdict: `NOT READY` (matrix improved; misses new failure modes; no execution)**  
**Evidence:** static inspection of Phase 0.5 `acceptance-test-matrix.md` and traceability; no tests run. **NOT VERIFIED**.

## 1. Verified improvements

- Matrix has deterministic fixture/precondition/operation/expected/failure/evidence columns, source component mapping, explicit environment matrix, and explicit status distinction (Specified/Implemented/Tested/Runtime verified).
- Covers migration FK rebuild, online schema, bucket/rollup SQL, gaps, deterministic clone, DB DDL/triggers/roles, protocol batching/credentials/capabilities/WAL/online, financial split/refund/withdrawal, outbox/notification, API/security/card/confirmation, installer/ops, retention/backup, and readiness.
- Commands reference plausible future test names and source files; all rows marked Specified/not implemented/tested/verified; no false PASS claims.

## 2. Independent findings

### TEST-01 / TEST-04 — MEDIUM — PARTIALLY RESOLVED: missing tests for new Phase 0.6 findings
- **Affected spec:** `acceptance-test-matrix.md`; `01-finding-by-finding-verification.md` statuses.
- **Missing deterministic tests/fixtures:**
  1. **NEW-01:** user with both enabled `user`-subject and `access_profile`-subject quotas for same period migrating to subscription quota → unique conflict/precedence; new subscription after migration quota initialization/isolation.
  2. **NEW-02:** old CP/new Agent and new CP/new Agent v2 negotiation bootstrap (v1 probe, response max version, strict decoder compatibility, enrollment token single-use).
  3. **NEW-03:** runtime-config token visibility in every activation_state incl `pending_activation`/`activating`/`active`/`rolling_back`/`idle`/`disabled`; deactivate drain; doctor/health state enum; activation rollback failure statuses.
  4. **NEW-04:** shared contract tests for all admin/customer detail response DTOs (`GET /admins/orders/{id}`, `/admins/customers/{id}`, `/customers/{telegram_id}`, `/admins/subscriptions/{id}`, filters/cursors).
  5. **NEW-05:** large offline accounting state >4 MiB / 50k identity offline decisions/persistence and WAL v1+v2 maxBytes behavior.
  6. **NEW-07:** systemd unit validation/reboot/start-limit crash-loop test; helper/installer exact tmpfiles/panel-only commands.
  7. **NEW-08:** remote authd-state >64 KiB/up to 64 MiB GET/PUT/timeouts through agentremote/agent client/CP coordinator.
- **Failure scenario:** New defects pass the Phase 0.5 matrix; implementation may claim test coverage while failing quota migration, v2 rollout, activation security, API integration, offline auth, installer, or remote state transport.
- **Required next action:** Add deterministic test cases/fixtures/commands/assertions mapped to NEW-01..08 and partial findings; update traceability; execute only after Phase 1 authorization with evidence.

### TEST-02/TEST-03/TEST-05 — verified design-level
- Status distinction preserved; exact commands/fixtures/evidence rules improved; readiness gate defines owner/evidence prerequisites. No tests executed; runtime remains NOT VERIFIED.

### Other test quality observations
- Some tests combine multiple assertions (e.g., MIG-T01 migration+rollback+FK; FIN-T01 concurrency+failure injection); acceptable as suite but should split failure-injection points for diagnosis.
- Test names/commands reference files/tests that do not exist yet; must be implemented in Phase 1; cannot be run now.
- No destructive/production tests executed in Phase 0.6; audit is read-only.

## 3. Area conclusion

Acceptance test design is improved but not complete for new issues; no executed evidence exists. **NOT READY**.
