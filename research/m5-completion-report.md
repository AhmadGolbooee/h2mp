# M5 Completion Report — Official Hysteria Core Integration

- **Authorization:** M5 only (official Hysteria 2 Core integration and instance lifecycle). M6+ was not implemented.
- **Date:** 2026-12-20/21
- **Base:** M4 at `8091113`; M0–M4 history and ADRs preserved.
- **Implementation commits:**
  - `da82223` — M5: add pinned Core provenance, typed config, cert and stats foundation
  - `6a80bea` — M5: extend helper core file, binary verification and instance unit support
  - `7d4079c` — M5: implement core desired-state, operations tasks, instance service and Agent execution
  - `0342091` — M5: add Core integration docs, provenance inventory, constraints and Linux harness
  - `627e838` — M5: add preflight, completion report, evidence and progress log (plus this hash-record follow-up commit)
- **Decision:** M5 complete within authorized scope. No ADR change, no database schema migration, no new H2MP Go module dependency; API additions are additive and documented in `docs/core-integration.md`.

## 1. Implemented functionality

1. **Official Core pin/provenance/build:** exact upstream source pin verified (`apernet/hysteria` at `9e099131c474a699d2c310bab676d0d717c497f0`, tags `app/v2.14.1`/`core/v2.14.1`/`extras/v2.14.1`); reproducible `git archive` build script with fixed Go/toolchain/flags/metadata; deterministic binary hash/size; helper `install-core` verifies source digest/size/version and atomically installs fixed `/usr/local/lib/h2mp/hysteria`; helper typed `core.binary.verify` re-verifies installed binary and rejects tampering.
2. **Typed Core config:** strict JSON model for managed M5 options; renderer emits Core-compatible YAML with fixed cert/key paths, strict SNI guard default, optional client CA, static password/userpass or placeholder loopback HTTPS auth, loopback stats listener and fresh CSPRNG stats secret per revision; rejects unknown fields, command auth, `insecure:true`, non-loopback stats/auth URL, weak secrets, unsafe paths and bad SANs. Encrypted config documents stored in existing `server_configurations` using envelope AES-256-GCM with record AAD; API metadata is redacted; public cert metadata includes SAN/serial/fingerprint/validity.
3. **Self-signed cert slice:** ECDSA P-256 self-signed cert/key with validated SANs, 90-day bounded validity, SHA-256 DER pin, cert/key matching and validity checks; fixed ownership/modes applied through helper.
4. **Desired-state delivery:** additive `GET /agent/v1/desired-state/{instance_id}?generation=N` on the Mode A peercred adapter returns bounded config/cert material only to the authenticated local Agent; read-only responses are not persisted in idempotency replay rows; Agent validates hash/invariants/cert/key/CA/stats endpoint in memory and caches only non-secret metadata.
5. **Agent execution:** typed `core.config.apply` and `core.instance.start/stop/restart/status` via existing ops journal/ack/result flow; helper-mediated staged cert/config writes, unit restart, bounded loopback stats health gate, previous desired-state rollback, first-apply failure stop/cleanup, cert-only hot-reload path (config hash unchanged/cert changed, no restart), precondition checks and non-secret results.
6. **Helper/systemd:** fixed-path `core.config.write`/`core.cert.write` (instance dir `0750 root:hysteria`, config `0640 root:hysteria`, tls dir `0700 hysteria:hysteria`, cert/client-ca `0640 root:hysteria`, key `0600 hysteria:hysteria`, symlink/digest/mode/owner verification, atomic rename), `core.binary.verify`, `--core-user/--core-group`, `MainPID` in status, `systemctl reset-failed` before start/restart for rollback recovery; `h2mp-instance@.service` as unprivileged `hysteria` with fixed binary/config, `--disable-update-check` + env, `Restart=on-failure`, no CP/Agent/helper dependency; install creates `hysteria` user.
7. **CP instance service/store/API:** SQLite+PostgreSQL repositories for `CoreVersions`, `Instances`, `Configurations` (no schema migration); encrypted revision creation/validation, apply/lifecycle action enqueue with idempotency/target lock, ops terminal hook atomically updating config active/superseded/failed and instance status/observed hash + audit; additive `/api/v1/meta/core-versions`, `/meta/core-capabilities`, `/instances`, `/instances/{id}`, `/status`, `/config`, `/config/validate`, `/config/apply`, `/actions/start|stop|restart|status`.
8. **Core stats foundation:** loopback-only read-only `StatsClient` for exact `Authorization: <secret>` `GET /traffic` without query/clear; no `/online`, `/kick`, `/dump/streams` client/proxy/public route; used only for health checks/foundation; no accounting/quota logic.

## 2. Changed files and components

- **New:** `internal/core/{pin,config,cert,document,stats,core_test}.go`; `internal/app/instances.go`; `internal/api/{handlers_instances.go,instances_test.go}`; `internal/domain/core.go`; `internal/store/storetest/contract_m5.go`; `internal/agent/{m5_core.go,m5_core_test.go}`; `internal/helper/{core_linux.go,core_other.go,m5_integration_linux_test.go}`; `scripts/{build-core.ps1,build-core.sh,m5-linux-tests.ps1}`; `docs/core-integration.md`; `research/m5-preflight-report.md`, this report, `research/m5-evidence/`.
- **Modified:** `cmd/h2mp-helper/main.go`; helper `protocol.go`, `server.go`, `files_linux.go`, `files_other.go`, `systemd_linux.go`, `install.go`, units `h2mp-helper.service`, `h2mp-instance@.service`; `internal/agent/{client.go,config.go,runtime.go}`; `internal/agentgw/{server.go,handler.go,handler_test.go}`; `internal/agentproto/protocol.go`; `internal/api/routes.go`; `internal/app/service.go`; `internal/ops/{registry.go,engine.go,engine_test.go}`; `internal/server/server.go`; store `store.go`, sqlite/postgres repositories, storetest contract; `internal/testutil/repo_constraints_test.go`; `docs/{development.md,provenance-and-dependencies.md}`.
- **Preserved untouched:** M0–M4 code history, ADRs/architecture, Phase 1–5 research/PoCs, and untracked M2 fast-verification files.

## 3. Exact Core version, commit and provenance

- Repository source directory: `repositories/apernet-hysteria`; actual remote `https://github.com/apernet/hysteria.git` (the authorization prompt's `HyNetworks/hysteria` label differs; exact commit/version and WP2 evidence match; no source substitution/upgrade).
- Commit: `9e099131c474a699d2c310bab676d0d717c497f0`; tags: `app/v2.14.1`, `core/v2.14.1`, `extras/v2.14.1`; commit timestamp `2026-12-15T21:57:24Z`; worktree clean.
- Reproducible build: Go `1.27.3`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, `GOOS=linux GOARCH=amd64`, `-trimpath`, `-s -w`, fixed release ldflags (`appVersion=v2.14.1`, `appCommit=<pin>`, `appDate=2026-12-15T21:57:24Z`, `appType=release`, `appToolchain=go1.27.3`, `appPlatform=linux`, `appArch=amd64`, `libVersion=github.com/apernet/quic-go/v0.65.1-0.20261109005002-2895f039137a`).
- Artifact: `dist/hysteria-linux-amd64`, SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size `25313440` bytes. Independent build runs produced identical digest (`research/m5-evidence/core-build-repro.log`). `hysteria version` output confirms version/commit/build type/toolchain/platform/arch/quic-go (`core-version.log`).
- Historical WP2 binary hash `67209c6f...` (no ldflags) remains prior evidence; source pin unchanged.

## 4. Configuration generation and application behavior

- Typed strict input validated before any host mutation; fixed serializer emits managed YAML with loopback `trafficStats.listen`, strong random per-revision stats secret, fixed cert/key paths, `sniGuard`, auth, optional client CA; unknown/unsafe fields rejected.
- Config document + cert/key encrypted at rest in `server_configurations.config_document` using envelope AES-256-GCM AAD; `config_sha256` of rendered YAML; API GET redacts auth/stats secrets and private key; cert public metadata exposed.
- Agent applies via helper: cert writes then config write (atomic temp+fsync+rename, verified modes/owners), unit restart/start, bounded unit-active + loopback `/traffic` exact-auth health gate. Invalid platform config rejected before helper writes. Core startup failure restores previous desired-state files/config, restarts and health-checks previous config; first-apply failure stops unit and reports failure; rollback failure reports `rollback_failed`. Certificate-only same-config change writes cert/key and health-checks without restart (Core mtime hot reload).

## 5. Process lifecycle implementation

- Real systemd unit `h2mp-instance@<name>.service`; unprivileged `hysteria` user, fixed binary/config, update check disabled by flag and env, `Restart=on-failure`, no CP/Agent/helper dependency, `CAP_NET_BIND_SERVICE`, hardening directives.
- Start/stop/restart/status operations through existing helper allowlisted `systemctl` with timeouts/failure propagation; status includes MainPID; start/restart clears failed/start-limit state before action. Agent status observation reports unit state/MainPID/stats health; CP hook updates running/degraded/failed. Unexpected exit recovered by systemd on-failure restart and verified by new PID/status/stats; Core remained serving with CP/Agent/helper stopped; no orphan process after first-apply failure.

## 6. Core API security implementation

- Loopback-only client validates loopback IP and strong 32–256 char secret; exact `Authorization` header; proxy/redirect disabled; bounded timeout/response; only `GET /traffic` with no query; no clear/online/kick/dump client, route or public proxy.
- Renderer enforces `127.0.0.1` stats listen, non-empty random secret, no `insecure:true`, no command auth, strict SNI guard default. Tests: real Core 401 missing/wrong secret, exact-auth 200, non-loopback interface cannot reach stats port, malformed/timeout/unavailable safe errors, no secret in error/log/audit/status canaries.

## 7. Agent/Helper/Operations integration

- Ops closed registry adds M5 tasks and preconditions `expected_config_sha256`; target lock serializes per-instance apply/action; Agent polls/acks/results through existing protocol/journal; terminal hook applies config/instance state atomically with result and audits (`instance.created`, `instance.config.validated/applied/failed/rolled_back`, `instance.started/stopped/restarted/status.observed`).
- API idempotency + ops idempotency verified for apply; duplicate HTTP replay returns same operation; concurrent active target rejected.
- Helper failure propagation: operation_failed/timeout/malformed/write-mode mismatch/rollback failure classified; no arbitrary commands/paths/units.

## 8. Dependency and license inventory changes

- H2MP `go.mod`/`go.sum` unchanged; no new module dependency. M5 uses Go stdlib (`crypto/ecdsa`, `crypto/x509`, `crypto/tls`, `net/http` for loopback stats) and existing modules.
- Official Core remains a separate upstream binary managed by reproducible source build/hash; upstream MIT core/app/extras licence and upstream dependency notices (including GPL-3.0 sing/sing-tun via client TUN path and MPL-2.0 modules recorded in Phase 4 WP1) are tracked in `docs/provenance-and-dependencies.md`; signed official release artifact verification/update remains M11/M13. No sing-box/alternative core/fork/source edits.

## 9. Tests executed and exact results

All logs under `research/m5-evidence/` (see README):

| Check | Command | Result |
|---|---|---|
| Formatting / vet | `gofmt -l .`; `go vet ./...` | PASS (`gofmt_exit=0`, `vet_exit=0`) |
| Full portable suite | `go test -count=1 ./...` Windows | PASS (`test_exit=0`, all packages including new core/instances/M5 tests) |
| Full CI gates | `scripts/ci.ps1` | **CI: PASS** (`ci_exit=0`): gofmt/vet/tests/fuzz seed/static constraints/secret/provenance/build M0–M4 binaries/M0 acceptance; race explicit NOT VERIFIED |
| Race detector | `go test -race -count=1 ./...` | **NOT VERIFIED** — CGO/GCC unavailable (`cgo: C compiler "gcc" not found`), exit 1 |
| Core build reproducibility | `scripts/build-core.ps1` twice | PASS both builds same SHA-256/size (`core-build-repro.log`) |
| Core version identity | `hysteria version` pinned binary under WSL | PASS: v2.14.1, commit, release, go1.27.3, linux amd64, pinned quic-go (`core-version.log`) |
| Linux M5 suite | `scripts/m5-linux-tests.ps1` | **M5 LINUX TESTS: PASS** (`m5_linux_exit=0`): Linux core/agent/agentgw portable tests PASS; WSL root helper file-mode/symlink/digest/binary-tamper PASS; real pinned-Core E2E PASS (systemd start/apply, official client echo, loopback `/traffic` auth/401/non-loopback refusal, startup-failure rollback, first-apply failure no-orphan, restart/stop/start/status, SIGKILL recovery, Core survival with CP/Agent/helper stopped, non-root core/update-check disable, secret canaries, audit chain) |
| M4 Linux regression | `scripts/m4-linux-tests.ps1` | **M4 LINUX TESTS: PASS** (`m4_regression_exit=0`) |
| M2/M3 Linux regression | `scripts/m3-linux-tests.ps1` | **M3 LINUX TESTS: PASS** (`m3_regression_exit=0`): M3 helper root suite PASS; SQLite/crypto/PostgreSQL 16.2 + M5 contract suite on SQLite/PostgreSQL PASS (`M5CoreInstanceAndConfigContracts` PASS) |
| Unit hardening | `research/m5-evidence/systemd-analyze.sh` | PASS: agent 2.6 OK, helper 3.8 OK, instance 3.0 OK, server 4.6 OK |

## 10. Tests not executed and reasons

- `go test -race ./...` **NOT VERIFIED** — no GCC/CGO in Windows host or WSL; requires CI runner with C compiler.
- Windows PostgreSQL DB tests skip without `H2MP_TEST_POSTGRES_DSN`; PostgreSQL 16.2 contract/migration coverage ran in WSL (`m3-regression-linux.log`) including M5 contracts.
- Full Debian/RHEL/ARM distro/VM matrix, production installer/user creation (`install --create-users`), signed upstream release artifact signature verification, long fuzz campaigns, M12 remote Mode B/enrollment/mTLS and M6/M7+ integration tests were not executed (out of M5 scope/environment limitations).
- `TestM4GWChild`/M5 root test SKIP lines in non-M5 harness are test-only opt-in markers; M5 root tests ran explicitly under H2MP_M5_ROOT_TESTS=1 and PASS.

## 11. Gate-by-gate status

| Gate | Status | Evidence / remaining criteria |
|---|---|---|
| G-B01 safe pre-apply validation | **PASS** | Design documented (typed schema/invariants + staged startup/stats health gate + rollback; no fake `hysteria check`); portable invalid config tests + real Core startup-failure rollback E2E PASS. |
| G-B02 core config/unit safety invariants | **PASS** | Renderer/validator enforce loopback stats/random non-empty secret/no clear/no dump proxy/no `insecure`/strict SNI/update-check disabled; portable + real runtime env/cmdline/unit/401/non-loopback tests PASS. Host-wide OS posture scanner remains OPS-07/M11 (not a Core config invariant gap). |
| G-B03 client TLS trust policy | **PASS** | Policy documented (trusted CA with `insecure:false` default; pin-only requires explicit opt-in; never emit insecure); M5 official client CA+`insecure:false` echo PASS; WP2 wrong-CA/wrong-pin evidence retained; client profile/subscription rendering remains M8. |
| G-B04 official core pin/artifact/version | **PASS** | Exact source pin, reproducible two-build identical hash/size, fixed version/commit metadata, helper install/verify + tamper detection, CP catalog pin tests PASS. |
| G-C01 real root systemctl/systemd hardening | **PARTIAL** | M5 real root pinned-Core lifecycle/unit hardening/CP-Agent-independent data plane tests PASS and systemd-analyze OK; full target distro/installer VM matrix and race remain M11/release. |
| G-C04 root file/dir modes/posture | **PARTIAL** | M5 root tests verify core config/cert/key/dir owners/modes (`0640`/`0600`/`0700`/`0750`), symlink/digest rejection, no world-readable secrets; standalone host posture scanner / deliberately misconfigured VM suite remains M11. |
| G-C05 core↔authd verified HTTPS | **NOT VERIFIED / PARTIAL** | M6 authd not implemented (out of M5); `auth.http` plain-https placeholder config validation rejects insecure/non-loopback; no auth callback integration claimed. |
| G-C06 Go Agent protocol parity | **PARTIAL** | M5 desired-state endpoint + local peercred/config/lifecycle tests PASS; full remote enrollment/mTLS/rotation/revocation WP3 matrix remains M12. |
| G-C07 helper parity | **PARTIAL** | M3+M5 root helper tests (new core ops/file modes/binary verify) PASS; race/long fuzz criteria remain. |
| G-C15 secret redaction/canary | **PARTIAL** (improved) | M5 canaries absent across API/logs/audit/status/helper logs and read-only desired state not persisted in replay store; full product canary matrix remains later milestones. |
| G-C16 auth/RBAC integration | **PARTIAL** (unchanged/improved) | Instances API reuses existing auth/RBAC permissions and tests unauth/owner flows; CLI/UI/step-up/race remain later. |
| G-B10/B11/B12, G-C03, G-B13/G-B18/G-C12, prior M2–M4 partials | preserved | No unrelated gate closed; G-B13 persistence freeze preserved (no migration; M5 dual-dialect contracts PASS); remote M12 criteria remain. |
| M6/M7+ gates | **not started / not claimed** | No authd/users/callback/accounting/quota/session/kick/billing/subscriptions/frontend/ACME/firewall/centralized deployment implemented. |

Relevant security findings revisited: `#2-8`/T11-stats and T11-dump validated with real Core (loopback-only, non-empty strong secret, 401/200, no `/dump/streams` or `/online` exposure, no `clear=true`); `#2-9`/T11-command/T11-sniGuard improved (insecure true/command auth/non-loopback auth rejected; strict SNI default; authd HTTPS E2E remains M6); `T11-update` verified via unit flag/env + process cmdline/environ; `GEO-01/#4-3` per-instance random stats secret distinct per revision; `FLM-01/EVO-01/FLM-03` improved via helper modes/owners/symlinks (standalone posture scan remains M11); `#4-1` no default core credentials (bootstrap-generated admin; config requires explicit strong password or userpass; no default auth secret).

## 12. Remaining risks and limitations

- No `h2mp-authd`/dynamic auth callback or user/credential policy integration (M6); `auth.http` placeholder not live-tested against authd; M5 E2E uses static password.
- No traffic accounting/quota/billing/session/kick/online/dump exposure (M7); `/traffic` client is read-only foundation for health; Core counters reset on restart (M7 must handle).
- No ACME/DNS/panel TLS, firewall/port-hopping/Masquerade/QUIC tuning/obfs managed options, multi-version Core catalog, signed official release artifact verification, production installer/update/rollback matrix, or target distro/arch VM matrix (later milestones).
- Self-signed core certificate slice only; managed configs reject insecure/command/non-loopback/unknown options; pin-only client profiles and CA rotation overlap policy remain M8/M12.
- Race detector not verified locally; only WSL Ubuntu 24.04 amd64 environment tested for systemd/Core E2E.
- No source pin replacement/sing-box/forks; upstream repository label discrepancy recorded in preflight.

## 13. Git commits

- `da82223` core pin/config/cert/stats foundation + build scripts
- `6a80bea` helper core file/binary/unit lifecycle support
- `7d4079c` domain/store/ops/app/api/server/agentproto/agent/agentgw M5 integration + tests
- `0342091` Core docs/provenance/constraints/M5 Linux harness
- Evidence/report/progress commit follows (hash in follow-up commit); no prior commits rewritten.

## 14. Explicit M6+ confirmation

No M6 or later functionality was implemented: no `h2mp-authd`, auth callback/users/credentials/policies, traffic accounting/quotas/billing, subscriptions/client profiles/QR, frontend, ACME/DNS/panel TLS, firewall/port-hopping expansion, centralized multi-server/remote agent enrollment/mTLS orchestration, production update/installer automation, or MCP. Core `/online`/`/kick`/`/dump/streams` are intentionally not exposed/implemented in M5; `/traffic?clear=true` is never used.

**M5 complete. Stop here and await explicit M6 authorization.**
