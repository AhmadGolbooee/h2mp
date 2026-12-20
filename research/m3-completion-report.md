# M3 Completion Report — Helper & System Operations

- **Status:** **M3 implementation complete within the authorized helper/system-operation scope; M4 NOT STARTED.**
- **Authorization:** M3 only. M4+ (Agent, operations engine, core integration, authd, users/accounting, backups, updates, frontend, MCP) was not started.
- **Preflight:** `research/m3-preflight-report.md` (no ADR/architecture change required; PoC schemas frozen as closed implementation schema).
- **Evidence:** `research/m3-evidence/README.md` and logs.
- **Repository base:** M2 + remediation at `b88d175`; M3 commits listed in §13.

## 1. Implemented functionality

- `h2mp-helper` root Unix-socket service (`cmd/h2mp-helper`, `internal/helper`):
  - strict newline-framed JSON RPC with closed operation/error enums, UTF-8/duplicate-key/depth/trailing-data/size validation;
  - protected socket directory (`0750`) and socket mode (`0600`/`0660`), stale/live socket handling, graceful removal;
  - Linux `SO_PEERCRED` UID/GID verification, including real cross-UID allow/deny tests;
  - per-connection request limits, frame/content limits, read/write/command timeouts, bounded concurrent connections, safe closed errors, no request payloads in logs;
  - bounded `diagnostics.read` only for the helper topic.
- Fixed allowlisted file writes:
  - `config.write` to `instances/<safe>.{yaml,yml,json}` mode `0640`;
  - `cert.write` to `certs/<safe>.{crt,pem}` mode `0640` / `certs/<safe>.key` mode `0600`;
  - SHA-256 content verification, root dir-fd/openat/`O_NOFOLLOW`/`O_EXCL`, temp+fsync+`renameat` atomic replace, owner/group/mode verification, symlink/traversal/NUL/backslash/absolute rejection.
- Allowlisted systemd lifecycle:
  - `service.start/stop/restart/reload/status` for derived `h2mp-instance@<safe-instance>.service`;
  - fixed absolute `/usr/bin/systemctl` argv, no shell/arbitrary unit;
  - command timeout, actual ActiveState/SubState/UnitFileState query and post-action verification.
- nftables foundation:
  - typed closed `FirewallRules` (filter/nat chains, hooks/priorities/policies, bounded rules, IPv4/IPv6 prefixes, loopback-only DNAT);
  - `firewall.snapshot/plan/apply/rollback` for `inet h2mp` only;
  - atomic `nft -f -`, auto-snapshot before apply, verify/rollback on failure, root-only snapshot store `0600`;
  - only the H2MP table is deleted/created; no global flush, other-table syntax, includes or resolver changes.
- Install slice:
  - embedded hardened units `h2mp-helper.service`, `h2mp-server.service`, `h2mp-instance@.service`;
  - `h2mp-helper install` creates fixed directories with root-owned modes and optionally fixed `h2mp`/`h2mp-agent` users; full installer/update remains M11.
- Build/test integration:
  - build scripts build `h2mp-helper` for Windows/Linux;
  - `scripts/m3-linux-tests.ps1` cross-compiles and runs root WSL systemd/nftables/peercred tests plus M2 Linux regression;
  - static constraints allow `os/exec` only under `internal/helper/` (fixed absolute systemctl/nft commands), `x/sys/unix` only under helper, and scoped `net`/`netip`/`syscall`/signal imports.

## 2. Exact files/components changed

| Area | Files |
|---|---|
| Helper core | `internal/helper/protocol.go`, `server.go`, `client.go`, `peercred_linux.go`, `peercred_other.go`, `files_linux.go`, `files_other.go`, `firewall.go`, `firewall_linux.go`, `firewall_other.go`, `systemd_linux.go`, `systemd_other.go`, `install.go` |
| Helper CLI | `cmd/h2mp-helper/main.go`, `cmd/h2mp-helper/main_test.go` |
| Units | `internal/helper/units/h2mp-helper.service`, `h2mp-server.service`, `h2mp-instance@.service` |
| Tests | `internal/helper/helper_test.go`, `root_linux_test.go`, `root_log_test.go`, `fuzz_test.go`; same-package protocol/firewall tests |
| Constraints | `internal/testutil/repo_constraints_test.go` (M3 layout/dependency/import scopes) |
| Build/test harness | `scripts/build.ps1`, `scripts/build.sh`, `scripts/m3-linux-tests.ps1`, `research/m3-evidence/run_m3_root_tests.sh`, `research/m3-evidence/systemd-analyze.sh` |
| Docs | `docs/helper-protocol.md`, `docs/development.md`, `docs/provenance-and-dependencies.md`, `docs/threat-model.md`, `deploy/README.md`, `ci/README.md` |
| Dependencies | `go.mod` (`golang.org/x/sys` now direct; version unchanged v0.51.0; no new module) |

No database schema/migration or M2 API/domain behavior changed. Existing M0/M1/M2 commits are preserved.

## 3. Privilege model and security boundaries

- Only `h2mp-helper` runs as root (production unit).
- `h2mp-server` unit runs as dedicated unprivileged `h2mp`; M3 does not add root behavior to server. Future Agent/authd/core units are not implemented in M3.
- Helper socket directory root-owned `0750`; socket `0600` by default or `0660` with a dedicated group; peer UID (and optional GID) from `SO_PEERCRED` must match configured values. Cross-UID tests cover both allowed unprivileged peer and root/non-configured denial.
- All privileged targets are fixed: files under `/etc/h2mp`, units `h2mp-instance@<instance>.service`, table `inet h2mp`, fixed `/usr/bin/systemctl` and `/usr/sbin/nft`. RPC cannot provide arbitrary executables, shell, unit names, paths, URLs, argv, or table names.
- Helper startup fails closed if not root, paths/socket modes are insecure, or fixed binaries are unavailable. No shell/subprocess uses caller strings; `exec.Command` is fixed absolute argv under `internal/helper/`.
- Helper logs only peer identity/op/id/outcome/duration/error code; request content/frames/params are not logged. Root log canary test passes.

## 4. RPC protocol implementation

- Closed ops: `ping`, `status.get`, `config.write`, `cert.write`, `service.{start,stop,restart,reload,status}`, `firewall.{snapshot,plan,apply,rollback}`, `diagnostics.read`.
- Frame max 256 KiB default, content max 128 KiB, depth 8, request/connection/command limits; newline framing.
- Exact top-level `{id,op,params}`; typed params with unknown-field rejection; request ID `[A-Za-z0-9_-]{1,64}`; instance `[a-z0-9][a-z0-9-]{0,31}`; snapshot IDs hex.
- Closed safe error codes; no echo of request content, filesystem paths, stack traces, or secrets.
- Malformed frames return an error and do not kill the helper; oversized/unterminated frames close the connection; stale/live socket handling is tested.
- Fuzz targets `FuzzDecodeStrictFrame`, `FuzzFirewallRules` run with seeds and short 2s campaigns; no panics/crashes.

## 5. System operations implemented

- File writes: fixed config/cert/key modes, ownership/group checks, content digest, symlink/traversal resistance, atomic durable replace.
- systemd: real root start/stop/restart/reload/status; failure (`ExecReload=/bin/false`) and timeout (`ExecStartPre=/bin/sleep` with short helper timeout) tests; active/inactive state verified; invalid instance rejected.
- nftables: typed dedicated table snapshot/plan/apply/rollback; root test seeds unrelated IPv4/IPv6 filter and NAT-like tables, applies/changes/rolls back H2MP rules, and asserts unrelated tables remain byte-identical; rollback to absent/previous exact state.
- Install slice: fixed directories/modes/ownership, optional fixed users, embedded hardened units; `systemd-analyze security --offline=yes` passed and scores: helper **3.8 OK**, server **4.6 OK**, instance **3.0 OK**.
- Not implemented in M3: `binary.swap`, Agent-facing helper client integration, full installer/update/uninstall, full M10 firewall application/port-hopping feature, core/authd integration.

## 6. Linux integration test results

Environment: WSL2 Ubuntu 24.04.5 root, systemd 255 running, nftables 1.0.9 installed test-only. Test logs:
- `research/m3-evidence/m3-root-tests.log` — root helper tests, `M3_ROOT_TEST_RC=0`:
  - socket modes/dir, peercred allow from real unprivileged UID 65534 via subprocess, root-to-agent denial, stale socket/concurrent requests, file modes/symlinks, install fixed modes, systemd-analyze, systemd start/status/restart/reload/failure/timeout/stop, nftables apply/change/rollback and unrelated IPv4/IPv6 filter+NAT preservation, log no-secret canary.
  - `TestHelperClientSubprocess` is intentionally skipped in the parent process (test-only opt-in); the cross-UID test launches it as the real unprivileged child and requires `CHILD_OK`.
- `research/m3-evidence/m3-linux-tests.log` — `scripts/m3-linux-tests.ps1`: M3 root tests PASS and M2 Linux SQLite/crypto/PostgreSQL 16.2 regression PASS (`LINUX_TEST_RC=0`).
- `research/m3-evidence/helper-root-tests.log` — standalone root helper run.
- `research/m3-evidence/systemd-analyze-security.log` — unit exposure scores.
- `research/m3-evidence/helper-version.log` — built Linux helper reports `0.3.0-m3`.

## 7. Negative security test results

- Socket: unauthorized/non-configured peer denied; cross-UID allowed peer succeeds; root peer denied when not configured; socket dir/socket modes checked; stale socket replaced; socket removed on stop; symlink/non-socket existing path rejected.
- RPC: empty/invalid UTF-8/garbage/duplicate key/deep nesting/trailing fields/top-level array/unknown op/params array/extra params/oversized frame rejection; malformed frame does not kill helper; request IDs validated.
- File: traversal/absolute/backslash/NUL/wrong extension/bad digest/digest mismatch/oversized content/symlink target/symlink directory rejected; outside files untouched; wrong modes/owner rejected or corrected to fixed modes.
- systemd: arbitrary instance rejected; failure/timeout handled; actual state verified; no shell/arbitrary unit.
- nftables: raw/global flush syntax cannot be represented; typed validation rejects invalid type/hook/priority/action/port/prefix/non-loopback DNAT; only `inet h2mp`; rollback restores exactly; unrelated v4/v6/NAT tables preserved.
- Helper logs: canary secret absent; structured request/result logs present.
- Static constraints: no shell patterns, `os/exec` allowed only helper, fixed command paths; `sh -c`/`syscall.Exec`/PowerShell/cmd patterns remain rejected.

## 8. M0/M1/M2 regression results

- `go test -count=1 ./...` Windows PASS (all packages; Windows PostgreSQL DB tests skip without DSN; root Linux-only tests skipped).
- `scripts/ci.ps1` PASS: gofmt, vet, full tests, fuzz seed, static/constraint/secret/provenance, build `h2mp`/`h2mp-server`/`h2mp-helper` Windows+Linux, placeholder manifest, M0 acceptance/regressions.
- `scripts/m3-linux-tests.ps1` reruns M2 Linux SQLite/crypto/PostgreSQL 16.2 suite: PASS (`LINUX_TEST_RC=0`), including M2 contracts, migrations, backfill, envelope/rewrap and F-1/F-2 remediation tests.
- **`go test -race ./...` NOT VERIFIED:** no GCC/CGO on Windows host or WSL; `go-test-race.log` records `-race requires cgo`/no GCC. Do not treat as PASS.

## 9. Gate-by-gate status

No unrelated gate was closed. Statuses are conservative and evidence-based.

| Gate | Status | Evidence / remaining |
|---|---|---|
| **G-B17** packaging/installer/distro matrix | **PARTIAL** | Hardened embedded unit templates, fixed users/dirs install slice, WSL Ubuntu root evidence; no signed bundle installer/updater, no Debian/RHEL/ARM matrix/upgrade/uninstall/reboot; full installer M11/G-C13/G-D03 |
| **G-C01** real systemd root operations/hardening | **PARTIAL** | Real WSL systemd start/stop/restart/reload/status/failure/timeout + actual state, allowlisted derived units, `systemd-analyze security` OK scores; CP/Agent stop leaves core serving and production unit install/reboot are M5/M11, not M3 |
| **G-C02** nftables dedicated table/preservation | **PARTIAL** | Root typed `inet h2mp` snapshot/plan/apply/rollback; unrelated IPv4/IPv6 filter+NAT tables unchanged; global flush unrepresentable; full port-hopping/Docker matrix/application firewall API/uninstall is M10 |
| **G-C03** cross-UID peercred/socket | **PASS** | Real root helper, socket dir/socket modes, allowed real UID 65534 subprocess, root denial, stale socket, removal; Linux WSL evidence |
| **G-C04** root modes/ownership/symlink | **PARTIAL** | Fixed config/key/cert modes/owner + install dirs + symlink rejection tests; posture scanner and M5/M10 ACME/cert/DB/master-key path coverage remain |
| **G-C07** Go helper parity/fuzz/negative | **PARTIAL** | WP4 parity, strict negative matrix, fuzz seeds/2s campaigns, symlink/openat, concurrency, no-shell, safe errors; race NOT VERIFIED and long fuzz campaign not run |
| G-C15 secret redaction/canary | **PARTIAL** | M2 audit/log/API + M3 helper log canary pass; task/backup/export/diagnostic surfaces remain later |
| G-C16 auth/RBAC/API integration | **PARTIAL** | M2 REST core + F-1/F-2 remain passing; step-up re-auth, CLI/UI matrix, race remain; M3 helper does not change admin API |
| G-B05/G-B14/G-B19/G-C08/G-C09 | **PARTIAL (unchanged)** | M3 helper adds no DB/schema/retention change; prior remaining criteria (verification job/PG role/escrow/purge/job/feature-table breadth) remain |
| G-B13/G-B18/G-C12 | **PASS (unchanged)** | No persistence/proxy/envelope changes; M2 evidence remains |
| FLM-04/EVO-02 firewall findings | **PARTIAL foundation** | Dedicated-table preservation/rollback evidence now exists; full port-hopping/Docker/install/uninstall matrix remains M10/M13 |
| FLM-01/EVO-01 modes, BLZ-03 root boundary | **PARTIAL** | Helper-only root, fixed modes/symlink tests, systemd hardening; M5/M10 cert/ACME and future Agent/authd process checks remain |

M3 implementation did not close gates merely because code compiles; full gate acceptance still has the listed remaining work.

## 10. Tests not executed / reasons

- `go test -race ./...` — **NOT VERIFIED**: no GCC/CGO on Windows or WSL; not installed by design.
- Full distro/VM matrix (Debian 12/RHEL 9/ARM, reboot/upgrade/uninstall) — not available; only WSL Ubuntu amd64.
- `h2mp-helper install --create-users` — not executed against host users to avoid modifying the environment; unit/dir install tested; fixed user creation code remains unverified in this pass.
- Production `h2mp-helper.service`/`h2mp-server.service` install/enable/start — units analyzed offline and transient instance units exercised; full installer/systemd install slice remains M11.
- Full M10 firewall port-hopping/Docker integration/uninstall — outside M3.
- `binary.swap`, Agent helper client, authd/core integration — outside M3 (M4/M5/M6).
- Long-duration fuzzing (only 2s short campaigns + seeds) — full campaign remains CI/release hardening.
- M2 Windows PostgreSQL tests skip without DSN; PostgreSQL is executed in WSL root runner.

## 11. Remaining limitations and risks

- WSL root/systemd/nftables is not a production VM or distro matrix; systemd/nftables versions/distro behavior beyond Ubuntu 24.04 remain unverified.
- Helper root process remains security-critical; race detector unavailable; full fuzz campaign/security review not completed.
- No posture check command for loose modes on all H2MP/ACME/DB/master-key paths; fixed helper writes test their own paths only.
- Full installer/update/uninstall, service-user creation execution, signed bundle flow and systemd install/reboot are deferred M11.
- Firewall engine is a foundation; M10 must integrate typed application rules, port hopping, uninstall/cleanup, Docker/NAT full matrix; M3 tests show table-only preservation.
- No `binary.swap`; no Agent/operations/core/authd integration; M3 cannot close M4+ gates.
- Helper snapshot files have no automatic retention/cleanup job; root-only state.
- Systemd timeout kills the systemctl client; a transient systemd job may continue briefly; test stops the test unit during cleanup.
- M3's `diagnostics.read` is helper-metadata only; no arbitrary/host diagnostics.

## 12. Dependency/license changes

- `golang.org/x/sys` v0.51.0 was already pinned/indirect from M1; M3 uses `golang.org/x/sys/unix` directly for `SO_PEERCRED`, dir-fd/openat/`O_NOFOLLOW`, fsync/renameat and stat checks. No new module/version; BSD-3-Clause; import restricted to `internal/helper/`.
- Go standard library only otherwise. No Redis/broker/frontend/extra runtime dependency. WSL systemd/nftables are test-only environment packages, not repository dependencies.

## 13. Git commits

- `4aaecbb` — M3: implement privileged helper RPC, file, systemd and nftables operations
- `5a471de` — M3: add helper docs, hardened units build/test harness and constraints
- `41dda8c` — M3: add completion report, preflight, evidence and progress log (`research/m3-preflight-report.md`, `research/m3-completion-report.md`, `research/m3-evidence/*`, `research/progress.md`).

Prior M0/M1/M2/remediation commits preserved; no history rewritten. Existing untracked fast-verification files remain untouched.

## 14. Scope confirmation

- **No M4+ functionality was implemented:** no Agent runtime, operations engine, Hysteria core management, authd, users/accounting/subscriptions, backups/restore, updates/installer full pipeline, frontend, certificates/ACME, firewall application feature, centralized deployment, or MCP.
- No architecture/ADR change, database schema/migration change, or unnecessary dependency.
- M3 implementation stops here. **M3 completion does not authorize M4; waiting for explicit user approval.**