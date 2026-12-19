# Technical Report #3 — `ReturnFI/Blitz`

- Repository: `https://github.com/ReturnFI/Blitz`, inspected read-only from `repositories/ReturnFI-Blitz` at default-branch `HEAD` `281afcc351` (2026-07-08). 159 tracked files; repository archived on GitHub. Version file `VERSION` = `2.5.3`.
- Licence: GNU GPL-3.0 (`LICENSE`, GPLv3 text).
- Stack: Python 3 (Click CLI, FastAPI + Jinja2 web panel served by Hypercorn behind Caddy, aiohttp "normalsub" subscription service, `pyTelegramBotAPI`, `pymongo`), Go 1.22 HTTP auth service (`core/scripts/auth/user_auth.go`, built in CI as `user_auth`), Bash installers/systemd units, MongoDB (`blitz_panel`), official Hysteria 2 binary.
- Nature: **single-node, local-only management panel** for one Hysteria 2 server. All "server management" is shelling out to local Python/Bash scripts with root privileges on the same machine. Not a multi-server orchestrator: "nodes" are static extra server entries appended to client subscriptions (`nodes.json`); no node agent or remote install exists. External-node traffic ingestion is a single HTTP endpoint.
- Note on lineage: #6 `0xd5f/ANY` is a code-level derivative of Blitz with re-initialised git history; see `06-0xd5f-any.md` for the delta. #19 `Odik3/Hysteria2` is a stale, unmodified GitHub fork at Blitz v1.2.0 (0 unique commits).

## 1. Architecture

| Layer | Path | Notes |
|---|---|---|
| Top-level installer | `install.sh` (291 lines), `upgrade.sh` (359 lines), `menu.sh` (~1,231 lines) | Interactive root installers/menus: OS/AVX checks, MongoDB 8.0 repo install, downloads `Blitz-${arch}.zip` from GitHub Releases into `/etc/hysteria`, creates venv, runs `python3 cli.py ...`, installs `hys2` alias/menu, handles upgrade/uninstall. |
| CLI | `core/cli.py` (Click), `core/cli_api.py` (901 lines) | `Command` enum maps logical operations to script paths under `/etc/hysteria/core/scripts` (`cli_api.py:24-63`). `run_cmd()` executes `subprocess.run(list, shell=False)` (`cli_api.py:96-121`); `run_cmd_and_stream()` for installer (`:124-153`). |
| Hysteria load | `/etc/hysteria/config.json` (JSON, not YAML; repo template `config.json` 87 lines) | Installer rewrites `hysteria-server.service` from `config.yaml` to this file (`core/scripts/hysteria2/install.sh:65-68`). Paths constants in `core/scripts/paths.py:8` and `core/scripts/path.sh:3`. |
| Auth callback | `core/scripts/auth/user_auth.go` → systemd `hysteria-auth.service` | Listens `127.0.0.1:28262`, `POST /auth`, reads Mongo `blitz_panel.users`. Built in `.github/workflows/release.yml:31-34`; service installed by `core/scripts/scheduler.sh:41-66` running as **root** (`User=root`, line 51). |
| Traffic accounting | `core/traffic.py` (231 lines), invoked by scheduler | Polls Hysteria stats API `http://127.0.0.1:25413` with `trafficStats.secret` from `config.json` (`traffic.py:17-19, 62-76`); writes deltas to Mongo; `--no-gui` also calls `kick_expired_users()` (`:207-228`). `fcntl` lock `/tmp/hysteria_traffic.lock`. |
| Scheduler | `core/scripts/scheduler.py` (107 lines) → systemd `hysteria-scheduler.service` (root) | `schedule` loop: `traffic-status --no-gui` every 1 minute, `backup-hysteria` every 6 hours (`scheduler.py:86-93`); runs each command through `/bin/bash -c "source venv && python3 cli.py ..."` with `shell=True` (`:39-50`). |
| Web panel | `core/scripts/webpanel/` (FastAPI app `app.py`, 70 lines) | Hypercorn bound to `127.0.0.1:28260` (`app.py:63-70`), `root_path='/{ROOT_PATH}'` (`:34`), mounted behind Caddy service `hysteria-caddy.service` (`webpanel_shell.sh:155-174`). Panel service runs as **root** (`webpanel_shell.sh:137-152`); `Restart=always` is commented out (line 146). |
| Panel edge | Caddy (`webpanel_shell.sh:70-134`) | Only `/$ROOT_PATH/*` is reverse-proxied to the panel; all other paths `abort` (default) or serve a decoy site at `DECOY_PATH` on the same domain (`:78-133`). Panel `.env` generated in `webpanel_shell.sh:41-68` at `/etc/hysteria/core/scripts/webpanel/.env`. |
| Subscriptions | `core/scripts/normalsub/normalsub.py` (681 lines, aiohttp) → systemd `hysteria-normal-sub.service` (root) behind Caddy `hysteria-caddy-normalsub.service` | Listens `127.0.0.1:28261` (`normalsub.sh:7-8`), Caddy routes only `/<SUBPATH>/*` to it (`normalsub.sh:59-91`). `.env` has random 32-char alnum `SUBPATH` (`:48-56`). |
| URI / QR generation | `core/scripts/hysteria2/wrapper_uri.py` (159 lines), `show_user_uri.py` (229 lines), `core/scripts/nodes/node.py` (229 lines) | Builds `hy2://` URIs from local config/env, `.configs.env` IPs, `nodes.json` entries, optional normalsub link; QR via `qrcode` terminal output or web JS (`users.js:390-404`). |
| Telegram bot | `core/scripts/telegrambot/runbot.py`, `tbot.py`, `utils/*.py` (13 files) | `pyTelegramBotAPI` (`telebot`) long polling; service `hysteria-telegram-bot.service` runs as root (`runbot.py:19-31`); token/admin IDs/backup interval persisted plain in `telegrambot/.env`. |
| Extra features | `core/scripts/hysteria2/{manage_obfs,masquerade,ip,extra_config,update_geo,tcp-brutal,...}`, `warp/`, `tcp-brutal/`, `limit.sh`, `services_status.sh` | Shell/Python helpers toggled by CLI and panel API. |
| Data store | MongoDB (no auth configured) | DB `blitz_panel`; collections `users` (`database.py:1-44`), plus `active_connections` used by IP limiter (`limit.sh:6-7`). Schema-less; no migration framework; `core/scripts/db/migrate_users.py` migrates legacy `/etc/hysteria/users.json` into Mongo. |
| Packaging / CI | `.github/workflows/release.yml` | On `VERSION` change builds Go auth binary and zips `Blitz-amd64.zip` / `Blitz-arm64.zip`; no tests run. |
| Frontend | `core/scripts/webpanel/templates/*.html` (Jinja2), `assets/js/{users,settings,hysteria_settings,index,config,base}.js`, `assets/css/custom.css` | Server-rendered shell pages; all data operations are fetch/XHR to `/api/v1`. |

### 1.1 Hysteria 2 server configuration (template `config.json` + installer overrides)

`core/scripts/hysteria2/install.sh`:
- Runs official installer `bash <(curl -fsSL https://get.hy2.sh/)` (line 13) without checksum/pinning.
- Generates a self-signed EC P-256 CA key/cert valid 36,500 days with `CN=$sni` (`:17-19`), downloads `geosite.dat`/`geoip.dat` from `Chocolate4U/Iran-v2ray-rules` (`:20-22`), computes SHA-256 pin (`:26`).
- Generates 32-char alphanumeric Salamander `obfs` password and a random UUID used as `trafficStats.secret` (`:38-40`); creates system user `hysteria` (`:45-47`); detects default-route interface (`:49`).
- `jq` patches `listen`, `tls.cert/key/pinSHA256`, `obfs.salamander.password`, `trafficStats.secret`, and `outbounds[0].direct.bindDevice` (`:51-63`). **The template's `tls.insecure: true` is kept** (`config.json:6`), and cert/key paths point to the self-signed pair. Then rewrites the systemd unit and restarts (`:65-82`); installs auth + scheduler services (`:86-100`); creates default user `default` with 30 GB / 30 days (`:114`).

Template (`config.json`): `listen ":<port>"`; `tls` with `insecure: true`, `pinSHA256`; `obfs.type: salamander`; `auth.type: http` → `http://127.0.0.1:28262/auth` (no `insecure` flag needed on loopback HTTP); QUIC windows 8 MiB/20 MiB, 20 s idle, 1024 streams, PMTUD enabled; bandwidth 200 mbps up/down (`ignoreClientBandwidth:false`); `disableUDP:false`; `speedTest:false`; TLS resolver 8.8.8.8/1.1.1.1; outbound `v4` direct bound to default interface; ACL inline rejects `geosite:ir`, `geoip:ir`, RFC1918/ULA ranges; `trafficStats.listen 127.0.0.1:25413`, `secret: $UUID`.

Config is editable in bulk through the panel API (`POST /api/v1/config/hysteria/file`, `hysteria.py:327-346` → `cli_api.set_hysteria2_config_file()` writes raw JSON and restarts). **No schema validation** of the posted JSON.

### 1.2 Data model (MongoDB `blitz_panel`)

- **users** (`core/scripts/db/database.py:1-44`; `add_user.py:43-51`): `_id` = lowercased username (regex `^[a-zA-Z0-9_]+$`, `add_user.py:34-36`), `password` (plaintext; random 32-char alphanumeric if omitted, `add_user.py:30-32`), `max_download_bytes` (GB×2³⁰, 0 treated as no limit by auth/traffic), `expiration_days`, `account_creation_date` (`YYYY-MM-DD`, set at creation or first activity by traffic poller; used as the subscription start date), `blocked`, `unlimited_user` (bypasses expiry/quota and IP limit), `upload_bytes`, `download_bytes`, `online_count`, `status` (`Online`/`Offline`/`On-hold`), `note`.
- **active_connections** (IP limiter, `limit.sh:6-7, 28-56`): `{_id: username, ips: [ip,...]}`.
- No admin collection: the single admin credential lives in the web panel `.env`.
- Legacy `/etc/hysteria/users.json` format is migrated by `core/scripts/db/migrate_users.py:9-70`. Legacy `core/scripts/hysteria2/auth_server.py` (aiohttp + JSON file) remains in the tree but **is not used by the systemd setup** — dead/legacy code.

## 2. Execution flows

### 2.1 Installation / upgrade

1. Top-level `install.sh`: root + OS version check (Ubuntu 22+/Debian 12+) and AVX check for MongoDB (`install.sh:53-83`); installs dependencies and MongoDB 8.0 from the official repo (`install.sh:90-...`); downloads the latest GitHub Release zip (`Blitz-${arch}.zip`, `install.sh:195-216`) with `curl` and no checksum verification; extracts to `/etc/hysteria`; builds venv and installs `requirements.txt`; installs `hys2` alias; invokes `cli.py` to install Hysteria, scheduler, etc.
2. `core/scripts/hysteria2/install.sh` (see §1.1) starts `hysteria-server.service`, `hysteria-auth.service`, `hysteria-scheduler.service`.
3. Upgrades: `cli.py update-hysteria2` → `hysteria2/update.py` (105 lines): backs up `/etc/hysteria/config.json` → `config_backup.json` (`:14-21`), runs `bash -c "$(curl -fsSL https://get.hy2.sh/)"` with `shell=True` (`:32-40`), re-applies systemd unit rewrite (`:42-...)`, restarts (`:63-70`); `upgrade.sh` (359 lines) downloads the release zip, migrates `users.json` via `migrate_users.py`, replaces code, preserves user data, restarts services. `core/scripts/hysteria2/version.py` / `server.py` compare local `VERSION` with GitHub raw VERSION/changelog.
4. Web panel install: `cli.py webpanel -a start -d <domain> -p <port> -au <user> -ap <pass> [..]` → `webpanel_shell.sh` installs Caddy if needed (`:8-39`), writes `.env` with random `ROOT_PATH` (`openssl rand -hex 16`, 32 hex chars) and `API_TOKEN` (`openssl rand -hex 32`), stores `ADMIN_PASSWORD` as **unsalted SHA-256 hex** (`:46, 51-62`), writes Caddyfile and systemd units, starts `hysteria-webpanel` and `hysteria-caddy` (`:176-228+`).

### 2.2 Client authentication (Hysteria → Go auth callback)

`core/scripts/auth/user_auth.go:51-111`:
1. Only `POST /auth`; decodes `{addr, auth, tx}`; splits `auth` on the first `:` (`strings.Cut`, line 63) into username/password (usernames cannot contain `:`).
2. Looks up `users._id == username` with 5 s Mongo timeout (`:69-77`); unknown user → `{ok:false}`.
3. `blocked` → `{ok:false}` (`:79-82`).
4. Password compare with `subtle.ConstantTimeCompare`; **on mismatch sleeps 5 s** in the request goroutine (`:84-88`).
5. `unlimited_user` → immediately `{ok:true,id:username}` (`:90-94`).
6. Expiry: parse `account_creation_date` (`2006-01-02`); if valid and now > creation + `expiration_days`, reject (`:96-102`). If creation date is missing/unparseable the expiry check is skipped (account remains valid — e.g. never-activated accounts, whose creation date is set on first traffic).
7. Quota: reject if `max_download_bytes > 0 && download_bytes + upload_bytes >= max_download_bytes` (`:104-107`).
8. Returns `{ok:true,id:username}` (`:109-110`). Logs discarded in production handler (`log.SetOutput(io.Discard)`, `:114`).

Hysteria uses `id` (username) as the traffic-stats key and in `/online` client lists.

### 2.3 Traffic accounting, online status, enforcement

`core/traffic.py` (run every minute by `scheduler.py:69, 89`):
- `process_and_update_traffic()` (`:90-112`): `GET /traffic?clear=1` and `GET /online` via `Hysteria2Client` (`hysteria2-api` package; `traffic.py:92-93`), loads all Mongo users, computes updates per user, `db.update_user()`.
- Per user (`:114-138`): adds `upload_bytes`/`download_bytes` deltas; `online_count` = number of connections from `/online` (`:78-88, 116-119`); before first activity (`account_creation_date` absent): no activity → status `On-hold`, first traffic/online → sets `account_creation_date = today` and `Online`/`Offline` (`:125-136`); afterwards `Online` if `online_count > 0` else `Offline`.
- `kick_expired_users()` (`:140-178`): marks users whose date expired or usage ≥ quota as `blocked:true, status Offline, online_count 0`; then kicks still-online ones in batches of 50 via the stats API `kick` (`:169-176`). Note: it does **not** skip `unlimited_user` here, but the auth server exempts them; once `blocked` is set, the auth server blocks them regardless (only relevant if an admin re-enables after quota reset).
- Entry point `main()` (`:207-228`): flock; `--no-gui` runs traffic update then kick; `kick` only kicks. No handling for API failure: an exception in `traffic_status()` logs and returns None; `kick_expired_users` still runs with possibly stale Mongo counters.
- Accuracy: stats are cleared every minute; a crash/restart of Blitz or Hysteria between polls loses up to ~1 min of usage. Over-quota users can keep using for up to one polling interval (auth uses counters as of the last poll).

### 2.4 User provisioning and editing

- `cli_api.add_user()` (`cli_api.py:307-328`) builds `python3 add_user.py <username> <traffic GB> <expiration_days> <password> ...`, generating a 32-char password if omitted (`:156-164, 313`). `add_user.py` validates user regex, lowercases, writes Mongo doc with `status: "On-hold"`.
- `cli_api.edit_user()` (`:349-393`) invokes `edit_user.py` with flags `--new-username --password --traffic-gb --expiration-days --creation-date --blocked --unlimited --note`; `edit_user.py` updates fields and supports rename by insert+delete (`edit_user.py:57-70`).
- Bulk creation: `bulk_users.py` via `POST /api/v1/users/bulk/`. Reset: `reset_user.py` (resets counters/blocked state; API `GET /api/v1/users/{username}/reset`). Kick: `kickuser.py` (CAS/HTTP API kick). Removal: `remove_user.py`.
- Panel web routes (`routers/user/user.py:15-96`) render users pages/paginated rows/search by calling `cli_api.list_users()` per request (runs a script each time). Frontend `assets/js/users.js` handles add/edit modal, password display, QR modal via `QRCodeStyling`, bulk actions and calls `/api/v1/...`.

### 2.5 Client URIs, QR, external nodes

- `wrapper_uri.py:36-130`: `generate_uri()` → `hy2://<username>:<password>@<ip>:<port>?...` with `insecure=0` only when server config `tls.insecure` is false (`:68-72`), `sni`, `obfs=salamander`, `obfs-password`, `pinSHA256` appended raw; query values are **not URL-encoded** (`:36-46`). `process_users()` (`:48-130`) reads Mongo users, `.configs.env` (`IP4`, `IP6`, `SNI`), `config.json` (`obfs`, `tls.pinSHA256`, `tls.insecure`, `listen`), builds `ipv4`, `ipv6`; for each entry in `/etc/hysteria/nodes.json` builds additional URIs (node name, ip, optional port/sni/pin/obfs/insecure); adds `normal_sub` link if normalsub is configured (`:124-126`). Emits JSON consumed by `cli_api.show_user_uri_json()` and `show_user_uri.py`.
- `show_user_uri.py` (229 lines): CLI rendering of local IPv4/IPv6 URIs, external nodes, normalsub link; `-qr` ASCII QR; `-a` all; `-s` sing-box link when `hysteria-singbox.service` is active (service is **not created anywhere** — see status table); `-n` normalsub.
- `nodes/node.py` (229 lines): manages `nodes.json` (validates IP/domain, SNI, SHA-256 pin `XX:...`, port), adds/deletes/lists external nodes, and can generate a self-signed cert (`generate-cert`, `:146-195`). Nodes are only static URI entries; no remote agent, install, traffic collection or health check.
- Panel API `POST /api/v1/config/ip/nodestraffic` (`config/ip.py:126-161`): accepts `{users:[{username, upload_bytes, download_bytes, status, online_count, account_creation_date}]}` and adds arbitrary deltas to Mongo via `db.update_user()`; no validation of deltas, no signature/timestamp/replay protection; accessible to anyone holding the panel API token/session. Used with an external node agent that is **not part of this repository** (Blitz does not ship one).

### 2.6 Subscriptions ("normalsub") and QR

`core/scripts/normalsub/normalsub.py` (aiohttp app, 681 lines):
- Routes: `GET /<SUBPATH>/{password_token}` (`:444`) + static style/script, robots, 404 handlers. Behind Caddy with its own service and random `SUBPATH` (`normalsub.sh:43-91`).
- Rate limiting: in-memory `RateLimiter(100 requests / 60 s)` keyed by first `X-Forwarded-For` (or `X-Real-IP`) entry (`:44-59, 464-465, 500-507`); Caddy sets `X-Forwarded-For {remote_host}` (`normalsub.sh:79`). In-memory dict never evicts old IP keys (slow memory growth under many IPs).
- Auth: token = **Hysteria user password**, looked up with `db.collection.find_one({"password": password_token})` (`:202-206`); token regex `^[a-zA-Z0-9]+$` (`:530`); if unknown → 404-ish. No separate revocable subscription token.
- User state: `get_user_info()` loads Mongo doc (`:208-224`). Handler only checks `blocked` (`:540-541`); **expired/over-quota users are not filtered here** — enforcement relies on the 1-minute traffic poller setting `blocked=true`. Blocked users receive a fake URI / fake sing-box config (`_handle_blocked_user`, `:556-589`).
- Response negotiation by User-Agent (`:524-605`): browsers get an HTML page with subscription URL QR and import links (sing-box, hiddify, streisand, nekobox) plus per-URI QRs (`:609-639`); sing-box UA gets JSON merged from `singbox.json` template + generated outbounds (`:595-600`, generator `:268-360`); otherwise a text URI list with headers `//subscription-userinfo: upload=..; download=..; total=..; expire=..`, `//profile-title: <username>-Blitz ⚡`, `//profile-update-interval: 1` (`:381-411`). Extra URIs from `/etc/hysteria/extra.json` appended (`:365-...`). For v2rayN UA the `pinSHA256` value is converted from hex to base64 (`:391-395`).
- `get_all_uris()` runs `python3 /etc/hysteria/core/cli.py show-user-uri -u <username> -a` via `subprocess.Popen(list)` (`:183-199, 226-240`); `shlex.quote`/list form; usernames validated against DB.
- sing-box outbound template (`normalsub.py:287-330`) hardcodes `"insecure": True` in TLS (`:320`) and does not parse `pinSHA256`/`insecure` from the URI (so sing-box clients skip verification).
- Subscription page template files: `core/scripts/normalsub/template/{index.html,script.js,style.css}`; `singbox.json` template (170 lines).

### 2.7 Web panel authentication / API

- `.env` (`webpanel_shell.sh:54-63`): `DEBUG, DOMAIN, PORT, ROOT_PATH, API_TOKEN, ADMIN_USERNAME, ADMIN_PASSWORD(=sha256(password)), EXPIRATION_MINUTES`, optional `DECOY_PATH`. Loaded by pydantic-settings (`config/config.py:4-20`).
- Middleware (`webpanel/middleware/auth.py:14-74`): public routes only `/{ROOT_PATH}/login` and `/{ROOT_PATH}/robots.txt` (`:24-29`). For any path containing substring `/api/v1/` (`:31`): if `Authorization` header exists it must equal `API_TOKEN` (raw `==`, `:36-40`); a wrong header returns 401 immediately, without checking the session cookie. Otherwise a `session_id` cookie is looked up in the in-memory `SessionStorage` dict and expiry-checked (`:43-63`); failures redirect to login for pages, 401 JSON for API. `AfterRequestMiddleware` only adds `X-Robots-Tag: noindex, nofollow` (`middleware/request.py:6-12`).
- Login (`routers/login/login.py:13-49`): `POST /login` form fields; compares `sha256(password)` hex to `ADMIN_PASSWORD` with plain `==` (`:27-28`); on success creates session (`secrets.token_hex(32)`, `session/session.py:40-47`), redirects, sets cookie `session_id` **without `httponly`, `samesite`, or `secure`** and with default path `/` (`login.py:36`). No login rate limit, lockout, captcha or audit log. Single hard-coded admin account; no admin CRUD, no 2FA, no permission roles. `logout` revokes session and deletes cookie (`:41-49`). Sessions are lost on process restart; expired entries are not proactively evicted.
- API surface (`core/scripts/webpanel/routers/api/v1/`): 64 routes under `/api/v1`:
  - `/users` — list/add/bulk add/bulk URI/bulk delete/get/patch/delete/reset/URI (`user.py:19-267`).
  - `/server` — status, services status, version, version/check (`server.py:8-...`).
  - `/config/...` — Hysteria settings, backup/restore, obfs, masquerade, raw config file get/set, IP limiter start/stop/clean/config get/set, decoy setup/stop/status (`config/hysteria.py:15-446`); IP/nodes/nodestraffic (`config/ip.py:20-161`); extra URIs (`config/extra_config.py`); TCP Brutal install, geo update (`config/misc.py`); normalsub start/stop/subpath (`config/normalsub.py`); singbox start/stop (`config/singbox.py`); Telegram start/stop/backup interval (`config/telegram.py`); WARP install/uninstall/configure/status (`config/warp.py`).
- Every API handler calls `cli_api.*`, which runs a local script through `subprocess.run([...], shell=False)` (`cli_api.py:96-121`). Values are passed as argv elements; `cli_api.py` raises typed errors mapped to HTTP 400/422/500.
- OpenAPI docs: FastAPI defaults (`/docs`, `/openapi.json`, `/redoc`) are enabled; `setup_openapi_schema()` (`openapi/openapi.py:6-39`) adds the `Authorization` header API-key scheme to every `/api/v1/` operation. Docs routes are not in the public list, so they require a session cookie (not the API token, because `is_api_request` only matches paths containing `/api/v1/`).
- CSRF: cookie-authenticated state-changing endpoints accept cross-site form/fetch requests — no CSRF token, no SameSite cookie attribute, and many mutating operations are `GET` (`set-port/{port}`, `set-sni/{sni}`, `enable-obfs`, `disable-obfs`, `backup`, `reset`, WARP status irrelevant). The random `ROOT_PATH` is obscurity, and the cookie is sent with path `/` for the whole domain.
- Panel UI: Jinja2 templates `login.html`, `index.html`, `users.html`, `users_rows.html`, `settings.html`, `config.html`, `hysteria_settings.html`, `base.html`; JS uses fetch to `/api/v1` and stores nothing security-sensitive in localStorage (token is embedded in settings template only when rendered? `config.js`/`base.js` handle API URL construction). QR generation in browser with `QRCodeStyling` (`users.js:390-404`).
- Decoy site: Caddy serves files from a directory path when the request does not match `/$ROOT_PATH/*` on port 443 (`webpanel_shell.sh:78-100`), or on a separate port 443 site (`:123-132`); panel API can set up/stop decoy and report status (`hysteria.py:398-446`).

### 2.8 Feature toggles that rewrite `config.json`

- Obfs (`manage_obfs.py`, 104 lines): `--generate` adds Salamander with 32-char random password; `--remove` deletes `obfs`; `--check` reports status; restarts Hysteria. `cli_api.py:249-261`.
- Masquerade (`masquerade.py`, 101 lines): enable only when `obfs` absent (`:31-33`), sets `{"type":"string","string":{content:"HTTP 502: Bad Gateway", headers Server: Caddy, statusCode:502}}` (`:35-45`); disable removes key; `status` prints Enabled/Disabled; restarts Hysteria.
- Port (`change_port.py`, 52 lines): regex validates 1–65535, sets `config['listen'] = ":{port}"`, restarts. SNI (`change_sni.py`): rewrites `.configs.env` SNI (and cert? — SNI env used by URI generation) and restarts/regenerates? (read at `core/scripts/hysteria2/change_sni.py`).
- Extra configs (`extra_config.py`): stores list of `{name, uri}` for non-Hysteria URIs in `/etc/hysteria/extra.json`; used only to append to subscriptions. Not actual protocol support (no core config/outbound integration).
- WARP (`core/scripts/warp/*`): installs `wgcf`/WARP, edits `config.json` outbounds (`warp`/`warps`) and ACL; `restore.py:131-136` removes WARP outbound/ACL if `wg-quick@wgcf.service` inactive. `warp.py` router exposes install/uninstall/configure/status.
- TCP Brutal (`core/scripts/tcp-brutal/install.py`): installs Brutal congestion-control library and patches Hysteria (invoked via `POST /api/v1/config/install-tcp-brutal`).
- Geo data (`update_geo.py`): downloads geoip/geosite datasets per country (`iran`, `china`, `russia`) — endpoint `GET /api/v1/config/update-geo/{country}`.
- IP limiter (`core/scripts/hysteria2/limit.sh`, 310 lines) — see §2.9.

### 2.9 IP limiter service (`limit.sh`)

- Installed as systemd `hysteria-ip-limit.service` running as root (`:193-214`); config defaults `BLOCK_DURATION=60`, `MAX_IPS=1` written to `.configs.env` if missing (`:9-18`).
- `run` starts an auto-unblock loop every 10 s (`:108-120, 283-289`) and tails `journalctl -u hysteria-server.service -f`, parsing lines containing `client connected`/`client disconnected` with `grep -oP '"addr": ...'` and `'"id": ...'` (`:158-191, 298-302`).
- On connect: add IP to `active_connections` set via `mongosh --eval` string interpolation (`:28-40`); previously blocked IPs are re-blocked (`:168-172`); `unlimited_user` exempt (`:176-185`); if distinct IP count > `MAX_IPS`, blocks **all** IPs of the user (`:83-106, 122-134`) with `iptables -I INPUT -s <ip> -j DROP` (`:58-71`), logs to `/tmp/hysteria_blocked_ips.txt` (path from `paths.py` / `path.sh`, `BLOCK_LIST`), auto-unblocks by deleting the iptables rule (`:73-81`).
- Limitations: depends on Hysteria's journal log format and field names (fragile across core versions/log level changes); a user with >1 IP gets all IPs blocked for the duration even if some are legitimate; `iptables DROP` blocks the IP for **all** services on the host, not just Hysteria; `mongosh` scripts are built by string interpolation of log-derived username/IP; `sed -i "/^$ip_address,/d"` on the block list is unanchored wrt regex metacharacters; only IPv4 address extraction pattern `([^:]+)` handles IPv4 `addr` (Hysteria logs `host:port`; IPv6 `[::1]:port` would parse incorrectly); block state is lost on reboot while Mongo `active_connections` persists; `DISABLE`/clean deletes block list and drops collection (`:136-156`).

### 2.10 Backup / restore / update

- `backup.py` (69 lines): `mongodump --db=blitz_panel --out=/opt/hysbackup/mongodump_<ts>` (`:30-35`), zips DB dump plus `/etc/hysteria/{ca.key,ca.crt,config.json,.configs.env}` into `/opt/hysbackup/hysteria_backup_<ts>.zip` (`:11-52`). No pruning/rotation of old backups; archive is **unencrypted** and contains CA private key, stats secret/obfs password, and all user password hashes? (users plaintext passwords) from the DB dump.
- Panel API `GET /api/v1/config/hysteria/backup` triggers `cli_api.backup_hysteria2()` then returns the newest zip as `FileResponse` (`hysteria.py:131-154`). Telegram bot can trigger backup and send the zip to admins (`telegrambot/utils/backup.py:17-84`; hourly automatic sending uses the same latest zip, `BACKUP_INTERVAL_HOUR`).
- Restore API `POST /api/v1/config/hysteria/restore` (`hysteria.py:156-206`): requires a valid zip containing flat `config.json`, `.configs.env` and at least one `blitz_panel/` entry, then calls `restore.py` (`:156-206`). `restore.py`: `safe_extract()` allowlists flat `{ca.key,ca.crt,config.json,.configs.env}` and `blitz_panel/` prefix with realpath traversal check (`:30-45`); requires `blitz_panel/` dump dir (`:77-81`); runs `mongorestore --db=blitz_panel --drop --dir='<tempdir>/blitz_panel'` through `subprocess.run(..., shell=True)` (`:16-24, 84`) — path is from a temp dir, not user text; copies config/CA files with `shutil.copy2` (`:87-93`); `adjust_config_file()` rebinds outbound `v4` to current default interface and strips WARP outbound/ACL rules when `wg-quick@wgcf.service` is inactive (`:114-142`); resets ownership/mode on CA files and restarts Hysteria (`:97-102`). No config schema validation after extraction.
- Scheduler backup every 6 h (`scheduler.py:90`); no backup retention (disk grows).
- Updater: `hysteria2/update.py` (backs up config, runs official install script, restores systemd unit rewrite, restarts). Panel "update" and Telegram/version checks call `version.py`/`server.py` comparing against GitHub.

### 2.11 Telegram bot

- `telegrambot/runbot.py` (start/stop/set interval/info; writes `/etc/hysteria/core/scripts/telegrambot/.env` with `API_TOKEN`, `ADMIN_USER_IDS`, `BACKUP_INTERVAL_HOUR`, creates `hysteria-telegram-bot.service` running `tbot.py` as root, `runbot.py:13-54`).
- `tbot.py`: admin-gated handlers (`utils/command.py:11-26`: `API_TOKEN`, `ADMIN_USER_IDS` JSON list, `is_admin`; `run_cli_command` uses `shlex.split` + `subprocess.check_output` argv, no shell).
- Handlers in `utils/`: add/edit/delete user, search, server info, settings, webpanel URL, backup download, system resource monitor (`cpu.py:20-50`), version monitoring (`check_version.py`), automatic backup sending (`backup.py:17-84`). `common.py` builds the reply keyboard; `tbot.py` starts monitoring and version threads, then `bot.polling(none_stop=True)`.
- Admin authorisation is solely the numeric Telegram user-ID list; bot token and admin IDs are stored plaintext in `.env` (file permissions set by root process; no evidence of `chmod 600`).

### 2.12 Sing-box feature

Routes `/api/v1/config/singbox/start|stop` exist (`config/singbox.py`), `cli_api.Command.SHELL_SINGBOX = /etc/hysteria/core/scripts/singbox/singbox_shell.sh` (`cli_api.py:52`), CLI exposes `singbox` (`cli.py:567-...`), `menu.sh` references `hysteria-singbox.service`, and `wrapper_uri.py`/subscriptions mention `-s/--singbox`. **No `core/scripts/singbox/` directory or sing-box shell script exists in the tracked tree** (only `normalsub/singbox.json` template and the router/schema). Starting/stopping the service will fail with "script not found" unless created by an external/older release. Status: **Broken or deprecated** in this HEAD. No sing-box server is installed by any script.

### 2.13 Docker, tests, multi-protocol, webhooks

- Docker: none (no Dockerfile/compose in the 159 files). Status: **Not found**.
- Tests: none (no test files; CI only builds/releases). Status: **Not found**.
- Webhooks / outgoing integrations: none exposed in code. Status: **Not found**.
- Multi-protocol: only Hysteria 2 is actually served. "Extra configs" are arbitrary URIs stored for subscription output only; Sing-box server missing; WARP is an outbound toggle for Hysteria. Status **Partially implemented** (URI passthrough only).

## 3. Feature status summary

| Capability | Status | Primary evidence | Notes / limits |
|---|---|---|---|
| Hysteria 2 server install/config | Fully implemented | `core/scripts/hysteria2/install.sh:9-118`, `config.json` | JSON config, self-signed EC cert (`insecure:true`), Salamander obfs, HTTP auth, stats API; installer fetches unpinned remote scripts/binaries. |
| User management (CRUD, bulk, renew-by-edit, note) | Fully implemented | `add_user.py`, `edit_user.py`, `bulk_users.py`, `remove_user.py`, `reset_user.py`, `api/v1/user.py` | Usernames lowercase `[a-zA-Z0-9_]+`; passwords plaintext; no per-user admin UI roles. |
| Hysteria HTTP auth callback | Fully implemented | `core/scripts/auth/user_auth.go:51-111` | Blocked/expiry/quota/unlimited checks; 5 s sleep on wrong password; runs as root; Mongo no auth. |
| Traffic accounting via stats API | Fully implemented | `core/traffic.py:57-178`; `scheduler.py:63-93` | 1-min polling; up to 1 min loss/overrun; no per-node aggregation for external nodes except unauthenticated `nodestraffic` endpoint. |
| Online status | Partially implemented | `traffic.py:78-88, 114-136` | Based on `/online` connection list at poll time; can flap between polls. |
| Expiry / quota enforcement | Fully implemented | `user_auth.go:96-107`; `traffic.py:140-178` | Blocks + kicks online users within ~1 min; unlimited exempt at auth. |
| Subscription endpoint (URI list, sing-box JSON, HTML/QR) | Fully implemented | `normalsub/normalsub.py` (681 lines), `normalsub.sh` | Token = Hysteria password; blocked-only check in handler; in-memory rate limiter; sing-box template `insecure:true`. |
| Client URI / QR generation | Fully implemented | `wrapper_uri.py:36-130`; `show_user_uri.py`; `users.js:390-404` | `hy2://`, query not URL-encoded; pin/insecure handling inconsistent between URI/sing-box. |
| External nodes (static URI entries) | Partially implemented | `nodes/node.py`; `config/ip.py:68-124`; `wrapper_uri.py:97-122` | No remote provisioning, health, or traffic collection. |
| Node traffic ingestion (`/nodestraffic`) | Partially implemented | `config/ip.py:126-161` | Blindly trusts payload; same API token as admin; no agent shipped. |
| Web panel auth/session | Partially implemented | `middleware/auth.py`; `session/session.py`; `login/login.py` | Single admin, SHA-256 unsalted `.env` hash, no rate limit/2FA/roles; cookie missing flags; in-memory sessions; no CSRF protection. |
| REST API + OpenAPI docs | Fully implemented | `api/v1/*` (64 routes); `openapi/openapi.py` | Shared static `Authorization: <API_TOKEN>`; scripts executed via argv (`shell=False`). |
| Panel UI (Jinja2 + JS, QR) | Fully implemented | `templates/*.html`, `assets/js/*.js` | Server-rendered shells, fetch API; QR modal via `QRCodeStyling`. |
| Obfs toggle (Salamander) | Fully implemented | `hysteria2/manage_obfs.py` | Rewrites `config.json`, restarts; password shown by URI only. |
| Masquerade (string 502) | Fully implemented | `hysteria2/masquerade.py:22-55` | Refused when obfs present; proxy-type masquerade absent in Blitz. |
| Port / SNI change | Fully implemented | `change_port.py`; `change_sni.py` | Restarts Hysteria; no firewall/port-hopping update. |
| Port hopping | Not found (in Blitz HEAD) | no `port_hopping` script in Blitz; present only in derivative ANY | Blitz has no `mport` logic in `wrapper_uri.py`. |
| IP limiter (multi-IP block via iptables) | Partially implemented | `hysteria2/limit.sh` (310 lines) | Fragile journal parsing, root iptables DROP for all services, string-built `mongosh` commands. |
| Backup / restore | Fully implemented | `backup.py`; `restore.py`; `api/v1/config/hysteria.py:131-206` | Unencrypted archives with CA key + plaintext DB; allowlist extraction + traversal check; `shell=True` command with temp path. |
| Update / version check | Fully implemented | `hysteria2/update.py`; `version.py`; `api/v1/server.py` | Runs remote install script unpinned; no rollback of Hysteria binary. |
| WARP outbound integration | Fully implemented | `warp/*`; `api/v1/config/warp.py` | Installs wgcf/WARP, rewrites outbounds/ACL; root-level. |
| TCP Brutal | Fully implemented | `tcp-brutal/install.py`; `api/v1/config/misc.py` | Installs congestion control; affects Hysteria config. |
| Geo data update (IR/CN/RU) | Fully implemented | `hysteria2/update_geo.py`; `api/v1/config/misc.py` | Remote download, no checksum. |
| Extra protocol URIs in subscriptions | Partially implemented | `hysteria2/extra_config.py`; `normalsub.py:365-...` | Only appended URIs; no server-side protocol. |
| Sing-box server / service | Broken or deprecated | `cli_api.py:52`; `config/singbox.py`; no `core/scripts/singbox/` | Referenced script/service absent from tree. |
| Decoy site behind Caddy | Fully implemented | `webpanel_shell.sh:70-134`; `api/v1/config/hysteria.py:398-446` | Static file server on unmatched paths / port 443; uses Caddy. |
| Telegram admin bot | Fully implemented | `telegrambot/runbot.py`, `tbot.py`, `utils/*` | Admin-only by numeric ID; token plain in `.env`; sends backups to Telegram. |
| Scheduled jobs | Fully implemented | `scheduler.py:86-93` | 1-min traffic/kick, 6-hour backup; `shell=True` commands; single lock shared by jobs (backup may skip if traffic running). |
| Webhooks / outgoing API | Not found | — | None. |
| Multi-server / remote node agents | Not found | — | Static nodes only. |
| Docker | Not found | — | No Dockerfile/compose. |
| Tests / CI | Not found (CI build only) | `.github/workflows/release.yml` | No unit/integration tests. |
| Multi-admin / RBAC | Not found | single env admin in `webpanel_shell.sh:54-63` | — |

## 4. Security findings (source-backed)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| BLZ-01 | High | Admin password stored as **unsalted SHA-256** hex in `.env`; login comparison uses plain `==` on hashes (no constant-time); single shared credential; no rate limit/lockout. | `webpanel_shell.sh:46, 54-62`; `routers/login/login.py:27-28` |
| BLZ-02 | High | Session cookie set without `HttpOnly`, `Secure`, `SameSite`; no CSRF protection and several mutating operations exposed as `GET`; sessions in-memory only. A leaked/XSS-accessible cookie or cross-site request can drive the whole panel. | `login.py:36`; `middleware/auth.py:24-65`; routes using `@router.get('/set-port/...')`, `/enable-obfs`, `/backup`, `/{username}/reset` |
| BLZ-03 | High | Panel and normalsub and Telegram bot systemd services all run as **root**; FastAPI/Hypercorn binds loopback, but any RCE in the panel/API (or command-injection bug) is root. | `webpanel_shell.sh:145-148`; `normalsub.sh:100-105`; `runbot.py:24-31`; `scheduler.sh:51` |
| BLZ-04 | High | Shared static `API_TOKEN` in plain header (`Authorization: <token>`) with plain `==` compare, full admin scope, and no per-client rate limiting; same token is reused for unauthenticated-by-signature `/nodestraffic` ingestion. | `middleware/auth.py:31-40`; `webpanel_shell.sh:51-59`; `config/ip.py:126-161` |
| BLZ-05 | Medium/High | Hysteria user passwords stored **plaintext** in MongoDB and passed as command-line arguments to `add_user.py`/`edit_user.py` (visible via `ps`), then embedded in subscription URLs/QRs; subscription token = password (no revocation other than changing password). | `add_user.py:43-51`; `cli_api.py:307-328, 349-393`; `normalsub.py:202-206`; `wrapper_uri.py:39` |
| BLZ-06 | Medium | Hysteria auth server sleeps 5 s per bad password inside the HTTP handler; each external auth attempt spawns/occupies a goroutine + DB query; potential resource exhaustion against the auth callback via Hysteria; server has no request limits; runs as root. | `user_auth.go:84-88`; `scheduler.sh:44-61` |
| BLZ-07 | Medium | IP limiter builds `mongosh --eval` JS by raw string interpolation of journal-derived username/IP; `iptables` `DROP` on dynamic client IPs blocks the source IP for **all** services; only IPv4-style `addr` parsing; state in `/tmp` lost on reboot; relies on Hysteria journal line format. | `limit.sh:28-56, 58-71, 83-106, 158-191, 298-302` |
| BLZ-08 | Medium | Unencrypted backups (zip + Telegram delivery) contain CA private key (`ca.key`), stats/obfs secrets and full DB dump (plaintext user passwords); no retention/cleanup; restore does `mongorestore --drop` with `shell=True`. | `backup.py:16-52`; `telegrambot/utils/backup.py:17-84`; `restore.py:16-24, 84`; `hysteria.py:131-206` |
| BLZ-09 | Medium | Installer/updater execute remote scripts/binaries without checksum or signature: `get.hy2.sh`, GitHub release zip, geo data, `update.py` `bash -c "$(curl ...)"`. Supply-chain compromise yields root. | `hysteria2/install.sh:13, 20-22`; `install.sh:195-216`; `hysteria2/update.py:32-40`; `update_geo.py` |
| BLZ-10 | Medium | `normalsub` trusts `X-Forwarded-For` first value for rate limiting (only safe if Caddy overwrites it; direct access to 127.0.0.1:28261 bypasses nothing but any local process can hit), rate limiter memory never evicted; subscription handler does not itself check expiry/quota (relies on poller); `sing-box` config hardcodes `insecure: true` and ignores `pinSHA256`. | `normalsub.py:44-59, 500-507, 540-541, 287-330`; `normalsub.sh:76-82` |
| BLZ-11 | Low/Medium | Hysteria config template keeps `tls.insecure: true`; URI generator emits `hy2://` with raw unencoded query values, includes `pinSHA256` but omits `insecure=1` when insecure (client-dependent verification); sing-box template disables verification. Self-signed CA valid 36,500 days. | `config.json:3-8`; `wrapper_uri.py:36-46, 68-77`; `hysteria2/install.sh:17-19`; `normalsub.py:320` |
| BLZ-12 | Low | MongoDB installed with no authentication and bound default localhost; anything with local shell can read/write users/traffic (and the panel scripts do so without credentials). | `core/scripts/db/database.py:1-10`; `user_auth.go:19-24`; `install.sh:90+` |
| BLZ-13 | Low | Raw Hysteria config write endpoint accepts arbitrary JSON with no validation before restart; can break service or add arbitrary ACL/outbounds (admin-only). | `config/hysteria.py:327-346`; `cli_api.py:281-285` |
| BLZ-14 | Low | Telegram bot token/admin IDs stored plaintext in `.env`; bot runs as root and executes `cli.py` commands; admin list is the only authorization. | `telegrambot/runbot.py:13-17, 20-31`; `telegrambot/utils/command.py:11-26` |
| BLZ-15 | Low | Sing-box API routes reference a non-existent script (`core/scripts/singbox/singbox_shell.sh`) → broken feature / error noise. | `cli_api.py:52`; `config/singbox.py` |

Positive security notes: the Go auth service uses `crypto/subtle.ConstantTimeCompare`; CLI script execution uses argv lists with `shell=False` (`cli_api.py:104`); restore has archive allowlisting + realpath traversal check (`restore.py:30-45`); Jinja2 templates are autoescaped by default; `X-Robots-Tag: noindex` and Caddy path hiding reduce discovery.

## 5. Quality and maintainability

- Strengths: clear separation of CLI → `cli_api` → per-task scripts; typed FastAPI schemas and exception handler; consistent naming; `run_cmd` typed errors; working installer/upgrade/migration path; README/FA docs and issue templates; release automation; real user/traffic/subscription flows.
- Weaknesses:
  - Heavy process-spawn architecture: every API/UI read/write launches a Python process and opens a new Mongo connection (`cli.py show-user-uri`, `list_users.py`, `get_user.py`), slow under load and hard to test.
  - Three separate auth services/legacy duplicates (`auth_server.py` unused; `hysteria2_api.py` duplicated imports), `hysteria2/init_paths.py` and `nodes/init_paths.py` duplicates.
  - Massive inline Bash scripts (webpanel 605 lines, normalsub 360 lines, limit 310 lines, menu 1,231 lines) with `sed`-based `.env` rewriting, unquoted expansions in places, and no shellcheck/test harness.
  - No tests, no lint/type CI; release workflow builds Go binary but doesn't run tests; `requirements.txt` pins very recent versions (e.g., FastAPI 0.128, hypercorn 0.18) with no lock file/hash.
  - Hard-coded absolute paths (`/etc/hysteria/...`, `python3` from system or venv inconsistently) and runtime state in module-level globals; no config schema; direct `config.json` rewrite without atomic temp-file+rename in some scripts (e.g., `change_port.py` writes directly).
  - Several dead/broken references (sing-box script, `deploy.py` mentioned in ANY README only, Blitz `show_user_uri.py -s` service check).
  - Archived upstream (no further fixes; any inherited security flaws are unpatched).
- Code size: 159 files; core Python roughly: `cli_api.py` 901, `normalsub.py` 681, `cli.py` ~600, `webpanel` routers ~1,500+, templates/JS ~3,000; Bash ~2,000+.

## 6. Reusability assessment (for a new platform)

| Component | Reusability | Why |
|---|---|---|
| Hysteria JSON config template + installer steps (jq patching, cert gen, stats/auth wiring) | High (as reference) | Concrete working parameter set; must add validation, atomic writes, pinned downloads, real TLS. GPL-3.0: any copied code must keep GPL-3.0 licensing. |
| Go auth callback design | High (as reference) | Simple HTTP callback with quota/expiry checks; replicate logic with hashed passwords, no sleep-in-handler DoS, no localhost trust assumptions. |
| Traffic poller model (`/traffic?clear=1` + `/online` + Mongo deltas + kick) | High | Small and readable; needs crash-safe counters/idempotency and per-node support. |
| Subscription service behavior (UA negotiation, userinfo headers, QR page) | Medium | Useful protocol details (v2rayN pin conversion, HAPP/sing-box links); rewrite with separate revocable tokens, server-side expiry/quota checks, validation, URL encoding. |
| `extra_config` URI list, `nodes.json` external URIs | Medium | Simple data model; merge into a proper node/subscription model. |
| Telegram bot command set | Medium | Good UX baseline; needs async bot library, encrypted token storage, audit logging, no direct root CLI exec. |
| IP limiter (`limit.sh`) | Low (concept only) | Journal scraping + root iptables DROP is unsafe/fragile; replace with per-user session accounting from Hysteria `/online` (includes addr) and connection-level enforcement. |
| Web panel auth/session/API | Low (concept only) | Single admin, unsalted SHA-256, no CSRF/2FA/roles; use a real identity/session design. |
| Backup/restore | Medium (format idea) | Zip + mongodump format and allowlist restore are reusable conceptually; add encryption, retention, checksum, pre-restore validation, and service rollback. |
| Deployment scripts | Low/Medium | Interactive Bash with unpinned downloads; reuse systemd layout ideas (unit names, ports) only. |

## 7. Recommended approach for our platform

1. Keep Hysteria 2 as the official binary and adopt Blitz's proven config shape (JSON, Salamander, HTTP auth callback, `trafficStats`, ACL) **but** regenerate config from a validated schema with atomic writes, HTTPS or strongly authenticated auth callback, real CA/ACME TLS, and explicit configuration versioning.
2. Replace the Go auth service's sleep-based timing defence with constant-time checks on **hashed** secrets, external rate limiting at the proxy/core, and non-blocking audit logging. Use a dedicated DB user with auth enabled, least-privilege.
3. Re-implement accounting as a worker that fetches `/traffic?clear=1` frequently (or streams Hysteria's stats API) and stores idempotent deltas with timestamps (to handle crashes/restarts), plus per-node collection from agents authenticated with per-node keys and signed/sequence-numbered payloads; enforce quota/expiry at both auth and subscription edges.
4. Design identity/authorization properly: hashed admin passwords (argon2/bcrypt), multi-admin/RBAC, TOTP/WebAuthn 2FA, server-side session store, strict cookie flags, CSRF tokens or same-site JSON-only APIs with double-submit, rate-limited login, audit log.
5. Subscription tokens should be independent, revocable, per-user/per-device; serve expiry/quota-aware responses; URL-encode all query values; generate consistent TLS settings (no hard-coded `insecure`); sign/validate all external node traffic ingest.
6. Treat IP limits at the proxy/session layer (using `/online` connection addresses) instead of journal scraping and host-wide iptables drops; never execute strings built from logs.
7. Backups: encrypt archives, exclude or re-wrap CA private keys, retain N copies, verify restore in a sandboxed staging step, avoid `shell=True`.
8. Build Telegram/automation on top of an internal service API (not root CLI subprocesses), store secrets encrypted, and enforce admin allowlists server-side.
9. Licensing: Blitz is GPL-3.0. Any direct code reuse requires GPL-3.0-compatible distribution; patterns and protocol behaviour can be re-implemented cleanly.

## 8. Open questions / analysis limits

- Some webpanel JS behavior (bulk operations, settings toggles) was inspected at grep level rather than line-by-line; all endpoints backing them were inspected in Python routers.
- Exact upstream LaTeX-style claim "sing-box server missing" confirmed by tracked-file list (no `core/scripts/singbox/` directory), but the release zip produced by CI might include files from an older branch? CI zips the repo tree at the tag (`.github/workflows/release.yml`), so the missing script is real for `2.5.3`.
- Behaviour against Hysteria's `hy2://` URI semantics when `tls.insecure:true` and `pinSHA256` present was inferred from client conventions; it was not executed.
- `change_sni.py` details were only partially read; it updates `.configs.env` SNI and may regenerate the self-signed cert (needs follow-up if SNI regeneration is adopted).
