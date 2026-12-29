# 04 — Internal Bot API and Security Boundary Review

**Area status: `NOT READY`**

## 1. Verified existing Unix-socket/peer-credential implementation

| Source | Verified behavior | Classification |
|---|---|---|
| `implementation/internal/server/authd_internal.go:49-128,152-182` | Authd internal server uses an absolute Unix socket path, mode restricted to `0600`/`0660`, allowed UID and optional GID, peer credential function, HTTP server over Unix listener, stale socket liveness check, same-inode cleanup. | Verified existing capability/pattern |
| `implementation/internal/server/authd_internal.go:192-268` | Every request checks peer UID/GID before dispatch, rejects non-POST/content-type, bounds body to 256 KiB, uses `agentproto.DecodeStrict` (strict JSON), returns safe JSON errors; routes are fixed `/internal/authd/v1/decision|audit|reconcile`. | Verified existing capability/pattern |
| `implementation/internal/server/authd_internal.go:113-119,138-170` | HTTP server sets header/read/write/idle timeouts; stale socket cleanup checks symlink/socket type/liveness. | Verified existing capability/pattern |
| `implementation/internal/server/peercred_linux.go:12-35` | Linux `SO_PEERCRED` returns UID/GID; non-Linux implementations are build-tagged stubs (`peercred_other.go`), so peer credential enforcement is Linux-specific. | Verified limitation |
| `implementation/internal/agentgw/server.go:26-31,90-197` | Local Agent uses Unix socket, mode `0600`/`0660`, allowed UID/GID, `PrepareSocket`, `Runtime` style liveness cleanup; HTTP server timeouts set (`ReadHeaderTimeout=5s`, `ReadTimeout=15s`, `WriteTimeout=30s`, `IdleTimeout=60s`). | Verified existing capability |
| `implementation/internal/agentgw/handler.go:132-171` | Peer check before route handling; body limit `agentproto.MaxBodyBytes = 64 KiB`; strict decode; replay detection via request hash/id. | Verified existing capability |
| `implementation/internal/app/rbac.go:282-369,373-435` | Existing public API auth via opaque session or hashed scoped Bearer API key; RBAC checks reload current permissions/deny-by-default. | Verified existing capability |
| `implementation/internal/api/handler.go:687-710,383-407` | Public API session/API-key auth, CSRF/Origin for session mutations, idempotency middleware gated by route flags; no bot socket exists. | Verified limitation |

**Verified existing capability:** H2MP has reusable building blocks for secure local Unix sockets (dedicated path, peer credentials, strict JSON, bounded bodies, fixed routes, socket cleanup).  
**Verified limitation:** There is no existing bot socket, bot API handler, bot service user/unit, or generic internal operation framework. The proposed bot boundary is entirely **Proposed design**.

## 2. Review of proposed bot integration contract

### 2.1 What the Phase 0.1 design specifies well
- Dedicated Unix socket `/run/h2mp-bot/control.sock`, directory `0750 h2mp:h2mp-bot`, socket `0660 h2mp:h2mp-bot`; dedicated `h2mp-bot` user/group; peer credential authentication; no public port.
- Bot has no DB/Core/Helper/Authd socket access; narrow operation allowlist; server-side Telegram admin verification against `telegram_admins`; strict JSON/bounded bodies; idempotency keys; audit/redaction requirements.
- Owner decisions incorporated: equal initial admin permissions, no granular roles v1; explicit second confirmation for refunds/representative withdrawals; receipt private admin group; token/admin-list management via H2MP web panel.

### 2.2 Blocking gaps — contract not complete for two independent services

1. **No complete per-operation request/response schema.**
   - `docs/soosisvpn/04-internal-api-contract.md` gives tables with conceptual field lists, but not full exact JSON schemas for every operation: field names/types/required/optional/nullability/max lengths/nesting/enums/version fields/response envelope/HTTP status codes. Two independent teams could still invent incompatible payloads during coding.
   - Need machine-readable or exact JSON schema/contract tests for every operation, including DTOs for products/orders/payments/receipts/wallet ledger/reseller/withdrawals/support/notifications/settings/confirmations/overpayment cases.
   - Missing explicit `GET`/list filter/sort/cursor contracts beyond vague `cursor/limit`; missing version/precondition semantics for every versioned resource; missing bulk/partial failure semantics.

2. **Protocol versioning and capability handshake are underspecified.**
   - `/internal/bot/v1` path is proposed, but no exact `health`/capability response schema/version negotiation, minimum bot protocol, schema version/compatibility behavior, unsupported-operation error, or graceful degradation when H2MP/bot versions differ.
   - Need exact compatibility contract and startup/retry behavior for version mismatch.

3. **Timeouts, cancellation, body limits, concurrency limits are incomplete.**
   - Existing internal sockets have concrete timeouts/body limits (`authd_internal.go:113-119,207-210`; `agentgw/server.go:176-185`), but bot contract does not specify per-operation maximum body sizes, server read/write/idle/header timeouts, client deadline/retry/cancellation semantics, max concurrent requests, backpressure, or behavior on client disconnect after commit.
   - Need exact resource bounds per operation and idempotency behavior under timeout/disconnect/cancel.

4. **Idempotency contract is not fully specified for mutations.**
   - Phase 0.1 requires idempotency keys and durable unique constraints, but does not specify canonical request hash rules (JSON key order/null omission/version fields), replay retention, response replay vs current-state response for each operation, conflict semantics on same key/different payload, scope (per tenant/customer/admin/operation/resource), concurrent pending-key wait behavior, or what happens after 24h/restore.
   - Existing middleware (`api/idempotency.go:124-232`) provides a pattern (bounded wait 2s, pending row, completed response) but routes with `CacheResponse:false` bypass it; commerce needs a separately defined durable contract.

5. **Error contract incomplete.**
   - `docs/04` lists example codes (`insufficient_funds`, `order_already_settled`, `confirmation_required`, `overpayment_review_required`), but there is no complete closed error-code/status/retryability/field-error mapping, no exact mapping to existing `domain.ProblemCode`/`api/problem.go`, no rule for safe error details, no audit correlation behavior for errors, no idempotency-conflict response contract.
   - Need exhaustive closed code table + tests.

6. **Second-confirmation mechanism lacks exact lifecycle/security specification.**
   - Owner decision requires explicit second confirmation for refunds and representative withdrawals. `docs/02` proposes `admin_confirmation_challenges` and `docs/04` proposes `POST /admins/confirmations` plus `confirmation_id` on finalization.
   - Missing exact:
     - challenge identity/token format (opaque random server secret vs ID; storage only hash?);
     - expiration duration/TTL, cleanup/retention, invalidation rules;
     - canonical binding to admin Telegram ID, action, resource type/ID, resource version/state, action parameters/request hash, confirmation scope/number of uses;
     - atomic one-time consume SQL/transaction semantics (conditional update/serializable semantics, unique constraint, concurrent attempts), and behavior if resource changed after issuance (version mismatch);
     - unauthorized/wrong-admin/wrong-payload/expired/replayed challenge errors and audit events;
     - bot UX two-step flow (what first call returns, what second call sends) and whether confirmation can be reused across similar operations (must not);
     - interaction with idempotent retry (retry of already-consumed confirmation vs already-finalized action).
   - Need exact table/constraints/endpoints/state machine/tests.

7. **Telegram admin authorization trust boundary is unresolved security risk.**
   - Peer credentials authenticate the bot **process**, not the human Telegram user. The bot asserts `telegram_id`/`admin_telegram_id`; H2MP checks that asserted ID against `telegram_admins`. A compromised bot process can therefore assert any known enabled admin Telegram ID and invoke admin APIs, limited only by API allowlist/rate limits/second confirmations (but it could also issue/consume confirmation if acting as bot).
   - This is partially documented as residual risk in `docs/06`, but is not fully bounded. Need explicit accepted-risk decision or stronger control (e.g. additional out-of-band/web-panel confirmation for highest-risk operations, restricted admin operations, bot attestation/key separation, monitoring/anomaly controls). Owner decisions say server-side authorization mandatory; technical design must state whether process compromise risk is accepted and what compensating controls/evidence apply. At minimum, document this as non-blocking security risk requiring owner/security acceptance; some sensitive operations (beta token/admin list management in web panel) may be excluded from bot.
   - Client-side checks are correctly rejected as sufficient.

8. **Runtime directory/service integration details missing.**
   - Socket path ownership relies on installer-managed tmpfiles/helper mechanism; existing installer/service/helper allowlists do not include `/etc/tmpfiles.d/h2mp-bot.conf`, `h2mp-bot` user/unit, or server write access to `/run/h2mp-bot`. Phase 0.1 docs mention direction but no exact helper installer changes, ownership/mode/reboot behavior, and failure tests.
   - Need exact integration design/test (see `05-installer-and-operations-review.md`).

9. **Audit actor/type mapping is unspecified.**
   - Existing `audit_events.actor_type` CHECK allows only `admin|api_key|agent|system|cli|public_subscription` (`0001_identity_audit.sql:173`). Bot internal API acting for customer/admin needs exact actor_type/actor_id mapping and metadata schema for audited operations; current docs suggest service identity + Telegram ID metadata but do not define exact allowed actor_type (no schema migration/decision made).
   - Need exact mapping and tests for audit queries/retention/chain verification.

10. **Request replay protection for sensitive operations.**
   - Beyond idempotency, admin confirmations/financial operations need explicit replay/tamper protection: request hash binding, nonce/confirmation token, one-time consumption, timestamp/TTL, audit; current contract does not fully specify HTTP timestamp/request-replay protections on the bot socket (existing Agent protocol has replay records; bot API design only mentions idempotency). Need exact design (peer socket + idempotency + confirmation challenge may suffice, but must be explicit).

## 3. Proposed corrections / minimum contract additions

- Add exact JSON Schema/contract definitions for every operation (or normative field tables with types/required/bounds/enums/errors/status codes) and contract tests shared by bot/H2MP.
- Add explicit protocol version/capabilities handshake and compatibility matrix; exact timeouts/limits/cancellation/retry/backpressure.
- Define canonical idempotency fingerprint/replay/conflict/pending-wait rules and retention; map every mutation to exact durable business key.
- Define exhaustive closed error code/status/retryability table.
- Define complete second-confirmation challenge schema/endpoints/TTL/binding/atomic-consume/concurrency/replay/audit flows and tests.
- Define audit actor_type/actor_id/metadata mapping compatible with existing audit schema/checks.
- Document/decide residual bot-process trust risk and compensating controls; add rate limits/anomaly tests.
- Add exact Unix socket lifecycle/runtime-dir/tmpfiles/helper/unit/doctor implementation spec and tests.

## 4. Conclusion

**Area status: `NOT READY`.** Existing socket/peer-credential primitives are solid and reusable, but the bot API contract, second-confirmation lifecycle, protocol/timeout/idempotency/error specifications, audit mapping, and integration details are not yet precise enough for independent implementation. The bot-process trust residual risk needs explicit treatment.
