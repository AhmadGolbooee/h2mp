# Technical Report #12 - `NedgNDG/hysteria2-install`

Phase 2 source-code analysis. 3 tracked files: `README.md` (33 lines), `LICENSE` (21 lines), `hysteria-install.sh` (634 lines). Default-branch `HEAD` `301457c` (2026-05-28, "Update upgrade instructions in README", 8 commits). Static inspection only; no code executed.
Licence: **MIT** (`LICENSE:1-3`, "Copyright (c) 2026 NedgNDG").

## 1. Architecture

| Layer | Technology | Evidence |
|---|---|---|
| Form factor | Single Bash script, root-only, interactive menu (`install` on first run if `/usr/local/bin/hysteria` missing, else management loop) | `hysteria-install.sh:16-19,591-634` |
| Core | Downloads `hysteria-linux-${ARCH}` directly from `https://github.com/apernet/hysteria/releases/latest/download/...` (no installer script, no checksum) to `/usr/local/bin/hysteria` | `hysteria-install.sh:272-274,335` |
| Arch support | amd64, arm64, arm, 386, s390x via `uname -m` (`detect_arch`) | `hysteria-install.sh:24-33` |
| OS / deps | apt-get, dnf, yum (+epel-release), pacman, zypper; installs `curl openssl qrencode jq` + iptables or nftables | `hysteria-install.sh:35-57` |
| State | `/etc/hysteria/settings.conf` (sourced key=value: SERVER_ADDR, PORT, HOP_RANGE, HOP_METHOD, PASSWORD, INSECURE_FLAG, SNI, OBFS_*, MASQ_DOMAIN, CERT_TYPE, DOMAIN, ACME_EMAIL, FIREWALL_BACKEND), `clients.list` (name \| link), per-client YAML in `/etc/hysteria/clients/` and copy in `$HOME` | `hysteria-install.sh:9-14,284-302,360-420` |
| Service | Writes `/etc/systemd/system/hysteria.service`: `ExecStart=/usr/local/bin/hysteria server -c /etc/hysteria/config.yaml`, `User=root`, `LimitNOFILE=1048576`, `Restart=always`; optional `Environment="HYSTERIA_FIREWALL_BACKEND=..."`; optional `ExecStartPre=+`/`ExecStopPost=+` NAT rules for manual port hopping | `hysteria-install.sh:134-179` |
| Firewall / hopping | **Native**: `listen: :$PORT,$HOP_RANGE` (core handles range); **manual iptables**: `ExecStartPre=+iptables -t nat -A PREROUTING -p udp --dport range -j REDIRECT --to-ports $PORT` (ExecStopPost removes); **manual nftables**: table `ip hysteria_nat`, chain prerouting, redirect rule, delete table on stop | `hysteria-install.sh:78-82,146-164` |
| TLS | Self-signed EC P-256 (`openssl ecparam`/`req -x509 -days 36500 -subj "/CN=$SERVER_IP"`, no SAN) or ACME (`tls: type: acme` block with domains/email) | `hysteria-install.sh:117-132,278-282` |
| Obfs | Salamander or Gecko (`minPacketSize`/`maxPacketSize`), random 16-char alnum password, toggle in settings menu | `hysteria-install.sh:96-115,238-266,547-583` |
| Clients | `add_client` generates native client YAML (server: host:port[,range], auth, tls sni/insecure, optional bandwidth up/down for Brutal or `cc=bbr|reno`, obfs), `hy2://` share URI, terminal QR (`qrencode`); `list_clients` shows saved links & QR; `delete_client` edits `clients.list` and deletes files | `hysteria-install.sh:344-487` |
| Tests / CI | **None** | tree listing |

## 2. Execution flow

- `install_hysteria` (`181-310`): detects arch, prompts port (no numeric validation on main port here), optional port hopping range + method (1 native / 2 iptables / 3 nftables), certificate type (1 ACME domain+email / 2 self-signed IP with fake SNI default bing.com), masquerade domain (default bing.com), obfs mode (none / salamander / gecko), random 16-char auth password; installs deps; downloads core binary; generates self-signed EC key+cert (no SAN); writes `settings.conf`; `save_server_config`; enables+starts `hysteria.service`; immediately calls `add_client`.
- `save_server_config` (`75-179`): sources `settings.conf`, emits YAML (`listen`, `auth.type: password`, `masquerade.proxy`), optional `obfs` block, `tls` block (ACME or cert/key), regenerates the systemd unit with NAT pre/post hooks if manual hopping, `systemctl daemon-reload && restart`.
- `add_client` (`344-421`): prompts name, congestion control choice; writes client YAML with `server: host:ports`, `auth`, `tls: sni/insecure`, bandwidth or cc; builds `hy2://` URI with `insecure`, `sni`, `up/down|cc`, `obfs`/`obfs-password`; copies to `$HOME`, prints QR + link, appends `name | link` to `clients.list`.
- `update_hysteria` (`312-342`): compares `hysteria -v` version to GitHub API `releases/latest` tag, then stops service, downloads new binary to same path, chmod +x, starts (no checksum, no rollback, no error handling).
- `modify_settings` (`489-589`): change main port, toggle/change hopping range and method, change masquerade domain, toggle/change obfs; uses `sed -i` on `settings.conf` and calls `save_server_config`; warns to regenerate client configs.
- Uninstall (`613-629`): stops/disables service, deletes nft table, deletes one broad iptables `-p udp -j REDIRECT` rule without port match, removes `/etc/hysteria`, unit file, binary.

## 3. Capability matrix

| Capability | Status | Evidence |
|---|---|---|
| Hysteria 2 single-server install / config | Fully implemented | `hysteria-install.sh:75-179,181-310` |
| Multi-arch / multi-distro | Fully implemented | `24-70` |
| Native port hopping (core listen range) | Fully implemented (relies on core syntax) | `78-82,193-213,362-365` |
| Manual port hopping NAT (iptables / nftables) via systemd ExecStartPre/StopPost | Fully implemented | `146-164` |
| Self-signed TLS | Partially implemented (EC P-256, 36500 days, **CN only, no SAN**) | `278-282` |
| ACME (Let's Encrypt) | **Potentially broken**: emits `tls: type: acme` + nested `acme:` instead of Hysteria 2's top-level `acme:` block; not verified against core, but differs from official schema used in #10/#11/#16 | `117-125` |
| Obfuscation (Salamander / Gecko) | Fully implemented | `96-115,238-266` |
| Masquerade (proxy) | Fully implemented | `89-94` |
| Per-client credentials / multi-user | **Unsupported by core configuration used** (single shared `auth.password`; "clients" are only local YAML/QR/link records) | `86-88,344-421` |
| `delete_client` revocation | **Broken as access control** (removes local record only; removed user's app/device keeps working with unchanged shared password) | `457-487` |
| Congestion control per client (Brutal / BBR / Reno) | Fully implemented in generated client config/URI only | `352-390` |
| Share link + terminal QR | Fully implemented | `375-420,444-454` |
| Traffic stats / quota / expiry | Not found | – |
| Panel / subscription server | Not found | – |
| Core in-place update | Partially implemented (version check + binary replace; no checksum, no rollback, no arch re-verify? `detect_arch` called) | `312-342` |
| Settings modification | Partially implemented (menu edits settings.conf; changing domain/ACME email/cert fields not exposed; obfs password rotation leaves saved client links stale) | `489-589` |
| Firewall management | Partially implemented (deps installed, NAT rules via systemd; no input-rule opening via ufw/firewalld) | `35-57,146-164` |
| IPv6 IP detection | Fully implemented | `59-70` |
| Uninstall | Partially implemented (removes files/service; iptables cleanup deletes first matching broad PREROUTING REDIRECT rule regardless of port; no firewall cleanup) | `613-629` |
| i18n | Not found (English only) | – |
| Tests / CI | Not found | – |

## 4. Security findings (initial)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| NDG-01 | High | `settings.conf` is written with the process umask (no `chmod 600`) and contains the shared Hysteria password, obfs password and server settings; it is later executed via `source $SETTINGS_FILE` as root. If world-readable (default 0644) any local user learns the proxy credential and can attempt to influence the file (root-only write). | `hysteria-install.sh:75-76,284-302,344-345,489-490` |
| NDG-02 | High | Single shared password for all clients; `delete_client` provides no revocation (only removes local file/list entry). No multi-user `userpass` support. README's "Client Management" oversells local link bookkeeping as client management. | `hysteria-install.sh:86-88,344-421,457-487`, `README.md` (Features) |
| NDG-03 | Medium | Supply chain: core binary downloaded from GitHub `latest`/tag with `curl -fSL` and no checksum/signature verification, then executed as root via `User=root` unit. | `hysteria-install.sh:272-274,134-175,333-337` |
| NDG-04 | Medium | Self-signed certificate has only `CN=$SERVER_IP` and **no SAN**; clients must use `insecure=true` (default in generated config/URI), which disables MITM protection for certificate; also 100-year validity (`-days 36500`). | `hysteria-install.sh:278-282,232,367-373` |
| NDG-05 | Medium | ACME block likely invalid: Hysteria 2 expects top-level `acme:` (with `domains`, `email`) and `tls.cert/key` for manual certs, not `tls.type: acme`; domain mode may fail to start until certificate appears. Not executed; compare #10/#11/#16 configs. | `hysteria-install.sh:117-125` |
| NDG-06 | Low | Unquoted heredoc YAML interpolation of user inputs (`MASQ_DOMAIN`, `DOMAIN`, `ACME_EMAIL`, `SNI`, `PASSWORD` random but user-supplied in add_client?): a value containing newline/`:` can inject YAML keys in `/etc/hysteria/config.yaml` (root-run core). `add_client` name is not validated either (used in filename and URI). | `hysteria-install.sh:84-125,348-368` |
| NDG-07 | Low | Manual iptables cleanup on uninstall runs `iptables -t nat -D PREROUTING -p udp -j REDIRECT` which deletes the first matching general rule, not necessarily the one this script added (no port match/comment); nft cleanup deletes whole `ip hysteria_nat` table by name (name collision only if other tool uses same). | `hysteria-install.sh:613-625` |
| NDG-08 | Low | `update_hysteria` replaces `/usr/local/bin/hysteria` in place without temp+atomic rename or backup; a failed download leaves service stopped with broken/missing binary; no signature. | `hysteria-install.sh:330-341` |
| NDG-09 | Info | README Quick Install uses `curl -O` + `chmod +x` + run (no `curl | bash`), which is marginally better for operator review. | `README.md` Quick Install |
| NDG-10 | Info (positive) | `get_public_ip` properly avoids returning private/local IPs by falling back to 1.1.1.1 trace/ifconfig.me and supports IPv6-only hosts; dependency install covers 5 package managers. | `hysteria-install.sh:43-70` |

## 5. Quality / maintainability

- Clean, compact 634-line script with small functions, `case` menu, clear variable names; comments sparse but code readable.
- No tests/CI, no linting; no license headers in script (LICENSE is MIT).
- Several brittle spots: positional parsing of config/version output (`grep/awk` on `hysteria -v`), `sed -i` edits of settings, unquoted YAML heredoc, duplicated client port logic, no input validation for ports/domains/emails/names, obsolete `/etc/hysteria/config.yaml` schema assumption for ACME.
- README feature list is partly inaccurate (client management, ACME cert choice, BBR/Reno are client-side only, no per-user auth, no quotas).

## 6. Reusability / recommended approach

- MIT licence: code can be reused with attribution, but quality/security are weak; prefer ideas over code.
- Reusable ideas:
  - Systemd `ExecStartPre=+`/`ExecStopPost=+` with absolute `iptables`/`nft` paths for self-cleaning port-hopping NAT rules tied to service lifecycle (with tagged comments for precise removal).
  - Multiple package-manager detection + arch mapping covering s390x/arm/386.
  - Compose per-client configs (Brutal bandwidth vs BBR/Reno) and encode parameters into `hy2://` URI.
- Do not adopt: shared password + fake client deletion, unverified binary download, cert without SAN, unquoted YAML heredoc, unvalidated ACME config shape.

## 7. Open questions

- Whether Hysteria 2 core accepts `tls.type: acme` with nested `acme` (schema not executed; likely rejected/ignored → service fails; certificate cannot be issued).
- Whether `listen: :PORT,START-END` (native hopping) requires Hysteria ≥ some version; not pinned in script.
- Historical commits (8) not individually reviewed.
