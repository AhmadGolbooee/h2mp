# M4 Local Agent & Operations

This document describes the implemented M4 Standalone local Agent and
operations engine. It does not change the approved architecture or protocol
contracts; M5+ (Hysteria core integration, authd/users, accounting, frontend,
certificates, centralized enrollment/mTLS, production installer/update, MCP)
remains out of scope.

## 1. Components and trust boundaries

- **`h2mp-agent`** (`cmd/h2mp-agent`, `internal/agent`) runs unprivileged as
  `h2mp-agent`. It has no network listener and only connects to two local Unix
  sockets: the CP Agent adapter (`/run/h2mp/agent.sock`) and the M3 helper
  (`/run/h2mp/helper.sock`).
- **CP local Agent adapter** (`internal/agentgw`) is served by the unprivileged
  `h2mp-server` process on `/run/h2mp/agent.sock` when configured with
  `--agent-socket`. It authenticates callers with Linux `SO_PEERCRED` (allowed
  UID, optional GID) and the canonical request headers below. No inbound
  network port is added.
- **Operations engine** (`internal/ops`) is shared by the CP API and the local
  adapter. It owns the closed task registry, leases, retries, idempotency,
  per-target exclusivity, assignments and audit events.
- **M3 helper** remains the only root service and the only component allowed to
  perform privileged host operations. The Agent calls only fixed typed helper
  RPC operations; there is no shell, command, arbitrary path or arbitrary unit
  surface. M3 helper protocol and implementation are unchanged.
- **Persistence** reuses existing M1 tables (`operation_tasks`,
  `agent_assignments`, `servers`, `server_agents`, `idempotency_keys`,
  `audit_events`) with no schema migration. Both SQLite and PostgreSQL adapters
  implement the new repository methods and pass the shared contract suite.

## 2. Mode A protocol (G-B10 contract)

`internal/agentproto` freezes the canonical `/agent/v1/*` DTOs used locally in
M4 and intended for future Mode B transport without schema changes:

| Method & path | Purpose |
|---|---|
| `POST /agent/v1/heartbeat` | Liveness, identity bootstrap (Mode A), capabilities, buffer depths, runtime poll config |
| `POST /agent/v1/channel/poll` | Bounded long-poll for typed assignments |
| `POST /agent/v1/operations/{task_id}/ack` | Idempotent receipt/start acknowledgement |
| `POST /agent/v1/operations/{task_id}/result` | Idempotent result/error report with duplicate/conflict handling |

Request integrity headers:

- `X-H2MP-Agent-Id` — required on poll/ack/result; optional on heartbeat for
  Mode A bootstrap and verified against the local identity when supplied.
- `X-H2MP-Request-Id` — 8–128 characters `[A-Za-z0-9_.-]`; unique per request.
- `X-H2MP-Timestamp` — RFC 3339; requests with skew greater than **±5 minutes**
  are rejected.
- Body is strict JSON (`Content-Type: application/json`), max **64 KiB**,
  UTF-8, duplicate keys/nesting depth/trailing data/unknown fields rejected.
- Replay records reuse `idempotency_keys` (`endpoint_scope = "agent.v1"`,
  principal `agent:<agent_id>`, key = request id, SHA-256 request hash binding
  method, path and body) with 24-hour retention metadata. Repeating the same
  request id + same request returns the stored response with
  `X-H2MP-Replayed: true`; reusing a request id for a different request
  returns `409 replay_conflict`.
- Poll concurrency is bounded per Agent (default 2 concurrent polls; max wait
  25 s; max items bounded by engine config).
- Error responses are closed-code `application/problem+json` bodies without
  internal details.

**M12 update:** remote Mode B transport is implemented in
`internal/agentremote` and `internal/agent/remote_client.go` with one-way-TLS
one-time enrollment, a separate Agent CA, per-Agent mTLS client certificates,
certificate rotation/overlap/revocation, request replay protection, bounded
long-polling and server-scoped task/accounting/desired-state/authd delivery.
See `docs/centralized-agent.md` and `docs/deployment/centralized-server.md`.
The Mode A local Unix-socket path described above remains unchanged.

## 3. Closed M4 task registry

Only compiled safe task types are accepted. Unknown types, unknown fields,
shell/path-like parameters and future M5+ product task types are rejected at
enqueue and again by the Agent before execution.

| Type | Parameters | Execution |
|---|---|---|
| `test.helper_ping` | `{}` only | Typed helper RPC `ping` |
| `diagnostics.collect` | `{"topic":"helper"}` only | Typed helper RPC `diagnostics.read` with fixed helper topic |
| `test.echo` | `{"message":"<1..256 chars>"}` | Local typed echo, no host mutation/helper call |

Preconditions support only `{"expected_generation": <non-negative int>}`. For
M4 local tasks the observed generation is 0, so a non-zero expected generation
fails with `precondition/stale_generation` rather than executing stale work.

## 4. Operations engine semantics

- Task states and transitions are the M1 domain state machine unchanged:
  `queued → leased → dispatched → running → succeeded|failed|cancelled` and
  rollback states reserved for later milestones; terminal states are immutable.
- **Enqueue**: validates closed type/params/target/preconditions/deadline/
  max_attempts (1–10), resolves the local server identity, enforces canonical
  idempotency (`same request → existing task`, `different request → 409
  idempotency_conflict`) and relies on the existing active-target partial
  unique index for per-target exclusivity. Audit event: `operation.enqueued`.
- **Poll/claim**: reclaims queued tasks or expired leases (bounded attempts),
  increments attempt, creates a per-attempt assignment, transitions to
  `dispatched`, expires prior assignments and audits `operation.dispatched`.
  Expired deadlines fail closed rather than dispatching late; expired leases
  at max attempts become `failed/lease_expired` with `operation.expired`.
  Expired `running` leases are redelivered only to the same Agent so a
  restarted Agent can report its journaled result without re-execution.
- **Ack**: validates agent/attempt/lease ownership, transitions
  `dispatched → running`, records `acked`, is idempotent for the same running
  attempt, rejects wrong agent/attempt/lease (`409 lease_mismatch`), expired
  leases (`410 lease_expired`) and terminal tasks.
- **Result**: validates lease/attempt, accepts results from `running` (or
  `dispatched` via `running`), finishes terminal state, dedupes identical
  duplicate reports (`stored: true`) and rejects conflicting second results
  (`409 duplicate_result_conflict`). Error classes are closed: `transient`,
  `validation`, `precondition`, `permission`, `conflict`, `permanent`,
  `rollback_failed`. Transient failures with remaining attempts finalize the
  failed task and atomically enqueue a new bounded retry task
  (`operation.failed`, `operation.retry_enqueued`); other failures finalize
  immediately. Audit events: `operation.completed` / `operation.failed`.
- **Cancel**: queued/leased/dispatched tasks may be cancelled safely
  (`operation.cancelled`, assignments expired); running/rolling-back tasks are
  rejected with conflict because safe checkpoint/rollback belongs to M5+;
  terminal tasks conflict.
- **Manual retry**: clones failed/cancelled/rolled-back terminal tasks as a
  new queued task with optional idempotency key (`operation.retry_enqueued`);
  active/succeeded tasks conflict.
- Every transition audit record includes task/resource id, outcome, request
  id (when present) and closed metadata only; no payloads or secrets.

## 5. Agent runtime behavior

### Configuration

Strict JSON file `/etc/h2mp/agent.json` (mode not group/world writable; no
secrets):

```json
{
  "server_socket": "/run/h2mp/agent.sock",
  "helper_socket": "/run/h2mp/helper.sock",
  "state_dir": "/var/lib/h2mp/agent",
  "request_timeout_s": 10,
  "helper_timeout_s": 10,
  "heartbeat_interval_s": 30,
  "poll_wait_s": 20,
  "max_backoff_s": 60,
  "log_level": "info"
}
```

Unknown fields, duplicate keys, oversized files, relative/root state paths and
out-of-range timeouts fail startup. The state directory is created/verified as
`0700`; corrupt identity/journal/audit/cache state fails closed before any CP
or helper call.

### Durable local state (`state_dir`, mode 0700)

- `identity.json` (`0600`): Mode A agent/server/tenant ids bootstrapped by
  heartbeat; mismatches fail closed.
- `journal.json` (`0600`, bounded 512 entries): per `(task_id, attempt)` step
  journal `validated → executing → completed` with stored result/error and
  `reported` marker. The Agent persists `validated` before ack, `executing`
  before the helper call and `completed` before reporting.
  - Duplicate delivery of a completed task/attempt (or a later attempt of the
    same task) returns the stored result without re-execution.
  - Crash/restart with an `executing` entry fails closed: the Agent never
    blindly repeats the helper call and reports
    `permanent/journal_incomplete_execution`; later attempts for the same task
    also fail closed pending manual intervention.
  - Completed unreported results are retried on reconnect before polling.
- `audit-buffer.json` (`0600`, bounded 256 events): closed event/outcome/code
  records (no payloads/secrets) for lifecycle, assignments, journal recovery
  and CP/helper failures. Pending count is reported in heartbeat/status.
- `desired-state/` cache foundation (`0600` per envelope, 64 KiB bound):
  integrity-checked (SHA-256) generation-tagged cache; not fetched from CP in
  M4 (M5+ integration point).
- `status.json` (`0600`): state (`starting/running/degraded/stopped`), agent
  ids, capabilities, last heartbeat/poll, last closed error code, pending audit
  count, journal entry count and timestamps. No payloads or secrets.

### Loop and helper integration

1. Heartbeat (bounded backoff on CP errors/malformed responses) bootstraps or
   verifies identity and runtime poll limits.
2. Flush journaled completed results not yet acknowledged.
3. Long-poll assignments, validate the entire response shape and bounds before
   executing anything. A transient poll timeout/transport failure switches the
   next polls to short-poll fallback (`wait_seconds=0`) with exponential backoff;
   a successful poll restores the configured long-poll wait.
4. Per assignment: inspect journal recovery; validate identity binding, target,
   closed type/parameters/preconditions/deadline; persist validated; ack;
   persist executing; execute via fixed helper RPC mapping or local echo;
   persist completed; report result with retries/backoff.
5. Structured logs and status/audit contain only ids, closed codes/classes and
   bounded non-payload metadata. Helper failures classify timeouts/unavailable
   as transient, permission/validation as non-retryable, malformed/unknown
   responses as protocol failures. Helper connections reconnect lazily after
   transport errors.

## 6. CP API and server integration

- `GET /api/v1/operations?limit=...` (`operations:read`)
- `GET /api/v1/operations/{id}` (`operations:read`)
- `POST /api/v1/operations/{id}/cancel` (`operations:write`)
- `POST /api/v1/operations/{id}/retry` (`operations:write`, optional
  `{"idempotency_key":"..."}`, returns `201` + `Location`)

No generic command/task enqueue endpoint is exposed; the task registry remains
closed. Response DTOs expose parameters/preconditions/result as JSON objects
and closed error class/code/message fields.

`h2mp-server serve` flags for Mode A (socket disabled by default):

```text
--agent-socket /run/h2mp/agent.sock
--agent-socket-mode 0660
--agent-allowed-user h2mp-agent   # or --agent-allowed-uid
--agent-allowed-gid <gid>         # optional
--agent-tenant-slug default
--agent-server-name local
--agent-max-polls 2
```

## 7. Standalone units and deployment notes

- `internal/helper/units/h2mp-agent.service` runs `h2mp-agent` as
  `h2mp-agent:h2mp-agent` with supplementary group `h2mp` (to traverse
  `/run/h2mp` and connect to the CP adapter socket), `AF_UNIX` only, empty
  capability bounding set, `NoNewPrivileges`, `ProtectSystem=strict`,
  `ReadWritePaths=/var/lib/h2mp/agent`.
- `h2mp-server.service` owns `RuntimeDirectory=h2mp` (`0750`, preserved,
  `h2mp:h2mp`), enables the local Agent adapter flags above and has
  `ReadWritePaths=/var/lib/h2mp /run/h2mp`; it creates
  `/run/h2mp/agent.sock` (`0660`, group `h2mp`).
- `h2mp-helper.service` runs as root, starts after `h2mp-server.service`
  (`Wants=`), creates `/run/h2mp/helper.sock` (`0660`, group `h2mp-agent`)
  inside the runtime directory and remains the only root service. The Agent
  unit's supplementary `h2mp` group permits traversal and connection to the
  CP adapter socket while its primary `h2mp-agent` group permits the helper
  socket.
- `h2mp-helper install` creates `/var/lib/h2mp/agent` (`0700`) and installs
  `h2mp-agent.service` alongside helper/server/instance units. Host ownership
  of `/etc/h2mp/agent.json` and service state directories is an operator/
  installer step (production installer automation remains M11): config file
  must be readable by `h2mp-agent` and not group/world writable; state dirs
  must be owned by their service users.
- Build scripts build `h2mp-agent` for Windows and Linux alongside the other
  binaries.

## 8. Security and verification notes

- Static constraints keep `os/exec` limited to `internal/helper/` and
  `golang.org/x/sys/unix` limited to helper/agentgw; Agent/ops/agentgw cannot
  spawn processes or dispatch arbitrary operations. Network imports are scoped
  to the local Unix-socket adapter/client.
- Tests cover strict config/lifecycle, helper failures/timeouts/malformed
  responses/unauthorized operations, operations persistence/transitions/
  idempotency/concurrent claims/lease expiry/retry/crash recovery/audit,
  Agent journal crash recovery/replay/audit buffer/status/log canaries,
  request size/skew/replay/peercred/limits, API operations flows, SQLite and
  PostgreSQL contract extensions, plus real Linux `SO_PEERCRED` cross-UID and
  full Agent↔adapter↔helper integration under WSL root.
- Known limitations: race detector unavailable locally (no GCC) → NOT
  VERIFIED; remote mTLS/enrollment/rotation/proxy matrix is M12; M5+ product
  tasks and rollback/checkpoint semantics are not implemented.
