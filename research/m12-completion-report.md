# H2MP M12 Completion Report (Closure)

Date: 2026-12-22
Milestone: M12 — Centralized Deployment, Remote Agents, PostgreSQL and Multi-Server Support
Authorization: M12 closure work packages A–D; M13 not started.
Baseline: `26c0461` + `854da05`; prior release tags `v1.0.0-m11` and
`v1.0.0-m11.1` untouched. No production VPS or external database was modified.

## A. Implementation summary

### A. Agent-only signed deployment
Implemented a separate signed Agent-only artifact and installer:
- `internal/release/bundle.go`, `internal/release/archive.go`: `channel=agent`
  layout (no `h2mp-server` binary/unit), safe bounded tar.gz extraction,
  `VerifyBundleArchive`, channel artifact validation.
- `scripts/release-build.ps1`/`.sh`, `scripts/release-tool/main.go`: Agent-only
  reproducible build (`-Channel agent` / `H2MP_RELEASE_CHANNEL=agent`), output
  `h2mp-agent-<version>-linux-amd64` with four Agent binaries, pinned Core
  v2.14.1, four Agent/helper/authd/instance units, SBOM/build info/signature.
- `internal/install/agent.go` + `cmd/h2mp-helper/main.go`: `install`, `upgrade`,
  rollback, `status`/`doctor`, `uninstall` with `--mode agent`; signature/hash/
  Core-pin/channel verification before mutation, preflight input validation,
  fixed owners/modes, one-time token via `0600` file or fd (never argv), pinned
  CP CA, token/cert/key in writable Agent `0700` state dir (`0600` files),
  anti-downgrade, snapshot rollback, mixed/standalone refusal, default-
  preserving uninstall/purge confirmation. No CP binary/unit/DB/master key
  installed; helper privilege boundary and pinned Core preserved.
- `internal/helm*` not changed; shared `h2mp-agent.service`/`h2mp-helper.service`
  no longer reference `h2mp-server.service`; helper unit passes fixed node
  backup paths.
- `internal/agent/remote_client.go`: creates secure TLS dirs, removes one-time
  token only after successful enrollment and reports removal failure.
- Tests/docs: `internal/install/agent_test.go`; docs
  `docs/deployment/centralized-server.md`, `implementation/docs/centralized-agent.md`.

### B. Remote backup, update and restore lifecycle
- Persistence: migration `0011_m12_lifecycle` (SQLite + PostgreSQL),
  `domain.RemoteLifecycleRecord`, `RemoteLifecycleRepository` in both adapters;
  schema tests updated to v11.
- Typed closed tasks `backup.node.create|verify|restore`, `update.node.apply`
  (`internal/ops/registry.go`), Agent handlers
  (`internal/agent/node_lifecycle.go`), helper RPCs `backup.create|verify|restore`,
  `update.apply|activate` (`internal/helper/backup.go`, `update.go`).
- Encrypted node backup format `internal/nodebackup` (AES-256-GCM, authenticated
  manifest/hashes, fixed allowlisted paths, `0600` storage), helper pre-restore
  snapshot + atomic restore rollback.
- CP service `internal/app/remote_lifecycle.go`: wrapped backup key custody
  (master-key envelope, no plaintext in task/logs), owning-Agent key release,
  node backup/restore views, verified signed Agent update upload/store,
  Agent mTLS artifact delivery, durable canary→percentage→rest wave plans with
  target task + heartbeat version health gate, failure halt, abort and bounded
  tick; terminal hooks update backups/restore ops/plans/audit truthfully.
- Gateway endpoints `/agent/v1/backups/{id}/key` and
  `/agent/v1/updates/{id}/artifact` with existing mTLS/replay/revocation checks;
  API routes/handlers and OpenAPI schemas (`handlers_remote_lifecycle.go`,
  `routes.go`, `handler.go` route-specific bounded upload limit); CLI commands
  in `commands_m11.go`; docs `api-m12.md`, `centralized-agent.md`,
  `backup-and-recovery.md`, `centralized-server.md`.
- Tests: `internal/helper/backup_test.go`, `internal/agentremote/remote_lifecycle_integration_test.go`
  (real installer/helper/Agent/gateway backup/restore/update), `internal/app/remote_lifecycle_test.go`,
  `internal/api/m12_closure_test.go`.

### C. PostgreSQL backup and PITR
- `internal/pgbackup/archive.go`: AES-256-GCM/Argon2id encrypted archive
  envelope with non-secret metadata (PG server/dump versions, schema/platform,
  source DB, hashes), decrypt/verify and compatibility checks.
- `internal/backup/archive.go`: optional `Meta` field for non-secret metadata.
- `internal/server/pgarchive.go`/CLI `h2mp-server pg-archive
  encrypt|decrypt|inspect` (recovery key via env var name only).
- `scripts/pg-backup.sh`: `backup`, `verify`, `restore`, `base-backup`,
  `pitr-restore` using external PostgreSQL tools; DSNs via `0600` file →
  temporary `0600` libpq service file (never argv/logs), `pg_dump -Fc`,
  `pg_restore --list`, `--single-transaction --exit-on-error`, compatibility/
  empty-target checks, `archive_mode` base backup + WAL `restore_command`
  recovery to target time/promotion, failure cleanup/no false success.
- Tests/evidence: `internal/pgbackup/archive_test.go`,
  `research/m12-evidence/closure/run_pg_closure.sh`,
  `postgres-backup-restore-pitr.log`; docs `backup-and-recovery.md`.

### D. Multi-node resilience and recovery verification
- Real-process harness `research/m12-evidence/closure/m12_resilience.py` +
  `run_resilience.sh`: disposable PostgreSQL 16.2, real `h2mp-server`, two
  independent `h2mp-agent` processes, real `h2mp-authd`, loopback stats fixture.
- Verified real CP outage/restart, Agent survival/reconnect, pending task
  execution exactly once with per-server binding/no duplicates, accounting WAL
  buffering and exact reconciliation, authd snapshot sync/TTL fail-closed and
  recovery, revoked Agent no dispatch.
- Evidence: `research/m12-evidence/closure/resilience-summary.json`,
  `resilience-run.log`.

## B. Verification matrix

| Requirement | Implementation | Evidence | Result |
|---|---|---|---|
| Signed Agent-only artifact separate from CP; reproducible/signature/provenance conventions | Done | `agent-release-build.log` (real artifact, pinned Core, 13 artifacts, signature verified) | PASS |
| Verify authenticity/integrity before install; refuse untrusted/corrupt/incompatible/downgrade/mixed | Done | `internal/install/agent_test.go`; root install log | PASS |
| Agent install/config without Control Plane; mTLS enrollment preserved; secure token/key/CA handling | Done | `agent-only-root-install.log` (modes 0600/0700, no server assets); `remote-lifecycle-integration.log` (enrollment through installed config) | PASS |
| Helper privilege separation preserved; Agent unprivileged; no remote shell | Done | static check; helper/Agent integration; code review | PASS |
| Safe service install/upgrade/rollback/status/uninstall | Implemented | temp-root install/upgrade/rollback/uninstall tests + real root install/uninstall (`--start=false`); live systemd start/upgrade on full VM matrix | PASS for tested paths; full VM/systemd matrix NOT VERIFIED |
| Remote backup initiation/result tracking; key custody; target verification | Done | helper backup tests; real E2E; app/API tests | PASS |
| Remote restore with pre-restore snapshot/rollback/verified target outcome | Done | helper tests + real E2E + failed-target app test | PASS |
| Remote update signed upload/distribution/verification; wave canary→percentage→rest; health gate/failure halt/abort | Done | app wave tests + real update E2E; core pin/signature re-verified | PASS |
| Durable operations/idempotency/restart/lease/history/audit/tenant isolation | Done | existing ops tests + new app/gateway tests + multi-process harness | PASS |
| PostgreSQL consistent encrypted backup/verify/metadata/compat/permissions | Done | `postgres-backup-restore-pitr.log`: real PG16.2 `pg_dump`, encrypted verify, wrong-key/tamper rejection | PASS |
| PostgreSQL restore validation (fresh isolated DB) | Done | same log: schema v11, marker data, non-empty refusal | PASS |
| PostgreSQL PITR with WAL archive and actual recovery | Done | same log: `archive_mode=on`, base backup, recovery target, promoted, before-row present/post-row excluded | PASS |
| Least-privilege DB access | Done | executable `internal/store/postgres/roles.sql`; existing PG roles/profile docs | PASS (existing template; deployment exercise M13) |
| Real multi-node CP outage/reconnection/task isolation/duplicate execution | Done | `resilience-summary.json` real CP + 2 Agents | PASS |
| Accounting WAL during outage/dedupe/no fabricated/discarded gaps | Done | real harness 150→340 exact reconciliation + existing M7 gap/WAL tests | PASS for tested matrix; full disk-full outage NOT VERIFIED |
| Authd sync/TTL fail-closed/recovery/revoked credentials | Done | real authd harness + existing authd snapshot tests | PASS |
| Regression Mode A SQLite / Mode B PostgreSQL / security/static/frontend | Done | `go-tests.log`, `postgres-tests.log`, `linux-unit-tests.log`, `static-check.log`, `frontend-*.log` | PASS |
| `go test -race` | Attempted | no GCC/CGO available (`go-test-race.log`) | NOT VERIFIED |
| Explicit external HTTP proxy long-poll timeout/load benchmark (G-B12) | Not executed | deferred/M13 | NOT VERIFIED |
| Full M11.1 WSL harness | Not run by owner deferral | M11.1 evidence preserved | DEFERRED |
| M12 P2/P3 backlog | Not implemented in M12 | backlog docs/gates | DEFERRED |

## C. Security review

- Reviewed new installer preflight/verification, token/CA/key file modes and
  paths, archive extraction bounds/path traversal/symlink rejection, helper
  fixed allowlists, backup key wrapping/release binding, replay/revocation on
  new Agent endpoints, update signature/Core pin/digest checks, wave failure
  semantics and audit/log redaction.
- **New finding `M12-SEC-02` (Medium, fixed):** initial Agent-only install
  mutated directories/config/CA before validating the enrollment token, so an
  invalid token could leave partial host state and a later rerun could ignore
  new input. Fixed by preflight validation before mutation; covered by
  `TestAgentInstallRejectsUntrustedAndInsecureInputs` (including Linux).
- **New finding `M12-SEC-03` (Low/Medium, fixed):** documented Agent TLS/key/
  token paths under read-only `/etc/h2mp-agent` conflicted with the hardened
  systemd `ProtectSystem=strict` unit; fixed by placing mutable credentials/token
  under `/var/lib/h2mp-agent/{tls,enroll.token}` (`0700`/`0600`) and CP CA at
  `/etc/h2mp/agent-cp-ca.pem`; docs/tests updated.
- **New finding `M12-SEC-04` (Low, fixed):** helper update activation after
  result report avoids losing task outcome while restarting the Agent; Agent
  result is durably reported before activation and CP requires target-version
  heartbeat for success.
- Prior `M12-SEC-01` server-scoped task isolation remains fixed and tested.
- No secrets/canaries committed; test passwords/keys are runtime-generated or
  disposable; token/key material never printed in evidence; recovery keys via
  env name only; DSNs from `0600` files.
- Remaining risks: `go test -race` and external proxy timeout not verified;
  full VM/systemd chaos and P2/P3 backlog deferred; external PostgreSQL tools
  and key custody remain operator prerequisites.

## D. Outstanding gaps

1. `go test -race` NOT VERIFIED (no GCC/CGO in build environment).
2. G-B12 explicit external HTTP proxy long-poll timeout/load benchmark NOT VERIFIED.
3. Full Agent-only live systemd service activation/upgrade/rollback across the
   target VM matrix NOT VERIFIED (real root install/uninstall with `--start=false`
   and temp-root upgrade/rollback passed; live service activation needs a
   reachable CP/VM campaign; M13 matrix).
4. Full multi-VM NATed CP outage/disk-full/scale/chaos campaign NOT VERIFIED;
   real multi-process WSL CP/2 Agents/authd outage/reconnect/TTL scenario PASS.
5. M11.1 full WSL harness remains owner-DEFERRED and was not rerun.
6. M12 P2/P3 backlog (Realm, Mimic, ECH, speed test, HWID, portal, Telegram,
   locale expansion, legacy import, container images) remains DEFERRED.
7. External PostgreSQL client tools (`pg_dump`/`pg_restore`/`pg_basebackup`)
   remain an operational prerequisite; in-app PostgreSQL backup/PITR is not
   added (documented wrapper/runbook provided).

## E. Repository state

- Branch: `master`.
- Prior commits preserved: `26c0461`, `854da05`; tags `v1.0.0-m11`,
  `v1.0.0-m11.1` unchanged.
- Final commit hashes: see `git log -3` after closure commits; all commits
  authored/committed by `AhmadGolbooee <golbouei@gmail.com>`.
- Working tree: all M12 closure implementation/docs/evidence/tests committed;
  no remote operation (`git push`) performed; no release/tag published.
- VPS `109.248.162.160` untouched; no production credentials/infrastructure
  used.

## F. Final M12 decision

**M12 IMPLEMENTED — VERIFICATION INCOMPLETE**

All four authorized closure work packages are implemented and covered by real
PostgreSQL/Linux/multi-process tests, but mandatory verification is still
incomplete for `go test -race`, G-B12 explicit proxy timeout/load benchmark,
live full-VM Agent-only systemd activation/upgrade matrix, and full multi-VM
chaos/scale testing (M13/release scope). M12 is not promoted to COMPLETE, no
production release was published, and M13 was not started. Stop here and await
explicit M13 authorization.

## G. Addendum - Final verification and remediation campaign (2026-12-23)

Historical closure sections A-F are preserved. The owner subsequently authorized
a complete M12 final verification and remediation campaign. All mandatory M12
gaps identified by `research/m12-final-verification-gates-assessment.md` were
resolved with executed evidence; final artifacts were rebuilt from clean commit
`8e0eebb` (`dirty=false`) and live systemd/centralized VM/PostgreSQL crash/G-B12/
race/regression verification completed.

**Superseding final decision: `M12 COMPLETE`**.

- Mandatory M12 verification matrix: `research/m12-final-verification-campaign-report.md` section 4.
- Evidence directory: `research/m12-evidence/final-verification/` (index in its `README.md`).
- Defects fixed: G-B12 short-poll fallback; idempotent two-phase PostgreSQL role template; migration-ledger DDL skip for runtime role; authd runtime CA cleanup on purge; authd multi-UID control socket for remote Agent; CLI borrowed secret-fd ownership/finalizer; deterministic poll concurrency tests; stale evidence/dirty artifact provenance remediation.
- Release readiness remains **NO**: `G-D02`-`G-D12`/M13 release gates remain open and M13 was not started. No production release/tag/push/VPS mutation occurred; `v1.0.0-m11` and `v1.0.0-m11.1` unchanged.
