# M2 Fast Verification & Security Review

- **Date:** 2026-12-20
- **Repository state verified:** `209d52b` (M2 complete; working tree previously clean).
- **Mode:** verification-only, evidence-based source inspection + targeted tests; no fixes applied.
- **Evidence directory:** `research/m2-fast-verification-evidence/` (see `README.md`).

## 1. Overall assessment

**FAILED** — one confirmed **High**-risk defect in API idempotency resource binding (F-1), reproduced at runtime. All executed existing test suites passed; no other Critical/High findings were identified in the reviewed M2 surface. Because a security-relevant data-integrity defect was confirmed, the verification stop condition was triggered and the defect is documented rather than fixed.

| Priority check | Conclusion |
|---|---|
| 1. Authentication, password hashing, session lifecycle, CSRF, Origin, TOTP replay | **VERIFIED** |
| 2. RBAC, deny-by-default, API-key scopes, tenant isolation | **VERIFIED WITH LIMITATIONS** |
| 3. Audit hash chain, append-only, migration 0005, tamper detection | **VERIFIED WITH LIMITATIONS** |
| 4. Master-key custody, envelope encryption, AAD, key rewrap | **VERIFIED WITH LIMITATIONS** |
| 5. API security: rate limiting, trusted proxies, request validation, idempotency, cursor binding | **FAILED** |
| 6. Secret leakage through logs, errors, audit events, API responses | **VERIFIED** |
| Race testing | **NOT VERIFIED** |

## 2. Six priority-check results

### 2.1 Authentication, password hashing, session lifecycle, CSRF, Origin, TOTP replay — VERIFIED

Inspected:
- `implementation/internal/crypto/password.go`: Argon2id PHC encoding (`m=65536,t=2,p=1`, 16-byte random salt, 32-byte key), parameter validation, constant-time compare, malformed/unsupported hashes fail closed, rehash detection on parameter change.
- `implementation/internal/crypto/totp.go`: 160-bit secret, RFC 6238 SHA-1 6-digit codes, ±1 step skew, constant-time comparison, strictly increasing counter (`counter <= lastCounter` rejected).
- `implementation/internal/app/auth.go`: generic `invalid credentials` for unknown tenant/user/wrong password/disabled/locked/expired bootstrap; dummy Argon2id verification for unknown user/tenant; lockout after threshold; bootstrap `must_change_password` + expiry; password change verifies current password, revokes other sessions, rotates session token + CSRF secret; TOTP setup/enable/disable, hashed single-use challenges with TTL/attempt limit, hashed single-use recovery codes; recovery-code normalization preserves hyphens; verified wrong/used challenge/recovery behavior.
- `implementation/internal/api/handler.go`, `handlers_auth.go`: secure cookies (`HttpOnly` on session, `Secure`, `SameSite=Lax`, `Path=/`, host-only), CSRF cookie readable, double-submit equality + session-stored hash verification, Origin/Referer validation; session mutations require Origin/Referer; public login rejects cross-site Origin/Referer and requires JSON content type; `must_change_password` guard limits endpoints; session-only endpoints reject API keys.
- Tests inspected/executed (PASS): `internal/crypto` (`TestPasswordArgon2id`, `TestPasswordPolicyAndMalformedHashes`, `TestTOTPAgainstRFC6238Vectors`, `TestTOTPSkewSecretAndFormatting`), `internal/app` (`TestNewRequiresMasterKeyAndBootstrapFirstLogin`, `TestLoginLockoutAndGenericErrors`, `TestBootstrapSecretExpires`, `TestSessionLifecycleIdleAbsoluteRevokeAndHashing`, `TestTOTPSetupEnableReplayRecoveryAndDisable`, `TestTOTPChallengeAttemptsExhausted`), `internal/api` (`TestLoginSetsSecureCookiesSecurityHeadersAndCookieFlags`, `TestCSRFOriginValidationAndProblemFormats`, `TestLoginRateLimitAndGenericErrorsViaHTTP`, `TestLoginCSRFOriginForPublicLogin`, `TestAPITOTPEnrollmentLoginSessionsAndAuditAPI`).

Limitations: `go test -race` not runnable locally (no gcc). No issue found in these controls.

### 2.2 RBAC, deny-by-default, API-key scopes, tenant isolation — VERIFIED WITH LIMITATIONS

Inspected:
- `implementation/internal/app/rbac.go`, `roles.go`, `admins.go`, `apikeys.go`: static permission catalogue; unknown permission always denied; built-in roles seeded; built-in roles immutable/undeletable; custom role CRUD checks bindings; `Authorize` reloads current DB permissions and API-key scope intersection each call; disabled/deleted admins rejected; cross-tenant lookups use tenant scope and return not found; last-owner protection via active role holders; role changes revoke target sessions; API keys store keyed hash only, scopes subset-checked at creation, expiry/revocation/rotation/ownership checks.
- Tests executed (PASS): `TestRBACBuiltinRolesCustomRolesAndDenyByDefault`, `TestLastOwnerProtectionAndAdminLifecycle`, `TestAPIKeysScopesIntersectionRotationExpiryAndOwnership`, `TestSecondTenantIsolationAtServiceLayer`, `TestAPIRBACAdminLifecycleAPIKeysAndIdempotency` (RBAC/admin/API-key assertions), OpenAPI route/security parity test.

Limitations / residual findings:
- **F-2 (Medium):** role-management/assignment does not restrict granting permissions or role bindings beyond the caller's own permissions. A custom role holding `role:write` can update its own role to add `admin:write` (policy reload then grants it immediately); a custom role holding `admin:write` can manage/reset Owner accounts and create an admin with the Owner role. Not reachable with shipped built-in roles alone (only Owner has `role:write`/`admin:write`), but it is a delegation/privilege-escalation risk if an Owner delegates those permissions to a custom role.
- Last-owner protection count/check and write are not explicitly serialized against concurrent role demotions in PostgreSQL (TOCTOU risk under simultaneous requests); not exercised by current tests.
- `authorization matrix` tests are strong at service/API level; no CLI/UI matrix exists in M2.

### 2.3 Audit hash chain, append-only, migration 0005, tamper detection — VERIFIED WITH LIMITATIONS

Inspected:
- `implementation/internal/domain/audit.go`: canonical length-prefixed hash over fields + `prev_hash`; M1-compatible (does not include `chain_seq`).
- `implementation/internal/store/sqlite/repositories.go` and `postgres/repositories.go`: `Append` computes `chain_seq = last + 1` and `prev_hash` in transaction; PostgreSQL takes `pg_advisory_xact_lock`; SQLite serializes via `BEGIN IMMEDIATE`; `VerifyChain` orders by `chain_seq`, checks contiguous sequence, `prev_hash`, and recomputed `event_hash`; `Query` uses parameterized tenant-scoped filters/keyset.
- `implementation/internal/store/migrations/{sqlite,postgres}/0005_m2_identity_audit.sql`: adds fields/tables, drops and recreates append-only triggers around `chain_seq` backfill, creates partial unique chain indexes. Tested upgrade from v4 with existing audit rows on both engines; post-upgrade chain verifies and UPDATE/DELETE are still rejected.
- `implementation/internal/app/service.go`: audit metadata sanitization/redaction before persistence; transaction-scoped append via `auditTx`.
- Tests executed (PASS): `internal/store/sqlite` and `internal/store/postgres` contract suites (Windows PG package tests skip without DSN; PostgreSQL and Linux POSIX evidence from M2 completion log reviewed), `internal/store/migrations`, `internal/app` `TestAuditQueryPaginationCursorBindingAndTamperDetection`, `TestAuditMetadataSanitizationAndTransactionalRollback`.

Limitations:
- Existing M2 Linux/PostgreSQL 16.2 evidence (`research/m2-evidence/linux-sqlite-crypto-postgres.log`) shows `M2IdentityAndAuditContracts`, SQLite/PostgreSQL backfill tests, and tamper/append-only tests PASS; this fast pass did not rerun the WSL PostgreSQL suite (reused existing evidence). Windows `internal/store/postgres` run skips DB tests without `H2MP_TEST_POSTGRES_DSN`.
- PostgreSQL non-owner least-privilege runtime role test (role template) was not executed locally; triggers are verified as test-owner.
- Scheduled chain verification job/alert and retention purge exception audit are not implemented (M11).

### 2.4 Master-key custody, envelope encryption, AAD, key rewrap — VERIFIED WITH LIMITATIONS

Inspected:
- `implementation/internal/crypto/masterkey.go`: 32-byte key, `0600`/`0700` POSIX mode enforcement, rejects missing/wrong-size/non-regular/loose-mode files, redacted formatting/JSON.
- `implementation/internal/crypto/envelope.go`: AES-256-GCM per-record DEK/nonce, versioned blob, DEK wrapped under master with AAD, payload AAD binding, fail-closed decrypt, rewrap preserves ciphertext and old master fails.
- `implementation/internal/app/service.go`, `auth.go`: `SecretAAD` binds tenant/record/field; TOTP secret encrypted/decrypted with AAD; `RewrapSecret`.
- `implementation/internal/server/server.go`, `cli.go`: master key must already exist; startup/bootstrap fail closed if missing/invalid; `keygen` refuses overwrite; non-loopback plain HTTP refused.
- Tests: `internal/crypto` envelope/master-key tests (PASS), `TestNewRequiresMasterKeyAndBootstrapFirstLogin`, `TestTOTPSetupEnableReplayRecoveryAndDisable`, `TestTOTPSecretRewrapWithNewMasterKey`, `TestServerConfigValidationAndMasterKeyFailClosed`, `internal/server` TLS/CLI tests (PASS). Existing M2 logs show Linux POSIX key-mode tests and PostgreSQL `TestPostgresTOTPEnvelopeAndRewrapWithAppService` PASS.

Limitations: installer/escrow automation and backup plaintext canary are outside M2 (M3/M11); rewrap does not include backup keys.

### 2.5 API security: rate limiting, trusted proxies, request validation, idempotency, cursor binding — FAILED

Verified portions:
- `implementation/internal/api/internal_test.go`: `TestResolveClientIPTrustedProxyRules` and `TestRequestSchemeOnlyHonorsForwardedProtoFromTrustedProxy` cover default-disabled XFF, untrusted peer ignored, trusted peer rightmost-untrusted, malformed fallback, IPv6; `TestTrustedProxyDefaultDisabledAndExplicitAllowlist` verifies audit IP behavior. PASS.
- `internal/api` tests verify body limit 1 MiB (`413`), strict JSON unknown/trailing fields (`422`), wrong content type (`415`), `404`/`405` problem+json, security headers, request IDs, login/TOTP rate limit with `Retry-After`, signed cursor tamper/principal binding/expiry, `If-Match` 412. PASS.
- Source inspection confirms cursor payload is HMAC-signed and bound to endpoint/principal/tenant/expiry; body limit applied before decode; request ID/audit metadata propagation.

**Confirmed defect F-1 (High) — idempotency scope omits path parameters and non-body request inputs:**
- `implementation/internal/api/handler.go:722-724`:
  - `endpointScope := rt.Method + " " + rt.Path` uses the route template (e.g. `DELETE /api/v1/roles/{id}`), not the concrete request path.
  - `requestHash := sha256(bodyFromContext(...))` hashes only the body; path params, query, and headers such as `If-Match` are not bound.
- Affected routes are registered `Idempotent: true, CacheResponse: true` in `internal/api/routes.go`: `PATCH/DELETE /admins/{id}`, `POST /admins/{id}/disable`, `PATCH/DELETE /roles/{id}`, `DELETE /api-keys/{id}`.
- Runtime probe (temporary gitignored harness under `implementation/dist/idem_probe`, removed after run; output in `research/m2-fast-verification-evidence/idempotency-scope-probe.log`):
  - Created two roles, deleted role1 with `Idempotency-Key: probe-shared-key` → `204`.
  - Deleted role2 with the same key → `204` with `Idempotent-Replayed: true`.
  - `GET role1` → `404`; `GET role2` → `200` (still exists).
- Impact: an authenticated caller that reuses an idempotency key across two different resource IDs on the same route template receives a replayed success response while the second mutation is never executed. This can silently leave a credential/admin active after a reported successful `DELETE`/disable or apply a stale response to another resource. Tenant and principal are included in the idempotency key, so cross-tenant/cross-principal replay was not observed; impact is still a High data-integrity/security-control defect.

### 2.6 Secret leakage through logs, errors, audit events, API responses — VERIFIED

Inspected:
- `implementation/internal/app/service.go`: recursive metadata sanitizer replaces sensitive keys with `[REDACTED]` and applies M0 pattern redactor; `auditTx`/`AppendAudit` call prepare/sanitize.
- `implementation/internal/logging/logging.go` and `internal/api/handler.go`: request logs contain method/path/status/request ID/resolved IP/duration only, no headers/body/query; logger redacts sensitive attributes/patterns; internal errors return generic `internal error` detail and log via redactor.
- Handlers/DTOs: explicit response DTOs omit `PasswordHash`, TOTP ciphertext/counter, session token/CSRF hashes, API-key hash; one-time secrets only in creation/reset responses; API keys/CSRF/session cookies not in audit.
- Tests executed (PASS): `TestAPILogsNeverContainSecrets`, `TestAPIRBACAdminLifecycleAPIKeysAndIdempotency` audit secret canary scan, `TestAPITOTPEnrollmentLoginSessionsAndAuditAPI` audit secret canary scan, `TestAuditMetadataSanitizationAndTransactionalRollback`, `TestCSRFOriginValidationAndProblemFormats` error-format checks, crypto/app no-secret assertions.

Limitations: canary coverage is M2 surfaces only; task JSON/backups/exports/diagnostics do not exist yet (G-C15 remains PARTIAL).

## 3. Seven gate statuses

| Gate | Current status | Requirement still remaining | Existing evidence | Can a short additional test close it? | Exact reason if PARTIAL |
|---|---|---|---|---|---|
| **G-B05** | **PARTIAL** | Audit append-only/hash-chain decision implemented SQLite+PostgreSQL; tamper tests; UPDATE/DELETE rejection; chain verification job; no-secret audit test; PG least-privilege enforcement | ADR-015 + `docs/persistence.md`; SQLite/PG triggers/role template; M2 `chain_seq`/backfill/tamper/no-secret tests; current targeted tests PASS; Linux PG log PASS | No — a short PG role-runtime test could close only the role-test gap; scheduled verification job/alert is M11 | Decision and M2 audit tests pass both engines, but chain verification job/alert and runtime least-privilege role test remain; not closing based on assumption |
| **G-B14** | **PARTIAL** | Master-key custody/escrow + location; startup wrong/missing key fail-closed; Linux modes; rotation/rewrap; no key in logs/DB/backups | M1 master-key mode/loader tests; M2 server missing-key fail-closed + keygen/bootstrap; envelope rewrap SQLite/PG tests; log canary | No — installer/escrow automation and backup plaintext checks are outside a short M2 test | Custody/startup/rewrap/log-canary verified for M2; installer/escrow + backup canary deferred M3/M11 |
| **G-B19** | **PARTIAL** | Confirm all retention defaults (raw 30 d, hourly 90 d, daily/monthly 13 mo, audit ≥365 d/security 2 y, metrics 15 d/90 d/13 mo) AND retention job/deletion-boundary tests/storage estimate | `internal/config/retention.go` + `/api/v1/system/info` = audit 365, security 730, operational logs 30, raw usage 30, hourly 90, usage rollup 395; docs | No — purge-job/deletion-boundary tests are M11; metrics-specific defaults are not yet recorded in M2 config | Purge jobs deferred to M11 by preflight decision; gate's job tests/deletion boundaries/storage estimate (and metrics defaults) not satisfied |
| **G-C08** | **PARTIAL** | Complete schema + dual-dialect migration parity; contract tests for every table/constraint; migration failure/checksum/newer; concurrency/lock tests | Migration 0005 parity; M2 contract suite; SQLite/PG migration lifecycle/backfill; lock contention/timeout; existing Linux PG log PASS | No — full repository contract breadth for M3+ feature tables needs multiple new tests; current tests cover M1/M2 contracts | M2 schema/migration parity verified both engines; M3+ feature-table repository contract breadth remains open from M1 |
| **G-C09** | **PARTIAL** | Append-only triggers/privileges, canonical per-tenant chain, verification job/alert, tamper tests both engines, cross-tenant chain isolation, retention purge exception audit, no secrets in audit | SQLite/PG UPDATE/DELETE rejection + forged-row/sequence detection + tenant chain isolation + backfill trigger preservation + M2 no-secret audit tests; Linux PG log PASS | No — verification job/alert and retention purge exception are M11 | Engine tamper/append-only tests pass both engines; job/alert + purge exception and PG role-runtime test remain |
| **G-C15** | **PARTIAL** | Secret redaction/canary across logs/audit/tasks/backups/exports/diagnostics/errors; zero leaks in full E2E | M2 `TestAPILogsNeverContainSecrets`, audit metadata sanitization/canary, API response/error checks, DTO/source inspection | No — M2 surface can be extended only; task/backup/export/diagnostic surfaces do not exist | M2 logs/audit/errors/responses verified; later-milestone surfaces not implemented, so full-product requirement remains open |
| **G-C16** | **PARTIAL** | Service-layer permission+tenant checks, sessions/cookies/CSRF/Origin, Argon2id, TOTP replay, scoped hashed API keys, lockout/rate limits, step-up sensitive actions, endpoint×role×tenant matrix, cross-tenant 404, audit, full authz/security suite | M2 REST core tests pass; source inspection; OpenAPI parity; idempotency defect F-1 confirmed; race NOT VERIFIED | No — step-up re-auth/CLI/UI matrix not implemented; F-1 requires authorized code fix/test; race needs GCC runner | M2 REST core is strong, but step-up re-auth absent, CLI/UI E2E absent, F-1 open, and race unverified; cannot close |

No gate was closed by this fast review. G-B18 and G-C12 were previously PASS and are outside the requested open-gate list; M3+ gates remain NOT STARTED.

## 4. Race-test status

**NOT VERIFIED.** No GCC/CGO environment is available:
- Windows: `go env GOOS GOARCH CGO_ENABLED GOVERSION` → `windows amd64 0 go1.27.3`; `where.exe gcc` → `INFO: Could not find files for the given pattern(s).`
- WSL: `command -v gcc` → `NO_GCC_IN_WSL`.
- `go test -race -count=1 ./...` → `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1` (exit 2); log: `research/m2-fast-verification-evidence/go-test-race.log`.
No environment installation was attempted, per instructions.

## 5. Critical or high-risk findings

### F-1 (High) — Idempotency key scope collision across distinct resources
- **Location:** `implementation/internal/api/handler.go:722-724` (`serveIdempotent`); affected routes in `implementation/internal/api/routes.go` (`Idempotent: true, CacheResponse: true`).
- **Description:** idempotency store key uses `principal + tenant + method + route template + key`; request fingerprint hashes only body. Concrete path parameters (e.g. role/admin/API-key ID) and headers/query are not bound.
- **Reproduction:** `research/m2-fast-verification-evidence/idempotency-scope-probe.log`:
  - `DELETE role1 (key=probe-shared-key)` → `204`
  - `DELETE role2 (same key)` → `204`, `Idempotent-Replayed: true`
  - `GET role1` → `404`; `GET role2` → `200` (deletion skipped)
- **Security/data-integrity impact:** silent failure to execute a state-changing operation while returning success; could leave disabled/revoked admins/API keys active or return a different resource's cached response. Not cross-principal/tenant because those are keyed.
- **Status:** open; not fixed (verification-only task; stop condition reached). Recommended remediation (not performed): include concrete path (`r.URL.Path` and escaped canonical path), query (if any), and relevant headers (e.g. `If-Match`) in the idempotency scope/fingerprint, and add a regression test for same key on two distinct IDs.

### F-2 (Medium) — Unconstrained privilege delegation via role management
- **Location:** `implementation/internal/app/roles.go` (`validatePermissionList`, `CreateRole`, `UpdateRole`), `implementation/internal/app/admins.go` (`CreateAdmin`/`UpdateAdmin` role assignment).
- **Description:** role definitions can include any known permission regardless of caller's current permissions; role assignment can bind any tenant role regardless of caller's permissions. A holder of a custom role with `role:write` can add `admin:write` to their own role and gain it on the next request (authorization reloads DB). A holder of `admin:write` can reset an Owner password or create another Owner-role admin.
- **Impact:** requires prior Owner delegation of `role:write`/`admin:write` to a custom role (not reachable via built-in roles alone); if delegated, it permits escalation to full tenant control. Treat as a delegation-policy limitation/medium risk; remediation would restrict granted permissions/roles to caller's effective permissions or reserve these permissions to Owner only.
- Not fixed (verification-only task).

No other Critical/High findings were identified in the reviewed M2 code and executed tests.

## 6. Exact tests executed and results

| Command / action | Result |
|---|---|
| `go test -count=1 ./internal/crypto ./internal/app ./internal/api ./internal/server ./internal/config ./internal/testutil ./internal/store/sqlite ./internal/store/migrations ./internal/store/postgres` | **PASS** (all listed packages returned `ok`; log: `targeted-go-tests.log`). Note: Windows `internal/store/postgres` package tests skip DB-dependent tests without `H2MP_TEST_POSTGRES_DSN`. |
| `go vet ./...` | **PASS** (exit 0, no output; `gofmt-vet.log`) |
| `gofmt -l .` | **PASS** (no files; `gofmt-vet.log`) |
| `go test -race -count=1 ./...` | **NOT VERIFIED** — `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1` (exit 2); no GCC on Windows/WSL (`go-test-race.log`, `gcc-check.log`). |
| Ephemeral idempotency probe (`go run ./dist/idem_probe`, gitignored temp harness removed after run) | **FAILED security check**: role2 DELETE replayed 204 while role2 remained GET 200 (`idempotency-scope-probe.log`). |
| Existing M2 evidence reviewed (not re-executed this pass): `research/m2-evidence/ci-windows.log`, `research/m2-evidence/linux-sqlite-crypto-postgres.log` | Logs show `CI: PASS`, Linux `LINUX_TEST_RC=0` with SQLite/crypto POSIX + PostgreSQL 16.2 M2 contract/backfill/envelope tests PASS. Reused per fast-verification strategy; Windows PostgreSQL skip remains noted. |

No test was reported as PASS when skipped: Windows PostgreSQL skips are explicitly noted; race is NOT VERIFIED.

## 7. Remaining risks

- **F-1 idempotency scope defect** (High) requires an authorized fix and regression test before M2 can be considered fully verified; until then, clients reusing `Idempotency-Key` across different resource IDs can receive false success/replayed responses.
- **F-2 delegation semantics** (Medium) need an explicit policy decision/guard (permission-subset checks or Owner-only reservation for `role:write`/`admin:write`).
- Concurrent last-owner protection in PostgreSQL has no explicit lock around count→update; simultaneous demotions could theoretically race.
- Race detector remains NOT VERIFIED locally; must run `go test -race -count=1 ./...` on a Linux CI runner with GCC/CGO.
- PostgreSQL non-owner least-privilege role runtime test, production packaging/TLS/PITR remain deferred.
- Step-up re-authentication, `__Host-` cookie prefix, multi-replica rate limiting/idempotency coordination, expired-idempotency cleanup, retention purge jobs, metrics-specific retention defaults, and backup/export/diagnostic secret canaries remain deferred to later milestones.
- In-memory rate-limiter/idempotency storage is per-process; unbounded rate-limit bucket map is a memory-growth consideration when a trusted-proxy allowlist is enabled.

## 8. Scope confirmation

- **No production code was changed.** (The idempotency probe was a temporary harness under gitignored `implementation/dist/idem_probe`, removed after execution; only `research/m2-fast-verification-report.md` and `research/m2-fast-verification-evidence/*` were created.)
- **No architecture or ADR documents were modified.**
- **No database schema or migrations were changed.**
- **No dependencies were installed or changed.**
- **No M3 functionality was started.**
- Existing Git commits and prior working-tree state were preserved; verification stopped after documenting findings. Awaiting explicit user approval before any remediation or M3 work.
