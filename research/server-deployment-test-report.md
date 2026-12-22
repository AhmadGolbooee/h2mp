# Standalone Server Deployment Test Report — M11

Date: 2026-12-22. Environment: disposable WSL2 Ubuntu 24.04.5 LTS root
(systemd 255, nftables 1.0.9), Windows host with Go 1.27.3. No production
server, DNS, real firewall, production certificate or production ACME CA was
contacted or modified. All tests used disposable state and the final rewritten
release `1.0.0-m11` (source commit
`88eaf677b912970e1abe0bd20bc9f1850ad5d64e`, manifest SHA-256
`26d24390b2802dadb173185093d9702d8a2a34905716a6e8802119c9d5d48f45`, tar.gz
SHA-256 `927decac21b8e6d946bf35d64350bd49d1005e41ace46b01d8b109130e3cf361`).

## 1. Deliverables under test

- `scripts/install-server.sh` (download/verify signed release + invoke approved
  `h2mp-helper install` lifecycle)
- `scripts/upgrade-server.sh` (verified upgrade + explicit break-glass rollback)
- `scripts/doctor-server.sh` (posture/health wrapper)
- `scripts/backup-server.sh` (encrypted manual backup with key via env/fd/hidden
  prompt, never argv)
- `scripts/lib/common.sh` and `scripts/lib/verify-release.py` (pinned public
  key/fingerprint, OpenSSL 3 Ed25519 manifest verification, all artifact
  hash/size/mode/Core/SHA256SUMS/BUILD-INFO/SBOM checks)
- `README.md`, `docs/deployment/standalone-server.md`, root `.gitignore`,
  `.gitattributes`
- Existing M11 approved lifecycle: `h2mp-helper install|upgrade|uninstall|doctor`,
  `h2mp backup|restore|update`, systemd units, pinned Hysteria Core v2.14.1.

## 2. Script static validation (`research/publication-evidence/logs/script-validation.log`)

- `bash -n` passed for all deployment/evidence shell scripts (`common.sh`,
  `install-server.sh`, `upgrade-server.sh`, `doctor-server.sh`,
  `backup-server.sh`, `run_m11_e2e.sh`).
- Python syntax/compile passed for `verify-release.py` and `m11_api_e2e.py`.
- Independent `verify-release.py` verification of extracted final bundle:
  `VERIFIED version=1.0.0-m11 commit=88eaf67... manifest_sha256=26d243... public_key_fingerprint_sha256=ee3236...`.
- `shellcheck` was **not available** in the disposable WSL image
  (`SHELLCHECK_UNAVAILABLE`); `bash -n` plus manual security review and runtime
  tests were used. This is recorded honestly, not claimed as shellcheck PASS.
- Secret scan of working tree and reachable history found no actual `.env`
  token, signing key seed, GitHub/AWS token or private key; see
  `research/github-secret-scan-report.md` and
  `research/publication-evidence/logs/secret-scan-prepublication.log`.

## 3. Deployment wrapper test suite (`run_server_deploy_tests.sh`)

Command: `run_server_deploy_tests.sh <h2mp-1.0.0-m11-linux-amd64.tar.gz>
<disposable-signing.key> <release-tool-linux>` as root in disposable WSL2.
Result: **`SERVER DEPLOYMENT TESTS: PASS=23 FAIL=0`** (exit 0); full log:
`research/publication-evidence/logs/server-deployment-tests.log`.

### 3.1 Release verification negative/positive tests (8 PASS)

1. Valid signed final release archive: accepted; signature, all artifact
   hashes/sizes/modes, exact file set, Core v2.14.1 pin, version `1.0.0-m11`,
   SHA256SUMS, BUILD-INFO (`dirty=false`), SBOM cross-checks verified.
2. Invalid manifest signature: rejected (`manifest Ed25519 signature verification failed`).
3. Modified artifact: rejected (`artifact size mismatch`).
4. Missing artifact (`sbom.json` removed): rejected (`bundle file set mismatch`).
5. Wrong version (validly re-signed as `1.0.0-m10` with the test key): rejected
   (`manifest version mismatch`).
6. Wrong platform architecture (validly re-signed `arch=arm64`): rejected
   (`manifest arch mismatch`).
7. Wrong Core identity metadata in signed BUILD-INFO: rejected
   (`BUILD-INFO Core identity mismatch`).
8. No host mutation (`/etc/h2mp`, `/var/lib/h2mp` absent) after all failed
   verifications.

### 3.2 Platform, dependency and privilege rejection (4 PASS)

- Wrong architecture: fake `uname` (`aarch64`) in private mount namespace →
  rejected `unsupported CPU architecture`.
- Unsupported distribution: Debian 12 `/etc/os-release` bind-mounted in private
  mount namespace → rejected `unsupported Linux distribution`.
- Missing dependency: non-executable file bind-mounted over `/usr/bin/curl` →
  rejected `required dependency missing: curl`.
- Insufficient privileges: non-root user `x` running install without
  `--verify-only` → rejected `must run as root` before host mutation.

### 3.3 Fresh install via `install-server.sh` (3 PASS)

- Fresh install from the final signed archive using local `--archive` (no
  production/GitHub token used in WSL); script verified signature/assets/Core/
  version and invoked approved signed-bundle `h2mp-helper install`.
- Result `INSTALLED version=1.0.0-m11 schema=9`, `services_started=True`,
  `DOCTOR_OK`, four fixed units active, `/healthz` and `/readyz` reachable,
  server unit pins loopback `--listen 127.0.0.1:8080`, all required Unix
  sockets exist with mode `0660`, master key `0600 h2mp:h2mp`.
- One-time secret delivered only to root-only `0600` file; output/log scan
  confirmed the secret was **not** printed/leaked. Repeated/resume checks
  preserved the secret file unchanged.
- Ordinary non-root user `x`: CLI login with one-time secret via stdin,
  password change via fd, re-login, `status` (`"status": "ok"`), `doctor` passed.
- `doctor-server.sh --json` and human mode passed.

### 3.4 Repeated install and interrupted-install resume (2 PASS)

- Repeated `install-server.sh` with same archive/secret path: succeeded;
  `already_initialized=True`, `bootstrapped=False`, no new secret; master key
  and secret file hashes unchanged.
- Simulated interrupted install (services stopped; metadata, one unit and one
  binary removed) then re-run `install-server.sh`: resumed without resetting
  DB/master key/credentials; CLI login and doctor passed.

### 3.5 Backup/upgrade/rollback wrappers (3 PASS)

- `backup-server.sh --recovery-key-fd 3 --verify`: created encrypted manual
  backup (`status: completed`), verified it via CLI, no recovery-key leakage in
  output/log (`grep` of generated log for key value returned nothing).
- `upgrade-server.sh --archive final.tar.gz`: created verified encrypted
  pre-upgrade backup and snapshot dir; `UPGRADED from=1.0.0-m11 to=1.0.0-m11
  schema=9`, services healthy, doctor passed, CLI login passed.
- `upgrade-server.sh --rollback --backup ... --snapshot-dir ... --confirm`:
  restored pre-upgrade snapshot/encrypted DB, services/health/doctor/CLI login
  passed.

### 3.6 Uninstall retention/reinstall/purge (2 PASS)

- Default `h2mp-helper uninstall --json` removed application/runtime/units/
  binaries while preserving DB/master key/config; reinstall wrapper reused
  preserved installation (`already_initialized=True`), CLI login and doctor
  passed.
- Explicit purge with `--confirm-purge` removed H2MP assets; disposable host
  reset.

## 4. Full M11 operational integration regression (final release)

Command: `implementation/scripts/m11-linux-tests.ps1 -BundleTar
<final.tar.gz> -PublicKey <pinned public.key> -SigningKey <test key>`.
Result: **`M11 LINUX TESTS: PASS`** (exit 0); summary log:
`research/publication-evidence/logs/m11-linux-tests.log` and individual logs
under `research/publication-evidence/logs/m11-evidence/`.

Verified on the installed final release (disposable WSL2 root):

- Linux install/release unit tests incl. rollback failure paths and schema
  v8→v9 migration; Linux Agent/AgentGW tests; M0–M10 regression binaries;
  PostgreSQL 16.2 contracts/migrations (`LINUX_TEST_RC=0`); isolated-netns root
  firewall; real pinned Core hopping E2E.
- Missing artifacts test: N/A (covered wrapper tests).
- Installed E2E: negative install/upgrade cases, fresh/idempotent/interrupted
  install, custody/canary/tamper/socket checks, systemd verify/security,
  real pinned Core echo/accounting/quota/subscription delivery/certificate
  hot reload (PID unchanged)/managed firewall apply-observe-real nftables-
  rollback/port check/hopping apply-disable; authd/CP/Agent/Helper outage
  survival; SIGKILL/WAL recovery; CLI + offline backup/restore; same-version
  upgrade with encrypted pre-upgrade backup and real Core echo; purge/default
  uninstall retention/reinstall; clean-host restore drill (separate master-key
  escrow, Agent identity re-bootstrap, instance config re-apply).
- Playwright against real installed panel: **5 passed** (M10 network spec +
  M9 platform specs, CSP/cookies/keyboard/mobile/users/groups/notes/backups/
  settings/logs/analytics/security/audit/Axe no serious/critical).
- Actual WSL `wsl --shutdown`/relaunch: fixed units active/enabled, Core
  `h2mp-instance@e2e-node` active/enabled, health ok, real pinned Core echo;
  then disposable host cleanup. This verifies WSL2 service persistence only;
  bare-metal/VPS boot is not independently verified.

## 5. Windows/full regression and frontend

- `gofmt -l .` clean, `go vet ./...` RC=0, `go test -count=1 ./...` RC=0,
  `static-check.ps1` PASS, `ci.ps1` **CI: PASS** (logs in
  `research/publication-evidence/logs/`).
- Frontend: `npm run typecheck`, `npm run lint`, `npm test` (5 files/23 tests),
  `npm run build` all passed.
- `CGO_ENABLED=1 go test -race ./...`: **NOT VERIFIED** — gcc/CGO missing
  (`runtime/cgo` build failure); not a product test failure.

## 6. Live GitHub Release download test

The owner published the repository/release publicly on 2026-12-22. With the
updated wrapper (no credential required for public releases; optional hidden
read-only token fallback for private forks/mirrors), running:

```bash
sudo bash scripts/install-server.sh --verify-only
```

in disposable WSL2 downloaded the actual `v1.0.0-m11` asset through the GitHub
Releases API, extracted it, and verified the pinned Ed25519 signature, all
artifact hashes/sizes/modes, exact file set, Core pin, version, SHA256SUMS,
BUILD-INFO and SBOM: **PASS**; no token was used and the host was not mutated.
Log: `research/publication-evidence/logs/public-release-download-test.log`.
The remote uploaded tar.gz was also downloaded independently and verified
against the pinned key (`remote-release-asset-verification.log`). The
private-token fallback branch was not exercised live because the repository is
public; it remains implemented/documented for private forks/mirrors.

## 7. Not executed / limitations

- **Private-token download fallback**: not exercised live (repository is
  public; no write token was placed on the WSL host). Public release download
  was tested live and passed; token fallback uses the same curl code path with a
  mode-0600 temporary config and hidden input.
- **ShellCheck**: not installed in WSL; unavailable (NOT VERIFIED). `bash -n`
  and runtime/security tests passed.
- **Bare-metal/VPS deployment**: not performed; no production server host was
  provided/authorized. Explicitly not claimed; platform validation remains
  Ubuntu 24.04 amd64 WSL2 only.
- **External network/ACME/production DNS/firewall**: not contacted/modified.
- **M12/M13**: not implemented/authorized; no claim of final product hardening.

## 8. Re-run after public visibility / optional-token wrapper update

After the owner made the repository public and the wrapper was updated to allow
unauthenticated public release downloads (optional token fallback for private
mirrors), `run_server_deploy_tests.sh` was re-run against the final release
archive: **PASS=23 FAIL=0** (see `logs/server-deployment-tests.log`), and the
live public download test above passed (`public-release-download-test.log`).
