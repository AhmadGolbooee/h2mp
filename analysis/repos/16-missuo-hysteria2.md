# Technical Report #16 - `missuo/Hysteria2`

Phase 2 source-code analysis. 3 tracked files: `README.md` (40 lines), `LICENSE` (21 lines), `hy2.sh` (118 lines). Default-branch `HEAD` `f8c6ce9` (2024-08-28, "Update README.md", 15 commits). Static inspection only; no code executed.
Licence: **MIT** (`LICENSE:1-3`, "Copyright (c) 2023 Vincent Young"; README `README.md` "Released under the MIT License").

## 1. Architecture

| Layer | Technology | Evidence |
|---|---|---|
| Form factor | Single Bash script, infinite menu loop (numbered menu 1-9), **no root check** | `hy2.sh:1-118` |
| Core install | Official `bash <(curl -fsSL https://get.hy2.sh/)` (unpinned); update option re-runs the same script | `hy2.sh:39,101` |
| Certificate / TLS | ACME HTTP-01 via Hysteria built-in `acme:` block (`domains`, `email: test@sharklasers.com` placeholder); requires port 80 free (checked with `netstat -tuln | grep ":80 "`) | `hy2.sh:34-37,51-55` |
| Server config | `/etc/hysteria/config.yaml`: `listen: :$PORT`, `acme.domains/email`, `auth.type: password`, `masquerade.proxy.url https://bing.com rewriteHost: true` | `hy2.sh:48-60` |
| Defaults | Port `8443`, password **`Hy2Best2024@`** if blank, no domain validation, no password length check | `hy2.sh:41-49`, `README.md` step 4 |
| Lifecycle | `systemctl start/enable/stop/restart`, `enable/disable` autostart; uninstall runs `get.hy2.sh --remove`, deletes `/etc/hysteria`, `userdel -r hysteria`, removes wants symlinks, daemon-reload | `hy2.sh:69-112` |
| Output | Prints default Surge snippet / stores nothing; no QR; no client config file written (README shows Surge line format) | `hy2.sh:65-71`, `README.md` Client section |
| Tests / CI | **None** | tree listing |

## 2. Execution flow

- `show_menu` prints 9 options (`hy2.sh:14-27`); loop reads choice and dispatches (`94-116`).
- `install_hysteria` (`29-72`): aborts if port 80 in use; runs official installer; prompts port (default 8443), domain, password (default `Hy2Best2024@`); heredoc writes `/etc/hysteria/config.yaml` with ACME (fixed placeholder email `test@sharklasers.com`), password auth, Bing proxy masquerade; `systemctl start` + `enable`, `sleep 10`, `is-active` check, prints summary or failure message.
- Uninstall (`74-84`) and stop/start/restart/autostart/update (`97-102`) directly map to systemctl / `get.hy2.sh`.

## 3. Capability matrix

| Capability | Status | Evidence |
|---|---|---|
| Hysteria 2 install | Fully implemented (minimal) | `hy2.sh:29-72` |
| Domain + ACME (HTTP-01 built-in) | Fully implemented (delegated to core; requires port 80, fixed placeholder email) | `hy2.sh:48-55` |
| Self-signed / IP mode | Not found | – |
| Port hopping / obfs / masquerade choice | Not found (fixed masquerade to bing.com; no obfs) | `hy2.sh:56-60` |
| Password auth | Fully implemented (single shared password; weak default `Hy2Best2024@`) | `hy2.sh:41-49` |
| Multi-user / quotas / stats | Not found | – |
| Client config generation / QR / URI | Documentation only (README shows Surge snippet format; script prints none) | `README.md` Client; `hy2.sh:65-71` |
| Subscription / panel | Not found | – |
| Service controls | Fully implemented | `hy2.sh:97-102` |
| Update core | Fully implemented (re-run `get.hy2.sh`, unpinned) | `hy2.sh:101` |
| Uninstall | Fully implemented (delegates official remove + cleanup) | `hy2.sh:74-84` |
| Root check / input validation / i18n | Not found | – |
| Tests / CI | Not found | – |

## 4. Security findings (initial)

| ID | Severity | Finding | Evidence |
|---|---|---|---|
| MSH-01 | High | Default password `Hy2Best2024@` is public in source/README and accepted when the prompt is left blank; combined with no password strength check in a public one-click script, default installs are trivially accessible. | `hy2.sh:41-49`, `README.md` step 4 |
| MSH-02 | Medium | No root check (`EUID`), yet expects to write `/etc/hysteria/config.yaml` and call systemctl; running as non-root partially fails without a clear message; if run via `sudo bash <(curl ...)` it is root remote code without pinning. | `hy2.sh:1-118` |
| MSH-03 | Medium | Unpinned `bash <(curl -fsSL https://get.hy2.sh/)` for install/update/uninstall; third-party script content changes are trusted implicitly. | `hy2.sh:39,75,101` |
| MSH-04 | Low | Unquoted YAML heredoc interpolation of `$PORT`, `$DOMAIN`, `$PASSWORD` — no validation; newline/YAML-special password/domain can inject config keys (core runs as hysteria, but config semantics corrupted). | `hy2.sh:48-60` |
| MSH-05 | Low | ACME email hard-coded to disposable-looking `test@sharklasers.com`; user has no way to set real contact (Let's Encrypt expiry/incident notices lost). | `hy2.sh:53-54` |
| MSH-06 | Low | Port-80 check uses `netstat -tuln` (may be absent on minimal images — then pipeline fails? `grep -q` on missing command returns non-zero, check passes silently); only checks IPv4 wildcard syntax `":80 "` not `0.0.0.0:80`/`[::]:80` variations reliably? Actually netstat prints `0.0.0.0:80`, substring `:80 ` matches; missing netstat undetected. | `hy2.sh:34-37` |
| MSH-07 | Low | Masquerade fixed to `https://bing.com` and no obfs/hopping — minimal anti-censorship posture; README warns only about Cloudflare CDN off and port 80. | `hy2.sh:56-60`, `README.md` |
| MSH-08 | Info | Repository is essentially a 118-line wrapper over the official installer; last commit 2024-08; low maintenance signal. | repo metadata |

## 5. Quality / maintainability

- Trivially small; readable; works as a toy/demo script. No tests, CI, lint, licence headers in script (LICENSE MIT), no error handling around heredoc/systemd commands, no menu echo of status, no validation.
- README is a minimal user manual (domain resolution, port 80 check, Surge snippet).

## 6. Reusability / recommended approach

- MIT licence: technically reusable.
- Only idea worth taking: minimal ACME-HTTP-01 server config shape (`acme.domains`/`email` top-level) as a reference of valid Hysteria 2 schema.
- Not recommended as a base: no security hardening, default password, no validation, unpinned online installer.

## 7. Open questions

- None significant; script fully read (118 lines).
