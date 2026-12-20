# M3 Evidence Index — Helper & System Operations

- **Base:** M2 + remediation at `b88d175`; M3 commits `4aaecbb`, `5a471de`, plus evidence commit.
- **Preflight:** `research/m3-preflight-report.md`.
- **Report:** `research/m3-completion-report.md`.
- **Environment:** Windows Go 1.27.3 for portable tests; WSL2 Ubuntu 24.04.5 **root**, systemd 255 running, nftables 1.0.9 installed test-only for Linux root evidence. No production deployment is claimed.

## Logs

| File | Command / source | Result |
|---|---|---|
| `go-test-all-windows.log` | `go test -count=1 ./...` | PASS all packages on Windows. Root Linux-only tests are build-tagged and skipped on Windows; Windows PostgreSQL DB tests skip without `H2MP_TEST_POSTGRES_DSN`. Linux results are in `m3-linux-tests.log`. |
| `go-vet.log` / `gofmt.log` | `go vet ./...`; `gofmt -l .` | PASS (exit 0; no formatting issues). |
| `ci-windows.log` | `implementation/scripts/ci.ps1` | **CI: PASS**: gofmt, vet, full Go suite, fuzz seed, static/constraint/secret/provenance, build `h2mp`/`h2mp-server`/`h2mp-helper` Windows+Linux, placeholder manifest, M0 acceptance/regressions. Race step explicitly `NOT VERIFIED` (no GCC). |
| `m3-linux-tests.log` | `implementation/scripts/m3-linux-tests.ps1` (cross-compiles Linux test binaries; runs WSL root helper tests then M2 Linux regression script) | **M3 LINUX TESTS: PASS**; M2 SQLite/crypto/PostgreSQL 16.2 regression PASS (`LINUX_TEST_RC=0`). |
| `m3-root-tests.log` | `research/m3-evidence/run_m3_root_tests.sh` via `wsl -u root` with `H2MP_M3_ROOT_TESTS=1` | **PASS**, `M3_ROOT_TEST_RC=0`: strict RPC/fuzz seeds, local socket/peercred/file/mode tests, stale socket/concurrency, install modes, systemd-analyze, cross-UID allow/deny, real systemd start/status/restart/reload/failure/timeout/stop, nftables apply/change/rollback with unrelated IPv4/IPv6 filter+NAT preservation, helper log canary. |
| `helper-root-tests.log` | Standalone root helper test run | PASS (same root suite; reference log). |
| `systemd-analyze-security.log` | `research/m3-evidence/systemd-analyze.sh` (units copied to `/tmp`, mode 0644, `systemd-analyze security --offline=yes`) | Helper **3.8 OK**, server **4.6 OK**, instance **3.0 OK** exposure; hardening directives applied. |
| `fuzz-decode.log` | `go test -run='^$' -fuzz=FuzzDecodeStrictFrame -fuzztime=2s ./internal/helper` | PASS; ~35k executions, no crash. |
| `fuzz-firewall.log` | `go test -run='^$' -fuzz=FuzzFirewallRules -fuzztime=2s ./internal/helper` | PASS; ~132k executions, no crash. |
| `go-test-race.log` | `go test -race -count=1 ./...` | **NOT VERIFIED** — `go: -race requires cgo`/no GCC; exit 2. |
| `gcc-check.log` | WSL `command -v gcc`; Windows `where.exe gcc` | No GCC available; no installation attempted. |
| `helper-version.log` | `wsl -u root .../dist/h2mp-helper version` | `0.3.0-m3` built Linux binary runs. |
| `run_m3_root_tests.sh` | Root runner script | reusable M3 root harness (expects `dist/helper.test` cross-compiled; script `scripts/m3-linux-tests.ps1` builds it). |
| `systemd-analyze.sh` | Unit security analysis script | reusable offline systemd hardening analysis. |

## Root test notes / skips

- `TestHelperClientSubprocess` appears as **SKIP** when the parent test process scans tests; it is an opt-in subprocess helper. The cross-UID test launches it as the real unprivileged UID 65534 child and requires `CHILD_OK`; the cross-UID allow/deny test **PASSES**.
- Linux root tests are opt-in (`H2MP_M3_ROOT_TESTS=1`) and only run as root; Windows test results do not claim Linux root validation.
- Windows `internal/store/postgres` DB tests skip without a DSN; PostgreSQL 16.2 is covered by the WSL M2 regression inside `m3-linux-tests.log`.
- No test reported as PASS when skipped.

## Negative/security coverage demonstrated

- Socket dir/socket mode, stale socket, live socket refusal, socket removal on stop.
- Real peercred: allowed unprivileged UID 65534 subprocess; root client denied when not configured; root configured allow.
- Strict frame fuzz/negative: invalid UTF-8, garbage, duplicate keys, depth, top-level array, unknown ops, params types/extra fields, frame/content bounds, malformed frames not killing helper.
- File confinement: fixed modes `0640`/`0600`, owner verification, digest mismatch, traversal/NUL/backslash/absolute/extension, symlink file/dir escape, outside file untouched.
- systemd: allowlisted unit derivation, real state verification, failure and timeout, invalid instance rejection, transient unit cleanup.
- nftables: typed table-only model, atomic apply, snapshot/rollback, unrelated IPv4/IPv6 filter and NAT-like tables preserved byte-for-byte; no global flush representation.
- Helper logs: content canary absent, structured `helper_request`/`helper_result` present.
- Static constraints: `os/exec` only `internal/helper/` (fixed absolute systemctl/nft), `x/sys/unix` only helper, shell patterns (`sh -c`, `syscall.Exec`, PowerShell/cmd) rejected.

## Limitations / not executed

- Full Debian/RHEL/ARM VM distro matrix, signed installer/update/uninstall and reboot persistence are not available; only WSL Ubuntu root evidence.
- `install --create-users` was not executed against host users; directory/unit install and fixed modes were tested.
- Production units were analyzed/transiently exercised, not installed/enabled as services; full installer/systemd install remains M11.
- Full M10 firewall port-hopping/Docker matrix and application firewall API remain later.
- `binary.swap`, Agent/helper client integration, authd/core, backups/updates/frontend/MCP are out of M3.
- Long fuzz campaigns and race detector are not verified locally; only short fuzz campaigns/seeds.

## Scope

Only M3 helper/system-operation code, tests, units, docs, scripts and evidence changed. No M4+ functionality, no database schema/migration change, no ADR/architecture change, no unnecessary dependency. Existing fast-verification untracked files were preserved.