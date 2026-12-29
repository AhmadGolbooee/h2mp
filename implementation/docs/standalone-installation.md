# Standalone Installation and Uninstall

Release candidate: **`1.0.0-m17.2`** (Linux amd64; schema 17).

The recommended path is the guided `h2mp-wizard` inside the signed bundle.
The main installation walkthrough is in the root
[`README.md`](../../README.md); this page is the detailed reference.

## 1. Obtain and trust a signed release bundle

A release consists of:

- `h2mp-<version>-linux-amd64/` and deterministic
  `h2mp-<version>-linux-amd64.tar.gz` â€” **standalone bundle** used for the
  Standalone and Control Plane profiles (legacy `all-in-one` is accepted as an
  alias for Standalone). It contains:
  - six static Go binaries: `h2mp`, `h2mp-server`, `h2mp-agent`, `h2mp-helper`,
    `h2mp-authd`, `h2mp-wizard`;
  - pinned official Hysteria Core (`core/hysteria-linux-amd64`, v2.14.1);
  - five hardened systemd unit templates (`h2mp-helper`, `h2mp-server`,
    `h2mp-agent`, `h2mp-authd`, `h2mp-instance@`);
  - `manifest.json`, `manifest.sig`, `SHA256SUMS`, `public.key`, `sbom.json`,
    and `docs/` (`BUILD-INFO.txt`, `DEPENDENCY-INVENTORY.md`,
    `RELEASE-NOTES.md`);
  - `website/cloud-panah/{index.html,styles.css,app.js}` — the Cloud Panah
    static website, installed to `/usr/local/share/h2mp/cloud-panah` and served
    on the apex domain when the installer runs in apex mode.
- `h2mp-agent-<version>-linux-amd64/` and matching `.tar.gz` â€” **agent bundle**
  used for the Remote Node profile. It contains five static Go binaries
  (`h2mp`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, `h2mp-wizard`), the
  pinned Core, and the Agent/helper/authd/instance unit templates. It contains
  **no** `h2mp-server` binary and **no** `h2mp-server.service` unit.

**Never trust `public.key` inside the bundle by itself.** Obtain the trusted
release public key through a separate trusted channel and pass it explicitly
with `--public-key`.

The current `1.0.0-m17.2` candidate is signed with a disposable campaign Ed25519
test key; production signing-key generation, custody and ceremony remain
owner-controlled (`release-ceremony.md`). For build/verification commands see
`release-artifacts.md`.

## 2. Prerequisites

- Linux amd64 (x86_64): Ubuntu 22.04/24.04 LTS, Debian 12+, or Rocky/RHEL-family
  9, with systemd running (tested systemd 249â€“255).
- `nftables` installed (`/usr/sbin/nft`):
  `sudo apt-get install -y nftables` (Debian/Ubuntu) or
  `sudo dnf install -y nftables` (RHEL-family).
- At least 256 MiB free on the filesystem containing `/var/lib`.
- Root privileges for install/upgrade/uninstall.
- Outbound HTTPS to reach Cloudflare/Let's Encrypt.
- For automatic panel TLS: a Cloudflare-managed domain and an API token with
  Zone:Read + DNS:Edit (see the root README).

The helper and wizard fail fast with an install hint when `nftables` is
missing, before mutating the host.

## 3. Guided install (recommended)

Extract the standalone bundle and run its wizard as root:

```bash
sudo apt-get update && sudo apt-get install -y nftables
tar -xzf h2mp-1.0.0-m17.2-linux-amd64.tar.gz
cd h2mp-1.0.0-m17.2-linux-amd64
read -rsp 'Cloudflare API token: ' H2MP_CF_TOKEN; echo
export H2MP_CF_TOKEN
sudo --preserve-env=H2MP_CF_TOKEN ./bin/h2mp-wizard install \
  --profile standalone \
  --bundle "$PWD" \
  --public-key /path/to/trusted-release.pub \
  --apex-domain example.com \
  --panel-label panel \
  --ipv4 203.0.113.10 \
  --email admin@example.com \
  --staging \
  --cf-token-env H2MP_CF_TOKEN
unset H2MP_CF_TOKEN
```

The recommended `install.sh` flow asks only the configuration/apex domain and
optional panel subdomain for panel modes, then uses a private 0600 file
descriptor for the Cloudflare token; the wizard automatically creates/verifies
the four address records (apex A/AAAA DNS-only and panel A/AAAA TTL 300),
issues separate apex/panel certificates, wires TLS and reconciles local
firewall rules from the actual generated config with a per-port report.
### DNS configuration methods

The installer asks for a DNS method before certificate issuance:

- **Cloudflare API:** provide a Cloudflare API token; the wizard creates/updates
  A/AAAA records and uses DNS-01 through the existing provider integration.
- **Manual DNS:** no Cloudflare token is needed. For each required record the
  wizard prints `Type`, `Name`, `Value`, `TTL`, `Proxy` and `Purpose`, asks you
  to create it at your DNS provider, and verifies public propagation before
  continuing. Certificates are issued with ACME HTTP-01 (the panel must be
  reachable on port 80 during issuance). In Control Plane-only mode the apex
  record belongs to the Remote Node, so the apex certificate is issued with a
  manual `_acme-challenge.<apex>` TXT record instead. HTTP-01 certificates renew
  automatically via the panel's port-80 listener; manually-created DNS-01 apex
  certificates require re-running the wizard for renewal.
- Remote Node mode asks the same question for apex A/AAAA records and verifies
  manual records before continuing.

`--panel-label` is optional (empty generates a random 5-character subdomain).
Missing IPv6 is reported explicitly rather than silently skipped. The same
stage installs the Cloud Panah website files, writes the apex certificate/key
for the website host and enables static serving on the shared HTTPS listener
(`/healthz` on the apex host returns `{"status":"ok","service":"cloud-panah"}`);
the panel API/subscription routes remain panel-host only.

Profiles:

- `standalone`: full stack (panel + local Agent + Hysteria core + instance
  units). Legacy `all-in-one` is accepted as an identical alias and preserved
  only for backward compatibility; it is no longer shown in the menu.
- `control-plane`: genuinely **panel-only** (`h2mp-helper` gets
  `--panel-only`): installs only `h2mp`, `h2mp-helper`, `h2mp-authd`,
  `h2mp-server`; no `h2mp-agent` binary/config/state/unit, no Hysteria core
  and no `h2mp-instance@.service`. Metadata records profile
  `control-plane-only` and `h2mp-helper doctor` validates the absence checks.
  Local firewall automation is honestly reported `BLOCKED`; remote node
  Interface/hopping ports are reconciled on the responsible node.
- `node` is not driven through `install`; use `h2mp-wizard enroll` on the
  Control Plane and `h2mp-wizard enroll --node-side` on the node (section 9 of
  the README). Remote Node asks no panel domain.
- `--no-tls` skips DNS/TLS for a loopback-only install and `--no-firewall`
  skips the optional firewall stage. `--no-tls` exposes the panel only on
  `127.0.0.1:8080` (use an SSH tunnel).

The wizard verifies the signed bundle and self-bootstraps `h2mp-helper` from
`bin/h2mp-helper` when missing/different; no manual helper copy is needed.
It writes progress to `/var/lib/h2mp/wizard-state.json` after each stage
(`install`, `login`, `dns`, `certificate`, `tls`, `firewall`, `report`). A
failed run can be re-run with the same command: completed stages are skipped,
the panel password is requested again without repeating rotation, and the
port-8080 preflight is skipped because the installation is already recorded.
Use `--upgrade` on an existing completed install to force the helper upgrade
path.

Cloudflare token guidance (also printed by the wizard):

1. Open <https://dash.cloudflare.com/profile/api-tokens> â†’ Create Token â†’
   Custom token.
2. Permissions: Zone â†’ Zone â†’ Read **and** Zone â†’ DNS â†’ Edit.
3. Zone Resources: Include â†’ Specific zone.
4. Copy the token once; H2MP never stores it in plaintext or logs.

The A-record prompt is opt-in (`n` is the default; type `y` to let H2MP create
or verify the record). Proxied mode requires typing `full-strict` to
acknowledge that the wizard never changes zone-wide SSL/TLS settings. AAAA is
offered only after a strict public IPv6 reachability check (global public IPv6
source + successful outbound `tcp6` dial).

`--staging` is recommended for first validation and is what real-VM acceptance
used. Omitting `--staging` selects Let's Encrypt production (implemented, but
production issuance was not verified in acceptance). In real-VM acceptance,
firewall apply via the wizard was skipped with `--no-firewall`; open TCP
80/443/8443 in your cloud firewall/security group yourself.

## 4. Manual helper install (advanced/fallback)

```bash
sudo ./bin/h2mp-helper install \
  --bundle "$PWD" \
  --public-key /path/to/trusted-release.pub \
  --secret-fd 3 \
  --json 3>/root/h2mp-admin-secret.txt
chmod 0600 /root/h2mp-admin-secret.txt
```

- `--secret-fd N` (or an interactive TTY) is required for the first-run
  one-time Owner credential. It is never printed to stdout, logs or arguments.
  Non-interactive install without a secret channel fails closed.
- `--json` keeps stdout as one JSON result object; human progress goes to
  stderr. The result contains version, commit, schema version (`14`), bootstrap
  state, service state, installed Core SHA-256 and manifest SHA-256, never
  secrets.
- Optional flags: `--admin-username`, `--admin-display-name`, `--admin-email`,
  `--tenant-slug`, `--tenant-name`, `--instance-name`, `--start=false`,
  `--mode agent`, `--panel-only`, `--control-plane-url`, `--cp-ca-file`,
  `--enrollment-token-file`, `--enrollment-token-fd`.
- The installer verifies the bundle signature, every artifact hash/size/mode,
  pinned Core identity, unit hardening, rejects unknown/extra runtime files,
  symlinks and conflicting foreign files, checks nftables/platform/disk, creates
  fixed users/directories/keys/configs, applies forward-only migrations
  `0001`â€“`0012`, bootstraps the installation atomically, starts services and
  verifies health plus fixed units.

### Idempotent/repeated install

Re-running the same signed release install on an initialised host is safe:
existing master key, database, configs, certs, backups and Owner credentials
are preserved; no new secret is generated/reset. A bundle with a different
version/commit is rejected with an instruction to use `upgrade`.

## 5. Installed layout, owners and modes

The standalone/full layout installs:

| Path | Owner:Group | Mode | Notes |
|---|---|---|---|
| `/usr/local/lib/h2mp/{h2mp,h2mp-server,h2mp-agent,h2mp-helper,h2mp-authd}` | `root:root` | `0755` | Release binaries (Control Plane only omits `h2mp-agent`) |
| `/usr/local/lib/h2mp/hysteria` | `root:root` | `0755` | Verified pinned Core v2.14.1 (omitted in Control Plane only) |
| `/usr/local/bin/h2mp` | `root:root` | `0755` | Operator CLI entry |
| `/usr/local/bin/h2mp-wizard` | `root:root` | `0755` | Guided installer binary |
| `/etc/h2mp/` | `root:root` | `0751` | Traversable config root |
| `/etc/h2mp/instances/` | `root:hysteria` | `0750` | Materialised instance configs/certs |
| `/etc/h2mp/certs/` | `root:root` | `0700` | Helper cert write allowlist |
| `/etc/h2mp/panel-tls/` | `root:h2mp` | `0750` | Wizard-managed panel TLS (`panel.crt`/`panel.key` `0640`) |
| `/etc/h2mp/server-flags.env` | `root:root` | `0600` | Non-secret server/TLS/gateway flags |
| `/etc/h2mp/agent.json` | `h2mp-agent:h2mp-agent` | `0600` | Strict Agent config (omitted in Control Plane only) |
| `/etc/h2mp-authd/` | `h2mp-authd:h2mp` | `0750` | Authd config dir |
| `/etc/h2mp-authd/authd.json` | `h2mp-authd:h2mp` | `0600` | Strict authd config |
| `/var/lib/h2mp/` | `h2mp:h2mp` | `0700` | Control-plane state root |
| `/var/lib/h2mp/h2mp.db` (+WAL/SHM) | `h2mp:h2mp` | `0600` | SQLite WAL database |
| `/var/lib/h2mp/master.key` | `h2mp:h2mp` | `0600` | 32 random bytes, single master key |
| `/var/lib/h2mp/backups/` | `h2mp:h2mp` | `0700` | Encrypted `.h2mpbak` archives |
| `/var/lib/h2mp/restore-workspace/` | `h2mp:h2mp` | `0700` | Isolated restore workspace |
| `/var/lib/h2mp/helper/{,firewall}/` | `root:root` | `0700` | Helper snapshots |
| `/var/lib/h2mp/agent-ca/` | `h2mp:h2mp` | `0700` | Remote Agent CA (`agent-ca.crt` 0644, key 0600) created on gateway use |
| `/var/lib/h2mp/install.json` | `root:root` | `0644` | Installed release metadata (no secrets) |
| `/var/lib/h2mp/wizard-state.json` | `root:root` | `0600` | Non-secret resumable wizard state |
| `/var/lib/h2mp-agent/` | `h2mp-agent:h2mp-agent` | `0700` | Agent state/identity/cache/WAL (omitted in Control Plane only) |
| `/var/lib/h2mp-authd/` | `h2mp-authd:h2mp` | `0700` | Authd CA/state/offline ledger |
| `/run/h2mp/` | `h2mp:h2mp` (systemd) | `0750` | `agent.sock`, `authd.sock`, `helper.sock` (`0660`) |
| `/run/h2mp-authd/` | `h2mp-authd:h2mp` | `0755` | control socket `0660`, local CA/cert exchange |
| `/run/h2mp-agent/` | `h2mp-agent:h2mp-agent` | `0755` | accounting IPC socket `0660` (full profiles only) |
| `/etc/systemd/system/h2mp*.service` | `root:root` | `0644` | Hardened units, verified from bundle |

Fixed service accounts: `h2mp`, `h2mp-agent`, `h2mp-authd`, `hysteria` â€” system
users (`-r -U -M`, home `/nonexistent`, shell `/usr/sbin/nologin`). Only
`h2mp-helper` runs as root; the server, Agent, authd and Core instances never
run as root. Control Plane only does not install the Agent binary/unit/config or
the Hysteria core/instance unit (the `h2mp` group/user may still exist for
panel state).

## 6. Post-install checks

```bash
/usr/local/lib/h2mp/h2mp-helper doctor
systemctl is-active h2mp-authd h2mp-server h2mp-helper h2mp-agent
curl -sk https://127.0.0.1/healthz
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1/healthz
```

`doctor` checks service users, metadata, pinned Core binary, binaries (six on
full standalone; four on panel-only), custody modes/owners, master key format,
strict Agent/authd configs, unit hardening, panel listener policy, runtime Unix
socket modes/type and fixed unit activity. Expected counts in acceptance:
**35 PASS** for standalone/all-in-one and **34 PASS** for Control Plane only
(including `core_binary`, `agent_binary_absent`, `agent_config_absent`,
`unit_h2mp-agent.service_absent`, `unit_h2mp-instance@.service_absent`). It
prints no secret values.

The wizard's Stage 3 writes `/etc/h2mp/server-flags.env` with the panel TLS
paths, HTTP redirect listener and remote Agent gateway settings
(`H2MP_SERVE_AGENT_LISTEN=0.0.0.0:8443`,
`H2MP_SERVE_AGENT_CA_DIR=/var/lib/h2mp/agent-ca`). Explicit `h2mp-server`
argv flags take precedence over this file; environment variables fill flags
not set on the command line. The server unit's ExecStart omits `--listen`, so
the default `127.0.0.1:8080` is used when no TLS/env flags exist.

## 7. Uninstall

Application removal stops/disables fixed and instance units, removes unit
templates, release binaries (including `/usr/local/bin/h2mp-wizard`), CLI
entry, runtime sockets/directories, installed metadata, only the H2MP-owned
`inet h2mp` nftables table, and removes the empty `/usr/local/lib/h2mp`
directory (foreign files are never recursively deleted). **By default config,
data, master key, certificates, backups and service users are preserved.**
Re-running uninstall is idempotent.

```bash
# Default: remove application only, preserve config/data/master key/certs/backups/users
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --json

# Explicit destructive options (each requires --confirm-purge):
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --purge-config --confirm-purge --json
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --purge-data --confirm-purge --json
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --remove-users --confirm-purge --json

# Remote node (agent-only installation):
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --mode agent --json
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

## 8. Verification status for `1.0.0-m13.8`

The `1.0.0-m13.3` baseline real-VM acceptance on disposable Ubuntu 24.04 WSL2
VMs with real Cloudflare and Let's Encrypt staging passed for P1 standalone,
P2 control-plane (panel-only), P3 remote node, P4 all-in-one, mid-run resume,
nftables preflight failure and real Cloudflare A/AAAA upsert; see
`research/installer-remediation-evidence/` and
`research/installer-implementation-report.md` Â§7.

`1.0.0-m13.8` additionally verified on a live disposable test server: wizard
Let's Encrypt production panel certificate, H2MP-managed `inet h2mp` apply/
observe, public subscription delivery (URI/Clash/sing-box/JSON with Salamander
obfs) and a direct (no VPN) real sing-box 1.14.11 Hysteria 2 tunnel over UDP
443 with HTTP auth callback. A clean-VM wizard run through the fixed stage 3b,
automatic AAAA on a real IPv6 host, and Clash/Mihomo/mobile client handshakes
remain **NOT VERIFIED** (see `known-limitations.md`).
