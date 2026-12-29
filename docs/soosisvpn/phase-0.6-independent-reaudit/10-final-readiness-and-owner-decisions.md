# 10 — Final Readiness Assessment and Owner Decisions

**Audit date:** 2026-12-29  
**Phase:** 0.6 independent re-audit of Phase 0.5 design remediation  
**Final verdict:** **`NOT READY`**  
**Phase 1 authorization:** **NOT AUTHORIZED / NOT RECOMMENDED**  
**Runtime verification:** **NOT VERIFIED — no tests, migrations, installer, systemd, PostgreSQL, Telegram, or production checks were executed.**

## 1. Basis for verdict

Phase 0.5 remediation is a substantial and genuine improvement. Independent verification of all 78 tracked items (74 Phase 0.4 findings + `L-01..L-04`) found:

| Status | Count |
|---|---:|
| `VERIFIED RESOLVED` (design level) | 63 |
| `PARTIALLY RESOLVED` | 15 |
| `NOT RESOLVED` | 0 |
| `NEW ISSUE` (new Phase 0.6 findings) | 8 (`NEW-01`–`NEW-08`) |
| `NOT VERIFIABLE` at design level | 0 (runtime evidence absent for all) |

Unresolved HIGH findings remain:

- **Partial HIGH:** `MIG-04`, `PROTO-05`, `OPS-01`, `OPS-02`, `OPS-03`, `API-04`, `TEST-01` (plus HIGH-relevant partials `API-03`, `FIN-03` documented at HIGH severity in Phase 0.4).
- **New HIGH:** `NEW-01` (quota migration conflict/new-subscription quota init), `NEW-02` (v2 negotiation bootstrap deadlock), `NEW-03` (bot token served before activation/state mismatch/deactivate drain), `NEW-04` (incomplete admin/customer detail API DTOs), `NEW-06` (unresolved questions in normative sections).
- **New MEDIUM:** `NEW-05` (offline 4 MiB state cap/WAL limits), `NEW-07` (systemd `StartLimit*` wrong section), `NEW-08` (remote authd-state 64 KiB transport cap).

The Phase 0.5 readiness gate required “no unresolved CRITICAL/HIGH design issue” and “no undocumented architectural assumption.” Both conditions fail: HIGH issues remain and the migration/protocol/activation/API/offline-state limits conflict with actual H2MP source constraints. Under the audit rule, unresolved HIGH or architectural mismatch mandates **`NOT READY`**.

No CRITICAL finding remains: Phase 0.4 `API-02` (card exposure) is verified resolved at design level.

## 2. Architecture alignment with actual H2MP source

**Alignment: PARTIAL — substantial design alignment, several real baseline constraints not fully reconciled.**

Verified aligned at design level (implementation still required):

- SQLite migration runner FK-off procedure and dedicated-connection requirement respond to actual `migrations/runner.go` single-transaction and `sqlite.go` `foreign_keys=1`.
- Canonical `online_sessions(auth_id PK, user_id, subscription_id)` and per-subscription gaps/baselines/usage keys respond to actual schema and queries.
- Authd/Agent v2 credential hashing, capability registry, snapshot batches, online/kick/gap/sweep isolation, WAL/offline v2 migration align with actual protocol/store structure.
- Financial constraints/triggers, transaction service contracts, withdrawal lifecycle, outbox/notification leases, sensitive-op card separation, web-confirmed admin actions align with actual financial/audit tables and approval model.
- Installer/helper/unit/bundle/restore/key-rotation design aligns with actual install/helper/restore/keyrotation structure (changes still unimplemented).
- Retention/backup scrub design responds to actual `app/backup.go` and `scripts/pg-backup.sh` (extensions still unimplemented).

Unresolved mismatches with actual source:

1. **Quota unique index:** actual `traffic_quotas` unique enabled index allows simultaneous user-subject and access-profile-subject quotas for the same period; Phase 0.5 migration update+clone can violate it (`NEW-01`).
2. **Protocol negotiation:** actual CP gateway returns constant `1.0`, strict-decodes unknown fields; Phase 0.5 has no v1-safe bootstrap for new Agent/new CP (`NEW-02`).
3. **Transport/state limits:** actual remote `authd-state` response cap 64 KiB, offline state cap 4 MiB, `MaxStateBytes <= MaxControlBodyBytes`, WAL 16 MiB; Phase 0.5 64 MiB v2 state is not reconciled by exact route/constant changes (`NEW-08`, `NEW-05`).
4. **Bot activation/runtime:** actual design references `disabled` state absent from DDL and serves token in `pending_activation` before activation requested (`NEW-03`).
5. **Bot unit:** `StartLimit*` under `[Service]` instead of `[Unit]` (`NEW-07`).
6. **Secondary user-scoped code paths:** complete inventory (alerts/monitoring/analytics/UI/domain/tests) still missing (`MIG-08`).

## 3. Confirmed owner decisions (not reopened)

These decisions remain final and were not reopened or changed by Phase 0.6:

- H2MP is the sole source of truth.
- Multiple independent subscriptions per User are supported.
- Bot initiates operations, but final confirmation for sensitive/financial actions is via independent authenticated web panel (independent non-web channel optional with same binding/token model).
- Controlled Bot restart token rotation for v1.
- Maximum seven-day retention for temporary/support data; financial and essential audit records excluded.
- Receipt images are never stored in H2MP.
- Payment gateway disabled in v1.
- Existing financial rules unchanged.

Phase 0.5 defaults for independent confirmation token, pending enforcement delivery, legacy user-bound credentials, operation/lease/retention defaults, stricter all-admin-action web confirmation, historical usage attribution, and credential kinds are consistent with confirmed decisions; no owner reopening required.

## 4. Unresolved owner/legal gates (from Phase 0.5 `owner-decisions.md`, still open)

These do not by themselves explain the `NOT READY` verdict (the design defects above do), but remain required before production/later phases:

| ID | Decision / gate | Required by |
|---|---|---|
| OD-01 | Legal retention periods for financial/audit records | Production legal sign-off |
| OD-02 | Closed-account PII erasure vs financial/audit retention | Production privacy compliance |
| OD-03 | Backup/WAL/PITR residual retention, archive retention/encryption | Production backup/DR policy |
| OD-10 | Bot-process residual trust acceptance, security review/pen test | Production security sign-off |
| OD-11 | journald/application log retention policy | Production privacy/ops |
| OD-12 | Telegram-side receipt/support retention and redaction policy | Production privacy/legal |
| OD-13 | Whether `manual_wallet_adjustment` overpayment resolution is ever allowed | Commerce policy before Phase 3/4 UI |
| OD-09 | Add-on pricing/list and future online gateway details (deferred) | Later Phase 3/4/future gateway |

## 5. Conditions required to change the verdict

To reach **`READY WITH CONDITIONS`** (design-level; runtime still unverified) the following must be completed and independently re-audited:

1. Resolve `NEW-01` quota migration conflict and new-subscription quota initialization with deterministic mapping/preflight/post-check/tests.
2. Resolve `NEW-02` protocol v2 bootstrap with v1-safe capability advertisement and mixed-version matrix/tests.
3. Resolve `NEW-03` bot activation/token-serving/drain/`disabled` state matrix and rollback statuses.
4. Resolve `NEW-04` complete exact DTOs for all admin/customer detail/list responses and filters.
5. Remove all unresolved questions/tentative language (`NEW-06`) in docs 01, 03, 05, 06, including `MIG-04`, `FIN-03`/`API-03`, `OPS-02`, `OPS-03`, `RET-01`.
6. Resolve `NEW-05`/`NEW-08` exact offline-state/WAL/remote transport limits and timeouts against actual source constants.
7. Fix `NEW-07` systemd unit directives and exact helper/tmpfiles/panel-only installer integration (`OPS-03`).
8. Complete `MIG-08` full user-scoped path/UI/test inventory.
9. Add deterministic tests for all new findings (`TEST-01`/`TEST-04`).
10. Re-audit the corrected documents; confirm no unresolved HIGH issues.

Even after a design-level `READY WITH CONDITIONS`, implementation remains unauthorized until explicit owner authorization and Phase 1 code/tests/runtime evidence. **`READY FOR PHASE 1 AUTHORIZATION REVIEW`** requires no unresolved HIGH design issues, no architectural mismatch, and all conditions above satisfied. **`READY`** in the production sense additionally requires executed acceptance evidence on SQLite, real PostgreSQL, Linux systemd/Agent/Authd/Core, disposable Telegram, backup/PITR, installer/restore, and security scans.

## 6. Explicit audit boundary confirmation

- No application source, migrations, schemas, dependencies, configuration, services, databases, or production state were modified.
- No tests or migrations were executed.
- No existing Phase 0.1–0.5 documents or blueprint were modified.
- Only the 11 required files under `docs/soosisvpn/phase-0.6-independent-reaudit/` were created.
- Phase 1 was not started; no findings were fixed.
- All findings remain design-level; runtime and test status is **NOT VERIFIED**.
