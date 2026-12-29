# 07 — Installer and Operations Final Contract

**Status:** Normative design; **NOT IMPLEMENTED / NOT TESTED / NOT RUNTIME VERIFIED**.  
**Supersedes:** Phase 0.5 doc 05/06 operations/backup sections where conflicting; resolves `OPS-03`, `OPS-06`, `OPS-09`, `NEW-07`, and retention-affected backup/restore/startup behavior (`13-retention-policy-correction.md`). Phase 0.5 doc 05 §3 restore/rollback/upgrade ordering and §4 key rotation remain except removal of seven-day retention purge/scrub.

## 1. `h2mp-bot.service` final unit (NEW-07 / OPS-06)

Exact unit content (installed root-owned 0644 at `/etc/systemd/system/h2mp-bot.service`; section placement validated):

```ini
[Unit]
Description=SoosisVpn Telegram bot (unprivileged)
After=network-online.target h2mp-server.service systemd-tmpfiles-setup.service
Wants=network-online.target h2mp-server.service
StartLimitIntervalSec=300
StartLimitBurst=5

[Service]
Type=simple
User=h2mp-bot
Group=h2mp-bot
ExecStart=/usr/local/lib/h2mp/h2mp-bot serve --config /etc/h2mp-bot/bot.json
Restart=on-failure
RestartSec=3s
TimeoutStartSec=20s
TimeoutStopSec=20s
KillMode=mixed
KillSignal=SIGTERM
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

Directive placement rules: `Description`, `After`, `Wants`, `StartLimitIntervalSec`, `StartLimitBurst` are only valid in `[Unit]`; `Restart*`, `Timeout*`, `Kill*`, `User`, `Group`, `ExecStart`, hardening, `ReadWritePaths`, `UMask` only in `[Service]`; `WantedBy` only in `[Install]`. Validator must parse INI sections and reject any misplaced/unknown directive, shell metacharacters, missing trailing newline, wrong paths/users/modes, or hardening omissions.

Behavior:

- `Wants=`/`After=` only: Bot has no hard dependency on H2MP server; if server unavailable, Bot stays idle/retries socket every 5s; H2MP core install/health never depends on Bot.
- No `RuntimeDirectory=`: tmpfiles owns `/run/h2mp-bot`; server creates socket; Bot never writes `/run/h2mp-bot`, never accesses `/run/h2mp` or helper/authd/agent sockets, no DB/Core access.
- Controlled token rotation: runtime-config `drain_required=true` with changed version → Bot drains in-flight up to `drain_timeout_seconds` (10s), persists non-authoritative offset atomically, reports `draining`, exits **75**; `Restart=on-failure` restarts; new process fetches runtime-config and loads the desired token in memory only. Crash-loop protection enforced by `[Unit]` `StartLimitIntervalSec=300`/`StartLimitBurst=5`: after 5 starts in 300s systemd enters failed state; operator/doctor sees `bot_service_active=false` and failure; no infinite restart loop.
- Deactivation/disabled/failed: Bot stops polling, drains in-flight up to 10s, reports `idle`, stays process alive periodically checking runtime-config every 5s (no exit/restart loop). Token never written to disk/config/log/argv/env.
- SIGTERM: stop new updates, drain in-flight up to 10s, persist offset/state atomically, exit 0. SIGKILL after `TimeoutStopSec=20s` only if hung; data loss bounded to non-authoritative offset/cache; DB idempotency protects duplicate effects.
- Dependencies/ordering: after network-online, server, tmpfiles setup; `h2mp-server.service` remains independent and starts without Bot; uninstall/reinstall stops Bot first; systemd socket/unit validation exact.

## 2. Installer, helper, tmpfiles, panel-only exact integration (OPS-03)

### 2.1 Bundle/channel/options

| Channel/option | Installed binaries/units | Bot component |
|---|---|---|
| `ChannelStandalone` (default/panel install) | `h2mp-server`, `h2mp-helper`, `h2mp-authd`, `h2mp-agent`, `h2mp-bot` (incl units/config); `h2mp-bot` included in `RequiredBundleBinaries`/`RequiredBundleUnits`; bot version manifest optional `bot_version:string`, `min_schema_version:int` validated | Installed by default; `--skip-bot` omits binary/unit/config/user/runtime dirs and reports `not_installed`; core still succeeds |
| `PanelOnly` (`install.Options.PanelOnly` = standalone bundle minus agent/core) | `h2mp-server`, `h2mp-helper`, `h2mp-authd`, `h2mp-bot`; agent/hysteria/core binaries and units excluded; same bundle manifest channel `standalone` with panel-only filter | Installed by default on PanelOnly hosts unless `--skip-bot`; bot/helper/socket operations identical to standalone |
| `ChannelAgent` | Agent/authd/core client artifacts only; explicitly rejects `h2mp-bot`/`h2mp-bot.service`/helper/server artifacts; `RequiredBundleBinaries/Units` exclude bot | Never installed (bundle validation rejects bot artifacts) |

`install.Options.PanelOnly` filters agent/core units; `PanelOnly` is not a separate bundle channel; docs use `standalone`, `agent`, `PanelOnly` consistently. Reinstall with bot when previously `--skip-bot` installs missing component preserving DB/token/state.

### 2.2 Service users, dirs, config, tmpfiles

- Helper `EnsureServiceUsers`: adds/ensures system user/group `h2mp-bot` (nologin, no home, no supplementary `h2mp` group). `RemoveServiceUsers` only explicit uninstall `RemoveUsers=true`; default uninstall preserves user/data.
- Dirs exact:
  - `/etc/h2mp-bot` `0755 root:root`; `/etc/h2mp-bot/bot.json` `0640 root:h2mp-bot`.
  - `/var/lib/h2mp-bot` `0700 h2mp-bot:h2mp-bot`.
  - `/run/h2mp-bot` `0750 h2mp:h2mp-bot` created by tmpfiles and ownership/mode verified by server; socket `/run/h2mp-bot/control.sock` owned `h2mp:h2mp-bot` mode `0660`; stale socket cleanup only if socket file and not active; no symlink traversal (lstat/ownership checks).
- `bot.json` strict non-secret JSON exact schema: `{"socket_path":"/run/h2mp-bot/control.sock","poll_interval_seconds":5,"log_level":"info","max_inflight":16,"drain_timeout_seconds":10}`; bounds poll 1..60, max_inflight 1..64, drain 1..60, log_level debug|info|warn|error; unknown fields rejected; no token/secret allowed.
- tmpfiles file `/etc/tmpfiles.d/h2mp-bot.conf` root:root 0644 exact line: `d /run/h2mp-bot 0750 h2mp h2mp-bot -`.
- Helper fixed op exact: privileged helper protocol adds fixed operation `tmpfiles.create` (closed enum) with no arguments accepted from caller; helper executes `/usr/bin/systemd-tmpfiles` with exact argv `["/usr/bin/systemd-tmpfiles","--create","/etc/tmpfiles.d/h2mp-bot.conf"]` using fixed absolute path, no shell, no caller-supplied path/args, timeout 10s, captured sanitized exit code; installer calls this helper op after installing tmpfiles file; server runtime never calls helper tmpfiles op. If helper/systemd-tmpfiles fails or binary missing: Bot stage fails with `bot_tmpfiles_failed`, H2MP core remains healthy/successful; tmpfiles file remains installed for reboot; installer result records safe bot error; rerun install retries. Server startup verifies `/run/h2mp-bot` exists with exact ownership/mode; if missing or wrong, server does not create/chown it (user `h2mp` cannot chown to `h2mp:h2mp-bot`), fails closed bot socket creation with `bot_socket_dir_unavailable`, keeps core healthy, and Bot remains idle; reboot tmpfiles recreates the directory.
- `h2mp-server.service`: add `ReadWritePaths=/var/lib/h2mp /run/h2mp /run/h2mp-bot`; ExecStart flags `--bot-socket /run/h2mp-bot/control.sock --bot-socket-mode 0660 --bot-allowed-user h2mp-bot`; server flags/config fields exact; `BotAllowedUID` resolved from OS at startup fail closed if unknown; `BotAllowedGID` defaults user's primary group; socket creation only if bot socket path configured; no dependency H2MP→bot.
- Helper `fixedServiceUnits` includes `h2mp-bot.service`; `Systemctl` allowlist includes it for installer/doctor privileged CLI; helper RPC `service.*` remains instance-only and does not expose arbitrary bot control via bot-accessible surface; helper ops authenticated by privileged installer/doctor as existing; `validateUnitContent` validates `h2mp-bot.service` exact sections/directives/hardening; `install/doctor.go` checks bot user/dirs/tmpfiles/unit/socket/config/token state no secrets.
- Runtime/uninstall/rollback lists include bot unit/binary/config/state/tmpfiles/runtime dir/socket/user; default uninstall preserves `/var/lib/h2mp-bot` and DB token data; explicit purge removes component and tmpfiles file; no data deletion by default (OD-14).

### 2.3 Installer workflow and failure isolation

1. Install/verify H2MP core first (server/helper/authd/agent per channel), health ready; core success independent of Bot/Telegram.
2. Unless `--skip-bot` or ChannelAgent: create user/dirs/tmpfiles file, invoke helper `tmpfiles.create`, install bot binary/unit/config, validate unit, enable/start bot idle/unconfigured; bot does not pollTelegram without active token (`pending_activation` never serves token).
3. Token provisioning after H2MP healthy via authenticated web API over loopback/HTTPS using existing owner session Stage 2b; token input hidden TTY/FD/file descriptor/env name; never argv/config/wizard-state/log; Telegram unavailable/invalid leaves core installed and bot idle/pending/failed per token contract; installer result `bot_status` safe; retryable via web panel/reinstall.
4. Failure isolation exact: any bot user/tmpfiles/binary/unit/config/token failure sets `bot_status` failure and attempts bot stage rollback (stop/remove new bot unit/binary if not previously present) without failing H2MP core or rolling back core DB; no partial enabled bot polling; `--skip-bot` leaves component `not_installed`, web panel offers rerun install; reinstall preserves token versions/DB/state.

## 3. Backup, restore, upgrade, rollback, startup maintenance (retention corrected)

### 3.1 Startup maintenance gate (final)

`h2mp-server serve` before binding HTTP/bot socket/ready:

1. Open DB, verify/migrate/check schema; fail closed `migration_incomplete` if incomplete.
2. Run startup maintenance transaction(s): external-effect reconciliation startup pass, desired-state reconciliation, idempotency/outbox checks, audit/ledger integrity checks. **No retention sweep, no automatic deletion, no post-restore purge** (seven-day policy withdrawn; OD-14 unresolved). Startup never deletes support/temp/support-message/processed-update/notification/idempotency rows based on timestamps.
3. Only after maintenance completes bind API/bot socket/readiness; health includes maintenance state; bounded retry/fail readiness with process alive but not ready on failure; no customer/bot exposure.
4. Bot starts after server ready and only loads token per runtime-config; `pending_activation` no token.

### 3.2 Backup/restore final contract (no scrub)

- **Backups are complete consistent copies of H2MP DB state** (SQLite snapshot `VACUUM INTO` snapshot; PostgreSQL logical `pg_dump` custom format; base backup/PITR) encrypted and integrity-verified. No `retention.ScrubSnapshot`, no scratch DB scrub, no `--allow-unscrubbed`, no deletion/blanking of support/notification/outbox/idempotency/sensitive-op/processed-update rows or payloads in backups. Existing `app/backup.go` snapshot+encrypt and `scripts/pg-backup.sh` dump+encrypt paths must remove/never add seven-day scrub logic; backup includes encrypted bot token ciphertext/card ciphertext/sensitive operation data needed for faithful restore under master key. Backup retention/archive deletion policy is operator/owner decision (`OD-03`/`OD-14`), no invented default deletion.
- **SQLite backup:** consistent `VACUUM INTO` snapshot, `PRAGMA integrity_check`, encrypt via existing envelope, write archive atomically; scheduled/CLI/installer pre-upgrade/rollback snapshots all use same full backup; failure leaves no partial/plaintext archive (temp 0600 removed).
- **PostgreSQL logical backup/PITR:** `pg_dump --format=custom` encrypted via existing `pg-archive encrypt`; restore `pg_restore` verify schema/integrity; PITR/base backup scripts record integrity and require H2MP startup maintenance before exposing services; no scrub/scratch DB/DSN requirement; no claim of seven-day retention across backups/WAL.
- **Restore:** refuse active `h2mp-bot.service` and `/run/h2mp-bot/control.sock`; stop order Bot → instance units → agent → helper → server → authd; restore DB/verify schema/integrity/migrate; preserve pre-restore DB/WAL/SHM handling as existing; restore binaries/units incl bot snapshot when present; ensure master key/mode; start authd→server→helper→agent (instances on demand)→`h2mp-bot` only if installed and active token state; startup maintenance runs reconciliation/integrity only (no purge); Bot runtime-config `disabled|idle|pending_activation` if no active token. Full data restored faithfully; no automatic deletion; no duplicate financial effects due permanent business keys/ledger reconciliation.
- **Upgrade:** pre-upgrade full backup includes Bot state/tokens/ciphertext; stop Bot before server migration; migrate; start server/maintenance; start Bot after ready; failure rollback via pre-upgrade backup + previous binaries/units and external state resync; no old binary on newer schema.
- **Rollback:** forward-only schema; restore pre-upgrade backup (full data), restore previous binaries/units, reset/re-sync Authd/Agent local state per protocol contract; Bot restored with preserved token versions/activation state; no retention purge/scrub.
- **Uninstall/reinstall:** preserve DB/state/config/data by default; explicit purge removes component artifacts/data only with confirmation; no automatic retention deletion.

## 4. Doctor/health/install status exact schemas (OPS-09)

Fields exact; nullable fields present as null; no secrets/token/ciphertext/card/hash:

`GET /healthz` (core) includes `{status:"ok|starting|maintenance_failed", maintenance:"pending|complete|failed", schema_version:int, external_effects:{pending:int,dispatched:int,failed:int,dead_letter:int}, bot:{installed:bool, activation_state:string, component_state:"installed|not_installed|degraded|failed", last_report_at:string|null, failure_code:string}}`; core health never fails because Bot/Telegram unavailable; `schema_version` derived from `store.SchemaVersion` (not hardcoded).

`h2mp-server doctor --json` exact:
```
{
 "schema_version": int,
 "core": {"ok":bool, "checks":[{"name":string<=64,"status":"ok|warn|fail","code":string<=64}]},
 "bot": {
   "installed": bool,
   "component_state": "installed|not_installed|degraded|failed",
   "activation_state": "disabled|idle|pending_activation|activating|active|rolling_back|failed",
   "bot_state": same enum,
   "user_ok": bool,
   "dirs_ok": bool,
   "tmpfiles_ok": bool,
   "unit_ok": bool,
   "unit_section_ok": bool,
   "config_ok": bool,
   "socket_ok": bool,
   "socket_mode_ok": bool,
   "token_state": "none|pending_validation|validated_pending_activation|activating|active|previous_valid|failed|revoked",
   "last_error_code": string<=64
 },
 "database": {"ok":bool, "schema_version":int},
 "backup": {"last_ok_at":string|null, "last_error_code":string<=64}
}
```
Exit code 0 if core+database ok and bot component absent/allowed or healthy/degraded nonfatal; non-zero only core/database/security failure; Bot failures reported nonfatal unless security check fails. Doctor never prints token/ciphertext/path secrets.

Installer result safe JSON: `{ok:bool, core_status:"installed|failed", bot_status:"installed|not_installed|skipped|failed|degraded", bot_error_code:string<=64, schema_version:int, services:[{unit,enabled,active}]}`; no token/secret. `system/environment`/web panel status uses same enums.

## 5. Master-key rotation and token/secret coverage (OPS-05 retained)

Rotation covers: `bot_token_versions.token_ciphertext` (`SecretAAD(tenant,versionID,"bot_token")`), `sensitive_operation_requests.encrypted_secrets` (`SecretAAD(tenant,requestID,"sensitive_operation_secrets")`), `reseller_withdrawals.card_number_ciphertext` (`SecretAAD(tenant,withdrawalID,"card_number")`), v2 credentials (`SecretAAD` v2), any encrypted receipt caption/token fields as existing. Rotation transaction/report exact Phase 0.5 doc 05 §4: dry-run report counts/failures no plaintext; real rotation rewraps all matching records with new key/old key decrypt verify, updates master key metadata atomically, verifies decrypt, audit no secrets; failure leaves old key/records unchanged or resumes idempotently; clears confirmation challenges/token hashes (security) not data deletion; backup/restore works with new key; old key cannot decrypt new ciphertext; tests `OPS-T03`, `OPS-T05`.

## 6. Failure/recovery requirements

- Installer failure at each bot step (`OPS-T02`, `OPS-T06`): core stays healthy; no partial unit enabled; rerun succeeds; tmpfiles/helper failure isolated; wrong UID/GID denied; reboot recreates runtime dir; unit crash-loop hits StartLimit (failed state).
- Restore/upgrade/rollback failure injection (`OPS-T03`): restore refuses active Bot; failure mid-restore leaves recoverable pre-restore backup/isolated state; startup maintenance failure blocks readiness; Bot doesn't start without valid active token; ledger/outbox/idempotency reconciliation no duplicate financial effect; no deletion of data.
- Key rotation failure (`OPS-T05`): no partial rewrap/old-key loss; retry idempotent.
- All **Specified / Not implemented / Not tested / Not runtime verified**.
