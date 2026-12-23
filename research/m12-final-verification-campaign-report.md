# H2MP M12 Final Verification and Remediation Campaign Report

Date: 2026-12-23
Milestone: M12 - Centralized Deployment, Remote Agents, PostgreSQL and Multi-Server Support
Authorization: Complete M12 final verification and remediation campaign (WP1-WP4). M13 not started.
Baseline: branch `master`, campaign start `1cfca320bb1f7fa9cd4d8cd48d1b9174e872fcd4`; prior tags `v1.0.0-m11` and `v1.0.0-m11.1` preserved.
Repository state: final implementation source commit `8e0eebbaed4a6d11741ddf9461d6ea9396936c29`; documentation/evidence commit recorded in the final repository log after this campaign.

## 1. Final M12 decision

**Final decision: `M12 COMPLETE`**.

All mandatory M12 completion gates and verification gaps identified by the read-only assessment are now resolved with executed evidence:

- Go race detector executed and required test/CLI fixes applied (`go test -race -count=1 -p 4 ./...` on Linux with GCC/CGO; all packages PASS, RACE_RC=0).
- G-B12 proxy-timeout/short-poll fallback implemented and verified with a reproducible TLS proxy-abort integration test and unit test.
- Linux `TestAgentInstallRejectsUntrustedAndInsecureInputs` passes on the committed tree; stale contradictory Linux evidence was superseded by final clean evidence.
- Live multi-node Mode B evidence archived on disposable WSL2 Ubuntu 24.04 amd64 with systemd, isolated Control Plane/PostgreSQL network namespace, NAT-like outbound-only Agent path, real pinned Hysteria 2 Core + real client, Agent crash/stop data-plane survival, and a second independent Agent process.
- PostgreSQL production profile (least-privilege runtime role, migration-role DDL, TLS/SCRAM/private listener, secure credential handling) and real crash recovery (including durable/uncommitted operation and accounting rows and duplicate rejection) verified.
- Agent-only signed artifacts rebuilt from a clean committed tree (`dirty=false`, commit `8e0eebbaed4a6d11741ddf9461d6ea9396936c29`), signed/verified with pinned Core v2.14.1 and no Control Plane artifacts.

**Release readiness: NOT READY / not claimed.** M12 milestone completion is separate from release readiness. `G-D02`-`G-D12` and M13 release gates remain open by design (full distro/arch matrix, independent multi-VM/hypervisor scale/chaos/disk-full/clock campaign, external proxy load benchmark, full security regression/pen-test, upgrade/downgrade/clean-host DR matrix, key ceremony/offline release bundle, docs/runbooks sign-off). M13 was not started, no release was published, no tag was moved/created, no commit was pushed, and VPS `109.248.162.160` was not accessed or modified.

## 2. Campaign summary by work package

### WP1 - Test integrity, race detection, artifact provenance

- Investigated the committed Linux failure log. Current committed source preflight validates Control Plane URL before mutation; the old committed log was from an earlier dirty/pre-fix test execution and contradicted current source. Final Linux targeted test and full Linux race suite pass; historical failure log retained and superseded by new evidence.
- Installed/supported GCC and Go 1.27.5 Linux toolchain in WSL2; ran full `go test -race -count=1 -p 4 ./...`. Fixed scheduler-sensitive poll-cap tests in `internal/agentgw` and `internal/agentremote` to synchronize on active poll count instead of fixed sleeps (all security assertions retained). Fixed CLI borrowed `--secret-fd` ownership/finalizer defect found by race runs. Final run: all packages PASS, RACE_RC=0 (see `go-test-race-linux.log`).
- Built signed Agent-only artifacts for `1.0.0-m12` and `1.0.0-m12.1` from clean commit `8e0eebbaed4a6d11741ddf9461d6ea9396936c29` with `dirty=false`, verified Ed25519 signature, manifest hash, Core pin/hash/size, SBOM, build metadata, 13 artifacts, and absence of `h2mp-server` binary/unit.
- Added `TestRunnerDoesNotIssueLedgerDDLWhenLedgerExists` under the approved sqlite test subtree after repository import constraints caught the initial placement.

### WP2 - Agent-only deployment and lifecycle

Executed live WSL2 Ubuntu 24.04 amd64 VM with systemd 255 and isolated CP network namespace:

- fresh signed Agent-only install (services started, not `--start=false`), one-time token enrollment, outbound mTLS connection, token removal;
- systemd units `h2mp-authd`, `h2mp-helper`, `h2mp-agent` active+enabled, no `h2mp-server` binary/unit; doctor PASS; `systemd-analyze verify` PASS;
- mode/ownership checks (0600/0700 Agent key/token/config/state, 0644 CA/unit), fixed service users with nologin, unprivileged `h2mp-agent` process, root helper, helper socket peercred allows Agent group and denies unrelated user;
- Agent restart preserves certificate/identity and reconnects; no re-enrollment;
- live signed upgrade `1.0.0-m12` -> `1.0.0-m12.1` with pre-upgrade snapshot, new version heartbeat, binary hash check;
- live rollback via snapshot back to `1.0.0-m12` and online heartbeat;
- default uninstall removes app/units/services while preserving config/credentials/users; reinstall reconnects with same certificate/identity and no new token;
- final purge removes binaries/units/config/data/users/state/runtime directories and leaves no Control Plane assets.

### WP3 - Real centralized Mode B verification

Executed live WSL2 VM with systemd Agent-only node, Control Plane + PostgreSQL 16.2 in isolated network namespace (veth), NAT-like outbound-only path:

- Agent enrolls outbound to isolated CP `https://10.210.0.2:18445`; no inbound Agent listener; helper/Agent no TCP listeners; authd/Core/stats loopback-only; CP listeners confined to isolated veth; CP-originated scan to Agent host ports refused; host/namespace nft rulesets recorded (empty in disposable environment).
- Applied real HTTP-auth Hysteria 2 instance via CP API -> Agent `core.config.apply` -> helper materialized config and started `h2mp-instance@corenode.service` (pinned Core v2.14.1).
- Real pinned Hysteria 2 client connected through the managed Core and echoed data through TCP forwarding.
- Agent `SIGKILL`: Core/authd PIDs and units survived; persistent existing client stream echoed continuously during crash (28/28 samples over ~2.8 s); systemd auto-restarted Agent; new traffic and online heartbeat recovered. Controlled Agent stop: existing stream and a brand-new Hysteria client process continued via Core/authd; Agent restarted online.
- Second independent Agent process (`vm-node-b`) enrolled; server-scoped `test.echo` tasks executed exactly once on each node with zero cross-server bindings; revoked Agent B credentials rejected and queued task not executed.
- Reran real PostgreSQL CP + two Agents + real authd resilience harness: CP outage survival, Agent reconnect, exactly-once pending tasks, no cross-server duplicates, accounting WAL exact reconciliation (150 -> 340 bytes, no double charge), authd snapshot TTL fail-closed and recovery, revoked Agent no dispatch.

### WP4 - PostgreSQL production profile and crash recovery

Executed disposable PostgreSQL 16.2 with TLS (self-signed IP SAN `127.0.0.1`), SCRAM host auth, hostnossl reject, private `127.0.0.1` listener, generated non-default credentials:

- idempotent two-phase `roles.sql`: roles created pre-migration; bootstrap/migrations run as `h2mp_migrator`; role template rerun post-migration; runtime CP starts with DML-only `h2mp_app` DSN file.
- Verified app role TLS connection (`pg_stat_ssl.ssl=t`), no schema CREATE, denied CREATE TABLE DDL, denied UPDATE/DELETE/TRUNCATE on `audit_events` (allowed INSERT), migration role DDL allowed, plaintext host connection rejected, no wildcard bind; CP argv/log contains no generated password.
- Crash drill: immediate PostgreSQL stop with an open uncommitted transaction containing operation task + accounting event; CP stayed alive and DB-backed API failed closed (HTTP 401, no fabricated success); restart recovered automatically; committed task/accounting row exactly once; uncommitted rows rolled back; duplicate accounting event rejected by unique constraint; CP reconnected and served DB-backed API; schema ledger remained version 11 with 11 migrations.
- Real PostgreSQL Go regression suite rerun (`internal/store/postgres`) PASS.

### G-B12 proxy timeout and fallback

- Implemented short-poll fallback in Agent runtime: transient long-poll timeout/transport failure sets short-poll `wait_seconds=0` with bounded exponential backoff while heartbeats continue; a successful poll restores configured long-poll wait; timeout/wakeup/concurrency cap/offline behavior remain enforced.
- Reproducible TLS aborting-reverse-proxy integration test (`TestRemoteAgentProxyLongPollTimeoutFallsBackToShortPollAndRecovers`) records actual trace: long-poll wait 1 aborted by proxy, fallback poll wait 0 forwarded, task delivered/executed once, node remains online, next long-poll wait 1 probe observed.
- Unit test verifies long=2 -> short=0 -> recovered long=2 with timeout audit events.
- No duplicate task delivery/execution, no false offline; existing replay/stale/tamper/wrong-CA/concurrency tests remain green. External proxy/load benchmark remains M13/G-D05 release scope.

## 3. Defects discovered and fixed

| ID | Defect | Fix / verification |
|---|---|---|
| M12-FINAL-01 | G-B12 missing adaptive short-poll fallback after transient long-poll timeout; runtime retried with unchanged long-poll wait | Implemented shortPoll fallback/recovery in `internal/agent/runtime.go`; added unit + real TLS proxy-abort integration tests; docs updated; `g-b12-proxy-fallback.log`. |
| M12-FINAL-02 | `roles.sql` failed in documented two-phase order (`audit_events` missing before migration) and was not idempotent for rerun | Made role creation conditional via psql `\gexec`, made audit revoke conditional on table existence and rerunnable; updated deployment docs; verified real PG profile log. |
| M12-FINAL-03 | Migration runner attempted `CREATE TABLE IF NOT EXISTS schema_migrations` on startup as DML-only runtime role -> production CP startup failed permission denied | `ensureLedger` now checks ledger existence before DDL; added sqlite regression test `TestRunnerDoesNotIssueLedgerDDLWhenLedgerExists`; verified CP starts with runtime role and schema v11. |
| M12-FINAL-04 | Agent purge uninstall left `/run/h2mp-authd/ca.pem`, preventing runtime directory cleanup | Remove authd runtime CA on Agent uninstall; extended install test; live purge lifecycle passes with no leftover paths. |
| M12-FINAL-05 | Authd control socket allowed only `h2mp` UID; remote Agent runs as `h2mp-agent`, causing remote authd state push `peer denied` and `core.config.apply` failure `authd_unavailable` on live systemd node | Made `--control-allowed-user` repeatable and authd peercred accept multiple UIDs; shared unit allows `h2mp` and `h2mp-agent`; added authd multi-UID test; live core.config.apply/authd snapshot/client E2E passes. |
| M12-FINAL-06 | Poll concurrency tests used fixed sleeps and flaked under race/load; test import placement violated repository constraints | Synchronize on active poll count (`ActivePollCount` internal accessor/field checks), move sqlite ledger test to approved sqlite subtree; no assertions weakened. |
| M12-FINAL-07 | Stale committed Linux test log reported failure despite later source fix; prior closure artifact build was dirty (`dirty=true` on baseline commit) | Re-ran final clean Linux/race tests and rebuilt both signed artifacts from clean committed tree with `dirty=false`, verified signature/provenance; historical evidence retained, final evidence supersedes it. |
| M12-FINAL-08 | CLI `--secret-fd` wrapped caller-owned descriptors with `os.NewFile`, whose internal finalizer could later close a reused descriptor (HTTP/test server connections), causing intermittent `unexpected EOF` in race/load runs | Added `borrowedSecretFile` retaining wrappers until process exit so CLI never closes borrowed fds; added FD ownership regression test; CLI race test repeated PASS. |

## 4. Mandatory verification matrix

Results use only `PASS`, `FAIL`, `NOT VERIFIED`, `BLOCKED`, `DEFERRED`.

| Requirement ID | Test performed | Environment | Result | Evidence path | Limitation |
|---|---|---|---|---|---|
| WP1-LINUX | `TestAgentInstallRejectsUntrustedAndInsecureInputs` and full Linux suite/race | WSL2 Ubuntu 24.04 amd64, Go 1.27.5, gcc 13.3 | PASS | `final-verification/linux-install-test.log`, `go-test-race-linux.log` | Old contradictory log retained historically; superseded |
| WP1-RACE | `go test -race -count=1 -p 4 ./...` | WSL2 Linux amd64, CGO_ENABLED=1, GCC 13.3 | PASS | `final-verification/go-test-race-linux.log` | Validated platform only |
| WP1-ART | Clean commit signed artifact builds, manifest/signature/SBOM/Core pin/no CP artifacts | Windows host + Go 1.27.3, disposable Ed25519 test key | PASS | `final-verification/agent-release-build-v1.log`, `agent-release-build-v2.log`, `artifact-provenance.json` | Test signing key only; production ceremony is M13/G-D10 |
| WP2-INSTALL | Fresh live Agent-only install, enrollment, mTLS, token removal, systemd active/enabled, no CP | WSL2 Ubuntu 24.04 systemd 255, isolated CP netns | PASS | `final-verification/agent-systemd-lifecycle.log`, `agent-systemd-lifecycle-summary.json` | Ubuntu 24.04 amd64 validated platform |
| WP2-ROLES | Modes/ownership, fixed users/nologin, unprivileged Agent, root helper, peercred denial/allow, doctor, systemd-analyze verify | same | PASS | same | Full distro matrix M13 |
| WP2-RESTART | Agent service restart preserves certificate/identity and online heartbeat | same | PASS | same | - |
| WP2-UPGRADE | Live signed upgrade 1.0.0-m12 -> 1.0.0-m12.1 with snapshot + version heartbeat | same | PASS | same | - |
| WP2-ROLLBACK | Live snapshot rollback to 1.0.0-m12 + online heartbeat | same | PASS | same | - |
| WP2-UNINSTALL | Default uninstall preserves config/data/users; reinstall same identity; final purge removes assets/runtime/users | same | PASS | same | - |
| WP3-NAT | Outbound-only Agent enrollment to isolated CP namespace/veth; no inbound Agent listener; port scan/listeners/nft recorded | WSL2 Ubuntu 24.04 + isolated CP/PG netns | PASS | `final-verification/centralized-vm-e2e.log`, `centralized-vm-e2e-summary.json` | Equivalent NAT/isolation, not separate external hosts |
| WP3-CORE | Real pinned Hysteria 2 Core instance via remote config apply + real Hysteria 2 client echo | same | PASS | same | Loopback core bind in disposable VM |
| WP3-CRASH | Agent SIGKILL: Core/authd PIDs survive, persistent client echo during crash, systemd restart/recovery; controlled stop existing+new client traffic survives | same | PASS | same | Existing data-plane continuity demonstrated by client echo samples; no claim beyond tested scenario |
| WP3-MULTI | Two independent Agents server-scoped exactly-once tasks, zero cross-server bindings, revoked Agent no work | same (systemd Agent + independent Agent process, PostgreSQL CP) | PASS | same | Single WSL VM + isolated processes/namespaces; full multi-VM hypervisor campaign M13 |
| WP3-RESILIENCE | CP outage/reconnect, exactly-once tasks, accounting WAL reconciliation, authd TTL fail-closed/recovery, revoked Agent | WSL2 + real PostgreSQL 16.2 CP + 2 real Agents + real authd | PASS | `final-verification/resilience-final.log`, `resilience-summary.json` | Loopback multi-process harness; chaos/disk-full M13 |
| WP4-PROFILE | Least-privilege runtime role, migration role, TLS/SCRAM/verify-full, private listener, denied DDL/audit mutations, secure CP DSN file/argv/log | WSL2 + disposable PostgreSQL 16.2 | PASS | `final-verification/pg-profile-crash.log` | Ubuntu 24.04 WSL2 platform; full deployment packaging M13 |
| WP4-CRASH | Immediate PG stop during uncommitted transaction; CP fail-closed/no fabrication; recovery, transactional durable rows, accounting duplicate rejection, CP reconnect | same | PASS | same | - |
| WP4-REGRESSION | Real PostgreSQL Go contract/migration/lock/centralized-profile suite | same | PASS | `final-verification/postgres-suite-final.log` | - |
| G-B12 | Long-poll timeout/wakeup/concurrency/offline tests + proxy-abort short-poll fallback/recovery/no duplicate delivery | Linux Go tests (TLS reverse proxy) | PASS | `final-verification/g-b12-proxy-fallback.log`, `go-test-race-linux.log` | External HTTP proxy/load benchmark remains M13/G-D05 |
| G-B10/G-B11 | Enrollment/replay/stale/tamper/wrong CA/cross-agent isolation/rotation overlap/revocation/in-flight poll/key modes | Go integration tests (Windows+Linux race) | PASS | `go-tests-windows.log`, `go-test-race-linux.log` | - |
| G-C06 | Full Go Agent protocol matrix + race + NATed/VM E2E + installer/helper/Agent/gateway lifecycle | Linux WSL2 + Go tests | PASS | logs above + `go-tests-windows.log` | Full distro/multi-VM chaos M13 |
| G-C08 | Dual-dialect migrations through 0011, constraints, lock contention, PostgreSQL production profile | Windows/Linux + real PostgreSQL 16.2 | PASS | `go-tests-windows.log`, `postgres-suite-final.log`, `pg-profile-crash.log` | - |
| G-C14 | Offline/reconnect accounting dedupe, authd TTL fail-closed/recovery, revoked credentials, no duplicates | real CP+2 Agents+authd PostgreSQL | PASS | `resilience-final.log`, `resilience-summary.json` | Full disk-full/VM outage campaign M13 |
| REG-GO | Full `go test ./... -count=1`, `go vet ./...`, `gofmt -l .`, static/secret/provenance/import constraints | Windows Go 1.27.3; Linux Go 1.27.5 | PASS | `go-tests-windows.log`, `go-vet-final.log`, `gofmt-final.log` | - |
| REG-FE | Frontend `vue-tsc`, ESLint max-warnings=0, Vitest 23 tests, Vite production build | Node v26.13.0 / npm 11.20.0 | PASS | `frontend-*-final.log` | Web dist tree unchanged |
| M11.1-HARNESS | Full M11.1 WSL harness | - | DEFERRED | M11 evidence preserved | Owner-deferred; not required for M12 |
| P2/P3 | M12 P2/P3 backlog | - | DEFERRED | - | Post-MCPR backlog, not required for M12 |
| RELEASE-GATES | G-D02-G-D12 M13 release gates (distro matrix, load, chaos/disk-full, pen-test, upgrade/DR, signing ceremony, docs) | - | NOT VERIFIED | - | M13 release scope; not started, no release readiness |

## 5. Remaining blockers / not verified

- No mandatory M12 completion blockers remain after final verification.
- `DEFERRED`: M11.1 full WSL harness remains owner-deferred; M12 P2/P3 backlog remains post-MCPR backlog.
- `NOT VERIFIED` (release/M13 scope, not M12 completion): full target distro/arch matrix (`G-D03`), performance/scale targets and external proxy load benchmark (`G-D05`), full security regression/pen-test (`G-D06`), upgrade/downgrade/clean-host DR matrix (`G-D07`), disk-full/retention/sizing (`G-D08`), key custody DR runbook (`G-D09`), production signing ceremony/offline verified bundle (`G-D10`), fresh-install posture/port/TLS release scan (`G-D11`), release docs/sign-off (`G-D12`), full multi-VM/hypervisor chaos/scale campaign.
- External PostgreSQL client tools (`pg_dump`/`pg_restore`/`pg_basebackup`) remain a documented operational prerequisite; in-app replacement not required.

## 6. Artifacts and provenance

Both artifacts built from clean commit `8e0eebbaed4a6d11741ddf9461d6ea9396936c29` (`dirty=false`) with pinned Core v2.14.1 hash `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, 13 artifacts, no `h2mp-server` binary/unit, signature verified with disposable Ed25519 public key (sha256 `d33210b7b17edfe4921513723c17e2fefded39c376f8d19370c7ac08c4b37527`):

- **v1 `1.0.0-m12`**: manifest sha256 `ea02a053cf0622ed50c64c699122d9cd4abcddea8408aa6af0ae02aa2b5fb694`; tar sha256 `e279795bc347207a5d7e69a82f45a688bba29b201764114c4db6b66d658607f7`.
- **v2 `1.0.0-m12.1`**: manifest sha256 `f399f8d34bd575c410f5854c88eaf7d392fed4fd4afe33ac5c3d2d0156e9288c`; tar sha256 `7ce63db9c79481bc4cd601e062fe2a75647c5bdede853eecc93df6f9772cb35c`.

Metadata (manifest/sig/public key/BUILD-INFO/SBOM/dependency inventory/release notes/provenance) archived under `research/m12-evidence/final-verification/artifacts/`; private signing key kept outside repository and not copied to evidence.

## 7. Repository state and confirmations

- Campaign implementation commits: `7600ec8`, `a06947c`, `da4b573`, `fcfb054`, `3baa2bf`, `a58de2a`, `d62d820`, `8e0eebb`; final implementation source commit `8e0eebbaed4a6d11741ddf9461d6ea9396936c29`. Documentation/evidence commit follows in final `git log`.
- Working tree after final evidence commit: clean (untracked assessment report committed intact; no unrelated user changes).
- No remote push, tag creation/modification, or release/publish operation was performed. Existing tags `v1.0.0-m11`, `v1.0.0-m11.1` unchanged.
- M11.1 VPS `109.248.162.160` was not accessed or modified; no production credentials/infrastructure used.
- M13 was not started; release readiness remains NO.
- Detailed evidence index: `research/m12-evidence/final-verification/README.md`; updated reports: `research/m12-progress.md`, `research/m12-completion-report.md`, `research/m12-evidence/README.md`, `architecture/implementation/gate-matrix.md`; preserved assessment: `research/m12-final-verification-gates-assessment.md`.
