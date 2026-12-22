# First-Run Setup (M11 Standalone)

This page assumes `h2mp-helper install` completed successfully and the
one-time Owner credential was captured from the installer's `--secret-fd`
file (see `standalone-installation.md`). There are no default credentials.

## 1. Verify service health

```bash
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
/usr/local/lib/h2mp/h2mp-helper doctor
systemctl is-active h2mp-authd h2mp-server h2mp-helper h2mp-agent
```

`h2mp-helper doctor` must report all checks ok. After the local Agent
heartbeats, authenticated health reports dependencies `database=ok`,
`authd=ok`, `local_agent=online`; health reports `degraded` honestly if authd
cannot be synchronised or the Agent is offline/stale.

## 2. First login and password change

The CLI stores context/session files with mode `0600` and never accepts
passwords in argv:

```bash
export H2MP_CONFIG=/root/.config/h2mp/config.json
/usr/local/bin/h2mp auth login --url http://127.0.0.1:8080 \
  --username owner --password-fd 3 3</root/h2mp-admin-secret.txt

# Prefer environment/fd/stdin/TTY; example with env:
export H2MP_CURRENT_PASSWORD='<one-time-password>'
export H2MP_NEW_PASSWORD='<strong-new-owner-passphrase>'
/usr/local/bin/h2mp auth change-password \
  --current-env H2MP_CURRENT_PASSWORD --new-env H2MP_NEW_PASSWORD
unset H2MP_CURRENT_PASSWORD H2MP_NEW_PASSWORD
```

The first login forces a password change (`must_change_password`); all
administrative API calls except the change-password flow are blocked until it
is completed. Delete the one-time secret file after changing the password.
`h2mp auth login` creates an opaque session cookie pair plus CSRF token; the
context file stores only non-secret references, and the session file is
`0600`. For automation prefer a scoped API key supplied via
`H2MP_TOKEN`/`H2MP_API_KEY` or a `0600` token file.

Verify:

```bash
h2mp status
h2mp doctor
h2mp server list
```

## 3. Panel access

Default panel listener is `http://127.0.0.1:8080` (loopback HTTP only). Access
it locally on the host or through an SSH tunnel:

```bash
ssh -L 8080:127.0.0.1:8080 operator@host
```

For remote browsers use a same-host TLS reverse proxy (for example Caddy/nginx
terminating HTTPS and proxying to `127.0.0.1:8080`), or configure startup TLS
with `--tls-cert`/`--tls-key` plus a non-loopback `--listen` through a
`systemd` drop-in. The server refuses plain HTTP on a non-loopback address.
Panel runtime TLS/ACME automation remains deferred; public ACME issuance is not
verified in M11.

## 4. Minimal instance and client setup via CLI

Create an instance config (example loopback test listener; do not expose plain
UDP to untrusted networks without your network policy):

```bash
cat > /root/instance.yaml <<'YAML'
listen: "127.0.0.1:24443"
tls:
  sni_guard: strict
  sans: ["vpn.example.com"]
auth:
  type: http
traffic_stats_port: 29001
YAML

h2mp instance create --name edge --config-file /root/instance.yaml
h2mp config apply --instance <instance-id> --generation 1 --yes --wait
```

Create an access profile, a client user and a subscription. Generated
credentials/tokens are delivered once to a secret descriptor, never to argv or
plain logs:

```bash
cat > /root/profile.json <<'JSON'
{"name":"edge","server":"vpn.example.com","alpn":["h3"]}
JSON

h2mp profile create --name "Default" --template-file /root/profile.json \
  --formats uri,clash,singbox,json --instance-ids <instance-id> --default

h2mp user create --username alice --display-name Alice \
  --profile-id <profile-id> --secret-fd 3 3>/root/alice.secret
chmod 0600 /root/alice.secret

h2mp subscription create --user-id <user-id> \
  --secret-fd 3 3>/root/sub.token
chmod 0600 /root/sub.token

h2mp subscription render --id <subscription-id> --format uri
```

The public subscription endpoint is `/sub/v1/<token>` (formats
`uri|clash|singbox|json`). Keep the user credential and subscription token
secret; the renderer enforces trusted-CA `insecure:false` policy.

## 5. Backups and systemd enablement

- Immediately escrow `/var/lib/h2mp/master.key` offline with strict custody,
  and create an encrypted manual backup with a separate recovery key
  (`backup-and-recovery.md`). The database archive alone is insufficient for
  disaster recovery.
- The installer enables and starts all four fixed units and starts the local
  Agent. Core instance units are enabled when started by config apply so they
  restart after reboot; explicitly stopped instances stay stopped.
- Verify reboot persistence with `systemctl is-enabled` and a planned restart.
