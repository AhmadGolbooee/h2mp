# Technical Report #17 - `alariclin/A-Box`

Phase 2 source-code analysis. Inspected at default-branch `HEAD` (223 tracked files; ~28k lines in `src/` excluding `i18n_data.rs` 19,610 lines; largest modules `main.rs` 16,230 lines, `bootstrap_guard.rs` 6,549, `core.rs` 3,989, `live.rs` 3,787, `ops.rs` 3,721, `health.rs` 3,080, `apply.rs` 2,741, `cert.rs` 2,560, `dns.rs` 2,415, `argo_cdn.rs` 2,354, `toolbox.rs` 2,200, `proto.rs`/`proto2.rs` 1,575/1,539, `cnblock.rs` 1,471, `menu*` ~4,700). Static inspection only; no code executed.
Licence: **GPL-3.0-only** (`Cargo.toml:18`, `LICENSE:1-3`). Rust rewrite/continuation of the author's Bash `A-Box` installer (`Cargo.toml:19`, `src/main.rs:1-6`); version `0.1.204` build `2026-12-19-rust-v204`.

## 1. Architecture

| Layer | Technology | Evidence |
|---|---|---|
| Binary | Rust edition 2021, MSRV 1.88, static musl target; **no Tokio, no HTTP/TLS crates** | `Cargo.toml:12-53`, `rust-toolchain.toml`, `src/main.rs:1-10` |
| Dependencies | `serde_json` (alloc-only) + `libc` only | `Cargo.toml:34-38` |
| Host interaction | `apply::Executor` argv seam: system `curl`/`openssl`/`systemctl`/`iptables`/etc.; default executor records commands (sandbox), real one gated by `ABOX_RS_ALLOW_LIVE=1`/`ABOX_RS_ALLOW_PROD_APPLY=1` | `src/apply.rs:1-8`, `src/main.rs:6-12,704,858`, `Cargo.toml:41-50` |
| State root | `--root DIR` (default `/`); `/etc/ddr` layout: `.env`, `.managed-core-files.tsv`, `.routing-state`, `.cn-block-policy.json`, `cores/<core>/`, `users.d/<core>__<tag>.json`, `subscribe/`, `core-history/` | `src/main.rs:1-6`, `src/schema.rs:1-18`, `src/users.rs:1-10`, `tests/fixtures/samples/*` |
| Transactional file writes | `tx::Tx` with RAII rollback, atomic temp+rename, fault-injection feature (off in release) | `src/tx.rs` (1,262 lines), `Cargo.toml:21-32` |
| Safe reads | `openat2(RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS|RESOLVE_NO_XDEV)` with `openat`+`O_NOFOLLOW` fallback; read-only module | `src/safe_open.rs:1-40` |
| Cores managed | Xray-core, sing-box, official Hysteria 2 (`hy2`), shadowsocks-rust; multiple instances per core | `src/core.rs:1-30`, `src/users.rs:1-8`, `src/service.rs:1-12` |
| Protocols | VLESS-Vision-Reality, VLESS+SS-2022, Shadowsocks-2022, Hysteria 2, all-in-one bundles; standalone Trojan-Reality, TUIC v5, AnyTLS, SOCKS5/Mixed, ShadowTLS v3, Snell v6, VLESS-XHTTP-Reality, SS-2022; Argo CDN (VMess/VLESS over WS via cloudflared); VLESS native encryption | `README.md:59-94,127-135`, `src/proto.rs:1-15`, `src/proto2.rs:1-8`, `src/argo_cdn.rs` |
| TLS/certs | Self-signed hy2 EC P-256 (SAN localhost/127.0.0.1 + CN), X.509 validity parsing without deps, ACME (systemd/OpenRC renewal units), Wallos ACME proxy | `src/cert.rs:1-14`, `src/core.rs:3310-3330`, `src/wallos_acme.rs` |
| OTA / signing | Ed25519 pure-Rust verify; hardcoded trust root `ABOX_SIGNING_PUBKEYS`; signed meta `protocol: abox-ota-meta-v1`, canonical JSON minus `signature`, seq/rollback checks, arch asset name derived from verified meta | `src/ed25519.rs:1-75,129-150`, `src/apply.rs:1978-2070`, `src/ota_download.rs:1-35,215-220` |
| Core/mirror downloads | GitHub releases with release asset digest verification (`parse_release_digest`/`fetch_asset_digest`); mirror metadata Ed25519-signed; CI workflows `update-core-mirror`, `update-geo-mirror`, `update-mirrors`, `sign-core-mirror-metadata`, `sign-wallos-sha256sums`, `ota-release` | `src/core.rs:1-30`, `src/toolbox.rs:93-301`, `.github/workflows/` |
| Backup/restore | Versioned manifest + recovery key (`backup_export_recovery_key`), legacy backup converter | `src/apply.rs:880-900`, `src/main.rs` help, `README.md:149,168-169` |
| Diagnostics / self-heal | `autorecover.rs` (1,336 lines), `bootstrap_guard.rs` (6,549 lines: guard tick/probe/geo/traffic/trial-check cron), `health.rs` (3,080 lines, pure judgement functions), `live.rs` (3,787 lines) | module headers |
| UI | TUI menu (20 entries, 6 languages incl. RTL) with 16-cell status matrix; CLI subcommands + `--json` outputs + manifest plan/apply | `src/main.rs:1-6,211`, `src/menu*.rs`, `src/i18n_data.rs`, `README.md:59-78,96-98,155-171` |
| Tests / CI | 9 integration test files under `tests/` (61 `#[test]`/fn entries) plus unit tests in modules; CI `rust-ci.yml`, `ota-release.yml`, signing/mirror/geo workflows, README-pin checker `tools/check-readme-pins.py`; fixtures with normal/below-floor/dirty/missing states and manifests | `tests/`, `tests/fixtures/samples/`, `.github/workflows/`, `tools/` |

Not a network service: **there is no web panel, no HTTP API, no database, no multi-node control plane**. It is a single-host root CLI/TUI operations tool.

## 2. Execution flow

### 2.1 Entry and safety gates
- `main.rs` parses global flags (`--root`, `--json`, `--lang`, etc.), dispatches compatibility aliases (`--status`, `--start`, `--stop`, `--self-test`, `--vless-enc`, `--export-backup-key`, `--convert-legacy-backup`) and native subcommands (`deploy|policy|upgrade --manifest FILE (--plan|--apply)`, `backup`, `restore`, `service`, `ota check|update`, `guard ...`, `acme renew`, etc.) (`src/main.rs:211`, `README.md:155-171`).
- **Two explicit gates** (`src/main.rs:6-12,704,858`): writes to live root `/` require `ABOX_RS_ALLOW_PROD_APPLY=1`; live system commands require `ABOX_RS_ALLOW_LIVE=1`; without them the Executor records commands into a sandbox (dry-run) and writes only under `--root DIR`. Help text and i18n strings carry the refusal message (`src/i18n_v202.rs:874-879`).
- `install.sh` (365 lines) bootstraps the signed Rust binary: downloads from official or mirror, verifies via signed meta (mirror is "transport only", README `README.md:56`), then execs `abox-rs`.

### 2.2 State, manifest and transactional apply
- `state.rs` loads a read-only snapshot (`State`) from `.env`, cn-block policy, routing state, managed-core manifest, users.d, core config summaries, certs, versions/pins/floors - every read via `safe_open` symlink-refusing opens (`src/state.rs:1-30`, `src/safe_open.rs:1-40`).
- `schema.rs` defines byte-compatible shared state contracts with the Bash baseline: `.managed-core-files.tsv` rows `F|D<TAB><srv><TAB><abs path><TAB><sha256|->`, sorted by (srv, path), mode 0600, ≤4 MiB; parsers/serializers tested (`src/schema.rs:1-30`).
- `manifest.rs` validates user-supplied JSON manifest (unknown keys tolerated but reported; **secrets at any depth rejected**) and computes `plan(cmd, m, cur)` for `deploy`, `policy`, `upgrade`; `--plan` prints actions, `--apply` executes (`src/manifest.rs:1-30`; fixtures `tests/fixtures/samples/manifests/{deploy-all,policy-on,policy-conflict,upgrade,unknown-keys,bad-secret,bad-type}.json`).
- `apply.rs` (2,741 lines) implements apply domains in risk order: config generation, backup/restore, service units, firewall, OTA. All writes go through `tx::Tx` under `--root`; symlink refusal helpers (`refuse_symlink_under`, `read_regular_under`), hex encode/decode, lossless `.env` editing (`env_lossless_edit_checked`), unique backup destinations (`src/apply.rs:1-30`).
- `service.rs` writes only the selected init family's unit (systemd unit or OpenRC script) with dedicated `abox-*` user/group, `UMask=0077`, `CAP_NET_BIND_SERVICE`, `Restart=always`, `LimitNOFILE=1048576`, log redirect; Alpine detection via `/etc`; core rollback from retained `core-history/` generations (`src/service.rs:1-30`).

### 2.3 Core deployment, configs and users
- `core.rs` (3,989 lines): `CoreKind` (Xray, sing-box, hy2, shadowsocks-rust), `Arch`, libc/archive spec, `asset_spec(core, version, arch)` validates release asset names, `download` via Executor, `parse_release_digest`/`fetch_asset_digest` verify official GitHub release asset sha256; config generation for each core and subscription links; core version auto-stable (no prereleases), pins/floors check (`src/core.rs:1-30`).
- `users.rs` (1,259 lines): multi-user registries at `etc/ddr/users.d/<core>__<tag>.json` mode 0600; cores `xray|sing-box|hy2|shadowsocks`; user rows `{name, secret, uuid, flow, email, login, password_only, disabled, blocked, quota_gb}`; filename components `%`-encoded; readers trust JSON content not filenames; add/remove/sync rewrite the live core config and apply via tx (`src/users.rs:1-25`).
- `proto.rs` / `proto2.rs`: Trojan + SOCKS5 and TUIC/AnyTLS/ShadowTLS/Snell + VLESS native encryption - pure validation + inbound JSON + share-link generation; cross-core port/transport collision checks (`check_cross_core_collision`), idempotent `merge_inbound`/`remove_inbound` by tag (`src/proto.rs:1-20`, `src/proto2.rs:1-8`).
- `argo_cdn.rs` (2,354 lines): Cloudflare Argo tunnel (quick `*.trycloudflare.com` or named), VMess/VLESS over WebSocket, submenu CDN Full strict.
- `cnblock.rs` (1,471 lines): mainland blacklist engine; policy truth `etc/ddr/.cn-block-policy.json`; derives core artifacts from Loyalsoldier geoip/geosite `.dat` pair with parse-verify before install, atomic swap, ownership re-record (`src/toolbox.rs:1-15`).
- `toolbox.rs` (2,200 lines): geo update, subscription rebuild (`etc/ddr/subscribe/uri-list.txt` + `.b64`), shortcut install, locale conf, A-Check/test-script staging verified against Ed25519 signing keys (`src/toolbox.rs:1-15,301,1038,1218`).
- `health.rs` (3,080 lines): pure functions for SNI candidate scoring/ranking (4,088 embedded candidates `data/sni-candidates.txt`), vnStat traffic quota checks, diagnostic report structure, core health gate, speed-test stats; callers do probing (`src/health.rs:1-15`).
- `dns.rs` (2,415 lines): DNS settings incl. DoH via local dnscrypt-proxy with snapshot/rollback, DoT, custom entries, Cloudflare/Quad9 presets (`src/dns.rs:1-40`).
- `live.rs` (3,787 lines) / `ops.rs` (3,721 lines): live host operations (firewall, Fail2ban jails for SSH + every public proxy port, WARP split routing, IP allowlist, zram/swap, sysctl optimization, fail2ban, specified-IP access) and self-heal/auto-recover logic (`src/autorecover.rs`, `src/ops.rs:2407-2446`).
- `wallos_acme.rs` (1,563 lines): optional Wallos (Docker subscription tracker) install/upgrade/backup and ACME cert plumbing.

### 2.4 OTA and signing
- `ota_download.rs` (563 lines): `ota check` / `ota update`; fixed base `https://github.com/alariclin/A-Box/releases/download/abox-ota` (`ota_download.rs:34`), downloads `ota-meta-<arch>.json`, requires `protocol == "abox-ota-meta-v1"` (`215-217`), calls `apply::verify_ota_meta` (`220`), derives asset name from **verified** meta version+arch, downloads, verifies checksum/signature, stages atomically; stale stage cleanup.
- `apply::verify_ota_meta` (`apply.rs:2057-2070`) parses hardcoded `ed25519::ABOX_SIGNING_PUBKEYS` and verifies canonical signing bytes `b"abox-ota-meta-v1\n" || canonical_json(meta without signature)` (`ed25519.rs:38,68-73,129-150`), checks seq monotonic (`cur_seq`), rejects rollback.
- `ed25519.rs` (1,189 lines): self-contained RFC 8032 verify + sign, SHA-512, base64; rejects small-order public keys and R values (`ed25519.rs:60-63`); verification is variable-time only for public inputs (documented).
- Same signing key verifies mirror metadata, geo mirror metadata, A-Check/test script staging (`toolbox.rs:93,301,1038,1218`).
- Single trust root: `["release-2026:7V4PBUUVpnfYhKu5LBxACxywpYEtvnDpVpvFnSrOujQ="]` (`ed25519.rs:72-73`); rotation documented in `docs/SIGNING.md`.

### 2.5 Backup / diagnostics / auto-recovery
- Config backup/restore uses versioned manifest + recovery key exported via `--export-backup-key`; legacy backups converted via `--convert-legacy-backup` (`README.md:149,168-169`, `apply.rs:880+`).
- Diagnostics export is redacted (`README.md:107`); `bootstrap_guard.rs` installs cron jobs (`guard tick` every 5 min, `guard probe` every minute, `guard geo` daily 03:17, `guard traffic` every minute, `trial-check`; systemd/OpenRC equivalents) with `ABOX_RS_ALLOW_LIVE=1 ABOX_RS_ALLOW_PROD_APPLY=1` (`ops.rs:2407-2446`).
- `autorecover.rs` handles recovery flows; `--self-test` runs built-in tests.

## 3. Capability matrix

| Capability | Status | Evidence / notes |
|---|---|---|
| Multi-core deployment (Xray, sing-box, Hysteria2, shadowsocks-rust) | Fully implemented | `src/core.rs:1-30`, `src/service.rs`, `README.md:59-78` |
| Hysteria 2 official server core + sing-box Hy2 | Fully implemented | menu entries 4/9 (`README.md:66-67`), `src/core.rs` `CoreKind` hy2, `src/cert.rs:1-14` |
| Multiple instances of a protocol / core | Fully implemented | per-tag registries `users.d/<core>__<tag>.json` (`src/users.rs:1-10`), README `121-122` |
| Multi-user management per node | Fully implemented | `src/users.rs:1-25` (add/remove/sync, disabled/blocked/quota_gb), README `119-120` |
| Protocols: VLESS-Reality, VLESS+SS-2022, SS-2022, Trojan-Reality, TUIC, AnyTLS, SOCKS5, ShadowTLS, Snell v6, VLESS-XHTTP-Reality, VLESS native encryption | Fully implemented | `src/proto.rs`, `src/proto2.rs`, `src/core.rs`, `README.md:80-94,129` |
| Argo CDN (Cloudflare Tunnel) | Fully implemented | `src/argo_cdn.rs` (2,354 lines), `README.md:91` |
| Subscriptions / share links / QR | Fully implemented (local file export) | `toolbox.rs:1-15` `rebuild_subscription` -> `etc/ddr/subscribe/uri-list.txt(.b64)`; no network subscription server; README `127`, `119-120` |
| TLS certs (self-signed, ACME auto-renew, manual, Wallos ACME) | Fully implemented | `src/cert.rs`, `src/core.rs:3310-3330`, `src/wallos_acme.rs` |
| WARP & split routing | Fully implemented | `src/ops.rs`, `live.rs`, README `131,137` |
| CN block (geoip/geosite derived policy) | Fully implemented | `src/cnblock.rs:1-20`, `src/toolbox.rs` `geo_update` |
| DNS settings (DoH via dnscrypt-proxy, DoT, rollback) | Fully implemented | `src/dns.rs:1-40` |
| Firewall / Fail2ban / IP allowlist / SSH hardening | Fully implemented | `src/ops.rs`, `live.rs`, README `135,143` |
| SNI candidate ranking / diagnostics / speed tests | Fully implemented | `src/health.rs`, `data/sni-candidates.txt`, `toolbox.rs` |
| Backup / restore with recovery key | Fully implemented | `apply.rs:880+`, README `149` |
| Declarative manifest deploy/policy/upgrade (`--plan`/`--apply`) | Fully implemented | `src/manifest.rs:1-30`, `src/apply.rs`, fixtures under `tests/fixtures/samples/manifests/` |
| Transactional apply with rollback + fault injection | Fully implemented | `src/tx.rs`, `Cargo.toml:21-32`, `tests/apply_fault.rs` |
| OTA updater with Ed25519 signed meta + rollback protection | Fully implemented | `src/ota_download.rs`, `src/apply.rs:2057-2070`, `src/ed25519.rs:68-150` |
| Signed core/geo/Wallos mirrors | Fully implemented | `src/toolbox.rs:93,301`, `.github/workflows/{update-core-mirror,update-geo-mirror,update-mirrors,sign-core-mirror-metadata,sign-wallos-sha256sums}.yml` |
| Auto-recovery / guard cron jobs | Fully implemented | `src/autorecover.rs`, `src/bootstrap_guard.rs`, `ops.rs:2407-2446` |
| 6-language UI incl. Persian RTL | Fully implemented | `src/i18n*.rs`, `src/i18n_data.rs` 19,610 lines |
| Windows / macOS support | Not found | Linux only (systemd/OpenRC, musl, openat2) |
| Web panel / HTTP API / database | Not found | CLI/TUI only; no server code |
| Multi-server central management | Not found | per-host tool only |
| Hysteria2 traffic quota enforcement via stats API | Partially implemented | README `123`: per-user traffic is **read-only reconciliation**, warns at 80%, never kicks |
| Telegram / webhooks / email notifications | Not found | no notification modules (alerts are local/TUI only per README `123` "outbound alerts") |
| Tests | Fully implemented | 9 integration suites/61 entries + extensive unit tests in modules; fixtures for normal/below-floor/dirty/missing |

## 4. Security findings (initial)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| ABX-01 | Info (positive) | Strong supply-chain design: Ed25519-signed OTA metadata with hardcoded trust root, monotonic seq (rollback protection), asset name derived from verified meta, GitHub release digest verification for cores, signed mirrors/geo/A-Check/test staging; CI gate workflows. | `src/ed25519.rs:68-150`, `src/apply.rs:2057-2070`, `src/ota_download.rs:1-35,215-220`, `src/core.rs` digest funcs, `.github/workflows/` |
| ABX-02 | Low | Single Ed25519 trust root (`release-2026:...`) with no threshold/multi-sig; key rotation requires shipping a new binary containing both keys; compromise of signing key + GitHub release requires emergency rotation. | `src/ed25519.rs:68-73` |
| ABX-03 | Low | Verification path is variable-time (documented: inputs public), and pure-Rust crypto is home-grown (SHA-512, base64, field arithmetic) rather than audited crate; small-order checks implemented, tests in `tests/ed25519_verify.rs`. Increased review burden. | `src/ed25519.rs:1-63` |
| ABX-04 | Medium | Tool shells out to system `curl`/`openssl`/`systemctl`/`iptables`/`nft` via argv (no shell injection by construction); trust therefore rests on `PATH` resolution for those binaries when run as root. Not verified whether absolute paths are enforced for every tool. | `src/apply.rs:1-8`, `Cargo.toml:41-50` |
| ABX-05 | Medium | Cron entries installed by guard/ACME units export `ABOX_RS_ALLOW_LIVE=1 ABOX_RS_ALLOW_PROD_APPLY=1` for `/usr/local/bin/abox-rs`; any local user able to replace/write that path (or influence cron env) would get root-level apply. Paths under `/usr/local/bin` root-owned mitigate; not verified against symlink planting. | `src/ops.rs:2407-2446`, `src/core.rs:3310-3330`, `src/wallos_acme.rs:1074-1111` |
| ABX-06 | Medium | Secrets (user registries, `.env`, certificates/keys, backups) live under `/etc/ddr` root-only; user registry files mode 0600 (`users.rs:1-8`); backup export uses a recovery key (`apply.rs:880+`) - encryption algorithm/KDF not traced in this pass. Manifest validation rejects secrets in manifest JSON at any depth (`manifest.rs:1-10`). | `src/users.rs:1-10`, `src/manifest.rs:1-10`, `src/apply.rs:880-900` |
| ABX-07 | Info (positive) | `safe_open.rs` uses `openat2` with `RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS|RESOLVE_NO_XDEV` and `O_NOFOLLOW` fallback with `st_dev` mount-crossing check; `apply.rs` refuses symlinks under root and edits `.env` losslessly; `tx.rs` atomic writes with RAII rollback. Defends against symlink attacks on root-managed state. | `src/safe_open.rs:1-40`, `src/apply.rs` helpers, `src/tx.rs` |
| ABX-08 | Info | Upstream test scripts optionally fetched "latest" with structural sanity check (fallback to pinned signed copies) - remote-code execution of third-party scripts when operator chooses speed test; mitigated by signature check/pinned fallback and opt-in. | `README.md:115,117`, `src/toolbox.rs:1038,1218` |
| ABX-09 | Info | Hysteria2 per-user quota is read-only/warn-only ("never kicks"); no forced enforcement. | `README.md:123` |
| ABX-10 | Info | Very large single-author codebase (~100k lines Rust incl. i18n, 16k-line `main.rs`) with GPL-3.0; bus-factor/maintenance risk; however extensive comments, tests, CI gates and README-pin verification tooling (`tools/check-readme-pins.py`, `verify-*` workflows) show discipline. | module sizes, `.github/workflows/` |

## 5. Quality / maintainability

- Exceptional engineering discipline for a shell-installer replacement: zero heavy dependencies (std + serde_json + libc), explicit Executor seam for testability, sandbox/prod-apply gates, transactional rollback, symlink-safe reads, fault-injection tests, version metadata alignment enforced in `build.rs`, CI verification gates (`verify-core-versions-gate.sh`, `verify-publish-gate.sh`, `verify-core-mirror-live.sh`, `readme-pin.yml`), signed releases/mirrors, rich integration fixtures.
- Very large codebase concentrated in a few huge files (`main.rs` 16k lines; `bootstrap_guard.rs` 6.5k; `i18n_data.rs` 19.6k generated by `scripts/gen-i18n-data.py`) - review and navigation cost high; module doc-comments are unusually detailed and explain invariants vs Bash baseline.
- Maintains Bash parity contracts (`.managed-core-files.tsv`, users.d schema, `.cn-block-policy.json`) and includes migration/compat aliases; strong for upgrades, but locks design to legacy state layout.
- No network service surface to attack; security focus is local-root safety and supply chain, both explicitly addressed.

## 6. Reusability / recommended approach

- Licence GPL-3.0-only: any reuse makes derivative GPL; for a platform intended to be proprietary, use as **design reference only**.
- Ideas directly worth adopting (clean-room, any language):
  - **Declarative manifest with `--plan` / `--apply`** and secret-rejection validation for reproducible deployments - maps well to a management platform's desired-state model.
  - **Ownership manifest with SHA-256 per managed file** (`F|D<TAB>srv<TAB>path<TAB>sha256`) so the tool knows exactly which files on a node it owns and can safely roll back/cleanup.
  - **Transactional writes** (temp+rename, journal/rollback, fault-injection tests) and **symlink-safe reads** (`openat2` flags) for any root-level agent.
  - **Signed update metadata** pattern: signed JSON meta (Ed25519 trust root, domain-separated canonical bytes, monotonic sequence) + asset name derived from verified meta + checksum of artifact; mirrors treated as transport only and signed separately. Directly applicable to a platform's updater and node binary distribution.
  - **Recovery-key backup** exports and legacy backup conversion.
  - **Multi-user registry per core/protocol tag** with encoded filenames and JSON-content truth, plus per-user share-link generation.
  - **Guard/auto-recover cron jobs** (probe, geo, traffic, tick) and **redacted diagnostics export**.
  - **SNI candidate scoring** (4,088 embedded candidates) as a reusable data/algorithm idea for Hysteria2/Reality SNI selection.
- Limitations for our platform: single-host only, no HTTP API/DB/panel, no multi-node control, GPL, Rust-only implementation with system binary dependencies. Not a candidate for the platform control plane; is an excellent reference for the **node agent / deployment & hardening layer**.

## 7. Open questions

- Specific backup encryption/KDF details (recovery key handling in `apply.rs:880+` and backup manifest crypto) not traced line-by-line.
- Whether all external binaries invoked via `Executor` are resolved with absolute paths (PATH-hijack resistance as root).
- `argo_cdn.rs` handling of cloudflared credentials and tunnel tokens (not inspected).
- Exact set and coverage of unit tests vs integration tests (61 `#[test]`/fn entries only in `tests/`; many more inline unit tests in modules not counted).
- ACME implementation details (acme.sh vs built-in ACME; account key storage) not inspected.
