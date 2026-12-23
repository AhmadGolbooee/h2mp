# Final Verification Commands and Harnesses

All commands are reproducible from the repository and use disposable local
environments only. No command targets the M11.1 VPS or production infrastructure.

## Verification harness scripts (committed under `research/m12-evidence/final-verification/scripts/`)

- `agent_live_lifecycle.sh` + `agent_live_lifecycle.py` - live Agent-only systemd install, enrollment, restart, signed upgrade/rollback, uninstall/reinstall/purge in WSL2 Ubuntu 24.04 with isolated CP network namespace.
  - Run: `wsl.exe -u root -d Ubuntu-24.04 -- bash /mnt/d/Project/hy/research/m12-evidence/final-verification/scripts/agent_live_lifecycle.sh`
  - Evidence: `agent-systemd-lifecycle.log`, `agent-systemd-lifecycle-summary.json`.
- `centralized_vm_e2e.sh` + `centralized_vm_e2e.py` - live Agent-only systemd node, PostgreSQL 16.2 + Control Plane in isolated network namespace, real Hysteria 2 Core + client echo, Agent SIGKILL/stop data-plane survival, listener/port scan, second Agent process, server-scoped tasks, revocation.
  - Run: `wsl.exe -u root -d Ubuntu-24.04 -- bash /mnt/d/Project/hy/research/m12-evidence/final-verification/scripts/centralized_vm_e2e.sh`
  - Evidence: `centralized-vm-e2e.log`, `centralized-vm-e2e-summary.json`.
- `pg_profile_crash.sh` - real PostgreSQL 16.2 TLS/SCRAM/least-privilege runtime role, migration role DDL, private listener, runtime-role CP startup, immediate-stop crash recovery, durable/uncommitted operation+accounting rows, duplicate rejection, secret absence.
  - Run: `wsl.exe -d Ubuntu-24.04 -- bash /mnt/d/Project/hy/research/m12-evidence/final-verification/scripts/pg_profile_crash.sh`
  - Evidence: `pg-profile-crash.log`.
- `run_postgres_suite.sh` - real PostgreSQL 16.2 Go contract/migration/lock/centralized-profile suite.
  - Run: `wsl.exe -d Ubuntu-24.04 -- bash /mnt/d/Project/hy/research/m12-evidence/final-verification/scripts/run_postgres_suite.sh`
  - Evidence: `postgres-suite-final.log`.
- `run_final_resilience.sh` - rebuilds final source Linux binaries and reruns the real PostgreSQL CP + two independent Agent + authd outage/reconnect/TTL/accounting/revocation harness.
  - Run: `wsl.exe -d Ubuntu-24.04 -- bash /mnt/d/Project/hy/research/m12-evidence/final-verification/scripts/run_final_resilience.sh`
  - Evidence: `resilience-final.log`, `resilience-summary.json`.
- `run_final_race.sh` - full `go test -race -count=1 -p 4 ./...` on Linux with GCC/CGO (full package set; `-p 4` bounds concurrent package binaries on the disposable 3.7 GiB WSL VM).
  - Run: `wsl.exe -d Ubuntu-24.04 -- bash /mnt/d/Project/hy/research/m12-evidence/final-verification/scripts/run_final_race.sh`
  - Evidence: `go-test-race-linux.log`.

## Additional commands executed

- Windows full Go suite: `cd implementation && go test -count=1 -p 4 ./...` -> `go-tests-windows.log`.
- Linux formatting/vet/targeted checks (CGO=1): `gofmt -l .`, `go vet ./...`, targeted G-B12 proxy-fallback tests, Linux `TestAgentInstallRejectsUntrustedAndInsecureInputs`, CLI FD ownership test, full Linux CLI tests -> `gofmt-final.log`, `go-vet-final.log`, `g-b12-proxy-fallback.log`, `linux-install-test.log`, `go-test-cli-final.log`.
- Frontend: `cd implementation/web && npm run typecheck && npm run lint && npm test && npm run build` -> `frontend-*-final.log`.
- Signed artifact build: `scripts/release-build.ps1 -Channel agent -Version <version> -MinVersion <min> -OutputRoot <temp> -SigningKeyFile <temp disposable key>` for `1.0.0-m12` and `1.0.0-m12.1` with clean tree (`dirty=false`) -> `agent-release-build-v1.log`, `agent-release-build-v2.log`.
- Artifact verification: `go run ./scripts/release-tool verify --dir <bundle> --public-key <bundle/public.key>` -> `artifact-provenance.json`, `artifact-audit.log`, `artifacts/*/`.

## Notes

- No secrets, private keys, passwords, or live enrollment tokens are stored in this evidence directory.
- The M11.1 VPS `109.248.162.160` was not accessed or modified.
- No commit was pushed, no tag was created/modified, and no release was published.
