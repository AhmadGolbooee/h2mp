# M9 API Additions (Extended Professional Management Platform)

All M9 endpoints are additive under `/api/v1`; the public `/sub/v1` contract is unchanged except for an authenticated admin QR helper. They reuse the M2 middleware (session cookie + CSRF/Origin for unsafe methods, scoped Bearer API keys, service-layer `Authorize`, tenant scope taken only from the principal, RFC 9457 problems, idempotency replay, audit) and the M8 pagination/CSP/redaction rules. No `/api/v2` exists. The OpenAPI 3.1 document (`GET /api/v1/openapi.json`) is generated from the registered route table and advertises version `1.0.0-m9`, tags, operationIds, allowlisted query parameters and request-body schema references; unpublished secrets are never part of metadata schemas.

## 1. Dashboard, preferences, saved views, search

| Method | Path | Permission / behaviour |
|---|---|---|
| `GET` | `/api/v1/dashboard?range=today\|yesterday\|7d\|30d\|current_month\|previous_month\|custom&from&to` | Any authenticated principal. Real aggregates from existing M6/M7/M8 data: users, subscriptions, instance health, traffic, resource metrics, alerts, recent operations/audit, gaps, quota status, server health and comparison values. Invalid ranges yield 422. |
| `GET`/`PUT` | `/api/v1/preferences/dashboard` | Per-administrator widget visibility/order, hidden widgets, default range and refresh seconds (5–600). Writes validated and audited. |
| `GET`/`POST` | `/api/v1/saved-views?resource=users\|subscriptions\|alerts` | Per-administrator named views with filters, sort, columns and page size. Maximum 100 views per administrator; default view uniqueness is enforced transactionally. |
| `PATCH`/`DELETE` | `/api/v1/saved-views/{id}` | Owner-only; versioned `If-Match` for PATCH; delete is idempotent for the same administrator. |
| `GET` | `/api/v1/search?q=...&limit=...` | Permission-aware, tenant-scoped search over users, subscriptions, instances, local servers, operations and audit events. Query length 2–100, bounded result count, no cross-tenant leakage; empty resource types are omitted from results. |

## 2. Advanced user management

| Method | Path | Behaviour |
|---|---|---|
| `GET` | `/api/v1/users?group_id=...` | Existing paginated list gains an organizational group filter. |
| `GET` | `/api/v1/users/{id}/detail` | Flattened `user` (including credential metadata), groups, notes, subscription, quotas, usage, linked instance IDs, recent operations/audit and online-session evidence. |
| `GET` | `/api/v1/users/{id}/timeline` | Merged internal notes + audit events for the user, newest first. |
| `GET`/`POST` | `/api/v1/users/{id}/notes` | Internal notes; body 1–4000 chars. Notes are not authorization input. |
| `PATCH`/`DELETE` | `/api/v1/users/{id}/notes/{note_id}` | Versioned edit and hard delete of the note; both audited. |
| `GET`/`POST` | `/api/v1/user-groups` | Organizational groups (name/description); not an RBAC boundary. |
| `GET`/`PATCH`/`DELETE` | `/api/v1/user-groups/{id}` | Versioned update/delete; membership links are removed on delete while users/access profiles are unchanged. |
| `GET`/`PUT` | `/api/v1/user-groups/{id}/members` | Read/replace membership with user IDs; all IDs validated in tenant scope. |
| `POST` | `/api/v1/users/bulk/preview` | Dry-run `enable\|disable\|delete\|set_profile`. Returns per-user allowed/status/error; no mutation. |
| `POST` | `/api/v1/users/bulk/execute` | Executes the same allowlisted action with per-item results and audit; partial failures are reported, never hidden. |
| `POST` | `/api/v1/users/import/preview` | Dry-run CSV/JSON rows (max 500); validates usernames, profile IDs, statuses, tags and expiry. |
| `POST` | `/api/v1/users/import/execute` | Executes import with one-time generated secrets in the response. CSV formula injection (`=`, `+`, `-`, `@`) is neutralized for exports; import rejects unsafe usernames/fields. |
| `GET` | `/api/v1/users/export?format=csv\|json&fields=...` | Allowlisted fields only. Secrets, credential material, password hashes and tokens are not exportable; an explicit `secret` field yields 422. |

For `PATCH` note/group endpoints, a stale/missing `If-Match` returns 412. Cross-tenant IDs return 404. Bulk/import are not arbitrary SQL/usage editing endpoints: only the documented action enum and validated user fields are accepted.

## 3. Subscription plans, analytics, forecast and bulk

| Method | Path | Behaviour |
|---|---|---|
| `GET`/`POST` | `/api/v1/subscription-plans` | Reusable, non-billing plan templates: access profile, formats, expiry days, quotas. Create is validated and audited. |
| `GET`/`PATCH`/`DELETE` | `/api/v1/subscription-plans/{id}` | Versioned CRUD; delete is soft (`deleted_at`) and refuses current use if referenced. |
| `POST` | `/api/v1/subscription-plans/{id}/duplicate` | Copies a plan under a new name; no subscriptions are affected. |
| `POST` | `/api/v1/subscription-plans/{id}/validate` | Returns deterministic `valid`/errors without mutating. |
| `POST` | `/api/v1/subscription-plans/{id}/apply` | Applies plan defaults to one user: replaces quotas, creates/updates the active subscription and returns `quotas_replaced`/`subscription_updated`. Audited; no billing. |
| `GET` | `/api/v1/subscriptions/analytics?from&to` | Delivery success/denied/rotation/revocation counters, active/expiring/expired counts, hourly success series and format usage. Only aggregate counters are stored. |
| `GET` | `/api/v1/subscriptions/forecast?user_id` | Deterministic expiry forecast and renewal status for one user; invalid/missing user is 404/422. |
| `POST` | `/api/v1/subscriptions/bulk/preview` | Dry-run `rotate\|revoke\|set_expiry\|clear_expiry`; returns one-time token previews only for rotate/set_expiry. |
| `POST` | `/api/v1/subscriptions/bulk/execute` | Executes the allowlisted action with per-item results and one-time secrets shown once. |
| `GET` | `/api/v1/subscriptions/{id}/render/qr?format=png\|svg&size=...` | Authenticated QR preview/download using the same renderer as public delivery; no token is returned. |

Delivery analytics store only `(tenant_id, subscription_id, format, outcome, hour, count)`; no raw IP, user agent, token or per-request record is retained. Rotation/revocation counts are derived from immutable audit events.

## 4. Traffic analytics, anomaly explanations and reconciliation

| Method | Path | Behaviour |
|---|---|---|
| `GET` | `/api/v1/analytics/traffic?from&to&granularity&user_id&instance_id&server_id&anomaly_ratio&min_bytes` | Totals, upload/download, peak/average/current rates, day/hour series, top users/instances, server comparison, heatmap and deterministic linear forecast (`is_estimate:true`, documented assumptions). |
| `GET` | `/api/v1/analytics/quota-forecast?user_id` | Per-quota remaining bytes, 7-day average/day, estimated exhaustion time and estimate flag; insufficient recent data yields `is_estimate:false` rather than fabricated numbers. |
| `GET` | `/api/v1/accounting/reconciliation?limit` | Counts and lists open gaps/offline conflicts/checkpoint state; missing bytes are never displayed as zero. |
| `GET` | `/api/v1/usage/export` | Existing M7 CSV/JSON export reused by analytics UI. |

Anomalies are returned in the `anomalies` array of `/analytics/traffic`: explainable buckets whose bytes exceed `anomaly_ratio` × recent baseline and `min_bytes`, including baseline, ratio, bucket and contributing user/instance where available. No opaque ML ranking is used. Thresholds are bounded (`anomaly_ratio` 1.5–100, `min_bytes` ≥ 1); invalid values are 422. Forecast assumes similar future usage and never claims exactness.

## 5. Monitoring and metrics

| Method | Path | Behaviour |
|---|---|---|
| `POST` | `/api/v1/monitoring/collect` | Runs one bounded, non-root local collector sample (Linux `/proc` + `statfs`; other platforms report unsupported metric names explicitly). |
| `GET` | `/api/v1/monitoring/snapshot?server_id` | Latest sample, staleness, duration, supported/unsupported metrics and instance totals. Local server only in M9. |
| `GET` | `/api/v1/metrics/names?server_id` | Known metric names. |
| `GET` | `/api/v1/metrics/query?metric&metrics&server_id&instance_id&from&to&step&limit` | Recent samples for one or more allowlisted metrics; bounded retention and limit. |

Remote Agent/multi-server metrics remain M12; M9 never fabricates remote values.

## 6. Alert rules, alerts and in-app notifications

| Method | Path | Behaviour |
|---|---|---|
| `GET`/`POST` | `/api/v1/alert-rules` | Deterministic rule definitions: category `resource\|traffic\|quota\|expiry\|health\|accounting\|operations\|security`, metric/target, comparator, threshold, window/interval/cooldown, severity, enabled, parameters object. Validated ranges; no shell/URL/command execution. |
| `GET`/`PATCH`/`DELETE` | `/api/v1/alert-rules/{id}` | Versioned CRUD; delete is idempotent. |
| `POST` | `/api/v1/alerts/evaluate` | Runs due rules immediately; returns evaluated/fired counts. Non-fatal rule errors are reported, never auto-punish users. |
| `GET` | `/api/v1/alerts?status&severity&category&include_dismissed&limit&cursor` | Durable alerts with open fingerprint dedupe + cooldown. |
| `GET` | `/api/v1/alerts/{id}` | Alert detail including explainable details/fingerprint. |
| `POST` | `/api/v1/alerts/{id}/read` | Marks read for the current administrator. |
| `POST` | `/api/v1/alerts/{id}/dismiss` | Dismisses from the in-app notification center; evidence remains. |
| `POST` | `/api/v1/alerts/{id}/ack` | Acknowledges a firing alert (audited). |
| `POST` | `/api/v1/alerts/{id}/silence` | Silences until a future RFC3339 time (max bounded duration). |
| `POST` | `/api/v1/alerts/{id}/resolve` | Resolves with optional resolution/evidence; audited. |
| `GET` | `/api/v1/alerts/unread-count` | Bounded unread count for the notification bell. |

M9 baseline had in-app alerts only. M13 adds minimal external webhook channels via `/api/v1/notification-channels` (encrypted signing secret, SSRF/DNS-rebinding/redirect protections, retry/backoff/dead-letter, test-send, delivery history). Email/Telegram/full catalogue remain backlog; see `m13-hardening-implementation.md`.

## 7. Operation templates, scheduled jobs and bulk instance operations

| Method | Path | Behaviour |
|---|---|---|
| `GET`/`POST` | `/api/v1/operation-templates` | Allowlisted typed operation templates (start/stop/restart config apply etc.) with validated parameter schema, no arbitrary command/shell/URL. |
| `GET`/`PATCH`/`DELETE` | `/api/v1/operation-templates/{id}` | Versioned CRUD, soft delete. |
| `GET`/`POST` | `/api/v1/scheduled-jobs` | Allowlisted kinds only: `alert_eval\|quota_sweep\|expiry_sweep\|health_check\|backup\|cert_renew\|retention`; 5-field cron and IANA timezone validation; bounded payload. `update_check` remains disabled by default. |
| `GET`/`PATCH`/`DELETE` | `/api/v1/scheduled-jobs/{id}` | Versioned CRUD; delete stops future leases. |
| `POST` | `/api/v1/scheduled-jobs/{id}/run?dry_run=true` | Computes next run without executing; real run uses the DB lease/job model and returns status. |
| `POST` | `/api/v1/operations/bulk/preview` | Dry-run instance bulk actions from the existing allowlist. |
| `POST` | `/api/v1/operations/bulk/execute` | Executes with per-item results and audit. |

No arbitrary command, shell, job code or user-supplied URL is accepted. Approval workflow is not implemented; the clean extension point and acceptance criteria are documented in `future-platform-capabilities.md` (F-01).

## 8. Backups, verify and isolated restore

| Method | Path | Behaviour |
|---|---|---|
| `GET`/`POST` | `/api/v1/backups` | List/create control-plane SQLite backups. Manual create requires a write-only recovery key (12–1024 chars); the key is never stored, returned or logged. Scheduled backups use the master-derived archive key. |
| `GET`/`DELETE` | `/api/v1/backups/{id}` | Metadata-only lookup/soft delete; archive remains server-controlled. |
| `POST` | `/api/v1/backups/{id}/verify` | Structural hash check; with a key (or automated key mode) decrypts, verifies plaintext SHA-256 and SQLite integrity/schema. Wrong key returns `verified:false`, not an oracle. |
| `POST` | `/api/v1/backups/{id}/restore/preview` | Compatibility, key requirement/verification, checksum and impact; no mutation. |
| `POST` | `/api/v1/backups/{id}/restore` | Requires confirmation `RESTORE <id>`; decrypts into an isolated, server-managed workspace and verifies SQLite integrity/schema. It does **not** overwrite the live DB (`live_cutover:false`). |
| `GET` | `/api/v1/restore-operations` | Immutable restore history/status. |

PostgreSQL backup/live cutover/node backups are deferred to M11/M12; no endpoint claims complete disaster recovery.

## 9. Developer tools, settings and system information

| Method | Path | Behaviour |
|---|---|---|
| `GET` | `/api/v1/system/logs?level&q&from&to&limit&offset` | Bounded, redacted in-process ring (no filesystem access). Request logs redact token-bearing paths. |
| `GET`/`PATCH` | `/api/v1/system/settings` | Allowlisted M9 settings (monitoring, retention, alert interval, backup retention/cron, dashboard refresh) with validation and audit. |
| `GET` | `/api/v1/system/security` | Authentication health, failed logins, sensitive actions, API-key status, security alert counts and audit-chain integrity summary. |
| `GET` | `/api/v1/system/info` | Version/build metadata, deployment mode, database dialect/status, schema version, profile/timezone, retention defaults, pinned core versions, Go dependency summary and subsystem health. No environment variables or secrets. |
| `GET` | `/api/v1/config-templates` | Built-in approved config templates (`http-auth`, `password-auth`) only; no user-uploaded executable content. |
| `GET` | `/api/v1/openapi.json` | OpenAPI 3.1 discovery used by the API explorer. |

## 10. Errors, compatibility and security summary

- Shared errors: 400/422 malformed/unknown fields, invalid query/cursor, validation failures; 401 missing/invalid session or API key; 403 RBAC/CSRF/Origin denial; 404 missing or cross-tenant resources; 409 state conflicts (duplicate active subscription, revoke/rotate conflict, unsafe restore); 412 stale `If-Match`; 429 rate limit; 201/202/204 created/accepted/no content.
- Secrets are write-only and redacted from structured logs, audit metadata, API responses and exported data. Recovery keys are never persisted or logged.
- M8 endpoints and semantics are unchanged. M9 only adds routes and additive fields; all M8 OpenAPI parity, pagination, public-subscription and RBAC behavior remains covered by regression tests.
- `TestOpenAPISkeletonMatchesRegisteredRoutes` enforces route/operationId parity and no undocumented route drift; `TestM9*` suites cover tenant isolation, RBAC, redaction, restore, jobs, plans, alerts, analytics, monitoring, settings and developer tools on SQLite; the Linux WSL suite repeats the store/API/app/contract tests and PostgreSQL 16.2 migration/contracts.