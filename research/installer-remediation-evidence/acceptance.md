# H2MP installer remediation — captured real-VM acceptance evidence (sanitized)

## p1-nftcheck.log
```
== Stage 0: preflight ==
error: nftables is required (missing /usr/sbin/nft); install it first: apt-get install -y nftables (Debian/Ubuntu) or dnf install -y nftables (RHEL-family)
```

## p1c-summary.log
```
== P1 clean-slate acceptance with remediated bundle ==
bundle-bins: h2mp h2mp-agent h2mp-authd h2mp-helper h2mp-server h2mp-wizard
UNINSTALL-EXIT=0
WIZARD-EXIT=0
== markers ==
== Stage 0: preflight ==
  helper bootstrapped from verified bundle 1.0.0-m12
== Stage 1: plan ==
== Stage 2: install (h2mp-helper install) ==
== Stage 2b: panel authentication ==
== Stage 3: DNS + TLS ==
  preflight ok: zone delta-kronecker.kdns.fr verified (Zone:Read + DNS:Edit probe)
Create/verify DNS A record rem-p1c.delta-kronecker.kdns.fr -> (detect failed; will prompt)? (wizard-managed; default keeps DNS manual) [y/N] [n]: Public IPv4 address for the A record: Proxy the panel hostname through the Cloudflare edge? [Y/n] [y]:   A record rem-p1c.delta-kronecker.kdns.fr -> 203.0.113.12 (created)
  IPv6: no strict public IPv6 reachability detected (dial tcp6 [2001:4860:4860::8888]:443: connect: network is unreachable); skipping AAAA record
  issuing panel certificate via DNS-01 (this can take up to a minute)...
  certificate wizard-panel-rem-p1c.delta-kronecker.kdns.fr (id 01a2ab3e-c07c-715c-80b5-1b4b6216e9af, expires 2027-02-27T02:30:27Z, auto_renew=true)
Public panel HTTPS listen port [443]: Trusted proxy CIDRs for X-Forwarded-For (comma-separated; empty = disabled; required only behind a reverse proxy):   local HTTPS health check ok (https://127.0.0.1:443/healthz, HSTS present)
  remote Agent gateway listening on 0.0.0.0:8443 (Agent CA dir /var/lib/h2mp/agent-ca)
== Stage 5: post-install report ==
  - verify: `h2mp-helper doctor` / `h2mp-helper status`
== errors ==
== services/listeners ==
h2mp-helper=active
h2mp-authd=active
h2mp-server=active
h2mp-agent=active
LISTEN 0      128                 *:443             *:*    users:(("h2mp-server",pid=714,fd=8))
LISTEN 0      128                 *:8443            *:*    users:(("h2mp-server",pid=714,fd=13))
LISTEN 0      128                 *:80              *:*    users:(("h2mp-server",pid=714,fd=14))
== healthz/redirect ==
https=200
strict-transport-security: max-age=31536000
http=308
== flags/env + dirs ==
# h2mp-wizard: bounded, non-secret serve flag environment (G-1).
# Loaded by h2mp-server.service EnvironmentFile; explicit argv flags take precedence.
H2MP_SERVE_LISTEN=0.0.0.0:443
H2MP_SERVE_TLS_CERT=/etc/h2mp/panel-tls/panel.crt
H2MP_SERVE_TLS_KEY=/etc/h2mp/panel-tls/panel.key
H2MP_SERVE_HTTP_REDIRECT=0.0.0.0:80
H2MP_SERVE_AGENT_LISTEN=0.0.0.0:8443
H2MP_SERVE_AGENT_CA_DIR=/var/lib/h2mp/agent-ca
drwxr-x--- 2 root h2mp 4096 Dec 25 06:59 /etc/h2mp/panel-tls
drwx------ 2 h2mp h2mp 4096 Dec 25 06:59 /var/lib/h2mp/agent-ca
total 20
drwxr-x--- 2 root h2mp 4096 Dec 25 06:59 .
drwxr-x--x 5 root root 4096 Dec 25 06:59 ..
-rw-r----- 1 root h2mp 5157 Dec 25 06:59 panel.crt
-rw-r----- 1 root h2mp  227 Dec 25 06:59 panel.key
-rwxr-xr-x 1 root root 12251296 Dec 25 06:57 /usr/local/bin/h2mp-wizard
-rwxr-xr-x 1 root root 17821856 Dec 25 06:57 /usr/local/lib/h2mp/h2mp-helper
== state ==
{
  "version": "1.0.0-m12",
  "profile": "standalone",
  "started_at": "2026-12-25T03:27:03.295975031Z",
  "updated_at": "2026-12-25T03:29:18.69064457Z",
  "stages_done": [
    "install",
    "login",
    "dns",
    "certificate",
    "tls",
    "firewall",
    "report"
  ],
  "panel_url": "http://127.0.0.1:8080",
  "hostname": "rem-p1c.delta-kronecker.kdns.fr",
  "certificate_id": "01a2ab3e-c07c-715c-80b5-1b4b6216e9af",
  "dns_provider_id": "01a2ab3c-fd5c-7e7d-a508-d2f38e8c172f",
  "admin_username": "owner"
}== doctor ==
DOCTOR-EXIT=0
doctor-pass=35
== rotated login ==
login=200
"must_change_password":false
== leak sweep ==
token-in-log=0
pw-in-log=0
otp-in-log=1
token-in-journal=0
P1C-DONE
```

## p2-summary.log
```
== P2 control-plane acceptance (panel-only, real TLS) ==
UNINSTALL-EXIT=0
WIZARD-EXIT=0
== Stage 0: preflight ==
  helper bootstrapped from verified bundle 1.0.0-m12
== Stage 1: plan ==
  profile:        control-plane (helper mode standalone, panel-only: no local Agent service or Hysteria core)
== Stage 2: install (h2mp-helper install) ==
== Stage 2b: panel authentication ==
== Stage 3: DNS + TLS ==
  preflight ok: zone delta-kronecker.kdns.fr verified (Zone:Read + DNS:Edit probe)
  issuing panel certificate via DNS-01 (this can take up to a minute)...
  certificate wizard-panel-rem-p2.delta-kronecker.kdns.fr (id 01a2ab42-1a3d-74b6-bc3f-9f938492991d, expires 2027-02-27T02:34:08Z, auto_renew=true)
Public panel HTTPS listen port [443]: Trusted proxy CIDRs for X-Forwarded-For (comma-separated; empty = disabled; required only behind a reverse proxy):   local HTTPS health check ok (https://127.0.0.1:443/healthz, HSTS present)
  remote Agent gateway listening on 0.0.0.0:8443 (Agent CA dir /var/lib/h2mp/agent-ca)
== Stage 5: post-install report ==
== services ==
h2mp-helper=active (enabled)
h2mp-authd=active (enabled)
h2mp-server=active (enabled)
h2mp-agent=inactive (not-found)
== panel-only absence checks ==
total 66012
drwxr-xr-x 2 root root     4096 Dec 25 07:02 .
drwxr-xr-x 4 root root     4096 Dec 25 07:02 ..
-rwxr-xr-x 1 root root 17424544 Dec 25 07:02 h2mp
-rwxr-xr-x 1 root root  8507552 Dec 25 07:02 h2mp-authd
-rwxr-xr-x 1 root root 17821856 Dec 25 07:02 h2mp-helper
-rwxr-xr-x 1 root root 23818400 Dec 25 07:02 h2mp-server
agent-binary=ls: cannot access '/usr/local/lib/h2mp/h2mp-agent': No such file or directory
core-binary=ls: cannot access '/usr/local/lib/h2mp/hysteria': No such file or directory
agent-unit=ls: cannot access '/etc/systemd/system/h2mp-agent.service': No such file or directory
instance-unit=ls: cannot access '/etc/systemd/system/h2mp-instance@.service': No such file or directory
agent-config=ls: cannot access '/etc/h2mp/agent.json': No such file or directory
agent-state=ls: cannot access '/var/lib/h2mp-agent': No such file or directory
agent-runtime=ls: cannot access '/run/h2mp-agent': No such file or directory
listeners:
LISTEN 0      128                 *:443             *:*    users:(("h2mp-server",pid=662,fd=8))
LISTEN 0      128                 *:8443            *:*    users:(("h2mp-server",pid=662,fd=13))
LISTEN 0      128                 *:80              *:*    users:(("h2mp-server",pid=662,fd=14))
== healthz/redirect ==
https=200
http=308
== state ==
{
  "version": "1.0.0-m12",
  "profile": "control-plane",
  "started_at": "2026-12-25T03:32:19.334823558Z",
  "updated_at": "2026-12-25T03:32:57.162128806Z",
  "stages_done": [
    "install",
    "login",
    "dns",
    "certificate",
    "tls",
    "firewall",
    "report"
  ],
  "panel_url": "http://127.0.0.1:8080",
  "hostname": "rem-p2.delta-kronecker.kdns.fr",
  "certificate_id": "01a2ab42-1a3d-74b6-bc3f-9f938492991d",
  "dns_provider_id": "01a2ab41-ccbb-7813-a1cd-d90cbad1182e",
  "admin_username": "owner"
}== doctor ==
DOCTOR-EXIT=0
34
PASS install_metadata: installed version 1.0.0-m12 schema 12 profile control-plane-only
PASS core_binary: not installed (control-plane-only profile)
PASS binaries: all four control-plane release binaries present with root-owned 0755 mode
PASS agent_binary_absent: not installed (control-plane-only profile)
PASS agent_config_absent: not installed (control-plane-only profile)
PASS unit_h2mp-agent.service_absent: not installed (control-plane-only profile)
PASS unit_h2mp-instance@.service_absent: not installed (control-plane-only profile)
== rotated login ==
login=200
"must_change_password":false
== leak sweep ==
token-in-log=0
pw-in-log=0
otp-in-log=1
P2-DONE
```

## p4-summary.log
```
== P4 all-in-one acceptance (real TLS + local instance) ==
UNINSTALL-EXIT=0
WIZARD-EXIT=0
== Stage 0: preflight ==
  helper bootstrapped from verified bundle 1.0.0-m12
== Stage 1: plan ==
  profile:        all-in-one (helper mode standalone)
== Stage 2: install (h2mp-helper install) ==
== Stage 2b: panel authentication ==
== Stage 3: DNS + TLS ==
  issuing panel certificate via DNS-01 (this can take up to a minute)...
  certificate wizard-panel-rem-p4.delta-kronecker.kdns.fr (id 01a2ab44-69c1-7688-a8c9-7c8368ab92f9, expires 2027-02-27T02:36:41Z, auto_renew=true)
Public panel HTTPS listen port [443]: Trusted proxy CIDRs for X-Forwarded-For (comma-separated; empty = disabled; required only behind a reverse proxy):   local HTTPS health check ok (https://127.0.0.1:443/healthz, HSTS present)
  remote Agent gateway listening on 0.0.0.0:8443 (Agent CA dir /var/lib/h2mp/agent-ca)
== Stage 5: post-install report ==
== TLS + doctor ==
https=200
http=308
DOCTOR-EXIT=0
35
== API key + CLI context ==
login=200
create-api-key=201
api-key-bytes=62
instance-create-exit=0
{
  "instance": {
    "id": "01a2ab44-b895-732b-a239-1c4f82ae76f7",
    "tenant_id": "01a2ab44-07df-76fb-858d-a612e78b53a5",
    "server_id": "01a2ab44-0e30-70ec-ad72-06b7e6df1cb9",
    "name": "p4-node",
    "core_version_id": "01a2ab44-b892-7cff-a387-42d96b81cf0f",
    "status": "stopped",
    "au
instance-id=01a2ab44-b895-732b-a239-1c4f82ae76f7
put-config=201
{"id":"01a2ab44-b8ad-7d98-b39d-878b5f9cc5eb","generation":2,"status":"validated","config_sha256":"d9fc83b4b1503833cdef535a8e9ca95779cb31dbb889e50dbcff8b8b852834
apply-exit=0
{
  "attempt": 1,
  "completed_at": "2026-12-25T03:35:37.766608416Z",
  "created_at": "2026-12-25T03:35:37.426744788Z",
  "id": "01a2ab44-b8d2-708b-9876-a129420e44bd",
  "max_attempts": 1,
  "paramete

start-exit=5

error [conflict]: instance is already running

== instance runtime ==
  h2mp-instance@p4-node.service loaded active running H2MP managed Hysteria instance p4-node
instance-units-count=1
unit=h2mp-instance@p4-node.service active=active enabled=enabled
Dec 25 07:05:37 DESKTOP-PIT2MF0 systemd[1]: Started h2mp-instance@p4-node.service - H2MP managed Hysteria instance p4-node.
Dec 25 07:05:37 DESKTOP-PIT2MF0 hysteria[763]: 2026-12-25T07:05:37+03:30        INFO        server mode
Dec 25 07:05:37 DESKTOP-PIT2MF0 hysteria[763]: 2026-12-25T07:05:37+03:30        INFO        traffic stats server up and running        {"listen": "127.0.0.1:29031"}
Dec 25 07:05:37 DESKTOP-PIT2MF0 hysteria[763]: 2026-12-25T07:05:37+03:30        INFO        server up and running        {"listen": ":24443"}
763 /usr/local/lib/h2mp/hysteria --disable-update-check server --config /etc/h2mp/instances/p4-node/config.yaml
udp   UNCONN 0      0                   *:24443            *:*    users:(("hysteria",pid=763,fd=3))
tcp   LISTEN 0      128         127.0.0.1:29031      0.0.0.0:*    users:(("hysteria",pid=763,fd=6))
"status": "running"
"status": "validated"
== leak ==
key-in-outputs=0
canary-in-inst.json=0
P4-DONE
```

## p3a-summary.log
```
== P3 CP setup: control-plane profile + gateway + enroll token ==
UNINSTALL-EXIT=0
WIZARD-EXIT=0
== Stage 0: preflight ==
  helper bootstrapped from verified bundle 1.0.0-m12
== Stage 1: plan ==
  profile:        control-plane (helper mode standalone, panel-only: no local Agent service or Hysteria core)
== Stage 2: install (h2mp-helper install) ==
== Stage 2b: panel authentication ==
== Stage 3: DNS + TLS ==
  issuing panel certificate via DNS-01 (this can take up to a minute)...
  certificate wizard-panel-rem-p3.delta-kronecker.kdns.fr (id 01a2ab46-050c-76be-9d69-aacec4da1352, expires 2027-02-27T02:38:27Z, auto_renew=true)
Public panel HTTPS listen port [443]: Trusted proxy CIDRs for X-Forwarded-For (comma-separated; empty = disabled; required only behind a reverse proxy):   local HTTPS health check ok (https://127.0.0.1:443/healthz, HSTS present)
  remote Agent gateway listening on 0.0.0.0:8443 (Agent CA dir /var/lib/h2mp/agent-ca)
== Stage 5: post-install report ==
LISTEN 0      128                 *:443             *:*    users:(("h2mp-server",pid=707,fd=8))
LISTEN 0      128                 *:8443            *:*    users:(("h2mp-server",pid=707,fd=13))
-- create API key for enroll:
login=200
create-api-key-p3=201
p3-key-bytes=62
-- CP-side enroll (wizard, self-bootstrapped helper):
enroll-cp-exit=0
enroll-token-bytes=44
  <token-masked>

=== CP side complete ===
Enrollment token (ONE-TIME, expires per TTL; shown once, never logged):

  <token-masked>

Transfer out-of-band to the node host (scp/paste), then run ON THE NODE:

  <token-masked>
    --bundle /path/to/h2mp-agent-<ver>-linux-amd64 \
    --public-key /path/to/release.pub \
    --control-plane https://<panel-host> \
    --enrollment-token-file /root/enrollment-token   # 0600, delete after use

Verification after the node starts:
  <token-masked>
  <token-masked>
The node mTLS key is generated ON the node; only the CSR leaves it.
-- relay:
relay listening on ('0.0.0.0', 18443) -> ('127.0.0.1', 8443)
LISTEN 0      64            0.0.0.0:18443      0.0.0.0:*
P3A-DONE
```

## p3c-summary.log
```
== P3c: CP-side verification + token/revoke behavior ==
node1-server-id=01a2ab46-3385-7b94-88bc-76cbf7271279
-- servers list (node1):
{"agent": {"agent_id": "01a2ab47-08cd-75c6-9ecb-6b84609e725b", "agent_version": "1.0.0-m12", "arch": "amd64", "buffer_depth_bytes": 5, "capabilities": ["diagnostics.collect", "test.echo", "test.helper_ping", "core.config.apply", "core.instance.start", "core.instance.stop", "core.instance.restart", "core.instance.status", "core.sessions.list", "core.sessions.kick", "network.firewall.observe", "network.firewall.apply", "network.firewall.rollback", "network.ports.check", "backup.node.create", "back
-- health:
{"server_id":"01a2ab46-3385-7b94-88bc-76cbf7271279","status":"online","agent":{"agent_id":"01a2ab47-08cd-75c6-9ecb-6b84609e725b","server_id":"01a2ab46-3385-7b94-88bc-76cbf7271279","status":"online","protocol_version":"1.0","agent_version":"1.0.0-m12","capabilities":["diagnostics.collect","test.echo","test.helper_ping","core.config.apply","core.instance.start","core.instance.stop","core.instance.restart","core.instance.status","core.sessions.list","core.sessions.kick","network.firewall.observe","network.firewall.apply","network.firewall.rollback","network.ports.check","backup.node.create","back
-- agent:
{"agent_id":"01a2ab47-08cd-75c6-9ecb-6b84609e725b","server_id":"01a2ab46-3385-7b94-88bc-76cbf7271279","status":"online","protocol_version":"1.0","agent_version":"1.0.0-m12","capabilities":["diagnostics.collect","test.echo","test.helper_ping","core.config.apply","core.instance.start","core.instance.stop","core.instance.restart","core.instance.status","core.sessions.list","core.sessions.kick","network.firewall.observe","network.firewall.apply","network.firewall.rollback","network.ports.check","backup.node.create","backup.node.verify","backup.node.restore","update.node.apply"],"os":"linux","arch"
-- CP journal: remote gateway requests (last 5 min):
Dec 25 07:08:28 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:28.003045341+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5310-7ba2-a634-bbaf60e2e63d","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":15}
Dec 25 07:08:28 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:28.487791307+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5503-75ae-ae60-ba43fa7b7ea8","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":3}
Dec 25 07:08:28 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:28.993793448+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-56f9-72f5-aa43-41ca311ce33e","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":7}
Dec 25 07:08:29 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:29.496405032+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-58ec-7165-bc23-192db92a9e82","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":10}
Dec 25 07:08:29 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:29.991108117+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5adf-7b22-8bd1-53cb155b26f8","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":5}
Dec 25 07:08:30 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:30.135330912+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-347a-74f8-88a7-b3091f51b793","method":"POST","path":"/agent/v1/channel/poll","status":503,"duration_ms":9979}
Dec 25 07:08:30 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:30.488721001+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5cd3-7912-ab70-a81d14907c7d","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":4}
Dec 25 07:08:30 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:30.988672585+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5ec8-7d83-b944-3a3c95cf87de","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":3}
Dec 25 07:08:31 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:31.171642179+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5f72-7e39-a27a-d12fc1fe2dd4","method":"POST","path":"/agent/v1/heartbeat","status":200,"duration_ms":16}
Dec 25 07:08:31 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:31.196113578+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5f8b-78e1-964f-163a7d55e9d0","method":"POST","path":"/agent/v1/channel/poll","status":200,"duration_ms":15}
-- enroll again for already-enrolled node1 (expect conflict, no new token):
enroll-again-exit=1
error: creating the enrollment token failed: POST /api/v1/servers/01a2ab46-3385-7b94-88bc-76cbf7271279/enrollment-tokens failed (409 Conflict): server already has an enrolled agent

-- revoke agent credentials (session+CSRF):
login=200
revoke=200
{"server_id":"01a2ab46-3385-7b94-88bc-76cbf7271279","id":"01a2ab46-3385-7b94-88bc-76cbf7271279","tenant_id":"01a2ab45-a786-77a4-88b0-2e86f01d9123","name":"node1","kind":"remote","status":"revoked","agent_id":"01a2ab47-08cd-75c6-9ecb-6b84609e725b","instance_ids":[],"core_agent_version":"1.0.0-m12","desired_generation":0,"observed_generation":0,"last_seen_at":"2026-12-25T03:38:31.164113579Z","revoke
-- servers list after revoke:
node1 revoked 2026-12-25T03:38:31.611879747Z 2026-12-25T03:38:31.164113579Z
-- CP journal after revoke (gateway denials, last 2 min):
Dec 25 07:08:28 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:28.487791307+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5503-75ae-ae60-ba43fa7b7ea8","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":3}
Dec 25 07:08:28 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:28.993793448+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-56f9-72f5-aa43-41ca311ce33e","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":7}
Dec 25 07:08:29 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:29.496405032+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-58ec-7165-bc23-192db92a9e82","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":10}
Dec 25 07:08:29 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:29.991108117+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5adf-7b22-8bd1-53cb155b26f8","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":5}
Dec 25 07:08:30 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:30.135330912+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-347a-74f8-88a7-b3091f51b793","method":"POST","path":"/agent/v1/channel/poll","status":503,"duration_ms":9979}
Dec 25 07:08:30 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:30.488721001+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5cd3-7912-ab70-a81d14907c7d","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":4}
Dec 25 07:08:30 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:30.988672585+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5ec8-7d83-b944-3a3c95cf87de","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":3}
Dec 25 07:08:31 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:31.171642179+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5f72-7e39-a27a-d12fc1fe2dd4","method":"POST","path":"/agent/v1/heartbeat","status":200,"duration_ms":16}
Dec 25 07:08:31 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:31.196113578+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5f8b-78e1-964f-163a7d55e9d0","method":"POST","path":"/agent/v1/channel/poll","status":200,"duration_ms":15}
Dec 25 07:08:31 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:31.490091949+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-60bc-749b-9cad-47cb77f86704","method":"GET","path":"/agent/v1/accounting/targets","status":200,"duration_ms":4}
Dec 25 07:08:31 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:31.985244647+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-62af-742d-8989-0764cf002090","method":"GET","path":"/agent/v1/accounting/targets","status":403,"duration_ms":0}
Dec 25 07:08:32 DESKTOP-PIT2MF0 h2mp-server[707]: {"time":"2026-12-25T07:08:32.124280259+03:30","level":"INFO","msg":"agentgw_remote_request","service":"h2mp-server","version":"1.0.0-m12","request_id":"01a2ab47-5fb8-7593-ab6f-7c835c6fa991","method":"POST","path":"/agent/v1/channel/poll","status":503,"duration_ms":898}
-- enrollment token creation after revoke (expect conflict):
token-after-revoke=409
{"type":"https://h2mp.example/problems/conflict","title":"Conflict","status":409,"code":"conflict","detail":"server is revoked or decommissioned","instance":"/api/v1/servers/01a2ab46-3385-7b94-88bc-76cbf7271279/enrollment-tokens","request_id":"req_uYUWfNMYVbD0tJL-"}
P3C-DONE
```

## rsm2-summary.log
```
== P1 resume: interrupt right after dns stage saved, then resume with 8080 occupied ==
UNINSTALL-EXIT=0
first-run killed after dns state; state:
{
  "version": "1.0.0-m12",
  "profile": "standalone",
  "started_at": "2026-12-25T03:41:42.664557023Z",
  "updated_at": "2026-12-25T03:41:50.21994263Z",
  "stages_done": [
    "install",
    "login",
    "dns"
  ],
  "panel_url": "http://127.0.0.1:8080",
  "hostname": "rem-rsm2.delta-kronecker.kdns.fr",
  "dns_provider_id": "01a2ab4a-6904-76d8-8c94-08e5b6ca2ed7",
  "admin_username": "owner"
}
-- listeners after kill:
LISTEN 0      128         127.0.0.1:8080       0.0.0.0:*    users:(("h2mp-server",pid=4283,fd=8))
-- resume run (no CF token env; port 8080 occupied by panel):
RESUME-EXIT=0
-- resume markers:
== Stage 0: preflight ==
  existing installation detected: port 8080 preflight skipped
== Stage 1: plan ==
== Stage 2: install already completed in wizard state; resuming ==
== Stage 2b: panel authentication (resume) ==
  DNS setup already completed in state; skipping Cloudflare preflight/provider step
  issuing panel certificate via DNS-01 (this can take up to a minute)...
  certificate wizard-panel-rem-rsm2.delta-kronecker.kdns.fr (id 01a2ab4a-b60e-7334-9cf4-9544fefd0fd0, expires 2027-02-27T02:43:35Z, auto_renew=true)
Public panel HTTPS listen port [443]: Trusted proxy CIDRs for X-Forwarded-For (comma-separated; empty = disabled; required only behind a reverse proxy):   local HTTPS health check ok (https://127.0.0.1:443/healthz, HSTS present)
  remote Agent gateway listening on 0.0.0.0:8443 (Agent CA dir /var/lib/h2mp/agent-ca)
== Stage 5: post-install report ==
-- state after resume:
{
  "version": "1.0.0-m12",
  "profile": "standalone",
  "started_at": "2026-12-25T03:41:42.664557023Z",
  "updated_at": "2026-12-25T03:42:29.004324241Z",
  "stages_done": [
    "install",
    "login",
    "dns",
    "certificate",
    "tls",
    "firewall",
    "report"
  ],
  "panel_url": "http://127.0.0.1:8080",
  "hostname": "rem-rsm2.delta-kronecker.kdns.fr",
  "certificate_id": "01a2ab4a-b60e-7334-9cf4-9544fefd0fd0",
  "dns_provider_id": "01a2ab4a-6904-76d8-8c94-08e5b6ca2ed7",
  "admin_username": "owner"
}
-- services/listeners/health:
h2mp-helper=active
h2mp-authd=active
h2mp-server=active
h2mp-agent=active
LISTEN 0      128                 *:443              *:*    users:(("h2mp-server",pid=4534,fd=8))
LISTEN 0      128                 *:8443             *:*    users:(("h2mp-server",pid=4534,fd=13))
LISTEN 0      128                 *:80               *:*    users:(("h2mp-server",pid=4534,fd=14))
https=200
http=308
DOCTOR-EXIT=0
doctor-pass=35
-- leak sweep:
token-in-logs=0
pw-in-logs=0
RSM2-DONE
```
