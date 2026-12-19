# Phase 2 — Complete Source Code Analysis: Consolidated Report

- Project: Hysteria 2 Management Platform
- Phase: **Phase 2 — Complete Source Code Analysis** (explicitly approved by the user)
- Status: **COMPLETE** (2026-12-19). Phase 3 has **not** started and will not start without explicit user approval.
- Scope: the **18 cloned repositories** under `repositories/` only. `#14 Ptechgithub/hysteria-install` is recorded as **UNAVAILABLE** (HTTP 404) per the user's decision; no substitute was searched for or cloned.
- Method: static inspection of tracked files at each repository's default-branch `HEAD` (read-only `git show`/`git grep`/`git log`, file indexing). **No repository script, binary, installer or container was executed, no dependency was installed, no clone was modified, and no code was copied into `implementation/`.** Inspected HEAD dates range 2023-09 to 2026-12-19.
- Status vocabulary used throughout: `Fully implemented` · `Partially implemented` · `Documentation only` · `Placeholder/mock` · `Broken or deprecated` · `Unsupported by core` · `Not found`.

## 1. Coverage

- 18/18 per-repository reports complete (`analysis/repos/`), including two mandated delta reports (`#6` vs `#3`, `#19` vs `#3`).
- 2,825 tracked files indexed across the 18 clones (`research/phase2-file-index.txt`); dependency manifests read via `git show HEAD:<path>` for every repo that has one.
- 7 aggregate deliverables complete (feature catalogue, feature matrix, architecture comparison, dependency analysis, core-vs-panel boundary, duplicate/fork analysis, initial security findings) plus this consolidated report and tracker updates.
- Every finding cites exact `path:line` evidence recorded in the per-repository reports; README/UI claims were checked against source and, where contradicted, recorded as broken/placeholder.

### Per-repository coverage

| # | Repository | Report | Headline verdict |
|---|---|---|---|
| 1 | `apernet/hysteria` (HyNetworks/hysteria) | `analysis/repos/01-apernet-hysteria.md` | Official MIT Go Hysteria 2 core; authoritative data plane and config schema; stats API and ACL defaults are design cautions; no persistence/UI |
| 2 | `ClickDevTech/CELERITY-panel` | `analysis/repos/02-celerity-panel.md` | Broadest multi-node/multi-protocol panel (Node/Express + Mongo/Redis + Go `cc-agent`/probes + Xray + subscriptions + MCP + HMAC webhooks + updater); MIT; weak credential crypto, SSH host-key verification absent, deterministic Hy2 passwords, stats `:9999` exposed, callback `insecure` default |
| 3 | `ReturnFI/Blitz` | `analysis/repos/03-returnfi-blitz.md` | GPL-3.0 archived single-node Python/FastAPI + Caddy + MongoDB + Go auth callback panel; 15 findings `BLZ-01..15`; primary of the Blitz lineage |
| 4 | `jonssonyan/h-ui` | `analysis/repos/04-jonssonyan-h-ui.md` | GPL-3.0 Go/Gin + SQLite + embedded Vue panel; good typed config model and port hopping; default creds, SHA-224, 30 s lossy traffic, unauthenticated subscription without expiry check |
| 5 | `SodiumCXI/hysteria2-dashboard` | `analysis/repos/05-sodiumcxi-dashboard.md` | MIT ASP.NET Core 8 + React 19 + SignalR + SQLite; best traffic poll (1 s → SQLite WAL) and clean container/SSH-sudoers boundary; archived/EOL, no quota/expiry/subscriptions, route-salt is obscurity |
| 6 | `0xd5f/ANY` | `analysis/repos/06-0xd5f-any.md` | Blitz derivative, history re-initialised; Python auth regression, Telegram 2FA weak, port-hopping NAT, WireGuard/3proxy over-privileged, SSL root file writes, node auto-install trust failures, reseller bot placeholder; `ANY-01..14`; README MIT vs GPL-3.0 LICENSE |
| 7 | `acidmiku/z_panel` | `analysis/repos/07-acidmiku-z-panel.md` | UNLICENSED (reference only); FastAPI/PostgreSQL/Alembic/Redis-arq + React; SSH-provisioned multi-VPS sing-box (Hy2/VLESS-Reality/SS2022/MTProxy) with chain editor; quota/expiry not auto-pushed, refresh tokens irrevocable, tokens in localStorage, unsigned node downloads; `ZP-01..12` |
| 8 | `R3G1ST/FreeLink` | `analysis/repos/08-r3g1st-freelink.md` | MIT but severely defective: 4,546-line monolith FastAPI + Postgres + Telegram/Mini App + node agent; critical admin-session bypass (`FL-01`), query-string quick-login (`FL-02`), cert endpoint leaks LE private key (`FL-03`); installer broken; `FL-01..18` |
| 9 | `shenaba/2s-ui` | `analysis/repos/09-shenaba-2s-ui.md` | GPL-3.0 declared fork of `s-ui`; Go/Gin + embedded patched sing-box v1.14.9 + SQLite; strongest app security (login guard, TOTP replay counter, session fingerprint invalidation, SameOrigin CSRF), cluster sync, 221 tests, 4 CI workflows, subscriptions/dashboard, notify bus; default `admin/admin`, unscoped plaintext API tokens, unsigned webhooks, same-origin SHA256SUMS; `SUI-01..08` |
| 10 | `georgetime1970/Hysteria2` | `analysis/repos/10-georgetime1970-hysteria2.md` | UNLICENSED; Bash installers + small stdlib Python panel; default `88888888` reused across five secrets, plain-HTTP Basic panel, CF token in config, `chattr +i` resolv.conf, root panel; `GEO-01..11` |
| 11 | `kaecho/Hi_Hysteria` | `analysis/repos/11-kaecho-hi-hysteria.md` | GPL-3.0; 5,159-line Bash wizard built from modular sources; widest single-host feature set (ECH, Mimic+checksum, Realm, hopping, ACME DNS, CA+leaf, 4-language i18n, client generators validated against real clients in CI, e2e container test); unpinned entrypoint, no chmod 600 on config, stats secret = auth password, root init; `HIH-01..11` |
| 12 | `NedgNDG/hysteria2-install` | `analysis/repos/12-nedgndg-install.md` | MIT; 634-line multi-distro Bash; native/NAT hopping via systemd hooks; single shared password with cosmetic delete_client, world-readable sourced settings file, no SAN cert + `insecure`, likely-invalid ACME schema; `NDG-01..10` |
| 13 | `SodiumCXI/hysteria2-installer` | `analysis/repos/13-sodiumcxi-installer.md` | MIT; 487-line `h2` CLI with strict validators, userpass CRUD, ACL rejecting private nets + TCP/25, rollback on failed restart, 0700/600/640 perms, systemd drop-in, Python-independent state; unpinned `get.hy2.sh`/self-update, no SAN cert, no masquerade/hopping/ACME; `SOD-01..09` |
| 15 | `flame1ce/hysteria2-install` | `analysis/repos/15-flame1ce-install.md` | UNLICENSED; Chinese rework of `#18` (~0.549 similarity) fixing its ACME typo; `chmod 777` key/cert, `chmod a+x /root`, flush whole nat PREROUTING, acme.sh `--insecure`, line-number sed, broken `changeproxysite`; `FLM-01..12` |
| 16 | `missuo/Hysteria2` | `analysis/repos/16-missuo-hysteria2.md` | MIT; 118-line wrapper over `get.hy2.sh`; public default password, hard-coded ACME email, unpinned, no obfs/hopping/validation/root check; `MSH-01..08` |
| 17 | `alariclin/A-Box` | `analysis/repos/17-alariclin-a-box.md` | GPL-3.0-only Rust CLI/TUI single-host multi-core toolbox; best supply-chain design (Ed25519-signed OTA/mirrors + rollback protection, openat2, transactional plan/apply, recovery-key backups, 9 integration test suites); no web/API/DB, Hy2 quota warn-only, single trust root, PATH-tool trust; `ABX-01..10` |
| 18 | `evozi/hysteria-install` | `analysis/repos/18-evozi-install.md` | UNLICENSED; origin of `#15`; hy2 + hy1 + closed-source slowudp menus; `chmod 777` key/root, flush whole nat PREROUTING, ACME typo at `hy2/hysteria2.sh:99-100`, unpinned installers; `EVO-01..13` |
| 19 | `Odik3/Hysteria2` | `analysis/repos/19-odik3-hysteria2.md` | Stale v1.2.0 fork of Blitz: single squashed commit, 0 unique commits, `install.sh:56` clones upstream ReturnFI/Hysteria2; historical value only |
| 14 | `Ptechgithub/hysteria-install` | — | **UNAVAILABLE** (404) per user decision; excluded |

## 2. Deliverables index

| Deliverable | Path | Content |
|---|---|---|
| Per-repository reports (18) | `analysis/repos/01-…` … `19-…md` | Architecture, execution flow, capability matrix, security findings, quality, reusability, open questions |
| Feature extraction | `analysis/feature-extraction.md` | **50 canonical features** (`CORE-01..17`, `AUTH-01..07`, `PANEL-01..18`, `OPS-01..08`) with status, evidence, flow, dependencies, limits, security, quality, reusability, recommendation |
| Feature matrix | `comparison/feature-matrix.md` | 16 independent columns (`#1,#2,#3,#4,#5,#7,#8,#9,#10,#11,#12,#13,#15,#16,#17,#18`) + Blitz lineage delta table (#3/#6/#19); symbols F/P/D/M/B/U/N |
| Architecture comparison | `analysis/architecture-comparison.md` | 5 archetypes; confirmed runtime data-plane engine table; control-vs-data plane; diagrams; persistence/auth/subscription/jobs/frontend/deployment layers; lessons and anti-patterns |
| Dependency analysis | `analysis/dependency-analysis.md` | Manifests, declared versions, lockfiles, external binaries, supply chain, licence exposure (GPL/sing-box, SSPL MongoDB, RSAL Redis), recommendations |
| Core vs panel capabilities | `analysis/core-vs-panel-capabilities.md` | What the core provides/lacks, 3 panel integration mechanisms, traffic-accounting comparison, panel-specific degradation, ownership boundary |
| Duplicate & fork analysis | `analysis/duplicate-and-fork-analysis.md` | Blitz family evidence; s-ui fork; evozi→flame1ce; shared upstream wrappers; same-author pair; anti-duplication rules; licence consequences |
| Initial security findings | `security-audit/initial-findings.md` | Severity distribution (151 ID-tracked findings across 13 reports: 5 Critical, 31 High, 51 Medium, 42 Low, 22 Info; 4 narrative reports mapped), all Critical/High rows, 11 systemic themes, positive patterns, limits |
| Consolidated report | `research/phase2-consolidated-report.md` | This document |
| Progress tracker | `research/phase2-progress.md` | Batch plan, per-repo index, log, remaining work, open questions |
| Master progress log | `research/progress.md` | Phase status (Phase 2 COMPLETE, Phase 3 NOT STARTED) |
| File index | `research/phase2-file-index.txt` | 2,825 tracked files across 18 clones |

Phase 1 deliverables remain unchanged in `research/` (`repository-inventory.md/.json`, `phase1-cloning-report.md`, `fork-and-lineage-report.md`, raw evidence JSONs).

## 3. Headline findings

### 3.1 The ecosystem in one paragraph
Seventeen of the eighteen clones are **not** independent Hysteria implementations: `#1 apernet/hysteria` (MIT) is the official Go core, and `#2`, `#3`, `#4`, `#5`, `#6`, `#8`, `#10`–`#13`, `#15`, `#16`, `#18`, `#19` all manage the official Hysteria 2 binary. Only `#9 shenaba/2s-ui` embeds an alternative Hysteria engine (a locally patched sing-box v1.14.9), and `#7 acidmiku/z_panel` (sing-box v1.12.22 built from source) and `#17 alariclin/A-Box` (multi-core: Xray, sing-box, official Hy2, shadowsocks-rust) are multi-engine. After consolidating the Blitz lineage (`#3`/`#6`/`#19`), the 18 clones represent **15 independent codebases** (with `#15` flagged as a derivative rework of `#18`).

### 3.2 Capability themes (evidence in `analysis/feature-extraction.md` and `comparison/feature-matrix.md`)
- **Core** (`#1`) is the only place protocol features are truly implemented: QUIC/congestion, Salamander/Gecko obfs, server+client port hopping with native firewall redirect, realm, mimic, masquerade, sniGuard/pin/mTLS/ECH, ACME (HTTP/TLS-ALPN/DNS-01, 8 providers), speed test, share URI/QR, self-signed cert generation with SAN + pin, update check only.
- The core **only provides two integration hooks** that matter for a stateful panel: the HTTP auth callback (`{addr,auth,tx}` → `{ok,id}`) and `TrafficLogger.LogTraffic(id, tx, rx) bool` with its in-memory counters + plain-HTTP stats API (`/traffic?clear=true`, `/online`, `/kick`, `/dump/streams` returning `false` = kick). It has no persistence, quotas, expiry, subscriptions, UI, multi-node, admin auth, notifications, backup or metrics.
- **Traffic enforcement is bounded by polling**: `#5` (1 s → SQLite WAL) has the smallest loss window but no quota; `#4` 30 s; `#3` 60 s; `#2` 5 min; `#8` unit not installed; `#7` no auto re-push; `#17` warn-only. `clear=true` is non-idempotent in every binary-based panel; only `#9` (in-process) removes the polling hop.
- **Best management-platform breadth**: `#2` (multi-node Hy2+Xray+virtual/CDN/cascade, subscriptions 7 formats, scoped hashed API keys, TOTP, MCP, HMAC webhooks, backup/S3, signed updater requests, probes, ClickHouse logs, Marzban import, 3 locales). **Best application security and test depth**: `#9` (login guard, TOTP replay counter, fingerprint session invalidation, SameOrigin CSRF, 221 tests, 4 CI workflows, cluster sync, subscriber dashboard). **Best single-host tooling**: `#17` (signed OTA/mirrors with rollback protection, openat2 transactional plan/apply, recovery-key backups, 9 integration suites). **Best installer hygiene**: `#13` (validators, rollback, permissions) and `#11` (feature breadth, i18n, CI with real client validation + Debian 12 e2e).
- **Most complete single-node panels**: `#4` (typed config model closest to `serverConfig`, port hopping) and `#5` (durable accounting, clean privilege boundary via restricted sudoers helper) — both have major security gaps and `#5` is archived/EOL.
- **Broken / misleading**: `#8` installer broken (`userpass: placeholder`, missing deps/services/certs) and three Critical auth/key flaws; `#6` reseller bot and CSV/Swagger claims not real, sing-box script missing; `#15` `changeproxysite` edits the wrong file; `#18` ACME always broken and ships a closed-source `slowudp` binary; `#4` NekoBox subscription returns empty; `#3` sing-box routes call a missing script; `#12` `delete_client` is cosmetic and ACME schema likely invalid; `#16` is a minimal wrapper; `#19` is an obsolete snapshot.
- **Licences**: MIT — `#1`, `#2`, `#5`, `#8`, `#12`, `#13`, `#16`; GPL-3.0 — `#3`/`#6`/`#19`, `#4`, `#9`, `#11`, `#17`; **UNLICENSED/reference-only** — `#7`, `#10`, `#15`, `#18`. `#9` links GPL-3.0 sing-box into its binary.

### 3.3 Security headline (full detail in `security-audit/initial-findings.md`)
- **151 ID-tracked findings** across 13 ID reports: **5 Critical, 31 High, 51 Medium, 42 Low, 22 Info**; 4 further reports use narrative items (`#1` 6 cautions; `#2` 12; `#4` 12; `#5` 11).
- **All 5 Critical** are in `#8 FreeLink` (3 × admin session/key compromise: `FL-01` unverified Mini App admin session, `FL-02` query-string quick-login, `FL-03` node cert endpoint leaks Let's Encrypt private key) and `#15`/`#18` (`chmod 777` TLS private keys: `FLM-01`, `EVO-01`).
- **Systemic themes** (11): unpinned download-and-execute as root (nearly every installer and several panels); root-run internet-facing panels/services and web→root shell bridges; plaintext/weak/reused secrets; weak admin auth/sessions (unsalted SHA-256/SHA-224, no CSRF, default creds, weak or bypassable 2FA); exposed unauthenticated/non-constant-time stats API and callback transport; self-signed certs without SAN forcing `insecure`; destructive firewall flushes (`#15`, `#18`) and dubious resolver/rule edits; node SSH without host-key verification or shared tokens; unencrypted backups containing secrets and destructive restores; unsafe multi-protocol bolt-ons (WireGuard `0.0.0.0/0`, 3proxy `eval`/`allow *`, closed-source slowudp); core's own stats-API/ACL-default cautions.
- **Positive patterns worth carrying forward** are listed in `security-audit/initial-findings.md` §5: `#9` login guard/TOTP replay/CSRF/session fingerprint, `#2` scoped hashed API keys/TOTP pending session/HMAC webhooks, `#17` signed OTA + monotonic rollback + openat2 + transactional apply + backup recovery key, `#13`/`#11` installer validation/rollback/CI (client validation + e2e), `#9` checksummed update + smoke test, `#7` TOFU SSH host-key pinning, `#2` signed updater request + key-fingerprint backup validation.

### 3.4 Lineage headline
- **Blitz family**: `#19 Odik3/Hysteria2` = unmodified v1.2.0 snapshot, 0 unique commits, `install.sh:56` clones upstream; `#6 0xd5f/ANY` = re-initialised-history derivative of Blitz v2.5.3 (24 identical files, 132 modified, 32 ANY-only, 12 Blitz-only) with real but often regressive deltas; all three GPL-3.0 (`#6` README says MIT but LICENSE blob is GPL-3.0).
- `#9` is a declared fork of `alireza0/s-ui` with rewritten history (upstream not cloned/approved, so shared fraction unmeasured).
- `#15` is a Chinese rework (~0.549 similarity) of `#18`'s hy2 flow, fixing the ACME typo but using an external Misaka-blog installer and still `chmod 777`/NAT-flushing.
- No other cross-repo code sharing beyond boilerplate and shared upstream artefacts (`get.hy2.sh`, Aperture `install_server.sh`, official core).

## 4. Open questions carried forward (non-blocking for Phase 2)

All per-repo open questions remain recorded in the reports' §7/§8/§9 and in `research/phase2-progress.md`:
- Dynamic/unverified-by-design items that static analysis cannot settle: whether Hysteria accepts `#12`'s `tls.type: acme` schema (`NDG-05`) and whether clients honour `pinSHA256` when `insecure=1` (`SOD-02`); Hysteria core semantics assumed from validation launches in `#11` (realm/mimic schema); `#18`'s closed-source `slowudp` binary; `#6` full parity of `user_auth.py` beyond the reviewed slice and route parity of `config/hysteria.py`; `#2` S3 credential encryption and `#9` notification credential encryption at rest ("not evidenced"); `#17` backup recovery-key KDF/algorithm and PATH-tool resolution; `#5` working-tree CRLF-only dirty artifact left untouched; `#10` `docs/panel.png` not reviewed.
- Upstream `alireza0/s-ui` is not in the approved set; measuring `#9`'s exact upstream derivation would require a scope change (not requested).
- Runtime performance/throughput/failure-recovery was not measured (Phase 2 prohibits execution).

## 5. Gate statement

Phase 2 ends here. No target platform architecture, technology selection, implementation, dependency installation, code copying or Phase 3 work has been started. The next step (Phase 3 — feature synthesis / unified architecture, or as the user directs) requires explicit user approval.
