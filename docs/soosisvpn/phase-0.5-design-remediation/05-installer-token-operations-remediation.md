# 05 — Installer, Bot Token and Operations Remediation (OPS)

> **Phase 0.7 authority note (normative):** Superseded/amended by `docs/soosisvpn/phase-0.7-final-design-remediation/06-bot-api-and-token-lifecycle-final-contract.md` §1–§2 (exact token/activation lifecycle incl `disabled`, validation/ciphertext, runtime-config/drain, rollback) and `07-installer-and-operations-final-contract.md` §1–§4 (systemd `StartLimit*` in `[Unit]`, exact PanelOnly/helper `tmpfiles.create`, full backup/no scrub, startup maintenance no retention purge, doctor/health schema). Phase 0.7 prevails.

**Status:** Normative design correction (amended by Phase 0.7); not implemented/tested/runtime verified. Supersedes conflicting Phase 0.3 `05` and Phase 0.4 findings OPS-01..09.

## 1. Bot token version and activation state machine (OPS-02)

### 1.1 Token statuses/transitions

`bot_token_versions.status` (doc 01 DDL) exact transitions:

| Status | Set when | Eligible runtime-config? | Allowed next |
|---|---|---|---|
| `pending_validation` | encrypted token row stored before/while `getMe` validation (network timeout/rate limit/5xx outcome) | never | `validated_pending_activation` (getMe success), `failed` (invalid token/4xx/401/403), `revoked` (admin purge) |
| `validated_pending_activation` | `getMe` success (`ok:true`, `result.is_bot:true`, id/username nonempty) | only after activation requested/activating/active | `active`, `failed`, `revoked` |
| `active` | activation worker observed healthy bot report matching version within deadline | yes (active/activating) | `previous_valid`, `superseded`, `failed`, `revoked` |
| `previous_valid` | previous active version retained after successful rotation/rollback target | only during rolling_back/activation rollback | `active`, `superseded`, `revoked`, `failed` |
| `superseded` | older validated version no longer needed | no | `revoked` |
| `failed` | permanent validation failure (invalid token/permanent 4xx) or activation failed with no rollback | no | `revoked` (new token new version; no automatic validate retry; operator may revoke) |
| `revoked` | admin revoke/purge | no | terminal |

Rules: max one `active` and one `previous_valid` per tenant (partial unique indexes); token version monotonic integer per tenant allocated under `bot_activation_state` row lock (`SELECT ... FOR UPDATE`/SQLite immediate); same token resubmitted (fingerprint = hex(HMAC-SHA256(`h2mp:bot-token-fingerprint:v1`, token))) returns existing version/status via idempotent lookup (no duplicate row); if existing status `failed`/`revoked`, return 409 conflict with existing version, operator must use different token or explicit new token; no plaintext token in logs/config/argv/env/state/audit/responses except runtime-config peer-auth and write-only provision body.

### 1.2 Provisioning/validation API (web panel/API + installer)

Endpoints exact (session+CSRF/Origin+RBAC `system:bot:manage` seeded for admins/owner; step-up required for token/activate/rollback/deactivate/revoke/telegram-admin changes; existing `POST /api/v1/auth/step-up`; API key disallowed for step-up-protected endpoints per existing pattern):
- `POST /api/v1/system/bot/token` body `{token:string 20..200 no whitespace, idempotency_key:string 1..200}`; validates format (`^[0-9]{6,12}:[A-Za-z0-9_-]{20,120}$` exact Telegram bot token shape), encrypts/stores version status `pending_validation` with `SecretAAD(tenantID, versionID, "bot_token")`, then performs `getMe` (dedicated HTTPS client; TLS verify; no redirects; timeout 10s; response max 64 KiB; no proxy unless explicit `HTTPS_PROXY` configured? default no proxy; errors sanitized). Success -> `validated_pending_activation` metadata; network/timeout/429/5xx -> remains `pending_validation`, failure_code `telegram_unavailable`/`telegram_rate_limited`, response 200 status pending retryable; 401/403/invalid token -> status `failed`, failure_code `telegram_unauthorized`, response 422 validation? Define 422 `validation_failed` safe detail; token ciphertext retained for audit? For invalid token purge ciphertext? Keep ciphertext encrypted until revoke? To minimize secret, invalid token ciphertext may be zeroed and status failed; define `failed` rows ciphertext cleared (`token_ciphertext` set to empty bytea? column NOT NULL; set `'\x'`/zero length) and fingerprint retained; retry requires new token/version. For network pending ciphertext retained encrypted; retry validation.
- `POST /api/v1/system/bot/token/{version}/validate`: retries `getMe` on stored `pending_validation` ciphertext; same outcomes; cannot retry `failed` (409) ; idempotent while pending via key? no idempotency key required? Mutation; require idempotency key; if already validated return current status; audit `bot.token.validated` with version/fingerprint only.
- `GET /api/v1/system/bot`: returns `{installed:bool, component_state, activation_state, desired_token_version?, active_token_version?, previous_token_version?, tokens:[{version,status,fingerprint_prefix,telegram_bot_id?,telegram_username?,validated_at?,activated_at?,failure_code}], health:{bot_service_active?,socket_ok?,last_report_at?,last_error_code?,outbox_backlog}}`; no token/ciphertext.
- `POST /api/v1/system/bot/activate` body `{version:int, idempotency_key}`: requires token version `validated_pending_activation` or `previous_valid`; locks activation state; sets desired version, status `activating`, activation_deadline now+60s, audit `bot.token.activation_requested`; returns status view; if `pending_validation`/failed/revoked 409 conflict. If bot service not installed -> 409 `conflict`/component not installed; web panel requires installer rerun.
- `POST /api/v1/system/bot/rollback` body `{version?:int, idempotency_key}`: default previous_valid; sets desired that version, status `rolling_back`, deadline 60s; audit.
- `POST /api/v1/system/bot/deactivate` body `{idempotency_key}`: sets activation status `disabled`? DDL activation enum lacks disabled; define `idle` with active_token_version_id null? Keep active version marked `previous_valid`? Define deactivation: set `desired_token_version_id=NULL`, `active_token_version_id=NULL`, previous=current active (status previous_valid), activation_state `idle`, audit; runtime-config returns no token/`drain_required=true` (bot exits idle); bot stops polling; version not active/revoked. Add `disabled`? DDL status enum has idle; okay.
- `POST /api/v1/system/bot/revoke-token/{version}` body `{idempotency_key}`: status `revoked`, clear ciphertext to zero-length bytea, if active/desired clear activation refs/state idle/rolling_back; audit; runtime never serves.
- `GET/POST/DELETE /api/v1/system/telegram-admins`: body `{telegram_user_id:string digits, enabled?:bool, note?:string<=200, idempotency_key}`; list/upsert/delete/enable; audit; independent of web admins; bot reads DB validated each call.

`getMe` redaction exact: dedicated `telegramClient` with URL built in memory; wrap any error as fixed safe code/string (`telegram_unavailable`, `telegram_unauthorized`, `telegram_rate_limited`, `telegram_response_invalid`) and never format original `err.Error()`/URL; no request/response body logging; transport `Proxy: nil` unless explicit; `CheckRedirect` returns `http.ErrUseLastResponse`; response body LimitReader; logging redaction patterns include `bot[0-9]+:[A-Za-z0-9_-]+` and `api.telegram.org/.*`; tests with mock server/network errors/canary.

### 1.3 Runtime-config/report/activation workflow

Defined exactly in doc 04 §1.1: runtime-config always 200 with activation/token/desired/active/previous/drain fields and token only when permitted; `POST /internal/bot/v1/runtime/report` exact schema; H2MP `app.BotActivationWorker` ticker 1s drives activation/rollback per doc 04; `bot_activation_state` statuses `idle|pending_activation|activating|active|rolling_back|failed` transitions:
- `pending_activation` when a validated token version exists but activation not started? Define: after validation success set activation status `pending_activation` if no active/desired; token version status validated_pending_activation.
- `activate`: `activating`; bot polls sees desired != loaded/drain_required -> drain/new process -> runtime-config returns token -> reports healthy -> worker `active` (active_token_version_id=desired, version status active, previous active -> previous_valid, previous_token_version_id; status `active`, deadline cleared); timeout/unhealthy -> `rolling_back` desired=previous_valid (if any), old active stays active until rollback report; bot drains/restarts with previous -> healthy -> active/previous? If rollback to previous, previous becomes active, failed new version status failed or validated_pending_activation? Set failed token status `failed` (failure_code activation_failed) or leave validated_pending_activation? Define failed new version status `failed` if Telegram check failed; if timeout transient leave `validated_pending_activation`? To avoid ambiguity: failed activation marks candidate `failed` if no rollback/hard failure, or retains `validated_pending_activation` on timeout; choose candidate remains `validated_pending_activation` on rollback (can retry activate), activation state `active` with previous active version restored; audit; no ambiguous active. If no previous valid -> activation state `failed`, active/desired null, candidate status `failed` (or validated_pending? if no active, bot idle; define desired null, status failed, candidate validated_pending_activation can retry activate). Runtime-config never serves failed/unvalidated.
- deactivate -> idle; revoke -> clear refs idle/ failed.

## 2. Installer, helper, systemd, tmpfiles, bundle, service users (OPS-03, OPS-06)

### 2.1 Bundle/release exact

`release.ChannelStandalone` required artifacts add `bin/h2mp-bot`, `units/h2mp-bot.service`; `ChannelAgent` must not include them (existing server-artifact reject extended); `panel-only` uses standalone bundle (remove ambiguous "control-plane profile" terminology; `install.Options.PanelOnly` filters units/binaries). `RequiredBundleBinaries(ChannelStandalone)` includes `h2mp-bot`; `RequiredBundleUnits` includes `h2mp-bot.service`; manifest optional metadata fields `bot_version:string`, `min_schema_version:int` validated if present; build/release tooling updates; signature/verification unchanged.

### 2.2 Service user/dirs/tmpfiles/unit/server changes exact

- Service accounts: helper `EnsureServiceUsers` adds system user/group `h2mp-bot` (nologin/no home) in fixed allowlist; `RemoveServiceUsers` removes only when uninstall explicit `RemoveUsers`.
- Fixed dirs (`prepareDirectories`): add `BotConfigRoot=/etc/h2mp-bot` `0755 root:root`, `bot.json` `0640 root:h2mp-bot`; `BotStateRoot=/var/lib/h2mp-bot` `0700 h2mp-bot:h2mp-bot`; `BotRuntimeRoot=/run/h2mp-bot` `0750 h2mp:h2mp-bot`; no `h2mp-bot` in `h2mp` group; panel-only still installs bot component optional/standalone? Define bot component installed on standalone and control-plane-only (PanelOnly) hosts; agent-only excludes.
- tmpfiles exact `/etc/tmpfiles.d/h2mp-bot.conf` installed root-owned 0644:
  `d /run/h2mp-bot 0750 h2mp h2mp-bot -`
  Installer calls `systemd-tmpfiles --create /etc/tmpfiles.d/h2mp-bot.conf` after install (helper fixed command allowlist extension) or creates dir identically; on uninstall removes tmpfiles file and runtime dir/socket; reboot creates dir before `h2mp-server.service` starts; `h2mp-server.service` starts after `systemd-tmpfiles-setup.service` (default sysinit ordering) and server also `MkdirAll` with existing dir ownership check/fail safe.
- `h2mp-bot.service` exact:
```ini
[Unit]
Description=SoosisVpn Telegram bot (unprivileged)
After=network-online.target h2mp-server.service
Wants=network-online.target h2mp-server.service
[Service]
Type=simple
User=h2mp-bot
Group=h2mp-bot
ExecStart=/usr/local/lib/h2mp/h2mp-bot serve --config /etc/h2mp-bot/bot.json
Restart=on-failure
RestartSec=3s
StartLimitIntervalSec=300
StartLimitBurst=5
TimeoutStartSec=20s
TimeoutStopSec=20s
NoNewPrivileges=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectSystem=strict
ProtectHome=yes
ProtectClock=yes
ProtectKernelLogs=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
ProtectProc=invisible
ProcSubset=pid
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
SystemCallArchitectures=native
ReadWritePaths=/var/lib/h2mp-bot
CapabilityBoundingSet=
AmbientCapabilities=
LockPersonality=yes
MemoryDenyWriteExecute=yes
RemoveIPC=yes
UMask=0077
[Install]
WantedBy=multi-user.target
```
No `RuntimeDirectory=` (tmpfiles owns dir); bot must not access `/run/h2mp` helper/agent/authd sockets; unit validation must enforce same hardening checks as existing units plus these directives/no shell/forbidden tokens.
- Bot config `/etc/h2mp-bot/bot.json` strict JSON non-secret: `{"socket_path":"/run/h2mp-bot/control.sock","poll_interval_seconds":5,"log_level":"info","max_inflight":16,"drain_timeout_seconds":10}`; validation bounds; no token.
- `h2mp-server.service`: add `ReadWritePaths=/var/lib/h2mp /run/h2mp /run/h2mp-bot`; add ExecStart flags `--bot-socket /run/h2mp-bot/control.sock --bot-socket-mode 0660 --bot-allowed-user h2mp-bot`; server CLI flags/config fields `BotSocketPath`, `BotSocketMode` (0600/0660), `BotAllowedUID`/`BotAllowedUser` resolved via OS lookup at startup (fail closed if unknown/missing), optional `BotAllowedGID` defaults user's primary GID; server starts bot socket only if path configured; `ReadWritePaths` directory owner h2mp allows socket creation; socket chown group h2mp-bot mode 0660; peerAllowed checks UID and GID exact; stale socket cleanup same pattern as authd internal; no dependency H2MP -> bot.
- Helper: `fixedServiceUnits` add `h2mp-bot.service`; `Systemctl` allowlist includes it; `validateUnitContent` validates bot unit; helper fixed command for `systemd-tmpfiles --create` maybe only installer uses direct fixed path; helper RPC service.* remains instance-only (do not expose bot unit control to unauthenticated; installer/doctor privileged CLI only); `install/doctor.go` checks bot user/dirs/tmpfiles/unit/socket modes/config/token state no secrets; `install.go` runtime lists add bot binary/unit on standalone & panel-only, snapshot/rollback/uninstall include bot unit/binary/config/state/tmpfiles/runtime/socket/user preserve data by default.
- Installer workflow: core first and healthy; optional bot stage unless `--skip-bot`: create user/dirs/tmpfiles, install bot binary/unit/config, ensure unit/hardening, start bot idle/unconfigured; token provisioning after H2MP healthy via authenticated web API over loopback/HTTPS with owner session from existing Stage 2b; secret input hidden TTY/FD/file descriptor/env name not argv/config/wizard-state; if Telegram unavailable/invalid: H2MP install succeeds, bot stays idle/unconfigured/pending/failed retryable, installer result `bot_status` safe; `--skip-bot` leaves component not installed (web panel `not_installed`, rerun install with bot to add); reinstall preserves token/version/DB; failure isolation exact (bot user/unit/token failure does not fail H2MP core/rollback).

## 3. Backup, restore, upgrade, rollback hooks and startup maintenance (OPS-04)

### 3.1 Startup maintenance gate

`h2mp-server serve` before binding HTTP/bot socket and before reporting ready:
1. Open DB/migrate/check schema; if migration/backfill incomplete fail closed `migration_incomplete`.
2. Run mandatory maintenance transaction(s): retention purge/sweep against current UTC (doc 06) and external-effect reconciliation startup pass; set in-memory/DB maintenance status; only after completion bind public API/bot socket and `/healthz` ready; health includes maintenance state; if maintenance fails retry bounded/fail readiness (core stays process alive but not ready; no customer/bot access). `bot` starts after H2MP healthy (unit ordering) and only loads token after runtime-config healthy.

### 3.2 Restore/rollback/upgrade exact

- `install.RestoreOffline`: before restore, active-service check extends to `h2mp-bot.service` and `/run/h2mp-bot/control.sock` exists -> refuse; stop order documented: stop bot first, then instance units, agent, helper, server, authd; restore DB/verify schema/integrity/migrate; preserve pre-restore DB/WAL/SHM cleanup as existing; restore binaries/units incl bot snapshot when present; ensure master key/mode; start services order authd→server→helper→agent (instance on demand) then `h2mp-bot` only if installed and valid token/activation active; server startup maintenance gate runs purge/reconcile before ready; bot runtime-config idle if no active token; if bot unit absent leave absent; PostgreSQL restore/PITR scripts: after target restore, require operator run `h2mp-server` startup maintenance before exposing services; script verifies schema and records evidence, no app bot start.
- `install.RollbackUpgrade`: stop instance units + bot first; stop fixed services; restore DB archive (migrations false per existing), restore binaries/units snapshot including `h2mp-bot` if recorded (if absent leave uninstalled/stopped); do not start bot until H2MP restart/health/maintenance complete; start H2MP/bot if opts.Start; audit/result failure honest. Pre-upgrade backup path uses doc 06 backup scrub hooks; if DB restored schema older and bot binary newer incompatible, keep bot stopped/idle old-compatible or restore old bot snapshot; no old binary against newer schema.
- `install.Upgrade`: verify signed bundle; create verified pre-upgrade backup (scrubbed per doc 06); stop bot if installed; snapshot binaries/units incl bot; run H2MP upgrade (migrations/health/rollback on failure); if H2MP upgrade fails/rolls back leave bot stopped and restore old bot snapshot; after H2MP success install/update bot binary/unit/config/unit validation; start bot only if compatible and token; if bot upgrade fails H2MP remains healthy, old bot stopped/restored if compatible, report degraded; audit/result statuses.
- Reinstall/uninstall: preserve DB/commerce/token ciphertext/versions/master key/backups/config by default; uninstall removes bot unit/binary/tmpfiles/runtime socket/user only explicit `--remove-users`/purge; preserve H2MP data unless `ConfirmPurge`; never delete DB/master key implicitly.
- `h2mp-bot` restart rotation drain: `SIGTERM`/desired mismatch drain bounded 10s, finish idempotent API ops, stop Telegram polling after processed ack, close socket, exit 75; systemd `Restart=on-failure` restarts; start limit; runtime report; no hot reload; crash loop operator helper/CLI systemctl allowed; activation rollback per §1.3.

## 4. Master-key rotation/AAD coverage (OPS-05)

`app/keyrotation.go` report/loop extends exact fields and `Revalidate/rewrap` counts:
- `BotTokens` count for every `bot_token_versions.token_ciphertext` (AAD `SecretAAD(tenantID, versionID, "bot_token")`; skip zero-length revoked ciphertext).
- `SensitiveOperationSecrets` for `sensitive_operation_requests.encrypted_secrets` (AAD `SecretAAD(tenantID, requestID, "sensitive_operation_secrets")`; skip null).
- `WithdrawalCards` for `reseller_withdrawals.card_number_ciphertext` (AAD `SecretAAD(tenantID, withdrawalID, "card_number")`).
- Existing user credential secrets: existing v1 AAD recordID/client_credential_secret and new v2 AAD subscription variant; `SubscriptionCredentialSecrets` count or include in `UserCredentialSecret` with switch on prefix/record/subscription; `SubscriptionTokens` existing.
- `Master-key rotation` transaction rewraps/verifies all; old key decrypt failure test; backup/restore with new key; no plaintext leak; report totals include all fields; dry-run validates.
- Also in the rotation transaction: clear `confirmation_token_hash`, `challenge_issued_at`, `challenge_expires_at` and set status `pending_confirmation` for all `sensitive_operation_requests` in `challenge_issued` (confirmation HMAC pepper derived from master key `h2mp:confirmation-token:v1`; old challenges cannot validate after rotation); audit each invalidated challenge without token.

## 5. Doctor/health/install result exact (OPS-09)

- `GET /api/v1/system/health` stays H2MP core readiness; adds optional `commerce:{maintenance_ready,outbox_pending,outbox_dead_letter}` and `bot:{installed,activation_state,service_state}` without failing core for bot/dead-letter (warn); schema version derived from `store.SchemaVersion` not hardcoded.
- `h2mp-helper doctor --json`/doctor output includes exact checks: bot user/group exists modes; dirs `/run/h2mp-bot` owner/mode, tmpfiles file content/mode, socket mode/owner/peer probe, unit present/hardened/active if installed, config valid no secrets, token state summary `{installed,activation_state,desired_version,active_version,previous_version,last_validation_code,last_report_at}` no token/ciphertext; `bot_status` enum `not_installed|unconfigured|pending_validation|validated_pending_activation|activating|active|degraded|failed|disabled`; installer JSON result includes `bot_status` and `warnings[]`, exit code 0 when H2MP core installed even if bot provisioning failed (warnings/status retryable), non-zero only core failure.
- Logging: structured JSON stderr/journald; redaction includes bot token/card/secret/API URL patterns; no unmanaged log files.

## 6. Required tests

Token state machine validation success/network failure/invalid token/resubmission/fingerprint/version; getMe URL/log redaction; runtime-config all states/token eligibility/drain; activation success/timeout/crash/rollback/crash-loop/deactivate/revoke; installer core-first/Telegram unavailable/skip-bot/reinstall/upgrade/rollback/restore/uninstall; tmpfiles/reboot/unit hardening/helper allowlist/doctor; peer UID/GID cross-user/socket; backup scrub + restore purge/reconciliation hooks; master-key rotation new fields/backup; PostgreSQL restore/PITR procedure. None executed in Phase 0.5.
