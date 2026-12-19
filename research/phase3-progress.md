# Phase 3 — Progress Tracker

- Phase: **Phase 3 — Product definition, system architecture and technical blueprint** (explicitly approved by the user after Phase 2 completion).
- Status: **COMPLETE (2026-12-19)**. Phase 4 / implementation **NOT STARTED**; awaiting explicit user approval.
- Method: planning/design only. Inputs: Phase 1/2 deliverables (18 repository reports, 7 aggregates, `security-audit/initial-findings.md`), with targeted verification against exact source only where a Phase 2 finding was incomplete/uncertain; official Hysteria 2 core (`#1`) treated as protocol authority.
- Boundaries observed: **no application code, no production database, no dependency installs, no service deployment, no clone modifications, no reference-script execution, no copying of third-party source, no Phase 4 work.** No tests were executed; all test/acceptance statements are requirements for later phases.

## 1. Deliverable checklist

### Architecture documents (`architecture/`) — 17/17 written

| # | File | Content | Status |
|---:|---|---|---|
| 1 | `product-scope.md` | Vision, principles, personas, in/out scope, excluded list (§4.3), deployment profiles, MCPR definition, success criteria | Done |
| 2 | `feature-priorities.md` | Prioritisation model, 21/17/7/5 counts, 50-row priority table, sub-capability notes, MCPR = 38 features | Done |
| 3 | `product-requirements.md` | Full PRD for all 50 features (`CORE-01..17`, `AUTH-01..07`, `PANEL-01..18`, `OPS-01..08`) with all mandated fields | Done |
| 4 | `architecture-alternatives.md` | ≥3 alternatives (modular monolith, CP + agent, hybrid A–D), comparison matrix, decision and revisit triggers | Done |
| 5 | `recommended-architecture.md` | Principles, context diagram, module boundaries, request/auth/enrollment/standalone flows, operations engine, consistency/tenancy, failure domains, component mandate by mode, decision traceability | Done |
| 6 | `system-components.md` | Component boundaries/responsibilities (SPA, server, agent, helper, CLI, operations engine, authd, core, certs/metrics), interfaces, prohibitions | Done |
| 7 | `deployment-modes.md` | Standalone and centralized topologies, paths/ports/systemd layout, bootstrap, offline state machine, failure behavior; authd unit refinement | Done |
| 8 | `data-model.md` | Conceptual model: 34+ entities incl. Tenant/AdminSession/RoleBinding/AgentAssignment/IdempotencyKey; PK/FK/constraints/retention/sensitive fields/indexes; multi-tenant isolation; admin vs client user; DB-tech kept behind evaluation | Done |
| 9 | `agent-protocol.md` | Transport comparison, mTLS HTTPS long-poll recommendation, enrollment/cert lifecycle, endpoints, heartbeat/poll/desired-state/usage schemas, replay, offline, errors, versioning, tests | Done |
| 10 | `api-specification.md` | Conventions, auth, errors (RFC 9457), pagination/versioning/idempotency/rate limits, full endpoint catalogue, examples, public subscription/portal, CLI parity, test requirements | Done |
| 11 | `security-architecture.md` | Trust boundaries, T1–T11 control mapping, RBAC, admin auth/sessions/2FA/API keys, agent identity, crypto/secret storage, TLS/certs, network/firewall, audit, CSRF/SSRF/XSS/injection, privilege separation, secure updates, backup/restore security, callback/accounting, positives adopted, verification strategy | Done |
| 12 | `security-remediation-plan.md` | Every Critical (5) and High finding (31 ID-tracked + narrative High items from `#2`, `#4`, `#5`) + core cautions with mitigation + test requirement; theme verification matrix | Done |
| 13 | `technology-evaluation.md` | ≥2 options across backend, frontend, DB, jobs, agent, transport, metrics, logging, auth, deployment, packaging, testing; recommendations with rationale | Done |
| 14 | `technology-decisions.md` | ADR-001..ADR-015 with context, decision, alternatives, consequences, evidence, revisit triggers; ADR index | Done |
| 15 | `implementation-roadmap.md` | Dependency graph, M0–M12 milestones with scope/prereqs/deliverables/tests/acceptance/risks/S–XL complexity, feature coverage table; no time estimates | Done |
| 16 | `acceptance-criteria.md` | Global criteria, security baseline criteria, per-feature acceptance criteria for all 50, release gates (foundation, Mode A, MCPR, post-MCPR), traceability | Done |
| 17 | `open-questions.md` | 32 open questions with proposed defaults, decision milestone, risk; resolved-in-Phase-3 items | Done |

### Research documents (`research/`) — 3/3

| File | Content | Status |
|---|---|---|
| `research/phase3-progress.md` | This tracker | Done |
| `research/phase3-consolidated-report.md` | Phase 3 consolidated report, deliverables index, headline decisions, unresolved issues, gate statement | Done |
| `research/progress.md` | Updated master log: Phase 3 COMPLETE; Phase 4+ NOT STARTED; Phase 3 log/deliverables added | Done |

## 2. Phase 3 log

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-19 | Consumed Phase 2 reports/aggregates/initial-findings; no new source execution or clone modification | Done |
| 2026-12-19 | Wrote scope, priority model and 50-feature PRD | `product-scope.md`, `feature-priorities.md`, `product-requirements.md` |
| 2026-12-19 | Evaluated architecture alternatives; selected Alternative D (hybrid) | `architecture-alternatives.md`, `recommended-architecture.md` |
| 2026-12-19 | Defined components and deployment profiles; identified authd availability issue and refined to separate `h2mp-authd` unit | `system-components.md`, `deployment-modes.md` |
| 2026-12-19 | Defined conceptual data model, tenancy isolation and retention | `data-model.md` |
| 2026-12-19 | Defined agent protocol with transport comparison and security lifecycle | `agent-protocol.md` |
| 2026-12-19 | Defined API contract, auth conventions, endpoint catalogue and CLI parity | `api-specification.md` |
| 2026-12-19 | Defined security architecture and finding-by-finding remediation/test plan | `security-architecture.md`, `security-remediation-plan.md` |
| 2026-12-19 | Evaluated technologies and recorded ADRs | `technology-evaluation.md`, `technology-decisions.md` |
| 2026-12-19 | Defined dependency-aware roadmap, feature-level acceptance criteria, open questions | `implementation-roadmap.md`, `acceptance-criteria.md`, `open-questions.md` |
| 2026-12-19 | Wrote progress/consolidated report and updated master log | This file, `phase3-consolidated-report.md`, `progress.md` |
| 2026-12-19 | **Phase 3 stopped** — no implementation, code, install, or tests performed | Awaiting explicit approval for Phase 4+ |

## 3. Headline decisions

1. **Architecture:** Alternative D — Hybrid modular monolith Control Plane + Agent interface; local Unix-socket adapter in Mode A, remote outbound mTLS HTTPS long-poll Agent in Mode B; same codebase, domain model, business logic and API contracts.
2. **Product name:** working name **H2MP — Hysteria 2 Management Platform**.
3. **Stack:** Go single codebase (`h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, `h2mp` CLI); SQLite WAL (Mode A) / PostgreSQL (Mode B) behind repository abstraction; Vue 3 + TS + Vite SPA embedded via `go:embed`; DB-backed operations engine (no broker/Redis in baseline).
4. **Data plane:** official Hysteria 2 core only; no sing-box/GPL linkage; no multi-protocol bolt-ons in baseline.
5. **Privilege model:** CP/agent/authd unprivileged; narrow root `h2mp-helper` typed RPC over Unix socket with `SO_PEERCRED`, no shell; Hysteria cores under `hysteria` user with hardened systemd units.
6. **Accounting:** cumulative `/traffic` polling without `clear=true` (default 5 s, min 1 s), Agent local WAL with unique event IDs, transactional dedupe; gap markers instead of fabricated usage.
7. **Auth callback:** separate `h2mp-authd` unit per node, loopback HTTPS with per-instance secret; signed policy snapshot cache with TTL; fail-closed for new sessions after expiry; existing sessions continue offline.
8. **Agent identity:** one-time tenant/server-bound hashed enrollment token + agent-generated key + CSR → short-lived mTLS client cert; rotation/revocation; outbound-only; no SSH/shared fleet token.
9. **Multi-tenancy:** `Tenant` entity added; tenant-scoped rows and repositories; composite constraints; optional PostgreSQL RLS as defense-in-depth; client `User` never authenticates to admin API.
10. **Priorities:** P0 21, P1 17, P2 7, P3 5; **MCPR = P0+P1 = 38 features**.
11. **Testing/release:** Go test/race/fuzz, dual-dialect migrations, API contract/authz tests, Agent protocol/security tests, VM integration (systemd/helper/nftables/ACME staging), Vitest/Playwright, SAST/SBOM/secret scans, signed reproducible releases.
12. **Excluded patterns/features:** reseller/payments, Telegram/Mini App admin auth, web-to-root shell, root panel, SSH orchestration, `insecure` defaults, `chmod 777`, SAN-less certs, NAT global flushes, closed-source binaries, unpinned root scripts, multi-protocol plugins in baseline.

## 4. Open questions

Tracked in `architecture/open-questions.md` (32 items, grouped as product/licensing, core verification, security/architecture gates, operations/scale). Most consequential before/at implementation: OQ-01 licence, OQ-02 distro matrix, OQ-06 `hysteria check` semantics, OQ-07 offline quota/TTL policy, OQ-08 loopback TLS trust feasibility, OQ-13 authd cardinality, OQ-14 master-key custody, OQ-15 backup recovery key model, OQ-17 CP HA scope, OQ-28 scale targets.

## 5. Phase 4+ status

- Phase 4 / implementation: **NOT STARTED**. No code, database, dependency installation, deployment, tests, or clones modified.
- Gate: explicit user approval required before any implementation or subsequent phase.
