# H2MP — M2 Preflight Report

- **Date:** 2026-12-20
- **Authorization:** M2 only (Identity, API & Audit); M3+ not authorized.
- **Reviewed:** `technology-decisions.md` (ADR-001..015), `security-architecture.md` §3–§10/§14, `security-remediation-plan.md`, `api-specification.md` §1–§4/§7/§10, `data-model.md`, `acceptance-criteria.md`, `milestone-plan.md` M2, `gate-matrix.md` (G-B05/B13/B14/B18/B19, G-C08/C09/C12/C15/C16), `security-implementation-plan.md`, `implementation/docs/persistence.md`, `research/m1-completion-report.md`, `research/progress.md`, M0/M1 source, migrations, tests, git history (`0548e7b` baseline; M1 `153fffa`, `f6416f8`, `5c42522`, `3a8069f`).

## 1. M2 deliverables

- **M2 implementation:** domain/API foundations for administrators/sessions/TOTP/recovery codes/RBAC/API keys/audit/secret integration, `internal/app` services, `internal/api` HTTP foundation + OpenAPI skeleton, `internal/server` wiring, `cmd/h2mp-server` executable, migration 0005, Argon2id/TOTP/token helpers, tests on SQLite + PostgreSQL.
- **Documentation/evidence:** `implementation/docs/identity-api.md` (M2 auth/API/trusted-proxy/retention decisions), updated persistence/development/provenance/threat-model/CI/constraint tests; `research/m2-completion-report.md`; `research/m2-evidence/*`; updated `research/progress.md`.
- **No M3+ functionality:** no helper/Agent/authd/core/accounting/quota/subscriptions/frontend/certificates/firewall/backup workflows/installer/systemd/multi-server/MCP.

## 2. Existing M0/M1 components to reuse

- `internal/domain`: `ID`/UUIDv7, `ProblemCode`/`Error`, validators, `Administrator`, `AdminSession`, `Role`, `Permission`, `RoleBinding`, `APIKey`, `IdempotencyRecord`, `AuditEvent`/`AuditAppend`, `Tenant`, `Installation`, tenant scope, fixed UTC timestamp formatting, state machines, quota windows.
- `internal/crypto`: `MasterKey` file load/save/generate (`0600`/`0700` POSIX), `EnvelopeCipher` AES-256-GCM encrypt/decrypt/rewrap, `KeyedHashHex`/`VerifyKeyedHashHex`.
- `internal/store`: repository contracts, SQLite/PostgreSQL adapters, transactional `WithTx`, checksummed migrations/runner, audit hash chain/triggers, admin/session/role/permission/api-key/idempotency repositories, shared contract suite.
- `internal/config`, `internal/logging`, `internal/version`, `internal/release`, `internal/testutil`, scripts/CI from M0; repository constraint tests.

## 3. Required schema changes (new forward migration 0005; no rewrite of 0001–0004)

1. **Audit monotonic sequencing:** add `chain_seq` to `audit_events` (backfill per tenant/installation in `(ts,id)` order for upgrades), unique partial indexes per tenant chain and installation chain; update audit repository to assign `chain_seq = last+1` under the existing per-chain transaction lock; keep M1 `event_hash` formula compatible so existing M1 audit rows remain verifiable; `VerifyChain` checks contiguous `chain_seq` and hash chain.
2. **Bootstrap/first-login:** add `must_change_password` and `bootstrap_expires_at` to `administrators` (defaults false/null; M1 rows compatible).
3. **TOTP recovery codes:** new `admin_recovery_codes` table (tenant/admin FK, hashed code, used_at, created_at; unique per admin/hash).
4. **TOTP pending challenges:** new `admin_totp_challenges` table (opaque challenge hash, expiry, attempts remaining, consumed_at, created_at; tenant/admin FK).
5. **No destructive changes**; both SQLite/PostgreSQL migration files with matching version/name; checksums/ledger behavior from M1 preserved; migration tests updated to version 5 and upgrade parity verified.

## 4. Security requirements for M2

- **Passwords:** Argon2id (per-password random salt, versioned parameters, memory-hard; `golang.org/x/crypto/argon2`; defaults documented; constant-time compare; rehash-on-parameter-change hook; dummy hash for unknown users; no default credentials; bootstrap one-time secret random, hashed, expires after first login/30 min, forces password change).
- **Sessions:** opaque 256-bit CSPRNG token, keyed HMAC-SHA-256 store (pepper derived from master key via domain-separated HMAC), `h2mp_session` cookie `HttpOnly; Secure; SameSite=Lax; Path=/`, rotation at login/password change, idle (30 min) + absolute (12 h) expiry, revocation/logout, revoke all on password change/disable/reset, session fixation/replay protections.
- **CSRF:** synchronizer/double-submit: per-session random CSRF token stored keyed-hash; readable `h2mp_csrf` cookie + `X-CSRF-Token` header required for cookie-authenticated mutations; Origin/Referer same-origin/allowlist validation; login cross-origin check when Origin present; mutating GET rejected via method routing; API-key requests not CSRF-vulnerable.
- **TOTP:** RFC 6238 HMAC-SHA1, 6 digits/30 s, ±1 step, CSPRNG ≥160-bit secret encrypted at rest with envelope cipher AAD bound to tenant/admin/field; replay monotonic counter; single-use short-lived challenge with attempt limit; recovery codes random, hashed, single-use; no Telegram/query/Mini App auth.
- **RBAC:** static permission catalogue; built-in tenant roles Owner/Admin/Operator/Viewer/Auditor; service-layer deny-by-default `Authorize(principal, permission)`; API keys scopes intersect owner current permissions; disabled/revoked owners invalidate keys; tenant scope on every repository query; cross-tenant returns not-found/404; last-owner protection.
- **API:** `/api/v1` JSON, strict decoding unknown fields rejected, RFC 9457 problem+json, `X-Request-Id`, body size limit 1 MiB, timeouts, security headers (nosniff/frame/referrer/CSP/no-store), trusted proxy default disabled + explicit CIDR allowlist (G-B18), pagination signed cursor tamper rejection, `Idempotency-Key` replay/conflict (one-time-secret responses excluded from replay cache), `If-Match` version conflict for mutable resources; no credentials in query/URL/logs; OpenAPI 3.1 skeleton validated against routes.
- **Audit:** service-layer append-only chain with actor/action/resource/outcome/request ID/metadata redacted; transactional integration with mutations; query `audit:read`; retention defaults confirmed (G-B19) with purge job deferred to M11; UPDATE/DELETE remains blocked; tamper detection; no passwords/tokens/keys in audit/logs/errors/responses.
- **Secrets:** master key loaded from existing `0600` file/configured path, fail closed if missing; envelope encryption for TOTP secret integrated with real CP DB (G-C12 M2 scope); key rotation/rewrap compatibility; write-only responses; canary tests.
- **Dependencies:** add only `golang.org/x/crypto` (Argon2id; BSD-3-Clause) direct; stdlib for HTTP/TOTP; update allowlist/docs.

## 5. Tests and gates to satisfy

- **Unit:** Argon2id encode/verify/params/tamper/dummy; TOTP RFC vectors/skew/replay/secret; token generation/keyed hash; audit canonical/hash/chain; cursor tamper; RBAC matrix; rate limiter.
- **Service integration (SQLite + PostgreSQL contract):** bootstrap no defaults/one-time expiry/force password change; login success/failure/lockout/dummy timing; session create/expiry/idle/revoke/rotate/logout; password change revoke/rotate; TOTP challenge/verify/replay/attempts/setup/enable/disable/recovery codes; admins/roles/API keys CRUD/permissions/revocation/last-used; API key scope intersection; audit transactional/rollback/query/tamper/no-secret canary; idempotency store.
- **HTTP API tests (httptest TLS):** middleware auth/authorization/CSRF/Origin/proxy spoof/body limit/security headers/request ID/problem+json; login/logout/me/sessions/password/TOTP; admins/roles/api-keys/audit/system/info/health; cursor tamper; idempotency replay/conflict; unauthorized 401/forbidden 403/cross-tenant 404; no secrets in responses/logs/audit; OpenAPI validation/route parity.
- **Server smoke:** `h2mp-server` starts with SQLite, migrates, serves `/api/v1/system/health` and secured endpoint with bootstrap admin.
- **Gates:** close/re-evaluate **G-B05** (audit full M2 tests, PG least-privilege role test if feasible), **G-B18** (trusted proxy default disabled + tests), **G-B19** (retention defaults confirmed in config/docs), **G-C09** (audit tamper/append-only tests; role test); re-evaluate **G-B14** (CP startup master-key fail-closed + secret integration), **G-C08** (M2 schema migration 0005 parity), **G-C12** (envelope integrated into real CP DB via encrypted TOTP secret + rewrap test), **G-C15** (M2 surface canary; full product remains partial), **G-C16** (M2 auth/session/RBAC/API-key/CSRF core tests; full API/CLI/UI matrix remains partial). Do not close M3+ gates.
- **Regression:** gofmt, vet, all tests, static constraints, M0/M1 tests; race where environment supports (currently NOT VERIFIED due no C compiler); PostgreSQL via portable 16.2 in WSL as M1.

## 6. Blockers / ambiguities and decisions

- **No material conflict with approved architecture.** No ADR change required.
- **Login tenant resolution ambiguity:** `api-specification.md` `/auth/login` has no tenant field while administrators are unique per `(tenant_id, username)`. For M2 standalone/default-tenant operation and additive centralized compatibility, login accepts an optional `tenant_slug` body field; absent means the `default` tenant; central multi-tenant UX remains M12. Generic authentication errors avoid tenant/user enumeration. Recorded in `docs/identity-api.md` (implementation clarification, no ADR change).
- **Bootstrap first-login schema gap:** data-model requires one-time bootstrap secret expiry/forced password change but M1 schema lacked columns; forward migration 0005 adds `must_change_password`/`bootstrap_expires_at`, recovery/challenge tables, audit `chain_seq`; documented and tested upgrade from M1.
- **G-B18 decision:** trusted proxy header ignored by default; only explicit configured trust CIDRs enable `X-Forwarded-For` resolution (rightmost untrusted); tests cover spoof rejection/honored proxy.
- **G-B19 decision:** defaults confirmed from `data-model.md` (audit ≥365 d/security 2 y; other retention classes recorded but purge jobs deferred to M11); API/server config exposes defaults, no purge job implemented in M2.
- **M2 scope excludes panel TLS/ACME (M7):** `h2mp-server` defaults to loopback HTTP; non-loopback plain HTTP is refused unless TLS cert/key configured; cookies are always Secure/HttpOnly/SameSite. M2 API tests use httptest TLS.
