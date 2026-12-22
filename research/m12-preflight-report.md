# H2MP M12 Preflight Assessment

Date: 2026-12-22
Baseline: `1.0.0-m11.1` working tree based on master `a20da9f53c680c6b41103e1c58a0f4e4a69bc230`
(previous release tag `v1.0.0-m11.1` at `f8c01fe07818fab9eb8750fe71c150df2e599373`).
Scope: Centralized Deployment Mode (Mode B), remote Agents, PostgreSQL,
multi-server management. M13 is not authorized.

## 1. Repository and baseline state

- Branch: `master`; clean published working tree before M12 work (the
  untracked M11/VPS evidence from the prior milestone was already committed in
  `a20da9f` except for local temporary tooling outside the repository).
- Existing tags: `v1.0.0-m11` and `v1.0.0-m11.1` are preserved and were not
  moved.
- `research/vps-installation-report.md` and `research/vps-evidence/` are the
  retained M11.1 production VPS evidence. M12 does not modify that VPS.
- The owner explicitly deferred the full M11.1 WSL harness rerun. No M11.1
  deferred claim is made in this milestone; only targeted regression and M12
  verification are executed.
- Repository constraints: Go 1.26+ (toolchain 1.27.3), static Linux/amd64
  builds, no unapproved dependencies, no `os/exec` outside `internal/helper`,
  and restricted network imports. New M12 remote code is placed in
  `internal/agentremote/` and `internal/agent/`; the static import policy was
  extended only for those packages.

## 2. Current M11.1 source and release consistency

- Master contains the M11.1 Agent helper-idle fix (`f8c01fe`) and the published
  VPS verification/documentation commit (`a20da9f`).
- M11.1 release assets were published and verified; M12 changes are development
  changes only and no new production release is published by this milestone.
- Existing Mode A standalone code paths, migrations `0001`–`0009`, systemd
  units, helper protocol and the official Hysteria 2 v2.14.1 Core pin remain
  unchanged except for additive M12 migration `0010`.

## 3–5. Persistence and schema findings

- SQLite adapter and PostgreSQL adapter both exist and implement the shared
  `store.Store` contract (`internal/store/store.go`); PostgreSQL uses pgx/v5
  stdlib and is initialized through `postgres.Open(dsn, options)`.
- Existing migration registry is embedded and checksummed with dual-dialect
  parity validation (`internal/store/migrations/`), current schema version `9`.
- Existing schema already includes `servers` (`kind local|remote`, status
  lifecycle, last_seen), `server_agents` (one per server), and
  `server_credentials` (enrollment token hash, client certificate metadata,
  revocation) from M1. It does not include lifecycle revocation/decommission
  timestamps or rotation lineage; migration `0010_m12_remote` adds these
  nullable columns and indexes.
- PostgreSQL test infrastructure is available through portable PostgreSQL
  16.2 under WSL, and existing contract tests run both engines. PostgreSQL
  production role template (`internal/store/postgres/roles.sql`) was present
  but had only commented grants; M12 completes executable least-privilege
  grants, audit append-only revoke and default privileges.

## 6–7. Agent implementation and local communication

- `h2mp-agent` has a strict JSON config, durable journal/audit/cache state,
  helper RPC client, desired-state cache, accounting WAL and core/firewall task
  handlers. `internal/agent/client.go` implements the canonical Mode A
  `/agent/v1` protocol over a Unix socket.
- `internal/agentgw` is the Mode A CP adapter with `SO_PEERCRED`, strict JSON,
  request ID/timestamp/replay validation, bounded polls and usage/desired-state
  providers. Its comments correctly marked remote mTLS enrollment and transport
  as unimplemented.
- The M4/M5/M7 operations engine already supports leases, acknowledgements,
  results, retries, duplicate detection and journal-based crash recovery, but
  its task claim query was tenant-global and did not filter by server/Agent.
  This was an implementation risk for multi-server isolation and was fixed with
  server-scoped claim/lookup checks.

## 8. PKI, certificates and cryptographic utilities

- `internal/crypto` provides master-key derivation, keyed token hashes,
  CSPRNG tokens, Argon2id, TOTP and envelope encryption.
- `internal/authd` has its own local CA/listener PKI and signed offline
  snapshots, but there was no separate Agent client-certificate CA, CSR
  issuance/rotation/revocation store or mTLS gateway. These are implemented in
  M12 as `internal/agentremote/pki.go` and the Agent remote client.
- Agent identity is stored in `server_agents`; enrollment token hashes use the
  existing keyed token pepper; private keys are generated and stored locally as
  `0600`, never sent to the CP.

## 9–10. Operations, accounting and authorization foundations

- Operations `Enqueue/Poll/Ack/ReportResult` idempotency, lease and retry
  semantics are reusable unchanged with a remote identity; M12 adds mTLS identity
  and server-scoped claiming/isolation.
- Accounting already has cumulative-counter deltas, WAL/gap markers, event
  uniqueness by `(agent_id, agent_sequence)`/`event_id`, transactional dedupe
  and quota evaluation. Existing target construction and authd state building
  were local-server scoped only; M12 adds `BuildAccountingTargetsForAgent` and
  `BuildAuthdStateForServer` so an Agent can only receive its own node's data.
- `h2mp-authd` signed snapshot verification, TTL/monotonic clock guards and
  fail-closed behavior are reused. Remote Agent sync pushes only the node-scoped
  CP state to the local authd control socket; the standalone CP coordinator is
  bypassed for remote instances.

## 11. API and frontend capabilities

- Existing API has identity/RBAC/audit, operations, local servers/agents,
  instances, users, subscriptions, accounting, monitoring, certificates,
  firewall, ports, hopping, backups and settings. Existing server endpoints
  were read-only local views; M8 explicitly deferred remote server add.
- Existing SPA has an embedded Vue 3 app and infrastructure pages, but no
  server/Agent management page; M12 adds `ServersView.vue` backed by real
  `/api/v1/servers` endpoints and one-time enrollment token display.

## 12–14. M12 acceptance criteria, gates and test infrastructure

- M12 requirements in `architecture/implementation/milestone-plan.md` cover
  C08 enrollment/identity, C09 remote mTLS transport, C07 remote Agent mode,
  C05 PostgreSQL production adapter/packaging, C06 multi-server management,
  C15 node lifecycle/decommission, remote backup/update/installer and
  C19/C20/C21 API/CLI/UI.
- M12 primary gates: `G-B10`, `G-B11`, `G-B12`, `G-C06`, `G-C08` (complete
  dual-dialect schema), `G-C14` (offline/reconnect reconciliation).
- Existing Go tests, SQLite/PostgreSQL contract suites, portable PostgreSQL
  16.2 WSL harness, Linux cross-compiled test support and embedded SPA
  Playwright/Vitest tooling are available. The M11.1 VPS is not used for M12
  testing.

## Classification

### Hard blockers

- None. No unresolved architectural/product decision prevents the M12
  centralized core implementation.

### Implementation risks (addressed or tracked)

1. **Multi-server task isolation:** global task claim could dispatch a task to
   the wrong Agent. Fixed with `ClaimForServer`, server binding checks and
   server-scoped desired-state/accounting/authd providers.
2. **Enrollment interruption/replay:** one-time token consumption, Agent
   creation and certificate metadata must be atomic. Implemented in a single
   store transaction with generic invalid-enrollment errors; failed CSR/token
   checks create no state. A lost enrollment response requires operational
   decommission/re-enrollment (no plaintext token recovery).
3. **Agent-only installer and remote backup/update lifecycle:** existing
   signed installer is Mode A/full-bundle oriented; M12 documents the
   Agent-only configuration and manual signed-bundle installation path but does
   not claim a production Agent-only signed installer or remote backup/update
   wave orchestration as verified.
4. **PostgreSQL backup tooling:** production PostgreSQL backup/PITR requires
   external PostgreSQL client tooling (`pg_dump`/`pg_restore`/WAL archiving) in
   the target environment; in-app backup remains SQLite-only. This is tracked
   as NOT VERIFIED/BLOCKED for the local harness and documented for M12/M13.
5. **M12 P2/P3 acceptance backlog:** CORE-08/09/13/14, AUTH-05 HWID,
   PANEL-07 portal, PANEL-13 Telegram, PANEL-17 locale expansion, PANEL-18
   legacy import and OPS-05 container images are not required for the
   centralized Mode B baseline delivered here and remain deferred/not verified;
   no mock-only implementation is claimed.

### Accepted limitations (approved architecture)

- Single active Control Plane; no active-active HA in baseline (`G-E10`).
- PostgreSQL PITR and full multi-node DR drills remain later hardening scope;
  baseline PostgreSQL backup/recovery runbook uses external logical dumps.
- Long-poll over HTTPS with short-poll fallback is the approved baseline; no
  broker or WebSocket transport is added (`G-E07`).
- Mode A SQLite standalone remains supported and unchanged; PostgreSQL is the
  centralized profile.

## Conclusion

Preflight is complete. No owner decision is required. Implementation proceeds
within M12 only; M13 remains unauthorized.
