# Troubleshooting

Run `/usr/local/lib/h2mp/h2mp-helper doctor` first; it checks users,
metadata, Core hash/version (full profiles), binaries, mode/owner custody,
master key format, strict configs, unit hardening, listener policy, socket
type/mode, fixed unit activity and service accounts without printing secrets.
On a Remote Node use `h2mp-helper doctor --mode agent`. Control Plane-only
installs intentionally have no `h2mp-agent`, Hysteria core or instance unit;
doctor reports their absence as PASS checks.

## Install/upgrade failures

| Symptom | Cause / resolution |
|---|---|
| `unsupported Linux distribution ...` or unsupported arch/systemd | Host is outside the verified matrix: Linux amd64 on Ubuntu 22.04/24.04, Debian 12+ or RHEL-family 9 with systemd 249–257 and nftables installed. No production override. |
| `nftables is required (missing /usr/sbin/nft)` | Install nftables first: `apt-get install -y nftables` (Debian/Ubuntu) or `dnf install -y nftables` (RHEL-family), then rerun the wizard/helper. The check fails before any host mutation. |
| `127.0.0.1:8080 is already in use` | Another process occupies the pre-TLS panel listener. Stop it (or remove the partial non-H2MP process) and rerun. On an existing H2MP installation the wizard skips this check for resume/upgrade. |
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
- Panel not reachable remotely: with `--no-tls` the default bind is loopback
  `127.0.0.1:8080` by design — use an SSH tunnel (`ssh -L 18080:127.0.0.1:8080
  user@host`) or configure TLS. With the wizard TLS stage the panel listens on
  HTTPS `:443` and HTTP `:80` redirects with `308`; open TCP 80/443 (and 8443
  for remote Agents) in the provider firewall. Never expose plain HTTP on a
  public interface.
- Cloudflare preflight / DNS-01 failure: verify the API token has Zone:Read +
  DNS:Edit for the specific zone, the hostname belongs to that zone, outbound
  HTTPS works, and DNS is delegated to Cloudflare. The wizard checks the zone
  before storing the token and redacts tokens in errors. Try `--staging` while
  diagnosing; Let's Encrypt production issuance is not verified in acceptance.
- Panel certificate warning in the browser: expected with `--staging` (the
  staging CA is untrusted). For a browser-trusted certificate omit `--staging`
  on a real domain after validating DNS/firewall; production issuance is
  implemented but NOT VERIFIED in this campaign.
- Wizard/helper missing or failed after partial install: rerun the same
  `h2mp-wizard install` command. State is saved after each stage in
  `/var/lib/h2mp/wizard-state.json`, completed stages are skipped, the admin
  password is requested again for resume, and the wizard self-bootstraps the
  helper from the verified bundle. For a completed install, `--upgrade` forces
  the helper upgrade path.
- Remote node enrollment failure: confirm TCP 8443 is reachable from the node
  to the Control Plane, `--control-plane https://<panel-host>:8443` is correct,
  `--cp-ca-file` matches the Control Plane certificate chain, and the one-time
  token file is `0600`, unexpired and unused. Check
  `journalctl -u h2mp-agent` on the node and `h2mp-helper doctor --mode agent`.
  A server that already has an enrolled agent rejects a second enrollment
  token with `409`; a revoked server also rejects new tokens with `409`.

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
