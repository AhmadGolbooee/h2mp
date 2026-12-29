# 10 — Consolidated Findings, Owner Decisions and Readiness Recommendation

**Audit verdict: `NOT READY`**  
No source, migration, schema, dependency, configuration, service or production data was modified; no tests or migrations were run.

## 1. Consolidated CRITICAL and HIGH findings

| ID | Severity | Area | Finding (summary) | Primary affected Phase 0.3 document | Required correction | Owner decision? |
|---|---|---|---|---|---|---|
| API-02 | **CRITICAL** | Bot API/security | `sensitive_operation_requests.parameters` can store plaintext `card_number` while only `reseller_withdrawals.card_number_ciphertext` is encrypted; card data in generic JSON/backups/audit. | 04 §2.1/§3.1; 06 §3.1/§3.3 | Exclude/encrypt card in dedicated encrypted field with exact AAD; parameters store masked/reference only; canonical hash/display rules; card/secret scans. | No |
| MIG-01 / DB-01 | HIGH | Migration/DB | SQLite rebuilds of `subscriptions`/`traffic_quotas` fail/unsafe under migration runner single tx + `foreign_keys=1` with populated child rows; no exact FK-safe procedure. | 06 §1/§2.2/§2.4; 01 §4 | Define exact FK-off/connection/rebuild/child ordering/foreign_key_check procedure and tests with child rows. | No |
| MIG-02 | HIGH | Migration/DB | `online_sessions` schema contradicts docs 01/02/06 (`subscription_key` vs `auth_id`/`subscription_id`). | 01 §5.4; 02 §5.1; 06 §2.5 | Choose canonical schema/backfill and update all docs/queries/tests. | No |
| MIG-03 / DB-04 | HIGH | Migration/DB | Existing `PruneUsageBefore` and usage upserts use old `traffic_usage_buckets` PK/columns; new PK breaks `ON CONFLICT` or loses subscription attribution/quota totals. | 06 §2.5; 01 §5.4 | Update all bucket/usage/retention SQL/queries to include subscription key; tests for post-migration rollup/quota totals. | No |
| MIG-04 | HIGH | Migration/API | Hard subscription deletion lacks exact API/route/permission/transaction/FK/audit contract; existing DELETE revokes. | 01; 02; 04; 06 | Define distinct real-delete operation, transaction/FK/history/external effects/tests. | No |
| MIG-05 / DB-05 | HIGH | Migration/DB | `accounting_gaps` (and `usage_retention_baselines`) have no subscription/auth scope; user gap blocks sibling subscriptions. | 01; 02; 06 | Add gap subscription/auth scope/migration/queries/tests; handle baselines table. | Possibly legacy gap semantics |
| MIG-06 | HIGH | Migration | Access-profile quota clone backfill lacks exact per-row idempotency; rerun can duplicate/unique-fail. | 01 §4/§5.3 | Deterministic IDs/lookup/checkpoint/restart tests. | No |
| PROTO-01 | HIGH | Protocol | Snapshot v2 50,000 identities conflicts with 2 MiB snapshot / 4 MiB state / control limits; bound unresolved. | 02 §3.2/§7 | Freeze exact size/batching/limit/timeout contract and tests. | Capacity acceptance possible |
| PROTO-02 | HIGH | Protocol | Credential hash v2 prefix/canonicalization/verifier selection and proxy lookup algorithm left to implementation; proxy auth lacks subscription ID. | 02 §3.3/§4.1 | Exact derivation/prefix/verifier field/proxy lookup algorithm/index/tests. | No |
| PROTO-03 | HIGH | Protocol | Subscription can have both userpass and proxy_password active, but v2 identity has one credential; offline behavior ambiguous/divergent. | 02 §3.1; 01 §5.2 | Enforce one credential kind or support bounded credential list; migration/owner policy/tests. | Yes if restricting kinds |
| PROTO-04 | HIGH | Protocol | Agent capability names rejected by existing `ops.Engine.Heartbeat`/enrollment `KnownTaskType`; no registry/namespace/storage/gating changes specified. | 02 §2.2 | Separate capability registry/validation, local/remote propagation, CP gating/errors/tests. | No |
| PROTO-05 | HIGH | Protocol | `protocol_version` `2`/`2.0` conflicts with existing `ValidateProtocol` accepting only `1.x`; per-endpoint negotiation undefined. | 02 §2.1/§4/§5/§6 | Freeze version strings, dual-shape decoding/validation per endpoint, mixed-version tests. | No |
| PROTO-06 | HIGH | Protocol | WAL v1/v2 mixed pending events/cursor transition/offline persisted ledger migration not implementable; no exact format/split algorithm. | 02 §5.1/§9 | Define WAL v2 schema/discriminator/batch splitting/cursor/offline migration/reconciliation/tests. | No |
| PROTO-07 | HIGH | Protocol | Online/connection/kick/gap isolation remain user-centric; no exact v2 algorithm/repository/target/idempotency contract. | 02 §5.1/§8; 06 §2.5 | Exact auth-ID online/reservation/kick/gap/sweep design + code inventory/tests. | No |
| FIN-01 | HIGH | Finance/DB | Refund/reversal uniqueness/full-order amount/cumulative cap constraints missing from DDL. | 06 §3.2/§3.3 | Add unique/check/partial indexes/triggers and concurrency tests. | No |
| FIN-02 | HIGH | Finance/DB | Split-payment/order/payment/wallet-topup invariants and exact transaction-aware service API/locks not fully specified/enforced. | 06 §3.2/§3.3/§5; 03 | Exact service tx contract, state/amount constraints/sync, split algorithm, tests. | No |
| FIN-03 | HIGH | Finance/API | Withdrawal lifecycle conflicts: no withdrawal/reserve until web confirmation vs admin decision-request requiring withdrawal ID; processing/paid/release transitions missing. | 04 §2/§3; 06 §3.3 | Exact request/confirmation/withdrawal/payout/release state machine/API/ledger/tests. | Possibly payout confirmation |
| EXT-01 | HIGH | External effects | `dispatched` outbox rows have no lease/recovery/terminal transition; manual retry conflicts with `ops` idempotency returning failed task. | 03 §2/§3; 06 §3.3 | Complete outbox state machine incl. dispatched/task linkage/retry key semantics/FK/tests. | No |
| EXT-02 | HIGH | External effects/API | `commerce_notifications` lacks lease/token/attempt fields required by API/worker; no crash-safe claim/result. | 04 §2.1; 06 §3.3 | Add lease/attempt schema/API/claim/reclaim/result idempotency/tests. | No |
| API-01 | HIGH | Bot API/security | Minimum web-panel confirmation cannot deliver token (only hash stored, no token returned, confirm requires token; independent channel deferred). | 04 §3 | Define exact token delivery/display/independent channel/one-time flow; owner selects channel; tests. | Yes (OD-04) |
| API-04 | HIGH | Bot API | API still lacks exact DTO/endpoint schemas/types/bounds/limits/errors/idempotency/audit for many operations; runtime-config/report inconsistent. | 04 §1/§2 | Provide complete normative machine/field contracts + shared tests. | No |
| OPS-01 | HIGH | Installer/rotation | `runtime-config` withholding token/version conflicts with bot observing desired change/drain; `runtime/report` endpoint/worker undefined. | 04 §1.1; 05 §3 | Exact runtime-config states/report API/activation worker/timing/tests. | No |
| OPS-02 | HIGH | Installer/token | Token validation failure/storage/retry state machine ambiguous (store pending vs not, fingerprint resubmission, version/validate semantics). | 05 §1/§2 | Exact persistence/state transition/API idempotency/retry/cleanup/tests. | No |
| OPS-03 | HIGH | Installer | Installer/helper/tmpfiles/unit/bundle/service-user/server-socket changes remain conceptual; actual fixed lists/channels/no tmpfiles. | 05 §2/§4/§5 | Exact file-level changes for artifact validation/users/tmpfiles/unit/helper/server flags/doctor/cleanup/tests. | No |
| OPS-04 | HIGH | Installer/restore | Restore/rollback/upgrade orchestration doesn't integrate bot stop check, post-restore purge/reconciliation hooks, PG scripts. | 05 §5; 07 §5; 03 §3.4 | Exact code-path sequence/hooks/refusal/order/tests. | No |
| DB-02 | HIGH | Database parity | PostgreSQL DDL not executable as written (`GLOB`, `X''`, JSONB defaults, forward FKs to refunds/withdrawals, missing exact dialect statements). | 06 §3/§4 | Complete paired executable DDL/order/dialect checks/triggers/grants/tests. | No |
| DB-03 | HIGH | Database parity | Missing constraints for refunds/reversals, wallet ownership, notification leases, outbox task FK, token-hash purge nullable/redaction, order/payment/topup consistency. | 06 §3 | Add exact constraints/indexes/triggers/nullable fields/negative tests. | No |
| RET-01 | HIGH | Retention/backup | Backup scrub policy contradictory (scrub all seven-day data vs backup may contain in-window data) and no concrete hooks in SQLite/PG backup paths. | 07 §5/§6; 05 §5 | Choose coherent policy, exact scrub algorithms/hooks/tests/owner acceptance. | Yes (OD-03) |
| RET-02 | HIGH | Retention | Maximum seven-day guarantee not enforceable across service downtime/backups/WAL/PITR; headline guarantee conflicts with admitted residual retention. | 07 §1/§2/§5/§8 | Define precise scope/guarantee/offline semantics/backup-WAL policy/owner-legal acceptance; align tests. | Yes (OD-01/03) |
| RET-03 | HIGH | Retention/DB | Token-hash purge conflicts with NOT NULL DDL; parameters/card and temp-row purge criteria/timestamps/indexes missing/inconsistent. | 07 §4; 06 §3 | Change DDL/redaction/classification/sweep queries/tombstones/tests. | Possibly legal/financial retention |
| TEST-01 | HIGH | Tests | Acceptance matrix too coarse/non-deterministic and omits identified failure modes; not mapped to code/fixtures/commands. | 08 §1-§3 | Atomic test specs/fixtures/commands/assertions/code mapping incl. all findings. | No |
| TEST-02 | HIGH | Tests | No tests executed; baseline/new/runtime evidence absent. | 08 §3 | After authorization run baseline/new/runtime evidence; keep NOT VERIFIED. | No |

## 2. Medium and low findings summary

### Medium
- **MIG-07:** Historical user usage from revoked subscriptions reattributed to current active subscription without explicit product/owner acceptance.
- **MIG-08:** Hidden user-ID/single-active dependencies not enumerated in an exact file/function/test/UI inventory.
- **MIG-09:** Preflight/post-check omits `accounting_gaps`, `usage_retention_baselines`, `subscription_delivery_stats`/connection-reservation integrity checks.
- **PROTO-08:** Agent self-reported capabilities/control-socket trust not independently attested; existing Agent can call `/v1/state` with caller-supplied public key (security acceptance needed).
- **PROTO-09:** Snapshot/decision/audit DTO Go types/field bounds/dual-shape decoder/error semantics not exact.
- **PROTO-10:** Maximum stale snapshot/revocation window not quantified; Core restart/kick one-shot limitations remain.
- **FIN-04:** Overpayment case resolution financial outcome/transaction/API undefined.
- **FIN-05:** Fulfillment/service-status names/derivation inconsistent between docs 03/06; no exact `service_status` query.
- **FIN-06:** Notification dedupe/reset key/generation/evaluation/worker state/retention fields incomplete.
- **FIN-07:** Transaction-aware internal service API still prose, not exact methods/locks/tests.
- **FIN-08:** PostgreSQL retry/commit-ambiguity/nested-tx/lease SQL contract not implementable from prose; single vs multi-replica conflict.
- **FIN-09:** Wallet owner integrity/actor enum/ledger chain invariant/reconciliation contract under-specified.
- **EXT-03:** Producer/dedupe/payload schemas and event-to-effect mapping ambiguous (authd_sync dedupe alternative keys).
- **EXT-04:** Lease heartbeat/fencing/stale-result/multi-worker assumptions unspecified; conflicts with single-active CP docs.
- **EXT-05:** Startup/restore purge/reconciliation gating not integrated into actual server/restore/health paths.
- **EXT-06:** Compensation/manual recovery API/state linkage/audit not exact.
- **API-05:** Notification due/result API/DDL lease/token mismatch.
- **API-06:** Bot residual trust/non-financial admin authority/secret delivery not fully bounded; owner risk acceptance open.
- **API-07:** Idempotency row retention/replay/expiry/restore vs permanent business keys conflict.
- **API-08:** Rate limits/backpressure/per-operation limits/timeouts/cancellation under-specified.
- **API-09:** Receipt message-ID metadata relies on bot attestation without verification/limits; residual risk acceptance needed.
- **OPS-05:** Master-key rotation inventory/AAD coverage for bot token/card/commerce secrets not exact in existing rotation code.
- **OPS-06:** Service/socket/runtime-dir/peer-auth config/cleanup exact changes missing.
- **OPS-07:** `getMe` URL embeds bot token; redaction/no-log guarantee needs exact HTTP client/error policy/tests.
- **OPS-08:** Web-panel token/admin endpoint auth/RBAC/CSRF/step-up/schema/audit/wizard flow not exact.
- **OPS-09:** Health/doctor/install-status schemas/schema_version/failure isolation not exact (example hardcodes schema 18 vs migrations 18-20).
- **DB-06:** PostgreSQL locking/retry helper/SQLSTATE/commit ambiguity/multi-replica scope prose only.
- **DB-07:** Exact migration ordering/index/trigger recreation/`data_migrations` immutability/test plan missing.
- **DB-08:** Append-only ledger role grants/default privileges/trigger test integration not exact.
- **DB-09:** Table-by-table FK delete actions/history/hard-delete ordering not fully enumerated.
- **RET-04:** Receipt metadata/Telegram File ID/caption/source IDs permanent-vs-temporary classification/owner decision missing.
- **RET-05:** Deleting `processed_telegram_updates` after 7d weakens non-financial update dedupe after restore/redelivery.
- **RET-06:** Support conversation retention update/cascade delete can remove in-window messages if metadata update not atomic.
- **RET-07:** Resolved external-effect/notification/idempotency temp records lack exact retention fields/sweep SQL/job integration.
- **RET-08:** Legal/jurisdiction and backup/PITR residual owner decisions remain open.
- **TEST-03:** Matrix lacks exact commands/fixtures/assertions/code mapping.
- **TEST-04:** Missing security/ops/retention integration test cases.
- **TEST-05:** Phase 1 readiness gates and owner decisions unsatisfied.

### Low
- Doc 05 bundle terminology (“standalone/control-plane profiles”) differs from actual release channel names (`standalone`/`agent`) and `PanelOnly` profile; align terminology.
- Doc 03/06 state/status synonyms (`effect_pending`/`effect_retrying`/`externally_pending`, `fulfillment_state` vs `status`) create avoidable documentation drift.
- Doc 04 hardcoded `schema_version: 18` health example conflicts with proposed `0018`–`0020` migrations; derive dynamically.
- Doc 01 §5.6/09 OD-06 legacy credential behavior remains owner/security decision rather than final policy.

## 3. Owner decisions required

| ID | Decision | Why needed | Blocking scope |
|---|---|---|---|
| OD-01 | Legal retention periods for financial/order/payment/ledger/audit records | Seven-day policy excludes essential records; no jurisdiction/legal period supplied | Production legal sign-off / retention acceptance |
| OD-02 | Closed-account/customer PII erasure and deletion-request conflict rules | Retained financial/audit records vs privacy deletion | Production privacy policy |
| OD-03 | Backup/WAL/PITR scrub policy and residual retention acceptance | Backup scrub policy contradictory; WAL/PITR may retain temp data beyond 7 days; actual backups lack scrub hooks | Retention/backup design and production policy |
| OD-04 | Independent confirmation channel and confirmation-token delivery UX | Minimum web-panel flow cannot deliver token; independent channel not selected | Sensitive-operation security/API implementation |
| OD-05 | Delivery policy while external enforcement pending | UI may expose config/QR before `enforced`; product decision | Customer UX/acceptance |
| OD-06 | Legacy user-bound credential policy after a new subscription | Default behavior documented but owner/security decision open | Credential/migration UX |
| OD-07 | Default TTL/lease/retry/limits/rate-limit values | Docs give ranges/defaults but require operator/owner confirmation for production policy | Config/contract finalization |
| OD-08 | Reseller application approval and other non-financial admin actions confirmation policy | Bot direct admin action currently allowed; owner may require stronger confirmation | Admin security policy |
| OD-09 | Add-on package pricing and future gateway provider/callback details | Deferred business details | Later commerce phases |
| OD-10 | Bot-process residual trust risk and high-risk capability controls | Compromised bot can assert admin IDs/read delivery secrets/modify non-financial commerce; owner acceptance/controls not final | Security sign-off |
| OD-11 | Operational/journald log retention policy | Outside H2MP DB seven-day scope; privacy/ops policy needed | Privacy/ops policy |
| OD-12 | Telegram-side receipt/support retention/erasure obligations | H2MP cannot delete Telegram copies/File IDs; owner/legal policy needed | Privacy/legal policy |
| OD-13 | Overpayment case financial resolution outcome | Owner policy says admin review/no auto credit; exact resolution financial effect/API not defined | Financial API/implementation |
| OD-14 | Historical usage attribution for users with revoked + active subscriptions | Migration maps all history to active subscription; product/owner semantics decision | Migration/reporting semantics |
| OD-15 | Subscription credential policy if one active credential kind is chosen | Both userpass and proxy_password active allowed pre-migration; v2 snapshot one credential | Authd/credential migration |

## 4. Final audit conclusion

- **Phase 0.3 internal consistency:** **No.** Contradictions exist in `online_sessions`, confirmation-token delivery/lifecycle, withdrawal lifecycle, outbox/notification states, backup scrub policy, token-hash purge vs DDL, and status/state naming.
- **Match with existing H2MP architecture:** **Insufficient.** Several normative contracts conflict with actual capability validation, protocol version validation, SQLite migration runner/FK behavior, existing retention/quota SQL, installer/helper/bundle fixed lists, and backup/restore paths.
- **Design corrections still needed:** **Yes.** Address all CRITICAL/HIGH findings and record owner decisions before implementation.
- **Phase 1 recommendation:** **Do not authorize Phase 1** from Phase 0.3 as written. Re-audit corrected specifications; runtime verification remains a separate evidence gate.
- **Authorization confirmation:** This audit was read-only. No application source code, existing Phase 0.1/0.2/0.3 documents, migrations, schemas, dependencies, runtime configuration, services, databases or production/deployment state were changed. No tests or migrations were executed. Stop here; do not fix findings or begin Phase 1 without explicit owner authorization.
