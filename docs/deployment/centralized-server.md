# H2MP Centralized Deployment Guide (Mode B, M12)

Status: **M12 development implementation**. This guide describes the
centralized Control Plane (`h2mp-server`), PostgreSQL profile, outbound
mutually-authenticated Agent transport and multi-server management. It does
not authorize M13 hardening or a new production release.

## 1. Topology and trust boundaries

```text
Administrator ── HTTPS /api/v1 (TLS) ── Central h2mp-server + PostgreSQL
                                             ▲
                                             │ outbound mTLS HTTPS /agent/v1
                                             │ long-poll, heartbeat, usage, results
                   ┌─────────────────────────┴─────────────────────────┐
                   │                                                   │
              Node A: h2mp-agent                                 Node B: h2mp-agent
              h2mp-authd + helper + Core                          h2mp-authd + helper + Core
```

- The Control Plane is the same `h2mp-server` application and domain model as
  Mode A; there is no separate centralized product or duplicated business
  logic.
- Remote nodes initiate every Agent connection outbound over HTTPS. No inbound
  SSH, agent listener or port forward is required on a managed node for normal
  operations.
- Agent authentication is a per-node client certificate issued by a **separate
  Agent CA**. The Agent CA is distinct from the panel TLS certificate and from
  the authd/panel PKI. Its private key stays on the Control Plane host in a
  `0600` file under a `0700` directory; no private key is written to the
  database or returned by an API.
- The Agent protocol is the compiled, closed `/agent/v1` DTO/task contract.
  There is no arbitrary command, shell or path API. All host mutations still
  pass through the restricted typed `h2mp-helper` interface.
- Mode A SQLite standalone remains supported. Centralized Mode requires
  PostgreSQL as its production persistence profile; SQLite can be used only for
  small local/development tests of the same application service.

## 2. Central Control Plane with PostgreSQL

### 2.1 Database preparation

Create a least-privilege migration role and runtime role using the template
`implementation/internal/store/postgres/roles.sql`. Supply real credentials
from a secret manager or psql variables; do not put them in shell history,
project files or logs. Run migrations with the migration role, then apply the
runtime grants. The runtime role is DML-only and has `UPDATE`/`DELETE`/`TRUNCATE`
revoked on `audit_events`.

Use TLS for PostgreSQL when the database is network-separated (`sslmode=verify-full`
with a trusted CA). The DSN can contain credentials, so pass it to the server
through a root-only `0600` file:

```bash
sudo install -m 0600 -o root -g root /dev/null /etc/h2mp/postgres.dsn
# Write the DSN using your secret-management workflow, never print it.
sudo /usr/local/lib/h2mp/h2mp-server serve \
  --listen 127.0.0.1:8080 \
  --db-driver postgres \
  --postgres-dsn-file /etc/h2mp/postgres.dsn \
  --master-key /var/lib/h2mp/master.key
```

`--postgres-dsn-file` is read once at startup; the DSN is never accepted on
the command line, logged, or returned by health endpoints. A missing or
unreadable file, missing credentials, or an unreachable database fails startup
closed.

### 2.2 Master key and first-run bootstrap

The single master key (`/var/lib/h2mp/master.key`, `0600`) remains required for
envelope encryption of secrets and token hashing. Initialize PostgreSQL once
using the same bootstrap command, writing the one-time Owner credential only
to a root-only `0600` file or an explicit secret FD:

```bash
sudo /usr/local/lib/h2mp/h2mp-server bootstrap \
  --db-driver postgres \
  --postgres-dsn-file /etc/h2mp/postgres.dsn \
  --master-key /var/lib/h2mp/master.key \
  --secret-fd 3 3>/root/h2mp-first-run-secret
```

Bootstrap is idempotent/conflict-safe and refuses to overwrite an existing
installation. Delete `/root/h2mp-first-run-secret` after the first Owner login
and password change.

### 2.3 Schema migration

The forward-only migration chain is embedded and checksummed. M12 adds
`0010_m12_remote`, which records node revocation/decommission metadata and
Agent certificate rotation lineage. Existing migrations `0001`–`0009` are
unchanged. A schema newer than the binary is rejected; a failed migration rolls
back its DDL and ledger entry. M12 tests cover fresh/upgrade/rerun, checksum
tamper, newer-schema rejection and failed-migration rollback on PostgreSQL.

## 3. Remote Agent mTLS gateway

The remote Agent listener is a separate HTTPS listener on the Control Plane.
It requires a server TLS certificate/key (the same certificate used for panel
TLS is acceptable) plus an Agent CA directory:

```bash
sudo /usr/local/lib/h2mp/h2mp-server serve \
  --listen 127.0.0.1:8080 \
  --tls-cert /etc/h2mp/tls/panel.crt \
  --tls-key /etc/h2mp/tls/panel.key \
  --db-driver postgres --postgres-dsn-file /etc/h2mp/postgres.dsn \
  --agent-listen 0.0.0.0:8443 \
  --agent-ca-dir /var/lib/h2mp/agent-ca \
  --agent-cert-ttl 720h \
  --agent-rotation-overlap 24h
```

- `/agent/v1/enroll` is the only one-way-TLS (token-authenticated) endpoint.
  Every other `/agent/v1/*` request requires a valid client certificate signed
  by the Agent CA and checked against the database credential record on **each
  request** (revocation is immediate; there is no insecure fallback).
- The Agent CA private key is created on first use if the CA files are absent
  and persisted atomically as `agent-ca.key` (`0600`) beside `agent-ca.crt`.
  Back it up separately from the database; losing it requires re-enrollment.
- `--agent-cert-ttl` defaults to 30 days (maximum 90 days).
  `--agent-rotation-overlap` defaults to 24 hours and caps how long the old
  certificate remains usable after rotation.
- Enrollment tokens are CSPRNG (256-bit), shown once in the administration API
  response, stored only as a keyed hash and single-use with an explicit expiry
  (default 15 minutes, maximum 24 hours).
- Every authenticated request must include the canonical request headers
  (`X-H2MP-Agent-Id`, `X-H2MP-Request-Id`, `X-H2MP-Timestamp`), strict JSON,
  bounded body size and a timestamp within ±5 minutes. Mutating replay records
  are stored in the existing `idempotency_keys` table keyed by Agent and
  request ID with a 24-hour retention; a reused ID with a different request is
  rejected as `replay_conflict`.
- Poll concurrency is bounded per Agent (default 2), long-poll wait is capped
  at 25 seconds, and polling returns at most the configured bounded item count.
  Network failures/timeouts use Agent exponential backoff and are safe to retry
  because task delivery uses durable leases and idempotent result handling.

## 4. Remote Agent configuration and enrollment

On each Ubuntu 24.04 amd64 node, install the pinned binaries and hardened
helper/authd units from the verified release bundle (the same artifacts as
Mode A; the Core pin remains Hysteria 2 v2.14.1). Keep the helper socket
privilege boundary unchanged. A minimal remote Agent config is:

```json
{
  "mode": "remote",
  "control_plane_url": "https://cp.example.com:8443",
  "tls_ca_file": "/etc/h2mp-agent/cp-ca.pem",
  "tls_cert_file": "/etc/h2mp-agent/agent.crt",
  "tls_key_file": "/etc/h2mp-agent/agent.key",
  "enrollment_token_file": "/etc/h2mp-agent/enroll.token",
  "helper_socket": "/run/h2mp/helper.sock",
  "state_dir": "/var/lib/h2mp-agent",
  "request_timeout_s": 10,
  "helper_timeout_s": 10,
  "heartbeat_interval_s": 30,
  "poll_wait_s": 20,
  "max_backoff_s": 60,
  "log_level": "info",
  "authd_control_socket": "/run/h2mp-authd/control.sock",
  "authd_sync_interval_s": 15
}
```

`tls_ca_file` pins the Control Plane's server TLS CA/certificate. It is **not**
an insecure option and cannot be disabled. The Agent CA bundle returned during
enrollment is verified against the pinned TLS channel and checked for
structure; the Agent does not trust a CA supplied only by the network response.
The enrollment token file must be a regular non-symlink `0600` file. On first
`h2mp-agent serve`, if the client certificate file is absent, the Agent:
1. generates a new ECDSA P-256 key as `0600` before contacting the CP;
2. sends a CSR + one-time token to `POST /agent/v1/enroll` over TLS;
3. validates the returned certificate's public key and tenant/server/Agent
   binding;
4. writes the certificate atomically and removes the single-use token file.

The enrollment transaction consumes the token, creates the node's Agent
identity and stores the certificate metadata atomically. Duplicate/replayed,
expired, wrong-token or already-enrolled requests return the same generic
`invalid_enrollment` error without revealing which check failed. If an
enrollment response is lost after the CP commits, the node has no usable
private key/certificate; an operator must decommission/replace the node and
create a new one-time token (no plaintext token recovery exists).

### Certificate rotation and revocation

- `h2mp-agent rotate --config /etc/h2mp-agent/agent.json` submits a new CSR over
  the current mTLS identity and atomically replaces key/certificate after
  validation. The old certificate remains valid only until the configured
  overlap window or its previous expiry, whichever is earlier.
- Revoke a node from the CP with `h2mp server revoke --id <server-id>` or from
  the Servers & agents page. All enrollment/client credentials for the node are
  marked revoked in one transaction; the next request (including an in-flight
  poll result check) is rejected immediately. Revocation does not delete
  historical audit, accounting or operation records.
- `h2mp server remove --id <server-id> --yes` / `DELETE /api/v1/servers/{id}`
  decommissions a remote node and revokes credentials while retaining history.

## 5. Multi-server operations, accounting and authd

- Nodes have stable tenant-scoped identities (`servers.kind=remote`), one Agent
  binding (`server_agents`), and independently tracked login/credential state.
- An instance belongs to exactly one server. Instance operations enqueue tasks
  with that server ID; the operations engine claims only tasks for the
  authenticated Agent's server and rejects cross-server leases/results.
- Desired state, accounting targets and signed offline authd policy state are
  scoped by the authenticated Agent's server. An Agent cannot request another
  node's configuration, stats secret or users/policy snapshot.
- Accounting retains cumulative-counter semantics, unique event IDs and
  transactional dedupe. A node's usage is attributed to its own instance,
  user, Agent and tenant; duplicate/retried uploads return `duplicate` without
  double charging. Missing sequences/gaps remain explicit and fail closed per
  the M7 rules; `/traffic?clear=true` is never used.
- The remote Agent periodically pushes its node-scoped signed authd state to the
  local authd control socket when `authd_control_socket` is configured. The
  existing TTL, monotonic version, clock-skew and fail-closed snapshot checks
  are unchanged. Existing established sessions continue during a Control Plane
  outage; new sessions fail closed after snapshot TTL.

## 6. API and web panel

M12 adds the following real API routes (permission in parentheses):

- `GET /api/v1/servers` (`server:read`) — all local/remote nodes with honest
  connectivity status (stale remote heartbeat shown as `offline`, never online).
- `POST /api/v1/servers` (`server:write`) — create a pending remote node.
- `GET /api/v1/servers/{id}` / `/health` / `/agent` — node detail, health and
  Agent metadata (no private material).
- `POST /api/v1/servers/{id}/enrollment-tokens` (`enrollment:create`) — create a
  one-time token, returned once with `Cache-Control: no-store`.
- `POST /api/v1/servers/{id}/agent/revoke` (`server:write`) — immediate
  credential revocation.
- `DELETE /api/v1/servers/{id}` (`server:delete`) — decommission while
  preserving historical records.
- `GET /api/v1/servers/{id}/operations` (`server:read`) — per-node operation
  history.

The embedded SPA adds **Infrastructure → Servers & agents** with real API
calls for listing nodes, adding a remote node, generating a one-time enrollment
token, revoking credentials and decommissioning a node. UI actions remain
subject to the same service-layer RBAC checks as the API; unavailable/stale
nodes are not presented as healthy.

## 7. CLI examples

```bash
h2mp server list
h2mp server add --name eu-edge-1 --location EU --tags edge,eu
h2mp server token --id <server-id> --ttl-seconds 900
h2mp server health --id <server-id>
h2mp server operations --id <server-id>
h2mp server revoke --id <server-id> --reason compromised --yes
h2mp server remove --id <server-id> --reason retired --yes
```

The enrollment token is printed only by the creation response; never store it
in shell history or logs. Use the Agent config token file mode `0600`.

## 8. Backup and recovery

- **SQLite Mode A:** existing M11 encrypted backup/create/verify/preview/isolated
  restore remains supported.
- **PostgreSQL Mode B:** use PostgreSQL-native logical/physical backups
  (`pg_dump`/`pg_restore` or WAL/PITR tooling from your PostgreSQL distribution)
  with the DSN from a protected configuration file. Verify restores against a
  separate database/schema before cutover. In-app `h2mp backup` continues to
  support SQLite only; automated PostgreSQL PITR and remote node backup wave
  orchestration are **not implemented/verified in M12** and remain documented
  gaps for M13 hardening.

## 9. Troubleshooting

| Symptom | Check |
|---|---|
| `invalid_enrollment` | Token expired/used/wrong token, server already enrolled/revoked, CSR invalid, or node not created as `remote`. Errors are intentionally generic. |
| TLS handshake fails on Agent | `tls_ca_file` must trust the CP server certificate; CP certificate must cover the `control_plane_url` hostname; do not disable verification. |
| `certificate_revoked` / `server_revoked` | Node/credential revoked in CP; data plane continues with last state until operator recovery. Re-enrollment needs a new server/token workflow. |
| `offline` despite process running | Stale heartbeat (default freshness bound 90 s) or clock skew; inspect node journal and CP server time. |
| `too_many_polls` | More than configured concurrent long-polls for one Agent; check duplicate agent processes or proxy retry loops. |
| PostgreSQL startup failure | DSN file mode/readability, TLS `sslmode`, role grants, migration role vs runtime role. |
| Desired state/accounting targets empty | Instance is not bound to the authenticated Agent's server or has no active configuration; check server/instance IDs. |

## 10. Differences from Mode A and current limitations

| Topic | Mode A | Mode B (M12) |
|---|---|---|
| Database | SQLite | PostgreSQL production profile (SQLite for local tests) |
| Agent transport | Local Unix socket + SO_PEERCRED | Outbound HTTPS + per-Agent mTLS + long-poll |
| Enrollment | Implicit local identity | One-time hashed token + CSR + Agent CA |
| Nodes | One local server | Multiple tenant-scoped remote nodes |
| Operations | Local Agent | Server-scoped delivery, leases, idempotent results |
| Authd state | CP local control socket | Node-scoped signed state fetched over mTLS and pushed by Agent |
| Panel | Loopback HTTP + SSH tunnel | Same admin listener; keep loopback/approved TLS design |

Not implemented or not claimed in M12: active-active CP HA, Agent-only signed
installer lifecycle, remote node backup/update wave orchestration, in-app
PostgreSQL backup/PITR, full MCPR/pen-test/scale/chaos matrix, and M13 hardening
or release ceremony. M11.1 full WSL retest remains deferred by owner decision.
