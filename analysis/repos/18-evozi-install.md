# Technical Report #18 - `evozi/hysteria-install`

Phase 2 source-code analysis. 8 tracked files: `README.md` (34 lines), `media/intro.png`, three Bash menu scripts — `hy2/hysteria2.sh` (685 lines), `hy1/hysteria1.sh` (713 lines), `slowudp/slowudp.sh` (721 lines) — each paired with a vendored/modified official `install_server.sh` (`hy2/install_server.sh` 1,076 lines, `hy1/install_server.sh` 1,047 lines, `slowudp/install_server.sh` 1,045 lines; all carry `SPDX-License-Identifier: MIT` / Aperture header at line 6, with an Evozi modification note at line 9). Default-branch `HEAD` `e7540bb` (2024-04-08, 16 commits, tags `v1.0.0`–`v1.0.3`). Static inspection only; no code executed.
Licence: **no repository-level `LICENSE` file** (unlicensed → reference-only). The three `install_server.sh` files are MIT (Aperture Internet Laboratory) with modifications.

## 1. Architecture

| Layer | Technology | Evidence |
|---|---|---|
| Form factor | Three independent root-only Bash menu scripts (English prompts, HTTP Injector branding, `export LANG=en_US.UTF-8`); interactive loop menu (1 install, 2 uninstall, 3 start/stop/restart, 4 change config, 5 show config, 6 update core, 7 show log, 0 exit) | `hy2/hysteria2.sh:1-11,648-685`, `hy1/hysteria1.sh`, `slowudp/slowudp.sh` |
| Lineage | Menu credits "Author: Misaka-blog | Forked: Ptechgithub"; `hy2/hysteria2.sh` is the English original from which #15 `flame1ce` is a Chinese translation/rework (similarity ≈ 0.55; `flame` also fixes `sni_hostIP`→`domainIP` at `15…/hysteria.sh:89-90`) | `hy2/hysteria2.sh:654`, README |
| Core (hy2) | Downloads and runs **its own copy** `hy2/install_server.sh` from raw GitHub (`wget -N …/evozi/hysteria-install/main/hy2/install_server.sh; bash install_server.sh`), a modified Aperture installer; `REPO_URL=https://github.com/apernet/hysteria`, `HY2_API_BASE_URL=https://api.hy2.io/v1`; installs `/usr/local/bin/hysteria` + systemd `hysteria-server` | `hy2/hysteria2.sh:285-295`, `hy2/install_server.sh:6-9,24-36` |
| Core (hy1) | Same pattern with `hy1/install_server.sh` (`REPO_URL=apernet/hysteria`, installs `/usr/local/bin/hysteria1`) — Hysteria **v1** | `hy1/hysteria1.sh:316-320`, `hy1/install_server.sh:26,35-36` |
| Core (slowudp) | Same pattern with `slowudp/install_server.sh`, which was **re-pointed to Evozi's repo** (`REPO_URL=https://github.com/evozi/hysteria-install`, `API_BASE_URL=…/repos/evozi/hysteria-install`) and installs `/usr/local/bin/slowudp` — a **closed-source binary developed by Evozi**; script explicitly warns "SlowUDP binary is closed source developed by Evozi, do you wish to continue install?" | `slowudp/install_server.sh:9,26,35-36,788-838`, `slowudp/slowudp.sh:308-333` |
| Server config (hy2) | `/etc/hysteria/config.yaml`: `listen: :$port`, `tls.cert/key`, `<obfs|obfs_disabled>:` block (`type: salamander`, `salamander.password`), fixed QUIC windows 16/32 MiB, `auth.type: password`, `masquerade.proxy url https://$proxysite rewriteHost: true` | `hy2/hysteria2.sh:303-331` |
| Server config (hy1) | `/etc/hysteria/config.json` generated from `inst_protocol` (`udp`/`faketcp`/`wechat-video`), `inst_port`, `inst_verification` (obfs+auth_str or auth only), `inst_speed` (up/down Mbps), `inst_resolv` (IPv4-first `46` / IPv6-first `64`) | `hy1/hysteria1.sh:164-180,282-308,328-345` |
| Server config (slowudp) | `/etc/slowudp/config.json` (`protocol`, `listen`, `resolve_preference`, `cert`, `key`, `alpn: h3`, `obfs`, `auth.mode: password`) | `slowudp/slowudp.sh:344-360` |
| Certificates | 1) self-signed EC P-256 `CN=$sni_host` (default `www.bing.com`), 36500 days, `/etc/hysteria/cert.crt|private.key`, **`chmod 777`**; 2) acme.sh standalone (Let's Encrypt, `--insecure`, cron line appended to `/etc/crontab`, `chmod -R 777 /root`, cert `/root/cert.crt|private.key`), domain verified against `ipget.net`; 3) custom cert/key paths + SNI | `hy2/hysteria2.sh:65-158` (also `hy1`, `slowudp` equivalents) |
| Port hopping (hy2) | Optional iptables + ip6tables `PREROUTING -p udp --dport first:end -m comment --comment "NAT … (PortHopping-hysteria)" -j DNAT --to-destination :$port`; persisted via `netfilter-persistent save` if active; **before every port change/install/uninstall the entire `nat PREROUTING` chain is flushed** (`iptables -t nat -F PREROUTING`, `ip6tables -t nat -F PREROUTING`) | `hy2/hysteria2.sh:172-220`, `delPortHoppingNat:178-184` |
| Client output (hy2) | `/root/hy/hy-client.yaml`, `hy-client.json` (native Hysteria YAML/JSON: server `ip:port,range`, auth, tls sni + `insecure: true`, obfs block, QUIC windows, `fastOpen: true`, `socks5 127.0.0.1:5080`, `hopInterval: 30s`), `/root/hy/url.txt` and `url-nohop.txt` (`hy2://…/?insecure=1&sni=…&obfs=salamander&obfs-password=…#HttpInjector-hysteria2`) | `hy2/hysteria2.sh:333-410` |
| Client output (slowudp) | `/root/slowudp/slowudp-client.json` (protocol, server, server_name, alpn h3, up/down Mbps, auth_str, obfs, insecure, retry, fast_open, hop_interval 60, socks5) and `clash-meta.yaml` | `slowudp/slowudp.sh:391-430+` |
| Management | change port / verification (auth vs obfs password) / certificate / masquerade site via `sed` on **hard-coded line numbers**; start/stop/restart (stop also disables unit); update core = re-run `install_server.sh`; show config = print URIs; show log = `journalctl -u hysteria-server -f`; uninstall removes units, `/usr/local/bin/hysteria`, `/etc/hysteria`, `/root/hy`, `/root/hysteria2.sh`, flushes NAT | `hy2/hysteria2.sh:433-646` |
| Tests / CI | **None** | tree listing |

## 2. Execution flow (hy2; hy1/slowudp mirror it)

1. Root check, OS detection via `/etc/os-release`/`hostnamectl`/`lsb_release`/`/etc/lsb-release` → Debian/Ubuntu/CentOS/Amazon/Fedora/Alpine; installs `curl` if missing (`hy2/hysteria2.sh:31-57`).
2. `installHysteria` (`267-431`): WARP detection via `cdn-cgi/trace`; if WARP on, brings `wgcf`/`warp-go` down, reads real IP via `ip.sb` (`realip:61-63`), brings WARP back; updates packages and installs `curl wget sudo qrencode procps iptables-persistent netfilter-persistent`; downloads `hy2/install_server.sh` from own repo main branch and runs it; aborts unless `/usr/local/bin/hysteria` exists.
3. Wizard: `inst_cert` → `inst_port` → `inst_verification` (`inst_obfs` sets `obfs_server_config_key="obfs"`; `inst_pwd` sets `obfs_server_config_key="obfs_disabled"`) → `inst_sni` (only self-signed path) → `inst_site` (default `speedtest.net`).
   - ACME path bug: `domainIP=$(curl -sm8 ipget.net/?ip="${sni_host}")` but the test is `if [[ $sni_hostIP == $ip ]]` (`hy2/hysteria2.sh:99-100`) — `sni_hostIP` is never assigned, so the comparison is empty-vs-IP and **ACME issuance always aborts with "domain IP does not match"**. (The fork #15 fixed this to `[[ $domainIP == $ip ]]`.)
   - `inst_port` (`161-176`) prompts port (default random 2000-65535), checks UDP occupancy via `ss -tunlp`, calls `delPortHoppingNat` (flush whole NAT PREROUTING), then `inst_jump` (`186-220`) offering single port or hopping range (defaults 10000-65535), adding DNAT rules and `netfilter-persistent save`.
4. Writes `/etc/hysteria/config.yaml` (`303-331`); in auth-only mode the `obfs_disabled:` key is still emitted as an unknown YAML block and also injected into client configs (`253,311-314,357,382`) and removed/renamed later via `sed`.
5. Builds `last_port` (`port,first-end`), IPv6 bracket `last_ip` (computed but the client files actually use raw `$ip` — `348-349,376,407`), writes client YAML/JSON and URIs (`348-410`), `daemon-reload`, `enable`, `start`, checks `systemctl status | grep -w active` (`412-419`), prints HTTP Injector import guide + URIs.
6. Post-install menu actions: `changeport` (`469-494`) re-prompts port, edits config line 1 and client files via `sed`, stop+start (start re-enables); `change_obfs`/`change_pwd` (`506-574`) read old password from **fixed line 20** and old obfs from **line 10** then sed across 6 files; `change_cert` (`576-594`) edits line 6/5 SNI and sed cert/key; `changeproxysite` (`596-606`) sed URL in config only; `updateCore` (`637-641`) re-downloads and re-runs `install_server.sh`; `showLog` (`643-646`); `uninstallHysteria` (`433-441`).
7. `slowudp` additionally prompts `askInstallHysteria` (closed-source warning) and produces both client JSON and a Clash Meta profile with fake-ip DNS; `hy1` adds `inst_protocol` (udp/faketcp/wechat-video; hopping only meaningful for udp — `hy1/hysteria1.sh:164-180,197,211`), `inst_speed`, `inst_resolv` and writes Hysteria v1 JSON config.

## 3. Capability matrix

| Capability | Status | Evidence |
|---|---|---|
| Hysteria 2 single-server install (hy2) | Fully implemented (via own modified installer script) | `hy2/hysteria2.sh:267-431`, `hy2/install_server.sh` |
| Hysteria 1 install (hy1) | Fully implemented (legacy EOL core; protocol udp/faketcp/wechat-video, speed, resolv preference) | `hy1/hysteria1.sh:164-345`, `hy1/install_server.sh` |
| SlowUDP (closed-source Evozi binary) | Fully implemented as installer only; **binary is closed source, downloaded from Evozi's GitHub releases** | `slowudp/slowudp.sh:308-360`, `slowudp/install_server.sh:26,35-36,788-838` |
| Certificates: self-signed / acme.sh / custom | **Broken (ACME)** + implemented (self-signed/custom) | self-signed `hy2/hysteria2.sh:147-158`; ACME `65-138` with `sni_hostIP` bug at `100` |
| Obfs Salamander + password auth | Partially implemented (config always emits an `obfs_disabled`/`obfs` keyed block; obfs password == auth password; mode switch via line-number sed) | `hy2/hysteria2.sh:242-254,311-314,506-574` |
| Port hopping | Partially implemented (iptables/ip6tables DNAT + netfilter-persistent; **flushes entire NAT PREROUTING chain** on install/changeport/uninstall; rules not updated on port change) | `hy2/hysteria2.sh:172-220,178-184,469-494` |
| Masquerade (proxy) | Fully implemented (config); `changeproxysite` edits config URL correctly in evozi (unlike #15) | `hy2/hysteria2.sh:262-265,326-330,596-606` |
| QUIC tuning | Partially implemented (fixed windows 16/32 MiB; fastOpen; hopInterval 30s) | `hy2/hysteria2.sh:316-320,359-372` |
| Multi-user / quotas / stats / expiry | Not found | – |
| Client configs (native YAML/JSON, URI, Clash Meta for slowudp) | Fully implemented (static files, `insecure: true`) | `hy2/hysteria2.sh:348-410`, `slowudp/slowudp.sh:393-430+` |
| QR code | Not found (qrencode installed at `283` but unused) | `hy2/hysteria2.sh:283` |
| Panel / subscription server | Not found | – |
| Service management | Fully implemented (systemd start/stop/restart/enable; stop also disables) | `hy2/hysteria2.sh:443-467` |
| Config modification | Partially implemented (line-number sed edits, brittle; client files updated but hopping rules/port drift) | `hy2/hysteria2.sh:469-606` |
| Update core | Fully implemented (re-run install_server.sh; unpinned) | `hy2/hysteria2.sh:637-641` |
| Logs | Fully implemented (`journalctl -u hysteria-server -f`) | `hy2/hysteria2.sh:643-646` |
| Uninstall | Partially implemented (removes unit/binary/config/client files, flushes whole NAT chain, leaves acme.sh + cron + certs in `/root`) | `hy2/hysteria2.sh:433-441` |
| IPv6 support | Partially implemented (IPv6 DNAT rule; `last_ip` computed but unused in client files; acme `--listen-v6`) | `hy2/hysteria2.sh:115-116,211,341-345` |
| Tests / CI / i18n | Not found (English only) | tree listing |

## 4. Security findings (initial)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| EVO-01 | Critical | Private TLS key and certificate are world-writable/readable: `chmod 777 /etc/hysteria/cert.crt` and `chmod 777 /etc/hysteria/private.key` (self-signed mode); ACME mode does `chmod -R 777 /root` so any local user can read/replace `/root/private.key`, `/root/cert.crt` and tamper with `.acme.sh`. Enables local key theft and cert substitution (MITM). | `hy2/hysteria2.sh:77,155-156` (same in `hy1`, `slowudp`) |
| EVO-02 | High | **Destructive firewall behaviour**: `delPortHoppingNat()` runs `iptables -t nat -F PREROUTING` and `ip6tables -t nat -F PREROUTING`, wiping every NAT PREROUTING rule on the host (Docker, libvirt, K8s, other port-forwards). Called on install (`inst_port:172`), on every port change (`469-489`), and on uninstall (`438`). README even advertises "Installation will flush the previous iptables NAT". | `hy2/hysteria2.sh:172,178-184,438`, `README.md` |
| EVO-03 | High | Unpinned remote code as root: `wget -N https://raw.githubusercontent.com/evozi/hysteria-install/main/hy2/install_server.sh; bash install_server.sh` (runs whatever is at `main` at that moment, and executes a pre-existing/stale `install_server.sh` if `wget -N` fails or local file is newer); acme.sh installed via `curl https://get.acme.sh | sh`; no checksums. | `hy2/hysteria2.sh:111,285-286,638-639` |
| EVO-04 | High (for slowudp) | `slowudp` installs a **closed-source binary** from the author's GitHub repo (`API_BASE_URL=…/evozi/hysteria-install`) as root and runs it as a network service; source cannot be audited; the modified installer inherits MIT code but points at non-auditable payload. | `slowudp/install_server.sh:9,26,35-36,788-838`, `slowudp/slowudp.sh:308-310` |
| EVO-05 | Medium | ACME path is functionally broken by variable typo (`sni_hostIP` vs `domainIP`), so option 2 always exits with an error; users fall back to self-signed + `insecure: true`. Also uses `--insecure` with acme.sh (skips ACME server TLS verification) and writes a cron line into `/etc/crontab`; uninstall leaves `.acme.sh`, cron and `/root/cert.*` behind. | `hy2/hysteria2.sh:99-100,111-124,433-441` |
| EVO-06 | Medium | Unquoted heredoc interpolation of password/domain/SNI/site/cert paths into YAML/JSON (and into `sed` replacement strings), with no character validation; a password containing `&`, `#`, `/`, newlines or `:` can corrupt configs, inject YAML keys, or break the `sed`-based change functions (which also read old values from hard-coded line numbers 10/20). | `hy2/hysteria2.sh:242-265,303-331,469-606` |
| EVO-07 | Medium | Self-signed certificate has `CN=$sni_host` only, no SAN, 36500-day validity; client configs hard-code `insecure: true` and URI `insecure=1`; no certificate pinning. | `hy2/hysteria2.sh:153-156,355,380,407` |
| EVO-08 | Medium | Password generation fallback is 16 hex chars of `md5(date +%s%N)` (predictable entropy source, ~64 bits at best, timestamp-derived); no minimum length or complexity check for user-supplied passwords; obfs password equals auth password. | `hy2/hysteria2.sh:244,251` |
| EVO-09 | Low | Service control quirk: `stopHysteria` disables the unit (`systemctl disable`), and "Restart" is implemented as `stopHysteria && startHysteria` so a restart toggles enablement and briefly leaves it disabled; if `start` fails, unit stays disabled. | `hy2/hysteria2.sh:448-451,464,489` |
| EVO-10 | Low | Port-change and obfs/auth-change functions patch files by fixed line numbers and assume the exact generated layout; `change_cert` reads `grep cert|key` values via `awk` then `sed "6s/…"`; after any edit the client files can silently diverge from server config (e.g. hopping DNAT rule still points to the old port). | `hy2/hysteria2.sh:483-487,507-567,576-594` |
| EVO-11 | Low | `last_ip` with IPv6 brackets is computed but never used; client configs/URI use `$ip`, producing invalid `hy2://pass@2001:db8::1:443` URIs and unquoted `server: 2001:db8::1:443` YAML on IPv6-only hosts. | `hy2/hysteria2.sh:341-349,376,407` |
| EVO-12 | Info | No repository LICENSE → cannot reuse. `install_server.sh` files are MIT (Aperture) with Evozi modifications (hy2 retains upstream `HY2_API_BASE_URL`). | tree, `install_server.sh:6-9,36` |
| EVO-13 | Info (positive) | Uses `-m comment --comment "… (PortHopping-hysteria)"` on the DNAT rules (precise removal would be possible, but the code instead flushes the whole chain); checks WARP status before reading public IP; validates start/end port ordering; checks service status after start; refuses to continue when the domain's A/AAAA (via ipget.net) does not match the VPS IP (had the variable been correct). | `hy2/hysteria2.sh:61-63,197-216,268-278,412-419` |

## 5. Quality / maintainability

- Three ~700-line menu scripts are near-duplicates (same function skeleton, same helper block, same sed-based editors) → three copies of every bug (EVO-01/02/03/05/06/07/08 all appear in all three; only the core installer and config writer differ). The vendored `install_server.sh` files are also three near-identical 1,000-line copies.
- Dated (last commit 2024-04), no tests/CI/lint, no LICENSE, hard-coded English UI with HTTP Injector branding, no validation of user inputs, brittle line-number `sed`, no error handling around most commands, `wget -N` without `set -e` or temp files.
- Good ideas: WARP-aware IP detection, domain-IP pre-check before ACME (intent), comment-tagged NAT rules, offering both hopping and non-hopping URIs, Clash Meta + native client outputs for SlowUDP, explicit closed-source warning.
- `hy1` (Hysteria v1) is EOL upstream; `slowudp` is unauditable; the only part with lasting value is the hy2 flow, which is superseded by every other tool in Group D.

## 6. Reusability / recommended approach

- **Unlicensed overall: reference only.** The `install_server.sh` copies are MIT but are modified/old copies of the upstream installer (#1's `get.hy2.sh`); prefer the upstream directly.
- Clean-room ideas worth noting: WARP pause/restore around IP detection; domain-to-VPS IP verification before ACME; comment-tagged DNAT rules (but remove only tagged rules, never flush a chain); emitting both hopping and no-hop URIs; explicit user warning before installing a closed-source component.
- Must avoid: `chmod 777` keys/`/root`, flushing `nat PREROUTING`, hard-coded-line sed editors, unquoted heredocs, unpinned `install_server.sh`/acme.sh, self-signed without SAN + `insecure=1`, closed-source core binary.

## 7. Open questions

- Whether `HY2_API_BASE_URL=https://api.hy2.io/v1` in `hy2/install_server.sh` is still the upstream-supported version lookup or a legacy endpoint (not fetched).
- Exact body of `hy1/hysteria1.sh` config writer (`/etc/hysteria/config.json` fields) and `slowudp` Clash profile tail beyond line 430 were not read line-by-line (structure and key fields confirmed).
- What the closed-source `slowudp` binary actually is (likely a rebranded Hysteria 1 fork; not audited).
- Whether `obfs_disabled:` as a top-level YAML key in `config.yaml` is rejected or ignored by Hysteria 2 config parsing (not executed; it is not part of the documented schema).
