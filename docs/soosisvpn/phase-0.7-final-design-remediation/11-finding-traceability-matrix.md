# 11 — Finding Traceability Matrix (Phase 0.7)

**Status definitions (Phase 0.7):** `RESOLVED` = complete and internally consistent at design level; `PARTIALLY RESOLVED`; `UNRESOLVED`; `OWNER DECISION REQUIRED`. **No implementation, test execution or runtime verification exists for any row.** All Phase 0.4/0.6 historical findings are preserved in their original audit documents; this matrix records final Phase 0.7 design dispositions.

**Phase 0.7 result:** all 78 Phase 0.4 items (74 findings + L-01..L-04), all 8 Phase 0.6 NEW findings and retention correction are **RESOLVED at design level**; `OD-14` (retention/deletion policy) and other owner/legal gates are **OWNER DECISION REQUIRED**.

## 1. Phase 0.4 findings and lows (78 IDs)

| ID | Severity | Phase 0.7 status | Resolution evidence | Acceptance tests |
|---|---|---|---|---|
| API-01 | HIGH | RESOLVED | Doc 06 §4, Phase 0.5 doc 04 §4; challenge token only web session, hash stored; independent channel same model | API-T01 |
| API-02 | CRITICAL | RESOLVED | Phase 0.5 doc 04 §4/§5, doc 06 §4; card only encrypted_secrets, AAD, no params/views/audit; scans | API-T01 |
| API-03 | HIGH | RESOLVED | Doc 06 §4, doc 05 §2.1 (withdrawal version); doc 01 §7; exact resource_version binding; doc 06 §3.4 parameters union | API-T01, FIN-T03 |
| API-04 | HIGH | RESOLVED | Doc 06 §3 complete DTOs/pagination/filters/errors/auth/exclusions; no shorthand/open objects | API-T02, API-T04, API-T05 |
| API-05 | MEDIUM | RESOLVED | Phase 0.5 doc 03 §5/doc 04 exact notification lease/attempt/result API; no 7-day payload scrub (doc 13) | EXT-T02 |
| API-06 | MEDIUM | RESOLVED | Phase 0.5 doc 04 §1.2/§5 all admin mutations pending web confirm; doc 06 §2; OD-10 | API-T03 |
| API-07 | MEDIUM | RESOLVED | Doc 06 §1.3/§3 + doc 13; canonical idempotency/permanent business keys; **7-day row deletion withdrawn**, rows retained; replay/conflict exact | API-T02 |
| API-08 | MEDIUM | RESOLVED | Phase 0.5 doc 04 §1/§1.4 limits/timeouts/rate/backpressure retained | API-T02 |
| API-09 | MEDIUM | RESOLVED | Phase 0.5 doc 04 §3/§5 receipt successful-Telegram attestation/max 20/group validation; OD-10/12 | API-T03 |
| MIG-01 | HIGH | RESOLVED | Phase 0.5 doc 01 §1–§2.1 FK-off header/dedicated conn/foreign_key_check/runner extension | MIG-T01 |
| MIG-02 | HIGH | RESOLVED | Doc 05/Phase 0.5 doc 01 §2.1/§3.1 canonical `online_sessions(auth_id PK,user_id,subscription_id)` | MIG-T02 |
| MIG-03 | HIGH | RESOLVED | Phase 0.5 doc 01 §6 SQL change list for buckets/rollup/quota with subscription_key; doc 05 §3 | MIG-T03 |
| MIG-04 | HIGH | RESOLVED | Doc 05 §4 exact allowed/blocking matrix/errors/idempotency/tx/FK/outbox/audit/history | MIG-T04, API-T04 |
| MIG-05 | HIGH | RESOLVED | Phase 0.5 doc 01 §2/§4 gaps/baselines subscription-scoped; doc 03/04 identity audit | MIG-T02, MIG-T05 |
| MIG-06 | HIGH | RESOLVED | Phase 0.5 doc 01 §4 deterministic idempotent backfill; doc 05 §1.2 origin-key existence checks/crash restart | MIG-T06, MIG-T08 |
| MIG-07 | MEDIUM | RESOLVED | Phase 0.5 doc 01 §4 all-history mapping preserves quota totals; legacy no-active-sub rows retained | MIG-T07 |
| MIG-08 | MEDIUM | RESOLVED | Doc 03 full user/subscription identity path inventory (quota/usage/online/kick/snapshot/WAL/Core/cache/lifecycle/notify/API/UI/monitoring/alerts/tests) | ID-T01..T08, MIG-T07 |
| MIG-09 | MEDIUM | RESOLVED | Phase 0.5 doc 01 §4 preflight/post-checks; doc 05 §1.2 quota equivalence checks | MIG-T07, MIG-T08, MIG-T09 |
| PROTO-01 | HIGH | RESOLVED | Doc 04 §2 exact snapshot/local/remote limits/constants/timeouts/endpoint; doc 05 §1 quota origin | PROTO-T01, PROTO-T07, PROTO-T08 |
| PROTO-02 | HIGH | RESOLVED | Phase 0.5 doc 02 §5 exact v1/v2 canonical hashes/verifier types/proxy v2+v1 lookup/AAD | PROTO-T02 |
| PROTO-03 | HIGH | RESOLVED | Phase 0.5 doc 02 §5 credentials 0..2, both kinds live/offline/v1 adapter | PROTO-T02 |
| PROTO-04 | HIGH | RESOLVED | Phase 0.5 doc 02 §2 separate capability registry + server_agents columns; doc 04 §1.2 gating | PROTO-T03 |
| PROTO-05 | HIGH | RESOLVED | Doc 04 §1 v1-safe HTTP header negotiation bootstrap, supported/selected/unsupported/rollback/mixed matrix | PROTO-T03, PROTO-T09 |
| PROTO-06 | HIGH | RESOLVED | Doc 04 §3 + doc 02 NEW-05 sharded offline state/split WAL caps/migration/upload ordering | PROTO-T04, PROTO-T10, PROTO-T11 |
| PROTO-07 | HIGH | RESOLVED | Phase 0.5 doc 02 §6.3 + doc 03 identity audit per-subscription online/reservations/kick/gaps/sweep | PROTO-T05, ID-T04, ID-T05 |
| PROTO-08 | HIGH | RESOLVED | Phase 0.5 doc 02 §2 CP verification/mismatch/health + OD-10; doc 03 identity audit | PROTO-T03, API-T03 |
| PROTO-09 | MEDIUM | RESOLVED | Phase 0.5 doc 02 §4/§6 exact DTO/validation/audit/decision + doc 04 endpoint corrections | PROTO-T01, PROTO-T02 |
| PROTO-10 | MEDIUM | RESOLVED | Phase 0.5 doc 02 §6.3 staleness bounds/alerts/reconcile; doc 03 identity audit | PROTO-T05 |
| FIN-01 | HIGH | RESOLVED | Phase 0.5 doc 01 refund/reversal constraints/triggers; doc 03 §2 full refund; doc 02 NEW-06 refund status `revoked` | FIN-T02, DB-T02 |
| FIN-02 | HIGH | RESOLVED | Phase 0.5 doc 03 §1.1–1.3 methods/lock/retry/split invariants; doc 01 constraints; doc 02 NEW-06 capacity rule | FIN-T05, FIN-T07, DB-T03 |
| FIN-03 | HIGH | RESOLVED | Doc 05 §2.1 withdrawal version; doc 06 §4 decision expected_version/resource_version/confirm/reject/paid exact; doc 03 §3 retained | FIN-T03, API-T01 |
| FIN-04 | HIGH | RESOLVED | Phase 0.5 doc 03 §2 overpayment enum/default no_credit_writeoff; doc 10 OD-13 | FIN-T02 |
| FIN-05 | MEDIUM | RESOLVED | Phase 0.5 doc 01/04 service_status canonical mapping; doc 06 §3 OrderFulfillmentView | FIN-T05, API-T04 |
| FIN-06 | MEDIUM | RESOLVED | Phase 0.5 doc 03 §5 exact dedupe/evaluation/worker; doc 03 identity audit; **no 7-day payload scrub** (doc 13) | FIN-T06, EXT-T02 |
| FIN-07 | MEDIUM | RESOLVED | Phase 0.5 doc 03 §1.1 transaction-aware service methods | FIN-T07 |
| FIN-08 | MEDIUM | RESOLVED | Phase 0.5 doc 03 §1.2 retry helper/SQLSTATE/commit/nested/single-active; doc 05 transaction boundaries | DB-T03, FIN-T07 |
| FIN-09 | MEDIUM | RESOLVED | Phase 0.5 doc 01 wallet owner/actor/ledger checks; doc 03 §1/§2 reconciliation | DB-T02, FIN-T07 |
| EXT-01 | HIGH | RESOLVED | Phase 0.5 doc 03 §4 outbox lease/fencing/generation/dispatched reconciler/operator API | EXT-T01 |
| EXT-02 | HIGH | RESOLVED | Phase 0.5 doc 03 §5 + doc 01 notification lease/attempt/worker; **no 7-day scrub** (doc 13) | EXT-T02 |
| EXT-03 | HIGH | RESOLVED | Phase 0.5 doc 03 §4 exact effect payloads/dedupe/producer map; doc 03 identity audit targets | EXT-T01 |
| EXT-04 | MEDIUM | RESOLVED | Phase 0.5 doc 03 §4 lease token/fencing/heartbeat/single-active scope | EXT-T01 |
| EXT-05 | MEDIUM | RESOLVED | Phase 0.5 doc 05 §3.1 startup maintenance; doc 07 §3 (reconciliation, no retention purge) | OPS-T03, EXT-T01 |
| EXT-06 | MEDIUM | RESOLVED | Phase 0.5 doc 03 §6 exact operator API/compensation transitions; doc 07 §6 | EXT-T01 |
| OPS-01 | HIGH | RESOLVED | Doc 06 §1 exact states incl disabled, token status `activating` (validated_pending never served), token visibility matrix, runtime-config/drain, worker/rollback/restart; doc 05 §2.2 DDL | OPS-T01, OPS-T08 |
| OPS-02 | HIGH | RESOLVED | Doc 06 §1.2 exact validation statuses/ciphertext zeroing/retry/error codes; doc 06 §1.4 report | OPS-T01 |
| OPS-03 | HIGH | RESOLVED | Doc 07 §2 exact PanelOnly/Agent/standalone sets, helper fixed `tmpfiles.create`, dirs/config/socket/failure isolation | OPS-T02, OPS-T06 |
| OPS-04 | HIGH | RESOLVED | Phase 0.5 doc 05 §3 ordering/restore/rollback/upgrade; doc 07 §3 full backup/no scrub/startup maint | OPS-T03 |
| OPS-05 | MEDIUM | RESOLVED | Phase 0.5 doc 05 §4 + doc 07 §5 key rotation AAD coverage/report/verification | OPS-T05 |
| OPS-06 | MEDIUM | RESOLVED | Doc 07 §1 corrected systemd unit sections/dependencies/restart/drain/hardening; doc 07 §2 dirs/socket flags | OPS-T02, OPS-T07 |
| OPS-07 | MEDIUM | RESOLVED | Phase 0.5 doc 05 §1.2 + doc 06 §1.2 getMe dedicated client/safe errors/redaction/no proxy | OPS-T05 |
| OPS-08 | MEDIUM | RESOLVED | Phase 0.5 doc 05 §1.2 + doc 06 §1 endpoints auth/CSRF/step-up/audit exact | OPS-T01 |
| OPS-09 | MEDIUM | RESOLVED | Doc 06 §1.5 `/system/bot` DTO; doc 07 §4 health/doctor/installer exact enums/schema derived | OPS-T08 |
| DB-01 | HIGH | RESOLVED | Phase 0.5 doc 01 §1–2.1 FK-safe SQLite procedure; doc 05 §1.2/§3 parity; FK-check post-test | MIG-T01, DB-T01 |
| DB-02 | HIGH | RESOLVED | Phase 0.5 doc 01 §2/§3 complete paired DDL; doc 05 §1/§2 corrected deltas | DB-T01, DB-T02 |
| DB-03 | HIGH | RESOLVED | Phase 0.5 doc 01 constraints/indexes/triggers; doc 05 §1/§2/§4 exact corrections | DB-T02 |
| DB-04 | HIGH | RESOLVED | Phase 0.5 doc 01 §6 SQL change list for retention/usage/quota; doc 05 §3 | MIG-T03 |
| DB-05 | HIGH | RESOLVED | Phase 0.5 doc 01 §2/§4 gaps/baselines; doc 03 identity audit | MIG-T02, MIG-T05 |
| DB-06 | MEDIUM | RESOLVED | Phase 0.5 doc 03 §1.2 + doc 05 §6 transaction boundaries; PG locking/retry | DB-T03 |
| DB-07 | MEDIUM | RESOLVED | Phase 0.5 doc 01 §1–§4 ordered migrations/rebuilds/triggers/data_migrations immutable; doc 05 §1.2 | DB-T01, MIG-T06 |
| DB-08 | MEDIUM | RESOLVED | Phase 0.5 doc 01 §2.3/§3.3/§6 triggers/role revokes exact | DB-T01 |
| DB-09 | MEDIUM | RESOLVED | Phase 0.5 doc 01 §2/§3/§5 FK delete matrix; doc 05 §4 exact order/history | MIG-T04, DB-T02 |
| RET-01 | HIGH | RESOLVED | **Re-baselined by doc 13:** scrub-all-7-day contradiction eliminated by withdrawing policy/scrub; doc 07 §3 full-fidelity backups no scratch/`--allow-unscrubbed` | RET-CORR-T02, OPS-T03 |
| RET-02 | HIGH | RESOLVED | **Re-baselined:** 7-day guarantee withdrawn; no period claimed; OD-03/OD-14 owner decisions; doc 13 | RET-CORR-T01, RET-CORR-T03 |
| RET-03 | HIGH | RESOLVED | Phase 0.5 DDL nullable token hash/encrypted secrets; token/secret cleared at terminal security; `token_consumed_at` retained; no temp deletion; doc 05 §2.3/§2.4 | API-T01, RET-CORR-T01 |
| RET-04 | MEDIUM | RESOLVED | Doc 13 §3.6 receipt metadata retained; receipt/support architecture unchanged; OD-12 | API-T03, RET-CORR-T04 |
| RET-05 | MEDIUM | RESOLVED | Phase 0.5 doc 04 permanent idempotency/support unique; doc 13 no processed-update deletion; replay protected | API-T02, RET-CORR-T01 |
| RET-06 | MEDIUM | RESOLVED | Doc 13 no automatic support conversion deletion; support insert/update atomic consistency retained | RET-CORR-T01 |
| RET-07 | MEDIUM | RESOLVED | Doc 13 no temp sweep/job; retention columns unused for deletion; doc 05 §2.3 | RET-CORR-T01, RET-CORR-T03 |
| RET-08 | MEDIUM | RESOLVED | Doc 10 updated OD-01/02/03/11/12 + OD-14 explicit; no invented legal period | RET-CORR-T03, RET-CORR-T04 |
| TEST-01 | HIGH | RESOLVED | Doc 08 full deterministic matrix incl all new findings/ID/transport/retention-correction tests | TEST-T01 |
| TEST-02 | HIGH | RESOLVED | Doc 08 status discipline all Specified/not implemented/tested/runtime; no PASS claims | TEST-T01 |
| TEST-03 | MEDIUM | RESOLVED | Doc 08 commands/fixtures/assertions/source components/layers/SQLite-PG applicability | TEST-T01 |
| TEST-04 | MEDIUM | RESOLVED | Doc 08 cross-UID/systemd/installer/secret/transport/offline/retention-correction integration tests | OPS-T01..T08, RET-CORR-T01..T04 |
| TEST-05 | MEDIUM | RESOLVED | Doc 10 owner decisions + doc 12 readiness/closure gate | TEST-T01 |
| L-01 | LOW | RESOLVED | Doc 07 §2.1 standalone/agent/PanelOnly terminology aligned; helper lists | OPS-T02 |
| L-02 | LOW | RESOLVED | Doc 05/06 canonical table/state/DTO names (`online_sessions`, activation states, resource names) | MIG-T02, OPS-T08 |
| L-03 | LOW | RESOLVED | Doc 07 §4 schema_version derived from store.SchemaVersion | OPS-T08 |
| L-04 | LOW | RESOLVED | Phase 0.5 doc 01 + doc 03 identity audit legacy credential policy documented/preserved | ID-T06, MIG-T07 |

## 2. Phase 0.6 new findings

| ID | Severity | Phase 0.7 status | Resolution evidence | Acceptance tests |
|---|---|---|---|---|
| NEW-01 | HIGH | RESOLVED | Doc 05 §1 `origin_key`, dual-quota migration deterministic/idempotent, new-sub quota init, subscription-scoped accounting; doc 02 NEW-01 | MIG-T08, MIG-T09, MIG-T10, FIN-T08 |
| NEW-02 | HIGH | RESOLVED | Doc 04 §1 v1-safe HTTP header negotiation bootstrap, mixed-version/upgrade/rollback matrix; doc 02 NEW-02 | PROTO-T03, PROTO-T09 |
| NEW-03 | HIGH | RESOLVED | Doc 06 §1 states incl token status `activating` (validated_pending never served), token visibility/runtime-config/drain/restart/rollback; doc 05 §2.2 DDL `disabled`/`activating` + report fields; doc 02 NEW-03 | OPS-T01, OPS-T08, OPS-T07 |
| NEW-04 | HIGH | RESOLVED | Doc 06 §3 complete DTOs/pages/filters/errors/auth/sensitive exclusions; doc 02 NEW-04 | API-T02, API-T04, API-T05 |
| NEW-05 | MEDIUM | RESOLVED | Doc 04 §3 sharded offline state 64 MiB/split WAL 16+32 MiB caps/corruption/backpressure; doc 02 NEW-05 | PROTO-T04, PROTO-T10, PROTO-T11 |
| NEW-06 | HIGH | RESOLVED | Doc 02 NEW-06 definitive replacements for all tentative rules (hard delete, quota, withdrawal version, rollback, token validation, tmpfiles, token_consumed_at, refund status, capacity, retention) | Corresponding tests above + TEST-T01 |
| NEW-07 | MEDIUM | RESOLVED | Doc 07 §1 corrected systemd unit `[Unit]` StartLimit, dependencies/restart/drain; validator requirements | OPS-T02, OPS-T07 |
| NEW-08 | MEDIUM | RESOLVED | Doc 04 §2 v2 manifest/batch endpoint route limits/timeouts/auth/integrity/retry/DoS; doc 02 NEW-08 | PROTO-T01, PROTO-T07, PROTO-T08 |

## 3. Retention correction and owner decisions

| ID | Severity | Phase 0.7 status | Evidence | Tests |
|---|---|---|---|---|
| RET-CORR-01 | Owner correction | RESOLVED | Doc 13, doc 10; seven-day policy withdrawn/never owner-approved; no automatic deletion/scrub/purge; docs corrected with withdrawal notes; historical audits untouched; receipt/support architecture unchanged | RET-CORR-T01..T04 |
| OD-14 | Owner/legal | **OWNER DECISION REQUIRED** | Doc 10 §3: retention/deletion policy for non-financial application data; safe default retain; no automatic deletion until approved | RET-CORR-T03/T04; not a Phase 1 blocker if no deletion implemented |
| OD-01/02/03/09/10/11/12/13 | Owner/legal | **OWNER DECISION REQUIRED** | Doc 10 §3 explicit register; safe defaults documented; production/later-phase gates | RET-CORR-T03/T04, OPS/API security tests |

## 4. Coverage verification

- 74 Phase 0.4 correctness/security findings + 4 LOW = **78/78** listed and RESOLVED at design level.
- 15 Phase 0.6 partial findings: **15/15** RESOLVED.
- 8 Phase 0.6 NEW findings: **8/8** RESOLVED.
- Retention correction: design correction RESOLVED; retention policy itself OWNER DECISION REQUIRED (`OD-14`).
- Every RESOLVED finding maps to at least one acceptance test ID in doc 08 or a direct doc/contract test; all tests remain **Specified / Not implemented / Not tested / Not runtime verified**.
- No implementation, migration, test, runtime or production state changed.
