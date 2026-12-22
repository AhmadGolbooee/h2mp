# H2MP M12 Progress Report

Date: 2026-12-22
Milestone: M12 — Centralized Deployment, Remote Agents, PostgreSQL and Multi-Server Support
Authorization: M12 only; M13 remains unauthorized.

## Completed implementation areas

- **Centralized node domain and persistence**
  - Added `domain.Server` / `domain.ServerCredential` and SQLite/PostgreSQL
    repositories (`internal/domain/m12.go`, `internal/store/store.go`,
    `internal/store/sqlite/remote.go`, `internal/store/postgres/remote.go`).
  - Added forward-only dual-dialect migration `0010_m12_remote` with node
    revocation/decommission metadata, certificate rotation lineage and indexes.
  - Added server-scoped operation claiming (`ClaimForServer`) and server
    binding checks on lease acknowledgement, result and task redelivery.
- **Remote Agent PKI and transport**
  - Added separate P-256 Agent CA/CSR issuance/verification
    (`internal/agentremote/pki.go`), one-time keyed-hash enrollment tokens with
    explicit expiry/single use, short-lived tenant/server/Agent-bound client
    certificates, overlap rotation and immediate revocation checks.
  - Added outbound HTTPS mTLS remote gateway (`internal/agentremote/gateway.go`)
    with strict bounded JSON, timestamp/replay validation, per-Agent long-poll
    concurrency limits, server-scoped task/desired-state/accounting/authd
    delivery and no arbitrary command surface.
  - Added Agent remote config, enrollment, mTLS client, rotation CLI and
    node-scoped authd state synchronization (`internal/agent/remote_client.go`,
    `internal/agent/authd_sync.go`, `cmd/h2mp-agent`).
- **PostgreSQL centralized profile**
  - `h2mp-server` now supports `--db-driver postgres --postgres-dsn-file`
    (`0600`, never argv/log) for both `serve` and `bootstrap`; SQLite remains
    the standalone default.
  - Completed least-privilege PostgreSQL role template with audit
    append-only revoke and default privileges.
- **Multi-server API/CLI/UI**
  - Added `internal/app/remote_servers.go` and API routes for remote server
    create/list/detail/health/agent/enrollment-token/revoke/decommission/
    operations with tenant scoping, RBAC and audit.
  - Updated CLI `h2mp server` commands; added Agents UI page
    `ServersView.vue` with real API calls and one-time token display.
  - Updated generated OpenAPI document to `1.0.0-m12` with M12 request schemas;
    documented protocol/API additions.
- **Accounting / authd scoping**
  - Remote Agents receive only their own server's desired state, accounting
    targets and signed offline authd state.
  - Remote usage ingestion preserves transactional event dedupe and rejects
    cross-node instance events.
- **Documentation**
  - Added `docs/deployment/centralized-server.md`,
    `implementation/docs/centralized-agent.md`,
    `implementation/docs/api-m12.md`, `research/m12-preflight-report.md`,
    `research/m12-completion-report.md` and this evidence set.

## Commits

- `26c0461` — `feat(m12): centralized Mode B with mTLS remote agents and PostgreSQL profile`
  - implementation, migrations, unit/integration tests, frontend and docs.
- M12 reports/evidence commit (see `git log -- research/m12-progress.md`):
  `research/m12-preflight-report.md`, `research/m12-progress.md`,
  `research/m12-completion-report.md`, `research/m12-evidence/`, and final
  gate/documentation reconciliation.

## Tests executed

| Area | Status | Evidence |
|---|---|---|
| Full Go test suite (`go test ./... -count=1`) | PASS | `research/m12-evidence/go-tests.log` |
| Go formatting/vet | PASS | `gofmt.log`, `go-vet.log` |
| Static/secret/provenance/import constraints | PASS | `static-check.log` |
| M12 remote integration (two Agents, enrollment, isolation, replay/stale/tamper, poll caps, rotation, revocation, accounting, authd scope, stale offline, lease reclaim, runtime task execution) | PASS | `internal/agentremote/remote_integration_test.go`; `linux-unit-tests.log` |
| Server remote gateway wiring + real HTTPS enrollment | PASS | `internal/server/m12_remote_test.go` |
| M12 API server lifecycle + cross-tenant isolation | PASS | `internal/api/m12_remote_test.go` |
| SQLite/PostgreSQL migration v9→v10 preservation | PASS | `m12_migration_test.go` (both dialects), `postgres-tests.log` |
| Real PostgreSQL 16.2 contract/migration/server profile suite | PASS | `research/m12-evidence/postgres-tests.log` |
| Linux cross-compiled Agent/AgentRemote/Server tests | PASS | `research/m12-evidence/linux-unit-tests.log` |
| Frontend typecheck/lint/Vitest/build | PASS | `frontend-*.log` |
| PostgreSQL logical backup/restore | NOT VERIFIED | `postgres-backup-restore.log` (portable PG lacks `pg_dump`/`pg_restore` client tools; external runbook requirement) |
| `go test -race` | NOT VERIFIED | no GCC/CGO in environment (`go-test-race.log`) |
| Full multi-node CP outage/reconnect/authd TTL E2E | NOT VERIFIED | requires real multi-node/VM campaign; M13 hardening scope |
| Full M11.1 WSL harness retest | DEFERRED by owner | not repeated for M12 |
| Remote Agent-only signed installer / remote backup/update wave lifecycle | NOT IMPLEMENTED / NOT VERIFIED | documented gap |
| M12 P2/P3 backlog features (Realm, Mimic, ECH, speed test, portal, Telegram, locale expansion, legacy import, containers) | DEFERRED / NOT VERIFIED | not part of centralized baseline implementation |

## Current blockers

- No hard blocker for the implemented centralized baseline.
- External PostgreSQL client backup tools are absent in the local portable
  PostgreSQL binary; backup/restore remains a documented operational
  prerequisite.
- Full M13/MCPR release hardening is not authorized.

## Remaining work

1. Implement and verify a signed Agent-only installer lifecycle (reusing the
   approved installer/helper architecture, not duplicating it).
2. Implement Agent-mediated remote backup/update/restore wave orchestration and
   verify against real nodes.
3. Execute PostgreSQL backup/PITR and multi-node CP outage/reconnect/authd TTL
   campaigns on isolated VMs; complete scale/chaos/pen-test matrix in M13.
4. Reconcile/implement the M12 P2/P3 acceptance backlog or keep it explicitly
   deferred by owner decision.

## Gate status summary

- `G-B10`: PASS
- `G-B11`: PASS
- `G-B12`: PARTIAL (bounds/backoff tested; explicit external proxy timeout not
  executed)
- `G-C06`: PASS for Go gateway/Agent matrix (in-process + Linux tests); full
  NATed VM process campaign remaining
- `G-C08`: PASS (dual-dialect schema/migration/contracts/PostgreSQL profile)
- `G-C14`: PARTIAL (scoped accounting/authd sync and dedupe tested; full
  multi-node outage/offline E2E not executed)
