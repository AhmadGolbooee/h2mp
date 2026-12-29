# 02 — Resolution of the Eight Phase 0.6 New Findings

**Status of all items: RESOLVED at design level.** Detailed normative contracts are in `04`–`08`; this document records the exact resolution of each Phase 0.6 new finding and its cross-references.

---

## NEW-01 (HIGH) — Quota migration coexistence and new-subscription quota initialization

**Original defect:** existing `traffic_quotas` unique enabled index `(tenant_id,subject_type,subject_id,period) WHERE enabled=1` allows a user-subject quota and an access-profile-subject quota for the same period; Phase 0.5 migration updated the user quota to `subject_type='subscription', subject_id=S.id` and then cloned the profile quota to the same `(tenant,subscription,S.id,period)`, causing a unique violation or arbitrary precedence/loss. New subscription quota initialization was unspecified.

**Resolution (normative in `05-database-and-migration-final-contract.md` §1 and §3):**

1. **Quota identity:** add `origin_key TEXT NOT NULL DEFAULT 'explicit' CHECK (length(origin_key) BETWEEN 1 AND 128)` to `traffic_quotas` in both SQLite and PostgreSQL (corrected 0018/0019 DDL). Replace active unique index with `(tenant_id, subject_type, subject_id, period, origin_key) WHERE enabled=1` (PG `enabled=TRUE`). Closed origin key formats:
   - `explicit` — admin-created explicit quota for the subject.
   - `legacy_user` — migrated user-subject quota.
   - `access_profile:<access_profile_id>` — quota cloned from that access profile.
2. **Conflict detection:** preflight checks each active-subscription user for enabled user quota (≤1 per period by old index) and enabled profile quota (≤1 per period per profile). Both are legal and preserved under distinct origin keys. Preflight fails closed if target `(subscription, period, origin_key)` already exists with non-identical `limit_bytes/reset_anchor/action/enabled`, if duplicate enabled rows for the same origin/period exist, or if profile ID is missing.
3. **Deterministic backfill (per user, one transaction, recorded in `data_migrations`):**
   - `UPDATE traffic_quotas SET subject_type='subscription', subject_id=S.id, origin_key='legacy_user', updated_at=:now WHERE tenant_id=:t AND subject_type='user' AND subject_id=:u AND enabled=1`.
   - For each enabled `subject_type='access_profile'` quota `Q` of `S.access_profile_id`: lookup `(tenant, 'subscription', S.id, Q.period, 'access_profile:'||Q.id)`; if absent insert new UUIDv7 row copying period/limit/anchor/action/enabled/version=1/created/updated and `origin_key='access_profile:'||Q.id`; if present verify all fields equal Q else fail closed. The old profile quota row remains for legacy/profile use and is not deleted.
   - Existing explicit subscription quota with `origin_key='explicit'` is untouched.
   - The subscription identity's quota set is the union of all enabled subscription quotas; `EvaluateQuotaSet` evaluates all of them over shared subscription usage, preserving the previous user+profile AND semantics and avoiding double-counting (usage is per subscription, not per quota).
   - Re-running on crash is idempotent: the user quota predicate matches only remaining `subject_type='user'` rows; clone lookup verifies existing exact row; `data_migrations` records completion.
4. **Post-checks:** for each migrated user, multiset of enabled quota `(period, limit_bytes, reset_anchor, action)` equals pre-migration union of user+profile quotas; usage totals preserved; no duplicate per `(tenant,subject_type,subject_id,period,origin_key)`; `foreign_key_check` clean; SQLite and PG identical logical rows.
5. **New-subscription initialization:** inside every subscription creation transaction (paid order settlement `create_subscription`/`create_independent_subscription`, gift claim, admin/gift creation), for each enabled `access_profile` quota `Q` of the selected access profile, insert subscription quota with `origin_key='access_profile:'||Q.id` copying fields, unless an identical row already exists (renewal/idempotent retry verifies equality). Explicit subscription quotas are never overwritten. User-subject quotas are never cloned to a subscription. Subscription creation fails closed if quota insertion conflicts with non-identical existing row.
6. **Subscription-scoped accounting:** quota evaluation for subscription identity selects only enabled subscription quotas for `(tenant,'subscription',subscriptionID)` across all origin keys; usage/reservations use subscription key/ID only; no user-wide sum. Legacy identity uses only `user`/`access_profile` quotas as before. Notifications/usage/quota snapshots include all quota IDs (max 32 per identity).

**Tests:** `MIG-T08`, `MIG-T09`, `ID-T03`, `FIN-T08` (SQLite + PostgreSQL, crash/restart, dual-quota fixture, new subscription isolation).

---

## NEW-02 (HIGH) — Protocol v2 negotiation bootstrap

**Original defect:** new Agent sending v2 JSON fields to old CP is rejected by strict unknown-field decoding; sending v1 JSON to new CP negotiates 1.0; no v1-safe advertisement/probe existed.

**Resolution (normative in `04-protocol-and-transport-final-contract.md` §1):**

1. **Bootstrap exchange:** All Agent requests initially use the exact legacy v1 JSON body. New Agent adds request header `X-H2MP-Protocol-Versions: 1.0,2.0` (max 32 bytes, exact comma-separated versions). Old CP ignores unknown HTTP headers and returns its existing v1 response with no new headers/fields. New CP adds response header `X-H2MP-Supported-Protocol-Versions: 1.0,2.0` on `/agent/v1/enroll` and `/agent/v1/heartbeat` responses. Old Agents ignore unknown response headers.
2. **Version selection:** New Agent considers 2.0 supported only after receiving `X-H2MP-Supported-Protocol-Versions` containing `2.0`. It then sends heartbeat/usage/authd-state requests with header `X-H2MP-Protocol-Version: 2.0` and v2 body fields (for heartbeat/usage) or v2 manifest Accept header (authd-state). New CP selects v2 decoder only when this header is present and the body `protocol_version` is `"2.0"`; it verifies both match. It stores `server_agents.protocol_capabilities`/negotiated version only after valid v2 heartbeat.
3. **Enrollment remains v1-compatible:** enroll is always sent with v1 body (optionally with versions request header); new CP returns base v1 enroll response fields (old Agent strict decoder remains valid) plus `X-H2MP-Supported-Protocol-Versions`. Negotiation upgrade occurs on the first heartbeat; a new Agent does not send v2 usage/state until selected.
4. **Unsupported/mismatch:** old CP has no supported header → new Agent stays 1.0. If Agent configured `min_protocol=2.0` and no 2.0 support is observed → fails closed with `protocol_version_unsupported`, keeps v1 local state, no v2-only data generated. New CP receiving `X-H2MP-Protocol-Version: 2.0` without support or with malformed/unsupported version returns 426 `protocol_version_unsupported`; body/header version mismatch returns 400 `schema_invalid`. Old CP receiving v1 only continues unchanged.
5. **Upgrade/rollback/mixed deployment:** CP/schema/feature flag first; new Agent/authd waves; multi-sub gated until all nodes fresh with required capabilities. New Agent re-probes v1 after restart or transport error to survive CP rollback; v2 state is only applied when negotiated 2.0. Full rollback requires pre-upgrade restore for schema and controlled drain of v2 WAL before old CP; no old CP receives v2 fields. Complete mixed-version matrix is in `04-protocol-and-transport-final-contract.md` §5.

**Tests:** `PROTO-T03`, `PROTO-T09` (old CP/new Agent, new CP/old Agent, new/new, rollback, strict decoders, single-use enrollment).

---

## NEW-03 (HIGH) — Bot token activation/deactivation state model

**Original defect:** token served in `pending_activation` before activation; `disabled` state referenced in docs but absent from DDL; deactivate did not trigger drain; rollback/candidate statuses ambiguous.

**Resolution (normative in `06-bot-api-and-token-lifecycle-final-contract.md` §1–§2 and `05-database-and-migration-final-contract.md` §2):**

- `bot_token_versions.status` includes `activating` and `bot_activation_state.status` includes `disabled` in both SQLite/PostgreSQL corrected DDL. `validated_pending_activation` is never served; only explicit activation moves the candidate to `activating`.
- Exact token lifecycle statuses and activation states; token visibility matrix:
  - `pending_activation`: no token served; Bot idle/unconfigured; after validation success with no active/desired.
  - `activating`: token served only for desired candidate with status `activating`; `drain_required=true` while bot's last reported loaded version differs; Bot drains and exits code 75 for controlled systemd restart; new process loads desired and reports healthy; worker marks active.
  - `active`: token served for active version; `drain_required=false` when last report matches active.
  - `rolling_back`: token served for restore target; drain/restart; success → active; failure → `failed` with no token.
  - `failed`: no token served; `drain_required=true` if bot reported loaded token; operator retries activation (candidate stays `validated_pending_activation` for timeout/unhealthy) or uploads new token; permanent failure marks token `failed`.
  - `disabled`: no token served; deactivation sets desired/active null, previous from old active (or existing previous), `drain_required=true` if bot reported loaded token; Bot drains in-flight up to 10s, stops polling, reports `idle`; version statuses preserved (`active`→`previous_valid`, old previous→`superseded` if needed; at most one previous_valid).
  - `idle`: installed/no valid active token; no token served; Bot idle.
- Deactivate/revoke/rollback failure/recovery exact; controlled restart exit code 75 with `Restart=on-failure`; SIGTERM graceful drain; unvalidated/failed/revoked token never served or usable.
- Health/doctor/runtime-config share exact enums (`disabled` included).

**Tests:** `OPS-T01`, `OPS-T04`, `OPS-T08`.

---

## NEW-04 (HIGH) — Complete admin/customer detail API DTOs

**Original defect:** endpoints returned shorthand (“OrderView/detail+payments/settlement/fulfillment summary”, “CustomerView+user/subscriptions summary”, “subscription detail/usage”) and open `object` types/filters.

**Resolution (normative in `06-bot-api-and-token-lifecycle-final-contract.md` §3):**

- Complete field-by-field DTOs defined for `CustomerDetailView`, `AdminCustomerDetailView`, `AdminCustomerSummary`, `AdminOrderDetailView`, `OrderSettlementView`, `OrderFulfillmentView`, `AdminSubscriptionDetailView`, `AdminSubscriptionSummary`, `UserSummary`, `AccessProfileSummary`, `CredentialSummary`, `OnlineSummary`, `ReservationSummary`, plus existing view DTOs finalized with typed fields.
- Pagination contract: request `cursor` opaque base64url ≤256 chars and `limit` 1..100 default 20; response `Page<T> {items:[T], next_cursor:string|null}`; exact sort orders.
- Filter enums exact for order/customer/subscription lists; invalid filter → 422 `validation_failed`.
- Authorization/ownership/tenant scoping, error envelope `Problem`, status mapping and sensitive-field exclusion list (no token, card, ciphertext, encrypted secrets, token hashes, passwords, file bytes) specified.
- Open objects removed: `product_snapshot: ProductSnapshot`; `settings: ProductSettings` (closed `{}` in v1); `SensitiveOperationView.parameters` discriminated union per action; `CommerceSettings` typed; no shorthand remains.

**Tests:** `API-T02`, `API-T04`, `API-T05`.

---

## NEW-05 (MEDIUM) — Offline state 4 MiB cap and WAL 16 MiB cap

**Original defect:** authd offline ledger hard-capped at 4 MiB; v2 adds auth-id keys/50k identities; WAL 16 MiB not revisited for v1+v2 arrays.

**Resolution (normative in `04-protocol-and-transport-final-contract.md` §3):**

- Offline ledger v2 sharded: manifest + 32 shards (`sha256(auth_id)[0] mod 32`), per-shard ≤2 MiB, total ≤64 MiB; max 50,000 identities with offline state, 50,000 reservations, 50,000 overruns+conflicts, 250,000 local_max keys; per-field bounds; atomic per-shard temp+fsync+rename; manifest SHA-256; corruption/over-limit fails closed (`offline_state_corrupt`/`offline_state_limit`) with explicit CP report/gap, no silent drop or partial write; memory bounded to shard size.
- WAL split: legacy `wal.json` v1 ≤16 MiB retained; new `wal-v2.json` ≤32 MiB, max 100,000 pending v2 events, max 10,000 gaps, max 100,000 recent_acked; total ≤48 MiB; event ≤4 KiB; upload batch max 64 events/256 KiB with route-specific `/agent/v1/usage` body cap 512 KiB; backpressure explicit (`wal_backpressure`), never drops unacked events; corruption fails closed `wal_corrupt`; streaming bounded decode.
- Migration/upload ordering/hash/cursor semantics from Phase 0.5 doc 02 §6.1/§6.2 retained; v1 pending first, v2 separate, no mixed batches.

**Tests:** `PROTO-T04`, `PROTO-T10`, `PROTO-T11`.

---

## NEW-06 (HIGH) — Unresolved questions/tentative language

**Original defect:** normative Phase 0.5 sections contained questions/tentative text (MIG-04, FIN-03, OPS-01/02/03, RET-01, product capacity, refund status).

**Resolution:** Every identified item is replaced with a definitive normative rule:

| Original location | Definitive Phase 0.7 rule |
|---|---|
| Phase 0.5 doc 01 §5 hard delete conflict/questions | Exact 404/409/blocking-reason matrix, idempotency, transaction in `05-database-and-migration-final-contract.md` §4 |
| Phase 0.5 doc 01 quota clone conflict | `origin_key` + deterministic dual-quota preservation in `05` §1/§3 (`NEW-01`) |
| Phase 0.5 doc 03 line 66 withdrawal version | Add `reseller_withdrawals.version`; resource_version/version precondition in `05` §2 and `06` §5 (`FIN-03`/`API-03`) |
| Phase 0.5 doc 03 refund subscription status | Full refund sets subscription `status='revoked'` (row/history preserved), outbox `subscription_disable`+`authd_sync`+`agent_kick`, no hard delete |
| Phase 0.5 doc 03 product capacity | Capacity checked at order creation and rechecked under product row lock at payment approval before any ledger/reward; exhausted → payment rejected 409 `product_capacity_exhausted`, order `failed`, no settlement/reward; external funds handled only via existing overpayment/external-refund/manual review, never auto-credited |
| Phase 0.5 doc 05 token validation failure | Exact 422/200 statuses, ciphertext zeroing for failed/revoked, retry only pending_validation in `06` §1 (`OPS-02`) |
| Phase 0.5 doc 05 activation rollback questions | Exact state/deadline/candidate status rules in `06` §1.3 (`OPS-01`) |
| Phase 0.5 doc 05 panel-only/helper tmpfiles | Exact PanelOnly component set and fixed helper `tmpfiles.create` op in `07` §2 (`OPS-03`) |
| Phase 0.5 doc 06 unresolved `token_consumed_at` retention wording | Retained as security audit timestamp; token hash/encrypted secrets cleared at terminal; no periodic deletion (`13-retention-policy-correction.md`) |
| Phase 0.5 doc 06 seven-day retention/scrub/post-restore purge | Entire policy withdrawn; no automatic deletion or invented period; `OD-14` owner decision (`13`) |

**Verification:** `09-cross-document-consistency-review.md` records the scan and confirms no unresolved normative tentative language in Phase 0.7 documents; historical Phase 0.3/0.5 text is marked withdrawn/superseded where conflicting.

**Tests:** `TEST-T01` (documentation/contract lint in addition to functional tests) and functional tests for each replaced rule.

---

## NEW-07 (MEDIUM) — systemd unit section placement

**Original defect:** `StartLimitIntervalSec=300`/`StartLimitBurst=5` placed under `[Service]`.

**Resolution (normative in `07-installer-and-operations-final-contract.md` §1):**

- Corrected `h2mp-bot.service` places `StartLimitIntervalSec=300` and `StartLimitBurst=5` in `[Unit]`; exact `[Unit]`/`[Service]`/`[Install]` contents specified with dependencies/ordering, `Restart=on-failure`, `RestartSec=3s`, exit code 75 controlled restart, SIGTERM drain, `TimeoutStartSec=20s`, `TimeoutStopSec=20s`, `KillMode=mixed`, hardening and `ReadWritePaths=/var/lib/h2mp-bot`.
- Unit validator must parse INI sections and reject StartLimit directives outside `[Unit]`, unknown/unsafe directives, wrong users/paths, and must verify same hardening checks as existing units. Tests after authorization use `systemd-analyze verify`, reboot, crash-loop and stop/drain scenarios.

**Tests:** `OPS-T02`, `OPS-T07`.

---

## NEW-08 (MEDIUM) — Remote authd-state transport

**Original defect:** remote `GET /agent/v1/authd/state` response capped at `agentproto.MaxBodyBytes=64 KiB`; v2 state is up to 64 MiB; exact per-route changes/timeouts missing.

**Resolution (normative in `04-protocol-and-transport-final-contract.md` §2):**

- Legacy v1 path `/agent/v1/authd/state` (correcting the doc typo `/agent/v1/authd-state`) remains 64 KiB response cap and v1 schema.
- V2 transport (only after v2 negotiation) uses the same path with header `X-H2MP-Protocol-Version: 2.0` returning `AuthdStateV2Manifest` ≤256 KiB, then `GET /agent/v1/authd/state/instances/{instance_id}/batches/{index}` for each signed snapshot batch ≤2 MiB signed JSON (route response cap 4 MiB). Manifest binds revision/tenant/instance/version/batch count/sizes/SHA-256; Agent verifies manifest hash, each signature and metadata, applies all-or-nothing under cache lock; revision change mid-fetch → 409 `revision_changed`, restart from manifest max 3 times; any failure keeps prior cache and retries with backoff.
- Auth: mTLS Agent identity + server ownership check per instance; request body none; no-store; no compression; max 128 instances, 1..32 batches, sequential fetch, per-request 10s manifest / 15s batch, overall 120s; exact limits/constants in `agentproto`, `agentremote/gateway.go`, `agent/remote_client.go`, `agent/authd_sync.go`, `server/authd_internal.go`; local authd control limits/timeouts as in `PROTO-01`.
- DoS/memory bounded: manifest cap, per-batch cap, total state cap 64 MiB, no unbounded body reads, route-specific limits only; old deployments unaffected.

**Tests:** `PROTO-T01`, `PROTO-T07`, `PROTO-T08`.

---

## Final new-finding status

| ID | Severity | Final status |
|---|---|---|
| NEW-01 | HIGH | **RESOLVED** (design) |
| NEW-02 | HIGH | **RESOLVED** (design) |
| NEW-03 | HIGH | **RESOLVED** (design) |
| NEW-04 | HIGH | **RESOLVED** (design) |
| NEW-05 | MEDIUM | **RESOLVED** (design) |
| NEW-06 | HIGH | **RESOLVED** (design) |
| NEW-07 | MEDIUM | **RESOLVED** (design) |
| NEW-08 | MEDIUM | **RESOLVED** (design) |

Runtime/implementation verification: **NOT VERIFIED**.
