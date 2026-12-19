# Phase 3 — Technology Decisions (ADRs)

- Status of every ADR: **Accepted as the Phase 3 baseline** (2026-12-19). Acceptance is an architecture decision only; **no implementation, install, build or benchmark has been performed.** Each ADR can be revisited with recorded evidence (see "Revisit if").
- **Phase 4 validation update (2026-12-19):** validation status for ADR-001..015, architectural modifications and the full change log are recorded in `validation/adr-validation-matrix.md`; validation evidence is under `validation/`. No ADR is silently changed; see that matrix before implementation.
- Format: Context → Decision → Alternatives → Consequences / trade-offs → Evidence / traceability → Revisit trigger.
- See `technology-evaluation.md` for the comparisons behind these decisions and `architecture-alternatives.md` for the overall architecture choice (Hybrid modular monolith + local/remote Agent).

## ADR-001 — Backend language and structure: Go modular monolith

**Context:** Mode A needs a simple native install; Mode B needs an efficient control plane for many outbound agents; both must share business logic. Official Hysteria core is Go (`#1`); Phase 2 Python/Node monoliths showed dependency drift and shell-bridge risk (`#3`, `#6`, `#8`, `#2`).

**Decision:** Implement `h2mp-server` as a **Go modular monolith** using `net/http` with a small router, explicit packages per domain module, repository interfaces, application services, and embedded SPA. No ORM; explicit SQL via `database/sql` and (if adopted in implementation) `sqlc`-generated queries. REST/JSON handlers are thin transport adapters over application services. CLI and Agent share domain/protocol packages but not host-mutation code.

**Alternatives:** TypeScript/NestJS (fast iteration, larger runtime/npm surface); Python/FastAPI (fast CRUD, packaging/pinning/GIL concerns); Rust/Axum (strong safety, slower development, smaller web ecosystem).

**Consequences:** Single static binary, easy cross-compile and systemd sandboxing, strong concurrency for long-poll/heartbeats, one language for CP/CLI/Agent. More boilerplate than TS/Python; team must enforce `context`, error handling, and module boundaries; SPA stays separate Vue build.

**Evidence/traceability:** `technology-evaluation.md` §1; `analysis/architecture-comparison.md` §1–§2; `#1` Go core; `#9` Go binary with 221 tests; `#2` Node stack complexity.

**Revisit if:** the team's validated expertise strongly favors TS/Python and delivery risk outweighs binary/supply-chain benefits, or measured performance requires a different runtime.

## ADR-002 — Persistence: SQLite WAL (Standalone) + PostgreSQL (Centralized) behind repositories

**Context:** Mode A must not require an external DB service; Mode B needs concurrent writers, durable job claiming, and growth. Usage dedupe, quotas, RBAC, audit and task state are relational invariants. Phase 2 mixes Mongo (often no auth in `#3`/`#6`), SQLite (`#4`, `#5`, `#9`) and Postgres (`#7`, `#8`).

**Decision:** Define dialect-neutral repository interfaces and migrations. Mode A uses **SQLite in WAL mode** (single process/worker pool, busy timeout, backup API). Mode B uses **PostgreSQL** (row locks, `FOR UPDATE SKIP LOCKED` for jobs, optional partitioning/RLS as defense-in-depth). All SQL lives in `internal/store` adapters; migrations are versioned, checksummed, tested on both engines. MongoDB and embedded KV stores are not used.

**Alternatives:** PostgreSQL only (heavier standalone); MySQL; MongoDB (weaker multi-row transactional invariants for quota/usage dedupe/leases; SSPL); embedded KV (no relational constraints).

**Consequences:** Same logical model in both modes; dual-dialect CI is mandatory. SQLite limits concurrent writers—acceptable for one host, not shared across nodes. PostgreSQL becomes a mandatory dependency in Mode B and must be installed/backed up/patched. No time-series DB in baseline.

**Evidence/traceability:** `technology-evaluation.md` §3; `data-model.md`; `analysis/dependency-analysis.md` §3 (Mongo/Redis licence/ops exposure); `#5` SQLite WAL positive, `#7` PostgreSQL/Alembic positive.

**Revisit if:** standalone hosts require multi-process concurrent writers beyond a single CP process (would need stronger SQLite serialization or embedded server DB), or centralized scale requires a separate analytics store.

## ADR-003 — Durable operations and jobs: DB-backed engine, no broker

**Context:** Mutations (config apply, restart, cert deploy, firewall, backup/restore, updates) must be idempotent, leased, timed out, retried, rolled back and audited. `#17` demonstrates transactional plan/apply; `#2` needs Redis/queues; `#3`/`#4`/`#5` use in-process loops without durable per-node history.

**Decision:** Implement a DB-backed **Operations Engine** (`operation_tasks`, `agent_assignments`, per-target locking, leases, retry classification, rollback links) and a **ScheduledJob** table in `h2mp-server`. Jobs/tasks survive restarts, are claimed via DB leases (`SKIP LOCKED` on PostgreSQL; atomic UPDATE on SQLite), and are audited. Agents keep a local step journal for crash-safe apply/rollback. No Redis/NATS/Kafka/RabbitMQ in baseline. Task types are a closed compiled enum with parameter schemas.

**Alternatives:** Redis/BullMQ/arq (extra datastore + dual-write consistency, licence changes for Redis); message broker (operational/security cost); in-process timers (lost on restart, no history); OS cron (fragmented, unencrypted jobs).

**Consequences:** Must carefully design visibility timeouts, lease expiry, retry semantics and per-target serialization; DB load grows with task/heartbeat volume; no at-most-once guarantee—at-least-once delivery with idempotent executors. Future extraction behind interface is possible if scale demands.

**Evidence/traceability:** `technology-evaluation.md` §4; `agent-protocol.md` §5; `recommended-architecture.md` §5; `#17 ABX-07`; `#2` cron catalog.

**Revisit if:** measured task/queue throughput saturates the DB or cross-region fan-out requires an event bus; keep external API/agent contracts unchanged.

## ADR-004 — Agent communication: outbound mTLS HTTPS long-poll + Unix socket in Standalone

**Context:** Nodes may be behind NAT/firewalls; CP must not hold SSH credentials; Phase 2 shows host-key/password and shared-token failures (`#2 §4 item 3`, `ANY-03/04`, `FL-04/05`). Commands need near-real-time delivery, reliable retries, and offline behavior.

**Decision:** All management effects go through a single Agent contract. Mode B: Agent dials out over **mTLS HTTPS**, uses heartbeat, **JSON long-poll** command channel (hold ≤30 s) with short-poll fallback, result/usage upload endpoints, one-time enrollment tokens, per-agent short-lived client certs with rotation/revocation, replay protection, optional CP signature over assignments/desired state. Mode A: same `/agent/v1` schema over a **Unix domain socket** with peer-credential identity. No inbound Agent port, no SSH orchestration, no broker.

**Alternatives:** short polling only (simpler but higher command latency); WebSocket/gRPC streams (real-time, more state/connection affinity/proxy issues); SSH push (rejected: credential sprawl/Phase 2 failures); message broker (extra infrastructure); DNS tunneling (rejected).

**Consequences:** Long-lived HTTP requests require connection/worker tuning; proxies may terminate long polls—Agent must handle fallback; at-least-once delivery requires Agent persistence/idempotency. In exchange: minimal firewall footprint, standard debugging, no shared fleet token, clean path to streaming later if needed.

**Evidence/traceability:** `agent-protocol.md` §1–§13; `technology-evaluation.md` §6; `security-architecture.md` §5.

**Revisit if:** measured command volume/latency makes long-poll inefficient, or enterprise proxies block long-lived requests universally; add a versioned streaming mode without changing assignment/result semantics.

## ADR-005 — Frontend: Vue 3 + TypeScript + Vite, embedded static SPA

**Context:** Admin UI is data-heavy (tables, config editor, monitoring, i18n/RTL, CSRF-aware forms). Phase 2 uses Vue (`#4`, `#9`) and React (`#2`, `#5`, `#7`); both are viable. No Node runtime should be required on servers.

**Decision:** Build the SPA with **Vue 3 + TypeScript + Vite + Pinia + Vue Router**, a maintained component library (Naive UI or Element Plus—final selection is an implementation detail after accessibility/security review), `vue-i18n` from the start, and strict CSP-compatible build. Embed assets into `h2mp-server` with content hashes. All data/actions go through `/api/v1`; session via secure cookie + CSRF token (never localStorage); no business authorization logic in the client.

**Alternatives:** React (largest ecosystem; acceptable substitute if team expertise dictates; API contract isolates change); Svelte (smaller ecosystem); server-rendered templates/htmx (simpler but weaker for rich dashboards/i18n).

**Consequences:** Frontend build toolchain/CI needed; dependency scanning for JS bundles; component library security/accessibility must be reviewed. Vue has a smaller talent pool than React; mitigate with TypeScript and modular structure.

**Evidence/traceability:** `technology-evaluation.md` §2; `product-requirements.md` PANEL-05/17; `security-architecture.md` §4.2, §10; `#9` Vue rewrite with tests; `#4` Vue 3.

**Revisit if:** team expertise/accessibility requirements make React or a server-rendered UI materially better; API contract remains unchanged.

## ADR-006 — Authentication: built-in Argon2id, opaque sessions, TOTP, scoped API keys

**Context:** Standalone must work without an external IdP; admin auth/session flaws are a major Phase 2 theme (T4: SHA-256/SHA-224, no CSRF, JWT non-revocation, default creds, weak 2FA, Mini App bypass). Positive references: `#9` login guard/TOTP replay/session invalidation; `#2` scoped hashed keys.

**Decision:** Built-in auth in `identity` module: Argon2id password hashes; opaque CSPRNG session tokens stored keyed-hashed (DB `admin_sessions`, revocable, rotated); cookie flags + CSRF + Origin checks; per-account/IP rate limiting; TOTP (RFC 6238) with encrypted secret and monotonic replay counter; recovery codes; scoped API keys (`h2mp_<prefix>_<secret>`, keyed hash, one-time display, intersection with owner permissions); step-up re-auth for sensitive actions. No JWT admin sessions, no default passwords, no Basic auth, no Telegram/Mini App login.

**Alternatives:** External OIDC (optional future integration, not baseline); stateless JWT (revocation/session listing weak—Phase 2 failures); Basic auth (rejected, `GEO-02`); WebAuthn/passkeys (future enhancement; open question).

**Consequences:** Session lookup hits DB (fine for admin scale); API-key verification quick; must protect master pepper; no SSO in baseline—documented limitation and future extension point.

**Evidence/traceability:** `technology-evaluation.md` §9; `security-architecture.md` §4; `security-remediation-plan.md` §2; `api-specification.md` §2; `#9`, `#2` positive patterns.

**Revisit if:** enterprise demand requires OIDC/SAML or phishing-resistant WebAuthn at MCPR scope; add as optional auth provider without changing RBAC.

## ADR-007 — Privilege separation: unprivileged services + narrow typed root helper

**Context:** Phase 2 root web panels, shell bridges, `chmod 777` keys, destructive NAT flushes and web-to-root control surfaces (T2, T6, T7) are among the most severe recurring issues. Some operations genuinely need root (systemd, nftables, privileged file writes, binary updates).

**Decision:** Run `h2mp-server`, `h2mp-agent`, `h2mp-authd` and Hysteria cores as unprivileged dedicated users. Put all root operations in **`h2mp-helper`**, a small root unit exposing a closed-enum typed RPC over a root-owned Unix socket, authorized by `SO_PEERCRED` (agent UID/GID). Allowed operations only: atomic writes to fixed config/cert paths with fixed owner/mode and no symlink traversal; allowlisted unit lifecycle; nftables snapshot/apply/rollback for dedicated `inet h2mp` table; verified binary swap into fixed paths; bounded read-only diagnostics; user/dir creation at install. No shell invocation, no arbitrary paths/URLs/commands, rate/time limits.

**Alternatives:** CP/agent runs as root (rejected—Phase 2 pattern); sudoers wrapper script (`#5 §4 item 1`—argument injection risk); polkit (fine on some distros but less portable/simple; not chosen); capabilities on agent (risk of broad kernel-level privileges).

**Consequences:** Helper is security-critical and must be minimally coded/fuzzed; its Unix socket is a privilege boundary requiring peercred/path protections; some operations (e.g., service status) need helper mediation or read-only systemd D-Bus? design favors helper RPC for simplicity. If helper unavailable, mutations fail closed while data plane continues.

**Evidence/traceability:** `system-components.md` §5; `security-architecture.md` §11; `security-remediation-plan.md` (T2/T7 rows); `#13`, `#17` positive patterns.

**Revisit if:** a standard sandboxed privilege mechanism (systemd-run transient units, polkit) proves equally simple/portable; never relax to unrestricted sudo/root web process.

## ADR-008 — Local auth adapter as an independent unit (`h2mp-authd`)

**Context:** Hysteria core needs an HTTP auth callback on every managed instance. If the adapter lived inside the management Agent process, an Agent restart/crash/upgrade would interrupt new authentications and could couple data-plane access to management liveness. Core only supports an HTTP endpoint with an `insecure` TLS toggle; `insecure: true` is a Phase 2 High finding (`#2-9`, `#4-7`).

**Decision:** Run the local auth adapter as a separate small unprivileged unit **`h2mp-authd`** per node, serving loopback HTTPS (cert trusted via local CA/loopback SAN) with per-instance high-entropy secret, hosting signed policy cache and offline fallback decisions. It shares the same domain logic packages/cache format with the Agent but its own lifecycle. Core config sets `auth.http.url` to loopback HTTPS and `insecure: false`. CP decision calls use Agent/local socket or mTLS with timeouts; live CP outage falls back to cache until TTL (fail-closed after).

**Alternatives:** Adapter inside Agent process (availability coupling); adapter inside CP for remote nodes (network dependency, insecure transport, latency); loopback plain HTTP adapter (simpler cert setup but relies on loopback + secret only; no transport TLS; less defense-in-depth—allowed only if loopback TLS is proven impractical, decision gate).

**Consequences:** One more small unit to install/supervise; loopback certificate trust setup (local CA added to core trust) must be packaged and tested; cache file signing/verification; offline grace policy trade-off.

**Evidence/traceability:** `deployment-modes.md` §4; `security-architecture.md` §14; `security-remediation-plan.md` rows #2-4/8/9, #4-7; core callback evidence `#1 app/cmd/server.go:1480-1499`.

**Revisit if:** Hysteria core adds native mTLS/CA pinning for `auth.http`, or a loopback TLS trust mechanism proves unsupported on target distros; document and re-evaluate without defaulting to `insecure: true` on public links.

## ADR-009 — Official Hysteria 2 core only; no embedded sing-box/multi-protocol in baseline

**Context:** `#1` MIT official Go core is authoritative (`analysis/core-vs-panel-capabilities.md`). `#9` embeds patched sing-box v1.14.9 (GPL-3.0, manual patches upgrade hazard `SUI-07`); `#7` builds sing-box; `#6` adds WireGuard/3proxy with serious flaws; `#18` ships closed-source `slowudp`.

**Decision:** The product manages the **official Hysteria 2 binary** as the only data plane. No sing-box linking, no re-implementation, no multi-protocol bolt-ons, no closed-source binaries in baseline. All core artifacts installed from signed releases; config validated against pinned version capabilities. Multi-protocol remains a future plugin only under separate licence/security approval (`product-scope.md` §4.3).

**Alternatives:** Embed sing-box (licence/maintenance/attack surface); wrap arbitrary proxies (scope explosion); allow user-installed engines (support/security risk).

**Consequences:** Product is Hysteria-2-specific (intended). Users wanting VLESS/Reality/WireGuard need separate tools. Simplifies security, packaging, testing, licence posture.

**Evidence/traceability:** `product-scope.md` §2/§4; `analysis/core-vs-panel-capabilities.md` §1; `analysis/duplicate-and-fork-analysis.md` §3; `technology-evaluation.md` §1.

**Phase 4 validation note (2026-12-19):** official core pin/build and controlled behavior validated (WP2); pinned core has no `hysteria check` command (startup-only config validation) and source defaults update check to enabled unless explicitly disabled. WP1 binary scan found the official `app` binary (83 deps) includes GPL-3.0 `sagernet/sing` + `sing-tun` (client TUN path) and MPL-2.0 HashiCorp modules, while the `core` module itself has no such deps; binary distribution/licence strategy requires legal review before release (`validation/implementation-readiness.md` §2).

**Revisit if:** product strategy explicitly expands to multi-protocol with approved licence/architecture; never by copying GPL/unlicensed code.

## ADR-010 — Observability: DB rollups + structured journald logs + DB audit; no logger/metrics stack in baseline

**Context:** Standalone must be simple; centralized needs dashboards/alerts and per-node history. Phase 2 shows weak audit/log redaction and secret exposure; external ELK/Prometheus adds services.

**Decision:** Store metrics as aggregated/rollup tables in SQLite/PostgreSQL with retention/downsampling jobs; expose query API/metrics endpoint for optional external scraping (P2). Logs: structured JSON to stdout/journald, bounded in-app log tail with redaction. Audit: dedicated append-only DB table, tenant-scoped, hash-chained, query UI/API, retention job; never mixed with debug logs. Diagnostic bundles collect redacted system info generated by Agent/helper. No Loki/ELK/Prometheus server bundled in baseline.

**Alternatives:** Prometheus/ClickHouse/Loki/ELK (powerful at scale, extra state/services); logs-only audit (insufficient).

**Consequences:** DB handles metrics volume only at modest scale; retention must be tested; external integrations optional. Audit hash chain provides tamper evidence but not tamper-proof storage against host root—export/shipping recommended.

**Evidence/traceability:** `technology-evaluation.md` §7–§8; `security-architecture.md` §9; `product-requirements.md` OPS-04.

**Revisit if:** fleet scale outgrows DB rollups or compliance requires WORM/external SIEM; add export/shipping without changing internal audit schema.

## ADR-011 — Deployment and packaging: native systemd Linux baseline; optional Docker for CP

**Context:** Nodes need systemd/nftables/fixed-path privileged operations; installer security is T1. Phase 2 native installers range from broken (`#8`) to good (`#13`, `#11`); Docker panels require SSH/Docker socket/root boundaries (`#2`, `#5`). Standalone must not need containers.

**Decision:** Baseline deployment is **native Linux + systemd** using signed release bundles/installers that install static binaries, hardened units, service users, directories and one-time bootstrap. Mode B Agent-only installer + one-time token. Docker images are optional P2 packaging for Control Plane/lab only, never privileged host agents with Docker socket. No Kubernetes baseline. Windows/macOS server nodes out of scope (Linux-only per core server features like port hopping firewall).

**Alternatives:** Docker/Compose-first (host integration awkward/unsafe); Kubernetes/Helm (overkill); single-binary-only install (cannot separate root helper privilege).

**Consequences:** Must support/validate multiple Linux distros/systemd versions; packaging/signing/upgrade pipeline is critical; install/uninstall must be idempotent and never touch unrelated host state. Containers remain possible for CP.

**Evidence/traceability:** `technology-evaluation.md` §10; `deployment-modes.md`; `product-requirements.md` OPS-01/02/05; `#13`, `#11`, `#17` installer/supply-chain positives.

**Revisit if:** enterprise deployment demands Kubernetes/containers for CP; add Helm/operator for CP only while keeping host agents native.

## ADR-012 — Secrets and encryption: envelope AES-256-GCM, Argon2id, keyed HMAC tokens

**Context:** Phase 2 secret handling flaws (plaintext DBs, deterministic passwords, weak CryptoJS KDF, hashes in exports, DNS tokens in core config, unencrypted backups) are pervasive (T3/T6/T9). Admin passwords need memory-hard hashing; high-entropy tokens need lookup/verification.

**Decision:** Master key outside DB (file 0600 or systemd credential/secret manager). Per-record random DEK + AES-256-GCM with AAD binding (table/row/tenant/field); KEK rotation/rewrap. Admin passwords Argon2id; session/API/enrollment/subscription tokens stored as keyed HMAC-SHA-256 (prefix for lookup, constant-time verify); recovery codes hashed. TLS private keys stored only where needed, never returned by API; DNS/ACME credentials only in cert service secret store. Backups encrypted with AES-256-GCM under a recovery-key-derived key (Argon2id) independent of the master key. No custom crypto, no MD5/EVP_BytesToKey, no deterministic password derivation.

**Alternatives:** Per-record raw master-key encryption (simpler but rotation/AAD weaker); bcrypt/scrypt (Argon2id preferred); JWT signing keys (not used for sessions); plaintext DB encryption at rest only (insufficient).

**Consequences:** Crypto code must be reviewed/tested; key management/backup procedures documented; master-key loss makes encrypted fields unrecoverable; recovery key loss makes backups unrecoverable (explicit operator warning); envelope adds per-record overhead negligible at expected scale.

**Evidence/traceability:** `security-architecture.md` §6, §13; `data-model.md` §2; `security-remediation-plan.md` rows #2-1/2, #4-2/3, #8 FL-07, T3; `#17` recovery-key backup pattern.

**Revisit if:** FIPS/HSM/KMS compliance required; integrate managed KMS/HSM behind same envelope interface.

## ADR-013 — Backup and restore: encrypted manifests, staged transactional restore

**Context:** `#3 BLZ-08`, `#8 FL-14`, `#2 §4 item 12` show unencrypted backups and destructive restores; `#17` shows recovery-key/transactional apply; `#9` tests backup integrity.

**Decision:** Every backup is an encrypted archive + signed/HMACed manifest listing schema/platform versions, scope, file hashes, created_at. Encryption AES-256-GCM with per-backup DEK wrapped by a recovery-key-derived key; recovery key generated/shown once, not stored with backup. Restore: verify manifest/signature/hashes/version → stage → pre-restore backup → apply DB/files transactionally → verify health → rollback/restore previous on failure. Archive extraction confined; no blind database drop commands. Restore requires `backup:restore` + step-up re-auth. Both CP and node backup scopes supported.

**Alternatives:** DB native dump plaintext (rejected); filesystem snapshots only (not portable/encrypted); tar+gzip with password (weak KDF/flawed crypto; rejected).

**Consequences:** Recovery key custody is an operational requirement; restore cannot proceed without it (documented); backup format must be versioned for forward compatibility.

**Evidence/traceability:** `security-architecture.md` §13; `product-requirements.md` PANEL-11; `security-remediation-plan.md` T9 rows; `#17`, `#9` positives.

**Revisit if:** hardware-backed keys/escrow or cloud KMS integration required; preserve manifest/restore semantics.

## ADR-014 — Testing and release engineering: Go test + Vitest/Playwright + VM integration + signed releases

**Context:** Phase 2 quality range: `#9` 221 tests/4 CI workflows, `#11` client-validation + e2e; many repos lack tests/migrations. Supply-chain attacks via unpinned downloads are systemic (T1).

**Decision:** Adopt test pyramid: Go unit/race/fuzz, DB dual-dialect migration tests, API contract/authz/idempotency tests, Agent protocol integration (mTLS, replay, offline, rollback), Linux VM e2e (install/systemd/helper/nftables/ACME staging), Vitest/Playwright frontend/e2e, SAST/dependency/secret/container scans. Release pipeline builds reproducible static binaries + embedded SPA, generates SBOM, signs manifests/artifacts (Ed25519/minisign key offline/HSM), verifies signatures in installer/updater, supports offline verified bundle. All tests are future requirements—not run in Phase 3.

**Alternatives:** unit tests only (insufficient for host/security claims); manual release scripts (T1 risk); unsigned latest downloads (rejected).

**Consequences:** CI/VM infrastructure and signing-key ceremony are project setup prerequisites; test time/cost real but necessary for production acceptance; release keys must be protected and rotatable.

**Evidence/traceability:** `technology-evaluation.md` §11–§12; `product-requirements.md` OPS-06; `security-architecture.md` §12; `acceptance-criteria.md`.

**Revisit if:** CI cost/availability limits matrix; never remove signed-artifact verification or security gates from release.

## ADR-015 — Observability/retention and audit separation (supporting ADR-010)

**Decision:** Audit events are a first-class domain table with append-only DB permissions, hash chain, dedicated query API (`audit:read`), and retention ≥365 d (security 2 y). Operational logs are structured and bounded; diagnostics are generated on demand by Agent/helper and redacted. Metrics retention: raw 15 d, 1 m 90 d, 1 h 13 months (configurable). No secrets in logs/audit/diagnostics/exports; canary-secret tests required.

**Alternatives:** single log stream for audit (no query/tamper evidence); unbounded retention (disk exhaustion).

**Consequences:** Retention jobs and storage sizing must be monitored; time-series volume may require partitioning/rollup tuning; external SIEM export optional.

**Evidence/traceability:** `data-model.md` §5; `security-architecture.md` §9; `product-requirements.md` OPS-04.

## ADR index and links

| ADR | Topic | Primary docs |
|---|---|---|
| 001 | Go modular monolith | `technology-evaluation.md` §1, `recommended-architecture.md` |
| 002 | SQLite/PostgreSQL | `technology-evaluation.md` §3, `data-model.md` |
| 003 | DB-backed operations engine | `technology-evaluation.md` §4, `recommended-architecture.md` §5 |
| 004 | Agent mTLS HTTPS long-poll | `agent-protocol.md`, `deployment-modes.md` |
| 005 | Vue 3 embedded SPA | `technology-evaluation.md` §2 |
| 006 | Built-in auth/sessions/TOTP/API keys | `security-architecture.md` §4, `api-specification.md` §2 |
| 007 | Typed root helper | `system-components.md` §5, `security-architecture.md` §11 |
| 008 | Separate `h2mp-authd` | `deployment-modes.md` §4, `agent-protocol.md` |
| 009 | Official core only | `product-scope.md`, `analysis/core-vs-panel-capabilities.md` |
| 010/015 | Metrics/logs/audit | `technology-evaluation.md` §7–§8, `data-model.md` |
| 011 | Native systemd deployment | `deployment-modes.md`, `technology-evaluation.md` §10 |
| 012 | Envelope encryption/secrets | `security-architecture.md` §6 |
| 013 | Encrypted backup/restore | `security-architecture.md` §13 |
| 014 | Testing/CI/signed releases | `acceptance-criteria.md`, `security-architecture.md` §12 |
