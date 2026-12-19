# Phase 2 — Dependency Analysis (18 Clones)

- Method: dependency manifests were read directly from each clone at default-branch `HEAD` via `git show HEAD:<path>` (read-only). **No dependency was installed, resolved, built or executed.** Versions are the declared constraints in the manifests at the inspected commit, not resolved versions (lockfiles exist for several repos and are noted).
- Scope: 18 cloned repositories; Blitz family (`#3`, `#6`, `#19`) listed separately because their manifests differ. `#14` UNAVAILABLE.
- Purpose: capture the technology stack, third-party runtime dependencies, pinning/integrity posture and licence exposure per repository, and identify cross-cutting dependency risks for the future platform.

## 1. Summary matrix

| # | Repo | Language / runtime | Manifests inspected | Lockfile in tree | Declared pinning style | External runtime dependencies (not in manifest) | Licence of repo |
|---|---|---|---|---|---|---|---|
| 1 | HyNetworks/hysteria | Go 1.26.0 (3 modules: `app`, `core`, `extras`) | `app/go.mod` (102 lines, 89 require), `core/go.mod` (24), `extras/go.mod` (47), `pyproject.toml` (tooling) | `go.sum` ×3 | exact module versions incl. pseudo-versions | geoip/geosite data download at runtime; none else | MIT |
| 2 | ClickDevTech/CELERITY-panel | Node ≥22 (server), Go 1.26 (`cc-agent`), Go 1.25.7 (`probe`) | `package.json` (v1.6.33), `cc-agent/go.mod`, `probe/go.mod` | `package-lock.json`, `cc-agent/go.sum` | semver ranges + lockfile; Go exact | MongoDB, Redis, Caddy or Greenlock, Docker (updater sidecar + socket), official Hysteria binary via `get.hy2.sh`, Xray binary via agent, probes | MIT |
| 3 | ReturnFI/Blitz | Python 3, Go 1.22 (auth callback), Bash | `requirements.txt` (40 lines, `==`), CI builds `user_auth.go` with `go mod init` + `go mod tidy` (no `go.mod`/`go.sum` tracked) | none for Python; Go deps resolved at CI time | exact Python pins; Go unpinned at build | MongoDB 8.0 (no auth), Caddy, official Hysteria binary via `get.hy2.sh`, geo data, sing-box (missing = broken) | GPL-3.0 |
| 4 | jonssonyan/h-ui | Go 1.21, embedded Vue 3 frontend | `go.mod` (70 lines, 61 require), `frontend/package.json` | `go.sum`, `frontend/pnpm-lock.yaml` | exact Go modules; frontend semver ranges + pnpm lock | official Hysteria binary auto-downloaded from `HyNetworks/hysteria` releases (no checksum); nftables/iptables; Docker/systemd | GPL-3.0 |
| 5 | SodiumCXI/hysteria2-dashboard | .NET 8 (C#), React 19 frontend | 4 `*.csproj` (`net8.0`), `frontend/package.json` | `frontend/package-lock.json`; no NuGet `packages.lock.json` | exact NuGet versions; frontend semver + lock | Docker/Compose, nginx, official Hysteria binary, acme.sh, host SSH + `ctl.sh` | MIT |
| 6 | 0xd5f/ANY | Python 3, Bash (Go source present but not used at runtime) | `requirements.txt` (32 lines, `==`) | none | exact Python pins (older than `#3`) | MongoDB, Caddy, official Hysteria binary, WireGuard tools, 3proxy (git clone + make), `certbot`, external `0xd5f/any-node` repo, sing-box (missing) | GPL-3.0 (`LICENSE`) despite README MIT |
| 7 | acidmiku/z_panel | Python 3, React 18 frontend, Go toolchain in Docker (builds sing-box) | `backend/requirements.txt` (16 lines, `==`), `frontend/package.json` | `frontend/package-lock.json` | exact Python pins; frontend semver + lock | PostgreSQL 16, Redis 7, sing-box `@v1.12.22` built from source, `grpcurl` (unsigned download), Telemt 3.3.18 binary (unsigned), Cloudflare API | UNLICENSED (reference only) |
| 8 | R3G1ST/FreeLink | Python 3 | `requirements.txt` (15 lines, all `>=` floors) | none | **lower-bound floors only** | PostgreSQL, official Hysteria binary via `get.hy2.sh`, Xray install script, dnsmasq, systemd | MIT |
| 9 | shenaba/2s-ui | Go 1.27.5 (CGO_ENABLED=1), embedded Vue 3 frontend | `go.mod` (229 lines, 220 require), `frontend/package.json` | `go.sum`, `frontend/package-lock.json` | exact Go modules; frontend semver + lock | none beyond the binary (engine embedded); Docker for deployment; runtime acme.sh auto-install | GPL-3.0 |
| 10 | georgetime1970/Hysteria2 | Bash, Python 3 stdlib panel | none (no manifest) | n/a | n/a (stdlib only) | official Hysteria binary via `get.hy2.sh`, curl, openssl, ufw, fail2ban, `ipget`/Cloudflare API, systemd | UNLICENSED |
| 11 | kaecho/Hi_Hysteria | Bash 4 (+ JSON i18n catalogs) | none (no manifest) | n/a | n/a | official Hysteria binary (`get.hy2.sh`/releases), `yq` (hard-coded `/usr/bin/yq`), openssl, curl/wget, firewall tools, Mimic deb (SHA-256 checked), sing-box/mihomo only for tests | GPL-3.0 |
| 12 | NedgNDG/hysteria2-install | Bash | none | n/a | n/a | official Hysteria binary from GitHub latest/tag (no checksum), curl, openssl, systemd, iptables/nftables, 5 package managers | MIT |
| 13 | SodiumCXI/hysteria2-installer | Bash | none | n/a | n/a | `get.hy2.sh` (unpinned), openssl, systemd, ufw, sysctl; bootstrap downloads `h2` from raw.githubusercontent (unpinned) | MIT |
| 15 | flame1ce/hysteria2-install | Bash | none | n/a | n/a | external Misaka-blog `install_server.sh` (unpinned), `get.acme.sh` (`--insecure`), openssl, iptables/ip6tables, netfilter-persistent, Caddy, `ipget.net`, systemd | UNLICENSED (vendored `install_server.sh` has SPDX MIT header) |
| 16 | missuo/Hysteria2 | Bash | none | n/a | n/a | `get.hy2.sh` (unpinned), openssl, systemd, curl, netstat | MIT |
| 17 | alariclin/A-Box | Rust 2021, MSRV 1.88, musl target | `Cargo.toml` (53 lines; `serde_json 1` alloc-only + `libc 0.2`) | `Cargo.lock` | exact lock; tiny dependency surface | system `curl`/`openssl`/`systemctl`/`iptables`/`nft` via argv; cores Xray/sing-box/hysteria/shadowsocks-rust from signed mirrors; dnscrypt-proxy; geo data; Wallos ACME | GPL-3.0-only |
| 18 | evozi/hysteria-install | Bash (3 menus) | none | n/a | n/a | modified `install_server.sh` fetched from own repo (unpinned), `get.acme.sh` (`--insecure`), openssl, iptables/ip6tables, netfilter-persistent, systemd, `ipget.net`, closed-source `slowudp` binary | UNLICENSED (vendored installers MIT/Aperture) |
| 19 | Odik3/Hysteria2 | Python 3, Bash (Blitz v1.2.0 snapshot) | `requirements.txt` (41 lines, `==`), `VERSION` = 1.2.0 | none | exact older Python pins | MongoDB, Caddy, official Hysteria binary (installed by upstream clone), `user.sh` command auth | GPL-3.0 |

## 2. Detailed manifest extracts

### 2.1 `#1` apernet/hysteria (MIT)
- Go workspace of three modules (`app`, `core`, `extras`), all `go 1.26.0`, with `replace` directives from `app` to local `core`/`extras`.
- `core/go.mod`: `github.com/apernet/quic-go v0.65.1-0.20261109005002-2895f039137a` (fork), `testify v1.12.1`, `goleak v1.3.0`, `golang.org/x/exp`, `x/time v0.15.0`; indirect `utls v1.8.2`, `klauspost/compress v1.20.2`, `qpack v0.6.0`, `x/crypto v0.54.0`, `x/net v0.57.0`.
- `extras/go.mod`: `expr-lang/expr v1.17.8`, `hashicorp/golang-lru/v2 v2.0.7`, `pion/stun/v3 v3.1.6`, `miekg/dns v1.1.73`, `txthinking/socks5`, `database64128/tfo-go/v2 v2.3.3`, `libp2p/go-nat`, `protobuf v1.36.11`, `x/crypto v0.54.0`.
- `app/go.mod` (89 requires): `caddyserver/certmagic v0.25.4`, `mholt/acmez/v3 v3.1.6`, `libdns` providers (`cloudflare 0.2.2`, `duckdns 0.3.0`, `gandi 1.1.0`, `godaddy 1.1.0`, `namecheap 1.0.0`, `njalla` pseudo-version, `porkbun 1.1.0`, `vultr/v2 2.0.4`), `sagernet/sing v0.8.12-...`, `sagernet/sing-tun v0.9.6`, `apernet/go-tproxy`, `spf13/cobra v1.10.2`, `spf13/viper v1.21.0`, `mdp/qrterminal/v3 v3.2.1`.
- All modules have `go.sum`; CI has 8 workflows (build-common, docker, experimental, master, release, scripts, test, autotag). `Dockerfile` present.
- Runtime: no managed external binaries; geo data is downloaded/updated per `geoUpdateInterval` (`extras/outbounds/acl/v2geo/load.go`, `app/internal/utils/geoloader.go`).
- Risk: low; upstream dependency hygiene is the best in the set. Note the custom `quic-go` fork is the most security-sensitive dependency (network-facing QUIC stack).

### 2.2 `#2` CELERITY-panel (MIT)
- Server `package.json` (`c3-celerity` v1.6.33, `engines.node >=22.0.0`):
  - Web/API: `express ^4.22.3`, `ejs ^3.1.9`, `helmet ^7.1.0`, `cors ^2.8.5`, `compression ^1.8.2`, `cookie-parser ^1.4.7`, `cookie ^0.7.2`, `express-session ^1.17.3`, `connect-redis ^7.1.0`, `express-rate-limit ^7.1.5`, `multer ^2.5.0`, `ws ^8.14.2`, `zod ^4.6.6`, `yaml ^2.3.4`.
  - Data: `mongoose ^8.24.10`, `ioredis ^5.3.2`, `@clickhouse/client ^1.23.1`, `@aws-sdk/client-s3 ~3.1111.0`.
  - Security/crypto: `bcryptjs ^2.4.3`, `otplib ^13.4.0`, `crypto-js ^4.2.0`, `@noble/post-quantum 0.7.1`.
  - Remote/TLS: `ssh2 ^1.15.0`, `@root/greenlock-express ^4.0.3`, `greenlock-manager-fs ^3.0.1`, `greenlock-store-fs ^3.2.2`, `node-cron ^4.2.1`, `winston ^3.11.0`, `qrcode ^1.5.4`, `axios ^1.20.0`, `dotenv ^16.3.1`.
  - Frontend/build: `esbuild 0.28.2`, `lightningcss-cli ^1.32.0`, `cytoscape 3.35.0`, `d3-geo`, `d3-selection`, `d3-zoom`, `topojson-client`, `world-atlas`, `country-flag-emoji-polyfill`.
- `cc-agent/go.mod` (Go 1.26): `xtls/xray-core v1.260327.1-0.20260710210335-64fada32b5b9`, `google.golang.org/grpc v1.83.2`, indirect `apernet/quic-go`, `cloudflare/circl v1.6.4`, `refraction-networking/utls`, `xtls/reality`, `juju/ratelimit`, `pires/go-proxyproto v0.15.0`, `golang.org/x/{crypto,net,sync,mod}`.
- `probe/go.mod` (Go 1.25.7): zero requires (stdlib only).
- Lockfiles: root `package-lock.json`, `cc-agent/go.sum`.
- External runtime: MongoDB, Redis, Caddy (Docker) or Greenlock; Docker socket for updater sidecar; `get.hy2.sh` and Xray binaries installed on nodes; Go probes (built from repo). No Python/other runtime.
- Risk: broad Node dependency tree (supply chain + npm ranges), `crypto-js` passphrase KDF is used for credential encryption (see security findings), no NuGet-equivalent lock concerns; Docker socket in updater is a runtime trust dependency.

### 2.3 `#3` ReturnFI/Blitz (GPL-3.0)
- `requirements.txt` (all `==`): `aiohttp==3.14.1`, `aiofiles==25.1.0`, `click==8.4.1`, `psutil==7.2.2`, `python-dotenv==1.2.2`, `schedule==1.2.2`, `requests==2.34.2`, `typing_extensions==4.15.0`, `pyTelegramBotAPI==4.34.0`, `qrcode==8.2`, `pypng==0.20220715.0`, `pillow==12.2.0`, `propcache==0.5.2`, `pymongo==4.17.0`, `hysteria2-api==0.1.3`, `fastapi==0.128.0`, `Jinja2==3.1.6`, `python-multipart==0.0.31`, `hypercorn==0.18.0`, `pydantic==2.12.5`, `pydantic-settings==2.12.0`, `annotated-types==0.7.0`, `certbot==5.6.0` (+ transitive pins in the same file).
- Go auth: `core/scripts/auth/user_auth.go` has **no `go.mod`/`go.sum`** in the tree. `.github/workflows/release.yml` runs `go mod init hysteria_auth`, `go mod tidy`, then builds for amd64/arm64 — transitive Go dependencies are resolved from the network at release time without a committed lock.
- Lockfile: none for Python; exact pins without hashes.
- External runtime: MongoDB 8.0 (installed from MongoDB repo, no auth), Caddy, official Hysteria binary via `get.hy2.sh`, geo data files, `mongosh`, `mongodump`/`mongorestore`, `iptables`, systemd.
- Risk: Python pins are exact (good) but unhashed; Go build is unpinned (bad); Caddy/MongoDB/Hysteria downloads unpinned at install/update.

### 2.4 `#4` jonssonyan/h-ui (GPL-3.0)
- `go.mod` (Go 1.21, 61 requires): `gin-gonic/gin v1.9.1`, `glebarez/sqlite v1.11.0` (pure-Go SQLite), `gorm.io/gorm v1.25.9`, `golang-jwt/jwt v3.2.2+incompatible`, `go-telegram-bot-api/telegram-bot-api/v5 v5.5.1`, `google/go-github/v39 v39.2.0`, `robfig/cron/v3 v3.0.1`, `shirou/gopsutil v3.21.11+incompatible`, `sirupsen/logrus v1.9.3`, `skip2/go-qrcode`, `spf13/cobra v1.8.1`, `natefinch/lumberjack.v2 v2.2.1`, `yaml.v3 v3.0.1`, `didip/tollbooth v4.0.2`, `go-playground/validator/v10 v10.14.0`.
- Frontend `package.json` (Vue `^3.2.45`, Element Plus `^2.3.1`, Pinia `^2.0.33`, vue-router `^4.1.6`, vue-i18n `9`, ECharts `^5.2.2`, axios `^1.3.4`, UnoCSS `^0.50.1`, Vite `^4.3.1`, TypeScript `^4.9.3`); `frontend/pnpm-lock.yaml` present.
- `go.sum` present.
- External runtime: Hysteria binary downloaded from `HyNetworks/hysteria` GitHub releases at startup/first init and on version switch without checksum (`util/hysteria2.go:15-72`); `nft`/`iptables` for port hopping; Docker image includes nftables; systemd unit.
- Risk: dependency versions are older (Go 1.21, Gin 1.9, JWT v3 legacy) relative to 2026; unpinned Hysteria binary download.

### 2.5 `#5` SodiumCXI/hysteria2-dashboard (MIT, archived/EOL)
- .NET 8 (`net8.0`) projects:
  - `API`: `Swashbuckle.AspNetCore 6.6.2`, project refs to Application/Infrastructure.
  - `Application`: `BCrypt.Net-Next 4.1.0`, `Microsoft.AspNetCore.Authentication.JwtBearer 8.0.26`.
  - `Infrastructure`: `Microsoft.Data.Sqlite 8.0.26`, `SQLitePCLRaw.bundle_e_sqlite3 2.1.14`, `SSH.NET 2026.0.0`, `YamlDotNet 17.0.1`.
  - `Domain`: no packages.
- Frontend `package.json`: React `^19.2.4`, `react-dom ^19.2.4`, Vite `^8.0.1`, TypeScript `^6.0.3`, Tailwind `^4.2.2`, `@microsoft/signalr ^10.0.0`, `axios ^1.16.0`, `i18next ^26.3.0`, `react-i18next ^17.0.8`, `react-router-dom ^7.13.2`, `lucide-react ^1.14.0`, `@base-ui/react ^1.4.1`, `shadcn ^4.7.0`, `class-variance-authority`, `tailwind-merge`.
- Lockfile: `frontend/package-lock.json`; no NuGet lock file in tree (exact versions in csproj).
- External runtime: Docker/Compose, nginx, official Hysteria binary (installed on host), `acme.sh` (Let's Encrypt short-lived IP certificate), host SSH + restricted `ctl.sh`, UFW.
- Risk: .NET and npm packages are current; project archived/EOL (no future security updates); acme.sh and Hysteria downloads unpinned.

### 2.6 `#6` 0xd5f/ANY (GPL-3.0 per LICENSE)
- `requirements.txt` (all `==`, older than `#3`): `aiohttp==3.13.3`, `aiofiles==25.1.0`, `click==8.3.1`, `psutil==7.2.1`, `python-dotenv==1.2.1`, `schedule==1.2.2`, `requests==2.32.5`, `typing_extensions==4.15.0`, `pyTelegramBotAPI==4.29.1`, `qrcode==8.2`, `pypng==0.20220715.0`, `pillow==12.1.0`, `propcache==0.4.1`, `pymongo==4.15.5`, `hysteria2-api==0.1.3`, `fastapi==0.128.0`, `Jinja2==3.1.6`, `paramiko==3.5.0`, `python-multipart==0.0.21`, `hypercorn==0.18.0`, `pydantic==2.12.5`, `pydantic-settings==2.12.0`, `annotated-types==0.7.0`, `certbot==5.2.2`.
- No lockfile; Go auth source present byte-identical to `#3` but runtime switched to Python (`user_auth.py`), so the Go build path is not exercised.
- External runtime: MongoDB, Caddy, official Hysteria binary, WireGuard userspace tools, `3proxy` built from unpinned git clone/`make`, `certbot`, external `0xd5f/any-node` repository, sing-box (missing = broken).
- Risk: exact Python pins but older patch levels than `#3`; `paramiko` added for SSH auto-install; numerous unpinned external components.

### 2.7 `#7` acidmiku/z_panel (UNLICENSED — reference only)
- `backend/requirements.txt` (all `==`): `fastapi==0.115.5`, `uvicorn[standard]==0.32.1`, `sqlalchemy[asyncio]==2.0.36`, `asyncpg==0.30.0`, `alembic==1.14.0`, `pydantic==2.10.3`, `pydantic-settings==2.6.1`, `python-jose[cryptography]==3.3.0`, `bcrypt==4.2.1`, `python-multipart==0.0.20`, `httpx==0.28.1`, `asyncssh==2.18.0`, `arq==0.26.1`, `redis==5.2.1`, `cryptography==44.0.0`, `PyYAML==6.0.2`.
- Frontend `package.json`: React `^18.3.1`, Vite `^6.0.5`, TypeScript `^5.7.2`, Tailwind `^3.4.16`, `@xyflow/react ^12.10.1`, `@tanstack/react-query ^5.62.7`, `axios ^1.7.9`, `react-router-dom ^6.28.0`, `lucide-react ^0.468.0`, Radix UI components, `class-variance-authority`, `tailwind-merge`, `date-fns`, `clsx`. `frontend/package-lock.json` present.
- Infrastructure: PostgreSQL 16, Redis 7, backend Docker image builds sing-box `@v1.12.22` from source with `with_v2ray_api`; `grpcurl` and Telemt `3.3.18` downloaded unsigned at runtime (`ZP-05`); Cloudflare API.
- Risk: exact Python pins; unpinned binaries on nodes; licence prohibits reuse.

### 2.8 `#8` R3G1ST/FreeLink (MIT)
- `requirements.txt` (15 lines, **all lower-bound `>=`**, no upper bounds, no lockfile): `fastapi>=0.100.0`, `uvicorn>=0.23.0`, `pyyaml>=6.0`, `requests>=2.28.0`, `psutil>=5.9.0`, `python-telegram-bot>=20.0`, `paramiko>=3.0.0`, `qrcode[pil]>=7.0`, `python-multipart>=0.0.5`, `aiofiles>=23.0`, `psycopg2-binary>=2.9.0`, `python-dotenv>=1.0.0`, `bcrypt>=4.0.0`, `slowapi>=0.1.8`, `cryptography>=41.0.0`.
- External runtime: PostgreSQL, official Hysteria binary via `get.hy2.sh`, Xray install script, dnsmasq, systemd units (`save_traffic`, `online_detector`, etc. not installed by `install.sh`).
- Risk: highest dependency-reproducibility risk among Python projects (floors only → arbitrary future major versions); unpinned remote installers.

### 2.9 `#9` shenaba/2s-ui (GPL-3.0)
- `go.mod`: `go 1.27.5`, module `github.com/shenaba/2s-ui`, 220 requires. Notable: `sagernet/sing-box v1.14.9` (with local patched protocol copies under `core/protocol/`), `sagernet/quic-go v0.66.0-sing-box-mod.1`, `sagernet/sing v0.9.7-...`, `sagernet/sing-mux`, `caddyserver/certmagic v0.25.6`, `gin-gonic/gin v1.12.0`, `gin-contrib/sessions v1.1.4`, `gin-contrib/gzip v1.2.10`, `coder/websocket v1.8.16`, `go-chi/chi/v5 v5.5.0`, `go-telegram/bot v1.31.1`, `robfig/cron/v3 v3.0.1`, `pires/go-proxyproto v0.16.0`, `refraction-networking/utls v1.8.2`, `anytls/sing-anytls v0.0.13`, `enfein/mieru/v3 v3.40.0`, `gofrs/uuid/v5 v5.5.1`, `op/go-logging`.
- `go.sum` (671 lines) and `frontend/package-lock.json` present. CGO required (`Dockerfile:7-47`).
- Frontend: Vue `^3.5.47`, Vite `^8.4.2`, TypeScript `^6.0.3`, Pinia `^4.1.0`, vue-router `^5.7.0`, vue-i18n `^11.4.29`, ECharts `^6.1.0`, notivue, qrcode.vue, axios `^1.22.0`, yaml `^2.9.1`, Fontsource packages, ESLint 10, vue-tsc.
- External runtime: none required beyond the binary; Docker optional; ACME/acme.sh auto-install at runtime (not pinned, `SUI-08`).
- Risk: very large Go module graph (220 deps) with a vendored/patched engine (`SUI-07`); strong lock/CI discipline (221 tests, 4 workflows).

### 2.10 `#10` georgetime1970/Hysteria2 (UNLICENSED)
- No manifest; pure Bash (`h2.sh`, `h2_domain.sh`, `fail2ban.sh`, `uninstall.sh`) + Python 3 stdlib `h2-panel.py` (`ThreadingHTTPServer`), plus systemd unit.
- External runtime: `get.hy2.sh` (unpinned), `fail2ban.sh` from own repo (unpinned fetch), curl, openssl, ufw, fail2ban, systemd, `chattr`, Cloudflare DNS API, GitHub releases proxy for client downloads.
- Risk: no dependency manifest to audit; runtime downloads dominate.

### 2.11 `#11` kaecho/Hi_Hysteria (GPL-3.0)
- No manifest; Bash 4 + JSON i18n catalogs; build concatenates `server/src/*.sh` into `server/hy2.sh` (5,159 lines).
- External runtime: official Hysteria binary via `get.hy2.sh`/releases (unpinned), `yq` (hard-coded `/usr/bin/yq`; CI downloads it without checksum — `HIH-08`), openssl, curl/wget (`--no-check-certificate` path — `HIH-05`), firewall tools, Mimic `.deb` (SHA-256 verified in `23-mimic.sh:18-160`), systemd/OpenRC, crontab.
- Test-only dependencies: `mihomo` and `sing-box` in CI to validate generated client configs (`.github/workflows/ci.yml`).
- Risk: no pinned manifest; unpinned entrypoint and `yq`; Mimic is the only checksum-verified external binary.

### 2.12 `#12` NedgNDG/hysteria2-install (MIT)
- No manifest; single 634-line Bash script.
- External runtime: official Hysteria binary from GitHub `latest`/tag (no checksum — `NDG-03`), curl, openssl, systemd, iptables/nftables, 5 package managers (apt/dnf/yum/pacman/zypper per report `24-70`).
- Risk: no pinned artifact verification; otherwise minimal dependency footprint.

### 2.13 `#13` SodiumCXI/hysteria2-installer (MIT)
- No manifest; `h2` (487 lines) + `install.sh` (19 lines).
- External runtime: `get.hy2.sh` (unpinned — `SOD-01`), openssl, systemd, ufw, sysctl; bootstrap downloads `h2` from `raw.githubusercontent.com` without checksum; `h2 update` re-downloads `get.hy2.sh` and `h2`.
- Risk: tiny footprint and strict shell practices, but entrypoint/update trust is unpinned.

### 2.14 `#15` flame1ce/hysteria2-install (UNLICENSED)
- No manifest; 4 files.
- External runtime: `wget -N` of `Misaka-blog/hysteria-install/main/hy2/install_server.sh` and execution (unpinned third-party fork — `FLM-02`, `FLM-08`), `get.acme.sh` with `--insecure`, openssl, iptables/ip6tables/netfilter-persistent, Caddy, `ipget.net` HTTP check, systemd, crontab.
- Vendored `install_server.sh` (1,049 lines, MIT/Aperture upstream) is not invoked by `hysteria.sh`.
- Risk: highest supply-chain risk alongside `#18`; dated (2023).

### 2.15 `#16` missuo/Hysteria2 (MIT)
- No manifest; `hy2.sh` (118 lines) + README + LICENSE.
- External runtime: `get.hy2.sh` (unpinned — `MSH-03`), openssl, systemd, curl, netstat, port 80 reachability.
- Risk: minimal but completely unpinned.

### 2.16 `#17` alariclin/A-Box (GPL-3.0-only)
- `Cargo.toml`: edition 2021, `rust-version = "1.88"`, `name = "abox-rs"`, version `0.1.204`, build `2026-12-19-rust-v204`; dependencies only `serde_json = { version = "1", default-features = false, features = ["alloc"] }` and `libc = "0.2"`; release profile `opt-level = "s"`, `lto = "fat"`, `codegen-units = 1`, `strip = "symbols"`; feature `fault-injection`. `Cargo.lock` present.
- External runtime (by design via argv, no shell): system `curl`, `openssl`, `systemctl`, `iptables`, `nft`; downloaded artifacts: Xray, sing-box, official Hysteria 2, shadowsocks-rust from **Ed25519-signed mirrors** with rollback-protected metadata (`ABX-01`), dnscrypt-proxy, geoip/geosite data, Wallos ACME.
- Risk: lowest manifest-level dependency risk (2 crates); trust is concentrated in the system toolchain (`PATH` resolution as root — `ABX-04`) and the single OTA signing key (`ABX-02`).

### 2.17 `#18` evozi/hysteria-install (UNLICENSED)
- No manifest; 8 files (hy2/hy1/slowudp menus + modified `install_server.sh` copies).
- External runtime: `install_server.sh` fetched via `wget -N` from `raw.githubusercontent.com/evozi/hysteria-install/main/...` and executed (unpinned — `EVO-03`), `get.acme.sh` with `--insecure`, openssl, iptables/ip6tables/netfilter-persistent, systemd, `ipget.net`, **closed-source `slowudp` binary** downloaded from Evozi's GitHub releases (`EVO-04`).
- Risk: unauditable binary + unpinned scripts.

### 2.18 `#19` Odik3/Hysteria2 (GPL-3.0, dormant)
- `requirements.txt` (41 lines, all `==`, Blitz v1.2.0 era): `aiohttp==3.11.11`, `click==8.1.8`, `psutil==6.1.1`, `pyTelegramBotAPI==4.26.0`, `python-dotenv==1.0.1`, `qrcode==8.0`, `requests==2.32.3`, `pillow==11.1.0`, `fastapi==0.115.6`, `Jinja2==3.1.5`, `pydantic==2.10.5`, `python-multipart==0.0.20`, `hypercorn==0.17.3`, `pydantic-settings==2.7.1`, `certbot==3.1.0`, etc.
- No lockfile. External runtime: MongoDB, Caddy, official Hysteria binary via `install.sh:56` cloning `https://github.com/ReturnFI/Hysteria2`, `user.sh`.
- Risk: stale pins (older FastAPI/aiohttp/Pillow than `#3`); dormant since 2025-02.

## 3. Cross-cutting dependency findings

### 3.1 Pinning and reproducibility
| Group | Repos | Assessment |
|---|---|---|
| Exact manifests + lockfiles | `#1` (go.sum), `#2` (npm lock + go.sum), `#4` (go.sum + pnpm lock), `#5` (npm lock; NuGet exact), `#7` (exact pip + npm lock), `#9` (go.sum + npm lock), `#17` (Cargo.lock) | Good to strong; `#5` lacks NuGet lock, `#2`/`#7` npm lock present |
| Exact Python pins without hashes, no lock | `#3`, `#6`, `#19` | Reproducible at top level; no artifact hashes; `#3`/`#6` Go auth build resolves modules at CI time (`go mod init`/`go mod tidy`, no `go.mod` committed) |
| Lower-bound floors only | `#8` | **Weakest**: future installs can pull breaking/insecure majors |
| No manifest (Bash) | `#10`–`#13`, `#15`, `#16`, `#18` | Dependencies are whatever the script downloads at run time |
| Tiny locked set | `#17` | Best manifest-level posture |

### 3.2 External binaries and supply chain
Unpinned download-and-execute patterns found (source-cited in per-repo reports):
- `get.hy2.sh` executed via `curl | bash` / `bash <(curl ...)` with no checksum: `#3` (`BLZ-09`), `#6` (`ANY-12`), `#10` (`GEO-05`), `#11` (`HIH-01`/`HIH-05`), `#12` (`NDG-03`), `#13` (`SOD-01`), `#16` (`MSH-03`), `#18` (`EVO-03`), `#15` (`FLM-02` via external repo), `#2` node setup (`nodeSetup.js:797-1042`), `#8` (`FL-12`).
- Hysteria binary auto-download without checksum: `#4` (`util/hysteria2.go:15-72`).
- Panel self-update via remote script: `#3` (`update.py`), `#6` (`upgrade2.sh` — `ANY-09`), `#8` (`git pull` + `pip install` — `FL-11`).
- Third-party binary downloads: `#7` `grpcurl` + Telemt (`ZP-05`), `#6` 3proxy build from git (`ANY-05`), `#18` closed-source `slowudp` (`EVO-04`), `#15` external Misaka installer (`FLM-08`).
- Checksum/signature-verified exceptions: `#1` (upstream CI), `#2` updater HMAC request (`UPDATER_SECRET ≥32`), `#9` SHA256SUMS + smoke test (`SUI-04` same-origin caveat), `#11` Mimic deb SHA-256 (`23-mimic.sh`), `#17` Ed25519-signed OTA + signed mirrors (`ABX-01`).
- Runtime dependency on host tooling: `#5` `ctl.sh` via SSH/sudoers; `#11` hard-coded `/usr/bin/yq`; `#17` system `curl`/`openssl`/`systemctl`/`iptables`/`nft` via `PATH` (`ABX-04`); `#10` `fail2ban-client`/`systemctl` from a root Python panel; `#3` `mongosh` interpolation (`BLZ-07`).

### 3.3 Services and data stores
| Dependency | Used by | Licence note / operational note |
|---|---|---|
| MongoDB | `#2`, `#3`, `#6`, `#19` | Server is SSPL-licensed (not OSI); `#3` installs without auth (`BLZ-12`); `#2` uses Mongoose without migrations |
| Redis | `#2`, `#7` | Recent Redis releases are RSALv2/SSPL dual-licensed; used for sessions/cache/queues |
| PostgreSQL | `#7`, `#8` | `#7` has Alembic migrations; `#8` default password `freelink_pass` |
| SQLite | `#4`, `#5`, `#9` | Embedded; `#9` uses WAL + busy timeout + GPL-3.0 engine; `#4` pure-Go `glebarez/sqlite`; `#5` `Microsoft.Data.Sqlite` |
| Caddy | `#2`, `#3`, `#6` | Reverse proxy / automatic TLS |
| nginx | `#5`, `#9` | TLS front for panel |
| acme.sh | `#5`, `#10`, `#15`, `#18`, `#9` (auto-install) | `#15`/`#18` invoke with `--insecure`; `#9` auto-installs unpinned |
| sing-box | `#7` (v1.12.22), `#9` (v1.14.9 embedded/patched) | GPL-3.0 (plus additional terms in upstream versions) — licence obligation if embedded/linked; `#7`/`#9` code cannot be copied into a permissive product without GPL compliance |
| Xray-core | `#2` (`cc-agent`), `#8` (install script), `#17` (mirror) | MPL-2.0; `#2` pins a pseudo-version; `#8` uses unpinned install script |
| Docker | `#1`, `#2`, `#4`, `#5`, `#7`, `#9` | `#2` updater needs Docker socket; `#4` runs host network + NET_ADMIN |
| `get.hy2.sh` / official Hysteria binary | most installers and panels | Upstream MIT project, but the fetch/exec path is unverified in most consumers |

### 3.4 Licence exposure of dependencies (for reuse decisions)
- **GPL-3.0 code in the dependency graph**: `#9` embeds sing-box (GPL-3.0) and links it into the panel binary → distributing a derivative requires GPL-3.0 compliance. `#7` builds sing-box separately (still GPL-3.0 for the binary, with corresponding-source obligations), and the panel itself is unlicensed (no reuse). `#17` is GPL-3.0-only.
- **Unlicensed repos**: `#7`, `#10`, `#15`, `#18` — reference only; no code or snippets may be copied. `#15`/`#18` contain vendored MIT `install_server.sh` files (upstream Aperture/Misaka lineage) but the surrounding project has no licence.
- **MIT repos** (`#1`, `#2`, `#5`, `#8`, `#12`, `#13`, `#16`): reusable with attribution; `#8` is MIT per `LICENSE` though README claims are inconsistent, and its security state makes reuse unwise without rewrite.
- **GPL-3.0 repos** (`#3`/`#6`/`#19`, `#4`, `#9`, `#11`, `#17`): code reuse triggers GPL-3.0 obligations for the combined work; design ideas and protocol behaviour are not restricted.
- **Third-party licence notes**: MongoDB server SSPL and Redis RSALv2/SSPL are not OSI-approved and impose obligations if offered as a managed service; Xray-core is MPL-2.0 (file-level copyleft); Caddy is Apache-2.0; certmagic Apache-2.0; `github.com/apernet/quic-go` is a fork of quic-go (MIT); `@noble/post-quantum` MIT; `otplib` MIT; `ssh2` MIT.

### 3.5 Version-currency observations (as declared at inspection)
- `#4` and `#8` carry the oldest Go/Python floors (`go 1.21`, `fastapi>=0.100`); `#19` pins 2024-era packages (FastAPI 0.115.6, aiohttp 3.11.11, Pillow 11.1.0) and is dormant.
- `#2`, `#5`, `#9`, `#7` frontends are on current major toolchains (Vite 8, TypeScript 6, Vue 3.5, React 19) while `#4` stays on Vite 4 / Vue 3.2 / TS 4.9.
- `#1`, `#9`, `#2` (cc-agent), `#7`, `#5`, `#3` show active 2026 dependency bumps; `#12`–`#16`, `#18` have no manifest and cannot be audited by version.
- Several manifests pin forks/pseudo-versions (`apernet/quic-go`, `sagernet/quic-go`, `xtls/xray-core` pseudo-version in `#2`, `sagernet/sing` pseudo-versions in `#1`/`#9`); these are legitimate but must be tracked for upstream security patches.

### 3.6 Recommendations implied by dependency evidence (design-level)
1. Pin all runtimes with lockfiles and verify artifact hashes (Python `--require-hashes` or a lock tool; Go `go.sum` committed; npm/pnpm lock; Cargo.lock; NuGet lock file).
2. Never resolve build dependencies ad hoc in CI (the `#3` `go mod init`/`go mod tidy` pattern); commit module files and vendor or mirror dependencies for release builds.
3. Download every runtime binary (Hysteria core, agents, geo data, acme.sh, helper tools) from an immutable version with SHA-256 or signature verification; prefer signed metadata with rollback protection (`#17` model) or same-release checksum + smoke test (`#9`) as a minimum.
4. Avoid embedding GPL-3.0 engines (sing-box) in a proprietary binary; if used, run as a separate process with clear licence compliance, and prefer the MIT official Hysteria 2 core as the primary data plane.
5. Keep the runtime dependency surface small and explicit (the `#17` two-crate model is the extreme); treat system binaries invoked as root (`curl`, `openssl`, `iptables`, `systemctl`) as dependencies that must be resolved by absolute path or validated `PATH`.
6. Evaluate data-store licences (MongoDB SSPL, Redis RSALv2/SSPL) against the product's distribution model before adopting them; PostgreSQL and SQLite are the permissive-safe choices seen in the set.
