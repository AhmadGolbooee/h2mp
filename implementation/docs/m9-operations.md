# M9 Operations, Operation Templates, Scheduled Jobs and Bulk Actions

## 1. Operation templates

  Reusable typed templates stored in `operation_templates` per tenant: name, description, operation type from the existing allowlisted operation catalogue, validated parameters object/schema, enabled flag, version.
  Templates are validated before save and never accept arbitrary commands, shell fragments, URLs or code. They are configuration templates for existing approved operations (instance start/stop/restart/config apply etc.), not a remote execution mechanism.
  CRUD is audited and versioned; delete is soft (`deleted_at`).
  UI: `OperationsView.vue` shows operation history/tasks and template management; instance detail pages expose operation status/history.

## 2. Scheduled jobs (`scheduled_jobs`)

  Allowlisted kinds only: `alert_eval | quota_sweep | expiry_sweep | health_check | backup | cert_renew | retention` (M13 adds `cert_renew`; `update_check` remains disabled).
  Schedule is a 5 field cron expression (`minute hour day of month month day of week`) validated by `internal/schedule`, plus an IANA timezone validated with embedded tzdata. Invalid cron/timezone/kind or unknown payload fields are rejected with 422.
  Payload is a bounded JSON object with kind specific allowlisted parameters; no command/script/URL execution.
  Server runtime uses a bounded 15 second ticker that claims due jobs using the existing DB backed lease model (no double run across ticks; expired leases recover). Jobs execute existing approved service functions only.
  `POST /api/v1/scheduled jobs/{id}/run?dry_run=true` computes next run without executing; a real run executes immediately and records `last_status`, `last_run_at`, `last_error` (redacted). Due run history uses the existing operation/task and audit mechanisms.
  Default safe jobs are seeded idempotently per active tenant at automation initialization (periodic alert evaluation, quota/expiry sweeps, health/metrics collection, retention cleanup, scheduled backup and M13 `cert_renew`).
  UI: `JobsView.vue` lists jobs with kind/schedule/timezone/next run/last run/lease/enabled, create/edit modal with allowlisted kind select and cron/timezone fields, enable/disable, dry run, run now and delete confirmation.

## 3. Bulk operations

  **Users:** preview/execute `enable | disable | delete | set_profile`; per item validation and results, audited.
  - **Subscriptions:** preview/execute `rotate | revoke | set_expiry | clear_expiry`; generated links are returned in the result and stored as encrypted ciphertext (never plaintext) so administrators can view them later.
  **Instances:** preview/execute allowlisted bulk actions via `POST /api/v1/operations/bulk/preview|execute`.
  All bulk endpoints return per item `ok`/`error` and never hide partial failures; preview is side effect free.

## 4. Approval workflow extension point (not implemented)

M9 does **not** implement an approval queue. The clean extension point is a future middleware/service wrapper around `PreviewBulk*`/`ExecuteBulk*`, `RunScheduledJobNow` and restore execution:

1. Preview/execute requests create an immutable approval request (`requester`, `tenant`, `action`, `targets`, `payload_hash`, `risk_level`, `expires_at`) instead of executing directly when policy requires approval.
2. An approver with a dedicated permission (`approval:decide`) and a different principal from the requester approves/rejects with reason; self approval is denied.
3. Execution consumes the approval exactly once with idempotency and audit; expired/revoked approvals fail closed.
4. Scheduled jobs that require approval stay paused until an approved request is attached.

See `future platform capabilities.md` F 01 for full API/backend/security/open decisions/acceptance criteria.

## 5. Verification

  API tests cover scheduled job allowlist rejection (`shell`), invalid cron/timezone, dry run no side effect, real run of `alert_eval` and `backup` kinds with lease/status, operation template/instance bulk routes, and tenant isolation/RBAC.
  `internal/schedule/cron_test.go` covers ranges/steps/lists, weekday/year rollover, timezone and invalid expressions.
  Playwright verifies the Scheduled jobs page and alert rule/job driven UI flows; Linux WSL runs cron and API/app tests.
  Limitations: no arbitrary job code, no distributed queue/worker fleet, no approval workflow, no user facing retry backoff editor beyond lease/next run semantics; full job durability/disk full behavior remains G C19/M11 scope.
