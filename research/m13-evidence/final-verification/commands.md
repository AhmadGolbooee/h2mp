# M13 Verification Commands and Harnesses

All commands use disposable local environments only. No command targets
`109.248.162.160` or production infrastructure.

## Full suites and static checks

- Windows: `cd implementation && go test -count=1 -p 4 ./...` -> `go-tests-windows.log`
- Linux race: `wsl.exe -d Ubuntu-24.04 -u x -- bash /mnt/d/Project/hy/research/m13-evidence/final-verification/scripts/run_m13_race.sh` -> `go-test-race-linux.log`
- `gofmt -l .`, `go vet ./...`, `powershell -File scripts/static-check.ps1` -> `gofmt-final.log`, `go-vet-final.log`, `static-check.log`
- Frontend: `cd implementation/web && npm run typecheck && npm run lint && npm test -- --run && npm run build` -> `frontend-*-final.log`
- Security subset: `scripts/run_m13_security_subset.sh`; dependency scan `scripts/run_m13_govulncheck.sh` + `go mod verify` + `npm audit --omit=dev --json`.

## Signed release candidate and artifact audit

- Clean-tree builds (source `a9b4d17...`, build date `2026-12-23T00:00:00Z`):
  `scripts/release-build.ps1 -Version 1.0.0-m13 -Channel standalone -OutputRoot <a|b>` (twice); `-Version 1.0.0-m13 -Channel agent`; `-Version 1.0.0-m13.1 -Channel standalone/agent`.
- Verify: `go run ./scripts/release-tool verify --dir <bundle> --public-key <trusted.pub>` -> `artifact-audit.log`, `artifacts/`.
- Reproducibility comparison -> `reproducibility.log`.

## Standalone Mode A and distro matrix

- Full E2E (M11.1→M13 upgrade, backup/restore, clean-host DR):
  `wsl.exe -d Ubuntu-24.04 -u root -- bash .../scripts/m13_standalone_e2e.sh <m11.1.tar.gz> <m11.pub> <m13.tar.gz> <m13.pub> <v2.tar.gz> <release-tool-linux>` -> `standalone-e2e.log`.
- Distro matrix per WSL2 distro (`Ubuntu 24.04`, `m13-ubuntu2204`, `m13-debian12`, `m13-rocky9`):
  `bash .../scripts/m13_distro_matrix.sh <label> part1 <v1.tar.gz> <v2.tar.gz> <trusted.pub>`;
  `wsl --terminate <distro>` (or `wsl --shutdown` for Ubuntu 24.04);
  `bash .../scripts/m13_distro_matrix.sh <label> post` -> `distro-<label>-{part1,post}.log`.
- Browser: `scripts/m13_browser_setup.sh`, relay `scripts/m13_start_relay.sh`, then from `implementation/web` with `H2MP_E2E_BASE_URL=http://127.0.0.1:18080 H2MP_E2E_EXTERNAL_SERVER=1 H2MP_E2E_PASSWORD=... npx playwright test` -> `playwright-installed-panel.log`.

## Mode B / PostgreSQL / resilience

- Agent-only lifecycle: `scripts/m13_agent_live_lifecycle.sh` -> `agent-systemd-lifecycle.log`, summary JSON.
- Centralized VM E2E: `scripts/m13_centralized_vm_e2e.sh` -> `centralized-vm-e2e.log`, summary JSON.
- Resilience: `wsl -u x ... scripts/run_m13_resilience.sh` -> `resilience-final.log`, `resilience-summary.json`.
- PG suite/profile/closure: `run_m13_postgres_suite.sh`, `m13_pg_profile_crash.sh`, `m13_pg_closure.sh` -> `postgres-suite-final.log`, `pg-profile-crash.log`, `postgres-backup-restore-pitr.log`.

## Posture, TLS/port scan, disk-full, storage, performance

- Posture/TLS/port: `scripts/m13_posture_tls.sh` -> `posture-tls-port-scan.log`, `posture-static-scan.log`.
- Disk-full: `scripts/m13_disk_full.sh` -> `disk-full.log`.
- Storage: `scripts/run_m13_storage.sh` -> `storage-growth.log`, `storage-growth-{sqlite,postgres}.json`.
- Benchmarks: `scripts/run_m13_benchmarks.sh`, `scripts/run_m13_authd_bench.sh` -> `benchmark-*.log`, `benchmark-environment.txt`.
- Fuzz: 3-second each for `FuzzDecodeManifest`, `FuzzCompileNeverEscapesTypedModel`, `FuzzM10DomainAndEmailValidators`, `FuzzM10HoppingValidatorNeverPanics`, `FuzzDecodeStrictFrame`, `FuzzFirewallRules`, `FuzzDecodeStrict` -> `fuzz-short.log`.

## Notes

- Disposable WSL2 rootfs distros were imported only for the matrix and
  unregistered after verification; temporary netns/tmpfs/PG clusters and test
  files were cleaned up. No production VPS or real credentials were used.
