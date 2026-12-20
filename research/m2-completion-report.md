# M2 Completion Report — Identity, API & Audit

- **Milestone:** M2 — Identity, API & Audit (authorized by user after M0/M1 acceptance).
- **Status:** **M2 COMPLETE** within authorized scope (2026-12-20). **M3 NOT STARTED — stopping here and awaiting explicit approval.**
- **Preflight:** `research/m2-preflight-report.md` (no material architecture conflict/ADR change required; additive implementation decisions recorded there and documented in `implementation/docs/identity-api.md`).
- **Product root:** `implementation/`; evidence: `research/m2-evidence/README.md` and logs in `research/m2-evidence/`.

## 1. Delivered scope

| Area | Implementation | Key tests |
|---|---|---|
| Admin identity & crypto | Argon2id PHC hashing (per-password salt, versioned params, rehash on param change, dummy verification), CSPRNG bootstrap one-time credential (expiry + forced change), generic login errors, lockout, password policy/change, CSPRNG tokens/API-key format, keyed-hash pepper + cursor key derivation | `internal/crypto/password_token_totp_test.go`, `internal/app/auth_test.go` |
| TOTP & recovery | 160-bit secret encrypted with envelope/AAD, provisioning URI, setup/enable/disable, ±1 step verification with monotonic replay counter, single-use hashed challenges with TTL + attempt limit, single-use hashed recovery codes | `internal/app/totp_test.go`, PostgreSQL `TestPostgresTOTPEnvelopeAndRewrapWithAppService` |
| Sessions / CSRF / cookies | Opaque DB sessions (keyed hash storage, idle + absolute expiry, rotation on password change, revocation on logout/disable/reset/role change), secure cookie flags, CSRF double-submit + session hash + Origin/Referer validation, login Origin rejection, forced-change guard | `internal/app/auth_test.go`, `internal/api/api_test.go`, `internal/api/api_flows_test.go` |
| RBAC & API keys | Static permission catalogue, deny-by-default, built-in Owner/Admin/Operator/Viewer/Auditor, custom role CRUD/immutability/binding checks, last-owner protection, current-state reload, tenant-scoped 404 isolation, hashed scoped API keys with subset creation, live scope intersection, expiry/rotation/revocation/ownership/listing | `internal/app/rbac_keys_test.go`, `internal/api/api_flows_test.go` |
| API foundation | `/api/v1` route registry + strict JSON decoding, RFC 9457 `problem+json`, body limit, `X-Request-Id`, security headers, request timeouts, per-IP login/TOTP rate limits, trusted-proxy CIDR allowlist with spoof rejection (G-B18), `Idempotency-Key` replay/conflict with one-time-secret exclusion, signed principal/tenant-bound cursor pagination, `If-Match` optimistic version check, embedded OpenAPI 3.1 skeleton with route-parity tests | `internal/api/internal_test.go`, `internal/api/api_test.go`, `internal/api/api_flows_test.go`, `internal/api/api_logs_test.go` |
| Audit | Transactional append/query/verify, appends sanitize/redact metadata, request metadata propagation, query filters + reverse `(ts,id)` keyset pagination + signed cursors, tamper detection, append-only backfill-safe migration, no-secret canaries in audit/logs/errors/responses | `internal/app/audit_test.go`, `internal/api/*_test.go`, SQLite/PG contract tests |
| Secret integration | TOTP secret encrypted/decrypted via envelope with tenant/record/field AAD; wrong AAD/old-master fail; `RewrapSecret` verified on SQLite and real PostgreSQL app-service flow | `internal/app/totp_test.go`, `internal/store/postgres/postgres_app_test.go` |
| Persistence | Forward migration `0005_m2_identity_audit` SQLite+PostgreSQL (admin bootstrap fields, `audit_events.chain_seq` + partial unique indexes, recovery codes, TOTP challenges); trigger drop/recreate around backfill so upgrades with existing audit rows work; repository extensions + shared SQLite/PG contract tests | `internal/store/storetest/contract_m2.go`, SQLite/PG migration backfill tests |
| Server | `h2mp-server` (`serve`, local-only `bootstrap`, `keygen`, `version`), SQLite auto-migration, master-key fail-closed startup, loopback HTTP default, refusal of non-loopback plain HTTP, TLS cert/key support + HSTS, timeouts + graceful SIGINT/SIGTERM shutdown, structured redacting request logs | `internal/server/server_test.go` |
| Docs/build | `docs/identity-api.md`, M2 addenda to persistence/development/provenance/threat-model/CI docs, G-B19 retention defaults in `internal/config/retention.go` + `/system/info`, build scripts build `h2mp-server`, constraint allowlist updated for approved modules/import scopes | `internal/testutil/repo_constraints_test.go`, `scripts/ci.ps1` |

**Scope discipline:** no M3+ functionality (servers/agents/instances/config apply, client users, authd/core integration, accounting/quota/subscriptions, frontend, certificates, firewall, backup/restore workflows, installer/systemd, operations jobs, multi-server/centralized deployment, MCP) was implemented. Existing M0/M1 code/history/ADRs were preserved; no Phase 1–5/PoC/repositories changes were made.

## 2. Important implementation decisions and fixes

- Login tenant ambiguity resolved additively: optional `tenant_slug` defaults to `default`; wrong/unknown tenant yields the same generic `unauthenticated` error.
- Trusted proxies disabled by default (G-B18); explicit CIDR allowlist selects the rightmost-untrusted `X-Forwarded-For` address; forwarded proto honored only from trusted peers.
- Audit hash formula remains M1-compatible (does not include `chain_seq`); verification orders by `chain_seq` and checks contiguous sequence + `prev_hash` + `event_hash`.
- Migration `0005` must backfill existing rows while M1 append-only triggers block UPDATE; the migration drops and recreates the exact M1 triggers in-transaction. Both engines have an upgrade test seeding pre-M2 audit rows and confirming post-upgrade verification + UPDATE/DELETE rejection.
- API key format was hardened during testing: prefix is 12-hex (`h2mp_<hex>_<secret>`) because URL-safe base64 could contain `_` and break delimiter parsing; secret is parsed as the remainder after the second `_`. Test repeats exposed and fixed this.
- Recovery-code normalization preserves hyphens (TOTP normalization strips hyphens only for numeric codes); repeated TOTP tests confirm no flakiness.
- Admin role-assignment changes revoke the affected administrator's existing sessions; privilege reduction takes effect immediately. Self/last-owner protections block disabling/deleting self or removing the last active Owner role.
- `If-Match` stale versions return `412 precondition_failed` via a distinct domain problem code so last-owner `409 conflict` is not conflated.
- One-time-secret responses (admin create/reset, API-key create/rotate, TOTP setup/enable) are never stored in the idempotency cache.
- Secrets are redacted at audit write time by key (`password`, `token`, `secret`, `api_key`, `authorization`, `cookie`, `one_time_password`, etc.) recursively plus M0 pattern redactor for embedded assignments/`Bearer` values.

## 3. Dependencies

- Added `golang.org/x/crypto` v0.62.0 (BSD-3-Clause), imported only as `golang.org/x/crypto/argon2` under `internal/crypto/` (no stdlib Argon2; required for admin passwords). `go mod tidy` records it as a direct requirement; `golang.org/x/sys` v0.51.0, `golang.org/x/sync` v0.25.0, `golang.org/x/text` v0.45.0 remain indirect and pinned in `go.sum`.
- No HTTP framework, Redis/broker, frontend, cgo, shell/exec, or extra infrastructure added. HTTP/API uses Go standard library. Dependency/import/layout allowlist (`TestM0StaticConstraints`) updated and passes.

## 4. Verification evidence (actual runs)

| Check | Command / log | Result |
|---|---|---|
| Formatting | `gofmt -l .` → `research/m2-evidence/gofmt.log` | **PASS** (empty) |
| Vet | `go vet ./...` → `go-vet.log` | **PASS** (exit 0) |
| Unit/integration (Windows) | `go test -count=1 ./...` → `go-test-windows.log` | **PASS** all packages. Note: PostgreSQL tests skip on Windows without `H2MP_TEST_POSTGRES_DSN`; SQLite POSIX-mode tests skip on Windows; both are executed and pass in Linux log below. |
| Linux SQLite + crypto (POSIX modes) | `run_m2_linux_tests.sh` in WSL via cross-compiled Linux test binaries → `linux-sqlite-crypto-postgres.log` | **PASS**, no skips; SQLite POSIX permissions/backfill/contracts + crypto master-key POSIX/Argon2id/TOTP/token vectors |
| PostgreSQL 16.2 (portable, temp cluster, WSL) | Same script/dsn → `linux-sqlite-crypto-postgres.log` | **PASS** (`LINUX_TEST_RC=0`): full shared M1+M2 contract suite (`M2IdentityAndAuditContracts`), migration lifecycle, lock contention, `TestPostgresM2MigrationBackfillsExistingAuditRows`, `TestPostgresTOTPEnvelopeAndRewrapWithAppService` |
| Full local CI gates + regressions | `./scripts/ci.ps1` → `ci-windows.log` | **CI: PASS**: gofmt, vet, tests, fuzz seed, static/constraint/secret/provenance, build `h2mp` + `h2mp-server` (Windows/Linux, `CGO_ENABLED=0 -trimpath`), placeholder manifest, M0 acceptance (AC1–AC8 including tampered manifest/deliberate failing test). M1 static/layout regressions pass. |
| Race detector | `go test -race ...` → `go-test-race.log`; WSL `command -v gcc` → `NO_GCC_IN_WSL` | **NOT VERIFIED** — Go race detector requires cgo/gcc; no C compiler on Windows host or WSL. Must run on a Linux CI runner with gcc. |
| Build artifacts | `scripts/build.ps1` (inside ci run) | `dist/h2mp.exe`, `dist/h2mp`, `dist/h2mp-server.exe`, `dist/h2mp-server` built; placeholder manifest generated/verified with ephemeral test key only |

**NOT VERIFIED / skipped items (not reported as PASS):**
- `go test -race ./...` — NOT VERIFIED locally (no gcc/cgo); see above.
- PostgreSQL package tests on Windows — skipped without DSN; verified separately on Linux/PostgreSQL 16.2 (log above).
- SQLite POSIX file-mode tests on Windows — skipped; verified on Linux (log above).
- PostgreSQL production packaging/TLS/PITR and non-owner least-privilege runtime role test — deferred (M12/M13 or production-profile validation; M1 role template unchanged).
- Backup/restore plaintext canary, retention purge-job deletion-boundary tests — deferred to M11 (backups/retention jobs not in M2).

## 5. Gate status update (exact IDs; M3+ gates not touched)

| Gate | M1 status | M2 status | Basis / remaining |
|---|---|---|---|
| G-B13 | PASS | **PASS** | M1 persistence design freeze remains; M2 migration 0005 follows same runner/parity/upgrade rules and dual-dialect tests pass. |
| G-B05 | PARTIAL | **PARTIAL** | Decision (ADR-015 mandatory chain) implemented; M2 audit tamper/UPDATE-DELETE rejection/no-secret tests pass both SQLite and PostgreSQL incl. chain_seq/backfill. Remaining: scheduled chain-verification job/alert (M11); PostgreSQL least-privilege non-owner runtime role test not executed locally. |
| G-B14 | PARTIAL | **PARTIAL** | M1 master-key custody/file mode/rewrap + M2 server missing-key fail-closed startup, bootstrap key failure, TOTP rewrap both engines, no key in logs/DB ciphertext verified. Remaining: installer/escrow automation + backup plaintext canary (M3/M11). |
| G-B18 | NOT STARTED | **PASS** | Trusted proxies disabled by default; explicit CIDR allowlist rightmost-untrusted resolution; spoof rejection + honored-proxy audit IP tests (`TestResolveClientIPTrustedProxyRules`, `TestTrustedProxyDefaultDisabledAndExplicitAllowlist`); documented in `docs/identity-api.md`. |
| G-B19 | NOT STARTED | **PARTIAL** | Retention defaults confirmed per preflight decision and exposed in `internal/config/retention.go` + `/api/v1/system/info` + docs (audit ≥365 d, security 730 d, raw usage 30 d, hourly 90 d, rollup 395 d, logs 30 d). Remaining: retention purge job/deletion-boundary tests deferred to M11 by decision. |
| G-C08 | PARTIAL | **PARTIAL** | Migration 0005 parity + M2 schema/constraints/repositories contract-tested on SQLite and PostgreSQL 16.2; migration fresh/upgrade/rerun/checksum/newer/failure and v4→v5 backfill pass both engines. Remaining from M1: complete repository contract breadth for M3+ feature tables. |
| G-C09 | PARTIAL | **PARTIAL** | Append-only triggers reject UPDATE/DELETE, forged row/sequence gap detected, tenant chain isolation and backfill preserve triggers on both engines. Remaining: verification job/alert and retention-purge exception audit (M11). |
| G-C12 | NOT STARTED | **PASS** | Envelope encryption integrated with real CP DB on SQLite (`TestTOTPSecretRewrapWithNewMasterKey`) and PostgreSQL (`TestPostgresTOTPEnvelopeAndRewrapWithAppService`): encrypted TOTP secret persisted, wrong AAD/old master fail, rewrap + login verified with new master, no plaintext in ciphertext/logs. Full backup dump canary remains covered by M11 backup work. |
| G-C15 | NOT STARTED | **PARTIAL** | M2 surface canary scans pass: audit metadata redaction, API response/error no-secret, structured logs `TestAPILogsNeverContainSecrets`, audit/logs/errors/one-time-secret exclusion. Remaining: task JSON/backups/exports/diagnostics surfaces do not exist until later milestones. |
| G-C16 | NOT STARTED | **PARTIAL** | M2 REST core auth/TOTP/session/CSRF/Origin/RBAC/API-key/rate-limit/lockout/tenant-404/audit matrix + OpenAPI parity pass. Remaining: CLI client surface (M8), SPA/browser E2E matrix (M9), step-up re-auth (not implemented in M2; documented deferred). |

M3+ gates (agent/server/instance/user/subscription/certificate/firewall/backup/update/frontend/centralization/MCP/installer) remain **NOT STARTED** and were not closed.

## 6. Limitations / deferred work (explicit)

- Step-up re-authentication for sensitive actions (security architecture §4.2) was **not** implemented in M2 and is recorded as deferred; M2 sensitive endpoints still require authentication, permission, CSRF/Origin, and current permissions.
- `__Host-` cookie prefix remains deferred (decision recorded in preflight; cookies use `h2mp_session`/`h2mp_csrf` with `HttpOnly`/`Secure`/`SameSite=Lax`/`Path=/`, host-only).
- Rate limiting and idempotency are process-local/SQLite-backed; shared multi-replica coordination is deferred with centralized deployment (M12). Expired idempotency records return `409 idempotency_conflict`; no cleanup job in M2.
- Forced TOTP enrollment policy, email/self-service password reset, and tenant-selection UX are not in M2 (forced password change + TOTP enrollment endpoints are implemented).
- Login/TOTP public endpoints allow missing `Origin`/`Referer` only for JSON requests (CSRF mitigated by strict JSON Content-Type and no cookie auth); cross-site Origin/Referer values are rejected. Session-authenticated mutations require Origin/Referer + CSRF.
- `h2mp-server` runs SQLite only in M2; PostgreSQL server wiring/deployment is later (M12); PostgreSQL adapter itself is validated in tests.
- Local-only bootstrap prints the one-time password to local stdout; remote/HTTP bootstrap is never exposed.
- PostgreSQL production role test with `internal/store/postgres/roles.sql` was not run locally (triggers verified as superuser/owner in test cluster).

## 7. Git history (preserved; no rewrite/deletion of M0/M1)

- M0 baseline `0548e7b`; M1 `153fffa`, `f6416f8`, `5c42522`, `3a8069f`.
- M2 logical commits:
  - `ad9dbbf` — M2: add Argon2id, token and TOTP cryptography primitives
  - `c568fed` — M2: add identity/audit schema migration and repository contracts
  - `c69a034` — M2: implement bootstrap, auth, RBAC, API-key, audit and idempotency services
  - `db5ad80` — M2: add /api/v1 middleware/handlers, OpenAPI skeleton and h2mp-server
  - `7316ea9` — M2: update constraints, build scripts and implementation documentation
  - `f6c67a4` — M2: add completion report, evidence and progress log (`research/m2-preflight-report.md`, `research/m2-evidence/*`, `research/progress.md`, this report).

## 8. Stop state

- **M2 COMPLETE.** No M3+ work started. Awaiting explicit user authorization for M3.
