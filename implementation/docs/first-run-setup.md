# First-Run Setup

This page assumes the signed release `1.0.0-m15` (schema 17) was installed with
`h2mp-wizard install` (recommended) or `h2mp-helper install` (manual flow). The
root README contains the complete copy-paste walkthrough; this page summarizes
first login, initial configuration and verification.

For the recommended installer flow, the panel is reachable only after the
wizard has created/verified the apex and panel DNS records, issued separate
trusted certificates, wired TLS and reconciled local panel/Agent firewall
rules. Missing IPv6 is reported explicitly (`AAAA records NOT CREATED`), and
provider/network firewall status is always reported `BLOCKED/NOT VERIFIED`.
Open the panel, run **Setup wizard** (`/onboarding`), complete the Interface
form (all H2MP/Core settings with automatic ECH/obfs/congestion/bandwidth/
hopping dependencies and per-port firewall report), create the client user and
subscription, and verify connectivity diagnostics before sharing the
subscription. Normal onboarding does not require manual DNS edits, firewall
port commands, ECH key copying, obfs password sharing, hopping synchronization,
or SSH.

## 1. Verify service health

```bash
sudo /usr/local/lib/h2mp/h2mp-helper doctor
systemctl is-active h2mp-authd h2mp-server h2mp-helper h2mp-agent
curl -sk https://127.0.0.1/healthz
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1/healthz
```

`h2mp-helper doctor` must report all checks as PASS (35 checks for full
standalone, 34 for panel-only Control Plane; the latter intentionally has no
`h2mp-agent` or Hysteria core/instance unit; legacy `all-in-one` installs are
treated as standalone). After the local Agent
heartbeats, authenticated health reports dependencies `database=ok`,
`authd=ok`, `local_agent=online`; health reports `degraded` honestly if authd
cannot be synchronised or the Agent is offline/stale.

For a `--no-tls` loopback-only install, replace the HTTPS check with
`curl -fsS http://127.0.0.1:8080/healthz`. For the per-port firewall report use
`GET /api/v1/firewall/reconciliation`; provider/network-layer status is always
`blocked`/`not_verified` until the provider firewall is checked externally.

## 2. First login and password

### Wizard install (recommended)

During installation the wizard relays the one-time bootstrap credential to the
panel, logs in with it and immediately rotates it to the new admin password you
entered at the `new admin password (rotates the one-time credential)` prompt.
There is no default password and the one-time credential is dead after
rotation. Open `https://<panel-hostname>/` and log in as user `owner` with the
password you chose.

### Manual helper install

The one-time Owner credential is in the root-only `0600` file written through
`--secret-fd` (for example `/root/h2mp-admin-secret.txt`). It is never printed.
Log in, change the password immediately and delete the file:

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

If the panel uses a Let's Encrypt staging certificate or a private CA, add
`--ca-file /path/to/ca.pem` to the `auth login` command (on the server the
chain is `/etc/h2mp/panel-tls/panel.crt`, readable by root or by copying it to
a file readable by your admin user).

The CLI stores context/session files with mode `0600` and never accepts
passwords in argv. Session login uses an opaque cookie pair plus CSRF token;
the context file stores only non-secret references. For automation prefer a
scoped API key supplied via environment or a `0600` token file.

## 3. Panel access

With TLS wired by the wizard, open `https://<panel-hostname>/`. Port 80
redirects to HTTPS; the panel refuses plain HTTP on a non-loopback address.
For `--no-tls` loopback installs, access `http://127.0.0.1:8080` locally or
through an SSH tunnel:

```bash
ssh -L 18080:127.0.0.1:8080 operator@host
# browse http://localhost:18080
```

Automatic panel TLS uses Let's Encrypt DNS-01 through a Cloudflare API token
(Zone:Read + DNS:Edit). `--staging` is the verified acceptance path; production
Let's Encrypt issuance is implemented but **not verified** in acceptance. For
manual/other-provider TLS, see `standalone-configuration.md` and
`known-limitations.md`.

## 4. Minimal instance and client setup via CLI

Create a Hysteria 2 instance configuration (replace the domain/password):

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
# Use the instance id from the output:
h2mp config apply --instance <instance-id> --generation 1 --yes --wait
```

Applying the configuration starts `h2mp-instance@edge.service` and the pinned
Hysteria Core on UDP `24443` with loopback stats on `29031`. Open the UDP port
in your provider firewall.

Create an access profile, client user and subscription. Generated
credentials/tokens are delivered once to a secret descriptor, never to argv or
plain logs:

```bash
cat > /root/profile.json <<'JSON'
{"name":"edge","server":"vpn.example.com","alpn":["h3"]}
JSON

h2mp profile create --name "Default" --template-file /root/profile.json \
  --formats uri,clash,singbox,json,xray,singbox-full,mihomo --instance-ids <instance-id> --default

h2mp user create --username alice --display-name Alice \
  --profile-id <profile-id> --secret-fd 3 3>/root/alice.secret
chmod 600 /root/alice.secret

h2mp subscription create --user-id <user-id> \
  --secret-fd 3 3>/root/sub.token
chmod 600 /root/sub.token

h2mp subscription render --id <subscription-id> --format uri
```

The public subscription endpoint is `/sub/v1/<token>` (formats
`uri|clash|singbox|json|xray|singbox-full|mihomo`). The three complete native
subscription URLs are `/sub/v1/<token>/xray`,
`/sub/v1/<token>/singbox-full`, and `/sub/v1/<token>/mihomo`. Keep the user
credential and subscription token secret; the renderer enforces trusted-CA
`insecure:false` policy (with certificate pinning where supported). Optional
client bandwidth hints for the Brutal variant are set in the access-profile
client template as `bandwidth_up_mbps` and `bandwidth_down_mbps` (or in the Web
Panel Access profiles form).

## 5. Backups, key custody and systemd enablement

- Immediately escrow `/var/lib/h2mp/master.key` offline with strict custody,
  and create an encrypted manual backup with a separate recovery key
  (`backup-and-recovery.md`). The database archive alone is insufficient for
  disaster recovery.
- The installer enables and starts the fixed units and starts the local Agent
  (full profiles). Core instance units are enabled when started by config apply
  so they restart after reboot; explicitly stopped instances stay stopped.
- Verify reboot persistence with `systemctl is-enabled` and a planned restart.
- Panel-only Control Plane installs do not include `h2mp-agent`,
  `h2mp-instance@.service` or the Hysteria core; enroll remote nodes with
  `h2mp-wizard enroll` and `h2mp-wizard enroll --node-side` as described in
  the root README.
