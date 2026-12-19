# Phase 3 — System Components and Responsibilities

- This document defines the boundaries, interfaces and data ownership of each component in the recommended architecture (`recommended-architecture.md`). It is a planning specification; no component exists yet.
- Rule: a component may only mutate state it owns or through a typed interface exposed by the owning component. No component reaches into another component's tables or files.

## 1. Component map

| Component | Runtime | Runs as | Mandatory in Standalone | Mandatory in Centralized | Owns state |
|---|---|---|---|---|---|
| Web SPA (`web`) | Static assets embedded in `h2mp-server`, browser runtime | n/a (browser) | Yes | Yes | UI preferences (client-side) |
| Control Plane API/backend (`h2mp-server`) | Go modular monolith | `h2mp` user | Yes | Yes | All platform state in DB + encrypted secrets |
| Server Agent (`h2mp-agent`) | Go binary | `h2mp-agent` user | Yes (co-located) | Yes (each node) | Local desired-state cache, auth cache, usage WAL, local audit buffer, backup staging, agent key |
| Privileged helper (`h2mp-helper`) | Go binary + minimal systemd unit | `root` (hardened) | Yes | Yes on every node | No persistent business data; fixed allowlisted paths + `inet h2mp` nftables table |
| CLI (`h2mp`) | Go binary | invoking operator; talks to API/socket | Installed/optional | Installed/optional | None |
| Operations engine (`operations` package within `h2mp-server`) | Goroutines + DB-backed job tables | `h2mp` | Yes | Yes | `OperationTask`, assignments, leases, rollback records |
| Local auth adapter (`agent` subsystem) | Loopback HTTPS listener in Agent | `h2mp-agent` | Yes | Yes | Signed policy snapshot cache |
| Hysteria core (`hysteria`) | Official `#1` binary under systemd | `hysteria` user | Yes (≥1 instance) | Yes (≥1 per node) | `/etc/hysteria/*` config/certs, runtime counters |
| Database | SQLite / PostgreSQL | file / `postgres` | SQLite | PostgreSQL | Persistent platform records |
| Certificate/ACME worker (`certificates` package) | In-process worker invoked by jobs | `h2mp` | Yes | Yes | Cert records, ACME accounts (encrypted) |
| Metrics/log collection (`monitoring` package) | In-process sampler + query | `h2mp` | Yes | Yes | Metrics samples/rollups, alerts, redacted diagnostics |
| Notification dispatcher (`notifications` package) | In-process worker | `h2mp` | Yes | Yes | Channels, delivery attempts |

## 2. Frontend — Web dashboard

**Responsibilities**
- Authenticated operator experience: dashboard, servers (Mode B), instances, configuration editor with diff/validation, users, quotas, subscriptions/QR, certificates, firewall/ports, backups/restore, operations, monitoring/alerts, audit, API keys, settings.
- Calls only `/api/v1` and `/sub`/`/portal` endpoints; never contains business rules such as quota decisions or permission checks beyond UI affordances.
- Presents dangerous operations with explicit confirmations (typed resource name), impact preview and link to resulting `OperationTask`.
- Handles loading/empty/error states, accessible forms, CSRF header from cookie-based session, CSP-compliant assets, optional i18n/RTL.

**Boundaries**
- Must not store session tokens or secrets in `localStorage`/`sessionStorage` (cookie-based session; CSRF token in readable cookie or meta with double-submit; API keys only typed by user/automation and never persisted by UI). Evidence: `ZP-03` put tokens in `localStorage`.
- Must not render untrusted strings via `innerHTML`; config previews/logs are escaped/monospace text.
- Must not assume role-based hiding is security; backend re-checks every call.
- Offline UI is out of scope (browser needs CP); node data plane does not depend on UI.

**Key screens and API mapping** — see `api-specification.md` and `product-requirements.md` PANEL-05.

## 3. Backend — Control Plane (`h2mp-server`)

**Responsibilities**
- Domain and business logic for all 50 features; authorization decisions in application services; tenancy scoping.
- Authentication (admin sessions, TOTP, API keys), CSRF validation, rate limiting, input validation, problem-details error mapping.
- REST API `/api/v1`, public subscription `/sub/v1`, optional portal `/portal/v1`, Agent gateway `/agent/v1`, OpenAPI document, embedded SPA.
- Owns DB schema/migrations, encrypted secret storage, audit log, operations engine, durable jobs, notification dispatch, certificate orchestration, metrics storage/query, alert evaluation.
- Generates desired state (`ServerConfiguration` revision + hash) and typed operations; never executes host commands directly.
- Validates every agent result, rejects stale generation/preconditions, records observed state and drift.

**Boundaries / prohibitions**
- No root privileges, no shell execution (`os/exec` for host administration prohibited inside server), no direct systemd/nftables/filesystem host mutation.
- No Hysteria protocol implementation; only config generation and observation via Agent.
- No direct database access from handlers; handlers call application services; services call repositories.
- No admin authentication via Telegram/Mini App/query-string credentials.
- No arbitrary file read/write endpoints; certificate uploads parsed/validated and written only by helper to fixed paths.

**Internal module layout (planned packages, not implementation):**
`internal/domain` (entities/value objects/validation), `internal/app` (services per module), `internal/store` (repository interfaces + sqlite/postgres adapters + migrations), `internal/api` (HTTP transport, middleware, problem details), `internal/agentgw` (enrollment, channel, certs), `internal/ops` (task engine), `internal/jobs`, `internal/crypto` (envelope encryption, password hashing, tokens), `internal/audit`, `internal/web` (embedded assets), `cmd/h2mp-server`, `cmd/h2mp-agent`, `cmd/h2mp-helper`, `cmd/h2mp`.

## 4. Server Agent (`h2mp-agent`)

**Responsibilities**
- Outbound identity channel: enrollment (Mode B) or local socket identity (Mode A), mTLS/Unix socket, certificate rotation, heartbeat (version, capabilities, load, clock offset, observed hashes, unit states).
- Fetch/verify desired state; cache last valid signed snapshot atomically; report observed state.
- Execute typed operations assigned by CP: config staging/validation/apply/rollback, instance lifecycle, certificate placement, firewall rule apply, backup/restore, update apply, diagnostics collection.
- Run local auth adapter on loopback for each managed instance; cache signed user/policy snapshot; make fail-closed decisions; expose decision logs.
- Poll core stats API on loopback without clearing; compute deltas; buffer in disk WAL; ship idempotent batches; trigger kicks.
- Local health checks and recovery: if config apply fails or health check fails, roll back; if CP unreachable, keep serving; local scheduled safeties (cert expiry check, disk space, service health) continue.
- Stream/ship metrics/log events; local audit buffer.

**Boundaries**
- Runs unprivileged; performs privileged effects only via `h2mp-helper` typed RPC.
- Never accepts inbound network management connections. The only listening sockets are loopback (local auth adapter, loopback stats proxy if any) and core listeners managed by helper/systemd.
- Never executes arbitrary commands from CP; operation types are a closed enum in the Agent's compiled schema. Unknown type/version rejected and reported.
- Never stores the platform master key or tenant-wide secrets it does not need; only per-instance secrets/certs and signed policy snapshots.
- No SSH client, no auto-install of other nodes, no `paramiko`-equivalent.

**Local data layout (planned):**
`/var/lib/h2mp-agent/` (0700, agent): `agent.key` (0600), `agent.crt`, `ca.pem`, `cache/desired/<instance>.json` + signature, `cache/policy/<instance>.snapshot` (signed, short TTL), `wal/usage-*.log`, `audit/`, `backups/staging/`, `state.db` (SQLite local, optional for agent state/checkpoint). `/run/h2mp/` sockets (helper, agent-control) with restrictive modes.

## 5. Privileged helper (`h2mp-helper`)

**Responsibilities** (explicit allowlist only)
1. Install/update binary artifacts from Agent staging to fixed root-owned paths after Agent has verified signature/checksum; helper re-verifies digest and ownership.
2. Atomic write of instance config/cert files into fixed directories with fixed owners/modes (`0640`/`0600`), rejecting symlinks/path traversal (`openat2`/`O_NOFOLLOW` where available).
3. systemd operations for allowlisted units matching `h2mp-*` or registered instance unit names (start/stop/restart/status/show); never arbitrary unit names.
4. nftables snapshot/apply/rollback for dedicated table `inet h2mp` only; no whole-table/global flush; validates compiled rule set; uses `nft -f` with atomic transaction.
5. Read-only, bounded diagnostics data: unit status/journal excerpts, network/firewall state, disk usage; no arbitrary file read.
6. Ensure directory/service user creation during install.
7. Port <1024 binding support if required (prefer nftables redirect to unprivileged port rather than granting capabilities broadly).

**Boundaries**
- Unix socket root-owned, group `h2mp-agent` (or peer credential check) and mode 0660; verifies `SO_PEERCRED` UID/GID and rejects other callers; request schema is a closed enum; no shell invocation; no free-form command/path arguments; timeouts and rate limits.
- Never exposes network socket.
- No business state; operations are idempotent and logged to local audit/journald.
- If helper is down, Agent mutations fail closed; reads/status remain.
- Installer hardens unit: `NoNewPrivileges=no` required for root helper? It is root; use minimal capabilities, `ProtectSystem=strict` with explicit `ReadWritePaths` for allowed dirs, `ProtectHome=yes`, `PrivateTmp=yes`, `RestrictAddressFamilies`, seccomp where practical. (Exact systemd directives are implementation detail; planning requires least privilege.)

## 6. CLI (`h2mp`)

**Responsibilities**
- Installation companion (`h2mp init` after installer), initial admin bootstrap, diagnostics, server administration, users/config, subscriptions/QR, backup/restore, automation, local break-glass recovery.
- **Must call the same application services**, never manipulate DB/files directly except a documented local break-glass mode that uses a local privileged admin socket/Agent and is audited.
- Supports `--context` for local/remote CP, `--output json|table`, non-interactive mode for automation, explicit confirmations, exit codes and stable error codes matching API.

**Command groups (specified in `api-specification.md` §9):** `init`, `status`, `doctor`, `server`, `instance`, `config`, `user`, `subscription`, `cert`, `firewall`, `backup`, `restore`, `update`, `operation`, `audit`, `apikey`, `job`, `notification`.

**Boundaries**
- Remote CLI uses `/api/v1` with session/API key credentials; no hidden endpoints; permissions identical to UI.
- Local break-glass requires OS root on the CP host, talks to a restricted Unix socket, generates audit event and notifies configured channels; cannot be triggered over network.

## 7. Operations Engine (`operations` package + jobs)

**Responsibilities**
- Durably enqueue, lease, dispatch, track, retry, cancel, time out and roll back `OperationTask`s; enforce per-target serialization; store per-node operation history; expose status API/UI.
- Coordinate Agent assignments: create `AgentAssignment` for target server, long-poll delivery, ack/result, deadlines, re-dispatch to another agent instance? (same server only; agent ID is per-server; reconnect uses same identity).
- Validate preconditions (expected config generation/hash, core version, capability); reject stale tasks before dispatch.
- Retry policy engine (transient vs permanent), backoff with jitter, max attempts, dead-letter state, alert on repeated failure.
- Rollback orchestration: snapshot references, reverse task creation, verify; `failed_rollback` escalation.
- Audit every transition; emit events for notifications/alerting.
- Scheduler triggers jobs (PANEL-15) and creates operation tasks for maintenance actions.

**Boundaries**
- Does not implement domain-specific validation; each module supplies task handler metadata (parameter schema, target type, lock mode, rollback strategy, preconditions) and Agent-side executor is part of the same task-type registry.
- No in-memory-only task state; crashes resume from DB leases.
- Not an arbitrary remote execution framework: task types are compiled/allowlisted.

**Operations engine flow**

```text
API/UI/CLI/Job
   │ create OperationTask (validated params, idempotency_key)
   ▼
[queued] ──lease──▶ [leased] ──dispatch──▶ [dispatched] ──agent ack──▶ [running]
   ▲                                             │                         │
   │                                             │ timeout/reconnect       ├─ success ─▶ [succeeded]
   └──────── retry (transient, backoff) ◀────────┘                         ├─ failure ─▶ [rolling_back] ─▶ [rolled_back]
                                                                          └─ cancel ──▶ [cancelled]
Rollback failure ─▶ [failed_rollback] + high-severity alert + runbook
```

## 8. Local auth adapter (Agent subsystem)

- Listens on `127.0.0.1`/`[::1]` HTTPS with a certificate trusted by the core (private CA installed into the node trust store or loopback cert with SAN; no `insecure: true`). Per-instance shared secret in header/URL path (not logged) authenticates core→adapter.
- Translates core callback `{addr, auth, tx}` to Agent→CP decision request over existing Agent channel; checks constant-time shared secret; never trusts `addr` for rate limiting decisions alone.
- Caches last signed decision snapshot per instance (user records with status/expiry/quota/device policy and TTL). On CP unreachable: use snapshot until TTL, deny unknown/expired users; log decisions locally and sync audit later.
- Applies local rate limits and circuit breaker; bounded concurrency/timeouts; no raw credential logging.
- Note: exact HTTP callback schema is owned by the core (`#1 app/cmd/server.go:1480-1499`); adapter conforms to it and maps auth id to stable user ID.

## 9. Hysteria 2 core and per-instance supervision

- Official binary installed from verified artifact; version recorded in `HysteriaCoreVersion`.
- One systemd unit per instance (`hysteria-<instance-id>.service` or `h2mp-hysteria@<name>`), `User=hysteria`, group `hysteria`, config `0640 root:hysteria`, keys `0600` where core user must read, restrictive filesystem/network capabilities as needed (`CAP_NET_BIND_SERVICE` if binding privileged ports, or nft redirect).
- Config generated from typed model; validated before swap; core stats API configured with per-instance random secret and loopback-only listener; `trafficStats.listen` bound to loopback. `/traffic` polled without clear.
- Core must start on boot and keep serving if CP/Agent down; `Wants=` not hard-required for CP.

## 10. Cross-component contracts

| Contract | Producer → Consumer | Versioning | Security |
|---|---|---|---|
| Public REST `/api/v1` | SPA/CLI/automation → CP | major in path, additive minor | session cookie+CSRF or Bearer API key; RBAC |
| OpenAPI document | CP build → clients | versioned with API | public read optional behind auth? served with API |
| Subscription `/sub/v1` | CP → Hysteria clients | format-specific | high-entropy path token; no admin auth |
| Portal `/portal/v1` | browser → CP | v1 | distinct portal token; user-scoped |
| Agent `/agent/v1` | Agent → CP | protocol_version + capabilities | mTLS per-agent; local mode Unix socket peer creds |
| Helper RPC | Agent → helper | compiled schema version | Unix socket peer creds; closed enum |
| Core auth callback | core → Agent adapter | core-defined | loopback HTTPS + per-instance secret; no insecure |
| Core stats API | Agent → core | core-defined | loopback + per-instance secret; constant-time |
| DB schema | CP → storage | migration files | least-privilege DB role; encrypted secrets |
| Signed release manifest | Release pipeline → installer/updater/Agent | manifest version | Ed25519/minisign signature + SHA-256 |

## 11. What is explicitly NOT a component

- No embedded sing-box or other protocol engine; no plugin runtime in v1; no SSH orchestration subsystem; no Telegram bot process for admin auth; no reseller/payment service; no message broker required; no Docker socket integration; no arbitrary script/job runner. These exclusions trace to `product-scope.md` §4.3 and Phase 2 findings.
