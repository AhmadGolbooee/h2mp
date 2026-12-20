# M4 Completion Report — Local Agent & Operations

- **Authorization:** M4 only (local unprivileged Agent + operations infrastructure). M5+ was not implemented.
- **Date:** 2026-12-20
- **Base:** M3 at `983f414`; M0–M3 history and ADRs preserved.
- **Implementation commits:**
  - `16980fc` — M4: freeze agent protocol, operations engine and store extensions
  - `e78aa39` — M4: implement local Agent runtime, Mode A adapter and operations API
  - `debad45` — M4: add Agent unit, standalone wiring, build harness, docs and constraints
  - Evidence/report commit follows this report (`research/m4-preflight-report.md`, this report, `research/m4-evidence/`, `research/progress.md`).
- **Decision:** M4 complete within authorized scope. No ADR change, no protocol-breaking change and **no schema migration**. Existing untracked M2 fast-verification files were preserved untouched.

## 1. Implemented scope

### 1.1 Protocol contract (G-B10 scaffold)

- `internal/agentproto`: frozen canonical `/agent/v1/*` DTOs (`heartbeat`, `channel/poll`, `operations/{task_id}/ack`, `operations/{task_id}/result`), closed problem/error-class codes, protocol `1.x` check, request-id validation, SHA-256 body/request hashing, and strict JSON decoder (UTF-8, top-level object required, duplicate keys rejected, nesting depth bound, trailing data and unknown fields rejected, 64 KiB body bound).
- Request integrity headers: `X-H2MP-Agent-Id`, `X-H2MP-Request-Id`, `X-H2MP-Timestamp`; skew ±5 min; replay record persisted through existing `idempotency_keys` (`agent.v1` scope, 24-hour retention metadata); same request replays stored response (`X-H2MP-Replayed: true`), changed request under the same request id returns `409 replay_conflict`.
- G-B11/G-B12 baseline policy recorded in docs/preflight for future M12 compatibility: 14-day cert lifetime/50% rotation/immediate DB revocation check/0600 key baseline; 25 s max long-poll hold, max 2 concurrent polls/Agent, short-poll fallback/backoff. Mode A uses real Linux `SO_PEERCRED`, no cert/TLS/enrollment token.

### 1.2 Operations engine + store extensions

- `internal/ops/registry.go`: closed M4 task registry (`test.helper_ping`, `diagnostics.collect` with `topic:"helper"` only, `test.echo` bounded message), strict parameters/preconditions/target/error-code/result validation; no arbitrary ops/paths/commands and no M5+ task types.
- `internal/ops/engine.go`:
  - enqueue with canonical idempotency (same request returns existing, conflict on differing request), active-target exclusivity via existing partial unique index, deadline/max_attempts/precondition validation, audit `operation.enqueued`;
  - bounded lease claim/reclaim, per-attempt assignment creation, expiry of prior assignments, deadline fail-closed, max-attempt lease expiry to `failed/lease_expired`, `operation.dispatched` / `operation.expired` audit;
  - running-lease redelivery to the same Agent only (supports crash recovery without re-execution);
  - lease/agent/attempt verification, idempotent ack (`dispatched→running`), result dedupe/conflict rejection, closed error classes, bounded transient retry chain with remaining attempts, audit `operation.acked` / `operation.completed` / `operation.failed` / `operation.retry_enqueued`;
  - safe cancel for non-running tasks (running cancel conflicts; terminal conflicts), manual retry cloning failed/cancelled operations with optional idempotency key;
  - heartbeat/local identity metadata updates and request-id propagation to audit.
- Store extensions without migration, implemented in **both SQLite and PostgreSQL** and exercised by the shared contract suite:
  - `Tasks().GetByIdempotencyKey`, `Tasks().List`;
  - `Assignments().GetByTaskAttempt`, `UpdateStatus`, `ListByTask`;
  - `LocalAgents().EnsureLocalAgent`, `GetLocalAgent`, `GetAgent`, `UpdateAgentHeartbeat` over existing `servers`/`server_agents`;
  - `domain.LocalAgent` additions.

### 1.3 Local Agent runtime (`cmd/h2mp-agent`, `internal/agent`)

- Strict bounded JSON config loading/validation (no secrets, unknown/duplicate keys rejected, file not group/world writable on Linux, absolute clean paths, timeout/interval bounds), fail-closed corrupt state handling.
- Secure `0700` state directory with atomic `0600` files:
  - `identity.json` Mode A agent/server/tenant binding bootstrapped by heartbeat and checked for mismatch;
  - durable bounded step journal (`validated → executing → completed`, `reported` marker): persist before ack/execute/result report; replay stored result for duplicate/completed delivery (including later attempts of the same task); fail closed with `permanent/journal_incomplete_execution` after interrupted execution (no blind re-execution; later attempts also fail closed);
  - bounded local audit buffer (256 closed-code events, no payloads/secrets);
  - desired-state cache foundation (generation-tagged, SHA-256 integrity-checked, 64 KiB bound; no CP desired-state fetch in M4);
  - `status.json` observability (`starting/running/degraded/stopped`, ids, capabilities, last heartbeat/poll, closed last error code, pending audit/journal counts, timestamps; no secrets).
- Loop: identity heartbeat with bounded exponential backoff on CP failures/malformed responses; pending result flush; bounded long-poll; response shape validation before any execution; per assignment journal recovery, binding/target/type/params/precondition/deadline validation, ack, execute, journal completion, result report with retries; graceful shutdown; structured logs with closed metadata only.
- Typed helper integration over M3 Unix socket (`internal/helper.Client` unchanged): `test.helper_ping → ping`, `diagnostics.collect → diagnostics.read(topic=helper)`, `test.echo` local. Helper errors classified (timeouts/unavailable transient, permission/validation non-retryable, malformed/unknown response protocol failure); lazy reconnect after transport failures; helper never receives arbitrary ops.
- Loopback HTTP-over-Unix-socket typed client for `/agent/v1/*`.

### 1.4 Mode A CP local adapter (`internal/agentgw`) + server/API wiring

- HTTP server over protected Unix socket `/run/h2mp/agent.sock` (default disabled in `h2mp-server`), socket dir safety + mode `0600/0660`, stale/live socket handling, cleanup on close.
- Linux `SO_PEERCRED` UID/GID authentication (injected peer function for portable tests), bounded body/header/timeouts, per-Agent poll concurrency cap (default 2), strict DTO decode, header/skew/request-id checks, replay protection, closed problem responses, no payload/secret logs.
- `h2mp-server serve` flags added (`--agent-socket`, `--agent-socket-mode`, `--agent-allowed-user|--agent-allowed-uid`, optional `--agent-allowed-gid`, `--agent-tenant-slug`, `--agent-server-name`, `--agent-max-polls`); fail closed if socket enabled without allowed peer UID; graceful shutdown of both listeners.
- Shared `ops.Engine` exposed from `app.Service`; operations API:
  - `GET /api/v1/operations` (`operations:read`)
  - `GET /api/v1/operations/{id}` (`operations:read`)
  - `POST /api/v1/operations/{id}/cancel` (`operations:write`)
  - `POST /api/v1/operations/{id}/retry` (`operations:write`, optional idempotency key, `201` + `Location`)
  - No generic command/task enqueue API exposed.

### 1.5 Standalone deployment/build/docs

- Added embedded `h2mp-agent.service` (unprivileged `h2mp-agent`, supplementary `h2mp` group for socket traversal, `AF_UNIX` only, empty capability set, strict filesystem hardening, `ReadWritePaths=/var/lib/h2mp/agent`).
- Updated helper/server units for coherent runtime socket ownership/order: `h2mp-server` owns `RuntimeDirectory=h2mp` (`0750`, preserved) and creates `/run/h2mp/agent.sock`; `h2mp-helper` starts after server, creates `/run/h2mp/helper.sock` (`0660`, group `h2mp-agent`). Installer creates `/var/lib/h2mp/agent` (`0700`) and installs the Agent unit.
- Build scripts build `h2mp-agent` for Windows and Linux; `scripts/m4-linux-tests.ps1` cross-compiles/runs Linux portable + root integration tests; constraints updated (Agent/agentgw network imports, os/signal/syscall in `cmd/h2mp-agent`, `x/sys/unix` additionally in `agentgw`; `os/exec` remains helper-only).
- Docs: `implementation/docs/agent-operations.md` (full M4 contract/operations/deployment/security/limitations), `docs/development.md` M4 section.

## 2. Verification evidence

All logs are in `research/m4-evidence/` (see its `README.md`). Summary:

| Check | Command | Result |
|---|---|---|
| Formatting | `gofmt -l .` | PASS (no output, exit 0) |
| Vet | `go vet ./...` | PASS (exit 0) |
| Full portable suite | `go test -count=1 ./...` on Windows | PASS (`test_exit=0`, all packages incl. agent/agentgw/agentproto/ops/api/server/helper/store/testutil) |
| Full CI gates | `scripts/ci.ps1` | **CI: PASS**; gofmt/vet/tests/fuzz seed/static/secret/provenance/build `h2mp`+`h2mp-server`+`h2mp-helper`+`h2mp-agent` Windows+Linux/M0 acceptance all PASS; race explicit **NOT VERIFIED** |
| Race detector | `go test -race -count=1 ./...` | **NOT VERIFIED** — CGO/GCC unavailable (`cgo: C compiler "gcc" not found`), exit 1 recorded |
| Agent protocol fuzz | `go test -run='^$' -fuzz=FuzzDecodeStrict -fuzztime=2s ./internal/agentproto` | PASS (~67k executions, no crash) |
| Linux M4 suite | `scripts/m4-linux-tests.ps1` | **M4 LINUX TESTS: PASS** (`m4_linux_exit=0`): Linux agent/agentgw tests PASS; real WSL root integration PASS — full Agent→CP adapter→helper typed dispatch (ping/diagnostics/echo+canary), real `SO_PEERCRED` cross-UID allowed child + denied root |
| M2/M3 Linux regression | `scripts/m3-linux-tests.ps1` | **M3 LINUX TESTS: PASS** (`m3_regression_exit=0`): M3 root helper suite PASS; SQLite/crypto/PostgreSQL 16.2 regression + **M4 contract suite on SQLite and PostgreSQL PASS** |
| Unit hardening | `research/m4-evidence/systemd-analyze.sh` | PASS: agent **2.6 OK**, helper **3.8 OK**, server **4.6 OK**, instance **3.0 OK** |
| Versions | `agent-version.log` | agent `0.4.0-m4`, helper `0.3.0-m3`, server `0.4.0-m4` built/run on Linux |

### Test coverage highlights

- **Operations:** registry/unknown/shell-like/extra params rejected; enqueue persistence/idempotency/conflict/active-target lock/audit; poll/claim/ack/result duplicate+conflicting; lease expiry reclaim, max-attempt lease fail, assignment expiry; transient retry chain stops at max attempts; deadline cancel/fail; cancel running/terminal conflicts; manual retry; running-lease crash redelivery; concurrent poll claims each task once; audit chain verify; SQLite + PostgreSQL contracts.
- **Agent:** strict config/file/identity/journal/audit/cache validation and corruption fail-closed; journal crash `executing` fail-closed, completed replay, crash-window validated+prior-completed replay, capacity pruning; helper classification table (timeout/unavailable/RPC timeout/permission/invalid/unknown/malformed id/result/flags) and reconnect; unauthorized task types/bad params rejected without helper call; stale generation/deadline precondition failures; CP failure backoff + malformed heartbeat/poll response recovery; echo canary absent from logs/audit/status; helper timeout result classification; end-to-end real helper + real peercred.
- **Adapter/security:** peercred deny/allow; header/request-id/timestamp/content-type/method/path/JSON duplicate/unknown/oversize/skew tests; HTTP replay and replay conflict; poll concurrency cap; ack/result lease mismatch/duplicate/conflict; real cross-UID UID 65534 child allowed and root denied.
- **API/server:** operations list/get/cancel/retry, permissions/auth, conflict codes, audit transitions; server adapter disabled by default and fail-closed config.
- **Static/security:** `os/exec` only `internal/helper/`; `x/sys/unix` only helper/agentgw; Agent/adapter/ops cannot exec or dispatch arbitrary operations; secret scan/provenance/M0 layout PASS.

## 3. Gate status after M4

| Gate | Status | Basis |
|---|---|---|
| G-B10 Agent request-integrity/canonical path | **PARTIAL** | Canonical `/agent/v1/*` DTOs frozen; header/skew/request-id/body-hash/replay contract implemented and tested locally; remote signed-request/mTLS matrix remains M12 |
| G-B11 cert rotation/revocation policy | **PARTIAL / NOT VERIFIED** | Baseline policy recorded (14-day lifetime, 50% rotation, immediate DB revocation, key 0600); Mode A peercred used; remote PKI/rotation/revocation tests remain M12 |
| G-B12 long-poll/proxy fallback | **PARTIAL** | 25 s cap, 2 concurrent polls/agent, bounded backoff implemented/tested locally; remote proxy fallback tests remain M12 |
| G-C06 Go Agent protocol parity | **PARTIAL** | Go protocol adapter/client + local Unix peercred/heartbeat/poll/ack/result/dedupe/crash tests PASS; full enrollment/mTLS/rotation/revocation/long-poll remote WP3 matrix remains M12 |
| G-C07 helper parity | **PARTIAL** (unchanged) | M3 root/fuzz/confinement tests still PASS after unit/install changes; race/long-fuzz criteria remain |
| G-C15 secret redaction/canary | **PARTIAL** (improved) | Agent/ops/helper-e2e logs/audit/status canary tests PASS; full product canary scope remains later milestones |
| G-C16 auth/RBAC integration | **PARTIAL** (unchanged) | Operations API uses existing auth/RBAC + tests PASS; step-up/CLI/UI/race remain |
| M0–M3 prior partial gates | unchanged | No unrelated gate closed; G-B13/G-B18/G-C12 PASS and G-C03 PASS preserved |

## 4. Acceptance criteria check

- **CP enqueues typed task, local Agent fetches/executes via helper, persists result, survives crash/duplicate without re-execution:** PASS — real WSL end-to-end (`TestM4LocalAgentHelperEndToEnd`) plus runtime/journal tests.
- **Operation history/audit queryable:** PASS — operations API + domain audit events/chain verification + query API existing M2.
- **Fake test task demonstrates typed dispatch (no product config yet):** PASS — `test.helper_ping`, `diagnostics.collect`, `test.echo`; Product M5+ types rejected.
- **Operations/Agent integration tests green; crash/idempotency tests pass; no host mutation bypasses helper:** PASS within local test environment.
- **Explicit exclusions preserved:** no Hysteria core integration/config apply, authd/users, accounting/quotas, subscriptions/frontend, cert/ACME, firewall/hopping beyond M3, centralized enrollment/multi-server/PostgreSQL deployment, production installer automation, MCP, or unrelated refactors. No schema migration; no ADR change.

## 5. Limitations / NOT VERIFIED

- `go test -race ./...` **NOT VERIFIED** (no GCC/CGO on Windows host or WSL); must run on a CI runner with a C compiler.
- Remote Mode B identity/enrollment/mTLS/certificate rotation/revocation/proxy long-poll matrix (G-B10/B11/B12/C06 remaining criteria) is M12, not implemented/verified here.
- Real deployment was tested via WSL2 Ubuntu 24.04 root/systemd/nftables transient integration and unit analysis, not a production installer/VM matrix; host ownership of `/etc/h2mp/agent.json` and service state directories remains an operator/M11 installer step. `install --create-users` was not executed against host users.
- Desired-state cache is a foundation only (no CP desired-state fetch/signature envelope yet; M5+).
- No product task types, rollback/checkpoint host mutation semantics, or M5+ features implemented.
- Windows PostgreSQL tests skip without DSN; PostgreSQL coverage is the WSL 16.2 regression (`M4LocalAgentAndTaskQueryContracts` PASS).
- M4 Linux root harness direct `TestM4GWChild` line appears SKIP when listed at top level (test-only subprocess marker); the parent cross-UID test invokes it as UID 65534 and asserts `M4_CHILD_OK`, and passed.
- Short fuzz campaign only for agentproto (2 s); long fuzz campaigns remain future/CI scope.

## 6. Reproduce

```powershell
Set-Location D:\Project\hy\implementation
gofmt -l .
go vet ./...
go test -count=1 ./...
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\ci.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\m4-linux-tests.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\m3-linux-tests.ps1
go test -race -count=1 ./...   # requires gcc; NOT VERIFIED here
```

WSL root/systemd/nftables environment: `wsl -u root bash /mnt/d/Project/hy/research/m4-evidence/systemd-analyze.sh`.

**M4 complete. Stop here and await explicit M5 authorization.**
