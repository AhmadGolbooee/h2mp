# Architecture Baseline (M0 reference)

This implementation workspace follows the approved Phase 3 architecture and Phase 4/5 validation and planning documents rooted at `D:\Project\hy`:

- `architecture/recommended-architecture.md` — Alternative D hybrid modular monolith CP + Agent.
- `architecture/system-components.md`, `deployment-modes.md`, `data-model.md`, `agent-protocol.md`, `api-specification.md` — component, protocol, data and API contracts.
- `architecture/security-architecture.md`, `security-remediation-plan.md` — security controls and Phase 2 finding remediation.
- `architecture/technology-decisions.md` — ADR-001..015 (Go modular monolith, SQLite/PostgreSQL, DB-backed operations, mTLS Agent, Vue SPA, built-in auth, typed root helper, separate authd, official core only, observability, systemd, envelope crypto, encrypted backup, test/release engineering, audit).
- `architecture/acceptance-criteria.md` — global, security and feature acceptance criteria.
- `architecture/validation/*.md` — Phase 4 executed PoC evidence and limitations.
- `architecture/implementation/*.md` — Phase 5 reconciliation, gate matrix, component strategy, dependency graph, milestone plan (M0–M13), testing strategy, security implementation plan, first milestone specification and readiness review.

## M0 boundary

M0 creates **only** the foundation and engineering skeleton described in `architecture/implementation/first-milestone-specification.md`:

- single Go module `h2mp.local/h2mp` (Go 1.26+; stdlib only);
- placeholder `h2mp` CLI with `version` and help;
- `internal/version`, `internal/config`, `internal/logging`, `internal/release`, placeholder `internal/domain`/`internal/store`, `internal/testutil`;
- migration/web/deploy placeholders (no code/SQL/units/frontend);
- docs, scripts, and CI gate template.

Explicitly excluded from M0 (do not implement here): database drivers/schema/migrations, API/HTTP server, auth/session/RBAC/TOTP/API keys, audit DB, jobs/operations engine, helper, Agent, authd, core integration, certificates, firewall, backup, update engine, frontend/Node, installer/systemd units, deployment, production signing keys.

Architecture decisions are not changed by M0. Any conflict discovered during implementation must be reported rather than silently resolved. M1+ work starts only after explicit approval and after M0 completion review.
