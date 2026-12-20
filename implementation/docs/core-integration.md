# M5 Official Hysteria Core Integration

This document describes the M5 local Hysteria 2 Core integration and instance
lifecycle. It preserves the approved architecture and ADRs; M6+ functionality
(authd/users/auth callback, accounting/quotas/sessions/kick, subscriptions,
frontend, ACME/panel TLS, centralized multi-server, production update/installer
automation, MCP) is intentionally out of scope.

## 1. Official Core pin, reproducible build and provenance (G-B04)

- **Source pin:** `repositories/apernet-hysteria` at commit
  `9e099131c474a699d2c310bab676d0d717c497f0` (tags `app/v2.14.1`,
  `core/v2.14.1`, `extras/v2.14.1`; commit time `2026-12-15T21:57:24Z`). The
  recorded origin is `https://github.com/apernet/hysteria.git`; the commit,
  version and WP2 evidence match the approved v2.14.1 pin. No source edits,
  forks, sing-box or alternative cores are used.
- **Reproducible build:** `scripts/build-core.ps1` / `scripts/build-core.sh`
  export the exact commit with `git archive` and build the official `app` with
  Go `1.27.3`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, `GOOS=linux GOARCH=amd64`,
  `-trimpath`, `-s -w` and fixed release metadata ldflags:
  - `appVersion=v2.14.1`, `appType=release`, `appCommit=<pin>`,
    `appDate=2026-12-15T21:57:24Z`, `appToolchain=go1.27.3`,
    `appPlatform=linux`, `appArch=amd64`, `libVersion` from pinned
    `core/go.mod` (`github.com/apernet/quic-go/v0.65.1-0.20261109005002-2895f039137a`).
  - Resulting artifact `dist/hysteria-linux-amd64`: SHA-256
    `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`,
    size `25313440` bytes. Independent builds from two temp directories
    produce the same digest. `hysteria version` reports v2.14.1, commit,
    release type, toolchain, linux/amd64 and pinned quic-go.
- **Install/verify:** `h2mp-helper install-core --binary <path>` verifies the
  source is a regular non-symlink file with the pinned size/digest, runs the
  fixed `version` command with fixed env, and atomically installs to the fixed
  path `/usr/local/lib/h2mp/hysteria` (mode `0755`, root-owned). Helper typed
  RPC `core.binary.verify` re-hashes and re-runs `version` on the fixed binary
  only; tampered/wrong-version binaries return closed errors (`digest_mismatch`
  / `operation_failed`). CP seeds the global `hysteria_core_versions` catalog
  with the pinned metadata/hash/capabilities; `/api/v1/meta/core-versions` and
  `/api/v1/meta/core-capabilities` expose reference metadata only.
- **Dependencies/licences:** H2MP `go.mod` gained no module dependencies. The
  Core is a separate official upstream binary; its source module/licence
  inventory remains upstream (`LICENSE.md` MIT for core/app/extras; upstream
  binary dependency notices, including GPL/MPL components recorded in Phase 4
  WP1, remain a release-packaging/SBOM item for M11/M13, not an H2MP library
  dependency).

## 2. Typed configuration model and validation (G-B01/G-B02)

- `internal/core.ConfigInput` is strict JSON (unknown fields, duplicate keys,
  trailing data and non-object bodies rejected):
  - `listen`: single UDP `host:port` with IP or empty host (port hopping/range
    rejected in M5);
  - `tls.sni_guard`: `strict` (default) or `dns-san`; `disable` rejected;
  - `tls.sans`: bounded DNS/IP SANs (default `localhost`, `127.0.0.1`);
    invalid names rejected;
  - `tls.client_ca_pem`: optional bounded public CA PEM for mTLS (`IsCA`
    required, no private key);
  - `auth`: `password` (8–256 safe characters), `userpass` (1–64 users,
    lowercased unique names), or placeholder `http` (`https://` loopback IP URL,
    `insecure:false` only; M6 wires authd). `auth.type: command/cmd`, unknown
    modes, extra auth modes and any `insecure:true` are rejected;
  - `traffic_stats_port`: 1–65535; rendered stats listener is always
    `127.0.0.1:<port>` and the secret is always a fresh 32-byte CSPRNG hex
    value per revision (non-empty, never reused). The renderer rejects weak or
    invalid stats secrets.
- **Rendered YAML:** deterministic typed serializer emits only managed fields:
  `listen`, fixed TLS cert/key paths (`/etc/h2mp/instances/<name>/tls/...`),
  `sniGuard`, optional `clientCA`, `auth`, `trafficStats.listen` on loopback and
  `secret`. No raw YAML/fragments, arbitrary paths, ACME/obfs/QUIC/Masquerade
  or port-hopping fields are accepted.
- **Self-signed certificate slice:** ECDSA P-256 self-signed server cert/key
  generated per revision with all validated SANs, validity 90 days (bounded to
  365), key 0600-modeled, cert 0640-modeled, SHA-256 DER pin, serial and
  metadata. `ValidateCertificateMaterial` checks cert/key pair, SANs, validity
  bound/current validity and pin; `ValidateClientCAPEM` checks bounded CA PEM.
- **Storage/transport:** the complete document (input, generated stats secret,
  cert/key PEM, rendered YAML and hash) is encrypted with the existing
  AES-256-GCM envelope cipher using AAD
  `h2mp:server_configuration:<tenant>:<instance>:<generation>` and stored in
  existing `server_configurations.config_document`. API config responses are
  redacted (no auth password/userpass/stats secret/private key); public cert
  metadata only. `config_sha256` is SHA-256 of rendered YAML and is verified
  again by Agent before any write.
- **Validation strategy (no `hysteria check`):** platform schema/invariant
  validation runs before any host write (invalid configs never reach helper);
  actual Core validation is the staged startup + loopback stats health gate.
  On startup failure Agent restores the previous desired state files and
  restarts previous config with health verification; first-apply failure stops
  the unit and reports failed. Platform-invalid configs cause no helper writes
  or unit restart.

## 3. Desired-state delivery and Agent execution

- Mode A adapter adds read-only `GET /agent/v1/desired-state/{instance_id}?generation=N`
  (generation `0` = active config). It requires peercred + request headers +
  identity binding, validates bounded query/DTO, never persists secrets in
  `idempotency_keys` (read-only response bypasses replay storage), and returns
  config YAML + certificate/key + optional client CA over the local peercred
  socket only. Response is bounded (<64 KiB transport limit).
- Agent validates desired state (instance/generation/unit identity, YAML hash +
  invariants, cert/key/pin/validity, client CA, loopback stats endpoint) in
  memory. Full desired-state secrets are not cached on disk; M4 desired-state
  cache stores only non-secret metadata (generation/config hash/cert pin).
- New closed M5 operations (no secrets in task parameters/results):
  - `core.config.apply` `{instance_id, generation, config_sha256,
    certificate_fingerprint, previous_generation?, previous_config_sha256?,
    previous_certificate_fingerprint?}` with preconditions
    `expected_generation` / `expected_config_sha256`;
  - `core.instance.start|stop|restart|status` `{instance_id, instance_name}`.
- Agent sequence: validate binding/target/closed type/params/preconditions;
  fetch target (and previous for apply) desired state; verify hashes/pins;
  write cert files then config via helper; restart unit; poll bounded health
  (unit active + `GET /traffic` with exact auth on loopback); on success report
  non-secret result; on failure roll back previous files/config + restart +
  health check, or stop unit for first apply; report `rolled_back` status or
  `rollback_failed` error class. Certificate-only change (same rendered config
  hash, different cert pin) writes cert/key files and health-checks without
  restart, using Core's mtime-based certificate hot reload; all other config
  changes restart the unit.

## 4. Helper and systemd integration

- New helper typed ops (fixed allowlists, digest/mode/owner verification,
  atomic temp+fsync+rename, no arbitrary paths/symlinks):
  - `core.config.write` -> `/etc/h2mp/instances/<instance>/config.yaml`,
    mode `0640` root:`hysteria`;
  - `core.cert.write` (`fullchain.pem` / `client-ca.pem` `0640`
    root:`hysteria`; `privkey.pem` `0600` `hysteria:hysteria`) under
    `/etc/h2mp/instances/<instance>/tls/` (`0700 hysteria:hysteria`);
    instance dir `0750 root:hysteria`;
  - `core.binary.verify` -> pinned hash/version/commit verification of the
    fixed Core binary.
- Helper gains fixed flags `--core-user`/`--core-group` (numeric alternatives)
  used by the unit; when configured, helper ensures `/etc/h2mp` and
  `/etc/h2mp/instances` are `0750 root:hysteria` so the core user can traverse
  only instance paths. Existing M3 `config.write`/`cert.write` semantics remain
  unchanged when core flags are unset.
- Existing allowlisted `service.start|stop|restart|status` reuses
  `h2mp-instance@<name>.service`; status includes `MainPID`; start/restart
  clears prior failed/start-limit state with fixed `systemctl reset-failed` so
  rollback/recovery can start the unit. Helper remains the only root process.
- `h2mp-instance@.service` runs as `User=hysteria`, `Group=hysteria`,
  `ExecStart=/usr/local/lib/h2mp/hysteria --disable-update-check server
  --config /etc/h2mp/instances/%i/config.yaml`,
  `Environment=HYSTERIA_DISABLE_UPDATE_CHECK=1`, `Restart=on-failure`,
  `RestartSec=2s`, no CP/Agent/helper dependency (`After=network-online.target`,
  `Wants=network-online.target`), `ReadWritePaths=-/var/lib/h2mp/instances/%i`,
  hardened directives and `CAP_NET_BIND_SERVICE`. Install creates the
  `hysteria` user/dirs alongside helper/server/agent.

## 5. Core statistics API foundation

- `internal/core.StatsClient` is loopback-only (validated loopback IP, no DNS),
  requires a 32–256 char safe non-empty secret, sends exact
  `Authorization: <secret>` (not Bearer), disables proxy/redirects, bounds
  timeout/response, and exposes only `GET /traffic` with no query parameters.
  There is no `clear=true`, `/online`, `/kick` or `/dump/streams` method or
  public proxy/API in M5; no accounting/quota logic is implemented.
- Health checks use only this read-only `/traffic` request; results are
  discarded. M5 tests against the real pinned Core verify loopback binding,
  missing/wrong secret 401, exact auth 200, timeout/unavailable/malformed
  response errors, and observed traffic for the official client echo. M7 owns
  periodic polling/accounting/sessions/kick.

## 6. CP instance service and API (additive)

- New store repositories (no schema change; SQLite + PostgreSQL contract
  tested): `CoreVersions`, `Instances` (optimistic version update),
  `Configurations` (encrypted revisions, active partial unique index).
- `app.Service` methods: create/list/get instance, config revision create/
  validate/get, apply config, lifecycle action (start/stop/restart/status),
  desired-state provider, pinned core version/capabilities. An ops terminal
  hook updates config revision/instance state/observed hash and writes audit
  atomically with Agent result (pre-mutation precondition/validation/transient
  failures leave revision/instance unchanged; rollback keeps previous active
  config and running status).
- Additive API endpoints:
  - `GET /api/v1/meta/core-versions`, `GET /api/v1/meta/core-capabilities`
  - `GET/POST /api/v1/instances`
  - `GET /api/v1/instances/{id}`, `GET /api/v1/instances/{id}/status`
  - `GET/PUT /api/v1/instances/{id}/config`, `POST /api/v1/instances/{id}/config/validate`
  - `POST /api/v1/instances/{id}/config/apply` (idempotent, `202`)
  - `POST /api/v1/instances/{id}/actions/start|stop|restart|status`
    (idempotent, `202`)
  Permissions reuse `instance:read`, `instance:config:write`,
  `instance:operate`; no generic command/task endpoint is added.

## 7. Security invariants and tests

- Managed configs reject `insecure:true`, command auth, non-loopback stats,
  weak/empty secrets, unsafe paths and unknown fields; `sniGuard=strict`
  default; update-check disabled in unit flag and environment.
- Core runs unprivileged as `hysteria`; Agent remains unprivileged; helper only
  root; no shell/arbitrary command/unit/path; fixed binary verification.
- Secrets (auth password, stats secret, TLS private key) never appear in task
  JSON/results, API reads, logs, audit metadata, Agent status or tests' canary
  scans; desired state only crosses the local peercred socket.
- Tests include portable core config/cert/stats/pin tests, API/service
  lifecycle+redaction+rollback tests, store contract tests on SQLite and
  PostgreSQL, helper core file-mode/symlink/digest/binary-tamper root tests,
  and WSL root E2E with the actual pinned Core binary: install/verify, apply,
  official client echo, `/traffic` loopback auth/401, startup-failure rollback,
  first-apply failure no-orphan, restart/stop/start/status, unexpected-exit
  recovery, Core survival with CP/Agent/helper stopped, process UID/update-check
  assertions and secret-canary scans.
- Limitations: no authd/dynamic auth callback (M6), no accounting/quota/session
  /kick/dump exposure (M7), no ACME/panel TLS/firewall/hopping/Masquerade/QUIC
  tuning/obfs UI in M5, no signed upstream release artifact verification or
  production update/installer matrix (M11/M13), single pinned version
  linux/amd64 only, race detector NOT VERIFIED locally (no GCC/CGO).
