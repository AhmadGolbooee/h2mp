# Standalone Configuration (1.0.0-m13.2)

H2MP Standalone (Mode A) uses fixed, validated configuration files and
systemd units. Product binaries do not require or invoke a shell; privileged
actions are limited to fixed H2MP paths and typed Helper RPCs.

## Files

| File | Purpose | Owner/mode |
|---|---|---|
| `/etc/h2mp/agent.json` | Strict Agent config (server/helper sockets, state dir, accounting socket) | `h2mp-agent:h2mp-agent 0600` |
| `/etc/h2mp-authd/authd.json` | Strict authd config (control/CP/Agent accounting sockets, state/runtime dirs) | `h2mp-authd:h2mp 0600` |
| `/var/lib/h2mp/h2mp.db` | SQLite WAL control-plane database | `h2mp:h2mp 0600` |
| `/var/lib/h2mp/master.key` | Single 32-byte master key for envelope encryption and automated backup derivation | `h2mp:h2mp 0600` |
| `/var/lib/h2mp/install.json` | Non-secret installed release metadata | `root:root 0644` |
| `/etc/h2mp/instances/<name>/config.yaml` | Generated/modified Hysteria Core config (no update-check flag is in the unit ExecStart) | `root:hysteria 0640` (helper-managed) |
| `/etc/h2mp/instances/<name>/tls/*` | Materialised certificate/key for Core | `hysteria`-readable dirs, key `0600`, cert `0640` |
| `/run/h2mp-authd/ca.pem` | Local authd CA exchanged for Core `SSL_CERT_FILE` | `0644`, private CA key not exposed to Core |
| `/etc/h2mp/panel-tls/panel.crt`, `panel.key` | Wizard-managed panel TLS certificate chain and private key | `root:h2mp 0640`, dir `0750` |
| `/etc/h2mp/server-flags.env` | Non-secret server/TLS/Agent-gateway flags (`H2MP_SERVE_*`); argv wins | `root:root 0600` |
| `/var/lib/h2mp/agent-ca/` | Remote Agent CA (`agent-ca.crt` 0644, `agent-ca.key` 0600) | `h2mp:h2mp 0700` |
| `/etc/systemd/system/h2mp*.service` | Hardened unit templates installed from the verified release bundle | `root:root 0644` |

Generated Agent/authd configs are validated with their strict loaders. An
existing config file is never overwritten by install/upgrade; if invalid,
install/upgrade fails before mutating services and the operator must fix or
restore it. Paths are fixed and absolute; symlinks are rejected.

## Master key custody (single system)

- Only `/var/lib/h2mp/master.key` is used. It is generated once from the OS
  CSPRNG when absent, is exactly 32 bytes, `h2mp:h2mp 0600`, and is never
  printed, logged, placed in argv, stored in the database, or included in
  backup archives.
- Installer refuses to overwrite or loosen an existing key and fails on
  group/world-readable permissions.
- Envelope encryption in SQLite and authd/instance credentials derive from
  this key. Losing it makes encrypted DB values unrecoverable; keeping an
  offline encrypted escrow copy is an operator responsibility. Backups require
  both the archive key (manual recovery key or the master-derived automated
  key) and the original master key in place for stored secrets.

## Panel listener and TLS policy

- Default unit ExecStart has no `--listen` flag, so the server binds
  `127.0.0.1:8080` (loopback HTTP) when no flags/env/TLS are configured.
- The guided installer (`h2mp-wizard install`) can automatically issue and wire
  a panel certificate through Cloudflare DNS-01 (Let's Encrypt staging was
  verified in acceptance; production is NOT VERIFIED), writing
  `/etc/h2mp/panel-tls/` (`0750 root:h2mp`, files `0640`) and
  `/etc/h2mp/server-flags.env` (`0600`). The flags include the TLS
  cert/key/redirect listener and the remote Agent gateway
  (`H2MP_SERVE_AGENT_LISTEN=0.0.0.0:8443`,
  `H2MP_SERVE_AGENT_CA_DIR=/var/lib/h2mp/agent-ca`). Explicit `h2mp-server`
  argv flags take precedence over the flags file; environment variables fill
  only flags not set on the command line.
- Non-loopback binds are refused at startup unless TLS is configured via
  `--tls-cert`/`--tls-key` (or the wizard flags file). Certificate files must
  be readable by service user `h2mp`.
- For manual/other-provider access, keep loopback binding and terminate TLS in
  a same-host reverse proxy, optionally configuring `--trusted-proxy` for
  forwarded client IP handling, or use `--no-tls` with an SSH tunnel. Do not
  expose the loopback panel directly over plain HTTP.
- ACME HTTP-01 issuance for managed certificates is implemented and mock-CA
  verified; DNS-01 with the Cloudflare adapter is verified against real
  Cloudflare + Let's Encrypt **staging** through the wizard (real production
  issuance and real firewall apply via the wizard remain NOT VERIFIED).
  Certificate inventory private keys are envelope-encrypted; generated
  hot-reload material is written by the Helper under the instance directory and
  is never returned by the API.

## Runtime sockets and peer permissions

| Socket | Path | Mode | Access |
|---|---|---|---|
| Helper RPC | `/run/h2mp/helper.sock` | `0660` | root owner, group `h2mp-agent`; peer credentials checked |
| CP Agent protocol | `/run/h2mp/agent.sock` | `0660` | group `h2mp`, Agent user allowed |
| Authd internal/auth | `/run/h2mp/authd.sock`, `/run/h2mp-authd/control.sock` | `0660` | authd/CP peer checks |
| Agent accounting IPC | `/run/h2mp-agent/accounting.sock` | `0660` | authd ↔ Agent local quota accounting |
| Core auth callback | loopback HTTPS `127.0.0.1:20000/auth` | per-instance credentials in generated config | only pinned Core calls it with instance Basic auth |

Sockets are Unix sockets only; panel/Core listeners default to loopback.
`doctor` verifies socket type and mode; unprivileged `nobody` connections are
denied while the intended Agent/authd/CP peers are allowed.

## Service configuration and hardening

Units set `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`,
`PrivateTmp=yes`, `PrivateDevices=yes`, `ProtectClock/Kernel*/ControlGroups/Proc`,
`RestrictAddressFamilies`, `RestrictNamespaces`, `RestrictRealtime`,
`RestrictSUIDSGID`, `LockPersonality`, `MemoryDenyWriteExecute`, `RemoveIPC`,
`SystemCallArchitectures=native`, `UMask=0077` and minimal capabilities
(`h2mp-helper` only `CAP_NET_ADMIN CAP_CHOWN CAP_DAC_OVERRIDE CAP_FOWNER`;
Core only `CAP_NET_BIND_SERVICE`). Only `h2mp-helper` runs as root.

- `h2mp-server` `ReadWritePaths=/var/lib/h2mp /run/h2mp`
- `h2mp-helper` binds fixed systemctl/nft paths, `- /run/h2mp` write path
- `h2mp-agent` `ReadWritePaths=/var/lib/h2mp-agent /run/h2mp-agent`
- `h2mp-authd` `ReadWritePaths=/var/lib/h2mp-authd /run/h2mp-authd`
- `h2mp-instance@` uses `--disable-update-check`,
  `HYSTERIA_DISABLE_UPDATE_CHECK=1`, `SSL_CERT_FILE=/run/h2mp-authd/ca.pem`,
  and only loopback management/stat listeners configured per instance.

The unit templates are validated by the installer/doctor; edits that remove
required hardening tokens are rejected during upgrades and detected by
`doctor`. `systemd-analyze verify` and `systemd-analyze security` can be used
for operator review.

## Configuration hygiene

- Do not edit `/etc/h2mp/agent.json` or `/etc/h2mp-authd/authd.json` to point
  at non-fixed paths outside testing; loader validation and helper allowlists
  are intentionally narrow.
- Do not change owners/modes manually; `doctor` flags drift.
- Secrets belong in encrypted DB records or operator-managed files, never in
  configs, unit environment lines or logs.
- Changes to systemd units should be made through a future signed release or
  a reviewed drop-in; installer re-verification restores bundle unit content
  on upgrade.
