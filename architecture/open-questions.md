# Phase 3 — Open Questions and Decision Gates

- These are unresolved items carried into implementation planning. Each has a proposed default so work is not blocked, an owner/decision point (milestone), and a risk if unresolved. None is silently decided where it affects security, licensing or architecture.
- Status of all items: **OPEN** unless marked otherwise.

## 1. Product, licensing and governance

| ID | Question | Proposed default (if no decision) | Decide by | Risk if unresolved |
|---|---|---|---|---|
| OQ-01 | Product/workspace licence for original H2MP code; contribution model; trademark/name clearance ("H2MP")? | Choose an OSI licence compatible with clean-room use of MIT concepts and no GPL copying; rename if trademark conflict. **Phase 4 WP1:** original-code recommendation Apache-2.0 (decision pending); web screening found active "H2MP LTD" (UK) and other H2MP uses — working name only, formal trademark search required; official binary bundles GPL-3.0 sagernet/sing + sing-tun (client TUN path) — legal review required before distribution | M0 | Legal exposure; cannot publish |
| OQ-02 | Supported Linux distribution/version matrix and systemd minimum version (e.g., Debian 12/13, Ubuntu 22.04/24.04, Rocky/Alma 9?); architecture list (amd64/arm64) | Debian 12+, Ubuntu 22.04+, one RHEL-family 9; amd64 + arm64 | M2 | Installer/tests cannot be scoped |
| OQ-03 | Does "Mode A" need multi-admin/multi-tenant at all, or single owner + optional viewers? Baseline data model includes Tenant (default tenant) and admins; multi-tenant UI/quotas in standalone may be hidden | Default tenant with full admin/RBAC model; tenant creation UI only in Mode B unless simple | M1 | Over/under-building tenancy |
| OQ-04 | Multi-tenancy depth in Mode B: multiple tenants per CP with strict isolation vs single-tenant-per-installation managed by separate CPs? Model supports tenants; operational policies (quotas per tenant, domain restrictions, tenant admin capabilities) need product decision | Strict isolation, tenant admins manage own servers/users; installation owner = tenant Owner; no cross-tenant shared core versions edits | M1/M9 | RBAC and billing/reporting scope creep |
| OQ-05 | Is a managed-service "platform operator" role across tenants needed in baseline? Currently excluded (distinct audited capability later) | Not in baseline | M9 | Enterprise/multi-tenant hosting feature gap |

## 2. Hysteria core / protocol specifics (verify against exact source before implementation)

| ID | Question | Proposed default | Decide by | Risk if unresolved |
|---|---|---|---|---|
| OQ-06 | Exact `hysteria check` validation semantics/CLI in pinned core version(s); if no config-check command exists, choose a safe validation mechanism (dry-run parse library match vs start-on-temp-port) | **PARTIALLY RESOLVED (Phase 4 WP2):** pinned core `v2.14.1` has no `hysteria check`; config is validated only at `hysteria server -c` startup (invalid exits rc=1 before binding). Safe pre-apply validation mechanism still open for M3 (platform schema + staged startup gate/rollback interim) | M3 | Broken "validate before apply" promise |
| OQ-07 | Offline snapshot TTL/grace default and quota behavior when CP is unreachable: fail-closed after TTL vs bounded grace; should quota overrun during offline be tolerated and how much? | Fail closed for new sessions after 15 min snapshot TTL; existing sessions continue; quota enforced with local deltas; no unlimited extension. **Phase 4 WP6:** PoC validated this proposed default (TTL 900 s, deadline fail-closed, existing sessions continue, reservation overrun recorded); explicit product/risk acceptance still pending | M4/M9 | Availability vs abuse trade-off; needs explicit product/risk acceptance |
| OQ-08 | Loopback TLS for auth callback: can core be configured to trust a private local CA on supported distros without system-wide trust side effects? | Prefer loopback HTTPS with private CA bundle installed for core; if impossible, loopback-only HTTP + per-instance secret with OS isolation as explicit fallback, never `insecure: true` on non-loopback. **Phase 4 WP2:** core supports `auth.http` with `https`/`insecure`; HTTP loopback callback shape validated; actual private-CA loopback HTTPS trust with `insecure: false` not yet executed — remains open | M4 | If unsupported, adapters/config need redesign; must not regress to `insecure` |
| OQ-09 | Exact Hysteria callback source-address/identity fields available to authd for trustworthy rate limiting and IP limits (verification against core source) | **RESOLVED (Phase 4 WP2):** callback JSON is exactly `{addr, auth, tx}`; `addr` is core-observed peer `h.conn.RemoteAddr()` (not client-supplied); callback fires per QUIC connection; no user-id/credential-version field. authd resolves identity from `auth` and uses observed peer address | M4 | Spoofable rate limits/IP limits |
| OQ-10 | Core stats `/online`, `/kick`, `/traffic` semantics across supported versions (counter reset on restart, clear behavior, `id` mapping) | **PARTIALLY RESOLVED (Phase 4 WP2/WP5/WP6):** `/traffic` in-memory cumulative, resets on restart, `clear=true` destructively clears; `/online` in-memory; `/kick` one-shot stream termination consumed on next traffic log (not a ban); `id` from auth response maps stats key. Restart reset detection validated; multi-version compatibility remains open | M4 | Accounting drift/double charge |
| OQ-11 | When to include CORE-08 Realm, CORE-09 Mimic, CORE-13 ECH, CORE-14 speed test after MCPR; ECH/Mimic need external component/supply-chain decisions | Post-MCPR only after demand and security/licence review | M12 | Scope creep / unsupported features shipped prematurely |
| OQ-12 | Subscription format set and version support (Hysteria URI, Clash/Mihomo, sing-box JSON versions, NekoBox quirks); who validates formats when clients change? | URI + current Clash/Mihomo + current sing-box; fixtures in CI, best-effort for others; document support matrix | M5 | Client incompatibility complaints |

## 3. Security/architecture decision gates

| ID | Question | Proposed default | Decide by | Risk if unresolved |
|---|---|---|---|---|
| OQ-13 | Should `h2mp-authd` be one process for all instances or one per instance? Deployment doc recommends a separate unit; cardinality affects port/cert/resource isolation | One small unit per node serving per-instance loopback listeners; split per instance if isolation/version needs demand | M4 | Availability/coupling or resource overhead |
| OQ-14 | Master-key custody: local 0600 file vs systemd credential vs external secret manager/KMS integration; backup of master key process | Local `master.key` 0600 + documented offline escrow by default; optional systemd credential/secret manager | M2 | Key loss = unrecoverable secrets; key theft = full compromise |
| OQ-15 | Backup recovery-key model: single operator recovery key vs split knowledge / multiple recipients; backup encryption algorithm implementation details (Argon2id params) | Single recovery key shown once + optional split/escrow guidance; AES-256-GCM with per-backup DEK; re-wrap supported. **Phase 4 WP8:** PoC used Argon2id 64 MiB / 2 iterations / 1 lane, per-backup 32-byte DEK, AES-256-GCM + HMAC manifest; final Argon2id parameters and custody/split model still to be decided | M8 | Locked-out backups or weak key handling |
| OQ-16 | Metrics storage/retention at scale; is DB rollups sufficient for target fleet? Threshold to adopt Prometheus remote-write/ClickHouse/partitioning | DB rollups baseline; benchmark in M11; optional export endpoint; no external TSDB bundled | M11 | Performance issues at large fleets |
| OQ-17 | Control Plane high availability: single active CP + warm standby/backups vs multi-replica active-active in MCPR? | Single active CP + PostgreSQL backups/standby runbook for MCPR; design allows later replicas via DB-backed state | M9/M11 | HA expectations gap; architecture must not assume in-memory state |
| OQ-18 | External identity: OIDC/SAML and WebAuthn/passkeys timing | Post-MCPR optional integrations | M12 | Enterprise SSO request unfulfilled at launch |
| OQ-19 | ACME DNS provider initial support set and credential placement (CP-held encrypted creds vs node-held); token least-privilege guidance | Initial: one or two major providers (e.g., Cloudflare, Route53) via CP cert worker encrypted store; never in core config; provider plugin interface | M7 | Implementation scope/credential exposure |
| OQ-20 | Notification channels at MCPR: minimal channel = email or SSRF-protected webhook? SMTP dependency and secret handling | In-app alerts + SSRF-protected generic webhook at P1 minimal; SMTP/email optional; full catalogue P2 | M8 | MCPR alerting gap |
| OQ-21 | Trusted proxy configuration for client IP handling (reverse proxy in front of CP): explicit allowlist vs disabled by default | Disabled by default; explicit trusted proxy CIDRs config; otherwise peer address | M1 | IP spoofing in rate limits/audit |
| OQ-22 | SSH on nodes: product never requires SSH; installer docs may mention operator SSH for initial access. Should H2MP offer optional host firewall rule to close SSH after enrollment? | No SSH management; optional posture warning/recommendation only; never automatically lock out operator without explicit confirmation | M7 | Lockout risk vs security posture |
| OQ-23 | Agent protocol long-poll limits under proxies/load balancers (e.g., 25 s vs 30 s; HTTP/2 vs 1.1 preference) and max concurrent polls per agent | 25 s server hold, cap 1–2 concurrent polls/agent; fallback to short poll on repeated timeouts | M9 | Connection exhaustion / false offline |
| OQ-24 | Certificate lifetime/rotation defaults for agent mTLS certs (7 vs 30 days) and CRL vs DB revocation check cache TTL | 14 days, rotate at 50% lifetime, revocation DB check each request or ≤30 s cache. **Phase 4 WP3:** PoC enforced revocation per request (old cert rejected on new and keep-alive connections; in-flight poll returned 403 in 0.465 s); immediate old-cert revocation on rotation tested; overlap-window and cache-TTL policy still to be decided | M9 | Revocation latency vs DB load |
| OQ-25 | Whether agent private keys should use OS keystore/TPM when present; fallback file 0600 | File 0600 baseline; TPM/keystore optional future | M9 | Key exfiltration risk if file read |

## 4. Operations, packaging and scale

| ID | Question | Proposed default | Decide by | Risk if unresolved |
|---|---|---|---|---|
| OQ-26 | Packaging: signed shell installer only vs `.deb`/`.rpm` packages (and repo hosting) in baseline | Signed portable installer/bundle in M2; distro packages P2/later if demand | M0/M2 | Installer maintenance vs distro integration expectations |
| OQ-27 | Docker packaging for CP: needed at MCPR for evaluation/lab? | P2 optional; never for host agents/helper | M12 | User deployment friction |
| OQ-28 | Capacity/scale targets to benchmark: max servers per CP, instances per node, concurrent users, auth decisions/s, usage events/s, metric samples/s, log volume | Define concrete numeric targets before M11 benchmarking; design targets moderate fleet (tens–hundreds of nodes), single-host users in thousands | M11 | Cannot validate performance claims |
| OQ-29 | Update distribution: self-hosted signed artifact server vs GitHub Releases vs mirrors; offline bundle workflow | Signed release manifest + mirrors allowed; offline verified bundle supported | M0/M8 | Supply-chain/update availability |
| OQ-30 | Retention policies configurable per tenant? Default values in `data-model.md` §5 need product/compliance sign-off (esp. raw usage 30 d, audit 365 d/2 y) | Defaults as documented; installation-level configurable within safe minimums | M1/M8 | Compliance/storage mismatch |
| OQ-31 | Certificate transparency / ECH / Mimic external dependencies and their licence/supply-chain review | Separate review before any P3 work | M12 | Legal/supply-chain surprise |
| OQ-32 | Localisation roadmap: which locales/RTL and who maintains translations | English baseline; community/owner-selected locales post-MCPR | M12 | Unclear i18n investment |

## 5. Resolved-in-Phase 3 items (for traceability)

- Architecture alternative selected: D — Hybrid modular monolith CP + Agent interface (local Unix socket in Mode A, remote mTLS HTTPS long-poll in Mode B).
- Backend/stack: Go single codebase; SQLite WAL + PostgreSQL behind repositories; embedded Vue 3 SPA; no broker/Redis in baseline.
- Privilege model: unprivileged server/agent/authd, typed root helper; authd as separate unit (ADR-008; OQ-13 confirms cardinality).
- Accounting: cumulative `/traffic` polling without `clear=true` with WAL + dedupe (OQ-10 verifies core semantics).
- Exclusions: multi-protocol/sing-box/bolt-ons, reseller/payments, Telegram admin auth/Mini App login, SSH orchestration, root-run panel, `insecure` defaults, closed-source binaries, unpinned scripts — `product-scope.md` §4.3.
- Feature priorities: 21 P0 / 17 P1 (MCPR 38) / 7 P2 / 5 P3; excluded baseline items in `product-scope.md`.
- Local auth adapter separated into `h2mp-authd` unit during deployment analysis.
