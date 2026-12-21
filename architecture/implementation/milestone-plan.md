# Phase 5 — WP5: Implementation Milestone Plan

- **Status:** COMPLETE (2026-12-19). Planning only; no code, no calendar estimates.
- **Supersedes delivery sequencing only:** Phase 3 `implementation-roadmap.md` M0–M12 is refined into concrete gates below. Architecture decisions unchanged; Phase 3 acceptance criteria remain the definition of feature-level "done".
- **Milestone model:** M0–M13 (plus optional unscheduled post-MCPR backlog). Each milestone must end in a meaningful working state with executed evidence. A milestone is not complete because interfaces/mocks exist.
- **Gates:** `G-Bxx` (component development), `G-Cxx` (integration), `G-Dxx` (release), `G-Exx` (accepted risk) from `gate-matrix.md`.
- **Personal-use scope:** public-distribution/trademark/legal clearance is not a gate (`G-E01`); dependency/licence inventory/SBOM is recorded for traceability (`G-D04`).

## M0 — Foundation and engineering skeleton (FIRST IMPLEMENTATION MILESTONE)

- **Objective:** establish a clean, testable, secure foundation and engineering conventions without implementing product behavior.
- **Scope / components:** C01 project structure/Go module; skeleton interfaces for C02/C03; `internal/version`, `internal/logging`, `internal/config`, `internal/release` placeholder manifest sign/verify; test structure; CI/build skeleton; no DB driver/business schema, no API/helper/Agent/authd/core/frontend.
- **Prerequisites:** Phase 5 approval; `G-E01` recorded; no Category A blocker; developer tooling Go 1.26+ (pinned 1.27.x) and `git`.
- **Implementation tasks:** create module layout (`cmd/`, `internal/`, `migrations/`, `web/`, `deploy/`, `docs/`, `scripts/`); placeholder `h2mp version --json`; config precedence contract (flags > env > file) with no secrets; `slog` JSON logger/redaction helper interface; Ed25519 placeholder release manifest sign/verify test utility; build script/Makefile and CI template (lint/vet/test/race/static/secret scan, manifest verify); threat model/ADR pointer; dependency policy/provenance note; `.gitignore`/editorconfig; no production deps.
- **Required tests:** placeholder version/JSON output; config precedence/redaction unit tests; manifest verify valid/tampered/wrong key/unsigned tests; `go test ./...`, `go vet ./...`, `gofmt`; race-enabled skeleton tests; deterministic/`-trimpath` static build; CI gates fail deliberately broken test.
- **Security requirements:** no secrets/keys in repo; no Phase 2 copied code; placeholder signing key generated only inside tests (ephemeral, not production key); no network/listeners; no host mutation; no `curl|bash`.
- **Dependencies:** none. **Gates:** none blocking; supports G-B04/G-D10 scaffolding.
- **Acceptance criteria:** clean build produces `h2mp` placeholder binary with embedded version/commit/date; manifest verify test passes; CI command set runs locally; repository layout documented; all skeleton tests pass; provenance scan clean.
- **Explicit exit conditions:** acceptance tests pass in a clean checkout; build/test/scan commands deterministic; owner/review accepts M0 spec (`first-milestone-specification.md`).
- **Known limitations:** no persistence, no API, no security features, no installer, no core; module path/repo hosting may be adjusted before M1 without affecting design.

## M1 — Shared domain model and persistence

- **Objective:** build the pure domain model, repository interfaces, full core schema and both database adapters behind contract tests.
- **Scope / components:** C02 shared domain; C03 repository/migrations/transaction/idempotency/cursor contracts; C04 SQLite adapter; C05 PostgreSQL adapter (contract tests; production packaging deferred to M12).
- **Prerequisites:** M0 complete; G-B13 persistence design freeze; G-B05 audit append/hash-chain decision; G-B14 master-key custody decision (for encrypted fields/crypto interfaces); WP7 evidence as baseline.
- **Implementation tasks:** domain types/UUIDv7/validators/state machines/error codes; migration runner with checksum/version/newer-schema rejection; full M1/M2 schema tables (installation, tenants, admins/sessions/roles/permissions/api_keys, audit, idempotency, ops/tasks/assignments, settings) plus skeleton tables/contracts for later modules; SQLite DSN/pragmas/triggers; PostgreSQL types/constraints/role SQL; repository implementations; transaction manager; cursor codec; clock/ID injection; migration tests.
- **Required tests:** WP7 matrix in Go on both engines; fresh/upgrade/failed-migration/checksum/newer-schema; constraint/partial unique/FK/tenant scope; transactional rollback; concurrent claim/lease/reclaim; busy timeout/lock timeout; audit UPDATE/DELETE rejection (triggers/roles); migration failure recovery.
- **Security requirements:** parameterized SQL; tenant-scoped repository signatures; no plaintext secrets; SQLite dir `0700`/file `0600`; PostgreSQL role separation prepared; audit append-only/hash-chain schema; no default DB password.
- **Dependencies:** M0; G-B05/G-B13/G-B14; G-C08 (partial), G-C09 (schema). **Exit gates:** G-B05, G-B13 closed; G-C08/G-C09 test foundations ready.
- **Acceptance criteria:** dual-dialect contract suite passes in CI; full M1 schema migrations applied on both; domain validation/state tests pass; no dialect leak outside store; accepted SQLite single-writer behavior tested; schema documented.
- **Explicit exit conditions:** both DB test suites green; no open schema/constraint defects; audit/tenant tests demonstrate isolation; owner/review accepts M1 evidence.
- **Known limitations:** PostgreSQL production packaging/TLS/role not finalized; feature tables for certificates/firewall/backup/monitoring added in their milestones per migration policy; no upper-scale benchmark yet.

## M2 — Identity, authentication, sessions, RBAC, audit and API framework

- **Objective:** make the Control Plane admin plane usable and secure at the HTTP/auth contract level using the M1 persistence layer.
- **Scope / components:** C22 auth/session/TOTP/RBAC/API keys/rate limiting/CSRF; C23 audit append/query/hash chain; C19 API conventions/middleware/OpenAPI skeleton; C06 CP skeleton (`h2mp-server` starts and serves `/api/v1` basic endpoints).
- **Prerequisites:** M1; G-B05, G-B18 (trusted proxy), G-B19 (retention defaults); ADR-006; Phase 4 security review gaps identified.
- **Implementation tasks:** Argon2id password hashing/verify; opaque DB sessions/cookie flags/rotation/revocation/idle+absolute expiry; CSRF+Origin; TOTP setup/verify replay counter/encrypted secret/recovery codes; login guard/rate limits/lockout; roles/permissions/RBAC service checks/tenant scope; API key format/keyed hash/scopes/rotate/revoke/last-used; bootstrap admin init (one-time TTY secret, no defaults); problem+json/request ID/body limits/pagination/If-Match/Idempotency-Key middleware; audit append/hash chain/query; OpenAPI skeleton; basic `/auth/*`, `/admins`, `/roles`, `/api-keys`, `/audit-events`, `/system/info`.
- **Required tests:** auth/session/RBAC/API-key/TOTP/rate-limit/CSRF/Origin matrix; cookie flags; cross-tenant 404; audit append/tamper/retention; idempotency replay/conflict; pagination/cursor tamper; no default credentials; no secret canary in logs/responses/audit; OpenAPI route validation; concurrent TOTP/session/API-key races.
- **Security requirements:** no JWT admin sessions, no Basic/Telegram/Mini App/query-string auth; generic errors; constant-time verify; session revoke-all on password change/disable; API key shown once/scopes ⊆ owner; step-up hook ready; no plaintext secrets at rest/logs/audit; trusted proxy default disabled.
- **Dependencies:** M1; G-B05/G-B18/G-B19; G-C16/G-C09 foundations. **Exit gates:** G-B05, G-B18, G-B19, G-C09 (audit), G-C16 core auth tests closed.
- **Acceptance criteria:** all admin auth/session/RBAC/audit acceptance tests in `acceptance-criteria.md` §2–§3 (applicable M1/M2 portion) pass; OpenAPI skeleton validates; no cross-tenant leakage; no secrets in logs; `h2mp-server` starts with SQLite and serves basic secured endpoints.
- **Explicit exit conditions:** security/auth test suite green; manual review of auth/session/CSRF code; M2 evidence recorded.
- **Known limitations:** no Agent/core/helper integration yet; no frontend; some P1 step-up/UI flows completed later; PostgreSQL runtime integration waits for M12 (contract tests run in M1).

## M3 — Privileged helper, systemd integration and host operations

- **Objective:** implement the root privilege boundary and prove real Linux host operations (file modes, systemd, nftables) on a VM.
- **Scope / components:** C10 helper (Go); C24 service users/directories/systemd unit templates/installer helper slice; nftables engine (C17 helper side); VM test harness (VM provision/check scripts, root runner).
- **Prerequisites:** M0/M1 protocol/domain interfaces; G-B17 packaging/distro matrix; G-B14 key/dir locations; Phase 4 WP4 PoC evidence; root VM available.
- **Implementation tasks:** Go framed strict JSON RPC (UTF-8/size/depth/duplicate key rejection, closed codes); `SO_PEERCRED`; allowlisted file ops with `openat2`/dir-fd/symlink rejection/atomic write/digest check/fixed modes/owner; allowlisted systemd unit lifecycle (absolute argv, timeout, no shell); nftables `inet h2mp` snapshot/plan/apply/rollback with atomic `nft -f` and unrelated-rule preservation (IPv4+IPv6); diagnostics read bounded; rate/time limits; unit files/hardening; socket/parent dirs; installer user/dir slice; VM harness.
- **Required tests:** Go fuzz/negative schema matrix; cross-UID peercred allow/deny; symlink/TOCTOU/loose mode rejection; root VM systemctl start/stop/restart/reload/failure/timeout; nftables VM test seeding unrelated Docker/NAT rules v4/v6 + apply/rollback/uninstall exact preservation; systemd-analyze security; socket removed on stop; concurrency/race; no-shell static check.
- **Security requirements:** helper only root service; socket dir `0750`/socket restricted; no shell/arbitrary path/URL/command/unit; fixed absolute binaries; reject global chain flush/resolver changes; file modes `0600/0640/0700`; no secrets in errors/logs; fail closed.
- **Dependencies:** M0/M1; G-B17; G-C01/G-C02/G-C03/G-C04/G-C07. **Exit gates:** G-B17, G-C01, G-C02, G-C03, G-C04, G-C07 closed.
- **Acceptance criteria:** Go helper passes WP4 parity + root VM tests; unrelated firewall rules preserved IPv4+IPv6; systemd units hardened and allowlisted; real root modes/ownership verified; VM harness reproducible; no shell/arbitrary path.
- **Explicit exit conditions:** root VM evidence archived; fuzz/security review complete; M3 exit review signed.
- **Known limitations:** installer/update full pipeline not yet; authd/core units not yet operational; nftables VM uses chosen distro(s) until matrix G-D03; Windows dev host cannot validate modes.

## M4 — Local Agent runtime and operations engine

- **Objective:** implement the Mode A Agent runtime over a Unix socket, typed task execution via helper, and durable operations engine.
- **Scope / components:** C07 Agent skeleton/local runtime; C09 local Agent protocol adapter + CP operations engine/task state machine/leases/retries/step journal; C06 operations integration; C19 Agent-local adapter.
- **Prerequisites:** M1 tasks/audit schema; M2 auth/audit control plane; M3 helper Go + VM harness; G-B10 request-integrity contract (freeze DTOs for future remote reuse); G-B11/G-B12 can be decided alongside for protocol compatibility.
- **Implementation tasks:** Agent config/identity (Mode A local peercred identity); Unix socket server/client; operation task state machine (`queued→leased→dispatched→running→succeeded/failed/cancelled/rolling_back/rolled_back/failed_rollback`); lease claim/reclaim/per-target lock/retry classification/backoff/idempotency; typed task registry (closed enum/parameter schemas); assignment/result/ack dedupe; Agent step journal/desired-state cache; helper client; local audit buffer; result/error classes.
- **Required tests:** operations state machine/transitions/terminal immutability; concurrent claim/lease expiry/target lock; duplicate/conflicting ack; Agent crash before/after execute and restart re-ack without re-execution; unknown op/params; stale generation/deadline; helper unavailable fail-closed; Unix socket peercred; durability/restart; race detector.
- **Security requirements:** Agent unprivileged; Unix socket peercred; no arbitrary op/path/command; closed task schemas; secrets not in task JSON; bounded payloads/rate; CP never directly mutates host; audit every transition; idempotent result/usage.
- **Dependencies:** M1–M3; G-B10/G-B11/G-B12 (protocol contracts); G-C06/G-C07 partial. **Exit gates:** local Agent/ops tests; G-C06 contract scaffold.
- **Acceptance criteria:** CP enqueues typed task, local Agent fetches/executes via helper, persists result, survives crash/duplicate without re-execution; operation history/audit queryable; fake test task demonstrates typed dispatch (no product config yet).
- **Explicit exit conditions:** operations/Agent integration tests green; crash/idempotency tests pass; no host mutation bypasses helper; review accepts M4.
- **Known limitations:** no real core task yet; remote mTLS/identity not in this milestone; per-target serialization edge cases will be re-tested with real core tasks in M5.

## M5 — Official core integration and instance lifecycle

- **Objective:** manage official Hysteria 2 instances end-to-end through CP → local Agent → helper → systemd/core, with typed config validation and safe rollback.
- **Scope / components:** C12 core integration (core artifact pin/verify, typed config model/serializer, validation, revision/diff/apply/rollback, capability metadata, self-signed cert slice); C15 instances/server local record/status; C24 core systemd unit template; C07 Agent task handlers for config/lifecycle; C10 helper binary/file ops.
- **Prerequisites:** M3 helper/VM; M4 ops; G-B01 (validation mechanism), G-B02 (safety invariants), G-B03 (client TLS policy), G-B04 (core pin/artifact/version); WP2 official core evidence; G-C01/G-C04.
- **Implementation tasks:** official core pin/hash/version verification; core version catalog/capabilities; typed config model + validated pass-through + secret redaction; staged config write/startup validation/health gate/rollback; self-signed cert generation (SAN/bounded validity/key 0600/cert 0640/pin); per-instance systemd unit user `hysteria`; lifecycle operations; loopback stats bind + random non-empty secret; authd wiring placeholder; `--disable-update-check`/env; observed state/drift; core survives CP/Agent stop.
- **Required tests:** config fixtures; invalid config/startup failure rollback; atomic swap/modes/owner/symlink reject; cert SAN/pin/mode; artifact tamper/signature/hash; lifecycle start/stop/restart; core serve echo via official client; core survives CP/Agent stop; stats loopback/401/port scan; update-check disabled assertion; no root core process; mTLS/clientCA config; capability rejection for unknown fields.
- **Security requirements:** official core only; reject `tls.insecure: true`, `auth.http.insecure: true`, `auth.type: command`; `sniGuard: strict` default where supported; loopback stats/secret; no clear polling; explicit update-check disable; helper-only file/unit ops; secrets redacted/encrypted; no shell; config modes `0640`, keys `0600`.
- **Dependencies:** M3/M4; G-B01–G-B04; G-C01/G-C04. **Exit gates:** G-B01–G-B04, relevant G-C01/G-C04 closed; M5 VM evidence.
- **Acceptance criteria:** VM E2E: install/pin official core, create instance, apply valid config via CP/Agent/helper, connect official client payload echo, `/traffic` observed loopback; invalid config rejected with rollback; instance restarts/stops; core keeps serving with CP/Agent stopped; no managed `insecure`; tests pass.
- **Explicit exit conditions:** VM core evidence archived; config apply/rollback and permissions verified; review accepts M5.
- **Known limitations:** no dynamic users/authd callback yet (static or placeholder auth for core smoke); no ACME/panel TLS (self-signed only); no firewall/hopping; no accounting yet; one core version pinned (multi-version re-test later).

## M6 — Local authentication daemon, users and credentials

- **Objective:** implement separate `h2mp-authd` and client user/credential/policy management with live core callback and offline snapshot decisions.
- **Scope / components:** C11 authd (separate unit, loopback HTTPS listener, callback decoder, decision engine, signed snapshot cache, CP decision channel); C14 client users/credentials/access profiles/auth policies (no quota sweeps yet); C12 core auth config wiring; C07 Agent authd coordination; C24 authd unit.
- **Prerequisites:** M2 crypto/audit/auth; M5 core config; G-B06 (cache verifier/snapshot), G-B07 (loopback HTTPS strategy), G-B08 (cardinality), G-B09 (offline policy risk acceptance); G-C05.
- **Implementation tasks:** `cmd/h2mp-authd`; per-instance loopback HTTPS listener cert/secret (or accepted fallback); callback `{addr,auth,tx}` handling; user resolution from `auth`; Argon2id/offline verifier; status/expiry/quota policy decisions; signed snapshot builder/verifier/cache `0600`; CP live decision channel via local socket/Agent; clock skew/monotonic guard; rate limit per connection+user; auth decision audit; user CRUD/credential generate/rotate (CSPRNG, shown once, encrypted lookup); access profiles/auth policies; policy snapshot on change; core config `auth.http` wiring; separate systemd unit.
- **Required tests:** auth matrix (valid/bad/disabled/expired/unknown/credential-version); snapshot tamper/wrong key/instance/version rollback/replay; TTL expiry fail-closed new sessions/existing continues; clock skew ahead/behind/monotonic cap; no snapshot deny; refresh; cache perms `0600`; core→authd HTTPS E2E (`insecure:false`); wrong secret/CA fails; rate limits; no raw password cache/logs; user CRUD/secret display once; audit no secrets.
- **Security requirements:** authd unprivileged loopback only; verified TLS `insecure:false` or explicit accepted fallback; per-instance secret; constant-time/offline verifier; fail closed; signed snapshot; no default credentials; no command auth; credentials CSPRNG/encrypted/write-only; no secrets logs/audit; rate limiting based on real peer/user.
- **Dependencies:** M2/M5; G-B06/G-B07/G-B08/G-B09; G-C05. **Exit gates:** G-B06–G-B09, G-C05 closed; M6 evidence.
- **Acceptance criteria:** official core authenticates against authd via loopback HTTPS (or accepted fallback) for valid users and denies invalid/disabled/expired/unknown; authd runs independently of Agent/CP restart; signed snapshot cache works/fails closed; user/credential/policy API tests pass; no secret leaks.
- **Explicit exit conditions:** core↔authd E2E and offline tests green; permissions/snapshot tests archived; review accepts M6.
- **Known limitations:** quota usage accounting/sweeps not yet (static quota limits only); no kick/online session integration yet; no subscription rendering yet; TLS private-CA trust depends on distro test (G-B07).

## M7 — Traffic accounting, quotas, sessions and kick

- **Objective:** implement correct cumulative traffic accounting, durable WAL/dedupe, quotas, online sessions and enforced kick/disabled behavior.
- **Scope / components:** C13 accounting (Agent stats poller, WAL, CP ingest/dedupe/rollups, gaps/reset, quota sweeps); C14 quota enforcement; C15 sessions/kick/online view; C07 Agent stats poller; C06 jobs sweep; C19 usage/session/quotas APIs.
- **Prerequisites:** M5 core stats wiring; M6 authd/users; G-B02 (stats invariants), G-B09 (offline/quota policy), G-B24 (session/kick semantics); WP5/WP6 evidence.
- **Implementation tasks:** Agent loopback stats poller without `clear=true` at configured interval; per-user cumulative delta computation/reset detection; immutable event IDs/sequence/ULID; Agent WAL durable buffer/ack/retry/gap markers; CP ingest transactional dedupe/conflict/payload hash/buckets/rollups; quota periods/reset anchors/actions/threshold reservations; sweep jobs; `/online`/streams mapping per G-B24; kick via Agent `/kick` + durable auth denial on disable/delete/over-quota; usage query/export; quota/usage UI hooks later; auth decision audit/accounting link.
- **Required tests:** WP5/WP6 matrices in Go; real core restart reset; no `clear=true`; duplicate/conflict/concurrency; WAL delayed/out-of-order/replay/crash/gap/overflow; quota boundary/timezones/concurrent auth+quota; online/kick/disable/expire/over-quota within poll bound; kick not ban (new auth denied separately); stats loopback/secret/port scan; no exposed `/dump/streams`; quota conflict reconciliation offline→online; canary secrets.
- **Security requirements:** loopback stats/secret only; no `/dump/streams` public; no clear billing; reset/gaps never invent/subtract; credentials never in events/logs; quota/disable auth denial independent of one-shot kick; tenant scope; exports no secrets.
- **Dependencies:** M5/M6; G-B02/G-B09/G-B24; G-C10/G-C14. **Exit gates:** G-B24, G-C10, G-C14 closed; M7 evidence.
- **Acceptance criteria:** usage totals match core traffic across restart/duplicate/offline; reset/gaps recorded; quota actions enforce/deny; disabled/expired/over-quota auth denied and active streams kicked within bound; no double charge; tests pass on Mode A VM.
- **Explicit exit conditions:** real core accounting/quota/kick VM evidence archived; no secret leaks; review accepts M7.
- **Known limitations:** per-session kick granularity only if G-B24 verifies core mapping; otherwise user/auth-ID kick limitation documented; no centralized multi-node reconciliation yet (M12); no HWID (P2).

## M8 — Subscriptions, client configs and CLI/API completion (standalone)

- **Objective:** complete the standalone backend API and CLI, dynamic subscriptions/client configs, and administrative workflows before the web UI.
- **Scope / components:** C19 REST API P0/P1 endpoints (users/instances/servers local/subscriptions/sessions/operations/config certificates baseline? baseline self-signed already; API complete for implemented features); C20 CLI command groups; subscription module/format renderers; C12 client config generation; shared renderer for URI/Clash/Mihomo/sing-box; QR; OpenAPI 3.1 complete; server/instance API finalization; ACL/masquerade/advanced config API fields? core config fields in M5/M10.
- **Prerequisites:** M5–M7; G-B03 (client TLS policy), G-B23 (subscription format scope); G-C16 (authz middleware) / G-C17; API spec.
- **Implementation tasks:** complete `/api/v1` endpoints for P0/standalone P1 implemented features; RFC9457/pagination/If-Match/idempotency; subscription token CSPRNG hashed/rotate/expiry/status checks; public `/sub/v1/{token}` headers/ETag/no-store/no-referrer/rate limit; format renderers from same profile; QR; real-client parser fixtures in CI; config renderer no `insecure:1` default; CLI command tree (`init` placeholder docs, status/doctor, server, instance, config, user, subscription, cert, firewall, backup/update later, operation, audit, apikey, job/notify later) with JSON/table output/exit codes/confirmations; OpenAPI generation/diff.
- **Required tests:** API contract success/error families; authz endpoint×role×tenant; CSRF/Origin; idempotency; pagination/cursor; validation errors; subscription disabled/expired/rotated/header injection/rate limit/ETag/QR; client fixture parsers; CLI/API parity audit records; CLI secret output/argv checks; no `insecure=1` default; OpenAPI matches routes.
- **Security requirements:** secrets write-only/one-time; no tokens URL/localStorage/query; subscription token distinct from credential/high entropy; inactive user returns no config; headers sanitized; rate limiting/trusted proxy; CLI secret via TTY/env/fd not argv; no duplicate business logic; local init/bootstrap placeholder respects TTY-only.
- **Dependencies:** M5–M7; M2 API/auth; G-B03/G-B23; G-C17 partial. **Exit gates:** G-B03, G-B23, G-C17 (API/CLI) closed; M8 evidence.
- **Acceptance criteria:** standalone P0 workflows fully operable via API and CLI without manual file edits; subscriptions/client configs parse in fixture clients and deny inactive; CLI/UI? (UI M9) API parity; OpenAPI contract passes; no secret leaks.
- **Explicit exit conditions:** API/CLI/subscription test suite green; real-client fixtures pass; review accepts M8.
- **Known limitations:** no web UI yet; some P1 features (ACME/firewall/backup/update/jobs/notifications/monitoring) APIs completed in M10/M11; CLI commands for those added there.

## M9 - Extended Professional Management Platform (embedded SPA + management modules)

- **Objective:** deliver the embedded Vue 3 SPA plus the backend/API/DB/monitoring/analytics/alerts/operations/backup/developer modules required for professional management of standalone deployments, with browser security and accessibility validation.
- **Authorized scope expansion:** the owner explicitly expanded M9 before implementation. The complete scope, decisions and defaults are recorded in `research/m9-preflight-report.md` (17 sections + implementation defaults/conclusion PROCEED). M10–M13 remain unauthorized and deferred; deferred capabilities are catalogued in `architecture/implementation/future-platform-capabilities.md`.
- **Scope / components:** C21 frontend (Vue 3/TS/Vite/Pinia/Router/i18n, in-repo CSP-compatible design system per G-B20); embedded assets via `internal/web`; generated-from-route-table OpenAPI 3.1 per M8 pattern; Playwright/Vitest harness; M9 backend services and migration `0008_m9_platform` covering dashboard/preferences/saved views/search/notifications, groups/notes/timeline/bulk/import/export, subscription plans/analytics/forecast/bulk, traffic analytics/forecast/anomalies/reconciliation, local monitoring collector/metrics, alert rules/evaluator/in-app notification center, operation templates/scheduled jobs/bulk, encrypted SQLite control-plane backup/verify/isolated restore, log viewer/settings/config templates/security dashboard/system info; UI integration with C19/C22.
- **Prerequisites:** M8 API/OpenAPI frozen; M2 auth/session/CSRF; G-B20 (design-system/a11y/browser baseline decided in-repo); G-C16/G-C17 API/CLI parity; G-C18.
- **Implementation tasks:** app shell/login/session/CSRF handling; all M9 pages (dashboard, users/detail/groups, subscriptions/detail/plans, instances/detail, monitoring, analytics, reconciliation, operations, jobs, alerts/rules, backups, security/roles/API keys/audit, API explorer, logs, settings); API-error/loading/empty states; confirmations/danger previews; English i18n baseline; CSP-compatible build with no verifier/unsafe-inline; hashed immutable assets embedded with SPA fallback; Vitest unit/component + Playwright real-server E2E/Axe tests.
- **Required tests:** Vitest unit/component (format/CSV/client/components/auth store); Playwright critical flows (login/CSP/cookies/storage/keyboard/mobile + Axe; users/groups/notes/timeline/bulk/search/subscription create-public fetch-rotate-revoke; monitoring/alerts/backups/settings/logs/analytics/security/audit/API explorer/jobs); CSP header scan; no inline script/style; storage scan no tokens; XSS/redaction canaries; UI cannot bypass API authz; embedded build served; Go M9 API/app/store/crypto/backup/schedule/monitor/logging/web tests; real SQLite + PostgreSQL 16.2 migration/contracts.
- **Security requirements:** cookie+CSRF, no credentials/localStorage tokens, no `v-html`/`innerHTML` untrusted, escaped logs/config, CSP no unsafe-inline, no secret/recovery key in URLs/logs/audit/export, strict CSP header on SPA responses, TLS-only non-loopback panel (panel TLS/ACME remains M10), locked frontend dependencies and provenance recorded.
- **Dependencies:** M2/M8; G-B20; G-C16/G-C17/G-C18/G-C15; G-C19 partial (local observability/retention foundations). **Exit gates:** G-B20, G-C18 closed; M9 evidence.
- **Acceptance criteria:** all Mode A P0 workflows and the authorized M9 management modules operable in browser without manual file edits; Playwright/a11y/CSP/XSS/storage tests pass; `PANEL-05` acceptance criteria met; no API bypass; embedded SPA served by CP; M0–M8 regressions pass on SQLite/PostgreSQL/Linux; recovery keys write-only; M9 completion report has 24 sections and evidence archived.
- **Explicit exit conditions:** browser security/E2E evidence archived; review accepts M9. **Stop after M9 and await explicit M10 approval.**
- **Known limitations (deferred and documented in `future-platform-capabilities.md`):** approval workflow (F-01); external notification channels/email/Telegram/webhook (F-02, G-B21); PostgreSQL/live control-plane cutover/node backups (F-03); remote monitoring/multi-server (F-04); ACME/certificate automation, firewall/nftables orchestration, port hopping (F-05, M10); remote Agent mTLS/HA (F-06, M12); final hardening/performance/DR drills (F-07, M13); persistent/streaming logs and external observability (F-08); distributed job scheduler (F-09); billing (F-10, out of scope); shared dashboards (F-11); RTL/additional locales (F-12); outbound event webhooks (F-13); generated SDK/CLI parity for M9 features (F-14). No fake endpoints or mock-only M9 features exist.

## M10 — Certificates/ACME, network/firewall and port hopping

- **Objective:** deliver certificate lifecycle (self-signed already, ACME/domain/DNS provider/panel TLS) and safe H2MP-owned firewall/port operations.
- **Scope / components:** C16 certificates/domains/DNS providers/ACME worker/panel TLS; C17 firewall compiler/rule service/port allocations/hopping/masquerade; C10 helper nftables engine (from M3) integrated; C12 config fields for obfs/QUIC/congestion/masquerade/hopping; C24 panel TLS config/ACME dirs; C19/C20/C21 APIs/CLI/UI screens.
- **Prerequisites:** M3 helper/nftables VM; M5/M6/M8; G-B16 (ACME provider/creds), G-B17? no; G-C02 (firewall), G-C04; G-B03; ADR-008; OQ-19.
- **Implementation tasks:** domain/DNS provider secrets encrypted; ACME HTTP-01/DNS-01 worker pinned client/staging config; renewal job/alert old-cert retention; self-signed/panel TLS; cert deploy via helper/Agent fixed paths; DNS creds never core config; firewall model/validator/compiler to `inet h2mp`, snapshot/plan/apply/verify/rollback; port allocation uniqueness; port hopping server/client config; masquerade modes + SSRF/header validation; obfs/QUIC/congestion fields + capability gates; UI/CLI/API screens/commands.
- **Required tests:** ACME staging/mock issue/renew/failure; DNS token canary absent core config/env/logs; panel TLS scan/redirect/HSTS; self-signed modes/SAN/pin; nftables VM IPv4+IPv6 unrelated rule preservation/rollback/uninstall; helper rejects global flush; port overlap; hopping/masquerade client config validation; SSRF/private/DNS rebinding/redirect; header injection; no managed `insecure`; capability fixtures.
- **Security requirements:** DNS/proxy creds encrypted write-only; never in core config/env/systemd; fixed helper paths; dedicated table only/no resolver overwrite; no shell; key/cert modes; ACME failure preserves current cert; SSRF checks; rate limits; audit every change; no destructive host network changes.
- **Dependencies:** M3/M5/M8/M9; G-B16/G-C02/G-C04. **Exit gates:** G-B16, G-C02, G-C04 closed; M10 evidence.
- **Acceptance criteria:** self-signed + panel TLS + at least one real ACME flow (staging/mock) work; firewall plan/apply/rollback preserves unrelated rules IPv4+IPv6; port hopping config validates in client parser/fixtures; VLAN? no; no DNS token leak; API/CLI/UI parity.
- **Explicit exit conditions:** VM cert/firewall/hopping evidence archived; security tests pass; review accepts M10.
- **Known limitations:** initial DNS provider set limited per G-B16; ACME real provider depends credentials; domain verification; advanced P2 fields (Realm/ECH/Speedtest) deferred; nftables distro differences captured in G-D03.

## M11 — Observability, backup/recovery, verified updates and Mode A release

- **Objective:** complete standalone production features (monitoring/alerts/diagnostics, encrypted backup/restore, signed update/rollback, installer/upgrade/uninstall) and pass the Mode A release gate for personal production use.
- **Scope / components:** C23 audit completion/metrics/rollups/alerts/notifications/diagnostics/retention/jobs; C18 backup/recovery (CP + node scope, key custody/rotation, restore transactional); C24 signed installer/upgrade/uninstall/update engine/core artifacts/offline bundle/systemd hardening/posture; C20 backup/update CLI; C19/C21 UI screens.
- **Prerequisites:** M2/M3/M4/M5/M7/M8/M9/M10; G-B14/G-B15/G-B19/G-B21/G-B22; G-C11/G-C12/G-C13/G-C15/G-C19; G-B17; G-D01 prerequisites.
- **Implementation tasks:** metrics sampler/rollups/retention/query; alert rules/dedupe/silence/ack; minimal notification channel (in-app + webhook/email) SSRF protection/retries; redacted diagnostics bundle; audit retention/verification job; backup engine/manifest/encryption/Argon2id/recovery key/master-key rewrap/retention; restore preview/apply/pre-restore backup/health rollback; CLI/API/UI; signed update manifest verification/anti-downgrade/staged apply/health/rollback/single-node wave; installer/upgrade/uninstall/offline verified bundle; posture check; Mode A E2E; security scans.
- **Required tests:** audit hash-chain tamper both DBs, canary redaction across logs/audit/metrics/tasks/backups/exports/diagnostics; retention/disk-full; alert evaluation/dedupe/SSRF; backup WP8 matrix in Go + Linux modes + clean-host restore + wrong/missing key + rotation; update tamper/expired/downgrade/unsigned/rollback; installer VM fresh/upgrade/uninstall/reboot; systemd-analyze; port/TLS scan; Mode A full E2E install→instance→users/auth→accounting/quota→subscriptions→certs/firewall→backup/restore→update→recovery.
- **Security requirements:** all prior; backup keys separate/custody; signed artifacts; no plaintext secrets in logs/audit/diagnostics/backups/exports; installer modes/hardening; no remote scripts; update-check disabled; loopback-only internal listeners; step-up+permission for restore/update; audit every mutation; no open Critical/High without accepted risk.
- **Dependencies:** M2–M10; gates above. **Exit gates:** G-B14/G-B15/G-B19/G-B21/G-B22, G-C11–G-C13/G-C15/G-C19, G-D01 closed; M11 evidence.
- **Acceptance criteria:** all Mode A P0 + standalone P1 acceptance criteria pass; Mode A E2E scenario succeeds; backup/restore/DR drill and update rollback pass; fresh-install posture/port/TLS clean; security scans/regression pass; signed Mode A acceptance record.
- **Explicit exit conditions:** Mode A release candidate accepted for personal standalone use (`G-D01`); no blocker defects; evidence archive complete.
- **Known limitations:** not yet centralized Mode B; PostgreSQL production/scale not validated here; penetration test/scale/chaos full release validation continues in M13; some P1 central-only features remain M12.

## M12 — Centralized Agent transport, PostgreSQL profile and multi-server operations

- **Objective:** implement Mode B: outbound mTLS Agent enrollment/channel, PostgreSQL production profile, multi-server/tenant management and remote operations.
- **Scope / components:** C08 enrollment/identity; C09 remote mTLS HTTPS long-poll/heartbeat/result/usage/desired-state; C07 remote Agent mode; C05 PostgreSQL production adapter/packaging/TLS/role/backup; C06 multi-tenant server/agent management; C15 multi-server/instances/decommission; C18/C24 remote backup/update/installer Agent-only; C19/C20/C21 servers/agent UI/CLI.
- **Prerequisites:** M4 local Agent/ops; M7 accounting; M11 backup/update/installer; M2 identity/tenancy; G-B10/G-B11/G-B12; G-C06/G-C08/G-C14; PostgreSQL M1 contract; G-B17.
- **Implementation tasks:** Go Agent remote transport (outbound only, no inbound port); enrollment token/CSR/mTLS/rotation/revocation/overlap policy; request signature/replay store; heartbeat/long-poll/ack/result/usage/desired-state; signed assignments/desired state; Agent-only installer with pinned CA/token; PostgreSQL production adapter/role/TLS/backup/PITR; multi-tenant server management; server decommission/revocation; remote operations/updates/backup/restore waves; break-glass local recovery; UI/CLI screens.
- **Required tests:** WP3 Go matrix incl. rogue/wrong CA, replay/stale/tamper, cross-agent isolation, long-poll timeout/wakeup/fallback, duplicate/conflicting ack, crash re-ack, rotation overlap/revocation in-flight poll; NATed node enrollment; offline/reconnect accounting dedupe; stale generation rejection; Agent crash data plane survives; PostgreSQL production concurrency/tenant isolation/lock/backup/restore/crash; remote backup/update/restore; decommission revocation; no SSH/shared token/inbound port.
- **Security requirements:** mTLS per-agent identity, one-time token single-use/TTL, short certs, per-request revocation or bounded cache, signed requests/replay, no secrets in heartbeat, tenant isolation/cross-tenant 404, PostgreSQL least-privilege role/TLS/non-default password/private port, outbound-only Agent, no shared tokens, audit all actions, step-up restore.
- **Dependencies:** M4/M7/M11; G-B10–G-B12; G-C06/G-C08/G-C14. **Exit gates:** G-B10/G-B11/G-B12, G-C06, G-C08 full, G-C14 remote closed.
- **Acceptance criteria:** Mode B baseline: multi-server management, NATed Agent enrollment outbound-only, remote typed ops, remote accounting/offline reconciliation, remote backup/update/restore, tenant isolation, PostgreSQL production profile tests pass; PANEL-01/02 and central acceptance criteria pass.
- **Explicit exit conditions:** multi-node Mode B VM evidence archived; security/tenant/DB tests pass; review accepts M12.
- **Known limitations:** full MCPR/scale/chaos/pen-test/upgrade matrix remains M13; no active-active CP HA (G-E10); remote backup size/PITR runbook tested at M13.

## M13 — Hardening, release validation and MCPR (Mode A + Mode B)

- **Objective:** complete full product hardening, release validation, and MCPR acceptance for personal use in both modes.
- **Scope / components:** all components; security regression/pen-test prep; distro/systemd/arch matrix; upgrade/downgrade/migration matrix; backup/restore DR drill; performance/scale/chaos; disk-full/clock skew/network partition; posture/TLS/port scans; documentation/runbooks; SBOM/licence traceability; signed release ceremony; remediation of found issues.
- **Prerequisites:** M11 (Mode A release) and M12 (Mode B functional); all C/D gates.
- **Implementation tasks:** execute full test matrix and security remediation tests; independent security review/pen-test as feasible; scale/load/soak benchmarks against defined targets (G-D05); distro VM matrix (G-D03); upgrade/downgrade/DR drills (G-D07); disk-full/retention tests (G-D08); key custody/DR runbook (G-D09); release signing ceremony/offline bundle (G-D10); fresh-install posture/port/TLS scans (G-D11); docs/runbooks/known limitations (G-D12); SBOM/licence inventory (G-D04); final accessibility/browser tests; close/open accepted risks with owner sign-off.
- **Required tests:** all `acceptance-criteria.md` §1–§4 P0/P1 criteria across both modes; full `security-implementation-plan.md` regression matrix; chaos/offline/clock/disk-full; upgrade/downgrade/migration; clean-host restore; multi-node VM E2E; browser security; TLS/port scans; fuzz corpus; dependency/SBOM audit.
- **Security requirements:** no open Critical/High without documented accepted risk; signing keys protected; signed artifacts verified; no secrets in release artifacts/logs; personal-use scope recorded; no excluded features present (no multi-protocol/Telegram auth/SSH/reseller/slowudp/WireGuard/3proxy).
- **Dependencies:** M11/M12; G-D01–G-D12. **Exit gates:** G-D02–G-D12 closed; MCPR sign-off; final report.
- **Acceptance criteria:** MCPR gate checklist signed off; both modes pass end-to-end; all P0 + P1 features complete; security matrix evidence complete; upgrade/DR/scale/chaos evidence acceptable; documentation/runbooks complete; release artifacts signed/verifiable; no unaccepted Critical/High.
- **Explicit exit conditions:** owner accepts MCPR for personal use; release candidate artifacts + evidence archived; remaining P2/P3 explicitly backlogged.
- **Known limitations:** personal-use single active CP; no active-active HA; P2/P3 features deferred; legal/public-distribution review not done; scale targets valid only for documented benchmarked envelope.

## Post-MCPR backlog (not scheduled, optional)

P2/P3 features from `feature-priorities.md`: CORE-08 Realm, CORE-09 Mimic, CORE-13 ECH, CORE-14 Speed test, AUTH-05 full HWID/device binding, PANEL-07 portal, PANEL-13 Telegram notifications, PANEL-14 full notification catalogue, PANEL-17 locales/RTL, PANEL-18 import; OPS-05 Docker; HA/multi-replica CP; external SIEM/Prometheus export. Each requires separate design/security/licence-traceability review; no baseline dependency; no excluded multi-protocol/plugin runtime without approval.

## Milestone → gate summary

| Milestone | Primary gate closures | Release state |
|---|---|---|
| M0 | none (foundation) | Development skeleton builds/tests |
| M1 | G-B05, G-B13; G-C08/G-C09 foundations | Domain + dual DB contract |
| M2 | G-B18, G-B19, G-C09, G-C16 core | Secured admin API |
| M3 | G-B17, G-C01–G-C04, G-C07 | Root helper + VM-verified host ops |
| M4 | local Agent/ops; G-C06 scaffold | Mode A execution path |
| M5 | G-B01–G-B04; G-C01/G-C04 | Core instance lifecycle |
| M6 | G-B06–G-B09; G-C05 | Authd + user policy |
| M7 | G-B24; G-C10, G-C14 | Accounting/quota/sessions |
| M8 | G-B03, G-B23; G-C17 partial | Standalone API/CLI/subscriptions |
| M9 | G-B20; G-C18; G-C16 full | Embedded SPA |
| M10 | G-B16; G-C02; G-C04 | Certs/firewall/hopping |
| M11 | G-B14/15/19/21/22; G-C11–13/15/19; G-D01 | **Mode A usable** |
| M12 | G-B10–B12; G-C06; G-C08; G-C14 remote | Mode B functional |
| M13 | G-D02–D12 | **MCPR (personal use)** |
