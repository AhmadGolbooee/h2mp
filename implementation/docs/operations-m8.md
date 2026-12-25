# M8 Operations Notes (API, CLI, Subscriptions, Upgrade)

## 1. Deployment prerequisites

  Existing M0 M7 control plane (`h2mp server`), SQLite or PostgreSQL database, master key file, pinned Core/Agent/authd/helper as before.
  M8 adds no new service/unit/socket. `h2mp` CLI binary is built alongside `h2mp server`/helper/Agent/authd (`scripts/build.ps1`, `scripts/build.sh`).
  `GET /api/v1/openapi.json` publishes the M8 OpenAPI 3.1 document (`info.version=1.0.0 m8`).

## 2. Upgrade and rollback

1. Stop the control plane (`h2mp server`) and take a database backup (existing SQLite `VACUUM INTO`/file copy or PostgreSQL backup procedure).
2. Start the M8 control plane. On startup it applies forward only migration `0007_subscription_version` (SQLite/PostgreSQL), adding `subscriptions.updated_at` (backfilled from `created_at`) and `subscriptions.version` (default 1, check >= 1). Migrations 0001 0006 are unchanged; checksum verification applies.
3. Existing M0 M7 rows and subscriptions remain valid; `updated_at` equals `created_at` and `version=1` for existing subscriptions.
4. Rollback is by restoring the pre upgrade database backup and running the previous binary; the migration is not reversed in place. M8 code does not write columns that older binaries cannot read, but restoring the backup is the supported rollback path.
5. SQLite backup/restore of an upgraded v7 database is covered by `TestSQLiteM8MigrationUpgradeAndBackupRestore`; PostgreSQL M7 >M8 upgrade is covered by `TestPostgresM8MigrationUpgradeFromM7` (run under WSL/PostgreSQL 16.2 in `scripts/m8 linux tests.ps1`).

## 3. Subscription/API operations

  Public subscription URL base: the API returns a relative `url_path` (`/sub/v1/<token>`); operators compose it with their public HTTPS base URL/reverse proxy. The control plane must be reachable over HTTPS for real clients; no token is placed in query strings or cookies.
  Reverse proxies must not log URL paths containing `/sub/v1/<token>` (the control plane redacts its own request logs/problem instances; proxy access logs are outside its control). `Cache Control: no store` and `Referrer Policy: no referrer` are set on responses.
  Public rate limiting defaults to 60 requests/60 s per token hash + resolved client IP. Configure trusted proxies (`  trusted proxy`) before relying on `X Forwarded For`; otherwise the peer address is used. Adjust limits via `api.Config.PublicSubscriptionRateLimit/Window` in code/server embedding (no new CLI flag in M8).
- Subscription tokens are stored as prefix + keyed HMAC for verification plus an envelope-encrypted ciphertext for authenticated Web Panel/API link display. Legacy subscriptions created before encrypted token storage show no link until rotated once (`h2mp subscription rotate --id <id>`); old token stops working immediately after rotation.
  A user has at most one active subscription; creating while active returns 409. Revoked subscriptions are retained for audit/history; no purge job exists in M8.
  Public delivery fails closed (generic 404) when the subscription is revoked/expired, user is disabled/expired/deleted/quota_exceeded, blocking quota is exhausted or zero, `notify_only` quota is not blocking, an open accounting gap affects the user/linked instances, no linked/eligible instance exists, or no recoverable proxy credential exists. Resolve gaps or re enable/rotate credentials to restore delivery.
  Human password `userpass` credentials cannot be rendered; use generated credentials or rotate to a generated credential.
  QR generation is local (`rsc.io/qr`); no outbound network calls. Public QR endpoint is rate limited with the same token+IP limiter.

## 4. CLI operations

  First use: `h2mp auth login   url https://cp.example:443   username owner   password env H2MP_PASSWORD` (or `  password fd`/stdin/TTY), optionally `  context <name>   tenant slug <slug>   ca file <pem>`.
  For automation prefer API keys: create with `h2mp apikey create   name ci   scopes subscription:read,...   secret fd 3` (or via API), then set `H2MP_TOKEN`/`H2MP_API_KEY` or context `token_env`/`token_file` (mode `0600`). API keys are never stored in the context file.
  Context file is `<config dir>/h2mp/config.json` (override `H2MP_CONFIG`); session files under `<config dir>/h2mp/sessions/<context>.json`; both mode `0600` on POSIX. `h2mp auth logout` removes the session file.
  `h2mp init   db ...   master key ... [  secret fd N]` is local only bootstrap; without `  secret fd` it requires TTY stdin/stdout and writes the one time password only to the TTY. It refuses to overwrite an existing installation.
  `h2mp status` / `h2mp doctor` provide redacted health/configuration checks (exit 1 on failure).
  `h2mp config diff/validate` send config files (JSON or YAML) to the API; config files may contain Core secrets (e.g., auth password) and should be protected locally. API responses are redacted.
  Destructive commands require `  yes` non interactively; `  wait` polls enqueued operations.
  Deferred commands (`cert`, `firewall`, `backup`, `update`, `job`, `notify`, `server add`) intentionally exit 2 with a deferred message.

## 5. Local server/system health

  `GET /api/v1/servers*` exposes only the local Mode A server/Agent identity and health counts; remote server management remains M12.
  `GET /api/v1/system/health` is authenticated and returns status/version/schema/bootstrapped/database/local server summary without secrets. `/healthz` and `/readyz` remain public liveness/readiness probes.

## 6. Safe instance decommission

  `DELETE /api/v1/instances/{id}` (CLI `instance delete   id <id>   yes`) is a synchronous safe decommission for stopped/failed instances only: sets `decommissioned`, disables the instance, releases its adapter port allocation, triggers authd sync, audits `instance.decommissioned`. Running/provisioning/degraded instances return 409; stop first.
  Full unit/file removal and remote decommission orchestration remain M11/M12; the API/CLI deliberately do not fake asynchronous deletion.

## 7. Testing/verification commands

  Windows CI: `implementation/scripts/ci.ps1` (gofmt, vet, full tests, race attempt, fuzz seed, static/constraint/secret/provenance checks, build, M0 acceptance).
  M8 Linux integration: `implementation/scripts/m8 linux tests.ps1` (Linux `h2mp` smoke, CLI POSIX mode/integration tests, clientconfig fixtures/QR, API M8 tests, SQLite M7/M8 migration/backup/contracts, PostgreSQL 16.2 contract suite incl. M8 migration).
  Regression: existing `m3` `m7` Linux scripts and Windows full suite cover prior milestones; `research/m8 evidence/README.md` records exact results.
  Race detector: `CGO_ENABLED=1 go test  race ./...` is **NOT VERIFIED** on the current Windows/WSL hosts (no GCC/CGO); no pass is claimed.
