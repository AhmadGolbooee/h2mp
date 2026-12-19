# Phase 2 — Initial Security Findings (Consolidated, Source-Backed)

- Scope: 18 cloned repositories under `repositories/`, inspected statically at default-branch `HEAD` on 2026-12-19. No code, binary, script or container was executed, so every finding is a **source-evidence finding**, not a runtime-confirmed exploit. Exploitability in a given deployment was not tested.
- Evidence sources: per-repository reports in `analysis/repos/` (`#1`–`#13`, `#15`–`#19`; `#14` UNAVAILABLE). Each finding ID below is defined in the corresponding report section `4. Security findings (initial)` (or `§6` for `#1`, `§3` for `#6`).
- This is the **initial** consolidated view required by Phase 2; it is not the final Phase 4 audit.
- Severity labels are the ones assigned in the per-repository reports (Critical / High / Medium / Low / Info). Where a report assigns a dual label (for example `Medium/High`, `High (for slowudp)`), the consolidated counts use the **first/primary** label and the original wording is kept in the row.

## 1. Severity distribution

### 1.1 ID-tracked reports (13 repositories, 151 findings)

| Severity | Count | IDs at this level |
|---|---|---|
| Critical | 5 | FL-01, FL-02, FL-03, FLM-01, EVO-01 |
| High | 31 | see per-repo table |
| Medium | 51 | — |
| Low | 42 | — |
| Info | 22 | includes `Info (positive)` rows |
| **Total** | **151** | |

Per repository:

| # | Repo | Total | C | H | M | L | I | Notes |
|---|---|---|---|---|---|---|---|---|
| 3 | `ReturnFI/Blitz` | 15 | 0 | 4 | 6 | 5 | 0 | BLZ-01..15; `#6` inherits all, `#19` inherits the v1.2.0 subset |
| 6 | `0xd5f/ANY` | 14 | 0 | 8 | 4 | 2 | 0 | ANY-01..14 (ANY-09 `Medium/High` counted as Medium; ANY-14 = inherited Blitz issues) |
| 7 | `acidmiku/z_panel` | 12 | 0 | 2 | 7 | 2 | 1 | ZP-01..12 (unlicensed repo — reference only) |
| 8 | `R3G1ST/FreeLink` | 18 | 3 | 4 | 8 | 2 | 1 | FL-01..18 |
| 9 | `shenaba/2s-ui` | 8 | 0 | 0 | 2 | 3 | 3 | SUI-01..08 (several Info items are positive/maintenance notes) |
| 10 | `georgetime1970/Hysteria2` | 11 | 0 | 3 | 3 | 3 | 2 | GEO-01..11 (unlicensed) |
| 11 | `kaecho/Hi_Hysteria` | 11 | 0 | 1 | 3 | 5 | 2 | HIH-01..11 (I includes 2 positive) |
| 12 | `NedgNDG/hysteria2-install` | 10 | 0 | 2 | 3 | 3 | 2 | NDG-01..10 (I includes 1 positive) |
| 13 | `SodiumCXI/hysteria2-installer` | 9 | 0 | 0 | 2 | 5 | 2 | SOD-01..09 (I includes 1 positive) |
| 15 | `flame1ce/hysteria2-install` | 12 | 1 | 3 | 4 | 3 | 1 | FLM-01..12 (unlicensed) |
| 16 | `missuo/Hysteria2` | 8 | 0 | 1 | 2 | 4 | 1 | MSH-01..08 |
| 17 | `alariclin/A-Box` | 10 | 0 | 0 | 3 | 2 | 5 | ABX-01..10 (I includes 2 positive) |
| 18 | `evozi/hysteria-install` | 13 | 1 | 3 | 4 | 3 | 2 | EVO-01..13 (unlicensed) |
| | **Sum** | **151** | **5** | **31** | **51** | **42** | **22** | |

### 1.2 Narrative-security reports (4 repositories, not included in the 151)

`#1`, `#2`, `#4`, `#5` record findings as numbered prose (no IDs/severity columns). Their issues are mapped into the systemic themes below and into the top-findings table with report-item references (`#1 §6`, `#2 §4 item N`, `#4 §4 item N`, `#5 §4 item N`).

- `#1 apernet/hysteria`: 5 strengths + 6 cautions (`analysis/repos/01-apernet-hysteria.md` §6).
- `#2 CELERITY-panel`: 12 numbered findings (`analysis/repos/02-celerity-panel.md` §4).
- `#4 jonssonyan/h-ui`: 12 numbered findings (`analysis/repos/04-jonssonyan-h-ui.md` §4).
- `#5 SodiumCXI/hysteria2-dashboard`: 11 numbered findings (`analysis/repos/05-sodiumcxi-dashboard.md` §4).

## 2. Critical findings (all 5)

| ID | Repo | Finding (abridged) | Evidence |
|---|---|---|---|
| FL-01 | #8 FreeLink | `POST /api/miniapp/auth` creates a full panel **admin session** from unverified raw JSON / `user=` initData when `TELEGRAM_TOKEN` is unset or `hash=` is absent (fallback at 630-637, session created at 649); the resulting session passes the global middleware for all admin APIs. | `api.py:593-653`, middleware `api.py:264-274` |
| FL-02 | #8 FreeLink | `GET /api/miniapp/quick-login?username=&password=` performs admin login with credentials in the query string, has no limiter decorator, and puts the session token in the redirect URL `/app/{token}`. | `api.py:674-687` |
| FL-03 | #8 FreeLink | Deploy/fix scripts download the panel's **Let's Encrypt private key** via `/api/node/cert` (authenticated by any node token in the query string; all node tokens live in `nodes.json`); the key is the main server's key shared with nodes, and deploy/fix call the endpoint without a token. | `api.py:3391-3418`, `api.py:896`, `api.py:3837` |
| FLM-01 | #15 flame1ce | Self-signed private key and certificate are `chmod 777`; any local user can read the TLS key or replace cert/key to MITM the proxy. | `hysteria.sh:140-145` |
| EVO-01 | #18 evozi | Private TLS key and certificate are `chmod 777` (self-signed mode); ACME mode does `chmod -R 777 /root`, exposing `/root/private.key`, `/root/cert.crt` and `.acme.sh` to any local user for key theft or certificate substitution. | `hy2/hysteria2.sh:77,155-156` (same in `hy1`, `slowudp`) |

## 3. High findings (all 31 ID-tracked + narrative high items)

### 3.1 ID-tracked High findings

| ID | Repo | Finding (abridged) | Evidence |
|---|---|---|---|
| BLZ-01 | #3 Blitz | Admin password stored as **unsalted SHA-256** hex in `.env`; login compares hashes with plain `==`; single shared credential; no rate limit/lockout. | `webpanel_shell.sh:46,54-62`; `routers/login/login.py:27-28` |
| BLZ-02 | #3 Blitz | Session cookie without `HttpOnly`/`Secure`/`SameSite`; no CSRF protection; several mutating operations exposed as `GET`; sessions in-memory only. | `login.py:36`; `middleware/auth.py:24-65`; routes `/set-port/...`, `/enable-obfs`, `/backup`, `/{username}/reset` |
| BLZ-03 | #3 Blitz | Panel, `normalsub` and Telegram bot systemd services all run as **root**; any RCE in panel/API is root. | `webpanel_shell.sh:145-148`; `normalsub.sh:100-105`; `runbot.py:24-31`; `scheduler.sh:51` |
| BLZ-04 | #3 Blitz | Shared static `API_TOKEN` in plain header, plain `==`, full admin scope, no per-client rate limiting; same token reused for unsigned `/nodestraffic` ingestion. | `middleware/auth.py:31-40`; `webpanel_shell.sh:51-59`; `config/ip.py:126-161` |
| ANY-01 | #6 ANY | Panel login 2FA bypassable/weak: 6-digit code from `random.randint` (Mersenne Twister), verified with plain `!=`, unlimited attempts for 300 s by anyone holding the `uuid4` token; public `/check-2fa-status` and `/verify-2fa`; missing cookie flags. | `login.py:43-45,50-51,128-140,167-179`; `middleware/auth.py:29`; `tbot.py:20-51` |
| ANY-02 | #6 ANY | Auth-service regression: runtime auth switched from Go constant-time compare (with delay) to Python `!=` with no delay/rate limit; Go binary still built as dead artifact. | `scheduler.sh`; `auth/user_auth.py:25-39`; `install_auto.sh:220-224` |
| ANY-03 | #6 ANY | SSH node auto-install trust failures: `paramiko.AutoAddPolicy` (any host key), password auth only, remote install from unpinned external `0xd5f/any-node` repo executed as root, panel `API_TOKEN` passed to remote. | `config/ip.py:317-402,405-475` |
| ANY-04 | #6 ANY | Node heartbeats/traffic/restart untrusted: accept arbitrary node names/stats/commands authenticated only by shared admin `API_TOKEN`; no per-node keys, signatures or replay protection. | `config/ip.py:183-315` |
| ANY-05 | #6 ANY | 3proxy management: `eval()` on subprocess stdout in API responses; plaintext credentials; `allow *`; ports opened to the world via iptables; unpinned `git clone`/`make`; `shell=True` throughout. | `api/v1/proxy.py:47-48,84-85`; `3proxy/setup.py` |
| ANY-06 | #6 ANY | WireGuard over-privilege: every VPN client gets `AllowedIPs 0.0.0.0/0` full tunnel with no client isolation/firewall scoping; server private key on disk; `shell=True` helpers. | `wireguard/wireguard.py`; `api/v1/wireguard.py` |
| ANY-07 | #6 ANY | SSL endpoints write files as root: uploaded cert/key to fixed `/etc/hysteria/server.{crt,key}` without content/perm checks; `/ssl/paths` accepts arbitrary existing paths (existence oracle); renewal-file endpoint writes under `/etc/letsencrypt/renewal`. | `api/v1/ssl.py` |
| ANY-08 | #6 ANY | Reseller bot runs as root with plaintext bot/CryptoBot tokens; reseller router writes config as root from web input; payment/`my_key` path is fake. | `routers/reseller/reseller.py`; `reselbot.py`; `hysteria-reseller-bot.service` |
| ZP-01 | #7 z_panel | Cloudflare API token written **plaintext** into `/etc/sing-box/config.json` on every managed node (and systemd env); node compromise/backup exposes a DNS-01 token able to issue certs and edit DNS for the zone. | `services/singbox_config.py` ACME DNS-01 block; `provisioner.py` systemd override |
| ZP-02 | #7 z_panel | Refresh JWT has no `jti` and no revocation; `POST /logout` blacklists only the access token; password change does not revoke sessions; stolen refresh token valid 7 days. | `backend/app/auth.py`; `routers/auth.py:47-96` |
| FL-04 | #8 FreeLink | Node deploy/fix uses paramiko `WarningPolicy` (no SSH host-key verification) and stores SSH passwords **plaintext** in `nodes.json`. | `api.py:3109-3110,3826,3828,982,3818-3820` |
| FL-05 | #8 FreeLink | `/api/node/heartbeat` returns **all active users' plaintext passwords** to any authenticated node; node registration uses shared `NODE_API_KEY` compared with `!=`; re-registration by known name returns stored node token. | `api.py:3516-3532,3562-3641` |
| FL-06 | #8 FreeLink | Hysteria auth callback `POST /api/auth` ignores `active`, expiry and quota; any user record authenticates forever; old-format branch matches by password alone with `==`. | `api.py:530-548`; `auth.py:79-128`; `db.py:203-208` |
| FL-07 | #8 FreeLink | VPN user passwords, WG private keys, VLESS UUIDs, SS passwords stored plaintext in PostgreSQL with default password `freelink_pass`; unencrypted backup tarballs include the DB dump. | `install.sh:254-256`; `db.py:57-81,152-171`; `api.py:2587-2609` |
| GEO-01 | #10 georgetime1970 | Default auth password `88888888` (min 4 chars) reused as `trafficStats.secret`, Salamander obfs password, panel Basic-auth password, `panel.env` `PANEL_PASSWORD` and traffic API bearer; compromising any one yields the Hysteria credential. | `h2.sh:135-143,91-103,193-202`; `h2_domain.sh:183-191,120-131,226-237` |
| GEO-02 | #10 georgetime1970 | Panel listens on `0.0.0.0:18080` over plain HTTP in IP mode (`USE_TLS=0`), uses HTTP Basic, and exposes both login password and subscription URL over the same unencrypted listener opened publicly via ufw. | `h2.sh:99,105,595`; `h2-panel.py:315-324,568-571` |
| GEO-03 | #10 georgetime1970 | Cloudflare DNS API token interpolated into YAML via heredoc and stored in `/etc/hysteria/config.yaml` (mode 600, owner hysteria), readable by the core service user; no least-privilege separation. | `h2_domain.sh` Cloudflare block / `h2.sh` config heredoc |
| HIH-01 | #11 Hi_Hysteria | RCE by design with no integrity verification: `install.sh` downloads `hy2.sh`/`install.sh` from raw.githubusercontent with `wget --no-check-certificate` or `curl` and runs them as root; core binary download only has an ELF-magic check. | `server/install.sh:54-85,223-238`; `50-core.sh` |
| NDG-01 | #12 NedgNDG | `settings.conf` written with process umask (no `chmod 600`), contains shared Hysteria and obfs passwords, and is later `source`d as root. | `hysteria-install.sh:75-76,284-302,344-345,489-490` |
| NDG-02 | #12 NedgNDG | Single shared password for all clients; `delete_client` provides no revocation (only deletes local list/file entry); no multi-user `userpass`. | `hysteria-install.sh:86-88,344-421,457-487` |
| FLM-02 | #15 flame1ce | Unpinned remote scripts executed as root: `wget -N` of `Misaka-blog/hysteria-install/.../install_server.sh` then `bash install_server.sh` from the current directory (executes pre-existing/stale file if download fails) and `curl https://get.acme.sh | sh`; no checksums. | `hysteria.sh:101-...` (FLM-02 row, report #15 §4) |
| FLM-03 | #15 flame1ce | `chmod a+x /root` grants traverse to all users; TLS key/fullchain stored at `/root/private.key` and `/root/cert.crt`; `acme.sh` under `/root/.acme.sh`. | `hysteria.sh:64-67,110` |
| FLM-04 | #15 flame1ce | Port-hopping setup and uninstall **flush the entire `iptables -t nat PREROUTING` chain** (`inst_port` and uninstall), destroying unrelated Docker/container/port-forward NAT rules. | `hysteria.sh:152,356` |
| MSH-01 | #16 missuo | Default password `Hy2Best2024@` is public in source/README and accepted when the prompt is left blank; no strength check. | `hy2.sh:41-49`; `README.md` step 4 |
| EVO-02 | #18 evozi | Destructive firewall: `delPortHoppingNat()` runs `iptables -t nat -F PREROUTING` and `ip6tables -t nat -F PREROUTING`, wiping every NAT PREROUTING rule (Docker/libvirt/K8s/other forwards); called on install, port change and uninstall. | `hy2/hysteria2.sh:172,178-184,438` |
| EVO-03 | #18 evozi | Unpinned remote code as root: `wget -N .../evozi/hysteria-install/.../install_server.sh; bash install_server.sh` (runs `main` at that moment and executes stale/local file if download fails) and `curl https://get.acme.sh | sh`. | `hy2/hysteria2.sh:111,285-286,638-639` |
| EVO-04 | #18 evozi | `slowudp` installs a **closed-source binary** from the author's GitHub releases as root and runs it as a network service; source cannot be audited. | `slowudp/install_server.sh:9,26,35-36,788-838`; `slowudp/slowudp.sh:308-310` |

### 3.2 High-severity items from the four narrative reports

| Repo ref | Finding (abridged) | Evidence |
|---|---|---|
| #2 §4 item 1 | Deterministic Hysteria passwords `HMAC-SHA256(userId, ENCRYPTION_KEY).hex[0:24]`, stored plaintext, sent in subscription URIs; anyone learning `ENCRYPTION_KEY` derives every user's proxy password; non-constant-time compare. | `cryptoService.js:17-20`; `routes/auth.js:118,126` |
| #2 §4 item 2 | Credential encryption uses `CryptoJS.AES.encrypt(data, ENCRYPTION_KEY)` (OpenSSL EVP_BytesToKey MD5, 1 iteration); `decryptSafe` falls back to returning ciphertext/plaintext unchanged on failure. | `cryptoService.js:25-27,41-48` |
| #2 §4 item 3 | SSH control plane has no host-key verification and executes root shell strings; node fields (e.g. `paths.config`) are interpolated into shell commands for `nodes:write` holders. | `nodeSSH.js:120-169,434-461`; `nodes.js:402` |
| #2 §4 item 4 | `/api/auth` callback is unauthenticated: any caller can brute-force `userId:password`; rate limit 200/s keyed on `addr` taken from the attacker-controlled request body (spoofable); body limit only express default 100 kb. | `rateLimiters.js:39-49`; `routes/auth.js:93-178` |
| #2 §4 item 8 | Hysteria node stats API on `:9999` (plain HTTP, static secret) is exposed to the world by the node firewall while relying only on the non-constant-time secret; `/traffic`, `/online`, `/kick`, `/dump/streams`. | `nodeSetup.js:985-993`; `cryptoService.js:103-105`; `#1 extras/trafficlogger/http.go:103` |
| #2 §4 item 9 | Hysteria auth callback uses `insecure: true` by default (node→panel auth HTTPS verification disabled), allowing credential capture by a MITM. | `settingsModel.js:43-47`; `nodeSetup.js:811`; `configGenerator.js:280` |
| #4 §4 items 1,2,3 | Default `sysadmin`/`sysadmin` and `con_pass sysadmin.sysadmin` (`dao/sqlite.go:50-51`); unsalted SHA-224 password hashing (`util/encrypt.go:8-17`); 80-bit JWT secret stored in SQLite and reused as Hysteria `trafficStats.secret` (`dao/sqlite.go:54`). |
| #4 §4 item 6 | Subscription endpoint `GET /hui/:conPass` unauthenticated, keyed by `username.secret`, and does not check disabled/expiry/quota (`service/hysteria2_api.go:118-123`). |
| #4 §4 item 7 | Forced `auth.http.insecure: true` and shell-based firewall commands (`service/config.go:90`; `service/forward.go` `ExecShell` string concatenation). |
| #5 §4 item 1 | Backend container holds SSH key and a sudoers rule `hysteria ALL=(root) NOPASSWD: .../ctl.sh`; backend compromise or injection into `ctl.sh` arguments yields root-level service/firewall/Compose control (`install.sh:274`; `SshServerService.RunCommandAsync`). |
| #5 §4 item 4 | Traffic API on host `:9999` (all interfaces) with static secret; UFW restricts to Docker bridge only when present; open otherwise; `/dump/streams` present in core. | `install.sh:185-252` |

Info-level positive items are also recorded: `HIH-10` (CI quality), `HIH-11` (recovery/state machine), `SOD-08` (validators, rollback, permissions), `NDG-10` (multi-distro/IP detection), `ABX-01` (signed OTA/mirrors), `ABX-07` (openat2 transactional apply), `#9` login guard/TOTP/CSRF/session invalidation, `#2` scoped hashed API keys/HMAC webhooks, `#13`/`#11` validation+rollback.

## 4. Cross-repo systemic themes

Themes are ordered by how many repositories and layers they affect; each is tied to exact findings.

### T1. Unpinned download-and-execute as root (supply chain)
Present in almost every installer and several panels; remote scripts/binaries are fetched from `main`/`latest` without checksum or signature and run as root.
- `#3 BLZ-09` (`get.hy2.sh`, release zip, `update.py` `bash -c "$(curl ...)"`); `#6 ANY-09/ANY-12` (self-update `curl | bash`), `#10 GEO-05` (`get.hy2.sh`, `fail2ban.sh`), `#11 HIH-01/HIH-05` (raw.githubusercontent `wget --no-check-certificate`), `#12 NDG-03` (GitHub latest binary), `#13 SOD-01` (`get.hy2.sh`, raw `h2`), `#15 FLM-02/FLM-08` (Misaka third-party installer), `#16 MSH-03`, `#18 EVO-03/EVO-04` (modified installer + closed-source slowudp), `#4 §4 item 8` (`util/hysteria2.go:15-72`), `#7 ZP-05` (`grpcurl`, Telemt), `#8 FL-12` (`get.hy2.sh`, Xray install script), `#2 nodeSetup.js:797-1042`.
- Exceptions/partial mitigations: `#1` upstream CI + checksums/`go.sum`; `#17 ABX-01` Ed25519-signed OTA + signed mirrors with rollback protection (single trust root — `ABX-02`); `#9 SUI-04` SHA256SUMS + smoke test (same GitHub release, no offline signature); `#2` updater HMAC-signed request gated by `UPDATER_SECRET`; `#11` Mimic `.deb` SHA-256 (`23-mimic.sh:18-160`).

### T2. Panel/service privilege and host control surface
- Root-run internet-facing services: `#3 BLZ-03`, `#6 ANY-08` (reseller bot), `#10 GEO-09` (`h2-panel.service` no `User=`), `#11 HIH-04` (core via `nohup setsid` from rc/crontab, no systemd hardening), `#12 NDG-03` (`User=root` unit), `#8 FL-12` (deploy scripts as root).
- Web process shelling to root scripts: `#3` CLI→shell, `#6`, `#10` `systemctl`/`fail2ban-client` from Python panel, `#5 §4 item 1` SSH+sudoers `ctl.sh`, `#4 §4 item 7` shell firewall commands, `#15`/`#18` line-number `sed` config edits.
- Over-privileged side services in `#6`: `ANY-05` 3proxy `eval` + `allow *`, `ANY-06` WireGuard `AllowedIPs 0.0.0.0/0`, `ANY-07` root file writes via SSL API.

### T3. Credential and secret handling
- Plaintext proxy credentials at rest and/or in artifacts: `#3 BLZ-05` (Mongo + CLI args visible in `ps`), `#6` inherits, `#4 §4 item 2` account export incl. hashes + `con_pass`, `#5 §4 item 5` YAML userpass readable by group/SSH, `#8 FL-07` plaintext DB with default password `freelink_pass`, `#10 GEO-01/GEO-03/GEO-08` single weak password reused and injected into HTML + CF token in config, `#11 HIH-02/HIH-03` config perms + stats secret = auth password, `#12 NDG-01` world-readable sourced settings file, `#13 SOD-03` `.users` plaintext (mode 600) and `h2 key` printing all secrets, `#17 ABX-06` (root-only `/etc/ddr` 0600, mostly good).
- Weak secret generation/reuse: `#10 GEO-01` (`88888888` reused across five roles), `#11 HIH-03` (random port 10001-65534 used as obfuscation), `#15 FLM-07` and `#18 EVO-08` (8/16 hex chars from MD5 of timestamp), `#16 MSH-01` (public default), `#12 NDG-02` and `#15`/`#18`/`#16`/`#10`/`#11` single shared password, `#3 BLZ-04` and `#8 FL-05/FL-17` shared static node token.
- TLS private key exposure: `#15 FLM-01/FLM-03`, `#18 EVO-01`, `#7 ZP-01` (CF token in node config), `#8 FL-03` (cert endpoint returns LE private key).
- Deterministic/derived credentials: `#2 §4 item 1` (HMAC from `ENCRYPTION_KEY`), `#4 §4 item 3` (JWT secret reused as stats secret), `#9 SUI-02` API v2 tokens stored plaintext (unscoped).

### T4. Admin authentication, sessions and authorization
- Password hashing: unsalted SHA-256 (`#3 BLZ-01`, `#6`, `#8 FL-09` legacy) and unsalted SHA-224 (`#4 §4 item 2`); positive: bcrypt in `#2` (12 rounds), `#5`, `#7`, `#9`.
- Comparisons: non-constant-time `==`/`!=` on secrets/tokens in `#3 BLZ-01/BLZ-04`, `#6 ANY-01/ANY-02`, `#8 FL-06/FL-09/FL-17`, `#5 §4 item 2` (route salt), `#1` stats secret `!=` (`http.go:103`).
- Missing session/CSRF protections: `#3 BLZ-02` (cookie flags, no CSRF, mutating GETs), `#6` inherits, `#4 §4 item 9` (no CSRF), `#8 FL-13` (no CSRF, GET mutating ops), `#2 §4 item 5` (no session ID regeneration on login).
- Token lifetime/revocation gaps: `#7 ZP-02` (refresh token no `jti`, 7 d), `#7 ZP-03` (tokens in `localStorage`), `#4 §4 item 4` (JWT no revocation, claims snapshot), `#5 §4 item 7` (no `jti`), `#2 §4 item 7` (subscription token stable, never rotates), `#8 FL-08` (session token accepted in `?_t=`).
- Default credentials: `#4 §4 item 1`, `#9 SUI-01` (`admin`/`admin`), `#10 GEO-01/02`, `#16 MSH-01`, `#7 ZP-04` (`admin` warning only).
- Broken authentication paths: `#8 FL-01/FL-02` (unverified Mini App admin session, query-string quick-login), `#6 ANY-01` (weak Telegram 2FA).
- Brute-force controls: missing/weak in `#5 §4 item 3` (no rate limit/lockout), `#4 §4 item 5` (global 5 req/s only), `#3 BLZ-06` (5 s sleep per bad password inside handler → goroutine/DB exhaustion), `#2 §4 item 4` (rate limit keyed on body `addr`), `#7 ZP-11` / `#3 BLZ-10` (X-Forwarded-For trust for rate limiting).
- Positive references: `#9 service/loginguard.go`, TOTP replay counter, fingerprint invalidation, SameOrigin CSRF (`SUI-05` caveat); `#2` TOTP pending-session + encrypted secret + scoped hashed API keys (`ck_...`).

### T5. Data-plane auth callback and traffic API trust boundary
- Core stats API (plain HTTP, static secret, non-constant-time, `/dump/streams` leaks client addresses and auth IDs) is exposed beyond loopback: `#2 §4 item 8` (`:9999` opened to world), `#5 §4 item 4`, `#10 GEO-01` (secret = `88888888`), `#11 HIH-03` (secret = auth password; loopback random port).
- Callback transport/verification: `#2 §4 item 9` and `#4 §4 item 7` default `insecure: true`; `#6 ANY-02` Python `!=` no delay; `#8 FL-06` ignores active/expiry/quota; `#3 BLZ-06` 5 s sleep DoS; `#2 §4 item 4` unauthenticated callback with body-supplied `addr` (device-limit spoofing); `#10`/`#11`/`#12`/`#15`/`#16`/`#18` single static password (no revocation — `#12 NDG-02`).

### T6. TLS/certificate weaknesses
- Self-signed certificates without SAN and long validity (100 years / 36,500 days) force `insecure: true` / `insecure=1` in clients: `#12 NDG-04`, `#13 SOD-02`, `#15 FLM-06`, `#18 EVO-07`, `#3 BLZ-11` (36,500-day CA, `tls.insecure: true` template), `#11 HIH-06` (10-year CA, no IP SAN), `#2 §4 item 10` (URI `insecure=1` instead of `pinSHA256`), `#6 ANY-10` (`insecure: True` default in sing-box).
- ACME misconfigurations: `#12 NDG-05` (likely-invalid `tls.type: acme` schema), `#18 EVO-05` (typo `sni_hostIP` breaks ACME; `--insecure`), `#15 FLM-12` (`--insecure`), `#16 MSH-05` (disposable hard-coded email).
- Positive: `#1` `sniGuard`, `pinSHA256`, ECH, mTLS (`certloader.go`); `#9` certificate providers/ACME; `#17` `src/cert.rs`.

### T7. Firewall and network automation hazards
- Whole-chain flush of NAT PREROUTING: `#15 FLM-04`, `#18 EVO-02` (both on install, port change, uninstall).
- Broad rule deletion on uninstall: `#12 NDG-07` (`iptables -t nat -D PREROUTING -p udp -j REDIRECT` removes first match).
- Global resolver modification: `#10 GEO-06` (overwrites `/etc/resolv.conf` then `chattr +i`; uninstall does not restore).
- Hidden failures: `#7 ZP-08` (hardening failures swallowed; server still marked online); `#6 ANY-11` (port-hopping NAT rules not persisted).
- Positive: `#11` tagged rules + multi-backend cleanup (`60-firewall.sh:36-215`); `#4` dedicated nft table `hui_porthopping`; `#13` ufw handling with warning (`SOD-06`).

### T8. Remote node orchestration trust
- Missing SSH host-key verification: `#2 §4 item 3`, `#6 ANY-03` (`AutoAddPolicy`), `#8 FL-04` (`WarningPolicy`); positive: `#7` TOFU pinning in `Server.host_key` (migration 006).
- Node authentication/authorization: `#6 ANY-04` (shared token only, no per-node keys/replay protection), `#8 FL-05` (heartbeat leaks all user passwords; shared `NODE_API_KEY` with `!=`), `#3 BLZ-04` (static shared token for `/nodestraffic`), `#9 SUI-02` (constant-time tokens + optional cert pin; unscoped tokens).
- Remote command execution: `#2` shell string interpolation of node fields; `#6 ANY-03` unpinned external install script; `#8 FL-03` cert key download.

### T9. Backup, restore and data durability
- Unencrypted backups containing secrets: `#3 BLZ-08` (CA key, stats/obfs secrets, plaintext DB via Telegram; `mongorestore --drop`), `#8 FL-07/FL-14` (DB dump in tar; restore `DROP SCHEMA public CASCADE` + `psql`, no transaction; safety backup uses stale file list; unfiltered `tar.extract`), `#2 §4 item 12` (plain gzip `mongodump` local/S3, fingerprint only), `#4 §4 item 2` (JSON export incl. hashes + `con_pass`).
- Positive: `#17` backup/restore with recovery key + transactional apply; `#9` backup integrity tests; `#2` key-fingerprint validation and S3 rotation.

### T10. Multi-protocol bolt-ons and unlicensed/unauditable components
- `#6 ANY-05/ANY-06` (3proxy/WireGuard), `#8` (WireGuard/SS partial/broken), `#18 EVO-04` (closed-source slowudp binary), `#7 ZP-05` (unsigned `grpcurl`/Telemt), `#17 ABX-04` (system `PATH` tools run as root), `#17 ABX-02/ABX-03` (single signing key, home-grown Ed25519 verification path, documented variable-time).
- Licence non-compliance/uncertainty is itself a risk: `#6` README claims MIT while LICENSE is GPL-3.0 (`ANY-13`); unlicensed repos `#7`, `#10`, `#15`, `#18` (`GEO-11`, `FLM-11`).

### T11. Vulnerable/weak defaults in `#1`'s own built-in control surface (context for panel design)
- Stats API secret compared `!=`, empty secret = open, `/dump/streams` leaks addresses/auth IDs (`extras/trafficlogger/http.go:74-135`, `:103`); `auth.command` spawns a process per auth attempt (DoS surface); HTTP authenticator sends plaintext unless HTTPS; ACL is allow/route-based, **not deny-by-default** (`extras/outbounds/acl.go:45-98`); `dns-san` default is not strict; update check contacts `api.hy2.io` (`#1 §4.1`, `§6`).
- These are design facts a management platform must compensate for (callback transport, stats binding, deny-by-default rule injection), not defects to copy.

## 5. Positive practices worth carrying forward (source-verified)

| Practice | Repo | Evidence |
|---|---|---|
| Login guard: per-account + per-IP throttling/ban, TOTP with replay counter, session credential-fingerprint invalidation, WS session drop, SameOrigin CSRF, trusted-proxy handling | #9 | `service/loginguard.go:1-388`; `api/session.go:50-169`; `service/user.go:142-340`; `middleware/sameOrigin.go:17-120` |
| Scoped, hashed API keys (`ck_...`) with prefix lookup, expiry, IP allowlist, per-key rate limit, last-used audit; TOTP pending-session; encrypted TOTP secret | #2 | `apiKeyModel.js`; `middleware/auth.js`; `utils/rateLimiters`; `panel/auth.js:73-146`; `totpService.js` |
| HMAC-signed webhooks with timestamp (`sha256=HMAC(secret, timestamp.body)`) | #2 | `webhookService.js` |
| Transactional config apply with validation + rollback on failed restart | #2, #13, #17 | `nodeSSH.js:432-469`; `h2:130-159`; `src/tx.rs`, `src/apply.rs` |
| Ed25519-signed OTA metadata + monotonic sequence rollback protection + signed core mirrors | #17 | `src/ota_download.rs`; `src/ed25519.rs:68-150`; `src/apply.rs:2057-2070`; `.github/workflows/` |
| `openat2(RESOLVE_BENEATH|NO_SYMLINKS|NO_XDEV)` + RAII transactional writes | #17 | `src/safe_open.rs:1-40`; `src/tx.rs` |
| SHA-256 verified self-update with post-update smoke test | #9 | `service/update.go:210-281,446-469,522` |
| TOFU SSH host-key pinning for nodes | #7 | `services/ssh.py:43-108`; `models.Server.host_key`; `alembic/versions/006*` |
| Node v2 API with constant-time tokens + certificate pinning + tested cluster sync | #9 | `api/apiV2Handler.go:148-206`; `service/nodeSync.go`; `tests nodeSync_test.go` |
| Strong installer shell practices: `set -euo pipefail`, fixed PATH, validators, 0700/600/640 permissions, rollback, systemd drop-in | #13 | `h2:3-7,23-26,41-52,97-103,136-159` |
| CI that runs shellcheck + validates generated client configs against real mihomo/sing-box + Debian 12 e2e install/restart/uninstall | #11 | `.github/workflows/ci.yml:26-121`; `server/test_client_config.sh` |
| Source-only statistics/read-only ACL reject defaults (partial): `#5` ACL reject default; `#13` inline ACL rejects private ranges and TCP/25 | #5, #13 | `YamlConfigRepository.cs`; `h2:66-94` |
| OpenAPI opt-in only behind `API_DOCS_ENABLED=true`; MCP behind `mcp:enabled` scope | #2 | `index.js:386-441`; `routes/mcp.js` |
| Backup encryption key fingerprint validation + S3 rotation and restore flow | #2 | `backupService.js` (717 lines) |
| Credentialed endpoints no-store, CSRF origin checks, HttpOnly/SameSite/Secure cookies | #9 | `api/session.go:50-125`; `middleware/sameOrigin.go` |

## 6. Reusability of audit outcomes

- Findings that are **design-level reusable** regardless of licence: the positive patterns in §5, the callback/stats hardening requirements (bind loopback, mTLS/HMAC, constant-time secret, remove/disable `/dump/streams`), signed OTA with rollback protection, transactional apply, SAN certificates or ACME with `pinSHA256`, per-node auth with host-key pinning and constant-time tokens.
- Code reuse restrictions: `#7`, `#10`, `#15`, `#18` are unlicensed (reference only, no code); `#3`/`#6`/`#19`, `#4`, `#9`, `#11`, `#17` are GPL-3.0 (derivative distribution obligations); sing-box embedded in `#9` is GPL-3.0. MIT repos `#1`, `#2`, `#5`, `#8`, `#12`, `#13`, `#16` are the only ones whose snippets could be reused, and `#8` is not advisable without rewrite.
- See `analysis/dependency-analysis.md` §3.4 for the licence/component matrix and `analysis/duplicate-and-fork-analysis.md` for lineage consequences.

## 7. Unresolved questions / limits of this initial audit

- All findings are static; no dynamic exploitation, fuzzing or live server testing was performed (out of Phase 2 scope).
- `#5` is archived/EOL (report finding) although the Phase 1 inventory recorded `active` by commit date; either way it will receive no security fixes.
- `#18`'s closed-source `slowudp` binary (`EVO-04`) was not analysed; only the installer flow was read.
- Whether `pinSHA256` is honoured by Hysteria clients when `insecure=1` (`#13 SOD-02`) and whether Hysteria core rejects `#12`'s `tls.type: acme` schema (`NDG-05`) are unverified without running the core; both represent fail-open risk until confirmed.
- `#2 §4 item 12` (S3 credentials encryption), `#9 SUI-03` (Telegram/SMTP settings encryption at rest) and `#17 ABX-06` (backup recovery-key KDF/algorithm) are noted as "not evidenced / needs check" in the per-repo reports.
- Several reports mark secondary files as not line-audited (`#6` menus/JS, `#10` `docs/panel.png`, `#11` some client modules, `#18` hy1/slowudp tail); they are listed in each report's open-questions section and in `research/phase2-progress.md`.
- Severity is source-derived. A later Phase 4 audit should re-rate with exploitability and deployment context (for example whether `#2`'s `:9999` stats port is reachable on real nodes, or whether `#5`'s UFW rule is always present).
