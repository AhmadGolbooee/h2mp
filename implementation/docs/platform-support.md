# H2MP Standalone Platform Support (M11)

## Supported matrix (evidence-based)

| Platform | Architecture | Status |
|---|---|---|
| Ubuntu 24.04 LTS (Noble), systemd 255, nftables 1.0.9, tested in WSL2 (`6.18` Microsoft kernel) | amd64 (x86_64) | **Supported for M11 Standalone (Mode A) raw-host candidate** within the tested WSL2 environment |
| Debian 12+, Ubuntu 22.04, RHEL-family 9 | amd64/arm64 | **NOT VERIFIED / not claimed** (G-D03, M13) |
| Ubuntu 24.04 | arm64 | **NOT VERIFIED / not claimed** (G-D03, M13) |
| Ubuntu 24.04 amd64 VPS, systemd 255, nftables 1.0.9 (one host: `109.248.162.160`, release `1.0.0-m11.1`) | amd64 (x86_64) | **Verified for the tested Mode A scenarios**; see `research/vps-installation-report.md` |
| Other bare-metal/physical hosts, non-WSL kernels, other systemd/nftables versions | any | **NOT VERIFIED / not claimed** |

The installer validates the host and **fails closed** with a clear error on
unsupported distributions/architectures, missing systemd state, missing
`/usr/sbin/nft`, or unsupported systemd versions. There is no production
override; `AllowUnsupportedPlatform` exists only in the Go test options for
portable unit tests. Broader distribution/architecture validation remains
G-D03 and is not implied by M11 release evidence.

## Required host dependencies (Ubuntu 24.04 amd64)

- Linux amd64, systemd 255 (system state `running`, `/run/systemd/system`
  present), nftables 1.0.9 (`/usr/sbin/nft`).
- `useradd`/`userdel`/`groupdel` (shadow/passwd) for the fixed service users
  and optional removal.
- util-linux/systemd tools (`systemctl`, `systemd-analyze` for operator checks).
- Coreutils and bash only for operator/test scripts; product binaries never
  invoke a shell or arbitrary commands.
- SQLite is embedded (`modernc.org/sqlite`); no external database, Node/npm,
  Redis, or message broker is required at runtime.
- Optional outbound HTTPS/CA trust only if ACME HTTP-01 or external services
  are configured by the operator. Public ACME staging/production issuance has
  not been verified in M11.

## Build/test-only tooling

- Go 1.27.3 (`CGO_ENABLED=0` static Linux builds; `-trimpath -buildvcs=false`).
- Node/npm only to rebuild the committed embedded SPA (`internal/web/dist` is
  committed; Go builds are offline/no-Node).
- Bash/Python/root WSL2, `unshare -n`/`unshare -m`, systemd 255, nftables 1.0.9
  and portable PostgreSQL 16.2 for regression contracts. Playwright/Chromium
  for browser evidence on the Windows host.
- `go test -race` requires CGO/GCC and is **NOT VERIFIED** in this environment
  (no GCC).

## WSL2 notes

The M11 evidence ran on a disposable WSL2 Ubuntu 24.04 instance with systemd
enabled (`/run/systemd/system`, systemd 255), nftables 1.0.9 and Windows
localhost forwarding for browser access to the loopback panel. Actual WSL
shutdown/relaunch was used to verify service enablement and Core instance
restart on boot. This does not constitute evidence for physical hosts,
different kernels or non-WSL systemd deployments.

## Panel listener policy

The default panel listener is `127.0.0.1:8080` (loopback HTTP). A non-loopback
bind requires startup TLS (`--tls-cert`/`--tls-key`) or an operator-managed
external TLS reverse proxy on the same host; the server refuses plain HTTP on a
non-loopback address. Panel TLS runtime/ACME automation remains deferred and is
not claimed for M11; see `standalone-configuration.md`.

## Certificate/ACME limitations (preserved from M10)

HTTP-01 issuance/renewal is implemented and verified against a local RFC 8555
mock CA; public ACME staging/production issuance is **NOT VERIFIED** (no public
domain/port-80 challenge infrastructure). DNS-01 remains blocked (G-B16/OQ-19)
with no provider SDK or fake controls. These limits do not block the Mode A
local-control-plane candidate.
