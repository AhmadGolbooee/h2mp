# M5 Preflight Report — Official Hysteria Core Integration

- **Authorization:** M5 only (official Hysteria 2 Core integration and instance lifecycle). M6+ is not authorized.
- **Date:** 2026-12-20
- **Repository base:** M4 at `8091113`; M0–M4 history/ADRs preserved; untracked M2 fast-verification files remain untouched.
- **Inputs reviewed:** approved architecture/planning docs (`recommended-architecture.md`, `system-components.md`, `deployment-modes.md`, `data-model.md`, `security-architecture.md`, `technology-decisions.md`, `acceptance-criteria.md`, `api-specification.md`, `milestone-plan.md`, `gate-matrix.md`, `dependency-graph.md`, `testing-strategy.md`, `security-implementation-plan.md`, `component-strategy.md`, `core-validation.md`/WP2 evidence), M0–M4 reports/progress, existing M3/M4 source/tests, and pinned official Core source/config/API.
- **Decision:** proceed. No ADR change and no database schema migration are required. M5 uses existing tables (`hysteria_core_versions`, `hysteria_instances`, `server_configurations`, `operation_tasks`, `audit_events`, `idempotency_keys`) and additive typed operations/API/helper ops/desired-state endpoint documented below.

## 1. Exact M5 scope from approved specification

From `architecture/implementation/milestone-plan.md` **M5 — Official core integration and instance lifecycle**:

- **C12 Core integration:** official Core artifact pin/hash/version verification; typed version-aware server config model + validated pass-through; startup validation/pre-apply strategy (no `hysteria check`); revision/diff/apply/rollback via Agent+helper; systemd per-instance supervision; capability metadata; self-signed cert slice; stats/authd loopback wiring; lifecycle.
- **C15 Instance/server local record/status:** local implicit server already exists; create/read instance record, desired/observed config status, lifecycle operations, config revisions; no remote multi-server management (M12).
- **C24 Core systemd unit:** per-instance unit under dedicated `hysteria` user, hardened, `--disable-update-check` + env, config path fixed, core survives CP/Agent stop.
- **C07 Agent task handlers:** typed `core.config.apply`, `core.instance.start/stop/restart/status`; helper-mediated file/unit operations; journal/idempotency/crash safety retained; desired-state fetch from CP without secrets in task JSON.
- **C10 Helper binary/file ops:** fixed-path Core config/cert writes with correct ownership/modes; fixed Core binary verification/install slice; allowlisted unit lifecycle reuse.
- **Acceptance:** VM E2E install/pin official Core, create instance, apply valid config via CP→Agent→helper, connect official client payload echo, `/traffic` observed on loopback; invalid config rejected with rollback; instance restarts/stops; Core keeps serving with CP/Agent stopped; no managed `insecure`; tests pass.
- **Explicit exclusions (M6+):** `h2mp-authd`/users/auth callback, accounting/quotas/billing, subscriptions/client profiles/QR, frontend, ACME/DNS/panel TLS, firewall/port-hopping beyond M3, centralized multi-server/remote enrollment/mTLS, production release automation beyond M5, MCP. No sing-box/alternative core/modified forks.

## 2. Existing components to reuse

- **M3 helper:** strict framed RPC, `SO_PEERCRED`, atomic `O_NOFOLLOW` file writes with digest/mode/group verification, fixed `systemctl` allowlisted `h2mp-instance@<instance>.service` lifecycle/status, fixed `nft`/diagnostics, embedded hardened units, install slice.
- **M4 operations engine:** closed typed task registry, idempotency, per-target lock, leases/retries, ack/result dedupe/conflict, cancellation/retry, audit transitions; extend with M5 task types and an in-transaction terminal-task hook so instance/config state updates atomically with Agent result.
- **M4 Agent runtime/adapter:** heartbeat/poll/ack/result over Mode A Unix socket, journal crash recovery/replay, desired-state cache foundation, helper client, status/audit/logging; extend with M5 task execution, desired-state fetch and loopback stats health check.
- **M4 CP adapter:** peercred/replay/request-integrity/strict DTO handling; add read-only `GET /agent/v1/desired-state/{instance_id}?generation=` (canonical protocol endpoint already listed in `agent-protocol.md`) returning bounded config/cert envelope to the authenticated local Agent.
- **M1 persistence/domain:** existing `hysteria_core_versions`, `hysteria_instances`, `server_configurations`, `certificates` tables and validation helpers (`ValidateInstanceName`, `ValidateUnitName`, `ValidatePath`, `ValidateSHA256Hex`); new minimal repositories for Core versions/instances/configurations in both SQLite and PostgreSQL, no schema change.
- **M2 crypto/API/audit/RBAC:** envelope AES-256-GCM for encrypted config documents/private key material, permission catalogue (`instance:read`, `instance:config:write`, `instance:operate`), strict JSON/problem responses, audit chain/request metadata.
- **M4 desired-state cache:** reused for non-secret metadata (generation/config hash/cert fingerprint); full desired-state secrets are not persisted to Agent disk in M5 (in-memory during apply, delivered over peercred socket).
- **Core validation evidence:** WP2 results/config/source inspection (`repositories/apernet-hysteria` at pinned commit) and `internal/core` new package for pin/verifier/config/cert/stats client.

## 3. Core integration architecture

```text
Admin API (instances/config/lifecycle)
  -> app instance service (typed validation, cert/stats secret generation, encrypted revision)
  -> operations engine (queued task, target lock, audit)
  -> local Agent poll/ack/result
       -> GET /agent/v1/desired-state/{instance_id}?generation=N (peercred, bounded)
       -> verify hash/invariants in memory
       -> helper typed RPC (core.config.write / core.cert.write / service.start|restart|stop|status)
       -> systemd h2mp-instance@<name>.service (User=hysteria, pinned core binary)
       -> loopback stats health check (GET /traffic, exact Authorization, no clear)
       -> startup failure -> restore previous desired state via helper + restart -> report rolled_back
  -> ops terminal hook updates config revision/instance status + audit
```

- CP never directly mutates host files/systemd; Agent remains unprivileged; helper is the only root process; core runs as `hysteria` user.
- Core instance data plane is independent of CP/Agent: systemd unit has `Wants=network-online`, no dependency on CP/Agent; stopping CP/Agent does not stop Core.
- Config secrets (stats secret, auth password/userpass, TLS private key) are delivered only over the local peercred Agent socket and written directly by helper; never in operation task parameters/results, logs, audit, status or API reads.

## 4. Core binary/version management approach

- **Actual pinned source verified:** `repositories/apernet-hysteria` is clean at commit `9e099131c474a699d2c310bab676d0d717c497f0` with tags `app/v2.14.1`, `core/v2.14.1`, `extras/v2.14.1`; commit date `2026-12-15T21:57:24-08:00`. Its `origin` URL is `https://github.com/apernet/hysteria.git`; WP2/Phase 4 evidence records the same repo directory/commit/tags. The authorization text's `HyNetworks/hysteria` label differs from the recorded origin but the commit/version/WP2 evidence match exactly; we do **not** fetch/replace the source or change the pin. This naming discrepancy is recorded, not treated as a material conflict.
- **Reproducible build decision (G-B04):** build official `app` from a `git archive` export of the exact commit using Go `1.27.3`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, `GOOS=linux GOARCH=amd64`, `-trimpath`, and fixed release metadata ldflags (`appVersion=v2.14.1`, `appType=release`, `appCommit=9e099...`, `appDate=2026-12-15T21:57:24Z`, `appToolchain=go1.27.3`, `appPlatform=linux`, `appArch=amd64`, `libVersion` from pinned `core/go.mod`). Preflight builds from two independent directories produced identical SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2` (25,313,440 bytes) and `hysteria version` reports `v2.14.1`/commit `9e099131c474a699d2c310bab676d0d717c497f0`/linux amd64. The older WP2 hash `67209c6f...` remains historical evidence of the earlier no-ldflags build; the source pin is unchanged.
- **Artifact install/verify:** `scripts/build-core.ps1` (and Linux equivalent) produces `dist/hysteria-linux-amd64`; `h2mp-helper install-core --binary <path>` verifies regular file, SHA-256 pin and version/commit identity before atomically installing to fixed `/usr/local/lib/h2mp/hysteria` (root:root 0755). Helper typed op `core.binary.verify` hashes and executes only the fixed installed binary with fixed `version` args/env to verify hash/version/commit; tampered/mismatched binary rejected. CP seeds pinned metadata in `hysteria_core_versions` (`version v2.14.1`, linux/amd64, hash, manifest) and exposes read-only `/api/v1/meta/core-versions` and `/meta/core-capabilities`.
- No official release signature verification is claimed (source-built reproducible pin + hash); production signed release artifact import remains later packaging/update scope (M11/M13).

## 5. Configuration generation and validation strategy (G-B01/G-B02)

- **Typed input model (strict JSON, unknown fields rejected):** `listen` (single UDP host:port; port hopping/range rejected in M5), `tls.sni_guard` (`strict` default; `dns-san`/`disable` rejected for managed? M5 allows `strict`/`dns-san`, default strict), `tls.client_ca_pem` optional valid PEM CA (for mTLS/clientCA), `tls.sans` list for self-signed cert (bounded DNS/IP SANs), `auth` (`password` with bounded password, `userpass` bounded map, or placeholder `http` requiring `https://` loopback URL and `insecure:false`; `command`/unknown types and any `insecure:true` rejected), `traffic_stats_port` (1–65535; rendered always `127.0.0.1:<port>`). No raw YAML/fragments, no arbitrary paths/commands, no ACME/obfs/QUIC/port-hop/Masquerade config in M5.
- **Secrets:** CP generates a fresh 32-byte CSPRNG hex stats secret per revision (never reused, non-empty) and ECDSA P-256 self-signed cert/key per revision from validated SANs (validity ≤365 days; default 90; cert SAN/pin/serial/not-before/not-after metadata; private key encrypted at rest). Stats secret/auth credentials/private key are never returned by API GET/list/audit/log/operation JSON; API config responses are redacted and include only public cert metadata.
- **Rendering:** deterministic typed renderer emits Core-compatible YAML (`listen`, `tls.cert/key/sniGuard/[clientCA]`, `auth`, `trafficStats.listen=127.0.0.1:<port>`, `secret`) with quoted scalars. Rendered YAML is validated against invariants (loopback stats, non-empty secret, no `insecure: true`, no command auth, fixed paths) and hashed (`config_sha256`). Platform validation rejects unsafe/malformed configs before any host write; Core has no `hysteria check`, so actual Core validation is the staged startup + loopback stats health gate.
- **Storage/transport:** config document (typed input + generated secrets + cert/key PEM) encrypted with existing AES-256-GCM envelope cipher using tenant/instance/revision AAD, stored in existing `server_configurations.config_document`; hash/status/generation metadata in existing columns. Desired-state endpoint returns only for authenticated peercred Agent, bounded ≤64 KiB, strict JSON DTO; Agent verifies config hash and invariants before helper writes.
- **Atomic apply/rollback:** helper writes fixed `/etc/h2mp/instances/<name>/config.yaml` (`0640 root:hysteria`) and `/etc/h2mp/instances/<name>/tls/{fullchain.pem,privkey.pem,client-ca.pem}` (tls dir `hysteria:hysteria 0700`; key `0600 hysteria:hysteria`; certs `0640 root:hysteria`) via temp+fsync+rename and digest/mode/owner verification. Apply writes files, starts/restarts unit, waits bounded health (unit active + `GET /traffic` exact auth). On failure Agent restores previous desired state files and restarts previous config/health-checks; reports rolled-back failure; rollback failure reports `rollback_failed`. First-apply failure stops unit and reports failed. Platform-invalid config never reaches helper. Cert-only change with identical rendered config hash/fingerprint difference writes cert/key files and health-checks without restart (Core mtime hot reload); all other config changes restart.

## 6. Runtime lifecycle and Helper integration

- **New helper typed ops:** `core.config.write`, `core.cert.write` (fixed nested instance/tls paths, digest, modes/owners via new fixed `CoreUID/CoreGID`/`FileGID` config flags; no arbitrary paths/symlinks), `core.binary.verify` (fixed binary hash/version/commit). Existing `service.start/stop/restart/status` reused for `h2mp-instance@<name>.service`; `service.status` adds `MainPID`; no new supervisor, no shell/arbitrary unit.
- **Helper/unit config:** helper CLI/unit gain fixed `--core-user hysteria --core-group hysteria --file-gid hysteria`; `h2mp-instance@.service` updated to `ExecStart=/usr/local/lib/h2mp/hysteria server --config /etc/h2mp/instances/%i/config.yaml --disable-update-check`, `Environment=HYSTERIA_DISABLE_UPDATE_CHECK=1`, `User/Group=hysteria`, `Restart=on-failure`, `WantedBy`/no CP dependency; install creates `hysteria` user/dirs.
- **New M5 operations (closed params):**
  - `core.config.apply` `{instance_id, generation, config_sha256, certificate_fingerprint, previous_generation?, previous_config_sha256?, previous_certificate_fingerprint?}` — no secrets; preconditions `expected_generation`, optional `expected_config_sha256`; Agent validates, fetches desired state, writes, health-gates, rolls back, reports non-secret result.
  - `core.instance.start|stop|restart` `{instance_id}` — start/restart require active config, health-check stats; stop verifies inactive.
  - `core.instance.status` `{instance_id}` — observes unit state/MainPID and stats health; reports healthy bool; CP hook updates observed status (running/degraded/failed) without hiding drift.
- **CP terminal hook:** `ops.Engine` optional hook invoked in same DB transaction when a task becomes terminal; app instance service updates config revision/active/superseded/failed, instance status/observed hash/active config and writes audit (`instance.config.applied/failed/rolled_back`, `instance.started/stopped/restarted/status`). Idempotent duplicate results do not rerun hook.
- **Unexpected exit/recovery:** systemd `Restart=on-failure` restarts crashed Core; `core.instance.status` detects inactive/failed/health-unavailable and reports degraded/failed. CP/Agent stop does not affect Core; helper stop leaves data plane running (existing unit).
- **Concurrency/orphans:** operations per-target lock serializes instance tasks; Agent single-threaded journal prevents duplicate execution; startup failure/rollback stops unit on first apply and restores previous; tests verify no orphan core process.

## 7. Core API security requirements

- New `internal/core` stats client is loopback-only (`127.0.0.1`/loopback validation), rejects non-loopback/empty/short/control-char secrets, sends exact `Authorization: <secret>` (never Bearer), disables proxies/redirects, bounded timeout/response, and exposes **only** read-only `GET /traffic` without query (`clear=true` impossible; no clear parsing/method). No `/online`, `/kick`, `/dump/streams` client methods or public proxy/API in M5; no traffic accounting/quota logic.
- Renderer enforces loopback stats listen + non-empty strong random secret; managed config rejects `tls.insecure`, `auth.http.insecure=true`, `auth.type=command`; `sniGuard=strict` default; update check disabled by flag+env. Agent logs/audit/status/results contain only instance/generation/hashes/closed codes, never stats secret/auth password/key/CA private material; canary tests across API/audit/logs/status/desired-state cache metadata.
- Real Core root integration tests assert loopback-only stats bind (not externally reachable), 401 without/wrong secret, 200 with exact secret, no `clear=true` call, no public `/online`/`/dump/streams` routes, update-check disabled unit/config assertion, no outbound `api.hy2.io` usage by H2MP.

## 8. Required tests and gates

- **Core binary/provenance:** source pin/clean check; reproducible build hash twice; `hysteria version` metadata; install-core tamper/wrong hash/wrong version rejected; installed binary verify; update-check flag/env/unit assertions.
- **Configuration:** valid render/round-trip with actual pinned Core startup; invalid/unknown fields/`insecure:true`/`auth.type:command`/non-loopback stats/weak secret/unsafe paths rejected; secret redaction API/logs/audit; cert SAN/pin/mode/bounded validity; file modes/owners/symlink rejection/atomic replacement; startup failure (occupied port) rollback to previous; first-apply failure no orphan; cert-only hot reload path.
- **Lifecycle:** real WSL root E2E with pinned Core: install/pin, create instance, apply config, official client payload echo, `/traffic` loopback observation, restart/stop/start, status, unexpected exit/restart detection, CP/Agent stop leaves Core serving, no root core process, timeout/failure propagation, concurrent operation safety.
- **Core API:** loopback-only bind, non-empty secret, missing/wrong auth 401, exact auth 200, timeout/unavailable/malformed response behavior, no clear/online/kick/dump exposure, no secret logs/errors.
- **Agent/Helper/Operations:** E2E dispatch, config apply/lifecycle tasks, helper authorization/failure propagation, audit consistency, idempotency/replay/crash journal, rollback failure class.
- **Regression:** gofmt, vet, full `go test -count=1 ./...`, static/constraint/secret/provenance, M0–M4 tests, Linux M4/M3 harnesses, PostgreSQL contract regression, race where supported (currently no GCC → NOT VERIFIED).
- **Gates:** G-B01/G-B02/G-B03/G-B04 M5 target gates; G-C01/G-C04 M5-relevant criteria (core lifecycle/file modes/posture); preserve G-C03 PASS and prior partial gates; G-C06/G-B10/B11/B12 remote criteria remain M12; G-C15/G-C16 improve but remain PARTIAL; no M6+ gate closed.

## 9. Known limitations and blockers

- No `h2mp-authd`/dynamic auth callback/users (M6): M5 supports static password/userpass and placeholder strict loopback-HTTPS `auth.http` config validation only; authd integration remains M6.
- No traffic accounting/quota/session/kick/dump exposure (M7): only read-only `/traffic` client foundation/health; no clear polling.
- No ACME/DNS/panel TLS; self-signed cert slice only; no firewall/port-hopping/Masquerade/QUIC tuning/obfs config UI in M5.
- No production signed Core release verification/update workflow; reproducible source build pin/hash verified; production installer/upgrade matrix remains M11/M13.
- WSL2 Ubuntu 24.04 root/systemd test environment only; no multi-distro/arch matrix; race detector NOT VERIFIED locally (no GCC/CGO).
- `auth.http` placeholder config is validated but not exercised against a live authd until M6; M5 E2E uses static password auth. Core `sniGuard`/cert SAN semantics validated against pinned v2.14.1 only.
- Source repository label discrepancy (`apernet/hysteria` actual vs `HyNetworks/hysteria` in prompt) recorded; exact pinned commit/version/WP2 evidence match; no blocker.
