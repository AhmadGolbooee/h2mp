# M10 Evidence Index - Certificates, ACME HTTP-01, Firewall, Ports & Hopping

All executable evidence below was produced against the committed M10 source
state on Windows 10/11 + Go 1.27.3, WSL2 Ubuntu 24.04 root (nftables 1.0.9,
systemd 255, PostgreSQL 16.2), Node/npm and Chromium/Playwright. No production
firewall, certificate, port or service was modified; no production ACME CA was
contacted. Root firewall tests and the real Core hopping E2E ran inside
disposable `unshare -n` network namespaces.

## Evidence files (`research/m10-evidence/logs/`)

| File | Content / result |
|---|---|
| `gofmt.log` | `gofmt -l .` no unformatted files (exit 0): **PASS** |
| `go-vet.log` | `go vet ./...` no findings (exit 0): **PASS** |
| `go-test-windows.log` | `go test -count=1 ./...` full Go suite incl. new `internal/acme`, `internal/network`, M10 API/app/domain/helper/store tests: **PASS** |
| `go-test-race.log` | `CGO_ENABLED=1 go test -race ./...` failed to build `runtime/cgo` because `gcc` is not installed: **NOT VERIFIED** (not a test failure) |
| `static-check.log` | M0/M1 layout, static constraints/import allowlists, secret scan, provenance: **PASS** |
| `ci-windows.log` | `scripts/ci.ps1`: gofmt, vet, full tests, race attempt (NOT VERIFIED, no gcc), short fuzz runs (`FuzzDecodeManifest`, `FuzzCompileNeverEscapesTypedModel`, `FuzzM10DomainAndEmailValidators`), static/secret/provenance, build, M0 acceptance: **CI: PASS** |
| `frontend-typecheck.log` | `npm run typecheck` (vue-tsc strict): **PASS** |
| `frontend-lint.log` | `npm run lint` (ESLint, zero warnings, `vue/no-v-html`): **PASS** |
| `frontend-unit.log` | `npm test` (Vitest 5 files / 23 tests): **PASS** |
| `frontend-build.log` | `npm run build` (strict CSP external assets -> `internal/web/dist`): **PASS** |
| `playwright-e2e.log` | Playwright real embedded-server E2E: M10 certificates/firewall/ports/hopping flow + M9 CSP/auth/users/monitoring/mobile regression = **5 passed**; Axe WCAG A/AA no serious/critical violations; no page/console errors |
| `m10-linux-tests.log` | WSL Linux harness (`scripts/m10-linux-tests.ps1`): cross-compiled Linux test binaries; SQLite M10 migration/backup + full contracts; M10 API/app/clientconfig/embedded SPA; full M0–M10 API/app/server/CLI/backup/schedule/monitor/logging regression; PostgreSQL 16.2 M10 migration + full contract suite incl. `M10NetworkContracts` (`LINUX_TEST_RC=0`); isolated netns root firewall test; two-namespace real pinned Core hopping E2E: **M10 LINUX TESTS: PASS** |
| `core-hopping-e2e.log` | Standalone run of `research/m10-evidence/run_m10_core_hopping_e2e.sh` (real pinned Core server + client, Helper `inet h2mp` redirect, hop interval wait, rollback): **PASS** |

Reproduce scripts:

- `implementation/scripts/m10-linux-tests.ps1` (cross-compile + WSL Linux/PostgreSQL/root/real-Core tests)
- `research/m10-evidence/run_m10_core_hopping_e2e.sh` (two network namespaces, pinned Core server in `m10srv`, official client in `m10cli`)
- `implementation/web/tests/e2e/m10-network.spec.ts` (real API browser flow + Axe)
- `implementation/scripts/ci.ps1` (Windows full CI)

## M10 test coverage summary

- **Domain/compiler:** certificate SAN/email/domain validation, firewall rule
  restrictions (no drop/raw nftables/owner other), hopping fixed/random
  semantics, deterministic `inet h2mp` compiler, unsafe rule rejection, fuzz
  `FuzzCompileNeverEscapesTypedModel`, `FuzzM10DomainAndEmailValidators`,
  `FuzzM10HoppingValidatorNeverPanics`.
- **Certificates/ACME:** import/generate/verify/assignment preview + cert-only
  revision preserving config hash, private-key redaction canaries, wrong
  key/PEM rejection, RBAC/tenant isolation; ACME HTTP-01 issuance + in-place
  renewal against a local RFC 8555 mock CA, renewal failure preserving old
  certificate/key/fingerprint and redacted errors; encrypted ACME account key
  verified at rest; DNS-01 absence/blocked scope documented; non-ACME renewal
  returns conflict.
- **Firewall:** typed rule CRUD, plan/compile, observe/apply/rollback operation
  state transitions, drift before/after apply, failed apply preserving last
  observation, rollback digest persistence, no drop/raw controls; Agent
  fake-helper task tests for observe/apply/rollback/port-check shapes and
  fail-closed malformed results; Helper compiler validation and root nftables
  test in isolated netns seeding unrelated IPv4/IPv6 filter/NAT tables and
  verifying byte-for-byte preservation + exact rollback + snapshot 0700/0600
  modes.
- **Ports:** reserve/auto-allocate/overlap conflict/release, tenant isolation,
  concurrency transactions, bounded Helper bind probe available/unavailable,
  failed probe remains `unknown`; port history.
- **Hopping:** profile validation/CRUD/preview/apply/disable/delete/rollback,
  base-port exclusion, allocation/firewall orchestration, operation state
  transitions, snapshot tracking; client renderer tests for URI/Clash/sing-box/
  JSON fixed/random + invalid range/interval/no insecure; real pinned Core
  client/server E2E through Helper redirect with post-hop continuity.
- **Persistence:** forward-only `0009_m10_network` SQLite/PostgreSQL upgrade
  v8→v9, table/column presence, rerun no-op, SQLite `VACUUM INTO` backup/restore
  with `integrity_check=ok`; shared `M10NetworkContracts` on SQLite and
  PostgreSQL 16.2.
- **API/OpenAPI:** route parity, OpenAPI 3.1 version `1.0.0-m10`, documented
  M10 request schemas resolving to component refs, write-only `key_pem`, no
  secret/ciphertext schema fields, RBAC forbidden writes, cross-tenant 404 IDOR
  checks, CSRF/confirmation requirements, idempotency headers.
- **Frontend:** Vue typecheck/lint/Vitest/build; Playwright real-server M10
  flow (generate/verify certificate, create/delete managed firewall rule and
  compiled plan, allocate/check/release port, create/preview hopping profile),
  CSP/console hygiene and Axe WCAG A/AA; M9 E2E regression preserved.

## Notable defects found and fixed during M10 verification

- Firewall rule `family` validation originally accepted `dual` while the
  compiler/service only emitted single-family semantics; restricted to
  `ipv4|ipv6` consistently in domain/API/UI/tests.
- Operation target-type allowlist needed explicit closed network target types
  (`network`, `network_observe`, `network_probe`) for M10 tasks.
- Drift detection did not flag a present observed `inet h2mp` table when all
  desired rules were removed; fixed to compare observed table presence with
  desired chains and digest presence.
- Helper rollback originally returned only `restored/present`, leaving the
  observed digest stale; it now captures/returns the restored table SHA-256,
  Agent validates it, and the app persists it.
- `net` import in `internal/domain` violated M0 static constraints; replaced
  with `net/netip` and updated the explicit allowlist.
- Fuzz testing (`FuzzM10DomainAndEmailValidators`) exposed an over-strict test
  assertion that treated validator-trimmed surrounding whitespace as an
  accepted forbidden character; the fuzz invariant now checks the trimmed value
  (production validator behavior unchanged: trims input, then rejects embedded
  forbidden characters).
- Real Core hopping E2E initially failed only on the final rollback RPC because
  the test's persistent helper connection idle-timed out (3 s test timeout)
  during the intentional 5 s hop wait; test helper timeout raised to 30 s for
  that E2E. No production helper change was needed.

## NOT VERIFIED / skipped / limitations

- **`go test -race ./...`: NOT VERIFIED** — no GCC/C compiler in the validation
  environment (`cgo: C compiler "gcc" not found`). Attempted and logged.
- **Real public ACME staging/production issuance: NOT VERIFIED** — no public
  domain/port-80 exposure and no production issuance during tests. HTTP-01
  issuance/renewal/failure is verified against a disposable local RFC 8555 mock
  CA using the real `golang.org/x/crypto/acme` client state machine.
- **DNS-01 provider automation: BLOCKED / PARTIAL** — pending G-B16/OQ-19; no
  provider SDK, credential design or fake UI controls. TLS-ALPN-01 not selected.
- **Panel TLS runtime/ACME: deferred M11 boundary** — server still uses startup
  `--tls-cert/--tls-key`; no fake panel certificate management.
- **Real Clash/Mihomo/sing-box client binaries: NOT VERIFIED** — renderer
  fixtures and pinned Core source semantics validated; official pinned Core
  client/server hopping was verified end-to-end, but third-party client
  binaries are not bundled.
- **M12 remote Agent/mTLS/multi-server/remote firewall/cert execution: not
  authorized/implemented**; standalone Mode A only, unsupported controls are not
  shown as functional.
- **Windows root firewall/network-namespace tests:** not applicable; Linux WSL2
  isolated netns evidence used. PostgreSQL tested under WSL2 PostgreSQL 16.2.
- **Cross-platform SQLite/PostgreSQL physical backup/PITR and live cutover:**
  remain M11/M12/M13 scope.
