# M2 Identity, RBAC, Audit & API Foundation

Status: implemented for M2 (`internal/crypto`, `internal/app`, `internal/api`, `internal/server`, `cmd/h2mp-server`). M3+ features are intentionally out of scope.

## 1. Configuration and cryptography

### 1.1 Master key

- The 256-bit master key is loaded from an existing owner-only file (`--master-key`, default `/var/lib/h2mp/master.key`) with the M1 loader. Missing, malformed, non-regular, or group/world-accessible files fail closed at startup and during local bootstrap.
- `h2mp-server keygen --path <file>` is the local-only first-run helper that creates a new `0600` key file and refuses to overwrite an existing file.
- Envelope encryption (AES-256-GCM with per-secret DEK, M1 `EnvelopeCipher`) protects TOTP secrets. AAD binds `tenant_id`, `record_id`, and field name (`h2mp|secret|v1|tenant:...|record:...|field:totp_secret`).
- Session tokens, CSRF secrets, API-key secrets, recovery codes, and client IP hashes use keyed HMAC-SHA-256 with a pepper derived from the master key via `HMAC(master, "h2mp:token-pepper:v1")`. Pagination cursors use a separate derived key (`h2mp:cursor-key:v1`).
- Rewrapping a stored secret DEK under a new master key is exposed as `Service.RewrapSecret`; the M2 test suite persists a rewrapped TOTP secret and verifies login with a service constructed from the new master key (old master can no longer decrypt the envelope).

### 1.2 Password hashing

- Argon2id with per-password 16-byte CSPRNG salt and PHC encoding (`$argon2id$v=19$m=...,t=...,p=...$salt$hash`).
- Baseline parameters: `m=65536 KiB (64 MiB), t=2, p=1`, key length 32 bytes. Parameters are stored in each hash and verification rehashes on parameter change.
- Login is constant-work for unknown users and wrong passwords (dummy Argon2id verification); unknown tenant/user, wrong password, disabled account, locked account, and expired bootstrap credential all return the same generic `401 unauthenticated` detail (`invalid credentials`).
- Password policy baseline: 12–1024 bytes, not whitespace-only. Changing a password requires the current password, rejects reuse/equality, revokes all other sessions, rotates the current session token and CSRF secret, and clears the forced-change/bootstrap-expiry flags.

### 1.3 TOTP and recovery codes

- 160-bit CSPRNG TOTP secret (RFC 6238 SHA-1, 6 digits, 30-second period), encrypted at rest; provisioning URI is returned once by `POST /auth/totp/setup`.
- Enable requires verifying a code; enabling stores the matched counter (`totp_last_counter`) and issues 8 single-use recovery codes (4 in fast test config) shown once and stored only as keyed hashes.
- Login with TOTP enabled returns `202` with a single-use, hashed, short-lived challenge (`TOTPChallengeTTL` 5 min, 5 attempts default) and no session cookie. `POST /auth/totp/verify` accepts a TOTP code within ±1 step with a strictly increasing counter (replay rejected) or a recovery code consumed atomically once.
- Disabling TOTP requires the current password plus a fresh TOTP code and deletes the secret and recovery codes.

## 2. Sessions, CSRF and cookies

- Opaque 256-bit sessions are stored DB-side as keyed hashes with absolute (12 h) and idle (30 min) expiries; idle expiry slides on authenticated use. Tokens rotate on login/password change; logout/revocation/password change/disable/reset revoke server-side immediately.
- Cookie names: `h2mp_session` (`HttpOnly`, `Secure`, `SameSite=Lax`, `Path=/`, host-only) and `h2mp_csrf` (`Secure`, `SameSite=Lax`, `Path=/`, readable by the SPA). `__Host-` prefix remains deferred as noted in preflight.
- State-changing cookie-authenticated requests require a matching `Origin` or `Referer` and `X-CSRF-Token` equal to the `h2mp_csrf` cookie AND matching the session's stored CSRF hash (double-submit + server-side hash verification). Missing/mismatched values return `403` and append an `authz.denied` audit event.
- Login/TOTP verification are public JSON endpoints; cross-site `Origin`/`Referer` values are rejected. API-key (`Authorization: Bearer`) requests are not CSRF-protected and do not depend on cookies.
- Forced password change (`must_change_password`) blocks all session endpoints except `/auth/me` (GET/PATCH), `/auth/password/change`, `/auth/logout`, and TOTP endpoints, returning `403 password_change_required`.

## 3. RBAC and API keys

- Permission catalogue is a static list; unknown permissions are denied even for Owner (deny-by-default). Built-in tenant roles: **Owner** (all permissions), **Admin**, **Operator**, **Viewer**, **Auditor**. Built-in roles are immutable/undeletable; custom roles can be created/updated/deleted only when no bindings exist.
- Every service method enforces authorization with current DB state reload (revoked roles/disabled admins take effect immediately). Role-assignment changes revoke the affected administrator's existing sessions; cross-tenant resource lookups return `404 not_found`.
- Delegation is bounded by the caller's current effective permissions (including API-key scope intersection): custom role create/update may only grant permissions the caller holds, updates/deletes require the target role's current permissions to be within caller authority, and admin role assignment (including default Viewer) requires every assigned role's permissions to be within caller authority. This prevents `role:write`→`admin:write` self-escalation and assignment of Owner/Admin roles exceeding the caller's authority; Owner retains full delegation authority and built-in roles remain unchanged.
- Last-owner protection blocks disabling, deleting, or removing the Owner role from the last active Owner (`409 conflict`). Disable/delete/role-demotion checks take a tenant role lock (PostgreSQL advisory transaction lock; SQLite serialized write transactions) so concurrent removals cannot leave no active Owner.
- API keys use `h2mp_<12-hex-prefix>_<43-char-secret>`; only the keyed hash of the secret is stored. Scopes must be a subset of the creator's current permissions at creation and effective permissions are re-intersected with the owner's current permissions on every request. Keys support expiry, last-used metadata, listing (own keys, or all with `apikey:admin`), rotation (revokes old key, returns new one once), and immediate revocation. Plaintext is shown only once.
- Admin mutations: create returns a one-time password (forced change, expires with `BootstrapTTL`); reset revokes all sessions and returns a new one-time password; `If-Match` on `PATCH /admins/{id}` maps to optimistic version checking (`412 precondition_failed` on stale version); disable/delete revoke sessions and re-check last-owner protection.

## 4. HTTP API and middleware

- All API endpoints are under `/api/v1`; strict JSON decoding rejects unknown fields, trailing values, and wrong `Content-Type` (`415`). Request bodies are limited to 1 MiB (`413 payload_too_large`). Errors are RFC 9457 `application/problem+json` with stable `code`, `instance`, `request_id`, and `errors[]` for field validation.
- Middleware adds `X-Request-Id`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`, `Cache-Control: no-store`, and HSTS when served over TLS. Request metadata (ID/IP/User-Agent) is attached to service-layer audit records from context.
- Trusted proxies (G-B18): disabled by default; `X-Forwarded-For` is ignored unless the direct peer matches an explicit `--trusted-proxy` CIDR allowlist, in which case the rightmost untrusted address is used. `X-Forwarded-Proto` is honored only from trusted proxies.
- Rate limits: in-memory fixed-window limits for login and TOTP verification per client IP (`429 rate_limited` + `Retry-After`); account lockout after 5 failed passwords for 15 minutes (configurable). Multi-replica shared limits are deferred to centralized deployment (M12).
- Idempotency: mutating endpoints marked idempotent honor `Idempotency-Key` with a structured canonical scope: version, tenant, authenticated principal, HTTP method, route template, concrete escaped path (resource IDs), and sorted query pairs form the idempotency namespace; a JSON/SHA-256 request fingerprint binds body hash plus `If-Match`/`If-None-Match`. Different resources/queries/methods/tenants/principals therefore cannot replay each other's responses, while the same operation returns the stored response with `Idempotent-Replayed: true`; changed body/conditional headers return `409 idempotency_conflict`. A pending reservation is claimed before execution (unique DB key), completed only on 2xx, and released on non-2xx/panic, so concurrent identical requests execute once (process-level keyed serialization plus pending-row reservation), failed requests can be retried, and no failed/incomplete request leaves a successful replay record. One-time-secret responses (admin create/reset, API-key create/rotate, TOTP setup/enable) remain excluded from replay caching.
- Pagination: `GET /api/v1/audit-events` uses HMAC-signed opaque cursors bound to endpoint, principal, and tenant with expiry; tampered, expired, or cross-principal cursors return `422 invalid_cursor`. Results are reverse `(ts, id)` keyset order with limit 1–200 and filters for actor/action/resource/outcome/time range.
- OpenAPI: an embedded OpenAPI 3.1 JSON skeleton is served publicly at `GET /api/v1/openapi.json`; tests assert route parity (every documented registered route appears, no orphan operations), unique operation IDs, security scheme assignments, and presence of path/query/body metadata.

### 4.1 Endpoint summary

| Area | Endpoints |
|---|---|
| Auth | `POST /auth/login`, `POST /auth/totp/verify`, `POST /auth/logout`, `GET/PATCH /auth/me`, `POST /auth/password/change`, `GET /auth/sessions`, `DELETE /auth/sessions/{id}`, `POST /auth/totp/setup|enable|disable` |
| Admins | `GET/POST /admins`, `GET/PATCH/DELETE /admins/{id}`, `POST /admins/{id}/disable`, `POST /admins/{id}/reset-password` |
| Roles | `GET /permissions`, `GET/POST /roles`, `GET/PATCH/DELETE /roles/{id}` |
| API keys | `GET/POST /api-keys`, `GET/DELETE /api-keys/{id}`, `POST /api-keys/{id}/rotate` |
| Audit | `GET /audit-events`, `GET /audit-events/verify` |
| System | `GET /system/info`, `GET /openapi.json`, `/healthz`, `/readyz` (outside `/api/v1` for probes) |

## 5. Audit

- Append-only per-tenant and installation-level hash chains (M1 trigger + append-only enforcement; M2 adds monotonic `chain_seq` with partial unique indexes). The canonical event hash remains M1-compatible and does not include `chain_seq`; `VerifyChain` orders by `chain_seq` and checks contiguous sequence, `prev_hash`, and `event_hash`.
- Migration `0005_m2_identity_audit` temporarily drops and recreates the append-only triggers around the `chain_seq` backfill so upgrades with existing audit rows work on both SQLite and PostgreSQL.
- Service/appends sanitize metadata before persistence: sensitive keys (`password`, `token`, `secret`, `api_key`, `authorization`, `cookie`, `one_time_password`, etc.) become `[REDACTED]` recursively, and pattern redaction masks `password=...`, `Bearer ...`, etc. No passwords, session/CSRF tokens, TOTP secrets, recovery codes, API keys, or one-time passwords are written to audit or logs.
- Login successes/failures/lockouts, TOTP setup/enable/disable/verify failures, logout, password change, admin/role/key changes, authorization denials, and bootstrap are audited with actor/action/resource/outcome/request ID/IP/User-Agent. Mutations append audit in the same transaction as the state change (failed transactions roll back both).
- Retention defaults (G-B19) are documented in `internal/config/retention.go` and exposed by `GET /system/info`: audit ≥365 days, security/admin events 2 years (730 days), operational logs 30 days, raw usage 30 days, hourly rollups 90 days, daily/monthly rollups 13 months (395 days). Purging jobs are deferred to M11.

## 6. Server (`h2mp-server`)

- Defaults: `--listen 127.0.0.1:8080` (loopback HTTP), `--db h2mp.db` (SQLite, auto-migrated to latest), `--master-key /var/lib/h2mp/master.key`.
- Non-loopback plain HTTP is refused at startup; `--tls-cert` and `--tls-key` must be configured together. A loopback listener with TLS is also supported. HTTP server has read-header/read/write/idle timeouts and graceful shutdown on SIGINT/SIGTERM.
- Local-only bootstrap: `h2mp-server bootstrap --db ... --master-key ...` creates the singleton installation, default tenant, built-in RBAC roles, and one-time Owner credential printed once to stdout. It requires an existing master key and fails if already initialized. Bootstrap is never exposed over HTTP.
- Logs are structured JSON via the M0 redacting logger; request logs include method/path/status/request id/remote IP/duration but never headers, cookies, request bodies, or query strings.

## 7. Deferred / not in M2

- Step-up re-authentication for sensitive actions, `__Host-` cookie prefix, multi-replica rate limiting/idempotency coordination, retention purge jobs, centralized UX/tenant selection, and all M3+ domain features (servers, agents, instances, users, subscriptions, certificates, firewall, backups, jobs, frontend, installer/systemd, MCP) are not implemented in M2.
