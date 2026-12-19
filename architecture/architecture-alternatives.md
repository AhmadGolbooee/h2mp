# Phase 3 — Architecture Alternatives

- Purpose: compare credible architecture shapes for H2MP before selecting one. All options assume the official Hysteria 2 core (`#1`) is the data plane; none embeds sing-box.
- Evidence: Phase 2 archetypes (`analysis/architecture-comparison.md` §1–§4), control/data plane split (`analysis/core-vs-panel-capabilities.md`), operational failures (`security-audit/initial-findings.md` T1–T11), and Phase 3 scope (`product-scope.md`).

## 1. Evaluation criteria

| Criterion | Why it matters | Evidence |
|---|---|---|
| Supports both modes with one codebase | Explicit product requirement; avoids fork/feature drift | Phase 3 brief; `#3`/`#6`/`#19` lineage drift shows duplication cost |
| Business-logic reuse across Web/API/CLI/Agent | Security and consistency; one authorization path | `#10`/`#11`/`#12` duplicated shell logic; `#3`/`#6` divergent auth implementations |
| Offline node behavior | Nodes must keep serving and recover without Control Plane | Requirement; `#2` polling/expiry design and `#8`/`#6` node trust flaws |
| Least privilege / attack surface | Phase 2 root panels and shell bridges are systemic High risk | T1, T2, T7, T8 |
| Operability for single-server install | Mode A must not require Kubernetes/broker/external DB | Requirement; `#3` requires Caddy+Mongo+services; `#10`–`#13` show simple install value |
| Scalability to many nodes | Mode B multi-server | `#2`, `#7`, `#9` architectures |
| Transactional, auditable operations | Config apply/rollback, updates, backups | `#17` transactional apply (`ABX-07`), `#13` rollback |
| Development/maintenance cost | Small team, no fabricated estimates | Phase 2 complexity; `#2` multi-service stack vs `#13` single binary |
| Deployment complexity | Native systemd baseline | `#5` Docker/SSH boundary; `#9` single Go binary |
| Testability | Contract and e2e testing | `#9` 221 tests, `#11` CI client validation |

## 2. Alternative A — Standalone modular monolith only

**Shape:** one Go binary/process embedding HTTP API, SPA, job runner and direct host integration (no Agent split); SQLite only; single host only.

- **Strengths:** simplest install and lowest latency; one binary; few moving parts; fast to build.
- **Weaknesses:** centralized mode would require a second implementation or invasive retrofit; direct root/host access inside the web process repeats the `#3 BLZ-03`/`#10` root-panel anti-pattern unless a helper is still introduced; no clean place for remote desired-state reconciliation/offline agent; multi-server bolted on later usually duplicates business logic.
- **Evidence/analogue:** `#4`/`#5` single-node panels; `#3` panel + local CLI. `#4` uses a Go monolith, `#5` separates via a root helper/SSH.
- **Verdict:** rejected as the product architecture; useful only as an internal deployment profile of the chosen hybrid.

## 3. Alternative B — Control Plane + Remote Agents only (centralized-first)

**Shape:** thin central Control Plane with PostgreSQL and message queue; every node (including a single-server install) runs a remote Agent and requires the CP to operate; no standalone profile.

- **Strengths:** clean trust boundary; scales to many nodes; consistent remote operations; offline cache can be designed once; strong model for Mode B.
- **Weaknesses:** violates "Mode A must not require an external central controller"; single-server users carry Postgres/broker/network complexity; a CP outage is on the critical path unless offline behavior is extensive; enrollment/PKI required even for localhost; harder first-run experience; risk of CP becoming a single point of failure.
- **Evidence/analogue:** `#2` (central Node + Go agents; needs Mongo/Redis/Caddy/Docker) and `#7` (FastAPI/Postgres/Redis + SSH nodes); both are operationally heavy for one server. `#8` shows what happens when central node coordination is insecure.
- **Verdict:** rejected as the sole architecture; its Agent/CP boundary is retained inside the hybrid.

## 4. Alternative C — Microservices + message broker

**Shape:** separate services for auth, users, accounting, certificates, jobs, notifications, agent gateway; gRPC/event bus; separate databases.

- **Strengths:** independent scaling and failure isolation; language flexibility; event-driven.
- **Weaknesses:** high operational and cognitive cost for a small platform; distributed transactions for quota/auth/config apply; more network attack surface; Mode A would need the whole stack or a second implementation; testing/rollback complex; Phase 2 evidence shows simple monorepos (`#9`, `#13`, `#4`) outperform sprawling stacks in auditability.
- **Evidence/analogue:** `#2` (Node + Go agent + probe + updater + Xray, Mongo/Redis/Caddy/Docker) has the broadest features but also a large integration and vulnerability surface; `#9` single Go binary with embedded engine has the strongest tests/security in the set.
- **Verdict:** rejected for baseline; internal module boundaries keep a future extraction path open if real scale demands it (no speculative microservices).

## 5. Alternative D — Hybrid modular monolith + co-located/remote Agent (recommended)

**Shape:** a **modular monolith** Control Plane (Go) owns domain, authz, API, jobs, audit and persistence; all host effects go through a narrow **Agent interface** with two adapters:

1. **Local adapter** (Mode A): same Agent logic running as a separate local process, communicated over a Unix domain socket using the same `/agent/v1` contract, so privileges are separated from the web process.
2. **Remote Agent** (Mode B): same Agent binary on each server, dialing out over mTLS HTTPS long-poll.

Persistence uses the same repository interfaces with SQLite (Mode A) or PostgreSQL (Mode B). The SPA is embedded. CLI binaries call the same application services (local) or `/api/v1` (remote). Operations run through a durable DB-backed operations engine shared by both profiles.

- **Strengths:** one codebase/business logic; standalone is a deployment profile (single process + local agent + SQLite) with no external controller; least privilege because the Control Plane never performs host mutations directly; offline behavior lives in the Agent; Agent protocol is the same in both modes and can be tested locally; centralized scales by adding agents and PostgreSQL; no message broker needed initially; typed operation model supports rollback/audit.
- **Trade-offs:** more than one process in standalone (CP + agent + helper) and an internal RPC boundary; SQLite/PostgreSQL dual-dialect discipline; Agent protocol must be versioned and secured carefully; in-process latency is replaced by local socket latency (negligible relative to core operations); requires a helper for privileged actions.
- **Evidence/analogue:** `#5` shows value of separating host control from the web/container process (but used SSH+sudoers helper); `#9` shows a single Go binary with in-process engine/tests; `#13` shows typed helper-style validation; `#17` shows transactional host apply; `#2`/`#7` show the need for a proper Agent instead of SSH.
- **Verdict:** **recommended**. Detailed in `recommended-architecture.md`, `system-components.md`, `deployment-modes.md`.

## 6. Comparison matrix

Scoring: ● strong, ◐ partial, ○ weak. Qualitative, not benchmarked.

| Criterion | A. Standalone monolith | B. CP + remote Agents only | C. Microservices + broker | D. Hybrid modular monolith + local/remote Agent |
|---|---|---|---|---|
| One codebase for both modes | ○ retrofit needed | ◐ no real standalone | ◐ standalone needs full stack | ● |
| Business-logic reuse across surfaces | ◐ shared in one process but host logic entangled | ● via agent | ◐ distributed | ● shared application layer |
| Offline node behavior | ○ central function in-process; no node cache | ◐ possible but standalone suffers | ◐ event-driven complexity | ● Agent cache/WAL, local decisions |
| Least privilege | ○ root/web process unless helper added | ● | ● | ● helper + unprivileged CP/agent |
| Single-server operational simplicity | ● | ○ Postgres/broker/TLS/PKI required | ○ | ● two services + SQLite, installer-managed |
| Multi-node scalability | ○ | ● | ● | ● (PostgreSQL profile; CP can scale vertically; HA future) |
| Transactional/auditable operations | ◐ | ● | ◐ distributed | ● durable job table + per-node apply/rollback |
| Development cost | ● | ◐ | ○ | ◐ moderate |
| Maintenance cost | ◐ fork risk for Mode B | ◐ | ○ many services | ● one repo, clear modules |
| Deployment complexity | ● | ○ | ○ | ◐ (managed by installer) |
| Testability | ◐ | ● | ◐ | ● contract + local agent adapter + VM e2e |
| Security reviewability | ◐ | ● | ○ | ● narrow API/Agent boundary |
| Alignment with Phase 2 lessons | ◐ would inherit root-panel risk if not careful | ◐ heavy CP | ○ complexity | ● directly addresses T1–T11 |

## 7. Decision and rejected-option triggers

- **Selected:** Alternative D — Hybrid modular monolith with a co-located or remote Agent behind one interface.
- **When to revisit:** if centralized deployments require horizontal Control Plane HA beyond active/passive database failover or sustained event fan-out that a single CP/worker pool cannot handle, the modular boundaries (accounting, notifications, agent gateway) can be extracted without changing external API or Agent contracts. That is a future decision, not part of the baseline.
- **Non-negotiable constraints carried into the recommendation:** official core only; no inbound Agent port required; no root web process; no shell-string host operations; both SQLite and PostgreSQL supported via repository abstraction; no implementation started in Phase 3.
