# Phase 2 — Architecture Comparison (18 Clones)

- Scope: architecture reconstructed from the per-repository source reports in `analysis/repos/` (#1–#13, #15–#19; #14 UNAVAILABLE). No code was executed.
- Blitz lineage (`#3 ReturnFI/Blitz`, `#6 0xd5f/ANY`, `#19 Odik3/Hysteria2`) is compared as one family where the architecture is shared; delta architecture notes for `#6`/`#19` are included below.
- The comparison covers only what the source shows: runtime engine, control plane, data plane, persistence, frontend, jobs, deployment and test maturity. It does not propose the target platform architecture (that is Phase 3+ and requires explicit approval).

## 1. Archetypes found

| Archetype | Repos | Defining trait |
|---|---|---|
| A. Engine / data plane | `#1` | Ships the Hysteria 2 client/server binary and protocol; no persistence, no UI, no multi-tenancy |
| B. Single-node management panel | `#3`/`#6`/`#19`, `#4`, `#5` | One host; panel runs beside or around one Hysteria core; users/quota/subscriptions in a local DB; SSH or local scripts for host control |
| C. Multi-node / multi-protocol orchestration panel | `#2`, `#7`, `#9` (and `#8` attempting this) | Central control plane + multiple nodes; per-node provisioning and sync; multi-protocol inbounds; subscription server; background workers |
| D. Single-host multi-core toolbox (CLI/TUI) | `#17` | No web/API/DB; Rust binary applies declarative manifests transactionally to one host running several proxy cores |
| E. Installer / bootstrap script | `#10`, `#11`, `#12`, `#13`, `#15`, `#16`, `#18` | Bash (or tiny Python panel in `#10`) that installs/configures a single Hysteria 2 server and prints client links; no central management |

## 2. Confirmed runtime data plane (Phase 2 verification of Phase 1 provisional classification)

Phase 1 classified engines from file/metadata signals only; the following is confirmed from execution flow and config handling in source.

| # | Confirmed runtime data plane | Evidence |
|---|---|---|
| 1 | Official Go Hysteria 2 core (`app` + `core` + `extras`) | `#1` `app/cmd/server.go`, `core/server/server.go:49-268` |
| 2 | Official Hysteria 2 binary (installed via `get.hy2.sh` over SSH) **plus** Xray-core for VLESS (managed by Go `cc-agent`) | `#2` `nodeSetup.js:797-1042`, `configGenerator.js:276-575,618+`, `cc-agent/go.mod` (`xtls/xray-core v1.260327.1-...`) |
| 3 | Official Hysteria 2 binary with JSON config (`/etc/hysteria/config.json`); Go `user_auth` HTTP callback | `#3` `core/scripts/hysteria2/install.sh`, `user_auth.go:51-111` |
| 4 | Official Hysteria 2 binary (downloaded from `HyNetworks/hysteria` releases), driven by HTTP auth callback + YAML config | `#4` `util/hysteria2.go:15-72`, `model/bo/hysteria2.go:3-226`, `service/config.go:90` |
| 5 | Official Hysteria 2 binary on the Docker host, config written through SSH + privileged `ctl.sh`; static YAML `auth.userpass` | `#5` `YamlConfigRepository.cs`, `HysteriaTrafficClient.cs`, `install.sh` |
| 6 | **Blitz derivative**: official Hysteria 2 binary + Python `user_auth.py` callback (replaces Go callback); adds external node heartbeat/SSH auto-install; WireGuard/3proxy are separate bolt-ons | `#6` `core/scripts/auth/user_auth.py:25-39`, `scheduler.sh`, `wireguard.py`, `3proxy/setup.py` |
| 7 | **sing-box** built from source `@v1.12.22` with `with_v2ray_api` (Hysteria 2 + VLESS-Reality + SS2022); MTProxy/Telemt binary | `#7` `backend/Dockerfile`, `services/singbox_config.py:10-131`, `services/telemt_installer.py:1-760` |
| 8 | Intended official Hysteria 2 binary (`get.hy2.sh`) + Xray WS + WireGuard; Hysteria install is broken/incomplete | `#8` `install.sh:109-168,287`, `api.py:903-924`, `wireguard.py` |
| 9 | **Embedded patched sing-box v1.14.9** compiled into the Go panel binary (CGO_ENABLED=1); Hysteria 2 implemented in-process, not via official binary | `#9` `go.mod`, `Dockerfile:7-47`, `core/protocol/hysteria2/inbound.go:1-25,72-120`, `core/protocol/*` |
| 10 | Official Hysteria 2 binary (`get.hy2.sh`), single shared password; tiny stdlib Python panel | `#10` `h2.sh:167-216`, `h2-panel.py:73-88,476-571` |
| 11 | Official Hysteria 2 binary (legacy v1 branch possible), managed by a generated 5,159-line Bash script; custom SysV/OpenRC init | `#11` `server/src/45-wizard.sh:1064-1449`, `55-service.sh:58-407`, `50-core.sh` |
| 12 | Official Hysteria 2 binary downloaded directly from GitHub releases | `#12` `hysteria-install.sh:75-310` |
| 13 | Official Hysteria 2 binary via `get.hy2.sh` + systemd drop-in | `#13` `h2:237-284` |
| 15 | Official Hysteria 2 binary via external unpinned Misaka-blog installer script (vendored installer unused) | `#15` `hysteria.sh:207-233`, vendored `install_server.sh` |
| 16 | Official Hysteria 2 binary via `get.hy2.sh` (118-line wrapper) | `#16` `hy2.sh:29-84` |
| 17 | Multiple cores on one host: official Hysteria 2, Xray, sing-box, shadowsocks-rust (downloaded from signed mirrors) | `#17` `src/core.rs:1-30`, `src/toolbox.rs:93,301`, `.github/workflows/update-core-mirror.yml` |
| 18 | Official Hysteria 2 binary via its modified `hy2/install_server.sh`; legacy Hysteria 1 (hy1); closed-source SlowUDP binary (slowudp) | `#18` `hy2/hysteria2.sh:267-431`, `hy1/hysteria1.sh:164-345`, `slowudp/slowudp.sh:308-360` |
| 19 | **Blitz v1.2.0 snapshot**: official Hysteria 2 binary; `auth.type: command` → `user.sh` | `#19` `user.sh`, `install.sh:56` (clones ReturnFI/Hysteria2) |

Key finding: only `#9` (and `#7` in a different sense) does **not** run the official Hysteria 2 binary: `#9` embeds a locally patched sing-box. All other Hysteria deployments wrap the official core. `#7`, `#9` and `#17` are multi-core; `#17` is the only one that deploys several independent cores side by side.

## 3. Control plane vs data plane

| Repo | Control plane | Boundary mechanism | Privilege model |
|---|---|---|---|
| #1 | None (config file + CLI) | Local config / signals | Core runs as chosen user; firewall step needs root (Linux) |
| #2 | Node/Express panel + MongoDB + Redis; `cc-agent` Go RPC for Xray; SSH (`ssh2`) for Hysteria and bootstrap; external Go probes | SSH shell, agent HTTP RPC (token), Hysteria stats HTTP API, terminal WebSockets | Panel container; SSH root creds stored encrypted (CryptoJS); no host-key verification |
| #3 | FastAPI panel + Caddy + MongoDB; CLI → local root scripts; Go `user_auth` systemd service; `normalsub` aiohttp service | Local shell commands (`cli_api.py` Command enum), HTTP auth callback (`127.0.0.1:28262`), stats API, MongoDB | Panel, normalsub, Telegram bot and auth services run as **root** |
| #4 | Single Go binary: Gin HTTP + embedded Vue + cron + Hysteria process control | Direct config file write + process restart; HTTP auth callback forced to `127.0.0.1`; stats API | Runs Hysteria as child/own systemd unit; panel process needs filesystem/process rights |
| #5 | ASP.NET Core API + React SPA + SignalR; SQLite + YAML config; backend container | SSH to host → sudoers-restricted `ctl.sh` (restart/firewall/port/dashboard) | Backend container holds SSH key + single sudoers command; no root inside container |
| #7 | FastAPI + PostgreSQL + Redis/arq worker; React SPA | SSH with TOFU host-key pinning to provision nodes; sing-box JSON pushed; stats via v2ray API + arq health checks | SSH keys stored encrypted (Fernet; legacy key fallback); provisioning scripts run as root on nodes |
| #8 | Monolithic FastAPI `api.py` (4,546 lines) + PostgreSQL + standalone `auth.py` + Telegram bot/Mini App + node agent | HTTP heartbeat (`/api/node/heartbeat`), shared `NODE_API_KEY`, Paramiko `WarningPolicy` deploy/fix | Root install scripts; SSH passwords stored plaintext; fixed shared secrets |
| #9 | Single Go binary: Gin API + embedded Vue frontend + WS + cron; embedded sing-box | In-process: inbounds, users, stats, sessions; cluster nodes via v2 HTTP API with cert pinning; OTA update | Single binary; cluster tokens constant-time; SQLite 0700 |
| #17 | Rust CLI/TUI; manifest plan/apply; guard/autorecover cron | Systemd/OpenRC, iptables/nft, `apply::Executor` argv seam for `curl`/`openssl`/`systemctl` | Root for apply; explicit env gates (`ABOX_RS_ALLOW_LIVE=1`, `ABOX_RS_ALLOW_PROD_APPLY=1`); cron entries export them |
| #10 | Bash installer + single-file Python `ThreadingHTTPServer` panel on `0.0.0.0:18080` | Panel shells to `systemctl`/`fail2ban-client`; edits Hysteria config; traffic from stats API | Panel service runs as **root** |
| #11 | Single-host Bash wizard/modules compiled into one 5,159-line `hy2.sh` | Direct file/config writes, custom init, firewall tools, `crontab` | Core runs as root via `nohup setsid`; installer root |
| #12 | Bash interactive script | Direct writes + systemd `ExecStartPre`/`StopPost` NAT hooks | Service `User=root` |
| #13 | Bash CLI `h2` with state files | Direct config write + `systemctl restart`, ufw, sysctl; backup/restore on failure | Creates `hysteria` user; config group `hysteria`; CLI run as root |
| #15 | Bash menu script | Direct writes, `sed`, iptables, acme.sh, systemd | Root; `chmod 777` key/cert and `/root` traverse |
| #16 | 118-line Bash wrapper | Delegates to `get.hy2.sh`, writes YAML, systemctl | Root assumed (no EUID check) |
| #18 | Three ~700-line Bash menus | Direct writes, `sed`, iptables, acme.sh, systemd | Root; `chmod 777` key/cert; closed-source slowudp |
| #6 | Inherits `#3` + Telegram 2FA + external node SSH | Local scripts + heartbeat endpoints + Paramiko auto-install from external repo | Root services; plaintext tokens |
| #19 | Inherits Blitz v1.2.0 | Local scripts + `auth.type: command` (`user.sh`) | Root services |

Observations:
- The **most common control-plane mechanism is local shell execution with root privileges** (#3, #6, #10, #11–#16, #18, #19, and partially #4/#5 via child process or SSH). It is simple and brittle.
- Only `#2`, `#7`, `#9` have a real **remote node protocol**; `#8`/`#6` attempt one without proper trust; `#3`'s `nodes.json` is only a static list for subscription output.
- The cleanest privilege boundary is `#5` (container + one restricted sudoers command) and `#9` (in-process engine, single binary), though `#5`'s helper still executes privileged host operations.
- `#17` is the only repo with a **transactional apply abstraction** (`Executor` seam, `tx.rs`, `apply.rs`, openat2 `safe_open.rs`).

## 4. Reference architecture sketches

### 4.1 Single-node panel wrapping the official binary (#4, #5, #3/#6/#19)

```
 Admin browser / API client
          │ HTTPS (panel)
          ▼
 ┌───────────────────────────────┐        ┌─────────────────────────────┐
 │ Panel (Go / ASP.NET / Python) │──HTTP──▶│ Hysteria 2 core (official)  │
 │  - users, quota, expiry       │◀──stats─│  auth: http callback        │
 │  - subscription + QR          │        │  trafficStats HTTP API      │
 │  - scheduler (poll/kick)      │──kick──▶│  in-memory users/counters   │
 └───────┬───────────────────────┘        └──────────────┬──────────────┘
         │ DB (SQLite / Mongo / YAML)                     │ UDP/TCP
         ▼                                                ▼
   local persistence                                Clients (hy2 / Clash / sing-box)
   (#5: backend container ──SSH──▶ host ctl.sh ──▶ systemctl/ufw)
```

- Flow for every connection: client auth → core POSTs to callback → panel evaluates DB/quota/expiry → `{ok,id}` → core counts traffic per id → panel polls `/traffic?clear=true` → adds to user totals → disables + `/kick` when quota/expiry hit.
- Weak points in this family: traffic counters are in-memory (loss window = poll interval); static config panels (#5) cannot enforce quota at all; secrets often plaintext in DB/YAML; root services common.

### 4.2 Multi-node orchestration panel (#2, #7, #9)

```
                    ┌──────────────────────────────────────────┐
  Admin browser ───▶│ Control plane (panel API + UI + workers)│
                    │  DB: Mongo/Postgres/SQLite               │
                    │  queue/cache: Redis (not #9)             │
                    └───────┬───────────────┬──────────────────┘
                            │               │
              push config / │               │ pull/push cluster sync
              SSH or agent  ▼               ▼  (#9 v2 API + cert pin)
                 ┌────────────────┐   ┌────────────────┐
                 │ Node A         │   │ Node B         │
                 │ core + agent   │   │ core + agent   │
                 └───────┬────────┘   └───────┬────────┘
                         │ UDP/TCP            │
                         ▼                    ▼
                    Proxy clients / subscribers (HTTP subscription)
```

- `#2`: Hysteria nodes over SSH; Xray nodes via `cc-agent`; virtual nodes aggregate selectors/urltest; cascade chains publish exits via `vlessRoute`; subscriptions filter active nodes by group/assignment.
- `#7`: SSH provisioning with TOFU host-key pinning; nodes run sing-box; panel worker (arq) checks health and folds stats; Cloudflare DNS + ACME on nodes; MTProxy manager.
- `#9`: cluster nodes are peer panels; `nodeSync` reconciles users, sessions and IP limits; all data plane operations happen in-process (no SSH/agent for Hysteria); SQLite + WAL.
- Weak points: `#2` has no SSH host-key verification and stores SSH creds with weak CryptoJS KDF; `#7` is unlicensed (reference only), quota not re-pushed, no tests; `#8` (attempted multi-node) has critical auth and key-exfiltration flaws.

### 4.3 Embedded multi-protocol engine (#9, #7, #17)

- `#9`: sing-box libraries are compiled into the panel; local patches to Hysteria2 inbound add live user add/remove and per-user session kick; sharing this code with sing-box upgrades is a manual copy hazard (`SUI-07`).
- `#7`: sing-box is a separate binary on nodes built from source with `v2ray_api` for stats; the panel must ensure the right build (`ZP-07`).
- `#17`: several independent cores (Xray, sing-box, official hy2, shadowsocks-rust) run side by side on one host, driven by manifests and per-tag user registries.

### 4.4 Installer / bootstrap scripts (#10–#13, #15, #16, #18)

```
 curl|bash installer ──▶ detect OS/arch/IP ──▶ install core (get.hy2.sh or release)
        │                                              │
        ├─▶ generate cert (self-signed/ACME) ──▶ write config ──▶ firewall ──▶ systemd
        │                                                                        │
        └─▶ print links/QR or write client YAML/JSON/URI ◀── read config/state ◀┘
```

- `#11` is the most complete: modular sources built into one file, custom SysV/OpenRC init, 4-language i18n, real-core config validation, CI with shellcheck + client-binary validation + e2e container.
- `#13` has the best validation/permissions/rollback discipline for a small CLI.
- `#10`, `#12`, `#15`, `#16`, `#18` are single-file scripts with varying degrees of unsafe behavior (unpinned downloads, weak/default secrets, destructive firewall operations, `chmod 777`).
- `#8` is a panel repo whose installer is broken, so it belongs to archetype C but cannot be deployed as shipped.

## 5. Layered comparison

### 5.1 Persistence and state

| Repo | Store | Migrations | Notes |
|---|---|---|---|
| #1 | none | – | Stateless core; stats in memory |
| #2 | MongoDB (Mongoose) | none | + Redis sessions/cache; backups via `mongodump` |
| #3 | MongoDB `blitz_panel` | none | Installed **without auth**, localhost-bound (`BLZ-12`) |
| #4 | SQLite | ad-hoc `ALTER TABLE` per start | 2 tables, JSON structs, no versioning |
| #5 | SQLite `traffic` + JSON app config | `CREATE TABLE IF NOT EXISTS` | YAML Hysteria config is the user store |
| #7 | PostgreSQL 16 | Alembic, 11 revisions | + Redis 7 + arq |
| #8 | PostgreSQL | DDL in `init_db()` + try/except alters | default DB password `freelink_pass` |
| #9 | SQLite (GORM, WAL, `_txlock=immediate`, busy timeout 10 s) | GORM model + migration helpers | backup integrity tests |
| #10–#13, #15, #16, #18 | files (YAML/JSON/env) | none | state files often world-readable |
| #17 | JSON registries under `/etc/ddr` + ownership manifest | transactional apply | no DB |

### 5.2 Identity, sessions and authorization

| Repo | Admin auth | Session/token | 2FA | API tokens |
|---|---|---|---|---|
| #2 | bcrypt(12) + TOTP pending session | Redis session, HttpOnly, SameSite=strict, 24 h, no login-time ID regeneration | TOTP | Hashed scoped `ck_` keys, IP allowlist, per-key rate limit, expiry |
| #3 | unsalted SHA-256, `==` | cookie without flags, in-memory | none | static `API_TOKEN` plain `==`, full scope |
| #4 | unsalted SHA-224, default `sysadmin/sysadmin` | JWT HS256 24 h, ~80-bit secret | none | none |
| #5 | bcrypt single password | JWT HS256 24 h, no revocation | none | route-salt header (obscurity) |
| #7 | bcrypt | access JWT 120 min + refresh 7 d, no `jti`/revocation; tokens in localStorage | none | node tokens |
| #8 | unsalted SHA-256 legacy, plain `==` | DB session token in cookie/`?_t=` | Telegram Mini App (bypassable) | shared `NODE_API_KEY` |
| #9 | bcrypt + login guard + TOTP replay counter | signed HttpOnly/SameSite/Secure cookie, fingerprint invalidation, WS drop, SameOrigin CSRF | TOTP | API v2 tokens (constant-time, expiry, revoke, but unscoped & plaintext) |
| #10 | HTTP Basic shared password | none | none | subscription UUID path |
| #17 | no web layer | n/a | n/a | CLI root + env gates |
| #13 | no web layer | n/a | n/a | CLI root |
| #6 | `#3` + weak Telegram 2FA | as #3 | weak `random.randint` | as #3 |

### 5.3 Subscription path

| Repo | Delivery | Formats | Token model |
|---|---|---|---|
| #2 | `subscription.js` (3,875 lines) behind panel | URI, Clash, sing-box JSON, v2ray JSON, Xray profile, Happ, HTML | 64-bit token in URL, never rotates, optional IP/HWID gate |
| #3 | `normalsub` aiohttp service behind Caddy, port 28261 | URI list, sing-box JSON, HTML/QR | token tied to user; UA negotiation |
| #4 | Go handlers in panel | Clash, Shadowrocket, V2rayN base64, QR; NekoBox empty bug | `con_pass`-based path (`/hui/<conPass>`), no disabled/expiry check |
| #5 | none (single `hysteria2://` key + copy) | URI only | `user:pass` in key |
| #7 | FastAPI profile router | Clash YAML, v2ray base64 | subscription token, no rotation, no QR |
| #8 | FastAPI | Hy2 URI list + partial Clash | token path, plain `==` |
| #9 | `sub/` services + subscriber dashboard | link, json, clash, happ; UA detection; reserved/custom headers | per-user token, dashboard |
| #10 | panel `/token/h2.yaml` | single static Clash profile | UUID path, over HTTP in IP mode |
| #11 | generated files/links/QR | native, Mihomo, sing-box | none (static files) |
| #12 | printed links/QR | YAML/JSON/URI | none |
| #13 | printed URIs | `hy2://` | none |
| #17 | local files | `uri-list.txt` + base64 | none (filesystem only) |
| #6 | normalsub + branding | + announce/Happ/mport | inherits Blitz |
| #19 | older normalsub.py | older formats | inherits Blitz v1.2 |

### 5.4 Background work / scheduling

| Repo | Scheduler | Jobs |
|---|---|---|
| #2 | `node-cron` in API process + remote node crons | stats 5 min, health 1 min, cert rotation 5 min, snapshots, probes, HWID cleanup, backups, expiration (with boot catch-up + watchdog) |
| #4 | `robfig/cron` | traffic poll 30 s, kick sweep, traffic reset cron |
| #5 | .NET background poller | traffic poll 1 s → SQLite WAL; SignalR push 1 s |
| #3 | `schedule` library | traffic 1 min, backup 6 h, other tasks |
| #7 | `arq` worker (Redis) | `health_checks` cron + jobs |
| #9 | in-process cron + WS | stats, resets, scheduled reports |
| #11 | weekly crontab task + init script | core/stat checks |
| #17 | cron (guard, autorecover, ACME units) | recovery, guard, renewals |
| others | none or systemd timers via scripts | – |

### 5.5 Frontend and API surface

| Repo | Frontend | API style | Automation surface |
|---|---|---|---|
| #2 | EJS SSR + progressive JS, 3 locales, topology graph, WS terminal | REST + WS + MCP JSON-RPC + opt-in OpenAPI | very broad |
| #4 | Embedded Vue 3 SPA (Element Plus, Vite 4) | internal REST | none |
| #5 | React 19 + Vite + Tailwind + SignalR | minimal REST + SignalR hubs | Swagger dev only |
| #7 | React 18 + Vite + Tailwind + React Flow chain editor | FastAPI REST | REST only |
| #8 | Mini App + simple client HTML | FastAPI REST + WS + SSE | REST |
| #9 | Embedded Vue 3 + subscriber dashboard, 6 langs | REST v1/v2 + WS | API v2 + scheduled reports |
| #3 | Jinja2 templates + JS | REST (64 routes) + OpenAPI | static token |
| #10 | single-file Python HTML in `h2-panel.py` | form/GET handlers | none |
| #17 | TUI (Rust) + CLI | declarative CLI | `--plan/--apply` manifests |
| others | none | – | – |

### 5.6 Deployment and supervision

| Repo | Deployment artifacts | Service model |
|---|---|---|
| #1 | `Dockerfile`, GH workflows, releases | upstream binary; external installers |
| #2 | `Dockerfile`, compose (Caddy, Redis, Mongo, backend, updater), Dokploy/hub variants | containers + systemd `hysteria-server` on nodes |
| #3 | interactive root installer, systemd units, Caddy | panel + normalsub + telegram bot + auth services as root |
| #4 | `Dockerfile`, compose (alpine + nftables, host net, NET_ADMIN), `h-ui.service`, `install.sh` | single binary systemd or container |
| #5 | compose + backend/frontend Dockerfiles + nginx + `ctl.sh` + `install.sh` (~667 lines) | containers + acme.sh + sudoers helper |
| #7 | compose dev/prod, backend/frontend Dockerfiles | containers; nodes provisioned over SSH |
| #8 | none | bare-metal install script (broken) |
| #9 | `Dockerfile`, `Dockerfile.frontend-artifact`, compose, 4 workflows | single binary container or host |
| #10 | `h2.sh`, `h2_domain.sh`, `h2-panel.service`, `fail2ban.sh`, `uninstall.sh` | custom bash + systemd root panel |
| #11 | `install.sh`, 5,159-line generated `hy2.sh`, custom SysV/OpenRC init, rc.local, cron | root, `nohup setsid`, no systemd |
| #12 | single bash script | systemd `User=root` + ExecStartPre hooks |
| #13 | `install.sh` + `h2` | upstream `hysteria-server` unit + drop-in |
| #15 | 4 files | systemd + acme.sh cron |
| #16 | 3 files | `get.hy2.sh` systemd |
| #17 | Rust binary + GH workflows for signed mirrors/OTA | systemd/OpenRC + cron |
| #18 | 8 files, 3 menus | systemd + acme.sh cron |

## 6. Qualitative comparison (evidence-based)

Scores are relative judgments from the inspected source, not benchmarks: ◎ strong, ○ adequate, △ weak, ✕ absent/broken.

| Repo | Feature breadth | Security engineering (app) | Supply-chain integrity | Code quality / structure | Test maturity | Operational portability | Licence reuse |
|---|---|---|---|---|---|---|---|
| #1 | ○ (core) | ○ (protocol; stats API caution) | ◎ (upstream CI/releases) | ◎ modular Go | ◎ | ◎ (binaries, Docker) | ◎ MIT |
| #2 | ◎ | ○ | △ (CryptoJS, unpinned install scripts) | ○ large but organized | ○ (~55 scripts + Go tests) | ○ Docker-first | ◎ MIT |
| #3 / #6 / #19 | ○ | △ / ✕ (`#6` worse) | ✕/△ unpinned | △ script-heavy | ✕/△ | ○ systemd | ○ GPL-3.0 (family obsolete or unsafe; `#6` maintained) |
| #4 | ○ | △ (default creds, SHA-224, JWT) | △ unpinned binary download | ○ clean Go project | ✕ | ○ Docker/systemd | ○ GPL-3.0 |
| #5 | △ (no quota/subs) | △ (route salt, no limits, EOL) | △ unpinned | ○ clean .NET + React | ✕ | ◎ compose | ◎ MIT |
| #7 | ◎ | △ | △ (unpinned grpcurl/Telemt, CF token plaintext on nodes) | ○ FastAPI services | ✕ | ○ compose | ✕ unlicensed |
| #8 | ○ intended, many P/B | ✕ (critical auth/key leaks) | △/✕ | ✕ 4,546-line monolith | ✕ | △ install broken | ◎ MIT |
| #9 | ◎ | ◎ (login guard, CSRF, TOTP, sessions) | ○ (SHA256SUMS same-source) | ◎ modular + tests | ◎ 221 tests | ◎ single binary | ○ GPL-3.0 |
| #10 | △ | ✕ (default creds, HTTP Basic, root) | ✕ unpinned | △ 602-line stdlib panel | ✕ | ○ bash | ✕ unlicensed |
| #11 | ○ (single-host) | △ | △ unpinned entrypoint; good mimc checksum | ○ modular bash + i18n + tests | ○ 5 suites + CI | △ custom init | ○ GPL-3.0 |
| #12 | △ | △ (single shared password, no SAN) | ✕ unpinned binary | △ 634-line bash | ✕ | ○ multi-distro | ◎ MIT |
| #13 | △ | ○ for scope (validators, rollback, perms) | △ unpinned entrypoint | ○ clean bash CLI | ✕ | ○ | ◎ MIT |
| #15 | △ | ✕ (`chmod 777`, NAT flush) | ✕ | ✕ brittle sed | ✕ | △ 2023 | ✕ unlicensed |
| #16 | △ minimal | △ (default pw, hard-coded email) | ✕ | △ 118 lines | ✕ | ○ | ◎ MIT |
| #17 | ◎ (single host) | ◎ (signed OTA, openat2, tx) | ◎ signed mirrors | ○ large single-author Rust | ◎ | △ Linux only | ○ GPL-3.0 |
| #18 | △ | ✕ (`chmod 777`, NAT flush, closed slowudp) | ✕ | ✕ brittle sed | ✕ | △ 2024 | ✕ unlicensed |

## 7. Architectural lessons proven in source

Patterns worth carrying forward (design-level, with licence constraints noted):
1. **Single binary with embedded engine and UI** (`#9`) minimizes moving parts: no SSH, no callback hop, in-process stats, live session control, WS updates, backups and updates integrated. Cost: GPL-3.0, vendored engine patches, larger binary.
2. **HTTP auth callback + traffic/kick loop** (`#1` contract, implemented in `#2`, `#3`, `#4`) is the canonical way to add per-user quota/expiry to the official binary. It needs a hardened transport and fast, bounded decision logic.
3. **Frequent durable traffic polling** (`#5`, 1 s into SQLite WAL) is the only way to keep counter loss small when the core keeps stats in memory; `#9` avoids it by reading stats in-process.
4. **Transactional config apply with validation and rollback** (`#2 nodeSSH.js:432-469`, `#13 h2:130-159`, `#17 tx.rs/apply.rs`) prevents bricking a server on bad config; only `#17` makes it a general mechanism with plan/apply.
5. **Signed update chain** (`#17` Ed25519 OTA + monotonic seq + signed mirrors; `#9` SHA256SUMS + smoke test; `#2` HMAC-signed updater request) — `#17` is the strongest design, though single trust root is a noted risk.
6. **Host-key pinning for node SSH** (`#7` TOFU in `Server.host_key`) and **constant-time node tokens + cert pinning** (`#9`) are the right remote-trust primitives; `#2`, `#6`, `#8` show the failure modes.
7. **Login guard, session fingerprint invalidation, TOTP replay counter, CSRF SameOrigin** (`#9`) and **scoped hashed API keys + TOTP pending sessions** (`#2`) are the strongest app-security designs.
8. **Clean subscription handler layering** (`#9` `sub/` services with tests; `#2` broad format coverage) — format generation should be isolated and testable.
9. **CI that validates real client configs and e2e install** (`#11`) catches generator drift; `#9`/`#17`/`#1` demonstrate meaningful test depth.
10. **PostgreSQL + Alembic** (`#7`) is the only mature relational schema-evolution setup in the set.

Recurring architectural anti-patterns:
- Shelling out to root scripts from a web process (`#3`, `#6`, `#10`, `#4` child process, `#11`, `#15`, `#18`).
- Duplicating part of the core config schema without validation or versioning (`#2`, `#4`, `#5`, `#8`).
- In-memory traffic counters with long poll intervals and non-idempotent `clear=true` (`#2` 5 min, `#4` 30 s, `#3` 1 min).
- Unpinned download-and-execute at install/update time (nearly every script and several panels).
- Secrets in world-readable files, argv, logs, or subscription URLs (`#3`, `#8`, `#10`, `#11`, `#12`, `#13`, `#15`, `#18`).
- Destructive global firewall changes (`#15`, `#18`), overly broad rule deletion (`#12`).
- Default credentials with no forced change (`#4`, `#9`, `#10`, `#16`).
- Self-signed certificates without SAN forcing `insecure: true` (`#12`, `#13`, `#15`, `#18`).
- Telegram Mini App / query-string admin auth (`#6`, `#8`).
- Reference-only unlicensed codebases (`#7`, `#10`, `#15`, `#18`).

## 8. Notes on lineage architecture differences

- `#6 0xd5f/ANY` keeps Blitz's local-script architecture and MongoDB, replaces the Go auth callback with Python (losing constant-time comparison and adding no delay), adds Telegram 2FA, WireGuard and 3proxy managers, non-persistent port-hopping NAT, panel self-update via remote script, and node heartbeat/SSH auto-install depending on an external `0xd5f/any-node` repo.
- `#19 Odik3/Hysteria2` is a stale single-commit copy of Blitz v1.2.0 (auth via `command` → `user.sh`, older normalsub); it is architecturally a subset of `#3` with no unique components.
- `#15` is a Chinese rework of `#18`'s hy2 flow (file similarity ≈ 0.55) with the ACME `sni_hostIP` bug fixed, but it delegates core installation to an external Misaka-blog script rather than the vendored copy.

## 9. Limits of this comparison

- Runtime behavior (real memory use, throughput, failure recovery) was not measured; no binaries/scripts/containers were executed.
- Several repo reports marked open questions (for example `#6` parity of `config/hysteria.py` routes, `#11` realm/mimic schema assumptions, `#12` ACME acceptance by core, `#18` slowudp internals) that only dynamic testing could settle; they do not change the architectural classification.
- Scores reflect code as inspected at each default-branch HEAD on 2026-12-19 and will age.
