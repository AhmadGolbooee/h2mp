# H2MP Centralized Deployment Guide (Mode B)

**Current release candidate:** `1.0.0-m13.2` (local, not published; signed with
a disposable campaign key). This guide describes the centralized Control Plane
(`h2mp-server`), PostgreSQL profile, outbound mutually-authenticated Agent
transport and multi-server management. For the simplest installation, use the
guided installer from the root [`README.md`](../../README.md):

- Control Plane host: `h2mp-wizard install --profile control-plane ...` installs
  a genuine **panel-only** host (no local `h2mp-agent` binary/config/unit, no
  Hysteria core or `h2mp-instance@.service`) and wires the remote Agent gateway
  on port 8443 plus panel TLS via Cloudflare DNS-01.
- Remote node: extract the signed **agent** bundle and run
  `h2mp-wizard enroll --node-side ...` after creating a one-time enrollment
  token with `h2mp-wizard enroll` on the Control Plane.

The manual instructions below remain valid for advanced customization. Real
Cloudflare DNS-01 and Let's Encrypt **staging** issuance were verified on
disposable Ubuntu 24.04 WSL VMs; Let's Encrypt production issuance, real
firewall apply via the wizard stage and a full VPN client data-plane handshake
are NOT VERIFIED (see `implementation/docs/known-limitations.md`).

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

Create a least-privilege migration role and runtime role using the idempotent
template `implementation/internal/store/postgres/roles.sql`. Supply real
credentials from a secret manager or psql variables; do not put them in shell
history, project files or logs. Run the template once before migrations to
create the roles, run migrations/bootstrap with the migration role, then run
the template again to apply runtime grants to the migrated tables. The runtime
role is DML-only and has `UPDATE`/`DELETE`/`TRUNCATE` revoked on `audit_events`.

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

- The guided installer writes `--agent-listen 0.0.0.0:8443` and
  `--agent-ca-dir /var/lib/h2mp/agent-ca` into `/etc/h2mp/server-flags.env`
  and verifies the gateway listener. The manual `serve` invocation below is
  for custom PostgreSQL/reverse-proxy deployments.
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
  Heartbeats default to 15 seconds with a 90-second stale/offline threshold.
  Network failures/timeouts use Agent exponential backoff and are safe to retry
  because task delivery uses durable leases and idempotent result handling.
- If a proxy/load balancer terminates or times out a long poll, the Agent treats
  the interruption as transient, enters **short-poll fallback** (`wait_seconds=0`)
  with exponential backoff while continuing heartbeats, and restores the
  configured long-poll wait after a successful poll. This is covered by the
  M12 proxy-fallback integration test.

## 4. Remote Agent configuration and enrollment

On each supported Linux amd64 node (Ubuntu 22.04/24.04, Debian 12+,
RHEL-family 9; systemd + `nftables` installed), use the separate signed
**Agent-only** release artifact `h2mp-agent-<version>-linux-amd64`
(`channel=agent`) built with `scripts/release-build.ps1 -Channel agent` /
`H2MP_RELEASE_CHANNEL=agent`. It contains `h2mp`, `h2mp-agent`, `h2mp-helper`,
`h2mp-authd`, `h2mp-wizard`, the pinned Core v2.14.1 and the
Agent/helper/authd/instance units; it never contains `h2mp-server` or its unit.

Recommended guided enrollment (self-bootstraps the verified helper from the
agent bundle):

```bash
sudo apt-get update && sudo apt-get install -y nftables
tar -xzf h2mp-agent-<version>-linux-amd64.tar.gz
cd h2mp-agent-<version>-linux-amd64
# Put the one-time token in a 0600 file and the CP certificate chain in /root/h2mp-cp-ca.pem.
sudo ./bin/h2mp-wizard enroll --node-side \
  --bundle "$PWD" \
  --public-key /path/to/trusted-release.pub \
  --control-plane https://cp.example.com:8443 \
  --cp-ca-file /root/h2mp-cp-ca.pem \
  --enrollment-token-file /root/enrollment-token
rm -f /root/enrollment-token
sudo /usr/local/lib/h2mp/h2mp-helper doctor --mode agent
```

Manual helper install as root (without placing the enrollment token in argv or
logs):

```bash
sudo /path/to/h2mp-agent-<version>-linux-amd64/bin/h2mp-helper install \
  --mode agent --bundle /path/to/h2mp-agent-<version>-linux-amd64 \
  --public-key /path/to/trusted-release.pub \
  --control-plane-url https://cp.example.com:8443 \
  --cp-ca-file /path/to/cp-ca.pem \
  --enrollment-token-file /root/h2mp-enroll.token --json
# optional --enrollment-token-fd 3 3</root/h2mp-enroll.token
```

The installer verifies the signed manifest, hashes, pinned Core and Agent-only
layout before mutation; it refuses standalone/mixed bundles, existing
`h2mp-server` assets, insecure token/CA inputs and downgrades. It writes
`/etc/h2mp/agent.json` (0600 `h2mp-agent`), the pinned CP CA
`/etc/h2mp/agent-cp-ca.pem`, and places the one-time token, TLS certificate and
private key under `/var/lib/h2mp-agent/` (`0700` state, `tls/` `0700`, key
`0600`) so the hardened systemd unit can rotate/delete them. Upgrade uses
`h2mp-helper upgrade --mode agent --bundle ... --public-key ...` with a
pre-upgrade snapshot; rollback uses `--mode agent --rollback --snapshot-dir
... --confirm`; status is `h2mp-helper status --mode agent --json`; uninstall
uses `h2mp-helper uninstall --mode agent` (config/data preserved unless
explicit purge). The helper socket privilege boundary and pinned Core remain
unchanged.

A minimal remote Agent config is:

```json
{
  "mode": "remote",
  "control_plane_url": "https://cp.example.com:8443",
  "tls_ca_file": "/etc/h2mp/agent-cp-ca.pem",
  "tls_cert_file": "/var/lib/h2mp-agent/tls/agent.crt",
  "tls_key_file": "/var/lib/h2mp-agent/tls/agent.key",
  "enrollment_token_file": "/var/lib/h2mp-agent/enroll.token",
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

## 8. Remote node backup/restore and signed updates

- **Node backup:** `POST /api/v1/servers/{id}/backups` or
  `h2mp backup create-remote --server-id <id>` queues a typed
  `backup.node.create` task. The Agent fetches its per-backup key over mTLS,
  the Helper snapshots fixed node config/state files into an encrypted
  `h2mp-nodebackup-v1` archive under helper state (`0600`), and the CP records
  metadata only after the target result is verified. Keys are stored wrapped
  with the master key, never in task parameters/logs.
- **Node restore:** `POST /api/v1/backups/{id}/restore-remote` with
  `{"confirmation":"RESTORE <backup-id>"}` or `h2mp backup restore-remote --id
  <id> --confirm "RESTORE <id>"` queues a target-side restore. The Helper
  verifies the archive/key, writes a durable pre-restore encrypted snapshot,
  atomically applies allowlisted files with rollback on failure, and only a
  verified target result marks the restore succeeded.
- **Signed Agent updates:** upload a verified Agent-only release archive with
  `POST /api/v1/updates/bundles` (or `h2mp update upload-bundle --archive ...
  --public-key-hex ...`). The CP verifies signature/layout/Core pin before
  storage; `POST /api/v1/updates/plans` creates a durable
  canary -> percentage -> rest wave plan. Agents download over mTLS, verify
  the archive digest and signature again, apply via the existing installer
  logic through the Helper, report the result, then activate the new unit. The
  next wave is dispatched only after every target task succeeds **and** the
  Agent heartbeat reports the target version; failures/timeouts halt the wave
  and later waves are never dispatched. `h2mp update plan-status --id <id>` /
  `plan-abort --id <id>` and the API expose progress/abort.

## 9. PostgreSQL backup and point-in-time recovery

The operational wrapper `scripts/pg-backup.sh` uses external PostgreSQL client
tools (`pg_dump`, `pg_restore`, `psql`, `pg_basebackup`, `pg_ctl`) with DSNs
from `0600` files and recovery keys from environment variables (never argv):

```bash
export H2MP_PG_RECOVERY_KEY="$(... secret manager ...)"
sudo scripts/pg-backup.sh backup --dsn-file /etc/h2mp/postgres.dsn \
  --backup-dir /var/lib/h2mp/backups --recovery-key-env H2MP_PG_RECOVERY_KEY \
  --h2mp-server /usr/local/lib/h2mp/h2mp-server --pg-bin /usr/lib/postgresql/16/bin
sudo scripts/pg-backup.sh verify --archive /var/lib/h2mp/backups/<id>.h2mpbak \
  --recovery-key-env H2MP_PG_RECOVERY_KEY --h2mp-server /usr/local/lib/h2mp/h2mp-server
sudo scripts/pg-backup.sh restore --archive /var/lib/h2mp/backups/<id>.h2mpbak \
  --target-dsn-file /etc/h2mp/postgres-restore.dsn --recovery-key-env H2MP_PG_RECOVERY_KEY \
  --h2mp-server /usr/local/lib/h2mp/h2mp-server \
  --confirm "RESTORE <id>.h2mpbak"
```

Archives are AES-256-GCM encrypted with Argon2id recovery-key derivation,
written atomically `0600` in a `0700` directory, carry non-secret metadata
(schema/platform/PG major/pg_dump version/hashes) and are verified with
`pg_restore --list` plus decryption/hash checks. Restore refuses non-empty
targets unless explicitly allowed, checks PostgreSQL major/schema compatibility,
uses `pg_restore --single-transaction --exit-on-error`, and verifies restored
schema version/tables. For PITR, enable `archive_mode=on` with a protected
`archive_command`, take `scripts/pg-backup.sh base-backup --out-dir ...`, and
recover with `pitr-restore --base-dir ... --wal-archive ... --target-time ...
--data-dir ... --port ... --socket-dir ... --confirm "PITR RESTORE <dir>"`.
See `implementation/docs/backup-and-recovery.md` for the full runbook.
- **SQLite Mode A:** existing M11 encrypted backup/create/verify/preview/isolated
  restore remains supported unchanged.
- **PostgreSQL Mode B:** in-app `h2mp backup` remains SQLite-only; use the
  wrapper/external tools above. Real PostgreSQL 16.2 backup/restore and WAL
  PITR were executed and verified in isolated WSL evidence.

## 10. Troubleshooting

| Symptom | Check |
|---|---|
| `invalid_enrollment` | Token expired/used/wrong token, server already enrolled/revoked, CSR invalid, or node not created as `remote`. Errors are intentionally generic. |
| TLS handshake fails on Agent | `tls_ca_file` must trust the CP server certificate; CP certificate must cover the `control_plane_url` hostname; do not disable verification. |
| `certificate_revoked` / `server_revoked` | Node/credential revoked in CP; data plane continues with last state until operator recovery. Re-enrollment needs a new server/token workflow. |
| `offline` despite process running | Stale heartbeat (default freshness bound 90 s) or clock skew; inspect node journal and CP server time. |
| `too_many_polls` | More than configured concurrent long-polls for one Agent; check duplicate agent processes or proxy retry loops. |
| PostgreSQL startup failure | DSN file mode/readability, TLS `sslmode`, role grants, migration role vs runtime role. |
| Desired state/accounting targets empty | Instance is not bound to the authenticated Agent's server or has no active configuration; check server/instance IDs. |

## 11. Differences from Mode A and current limitations

| Topic | Mode A | Mode B (M12) |
|---|---|---|
| Database | SQLite | PostgreSQL production profile (SQLite for local tests) |
| Agent transport | Local Unix socket + SO_PEERCRED | Outbound HTTPS + per-Agent mTLS + long-poll |
| Enrollment | Implicit local identity | One-time hashed token + CSR + Agent CA |
| Nodes | One local server | Multiple tenant-scoped remote nodes |
| Operations | Local Agent | Server-scoped delivery, leases, idempotent results |
| Authd state | CP local control socket | Node-scoped signed state fetched over mTLS and pushed by Agent |
| Panel | Loopback HTTP + SSH tunnel | Same admin listener; keep loopback/approved TLS design |

Not implemented or not claimed in M12: active-active CP HA, in-app PostgreSQL
backup/PITR, external HTTP proxy long-poll timeout/load benchmarks, full
MCPR/pen-test/scale/chaos matrix, and M13 hardening or release ceremony.
M11.1 full WSL retest remains deferred by owner decision. External PostgreSQL
client tools remain an operational prerequisite; full VM matrix/live systemd
service activation remains M13 scope.
