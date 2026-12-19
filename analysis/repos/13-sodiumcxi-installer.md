# Technical Report #13 - `SodiumCXI/hysteria2-installer`

Phase 2 source-code analysis. 5 tracked files: `install.sh` (19 lines), `h2` (487 lines, management tool), `README.md` (29 lines), `LICENSE` (21 lines), `.gitattributes` (1 line). Default-branch `HEAD` `29b0b31` (2026-11-05, "feat: harden server setup and add h2 update", 34 commits). Static inspection only; no code executed.
Licence: **MIT** (`LICENSE:1-3`, "Copyright (c) 2026 SodiumCXI").

## 1. Architecture

| Layer | Technology | Evidence |
|---|---|---|
| Bootstrap | `install.sh`: root check, downloads `h2` from raw.githubusercontent to `h2.new`, `chmod +x`, atomic `mv` to `/usr/local/bin/h2`; if `/etc/hysteria/.state` exists runs `h2 update`, else `h2 install </dev/tty` | `install.sh:1-19` |
| Manager | Single Bash CLI `h2` (`status|key|modify|useradd|userdel|userlist|update|uninstall|help`), `set -euo pipefail`, fixed `PATH`, strict validators for port/SNI/user/secret | `h2:1-27,465-487` |
| Core | Official `get.hy2.sh` installer invoked as `bash <(curl -fsSL https://get.hy2.sh/)` (unpinned); binary service `hysteria-server` (upstream unit) with drop-in override | `h2:237-284,286-298,416-463` |
| Config | `/etc/hysteria/config.yaml` generated from `.state` + `.users`; `/etc/hysteria/.state` (mode 600) and `.users` (mode 600); self-signed ECDSA P-256 cert `/etc/hysteria/server.crt` / `server.key` (36500 days, CN = server IP, no SAN) | `h2:11-18,41-95,259-263` |
| Auth | Mode 1: single `auth.type: password` + `password`; Mode 2: `auth.type: userpass` + `userpass: {"user": "pass"}`; secrets validated `[A-Za-z0-9._~-]{8,128}`, random 16-char alnum; `ignoreClientBandwidth: true` in userpass mode | `h2:26,54-64,184-235,377-403` |
| Obfs | Always Salamander with random 16-char password (can be changed via `modify`) | `h2:244,75-78,360` |
| ACL | Inline ACL rejecting loopback/private/link-local/TCP-25 (`reject(all, tcp/25)`) | `h2:80-94` |
| TLS pinning in URI | `pinSHA256` = SHA-256 fingerprint of self-signed cert, included in `hysteria2://...&insecure=1&pinSHA256=...` share URI; `sni` configurable (default `google.com`) | `h2:173-182` |
| System tuning | `/etc/sysctl.d/99-hysteria.conf` (`rmem_max`/`wmem_max` 16 MiB) applied via `sysctl -p`; systemd drop-in `/etc/systemd/system/hysteria-server.service.d/override.conf`: `HYSTERIA_DISABLE_UPDATE_CHECK=1`, `Restart=on-failure`, `RestartSec=3`, `Nice=-5` | `h2:97-110` |
| Permissions | `/etc/hysteria` 750 `root:hysteria`; config & key 640 `root:hysteria`; cert 644; state/users 600 | `h2:97-103,41-52,228-235` |
| Commit/rollback | `_backup` copies config/state/users to `.bak`; `_commit` writes new files, restarts service (`sleep 2`, `is-active`), restores backups and restarts old config on failure | `h2:130-159,300-307` |
| Firewall | ufw: `allow $port/udp` / `delete allow old/udp`; legacy cleanup `_fw_drop_legacy_tcp` | `h2:112-128,272-274,368-371` |
| Tests / CI | **None** | tree listing |

## 2. Execution flow

- `h2 install` (`237-284`): requires `openssl`; detects external IP via `api.ipify.org`/`ifconfig.me` and validates `[0-9a-fA-F:.]+`; defaults `PORT=443 SNI=google.com KEY_NAME=Hysteria2`; random obfs password; prompts settings (`_ask_settings`: port 1-65535, SNI `[A-Za-z0-9.-]+`, key name), auth mode (`_ask_auth`: single password or users with first username); runs `get.hy2.sh`; generates self-signed EC cert; writes state/config (`_sync_users` creates `.users` with one random 16-char password in users mode); `_setup_system`; ufw; enables service; `_restart` (2 s wait, `is-active`); prints `cmd_key` URIs.
- `h2 modify` (`352-375`): re-prompts port/SNI/key name, obfs password (`random` regenerates), auth mode and password; `_backup`, `_sync_users`, `_commit`; if port changed opens new ufw port and closes old; prints keys.
- `h2 useradd <user>` / `userdel <user>` / `userlist` (`377-414`): only in users mode; lowercases username, validates `[a-z0-9_-]{1,32}`, prevents duplicates and deleting the last user; appends `user:rand16` or filters line into `.users`; commits with backup/rollback; prints URI for new user. Note `.users` plaintext `user:password`, mode 600.
- `h2 update` (`286-298`): runs `get.hy2.sh` again, downloads new `h2` to `.new`, atomic replace, `exec h2 _apply` (which re-runs `_setup_system`, `_backup`, `_commit`, legacy firewall cleanup).
- `h2 key` (`337-350`): prints single URI or one per user; single URI contains URL-encoded password plus `obfs=salamander`, `obfs-password`, `sni`, `insecure=1`, `pinSHA256`, fragment key name; user URIs use `user:pass` percent-encoded before `@`.
- `h2 uninstall` (`416-463`): confirmation, stops/disables service, runs official `--remove`, removes wants symlinks and drop-in dir, removes sysctl file, `userdel -r hysteria`, removes `/etc/hysteria`, closes ufw port, deletes `/usr/local/bin/h2`.
- `_load_state` (`30-39`) parses quoted `KEY="VALUE"` lines, with legacy migration of `MASQ_URL` into `SNI` + `LEGACY=1`.

## 3. Capability matrix

| Capability | Status | Evidence |
|---|---|---|
| Hysteria 2 single-server install | Fully implemented | `h2:237-284` |
| Single-password auth | Fully implemented | `h2:62-64,203-226` |
| Multi-user (`userpass`) auth + CLI user CRUD | Fully implemented | `h2:56-61,203-235,377-414` |
| Salamander obfs (mandatory) | Fully implemented | `h2:75-78,244` |
| ACL blocking private ranges + SMTP | Fully implemented | `h2:80-94` |
| Self-signed cert + `pinSHA256` in URI | Fully implemented (but **no SAN**, 36500 days, `insecure=1` still present in URI) | `h2:176-182,259-263` |
| Configurable SNI / port / key name | Fully implemented | `h2:173-178,184-192` |
| Port hopping | Not found | no listen range/NAT logic |
| ACME / domain certificates | Not found | self-signed only |
| Masquerade | Not found (no masquerade block emitted; core default 404) | `h2:66-94` |
| Traffic stats / quotas / expiry | Not found | – |
| Subscription server / QR | Partially implemented (URIs printed; README links only; no QR generation, no HTTP subscription) | `h2:337-350` |
| System tuning & service drop-in | Fully implemented | `h2:97-110` |
| Transactional config apply with rollback on failed restart | Fully implemented | `h2:136-159` |
| Self-update (core + manager) | Partially implemented (unpinned `get.hy2.sh` + unpinned `h2` download; no checksum/rollback) | `h2:286-298,10,292-294` |
| Uninstall | Fully implemented | `h2:416-463` |
| Firewall (ufw only) | Partially implemented (warns if ufw absent; no firewalld/nftables/iptables) | `h2:112-128` |
| Tests / CI | Not found | tree listing |
| Panel / web UI | Not found | – |

## 4. Security findings (initial)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| SOD-01 | Medium | Unpinned remote code as root: `install.sh` (designed for `curl | bash`) and `h2 update` execute `get.hy2.sh` and download `h2` from GitHub raw with no checksum/signature; core binary installed via `get.hy2.sh` unverified. | `install.sh:8-19`, `h2:255,288,292-294` |
| SOD-02 | Medium | Self-signed certificate has `CN=${SERVER_IP}` only, **no SAN extension**; SNI defaults to `google.com`, so hostname verification would fail; URI sets `insecure=1` alongside `pinSHA256`. Whether the Hysteria client enforces the pin when `insecure=1` is up to core semantics (#1); if pin is ignored in insecure mode, MITM protection is lost. The server's own TLS SNI guard may reject clients using SNI not covered by cert (not verified). | `h2:173-178,259-263` |
| SOD-03 | Low | `.users` stores per-user plaintext passwords in `/etc/hysteria/.users` (mode 600, group root); `h2 key` prints all secrets to terminal; config file group-readable by `hysteria` (contains all passwords). Acceptable for Hysteria's own userpass requirement but no hashing option exists in core. | `h2:56-61,228-235,337-350` |
| SOD-04 | Low | `cmd_update` re-downloads and replaces `h2` before re-applying config; if new `h2` has a bug or download is malicious, root execution. `_commit` rollback only covers config file/restart failure, not updates. | `h2:286-307` |
| SOD-05 | Low | `_uri_user` percent-encodes username/password in `hysteria2://user:pass@...`; the single-password URI encodes only the password. URI includes `insecure=1` and `pinSHA256` in query; some clients may not parse `pinSHA256` query param (client compatibility unknown). | `h2:161-182` |
| SOD-06 | Low | `_fw_open` only supports ufw; on systems without ufw the port is not opened (warning only). No IPv6-specific firewall handling (ufw rule covers both if enabled). | `h2:112-118` |
| SOD-07 | Low | `_load_state` sources state by parsing lines into variables with `printf -v "$k"` restricted by case list (not `eval`/`source`) — good; but `cmd_modify` switching from users mode to single mode sets random `AUTH_PASS` without prompting (user cannot choose a password when switching modes unless running modify again). | `h2:30-39,203-235` |
| SOD-08 | Info (positive) | Strong input validation (`_valid_port`, `_valid_sni`, `_valid_user`, `_valid_secret`), no `eval`, fixed PATH, `set -euo pipefail`, backups + automatic rollback on restart failure, explicit permissions (0700/600/640), state file not sourced. | `h2:3-7,23-26,41-52,97-103,136-159` |
| SOD-09 | Info | No masquerade config: Hysteria responds 404 to HTTP probes, less convincing than a proxy/file masquerade; no port hopping. | `h2:66-94` |

## 5. Quality / maintainability

- Cleanest of the Group D scripts: strict mode, quoted heredocs, validators, `PATH` pinning, transactional apply with rollback, legacy state migration (`MASQ_URL` → SNI), clear help/status output.
- Small surface: 487 lines + 19-line bootstrap; no dead code observed; comments sparse but code self-explanatory.
- Gaps: no tests/CI; no cert SAN/ACME; no masquerade; no port hopping; firewall only ufw; update path unverified; README doesn't mention self-signed-only limitation or lack of masquerade.

## 6. Reusability / recommended approach

- MIT licence: reusable with attribution.
- Adoptable patterns:
  - Strict validators for user/secret/SNI/port with `random` keyword for regeneration.
  - `_backup` → write → restart → health check → restore-on-failure commit loop.
  - `pinSHA256` computation and inclusion in share URI; `ignoreClientBandwidth: true` in userpass mode.
  - Systemd drop-in override (`HYSTERIA_DISABLE_UPDATE_CHECK=1`, `Restart=on-failure`, `Nice=-5`) and sysctl buffer tuning.
  - Per-user `userpass` map generation and CLI CRUD refusing to delete last user.
  - Inline ACL rejecting private/loopback ranges and SMTP port as a sane default baseline.
- Avoid: cert without SAN + insecure URI; unpinned `curl|bash` updates; plaintext-only firewall support.

## 7. Open questions

- Whether Hysteria client honours `pinSHA256` when `insecure=1` is also set, and whether server `tls.sniGuard` accepts a certificate whose CN is the IP while client sends `sni=google.com` (core behaviour from #1 not cross-checked here).
- Whether `hysteria2://user:pass@host` userinfo form is accepted by all target clients for `userpass` mode.
- Why mode switch to single password generates a random secret without prompting (deliberate or oversight).
