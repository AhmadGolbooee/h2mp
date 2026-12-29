# 01 — Resolution of the 15 Partially Resolved Findings

**Status of all items in this document: RESOLVED at design level.** No implementation, test or runtime verification is claimed. Where a Phase 0.5/0.6 contract was ambiguous or based on the withdrawn seven-day retention policy, Phase 0.7 defines the definitive replacement contract and marks the old text superseded.

Each entry gives: Phase 0.6 gap, definitive Phase 0.7 resolution, affected normative documents, and required acceptance tests.

---

## 1. MIG-04 — Hard subscription deletion state/error contract

**Gap:** Phase 0.5 doc 01 §5 contained unresolved questions for conflict conditions, idempotency and audit result.

**Resolution (normative in `05-database-and-migration-final-contract.md` §4):**

- Endpoint `POST /api/v1/subscriptions/{id}/delete`, admin session/API key with RBAC `subscription:delete`, step-up for session, CSRF/Origin, request `{reason: string 1..200, confirm: "DELETE <subscription-id>", idempotency_key: string 1..200}` (also `Idempotency-Key` header; body key must match if both), optional `If-Match: <subscription.version>`.
- Response 200 exact:
  `{"deleted":true,"subscription_id":uuid,"user_id":uuid,"auth_id":uuid,"version":int,"business_event_id":uuid,"effect_ids":[uuid],"audit_id":uuid}`.
- Closed conflict matrix:
  - 404 `subscription_not_found` for unknown/wrong-tenant/already-deleted without completed idempotency record.
  - 409 `version_conflict` when `If-Match` differs from locked `subscriptions.version`.
  - 409 `subscription_delete_conflict` with `blocking_reason` in `order_fulfillment_active | refund_active | sensitive_operation_pending` when: any `order_fulfillments` with `h2mp_subscription_id = :id` has status in `effect_pending|retrying|failed_retryable|dead_letter|manual_review`; or any `refunds` for an order targeting the subscription has status `requested|approved`; or any `sensitive_operation_requests` with resource `subscription`/`order` for this subscription is `pending_confirmation|challenge_issued`. Statuses `enforced|compensated|cancelled` do not block. Subscription statuses `active|expired|quota_exceeded|revoked` are all deletable when the matrix is clear.
  - Gift-exhaustion internal deletion uses the same transaction and matrix. If a blocker exists it does not delete; it records `gift_delete_deferred` and the reconciliation job retries after blocker resolution. No override bypasses financial blockers.
  - 400 validation/confirm mismatch; 401/403 auth/permission/step-up.
- Idempotency: `commerce_idempotency` route scope `subscriptions.delete`, actor from principal, canonical request hash includes reason/confirm/version. Same key + same hash returns stored 200 response; same key + different hash returns 409 `idempotency_conflict`; no automatic expiry/deletion of idempotency rows until an approved retention policy exists (`OD-14`). Direct retry without idempotency after success returns 404.
- Transaction/audit/outbox exact order and FK handling are in `05-database-and-migration-final-contract.md` §4. Audit `subscription.deleted` metadata excludes secrets/card/token; outbox rows created in the same DB transaction; external effects are asynchronous.

**Tests:** `MIG-T04`, `API-T04`, `FIN-T07` (concurrency, injected DB failure, blockers, idempotency replay, SQLite/PG).

---

## 2. MIG-08 — Complete user-ID/single-active implementation inventory

**Gap:** Phase 0.5 did not enumerate all secondary user-centric paths (alerts, monitoring, analytics, domain status, UI, tests).

**Resolution:** Complete inventory in `03-user-subscription-identity-audit.md`. It lists every identity-bearing path (quota/accounting, buckets, online, connection limits, reservations, kick/revoke, snapshots/credential lookup, Agent state/sync, Core integration, cache keys/invalidation, subscription lifecycle, notifications/dedupe, API authorization/DTOs, UI/monitoring/alerts/analytics/tests) with identity scope, required change and mapped test IDs. No implementation may treat user ID as the identity key where subscription scope is required; legacy user identity remains only for users without active subscription/legacy credentials.

**Tests:** `ID-T01`–`ID-T08` in `08-acceptance-test-matrix.md`.

---

## 3. PROTO-01 — Snapshot and state transport limits exact implementation contract

**Gap:** Phase 0.5 doc 02 §3 set 64 MiB state but did not give exact route/constant/timeout changes; actual remote authd-state cap was 64 KiB and local `MaxStateBytes` was bounded by `MaxControlBodyBytes=8 MiB`.

**Resolution:** `04-protocol-and-transport-final-contract.md` §2–§3 defines:

- Per signed snapshot batch JSON ≤ 2 MiB (`authd.MaxSnapshotBytes=2,097,152`); 1..32 batches/instance; total logical state JSON ≤ 64 MiB; ≤ 50,000 identities; ≤ 32 quotas/identity; ≤ 2 credentials/identity; 128 instances max.
- Local authd control: `authd.MaxControlBodyBytes = 64 MiB`; `authd.Config.MaxStateBytes` default/max 64 MiB; validate `64 KiB <= MaxStateBytes <= MaxControlBodyBytes`; authd control server `ReadTimeout=60s`, `WriteTimeout=60s`, `ReadHeaderTimeout=3s`, `MaxHeaderBytes=16 KiB`; coordinator push timeout 60s.
- Remote v1 `/agent/v1/authd/state` remains ≤ 64 KiB. Remote v2 uses manifest endpoint (≤ 256 KiB) and per-instance batch endpoint (≤ 2 MiB signed batch JSON; route response cap 4 MiB); exact constants in `agentproto` (`MaxAuthdStateManifestBytes=262144`, `MaxAuthdStateBatchBytes=4194304`), applied only to v2 routes; existing `MaxBodyBytes=65536` unchanged for other routes.
- Agent sync overall timeout 120s, per manifest request 10s, per batch request 15s; batches are fetched sequentially per instance within the overall 120s budget; total wall-clock is bounded; no partial apply.
- CP/Agent local/remote validation and error codes exact (`snapshot_too_large`, `authd_state_manifest_invalid`, `authd_state_batch_invalid`, `protocol_incompatible`); tests `PROTO-T01`, `PROTO-T07`.

**Tests:** `PROTO-T01`, `PROTO-T07`, `PROTO-T08`.

---

## 4. PROTO-05 — Protocol version negotiation bootstrap

**Gap:** new Agent sending v2 fields to old CP fails strict decode; v1 to new CP negotiates 1.0; no bootstrap.

**Resolution:** `04-protocol-and-transport-final-contract.md` §1 defines a v1-safe HTTP-header negotiation:

- All Agent→CP requests start with the exact legacy v1 JSON body (no new fields).
- New Agent includes request header `X-H2MP-Protocol-Versions: 1.0,2.0`; old CP ignores unknown header.
- New CP includes response header `X-H2MP-Supported-Protocol-Versions: 1.0,2.0` on enroll/heartbeat responses; old Agent ignores unknown response headers. New CP selects v2 only after a request carrying `X-H2MP-Protocol-Version: 2.0` (or v2 opt-in) from an Agent that has observed support; response body stays legacy-compatible for the bootstrap exchange (`protocol_version` field remains a known string; v2 body fields are never sent by old Agent and never required to be parsed by old CP).
- `EnrollRequest`/`HeartbeatRequest` v2 fields are accepted only when the HTTP header selects v2 and the body `protocol_version` matches `"2.0"`; mismatch → 400/426 closed code. Old CP strict JSON decode remains valid for all v1 traffic.
- Unsupported version: new CP returns 426 `protocol_version_unsupported` for an explicitly requested unsupported version; old CP returns its existing 400; new Agent with `min_protocol=2.0` fails closed and keeps v1 state if CP does not advertise 2.0. Negotiation is per connection session and re-probed after Agent restart or CP unreachable/error to survive CP downgrade.
- Upgrade order: CP/schema/feature flag first, then Agent/authd waves; v2 state/usage only after selected 2.0 and capability gating. Rollback: pre-upgrade restore required for schema; Agents fall back to v1 only after pending v2 WAL drained or controlled reset; no old CP ever receives v2 body fields.
- Mixed-version matrix and exact headers/tests are in `04-protocol-and-transport-final-contract.md` §1 and §5.

**Tests:** `PROTO-T03`, `PROTO-T09`.

---

## 5. PROTO-06 — WAL/offline accounting limits and migration

**Gap:** offline ledger v2 adds auth_id keys up to 50k identities, but persisted offline state had hard 4 MiB cap; WAL 16 MiB not revisited.

**Resolution:** `04-protocol-and-transport-final-contract.md` §3 and `02-new-findings-remediation.md` `NEW-05` define:

- Offline ledger v2: manifest `offline-accounting.v2.json` + 32 deterministic shards keyed by `sha256(auth_id)[0] mod 32`; per shard max 2 MiB, total max 64 MiB; max 50,000 identities with offline state; max 50,000 reservations; max 50,000 overruns+conflicts; max 250,000 local_max keys; per record/field bounds; atomic temp+fsync+rename per shard, manifest checksum; corrupt/over-cap fails closed with `offline_state_corrupt`/`offline_state_limit`, never drops entries; CP report/gap `offline_state_overflow`.
- WAL: legacy `wal.json` v1 remains ≤ 16 MiB; new `wal-v2.json` ≤ 32 MiB, max 100,000 pending v2 events, max 10,000 gaps, max 100,000 recent acked IDs; total ≤ 48 MiB; per event ≤ 4 KiB; max upload batch 64 events / 256 KiB request body with route-specific `/agent/v1/usage` request cap 512 KiB; backpressure returns explicit `wal_backpressure` gap and stops accepting new observations, never drops unacked data; corruption fails closed `wal_corrupt` and does not upload partial.
- Migration: v1 files loaded/preserved, persisted v2, v1 pending uploaded first, v2 separate; crash/restart idempotent; exact JSON schema and hash from Phase 0.5 doc 02 §6.1/§6.2 retained.
- Memory/transport/DoS: streaming bounded decode, no unbounded maps, shard write only touched shard, cap errors explicit, upload batching bounded.

**Tests:** `PROTO-T04`, `PROTO-T10`, `PROTO-T11`.

---

## 6. FIN-03 — Withdrawal lifecycle resource-version binding

**Gap:** Phase 0.5 doc 03 line 66 left `withdrawal.version` unresolved; DDL lacked version column.

**Resolution:** `05-database-and-migration-final-contract.md` §2 adds `version INTEGER/BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)` to `reseller_withdrawals` in both dialects. `06-bot-api-and-token-lifecycle-final-contract.md` §5 defines:

- Creation at web confirmation: row `status='processing'`, `version=1`, reserve ledger in same tx.
- Decision request (`POST /admins/withdrawals/{id}/decision-request`) requires `expected_version:int >= 1`; server locks withdrawal, requires `status='processing'` and `version=expected_version`; creates `sensitive_operation_requests(action='withdrawal_decision', resource_version=withdrawal.version)` with request hash binding withdrawal ID, decision, amount, card_last4, version.
- Challenge/confirm requires current `withdrawal.status='processing'` AND `withdrawal.version == operation.resource_version`; if changed → 409 `resource_changed`, operation status `cancelled`, result_code `resource_changed`, audit; no ledger effect. Confirm executes one transaction: lock, recheck, insert ledger (`withdrawal_paid` zero marker or `withdrawal_release`), update status/version+1, audit, clear secrets/token hash.
- Duplicate/retry idempotency: same operation/idempotency returns stored result; different decision/version conflicts; bot cannot finalize.
- Direct web endpoint requires a pending `withdrawal_decision` sensitive op and uses the same service; no unconfirmed path.

**Tests:** `FIN-T03`, `API-T01`, `API-T04`.

---

## 7. API-03 — Confirmation binding and sensitive-operation lifecycle

**Gap:** dependent on FIN-03 version ambiguity and withdrawal decision binding.

**Resolution:** Phase 0.7 `06-bot-api-and-token-lifecycle-final-contract.md` §4–§6:

- Sensitive op stores canonical request hash over full request including encrypted card (card never in parameters); resource_type/resource_id/resource_version immutable; all mutating sensitive ops require web/independent challenge+confirm.
- Withdrawal decision has exact version binding above. All other sensitive actions bind exact `resource_version` from DDL (`payments.version`, `refunds.version`, `orders.version`, `products.version`, `settings.version`, `texts.version`, `overpayment_cases.version`, `sensitive_operation_requests.version` as applicable). Resource change between request and confirm → 409 `resource_changed`, op `cancelled`, no domain mutation.
- Challenge token: 32 random bytes base64url returned once to authenticated web session; only HMAC-SHA256 hash stored; TTL 300s (60..900); one-time atomic consume with row lock; wrong admin/step-up/expiry/replay/changed resource denied/audited; terminal clears token hash and `encrypted_secrets`; card re-encrypted into withdrawal AAD at confirm; no card plaintext in parameters/views/audit/logs/backups (except encrypted ciphertext).
- Independent channel option uses same binding/token model; v1 minimum is web panel.

**Tests:** `API-T01`, `API-T04`, `FIN-T03`.

---

## 8. API-04 — Complete API DTO/response contracts

**Gap:** several admin/customer detail responses were shorthand/open objects; filters/cursors incomplete.

**Resolution:** `06-bot-api-and-token-lifecycle-final-contract.md` §3 defines complete DTOs with field names/types/requiredness/nullability/bounds for:

- `GET /customers/{telegram_id}` → `CustomerDetailView` (`customer`, `user|null`, `subscriptions: Page<SubscriptionSummary>`, `wallet|null`, query `subscription_limit`, `subscription_cursor`).
- `GET /admins/orders/{id}` → `AdminOrderDetailView` (`order:OrderView`, `payments:Page<PaymentView>`, `settlement:OrderSettlementView|null`, `fulfillment:OrderFulfillmentView|null`; query `payment_limit`, `payment_cursor`).
- `GET /admins/customers/{id}` → `AdminCustomerDetailView` (`customer`, `user|null`, `subscriptions:Page<SubscriptionSummary>`, `wallet|null`, `subscription_count:int`).
- `GET /admins/subscriptions/{id}` → `AdminSubscriptionDetailView` (`subscription:SubscriptionDetail`, `user:UserSummary`, `access_profile:AccessProfileSummary`, `credential_summary`, `online_summary`, `reservation_summary`).
- `GET /admins/orders`, `/admins/customers`, `/admins/subscriptions`, `/customers/{telegram_id}` list filters/enums/cursors exact; `Page<T>` shape; `Problem` error envelope; 400/401/403/404/409/422/429/500 mapping; authorization/ownership/tenant scope; sensitive-field exclusion list.
- Open objects eliminated: `product_snapshot: ProductSnapshot`; `settings: ProductSettings` closed empty object in v1; `SensitiveOperationView.parameters` closed discriminated union per action; `CommerceSettings` exact typed fields; no arbitrary `object` in response DTOs except explicitly bounded `ProductSnapshot`/typed payloads.

**Tests:** `API-T02`, `API-T04`, `API-T05` shared contract suite.

---

## 9. OPS-01 — Token activation/deactivation and runtime behavior

**Gap:** token served in `pending_activation`; `disabled` missing in DDL; deactivate did not trigger drain; rollback/candidate statuses tentative.

**Resolution:** `06-bot-api-and-token-lifecycle-final-contract.md` §1–§2 and `05-database-and-migration-final-contract.md` §2:

- `bot_token_versions.status` includes `activating` and `bot_activation_state.status` CHECK includes `disabled` in SQLite and PG.
- Exact state enum: `disabled|idle|pending_activation|activating|active|rolling_back|failed`; token status `validated_pending_activation` is never served and only activation request moves candidate to token status `activating`.
- Token visibility: only activation_state `activating` (desired token status `activating`), `active` (active version), `rolling_back` (restore target `previous_valid|active`) may return `bot_token`; `pending_activation`, `idle`, `failed`, `disabled` always return `bot_token:null`; `pending_activation`/validated_pending_activation token is never usable by Bot.
- Exact runtime-config token/drain matrix; deactivate sets `disabled`, clears active/desired, retains previous_valid, `drain_required=true` if bot reported a loaded token; Bot drains in-flight up to 10s, stops polling, reports `idle`; no token served.
- Activation worker transitions, deadlines, success/failure/rollback exact; timeout keeps candidate `validated_pending_activation` retryable unless permanent failure; no ambiguous active; controlled restart exit code 75 and systemd `Restart=on-failure`.
- Deactivate/revoke/rollback failure recovery exact; tests `OPS-T01`, `OPS-T04`.

---

## 10. OPS-02 — Token validation failure/ciphertext/error behavior

**Gap:** unresolved questions for invalid token HTTP status/ciphertext retention/retry.

**Resolution:** `06-bot-api-and-token-lifecycle-final-contract.md` §1:

- `POST /api/v1/system/bot/token`: format invalid → 422 `validation_failed` (no row); Telegram 401/403/invalid → token version status `failed`, failure_code `telegram_unauthorized`, ciphertext zeroed to zero-length BLOB/BYTEA, fingerprint retained, response 422 `validation_failed` with safe code; network/timeout/429/5xx → status `pending_validation`, ciphertext retained encrypted, failure_code `telegram_unavailable|telegram_rate_limited`, response 200 with status view; retryable via `POST /token/{version}/validate`.
- Retry validate: allowed only `pending_validation`; requires idempotency key; already validated returns current status 200; `failed|revoked|superseded` → 409 `conflict`; success → `validated_pending_activation`; audit fingerprint/version only.
- No plaintext token ever in logs/argv/config/env/state/audit/responses except runtime-config peer-auth and write-only provisioning request body; `getMe` redaction exact from Phase 0.5 doc 05 §1.2 retained.
- Revoke clears ciphertext to zero-length, status `revoked` terminal; failed/revoked never served.

**Tests:** `OPS-T01`, `OPS-T05`.

---

## 11. OPS-03 — Exact installer/helper/tmpfiles/panel-only integration

**Gap:** helper tmpfiles command tentative; panel-only bot component optional question; actual installer/helper lists fixed.

**Resolution:** `07-installer-and-operations-final-contract.md` §2:

- `PanelOnly` hosts use standalone bundle with `h2mp-server`, `h2mp-helper`, `h2mp-authd` (local authd), and `h2mp-bot` installed by default unless `--skip-bot`; agent/hysteria/core units/binaries omitted. `ChannelAgent` never includes bot/helper/server. `standalone` includes all. Exact required binary/unit lists and helper fixed allowlists specified.
- Helper protocol adds fixed op `tmpfiles.create` with exact executable `/usr/bin/systemd-tmpfiles`, exact args `--create /etc/tmpfiles.d/h2mp-bot.conf`, no arbitrary path/args; installer invokes via privileged helper; server never calls helper for tmpfiles; if command fails, bot stage fails with `bot_tmpfiles_failed` while H2MP core remains successful; tmpfiles file remains installed for reboot; server startup verifies dir ownership/mode.
- Exact dirs/modes/users/socket flags/bot config/unit hardening/restore/uninstall behavior; no unresolved alternatives.

**Tests:** `OPS-T02`, `OPS-T06`.

---

## 12. OPS-06 — systemd unit directives and service isolation

**Gap:** `StartLimitIntervalSec/Burst` under `[Service]`; unit validation section placement unspecified.

**Resolution:** `07-installer-and-operations-final-contract.md` §1 gives corrected `h2mp-bot.service`: `StartLimitIntervalSec=300`, `StartLimitBurst=5` in `[Unit]`; exact `[Unit]`/`[Service]`/`[Install]` directives, dependencies (`After/Wants network-online, h2mp-server, systemd-tmpfiles-setup`), no hard `Requires` server, `Restart=on-failure`, `RestartSec=3s`, `TimeoutStartSec=20s`, `TimeoutStopSec=20s`, `KillMode=mixed`, exit code 75 controlled restart, SIGTERM drain/shutdown, hardening/read-write paths, no access to other sockets. Unit validation must parse section placement and reject `StartLimit*` outside `[Unit]`; tests with `systemd-analyze verify` only after authorization.

**Tests:** `OPS-T02`, `OPS-T07`.

---

## 13. OPS-09 — Health/doctor state enums and schemas

**Gap:** `disabled` mismatch; doctor/health contract incomplete.

**Resolution:** `06-bot-api-and-token-lifecycle-final-contract.md` §1.4 and `07-installer-and-operations-final-contract.md` §4 define exact:

- `GET /api/v1/system/bot` response with `installed`, `component_state` (`installed|not_installed|degraded|failed`), `activation_state` (7-value enum incl `disabled`), `desired_token_version?`, `active_token_version?`, `previous_token_version?`, `tokens[]`, `health{bot_service_active?,socket_ok?,last_report_at?,last_error_code?,outbox_backlog}`.
- `runtime-config` activation state/token/drain fields exact; `runtime/report` states `healthy|draining|idle|unhealthy`.
- Doctor/health JSON exact fields and derived schema version from `store.SchemaVersion`; core health independent of bot; `bot_state` uses same 7-value enum; token statuses exact; no secrets.

**Tests:** `OPS-T01`, `OPS-T02`, `OPS-T08`.

---

## 14. TEST-01 — Acceptance-test coverage

**Gap:** Phase 0.5 matrix missed tests for new findings.

**Resolution:** `08-acceptance-test-matrix.md` adds deterministic tests for all new findings and updated contracts: `MIG-T04/T08/T09/T10`, `PROTO-T01/T03/T04/T07/T09/T10/T11`, `ID-T01..08`, `FIN-T03/T07`, `API-T01/T02/T04/T05`, `OPS-T01..08`, `RET-CORR-T01..T04`. Every test has ID, requirement/finding refs, preconditions, procedure, expected result, failure conditions, layers, SQLite/PG applicability and concurrency/recovery coverage. All rows remain **Specified / Not implemented / Not tested / Not runtime verified**.

**Tests:** matrix itself; coverage check in `11-finding-traceability-matrix.md`.

---

## 15. TEST-04 — Security/ops/retention integration tests

**Gap:** missing tests for new security/ops/compatibility issues and retention correction.

**Resolution:** `08-acceptance-test-matrix.md` includes cross-UID peercred, systemd unit validation, installer failure/rollback, remote state limit/DoS, offline state/WAL overflow/corruption, activation token visibility/deactivation drain, card/secret canary scans, backup full-restore (no scrub), and retention-correction tests proving no automatic deletion occurs absent owner approval. All are specifications only.

**Tests:** `OPS-T01`–`OPS-T08`, `PROTO-T07`–`T11`, `RET-CORR-T01`–`T04`.
