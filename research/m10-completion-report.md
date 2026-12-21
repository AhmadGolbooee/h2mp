# M10 Completion Report - Certificates, ACL/ACME, Firewall & Hysteria 2 Port Hopping

Date: 2026-12-22. Status: **M10 COMPLETE within the approved standalone scope,
with documented partial/blocked items (DNS-01, public ACME staging, panel TLS
runtime). M11–M13 NOT STARTED / NOT AUTHORIZED — stop and await explicit
approval.**

## 1. Approved scope, preflight and decisions

- The mandatory preflight was completed and written **before implementation**
  at `research/m10-preflight-report.md` (18 required sections, blockers/open
  questions, recorded implementation decisions, conclusion **PROCEED**).
- Preserved: M0–M9 behavior/history/ADRs, pinned Core `v2.14.1`
  (`9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256
  `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`),
  privilege separation (CP/Agent/authd non-root; root only via restricted
  Helper), tenant isolation, accounting/quota/subscription semantics, existing
  auth/RBAC/CSRF/idempotency/audit framework.
- Recorded decisions implemented: HTTP-01 ACME only with existing
  `golang.org/x/crypto/acme` (DNS-01 blocked pending G-B16/OQ-19; TLS-ALPN-01
  not selected; no provider SDK/inert controls); panel TLS runtime/ACME is an
  explicit M11 boundary; Core server keeps one base UDP port and Helper owns the
  redirect (official manual path, no root/CAP_NET_ADMIN for Core); OS port
  availability via narrow Helper bind probe; actual firewall state via
  Agent/Helper observe; managed rules limited to `accept|redirect` on
  `inet h2mp` (no drop/lockout rules); forward-only migration `0009_m10_network`
  after unchanged 0001–0008; standalone Mode A only (M12 remote execution not
  implemented and not shown as functional); no production ACME issuance or
  live host firewall mutation in tests.

## 2. Implemented functionality

- **Certificate inventory:** list/get/import/generate/verify/delete; actual
  certificate+key validation (chain, validity, SANs, key match, fingerprint,
  key algorithm); encrypted private-key storage; metadata-only API responses;
  compatibility/impact preview and certificate-only assignment hot reload with
  safe detach/delete guards.
- **ACME HTTP-01:** tenant-scoped encrypted ACME accounts, account create/list,
  bounded HTTP-01 issuance and in-place renewal; HTTPS directory validation
  (test-only loopback HTTP flag), bounded timeouts/retries, redacted errors,
  validation of issued material, old-certificate preservation on renewal
  failure; scheduled due-renewal entry point.
- **Firewall:** desired rule CRUD/validation/priority/group; deterministic
  typed `inet h2mp` compiler/plan; desired/actual/drift view; observe/apply/
  rollback through typed Agent/Helper operations with automatic pre-apply
  snapshot, post-apply verification/digest, atomic failure rollback and
  preservation of unrelated IPv4/IPv6 tables; confirmation required.
- **Ports:** generalized UDP/TCP allocation/reservation/auto-allocation/
  release/conflict detection/concurrency; inventory context (instance/config/
  firewall/conflict); bounded Helper bind-availability checks; unknown on
  Helper outage/failure; history.
- **Hysteria 2 hopping:** profile CRUD/validation/preview/apply/disable/delete/
  rollback; base-port exclusion; one active profile per instance; UDP hopping
  allocation + managed ripple redirect rule; operation-driven state/snapshot
  tracking; official client config formats extended (URI range-only, Clash
  `ports`/`hop-interval`, sing-box `server_ports`/`hop_interval`, JSON
  metadata) with no insecure fields.
- **Frontend:** permission-aware Certificates, Firewall, Ports and Hopping
  pages on the M9 design system with real APIs, confirmation/critical-action
  flows, honest unknown/stale/failed states, responsive layout and accessibility
  checks; embedded SPA rebuilt.
- **Persistence/ops/tests/docs:** forward-only migration 0009 (SQLite/
  PostgreSQL), dual-dialect repositories/contracts, OpenAPI 3.1 `1.0.0-m10`,
  Linux root/netns + real pinned-Core hopping E2E + PostgreSQL harness, API/
  backend/frontend/design-system/helper-protocol/persistence/provenance/threat
  docs, evidence logs/README and completion report.

## 3. Changed files and components

- **Domain/persistence:** `internal/domain/network_m10.go` (+ tests/fuzz corpus);
  `internal/store/network.go`, `internal/store/store.go`;
  `internal/store/migrations/{sqlite,postgres}/0009_m10_network.sql`;
  `internal/store/{sqlite,postgres}/network.go`; migration tests for SQLite/
  PostgreSQL; `internal/store/storetest/contract_m10.go`; updated migration/
  store expectations.
- **Core/network/ACME/helper/agent/ops:** `internal/core/{cert.go,document.go}`
  options; `internal/network/firewall.go` (+ tests/fuzz); `internal/acme/
  client.go` (+ mock CA tests); `internal/helper/{firewall.go,firewall_linux.go,
  protocol.go,server.go,network.go}` (+ M10 unit/root/Core E2E tests);
  `internal/agent/{m10_network.go,runtime.go,m5_core.go}`;
  `internal/ops/registry.go`.
- **Services/API/clientconfig:** `internal/app/{certificates.go,acme.go,
  firewall.go,ports.go,hopping.go,instances.go,subscriptions.go}`;
  `internal/api/{handlers_m10.go,routes.go}` with OpenAPI schemas/query params;
  API tests (`m10_network_test.go`, `m10_acme_mock_test.go`,
  `m10_rbac_test.go`, `m10_task_state_test.go`, `m10_openapi_test.go`);
  `internal/app/m10_acme_failure_test.go`;
  `internal/clientconfig/render.go` + hopping render tests;
  `internal/testutil/repo_constraints_test.go`.
- **Frontend:** `web/src/views/{CertificatesView,FirewallView,PortsView,
  HoppingView}.vue`; router/AppShell/API types; `web/tests/e2e/m10-network.spec.ts`;
  rebuilt `internal/web/dist/**`.
- **Scripts/docs/evidence:** `scripts/m10-linux-tests.ps1`, `ci.ps1`/`ci.sh`
  fuzz additions; docs `api-m10.md`, `m10-network-backend.md`,
  `m10-frontend.md`, updates to `helper-protocol.md`, `persistence.md`,
  `provenance-and-dependencies.md`, `m9-design-system.md`, `threat-model.md`,
  `web/README.md`; `research/m10-preflight-report.md`,
  `research/m10-completion-report.md`, `research/m10-evidence/README.md`,
  `research/m10-evidence/run_m10_core_hopping_e2e.sh`,
  `research/m10-evidence/logs/*`, `research/progress.md`.

## 4. Architecture, privilege separation and data flow

- Browser SPA uses same-origin `/api/v1` with session cookie/CSRF or scoped API
  key/bearer; API middleware/auth/RBAC/tenant derived from principal; app
  services authorize permissions and create audit entries and operations.
- Certificate/ACME private material is encrypted with the existing AES-256-GCM
  envelope using record AAD (`h2mp:certificate:key:v1:<tenant>:<cert>` and
  `h2mp:acme:account:key:v1:<tenant>:<account>`); plaintext exists only in
  process memory for validation/issuance/deployment.
- Network changes are typed operations (`network.firewall.observe`,
  `network.firewall.apply`, `network.firewall.rollback`,
  `network.ports.check`) with max attempts 1, closed parameters/results,
  operation target locks, audit and terminal result processing in the
  completion transaction. Agent executes them only through Helper RPC; Helper is
  the only root process and owns `inet h2mp`, snapshots and port probes. No
  shell/arbitrary nftables/unit/path/URL/command API exists.
- Configuration assignment preserves existing rendered Core YAML/stats secret
  and changes only certificate/key, relying on the existing M5 certificate-only
  file write/health check/hot reload path and rollback on failure.

## 5. Certificates inventory, import, generation, verification and assignment

- Import accepts cert chain + matching private key, rejects malformed/weak/
  mismatched/expired/not-yet-valid material and invalid SANs; generated certs
  use existing Core self-signed primitives. Responses expose public cert PEM and
  metadata plus verification status/key-match only; `key_pem` is write-only.
- Verification re-reads actual material, decrypts key, revalidates and updates
  `last_verified_at`/status (`valid`/`expiring`/`expired`). Imported
  `auto_renew` is stored but only ACME rows are renewable (non-ACME -> 409).
- Assignment preview checks SAN compatibility/instance ownership; assign
  requires `certificate:write` + `instance:config:write` + `instance:operate`
  and explicit confirmation, creates a cert-only config revision and enqueues
  `core.config.apply`; test proves generation 1 and 2 have equal
  `config_sha256` while certificate fingerprint changes. Deleting assigned or
  detaching currently deployed material is refused safely.
- API tests cover generate/list/verify/import/redaction, wrong key/PEM
  rejection, assignment preview/confirm/revision, missing confirmation 422.

## 6. ACME HTTP-01 issuance, renewal and DNS-01 blocker

- `internal/acme` uses pinned `golang.org/x/crypto/acme` for directory
  discovery, account registration, order/authorization, HTTP-01 challenge
  server, CSRs and finalization. Directory URL validation requires HTTPS except
  test-only loopback HTTP; HTTP-01 listen host/port bounded; domains
  1–32 non-wildcard FQDNs; request context timeout 2 minutes; HTTP client
  timeout 30 s with bounded retries and redirect scheme check.
- ACME accounts are tenant-scoped metadata with envelope-encrypted account key
  (verified at rest; no key in API/list). Issue creates validated inventory with
  encrypted key; renewal updates in place. Failure records
  `renewal_status=failed`/redacted error and **preserves previous cert/key/
  fingerprint** (tested against unreachable CA).
- Local RFC 8555 mock CA tests prove real client issuance and renewal through
  the API, redacted responses and non-ACME renewal conflict. No public CA is
  contacted.
- **Blocked/partial:** DNS-01 provider automation/credentials are not
  implemented (G-B16/OQ-19); no provider SDK/fake endpoints. TLS-ALPN-01 not
  implemented. Panel TLS runtime/ACME remains M11 boundary with static startup
  flags unchanged.

## 7. Firewall desired/actual/drift, typed compile and apply/rollback

- Domain validation restricts rules to `accept|redirect`, udp/tcp, ipv4/ipv6,
  valid port range, optional masked source CIDRs, redirect target only for
  redirect, owner `h2mp`; drop/raw nft/other table/global flush are
  unrepresentable. Shared `internal/network` compiler emits deterministic
  `table inet h2mp` only; Helper aliases the same model/compiler.
- Plan shows compiled script/desired SHA-256/counts, observed state, actual
  known, drift and warnings. Drift flags presence mismatch, missing digest,
  rules not applied or applied hash differing from observed digest; initial
  pending rules report drift with unknown-actual warning.
- Apply requires confirmation, enqueues typed task; Helper snapshots only `inet
  h2mp`, applies delete-if-present + script in one `nft -f -`, validates
  resulting presence/content, captures digest and restores snapshot on failure.
  Rollback restores exact digest-verified snapshot and returns restored digest.
  App persists actual/desired/source/last error and marks rules/profile state;
  failed apply keeps prior observation and records error. No blind retry.
- Isolated netns root test seeds unrelated IPv4/IPv6 filter/NAT tables, applies
  UDP range redirect + accept, verifies observed digest/table and snapshot
  0700/0600 modes, rolls back, asserts H2MP removed and unrelated table content
  byte-for-byte unchanged.
- OpenAPI/API tests cover rule CRUD, plan, apply/observe/rollback operation
  transitions and reject drop/redirect invalid input.

## 8. Port inventory, allocation, conflict detection and availability

- Uses existing `port_allocations` with `last_checked_at`/`check_status`;
  supports reserve range and pool auto-allocation (count <= 1024), overlap
  conflict 409, release and history. SQLite immediate transactions and
  PostgreSQL advisory locks enforce transactional overlap checks; shared
  contract test covers allocate/overlap/list/check/release/cross-tenant.
- List adds instance/config/firewall/conflict context. New allocations always
  `check_status=unknown`; Helper `network.ports.check` performs a bounded
  1–64 unique-port local bind probe; succeeded result sets available/unavailable
  (any unavailable makes allocation unavailable); failed Helper task leaves
  status unknown. Tests cover available, unavailable, failure stays unknown,
  RBAC/tenant isolation and history.
- Residual documentation: patch-check vs simultaneous OS bind is inherently a
  point-in-time probe, and DB range overlap is enforced transactionally/with
  advisory lock rather than dialect-specific exclusion constraints (portable
  SQLite/PostgreSQL design).

## 9. Hysteria 2 port hopping and client configuration formats

- Pinned Core source checked: server built-in range uses `nft`/`iptables` as the
  Core process; H2MP deliberately keeps core unprivileged, listens on one base
  port and uses Helper-owned `inet h2mp` prerouting redirect (official manual
  setup equivalent).
- Profiles validate UDP only, range <= 4096, fixed interval 5–86400 s, random
  `5 <= min <= max <= 86400`, one active profile per instance, name unique;
  preview reports base port/range/interval/redirect/overlap warnings and URI
  interval limitation. Apply rejects ranges containing base port, reserves/
  reuses UDP hopping allocation, creates/replaces managed redirect rule
  (`rule_group=hopping`) and enqueues firewall apply; active status/snapshot
  set only on success. Disable/delete detach rules/release allocation; rollback
  restores last snapshot.
- Client renderer tests cover URI (`host:start-end`, no invented interval),
  Clash/Mihomo (`ports`, `hop-interval`, fixed/random), sing-box
  (`server_ports`, `hop_interval`, no `server_port` conflict, `insecure:false`),
  JSON metadata, invalid range/interval rejection; M8 renderer/QR behavior
  preserved.
- **Real Core E2E:** unmodified pinned Core server and official Core client in
  two disposable network namespaces linked by veth; Helper applies UDP
  20000–20010 -> 24443 redirect; client uses `server: <ip>:20000-20010`,
  `hopInterval: 5s`; payload round-trip succeeds before and after hop, table
  verified and rollback digest returned: **PASS** in 6.57 s.

## 10. API completion, OpenAPI and schemas

- Additive M10 routes cover certificates/ACME/firewall/ports/hopping
  (`docs/api-m10.md` table). Existing routes unchanged; static routes precede
  parameterized; unknown query params rejected; allowlisted filters/limits;
  confirmations enforced for apply/rollback/assign/disable; idempotency headers
  on mutating routes; problem+JSON/tenant 404 preserved.
- OpenAPI 3.1 version updated to `1.0.0-m10`, M10 query params and component
  request schemas added
  (`CertificateImportRequest`, `CertificateGenerateRequest`,
  `CertificateAssignmentRequest`, `ACMEAccountRequest`, `ACMEIssueRequest`,
  `ACMERenewRequest`, `FirewallRuleRequest`, `FirewallConfirmRequest`,
  `FirewallRollbackRequest`, `PortAllocationRequest`, `HoppingProfileRequest`).
  `key_pem` marked writeOnly; test verifies all M10 request bodies resolve to
  documented refs, no secret/ciphertext schema fields, route/method/operationId/
  security parity.
- Existing pagination/lists remain bounded; operations endpoints reused for M10
  task IDs.

## 11. Persistence, migration 0009 and SQLite/PostgreSQL parity

- Forward-only `0009_m10_network` in both dialects: certificate origin/
  verification/renewal/key columns + index; firewall rule group/description/
  priority + index; port check columns; new `acme_accounts`, `hopping_profiles`
  (checks, active partial unique, indexes), `firewall_state`; 0001–0008
  untouched.
- Repository interfaces/implementations for Certificates, ACMEAccounts, Firewall
  rules/state, PortInventory and Hopping; shared `M10NetworkContracts` exercises
  CRUD/list/filters/tenant 404/overlap conflict/advisory allocation/check status/
  release/reuse on SQLite and PostgreSQL 16.2.
- Upgrade/backup tests: SQLite `TestSQLiteM10MigrationUpgradeAndBackupRestore`
  v8→v9 tables/columns, rerun no-op, `VACUUM INTO` backup restore schema v9
  integrity ok; PostgreSQL `TestPostgresM10MigrationUpgradeFromM9` v8→v9
  table/column/rerun checks. Both PASS under WSL Linux harness.
- `docs/persistence.md` M10 addendum records schema/invariants/limitations
  (no DNS credential tables, no CA revocation, no remote state).

## 12. Backend services and operation integration

- Services in `internal/app` enforce permission checks, tenant scopes,
  validation, auditing, profile/rule state, operation enqueues and terminal
  result persistence (`onTerminalNetworkTask` inside completion transaction):
  observe updates actual hash/presence preserving desired; apply updates state/
  rules/profile or records failure; rollback stores restored digest; port check
  updates allocation status only on succeeded result. Operations use existing
  engine leases/idempotency; destructive apply/rollback max attempts 1.
- Certificate-only assignment uses `GenerateConfigDocumentWithOptions` to
  preserve existing auth/stats secret and rendered YAML; existing
  `ApplyInstanceConfig`/DesiredState path handles hot reload/rollback.
- `RenewDueCertificates` system principal includes required permissions;
  renewal failure preserves old material and records redacted error.
- Standalone-only local agent/server resolution enforced (no remote target).

## 13. Helper/Agent typed protocol changes

- Shared `internal/network` firewall model extended with destination port range
  and local redirect target; compiler validates redirect only in nat prerouting
  and DNAT only loopback, emits deterministic `inet h2mp`. Helper operations:
  existing `firewall.plan/apply/rollback` updated (`apply` returns
  `present`/`after_sha256`, rollback returns restored `sha256`), new
  `firewall.observe` and `network.ports.check`; protocol table/counts/timeouts
  bounded; no raw expressions/paths.
- Ops registry adds closed task types `network.firewall.observe/apply/rollback`
  and `network.ports.check` with strict params/result validation; parameter
  limit 16384 for bounded compiled rule sets; Agent executes only via typed
  Helper RPC with strict decode/result shape checks and closed error mapping.
- Helper unit tests cover compiler/unsafe rules/port probe; root netns test
  covers real nftables apply/observe/rollback preservation and snapshot modes;
  real Core E2E covers live redirect/hopping through the Helper RPC path; Agent
  fake-helper test `TestM10ExecuteNetworkTasksThroughTypedHelper` covers all
  four network task types, parameter/result shape validation, malformed result
  fail-closed behavior and closed helper-error mapping; API operation state
  tests cover the control-plane task/result flow.

## 14. Frontend pages, design system, accessibility and SPA embedding

- `CertificatesView`, `FirewallView`, `PortsView`, `HoppingView` added to
  permission-filtered Security navigation and lazy router; reuse M9 design
  system (`AppBadge`, `AppModal`, `AppSkeleton`, `AppConfirm`, toasts).
- Real API-only controls: certificate import/generate/verify/assign/preview/
  renew/delete; ACME account/issue; managed firewall rule editor with typed
  fields only + plan/observe/apply/rollback; port allocate/check/release/history
  with unknown state labels; hopping preview/apply/disable/rollback with URI
  interval note. Confirmations/impact text for sensitive actions; write-only
  key inputs; no raw nft editor, no fake DNS/TLS/remote controls.
- Design system docs updated (M10 addendum); `docs/m10-frontend.md` documents
  page behavior/limitations. `npm run typecheck`, `lint`, `test` (5 files/23
  tests), `build` PASS; embedded SPA committed.
- Playwright real-server flow passes certificate generation/verify, firewall
  create/delete/plan, port allocate/check/release, hopping create/preview plus
  Axe WCAG A/AA no serious/critical violations and no console/page errors; M9
  E2E regression 4/4 preserved (total 5 passed).

## 15. Standalone vs centralized/M12 boundary and deferred controls

- All M10 operations are implemented for standalone Mode A local
  Agent/Helper only. No remote server execution, enrollment, mTLS multi-server
  propagation or distributed reconciliation is implemented (M12 not
  authorized); UI exposes no fake remote selector and docs state the boundary.
- Deferred/unsupported: DNS-01 provider automation (blocked G-B16/OQ-19),
  TLS-ALPN-01, panel TLS runtime/ACME (M11 boundary), CA revocation, real
  third-party Clash/Mihomo/sing-box client binary tests, public CA staging/
  production tests, PostgreSQL physical backup/live cutover, final hardening/
  performance/DR (M11–M13).

## 16. Security controls, RBAC, tenant isolation and redaction

- Existing auth/CSRF/API key/rate-limit/audit middleware reused; permission
  catalogue unchanged (`certificate:read/write`, `firewall:read/write`, etc.).
  Viewer/Auditor read, write controls require write/instance permissions; tests
  verify Viewer forbidden write routes (403) and allowed reads; cross-tenant
  owner gets 404 for M10 resource IDs across certificates/rules/ports/hopping.
- No root added to CP/Agent/authd; only peercred-verified Helper performs
  privileged nftables/snapshot/bind work; no shell/arbitrary command/path/URL.
  Firewall managed model excludes drop/policy changes; confirmation and
  snapshot/rollback safeguards present.
- Private cert/ACME keys encrypted with AAD, never serialized by APIs/logs/
  audits; API tests use key/PEM canaries and verify no `PRIVATE KEY`/
  `key_ciphertext`/`key_pem` leakage on list/get/issue/renew/generate/import.
  ACME error redaction; non-loopback HTTP directory rejected.
- Helper snapshot custody `0700` dir/`0600` file asserted in root netns test;
  existing M3/M5 file-mode/symlink checks unchanged; M10 keys are DB envelopes
  (no new certificate key filesystem directories).

## 17. Audit, idempotency and confirmation safeguards

- Audited actions cover certificate/ACME/firewall/port/hopping lifecycle with
  metadata restricted to names/ranges/fingerprints/operation IDs/status (no
  secrets/challenge tokens). Mutating HTTP routes register idempotency keys;
  tests exercise confirm requirements (assign/apply/rollback/disable) and
  operation target lock conflicts. Existing audit hash chain/append-only
  behavior preserved (M0–M9 suites pass).
- Operation engine terminal processing is transactional; failed network tasks
  record error codes honestly without replacing prior observations/certificates;
  no automatic destructive retries (`max_attempts=1` for network tasks).

## 18. Tests executed and exact results

- **Windows Go:** `gofmt -l .` PASS; `go vet ./...` PASS; `go test -count=1
  ./...` PASS all packages incl. new `internal/acme`, `internal/network`, M10
  API/app/domain/helper/store tests and M0–M9 regressions; static/secret/
  provenance PASS; `scripts/ci.ps1` **CI: PASS** (build, M0 acceptance, short
  fuzz runs `FuzzDecodeManifest`, `FuzzCompileNeverEscapesTypedModel`,
  `FuzzM10DomainAndEmailValidators`; race step NOT VERIFIED).
- **Race:** `CGO_ENABLED=1 go test -race ./...` failed at `cgo: C compiler
  "gcc" not found` — **NOT VERIFIED** (no pass claimed; log archived).
- **Database:** SQLite M10 migration/backup + full contract suite PASS; real
  PostgreSQL 16.2 under WSL M10 migration/rerun + full contract suite including
  `M10NetworkContracts` PASS (`LINUX_TEST_RC=0`).
- **Linux WSL harness (`scripts/m10-linux-tests.ps1`):**
  **M10 LINUX TESTS: PASS** exit 0 — cross-compiled Linux binaries; SQLite M10
  + M9 + full contracts; M10 API/app/clientconfig/embedded SPA; full M0–M10
  API/app/server/CLI/backup/schedule/monitor/logging regression; PostgreSQL
  16.2 M10 + full contracts; isolated `unshare -n` root firewall preservation/
  rollback + snapshot modes PASS; two-namespace real pinned Core hopping E2E
  PASS (6.57 s).
- **Frontend:** `npm run typecheck` PASS, `npm run lint` PASS (zero warnings),
  `npm test` PASS 5 files / 23 tests, `npm run build` PASS; Playwright PASS
  **5/5 tests** (M10 flow + 4 M9 regressions) with Axe no serious/critical
  violations and console/page errors empty.
- Logs archived under `research/m10-evidence/logs/` and indexed in
  `research/m10-evidence/README.md`.

## 19. ACME mock/staging evidence and failure preservation

- `internal/acme/client_test.go` runs the real `x/crypto/acme` client against a
  local stdlib RFC 8555 HTTP-01 mock CA: directory discovery, account
  registration, order/authorization, HTTP-01 token served and fetched, CSR
  finalization, PEM parsing and key parse.
- `internal/api/m10_acme_mock_test.go` runs full API account create ->
  HTTP-01 issue -> list/get redaction -> in-place renewal -> non-ACME conflict
  against the mock CA; cert validity adjusted to app fixed test clock; no public
  CA contacted.
- `internal/app/m10_acme_failure_test.go` verifies encrypted account key at
  rest and renewal against unreachable CA records failed status/attempt/error
  while preserving original cert PEM/fingerprint/key and no key leakage.
- No production ACME issuance or production credentials are used anywhere.

## 20. Tests not executed, skipped and reasons / NOT VERIFIED

- `go test -race ./...` — **NOT VERIFIED**, no GCC/C compiler available.
- Real Let's Encrypt staging/production ACME issuance — **NOT VERIFIED**, no
  public domain/port-80 exposure; local RFC 8555 mock CA used instead. No
  production issuance performed.
- DNS-01 provider automation/credentials — **BLOCKED/PARTIAL** pending
  G-B16/OQ-19; no provider SDK or fake endpoints; TLS-ALPN-01 not selected.
- Panel TLS runtime/ACME — deferred M11 boundary (startup flags only).
- Real Clash/Mihomo/sing-box/mobile client binaries — **NOT VERIFIED** (not
  bundled); renderer fixtures + pinned source semantics verified; official
  pinned Core client/server hopping verified E2E.
- M12 remote Agent/mTLS/multi-server/remote certificate/firewall execution —
  not authorized/implemented; standalone only.
- Windows root firewall/network-namespace tests — not applicable; WSL2 Linux
  isolated netns evidence used. PostgreSQL verified under WSL2 PostgreSQL 16.2.
- PostgreSQL physical backup/PITR/live cutover, final hardening/performance/DR/
  installer/update/external notifications — M11–M13 scope, not started.
- Manual screen-reader/mobile-device/non-Chromium browser audits — not
  executed; automated Playwright Chromium + Axe evidence used.

## 21. Gate-by-gate status

- **G-B16 PARTIAL/BLOCKED:** HTTP-01 account/issue/renew/failure/mock-CA
  evidence complete; DNS-01 provider/credentials blocked (OQ-19) with no fake
  controls; public CA staging NOT VERIFIED; panel TLS runtime deferred.
- **G-C02 PASS:** shared typed compiler + Helper table-only snapshot/plan/
  apply/observe/rollback + root isolated netns test seeding unrelated IPv4/IPv6
  filter/NAT tables with byte-for-byte preservation and rollback; rejects
  global flush/other tables/unsafe actions; snapshot modes 0700/0600.
- **G-C04 PASS (M10 scope):** Helper snapshot directory/file modes verified on
  Linux; M10 certificate/ACME keys stored only as DB envelopes (no new key
  directories); existing M3/M5 Linux file-mode/symlink/ownership tests/evidence
  preserved and unchanged. Windows mode tests not used as evidence.
- **G-B03/G-C17:** client hopping renderer tests PASS (URI/Clash/sing-box/JSON,
  no insecure, URI interval limitation documented); API/OpenAPI parity PASS;
  browser UI uses real APIs; generated SDK/real third-party client binaries not
  verified.
- **G-C18/G-B20 preserved:** strict CSP/embedded SPA/design-system/Axe/M9
  Playwright regression PASS with new M10 pages.
- **G-C16 strengthened:** RBAC/tenant/CSRF/idempotency/redaction tests for M10
  added and passing; existing M2/M8/M9 controls preserved.
- **G-B02/B04/G-C15/Ops/audit/etc. preserved:** M0–M9 suites pass; no new
  retention/DR claims; M11–M13 gates not closed.

## 22. Dependencies, provenance and license changes

- **No new Go module/version** (`go.mod`/`go.sum` unchanged from M9); ACME uses
  already pinned `golang.org/x/crypto v0.62.0` (`golang.org/x/crypto/acme`,
  BSD-3-Clause) with import allowlist restricted to `internal/acme/`; no
  `acme/autocert`, no DNS provider SDK.
- **No new frontend package** (`package.json`/lockfile unchanged); M10 views
  use existing M9 design system/runtime.
- No new DB driver or Core change; pinned Core binary/commit/SHA-256/size
  unchanged. Test-only local mock CA uses Go stdlib; Linux harness tests use
  distro nftables/WSL/PostgreSQL packages only.
- `docs/provenance-and-dependencies.md` M10 addendum records each component,
  scope/license/provenance and test-only status; static constraints updated for
  `internal/acme` network/URL imports and `net/netip` in domain/network.

## 23. Defects found and fixed during verification

- Restricted firewall `family` validation/UI/tests consistently to
  `ipv4|ipv6` (removed unsupported `dual` acceptance).
- Added closed operation target types for network observe/probe/apply tasks so
  operations enqueue correctly.
- Fixed drift detection when observed `inet h2mp` is present with no desired
  rules (table presence/digest checks).
- Fixed rollback result/state handling to return and persist restored observed
  SHA-256 instead of stale actual digest.
- Replaced `net` import in domain with `net/netip` to satisfy M0 static
  constraints.
- Fuzz-discovered test assertion issue for trimmed domain input fixed in fuzz
  invariant (production validation already trimmed and rejected embedded
  forbidden characters); corpus seed retained.
- Real Core E2E helper connection idle timeout during intentional hop wait
  adjusted in test helper (test-only; production helper/protocol unchanged).

## 24. Git commits and evidence pointers

- Preflight: `research/m10-preflight-report.md`.
- Implementation commits (prior history preserved; no rebase/amend):
  - `82bf9eb` — `feat(m10): certificates ACME HTTP-01 firewall ports hopping backend`
  - `c25a971` — `feat(m10): add certificates firewall ports hopping SPA pages`
  - `8be2e43` — `test(m10): assert firewall snapshot directory and file modes`
  - `ff2b1a2` — `test(m10): verify Agent network task execution through typed helper`
  - `31cf9fd` — `docs(m10): add API/backend/frontend docs, evidence and 25-section completion report`
  - final hash-record follow-up commit updating this hash list/progress and
    refreshing the final Windows/CI logs after the added Agent test.
- Evidence: `research/m10-evidence/README.md`,
  `research/m10-evidence/run_m10_core_hopping_e2e.sh`,
  `research/m10-evidence/logs/{gofmt,go-vet,go-test-windows,go-test-race,ci-windows,static-check,frontend-typecheck,frontend-lint,frontend-unit,frontend-build,playwright-e2e,m10-linux-tests,core-hopping-e2e}.log`.
- Prior M0–M9 history/ADRs preserved; untracked
  `research/m2-fast-verification-*` files left untouched.

## 25. Scope confirmation, stop and review

- **M10 COMPLETE** within the approved standalone scope; all required
  deliverables exist: preflight report, completion report (25 sections),
  evidence README/logs/scripts, progress update, API/OpenAPI/backend/frontend/
  design-system/helper-protocol/persistence/provenance/threat docs, migration
  0009 and SQLite/PostgreSQL upgrade/backup/contract tests, root netns firewall
  evidence, ACME mock-CA issuance/renewal/failure evidence and real pinned-Core
  two-namespace hopping E2E evidence.
- Honest partials/blockers: DNS-01 provider automation (G-B16/OQ-19),
  public ACME staging/production issuance, panel TLS runtime/ACME (M11
  boundary), third-party client binaries, race detector, and all M12 remote/
  multi-server behavior.
- **After this report: STOP. M11–M13 are NOT STARTED / NOT AUTHORIZED. Await
  explicit M11 authorization before any further milestone work.**
- Review checklist: inspect `research/m10-preflight-report.md`,
  `research/m10-evidence/README.md` + logs, `docs/api-m10.md`,
  `docs/m10-network-backend.md`, `docs/m10-frontend.md`, and run
  `scripts/ci.ps1`/`scripts/m10-linux-tests.ps1`; verify local embedded SPA
  review dataset via `go run ./scripts/e2e-server` (login `owner` /
  `e2e-owner-passphrase-123`, tenant `default`) if desired.
