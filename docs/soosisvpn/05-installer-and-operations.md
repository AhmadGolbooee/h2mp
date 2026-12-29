# 05 — Installer and Operations Design (Phase 0.1)

**Status:** Proposed design. No installer, unit, service account, config, or runtime change was made in Phase 0.1. Existing behavior is cited from source.

## 1. Existing H2MP installer/operations facts

| Fact | Evidence |
|---|---|
| Release bundles are signed multi-artifact bundles with channel-specific required binaries/units; standalone requires `h2mp`, `h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, `h2mp-wizard` and units including `h2mp-server.service`; agent channel excludes server | `implementation/internal/release/bundle.go:33-91` |
| Installer is fixed-path, root-only, verifies bundle, installs binaries/core/units/website/configs, migrates DB, bootstraps, starts services, health-checks | `implementation/internal/install/install.go:694-827`, `options.go:25-45` |
| Service users are fixed: `h2mp`, `h2mp-agent`, `h2mp-authd`, `hysteria`; helper creates/removes only these | `implementation/internal/helper/install.go:103-159` |
| Systemd units are fixed/hardened; helper `Systemctl` allowlist covers fixed units + `h2mp-instance@*`; helper RPC `service.*` only addresses instance units | `internal/helper/systemd_linux.go:117-169`; `internal/helper/protocol.go:48-88`; `internal/helper/units/*.service` |
| Server unit runs as `h2mp`, `RuntimeDirectory=h2mp`, `ReadWritePaths=/var/lib/h2mp /run/h2mp`, hardened | `internal/helper/units/h2mp-server.service:1-50` |
| Existing service order: authd → server → helper → agent; instance units on demand | `internal/install/install.go:43-65`; `implementation/docs/service-lifecycle.md` |
| Upgrade verifies signed bundle, checks minimum/downgrade, snapshots binaries/units, creates encrypted pre-upgrade backup, stops instances/fixed services, installs, migrates, health-checks, rolls back on failure | `internal/install/install.go:832-1041` |
| Uninstall removes app units/binaries/runtime sockets and preserves config/data/master key/backups unless explicit purge flags | `internal/install/install.go:1072-1140` |
| SQLite backup archive contains control-plane DB snapshot only; master key separate; full-node files not claimed in DB archive | `implementation/docs/backup-and-recovery.md:12-23`; `internal/backup/archive.go`; `internal/install/restore.go` |
| Offline restore refuses while H2MP services active; preserves prior DB; verifies integrity/schema/migrates | `internal/install/restore.go:118-269` |
| Wizard drives helper install/upgrade/doctor and loopback API; secrets via fd/env/TTY never argv; wizard-state stores no secrets | `implementation/docs/installer-wizard.md:1-11,176-185` |
| Existing doctor checks fixed units/users/dirs/socket modes/posture | `internal/install/doctor.go` |
| Existing logs are structured JSON to stderr/journal; in-memory ring buffer; no logrotate config found; journald owns rotation | `internal/logging/logging.go`; `implementation/docs/service-lifecycle.md:94-104` |

## 2. Proposed bot component packaging and service account

### 2.1 Artifacts

Add to the **standalone/control-plane** signed bundle (not Remote Node agent-only bundle unless a future requirement explicitly adds it):

```text
bin/h2mp-bot                         (signed binary)
units/h2mp-bot.service               (hardened systemd unit)
```

Manifest/required artifact validation extends `release.RequiredBundleBinaries`/`RequiredBundleUnits` for standalone channel only; agent bundle continues to reject server artifacts. Version metadata must include bot component version/compatibility (e.g. `min_h2mp_version`, `commerce_schema_min`). `h2mp-wizard`/installer reports bot version separately.

### 2.2 Account and paths

| Item | Proposal |
|---|---|
| Service account | `h2mp-bot:h2mp-bot`, system user, `nologin`, no home |
| Binary | `/usr/local/lib/h2mp/h2mp-bot` (root-owned 0755) |
| Non-secret config | `/etc/h2mp-bot/` (root-owned `0751`/config `0640`); only socket path/log level/tenant slug/limits; **no bot token** |
| Non-authoritative state | `/var/lib/h2mp-bot/` (`0700 h2mp-bot:h2mp-bot`) for disposable cache/update offset if needed; authoritative commerce state is H2MP DB |
| Runtime/socket dir | `/run/h2mp-bot/` (`0750 h2mp:h2mp-bot`), created at boot by installer-managed `/etc/tmpfiles.d/h2mp-bot.conf` (or fixed helper mechanism); `h2mp-server` is directory owner/writer, `h2mp-bot` has group read/traverse only |
| Socket | `/run/h2mp-bot/control.sock` (`0660 h2mp:h2mp-bot`) |
| Unit | `/etc/systemd/system/h2mp-bot.service` |
| Service user management | Extend helper fixed service-user list/EnsureServiceUsers/RemoveServiceUsers and doctor; do not modify unrelated accounts |

### 2.3 Unit design (proposed)

```ini
[Unit]
Description=SoosisVpn Telegram bot (unprivileged)
After=network-online.target h2mp-server.service
Wants=network-online.target h2mp-server.service

[Service]
Type=simple
User=h2mp-bot
Group=h2mp-bot
# Runtime dir /run/h2mp-bot is created at boot by installer-managed tmpfiles
# with owner h2mp, group h2mp-bot, mode 0750; do not let systemd create it
# owned by h2mp-bot because h2mp-server must create the socket there.
ExecStart=/usr/local/lib/h2mp/h2mp-bot serve --config /etc/h2mp-bot/bot.json
Restart=on-failure
RestartSec=3s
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

Important: `h2mp-server` must not gain a dependency on `h2mp-bot`; `h2mp-server.service` remains startable/healthy without bot. `h2mp-server` needs write access to `/run/h2mp-bot` for socket creation (extend `ReadWritePaths`/runtime dir ownership carefully) without changing `/run/h2mp` permissions. Bot must not be added to `h2mp` group.

## 3. Bot token provisioning and runtime retrieval

Owner decision L requirements:

1. **Installer collection:** wizard/installer prompts or accepts token through secret FD/TTY/env-name (never argv, never ordinary config/log/wizard-state). Validate token format locally and call Telegram `getMe` using bounded outbound HTTPS. **Telegram unavailability must never prevent H2MP core installation; H2MP may be installed without activating the bot; an unvalidated token is never marked valid; bot provisioning remains retryable.** Failure/unavailability marks bot provisioning pending/failed with safe error (no token echoed), not H2MP core failure.
2. **Storage:** token stored encrypted using existing H2MP envelope encryption/master key (`internal/crypto/envelope.go`; `app/service.go:408-429`) in a dedicated encrypted secret record/field (e.g. bot settings/secret row with record-bound AAD) only when provisioned; validation status is tracked separately (`unvalidated`/`valid`/`failed`) and unvalidated tokens are never marked valid. Never stored in plaintext DB, config, backup manifest, logs, or command line. Backup contains ciphertext only; restore requires original master key.
3. **Provisioning path:** installer/wizard calls a narrow authenticated H2MP provisioning endpoint (owner/bootstrap or helper-mediated secret handoff; exact implementation to be finalized) to encrypt/store token after H2MP server is healthy. Do not write token into helper argv/env/logs; use secret FD/file descriptor similar to Cloudflare token flow. If Telegram is unavailable, installer may finish H2MP install with bot unconfigured/disabled and provisioning pending; retry from installer/web panel later.
4. **Runtime retrieval:** `h2mp-bot` fetches token in memory via `GET /internal/bot/v1/runtime-config` over peer-authenticated Unix socket only when token status is valid/activated. It must not persist token in bot state/config/logs; no token in error messages. Token is re-fetched on startup/rotation; rotation revokes old token usage.
5. **Web panel validation/activation/rotation:** add H2MP web API/UI (authorized H2MP admin with settings/write or dedicated permission, step-up as appropriate) to validate token with `getMe`, replace encrypted token, and activate/deactivate bot after successful validation; audit `bot.token.updated`/`bot.activated` without token value. Old token invalidated in bot after config refresh/restart; Telegram old token revocation is operator responsibility if compromised. Token replacement is allowed via web panel.
6. **Never expose:** logs, command-line arguments, ordinary config files, error messages, API responses except runtime-config over peer-auth socket; tests scan logs/state/config/argv for token patterns.

## 4. Installer workflow integration

Proposed install sequence (existing H2MP stages preserved):

1. Existing preflight/signed bundle verification/platform/systemd/nftables checks.
2. Existing H2MP installation (users, dirs, master key, binaries, core, units, configs, migrations, bootstrap, start, health) must complete first.
3. Optional bot component stage (standalone/control-plane only):
   - create `h2mp-bot` user/group (helper allowlist), dirs/socket permissions;
   - install bot binary/unit from signed bundle;
   - install non-secret bot config;
   - collect token via secret channel; if Telegram reachable, validate with `getMe`; if Telegram unavailable, **do not mark token valid and do not block H2MP core install**; allow installation without activating bot, record token/provisioning status as pending/unvalidated/retryable;
   - when token validated, store encrypted token via H2MP provisioning (no plaintext in argv/env/log) and enable/start `h2mp-bot.service`; verify socket exists and bot health (internal API + Telegram reachability best-effort);
   - if skipped/failed, leave bot disabled/unactivated with retryable status; allow later validation/activation/token replacement via H2MP web panel;
   - record bot version/status in install metadata/doctor output.
4. **Failure isolation:** failure/unavailability in step 3 must **not** fail or roll back a healthy H2MP installation. Installer returns H2MP success plus bot status/warning (e.g. `bot_status: unconfigured|pending_validation|failed`, retryable); H2MP panel/core remain running; bot unit disabled/stopped if failed. H2MP core install failure still fails/rolls back as today.
5. Reinstall/idempotent rerun: preserve existing H2MP DB/master key/commerce data/token ciphertext; do not reset token/commerce data; same-version rerun updates binary/unit only if valid; existing bot token preserved.
6. Remote Node profile: no bot installed (bot belongs on control-plane/standalone host; no new inbound port). Control Plane-only host may install bot if it hosts panel/commerce; design supports same control-plane host; no local Hysteria requirement for bot.

## 5. Service lifecycle, health and logs

### 5.1 Start/stop/restart/reboot

- `h2mp-bot` starts after `h2mp-server`; `WantedBy=multi-user.target` ensures reboot start.
- Independent controls: `systemctl start|stop|restart h2mp-bot.service`; extend helper `Systemctl` fixed allowlist to include `h2mp-bot.service` for installer/doctor/privileged operations (do **not** expose generic helper RPC to bot; bot has no helper access).
- Stopping/restarting bot must not stop H2MP units; H2MP core operations do not depend on bot.
- Stop order for maintenance/restore: stop bot first, then H2MP units; start H2MP first, verify health, then bot.

### 5.2 Health checks

- H2MP server internal `GET /internal/bot/v1/health` reports server/commerce schema/bot protocol capability; bot health check verifies socket/peer auth and can report its own status (e.g. local systemd active + `h2mp-bot health` CLI or health file).
- H2MP `doctor` adds bot checks: unit installed/active (if enabled), service user/dirs/socket modes, token configured/validation status (without printing token; unvalidated is not reported valid), schema compatibility, no direct DB/helper/authd access configuration. Report `NOT VERIFIED` honestly if Telegram unreachable/offline; installation remains healthy without bot activation.
- H2MP authenticated `/api/v1/system/health` must not fail solely because optional bot is down; report bot as optional/degraded dependency if displayed.
- Bot health should include last successful H2MP poll/send time, update loop status, outbox backlog; do not expose secrets.

### 5.3 Logging and rotation

- Bot uses structured JSON logs to stderr/journald (same pattern as H2MP), with redaction; no token, card number, receipt content, subscription tokens, QR/config contents, client secrets.
- Prefer journald rotation (`journalctl`/systemd-journald) rather than introducing unmanaged log files. If file logging is later required, installer must configure bounded rotation; not in initial version.
- H2MP internal API logs request metadata with safe paths/IDs, no bodies/secrets.

## 6. Upgrade, rollback and compatibility

1. Signed bundle includes bot binary/unit + compatibility metadata. Upgrade order:
   - verify new signed bundle;
   - existing H2MP pre-upgrade encrypted backup/snapshot;
   - stop bot (if running);
   - existing H2MP upgrade (binaries/units/migrations/health) with rollback on failure;
   - install/update bot binary/unit/config; verify bot compatibility (min H2MP/schema) and health;
   - start bot.
2. If H2MP upgrade fails/rolls back, leave bot stopped/old compatible version; do not run new bot against rolled-back schema. If bot upgrade fails after H2MP success, H2MP remains healthy; keep old bot stopped or restore old bot binary if compatible; report degraded.
3. Schema migrations are owned by H2MP single forward-only migration flow; bot has no separate migration runner. Bot must check `schema_version`/capability from internal API at startup and refuse incompatible operation safely.
4. Binary rollback of H2MP after migration requires pre-upgrade backup/restore; old binary refuses newer schema (`ProblemSchemaNewer`). Bot rollback must not assume schema downgrade; restore backup if schema rollback required.
5. Remote nodes: no bot; multi-subscription authd/agent protocol changes (doc 03) upgrade with signed node bundles/update waves; capability gating must be verified.

## 7. Backup, restore and data preservation

- All durable commerce data (products, orders, settlements, payments, receipt records/metadata including all replacement submissions, wallets, ledger, claims, attribution, resellers, withdrawals, refunds, overpayment cases, admin confirmation/audit state, support text/metadata, settings, notification/external-effect outbox, bot token ciphertext) lives in H2MP DB. Existing encrypted DB backup therefore covers it (SQLite control-plane archive; PostgreSQL backup/PITR scripts).
- Receipt images are intentionally **not** in H2MP DB/filesystem; backups preserve only Telegram group chat/message IDs/metadata and all previous receipt records. Image availability depends on the configured private admin Telegram group history/retention; do not claim backup restores images. If an image becomes unavailable, receipt can be marked unavailable and customer may submit a replacement (new record; previous records preserved). Support attachments likewise use Telegram File IDs only, no H2MP file storage, no availability guarantee, resend allowed.
- Restore procedure must stop `h2mp-bot` before offline restore (extend existing restore refusal check to include bot unit/socket); restore verifies integrity/schema, preserves previous DB; start H2MP, verify health, then start bot only if token status is valid/activated.
- Restore preserves ledger/order/settlement/idempotency/claim/receipt/confirmation history and unique keys, preventing financial replay/duplicate rewards; pending outbox may resend Telegram messages (at-least-once) but no financial effects. Reconciliation job validates ledger and external-effect state after restore; pending external effects (Authd/Agent/Core) are retried/reconciled, never claimed DB-atomic.
- Reinstall/upgrade/uninstall preserve commerce data by default. Uninstall removes bot binary/unit/user only per explicit policy; data under H2MP DB and bot non-authoritative state preserved unless explicit purge; never delete H2MP DB/master key implicitly.

## 8. Operations evidence checklist

- [ ] Fresh standalone/control-plane install with bot enabled: signed artifacts verified, user/dirs/socket modes correct, token `getMe` validated, encrypted storage verified, bot starts after reboot.
- [ ] Install while Telegram unavailable or token invalid: H2MP core/panel/Core/Authd/Agent install and run normally; bot unactivated/disabled; token never marked valid; provisioning retryable; later web-panel validation/activation/token replacement works.
- [ ] Install with bot failure: H2MP health/doctor/Panel/Core/Authd/Agent unaffected; bot failure clearly reported/retryable.
- [ ] Stop/start/restart bot independently; H2MP continues.
- [ ] Upgrade/rollback both components with pre-upgrade backup; incompatible bot version refused safely.
- [ ] Backup/restore drill: commerce tables/claims/ledger/outbox restored; token ciphertext decrypts with original master key; no financial replay; bot stopped during restore.
- [ ] Uninstall/reinstall preserves commerce data; doctor reports accurate status.
- [ ] Logs/audit/config/argv/state scanned for token/card/receipt/credential leakage.
