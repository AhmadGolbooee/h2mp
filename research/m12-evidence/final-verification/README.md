# M12 Final Verification Evidence Index

Date: 2026-12-23
Scope: M12 final verification and remediation campaign (WP1-WP4, G-B12, regression/security).
Source commit for final artifacts and implementation: `8e0eebbaed4a6d11741ddf9461d6ea9396936c29`.
Final M12 decision: `M12 COMPLETE`. Release readiness: NO (G-D02-G-D12/M13 open).
No production VPS, external database, remote push/tag/release, or M13 work was performed.

## Environment and commands

- `environment.txt` - exact OS/kernel/systemd/Go/GCC/Node/PostgreSQL/Python versions and final artifact commits.
- `commands.md` - harness commands and evidence mapping.
- `scripts/` - reproducible harness sources:
  - `agent_live_lifecycle.sh` / `agent_live_lifecycle.py`
  - `centralized_vm_e2e.sh` / `centralized_vm_e2e.py`
  - `pg_profile_crash.sh`
  - `run_postgres_suite.sh`
  - `run_final_resilience.sh`
  - `run_final_race.sh`

## Verification results

| Evidence | Result | Scope |
|---|---|---|
| `go-tests-windows.log` | PASS | Full `go test -count=1 -p 4 ./...` on Windows Go 1.27.3 (all packages, SQLite/PostgreSQL-skip contract, static/import/secret/provenance constraints) |
| `go-test-race-linux.log` | PASS | Full `go test -race -count=1 -p 4 ./...` on WSL2 Linux amd64, Go 1.27.5, gcc 13.3, CGO_ENABLED=1; all packages PASS, RACE_RC=0 |
| `go-vet-final.log` | PASS | `go vet ./...` (no output, exit 0) |
| `gofmt-final.log` | PASS | `gofmt -l .` (no output, exit 0) |
| `go-test-cli-final.log` | PASS | Full Linux CLI package tests (`go test -count=1 ./internal/cli`) |
| `g-b12-proxy-fallback.log` | PASS | G-B12 unit + TLS aborting reverse-proxy integration test; records wait=1 abort -> wait=0 fallback -> wait=1 recovery and single task execution |
| `linux-install-test.log` | PASS | Final `TestAgentInstallRejectsUntrustedAndInsecureInputs` on Linux (supersedes stale committed failure log) and CLI borrowed-FD ownership regression test |
| `postgres-suite-final.log` | PASS | Real PostgreSQL 16.2 Go contract/migration/lock/centralized-profile suite |
| `pg-profile-crash.log` | PASS | Real PG16.2 TLS/SCRAM/least-privilege profile, runtime-role CP startup, private listener, denied DDL/audit mutations, immediate-stop crash recovery, durable/uncommitted rows, duplicate rejection, secret-handling checks |
| `resilience-final.log` + `resilience-summary.json` | PASS | Real PostgreSQL CP + 2 independent Agents + real authd: CP outage/reconnect, exactly-once tasks, accounting WAL reconciliation, authd TTL fail-closed/recovery, revoked Agent no work |
| `agent-release-build-v1.log` / `agent-release-build-v2.log` | PASS | Clean-tree (`dirty=false`) signed Agent-only artifacts for `1.0.0-m12` and `1.0.0-m12.1`, commit `8e0eebb`, pinned Core v2.14.1, SBOM/provenance |
| `artifact-provenance.json` / `artifact-audit.log` / `artifacts/` | PASS | Manifest/signature verification, hashes, public key, build info/SBOM/dependency inventory/release notes; zero Control Plane artifacts |
| `agent-systemd-lifecycle.log` + summary | PASS | Live WSL2 Ubuntu 24.04 systemd lifecycle: fresh install, enrollment/mTLS, modes/users/peercred, doctor/systemd-analyze, restart, upgrade, rollback, uninstall preservation, reinstall identity, purge cleanup |
| `centralized-vm-e2e.log` + summary | PASS | Live Agent-only systemd node + isolated CP/PG namespace: outbound-only enrollment, listener/port scan/nft state, real Hysteria 2 Core + client echo, Agent SIGKILL/stop data-plane survival, second Agent server-scoped tasks/revocation |
| `frontend-typecheck-final.log` / `frontend-lint-final.log` / `frontend-unit-tests-final.log` / `frontend-build-final.log` | PASS | `vue-tsc --noEmit`, ESLint max-warnings=0, Vitest 23/23, Vite production build |
| `research/m12-final-verification-campaign-report.md` | PASS | Consolidated report: defects, final matrix, provenance, release distinction, confirmations |

## Artifact metadata

- v1 `1.0.0-m12`: source `8e0eebbaed4a6d11741ddf9461d6ea9396936c29`, `dirty=false`, manifest sha256 `ea02a053cf0622ed50c64c699122d9cd4abcddea8408aa6af0ae02aa2b5fb694`, tar sha256 `e279795bc347207a5d7e69a82f45a688bba29b201764114c4db6b66d658607f7`, Ed25519 verified, 13 artifacts, no `h2mp-server` binary/unit.
- v2 `1.0.0-m12.1`: source `8e0eebbaed4a6d11741ddf9461d6ea9396936c29`, `dirty=false`, manifest sha256 `f399f8d34bd575c410f5854c88eaf7d392fed4fd4afe33ac5c3d2d0156e9288c`, tar sha256 `7ce63db9c79481bc4cd601e062fe2a75647c5bdede853eecc93df6f9772cb35c`, Ed25519 verified, 13 artifacts, no `h2mp-server` binary/unit.
- Public verification key sha256: `d33210b7b17edfe4921513723c17e2fefded39c376f8d19370c7ac08c4b37527` (disposable campaign key; private key outside repository).

## Limitations / non-M12 items

- Validated platform: Ubuntu 24.04.5 LTS amd64 WSL2 with systemd 255.
- Full distro/arch matrix, independent multi-VM/hypervisor chaos/scale/disk-full campaign, external proxy load benchmark, full security/pen-test, production signing ceremony, upgrade/downgrade/DR matrix and release docs sign-off remain M13/release scope (`NOT VERIFIED`, not M12 completion blockers).
- M11.1 full WSL harness remains `DEFERRED` by owner; M12 P2/P3 backlog remains post-MCPR `DEFERRED`.
- External PostgreSQL client tools remain documented operational prerequisite.
- No secrets, private keys, passwords, or live enrollment tokens stored in this directory.
- Historical evidence in `research/m12-evidence/` and `closure/` is preserved intact; this directory supersedes prior unverified items for M12 closure.
