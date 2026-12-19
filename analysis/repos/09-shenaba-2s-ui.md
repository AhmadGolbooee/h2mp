# Technical Report #9 - `shenaba/2s-ui`

Phase 2 source-code analysis. Inspected at default-branch `HEAD` (`f2fae22`, 2026-12-14, "chore: bump version to 2.1.3"; 559 commits; 788 tracked files). Static inspection only; no code executed.
Licence: **GPL-3.0** (`LICENSE:1-3`). README explicitly states "2S-UI began as a fork of s-ui" (`README.md:6`, upstream `alireza0/s-ui` credited at `README.md:475`), with the frontend rewritten and many features added. It retains the `s-ui` internal binary/service names (`config/name` = `s-ui`, `config/version` = `2.1.3`, module `github.com/shenaba/2s-ui`).

## 1. Architecture

| Layer | Technology | Evidence |
|---|---|---|
| Language / runtime | Go 1.27 (`go.mod` `go 1.27.5`), CGO_ENABLED=1, embedded sing-box v1.14.9 (with local patched protocol copies) | `go.mod`, `Dockerfile:7-47`, `core/protocol/hysteria2/inbound.go:1-25` |
| Web framework | Gin 1.12, gin-contrib/sessions, gin-contrib/gzip; chi/ws helpers (`coder/websocket`) | `api/apiHandler.go:1-40`, `api/wsHandler.go` |
| Database | SQLite via GORM (`gorm.io/driver/sqlite`), WAL, `_txlock=immediate`, `_busy_timeout=10000`, dir 0700; JSON blobs for protocol objects + GORM tables for users/clients/nodes/tokens/sessions/attempts | `database/db.go:38-90`, `database/json_storage.go`, `database/model/*.go`, `database/jsonsql/` |
| Data migrations | Versioned Go migrations (`cmd/migration/1_1` ... `2_1_1`) + schema migrations in `database/migration_*.go` | `cmd/migration/`, `database/` |
| Core engine | **Embedded sing-box** (no subprocess; `SUI_BIN_FOLDER` only used when migrating old DB layout, `README.md:465-469`); local forks of protocol inbounds to allow live user-table swaps and session kicking | `core/box.go`, `core/protocol/hysteria2/{inbound.go,users.go}`, `core/protocol/{tuic,trojan,vless,vmess,anytls,mieru,naive,hysteria}/*` |
| Protocols | In/out: VLESS, VMess, Trojan, Shadowsocks, Hysteria2 (+Hysteria legacy, port hopping outbound), TUIC, AnyTLS, Naive, Snell, ShadowTLS; in-only Cloudflared, Mieru; out-only Tor/SSH/Bridge; endpoints WireGuard/WARP/Tailscale/OpenConnect/OpenVPN | `core/protocol/*`, `service/clientConfig.go`, `README.md:50-73` |
| Panel UI | Rewritten Vue 3 (Vite) frontend embedded into binary (`web/html/` via `//go:embed`), 6 languages incl. RTL | `frontend/`, `web/`, `Dockerfile:1-5,40`, `README.md:20-48,75-77` |
| Subscriber UI | Separate build `frontend/subscriber` embedded under `sub/dashboard/`; served by `?format=page` | `Dockerfile:42`, `sub/subHandler.go:144-174`, `sub/dashboard.go` |
| Panel / subscription listeners | Two servers: panel default `:2095` at `/app/`, subscription `:2096` at `/sub/`; optional nginx reverse proxy vhost generation and ACME | `config/config.go`, `README.md:124-130,310-381`, `service/setting_webcert.go` |
| Multi-node | "Cluster" over v2 API with `Token` header; 5-second heartbeat probes, inbound adoption as read-only replicas, user push to `@cluster` clients, traffic folding | `service/node.go`, `service/nodeSync.go`, `service/sessions.go:66-175`, `api/apiV2Handler.go:148-206` |
| Notifications | Event bus + per-channel queues: Telegram, generic Webhook, SMTP email; scheduled reports (cron/@daily) with optional DB backup | `service/notify/{bus,event,webhook,telegram,smtp,notify,suppress}.go` |
| Telegram bot | Admin and bound-client roles via `service/tgbot/{auth,bot,actions,client}.go` | `service/tgbot/auth.go:12-81` |
| TLS / ACME | acme.sh managed by panel (hourly check, `--cron`), nginx vhost generation with `nginx -t` + rollback; manual cert registration with key/cert/domain validation; certificate providers registered once and referenced per inbound | `service/acme.go`, `service/setting_webcert.go`, `service/cert.go`, `cmd/` |
| Update | In-place upgrade: download release tarball + `SHA256SUMS`, verify hash, smoke-test binary, swap, restart (systemd/direct; Docker binary-swap path marked `S_UI_IN_DOCKER=1`) | `service/update.go:37,210-281,446-469,522`, `service/update_restart_linux.go`, `Dockerfile:52-56` |
| Backup | `cmd/backup.go`, `database/backup.go` with integrity tests; scheduled report can attach backup | `database/backup.go`, `database/backup_integrity_test.go` |
| Build / CI | Multi-stage `Dockerfile`, `Dockerfile.frontend-artifact`, workflows `ci.yml`, `docker.yml`, `release.yml` (publishes `SHA256SUMS`), `windows.yml`; `go test` suite with 221 `func Test...` cases | `.github/workflows/`, `service/*_test.go`, `api/*_test.go`, `sub/*_test.go`, `database/*_test.go`, `middleware/*_test.go`, `cmd/*_test.go` |

## 2. Execution flow

### 2.1 Startup and persistence
- `cmd/cmd.go` wires CLI (`s-ui`, `s-ui admin`, `s-ui backup`, `s-ui healthcheck`, `s-ui setting`, migrations); `main.go` builds the Gin engines for panel and sub servers.
- `database.OpenDB()` (`database/db.go:38-90`) opens SQLite with WAL and immediate transactions, chmods the DB dir `0700`; `initUser()` seeds **`admin`/`admin`** when the users table is empty (`database/db.go:22-35`). Password hashing is bcrypt (`service/user.go`, `util.CheckPassword`); `Login` compares bcrypt with timing considerations (`service/user.go:142-173`).
- `cmd/migration/*` upgrades older DB layouts on startup; individual migrations are tested (`cmd/migration/*_test.go`, `database/migration_*_test.go`).

### 2.2 Authentication, 2FA and login protection
- Login handler `ApiService.Login` (`api/apiService.go:391-481`):
  - reads `getRemoteIp(c)` (`api/utils.go:59-60`: `X-Forwarded-For` accepted only from trusted proxy peers, otherwise remote addr);
  - checks `LoginGuardService.BanRemaining(ip, username)` **before** bcrypt (`apiService.go:398-408`);
  - `UserService.Login(user, pass, code, ip)` returns `ErrTwoFaRequired` if password matches and TOTP not supplied → answered `{success:false, obj:{twoFa:true}}`, counted on separate prompt budget (`apiService.go:410-425`);
  - wrong credentials → `RecordFailure(ip, username)` then re-check ban; publishes `notify.LoginFailed` or `notify.LoginBanned` (`apiService.go:426-452`);
  - success → `RecordSuccess`, `notify.LoginSuccess`, `SetLoginUser(c, loginUser, sessionMaxAge)` (`apiService.go:454-480`).
- `service/loginguard.go` (388 lines): DB-backed `LoginAttempt` rows keyed by normalized IP and username; failure window/ban durations from settings; `BanRemaining(ip, username)`, `RecordPrompt` with larger prompt budget; tested (`service/loginguard_test.go`, `api/login_test.go:131`).
- Sessions (`api/session.go:1-183`): cookie session (gin-contrib/sessions, signed cookie) with:
  - `HttpOnly: true`, `SameSite: Lax`, `Secure` set dynamically via `requestIsHTTPS()` (direct TLS, or `X-Forwarded-Proto: https` only from loopback/private/link-local peer or named trusted proxies, `api/session.go:62-125`);
  - session stores `LOGIN_USER` + `LOGIN_CRED` = `service.CredentialFingerprint(userName)` (digest of current stored bcrypt hash + username, `service/user.go:55`); `GetLoginUser()` rejects sessions whose fingerprint no longer matches (`api/session.go:146-169`) - this retires every session on password or username change;
  - `ChangePass` (`apiService.go:483-507`) changes own credentials from session user (ignores form user id), drops all WebSocket clients (`service.DropAllClients()`), clears cookie;
  - `ClearSession()` sets `MaxAge: -1`.
- TOTP: `TwoFaSetup` generates secret + `otpauth://` URI (hostname included in account label) and stores nothing (`apiService.go:509-531`); `TwoFaEnable` verifies password + a code from the candidate secret before persisting (`apiService.go:533-543`, `service/user.go:244-306`); TOTP replay protected by high-water `two_fa_counter` (`ValidateTOTPAfter`, `service/user.go:173,298-305`); `TwoFaDisable` requires password (`service/user.go:324-340`); CLI `sui admin -disable-2fa` clears via `ClearFirstUserTwoFa` without password (documented shell-access recovery, `service/user.go:308-322`).
- Login-protection claims in `README.md:416-435` are backed by the code above and tests.
- `checkLogin` middleware (`api/utils.go:223`) answers 401 JSON for API calls and redirects for pages; `api/checkLogin_test.go:14-27` pins the non-leaky response. WebSocket handshake requires login (`api/wsHandler.go:18`).
- WS/API session binding: WebSocket checks login at handshake; credential change drops sockets (`apiService.go:493-496`).

### 2.3 CSRF / origin protection
- `middleware.SameOrigin` (`middleware/sameOrigin.go:17-120`): mounted on cookie-authenticated group only; allows GET/HEAD/OPTIONS; for mutating methods requires `Origin` or `Referer` hostname to match one of the panel's candidate hosts (Host header + configured panel domain), or `X-Requested-With: XMLHttpRequest` when neither header is present; port/scheme intentionally ignored (`sameOrigin.go:27-36`). API v2 (`Token` header) is exempt because cross-site pages cannot set it without CORS preflight (`sameOrigin.go:54-56`). Unit tests in `middleware/sameOrigin_test.go`.
- `middleware.DomainValidator` restricts Host headers where configured (`middleware/domainValidator.go`).

### 2.4 Client / inbound management and traffic accounting
- Data model: `database/model/*.go` - `User`, `Client` (subscription id, traffic limit/used, expiry, IP limit, tg_id binding, links), `Inbound`/`Outbound`/`Endpoint`/`Service` JSON blobs, `Tls`, `Node`, `Tokens`, `LoginAttempt`, `StatsTraffic`, `NodeTrafficCounter`, settings.
- Save pipeline `ApiService.Save` (`api/apiService.go:564+`): applies object changes, validates protocol JSON via model unmarshalling, sets `sync` fanout for node reconcile; v1 always, v2 only with `sync=true`; periodic reconcile safety net (`service/nodeSync.go:1069-1118`).
- Hysteria2 inbound: `core/protocol/hysteria2/inbound.go` is a **verbatim copy of sing-box v1.14.9 `protocol/hysteria2/inbound.go`** modified so the service is keyed by user name (`Service[string]`) instead of list position, and installs a per-user session registry (`inbound.go:1-25,63-70`); supports Salamander/Gecko obfs (`inbound.go:80-97`), file/proxy masquerade (`98-120`), realm, graceful QUIC close (`users.go:37-66`).
- Live user update: `Inbound.UpdateUsers` (`core/protocol/hysteria2/users.go:16-25`) swaps the service user table without restarting the listener and `CloseUsers(KeepSet(userList))` kicks removed users; `KickUser` (`users.go:68-72`) used by disconnect/quota enforcement. Same pattern exists for TUIC/Trojan/VLESS/VMess/AnyTLS/Mieru (`core/protocol/*/users.go`).
- Client limits: quota, expiry, IP limit, device/IP tracking with cluster merging (`service/clusterIPLimit.go`, `service/iplimit.go`, `service/client.go`, tests `clientReset*_test.go`, `clientScheduleMatrix_test.go`), stats per user/inbound/outbound (`service/stats.go`), live sessions tracking (`service/presence.go`, `service/sessions.go:30-58`), disconnect user locally and on nodes (`sessions.go:206-301`).
- Subscription generation: `sub/subHandler.go:66-123` picks format by `?format=clash|json|happ` or User-Agent (`sub/userAgent.go`), sets `Vary: User-Agent` + `Cache-Control: private` when UA-sniffed; falls back to plain links if an agent-selected build fails; sets `Subscription-Userinfo`, `Profile-Update-Interval`, `Profile-Title`, `Content-Disposition` (`subHandler.go:191-214`); custom headers filtered so they cannot override panel headers (`subHandler.go:191-203`); JSON/Clash builders `sub/jsonService.go`, `sub/clashService.go`, `sub/linkService.go`, `sub/jsonGroups.go`, `sub/clash_xhttp.go`; dashboard `?format=page` / `?format=info` (`subHandler.go:125-174`); disabled clients get no Profile headers and info endpoint withholds counters (`subHandler.go:146-173`, `subService.go:79-160`).
- External links, Mieru, Naive, SS UoT, XHTTP, ALPN etc. covered by dedicated tests (`sub/*_test.go`).
- Certificates/ACME: `service/acme.go` installs/runs acme.sh, hourly renewal task; web cert management `service/setting_webcert.go`; nginx proxy vhost write + `nginx -t` + rollback (`README.md:372-381`, `service/setting_webcert.go`).

### 2.5 Multi-node cluster
- Node model stores address, API token, cert pin, enabled flag (`database/model/model.go`, frontend `NodeDrawer.vue` certPin field).
- `service/node.go`: `buildNodeHTTPClient` with optional SHA-256 cert pin verifier (`node.go:116-174`), `probe()` (`node.go:229-285`) reports online / offline / core-stopped via node `apiv2`; 5-second refresh loop `RefreshAll` (`node.go:286-351`); `Save` redacts tokens in list output (`node.go:489-502`); `GetAll` returns redacted rows.
- `service/nodeSync.go` (1,378 lines): inventory matching (`matchReplicas`), inbound adoption as read-only replica (`AdoptInbounds`, `buildReplicaInbound`), reconcile algorithm computing `expectedClients` for `@cluster` clients and pushing diffs via node v2 API (`runReconcile`, `clientDiffers`), traffic collection and folding back into master counters with counter reset handling (`CollectTraffic`, `collectNodeTraffic`, `foldNodeTraffic`, `counterDelta` ~1164-1230), hourly reconcile safety net (`Poll`, `ReconcileAllOnline`).
- Master-to-node auth: `api/apiV2Handler.go:148-206`: `Token` header compared with `subtle.ConstantTimeCompare` against in-memory token slice; tokens loaded from `model.Tokens` with expiry (`service/user.go:342-359`), reloaded on add/delete; expired skipped; `ReloadTokens` only publishes on successful parse.
- API v2 surface (`apiV2Handler.go:46-146`): `save`, `restartApp`, `restartSb`, `maintenance`, `resetTraffic`, `linkConvert`, `subConvert`, `testAcme`, `importdb`, `getCertPing`, `closeSessions`, `clusterBans`, `applyOutboundPolicy`; `get`: load, partial config sections, users, settings, stats, status, onlines, onlineIps, sessions, clusterIps, logs, changes, keypairs, getdb, checkOutbound. Tests `api/apiV2Token_test.go`, `api/outboundPolicy_test.go`, `service/node*_test.go`.
- Live sessions and disconnect merged across nodes (`service/sessions.go:66-105,206-301`), with per-node error reporting (`Errors map[string]string`).

### 2.6 Notifications, Telegram bot, scheduled jobs
- Event pipeline: `service/notify/bus.go` publishes events; per-channel queues (`notify.go`), suppression of repeats for 24 h (`suppress.go`), render per language (`render.go`, `messages.go`); channels `telegram.go`, `webhook.go`, `smtp.go`; settings `service/notifySettings.go`.
- Webhook `sendWebhook` (`service/notify/webhook.go:24-53`): JSON POST `{kind, subject, text, host, timestamp}`, 2xx success; **no signature/HMAC header**.
- Telegram `service/notify/telegram.go`: bot token, chat IDs, optional proxy/base URL (`README.md:388-390`).
- Scheduled report: cron / `@daily` summarising panel, optional DB backup attachment (`README.md:399-400`, `service/notify/*`, `service/setting.go`).
- Telegram bot (`service/tgbot/auth.go:12-81`): role resolution per update: admin chat IDs → `roleAdmin`; `tg_id`-bound client → `roleClient` (scoped to own usage/links, disabled clients still get read-only self view); anyone else `roleNone` gets only `/id`/generic reply with no panel identity. Commands documented `README.md:402-412` and implemented in `actions.go` / `bot.go`; tests `service/tgbot/*_test.go`.
- Cron jobs: `cronjob/` (traffic resets, expiry checks, ACME renewal, scheduled report, node polling); `robfig/cron` in `go.mod`.

### 2.7 Backup / update / operations
- Backup: `cmd/backup.go`, `database/backup.go`; integrity tests `database/backup_integrity_test.go`; registered certificates included in DB backups (`README.md:350-355`).
- Update `service/update.go`: checks release metadata (client-side version check in UI per README; server downloads release), downloads tarball + `SHA256SUMS` from GitHub release URL, compares SHA-256 (`update.go:240-260,446-469`), extracts, runs `smokeTest(newBin)` (`update.go:262-281,522`), swaps binary and restarts (`update_restart_linux.go`); Docker path swaps in writable layer and re-execs entrypoint (`Dockerfile:52-56`); Windows only links to release page.
- Install path `install.sh` / `s-ui.sh` (not read line-by-line here; README build tags and `build.sh`/`runSUI.sh` present at root); Windows installer scripts + `windows.yml` workflow.
- Dokcer image builds frontend in `node:alpine`, backend in `golang:1.27-alpine` with CGO, copies `libcronet.so` from pinned module cache (comment notes old flow fetched `releases/latest` unverified, `Dockerfile:29-37`), runtime `alpine` with `nftables openssl socat curl`, `HEALTHCHECK` via `/app/sui healthcheck` (`Dockerfile:65-66`).

## 3. Capability matrix

| Capability | Status | Evidence / notes |
|---|---|---|
| Hysteria2 inbound (obfs, masquerade, realm) | Fully implemented | vendored sing-box inbound `core/protocol/hysteria2/inbound.go:72-120`; local patches `inbound.go:1-25`, `users.go:16-72` |
| Hysteria2 live user add/remove without restart | Fully implemented | `core/protocol/hysteria2/users.go:16-25`; per-user session kick `users.go:68-72`; same for TUIC/Trojan/VLESS/VMess/AnyTLS/Mieru |
| Hysteria2 outbound + port hopping | Fully implemented | `core/protocol/hysteria2`, README `README.md:59`; tested `service/config_test.go` etc. |
| Multi-protocol inbounds/outbounds/endpoints | Fully implemented | `core/protocol/*`, `database/model/{inbounds,outbounds,endpoints,services}.go` |
| Client management (quota, expiry, IP limit, reset schedule) | Fully implemented | `service/client.go`, `service/iplimit.go`, `service/clusterIPLimit.go`, `service/clientReset*.go`, `clientScheduleMatrix_test.go` |
| Live sessions / disconnects (local + cluster) | Fully implemented | `service/sessions.go:30-301`, `service/presence.go`, WS handler `api/wsHandler.go` |
| Traffic statistics per inbound/user/outbound | Fully implemented | `service/stats.go`, `service/statsPending_test.go`, `service/target_stats_test.go` |
| Subscriptions: link / json / clash / happ, UA detection | Fully implemented | `sub/subHandler.go:66-123`, `sub/{linkService,jsonService,clashService,jsonGroups,userAgent}.go`, `subHeaders.go` |
| Subscriber dashboard | Fully implemented | `sub/dashboard.go`, `subHandler.go:125-174`, `frontend/subscriber` build in `Dockerfile:42` |
| Subscription headers (Userinfo, Update-Interval, Title, custom) | Fully implemented | `sub/subHandler.go:191-214`, `service/subHeaders.go`; custom headers cannot override reserved ones |
| Routing rules / DNS rules / rule-sets | Fully implemented | `database/model` inbound/outbound JSON forms, frontend forms, `core/box.go` |
| TLS: Reality, uTLS, XTLS, certificate providers, ACME, manual certs | Fully implemented | `service/acme.go`, `service/cert.go`, `service/setting_webcert.go`, `service/configSave_test.go`, `cmd/migration/1_5.go` (cert pin) |
| Automatic HTTPS (acme.sh + nginx) | Fully implemented | `service/acme.go`, `service/setting_webcert.go`, README `README.md:316-381` |
| Multi-node cluster (monitor, adopt, reconcile clients, fold traffic, merge subs) | Fully implemented | `service/node.go:229-351,489-502`, `service/nodeSync.go` (1,378 lines), `service/sessions.go:66-175`, tests `nodeSync_test.go`, `nodeAdopt_test.go`, `nodeReplicaLinks_test.go` |
| API v2 tokens (Token header, constant-time, expiry, revoke) | Fully implemented | `api/apiV2Handler.go:148-206`, `service/user.go:342-370`, `api/apiV2Token_test.go` |
| Web panel auth (bcrypt, signed cookie, HttpOnly/SameSite/Secure dynamic) | Fully implemented | `api/session.go:50-169`, `api/apiService.go:391-481` |
| Session invalidation on credential change + WS drop | Fully implemented | `api/session.go:127-169`, `api/apiService.go:483-507`, `service/user.go:55` |
| TOTP 2FA (enrolment verify, replay counter, CLI recovery) | Fully implemented | `api/apiService.go:509-555`, `service/user.go:142-340` |
| Login rate limiting / ban (per IP + username, DB persisted) | Fully implemented | `service/loginguard.go:1-388`, `api/apiService.go:391-459`, `api/login_test.go`, `service/loginguard_test.go` |
| CSRF / same-origin protection | Fully implemented | `middleware/sameOrigin.go:17-120`, `middleware/sameOrigin_test.go` |
| Proxy-header trust restrictions | Fully implemented | `api/utils.go:35-110`, `service/forwardedFor.go`, `api/session.go:62-125`, tests `forwardedFor_test.go` |
| Admin 2FA & user management | Fully implemented | `api/apiHandler.go` actions, `service/user.go`, `service/user.go:372-415` tokens |
| Telegram bot (admin + bound client roles) | Fully implemented | `service/tgbot/{auth,bot,actions,client}.go`, tests `auth_test.go`, `bot_test.go` |
| Notifications: Telegram / webhook / email | Fully implemented | `service/notify/*.go`, `service/notifySettings.go`; webhook unsigned |
| Scheduled reports with backup attachment | Fully implemented | `cronjob/`, `service/notify/*`, `README.md:399-400` |
| Backup / restore | Fully implemented | `cmd/backup.go`, `database/backup.go`, `backup_integrity_test.go` |
| In-place update with SHA-256 verification + smoke test | Fully implemented | `service/update.go:37,210-281,446-469,522`, `.github/workflows/release.yml:254-278` |
| Docker image + CI/release workflows | Fully implemented | `Dockerfile`, `Dockerfile.frontend-artifact`, `.github/workflows/{ci,docker,release,windows}.yml` |
| Tests | Fully implemented (extensive) | 221 `Test*` functions across `api`, `service`, `sub`, `database`, `middleware`, `cmd`, `core` |
| Hysteria 2 legacy (`hysteria` v1) inbound | Fully implemented | `core/protocol/hysteria/{inbound.go,quic.go,users.go}` |
| Port hopping / obfuscation | Fully implemented | core protocols; outbound port hopping in frontend form (README `59`), Salamander/Gecko in `core/protocol/hysteria2/inbound.go:80-97` |
| Multi-language UI (6 languages incl. RTL) | Fully implemented | `frontend/src/locales`, READMEs |

## 4. Security findings (initial)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| SUI-01 | Medium | Default admin credentials `admin`/`admin` are seeded automatically on empty DB and documented; no forced password change observed at first login (session/credential fingerprint only). Risk limited by panel binding to local port and README notice, but internet-exposed default install is trivially taken over. | `database/db.go:22-35`, `README.md:124-130`; `service/user.go` no first-login flag observed |
| SUI-02 | Medium | API v2 tokens are unscoped and stored plaintext in SQLite (`tokens.token`); any token can call every v2 action (`save`, `importdb`, `getdb`, `closeSessions`, `testAcme`). Node tokens travel in the `Token` header over HTTP when the node URL is plain HTTP; cert pinning is optional (`certPin`). Token is compared constant-time, and list output redacts tokens (`GetAll`), but `getdb` exposes full DB by design. | `api/apiV2Handler.go:46-146`, `service/user.go:342-370`, `service/node.go:116-174,489-502` |
| SUI-03 | Low | Outgoing notification webhooks are unsigned JSON POSTs (no HMAC/secret header), so receivers cannot verify source authenticity; Telegram/SMTP settings (bot token, SMTP password) stored in DB settings (encryption not observed). | `service/notify/webhook.go:24-53`, `service/notifySettings.go` |
| SUI-04 | Low | Self-update trusts `SHA256SUMS` fetched from the same GitHub release over HTTPS (no offline signature over checksums); verified hash + smoke-test mitigate corrupted downloads, but GitHub account/TLS compromise would be sufficient. | `service/update.go:210-281,446-469` |
| SUI-05 | Low | `SameOrigin` compares hostname only (ignores scheme/port) and allows `X-Requested-With` when both Origin/Referer are absent; documented trade-off for HTTP/proxy deployments, covered by SameSite=Lax and browser behaviour but slightly weaker than strict token CSRF. | `middleware/sameOrigin.go:27-36,65-79` |
| SUI-06 | Info | Session cookie lacks explicit `MaxAge` when setting `GetSessionMaxAge` returns 0 (browser-session cookie) - depends on setting; `Secure` is derived from trusted-proxy `X-Forwarded-Proto`, well-reasoned in comments. | `api/session.go:50-60,86-125,461-466` |
| SUI-07 | Info | `core/protocol/hysteria2/inbound.go` (and peers) are manual copies of sing-box internals; header warns upgrades must re-copy and re-apply local changes or old implementation silently remains. Maintenance hazard for security patches in upstream sing-box. | `core/protocol/hysteria2/inbound.go:1-25` |
| SUI-08 | Info | README carries "personal learning... not for production" disclaimer despite production-grade code; ACME/acme.sh auto-install downloads third-party tooling at runtime (not inspected line-by-line). | `README.md:14`, `service/acme.go` |

No SQL injection, command injection, path traversal, unsafe deserialization or hard-coded signing keys were found in the inspected paths; SQL uses GORM parameter binding (`service/user.go`, `service/nodeSync.go`), node HTTP clients use bounded timeouts and optional pin verifier (`service/node.go`), and function comments document threat reasoning throughout.

## 5. Quality / maintainability

- Exceptionally high quality for the cohort: small cohesive packages, 221 Go test functions (including adversarial tests: `api/anti_probing_test.go`, `api/maintenance_test.go`, `api/checkLogin_test.go`, `sub/malformedInput_test.go`, `sub/anti_probing_test.go`, `service/loginguard_test.go`, `service/sameOrigin_test.go`), dedicated migration tests, CI workflows (`ci.yml`, `docker.yml`, `release.yml`, `windows.yml`), CONTRIBUTING and SECURITY docs.
- Comments explain *why* (threat models, browser quirks, race conditions), e.g. `api/session.go:29-85`, `api/apiV2Handler.go:24-28,148-205`, `middleware/sameOrigin.go:17-56`, `core/protocol/hysteria2/inbound.go:1-25`.
- Security engineering is deliberate: timing-safe token compare, login guard before bcrypt, fingerprint-based session invalidation, safe proxy-header handling, WebSocket drop on credential change, reserved subscription headers protected, token redaction in node listing, SHA-256 verification + smoke test on update.
- Risks: large amount of custom code over upstream sing-box internals (manual patch maintenance on each sing-box bump); 1,378-line `nodeSync.go` is complex; SQLite single-writer model (mitigated with `_txlock=immediate`, WAL, busy timeout) may be a bottleneck for very large panels; 788 files and 6 language READMEs/frontends increase translation drift risk.
- Repo hygiene good (`.github`, dependabot config, LICENSE, SECURITY.md, CONTRIBUTING.md).

## 6. Reusability / recommended approach

- Licence GPL-3.0 (derivative of s-ui): reuse requires GPL-compatible licensing and source disclosure for derivatives. For a proprietary/commercial platform, use as **design reference only**, not code copy.
- Architecture patterns worth adopting (clean-room):
  - Embedded sing-box library with panel-owned live user-table swap and per-user session kick (as done here for Hysteria2/TUIC/Trojan/VLESS/VMess) - avoids process restarts and enables instant quota/expiry enforcement.
  - Two-layer auth: bcrypt + credential-fingerprint stored in signed HttpOnly/SameSite cookie; session invalidation and WebSocket drop on credential change; TOTP enrolment verified before persistence + replay counter.
  - DB-backed login guard checked before password hashing, with separate prompt budget for 2FA.
  - Same-origin middleware for cookie-authenticated mutations plus `Token`-header API for machine/node access with constant-time compare and redacted listings.
  - Node cluster via the panel's own v2 API (no agent): probe/heartbeat, inbound adoption as replicas, expected-state reconcile with diffing, traffic folding with counter reset detection; optional cert pinning.
  - Subscription handler with UA-based format negotiation + `Vary: User-Agent` + `Cache-Control: private`, profile headers, subscriber dashboard, custom-header allowlist.
  - Embedded subscriber dashboard and Vue 3 UI with locale files.
  - SHA-256SUMS verification + smoke-test before atomic binary swap in self-update.
  - Event bus with per-channel queues, suppression cooldown, and a Telegram bot with strict role scoping (admin vs bound client vs stranger).
- Things to improve vs this repo if building our own: force password change (or random initial password) instead of `admin/admin`; scope API tokens (read/write action allowlists) and encrypt tokens/notification secrets at rest; sign webhooks (HMAC timestamp header); avoid forking sing-box internals unless necessary (or track patches via a maintained fork with CI diff checks against upstream tag); consider PostgreSQL for large multi-node deployments.

## 7. Open questions

- Whether first login forces a password change (not observed in `service/user.go` / `api/apiService.go`; likely not).
- Where notification SMTP/Telegram credentials are stored and whether encrypted (settings table inspected only at name level).
- Whether `install.sh`/`s-ui.sh`/`build.sh` pin sing-box and acme.sh versions/checksums (not line-inspected).
- `getdb`/`importdb` v2 actions: exact live-DB handling and locking during import (not traced).
- Exact license/attribution obligations for vendored sing-box protocol files (sing-box is GPL-3.0; compatible with repo's GPL-3.0).
