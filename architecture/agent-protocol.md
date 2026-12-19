# Phase 3 — Server Agent Protocol

- Applies to every server node, in both modes. In Mode A the same protocol runs over a **Unix domain socket** with `SO_PEERCRED` identity; in Mode B it runs over **outbound mTLS HTTPS** to the Control Plane.
- Baseline transport: **HTTPS long-poll (JSON) for commands/results + separate heartbeat and usage upload calls**. No inbound listener on the node. This is a design specification, not an implemented protocol.
- The Agent never accepts arbitrary commands, paths, URLs, shell strings or scripts from the Control Plane. Operation `type` values and parameter schemas are a compiled/allowlisted enum in the Agent. Unknown types are rejected.

## 1. Transport evaluation

| Option | NAT/firewall friendliness | Reconnect/offline behavior | Latency for commands | Operational complexity | Security surface | Verdict |
|---|---|---|---|---|---|---|
| **A. Outbound HTTPS short polling** (Agent calls `GET /assignments` every N seconds) | Excellent: one outbound 443/tcp; works through HTTP proxies and strict egress firewalls | Simple: stateless retries, backoff/jitter; no session state; trivial to debug | Poll interval (e.g. 10–30 s) command latency | Lowest: standard HTTP servers/proxies/load balancers | Smallest: request/response only, mTLS; no long-lived server state | Good fallback; baseline could use short polling, but long-poll reduces latency at near-zero extra complexity |
| **B. Outbound HTTPS long-poll** (`POST /channel/poll?wait=25s`, server holds request until work or timeout) | Excellent: same as A, outbound only; intermediaries may time out long requests (use ≤30 s and client retry) | Simple: connection loss just means poll retry; idempotent task delivery; backoff/jitter; no resume state required | Near-real-time for interactive ops (≤1 RTT after enqueue) | Low: stateless HTTP handlers; holding connections requires adequate worker/connection limits; no sticky session if task state in DB | Small: mTLS + JSON; request held open can be abused only by authenticated agent; rate/concurrency limit per agent | **Recommended baseline** |
| **C. Persistent WebSocket / gRPC bidirectional stream** | Good outbound, but some proxies/firewalls break or buffer upgrades/HTTP2; gRPC needs HTTP/2 end-to-end | Requires reconnect/resume/sequence/flow control and per-connection state; task delivery still needs DB backing | Real-time; efficient for high-frequency bidirectional messages | Medium–high: connection registry across CP replicas, load balancer config, keepalive tuning, stream backpressure | Larger: long-lived authenticated streams, more state to protect | Not justified for v1; revisit if heartbeat/command volume makes polling costly |
| **D. SSH push from CP (no Agent)** | Poor: nodes need inbound SSH or CP→node network path; password/key sprawl | No offline agent; CP needs credentials; no local policy/cache | Immediate | Medium for one host, high for fleet (key rotation, host keys, firewall) | High: CP holds root credentials; Phase 2 shows host-key verification and credential leaks (`#2 §4 item 3`, `ANY-03`, `FL-04`) | **Rejected** |
| **E. Message broker** (NATS/MQTT/Kafka, Agent connects out) | Good outbound; another port/protocol to allow; TLS setup | Broker persistence/queues help; duplicates/ordering must be handled | Low latency | High: extra stateful service, HA, monitoring, auth model | Medium–high: new attack surface and ops burden | Not for baseline; possible future scale option |
| **F. DNS/ICMP covert channels** | Sometimes works where TCP is blocked | Fragile, poor throughput, no integrity guarantees | High latency | Very high, debugging poor | High risk, often blocked/trigger alerts | Rejected |

**Decision:** Option B (mTLS HTTPS long-poll) with Option A fallback behavior (poll returns immediately/after short wait; if a proxy times out, Agent backs off to short polling and reconnects). Certificate-based mTLS authenticates both sides. No inbound port, no SSH, no broker in baseline. HTTP/2 is acceptable if the server/proxy supports it cleanly; HTTP/1.1 semantics with TLS are sufficient for the contract (JSON POST). The contract does not depend on WebSocket/gRPC.

**Why not persistent stream now:** long-poll gives interactive command latency without connection affinity/resume logic; Agent state is DB-backed, so any CP replica can serve any poll if CP scales later. If measured scale later shows long-poll overhead dominates, a streaming transport can be added as a separate protocol minor version behind the same assignment/result semantics.

## 2. Identity, enrollment and certificates

### 2.1 Enrollment (Mode B, one-time)
1. Admin creates enrollment token via `POST /api/v1/servers/{id}/enrollment-tokens` (or during add-server wizard). Token: CSPRNG ≥256 bits, displayed once, stored keyed-hashed, TTL default 15 min (max 24 h), bound to tenant + server name, single use.
2. Installer/operator places token and CP URL on node (env/file mode 0600, or prompted). Agent generates an ECDSA P-256 (or Ed25519) key pair locally; private key stored 0600 in agent state dir, non-exportable if OS keystore is practical.
3. Agent calls `POST /agent/v1/enroll` over TLS. Bootstrap trust: installer ships a pinned CP bootstrap CA/fingerprint (or operator provides CA bundle); no `insecure` option. Request: `{protocol_version, enrollment_token, csr, agent_version, os, arch, hostname, capabilities, nonce, timestamp, signature_proof_of_possession}`.
4. CP atomically consumes token (single-use transaction): verifies hash, expiry, tenant, nonce; signs CSR for clientAuth with short validity (recommended 7–30 days); stores `ServerAgent`, `ServerCredential` fingerprint/serial, sets server status `pending`/`online`; returns `{agent_id, server_id, certificate_pem, ca_bundle_pem, certificate_expires_at, protocol_version, heartbeat_interval_s, poll_timeout_s, limits}`.
5. Agent persists cert/CA atomically; starts heartbeat/poll loop. Admin UI shows enrollment completed.

Security properties:
- No fleet-wide shared secret; token theft is bounded by TTL + single use + optional admin approval step (tenant setting). Token replay returns generic `invalid_enrollment` without revealing why.
- Agent identity = certificate bound to `agent_id` and `server_id`; CP authorizes every agent request against that binding and current revocation status.
- mTLS: CP verifies client cert chain/validity/revocation (checked from DB on each request or cached with short TTL); Agent verifies CP server cert against pinned CA bundle and expected hostname/CP identity.

### 2.2 Rotation and revocation
- `POST /agent/v1/credentials/rotate` (authenticated with current cert) submits a new CSR + proof of possession with current identity; CP issues new serial, sets overlap window (old cert valid until `not_after` or rotation grace ≤ 24 h, configurable), stores new fingerprint; Agent switches atomically, then old cert can be revoked.
- CP may force rotation via command (`credential.rotate` response field/heartbeat directive); if cert expires or is revoked, Agent enters `ENROLLMENT_REQUIRED` only after local policy? It keeps serving data plane and tries rotation before expiry; if revoked, new CP requests fail and operator must re-enroll with a new one-time token (local break-glass still available).
- Revocation on server decommission/compromise: `ServerCredential.revoked_at` set; active long-polls are rejected on next request; CP rejects new polls immediately (revocation check each request/cache TTL ≤ 30 s). Local Agent stops accepting new CP assignments; data plane continues serving last state until operator decides (documented recovery).

### 2.3 Replay and request integrity
- Every request uses TLS; additionally each non-enroll request carries `X-H2MP-Agent-Id`, `X-H2MP-Request-Id` (UUID), `X-H2MP-Timestamp` (RFC 3339) and optional body signature (Ed25519 detached) for defense-in-depth. CP rejects timestamp skew > 5 min, unknown agent/cert, reused request IDs within replay window (dedupe store for mutating endpoints). TLS channel binding is implicit.
- Result/usage uploads are idempotent by ID (task ID/attempt; usage agent sequence/event ID); duplicate replays return the original outcome, not a second apply.
- Enrollment nonce/signed proof prevents an attacker who captures a token from substituting keys without possessing the private key? (They could generate their own key, but the one-time token is the authorization; optional admin approval or out-of-band fingerprint confirmation mitigates token interception.) Documented.

## 3. Endpoints (Mode B: `https://{cp}/agent/v1`; Mode A: same schema over Unix socket)

| Method & path | Purpose | Auth | Idempotency |
|---|---|---|---|
| `POST /enroll` | One-time enrollment + CSR | Enrollment token over TLS (pinned CA) | Token single-use; repeated request fails |
| `POST /heartbeat` | Liveness/status/capabilities/observed generations | mTLS | Idempotent by `(agent_id, sequence)`; no state mutation other than last-seen |
| `POST /channel/poll` | Fetch pending assignments; body `{wait_seconds, max_items, ack?, cursor?}`; may block up to server max (25–30 s) then return `204`/empty list | mTLS | Returning pending assignments is idempotent; Agent dedupes by task ID/attempt; optional `lease_id` returned |
| `POST /operations/{task_id}/ack` | Acknowledge receipt/start execution (optional if included in poll result) | mTLS | Idempotent per `(task_id, attempt)` |
| `POST /operations/{task_id}/result` | Report terminal result, error class, logs ref, before/after hashes, rollback outcome | mTLS | Idempotent by task ID/attempt; duplicate returns stored ack; conflicting second result rejected unless same hash |
| `GET /desired-state/{instance_id}?generation=` | Fetch signed desired state/config envelope (or included in poll result) | mTLS | Cache-friendly; `ETag`/`generation`; signature verified by Agent |
| `POST /usage` | Upload usage batch (idempotent events) | mTLS | Dedupe by `(agent_id, agent_sequence)` and `event_id`; response includes accepted watermark/gap requests |
| `POST /events` | Upload local audit/health/diagnostic events and metric batches | mTLS | Dedupe by event ID/sequence |
| `POST /backups/{backup_id}/upload` or pre-signed CP storage URL? | Agent uploads encrypted backup archive metadata/stream | mTLS | Chunked/resumable optional; by backup ID + checksum; baseline can stream to CP or CP-provided upload URL |
| `POST /credentials/rotate` | Rotate agent client certificate | mTLS | New serial; old overlap; idempotent by CSR fingerprint during overlap |
| `POST /clock` / time in every response | CP time for skew calculation | mTLS | Stateless |

**Mode A difference:** `/agent/v1/*` is served on a local Unix socket by the co-located CP adapter; no enrollment token/TLS; peer credentials (UID/GID) prove identity. The same JSON schemas and task types are used.

## 4. Heartbeat

Request (`POST /agent/v1/heartbeat`), every 15–30 s default (jitter ±20%, server-configurable), body:

```json
{
  "sequence": 1042,
  "agent_version": "x.y.z",
  "protocol_version": "1.0",
  "capabilities": ["config.apply", "firewall.nft", "backup.aes256gcm", "update.verify"],
  "clock_offset_ms": 120,
  "host": {"os":"linux","arch":"amd64","kernel":"...","load1":0.4,"disk_free_bytes":123,"disk_total_bytes":456},
  "instances": [
    {"instance_id":"...", "observed_generation": 12, "observed_config_sha256":"...", "unit_state":"active", "health":"ok", "core_version":"2.x"},
    {"instance_id":"...", "observed_generation": 11, "unit_state":"failed", "health":"degraded", "last_error_code":"core.start_failed"}
  ],
  "buffers": {"usage_pending_events": 0, "usage_oldest_unshipped_at": null, "audit_pending": 0},
  "last_backup": {"backup_id":"...", "completed_at":"..."},
  "role_state": "serving_offline_cache_until:2026-...Z"
}
```

Response: `{server_time, next_heartbeat_seconds, config: {poll_timeout_s, max_poll_items}, directives: [...]}`. Heartbeats carry **no secrets**. CP marks server offline after missed threshold (e.g. 3 intervals, configurable) and raises alerts. Large payloads (metrics) go in `/events`, not heartbeat.

## 5. Command channel and assignment semantics

- CP creates `AgentAssignment` when an `OperationTask` targets the server. Assignment includes:
  `{assignment_id, task_id, attempt, lease_id, type, parameters, target_id, preconditions, deadline, idempotency_key, desired_generation, issued_at, signature?}`. Payload is delivered only over mTLS; optional CP signature (Ed25519) over canonical JSON allows Agent to verify authenticity independent of transport termination (defense-in-depth; recommended for bootstrap/updates).
- Agent poll receives assignments; Agent validates:
  1. type is in compiled allowlist; parameters match schema; no unknown fields;
  2. server/agent/tenant binding matches local identity;
  3. preconditions (instance exists, generation/hash matches current observed or explicit override allowed by task type, core version supported);
  4. deadline not passed; lease valid; not duplicate of stored completed task.
- Agent persists the assignment to its local state (SQLite/atomic files) before ack; executes; persists result before reporting; reports result with retries until CP acknowledges.
- **At-least-once delivery, effectively-once execution:** task ID + attempt + idempotency key; Agent returns stored result for duplicates; mutating task types define a step journal (e.g., staged-file hash, swapped hash, restart, health result) so a crash mid-apply resumes to rollback/complete safely rather than repeating blindly.
- **Leases:** CP grants lease; if no result before `lease_expires_at`, assignment can be re-dispatched (same task/attempt or next attempt per retry policy) after checking Agent state; Agent treats expired lease as permission to stop/rollback if not yet committed. Only one active lease per task.
- **Per-target lock:** CP will not dispatch conflicting mutating tasks on same instance/server target range concurrently; Agent also refuses overlapping operations with `busy` error.

## 6. Desired state and config apply

- CP renders desired config revision `generation` with `config_sha256`, signed envelope `{instance_id, generation, desired_config, secrets_refs/values (encrypted for agent?), signature, issued_at}`. Secret delivery: per-instance secrets encrypted to Agent's public key (sealed box/envelope) or fetched with mTLS and never logged; Agent decrypts in memory, writes to helper via typed RPC.
- Agent caches only encrypted/signed desired state at rest (mode 0600); cache is integrity-protected and generation-tagged.
- Apply sequence (executed via helper typed RPC):
  1. decode/validate schema; write candidate config to staging path (not live);
  2. validate the candidate before live swap. **Phase 4 WP2 update:** pinned official core `v2.14.1` has no `hysteria check`/config-check command; config is parsed and validated only when `hysteria server -c <file>` starts, exiting rc=1 with field errors before binding on invalid config. Until a safe pre-apply validation mechanism is selected (OQ-06), use platform schema validation plus staged candidate apply with startup health gate and automatic rollback; if validation fails, report `validation_failed` without touching live state. Never start an unvalidated candidate against live ports; always pass `--disable-update-check`/`HYSTERIA_DISABLE_UPDATE_CHECK=1` (`validation/core-validation.md`);
  3. snapshot current config/cert hashes and copy for rollback;
  4. atomic swap of fixed paths with correct owner/mode; if cert changes, stage both;
  5. restart the unit (no SIGHUP config reload exists in the pinned core; TLS cert/key files hot-reload per handshake via mtime, all other config changes require restart); wait bounded startup timeout; health check: unit active, process listening, loopback stats responds, auth adapter responds;
  6. on success record `observed_generation/config_sha256`, report `succeeded`; on failure restore snapshot, restart, report `failed_rolled_back` with diagnostic logs;
  7. if rollback itself fails, keep old service as best as possible, mark `failed_rollback`, high-severity alert, write local recovery marker.
- Applying an older generation than current observed is rejected unless the task explicitly requests rollback with matching `rollback_of`.

## 7. Usage and metrics upload

- Usage batch item: `{event_id, agent_sequence, instance_id, user_id, tx_bytes, rx_bytes, window_start, window_end, counter_reset, source:"core.traffic"}`. Batches are compressed optional, max size/count bounded. CP applies transactionally: insert event (unique constraints) + increment rollup/quota counters + return `{accepted_through_sequence, duplicates, request_full_resync?}`.
- `counter_reset=true` marks first observation after core restart/decrease; CP resets baseline knowledge and never subtracts; rollups only add non-negative deltas.
- If Agent's buffer is full or local checkpoint corrupted, it stops dropping silently: records a gap marker (`gap_start`, `gap_end`, reason), continues with latest cumulative baseline if possible, surfaces accounting-gap alert on CP. Usage not seen during gap is unknown; never fabricated.
- Metrics: `POST /agent/v1/events` carries metric samples (name, labels redacted, ts, value) and log/audit events; CP enforces size/rate limits.

## 8. Offline, reconnect and clock behavior

Covered normatively in `deployment-modes.md` §2.5; protocol-level rules:
- Agent state machine: `ENROLLING → CONNECTED → DISCONNECTED → RECONCILING → CONNECTED`; local data plane always independent.
- Backoff: exponential from 1 s to max 5 min with full jitter; immediate retry on network-change hint if available; long-poll timeouts treated as normal.
- On reconnect: `heartbeat` first (reports pending result/usage counts and observed generations), then upload pending results/usage/events in bounded batches, then poll assignments. CP may respond with reconciliation requests (e.g., resend backup manifest, rotate cert).
- CP time authority: Agent computes offset from response `Date`/`server_time`; signature/cert checks permit ±5 min; if |offset| > threshold (e.g., 5 min), heartbeat warns and CP raises alert. Certificate expiry/ACME rely on real time; NTP is a deployment prerequisite.
- Desired-state expiry: policy snapshots carry `issued_at`, `expires_at`, `key_id`, signature; Agent refuses expired snapshot for new sessions after TTL (default 15 min, configurable 5–60 min; 0 = fail closed immediately on CP loss).

## 9. Error model

Agent API errors use RFC 9457 problem+json with stable `code`:

| HTTP | Code examples | Meaning / Agent action |
|---|---|---|
| 400 | `invalid_request`, `unsupported_operation`, `schema_invalid` | Do not retry; report task failure if task-bound |
| 401/403 | `agent_unauthenticated`, `certificate_revoked`, `server_revoked`, `tenant_mismatch` | Stop polling; if revoked, do not auto re-enroll; local serving continues; alert locally |
| 404 | `agent_unknown`, `task_unknown`, `instance_unknown` | Do not retry blindly; for task, report/cleanup; for unknown instance check desired state |
| 409 | `precondition_failed`, `stale_generation`, `conflict`, `duplicate_result_conflict` | Fetch fresh desired state; do not apply stale config; report conflict |
| 410 | `enrollment_expired`, `task_expired`, `lease_expired` | Re-enroll (token needed) / task cancelled; no execution after deadline |
| 413/429 | `payload_too_large`, `rate_limited` (with `Retry-After`) | Apply backoff; reduce batch; honor Retry-After |
| 5xx | `internal_error`, `temporarily_unavailable` | Retry with backoff; keep buffering; no config mutation mid-apply without rollback |

Task result error classes: `transient`, `validation`, `precondition`, `permission`, `conflict`, `permanent`, `rollback_failed`. CP retry policy uses the class; `validation`/`permission`/`permanent` not retried.

## 10. Versioning and capability negotiation

- `protocol_version` major.minor (baseline `1.0`). Major incompatibility → `426 Upgrade Required` with minimum/maximum supported; Agent logs and alerts; does not execute tasks it does not understand.
- `capabilities[]` list compiled task types/features (e.g., `config.apply`, `firewall.nft`, `firewall.iptables`, `backup.aes256gcm`, `core.version:2.x`). CP only schedules operations whose required capabilities are present; mismatch returns actionable UI error.
- Additive fields ignored by older peers; enum additions require protocol minor bump and capability flag; breaking changes require `/agent/v2` or major header. CP maintains compatibility window for MCPR+1 minor release (decided in `open-questions.md`/release policy).

## 11. Bootstrap trust (Mode B) and local mode

- Installer for Agent-only node ships CP CA fingerprint/CA bundle pinned in the package/install command, verifies installer signature/checksum, writes config mode 0600, and does not accept `--insecure` or arbitrary CP URLs without explicit operator input. Self-signed CP bootstrap requires fingerprint confirmation out-of-band.
- Enrollment token is short-lived and single-use; high-security tenants can enable "require admin approval after CSR" so a stolen token alone cannot enroll without an admin approving the pending agent fingerprint.
- Mode A: installer creates local Agent identity; Unix socket authentication uses OS peer credentials; no token/TLS needed locally, but the same operation schemas and desired-state logic apply. Local `h2mp-agent` cannot be reached over network.

## 12. Sequence — command execution

```text
CP                         Agent                         Helper                    Core
│  task queued              │                              │                        │
│◀── POST /channel/poll ────┤                              │                        │
│─── assignment (leased) ──▶│ persist assignment           │                        │
│                           │── validate type/params ─────▶│                        │
│                           │                              │ stage+validate config  │
│                           │                              │───────────────────────▶│ (startup validation / pre-apply mechanism TBD)
│                           │◀── validation result ────────│                        │
│                           │ swap, restart unit           │                        │
│                           │─────────────────────────────▶│ systemctl restart      │
│                           │ health checks (loopback) ────┼───────────────────────▶│
│◀── POST /operations/id/result (retry until acked) ──────┤                        │
│─── 200 {stored:true} ────▶│                              │                        │
```

## 13. Security test requirements (to execute later)

- Reject enroll with expired/used/wrong-tenant token and with replayed token; ensure generic errors.
- Reject agent calls with expired/revoked/wrong-server cert, timestamp skew >5 min, replayed request ID.
- Tamper assignment/desired-state payload (with and without CP signature) and verify rejection when signature required.
- Replay task result/usage event and verify no duplicate apply/charge.
- Disconnect CP mid-apply; verify Agent completes or rolls back per step journal, and never leaves core stopped without recovery marker.
- Force config validation failure/restart failure and verify automatic rollback + `failed_rolled_back` / `failed_rollback` alerts.
- Fill usage WAL/disk and verify gap markers, bounded behavior and alerts (no silent drop).
- Verify long-poll timeout fallback and proxy behavior; backoff/jitter bounds; no inbound ports on node.
- Verify Agent rejects unknown operation type/parameter/shell-like strings.
