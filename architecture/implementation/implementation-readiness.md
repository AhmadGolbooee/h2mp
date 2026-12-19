# Phase 5 — WP9: Final Implementation Readiness Review

- **Status:** COMPLETE (2026-12-19). Planning review only; no production code created.
- **Inputs reviewed:** all nine Phase 5 deliverables under `architecture/implementation/`, Phase 3 architecture, Phase 4 validation evidence, `research/phase5-progress.md`, `research/phase5-consolidated-report.md`.
- **Scope:** personal use only (Phase 5 owner decision). Public distribution, commercialization, trademark clearance and legal opinions are not current objectives; third-party dependency/licence information is recorded for technical traceability only.

## 1. Answers to the readiness questions

### Q1. Are there any genuine blockers to starting the first implementation milestone?

**No.** Category A (Pre-Implementation Blocker) is empty (`gate-matrix.md` §1). The first milestone M0 (foundation/engineering skeleton) has no dependency on unresolved architecture, privileged host behavior, DB packaging, frontend selection or legal matters. Conditions that remain are component development (B), integration (C), release (D) or accepted-risk (E) gates; none prevents starting M0.

### Q2. Which components can safely begin development?

- **Immediately after M0 approval:** C01 project/module structure (M0) is the only component in M0.
- **After M0 complete and M1 interface freeze:** M1 (C02 shared domain, C03 persistence contracts, C04 SQLite, C05 PostgreSQL contract work). After M1 contracts are frozen, safely parallelizable: M2 identity/auth/session/RBAC/audit/API framework (C22/C23/C19/C06 skeleton) and M3 helper/systemd/host integration (C10/C24/VM harness) — M3 root work requires Linux VM environment. PostgreSQL adapter contract work can run in parallel; production packaging waits for M12.
- **After M3 and M4 interface freeze:** C07 local Agent runtime/C09 local operations can start against M1/M3 interfaces; core integration (M5) starts once M3/M4 interfaces are stable and B gates G-B01–G-B04 are closed.
- **Not yet safe to begin:** frontend C21 before M8 API/OpenAPI freeze; remote Agent transport/PKI (M12) before M4/M7 protocol/accounting contracts; firewall/port-hopping integration before M3 helper interface and VM harness; installer/update release work before M11 signing/unit baseline; backup release before G-B14/G-B15/G-C11.

### Q3. Which components must wait for additional validation?

- **Core config/instance (C12/C15):** wait for G-B01 pre-apply validation decision, G-B02 core safety invariants, G-B03 client TLS pin/CA policy, G-B04 core pin/artifact metadata, and C-01/C-04 root VM permissions/systemd.
- **Authd/users (C11/C14):** wait for G-B06 cache verifier/snapshot format, G-B07 loopback HTTPS private-CA strategy, G-B08 authd cardinality, G-B09 offline policy owner risk acceptance, and G-C05 core↔authd E2E.
- **Sessions/kick (C15/C13):** wait for G-B24 per-session kick semantics decision and G-C10 integration (kick one-shot + auth denial; no `/dump/streams` exposure).
- **Firewall (C17/C10):** wait for G-C02 root VM nftables snapshot/apply/rollback + unrelated IPv4/IPv6 rule preservation (Phase 4 **did not validate** this).
- **Remote Agent (C07/C08/C09):** wait for G-B10 request integrity/path contract, G-B11 rotation/revocation/key policy, G-B12 long-poll limits/fallback, G-C06 Go protocol parity.
- **Backup (C18):** wait for G-B14/G-B15 key custody/params and G-C11/G-C12 Linux modes/restore/encryption integration.
- **Frontend (C21):** wait for G-B20 library/a11y/browser baseline and M8 API freeze.
- **Observability (C23):** wait for G-B05 audit decision, G-B19 retention defaults, G-B21 minimal alert channel.
- **Installer/update (C24):** wait for G-B17 packaging/distro matrix, G-B22 update manifest/offline bundle, G-C13 VM installer/systemd evidence.
- **PostgreSQL production (C05):** contract work can start after M1, but production packaging/TLS/role/backup validation waits for M12/M13 (G-D02/G-D05).

### Q4. Which conditions can be addressed during implementation?

All Category B component development gates (G-B01..G-B24) can be decided during the corresponding component's design phase before coding that component; Category C integration gates can be closed during integration/VM testing; Category D release gates during hardening/release validation; Category E risks are documented/mitigated and accepted by the owner, with tests verifying mitigations. None requires pausing unrelated milestones. In particular:
- pre-apply validation mechanism (G-B01), client TLS policy (G-B03), loopback HTTPS strategy (G-B07), offline risk acceptance (G-B09), per-session kick semantics (G-B24), authd cache/verifier design (G-B06), audit hash-chain mandatory decision (G-B05), DB schema freeze (G-B13), key custody/params (G-B14/G-B15), protocol contract (G-B10), rotation/revocation policy (G-B11), packaging/update format (G-B17/G-B22), frontend library (G-B20), subscription formats (G-B23);
- root VM/systemd/nftables/modes/installer evidence (C-01..C-04, C-13) during M3/M10/M11;
- Go parity/complete schema/core↔authd/offline/backup integration (C-05..C-14) during M3–M12;
- Mode A release (D-01) at M11, Mode B functional at M12, MCPR at M13.

### Q5. What are the most important integration risks?

1. **Privilege/helper & host integration:** real root systemd, nftables `inet h2mp` preservation IPv4+IPv6, cross-UID `SO_PEERCRED`, root-owned modes `0600/0640/0700`; Phase 4 helper ran unprivileged and firewall gaps remain.
2. **Core semantics mismatch:** no `hysteria check`; one-shot `/kick` not a ban; per-session kick mapping unresolved; in-memory counters reset on restart; cert hot reload vs restart; update-check default enabled; stats secret comparison residual risk; pin-only `insecure:true` caveat.
3. **Core↔authd chain:** loopback HTTPS `insecure:false` private-CA trust on target distro untested; offline verifier material/cache/snapshot key custody; offline TTL/quota overrun risk acceptance; per-connection callback granularity.
4. **Mode A uses Agent contract too:** CP must never mutate hosts directly; local Agent/helper/ops must be functional before core features; remote transport later must reuse same protocol after Go parity.
5. **Accounting correctness:** cumulative polling without clear; reset/gap/dedupe; out-of-order/delayed WAL; quota/auth races; no double charge; verified only in Python/SQLite PoC.
6. **Dual-dialect DB drift/schema completeness:** WP7 subset only; full schema constraints/audit triggers/PostgreSQL production packaging; SQLite single-writer; audit append-only under SQLite.
7. **Encrypted backup/DR:** separate master-key escrow + recovery-key custody; Windows did not enforce POSIX modes; transactional restore with health rollback; clean-host restore untested in Go/Linux.
8. **Supply chain/installer/systemd:** signed artifact verification, offline bundle, idempotent install/upgrade/uninstall, systemd hardening, no remote script execution; no implementation yet.
9. **Admin plane/frontend/CLI parity:** largest security gap (auth/session/CSRF/TOTP/RBAC/API keys/rate limiting) and browser CSP/XSS/storage/accessibility; three clients must share one API/service layer.
10. **Offline/reconnect/multi-server:** CP outage/reconnect reconciliation, signed desired-state/snapshot, revocation propagation to in-flight polls, NATed outbound enrollment, tenant isolation, PostgreSQL production behavior.

### Q6. What is the recommended first milestone?

**M0 — Foundation and engineering skeleton** (`first-milestone-specification.md`): one Go module, placeholder `h2mp` CLI (`version`/help), version/config/logging/release-manifest scaffolding, minimal domain/store interface placeholders, test utilities, provider-neutral CI gates, provenance/dependency policy; no DB/API/Agent/helper/authd/core/frontend. It is practical, limited, testable, establishes boundaries/signing-verification pattern/quality gates, and has no Category A blocker.

### Q7. What must be completed before the first usable Standalone release?

All of the following (Mode A personal production use, `G-D01` at M11):
- M0–M11 completed and accepted: foundation, domain/DB, identity/auth/RBAC/audit/API, helper/systemd/nftables root VM, local Agent/ops, official core integration, local authd/users/policies, accounting/quotas/sessions/kick, subscriptions/client configs/CLI/API, web frontend/browser security, certificates/ACME/panel TLS, network/firewall/port hopping, observability/alerts/diagnostics, encrypted backup/restore, verified updates, signed installer/upgrade/uninstall/systemd hardening.
- Applicable C gates closed: C-01 systemd, C-02 nftables preservation/rollback, C-03 peercred, C-04 root modes, C-05 core↔authd HTTPS, C-07 helper Go parity, C-08/C-09 DB full schema+audit, C-10 stats/kick/session integration, C-11/C-12 backup/encryption integration, C-13 installer/update, C-15 canary redaction, C-16 auth/security integration, C-17 subscription/CLI parity, C-18 frontend security, C-19 observability/retention.
- Mode A E2E scenario from clean install → instance → users/auth → accounting/quota → subscriptions → certs/firewall → backup/restore → update → recovery; VM/browser/security scans; no open Critical/High without accepted risk (security plan applicable subset); fresh-install posture/port/TLS scan; DR drill with separate keys.
- Accepted risks G-E01..G-E12 recorded/owner-confirmed; dependency/licence inventory/SBOM traceability present (G-D04); docs/runbooks/known limitations sign-off (G-D12).

### Q8. What must be completed before the Centralized Multi-Server release?

Everything for Mode A plus (`G-D02` at M12–M13):
- M12: Go Agent remote mTLS HTTPS long-poll protocol parity; one-time enrollment/identity/rotation/revocation; outbound-only Agent-only installer; signed desired-state/assignments; PostgreSQL production adapter/role/TLS/backup/PITR; multi-tenant server management/isolation; remote ops/backup/restore/updates; decommission/recovery; NATed node VM E2E; offline/reconnect accounting reconciliation.
- All security plan Critical/High findings across both modes with regression evidence; tenant isolation/cross-tenant 404; PostgreSQL concurrency/lock/backup/crash tests; long-poll/proxy limits.
- M13: full MCPR (38 P0+P1 features), distro/systemd/arch matrix (G-D03), full security regression/pen-test (G-D06), upgrade/downgrade/migration + DR drills (G-D07), performance/scale characterization (G-D05), monitoring/retention/storage/disk-full evidence (G-D08), key custody/escrow runbook (G-D09), signed release ceremony/offline bundle (G-D10), fresh-install posture/port/TLS scan (G-D11), release docs/known limitations sign-off (G-D12), SBOM/licence inventory (G-D04), accepted risks owner sign-off.
- Full `security-implementation-plan.md` matrix (all Critical/High/T11) and `testing-strategy.md` M13 evidence; no unaccepted Critical/High.

## 2. Development Readiness assessment

| Field | Assessment |
|---|---|
| **Development Readiness** | **READY to begin M0 after explicit user approval** (controlled implementation). |
| Pre-Implementation Blockers | **None (Category A empty).** |
| First milestone | **M0 — Foundation and engineering skeleton** (`first-milestone-specification.md`), limited to Go module/layout, placeholder CLI/version, config/logging/release-manifest scaffolding, skeleton interfaces/test utilities, CI gates; no product features. |
| What may proceed next | After M0: M1 domain/persistence; after M1 interface freeze: M2 identity/API/audit and M3 helper/systemd in parallel; M4 local Agent/ops after M1–M3 contracts. |
| What must wait | Components listed in Q3 pending B/C gates; remote Agent/centralized waits for M4/M7/M11; frontend waits for M8 API freeze; firewall waits for VM harness; release waits for all D gates. |
| Security posture for development | Phase 4 PoC evidence is valid only within documented scope; unvalidated gaps (root systemd/nftables, cross-UID, modes, core↔authd HTTPS, Go Agent, full schema, Linux backup/installer) are explicit gates; no untested behavior classified as validated. |
| Permission boundary | **Development readiness is NOT deployment or release permission.** Starting M0 does not authorize installing/running H2MP for real traffic or skipping milestone gates. |
| Prerequisite action | Explicit user approval to start M0 only; `implementation/` remains unused until then. |

## 3. Release Readiness assessment

| Field | Assessment |
|---|---|
| **Release Readiness** | **NOT READY** — no production code exists yet; only Phase 4 PoC evidence. |
| First usable Standalone (Mode A) release | Requires M0–M11 + Mode A gates G-D01 and applicable C/B/D gates (Q7). |
| Centralized Multi-Server (Mode B/MCPR) release | Requires M0–M13 + full G-D02..G-D12, security matrix, performance/scale, pen-test, upgrade/DR, distro matrix (Q8). |
| Current blockers to any release | All product implementation missing; Phase 4 gaps listed in `phase-reconciliation.md` §4.3; security plan most Critical/High findings still design-only/partial; no installer/systemd/helper root evidence; no Mode A E2E. |
| Acceptance evidence required | Executed test evidence per `testing-strategy.md` §3, gate closure per `gate-matrix.md`, security regression per `security-implementation-plan.md`, signed acceptance records for D gates. |
| Personal-use legal scope | Legal/trademark/public-distribution clearance is **not** a release blocker per owner decision (G-E01); dependency/licence inventory/SBOM is recorded for traceability (G-D04). |
| Accepted risks | G-E01..G-E12 must be owner-confirmed; mitigations tested; any scope change (e.g., public distribution) reopens legal/trademark gates. |

## 4. Gate cross-checks performed

- **Gate matrix vs Phase 4 findings:** Phase 4 gaps (root systemd, nftables snapshot/apply/rollback, unrelated rule preservation, cross-UID SO_PEERCRED, root-owned file modes, core↔authd E2E, Go Agent protocol, complete schema/migrations, Linux backup/restore, installer/systemd, per-session kick, offline reconciliation, audit append-only) each map to a C gate in `gate-matrix.md` and a test plan in `testing-strategy.md` §4. Phase 4 "Not validated (gap)" FLM-04/EVO-02 explicitly remain open until G-C02 passes.
- **Security plan vs findings:** 5 Critical (FL-01, FL-02, FL-03, FLM-01, EVO-01), 31 ID-tracked High (`BLZ-01..04`, `ANY-01..08`, `ZP-01..02`, `FL-04..07`, `GEO-01..03`, `HIH-01`, `NDG-01..02`, `FLM-02..04`, `MSH-01`, `EVO-02..04`), 13 narrative High (#2-1/2/3/4/8/9, #4-1/2/3/6/7, #5-1/4) and T11 cautions are all present with original IDs in `security-implementation-plan.md`; statuses remain Phase 4 statuses; no finding dropped.
- **First milestone acceptance:** `first-milestone-specification.md` §10 has explicit numbered acceptance tests and explicit exclusions.
- **Deliverable existence:** all 9 implementation docs + `research/phase5-progress.md` + `research/phase5-consolidated-report.md` created; `research/progress.md` updated; existing docs/PoCs/repos preserved.

## 5. Final readiness statement

- **Pre-Implementation Blockers:** none (Category A empty).
- **Development Readiness:** **READY for controlled implementation starting with M0**, after explicit user approval.
- **Release Readiness:** **NOT READY**; Mode A release requires M0–M11 and G-D01; Mode B/MCPR release requires M0–M13 and G-D02–G-D12.
- **First Recommended Milestone:** **M0 — Foundation and engineering skeleton**.
- **Remaining Development Gates:** G-B01..G-B24 (component design gates), G-C01..G-C19 (integration/VM gates), plus G-C08/C-09/C-10 etc. as listed in Q3; E risks owner confirmation.
- **Remaining Release Gates:** G-D01 Mode A, G-D02 Mode B/MCPR, G-D03 distro matrix, G-D04 SBOM/licence traceability, G-D05 performance/scale, G-D06 security regression/pen-test, G-D07 upgrade/DR drill, G-D08 retention/disk-full, G-D09 key custody/escrow runbook, G-D10 signing ceremony/offline bundle, G-D11 posture/port/TLS scan, G-D12 docs/runbooks/limitations.
- **Stop condition:** Phase 5 ends here; **do not create production code or start implementation automatically. Wait for explicit user approval.**
