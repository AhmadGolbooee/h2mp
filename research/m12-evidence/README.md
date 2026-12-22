# M12 Evidence Index

Date: 2026-12-22
Environment: Windows host with Go 1.27.3; WSL2 Ubuntu 24.04 for Linux test
binaries and portable PostgreSQL 16.2; no production VPS was touched.

| Evidence | Result | Scope |
|---|---|---|
| `go-tests.log` | PASS | `go test ./... -count=1` (all Go packages including M12 tests) |
| `go-vet.log` | PASS | `go vet ./...` |
| `gofmt.log` | PASS | `gofmt -l .` |
| `static-check.log` | PASS | M0 layout/import constraints, secret scan, provenance |
| `postgres-tests.log` | PASS | Real PostgreSQL 16.2 suite: M12 migration, centralized server profile, contracts, locks, existing feature contracts |
| `linux-unit-tests.log` | PASS | Cross-compiled Linux Agent, AgentRemote and Server test binaries executed in WSL2 |
| `frontend-typecheck.log` | PASS | Vue/TypeScript typecheck |
| `frontend-lint.log` | PASS | ESLint max-warnings=0 |
| `frontend-unit-tests.log` | PASS | Vitest 23/23 |
| `frontend-build.log` | PASS | Vite production build incl. `ServersView.vue` |
| `go-test-race.log` | NOT VERIFIED | No GCC/CGO in environment |
| `postgres-backup-restore.log` | NOT VERIFIED | Portable PostgreSQL 16.2 server binary lacks `pg_dump`/`pg_restore` client tools; external backup/PITR runbook remains a prerequisite |

## Code-level M12 test locations

- `implementation/internal/agentremote/remote_integration_test.go` — real
  HTTPS/mTLS gateway tests: two independent Agents, one-time enrollment token
  replay/expiry, duplicate enrollment, wrong CA, replay/stale/tampered requests,
  concurrent poll limits, task isolation, lease reclaim, rotation overlap,
  revocation/in-flight revocation, stale offline status, scoped desired state,
  accounting/authd targets, usage dedupe/cross-node rejection, remote Agent
  runtime task execution.
- `implementation/internal/server/m12_remote_test.go` — real `h2mp-server`
  remote gateway listener startup and Agent enrollment/heartbeat.
- `implementation/internal/api/m12_remote_test.go` — enrollment token lifecycle,
  revoke/decommission, server operations, secret non-redisplay and cross-tenant
  404 isolation.
- `implementation/internal/agent/authd_sync_test.go` — Agent fetches scoped
  authd state and pushes revision-gated state to authd control socket (runs on
  Linux WSL test binary; skipped only where AF_UNIX path is unavailable on
  Windows).
- `implementation/internal/store/sqlite/m12_migration_test.go`,
  `implementation/internal/store/postgres/m12_migration_test.go` — v9→v10
  migration preservation and new columns.
- `implementation/internal/store/postgres/m12_server_test.go` — PostgreSQL
  centralized server profile, bootstrap, remote server/token persistence.

## Limitations recorded in M12 evidence

- Full M11.1 WSL harness retest is deferred by owner decision.
- Full multi-node CP outage/reconnect/authd TTL E2E and explicit proxy long-poll
  timeout test were not executed.
- Agent-only signed installer and remote backup/update/restore wave lifecycle
  are not implemented in this baseline.
- PostgreSQL in-app backup/PITR and external `pg_dump`/`pg_restore` execution
  were not verified; SQLite encrypted backup remains unchanged.
- No production release or VPS mutation was performed for M12.
