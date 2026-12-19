# Phase 3 — Recommended Architecture

- Status: **recommended baseline for Phase 3**; planning only. Nothing has been implemented or tested.
- Selected alternative: **D — Hybrid modular monolith + co-located/remote Agent** (`architecture-alternatives.md` §5).
- One codebase, one domain model, one application service layer, one set of API contracts. Standalone (Mode A) and Centralized (Mode B) are **deployment profiles**, not separate products.

## 1. Architectural principles

1. **Modular monolith Control Plane.** A single Go service with explicit package boundaries and no cross-module database shortcuts. Modules: identity/authz, tenancy, servers/agents, instances/config, users/credentials, accounting/quota, subscriptions, certificates/domains, firewall/ports, backups, monitoring/alerts, notifications, jobs/operations, audit, API/web, CLI adapter.
2. **Control Plane never mutates hosts directly.** All host effects go through the Agent contract (`/agent/v1`). In standalone, the Agent is a separate local process sharing the host and talking over a Unix socket. This gives one execution path and one privilege boundary for both modes.
3. **Privilege is isolated twice.** `h2mp-server`, `h2mp-agent` and Hysteria cores run as unprivileged service users. A small root-owned `h2mp-helper` exposes a typed, non-shell RPC over a Unix socket with `SO_PEERCRED` caller verification for: atomic writes to fixed config/cert paths, systemd unit lifecycle for allowlisted H2MP units, nftables apply for the H2MP-owned table, port binding helpers if needed, and verified binary swaps.
4. **The data plane is independent.** Hysteria core units are supervised by systemd and do not depend on the Control Plane or Agent being alive to forward traffic.
5. **Desired state + operations.** Every change is expressed as a new configuration revision (desired state) and/or an `OperationTask` with typed parameters, idempotency key, lease, timeout, preconditions, rollback snapshot and audit trail.
6. **Outbound-only Agent.** Agents never listen for Control Plane connections; they enroll, heartbeat, long-poll for commands, and push results/usage over mTLS. No SSH, no inbound agent port.
7. **Offline-first nodes.** Agents cache signed desired state, user/auth policy snapshots, local usage in a WAL buffer, last-known backups and local health. Disconnection degrades management, not service.
8. **Tenant scope everywhere.** Every tenant-owned row carries `tenant_id`; service-layer authorization enforces tenant + role + resource scope. Standalone runs a single default tenant.
9. **API-first, one business layer.** Web UI, CLI, Agent handlers and automation all call the application services; handlers only translate transport, validate shape and map errors.

## 2. Context diagram

```text
                           ┌──────────────────────────────────────────────┐
                           │              Administrator / Auditor         │
                           │   Web browser      CLI h2mp      Automation  │
                           └───────┬───────────────┬───────────────┬──────┘
                                   │ HTTPS         │ local/remote  │ Bearer API key
                                   ▼               ▼               ▼
┌──────────────────────────────────────────────────────────────────────────────────┐
│                         H2MP Control Plane (h2mp-server)                         │
│  ┌─────────────┐ ┌─────────────┐ ┌──────────────┐ ┌──────────────┐ ┌───────────┐  │
│  │ Web SPA     │ │ REST /api/v1│ │ CLI adapter  │ │ Agent gateway│ │ Subscriber│  │
│  │ (embedded)  │ │ /openapi    │ │ (h2mp)       │ │ /agent/v1    │ │ /sub /portal│ │
│  └──────┬──────┘ └──────┬──────┘ └──────┬───────┘ └──────┬───────┘ └─────┬─────┘  │
│         └───────────────┴───────────────┴────────────────┘               │        │
│                                   ▼                                      │        │
│  ┌────────────────────────────────────────────────────────────────────┐  │        │
│  │ Application services: authn/authz · tenants · servers/agents      │  │        │
│  │ instances/config · users/credentials · accounting/quota · subs   │  │        │
│  │ certs/domains · firewall/ports · backups · monitoring/alerts     │  │        │
│  │ notifications · jobs/operations · audit                          │  │        │
│  └───────────────┬───────────────────────────────┬──────────────────┘  │        │
│                  ▼                               ▼                     │        │
│  ┌────────────────────────────┐    ┌───────────────────────────────┐   │        │
│  │ Repository interfaces      │    │ Durable Operations Engine     │   │        │
│  │ SQLite (Mode A) / Postgres │    │ task queue · leases · retries │   │        │
│  │ (Mode B) · migrations      │    │ rollback · audit              │   │        │
│  └────────────────────────────┘    └───────────────┬───────────────┘   │        │
└─────────────────────────────────────────────────────┼───────────────────┼────────┘
                                                      │ mTLS (Mode B)     │ token
                                                      │ Unix socket (A)   │
                                                      ▼                   ▼
                                      ┌─────────────────────────┐   Hysteria clients fetch
                                      │  H2MP Agent (h2mp-agent)│   subscriptions
                                      │  desired-state cache    │
                                      │  local auth adapter     │
                                      │  usage WAL · health     │
                                      │  backup/restore runner  │
                                      └───────┬─────────┬───────┘
                                              │ typed   │ loopback HTTP (secret)
                                              │ RPC     ▼
                                     ┌────────┴────────┐  ┌──────────────────────────┐
                                     │ h2mp-helper (root)│  │ Hysteria 2 core (unpriv.)│
                                     │ systemd · files   │─▶│ systemd units · config   │
                                     │ nftables · binary │  │ /traffic /online /kick   │
                                     └───────────────────┘  └──────────────────────────┘
```

## 3. Module boundaries

| Module | Owns | Does not own | Key evidence/lesson |
|---|---|---|---|
| `identity` | Admins, sessions, TOTP, API keys, roles/permissions, login guard | Client users | `#9` login guard/TOTP replay/fingerprint; `#2` hashed scoped keys |
| `tenancy` | Tenant records, membership, isolation helpers | Billing/signup | Multi-tenant requirement; `tenant_id` enforcement |
| `agents` | Enrollment, agent identity/certs, heartbeat, channel, desired-state generation | Hysteria runtime | `#2`/`#7` node orchestration; `#6`/`#8` trust failures |
| `instances` | Instances, core versions/artifacts, typed config, validation/diff, lifecycle operations, port allocations | Protocol implementation | `#1` config schema; `#4` typed model; `#13` validate/rollback |
| `users` | Client users, proxy credentials, profiles, policies, devices | Admin authentication | AUTH-03/05; `#12` single-password failure |
| `accounting` | Usage ingest/dedupe, quotas, expiry, reset windows, usage aggregates | Core counters | `#5` 1 s WAL; core `/traffic` non-clear polling design; `#1` non-idempotent clear |
| `subscriptions` | Subscription tokens/formats, headers, portal links | Proxy data plane | `#4` expiry bug; `#9` format/subscription breadth; `#11` client validation |
| `certificates` | Cert inventory, ACME issuance/renewal, self-signed generation, deployment state | Panel TLS middleware (uses service) | CORE-11/12/16; T6 |
| `network` | Firewall rule model, port pools, hopping/masquerade listener intents | Unrelated host rules | OPS-03; `#11` tagged rules; `#15`/`#18` NAT flush |
| `backups` | Backup manifests, encryption, verification, restore orchestration | DB engine internals | `#17` backup-key/transactional; `#3`/`#8` unencrypted restores |
| `monitoring` | Metric samples/rollups, health, alerts, diagnostics redaction | Log shipping vendor | OPS-04; `#2` probes; `#6` CVEs from untrusted data |
| `notifications` | Channels, event routing, templates, delivery retries, signed webhooks | Auth (Telegram never auth) | PANEL-13/14; `ANY-01`/`FL-01` |
| `jobs` | Durable job definitions/runs/schedules | Business handlers | PANEL-15; `#2` cron catalog; `#7` arq |
| `operations` | `OperationTask` lifecycle, leases, retries, rollback, per-node history | Module-specific business rules | `#17` plan/apply; `#13` rollback |
| `audit` | Append-only audit events, query, retention, integrity chaining | Application logs | T2/T4/T9 lessons; no audit gap for mutations |
| `api` | REST handlers, OpenAPI, authn middleware, problem-details mapping, rate limit | Business decisions | API-first; CLI/Web reuse |

## 4. Request and operation flows

### 4.1 Admin config change (both modes)
1. Admin sends `PUT /instances/{id}/config` with `If-Match` revision and CSRF (browser) or API key scope. Handler validates schema, calls `instances` service.
2. Service authorizes tenant/resource/action; builds new `ServerConfiguration` revision in `draft`; runs typed validation and records a validation result. Nothing is sent to the node yet.
3. `POST /instances/{id}/config/apply` creates `OperationTask(type=config.apply)` with idempotency key. Operations engine leases the task and enqueues an assignment to the target server's Agent (or hands it to the local adapter).
4. Agent pulls the task, verifies generation/deadline, asks helper to write a staged config (atomic temp + rename only in allowed path), runs the core binary's config check via helper/runner, snapshots current config, swaps, restarts unit, runs health probe.
5. Agent reports structured result. On success CP marks revision `active`, records diff/audit. On failure Agent automatically restores snapshot and restarts; CP marks task `failed_rolled_back` and raises an alert. Admin sees exact failure.
6. Idempotent retry: same task ID/parameters returns stored result; no duplicate apply.

### 4.2 User authentication and accounting
1. Core calls the **Agent-hosted local auth adapter** over loopback HTTPS (per-instance secret + valid local cert). The adapter authenticates the core request and forwards a decision request over the CP channel (Mode B mTLS) or local Unix socket (Mode A).
2. CP `accounting` service checks user status, credential (constant-time), expiry, cached/durable usage vs quota, device policy. Decision and signed policy snapshot (user + limits + TTL) are returned; adapter caches the snapshot.
3. Core calls Agent's local `/traffic` loopback endpoint periodically **without `clear=true`**; Agent computes cumulative deltas per user, stores them in a local WAL with sequence/event IDs, and ships batches to CP. CP dedupes and applies in a transaction; quota overruns trigger `kick` + disable as configured.
4. If CP is unreachable, adapter uses the last valid signed snapshot until TTL; existing sessions keep working; new sessions are denied when snapshot expired or user unknown (fail-closed). Usage continues to be recorded locally and reconciles later.
5. Agent calls `/kick` on loopback when directed. Online/session view derives from `/online` and `/dump/streams`, never exposed off-host.

### 4.3 Agent enrollment (Mode B)
1. Admin creates a one-time enrollment token for a server (hashed at rest, short TTL, tenant-bound). Token is delivered to the operator; no shared fleet secret exists.
2. Agent generates a private key locally (non-exportable where possible; otherwise 0600 file) and calls `POST /agent/v1/enroll` with token + CSR + agent version/capabilities over TLS (server certificate verified against bootstrap CA pin shipped in the installer or system trust).
3. CP validates token (single-use, unexpired, unused), requires tenant policy approval if configured, binds certificate to `server_id`, records `ServerCredential` fingerprint, returns short-lived client cert + CP trust bundle. Token is consumed atomically; replay fails.
4. Agent authenticates all subsequent calls with mTLS; rotates certificate before expiry (`POST /agent/v1/credentials/rotate`); CP can revoke at any time (`ServerCredential.revoked_at`), and revocation is checked on every request.

### 4.4 Standalone profile
- Installer sets up `h2mp-server`, `h2mp-agent`, `h2mp-helper`, a `hysteria` service user, directories and SQLite DB. Control Plane listens on loopback or public TLS; embedded SPA served by the same process.
- A single implicit `Server(kind=local)` and an Agent identity are created at install; Agent↔CP uses Unix socket. All services and API/CLI paths are identical to Mode B. No enrollment token or remote transport is involved.
- Optional `h2mp` CLI talks to local Unix socket/loopback API; uses the same application services through the API (preferred) or a local admin socket.

## 5. Operations engine design

| Concern | Design |
|---|---|
| Task model | `OperationTask`: `id`, `tenant_id`, `type`, `target_type/target_id`, `server_id`, `parameters` (validated JSON), `idempotency_key`, `status`, `attempt`, `max_attempts`, `lease_owner`, `lease_expires_at`, `deadline`, `preconditions` (config revision/hash), `result`, `error`, `rollback_of`, `created_by`, timestamps. |
| States | `queued → leased → dispatched → running → succeeded | failed | cancelled | rolling_back | rolled_back | failed_rollback`. Terminal states immutable. |
| Queue | DB table with lease claim (`UPDATE ... WHERE status=queued ...` / `FOR UPDATE SKIP LOCKED` on PostgreSQL); single leader per scheduler via DB lease; no external broker required. |
| Dispatch | Assignment row per server; Agent long-poll fetches pending assignment; at-least-once delivery; task ID + precondition hash dedupe on Agent; Agent stores result before acknowledging. |
| Retry | Classified errors: `transient` (network/lease/timeout — retry with exponential backoff + jitter up to max), `validation` (no retry), `permanent` (no retry), `rollback_required`. Never retry non-idempotent steps without recorded idempotency/step state. |
| Ordering | Per-target mutating tasks serialized via a target lock/queue; read-only/diagnostic tasks may run concurrently. Config apply/update/restore take exclusive target lock. |
| Timeouts/cancel | Dispatch deadline + server-side execution timeout + task expiry. Cancel best-effort if not yet started; running task cancel sets flag and Agent stops at safe checkpoint or rolls back. |
| Rollback | Every mutating task may include a pre-change snapshot (config revision, file manifest, DB backup, nftables snapshot). Rollback is itself an audited task linked to the original. If rollback fails, state `failed_rollback` and high-severity alert; operator recovery runbook. |
| Audit | Every transition writes `AuditEvent` (actor, task, before/after hashes, result, IP/request ID). Agent keeps local audit and syncs. |
| Offline queue | CP holds task in `queued`/`dispatched` until Agent returns or TTL expires. Agent caches pending desired state and executes local safeties (health, rollback) independent of CP. Expired tasks are not silently executed later: revalidated against current desired-state generation before apply. |

## 6. Consistency, versions and tenancy

- **Optimistic concurrency:** mutable resources carry `version` (and config revision `generation`); updates require `If-Match`/expected version, otherwise `409 Conflict`. Agent applies only the desired-state generation it fetched; stale results are rejected.
- **Desired state:** CP computes per-instance desired config; Agent reports observed state hash; dashboard shows drift (`desired != observed`). Reconciliation is explicit retry/operation, not silent overwrite of a failed apply.
- **DB access:** module repositories only; no cross-module writes; transactions for multi-table invariants (usage dedupe + aggregate increment; quota disable + audit; task state + audit). SQLite uses WAL, busy timeout and a single writer pattern; PostgreSQL uses standard transactions and row locks.
- **Tenancy:** `tenant_id` on every tenant-owned entity; composite unique constraints include tenant; cross-tenant FK references rejected in service layer and (where supported) composite constraints; optional PostgreSQL row-level security as defense-in-depth, but not a substitute for application authz. Standalone seeds one tenant.
- **Secrets:** envelope encryption at rest (see `security-architecture.md`); write-only APIs; redaction in logs/audit/diagnostics.
- **Versioning:** `/api/v1` and `/agent/v1`; agent protocol has explicit `protocol_version` and `capabilities`; CP rejects incompatible major versions with an actionable error; backward compatibility window defined in `api-specification.md` §10.

## 7. Failure domains

| Failure | Effect | Behavior |
|---|---|---|
| Hysteria instance crash | One instance stops | systemd restarts; Agent/CP report degraded; alerts; other instances unaffected |
| Agent crash | No new ops/accounting shipping for that server | Core keeps serving; systemd restarts Agent; buffered WAL resumes; ops stay queued |
| Helper unavailable | No privileged mutations | Reads/status still work; mutations fail closed; CP shows `helper_unavailable`; no fallback to root shell |
| Control Plane down (Mode B) | No admin/API/new ops; nodes continue | Agent keeps serving, uses cached policy/desired state, buffers usage, runs local health/rollback; reconnects with backoff and reconciles |
| Control Plane down (Mode A) | Admin UI/API unavailable; local core keeps serving | Same offline Agent behavior; local operator can use break-glass CLI over local socket for recovery (audited, requires OS root) |
| Database failure | CP unavailable | Backups/migrations/restore runbook; no partial writes; Agent unaffected |
| Network partition | Node isolated | Outbound reconnect; no inbound exposure; operations expire/revalidate; usage reconciles idempotently |
| Disk full | Agent/DB writes fail | Bounded buffers with alarms; fail closed for config writes; never truncate audit silently; diagnostics guidance |
| Clock skew | Timestamps/expiry wrong | CP stores UTC; Agent reports clock offset in heartbeat; short-lived certs/signatures tolerate bounded skew; expiry computed from authoritative CP time/cached TTL |

## 8. Component mandate by mode

| Component | Standalone | Centralized |
|---|---|---|
| `h2mp-server` (API, SPA, services, jobs, audit) | Mandatory | Mandatory |
| `h2mp-agent` | Mandatory, co-located via Unix socket | Mandatory on every node, mTLS |
| `h2mp-helper` | Mandatory local root helper | Mandatory on every node |
| `h2mp` CLI | Optional but installed | Optional locally; connects to CP or local agent |
| SQLite repository | Mandatory | Not used for CP (may be used by an Agent local cache) |
| PostgreSQL | Not required | Mandatory for CP |
| Local auth adapter/loopback proxy | Mandatory | Mandatory on nodes |
| Certificate service/ACME | Mandatory (self-signed/ACME) | Mandatory on CP + deployment via Agent |
| Metrics/alerts/notification | Mandatory local | Mandatory CP + agents |

## 9. Decision traceability

- Why not standalone monolith / CP-only / microservices: `architecture-alternatives.md` §6.
- Core/panel boundary: `analysis/core-vs-panel-capabilities.md` §4.
- Security controls per component: `security-architecture.md`.
- API/Agent contracts: `api-specification.md`, `agent-protocol.md`.
- Persistence choice rationale: `technology-evaluation.md`, `technology-decisions.md` (ADR-002, ADR-003).
- Deployment topologies and offline sequences: `deployment-modes.md`.
