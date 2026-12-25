# Provenance and Dependency Policy (M0)

## Provenance

- M0 is original clean-room Go code plus documentation; **no code was copied from Phase 2 repositories** (GPL-3.0, unlicensed or otherwise), no reference scripts were executed, and no third-party source snippets were incorporated.
- Existing Phase 1–5 research documents, validation PoCs (`validation-poc/`), and research repositories (`repositories/`) are not modified by M0.
- M0 uses only the Go standard library. No `go.sum`/third-party requirements exist.
- `internal/testutil/repo_constraints_test.go` enforces M0 static constraints (stdlib/internal imports only, no `os/exec`/shell/network server imports, no third-party module requirements, forbidden legacy identifiers, secret pattern scan, required layout).

## Dependency policy

- **M0:** Go standard library only; no cgo in built binaries (`CGO_ENABLED=0`); no `os/exec`, no shell invocation, no network listeners, no database drivers.
- **Future milestones:** introducing any third-party module requires explicit review/approval, pinning in `go.mod`/`go.sum`, license/security/provenance recording, and must not copy GPL-3.0/unlicensed Phase 2 code or link sing-box. No Redis/message broker or extra infrastructure without demonstrated requirement and ADR.
- **Official Hysteria core:** not bundled or invoked in M0. The pinned official core artifact is handled starting in M3/M5 with signature/hash verification. Phase 4 WP1 recorded the official `app` binary's third-party dependency inventory (83 modules including GPL-3.0 `sagernet/sing`/`sing-tun` via the client TUN path and MPL-2.0 HashiCorp modules); this is recorded for technical traceability only under the project's personal-use scope (G-E01), not a public-distribution or trademark gate.
- **Secrets:** no real credentials, private keys, or production secrets are present in M0. Manifest tests generate ephemeral Ed25519 keys in memory/temporary output only for test verification.

## Current dependency inventory (M1)

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| `h2mp` Go module | Go standard library | Go 1.26+ (validated 1.27.3) | BSD-3-Clause (Go) | baseline |
| SQLite adapter | `modernc.org/sqlite` v1.64.0 | module cache/go.sum | BSD-3-Clause | pure-Go SQLite driver (`CGO_ENABLED=0` static builds; no C compiler required) — allowed only under `internal/store/sqlite/` |
| PostgreSQL adapter | `github.com/jackc/pgx/v5` v5.13.0 (`pgx/v5/stdlib`) | module cache/go.sum | MIT | maintained PostgreSQL `database/sql` driver supporting transactions, advisory locks, `SKIP LOCKED`; allowed only under `internal/store/postgres/` |
| Indirect dependencies | `github.com/dustin/go-humanize`, `github.com/google/uuid`, `github.com/jackc/pgpassfile`, `github.com/jackc/pgservicefile`, `github.com/jackc/puddle/v2`, `github.com/mattn/go-isatty`, `github.com/ncruces/go-strftime`, `github.com/remyoudompheng/bigfft`, `golang.org/x/sync`, `golang.org/x/sys`, `golang.org/x/text`, `modernc.org/libc`, `modernc.org/mathutil`, `modernc.org/memory` | pinned via `go.mod`/`go.sum` | permissive (BSD/MIT/Apache-2.0-style) | transitive requirements of the two approved drivers; exact list enforced by `TestM0StaticConstraints` allowlist |
| Build/CI tooling | `gofmt`, `go vet`, `go test`, PowerShell/POSIX shell, PostgreSQL 16.2 portable (test only) | local toolchain / temp | n/a | not shipped; no Node/npm in M1 |
| Official Hysteria core | none in M1 | — | MIT core; bundled deps recorded in Phase 4 WP1 | not linked/installed in M1 |
| Frontend | none in M1 | - | - | Vue toolchain deferred to M9 |

## M2 dependency inventory

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| Admin password hashing | `golang.org/x/crypto` (`argon2`) | v0.62.0, pinned in `go.mod`/`go.sum` | BSD-3-Clause | Memory-hard Argon2id required for admin passwords; stdlib has no Argon2 implementation. Import allowed only under `internal/crypto/`; no other x/crypto subpackages are imported. Original M2 code; no Phase 2 code copied. |
| Indirect dependencies | same transitive set as M1 | pinned via `go.mod`/`go.sum` | permissive (BSD/MIT/Apache-2.0-style) | `golang.org/x/sys` (v0.51.0), `golang.org/x/sync` (v0.25.0), `golang.org/x/text` (v0.45.0) remain indirect requirements; exact list enforced by `TestM0StaticConstraints` allowlist. |
| HTTP/server/API | Go standard library (`net/http`, `net`, `net/netip`, `net/url`, `mime`, `os/signal`, `syscall`, `crypto/*`) | Go 1.26+ (validated 1.27.3) | BSD-3-Clause (Go) | No web framework/router dependency; stdlib HTTP server + custom small router. Imports scoped by constraint tests to `internal/api/`, `internal/server/`, `cmd/h2mp-server/` (and `net/url` for URI/DSN parsing). `os/exec`, shell invocation, and cgo remain forbidden. |
| Frontend / Redis / broker | none in M2/M3 | - | - | No Redis, message broker, or frontend dependency introduced. |

## M3 dependency/usage update

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| Linux helper primitives | `golang.org/x/sys/unix` | v0.51.0 (already pinned; now direct) | BSD-3-Clause | `SO_PEERCRED`, dir-fd/openat/`O_NOFOLLOW`, `fsync`/`renameat`, owner/mode verification. Import allowed only under `internal/helper/` for Linux; no new module version. |
| Helper/system operations | Go standard library (`net`, `os/exec`, `syscall`, `crypto/*`) | Go 1.26+ (validated 1.27.3) | BSD-3-Clause (Go) | Fixed absolute `exec.Command` for `/usr/bin/systemctl` and `/usr/sbin/nft` only; no shell, no arbitrary paths/units/commands. `os/exec` is constrained to `internal/helper/`; `sh -c`/shell patterns remain forbidden. |
| Root test environment | WSL2 Ubuntu 24.04, systemd 255, nftables 1.0.9 | test-only | distro packages | Used only for M3 root integration evidence; not shipped/bundled, no repo dependency. |

## M5 dependency/usage update

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| Official Hysteria Core artifact | Official `apernet/hysteria` app binary | Pinned source commit `9e099131c474a699d2c310bab676d0d717c497f0` / `v2.14.1`; reproducible source build with Go 1.27.3 (`linux/amd64`), SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size 25313440 | Upstream MIT for core/app/extras; upstream binary dependency notices recorded in Phase 4 WP1 (includes GPL-3.0 `sagernet/sing`/`sing-tun` via client TUN path and MPL-2.0 modules) | Managed as a separate verified upstream binary at fixed `/usr/local/lib/h2mp/hysteria`, not linked into H2MP Go module. Built reproducibly from `git archive` of the pinned commit via `scripts/build-core.ps1`/`build-core.sh`; installed/verified by `h2mp-helper install-core` and typed `core.binary.verify`. No fork/sing-box integration or source edits. |
| H2MP Go module | none added in M5 | `go.mod` unchanged | n/a | M5 uses Go standard library (`crypto/ecdsa`, `crypto/x509`, `crypto/tls`, `net/http` for loopback stats client) and existing modules only; no new third-party module. |
| Core service runtime | systemd + dedicated `hysteria` OS user | Host distro (tested WSL2 Ubuntu 24.04/systemd 255) | distro packages | Unprivileged instance unit with `CAP_NET_BIND_SERVICE`, no shell/arbitrary commands; helper fixed systemctl only. |

## M6 dependency/usage update

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| Auth daemon crypto/TLS/signing | Go standard library (`crypto/ed25519`, `crypto/ecdsa`, `crypto/x509`, `crypto/tls`, `net/http`, `crypto/hmac`, `crypto/sha256`) | Go 1.26+ (validated 1.27.3) | BSD-3-Clause (Go) | Signed snapshots, local CA/per-instance certificates, loopback HTTPS callback listener/client and keyed verifiers; no new module dependency. Argon2id human-password verification reuses existing `golang.org/x/crypto/argon2` under `internal/crypto/` via internal package calls (authd itself imports `internal/crypto`). |
| Peer credentials | `golang.org/x/sys/unix` | v0.51.0 (already pinned) | BSD-3-Clause | Linux `SO_PEERCRED` on authd control socket and CP authd internal socket; import scope extended to `internal/authd/` and `internal/server/`. No new module/version. |
| Official Hysteria Core | unchanged pinned official binary | `v2.14.1` / commit `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2` | upstream MIT + recorded notices | No source edits/upgrades/forks; M6 only configures `auth.http.url` with URL userinfo and process-scoped `SSL_CERT_FILE`. |
| Auth daemon runtime | systemd + unprivileged `h2mp-authd` user, local CA/per-instance certs | Host distro (tested WSL2 Ubuntu 24.04/systemd 255) | distro packages | Separate unit; no OS trust-store changes, no root/CAP_NET_BIND_SERVICE, no helper/Agent embedding. |

No new Go module was added in M6 (`go.mod`/`go.sum` unchanged from M5). `internal/testutil/repo_constraints_test.go` allowlists were extended for the new authd/server Unix-socket packages and `cmd/h2mp-authd`.

## M8 dependency/usage update

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| Local QR generation | `rsc.io/qr` | `v0.2.0`, pinned in `go.mod`/`go.sum`; resolved from the local Go module cache (`GOPROXY=off`) | BSD-3-Clause (see module LICENSE; original Go QR encoder by The Go Authors) | Pure-Go QR matrix encoder + compact PNG writer used by `internal/clientconfig` for local subscription QR PNG/SVG generation; no external QR service/network call. Import restricted to `internal/clientconfig/`; license notice retained here and in module cache; no code copied into H2MP. |
| CLI config file parsing | `gopkg.in/yaml.v3` | `v3.0.1`, pinned in `go.mod`/`go.sum`; resolved from the local Go module cache | MIT/Apache-2.0 (dual-licensed upstream) | Used only by `internal/cli` (config YAML/JSON input) and `internal/clientconfig` tests (Clash/Mihomo fixture parsing); no YAML marshaling of untrusted values without quoting. Import restricted to `internal/cli/` and `internal/clientconfig/`. |
| CLI/HTTP/TLS | Go standard library (`net/http`, `crypto/tls`, `crypto/x509`, `encoding/json`, `flag`, `os`, `net/url`) | Go 1.27.3 | BSD-3-Clause (Go) | Thin HTTP client; TLS verification enabled with optional CA bundle; non-loopback HTTP rejected; no `--insecure`/skip-verify flag; no shell/exec. Imports restricted by constraints to `internal/cli/` (plus `net`/`net/url` in `internal/app/` and `internal/clientconfig/` for host/URI validation). |
| Official Hysteria Core | unchanged pinned official binary | `v2.14.1` / commit `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2` | upstream MIT + recorded notices | No source edits/upgrades/forks; M8 URI semantics were checked against the pinned Core `clientConfig.URI()`/`parseURI()` source (`sni`, `pinSHA256`, no `insecure` emitted). |

`internal/testutil/repo_constraints_test.go` allowlists were extended for the two new modules (`rsc.io/qr`, `gopkg.in/yaml.v3`), for `internal/cli/` HTTP/URL imports, for `internal/clientconfig/` network/URL imports, and for `internal/app/` host validation. No other third-party module was added in M8.

## M9 dependency/usage update

M9 adds no Go module. The embedded SPA is built with a separate `implementation/web/package.json`/`package-lock.json` toolchain (not linked into the Go module) and the built assets are committed under `implementation/internal/web/dist/` so `go build`/tests remain offline/no-Node. `go.mod`/`go.sum` are unchanged from M8.

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| Web SPA runtime | Vue | `3.5.48` (exact, lockfile) | MIT | Reactive UI runtime required by ADR-005; no third-party UI runtime/component library. |
| State/router/i18n | Pinia `3.0.4`, Vue Router `4.6.5`, vue-i18n `11.5.3` | exact lockfile | MIT | Session/UI/notification stores, lazy routes/auth guards, English message baseline. |
| Build/type tooling | Vite `7.3.8`, TypeScript `5.9.3`, `@vitejs/plugin-vue` `6.1.2`, vue-tsc `3.4.4` | exact lockfile devDependencies | MIT / Apache-2.0 (TypeScript) | CSP-compatible external-asset build (`assetsInlineLimit:0`), strict typecheck. |
| Unit/component tests | Vitest `4.1.12`, jsdom `27.4.0`, `@vue/test-utils` `2.4.6`, ESLint `9.x` + `eslint-plugin-vue`/`typescript-eslint`/`vue-eslint-parser` | lockfile devDependencies | MIT / ISC-style permissive | Unit/component/a11y-adjacent checks and `vue/no-v-html` policy; test-only. |
| Browser E2E/a11y | Playwright `1.65.2`, `@axe-core/playwright` `4.10.2` (axe-core `4.x`) | lockfile devDependencies; browsers preinstalled locally | Apache-2.0 (Playwright) / MPL-2.0 (axe-core) | Real Chromium E2E, CSP/cookie/storage/CSP/DOM scans and WCAG A/AA Axe checks; test-only, not shipped. |
| Embedded design system/charts | In-repo (`web/src/components/ui`, `web/src/styles/main.css`) | original M9 code | project license | Avoids third-party runtime CSS-in-JS/UI dependency; inline SVG charts generated by Vue bindings. |
| Official Hysteria Core | unchanged pinned official binary | `v2.14.1` / commit `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2` | upstream MIT + recorded notices | No source edits/upgrades/forks; M9 does not change Core config/subscription semantics. |

Frontend dependencies are dev/build-time except the four small runtime libraries above; no CDN/runtime external script is loaded. `package-lock.json` pins exact versions; `node_modules` and browser test artifacts are gitignored; the built `internal/web/dist` is committed for offline Go builds. Context/ADR constraint tests allow `internal/web/` HTTP imports and include the Go test-only `scripts/e2e-server` fixture without adding forbidden `os/exec`/shell/network-server imports to production packages. No GPL-3.0/unlicensed Phase 2 code was copied.

## M10 dependency/usage update

M10 adds **no Go module, no frontend package and no database driver**;
`go.mod`/`go.sum` and `web/package.json`/`package-lock.json` are unchanged from
M9.

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| ACME HTTP-01 client | `golang.org/x/crypto/acme` | already pinned via `golang.org/x/crypto v0.62.0` in `go.mod`/`go.sum`; resolved from the existing module cache | BSD-3-Clause | Official Go ACME client used only by `internal/acme/` for bounded HTTP-01 order/account/challenge/finalization; no new module/version, no `acme/autocert`, no DNS provider plugin or SDK. Import allowlist in `repo_constraints_test.go` adds only `internal/acme/`. |
| Local ACME test CA | Go standard library (`crypto/x509`, `crypto/ecdsa`, `net/http/httptest`) | Go 1.26+ (validated 1.27.3) | BSD-3-Clause (Go) | Test-only disposable RFC 8555 HTTP-01 mock CA in `internal/acme/client_test.go` and `internal/api/m10_acme_mock_test.go`; never contacts a public CA and never performs production issuance. |
| Server-side firewall/cert validation | Go standard library (`crypto/x509`, `net/netip`, `crypto/sha256`) | Go 1.26+ | BSD-3-Clause (Go) | Shared typed firewall model/compiler (`internal/network/`) and certificate bundle validation; no nftables library/shell binding. `net/netip` import allowlist adds `internal/domain/` and `internal/network/`; `net`/`net/http`/`net/url` allowlists add `internal/acme/`. |
| Official Hysteria Core | unchanged pinned official binary | `v2.14.1` / commit `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2` | upstream MIT + recorded notices | No source edits/upgrades/forks. M10 real hopping E2E uses the unmodified pinned Core server/client in isolated WSL2 network namespaces; the server keeps one base UDP port redirected by the restricted Helper table. |
| Frontend M10 pages | existing M9 runtime/dev packages only | unchanged lockfile | MIT/Apache-2.0/MPL-2.0 as recorded for M9 | Certificates/Firewall/Ports/Hopping views use existing in-repo design system components; no new UI library or chart dependency. |
| Linux test environment | nftables 1.0.9, systemd 255, PostgreSQL 16.2, WSL2 Ubuntu 24.04 | test-only host packages | distro packages | Disposable `unshare -n` network namespaces for root firewall and real pinned Core hopping tests; disposable PostgreSQL schema for dual-dialect contracts; not shipped/bundled. |

M10 changes are additive; `internal/testutil/repo_constraints_test.go` remains
the enforcement point for module/import allowlists. No GPL-3.0/unlicensed Phase
2 code was copied. No production DNS provider credentials, production ACME
commands or production certificates are used.

## M11 dependency/usage update

M11 adds **no Go module, no new third-party Go import, no frontend package and
no database driver**; `go.mod`/`go.sum` and `web/package.json`/`package-lock.json`
remain unchanged from M10. Release/installer tooling uses the Go standard
library only.

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| Release bundle manifest/signing/archive tooling | Go standard library (`crypto/ed25519`, `crypto/sha256`, `encoding/json`, `archive/tar`, `compress/gzip`, `flag`, `os`) | Go 1.27.3 | BSD-3-Clause (Go) | `internal/release/` bundle manifest canonicalization/signature/verification and `scripts/release-tool` (`keygen|sign|verify|archive`) for deterministic release bundles; build/test-only, never installed at runtime. No new module. |
| Installer/upgrade/uninstall/restore/doctor | Go standard library + existing internal packages (`internal/helper`, `internal/core`, `internal/crypto`, `internal/backup`, `internal/store/sqlite`, `internal/server`, `internal/agent`, `internal/authd`) plus existing `golang.org/x/sys/unix` via helper | existing pinned versions | BSD/MIT as recorded above | `internal/install/` implements signed-bundle installation, forward-only schema migration, pre-upgrade encrypted backup/snapshot/rollback, offline restore-to-DB, uninstall retention/purge and local posture doctor; fixed process paths/users/services, no shell execution in production code. Import allowlists in `internal/testutil/repo_constraints_test.go` add `internal/install/` (`net/http` for health checks), `internal/release/`, and `cmd/h2mp-helper` install/upgrade/uninstall/doctor behavior. |
| Pinned Core | unchanged official `apernet/hysteria` v2.14.1 commit `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size `25313440` | verified in bundle/install/doctor/upgrade | upstream MIT + recorded notices | Never patched/replaced/upgraded; no network update check enabled (`--disable-update-check`, `HYSTERIA_DISABLE_UPDATE_CHECK=1`). |
| Release signing key | disposable Ed25519 test key outside the repository | generated with `release-tool keygen` for M11 evidence only | n/a | Never committed/logged; production signing key ceremony/custody remains G-D10/M13. Private key file mode `0600`; public key only in evidence/bundle. |
| Supported host/runtime | Ubuntu 24.04 LTS amd64 (WSL2 tested), systemd 255, nftables 1.0.9, util-linux/shadow user tools, embedded modernc SQLite | test/host packages | distro/upstream licenses | Broader Debian/RHEL/arm64/bare-metal matrix NOT VERIFIED (G-D03/M13); no new runtime package dependency beyond previously recorded host tools. |
| Build/test environment | Windows 10/11 + Go 1.27.3, WSL2 Ubuntu 24.04 root, Python3/bash test helpers, systemd-analyze, WSL shutdown/relaunch, Node/npm + Playwright/Chromium (existing), portable PostgreSQL 16.2 (existing) | test-only | n/a | Disposable WSL environment only; no production firewall/cert/CA/ACME/ports modified; no production ACME issuance. `go test -race` NOT VERIFIED (no GCC/CGO). |

M11 changes are additive; `internal/testutil/repo_constraints_test.go` remains
the enforcement point for module/import allowlists and secret/provenance scans.
No GPL-3.0/unlicensed Phase 2 code was copied.

### M11 GitHub publication / server deployment addendum

- Git history was rewritten on 2026-12-22 so every reachable project commit has
  author/committer `AhmadGolbooee <golbouei@gmail.com>`; trees, messages,
  timestamps and parent relationships were preserved. Mapping and verification
  records: `research/git-history-rewrite-map.csv`,
  `research/github-publication-report.md`. Historical reports retain their
  original commit identifiers as historical pre-rewrite references.
- Repository-root `scripts/install-server.sh`, `upgrade-server.sh`,
  `doctor-server.sh`, `backup-server.sh` and `scripts/lib/{common.sh,verify-release.py}`
  add deployment wrappers only; they reuse the existing signed-bundle
  `h2mp-helper` install/upgrade/doctor lifecycle and CLI backup API. They add
  **no Go module, no third-party package, and no new runtime daemon**. Runtime
  verification uses host Ubuntu 24.04 tools already present in the supported
  matrix: `bash`, `curl`, `python3` (stdlib), `openssl` 3 (Ed25519 verification),
  `tar`, `sha256sum`, `systemctl`, nftables and shadow/coreutils. No new
  compiled dependency is shipped by these scripts.
- Root `.gitignore`/`.gitattributes` harden publication (`.env`, private keys,
  certificates, databases, `.h2mpbak` backups, recovery material and local build
  artifacts excluded; public `public.key` verification material allowed).
- Release rebuilt from the rewritten clean commit with the existing M11 Ed25519
  test signing identity (public key raw hex
  `b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`,
  fingerprint `SHA256:ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206`);
  production signing key ceremony remains G-D10/M13 and is not claimed.
- **Status update (1.0.0-m13.6, 2026-12-25):** the current release candidate
  supports Linux amd64 on Ubuntu 22.04/24.04, Debian 12+ and RHEL-family 9
  (WSL2 executable matrix; bare-metal/independent VM/arm64 remain NOT
  VERIFIED), includes the guided installer in both signed bundles, and verified
  P1 standalone, P2 panel-only control-plane, P3 remote node, P4 all-in-one,
  mid-run resume, nftables preflight, real Cloudflare DNS-01/A/AAAA and Let's
  Encrypt **staging** issuance on disposable Ubuntu 24.04 WSL VMs. `go test
  ./...`, `go test -race ./...` and `go vet ./...` pass. M12/M13 are
  implemented; production signing ceremony, independent penetration test,
  Let's Encrypt production issuance, real firewall apply via the wizard stage
  and a full VPN client handshake remain NOT VERIFIED / owner-controlled.
  No production server was contacted or modified.

M0 was stdlib-only; M1 added only the two persistence drivers and their transitive requirements. `internal/testutil/repo_constraints_test.go` enforces the module allowlist and restricts third-party imports to the corresponding adapter packages.

## Personal-use scope note

The project is for personal use only. Public distribution, commercialization, trademark clearance, and legal opinions are not current objectives or M0/M1 gates (G-E01). Dependency/license/SBOM information is maintained for technical traceability (G-D04) and should be revisited if the scope ever changes.
