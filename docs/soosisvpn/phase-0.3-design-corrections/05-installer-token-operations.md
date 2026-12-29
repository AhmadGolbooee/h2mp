# 05 — Installer, Bot Token, Secret Store and Operations Corrections

> **Phase 0.5 authority note:** Superseded/amended by `docs/soosisvpn/phase-0.5-design-remediation/05-installer-token-operations-remediation.md` for exact token statuses/validation/retry/activation, runtime-config/report/drain worker, exact installer/helper/tmpfiles/unit/bundle/service-user/socket changes, restore/upgrade/rollback hooks, master-key rotation/AAD coverage, `getMe` URL redaction, web endpoints and doctor/health schemas. Phase 0.5 prevails on conflicts.

**Status:** Specified design correction. Not implemented, not tested, not runtime verified.

This resolves Phase 0.2 critical blocker 5 and incorporates owner decisions for controlled `h2mp-bot` restart token rotation and Telegram-unavailable installation. **Phase 0.7 correction:** seven-day temporary-data retention was not owner-approved and is withdrawn; no automatic retention deletion/scrub is imposed (see `../phase-0.7-final-design-remediation/13-retention-policy-correction.md`).

## 1. Token storage and state model

### 1.1 Encrypted token versions (schema in doc 06)

No plaintext token is stored in config, logs, argv, environment files, wizard state, or bot state. New table `bot_token_versions` stores encrypted token versions:

- `id` UUIDv7, `tenant_id` FK;
- `version` monotonic integer per tenant;
- `token_hash`/`token_fingerprint` (HMAC-SHA-256/prefix; non-secret lookup/audit; no plaintext);
- `token_ciphertext` BLOB/BYTEA encrypted with existing master-key envelope, AAD bound to tenant + token version ID + field `bot_token` (existing `crypto.EnvelopeCipher` pattern, `app/service.go:408-429`);
- `status`: `pending_validation`, `validated_pending_activation`, `active`, `previous_valid`, `superseded`, `failed`, `revoked`;
- `telegram_bot_id`, `telegram_username` nullable metadata from successful `getMe`;
- `validated_at`, `activation_started_at`, `activated_at`, `retired_at`, `failure_code`, `created_by_administrator_id`, timestamps/version.
- Partial unique index: at most one `active` row per tenant; at most one `previous_valid` row per tenant; all token accesses tenant-scoped.

`bot_activation_state` (or tenant settings row) stores `desired_token_version_id`, `active_token_version_id`, `previous_token_version_id?`, `activation_status` (`idle|validating|pending_activation|activating|active|failed|rolling_back`), `activation_deadline`, `last_bot_report_at`, `failure_code`, timestamps/version. This is the single authoritative desired/active version state.

Master-key rotation: key-rotation inventory/rewrap must include every `bot_token_versions.token_ciphertext` and all encrypted card/other secrets; old key must fail after rewrap; tests required.

### 1.2 Validation with Telegram `getMe`

- `POST /api/v1/system/bot/token` (and installer/wizard provisioning) accepts token only through a secret body/FD channel; H2MP validates using HTTPS `https://api.telegram.org/bot<token>/getMe` with TLS verification, no redirects, bounded timeout (10s), bounded response, redacted errors/logs; token must never appear in URL logs/error strings/audit.
- Success requires `ok=true`, `result.is_bot=true`, non-empty `id`/`username`; stores encrypted token with `validated_at`, metadata; status `validated_pending_activation` (or `pending_validation` until validation completes).
- Failure (invalid format/invalid token/network/Telegram unavailable/rate limit) never marks valid; status remains `pending_validation` or `failed` with safe code (e.g. `telegram_unavailable`, `telegram_unauthorized`, `telegram_rate_limited`); provisioning retryable; no bot activation/polling; H2MP core unaffected.

## 2. Concrete provisioning paths

### 2.1 Installer/wizard path (no arbitrary secret env/argv/log)

Normative flow:

1. Existing H2MP preflight/bundle verification; install/start H2MP core first; H2MP core installation must succeed independently of Telegram.
2. Wizard/installer starts/installs bot component (standalone/control-plane profiles only): creates `h2mp-bot` user/group, directories, tmpfiles, unit, binary from signed bundle; starts bot service in **idle/unconfigured mode** (no Telegram polling; no token loaded) unless explicitly skipped.
3. Wizard obtains owner session via existing Stage 2b login/password rotation; obtains optional bot token via hidden TTY prompt or secret FD/file descriptor (never argv, never ordinary config/wizard-state); calls H2MP web API `POST /api/v1/system/bot/token` over loopback/panel URL with token in JSON body (server logs no body; `Cache-Control: no-store`; session/CSRF/step-up as appropriate). If token is invalid/unavailable, H2MP returns status; wizard does not fail H2MP install; bot remains idle/unconfigured; provisioning retryable.
4. If validation succeeds, wizard/web panel may call `activate` API; bot activation follows §3. If user chose no token or `--skip-bot`, H2MP install completes healthy; web panel can provision/validate/activate later when bot component installed. If bot component itself was not installed, web panel reports `not_installed` and requires installer rerun (no web-panel package install privilege).
5. Installer records H2MP result + bot status/warning in install metadata/doctor; H2MP core exit status unaffected by bot/token failure. Reinstall preserves token versions/config/data.

Why this path: it uses existing H2MP authenticated web API/loopback and existing secret FD/TTY patterns (`docs/installer-wizard.md:176-185`), avoids writing token to helper argv/env/log or plaintext files, and avoids adding generic secret-store raw file access. Exact web request field/action names are normative in doc 04.

### 2.2 Web-panel control (authorized H2MP admins only)

Fixed endpoints (public H2MP API, existing session + CSRF/Origin + RBAC + step-up where sensitive; audit without token):

| Endpoint | Permission/effect |
|---|---|
| `GET /api/v1/system/bot` | Bot component/token version/activation/health status (no token/plaintext) |
| `POST /api/v1/system/bot/token` | Validate token with `getMe`; encrypt/store new `validated_pending_activation` or failed/pending status; audit `bot.token.validated` without token |
| `POST /api/v1/system/bot/token/{version}/validate` | Retry validation of stored `pending_validation` token; status/audit |
| `POST /api/v1/system/bot/activate` | Set desired token version, begin controlled restart/activation; requires step-up + audit |
| `POST /api/v1/system/bot/rollback` | Desired previous valid token; controlled restart/rollback; step-up/audit |
| `POST /api/v1/system/bot/deactivate` | Stop Telegram polling/disable active token (bot stays idle or stopped per operator choice); step-up/audit |
| `POST /api/v1/system/bot/revoke-token/{version}` | Mark token revoked, clear/reject runtime serving, secure ciphertext purge; step-up/audit |
| `GET/POST/DELETE /api/v1/system/telegram-admins` | Manage numeric Telegram admin IDs/enabled state (owned by web panel; same source for bot); RBAC/step-up/audit |

H2MP web administrators are independent from Telegram admins; only H2MP-authorized web admins can call these endpoints. Token input is write-only and never returned; responses expose only version/fingerprint/status/username.

## 3. Controlled `h2mp-bot` restart and token rotation (v1, no hot reload)

### 3.1 Restart mechanism (no privileged server action required)

To work on both Standalone (local Agent) and Control Plane-only hosts (no local Agent), v1 uses **desired-version + bot drain + process exit + systemd restart** rather than hot-reloading token in place and without granting `h2mp-server` root/helper access:

1. `h2mp-bot` runs as an unprivileged systemd service with `Restart=on-failure`, `RestartSec=3s`, bounded `StartLimitIntervalSec`/`StartLimitBurst`. It polls H2MP internal runtime config/desired token version (bounded interval) and reports own runtime health/token version over peer-auth socket.
2. On `activate`/`rollback`, H2MP validates desired version/state, sets `bot_activation_state.desired_token_version_id`, status `activating`, previous active version retained, activation deadline (default 60s), audit. Old active token remains `active`/`previous_valid` for rollback until successful activation.
3. Running bot observes desired version != current loaded version on its next runtime-config poll (or via a 503/restart-needed response). It enters drain:
   - stops accepting new Telegram updates/no new local jobs;
   - finishes or hands off already-started idempotent API operations with bounded drain timeout (default 10s; no financial business state lives in bot; any submitted H2MP mutation has durable idempotency key);
   - stops Telegram polling, persists/acknowledges offset only after processing (processed-update dedupe remains server-side);
   - closes H2MP socket; exits with dedicated non-zero code 75 (intentional restart request).
4. systemd restarts the process; startup calls `GET /internal/bot/v1/runtime-config`, receives desired token version (only if validation state permits), loads token into memory, validates/connects Telegram (e.g. `getMe`/poll test), and reports runtime status/token version/health to H2MP internal API (`POST /internal/bot/v1/runtime/report` or equivalent).
5. H2MP activation worker waits for healthy report matching desired version within deadline:
   - success: mark new version `active`, old `previous_valid` (or `superseded` if policy chooses; retain last previous valid ciphertext for rollback), `bot_activation_state=active`, audit `bot.token.activated` (version/fingerprint only).
   - failure/timeout: mark activation failed, set desired back to previous valid version (if any), status `rolling_back`/`failed`, audit; bot's next poll/restart loads previous valid token and health recovers. If bot is crash-looping/hung and cannot pick up rollback, operator/installer uses existing `systemctl` tooling via helper CLI/root (not bot/API) or service restart; systemd start limit prevents loop storm; alerts/doctor report. No ambiguous active state: `active_token_version_id` remains previous valid until new healthy; if no previous valid, no active token (`bot` stays idle/unconfigured).
   - The bot process never hot-reloads a token within the same process; v1 explicitly requires controlled restart. On startup, if desired version is still `validated_pending_activation` and activation not initiated, runtime-config returns `bot_token_not_configured`/inactive idle state (no polling).
6. In-flight operations safety: H2MP financial/commerce operations are DB-authoritative and idempotent; pending sensitive confirmations are not affected; Telegram update processing dedupes via `processed_telegram_updates`/idempotency; notification/outbox state persists in H2MP and resumes after restart. Bot never holds final financial confirmation authority (doc 04), so a restart cannot lose/duplicate financial authority.

### 3.2 Rollback rules

- Before successful activation: previous `active` version remains available for runtime-config only after rollback desired is set; new version is not marked active until healthy report.
- After successful activation: previous version may be retained as `previous_valid` (encrypted, not served routinely) for explicit rollback until next successful rotation/deactivation/revocation or configured cleanup; if Telegram operator has revoked old token, rollback fails and H2MP reports failure requiring new token.
- Rollback activation uses same controlled restart flow with `desired=previous_valid`; if previous token no longer valid/authorized, rollback fails; no false active.
- Token revocation/deletion: mark `revoked`, ensure runtime-config never serves; purge ciphertext securely where no rollback required; audit. Never log/persist token plaintext.

## 4. Service isolation, files, systemd, helper/installer changes

| Item | Normative design |
|---|---|
| Service account | `h2mp-bot:h2mp-bot`, system nologin account; extend helper fixed service-user lists/Ensure/Remove |
| Paths | binary `/usr/local/lib/h2mp/h2mp-bot`; config `/etc/h2mp-bot/bot.json` non-secret only (socket path, log level, poll/retry limits); state `/var/lib/h2mp-bot` `0700` non-authoritative cache/offset only; no token/config secrets |
| Runtime dir/socket | `/run/h2mp-bot` `0750 h2mp:h2mp-bot`, created by `/etc/tmpfiles.d/h2mp-bot.conf` at boot (installer/helper-managed); socket `0660`; server `ReadWritePaths` includes `/run/h2mp-bot`; bot must not join `h2mp` group or access `/run/h2mp` agent/authd/helper sockets |
| Unit | `h2mp-bot.service` hardened (`NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`, `PrivateDevices`, `ProtectProc=invisible`, `RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6`, no capabilities, `UMask=0077`, `ReadWritePaths=/var/lib/h2mp-bot`, `Restart=on-failure`, `RestartSec=3s`, bounded start limits); no `RuntimeDirectory=` (tmpfiles owns dir) |
| Ordering | `After=network-online.target h2mp-server.service`, `Wants=h2mp-server.service`; H2MP server does not require/want bot; bot idle if H2MP absent/socket missing, retries |
| Helper | add `h2mp-bot.service` to fixed systemctl allowlist for installer/doctor/CLI lifecycle and unit validation; helper RPC remains no arbitrary shell/path/unit surface; bot has no helper socket access; server does not need helper root for rotation |
| Bundle | standalone/control-plane signed bundle includes `bin/h2mp-bot` + `units/h2mp-bot.service` (+ tmpfiles template/doctor validation); agent-only bundle excludes; manifest compatibility/version metadata; installer signature checks unchanged |
| Installer stages | H2MP core first/healthy; bot component optional and failure-isolated; install unit/user/dirs/tmpfiles; start idle service only if component installed; token provisioning via authenticated web API after H2MP up; activation via controlled restart; if token/Telegram unavailable leave bot idle/unconfigured, H2MP healthy, status retryable; install result includes `bot_status` without secret |
| Doctor/health | Report component installed/unit state, bot_state (`not_installed|unconfigured|pending_validation|validated_pending_activation|activating|active|degraded|failed|disabled`), token version/status (no token), validation/activation timestamps, socket path/mode/peer check, H2MP socket health, Telegram last poll/error code (safe), outbox backlog; H2MP `/api/v1/system/health` does not fail due bot; Telegram unreachable reported `NOT VERIFIED` not active |
| Logs/rotation | structured JSON to stderr/journald; redaction extended for bot token/card/receipt/support File IDs; no plaintext secrets; do not add unmanaged log files; journald rotation |
| Master-key rotation | rewrap all `bot_token_versions` ciphertext and card/other commerce secrets; test old key failure/new key decrypt/backup restore |

## 5. Backup, restore, uninstall, reinstall, upgrade/rollback

- Backup SQLite control-plane archive / PostgreSQL scripts include commerce tables, `bot_token_versions` ciphertext/metadata, `bot_activation_state`, external-effect/commerce outboxes, sensitive-operation/confirmation metadata, receipts/support metadata (no images/files), financial records; apply retention scrub (doc 07) so temporary/support data is not indefinitely preserved in backups; master key separate.
- Restore:
  1. Stop `h2mp-bot` before offline restore; extend existing restore refusal check (`install/restore.go:250-262`) to refuse when `h2mp-bot.service` active.
  2. Restore/verify DB/schema; restore H2MP binaries/units; start H2MP services and verify health; run mandatory retention purge/reconciliation; resolve `bot_activation_state`/`bot_token_versions` to consistent state (no `pending_activation` left ambiguous; reset activating→idle/previous valid or failed with audit; revalidate active token if needed).
  3. Start bot only if component installed; if active valid token exists, bot starts polling; if none, idle/unconfigured. Pending external effects/outbox retried/reconciled; no duplicate financial effects.
- Reinstall/upgrade: preserve commerce/financial/token/version data; signed bundle upgrade order H2MP core/schema first, then bot binary/unit; compatibility gate; if bot new binary incompatible with schema, keep old/idle; if H2MP upgrade fails/rolls back, bot stays stopped/idle old-compatible; after migration old binary rollback requires pre-upgrade backup/restore (no in-place schema downgrade).
- Uninstall: remove bot unit/binary/user/tmpfiles/socket only when explicitly requested; preserve H2MP DB/commerce/token ciphertext/backups by default; explicit purge must require confirmation and preserve master key/backup custody unless explicitly purged; no H2MP panel/Core damage.
- Failure isolation: any bot install/token/activation/restart/Telegram outage never stops/rolls back healthy H2MP core/panel/Agent/Authd/Core; H2MP core installation unaffected by Telegram unavailability. No ambiguous active state.

## 6. Required evidence

Installer/ops acceptance tests listed in `08-acceptance-test-matrix.md`: fresh install with/without token/Telegram unavailable; validation retry/failure; web-panel token validation/activation/rotation/rollback/deactivate/revoke; controlled restart/drain/in-flight/no duplicate update; crash-loop/rollback/operator restart; master-key rotation; backup/restore; upgrade/rollback/reinstall/uninstall; service hardening/tmpfiles/helper allowlist/doctor/health; secret scans. None executed in Phase 0.3.
