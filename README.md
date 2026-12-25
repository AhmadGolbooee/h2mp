# H2MP — Hysteria 2 Management Platform

H2MP is a self-hosted web panel and command-line tool for running and managing
[Hysteria 2](https://github.com/apernet/hysteria) proxy servers. It installs a
hardened control panel, manages Hysteria 2 server instances, issues and renews
TLS certificates through Cloudflare DNS-01, and can manage remote worker nodes
from one control plane.

**Current release candidate:** `1.0.0-m13.2` (Linux amd64).

**Status:** local release candidate prepared for evaluation — **not published**.
The bundles are signed with a disposable campaign Ed25519 test key; the
production signing-key ceremony and an independent penetration test are still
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
- **systemd** running as PID 1 (tested with systemd 249–255).
- **nftables** installed (`/usr/sbin/nft` is required):
  - Ubuntu/Debian: `sudo apt-get update && sudo apt-get install -y nftables`
  - Rocky/RHEL-family: `sudo dnf install -y nftables`
- **Root or sudo access** to the server.
- At least **256 MiB free** on the filesystem containing `/var/lib`.
- Linux command-line tools used by the installer are normally preinstalled
  (`systemctl`, `useradd`, `curl`, `tar`, `sha256sum`).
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

> **Testing note:** the `1.0.0-m13.2` installer acceptance was run on clean
> disposable Ubuntu 24.04 amd64 WSL2 VMs with real Cloudflare DNS and Let's
> Encrypt **staging**. Physical/bare-metal hosts, independent hypervisor VMs,
> arm64 and other distributions are **not verified**. See
> [Known limitations](#known-limitations).

### Your computer

You only need a browser and an SSH client (or a terminal) to reach the server.
All examples below assume you are logged into the server over SSH and run
commands there.

---

## 3. Choose an installation profile

| Profile | Use it when | What gets installed | Bundle to download |
|---|---|---|---|
| **Standalone** | One server runs the panel and Hysteria 2 instances. This is the most common choice. | Panel + local Agent + Hysteria core + instance units | `h2mp-1.0.0-m13.2-linux-amd64.tar.gz` |
| **All-in-one** | Same as Standalone, named explicitly for a single host that is both control plane and node. | Same full stack as Standalone | `h2mp-1.0.0-m13.2-linux-amd64.tar.gz` |
| **Control Plane only** | You want a web panel that only manages separate remote nodes. | Panel only (`h2mp`, `h2mp-helper`, `h2mp-authd`, `h2mp-server`); **no** `h2mp-agent`, **no** Hysteria core, **no** local instance units | `h2mp-1.0.0-m13.2-linux-amd64.tar.gz` |
| **Remote Node** | You are adding a worker server to an existing Control Plane. | Agent + authd + helper + Hysteria core + instance units; **no** `h2mp-server` | `h2mp-agent-1.0.0-m13.2-linux-amd64.tar.gz` |

The standalone bundle is used for Standalone, All-in-one and Control Plane
profiles, and contains the full binary set; the Control Plane profile installs
only the four panel components and skips node-only components. The agent
bundle is used only for Remote Node and contains **no** `h2mp-server` binary
or unit.

---

## 4. Simplest installation — Standalone (copy and paste)

This walkthrough installs the panel with a Let's Encrypt certificate issued via
Cloudflare DNS-01. Replace `panel.example.com`, `admin@example.com` and the
file paths with your own values.

### Step 1 — Install the prerequisite and inspect the server

```bash
sudo apt-get update
sudo apt-get install -y nftables
/usr/sbin/nft --version
```

### Step 2 — Download and extract the signed bundle

Copy or download `h2mp-1.0.0-m13.2-linux-amd64.tar.gz` (and the trusted
release public key file) to the server, then extract it:

```bash
tar -xzf h2mp-1.0.0-m13.2-linux-amd64.tar.gz
cd h2mp-1.0.0-m13.2-linux-amd64
ls bin
# Expected binaries: h2mp h2mp-agent h2mp-authd h2mp-helper h2mp-server h2mp-wizard
```

Verify the bundle before running it. Obtain the release public key from a
separate trusted channel and pass it explicitly; do not trust the copy of
`public.key` inside the bundle on its own.

```bash
./bin/h2mp update verify \
  --bundle "$PWD" \
  --public-key /path/to/trusted-release.pub
```

(`h2mp update verify` checks the Ed25519 manifest signature and every artifact
hash/size/mode. `sha256sum -c SHA256SUMS` is an independent hash check.)

### Step 3 — Run the guided installer

The installer needs your Cloudflare API token. Read it with hidden input so it
is not saved in shell history, and pass it by environment variable — never as a
command-line argument.

```bash
read -rsp 'Cloudflare API token: ' H2MP_CF_TOKEN; echo
export H2MP_CF_TOKEN

sudo --preserve-env=H2MP_CF_TOKEN ./bin/h2mp-wizard install \
  --profile standalone \
  --bundle "$PWD" \
  --public-key /path/to/trusted-release.pub \
  --hostname panel.example.com \
  --email admin@example.com \
  --staging \
  --no-firewall \
  --cf-token-env H2MP_CF_TOKEN

unset H2MP_CF_TOKEN
```

**Why `--staging`?** It uses the Let's Encrypt staging service, which is what
the automated acceptance tested. The browser will show an untrusted-certificate
warning for a staging certificate. For a real, browser-trusted certificate on
a real domain, omit `--staging` (production Let's Encrypt issuance is
implemented but was **not verified** in the acceptance campaign — test it on a
disposable hostname first). `--no-firewall` skips the optional H2MP firewall
stage; open TCP 80/443/8443 in your cloud provider's firewall/security group
yourself (the firewall stage is not verified end-to-end in acceptance).

**What the wizard does and asks:**

1. Checks the platform, the signed bundle and that `nftables` is installed.
   It installs the `h2mp-helper` binary from the verified bundle automatically
   — no manual copy is needed.
2. Installs H2MP, creates the `owner` administrator and starts the services.
3. Rotates the one-time starter password: when prompted
   `new admin password (rotates the one-time credential)`, type a strong
   password for the `owner` account (the input is visible on this console, so
   use a private SSH session and configure SSH safely first). Remember this
   password for the web login.
4. Runs a live Cloudflare zone check, then asks about DNS records:
   - If the server has a public IPv4 address, answer **`y`** to
     `Create/verify DNS A record ...` so the wizard creates/updates the A record
     through Cloudflare (or answer `n` and create the A record manually).
   - For `Proxy the panel hostname through the Cloudflare edge?`, answer
     **`n`** for a direct Cloudflare-DNS-only panel. If you answer `y`, you
     must also configure Cloudflare SSL/TLS to **Full (strict)** and type
     `full-strict` when the wizard asks for explicit acknowledgement.
   - AAAA records are offered only when a public IPv6 address and outbound IPv6
     connectivity are detected; otherwise IPv6 is skipped safely.
5. Issues the panel certificate with DNS-01 and writes the TLS files.
   - Press Enter to accept the HTTPS listen port **`443`**.
   - Press Enter for trusted proxy CIDRs unless the panel is behind a reverse
     proxy.
6. Verifies HTTPS locally, starts the remote Agent gateway on port 8443 and
   runs `h2mp-helper doctor`.

If anything fails, fix the reported problem and run the same command again:
the wizard saves its progress in `/var/lib/h2mp/wizard-state.json` and resumes
without repeating completed stages.

### Step 4 — Verify the installation

```bash
sudo /usr/local/lib/h2mp/h2mp-helper doctor
systemctl is-active h2mp-helper h2mp-authd h2mp-server h2mp-agent
ss -ltnup | grep -E ':(80|443|8443)\b'
curl -sk https://127.0.0.1/healthz
```

`doctor` should report all checks as `PASS`. The HTTPS health request should
return `200`; `http://127.0.0.1/healthz` should return `308` redirecting to
HTTPS.

> Control Plane only uses the same command with
> `--profile control-plane`; the wizard automatically installs the panel-only
> layout (no `h2mp-agent` service or Hysteria core). Remote Node uses the agent
> bundle and the enrollment steps in [section 9](#9-enroll-remote-nodes).

### Other profiles — one-line differences

```bash
# Control Plane only (panel + remote Agent gateway; no local Hysteria/Agent)
sudo --preserve-env=H2MP_CF_TOKEN ./bin/h2mp-wizard install \
  --profile control-plane --bundle "$PWD" \
  --public-key /path/to/trusted-release.pub \
  --hostname cp.example.com --email admin@example.com \
  --staging --no-firewall --cf-token-env H2MP_CF_TOKEN

# All-in-one (same full stack as standalone, explicit profile name)
sudo --preserve-env=H2MP_CF_TOKEN ./bin/h2mp-wizard install \
  --profile all-in-one --bundle "$PWD" \
  --public-key /path/to/trusted-release.pub \
  --hostname panel.example.com --email admin@example.com \
  --staging --no-firewall --cf-token-env H2MP_CF_TOKEN
```

For Control Plane only, remember to open TCP `80`, `443` and `8443` in your
provider firewall, because there is no local Agent to apply the H2MP firewall
stage.

### No-domain or loopback-only test installation

If you do not have a domain/Cloudflare token yet and only want to try H2MP
locally, skip TLS and use an SSH tunnel:

```bash
sudo ./bin/h2mp-wizard install \
  --profile standalone --bundle "$PWD" \
  --public-key /path/to/trusted-release.pub \
  --no-tls --no-firewall
```

Then access `http://127.0.0.1:8080` through an SSH tunnel from your computer:

```bash
ssh -L 18080:127.0.0.1:8080 your-user@your-server
# Open http://localhost:18080 in your browser.
```

The panel refuses plain HTTP on a non-loopback address; do not expose port
8080 to the internet.

---

## 5. Manual installer flow (advanced/offline fallback)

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
5. Create the token and copy it once. Do not grant account, billing, SSL/TLS or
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
- TLS files are `0640 root:h2mp` in a `0750 root:h2mp` directory; service
  flags live in `/etc/h2mp/server-flags.env` (non-secret, `0600`).

---

## 8. First login, password rotation and initial configuration

### Web login

Open **`https://panel.example.com`** (or your SSH tunnel for a `--no-tls`
install) and log in as user **`owner`** with the admin password you entered
during the wizard. The wizard already rotated the one-time bootstrap credential
— there is no default password and the one-time password is no longer valid.

If you used the manual `h2mp-helper install` flow instead of the wizard, read
the one-time password from `/root/h2mp-admin-secret.txt`, log in once, change
the password immediately, and delete the file:

```bash
read -rsp 'One-time password: ' H2MP_CURRENT_PASSWORD; echo
read -rsp 'New owner password: ' H2MP_NEW_PASSWORD; echo
export H2MP_CURRENT_PASSWORD H2MP_NEW_PASSWORD
/usr/local/bin/h2mp auth login --url https://panel.example.com \
  --username owner --password-env H2MP_CURRENT_PASSWORD
/usr/local/bin/h2mp auth change-password \
  --current-env H2MP_CURRENT_PASSWORD --new-env H2MP_NEW_PASSWORD
unset H2MP_CURRENT_PASSWORD H2MP_NEW_PASSWORD
sudo rm -f /root/h2mp-admin-secret.txt
```

On a machine that trusts the certificate normally (production Let's Encrypt),
omit `--ca-file`. If you used `--staging` or a private CA, add
`--ca-file /path/to/ca.pem` to the `auth login` command; on the server the
certificate chain is `/etc/h2mp/panel-tls/panel.crt` (copy it to a file
readable by your admin user if you are not running the CLI as root). The CLI
stores only a non-secret context file and a `0600` session file; passwords are
never put in command-line arguments.

### First configuration checklist

1. In the panel, confirm **Dashboard/System health** is healthy.
2. Run `sudo /usr/local/lib/h2mp/h2mp-helper doctor` on the server and resolve
   any `FAIL` item before continuing.
3. Back up `/var/lib/h2mp/master.key` to offline storage and create an
   encrypted backup (section 11).
4. Create a Hysteria 2 instance (section 10), then an access profile and client
   user/subscription so users can connect.

---

## 9. Enroll remote nodes

Remote enrollment needs a Control Plane installed with `--profile control-plane`
(or `all-in-one`/`standalone`, any control plane exposes the gateway) and a
separate node server running the **agent bundle**.

### On the Control Plane

Log in through the panel UI and create an API key with the scopes
`server:read`, `server:write`, `enrollment:create`, `instance:read` (or use the
CLI as shown). Save the key in a root-only file; it is shown once.

```bash
# CLI alternative: log in first as in section 8, then create the API key.
h2mp apikey create --name node-enroll \
  --scopes "server:read,server:write,enrollment:create,instance:read" \
  --secret-fd 3 3>/root/node-enroll.key
chmod 600 /root/node-enroll.key

export H2MP_API_KEY="$(cat /root/node-enroll.key)"
sudo --preserve-env=H2MP_API_KEY /usr/local/bin/h2mp-wizard enroll \
  --url https://127.0.0.1 \
  --api-key-env H2MP_API_KEY \
  --server node1 --ttl 900
unset H2MP_API_KEY
```

The command prints a **one-time enrollment token**. Copy it securely to the
node (never put it in shell history or logs). Also copy the Control Plane TLS
certificate chain to the node:

```bash
# On the Control Plane (or from your workstation):
sudo cat /etc/h2mp/panel-tls/panel.crt > /root/h2mp-cp-ca.pem
scp /root/h2mp-cp-ca.pem your-user@node.example.com:/root/h2mp-cp-ca.pem
```

### On the Remote Node

Install `nftables`, extract the **agent** bundle, put the token in a `0600`
file and run the node-side enrollment:

```bash
sudo apt-get update && sudo apt-get install -y nftables
tar -xzf h2mp-agent-1.0.0-m13.2-linux-amd64.tar.gz
cd h2mp-agent-1.0.0-m13.2-linux-amd64

# Save the one-time token without echoing it into shell history:
read -rsp 'Enrollment token: ' H2MP_ENROLL_TOKEN; echo
printf '%s' "$H2MP_ENROLL_TOKEN" > /root/enrollment-token
chmod 600 /root/enrollment-token
unset H2MP_ENROLL_TOKEN
chmod 644 /root/h2mp-cp-ca.pem

sudo ./bin/h2mp-wizard enroll --node-side \
  --bundle "$PWD" \
  --public-key /path/to/trusted-release.pub \
  --control-plane https://panel.example.com:8443 \
  --cp-ca-file /root/h2mp-cp-ca.pem \
  --enrollment-token-file /root/enrollment-token

rm -f /root/enrollment-token
sudo /usr/local/lib/h2mp/h2mp-helper doctor --mode agent
```

`enroll --node-side` verifies the agent bundle, self-bootstraps the helper from
it, installs the node and enrolls the agent on first start. The node makes only
outbound mTLS connections to the Control Plane on port 8443.

Verify in the panel under **Servers** (or `h2mp server list`) that `node1` is
online and run `h2mp server health --id <server-id>`. Revoke a node from the
Servers page or via the API; revocation takes effect immediately on subsequent
gateway requests. To re-enroll, the server must not already have an active
enrolled agent (a second enrollment token request returns `409`).

---

## 10. Create and operate Hysteria 2 instances

After logging in with the CLI (section 8), create a configuration file for one
instance. Replace `vpn.example.com` with a hostname covered by your certificate
(or keep the default platform-generated instance certificate behavior — see
[`implementation/docs/standalone-configuration.md`](implementation/docs/standalone-configuration.md)),
and replace the password placeholder.

```bash
cat > /root/instance.yaml <<'YAML'
listen: ":24443"
tls:
  sni_guard: strict
  sans: ["vpn.example.com"]
auth:
  type: password
  password: replace-with-a-strong-password
traffic_stats_port: 29031
YAML
chmod 600 /root/instance.yaml

h2mp instance create --name edge --config-file /root/instance.yaml
# Copy the instance id from the output, then apply the initial config:
h2mp config apply --instance <instance-id> --generation 1 --yes --wait
```

Applying the configuration starts the instance:
`h2mp-instance@edge.service` becomes active and enabled, and the pinned
Hysteria process listens on UDP `24443` (and the loopback stats port `29031`).
Open the chosen UDP port in your provider firewall.

Common operations:

```bash
h2mp instance list
h2mp instance status --id <instance-id>
h2mp instance stop --id <instance-id> --wait
h2mp instance start --id <instance-id> --wait
h2mp instance restart --id <instance-id> --wait
h2mp instance delete --id <instance-id> --yes   # instance must be stopped

# For a later configuration change: validate, apply the new generation, wait.
h2mp config validate --instance <instance-id> --file /root/instance.yaml --against active
h2mp config apply --instance <instance-id> --generation <n> --yes --wait
h2mp config rollback --instance <instance-id> --generation <n> --yes --wait
```

The web panel's **Instances** page exposes the same create/edit/apply/start/stop
workflow.

To give a client access, create an access profile, a user and a subscription
(the generated secret is written to the `--secret-fd` file and shown once):

```bash
cat > /root/profile.json <<'JSON'
{"name":"edge","server":"vpn.example.com","alpn":["h3"]}
JSON

h2mp profile create --name "Default" --template-file /root/profile.json \
  --formats uri,clash,singbox,json --instance-ids <instance-id> --default
# Use the profile id from the output:
h2mp user create --username alice --display-name Alice \
  --profile-id <profile-id> --secret-fd 3 3>/root/alice.secret
chmod 600 /root/alice.secret
h2mp subscription create --user-id <user-id> \
  --secret-fd 3 3>/root/sub.token
chmod 600 /root/sub.token
h2mp subscription render --id <subscription-id> --format uri
```

The panel UI also creates profiles, users and subscription links. Subscription
URLs are served under `/sub/v1/<token>` and can be rendered as URI, Clash,
sing-box, JSON or QR. Keep client credentials and subscription tokens secret.

---

## 11. Upgrade, backup, restore, troubleshooting and uninstall

### Upgrade

Extract the **new** signed bundle on the server and run the new bundle's
helper (this is required when migrations change; the new helper embeds the
latest migrations):

```bash
tar -xzf h2mp-1.0.0-m13.2-linux-amd64.tar.gz
cd h2mp-1.0.0-m13.2-linux-amd64

# Standalone / all-in-one:
sudo ./bin/h2mp-helper upgrade \
  --bundle "$PWD" --public-key /path/to/trusted-release.pub --json

# Control Plane only:
sudo ./bin/h2mp-helper upgrade --panel-only \
  --bundle "$PWD" --public-key /path/to/trusted-release.pub --json

# Remote Node (use the extracted agent bundle and its helper):
sudo ./bin/h2mp-helper upgrade --mode agent \
  --bundle "$PWD" --public-key /path/to/trusted-release.pub --json
```

Upgrade creates an encrypted pre-upgrade backup and a binary/unit snapshot,
stops services in safe order, applies forward-only migrations, starts services
and automatically rolls back on failure. Same-version upgrade is allowed;
downgrade bundles are refused. To roll back explicitly from a recorded
pre-upgrade backup and snapshot:

```bash
sudo ./bin/h2mp-helper upgrade --rollback \
  --backup /var/lib/h2mp/backups/pre-upgrade-<oldver>-<UTC>.h2mpbak \
  --snapshot-dir /var/lib/h2mp/upgrade-snapshots/pre-<UTC> \
  --confirm --json
```

See [`implementation/docs/upgrade-and-rollback.md`](implementation/docs/upgrade-and-rollback.md)
for full details.

### Backup and restore

Keep `/var/lib/h2mp/master.key` escrowed offline separately from backups: the
database alone cannot decrypt stored secrets without the original master key.
Manual backups use a separate recovery key never passed in argv:

```bash
export H2MP_RECOVERY_KEY='<strong-recovery-key>'
h2mp --output json backup create --recovery-key-env H2MP_RECOVERY_KEY
h2mp --output json backup list
h2mp --output json backup verify --id <backup-id> --recovery-key-env H2MP_RECOVERY_KEY
```

Restore from the panel (the UI prompts for step-up re-authentication) or CLI.
Sensitive restore/update actions require a recent step-up grant:

```bash
read -rsp 'Owner password: ' H2MP_CURRENT_PASSWORD; echo
h2mp auth step-up --password-env H2MP_CURRENT_PASSWORD
unset H2MP_CURRENT_PASSWORD
h2mp --output json backup restore --id <backup-id> \
  --recovery-key-env H2MP_RECOVERY_KEY --confirm "RESTORE <backup-id>"
```

API restore writes an isolated restore workspace (`live_cutover=false`). For
an offline/break-glass restore to `/var/lib/h2mp/h2mp.db` (services must be
stopped) and complete clean-host recovery steps, follow
[`implementation/docs/backup-and-recovery.md`](implementation/docs/backup-and-recovery.md).

### Troubleshooting

Run these first:

```bash
sudo /usr/local/lib/h2mp/h2mp-helper doctor
sudo /usr/local/lib/h2mp/h2mp-helper status
sudo journalctl -u h2mp-server -u h2mp-authd -u h2mp-helper -n 100 --no-pager
# Add -u h2mp-agent on standalone/all-in-one/node profiles.
```

Common problems:

- **`nftables is required (missing /usr/sbin/nft)`** — install it
  (`sudo apt-get install -y nftables` or `sudo dnf install -y nftables`) and
  rerun the same wizard command. Nothing was changed before this check.
- **Cloudflare preflight failed** — check the token permissions (Zone:Read and
  DNS:Edit), the selected zone, and that the hostname belongs to that zone.
- **Certificate issuance fails** — verify the domain is on Cloudflare DNS, the
  token has DNS:Edit, outbound HTTPS works, and port 80/443 are reachable from
  the internet for clients. Check `journalctl -u h2mp-server` (token values are
  redacted). Try `--staging` while diagnosing.
- **Panel unreachable** — for TLS installs open TCP 443 (and 8443 for remote
  nodes); for `--no-tls` use the SSH tunnel to `127.0.0.1:8080`. The panel
  refuses plain HTTP on public interfaces.
- **Address `127.0.0.1:8080` in use** — another process occupies the default
  pre-TLS listener. Stop it or remove the partial non-H2MP process and rerun.
  On an existing H2MP install the wizard skips this check.
- **Forgot admin password** — use the documented offline recovery procedure in
  [`implementation/docs/backup-and-recovery.md`](implementation/docs/backup-and-recovery.md);
  there is no default password or backdoor.
- **Node enrollment fails** — verify TCP 8443 is open on the Control Plane,
  the `--control-plane` URL is reachable from the node, the CP CA file matches
  the Control Plane certificate, and the one-time token has not expired or
  been used. Check `journalctl -u h2mp-agent` on the node and run
  `h2mp-helper doctor --mode agent`.

More: [`implementation/docs/troubleshooting.md`](implementation/docs/troubleshooting.md).

### Uninstall

Default uninstall removes the application, units, runtime sockets and the
H2MP-owned `inet h2mp` firewall table while preserving configuration, database,
master key, certificates, backups and service users:

```bash
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --json
```

To remove everything (after making and verifying backups and saving master-key
escrow elsewhere):

```bash
sudo /usr/local/lib/h2mp/h2mp-helper uninstall \
  --purge-config --purge-data --remove-users --confirm-purge --json
```

For a Remote Node, use `h2mp-helper uninstall --mode agent` (add purge flags
only after backup). Uninstall never removes unrelated files or nftables tables.

---

## 12. Advanced documentation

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
- [Release notes 1.0.0-m13.2](implementation/docs/release-notes-m13.md)
- [Security runbook](implementation/docs/security-runbook.md)
- [Known limitations](implementation/docs/known-limitations.md)
- [Platform support](implementation/docs/platform-support.md)

---

## Known limitations

These are honest boundaries of the current local release candidate
`1.0.0-m13.2`:

- **Signing/ceremony:** bundles are signed with a disposable campaign Ed25519
  key outside the repository. The production key ceremony and out-of-band trust
  root distribution have **not** been executed. Do not present these local
  bundles as production-signed releases until the owner completes
  [`implementation/docs/release-ceremony.md`](implementation/docs/release-ceremony.md).
- **Not published:** no Git tag, GitHub release or upload was created; this is
  a locally prepared release candidate.
- **ACME production:** Cloudflare DNS-01, A/AAAA record create/idempotency/
  conflict and Let's Encrypt **staging** issuance were verified against real
  Cloudflare and Let's Encrypt staging. Let's Encrypt **production** issuance is
  implemented but **not verified** in this campaign.
- **Firewall apply:** real nftables firewall apply through the wizard's
  firewall stage was **not verified** in acceptance (runs used
  `--no-firewall`); configure cloud/host firewall rules yourself as described
  above.
- **IPv6 AAAA:** automatic AAAA creation on a host with real public IPv6
  connectivity was **not verified**; strict gating (public IPv6 + outbound
  `tcp6` reachability) and real Cloudflare AAAA API upsert were verified
  separately.
- **VPN data-plane:** P4 acceptance verified instance config apply, unit
  activation, the real `hysteria` process and UDP/stats listeners; a complete
  VPN client tunnel handshake through the panel was **not** exercised in
  acceptance.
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
`v1.0.0-m11.1`; this candidate is local and unpublished).
