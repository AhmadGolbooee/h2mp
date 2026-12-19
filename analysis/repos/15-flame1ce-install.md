# Technical Report #15 - `flame1ce/hysteria2-install`

Phase 2 source-code analysis. 4 tracked files: `README.md` (25 lines), `hysteria2-install-main/hy2/hysteria.sh` (513 lines), `hysteria2-install-main/hy2/install_server.sh` (1049 lines, vendored official apernet installer, `SPDX-License-Identifier: MIT`, `Copyright (c) 2023 Aperture Internet Laboratory`, `install_server.sh:6-7`), `hysteria2-install-main/hy2/sing-hy2.json` (104 lines). Default-branch `HEAD` `110a498` (2023-09-13, "Update README.md", 33 commits). Static inspection only; no code executed.
Licence: **no repository-level `LICENSE` file**; README thanks `Ptechgithub` (the unavailable #14 project). The vendored `install_server.sh` alone carries MIT/SPDX from Aperture. Treat the repository as unlicensed / reference-only (the vendored official script is MIT).

## 1. Architecture

| Layer | Technology | Evidence |
|---|---|---|
| Form factor | Single Bash menu script (Chinese) modelled on Ptechgithub/Misaka-blog style; root check; OS detection Deb/Ubuntu/CentOS/Amazon/Fedora with apt/yum only | `hysteria.sh:22-49,487-513` |
| Core install | Downloads and runs **Misaka-blog's** `install_server.sh` from raw.githubusercontent (`https://raw.githubusercontent.com/Misaka-blog/hysteria-install/main/hy2/install_server.sh`), then deletes it; a copy of apernet's `install_server.sh` is vendored in repo (not used by the script) | `hysteria.sh:225-227`; `install_server.sh:1-60` |
| Certificates | Three modes: (1) self-signed Bing-like cert `/etc/hysteria/cert.crt`+`private.key` (`CN=www.bing.com`, 36500 days, **chmod 777 private key**), (2) acme.sh standalone with Let's Encrypt (`/root/cert.crt`, `/root/private.key`, cron renewal line in `/etc/crontab`, `chmod a+x /root`), (3) user-supplied cert/key paths + domain | `hysteria.sh:55-149` |
| Server config | `/etc/hysteria/config.yaml`: `listen: :$port`, `tls.cert/key`, fixed QUIC window values (16/32 MiB), `auth.type: password`, `masquerade.proxy.url https://$proxysite rewriteHost: true` | `hysteria.sh:241-264` |
| Port hopping | Optional `iptables`/`ip6tables` PREROUTING `DNAT --to-destination :$port` for UDP range `firstport:endport`, saved with `netfilter-persistent save`; before port selection the script **flushes entire `nat PREROUTING` chain** (`iptables -t nat -F PREROUTING`) | `hysteria.sh:151-193` |
| Clients | Generates `/root/hy/hy-client.yaml`, `hy-client.json` (socks5 127.0.0.1:5678, `fastOpen: true`, `insecure: true`, `hopInterval: 30s`, same QUIC windows) and `/root/hy/url.txt` (`hysteria2://auth@ip:port,range/?insecure=1&sni=domain#Hysteria2-misaka`) | `hysteria.sh:273-331` |
| Management menu | Install, uninstall, start/stop/restart, change port/password/cert/masquerade site, show configs | `hysteria.sh:351-513` |
| Tests / CI | **None** | tree listing |

## 2. Execution flow

- `insthysteria` (`207-349`): detects WARP (wgcf/warp-go) and temporarily stops it to read real IP; updates packages and installs `curl wget sudo qrencode procps iptables-persistent netfilter-persistent`; downloads and runs Misaka `install_server.sh` (unpinned, can be run from any directory); checks `/usr/local/bin/hysteria`; then `inst_cert` → `inst_port` → `inst_pwd` (8 hex from `date +%s%N | md5sum`, or user value with no validation) → `inst_site` (default `en.snu.ac.kr`); writes server config; computes `last_port="$port,$firstport-$endport"` for share config; writes client YAML/JSON/URL to `/root/hy`; `systemctl enable/start hysteria-server`; checks status with `grep -w active`; prints configs.
- `inst_cert` (`55-149`): mode 2 checks existing `/root/cert.crt|private.key|ca.log`; if absent checks WARP, detects real IP, asks domain, verifies A/AAAA via `ipget.net`, installs cron, downloads and runs `get.acme.sh` (unpinned), issues `--standalone -k ec-256 --insecure`, installs cert to `/root`, writes domain to `/root/ca.log` and appends `0 0 * * * root bash /root/.acme.sh/acme.sh --cron -f` to `/etc/crontab`; mode 1 generates EC key P-256 and self-signed cert `CN=www.bing.com` and **chmods both cert and private key 777**; `hy_domain` used as SNI.
- `inst_jump` (`168-193`): optional port hopping: prompts start/end port (validated ordering only), adds `iptables` and `ip6tables` DNAT PREROUTING rules for UDP range, saves via `netfilter-persistent save` (silent if missing).
- `changeport`/`changepasswd`/`change_cert`/`changeproxysite` (`388-459`): string-`sed` edits config and the two client files at hard-coded line numbers, then restarts service. `changeproxysite` edits `/etc/caddy/Caddyfile` rather than the server's `masquerade.proxy.url` in `/etc/hysteria/config.yaml` and does not update client configs — inconsistent with installation path.
- `unsthysteria` (`351-360`): stops/disables service, deletes `/lib/systemd/system/hysteria-server*.service`, `/usr/local/bin/hysteria`, `/etc/hysteria`, `/root/hy`, `/root/hysteria.sh`, **flushes nat PREROUTING**, saves netfilter.
- Vendored `install_server.sh` (1049 lines) is the upstream Hysteria installer (fetches latest release via GitHub API, creates user `hysteria`, writes systemd units, downloads binary; supports `--local`, `--version`; MIT). Not invoked by `hysteria.sh` (which downloads the Misaka copy instead), but same family.

## 3. Capability matrix

| Capability | Status | Evidence |
|---|---|---|
| Hysteria 2 single-server install | Fully implemented (via external Misaka script, not the vendored one) | `hysteria.sh:207-233`, `install_server.sh` |
| OS support | Partially implemented (Debian/Ubuntu/CentOS/Amazon/Fedora via apt/yum only; no Arch/Alpine/openSUSE) | `hysteria.sh:22-42` |
| Certificates: self-signed / acme.sh standalone / custom paths | Fully implemented | `hysteria.sh:55-149` |
| Certificate renewal | Partially implemented (acme.sh cron line in `/etc/crontab`; `--insecure` used; no reload hook) | `hysteria.sh:101-114` |
| Port hopping | Partially implemented (iptables+ip6tables DNAT + netfilter-persistent; **flushes whole nat PREROUTING chain**; no cleanup of previous range on change; uninstall flushes whole chain) | `hysteria.sh:151-193,351-360` |
| Password auth | Fully implemented (single password; weak random 8 hex if blank) | `hysteria.sh:195-199` |
| Obfuscation (Salamander/Gecko) | Not found | `hysteria.sh:241-264` |
| Masquerade (proxy reverse-proxy) | Fully implemented (masquerade.proxy.url; changing site via menu is buggy) | `hysteria.sh:201-205,259-264,449-459` |
| QUIC tuning | Partially implemented (fixed 16/32 MiB windows; `fastOpen: true`; hopInterval 30s) | `hysteria.sh:249-253,286-304` |
| Multi-user / quotas / stats | Not found | – |
| Client configs (YAML/JSON/URI) | Fully implemented (static, generated once; insecure=true) | `hysteria.sh:280-331` |
| QR code | Not found in script (qrencode installed but not used; URL printed only) | `hysteria.sh:223,330-348` |
| Subscription server / panel | Not found | – |
| Service management | Fully implemented (systemd start/stop/restart/show) | `hysteria.sh:362-386` |
| Config modification | Partially implemented (sed line-number edits; masquerade change edits wrong file) | `hysteria.sh:388-476` |
| Uninstall | Partially implemented (deletes paths and flushes all nat PREROUTING rules; does not remove acme.sh/cron/caddy) | `hysteria.sh:351-360` |
| Core update | Not found (only uninstall/install) | `hysteria.sh:487-511` |
| Tests / CI | Not found | tree listing |

## 4. Security findings (initial)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| FLM-01 | Critical | Self-signed private key and certificate are `chmod 777` (world-writable/readable). Any local user can read the TLS private key or replace cert/key with their own, enabling MITM of the proxy. | `hysteria.sh:140-145` |
| FLM-02 | High | Unpinned remote scripts executed as root: `wget -N https://raw.githubusercontent.com/Misaka-blog/hysteria-install/main/hy2/install_server.sh; bash install_server.sh` from the current working directory (also vulnerable to a pre-existing malicious `./install_server.sh`? `wget -N` only overwrites if remote newer; if download fails, stale/local file is executed) and `curl https://get.acme.sh | sh`; no checksums. | `hysteria.sh:101,225-227` |
| FLM-03 | High | `chmod a+x /root` (grants traverse to all users) and stores TLS private key + fullchain in `/root/private.key`/`/root/cert.crt`; acme.sh lives in `/root/.acme.sh`; with default `/root` permission 700 previously, this weakens it. | `hysteria.sh:64-67,110` |
| FLM-04 | High | Port-hopping setup and uninstall **flush the entire `iptables -t nat PREROUTING` chain** (also on install: `inst_port` flushes; uninstall flushes; `iptables -t nat -F PREROUTING`), destroying unrelated Docker/container/port-forward NAT rules on the host. | `hysteria.sh:152,356` |
| FLM-05 | Medium | YAML values interpolated unquoted (`$auth_pwd`, `$proxysite`, `$cert_path`, `$key_path`): password/domain/site input is not validated; newline or YAML-special characters can inject config keys, and the user-supplied password allows arbitrary strings; `sed` replacements in `changepasswd` allow regex metacharacters. | `hysteria.sh:195-204,241-264,413-428` |
| FLM-06 | Medium | Self-signed cert CN=www.bing.com with no SAN; client configs hard-code `insecure: true`, disabling certificate validation (while masquerading with SNI bing.com may fail SNI guard / hostname). | `hysteria.sh:140-147,286-289,309-312` |
| FLM-07 | Medium | Password default generated as 8 hex chars from timestamp MD5 (predictable-ish, 32 bits); no minimum length validation for user-supplied password. | `hysteria.sh:195-198,416-418` |
| FLM-08 | Medium | External installer is fetched from a **third-party fork** (Misaka-blog) at runtime rather than the project's own vendored official `install_server.sh`; combined with FLM-02 this is an unverified supply chain. | `hysteria.sh:225-226`, vendored `install_server.sh:6-7` |
| FLM-09 | Low | `changeproxysite` edits `/etc/caddy/Caddyfile`, not `/etc/hysteria/config.yaml`'s `masquerade.proxy.url`, and never updates client configs; menu action silently does nothing for Hysteria's masquerade (and may fail if Caddyfile absent). | `hysteria.sh:449-459` |
| FLM-10 | Low | `changeport`/`changepasswd` patch files by fixed line numbers (`sed "1s"`, `"3s"`, `"6s"`), brittle to any config formatting change; port hopping NAT rules are not updated when port changes (rules still redirect to old port via `to-destination :$oldport`? they redirect to `:$port` value baked at install time) → hopping breaks after port change. | `hysteria.sh:388-447` |
| FLM-11 | Low | No LICENSE at repository root; README references and thanks Ptechgithub (unavailable #14). Only vendored `install_server.sh` has SPDX MIT/Aperture header. | tree listing, `README.md` |
| FLM-12 | Info | `inst_cert` mode 2 verifies domain A/AAAA via third-party `ipget.net` (privacy: leaks intended domain; correctness depends on third party); acme.sh issued with `--insecure` meaning standalone TLS validation of ACME server skipped; cron line appended directly to `/etc/crontab`. | `hysteria.sh:89,106-114` |

## 5. Quality / maintainability

- Dated (last commit 2023-09) and crude: heavy copy of a Ptechgithub-style script, Chinese-only, root-only, `sed` line-number patching, no error handling around many steps, no tests/CI/licence, runtime dependency on a third-party fork's installer.
- The vendored `install_server.sh` is upstream-quality MIT code but **unused** by `hysteria.sh` — a sign the script was adapted and then broken apart.
- Some good touches: checks running WARP before IP detection, checks domain resolves to VPS before ACME, uses `netfilter-persistent save`, IPv6 bracket handling in client config, verifies port availability with `ss`.

## 6. Reusability / recommended approach

- **Unlicensed (reference only)**; the vendored `install_server.sh` is MIT (Aperture) but it is an old copy of the official installer.
- Ideas: WARP pause/restore around public-IP and ACME checks; domain-to-VPS IP verification; acme.sh standalone with cron renewal; client `hopInterval` and dual YAML/JSON config output.
- Avoid everything in FLM-01..FLM-10: world-writable keys, `chmod a+x /root`, flushing global nat chains, line-number sed edits, third-party unpinned installer, `insecure: true` defaults, unvalidated heredocs.

## 7. Open questions

- `sing-hy2.json` (104 lines) appears to be an unrelated/example Sing-box config; not referenced by `hysteria.sh` (not read line-by-line).
- Whether the Misaka-blog installer at the referenced path still exists and what it does today (not fetched; external).
- Relationship to #14 (`Ptechgithub/hysteria-install`, UNAVAILABLE) is declared in README thanks only; no code-level lineage comparison possible.
