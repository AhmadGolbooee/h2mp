# M4 Preflight Report — Local Agent & Operations

- **Authorization:** M4 only (local Agent + operations infrastructure). M5+ not authorized.
- **Date:** 2026-12-20
- **Repository base:** M3 at `983f414`; existing untracked M2 fast-verification files preserved.
- **Inputs reviewed:** approved architecture/planning docs (`recommended-architecture.md`, `system-components.md`, `deployment-modes.md`, `agent-protocol.md`, `security-architecture.md`, `technology-decisions.md`, `acceptance-criteria.md`, `milestone-plan.md`, `gate-matrix.md`, `dependency-graph.md`, `testing-strategy.md`, `security-implementation-plan.md`), M0–M3 reports/docs, current domain/store/migrations/API/server/helper source/tests, Git history.
- **Decision:** proceed. No ADR change or schema migration is required. G-B10/G-B11/G-B12 contract decisions are recorded below as implementation design notes; remote mTLS/enrollment/rotation/long-poll proxy tests remain M12.

## 1. Exact M4 scope and deliverables

From approved `milestone-plan.md` **M4 — Local Agent runtime and operations engine**:

1. **Local Agent (`cmd/h2mp-agent`, `internal/agent`)**
   - config loading/strict validation, secure state directory, Mode A local identity via OS peer credentials;
   - local Unix-socket client to the co-located CP Agent adapter (`/agent/v1/*`);
   - typed helper client integration over M3 Unix socket (no root in Agent, no shell/arbitrary helper ops);
   - startup/shutdown, health/status, structured secret-safe logging, helper/CP failure handling;
   - durable local step journal, local audit buffer, desired-state/cache foundation.
2. **Local CP Agent adapter (`internal/agentgw`)**
   - Mode A `/agent/v1/*` endpoints over a protected local Unix socket (`/run/h2mp/agent.sock`): heartbeat, channel poll, ack, result;
   - `SO_PEERCRED` UID/GID authentication, request integrity headers (`X-H2MP-Agent-Id`, `X-H2MP-Request-Id`, `X-H2MP-Timestamp`), skew/replay/body limits, strict JSON;
   - same JSON DTO schemas as future Mode B remote transport (`internal/agentproto`), without implementing mTLS/enrollment.
3. **Operations engine (`internal/ops`)**
   - typed closed task registry and parameter validation;
   - task enqueue with idempotency key dedupe/conflict, active-target concurrency lock;
   - lease claim/reclaim, lease expiry recovery, max-attempt/retry classification, deadlines, preconditions;
   - assignment creation/delivery/ack/result dedupe and conflict handling;
   - state machine transitions, terminal immutability, cancellation, audit events for every transition;
   - minimal operations history/cancel/retry API and persistence extensions.
4. **M4 safe task types (no product config/core yet)**
   - `test.helper_ping` — no parameters; calls helper `ping` (typed RPC smoke/fake dispatch).
   - `diagnostics.collect` — `{topic:"helper"}` only; calls helper `diagnostics.read` helper topic (bounded read-only).
   - `test.echo` — `{message}` bounded string; no host mutation; proves typed dispatch/journal.
   - Unknown task types, unknown fields, shell-like/path-like params, and future M5+ types are rejected.
5. **Standalone integration**
   - `h2mp-server` optionally serves the local Agent adapter socket (config flags; default disabled to preserve existing M2 server behavior/tests);
   - local SQLite local Server/Agent identity creation/reuse via store extensions (no schema change);
   - `h2mp-agent.service` unprivileged unit template and install slice update.
6. **Observability**
   - Agent structured logs/status file (no secrets); operation state/result/error class queryable via API/service and audit.

**Explicitly excluded (M5+):** Hysteria core integration/config apply, authd, users/credentials/accounting/quotas/subscriptions, frontend, certificates/ACME, firewall/port-hopping beyond M3, centralized enrollment/mTLS/multi-server/PostgreSQL deployment, production installer/update, MCP, backup/restore/update workflows, real core tasks.

## 2. Existing components to reuse

- M1 domain: `OperationTask`, `AgentAssignment`, status enums/state machine/transitions, `ValidateJSONObject`, IDs, audit hash; SQLite/PostgreSQL `operation_tasks`/`agent_assignments`/`servers`/`server_agents`/`idempotency_keys` schema; `Tasks().Create/Get/Claim/SetStatus/Finish`, `Assignments().Create/Get`; store `WithTx`/MapError.
- M2: `app.Service` bootstrap/audit, auth/RBAC permission catalogue (`operations:read/write`, `system:read` etc.), API route/middleware/problem+json/OpenAPI, `internal/crypto`/logging/config, SQLite/PostgreSQL test infrastructure.
- M3: `internal/helper.Client` typed RPC, helper server/socket/peercred patterns, systemd unit/install slice, Linux root test harness, static constraints/import scoping.
- M0/M1/M2 test utilities and evidence harness; WSL2 Ubuntu root/systemd/nftables test environment.

## 3. Agent lifecycle and trust boundaries

- `h2mp-agent` is unprivileged (systemd `User=h2mp-agent`), has no inbound network listener; it only connects to local CP `agent.sock` and helper `helper.sock`.
- CP (`h2mp-server`) remains unprivileged; Mode A local adapter uses `SO_PEERCRED` to verify the Agent OS UID/GID, plus request ID/timestamp/body hash/replay checks. It does not trust payloads because they came over the local socket: task type/params are validated against the closed registry before enqueue and again before execution.
- Helper remains the only root service; Agent maps only approved task types to fixed helper RPC operations (`ping`, `diagnostics.read`), never arbitrary helper ops/paths/commands.
- Agent startup: validate strict JSON config (paths, timeouts, intervals, socket paths, state dir); create state dirs `0700`; no secrets in config/logs; fail closed on invalid config/helper unavailable for mutating tasks.
- Agent loop: obtain/local identity via heartbeat, poll assignments, validate, journal, ack, execute via helper, journal result, report result with retries; graceful context shutdown; backoff on CP/helper failure; status/health file updates.
- CP adapter: socket parent/dir safety, socket mode `0600/0660`, peercred allowlist, bounded frame/body, strict JSON, request timeout, per-agent poll concurrency, replay store via existing `idempotency_keys` (no schema change).
- Crash recovery: Agent journal persists `received/validated/executing/completed`; duplicate completed assignment returns stored result without re-execution; interrupted `executing` state fails closed with explicit error rather than blind re-execution; CP duplicate result returns stored ack, conflicting result returns `409 duplicate_result_conflict`.

## 4. Operations-engine requirements

- Task states from M1 unchanged: `queued -> leased -> dispatched -> running -> succeeded/failed/cancelled/rolling_back/rolled_back/failed_rollback`; terminal states immutable.
- Enqueue validates closed type/params, target/server, deadline, max attempts (1–10), preconditions JSON, idempotency key; duplicate key same canonical request returns existing task; different request conflicts; active-target partial unique index enforces per-target exclusivity.
- Poll claims queued or lease-expired tasks with bounded lease/max items; creates assignment per attempt; expired deadline tasks fail closed rather than executing late; expired max-attempt leases become failed; per-agent poll concurrency bounded.
- Ack transitions dispatched→running idempotently; wrong agent/attempt/lease rejected; result accepts success/failure classes, checks lease/attempt, finishes terminal state, dedupes duplicate identical results and rejects conflicting results; transient failures can requeue via bounded retry task with remaining attempts; audit every transition.
- Cancellation: queued/leased/dispatched tasks may be cancelled; running tasks are not silently cancelled (safe checkpoint/rollback is M5+); terminal tasks return conflict.
- Store extensions (no schema change): local Server/Agent ensure/get/heartbeat; task get-by-idempotency-key/list; assignment get-by-task-attempt/update-status/list-by-task. SQLite and PostgreSQL adapters and contract tests.
- API: `GET /api/v1/operations`, `GET /api/v1/operations/{id}`, `POST /api/v1/operations/{id}/cancel`, `POST /api/v1/operations/{id}/retry` with `operations:read/write`; no generic arbitrary command/task API; task registry closed.

## 5. Security controls and tests

- Agent unprivileged; helper-only root; no shell/arbitrary path/command; static constraint updates scoped to `internal/agent*`/`cmd/h2mp-agent` (net/unix/signal only where required; no `os/exec` in Agent).
- Peercred allow/deny tests for CP local adapter (real cross-UID via WSL if feasible; portable unit tests for replay/skew/limits).
- Request limits: max frame/body, request ID pattern, timestamp skew ±5 min, replay rejection, unknown fields/ops/params, malformed JSON, timeout.
- Helper integration: valid typed RPC, helper unavailable/timeout, malformed/unexpected response, permission denied, invalid operation/payload, symlink/path regression via M3 helper tests, no secret canary in logs/audit/status.
- Operations tests: state machine/terminal immutability, create/persist, idempotency/duplicate conflict, concurrent claim, lease expiry/reclaim, target lock, retry/classification, deadline/stale generation precondition, crash before/after execute, duplicate/conflicting ack/result, cancellation, audit consistency, SQLite + PostgreSQL contract.
- Agent tests: config validation, startup/shutdown, CP unavailable/backoff, helper failure/timeout, malformed CP response, unknown task rejection, journal crash recovery, local audit buffer, log canary.
- Regression: full M0–M3 suites, static constraints, Linux M2/M3 tests, race if supported (currently no GCC → NOT VERIFIED).

## 6. Gates and decisions

- **G-B10 (request-integrity/canonical path):** freeze `/agent/v1/*` DTOs in `internal/agentproto`; local Mode A requires peercred + `X-H2MP-Agent-Id`/`X-H2MP-Request-Id`/`X-H2MP-Timestamp` + 5-minute skew + body-hash request replay record; remote signed request remains M12. Gate status: **PARTIAL** (contract frozen/local tests; remote signature/M12 matrix pending).
- **G-B11 (cert rotation/revocation):** record baseline decision for future M12: 14-day cert lifetime, rotate at 50%, immediate DB revocation check per request, key file 0600; Mode A local uses peercred/no cert. Not implemented in M4; gate remains **PARTIAL/NOT VERIFIED**.
- **G-B12 (long-poll/proxy fallback):** record baseline decision: max 25s hold, max 2 concurrent polls/agent, short-poll fallback/backoff; local adapter implements bounded wait and per-agent poll concurrency; remote proxy tests M12. Gate remains **PARTIAL**.
- **G-C06 (Go Agent protocol parity):** M4 provides protocol DTO scaffold + local Unix peercred/heartbeat/poll/ack/result tests; full enrollment/mTLS/rotation/revocation/long-poll remote matrix remains M12 → **PARTIAL**.
- **G-C07:** M3 helper tests reused; no new helper changes; status remains PARTIAL (race/long fuzz).
- **G-C16:** M2 REST + M4 operations API tests; step-up/CLI/UI/race remain → PARTIAL.
- **G-C15:** M4 Agent/ops log/audit/status canary tests; full product later → PARTIAL.
- G-C01/C02/C03/C04/B17 and other M2 partials preserved; no unrelated gate closed.

## 7. Test environment and blockers

- Windows Go 1.27.3 for portable tests; WSL2 Ubuntu 24.04 root/systemd/nftables available for M3 helper regression and Linux peercred tests; no GCC/CGO (race NOT VERIFIED).
- No M4 blocker. No schema migration required; store extensions use existing tables. If local Agent identity cannot be represented without schema change, stop; current M1 `servers`/`server_agents`/`operation_tasks`/`agent_assignments` tables are sufficient.
- No architectural conflict found; proceed with implementation.