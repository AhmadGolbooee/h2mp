# Standalone Installation and Uninstall (M11)

## 1. Obtain and trust a signed release bundle

A release consists of `h2mp-<version>-linux-amd64/` and a deterministic
`h2mp-<version>-linux-amd64.tar.gz`. The bundle contains five static Go
binaries (`h2mp`, `h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`),
the pinned official Hysteria Core (`core/hysteria-linux-amd64` v2.14.1),
five hardened systemd unit templates, `manifest.json`, `manifest.sig`,
`SHA256SUMS`, `public.key`, `sbom.json` and docs.

**Never trust `public.key` inside the bundle by itself.** Obtain the trusted
release public key through a separate trusted channel and pass it explicitly
with `--public-key`.

The release build/test key is a disposable test key; production signing key
generation/custody/ceremony remains G-D10/M13 and is not shipped or committed.
For build/verification commands see `release-artifacts.md`.

## 2. Install (root, Ubuntu 24.04 amd64)

Extract the tar.gz to a root-owned temporary directory, then run the bundle's
`h2mp-helper` from the extracted directory (it installs itself under
`/usr/local/lib/h2mp`):

```bash
sudo /path/to/h2mp-1.0.0-m11-linux-amd64/bin/h2mp-helper install \
  --bundle /path/to/h2mp-1.0.0-m11-linux-amd64 \
  --public-key /path/to/trusted-release.pub \
  --secret-fd 3 \
  --json 3>/root/h2mp-admin-secret.txt
chmod 0600 /root/h2mp-admin-secret.txt
```

- `--secret-fd N` (or an interactive TTY) is required for the first-run
  one-time Owner credential. The secret is written only to that descriptor and
  is never printed to stdout, logs or arguments. Non-interactive install without
  a secret channel fails closed before mutating the host.
- `--json` keeps stdout as one JSON result object; human progress goes to
  stderr. The result contains version, commit, schema version (`9`), bootstrap
  state, service state, installed Core SHA-256 and manifest SHA-256, never
  secrets.
- Optional flags: `--admin-username`, `--admin-display-name`, `--admin-email`,
  `--tenant-slug`, `--tenant-name`, `--instance-name`, `--start=false`.
- The installer verifies the bundle signature and every artifact hash/size,
  validates the pinned Core identity (hash/size/version/commit) and unit
  hardening content, rejects unknown/extra runtime files, symlinks and
  conflicting foreign files, checks the panel loopback port is free, creates
  fixed users/directories/keys/configs, applies forward-only migrations
  `0001`–`0009`, bootstraps the installation atomically, starts services and
  verifies `/healthz` plus all four fixed units.

### First-run secret handling

Use a restricted file/descriptor, store the one-time password in a password
manager, and change it at first login (`first-run-setup.md`). The one-time
password is shown only once and is rejected/expired by the existing bootstrap
rules; it is not stored in plaintext in the database.

### Idempotent/repeated install

Re-running the same signed release install on an initialised host is safe:
existing master key, database, configs, certs, backups and Owner credentials
are preserved; no new secret is generated/reset. If an earlier install stopped
after DB/bootstrap but before metadata/units were written, stop services and
re-run the same bundle; the installer resumes without resetting data or
credentials. A bundle with a different version/commit is rejected with an
instruction to use `upgrade`.

## 3. Installed layout, owners and modes

| Path | Owner:Group | Mode | Notes |
|---|---|---|---|
| `/usr/local/lib/h2mp/{h2mp,h2mp-server,h2mp-agent,h2mp-helper,h2mp-authd}` | `root:root` | `0755` | Release binaries |
| `/usr/local/lib/h2mp/hysteria` | `root:root` | `0755` | Verified pinned Core v2.14.1 |
| `/usr/local/bin/h2mp` | `root:root` | `0755` | Operator CLI entry |
| `/etc/h2mp/` | `root:root` | `0751` | Traversable config root |
| `/etc/h2mp/instances/` | `root:hysteria` | `0750` | Materialised instance configs/certs |
| `/etc/h2mp/certs/` | `root:root` | `0700` | Helper cert write allowlist |
| `/etc/h2mp/agent.json` | `h2mp-agent:h2mp-agent` | `0600` | Strict Agent config |
| `/etc/h2mp-authd/` | `h2mp-authd:h2mp` | `0750` | Authd config dir |
| `/etc/h2mp-authd/authd.json` | `h2mp-authd:h2mp` | `0600` | Strict authd config |
| `/var/lib/h2mp/` | `h2mp:h2mp` | `0700` | Control-plane state root |
| `/var/lib/h2mp/h2mp.db` (+WAL/SHM) | `h2mp:h2mp` | `0600` | SQLite WAL database |
| `/var/lib/h2mp/master.key` | `h2mp:h2mp` | `0600` | 32 random bytes, single master key |
| `/var/lib/h2mp/backups/` | `h2mp:h2mp` | `0700` | Encrypted `.h2mpbak` archives |
| `/var/lib/h2mp/restore-workspace/` | `h2mp:h2mp` | `0700` | Isolated restore workspace |
| `/var/lib/h2mp/helper/{,firewall}/` | `root:root` | `0700` | Helper snapshots |
| `/var/lib/h2mp/install.json` | `root:root` | `0644` | Installed release metadata (no secrets) |
| `/var/lib/h2mp-agent/` | `h2mp-agent:h2mp-agent` | `0700` | Agent state/identity/cache/WAL |
| `/var/lib/h2mp-authd/` | `h2mp-authd:h2mp` | `0700` | Authd CA/state/offline ledger |
| `/run/h2mp/` | `h2mp:h2mp` (systemd) | `0750` | `agent.sock`, `authd.sock`, `helper.sock` (`0660`) |
| `/run/h2mp-authd/` | `h2mp-authd:h2mp` | `0755` | control socket `0660`, local CA/cert exchange |
| `/run/h2mp-agent/` | `h2mp-agent:h2mp-agent` | `0755` | accounting IPC socket `0660` |
| `/etc/systemd/system/h2mp*.service` | `root:root` | `0644` | Hardened units, verified from bundle |

Fixed service accounts: `h2mp`, `h2mp-agent`, `h2mp-authd`, `hysteria` — system
users (`-r -U -M`, home `/nonexistent`, shell `/usr/sbin/nologin`). Only
`h2mp-helper` runs as root; the server, Agent, authd and Core instances never
run as root. **Deviation from preflight note:** Agent state lives in its own
`/var/lib/h2mp-agent` (`h2mp-agent:h2mp-agent 0700`) rather than under
`/var/lib/h2mp/agent`, because the server state root is `h2mp:h2mp 0700` and
the unprivileged Agent cannot traverse/own it safely. Doctor checks this path.

## 4. Post-install checks

```bash
/usr/local/lib/h2mp/h2mp-helper doctor --json
systemctl is-active h2mp-authd h2mp-server h2mp-helper h2mp-agent
```

`doctor` checks service users, metadata, pinned Core binary, five binaries,
all custody modes/owners, master key format, strict Agent/authd configs, unit
hardening content, panel listener policy, runtime Unix socket modes/type,
fixed unit activity and system service accounts. It prints no secret values.

## 5. Uninstall

Application removal stops/disables fixed and instance units, removes the five
unit templates, release binaries, CLI entry, runtime sockets/directories,
installed metadata, only the H2MP-owned `inet h2mp` nftables table, and removes
the empty `/usr/local/lib/h2mp` directory (foreign files are never recursively
deleted). **By default config, data, master key, certificates, backups and
service users are preserved.** Re-running uninstall is idempotent.

```bash
# Default: remove application only, preserve config/data/master key/certs/backups/users
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --json

# Explicit destructive options (each requires --confirm-purge):
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --purge-config --confirm-purge --json
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --purge-data --confirm-purge --json
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --remove-users --confirm-purge --json
```

- `--purge-config` removes `/etc/h2mp` and `/etc/h2mp-authd`.
- `--purge-data` removes `/var/lib/h2mp`, `/var/lib/h2mp-agent` and
  `/var/lib/h2mp-authd` (database, master key, backups, certs/instance data,
  authd CA/state). **Back up the master key and encrypted archives first**
  (`backup-and-recovery.md`).
- `--remove-users` removes only `h2mp`, `h2mp-agent`, `h2mp-authd`, `hysteria`
  users/groups; missing accounts are ignored.
- Passing any destructive flag without `--confirm-purge` fails before deleting
  anything. Unrelated files and other nftables tables are never touched.

A default uninstall followed by a reinstall of the same release reuses the
preserved database/master key/configs without resetting Owner credentials or
bootstrap state. For full clean-host recovery see `backup-and-recovery.md`.

## M13 platform/status addendum

M13 extends validated installation to amd64 Ubuntu 22.04/24.04, Debian 12+
and RHEL-family 9 (Rocky 9 tested) on systemd >= 249, with the same signed
installer and fail-closed unsupported-platform checks. Schema in M13 is 11;
upgrades crossing new migrations should run the new bundle's helper. Artifacts
in examples above are historical M11 names; see `platform-support.md`,
`upgrade-and-rollback.md` and `known-limitations.md` for current status.