# Phase 3 — API Specification

- Status: design contract for `/api/v1`, `/agent/v1` (detailed separately in `agent-protocol.md`), `/sub/v1`, optional `/portal/v1`. Not implemented; no endpoints exist yet.
- One business layer: Web UI, CLI (`h2mp`), public API and Agent-facing handlers call the same application services. CLI does not implement separate administration logic.
- Source/evidence: requirements in `product-requirements.md`; permissions from RBAC design in `security-architecture.md`; field semantics in `data-model.md`.

## 1. Conventions

| Topic | Rule |
|---|---|
| Base path | `/api/v1` for administrative API. Version major in path; additive changes stay within v1. |
| Content types | Request/response `application/json; charset=utf-8`; errors `application/problem+json`; config documents may be `application/yaml` on explicit endpoints; subscription outputs per format. |
| IDs | UUIDv7 strings. Resource references in paths are IDs; human names are never used for authorization. |
| Time | RFC 3339 UTC with `Z` (e.g. `2026-12-19T12:00:00Z`). Durations in seconds unless suffixed (`_bytes`, `_ms`). |
| Field naming | `snake_case` JSON. Booleans prefixed `is_`/`has_` only where natural. |
| Mutations | `POST` create/action, `PUT` full replace/apply (config uses explicit `/config` + `/apply`), `PATCH` partial update with field mask semantics, `DELETE` soft delete where applicable. No state-changing `GET` requests. |
| Concurrency | Mutable resources expose `version`; config exposes `generation`. Updates send `If-Match: "<version>"` (or `expected_version` body for clients that cannot set headers; one is required). Mismatch → `409 conflict`. |
| Idempotency | Mutating `POST`/`PUT` accept `Idempotency-Key` header (UUID/ULID, 1–128 chars). Same key + same principal/endpoint + same request hash returns stored response; different body → `409 idempotency_conflict`. Keys expire 24 h. Actions that return one-time secrets are not replayed (documented per endpoint; first response only). |
| Pagination | Cursor-based: query `limit` (default 50, max 200), `cursor`; response `{ "items": [...], "next_cursor": "..." | null }`. No offset pagination. Ordering stable (`created_at DESC, id DESC` default; overridable `sort` allowlist). |
| Filtering | Explicit allowlisted query params per endpoint (e.g. `status`, `server_id`, `q`); unknown params → `400 invalid_query`. |
| Partial responses/fields | No arbitrary sparse fieldsets in v1; list endpoints return summary representations; detail endpoints return full representation. |
| Secrets | Write-only: responses never return plaintext admin passwords, proxy credentials, private keys, API key plaintext (except one-time creation response), agent tokens (only creation response), recovery keys. Secret fields show `has_secret: true`/last4/fingerprint metadata. |
| Redaction | Logs/audit/error details never include `Authorization`, cookies, CSRF, passwords, tokens, keys. |
| Rate limit headers | `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset`, `Retry-After` (429). |
| Request tracing | Every response has `X-Request-Id`; problems include `request_id`. |
| Locale | `Accept-Language` for translated messages where catalogs exist; stable error `code` is canonical. |

## 2. Authentication and authorization

| Caller | Mechanism | Notes |
|---|---|---|
| Admin (browser) | Opaque session cookie `h2mp_session` (`HttpOnly; Secure; SameSite=Lax` or `Strict` for same-site; `Path=/`; host-only) + CSRF token for state-changing requests (`X-CSRF-Token` from `h2mp_csrf` readable cookie/meta, double-submit verified server-side or synchronizer token bound to session). Same-origin/Origin check. | Session ID/token rotated at login and privilege change; idle + absolute timeouts; `POST /auth/logout` revokes. No tokens in URL/localStorage. |
| Admin/automation (CLI/API) | `Authorization: Bearer h2mp_<prefix>_<secret>` API key | Keyed-hash verification; scopes intersect owner's current permissions; expiry/revocation; last-used metadata; never query string. |
| Public subscription | Path token `/sub/v1/{token}` (and format suffix); `Referrer-Policy: no-referrer`; no cookies | Token is not the proxy password; rotation/revocation; rate limited by token+IP. |
| Portal (P2) | Separate portal token cookie/path in `/portal/v1`; scoped to one user | Never accepted on `/api/v1`. |
| Agent | mTLS client cert on `/agent/v1`; local Unix socket in Mode A | Per-agent identity; see `agent-protocol.md`. |
| Internal auth callback | Agent-internal/local socket + per-instance secret; not public `/api/v1` | Core→local authd only. |

**Authorization model:** permissions are fine-grained strings (`resource:action[:qualifier]`); roles bind sets; every service method checks `(principal, tenant_id, permission, resource_scope)`. Examples: `instance:read`, `instance:config:write`, `instance:operate`, `user:read|write|delete`, `subscription:read|write`, `server:read|write|delete`, `certificate:read|write`, `domain:write`, `dnsprovider:write`, `firewall:read|write`, `backup:read|create|restore|delete`, `monitoring:read`, `alert:write`, `diagnostics:read`, `job:read|write`, `update:read|apply`, `apikey:write`, `admin:write`, `role:write`, `audit:read`, `settings:write`, `migration:run`. List/get endpoints enforce read permission and tenant scope; UI hiding is not authorization.

## 3. Request/response conventions

### 3.1 Success envelopes
- Single resource: object directly, with `id`, `version`, timestamps. Creation: `201 Created` + `Location`.
- List: `{ "items": [ ... ], "next_cursor": null }`.
- Long-running mutation: `202 Accepted` with `{ "operation_id": "...", "status": "queued", "links": { "self": "/api/v1/operations/..." } }` unless the action is synchronous and immediate (e.g. validation dry-run returns `200` with result). Clients poll `GET /operations/{id}` or use UI events; no webhook is required for completion.
- Validation dry-run: `200 { "valid": true|false, "errors": [{"path":"tls.sniGuard","code":"invalid_enum","message":"..."}], "normalized_config": {...redacted...}, "warnings":[...] }`.
- Deletions: `204 No Content` for immediate soft delete; if an operation is required (server decommission), `202` with operation.

### 3.2 Error format (RFC 9457 `problem+json`)
```json
{
  "type": "https://h2mp.example/problems/conflict",
  "title": "Configuration generation conflict",
  "status": 409,
  "code": "stale_generation",
  "detail": "Expected generation 12 but instance is at generation 13.",
  "instance": "/api/v1/instances/019.../config",
  "request_id": "req_019...",
  "errors": [
    {"path": "expected_generation", "code": "stale", "message": "Refresh and retry."}
  ]
}
```
- Stable `code` values include: `validation_failed`, `invalid_query`, `unauthenticated`, `session_expired`, `forbidden`, `not_found`, `conflict`, `stale_generation`, `idempotency_conflict`, `precondition_failed`, `rate_limited`, `quota_exceeded`, `capability_missing`, `agent_offline`, `operation_timeout`, `secret_unavailable`, `rollback_failed`, `internal_error`.
- `401` unauthenticated, `403` authenticated but not permitted, `404` not found **or cross-tenant resource** (avoid existence disclosure), `409` state/version conflict, `422` semantic validation failure, `429` rate limit, `503` dependency unavailable (DB/agent/helper) with `Retry-After` where sensible.
- Field validation errors: `422` with `errors[].path` JSON Pointer-like dotted path; no stack traces.

## 4. Endpoint catalogue

### 4.1 Auth, profile and sessions
| Method & path | Purpose | Permission | Notes |
|---|---|---|---|
| `POST /auth/login` | Password (+TOTP if enabled) login | public (rate limited) | Sets session+cookie; if TOTP required returns `202 {totp_required:true, challenge_id}` or `401`; TOTP verify endpoint |
| `POST /auth/totp/verify` | Complete TOTP challenge | pending session | Rate limited, replay counter, lockout |
| `POST /auth/logout` | Revoke current session | session | Clears cookie |
| `GET /auth/me` | Current admin, roles, permissions, tenant, UI flags | session | Never returns secrets |
| `PATCH /auth/me` | Display name, locale, preferences | session | Self only |
| `POST /auth/password` | Change own password | session | Requires current password; revokes other sessions |
| `GET /auth/sessions` | List own active sessions | session | IP/UA/last seen sanitized |
| `DELETE /auth/sessions/{id}` | Revoke own session | session | Or `DELETE /auth/sessions` (all others) |
| `POST /auth/totp/setup`, `POST /auth/totp/enable`, `POST /auth/totp/disable` | TOTP lifecycle | session | Recovery codes shown once; secret not returned after enable |

### 4.2 Admins, roles, API keys
| Method & path | Purpose | Permission |
|---|---|---|
| `GET/POST /admins`, `GET/PATCH/DELETE /admins/{id}` | Manage administrators | `admin:write` (read `admin:list`) |
| `POST /admins/{id}/disable`, `POST /admins/{id}/reset-password` | Disable/reset | `admin:write` (one-time password shown once) |
| `GET /roles`, `POST /roles`, `GET/PATCH/DELETE /roles/{id}` | Roles and permissions | `role:write` for mutations; read for assignment UI |
| `GET /permissions` | Permission catalogue | authenticated |
| `GET/POST /api-keys`, `GET /api-keys/{id}`, `POST /api-keys/{id}/rotate`, `DELETE /api-keys/{id}` | Scoped API keys | `apikey:write` (own keys or `apikey:admin`) |
| `GET /audit-events` | Audit query | `audit:read` |

### 4.3 Servers, agents, enrollment
| Method & path | Purpose | Permission | Notes |
|---|---|---|---|
| `GET /servers`, `POST /servers` | List/create server record | `server:read|write` | Create returns server in `pending`; in standalone the local server is implicit/read-only |
| `GET/PATCH/DELETE /servers/{id}` | Server detail/update/decommission request | `server:read|write|delete` | Delete/decommission creates operation + revokes credentials |
| `POST /servers/{id}/enrollment-tokens` | Create one-time token | `enrollment:create` | Returns token **once**, expiry, enrollment instructions |
| `GET /servers/{id}/health` | Health summary + metrics snapshot | `server:read` | Includes last seen, clock offset, buffer depth, instance states |
| `GET /servers/{id}/agent` | Agent details/capabilities/cert expiry | `server:read` | No private material |
| `POST /servers/{id}/agent/rotate-credential` | Force cert rotation | `server:write` | Creates operation/assignment |
| `POST /servers/{id}/agent/revoke` | Revoke agent credentials | `server:write` | Typed confirmation; immediate lockout |
| `GET /servers/{id}/operations` | Per-node operation history | `server:read` | Cursor pagination |
| `GET /servers/{id}/diagnostics` | Request/collect redacted diagnostics | `diagnostics:read` | Returns operation or artifact metadata |
| Agent endpoints `/agent/v1/*` | Enrollment, heartbeat, poll, result, usage, rotation | mTLS | See `agent-protocol.md` |

### 4.4 Hysteria instances, config, lifecycle
| Method & path | Purpose | Permission | Notes |
|---|---|---|---|
| `GET/POST /instances` | List/create instance (server_id required; tenant scoped) | `instance:read|write` | Create in `stopped`/`provisioning`; needs core version + port allocation |
| `GET/PATCH/DELETE /instances/{id}` | Detail/update metadata/delete | `instance:read|write|delete` | Delete creates decommission operation if active |
| `GET /instances/{id}/status` | Observed vs desired status | `instance:read` | Unit state, generation, health, drift flag |
| `GET /instances/{id}/config` | Active + draft config (redacted secrets) | `instance:read` | Shows `generation`, `config_sha256`, validation state |
| `PUT /instances/{id}/config` | Save new draft revision | `instance:config:write` | `If-Match` generation; validates shape; returns revision + validation |
| `POST /instances/{id}/config/validate` | Dry-run validation/normalize/diff | `instance:config:write` | Does not touch node |
| `POST /instances/{id}/config/apply` | Apply a validated revision | `instance:operate` + config write | Creates `OperationTask(config.apply)`; `Idempotency-Key`; body `{generation, expected_observed_sha256?}` |
| `GET /instances/{id}/config/revisions` | Revision history | `instance:read` | Cursor; redacted |
| `POST /instances/{id}/config/rollback` | Roll back to revision | `instance:operate` | Creates config.apply rollback task |
| `POST /instances/{id}/actions/start|stop|restart` | Lifecycle | `instance:operate` | `202` operation; idempotent key |
| `GET /instances/{id}/sessions` | Online sessions | `session:read` | Agent-derived; no secrets |
| `POST /instances/{id}/sessions/{session_id}/kick` | Kick session | `session:kick` | `202` or immediate result |
| `POST /instances/{id}/speedtest` | Run speed test (P2) | `instance:operate`, `diagnostics:run` | Bounded; creates operation |
| `POST /instances/{id}/obfs/rotate`, `POST /instances/{id}/ech/rotate` | Rotate secret/key material | `instance:config:write` | Operation; client profiles refreshed; old secret grace policy explicit |
| `GET /instances/{id}/diagnostics` | Diagnostics | `diagnostics:read` | Redacted bundle reference |
| `GET /meta/core-versions`, `GET /meta/core-capabilities?version=` | Supported core versions/schema capabilities | authenticated | Reference data |

### 4.5 Users, credentials, profiles, policies, quotas, devices
| Method & path | Purpose | Permission |
|---|---|---|
| `GET/POST /users`, `GET/PATCH/DELETE /users/{id}` | Client user CRUD | `user:read|write|delete` |
| `POST /users/{id}/enable`, `POST /users/{id}/disable` | Status change + kick/revoke as policy | `user:write` |
| `POST /users/{id}/credentials/rotate` | Rotate proxy credential | `user:write` (response shows secret once, audited) |
| `POST /users/{id}/reset-usage` | Reset usage for current period | `user:write` / `quota:write` |
| `GET /users/{id}/usage`, `GET /users/{id}/devices` | Usage/device details | `user:read` |
| `DELETE /users/{id}/devices/{device_id}` | Remove device/session | `user:write` |
| `POST /users/{id}/kick` | Disconnect user everywhere | `session:kick` |
| `GET/POST /access-profiles`, `GET/PATCH/DELETE /access-profiles/{id}` | Client profile templates + instance links | `profile:read|write` |
| `GET/POST /auth-policies`, `GET/PATCH/DELETE /auth-policies/{id}` | Authentication/offline/device policy | `policy:read|write` |
| `GET/PUT /users/{id}/quota` | Quota config (or `/traffic-quotas` resource) | `quota:write` |
| `GET /usage` | Aggregated usage query (`user_id`, `server_id`, `instance_id`, `from`, `to`, `granularity`) | `usage:read` |
| `GET /usage/export` | CSV/JSON export (no secrets) | `usage:read`; bounded async export via operation for large ranges |

### 4.6 Subscriptions and portal
| Method & path | Purpose | Permission / auth |
|---|---|---|
| `GET/POST /subscriptions`, `GET/PATCH/DELETE /subscriptions/{id}` | Manage subscription metadata/templates | `subscription:read|write` |
| `POST /subscriptions/{id}/rotate` | Rotate token; old link invalid | `subscription:write` |
| `GET /subscriptions/{id}/render?format=uri|clash|singbox|json` | Authenticated preview/download | `subscription:read` |
| `GET /sub/v1/{token}` and `GET /sub/v1/{token}/{format}` | Public delivery | token; checks user active/expiry; `ETag`, `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, format content-type/headers |
| `GET /sub/v1/{token}/qr` | QR PNG/SVG of URI (if allowed) | token; rate limited |
| `POST /portal/v1/session` (P2) | Exchange portal token for scoped portal session | separate portal token |
| `GET /portal/v1/me`, `GET /portal/v1/usage`, `POST /portal/v1/subscription/rotate` (P2) | Self-service | portal scope only |

### 4.7 Certificates, domains, DNS providers
| Method & path | Purpose | Permission |
|---|---|---|
| `GET/POST /dns-providers`, `GET/PATCH/DELETE /dns-providers/{id}` | Provider config + encrypted credentials (write-only) | `dnsprovider:write` |
| `POST /dns-providers/{id}/test` | Validate credentials (no secret echo) | `dnsprovider:write` |
| `GET/POST /domains`, `GET/DELETE /domains/{id}`, `POST /domains/{id}/verify` | Domain inventory/verification | `domain:write` |
| `GET/POST /certificates`, `GET/DELETE /certificates/{id}` | Certificate inventory | `certificate:read|write` |
| `POST /certificates/self-signed` | Generate self-signed (SAN + pin) | `certificate:write` |
| `POST /certificates/{id}/issue`, `POST /certificates/{id}/renew` | ACME issue/renew | `certificate:write` |
| `POST /certificates/{id}/deploy` | Deploy to instance/server | `certificate:write`, `instance:operate` |
| `POST /certificates/{id}/revoke` | Revoke record + remove from nodes (per policy) | `certificate:write` |
| `GET /certificates/{id}` | Metadata/fingerprint/expiry (never private key) | `certificate:read` |

### 4.8 Firewall and port allocations
| Method & path | Purpose | Permission |
|---|---|---|
| `GET /port-allocations`, `POST /port-allocations`, `DELETE /port-allocations/{id}` | Reserve/release ports/ranges | `firewall:write` or `instance:config:write` (server-scoped) |
| `GET/POST /firewall-rules`, `GET/PATCH/DELETE /firewall-rules/{id}` | H2MP-owned rule intents | `firewall:read|write` |
| `POST /firewall-rules/plan` | Compile + diff against observed node state | `firewall:read` |
| `POST /firewall-rules/apply` | Apply planned rule set (operation) | `firewall:write` |
| `POST /firewall-rules/rollback` | Restore previous snapshot | `firewall:write` |

### 4.9 Monitoring, alerts, notifications, jobs
| Method & path | Purpose | Permission |
|---|---|---|
| `GET /metrics/query` (`metric`, `server_id`, `instance_id`, `from`, `to`, `step`) | Query time series | `monitoring:read` |
| `GET /servers/{id}/metrics` | Snapshot for dashboard | `monitoring:read` |
| `GET /alerts`, `GET /alerts/{id}`, `POST /alerts/{id}/ack`, `POST /alerts/{id}/silence`, `POST /alerts/{id}/resolve` | Alert lifecycle | `monitoring:read` / `alert:write` |
| `GET/POST /alert-rules`, `GET/PATCH/DELETE /alert-rules/{id}` | Threshold/event rules | `alert:write` |
| `GET/POST /notification-channels`, `GET/PATCH/DELETE /notification-channels/{id}`, `POST /notification-channels/{id}/test` | Delivery channels (secrets write-only) | `notification:read|write` |
| `GET/POST /jobs`, `GET/PATCH/DELETE /jobs/{id}`, `POST /jobs/{id}/run`, `GET /jobs/{id}/runs` | Scheduled jobs and history | `job:read|write` |
| `GET /system/health` | CP liveness/readiness (no secrets) | unauthenticated minimal (status only) or internal |

### 4.10 Backups, restores, updates, operations, audit, system
| Method & path | Purpose | Permission |
|---|---|---|
| `GET/POST /backups`, `GET /backups/{id}`, `DELETE /backups/{id}` | Create/list/delete encrypted backups (create returns operation) | `backup:read|create|delete` |
| `POST /backups/{id}/verify` | Integrity/decryption verification (needs recovery key? verify manifest+checksum without decrypt; full test restore optional) | `backup:read` |
| `POST /backups/{id}/restore` | Restore preview/plan → `202` restore operation | `backup:restore` (requires typed confirmation + recovery key material) |
| `GET /restore-operations`, `GET /restore-operations/{id}` | Restore history/status | `backup:read` |
| `GET /operations`, `GET /operations/{id}`, `POST /operations/{id}/cancel`, `POST /operations/{id}/retry` | Task status/cancel/retry | `operations:read` / `operations:write` (mapped to resource permission) |
| `GET /updates`, `POST /updates/plan`, `POST /updates/apply` | Signed update plan/apply (waves in centralized) | `update:read|apply` |
| `GET /system/info` | Version, profile, schema version | authenticated (minimal public health separate) |
| `GET /settings`, `PATCH /settings` | Installation/tenant settings, TLS config metadata | `settings:write` |
| `GET /settings/security-posture` | Hardening checks/warnings | `settings:write`/`server:read` |
| `GET /openapi.json` | OpenAPI 3.1 contract | authenticated or public (deployment choice; no secrets) |

## 5. Representative request/response examples

### 5.1 Create and apply config
```http
PUT /api/v1/instances/019a.../config HTTP/1.1
If-Match: "11"
X-CSRF-Token: ...
Content-Type: application/json

{
  "listen": ":443",
  "tls": {"sniGuard": "strict", "cert": "/etc/h2mp/instances/019a.../tls/fullchain.pem", "key": "/etc/h2mp/instances/019a.../tls/privkey.pem"},
  "auth": {"type": "http", "http": {"url": "https://127.0.0.1:2xxxx/auth", "insecure": false}},
  "quic": {"initStreamReceiveWindow": 8388608},
  "obfs": {"type": "salamander", "salamander": {"password": "•••• (write-only)"}},
  "trafficStats": {"listen": "127.0.0.1:9xxx", "secret": "write-only"},
  "masquerade": {"type": "string", "string": {"content": "OK", "statusCode": 200, "headers": {}}}
}
```
`200` → `{ "revision": {"id":"019b...","generation":12,"status":"validated","config_sha256":"...","validation":{"valid":true,"warnings":[]}} }`.
`POST /instances/019a.../config/apply` with `Idempotency-Key: 7f2...` → `202 { "operation_id": "...", "status": "queued" }`.
`GET /operations/{id}` → `{ "status":"succeeded", "type":"config.apply", "target":{"type":"instance","id":"019a..."}, "result":{"generation":12,"observed_config_sha256":"...","health":"ok"} }`.

### 5.2 Create user + subscription
`POST /api/v1/users` `{ "username":"alice", "access_profile_id":"...", "expires_at":"2027-01-01T00:00:00Z", "traffic_quota":{"period":"monthly","limit_bytes":107374182400,"action":"disable"} }` → `201` with `{id, username, status, credential:{version:1, secret_shown_once:"..."}, ...}` (proxy secret shown once; audited; never logged).
`POST /api/v1/subscriptions` `{ "user_id":"...", "formats":["uri","clash","singbox"] }` → `201 {id, url_path:"/sub/v1/<token>", expires_at, ...}` (token shown once; rotate endpoint re-issues).

### 5.3 Validation error
`422 application/problem+json` `{ "status":422, "code":"validation_failed", "title":"Configuration validation failed", "errors":[{"path":"tls.insecure","code":"forbidden","message":"insecure TLS is not allowed for managed instances."}], "request_id":"req_..." }`.

### 5.4 Secret handling in output
`GET /instances/{id}/config` returns config with `"obfs": {"type":"salamander","salamander":{"password":"<redacted>","has_password":true}}`, `trafficStats.secret` redacted. Only write endpoints accept secret values; update without secret field preserves existing secret (explicit `rotate` operation changes it).

## 6. Pagination, filtering, sorting

- Request: `GET /api/v1/users?status=active&q=alice&limit=50&cursor=eyJ...`
- Response: `{ "items":[...], "next_cursor":"eyJ..." }`; `next_cursor: null` when exhausted.
- Cursor is opaque signed/encoded `(created_at,id)` and bound to query filters/tenant/principal; tampering → `400 invalid_cursor`. Cursors expire (e.g. 24 h) or remain valid until data changes semantics; stable ordering avoids duplicates/skips.
- Search `q`: escaped `ILIKE`/`LIKE` on allowlisted username/display_name/name fields; never interpolated into SQL; no cross-tenant wildcard leaks.

## 7. Rate limiting and abuse controls

| Scope | Baseline policy (configurable) | Key |
|---|---|---|
| Login | Per IP + per account (e.g. 10 attempts / 15 min, exponential delay/lockout; generic errors) | trusted proxy IP chain config, account |
| TOTP verify | Per pending challenge/account (e.g. 5 attempts, single-use challenge) | account/challenge |
| Password reset/change | Authenticated + re-auth; rate limited | account |
| Public subscription | Per token + IP (e.g. 60 req/min burst, configurable) | token hash/IP |
| Portal | Per portal session/IP | session |
| API keys | Per key + route class; headers returned | key id |
| Agent endpoints | Per agent (heartbeat/poll/result/usage separate limits) | agent id/cert |
| Webhooks/notifications | Global egress concurrency + per-channel rate/backoff | channel |
| General API | Default per principal (e.g. 600 req/min; heavy endpoints lower) | principal |

- Trusted proxy configuration: `X-Forwarded-For` accepted only from configured proxies; otherwise use peer address. Never key rate limits on request-body fields like Hysteria `addr` (`#2 §4 item 4`, `ZP-11`, `BLZ-10`).
- Limits are enforced at CP and also locally at Agent for auth/stats.

## 8. Versioning and compatibility

- `/api/v1` remains stable for additive changes (new optional fields/resources). Clients must ignore unknown fields; enum additions are documented with a capability/meta endpoint.
- Breaking changes require `/api/v2` (or major media type) with a documented migration window; deprecated fields/resources return `Deprecation`/`Sunset` headers and are announced in release notes.
- Agent protocol versioned separately (`protocol_version` major.minor + `capabilities`; see `agent-protocol.md` §10).
- Database migrations are independent of API version; OpenAPI spec is versioned with build and checked in CI (contract tests).
- Subscription formats may evolve independently; format response includes only fields compatible with target clients; format fixtures validated in CI (`#11` positive pattern).

## 9. CLI mapping to the same API/business logic

The `h2mp` CLI is a thin client. Remote mode calls `/api/v1` with session or API key; local standalone mode calls the same API over the local control socket/loopback (or invokes the same application service interfaces for `init`/`doctor`/break-glass only, under explicit local authorization). All commands support `--context`, `--output table|json`, `--yes`/typed confirmations, stable exit codes mapped from problem `code`.

| Command group | API operations | Notes |
|---|---|---|
| `h2mp init` | installation bootstrap (local-only, not an HTTP admin endpoint) | Runs after installer; creates tenant/admin or uses installer token; prints one-time secret to TTY |
| `h2mp status`, `h2mp doctor` | `GET /system/info`, `GET /system/health`, diagnostics endpoints | `doctor` collects redacted checks; exit codes for scripts |
| `h2mp server list|add|show|remove` | `/servers`, enrollment-tokens | `add` prints enrollment token once/instructions; `--wait` polls health |
| `h2mp instance list|create|show|apply|start|stop|restart|delete` | `/instances`, `/config`, actions | `apply -f config.yaml` saves draft + validates + applies with `Idempotency-Key`; `--wait` polls operation |
| `h2mp config validate|diff|show|rollback` | `/instances/{id}/config/*` | Uses same validation/diff service |
| `h2mp user list|create|show|update|disable|enable|delete|rotate-credential|kick` | `/users` | Secret output only on create/rotate; never in history/logs |
| `h2mp subscription show|rotate|render` | `/subscriptions` | `render` prints URI/YAML/JSON or QR |
| `h2mp cert list|issue-self-signed|issue-acme|renew|deploy|show` | `/certificates/*` | Private key never printed |
| `h2mp firewall plan|apply|show|rollback` | `/firewall-rules/*` | Shows diff before apply |
| `h2mp backup create|list|verify|restore` | `/backups/*` | Recovery key via env/tty/file descriptor, not argv (avoid `ps` exposure) |
| `h2mp update check|plan|apply` | `/updates/*` | `--wait`; waves in centralized |
| `h2mp operation list|show|cancel|retry` | `/operations/*` | JSON output for automation |
| `h2mp audit list` | `/audit-events` | Filters by actor/action/resource/time |
| `h2mp apikey create|list|rotate|revoke` | `/api-keys/*` | Key printed once; permissions subset enforced |
| `h2mp job list|run` | `/jobs/*` | Manual run audited |
| `h2mp notify test` | `/notification-channels/{id}/test` | No secrets in output |

## 10. Test and verification requirements (for later phases)

- OpenAPI schema generated from code and validated; every route has contract tests for success and each error family.
- Authorization matrix tests: every endpoint × role/scope/tenant; cross-tenant returns 404; missing CSRF/Origin rejected for cookie auth; API key scope enforced; replay of session token refused.
- Idempotency tests: duplicate `Idempotency-Key` same body returns identical response/operation; different body → 409; concurrent duplicate creates one resource.
- Pagination stability under inserts/deletes; cursor tamper/expiry; max page limits.
- Validation error path tests for config/user/cert/firewall; no stack traces or secrets.
- Rate limit tests including proxy header trust boundaries.
- Subscription tests: disabled/expired user returns no config; rotated token invalid; formats parse in fixture clients; headers sanitized; `Cache-Control`/`Referrer-Policy` correct.
- CLI contract tests verifying CLI calls same service/API and produces identical audit/task records to UI.
