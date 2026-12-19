# Phase 5 — WP4: Dependency Graph and Development Order

- **Status:** COMPLETE (2026-12-19). Planning only.
- **Principle:** dependencies follow data/interface stability, not desired speed. Components may run in parallel only after the shared domain and persistence contracts they consume are frozen (M0/M1). Host-affecting work requires Linux VM evidence; no component is integrated on mocks alone.
- **Notation:** `M#` = implementation milestone (`milestone-plan.md`); `C##` = component (`component-strategy.md`); `G-*` = gate (`gate-matrix.md`).

## 1. Milestone dependency graph (Mermaid)

```mermaid
flowchart TD
    M0["M0 Foundation & engineering skeleton"]
    M1["M1 Shared domain & persistence (SQLite + PG contracts)"]
    M2["M2 Identity, sessions, RBAC, audit & API framework"]
    M3["M3 Privileged helper, systemd & host operations"]
    M4["M4 Local Agent runtime & operations engine (Unix socket)"]
    M5["M5 Official core integration & instance lifecycle"]
    M6["M6 Local authd, users, credentials & policy"]
    M7["M7 Traffic accounting, quotas, sessions & kick"]
    M8["M8 Subscriptions, client configs & CLI/API completion"]
    M9["M9 Web frontend & browser security"]
    M10["M10 Certificates/ACME, network/firewall & port hopping"]
    M11["M11 Observability, backup/recovery, verified updates & Mode A release"]
    M12["M12 Centralized Agent transport, PostgreSQL profile & multi-server ops"]
    M13["M13 Hardening, release validation & MCPR (Mode A + Mode B)"]
    POST["Post-MCPR backlog (P2/P3, optional, not scheduled)"]

    M0 --> M1
    M1 --> M2
    M1 --> M3
    M1 --> M4
    M3 --> M4
    M2 --> M4
    M4 --> M5
    M3 --> M5
    M5 --> M6
    M2 --> M6
    M6 --> M7
    M5 --> M7
    M7 --> M8
    M6 --> M8
    M2 --> M8
    M8 --> M9
    M2 --> M9
    M5 --> M10
    M3 --> M10
    M8 --> M11
    M9 --> M11
    M10 --> M11
    M7 --> M11
    M2 --> M11
    M3 --> M11
    M11 --> M12
    M9 --> M12
    M2 --> M12
    M1 -. "PostgreSQL adapter can start after schema freeze" .-> M12
    M12 --> M13
    M11 --> M13
    M13 --> POST
```

### Allowed parallel development after interface freeze

- **After M1 (domain + repository contracts frozen):** M2 (identity/API/audit) and M3 (helper/systemd/VM harness) can proceed in parallel; M12 PostgreSQL adapter implementation can also begin in a branch against the C03 contract suite, but is not integrated until M12. M4 local Agent runtime can begin against C03/C06/C09 interfaces while M3 root VM work is underway; integration tests wait for G-C01/G-C03/G-C04.
- **After M5 (core config/instance contract frozen):** M6 (authd/users) and M10 (certificates/firewall/port hopping) can proceed in parallel; both consume M5 config/instance contracts and M3 helper. M10 nftables work requires G-C02 VM harness; M6 requires G-B06/G-B07/G-B08/G-B09 and G-C05.
- **After M8 (API contract/OpenAPI stable):** M9 frontend and M11 backup/observability/updates can proceed in parallel; M9 consumes frozen OpenAPI/auth/CSRF contracts, not unfinished backend internals. M11 depends on M8 API but its backup/update engines can be built while M9 screens are developed.
- **Do not parallelize prematurely:** no frontend work before M8 API/OpenAPI contract; no remote Agent transport (M12) before M4 local Agent runtime/protocol and M7 accounting interfaces are stable; no firewall/port-hopping implementation before M3 helper interface and G-C02 harness; no installer release claims before M11 update/signing and M3 unit work.

## 2. Component dependency graph (Mermaid)

```mermaid
flowchart LR
    C01["C01 Project/module structure"]
    C02["C02 Shared domain model"]
    C03["C03 DB abstraction & migrations"]
    C04["C04 SQLite adapter"]
    C05["C05 PostgreSQL adapter"]
    C06["C06 Control Plane server"]
    C07["C07 Agent runtime"]
    C08["C08 Agent enrollment/identity"]
    C09["C09 Agent comms & task execution"]
    C10["C10 Privileged helper"]
    C11["C11 Auth daemon (authd)"]
    C12["C12 Official core integration"]
    C13["C13 Traffic accounting"]
    C14["C14 Users & quota management"]
    C15["C15 Server & instance management"]
    C16["C16 Certificate management"]
    C17["C17 Firewall & networking"]
    C18["C18 Backup & recovery"]
    C19["C19 REST API"]
    C20["C20 CLI"]
    C21["C21 Web frontend"]
    C22["C22 Auth, sessions, RBAC, security"]
    C23["C23 Audit & observability"]
    C24["C24 Installation, upgrade, systemd"]

    C01 --> C02
    C01 --> C03
    C02 --> C03
    C03 --> C04
    C03 --> C05
    C02 --> C22
    C03 --> C22
    C02 --> C06
    C04 --> C06
    C05 -. "Mode B" .-> C06
    C02 --> C10
    C01 --> C10
    C22 --> C19
    C23 --> C19
    C06 --> C19
    C19 --> C20
    C19 --> C21
    C10 --> C24
    C22 --> C24
    C10 --> C07
    C07 --> C09
    C06 --> C09
    C09 --> C08
    C22 --> C08
    C10 --> C12
    C07 --> C12
    C09 --> C12
    C15 --> C12
    C12 --> C15
    C19 --> C15
    C06 --> C15
    C12 --> C11
    C14 --> C11
    C06 --> C11
    C11 --> C14
    C19 --> C14
    C12 --> C13
    C14 --> C13
    C07 --> C13
    C04 --> C13
    C13 --> C14
    C15 --> C16
    C10 --> C16
    C19 --> C16
    C15 --> C17
    C10 --> C17
    C19 --> C17
    C03 --> C18
    C10 --> C18
    C07 --> C18
    C19 --> C18
    C22 --> C23
    C03 --> C23
    C06 --> C23
    C19 --> C23
    C14 --> C20
    C15 --> C20
    C16 --> C20
    C17 --> C20
    C18 --> C20
    C22 --> C20
    C08 --> C09
    C07 --> C08
    C21 --> C19
    C24 --> C12
    C24 --> C07
    C24 --> C11
    C24 --> C10
    C24 --> C22
```

Arrows mean "must exist/be stable before the dependent can be integrated"; some pairs are mutually dependent at interface level (e.g., C12/C15, C11/C14, C13/C14) and must be co-designed with interface freeze before implementation.

## 3. Human-readable development order

### Phase A — Foundation (sequential, M0 → M1)

1. **M0 — Foundation** (`C01`, skeleton of `C02`/`C03` interfaces, manifest verification, CI/tests): creates module layout, build/version, logging/config contracts, test harness, placeholder signed-manifest verification. No product behavior. **No gate blocker; start here.**
2. **M1 — Shared domain & persistence** (`C02`, `C03`, `C04`, `C05` contract tests): domain types/validators/state machines; migration runner; full core schema for identity/tenancy/audit/operations plus repository contracts; SQLite adapter; PostgreSQL adapter contract tests. Gate `G-B13`, `G-B05` must close here. PostgreSQL production packaging waits for M12.

### Phase B — Platform core and host boundary (parallel after M1)

3. **M2 — Identity/auth/RBAC/audit/API framework** (`C22`, `C23` audit skeleton, `C19` conventions, `C06` skeleton): admin auth, sessions, CSRF, TOTP, API keys, RBAC, audit append/hash chain, idempotency/pagination/problem format, OpenAPI skeleton. Gates `G-B05`, `G-B18`, `G-B19`, `G-C08`, `G-C09`, `G-C16` (partial) apply.
4. **M3 — Helper, systemd & host integration** (`C10`, `C24` units/installer skeleton, VM harness): Go helper typed RPC, peercred, file ops, unit lifecycle, nftables engine; root VM tests for cross-UID, modes, systemd, nftables preservation. Gates `G-B17`, `G-C01`–`G-C04`, `G-C07`; `G-C02` closes when firewall engine is exercised (M3 harness or M10 integration).
5. **M4 — Local Agent runtime & operations engine** (`C07`, `C09` local, `C06` operations): Unix socket Agent contract, task state machine/leases/retries/step journal, helper client, desired-state cache; local Agent executes typed ops through helper. Depends on M1/M2/M3 interfaces; integration waits on C gates.

### Phase C — Data plane, auth and accounting (sequential core, some parallel)

6. **M5 — Official core integration & instances** (`C12`, `C15`, `C24` core unit, `C16` self-signed slice): core artifact verification/pin, typed config model/validation, apply/rollback via Agent+helper, systemd unit per instance, self-signed cert, stats/authd wiring, lifecycle. Gates `G-B01`–`G-B04`, `G-C01`/`G-C04`.
7. **M6 — Local authd, users & policy** (`C11`, `C14` users/credentials/policies): separate authd unit, loopback HTTPS callback with core, signed snapshot cache, live decisions, user CRUD/credentials, quota policy model. Gates `G-B06`–`G-B09`, `G-C05`, `G-C10` (auth part). M10 certificate/firewall work may run in parallel with M6 after M5 contract freeze.
8. **M7 — Traffic accounting, quotas, sessions & kick** (`C13`, `C14` quota enforcement, `C07` stats poller, sessions): cumulative polling without clear, WAL/dedupe/reset/gaps/rollups, quota enforcement, online/kick semantics, offline/reconnect integration. Gates `G-B24`, `G-C10`, `G-C14` (offline integration part).
9. **M8 — Subscriptions, client configs & CLI/API completion** (`C19` P0/P1 API, `C20` CLI, subscriptions module in C15/C19, `C12` client config renderer): subscription tokens/formats/headers/QR, client config fixtures, CLI command groups, OpenAPI completion. Gates `G-B03`, `G-B23`, `G-C17` (partial).

### Phase D — UX, auxiliary features and standalone release

10. **M9 — Web frontend & browser security** (`C21`): embedded Vue SPA all P0 workflows, generated API client, CSP/CSRF/XSS/accessibility tests, Playwright E2E. Gate `G-B20`, `G-C18`, `G-C16` full integration.
11. **M10 — Certificates/ACME, network/firewall & port hopping** (`C16`, `C17`, `C24` panel TLS): self-signed/ACME/DNS providers encrypted creds, panel TLS, nftables engine, port allocations, hopping/masquerade, SSRF checks. Gates `G-B16`, `G-C02`, `G-C04` (cert modes), `G-C05` if needed.
12. **M11 — Observability, backup/recovery, verified updates & Mode A release** (`C23`, `C18`, `C24` update/installer, `C20` backup/update CLI): metrics/alerts/diagnostics/retention, encrypted backup/restore, signed update/rollback, installer/upgrade/uninstall, Mode A E2E and release gate. Gates `G-B15`, `G-B19`, `G-B21`, `G-B22`, `G-C11`–`G-C13`, `G-C19`, `G-D01` (Mode A release).

### Phase E — Centralized multi-server

13. **M12 — Centralized Agent transport, PostgreSQL profile & multi-server ops** (`C08`, `C09` remote, `C05` production, `C06` multi-tenant, `C15` servers, `C07` remote mode, `C18` remote backup/update hooks): mTLS enrollment/rotation/revocation, long-poll channel, remote Agent installer, PostgreSQL production role/TLS/backup, multi-server management, remote ops/updates/backups. Gates `G-B10`–`G-B12`, `G-C06`, `G-C08` full, `G-C14` remote, `G-D02` prerequisites.
14. **M13 — Hardening, release validation & MCPR** (all components): full security regression/pen-test prep, distro/systemd/arch matrix, upgrade/downgrade/DR drills, performance/scale characterization, posture/TLS/port scans, docs/runbooks, SBOM/licence traceability, release signing ceremony. Gates `G-D01`/`G-D02` final, `G-D03`–`G-D12`.
15. **Post-MCPR (optional, unscheduled):** P2/P3 features (CORE-08/09/13/14, AUTH-05 full HWID, PANEL-07/13/14 full/17/18, OPS-05) only under separate design/security/licence traceability review; no baseline dependency.

## 4. Components that must be implemented first

- **C01** project/module structure and **C02** shared domain model + **C03** persistence contracts (M0/M1). Everything else depends on stable IDs, error codes, tenant scope, repository interfaces, operation state machine and migration rules.
- **C10 helper** and **C04 SQLite/C03 DB** are the next critical path for any host effect; **C22 identity/API security** is parallel critical path for any admin use.
- **C07 local Agent + C09 local operations** must precede core integration because the architecture forbids CP direct host mutation even in standalone Mode A.

## 5. Components that can be developed independently / in parallel

- **Parallel after M1:** C22 identity/security + C19 API conventions; C10 helper + C24 systemd/VM harness; C05 PostgreSQL adapter contract work; C02/C03 test fixtures.
- **Parallel after M5:** C11 authd + C14 user/policy model; C16 certificates + C17 firewall/network; C21 frontend (only after M8 API freeze); C23 observability; C18 backup engine (after M1 crypto/DB contracts).
- **Independent test/tooling:** release manifest verifier/signing test (M0), VM harness (M3), fixture generators/client parser fixtures (M8), canary scanners (M2/M11).
- **Not safely parallel:** frontend before API contract freeze; remote Agent transport before local Agent/protocol contract; installer release before helper/unit/signing; firewall before helper nftables engine/VM harness; backup release before crypto/DB/helper integration.

## 6. Critical integration dependencies

| Integration | Components | Gate(s) | Why critical |
|---|---|---|---|
| Helper ↔ Agent ↔ CP host operations | C10/C07/C09/C06 | G-C01/G-C03/G-C04/G-C07 | Only path for privileged effects; must work on real systemd/root modes |
| Core ↔ authd callback | C12/C11 | G-B07/G-C05/G-C10 | Auth/offline/quota/revocation depend on verified loopback HTTPS and exact callback shape |
| Core ↔ stats ↔ Agent accounting | C12/C07/C13 | G-B02/G-C10/G-C14 | Cumulative polling/reset/clear/kick semantics directly affect billing/quota correctness |
| CP ↔ Agent local Unix socket | C06/C07/C09 | M4 integration; G-C06 (Go parity later) | Mode A uses same Agent contract as Mode B; operations/task execution must be stable before core |
| CP ↔ Agent remote mTLS | C06/C08/C09/C07 | G-B10/G-B11/G-B12/G-C06 | Remote trust/replay/revocation/offline; WP3 was Python only |
| DB dual-dialect + migrations | C03/C04/C05 | G-B13/G-C08/G-C09 | All stateful modules; subset PoC not enough; audit/append constraints differ |
| Firewall engine ↔ helper | C17/C10 | G-C02 | Destructive NAT flush findings; IPv4/IPv6 preservation mandatory |
| Backup/restore ↔ DB/helper/Agent | C18/C03/C04/C05/C10/C07 | G-B14/G-B15/G-C04/G-C11/G-C12 | Key custody + POSIX modes + transactional restore + DR |
| Installer/updater ↔ units/helper/core | C24/C10/C12/C22 | G-B17/G-B22/G-C13/G-D10 | Supply-chain and systemd/privilege boundary |
| Auth/CSRF/RBAC ↔ API/CLI/UI | C22/C19/C20/C21 | G-C16/G-C17/G-C18 | Admin plane security and parity across three clients |
| Offline snapshot/WAL ↔ CP reconciliation | C11/C13/C07/C06 | G-B09/G-C14 | Availability vs quota/revocation trade-off must work end-to-end |

## 7. Components requiring Linux VM testing

| Component | Required VM evidence |
|---|---|
| C10 Helper | Root systemd unit ops, cross-UID SO_PEERCRED, root-owned socket/dir, file modes `0600/0640/0700`, symlink/openat2 confinement, nftables engine, systemd sandbox |
| C07 Agent / C09 local | Unix socket peercred, helper integration, core service survival, crash/restart, WAL/offline |
| C11 Authd / C12 core | Core → authd loopback HTTPS `insecure:false` (or accepted fallback), stats loopback/secret, core unit isolation, cert hot-reload/restart |
| C17 Firewall/network | nftables `inet h2mp` snapshot/plan/apply/rollback, unrelated Docker/NAT rule preservation IPv4+IPv6, resolver untouched, port hopping |
| C16 Certificates | File ownership/modes, self-signed/ACME staging, DNS token absence from core config/env/logs, panel TLS |
| C18 Backup/restore | Clean-host restore, partial/failed-health rollback, key escrow/custody, retention/secure modes |
| C24 Installer/systemd/updater | Fresh/upgrade/uninstall/reboot on distro matrix, systemd-analyze security, signed artifact rejection, offline bundle |
| C05 PostgreSQL | Production package install, least-privilege role, password/TLS, backup/restore/PITR, crash recovery |
| C13/C14 accounting/quota | Real core restart/reset, disable/expire/over-quota kick within poll bound, stats port scan |
| All | Fresh-install port/TLS/posture scan, disk-full/retention behavior, upgrade/downgrade/DR drills |

## 8. Components depending on unresolved Phase 4 conditions

| Component | Blocking gates (before development/integration) |
|---|---|
| C12/C15 core config | G-B01 (pre-apply validation), G-B02 (safety invariants), G-B03 (client TLS policy), G-B04 (pin/artifact), G-C01/G-C04 |
| C11/C14 authd/users | G-B06 (cache verifier), G-B07 (loopback HTTPS), G-B08 (cardinality), G-B09 (offline policy risk), G-C05 |
| C13/C15 sessions | G-B24 (per-session kick semantics), G-B02, G-C10 |
| C10/C17 helper/firewall | G-C01–G-C04 (root VM), G-B17 packaging target |
| C07/C08/C09 remote Agent | G-B10 (request integrity), G-B11 (rotation/revocation/key), G-B12 (long-poll), G-C06 |
| C18 backup | G-B14/G-B15 (key custody/params), G-C04/G-C11/G-C12 |
| C21 frontend | G-B20 (library/a11y baseline), G-C16/G-C18 |
| C23 observability | G-B05/G-B19/G-B21, G-C09/G-C19 |
| C24 installer/update | G-B17/G-B22, G-C13, G-D10 |
| C05 PostgreSQL | G-B13/G-C08/G-C09; production profile gates G-D02/G-D05 |
| All release | G-D01–G-D12; personal-use scope E-01 replaces legal/trademark gates |
