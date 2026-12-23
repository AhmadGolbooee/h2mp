# H2MP M12 Final Verification Gates Assessment

Date: 2026-12-22  
Scope: Read-only assessment of remaining M12 verification requirements and release gates.  
Baseline: `master` at `1cfca320bb1f7fa9cd4d8cd48d1b9174e872fcd4`; closure implementation commit `a859798b8e6cb3b9444d1e3fe7183d40b41c9840`; prior tags `v1.0.0-m11` and `v1.0.0-m11.1` unchanged.  
Assessment mode: Repository history, plans, ADRs, reports, source test definitions, and committed evidence logs were inspected only. **No tests were executed, no implementation/configuration was changed, no release/push/tag/VPS/M11.1 harness/M13 action was taken.** This document is the only new file.

## 1. Executive conclusion

**Formal M12 completion: NO — NOT COMPLETE.** The prior closure status `M12 IMPLEMENTED — VERIFICATION INCOMPLETE` remains accurate and should be retained. Several mandatory M12 verification requirements are either unverified, not actually executed on the committed tree, or contradicted by the committed evidence.

**M12 release readiness: NO — NOT RELEASABLE.** Even after the mandatory M12 items are closed, release readiness still requires the M13 / `G-D02`–`G-D12` gates. M12 completion and release readiness are separate decisions.

**Starting M13 separately: DO NOT START.** M12 must first close its mandatory verification gates (or the owner must explicitly reclassify them). M13 remains unauthorized and is not a substitute for M12 closure. After M12 is formally accepted, M13 may be authorized separately.

### Mandatory M12 gaps identified

1. **`go test -race` is not verified** (`research/m12-evidence/go-test-race.log`: `NOT VERIFIED: gcc/CGO unavailable`). `G-C06` explicitly requires the race detector, and `architecture/implementation/testing-strategy.md` requires `-race` for every package/milestone with concurrency.
2. **G-B12 proxy-timeout/fallback behavior is not verified.** Existing tests cover bounded long-poll, concurrent poll cap, wrong-CA/replay/stale/tamper, and offline reporting, but no committed test or evidence exercises a proxy-like or external HTTP intermediary terminating a long poll before the server hold, followed by Agent timeout handling, backoff, short-poll/fallback behavior, and recovery. G-B12 requires tests to pass; only the separate load benchmark belongs to `G-D05`/M13.
3. **Committed Linux test evidence contains a FAIL while reports claim PASS.** `research/m12-evidence/linux-unit-tests.log` ends with:
   `--- FAIL: TestAgentInstallRejectsUntrustedAndInsecureInputs (0.08s)` / `agent_test.go:317: insecure Control Plane URL accepted` / `FAIL`.
   The M12 report/progress/evidence index claim Linux tests PASS. A clean Linux rerun (and fix if still failing) is mandatory before M12 can close.
4. **The M12 explicit exit condition "multi-node Mode B VM evidence archived" is not satisfied.** The closure resilience harness is real multi-process WSL on one host over loopback (`closure/resilience-summary.json`), not a NATed multi-node VM run. There is no archived evidence for:
   - NATed node enrollment and outbound-only/no-inbound-port validation (port scan);
   - live Agent-only systemd activation/upgrade/rollback (root install used `--start=false`, `services_started:false`);
   - an Agent crash/stop leaving the core/authd data plane serving on a Mode B VM.
5. **PostgreSQL production-profile verification is incomplete.** Real PostgreSQL 16.2 contract, migration, lock, backup/restore, and WAL PITR tests passed in committed logs, but the logs/harnesses use trust authentication / `sslmode=disable` and do not execute the least-privilege non-owner runtime role, TLS connection, private listener, or non-default credential path. The explicit M12 required test also includes PostgreSQL **crash** recovery; no immediate-stop/restart PostgreSQL crash evidence exists. `roles.sql` exists as a template, not as executed verification.
6. **Signed Agent-only artifact evidence is not bound to the committed clean tree.** `research/m12-evidence/closure/agent-release-build.log` records `commit=854da053... dirty: true` (the baseline commit, built before closure commit `a859798` with uncommitted changes). The claimed reproducible/signature/provenance evidence should be regenerated from a clean committed tree with `dirty=false` and a commit matching the implementation.

### Evidence that is already supported (not re-executed here)

Committed logs support PASS for: full `go test ./...` on the Windows host; `go vet`; `gofmt`; static/secret/provenance checks; real PostgreSQL 16.2 contract/migration/lock and backup/restore/PITR; real root Agent-only install/uninstall with `--start=false`; real Linux installer/helper/Agent/gateway backup-restore-update integration (temp-root); real WSL multi-process CP + two Agents + authd outage/reconnect/TTL/revocation drill; and frontend typecheck/lint/unit tests. These establish substantial implementation evidence, but they do not close the mandatory gaps above.

## 2. Evidence-based gate matrix

Classification vocabulary: `MANDATORY_M12`, `MANDATORY_RELEASE`, `RECOMMENDED`, `OPTIONAL_HARDENING`, `DEFERRED_BY_OWNER`, `NOT_REQUIRED_FOR_M12`.

### 2.1 M12 exit gates and closure deliverables

| Gate / deliverable | Requirement source | Existing evidence (committed) | Assessment | Classification / target |
|---|---|---|---|---|
| `G-B10` request integrity / canonical `/agent/v1` | `milestone-plan.md` M12; `gate-matrix.md` G-B10; `agent-protocol.md` | `remote_integration_test.go` replay/stale/tamper/wrong-CA/cross-agent tests; `go-tests.log` PASS | **PASS in covered scope** | Closed for M12 |
| `G-B11` PKI rotation/revocation/key storage | `gate-matrix.md` G-B11; `component-strategy.md` C08 | Separate Agent CA, CSR, rotation overlap, in-flight revocation, 0600 key tests; `go-tests.log` PASS | **PASS in covered scope** | Closed for M12 |
| `G-B12` long-poll limits and proxy fallback | `gate-matrix.md` G-B12; `testing-strategy.md` §2.3; `agent-protocol.md` | Concurrent poll cap and bounded poll tests; `TestRemoteNodeStaleHeartbeatReportedOffline`; `TestRemoteAgentRuntimeExecutesTypedTaskAndReportsResult`; explicit proxy fallback/termination test absent | **PARTIAL — mandatory test gap** | `MANDATORY_M12` for proxy-like timeout/fallback test; `MANDATORY_RELEASE` for load benchmark (`G-D05`) |
| `G-C06` full Go Agent protocol matrix | `gate-matrix.md` G-C06; `testing-strategy.md` M12 | mTLS/enrollment/replay/rotation/in-flight revocation tests; real Linux lifecycle E2E log PASS; WSL multi-process resilience PASS; **race detector NOT VERIFIED**; **NATed VM E2E not archived**; Linux unit log contains FAIL | **PARTIAL / NOT CLOSED** | `MANDATORY_M12` for race, Linux rerun, NATed VM E2E, live Agent-only systemd, Agent crash data-plane evidence |
| `G-C08` dual-dialect schema/migrations | `gate-matrix.md` G-C08; `testing-strategy.md` M12 | SQLite/PostgreSQL migrations through `0011_m12_lifecycle`; `postgres-tests.log`: contract suite, migration lifecycle, lock contention, tenant isolation PASS | **PASS for schema/migration/contract scope; production profile gaps remain** | Schema closure PASS; production role/TLS and crash verification `MANDATORY_M12` |
| `G-C14` offline/reconnect reconciliation (remote) | `gate-matrix.md` G-C14; `milestone-plan.md` M12 | `resilience-summary.json`: real CP + 2 Agents + authd outage, reconnect, exactly-once tasks, accounting WAL reconciliation, authd TTL fail-closed/recovery, revoked Agent rejection PASS | **PASS for real multi-process loopback matrix; no multi-VM/chaos evidence** | Closed for covered matrix; VM/multi-node evidence and full chaos under M12 VM/Release rows |
| PostgreSQL production profile (role/TLS/private listener/non-default credentials) | `milestone-plan.md` M12 C05/security requirements; `component-strategy.md` C05; `testing-strategy.md` M12 | `roles.sql` template only; test harness uses trust auth and `sslmode=disable`; `implementation/docs/persistence.md` notes the non-owner role test remains; no executed role/TLS evidence in logs | **NOT VERIFIED** | `MANDATORY_M12` |
| PostgreSQL crash recovery | `milestone-plan.md` M12 Required tests; `testing-strategy.md` M12 | Contract/migration/lock tests and backup/restore/PITR logs exist; no `pg_ctl -m immediate` / crash-restart drill | **NOT VERIFIED** | `MANDATORY_M12` |
| Agent-only signed deployment: functional verify/install/upgrade/rollback | `milestone-plan.md` M12 C24; `deployment-modes.md` §2.3; `gate-matrix.md` G-C13 | `agent-release-build.log` PASS (but dirty build); root install/uninstall log PASS with `services_started:false`; temp-root upgrade/rollback tests in Go logs | **PASS for tested non-live paths; provenance caveat** | Functional scope PASS; clean-tree artifact/evidence `MANDATORY_M12` |
| Agent-only signed artifact provenance/reproducibility | `milestone-plan.md` M12 C24; `ADR-011`/`ADR-014`; `gate-matrix.md` G-C13/G-D10 | `agent-release-build.log` shows `commit=854da053... dirty: true`; build occurred on baseline commit with uncommitted closure changes | **NOT VERIFIED on clean committed tree** | `MANDATORY_M12` clean-tree re-verification; production ceremony `MANDATORY_RELEASE` |
| Remote backup/restore/update lifecycle | `milestone-plan.md` M12 C18/C24; `deployment-modes.md` §2.6 | Real Linux signed installer + helper + Agent + gateway backup/restore/update log PASS; app/API/helper tests PASS; temp-root systemd not live | **PASS for temp-root/real-process lifecycle; live VM/systemd wave not verified** | Covered implementation PASS; live VM/systemd E2E `MANDATORY_M12`; full multi-VM waves/chaos `MANDATORY_RELEASE` |
| PostgreSQL backup/restore/PITR | `milestone-plan.md` M12 C05; `ADR-013`; `gate-matrix.md` G-C11/G-C12 | `postgres-backup-restore-pitr.log`: real PG16.2 `pg_dump`, encrypted archive, wrong-key/tamper rejection, transactional restore, base backup/WAL PITR PASS | **PASS for tested isolated scope** | Closed for M12 evidence; release clean-host/size/runbook `MANDATORY_RELEASE` |
| Multi-node Mode B VM evidence (explicit exit condition) | `milestone-plan.md` M12 explicit exit conditions; `testing-strategy.md` M12 mandatory evidence; `acceptance-criteria.md` PANEL-01/02 | WSL loopback multi-process harness PASS; no multi-VM/NAT/systemd/port-scan transcript; root install `--start=false` | **NOT SATISFIED** | `MANDATORY_M12` |
| Live Agent-only systemd activation/upgrade/rollback on validated Linux VM | `milestone-plan.md` M12 C24; `component-strategy.md` C24; `ADR-011`; `gate-matrix.md` G-C13 | Root install/uninstall log explicitly `services_started:false`; `run_agent_root_test.sh` passes `--start=false`; no live systemd upgrade/rollback log | **NOT VERIFIED** | `MANDATORY_M12` on validated Ubuntu 24.04 amd64 platform; full distro/arch matrix `MANDATORY_RELEASE` |
| NATed node enrollment/outbound-only/no inbound port scan/Agent crash data-plane survival | `milestone-plan.md` M12 acceptance/required tests; `testing-strategy.md` §2.3; `acceptance-criteria.md` PANEL-01/02 | Loopback integration tests only; no network namespace/NAT/port-scan evidence; resilience harness stops CP, not Agent/VM; M11 Mode A core survival evidence is not a Mode B multi-node VM transcript | **NOT VERIFIED for Mode B** | `MANDATORY_M12` |
| `go test -race` | `gate-matrix.md` G-C06; `testing-strategy.md` every package/concurrency | `go-test-race.log`: `NOT VERIFIED: gcc/CGO unavailable` | **NOT VERIFIED** | `MANDATORY_M12` |
| Linux test suite evidence | `testing-strategy.md`; closure reports | `linux-unit-tests.log` ends in `FAIL TestAgentInstallRejectsUntrustedAndInsecureInputs` at `agent_test.go:317`; report/progress/index claim PASS | **FAILED / CONTRADICTORY** | `MANDATORY_M12` rerun and resolve |
| Full target distro/systemd/arch matrix | `gate-matrix.md` G-D03; `ADR-011`; `milestone-plan.md` M13 | Only Ubuntu 24.04 amd64 WSL2 validated in M11; M12 closure VM matrix not run | **NOT VERIFIED** | `MANDATORY_RELEASE` (M13 / `G-D03`) |
| Full multi-VM NAT/disk-full/clock/scale/chaos campaign | `milestone-plan.md` M12 known limitations + M13; `gate-matrix.md` D02/D05/D08; `testing-strategy.md` M13 | Not executed; explicitly deferred by M12 reports | **NOT VERIFIED** | `MANDATORY_RELEASE` (M13), not a formal M12 completion item beyond the minimum VM/NAT E2E above |
| Explicit proxy long-poll timeout/load benchmark | `gate-matrix.md` G-B12 residual / G-E07 / G-D05 | Not executed; docs explicitly record external proxy benchmark as unverified | **NOT VERIFIED** | `MANDATORY_RELEASE` (M13 / `G-D05`); separate from the mandatory G-B12 functional proxy-timeout test |
| Full M11.1 WSL harness | `m12-preflight-report.md` owner deferral; M11 evidence | Not rerun; prior M11/M11.1 evidence preserved | **DEFERRED** | `DEFERRED_BY_OWNER` |
| M12 P2/P3 backlog (Realm, Mimic, ECH, speed test, HWID, portal, Telegram, locales, legacy import, containers) | `m12-preflight-report.md`; `future-platform-capabilities.md`; M12 scope | Not implemented/not verified; no mock-only claims | **Not required for M12 baseline** | `NOT_REQUIRED_FOR_M12` (post-MCPR backlog) |
| External PostgreSQL client tools / in-app PG backup | M12 docs/runbook; M12 known limitations | `scripts/pg-backup.sh` and runbook documented; external `pg_dump`/`pg_restore`/`pg_basebackup` remain operational prerequisite | Accepted architecture; not a missing M12 feature | `NOT_REQUIRED_FOR_M12` for in-app replacement; operator availability/clean-host runbook `MANDATORY_RELEASE` (`G-D07`/`G-D09`/`G-D12`) |
| Release gates `G-D02`–`G-D12` (MCPR, distro matrix, performance/scale, security/pen-test, upgrade/DR, disk-full, key ceremony, posture/TLS, docs) | `gate-matrix.md` §4; `milestone-plan.md` M13 | M12 evidence covers only partial prerequisites; M13 not authorized/started; production signing ceremony not done | **NOT READY** | `MANDATORY_RELEASE` (M13) |
| CI automation/evidence provenance hardening | Recommended engineering control; ADR-014 | Existing evidence logs are manually assembled; Linux log contradiction and dirty artifact show manual release risk | Not a gate requirement by itself | `RECOMMENDED` |
| Extended soak/fuzz/chaos beyond required release suite; automated proxy/network impairment; evidence manifest hashing; Agent-only `systemd-analyze` deep review | Optional hardening beyond minimum/release requirements | No additional evidence | Not required to claim the milestone, but valuable | `OPTIONAL_HARDENING` |

## 3. Minimum remaining verification plan (mandatory M12 only)

Execute only after explicit owner authorization; do not start M13 or release work. All final logs should be committed with the clean commit hash and must not be replaced by claims from earlier dirty runs.

1. **Freeze a clean committed baseline and rerun Linux tests.**
   - Confirm `git status --porcelain` is empty and record `git rev-parse HEAD` in evidence.
   - Reproduce `TestAgentInstallRejectsUntrustedAndInsecureInputs` on Linux/WSL. Fix the implementation/test ordering or validation issue if it still fails; then rerun the full Linux-targeted test set (Agent, AgentRemote, Server, Helper, Install, and lifecycle tests) and archive a PASS log with no FAIL lines.
   - Closes the committed evidence contradiction (`linux-unit-tests.log` vs reports).

2. **Run the race detector.**
   - In a Linux/WSL environment with GCC/CGO available, run `CGO_ENABLED=1 go test -race ./... -count=1` (and targeted concurrent Agent/AgentRemote/ops/API packages if a full run is impractical in one step).
   - Archive the command, environment, and PASS log; no "not verified" placeholder.
   - Closes `G-C06` race requirement.

3. **Verify G-B12 proxy-timeout/fallback behavior.**
   - Add/execute an integration test using a local TLS relay or proxy that terminates an HTTP long poll earlier than the server hold (for example 1–2 s while the CP holds up to 25 s).
   - Verify: timeout is classified as normal/transient; Agent backs off within documented bounds and reconnects; documented short-poll/fallback behavior is observable (if adaptive short-poll reduction is required by the accepted contract, the test must exercise it and any missing behavior must be fixed); no false offline during short interruptions; pending task wakeup and per-Agent concurrent-poll cap still hold.
   - Keep the external proxy/load benchmark out of this minimum step; it is a `G-D05`/release item.
   - Closes mandatory G-B12 test gap.

4. **Execute a live Agent-only signed systemd and NATed multi-node VM E2E on the validated Linux platform.**
   - Use a clean signed Agent-only bundle from the committed tree and a root VM with systemd (Ubuntu 24.04 amd64 is the validated platform; broader matrix stays M13).
   - Start services (`--start=true`, not `--start=false`), verify active/enabled units and service users/modes; enroll through a NATed/outbound-only network path with one-time token + pinned CP CA; perform a port scan/listener check proving no inbound Agent listener; verify heartbeat/no secrets; execute a remote typed operation, remote node backup, restore with pre-restore snapshot, signed update wave/health gate, rollback path, and decommission/revocation.
   - Crash/stop the Agent (and separately exercise CP outage) and confirm the Hysteria core/authd data plane continues serving and reconnect restores management without duplicate execution.
   - Archive real VM command transcripts and evidence; this satisfies the M12 explicit exit condition "multi-node Mode B VM evidence archived" and the NATed/Agent-crash checks.
   - Closes live systemd, NATed VM, port-scan, Agent-crash, and multi-node VM evidence gaps.

5. **Verify PostgreSQL production profile and crash recovery against real PostgreSQL 16.2.**
   - Apply `internal/store/postgres/roles.sql` with distinct migration and non-owner runtime roles, non-default credentials, TLS enabled with CA/hostname verification (`sslmode=verify-full`), and a private/loopback listener; run migrations and CP/repository tests with the runtime role. Verify DDL is denied to the runtime role and audit UPDATE/DELETE is denied by privilege plus trigger.
   - Run a crash drill: start CP/worker activity against PostgreSQL, stop PostgreSQL immediately (`pg_ctl -m immediate`), restart it, and verify committed state, leases/task dedupe, and recovery without lost/duplicated execution. Archive both logs.
   - Closes M12 production role/TLS/profile and PostgreSQL crash requirements. Existing backup/restore/PITR evidence remains valid and can be referenced.

6. **Regenerate clean-tree Agent-only artifact and lifecycle evidence.**
   - Build with `-Channel agent`/`H2MP_RELEASE_CHANNEL=agent` on the clean committed tree without `-AllowDirty`/`H2MP_ALLOW_DIRTY`; verify `dirty=false`, commit matches HEAD, signature/Core pin/SBOM/provenance verify, and repeat real root install/uninstall plus the real helper/Agent/gateway lifecycle test against that artifact.
   - Archive clean logs. This replaces the `commit=854da05`, `dirty: true` evidence and closes the M12 provenance gap.

7. **Regression and owner review.**
   - Rerun affected regression suites: full `go test ./...`, `go vet`, `gofmt`, static/secret/provenance, real PostgreSQL 16.2 tests, Linux tests, frontend typecheck/lint/unit tests, and the closure E2E/resilience logs as needed after fixes.
   - Update `research/m12-progress.md`, `research/m12-completion-report.md`, `research/m12-evidence/README.md`, and `architecture/implementation/gate-matrix.md` with clean evidence paths and commit hashes; obtain explicit owner acceptance/review of M12.
   - Only then may M12 be promoted from `M12 IMPLEMENTED — VERIFICATION INCOMPLETE` to complete.

## 4. Optional hardening plan

These items do **not** substitute for the mandatory M12 plan or M13 release gates:

- Add CI jobs that require GCC/CGO race tests, Linux tests, real PostgreSQL tests, NAT namespace/proxy timeout tests, and clean-tree artifact verification, with evidence-retention links.
- Add evidence-manifest hashing and commit-stamped metadata so logs cannot be accidentally mixed across dirty trees or fail/pass runs.
- Extend fuzzing/soak testing of remote long-poll, strict JSON, replay store, proxy flapping, update-wave interruption, and accounting WAL under network impairment.
- Add additional failure-injection coverage around remote backup/update waves (kill during apply, disk-full during archive/staging, restart during health gate) and larger archive streaming checks.
- Add deeper `systemd-analyze security` / posture review for the changed shared Agent/helper unit ordering and Agent-only layouts (note: required release hardening evidence still belongs to C13/D03/D11).
- Expand cross-module canary scans and operational documentation/troubleshooting for proxy, NAT, PostgreSQL TLS/role, and break-glass recovery.

## 5. Release readiness assessment

**Mode B / MCPR release readiness: NOT READY.**

Two independent reasons:

1. **M12 itself is not formally complete** because mandatory M12 verification items above are open. The implementation is substantial and existing tests cover many required behaviors, but the gate definition requires executed evidence, and several required tests/evidence are missing or contradicted.
2. **Release gates remain open by design.** Per `architecture/implementation/gate-matrix.md` and `milestone-plan.md` M13, release requires `G-D02`–`G-D12`: full MCPR acceptance, target distro/systemd/arch matrix (`G-D03`), performance/scale targets (`G-D05`), full security regression/pen-test (`G-D06`), upgrade/downgrade/clean-host DR (`G-D07`), disk-full/retention/sizing (`G-D08`), key custody/escrow DR runbook (`G-D09`), production signing key ceremony/offline verified bundle (`G-D10`), fresh-install posture/port/TLS scan (`G-D11`), and documentation/runbooks/known-limitations sign-off (`G-D12`). M11's Mode A release gate also remained `PARTIAL — pending owner signoff`, and the production signing ceremony was not done.

Existing release constraints remain in force: single active CP/no active-active HA (`G-E10`), accepted proxy/long-poll overhead (`G-E07`), external PostgreSQL client tools as operator prerequisite, and owner-deferred M11.1 full WSL harness. Existing `v1.0.0-m11` and `v1.0.0-m11.1` tags and the VPS `109.248.162.160` were not modified or accessed by this assessment; no release/push/tag was performed.

## 6. Final recommendation

- **Retain the status `M12 IMPLEMENTED — VERIFICATION INCOMPLETE`.** Do not mark M12 complete and do not publish or tag a release.
- **Do not start M13 yet.** Await explicit owner approval of the minimum remaining verification plan (Section 3), then execute only authorized verification/fixes with clean committed evidence. Reassess M12 gates after those logs exist.
- **After mandatory M12 verification and owner review pass**, M12 can be formally closed; M13 can then be authorized separately and must close `G-D02`–`G-D12` before any release.
- **Repository state at assessment time:** branch `master`; working tree had no modifications before this report; the only new file from this assessment is `research/m12-final-verification-gates-assessment.md`. Stop here and await explicit owner approval.
