# M9 Backend Architecture (Extended Professional Management Platform)

## 1. Scope and constraints

M9 adds the backend services required by the embedded control-plane SPA without changing M0–M8 contracts: identity/RBAC/audit, privilege separation, accounting/quota/subscription semantics, tenant isolation, public `/sub/v1` delivery and pinned Core `v2.14.1` remain intact. The expanded M9 scope was explicitly authorized in `research/m9-preflight-report.md`; M10–M13 work is not implemented here.

All M9 state lives in the existing SQLite/PostgreSQL store under migration `0008_m9_platform`, reuses existing `monitoring_metrics`, `alerts`, `scheduled_jobs`, `backups` and `restore_operations` tables where appropriate, and stores allowlisted M9 system settings in `tenants.settings` under the `m9` object. Services are in `internal/app`, persistence adapters in `internal/store/{sqlite,postgres}`, HTTP handlers in `internal/api`, and the embedded SPA in `internal/web`.

## 2. Service inventory

| Service / file | Responsibility |
|---|---|
| `internal/app/platform.go` | Dashboard preference + saved views CRUD, user groups/members, user notes, flattened user detail, merged timeline, bulk user preview/execute, CSV/JSON import/export with injection guard, permission-aware global search, M9 system settings validation, built-in config templates, security dashboard, `SystemInfo` (build, deployment mode, database, schema, core versions, Go dependency summary, subsystem health). |
| `internal/app/dashboard.go` | Real dashboard aggregation across users, subscriptions, instances, traffic buckets, monitoring metrics, alerts, operations, audit, gaps, quotas and server health; deterministic time ranges and previous-period comparison; permission-aware sections. |
| `internal/app/plans.go` | Subscription plan CRUD/duplicate/validate/apply; subscription analytics from hourly delivery counters and audit events; expiry forecast; bulk subscription preview/execute; delivery-stat hooks wired into `DeliverSubscription` and `DeliverSubscriptionQR`. |
| `internal/app/analytics.go` | Traffic analytics totals/rates/series/rankings/server comparison/heatmap; deterministic linear forecast with explicit assumptions; explainable anomaly buckets; per-quota forecast; reconciliation summary from real gaps/conflicts/checkpoints. |
| `internal/app/monitoring.go` | Local collector orchestration, snapshot/metric query, periodic `Tick`, per-tenant automation initialization and default rule/job seeding. |
| `internal/app/alerts.go` | Alert rule CRUD, alert listing/detail, read/dismiss/ack/silence/resolve lifecycle, deterministic evaluator (categories resource/traffic/quota/expiry/health/accounting/operations/security), open-fingerprint dedupe + cooldown, no auto-punishment. |
| `internal/app/jobs_m9.go` | Operation template CRUD (typed allowlist), instance bulk preview/execute, scheduled job CRUD/cron+timezone validation, dry-run/run-now, due-job runner with DB lease and bounded runtime. |
| `internal/app/backup.go` | Encrypted SQLite control-plane backup create/list/get/delete/verify, restore preview, isolated restore into server-managed workspace with SQLite integrity/schema verification, restore history, scheduled automated backup, expired backup cleanup. |
| `internal/app/service.go` / `internal/server/server.go` | Wires the local monitor collector, backup/restore directories under the DB directory, request log buffer, and a bounded 15-second automation ticker (tenant automation init, monitoring tick, due jobs). |
| `internal/schedule/cron.go` | Self-contained 5-field cron parser with ranges/lists/steps, weekday handling, IANA timezone validation (embedded tzdata) and next-run computation. |
| `internal/monitor` | Bounded non-root local collector. Linux reads `/proc/stat`, `/proc/meminfo`, `/proc/loadavg`, `/proc/uptime`, `/proc/net/dev` and `statfs("/")`; CPU delta requires a previous sample. Non-Linux platforms report unsupported metric names explicitly and never fabricate values. |
| `internal/backup/archive.go` | Versioned archive format (`H2MPBK1\n`), JSON manifest, AES-256-GCM payload encryption, SHA-256 archive/plaintext checks, inspect/decrypt/restore write helpers. |
| `internal/crypto/backup_key.go` | Argon2id recovery-key derivation (64 MiB, 2 iterations, 1 lane, 16-byte salt, 32-byte key), HMAC-SHA-256 master-derived automated archive key, non-secret key/recovery fingerprints. |
| `internal/logging/buffer.go` | Bounded (default 500, max 5000) thread-safe in-process log ring with redaction; API handler writes structured request entries (path redacted for `/sub/v1/...`). |
| `internal/api/handlers_m9.go`, `handlers_m9_ops.go` | HTTP adapters, validation/query allowlists, RFC 9457 problem mapping, RBAC/tenant enforcement via `Authorize`, audit calls. |

## 3. Data and tenancy rules

- Every tenant-owned M9 repository method takes `domain.TenantScope` and filters `tenant_id`; cross-tenant reads/writes return 404 semantics.
- Groups, notes, saved views, dashboard preferences, plans, alert rules/alerts, operation templates, scheduled jobs and backups are tenant-scoped. Saved views/dashboard preferences are per-administrator within the tenant.
- Groups are organizational labels only; authorization remains the M2 RBAC permission catalogue. Group membership never grants access.
- Delivery statistics are aggregate hourly counters only (`subscription_id`, `format`, `outcome`, `hour`, `count`); no IP, user agent, token or per-request rows.
- Bulk/import operations validate each item individually and report per-item results; partial failures are explicit and audited. There is no arbitrary SQL/usage-edit endpoint.

## 4. Background runtime

`server.New` creates a context-bounded goroutine ticker (15-second interval) that:

1. discovers active tenants and idempotently initializes default M9 automation (safe default alert rules and scheduled jobs) if missing;
2. runs monitoring collection when enabled and bounded by settings/retention;
3. claims and executes due scheduled jobs using the existing DB-backed job/lease model and allowlisted kinds (`alert_eval`, `quota_sweep`, `expiry_sweep`, `health_check`, `backup`, `retention`).

Jobs run server-side only through approved service calls; there is no shell, command, script, URL or user-code execution. A job lease is bounded so a crashed process cannot hold it forever.

## 5. Backup/restore model (summary)

Manual backups use Argon2id + AES-256-GCM with an operator recovery key that is never stored or logged. Scheduled backups use the HMAC-derived master-key archive key and require the same master key for restore. Restore decrypts into an isolated server-managed workspace and verifies SQLite integrity and schema; it does not overwrite the live database in-process (`live_cutover:false`). PostgreSQL backup and live cutover remain M11/M12. Full details: `docs/m9-backup-restore.md`.

## 6. Extension points and explicit non-goals

- **Approval workflow** is not implemented. Operation templates/bulk endpoints are structured so a future approval gate can wrap preview/execute with a request record, policy check and approver identity; see `future-platform-capabilities.md` F-01 for API/backend/security/acceptance criteria.
- **External notification channels** are not implemented; alerts are in-app only (F-02).
- **Remote monitoring/agents/multi-server** are not implemented (F-04/F-06).
- **PostgreSQL/live DR cutover and node backups** are not implemented (F-03).
- **Log streaming/filesystem log access** is not implemented; the viewer is a bounded redacted in-process ring (F-08).

## 7. Security properties

- All new routes go through the existing API middleware (cookie session + CSRF/Origin, API key scopes, rate limits, request IDs, problem responses, audit). New permissions used are existing M2 catalogue permissions (`settings:write`, `backup:*`, `job:*`, `alert:write`, `monitoring:read`, `diagnostics:read`, `operations:write`, etc.).
- Secrets/recovery keys are write-only; responses, logs, audit metadata and exports are redacted. `TestM9RBACSecretHandlingAndRecoveryKeyRedaction` asserts canaries do not appear in responses/logs/audit.
- Alert rules and job kinds are closed allowlists; arbitrary commands/URLs/scripts are rejected with 422.
- Public `/sub/v1` behavior and token semantics are unchanged; M9 only records aggregate delivery counters and adds an authenticated admin QR preview route.