# H2MP M12 Progress Report (Closure)

Date: 2026-12-22
Milestone: M12 — Centralized Deployment, Remote Agents, PostgreSQL and Multi-Server Support
Authorization: M12 closure work packages A–D only; M13 is not authorized.
Baseline commits: `26c0461` (centralized baseline) and `854da05` (baseline evidence).

## Closure work completed

### WP A — Agent-only signed deployment
- Added signed `channel=agent` bundle format/layout validation and safe archive
  extraction (`internal/release/bundle.go`, `internal/release/archive.go`).
- Extended reproducible release builds with `-Channel agent` /
  `H2MP_RELEASE_CHANNEL=agent`; artifact name `h2mp-agent-<version>-linux-amd64`,
  containing `h2mp`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, pinned Core and
  Agent/helper/authd/instance units, with no `h2mp-server` binary/unit.
- Added `h2mp-helper install|upgrade|rollback|status|doctor|uninstall --mode agent`
  (`internal/install/agent.go`, `cmd/h2mp-helper/main.go`):
  signature/hash/Core-pin/channel verification before mutation, fixed
  ownership/modes, token via `0600` file or fd (never argv), remote config
  `/etc/h2mp/agent.json`, pinned CP CA `/etc/h2mp/agent-cp-ca.pem`, and
  token/cert/key under `/var/lib/h2mp-agent/` (`0700`/`0600`) so the hardened
  unit can rotate/delete them; preflight validation prevents partial mutation;
  snapshot rollback, anti-downgrade, mixed-install refusal, default-preserving
  uninstall, doctor/status checks.
- Removed server-unit ordering `Wants/After` from shared Agent/helper units so
  the Agent-only bundle has no Control Plane dependency; helper unit uses fixed
  paths for node backup operations.
- Real artifact build/verification with pinned Core and real root install/uninstall
  executed in isolated WSL (`research/m12-evidence/closure/agent-*.log`).

### WP B — Remote backup/update/restore lifecycle
- Forward migration `0011_m12_lifecycle` in both SQLite and PostgreSQL for
  durable `remote_lifecycle_records` (wrapped backup keys, update artifacts,
  update plans).
- Typed closed task types `backup.node.create|verify|restore`,
  `update.node.apply`; Agent handlers in `internal/agent/node_lifecycle.go`.
- Helper typed RPCs `backup.create|verify|restore` over peercred socket:
  fixed allowlisted node paths only, encrypted `h2mp-nodebackup-v1` archive
  (`internal/nodebackup`), manifest/hash verification, `0600` storage, durable
  encrypted pre-restore snapshot, atomic apply with rollback on failure.
- CP wrapped per-backup key custody (`internal/app/remote_lifecycle.go`), key
  release only to owning Agent over mTLS, never in task parameters/logs.
- Signed Agent update upload with server-side signature/layout/Core-pin
  verification before storage; Agent mTLS download + digest verification +
  Helper `update.apply` delegating to existing installer logic (`ApplyAgentUpdateStage`);
  durable update plans with canary→percentage→rest waves, target task success
  **and** Agent heartbeat version health gate, failure halt, safe abort, bounded
  tick recovery; result reported before Agent activation.
- API routes (`internal/api/handlers_remote_lifecycle.go`, OpenAPI schemas),
  CLI commands (`backup create-remote|list-remote|restore-remote`,
  `update upload-bundle|bundles|plan|plans|plan-status|plan-abort`), durable
  audit/operation history and tenant/server isolation.
- Real Linux integration (signed Agent-only installer + real helper + real Agent
  runtime + real mTLS gateway + real update apply) PASS
  (`research/m12-evidence/closure/remote-lifecycle-integration.log`).

### WP C — PostgreSQL backup and PITR
- Added `internal/pgbackup` archive envelope (AES-256-GCM/Argon2id, metadata,
  hashes, compatibility checks) and `h2mp-server pg-archive
  encrypt|decrypt|inspect` CLI.
- Added `scripts/pg-backup.sh` with `backup`, `verify`, `restore`,
  `base-backup`, `pitr-restore`: DSN from `0600` file via temporary libpq
  service file (never argv/logs), recovery key via env var name, `pg_dump`
  custom format, `pg_restore --list`, encrypted `0600` archive in `0700` dir,
  transactional restore into fresh isolated DB, compatibility/empty-target
  checks, WAL base backup and recovery to selected target time with promotion;
  failure handling for missing/corrupt/untampered prerequisites.
- Real PostgreSQL 16.2 WSL verification PASS: logical backup/verify,
  wrong-key/tamper rejection, restore schema v11 + marker row,
  non-empty-target refusal, WAL archive + base backup + PITR recovering
  pre-target row while excluding post-target row
  (`research/m12-evidence/postgres-backup-restore-pitr.log`).

### WP D — Multi-node outage, reconnection and authd resilience
- Added real-process Python harness (`research/m12-evidence/closure/m12_resilience.py`,
  `run_resilience.sh`): disposable PostgreSQL 16.2, real `h2mp-server`,
  two independent real `h2mp-agent` processes, real `h2mp-authd`, loopback
  stats endpoint fixture.
- Verified: authd signed snapshot sync; real CP process stop/restart; Agents
  survive outage; pending tasks for each node execute exactly once after
  reconnect with no cross-server assignment; accounting WAL buffers during
  outage and reconciles exactly once after reconnect (340 bytes, no double
  charge); authd TTL expiry fail-closed during outage and fresh snapshot
  recovery after CP restart; revoked Agent cannot receive queued work.
  Evidence: `research/m12-evidence/closure/resilience-summary.json`,
  `resilience-run.log`.

## Tests executed

| Area | Status | Evidence |
|---|---|---|
| Full Go suite `go test ./... -count=1` | PASS | `research/m12-evidence/go-tests.log` |
| `go vet ./...`, `gofmt -l .` | PASS | `go-vet.log`, `gofmt.log` |
| Static/secret/provenance/import constraints | PASS | `static-check.log` |
| PostgreSQL 16.2 full suite incl. migration 0011/contracts/locks/profile | PASS | `postgres-tests.log` |
| PostgreSQL 16.2 backup/restore + WAL PITR | PASS | `postgres-backup-restore-pitr.log` |
| Linux cross-compiled Agent/AgentRemote/Server/Helper/Install tests (incl. real helper/installer lifecycle) | PASS | `linux-unit-tests.log` |
| Real multi-process CP/2 Agents/authd outage/reconnect/TTL drill | PASS | `closure/resilience-summary.json` |
| Real Linux signed Agent-only artifact build/verify + root install/uninstall | PASS | `closure/agent-release-build.log`, `closure/agent-only-root-install.log` |
| Real Linux installer+helper+Agent+gateway backup/restore/update E2E | PASS | `closure/remote-lifecycle-integration.log` |
| Frontend typecheck/lint/Vitest 23 tests | PASS | `frontend-*.log` |
| `go test -race` | NOT VERIFIED | GCC/CGO unavailable |
| Explicit external HTTP proxy long-poll timeout/load benchmark (G-B12) | NOT VERIFIED | deferred/M13 |
| Live systemd start/upgrade/rollback across full Agent-only VM matrix | NOT VERIFIED | root install/uninstall tested with `--start=false`; temp-root upgrade/rollback tested; full VM matrix M13 |
| Full M11.1 WSL harness | DEFERRED by owner | not rerun/claimed |
| M12 P2/P3 backlog (Realm, Mimic, ECH, speed test, HWID, portal, Telegram, locale, legacy import, containers) | DEFERRED | not implemented in M12 baseline |

## Commits

- `26c0461` — M12 centralized baseline (prior).
- `854da05` — M12 baseline reports/evidence (prior).
- Closure commit(s): see `git log -- research/m12-progress.md` (implementation,
  docs and reports committed without rewriting history; no tags/remote ops).

## Conclusion

M12 closure deliverables are implemented and covered by real PostgreSQL,
Linux, helper/Agent/installer/gateway and multi-process evidence. Remaining
unverified items (`go test -race`, explicit proxy timeout/benchmark, full VM
systemd matrix, full M11.1 harness, P2/P3 backlog) are explicitly recorded;
M13 is not authorized and no production release/VPS change was performed.

## Addendum - M12 final verification and remediation campaign (2026-12-23)

The historical closure above is preserved. Under explicit M12 final verification
authorization, all mandatory M12 verification gaps were remediated and executed:

- G-B12 short-poll fallback implemented in Agent runtime + unit/TLS proxy-abort integration evidence.
- Contradictory Linux test evidence resolved; final `TestAgentInstallRejectsUntrustedAndInsecureInputs` and full Linux race suite PASS.
- Full `go test -race -count=1 -p 4 ./...` executed on WSL2 Linux with GCC/CGO: PASS (all packages, RACE_RC=0).
- Clean-tree signed Agent-only artifacts `1.0.0-m12` and `1.0.0-m12.1` rebuilt from commit `8e0eebb` (`dirty=false`) with verified signature/provenance and no Control Plane artifacts.
- Live WSL2 Ubuntu 24.04 systemd Agent-only lifecycle (install/enroll/restart/upgrade/rollback/uninstall/reinstall/purge) PASS.
- Live centralized Mode B VM verification (isolated CP/PG namespace, outbound-only Agent, real Hysteria 2 Core/client, Agent SIGKILL/stop data-plane survival, port scan/nft state, second Agent server-scoped isolation/revocation) PASS.
- PostgreSQL production profile (least-privilege runtime role, TLS/SCRAM/private listener, secure DSN handling) and crash recovery (durable/uncommitted rows, duplicate rejection, CP reconnect) PASS.
- Real PostgreSQL regression suite, full Windows Go suite, vet/gofmt/static/secret/provenance, frontend typecheck/lint/Vitest 23/build, and resilience rerun PASS.

Defects fixed in M12 scope: G-B12 fallback; idempotent two-phase PostgreSQL role template; runtime-role migration-ledger startup DDL; authd runtime CA cleanup; authd multi-UID control socket authorization for remote Agent; CLI borrowed secret-fd ownership/finalizer; deterministic poll-concurrency tests; stale evidence/artifact provenance cleanup. Details: `research/m12-final-verification-campaign-report.md` and `research/m12-evidence/final-verification/`.

Final M12 decision: **`M12 COMPLETE`**. Release readiness remains **NO**; `G-D02`-`G-D12`/M13 release gates are not started/closed. No remote push/tag/release/VPS access/M13 work was performed.
