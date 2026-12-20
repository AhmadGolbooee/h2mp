# M5 Evidence Index — Official Hysteria Core Integration

- **Base:** M4 at `8091113`.
- **Preflight:** `research/m5-preflight-report.md`.
- **Completion report:** `research/m5-completion-report.md`.
- **Implementation commits:** `da82223` (core pin/config/cert/stats + build scripts), `6a80bea` (helper core ops/binary/unit), `7d4079c` (domain/store/ops/app/api/agent/agentgw M5 integration), `0342091` (docs/provenance/constraints/M5 harness); evidence/report commit follows.
- **Environment:** Windows Go `1.27.3` amd64 for portable tests/reproducible Core build; WSL2 Ubuntu 24.04.5 root, systemd 255, nftables 1.0.9 for Linux tests; PostgreSQL 16.2 portable in WSL for dual-dialect regression. No production deployment claim.

## Core provenance logs

| File | Source | Result |
|---|---|---|
| `core-build-repro.log` | `implementation/scripts/build-core.ps1` run twice from independent temp archives | PASS both builds: source commit `9e099131c474a699d2c310bab676d0d717c497f0` / v2.14.1, artifact sha256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size `25313440`, identical digest |
| `core-version.log` | pinned source `git rev-parse/status/tags/remote` + `hysteria version` of built binary under WSL | Clean pinned commit/tags; version `v2.14.1`, BuildDate `2026-12-15T21:57:24Z`, BuildType `release`, Toolchain `go1.27.3`, CommitHash pin, linux/amd64, pinned quic-go |
| `systemd-analyze-security.log` | `wsl -u root bash research/m5-evidence/systemd-analyze.sh` | agent **2.6 OK**, helper **3.8 OK**, instance **3.0 OK**, server **4.6 OK** offline exposure |
| `gcc-check.log` | `go version`; Windows `where.exe gcc`; WSL gcc check | Go `1.27.3 windows/amd64`; gcc unavailable on Windows/WSL |

## Test logs

| File | Command / source | Result |
|---|---|---|
| `gofmt.log` | `gofmt -l .` | PASS (no files listed, `gofmt_exit=0`) |
| `go-vet.log` | `go vet ./...` | PASS (`vet_exit=0`) |
| `go-test-all-windows.log` | `go test -count=1 ./...` | PASS (`test_exit=0`) all packages including `internal/core`, M5 app/api/ops/agent/agentgw/helper/store tests. Windows PostgreSQL DB tests skip without DSN; PostgreSQL coverage below. |
| `ci-windows.log` | `implementation/scripts/ci.ps1` | **CI: PASS** (`ci_exit=0`) — gofmt/vet/full tests/fuzz seed/static/constraint/secret/provenance/build M0–M4 binaries/M0 acceptance; race explicit **NOT VERIFIED** |
| `go-test-race.log` | `CGO_ENABLED=1 go test -race -count=1 ./...` | **NOT VERIFIED** — `cgo: C compiler "gcc" not found`, `race_exit=1`; no GCC/CGO available |
| `m5-linux-tests.log` | `implementation/scripts/m5-linux-tests.ps1` | **M5 LINUX TESTS: PASS** (`m5_linux_exit=0`): reproducible core build PASS; Linux core/agent/agentgw portable tests PASS; WSL root `TestM5CoreHelperFileModesAndBinaryVerify` PASS and `TestM5OfficialCoreEndToEnd` PASS with actual pinned Core binary/systemd/helper/Agent/CP (details below). |
| `m4-regression-linux.log` | `implementation/scripts/m4-linux-tests.ps1` | **M4 LINUX TESTS: PASS** (`m4_regression_exit=0`) — portable agent/agentgw + real peercred/helper e2e regression. |
| `m3-regression-linux.log` | `implementation/scripts/m3-linux-tests.ps1` | **M3 LINUX TESTS: PASS** (`m3_regression_exit=0`) — M3 root helper/systemd/nftables/peercred PASS; M2 SQLite/crypto/PostgreSQL 16.2 regression PASS including `M5CoreInstanceAndConfigContracts` on SQLite and PostgreSQL; `LINUX_TEST_RC=0`. |

## Real pinned-Core E2E coverage (`TestM5OfficialCoreEndToEnd`)

- Installs/verifies pinned Core at fixed `/usr/local/lib/h2mp/hysteria` path via helper `InstallCore`, installs production `h2mp-instance@.service` template transiently, creates dedicated `hysteria` user, runs helper/socket/Agent/CP with real systemd.
- Applies config via CP `app.Service` → ops engine → Agent poll/ack/result → desired-state peercred endpoint → helper atomic writes → systemd restart → loopback `/traffic` health gate.
- Verifies file owners/modes: instance dir `0750 root:hysteria`, config `0640 root:hysteria`, tls dir `0700 hysteria:hysteria`, cert/client-ca `0640 root:hysteria`, key `0600 hysteria:hysteria`; config loopback stats, strict SNI, no `insecure:true`.
- Core process is unprivileged UID `hysteria`; `/proc/<pid>/environ` contains `HYSTERIA_DISABLE_UPDATE_CHECK=1`; cmdline includes `--disable-update-check` and fixed config path; unit template contains flag+env assertion.
- Official Core client connects with `tls.ca` (self-signed cert CA, SNI localhost, `insecure` absent/false) and echoes payload through Core TCP forwarding.
- Loopback stats: `core.NewStatsClient` observes `/traffic` cumulative traffic (`user` tx/rx ≥ payload), wrong secret returns `stats_unauthorized`, raw request without auth returns HTTP 401, non-loopback interface connection refused, config listen is `127.0.0.1:<port>`; no `/online`/`/dump/streams` route/client and no clear query in code.
- Startup failure rollback: revision 2 targets an occupied UDP port; Core fails bind; Agent restores revision 1 files, restarts previous config, health check passes, operation fails with `rolled_back:true`, instance active config remains generation 1, old data plane healthy.
- First-apply failure: occupied UDP port on new instance; task fails with `rolled_back:false`; unit not active (no orphan Core process).
- Lifecycle: restart changes Core MainPID and remains healthy; stop -> instance stopped; start -> running/healthy; status observation; SIGKILL unexpected exit -> systemd Restart=on-failure recovers with new PID/status/stats.
- Core survives CP/Agent/helper stop: after stopping client, Agent runtime, adapter and helper, unit remains active; new official client process echoes payload and stats still works.
- Secret canaries (auth password/stats secret) absent from helper/server/agent logs, Agent status, audit metadata; audit chain verified and M5 audit actions present.

Helper M5 root test additionally verifies tampered source rejected by `InstallCore`, installed binary mode `0755`, helper core ops path/mode/owner (`0750/0640/0700/0600`), digest mismatch/unknown filename/traversal/symlink directory rejection without outside write, and `core.binary.verify` success + tampered installed binary `digest_mismatch`.

## NOT VERIFIED / skipped

- `go test -race ./...` **NOT VERIFIED** (no GCC/CGO); no pass claimed.
- Windows PostgreSQL DB tests skip without `H2MP_TEST_POSTGRES_DSN`; PostgreSQL 16.2 regression is in `m3-regression-linux.log`.
- Root M5/M4 tests are opt-in (`H2MP_M5_ROOT_TESTS=1`/`H2MP_M4_ROOT_TESTS=1`); other harnesses list them SKIP. They ran explicitly and PASS in `m5-linux-tests.log`/`m4-regression-linux.log`.
- `TestM4GWChild` is test-only subprocess marker; parent M4 cross-UID test PASS.
- Not executed: remote M12 enrollment/mTLS/rotation/revocation/proxy matrix; M6 authd HTTPS callback E2E; M7 accounting/quota/session/kick; full distro/arch VM/installer/user-creation matrix; signed upstream release artifact verification; long fuzz campaigns; full host posture scanner (M11).

## Scope

Only M5 official Core integration (pin/build/config/cert/stats foundation, helper core ops, desired-state, M5 operations/Agent execution, instance service/API, unit/docs/tests/evidence) changed. No schema migration, no ADR/architecture change, no new H2MP Go module dependency, no M6+ functionality. Existing untracked M2 fast-verification files preserved untouched.
