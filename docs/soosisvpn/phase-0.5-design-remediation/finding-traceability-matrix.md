# Phase 0.4 Finding Traceability Matrix (Phase 0.5) — SUPERSEDED

> **Phase 0.7 supersession:** Preserved historical traceability; Phase 0.7 `../phase-0.7-final-design-remediation/11-finding-traceability-matrix.md` is authoritative. Retention-related statuses below assumed the withdrawn seven-day policy and are superseded by Phase 0.7 retention correction (`13-retention-policy-correction.md`).

**Status of all findings:** design remediation complete at specification level unless noted; no implementation, tests or runtime evidence exists. Phase 0.4 documents are preserved unchanged. Every Phase 0.4 finding (including MEDIUM/LOW) is tracked below; no finding silently discarded.

| ID | Original severity | Required correction (summary) | Updated Phase 0.5 document/section | Resolution status | Remaining evidence/dependency |
|---|---|---|---|---|---|
| API-02 | **CRITICAL** | Prevent plaintext card through generic parameters | 04 §4/§5; 01 DDL `encrypted_secrets`; 03 §3 | **Resolved design:** parameters excludes card; card in encrypted `encrypted_secrets` with AAD; request hash over full request; cleared after terminal; scans. | Implementation + secret/card scan test |
| MIG-01 / DB-01 | HIGH | Executable FK-safe SQLite rebuild compatible with runner | 01 §1/§2.1 (FK-off header, dedicated connection, foreign_key_check, rebuild order) | **Resolved design** | Migration fixture with populated child FKs |
| MIG-02 | HIGH | Online sessions schema/naming contradiction | 01 §2.1/§2.2 (`auth_id` PK, user_id/subscription_id); 02 §6.3 | **Resolved design** | Migration/online observation tests |
| MIG-03 / DB-04 | HIGH | Update all bucket/retention/usage SQL for new PK | 01 §2.1/§3.1, §6 repository SQL table | **Resolved design** | Retention/rollup/quota parity tests |
| MIG-04 | HIGH | Exact hard subscription deletion API/auth/tx/FK/audit | 01 §5; 04 §3.2 `delete-gift-request` | **Resolved design** | Delete transaction/FK/outbox tests |
| MIG-05 / DB-05 | HIGH | Subscription-aware accounting gaps and retention baselines | 01 §2.1/§3.1/§4; 02 §6.3 gap scope | **Resolved design** | Gap sibling-isolation tests |
| MIG-06 | HIGH | Deterministic idempotent clone backfill | 01 §4.3 (existence lookup per user/tx, unique guard, restart) | **Resolved design** | Crash/restart backfill fixture |
| MIG-07 | MEDIUM | Historical usage attribution for revoked+active | 01 §4 (explicit all-history mapping preserving quota totals); owner-decisions resolved default (former OD-14) | **Resolved design (default documented)** | Migration fixture/report |
| MIG-08 | MEDIUM | Hidden user-ID/single-active implementation inventory | 01 §6 SQL/repository list; 02 §6.3; 03 §1; 04 §3; acceptance matrix | **Resolved design** | Implementation inventory tests |
| MIG-09 | MEDIUM | Preflight/post-check gaps/baselines/stats consistency | 01 §4 preflight/post-checks | **Resolved design** | Fixture tests |
| PROTO-01 | HIGH | Snapshot limits, batching, control-plane limits | 02 §3 (2 MiB/snapshot batch, 32 batches, 64 MiB state, timeouts) | **Resolved design** | Size/latency/boundary tests |
| PROTO-02 | HIGH | Canonical credential hash v2/verifier discrimination/proxy lookup | 02 §5 exact prefixes/canonical strings/AAD/proxy v2+v1 lookup | **Resolved design** | Credential v1/v2/proxy tests |
| PROTO-03 | HIGH | Multiple credential kinds per subscription offline behavior | 02 §5 `credentials` array 0..2, both kinds, v1 adapter rule | **Resolved design** | Offline/live both-kind tests |
| PROTO-04 | HIGH | Agent capability registration/validation/storage/rollout | 02 §2 protocol capability registry + 01 `server_agents` columns; 05? routing | **Resolved design** | Capability registry/local+remote tests |
| PROTO-05 | HIGH | Exact version negotiation every endpoint | 02 §1 version `1.0`/`2.0` table; `ValidateProtocol` change | **Resolved design** | Mixed-version endpoint tests |
| PROTO-06 | HIGH | WAL v1/v2 mixed pending/cursor/hash/offline migration | 02 §6.1/§6.2 exact WAL v2/upload/offline v2 state | **Resolved design** | WAL/offline migration/crash tests |
| PROTO-07 | HIGH | Online/reservations/kick/gaps/sweeps subscription-aware | 02 §6.3; 01 DDL online/gaps/buckets; 03? | **Resolved design** | Sibling isolation/real Core tests |
| PROTO-08 | HIGH | Agent self-report/state-write trust security | 02 §2 verification/mismatch/readiness + owner-decisions OD-10 | **Resolved design; owner security acceptance OD-10** | Security acceptance + negative tests |
| PROTO-09 | MEDIUM | Exact DTO/validator/callback/audit changes | 02 §4/§6; 01 DDL; 04 response DTOs | **Resolved design** | Contract tests |
| PROTO-10 | MEDIUM | Quantify max stale snapshot/revocation; Core restart limits | 02 §6.3 stale bounds/alert/reconcile; owner OD-10 residual | **Resolved design** | Fault-injection timing tests |
| FIN-01 | HIGH | Refund/reversal uniqueness/amount constraints | 01 DDL partial unique `uq_refunds_active_order`, ledger unique, refund/reversal triggers; 03 §2 | **Resolved design** | Concurrency/reversal tests |
| FIN-02 | HIGH | Split-payment invariants/transaction-aware service/locking | 03 §1.1-§1.3; 01 DDL checks/topup view | **Resolved design** | Split payment/concurrency/failure tests |
| FIN-03 | HIGH | Coherent withdrawal lifecycle | 03 §3; 04 §3/§4; 01 DDL status processing/paid/rejected | **Resolved design** | Withdrawal lifecycle/concurrency tests |
| FIN-04 | HIGH | Overpayment resolution financial outcome/contract | 03 §2 resolution enum/default `no_credit_writeoff`; owner OD-13 | **Resolved design (safe default; optional owner policy OD-13)** | Owner/OD-13 + tests |
| FIN-05 | MEDIUM | Fulfillment/service status names/derivation | 01 `order_fulfillments.status` canonical; 04 §2 `service_status` derivation | **Resolved design** | API/state mapping tests |
| FIN-06 | MEDIUM | Notification dedupe/reset/state fields | 03 §5 exact keys/evaluation/worker/retention; 01 DDL | **Resolved design** | Boundary/reset/worker tests |
| FIN-07 | MEDIUM | Transaction-aware service methods exact | 03 §1.1 signatures/order | **Resolved design** | Failure injection tests |
| FIN-08 | MEDIUM | PostgreSQL retry/commit/nested/multi-replica | 03 §1.2 retry helper/SQLSTATE/commit semantics; single-active CP | **Resolved design** | Real PG deadlock/commit tests |
| FIN-09 | MEDIUM | Wallet owner/actor/ledger invariants | 01 DDL checks/actor enum/indexes; 03 §1/§2 | **Resolved design** | Reconciliation/role tests |
| EXT-01 | HIGH | Dispatched outbox recovery/lease/retry/ops idempotency | 03 §4 exact state machine/claim/reconciler/generation retry | **Resolved design** | Crash/failure/retry tests |
| EXT-02 | HIGH | Notification schema/lease/attempt/worker/API | 03 §5; 01 DDL lease/attempt table; 04 §3 | **Resolved design** | Worker crash/stale result tests |
| EXT-03 | HIGH | Producer/dedupe/payload event mapping | 03 §4 exact effect payloads/dedupe/producer map | **Resolved design** | Duplicate/missing effect tests |
| EXT-04 | MEDIUM | Lease/fencing/multi-worker assumptions | 03 §4 lease token/fencing/heartbeat/single-active scope | **Resolved design** | Lease expiry/stale result tests |
| EXT-05 | MEDIUM | Startup/restore reconciliation gate | 05 §3.1; 03 §4; 06 §4.4 | **Resolved design** | Restore/startup failure tests |
| EXT-06 | MEDIUM | Compensation/manual recovery API/state linkage | 03 §6 exact operator API/compensation transitions | **Resolved design** | Operator RBAC/audit/state tests |
| API-01 | HIGH | Deliverable secure independent confirmation | 04 §4 challenge-at-web + one-time token in authenticated web session; hash only stored; independent channel option | **Resolved design** | Web/API/security/concurrency tests |
| API-03 | HIGH | Confirmation binding/resource/withdrawal/refund lifecycle | 04 §4; 03 §2/§3; 01 DDL nullable token/encrypted secrets | **Resolved design** | Lifecycle/replay/resource-change tests |
| API-04 | HIGH | Complete exact API schemas/limits/errors/idempotency/audit/runtime | 04 §1-§3 exact DTOs/endpoint tables/error/limits; runtime-config/report exact | **Resolved design** | Shared contract tests |
| API-05 | MEDIUM | Notification due/result API/DDL mismatch | 03 §5; 04 §3 notifications exact; 01 DDL attempts/lease | **Resolved design** | Contract/worker tests |
| API-06 | MEDIUM | Bot residual trust/non-financial admin authority bounded | 04 §1.2 all admin mutations pending web confirmation; §5 controls; owner OD-10 | **Resolved design; owner risk acceptance OD-10** | Security review/penetration + acceptance |
| API-07 | MEDIUM | Idempotency retention/replay/business keys | 04 §1.3 exact canonical/7d rows/permanent keys; 06 §2/§3 | **Resolved design** | Expiry/restore replay tests |
| API-08 | MEDIUM | Rate limits/backpressure/operation limits/timeouts | 04 §1/§1.4 exact global/per-op/rate/timeout | **Resolved design** | Load/abuse tests |
| API-09 | MEDIUM | Receipt metadata attestation/limits/residual risk | 04 §3/§5 bot sends only after Telegram success; max 20/payment; residual accepted OD-10/OD-12 | **Resolved design; owner residual acceptance OD-10** | Telegram mock/security tests |
| OPS-01 | HIGH | Runtime-config/report/desired/drain handshake | 04 §1.1; 05 §1.3 exact fields/states/worker | **Resolved design** | Rotation/crash/rollback tests |
| OPS-02 | HIGH | Unambiguous token validation/storage/retry/activation state machine | 05 §1 exact statuses/transitions/API/error/idempotency | **Resolved design** | Mock Telegram/state tests |
| OPS-03 | HIGH | Exact installer/helper/tmpfiles/systemd/bundle/user/socket changes | 05 §2 exact lists/unit/tmpfiles/config/flags/failure isolation | **Resolved design** | Installer/VM/unit/helper tests |
| OPS-04 | HIGH | Integrate bot lifecycle/restore/retention/reconciliation/PG ops | 05 §3 exact hooks/order/startup maintenance; 06 §4 | **Resolved design** | Install/upgrade/rollback/restore/PG drills |
| OPS-05 | MEDIUM | Master-key rotation/AAD coverage new fields | 05 §4 exact fields/AAD/report/rewrap test | **Resolved design** | Rekey/backup/restore tests |
| OPS-06 | MEDIUM | Service/socket/runtime dir/peer auth exact | 04 §1; 05 §2 exact dirs/modes/flags/cleanup | **Resolved design** | Cross-UID socket/reboot tests |
| OPS-07 | MEDIUM | getMe URL token redaction/no-log | 05 §1.2 dedicated client/error redaction/no proxies | **Resolved design** | Mock network/canary tests |
| OPS-08 | MEDIUM | Web-panel token/admin endpoint auth/CSRF/step-up/audit | 05 §1.2 exact endpoints/body/status/audit | **Resolved design** | API/UI/security tests |
| OPS-09 | MEDIUM | Health/doctor/install status schemas | 05 §5 exact health/doctor/result/derived schema version | **Resolved design** | Health/doctor/installer tests |
| DB-02 | HIGH | Executable PostgreSQL DDL | 01 §3 full PG DDL for all changed/new tables/triggers | **Resolved design** | Real PG migration tests |
| DB-03 | HIGH | Missing financial/ownership/lease/confirmation/consistency constraints | 01 §2/§3 DDL/indexes/checks/triggers; 03 §1/§2 | **Resolved design** | Constraint negative tests |
| DB-06 | MEDIUM | PG locking/retry helper/SQLSTATE/commit/multi-replica | 03 §1.2; 01 §6 roles/parity | **Resolved design** | Real PG concurrency tests |
| DB-07 | MEDIUM | Migration ordering/rebuild/index/trigger/data_migrations immutability | 01 §1-§4 exact files/statements/triggers | **Resolved design** | Migration fixtures/parity tests |
| DB-08 | MEDIUM | Append-only roles/grants/triggers exact | 01 §2.3/§3.3/§6 exact trigger/role revoke | **Resolved design** | PG runtime-role tests |
| DB-09 | MEDIUM | FK delete matrix/hard-delete ordering | 01 §2/§3/§5 exact FKs/delete transaction | **Resolved design** | Delete/FK tests both dialects |
| RET-01 | HIGH | Backup scrub contradiction/concrete SQLite/PG behavior | 06 §1/§4 exact scrub policy/SQLite snapshot/PG scratch DB | **Resolved design; OD-03 WAL/PITR residual acceptance** | Backup inspect/restore/scrub tests |
| RET-02 | HIGH | Honest seven-day guarantee across downtime/backups/WAL/PITR | 06 §1 running-service/pre-commit guarantee, downtime/backup/PITR limits | **Resolved design; owner/legal OD-03** | Service-down/backup/PITR tests |
| RET-03 | HIGH | Token hash/parameters DDL/purge/temp criteria/indexes | 01 DDL nullable token hash/encrypted secrets; 06 §2 exact sweep | **Resolved design** | Purge/secret scans |
| RET-04 | MEDIUM | Receipt metadata classification | 06 §1 explicit retained financial metadata vs temp; OD-12 privacy | **Resolved design (default); owner/legal OD-12** | Privacy sign-off/tests |
| RET-05 | MEDIUM | Processed update purge vs replay | 06 §3 permanent idempotency per op; support unique TG msg; tests | **Resolved design** | Redelivery/restore tests |
| RET-06 | MEDIUM | Support conversation atomic update/cascade guard | 06 §2 conversation guard/same tx; 04 support operation | **Resolved design** | Concurrency/cascade tests |
| RET-07 | MEDIUM | Resolved temp record fields/sweep queries/job | 06 §2 exact per-table fields/criteria/indexes; 01 DDL indexes | **Resolved design** | Retention sweeps/restore tests |
| RET-08 | MEDIUM | Legal/jurisdiction/backup residual owner decisions | 06 §5; owner-decisions OD-01/02/03/11/12 | **Resolved design; owner/legal gates** | Legal/owner sign-off |
| TEST-01 | HIGH | Deterministic tests covering identified failures | acceptance-test-matrix | **Resolved design** | Implement/execute tests |
| TEST-02 | HIGH | Preserve specified/implemented/tested/runtime distinction | README/acceptance/readiness statuses; no runtime claims | **Resolved design (status discipline)** | Actual test/runtime evidence after authorization |
| TEST-03 | MEDIUM | Exact commands/fixtures/assertions/code mapping | acceptance-test-matrix | **Resolved design** | Test implementation |
| TEST-04 | MEDIUM | Missing security/ops/retention integration tests | acceptance-test-matrix | **Resolved design** | Test implementation/evidence |
| TEST-05 | MEDIUM | Phase 1 readiness gates/owner decisions | implementation-readiness-gate; owner-decisions | **Resolved design; owner authorization gate** | Owner authorization + gate evidence |
| L-01 | LOW | Bundle terminology `control-plane` vs actual channels | 05 §2.1 (standalone/agent + PanelOnly) | **Resolved design** | Docs update when implementing |
| L-02 | LOW | State/status naming drift | 01 DDL, 03 §1.3, 04 §2 canonical names | **Resolved design** | Code/tests |
| L-03 | LOW | Hardcoded schema_version in health example | 05 §5 derive from store.SchemaVersion | **Resolved design** | API test |
| L-04 | LOW | Legacy user-bound credential policy OD-06 | 01 §4; owner-decisions default preserved; no reopening | **Resolved default policy** | Owner confirmation optional before production |
