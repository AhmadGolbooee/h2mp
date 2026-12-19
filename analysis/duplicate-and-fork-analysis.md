# Phase 2 — Duplicate, Fork and Shared-Code Analysis

- Method: Phase 1 git/blob evidence (`research/fork-and-lineage-report.md`, `research/blob-overlap-raw.json`) cross-checked against the Phase 2 source reports in `analysis/repos/`. Static inspection only; no code executed.
- Scope: 18 cloned repositories; `#14 Ptechgithub/hysteria-install` is UNAVAILABLE and excluded.
- Goal: avoid double-counting features and establish licence/reuse consequences per code family.

## 1. Families and relationships (summary)

| Family | Members | Nature of relationship | Unique functionality | Feature-count treatment | Licence |
|---|---|---|---|---|---|
| **Blitz lineage** | `#3 ReturnFI/Blitz` (primary, v2.5.3), `#19 Odik3/Hysteria2` (stale fork v1.2.0), `#6 0xd5f/ANY` (derivative, v1.5.2) | `#19` is a GitHub fork with full ancestry (0 unique commits); `#6` is a code-level derivative with re-initialised history (24 byte-identical files, 132 same-path changed, 32 ANY-only, 12 Blitz-only) | `#19` none; `#6` meaningful delta (Python auth regression, Telegram 2FA, port-hopping NAT, WireGuard/3proxy managers, custom SSL UI, node heartbeat/SSH auto-install, subscription branding, self-update, reseller bot placeholder) | Count once via `#3`; document `#6`/`#19` deltas | GPL-3.0 (all three; `#6` README says MIT but `LICENSE` is GPL-3.0) |
| **s-ui line** | `#9 shenaba/2s-ui` | Author-declared fork of `alireza0/s-ui` with rewritten history (two root commits 2026-05-29); upstream not in approved set, so no blob comparison was possible | Entire `#9` report is its own codebase analysis | Own column | GPL-3.0 |
| **evozi / flame1ce line** | `#18 evozi/hysteria-install` (origin), `#15 flame1ce/hysteria2-install` (Chinese rework) | High text similarity (~0.549); `#15` is a 2023 rework/translation of `#18`'s hy2 flow; both credit Misaka-blog/Ptechgithub-style lineage | `#15` fixes `#18`'s ACME typo (`sni_hostIP`→`domainIP`, `15.../hysteria.sh:89-90`), but delegates core install to external Misaka-blog script instead of vendored copy; `#18` adds hy1 + slowudp menus | Separate columns, derivative flagged | Both **unlicensed** (no root LICENSE; vendored `install_server.sh` files carry MIT/Aperture SPDX) |
| **Same-author pair** | `#5 SodiumCXI/hysteria2-dashboard`, `#13 SodiumCXI/hysteria2-installer` | Same author, companion products; only shared blob is the MIT `LICENSE` text; no code sharing found | Independent | Separate | MIT |
| **Upstream-wrapper installers** | `#10`, `#11`, `#12`, `#13`, `#16`, `#18` (and `#15` via Misaka), plus panels `#2`/`#3`/`#4`/`#6`/`#8` | All download the official Hysteria 2 binary through `get.hy2.sh` or GitHub releases; several vendor or fetch the same Aperture `install_server.sh` family | Independent wrappers around the same upstream artefacts | Separate | Mixed (see per-repo inventory) |
| **All other pairs** | — | Only boilerplate overlap: GPL-3.0 `LICENSE` text (15 pairs among `#3/#4/#6/#9/#11/#17/#19`), MIT `LICENSE` text (`#5`↔`#13`), two 0-byte placeholder files | — | Independent | — |

No two repositories have an identical HEAD tree, and no pair other than `#19`↔`#3` shares a root commit.

## 2. Blitz lineage `#3` / `#6` / `#19`

### 2.1 `#3 ReturnFI/Blitz` — primary (GPL-3.0, archived, HEAD 2026-07-08, v2.5.3)
- Python 3 (Click CLI, FastAPI + Jinja2 + Hypercorn behind Caddy, aiohttp `normalsub`, `pyTelegramBotAPI`, `pymongo`), Go 1.22 HTTP auth callback (`core/scripts/auth/user_auth.go` built in CI as `user_auth`), Bash installers/systemd, MongoDB `blitz_panel`, official Hysteria 2 binary.
- 15 findings `BLZ-01..15`; own feature report `analysis/repos/03-returnfi-blitz.md`.

### 2.2 `#19 Odik3/Hysteria2` — obsolete snapshot (0 unique commits)
- Single squashed commit `73df68ea25445f2cbe2002b6e817498679bf8ba8` ("Release v1.2.0", 2025-02-22) which is a direct ancestor of Blitz HEAD; 1,104 commits behind; `VERSION` 1.2.0; 122 tracked files; 25 same-path byte-identical blobs vs current Blitz.
- All content originates upstream (`ReturnFI/Hysteria2`, now `ReturnFI/Blitz`); `LICENSE` file absent from the tracked tree but inherited GPL-3.0.
- `install.sh` is 70 lines and `git clone https://github.com/ReturnFI/Hysteria2 /etc/hysteria` (`install.sh:56`), i.e. it installs **upstream HEAD**, not its own snapshot.
- Meaningful differences vs `#3` (all are simply older upstream states or superseded variants):
  - Auth via `auth.type: command` → `user.sh` reading JSON users (`$USERS_FILE`, managed with `jq`) instead of Go HTTP `user_auth` + MongoDB.
  - Bash/jq user scripts (`add_user.sh`, `edit_user.sh`, …, `user.sh`) rather than Python equivalents.
  - No MongoDB; `requirements.txt` (41 `==` pins, older: FastAPI 0.115.6, aiohttp 3.11.11, Pillow 11.1.0) has no `pymongo`.
  - Has the older single-file `core/scripts/singbox/singbox_shell.sh` (126 lines) + `singbox.py` (182 lines) that current Blitz removed — explains Blitz's dangling `Command.SHELL_SINGBOX` reference (`BLZ-15`).
  - Older single-file `normalsub.py` (295 lines) with its own certbot TLS; older bash `runbot.sh`; WARP/TCP-Brutal as shell scripts; no `scheduler.py`, `limit.sh`, `backup.py`.
  - Near-identical FastAPI/Hypercorn panel structure (same bind `127.0.0.1:28260`, same middleware/session/OpenAPI setup, fewer templates).
- Verdict: **do not analyse further as an independent implementation; do not reuse.** Historical evidence only.

### 2.3 `#6 0xd5f/ANY` — active derivative (GPL-3.0 per LICENSE, README claims MIT)
- History re-initialised: first commit 2026-01-22, 100 commits to 2026-03-24, no shared ancestry with Blitz; `VERSION` 1.5.2 (`changelog.md` stale at v1.4.7).
- File relationship to Blitz v2.5.3 HEAD: 24 byte-identical files (incl. `core/scripts/auth/user_auth.go`, `core/scripts/hysteria2/limit.sh`, `core/scripts/nodes/init_paths.py`, `core/scripts/normalsub/singbox.json`, `services_status.sh`, `telegrambot/utils/{settings,weburl}.py`, `webpanel/assets/js/base.js`, several `__init__.py`, `schema/response.py`, `schema/config/singbox.py`, `LICENSE`), 132 same-path modified files, 32 ANY-only files, 12 Blitz-only files.
- Unique meaningful changes (full detail in `analysis/repos/06-0xd5f-any.md`, findings `ANY-01..14`):
  1. **Auth callback switched to Python** `core/scripts/auth/user_auth.py` (97 lines; `scheduler.sh` writes `hysteria-auth.service` with `.../python3 .../user_auth.py`), losing the Go constant-time compare (comment at `:38` claims parity) — Go binary retained as dead artifact still built by CI (`ANY-02`).
  2. **Telegram 2FA for panel login** — approve/deny via bot; weak `random.randint` code + `!=` + unlimited attempts (`ANY-01`).
  3. **Custom Hysteria API client** `core/scripts/hysteria2_api.py` (56 lines) and modified `core/traffic.py` (251 lines; drops `On-hold` status, guards `None` responses).
  4. **Port hopping** via NAT redirect script `port_hopping.py` (240 lines), rules not persisted across reboot (`ANY-11`).
  5. **Custom SSL UI** — `/ssl/*` endpoints write `/etc/hysteria/server.{crt,key}` as root, `/ssl/paths` existence oracle, renewal-file writing; certbot installed but never invoked (`ANY-07`; report `#6` §4).
  6. **WireGuard manager** (`wireguard/wireguard.py` 381 lines; `AllowedIPs 0.0.0.0/0` for every client — `ANY-06`) and **3proxy manager** (`3proxy/setup.py`; `eval()` on subprocess output, `allow *` — `ANY-05`).
  7. **Node heartbeat/status/restart + SSH auto-install** (`config/ip.py:183-475`): depends on external `0xd5f/any-node` repo (not part of ANY), `paramiko.AutoAddPolicy`, unpinned remote script disabled TLS verification (`ANY-03`, `ANY-04`).
  8. **Subscription additions**: `profile-title`/`announce`/Happ/mport; `wrapper_uri.py` computes `path_part` then ignores it; renewal API + `unblock → renew` semantics.
  9. **Self-update** via `curl … upgrade2.sh | bash` (`ANY-09`) and `install_auto.sh` (overwrites `.configs.env` with only `SNI=google.com` — `ANY-12`); release asset case mismatch (`any-${arch}.zip` vs `ANY-${arch}.zip`).
  10. **Reseller bot** = placeholder/mock (payment and `my_key` issuance absent; runs as root, plaintext tokens — `ANY-08`).
  11. Docs/licence contradictions: README MIT vs GPL-3.0 LICENSE, README mentions aiogram/deploy.py/CSV features not present, `core/README.md` still says Blitz (`ANY-13`).
- Inherited unchanged: all `BLZ-01..15` issues (`ANY-14`), MongoDB `blitz_panel`, Caddy + normalsub + root services, unsalted SHA-256 admin password, no CSRF, unencrypted backups, missing sing-box script.

### 2.4 Licence consequences for the Blitz family
- All three are GPL-3.0 (for `#19` by inheritance from ReturnFI/Blitz even though the snapshot lacks the LICENSE file; for `#6` the tracked `LICENSE` blob is byte-identical GPL-3.0 despite the README). Any code reuse creates GPL-3.0 obligations for the combined work. Design-only lessons (do not copy) are unrestricted.

## 3. `#9 shenaba/2s-ui` — fork of upstream `s-ui`

- README: "2S-UI began as a fork of s-ui" (`README.md:6`), thanks `alireza0` (`README.md:475`); internal service/binary names remain `s-ui` (`config/name`, module `github.com/shenaba/2s-ui`).
- Git: no ancestry to upstream (re-initialised history; two root commits on 2026-05-29: `e57f0e8…` "chore: initialize s2-ui frontend", `9d7b37c…` "chore: initialize s2-ui"); GitHub API `fork: false`. Upstream `alireza0/s-ui` is not in the approved repository set and was not cloned, so the exact fraction of upstream code is **unverified**; within the approved set `#9` shares only the GPL-3.0 `LICENSE` blob.
- Phase 2 confirmed `#9` is a Go/Gin panel with embedded **patched sing-box v1.14.9** (local copies of protocol inbounds under `core/protocol/` to support live user-table swaps and session kick — `SUI-07`), rewritten Vue 3 frontend, subscriber dashboard, cluster sync, 221 tests, 4 CI workflows, findings `SUI-01..08`.
- Licence: GPL-3.0 (inherited from s-ui and from linking sing-box). Treat as its own GPL-3.0 codebase; any reuse triggers GPL-3.0.

## 4. `#18 evozi/hysteria-install` → `#15 flame1ce/hysteria2-install`

| Aspect | `#18 evozi/hysteria-install` (origin) | `#15 flame1ce/hysteria2-install` (rework) |
|---|---|---|
| Date / commits | HEAD 2024-04-08, 16 commits, 8 files | HEAD 2023-09-13, 33 commits, 4 files |
| Licence | No root LICENSE (vendored `install_server.sh` MIT/Aperture; `slowudp/install_server.sh` modified MIT) | No root LICENSE (vendored `install_server.sh` MIT/Aperture) |
| Menus | `hy2` (Hysteria 2), `hy1` (Hysteria 1), `slowudp` (closed-source Evozi binary) | `hy2` only, Chinese UI |
| Similarity | — | ~0.549 text similarity with `#18`'s hy2 flow |
| Core install | `wget -N` own-repo `hy2/install_server.sh` then `bash install_server.sh`; acme.sh via `curl | sh` (`EVO-03`) | `wget -N` **Misaka-blog** `install_server.sh` then `bash`; own vendored `install_server.sh` unused (`FLM-02`, `FLM-08`) |
| Certificates | Self-signed `CN=$sni_host`, no SAN, `chmod 777` key/cert; ACME broken by `sni_hostIP` typo at `hy2/hysteria2.sh:99-100`; ACME mode `chmod -R 777 /root` (`EVO-01`, `EVO-05`, `EVO-07`) | Self-signed `CN=www.bing.com`, no SAN, `chmod 777` key/cert; ACME standalone via acme.sh with `--insecure`, cron in `/etc/crontab`, `chmod a+x /root`; **fixes the `sni_hostIP`→`domainIP` typo** (`15.../hysteria.sh:89-90`) (`FLM-01`, `FLM-03`, `FLM-06`, `FLM-12`) |
| Port hopping | Present; `delPortHoppingNat()` flushes entire `iptables -t nat PREROUTING` (`EVO-02`) | Present; also flushes entire `nat PREROUTING` (`FLM-04`) |
| Password generation | MD5 of `date +%s%N`, 16 hex chars; obfs password = auth password (`EVO-08`) | MD5 of timestamp, 8 hex chars, no length validation (`FLM-07`) |
| Config edits | Unquoted heredoc + line-number `sed`; IPv6 `last_ip` unused (`EVO-06`, `EVO-10`, `EVO-11`) | Unquoted YAML + line-number `sed`; `changeproxysite` edits `/etc/caddy/Caddyfile` instead of Hysteria masquerade and never updates client configs (`FLM-05`, `FLM-09`, `FLM-10`) |
| Extra | `slowudp` closed-source binary (`EVO-04`), hy1 menu | None |
| Vendored MIT installer | Modified copies changed to install `evozi/hysteria-install` (`slowudp/install_server.sh`), hy2 installer largely Aperture/Misaka | Official apernet `install_server.sh` (1,049 lines, MIT/Aperture) vendored but unused |

- Both credit the `Ptechgithub`/`Misaka-blog` installer school. `#15` is not a byte-identical copy but a Chinese rework of `#18`'s hy2 script. Neither repository has a root licence: **reference only**, no reuse. The vendored `install_server.sh` in `#15` (and upstream MIT parts in `#18`) originate from `apernet/hysteria`'s installer and `Misaka-blog`; they are not evidence of a licence for the surrounding scripts.

## 5. Shared upstream components across "independent" repos

- **Official Hysteria 2 core** (`#1 HyNetworks/hysteria`, formerly `apernet/hysteria`) is the runtime data plane for every Hysteria deployment except `#9` (embedded sing-box) and the Hysteria portion of `#7`/`#9` (sing-box); `#17` ships official Hysteria 2 alongside Xray/sing-box/shadowsocks-rust. The core is MIT; the repositories that merely download or manage it are independent.
- **`get.hy2.sh` / official installer**: used (unpinned) by `#2`, `#3`, `#4` (direct binary from `HyNetworks/hysteria` releases), `#6`, `#8`, `#10`, `#11`, `#13`, `#16`, `#18`/`#15` (via install_server.sh); `#12` downloads the binary directly from GitHub; `#17` uses signed core mirrors. Their overlap is the upstream artifact, not shared repo code.
- **`install_server.sh` (Aperture/Misaka lineage)**: vendored in `#15` (unused) and `#18` (modified); fetched at runtime by `#15` (Misaka-blog fork) and `#18` (own repo). Not vendored in the other installers that call `get.hy2.sh`.
- **MongoDB SSPL/Caddy/Redis** are shared third-party runtime services for `#2`, `#3`, `#6`, `#19`; not code sharing.
- **Same-author pair `#5`/`#13`**: no code overlap beyond `LICENSE`; `#13`'s report does not cross-reference `#5`. Design alignment only (permissions, pin, rollback).
- **`#2`, `#7`, `#8`, `#9`, `#17` are not derived from one another**: no shared non-boilerplate blobs in Phase 1; their report-level architectures differ (Node/Express+Go agent, FastAPI+SSH, FastAPI monolith, Go+embedded sing-box, Rust CLI).

## 6. Anti-duplication rules applied in Phase 2 aggregates

1. Feature counting: Blitz family counted once via `#3`; `#6` and `#19` appear only as delta rows/tables (`comparison/feature-matrix.md` §5; `analysis/feature-extraction.md` notes).
2. `#19` is never cited as evidence of a feature not already present in `#3`; it is cited only for the historical `singbox_shell.sh`/`user.sh` explanation.
3. `#15`/`#18` are tracked as separate columns because they are not byte-identical, but their similarities are flagged so no feature is double-counted as "two independent implementations".
4. Code reuse decisions treat {`#3`, `#6`, `#19`} as one GPL-3.0 lineage and `#9` as GPL-3.0 (s-ui + sing-box); `#15`/`#18` and other unlicensed repos are reference-only.

## 7. Open questions

- Upstream `alireza0/s-ui` is not cloned (not approved); `#9`'s exact upstream-shared code fraction remains unmeasured. Adding upstream would be a scope change and was not requested.
- `#6`'s full parity of `user_auth.py` beyond the reviewed slice (expiry/quota/unlimited checks) is listed in `analysis/repos/06-0xd5f-any.md` §8; it does not change the lineage or feature-count treatment.
- The current live content of the external Misaka-blog installer fetched by `#15` is outside the cloned tree and was not fetched.
