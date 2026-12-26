# H2MP — Hysteria 2 Management Platform

H2MP is a self-hosted web panel and command-line tool for running and managing
[Hysteria 2](https://github.com/apernet/hysteria) proxy servers. It installs a
hardened control panel, manages Hysteria 2 server instances, issues and renews
TLS certificates through Cloudflare DNS-01, and can manage remote worker nodes
from one control plane.

**Current release candidate:** `1.0.0-m14.2` (Linux amd64, schema 16).

**Status:** release candidate published on GitHub as a pre-release. The bundles
are signed with a disposable campaign Ed2..19 test key; the production
signing-key ceremony and an independent penetration test are still
owner-controlled steps (see [Known limitations](#known-limitations)).

---

## 1. What H2MP does

H2MP gives you:

- A web panel and REST API (`h2mp-server`) with an embedded Vue 3 interface.
- A guided installer (`h2mp-wizard`) for four deployment profiles.
- Managed Hysteria 2 instances (`h2mp-instance@<name>.service`) using the
  pinned official Hysteria 2 Core v2.14.1.
- Automatic panel TLS certificates from Let's Encrypt using Cloudflare DNS-01,
  with optional A/AAAA record management and certificate auto-renewal.
- Client users, access profiles and subscription links (URI, Clash, sing-box,
  JSON, QR codes).
- Remote worker nodes that connect to a control plane over outbound mTLS — no
  inbound Agent port is opened on the node.
- Encrypted backups, upgrade/rollback, uninstall and a posture doctor.

### Architecture in one picture

```text
 Your browser / h2mp CLI
          │  HTTPS :443 (HTTP :80 redirects to HTTPS)
          ▼
   h2mp-server  (control panel + API; non-root)
     ├── h2mp-authd  (authentication + quota state; non-root)
     ├── h2mp-helper (root helper with fixed, typed operations)
     └── Hysteria 2 instances on UDP ports you choose
                 │
                 │ outbound mTLS :8443 (remote nodes only)
                 ▼
           h2mp-agent on remote nodes (no inbound port)
```

Only `h2mp-helper` runs as root and it accepts only fixed-path, typed
operations. The panel database, Unix sockets and internal APIs are never
public.

---

## 2. Requirements

### Server

- **Operating system:** Ubuntu 22.04/24.04 LTS, Debian 12+, or Rocky Linux /
  RHEL-family 9, on **amd64 (x86_64)**.
- **systemd** running as PID 1 (tested with systemd 249–2..).
- **nftables** installed (`/usr/sbin/nft` is required):
  - Ubuntu/Debian: `sudo apt-get update && sudo apt-get install -y nftables`
  - Rocky/RHEL-family: `sudo dnf install -y nftables`
- **Root or sudo access** to the server.
- At least **2.6 MiB free** on the filesystem containing `/var/lib`.
- Linux command-line tools used by the installer are normally preinstalled
  (`systemctl`, `useradd`, `curl`, `tar`, `sha2.6sum`).
- **Outbound HTTPS** so the server can reach Cloudflare and Let's Encrypt.
- **Inbound network ports:**
  - TCP `80` — HTTP to HTTPS redirect (opened by the wizard when TLS is wired).
  - TCP `443` — panel and API over HTTPS.
  - TCP `8443` — remote Agent gateway (used when you enroll remote nodes).
  - UDP ports you configure per Hysteria 2 instance (for example `24443`).
  - SSH `22` (or your SSH port) so you can administer the server.
- For automatic panel TLS: a domain managed by **Cloudflare DNS** and a
  Cloudflare API token (section 6). The panel hostname must have a DNS A
  record pointing to the server's public IPv4 address (the wizard can create
  it for you).

> **Testing note:** the `1.0.0-m13.3` installer acceptance was run on clean
> disposable Ubuntu 24.04 amd64 WSL2 VMs with real Cloudflare DNS and Let's
> Encrypt **staging**. `1.0.0-m13.4` added Salamander obfs support and the
> wizard firewall-stage fix; `1.0.0-m13.8` fixes the upgrade health probe for
> wizard-TLS panels. `1.0.0-m14` adds separated Panel/Hysteria2 apex domains,
> authoritative live Interface/global monitoring and per-Subscription
> concurrent connection limits. `1.0.0-m14.1` added arbitrary UDP Port Sets,
> loopback-safe Port Hopping redirects, helper firewall boot restore,
> Xray/Mihomo subscription compatibility fixes, and the helper runtime-directory
> fix that restores authd live CP socket access for limited subscriptions.
> `1.0.0-m14.2` fixes the post-config-apply accounting-target race where a
> rotated Core stats secret could create a persistent `stats_unavailable` gap
> that fails closed subscription delivery until reconciled. A
> live sing-box client tunnel (direct, no VPN),
> Let's Encrypt production panel certificate, local `inet h2mp` apply and a signed
> bundle upgrade from a wizard-TLS server were verified on a disposable test
> server. Physical/bare-metal hosts, independent hypervisor VMs, arm64 and
> other distributions are **not verified**. See
> [Known limitations](#known-limitations).

### Your computer

You only need a browser and an SSH client (or a terminal) to reach the server.
All examples below assume you are logged into the server over SSH and run
commands there.

---

## 3. Choose an installation profile

| Profile | Use it when | What gets installed | Bundle to download |
|---|---|---|---|
| **Standalone** | One server runs the panel and Hysteria 2 instances. This is the most common choice. | Panel + local Agent + Hysteria core + instance units | `h2mp-1.0.0-m14.2-linux-amd64.tar.gz` |
| **All-in-one** | Same as Standalone, named explicitly for a single host that is both control plane and node. | Same full stack as Standalone | `h2mp-1.0.0-m14.2-linux-amd64.tar.gz` |
| **Control Plane only** | You want a web panel that only manages separate remote nodes. | Panel only (`h2mp`, `h2mp-helper`, `h2mp-authd`, `h2mp-server`); **no** `h2mp-agent`, **no** Hysteria core, **no** local instance units | `h2mp-1.0.0-m14.2-linux-amd64.tar.gz` |
| **Remote Node** | You are adding a worker server to an existing Control Plane. | Agent + authd + helper + Hysteria core + instance units; **no** `h2mp-server` | `h2mp-agent-1.0.0-m14.2-linux-amd64.tar.gz` |

The standalone bundle is used for Standalone, All-in-one and Control Plane
profiles, and contains the full binary set; the Control Plane profile installs
only the four panel components and skips node-only components. The agent
bundle is used only for Remote Node and contains **no** `h2mp-server` binary
or unit.

---

## 4. Simplest installation — one command

On a fresh supported server (Ubuntu 22.04/24.04, Debian 12+ or Rocky/RHEL-family 9, amd64), log in over SSH and run:

```bash
curl -fsSL https://raw.githubusercontent.com/AhmadGolbooee/h2mp/master/install.sh | sudo bash
```

First, choose one of the four installation profiles from the menu:

1. **Standalone** — panel + local Hysteria 2 Agent/Core on this server (recommended)
2. **Control Plane only** — panel only; manage separate remote nodes (no local Agent/Core)
3. **Remote Node** — Agent only; join an existing Control Plane (asks for CP URL, CA and one-time enrollment token)
4. **All-in-one** — full stack panel + local Hysteria 2 (same as Standalone)

For panel profiles (1, 2, 4) the script asks for:

1. Panel hostname (for example `panel.example.com`)
2. Email address for Let's Encrypt
3. New admin password (at least 12 characters, entered twice, hidden)
4. Cloudflare API token (hidden; needs Zone:Read + DNS:Edit)

It then automatically installs `nftables` and basic prerequisites if needed,
downloads and verifies the signed standalone bundle `1.0.0-m14.2`, creates or
verifies the Cloudflare A record when a public IPv4 address is detected, issues
the panel TLS certificate through Let's Encrypt DNS-01, configures HTTPS +
HTTP redirect and the remote Agent gateway, starts the services and runs
`h2mp-helper doctor`.

When it finishes, open **`https://<your-hostname>/`** and log in as **`owner`**
with the admin password you entered. Open TCP `80`, `443` and `8443` in your
provider firewall. For a **Remote Node**, obtain the one-time token first on
the Control Plane with `sudo h2mp-wizard enroll --url https://127.0.0.1
--api-key-env H2MP_API_KEY --server node1` (requires an admin API key), then
run this script on the node and select option 3.

- **Staging test first:** `curl -fsSL https://raw.githubusercontent.com/AhmadGolbooee/h2mp/master/install.sh | sudo env H2MP_STAGING=1 bash` (staging certificates are not browser-trusted; omit for a real trusted certificate).
- **No domain or manual DNS/offline steps:** see [`implementation/docs/standalone-installation.md`](implementation/docs/standalone-installation.md) and [`implementation/docs/installer-wizard.md`](implementation/docs/installer-wizard.md).
- **Control Plane only, All-in-one and Remote Node profiles:** the same script handles Standalone; other profiles and manual helper/wizard commands are documented in [`implementation/docs/standalone-installation.md`](implementation/docs/standalone-installation.md), [`implementation/docs/installer-wizard.md`](implementation/docs/installer-wizard.md) and the [Centralized deployment guide](docs/deployment/centralized-server.md).

## .. Manual installer flow (advanced/offline fallback)

The wizard is the recommended path. If you prefer to call the signed helper
directly (or need a non-interactive installation), extract the bundle and run:

```bash
sudo ./bin/h2mp-helper install \
  --bundle "$PWD" \
  --public-key /path/to/trusted-release.pub \
  --secret-fd 3 --json 3>/root/h2mp-admin-secret.txt
chmod 0600 /root/h2mp-admin-secret.txt
```

The one-time `owner` credential is written only to the `0600` file (never
printed to stdout/logs). Use it for the first login and rotate it immediately
(section 8). Add `--panel-only` to `h2mp-helper install` for a panel-only
Control Plane host. For a factory-signed production build, follow
[`implementation/docs/release-ceremony.md`](implementation/docs/release-ceremony.md)
and use the trusted public key distributed by the owner, never an untrusted
copy.

---

## 6. Cloudflare API token and DNS

### Create the token

1. Sign in at <https://dash.cloudflare.com> and add your domain as a zone.
2. Open **My Profile → API Tokens → Create Token → Create Custom Token**.
3. Give it these two permissions:
   - **Zone → Zone → Read**
   - **Zone → DNS → Edit**
4. Under **Zone Resources**, choose **Include → Specific zone** and select only
   the domain you are installing (for example `example.com`).
.. Create the token and copy it once. Do not grant account, billing, SSL/TLS or
   cache permissions — H2MP does not need them.

The wizard runs a live Zone:Read + DNS:Edit probe before storing anything. If
the token is wrong or lacks a permission, installation stops before saving it.
When successful, the token is stored encrypted in the panel database and the
wizard discards the plaintext from memory. H2MP never writes the token to
logs, state files or command-line arguments.

### DNS records for the panel hostname

Before issuing a certificate, the panel hostname (for example
`panel.example.com`) must resolve through Cloudflare DNS. You have two choices:

- **Let the wizard manage it (recommended):** answer `y` to the A-record
  prompt. H2MP creates or verifies the A record pointing to the server's
  public IPv4 address; if the existing record has different content, the API
  returns a conflict instead of silently overwriting it.
- **Manage DNS yourself:** answer `n` and create the A/AAAA record in the
  Cloudflare dashboard before installing. The TLS challenge still works
  because H2MP publishes the DNS-01 TXT challenge through the API.

If you choose Cloudflare-proxied mode (`Proxy ...? y`), the origin must serve
valid HTTPS and the Cloudflare zone SSL/TLS mode must be **Full (strict)**;
the wizard requires typing `full-strict` to acknowledge that it never changes
zone-wide SSL settings. DNS-only (`n`) is the simplest and recommended setup
for a direct panel.

AAAA records are created only when the installer detects a global public IPv6
address and successful outbound IPv6 connectivity. Private, loopback and
link-local IPv4 addresses are rejected; you can enter your public IPv4 address
manually if detection cannot see it from inside the server.

For domains not managed by Cloudflare, or for a certificate you obtain
yourself, use `--no-tls`/manual TLS configuration and see
[`implementation/docs/standalone-configuration.md`](implementation/docs/standalone-configuration.md)
and [`implementation/docs/known-limitations.md`](implementation/docs/known-limitations.md).

---

## 7. Automatic TLS certificates and renewal

The wizard issues the panel certificate through **Let's Encrypt DNS-01** using
your Cloudflare token, writes the certificate/key to
`/etc/h2mp/panel-tls/`, and configures `h2mp-server` with HTTPS on port 443 and
an HTTP→HTTPS redirect on port 80. The certificate is marked for automatic
renewal, and H2MP's scheduled `cert_renew` job and certificate-expiry watch
check renewals.

- `--staging` uses Let's Encrypt staging (verified in acceptance; the
  browser does not trust staging certificates).
- Omitting `--staging` uses Let's Encrypt production (implemented; production
  issuance is **not verified** in the acceptance campaign).
- Renewal uses the same Cloudflare provider credential; if the token is
  revoked or DNS changes, renewal will fail and the expiry watch/report will
  surface the problem. Keep the token valid and the hostname DNS managed.
- TLS files are `0640 root:h2mp` in a `07.0 root:h2mp` directory; service
  flags live in `/etc/h2mp/server-flags.env` (non-secret, `0600`).

---

## 8. First login and the Setup wizard (Web Panel)

Open **`https://<your-hostname>/`** and log in as **`owner`** with the admin
password you entered during installation.

The Dashboard has an **Open setup wizard** banner (also available as
**Setup wizard** in the sidebar: `/onboarding`). It verifies each step from
server state — a step is never marked complete just because a button was
clicked:

1. **Panel TLS & DNS** — checks that a trusted certificate covers the panel
   hostname and that DNS resolves; links to Certificates and Firewall.
2. **Hysteria 2 instance** — one click creates a default instance on UDP `:24443`
   with **HTTP auth callback (platform managed)** authentication, the panel
   hostname as TLS SAN, automatic trusted-certificate selection, and automatic
   linking of the default access profile; it applies the configuration and
   starts the instance.
3. **Access profile** — created/linked automatically for a new instance; edit
   or manage profiles on **Access → Access profiles**.
4. **Client user** — create the first user in the wizard; the generated
   credential is shown once.
5. **Subscription** - generate the user's subscription; links are available and copyable on **Subscription detail** (stored encrypted; legacy rows without stored ciphertext need one rotation).
6. **Connectivity diagnostics** — verifies local UDP listener, auth mode, DNS,
   TLS trust, access-profile linkage, instance status and local H2MP firewall
   state. Provider/network firewall reachability is explicitly reported as
   **unverified** because it cannot be proven from a local listener.

For the manual helper flow, change the bootstrap password from the CLI before
continuing (the wizard flow already rotates it):
[`implementation/docs/first-run-setup.md`](implementation/docs/first-run-setup.md).

---

## 9. Remote nodes (Mode B)

1. On the Control Plane open **Servers & agents → Add remote server**, give it a
   name, then click **Enrollment token** and copy the one-time token.
2. On the node run the same one-command installer and choose **3) Remote Node**.
   Paste the Control Plane URL (`https://panel.example.com:8443`) and the token;
   the installer downloads the signed Agent bundle, self-bootstraps the helper,
   automatically fetches the Control Plane certificate chain and enrolls over
   mTLS. No SSH certificate copying is needed.
3. The node appears **Online** in **Servers & agents**. Use **Revoke** /
   **Decommission** in the panel to invalidate an Agent immediately.

The agent bundle contains no `h2mp-server`; nodes open no inbound Agent port
and connect outbound to TCP `8443`. Detailed mode B/PostgreSQL notes:
[`docs/deployment/centralized-server.md`](docs/deployment/centralized-server.md).

---

## 10. Instances, TLS, profiles, users and subscriptions — all in the panel

### Instances and authentication

Open **Infrastructure → Instances → New instance**. The default/approved
template uses **HTTP auth callback (platform managed)**; this is the required
mode for panel-managed users and quotas. Save the configuration as a revision,
then in **Config revisions** click **Apply** and wait for the operation to
finish; the instance becomes **Running**. If the instance is stopped, use
**Start** only after an active configuration exists.

**Do not select `Static password` for normal panel users** — that mode ignores
panel user credentials. The instance list, detail page, API and active config
now always agree on the actual authentication mode (existing stale metadata is
reconciled from the active configuration).

**ISP/DPI-filtered networks:** plain Hysteria 2 UDP traffic is dropped by some
ISPs even on port 443. In the config editor enable **QUIC obfuscation (obfs) →
Salamander** (or add `"obfs":{"type":"salamander","password":"..."}` in the
JSON) and prefer listen `:443` (Hysteria uses UDP 443; the panel uses TCP 443,
so both can coexist). The obfs password is redacted in API responses and
preserved when you leave the field empty; all subscription formats (URI, Clash,
sing-box, JSON) include it automatically. Leaving the field empty keeps the
stored password.

### Trusted TLS certificates and automatic selection

- When a valid trusted certificate in the **Certificates** inventory covers all
  TLS SANs of an instance, saving/applying a configuration revision
  automatically selects and uses that certificate (for example the
  Let's Encrypt panel certificate for the same hostname). No manual fingerprint
  calculation or pin entry is required.
- For an existing deployed instance, open **Certificates → Assign**, pick the
  compatible certificate, **Preview assignment** and **Confirm assignment**
  (certificate-only hot reload; no restart). New config revisions also pick the
  trusted certificate automatically.
- Certificate renewal updates the assigned certificate automatically.
- Self-signed certificates remain a fallback only: URI/JSON subscriptions
  automatically pin the **current** certificate fingerprint (pins update on
  every re-apply/renewal), while Clash/sing-box clients require a trusted
  certificate because those formats cannot carry a pin.

### Access profiles, users and subscriptions

- **Access → Access profiles** creates/edits/deletes profiles, links one or
  more Hysteria instances, edits the client template (`name`, `server`, `sni`,
  `alpn`, `pin_sha2.6`), chooses subscription formats and sets the default
  profile. New instances are linked to the default profile automatically.
- **Access → Users** creates client users with generated credentials; the
  access-profile dropdown lists the profiles you created. The generated secret
  is shown once.
- **Access -> Subscriptions** creates the user's subscription and shows copyable links on **Subscription detail** (stored encrypted; legacy rows can be rotated once to generate persistent links). **Subscription detail** renders URI, Clash, sing-box and JSON previews, QR code, rotation and revocation. The renderer validates linked
  instances, enabled/active state, user expiry, quotas, accounting gaps,
  credential recovery and TLS material automatically.
- **Infrastructure → Firewall** manages H2MP-owned local `inet h2mp` rules
  (create/edit, observe, apply with rollback). It never touches unrelated
  tables and does not replace your VPS provider firewall.

### Connectivity diagnostics

**Instance detail → Connectivity diagnostics** (and the setup wizard) reports
actionable checks: active configuration, local UDP listener/service, actual vs
persisted auth mode, DNS resolution, trusted vs self-signed TLS certificate,
linked access profiles, local H2MP firewall state, and an explicit
**unverified** provider/network firewall check with instructions. A local
listener is never reported as proof that UDP is reachable from the internet.

CLI commands remain available as an advanced/debugging alternative:
[`implementation/docs/cli.md`](implementation/docs/cli.md).

---

## 11. Operations: backup, restore, troubleshooting and uninstall

- **Backup/restore:** **Reliability → Backups & restore** creates encrypted
  backups, verifies archives, previews restore impact and performs isolated
  restore verification with step-up re-authentication. Keep the master key
  `/var/lib/h2mp/master.key` and recovery key separate from backups.
- **Troubleshooting:** start with **Setup wizard → Connectivity diagnostics**
  or **Instances → instance → Connectivity diagnostics**; check **Operations**
  for failed applies, **Certificates** for TLS status, **Firewall** for local
  rules, **Logs** for redacted service logs and **Audit** for change history.
  The provider/network firewall for UDP/TCP ports must be configured in the VPS
  provider panel; the panel always labels external reachability as unverified.
- **Local `nftables` prerequisite:** the installer installs it automatically
  when missing; the panel will not mistake an outbound-only table for an
  inbound firewall.
- **Control-plane host upgrade and uninstall** remain privileged host
  maintenance actions performed with the signed bundle helper
  (`h2mp-helper upgrade ...` / `h2mp-helper uninstall`); see
  [`implementation/docs/upgrade-and-rollback.md`](implementation/docs/upgrade-and-rollback.md)
  and [`implementation/docs/standalone-installation.md`](implementation/docs/standalone-installation.md).
  Remote Agent updates use signed bundles/plans in the API; web-triggered
  control-plane host self-upgrade is not implemented in this candidate.
- More: [`implementation/docs/troubleshooting.md`](implementation/docs/troubleshooting.md)
  and [`implementation/docs/backup-and-recovery.md`](implementation/docs/backup-and-recovery.md).

---

## 12. Advanced documentation

- [Web Panel capability matrix](implementation/docs/web-panel-capability-matrix.md)
- [Guided installer reference](implementation/docs/installer-wizard.md)
- [Standalone installation and uninstall](implementation/docs/standalone-installation.md)
- [First-run setup](implementation/docs/first-run-setup.md)
- [Standalone configuration](implementation/docs/standalone-configuration.md)
- [Centralized deployment (Mode B)](docs/deployment/centralized-server.md)
- [Remote Agent details](implementation/docs/centralized-agent.md)
- [CLI reference](implementation/docs/cli.md)
- [Upgrade and rollback](implementation/docs/upgrade-and-rollback.md)
- [Backup and disaster recovery](implementation/docs/backup-and-recovery.md)
- [Troubleshooting](implementation/docs/troubleshooting.md)
- [Release artifacts and reproducible builds](implementation/docs/release-artifacts.md)
- [Release notes 1.0.0-m14.2](implementation/docs/release-notes-m13.md)
- [Security runbook](implementation/docs/security-runbook.md)
- [Known limitations](implementation/docs/known-limitations.md)
- [Platform support](implementation/docs/platform-support.md)

---

## Known limitations

These are honest boundaries of the current release candidate
`1.0.0-m14.2`:

- **Signing/ceremony:** bundles are signed with a disposable campaign Ed2..19
  key outside the repository. The production key ceremony and out-of-band trust
  root distribution have **not** been executed. Do not present these campaign
  bundles as production-signed releases until the owner completes
  [`implementation/docs/release-ceremony.md`](implementation/docs/release-ceremony.md).
- **Pre-release:** `v1.0.0-m14.2` is published on GitHub as a pre-release; it
  is campaign-signed and not a production-signed GA release.
- **New in 1.0.0-m14.1 (verification boundaries):** arbitrary UDP Port Sets,
  loopback-safe hopping, helper firewall boot restore, Xray/Mihomo client
  compatibility, and live limited-subscription CP socket access were verified
  on the live test VPS (schema 16). Automated UDP port 53 validation from the
  test path remained `FAIL` while the owner separately reported manual success;
  GUI client acceptance and live backup cutover remain owner-controlled.
  Limited subscriptions still fail closed when the Control Plane is
  unreachable because cross-Interface atomic slot enforcement requires live
  authority.
- **New in 1.0.0-m14.2:** the Agent now refreshes `/agent/v1/accounting/targets`
  immediately after a `stats_unauthorized` poll instead of counting stale
  pre-config-apply stats secrets toward a durable `stats_unavailable` gap.
  Existing occurrences of such a gap created before the upgrade still require
  evidence-based reconciliation in `Infrastructure → Reconciliation`.
- **ACME production:** Cloudflare DNS-01, A/AAAA record create/idempotency/
  conflict and Let's Encrypt **staging** issuance were verified against real
  Cloudflare and Let's Encrypt staging. Let's Encrypt **production** issuance is
  implemented but **not verified** in this campaign.
- **Firewall apply:** the wizard firewall-stage base-URL bug was fixed in
  `1.0.0-m13.8` (preserved in `1.0.0-m14.2`); H2MP-managed `inet h2mp` rules were applied/observed on a live
  test server, and a clean-VM acceptance run of the full wizard firewall stage
  is still recommended before relying on it as the only firewall.
- **IPv6 AAAA:** automatic AAAA creation on a host with real public IPv6
  connectivity was **not verified**; strict gating (public IPv6 + outbound
  `tcp6` reachability) and real Cloudflare AAAA API upsert were verified
  separately.
- **VPN data-plane:** a real sing-box 1.14.11 Hysteria 2 tunnel (Salamander
  obfs, UDP 443, HTTP auth callback, Let's Encrypt production certificate) was
  verified end-to-end against a live test server; Clash/Mihomo and mobile
  clients were not separately executed.
- **Notifications:** external webhook delivery exists; email and the full
  notification catalogue are deferred. Expiry alert delivery is mock-verified.
- **Platform matrix:** Linux amd64 on Ubuntu 22.04/24.04, Debian 12 and Rocky 9
  under WSL2 systemd is the executable verification matrix; physical/bare-metal
  hosts, independent hypervisor VMs, arm64 and other distributions are
  **not verified**. Production VPS/bare-metal validation is an owner step.
- **MCPR/security gates:** an independent third-party penetration test and
  owner sign-offs (risk acceptance, documentation sign-off, key-loss
  acknowledgement) remain open owner-controlled gates. See
  [`research/final-project-closure-report.md`](research/final-project-closure-report.md)
  and [`implementation/docs/known-limitations.md`](implementation/docs/known-limitations.md).
- **Scope backlog:** remote Agent metrics aggregation (F-04), CLI parity/SDK
  for `cert`/`firewall`/`job`/`notify` (F-14), active-active Control Plane HA
  and non-Cloudflare automatic DNS providers are not implemented.

Repository: <https://github.com/AhmadGolbooee/h2mp> (published history up to
`v1.0.0-m14.2`, a campaign-signed pre-release).
