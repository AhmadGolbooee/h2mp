# Research Progress Log

Project: Hysteria 2 Management Platform — research phase
Workspace: `D:\Project\hy`

## Current status

| Phase | Status | Gate |
|---|---|---|
| Phase 1 — Repository collection, cloning, inventory | **COMPLETE (2026-12-19)** — reviewed and accepted by user | Closed. #14 recorded as UNAVAILABLE per user decision |
| Phase 2 — Full source-code analysis | **COMPLETE (2026-12-19)** — accepted by user | Closed. All 18 reports + 7 aggregates + consolidated report delivered |
| Phase 3 — Product definition, architecture and technical blueprint | **COMPLETE (2026-12-19)** — awaiting user review / approval before implementation | Closed. 17 architecture docs + Phase 3 progress/consolidated report delivered; stop after Phase 3 |
| Phase 4 — Architecture validation and technical risk reduction | **COMPLETE (2026-12-19)** — decision **READY WITH CONDITIONS** | Validation docs + PoCs/results + progress/consolidated report delivered; full implementation NOT STARTED awaiting explicit approval |
| Phase 5 — Implementation planning and gate definition | **COMPLETE (2026-12-19)** — Development Readiness READY (M0 only after explicit approval); Release Readiness NOT READY | 9 planning docs + Phase 5 progress/consolidated report delivered; no production code; `implementation/` remains unused |
| M0 — Foundation and engineering skeleton (implementation) | **COMPLETE (2026-12-19)** — all executable acceptance criteria PASS; `go test -race` **NOT VERIFIED** locally (no C compiler) | M0 skeleton + `research/m0-completion-report.md` + `research/m0-evidence/` delivered; M1 NOT STARTED awaiting explicit approval |
| M1 — Domain Model & Persistence (implementation) | **COMPLETE (2026-12-20)** — M1 scope implemented/tested; `go test -race` **NOT VERIFIED** locally (no C compiler); gates G-B05/G-B14/G-C08/G-C09 partial, G-B13 PASS | Dual-dialect schema/migrations/adapters/contract tests + `research/m1-completion-report.md` + `research/m1-evidence/` delivered; M2 NOT STARTED awaiting explicit approval |
| M2 — Identity, API & Audit (implementation) | **COMPLETE (2026-12-20)** — tests/CI PASS; race NOT VERIFIED (no GCC); gates G-B13/G-B18/G-C12 PASS, others PARTIAL | M2 commits `ad9dbbf`..`7316ea9` + remediation `f74fc83`..`b88d175`; `research/m2-completion-report.md`, `research/m2-remediation-report.md` |
| M3 — Helper & System Operations (implementation) | **COMPLETE (2026-12-20)** — Linux root/systemd/nftables/peercred tests PASS; race NOT VERIFIED; G-C03 PASS others PARTIAL | `research/m3-completion-report.md` + `research/m3-evidence/` |
| M4 — Local Agent & Operations (implementation) | **COMPLETE (2026-12-20)** — portable/CI/Linux tests including real SO_PEERCRED + Agent↔adapter↔helper PASS; race **NOT VERIFIED** (no GCC); G-B10/G-C06 local scaffold PARTIAL, G-B11/G-B12 recorded | Commits `16980fc`, `e78aa39`, `debad45` + report/evidence; `research/m4-completion-report.md`, `research/m4-evidence/`; **M5 NOT STARTED, awaiting explicit approval** |
| M5 - Official Hysteria Core Integration (implementation) | **COMPLETE (2026-12-20)** - pinned reproducible Core build/provenance, typed config/cert/stats foundation, helper/Agent/CP/API lifecycle + real WSL root pinned-Core E2E PASS; race **NOT VERIFIED**; G-B01-B04 PASS, G-C01/C04/G-C06/C07 PARTIAL | Commits `da82223`, `6a80bea`, `7d4079c`, `0342091`, `627e838` + hash-record; `research/m5-completion-report.md`, `research/m5-evidence/`; M6 subsequently authorized |
| M6 - Auth Daemon & User Authentication (implementation) | **COMPLETE (2026-12-21)** - independent h2mp-authd, signed offline snapshots, local CA/TLS trust via SSL_CERT_FILE, URL-userinfo Basic callback, users/credentials/profiles/policies/API, real WSL root pinned-Core E2E PASS; race **NOT VERIFIED**; G-B07/B08/C05 PASS, G-B06/B09/C15/C16 PARTIAL | Commits `d7ba5d7`, `5ed6049`, `84c9278`, `637bd10` + report/evidence; `research/m6-completion-report.md`, `research/m6-evidence/`; **M7 NOT STARTED, awaiting explicit approval** |
| M7 - Accounting & Quota (implementation) | **COMPLETE (2026-12-21)** - traffic accounting, durable Agent WAL, CP ingest/dedupe/rollups/gaps, atomic quotas/reservations, offline authd quota/IPC/reconcile, sessions/kick, migration 0006, real WSL root pinned-Core E2E PASS; race **NOT VERIFIED**; G-B06/B09/G-B24/G-C10/G-C14/G-E04 PASS, G-C15/C16 PARTIAL | Commits `0593c81`, `88e0515`, `1cb612a`, `af2c666`, `2729f3c` + hash-record; `research/m7-preflight-report.md`, `research/m7-completion-report.md`, `research/m7-evidence/`; **M8–M13 NOT STARTED, awaiting explicit approval** |
| M8+ - Later milestones / full implementation | NOT STARTED | Explicit user approval required; do not begin M8 automatically |

## Phase 1 log

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-19 | Created workspace layout (`repositories/`, `research/`, `analysis/`, `comparison/`, `security-audit/`, `architecture/`, `implementation/`, `tests/`, `documentation/`) after confirming `D:\Project\hy` was empty | Done |
| 2026-12-19 | Verified tooling: git 2.56.0.windows.2, Python 3.12.10; `gh` CLI unavailable, used GitHub REST API | Done |
| 2026-12-19 | Full-history clone of all 19 approved URLs (`--no-single-branch`, no depth limit, no execution) | 18 success, 1 failure (#14, HTTP 404) |
| 2026-12-19 | Verified every clone: HEAD SHA + date, `git fsck --connectivity-only`, `git status`, branches/tags counts, submodule + LFS checks | 18/18 fsck clean; 17 clean working trees; #5 has CRLF-only artifact |
| 2026-12-19 | Collected GitHub metadata (stars, forks, licence, fork/parent, archived, language, size, pushed_at) for all 19 | `github-api-raw.json` |
| 2026-12-19 | Collected local git metadata (commits, authors, activity, roots, disk size) | `git-local-raw.json` |
| 2026-12-19 | Cross-repo blob-hash overlap + commit-set analysis | `blob-overlap-raw.json`; lineage conclusions |
| 2026-12-19 | Wrote Phase 1 deliverables | See artifacts below |
| 2026-12-19 | **Stopped** — no Phase 2 source reading performed | — |

## Phase 1 deliverables

| File | Purpose |
|---|---|
| `research/repository-inventory.md` | Master inventory, engine classification, licence flags, per-repo detail cards |
| `research/repository-inventory.json` | Machine-readable inventory, 19 records |
| `research/phase1-cloning-report.md` | Cloning procedure, verification results, failure report, anomalies |
| `research/fork-and-lineage-report.md` | Fork/lineage/duplicate/derivative analysis |
| `research/progress.md` | This log |
| `research/clone-log.txt` | Raw clone output |
| `research/github-api-raw.json` | GitHub API snapshot (2026-12-19) |
| `research/git-local-raw.json` | Local git metadata (original commit timezones) |
| `research/blob-overlap-raw.json` | Pairwise identical-blob overlap |

## Phase 2 log

| Date (UTC) | Group | Action | Result |
|---|---|---|---|
| 2026-12-19 | setup | Created `research/phase2-progress.md` and `research/phase2-file-index.txt` (2,825 tracked files across 18 clones) | Done |
| 2026-12-19 | A | Report #1 `analysis/repos/01-apernet-hysteria.md` | Done |
| 2026-12-19 | B | Reports #2, #3, #4, #5, #6 (`analysis/repos/02…06`) | Done |
| 2026-12-19 | C | Reports #7, #8, #9, #17 (`analysis/repos/07,08,09,17`) | Done |
| 2026-12-19 | D | Reports #10, #11, #12, #13, #15, #16, #18 (`analysis/repos/10…18` excluding #14/#17) | Done |
| 2026-12-19 | E | Report #19 delta vs #3 (`analysis/repos/19-odik3-hysteria2.md`) | Done |
| 2026-12-19 | F | 7 aggregate deliverables + consolidated report (see below) | Done |
| 2026-12-19 | — | **Phase 2 stopped**; no Phase 3 work performed | Awaiting explicit approval |

## Phase 2 deliverables

| File | Purpose |
|---|---|
| `analysis/repos/*.md` (18 files) | Per-repository technical reports (#1–#13, #15–#19; #14 UNAVAILABLE) |
| `analysis/feature-extraction.md` | 50 canonical features with status/evidence/flow/deps/limits/security/quality/reusability/recommendation |
| `analysis/architecture-comparison.md` | Archetypes, confirmed runtime data plane, control/data plane, layered comparison, lessons |
| `analysis/dependency-analysis.md` | Manifests, pinning, external binaries, supply chain, licence exposure |
| `analysis/core-vs-panel-capabilities.md` | Core provisions/gaps, integration mechanisms, traffic-accounting comparison, ownership boundary |
| `analysis/duplicate-and-fork-analysis.md` | Blitz lineage, s-ui fork, evozi→flame1ce, shared upstream wrappers, licence consequences |
| `comparison/feature-matrix.md` | 16-column capability matrix + Blitz lineage delta table |
| `security-audit/initial-findings.md` | 151 ID-tracked findings (5C/31H/51M/42L/22I) + narrative reports, systemic themes, positive practices |
| `research/phase2-consolidated-report.md` | Consolidated Phase 2 report, headline findings, open questions, gate statement |
| `research/phase2-progress.md` | Batch plan, per-repo index, log, remaining work, open questions |

## Phase 3 log

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-19 | User explicitly approved Phase 3 (product definition, architecture, technical blueprint) after Phase 2 acceptance | Started |
| 2026-12-19 | Defined product scope, priority model and PRD for all 50 features | `product-scope.md`, `feature-priorities.md`, `product-requirements.md` |
| 2026-12-19 | Evaluated architecture alternatives A–D; selected Alternative D (hybrid modular monolith CP + Agent) | `architecture-alternatives.md`, `recommended-architecture.md` |
| 2026-12-19 | Defined components, deployment modes, data model, agent protocol, API specification | `system-components.md`, `deployment-modes.md`, `data-model.md`, `agent-protocol.md`, `api-specification.md` |
| 2026-12-19 | Defined security architecture and finding-by-finding remediation/test plan | `security-architecture.md`, `security-remediation-plan.md` |
| 2026-12-19 | Evaluated technologies and recorded ADR-001..015 | `technology-evaluation.md`, `technology-decisions.md` |
| 2026-12-19 | Defined dependency-aware roadmap, acceptance criteria and open questions | `implementation-roadmap.md`, `acceptance-criteria.md`, `open-questions.md` |
| 2026-12-19 | Wrote Phase 3 progress/consolidated report and updated this master log | `research/phase3-progress.md`, `research/phase3-consolidated-report.md` |
| 2026-12-19 | **Phase 3 stopped**; no Phase 4/implementation work performed | Awaiting explicit approval |

## Phase 3 deliverables

| File | Purpose |
|---|---|
| `architecture/product-scope.md` | Vision, principles, personas, in/out scope, excluded list, deployment profiles, MCPR definition, success criteria |
| `architecture/feature-priorities.md` | Prioritisation model, summary counts (P0 21 / P1 17 / P2 7 / P3 5), 50-row table, MCPR = 38 |
| `architecture/product-requirements.md` | Full PRD for all 50 features with all required fields |
| `architecture/architecture-alternatives.md` | Alternatives A–D, criteria, comparison, decision, revisit triggers |
| `architecture/recommended-architecture.md` | Recommended design, diagrams, module boundaries, flows, operations engine, tenancy, failure domains |
| `architecture/system-components.md` | Component responsibilities/boundaries, interfaces, prohibitions |
| `architecture/deployment-modes.md` | Standalone/centralized topologies, layouts, bootstrap, offline behavior, `h2mp-authd` unit refinement |
| `architecture/data-model.md` | Conceptual entities, constraints, retention, sensitive fields, indexes, tenancy, admin vs client user |
| `architecture/agent-protocol.md` | Transport comparison, mTLS HTTPS long-poll, enrollment, schemas, replay, offline, versioning, tests |
| `architecture/api-specification.md` | Conventions, auth, errors, pagination, idempotency, endpoints, examples, CLI parity, public endpoints |
| `architecture/security-architecture.md` | Trust boundaries, T1–T11 controls, RBAC, auth/session/2FA/API keys, crypto, TLS, network, audit, updates, backups |
| `architecture/security-remediation-plan.md` | Mitigation + test requirement for all Critical/High findings and core cautions |
| `architecture/technology-evaluation.md` | Multi-option comparisons and recommendations |
| `architecture/technology-decisions.md` | ADR-001..015 |
| `architecture/implementation-roadmap.md` | M0–M12 dependency-aware roadmap, no time estimates |
| `architecture/acceptance-criteria.md` | Global/security/per-feature criteria, release gates, traceability |
| `architecture/open-questions.md` | 32 open questions with proposed defaults, decision milestones, risks |
| `research/phase3-consolidated-report.md` | Phase 3 consolidated report, decisions, unresolved issues, gate statement |
| `research/phase3-progress.md` | Phase 3 deliverable checklist, log, decisions, open questions |

## Key Phase 1 decisions

1. **Repository selection is strictly the approved list.** No extra repository was cloned and no substitute was used for the failed #14 (including `Ptechgithub/sing-box`, which is a different project).
2. **Clone directory naming:** `repositories/<Owner>-<Repo>`; no repository contents, branches, or metadata were altered after clone.
3. **Status is activity-based**, computed from default-branch HEAD commit dates relative to 2026-12-19 (see inventory §1), never from stars or README claims.
4. **README claims are recorded as claims.** "Official binary", "sing-box", "multi-protocol" classifications in Phase 1 come from metadata + file-level references and are provisional until Phase 2 verifies actual execution flow.
5. **Blitz lineage consolidated.** ReturnFI/Blitz + Odik3/Hysteria2 + 0xd5f/ANY are one GPL-3.0 code family for feature-counting. Odik3 has 0 unique commits; 0xd5f/ANY is a declared derivative with re-initialised history.
6. **Unlicensed repos are reference-only.** `acidmiku/z_panel`, `georgetime1970/Hysteria2`, `flame1ce/hysteria2-install`, `evozi/hysteria-install` must not have code copied or reused until licensing is resolved.

## Open items / questions for the user

1. ~~#14 `Ptechgithub/hysteria-install` is unavailable (404).~~ **Resolved by user:** mark as **UNAVAILABLE**; do not search for or clone an unapproved substitute.
2. ~~Confirm that Phase 2 should begin.~~ **Resolved by user:** Phase 2 explicitly approved (18 clones, static inspection only, no execution).
3. Optional (not approved, not done): adding upstream `alireza0/s-ui` to verify 2s-ui's declared lineage.

Phase 2 progress, per-group findings, and remaining work are tracked in `research/phase2-progress.md`.
4. ~~Complete Phase 2 source-code analysis.~~ **Resolved:** Phase 2 COMPLETE (2026-12-19); consolidated report at `research/phase2-consolidated-report.md`.
5. Optional (not approved, not done): clone upstream `alireza0/s-ui` to measure `#9`'s exact derivation; dynamic testing of static-analysis open questions.
6. ~~Begin Phase 3.~~ **Resolved by user:** Phase 3 explicitly approved and completed (2026-12-19). Consolidated report at `research/phase3-consolidated-report.md`; architecture blueprint in `architecture/` (17 documents). **Phase 4/implementation NOT STARTED** — awaiting explicit user approval.
7. Open Phase 3 questions (32 items) are tracked in `architecture/open-questions.md`; key gates: licence/trademark (OQ-01), distro matrix (OQ-02), core `hysteria check` semantics (OQ-06), offline TTL/quota policy (OQ-07), loopback TLS trust (OQ-08), authd cardinality (OQ-13), key custody (OQ-14/15), CP HA scope (OQ-17), scale targets (OQ-28).

## Guardrails (updated for Phase 4)

- Phase 1–3 guardrail was static-only inspection; **Phase 4 explicitly permitted isolated PoCs and controlled tests** in `validation-poc/` against the pinned official core and runtime primitives; that execution has now occurred and is recorded in `research/phase4-progress.md`.
- Research repositories (including `repositories/apernet-hysteria`) remain untouched; official source was exported read-only with `git archive` into OS temp for the WP2 build. No cloned source files were modified.
- Do not copy code before licence review; no code copied from GPL-3.0 or unlicensed Phase 2 repositories; no sing-box linkage; official core only.
- No full product implementation, no production database, no service deployment, no real credentials/private keys. `implementation/` remains unused.
- Phase 3 acceptance criteria and remediation tests were planned requirements; Phase 4 executed isolated PoCs only and did not validate the full product. Remaining tests are milestone/release gates in `architecture/validation/implementation-readiness.md`.

## Phase 3 outcome

- **Phase 3 COMPLETE (2026-12-19).** Product definition, architecture and technical blueprint delivered.
- Chosen architecture: **Alternative D — Hybrid modular monolith Control Plane + Agent** (local Unix socket in Mode A; remote mTLS HTTPS long-poll in Mode B); Go codebase (`h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, `h2mp` CLI); SQLite WAL / PostgreSQL; Vue 3 embedded SPA.
- Priorities: **P0 21 / P1 17 / P2 7 / P3 5**; **MCPR = 38 features (P0+P1)**.
- Security: every Critical (5) and High (31 ID + narrative High items) Phase 2 finding mapped to a design mitigation and a test requirement (`security-remediation-plan.md`).
- **Phase 4 / implementation: NOT STARTED.** Stop and await explicit user approval.

## Phase 4 log

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-19 | Read pinned official core source and built exported source to Linux amd64 temp binary (Go 1.27.3, `CGO_ENABLED=0`) | Official pin unchanged; repo untouched |
| 2026-12-19 | WP1 licence scan + name/trademark web screen + obligations review | MIT official core; 83 binary deps incl. GPL-3.0 `sagernet/sing` + `sing-tun`, MPL-2.0 3; H2MP company-name conflicts; no legal clearance claimed |
| 2026-12-19 | WP2 official core controlled tests (`wp2_core_results.json`) | Startup-only validation (no `check`), callback `{addr,auth,tx}`, stats/online/kick/TLS/mTLS/update-check/reload behavior recorded |
| 2026-12-19 | WP3 Agent mTLS/enrollment/long-poll/dedupe/rotation/revocation PoC | 14/14 summary assertions true |
| 2026-12-19 | WP4 helper Unix-socket typed RPC/peercred/path/no-shell PoC (unprivileged) | Passed logic tests; root systemctl/nftables unvalidated |
| 2026-12-19 | WP5 accounting/SQLite WAL dedupe/reset/gap/WAL/crash PoC | All scenarios matched expected totals |
| 2026-12-19 | WP6 offline policy/expiry/quota/clock-skew/reconciliation PoC | Fail-closed TTL, quota, conflict-hold/reconcile behavior validated |
| 2026-12-19 | WP7 SQLite + portable PostgreSQL 16.2 database PoCs | Invariants/migrations/concurrency/backup/recovery validated on subset schema |
| 2026-12-19 | WP8 encrypted backup/restore/rotation PoC | Clean/partial/rollback/tamper/rotation passed; Windows POSIX mode limitation recorded |
| 2026-12-19 | WP9 security review mapping | All 5 Critical + 31 ID High + 13 narrative High + T11 mapped with evidence/status; gaps explicit |
| 2026-12-19 | WP10 ADR matrix + change log + readiness | **READY WITH CONDITIONS**; 7 Validated, 1 Validated with modifications, 0 Rejected, 0 Deferred, 7 Require additional evidence; 10 architecture doc edits recorded |
| 2026-12-19 | Wrote 10 validation docs + progress/consolidated reports | See below |
| 2026-12-19 | **Phase 4 stopped**; no implementation started | **Full implementation NOT STARTED awaiting explicit user approval** |

## Phase 4 deliverables

| File | Purpose |
|---|---|
| `architecture/validation/core-validation.md` | WP2 official core validation results and caveats |
| `architecture/validation/agent-poc.md` | WP3 Agent protocol PoC validation |
| `architecture/validation/helper-poc.md` | WP4 helper PoC validation and limitations |
| `architecture/validation/accounting-validation.md` | WP5 traffic accounting validation |
| `architecture/validation/offline-policy.md` | WP6 offline policy/quota/clock-skew validation |
| `architecture/validation/database-validation.md` | WP7 SQLite WAL and PostgreSQL validation |
| `architecture/validation/backup-recovery.md` | WP8 encrypted backup/restore/rotation validation |
| `architecture/validation/security-review.md` | WP9 Critical/High finding mapping and status |
| `architecture/validation/adr-validation-matrix.md` | WP10 ADR status matrix + architecture change log |
| `architecture/validation/implementation-readiness.md` | WP10/WP1 readiness decision, licensing/identity findings, conditions |
| `research/phase4-progress.md` | WP tracker, environment facts, execution log |
| `research/phase4-consolidated-report.md` | Phase 4 consolidated report |
| `validation-poc/**` | Isolated PoC scripts and `results/*.json`/logs (not production code) |

## Phase 4 outcome

- **Phase 4 COMPLETE (2026-12-19). Readiness decision: READY WITH CONDITIONS.**
- Official core behavior validated at pinned commit; key architectural mechanisms validated in isolated PoCs; no ADR rejected/deferred; architecture changes evidence-backed and logged.
- **Full implementation NOT STARTED.** Awaiting explicit user approval; conditions must be met at their milestone/release gates.

## Phase 5 log

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-19 | Read Phase 3 architecture + Phase 4 validation/PoC evidence directly; reconciled inconsistencies R-01..R-15 | `architecture/implementation/phase-reconciliation.md` |
| 2026-12-19 | WP2 gate matrix (A–E) with full fields and Phase 4 gap cross-check | `gate-matrix.md`: A=0, B=24, C=19, D=12, E=12 |
| 2026-12-19 | WP3 component strategy for 24 components | `component-strategy.md` (C01–C24) |
| 2026-12-19 | WP4 milestone + component Mermaid dependency graphs and development order | `dependency-graph.md` |
| 2026-12-19 | WP5 redesigned milestone plan M0–M13 + optional post-MCPR | `milestone-plan.md` |
| 2026-12-19 | WP6 testing/quality strategy incl. all Phase 4 gap closures and mandatory evidence | `testing-strategy.md` |
| 2026-12-19 | WP7 security implementation plan preserving all Critical/High/T11 IDs | `security-implementation-plan.md` (5 C + 31 ID H + 13 narrative H + T11, S-01..S-13) |
| 2026-12-19 | WP8 first milestone M0 exact scope, layout, interfaces, acceptance tests, exclusions | `first-milestone-specification.md` |
| 2026-12-19 | WP9 final readiness review (development vs release readiness) | `implementation-readiness.md`: Development READY (M0), Release NOT READY, Category A none, first milestone M0 |
| 2026-12-19 | Wrote Phase 5 progress/consolidated report; updated master progress | `research/phase5-progress.md`, `research/phase5-consolidated-report.md` |
| 2026-12-19 | **Phase 5 stopped**; no production code, deployment, PoC/repo changes | **Implementation NOT STARTED; await explicit user approval** |

## Phase 5 deliverables

| File | Purpose |
|---|---|
| `architecture/implementation/phase-reconciliation.md` | Phase 1–4 reconciliation, inconsistencies, tested vs design vs untested assumptions |
| `architecture/implementation/gate-matrix.md` | Categories A–E gates/risks with justification/actions/tests/criteria |
| `architecture/implementation/component-strategy.md` | 24-component implementation strategy |
| `architecture/implementation/dependency-graph.md` | Mermaid milestone/component graphs, development order, VM/gate dependencies |
| `architecture/implementation/milestone-plan.md` | Implementation-ready M0–M13 milestones + post-MCPR backlog |
| `architecture/implementation/testing-strategy.md` | Full test strategy, Phase 4 gap closure, per-milestone mandatory evidence |
| `architecture/implementation/security-implementation-plan.md` | All Critical/High/T11 findings mapped to implementation tasks/tests/status |
| `architecture/implementation/first-milestone-specification.md` | Exact M0 first milestone scope/acceptance/exclusions |
| `architecture/implementation/implementation-readiness.md` | Development vs Release readiness, blockers, first milestone, remaining gates |
| `research/phase5-progress.md` | WP tracker and execution log |
| `research/phase5-consolidated-report.md` | Phase 5 consolidated report |

## Phase 5 outcome

- **Phase 5 COMPLETE (2026-12-19).**
- **Development Readiness:** READY for controlled implementation starting with **M0 — Foundation and engineering skeleton**, after explicit user approval.
- **Release Readiness:** NOT READY; Mode A requires M0–M11 + G-D01; Mode B/MCPR requires M0–M13 + G-D02–G-D12.
- **Pre-Implementation Blockers:** none (Category A empty).
- **First Recommended Milestone:** M0 (`first-milestone-specification.md`).
- **Remaining Development Gates:** G-B01..G-B24, G-C01..G-C19, plus G-E01..G-E12 accepted-risk confirmations/mitigation tests.
- **Remaining Release Gates:** G-D01..G-D12.
- **No production code or implementation started.** `implementation/` remains unused; existing docs/PoCs/research repos preserved. Stop and await explicit user approval before creating production code.

## M0 execution log (authorized 2026-12-19)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-19 | User explicitly authorized **M0 only** (foundation/engineering skeleton) | Started; M1+ not authorized |
| 2026-12-19 | Preflight read of M0 spec, gate matrix, component strategy, dependency graph, testing/security plans, ADRs, architecture, acceptance criteria | No blocking conflict; scope fixed to M0 |
| 2026-12-19 | Created M0 Go module/workspace + placeholder CLI/version/config/logging/release/domain/store/testutil + docs/scripts/CI template | `implementation/` populated with M0 skeleton only; stdlib only; no DB/API/helper/Agent/authd/core/frontend |
| 2026-12-19 | Ran `gofmt -l .`, `go vet ./...`, `go test -count=1 ./...`, short fuzz, static/secret/provenance tests, build + acceptance | All executable checks PASS; `go test -race ./...` **NOT VERIFIED** locally (no C compiler/gcc; explicit NOT VERIFIED recorded) |
| 2026-12-19 | Built Windows dev + Linux static artifacts and placeholder manifest (ephemeral test key), verified tampered manifest and deliberate failing-test gates | PASS; artifacts hashes/evidence in `research/m0-evidence/` |
| 2026-12-19 | Wrote `research/m0-completion-report.md`; updated `research/progress.md` | M0 COMPLETE; **M1 NOT STARTED; await explicit approval** |

## M0 deliverables

| File | Purpose |
|---|---|
| `implementation/` | M0 Go module, placeholder `h2mp` CLI, internal packages, docs, scripts, CI template, generated `dist/` artifacts (gitignored) |
| `research/m0-completion-report.md` | M0 completion report: scope, files, compliance, deps, commands/results, acceptance matrix, security review, deviations, limitations, M1 dependencies, diff summary |
| `research/m0-evidence/README.md` | Evidence summary and artifact hashes |
| `research/m0-evidence/ci-run.log` | Captured M0 CI gate/acceptance log |

## M0 outcome

- **M0 COMPLETE (2026-12-19)** within authorized scope: foundation and engineering skeleton implemented, built, tested, and documented.
- All executable M0 acceptance checks **PASS**; **`go test -race ./...` NOT VERIFIED** in this environment (Go race detector requires C compiler/gcc, unavailable on Windows host and WSL); must be verified on a Linux/CI runner with gcc.
- No third-party dependencies added; no M1+ functionality; no Phase 1–5 docs/PoCs/research repos modified; no production deployment.
- **M1 NOT STARTED. Stop and await explicit user approval before proceeding.**

## M1 execution log (authorized 2026-12-20)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-20 | User explicitly authorized **M1 only** (Domain Model & Persistence) after accepting M0 | Started; M2+ not authorized |
| 2026-12-20 | Preflight read of milestone/component/gate/testing/security plans, data model, ADRs, architecture, acceptance criteria, M0 report/evidence | M1 scope fixed; no blocking conflict |
| 2026-12-20 | Initialized Git at workspace root; created M0 baseline commit `0548e7b` (`repositories/` excluded via `.git/info/exclude`) | Baseline preserved |
| 2026-12-20 | Added approved drivers `modernc.org/sqlite` v1.64.0 + `github.com/jackc/pgx/v5` v5.13.0; pinned transitive modules; allowlist enforced | Dependency justification recorded |
| 2026-12-20 | Implemented domain model (UUIDv7, validators, entities, state machines, quota windows, audit hash) + crypto (master key `0600`/`0700`, AES-256-GCM envelope/rewrap, keyed HMAC) | Commit `153fffa`; domain/crypto tests PASS |
| 2026-12-20 | Implemented 4 embedded migrations — SQLite/PostgreSQL (42 tables each + ledger), migration runner checksums/newer/rejection/rollback, store contracts, SQLite WAL/backup/locking adapter, PostgreSQL adapter/role template, dual-dialect contract suite | Commit `f6416f8`; SQLite PASS, PostgreSQL 16.2 PASS |
| 2026-12-20 | Updated docs (`persistence.md`, development/provenance/threat-model), migrations README, CI template with PostgreSQL service, static constraints/M1 layout, static-check scripts | Commit `5c42522`; static/constraint/secret/provenance tests PASS |
| 2026-12-20 | Ran `scripts/ci.ps1` (gofmt, vet, unit/integration tests, fuzz, static, M0 regression build/acceptance) | `CI: PASS`; `go test -race` **NOT VERIFIED** (no gcc on host/WSL) |
| 2026-12-20 | Compiled Linux test binaries; ran SQLite/crypto POSIX tests and PostgreSQL 16.2 integration tests in WSL | All PASS (`linux-vm-tests.log`) |
| 2026-12-20 | Wrote `research/m1-completion-report.md`, `research/m1-evidence/README.md`; updated `research/progress.md`; committed M1 docs/evidence | M1 COMPLETE; **M2 NOT STARTED; await explicit approval** |

## M1 deliverables

| File | Purpose |
|---|---|
| `implementation/internal/domain/*` | UUIDv7/errors/validators/entities/state machines/quota windows/audit hashing |
| `implementation/internal/crypto/*` | Master-key custody, AES-256-GCM envelope encryption/rewrap, keyed HMAC |
| `implementation/internal/store/**` | Repository contracts, 4 embedded dual-dialect migrations (42 tables each), SQLite/PostgreSQL adapters, shared contract suite, PostgreSQL role template |
| `implementation/docs/persistence.md` | G-B13/G-B05/G-B14 decisions, schema/migration summary, constraints, limitations |
| `research/m1-completion-report.md` | M1 report: scope, files, schema, DB validation, dependencies, commands, gate statuses, security, limitations, ADR compliance, git refs, M2 dependencies |
| `research/m1-evidence/README.md` | Evidence summary and test status |
| `research/m1-evidence/ci-local.log`, `local-tests-verbose.log`, `linux-vm-tests.log` | Actual local/Linux/PostgreSQL test logs |

## M1 outcome

- **M1 COMPLETE (2026-12-20)** within authorized scope: domain model, persistence schema/migrations, SQLite/PostgreSQL adapters and crypto foundation implemented and tested on both engines.
- Gates: **G-B13 PASS**; **G-B05/G-B14/G-C08/G-C09 PARTIAL** (M1 foundation tests PASS; M2/M3/M11 service/integration/role/retention/startup/backup tests still required); **G-C12/G-C15 NOT STARTED**; no future gates closed prematurely.
- **NOT VERIFIED:** `go test -race ./...` on local host (no C compiler/gcc; must run on Linux CI with gcc); PostgreSQL production packaging/TLS/role/PITR and POSIX CI shell script execution remain later/carried limitations.
- Git: M0 baseline `0548e7b`; M1 commits `153fffa`, `f6416f8`, `5c42522` + M1 docs/evidence commit; no history rewritten/discarded.
- **M2 NOT STARTED. Stop and await explicit user approval.**

## M2 execution log (authorized 2026-12-20)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-20 | User explicitly authorized **M2 — Identity, API & Audit only** after accepting M1 | Started; M3+ not authorized |
| 2026-12-20 | Preflight read of M2 scope, security/API/acceptance docs, gate matrix, M0/M1 code, migrations, tests; wrote `research/m2-preflight-report.md` | No blocking conflict; additive decisions recorded (tenant slug default, G-B18 proxy default, G-B19 retention defaults, 0005 migration, cookie names) |
| 2026-12-20 | Added approved `golang.org/x/crypto` v0.62.0 (Argon2id only under `internal/crypto/`); implemented Argon2id PHC, CSPRNG tokens/API keys, keyed pepper/cursor derivation, TOTP ±1/monotonic helpers | Commit `ad9dbbf`; crypto tests PASS incl. RFC 6238 vectors |
| 2026-12-20 | Added migration `0005_m2_identity_audit` (SQLite+PostgreSQL), domain fields, store interface extensions/adapters for recovery codes, challenges, role replacement, API-key list/mark-used, audit `chain_seq`/Query; fixed migration to drop/recreate append-only triggers around backfill; expanded shared contract suite | Commit `c568fed`; SQLite + PostgreSQL 16.2 contract/migration tests PASS |
| 2026-12-20 | Implemented `internal/app` services: bootstrap/forced change, login/lockout, sessions/CSRF, TOTP/recovery, RBAC/last-owner/role-change revoke, API keys scope intersection/rotation/expiry, audit sanitization/query/signed cursors, idempotency, envelope secret integration/rewrap; G-B19 retention defaults in `internal/config` | Commit `c69a034`; app tests PASS; PostgreSQL TOTP envelope/rewrap test added |
| 2026-12-20 | Implemented `/api/v1` API (strict JSON/problem+json, headers, request IDs, CSRF/Origin, trusted proxies default disabled, rate limits, idempotency, If-Match, cursors, OpenAPI 3.1 route parity) + `internal/server` + `cmd/h2mp-server` with fail-closed master key, loopback default/non-loopback TLS refusal, graceful shutdown, local bootstrap/keygen | Commit `db5ad80`; API/server tests PASS |
| 2026-12-20 | Updated constraint allowlist (scoped net/http/ws/signal + x/crypto), build scripts for `h2mp-server`, docs (`identity-api.md`, persistence/development/provenance/threat-model/CI addenda) | Commit `7316ea9`; static/secret/provenance/layout tests PASS |
| 2026-12-20 | Ran final `scripts/ci.ps1` (gofmt, vet, tests, fuzz, static, build `h2mp`+`h2mp-server`, M0 regressions/acceptance) | `CI: PASS`; race step `NOT VERIFIED` (no gcc on host/WSL) |
| 2026-12-20 | Recompiled Linux test binaries; ran SQLite/crypto POSIX + PostgreSQL 16.2 integration tests in WSL (incl. M2 contracts/backfill/envelope rewrap) | All PASS, `LINUX_TEST_RC=0`, no skips (`linux-sqlite-crypto-postgres.log`) |
| 2026-12-20 | Wrote `research/m2-completion-report.md`, `research/m2-evidence/README.md` + logs; updated `research/progress.md`; committed M2 changes in logical commits | M2 COMPLETE; **M3 NOT STARTED; await explicit approval** |

## M2 deliverables

| File | Purpose |
|---|---|
| `implementation/internal/crypto/{password,token,totp}.go` | Argon2id PHC, CSPRNG token/API key/key derivation, RFC 6238 TOTP with replay counter helpers |
| `implementation/internal/store/migrations/{sqlite,postgres}/0005_m2_identity_audit.sql` | M2 schema forward migration (admin bootstrap fields, audit `chain_seq` + partial unique indexes, recovery codes, TOTP challenges) with trigger-safe backfill |
| `implementation/internal/app/*` | Bootstrap, auth/sessions/CSRF, TOTP/recovery, RBAC, API keys, audit query/redaction, idempotency, cursors, secret integration/rewrap |
| `implementation/internal/api/*` | `/api/v1` handlers, middleware pipeline, RFC 9457 problem+json, OpenAPI 3.1 skeleton + route parity |
| `implementation/internal/server/*`, `implementation/cmd/h2mp-server/` | `h2mp-server` (`serve`, `bootstrap`, `keygen`, `version`), fail-closed master key, loopback/TLS rules, graceful shutdown |
| `implementation/docs/identity-api.md` + doc addenda | M2 auth/RBAC/audit/API/server contract, G-B18/G-B19 decisions/retention defaults, limitations |
| `research/m2-completion-report.md` | M2 completion report, verification table, gate statuses, limitations, git refs |
| `research/m2-evidence/README.md` + logs | Evidence index, commands, Linux/PostgreSQL logs, CI log, race NOT VERIFIED log |

## M2 outcome

- **M2 COMPLETE (2026-12-20)** within authorized scope: secure admin identity/auth, sessions/CSRF/Origin, TOTP + recovery, RBAC/API keys, API middleware/problem format/limits/idempotency/pagination/If-Match, audit service/query/tamper detection, envelope secret integration, `h2mp-server` with SQLite, OpenAPI skeleton.
- Gates: **G-B13 PASS**, **G-B18 PASS**, **G-C12 PASS**; **G-B05/G-B14/G-B19/G-C08/G-C09/G-C15/G-C16 PARTIAL** (M2 tests PASS; remaining scope explicitly recorded in completion report). M3+ gates remain NOT STARTED and were not closed.
- **NOT VERIFIED:** `go test -race ./...` locally (no C compiler/gcc on Windows host or WSL; `go-test-race.log`); PostgreSQL packaging/TLS/non-owner role runtime test; backup/export/diagnostics canaries and retention purge jobs deferred to later milestones.
- Git: preserved M0/M1 history; M2 logical commits `ad9dbbf`, `c568fed`, `c69a034`, `db5ad80`, `7316ea9` + evidence/report commit; no history rewritten/deleted.
- **M3 NOT STARTED. Stop and await explicit user approval.**

## M2 security remediation log (authorized 2026-12-20: F-1 / F-2 only)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-20 | Read fast-verification report/evidence; documented root causes and minimal fix plans in `research/m2-remediation-preflight.md` | Scope limited to F-1/F-2; no ADR/schema/architecture change |
| 2026-12-20 | Fixed F-1: structured canonical idempotency scope (tenant/principal/method/route/concrete path/query) + request fingerprint (body hash/If-Match/If-None-Match), keyed in-process serialization, pending-reservation/complete/release protocol; no schema change | Commit `f74fc83`; regression + cross-handler concurrency + failure retry tests PASS |
| 2026-12-20 | Fixed F-2: delegation authority bounded by caller's effective permissions for role create/update/delete and admin role assignment; tenant role lock for last-owner checks (PG advisory lock, SQLite serialized writes); no schema change | Commit `be0f97c`; escalation, authorized delegation, built-in behavior, SQLite/PostgreSQL concurrent last-owner tests PASS |
| 2026-12-20 | Re-ran original F-1 probe and equivalent F-2 probe; targeted/full tests; static/security; Linux SQLite/crypto/PostgreSQL 16.2; CI | F-1 probe now deletes both roles (second not replayed); F-2 probe returns `forbidden` for escalation and `ok` within authority; all tests PASS; race **NOT VERIFIED** (no gcc on host/WSL) |
| 2026-12-20 | Wrote `research/m2-remediation-report.md`, `research/m2-remediation-evidence/README.md` + logs; updated docs/progress | Remediation COMPLETE within F-1/F-2 scope; gates G-B19/G-C16 remain PARTIAL for unrelated/milestone reasons; **M3 NOT STARTED** |

## M2 remediation outcome

- **F-1 FIXED:** same idempotency key on distinct resource IDs now executes both operations; same operation replays; changed body/If-Match conflicts; concurrent identical requests execute once (including two independent handler instances sharing the DB); failed requests release reservations for retry; one-time-secret responses remain excluded.
- **F-2 FIXED:** `role:write` cannot grant `admin:write` or unheld permissions, cannot modify higher-authority custom roles, and admin:write delegation cannot assign Owner/Admin/Viewer roles beyond caller authority; Owner/Admin/Operator/Viewer/Auditor built-in behavior preserved; last-owner checks serialized on SQLite/PostgreSQL.
- Verification: full Go suite/static/CI PASS; targeted regressions and both probes PASS; Linux/PostgreSQL contract + concurrency PASS; race **NOT VERIFIED** (no GCC/CGO).
- Git: remediation commits `f74fc83`, `be0f97c`; no existing commits rewritten/deleted; **M3 NOT STARTED**.

## M3 execution log (authorized 2026-12-20)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-20 | Read M3 plans/architecture/gates/PoC; wrote `research/m3-preflight-report.md`; established WSL root/systemd/nftables availability | Scope fixed; no ADR change; nftables installed test-only in WSL |
| 2026-12-20 | Implemented helper strict framed RPC, peercred, socket lifecycle, limits, file writes, systemd lifecycle, nftables typed snapshot/plan/apply/rollback, diagnostics, install slice and embedded hardened units | Commit `4aaecbb`; portable + root tests PASS |
| 2026-12-20 | Added helper docs/unit templates/build/test harness, scoped constraints for fixed `os/exec` and `x/sys/unix`, M3 Linux runner; updated development/provenance/threat-model/CI/deploy docs | Commit `5a471de`; static/CI PASS |
| 2026-12-20 | Ran root WSL M3 integration: peercred cross-UID, socket/file/symlink, systemd start/stop/restart/reload/failure/timeout, nftables unrelated v4/v6/NAT preservation + rollback, systemd-analyze, helper log canary, fuzz seeds/short fuzz | PASS; `M3_ROOT_TEST_RC=0`; M2 Linux SQLite/crypto/PostgreSQL regression PASS |
| 2026-12-20 | Ran full Go/CI/static/build; wrote report/evidence and progress | M3 implementation COMPLETE; gates C03 PASS, others PARTIAL due explicit remaining criteria; **M4 NOT STARTED** |

## M3 deliverables

| File | Purpose |
|---|---|
| `implementation/cmd/h2mp-helper/`, `implementation/internal/helper/` | Root helper RPC, peercred/socket, fixed file writes, systemd lifecycle, typed nftables, diagnostics, install slice, units, tests/fuzz |
| `implementation/docs/helper-protocol.md` | Closed RPC operations/errors, privilege boundary, nftables/file/systemd rules, limitations |
| `implementation/scripts/m3-linux-tests.ps1` | Cross-compile + WSL root M3 tests and M2 Linux regression runner |
| `implementation/internal/helper/units/*.service` | Hardened helper/server/instance systemd templates (embedded in binary) |
| `research/m3-preflight-report.md`, `research/m3-completion-report.md`, `research/m3-evidence/README.md` + logs | M3 scope, implementation/evidence, gate and limitation records |

## M3 outcome

- **M3 implementation COMPLETE (2026-12-20)** within authorized helper/system-operation scope: root helper typed RPC, fixed file operations, real systemd lifecycle, nftables dedicated-table foundation, install/unit slice, Linux root harness; no M4+ functionality.
- Gates: **G-C03 PASS**; **G-B17/G-C01/G-C02/G-C04/G-C07 PARTIAL** (root tests pass; remaining full installer/distro matrix, Agent/core integration, posture scanner, full firewall M10, race/long-fuzz criteria remain); G-C15/G-C16 and M2 partials unchanged. No unrelated gate closed.
- **NOT VERIFIED:** `go test -race ./...` (no GCC/CGO); full Debian/RHEL/ARM VM matrix, signed installer/update/uninstall, `install --create-users` execution, long fuzz campaign, full M10 firewall integration.
- Linux root evidence: WSL2 Ubuntu 24.04 root/systemd 255/nftables 1.0.9; M3 root tests and M2 PostgreSQL regression PASS.
- Git: M3 commits `4aaecbb`, `5a471de` + evidence/report commit; history preserved.
- **M4 NOT STARTED. Stop and await explicit user approval.**

## M4 execution log (authorized 2026-12-20)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-20 | Read M4 scope/acceptance, protocol/trust/deployment docs, gate matrix, existing M1–M3 code; wrote `research/m4-preflight-report.md` | Scope fixed; no ADR/schema change; G-B10/B11/B12 contract decisions recorded |
| 2026-12-20 | Implemented frozen `/agent/v1/*` DTOs/strict decoder/hash, closed M4 task registry, operations engine (leases, target lock, idempotency, retries, ack/result dedupe, cancel/retry, audit) and SQLite+PostgreSQL store extensions with shared contract tests | Commit `16980fc`; ops/store/protocol tests PASS |
| 2026-12-20 | Implemented unprivileged `h2mp-agent` runtime (strict config, identity/journal/audit buffer/desired-state cache, helper integration, backoff, status/logging), Mode A CP adapter (`SO_PEERCRED`, request integrity/replay/limits/poll cap), operations API and server socket wiring | Commit `e78aa39`; agent/agentgw/api/server tests PASS |
| 2026-12-20 | Added `h2mp-agent.service`, helper/server unit/runtime-dir coherence, install agent state dir, build scripts for agent, `scripts/m4-linux-tests.ps1`, constraint scope updates and `docs/agent-operations.md`/development M4 section | Commit `debad45`; static/constraints/unit security PASS (agent 2.6, helper 3.8, server 4.6) |
| 2026-12-20 | Ran gofmt/vet/full Windows suite, `scripts/ci.ps1`, agentproto short fuzz, WSL Linux M4 tests (portable + real root peercred/helper e2e), M2/M3 Linux regression (incl. M4 contracts on PostgreSQL 16.2), systemd-analyze | All executable checks PASS; race **NOT VERIFIED** (no GCC/CGO) |
| 2026-12-20 | Wrote `research/m4-completion-report.md`, `research/m4-evidence/README.md` + logs; updated `research/progress.md`; committed evidence/report | M4 COMPLETE; **M5 NOT STARTED; await explicit approval** |

## M4 deliverables

| File | Purpose |
|---|---|
| `implementation/internal/agentproto/` | Frozen canonical `/agent/v1/*` DTOs, strict JSON decoder, request/body hash, closed problem/error classes, protocol tests/fuzz |
| `implementation/internal/ops/` | Closed task registry and durable operations engine + state/lease/retry/idempotency/concurrency/audit tests |
| `implementation/internal/domain/agent.go`, store extensions (`store.go`, sqlite/postgres `repositories.go`, `storetest/contract_m4.go`) | Local Mode A identity and task/assignment query/update contracts; no schema migration |
| `implementation/internal/agent/`, `implementation/cmd/h2mp-agent/` | Unprivileged Agent CLI/runtime: config, identity, journal, audit buffer, desired-state cache, helper client integration, protocol client, status/logging, tests |
| `implementation/internal/agentgw/` | Mode A local CP adapter over Unix socket with Linux `SO_PEERCRED`, request integrity/replay, bounds, poll concurrency, tests |
| `implementation/internal/api/handlers_operations.go`, `internal/app/service.go`, `internal/server/{server,cli}.go` | Shared ops engine, operations history/cancel/retry API, optional local Agent socket wiring/flags |
| `implementation/internal/helper/units/h2mp-agent.service`, updated helper/server units, `internal/helper/install.go`, build scripts, `scripts/m4-linux-tests.ps1` | Standalone unit/build/test harness integration |
| `implementation/internal/helper/m4_integration_linux_test.go` | WSL root end-to-end Agent↔adapter↔helper + real cross-UID peercred tests |
| `implementation/docs/agent-operations.md`, `implementation/docs/development.md` | M4 protocol/operations/Agent/config/security/deployment contract and development guide |
| `research/m4-preflight-report.md`, `research/m4-completion-report.md`, `research/m4-evidence/README.md` + logs | M4 scope/decisions, implementation report, evidence index and logs |

## M4 outcome

- **M4 COMPLETE (2026-12-20)** within authorized local Agent & operations scope: Mode A Unix-socket Agent runtime, real `SO_PEERCRED` adapter, durable operations engine, closed typed test tasks via M3 helper, step journal/desired-state cache/audit buffer, operations API/history/audit, standalone unit/build/docs and Linux root harness.
- Gates: **G-B10 PARTIAL** (canonical DTO/replay/skew contract frozen + local tests; remote signed/mTLS M12 remains), **G-B11 PARTIAL/NOT VERIFIED** and **G-B12 PARTIAL** (policy recorded; remote PKI/proxy tests M12), **G-C06 PARTIAL** (Go protocol scaffold + local peercred/poll/ack/result/dedupe/crash tests PASS; full remote WP3 matrix M12), G-C15/G-C16 PARTIAL unchanged/improved, prior M0–M3 statuses preserved; no unrelated gate closed.
- **NOT VERIFIED:** `go test -race ./...` (no GCC/CGO); M12 remote mTLS/enrollment/rotation/revocation/proxy matrix; production installer/user creation/distro matrix; long fuzz campaigns; M5+ product task semantics.
- Linux evidence: WSL2 Ubuntu 24.04 root/systemd 255/nftables 1.0.9; M4 Linux portable + root integration PASS (real helper ping/diagnostics/echo + canary + cross-UID peercred); M2/M3 regression PASS incl. M4 SQLite/PostgreSQL contract suite.
- Git: M4 commits `16980fc`, `e78aa39`, `debad45`, `1371543` + hash-record follow-up commit; prior history preserved; untracked M2 fast-verification files preserved untouched.
- **M5 NOT STARTED. Stop and await explicit user approval.**

## M5 execution log (authorized 2026-12-20/21)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-20 | Read M5 plan/gates/architecture/WP2 Core evidence and pinned source; verified exact source pin and recorded reproducible build/hash/protocol/config/lifecycle/security design in `research/m5-preflight-report.md` | Scope fixed; no ADR/schema change; source label discrepancy recorded without replacing pin |
| 2026-12-20 | Implemented `internal/core` pin/verifier, strict typed config model/renderer/invariants, self-signed ECDSA cert slice, encrypted document helpers, loopback-only read-only `/traffic` client; added reproducible `scripts/build-core.ps1`/`build-core.sh` | Commit `da82223`; two independent builds identical SHA-256 `a6890bfd...db2`, size 25313440, `hysteria version` v2.14.1/pin metadata PASS |
| 2026-12-20 | Extended helper with fixed-path `core.config.write`/`core.cert.write`, `core.binary.verify`, core UID/GID ownership flags, `install-core`, MainPID status, `reset-failed` recovery; updated `h2mp-instance@.service` (hysteria user, update-check disabled, no CP/Agent dependency) and install `hysteria` user | Commit `6a80bea`; helper portable + M5 root file-mode/symlink/digest/tamper tests PASS |
| 2026-12-20 | Implemented M5 domain/store repositories (SQLite+PostgreSQL, no migration), ops M5 tasks/preconditions/terminal hook, CP instance service + encrypted revisions + desired-state provider + additive instances/meta API, Agent M5 executor with rollback/cert-hot-reload/health checks, adapter desired-state endpoint and tests | Commit `7d4079c`; portable core/ops/app/api/agent/agentgw/server/store tests PASS |
| 2026-12-20 | Added `docs/core-integration.md`, development/provenance updates, constraint allowlist/required layout updates, `scripts/m5-linux-tests.ps1` | Commit `0342091`; static/secret/provenance/constraints PASS |
| 2026-12-20/21 | Ran reproducible Core builds/version, gofmt/vet/full Windows suite/`scripts/ci.ps1`, M5 Linux portable + WSL root real pinned-Core E2E, M4/M3 Linux regressions (SQLite/PostgreSQL M5 contracts), systemd-analyze | All executable checks PASS; race **NOT VERIFIED** (no GCC/CGO); evidence captured in `research/m5-evidence/` |
| 2026-12-21 | Wrote `research/m5-completion-report.md`, `research/m5-evidence/README.md`, updated progress; committed evidence/report | M5 COMPLETE; **M6 NOT STARTED; await explicit approval** |

## M5 deliverables

| File | Purpose |
|---|---|
| `implementation/internal/core/` | Pinned official Core metadata/verifier, strict typed M5 config model/renderer/invariants, self-signed ECDSA cert slice, encrypted document helpers, loopback-only read-only `/traffic` stats client, tests |
| `implementation/scripts/{build-core.ps1,build-core.sh,m5-linux-tests.ps1}` | Reproducible pinned Core build with SHA/size verification; M5 Linux portable/root harness |
| `implementation/internal/helper/{core_linux.go,core_other.go,...}`, `cmd/h2mp-helper/main.go`, units/install | Fixed-path core config/cert writes with hysteria ownership/modes, `core.binary.verify`, `install-core`, MainPID/reset-failed lifecycle support, hardened instance unit |
| `implementation/internal/domain/core.go`, store repos/contracts | Core version/instance/configuration entities and SQLite+PostgreSQL repositories; no schema migration |
| `implementation/internal/ops/` | Closed M5 task registry (`core.config.apply`, `core.instance.*`), `expected_config_sha256` preconditions, terminal hook for atomic instance/config state update |
| `implementation/internal/app/instances.go`, `internal/api/handlers_instances.go`, `routes.go` | Encrypted config revision service, core catalog seed, desired-state provider, apply/lifecycle actions, additive API endpoints + redaction |
| `implementation/internal/agent/{m5_core.go,client.go,runtime.go}`, `internal/agentgw/*`, `internal/agentproto/protocol.go` | Desired-state endpoint/client, typed M5 Agent execution, helper writes/health/rollback/cert hot-reload, tests |
| `implementation/internal/helper/m5_integration_linux_test.go` | WSL root helper core-op/binary tamper tests + real pinned-Core E2E with systemd/official client/loopback stats/rollback/lifecycle/recovery/CP-stop survival/canaries |
| `implementation/docs/core-integration.md`, `docs/development.md`, `docs/provenance-and-dependencies.md` | M5 Core pin/provenance/config/lifecycle/security/API contract, dependency/licence inventory and limitations |
| `research/m5-preflight-report.md`, `research/m5-completion-report.md`, `research/m5-evidence/README.md` + logs | M5 scope/decisions, completion report, evidence index and logs |

## M5 outcome

- **M5 COMPLETE (2026-12-20)** within authorized official Core integration scope: reproducible pinned official Core binary build/verification/install, strict typed config generation/encrypted revisions, self-signed cert slice, fixed helper ownership/modes, real systemd per-instance unit, Agent/CP desired-state + config apply/rollback/lifecycle/status, loopback read-only stats foundation, additive instance API and audit.
- Gates: **G-B01 PASS**, **G-B02 PASS** (M5 invariants/runtime/unit tests; host-wide posture scanner remains OPS-07/M11), **G-B03 PASS** (policy documented; official client CA+`insecure:false` echo PASS; WP2 wrong-CA/pin evidence retained; client profile rendering M8), **G-B04 PASS** (exact pin, reproducible identical hash/size, metadata/version, install/verify/tamper tests). **G-C01 PARTIAL** and **G-C04 PARTIAL** (M5 real Core lifecycle/file-mode evidence PASS; full distro/installer VM matrix and standalone posture scanner remain M11/release). G-C05 NOT VERIFIED/PARTIAL (M6 authd), G-C06/G-C07/C15/C16 remain PARTIAL with M5 improvements; prior M0–M4 statuses preserved; no unrelated gate closed.
- **NOT VERIFIED:** `go test -race ./...` (no GCC/CGO); M6 authd HTTPS callback; M7 accounting/quota/session/kick/dump; remote M12 matrix; production installer/signed release/update/distro matrix; long fuzz/posture scanner.
- Real pinned-Core WSL root E2E PASS: official client payload echo, loopback `/traffic` exact auth/401/non-loopback refusal, startup-failure rollback, first-apply failure no-orphan, restart/stop/start/status, SIGKILL recovery, Core survival with CP/Agent/helper stopped, hysteria UID/update-check disable, secret canaries, audit chain.
- Git: M5 commits `da82223`, `6a80bea`, `7d4079c`, `0342091`, `627e838` + hash-record follow-up commit; prior history preserved; untracked M2 fast-verification files preserved untouched.
- **M6 subsequently authorized and completed; see below.**

## M6 execution log (authorized 2026-12-21)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-21 | Completed M6 preflight against architecture/ADRs/M0–M5 implementation/pinned Core callback source; recorded blockers and four decisions in `research/m6-preflight-report.md`; stopped before code | User explicitly approved 1-A URL userinfo Basic, 2-A instance-scoped TLS via `SSL_CERT_FILE`, 3-A offline policy TTL 900/skew 60/fail-closed/existing continue and M6 quota exclusion, 4-A one unit per node with per-instance listeners |
| 2026-12-21 | Implemented independent `h2mp-authd` (strict config, control socket, per-instance HTTPS listeners, exact Core callback, Argon2id/HMAC verifier, Ed25519 signed snapshots, TTL/skew/monotonic/rollback/safe replacement, local CA/per-instance certs/renewal, rate limit/concurrency, bounded audit queue, CP decision/audit clients), tests | Commit `d7ba5d7`; authd portable/Linux tests PASS (snapshot/PKI/daemon isolation/concurrency/rate limit/CP fallback) |
| 2026-12-21 | Implemented M6 domain/store (SQLite+PostgreSQL, no migration), users/credentials/profiles/policies services/API, port allocation, signed state builder/audit ingest, URL-userinfo callback generation/redaction, CP live decision, M6 callback URL validation/tests | Commit `5ed6049`; API/app/store/core tests PASS; M6 dual-dialect contract PASS |
| 2026-12-21 | Wired CP authd internal socket/peercred, coordinator sync loop/EnsureInstance readiness, server flags/unit updates, authd unit/user/install, build scripts, M6 Linux harness, docs/constraints | Commit `84c9278`; real pinned-Core E2E PASS (valid auth, wrong secret/SAN/expired/wrong CA fail, restore, two-instance isolation, offline TTL/expiry, Agent/CP/authd independence, existing tunnel continuity, audit/canaries) |
| 2026-12-21 | Expanded actual Core E2E for wrong callback secret/wrong SAN/expired certificate; ran gofmt/vet/full Windows suite/`scripts/ci.ps1`, M6 Linux harness, M5/M4/M3 Linux regressions (SQLite/PostgreSQL M6 contracts), systemd-analyze, race attempt, core reproducibility/version | Commit `637bd10`; all executable checks PASS; race **NOT VERIFIED** (no GCC/CGO); evidence under `research/m6-evidence/` |
| 2026-12-21 | Wrote `research/m6-completion-report.md`, `research/m6-evidence/README.md`, updated progress; committed evidence/report | M6 COMPLETE; **M7 NOT STARTED; await explicit approval** |

## M6 deliverables

| File | Purpose |
|---|---|
| `implementation/cmd/h2mp-authd/`, `implementation/internal/authd/` | Independent unprivileged auth daemon: strict config, per-instance HTTPS listeners, exact Core callback decoder/decision, Ed25519 signed snapshots/offline policy, local CA/per-instance certs, rate limit/concurrency, control socket, CP clients, bounded audit queue, tests |
| `implementation/internal/domain/authd.go`, `internal/store/{sqlite,postgres}/authd.go`, `storetest/contract_m6.go` | Client user/credential/access profile/auth policy/port allocation entities and repositories on existing tables; SQLite+PostgreSQL contracts; no migration |
| `implementation/internal/app/{authd,instances_m6}.go`, `internal/api/{handlers_users.go,routes.go}` | User/credential/profile/policy services and API, live CP decision, signed state builder, audit ingest, URL userinfo callback/port allocation and redaction |
| `implementation/internal/core/{config,callback}.go`, `internal/server/authd_internal.go`, `internal/server/{server,cli}.go` | Callback URL validation/redaction, CP authd internal socket/peercred, coordinator state push/readiness, server flags |
| `implementation/internal/helper/{install.go,units/h2mp-authd.service,units/h2mp-instance@.service,units/h2mp-server.service}`, `internal/helper/m6_integration_linux_test.go` | Authd unit/user/install, instance `SSL_CERT_FILE` trust, server authd flags, real pinned-Core + authd + Agent + helper + systemd E2E |
| `implementation/scripts/m6-linux-tests.ps1`, `scripts/{build.ps1,build.sh}`, `docs/authd.md`, `docs/{development.md,provenance-and-dependencies.md}`, `internal/testutil/repo_constraints_test.go` | M6 Linux harness, binary builds, authd/callback/offline/listener docs, dependency/provenance updates, constraints |
| `research/m6-preflight-report.md`, `research/m6-completion-report.md`, `research/m6-evidence/README.md` + logs | Approved decisions/preflight, 21-section completion report, evidence index and logs |

## M6 outcome

- **M6 COMPLETE (2026-12-21)** within authorized scope: independent unprivileged `h2mp-authd` per node with per-instance loopback HTTPS listeners; URL userinfo -> Basic Authorization verified with actual pinned Core; local CA/per-instance certs trusted only via `SSL_CERT_FILE`; signed offline snapshots with TTL 900 s/skew 60 s/monotonic rollback guard/safe replacement; user/credential/profile/policy CRUD and one-time credential management (Argon2id for human passwords, encrypted CSPRNG credentials + keyed HMAC); live CP decision and offline fallback; auth decision audit integration; additive API/unit/docs/tests.
- Gates: **G-B07 PASS**, **G-B08 PASS**, **G-C05 PASS**; **G-B06 PARTIAL** (quota calculation/reservation/overrun tests remain M7), **G-B09 PARTIAL** (approved defaults encoded/tested; quota reservation/overrun/conflict-reconciliation criteria remain M7), **G-C15 PARTIAL** (M6 canary coverage; full product backups/exports/diagnostics later), **G-C16 PARTIAL** (M6 API RBAC/CSRF/tenant tests; CLI/UI/step-up M8/M9). G-C01/C04/C06/C07 and prior M0–M5 statuses preserved; no M7+ gate closed.
- **NOT VERIFIED:** `go test -race ./...` (no GCC/CGO); M7 accounting/quota/session/kick; M8 subscriptions/CLI; M9 frontend; M10 ACME/firewall/panel TLS; M12 remote CP/mTLS/multi-server; production installer/distro VM matrix/signed release/long fuzz/posture scanner (M11/M13).
- Real pinned-Core WSL root E2E PASS: valid Basic/URL userinfo auth, wrong Core callback secret/SAN/expired cert/wrong CA rejection and restore, direct callback contract matrix, loopback-only listener, two-instance port/secret/cert/snapshot isolation, CP-stop offline TTL 900 vs 1 expiry, existing tunnel continuity after authd stop, new auth fail-closed with authd down, authd restart from cache with CP down, Agent stop/restart independence, UID/CA/file mode checks, audit chain/canaries.
- Git: M6 commits `d7ba5d7`, `5ed6049`, `84c9278`, `637bd10`, `24bb76c` + hash-record follow-up commit; prior history preserved; untracked M2 fast-verification files preserved untouched.
- **M7 NOT STARTED. Stop and await explicit user approval.**

## M7 execution log (authorized 2026-12-21)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-21 | Completed mandatory M7 preflight (`research/m7-preflight-report.md`) against M7 plan/gates/architecture/WP5/WP6/pinned Core/M5-M6 code; stopped before implementation due undefined quota/reservation/offline/gap/kick policy | Exact decisions requested; no implementation code changed |
| 2026-12-21 | User recorded all ten decisions (tx+rx shared quota, 64 MiB reservation/10 min TTL/5 min renew, held uncertain, atomic multi-quota, disable>block_auth>notify_only, offline signed baseline+Agent deltas+reservations, gap fail-closed, internal `/online`/`/kick` no `/dump/streams`, RFC3339 UTC anchor, forward-only migration 0006) | Decisions recorded in `research/m7-preflight-report.md` §15; implementation authorized M7 only |
| 2026-12-21 | Added migration 0006 (SQLite/PostgreSQL), M7 domain/accounting types/evaluation/hash, dual-dialect accounting repositories and shared `M7AccountingQuotaContracts`; added M6→M7 migration and SQLite backup/restore tests | Migration parity/upgrade/contract tests PASS on SQLite and PostgreSQL 16.2 |
| 2026-12-21 | Implemented Agent stats poller (`/online`+`/traffic`, no clear), durable atomic WAL/cursors/gaps/backpressure/corrupt quarantine, bounded `/agent/v1/usage` upload/ack/retry, accounting targets endpoint, secure local IPC, internal sessions/kick tasks | Agent/WAL/agentgw/core tests PASS; CP outage WAL retention/replay and stats-failure gaps verified |
| 2026-12-21 | Implemented CP ingestion/dedupe/conflict/rollups/checkpoints/gaps, atomic multi-quota live decisions/reservations/sweeps/reset/offline reconcile, usage query/export/gap APIs, sessions/kick APIs, background sweep, Authd offline quota snapshot/IPC/ledger/reservations/overruns/conflicts/reconcile | App/API/Authd tests PASS; real pinned-Core root E2E PASS (traffic match, no clear, restart reset, quota disable+kick, durable denial, canary scan) |
| 2026-12-21 | Added M7 Linux harness, docs `accounting-and-quota.md`, authd/persistence addenda, Agent unit runtime dir; ran gofmt/vet/full Windows suite/`scripts/ci.ps1`, M7 Linux harness, M5/M4/M3/M6 regressions, PostgreSQL contracts/upgrade, systemd-analyze, race attempt, reproducible Core build | All executable checks PASS; race **NOT VERIFIED** (no GCC/CGO); evidence in `research/m7-evidence/` |
| 2026-12-21 | Wrote `research/m7-completion-report.md`, `research/m7-evidence/README.md`, updated progress; committed M7 and stopped | M7 COMPLETE within authorized scope; **M8–M13 NOT STARTED, await explicit approval** |

## M7 deliverables

| File | Purpose |
|---|---|
| `implementation/internal/store/migrations/{sqlite,postgres}/0006_accounting_quota.sql`, `internal/store/accounting.go`, `internal/store/{sqlite,postgres}/accounting.go`, `storetest/contract_m7.go` | Forward-only dual-dialect migration 0006, quotas/reservations/resets/checkpoints/online/overruns/conflicts/gaps repositories and shared contract suite; 0001–0005 untouched |
| `implementation/internal/domain/accounting_m7.go` | Quota/action/window/anchor validation, atomic quota evaluation, reservations/gaps/reset/checkpoint/offline DTOs, canonical usage payload hash |
| `implementation/internal/agent/{accounting,accounting_wal,peercred_*,config,runtime,client,m5_core}.go` | Core `/online`/`/traffic` poller, durable WAL/cursors/gaps/backpressure/corrupt quarantine, usage upload/ack, target cache, secure local accounting IPC, internal session list/kick tasks |
| `implementation/internal/agentgw/{handler,server}.go`, `internal/agentproto/protocol.go`, `internal/core/stats.go` | Authenticated `/agent/v1/accounting/targets` + `/agent/v1/usage` endpoints/DTOs/clients; internal loopback `/online` + one-shot `/kick` client (no clear/dump) |
| `implementation/internal/app/{accounting,accounting_ingest,authd,service}.go` | Quota CRUD/usage/reset, atomic live decision/reservations, ingest/dedupe/conflict/checkpoint/gaps, sweeps, sessions/kick enqueue, offline reconcile, snapshot quota baselines, targets builder |
| `implementation/internal/api/{handlers_accounting.go,routes.go}` | Additive quota/usage/export/gaps/reset/kick/sessions/sweep REST APIs with existing auth/RBAC/tenant/idempotency |
| `implementation/internal/authd/{offline,agentclient,daemon,config,keys,snapshot,types,cpclient}.go`, `internal/server/authd_internal.go` | Offline quota snapshot fields/validation, signed baseline + IPC local deltas + local reservations, local max/conflict/overrun ledger, restart persistence, CP reconcile endpoint/client, reservation-aware decisions/audit |
| `implementation/internal/helper/{units/h2mp-agent.service,m7_integration_linux_test.go}`, `implementation/scripts/m7-linux-tests.ps1` | Agent unit runtime directory, real pinned-Core M7 E2E, repeatable Linux harness |
| `implementation/docs/accounting-and-quota.md`, `docs/{authd,persistence}.md` | Accounting/quota/reservation/session/kick/migration/recovery/security/limitations docs |
| `research/m7-preflight-report.md`, `research/m7-completion-report.md`, `research/m7-evidence/README.md` + logs | Approved decisions/preflight, 21-section completion report, evidence index and logs |

## M7 outcome

- **M7 COMPLETE (2026-12-21)** within authorized scope: cumulative Core traffic accounting without `clear=true`, durable Agent WAL/dedupe/rollup/gaps, atomic shared user/profile quotas (`tx+rx`, zero allowed, precedence disable > block_auth > notify_only), 64 MiB/10 min/5 min reservations with Held uncertain state and evidence-based reconciliation, offline authd signed baseline + IPC local deltas + reservations/conflict/overrun reconciliation, internal `/online` and one-shot `/kick` via Agent with durable auth denial (no `/dump/streams`), audited reset/override/gap closure, usage/session APIs, migration 0006.
- Gates: **G-B02 PASS** (preserved + internal online/kick no clear/dump tests), **G-B06 PASS** (offline verifier/snapshot/quota/reservation/tamper/replay/canary evidence complete), **G-B09 PASS** (owner risk acceptance recorded; TTL/skew/existing-continue/quota reservation/overrun/conflict reconciliation tests complete), **G-B24 PASS** (documented auth-ID kick limitation, online view, no dump exposure), **G-C10 PASS** (real pinned-Core E2E traffic/restart/no-clear/kick/deny/canary), **G-C14 PASS** (offline authd daemon + Agent IPC + Agent WAL outage/recovery + snapshot TTL + CP reconcile integration evidence; no multi-node claim), **G-E04 PASS** (risk acceptance recorded + boundaries/tests). **G-C15 PARTIAL** (M7 canary/log/audit/export; full backups/diagnostics/retention later), **G-C16 PARTIAL** (M7 API RBAC/tenant/CSRF tests; CLI/UI later). G-C01/C04/C06/C07 and prior M0–M6 statuses preserved; no M8+ gate closed.
- **NOT VERIFIED:** `go test -race ./...` (no GCC/CGO); combined single-harness real-process CP stop/restart + Agent WAL replay + authd offline reconcile (covered by split integration tests); codec per-session mapping via `/dump/streams` (explicitly not used); remote Mode B/mTLS/multi-server (M12), frontend/CLI/UI (M8–M9), ACME/firewall/panel TLS (M10), full backups/diagnostics/retention (M11/M13), production installer/distro VM/signed release/long fuzz/posture scanner.
- Linux evidence: `research/m7-evidence/m7-linux-tests.log` PASS — reproducible Core build, authd portable 12/12, real pinned-Core M7 root E2E 17.14 s, PostgreSQL 16.2 contract suite incl. M7 + M6→M7 migration; M3/M4/M5/M6 regressions PASS; Windows full suite + CI PASS.
- Git: M7 commits `0593c81`, `88e0515`, `1cb612a`, `af2c666`, `2729f3c` + hash-record follow-up commit; prior M0–M6 history/ADRs preserved; untracked M2 fast-verification files preserved untouched.
- **M8–M13 NOT STARTED. Stop and await explicit user approval.**

## M8 execution log (authorized 2026-12-21)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-21 | Completed mandatory M8 preflight (`research/m8-preflight-report.md`) against M8 plan/gates/architecture/M0-M7 code/pinned Core client URI source; recorded nine implementation defaults; stopped before code | Preflight **PROCEED**; no ADR change/conflict; implementation defaults recorded |
| 2026-12-21 | Added forward-only migration 0007 (SQLite/PostgreSQL), subscription/format/profile-instance domain, subscription/profile-instance/pagination repositories and shared `M8SubscriptionAndPaginationContracts`; added M7->M8 upgrade + SQLite backup/restore and PostgreSQL upgrade tests | Commit `d30a3d4`; SQLite/PostgreSQL contracts + migration/backup tests PASS |
| 2026-12-21 | Added pinned `rsc.io/qr v0.2.0` + `gopkg.in/yaml.v3 v3.0.1`, shared `internal/clientconfig` renderer (URI/Clash/sing-box/JSON), local QR PNG/SVG, template allowlist/no-insecure policy, fixtures and parser/QR tests | Commit `75cc8ec`; renderer/fixture/QR tests PASS on Windows and Linux |
| 2026-12-21 | Implemented subscription services/public delivery/eligibility, profile instance links, config diff/revisions/rollback, safe decommission, local servers/health, pagination/filter/sort, OpenAPI 3.1 schemas/params/security and M8 API tests | Commit `3c815d4`; API/app tests PASS incl. RBAC/CSRF/tenant/rate-limit/ETag/QR/redaction/eligibility |
| 2026-12-21 | Replaced M0 CLI placeholder with thin HTTP client: contexts/session/API key auth, `0600` files, secret env/fd/stdin/secret-fd, table/JSON, `--yes`/`--wait`, command tree, deferred placeholders; CLI integration/security tests | Commit `451cd4a`; CLI tests PASS on Windows and Linux (POSIX `0600`) |
| 2026-12-21 | Wrote API/CLI/subscription/operations docs, persistence/provenance addenda, `scripts/m8-linux-tests.ps1`, evidence logs/README, completion report; ran gofmt/vet/full Windows suite/`ci.ps1`, M8 Linux harness, M7 Linux regression, race attempt | All executable checks PASS; race **NOT VERIFIED** (no GCC/CGO); evidence under `research/m8-evidence/` |
| 2026-12-21 | Committed docs/evidence/report/progress and stopped before M9 | M8 COMPLETE within authorized scope; **M9-M13 NOT STARTED, await explicit approval** |

## M8 deliverables

| File | Purpose |
|---|---|
| `implementation/internal/store/migrations/{sqlite,postgres}/0007_subscription_version.sql`, `internal/domain/subscription.go`, `internal/store/{subscription,pagination}.go`, `internal/store/{sqlite,postgres}/{subscription,pagination}.go`, `storetest/contract_m8.go` | Forward-only migration 0007, subscription/profile-instance/keyset-query repositories, shared dual-dialect contracts |
| `implementation/internal/clientconfig/{render.go,render_test.go,fixtures_test.go,testdata/m8/*}` | Shared URI/Clash/sing-box/JSON renderer, allowlisted template policy, local QR PNG/SVG, pinned fixtures and tests |
| `implementation/internal/app/{subscriptions,instances_m8,servers_m8,pagination_m8}.go`, `internal/api/{handlers_subscriptions,handlers_servers,handlers_pagination}.go`, `internal/api/{routes.go,handler.go,problem.go,handlers_users.go,handlers_instances.go,handlers_operations.go}` | Subscription lifecycle/public delivery/eligibility, profile links, config diff/rollback/revisions, safe delete, servers/system health, pagination/filter/sort, OpenAPI 3.1 |
| `implementation/internal/cli/{cli,client,context,output,commands_core,commands_resources}.go` | `h2mp` thin CLI client, contexts/session/auth, secret handling, command tree, confirmations, `--wait`, deferred placeholders |
| `implementation/scripts/m8-linux-tests.ps1`, `internal/api/{subscriptions_test.go,m8_completion_test.go}`, `internal/cli/{cli_test.go,m8_cli_test.go}`, `internal/store/{sqlite,postgres}/*_test.go` | M8 Linux harness and API/CLI/store/migration/backup regression tests |
| `implementation/docs/{api-m8,cli,subscriptions-and-client-config,operations-m8}.md`, `docs/{persistence,provenance-and-dependencies}.md` | M8 API/CLI/subscription/ops docs, migration 0007 and dependency/license addenda |
| `research/m8-preflight-report.md`, `research/m8-completion-report.md`, `research/m8-evidence/README.md` + logs | Preflight/decisions, 16-section completion report, evidence index and logs |

## M8 outcome

- **M8 COMPLETE (2026-12-21)** within authorized scope: complete standalone API additions, `h2mp` CLI thin client, subscription lifecycle/public delivery with token CSPRNG/HMAC/one-time display/rotation/revocation/expiry/eligibility, shared URI/Clash/Mihomo/sing-box/JSON renderer with trusted-CA `insecure:false` policy and local QR, profile-instance links, config diff/rollback/revisions, safe decommission, local servers/system health, signed cursor pagination/filter/sort, OpenAPI 3.1, migration 0007.
- Gates: **G-B03 PASS** (client TLS policy/default trusted CA/no `insecure:1`/template allowlist/renderer tests), **G-B23 PASS** (OQ-12 format scope, checked-in fixtures/parser tests, support matrix/limitations documented), **G-C17 PARTIAL** (API/CLI/shared renderer parity, OpenAPI, headers/rate limits/token lifecycle/fixtures complete; UI parity deferred M9), **G-C15 PARTIAL** (M8 token/log/audit/context redaction evidence; full backup/diagnostics/retention later), **G-C16 PARTIAL** (M8 API RBAC/CSRF/tenant/rate-limit/idempotency/If-Match + CLI session/CSRF tests; UI/step-up later). Prior M0-M7 gates preserved; no M9-M13 gate closed.
- **NOT VERIFIED:** `go test -race ./...` (no GCC/CGO); QR camera/independent decoder decode (structural reference-matrix check used); real Clash/Mihomo/sing-box/mobile client binaries and live Core client tunnel with M8 fixture (fixture parser tests + pinned Core source semantic check used); web UI/Playwright parity (M9); OpenAPI-generated client generation; distributed rate-limit store (M12); full subprocess argv/process-list scan; Windows PostgreSQL (covered by WSL PostgreSQL 16.2).
- Linux evidence: `research/m8-evidence/m8-linux-tests.log` PASS — Linux `h2mp` smoke, CLI tests with POSIX `0600` checks, clientconfig/QR/fixtures, API M8+OpenAPI, SQLite contracts + M7/M8 migration/backup, PostgreSQL 16.2 contracts + M8 upgrade; `research/m8-evidence/m7-regression-linux.log` PASS — pinned Core build, M7 authd 12/12, real pinned-Core E2E 18.05 s, PostgreSQL contracts incl. M8 + M7 upgrade. Windows full suite + `ci.ps1` PASS; race NOT VERIFIED.
- Git: M8 commits `d30a3d4`, `75cc8ec`, `3c815d4`, `451cd4a`, final docs/evidence/report commit + hash-record follow-up; prior M0-M7 history/ADRs preserved; untracked M2 fast-verification files preserved untouched.
- **M9 STARTED/COMPLETED under the owner's explicit expanded-M9 authorization (2026-12-21); see below. M10-M13 remain NOT STARTED and NOT authorized. Stop and await explicit user approval before M10.**

## M9 execution log (authorized 2026-12-21; expanded scope per `research/m9-preflight-report.md`)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-21 | Mandatory M9 preflight before implementation: inventory, UI/page/API/backend gaps, feature mapping, migration/security/test plans, 17 sections + implementation defaults, PROCEED conclusion | `research/m9-preflight-report.md` recorded; no ADR conflict; expanded scope explicitly owner-authorized |
| 2026-12-21 | Added forward-only `0008_m9_platform` (SQLite/PostgreSQL), M9 domain/store interfaces + SQLite/PostgreSQL repositories, shared `M9PlatformContracts`; M8→M9 upgrade and SQLite backup/restore tests | Migration/stores/contracts PASS on SQLite; PostgreSQL contract/migration PASS under WSL |
| 2026-12-21 | Added M9 backend services: dashboard/preferences/saved views/search, groups/notes/timeline/bulk/import/export, plans/analytics/forecast/bulk, traffic analytics/forecast/anomalies/reconciliation, local monitor collector, alert evaluator/notifications, operation templates/jobs/bulk, encrypted backups/verify/isolated restore, log/settings/security/system-info tools, runtime ticker | Go app/API/server/web/backup/schedule/monitor/logging/crypto tests PASS; OpenAPI route parity PASS |
| 2026-12-21 | Added Vue 3/TS/Vite/Pinia/Router/i18n SPA with in-repo design system, all M9 views, strict CSP-compatible build, embedded `internal/web` handler (SPA fallback/CSP/immutable assets/backend passthrough), favicon | `npm run typecheck/lint/test/build` PASS; `internal/web` tests PASS; SPA serves through real server |
| 2026-12-21 | Added Vitest unit/component tests and Playwright real-server E2E/Axe tests (CSP/cookies/storage/keyboard/mobile, users/groups/notes/timeline/bulk/search, subscription token-public fetch-rotate-revoke, monitoring/alerts/backups/settings/logs/analytics/security/audit/API explorer/jobs) | Playwright **4/4 PASS** (19.4s); Axe no serious/critical violations; evidence under `research/m9-evidence/` |
| 2026-12-21 | Fixed discovered defects: detail user flattening, public-fixture profile/instance seeding, command-palette Escape, SPA router-ready mount, CSS template literal, Axe/console hygiene | API/detail/Playwright tests PASS |
| 2026-12-21 | Wrote M9 API/backend/frontend/design-system/dashboard/monitoring/analytics/alerts/operations/backup docs, persistence/provenance/development/web README updates, milestone/gate-matrix M9 evidence, future-capabilities backlog | Documentation complete; documented deferred items F-01..F-14 |
| 2026-12-21 | Ran gofmt/vet/full Windows Go suite/`scripts/ci.ps1`/static-check/build, frontend checks, Playwright, Linux WSL harness (full API/app/server/CLI/clientconfig, SQLite/PostgreSQL 16.2 contracts + M9 migrations), race attempt | All executable checks PASS; race **NOT VERIFIED** (no GCC/CGO) |

## M9 deliverables

| File | Purpose |
|---|---|
| `implementation/internal/store/migrations/{sqlite,postgres}/0008_m9_platform.sql`, `internal/domain/platform_m9.go`, `internal/store/platform.go`, `internal/store/{sqlite,postgres}/platform.go`, `storetest/contract_m9.go` | Forward-only migration 0008, M9 domain/repositories, dual-dialect contracts |
| `implementation/internal/app/{platform,dashboard,plans,analytics,monitoring,alerts,jobs_m9,backup}.go`, `internal/schedule`, `internal/monitor`, `internal/backup`, `internal/crypto/backup_key.go`, `internal/logging/buffer.go` | M9 services/runtime primitives |
| `implementation/internal/api/{handlers_m9.go,handlers_m9_ops.go,routes.go,handler.go,handlers_system.go,handlers_subscriptions.go}`, `internal/server/server.go`, `internal/server/cli.go`, `internal/web/embed.go` | M9 API, request logs, embedded SPA/CSP, server ticker/backup dirs |
| `implementation/web/{package.json,package-lock.json,vite.config.ts,tsconfig.json,vitest.config.ts,playwright.config.ts,eslint.config.js,index.html,src/**,tests/**}`, `implementation/internal/web/dist/**` | Vue SPA, design system, unit/E2E tests, committed embedded build |
| `implementation/scripts/{m9-linux-tests.ps1,e2e-server/main.go}`, M9 API/store/web/monitor/schedule/backup/crypto tests | Linux/PostgreSQL regression harness and real-server browser fixture |
| `implementation/docs/{api-m9,m9-platform-backend,m9-frontend,m9-design-system,m9-dashboard,m9-monitoring,m9-analytics,m9-alerts,m9-operations,m9-backup-restore}.md`, updates to `persistence`, `provenance-and-dependencies`, `development`, `web/README` | M9 documentation and addenda |
| `architecture/implementation/future-platform-capabilities.md`, `milestone-plan.md`, `gate-matrix.md` | Deferred capacity backlog and M9 scope/gate evidence |
| `research/m9-preflight-report.md`, `research/m9-completion-report.md`, `research/m9-evidence/README.md` + logs | Preflight, 24-section completion report, reproducible evidence |

## M9 outcome

- **M9 COMPLETE (2026-12-21)** within the owner-authorized expanded scope: embedded Vue 3 SPA plus dashboard/preferences/saved views/search/notifications, advanced users (groups/notes/timeline/bulk/import/export), subscription plans/analytics/forecast/bulk, traffic analytics/forecast/anomalies/reconciliation, local monitoring/metrics, alert rules/evaluator/in-app notifications, operation templates/scheduled jobs/bulk, encrypted SQLite control-plane backup/verify/isolated restore, developer tools/settings/system info, migration 0008, tests/docs/evidence.
- **NOT VERIFIED / deferred:** `go test -race ./...` (no GCC/CGO); approval workflow (F-01); external notification channels (F-02/G-B21); PostgreSQL/live cutover/node backup (F-03); remote monitoring/multi-server (F-04); ACME/firewall/port hopping (F-05/M10); remote Agent/mTLS/HA (F-06/M12); final hardening/performance/DR drills (F-07/M13); persistent/streaming logs/observability (F-08); distributed scheduler (F-09); billing (F-10); shared dashboards (F-11); RTL/locales (F-12); outbound event webhooks (F-13); generated SDK/CLI parity (F-14).
- Gates: **G-B20 PASS**, **G-C18 PASS**, **G-C16 PASS (strengthened)**, **G-C17 PASS/PARTIAL** (UI/API parity; SDK generation deferred), **G-C15 PASS (M9 canaries; full persisted-log canaries with F-08)**, **G-C19 PASS/PARTIAL** (local observability/alerts/jobs/retention foundations; disk-fill/distributed/external channels later), **G-B19 PASS defaults + partial retention job**, **G-B21 DEFERRED** (external channels), backup/restore **PASS local SQLite isolated** / **PARTIAL DR**. Prior M0–M8 gates preserved.
- Linux evidence: `research/m9-evidence/logs/m9-linux-tests.log` PASS — Linux full API/app/server/CLI/clientconfig regression, M9 backup/cron/monitor/logging/embedded-SPA tests, SQLite M9 migration + full contracts, PostgreSQL 16.2 M9 migration + full contracts (`LINUX_TEST_RC=0`). Windows full suite + `ci.ps1` + frontend checks + Playwright PASS; race NOT VERIFIED.
- Git: M9 commits `8c815ec`, `04c3e97`, `3659ac1`, `ea40a29` + hash-record follow-up commit; prior M0–M8 history/ADRs preserved; untracked M2 fast-verification files preserved untouched.
- **M10-M13 NOT STARTED / NOT AUTHORIZED. Stop after M9 and await explicit M10 approval.**

## M10 execution log (authorized 2026-12-22)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-22 | Completed mandatory M10 preflight before implementation (`research/m10-preflight-report.md`, 18 sections + decisions/blockers): inventory of existing cert/helper/port/Core/client/API/UI gaps, pinned Core hopping semantics, gate mapping, test/dependency plan | Preflight **PROCEED** with recorded decisions: HTTP-01 only, DNS-01 blocked (G-B16/OQ-19), panel TLS deferred, base port + Helper redirect, bind-probe availability, observe actual firewall state, no drop rules, migration 0009; stopped before code |
| 2026-12-22 | Added forward-only `0009_m10_network` (SQLite/PostgreSQL), M10 domain/store interfaces + dual-dialect repositories, shared `M10NetworkContracts`, SQLite/PostgreSQL M8→M9→M10 migration/backup tests | Migration/repository/contract tests PASS on SQLite and PostgreSQL 16.2 |
| 2026-12-22 | Implemented certificate inventory/import/generate/verify/assignment cert-only hot reload, ACME HTTP-01 client/accounts/issue/renew with failure preservation, firewall typed compiler/plan/observe/apply/rollback/drift, port allocation/concurrency/bind probe, hopping profiles/client renderer, Agent network tasks, Helper observe/port-check/range-redirect/rollback digest, API/OpenAPI 3.1 `1.0.0-m10` | Go unit/API/app/acme/helper/agent tests PASS; mock-CA HTTP-01 issue/renew/failure and redaction PASS; operation state transitions PASS |
| 2026-12-22 | Added M10 SPA views (Certificates/Firewall/Ports/Hopping) on M9 design system, router/nav/API types, Playwright real-server flow + Axe; rebuilt embedded SPA | typecheck/lint/Vitest 23 tests/build PASS; Playwright 5/5 PASS incl. M9 regressions; Axe no serious/critical |
| 2026-12-22 | Added `scripts/m10-linux-tests.ps1`, fuzz runs, root isolated-netns firewall preservation/rollback + snapshot mode test, two-namespace real pinned Core hopping E2E, mock CA/staging-failure evidence | Windows `ci.ps1` PASS (race NOT VERIFIED no gcc); Linux harness PASS incl. PostgreSQL 16.2, root netns test and real pinned Core hopping E2E (6.57 s); all logs archived |
| 2026-12-22 | Wrote API/backend/frontend/design-system/helper-protocol/persistence/provenance/threat docs, evidence README/logs, 25-section completion report, progress and logical commits | M10 COMPLETE within approved scope; **M11–M13 NOT STARTED / NOT AUTHORIZED — stop and await explicit M11 approval** |

## M10 deliverables

| File | Purpose |
|---|---|
| `implementation/internal/store/migrations/{sqlite,postgres}/0009_m10_network.sql`, `internal/domain/network_m10.go`, `internal/store/network.go`, `internal/store/{sqlite,postgres}/network.go`, `storetest/contract_m10.go` | Forward-only migration 0009, M10 domain/repositories, dual-dialect contracts |
| `implementation/internal/network/firewall.go`, `internal/acme/client.go`, `internal/core/{cert,document}.go`, `internal/helper/{firewall,firewall_linux,network,protocol,server}.go`, `internal/ops/registry.go`, `internal/agent/{m10_network,runtime,m5_core}.go` | Shared typed firewall compiler, HTTP-01 ACME client, cert/config hot-reload options, Helper observe/port-check/range-redirect/rollback digest, closed Agent/ops tasks |
| `implementation/internal/app/{certificates,acme,firewall,ports,hopping,instances,subscriptions}.go`, `internal/api/{handlers_m10.go,routes.go}`, `internal/clientconfig/render.go` | M10 services/operations integration, REST/OpenAPI 3.1 `1.0.0-m10`, client hopping renderer |
| `implementation/web/src/views/{CertificatesView,FirewallView,PortsView,HoppingView}.vue`, `web/src/{router/index.ts,components/layout/AppShell.vue,api/types.ts}`, `web/tests/e2e/m10-network.spec.ts`, `internal/web/dist/**` | Permission-aware M10 SPA pages, real API wiring, Playwright/Axe flow, embedded build |
| `implementation/scripts/{m10-linux-tests.ps1,ci.ps1,ci.sh}`, M10 tests under `internal/{api,app,domain,network,helper,agent,clientconfig,store}` | Linux/PostgreSQL/root/real-Core harness, CI fuzz runs, M10 unit/API/contracts/fuzz/root/E2E tests |
| `implementation/docs/{api-m10,m10-network-backend,m10-frontend}.md`, updates to `helper-protocol`, `persistence`, `provenance-and-dependencies`, `m9-design-system`, `threat-model`, `web/README` | M10 API/backend/frontend/design/protocol/persistence/dependency/security documentation |
| `research/m10-preflight-report.md`, `research/m10-completion-report.md`, `research/m10-evidence/README.md`, `research/m10-evidence/run_m10_core_hopping_e2e.sh`, `research/m10-evidence/logs/*` | Approved preflight/decisions, 25-section completion report, reproducible evidence logs/scripts |

## M10 outcome

- **M10 COMPLETE (2026-12-22)** within approved standalone scope: verified certificate inventory/import/generate/assignment cert-only hot reload, ACME HTTP-01 mock-CA issuance/renewal/failure preservation with encrypted account keys, typed `inet h2mp` firewall plan/observe/apply/rollback/drift with root isolated-netns preservation test, port inventory/allocation/conflict/bounded bind probe, hopping profiles + official client format rendering + real pinned Core two-namespace E2E, permission-aware SPA pages, OpenAPI 3.1, migration 0009 and SQLite/PostgreSQL upgrade/backup evidence.
- **PARTIAL / BLOCKED / NOT VERIFIED:** **G-B16 PARTIAL/BLOCKED** (HTTP-01 complete; DNS-01 provider automation/credentials blocked by G-B16/OQ-19 with no fake controls; public ACME staging/production issuance NOT VERIFIED — local mock CA used); panel TLS runtime/ACME deferred M11 boundary; real Clash/Mihomo/sing-box binaries NOT VERIFIED (renderer fixtures + official Core client E2E used); `go test -race ./...` **NOT VERIFIED** (no GCC/CGO); M12 remote Agent/mTLS/multi-server/remote execution not authorized/implemented; M11–M13 gates not closed. **G-C02 PASS**, **G-C04 PASS (M10 scope)**, prior G-B03/B20/C17/C18/C16 etc. preserved.
- Linux evidence: `research/m10-evidence/logs/m10-linux-tests.log` PASS — SQLite/PostgreSQL 16.2 contracts + M10 migrations, M0–M10 Go regression, root netns firewall snapshot/rollback + 0700/0600 modes, real pinned Core hopping E2E (6.57 s); `core-hopping-e2e.log` standalone PASS. Windows full suite + `ci.ps1` + frontend checks (23 unit tests) + Playwright (5/5) PASS; race NOT VERIFIED.
- Git: M10 commits `82bf9eb`, `c25a971`, `8be2e43`, `ff2b1a2`, `31cf9fd` + final hash-record follow-up commit; prior M0–M9 history/ADRs preserved; untracked `research/m2-fast-verification-*` files preserved untouched.
- **M11–M13 NOT STARTED / NOT AUTHORIZED. Stop after M10 and await explicit M11 approval.**

## M11 execution log (authorized 2026-12-22)

| Date (UTC) | Action | Result |
|---|---|---|
| 2026-12-22 | Mandatory M11 preflight before implementation (`research/m11-preflight-report.md`, 19 sections + decisions/blockers): deployment/custody/platform matrix, ACME/TLS limits, backup/restore gaps, upgrade/rollback, packaging/reproducibility, gate mapping, test strategy | Preflight **PROCEED** with recorded decisions; Ubuntu 24.04 amd64 WSL2 only; production key ceremony G-D10/M13; public ACME staging NOT VERIFIED; DNS-01 BLOCKED; full-node DR not claimed; uninstall retention modes; M9 CLI parity F-14 deferred except backup/restore/update |
| 2026-12-22 | Added signed bundle manifest/verifier (`internal/release`), stdlib `scripts/release-tool`, deterministic `scripts/release-build.ps1`/`.sh`; fixed `docs/BUILD-INFO.txt` output-path normalization; two clean builds compared | Reproducibility PASS: `DIFFERENCES=0`, manifest SHA-256 `cd1350836138d976db38f2b007d32541e52211538f1fd247a4dc5b1d1768382d`, tar.gz SHA-256 `c4f22f9d74a08084e9b8d2ad1ad746a959807315f205905bba19a4de8b64faaf` (commit `d00ba3a`, dirty=false) |
| 2026-12-22 | Implemented `internal/install` installer/upgrade/rollback/offline restore/uninstall/doctor, helper host functions, unit hardening/timeouts/Agent state path, Agent/authd version metadata, health dependencies, CLI backup/restore/update commands; added unit/CLI tests | Go unit/CLI tests PASS on Windows and Linux; fixed Agent PollResponse deep firewall payload decode (`MaxTaskPayloadDepth=16`), uninstall empty binary dir, rollback instance restart, foreign-file allowed runtime artifacts |
| 2026-12-22 | Built comprehensive disposable WSL2 harness (`run_m11_e2e.sh`, `m11_api_e2e.py`, `scripts/m11-linux-tests.ps1`): negative install/upgrade, fresh/idempotent/interrupted install, custody/canary/posture/socket checks, real pinned Core E2E (echo/accounting/quota/cert hot reload/firewall/ports/hopping), outages/SIGKILL/WAL recovery, backup/restore/clean-host drill, same-version upgrade, purge/default uninstall retention/reinstall, final fresh install, Playwright installed panel, actual WSL shutdown/relaunch reboot persistence | **M11 LINUX TESTS: PASS**; Playwright 5/5 against installed panel; reboot persistence PASS with real Core echo; clean-host recovery drill PASS with master-key escrow/Agent identity re-bootstrap/instance re-apply |
| 2026-12-22 | Ran final regression: gofmt, vet, full Windows Go suite, static-check, `scripts/ci.ps1`, frontend typecheck/lint/Vitest 23/build, Linux install/release/agent/agentgw tests, full M0�M10 Linux regression, PostgreSQL 16.2 contracts/migrations (`LINUX_TEST_RC=0`), root netns firewall, real pinned Core hopping E2E; race attempt | All executable checks PASS; `go test -race` **NOT VERIFIED** (gcc/CGO unavailable); logs archived under `research/m11-evidence/logs/` |
| 2026-12-22 | Wrote standalone/release/platform/configuration/lifecycle/upgrade/backup/troubleshooting docs, release notes, CLI/provenance addenda, evidence README/release evidence, 20-section completion report and progress; committed logically | M11 COMPLETE within approved scope; **M12�M13 NOT AUTHORIZED/NOT STARTED � stop and await explicit M12 authorization** |

## M11 deliverables

| File | Purpose |
|---|---|
| `implementation/internal/release/{bundle.go,bundle_test.go}`, `implementation/scripts/{release-tool/main.go,release-build.ps1,release-build.sh}` | Signed bundle manifest/canonical Ed25519 signature/verification, deterministic build/sign/archive tooling, reproducible bundle/tar.gz |
| `implementation/internal/install/{options.go,install.go,restore.go,doctor.go,install_test.go}` | Installer, upgrade/rollback, offline restore, uninstall retention/purge, local posture doctor and failure-path tests |
| `implementation/internal/helper/{install.go,install_host_linux.go,install_host_other.go,core_linux.go,core_other.go,server.go,systemd_linux.go,systemd_other.go,units/*.service}`, `cmd/h2mp-helper/main.go` | Root host integration: fixed users/dirs/core/systemctl/nft/probe/disk, unit hardening/timeouts/boot enablement, `install|upgrade|uninstall|doctor` subcommands |
| `implementation/internal/agent/{config.go,client.go,client_test.go}`, `internal/agentproto/protocol.go`, `internal/agentgw/handler.go`, `internal/app/{platform.go,servers_m8.go}`, `internal/server/{authd_internal.go,server.go}`, `internal/authd/daemon.go`, `internal/version` usage | Agent state separation, build version metadata, health dependencies, deep task payload decode fix |
| `implementation/internal/cli/{commands_m11.go,cli.go,cli_test.go,m8_cli_test.go,m11_cli_test.go}` | CLI `backup`, offline `restore`, `update verify|status|apply`, secret env/fd/stdin handling, deferred placeholders kept explicit |
| `implementation/scripts/m11-linux-tests.ps1`, `research/m11-evidence/{run_m11_e2e.sh,m11_api_e2e.py,wsl_tcp_relay.py}` | Reproducible Linux WSL2 regression/install/upgrade/backup/reboot/Playwright harness |
| `implementation/docs/{standalone-installation,first-run-setup,standalone-configuration,service-lifecycle,upgrade-and-rollback,backup-and-recovery,troubleshooting,platform-support,release-artifacts,release-notes-m11}.md`, updates to `cli`, `provenance-and-dependencies` | Standalone release/operations/recovery/platform/dependency documentation |
| `research/m11-preflight-report.md`, `research/m11-completion-report.md`, `research/m11-evidence/README.md`, `research/m11-evidence/logs/*`, `research/m11-evidence/release/*` | Approved preflight/decisions, completion report, evidence index/logs/small release evidence (no private keys/binaries) |

## M11 outcome

- **M11 COMPLETE (2026-12-22)** within approved Mode A scope: signed deterministic release bundle/tooling, verified Ubuntu 24.04 amd64 WSL2 installer with privilege/custody separation, single master-key custody, first-run bootstrap with secret-fd, systemd lifecycle/boot persistence/outage/WAL recovery, upgrade/anti-downgrade/pre-upgrade encrypted backup/automatic rollback/explicit recovery rollback, CLI + offline backup/restore with clean-host drill, uninstall retention/purge/reinstall, posture doctor, real pinned Core E2E on installed services, installed-panel Playwright/Axe, documentation/evidence/completion report.
- **Gates:** **G-B14 PASS**, **G-B15 PASS**, **G-B22 PASS**, **G-C12 PASS**, **G-C13 PASS on validated platform / PARTIAL matrix**, **G-C15 PASS (M11 scope)**, **G-B17 PARTIAL** (Ubuntu 24.04 amd64 WSL2 only; G-D03 broader matrix M13), **G-B19 PARTIAL** (retention defaults; audit/disk-full sizing G-D08/M13), **G-C11 PASS local SQLite / PARTIAL full-node DR** (PostgreSQL/node DR M12/M13 not claimed), **G-C19 PARTIAL**, **G-B16 PARTIAL/BLOCKED** (HTTP-01 mock verified; public staging NOT VERIFIED; DNS-01 blocked G-B16/OQ-19; panel TLS runtime deferred), **G-B21 DEFERRED/PARTIAL** (external notification channel out of M11 scope), **G-D01 PARTIAL pending owner signoff** (no product-wide MCPR claim), **G-D03�D12 PARTIAL/NOT VERIFIED** (M11 foundations only; M13/production ceremony remain). Prior M0�M10 gate statuses preserved.
- **NOT VERIFIED / deferred:** `go test -race ./...` (no GCC/CGO); broader Debian/RHEL/arm64/bare-metal/non-WSL matrix (G-D03/M13); production signing key ceremony/custody (G-D10/M13); public ACME staging/production issuance (mock CA only); DNS-01 provider automation (G-B16/OQ-19); panel TLS runtime/ACME; full-node/PostgreSQL DR (M12/M13); external outbound notification channel (G-B21/F-02); generated SDK/full M9 CLI parity F-14; performance/scale/pen-test/disk-fill/production hardening gates. M12/M13 not authorized/implemented.
- **Git:** M11 implementation commits `c31cfaa`, `4da177d`, `51cf6ff`, `d00ba3a`, `b1343db`, `3ab5465`, `ce7b6e8`, `b49c7c7`, `36cb17a`, `9b69e50` + docs/evidence/completion commit `be974d5` and hash-record follow-up; prior M0�M10 history/ADRs preserved; untracked `research/m2-fast-verification-*` files preserved untouched. Final release artifact built clean from `d00ba3a` (manifest/tar hashes above); later commits are test harness/evidence/docs only.
- **M12�M13 NOT STARTED / NOT AUTHORIZED. Stop after M11 and await explicit M12 authorization.**

### Post-M11 GitHub publication addendum (2026-12-22)

- All pre-publication commits were identity-migrated to author/committer
  `AhmadGolbooee <golbouei@gmail.com>` (73 original commits mapped in
  `research/git-history-rewrite-map.csv`; trees/messages/timestamps/parents
  verified unchanged; original backup bundle outside the project). Historical
  commit identifiers in the M11 report/logs remain historical pre-rewrite
  provenance.
- Active M11 release rebuilt from rewritten commit `88eaf67`
  (`dirty:false`; manifest SHA-256 `26d243�48f45`, tar.gz SHA-256 `927dec�cf361`)
  with the existing M11 Ed25519 test signing identity; two clean builds matched
  exactly (`research/publication-evidence/`). GitHub repository
  `AhmadGolbooee/h2mp` (Private), tag `v1.0.0-m11`, release assets and server
  deployment wrappers/README/docs added and verified in disposable WSL2.
- M11 functional/gate status is unchanged (Ubuntu 24.04 amd64 WSL2 verified
  only; race NOT VERIFIED; public ACME staging NOT VERIFIED; DNS-01 BLOCKED;
  panel TLS runtime/ACME deferred; full-node DR not claimed; M12/M13 not
  implemented or authorized).
