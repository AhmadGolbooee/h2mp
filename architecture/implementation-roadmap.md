# Phase 3 — Implementation Roadmap

- This is a **dependency-aware plan**, not an implementation. No code, build, install or test has been performed. No calendar/time estimates are given; complexity is relative (S/M/L/XL) and must be refined after foundation work.
- Delivery strategy: build the shared platform foundations and **Mode A (standalone)** first because they are prerequisites for Mode B; then add the Agent network/centralized profile using the same contracts. P0 gate = secure standalone; P1/MCPR = all P0+P1 (`feature-priorities.md`).
- Every milestone ends with tests, documentation, security verification for its scope, and an explicit acceptance review. Tests listed are requirements to implement and run later.

## 0. Dependency graph

```text
M0 Foundation & release integrity
  └─▶ M1 Data, tenancy, identity, API conventions
        ├─▶ M2 Secure install, privilege helper, service supervision
        │     └─▶ M3 Core instances & typed config lifecycle
        │           ├─▶ M4 Users, auth callback, quota, durable accounting
        │           │     ├─▶ M5 Subscriptions & client config validation
        │           │     └─▶ M7 Certificates/ACME + network/firewall/hopping
        │           └─▶ M6 Standalone web panel & CLI parity (needs M4/M5)
        ├─▶ M8 Observability, alerts, backup/restore, verified updates
        │     └─▶ [Mode A production gate]
        └─▶ M9 Agent protocol + PostgreSQL + centralized Control Plane (needs M3/M4/M8)
              └─▶ M10 Remote ops, coordinated updates/backups, node recovery
                    └─▶ M11 Hardening, scale/chaos validation, MCPR release gate
                          └─▶ M12 Post-MCPR advanced capabilities & integrations
```

## M0 — Project foundation, security baseline and release integrity

- **Scope:** repository/workspace for the product (separate from research), coding standards, module boundaries, threat model, ADRs, CI skeleton, signed-release pipeline design, dependency pinning policy, test harness, SBOM/signing key plan. No product features.
- **Prerequisites:** Phase 3 approval; final licensing decision for original code (open question); chosen CI/hosting.
- **Deliverables:** code repository layout (`cmd/`, `internal/`, `web/`, `deploy/`, `docs/`), CI config, threat model/ADRs, dependency allowlist/pinning policy, release signing key ceremony design, issue/PR templates, test strategy skeleton.
- **Tests:** CI runs lint/unit skeleton/SAST/dependency/secret scans; a dummy signed-manifest verify test; branch protection verified.
- **Acceptance:** clean build produces signed manifest for a placeholder binary; CI gates block unsigned/failing builds; ADRs and threat model reviewed; no Phase 2 code copied (provenance check).
- **Risks:** overengineering CI; weak key custody; licence ambiguity. **Complexity:** M.

## M1 — Data layer, tenancy, identity, RBAC, audit and API conventions

- **Scope:** schema/migrations (SQLite + PostgreSQL adapters), tenant model, administrators, sessions, TOTP, roles/permissions, API keys, audit append/hash chain, idempotency store, error format/pagination/versioning, OpenAPI skeleton, settings, installation record.
- **Prerequisites:** M0.
- **Deliverables:** migrations + dual-dialect store tests, `identity`/`tenancy`/`audit` services, auth/session/CSRF/rate-limit implementation, RBAC service-layer checks, API framework with problem+json/pagination/If-Match/Idempotency-Key, OpenAPI generation, security tests.
- **Tests:** Argon2id/token tests; session rotation/revocation/cookie flags; CSRF/Origin; RBAC matrix incl. cross-tenant 404; TOTP replay/lockout; API key scopes/revocation; idempotency replay/conflict; audit append/hash-chain tamper detection; migration fresh/upgrade/failure tests on both DBs.
- **Acceptance:** all auth/session/RBAC/audit acceptance criteria in `acceptance-criteria.md` §2–§3 pass; no default credentials; no plaintext secrets; OpenAPI contract validates; no cross-tenant leakage in tests.
- **Risks:** dual-dialect SQL drift; auth edge cases; session table design. **Complexity:** L.

## M2 — Secure installation, privilege helper, authd skeleton and supervision

- **Scope:** signed installer/package pipeline, service users/directories, systemd units, `h2mp-helper` typed RPC, local `h2mp-authd` unit skeleton, installer bootstrap (admin one-time secret, DB init, master key), `h2mp init`/`doctor` CLI skeleton, break-glass control socket, security posture check.
- **Prerequisites:** M1 (installation/admin/audit tables), M0 signing pipeline.
- **Deliverables:** installer/upgrade/uninstall scripts or packages, helper binary/RPC, hardened units, config files with correct modes, initial CLI, VM test harness.
- **Tests:** fresh/upgrade/uninstall VM tests on supported distros; helper peercred/allowlist/fuzz/no-shell tests; file mode/ownership checks; no inbound sockets except intended; core/agent survive CP stop (skeleton); systemd hardening review; tampered artifact rejection; install idempotency; no world-readable secrets.
- **Acceptance:** OPS-01/02/07 baseline criteria pass; helper is the only root service; uninstall leaves no H2MP rules/secrets; tampered installer/artifact rejected; local bootstrap works and secret is TTY-only.
- **Risks:** distro differences; helper complexity; systemd sandboxing compatibility; packaging/signing ops. **Complexity:** L.

## M3 — Core Hysteria instance management and typed configuration lifecycle

- **Scope:** official core artifact verification/install, `HysteriaInstance`, `HysteriaCoreVersion`, typed server config model + advanced pass-through, validation (platform schema + staged startup validation; Phase 4 WP2 confirmed pinned core has no `hysteria check` command), revision/diff/apply/rollback, systemd unit per instance, self-signed cert generation with SAN+pin, basic stats/authd loopback wiring, lifecycle actions, core capability metadata.
- **Prerequisites:** M2 (helper/units/install), M1 (tasks/audit).
- **Deliverables:** instance/config services + API, core version catalog/verification, config schema/validator/serializer, rollback snapshots, self-signed cert flow, basic operation tasks, VM integration.
- **Tests:** config round-trip/fixtures for supported core versions; invalid config rejected before apply; restart/health failure auto-rollback; cert SAN/pin/key mode tests; tampered core binary rejected; instance start/stop/restart; no root core process; loopback stats config assertions; pre-apply validation mechanism decided and tested (Phase 4 WP2 verified there is no `hysteria check` command; startup validation + rollback is the interim baseline).
- **Acceptance:** CORE-01/02/11/16 and OPS-02 core criteria pass; config apply is atomic with rollback; core keeps running with CP/agent stopped; no insecure TLS default; secrets redacted.
- **Risks:** core version/schema drift; validation CLI uncertainty; systemd/port binding; rollback edge cases. **Complexity:** L.

## M4 — Users, authentication callback, quota, durable traffic accounting and kick

- **Scope:** client users/credentials/profiles/policies/devices, HTTP auth callback (`h2mp-authd` live + offline cache), constant-time verification, quota/expiry logic, cumulative `/traffic` polling without clear, local WAL/buffer, dedupe/rollups, kick/online/session view, built-in sweep jobs.
- **Prerequisites:** M3 (instances/authd wiring), M1 (DB/audit/jobs tables).
- **Deliverables:** users/credentials API + services, authd decision path/cache signing, Agent usage poller/WAL, CP ingest with dedupe, quota sweep/kick, session view, auth decision audit.
- **Tests:** auth matrix (disabled/expired/over-quota/wrong credential/revoked); callback secret/TLS/loopback tests; rate-limit spoof tests; core restart counter reset handling; duplicate batch/sequence dedupe; CP outage cache TTL fail-closed; kick within poll bound; quota reset boundaries; concurrent auth/accounting consistency; no plaintext credential logs.
- **Acceptance:** AUTH-01..04/06/07 criteria pass; no usage loss beyond poll interval in normal operation; no double charge after retry/reconnect; offline behavior defined and tested; loopback-only stats/authd.
- **Risks:** core callback/stats semantics edge cases; offline quota trade-off; race conditions; clock skew. **Complexity:** XL.

## M5 — Subscriptions, share URI/QR and client configuration validation

- **Scope:** subscription tokens (hashed/rotatable), formats (Hysteria URI, Clash/Mihomo, sing-box JSON), headers/ETag/rate limit/no-store, public `/sub/v1`, QR generation, authenticated render endpoints, shared renderer for CLI/installer generators.
- **Prerequisites:** M4 (users/instances), M3 (client model/certs).
- **Deliverables:** subscription service/API/public endpoint, format renderers, fixture client validation in CI, QR endpoint, installer/CLI share output.
- **Tests:** disabled/expired user returns no config; rotated/revoked token fails; format fixtures parse in real client parsers (test-only dependency, no production runtime); header injection sanitization; ETag/304; rate limiting; QR payload matches URI; no secret in logs/Referer.
- **Acceptance:** PANEL-06, CORE-03/15, OPS-08 criteria pass; token never equals proxy credential; no `insecure=1` output for managed profiles; CLI output matches API.
- **Risks:** format/client compatibility churn; header edge cases; token lookup performance. **Complexity:** L.

## M6 — Standalone web panel and CLI parity

- **Scope:** embedded Vue 3 SPA for all standalone workflows (dashboard, instances/config editor, users, subscriptions/QR, certificates, backups, operations, audit, settings, API keys), CLI commands calling same services/API, OpenAPI docs, accessibility/i18n framework, CSP.
- **Prerequisites:** M1 (auth/RBAC/API), M3, M4, M5; M2 (install/CLI).
- **Deliverables:** SPA screens, generated TypeScript API client from OpenAPI, CLI command groups (`api-specification.md` §9), OpenAPI document, frontend tests, e2e harness.
- **Tests:** Playwright critical flows; UI cannot bypass API authz; CSRF/CSP headers; XSS canaries; config diff/validation UX; CLI/API/UI parity audit records; keyboard/accessibility checks; API key flows.
- **Acceptance:** PANEL-03/05/16 (REST/OpenAPI) and CLI parity criteria pass; every P0 workflow possible without manual file edits; no tokens in localStorage; no mutating GET.
- **Risks:** frontend scope creep; API contract drift; accessibility; bundle/dependency security. **Complexity:** L.

## M7 — Certificates (ACME/DNS), panel TLS, network/firewall and port hopping

- **Scope:** domains/DNS providers (encrypted creds), ACME HTTP-01/DNS-01 certificate lifecycle, panel TLS config/ACME, helper nftables engine (`inet h2mp`), port allocations, port hopping server/client config, masquerade listener management, SNI guard/mTLS/pin exposure, obfs/QUIC/congestion config fields, ACME renewal jobs.
- **Prerequisites:** M3 (config/helper), M2 (helper/nftables), M1 (secrets/jobs).
- **Deliverables:** certificate/domain/DNS services, ACME worker (pinned client), panel TLS settings, firewall plan/apply/rollback, port allocation API/UI, hopping/masquerade generation, capability/version gates.
- **Tests:** ACME staging issue/renew/fail (old cert preserved); DNS token absent from core config/env/logs; panel TLS scan/redirect; nftables unrelated NAT/Docker rules preserved IPv4/IPv6; helper rejects global flush; port overlap rejection; client hopping config validation; SSRF checks for masquerade proxy; no `insecure` config.
- **Acceptance:** CORE-04..07/10/12, PANEL-10, OPS-03 criteria pass; no destructive firewall behavior; certificates SAN/pin valid; credentials encrypted; firewall diff/rollback verified.
- **Risks:** ACME provider/DNS diversity; nftables version differences; port/redirect complexity; firewall test environment. **Complexity:** XL.

## M8 — Monitoring, alerts, backup/restore, verified updates; Mode A release gate

- **Scope:** metrics sampling/rollups/retention, health/diagnostics redaction, alert rules/channels (in-app + one delivery channel), notifications delivery skeleton, generic scheduled jobs, encrypted backup/restore (CP + node scope), signed update check/plan/apply/rollback, policy/generic jobs, security posture, standalone production gate.
- **Prerequisites:** M1–M7.
- **Deliverables:** monitoring/alerts APIs/UI, diagnostic bundle generator, backup/restore engine/CLI/UI, update engine + signed manifests, retention jobs, runbooks.
- **Tests:** canary-secret redaction in logs/audit/diagnostics; alert evaluation/dedupe/retry/SSRF; backup encryption/decrypt failure/tamper/restore clean host/transactional rollback; update tamper rejection/health rollback/wave logic (single node); retention deletion; Mode A e2e scenario from install to user traffic, backup, restore, update, recovery.
- **Acceptance:** PANEL-11/12/14(min)/15, OPS-04, CORE-17 P1 criteria pass; **Mode A production gate**: all P0 + standalone-relevant P1 features work end-to-end and security tests pass; no Critical/High design gaps.
- **Risks:** backup key custody; update rollback across migrations; alert fatigue; metric storage growth. **Complexity:** XL.

## M9 — Agent protocol, PostgreSQL and centralized Control Plane

- **Scope:** PostgreSQL production adapter, multi-tenant server management, Agent enrollment/mTLS/cert rotation/revocation, heartbeat, long-poll channel, signed desired state/assignments, operation dispatch/results, multi-instance per server, Agent local cache/WAL/offline behavior, remote servers UI/API, tenant isolation.
- **Prerequisites:** M8 (Mode A complete), M3/M4 (operations/accounting), M1 (tenancy/API keys).
- **Deliverables:** Agent-only installer, `/agent/v1` implementation, PKI/enrollment, PostgreSQL migrations/tests, server/agent management UI, desired-state sync/drift detection, offline cache, multi-server API/CLI/UI.
- **Tests:** enrollment token single-use/expiry/replay; mTLS bad/expired/revoked cert rejection; cross-server isolation; replay/tamper assignments/desired state; heartbeat no-secret; offline/reconnect usage dedupe; stale-generation rejection; long-poll fallback; Agent crash/restart data plane unaffected; Postgres concurrency/job claiming; tenant isolation; multi-instance ports.
- **Acceptance:** PANEL-01/02 and Mode B baseline criteria pass; a NATed node enrolls and executes typed ops; node serves offline with cached policy; reconnect reconciles without duplicate charge; no SSH/shared tokens/inbound agent port.
- **Risks:** protocol edge cases; certificate lifecycle; dual persistence parity; offline security trade-offs; network/proxy behavior. **Complexity:** XL.

## M10 — Remote operations, coordinated updates, remote backup/restore and node recovery

- **Scope:** per-node operation history, remote config/cert/firewall/backup/restore execution, coordinated update waves with health gates/canary, remote backup upload/restore preview, server decommission/revocation, node health/connectivity alerts, recovery workflow, break-glass local recovery, Agent certificate/rotation operations.
- **Prerequisites:** M9, M8 (backup/update engines).
- **Deliverables:** centralized operations UI/API, wave planner, remote backup/restore, decommission/recovery flows, per-node history, alert integration, runbooks.
- **Tests:** canary failure halts wave and rolls back; remote restore transactional with pre-restore backup; decommission revokes cert immediately and stops dispatch; node offline during wave behaves per policy; operation history complete/audit; local break-glass recovery audited; backup key handling remote.
- **Acceptance:** PANEL-11/12, CORE-17, OPS-03/04 centralized criteria pass; coordinated updates safe; remote backup/restore verified; per-node history present; independent node recovery demonstrated.
- **Risks:** distributed failure modes; wave orchestration; backup transfer size/security; recovery UX. **Complexity:** XL.

## M11 — Hardening, testing, scale validation and MCPR release readiness

- **Scope:** full security test execution, penetration test, threat-model update, offline/chaos tests, upgrade/downgrade matrix, performance/load characterization (heartbeats/polls/usage ingest/auth callback latency), backup restore drills, dependency/licence/SBOM audit, docs/runbooks, release notes, MCPR sign-off.
- **Prerequisites:** M0–M10.
- **Deliverables:** test reports, pen-test remediation log, load/soak results, compatibility matrix, operations/security documentation, signed MCPR artifacts, updated open-questions closure.
- **Tests:** all acceptance criteria in `acceptance-criteria.md`; full remediation test suite (`security-remediation-plan.md`); chaos/partition/disk-full/clock-skew; migration from each supported prior version; backup/restore drill; browser security; TLS scan; image/binary scan; fuzz corpus.
- **Acceptance:** MCPR gate checklist signed off; no open Critical/High findings without documented accepted risk; both modes pass end-to-end; traceability matrix complete.
- **Risks:** late-discovered architectural flaws; test environment fidelity; performance surprises. **Complexity:** XL.

## M12 — Post-MCPR advanced capabilities and integrations (P2/P3)

- **Scope (selected by priority, not all required):** PANEL-07 subscriber portal, PANEL-14 full notification catalogue, PANEL-17 additional locales/RTL, CORE-08 Realm, CORE-14 speed test, AUTH-05 HWID (privacy review), OPS-05 Docker packaging, PANEL-13 Telegram notifications, CORE-13 ECH, CORE-09 Mimic, PANEL-16 MCP/declarative apply, PANEL-18 migration import, PANEL-08 future plugin (separate approval). Also HA/multi-replica CP and external SIEM/Prometheus export if scale requires.
- **Prerequisites:** M11 (MCPR) and per-feature security/licence review.
- **Deliverables:** feature-specific designs, tests, docs; plugin only under separate architecture/licence decision.
- **Tests:** each feature must meet its PRD acceptance criteria, security remediation tests where applicable, SSRF/privacy tests for portal/webhooks, licence/security review for optional components.
- **Acceptance:** approved per feature; no regression to MCPR security/quality gates; excluded features remain excluded unless scope change approved.
- **Risks:** scope creep, licence exposure, maintenance cost. **Complexity:** variable (S–XL per feature).

## Milestone → feature coverage (P0/P1 MCPR)

| Feature group | Milestones |
|---|---|
| CORE-01/02/11/15/16 | M3, M5 |
| CORE-03/04/05/06/07/10/12/17 | M5, M7, M8 |
| AUTH-01/02/03/04/06/07 | M4 |
| AUTH-05 (P2 IP/online subset at P1) | M4 partial, M12 full |
| PANEL-01/02 | M9 |
| PANEL-03/05 | M1, M6 |
| PANEL-04 | M1 (RBAC), M6/M9 (UI), M8 (API keys/2FA polish) |
| PANEL-06 | M5 |
| PANEL-09 | M1 |
| PANEL-10/11/12 | M7/M8/M10 |
| PANEL-14 (P2 full; P1 minimal channel) | M8 minimal, M12 full |
| PANEL-15/16 (REST/OpenAPI) | M1/M6/M8 |
| OPS-01/02/07 | M2 |
| OPS-03 | M7 |
| OPS-04 | M8 |
| OPS-06 | M0 + continuous |
| OPS-08 | M5 |

Full feature-to-acceptance traceability is in `acceptance-criteria.md`.
