# M13 Final Verification Evidence Index

Date: 2026-12-23
Scope: M13 hardening, release validation, remediation and MCPR verification
(Work packages A–I; gates G-D02–G-D12).
Production implementation source commit: `a9b4d17c5ed9d0ba0b818b094913c98ed26fb29d`
(clean tree, `dirty=false`); test-only commit `0979bb9`; docs commit
`937b7f1dbef1f37273fb0afdade11c47d27de1ae` (final candidate artifacts rebuilt
from this clean commit; production Go code identical to a9b4d17, release notes
updated to M13). Final evidence commit is in `git log`.
No production VPS (`109.248.162.160`), production credentials/databases, remote
push, tag/release publication or history rewrite was used or performed.
Published tags `v1.0.0-m11` and `v1.0.0-m11.1` remain unchanged.

## Environment and commands

- `environment.txt`, `linux-environment.txt` — exact host/WSL/distro/tool versions.
- `commands.md` — reproducible commands and evidence mapping.
- `scripts/` — all M13 harnesses (standalone E2E, distro matrix, posture/TLS/port
  scan, disk-full, storage, benchmarks, Mode B lifecycle/VM E2E, resilience,
  PostgreSQL suite/profile/closure, security subset, artifact/rollback helpers).

## Verification results

| Evidence | Result | Scope |
|---|---|---|
| `go-tests-windows.log` | PASS | Full `go test -count=1 -p 4 ./...` on Windows Go 1.27.3 (all packages, SQLite/PG-skip contracts, static/secret/provenance constraints) |
| `go-test-race-linux.log` | PASS | Full `go test -race -count=1 -p 4 ./...` on WSL2 Ubuntu 24.04 amd64, Go 1.27.5, gcc 13.3, CGO_ENABLED=1; `RACE_RC=0` |
| `go-vet-final.log` / `gofmt-final.log` / `static-check.log` | PASS | vet exit 0; gofmt clean; static constraints/secret/provenance PASS |
| `frontend-typecheck-final.log` / `frontend-lint-final.log` / `frontend-unit-tests-final.log` / `frontend-build-final.log` | PASS | vue-tsc, ESLint zero warnings, Vitest 23/23, Vite production build |
| `playwright-installed-panel.log` | PASS | 5/5 Playwright tests against real installed M13 panel (M9/M10 pages, CSP/cookies/storage/keyboard/mobile/Axe) |
| `distro-{ubuntu2404,ubuntu2204,debian12,rocky9}-{part1,post}.log` | PASS | Real signed install, modes/users/doctor/systemd hardening/peercred, nftables IPv4+IPv6 preservation, real pinned Core/client E2E, accounting/quota, cert hot reload, firewall/ports/hopping, upgrade v1→v2, downgrade refusal, WSL reboot persistence, purge uninstall |
| `posture-tls-port-scan.log` + `posture-static-scan.log` | PASS | Fresh-install posture/secret/journal/update-check checks; isolated TLS panel scan (TLS 1.0/1.1 rejected, 1.2/1.3 + HSTS/CSP, plaintext rejected, full 1–65535 TCP scan only panel port, non-loopback plain HTTP refused); static scan clean |
| `standalone-e2e.log` | PASS | Full Mode A E2E: M11.1 (schema 9) → M13 (schema 11) upgrade preserving data/instance/Core echo; full API/Core E2E; negative upgrade checks; backup verify/preview/isolated/offline restore; canary scans; purge + clean-host DR with separate master/recovery keys |
| `agent-systemd-lifecycle.log` + summary JSON | PASS | Live Agent-only systemd lifecycle: install/enroll/modes/peercred/outbound-only/systemd-analyze/restart/upgrade/rollback/uninstall/reinstall/purge |
| `centralized-vm-e2e.log` + summary JSON | PASS | Real PostgreSQL 16.2 Mode B + Agent-only systemd node in isolated netns; NATed enrollment, remote config apply, real Core/client echo, Agent SIGKILL/stop data-plane survival, listener/port scan, second Agent server-scoped tasks, revocation |
| `resilience-final.log` + `resilience-summary.json` | PASS | Real PG CP + 2 Agents + real authd: CP outage survival, pending tasks exactly once, accounting WAL reconciliation no double charge, authd TTL fail-closed/recovery, revoked Agent no dispatch |
| `postgres-suite-final.log` | PASS | Real PostgreSQL 16.2 Go contract/migration/lock/centralized-profile suite |
| `pg-profile-crash.log` | PASS | PG16.2 TLS/SCRAM/least-privilege runtime role, denied DDL/audit mutations, private listener, runtime-role CP, immediate-stop crash recovery |
| `postgres-backup-restore-pitr.log` | PASS | PG16.2 encrypted `pg_dump` archive verify/tamper/wrong-key rejection, transactional restore, `archive_mode=on` base backup + WAL PITR (pre-target included, post-target excluded) |
| `storage-growth.log` + `storage-growth-{sqlite,postgres}.json` | PASS | Measured bytes/row for metrics/audit/usage and retention deletion on SQLite and PG16.2 |
| `disk-full.log` | PASS | Real tmpfs disk-full: state-changing write fails cleanly/no crash/health OK; backup-specific tiny filesystem failure leaves no partial files and records failed row; recovery after free space; SQLite integrity ok after restart |
| `benchmark-sqlite.log` / `benchmark-postgres.log` / `benchmark-authd.log` / `benchmark-environment.txt` | PASS | Sequential single-client benchmarks for heartbeat/poll/usage ingest/API/metrics/authd decisions/admin login on SQLite and PG16.2 |
| `security-regression-subset.log` | PASS | Targeted security regression subset on Linux; full suites above cover the remainder |
| `govulncheck.log` / `dependency-audit.log` | PASS | govulncheck `No vulnerabilities found`; `go mod verify`; npm production audit 0 vulnerabilities |
| `fuzz-short.log` | PASS | 3-second fuzz runs for all 7 fuzz targets (manifest, firewall, domain, helper frames/rules, agent protocol) |
| `release-build-*.log`, `agent-release-build-*.log`, `reproducibility.log`, `artifact-audit.log`, `artifacts/` | PASS | Clean-tree signed reproducible standalone/Agent candidates; deterministic build comparison, manifest/signature/SBOM/Core verification, asset inventory |
| `research/m13-*.md` reports | PASS | Consolidated implementation, security, upgrade/DR, multi-VM/chaos, performance, signing/provenance, platform matrix, release readiness, completion and docs sign-off reports |

## Limitations / non-M13 completion claims

- **Independent third-party penetration test:** NOT PERFORMED / NOT VERIFIED
  (G-D06 external blocker). Internal full security regression, scans, fuzz,
  static/secret/canary and real E2E evidence are recorded; no independent
  certification is claimed.
- **Platform matrix:** PASS for amd64 WSL2 systemd environments Ubuntu 24.04,
  Ubuntu 22.04, Debian 12 and Rocky Linux 9. **arm64 and physical/bare-metal or
  independent-hypervisor VM validation are NOT VERIFIED** (G-D03 partial).
- **Production signing key ceremony:** NOT EXECUTED; M13 used a disposable
  campaign signing key outside the repository and prepared owner-controlled
  ceremony inputs/procedure (G-D10 production key step owner-controlled).
- **Owner acceptance/sign-off:** MCPR acceptance record and documentation
  sign-off checklist are prepared, not owner-signed (G-D12).
- **Retention:** metrics/alerts/backups retention is tested; audit and raw
  usage events are intentionally retained and not automatically purged
  (documented limitation; see `implementation/docs/storage-and-retention.md`).
- **Scale/chaos envelope:** sequential single-client benchmarks on an 8-vCPU/
  3.7 GiB WSL2 host; multi-node chaos uses isolated processes/network
  namespaces and WSL2 distro environments, not independent hypervisor VMs or
  long soak; documented in performance/chaos reports.
- No secrets, private keys, passwords, enrollment tokens or production data are
  stored in this directory.
