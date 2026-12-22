# H2MP M12 Closure Preflight Report

Date: 2026-12-22
Baseline: master `854da05` (M12 centralized baseline), tags `v1.0.0-m11`
and `v1.0.0-m11.1` unchanged. M13 is not authorized.
Scope: close the four outstanding M12 work packages only:
A. Agent-only signed deployment; B. remote backup/update/restore lifecycle;
C. PostgreSQL backup/PITR; D. multi-node outage/reconnection/authd resilience
verification.

## Authoritative requirements

- `architecture/implementation/milestone-plan.md` M12: C08 identity/enrollment,
  C09 remote mTLS transport, C07 remote Agent mode, C05 PostgreSQL production
  profile (TLS/roles/backup/PITR), C06 multi-server management, C15 node
  lifecycle/decommission, C18/C24 remote backup/update/Agent-only installer,
  C19/C20/C21 servers/API/CLI/UI; exit gates G-B10/B11/B12, G-C06, G-C08,
  G-C14 remote; explicit exit condition includes multi-node Mode B VM evidence.
- `architecture/implementation/component-strategy.md`: C05 backup/restore/PITR
  runbook executed; C18 encrypted node/instance backups, staged transactional
  restore with pre-restore backup/health/rollback; C24 signed Mode A and
  Agent-only Mode B installer, fixed paths/modes, idempotent upgrade/rollback/
  uninstall/posture, never remote shell.
- `architecture/deployment-modes.md` 2.3/2.5/2.6: signed Agent-only installer
  creates Agent/helper/authd users/dirs, accepts one-time token + pinned CP CA,
  key generated locally, certificate under node state 0600; no inbound SSH;
  outage/reconnect state machine; authd snapshot fail-closed after TTL;
  usage WAL/gap/dedupe; coordinated update waves canary -> percentage -> rest
  with health gates and abort; CP-orchestrated node backup/restore.
- `architecture/agent-protocol.md`: compiled/allowlisted typed operations only;
  one-time enrollment; mTLS; no arbitrary paths/shell/URLs; task preconditions,
  durable step journal, lease/retry/idempotent results; offline/reconnect.
- `architecture/product-requirements.md` OPS-01, PANEL-11, PANEL-12,
  CORE-17 acceptance: authenticated signed bundles, helper privilege boundary,
  no default credentials, remote backup delivery, wave halt on canary failure,
  actual restore/health evidence.
- `architecture/security-architecture.md`/`security-remediation-plan.md`:
  no SSH orchestration, no arbitrary remote execution, least-privilege DB roles,
  secret redaction, fail-closed TLS/signature checks, M12-SEC-01 fix preserved.
- Existing M12 docs/reports: `research/m12-*.md`,
  `docs/deployment/centralized-server.md`,
  `implementation/docs/centralized-agent.md`, `implementation/docs/api-m12.md`.

## Existing reusable implementation and interfaces

- Signed release format/verifier: `internal/release` (Ed25519 detached
  signature over canonical manifest, artifact hash/size/mode checks, pinned
  Core validation, deterministic `scripts/release-tool` archive/keygen/sign/
  verify). Existing Mode A bundle contains all five binaries, Core, five units.
- Installer/helper: `internal/install` signed-bundle install/upgrade/rollback/
  uninstall/doctor with fixed paths, atomic writes, ownership/modes, pre-upgrade
  backup and health checks; `h2mp-helper` CLI and typed helper RPC/systemd
  allowlist; `internal/helper/units` hardened templates.
- Remote transport/gateway: `internal/agentremote` separate P-256 Agent CA,
  one-time hashed enrollment, `/agent/v1/*` mTLS gateway, replay/timestamp/
  body bounds, rotation/revocation, scoped desired-state/accounting/authd.
- Agent runtime: `internal/agent` remote mode, enrollment/rotation client,
  durable journal/WAL, desired-state cache, typed helper client, authd sync.
- Operations engine: `internal/ops` closed task registry, DB-backed leases/
  retries/step journal/idempotency and server-scoped claiming (`ClaimForServer`).
- Persistence: SQLite/PostgreSQL adapters with migration runner/checksum/parity;
  `servers`, `server_agents`, `server_credentials`, `operation_tasks`,
  `backups`, `restore_operations`, `audit_events`, `idempotency_keys`.
- PostgreSQL profile: `h2mp-server --db-driver postgres --postgres-dsn-file`,
  least-privilege `roles.sql`, real PostgreSQL 16.2 WSL test harness.
- Backup primitives: `internal/backup` AES-256-GCM authenticated archive with
  manifest, Argon2id recovery-key or master-derived key, atomic 0600 writes.
- Existing evidence harness pattern: `research/m11-evidence/run_m11_e2e.sh`,
  root `scripts/*-server.sh`, WSL2 Ubuntu 24.04 disposable environment.

## Gaps versus required behavior

1. **Agent-only signed deployment:** no `channel=agent` manifest/layout, no
   Agent-only build output, no `h2mp-helper install/upgrade/uninstall/doctor
   --mode agent`, no Agent-only config/token/CP-CA provisioning, no safe
   Agent-only service ordering; remote cert/key/token paths documented under
   `/etc/h2mp-agent` are not writable by the hardened Agent unit, so the
   installed path must live in the Agent `0700` state directory.
2. **Remote lifecycle:** no typed node backup/restore tasks or helper snapshot/
   restore RPCs; no wrapped backup-key custody in CP; no update artifact
   ingestion/verification/distribution or durable wave plan with canary/abort/
   health gate; no remote backup/update/restore API/CLI/UI or end-to-end tests.
3. **PostgreSQL backup/PITR:** `pg_dump`/`pg_restore` client binaries were not
   present in the original portable PostgreSQL 16.2 directory, so logical
   backup/restore and WAL PITR were not executed and no operational scripts/
   asset metadata existed. (The closure environment can fetch Ubuntu
   `postgresql-client-16`/`libpq5` packages locally without touching any VPS;
   this will be used for real isolated verification and disclosed in evidence.)
4. **Multi-node resilience:** no real multi-process bypass of CP outage with
   independent Agents, no real reconnect/lease/accounting/gap evidence, and no
   real authd TTL fail-closed/recovery drill; only deterministic/in-process
   isolation/scoping tests existed.

## Dependencies and implementation order

1. **A first:** Agent-only bundle layout/verifier and installer are needed to
   deploy disposable Agent-only test nodes and provide the update artifact
   format consumed by B.
2. **B next:** typed helper backup/restore + Agent task handlers + CP durable
   lifecycle/wave API; update uses the A-format signed Agent bundle.
3. **C independent (can proceed in parallel with A/B code):** operational
   PostgreSQL backup/verify/restore/PITR scripts plus `pg-archive` manifest/
   encryption tooling, tested against real disposable PostgreSQL 16.2.
4. **D after A/B:** real multi-process CP/Agents/authd outage/reconnect/TTL
   drill using the Agent-only deployment pieces and real PostgreSQL/SQLite test
   state; evidence saved under `research/m12-evidence/closure/`.

## Required proving tests

- A: signed Agent bundle verify/tamper/wrong-key/wrong-channel/downgrade tests;
  real helper install/upgrade/rollback/uninstall/doctor in isolated temp root
  (Linux), mode/owner/token/CA checks, no CP binary/unit installed, no secret
  in output/logs; idempotent rerun and incompatible artifact refusal.
- B: real helper backup/restore of node files with tamper/wrong-key/traversal/
  rollback tests; remote Agent runtime executes typed backup/restore/update
  tasks; CP lifecycle API/CLI/UI tests; two-server isolation; lease expiry/
  retry/restart persistence; update bundle signature verification, canary
  failure halts wave, disconnected Agent handling, target-side outcome check.
- C: real PostgreSQL 16.2 backup with `pg_dump`, encrypted archive verify,
  restore into fresh isolated DB and compare schema/data; real WAL archive +
  base backup + PITR to a timestamp recovering a pre-target row and excluding
  a post-target row; wrong/corrupt/truncated archive and incompatible version
  failures; file mode checks; least-privilege roles.
- D: real separate CP and multiple Agent/authd processes; stop/restart CP;
  verify no duplicate task execution, scoped task delivery, lease/stale result
  behavior, reconnect heartbeat/desired-state, accounting WAL upload dedupe and
  explicit gap marker, authd snapshot validity then fail-closed after TTL and
  recovery on reconnect.
- Regression: full `go test ./...`, `go vet`, `gofmt`, static/secret scan,
  SQLite Mode A + PostgreSQL Mode B suites, frontend typecheck/lint/test/build,
  Linux cross-compiled tests, race attempt.

## Contradictions / unresolved decisions

- No new architecture decision is required or permitted. Existing accepted
  constraints remain: single active CP/no HA, external PostgreSQL tooling for
  backup/PITR, no SSH/arbitrary remote execution, no broker/Redis, pinned
  Hysteria 2 v14.1.
- Platform scope remains Ubuntu 24.04 amd64 as validated; broader distro/arch
  matrix is M13.
- PostgreSQL native client tools are an external prerequisite; this closure
  will obtain them locally in the disposable WSL environment and record exactly
  what was executed. If a required capability remains unavailable, that item
  will be reported `NOT VERIFIED`/`BLOCKED`, never mocked as PASS.
