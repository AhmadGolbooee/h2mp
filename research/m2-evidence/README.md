# M2 Evidence Index

Milestone: **M2 — Identity, API & Audit** (authorized 2026-12-20). All paths below are relative to `research/m2-evidence/` unless noted.

## Environment

- Windows host, PowerShell 5.1, Go 1.27.3 (`go.mod` declares `go 1.26.0`), workspace `D:\Project\hy`, product root `implementation/`.
- WSL2 Ubuntu 24.04 used only to run Linux test binaries against portable PostgreSQL 16.2 (test-only, temp cluster with trust auth on loopback).
- No C compiler (`gcc`) is available on the Windows host or in WSL; Go's race detector cannot run locally (see `go-test-race.log`).

## Logs and reproduction commands

| File | Command / source | Result |
|---|---|---|
| `gofmt.log` | `gofmt -l .` (in `implementation/`) | empty (clean) |
| `go-vet.log` | `go vet ./...` | exit 0 (empty output) |
| `go-test-windows.log` | `go test -count=1 ./...` (Windows) | **PASS** for all packages. Note: PostgreSQL package tests without `H2MP_TEST_POSTGRES_DSN` skip on Windows; authoritative PostgreSQL run is the Linux log below. SQLite POSIX-mode tests also skip on Windows and are run in the Linux log. |
| `linux-sqlite-crypto-postgres.log` | `run_m2_linux_tests.sh` via `wsl bash ...` using Linux `sqlite.test`, `crypto.test`, `postgres.test` cross-compiled with `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c` | **PASS**, `LINUX_TEST_RC=0`, no skips. Covers SQLite POSIX permissions + M2 contracts + v4→v5 audit backfill, crypto master-key POSIX permissions + Argon2id/TOTP/token vectors, PostgreSQL 16.2 full contract suite incl. `M2IdentityAndAuditContracts`, migration lifecycle, lock contention, M2 audit backfill, and `TestPostgresTOTPEnvelopeAndRewrapWithAppService`. |
| `run_m2_linux_tests.sh` | copy of the WSL runner script | reference/reproduction |
| `go-test-race.log` | `go test -race -count=1 ./internal/crypto ./internal/app ./internal/api ./internal/server` | **NOT VERIFIED**: Go race detector requires cgo/gcc; host has no C compiler (`CGO_ENABLED=1`/gcc unavailable; WSL reports `NO_GCC_IN_WSL`). |
| `ci-windows.log` | `./scripts/ci.ps1` in `implementation/` | **CI: PASS** (gofmt, vet, tests, fuzz seed, static/secret/provenance, build `h2mp` + `h2mp-server` Windows/Linux, placeholder manifest, M0 regressions/acceptance); race step explicitly recorded `NOT VERIFIED`. |

## Test inventory added in M2

- `internal/crypto/password_token_totp_test.go`: Argon2id encode/verify/params/tamper/malformed fail-closed; policy bounds; CSPRNG token/API-key shape; derived pepper/cursor key domain separation; RFC 6238 SHA-1 vectors; ±1 skew; monotonic replay rejection; provisioning URI.
- `internal/app/auth_test.go`: master-key-required constructor; bootstrap one-time credential/expiry/forced change; generic login errors; lockout/threshold/expiry/reset; session idle/absolute expiry/rotation/revoke/logout/hashed storage; profile update; cross-tenant isolation; role-change session revocation; CSRF verification.
- `internal/app/totp_test.go`: setup/enable/disable; encrypted secret + AAD binding; recovery codes hashed/single-use; TOTP challenge single-use/expiry/attempt exhaustion; monotonic replay; recovery-code login; rewrap with new master key and old-master failure.
- `internal/app/rbac_keys_test.go`: built-in role matrix, deny-by-default unknown permission, custom role CRUD/immutability/binding checks, immediate permission reload, last-owner protection, admin lifecycle/reset/version conflicts, API-key hashing/scope intersection/live shrinkage/rotation/expiry/revocation/ownership/tenant isolation.
- `internal/app/audit_test.go`: request metadata flow, filters, reverse keyset pagination, signed cursor tamper/principal binding/expiry, chain verification/tamper detection, metadata redaction/secret canary, transactional rollback.
- `internal/api/*_test.go`: cookies/flags/security headers/request IDs, strict JSON/problem+json (415/422/413/404/405), CSRF/Origin (incl. login), login rate limit, TOTP API flow, admin/role/API-key CRUD, `If-Match` 412, RBAC denials + audit, idempotency replay/conflict and one-time-secret exclusion, audit query API, trusted proxy default-disabled/honor allowlist, OpenAPI 3.1 route parity, log secret canary + JSON log validity, session-only endpoint enforcement.
- `internal/server/server_test.go`: master-key fail-closed, loopback default, non-loopback plain HTTP refusal, TLS pair requirement, local bootstrap, `Serve`/graceful shutdown, TLS serving/HSTS, CLI version/keygen/bootstrap/serve refusal.
- `internal/store/storetest/contract_m2.go`: M2 admin fields, recovery codes, role bindings/replacement/counts, challenges, API-key list/mark-used, audit `chain_seq`/filters/keyset queries; plus SQLite/PostgreSQL v4→v5 audit backfill tests and PostgreSQL app-service TOTP envelope/rewrap test.

## Gate evidence map

| Gate | Evidence | Status |
|---|---|---|
| G-B18 | `TestResolveClientIPTrustedProxyRules`, `TestRequestSchemeOnlyHonorsForwardedProtoFromTrustedProxy`, `TestTrustedProxyDefaultDisabledAndExplicitAllowlist` | **PASS** |
| G-B19 | `internal/config/retention.go`, `/api/v1/system/info` assertions, `docs/identity-api.md`, `docs/persistence.md` addendum | **PARTIAL** (defaults confirmed/documented/exposed; purge-job/deletion-boundary tests deferred to M11 by preflight decision) |
| G-B05 | Shared SQLite/PostgreSQL audit chain/append-only tests incl. M2 `chain_seq`, backfill, tamper, no-secret audit canary; trigger UPDATE/DELETE rejection both engines | **PARTIAL** (M2 audit/append-only/tamper/no-secret tests pass both engines; scheduled verification job deferred to M11; PostgreSQL non-owner least-privilege runtime role test not executed locally) |
| G-B14 | M1 Linux master-key file/dir mode tests + fail-closed loader; M2 `TestServerConfigValidationAndMasterKeyFailClosed`, `Bootstrap` missing-key fail-closed, rewrap tests, log canary | **PARTIAL** (M2 startup fail-closed/rewrap/log-canary pass; installer escrow automation/backup plaintext checks deferred to M3/M11) |
| G-C08 | Migration parity v5 both dialects; SQLite/PG migration fresh/upgrade/rerun/checksum/newer/rollback; M2 contract suite; PostgreSQL 16.2 PASS | **PARTIAL** (M2 migration 0005 + new repositories/constraints covered both engines; M3+ feature-table repository contract breadth remains open from M1) |
| G-C09 | SQLite/PG append-only UPDATE/DELETE rejection, forged-row/sequence detection, tenant chain isolation, backfill preserves triggers | **PARTIAL** (tamper/append-only tests pass both engines; verification job/alert and retention-purge exception audit deferred to M11) |
| G-C12 | SQLite `TestTOTPSetupEnableReplayRecoveryAndDisable`/`TestTOTPSecretRewrapWithNewMasterKey`; PostgreSQL `TestPostgresTOTPEnvelopeAndRewrapWithAppService`; wrong AAD/old-master rejection; DB ciphertext no-plaintext assertions | **PASS** (M2 encrypted TOTP secret persisted/rewrapped on both real SQLite and real PostgreSQL; full backup plaintext canary deferred with M11 backups) |
| G-C15 | `TestAPILogsNeverContainSecrets`, audit canary scans in app/API tests, response no-secret assertions, error/problem no-secret checks | **PARTIAL** (M2 API/log/audit/error/response surface canary PASS; tasks/backups/exports/diagnostics do not exist until later milestones) |
| G-C16 | Auth/TOTP/session/CSRF/RBAC/API-key/rate-limit/tenant/audit tests above; OpenAPI parity | **PARTIAL** (M2 REST core suite PASS; CLI surface, SPA/browser matrix, step-up re-auth not implemented in M2) |

Not started / not closed: all M3+ feature gates (agent/server/instance/user/subscription/certificate/firewall/backup/update/frontend/MCP/centralized deployment) remain **NOT STARTED** and untouched.
