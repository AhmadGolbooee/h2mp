# Phase 5 — WP3: Component Implementation Strategy

- **Status:** COMPLETE (2026-12-19). Implementation planning only; no production code created.
- **Architecture baseline:** Alternative D hybrid modular monolith CP + Agent; Go single codebase; SQLite WAL (Mode A) / PostgreSQL (Mode B); DB-backed operations engine; no Redis/broker; official Hysteria 2 core only; separate `h2mp-authd`; narrow typed root `h2mp-helper`; Vue 3 embedded SPA (ADR-001..015).
- **Non-negotiables:** no host mutation in `h2mp-server`; no shell anywhere; every host effect via Agent → helper; typed closed-enum operations; tenant scope in service layer; envelope-encrypted secrets; no default credentials; tests required before completion.
- **Milestone mapping:** see `milestone-plan.md`; gates `G-Bxx/G-Cxx/G-Dxx/G-Exx` in `gate-matrix.md`.

## C01 — Project structure and Go module organization

- **Responsibilities / boundaries:** one Go module for all H2MP binaries (`h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, `h2mp` CLI) plus embedded Vue assets and deploy/docs; packages enforce module boundaries; helper/authd/agent share protocol/domain packages but never import CP host mutation code.
- **Dependencies:** none at M0; Go 1.26+ (toolchain pinned 1.27.x); Go stdlib only in M0; later approved third-party libraries pinned in `go.mod`/`go.sum` (no GPL/AGPL/SSPL additions; no sing-box linkage).
- **Required interfaces:** `internal/domain` pure types/value objects; `internal/app` service interfaces; `internal/store` repository interfaces; `internal/protocol` versioned DTOs (Agent/helper/API); `internal/config` loader; `internal/version`; `internal/release` manifest sign/verify; `internal/logging`; `internal/testutil`.
- **Layout:** `go.mod`, `cmd/{h2mp,h2mp-server,h2mp-agent,h2mp-helper,h2mp-authd}/`, `internal/{domain,app,store,config,logging,version,release,protocol,api,agentgw,ops,jobs,crypto,audit,web,authd,helper,testutil}/`, `migrations/`, `web/`, `deploy/`, `docs/`, `scripts/`. Module path synthetic local `h2mp.local/h2mp` (change only before any external publication, not an objective).
- **Data models:** build/version metadata (`version`, `commit`, `date`, `dirty`); release manifest schema (placeholder in M0).
- **Security requirements:** no secrets in source/logs; `CGO_ENABLED=0` static binaries where possible; `-trimpath`; no debug endpoints; `go vet`, `gofmt`, tests as CI gates; dependency pinning/provenance.
- **Tests:** unit tests alongside packages; `internal/testutil` helpers; CI format/vet/test/race; manifest verify tamper test; no-product-code placeholder tests.
- **Prerequisites:** M0 only; G-E01 personal-use scope recorded; no Category A blocker.
- **Completion criteria (M0):** clean build of placeholder `h2mp` with version metadata; tests/lint pass; signed placeholder manifest verification test passes; no Phase 2 code copied; layout and module boundaries documented.
- **Known risks:** overbuilding CI early; module path change friction; package boundary drift — enforce with import review/lint rules.

## C02 — Shared domain model

- **Responsibilities / boundaries:** pure Go domain types/validation for tenants, admins, servers, agents, instances, configs/revisions, users/credentials, quotas, accounting events/buckets, operations/tasks/leases, audit, backups, certificates, firewall intents, jobs; no I/O and no framework dependencies.
- **Dependencies:** C01; no DB/HTTP.
- **Required interfaces:** UUIDv7 ID type/generator; `Version`/`Generation`; typed error codes mapped to problem codes; value validators (usernames, instance IDs/unit names, paths, digests, byte sizes, time ranges); state transition rules for `OperationTask`/credentials/backups/restores.
- **Data models:** logical entities from `data-model.md`; tenant scope helper; credential/token metadata; quota period/reset anchors; config generation/diff; redaction markers for secret fields (write-only types).
- **Security requirements:** validate at boundaries; reject unknown config fields except explicit pass-through; never put raw secrets in domain structs that serialize to logs/audit; constant-time comparison helpers only in crypto package.
- **Tests:** table-driven validation per field; state-machine transition tests; property tests for quota/reset boundary calculations; fuzz decoders used by config/Agent/helper DTOs.
- **Prerequisites:** M0; G-B13 persistence design freeze for persisted model compatibility.
- **Completion criteria (M1):** domain packages compile with no I/O imports; validators/state tests pass; domain field names match `data-model.md` and API mapping documented.
- **Known risks:** schema/model drift between DB, API and core config; over-generalized abstractions; UUIDv7/time handling bugs — keep types explicit and test conversions.

## C03 — Database abstraction and migrations

- **Responsibilities / boundaries:** dialect-neutral repository interfaces, transaction manager, migration runner (versioned/checksummed/embedded), query conventions, pagination/cursor helpers, optimistic concurrency, idempotency store; all SQL lives in `internal/store/{sqlite,postgres}`; no module-specific queries outside repositories.
- **Dependencies:** C01, C02; SQLite/PostgreSQL adapters C04/C05; G-B13/G-B05 (audit/schema design), G-C08.
- **Required interfaces:** `Store`/module repository interfaces; `WithTx(ctx, fn)`; `Migrate(ctx, target)` with ledger/checksums; `ClaimTasks`, lease/target-lock methods; `InsertUsageEvent` transaction; `AppendAudit`; cursor encode/decode; clock/ID injection for tests.
- **Data models:** `schema_migrations`, `installation`, `tenants`, `administrators`, `admin_sessions`, `api_keys`, `roles/permissions`, `server_agents/credentials`, `servers`, `hysteria_instances`, `server_configurations`, `users/credentials/quota`, `traffic_usage_events/buckets`, `accounting_gaps`, `operation_tasks/assignments`, `audit_events`, `backups/restores`, `jobs`, `certificates/domains/dns_providers`, `firewall_rules/port_allocations`, `idempotency_keys`.
- **Security requirements:** parameterized SQL only; migration files embedded and checksummed; newer-schema rejection; least-privilege DB role in PG; no secret plaintext outside encrypted columns; tenant scope enforced in repository signatures plus service checks.
- **Tests:** dual-dialect contract suite for every repository/migration; fresh/upgrade/failed-migration/checksum/newer-schema; transaction rollback; constraint/partial-index/FK tests; SQLite pragma/busy-timeout/lock tests; PG lock/`SKIP LOCKED` tests; concurrency/race.
- **Prerequisites:** M0; G-B13 design freeze; G-B05 audit decision; G-C08 complete-schema validation before integration.
- **Completion criteria:** migrations apply on both engines; dual-dialect contract suite passes; no dialect leak in app/domain; failure recovery and backup path tested.
- **Known risks:** SQL dialect drift, SQLite single-writer contention, migration errors on existing data, dual-maintenance cost — shared contract tests and strict SQL boundaries.

## C04 — SQLite implementation

- **Responsibilities / boundaries:** Mode A CP persistence and Agent local state/cache/WAL storage; single CP process, WAL mode; no shared DB across hosts; backup via SQLite backup API.
- **Dependencies:** C03; G-B13; WP7 SQLite evidence.
- **Required interfaces:** SQLite repository implementation; DSN/pragma bootstrap (`journal_mode=WAL`, `synchronous=FULL`, `foreign_keys=ON`, `busy_timeout`); atomic task claim; partial unique indexes; audit append triggers; backup API wrapper; integrity check.
- **Data models:** same logical schema as C03 with SQLite types (TEXT UUIDv7/time, INTEGER bytes/bool, JSON text); `schema_migrations` checksums; local WAL tables/checkpoint.
- **Security requirements:** DB dir `0700`, DB/WAL files `0600`; no world-readable; parameterized SQL; no secret logging; local Agent key/cache perms; backup encryption handled by C18.
- **Tests:** fresh/upgrade/rollback/checksum; constraints; concurrent claim 20/20; busy timeout/locked error; audit trigger UPDATE/DELETE rejection; online backup integrity/mismatch; corruption detection; crash process-exit retention.
- **Prerequisites:** M1; Go SQLite driver evaluation (pure-Go vs cgo) must pass tests; G-B13.
- **Completion criteria:** full M1 schema/repository suite passes on SQLite; pragmas verified; no `database is locked` unhandled in normal tests; backup/integrity verified.
- **Known risks:** driver choice (cgo/static build trade-off), single-writer stalls, SQLite type affinity, trigger/append-only gaps — decide driver early in M1, keep transactions short, test triggers.

## C05 — PostgreSQL implementation

- **Responsibilities / boundaries:** Mode B CP persistence and production deployment profile; row locks/`FOR UPDATE SKIP LOCKED`; optional later partitioning/RLS; least-privilege role; backups/PITR runbook.
- **Dependencies:** C03; M12; WP7 PG evidence; G-C08.
- **Required interfaces:** PG repositories; `FOR UPDATE SKIP LOCKED` task claim/lease reclaim; explicit `lock_timeout`/`NOWAIT` where appropriate; advisory/transaction locks or target-lock rows; consistent logical/physical backup; migration single-lease runner.
- **Data models:** same logical schema with `timestamptz`, `bytea`/jsonb as appropriate, partial unique indexes, deferrable/composite constraints, audit privileges/triggers.
- **Security requirements:** non-default password/SCRAM or peer/TLS to DB; DB not public; least-privilege app role (no DDL at runtime except migration role); audit app role cannot UPDATE/DELETE; separate migration credentials/lease.
- **Tests:** full dual-dialect contract suite; concurrency claim/lease/reclaim; row-lock timeout/blocking; same-event dedupe; consistent backup/restore; crash recovery; tenant isolation; optional RLS/partition tests before scale claims.
- **Prerequisites:** M12 production profile; portable 16.2 evidence only as baseline, production package/TLS/role tests required (G-D02/G-D05).
- **Completion criteria:** full schema tests pass on production-packaged PostgreSQL; backup/restore/PITR runbook executed; no dialect regressions vs SQLite.
- **Known risks:** packaging/TLS/role setup complexity, lock contention, N+1 queries, dual-dialect drift; benchmark and use shared contract tests.

## C06 — Control Plane (`h2mp-server`)

- **Responsibilities / boundaries:** modular monolith composing API, application services, operations engine, jobs, audit, embedded SPA, Agent gateway; owns platform state and DB; never mutates hosts or runs shell; never implements Hysteria protocol.
- **Dependencies:** C02–C05, C19–C23; operations C09/C15; C13/C14/C16–C18 modules.
- **Required interfaces:** module service interfaces (identity, tenancy, servers/agents, instances/config, users, accounting, subscriptions, certificates, network, backups, monitoring, notifications, jobs, operations, audit); startup/bootstrap config; graceful shutdown; health/readiness; background worker pool.
- **Data models:** all CP-owned tables (C03); desired-state revisions; operation/task state; policy snapshots; audit; settings/installation.
- **Security requirements:** no root/no host exec; service-layer authz+tenant checks; CSRF/cookie/API key middleware; secret redaction; rate limits; fail-closed on helper/DB unavailability; no tokens in logs; config validation before operations.
- **Tests:** module unit tests; service authorization matrix; API contract; operation idempotency/leases; restart recovery; integration with local Agent over Unix socket; no secrets canary.
- **Prerequisites:** M1/M2 foundations; G-B05, G-B13, G-B14, G-B18, G-B19; operations engine C09.
- **Completion criteria:** CP starts with SQLite, serves auth/API/SPA, dispatches typed operations to local Agent, persists/leases jobs, and passes M2/M4/M8 integration suites; Mode B adds PostgreSQL/gateway in M12.
- **Known risks:** monolith package coupling, in-process state leaking into HA path, operation state machine bugs — enforce module interfaces and DB-backed state.

## C07 — Agent (`h2mp-agent`)

- **Responsibilities / boundaries:** unprivileged node process; local desired-state cache, authd supervision/coordination, usage WAL, local audit buffer, backup staging; executes typed assignments via helper RPC; local mode Unix socket identity; remote mode mTLS identity; never listens publicly; never holds platform master key.
- **Dependencies:** C02/C06 protocol, C09 task execution, C10 helper client, C11 authd, C12 core/stats; C08/C09 remote in M12.
- **Required interfaces:** `Agent` loop (enroll/load identity → poll/heartbeat → validate assignment → persist → execute → persist result → ack/result); local Unix socket server (Mode A) client; helper RPC client; stats poller; desired-state cache (signed); local state SQLite/files; subprocess supervision for authd only? (systemd supervises both; Agent does not signal systemd directly except helper).
- **Data models:** Agent identity/cert metadata; desired-state cache; policy snapshot cache; usage WAL/pending events; local audit queue; operation step journal; buffer depth; instance observed state.
- **Security requirements:** unprivileged dedicated user; key file `0600`; no arbitrary command/path/URL from CP; closed operation enum/schema; verify CP signatures/desired-state generation; replay/idempotency; no secrets in local logs; bounded buffers with gap markers; helper unavailable = fail closed mutations.
- **Tests:** local Unix socket integration; task dedupe/crash recovery; desired-state tamper/stale rejection; helper RPC negative tests; offline CP; WAL overflow/gap; restart data plane continues; remote protocol matrix in M12; race tests.
- **Prerequisites:** M0–M4 skeleton; G-B10/G-B11/G-B12 for remote; G-C06/G-C14; helper/unit integration C-01/C-03.
- **Completion criteria:** Mode A Agent executes core config/lifecycle/cert ops via helper and supports stats/accounting; Mode B Agent enrolls mTLS, long-polls, rotates/revokes, reconciles offline; all WP3 matrix tests in Go pass.
- **Known risks:** distributed state/duplication bugs, cache corruption, clock/buffer issues — DB/WAL transactions, checksums, bounded buffers, idempotent executors.

## C08 — Agent enrollment and identity

- **Responsibilities / boundaries:** one-time enrollment tokens, CSR signing, per-agent client certificates bound to server/tenant, rotation, revocation, bootstrap CA pinning; Mode A local identity is OS peercred/socket, no token.
- **Dependencies:** C22 auth/API (`enrollment:create`), C06 CP gateway, C07 Agent identity; G-B10/G-B11.
- **Required interfaces:** `POST /agent/v1/enroll`; `POST /agent/v1/credentials/rotate`; admin token create/revoke endpoints; cert fingerprint/serial/expiry storage; revocation check per request/cache; bootstrap CA fingerprint config.
- **Data models:** `ServerAgent`, `ServerCredential` (enrollment token hash/used_at/expiry; cert serial/fingerprint/not_before/expires_at/revoked_at/reason); CA key material stored encrypted/offline per policy; audit events.
- **Security requirements:** token CSPRNG ≥256-bit, keyed hash at rest, single-use atomic consume only on valid CSR, TTL default 15 min/max 24 h; no fleet shared secret; mTLS server CA verified (no insecure); private keys generated locally and persisted 0600; revocation checked next request; no token/reason disclosure on failure.
- **Tests:** WP3 enrollment matrix; token race/concurrent use; expired/reused/unknown/bad CSR; rogue/wrong CA; cert rotation overlap policy; revocation in-flight poll; multi-tenant/server binding; bootstrap pin mismatch.
- **Prerequisites:** M2 identity/API; M12 transport; G-B10/G-B11; G-C06.
- **Completion criteria:** Go enrollment/rotation/revocation tests pass; no shared static node token; CA/cert lifecycle and audit complete.
- **Known risks:** token interception/race, cert expiry clock skew, CA key custody, revocation propagation across replicas — atomic transactions, short certs, per-request DB check, clock warnings.

## C09 — Agent communication and task execution

- **Responsibilities / boundaries:** local Unix socket (Mode A) and remote mTLS HTTPS long-poll/heartbeat/result/usage channel (Mode B); assignment/result/ack semantics; durable Operations Engine dispatch/leases/retries/rollback in CP; Agent execution journal; at-least-once delivery/effectively-once execution.
- **Dependencies:** C06 CP, C07 Agent, C10 helper, C03/C04/C05 operations tables; C08 identity; G-B10/G-B11/G-B12; G-C06/C10/C14.
- **Required interfaces:** Agent API endpoints (`heartbeat`, `channel/poll`, `operations/{task_id}/ack`, `result`, `usage`, `desired-state`); `OperationTask`/`AgentAssignment` repository; lease claim/reclaim; typed task registry (closed enum: config.apply, instance lifecycle, cert.deploy, firewall.apply, backup.create/restore, update.apply, diagnostics.collect, agent.rotate, etc.); step-journal interface; result error classes.
- **Data models:** `operation_tasks`, `agent_assignments`, per-target lock/lease, idempotency key, task result redacted, rollback link, Agent local journal/desired-state/cache.
- **Security requirements:** every CP/Agent request authenticated (mTLS cert+request signature/replay or Unix peercred); per-agent/server/tenant binding; reject unknown op/params; preconditions generation/hash/deadline; no secrets in task JSON (by reference/encrypted envelope); result/usage idempotent; target serialization; bounded payloads/rate limits; no arbitrary command runner.
- **Tests:** operations state machine unit tests; lease expiry/retry/backoff/idempotency; concurrent claim; Agent crash before/after execution; duplicate/conflicting ack; unknown op; stale generation/deadline; rollback failure; long-poll timeout/wakeup; cross-agent isolation; offline queue revalidation.
- **Prerequisites:** M1 DB/tasks; M4 local transport; M12 remote transport/PostgreSQL; G-B10/G-B11/G-B12; G-C06/G-C14.
- **Completion criteria:** local and remote channel tests pass; task execution is idempotent and crash-safe; no host mutation without helper; stale/expired tasks never applied late.
- **Known risks:** at-least-once edge cases, lease storms, per-target deadlocks, result/ack races — DB transactions/constraints, idempotent step journal, bounded retries, audit.

## C10 — Privileged Helper (`h2mp-helper`)

- **Responsibilities / boundaries:** only root service; typed Unix-socket RPC over closed enum: atomic writes to allowlisted config/cert paths (with fixed owner/mode), allowlisted systemd unit lifecycle, nftables snapshot/apply/rollback for `inet h2mp`, verified binary swap, bounded read-only diagnostics, install-time user/dir creation; no shell, no arbitrary path/command/URL.
- **Dependencies:** C01/C02 protocol; C24 installer/units; G-B13? no; G-C01/G-C02/G-C03/G-C04/G-C07; ADR-007.
- **Required interfaces:** framed strict JSON RPC (size limit, UTF-8, no duplicate keys, depth limit) with closed error codes; `SO_PEERCRED` peer UID/GID check; operations: ping, status.get, config.write (allowlist+digest), cert.write, service.{start,stop,restart,reload,status}, firewall.{snapshot,plan,apply,rollback}, binary.swap (digest/signature), diagnostics.read (bounded), user/dir create (install only); rate/time limits.
- **Data models:** no persistent business data; fixed allowlisted paths under `/etc/h2mp/instances/<id>/{config.yaml,tls/}`, `/var/lib/h2mp...`; nftables table `inet h2mp`; binary paths; local journald audit.
- **Security requirements:** root-owned socket dir `0750`, socket restrictive; SO_PEERCRED auth; `openat2`/`O_NOFOLLOW`/dir-fd path confinement; atomic temp+fsync+rename; validate content digest; fixed argv absolute binaries; no shell; reject symlinks/loose modes; nftables only own table; no global chain flush; minimal hardenings; fail closed; no secrets in errors/logs.
- **Tests:** Go fuzz/negative schema; cross-UID deny/allow; symlink/traversal/TOCTOU; wrong modes; unit allowlist/injection; nftables VM IPv4+IPv6 preservation/rollback; systemctl failure/timeout; binary tamper digest; concurrency/race; no-shell static check.
- **Prerequisites:** M0/M3; root VM test harness; G-B17 packaging? no; G-C01/G-C02/G-C03/G-C04/G-C07.
- **Completion criteria:** all WP4 semantics reproduced in Go plus root VM evidence; helper is only root process; no shell/arbitrary file/command; firewall/unit operations bounded and audited.
- **Known risks:** security-critical bugs/TOCTOU, distro/systemd/nft differences, root complexity — minimal code, fuzz/property tests, VM matrix, defense-in-depth permissions.

## C11 — Authentication Daemon (`h2mp-authd`)

- **Responsibilities / boundaries:** separate unprivileged unit per node (or per-instance listeners; G-B08) serving core HTTP auth callback on loopback HTTPS with `insecure:false` (or accepted fallback), per-instance secret; validates credentials/status/expiry/quota/offline policy from signed snapshot/cache; forwards live decisions to CP/Agent; never manages hosts or admin auth.
- **Dependencies:** C02 domain/crypto; C06/C07 decision channel; C12 core; C14 users/quota; C03 local cache; G-B06/G-B07/G-B08/G-B09; G-C05/G-C10/G-C14.
- **Required interfaces:** loopback HTTPS listener per instance (cert/secret); callback decoder for `{addr, auth, tx}`; decision engine (allow/deny reason); signed policy snapshot loader/verifier/cache; CP decision client via Unix socket/mTLS; audit decision log; health endpoint (local).
- **Data models:** signed snapshot (instance, version, issued_at, ttl, users with status/expiry/verifier material/quota/baseline usage, policy); local pending usage deltas? (or Agent WAL); decision log; cache file `0600`.
- **Security requirements:** unprivileged dedicated user; loopback bind only; verified TLS (`insecure:false`); per-instance high-entropy secret; constant-time/offline-verifier comparisons; no raw credential logging; fail closed after TTL/no snapshot; reject tampered/wrong-instance/version-rollback snapshots; clock skew/monotonic guard; rate limiting per connection+user; body/timeout bounds; no public listener.
- **Tests:** snapshot signature/replay/version/instance; auth matrix (valid/bad/disabled/expired/unknown/quota); quota reservation/exact/overrun; TTL boundaries/clock skew/monotonic; no snapshot deny; refresh; tamper/cache perms; HTTPS callback with core; concurrency; rate limit; audit no secrets.
- **Prerequisites:** M2 crypto/data; M6; G-B06/G-B07/G-B08/G-B09; G-C05.
- **Completion criteria:** Go authd + core E2E (HTTPS verified or accepted fallback) passes auth/offline/quota/rate-limit tests; independent lifecycle from Agent/CP; cache secure/signed.
- **Known risks:** core trust setup across distros, cache staleness/overrun, timing leaks, split-brain with Agent — fail closed, signed snapshots, monotonic/version checks, clear runbooks.

## C12 — Official Hysteria Core integration

- **Responsibilities / boundaries:** pin/verify official core artifact, typed version-aware server config model + validated pass-through, startup validation/pre-apply strategy, revision/diff/apply/rollback via Agent+helper, systemd per-instance supervision, core version capability metadata, self-signed cert generation, stats/authd loopback wiring, lifecycle; never implements protocol or embeds sing-box.
- **Dependencies:** C10 helper/C07 Agent/C06 ops; C24 units; C16 certs; C11 authd; C13 stats; C15 instances; WP2 evidence; G-B01/G-B02/G-B03/G-B04.
- **Required interfaces:** core artifact verifier/download-import (signed manifest/SHA-256); config schema/renderer/validator/diff; `HysteriaCoreVersion` catalog/capabilities; operation tasks config.apply/rollback/start/stop/restart; health checks (unit active, listener, loopback stats, authd); cert generator (SAN, bounded lifetime, key 0600, cert 0640, pin); unit template renderer.
- **Data models:** `HysteriaCoreVersion`, `HysteriaInstance`, `ServerConfiguration` generations/draft/active/validation, `PortAllocation`, instance certificates metadata, observed status/drift; no core secrets unencrypted in DB.
- **Security requirements:** official artifact only/signature+hash verified; managed config rejects `tls.insecure: true`, `auth.http.insecure: true`, `auth.type: command`; `sniGuard: strict` default where supported; loopback stats only, non-empty random secret, no clear polling; explicit `--disable-update-check`/env; config `0640 root:hysteria`, keys `0600`; no shell; no `/dump/streams` proxy; capability checks for unsupported fields.
- **Tests:** config fixtures per supported core version; invalid config rejection; staged startup failure rollback; atomic swap/mode/owner/symlink; cert SAN/pin/mode; artifact tamper; instance lifecycle; core survives CP/Agent stop; stats/authd loopback checks; mTLS/clientCA config; update-check disabled; no root core process.
- **Prerequisites:** M0–M4; C10/M3 helper; G-B01/G-B02/G-B03/G-B04; G-C01/G-C04; WP2 official pin.
- **Completion criteria:** M5 VM E2E: verified official core starts under dedicated unit, serves echo traffic through typed Agent/helper path, applies/rolls back config, stats/authd loopback safe, survives CP/Agent stop; config/cert tests pass.
- **Known risks:** core schema/version drift, no `check` CLI, cert/pin semantics, startup rollback edge cases — pin version, fixture tests, staged validation, rollback snapshot, capability metadata.

## C13 — Traffic accounting

- **Responsibilities / boundaries:** core `/traffic` cumulative polling without `clear=true`; per-user delta computation and reset detection; immutable event generation/unique event IDs; Agent WAL durable buffer/retry/gap markers; CP transactional ingest/dedupe/conflicts/rollups/quota usage; no invented/subtracted bytes; no billing from cleared data.
- **Dependencies:** C07 Agent, C12 stats, C03/C04/C05 DB, C14 quotas, C06 jobs/sweeps; WP5/WP6/WP2 evidence; G-B02/G-B24? no; G-C10/G-C14.
- **Required interfaces:** stats poller (loopback secret, interval default 5 s/min 1 s configurable); event DTO `{event_id, agent_sequence, instance_id, user_id, tx_bytes, rx_bytes, window_start/end, counter_reset, source}`; CP ingest repository transaction; dedupe uniqueness `(agent_id,agent_sequence)` + `(agent_id,event_id)` + payload hash; gap/conflict alert API; quota rollup readers; sweep jobs.
- **Data models:** `agent_cursors`/checkpoints, `traffic_usage_events`, `traffic_usage_buckets`, `accounting_gaps`, pending usage WAL, quota usage caches; event IDs ULID/UUIDv7, agent sequence monotonic.
- **Security requirements:** loopback-only stats with non-empty per-instance secret (core comparison non-constant-time accepted risk G-E02); no `clear=true`; no `/dump/streams` exposure; user identity from auth result mapping; no plaintext credentials in events/logs; bounded WAL with gap markers/alerts; tenant scope.
- **Tests:** delta/reset/gap/missing-cursor cases (WP5 matrix); duplicate/conflict/concurrency/dedupe; WAL delayed/out-of-order/replay/crash; quota boundaries/timezone; core restart reset; overflow gap markers; no invented bytes; backup consistency.
- **Prerequisites:** M1 DB; M5/M6; G-B02/G-B09; G-C10/G-C14.
- **Completion criteria:** Go accounting tests mirror WP5/WP6 evidence; real core polling E2E with restart/dedupe; no double charge; gaps visible; quota integration works; stats loopback verified.
- **Known risks:** out-of-order/gap edge cases, WAL growth/disk-full, identity mapping (auth key vs user), reset misdetection — immutable capture-time deltas, unique constraints, bounded buffers, alerts.

## C14 — User and quota management

- **Responsibilities / boundaries:** client users CRUD (never admins), proxy credentials (CSPRNG, shown once, rotatable, encrypted at rest), access profiles/auth policies/device policy, quotas (daily/weekly/monthly/total, reset anchor, actions), subscriptions user identity, expiry/status; no admin authentication logic.
- **Dependencies:** C02/C03/C06/C22 (authz), C11 authd, C13 accounting, C19 API, C20 CLI, C21 UI; WP6 evidence; G-B06/G-B09.
- **Required interfaces:** user service CRUD/enable/disable/delete; credential generate/rotate/verify (keyed/Argon2id material); profile/policy services; quota service (evaluate/reserve/adjust/reset); usage query; subscription token owner; policy snapshot builder for authd; bulk/soft-delete jobs.
- **Data models:** `User`, `UserCredential`, `AccessProfile`, `AuthenticationPolicy`, `TrafficQuota`, `ClientDevice`, `Subscription`; policy snapshot user fields; audit records.
- **Security requirements:** unique username per tenant; CSPRNG credential ≥128 bits; never log/return secrets except one-time creation/rotation; encrypted credential ciphertext + keyed lookup hash; status/expiry/quota checked at auth; disabled/expired/over-quota cannot subscribe/render; kick/revoke coordinated with auth denial; tenant scoping; no admin role from user.
- **Tests:** CRUD/soft delete/retention; credential rotate/old fails; policy snapshots; quota periods/reset anchors/timezones/actions; concurrent auth+quota; disabled/expired/over-quota deny + kick integration; subscription inactive; no secrets in logs/audit/exports.
- **Prerequisites:** M1/M2; M6 policy engine; G-B06/G-B09; sign/conventions; G-C10.
- **Completion criteria:** user/quota/policy APIs+UI/server work end-to-end; authd uses signed snapshot; quotas/expiry enforced live+offline; tests pass.
- **Known risks:** quota race with auth/usage, timezone boundaries, credential rotation grace, policy snapshot size — transactions, explicit periods, bounded snapshots, tests.

## C15 — Server and instance management

- **Responsibilities / boundaries:** Server records/local implicit server in Mode A, multi-server Mode B; Hysteria instances lifecycle/metadata; typed config revisions/diff/apply/rollback; port allocations; observed vs desired state/drift; instance sessions via Agent; admin endpoints/CLI/UI; no direct host effect.
- **Dependencies:** C06 ops, C07/C09 Agent, C12 core, C16 certs, C17 ports/firewall, C10 helper, C19–C21; G-B01/G-B03/G-B04/G-B24; G-C10.
- **Required interfaces:** server CRUD/enrollment token; instance CRUD/status/config/revisions/actions/sessions/kick; port allocation service; desired-state builder/signer; Agent observed state/report; config diff/validation; core version capability lookup; decommission flow.
- **Data models:** `Server`, `ServerAgent`, `HysteriaInstance`, `ServerConfiguration`, `PortAllocation`, `TrafficUsage` links, operation/audit; desired/observed generation/hash.
- **Security requirements:** tenant scoping; `If-Match`/generation concurrency; config secrets write-only/encrypted; no stale config apply; capability gate; session endpoint no `/dump/streams` exposure; per-instance secret; local server read-only in Mode A; decommission revokes agent credentials.
- **Tests:** CRUD/state transitions; config validation/diff/apply/rollback; stale generation; port overlap; instance lifecycle/multi-instance isolation; session/kick semantics; server isolation/cross-tenant 404; drift detection; decommission.
- **Prerequisites:** M1–M4; M5; M7 sessions; M10 ports/cert; M12 servers; G-B01/G-B03/G-B24.
- **Completion criteria:** Mode A instance lifecycle + config workflow works end-to-end; Mode B multi-server management works with agent isolation/drift/decommission.
- **Known risks:** desired/observed drift, config compatibility across core versions, session/kick mapping limits, port conflicts — versioned config, capability gates, explicit operations/rollback.

## C16 — Certificate management

- **Responsibilities / boundaries:** certificate inventory (self-signed/ACME/panel/client CA), private key material handling, domains/DNS providers (encrypted creds), ACME issuance/renewal (HTTP-01/DNS-01) via cert worker, deployment to instances via Agent/helper, panel TLS config; never returns private keys via API/GET/log/audit; DNS tokens never enter core config/env.
- **Dependencies:** C03/C06/C10/C12/C15/C23, jobs M11; G-B03/G-B07/G-B16; ADR-012; G-C04/G-C05.
- **Required interfaces:** cert/domain/DNS provider services; self-signed generation (SAN, bounded validity, key `0600`, cert `0640`, pin); ACME worker/renewal job; cert deploy task via Agent/helper; panel TLS configuration; metadata-only reads; revoke/remove; encrypted DNS provider credentials; SSRF-safe provider API calls.
- **Data models:** `Certificate` (`key_ciphertext` encrypted, cert PEM public, fingerprint/serial/issuer/expiry/status), `Domain`, `DnsProvider` (`credentials_ciphertext`), `acme_account_ref`, deployment generation; audit.
- **Security requirements:** private keys encrypted at rest; write-only APIs; no keys in logs/temp world-readable; file modes via helper; `insecure` forbidden for managed instances; ACME staging tests; failed renewal preserves old cert; least-privilege DNS creds; no DNS token in core config/env/systemd; SSRF/allowlist for provider calls; renewal alerts.
- **Tests:** self-signed SAN/pin/mode; cert/key match validation; ACME HTTP/DNS staging/mock issue/renew/failure old-cert retention; canary DNS token scan; deploy/revoke via helper/Agent; panel TLS scan; key never in GET/audit/log.
- **Prerequisites:** M3 helper; M5 core instance; G-B03/G-B16; G-C04; M10.
- **Completion criteria:** self-signed + panel TLS work; ACME issue/renew works against staging/mock; DNS creds encrypted/never in core config; deploy/remove via helper verified; no key leaks.
- **Known risks:** provider API/credential diversity, ACME rate limits/network, distro trust setup, private key custody — provider interface, staging tests, encryption/redaction, explicit error handling.

## C17 — Firewall and networking operations

- **Responsibilities / boundaries:** H2MP-owned firewall intent model compiled to `inet h2mp` nftables table; port allocations/ranges; port hopping server/client config; masquerade listener intents; snapshot/plan/apply/verify/rollback; never touch unrelated rules/chains/resolver; no shell.
- **Dependencies:** C10 helper firewall engine, C06 ops/Agent, C15 instances, C12 core config; G-B17? no; G-C02/G-C04; OPS-03; FLM-04/EVO-02.
- **Required interfaces:** firewall rule model/validator/compiler (nft → argv/`nft -f` atomic); plan/diff/apply/rollback operations; port allocation uniqueness/range overlap check; port hopping config renderer for server/client; masquerade proxy SSRF validation; helper RPC snapshot/apply/rollback; posture/drift check; IPv4+IPv6 parity.
- **Data models:** `FirewallRule` (owner_tag H2MP, generation, family/protocol/ports/action/source/redirect), `PortAllocation`, nftables snapshot metadata, rule_set_generation/applied_hash, audit.
- **Security requirements:** dedicated table only; no `iptables -t nat -F PREROUTING`/global flush; no resolver overwrite; no shell strings; fixed paths/argv via helper; validate ports/ranges/CIDRs; SSRF checks for masquerade proxy; uninstall removes only H2MP table/rules; audit every change.
- **Tests:** VM nftables diff with seeded unrelated NAT/Docker-like rules IPv4+IPv6; apply/change/rollback/uninstall; helper rejects global flush/unknown ops; port overlap; hopping/masquerade config/client validation; resolver untouched; SSRF private/loopback/metadata; DNS rebinding/redirect.
- **Prerequisites:** M3 helper; M5/M6? M5 instance; G-C02; M10.
- **Completion criteria:** VM firewall engine passes preservation/rollback tests; port allocations and hopping/masquerade integrated; no destructive/global rules; security tests pass.
- **Known risks:** nftables version/features differences, rule ordering/NAT interactions, VM fidelity, port conflicts — minimal compiled rules, snapshot/rollback, VM matrix.

## C18 — Backup and recovery

- **Responsibilities / boundaries:** encrypted backup creation (CP DB/config/secrets metadata; node/instance scope), versioned HMAC-authenticated manifest, per-backup random DEK + AES-256-GCM, Argon2id recovery-key wrapping, recovery-key rotation/rewrap, master-key rewrap, verify, staged transactional restore with pre-restore backup/health check/rollback, retention/expiry; no plaintext archives; no blind DB drop.
- **Dependencies:** C03/C04/C05 DB backup, C10 helper/Agent file ops, C07 Agent node backups, C19/C20/C21, jobs; ADR-012/013; G-B14/G-B15; G-C11/G-C12.
- **Required interfaces:** backup service/engine; archive builder/confined extractor; manifest signer/HMAC; `Backup`/`RestoreOperation` repositories; restore preview/plan/apply; CLI/API restore requiring step-up+permission; key rotation; retention deletion; DB online backup API / consistent export; node backup via Agent.
- **Data models:** `Backup` (scope/status/storage/location/encryption/key fingerprint/manifest hash/size/schema/platform version/expiry), `RestoreOperation` (status/plan/pre_restore_backup_id/result), AES-GCM ciphertext/manifest bytes; no plaintext secrets.
- **Security requirements:** recovery key never stored with backup; master key not in archive; separate escrow; Argon2id params decided; HMAC verified before decrypt/apply; AAD binds manifest core hash; archive path traversal/symlink/size limits; temp files `0600`; staff/owner step-up auth; audit; retention secure deletion; no secrets logs.
- **Tests:** WP8 matrix in Go; Linux modes; wrong/missing keys; archive/manifest/truncation/rehash tamper; path traversal/zip-bomb; clean/partial/failed-health rollback; key rotation rewrap; DB backup consistency; clean-host restore; retention; canary scan.
- **Prerequisites:** M1/M2 crypto/DB; M3/M4 Agent/helper; M11; G-B14/G-B15; G-C04; G-C11/G-C12.
- **Completion criteria:** Go backup/restore passes tamper/rollback/rotation/Linux mode tests; clean-host DR drill succeeds; CP/node scopes integrated; no plaintext secrets; separate key custody verified.
- **Known risks:** key custody/loss, large archive streaming, restore atomicity across DB/files/services, Argon2id parameters/UX — staged transaction, pre-restore backup, dry-run, documented custody.

## C19 — REST API

- **Responsibilities / boundaries:** `/api/v1` HTTP transport (net/http + small router or minimal router library), authn middleware, CSRF/Origin, tenant/RBAC enforcement hook, RFC 9457 problem+json, pagination/cursor, `If-Match`/generation, `Idempotency-Key`, rate limits, OpenAPI 3.1 generation/validation, subscription `/sub/v1`, optional `/portal/v1`, Agent routes adapter; thin handlers over services, no business logic in handlers.
- **Dependencies:** C06 services, C22 auth, C23 audit, C03/C06; G-B18/G-B19; G-C16/G-C17; OpenAPI.
- **Required interfaces:** route catalogue from `api-specification.md` §4; middleware chain (request ID, logging, recovery, auth, CSRF, rate limit, body limits, problem mapping); service call interfaces; idempotency store; cursor codec; OpenAPI document; contract tests.
- **Data models:** API DTOs with redaction types; idempotency records; pagination cursor payload; no secret fields in output; write-only secret input.
- **Security requirements:** no credentials in URL/query; session cookie flags + CSRF/Origin; Bearer API key keyed hash/scopes; cross-tenant 404; no mutating GET; strict JSON/query validation; body limits; rate limit keyed on real peer/trusted proxy; no stack traces; no-store on sensitive endpoints; subscription headers safe; HTTPS enforcement/redirect/HSTS.
- **Tests:** route contract success/error families; authz matrix endpoint×role×tenant; CSRF/Origin; idempotency replay/conflict; pagination/cursor tamper; validation errors; rate limiting/spoofed headers; secret redaction; OpenAPI diff; subscription header/format tests; CLI/UI parity.
- **Prerequisites:** M1/M2; G-B18/G-B19; G-B05; M8 completion with CLI/subscriptions; G-C16/G-C17.
- **Completion criteria:** complete P0/P1 API contract tests pass; OpenAPI matches routes; authz/CSRF/idempotency/pagination/rate limits verified; no secret leaks.
- **Known risks:** handler/business leakage, contract drift, cursor leakage, over/under-fetching — thin handlers, generated OpenAPI client, contract tests.

## C20 — CLI (`h2mp`)

- **Responsibilities / boundaries:** thin operator client using same `/api/v1` services/API; local standalone via loopback/Unix socket; `init`/`doctor`/break-glass only local authorized paths; commands from `api-specification.md` §9; `--context`, `--output json|table`, `--yes`/typed confirmations, exit codes from problem codes; no duplicate business logic.
- **Dependencies:** C19 API/OpenAPI, C06/C22; C24 bootstrap; C11? no; G-C17.
- **Required interfaces:** command tree (`init`, `status`, `doctor`, `server`, `instance`, `config`, `user`, `subscription`, `cert`, `firewall`, `backup`, `restore`, `operation`, `audit`, `apikey`, `job`, `notify`, `update`); HTTP client from OpenAPI; context/config file (`0600`); secret input from TTY/env/fd (not argv); exit-code mapping; `--wait` operation polling.
- **Data models:** CLI context (URL/socket, credential/key reference, tenant); no persisted secrets in plaintext; output DTOs matching API.
- **Security requirements:** never print secrets except one-time create/rotate/recovery-key output to TTY (no shell history/log); no secrets in argv (backup recovery key via env/fd/tty); TLS verification; no insecure skip; explicit confirmations for destructive ops; audit parity; local break-glass root-only socket.
- **Tests:** golden output/exit codes; command→API contract tests; parity with UI/API audit records; secret never in process args; context permission; idempotency/key flags; error families; `doctor` checks.
- **Prerequisites:** M0 CLI skeleton; M8/M9 API stable; G-C17; M11 backup CLI; M12 remote server commands.
- **Completion criteria:** P0/P1 command groups work through API with parity tests; no business logic duplicated; secrets safe; CLI acceptance criteria pass.
- **Known risks:** API drift, credential storage, parity gaps — generated client, contract tests, shared output formatter.

## C21 — Web frontend

- **Responsibilities / boundaries:** embedded Vue 3 + TypeScript + Vite SPA (Pinia, Vue Router, i18n framework, component library selected at G-B20) served by `h2mp-server`; screens for dashboard, servers/instances/config editor/diff/validate, users/profiles/policies/quotas, subscriptions/QR, certs/domains/DNS, firewall/ports, backups/restore, operations, monitoring/alerts, audit, API keys, settings; calls only `/api/v1`/`/sub`/portal; no business authorization logic in client.
- **Dependencies:** C19 OpenAPI, C22 cookie/CSRF, C06–C18 services; ADR-005; G-B20; G-C17/G-C18.
- **Required interfaces:** generated TS API client; auth/session/CSRF context; route guards for UX only; confirmation/diff/preview components; error/loading/empty states; i18n message catalogs; CSP-compatible build; theme/RTL-ready layout.
- **Data models:** UI view models from API DTOs; no tokens/secrets in localStorage/sessionStorage; ephemeral UI state.
- **Security requirements:** no token in localStorage; cookie+CSRF; no `v-html`/`innerHTML` on untrusted data; escaped config/logs; CSP without unsafe-inline; no secrets in URLs/logs; secure headers; accessibility (keyboard/labels/contrast); dependency/lockfile audit.
- **Tests:** Vitest unit/component tests; Playwright critical flows (login/CSRF/instance config/users/subscriptions/certs/backups/audit/API keys); CSP/XSS canaries; storage scan; accessibility checks; parity with CLI; UI cannot bypass API authz; build asset hash/embedded test.
- **Prerequisites:** M0; M2 auth/API conventions; M8 API stable; G-B20; M9; G-C18.
- **Completion criteria:** critical P0 workflows usable without file edits; Playwright/a11y/CSP/XSS tests pass; no tokens in storage; UI parity verified; embedded build served by CP.
- **Known risks:** scope creep, API contract drift, accessibility/CSP regressions, JS dependency security — generated client, contract tests, bundle/SAST/audit, phased screens.

## C22 — Authentication, sessions, RBAC and security controls

- **Responsibilities / boundaries:** built-in admin auth in `identity` module: Argon2id password hashes, opaque DB sessions (keyed hash, rotation/revocation, idle/absolute expiry), cookie flags + CSRF + Origin, TOTP (encrypted secret, ±1 step, monotonic replay counter, recovery codes hashed), scoped hashed API keys, roles/permissions, service-layer authorization with tenant scope, rate limiting/lockout, step-up re-auth, bootstrap one-time secret, trusted proxy handling; no JWT admin sessions, no Basic/Telegram/Mini App/query-string auth, no default credentials.
- **Dependencies:** C02/C03/C06/C19/C21/C23; ADR-006; G-B18/G-B19/G-B05; G-C16/G-C18.
- **Required interfaces:** `Authenticate`, `CreateSession/Revoke`, `VerifyTOTP`, `CreateAPIKey/Verify/Revoke`, `Authorize(principal, tenant, permission, resource)`, password change/revoke-all, login guard, CSRF token service, bootstrap admin init, permission catalogue/roles seeding; audit event emission.
- **Data models:** `Administrator`, `AdminSession`, `Role`, `Permission`, `RoleBinding`, `RolePermission`, `ApiKey`, TOTP secret/recovery codes, login throttle/lockout state, idempotency/audit link; no plaintext secrets.
- **Security requirements:** Argon2id tuned params; constant-time verify; generic login errors; per-account+IP rate/lockout; session ID rotated login/privilege change; revoke all on password change/disable; API keys `h2mp_<prefix>_<secret>` keyed hash, scopes ⊆ owner, shown once, expiry/revoke/last-used; no default accounts; step-up for sensitive actions; trusted proxy allowlist; no tokens in URL/logs/localStorage; CSRF double-submit/synchronizer + Origin.
- **Tests:** hash/verify/timing sanity; session lifecycle/expiry/rotation/revocation; cookie flags; CSRF/Origin; TOTP replay/lockout/secret encryption; recovery codes; API key lifecycle/scopes; RBAC endpoint×role×tenant; cross-tenant 404; bootstrap no default; rate limit/lockout; password change/disable revoke; step-up; no secret canary leaks.
- **Prerequisites:** M1; M2; G-B05/G-B18/G-B19; G-C16.
- **Completion criteria:** full auth/session/RBAC/TOTP/API key/rate-limit test suite passes; security acceptance criteria §2 met; no default credentials/plaintext; frontend/CLI integration verified.
- **Known risks:** auth edge cases, race on TOTP/API keys, lockout abuse/lockout recovery, session table growth — atomic transactions, tests, generic errors, retention/cleanup jobs.

## C23 — Audit logging and observability

- **Responsibilities / boundaries:** append-only tenant-scoped hash-chained audit events with query/retention; structured JSON logs (redacted, bounded); metrics sampling/rollups/query; alerts/evaluation/routing; notifications minimal channel; redacted diagnostics bundles; audit/opslog/diagnostics separation; no bundled ELK/Prometheus/Loki.
- **Dependencies:** C03/C04/C05/C06/C19/C22/C10; ADR-010/015; G-B05/G-B19/G-B21; G-C09/G-C15/G-C19.
- **Required interfaces:** `Audit.Append`/query/verify-chain/retention; structured logger with redaction helpers/request IDs; metrics collector/rollup/retention/query; alert rule engine/evaluator/dedupe/silence/ack; notification dispatcher (SSRF-protected webhook or email) with retries; diagnostics collector from Agent/helper (bounded, redacted); job hooks.
- **Data models:** `AuditEvent` (tenant, actor, action, resource, outcome, prev_hash/event_hash, metadata redacted), `MonitoringMetric` raw/1m/1h rollups, `Alert`, `NotificationChannel` secret encrypted, delivery log, diagnostics bundle metadata, retention/lease state.
- **Security requirements:** audit append-only via DB privileges/triggers + per-tenant hash chain; no secrets in audit/logs/metrics labels/diagnostics; redaction by construction + canary tests; access `audit:read`/`monitoring:read`; webhook SSRF protection (private/loopback/metadata/DNS rebinding/redirects) + HMAC optional; bounded logs/metrics/retention; disk-full safe degradation; no log injection.
- **Tests:** audit append/UPDATE/DELETE rejection/hash chain tamper verification both DBs; canary secret scans across logs/audit/metrics/diagnostics; retention boundary/disk-full; metric rollup/downsample; alert dedupe/silence/ack/retry; SSRF webhook tests; diagnostics redaction/bounds; request ID correlation.
- **Prerequisites:** M1/M2; G-B05/G-B19/G-B21; M11; G-C09/G-C15/G-C19.
- **Completion criteria:** audit/observability suites pass; canary zero leaks; retention/disk-full safe; alerts/channel work; Mode A OPS-04 criteria met; centralized metrics query exported if P1.
- **Known risks:** storage volume, hash-chain performance/locking, alert fatigue, SSRF/redaction misses — retention/rollups, async/batched audit append, tests.

## C24 — Installation, upgrade and systemd integration

- **Responsibilities / boundaries:** signed release bundles/installer (Mode A and Agent-only Mode B), service users/destructive-free dirs, systemd units for server/agent/helper/authd/core, bootstrap (`h2mp init` one-time admin secret TTY only, DB init, master key, local server/agent identity), upgrade/rollback/uninstall idempotent, signed shared core artifact install, nftables/helper packaging, posture check; never remote-script execution/`curl|bash`/`--no-check-certificate`/`chmod 777`.
- **Dependencies:** C01/C03/C10/C11/C12/C18/C20/C06; ADR-011/014; G-B17/G-B22; G-C01–G-C04/G-C13; G-D03/D10/D11.
- **Required interfaces:** installer/bundle manifest verifier; service user/dir creation with modes; unit file templates/hardening; bootstrap secrets; `h2mp init`/`doctor` local-only; upgrade/rollback orchestrator; uninstall cleanup; posture check (modes, listeners, insecure flags, update-check, firewall drift, default creds); release manifest signing/verification.
- **Data models:** installation record/version/schema version; service users/dirs; unit names/allowlist; bootstrap state; release manifest; no secrets in bundle/logs.
- **Security requirements:** verify signed manifest/hash before install/swap; fail closed TLS errors; no unpinned downloads; fixed paths/`umask 077`; `0600/0640/0700`; no `/root` chmod; no world-writable; systemd hardening (`NoNewPrivileges`, `ProtectSystem`, `ProtectHome`, `PrivateTmp`, etc.); core `Wants=` not hard-requiring CP; uninstall removes only H2MP assets; bootstrap secret TTY-only; no default credentials.
- **Tests:** Linux VM matrix fresh/upgrade/rollback/uninstall/reboot; tampered/unsigned artifact rejection; mode/owner/posture checks; systemd-analyze security; kill CP/Agent/helper tests; port scan/TLS scan; idempotent re-run; no unrelated host file/rule changes; offline bundle install; bootstrap secret scan.
- **Prerequisites:** M0 manifest/CI; M3 helper/units; M11 signed updates; G-B17/G-B22; G-C13; G-D03/D10/D11.
- **Completion criteria:** signed bundle installs/upgrades/uninstalls cleanly on target matrix; units hardened and supervised; bootstrap secure; posture/port/TLS scans clean; mode A/B installers work.
- **Known risks:** distro/systemd/nft differences, package key custody, upgrade rollback complications, installer bugs — VM matrix, idempotent design, signed manifests, dry-run/posture.

## Cross-component implementation rules

- **No microservices/broker/Redis**; all CP modules run in one `h2mp-server` process with explicit package boundaries and shared DB transactions; add infrastructure only with a new demonstrated requirement and ADR.
- **Single source of truth:** `internal/domain` + repository interfaces; API/Agent/helper DTOs map explicitly, never duplicate business logic in transport layers.
- **Host mutation only via Agent → helper typed RPC**; helper never accepts shell/paths/URLs outside allowlist; CP never imports helper/Agent host execution packages.
- **Tests are part of component completion:** no component is complete on interface/mock alone; milestone evidence requires executed tests matching `testing-strategy.md`.
