# M9 Evidence Index — Extended Professional Management Platform

- **Base:** M8 completion at `602c3d1`; M0–M8 history/ADRs preserved; untracked M2 fast-verification files left untouched.
- **Preflight:** `research/m9-preflight-report.md` (17 sections + implementation defaults/conclusion PROCEED; expanded M9 scope explicitly owner-authorized; mandatory preflight completed before implementation).
- **Completion report:** `research/m9-completion-report.md` (24 required sections).
- **Environment:** Windows Go `1.27.3` amd64; Node `26.13.0` / npm `11.20.0`; Chromium headless shell from `C:\Users\X\AppData\Local\ms-playwright`; WSL2 Ubuntu 24.04 for Linux SQLite/API/app/server/CLI/clientconfig, monitor, embedded SPA tests and real PostgreSQL 16.2 contract/migration tests; no GCC/CGO (race **NOT VERIFIED**).
- **Core provenance:** pinned official Hysteria `v2.14.1` commit `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size `25313440`; unchanged (no M9 code modifies Core binary/source/config semantics).
- **Local preview while reviewing:** detached test-only fixture `implementation/scripts/e2e-server` serves the embedded SPA at `http://127.0.0.1:18080` (login `owner` / `e2e-owner-passphrase-123`, tenant `default`). It uses temporary SQLite data and is not a production entrypoint. It is the same real server/API/SQLite fixture used by Playwright.

## Evidence files (`research/m9-evidence/logs/`)

| File | Command / source | Result |
|---|---|---|
| `gofmt.log` | `gofmt -l .` | PASS — no unformatted files (`exit=0`) |
| `go-vet.log` | `go vet ./...` | PASS — no output (`exit=0`) |
| `go-test-windows.log` | `go test -count=1 ./...` | PASS — all Go packages including M0–M8 regressions, M9 domain/store/API/app/backup/schedule/monitor/logging/crypto/web tests, SQLite migration/contract/backup tests |
| `go-test-race.log` | `CGO_ENABLED=1 go test -race -count=1 ./...` | **NOT VERIFIED** — `cgo: C compiler "gcc" not found`; no pass claimed |
| `ci-windows.log` | `implementation/scripts/ci.ps1` | **CI: PASS** (`ci_exit=0`): gofmt, vet, full Go tests, race attempt (NOT VERIFIED), fuzz seed, static/secret/provenance constraints, build, M0 acceptance |
| `static-check.log` | `implementation/scripts/static-check.ps1` | **STATIC: PASS** — required layout, static constraints, secret scan, provenance |
| `build.log` | `implementation/scripts/build.ps1` | **BUILD: PASS** — builds `h2mp`, `h2mp-server`, `h2mp-helper`, `h2mp-agent`, `h2mp-authd` and placeholder manifest artifacts |
| `frontend-typecheck.log` | `npm run typecheck` (`vue-tsc --noEmit`) | PASS — no type errors |
| `frontend-lint.log` | `npm run lint` (`eslint . --max-warnings=0`, `vue/no-v-html` error) | PASS — zero warnings/errors |
| `frontend-unit.log` | `npm test` (Vitest) | PASS — **5 test files, 23 tests passed** (format, CSV, API client, design-system components, auth store) |
| `frontend-build.log` | `npm run build` | PASS — typecheck + Vite production build emitted to `internal/web/dist` |
| `playwright-e2e.log` + `playwright-e2e-results.json` | `npx playwright test` against real `scripts/e2e-server` + embedded SPA + SQLite | PASS — **4/4 tests** (19.4s): (1) strict CSP/cookies/storage/keyboard palette/drawer/sidebar/Axe; (2) users/groups/notes/timeline/bulk/search/subscription create-public fetch-rotate-revoke/analytics tab + Axe; (3) monitoring/alerts/rule/backup create-verify-preview-isolated restore/settings/logs/analytics/reconciliation/security/audit/API explorer/jobs + Axe; (4) mobile navigation/unauthenticated redirect/API 401 |
| `m9-linux-tests.log` | `implementation/scripts/m9-linux-tests.ps1` | **M9 LINUX TESTS: PASS**, `m9_linux_exit=0`, `LINUX_TEST_RC=0`: Linux SQLite M9 migration + full contracts (`M2`–`M9`, including `M9PlatformContracts`), backup archive/cron/monitor real Linux metrics/logging/embedded SPA tests, full API test binary, app/server/CLI/clientconfig tests, real PostgreSQL 16.2 M9 migration + full contract suite (`TestPostgresM9MigrationUpgradeFromM8`, `TestPostgresContractSuite/M9PlatformContracts`), M2–M8 regressions |

## M9 test coverage summary

- **Domain/store/migrations:** forward-only `0008_m9_platform` (SQLite/PostgreSQL parity, 10 new tables + re-used existing monitoring_metrics/alerts/scheduled_jobs/backups/restore_operations; M9 settings in `tenants.settings.m9`); shared `M9PlatformContracts` covers preferences/saved views/groups/members/notes/plans/delivery stats/alert rules+alerts+user states/operation templates/metrics/backup/restore history/jobs/search/tenant scope; M8→M9 upgrade + SQLite `VACUUM INTO` backup/restore verification on SQLite and PostgreSQL; M0–M8 contract suites preserved.
- **Backend services/API:** dashboard aggregation/time ranges/permissions, dashboard preferences validation, saved-view CRUD/tenant scope, global search validation/scoping, groups/members, notes versioning, flattened user detail, timeline, bulk users preview/execute, import dry-run/execute, export field allowlist and CSV injection guard, plan CRUD/validate/duplicate/apply, subscription analytics/forecast/bulk, traffic analytics/rates/rankings/heatmap/forecast/anomalies, quota forecast, reconciliation/gap resolution, monitoring collect/snapshot/names/query, alert rules/evaluate/lifecycle, operation templates/bulk instances, scheduled job validation/dry-run/run-lease/status, manual backup create/verify wrong+right key/preview/restore/history/delete, scheduled master-key backup verify/preview/restore without operator key, logs/settings/security/system-info/config-templates tools; RBAC write denials, tenant isolation across all new resources, cross-tenant 404s, recovery-key/secret redaction canaries in responses/logs/audit.
- **Frontend unit/component (Vitest):** byte/rate/number/percent/date/relative formatting and status tones; CSV parser/objects/download; API client URL/query/CSRF/204/problem/network/text/blob behavior; badge/table/pagination/line chart/modal focus-Escape/skeleton components; auth store permissions/login/TOTP/logout/errors.
- **Browser E2E (Playwright real server, SQLite, embedded SPA):** strict CSP header assertions and no inline script/style; HttpOnly session cookie + non-HttpOnly CSRF cookie; localStorage only sidebar preference/sessionStorage empty/URL no token; Ctrl+K palette filter/Escape; notification drawer refresh/Escape; Axe WCAG A/AA scans with zero serious/critical violations on Dashboard/Users/Jobs; user create one-time secret; global search navigation; note + timeline + quota tab; group creation/membership; bulk disable confirm/execute/verify + enable confirm; subscription create token-once + public `/sub/v1/{token}/uri|clash` fetch + rotate invalidates old token/new works + revoke invalidates + analytics tab; monitoring collect; alert rule create + evaluate + mark read/acknowledge confirm; encrypted backup create (recovery key not echoed) + verify + restore preview + typed `RESTORE <id>` isolated restore; settings save PATCH; logs bounded ring/redaction; analytics/reconciliation/security/audit/API explorer/jobs pages; mobile navigation; unauthenticated route redirect + API 401.
- **Regressions:** Windows `go test ./...` full suite; `scripts/ci.ps1` (gofmt/vet/full/fuzz/static/build/acceptance); Linux full API/app/server/CLI/clientconfig test binaries; SQLite and PostgreSQL full contract suites M2–M9; M8/M7 migration tests; frontend checks/build. Core binary/hash unchanged.

## Notable defects found and fixed during M9 verification

- `GET /users/{id}/detail` returned `user` nested as a `UserView` wrapper while the SPA expects a flat client user; flattened via `UserDetailUser` embedding and asserted in API tests.
- SPA mounted the authenticated shell for one frame on `/login` (causing unauthenticated polling); `main.ts` now awaits `router.isReady()`.
- Command palette did not close on Escape; global Escape handler now closes it.
- CSS template literal and AlertsView template literal artifacts fixed; `vue-tsc`/lint/Axe/Playwright verified.
- Playwright fixture needed seeded access profile + instance linked to profile (real server requires them for public subscription delivery).

## NOT VERIFIED / skipped / limitations

- `go test -race ./...` **NOT VERIFIED** (no GCC/CGO on Windows/WSL); no pass claimed.
- Approval workflow is not implemented (optional M9 item; documented extension point and acceptance criteria F-01 in `architecture/implementation/future-platform-capabilities.md`).
- External notification channels (email/Telegram/webhook/SMS) are not implemented (in-app only; F-02/G-B21 deferred; no mock endpoints).
- PostgreSQL/live cutover backup/PITR and node/Agent backups are not implemented; M9 restore is isolated workspace verification (`live_cutover:false`), not live DR (F-03, M11/M12).
- Remote Agent/multi-server metrics and mTLS enrollment/multi-server are not implemented (F-04/F-06, M12); local non-Linux host metrics are explicitly unsupported.
- ACME/certificate automation, firewall/nftables orchestration and port hopping are not implemented (F-05, M10 unauthorized).
- Final hardening/performance/disk-full durability/DR drills are not implemented (F-07, M13 unauthorized).
- Persistent/streaming logs and external observability sinks are not implemented; log viewer is a bounded redacted in-process ring (F-08).
- Distributed scheduler/workers/retry editor are not implemented; M9 jobs use bounded DB-leased runtime ticks (F-09).
- Billing, shared dashboards, RTL/additional locales, outbound event webhooks, generated SDKs/CLI parity for M9 features are deferred (F-10..F-14).
- Real third-party email/SMTP/Telegram/webhook delivery, independent QR decoder, mobile device browsers, screen reader manual audit, and real external SMTP/Webhook tests were not executed (no such M9 features; Axe + Chromium automation used).
- Windows PostgreSQL DB tests skip without DSN; real PostgreSQL 16.2 evidence is the Linux WSL log.

## Reproduce

```powershell
# Frontend
Set-Location implementation/web
npm ci
npm run typecheck; npm run lint; npm test; npm run build
npx playwright test

# Go/Windows
Set-Location ../..
gofmt -l .
go vet ./...
go test -count=1 ./...
powershell -NoProfile -ExecutionPolicy Bypass -File implementation\scripts\ci.ps1

# Linux + PostgreSQL 16.2 (WSL2)
powershell -NoProfile -ExecutionPolicy Bypass -File implementation\scripts\m9-linux-tests.ps1
```