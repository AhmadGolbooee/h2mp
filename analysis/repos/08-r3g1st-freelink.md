# Technical Report #8 - `R3G1ST/FreeLink`

Phase 2 source-code analysis. Inspected at default-branch `HEAD` (61 tracked files). Static inspection only; no code executed.
Licence: README carries MIT badge/text (see `LICENSE` file in repo root - not re-read here; README "MIT"). Version markers are inconsistent: `VERSION` = `3.13.0-nexus`, `install.sh:2` = `v3.15.0-aurora`, README badge `3.15.0-aurora`, `api.py` FastAPI app version `3.10.10`, `update.sh:5` = `v3.12.0-aurora`. Project self-labels "BETA".

## 1. Architecture

| Layer | Technology | Evidence |
|---|---|---|
| Panel API | Single-file FastAPI app `api.py` (4,546 lines), uvicorn, slowapi limiter, Pydantic models | `api.py:1-159` |
| Database | PostgreSQL via `psycopg2` pool, DDL in `init_db()` (no migration framework; `ALTER TABLE` try/except) | `db.py:13-187` |
| Auth callback | Standalone stdlib HTTP server `auth.py` on `127.0.0.1:8001` | `auth.py:1-144` |
| Hysteria2 core | hysteria2 binary installed by `get.hy2.sh`; YAML `/etc/hysteria/config.yaml`, `auth.type: userpass`, Salamander obfs, trafficStats `127.0.0.1:9999` | `api.py:903-924`, `install.sh:137-168`, `api.py:3190-3207` |
| Traffic / online | `save_traffic.py` (60 s poll `/traffic` → `traffic_snapshots`), `online_detector.py` (2 s poll `/traffic` + `/online`), `traffic_history.py` (5 min snapshots file) | each file header |
| Speed limiting | `speed_limiter.py` rewrites `auth.userpass` entries and restarts hysteria | `speed_limiter.py:14-92` |
| Multi-protocol | WireGuard (`wireguard.py` 338 lines, `wg` CLI), Xray VLESS-WS + Shadowsocks (`xray.py` 272 lines), configs written by `install.sh` | `install.sh:70-135`, `xray.py`, `wireguard.py` |
| Multi-node | `nodes.json` + `node_agent.py` (193 lines) heartbeat every 30 s; panel pushes deploy/fix scripts over SSH (paramiko) | `api.py:3089-3641`, `node_agent.py` |
| Telegram | `bot.py` 691 lines (python-telegram-bot) admin commands + Mini App; `resource_monitor.py` alerts | `bot.py`, `resource_monitor.py:52-63` |
| Mini App / PWA | `web/miniapp.html` 1008 lines served at `/app`, `/app/{token}`; web panel `web/index.html` 2,849 lines (plus typo backup `index.htmly` 1,314 lines); client portal `web/client.html` 263 lines | `web/`, `api.py:550-690` |
| Systemd | `install.sh` creates only `freelink-api.service` and `freelink-bot.service` (both `User=root`) | `install.sh:294-338` |
| Backup / update | tar.gz in `/opt/freelink/backups`; `run_update()` `git pull` + `pip install` + restarts | `api.py:2545-2831`, `update.sh` |
| Process manager / proxy | nginx reverse proxy with TLS via certbot (`certbot certonly --nginx`) | `install.sh:171-246` |

## 2. Execution flow

### 2.1 Installation (`install.sh`)
- `install` path (`install.sh:473-496`): `install_deps` → `install_hysteria` → `install_xray` → `setup_database` → `setup_freelink` → `setup_ssl` → `configure_hysteria` → `configure_xray` → `configure_wireguard` → `configure_nginx` → `setup_systemd` → `setup_firewall`.
- DB: creates role `freelink` with fixed password `freelink_pass` and DB `freelink_db` (`install.sh:254-256`); `.env` written with `PG_PASS=freelink_pass`, `DOMAIN` default `link.qmbox.ru`, `TELEGRAM_TOKEN`, random `API_TOKEN` (`install.sh:265-282`).
- venv installs only `fastapi uvicorn psycopg2-binary pyyaml requests bcrypt qrcode python-multipart` (`install.sh:287`) - **missing** `psutil`, `python-dotenv`, `slowapi`, `paramiko`, `python-telegram-bot`, `aiofiles`, `cryptography` that `api.py`/`bot.py` import at module load (`api.py:10-14,153-157`, `requirements.txt:1-15`). As shipped, `freelink-api` would fail to import `psutil`/`dotenv`/`slowapi`.
- Hysteria: `configure_hysteria` writes `auth.type: userpass` with a single dummy entry `placeholder: placeholder` (`install.sh:142-163`) and points TLS at `/etc/hysteria/certs/cert.pem|key.pem`, but **no step creates those files** (certbot obtains `/etc/letsencrypt/live/$DOMAIN/fullchain.pem`, never copied; the self-signed fallback only exists inside the remote-node SSH deploy script at `api.py:898-901`). `configure_hysteria` also never wires Hysteria to the panel's `/api/auth` callback or `auth.py`.
- Systemd: only `freelink-api` and `freelink-bot` units are generated (`install.sh:298-336`), both `User=root`. The panel's service allowlist and `update.sh` expect `freelink-auth`, `freelink-traffic`, `freelink-online`, `freelink-history`, `freelink-monitor` (`api.py:1954`, `update.sh:98`) - these units are **not installed by `install.sh`**, so traffic polling/online detection/history/monitoring do not run on a fresh install.
- Node install (`install.sh node <IP> <PASS>`): uses `sshpass -p ... ssh -o StrictHostKeyChecking=no` (`install.sh:363`), installs WireGuard, Xray (curl|bash), Hysteria (curl|bash), nginx, generates WG keypair and Xray x25519 keys, writes configs, self-signed nginx cert; prints keys only; **does not register the node with the panel or install the agent**.

### 2.2 Admin authentication & sessions
- `load_admins()` (`api.py:168-175`): if DB has no admins, creates `admin` with random `secrets.token_urlsafe(16)` password, **prints it to stdout** (systemd journal), stores bcrypt hash (`hash_pw`, 12 rounds).
- `verify_pw()` (`api.py:185-198`): accepts bcrypt or **legacy unsalted SHA-256** (64 hex chars) compared with `==` (not constant time).
- Sessions: `create_session()` random 32-byte token stored in Postgres `sessions(token PK, username, created, expires)`, 24 h TTL; `validate_session()` DB lookup + expiry (`api.py:210-227`); no rotation on password change, no session list/revoke, token stored in plaintext.
- `POST /api/login` (`api.py:1092-1107`, 5/min): sets cookie `session` with `max_age=86400, httponly=True, secure=True, samesite="lax"` and also returns token in JSON body.
- Global middleware (`api.py:231-274`): bypass list `/login,/app,/deploy-test,/docs,/redoc,/web/,/static/`; always-open `/api/login,/api/logout,/api/auth,/api/miniapp/auth,/api/miniapp/login,/api/miniapp/quick-login,/form-login`; **all `/api/node/*` bypass session**; prefix-public `/api/status,/api/version,/api/plans,/api/session-token`; `/s/`, `/sub/`, `/client`, `/c`, `/client/` public (token-gated in handlers). Everything else requires a session from cookie or **`?_t=` query parameter**.
- Role checks are not enforced globally: most endpoints only call `validate_session()`; only a few (`/api/update/run`, `api.py:2817`) check `admins.get(user, {}).get("role") == "admin"`.
- **Mini App auth (`api.py:593-653`)**: `POST /api/miniapp/auth` (5/min) first attempts proper Telegram initData HMAC (`secret_key = HMAC_SHA256("WebAppData", bot_token)`, `hmac.compare_digest`). However:
  - if `TELEGRAM_TOKEN` is unset **or** `init_data` contains no `hash=`, the HMAC branch is skipped entirely;
  - fallbacks then accept **raw JSON body** (`init_data.startswith("{")`) or `user=<urlencoded json>` without any signature check (`api.py:630-637`);
  - the parsed `username`/`id` is used to call `create_session(f"tg:{display_name}")` (`api.py:649`) and set the admin session cookie.
  This lets any unauthenticated caller mint a valid panel session by posting e.g. `{"initData": "{\"username\":\"x\"}"}`.
- `GET /api/miniapp/quick-login?username=&password=` (`api.py:674-687`): **GET-based admin login with credentials in the URL query**, no rate-limit decorator, creates session and redirects to `/app/{token}` (token also in URL), sets cookie.
- `POST /api/miniapp/login` (`api.py:655-672`, 5/min) password login; `/app/{token}` (`api.py:558-572`) validates token in `sessions` **without expiry check** and sets cookie (per summary; handler at 558-572).
- `POST /api/auth` (`api.py:530-548`, 5/min) Hysteria auth callback: parses `auth` as `username:password` or legacy password, loops users comparing `name` and `hmac.compare_digest(password)` and returns `{"ok": True, "id": username}`; **no active/expiry/quota check** and no constant-time username check.

### 2.3 User management and traffic/quota
- Users table (`db.py:57-81` + incremental `ALTER`s `db.py:152-171`): `uid`, `name`, `active`, `expire_date` (text), `password` (plaintext), `traffic_limit` (MB), `traffic_used`, `traffic_saved_*`, `service_token`, `protocol`/`protocols` (CSV), WireGuard keys/address, `vless_uuid`, `ss_password`, `max_devices`, `speed_limit_mbps`, `subscription_id`, `ip`.
- `POST /api/user/create` (`api.py:1632-1681`) generates password/uuid/WG/SS material and writes Hysteria config (`auth.userpass` name→password) then restarts; `get_user_link()` (`api.py:310-351`) and `_add_extra_proto_links()` (`api.py:354-455`) build `hysteria2://`, `wg://`, `vless://`, `ss://` URIs. Hysteria links hardcode `port = 8443` and use `{name}:{password}` while installed server listens on `:443` and `auth.userpass` uses map of name→password (`api.py:327-334`) - port/link mismatch.
- Quota: `traffic_used` / `traffic_limit` stored; traffic accumulates from `/traffic` snapshots (`save_traffic.py:17-33`, `db.save_traffic_snapshots_batch`). **No code path disconnects or blocks a user when `traffic_used >= traffic_limit`** - only expiry is processed (`deactivate_expired_users`, `api.py:4332-4360`, run at startup + every 5 min via `startup_event`, `api.py:4398-4426`). `auth.py` checks active/expiry/device-limit but **not traffic quota** (`auth.py:31-71`).
- `deactivate_expired_users()` flips `active=False` in DB; nothing calls `node_agent` push immediately; Hysteria main config is updated on next user CRUD / speed-limit call.
- Max devices: `check_device_limit()` (`db.py:866-889`) counts distinct `client_ip` in `connection_log` within 5 min with `disconnected_at IS NULL`; `disconnected_at` is only set via `log_disconnect` (grep: no caller found outside `db.py`) so the window relies on `connected_at > NOW() - 5 minutes`; device limit only enforced by the standalone `auth.py` callback, which is not wired into Hysteria config.
- Speed limit: `set_speed_limit` (`api.py:2220-2239`) calls `speed_limiter.py` which rewrites `/etc/hysteria/config.yaml` `auth.userpass[name]` to `{password, up, down}` and restarts Hysteria (`speed_limiter.py:14-92`). Hysteria 2's `auth.userpass` expects `name: password` strings (core config); no validation of the object form and no `bandwidth` section; likely ineffective and risks breaking auth config. Also `node_agent.py:107-121` **overwrites** node `auth.userpass` with plain strings, dropping speed limits on nodes.
- Plans/subscriptions/payments: CRUD endpoints (`api.py:1818-1910`, `3974-4129`); `POST /api/check-expiry` only creates notifications (`api.py:2999-3018`); `POST /api/subscriptions/check-expiry` (`api.py:4305-4331`) and `deactivate_expired_users` handle expiry; no payment gateway - payments are manual records.
- Audit log: `audit_log()` writes to `audit_log` table (`db.py:512-525`); `/api/audit` and SSE `/api/audit/stream` (`api.py:1281-1293`, `1431-1455`).

### 2.4 Traffic, online detection and monitoring
- `save_traffic.py` every 60 s GET `http://127.0.0.1:9999/traffic` → inserts `traffic_snapshots` per user with node `__main__`; cleanup every 10 min (`save_traffic.py:17-38`, `db.py:615-667`).
- `online_detector.py`: polls `/traffic` and `/online` every 2 s, compares 30 polls (~60 s) to compute online users and speeds, writes `/opt/freelink/online_status.json` (`online_detector.py:13-85`).
- `traffic_history.py`: 5-min snapshots to `/opt/freelink/traffic_history.json`, max 8640 entries (30 days) (`traffic_history.py:5-42`).
- WebSocket `/ws/live?token=` (`api.py:2837-2916`) validates session token from query param, pushes online/traffic every few seconds to connected clients (`ws_clients`).
- `resource_monitor.py`: every 60 s checks CPU/RAM/disk thresholds and sends Telegram alerts to `TELEGRAM_ADMIN_IDS` with 30-min cooldown (`resource_monitor.py:18-152`); `resource_monitor.service` unit present; `dns_watcher.py`/`dns_logger.py` parse dnsmasq log into `/opt/freelink/dns_log.json` (committed state file `dns_log.json` present in repo).

### 2.5 Multi-node agent and remote deploy
- `nodes.json` structure: `__main__` node created by `ensure_main_node()` (`api.py:3454-3503`) plus remote entries with `token`, `status`, `last_seen`, metrics, `assigned_users`, SSH fields.
- Registration `POST /api/node/register` (`api.py:3511-3559`): requires `api_key == os.environ["NODE_API_KEY"]` (plain `!=`, single shared key); existing node matched **by name** returns its stored `token`; `NODE_API_KEY` is never written by `install.sh`, and `node_agent.py:156-161` does **not** send `api_key` at all → registration fails as shipped unless env configured manually.
- Heartbeat `POST /api/node/heartbeat` (`api.py:3562-3641`): body `{node_id, token, cpu_percent, ..., online_usernames, user_traffic}`; token compared with `!=`; stores metrics; saves traffic snapshots; logs connections; returns `users` list - **including each user's plaintext password, expire_date, speed_limit** - either explicit `assigned_users` or **all active users** if no explicit assignment (`api.py:3610-3641`).
- `node_agent.py` (`node_agent.py:1-193`): `get_server_info()` reads local psutil + `/online`; `push_users_to_hysteria()` rewrites `auth.userpass` with `name: password` for active users and `systemctl reload-or-restart hysteria-server`. It does not manage Xray/WG/SS users on the node, does not enforce expiry, and does not report Hysteria auth activity back beyond `/online`.
- Remote deploy `POST /api/nodes/deploy` (`api.py:3089-3384`, also `/api/miniapp/nodes/deploy` `838-988`): accepts SSH host/port/user/password, paramiko with `WarningPolicy` (no host-key verification, `api.py:3109-3110`), streams embedded bash script via `exec_command("bash")`: `apt-get install`, `bash <(curl https://get.hy2.sh/)`, dnsmasq config, downloads `node_agent.py` from panel `/api/node/agent-script`, downloads LE cert from panel `/api/node/cert` **without token** (fails - see below), writes Hysteria config with `userpass: placeholder: placeholder`, sets ip_forward + iptables NAT; stores `ssh_password` **plaintext** in `nodes.json` (`api.py:982`); registers node with token.
- `POST /api/nodes/{id}/fix` (`api.py:3798-3916`): re-runs a similar script with saved/plaintext SSH password (`api.py:3810,3817-3820`), again uses `WarningPolicy`, writes `placeholder` auth, saves SSH password plaintext, downloads cert without token.
- `GET /api/node/cert?token=` (`api.py:3391-3418`): authenticates by membership of `token` in list of all node tokens (query string, linear `in`), then returns tar.gz of the **main server's Let's Encrypt `fullchain.pem` + `privkey.pem`** (`DOMAIN` env). Any node token holder can download the panel's TLS private key; deploy scripts call it without `?token=` so cert download always 404s and falls back to self-signed in deploy (`api.py:898-901`), while `fix_node` does not even have the self-signed fallback.

### 2.6 Subscriptions / client portal
- `GET /sub/{token}` (`api.py:4130-4254`, public): finds user by `service_token == token` (plain `==`), checks `active` and `expire_date`; iterates online nodes (`__main__` always online, remote if `last_seen` < 120 s), emits Hysteria2 URIs with `pinnedPeerCertSha256=get_cert_hash()` (hash of main server cert regardless of node), optional Salamander obfs password from env; appends extra protocol links for WireGuard/VLESS/SS if enabled (`_add_extra_proto_links`); `?format=clash` returns minimal Mihomo YAML (only Hysteria proxies, select group, `MATCH,PROXY`); default returns plain-text newline-separated URIs (not base64). No `Subscription-Userinfo` header, no traffic/expiry info in response.
- `GET /api/client/sub/{token}` (`api.py:4256-4302`): client portal JSON (user status, online, subscription, traffic, plans).
- `GET /s/{token}` (`api.py:2246-2288`): self-service page.
- QR: `GET /api/qr/{uid}` and `/api/miniapp/qr/{uid}` (`api.py:2151-2182`) render QR of user link using `qrcode`; link regeneration via `gen-service-token` (`api.py:2289-2305`).
- Export `/api/export?fmt=json|csv` (`api.py:1911-1938`) and `/api/report` (`api.py:3022-3055`).

### 2.7 Backup, update, service control
- Backups (`api.py:2545-2703`): `POST /api/backups/create` runs `pg_dump` into tar.gz with `config.yaml` and `/etc/hysteria/config.yaml`; restore validates name with regex `^[a-zA-Z0-9_\-]+\.tar\.gz$`, writes a "safety backup" of legacy file list (`BACKUP_FILES` = data.yaml, admins.json, ... which are stale after Postgres migration), extracts `freelink_db.sql` into `/tmp`, runs `DROP SCHEMA public CASCADE; CREATE SCHEMA public;` then `psql -f`, extracts configs. Archive is unencrypted and includes DB dump (plaintext VPN passwords, admin bcrypt hashes) and obfs/Hysteria config; `tar.extract` without `filter='data'` (Python 3.12) though member names are constrained by the basename allowlist logic.
- Self-update (`api.py:2704-2831`): `GET /api/update/check` queries GitHub repo `R3G1ST/FreeLink`; `run_update()` runs `git stash`, `git pull origin main`, `pip install -r requirements.txt`, restarts `freelink-api, freelink-auth, freelink-bot, freelink-online, freelink-traffic, freelink-history` - no signature/tag pinning, ignores pull failure and continues, no rollback; `update_status["success"] = True` unconditionally at end (`api.py:2802`). `update.sh` (113 lines) does similar with `git pull`, backup tar of source + `.env`, migration via `db.init_db()`, restarts 7 services. `/api/hysteria/update` (`api.py:2463-2534`) downloads/installs Hysteria update via `get.hy2.sh` or GitHub release (not fully inspected).
- Service restart (`api.py:1952-1961`): allowlist of 8 service names, `subprocess.run(["/usr/bin/systemctl","restart",name])` safe from injection.
- Logs: `/api/logs`, `/api/logs/all`, `/api/logs/stream` (SSE), `/api/logs/export`, `/api/traffic-logs` (`api.py:1370-1476`, `2052-2084`); reads journalctl/file logs.

## 3. Capability matrix

| Capability | Status | Evidence / notes |
|---|---|---|
| Hysteria2 server provisioning in install script | Broken or deprecated | `install.sh:137-168` writes dummy `userpass: placeholder`, points to cert files never created; `install.sh:287` venv lacks runtime deps |
| Hysteria2 user auth callback | Partially implemented | `api.py:530-548` `/api/auth` has no active/expiry/quota checks; `auth.py:16-144` standalone callback on `:8001` is never referenced by any Hysteria config written in repo |
| Hysteria2 config sync from panel | Partially implemented | user CRUD rewrites main `/etc/hysteria/config.yaml` (`api.py` create/toggle/extend/delete paths); no push to remote nodes except heartbeat |
| Traffic stats via `/traffic` | Partially implemented | `save_traffic.py`, `online_detector.py`, `traffic_history.py` exist but their systemd units are not installed by `install.sh`; only `__main__` node polled locally |
| Quota enforcement | Broken or deprecated | `traffic_limit` stored/displayed; no code blocks/limits traffic; `auth.py` checks only active/expiry/device |
| Expiry enforcement | Partially implemented | `deactivate_expired_users()` at startup + 5 min (`api.py:4332-4360`, `4398-4426`) flips DB flag; Hysteria config push not triggered by this loop; `/api/auth` handler ignores expiry |
| Device limit | Partially implemented | `db.check_device_limit()` (`db.py:866-889`) only called from `auth.py`; `disconnected_at` never set by any caller |
| Speed limiting | Partially implemented | `speed_limiter.py:14-92` writes non-standard `{password, up, down}` userpass objects and restarts; node agent overwrites them; unverified against core |
| WireGuard | Partially implemented | `wireguard.py` + `install.sh:70-99` + `/api/wireguard/*`; per-user peers synced from panel; key material stored plaintext in DB; remote-node keys partially handled via `wg_node_keys` |
| VLESS (Xray) | Partially implemented | Xray WS inbound written by `install.sh:109-128`; `xray.py:42-61` adds clients with `flow: xtls-rprx-vision` (invalid for WS) to inbound[0]; links use WS path (`xray.py:85-95`); `xray.py:8-13` hard-coded Reality keys/flow only used in client-config helper that does not match installed WS server |
| Shadowsocks | Partially implemented | single global inbound password (`install.sh:120-123`); `xray.py:227-260` "add_ss_user" replaces the single password rather than adding per-user credentials |
| Multi-node agent / heartbeat | Partially implemented | `api.py:3511-3641`, `node_agent.py`; registration missing `api_key` in agent; shared `NODE_API_KEY`; agent only syncs Hysteria userpass; no Xray/WG/SS sync on nodes |
| Remote node deploy via SSH | Partially implemented (broken cert flow) | `api.py:3089-3384`; paramiko `WarningPolicy`; `ssh_password` stored plaintext; cert download lacks token; deploy script writes placeholder Hysteria auth |
| Node fix endpoint | Partially implemented | `api.py:3798-3916`; same cert-token bug; plaintext SSH password |
| Subscriptions (Hysteria2 plain URI) | Partially implemented | `api.py:4130-4254`; includes all online nodes + extra protocols; no userinfo headers; cert pin uses main cert for all nodes; plain `==` token compare |
| Clash YAML subscription | Partially implemented | `api.py:4240-4250`; only Hysteria proxies, ignores extra protocols and node jumphost |
| Client self-service portal | Partially implemented | `/s/{token}` + `/api/client/sub/{token}` + `client.html`; token-only auth |
| Plans / subscriptions / payments | Partially implemented | CRUD + expiry; manual payments only; auto-renew flag stored but no automatic renewal job found |
| QR codes | Fully implemented | `api.py:2151-2182` qrcode PNG of links |
| Telegram bot | Fully implemented (admin only) | `bot.py:1-691`; `is_admin()` from `TELEGRAM_ADMIN_IDS` / config; commands `/start,/stats,/server,/logs` + user create conversation; no user self-service bot |
| Telegram Mini App | Partially implemented | `web/miniapp.html`, `/app`; **unverified initData fallback grants admin session** (FL-01); GET quick-login (FL-02) |
| Resource monitor + Telegram alerts | Fully implemented | `resource_monitor.py:18-152`, `resource_monitor.service`; unit not installed by `install.sh` |
| DNS logging | Partially implemented | `dns_watcher.py`, `dns_logger.py`, committed `dns_log.json`; depends on dnsmasq on node; not wired to panel UI fully |
| WebSocket live metrics | Fully implemented | `api.py:2837-2916` `/ws/live?token=`; SSE logs/audit |
| Audit log | Fully implemented | `db.py:512-525`, `/api/audit`, `/api/audit/stream`, export |
| Admin roles | Partially implemented | `role` column + `/api/update/run` check only; all other admin endpoints ignore role |
| Backups (create/restore/download/delete) | Fully implemented (weak safety) | `api.py:2545-2703`; safety backup uses stale file list; no encryption |
| Self-update | Partially implemented | `api.py:2704-2831`, `update.sh`; no signature/tag, no rollback, reports success even when pull fails |
| Hysteria version check/update | Partially implemented | `api.py:2422-2544` |
| Tests / CI | Not found | no test files, no `.github/` workflows |
| Docker | Not found | no Dockerfile/compose in tracked tree |
| RBAC / multi-tenant | Not found | single admin role; no per-admin ownership |
| Webhooks | Not found | Telegram only |

## 4. Security findings (initial)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| FL-01 | Critical | `POST /api/miniapp/auth` creates a panel admin session from **unverified** raw JSON / `user=` initData whenever `TELEGRAM_TOKEN` is unset or `hash=` absent; resulting session passes the global middleware for all admin APIs. | `api.py:593-653` (fallbacks 630-637, `create_session` 649), middleware `api.py:264-274` |
| FL-02 | Critical | `GET /api/miniapp/quick-login?username=&password=` performs admin login with credentials in query string, no limiter decorator, session token placed in redirect URL `/app/{token}`. | `api.py:674-687` |
| FL-03 | Critical | Deploy/fix scripts download panel LE **private key** via `/api/node/cert` which authenticates by any node token in query; all node tokens stored in `nodes.json`; cert is main server's key, shared with nodes. Deploy/fix call it without token. | `api.py:3391-3418`, `api.py:896`, `api.py:3837` |
| FL-04 | High | Node deploy/fix uses paramiko `WarningPolicy` (no SSH host key verification) and stores SSH passwords **plaintext** in `nodes.json`; API responses for node list may expose them (needs UI check). | `api.py:3109-3110`, `3826`, `3828`, `982`, `3818-3820` |
| FL-05 | High | `/api/node/heartbeat` returns **all active users' plaintext passwords** to any authenticated node; node registration uses single shared `NODE_API_KEY` compared with `!=`, and re-registration by known name returns the stored node token. | `api.py:3516-3532`, `3562-3641` |
| FL-06 | High | Hysteria auth callback `POST /api/auth` ignores `active`, expiry and quota; any user record authenticates forever. `auth.py` old-format branch matches by password alone with `==`; `get_user_by_credentials` compares plaintext password in SQL. | `api.py:530-548`, `auth.py:79-128`, `db.py:203-208` |
| FL-07 | High | VPN user passwords, WG private keys, VLESS UUIDs, SS passwords stored plaintext in PostgreSQL with default `freelink_pass`; backup tarballs unencrypted include DB dump. | `install.sh:254-256`, `db.py:57-81,152-171`, `api.py:2587-2609` |
| FL-08 | Medium | Session token accepted from `?_t=` query parameter in global middleware; session token stored plaintext in DB; `/app/{token}` checks token without expiry. | `api.py:265-268`, `db.py:91-97`, `api.py:558-572` |
| FL-09 | Medium | Legacy unsalted SHA-256 admin hashes accepted with non-constant-time `==`, no rehash-on-login. | `api.py:185-198` |
| FL-10 | Medium | Default admin password printed to stdout/journal on first init; no forced change. | `api.py:168-175` |
| FL-11 | Medium | Self-update runs `git pull` + `pip install` from tracked `main` with no verification/rollback and reports success even if pull failed. | `api.py:2757-2808` |
| FL-12 | Medium | Installation/remote deploy pipe remote scripts to bash without pinning (`get.hy2.sh`, Xray install script, `curl | tar`), and node deploy/fix scripts run as root. | `install.sh:66,368,371`, `api.py:873`, `896` |
| FL-13 | Medium | No CSRF tokens on cookie-authenticated state-changing endpoints; several mutating operations are GET (`/api/restart`, `/api/clean` is POST, `/api/miniapp/quick-login`, `/api/update/check`). SameSite=Lax mitigates cross-site POST but not top-level GET. | `api.py:2036`, `674`, middleware `231-274` |
| FL-14 | Medium | Backup restore executes `DROP SCHEMA public CASCADE` and restores via `psql` without transaction/rollback; safety backup archives legacy files that no longer exist after Postgres migration; `tar.extract` unfiltered (member allowlist narrows it). | `api.py:2630-2672` |
| FL-15 | Medium | Hard-coded fallback domain `link.qmbox.ru`, hard-coded `REALITY_PRIVATE_KEY`/`PUBLIC_KEY` constants in `xray.py` (not used by install but emitted into client configs), and committed runtime state files (`dns_log.json`, `monitor_state.json`). | `xray.py:8-13`, `install.sh:238`, repo file list |
| FL-16 | Low | Hysteria `userpass: placeholder` dummy credential left in all generated configs (combined with broken install); link generator uses port 8443 vs server 443. | `install.sh:147-150`, `api.py:327,903-911,3195-3198,3846-3849` |
| FL-17 | Low | `/api/node/register`/heartbeat token comparisons not constant-time; `service_token` lookup uses `==`; `run_update_endpoint` role check uses admins map where miniapp `tg:` sessions have no admin entry. | `api.py:3519,3569,4136,2817` |
| FL-18 | Info | Version strings inconsistent across 5 files; `web/index.htmly` stale duplicate committed; README claims (auto-deploy, traffic tracking, backups, speed limits) overstate shipped install script. | `VERSION`, `install.sh:2`, `api.py`, `update.sh:5`, `web/` |

## 5. Quality / maintainability

- `api.py` is a 4,546-line monolith mixing models, helpers, 150+ route handlers, embedded remote bash scripts, backup/restore, update logic and WebSocket code. `db.py` is 904 lines with hand-rolled DDL and try/except `ALTER TABLE` migrations. No service layer, no test suite, no CI, no lint config.
- Multiple conflicting data-storage generations coexist: original JSON/YAML files (`admins.json`, `sessions.json`, `nodes.json`, `plans.json`, `subscriptions.json`, `data.yaml`, `traffic_history.json`, `online_status.json`, `monitor_state.json`, `audit.log`) partially migrated to PostgreSQL, leaving dead/legacy code paths (`BACKUP_FILES`, `update.sh` backup list, `load_sessions/save_sessions`, `load_admins/save_admins` wrappers).
- Install script, systemd units, service allowlists and update script disagree on which services exist and which dependencies are installed - a fresh deployment cannot run as documented.
- Security posture is weak: unverified Mini App auth, GET login, plaintext secrets, no host-key verification, global session check without role enforcement, legacy hash support.
- Positive aspects: broad feature surface (multi-protocol links, nodes agent, subscriptions, Telegram bot + Mini App, audit log, backups, self-update, QR, reports), rate limiting on several login routes, bcrypt for current admin hashes, safe allowlist for service restart, regex validation on backup names, parameterized SQL in `db.py`.
- Repo hygiene poor: committed state files, duplicate `index.htmly`, version drift, README claims exceeding code.

## 6. Reusability / recommended approach

- Licence: MIT (per README/LICENSE) - reuse legally possible with attribution, but **do not copy code as-is**; most modules would need rewrite.
- Worth borrowing conceptually (clean-room reimplementation):
  - Multi-protocol subscription aggregation (Hy2 + WG + VLESS + SS in one token URL) and client self-service portal.
  - `node_agent` heartbeat model with central user push and per-node traffic reporting.
  - Audit log + SSE live logs + WebSocket live metrics for operations visibility.
  - Telegram admin bot + Mini App + resource monitor alerts as an optional operations layer.
  - Plan/subscription/payment bookkeeping model.
- Must be redesigned, not reused:
  - Authentication: never trust unverified `initData`; always require valid Telegram HMAC (and reject when token unset); never put credentials in GET; session cookies HttpOnly+Secure+SameSite=Strict, no token in query; role checks at dependency level.
  - Secrets: encrypt SSH passwords/WG keys/API tokens at rest; never return user passwords to nodes except via per-node scoped credentials or panel-driven auth callback; no plaintext DB password.
  - Node trust: SSH host-key pinning (TOFU), per-node unique tokens hashed at rest, no shared API key, node cert issuance per node (ACME) instead of copying panel LE key.
  - Hysteria integration: use panel HTTP auth callback (or dynamic config generation + `hysteria` reload) with active/expiry/quota/device checks; push config immediately on state transitions; enforce quota via callback + periodic kick.
  - Installer: pinned versions with checksums, complete dependency set, systemd units for every worker, non-root services.
  - Updates: signed releases/tags, atomic switch + rollback, verify health before marking success.
  - Xray/WG/SS: per-user credentials and proper protocol parameters; do not reuse single global SS password or hard-coded Reality keys.

## 7. Open questions

- Whether any deployment actually runs `auth.py` (`freelink-auth` unit) and points Hysteria `auth.type: http` to `127.0.0.1:8001` - no such config exists in the repo; likely an out-of-band manual step not documented.
- `/api/nodes` and `/api/miniapp/nodes` responses: whether `ssh_password` and `token` are stripped before returning to the UI (not inspected in detail).
- `db.get_active_device_count`/`log_disconnect` usage: `disconnected_at` never observed to be set, so device counting depends on 5-minute connection window only.
- `do_hysteria_update` download source and verification (`api.py:2463-2519`) not line-by-line inspected.
- Actual `LICENSE` file text not re-read in this pass (README states MIT); confirm before any reuse.
