# M4 Evidence Index — Local Agent & Operations

- **Base:** M3 at `983f414`.
- **Preflight:** `research/m4-preflight-report.md`.
- **Report:** `research/m4-completion-report.md`.
- **Implementation commits:** `16980fc` (protocol/ops/store), `e78aa39` (Agent runtime/adapter/operations API), `debad45` (unit/wiring/build/docs/constraints); this evidence/report commit follows.
- **Environment:** Windows Go 1.27.3 amd64 for portable tests; WSL2 Ubuntu 24.04.5 root, systemd 255, nftables 1.0.9 (test-only) for Linux protocol/peercred/helper integration; PostgreSQL 16.2 portable in WSL for dual-dialect regression. No production deployment is claimed.

## Logs

| File | Command / source | Result |
|---|---|---|
| `gofmt.log` | `gofmt -l .` | PASS (no files listed, `gofmt_exit=0`). |
| `go-vet.log` | `go vet ./...` | PASS (`vet_exit=0`). |
| `go-test-all-windows.log` | `go test -count=1 ./...` | PASS all packages (`test_exit=0`), including new agent/agentgw/agentproto/ops and changed api/server/store/testutil/helper. Windows PostgreSQL DB tests skip without `H2MP_TEST_POSTGRES_DSN`; PostgreSQL coverage is in `m3-regression-linux.log`. |
| `ci-windows.log` | `implementation/scripts/ci.ps1` | **CI: PASS** — gofmt, vet, full tests, fuzz seed, static/constraint/secret/provenance, build `h2mp`/`h2mp-server`/`h2mp-helper`/`h2mp-agent` (Windows+Linux), placeholder manifest, M0 acceptance. Race explicitly **NOT VERIFIED** (no gcc). |
| `go-test-race.log` | `CGO_ENABLED=1 go test -race -count=1 ./...` | **NOT VERIFIED** — `cgo: C compiler "gcc" not found`, `race_exit=1`; no gcc on Windows host or WSL (`gcc-check.log`). |
| `fuzz-agentproto.log` | `go test -run='^$' -fuzz=FuzzDecodeStrict -fuzztime=2s ./internal/agentproto` | PASS (~67k executions, 168 interesting, no crash; `fuzz_exit=0`). Short campaign only. |
| `m4-linux-tests.log` | `powershell -File scripts/m4-linux-tests.ps1` | **M4 LINUX TESTS: PASS** (`m4_linux_exit=0`): Linux `agent.test` + `agentgw.test` PASS; WSL root `TestM4LocalAgentHelperEndToEnd` PASS with real helper socket/peercred/typed ping+diagnostics+echo+canary checks; `TestM4AgentGatewayPeerCredCrossUID` PASS with real UID 65534 allowed child (`M4_CHILD_OK`) and root denied. `TestM4GWChild` top-level SKIP is the test-only subprocess marker, exercised by parent. |
| `m3-regression-linux.log` | `powershell -File scripts/m3-linux-tests.ps1` | **M3 LINUX TESTS: PASS** (`m3_regression_exit=0`): M3 root helper suite (including updated install/units/agent unit analysis) PASS; M2 Linux regression SQLite/crypto/PostgreSQL 16.2 PASS including `M4LocalAgentAndTaskQueryContracts` on SQLite and PostgreSQL; `LINUX_TEST_RC=0`. |
| `systemd-analyze-security.log` | `wsl -u root bash research/m4-evidence/systemd-analyze.sh` | PASS: `h2mp-agent.service` **2.6 OK**, `h2mp-helper.service` **3.8 OK**, `h2mp-server.service` **4.6 OK**, `h2mp-instance@.service` **3.0 OK** offline exposure. |
| `gcc-check.log` | `go version`; `where.exe gcc`; WSL gcc check | Go `1.27.3 windows/amd64`; gcc unavailable on Windows and WSL. |
| `agent-version.log` | Windows/Linux built `h2mp-agent version`, Linux `h2mp-helper`/`h2mp-server version` | agent `0.4.0-m4`, helper `0.3.0-m3`, server `0.4.0-m4` (Linux binaries run under WSL). |
| `systemd-analyze.sh` | Unit offline security analysis helper | Reusable script copied embedded units to temp and ran `systemd-analyze security --offline=yes`. |

## Skipped / NOT VERIFIED

- `go test -race ./...` **NOT VERIFIED** — no GCC/CGO. No pass is claimed.
- Windows `internal/store/postgres` DB tests skip without `H2MP_TEST_POSTGRES_DSN`; PostgreSQL 16.2 contract/migration tests ran in WSL (`m3-regression-linux.log`) and include the M4 local-agent/task-query contract.
- Linux root M4 tests require `H2MP_M4_ROOT_TESTS=1` and euid 0; the M3 harness run lists them as SKIP because it does not set that variable, while `m4-linux-tests.log` runs them explicitly and they PASS.
- `TestM4GWChild` SKIP line is a test-only child subprocess entry; the parent test spawns it as UID 65534 and validates `M4_CHILD_OK`.
- Long fuzz campaigns, full M11 installer/user-creation run, production distro/arch matrix and M12 remote mTLS/enrollment/rotation/proxy matrix are not in M4 scope.

## Negative/security coverage demonstrated

- Strict JSON: non-object/duplicate keys/unknown fields/trailing data/depth/UTF-8/oversize body rejected; request-id/timestamp format/skew rejected; method/path/content-type rejected.
- Replay: identical request id+request returns stored response with header; same id different request returns `409 replay_conflict`; business duplicate results return stored ack, conflicting terminal result returns `409 duplicate_result_conflict`.
- Peercred: handler allow/deny + real WSL cross-UID allowed child and root denied; peercred checked before body interpretation.
- Poll limits: max wait/max items bounds; third concurrent poll returns `429 too_many_polls`; bounded wakeup.
- Agent privilege boundary: Agent/ops/agentgw cannot exec shells/commands; `os/exec` only `internal/helper/`; only fixed helper ping/diagnostics ops mapped; unauthorized types/bad params/stale generation/deadline rejected without helper or ack.
- Crash/idempotency: journal `executing` fail-closed without re-execution; completed replay incl. later attempt and crash-window validated+prior-completed; journal/audit cache corruption fails closed before CP contact; helper timeouts/unavailable/malformed responses classified and connection reconnects.
- Log/audit/status canaries: echo secret canary absent from helper/server/agent logs, local audit buffer, API/domain audit and status; helper content canary regression still passes M3.
- Operations/api: idempotency conflict, active-target lock, concurrent claim uniqueness, lease expiry/max-attempt fail, transient retry bound, deadline/terminal/cancel-conflict, audit chain verify, RBAC/auth and API permission flows.
- Units: Agent exposure 2.6 OK, helper 3.8 OK, server 4.6 OK (no regression), install creates agent state dir/unit modes.

## Scope

Only M4 Agent/operations/protocol/adapter/store-extension/API/unit/build/docs/tests/evidence changed. No schema migration, no ADR/architecture change, no new third-party module, no M5+ product tasks, no host mutation bypassing helper. Existing untracked M2 fast-verification files were preserved untouched.
