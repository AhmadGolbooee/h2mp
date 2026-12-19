# Phase 2 — Source Code Analysis Progress

Project: Hysteria 2 Management Platform
Started: 2026-12-19 (explicit user approval)
Scope: 18 cloned repositories under `repositories/` only. Static inspection only: no execution of repo scripts/binaries, no dependency installs, no Docker, no edits to clones, no code copied into `implementation/`.
Method: read tracked files at each repo's default-branch `HEAD` via `git show` / `git grep` (read-only), record exact `path:line` evidence, and classify every capability with the agreed vocabulary:

`Fully implemented` · `Partially implemented` · `Documentation only` · `Placeholder/mock` · `Broken or deprecated` · `Unsupported by core` · `Not found`

## Batch plan

| Group | Repos | Focus | Status |
|---|---|---|---|
| A | #1 `apernet-hysteria` | Official core: config, auth, ACL, traffic stats, TLS/ACME/ECH, QUIC/congestion, obfs, port hopping, realm, outbounds, CLI | COMPLETE |
| B | #2 `ClickDevTech-CELERITY-panel`, #3 `ReturnFI-Blitz`, #4 `jonssonyan-h-ui`, #5 `SodiumCXI-hysteria2-dashboard`, #6 `0xd5f-ANY` | Single-server Hysteria2 panels / management layers | COMPLETE |
| C | #7 `acidmiku-z_panel`, #8 `R3G1ST-FreeLink`, #9 `shenaba-2s-ui`, #17 `alariclin-A-Box` | Multi-server / multi-protocol panels & toolboxes | COMPLETE |
| D | #10 `georgetime1970-Hysteria2`, #11 `kaecho-Hi_Hysteria`, #12 `NedgNDG-hysteria2-install`, #13 `SodiumCXI-hysteria2-installer`, #15 `flame1ce-hysteria2-install`, #16 `missuo-Hysteria2`, #18 `evozi-hysteria-install` | Installers / bootstrap scripts | COMPLETE |
| E | #19 `Odik3-Hysteria2` vs #3 `ReturnFI-Blitz` | Lineage delta (document meaningful differences only) | COMPLETE |
| F | Aggregates | feature extraction, architecture comparison, dependency analysis, core-vs-panel, duplicate/fork, feature matrix, security findings, consolidated report | COMPLETE |

## Per-repository report index

Reports live in `analysis/repos/`.

| # | Repository | Report | Status |
|---|---|---|---|
| 1 | apernet/hysteria | `analysis/repos/01-apernet-hysteria.md` | COMPLETE |
| 2 | ClickDevTech/CELERITY-panel | `analysis/repos/02-celerity-panel.md` | COMPLETE |
| 3 | ReturnFI/Blitz | `analysis/repos/03-returnfi-blitz.md` | COMPLETE |
| 4 | jonssonyan/h-ui | `analysis/repos/04-jonssonyan-h-ui.md` | COMPLETE |
| 5 | SodiumCXI/hysteria2-dashboard | `analysis/repos/05-sodiumcxi-dashboard.md` | COMPLETE |
| 6 | 0xd5f/ANY | `analysis/repos/06-0xd5f-any.md` (delta vs #3) | COMPLETE |
| 7 | acidmiku/z_panel | `analysis/repos/07-acidmiku-z-panel.md` | COMPLETE |
| 8 | R3G1ST/FreeLink | `analysis/repos/08-r3g1st-freelink.md` | COMPLETE |
| 9 | shenaba/2s-ui | `analysis/repos/09-shenaba-2s-ui.md` | COMPLETE |
| 10 | georgetime1970/Hysteria2 | `analysis/repos/10-georgetime1970-hysteria2.md` | COMPLETE |
| 11 | kaecho/Hi_Hysteria | `analysis/repos/11-kaecho-hi-hysteria.md` | COMPLETE |
| 12 | NedgNDG/hysteria2-install | `analysis/repos/12-nedgndg-install.md` | COMPLETE |
| 13 | SodiumCXI/hysteria2-installer | `analysis/repos/13-sodiumcxi-installer.md` | COMPLETE |
| 14 | Ptechgithub/hysteria-install | UNAVAILABLE (404) — excluded per user decision | N/A |
| 15 | flame1ce/hysteria2-install | `analysis/repos/15-flame1ce-install.md` | COMPLETE |
| 16 | missuo/Hysteria2 | `analysis/repos/16-missuo-hysteria2.md` | COMPLETE |
| 17 | alariclin/A-Box | `analysis/repos/17-alariclin-a-box.md` | COMPLETE |
| 18 | evozi/hysteria-install | `analysis/repos/18-evozi-install.md` | COMPLETE |
| 19 | Odik3/Hysteria2 | `analysis/repos/19-odik3-hysteria2.md` (delta vs #3) | COMPLETE |

## Log

| Date | Group | Action | Result |
|---|---|---|---|
| 2026-12-19 | setup | Created Phase 2 progress tracker and file index (`research/phase2-file-index.txt`, 2825 tracked files) | Done |
| 2026-12-19 | A | Completed `analysis/repos/01-apernet-hysteria.md` | Done |
| 2026-12-19 | B | Completed `analysis/repos/02-celerity-panel.md` (Node/Express/EJS + MongoDB + Redis; Hysteria + Xray + virtual/CDN/cascade; SSH node setup + cc-agent + probes; subscriptions; TOTP/API keys/webhooks/MCP; deterministic Hy2 password; auth callback `insecure` default; 64-bit subscription token; session fixation etc.) | Done |
| 2026-12-19 | B | Completed `analysis/repos/04-jonssonyan-h-ui.md` (Go/Gin+SQLite+embedded Vue3, HTTP auth callback, /traffic?clear=1 30s, nft/iptables port hopping, Telegram, subscriptions; SHA-224/JWT/default-cred findings) | Done |
| 2026-12-19 | B | Completed `analysis/repos/05-sodiumcxi-dashboard.md` (ASP.NET Core+React+SignalR, YAML users, SSH ctl.sh privileged helper, 1s /traffic?clear=1 -> SQLite, route-salt gate; no quotas/expiry; archived/EOL) | Done |
| 2026-12-19 | B | Completed `analysis/repos/03-returnfi-blitz.md` (GPL-3.0, v2.5.3, archived; Python Click/FastAPI/Jinja2 + Caddy + MongoDB + Go HTTP auth callback `user_auth`; JSON Hysteria2 config with self-signed TLS `insecure:true` + pin, Salamander, stats API; 1-min traffic poller + quota kick; normalsub subscription service; static `nodes.json` external nodes; IP limiter journal->iptables; Telegram admin bot; backup/restore; WARP/TCP-Brutal; sing-box script missing = broken; findings BLZ-01..15) | Done |
| 2026-12-19 | B | Completed `analysis/repos/06-0xd5f-any.md` (delta vs Blitz: 24 byte-identical files, 132 modified, 32 ANY-only; runtime auth switched to Python `user_auth.py` losing constant-time compare; Telegram 2FA approve/deny flow; custom SSL UI + certbot renewal file editing (no issuance); port hopping NAT redirect without persistence; WireGuard/3proxy managers; reseller bot = placeholder/mock; nodes heartbeat/status/SSH auto-install relying on external `0xd5f/any-node` repo with AutoAddPolicy; subscription profile-title/announce/Happ/mport; renew API + unblock-renews; self-update `curl|bash`; install_auto.sh; docs/licence contradictions (README MIT vs GPL-3.0 LICENSE); findings ANY-01..14) | Done |
| 2026-12-19 | E | Completed `analysis/repos/19-odik3-hysteria2.md` (v1.2.0 fork of Blitz, single squashed commit 73df68e, 0 unique commits, 25 identical blobs, install.sh clones ReturnFI/Hysteria2; auth.type command -> user.sh JSON users; older normalsub.py) | Done |
| 2026-12-19 | C | Completed `analysis/repos/07-acidmiku-z-panel.md` (FastAPI/Postgres/Redis arq + React/Vite SPA; SSH-provisioned multi-VPS nodes running sing-box Hy2+VLESS-Reality with v2ray stats; SS2022 jumphosts; MTProxy/Telemt; Cloudflare DNS+ACME; Clash/v2ray subs; chain editor; NO LICENSE = reference-only; no tests/CI/audit/backup/self-update; no automatic quota/expiry re-push; findings ZP-01..12) | Done |
| 2026-12-19 | C | Completed `analysis/repos/08-r3g1st-freelink.md` (monolithic FastAPI + PostgreSQL + standalone auth.py + Telegram bot/Mini App + node agent + WireGuard/Xray/SS; install.sh broken/incomplete (dummy userpass, missing deps/services/certs); critical unverified Mini App initData session, GET quick-login, node cert endpoint returns LE private key, plaintext user passwords to nodes; findings FL-01..18) | Done |
| 2026-12-19 | C | Completed `analysis/repos/09-shenaba-2s-ui.md` (Go/Gin + embedded patched sing-box v1.14.9 + SQLite; GPL-3.0 fork of s-ui with rewritten Vue frontend and subscriber dashboard; full multi-protocol, live user-table swap/session kick, TOTP+login guard+fingerprint session invalidation, SameOrigin CSRF, multi-node cluster over v2 API with constant-time tokens, subscriptions link/json/clash/happ, signed/checksummed OTA with smoke test, notifications+Telegram bot, 221 tests, CI; findings SUI-01..08) | Done |
| 2026-12-19 | C | Completed `analysis/repos/17-alariclin-a-box.md` (Rust CLI/TUI single-host multi-core deployment/hardening toolbox, GPL-3.0-only, std+serde_json+libc, transactional apply, manifest --plan/--apply, ownership manifest, Ed25519-signed OTA/mirrors with rollback protection, backup recovery key, users registries, CN block, DNSCrypt DoH, tests/CI; no web panel/API; findings ABX-01..10) | Done |
| 2026-12-19 | D | Completed `analysis/repos/10-georgetime1970-hysteria2.md` (no LICENSE; IP/domain Bash installers + single-file stdlib Python panel on :18080, HTTP Basic password = Hysteria password (default `88888888`) reused as obfs/traffic secret, token-path subscription, client-download proxy, ufw/fail2ban, chattr +i resolv.conf, Cloudflare token in config; findings GEO-01..11) | Done |
| 2026-12-19 | D | Completed `analysis/repos/11-kaecho-hi-hysteria.md` (GPL-3.0; 5,159-line single-file Bash built from `server/src/*.sh`, custom SysV/OpenRC init, full wizard with ECH/Mimic/Realm/port hopping/ACME DNS/CA self-sign, config validation by launching real core, 4-language i18n, client generators native/Mihomo/sing-box, real-core client tests + container e2e CI; unpinned downloads, no chmod on config, root core; findings HIH-01..11) | Done |
| 2026-12-19 | D | Completed `analysis/repos/12-nedgndg-install.md` (MIT; 634-line Bash, core binary direct from GitHub, native/iptables/nftables hopping via systemd ExecStartPre/StopPost, Salamander/Gecko, single shared password with cosmetic `delete_client`, likely-invalid ACME schema, cert no SAN + insecure; findings NDG-01..10) | Done |
| 2026-12-19 | D | Completed `analysis/repos/13-sodiumcxi-installer.md` (MIT; 487-line `h2` CLI + 19-line bootstrap; single/userpass auth with user CRUD, strict validators, ACL rejecting private ranges + tcp/25, transactional rollback on restart failure, pinSHA256 URI, systemd drop-in + sysctl; unpinned get.hy2.sh/h2 update, self-signed no SAN, no masquerade/hopping/ACME; findings SOD-01..09) | Done |
| 2026-12-19 | D | Completed `analysis/repos/15-flame1ce-install.md` (no LICENSE; Chinese 2023 fork of evozi #18 with Misaka installer URL; chmod 777 cert+key, flush whole nat PREROUTING, acme.sh --insecure, line-number sed, broken `changeproxysite`; vendored unused MIT install_server.sh; findings FLM-01..12) | Done |
| 2026-12-19 | D | Completed `analysis/repos/16-missuo-hysteria2.md` (MIT; 118-line wrapper over get.hy2.sh with default password `Hy2Best2024@`, hard-coded ACME email, no obfs/hopping/validation/root check; findings MSH-01..08) | Done |
| 2026-12-19 | D | Completed `analysis/repos/18-evozi-install.md` (no LICENSE; hy2 + hy1 + slowudp menus each ~700 lines + modified MIT installers; slowudp = closed-source Evozi binary; chmod 777 key/root, flush whole nat PREROUTING, ACME variable typo `sni_hostIP` breaks ACME, unquoted heredoc + line-number sed, IPv6 `last_ip` unused; origin of #15; findings EVO-01..13) | Done |
| 2026-12-19 | F | Collected cross-repo data: manifests read via `git show HEAD:<path>` for every repo with a manifest (Go/Node/Python/.NET/Rust/Bash), capability + security tables extracted from all reports, licence and severity counts computed | Done |
| 2026-12-19 | F | Wrote `analysis/feature-extraction.md` (50 canonical features: CORE-01..17, AUTH-01..07, PANEL-01..18, OPS-01..08, each with status/evidence/flow/deps/limits/security/quality/reusability/recommendation) | Done |
| 2026-12-19 | F | Wrote `comparison/feature-matrix.md` (16 independent columns + Blitz lineage delta table; every cell traceable to report evidence) | Done |
| 2026-12-19 | F | Wrote `analysis/architecture-comparison.md` (5 archetypes; Phase 2-confirmed runtime data plane per repo; control-vs-data plane; diagrams; layered comparison; lessons/anti-patterns) | Done |
| 2026-12-19 | F | Wrote `analysis/dependency-analysis.md` (per-repo manifests/pinning/lockfiles/external binaries/supply chain; licence exposure GPL/sing-box, MongoDB SSPL, Redis RSAL; recommendations) | Done |
| 2026-12-19 | F | Wrote `analysis/core-vs-panel-capabilities.md` (core provisions vs gaps; 3 panel integration mechanisms; traffic-accounting comparison; panel-specific degradation; ownership boundary) | Done |
| 2026-12-19 | F | Wrote `analysis/duplicate-and-fork-analysis.md` (Blitz family `#3`/`#6`/`#19`; `#9` s-ui fork; `#18`→`#15`; shared upstream wrappers; same-author `#5`/`#13`; anti-duplication rules; licence consequences) | Done |
| 2026-12-19 | F | Wrote `security-audit/initial-findings.md` (151 ID-tracked findings: 5 C / 31 H / 51 M / 42 L / 22 I across 13 reports; 4 narrative reports mapped; all Critical/High rows; 11 systemic themes; positive patterns; limits) | Done |
| 2026-12-19 | F | Wrote `research/phase2-consolidated-report.md` (coverage, deliverables index, headline findings, open questions, gate statement) and updated `research/progress.md` | Done |

## Group F deliverables

| File | Status |
|---|---|
| `analysis/feature-extraction.md` | COMPLETE — 50 features |
| `analysis/architecture-comparison.md` | COMPLETE |
| `analysis/dependency-analysis.md` | COMPLETE |
| `analysis/core-vs-panel-capabilities.md` | COMPLETE |
| `analysis/duplicate-and-fork-analysis.md` | COMPLETE |
| `comparison/feature-matrix.md` | COMPLETE |
| `security-audit/initial-findings.md` | COMPLETE |
| `research/phase2-consolidated-report.md` | COMPLETE |

## Remaining work

- **None for Phase 2.** Phase 2 is COMPLETE and closed as of 2026-12-19.
- Phase 3 / target architecture / implementation are **NOT STARTED** and require explicit user approval.
- Optional/unapproved scope items (do not act without approval): cloning upstream `alireza0/s-ui` to measure `#9`'s derivation; dynamic testing of open questions (e.g. `#12` ACME schema, `#13` pin+insecure semantics).

## Open questions / unresolved

- Repo #5 working tree has CRLF/LF-only dirty entries left untouched (`git diff --ignore-cr-at-eol --stat` empty).
- Repo #14 UNAVAILABLE per user decision; no substitute.
- ANY open checks recorded in `analysis/repos/06-0xd5f-any.md` §8 (full `user_auth.py` expiry/quota parity, `config/hysteria.py` 446->309 route parity, `/nodes/tunnel-exec`, new `Command` enum values, CSV feature claim, menu/JS line audit).
- #10: `docs/panel.png` not reviewed; `chattr +i` behaviour on symlinked resolv.conf unverified.
- #11: ECH keypair generation, client generator modules, `30-version.sh`, `release.yml` only outlined; realm/mimic YAML schema assumed from docs + validation launch.
- #12: whether Hysteria core accepts `tls.type: acme` nested block (likely rejected); native listen-range minimum core version not pinned.
- #13: whether `pinSHA256` is honoured when `insecure=1`; `user:pass@` userinfo acceptance by clients; random secret on switching to single-password mode.
- #15: `sing-hy2.json` unrelated sample; Misaka-blog installer current content external.
- #18: `HY2_API_BASE_URL` (`api.hy2.io/v1`) still valid?; `obfs_disabled` top-level key accepted/ignored by core?; exact hy1 config JSON and slowudp Clash profile tail not read line-by-line; closed-source slowudp binary not audited.
