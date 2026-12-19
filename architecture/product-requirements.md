# Phase 3 — Product Requirements Specification (PRD)

- Source: all 50 features in `analysis/feature-extraction.md` (`CORE-01..17`, `AUTH-01..07`, `PANEL-01..18`, `OPS-01..08`). Priority classes and release gates are defined in `feature-priorities.md`; scope boundaries in `product-scope.md`.
- Convention: "User" means a **Hysteria client user** (proxy identity); "Administrator" means a platform admin account. Unless stated otherwise, behaviour is identical in Standalone (Mode A) and Centralized (Mode B) because both call the same application services.
- Every "Acceptance" statement is a **requirement to verify in later phases**, not a test that has been executed. Evidence citations point to Phase 2 reports and source locations; no code is copied.
- Common conventions: REST base `/api/v1`; agent base `/agent/v1`; UUIDv7 IDs; UTC RFC 3339 timestamps; all mutations audited; all secret values write-only in APIs; all config changes validated before apply and applied as an `OperationTask` with rollback snapshot.

## A. Core protocol and configuration

### CORE-01 — Hysteria 2 protocol / QUIC data plane
- **Description:** Manage official Hysteria 2 instances as the authoritative QUIC/HTTP/3 data plane; the platform never re-implements the protocol.
- **User-facing:** Operators see instance status (running/stopped/degraded), version, active listeners and connection/throughput summaries.
- **Backend:** Install/verify pinned official core binary; generate config; supervise instance via systemd; observe stats/online endpoints on loopback only.
- **Permissions:** `instance:read`, `instance:operate`, `server:write` for installation.
- **Dependencies:** official core `#1`; OPS-01/02; CORE-02.
- **Required data:** `HysteriaInstance`, `HysteriaCoreVersion`, `Server`, `OperationTask`.
- **APIs:** `GET /instances/{id}`, `GET /instances/{id}/status`, `POST /instances/{id}/actions/{start|stop|restart}`.
- **Standalone / Centralized:** co-located Agent supervises local unit / remote Agent executes same typed lifecycle operations.
- **Failure / security:** core binary tampering or unknown version must block start; never expose stats API publicly (`#2 §4 item 8`); no embedded sing-box substitution.
- **Acceptance:** a pinned official binary runs under a dedicated service user; status reflects real process/systemd state; no protocol implementation exists in platform code.
- **Priority:** P0 (Core).

### CORE-02 — Hysteria 2 server configuration surface
- **Description:** Typed, version-aware management of the core server YAML schema (`listen`, `tls`, `auth`, `quic`, `obfs`, `acl`, `outbounds`, `masquerade`, `trafficStats`, etc.).
- **User-facing:** Structured editor with advanced pass-through YAML/JSON block; shows validation errors and diff before apply.
- **Backend:** Serialise typed model to canonical YAML; merge validated advanced fields; validate with platform schema + staged startup validation (pinned core has no `hysteria check` command — Phase 4 WP2); snapshot current config; atomic write with correct permissions; restart and health-check; auto-rollback on failure.
- **Permissions:** `instance:read`, `instance:config:write`, `instance:operate`.
- **Dependencies:** CORE-01, CORE-11/12/16, PANEL-09.
- **Required data:** `HysteriaInstance`, `ServerConfiguration` revisions, `OperationTask`.
- **APIs:** `GET/PUT /instances/{id}/config`, `POST /instances/{id}/config/validate`, `GET /instances/{id}/config/revisions`.
- **Standalone / Centralized:** same service; centralized stores desired state and dispatches via Agent with generation/ETag.
- **Failure / security:** reject unknown fields except explicit pass-through; no shell interpolation (`NDG-06`, `FLM-05`, `MSH-04`, `EVO-06`); config file mode 0640 root:hysteria or stricter; secret fields redacted in reads/audit (`BLZ-13`).
- **Acceptance:** every field accepted by the pinned core is either modelled or accepted through validated pass-through; invalid config never reaches a live instance; rollback restores prior revision on failed start.
- **Priority:** P0 (Core).

### CORE-03 — Client configuration surface and local proxy modes
- **Description:** Generate client configurations for Hysteria-compatible clients (URI, YAML/JSON) covering SOCKS5/HTTP proxy, TCP/UDP forwarding, TProxy/redirect/TUN where supported by clients.
- **User-facing:** Preview/download/QR per user and per access profile; choose format and platform hints.
- **Backend:** Render templates from typed client model and instance parameters; validate syntax and required fields; include pin/SAN or valid CA; never emit `insecure=1` by default.
- **Permissions:** `user:read`, `subscription:read`; end users access via subscription token.
- **Dependencies:** CORE-15/16/11, PANEL-06.
- **Required data:** `AccessProfile`, `UserCredential`, `HysteriaInstance`, `Subscription`.
- **APIs:** `GET /subscriptions/{id}/render?format=`, `GET /sub/v1/{token}`.
- **Standalone / Centralized:** identical renderer in control plane; centralized may select profile per server/location.
- **Failure / security:** pin mismatch must fail validation; subscription tokens are high-entropy, rotatable, never equal to proxy password (`BLZ-05`); no secrets in logs.
- **Acceptance:** generated configs validate against fixture client parsers in CI (`#11` positive pattern); changing password/token invalidates old config; TProxy/TUN options are only offered where the target client supports them.
- **Priority:** P0 (Core).

### CORE-04 — QUIC tuning
- **Description:** Expose validated QUIC parameters (receive windows, idle timeout, max streams, PMTU/stateless reset options supported by core) per instance.
- **User-facing:** Advanced settings section with safe defaults and inline explanations.
- **Backend:** Map to core config struct; validate ranges; include in config diff/revision.
- **Permissions:** `instance:config:write`.
- **Dependencies:** CORE-02.
- **Required data:** `ServerConfiguration` (`quic` block), `HysteriaCoreVersion` compatibility.
- **APIs:** part of `GET/PUT /instances/{id}/config`; `GET /meta/core-capabilities?version=`.
- **Standalone / Centralized:** same; centralized checks server agent core version before accepting.
- **Failure / security:** out-of-range values rejected; advanced values cannot disable mandatory TLS/auth settings.
- **Acceptance:** invalid values produce 422 with field path; values round-trip to config and pass staged startup validation (no `hysteria check` CLI exists in the pinned core); UI shows core-version compatibility.
- **Priority:** P1 (Core).

### CORE-05 — Congestion control (Brutal / BBR / Reno)
- **Description:** Configure congestion control algorithm, bandwidth limits and `ignoreClientBandwidth` with explicit warnings.
- **User-facing:** Choose algorithm and server bandwidth; display warning when client bandwidth is ignored/trusted.
- **Backend:** Validate algorithm and bandwidth; enforce operator policy on allowed values; store in revision.
- **Permissions:** `instance:config:write`.
- **Dependencies:** CORE-02, OPS-04 (bandwidth metrics).
- **Required data:** `ServerConfiguration` (`congestion`, `bandwidth`, `ignoreClientBandwidth`).
- **APIs:** config endpoints; `GET /instances/{id}/metrics` for observed throughput.
- **Standalone / Centralized:** same; centralized can enforce per-plan bandwidth caps in config templates.
- **Failure / security:** `ignoreClientBandwidth` is opt-in and audited; mismatched bandwidth can cause unfair sharing or abuse (`analysis/core-vs-panel-capabilities.md` §1).
- **Acceptance:** defaults are safe; algorithm changes apply with rollback; audit records who enabled `ignoreClientBandwidth`.
- **Priority:** P1 (Core).

### CORE-06 — Obfuscation (Salamander / Gecko)
- **Description:** Configure core-supported QUIC obfuscation with generated high-entropy passwords and version-aware algorithm selection.
- **User-facing:** Enable/disable obfuscation, generate/rotate password, choose supported type, preview client impact.
- **Backend:** Store obfuscation secret encrypted; render config/client URI; never reuse auth password; rotate via operation.
- **Permissions:** `instance:config:write`, `instance:secret:read` (reveal only when explicitly needed, audited).
- **Dependencies:** CORE-02/03, `HysteriaCoreVersion`.
- **Required data:** `ServerConfiguration` (`obfs`), `UserCredential`/instance secrets.
- **APIs:** config endpoints; `POST /instances/{id}/obfs/rotate`.
- **Standalone / Centralized:** same; centralized rotation is a coordinated operation across subscriptions.
- **Failure / security:** never use low-entropy/port-derived passwords (`HIH-03`); obfuscation is not authentication; Gecko requires newer core — reject on incompatible version.
- **Acceptance:** password generated with CSPRNG ≥128 bits; rotation invalidates old client configs as designed; core version gate enforced.
- **Priority:** P1 (Core).

### CORE-07 — Port hopping
- **Description:** Server listen port ranges + client UDP port hopping, with safe port allocation and firewall automation.
- **User-facing:** Define hopping range, protocol family, firewall backend status; preview client `server:port` ranges and `udphop` settings.
- **Backend:** Validate range against allowed pool; allocate/track ports; render core listen ranges; Agent/helper applies **tagged, atomic** nftables rules in a dedicated table; verify redirect; clean up only own rules.
- **Permissions:** `instance:config:write`, `firewall:write`.
- **Dependencies:** CORE-02/03, OPS-03, `PortAllocation`, privileged helper.
- **Required data:** `PortAllocation`, `FirewallRule`, `ServerConfiguration`.
- **APIs:** `GET/POST /port-allocations`, `GET/POST /firewall-rules`, config endpoints.
- **Standalone / Centralized:** local helper / remote Agent helper; centralized reserves ports per server to avoid conflicts.
- **Failure / security:** never flush whole `nat PREROUTING` (`FLM-04`, `EVO-02`); no rules for unallocated ports; nftables-only preferred, backend detection; verify with dry-run and rollback.
- **Acceptance:** installing/removing hopping affects only H2MP-owned rules; other Docker/container NAT rules survive; client generated config includes matching range; operation report proves rule diff.
- **Priority:** P1 (Core).

### CORE-08 — Realm
- **Description:** Configure core Realm (STUN/punch/heartbeat/port map) for both server and client.
- **User-facing:** Advanced section to set realm server address/ID and view connection diagnostics.
- **Backend:** Validate fields against core version; store in config; expose status/diagnostics from core logs/metrics where available.
- **Permissions:** `instance:config:write`.
- **Dependencies:** CORE-02/03.
- **Required data:** `ServerConfiguration` (`realm`), `AccessProfile` client template.
- **APIs:** config endpoints; diagnostics endpoint.
- **Standalone / Centralized:** same.
- **Failure / security:** realm is a third-party trust dependency; warn about metadata/privacy and availability; no automatic external realm defaults.
- **Acceptance:** config round-trips; diagnostics surface realm connectivity failure without crashing instance; operator acknowledgement of trust warning recorded.
- **Priority:** P2 (Advanced).

### CORE-09 — Mimic
- **Description:** Optional core Mimic external-process traffic mimicry (Linux client/server where supported).
- **User-facing:** Opt-in setting with binary/version status and checksum display; disabled by default.
- **Backend:** Manage only a verified, pinned Mimic artifact with signature/checksum; run with least privilege; supervise; fail closed to no mimic if invalid.
- **Permissions:** `instance:config:write`, `server:write`.
- **Dependencies:** CORE-02, signed artifact pipeline, OPS-02.
- **Required data:** `HysteriaCoreVersion`/artifact record, `ServerConfiguration` (`mimic`).
- **APIs:** config endpoints; `GET /meta/artifacts`.
- **Standalone / Centralized:** same; centralized distributes signed artifact via Agent.
- **Failure / security:** external binary is a supply-chain risk (`ABX-04`); never download from arbitrary URLs; no shell.
- **Acceptance:** cannot enable without verified artifact; update/rollback works; disabling removes process cleanly.
- **Priority:** P3 (Optional integration).

### CORE-10 — Masquerade
- **Description:** Configure HTTP/HTTPS decoy responses: 404, file, proxy, or string, with separate listeners.
- **User-facing:** Choose masquerade mode, directory/URL/content, optional separate listen ports; preview.
- **Backend:** Validate paths within allowed roots, proxy URLs (SSRF policy), content size; emit core schema; ensure listener firewall rules; never allow `file` path traversal.
- **Permissions:** `instance:config:write`, `firewall:write`.
- **Dependencies:** CORE-02, OPS-03.
- **Required data:** `ServerConfiguration` (`masquerade`), `FirewallRule`.
- **APIs:** config endpoints; `POST /instances/{id}/masquerade/validate`.
- **Standalone / Centralized:** same; centralized dispatches.
- **Failure / security:** proxy masquerade must not become an open SSRF proxy; restrict/deny loopback/link-local/metadata unless explicitly allowed; file mode rejects `CONNECT` (core behavior).
- **Acceptance:** invalid path/URL rejected; listener changes tracked in firewall diff; masquerade works while proxy traffic unaffected; SSRF tests pass.
- **Priority:** P1 (Core).

### CORE-11 — TLS hardening and certificate verification
- **Description:** Enforce strong TLS defaults: local cert/key, `sniGuard`, `clientCA` (mTLS), `pinSHA256`, no `insecure` defaults.
- **User-facing:** Certificate status, SNI guard mode, pin fingerprint, mTLS toggle; client configs include pin when self-signed.
- **Backend:** Validate cert/key match and SANs; enforce file permissions; reject `tls.insecure: true` for managed profiles; compute SHA-256 pin; set `sniGuard` to `strict` where compatible (default `dns-san` is not strict).
- **Permissions:** `certificate:read`, `instance:config:write`.
- **Dependencies:** CORE-16/12, certificate service.
- **Required data:** `Certificate`, `ServerConfiguration` (`tls`).
- **APIs:** certificate endpoints; config endpoints.
- **Standalone / Centralized:** same; centralized stores metadata, Agent receives key material over mTLS only.
- **Failure / security:** private key mode 0600 owned by service user; never `chmod 777`/world-readable (`FLM-01`, `EVO-01`); no SAN-less 100-year certs (`NDG-04`, `SOD-02`, `BLZ-11`); client config never defaults to `insecure`.
- **Acceptance:** managed config cannot be applied with `insecure: true` unless a documented break-glass flag is enabled and audited; pin matches cert; key permissions verified by helper.
- **Priority:** P0 (Core).

### CORE-12 — ACME automation
- **Description:** Obtain/renew certificates via ACME HTTP-01/TLS-ALPN-01/DNS-01 using platform certificate service.
- **User-facing:** Add domain, choose challenge, select DNS provider, issue/renew, see expiry and events.
- **Backend:** Run ACME client with provider credentials from encrypted secret store; DNS-01 credentials stay in Control Plane/Agent secret store, **not** written into core config; push cert/key atomically; reload/restart; retry with backoff; alert on expiry.
- **Permissions:** `domain:write`, `dnsprovider:write`, `certificate:write`.
- **Dependencies:** CORE-11, Domain/DNSProvider, PANEL-15 jobs, CORE-07 for TLS-ALPN port policy.
- **Required data:** `Certificate`, `Domain`, `DNSProvider`, `ScheduledJob`.
- **APIs:** `/certificates`, `/domains`, `/dns-providers`, `POST /certificates/{id}/issue|renew`.
- **Standalone / Centralized:** standalone certificate service runs locally; centralized issues centrally and deploys via Agent (or delegates HTTP-01 challenge through Agent).
- **Failure / security:** no `--insecure` ACME downloads (`FLM-12`); no typo/broken schema (`EVO-05`, `NDG-05`); no disposable hard-coded email (`MSH-05`); DNS token least privilege and never in core config (`GEO-03`, `ZP-01`).
- **Acceptance:** issuance and renewal tested against staging ACME; DNS token absent from generated core config/process args; expiry alerts fire; failed renewal leaves valid cert in place.
- **Priority:** P1 (Core).

### CORE-13 — ECH (Encrypted Client Hello)
- **Description:** Configure core ECH keys and client ECH config where core version supports it (≥2.10).
- **User-facing:** Advanced toggle showing generated ECH config and compatibility note.
- **Backend:** Generate/rotate ECH keys via core-supported mechanism; store encrypted; include ECH config in client profiles; version gate.
- **Permissions:** `instance:config:write`.
- **Dependencies:** CORE-02/11, core version.
- **Required data:** `ServerConfiguration` (`ech`), `AccessProfile`.
- **APIs:** config endpoints; `POST /instances/{id}/ech/rotate`.
- **Standalone / Centralized:** same.
- **Failure / security:** ECH depends on DNS/HTTPS publication and client support; key rotation must not break active clients without transition window; version mismatch must reject.
- **Acceptance:** feature hidden/disabled on unsupported core; rotation produces valid client config; documented DNS publication steps.
- **Priority:** P3 (Future extension).

### CORE-14 — Speed test
- **Description:** Operator-initiated speed test against a selected instance using core speed-test support, disabled by default.
- **User-facing:** Run test from instance page, show throughput/latency results with time window.
- **Backend:** Enable `speedTest` temporarily or invoke core client test with bounded duration; rate-limit; record result; restore config.
- **Permissions:** `instance:operate`, `diagnostics:run`.
- **Dependencies:** CORE-01/02, OPS-04.
- **Required data:** `OperationTask`, `MonitoringMetric`/test result.
- **APIs:** `POST /instances/{id}/speedtest`, `GET /operations/{id}`.
- **Standalone / Centralized:** Agent executes locally.
- **Failure / security:** bandwidth amplification if left enabled; hard timeout/byte cap; audit who ran it; not exposed to unauthenticated users.
- **Acceptance:** speed test cannot run concurrently beyond policy; setting auto-reverts; results stored with initiator and duration.
- **Priority:** P2 (Advanced).

### CORE-15 — Share URI and QR generation
- **Description:** Produce canonical Hysteria 2 share URIs and QR codes for users/profiles.
- **User-facing:** Copy URI, download QR, regenerate after credential change.
- **Backend:** Render URI from validated client model; percent-encode safely; sign/scope subscription token separately; QR generated locally in UI/backend without external service.
- **Permissions:** `user:read`, `subscription:read`; public subscription token.
- **Dependencies:** CORE-03/11/16.
- **Required data:** `UserCredential`, `AccessProfile`, `HysteriaInstance`.
- **APIs:** `GET /subscriptions/{id}/render?format=uri`, `GET /sub/v1/{token}/qr`.
- **Standalone / Centralized:** same renderer.
- **Failure / security:** URI contains proxy credential — avoid logging; QR endpoint requires auth or scoped token; no third-party QR image service.
- **Acceptance:** URI parses in official/core-compatible client parser tests; rotating credential invalidates old URI; QR payload equals URI text.
- **Priority:** P0 (Core).

### CORE-16 — Self-signed certificate generation
- **Description:** Generate ECDSA P-256 self-signed certs with DNS/IP SANs, SHA-256 pin and secure key storage (matching `#1 app/cmd/cert.go:34-200`).
- **User-facing:** One-click generate for hostname/IP with displayed pin; expiry notice.
- **Backend:** Generate via CSPRNG, set SANs, validity bounded (e.g. ≤1 year, renewal reminder), key 0600, cert 0644, compute pin, store key encrypted at rest in DB backup? key material on node only with encrypted backup copy.
- **Permissions:** `certificate:write`.
- **Dependencies:** CORE-11, certificate service.
- **Required data:** `Certificate`.
- **APIs:** `POST /certificates/self-signed`, `GET /certificates/{id}`.
- **Standalone / Centralized:** helper/Agent writes atomically; private key never returned by API after creation.
- **Failure / security:** no SAN-less certs; no 36,500-day CA (`BLZ-11`); no `chmod 777` (`FLM-01`, `EVO-01`); avoid key reuse across servers.
- **Acceptance:** cert has SAN for all configured names; pin verifies; key mode 0600; API responses never include private key.
- **Priority:** P0 (Core).

### CORE-17 — Update check and verified self-update
- **Description:** Check core/platform versions and apply signed, staged updates with rollback.
- **User-facing:** Shows current/latest version, release notes, update plan; maintenance window confirmation.
- **Backend:** Fetch signed release manifest; verify Ed25519/minisign signature + SHA-256; download to staging; verify; snapshot binary/config/DB; apply; health check; rollback on failure. Core's own update check (`api.hy2.io`) is disabled by default.
- **Permissions:** `update:read`, `update:apply`, `server:write`.
- **Dependencies:** OPS-01/02, PANEL-12, signed release pipeline.
- **Required data:** `HysteriaCoreVersion`, `OperationTask`, `Backup` (pre-update snapshot).
- **APIs:** `GET /updates`, `POST /updates/plan`, `POST /updates/apply`, `GET /operations/{id}`.
- **Standalone / Centralized:** standalone updates local server; centralized creates coordinated waves per server with canary/health gates.
- **Failure / security:** reject unsigned/checksum-mismatched artifacts (`BLZ-09`, `SOD-01`, `HIH-01`, `MSH-03`, `EVO-03`); no `curl | bash`; rollback restores binary+config; updater cannot downgrade below security floor unless admin break-glass.
- **Acceptance:** tampered artifact rejected before execution; failed health check auto-rolls back; operation records hashes and versions; no remote script execution as root.
- **Priority:** P1 (Core).

## B. Identity, users, quota and traffic

### AUTH-01 — Authentication backends (password / userpass / HTTP / command)
- **Description:** Support core auth modes with HTTP callback as default for managed instances; static password/userpass for limited/legacy cases; `command` not offered.
- **User-facing:** Per-instance auth mode selector with warnings; HTTP callback shown as recommended.
- **Backend:** Configure core auth block; for HTTP, run local callback adapter with per-instance secret; for static modes, sync credentials with explicit revocation operation; reject `command`.
- **Permissions:** `instance:config:write`.
- **Dependencies:** CORE-02, AUTH-02.
- **Required data:** `AuthenticationPolicy`, `ServerConfiguration`.
- **APIs:** config endpoints; `GET /auth-policies`.
- **Standalone / Centralized:** local adapter / Agent-hosted adapter forwarding to Control Plane over mTLS.
- **Failure / security:** HTTP callback over TLS only (loopback HTTPS or private mTLS), never `insecure: true` (`#2 §4 item 9`, `#4 §4 item 7`); `command` spawns per attempt and is excluded; static password mode has no per-user identity/quotas — warn and audit.
- **Acceptance:** managed instances default to HTTP callback; callback TLS verification enabled; `command` rejected by schema; static mode clearly labelled limited.
- **Priority:** P0 (Core).

### AUTH-02 — HTTP authentication callback
- **Description:** Dynamic per-connection auth decision based on user status, credentials, quota, expiry and device policy.
- **User-facing:** Transparent; users denied with client-visible auth failure; admins see auth decision logs/denials.
- **Backend:** Core POSTs `{addr, auth, tx}` to local adapter; adapter authenticates request (per-instance secret + TLS), calls Control Plane decision endpoint with short timeout, constant-time credential verification, fail-closed on unknown/expired/over-quota; returns `{ok, id}`; caches signed policy snapshot for offline decisions.
- **Permissions:** service-to-service identity; admin reads `instance:read`, `audit:read`.
- **Dependencies:** AUTH-01/03/04/06, local adapter, secrets.
- **Required data:** `User`, `UserCredential`, `TrafficQuota`, `AuthenticationPolicy`, cached policy snapshot.
- **APIs:** core-facing `POST /internal/v1/auth` (adapter/CP, mTLS/local socket); admin `GET /instances/{id}/auth-decisions`.
- **Standalone / Centralized:** standalone adapter→CP local; centralized adapter→CP over mTLS with retry/circuit breaker and local cache.
- **Failure / security:** no non-constant-time compare (`ANY-02`); no 5 s sleep DoS (`BLZ-06`); ignore body-supplied `addr` for rate-limit keying (`#2 §4 item 4`); enforce active/expiry/quota (`FL-06`); fail-closed for new auth if cache unavailable/expired; do not log raw passwords.
- **Acceptance:** disabled/expired/over-quota users denied at auth and kicked; replay/forged callback rejected; CP outage uses last signed cache within TTL then denies new sessions while existing sessions continue; latency under load bounded.
- **Priority:** P0 (Core).

### AUTH-03 — User management CRUD and subscription identity
- **Description:** Manage client users, credentials, status, notes, tags, expiry, access profiles and stable subscription identity.
- **User-facing:** Searchable user list, create/edit/disable/delete, reset credentials, copy subscription link, bulk actions, import/export (no secrets in plain export).
- **Backend:** Validate uniqueness per tenant; generate high-entropy credentials (or accept operator value with strength policy); store proxy secrets encrypted; hash/encrypt appropriately; emit audit events; cascade subscription revocation.
- **Permissions:** `user:read`, `user:write`, `user:delete`.
- **Dependencies:** DB, audit, AUTH-04/06.
- **Required data:** `User`, `UserCredential`, `AccessProfile`, `Subscription`, `AuditEvent`.
- **APIs:** `/users` CRUD, `POST /users/{id}/credentials/rotate`, `POST /users/{id}/disable|enable`.
- **Standalone / Centralized:** same; centralized may scope users to servers/instances via access profiles; subscription identity stable across nodes.
- **Failure / security:** credentials never returned after creation except explicit reveal (audited) or via authenticated subscription; no deterministic password derivation from master key (`#2 §4 item 1`); no plaintext credential export (`#4 §4 item 2`).
- **Acceptance:** disabled user loses access on next auth and active sessions kicked; deleted user's subscription/token invalid; pagination/filtering works; all mutations audited.
- **Priority:** P0 (Core).

### AUTH-04 — Quota and expiry enforcement
- **Description:** Per-user (and optional plan/profile) traffic quotas, reset windows and expiry dates enforced at auth and by periodic sweep.
- **User-facing:** Set quota (bytes or GB), reset period, expiry; user sees usage vs quota; admin sees alerts before exhaustion.
- **Backend:** Compute used bytes from durable accounting; decision at auth checks remaining quota/expiry; scheduler sweeps and disables/kicks; local cache carries policy to agents; handle timezone in UTC.
- **Permissions:** `user:write`, `quota:write`.
- **Dependencies:** AUTH-02/06/07, PANEL-15, jobs.
- **Required data:** `TrafficQuota`, `TrafficUsage`, `User`, `OperationTask`.
- **APIs:** `PUT /users/{id}/quota`, `GET /users/{id}/usage`, `POST /users/{id}/reset-usage`.
- **Standalone / Centralized:** local scheduler / CP scheduler dispatches disable/kick to relevant agents; cache propagates.
- **Failure / security:** overuse bounded by poll interval; no reliance on non-idempotent `clear=true`; quota checks fail closed; timezone/clock skew handling; audit quota overrides.
- **Acceptance:** user denied when expired/over quota within documented polling bound; reset rolls over correctly at boundary; offline node enforces cached quota until cache TTL; no double counting after reconnect.
- **Priority:** P0 (Core).

### AUTH-05 — Device limits (IP-based, online-count, HWID)
- **Description:** Limit concurrent devices by distinct IPs, online count, or optional client-supplied HWID.
- **User-facing:** Set max devices/IP limit; view active devices; admin can clear device records.
- **Backend:** Maintain device/session records keyed by user + address/identifier; enforce at auth and kick; HWID accepted only from trusted headers/clients (no core native support).
- **Permissions:** `user:write`, `user:read`.
- **Dependencies:** AUTH-02/07, `/online` and session tracking.
- **Required data:** `ClientDevice`, `AuthenticationPolicy`, `TrafficUsage`? (session records).
- **APIs:** `GET /users/{id}/devices`, `DELETE /users/{id}/devices/{deviceId}`, policy endpoints.
- **Standalone / Centralized:** same; CP aggregates device sessions from agents; cache supports offline limits.
- **Failure / security:** `/online` is racy (`#4`); do not trust body `addr` for limits (`#2 §4 item 4`); HWID is privacy-sensitive and spoofable — optional, explicit consent, hashed, no fingerprinting; NAT sharing can cause false positives.
- **Acceptance:** IP/online limits tested with concurrent connections; offline enforcement within cache policy; HWID disabled by default; clearing devices takes effect.
- **Priority:** P2 (Advanced; IP/online sub-capability used at P1 for abuse control).

### AUTH-06 — Traffic accounting and enforcement
- **Description:** Durable per-user tx/rx accounting from core counters, with offline buffering and exactly-once-style reconciliation.
- **User-facing:** Usage dashboard by user/instance/server/time; export; quota progress.
- **Backend:** Agent polls core `GET /traffic` **without clearing** frequently (default 5 s, min 1 s); treats values as cumulative counters; detects reset/decrease (core restart) and persists baseline; computes deltas; writes local WAL buffer with monotonic sequence; ships batches with unique event IDs to CP; CP applies transactionally with dedupe; if `/traffic` unavailable, records gap and alerts. `clear=true` not used for billing.
- **Permissions:** `usage:read`, `user:read`; internal agent identity for ingestion.
- **Dependencies:** CORE-01 stats API, local loopback binding, Agent buffer, DB.
- **Required data:** `TrafficUsage` (raw/aggregates), `User`, `HysteriaInstance`, `ServerAgent` checkpoint.
- **APIs:** `GET /usage`, `GET /users/{id}/usage`, agent `PUT /agent/v1/usage`.
- **Standalone / Centralized:** local adapter/agent writes to SQLite / remote agent buffers and ships over mTLS; CP aggregates.
- **Failure / security:** stats API bound to loopback with per-instance random secret and constant-time check; never expose `:9999` (`#2 §4 item 8`, `#5 §4 item 4`, `GEO-01`, `HIH-03`); no `/dump/streams` exposure; dedupe prevents double charge; bounded buffer with oldest-gap alert; clock skew ignored for delta math.
- **Acceptance:** simulated core restart resets baseline without negative/duplicate usage; CP/agent disconnect buffers and reconciles exactly once; poll cadence configurable; stats port unreachable externally; loss window documented and bounded by poll interval only.
- **Priority:** P0 (Core).

### AUTH-07 — Kick, online state and live sessions
- **Description:** Show online users/sessions and disconnect selected user/session via core stats API.
- **User-facing:** Live session table (user, address, instance, duration, traffic), kick button, auto-kick on quota/expiry.
- **Backend:** Agent polls `/online` and `/dump/streams` only on loopback; maps auth IDs to users; calls `/kick`; for quota, auth denial plus kick; session events stored.
- **Permissions:** `session:read`, `session:kick`.
- **Dependencies:** AUTH-02/06, core stats API.
- **Required data:** session state (derived/cache), `AuditEvent`.
- **APIs:** `GET /instances/{id}/sessions`, `POST /instances/{id}/sessions/{sessionId}/kick`, `POST /users/{id}/kick`.
- **Standalone / Centralized:** local agent / remote agent executes kick; CP aggregates sessions.
- **Failure / security:** `/dump/streams` leaks client addresses/auth ids — loopback + secret only (`#1 extras/trafficlogger/http.go`); kick is best-effort with verification retry; no unauthenticated kick endpoint.
- **Acceptance:** kick terminates active connection within one poll cycle; disabled/over-quota user auto-kicked; session table does not expose secrets; audit records actor/target.
- **Priority:** P0 (Core).

## C. Management platform

### PANEL-01 — Multi-node architecture and provisioning
- **Description:** Control Plane manages many servers, locations/tags and multiple instances per server, with per-server desired state and history.
- **User-facing:** Server list/map by location/tag, health, capacity, instance count; add server wizard generating enrollment token; server detail with operations/audit.
- **Backend:** CRUD servers; issue one-time enrollment tokens; track desired-state generation per server; schedule operations to agents; enforce tenant isolation; compute health from heartbeats; support decommission with credential revocation.
- **Permissions:** `server:read`, `server:write`, `server:delete`, `enrollment:create`.
- **Dependencies:** PANEL-02, data model, operations engine, RBAC.
- **Required data:** `Server`, `ServerAgent`, `ServerCredential`, `HysteriaInstance`, `OperationTask`, `AuditEvent`.
- **APIs:** `/servers` CRUD, `POST /servers/{id}/enrollment-tokens`, `POST /servers/{id}/actions/decommission`, `GET /servers/{id}/health`.
- **Standalone / Centralized:** standalone creates one implicit local server (no enrollment token exposed); centralized full multi-server.
- **Failure / security:** enrollment tokens single-use, short TTL, hashed at rest; no shared static node token (`BLZ-04`, `FL-05`, `ANY-04`); server deletion requires typed confirmation and handles agent cert revocation; no cross-tenant access.
- **Acceptance:** adding a server via token results in mTLS identity and healthy heartbeat; multi-instance per server works; revoked server cannot reconnect; tenant isolation tests pass.
- **Priority:** P1 (Core).

### PANEL-02 — Node agent, remote transport and heartbeat
- **Description:** Agent runs on each server, enrolls with mTLS, maintains outbound command channel, reports health/usage, executes typed operations and operates offline.
- **User-facing:** Agent status (online/offline/degraded, last seen, version, capabilities), reconnect state, upgrade action.
- **Backend:** Enrollment (`POST /agent/v1/enroll` with one-time token), mTLS cert issuance/rotation, heartbeat, long-poll command channel, desired-state fetch, operation ack/result, local cache/WAL, backoff with jitter, clock-skew handling, replay protection.
- **Permissions:** machine identity only; admins read `server:read`, operate `server:write`.
- **Dependencies:** agent protocol (`agent-protocol.md`), PKI, operations engine.
- **Required data:** `ServerAgent`, `ServerCredential`, `OperationTask`, local desired-state/usage cache.
- **APIs:** `/agent/v1/enroll`, `/agent/v1/heartbeat`, `/agent/v1/channel/poll`, `/agent/v1/desired-state`, `/agent/v1/operations/{id}/result`, `/agent/v1/usage`.
- **Standalone / Centralized:** standalone uses same protocol over local Unix socket with built-in local identity; centralized over mTLS HTTPS long-poll (outbound).
- **Failure / security:** no inbound agent port; no SSH required; host-key/identity pinned via certificate; auto-reinstall/SSH to nodes explicitly excluded (`ANY-03`, `FL-04`); token replay prevented by single-use + nonce; offline queues bounded; agent cannot request arbitrary commands.
- **Acceptance:** agent behind NAT connects and executes operations; disconnect/reconnect resumes idempotently; revoked cert rejected; offline node serves traffic; message replay rejected; heartbeat carries no secrets.
- **Priority:** P1 (Core).

### PANEL-03 — Admin authentication and sessions
- **Description:** Secure administrator authentication with Argon2id, server-side sessions, secure cookies, CSRF, lockout/rate limiting, optional TOTP.
- **User-facing:** Login/logout, active sessions page (device/IP/last seen), revoke session, password change, TOTP setup with recovery codes.
- **Backend:** Verify Argon2id hash constant-time; opaque random session token stored hashed; rotate session ID at login/privilege change; idle/absolute timeouts; SameSite/HttpOnly/Secure cookies; CSRF token; per-account+IP throttling; audit login events.
- **Permissions:** public login; authenticated self-service; `admin:read` for session list of others.
- **Dependencies:** PANEL-04, secrets, audit, rate limiter.
- **Required data:** `Administrator`, `AdminSession`, `Role`/binding, `AuditEvent`.
- **APIs:** `POST /auth/login`, `POST /auth/logout`, `GET /auth/me`, `GET/DELETE /auth/sessions`, `POST /auth/totp/*`.
- **Standalone / Centralized:** identical.
- **Failure / security:** no default credentials — bootstrap generates random one-time admin password or requires CLI init (`#4`, `SUI-01`, `GEO-01`, `ZP-04`, `MSH-01`); no unsalted SHA-256/SHA-224 (`BLZ-01`, `#4`); no user enumeration; login errors generic; CSRF on all cookie-authenticated mutations.
- **Acceptance:** session cookie flags verified; fixation/CSRF tests pass; lockout/rate limit works without account-DoS; password change revokes other sessions; TOTP replay rejected.
- **Priority:** P0 (Core).

### PANEL-04 — Admin RBAC, 2FA, API keys and token scopes
- **Description:** Role-based authorization enforced in the application layer; optional TOTP; scoped, rotatable, hashed API keys.
- **User-facing:** Admin/role management, permission matrix, TOTP, API key list/create (secret shown once)/rotate/revoke with scopes and expiry.
- **Backend:** Roles with immutable permission sets; tenant-scoped bindings; authorization middleware and service-layer checks; API keys stored as prefix + keyed hash (HMAC-SHA-256 with server pepper) for high-entropy keys, shown once; scopes subset of caller; last-used metadata; TOTP secret encrypted, replay counter.
- **Permissions:** `admin:write`, `role:write`, `apikey:write`.
- **Dependencies:** PANEL-03, audit.
- **Required data:** `Administrator`, `Role`, `Permission`, `RoleBinding`, `ApiKey`, `AdminSession`.
- **APIs:** `/admins`, `/roles`, `/permissions`, `/api-keys`, `/auth/totp/*`.
- **Standalone / Centralized:** same; centralized adds tenant-scoped roles.
- **Failure / security:** never store API keys plaintext (`SUI-02`); constant-time verification (`BLZ-04`, `ANY-02`); no wildcard full-admin keys by default; scoped keys cannot exceed owner's permissions; TOTP secret encrypted, rate-limited attempts after password verification (`ANY-01` pattern forbidden).
- **Acceptance:** every endpoint tested for missing/insufficient scope; revoked key fails immediately; API key plaintext appears only once; privilege escalation tests fail; TOTP brute force blocked.
- **Priority:** P1 (Core; P0 subset: owner/operator/viewer roles + service-layer enforcement).

### PANEL-05 — Web panel / UI
- **Description:** Embedded SPA for operators: dashboard, servers, instances, config editor, users, subscriptions, certificates, backups, operations, monitoring, alerts, audit, settings.
- **User-facing:** Responsive accessible UI, clear validation errors, diff before apply, dangerous-action confirmations with typed names, empty/loading/error states, light/dark, optional RTL-ready layout.
- **Backend:** Serves static embedded assets with strict CSP, cache headers; all data via `/api/v1`; no secrets embedded in HTML/JS; session via cookie/CSRF.
- **Permissions:** UI reflects, but never replaces, backend authorization.
- **Dependencies:** API spec, PANEL-03/04.
- **Required data:** all domain read models; UI preferences per admin.
- **APIs:** `/api/v1/*`; static `/`.
- **Standalone / Centralized:** same build; feature flags by installation profile/role; centralized adds multi-server views.
- **Failure / security:** no mutating GET links (`BLZ-02`, `FL-13`); no `innerHTML` on untrusted content; CSP `default-src 'self'`; CSRF header; no credentials in localStorage (`ZP-03`); accessible labels.
- **Acceptance:** every P0/P1 workflow possible without CLI/file editing; CSP/security headers pass checks; UI cannot bypass permissions when API calls are replayed; Playwright e2e covers critical flows.
- **Priority:** P0 (Core).

### PANEL-06 — Subscription generation and delivery
- **Description:** Per-user subscription URLs with rotatable high-entropy tokens, multiple formats (Hysteria URI, Clash/Mihomo, sing-box JSON), correct headers and caching.
- **User-facing:** Copy link, QR, choose format, rotate token, set expiry, view last fetch; end-user fetch works in supported clients.
- **Backend:** Token = random ≥256-bit, stored hashed (lookup by prefix) or encrypted lookup; resolve user/profile/instances; refuse disabled/expired/over-quota? — serve config if user active; check expiry/status; render formats; ETag/If-None-Match; rate limit; audit fetch metadata (no full token).
- **Permissions:** admin `subscription:read/write`; public endpoint authenticated by token only.
- **Dependencies:** AUTH-03/04, CORE-03/15/16.
- **Required data:** `Subscription`, `User`, `AccessProfile`, `SubscriptionFormat`.
- **APIs:** `GET/POST /subscriptions`, `POST /subscriptions/{id}/rotate`, public `GET /sub/v1/{token}` and `/{format}`.
- **Standalone / Centralized:** same renderer; centralized merges instances per profile/location and enforces tenant scoping.
- **Failure / security:** token never equals password (`BLZ-05`); checked active/expiry (`#4` bug); no token in query logs/Referer (use path token, `Referrer-Policy: no-referrer`); sanitize `profile-title`/headers (`ANY` header injection risk); rate limit and constant-time token compare; no cache poisoning.
- **Acceptance:** disabled/expired user subscription returns 403/404 with no config; rotated token invalidates old; formats parse in fixture clients; headers contain no unsanitized input; ETag works.
- **Priority:** P0 (Core).

### PANEL-07 — Subscriber self-service dashboard
- **Description:** Optional end-user page showing usage, quota, expiry, devices and subscription link with limited self-service (e.g. rotate subscription token/revoke device if enabled).
- **User-facing:** Token-scoped page or OIDC-style magic link; shows status and usage; no admin data.
- **Backend:** Scope token to one user; read-only usage/quota; optional actions gated by policy; separate rate limit/session; no access to admin APIs.
- **Permissions:** end-user scoped access only.
- **Dependencies:** PANEL-06, AUTH-06/07, AUTH-05.
- **Required data:** `User`, `Subscription`, `TrafficQuota`, `TrafficUsage`, `ClientDevice`.
- **APIs:** `/portal/v1/*` authenticated by portal token (distinct from subscription token).
- **Standalone / Centralized:** same.
- **Failure / security:** token scope isolation is critical; no enumeration; CSRF for actions; privacy; do not expose server addresses beyond necessary client config.
- **Acceptance:** portal token cannot call admin APIs; users see only their own usage; disabled user loses portal access; actions audited.
- **Priority:** P2 (Advanced).

### PANEL-08 — Multi-protocol support beyond Hysteria 2
- **Description:** Optional plugin/adapter boundary for non-Hysteria engines; not part of baseline.
- **User-facing:** Only appears if an adapter is installed; otherwise feature absent.
- **Backend:** Would require engine adapter interface, separate config/lifecycle, explicit licence review, separate privilege profile.
- **Permissions:** `plugin:admin` (future).
- **Dependencies:** plugin architecture, licence review.
- **Required data:** future `EngineAdapter`.
- **APIs:** none in v1.
- **Standalone / Centralized:** same future mechanism.
- **Failure / security:** Phase 2 bolt-ons show `eval`, `allow *`, closed-source binaries, over-privilege (`ANY-05/06`, `ZP-05`, `EVO-04`); never ship in core; no GPL/sing-box linking without legal decision.
- **Acceptance:** excluded from MCPR; no hooks in v1 that increase attack surface; any future adapter passes independent security/licence review.
- **Priority:** P3 (Future extension; excluded from baseline).

### PANEL-09 — Database schema and migrations
- **Description:** Versioned relational schema with forward migrations, pre-migration backup, dual-dialect support (SQLite/PostgreSQL) and retention jobs.
- **User-facing:** Migration status/version in settings; failure surfaces actionable error; no manual SQL required.
- **Backend:** Migration runner embedded; advisory lock/single-runner; checksummed migration files; transactional where supported; backup before migrate; fail-fast and restore instructions; seed built-in roles/permissions.
- **Permissions:** migrations run by process; admin sees `settings:read`.
- **Dependencies:** data model, PANEL-11.
- **Required data:** all entities, `schema_migrations`, `Backup`.
- **APIs:** `GET /system/info` (schema version); migrations are CLI/service-internal.
- **Standalone / Centralized:** SQLite WAL / PostgreSQL; same logical schema and migration tests on both.
- **Failure / security:** no auto-destructive migrations; no `DROP` without explicit confirmation; least-privilege DB role; backups contain secrets → encrypted; never expose DB port publicly.
- **Acceptance:** fresh install and upgrade from every supported prior version tested; migration failure leaves DB recoverable; dual-dialect CI passes; retention jobs run.
- **Priority:** P0 (Core).

### PANEL-10 — Panel TLS / ACME
- **Description:** Mandatory TLS for admin UI/API; ACME or operator-provided certificate; strong headers; secure redirect.
- **User-facing:** TLS status, certificate expiry, DNS/HTTP challenge setup, force HTTPS; blocks plaintext remote access.
- **Backend:** TLS config (min 1.2, prefer 1.3), HSTS after validation, secure headers; certificate hot reload; bind loopback/private behind reverse proxy or public TLS; redirect HTTP→HTTPS; no admin over plain HTTP except local bootstrap on loopback/unix socket.
- **Permissions:** `settings:write`.
- **Dependencies:** CORE-12 certificate service, domains.
- **Required data:** `Certificate` for panel domain, `Domain`.
- **APIs:** `GET/PUT /settings/tls`, `POST /settings/tls/acme`.
- **Standalone / Centralized:** same; standalone local ACME/self-signed bootstrap with explicit trust step; centralized shared cert service.
- **Failure / security:** never bind plain HTTP to `0.0.0.0` (`GEO-02`); no HTTP Basic by default; HSTS only on HTTPS; keep private key 0600; ACME account key protected.
- **Acceptance:** HTTP request to public listener redirects; TLS scan meets configured suite; expired cert alerts; plaintext admin disabled unless explicit loopback dev flag.
- **Priority:** P0 (Core; ACME automation P1).

### PANEL-11 — Backup and restore
- **Description:** Encrypted, integrity-checked backups of DB, configuration, certificates and platform metadata; restoration previewed and transactional.
- **User-facing:** Create local/remote backup, download encrypted archive, restore wizard with impact preview and recovery key prompt; backup history/verification.
- **Backend:** Quiesce/consistent snapshot; manifest with schema version, versions, SHA-256 per file; encrypt AES-256-GCM with key derived from recovery key using Argon2id; sign/hmac manifest; store locally/remote; restore validates schema/signature, stages, backs up current state, applies transactionally, verifies health, rolls back on failure.
- **Permissions:** `backup:read`, `backup:create`, `backup:restore`, `backup:delete`.
- **Dependencies:** PANEL-09, secrets, Agent storage, jobs.
- **Required data:** `Backup`, `RestoreOperation`, `OperationTask`, `AuditEvent`.
- **APIs:** `/backups`, `POST /backups/{id}/verify`, `POST /backups/{id}/restore`, `/restore-operations`.
- **Standalone / Centralized:** standalone local + optional S3-compatible; centralized orchestrates remote Agent backups; CP DB backup separate.
- **Failure / security:** backups encrypted (no plaintext DB/tar — `BLZ-08`, `FL-14`, `#2 §4 item 12`); no blind `--drop`/`DROP SCHEMA`; reject path traversal in archives; recovery key never stored with backup; test restore regularly.
- **Acceptance:** restore on clean host reproduces instances/users/certs; corrupted/tampered archive rejected; failed restore leaves original state; no plaintext secrets in backup files/logs.
- **Priority:** P1 (Core).

### PANEL-12 — Updates, rollback and migrations
- **Description:** Platform and core update lifecycle: plan, signed artifact verification, staged apply, migrations, health check, rollback, maintenance windows and coordinated waves.
- **User-facing:** Update center with current/target versions, changelog, preflight checks, wave selection for centralized, live operation progress.
- **Backend:** Reuse CORE-17 verifier; preflight (disk, DB, version path); drain/pause operations; backup; apply; run migrations; restart; smoke; rollback to snapshot on failure; never auto-downgrade security floor without break-glass.
- **Permissions:** `update:read`, `update:apply`.
- **Dependencies:** CORE-17, PANEL-09/11, OPS-02, operations engine.
- **Required data:** `HysteriaCoreVersion`, `OperationTask`, `Backup`.
- **APIs:** `/updates`, `/updates/plan`, `/updates/apply`.
- **Standalone / Centralized:** local apply / coordinated per-server wave with canary and health gate.
- **Failure / security:** signed manifests only, no remote shell scripts; rollback verified; migrations forward-only with backups; update server cannot be tricked into installing arbitrary URL.
- **Acceptance:** failed update auto-rolls back DB/binary/config; wave halts on canary failure; audit records artifact hashes/approver.
- **Priority:** P1 (Core).

### PANEL-13 — Telegram integration
- **Description:** Optional notification channel and admin commands? — notifications only; no auth via Telegram.
- **User-facing:** Configure bot token/chat ID, choose event categories, test message, enable/disable.
- **Backend:** Outbound HTTPS Bot API calls with timeout/retry; template rendering without secrets; token stored encrypted; per-channel rate limit.
- **Permissions:** `notification:write`.
- **Dependencies:** notification channels, outbound egress policy.
- **Required data:** `NotificationChannel`.
- **APIs:** `/notification-channels` (type=telegram), `POST /notification-channels/{id}/test`.
- **Standalone / Centralized:** same.
- **Failure / security:** no Telegram login/2FA (`ANY-01`, `FL-01`); no secrets in messages; validate chat ID; avoid SSRF via configurable base URL (fixed Telegram API endpoint); bot token redacted.
- **Acceptance:** test message delivered; failures retried/recorded; disabled token never sent; no auth path depends on Telegram.
- **Priority:** P3 (Optional integration).

### PANEL-14 — Webhooks and notifications
- **Description:** Event bus to notification channels with alert rules, dedupe, retry, templates and signed webhooks.
- **User-facing:** Manage channels (in-app, webhook, email), alert rules/thresholds, silence, history.
- **Backend:** Evaluate rules on metrics/events; dedupe by fingerprint; deliver with bounded retry/backoff; webhook HMAC-SHA256 signature + timestamp + event ID; SSRF protections; dead-letter/records.
- **Permissions:** `alert:read/write`, `notification:read/write`.
- **Dependencies:** PANEL-15 jobs, OPS-04 metrics, SSRF policy.
- **Required data:** `Alert`, `NotificationChannel`, delivery log, `ScheduledJob`.
- **APIs:** `/alerts`, `/alert-rules`, `/notification-channels`, `POST /notifications/test`.
- **Standalone / Centralized:** same; centralized evaluates globally and per-server.
- **Failure / security:** webhook URLs must not target private/link-local/metadata ranges unless explicitly allowlisted; re-resolve DNS at send time; no secret/URL credentials in logs; HMAC verified by receiver (documented); retries idempotent via event ID.
- **Acceptance:** SSRF test suite blocks metadata/private targets; duplicate alerts suppressed; failed deliveries retried then dead-lettered; webhook signature verifies.
- **Priority:** P2 (Advanced; minimal in-app + one channel P1 under OPS-04).

### PANEL-15 — Scheduled jobs
- **Description:** Durable scheduler for expiry/quota sweeps, renewals, backups, health checks, retention, updates and alert evaluation.
- **User-facing:** Job list with last run/next run/status, enable/disable, manual run, history.
- **Backend:** DB-backed job definitions and runs; lease-based single execution; cron/timezone (UTC); jitter; timeouts; retry/backoff; missed-run handling; idempotent handlers; audit.
- **Permissions:** `job:read`, `job:write`.
- **Dependencies:** PANEL-09, operations engine.
- **Required data:** `ScheduledJob`, job runs, `AuditEvent`.
- **APIs:** `/jobs`, `POST /jobs/{id}/run`, `GET /jobs/{id}/runs`.
- **Standalone / Centralized:** SQLite / PostgreSQL; centralized runs one leader or lease per job.
- **Failure / security:** no shell jobs/user-supplied commands; bounded concurrency; handlers must be idempotent; clock drift alert; avoid thundering herd with jitter.
- **Acceptance:** job runs exactly once per lease despite worker crash/retry; missed schedule fires per policy; quota/expiry sweeps demonstrated; manual run audited.
- **Priority:** P1 (Core; built-in sweeps P0 logic).

### PANEL-16 — Automation API / MCP / OpenAPI / declarative deploy
- **Description:** Complete REST API with OpenAPI schema, scoped API keys, idempotency, and future MCP/declarative plan-apply automation.
- **User-facing:** API docs/download OpenAPI; API key management; CLI uses same API; future `h2mp apply -f` plan/apply.
- **Backend:** OpenAPI generated/checked from source; `/api/v1` versioned; cursor pagination; Idempotency-Key store; If-Match concurrency; consistent problem-details errors; scoped auth; rate limiting; MCP server (P3) wraps same application services, never bypasses authz.
- **Permissions:** per-scope API key permissions; `apikey:write`.
- **Dependencies:** every domain API, PANEL-04.
- **Required data:** `ApiKey`, `IdempotencyKey` (or cache/store), `OperationTask`, `AuditEvent`.
- **APIs:** `/api/v1/*`, `/openapi.json`; future `/mcp`.
- **Standalone / Centralized:** same schema; centralized identical endpoints with tenant scope.
- **Failure / security:** no hidden admin endpoints; OpenAPI contract tests; API keys never query-string; SSRF-safe import/declarative URLs; MCP tool calls fully authorized/audited.
- **Acceptance:** OpenAPI validates and contract tests pass; same operation via UI/CLI/API produces identical audit/task records; idempotent replay returns same result; MCP disabled by default.
- **Priority:** P1 (Core; MCP/declarative P3).

### PANEL-17 — Internationalization
- **Description:** UI/CLI message catalogues with locale detection, pluralization, date/number formats and RTL layout readiness.
- **User-facing:** Language selector per admin; translated UI/errors; RTL support for RTL locales if shipped.
- **Backend:** Message IDs, no concatenated sentences, API errors carry stable code + localizable params; catalogues validated in CI.
- **Permissions:** user preference.
- **Dependencies:** PANEL-05, CLI.
- **Required data:** locale preference on `Administrator` (and portal user optional).
- **APIs:** `GET /meta/locales`, admin `PATCH /auth/me` preferences.
- **Standalone / Centralized:** same.
- **Failure / security:** no untrusted HTML in translations; fallback to English; catalogs bundled at build (no runtime download).
- **Acceptance:** pseudo-locale and key-completeness check in CI; no hard-coded UI strings in critical flows; RTL smoke test if locale enabled.
- **Priority:** P2 (Advanced).

### PANEL-18 — Migration/compatibility (Marzban and other panels)
- **Description:** Optional import from other panels' databases/exports into H2MP users/subscriptions.
- **User-facing:** Import wizard mapping users/expiry/quota, preview, conflict handling, rollback.
- **Backend:** Offline import only; explicit field mapping; never execute imported content; generate new credentials if old scheme unsupported; dry-run report; transactional apply.
- **Permissions:** `migration:run`.
- **Dependencies:** PANEL-09, AUTH-03.
- **Required data:** import job record, audit.
- **APIs:** `POST /migrations/import/preview|apply`.
- **Standalone / Centralized:** same.
- **Failure / security:** imported data is untrusted (SQL/shell/YAML injection, hashes); no live DB connection to foreign panel by default; no password hash reuse across formats; rollback snapshot.
- **Acceptance:** preview reports counts/conflicts; apply is transactional; malicious field values are stored inert/escaped; rollback works.
- **Priority:** P3 (Future extension; optional).

## D. Operations and deployment

### OPS-01 — Installers and bootstrap
- **Description:** Signed, reproducible install/upgrade for standalone and Agent; dependency checks; secure admin bootstrap; no `curl | bash` as root.
- **User-facing:** Documented one-command install from signed release with checksum verification; offline bundle option; clear output.
- **Backend:** Bootstrap script (or package) verifies signature/checksum, creates service users/dirs, installs binaries (mode 0755, root-owned), systemd units hardened, generates config with random secrets, initializes DB, prints one-time admin bootstrap secret over local terminal only.
- **Permissions:** root (human operator) at install only.
- **Dependencies:** signed release pipeline, OPS-02/07, PKI.
- **Required data:** `Installation`, `Administrator` bootstrap, `Server` local record.
- **APIs:** none during install; optional CLI `h2mp init`.
- **Standalone / Centralized:** standalone installs CP+agent+helper; centralized installs CP (postgres) and separately Agent-only package/token.
- **Failure / security:** verify every downloaded artifact; no `--no-check-certificate`, no `bash <(curl ...)` (`HIH-01`, `EVO-03`, `FLM-02`, `MSH-03`); refuse non-root only where appropriate; idempotent re-run; preserve existing data.
- **Acceptance:** tampered installer/binary rejected; fresh+upgrade+rollback tested on supported distros in CI/VM; no secret printed to logs (only tty); install leaves no world-readable secret.
- **Priority:** P0 (Core).

### OPS-02 — Service supervision (systemd / OpenRC / custom init)
- **Description:** Supervise platform, helper, agent and each Hysteria instance as independent services with restart policies, hardening and logs.
- **User-facing:** Show systemd unit states; start/stop/restart via UI/CLI; operation logs.
- **Backend:** Generate systemd units for Hysteria instances (`User=hysteria`, `NoNewPrivileges`, `ProtectSystem`, `PrivateTmp`, `CapabilityBoundingSet` minimal), CP/agent/helper units; core runs independently of CP/agent; restart limits; journald integration.
- **Permissions:** `instance:operate`, `server:write`/helper.
- **Dependencies:** OPS-01, privileged helper.
- **Required data:** `HysteriaInstance` unit name, `OperationTask`.
- **APIs:** instance actions; diagnostics endpoints.
- **Standalone / Centralized:** same units; Agent calls helper via typed RPC.
- **Failure / security:** no root panel (`BLZ-03`); no `nohup`/cron supervision (`HIH-04`); no `User=root` core unit; unit files root-owned, not editable via web; restart does not expose secrets in process args (`BLZ-05`).
- **Acceptance:** kill/restart recovery works; core keeps serving when CP/agent stopped; unit hardening lint passes; no instance runs as root if unprivileged binding possible (port <1024 handled via capability or redirect).
- **Priority:** P0 (Core).

### OPS-03 — Firewall and network automation
- **Description:** Safe, typed firewall management for listeners, port hopping, masquerade, probes and egress; dedicated nftables table; dry-run/diff/rollback.
- **User-facing:** View effective rules owned by H2MP; add port range; apply with diff preview; rollback; never shows unrelated host rules as editable.
- **Backend:** Validate ports/protocols/CIDRs; compile rule model to nftables; apply atomically (`nft -f` with dedicated table `inet h2mp`); snapshot; verify; cleanup only tagged rules; detect backend (nft/iptables) and fail closed if unsupported.
- **Permissions:** `firewall:read/write`.
- **Dependencies:** privileged helper, `PortAllocation`, CORE-07/10.
- **Required data:** `FirewallRule`, `PortAllocation`, `OperationTask`.
- **APIs:** `/firewall-rules`, `/port-allocations`, `POST /firewall-rules/plan|apply`.
- **Standalone / Centralized:** local helper / remote helper via Agent.
- **Failure / security:** no whole-chain flush (`FLM-04`, `EVO-02`), no broad `-D` first-match delete (`NDG-07`), no resolver overwrite (`GEO-06`), no string interpolation/`shell=True`; default deny inbound except explicit listeners/agent outbound; IPv6 parity.
- **Acceptance:** unrelated NAT/Docker rules remain after apply/uninstall; rollback restores snapshot; invalid rules rejected pre-apply; firewall state verified and audited.
- **Priority:** P1 (Core).

### OPS-04 — Monitoring, logs and diagnostics
- **Description:** Metrics (node/instance/traffic/sessions/latency), logs, health checks, alerts and downloadable diagnostic bundles with secret redaction.
- **User-facing:** Dashboards, time-range queries, alert list/ack/silence, log viewer, diagnostics download.
- **Backend:** Agent samples host/instance metrics; CP stores time series/rollups; alert rules evaluated; structured JSON logs with rotation/local retention; diagnostic bundle collects versions, unit status, config redacted, recent logs, network/firewall state, checksums.
- **Permissions:** `monitoring:read`, `alert:write`, `diagnostics:read`.
- **Dependencies:** OPS-02/03, PANEL-14/15, audit.
- **Required data:** `MonitoringMetric`, `Alert`, `NotificationChannel`, `AuditEvent`.
- **APIs:** `/metrics/query`, `/alerts`, `/alerts/{id}/ack`, `GET /instances/{id}/diagnostics`, `/servers/{id}/diagnostics`.
- **Standalone / Centralized:** local storage/remote aggregation.
- **Failure / security:** redact secrets/keys/tokens/URLs; diagnostic bundle encryption optional; log injection prevention (structured fields); no arbitrary file read path (`ANY-07` oracle); bounded retention; no public metrics endpoint without auth.
- **Acceptance:** diagnostics bundle contains no secret values (test with canary secrets); metrics/alerts work when node reconnects; retention deletes old data; log viewer escapes content.
- **Priority:** P1 (Core; audit + health P0).

### OPS-05 — Docker and packaging
- **Description:** Optional container images/packaging for Control Plane and lab deployments; Agents managing host services normally run natively.
- **User-facing:** Published images with version tags/digests, compose example for CP; documentation of limitations.
- **Backend:** Multi-stage reproducible builds, non-root container user, read-only root filesystem, healthcheck; secrets via files/env; no Docker socket mount into CP.
- **Permissions:** deployment operator.
- **Dependencies:** build pipeline, OPS-01.
- **Required data:** `Installation` metadata.
- **APIs:** same API.
- **Standalone / Centralized:** optional CP packaging; host-agent/systemd deployment remains primary for nodes.
- **Failure / security:** no privileged agent container with host PID/root unless explicitly documented lab-only; never mount Docker socket (`#2` updater sidecar risk); image signing/SBOM; pinned base images.
- **Acceptance:** image runs as non-root; read-only FS works with mounted state; SBOM/signing verified; compose smoke test passes.
- **Priority:** P2 (Advanced).

### OPS-06 — Tests, CI and release engineering
- **Description:** Automated unit, integration, contract, e2e, security and upgrade tests plus reproducible releases with SBOM/signing.
- **User-facing:** Release notes, checksums, signatures; no runtime surface.
- **Backend:** CI on every change: lint, unit, race, migration dual-dialect, API contract, frontend, VM integration (install/systemd/nftables/core check), client config validation, e2e, SAST/dependency/secret scans, image scans; release pipeline signs artifacts/manifests.
- **Permissions:** maintainers only.
- **Dependencies:** all milestones; builds on `#9` 221 tests/4 workflows and `#11` client validation/e2e as reference quality.
- **Required data:** CI configs, test fixtures, signed manifests.
- **APIs:** none.
- **Standalone / Centralized:** same artifacts.
- **Failure / security:** tests must not use live prod secrets; supply chain protected (pinned actions, least-privilege tokens); no skipped security tests on release branch.
- **Acceptance:** release blocked on failing tests/scans; coverage targets for authz/accounting; reproducible build verification; signed artifact verification test.
- **Priority:** P0 (Core; foundation from M0).

### OPS-07 — Host hardening and security operations
- **Description:** Secure defaults for host/OS integration: service users, file permissions, systemd sandboxing, secret handling, firewall baseline, audit/logging, recovery.
- **User-facing:** Security posture checklist; warnings for unsafe settings; break-glass documented.
- **Backend:** Creates unprivileged users/groups; 0600 keys/secrets; 0640 configs; `NoNewPrivileges`; seccomp/AppArmor where available; disables core update check; removes world-readable temp files; safe umask; helper verifies ownership.
- **Permissions:** `settings:write` for policy toggles; OS hardening at install.
- **Dependencies:** OPS-01/02/03, privileged helper.
- **Required data:** `Installation` settings, audit.
- **APIs:** `GET /system/security-posture`.
- **Standalone / Centralized:** same.
- **Failure / security:** implement controls mapped from T1–T11 (`security-architecture.md`); never run panel as root; never store secrets in world-readable files (`NDG-01`, `#5 §4 item 5`); no `chmod a+x /root` (`FLM-03`).
- **Acceptance:** posture check detects insecure file modes/services; hardening test suite passes on supported distros; break-glass requires local root + audit.
- **Priority:** P0 (Core).

### OPS-08 — Client config generators in installers
- **Description:** Generate/validate initial client configs during install/CLI bootstrap, consistent with subscription renderer.
- **User-facing:** Installer/CLI prints validated share URI/QR or saves config with explicit path/permissions; never prints private key.
- **Backend:** Calls same renderer as PANEL-06; validates format syntax; writes files mode 0600 if requested; warns if `insecure` would be required (and refuses by default).
- **Permissions:** operator CLI / bootstrap.
- **Dependencies:** CORE-03/15/16, PANEL-06.
- **Required data:** `AccessProfile`, `UserCredential` bootstrap user if created, `HysteriaInstance`.
- **APIs:** CLI `h2mp users share`, `h2mp instances client-config`; same logic via API.
- **Standalone / Centralized:** standalone bootstrap; centralized CLI uses API.
- **Failure / security:** do not embed credentials in world-readable files/logs; no external QR service; pin included; no hard-coded default password (`MSH-01`).
- **Acceptance:** generated configs match subscription output byte-for-byte for same inputs; parse tests pass; file permissions verified.
- **Priority:** P1 (Core).

