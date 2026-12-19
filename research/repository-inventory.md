# Repository Inventory — Phase 1

- **Snapshot date:** 2026-12-19 (all GitHub metadata retrieved this day; "today" for activity ageing = 2026-12-19T00:00:00Z)
- **Workspace:** `D:\Project\hy`
- **Scope:** Phase 1 only — cloning, verification, inventory, lineage. No source-code analysis (Phase 2), no execution, no dependency installation.
- **Machine-readable companion:** `research/repository-inventory.json` (same 19 records, full field set)
- **Raw evidence files:** `research/github-api-raw.json`, `research/git-local-raw.json`, `research/blob-overlap-raw.json`, `research/clone-log.txt`

## 1. Summary

| Metric | Value |
|---|---|
| Repositories listed for cloning | 19 |
| Cloned successfully (full history) | 18 |
| Failed | 1 — #14 `Ptechgithub/hysteria-install` (HTTP 404, no redirect, absent from user's public repo list) |
| `git fsck --connectivity-only` exit 0 | 18 / 18 |
| Working trees clean | 17 / 18 (the 18th, #5, differs only by CRLF/LF line endings — see cloning report §6) |
| Submodules / Git LFS pointers found | 0 / 0 |
| Repos with no licence file (flagged for review) | 4 (#7, #10, #15, #18) |
| Repos archived on GitHub | 1 (#3 ReturnFI/Blitz) |
| GitHub forks with shared root commit | 1 (#19 Odik3/Hysteria2, fork of #3) |
| Code-level derivative without shared git ancestry | 1 (#6 0xd5f/ANY, derived from Blitz — see lineage report) |
| Code executed / dependencies installed / Docker run / source files edited | 0 / 0 / 0 / 0 |

### Status definitions used in this inventory

Status is computed from the **committer date of the default-branch HEAD** relative to 2026-12-19 (not from star counts, not from README claims):

| Status | Rule |
|---|---|
| `active` | last default-branch commit ≤ 183 days ago |
| `low-activity` | 184–365 days ago |
| `dormant` | 366–730 days ago |
| `abandoned` | > 730 days ago |
| `archived` | GitHub `archived` flag is true (overrides activity) |
| `unavailable` | clone failed |

> Note: GitHub's `pushed_at` can be newer than the default-branch HEAD date when dependabot/feature branches exist (e.g. #3 Blitz: main HEAD 2026-07-08, `pushed_at` 2026-11-24 from dependabot branches). Both values are recorded per repository below.

## 2. Master inventory table

| # | Repository (canonical) | Cat | Clone dir | Branch | HEAD | HEAD date (UTC) | Commits | License | Language | Stars | Status |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 1 | HyNetworks/hysteria | A | `apernet-hysteria` | master | `9e099131c4` | 2026-12-15 | 1433 | MIT | Go | 23420 | active |
| 2 | ClickDevTech/CELERITY-panel | B | `ClickDevTech-CELERITY-panel` | main | `ea39149212` | 2026-12-16 | 620 | MIT | JavaScript | 240 | active |
| 3 | ReturnFI/Blitz | B | `ReturnFI-Blitz` | main | `281afcc351` | 2026-07-08 | 2008 | GPL-3.0 | Python | 1087 | archived |
| 4 | jonssonyan/h-ui | B | `jonssonyan-h-ui` | main | `05f51b47bf` | 2026-11-06 | 851 | GPL-3.0 | Go | 2478 | active |
| 5 | SodiumCXI/hysteria2-dashboard | B | `SodiumCXI-hysteria2-dashboard` | main | `e375845fe2` | 2026-11-28 | 41 | MIT | TypeScript | 3 | active |
| 6 | 0xd5f/ANY | B | `0xd5f-ANY` | main | `ad799f543a` | 2026-03-23 | 100 | GPL-3.0 | HTML | 9 | low-activity |
| 7 | acidmiku/z_panel | C | `acidmiku-z_panel` | main | `443ae2008a` | 2026-03-16 | 13 | none / flagged | Python | 1 | low-activity |
| 8 | R3G1ST/FreeLink | C | `R3G1ST-FreeLink` | main | `1b56c6b937` | 2026-07-05 | 203 | MIT | Python | 1 | active |
| 9 | shenaba/2s-ui | C | `shenaba-2s-ui` | main | `f2fae225bb` | 2026-12-14 | 559 | GPL-3.0 | Go | 339 | active |
| 10 | georgetime1970/Hysteria2 | D | `georgetime1970-Hysteria2` | main | `04f8ab7e22` | 2026-09-03 | 93 | none / flagged | Shell | 158 | active |
| 11 | kaecho/Hi_Hysteria | D | `kaecho-Hi_Hysteria` | main | `649ae474ee` | 2026-08-23 | 63 | GPL-3.0 | Shell | 35 | active |
| 12 | NedgNDG/hysteria2-install | D | `NedgNDG-hysteria2-install` | main | `301457c66a` | 2026-05-28 | 8 | MIT | Shell | 1 | low-activity |
| 13 | SodiumCXI/hysteria2-installer | D | `SodiumCXI-hysteria2-installer` | main | `29b0b31143` | 2026-11-05 | 34 | MIT | Shell | 5 | active |
| 14 | https://github.com/Ptechgithub/hysteria-install.git | D | - | - | - | - | - | - | - | - | **FAILED (404)** |
| 15 | flame1ce/hysteria2-install | D | `flame1ce-hysteria2-install` | main | `110a498512` | 2023-09-13 | 33 | none / flagged | Shell | 337 | abandoned |
| 16 | missuo/Hysteria2 | D | `missuo-Hysteria2` | main | `f8c6ce9641` | 2024-08-28 | 15 | MIT | Shell | 204 | abandoned |
| 17 | alariclin/A-Box | D | `alariclin-A-Box` | main | `d8afb5b2c5` | 2026-12-19 | 909 | GPL-3.0 | Rust | 2 | active |
| 18 | evozi/hysteria-install | D | `evozi-hysteria-install` | main | `e7540bb56f` | 2024-04-08 | 16 | none / flagged | Shell | 191 | abandoned |
| 19 | Odik3/Hysteria2 | E | `Odik3-Hysteria2` | main | `73df68ea25` | 2025-02-22 | 904 | GPL-3.0 | n/a | 1 | dormant, fork |

## 3. Engine classification (protocol engine boundary)

Phase 1 classification uses repository metadata, README statements, and file-level search for engine/download references (e.g. `apernet/hysteria`, `get.hy2.sh`, `sing-box`, `Xray-core`). It is deliberately coarse; exact runtime behaviour is a Phase 2 task.

| Engine class | Repos | Meaning / evidence seen in Phase 1 |
|---|---|---|
| **Official Hysteria 2 core** (reference implementation) | #1 | Upstream Go server + client. The authority for core capabilities. Canonical home `HyNetworks/hysteria` (provided `apernet/hysteria` URL redirects). |
| **Hysteria 2 running directly** — official `hysteria` binary managed by a panel/installer | #2, #3, #4, #5, #6, #10, #11, #12, #13, #15, #16, #18, #19 | Panel/installer manages the official Hysteria 2 binary (`get.hy2.sh` or apernet/HyNetworks release downloads or binary presence checks). Scope varies: #2 also manages Xray VLESS; #11 also references `hack3ric/mimic` obfuscation and mihomo/sing-box client configs; #6 and #19 are Blitz-derived. |
| **Hysteria 2 via sing-box** (multi-protocol, sing-box engine) | #7, #9 | Server side is sing-box; Hysteria 2 is one inbound among many. Not interchangeable with the official core. |
| **Multi-protocol toolbox exposing both** official Hysteria 2 and Hysteria 2 via sing-box as separate options | #17 | A-Box README lists "Hysteria 2 (official server)" and "Hysteria 2 (sing-box)" as distinct menu entries alongside Xray/sing-box protocols. |
| **Multi-protocol panel** mixing engines | #8 | FreeLink (self-declared BETA): official Hysteria 2 release download, Xray install script, WireGuard, Shadowsocks. |
| **Unavailable** | #14 | Clone failed (HTTP 404); nothing to classify. |

## 4. Licence summary and review flags

| Licence | Count | Repositories |
|---|---|---|
| MIT | 7 | #1 (LICENSE.md, "Copyright 2023 Toby"), #2, #5, #8, #12, #13, #16 |
| GPL-3.0 | 7 | #3, #4, #6, #9, #11, #17, #19 (fork inherits GPL-3.0 from #3) |
| **No repository licence file — flagged for review** | 4 | #7, #10, #15, #18 |
| Unavailable | 1 | #14 |

### Flagged for review (do not copy or reuse code)

| # | Repository | Finding | Handling |
|---|---|---|---|
| 7 | `acidmiku/z_panel` | No `LICENSE`/`COPYING` file. README "License" section: *"This project is provided as-is for personal use. Use responsibly and in accordance with applicable laws."* | No open-source grant; default all-rights-reserved. Treat as reference-only for ideas/architecture until the author clarifies. No code reuse. |
| 10 | `georgetime1970/Hysteria2` | No `LICENSE` file; no licence statement found in README. | All rights reserved by default. Reference-only until clarified. No code reuse. |
| 15 | `flame1ce/hysteria2-install` | No repository-level `LICENSE`. Only `hysteria2-install-main/hy2/install_server.sh` carries `# SPDX-License-Identifier: MIT` + `Copyright (c) 2023 Aperture Internet Laboratory` (inherited from the official installer). | Repository as a whole is unlicensed/mixed; do not reuse anything beyond what the SPDX header unambiguously covers, and then only with attribution. |
| 18 | `evozi/hysteria-install` | No repository-level `LICENSE`. The `hy1/`, `hy2/`, `slowudp/` `install_server.sh` scripts carry `# SPDX-License-Identifier: MIT` + `Copyright (c) 2022/2023 Aperture Internet Laboratory` (inherited from the official installer). | Same as #15. |

### Licence obligations to keep in mind for later phases

- **GPL-3.0 repos (#3, #4, #6, #9, #11, #17, #19):** copyleft. Reusing code would impose GPL-3.0 obligations on the combined work. Flagged now so Phase 5/6 can decide between clean-room reimplementation and GPL-compatible reuse.
- **MIT repos (#1, #2, #5, #8, #12, #13, #16):** reuse allowed with copyright + permission notice preservation.
- **Unlicensed repos (#7, #10, #15, #18):** no reuse. This inventory records them for study only.
- Dependency licences are **not** audited in Phase 1 (that belongs to the security/licence audit, Phase 4).

## 5. Per-repository details

### 1. A - apernet/hysteria

- **Category:** A. Official Hysteria 2 Core
- **Provided URL:** https://github.com/apernet/hysteria.git
- **Canonical URL:** https://github.com/HyNetworks/hysteria
- **Clone directory:** `repositories/apernet-hysteria`
- **Clone status:** cloned
- **GitHub description:** Hysteria is powerful, lightning-fast, and censorship-resistant open-source proxy software
- **Status:** active
- **Default branch / checked out:** `master` / `master`; local branches: `master`; remote branches fetched (15): `dependabot/github_actions/docker/login-action-4.5.2`, `dependabot/go_modules/app/github.com/klauspost/compress-1.20.2`, `dependabot/go_modules/app/github.com/pion/dtls/v3-3.1.14`, `dependabot/go_modules/core/github.com/klauspost/compress-1.20.2`, `dependabot/go_modules/extras/github.com/klauspost/compress-1.20.2`, `dependabot/go_modules/extras/github.com/pion/dtls/v3-3.1.14`, `dependabot/go_modules/github.com/database64128/tfo-go/v2-2.4.2`, `dependabot/go_modules/golang.org/x/crypto-0.55.0`, `dependabot/go_modules/golang.org/x/net-0.58.0`, `dependabot/go_modules/golang.org/x/sync-0.25.0`, `dependabot/go_modules/google.golang.org/protobuf-1.36.12`, `dependabot/uv/certifi-2026.10.19`, `dependabot/uv/cryptography-51.0.1`, `hy1`, `master`; tags: 158
- **HEAD commit:** `9e099131c474a699d2c310bab676d0d717c497f0` - 2026-12-15T21:57:24Z - "chore: upgrade Go toolchain to 1.27.5"
- **History:** 1433 commits, 56 distinct author names, first commit 2020-04-09, 181 commits in last 12 months, 102 in last 6 months. Root commit(s): `5547895dcb9ee8e305a30a17b5de34b3c5da4f07`
- **License:** MIT - file(s): LICENSE.md. MIT-licensed per LICENSE.md (Copyright 2023 Toby); GitHub API agrees.
- **Language / size:** GitHub language `Go`, GitHub size 10934 KB, local clone on disk 26.8 MB, 349 tracked files
- **Popularity (GitHub API, 2026-12-19):** 23420 stars, 2352 forks, 270 open issues; created 2020-04-21; GitHub pushed_at 2026-12-16T06:52:51Z
- **Engine class:** Official Hysteria 2 core
- **Engine evidence (Phase 1, file-level only):** Reference Go implementation (server + client) by the Hysteria project; canonical home now HyNetworks/hysteria after org rename (provided apernet URL redirects).
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Treated as the authority for core capabilities.

### 2. B - ClickDevTech/CELERITY-panel

- **Category:** B. Dedicated Hysteria 2 Management Panels
- **Provided URL:** https://github.com/ClickDevTech/CELERITY-panel.git
- **Canonical URL:** https://github.com/ClickDevTech/CELERITY-panel
- **Clone directory:** `repositories/ClickDevTech-CELERITY-panel`
- **Clone status:** cloned
- **GitHub description:** Self-hosted web panel for Hysteria 2 & Xray VLESS proxy servers. Features cascade network topology (Forward/Reverse Chain), SSH auto-setup, server groups, load balancing, ACL traffic filtering, API with scopes, webhooks, S3 backups, MCP integration, and subscriptions for Clash/Sing-box/Hiddify.
- **Status:** active
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (10): `dependabot/go_modules/cc-agent/go_modules-a135cde889`, `dependabot/npm_and_yarn/npm_and_yarn-66350d471a`, `dependabot/npm_and_yarn/npm_and_yarn-b3629d4415`, `dependabot/npm_and_yarn/npm_and_yarn-bfd874656c`, `dependabot/npm_and_yarn/npm_and_yarn-ebd3593a6f`, `dev`, `feat/cdn-node-type`, `feature/plugin-system`, `main`, `merge/ssh-key-download`; tags: 49
- **HEAD commit:** `ea391492123746f8329499fe660996a264b40887` - 2026-12-16T17:26:21Z - "Merge pull request #157 from ClickDevTech/dependabot/npm_and_yarn/npm_and_yarn-b0c42706bb"
- **History:** 620 commits, 12 distinct author names, first commit 2025-11-26, 564 commits in last 12 months, 153 in last 6 months. Root commit(s): `2ed5eee32ed030cd950c45db1264a07301464f6e`
- **License:** MIT - file(s): LICENSE. MIT per LICENSE file; GitHub API agrees.
- **Language / size:** GitHub language `JavaScript`, GitHub size 6318 KB, local clone on disk 15.2 MB, 355 tracked files
- **Popularity (GitHub API, 2026-12-19):** 240 stars, 34 forks, 24 open issues; created 2025-11-26; GitHub pushed_at 2026-12-16T17:27:36Z
- **Engine class:** Hysteria 2 (official binary) + Xray VLESS panel
- **Engine evidence (Phase 1, file-level only):** Node setup checks/uses the `hysteria` binary and /etc/hysteria (src/services/nodeSetup.js); also downloads Xray-core and emits node configs. Node.js/Express panel with Docker deployment.
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Multi-protocol scope beyond pure Hysteria 2; engine split must be respected.

### 3. B - ReturnFI/Blitz

- **Category:** B. Dedicated Hysteria 2 Management Panels
- **Provided URL:** https://github.com/ReturnFI/Blitz.git
- **Canonical URL:** https://github.com/ReturnFI/Blitz
- **Clone directory:** `repositories/ReturnFI-Blitz`
- **Clone status:** cloned
- **GitHub description:** A comprehensive management panel for Hysteria2 proxy server with advanced features and user management capabilities.
- **Status:** archived; archived on GitHub
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (5): `dependabot/pip/aiohttp-3.14.4`, `dependabot/pip/pillow-13.0.0`, `dependabot/pip/pymongo-4.18.3`, `main`, `nodb`; tags: 107
- **HEAD commit:** `281afcc35121d940557009654614b44fa624dba7` - 2026-07-08T20:12:57Z - "Remove sponsorship and donation information"
- **History:** 2008 commits, 12 distinct author names, first commit 2024-05-21, 137 commits in last 12 months, 6 in last 6 months. Root commit(s): `7cae404edd357682e402b8c0db7b1fbf24885f2e`
- **License:** GPL-3.0 - file(s): LICENSE. GPL-3.0 per LICENSE file; GitHub API agrees. Repository is archived (read-only) on GitHub.
- **Language / size:** GitHub language `Python`, GitHub size 6762 KB, local clone on disk 8.3 MB, 159 tracked files
- **Popularity (GitHub API, 2026-12-19):** 1087 stars, 143 forks, 3 open issues; created 2024-05-21; GitHub pushed_at 2026-11-24T08:26:15Z
- **Engine class:** Hysteria 2 (official binary) panel
- **Engine evidence (Phase 1, file-level only):** Python/Bash panel managing the official Hysteria 2 core (apernet/hysteria release downloads referenced); archives as read-only on GitHub.
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Upstream parent of Odik3/Hysteria2 fork. Archived upstream - do not treat as maintained.

### 4. B - jonssonyan/h-ui

- **Category:** B. Dedicated Hysteria 2 Management Panels
- **Provided URL:** https://github.com/jonssonyan/h-ui.git
- **Canonical URL:** https://github.com/jonssonyan/h-ui
- **Clone directory:** `repositories/jonssonyan-h-ui`
- **Clone status:** cloned
- **GitHub description:** Just the panel for Hysteria2 / 仅仅是 Hysteria2 的面板
- **Status:** active
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 26
- **HEAD commit:** `05f51b47bf2c2a663f8de93f23c2badfb25fffa5` - 2026-11-06T16:17:41Z - "fix: docker"
- **History:** 851 commits, 7 distinct author names, first commit 2024-04-20, 57 commits in last 12 months, 22 in last 6 months. Root commit(s): `66762a7a86d056ac980e2e9ac3ca7dff5514065b`
- **License:** GPL-3.0 - file(s): LICENSE. GPL-3.0 per LICENSE file; GitHub API agrees.
- **Language / size:** GitHub language `Go`, GitHub size 1846 KB, local clone on disk 3.3 MB, 234 tracked files
- **Popularity (GitHub API, 2026-12-19):** 2478 stars, 473 forks, 25 open issues; created 2024-04-20; GitHub pushed_at 2026-11-06T16:17:46Z
- **Engine class:** Hysteria 2 (official binary) panel
- **Engine evidence (Phase 1, file-level only):** Go + Vue panel; README states it manages Hysteria2 configuration and versions, port hopping; single-node design.
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Installer downloads h-ui release from its own repo.

### 5. B - SodiumCXI/hysteria2-dashboard

- **Category:** B. Dedicated Hysteria 2 Management Panels
- **Provided URL:** https://github.com/SodiumCXI/hysteria2-dashboard.git
- **Canonical URL:** https://github.com/SodiumCXI/hysteria2-dashboard
- **Clone directory:** `repositories/SodiumCXI-hysteria2-dashboard`
- **Clone status:** cloned
- **GitHub description:** Устанавливает Hysteria2 и разворачивает веб-панель управления одной командой.
- **Status:** active
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 6
- **HEAD commit:** `e375845fe27ad73149db2317714531230fb7a64d` - 2026-11-28T11:56:54Z - "fix: detect SSH port from effective configuration"
- **History:** 41 commits, 1 distinct author names, first commit 2026-05-24, 41 commits in last 12 months, 9 in last 6 months. Root commit(s): `b3d238414f798bfa27e1ec4f37b9045d10516596`
- **License:** MIT - file(s): LICENSE. MIT per LICENSE file; GitHub API agrees.
- **Language / size:** GitHub language `TypeScript`, GitHub size 561 KB, local clone on disk 1.1 MB, 113 tracked files
- **Popularity (GitHub API, 2026-12-19):** 3 stars, 0 forks, 0 open issues; created 2026-05-20; GitHub pushed_at 2026-11-28T11:59:54Z
- **Engine class:** Hysteria 2 (official) panel
- **Engine evidence (Phase 1, file-level only):** ASP.NET Core backend + React/TypeScript frontend; README states install.sh installs the Hysteria2 binary, systemd service and config, and runs the dashboard in Docker (exact binary download source to be confirmed in Phase 2).
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 10
- **Phase 1 notes:** Working tree shows 10 files as modified due to CRLF/LF artifact only (see cloning report); content is byte-identical to HEAD after EOL normalisation.

### 6. B - 0xd5f/ANY

- **Category:** B. Dedicated Hysteria 2 Management Panels
- **Provided URL:** https://github.com/0xd5f/ANY.git
- **Canonical URL:** https://github.com/0xd5f/ANY
- **Clone directory:** `repositories/0xd5f-ANY`
- **Clone status:** cloned
- **GitHub description:** None
- **Status:** low-activity
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (6): `dependabot/pip/certbot-5.3.0`, `dependabot/pip/psutil-7.2.2`, `dependabot/pip/pymongo-4.16.0`, `dependabot/pip/pytelegrambotapi-4.30.0`, `dependabot/pip/python-multipart-0.0.22`, `main`; tags: 39
- **HEAD commit:** `ad799f543a964d7fec61399a1b67436f6298f3dd` - 2026-03-23T21:48:33Z - "Simplify hysteria restore; expose wireguardData"
- **History:** 100 commits, 1 distinct author names, first commit 2026-01-22, 100 commits in last 12 months, 0 in last 6 months. Root commit(s): `ba36dca2127294d27eb6e458b46d92f07cee84ec`
- **License:** GPL-3.0 - file(s): LICENSE. GPL-3.0 per LICENSE file; GitHub API agrees. README lists Blitz under "Forks & Derivatives".
- **Language / size:** GitHub language `HTML`, GitHub size 1203 KB, local clone on disk 3.0 MB, 179 tracked files
- **Popularity (GitHub API, 2026-12-19):** 9 stars, 1 forks, 5 open issues; created 2026-01-22; GitHub pushed_at 2026-03-23T21:49:21Z
- **Engine class:** Hysteria 2 panel (Blitz-derived codebase)
- **Engine evidence (Phase 1, file-level only):** Python + Bash + HTML panel; shares 24 byte-identical tracked files with ReturnFI/Blitz but has an independent squashed history (single author, initial commit 2026-01-22).
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Code lineage from Blitz is visible in blob overlap; no shared git ancestry.

### 7. C - acidmiku/z_panel

- **Category:** C. Multi-Server / Multi-Protocol Architecture References
- **Provided URL:** https://github.com/acidmiku/z_panel.git
- **Canonical URL:** https://github.com/acidmiku/z_panel
- **Clone directory:** `repositories/acidmiku-z_panel`
- **Clone status:** cloned
- **GitHub description:** Self-hosted panel for managing multiple VPN servers running sing-box with Hysteria2 and VLESS+Reality. Automatic provisioning over SSH, VPS hardening, Cloudflare DNS integration,   multi-user management with traffic limits, subscription URLs for Clash Meta and v2rayN clients. Docker Compose deployment with optional Caddy HTTPS.
- **Status:** low-activity
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (2): `ide`, `main`; tags: 0
- **HEAD commit:** `443ae2008a58ad59774377e26de8c5e2f0f5b28c` - 2026-03-16T19:38:34Z - "Merge pull request #1 from acidmiku/ide"
- **History:** 13 commits, 1 distinct author names, first commit 2026-02-21, 13 commits in last 12 months, 0 in last 6 months. Root commit(s): `9d72b1c071542e25b5948e9b6e4b263fc9588eeb`
- **License:** UNLICENSED (no license file) - file(s): (none). No LICENSE/COPYING file. README "License" section says: "provided as-is for personal use. Use responsibly and in accordance with applicable laws." All rights reserved by default -> restrictive/uncertain; flagged for review; do not copy or reuse code.
- **Language / size:** GitHub language `Python`, GitHub size 246 KB, local clone on disk 1.1 MB, 126 tracked files
- **Popularity (GitHub API, 2026-12-19):** 1 stars, 2 forks, 0 open issues; created 2026-02-21; GitHub pushed_at 2026-03-16T19:38:35Z
- **Engine class:** sing-box multi-protocol panel (Hysteria 2 via sing-box + VLESS Reality)
- **Engine evidence (Phase 1, file-level only):** README: self-hosted panel managing servers running sing-box with Hysteria2 and VLESS+XTLS-Reality; provisions via SSH.
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Reference only - code must not be reused until licensing is clarified.

### 8. C - R3G1ST/FreeLink

- **Category:** C. Multi-Server / Multi-Protocol Architecture References
- **Provided URL:** https://github.com/R3G1ST/FreeLink.git
- **Canonical URL:** https://github.com/R3G1ST/FreeLink
- **Clone directory:** `repositories/R3G1ST-FreeLink`
- **Clone status:** cloned
- **GitHub description:** Multi-server VPN management panel with subscription system, Telegram bot, and iOS/Android client support.
- **Status:** active
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 4
- **HEAD commit:** `1b56c6b9378cdcdfdbefb1a05e2807cbd5b095b3` - 2026-07-05T22:35:40Z - "docs: remove sensitive data from README"
- **History:** 203 commits, 1 distinct author names, first commit 2026-07-01, 203 commits in last 12 months, 203 in last 6 months. Root commit(s): `a6b6768a9ea304ee878e6282d820d8ab38e3d672`
- **License:** MIT - file(s): LICENSE. MIT per LICENSE file; GitHub API agrees.
- **Language / size:** GitHub language `Python`, GitHub size 1850 KB, local clone on disk 5.5 MB, 61 tracked files
- **Popularity (GitHub API, 2026-12-19):** 1 stars, 0 forks, 21 open issues; created 2026-07-01; GitHub pushed_at 2026-07-05T22:35:41Z
- **Engine class:** Multi-protocol panel (official Hysteria 2 binary + Xray/WireGuard/Shadowsocks)
- **Engine evidence (Phase 1, file-level only):** README: BETA; multi-protocol VPN management panel. Repo references official apernet/hysteria release download plus Xray install script and WireGuard.
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** README self-declares active beta; implementation depth must be verified in Phase 2.

### 9. C - shenaba/2s-ui

- **Category:** C. Multi-Server / Multi-Protocol Architecture References
- **Provided URL:** https://github.com/shenaba/2s-ui.git
- **Canonical URL:** https://github.com/shenaba/2s-ui
- **Clone directory:** `repositories/shenaba-2s-ui`
- **Clone status:** cloned
- **GitHub description:** Web panel for sing-box — multi-protocol proxies, subscriptions, traffic statistics, automatic HTTPS and multi-node clusters. 
- **Status:** active
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (4): `dependabot/go_modules/gomod-1ac0c042d2`, `dependabot/go_modules/gomod-24fdf9cf4c`, `dependabot/npm_and_yarn/frontend/frontend-c827029a40`, `main`; tags: 42
- **HEAD commit:** `f2fae225bbca348d9f4fa1cb35b9d13184747136` - 2026-12-14T15:02:20Z - "chore: bump version to 2.1.3"
- **History:** 559 commits, 11 distinct author names, first commit 2026-05-29, 559 commits in last 12 months, 431 in last 6 months. Root commit(s): `9d7b37c301de11b649abc325a55c35dca251ac15`, `e57f0e8f1ca1b69fc9185b23788a63999ed18fde`
- **License:** GPL-3.0 - file(s): LICENSE. GPL-3.0 per LICENSE file; GitHub API agrees.
- **Language / size:** GitHub language `Go`, GitHub size 8778 KB, local clone on disk 18.9 MB, 788 tracked files
- **Popularity (GitHub API, 2026-12-19):** 339 stars, 62 forks, 8 open issues; created 2026-05-29; GitHub pushed_at 2026-12-18T13:13:55Z
- **Engine class:** sing-box multi-protocol panel (Go + Vue)
- **Engine evidence (Phase 1, file-level only):** README: open-source management panel for sing-box, began as a fork of s-ui (frontend rewritten); Hysteria2 is one of many sing-box inbounds. README carries disclaimer against production use.
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** History was re-initialised on 2026-05-29 with two root commits (repo + frontend); no git ancestry to upstream s-ui.

### 10. D - georgetime1970/Hysteria2

- **Category:** D. Hysteria 2 Installers and Advanced Management Tools
- **Provided URL:** https://github.com/georgetime1970/Hysteria2.git
- **Canonical URL:** https://github.com/georgetime1970/Hysteria2
- **Clone directory:** `repositories/georgetime1970-Hysteria2`
- **Clone status:** cloned
- **GitHub description:** 🟢🌍2026最新超详细+极速+隐私 Hysteria2一键安装脚本,默认解锁GPT和奈飞;🛡️附带VPN 安全性检测指南
- **Status:** active
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 0
- **HEAD commit:** `04f8ab7e22b0365c428a63b66d87fae945792278` - 2026-09-03T09:37:35Z - "- 解决部分服务器安装后失联的情况"
- **History:** 93 commits, 4 distinct author names, first commit 2025-03-12, 38 commits in last 12 months, 19 in last 6 months. Root commit(s): `7feabd0e5b76707a31b3612efa4a9a4a78698e6d`
- **License:** UNLICENSED (no license file) - file(s): (none). No LICENSE file and no license statement found in README. All rights reserved by default -> flagged for review; do not copy or reuse code.
- **Language / size:** GitHub language `Shell`, GitHub size 414 KB, local clone on disk 0.5 MB, 9 tracked files
- **Popularity (GitHub API, 2026-12-19):** 158 stars, 27 forks, 0 open issues; created 2025-03-12; GitHub pushed_at 2026-09-03T09:37:38Z
- **Engine class:** Hysteria 2 (official binary) installer + panel
- **Engine evidence (Phase 1, file-level only):** Shell installer (h2.sh, h2_domain.sh, uninstall.sh, fail2ban.sh) + Python panel h2-panel.py + systemd unit + h2.yaml. h2.sh invokes the official Hysteria 2 install script via `bash <(curl -fsSL https://get.hy2.sh/)` and downloads h2-panel.py from raw.githubusercontent.com/georgetime1970/h2/... (alias URL path).
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Alias: https://github.com/georgetime1970/h2 resolves (GitHub redirect) to this repository - same repo, not two. README is in Chinese.

### 11. D - kaecho/Hi_Hysteria

- **Category:** D. Hysteria 2 Installers and Advanced Management Tools
- **Provided URL:** https://github.com/kaecho/Hi_Hysteria.git
- **Canonical URL:** https://github.com/kaecho/Hi_Hysteria
- **Clone directory:** `repositories/kaecho-Hi_Hysteria`
- **Clone status:** cloned
- **GitHub description:** One-click Hysteria2 installer and manager
- **Status:** active
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (2): `main`, `v1`; tags: 2
- **HEAD commit:** `649ae474ee26d462f21672e9644fcc3a696353de` - 2026-08-23T13:21:23Z - "release: ver1.20 — follow GitHub redirects for hysteria latest version"
- **History:** 63 commits, 4 distinct author names, first commit 2026-05-10, 63 commits in last 12 months, 54 in last 6 months. Root commit(s): `c5f3c3c2d26e1093b8de0b3523d3021095d63776`
- **License:** GPL-3.0 - file(s): LICENSE. GPL-3.0 per LICENSE file; GitHub API agrees.
- **Language / size:** GitHub language `Shell`, GitHub size 3292 KB, local clone on disk 6.9 MB, 84 tracked files
- **Popularity (GitHub API, 2026-12-19):** 35 stars, 12 forks, 1 open issues; created 2026-08-11; GitHub pushed_at 2026-10-26T14:15:41Z
- **Engine class:** Hysteria 2 (official binary) installer + advanced options
- **Engine evidence (Phase 1, file-level only):** Installer references official apernet/HyNetworks hysteria releases, hack3ric/mimic (obfuscation) releases, and generates mihomo/sing-box client configs.
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Large docs tree (multi-language READMEs).

### 12. D - NedgNDG/hysteria2-install

- **Category:** D. Hysteria 2 Installers and Advanced Management Tools
- **Provided URL:** https://github.com/NedgNDG/hysteria2-install.git
- **Canonical URL:** https://github.com/NedgNDG/hysteria2-install
- **Clone directory:** `repositories/NedgNDG-hysteria2-install`
- **Clone status:** cloned
- **GitHub description:** Hysteria2 Installation and Management Script
- **Status:** low-activity
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 0
- **HEAD commit:** `301457c66a828f8e6016c28fc73b0b56ad335904` - 2026-05-28T16:11:32Z - "Update upgrade instructions in README"
- **History:** 8 commits, 1 distinct author names, first commit 2026-04-14, 8 commits in last 12 months, 0 in last 6 months. Root commit(s): `0316effef77f5f9d5097a758c900cad7b4229804`
- **License:** MIT - file(s): LICENSE. MIT per LICENSE file; GitHub API agrees.
- **Language / size:** GitHub language `Shell`, GitHub size 29 KB, local clone on disk 0.1 MB, 3 tracked files
- **Popularity (GitHub API, 2026-12-19):** 1 stars, 0 forks, 0 open issues; created 2026-04-14; GitHub pushed_at 2026-05-28T16:11:33Z
- **Engine class:** Hysteria 2 (official binary) installer
- **Engine evidence (Phase 1, file-level only):** Single Shell script downloading hysteria-linux binary from apernet/hysteria releases.
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Very small repo (1 script + README + LICENSE), 8 commits.

### 13. D - SodiumCXI/hysteria2-installer

- **Category:** D. Hysteria 2 Installers and Advanced Management Tools
- **Provided URL:** https://github.com/SodiumCXI/hysteria2-installer.git
- **Canonical URL:** https://github.com/SodiumCXI/hysteria2-installer
- **Clone directory:** `repositories/SodiumCXI-hysteria2-installer`
- **Clone status:** cloned
- **GitHub description:** Hysteria2 one-command installer with interactive setup and management tool.
- **Status:** active
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 0
- **HEAD commit:** `29b0b31143fe9b6bca4d52d19f3d92fcab1fa03d` - 2026-11-05T16:19:40Z - "feat: harden server setup and add h2 update"
- **History:** 34 commits, 2 distinct author names, first commit 2026-02-26, 34 commits in last 12 months, 1 in last 6 months. Root commit(s): `d6896945212287bb8f37e3aef52ee8dd693f5ab5`
- **License:** MIT - file(s): LICENSE. MIT per LICENSE file; GitHub API agrees.
- **Language / size:** GitHub language `Shell`, GitHub size 73 KB, local clone on disk 0.1 MB, 5 tracked files
- **Popularity (GitHub API, 2026-12-19):** 5 stars, 0 forks, 0 open issues; created 2026-02-26; GitHub pushed_at 2026-11-05T16:22:58Z
- **Engine class:** Hysteria 2 (official binary) installer
- **Engine evidence (Phase 1, file-level only):** Shell installer (install.sh + h2 manager helper) by the same author as hysteria2-dashboard; install.sh/h2 bootstrap the manager from this repo and invoke the official installer `bash <(curl -fsSL https://get.hy2.sh/)` to install/remove Hysteria 2. Shares only LICENSE as an identical blob with the dashboard.
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Small repo: 5 tracked files.

### 14. D - Ptechgithub/hysteria-install

- **Category:** D. Hysteria 2 Installers and Advanced Management Tools
- **Provided URL:** https://github.com/Ptechgithub/hysteria-install.git
- **Clone directory:** -
- **Clone status:** failed
- **Failure detail:** fatal: repository 'https://github.com/Ptechgithub/hysteria-install.git/' not found (HTTP 404 via GitHub API); no redirect; not present in public repo list of user Ptechgithub as of 2026-12-19.
- **Notes:** CLONE FAILED: GitHub returns HTTP 404 (not found); no redirect. The public repository list of user Ptechgithub (retrieved 2026-12-19 via GitHub API) contains no repository named hysteria-install (or similar hysteria repo). Not cloned; no substitute was cloned because none was approved.

### 15. D - flame1ce/hysteria2-install

- **Category:** D. Hysteria 2 Installers and Advanced Management Tools
- **Provided URL:** https://github.com/flame1ce/hysteria2-install.git
- **Canonical URL:** https://github.com/flame1ce/hysteria2-install
- **Clone directory:** `repositories/flame1ce-hysteria2-install`
- **Clone status:** cloned
- **GitHub description:** Install Hysteria2  一键脚本 安装指南
- **Status:** abandoned
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 0
- **HEAD commit:** `110a498512730228fdd579eaf7f8c2a45c423112` - 2023-09-13T09:42:59Z - "Update README.md"
- **History:** 33 commits, 1 distinct author names, first commit 2023-09-13, 0 commits in last 12 months, 0 in last 6 months. Root commit(s): `85f43fe037357de31a7a4e14b795afc25dabb7ff`
- **License:** UNLICENSED (no license file; partial SPDX headers) - file(s): (none). No repository LICENSE file. hysteria2-install-main/hy2/install_server.sh carries `# SPDX-License-Identifier: MIT` and `Copyright (c) 2023 Aperture Internet Laboratory` in the file header (inherited from official installer); repository as a whole has no declared license -> mixed/uncertain; flagged for review.
- **Language / size:** GitHub language `Shell`, GitHub size 243 KB, local clone on disk 0.2 MB, 4 tracked files
- **Popularity (GitHub API, 2026-12-19):** 337 stars, 171 forks, 3 open issues; created 2023-09-13; GitHub pushed_at 2023-09-13T09:42:59Z
- **Engine class:** Hysteria 2 (official binary) installer
- **Engine evidence (Phase 1, file-level only):** Nested hysteria2-install-main/hy2 directory; install_server.sh sets REPO_URL="https://github.com/apernet/hysteria" and carries SPDX MIT / Aperture Internet Laboratory header (derived from the official installer).
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Only 4 tracked files. No commits since 2023-09-13 (single-day history).

### 16. D - missuo/Hysteria2

- **Category:** D. Hysteria 2 Installers and Advanced Management Tools
- **Provided URL:** https://github.com/missuo/Hysteria2.git
- **Canonical URL:** https://github.com/missuo/Hysteria2
- **Clone directory:** `repositories/missuo-Hysteria2`
- **Clone status:** cloned
- **GitHub description:** Hysteria 2 One-Click Installation Script
- **Status:** abandoned
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 0
- **HEAD commit:** `f8c6ce9641a09c02884f5c67e2c4f9e7e91397ff` - 2024-08-28T22:10:05Z - "Update README.md"
- **History:** 15 commits, 1 distinct author names, first commit 2023-10-13, 0 commits in last 12 months, 0 in last 6 months. Root commit(s): `f16f41667bb24723e28360fa1d91b794c61c86c0`
- **License:** MIT - file(s): LICENSE. MIT per LICENSE file (Copyright 2023 Vincent Young); GitHub API agrees.
- **Language / size:** GitHub language `Shell`, GitHub size 20 KB, local clone on disk 0.1 MB, 3 tracked files
- **Popularity (GitHub API, 2026-12-19):** 204 stars, 22 forks, 0 open issues; created 2023-10-13; GitHub pushed_at 2024-08-28T22:10:05Z
- **Engine class:** Hysteria 2 (official binary) installer
- **Engine evidence (Phase 1, file-level only):** Single Shell script hy2.sh + README; delegates install/update/remove to the official `bash <(curl -fsSL https://get.hy2.sh/)` installer.
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** No commits since 2024-08-28.

### 17. D - alariclin/A-Box

- **Category:** D. Hysteria 2 Installers and Advanced Management Tools
- **Provided URL:** https://github.com/alariclin/A-Box.git
- **Canonical URL:** https://github.com/alariclin/A-Box
- **Clone directory:** `repositories/alariclin-A-Box`
- **Clone status:** cloned
- **GitHub description:** One-click Linux network-service deployment and management toolkit — Xray, sing-box, Hysteria 2 and shadowsocks-rust in a six-language Bash menu
- **Status:** active
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 5
- **HEAD commit:** `d8afb5b2c562067e902683fba82700018d45439e` - 2026-12-19T05:42:54Z - "Bump actions/checkout from 6.1.0 to 7.0.1 (#322)"
- **History:** 909 commits, 4 distinct author names, first commit 2026-04-06, 909 commits in last 12 months, 441 in last 6 months. Root commit(s): `6b85ac2f31ab7df38ed7db24a81a4121b996d8f6`
- **License:** GPL-3.0 - file(s): LICENSE. GPL-3.0 per LICENSE file; repo also has THIRD-PARTY-NOTICES and CODE_OF_CONDUCT.
- **Language / size:** GitHub language `Rust`, GitHub size 239429 KB, local clone on disk 242.0 MB, 223 tracked files
- **Popularity (GitHub API, 2026-12-19):** 2 stars, 0 forks, 0 open issues; created 2026-04-06; GitHub pushed_at 2026-12-19T05:43:07Z
- **Engine class:** Multi-protocol toolbox (Xray, sing-box, official Hysteria 2)
- **Engine evidence (Phase 1, file-level only):** Rust project with 6-language menu; deploys Xray, sing-box and the official Hysteria 2 server (README lists Hysteria 2 official and Hysteria 2 via sing-box as separate options).
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Largest repository on disk (~239 MB GitHub size); has docs, tests, scripts, tools directories.

### 18. D - evozi/hysteria-install

- **Category:** D. Hysteria 2 Installers and Advanced Management Tools
- **Provided URL:** https://github.com/evozi/hysteria-install.git
- **Canonical URL:** https://github.com/evozi/hysteria-install
- **Clone directory:** `repositories/evozi-hysteria-install`
- **Clone status:** cloned
- **GitHub description:** Hysteria 1 & 2 / SlowUDP one-click installation script
- **Status:** abandoned
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 4
- **HEAD commit:** `e7540bb56fbb455dbe005db99da17b3ffb8e451d` - 2024-04-08T15:32:21Z - "Update README.md"
- **History:** 16 commits, 2 distinct author names, first commit 2023-11-15, 0 commits in last 12 months, 0 in last 6 months. Root commit(s): `d4d264b66c1bfe28be9292768e1819e460f5c0a6`
- **License:** UNLICENSED (no license file; partial SPDX headers) - file(s): (none). No repository LICENSE file. The install_server.sh scripts in hy1/, hy2/, slowudp/ carry `# SPDX-License-Identifier: MIT` and `Copyright (c) 2022/2023 Aperture Internet Laboratory` in their headers (inherited from official installer); repository as a whole has no declared license -> mixed/uncertain; flagged for review.
- **Language / size:** GitHub language `Shell`, GitHub size 120 KB, local clone on disk 0.3 MB, 8 tracked files
- **Popularity (GitHub API, 2026-12-19):** 191 stars, 85 forks, 11 open issues; created 2023-11-15; GitHub pushed_at 2025-08-28T13:49:11Z
- **Engine class:** Hysteria (v1 + v2) installer
- **Engine evidence (Phase 1, file-level only):** Three script sets: hy1 (Hysteria 1), hy2 (Hysteria 2), slowudp; each install_server.sh sets REPO_URL="https://github.com/apernet/hysteria" and carries SPDX MIT / Aperture Internet Laboratory header (derived from the official installer).
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** No commits since 2024-04-08 (last commit date touches 2024-04-08 +08:00; commits mention 2023).

### 19. E - Odik3/Hysteria2

- **Category:** E. Fork and Lineage Comparison
- **Provided URL:** https://github.com/Odik3/Hysteria2.git
- **Canonical URL:** https://github.com/Odik3/Hysteria2
- **Clone directory:** `repositories/Odik3-Hysteria2`
- **Clone status:** cloned
- **GitHub description:** A comprehensive management panel for Hysteria2 proxy server with advanced features and user management capabilities.
- **Status:** dormant (GitHub fork flag: true; parent/source: ReturnFI/Blitz)
- **Default branch / checked out:** `main` / `main`; local branches: `main`; remote branches fetched (1): `main`; tags: 0
- **HEAD commit:** `73df68ea25445f2cbe2002b6e817498679bf8ba8` - 2025-02-22T19:44:49Z - "Release v1.2.0 🚀✨"
- **History:** 904 commits, 9 distinct author names, first commit 2024-05-21, 0 commits in last 12 months, 0 in last 6 months. Root commit(s): `7cae404edd357682e402b8c0db7b1fbf24885f2e`
- **License:** GPL-3.0 - file(s): LICENSE. GPL-3.0 per LICENSE file (inherited); GitHub API agrees.
- **Language / size:** GitHub language `None`, GitHub size 4953 KB, local clone on disk 5.4 MB, 122 tracked files
- **Popularity (GitHub API, 2026-12-19):** 1 stars, 0 forks, 0 open issues; created 2025-02-24; GitHub pushed_at 2025-02-24T06:46:17Z
- **Engine class:** Hysteria 2 panel (fork of ReturnFI/Blitz)
- **Engine evidence (Phase 1, file-level only):** GitHub marks the repository as a fork with parent and source ReturnFI/Blitz. All 904 commits reachable from HEAD are present in ReturnFI/Blitz history (0 unique commits); HEAD is Blitz commit 73df68ea (Release v1.2.0, 2025-02-22).
- **Verification:** git clone exit 0; `git fsck --connectivity-only` exit 0; working tree dirty entries: 0
- **Phase 1 notes:** Stale snapshot of an archived project; contains no independent code changes.

## 6. Items needing user confirmation / follow-up

1. **#14 `Ptechgithub/hysteria-install` is UNAVAILABLE — confirmed by user (2026-12-19, after Phase 1 review).** GitHub API returns 404, no rename redirect, and the account's public repository list (retrieved 2026-12-19) contains no `hysteria-install` or similarly named Hysteria repo. No substitute was searched for or cloned. Recorded as unavailable/excluded; not part of Phase 2.
2. **#1 canonical URL changed.** `apernet/hysteria` now resolves to `HyNetworks/hysteria` (organisation rename). Clone was made through the provided URL; `origin` retains the provided URL; canonical URL recorded as `HyNetworks/hysteria`.
3. **#10 alias confirmed.** `georgetime1970/h2` resolves via GitHub redirect to `georgetime1970/Hysteria2` — one repository, recorded once (#10) with the alias noted.
4. **#5 working-tree EOL artifact.** Not a content change; no action taken (see cloning report §6).
5. **#3 Blitz is archived upstream** yet is the direct parent of #19 and (by code lineage) #6. Treat as historical reference, not as a maintained base.

## 7. What this inventory deliberately does NOT contain

- No feature analysis, no source-code reading beyond README lines and file-level grep needed for categorisation/licence/engine identification.
- No dependency/licence audit, no security findings (Phase 4), no architecture decisions.
- No verification of README claims. Every "engine" and "README states …" statement above is attributed as a claim, not a confirmed behaviour.
