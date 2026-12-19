# Technical Report #11 - `kaecho/Hi_Hysteria`

Phase 2 source-code analysis. 84 tracked files: Bash management tool built from modules `server/src/*.sh` (00-header … 90-main) assembled by `scripts/build.sh` into single-file `server/hy2.sh` (5,159 lines, committed artifact, CI-enforced sync), launcher `server/install.sh` (243 lines), i18n JSON catalogs `server/i18n/{en,zh,fa,ru}.json` (546 keys each), 5 test scripts (`server/test_*.sh`, 1,455 lines total), 4-language READMEs and docs `md/` (incl. `md/logs.md` 272 lines), CI workflows `ci.yml` (121 lines) / `release.yml` (53 lines). Default-branch `HEAD` `649ae47` (2026-08-23, `release: ver1.20 — follow GitHub redirects for hysteria latest version`, 63 commits, tag `ver1.20`; also branch `v1` for Hysteria 1). Static inspection only; no code executed.
Licence: **GPL-3.0** (`LICENSE:1-2`), README reiterates GPL (`README_en.md:63`).

## 1. Architecture

| Layer | Technology | Evidence |
|---|---|---|
| Form factor | Single-host SSH TUI ("hihy" command) written in Bash; source split into ordered modules, concatenated to `server/hy2.sh`; installed as `/usr/bin/hihy` by `server/install.sh` | `scripts/build.sh:1-67`, `server/install.sh:1-11,223-238` |
| Core | Official Hysteria 2 binary downloaded from GitHub releases (latest tag via redirect/API), installed as `/etc/hihy/bin/appS` (renamed); Hysteria 1 branch (`v1`) optional at install | `server/src/50-core.sh:1-120`, `server/src/30-version.sh:1-30`, `server/install.sh:103-113,180-238` |
| Service manager | **No systemd unit**: custom SysV-style script `/etc/rc.d/hihy` (symlinked `/etc/init.d/hihy`) using `setsid`/`nohup`, PID file `/var/run/hihy.pid`, logs `/etc/hihy/logs/hihy.log`; OpenRC script for Alpine; `/etc/rc.local` entry; `crontab` entry `15 4 * * 1 hihy cronTask` | `server/src/55-service.sh:58-80,160-255,300-315`, `server/src/25-system.sh:40-70` |
| Config | `/etc/hihy/conf/config.yaml` generated through `addOrUpdateYaml` (yq-based); `/etc/hihy/conf/backup.yaml` stores UI choices; `/etc/hihy/acl/acl.txt`; certs under `/etc/hihy/cert/`, CA cert + client configs under `/etc/hihy/result/` | `server/src/20-net-yaml.sh:164-215`, `server/src/45-wizard.sh:1064-1449` |
| Protocols/features | Hysteria2 with password auth; all 3 masquerade modes (string/proxy/file, default mikutap download); Salamander/Gecko obfs; Brutal or `congestion.type` (bbr/reno) with `bbrProfile`; QUIC window auto-tuning from BDP; `bandwidth.disableLossCompensation`; `ignoreClientBandwidth`; ACL file + domain block; sniff; outbounds direct/v4_only/v6_only + SOCKS5/WARP; **Realm** (P2P hole punching, STUN config, port mapping, optional relay via WARP/CF); **ECH** (keypair generation, `ech.keyPath`, `ech.config` in client); **Mimic** (TCP disguise, kernel ≥ v2.12.0, auto-installs mimic + DKMS module with `.sha256` check); port hopping (`listen: :port,start-end` native); `tls.sniGuard`; `speedTest: true` | `server/src/45-wizard.sh:1064-1348`, `server/src/22-ech.sh:1-68`, `server/src/23-mimic.sh:1-160`, `server/src/85-actions.sh:210+` |
| Certificates | ACME HTTP-01 (opens port 80), ACME DNS-01 (cloudflare/duckdns/gandi/godaddy/vultr tokens), self-signed CA+leaf for arbitrary domain (RSA 2048, SAN DNS, 3650 days, CA cert exported to `/etc/hihy/result`), local cert/key files; pinSHA256 computed | `server/src/45-wizard.sh:1187-1293` |
| Client config generation | Native Hysteria YAML, Mihomo/Clash YAML, sing-box JSON (modules 70-76), QR code, subscription link/url file | `server/src/70-client-common.sh`, `72-client-native.sh`, `74-client-mihomo.sh`, `76-client-singbox.sh` |
| Stats | Queries core `trafficStats` REST API: `/traffic`, `/online`, `/dump/streams` (parsed with yq/awk) | `server/src/80-stats.sh:40-187` |
| i18n | 4 languages (en/zh/fa/ru), JSON catalogs downloaded to `/etc/hihy/i18n/hy2.sh.<lang>.json`, persisted in `/etc/hihy/conf/i18n.conf`; validate/extract scripts; `install.sh` language prompt + `--lang`/`--auto` | `server/install.sh:1-243`, `scripts/i18n-validate.sh`, `scripts/i18n-extract.sh`, `server/src/10-i18n.sh` |
| Firewall | iptables/nftables (Alpine), netfilter-persistent, firewalld, ufw; rules tagged `allow <proto>/<port>(hihysteria)` and removed on uninstall | `server/src/60-firewall.sh:36-215` |
| Tests / CI | `test_build.sh` (artifact sync), `test_bootstrap_install.sh`, `test_install_recovery.sh`, `test_auto_config.sh`, `test_client_config.sh` (487 lines; validates generated client configs with real **mihomo** and **sing-box** binaries), CI shellcheck `-S error`, i18n validation, e2e install/restart/uninstall in `debian:12` Docker with `NET_ADMIN`; release workflow | `.github/workflows/ci.yml:1-121`, `.github/workflows/release.yml`, `server/test_*.sh` |

## 2. Execution flow

### 2.1 Installer and update
- `server/install.sh` resolves language (`--lang=xx`, `--lang xx`, `--auto`), persists `/etc/hihy/conf/i18n.conf`, downloads i18n JSON and the `hy2.sh` (Hysteria 2) or `v1` branch script via `wget --no-check-certificate`/`curl` to a temp file then atomically `mv` to `/usr/bin/hihy` (`server/install.sh:53-100,180-238`); then executes `hihy` (or `hihy autoinstall` in auto mode).
- Self-update `hihyUpdate` compares `hihyV` (line 2 of artifact, enforced by build script) to latest GitHub tag, re-downloads via `installHihyScriptFromRemote` (temp + atomic replace, no checksum), clears version cache (`server/src/85-actions.sh:2-26`, `scripts/build.sh:14-24`).
- Core update `updateHysteriaCore` compares local vs latest tag, stops service, downloads `hysteria-linux-<arch>` to temp, checks **ELF magic `7f454c46`** (no checksum/signature), atomic replace, restarts if previously running (`server/src/50-core.sh:76-120`).
- Install state machine: `classifyInstallState` / `markInstallFailed` / `recoverPartialInstallState` clean up partial installs and keep launcher installed early (`server/src/55-service.sh:257-319`, tests `test_install_recovery.sh`, `test_bootstrap_install.sh`).

### 2.2 Configuration wizard and validation
- `collectHysteriaConfig` (1,455-line module; interactive wizard) prompts port (free UDP port detection via `ss`), congestion mode (Brutal with up/down Mbps or BBR/Reno), delay for BDP calc, obfs, masquerade, certificate method, DNS provider tokens, ECH, Mimic, port hopping, Realm (`server/src/45-wizard.sh:100-910`, `autoHysteriaConfig` for `HIHY_AUTO_*` env at `961-1024`).
- `writeHysteriaConfig` (`1064-1449`):
  - Brutal: computes `CRW = delay * download * 1e6 / 1000 * 2`, `SRW = CRW/5*2`, maxima ×1.5; sets `bandwidth.up/down` (server up = client download, inverted) and QUIC windows (`1075-1084,1133-1153`);
  - `listen`: Realm URI, or `:port,start-end` for port hopping, or `:port` (`1086-1092`);
  - `auth.type: password`, `auth.password`, `ignoreClientBandwidth`, congestion type/bbrProfile, obfs (`1114-1117`), Mimic (version gate ≥2.12.0 + auto-install + fallback, `1118-1132`);
  - ACL file `acl.file` (empty file, or `reject(all, udp/443)` when blocking HTTP/3) (`1154,1334-1336`);
  - masquerade string/proxy/file (file mode auto-downloads mikutap tarball) (`1155-1185`);
  - TLS: self-signed CA+leaf (CN=domain, SAN DNS), local certs, or ACME HTTP/DNS (Cloudflare/DuckDNS/Gandi/GoDaddy/Vultr tokens) (`1187-1290`);
  - ECH keypair via `generateEchKeypair` (openssl HPKE config? `22-ech.sh:21-60`) gated on core ≥2.10.0 (`1295-1309`);
  - sniff, three outbounds (`hihy` auto, `v4_only`, `v6_only`), random loopback `trafficStats` port (10001-65534) with secret = auth password (`1311-1333`);
  - sysctl `net.core.rmem_max/wmem_max` persisted to `/etc/sysctl.d/99-hihy.conf` (`1337-1348`);
  - **config validation**: starts the core with the generated YAML for 15-60 s and waits for outcome (`startInstallValidationProcess`, `waitForValidationOutcome`); exit code 0 = valid; 2 = ACME failure; 3 = port bind failure; unknown → prints `./hihy_debug.info` and aborts (`1349-1394`, `server/src/45-wizard.sh:2-8,1024-1063`);
  - opens firewall ports (UDP port, hopping range, optional TCP masquerade port), writes `backup.yaml` (remarks, host, port, congestion, hopping, domain, trafficPort, realm, masquerade, ECH/mimic flags, insecure/pinSHA256) (`1395-1448`).
- Service script installed (`installServiceScript`) and started via `/etc/rc.d/hihy start` (or `rc-service hihy start` on Alpine) (`300-306`).

### 2.3 Operations and stats
- `getHysteriaTrafic` (`server/src/80-stats.sh:40-187`): reads `trafficPort` from `backup.yaml` and `auth.password` from config as bearer token, calls `/traffic` (tx/rx per user), `/online` (per-user device counts), `/dump/streams` (state, user, conn id, flows, up/down, alive, last active, target address) and renders aligned tables.
- Actions (`85-actions.sh`): update hihy, IPv4/IPv6/auto priority (`outbounds[0].direct.mode`), `changeServerConfig` (stop → cleanup iptables → update core → re-run wizard → reinstall service → start → regenerate client config), `aclControl` (add/delete rules in `/etc/hihy/acl/acl.txt`), `addSocks5Outbound` (SOCKS5/WARP outbound).
- Lifecycle (`65-lifecycle.sh`): `killHysteriaProcess`, `cleanupHysteria2Iptables`, `uninstall` (stops service, kills `appS`, removes firewall rules, certs, config, cron entry).
- Port hopping in core config is `listen: :port,start-end` (`45-wizard.sh:1088-1089`) and firewall opens the range (`1363-1367`, `60-firewall.sh:36-153`); no iptables NAT redirect needed (native Hysteria 2 port hopping).
- Client generators: `70-client-common.sh` (URL/QR helpers), `72-client-native.sh` (native YAML), `74-client-mihomo.sh` (Mihomo/Clash YAML), `76-client-singbox.sh` (sing-box JSON incl. ECH, obfs, hopping, Realm); client config tests use real mihomo/sing-box binaries in CI (`ci.yml:48-76`, `test_client_config.sh`).

## 3. Capability matrix

| Capability | Status | Evidence |
|---|---|---|
| Hysteria 2 install & config | Fully implemented | `server/src/45-wizard.sh:1064-1449`, `50-core.sh` |
| Hysteria 1 legacy install (v1 branch) | Fully implemented (legacy core, EOL upstream) | `server/install.sh:3-4,103-113`, branch `v1` |
| Port hopping (native listen range) | Fully implemented | `45-wizard.sh:1086-1092,1363-1367`, `60-firewall.sh` |
| Salamander / Gecko obfs | Fully implemented | `45-wizard.sh:1114-1117` |
| Masquerade: string / proxy / file | Fully implemented | `45-wizard.sh:1155-1185` |
| ACL (file-based rules + domain block) | Fully implemented | `45-wizard.sh:1154,1334-1336`, `85-actions.sh:112-209` |
| TLS: self-signed CA, ACME HTTP-01, ACME DNS-01 (5 providers), local certs | Fully implemented | `45-wizard.sh:1187-1293` |
| ECH | Fully implemented (gated core ≥2.10.0) | `45-wizard.sh:1295-1309`, `22-ech.sh` |
| Mimic TCP disguise | Fully implemented (gated ≥2.12.0; auto-install with sha256 for mimic deb) | `45-wizard.sh:1118-1132`, `23-mimic.sh:18-160` |
| Realm (P2P hole punching) | Fully implemented (config only; core feature) | `45-wizard.sh:1086-1104`, `1291-1293`, `md/en/realm.md` |
| Congestion: Brutal with BDP auto-tune, BBR (+profile), Reno | Fully implemented | `45-wizard.sh:1075-1084,1108-1113,1133-1153` |
| SOCKS5 / WARP outbound | Fully implemented | `85-actions.sh:210+` (`addSocks5Outbound`), `md/en/` |
| Traffic / online / active connections view | Fully implemented (read-only terminal tables) | `80-stats.sh:40-187` |
| Multi-user / per-user quotas | Unsupported by this tool (single password; core `trafficStats` keys are empty/"user" only) | `45-wizard.sh:1105-1106`; no user CRUD modules |
| Client config generators (native / Mihomo / sing-box) + QR | Fully implemented | `70-76-client-*.sh`, `server/test_client_config.sh` |
| Subscription server | Not found (only generated links/QR files) | modules 70-76; no HTTP server |
| Web panel | Not found | – |
| Service management | Fully implemented (custom init script, OpenRC for Alpine, rc.local, cron weekly task) | `55-service.sh:58-407` |
| Firewall integration | Fully implemented (iptables/nftables/firewalld/ufw; Alpine) | `60-firewall.sh:36-215` |
| Uninstall / recovery | Fully implemented (state machine, partial-install cleanup, cleanup iptables) | `55-service.sh:257-319`, `65-lifecycle.sh` |
| Core + tool self-update | Fully implemented (atomic replace; ELF magic check; no checksum/signature) | `50-core.sh:76-120`, `85-actions.sh:2-26` |
| i18n (en/zh/fa/ru) | Fully implemented | `server/i18n/*.json`, `10-i18n.sh`, `scripts/i18n-validate.sh` |
| Tests / CI | Fully implemented (5 test suites, real-core client config validation, e2e container) | `server/test_*.sh`, `.github/workflows/ci.yml` |
| Backup / restore | Partially implemented (`backup.yaml` only stores UI choices for regeneration; no full config/state export) | `45-wizard.sh:1395-1441` |
| Multi-server / central management | Not found | – |

## 4. Security findings (initial)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| HIH-01 | High | Remote code execution by design with **no integrity verification**: `server/install.sh` downloads `hy2.sh`/`install.sh` from raw.githubusercontent with `wget --no-check-certificate` or `curl` and executes it as root; core binary download has only an ELF-magic check, no sha256/signature; Mimic `.sha256` is fetched from the same GitHub release (TLS-only trust, better than nothing). | `server/install.sh:54-85,223-238`, `50-core.sh:36-75`, `23-mimic.sh:25-46` |
| HIH-02 | Medium | Secrets and ACME DNS provider tokens (Cloudflare/DuckDNS/Gandi/GoDaddy/Vultr) are written into `/etc/hihy/conf/config.yaml`; directory/file permissions are not explicitly tightened in `writeHysteriaConfig` (no `chmod 600` observed; default umask). Core runs as root via custom init script. | `45-wizard.sh:1258-1283`, `55-service.sh:164-187` |
| HIH-03 | Medium | `trafficStats.secret` is the same value as the Hysteria auth password, and a random loopback port is only mildly obfuscated (10001-65534); any local user able to reach loopback and read config can use the API. | `45-wizard.sh:1328-1333`, `80-stats.sh:41-54` |
| HIH-04 | Medium | No systemd hardening: core runs as root under `nohup setsid` from `/etc/rc.d/hihy`; `rc.local` and crontab modifications are unmanaged global changes; PID-file-only liveness check. | `55-service.sh:160-255,300-315` |
| HIH-05 | Low | `install.sh` downloads i18n JSON and `hy2.sh` over HTTP-capable `wget --no-check-certificate`; a MITM on an untrusted network can inject root code. | `server/install.sh:66-99` |
| HIH-06 | Low | `writeHysteriaConfig` self-signed mode generates a 10-year CA (CN "Tencent Root CA") and leaf cert, keeps CA private key only during generation (deleted after), exports CA cert to `/etc/hihy/result`; the `-extfile` SAN uses only DNS:domain (no IP SAN) and `tls.sniGuard: strict`. | `45-wizard.sh:1205-1226` |
| HIH-07 | Low | `45-wizard.sh:1355` validates config by launching the real core on the live host with the production config for 15-60 s before opening firewall; ACME mode binds port 80 during validation; race with existing listeners possible (handled via port-bind classification). | `45-wizard.sh:1349-1394` |
| HIH-08 | Low | Hard dependency on `yq` (`addOrUpdateYaml`, stats parsing) downloaded in CI from GitHub release without checksum (`ci.yml:23`); runtime hard-codes `HIHY_YQ_BIN=/usr/bin/yq` (`server/src/00-header.sh:12`) while `server/install.sh` neither installs nor checks yq — silent breakage of config writing and stats parsing if missing (comment at `80-stats.sh:60`). | `server/src/00-header.sh:12`, `server/src/20-net-yaml.sh:164-215`, `80-stats.sh:64`, `.github/workflows/ci.yml:23-24` |
| HIH-09 | Low | `i18n` lookup uses `grep -E` built from key and `printf -- "$template" "$@"` — catalog is root-downloaded but format strings are data; a tampered catalog could inject format directives only, not code. Keys are internal. | `server/install.sh:14-51` |
| HIH-10 | Info (positive) | Strong CI: shellcheck error gate, artifact/source sync check, i18n catalog consistency, unit tests with real mihomo/sing-box validating generated client configs, e2e Debian 12 container install/restart/uninstall. | `.github/workflows/ci.yml:26-121` |
| HIH-11 | Info (positive) | Recovery/state machine for partial installs, atomic temp+mv updates with ELF magic check, firewall rules tagged and cleaned on uninstall, Mimic install gated by core version and checksum. | `55-service.sh:257-319`, `50-core.sh:36-75`, `23-mimic.sh:25-46` |

## 5. Quality / maintainability

- Impressive engineering for a Bash project: modular source + generated single-file artifact, CI-enforced sync, 4-language i18n with validate/extract scripts, shellcheck gate, meaningful tests including real-core client config validation and a containerized e2e.
- Code is heavily commented in Chinese/English, defensive (validation helpers, `set -e`-free but explicit checks, temp files, traps, `mktemp`), and handles Alpine/OpenRC, LXC/OVZ/KVM.
- Drawbacks: monolithic 5k-line generated script is hard to review; no systemd unit (custom rc script + crontab + rc.local is fragile on modern distros); no checksum/signature verification of downloaded code; single shared password (no multi-user); yq runtime dependency; large wizard function (~800 lines interactive) with many globals; no web/API surface.
- Security posture is mixed: careful about config validation and partial installs, weak about supply chain and runtime hardening.

## 6. Reusability / recommended approach

- **GPL-3.0** — copyleft; design reference only for a proprietary platform.
- Ideas worth adopting (clean-room):
  - **Config validation by launching the real core with the generated config and waiting for a bounded outcome** (classify success / ACME failure / port bind / unknown) before committing and opening firewall ports — directly reusable pattern for any node agent applying Hysteria2 configs.
  - BDP-based QUIC window sizing and Brutal bandwidth inversion (server up = client down) with `disableLossCompensation` version gating.
  - Version-gated feature toggles (ECH ≥2.10.0, Mimic ≥2.12.0) with fallback and user notice.
  - Self-signed CA + leaf generation with exported CA cert + pinSHA256, as an alternative to `insecure: true`.
  - Client config generators for native/Mihomo/sing-box validated against real binaries in CI.
  - Partial-install state machine + atomic self-update + tagged firewall rules cleaned on uninstall.
  - Terminal stats view via `/traffic`, `/online`, `/dump/streams`.
  - Multi-language i18n with catalog validation and generated artifact check.
- Avoid: custom init scripts/crontab/rc.local instead of systemd; unpinned downloads; single shared password; root-run core without sandboxing.

## 7. Open questions

- Exact `generateEchKeypair` implementation (calls openssl? need openssl version requirement) — only function outline read (`22-ech.sh:21-60`).
- `70-client-common.sh` / `72-client-native.sh` / `74-client-mihomo.sh` / `76-client-singbox.sh` not read line-by-line; features inferred from filenames, README, CI validation and calls from wizard.
- `30-version.sh` GitHub redirect handling not read beyond line 30.
- Whether `realm` and `mimic` config keys match the exact upstream schema of Hysteria 2.12+ (assumed from README and validation launch).
- `release.yml` contents not inspected.
