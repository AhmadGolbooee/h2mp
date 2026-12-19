# Technical Report #7 - `acidmiku/z_panel`

Phase 2 source-code analysis. Inspected at default-branch `HEAD` (126 tracked files). Static inspection only; no code executed.
Licence: **no `LICENSE` file in tracked tree** (searched `LICENSE*` across 126 files: none). Repository is **all-rights-reserved by default - reference-only, no code reuse**.

## 1. Architecture

| Layer | Technology | Evidence |
|---|---|---|
| Backend API | FastAPI + SQLAlchemy 2 async + asyncpg | `backend/app/main.py:11-42`, `backend/app/database.py`, `backend/app/models.py` |
| Database | PostgreSQL 16 | `docker-compose.yml`, `docker-compose.prod.yml` |
| Migrations | Alembic, 11 revisions (`001_initial` ... `011_add_mtproxy_relay`) | `backend/alembic/versions/*.py` |
| Queue / worker | Redis 7 + arq (`WorkerSettings`, cron `health_checks`) | `backend/app/worker.py:20-102` |
| Node runtime | sing-box built from source `@v1.12.22` with `with_v2ray_api` etc., pushed to VPS | `backend/Dockerfile`, `backend/app/services/config_pusher.py` |
| Node binary (panel container) | `sing-box` static binary baked into backend image, copied over SSH | `backend/app/services/provisioner.py` |
| Remote management | asyncssh over SSH (TOFU pinning, `sudo -n` elevation) | `backend/app/services/ssh.py` |
| Frontend | React 18 + Vite + TypeScript + Tailwind + Radix + React Query + `@xyflow/react` | `frontend/package.json`, `frontend/src/` |
| Frontend serving | nginx (dev compose) / Caddy (prod compose, HTTPS) | `frontend/nginx.conf`, `docker-compose.prod.yml`, `frontend/Dockerfile` |
| Container | python:3.12-slim, non-root `appuser` via `gosu` entrypoint; mounts SSH keys | `backend/Dockerfile`, `backend/entrypoint.sh` |

Logical topology: one panel (API + worker + Postgres + Redis) manages N **servers** (each running Hysteria2 + VLESS-Reality in sing-box) and M **jumphosts** (Shadowsocks 2022 + optional MTProxy relay). Users, traffic and routing live only in the panel DB; per-node config is generated centrally from DB state and pushed over SSH.

## 2. Execution flow

### 2.1 Panel startup
- `backend/app/main.py:11-42`: FastAPI `lifespan` creates tables / initial admin on startup; `/api/health` unauthenticated liveness endpoint.
- `backend/app/worker.py:88-102`: arq `WorkerSettings` registers `task_provision_server`, `task_push_config`, `task_provision_jumphost`, `task_push_jumphost_config`, MTProxy install/uninstall/relay tasks, and `cron(task_health_checks, minute=set(range(60)))` - the health job runs every minute.

### 2.2 Authentication
- `backend/app/config.py:10-31`: settings from env. Defaults `SECRET_KEY="changeme"`, `ADMIN_PASSWORD="admin"`. Validator **raises** if `SECRET_KEY` is default or `ENCRYPTION_KEY` empty, but only **warns** when admin password is the default `"admin"`. Access token TTL 120 min; refresh TTL 7 days; CORS default `http://localhost:3000`.
- `backend/app/auth.py`: bcrypt (`hashpw`/`checkpw`), JWT HS256. Access token carries `type=access`, `jti`, and is checked against a Redis blacklist on every request. Refresh token has `type=refresh`, **no `jti` and no revocation list**.
- `backend/app/routers/auth.py:30-96`: `POST /login` issues access+refresh; `POST /refresh` mints new pair; `POST /logout` blacklists only the presented access-token `jti` (refresh token remains usable until expiry); `POST /change-password` does not revoke existing tokens.
- Frontend stores both tokens in `localStorage` keys `vpn_panel_token` / `vpn_panel_refresh_token` (`frontend/src/api/client.ts`, `frontend/src/hooks/useAuth.ts`) - XSS-exfiltratable, unlike the cookie-based panels in this study.
- `backend/app/models.py`: `AdminUser` has **no role/permission fields** - single-tier admin.

### 2.3 Server provisioning (SSH bootstrap)
Flow: `POST /api/servers` -> row created (`status=provisioning`, TOFU host key stored on first connect) -> arq `task_provision_server` -> `provisioner.py:35-69 _do_provision`:
1. `connect_and_pin()` (`ssh.py:82-108`): asyncssh with `known_hosts=None`, captures host key, compares to stored `known_host_key`, raises on mismatch; 3 retries / 30 s.
2. Removes old install; uploads `/app/sing-box-binary` (fallback apt install from `deb.sagernet.org` **without** `with_v2ray_api`, silently degrading stats); writes systemd unit if missing; installs `grpcurl` v1.9.1 linux_x86_64 via `curl|tar` **no checksum**.
3. Runs `sing-box version` and `sing-box generate reality-keypair`; generates `short_id = secrets.token_hex(8)`.
4. Cloudflare DNS: creates non-proxied A record (`prefix-<hex8>` or `s<hex10>` subdomain) using stored `CloudflareConfig.api_token` (encrypted at rest).
5. Stores encrypted Reality private key, fqdn/subdomain, `cf_dns_record_id`; pushes sing-box config and systemd override containing `CF_API_TOKEN` / `CF_DNS_API_TOKEN` env; opens UFW ports; enables/restarts service; polls 4 x 5 s and captures `journalctl` errors on failure.
6. Optionally runs **hardener** (`services/hardener.py`, 491 lines): random SSH port 10000-60000, installs fail2ban + unattended-upgrades, sysctl hardening, disables snapd/apache2/cups/avahi, sshd `PasswordAuthentication no`, `PermitRootLogin prohibit-password`, best-effort SSH port switch with UFW temp allow, bind check, remote re-verify and revert on failure; UFW `--force reset` default deny inbound + allow ssh/tcp, reality/tcp, hy2/udp; fail2ban jail (sshd maxretry 3 bantime 3600, optional `sing-box-ss`).
7. Optionally installs MTProxy (`services/telemt_installer.py`, 760 lines): Telemt `3.3.18` tarball `curl|tar` as root **no checksum**, fake-TLS TOML, systemd, UFW, wait for bind; builds `tg://proxy?...` link with `ee` secret; supports `socat` relay on jumphost -> server.
Hardening failures are only logged to `status_message`; server is still marked online.

### 2.4 Config generation & push
- `backend/app/services/singbox_config.py:10-131`: includes **active users only**. Emits:
  - `experimental.clash_api 127.0.0.1:9090`, `v2ray_api 127.0.0.1:10085` with stats users `hy2-in`, `vless-reality-in`;
  - DNS DoH 1.1.1.1 / 8.8.8.8;
  - Hysteria2 inbound with TLS via ACME **DNS-01** using the Cloudflare API token, which is written **in plaintext into the node's config JSON** in addition to the systemd env override;
  - VLESS+Reality inbound; direct outbound; route final `direct`.
- `backend/app/services/config_pusher.py:15-95`: writes `/etc/sing-box/config.json`, upgrades node binary from `/app/sing-box-binary` when `with_v2ray_api` missing, installs grpcurl, restarts sing-box.
- `routers/users.py:20-170`: create/update/delete of a user triggers `task_push_config` to all servers in `online`/`error` state and `task_push_jumphost_config` to jumphosts. Create generates `hysteria2_password=secrets.token_urlsafe(24)`, `uuid4()`, `sub_token=secrets.token_urlsafe(32)`; `traffic_limit_bytes=0` stored as `NULL` (unlimited).

### 2.5 Health, traffic accounting and quota enforcement
- `worker.py:70-73` -> `services/health.py:420-442 run_health_checks` -> `check_server_health` (`health.py:120-278`) and `check_jumphost_health` (`278-420`), every 60 s.
- Per server: `systemctl is-active sing-box` over SSH; `/proc/uptime`, `/proc/loadavg`, `free -b`, `df / -B1`; `/proc/net/dev` snapshot (retention 24 h); user traffic via `grpcurl -plaintext 127.0.0.1:10085 v2ray.core.app.stats.command.StatsService/QueryStats` (cumulative `user>>>name>>>traffic>>>uplink/downlink`), delta computed against `Server.traffic_cache` JSON with counter-reset handling; adds `ServerUserTraffic` rows and increments `User.traffic_used_bytes`.
- **Enforcement gap**: the health loop never compares `traffic_used_bytes`/`expires_at` against limits to trigger a re-push. `is_user_active()` is evaluated only when config is regenerated (user CRUD or explicit `POST /api/servers/{id}/sync`, `routers/servers.py:208-225`), so an expired or over-quota user keeps tunnel access until the next administrative action. This contradicts the product claim of traffic-limit/expiry enforcement.

### 2.6 Subscriptions and client configs
- `backend/app/routers/profiles.py:56-97 GET /api/profiles/sub/{token}` (public): Clash YAML with `Profile-Update-Interval: 6` and `Subscription-Userinfo`; tokens validated by unique `sub_token` and `is_user_active()`.
- `profiles.py:98-172 GET /sub/{token}/v2ray` (public): base64 URI list: optional jumphost `ss://` with per-user key `PBKDF2-HMAC-SHA256(hysteria2_password, b"zpanel-ss2022-user-key-v1", 100000)[:16]` base64, password `server_key:user_key`; per server `hysteria2://pw@fqdn:port?sni=...&insecure=0#...` and `vless://uuid@ip:port?...security=reality...flow=xtls-rprx-vision`.
- `profiles.py:172-224 GET /api/profiles/{user_id}/clash` (admin).
- `services/clash_config.py:1-326`: Mihomo YAML with 14 MetaCubeX `GEO_RULE_PROVIDERS` URLs; SSH jumphost (decrypted tunnel private key) or SS jumphost; per-server hy2 + vless entries with `dialer-proxy` through jumphost; proxy groups `url-test`/`fallback`/`load-balance`.

### 2.7 Chain editor (visual topology)
- `services/chain_config_generator.py:1-666` + `routers/chain_configs.py:1-457`: React Flow graph validation and generation of a **sing-box client config** JSON; per-owning-admin CRUD, `/validate`, `/{id}/export` (caches generated config), `import-from-profile/{user_id}`. This is a client-config designer only - it is **never applied to servers**.

## 3. Capability matrix

| Capability | Status | Evidence / notes |
|---|---|---|
| Hysteria2 inbound on nodes | Fully implemented | `services/singbox_config.py:10-131`; sing-box v1.12.22 pinned in `backend/Dockerfile` |
| Hysteria2 auth (userpass) | Fully implemented | passwords in node JSON generated from DB; `routers/users.py:51-79` |
| VLESS + Reality inbound | Fully implemented | same generator; keypair generated in `provisioner.py:69+` |
| Shadowsocks 2022 jumphost (per-user keys) | Fully implemented | `services/jumphost_singbox_config.py`, `jumphost_config_pusher.py`, `profiles.py:98-172` |
| SSH jumphost tunnel (Clash) | Partially implemented | `services/clash_config.py` (client config only; tunnel private key stored encrypted) |
| Quota / expiry enforcement | Partially implemented | fields + `is_user_active()` in `profiles.py`; **no automatic push on threshold crossing** in `services/health.py` |
| Traffic accounting (cumulative stats delta) | Fully implemented | `services/health.py:85-120`, `user.traffic_used_bytes`, `ServerUserTraffic` |
| System metrics / snapshots | Fully implemented | `health.py:16-74`, `/proc` parsing, 24 h retention |
| Multi-server provisioning via SSH | Fully implemented | `services/provisioner.py`, `services/ssh.py` |
| Batch server add | Fully implemented | `routers/servers.py:79-129 POST /batch` |
| SSH host-key TOFU pinning | Fully implemented | `ssh.py:43-108`, `models.Server.host_key` (migration 006) |
| Server hardening | Partially implemented | `services/hardener.py` 491 lines; failures swallowed/logged only, server still marked online |
| Cloudflare DNS automation | Fully implemented | `provisioner.py` A-record create; `CloudflareConfig.api_token` encrypted in DB |
| ACME TLS on nodes | Fully implemented | DNS-01 via CF token in `singbox_config.py` (token also in plaintext node JSON - see findings) |
| MTProxy (Telemt) install/uninstall/relay | Fully implemented (unsigned download) | `services/telemt_installer.py:1-760`, version `3.3.18`, no checksum |
| Subscriptions (Clash YAML + v2ray base64) | Fully implemented | `routers/profiles.py:56-172` |
| Subscription token rotation / QR codes | Not found | no rotation endpoint; grep for `qrcode`/`qr` in backend: none |
| Visual chain/client-config editor | Fully implemented (standalone) | `chain_config_generator.py`, `routers/chain_configs.py`; not applied to nodes |
| Routing rules / per-user geo rules | Fully implemented | `models.RoutingRule`, `UserRoutingConfig`, `routers/routing*` |
| Admin auth (JWT + Redis blacklist) | Partially implemented | `auth.py`, `routers/auth.py`; refresh token not revocable, password change doesn't revoke |
| RBAC / multiple admin roles | Not found | `AdminUser` has no role column (`models.py`) |
| Audit log | Not found | no AuditLog model or write path |
| Automated tests / CI | Not found | 0 test files, no `.github/` in tracked tree |
| Panel DB backup / restore | Not found | no backup router/script |
| Self-update / rollback | Not found | no update code path |
| Telegram bot / webhooks | Not found | no telegram/webhook modules in tracked tree |
| Logs viewer | Partially implemented | `routers/servers.py:358-387 GET /{id}/logs` -> SSH `journalctl` |
| Frontend UI | Fully implemented | React SPA with login, servers, users, routing, chain editor; nginx rate limits & CSP |

## 4. Security findings (initial)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| ZP-01 | High | Cloudflare API token written **in plaintext** into `/etc/sing-box/config.json` on every managed node (in addition to systemd env); any node compromise or config backup exposes the DNS-01 token capable of issuing certs/altering DNS for the zone. | `services/singbox_config.py` ACME DNS-01 block; `provisioner.py` systemd override |
| ZP-02 | High | Refresh JWT has no `jti` and no revocation; `POST /logout` blacklists only access token; change-password does not revoke sessions. Stolen refresh token valid 7 days. | `backend/app/auth.py`, `routers/auth.py:47-96` |
| ZP-03 | Medium | Tokens stored in `localStorage`; any XSS (including via dependency or chain-editor content) steals long-lived credentials. | `frontend/src/api/client.ts`, `hooks/useAuth.ts` |
| ZP-04 | Medium | Default admin password `"admin"` only produces a warning, not an error (unlike default `SECRET_KEY`). | `backend/app/config.py:10-31` |
| ZP-05 | Medium | `grpcurl` and Telemt binaries downloaded with `curl | tar` as root with **no checksum/signature verification**. | `services/config_pusher.py`, `services/provisioner.py`, `services/telemt_installer.py` |
| ZP-06 | Medium | `ssh_keys` router accepts arbitrary `private_key_path` existing inside the panel container (`os.path.isfile`), allowing an admin to reference any readable key file in the container; fingerprint computed with `subprocess.run(["ssh-keygen","-lf",...])`. | `backend/app/routers/ssh_keys.py` |
| ZP-07 | Medium | Provisioner fallback `apt install sing-box` from `deb.sagernet.org` yields binary **without `with_v2ray_api`**, silently breaking traffic accounting while server still marked online. | `services/provisioner.py` |
| ZP-08 | Medium | Hardening step failures are swallowed; panel reports server `online` even if SSH hardening/UFW/fail2ban did not apply. | `services/provisioner.py`, `services/hardener.py` |
| ZP-09 | Medium | Quota/expiry not enforced in real time (see flow 2.5): user remains connected after quota/expiry. | `services/health.py:420-442` lacks push trigger |
| ZP-10 | Low | Legacy Fernet fallback derives key from SHA-256 with a hard-coded legacy passphrase in migration `005_reencrypt_with_proper_fernet_key.py` (`LEGACY_RAW_KEY`). | `services/crypto.py`, `alembic/versions/005_*` |
| ZP-11 | Low | nginx rate limiting keys login/subscription zones on `X-Real-IP`; behind an untrusted proxy header spoofing bypasses brute-force limits (Caddy prod may overwrite it). | `frontend/nginx.conf` |
| ZP-12 | Info | `SECURITY.md:43` claims 24 h JWT lifetime while `config.py` sets access token to 120 min - documentation drift. | `SECURITY.md`, `config.py` |

No code-execution path via user-controlled shell strings was found: SSH commands are passed through `sudo -n sh -c <shlex.quoted>` (`services/ssh.py:109-166`), file writes go via SFTP/temp+`sudo mv`.

## 5. Quality / maintainability

- Well-structured FastAPI project: routers/services/models split, async SQLAlchemy, Alembic with 11 incremental migrations, typed Pydantic schemas, config validation via pydantic settings.
- Extensive domain logic (hardener 491 lines, chain generator 666 lines, telemt installer 760 lines) isolated in service modules - readable and testable, **but zero tests** exist.
- Inline long shell scripts inside Python strings (provisioner/telemt/hardener) are hard to review and version; no checksum pinning.
- Documentation exists (`README.md`, `SECURITY.md`) but already drifts from code (JWT TTL claim).
- Activity: recently maintained repo with frequent schema changes (11 migrations) and a modern frontend, but quality gate is absent (no CI/lint/test files).

## 6. Reusability / recommended approach

- **Do not copy code** - repository carries no licence. Use only as a design reference.
- Adopt as design patterns (clean-room):
  - TOFU SSH host-key pin with mismatch hard-fail + non-root `sudo -n` commands (better than password-based SSH in most panels).
  - Multi-node central config generation with per-node traffic cache/delta and `ServerUserTraffic` attribution.
  - Visual client-config chain editor as a *separate* config-design feature.
  - SS2022 jumphost with per-user keys derived via PBKDF2 from the user's Hy2 password - useful way to add multi-hop without per-user state on jumphost.
  - React Flow + FastAPI + arq stack as a candidate architecture for a multi-VPS platform.
- Must fix in any derivative design: real-time quota/expiry enforcement in the health loop (push config on transition to inactive; optionally `kick` via stats API), refresh-token rotation/revocation (store hashed refresh `jti` and revoke family), HttpOnly+Secure+SameSite cookies instead of `localStorage`, no plaintext DNS token on nodes (use DNS-01 delegate or per-node token/scoped API token, or TLS termination via panel-issued certs), checksum/signature verification for all downloaded binaries, default admin password hard fail.

## 7. Open questions

- Does `backend/app/main.py` startup seed admin password from env only, or also print/rotate default? (Not fully inspected; behavior on existing DB with default password unknown.)
- Are geodata files (`geoip`/`geosite`) referenced in `singbox_config.py` and downloaded with verification? Not traced.
- TLS/ACME renewal path on nodes relies on sing-box's own ACME; token rotation when CF token changes requires manual re-push - unverified.
- Exact semantics of `UserRoutingConfig.geo_rules` and whether routing rules are actually emitted in `singbox_config.py` (summary shows only direct outbound; routing rules may be client-side only) - needs follow-up before counting "per-user routing" as fully server-side.
