# H2MP Real-VPS Installation and Verification Report

Date: 2026-12-22
Target: Ubuntu 24.04 LTS VPS `109.248.162.160` (Mode A standalone)
Final installed release: `1.0.0-m11.1` (tag `v1.0.0-m11.1`, source commit
`f8c01fe07818fab9eb8750fe71c150df2e599373`)

## 1. Target and preflight

- Host: `109.248.162.160`, IPv4 reachable; IPv6 direct from the administrator
  host was not available.
- OS/architecture: Ubuntu 24.04 LTS, x86_64, kernel 6.8.
- Platform services: systemd 255, nftables 1.0.9 (matches the validated M11
  platform requirements).
- Capacity at preflight: 1 vCPU, 961 MB RAM, 10 GB disk (~7.5 GB free on
  `/var/lib`).
- Existing host state: no prior H2MP installation; SSH and loopback DNS were the
  only listeners; ports 80/443/8080/18080/24443/20000/29001 were free.
- Existing firewall: unrelated `table inet egress_guard` was present. H2MP did
  not modify it; final `nft list tables` shows only `table inet egress_guard`.
- SSH host keys were verified and pinned during preflight (no unconditional
  `StrictHostKeyChecking=no`):
  - ED25519 `SHA256:TveR6VPhJB5bPIC5sFWGHK2qjdXW0XtPyiwjQMW6MbE`
  - ECDSA `SHA256:ChcA+uU6VEuScxM2k84oNlILTUCyIlvrqMt5UqSItfU`
  - RSA `SHA256:r2fFdCZ/tYjnGbzj4F+ekJ76FLmKn9KC++pxhyXr6X8`

## 2. Deployment and defect found

The approved signed release `1.0.0-m11` was installed via the repository
`scripts/install-server.sh` wrapper (signed bundle + existing `h2mp-helper`
lifecycle), including first-run Owner login and password change, instance
creation, profile/user/subscription creation, and initial API/Core checks.

During the real installed-server certificate hot-reload test, the first attempt
failed with `core_config_write_failed` and rollback. Root-cause analysis showed
a real M11 defect:

- `h2mp-helper` enforces a 15-second request read timeout and closes idle
  Unix-socket connections.
- The Agent cached a helper connection and reused it after the helper had
  closed it. The first write of a later certificate/config operation was sent to
  the half-closed socket, failed, and was reported as `core_config_write_failed`.
- The operation rolled back successfully because the rollback opened a new
  helper connection, which explained why the helper log showed only rollback
  write IDs after the failure.

Fix (commit `f8c01fe07818fab9eb8750fe71c150df2e599373`):

- `internal/agent/helper.go`: close the helper connection after each RPC so
  every request uses a fresh connection and cannot reuse a connection dropped
  by the helper idle timeout.
- Added regression test `TestHelperSessionUsesFreshConnectionPerCall`.
- Published patch release `v1.0.0-m11.1` (no schema change; schema remains 9;
  original `v1.0.0-m11` release/tag left unchanged).
- Upgraded the VPS from `1.0.0-m11` to `1.0.0-m11.1` through
  `scripts/upgrade-server.sh --archive ...` using the approved
  `h2mp-helper upgrade` lifecycle. Pre-upgrade encrypted backup:
  `/var/lib/h2mp/backups/pre-upgrade-1.0.0-m11-20261222T024825Z.h2mpbak`.
  Pre-upgrade snapshot:
  `/var/lib/h2mp/upgrade-snapshots/pre-20261222T024825Z`.

Patch release verification:

- Manifest SHA-256:
  `53ffbfd96d2c207532df114664c9d4f364be9bb5c8236aef33cf774af8d943a7`
- Tar.gz SHA-256:
  `b7ddf50a219648c6f79a6d1b0fe04dd29d7cc4fec3bb2d9870de4171a77f2638`
- Ed25519 public key (existing M11 test identity):
  `b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`
- Public-key fingerprint:
  `SHA256:ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206`
- Two clean builds compared byte-for-byte: `DIFFERENCES=0`.
- Release published at
  <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m11.1>
  (prerelease, 10 digest-verified assets). Public unauthenticated download
  verification on the VPS passed with `scripts/install-server.sh --verify-only`.

## 3. Verification results

| Check | Result | Evidence |
|---|---|---|
| Platform/preflight and pinned host keys | PASS | `vps2-preflight.log` |
| Signed `1.0.0-m11` fresh install on VPS | PASS | `vps-evidence/install.log`, `post-install-state.log` |
| First-run Owner login and password change | PASS | `vps-evidence/first-run.log` |
| Instance config apply and real Core start on UDP 24443 | PASS | `vps-evidence/instance-setup.log`, `instance-check.log` |
| Initial API/Core E2E certificate hot reload | FAIL (defect found) | `vps-evidence/m11-api-core-e2e.log` (pre-patch failure), `cert-failure-*.log`, `helper-window.log` |
| Fix regression test (`TestHelperSessionUsesFreshConnectionPerCall`) and Agent tests | PASS | local Go test output; release build log |
| Reproducible release builds (two clean builds) | PASS (`DIFFERENCES=0`) | `vps-evidence/release-build-a.log`, `release-build-b.log`, `release-reproducibility.log` |
| Signature/hash/Core/SHA256SUMS/SBOM/BUILD-INFO verification | PASS | `vps-evidence/release-verify.log`, `release-tool-verify.json`, `upgrade-verify.log` |
| Upgrade `1.0.0-m11` → `1.0.0-m11.1` with pre-upgrade backup | PASS | `vps-evidence/upgrade.log` |
| Public GitHub release download/verify-only on VPS | PASS | `vps-evidence/public-release-download-verify.log` |
| Four fixed units + instance unit active/enabled | PASS | `vps-evidence/final-state.log`, `service-restarts.log` |
| `/healthz` and `/readyz` | PASS | `vps-evidence/final-state.log` |
| `h2mp-helper doctor --json` (34 checks) | PASS | `vps-evidence/final-state.log`, `service-restarts.log` |
| Custody modes, master key, DB, socket modes, panel loopback-only | PASS | `vps-evidence/final-state.log` |
| Real API/Core E2E after patch: owner login, health, Core echo, quota/accounting, certificate hot reload, firewall apply/observe/real nftables/rollback, port allocate/check/release, hopping apply/disable, audit redaction | PASS | `vps-evidence/m11-api-core-e2e.log` |
| Certificate hot reload after idle (>15 s since prior helper activity; unchanged Core PID, stable config hash, updated fingerprint) | PASS | `vps-evidence/m11-api-core-e2e.log`; helper log shows fresh `helper_peer` connections and successful write IDs `...-1-1`, `...-1-2` |
| Backup create/show/verify/preview/wrong-key rejection/isolated restore/restore-history | PASS | `vps-evidence/backup-restore.log` |
| Service restarts (authd, server, helper, agent, instance) and post-restart Core echo | PASS | `vps-evidence/service-restarts.log` |
| External Hysteria client over public UDP `109.248.162.160:24443` (TLS/auth/tunneled HTTP `/healthz` through real Core) | PASS | `vps-evidence/external-client.log` |
| Web panel login/dashboard/CSP/session/a11y via SSH tunnel (`http://localhost:18080`) | PASS (1 focused Playwright test) | `vps-evidence/playwright-installed-panel.log` |
| VPS journal/log/state secret scan | PASS | `vps-evidence/secret-scan.log` |
| Full Go suite, `go vet`, `gofmt`, static/secret/provenance checks | PASS | local test output; static-check PASS |
| Full M11 WSL operational harness re-run on `1.0.0-m11.1` | NOT VERIFIED | Only the prior `1.0.0-m11` release has the full WSL harness evidence; patch verification used full Windows Go suite + real VPS installed E2E |
| `go test -race ./...` | NOT VERIFIED | no GCC/CGO in project environment |
| ShellCheck | NOT VERIFIED | ShellCheck unavailable in environment |
| Public ACME staging/production issuance | NOT VERIFIED | M11 scope/known limitation |
| DNS-01 | BLOCKED | G-B16/OQ-19 |
| Panel public TLS runtime/ACME | DEFERRED | loopback HTTP + SSH tunnel only |
| Full-node/PostgreSQL disaster recovery | NOT IMPLEMENTED | M11 scope limitation |
| M12/M13 | NOT AUTHORIZED / NOT STARTED | — |

## 4. Current VPS state

- Installed release: `1.0.0-m11.1`, commit
  `f8c01fe07818fab9eb8750fe71c150df2e599373`, schema 9.
- Instance: `edge`, Core `v2.14.1` (pinned SHA-256 verified), listening on
  `0.0.0.0:24443`; stats endpoint loopback `127.0.0.1:29001`.
- Panel: loopback only `127.0.0.1:8080`; authd callback loopback `127.0.0.1:20000`.
- Firewall: only pre-existing `table inet egress_guard`; no leftover
  `table inet h2mp`.
- Owner password remains in root-only `/root/h2mp-owner-password` (mode `0600`);
  it is not printed in this report or logs. The one-time first-run secret file
  was removed after password change.
- Test fixtures remain under root-only `/root/h2mp-e2e` (mode `700`) for the
  installed test instance/user; no secret values are included in repository
  evidence.
- Temporary local copies of test secrets, SSH bridge/auth material, and WSL
  temporary client files were removed after testing.

## 5. Evidence index

All logs and JSON evidence are under `research/vps-evidence/`:

- `install.log`, `post-install-state.log`, `first-run.log` — initial signed
  install and first-run login.
- `instance-setup.log`, `instance-check.log` — instance/config/subscription.
- `m11-api-core-e2e.log` — final post-patch real installed API/Core E2E PASS.
- `cert-failure-diag.log`, `cert-failure-task.log`, `helper-window.log`,
  `m11-api-core-e2e.log` (pre-patch failure overwritten by final PASS log;
  diagnosis preserved in the cert-failure logs) — original defect evidence.
- `release-build-a.log`, `release-build-b.log`, `release-reproducibility.log`,
  `release-verify.log`, `release-tool-verify.json` — patch release build and
  verification evidence.
- `upgrade-verify.log`, `upgrade.log` — signed upgrade and pre-upgrade backup.
- `backup-restore.log` — backup/verify/preview/isolated restore tests.
- `service-restarts.log`, `final-state.log` — restart persistence, final
  health/doctor/custody/listener state.
- `external-client.log` — public UDP external Core client test.
- `playwright-installed-panel.log` — tunneled web panel test.
- `secret-scan.log` — VPS journal/log/state secret scan.
- `github-release-*.json`, `github-release-publish.log`, `git-push.log` —
  patch release publication evidence (no tokens/secrets).
- `firewall-before.nft` — pre-change host firewall snapshot (`inet egress_guard`).
