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
