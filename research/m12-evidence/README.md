# M12 Evidence Index (Closure)

Date: 2026-12-22
Environment: Windows host + Go 1.27.3; WSL2 Ubuntu 24.04 for Linux test
binaries, root installer sandbox and portable PostgreSQL 16.2 server plus
locally fetched Ubuntu `postgresql-client-16` / `libpq5` client binaries.
No production VPS, external database or published release was touched.

## Core regression evidence (`research/m12-evidence/`)

| Evidence | Result | Scope |
|---|---|---|
| `go-tests.log` | PASS | `go test ./... -count=1` (all packages incl. new closure tests) |
| `go-vet.log` | PASS | `go vet ./...` |
| `gofmt.log` | PASS | `gofmt -l .` |
| `static-check.log` | PASS | M0 layout/import constraints, secret scan, provenance |
| `postgres-tests.log` | PASS | Real PostgreSQL 16.2 contract/migration (schema v11)/locks/centralized profile suite |
| `linux-unit-tests.log` | PASS | Cross-compiled Linux Agent, AgentRemote, Server, Helper, Install tests (incl. real helper/installer lifecycle) |
| `frontend-typecheck.log` | PASS | Vue/TypeScript typecheck |
| `frontend-lint.log` | PASS | ESLint max-warnings=0 |
| `frontend-unit-tests.log` | PASS | Vitest 23/23 |
| `frontend-build.log` | PASS | Vite production build (prior baseline; no frontend source changes in closure) |
| `postgres-backup-restore-pitr.log` | PASS | Real PG16.2 encrypted `pg_dump` backup/verify, wrong-key/tamper rejection, transactional restore, `archive_mode` base backup + WAL PITR |
| `postgres-backup-restore.log` | PASS | Same real PG16.2 closure log (supersedes earlier NOT VERIFIED note) |
| `go-test-race.log` | NOT VERIFIED | GCC/CGO unavailable in environment |

## Closure evidence (`research/m12-evidence/closure/`)

| Evidence | Result | Scope |
|---|---|---|
| `agent-release-build.log` | PASS | Real Agent-only signed artifact build (`-Channel agent`, real pinned Core v2.14.1, deterministic tar.gz, Ed25519 verify) |
| `agent-only-root-install.log` | PASS | Real root `h2mp-helper install --mode agent` with actual signed artifact, config/unit no server assets, modes 0600/0700, root uninstall/purge |
| `remote-lifecycle-integration.log` | PASS | Real Linux signed Agent installer + helper server + Agent runtime + mTLS gateway: node backup, restore with pre-restore snapshot, signed update download/verify/apply and plan completion |
| `run_pg_closure.sh` | PASS | Reproducible PG16.2 backup/restore/PITR drill harness (`postgres-backup-restore-pitr.log`) |
| `resilience-summary.json` | PASS | Real multi-process CP + 2 independent Agents + real authd: outage/reconnect/tasks exactly once/accounting dedupe/authd TTL fail-closed/recovery/revoked Agent |
| `resilience-run.log` | PASS | Human-readable output of the multi-process resilience drill |
| `run_resilience.sh`, `m12_resilience.py` | — | Harness sources (PostgreSQL 16.2 disposable cluster; loopback stats fixture; no secrets printed) |
| `run_agent_root_test.sh` | — | Root Agent-only install/uninstall harness source |

## Code-level test locations

- `implementation/internal/install/agent_test.go` — Agent-only signed bundle
  verify/tamper/wrong-key/insecure-token/URL/channel, install/upgrade/rollback/
  downgrade/uninstall, preflight no-partial-mutation.
- `implementation/internal/helper/backup_test.go` — node backup create/verify/
  restore/pre-restore snapshot, wrong key/tamper/path traversal rejection.
- `implementation/internal/agentremote/remote_lifecycle_integration_test.go`
  — real Linux installer/helper/Agent/gateway backup/restore/update end-to-end.
- `implementation/internal/app/remote_lifecycle_test.go` — node backup key
  scoping, restore target-side verification, update artifact verify, wave
  canary/percentage/rest, health gate, failure halt, abort, cross-tenant 404.
- `implementation/internal/api/m12_closure_test.go` — lifecycle route
  validation/upload fail-closed tests.
- `implementation/internal/pgbackup/archive_test.go` — encrypted archive,
  metadata, wrong key/tamper, compatibility checks.
- `implementation/internal/agentremote/remote_integration_test.go` — existing
  mTLS/enrollment/rotation/revocation/replay/task isolation matrix.
- `implementation/internal/agent/authd_sync_test.go` — scoped authd push test.
- `implementation/internal/store/sqlite/sqlite_test.go`,
  `implementation/internal/store/postgres/postgres_test.go` — dual-dialect
  migrations through v11 and contracts.

## Limitations recorded

- `go test -race` NOT VERIFIED (no GCC/CGO).
- G-B12 explicit external HTTP proxy long-poll timeout/load benchmark NOT VERIFIED.
- Full live Agent-only systemd activation/upgrade/rollback on the full VM matrix
  NOT VERIFIED (temp-root and root `--start=false` install/uninstall tested;
  full matrix is M13).
- Full multi-VM NATed chaos/scale/disk-full campaign NOT VERIFIED; real
  multi-process WSL CP/2 Agents/authd scenario PASS.
- M11.1 full WSL harness owner-DEFERRED, not rerun/claimed.
- M12 P2/P3 backlog remains DEFERRED; no mock-only claims.
- No production release/tag or VPS mutation was performed.

## Final verification evidence (2026-12-23)

Historical closure evidence above is preserved. New final verification evidence
is under `research/m12-evidence/final-verification/` with index `README.md`.
Final M12 decision: **`M12 COMPLETE`**; release readiness remains NO
(G-D02-G-D12/M13 open). Final artifacts were rebuilt from clean commit `8e0eebb`
(`dirty=false`). The final directory contains race results, G-B12 proxy-fallback
trace, live WSL2 systemd lifecycle logs, live centralized Mode B VM/core/client/
crash/port-scan evidence, PostgreSQL production-profile and crash-recovery
evidence, resilience rerun, frontend/regression logs, artifact metadata/provenance
and reproducible harness scripts. No secrets/private keys are stored; VPS
`109.248.162.160` was not accessed.
