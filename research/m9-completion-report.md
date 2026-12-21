# M9 Completion Report — Extended Professional Management Platform

Date: 2026-12-21. Status: **M9 COMPLETE within the owner-authorized expanded scope. M10–M13 NOT STARTED / NOT AUTHORIZED — stop and await explicit approval.**

## 1. Approved scope, preflight and implementation decisions

- The mandatory preflight was completed and written **before implementation** at `research/m9-preflight-report.md` (17 required sections plus implementation defaults/decisions and a **PROCEED** conclusion). It records the owner's explicit M9 scope expansion beyond the original "web frontend" plan to the full extended professional management platform, while preserving M0–M8 behavior/history/ADRs, pinned Core `v2.14.1` (`9e099131c474a699d2c310bab676d0d717c497f0`), privilege separation, accounting/quota/subscription semantics and tenant isolation. M10 cert/ACME/firewall/hopping, M12 remote Agent/multi-server and M13 final hardening remain unauthorized and unimplemented.
- Key recorded decisions implemented: Vue 3.5.48 + TypeScript 5.9.3 + Vite 7.3.8 + Pinia 3.0.4 + Vue Router 4.6.5 + vue-i18n 11.5.3 with an **in-repo accessible design system** (no third-party UI runtime) for strict CSP; embedded build via `internal/web`; Vitest + Playwright + axe; forward-only migration `0008_m9_platform` for both SQLite and PostgreSQL; groups are organizational only; delivery stats are hourly aggregates with no IP/UA/token; dashboard preferences/saved views are per administrator; local SQLite control-plane backup only (manual Argon2id recovery key never stored, scheduled HMAC master-derived key, isolated restore without live cutover); local-only non-root collector; deterministic allowlisted alert rules/evaluator and job kinds; approval workflow documented as F-01 extension point (not implemented); bounded redacted in-process log ring; built-in config templates (`http-auth`, `password-auth`); no arbitrary command/job execution, no arbitrary usage editing, no fake endpoints.

## 2. Implemented functionality

- **Dashboard & productivity:** customizable widget dashboard (real aggregates/time ranges/comparison, abortable manual refresh and failure backoff 5–600s), per-admin preferences, saved views for users/subscriptions/alerts, global permission-aware search, command palette, notification drawer/bell, responsive shell, breadcrumbs.
- **Advanced users:** organizational groups/members, internal notes with versioned edit/delete, merged user timeline, flattened user detail with credential metadata/subscription/quotas/usage/instances/operations/audit/sessions, group filter, bulk user preview/execute (enable/disable/delete/set_profile), CSV/JSON import preview/execute with one-time generated secrets, CSV/JSON export with allowlisted fields and CSV injection guard.
- **Subscriptions:** plan templates CRUD/duplicate/validate/apply, hourly delivery analytics from real delivery/audit counters, expiry forecast, bulk subscription preview/execute (rotate/revoke/set/clear expiry), authenticated QR preview; M8 public delivery/token semantics preserved.
- **Traffic analytics & reconciliation:** real accepted usage totals/rates/day-hour series/top users/instances/server comparison/heatmap, deterministic linear monthly forecast with estimate/assumptions, explainable anomaly buckets, per-quota forecast, reconciliation summary/open gaps/offline conflicts/checkpoints, existing export.
- **Monitoring:** bounded local non-root collector (Linux `/proc`/`statfs`; non-Linux reports unsupported explicitly), snapshot/names/query APIs, retention cleanup, Monitoring UI with explicit unsupported states.
- **Alerts:** deterministic rules for resource/traffic/quota/expiry/health/accounting/operations/security, evaluator with open-fingerprint dedupe + cooldown and no auto-punishment, durable alerts, read/dismiss/ack/silence/resolve, in-app notification center (external channels deferred F-02).
- **Operations:** allowlisted typed operation templates, scheduled jobs with 5-field cron/timezone validation, DB lease, bounded server runtime ticker, dry-run/run-now, bulk instance preview/execute, allowlisted kinds `alert_eval|quota_sweep|expiry_sweep|health_check|backup|retention`.
- **Backups/restore:** encrypted local SQLite control-plane archives (Argon2id + AES-256-GCM manual; master-derived automated), structural/full verify, restore preview, typed-confirmation isolated restore with SQLite integrity/schema checks and immutable restore history, retention cleanup.
- **Developer/security tools:** bounded redacted log viewer (no filesystem access), validated system settings, config templates, security overview, system info (version/build/deployment/database/schema/core versions/Go dependency summary/subsystem health), API explorer using live OpenAPI 3.1, roles/API keys/audit pages.
- **SPA embedding:** strict CSP header with no `unsafe-inline`, hashed immutable assets, no-store index, SPA history fallback, favicon, API/public/health pass-through preserving backend headers.

## 3. Changed files and components

- **Persistence/domain:** `implementation/internal/store/migrations/{sqlite,postgres}/0008_m9_platform.sql`, `internal/domain/platform_m9.go`, `internal/store/platform.go`, `internal/store/{sqlite,postgres}/platform.go`, `internal/store/sqlite/backup_verify.go`, extensions to store interfaces/accounting/pagination (`store.go`, `pagination.go`, `accounting.go`, per-dialect accounting/pagination), `storetest/contract_m9.go`, migration tests (`migrations_test.go`, sqlite/postgres M9 migration tests), updated migration/store tests.
- **Backend:** `implementation/internal/app/{platform,dashboard,plans,analytics,monitoring,alerts,jobs_m9,backup}.go`; `internal/app/{service,subscriptions,pagination_m8}.go`; `internal/schedule/{cron,cron_test}.go`; `internal/monitor/{monitor,collector_linux,collector_other,monitor_test}.go`; `internal/backup/{archive,archive_test}.go`; `internal/crypto/{backup_key,backup_key_test}.go`; `internal/logging/{buffer,buffer_test}.go`; `internal/api/{handlers_m9,handlers_m9_ops}.go` and updates to `routes.go`, `handler.go`, `handlers_users.go`, `handlers_subscriptions.go`, `handlers_system.go`, `api_test.go`, new `m9_platform_test.go`, `m9_security_test.go`; `internal/server/{server,cli}.go`; `internal/web/{embed,embed_test}.go`; constraint updates `internal/testutil/repo_constraints_test.go`; CLI schema expectation `internal/cli/m8_cli_test.go`; test fixture `implementation/scripts/e2e-server/main.go`; Linux harness `scripts/m9-linux-tests.ps1`.
- **Frontend:** `implementation/web/{package.json,package-lock.json,tsconfig.json,vite.config.ts,vitest.config.ts,eslint.config.js,playwright.config.ts,index.html,go.mod,public/favicon.svg,README.md}`; `src/{main.ts,App.vue,env.d.ts,router/index.ts,i18n/index.ts,styles/main.css}`; `src/api/{client,types}.ts`; `src/stores/{auth,ui,notifications}.ts`; `src/utils/{format,csv}.ts`; 13 UI components + `AppShell.vue`; 26 views (Login, Dashboard, Users, UserDetail, Groups, Subscriptions, SubscriptionDetail, Plans, Instances, InstanceDetail, Analytics, Reconciliation, Monitoring, Alerts, AlertRules, Operations, Jobs, Backups, Security, Roles, APIKeys, Audit, Logs, ApiExplorer, Settings); `tests/unit/*` (5 files) and `tests/e2e/m9-platform.spec.ts`; committed embedded build `implementation/internal/web/dist/**`.
- **Docs:** `implementation/docs/{api-m9,m9-platform-backend,m9-frontend,m9-design-system,m9-dashboard,m9-monitoring,m9-analytics,m9-alerts,m9-operations,m9-backup-restore}.md`; updates to `docs/{persistence,provenance-and-dependencies,development}.md` and `web/README.md`; `architecture/implementation/future-platform-capabilities.md`; updates to `architecture/implementation/{milestone-plan,gate-matrix}.md`; `implementation/.gitignore`; `research/progress.md`, preflight/completion/evidence files.

## 4. Architecture and data flow

- Browser (embedded Vue SPA) → same-origin `/api/v1` fetch with session cookie + CSRF header → existing API middleware (authn/CSRF/Origin/rate limit/idempotency/problem/audit) → tenant-scoped app services → store interfaces → SQLite/PostgreSQL adapters. Public `/sub/v1` flow is unchanged; M9 adds aggregate delivery counters only.
- `server.New` wraps the API handler with `web.New` (SPA + static assets + strict CSP); backend/protocol/health paths pass through untouched. `server.Serve` runs the existing M7 sweeps plus a bounded 15s M9 ticker for tenant automation seeding, monitoring tick and due scheduled jobs using DB leases.
- M9 settings live in `tenants.settings.m9`; per-admin preferences/saved views and all new resources are tenant scoped; backups/restores are server filesystem artifacts referenced by metadata rows; log viewer reads an in-process ring fed by structured logger + API request entries.
- No new third-party Go module or service infrastructure (no Redis/broker/queue) was introduced; no Core source/binary change.

## 5. API completion, OpenAPI and pagination details

- All M9 routes are additive under `/api/v1` and implement the gaps recorded in preflight (`docs/api-m9.md` has the endpoint table). Existing M8 endpoints unchanged; static routes precede parameterized routes; `group_id` filter added to users; admin QR route added alongside existing render.
- OpenAPI 3.1 version updated to `1.0.0-m9`, description/query params updated; `TestOpenAPISkeletonMatchesRegisteredRoutes` passes route/method/operationId/security/params parity; API explorer reads the live document.
- Existing signed cursor pagination for users/instances/operations/subscriptions preserved; M9 lists use bounded limits/allowlisted params and reject unknown query params; `If-Match` optimistic concurrency used for versioned resources; RFC 9457 problem responses and tenant 404 semantics preserved.
- `docs/api-m9.md` documents requests/behaviors/errors; `handlers_m9*.go` enforce query allowlists and validation consistently.

## 6. Design system, layout, accessibility and SPA embedding (G-B20)

- In-repo design system decision closes G-B20 with strict CSP compatibility: `docs/m9-design-system.md` records tokens, components, shell/navigation, interactions and accessibility baseline; `docs/m9-frontend.md` records architecture/security/build/tests.
- No third-party UI runtime, no `v-html`/`innerHTML`, no inline script/style, ESLint `vue/no-v-html` error, `assetsInlineLimit: 0`, `vue-tsc` strict typecheck, Vitest component tests (23 total tests) and Playwright Axe scans (no serious/critical violations on Dashboard/Users/Jobs).
- `internal/web/embed_test.go` verifies strict CSP (`script-src 'self'`, `style-src 'self'`, no `unsafe-inline`/`unsafe-eval`, frame-ancestors/base-uri/form-action/object-src), no-store index, immutable hashed assets, SPA fallback, 404 for unknown files, HEAD behavior, favicon MIME/cache and unchanged backend CSP on passthrough.

## 7. Dashboard, widgets, preferences and saved views

- `DashboardView.vue` implements the widget catalog (KPIs, traffic line chart, real resource metrics with explicit unsupported labels, active alerts, instance health, operations, audit, gaps, quota status, server health), time-range selector/custom range, comparison values, configuration modal for order/visibility/refresh, abortable refresh and exponential failure backoff (5–600s, capped 300s multiplier), stale/last-updated indication and permission-filtered rendering.
- Preferences validated/audited on server; saved views supported on users/subscriptions/alerts with per-admin tenant scope, default semantics, max count and column allowlist filtering.
- Tested by API (`TestM9DashboardPreferencesSearchGroupsNotesBulkImportExport`), Vitest utilities/components and Playwright login/dashboard/Axe/palette/drawer/navigation flows; `docs/m9-dashboard.md`.

## 8. Advanced user management

- Groups CRUD/members replace, organizational-only semantics (no authz effect); user filter by group; notes CRUD with versioned edit/delete; merged timeline; flattened detail DTO (defect found/fixed and asserted); bulk preview/execute; import dry-run/execute with one-time secrets; export field allowlist/CSV injection neutralization and rejection of secret field.
- UI: UsersView (filters, columns, saved views, bulk/import/export modals, one-time credential modal), UserDetailView tabs (overview/subscription/quota forecast/notes/timeline/sessions/audit and quota edit/credential rotate/status actions), GroupsView.
- API and Playwright coverage: user creation secret-once, search navigation, note + timeline + quota tab, group membership, bulk disable/confirm/enable confirm, export no-secret assertion.

## 9. Subscription plans, templates, analytics, bulk and forecast

- Plan CRUD/duplicate/validate/apply; applying replaces quotas, updates active subscription and returns flags, audited, no billing. Delivery stats wired into `DeliverSubscription`/`DeliverSubscriptionQR` and aggregated hourly; analytics includes success/denied/rotations/revocations derived from audit, active/expiring/expired counts, hourly series and format usage; forecast deterministic; bulk preview/execute rotates/revokes/sets/clears expiry with one-time secrets.
- UI: PlansView, SubscriptionsView (list + analytics tab + bulk modal + token-once modal), SubscriptionDetailView. Playwright covers subscription create → public uri/clash fetch → rotate invalidates old/new works → revoke invalidates → analytics hint; API tests verify plan lifecycle/quotas/analytics/forecast/bulk.

## 10. Traffic analytics, anomaly explanations, gaps/reconciliation and export

- `analytics.go` computes totals/rates/series/rankings/server comparison/heatmap, deterministic `linear_recent_average` forecast with `is_estimate:true`/assumptions, explainable anomaly buckets (ratio baseline/min bytes bounds), quota forecast with insufficient-data honesty, reconciliation counts/lists and gap resolve audit path; exports reuse M7 usage export.
- UI: AnalyticsView (range/granularity/filter/apply, KPI cards, line chart, bars/tables, heatmap, forecast/assumptions, anomalies, CSV/JSON export), ReconciliationView (gaps/conflicts/checkpoints, resolve modal with evidence). API test ingests real traffic and asserts totals/forecast/heatmap/quota forecast/invalid ratio 422/gap resolve; Playwright loads analytics range switch and reconciliation.

## 11. Local monitoring collector, metrics API and UI

- Non-root bounded `internal/monitor` with Linux `/proc`+statfs metrics (CPU delta needs prior sample) and explicit unsupported reporting elsewhere; `POST /monitoring/collect`, `GET /monitoring/snapshot`, `/metrics/names`, `/metrics/query` with allowlisted bounded queries; retention cleanup; runtime tick collection; MonitoringView KPIs/utilization/diagnostics/collect-now.
- Tests: monitor unit tests pass on Windows (unsupported/no fabrication/cancel) and Linux WSL (real CPU/memory/disk/load/uptime after delta); API tests pass on SQLite/Linux; Playwright clicks Collect now and checks status/unsupported. `docs/m9-monitoring.md`; remote metrics deferred F-04/M12.

## 12. Alert rules, evaluator and in-app notification center

- Rule CRUD/validation, deterministic evaluator categories/metrics, fingerprint dedupe + cooldown, no auto-punishment, durable alert lifecycle read/dismiss/ack/silence/resolve, unread count, default rule seeding, in-app polling drawer/bell; AlertsView and AlertRulesView.
- Tests: API creation/evaluation/list/unread/read/ack/silence/resolve/delete; Playwright creates rule via UI, evaluates, marks read/acknowledges via confirm dialog, checks drawer; store contracts on SQLite/PostgreSQL. External channels deferred F-02/G-B21 (no mock endpoints); `docs/m9-alerts.md`.

## 13. Security, RBAC, API-key and audit UI

- All new routes use existing authn/CSRF/Origin/API-key/permission middleware and service-layer permission checks; viewer write denials verified; tenant isolation verified across groups/notes/plans/rules/saved views/jobs/backups/search/dashboard/settings; cross-tenant reads/writes return 404; secret/recovery-key canaries absent from responses/logs/audit; audit metadata redacted.
- UI: SecurityView (auth health/failed logins/sensitive actions/API key status/security alerts/audit chain), RolesView, APIKeysView, AuditView; navigation filtered by permissions; API explorer executes with same session/CSRF and no auto-execution.
- M2/M8 role/API-key/audit/RBAC regression tests preserved and green on Windows/Linux/PostgreSQL.

## 14. Operation templates, scheduled jobs, bulk operations and approval extension point

- Allowlisted operation template CRUD (typed params, no arbitrary commands/URLs), instance bulk preview/execute, scheduled job CRUD with cron/timezone validation, bounded payload, dry-run and real run, DB lease status, server runtime ticker, default safe jobs, OperationsView/JobsView.
- API tests reject kind `shell`, invalid cron, invalid timezone; verify dry-run no side effect and real run status for `alert_eval` and `backup`; cron unit tests cover ranges/steps/weekday/timezone/invalid; Playwright loads Jobs page.
- Approval workflow: **not implemented**; documented clean extension point, API/backend/security/open decisions/acceptance criteria as F-01 in `architecture/implementation/future-platform-capabilities.md`. `docs/m9-operations.md` records semantics/limitations.

## 15. Encrypted control-plane backup, verify and isolated restore

- `internal/backup/archive.go` magic/manifest/AES-256-GCM; `internal/crypto/backup_key.go` Argon2id recovery derivation and master-derived automated key/fingerprints; `app/backup.go` create/list/get/delete/verify/preview/restore/history/scheduled/cleanup; UI BackupsView create/verify/preview/restore modals with write-only password inputs and typed confirmation.
- Local SQLite only; restore writes isolated server-managed workspace and verifies SQLite integrity/schema without overwriting live DB (`live_cutover:false`); archive tamper/wrong key/invalid magic tests; API tests manual + automated master-key path, wrong key returns verified false, recovery key never echoed/logged/in list/audit; Playwright verifies create/verify/preview/isolated restore without key in DOM. `docs/m9-backup-restore.md`; PostgreSQL/live cutover/node backup deferred F-03 (M11/M12).

## 16. Developer tools, settings, system info and future backlog

- Bounded redacted log ring (default 500, max 5000; token-bearing `/sub/v1/...` path redacted), API request log entries, LogsView; validated M9 system settings GET/PATCH (monitoring, retention, alert interval, backup retention/cron, dashboard refresh) with audit; built-in config templates; security overview; SystemInfo extended with build/deployment/database/schema/core versions/Go dependency summary/subsystem health; ApiExplorerView with live OpenAPI and authenticated request console; SettingsView.
- Future backlog doc created: `architecture/implementation/future-platform-capabilities.md` with F-01..F-14, each including description, user value, dependencies, target milestone, API surface, backend, security/risks, open decisions and acceptance criteria; recommended prioritization and explicit note that F-10 billing is out of scope unless product scope changes.

## 17. Persistence, migration, upgrade and backup/restore evidence

- Migration `0008_m9_platform` adds 10 tables (`admin_preferences`, `saved_views`, `user_groups`, `user_group_members`, `user_notes`, `subscription_plans`, `subscription_delivery_stats`, `alert_rules`, `alert_user_states`, `operation_templates`) with SQLite/PostgreSQL parity/checksum tests; reuses `monitoring_metrics`, `alerts`, `scheduled_jobs`, `backups`, `restore_operations`; M9 settings in `tenants.settings.m9`. `0001`–`0007` untouched.
- Shared contracts `M9PlatformContracts` pass on SQLite and real PostgreSQL 16.2 under WSL; M8→M9 upgrade passes on both; SQLite `TestSQLiteM9MigrationUpgradeAndBackupRestore` verifies v7→v8, rerun no-op, `VACUUM INTO` backup and fresh restore with schema v8 + integrity ok + M9 table presence. Full M2–M8 contract suites pass unchanged. `docs/persistence.md` M9 addendum records schema/index/tenant rules and limitations.

## 18. Security controls, CSP, secret handling and redaction

- Strict SPA CSP with no `unsafe-inline`/`unsafe-eval`; no inline script/style or `v-html`/`innerHTML`; cookie session + CSRF; no tokens in localStorage/sessionStorage/URL (verified by Playwright); one-time secrets cleared after modal close.
- Recovery keys and secrets write-only/redacted in API responses, logs, audit and exports; login/password/TOTP flows preserved; authd/privilege separation untouched; Core binary/SHA unchanged; no arbitrary shell/command/job execution; no arbitrary usage editing; security headers on SPA and API preserved separately; `TestM9RBACSecretHandlingAndRecoveryKeyRedaction`, tenant isolation tests, embedded SPA header/passthrough tests, and Playwright hygiene/Axe scans pass.
- Race detector remains **NOT VERIFIED** (no GCC/CGO); documented accepted limitations/risks unchanged from prior milestones plus M9 deferrals.

## 19. Tests executed and exact results

- **Windows Go:** `gofmt -l .` PASS; `go vet ./...` PASS; `go test -count=1 ./...` PASS all packages (includes new M9 tests + M0–M8 regressions); `scripts/static-check.ps1` PASS; `scripts/build.ps1` PASS; `scripts/ci.ps1` **CI: PASS** (`ci_exit=0`, race step NOT VERIFIED); race command `CGO_ENABLED=1 go test -race ./...` failed at `cgo: C compiler "gcc" not found` (NOT VERIFIED, no pass claimed).
- **Frontend:** `npm run typecheck` PASS; `npm run lint` PASS (zero warnings); `npm test` PASS **5 files / 23 tests**; `npm run build` PASS; `npx playwright test` PASS **4/4 tests in 19.4s** with Axe no serious/critical violations, CSP/cookies/storage/redaction assertions.
- **Linux WSL (`scripts/m9-linux-tests.ps1`):** exit 0, **M9 LINUX TESTS: PASS**, `LINUX_TEST_RC=0`: SQLite M9 migration + full contracts M2–M9; backup archive/cron/monitor real Linux metrics/logging/embedded SPA tests; full API test binary PASS; app/server/CLI/clientconfig PASS; PostgreSQL 16.2 M9 migration + full contracts (`M9PlatformContracts`, M2–M8) PASS.
- **Logs:** all commands/outputs archived under `research/m9-evidence/logs/` and indexed in `research/m9-evidence/README.md` (`gofmt.log`, `go-vet.log`, `go-test-windows.log`, `go-test-race.log`, `ci-windows.log`, `static-check.log`, `build.log`, `frontend-*`, `playwright-e2e*`, `m9-linux-tests.log`).

## 20. Tests not executed, skipped and reasons

- `go test -race ./...` not executed to completion (no GCC/CGO on Windows/WSL) — NOT VERIFIED.
- Approval workflow tests not written because feature is not implemented (optional M9 item; documented F-01 extension point).
- External notification delivery tests not written because channels are deferred (F-02/G-B21; in-app only; no mock endpoints).
- PostgreSQL live backup/cutover/DR drill not implemented/tested (M9 local SQLite backup only; F-03/M11/M12).
- Remote Agent/multi-server metrics not implemented/tested (F-04/F-06/M12); non-Linux collector verified only for explicit unsupported behavior, real metrics tested on Linux WSL.
- ACME/cert/firewall/hopping, final hardening/performance/disk-fill/DR drills, streaming/persistent logs/external observability, distributed job workers, billing, shared dashboards, RTL/locales, outbound webhooks, generated SDK/CLI parity for M9 features were not implemented (F-05..F-14; M10–M13 unauthorized).
- Manual screen-reader audit, mobile physical devices, browsers other than Chromium and independent QR decoding were not executed; automated Axe/Playwright Chromium evidence used.
- Windows PostgreSQL tests skip without DSN; real PostgreSQL 16.2 evidence is the WSL log.

## 21. Gate-by-gate status

- **G-B20 PASS:** in-repo accessible design system decision recorded; Vitest component tests; Playwright Axe scans without serious/critical violations; keyboard/mobile support; conservative modern evergreen/es2022 baseline; RTL/locales explicitly deferred (F-12).
- **G-C18 PASS:** strict CSP header/no unsafe-inline, no `v-html`/inline styles/scripts, cookie+CSRF, storage/URL token scans, XSS/redaction canaries, keyboard/a11y/mobile Playwright tests, embedded SPA served with pass-through preserved; evidence logs.
- **G-C16 PASS (strengthened):** existing M2/M8 RBAC/CSRF/API-key/rate-limit/audit tests preserved; M9 RBAC write denials, full cross-tenant isolation across new resources, secret/recovery-key redaction canaries; Windows/Linux/PostgreSQL suites pass.
- **G-C17 PASS / PARTIAL:** API/CLI/shared-renderer parity and fixtures remain green; browser UI now consumes the same APIs/renderer (create/public fetch/rotate/revoke E2E); OpenAPI-generated client/SDK generation not executed (F-14).
- **G-C15 PASS (M9 canaries) / full persisted-log canaries with F-08:** secret/recovery-key canaries absent from responses, logs, audit, exports, verify/list/restore; bounded redacted log ring. Future persistent/external logs need expanded canary coverage.
- **G-C19 PASS / PARTIAL:** local monitoring, alerts/evaluator/dedupe/silence, bounded logs, DB-leased scheduled jobs, retention cleanup and in-app notifications implemented/tested; disk-full stress, distributed workers, external channels and full durability evidence remain G-C19/M11/F-02/F-09.
- **G-B19 PASS defaults exposed + partial retention job:** retention defaults in system info; M9 cleanup job for metrics/backups; full storage sizing/disk-full validation remains G-D08/M11.
- **G-B21 DEFERRED:** external notification channels not implemented (F-02), no mock endpoints.
- **Backup/restore PASS local SQLite isolated restore / PARTIAL DR:** encryption/verify/preview/isolated workspace restore/integrity/schema/history pass; PostgreSQL/live cutover/node backup remains F-03/M11/M12.
- Prior M0–M8 gates preserved; no M10–M13 gate claimed.

## 22. Dependencies, provenance and license changes

- Go `go.mod`/`go.sum` **unchanged** from M8 (no new Go module); Core pin/hash unchanged.
- Frontend toolchain added in `implementation/web/package.json`/lockfile: runtime Vue 3.5.48, Pinia 3.0.4, Vue Router 4.6.5, vue-i18n 11.5.3 (MIT); dev/build TypeScript 5.9.3 (Apache-2.0), Vite 7.3.8 / plugin-vue 6.1.2 (MIT), vue-tsc (MIT), Vitest 4.1.12/jsdom/@vue/test-utils (MIT/permissive), ESLint 9 + plugins (MIT), Playwright 1.65.2 (Apache-2.0), `@axe-core/playwright` 4.10.2 / axe-core (MPL-2.0); test/build-only except four small runtime libs. No CDN/external runtime scripts; `docs/provenance-and-dependencies.md` updated with purpose/scope/lockfile/ignore policy. No GPL/unlicensed Phase 2 code copied; no third-party UI runtime shipped. `web/node_modules`, browser test artifacts ignored; built `internal/web/dist` committed for offline Go builds.

## 23. Git commits and evidence pointers

- Preflight: `research/m9-preflight-report.md`.
- Implementation commits:
  - `8c815ec` — `feat(m9): add 0008 platform migration, M9 domain and dual-dialect repositories`
  - `04c3e97` — `feat(m9): add platform services, APIs, monitoring, alerts, jobs, backups and security tests`
  - `3659ac1` — `feat(m9): add embedded Vue SPA, CSP asset server and browser test harness`
  - M9 docs/evidence/completion report/progress commit immediately following these (recorded in the repository log), plus final hash-record follow-up commit updating this hash list/progress.
- Prior M0–M8 history/ADRs preserved; untracked `research/m2-fast-verification-*` files untouched.
- Evidence: `research/m9-evidence/README.md` and `research/m9-evidence/logs/*`; deliverables listed in `research/progress.md` M9 sections. Local preview fixture URL during review: `http://127.0.0.1:18080`, login `owner` / `e2e-owner-passphrase-123`.

## 24. Scope confirmation, stop and review

- M9 is complete within the owner-authorized expanded scope; all required deliverables exist: preflight report, completion report (24 sections), evidence README/logs/scripts, progress update, API/OpenAPI/backend/frontend/design-system/dashboard/monitoring/analytics/alert/operations/backup/persistence/dependency docs, future-capabilities backlog, migration/tests/SQLite+PostgreSQL upgrade/backup evidence.
- Deferred capabilities are documented (not faked) with F-01..F-14 acceptance criteria in `architecture/implementation/future-platform-capabilities.md`.
- **M10 (ACME/certificates/firewall/port hopping), M11 (full backup/retention/DR), M12 (remote mTLS Agent/multi-server) and M13 (final hardening) are NOT STARTED and NOT authorized. Work stops here; await explicit M10 approval before any further milestone work.**
- Review checklist: verify live embedded SPA at the local fixture (or start `go run ./scripts/e2e-server`), review `research/m9-completion-report.md` and `research/m9-evidence/README.md`, inspect `docs/api-m9.md`/`architecture/implementation/future-platform-capabilities.md`, and accept or request changes before authorizing M10.