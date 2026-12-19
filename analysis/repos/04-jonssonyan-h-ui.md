# Technical Report #4 — `jonssonyan/h-ui`

- Repository: `https://github.com/jonssonyan/h-ui`, HEAD `main` inspected read-only from `repositories/jonssonyan-h-ui`.
- Licence: GPL-3.0 (`LICENSE`). Stack: Go 1.x backend (Gin + GORM + SQLite via `glebarez/sqlite`), embedded Vue 3 + TypeScript + Element Plus frontend (`frontend/`), shell installer (`install.sh`), Dockerfile, systemd unit (`h-ui.service`).
- Version constant: `v0.0.26` (`model/constant/system.go:19`).
- Nature: single-server Hysteria 2 panel. It **manages one local `hysteria` binary process** with config stored as YAML text in SQLite; it does not orchestrate remote nodes.

## 1. Architecture

| Layer | Path | Notes |
|---|---|---|
| Entry / CLI | `main.go`, `cmd/cmd.go`, `cmd/server.go`, `cmd/reset.go`, `cmd/version.go` | `runServer(port)` (`cmd/server.go:17-62`) runs init sequence: `InitForward` → `initFile` → `dao.InitSql` → `middleware.InitCron` → `service.InitHysteria2` → `InitTableAndChain` → `InitPortHopping` → `InitTelegramBot` → Gin router → `StartServer`. |
| Routing | `router/router.go:10-41`, `router/*.go` | Global middleware: `FilterHandler`, `LogHandler`, `RateLimiterHandler`; unauthenticated group `/hui` holds `/auth` login, `/hysteria2/auth` (Hysteria HTTP auth callback), and `GET /hui/:conPass` subscription. All other `/hui/*` require `JWTHandler` + `AdminHandler` (`router/router.go:27-39`). |
| Middleware | `middleware/jwt.go`, `middleware/admin.go`, `middleware/rate_limiter.go`, `middleware/cron.go`, `middleware/log.go`, `middleware/filter.go` | JWT HS256 (`service/jwt.go`), admin role check (`admin.go:15-27`), global tollbooth limiter 5 req/s (`rate_limiter.go:13-26`), cron every 30s. |
| Controllers/services/DAO | `controller/*.go`, `service/*.go`, `dao/*.go` | Account, config, hysteria2, log, monitor. |
| Proxy layer | `proxy/process.go`, `proxy/hysteria2.go`, `proxy/hysteria2_api.go` | Starts/stops local `bin/hysteria-<os>-<arch>` process; HTTP client for core `trafficStats` API (`/traffic`, `/kick`, `/online`). |
| Model | `model/bo`, `model/dto`, `model/entity`, `model/vo`, `model/constant` | GORM entities `Account`, `Config`; `bo.Hysteria2ServerConfig` mirrors core YAML. |
| Storage | SQLite `data/h_ui.db` (or `$HUI_DATA/data/h_ui.db`, `dao/sqlite.go:139-160`) | Tables `account`, `config`; schema embedded as raw SQL string in `dao/sqlite.go:22-135` (also `docs/sql/h_ui_db.sql`). No migration framework; idempotent `ALTER TABLE ... ADD COLUMN` with duplicate-column error swallowed (`dao/sqlite.go:181-196`). |
| Frontend | `frontend/src/**` | Vue 3 admin SPA (accounts, config, hysteria config, logs, monitor, Telegram settings); embedded via `frontend/embed.go`. API calls in `frontend/src/api/*`. |
| Deployment | `install.sh`, `Dockerfile`, `docker-compose.yml`, `h-ui.service` | Installs binary/systemd or Docker; requires `nftables`/`iptables` for port hopping, `NET_ADMIN` + host network for container. |

## 2. Core integration flow

1. Hysteria2 server config is stored as YAML in `config` row `HYSTERIA2_CONFIG` (`service/config.go:45-54`). On save/import the panel **forces** `auth.type: http`, `auth.http.url: http(s)://127.0.0.1:<panel-port><context>/hui/hysteria2/auth`, `auth.http.insecure: true`, and `trafficStats.secret = JWT_SECRET` (`controller/config.go:276-301`, `:389-415`; `service/config.go:74-105`).
2. `StartHysteria2` (`service/hysteria2.go:103-112`) marshals the YAML to `bin/hysteria2.yaml` and launches `bin/hysteria-<os>-<arch> -c bin/hysteria2.yaml server` (`proxy/hysteria2.go:32-40`). Stop removes the config file (`proxy/hysteria2.go:43-49`).
3. Hysteria core calls the panel HTTP auth endpoint with `{addr, auth, tx}`; `controller.Hysteria2Auth` (`controller/hysteria2.go:20-42`) → `service.Hysteria2Auth(conPass)` (`service/hysteria2_api.go:17-40`) looks up the account by `con_pass = auth`, enabled, under quota, not expired (`now > kick_util_time`), and enforces device count using `/online` map (`onlineUsers[username] >= deviceNo` → reject). Success returns `username` as auth id and updates `con_at`.
4. A 30s cron (`middleware/cron.go:15-34`, `service/cron.go:19-85`) calls `saveAccountTraffic` (GET `/traffic?clear=1` with `Authorization: JWT_SECRET`, multiplies Rx/Tx by `HYSTERIA2_TRAFFIC_TIME`, updates `download`/`upload` via `dao.UpdateAccountTraffic`) and `kickAccount` (GET `/online`, selects expired/over-quota/deleted/kicked users, POST `/kick` with username list).
5. Subscription (`GET /hui/:conPass`, `controller/hysteria2.go:167-214`): user-agent sniffed into Shadowrocket / Clash / V2rayN / NekoBox (default Clash); returns Clash YAML (with `subscription-userinfo` header and optional `CLASH_EXTENSION` appended), Shadowrocket YAML, base64 `hysteria2://` URI for V2rayN. No authentication beyond knowledge of `conPass`.

## 3. Capability matrix

| Capability | Status | Evidence | Details |
|---|---|---|---|
| Admin login + JWT | Fully implemented | `controller/account.go:21-44`; `service/jwt.go:21-54`; `middleware/jwt.go:10-36` | JWT HS256, 24h expiry (`service/jwt.go:15`), secret `JWT_SECRET` random hex(randomblob(10)) (~80 bits) in SQLite. Password hashed SHA-224 unsalted (`util/encrypt.go:8-17`). |
| Admin/user roles | Partially implemented | `middleware/admin.go:15-27`; `service/account.go:19-30` | Login query requires `role='admin'`; all panel APIs require `"admin"` in token roles. Non-admin accounts cannot log in or use panel; they exist only as proxy users. |
| Default admin account | Fully implemented (insecure default) | `dao/sqlite.go:50-51`, `docs/sql/h_ui_db.sql:28-30`; hash verified = SHA-224("sysadmin"); `controller/account.go:324-338` | Inserts `sysadmin` / `sysadmin` with fixed `con_pass` `sysadmin.sysadmin`; `verifyDefaultPass` endpoint only reports whether default password is still in use; there is no forced password change. |
| Proxy user CRUD | Fully implemented | `controller/account.go:91-214`; `dao/account.go`; `router/account.go` | Fields: username, panel pass, `conPass` (used as Hysteria password), quota (-1 unlimited), expiry (ms epoch), device limit, enabled/deleted, remark; reset traffic, release kick. |
| Concurrent device limit | Partially implemented (racy) | `service/hysteria2_api.go:17-40`; `controller/hysteria2.go:20-42` | Check-then-allow based on `/online` map count before returning success; multiple simultaneous handshakes for the same user can pass before core updates online count (no atomic reservation). Also counts QUIC connections per username as reported by core. |
| Quota/expiry enforcement at auth | Fully implemented | `service/hysteria2_api.go:23-30`; `service/cron.go:104-134` | SQL predicate `(quota < 0 or quota > download + upload) and now < expire_time and now > kick_util_time`. Kick cron actively disconnects online offenders via `/kick`. |
| Traffic accounting | Fully implemented (lossy) | `service/cron.go:51-102`; `proxy/hysteria2_api.go:26-74` | Polls core in-memory `/traffic?clear=1` every 30s; crash/restart between polls loses counters; unit scale factor `HYSTERIA2_TRAFFIC_TIME` (default 1) is a manual multiplier. |
| Kick users | Fully implemented | `service/hysteria2_api.go:42-74`; `service/hysteria2_api.go:76-99`; `service/cron.go:104-134` | Sets `kick_util_time` (cooldown) then POST `/kick` with usernames; uses core's `KickMap` mechanism. |
| Hysteria2 config editor (full YAML model) | Fully implemented | `model/bo/hysteria2.go:3-226`; `controller/config.go:167-214` | Mirrors core `serverConfig`: listen, obfs (salamander + gecko), tls (cert/key/sniGuard), acme (HTTP/TLS/DNS + legacy), ech, quic, bandwidth, ignoreClientBandwidth, speedTest, congestion, disableUDP, udpIdleTimeout, auth (forced http), resolver, sniff, acl (legacy file/inline + geoip/geosite), outbounds, trafficStats, masquerade. Omits newer core fields: `realm`, `tls.clientCA`, `acl.rules/rulesFile` (expr ACL), `outbounds` chaining fields? (has direct/socks5/http entries). |
| Config import/export | Fully implemented | `controller/config.go:215-440` | Export YAML/JSON (forces auth and trafficStats secret); import re-applies forced auth + secret and restarts Hysteria if running. |
| Start/stop/restart/version switch | Fully implemented | `service/hysteria2.go:13-122`; `controller/hysteria2.go:44-84`; `util/hysteria2.go:15-72` | Auto-downloads `HyNetworks/hysteria` release asset on first init if missing; `save` restarts process; version switch removes binary, downloads selected release (>= v2.4.4, `ListRelease`). No checksum/signature verification. |
| Port hopping (server listen ranges) | Fully implemented (Linux-only) | `service/forward.go:1-268`; `controller/config.go:60-82`, `:109-115`; `install.sh:230-243` | Panel config key `HYSTERIA2_CONFIG_PORT_HOPPING` stores ranges; creates nft table `hui_porthopping` chain or iptables/ip6tables REDIRECT rules with comment `hui_hysteria_porthopping`, using first `en*`/`eth*` interface. Not using core's built-in firewall redirect (`listen` port union); panel keeps Hysteria listen on single port and redirects. Uses `util.ExecShell` (shell string) with config values validated by regex at `controller/config.go:60-82` (ranges only). |
| Subscription output (Clash/Shadowrocket/V2rayN) | Fully implemented (NekoBox path incomplete) | `controller/hysteria2.go:167-214`; `service/hysteria2_api.go:101-260` | Clash YAML + `subscription-userinfo` header; Shadowrocket YAML/URI fields (`obfs`, `mport`, `peer`, `downmbps`); V2rayN base64 `hysteria2://` URI incl. ECH config list (`util.ReadEchConfigList`), SNI from ACME domain, remark. NekoBox detected (`controller/hysteria2.go:185-186`) but no branch in service → empty response (bug). |
| Subscription URL + QR | Fully implemented | `controller/hysteria2.go:121-165`; `service/hysteria2_api.go:76-99` | Builds `scheme://host<context>/hui/<urlencoded conPass>` and QR PNG (go-qrcode). |
| Config URI + QR | Fully implemented | `service/hysteria2_api.go:175-240`; `controller/hysteria2.go:86-119` | `hysteria2://<conPass>@host:port?...`; includes obfs/salamander, sni/peer, insecure=0, ech, downmbps, mport, remark. |
| Telegram bot | Partially implemented | `service/telegram.go:44-330`; `controller/account.go:37-40` | Commands `/status`, `/restart`, `/chatid` (only when chat ID unset), login notification with templated text; optional custom DNS (`TELEGRAM_DNS_SERVERS`). No user management via bot. Note: restart command calls `StopServer()` and sends `done <- true` on unbuffered channel, which can block; panel process exits to be restarted by systemd/docker. |
| Scheduled traffic reset | Fully implemented | `middleware/cron.go:26-33`; `service/cron.go:37-54` | Cron expression from config `RESET_TRAFFIC_CRON` resets download/upload for all users. |
| System/hysteria monitoring | Fully implemented | `controller/monitor.go`; `service/monitor.go:13-64`; `util/linux.go` | CPU/mem/disk %, online users/devices, running state, hysteria version via `<bin> version`. Linux-only metrics (`util/linux.go`). |
| Log viewer/export | Fully implemented | `controller/log.go:15-116`; `middleware/log.go` | Reads `logs/h-ui.log` (JSON lines) and `logs/hysteria2.log` (JSON structured core logs) from tail; export endpoint. No rotation inside panel. |
| Backup/restore accounts | Fully implemented | `controller/account.go:257-322`; `service/account.go:82-117` | JSON export of all accounts (including password hashes and `con_pass`!) and import upsert (2 MB limit). |
| Cert upload | Partially implemented | `controller/config.go:456-514` | Accepts `.crt`/`.key`, but deletes **all** existing `.crt` or `.key` files in `bin/` before saving; filename based on client name (`filepath.Base`); no validation/atomic pairing. |
| TLS for panel | Fully implemented | `service/server.go:24-30`; `service/config.go:165-190`; `controller/config.go:44-58` | Optional panel HTTPS via `H_UI_CRT_PATH`/`H_UI_KEY_PATH`; then auth callback uses https with `insecure=true`. |
| Multi-node / remote server management | Not found | — | Single local process only; no SSH, no node agents, no node table. |
| Database schema/migrations | Partially implemented | `dao/sqlite.go:22-135`, `:171-197` | Two tables only; raw SQL with `ALTER TABLE` per startup; duplicate-column errors ignored by string match. No versioned migrations. |
| Docker / systemd install | Fully implemented | `Dockerfile`; `docker-compose.yml`; `h-ui.service`; `install.sh:358-449` | Docker image alpine + nftables, host network + NET_ADMIN; systemd unit runs `/usr/local/h-ui/h-ui`; installer supports install/upgrade/uninstall and Docker/systemd modes + SSH local port forward helper (`install.sh:451-457`). Downloads binary via curl without checksum. |
| Firewall management | Partially implemented | `service/forward.go`; `install.sh:230-243` | Only manages its own port-hopping NAT rules; does not open Hysteria port itself. |
| Webhooks/API keys | Not found | — | No API keys, no outbound webhooks. |
| Backup/restore of full DB | Not found | — | Only account JSON and config export/import; no SQLite backup endpoint. |
| Multi-protocol support | Not found | — | Hysteria 2 only. |

## 4. Security findings (initial)

1. **Default admin credentials.** `dao/sqlite.go:50-51` seeds `sysadmin` with SHA-224("sysadmin") and `con_pass` `sysadmin.sysadmin`. Any unauthenticated visitor knows the proxy password until changed; the panel only exposes a boolean check `verifyDefaultPass`.
2. **Unsalted SHA-224 password hashing** (`util/encrypt.go:8-17`) for panel passwords; fast hash, offline-crackable from exported account JSON (`controller/account.go:285-322` exports `pass` and `con_pass`).
3. **JWT secret strength** `hex(randomblob(10))` = 80 bits (`dao/sqlite.go:54`), stored plaintext in SQLite and reused as Hysteria `trafficStats.secret`; also sent to core in plaintext over loopback HTTP.
4. **JWT parsing** (`service/jwt.go:37-54`) does not restrict signing method explicitly (`jwt.ParseWithClaims` with key func; library v3 rejects `none` but algorithm confusion protections should be verified/pinned to HS256). No token revocation; deleted/disabled check via token claims only (`middleware/jwt.go:30-34`) — claims snapshot is from login time, so a user disabled after login keeps access until token expiry unless re-login; and `GetToken` can panic on malformed header (`strings.SplitN(...)[1]` at `service/jwt.go:59-64` if missing space — guarded partially by middleware format check; `AdminHandler` re-parses token from header without checking).
5. **Global rate limiter only 5 req/s per IP for all routes** including login (`middleware/rate_limiter.go`); no account lockout.
6. **Subscription endpoint is unauthenticated** (`GET /hui/:conPass`), keyed by `username.secret`; leaks full server address/port/obfs/SNI/ECH and credentials to anyone knowing/guessing conPass; no expiry/disabled check in `Hysteria2Subscribe` (it loads account only by `con_pass` without deleted/quota/expiry filter, `service/hysteria2_api.go:118-123`) — disabled or expired users can still fetch configs.
7. **Forced `auth.http.insecure: true`** (`service/config.go:90`, `controller/config.go:286`) even when panel HTTPS is configured (loopback), and **shell-based firewall commands** (`service/forward.go` uses `ExecShell` with string concatenation for nft delete and iptables remove; inputs are validated port regex/config-sourced but interface name comes from system). `install.sh` writes nft/iptables deletes from greps.
8. **Binary supply chain**: auto-downloads Hysteria binary from GitHub releases at startup without checksum verification (`util/hysteria2.go:15-72`); version switch same.
9. **No CSRF protection**; token stored by frontend (need check `frontend/src/utils/request.ts`; likely localStorage).
10. **Traffic accounting gaps**: in-memory stats polled with `clear=1` every 30s; process crash or rapid restart loses up to 30s of usage; `HYSTERIA2_TRAFFIC_TIME` multiplier can misbill; race in device limit.
11. **NekoBox subscription bug** returns empty config (`controller/hysteria2.go:185-186` vs `service/hysteria2_api.go:134-172`).
12. **Upload cert** deletes all `.crt`/`.key` in `bin/` and writes non-atomically (`controller/config.go:456-514`).

## 5. Quality / maintainability

- Clear layering (router/controller/service/dao/proxy), consistent validation tags (`controller/validator.go`), embedded frontend, single binary deployment.
- Tests: minimal (only `util/encrypt_test.go`); no service/controller tests. No CI beyond docker workflow (`.github/workflows/docker.yml`). Raw SQL string migration and swallowed errors reduce maintainability.
- Concurrency: process control guarded by mutex (`proxy/hysteria2.go`); cron has TryLock guards (`service/cron.go`); HTTP handlers share global process state.
- i18n frontend (en/ru/zh-cn in `frontend/src/lang/package/*`) and backend messages (English only).

## 6. Reusability / recommended approach

- Reusable ideas: simple HTTP-auth callback contract; `/traffic?clear=1` + `/kick` + `/online` polling; SQLite single-file deployment; embedded SPA; subscription user-agent negotiation; nft/iptables port hopping fallback; cron reset.
- Do **not** reuse code directly (GPL-3.0); reference only.
- For our platform: keep the local-process adapter model for single-node installs, but:
  - Replace SHA-224 with Argon2id/bcrypt and force credential change on first boot.
  - Use atomic per-user reservation for device limits (auth callback counter) rather than reading `/online`.
  - Persist traffic deltas durably (pull every few seconds or run a sidecar owning `LogTraffic` semantics); never rely on in-memory `clear=1` as billing source of truth.
  - Use core's native `listen` port union + `HYSTERIA_FIREWALL_BACKEND` instead of panel-managed iptables, or at least use argv-based command execution.
  - Include subscription authorization/expiry checks in subscription generation; add signature/checksum validation for downloaded binaries.
  - Support expr ACL, realm, clientCA, ECH fully.

## 7. Open questions

- Confirm core's `/online` semantics: does it count QUIC connections or unique auth IDs? (`extras/trafficlogger/http.go` `LogOnlineState` counters are incremented per connection event; exact semantics to confirm in core event logger usage.)
- Whether JWT v3 `ParseWithClaims` in this code validates `alg` against HS256 (check `golang-jwt/jwt` version in `go.mod`).
