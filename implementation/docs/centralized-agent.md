# M12 Remote Agent and Centralized Persistence

This implementation note supplements `architecture/agent-protocol.md` and
`docs/deployment/centralized-server.md`.

## Remote Agent transport

- `internal/agentremote/gateway.go` serves `/agent/v1/*` over HTTPS with client
  certificate authentication. Enrollment is one-way TLS + one-time token; all
  other endpoints require a certificate whose fingerprint, serial, tenant,
  server and Agent binding are present and unrevoked in `server_credentials` on
  every request.
- `internal/agentremote/pki.go` owns the separate Agent CA (`0600` private key,
  `0700` directory), CSR validation, P-256 client certificate issuance with
  `clientAuth` EKU, tenant/server/Agent subject binding and certificate
  verification.
- `internal/agent/remote_client.go` is the outbound mTLS client and enrollment
  helper; it has no insecure TLS mode, pins the CP CA, validates the issued
  certificate public key and identity binding, and supports credential
  rotation.
- `internal/agent/authd_sync.go` fetches node-scoped signed authd state and
  pushes it to the local authd control socket; a failed sync leaves the last
  valid cache in force until TTL/fail-closed rules apply.
- `internal/agent/remote_client.go` uses the same canonical DTOs and bounded
  strict decoding as Mode A; response/idempotency codes are shared.
- The operations engine now claims tasks with `ClaimForServer` and verifies
  server bindings on ack/result, preventing cross-node task execution. Replay
  records reuse `idempotency_keys` with Agent principal and request-ID binding.

## PostgreSQL profile

- `internal/server` accepts `--db-driver postgres --postgres-dsn-file <0600>`
  and uses `internal/store/postgres`; SQLite remains the default for Mode A.
- Migration `0010_m12_remote` adds nullable node revocation/decommission
  timestamps and credential rotation lineage to both dialects without modifying
  historical migrations.
- Runtime role grants are in `internal/store/postgres/roles.sql`; audit remains
  append-only through triggers and a revoked runtime DML grant.
- PostgreSQL migration, contract, locking and centralized server-profile tests
  are run against real PostgreSQL 16.2 in the M12 evidence; WAL/PITR tooling is
  an operational prerequisite and not bundled by H2MP.


## M12 closure additions

- **Agent-only signed deployment:** `release.ChannelAgent` (`channel=agent`)
  bundles contain `h2mp`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`,
  `h2mp-wizard`, the pinned Core and Agent/helper/authd/instance units, with no
  `h2mp-server` binary or unit. Build with `scripts/release-build.ps1 -Channel
  agent` or `H2MP_RELEASE_CHANNEL=agent scripts/release-build.sh`; output is
  `h2mp-agent-<version>-linux-amd64`. `internal/release` provides safe archive
  extraction/verification (`VerifyBundleArchive`) and channel layout checks.
  The recommended node install is `h2mp-wizard enroll --node-side` (it verifies
  the bundle and self-bootstraps the helper; `--mode agent` helper install
  remains available for manual/advanced use). The Control Plane advertises the
  gateway through wizard stage 3 (`H2MP_SERVE_AGENT_LISTEN=0.0.0.0:8443`,
  `H2MP_SERVE_AGENT_CA_DIR=/var/lib/h2mp/agent-ca`) and P2 `control-plane` is
  genuinely panel-only.
- **Installer:** `h2mp-helper install|upgrade|rollback|uninstall|status|doctor
  --mode agent` (see `internal/install/agent.go`) verifies signature/hash/Core
  pin/channel layout before mutation, refuses standalone/mixed installs and
  downgrades, writes remote config `/etc/h2mp/agent.json` (0600
  `h2mp-agent`), pinned CP CA `/etc/h2mp/agent-cp-ca.pem`, and places the
  one-time token/cert/key under `/var/lib/h2mp-agent/` (0700 state, 0700 tls
  dir, 0600 files) so the hardened systemd unit can write/rotate/remove them.
  Upgrade snapshots binaries/units/metadata and rolls back on failure; default
  uninstall preserves config/data/token unless explicitly purged. The token is
  accepted via 0600 file or `--enrollment-token-fd`, never argv.
- **Node backup/restore:** helper typed RPCs `backup.create`, `backup.verify`,
  `backup.restore` operate only on fixed node paths (agent/authd config,
  instance configs/certs, authd state) and produce/consume encrypted
  `h2mp-nodebackup-v1` archives in helper state (`0600`); restore creates a
  durable encrypted pre-restore snapshot and rolls back on failure. The Agent
  fetches per-backup keys over mTLS (`GET /agent/v1/backups/{id}/key`) and CP
  stores them wrapped with the master key in durable lifecycle records.
- **Signed updates:** Agent task `update.node.apply` downloads the verified
  archive over mTLS (`GET /agent/v1/updates/{id}/artifact`), verifies SHA-256,
  calls helper `update.apply` (which delegates to the existing installer
  `ApplyAgentUpdateStage` logic, no duplicate installer), reports the result,
  then requests `update.activate`. CP durable update plans use
  canary -> percentage -> rest waves and only advance after target task
  success **and** Agent heartbeat version matches the target; failures/timeouts
  halt the wave; abort cancels safely cancelable queued tasks.
- **Migration:** forward-only `0011_m12_lifecycle` adds the generic
  `remote_lifecycle_records` table (backup keys, update artifacts, update
  plans) in both SQLite and PostgreSQL; previous migrations are unchanged.
- **Evidence:** real Linux integration covers installer+helper+Agent+gateway
  backup/restore/update (`research/m12-evidence/closure/remote-lifecycle-integration.log`),
  real PostgreSQL 16.2 backup/restore/PITR
  (`research/m12-evidence/postgres-backup-restore-pitr.log`), and real
  multi-process CP/2 Agents/authd outage/reconnect/TTL drill
  (`research/m12-evidence/closure/resilience-summary.json`). Full VM/systemd
  service activation matrix remains M13 scope.
