# 05 — Installer and Operations Review

**Area status: `NOT READY`**

## 1. Verified existing installer/service/operations capabilities

| Source | Verified behavior / limitation | Classification |
|---|---|---|
| `implementation/internal/release/bundle.go:33-91` | Signed multi-artifact bundle format; standalone requires fixed binaries (`h2mp`, `h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, `h2mp-wizard`) and fixed units; agent bundle rejects server artifacts. No `h2mp-bot` artifact/unit currently exists. | Verified existing capability/limitation |
| `implementation/internal/install/options.go:25-45,105-164` | Fixed paths (`/etc/h2mp`, `/var/lib/h2mp`, `/run/h2mp`, `/etc/systemd/system`, `/usr/local/lib/h2mp`, etc.); path validation; options for PanelOnly etc. | Verified existing capability |
| `implementation/internal/install/install.go:29-65` | Fixed required binaries/units and service order (`authd → server → helper → agent`); no bot. | Verified limitation |
| `implementation/internal/install/install.go:694-827,832-1041,1072-1140` | Fixed-path install/upgrade/rollback/uninstall: signed bundle verification, users, dirs, master key, binaries, core, units, config, migrations, bootstrap, start/health; upgrade pre-backup/snapshot/rollback; uninstall preserves config/data/master key/backups unless explicit purge. | Verified existing capability |
| `implementation/internal/helper/install.go:103-159` | Fixed service users only: `h2mp`, `h2mp-agent`, `h2mp-authd`, `hysteria`; `EnsureServiceUsers`/`RemoveServiceUsers` do not include `h2mp-bot`. | Verified limitation |
| `implementation/internal/helper/systemd_linux.go:117-169` | `fixedServiceUnits` allowlist only `h2mp-helper/server/agent/authd`; `Systemctl` allows fixed units plus `h2mp-instance@*`. No `h2mp-bot.service`. | Verified limitation |
| `implementation/internal/helper/units/h2mp-server.service:1-50` | Server unit runs `User=h2mp`, `RuntimeDirectory=h2mp`, `ReadWritePaths=/var/lib/h2mp /run/h2mp`, hardened. No `/run/h2mp-bot` access. | Verified limitation |
| `implementation/internal/helper/units/h2mp-agent.service`, `h2mp-authd.service`, `h2mp-instance@.service` | Existing hardened unit patterns (`NoNewPrivileges`, `ProtectSystem=strict`, `RestrictAddressFamilies`, `UMask=0077`, etc.). | Verified existing capability/pattern |
| `implementation/internal/helper/protocol.go:48-88` | Closed typed helper ops; no generic shell/path/unit surface; `service.*` RPC is instance-unit-only (`helper/systemd_linux.go:13-78`). | Verified existing capability/limitation |
| `implementation/internal/install/doctor.go` | Doctor checks fixed H2MP units/users/dirs/socket modes/posture; no bot checks. | Verified limitation |
| `implementation/internal/install/restore.go:118-269` | Offline restore refuses while fixed H2MP services active or agent socket exists; verifies integrity/schema/migrates; preserves previous DB; no bot stop check. | Verified limitation |
| `implementation/internal/backup/archive.go`; `app/backup.go` | Encrypted SQLite control-plane archive with master/recovery key modes; backup covers DB snapshot; master key separate; no live cutover in API restore. | Verified existing capability/limitation |
| `implementation/internal/helper/units/*.service`; `internal/logging/logging.go`; `docs/service-lifecycle.md:94-104` | Structured JSON logs to stderr/journald; in-memory ring buffer; no logrotate config; journald handles rotation. | Verified existing capability |
| `implementation/docs/installer-wizard.md:176-185` | Secrets enter via env var/FD/stdin/TTY, never argv; wizard-state stores no secrets; Cloudflare token delivered via secret FD/file. | Verified existing pattern |
| `implementation/internal/crypto/envelope.go`; `app/service.go:408-429`; `server/rotate_key.go` / `app/keyrotation.go` | Envelope encryption/master key and key rotation exist for existing encrypted fields; no generic Secret Store API/table for arbitrary bot token; rotation coverage is explicit per-field and must be extended for new secrets. | Verified existing capability/limitation |
| `implementation/internal/install/install_test.go`, `doctor.go`, `release/bundle_test.go` | Existing tests cover bundle/install/unit validation; no bot token/Telegram-unavailable/bot lifecycle tests. | Verified existing tests (not executed) |

## 2. Assessment of proposed installer/operations design

### 2.1 What is aligned with existing architecture
- Independent `h2mp-bot` service/user/unit, fixed paths, hardened systemd directives, no H2MP dependency on bot, independent stop/restart, optional install stage, failure isolation, preserving data on reinstall/uninstall, backup/restore stop-order, and systemd journal logging are consistent with H2MP's existing installer/helper model.
- Owner decisions for Telegram-unavailable installs are now recorded in Phase 0.1 docs: H2MP core install must succeed; bot may remain unconfigured/unactivated; unvalidated token never valid; provisioning retryable; web-panel validation/activation/token replacement. This is the right policy.

### 2.2 Blocking gaps / missing operational states

1. **Token provisioning/storage path remains explicitly "to be finalized".**
   - `docs/soosisvpn/05-installer-and-operations.md` says installer calls "a narrow authenticated H2MP provisioning endpoint (owner/bootstrap or helper-mediated secret handoff; exact implementation to be finalized)".
   - There is no existing generic Secret Store table/API in H2MP; existing encrypted secrets are per-domain columns with record-bound AAD (TOTP, DNS, notification, subscription token, client credential; `app/service.go:408-429`). The exact new schema/field/service/endpoint/AAD and installer handoff mechanism is not specified.
   - Need exact: token record schema/migration, encryption AAD, validation status fields, provisioning endpoint auth (bootstrap owner? step-up? helper FD?), installer/wizard call flow, failure/timeout/idempotency, no token in argv/env/log/state, web-panel validation/activation/replacement endpoints/UI/permissions/step-up.
   - Without this, installer and bot security cannot be implemented consistently.

2. **Operational token state machine is not complete.**
   - Approved policy requires states such as unconfigured / pending_validation / valid / failed / activated / disabled, but Phase 0.1 docs do not define a complete state machine and transitions, persistence fields, audit events, error reporting, UI/doctor representation, retry policy, or what `runtime-config` returns in each state.
   - Need exact state table/fields/transitions and behavior on:
     - install with no token supplied;
     - token supplied but Telegram unreachable/invalid format/`getMe` failure/rate-limited;
     - token replaced while bot running (how bot learns new token: restart, polling, socket push? old token in memory? revoke old token?);
     - token disabled/deactivated;
     - H2MP restore with token ciphertext/status;
     - master-key rotation/rewrap.
   - Token rotation during active operation is explicitly missing: `docs/05` says "re-fetched on startup/rotation; rotation revokes old token usage", but no mechanism to notify/restart/refresh bot without ambiguous active state.

3. **No exact installer/helper/systemd/tmpfiles integration.**
   - Required new service user `h2mp-bot`, unit `h2mp-bot.service`, runtime dir `/run/h2mp-bot` owned `h2mp:h2mp-bot` mode 0750, socket mode 0660, server access, tmpfiles creation at boot, helper allowlist additions, doctor checks, bundle required artifacts/channel rules, install metadata/status fields, upgrade/rollback snapshot/restore, uninstall removal/purge behavior are only described conceptually. Existing `helper/install.go`, `systemd_linux.go`, `install.go` fixed lists must change with exact allowlist/security validation/tests.
   - Existing `h2mp-server.service` has `ReadWritePaths=/var/lib/h2mp /run/h2mp`; adding `/run/h2mp-bot` and tmpfiles creation must preserve hardening and avoid exposing authd/agent sockets. Exact tmpfiles/unit/server change/tests absent.
   - Need exact boot/reboot/recovery behavior when `/run/h2mp-bot` is missing/stale/socket left by crash, and how bot handles missing socket/permission errors.

4. **Web-panel token/admin management is not specified beyond concept.**
   - Owner decision requires web-panel token validation/activation/replacement and Telegram admin-list management. Existing web panel/API has RBAC/step-up/CSRF/Origin patterns (`api/handler.go`, `web/src/router/index.ts`), but no proposed route schemas, permission codes, UI views, audit events, or tests for these new endpoints. Need exact design.

5. **Failure isolation/health/doctor state semantics incomplete.**
   - Need explicit health/doctor output states for bot absent/disabled/unconfigured/pending_validation/failed/active/degraded/outbox backlog; H2MP `/api/v1/system/health` must not fail due bot; installer result schema/exit behavior when bot skipped/failed; how retry is triggered from installer/web panel; logs/audit.
   - Need exact `h2mp-bot` health endpoint/CLI/status file contract (not defined), socket health check, Telegram connectivity check policy, and no ambiguous "active" state when token unvalidated.

6. **Backup/restore integration incomplete for bot lifecycle.**
   - Existing restore refuses only while H2MP fixed services active/agent socket exists (`install/restore.go:250-262`); it must be extended to refuse while `h2mp-bot` is active and to start H2MP before bot. Exact stop/start order, unit checks, restore of bot token/status/outbox/confirmations/receipt records/claims, and post-restore reconciliation/retry are not implemented/specified in detail.
   - Existing backup SQLite archive covers DB only; PostgreSQL uses scripts (`scripts/pg-backup.sh`). Need exact commerce backup coverage test and restore version checks; receipts/support attachments remain in Telegram, only metadata; document/verify.
   - Master-key rotation must rewrap bot token/card ciphertext; current rotation code/tests cover known fields; exact new-field registration/tests missing.

7. **Upgrade/rollback sequence with multi-subscription/Authd/Agent compatibility not fully concrete.**
   - Existing upgrade stops fixed services, snapshots binaries/units, pre-upgrade DB backup, migrates, health-checks, rolls back on failure (`install.go:832-1041`). Adding bot and multi-subscription Authd/Agent protocol v2 requires exact ordering/compatibility gate: CP/schema first, node authd/agent upgrade waves, bot upgrade after schema, what happens if node upgrade partially succeeds, rollback boundary (old binary refuses newer schema), and stop/start of bot during upgrade. Phase 0.1 describes direction; no concrete orchestration/tests.

8. **Token validation with Telegram unavailable still lacks concrete testable behavior.**
   - Policy is approved, but no exact `getMe` request timeout/retry/backoff, error classification (network vs invalid token vs rate limit), safe error redaction, installer behavior (continue H2MP install vs report warning), wizard state, or web-panel activation endpoint behavior is specified. Need exact spec/tests.

9. **Logging/secret redaction for bot/installer.**
   - Existing logger redacts patterns (`logging/logging.go`, `config/config.go`), but bot/installer token/card/receipt/File ID redaction patterns and scan tests are not defined; need canary tests and explicit no-token-in-argv/env/config/state guarantees.

## 3. Required corrections / evidence

- Normative token schema/state machine/provisioning API/installer flow/web-panel endpoints/UI/audit; explicit Telegram `getMe` timeout/error/retry/redaction behavior.
- Exact helper/user/unit/tmpfiles/server runtime-dir changes with hardening/validation/tests; bundle channel artifact rules; doctor/install metadata/health schema.
- Exact active token rotation refresh/restart/revocation behavior and master-key rewrap coverage.
- Exact backup/restore stop/start/check/reconciliation integration and tests.
- Exact upgrade/rollback orchestration for H2MP + bot + multi-sub Authd/Agent protocol boundaries.
- Evidence: fresh install, install with Telegram unavailable/invalid token, retry/activation/token replacement, bot failure isolation, reboot, upgrade/rollback, backup/restore, uninstall/reinstall, doctor/health, secret scan tests. None executed in this review.

## 4. Conclusion

**Area status: `NOT READY`.** The operational direction is consistent with H2MP's installer/helper architecture, and the owner's Telegram-unavailable policy is sound, but the provisioning/secret integration, operational state machine, systemd/tmpfiles/helper/unit changes, web-panel management, token rotation, and backup/restore/upgrade details are not yet precise enough to implement safely.
