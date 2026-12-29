# H2MP — Hysteria 2 Management Platform

H2MP is a self-hosted web panel and command-line tool for running and managing
[Hysteria 2](https://github.com/apernet/hysteria) proxy servers. It installs a
hardened control panel, manages Hysteria 2 server instances, issues and renews
TLS certificates through Cloudflare DNS-01, and can manage remote worker nodes
from one control plane.

**Current release candidate:** `1.0.0-m17.2` (Linux amd64, schema 20).

**Status:** release candidate published on GitHub as a pre-release. The bundles
are signed with a disposable campaign Ed2..19 test key; the production
signing-key ceremony and an independent penetration test are still
owner-controlled steps (see [Known limitations](#known-limitations)).

---

## 1. What H2MP does

H2MP gives you:

- A web panel and REST API (`h2mp-server`) with an embedded Vue 3 interface.
- A guided installer (`h2mp-wizard`) for three user-facing profiles
  (Standalone, Control Plane only, Remote Node); `all-in-one` is accepted only
  as a legacy alias for Standalone.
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
- For automatic panel TLS/DNS: a domain managed by **Cloudflare DNS** and a
  Cloudflare API token (section 6). The installer asks for the configuration
  (apex) domain and a panel subdomain, then creates or verifies the required
  apex A/AAAA and panel A/AAAA records automatically (apex records stay
  DNS-only; panel may optionally be proxied through Cloudflare).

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
> that fails closed subscription delivery until reconciled. `1.0.0-m15` adds
> the two-input apex/panel domain installer flow with automatic four-record
> DNS verification, per-port local firewall reconciliation/verification, the
> full first-run Interface wizard (SNI guard, ECH key/public-config/rotation,
> Salamander/Gecko, BBR/Reno profiles, directional Brutal limits, Port
> Hopping), and automatic subscription derivation with ECH/obfs/hopping and
> explicit variant counts/exclusions. `1.0.0-m15.1` fixes the wizard firewall
> reconcile task-id parsing (`id` vs `operation_id`), makes firewall-stage
> warnings non-fatal so a live panel is never discarded, and reads the panel
> hostname from wizard state on resume. `1.0.0-m15.2` adds the Server selector
> to the Web Panel Create Instance and Setup Wizard forms (no CLI needed for
> Remote Nodes), automatic obfs password generation when enabling
> Salamander/Gecko, panel-only DNS in Control Plane-only mode (only panel
> A/AAAA records are created there), and Remote Node automatic apex A/AAAA DNS
> provisioning using its own Cloudflare token via a secure fd. `1.0.0-m16` adds
> the Cloud Panah Persian RTL static website bundled with standalone releases
> and served automatically on the apex domain by `h2mp-server` (SNI certificate
> selection + Host routing, `/healthz`, `/api`/`/sub` blocked on the website
> host), with installer copy/rollback/uninstall and wizard TLS + health checks;
> the panel remains on its separate subdomain. `1.0.0-m17` makes Cloudflare
> optional: the installer lets you choose Cloudflare API DNS automation or
> Manual DNS (the installer prints all required A/AAAA/TXT records, waits for
> propagation, and issues certificates via ACME HTTP-01 without a Cloudflare
> account or token). A live sing-box client tunnel (direct,
> no VPN), Let's Encrypt production panel certificate, local `inet h2mp` apply
> and a signed bundle upgrade from a wizard-TLS server were verified on a
> disposable test server in earlier campaigns. Physical/bare-metal hosts,
> independent hypervisor VMs, arm64 and other distributions are **not
> verified**. See [Known limitations](#known-limitations).

### Your computer

You only need a browser and an SSH client (or a terminal) to reach the server.
All examples below assume you are logged into the server over SSH and run
commands there.

---

## 3. Choose an installation profile

| Profile | Use it when | What gets installed | Bundle to download |
|---|---|---|---|
| **Standalone** | One server runs the panel and Hysteria 2 instances. This is the most common choice. | Panel + local Agent + Hysteria core + instance units | `h2mp-1.0.0-m17.2-linux-amd64.tar.gz` |
| **Control Plane only** | You want a web panel that only manages separate remote nodes. | Panel only (`h2mp`, `h2mp-helper`, `h2mp-authd`, `h2mp-server`); **no** `h2mp-agent`, **no** Hysteria core, **no** local instance units; creates only panel DNS records | `h2mp-1.0.0-m17.2-linux-amd64.tar.gz` |
| **Remote Node** | You are adding a worker server to an existing Control Plane. | Agent + authd + helper + Hysteria core + instance units; **no** `h2mp-server`; asks apex domain + Cloudflare token and creates its own apex A/AAAA records | `h2mp-agent-1.0.0-m17.2-linux-amd64.tar.gz` |

The standalone bundle is used for Standalone and Control Plane only profiles,
and contains the full binary set; the Control Plane profile installs only the
four panel components and skips node-only components. `all-in-one` is no
longer shown as a separate profile: it is an identical full stack and remains
accepted only as a legacy alias for Standalone. The agent bundle is used only
for Remote Node and contains **no** `h2mp-server` binary or unit.

---

## 4. Simplest installation — one command

On a fresh supported server (Ubuntu 22.04/24.04, Debian 12+ or Rocky/RHEL-family 9, amd64), log in over SSH and run:

```bash
curl -fsSL https://raw.githubusercontent.com/AhmadGolbooee/h2mp/master/install.sh | sudo bash
```

First, choose one of the three installation profiles from the menu:

1. **Standalone** — panel + local Hysteria 2 Agent/Core on this server (recommended)
2. **Control Plane only** — panel only; manage separate remote nodes (no local Agent/Core)
3. **Remote Node** — Agent only; join an existing Control Plane (asks for CP URL, CA and one-time enrollment token; **no panel domain**)

For panel profiles (1 and 2) the script asks only for the profile-specific inputs:

1. Configuration/apex domain for Hysteria 2 subscriptions (for example `example.com`)
2. Optional panel subdomain under the apex (for example `panel` or `panel.eu`; leave empty for a generated 5-character subdomain)
3. Email address for Let's Encrypt
4. New admin password (at least 12 characters, entered twice, hidden)
5. DNS configuration method:
   - **Cloudflare API** — provide a Cloudflare API token (hidden; needs Zone:Read + DNS:Edit, delivered to the wizard over a private file descriptor, never argv/env/log) and the installer creates/manages DNS records automatically.
   - **Manual DNS** — no Cloudflare account or token needed; the installer displays every required A/AAAA (and, for Control Plane-only apex certificates, `_acme-challenge` TXT) record with type/name/value/TTL/proxy/purpose, waits for you to create them at your DNS provider, verifies public propagation, and issues certificates via ACME HTTP-01.

It then automatically installs `nftables` and basic prerequisites if needed,
downloads and verifies the signed standalone bundle `1.0.0-m17.2`, creates or
verifies the required DNS records (Standalone: apex A/AAAA + panel A/AAAA;
Control Plane only: panel A/AAAA only, with apex endpoint records created by
the Remote Node installer; exact per-record purpose), issues separate trusted certificates through Let's Encrypt DNS-01
for the apex and panel hostnames, configures HTTPS + HTTP redirect and the
remote Agent gateway, restarts the services, reconciles H2MP-managed local
firewall rules per port and prints the per-port report (provider/network
firewall remains explicitly `BLOCKED/NOT VERIFIED`), and runs
`h2mp-helper doctor`.

When it finishes, open **`https://<panel-hostname>/`** and log in as **`owner`**
with the admin password you entered. Review the per-port firewall report and
open any listed port that your VPS provider firewall blocks (provider APIs are
not integrated). For a **Remote Node**, obtain the one-time token first on
the Control Plane with `sudo h2mp-wizard enroll --url https://127.0.0.1
--api-key-env H2MP_API_KEY --server node1` (requires an admin API key), then
run this script on the node and select option 3.

- **Staging test first:** `curl -fsSL https://raw.githubusercontent.com/AhmadGolbooee/h2mp/master/install.sh | sudo env H2MP_STAGING=1 bash` (staging certificates are not browser-trusted; omit for a real trusted certificate).
- **No domain or manual DNS/offline steps:** see [`implementation/docs/standalone-installation.md`](implementation/docs/standalone-installation.md) and [`implementation/docs/installer-wizard.md`](implementation/docs/installer-wizard.md).
- **Control Plane only and Remote Node profiles:** the same script handles Standalone; other profiles and manual helper/wizard commands are documented in [`implementation/docs/standalone-installation.md`](implementation/docs/standalone-installation.md), [`implementation/docs/installer-wizard.md`](implementation/docs/installer-wizard.md) and the [Centralized deployment guide](docs/deployment/centralized-server.md).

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

### Automatic DNS records (configuration domain + panel subdomain)

The installer separates the **configuration/apex domain** used by Hysteria 2
subscriptions from the **panel subdomain** used for the web panel. It asks for
the apex domain and optional panel subdomain, then automatically creates or
verifies all required records through the Cloudflare API (TTL 300, idempotent,
fail-closed on conflicts; records carry their exact purpose):

| Record | Host | Purpose | Proxy |
|---|---|---|---|
| A | `<apex>` | Hysteria 2 configuration/apex endpoint (IPv4); subscription server address and TLS identity | DNS-only (required for UDP/QUIC) |
| AAAA | `<apex>` | Hysteria 2 configuration/apex endpoint (IPv6); subscription server address and TLS identity | DNS-only |
| A | `<panel-subdomain>.<apex>` | Panel HTTPS, subscription delivery and ACME DNS-01 hostname (IPv4) | Optional Cloudflare proxy |
| AAAA | `<panel-subdomain>.<apex>` | Panel HTTPS, subscription delivery and ACME DNS-01 hostname (IPv6) | Optional Cloudflare proxy |

- Apex A/AAAA records are always DNS-only; the panel can be proxied only after
  the explicit `Full (strict)` acknowledgement (the wizard never changes
  zone-wide SSL/TLS settings).
- AAAA records are created only when a global public IPv6 address and strict
  outbound IPv6 reachability are available/provided. When IPv6 is missing the
  wizard explicitly reports `DNS AAAA records: NOT CREATED` instead of silently
  implying the record exists.
- The panel subdomain may be any valid lowercase subdomain under the apex
  (single or multi-label, e.g. `panel` or `panel.eu`); leaving it empty
  generates a random 5-character label. `panel_hostname` is always
  `<panel-subdomain>.<apex>` and remains distinct from the apex domain.
- Every record result includes `created`/`verified` status and is reported
  individually; the same input is safe to re-run.

For domains not managed by Cloudflare, or for a certificate you obtain
yourself, use `--no-tls`/manual TLS configuration and see
[`implementation/docs/standalone-configuration.md`](implementation/docs/standalone-configuration.md)
and [`implementation/docs/known-limitations.md`](implementation/docs/known-limitations.md).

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

1. **Panel TLS & DNS** — checks the trusted panel certificate, apex/panel DNS
   resolution and shows the provider-firewall limitation and per-port local
   firewall report.
2. **Hysteria 2 Interface** — one form collects all supported Core/H2MP
   settings: listen address/UDP port, SNI Guard (`strict|dns-san|disable`),
   TLS SANs, optional client CA, ECH enable/public name/config ID/max name
   length/AEADs/key PEM (empty key auto-generates a fresh key), authentication
   (`http` callback, static password or userpass), QUIC obfuscation
   (`none|salamander|gecko` with password and Gecko min/max packet sizes),
   non-Brutal congestion (`bbr` or `reno`, with BBR profile
   `conservative|standard|aggressive`), directional server bandwidth limits
   (server upload = client download; server download = client upload), Brutal
   loss compensation, ignore-client-bandwidth, traffic stats port and optional
   Port Hopping (port set, fixed or random interval, validated against Core
   limits). Empty ECH/obfs/password fields are generated automatically with
   documented semantics and validation hints. Creating/applying the Interface
   automatically links the default access profile, creates/applies the hopping
   profile when enabled, and runs per-port firewall reconciliation.
3. **Automatic dependencies** — verifies ECH public-name certificate coverage
   and DNS resolution, shows the public ECHConfigList (private ECH key never
   exposed), obfuscation/congestion/bandwidth/hopping checks, and the per-port
   firewall table (`local_rule`, `local_listener`, `provider_firewall`,
   `overall`). A locally created rule is never presented as proof that the
   provider firewall or external network allows the port.
4. **Access profile** — created/linked automatically for a new Interface; edit
   or manage profiles on **Access → Access profiles**.
5. **Client user** — create the first user in the wizard; the generated
   credential is shown once.
6. **Subscription** — generate the user's subscription; links are copyable on
   **Subscription detail** (stored encrypted). All supported formats derive
   compatible settings from the authoritative Interface config (ECHConfigList,
   obfuscation password/bounds, BBR/Reno variants, directional Brutal client
   hints, hopping port set/interval, certificate pin/trust), with explicit
   variant counts and exclusions in Subscription diagnostics.
7. **Connectivity diagnostics** — verifies local UDP listener, auth mode, DNS,
   TLS trust, dependency checks, access-profile linkage, instance status and
   local H2MP firewall state. Provider/network firewall reachability is
   explicitly reported as **blocked/not verified** because it cannot be proven
   from a local listener.

`all-in-one` is not shown as a separate Installer/UI profile: it is the same
full stack as Standalone. Existing stored/scripted `all-in-one` values are
preserved and treated as Standalone without silently rewriting historical
deployment records.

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
- [Release notes 1.0.0-m17.2](implementation/docs/release-notes-m13.md)
- [Installer and first-run automation report](research/installer-and-onboarding-automation-report.md)
- [Security runbook](implementation/docs/security-runbook.md)
- [Known limitations](implementation/docs/known-limitations.md)
- [Platform support](implementation/docs/platform-support.md)

---

## Known limitations

These are honest boundaries of the current release candidate
`1.0.0-m17.2`:

- **Signing/ceremony:** bundles are signed with a disposable campaign Ed2..19
  key outside the repository. The production key ceremony and out-of-band trust
  root distribution have **not** been executed. Do not present these campaign
  bundles as production-signed releases until the owner completes
  [`implementation/docs/release-ceremony.md`](implementation/docs/release-ceremony.md).
- **Pre-release:** `v1.0.0-m17.2` is published on GitHub as a pre-release; it
  is campaign-signed and not a production-signed GA release.
- **New in 1.0.0-m17.2:** SoosisVPN Phase 1A multisubscription foundation
  (multiple independent subscriptions per user with cloned quota/credentials and
  isolated accounting; schema 20 with migrations 0018–0020) plus ACME contact
  email validation and healing: `install.sh`
  and the wizard require an ASCII-only Let's Encrypt email (rejecting invisible
  RTL/bidi marks or non-ASCII digits before calling the API); the panel
  validates ACME contacts and updates the stored `wizard` ACME account contact
  email on resume so a previously stored bad contact is fixed.
- **New in 1.0.0-m17.1:** hotfix for `h2mp-server` failing to start after TLS
  wiring (`website files: lstat /usr/local/share/h2mp/cloud-panah: permission
  denied`): the installer now creates `/usr/local/share/h2mp` with mode 0755 so
  the unprivileged `h2mp` user can traverse it (previously umask 077 left it
  0700 root:root).
- **New in 1.0.0-m17:** DNS configuration method is selectable (Cloudflare API
  or Manual DNS); Manual DNS needs no Cloudflare token and uses ACME HTTP-01
  for certificates where the hostname points at this server (manual DNS-01 TXT
  for the Control Plane-only apex certificate). Manual DNS propagation waits up
  to 10 minutes; manual DNS-01 apex certificates are not auto-renewed. Live
  public-DNS/Let's Encrypt runs were validated with loopback ACME/DNS fixtures
  in automated tests; a real public manual-DNS installation remains an owner
  validation step.
- **New in 1.0.0-m16:** Cloud Panah static website is bundled in standalone
  releases and served on the apex domain by `h2mp-server` (SNI + Host routing,
  panel on its separate subdomain); the site keeps all account/file state in
  browser-local storage (no backend/API). A privileged fresh-VPS install,
  public HTTPS issuance and reboot-recovery run of the website serving path was
  **not verified** in this environment; validate on a disposable host after
  release. In Control Plane-only + Remote Node deployments the apex DNS may
  point at the Remote Node, so the website must be tested against the actual
  DNS target.
- **New in 1.0.0-m15.2:** Server selector added to Web Panel Create Instance
  and Setup Wizard (no CLI needed to target a Remote Node); enabling
  Salamander/Gecko without an existing password auto-generates one; Control
  Plane-only setup creates only panel DNS records; Remote Node installer asks
  for the apex domain and Cloudflare token and automatically creates/updates
  apex A/AAAA records for the node (IPv6 created only when public IPv6 is
  available, otherwise reported explicitly).
- **New in 1.0.0-m15.1:** fixes the Stage 3b wizard failure
  (`firewall apply did not succeed: no operation id`) caused by reading the
  reconcile `task.id` field as `operation_id`; firewall-stage failures/conflicts
  now print a clear warning and continue so an already-live panel remains
  usable, and `install.sh` reads the panel hostname from wizard state on resume.
  The Onboarding UI also accepts both `task.id` and `task.operation_id`.
- **New in 1.0.0-m15 (verification boundaries):** installer DNS/four-record
  creation and certificate SAN coverage were verified with provider test
  fixtures and real Core; local `inet h2mp` per-port apply/observe/reboot
  restore and isolated-netns real Core Port Hopping E2E passed under real
  nftables; ECH/Salamander/Gecko/BBR/Reno/directional Brutal handshakes passed
  against the pinned real Core. VPS provider/network firewall APIs are **not**
  integrated, so provider-layer and external reachability remain
  `BLOCKED/NOT VERIFIED` and must be verified in the provider panel/from an
  external client. A fresh live multi-mode VPS run and real public-IPv6 AAAA
  creation remain to be performed by the owner; missing IPv6 is reported
  explicitly.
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
  `1.0.0-m13.8` (preserved in `1.0.0-m15`); H2MP-managed `inet h2mp` rules were applied/observed on a live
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
`v1.0.0-m17.2`, a campaign-signed pre-release).
