# 01 — Independent Finding-by-Finding Verification

**Status key:** `VERIFIED RESOLVED` = independent design-level verification that the specified correction addresses the original failure scenario; `PARTIALLY RESOLVED` = correction present but material ambiguity/contradiction/gap remains; `NOT RESOLVED`; `NOT VERIFIABLE` (runtime absent). **Runtime remains NOT VERIFIED for all rows.** All 74 Phase 0.4 IDs plus L-01..L-04 are listed.

| ID | Orig. severity | Independent status | Evidence from Phase 0.5 / source verification | Remaining gap / next action |
|---|---|---|---|---|
| API-02 | CRITICAL | VERIFIED RESOLVED | 04 §4/§5: `parameters` excludes card; `encrypted_secrets` with AAD; full-request hash; cleared terminal; scans. 01 DDL nullable blob. | Runtime/secret scan evidence still required. |
| MIG-01 / DB-01 | HIGH | VERIFIED RESOLVED | 01 §1-§2.1 exact FK-off header/dedicated connection/foreign_key_check/rebuild order; child FKs verified; runner extension specified. | Implement runner change + populated FK migration test. |
| MIG-02 | HIGH | VERIFIED RESOLVED | 01 §2.1/§2.2/§3.1 canonical `online_sessions(auth_id PK,user_id,subscription_id)`; 02 §6.3; docs no longer use online `subscription_key`. | Migration/online tests. |
| MIG-03 / DB-04 | HIGH | VERIFIED RESOLVED | 01 §6 explicitly lists SQL changes for `PruneUsageBefore`, `InsertEvent`, `InsertUsageEvent`, bucket/usage/quota queries with `subscription_key`/`subscription_id` and new ON CONFLICT. | Implement + post-rollup parity tests. |
| MIG-04 | HIGH | **PARTIALLY RESOLVED** | 01 §5 defines route/permission/tx/FK/outbox/audit. **However** 01 line 970 still contains unresolved alternatives/questions for 409 state/conflict conditions (“active operation? ... conflict if ...? ... maybe conflict ... define reject ... else allowed”). | Replace with definitive allowed/conflict state matrix and idempotency/audit result; re-audit. |
| MIG-05 / DB-05 | HIGH | VERIFIED RESOLVED | 01 §2/§3/§4 adds `subscription_id` to `accounting_gaps`, rebuilds `usage_retention_baselines` with `subscription_key`, backfill/queries; 02 §6.3 exact gap scope. | Migration/sibling isolation tests. |
| MIG-06 | HIGH | VERIFIED RESOLVED | 01 §4.3 deterministic existence check per user/tx + unique guard + mismatch fail; crash/restart idempotent. | Crash/restart fixture (separate NEW-01 quota conflict must be fixed). |
| MIG-07 | MEDIUM | VERIFIED RESOLVED | 01 §4 explicit all-history mapping preserving quota totals; owner-decisions resolved default; consequence documented. | Migration fixture/report. |
| MIG-08 | MEDIUM | **PARTIALLY RESOLVED** | 01 §6 and 02 §6.3 add SQL/online/quota/sweep changes; docs 03/04 cover services. **Gap:** no complete file/function/UI inventory for secondary user-centric paths (`app/alerts.go`, `monitoring_live.go`, dashboard/analytics, `domain/subscription.go`, UI/tests) despite Phase 0.4 request. | Add complete source/UI/test change inventory mapped to acceptance tests. |
| MIG-09 | MEDIUM | VERIFIED RESOLVED | 01 §4 preflight/post-check includes gaps/baselines/stats consistency. | Fixture tests. |
| PROTO-01 | HIGH | **PARTIALLY RESOLVED** | 02 §3 defines batch envelope, 2MiB/snapshot, 32 batches, 64MiB state, 50k identities, config/constants update. **Gap:** actual remote `agentremote/gateway.go:633` and `agent/remote_client.go` enforce `agentproto.MaxBodyBytes=64KiB`; doc 02 only says “update CP/Agent state HTTP client/server limits/timeouts” without exact route-specific constants/fields/tests; `authd.Config.MaxStateBytes` validation tied to `MaxControlBodyBytes` needs explicit implementation contract. | Specify exact route/constant changes for local/remote state GET/PUT and tests with >64KiB state. |
| PROTO-02 | HIGH | VERIFIED RESOLVED | 02 §5 exact v1/v2 canonical strings, prefixes, verifier types, proxy v2/v1 lookup, AAD; existing `UNIQUE(tenant,lookup_hash)` prevents proxy secret reuse. | Crypto/authd/CP tests. |
| PROTO-03 | HIGH | VERIFIED RESOLVED | 02 §5 `credentials` array 0..2, at most one per kind; live/offline/v1 adapter behavior specified. | Both-kind offline/live tests. |
| PROTO-04 | HIGH | VERIFIED RESOLVED | 02 §2 separate protocol capability registry; new `server_agents` columns in 01; local/remote validation/gating; mismatch handling. | Implementation + capability tests. |
| PROTO-05 | HIGH | **PARTIALLY RESOLVED** | 02 §1 defines exact `1.0`/`2.0` per endpoint; `ValidateProtocol` change. **NEW-02:** no bootstrap path for new Agent to discover CP v2 without sending v2 fields to old CP (which rejects unknown fields) or sending v1 (CP negotiates 1.0); existing `agentremote/gateway.go:469-470,764` always returns `agentproto.ProtocolVersion` constant. | Define explicit v1 probe/response max-version negotiation or safe dual-shape bootstrap; tests old/new CP/Agent. |
| PROTO-06 | HIGH | **PARTIALLY RESOLVED** | 02 §6.1/§6.2 defines WAL v1/v2, split batches, cursor/offline v2 state. **Gap:** actual `authd/offline.go:152` hard-caps persisted offline state at 4MiB; doc 02 does not raise/partition state or define bound for 50k identities; `AccountingWAL` `maxBytes=16MiB` also not revisited for v1+v2 state. | Define offline state size/partition/rotation and WAL bounds; tests. |
| PROTO-07 | HIGH | VERIFIED RESOLVED | 02 §6.3 exact ResolveAuthID/online/reservation/kick/gap/sweep per subscription; 01 DDL online/gaps/buckets. | Linux Core/Agent sibling isolation tests. |
| PROTO-08 | HIGH | VERIFIED RESOLVED | 02 §2 CP verification/mismatch/local authd health; explicit existing Agent/authd trust boundary; owner OD-10 security acceptance. | Owner security acceptance + negative tests. |
| PROTO-09 | MEDIUM | VERIFIED RESOLVED | 02 §4/§6 exact v2 DTO fields/validation/audit/decision; 01 DDL. | Contract tests. |
| PROTO-10 | MEDIUM | VERIFIED RESOLVED | 02 §6.3 quantifies local ≤5s/remote ≤35s healthy staleness, alert/reconcile, residual acceptance. | Fault-injection timing tests. |
| FIN-01 | HIGH | VERIFIED RESOLVED | 01 DDL `uq_refunds_active_order`, `uq_ledger_refund_reversal`, refund amount/reversal triggers; 03 §2 full refund. | Concurrency/reversal tests. |
| FIN-02 | HIGH | VERIFIED RESOLVED | 03 §1.1-§1.3 service methods/lock order/retry, split invariants; 01 DDL orders/payments/topup checks/no status duplicate. | Concurrency/failure tests. |
| FIN-03 | HIGH | **PARTIALLY RESOLVED** | 03 §3 coherent request→confirm→processing→reject/mark-paid; 04 §3/§4. **Gap:** 03 line 66 contains unresolved questions about withdrawal `resource_version`/adding version column (“withdrawal.version? ... add version column? ... Fine.”); DDL has no withdrawal version column and `withdrawal_decision` resource_version binding is undefined. | Define exact withdrawal decision resource version/precondition (or add version column) and remove questions; re-audit. |
| FIN-04 | HIGH | VERIFIED RESOLVED | 03 §2 resolution enum/default `no_credit_writeoff`, explicit manual adjustment only web-confirmed/no rewards; OD-13 policy gate. | Owner OD-13 + tests. |
| FIN-05 | MEDIUM | VERIFIED RESOLVED | 01 DDL canonical fulfillment statuses; 04 §2 exact `service_status` mapping. | API/state tests. |
| FIN-06 | MEDIUM | VERIFIED RESOLVED | 03 §5 exact dedupe keys/evaluation/worker/retention; 01 DDL leases/attempts. | Boundary/reset/worker tests. |
| FIN-07 | MEDIUM | VERIFIED RESOLVED | 03 §1.1 exact method signatures/contracts. | Failure injection tests. |
| FIN-08 | MEDIUM | VERIFIED RESOLVED | 03 §1.2 retry helper/SQLSTATE/commit ambiguity/nested/single-active scope. | Real PG concurrency tests. |
| FIN-09 | MEDIUM | VERIFIED RESOLVED | 01 DDL wallet owner length/actor enum/ledger indexes; 03 §1/§2 reconciliation rules. | Role/reconciliation tests. |
| EXT-01 | HIGH | VERIFIED RESOLVED | 03 §4 dispatched reconciler/lease/fencing/generation retry/operator API; 01 DDL fields/FK. | Crash/failure/retry tests. |
| EXT-02 | HIGH | VERIFIED RESOLVED | 03 §5 notification lease/attempt/worker/API; 01 DDL. | Worker crash/stale result tests. |
| EXT-03 | HIGH | VERIFIED RESOLVED | 03 §4 exact effect types/payloads/dedupe keys/producer mapping. | Duplicate/missing tests. |
| EXT-04 | MEDIUM | VERIFIED RESOLVED | 03 §4 lease token/fencing/heartbeat/single-active scope. | Lease expiry tests. |
| EXT-05 | MEDIUM | VERIFIED RESOLVED | 05 §3.1 startup maintenance; 03 §4; 06 §4.4 restore gate. | Restore/startup tests. |
| EXT-06 | MEDIUM | VERIFIED RESOLVED | 03 §6 exact operator API/compensation transitions. | RBAC/audit/state tests. |
| API-01 | HIGH | VERIFIED RESOLVED | 04 §4 challenge-at-web token returned once to authenticated web session, hash only stored, expiry/one-time/rate limit/atomic consume; independent channel option. | Web/API/security/concurrency tests. |
| API-03 | HIGH | **PARTIALLY RESOLVED** | 04 §4 confirmation binding/refund/withdrawal/payment flows; 01 nullable token/encrypted secrets. **Gap:** withdrawal decision resource version/precondition ambiguous (FIN-03/NEW-06); `sensitive_operation_requests` `requested_by_telegram_id`/admin fields now aligned but `withdrawal_decision` binding lacks exact version column. | Same as FIN-03: define resource version/precondition and exact confirm validation; re-audit. |
| API-04 | HIGH | **PARTIALLY RESOLVED** | 04 §1-§3 adds exact DTOs/limits/errors/idempotency/runtime-config/report; many endpoints exact. **NEW-04:** several admin/customer detail responses remain shorthand/undefined: `GET /admins/orders/{id}` “OrderView/detail+payments/settlement/fulfillment summary”; `GET /admins/customers/{id}` “CustomerView+user/subscriptions/wallet summary”; `GET /customers/{telegram_id}` “linked user/subscriptions summary”; `GET /admins/subscriptions/{id}` unspecified; `GET /admins/orders?status=` filter enum not exact; some object fields (`parameters`, `settings`, `product_snapshot`) loosely typed. | Define exact response DTOs/field bounds/filter enums for every endpoint; contract tests; re-audit. |
| API-05 | MEDIUM | VERIFIED RESOLVED | 03 §5/04 §3 notifications exact lease/attempt API; 01 DDL. | Contract/worker tests. |
| API-06 | MEDIUM | VERIFIED RESOLVED | 04 §1.2/§5 all mutating admin ops create `admin_action`/specific sensitive op web-confirmed; controls/OD-10 residual acceptance. | Security review/OD-10 + tests. |
| API-07 | MEDIUM | VERIFIED RESOLVED | 04 §1.3 canonical JSON/7d idempotency row/permanent business keys; 06 §2/§3. | Expiry/restore replay tests. |
| API-08 | MEDIUM | VERIFIED RESOLVED | 04 §1/§1.4 global/per-op limits/timeouts/rate limits/backpressure. | Load/abuse tests. |
| API-09 | MEDIUM | VERIFIED RESOLVED | 04 §3/§5 Telegram-success attestation/max receipts/group validation/residual OD-10/12. | Mock Telegram/security tests. |
| OPS-01 | HIGH | **PARTIALLY RESOLVED** | 04 §1.1/05 §1.3 define runtime-config/report/activation worker. **NEW-03:** `bot_token` returned when activation_state `pending_activation` (before activation requested) contradicting install-without-activation; `activation_state` includes `disabled` in 04 but DDL enum lacks it; deactivate sets idle but `drain_required` rule only activating/rolling_back. 05 §1.3 contains unresolved questions on rollback/failed statuses. | Define exact state/token-serving/drain matrix, add/remove `disabled` consistently, remove questions; re-audit. |
| OPS-02 | HIGH | **PARTIALLY RESOLVED** | 05 §1 status table/API transitions mostly exact; encryption/AAD/redaction specified. **Gap:** 05 line 26 contains unresolved questions about invalid-token response/ciphertext retention/purge (“422 validation? ... retained for audit? ... may be zeroed? ... define...”); failed/revoked ciphertext behavior not fully deterministic. | Replace with exact deterministic failure-state/ciphertext/response rules; tests; re-audit. |
| OPS-03 | HIGH | **PARTIALLY RESOLVED** | 05 §2 exact bundle/user/dirs/tmpfiles/unit/server flags mostly; **Gap:** 05 line 104 says helper tmpfiles command “maybe only installer uses direct fixed path”; line ~101 says panel-only bot component “optional/standalone? Define”; exact helper protocol/installer calls unresolved; NEW-07 StartLimit in wrong systemd section. | Define exact helper/installer calls and panel-only behavior; fix unit; re-audit. |
| OPS-04 | HIGH | VERIFIED RESOLVED | 05 §3 exact restore/rollback/upgrade/startup maintenance hooks; 06 §4. | Implementation/VM/PG tests. |
| OPS-05 | MEDIUM | VERIFIED RESOLVED | 05 §4 exact rotation fields/AAD/confirmation clearing. | Rekey/backup tests. |
| OPS-06 | MEDIUM | **PARTIALLY RESOLVED** | 04 §1/05 §2 exact dirs/modes/server flags/socket; **Gap:** NEW-07 `StartLimitIntervalSec/Burst` under `[Service]` instead of `[Unit]`; systemd ignores/warns; unit validation not specified for section placement. | Move directives to `[Unit]`; unit test; re-audit. |
| OPS-07 | MEDIUM | VERIFIED RESOLVED | 05 §1.2 dedicated getMe client/error sanitization/redaction/no proxy. | Mock network/canary tests. |
| OPS-08 | MEDIUM | VERIFIED RESOLVED | 05 §1.2 exact web endpoints/auth/step-up/audit. | API/UI tests. |
| OPS-09 | MEDIUM | **PARTIALLY RESOLVED** | 05 §5 health/doctor/result/schema derived; **Gap:** bot activation state `disabled`/`idle` naming mismatch with DDL/04 (NEW-03); some doctor fields/token statuses mapping not exact with activation state machine. | Align exact state enums/health fields; tests; re-audit. |
| DB-01 | HIGH | VERIFIED RESOLVED | 01 §1-§2.1 SQLite FK-safe procedure/runner extension/child ordering/foreign_key_check. | Migration test with populated child rows. |
| DB-02 | HIGH | VERIFIED RESOLVED | 01 §2/§3 complete paired SQLite/PG DDL for all changed/new tables, triggers, indexes; fixed GLOB/bytea/jsonb/order/FKs. | Real PG migration execution tests. |
| DB-03 | HIGH | VERIFIED RESOLVED | 01 DDL constraints/indexes/triggers for refunds/reversals/orders/payments/wallets/notifications/outbox/sensitive ops; 03 service invariants. | Constraint negative tests. |
| DB-04 | HIGH | VERIFIED RESOLVED | 01 §6 repository SQL update list for retention/usage/quota. | Rollup/quota parity tests. |
| DB-05 | HIGH | VERIFIED RESOLVED | 01 §2/§4 gaps/baselines; 02 §6.3. | Migration tests. |
| DB-06 | MEDIUM | VERIFIED RESOLVED | 03 §1.2 locking/retry/SQLSTATE/commit/nested/single-active. | Real PG concurrency tests. |
| DB-07 | MEDIUM | VERIFIED RESOLVED | 01 §1-§4 ordered migrations/rebuilds/triggers/data_migrations immutability. | Migration fixtures/parity tests. |
| DB-08 | MEDIUM | VERIFIED RESOLVED | 01 §2.3/§3.3/§6 trigger/role revokes exact. | PG runtime role tests. |
| DB-09 | MEDIUM | VERIFIED RESOLVED | 01 §2/§3/§5 FK delete matrix/hard-delete tx. | Delete/FK tests both dialects. |
| RET-01 | HIGH | VERIFIED RESOLVED | 06 §1/§4 coherent scrub-all-seven-day-backups policy, SQLite snapshot/PG scratch DB hooks, no in-window contradiction. **NEW-06:** doc 06 line 50 has “token_consumed_at keep?” question; minor but needs cleanup. | Replace question with exact retained/cleared field; backup inspect/restore tests. |
| RET-02 | HIGH | VERIFIED RESOLVED | 06 §1 honest running-service guarantee/downtime/backup/WAL/PITR limits; OD-03 owner gate. | Service-down/backup/PITR tests + owner sign-off. |
| RET-03 | HIGH | VERIFIED RESOLVED | 01 nullable token hash/encrypted secrets; 06 §2 exact per-table purge fields/indexes/sweep. | Purge/secret scan tests. |
| RET-04 | MEDIUM | VERIFIED RESOLVED | 06 §1 explicit receipt metadata classification; OD-12 owner/legal. | Privacy sign-off/tests. |
| RET-05 | MEDIUM | VERIFIED RESOLVED | 06 §3 permanent idempotency per op + support message unique key. | Redelivery/restore tests. |
| RET-06 | MEDIUM | VERIFIED RESOLVED | 06 §2 conversation atomic update/guard, sweep ordering. | Concurrency/cascade tests. |
| RET-07 | MEDIUM | VERIFIED RESOLVED | 06 §2 exact fields/criteria/indexes for notifications/outbox/idempotency/sensitive ops; 01 indexes. | Retention sweep tests. |
| RET-08 | MEDIUM | VERIFIED RESOLVED | 06 §5/owner-decisions OD-01/02/03/11/12 safe defaults/owner gates. | Owner/legal sign-off. |
| TEST-01 | HIGH | **PARTIALLY RESOLVED** | acceptance-test-matrix adds deterministic fixtures/commands/assertions/source components for Phase 0.4 failure modes. **Gap:** omits tests for new HIGH/MEDIUM failures NEW-01 quota conflict, NEW-02 v2 negotiation bootstrap, NEW-03 runtime-config activation/token/drain, NEW-04 detail DTO contracts, NEW-05 offline state limit, NEW-07 systemd unit section, NEW-08 remote state limit. | Add deterministic tests/fixtures for all new findings and map to source components; re-audit. |
| TEST-02 | HIGH | VERIFIED RESOLVED | Status discipline preserved; all Specified/not implemented/not tested/not runtime verified; no false claims. | Actual evidence later. |
| TEST-03 | MEDIUM | VERIFIED RESOLVED | Exact commands/fixtures/assertions/source mapping in acceptance matrix. | Test implementation. |
| TEST-04 | MEDIUM | **PARTIALLY RESOLVED** | Security/ops/retention integration tests added; **Gap:** missing tests for new HIGH/MEDIUM security/ops/compatibility issues NEW-01..08 (activation token serving, systemd unit section, remote state limit, offline state cap, quota conflict). | Add tests and evidence; re-audit. |
| TEST-05 | MEDIUM | VERIFIED RESOLVED | Readiness gate and owner gates documented. | Owner authorization + gate evidence. |
| L-01 | LOW | VERIFIED RESOLVED | 05 §2.1 standalone/agent + PanelOnly terminology aligned. | Docs implementation. |
| L-02 | LOW | VERIFIED RESOLVED | 01 DDL/03 §1.3/04 §2 canonical names. | Code/tests. |
| L-03 | LOW | VERIFIED RESOLVED | 05 §5 schema version derived from store.SchemaVersion. | API test. |
| L-04 | LOW | VERIFIED RESOLVED | 01 §4/owner-decisions default legacy credential policy documented. | Owner optional confirmation. |

## Independent status counts

- `VERIFIED RESOLVED`: **63**
- `PARTIALLY RESOLVED`: **15** (`MIG-04`, `MIG-08`, `PROTO-01`, `PROTO-05`, `PROTO-06`, `FIN-03`, `API-03`, `API-04`, `OPS-01`, `OPS-02`, `OPS-03`, `OPS-06`, `OPS-09`, `TEST-01`, `TEST-04`)
- `NOT RESOLVED`: **0**
- `NOT VERIFIABLE` at design level: **0** (runtime evidence absent for all 78; no tests run)

**Result:** Phase 0.5 did **not** fully resolve every Phase 0.4 finding; 15 remain partially resolved, including HIGH findings. See [`09-new-findings.md`](09-new-findings.md) for the newly identified defects and exact required corrections.
