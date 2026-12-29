# SoosisVpn / H2MP — Phase 0.6 Independent Re-Audit of Phase 0.5

**Audit date:** 2026-12-29  
**Activity:** Independent, read-only re-audit of Phase 0.5 design remediation.  
**Authorization:** No application source, migration, schema, dependency, configuration, service, database or production data was changed. No tests or migrations were run. Existing Phase 0.1–0.5 documents were not modified. Only files under `docs/soosisvpn/phase-0.6-independent-reaudit/` were created. Phase 1 was not started.

## 1. Final verdict

**Verdict: `NOT READY`**

Phase 0.5 substantially improves the specification and resolves most Phase 0.4 findings at design level, but **not all**. Independent verification found:

- **63 VERIFIED RESOLVED** (design level; runtime still NOT VERIFIED)
- **15 PARTIALLY RESOLVED**
- **0 NOT RESOLVED**
- **0 NOT VERIFIABLE** at design level (runtime evidence remains absent for every item)
- **8 new material issues** (`NEW-01`–`NEW-08`), including **5 HIGH** issues:
  1. **NEW-01 HIGH:** quota migration conflict when a user has both user-subject and access-profile quotas for the same period (unique violation on cloned subscription quota); new-subscription quota initialization also unspecified.
  2. **NEW-02 HIGH:** v2 protocol negotiation bootstrap is a deadlock: new Agent cannot advertise v2 fields to an old CP, and sending v1 to a new CP yields negotiated 1.0; no defined probe/handshake.
  3. **NEW-03 HIGH:** runtime-config serves `bot_token` while `activation_state=pending_activation` (before activation requested), contradicting “install without activating bot”; activation state `disabled` in doc 04 is absent from DDL; deactivate does not trigger drain per doc 04 condition.
  4. **NEW-04 HIGH:** API contract still incomplete for admin/customer detail responses (`GET /admins/orders/{id}`, `GET /admins/customers/{id}`, `GET /customers/{telegram_id}`, `GET /admins/subscriptions/{id}`) despite claim of complete endpoint contracts.
  5. **NEW-06 HIGH:** normative Phase 0.5 sections still contain unresolved question/tentative text for MIG-04 hard-delete error/state rules, FIN-03 withdrawal resource binding, OPS-02 token validation failure/ciphertext handling, OPS-03 helper/tmpfiles/panel-only integration, and RET-01 token-consumed retention, leaving critical behavior to developer interpretation.
- Additional **HIGH partial resolutions** remain in Phase 0.4 findings `MIG-04`, `OPS-01`, `OPS-02`, `OPS-03`, `API-04`, `PROTO-05`, `TEST-01`, `FIN-03`, `API-03` and MEDIUM partials in `MIG-08`, `PROTO-01`, `PROTO-06`, `OPS-06`, `OPS-09`, `TEST-04`.

Because unresolved HIGH issues remain, the verdict is **`NOT READY`**. Phase 1 authorization review is **not** recommended until these findings are corrected and re-audited. No runtime readiness is claimed.

## 2. Scope and methodology

Read/inspected: original blueprint; Phase 0.1 documents; Phase 0.2 review; Phase 0.3 corrections; Phase 0.4 audit; all Phase 0.5 remediation documents and traceability matrix; actual H2MP source/migrations including migration runner, SQLite/PostgreSQL store/accounting/retention, authd snapshot/offline/daemon/CP client, Agent WAL/accounting, agentproto/agentremote/agentgw, app financial/accounting/authd/subscriptions/backup/keyrotation/retention, installer/helper/units/release/restore, and scripts/pg-backup.sh.

Every Phase 0.4 finding was independently re-checked against the original failure scenario and Phase 0.5 correction. Status labels: `VERIFIED RESOLVED`, `PARTIALLY RESOLVED`, `NOT RESOLVED`, `NEW ISSUE`, `NOT VERIFIABLE`. Design-level resolution is not runtime verification; all runtime/test claims remain **NOT VERIFIED**.

## 3. Critical/high open issues summary

- **NEW-01 HIGH:** quota migration conflict/new-subscription quota initialization.
- **NEW-02 HIGH:** protocol v2 negotiation bootstrap deadlock.
- **NEW-03 HIGH:** bot token served before activation / `disabled` state mismatch / deactivate drain contradiction.
- **NEW-04 HIGH:** API contract still incomplete for admin/customer detail responses (`GET /admins/orders/{id}`, `GET /admins/customers/{id}`, `GET /customers/{telegram_id}`, `GET /admins/subscriptions/{id}`).
- **NEW-06 HIGH:** unresolved normative questions/tentative text in critical Phase 0.5 sections.
- Partial HIGH findings: `MIG-04`, `PROTO-05`, `OPS-01`, `OPS-02`, `OPS-03`, `API-04`, `FIN-03`, `API-03`, `TEST-01`, plus `PROTO-01`/`PROTO-06` compatibility/state-limit gaps. New MEDIUM findings: `NEW-05`, `NEW-07`, `NEW-08`.

No CRITICAL finding remains (API-02 card exposure is verified resolved at design level).

## 4. Documents

1. [`01-finding-by-finding-verification.md`](01-finding-by-finding-verification.md)
2. [`02-migration-and-database-reaudit.md`](02-migration-and-database-reaudit.md)
3. [`03-authd-agent-core-reaudit.md`](03-authd-agent-core-reaudit.md)
4. [`04-financial-and-external-effects-reaudit.md`](04-financial-and-external-effects-reaudit.md)
5. [`05-bot-api-security-reaudit.md`](05-bot-api-security-reaudit.md)
6. [`06-installer-secrets-operations-reaudit.md`](06-installer-secrets-operations-reaudit.md)
7. [`07-retention-and-backup-reaudit.md`](07-retention-and-backup-reaudit.md)
8. [`08-acceptance-test-reaudit.md`](08-acceptance-test-reaudit.md)
9. [`09-new-findings.md`](09-new-findings.md)
10. [`10-final-readiness-and-owner-decisions.md`](10-final-readiness-and-owner-decisions.md)
