# Phase 3 — Product Definition, Architecture and Technical Blueprint: Consolidated Report

- Project: Hysteria 2 Management Platform (working name **H2MP**)
- Phase: **Phase 3 — Product definition, system architecture and technical blueprint** (explicitly approved by the user)
- Status: **COMPLETE (2026-12-19)**. **Phase 4 / implementation NOT STARTED**; will not start without explicit user approval.
- Method: planning and design only, using Phase 1/2 deliverables as primary research (`analysis/feature-extraction.md`, `comparison/feature-matrix.md`, `analysis/architecture-comparison.md`, `analysis/dependency-analysis.md`, `analysis/core-vs-panel-capabilities.md`, `analysis/duplicate-and-fork-analysis.md`, `security-audit/initial-findings.md`, 18 per-repo reports) with targeted verification against exact source only where a finding was incomplete/uncertain; official Hysteria 2 core (`#1 apernet/hysteria`) treated as protocol authority.
- Boundary compliance: no application code, no production database, no dependency installs, no service deployment, no clone modifications, no reference script execution, no third-party source copying, no tests run. Everything labelled as test/verification below is a requirement for later phases, not a claim of validation.

## 1. Scope delivered

Phase 3 answers what the product is, why each of the 50 capabilities is in or out and in what order, how standalone and centralized deployments share one design, what data and interfaces exist, how it is secured against every Critical/High Phase 2 finding, which technologies are chosen and why, how implementation is sequenced, and how completion will be judged.

- **50/50** canonical features (`CORE-01..17`, `AUTH-01..07`, `PANEL-01..18`, `OPS-01..08`) converted into a complete PRD with all required fields.
- **5 feature classes** assigned with rationale: core requirements, advanced requirements, optional integrations, future extensions, unsupported/intentionally excluded.
- **4 architecture alternatives** (A–D) evaluated; Alternative D selected.
- **17/17 architecture deliverables** complete in `architecture/`; **3/3 Phase 3 research files** complete (this report, `phase3-progress.md`, updated `progress.md`).

## 2. Deliverables index

| Document | Path | Purpose |
|---|---|---|
| Product scope | `architecture/product-scope.md` | Vision, principles, personas, in/out scope, excluded baseline list (§4.3), deployment profiles, MCPR definition, success criteria |
| Feature priorities | `architecture/feature-priorities.md` | Weighted prioritisation model, counts 21/17/7/5, 50-row priority table, sub-capability notes, MCPR = 38 |
| Product requirements | `architecture/product-requirements.md` | Full PRD for all 50 features with behaviour, permissions, data, APIs, mode differences, failure, security, acceptance, priority |
| Architecture alternatives | `architecture/architecture-alternatives.md` | Criteria, alternatives A–D, comparison matrix, decision and revisit triggers |
| Recommended architecture | `architecture/recommended-architecture.md` | Context diagram, module boundaries, key flows, operations engine, consistency/tenancy, failure domains, mode mandates, decision traceability |
| System components | `architecture/system-components.md` | Boundaries, responsibilities, prohibitions, data ownership, cross-component contracts |
| Deployment modes | `architecture/deployment-modes.md` | Standalone and centralized topologies, layout/ports/systemd, bootstrap, offline state machine, failure behavior |
| Data model | `architecture/data-model.md` | Conceptual entities (34+ incl. Tenant and supporting identity/ops tables), fields/PK/FK/constraints/retention/sensitive/indexes, tenancy, admin vs client user |
| Agent protocol | `architecture/agent-protocol.md` | Transport comparison, mTLS HTTPS long-poll, enrollment/rotation/revocation, endpoints/schemas, replay, offline, errors, versioning, tests |
| API specification | `architecture/api-specification.md` | Conventions, auth, problem+json errors, pagination, idempotency, rate limits, endpoint catalogue, examples, CLI parity, public endpoints |
| Security architecture | `architecture/security-architecture.md` | Trust boundaries, T1–T11 controls, RBAC, auth/sessions/2FA/API keys, agent identity, crypto, TLS, firewall, audit, SSRF/CSRF/XSS/injection, privilege separation, updates, backups, verification strategy |
| Security remediation plan | `architecture/security-remediation-plan.md` | Mitigation + test requirement for all 5 Critical, 31 ID High, narrative High items and core cautions; theme verification matrix |
| Technology evaluation | `architecture/technology-evaluation.md` | Multi-option comparisons and recommendations across 12 technology areas |
| Technology decisions | `architecture/technology-decisions.md` | ADR-001..015 with context, alternatives, consequences, evidence, revisit triggers |
| Implementation roadmap | `architecture/implementation-roadmap.md` | Dependency graph; M0–M12 scope, prerequisites, deliverables, tests, acceptance, risks, S/M/L/XL complexity; feature coverage; no time estimates |
| Acceptance criteria | `architecture/acceptance-criteria.md` | Global criteria, security baseline, per-feature criteria for all 50, release gates and traceability |
| Open questions | `architecture/open-questions.md` | 32 open questions with proposed defaults, decision milestone and risk |
| Phase 3 progress | `research/phase3-progress.md` | Deliverable checklist, log, decisions, open questions, gate |
| Phase 3 consolidated report | `research/phase3-consolidated-report.md` | This document |
| Master progress | `research/progress.md` | Updated: Phase 3 COMPLETE; Phase 4+ NOT STARTED |

## 3. Headline decisions

### 3.1 Architecture and modes
- **Selected: Alternative D — Hybrid modular monolith Control Plane + Agent interface.** In **Mode A (Standalone)** the Control Plane and Agent are co-located on one server and communicate over a Unix domain socket; in **Mode B (Centralized)** the same Control Plane manages nodes whose Agent dials out via **mTLS HTTPS long-poll**. One codebase, one domain model, one business-logic layer, one API contract across modes.
- **Mandatory components:** `h2mp-server` (API/SPA/services/ops engine; unprivileged), `h2mp-agent` (unprivileged; executes typed operations via helper; local WAL/cache), `h2mp-helper` (root; closed-enum typed RPC over Unix socket with peer credentials; no shell), `h2mp-authd` (separate unprivileged per-node loopback auth adapter so agent restarts do not break new authentications), official Hysteria 2 core under a dedicated `hysteria` user with hardened systemd units, `h2mp` CLI (thin client over the same services/API), embedded Vue SPA.
- **Privilege boundary:** no root panel/agent; no SSH orchestration; no shared fleet token; per-agent short-lived mTLS certificate from a one-time tenant/server-bound enrollment token; rotation and revocation.

### 3.2 Product scope and priorities
- **Core requirements:** P0 + P1 capabilities. **P0 = 21**, **P1 = 17** → **MCPR = 38 features**. **P2 = 7** advanced; **P3 = 5** optional/future. Intentionally excluded baseline items are listed in `product-scope.md` §4.3.
- P0 includes the security/correctness-critical foundations: secure installer and privilege separation, typed config validation, self-signed SAN+pin certs, TLS hardening, user management, HTTP auth callback, quota/expiry, durable traffic accounting, kick/online, secure admin auth/sessions, web UI, subscriptions/QR, migrations, panel TLS, and test/CI/release engineering.
- P1 completes centralized Mode B, RBAC/2FA/API keys, ACME, firewall/hopping, backups/restore, monitoring/alerts/diagnostics, signed updates/rollback, scheduled jobs, REST/OpenAPI, installer client generators.
- Deliberate exclusions from baseline: multi-protocol/sing-box/bolt-on proxies, reseller/payments, Telegram/Mini App admin authentication, SSH-based node orchestration, web-to-root shell, root-run panel, `insecure` defaults, `chmod 777`, SAN-less certificates, global NAT chain flushes, closed-source binaries, unpinned root scripts; `auth.type: command` is not offered for managed instances.

### 3.3 Data, accounting and API
- **Data model:** relational entities with UUIDv7 IDs, tenant scoping on tenant-owned rows, soft delete/retention, append-only hash-chained audit, operation tasks/assignments/leases, raw usage events + rollups with unique dedupe keys, encrypted secret fields (write-only in API). **Administrator** (platform principal) and **User** (Hysteria client) are distinct; a client user can never authenticate to the admin API.
- **Accounting correctness:** Agent polls core `/traffic` frequently (default 5 s, min 1 s) **without `clear=true`**, treats values as cumulative, detects resets/restarts, stores deltas in a local WAL with unique event IDs, and ships idempotent batches that the CP dedupes transactionally; never silently drops (gap marker + alert).
- **API:** `/api/v1` admin REST with opaque cookie session + CSRF or scoped Bearer API key, RFC 9457 `problem+json`, cursor pagination, `If-Match`/`version` concurrency, `Idempotency-Key`, per-principal/IP/token rate limits, path-level major versioning; `/sub/v1` public token endpoints with active/expiry checks and safe headers; optional `/portal/v1`; `/agent/v1` mTLS/Unix-socket protocol. CLI calls the same application services/API; local break-glass is OS-root-only, audited, not network-reachable.
- **Operations engine:** DB-backed durable tasks with leases, per-target serialization, preconditions/generation checks, retry classification/backoff, timeout/cancel, pre-change snapshots, automatic rollback and `failed_rollback` escalation, audit per transition; no Redis/broker in baseline.

### 3.4 Security
- **Controls** cover T1–T11 and every Critical/High finding: Argon2id admin passwords, revocable opaque sessions, TOTP with replay counter, scoped hashed API keys, envelope AES-256-GCM secret storage with AAD and master key outside DB, keyed HMAC for high-entropy tokens, one-time enrollment + mTLS agent identity, verified loopback TLS auth callback and loopback stats with per-instance secrets, dedicated `inet h2mp` nftables table with snapshot/rollback, signed release manifests/artifacts + anti-downgrade, encrypted backups with separate recovery key and transactional staged restore, append-only audit, SSRF/CSRF/XSS/injection defenses, helper peercred allowlist, systemd hardening.
- **Explicitly rejected vulnerable patterns:** unsalted/fast password hashes, deterministic credential derivation, weak CryptoJS KDF, plaintext/reused default secrets, tokens in URL/localStorage, non-revocable JWTs, user-listing heartbeats, `eval`/shell command building, arbitrary path writes as root, unauthenticated stats/callbacks, `insecure: true` defaults, global NAT flushes, `chmod 777`, unpinned remote scripts, closed-source binaries.
- **Every Critical/High finding has a mitigation and a verification test requirement** in `security-remediation-plan.md`; tests are future requirements and were not run.

### 3.5 Technology decisions (ADRs)
- Go modular monolith (`h2mp-server`), Go agent/helper/authd/CLI, SQLite WAL (Mode A) / PostgreSQL (Mode B) behind repository abstraction, DB-backed operations engine, outbound mTLS HTTPS long-poll (short-poll fallback), Vue 3 + TypeScript + Vite embedded SPA, built-in auth (Argon2id/sessions/TOTP/API keys), typed root helper, separate `h2mp-authd`, official core only, DB rollups + structured JSON/journald logs + DB audit, native systemd Linux deployment with signed installer, testing via Go test/race/fuzz + dual-dialect DB + API contract/authz + VM integration + Vitest/Playwright + security scans + signed release pipeline. Rationale and alternatives are in `technology-evaluation.md` and `technology-decisions.md`.

### 3.6 Roadmap
- M0 foundation/release integrity → M1 data/tenancy/identity/RBAC/API → M2 secure install/helper/authd/supervision → M3 instances/config lifecycle/certs → M4 users/auth callback/quota/accounting/kick → M5 subscriptions/QR/client validation → M6 standalone panel/CLI → M7 ACME/firewall/hopping/advanced networking → M8 monitoring/alerts/backups/updates + Mode A production gate → M9 Agent protocol/PostgreSQL/centralized CP → M10 remote ops/waves/backups/recovery → M11 hardening/testing/MCPR gate → M12 post-MCPR P2/P3. No calendar estimates are given; relative complexity only.

## 4. Requirements traceability (summary)

| Requirement area | Where satisfied |
|---|---|
| 50-feature PRD with all mandated fields | `architecture/product-requirements.md` |
| Priority classification and rationale | `architecture/feature-priorities.md`, `architecture/product-scope.md` §4 |
| ≥3 architecture alternatives, recommended shared-codebase design, component boundaries and mode mandates | `architecture/architecture-alternatives.md`, `recommended-architecture.md`, `system-components.md`, `deployment-modes.md` |
| Unified data model (all listed entities + Tenant), tenancy, admin vs client user, DB tech not finalized before evaluation | `architecture/data-model.md`, `technology-evaluation.md`, `technology-decisions.md` |
| Consistent API contract, secure agent protocol comparison, CLI same logic | `architecture/api-specification.md`, `agent-protocol.md`, `system-components.md` §6, `api-specification.md` §9 |
| Security architecture + remediation with test requirement for every Critical/High finding | `architecture/security-architecture.md`, `security-remediation-plan.md` |
| Technology evaluation ≥2 options where meaningful + justified decisions | `architecture/technology-evaluation.md`, `technology-decisions.md` |
| Dependency-aware roadmap (no invented time estimates) | `architecture/implementation-roadmap.md` |
| Acceptance criteria / traceability / open questions | `architecture/acceptance-criteria.md`, `open-questions.md` |
| Progress/consolidated reporting and master log update | `research/phase3-progress.md`, this report, `research/progress.md` |

## 5. Unresolved issues (open questions)

Full list with proposed defaults, decision milestone and risk: `architecture/open-questions.md` (OQ-01..OQ-32). Most consequential:
1. **Licence/trademark** for original H2MP code and name (OQ-01).
2. **Supported distro/systemd/architecture matrix** (OQ-02).
3. **Core-version facts to confirm in M3/M4:** exact `hysteria check` behaviour (OQ-06), loopback TLS trust feasibility for auth callback without `insecure` (OQ-08), trustworthy client-identity/rate-limit fields and stats/kick semantics (OQ-09, OQ-10).
4. **Offline policy trade-off:** snapshot TTL default, quota enforcement during CP outage, fail-closed behavior (OQ-07, OQ-13).
5. **Key custody and recovery:** master-key storage/escrow (OQ-14), backup recovery-key model (OQ-15).
6. **Scale/HA targets:** numeric capacity goals, CP HA scope, metrics storage threshold (OQ-16, OQ-17, OQ-28).
7. **Packaging/update distribution and retention defaults** (OQ-26, OQ-29, OQ-30).
8. **P2/P3 timing** (Realm, Mimic, ECH, speed test, OIDC/WebAuthn, locales, portal, plugins) (OQ-05, OQ-11, OQ-18, OQ-31, OQ-32).

Residual risks explicitly acknowledged: offline cache trades bounded overuse/denial during outage; master-key compromise decrypts stored secrets by design; CP host compromise remains high impact and requires host hardening; audit hash chain is tamper-evident, not tamper-proof against host root; thresholds must be validated by later benchmarks.

## 6. Gate statement

**Phase 3 is COMPLETE.** All required Phase 3 deliverables exist and are non-empty: 17 documents in `architecture/` plus `research/phase3-progress.md`, `research/phase3-consolidated-report.md`, and an updated `research/progress.md`.

**Phase 4 / implementation is NOT STARTED.** No application code, database, dependency installation, deployment, tests, or clone changes have been performed. No further phase will begin until the user explicitly approves it.
