# Troubleshooting (M11 Standalone)

Run `/usr/local/lib/h2mp/h2mp-helper doctor` first; it checks users,
metadata, Core hash/version, binaries, mode/owner custody, master key format,
strict configs, unit hardening, listener policy, socket type/mode, fixed unit
activity and service accounts without printing secrets.

## Install/upgrade failures

| Symptom | Cause / resolution |
|---|---|
| `unsupported Linux distribution ... Ubuntu 24.04` or unsupported arch/systemd/nft | Host is outside verified matrix; install only on Ubuntu 24.04 amd64 with systemd 255/nftables 1.0.9 (G-D03/M13 for broader support). No production override. |
| `release bundle verification failed: invalid manifest signature` | Wrong trusted public key or modified manifest/signature. Use the separately trusted public key; never trust bundle `public.key` blindly. |
| `artifact ... size mismatch` / missing unit / wrong Core | Tampered or incomplete bundle. Re-download and verify `SHA256SUMS` and signature. |
| `conflicting file or directory ... exists` | Foreign file present in an H2MP-managed path. Inspect and move it; installer never overwrites unknown files. |
| `existing agent config is invalid` / authd config invalid | Config was edited/corrupted. Restore known-good config (strict loaders reject unknown/unsafe fields) then retry. |
| `first-run install requires an interactive TTY or --secret-fd` | Provide `--secret-fd 3` with a `0600` destination or run with a TTY. Non-interactive install fails before host mutation. |
| `panel listen address 127.0.0.1:8080 is unavailable` | Another process occupies port 8080. Stop it or choose a documented deployment with a free loopback port (unit listens 127.0.0.1:8080 by default). |
| `refusing downgrade from ...` / `older than bundle minimum` | Bundle version is older than installed or incompatible `min_version`; use a newer signed bundle or explicit restore/rollback procedure—never fake a downgrade. |
| `upgrade failed and was rolled back: ...` | Automatic rollback restored binaries/DB/units/services; inspect the error and pre-upgrade backup path returned. |
| `refusing to overwrite existing master key` / insecure key mode | Do not replace the master key; fix mode to `0600 h2mp:h2mp` or restore escrow. |

## Service/health issues

- `dependencies.authd=unavailable` / `status=degraded`: check
  `systemctl status h2mp-authd` and journal. Restart authd; server resyncs
  within seconds. Verify `/run/h2mp-authd/control.sock` mode `0660`.
- `dependencies.local_agent=offline|stale`: check `h2mp-agent` journal and
  `/run/h2mp/agent.sock`; verify `/var/lib/h2mp-agent` ownership/mode
  `h2mp-agent:h2mp-agent 0700`. After clean-host restore, clear fresh Agent
  state so identity re-bootstraps from restored DB.
- Core instance auth denied with `agent_accounting_unavailable`: quota-checked
  authd offline path could not reach Agent local accounting IPC because both CP
  and Agent were unavailable. Start Agent (and CP); existing Core process
  remains independent. Do not bypass fail-closed quota policy.
- Core fails to start `open /etc/h2mp/instances/<name>/config.yaml`: instance
  config not materialized after clean restore—re-apply instance configuration
  via API/UI/CLI and ensure Helper/Agent are healthy.
- `helper_unavailable` task errors: check `h2mp-helper` active, socket owned
  `root:h2mp-agent 0660`, and helper hardening/unit intact.
- `h2mp-server` crash/SIGKILL: systemd restarts; SQLite WAL recovery restores
  sessions/data. If repeated, inspect journal, disk space and file ownership
  (`h2mp:h2mp`, `/var/lib/h2mp` `0700`).
- Panel not reachable remotely: default bind is loopback `127.0.0.1:8080` by
  design. Use SSH tunnel or same-host TLS reverse proxy / configured TLS; do
  not change to plain HTTP on a public interface.

## Backup/restore issues

- `backup archive decryption failed (wrong key or tampered archive)`: use the
  correct recovery key (or master key for automated archives) and verify file
  integrity; wrong/missing keys fail before modifying DB.
- `refusing offline restore while h2mp-... is active`: stop fixed services
  (and any instance via `systemctl stop h2mp-instance@<name>`) first; ensure
  `/run/h2mp/agent.sock` is gone.
- Restore reports `integrity_ok` but stored secrets unreadable: original
  master key is missing/wrong; place the escrowed original key back (do not
  generate a new one).
- Clean-host restore loses instance config files/authd CA: expected—DB archive
  does not include `/etc/h2mp/instances` or authd pki. Re-apply instance config
  and let authd recreate CA/listeners; verify with real Core client.
- `backup verify` returns `verified=false` with wrong key: intended behavior,
  no secret leaked. Check recovery key custody.

## Posture/doctor findings

- Loose mode or wrong owner on DB/master key/config/dirs/units/sockets: fix
  with `chown`/`chmod` to the values in `standalone-installation.md`; doctor
  catches DB `0644`, master key `0644`, unhardened unit, loose socket `0666`,
  tampered Core binary, missing users/config/units.
- Tampered Core binary: reinstall the verified signed bundle (`upgrade` same
  version) and verify hash/size against pinned value.
- Socket permission denied for `nobody` is expected; only fixed service peers
  may connect. If Agent/authd cannot access a socket, verify its supplementary
  group membership via unit and socket owner/group/mode.

## Uninstall/reset caution

- Default `h2mp-helper uninstall` removes only application/units/runtime/
  `inet h2mp`; config/data/master key/certs/backups/users remain. Use
  `--purge-config --purge-data --remove-users --confirm-purge` only after
  backing up master key and archives; never delete data silently.
- Preserve unrelated nftables tables/files; uninstall removes only
  `inet h2mp` and H2MP-owned paths.

## Secrets and support bundles

Never paste `/var/lib/h2mp/master.key`, recovery keys, one-time credentials,
Owner/client passwords, subscription tokens, session cookies, or decrypted
instance config into tickets/logs. Product logs and API schemas redact secret
material; test/evidence canary scans cover journal, configs, state, CLI
outputs and backup archives.
