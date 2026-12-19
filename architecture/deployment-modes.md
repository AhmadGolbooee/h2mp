# Phase 3 — Deployment Modes

- Both modes are profiles of the same artifacts: `h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp` CLI, official Hysteria core, and the web assets embedded in `h2mp-server`.
- Nothing in this document has been deployed. Ports/paths are design conventions for later implementation and must be confirmed against the chosen OS packaging.

## 1. Mode A — Standalone (single server, no external controller)

### 1.1 Topology

```text
                         Internet / operator network
                                    │
                    ┌───────────────┴────────────────┐
                    │  https://panel.example:443     │
                    │  (or private interface + TLS)  │
                    ▼                                ▼
        ┌─────────────────────────────┐   Hysteria clients :443/udp (+ hopping range)
        │  h2mp-server (unprivileged) │            │
        │  REST /api/v1 · SPA · jobs  │            │
        │  SQLite WAL (0700 dir)      │            │
        └──────────────┬──────────────┘            │
                       │ Unix socket (/run/h2mp/)  │
                       ▼                           │
        ┌─────────────────────────────┐            │
        │  h2mp-agent (unprivileged)  │            │
        │  desired-state cache · WAL  │            │
        │  local auth adapter (loopb.)│◀─ loopback HTTPS/HTTP ─┐
        └──────────────┬──────────────┘                         │
                       │ Unix socket (typed RPC)                │
                       ▼                                        │
        ┌─────────────────────────────┐                         │
        │  h2mp-helper (root, hardened)│                        │
        │  systemd · files · nftables │                         │
        └──────────────┬──────────────┘                         │
                       │ manages                                │
                       ▼                                        │
        ┌───────────────────────────────────────────────┐       │
        │  Hysteria 2 core instance(s) (hysteria user)  │───────┘
        │  systemd units · config/certs · loopback stats │
        └───────────────────────────────────────────────┘
```

### 1.2 Installation layout (planned conventions)

| Path | Owner/mode | Content |
|---|---|---|
| `/usr/local/bin/h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp` | root:root 0755 | Static Go binaries (or distro package paths) |
| `/etc/h2mp/server.yaml` | root:h2mp 0640 | CP listen/TLS, DB path, feature profile, no plaintext secrets where file references/sops/systemd credentials used |
| `/etc/h2mp/agent.yaml` | root:h2mp-agent 0640 | Local socket path, CP URL/socket, cache paths |
| `/etc/h2mp/instances/<id>/config.yaml` | root:hysteria 0640 | Hysteria config, validated |
| `/etc/h2mp/instances/<id>/tls/` | hysteria:hysteria 0700; key 0600 | Server cert/key, ECH keys |
| `/var/lib/h2mp/` | h2mp:h2mp 0700 | SQLite DB (`h2mp.db`), WAL/SHM, master key file (0600, or systemd credential), ACME accounts, migration backups |
| `/var/lib/h2mp-agent/` | h2mp-agent:h2mp-agent 0700 | Cache, usage WAL, local audit, staging |
| `/run/h2mp/` | root:h2mp-agent 0750 | Unix sockets: `agent.sock`, `helper.sock`, `control.sock` (break-glass) |
| `/var/log/h2mp/` + journald | restricted | Structured logs; audit in DB (optional hash-archive) |
| systemd units | root:root 0644 | `h2mp-server.service`, `h2mp-agent.service`, `h2mp-helper.service`, `hysteria@<id>.service` (or generated unit) |
| `/etc/h2mp/backups/` or configured remote | h2mp 0700 | Encrypted backups (if local retention) |

### 1.3 Network exposure

| Port | Protocol | Bind | Purpose | Must be reachable |
|---|---|---|---|---|
| 443/tcp (or configured) | HTTPS | public/private | Panel/API (+ ACME HTTP-01 redirect if used) | Admin network (restrict by firewall/VPN where possible) |
| Core listener (e.g. 443/udp or custom) | QUIC/UDP | public | Hysteria proxy | Clients |
| Port-hop range (if enabled) | UDP | public | Port hopping | Clients |
| Masquerade listeners (if enabled) | TCP | public | Decoy | Depends on mode |
| Agent/helper/local adapter/stats | Unix / loopback only | never public | Internal control | Never externally reachable |

### 1.4 Bootstrap sequence (Mode A)
1. Operator verifies and runs the signed installer (`OPS-01`) or package. Installer verifies signature/hash, checks distro/architecture, creates service users/directories, installs hardened units and binaries, does **not** start an exposed admin listener without TLS.
2. Installer or `h2mp init` initializes SQLite via migrations, generates master encryption key, local Agent/helper identities, default tenant, local `Server`, and a one-time admin bootstrap credential printed only to TTY. Admin must change password and enroll TOTP at first login (TOTP recommended; policy may enforce).
3. Operator configures panel TLS: ACME HTTP-01/DNS-01 (P1) or uploads a trusted cert via local bootstrap/CLI; public HTTP only redirects to HTTPS (except ACME challenge).
4. Operator adds a domain/cert or self-signed cert (SAN + pin), creates a Hysteria instance, validates/applies config; Agent asks helper to place files/stage, applies the candidate with startup validation (pinned core has no `hysteria check` command — Phase 4 WP2; platform schema + staged startup gate + rollback), starts unit, verifies loopback stats/auth adapter.
5. Operator creates users/access profiles/subscriptions; client configs use pin/valid CA and never `insecure=1`.
6. Optional: firewall baseline, port hopping range, backup schedule, alerts, update channel.

### 1.5 Standalone failure behaviour
- CP down: panel/API unavailable; Hysteria instances and local Agent continue serving; existing sessions continue; local auth cache valid until TTL.
- Agent down: core continues; no auth callback decisions for new connections if adapter is in Agent → **availability risk**: core auth callback failure semantics must be verified in Phase 4/source; design should keep adapter as a tiny independent subprocess or ensure agent systemd restart is immediate and adapter cache is file-backed. Mitigation: adapter runs as a separate lightweight process/unit (`h2mp-authd`) sharing signed cache, not tied to the main Agent event loop, so Agent crash/upgrade does not interrupt auth. (Update to component view: auth adapter is its own small unit; see §4.)
- Helper down: config/firewall/cert changes fail; reads and existing core continue.
- Host failure: restore from encrypted backup onto clean host (`PANEL-11`); recovery key from separate custody.
- Break-glass: local root CLI over restricted control socket; audited and alerts sent when CP returns.

## 2. Mode B — Centralized multi-server

### 2.1 Topology

```text
                       Operators / Automation (HTTPS / API keys)
                                     │
                                     ▼
                 ┌──────────────────────────────────────────────┐
                 │  Central Control Plane (h2mp-server)         │
                 │  TLS · SPA · /api/v1 · /agent/v1             │
                 │  PostgreSQL (primary; backup/standby)        │
                 │  jobs/operations · accounting · audit        │
                 │  metrics/alerts/notifications · cert service │
                 └───────────────┬──────────────────────────────┘
                                 │  outbound mTLS HTTPS (443/tcp)
                                 │  long-poll channel + heartbeat + usage
        ┌────────────────────────┼─────────────────────────┐
        ▼                        ▼                         ▼
┌──────────────────┐    ┌──────────────────┐      ┌──────────────────┐
│ Node 1 (EU)      │    │ Node 2 (US)      │      │ Node N (edge)    │
│ h2mp-agent       │    │ h2mp-agent       │      │ h2mp-agent       │
│ local authd/cache│    │ local authd/cache│      │ local authd/cache│
│ h2mp-helper      │    │ h2mp-helper      │      │ h2mp-helper      │
│ Hysteria inst. A │    │ Hysteria inst. B │      │ Hysteria inst. C │
│ Hysteria inst. B │    │ Hysteria inst. C │      │ ...              │
│ local WAL/metrics│    │ local WAL/metrics│      │ local WAL/metrics│
└──────────────────┘    └──────────────────┘      └──────────────────┘
        ▲                        ▲                         ▲
        └──────────── Hysteria clients (QUIC/UDP) ────────┘
```

### 2.2 Control Plane deployment

- **Processes:** `h2mp-server` (API/SPA/services/worker pool). For baseline, one active instance with a worker pool; DB backups and restore runbook. Horizontal scaling/HA is a post-MCPR decision (`open-questions.md`), but design avoids in-process-only state except caches: jobs/tasks/sessions/idempotency in DB; leases prevent duplicate job execution; optional multiple server replicas can share PostgreSQL if later enabled (sticky sessions not required if session tokens are DB-backed).
- **PostgreSQL:** separate least-privilege role; TLS to DB where network-separated; backups encrypted; migrations via a single migration runner/lease.
- **TLS:** public ACME/operator certificate; HSTS; restricted admin access via firewall/VPN/allowlist policy (configurable).
- **Agent gateway:** `/agent/v1/*` authenticated by per-agent client certificates; no agent enrollment without a valid one-time token; certificate revocation checked.
- **Egress from CP:** webhooks, ACME DNS APIs, notification providers, optional S3; SSRF-protected/allowlisted.
- **No inbound ports on nodes required** except Hysteria client listeners and optional masquerade. Firewall can restrict SSH entirely after install (SSH is not part of product operation).

### 2.3 Node layout and Agent lifecycle

- Node install via signed Agent-only installer: creates `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, service users/directories; accepts enrollment token + CP URL; generates key locally; enrollment returns client cert; stores under `/var/lib/h2mp-agent/` 0600; systemd enabled.
- Agent heartbeat (e.g., every 15–30 s configurable) includes: agent ID/version, protocol version, capabilities, clock offset, load/disk, unit summary, desired/observed generation hashes, last successful backup, buffer depth.
- Command channel: outbound HTTPS long-poll (`POST /agent/v1/channel/poll`, hold up to ~25–30 s) returns pending assignments/heartbeat policy; if blocked by a proxy, fall back to short polling with backoff. CP records last seen; node considered `offline` after configurable missed-heartbeat threshold, `degraded` for warnings.
- Enrollment rotation: Agent rotates client certificate before expiry using mTLS; old cert overlap window; revocation immediate on decommission/compromise via DB check + CRL/OCSP-like short-lived cert strategy (short-lived certs recommended, e.g. 7–30 days; details in security doc).

### 2.4 Multi-instance per server
- A server can host multiple `HysteriaInstance` records, each with unique unit name, config directory, port/listener allocation, auth adapter loopback port, stats secret and systemd unit. Port allocations prevented from overlapping on the same server (TCP masquerade/panel, UDP core, hopping ranges, loopback ports).
- Resource capacity checks (`PortAllocation` uniqueness, memory/disk warnings) happen before apply; no automatic overcommit.

### 2.5 Offline and reconnection behavior (normative)

State machine per Agent:

```text
CONNECTED ──(missed heartbeat / channel error)──▶ DISCONNECTED (backoff+jitter)
    ▲                                                │
    │                                                ├─ core keeps serving; cache TTL valid
    │                                                ├─ usage buffered to WAL (bounded, oldest-first)
    │                                                ├─ local safeties: health, rollback, disk, cert expiry warning
    │                                                └─ operations requiring CP wait; local config unchanged
    └────── reconnect: mTLS hello + heartbeat + pending results + usage batches ──▶ RECONCILING
                                                                                   │
                                                                                   ▼
                                                                              CONNECTED
```

Rules:
1. **Data plane independence:** systemd units for Hysteria do not require Agent/CP. Agent failure must not stop instances.
2. **Auth during offline:** local authd verifies against last signed policy snapshot valid until `snapshot_expires_at`; after expiry, new sessions fail closed. Existing established sessions are not terminated solely because CP is unreachable (unless local quota/keyick rule requires). Policy snapshot TTL and offline grace are configurable by admin policy; defaults documented in security doc.
3. **Quota during offline:** local accounting continues from loopback stats; quotas enforced against last known usage + local deltas where policy allows; if authoritative usage is stale beyond accepted bound, new sessions denied per policy; never grant unlimited usage silently.
4. **Usage reconciliation:** every delta carries `event_id` (agent UUID + monotonic sequence) and period metadata; CP dedupes by `(agent_id, sequence)`/event ID; counters reset detection prevents negative deltas. If Agent buffer overflows, it records a gap event; CP raises an accounting-gap alert; it does not fabricate usage.
5. **Pending operations:** CP keeps assignments queued; on reconnect Agent revalidates task precondition (desired generation/hash, expiry, task not superseded) before execution. Expired/superseded tasks are returned as `failed_precondition` rather than applied late. CP can cancel.
6. **Desired state:** Agent keeps last applied desired state; if CP pushes a new generation while an old task result is pending, Agent reports both observed/desired and refuses stale apply.
7. **Local recovery:** on failed config apply/start, Agent auto-rolls back to snapshot and restarts; if rollback fails, unit marked degraded, local alarm, and recovery bundle available; operator can use local console CLI in break-glass mode.
8. **Backups offline:** scheduled local backup can run using cached policy; remote upload queues until reconnect.
9. **Clock:** CP returns server time in responses; Agent computes offset; Cert/ACME and signature checks tolerate bounded skew; alerts on large drift.

### 2.6 Coordinated updates and backups
- Update plan creates per-server tasks grouped into waves (canary → percentage → rest). CP waits for health gate after each wave; failure pauses/rolls back wave; operators can abort. Artifacts distributed as signed manifests; agents verify independently.
- Backups: CP orchestrates Agent to produce encrypted backup on node; CP stores metadata and optionally copies encrypted archive to central/S3; restore previews schema/version/impact on target node; Agent stages and applies transactionally with pre-restore backup.

### 2.7 Scalability model (qualitative)
- Control Plane state is in PostgreSQL; Agent channel is stateless HTTP long-poll (can be served by multiple replicas later if session/auth uses DB/stateless tokens; no in-memory session affinity required).
- Each Agent only handles its host's instances; node count scales by adding agents; CP request load scales with heartbeats + long-polls + usage batches (batched, compressed optional) + UI/API. Capacity numbers are an open question to benchmark in later phases.
- Standalone SQLite is single-host with one writer; suitable for single-server scope; no attempt to share SQLite across nodes.

## 3. Ports, firewall and TLS policy by mode

| Concern | Mode A | Mode B |
|---|---|---|
| Admin API/UI | TLS 1.2+ on public/private listener; HTTP→HTTPS redirect; optional local loopback bootstrap | TLS 1.2+ public endpoint; restrict by ACL/VPN/allowlist; HSTS |
| Agent control | Unix socket only | Outbound 443/tcp mTLS to CP; no inbound listener |
| Helper | Unix socket only | Unix socket only |
| Local authd | Loopback HTTPS only | Loopback HTTPS only |
| Core stats | Loopback HTTP with per-instance secret | Loopback HTTP with per-instance secret |
| Hysteria | UDP listener(s)+hopping range | UDP listener(s)+hopping range |
| Firewall management | Dedicated `inet h2mp` table; never flush global chains | Same on each node |
| ACME HTTP-01 | Port 80 redirect/challenge only when enabled | CP or node as designed; challenge traffic minimal |
| Clock sync | NTP required; drift warning | NTP required on CP and nodes; skew surfaced |

## 4. Component correction: local auth adapter as `h2mp-authd`

During deployment analysis it became clear the local authentication adapter must survive an Agent restart/upgrade and must not depend on the Agent's management event loop. The recommended deployment therefore runs it as a **separate small, unprivileged unit `h2mp-authd`** per node (one process serving all local instances, or one per instance—implementation choice), sharing the signed policy cache directory with the Agent and exposing loopback HTTPS only. It is still part of the same codebase (`cmd/h2mp-authd` or subcommand mode) and uses the same application/domain rules via the Agent channel or a local decision cache. In Mode B it may call the CP directly over mTLS for live decisions if the Agent is down, with the same fail-closed cache fallback; in Mode A it calls the local CP socket or cache. This avoids the failure mode where a crashed management Agent causes new user authentication to fail. `system-components.md` §8 treats it as an Agent subsystem; the deployment unit is independent. This is a design refinement recorded in `open-questions.md` for confirmation in implementation planning.
