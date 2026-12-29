# 09 — New Findings Discovered in Phase 0.6 Re-Audit

Every finding below is new relative to Phase 0.4 (or an unresolved defect exposed by Phase 0.5 remediation). Each includes ID, severity, evidence/source refs, affected specification, failure scenario, independent status, and required next action. All are design-level; runtime remains NOT VERIFIED.

## NEW-01 — HIGH — Quota migration conflict (user + access-profile same period) and undefined new-subscription quota initialization
- **Affected specification:** Phase 0.5 doc 01 §4.3 line 948; doc 02 §4; Phase 0.3 doc 01 §5.3.
- **Evidence/source:** Existing `0003_users_accounting.sql:100-117` unique index `uq_traffic_quotas_active` on `(tenant_id,subject_type,subject_id,period) WHERE enabled=1` permits simultaneous user-subject quota and access-profile-subject quota for the same period because `subject_type`/`subject_id` differ. Existing evaluation loads both (`store/sqlite/accounting.go:149-156`; `app/accounting.go:336-363`). Phase 0.5 doc 01 updates user quota in place to `subject_type='subscription', subject_id=S.id, period=P`, then clones profile quota to the same `(tenant_id,'subscription',S.id,P)`, violating the unique index. Preflight only checks duplicate enabled quota per same subject/period, not this combination. Phase 0.5 also has no rule for quotas of a **new** subscription created after migration (clone profile quota? default? explicit only?).
- **Failure scenario:** Migration fails with unique constraint violation on legitimate existing data; arbitrary precedence silently drops a quota limit/action; new second subscription gets no subscription quota (unexpected unlimited/no limit) or shares legacy quota, violating independent quota isolation.
- **Status:** **NEW ISSUE** (not resolved by Phase 0.5).
- **Required next action:** Define deterministic mapping for simultaneous user+profile quotas same period (preserve effective semantics, e.g. merge/stricter limit/action with documented rule and schema support if multiple subscription quotas per period are required), add preflight/post-check/fixtures; define new-subscription quota initialization (access-profile quotas cloned atomically on subscription creation, plus explicit/default quotas) and tests.

## NEW-02 — HIGH — Protocol v2 negotiation bootstrap deadlock
- **Affected specification:** Phase 0.5 doc 02 §1 table lines 11-16.
- **Evidence/source:** Existing `agentremote/gateway.go:418-423,666-678` strictly decodes `HeartbeatRequest`/`EnrollRequest` and rejects unknown fields/unsupported protocol; `HeartbeatResponse`/`EnrollResponse` always return `ProtocolVersion: agentproto.ProtocolVersion` (`gateway.go:469-470,761-764`) which is `"1.0"` (`agentproto/protocol.go:18-21`); `ValidateProtocol` accepts only `1.x` (`protocol.go:518-520`). Doc 02 says new Agent v2 adds fields to Enroll/Heartbeat and CP responds min(agent,CP max). Old CP rejects v2 fields; sending v1 to new CP negotiates 1.0. No bootstrap probe/additive max-version advertisement is defined.
- **Failure scenario:** New Agent against old CP gets schema rejection; new Agent against new CP remains negotiated 1.0 and never advertises v2 capabilities; mixed-version rollout cannot progress; if Agent sends v2 blindly old CP breaks.
- **Status:** **NEW ISSUE** (PROTO-05 PARTIALLY RESOLVED).
- **Required next action:** Define explicit bootstrap: v1 request/response advertises CP supported max version in additive field ignored by old Agents; Agent then uses v2 fields only after CP advertises 2.0; or separate capability probe endpoint; specify old CP/new CP/new Agent matrix and tests.

## NEW-03 — HIGH — Runtime-config token serving before activation, `disabled` state mismatch, deactivate drain contradiction
- **Affected specification:** Phase 0.5 doc 04 §1.1 lines 22/30; doc 05 §1.2 deactivate bullet/§1.3 lines 40-41; doc 01 DDL `bot_activation_state.status` lines 197/647.
- **Evidence/source:** Doc 04 allows `bot_token` when token status `validated_pending_activation` AND activation_state in `pending_activation|activating|active|rolling_back`; doc 05 §1.3 sets activation_state `pending_activation` immediately after validation success, before activation requested; bot runtime-config therefore receives token and can start Telegram polling while owner expects bot idle/unactivated. Doc 04/05 list `disabled` activation state but DDL CHECK enum has no `disabled`. Doc 05 deactivate sets state `idle` and claims `drain_required=true`, while doc 04 only sets `drain_required=true` for `activating|rolling_back`; bot does not drain on deactivate. Doc 05 lines 40-41 contain unresolved questions for failed/rollback candidate status.
- **Failure scenario:** Installation with validated token but no activation starts bot/polls Telegram contrary to owner decision; deactivate leaves bot polling old token; DB cannot store `disabled` state; rollback activation status implementation-dependent.
- **Status:** **NEW ISSUE** (OPS-01/OPS-09 PARTIALLY RESOLVED).
- **Required next action:** Define exact matrix (token served only in activating/active/rolling_back; `pending_activation` never serves token; add/remove disabled consistently in DDL/docs/doctor; deactivate sets drain instruction/state bot honors; exact rollback candidate statuses); update state machine/tests.

## NEW-04 — HIGH — Bot API admin/customer detail response contracts still incomplete
- **Affected specification:** Phase 0.5 doc 04 §2/§3 lines 127, 160-161, 182 and related tables.
- **Evidence/source:** Exact DTOs exist for many objects, but `GET /customers/{telegram_id}` response “CustomerView + linked user/subscriptions summary”, `GET /admins/orders/{id}` “OrderView/detail+payments/settlement/fulfillment summary”, `GET /admins/customers/{id}` “CustomerView+user/subscriptions/wallet summary”, `GET /admins/subscriptions/{id}` “subscription detail/usage; read-only” have no exact response DTO/field types/bounds; `parameters:object`, `settings`/`product_snapshot` open objects in several views; filter enums/cursor field bounds for admin lists incomplete.
- **Failure scenario:** Independent bot/H2MP implementations produce incompatible detail response JSON; contract tests cannot be generated; client integration/authorization assumptions diverge.
- **Status:** **NEW ISSUE** (API-04 PARTIALLY RESOLVED).
- **Required next action:** Define exact DTOs/field types/requiredness/bounds/nested enums for every endpoint response and filter; add shared contract tests.

## NEW-05 — MEDIUM — Offline accounting state 4 MiB cap / WAL byte limits not updated for v2/multi-sub
- **Affected specification:** Phase 0.5 doc 02 §6.1/§6.2.
- **Evidence/source:** Actual `implementation/internal/authd/offline.go:147-155` rejects persisted offline accounting JSON > 4 MiB (`authd: offline accounting state too large`); v2 state adds auth_id-keyed reservations/overruns/conflicts/local_max for up to 50k identities; doc 02 does not change limit/partition/rotation or define error handling. Actual `agent/accounting_wal.go:23,184-198` WAL `maxBytes=16 MiB` not revisited for v1+v2 separate pending arrays.
- **Failure scenario:** Large multi-sub node offline ledger exceeds 4 MiB; every offline decision fails persistence/returns internal error/denies auth during CP outage; WAL backpressure gaps or inability to retain pending v1/v2 events.
- **Status:** **NEW ISSUE** (PROTO-06 PARTIALLY RESOLVED).
- **Required next action:** Define offline state size/partition/retention/rotation and exact failure behavior; update WAL limits for v1+v2; add large-state tests.

## NEW-06 — HIGH — Unresolved questions/tentative language in normative Phase 0.5 sections
- **Affected specification & evidence:**
  - doc 01 line 970: hard-delete 409/conflict conditions/questions (MIG-04).
  - doc 03 line 66: withdrawal version/resource_version questions (“withdrawal.version? ... add version column? ... Fine.”) (FIN-03/API-03).
  - doc 05 line 26: invalid token response/ciphertext retention/purge questions (OPS-02).
  - doc 05 lines 40-41: activation rollback/candidate status questions (OPS-01).
  - doc 05 lines 101/104: panel-only bot install “optional/standalone? Define”; helper tmpfiles “maybe only installer uses direct fixed path” (OPS-03).
  - doc 06 line 50: `token_consumed_at keep? ... support text? no` (RET-01).
- **Failure scenario:** Critical behavior left to developer interpretation; different implementations violate auth/financial/retention expectations; implementation readiness cannot be asserted.
- **Status:** **NEW ISSUE** (MIG-04/FIN-03/API-03/OPS-01/OPS-02/OPS-03/RET-01 PARTIALLY RESOLVED).
- **Required next action:** Replace every question/tentative choice with one definitive normative rule/schema/state transition; add tests; re-audit.

## NEW-07 — MEDIUM — `h2mp-bot.service` StartLimit directives in wrong systemd section
- **Affected specification:** Phase 0.5 doc 05 §2.2 lines 70-71.
- **Evidence/source:** Unit places `StartLimitIntervalSec=300` and `StartLimitBurst=5` under `[Service]`; systemd `StartLimitIntervalSec`/`StartLimitBurst` are `[Unit]` directives; unit validation does not check section placement.
- **Failure scenario:** Crash-loop protection ignored/warned; bot restart storm; unit hardening tests pass while start limit ineffective.
- **Status:** **NEW ISSUE** (OPS-03/OPS-06 PARTIALLY RESOLVED).
- **Required next action:** Move directives to `[Unit]`, update validation/test/reboot/crash-loop tests.

## NEW-08 — MEDIUM — Remote authd-state 64 KiB transport cap vs 64 MiB v2 state; exact route-specific limit changes missing
- **Affected specification:** Phase 0.5 doc 02 §3.
- **Evidence/source:** `agentremote/gateway.go:633-635` rejects authd-state response if `len(res.body) > agentproto.MaxBodyBytes` (64 KiB; `agentproto/protocol.go:25`); remote gateway request/body paths use same 64 KiB (`gateway.go:399-403,658-659`); `agent/remote_client.go:364-368` `AuthdState` uses `c.call` (same agentproto body limits); `authd/config.go:24,150` default `MaxStateBytes=4 MiB` and validation `<= MaxControlBodyBytes` (`authd/types.go:27-28` 8 MiB). Doc 02 sets 64 MiB state and says update “CP/Agent state HTTP client/server limits/timeouts” but does not specify exact per-route constants/client/server changes/tests.
- **Failure scenario:** Raising authd local state without route-specific remote limit changes causes every remote v2 state fetch >64 KiB to fail HTTP 500; remote multi-sub rollout impossible; if limits raised without timeout increases, 5s sync/2-3s coordinator timeout fails.
- **Status:** **NEW ISSUE** (PROTO-01 PARTIALLY RESOLVED).
- **Required next action:** Specify exact constants/route-specific body limits/timeouts for agentremote gateway `authd-state`, agent remote client, agent authd_sync, authd control server, CP coordinator; add >64 KiB/max state tests.

## Summary

New material issues: **5 HIGH** (`NEW-01`, `NEW-02`, `NEW-03`, `NEW-04`, `NEW-06`), **3 MEDIUM** (`NEW-05`, `NEW-07`, `NEW-08`). No new CRITICAL issue found; API-02 card exposure remains design-resolved.
