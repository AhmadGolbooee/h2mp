# H2MP M12 Completion Report

Date: 2026-12-22
Milestone: M12 — Centralized Deployment, Remote Agents, PostgreSQL and Multi-Server Support
Authorization: M12 only; M13 not started.
Baseline: `1.0.0-m11.1` (master `a20da9f`), no modification to the M11.1 VPS.

## A. Implementation Summary

Implemented the centralized Mode B baseline on the same domain model,
application service, operations engine, Agent protocol DTOs, accounting/quota
engine and authd snapshot mechanism used by Mode A:

- **Separate Agent CA and PKI:** `internal/agentremote/pki.go` (P-256 CA,
  `0600` key outside DB, CSR signature validation, clientAuth certificates with
  tenant/server/Agent subject binding, certificate verification).
- **Remote mTLS gateway:** `internal/agentremote/gateway.go` with one-way-TLS
  one-time enrollment, per-Agent mTLS, strict bounded JSON, request ID/timestamp
  replay protection, bounded long-poll concurrency, task ack/result dedupe,
  usage upload, desired-state/accounting/authd-state scoping, certificate
  rotation with overlap and immediate DB revocation checks.
- **Remote Agent mode:** `internal/agent/config.go`, `remote_client.go`,
  `authd_sync.go`, `runtime.go`, `cmd/h2mp-agent`; supports outbound mTLS,
  automatic first-start enrollment from a `0600` token file, credential
  rotation (`h2mp-agent rotate`), scoped authd state synchronization and
  existing durable local journal/WAL/cache behavior.
- **Multi-server persistence:** new domain types and store repositories for
  `servers` and `server_credentials` in both SQLite and PostgreSQL; migration
  `0010_m12_remote`; server-scoped `ClaimForServer` task claim and lease/server
  checks.
- **Centralized PostgreSQL profile:** `internal/server` `--db-driver postgres`
  and `--postgres-dsn-file` for `serve` and `bootstrap`, PostgreSQL-open
  migration/initialization path, executable least-privilege `roles.sql`.
- **Multi-server API/CLI/UI:** remote node create/list/detail/health/agent,
  one-time enrollment token, revoke, decommission, per-node operation history;
  `h2mp server` commands; embedded `Infrastructure → Servers & agents` Vue page;
  OpenAPI `1.0.0-m12` schemas.
- **Scoped accounting/authd:** `BuildAccountingTargetsForAgent`,
  `DesiredStateForAgent`, `BuildAuthdStateForServer` prevent cross-node data
  disclosure; usage ingestion rejects cross-node instance events.

## B. Architecture Compliance

- Reuses one application service/domain model; no separate centralized
  business logic or duplicated installer in `h2mp-server`/`h2mp-agent`.
- Preserves Mode A standalone code paths, SQLite default and existing helper
  privilege boundary; no new remote shell/arbitrary command surface.
- Remote Agents are outbound-only over HTTPS; no inbound SSH/agent port is
  required on a managed node. No Redis/message broker was added.
- Separate Agent CA is implemented; Agent private keys never enter the CP DB or
  API responses. Panel remains loopback-only by default.
- Existing migrations `0001`–`0009` are untouched; M12 adds forward-only
  `0010_m12_remote`.
- Approved architecture baseline is followed; no new ADR/architecture decision
  was made in M12.

## C. PostgreSQL

- **Schema:** both SQLite and PostgreSQL migrations apply to schema v10;
  `0010_m12_remote` adds nullable revocation/decommission columns and
  `server_credentials.rotated_from`/indexes; parity validated.
- **Migrations:** upgrade from v9 preserves existing rows, rerun is idempotent,
  checksum tamper/newer-schema/failed-migration rollback tests pass.
- **Transactions/locks/contracts:** existing PostgreSQL contract suite
  (tenant isolation, operations claim/lease, usage dedupe/concurrency, audit
  append chain, M2–M10 feature contracts), lock contention, concurrent last
  owner protection and PostgreSQL server profile test pass against real
  PostgreSQL 16.2 (`research/m12-evidence/postgres-tests.log`).
- **Failure handling/readiness:** `server.New` fails closed on missing/unreadable
  DSN, database open/migration failure; `h2mp-server` logs driver/enablement
  but never the DSN. Startup and migration complete before serving.
- **Roles/TLS:** `internal/store/postgres/roles.sql` now supplies runtime
  DML grants, audit UPDATE/DELETE/TRUNCATE revoke, sequence grants and default
  privileges; TLS `sslmode=verify-full` is documented for network-separated DBs.
- **Backup/recovery compatibility:** SQLite encrypted backup remains unchanged.
  PostgreSQL backup/PITR is delegated to PostgreSQL-native `pg_dump`/`pg_restore`
  or WAL tooling and documented; external client tools were absent in the
  portable PostgreSQL binary, so logical backup/restore was **NOT VERIFIED**
  here and in-app PostgreSQL backup is not implemented. This is a remaining
  M12/M13 gap.

## D. Remote Agent

- **Enrollment:** CSPRNG 256-bit token, keyed-hash storage, TTL default 15 min
  (max 24h), single-use atomic consumption, tenant/server binding, CSR
  signature validation, atomic token+Agent+certificate transaction, generic
  `invalid_enrollment` failures. Tested: success, duplicate/replayed token,
  expired token, already-enrolled server, wrong node/server binding via CSR
  certificate check and failed-token no-state behavior.
- **mTLS identity/PKI:** separate Agent CA, per-Agent cert serial/fingerprint,
  tenant/server/Agent subject binding, short-lived certs (default 30d/max 90d),
  key `0600`, pinned CP CA with no insecure fallback, per-request DB revocation
  and expiry checks.
- **Rotation/revocation:** CSR rotation with new serial/fingerprint and old cert
  overlap capped to 24h; both old and new certificates rejected after server
  revocation; `h2mp-agent rotate` atomically replaces key/cert.
- **Transport:** strict DTO decoding, request ID/timestamp ±5 min, replay
  conflict handling, bounded body, per-Agent poll cap, long-poll bounded hold,
  cross-Agent isolation, wrong-CA TLS rejection, malformed/tampered body and
  missing-cert rejection all tested.
- **Recovery:** lease expiry/reclaim only to owning Agent, duplicate result
  idempotency, remote runtime typed task execution tested. Full VM process
  kill/restart and proxy timeout matrix remain NOT VERIFIED/M13.

## E. Multi-Server

- Stable tenant-scoped server and Agent identities; instance creation supports
  explicitly selecting a remote server; Agent binding is 1:1 per server.
- Task claim and lease ownership are server/Agent scoped; a non-owner Agent
  cannot see, lease or reclaim another node's task (tested with two independent
  Agents).
- Cross-server desired-state/accounting/authd access is rejected/empty; cross-
  tenant API read/token creation returns 404; UI lists real node status and
  displays stale remote heartbeat as offline (tested with fixed clock advance).
- Revocation/decommission preserves audit, operation and accounting records;
  no silent deletion.
- Remaining: full NATed VM multi-node deployment and CP outage/reconnect
  orchestration tests not executed in this environment.

## F. Accounting and Auth

- `tx_bytes + rx_bytes` remains the quota metric; existing M7 accounting code
  and tests remain unchanged.
- Remote accounting targets are server-scoped; cross-node usage event injection
  is rejected; duplicate event replay returns `duplicate`; user usage totals
  reflected exactly once in test.
- Existing cumulative counter/no-clear, WAL, gap marker, reservation, quota and
  fail-closed code remains intact. Full multi-node offline/reconnect/out-of-order
  campaign is NOT VERIFIED.
- Authd signed snapshots retain Ed25519 verification, TTL, monotonic version and
  clock-skew rules; node-scoped state is fetched over mTLS and pushed by Agent to
  the local authd control socket. Agent test verifies revision-gated push and
  scope isolation; full real-authd + real-Core outage E2E is NOT VERIFIED.

## G. Frontend and API

- API additions listed in `implementation/docs/api-m12.md`; all use existing
  auth/RBAC/CSRF/audit conventions and return RFC 9457 problems.
- OpenAPI generated live is version `1.0.0-m12`, with
  `CreateRemoteServerRequest`, `EnrollmentTokenRequest`,
  `EnrollmentTokenResponse`, `RevokeServerRequest` schemas; M10 OpenAPI test
  updated to expect the current version and still verifies secret redaction.
- New `ServersView.vue` uses real `/api/v1/servers` endpoints for list/create/
  token/revoke/decommission, displays one-time token with explicit warning and
  no mock data; route/nav/command palette updated. Typecheck/lint/Vitest/build
  pass. Playwright coverage of the new M12 page itself was not added; existing
  M9 Playwright suite was not re-run as part of this M12 evidence (M11.1 full
  harness deferred).

## H. Verification

Executed in this environment:

- `go test ./... -count=1` — PASS (`research/m12-evidence/go-tests.log`)
- `go vet ./...`, `gofmt -l .` — PASS
- `scripts/static-check.sh` (M0 constraints, secret scan, provenance) — PASS
- M12 Go integration tests in `internal/agentremote` — PASS (enrollment,
  identity binding, two-Agent isolation, replay/stale/tamper/wrong CA, poll
  limits, rotation, revocation, expired token, in-flight revocation, lease
  reclaim, stale offline status, accounting/authd scope, remote runtime task)
- Server remote gateway real HTTPS enrollment test — PASS
- M12 API lifecycle + cross-tenant isolation — PASS
- PostgreSQL 16.2 WSL suite incl. M12 migration, server profile, contracts —
  PASS (`postgres-tests.log`)
- Linux cross-compiled Agent/AgentRemote/Server tests — PASS
- Frontend typecheck/lint/23 Vitest/build — PASS
- `go test -race` — NOT VERIFIED (no GCC/CGO)
- PostgreSQL external backup/restore — NOT VERIFIED (no pg_dump/restore)
- Full M11.1 WSL harness — DEFERRED by owner; not claimed rerun
- M12 full multi-node process/VM CP outage campaign — NOT VERIFIED

## I. Security

- Reviewed enrollment token generation/handling, mTLS verification, CA
  separation, rotation/revocation, replay/timestamp/body bounds, cross-Agent
  authorization, tenant isolation, PostgreSQL DSN handling, Agent key storage,
  scoped snapshots and remote task delivery.
- **New finding `M12-SEC-01` (High, fixed):** the M4 operations task claim path
  could select tasks across server boundaries when multiple Agents existed;
  remediated by `ClaimForServer` with tenant/server filtering plus server
  binding checks on redelivery/ack/result, and two-Agent isolation tests.
- No secret/canary found in newly added code/evidence; enrollment tokens are
  never persisted/logged in plaintext; DSNs are read from a `0600` file and not
  logged; Agent private keys are not sent to CP. Existing security finding IDs
  are preserved and no old finding was silently closed.
- Remaining security/release work: full M13 security regression/pen-test,
  Agent-only installer hardening, remote backup/update authentication review
  and scale/chaos/disk-full testing not performed.

## J. Gate Reconciliation

See `architecture/implementation/gate-matrix.md` section 8:
- `G-B10` PASS; `G-B11` PASS; `G-B12` PARTIAL; `G-C06` PASS (Go matrix,
  in-process/Linux) with full VM process campaign remaining; `G-C08` PASS;
  `G-C14` PARTIAL; remote backup/update lifecycle NOT VERIFIED/DEFERRED; M12
  P2/P3 backlog items deferred/not verified. M13 gates untouched.

## K. Remaining Risks and Limitations

1. Agent-only signed installer lifecycle and automated remote node installation
   are not implemented; remote installation is documented as signed-bundle
   binaries/config steps using the existing helper/Core components.
2. Remote Agent-mediated backup/update/restore waves are not implemented;
   existing backup/update remains local Mode A/CP path.
3. In-app PostgreSQL backup/PITR is not implemented; external `pg_dump`/
   `pg_restore`/WAL tooling is required, and this environment lacked those
   client binaries for verification.
4. Full multi-node CP outage/reconnect/authd TTL/out-of-order accounting campaign
   and explicit proxy long-poll timeout test are NOT VERIFIED.
5. M12 P2/P3 acceptance backlog (Realm, Mimic, ECH, speed test, HWID, portal,
   Telegram, locale expansion, legacy import, container images) not implemented
   in this centralized baseline.
6. `go test -race` NOT VERIFIED (no GCC/CGO); full M11.1 WSL harness remains
   deferred by owner.
7. A lost enrollment response can leave a server bound to an issued but unusable
   certificate; operator must decommission/replace node and create a new token.
   This is a documented recovery limitation, not plaintext token recovery.

## L. Release Readiness

The M12 **centralized Mode B baseline is implemented and functionally tested**
for the core requirements: separate Agent PKI/enrollment, outbound mTLS remote
transport, two-Agent task isolation, scoped desired-state/accounting/authd
state, PostgreSQL profile/migrations/contracts, multi-server API/CLI/UI and
targeted regression/security tests.

**M12 is not fully technically complete against every milestone deliverable**
because the Agent-only installer, remote backup/update/restore orchestration,
PostgreSQL backup/PITR verification and full multi-node outage/VM campaign
remain unimplemented or unverified. **No centralized production release is
ready or published**; no release tag was created or replaced. M12 should be
reviewed with the remaining gaps explicitly accepted or assigned before any
M13/release work. Stop here; M13 is not authorized.
