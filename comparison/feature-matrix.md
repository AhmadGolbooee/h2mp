# Phase 2 — Cross-Repository Feature Matrix

- Scope: 18 cloned repositories (Blitz lineage `#3`, `#6`, `#19` consolidated into the single column **#3**; delta table for `#6`/`#19` below). `#14` is UNAVAILABLE and excluded.
- Basis: feature catalogue `analysis/feature-extraction.md` (50 features, IDs `CORE-*`, `AUTH-*`, `PANEL-*`, `OPS-*`) and the per-repository reports in `analysis/repos/`. Every cell is backed by source-code evidence recorded in the corresponding per-repository report; see `analysis/feature-extraction.md` for exact `path:line` citations per feature.
- Repository columns (inventory numbering):

| Col | Repository | Archetype (confirmed from source) |
|---|---|---|
| #1 | `HyNetworks/hysteria` (apernet/hysteria) | Official Hysteria 2 core (Go) |
| #2 | `ClickDevTech/CELERITY-panel` | Multi-node, multi-protocol panel (Node/Express + Go agent) |
| #3 | `ReturnFI/Blitz` (+ `#6 0xd5f/ANY`, `#19 Odik3/Hysteria2`) | Single-node panel (Python/FastAPI + Caddy + MongoDB + Go auth) |
| #4 | `jonssonyan/h-ui` | Single-node panel (Go/Gin + SQLite + embedded Vue) |
| #5 | `SodiumCXI/hysteria2-dashboard` | Single-node panel (ASP.NET Core + React + SignalR + SQLite) |
| #7 | `acidmiku/z_panel` | Multi-node, multi-protocol panel (FastAPI + PostgreSQL + Redis/arq + React) — no licence |
| #8 | `R3G1ST/FreeLink` | Multi-node-ish panel + Telegram/Mini App (FastAPI + PostgreSQL) |
| #9 | `shenaba/2s-ui` | Multi-protocol panel + cluster (Go + embedded patched sing-box + SQLite) |
| #10 | `georgetime1970/Hysteria2` | Bash installer + tiny Python panel |
| #11 | `kaecho/Hi_Hysteria` | Bash wizard/installer (single host) |
| #12 | `NedgNDG/hysteria2-install` | Bash installer |
| #13 | `SodiumCXI/hysteria2-installer` | Bash CLI `h2` installer/manager |
| #15 | `flame1ce/hysteria2-install` | Bash installer (Chinese; no licence) |
| #16 | `missuo/Hysteria2` | Minimal Bash installer wrapper |
| #17 | `alariclin/A-Box` | Rust CLI/TUI multi-core single-host toolbox |
| #18 | `evozi/hysteria-install` | Bash installers (hy2/hy1/slowudp; no licence) |

- Cell codes:

| Code | Status (vocabulary) |
|---|---|
| **F** | Fully implemented |
| **P** | Partially implemented |
| **D** | Documentation only |
| **M** | Placeholder/mock |
| **B** | Broken or deprecated |
| **U** | Unsupported by core (or by the shipped core configuration) |
| **N** | Not found |
| **–** | Not applicable / feature belongs to a different layer |

A cell records implementation completeness only; security quality is deliberately **not** encoded here (a feature may be fully implemented and still unsafe — see `security-audit/initial-findings.md`).

---

## 1. Core protocol & configuration (CORE-01 … CORE-17)

| ID | Feature | #1 | #2 | #3 | #4 | #5 | #7 | #8 | #9 | #10 | #11 | #12 | #13 | #15 | #16 | #17 | #18 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| CORE-01 | Hysteria 2 protocol / QUIC data plane | F | F | F | F | F | F | B | F | F | F | F | F | F | F | F | F |
| CORE-02 | Hysteria 2 server config surface | F | P | F | F | P | P | P | F | P | F | P | P | P | P | F | P |
| CORE-03 | Client config surface & local proxy modes | F | N | N | N | N | N | N | N | N | N | N | N | N | N | N | N |
| CORE-04 | QUIC tuning | F | P | N | F | N | N | N | F | N | F | N | P | P | N | N | P |
| CORE-05 | Congestion control (Brutal/BBR/Reno) | F | P | N | F | P | N | N | F | N | F | P | N | N | N | N | N |
| CORE-06 | Obfuscation (Salamander/Gecko) | F | F | F | F | P | N | N | F | F | F | F | F | N | N | P | P |
| CORE-07 | Port hopping (server + client) | F | P | N | F | N | N | N | P | N | F | F | N | P | N | N | P |
| CORE-08 | Realm (NAT traversal) | F | N | N | N | N | N | N | N | N | F | N | N | N | N | N | N |
| CORE-09 | Mimic traffic disguise | F | N | N | N | N | N | N | N | N | F | N | N | N | N | N | N |
| CORE-10 | Masquerade (404/file/proxy/string) | F | F | F | F | N | N | N | F | F | F | F | N | F | F | P | F |
| CORE-11 | TLS hardening & verification | F | F | P | F | P | P | P | F | F | F | P | P | P | N | F | P |
| CORE-12 | ACME automation | F | F | N | F | P | F | P | F | F | F | B | N | P | F | F | B |
| CORE-13 | ECH | F | N | N | F | N | N | N | N | N | F | N | N | N | N | N | N |
| CORE-14 | Speed test | F | F | N | N | N | N | N | N | N | N | N | N | N | N | F | N |
| CORE-15 | Share URI + QR generation | F | F | F | F | F | F | F | F | F | F | F | P | N | D | F | N |
| CORE-16 | Self-signed certificate generation | F | F | P | N | P | P | N | F | F | F | P | P | P | N | F | P |
| CORE-17 | Update check / self-update | P | F | P | P | P | N | P | F | D | F | P | P | N | F | F | F |

Notes:
- `#5` intentionally strips `masquerade` and `bandwidth` and forces `ignoreClientBandwidth: true` (`YamlConfigRepository.cs`, `NormalizeAsync`) — marked N for masquerade.
- `#8` CORE-01 = B because `install.sh:137-168` writes `userpass: placeholder` and references certificates never created.
- `#12` CORE-12 = B (emits `tls.type: acme` + nested `acme:`; likely rejected by core — `NDG-05`); `#18` CORE-12 = B (`sni_hostIP` typo breaks ACME — `EVO-05`); `#15` CORE-12 = P (acme.sh standalone, `--insecure`, no reload hook).
- `#6`/`#19` deltas: `#6` adds non-persistent port hopping (P), `#19` is older than `#3` (no additions).

## 2. Identity, users, quota & traffic (AUTH-01 … AUTH-07)

| ID | Feature | #1 | #2 | #3 | #4 | #5 | #7 | #8 | #9 | #10 | #11 | #12 | #13 | #15 | #16 | #17 | #18 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| AUTH-01 | Auth backends (password/userpass/http/command) | F | F | F | F | F | F | P | F | P | P | P | F | P | P | F | P |
| AUTH-02 | HTTP auth callback for dynamic users | F | F | F | F | N | N | P | N | N | N | N | N | N | N | N | N |
| AUTH-03 | User management CRUD & identity | N | F | F | F | F | F | P | F | N | N | P | F | N | N | F | N |
| AUTH-04 | Quota & expiry enforcement | N | F | F | F | N | P | P | F | N | N | N | N | N | N | P | N |
| AUTH-05 | Device limits (IP / online / HWID) | N | F | N | P | N | N | P | F | N | N | N | N | N | N | N | N |
| AUTH-06 | Traffic accounting & enforcement | F | F | F | F | F | F | P | F | P | F | N | N | N | N | P | N |
| AUTH-07 | Kick / online sessions | F | F | P | F | P | N | P | F | N | N | N | N | N | N | N | N |

Notes:
- AUTH-01 for single-password installers (`#10`, `#11`, `#12`, `#15`, `#16`, `#18`) is **P** (works for one shared user; no per-user identities, so quota/expiry/revocation are `U`/`N`). `#13` is F (single or `userpass` with CLI CRUD).
- AUTH-02 is F for `#1` because the core implements the HTTP authenticator (`extras/auth/http.go:24-95`); panel-side callbacks are `#2` (`routes/auth.js:93-178`), `#3` (`user_auth.go:51-111`), `#4` (`service/hysteria2_api.go:23-30`), `#8` (P, no active/expiry/quota checks).
- AUTH-03 `#12` = P only for local "client" records with no revocation (`delete_client` cosmetic — `NDG-02`).
- AUTH-04 `#17` = P (read-only reconciliation, warns at 80%, never kicks — `ABX-09`); `#7` = P (no automatic push on threshold — `ZP-09`); `#8` = P (expiry flag only, quota never enforced).
- AUTH-06 `#10` = P (aggregate traffic only, no per-user); `#17` = P (read-only); `#11` = F as a read-only terminal stats viewer; `#8` = P (scripts exist, systemd units not installed).
- `#6` deltas: AUTH-02 regressed (Python `!=`, no delay — `ANY-02`); adds subscription renewal + unblock→renew.

## 3. Management platform (PANEL-01 … PANEL-18)

| ID | Feature | #1 | #2 | #3 | #4 | #5 | #7 | #8 | #9 | #10 | #11 | #12 | #13 | #15 | #16 | #17 | #18 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| PANEL-01 | Multi-node architecture & provisioning | N | F | N | N | N | F | P | F | N | N | N | N | N | N | N | N |
| PANEL-02 | Node agent / remote transport / heartbeat | N | F | N | N | N | F | P | F | N | N | N | N | N | N | N | N |
| PANEL-03 | Admin authentication & sessions | N | F | P | P | P | P | P | F | P | N | N | N | N | N | N | N |
| PANEL-04 | Admin RBAC, 2FA, API keys & scopes | N | F | P | N | N | N | P | P | N | N | N | N | N | N | N | N |
| PANEL-05 | Web panel / UI | N | F | F | F | F | F | P | F | F | N | N | N | N | N | F | N |
| PANEL-06 | Subscription generation & delivery | N | F | F | F | N | F | P | F | P | P | P | P | N | D | P | N |
| PANEL-07 | Subscriber self-service dashboard | N | P | N | N | N | N | P | F | N | N | N | N | N | N | N | N |
| PANEL-08 | Multi-protocol support beyond Hy2 | N | F | N | N | N | F | P | F | N | N | N | N | N | N | F | P |
| PANEL-09 | Database schema & migrations | N | P | P | P | P | F | P | F | N | N | N | N | N | N | F | N |
| PANEL-10 | Panel TLS / ACME | N | F | P | F | F | P | N | F | F | N | N | N | N | N | N | N |
| PANEL-11 | Backup & restore | N | F | F | P | P | N | F | F | N | P | N | P | N | N | F | N |
| PANEL-12 | Updates, rollback & migrations | P | F | P | P | P | N | P | F | D | F | P | F | N | P | F | P |
| PANEL-13 | Telegram integration | N | N | F | P | N | N | F | F | N | N | N | N | N | N | N | N |
| PANEL-14 | Webhooks & notifications | N | F | N | P | N | N | P | F | N | N | N | N | N | N | P | N |
| PANEL-15 | Scheduled jobs | N | F | F | F | F | F | P | F | N | F | N | N | N | N | F | N |
| PANEL-16 | Automation API / MCP / OpenAPI / declarative deploy | N | F | F | N | N | F | P | F | N | N | N | N | N | N | F | N |
| PANEL-17 | Internationalization | N | F | N | P | F | N | N | F | N | F | N | N | N | N | F | N |
| PANEL-18 | Migration / compatibility (Marzban) | N | F | N | N | N | N | N | N | N | N | N | N | N | N | N | N |

Notes:
- `#17` PANEL-05 = F only as a **CLI/TUI** (no web UI); PANEL-09 = F for transactional JSON registries/ownership manifest rather than a database; PANEL-16 = F as declarative CLI manifest `deploy|policy|upgrade --plan/--apply`.
- `#10` PANEL-03/05 = F/P for a single-file stdlib HTTP panel over plain HTTP in IP mode (`GEO-02`). `#10` PANEL-12 = D (re-run `get.hy2.sh` only).
- `#11`/`#12`/`#13`/`#17` PANEL-06 = P for local client-config files/links, no HTTP subscription service. `#17` PANEL-06 = P (local `uri-list.txt`/base64). `#16` PANEL-06 = D (README snippet only).
- `#13` PANEL-11 = P (config `.bak`/rollback only); `#5`/`#4`/`#11` = P (partial backups).
- `#8` PANEL-08 = P (WireGuard/Xray/SS partial or broken); `#18` PANEL-08 = P (legacy Hysteria 1 + closed-source slowudp menus, EOL/unauditable).
- `#3` PANEL-09 = P: MongoDB has collections but no migration framework; `#3` PANEL-06 = F, PANEL-13 = F, PANEL-16 = F (64 routes + OpenAPI).
- `#9` PANEL-04 = P (tokens unscoped/plaintext); `#2` PANEL-04 = F for API keys/MCP, while PANEL-03/04 admin UI manages only one admin (schema supports more).

## 4. Operations & deployment (OPS-01 … OPS-08)

| ID | Feature | #1 | #2 | #3 | #4 | #5 | #7 | #8 | #9 | #10 | #11 | #12 | #13 | #15 | #16 | #17 | #18 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| OPS-01 | Installers & bootstrap | N | F | F | F | F | F | B | F | F | F | F | F | F | F | N | F |
| OPS-02 | Service supervision (systemd/OpenRC/Compose) | N | F | F | F | F | F | P | F | F | F | F | F | F | F | F | F |
| OPS-03 | Firewall & network automation | F | P | N | F | F | P | N | N | F | F | P | P | P | N | F | P |
| OPS-04 | Monitoring, logs & diagnostics | N | F | P | F | F | P | F | F | P | F | N | N | N | N | F | F |
| OPS-05 | Docker & packaging | F | F | N | F | F | F | N | F | N | N | N | N | N | N | N | N |
| OPS-06 | Tests, CI & release engineering | F | P | P | N | P | N | N | F | N | F | N | N | N | N | F | N |
| OPS-07 | Host hardening & security operations | N | P | N | N | P | P | N | N | F | P | N | P | N | N | F | N |
| OPS-08 | Client config generators in installers | P | N | N | N | N | N | N | N | F | F | F | P | F | D | F | F |

Notes:
- OPS-03 `#1` is the core-side port-hopping firewall redirect (`app/internal/firewall/firewall_linux.go`), not a host hardening suite. `#15`/`#18` = P because port hopping exists but flushes the entire `nat PREROUTING` chain (`FLM-04`, `EVO-02`).
- OPS-01 `#8` = B (installer broken/incomplete — `install.sh:137-168,287`); `#17` = N (binary release, no installer script); `#15` = F via external unpinned Misaka script (vendored installer unused).
- OPS-06 `#5` = P (release workflow only, no automated tests); `#3` = P (CI release build only); `#2` = P (~55 Node scripts + Go tests, no full integration harness); `#4`/`#7`/`#8`/`#10`/`#12`/`#13`/`#15`/`#16`/`#18` = N (no tests/CI).
- OPS-08 for panel repos is covered by PANEL-06/CORE-15 (marked N here to avoid double counting).

---

## 5. Blitz lineage delta (#3 vs #6 vs #19)

| Aspect | #3 `ReturnFI/Blitz` v2.5.3 (archived) | #6 `0xd5f/ANY` v1.5.2 | #19 `Odik3/Hysteria2` v1.2.0 |
|---|---|---|---|
| Relation | Primary, GPL-3.0, archived | Derivative, re-initialised history; 24 byte-identical files, 132 same-path changed, 32 ANY-only, 12 Blitz-only; LICENSE GPL-3.0 but README claims MIT | Fork/snapshot, single squashed commit, 0 unique commits, 25 identical blobs; `install.sh:56` clones ReturnFI/Hysteria2 |
| Auth callback | Go `user_auth.go` (constant-time, 5 s bad-password sleep) | Python `user_auth.py` (regression: `!=`, no delay) | `auth.type: command` → `user.sh` JSON users |
| Port hopping | Not found | Partially implemented (NAT redirect, not persisted — `ANY-11`) | Not found |
| Telegram | Admin bot only | Admin bot + Telegram 2FA login approve/deny (weak randomness — `ANY-01`) | Inherited older admin bot |
| Extra protocol/VPN managers | None (sing-box broken) | WireGuard + 3proxy managers (over-privileged/insecure — `ANY-05/06`) | None |
| Multi-node | No (static `nodes.json`) | Partial: heartbeat/status/restart/SSH auto-install from external `0xd5f/any-node` with `AutoAddPolicy` (`ANY-03/04`) | No |
| Subscriptions | URI list / sing-box JSON / HTML+QR | Adds profile-title/announce/Happ/mport, renewal API, unblock→renew | Older `normalsub.py` |
| Self-update | `update.py` unpinned | Panel self-update `curl | bash` (`ANY-09`) | Inherited older flow |
| Uniquely added | — | Reseller bot (placeholder/mock), custom SSL UI (partial), `install_auto.sh`, panel API docs page | None |

## 6. Consolidated counts

- 18 cloned repositories represent **16 distinct code bases** after consolidating the Blitz family (`#3`, `#6`, `#19`) and counting `#15` as a derivative of `#18` separately (it is a rework/translation, not byte-identical; counted as its own column but flagged derivative in `analysis/duplicate-and-fork-analysis.md`).
- Most complete reference implementations by domain:
  - Official core / protocol: **#1**
  - Single-node panel: **#4** (typed config, port hopping) and **#5** (durable 1 s traffic accounting; no quotas) — note #5 is archived/EOL.
  - Full management platform: **#2** (multi-node, subscriptions, backup, updater, MCP, webhooks) and **#9** (security engineering, tests, live sessions, cluster sync, signed-update checks).
  - Multi-protocol toolbox: **#9**, **#17**, **#2**, **#7** (unlicensed).
  - Installer quality: **#13** (validators/rollback/permissions) and **#11** (feature breadth + CI).
  - Supply-chain / update integrity: **#17** and **#9**; **#2** for signed updater requests.
  - Unlicensed (reference only): **#7**, **#10**, **#15**, **#18**.
