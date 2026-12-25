# H2MP Platform Support (1.0.0-m13.4)

## Supported matrix (evidence-based)

The `1.0.0-m13.4` release candidate carries the M13 hardening platform matrix
and the guided-installer remediation acceptance. M13 validated the Linux amd64
candidate on four disposable WSL2 systemd environments: the same signed release
bundle was installed on each, exercised end-to-end with the pinned official
Hysteria 2 Core v2.14.1 and a real client, upgraded from `1.0.0-m13` to
`1.0.0-m13.1`, checked for downgrade refusal, restarted across a WSL distro
terminate/relaunch (Ubuntu 24.04 additionally across `wsl --shutdown`), and
purge-uninstalled while preserving unrelated nftables tables/files. The
installer remediation (2026-12-25) additionally verified P1 standalone, P2
panel-only control-plane, P3 remote node, P4 all-in-one, mid-run resume,
nftables preflight and real Cloudflare/Let's Encrypt-staging flows on clean
disposable Ubuntu 24.04 amd64 WSL2 VMs.

| Platform | Architecture | systemd / nftables | M13 status |
|---|---|---|---|
| Ubuntu 24.04.5 LTS (Noble), WSL2 (`6.18` Microsoft kernel) | amd64 | systemd 255 / nftables 1.0.9 | **PASS** (fresh install, helper/doctor, systemd hardening, peercred, real Core/client E2E, accounting/quota, cert hot reload, firewall/hopping/ports, unrelated IPv4/IPv6 nft preservation, upgrade/downgrade refusal, reboot persistence, purge uninstall) |
| Ubuntu 22.04.5 LTS (Jammy), WSL2 | amd64 | systemd 249 / nftables 1.0.2 | **PASS** (same matrix; WSL distro terminate/relaunch persistence) |
| Debian GNU/Linux 12 (bookworm), WSL2 | amd64 | systemd 252 / nftables 1.0.6 | **PASS** (same matrix; WSL distro terminate/relaunch persistence) |
| Rocky Linux 9.9 (Blue Onyx), WSL2 | amd64 | systemd 252 / nftables 1.0.9 | **PASS** (same matrix; WSL distro terminate/relaunch persistence) |
| Ubuntu 24.04 amd64 physical/bare-metal or cloud VM | amd64 | expected 255 / 1.0.9 | **NOT VERIFIED** (WSL2 evidence is not bare-metal evidence) |
| Ubuntu 22.04 / Debian 12 / RHEL-family 9 physical/bare-metal VMs | amd64 | distro defaults | **NOT VERIFIED** (not run on independent hypervisor VMs) |
| Any Linux distribution | arm64 (aarch64) | n/a | **NOT VERIFIED / not claimed** (no arm64 build artifact or environment tested) |
| Other Linux distributions/versions (e.g. Debian 11, Ubuntu 20.04, RHEL 8, Fedora, Alpine) | any | n/a | **NOT VERIFIED / refused by installer** |
| Windows | any | n/a | **NOT VERIFIED / not supported for product runtime** |

The WSL2 environments are real disposable Linux userspaces with their own
systemd PID 1, users, filesystem, nftables state and installed units; they are
not independent hypervisor VMs and share the Microsoft WSL2 kernel. Physical
host, independent VM, non-WSL kernel and arm64 validation remain outside the
executed M13 platform matrix and are recorded as limitations.

## Installer platform validation (M13)

The signed installer fails closed on unsupported environments:

- Runtime OS/arch must be `linux/amd64`. The arm64 build artifact is not
  produced/claimed by this release.
- `/etc/os-release` must identify Ubuntu 22.04 or 24.04, Debian major >= 12, or
  a RHEL-family ID (`rhel`, `rocky`, `almalinux`, `centos`) with major 9.
- `/run/systemd/system` must exist (systemd running), `/usr/sbin/nft` must exist,
  and `systemctl --version` must report systemd major 249–257.
- At least 256 MiB free space is required before install/upgrade.
- Unsupported OS/version/architecture fails before any host mutation; this is
  covered by installer tests and the M13 negative install checks.

## Required host dependencies

- Linux amd64, systemd (state running; tested 249/252/255), nftables at
  `/usr/sbin/nft` (tested 1.0.2/1.0.6/1.0.9). On a clean host install it first:
  `apt-get install -y nftables` (Debian/Ubuntu) or `dnf install -y nftables`
  (RHEL-family). `h2mp-wizard` and `h2mp-helper` fail fast with this hint
  before any mutation if it is missing.
- `useradd`/`userdel`/`groupdel` (shadow/passwd) for fixed service users.
- util-linux/systemd tools (`systemctl`, `systemd-analyze` for operator checks).
- For the guided Cloudflare DNS-01 panel TLS flow: outbound HTTPS to Cloudflare
  and Let's Encrypt, a Cloudflare-managed hostname and an API token with
  Zone:Read + DNS:Edit (or use `--no-tls` for a loopback-only install).
- SQLite is embedded (`modernc.org/sqlite`); no external database, Node/npm,
  Redis or message broker is required at runtime for Mode A.
- Mode B requires an external PostgreSQL server and operational client tools
  (`psql`, `pg_dump`, `pg_restore`; `pg_basebackup`/`pg_ctl` for PITR) matching
  the server major version, with a least-privilege runtime role and optionally
  a separate migration role.
- Coreutils/bash/Python3 are used by operator/test scripts only; product
  binaries never invoke a shell or arbitrary commands.

## Build/test-only tooling

- Go 1.27.3 Windows / Go 1.27.5 Linux (WSL2), static `CGO_ENABLED=0` release
  builds with `-trimpath -buildvcs=false`; race testing uses CGO/GCC in WSL2.
- Node/npm only to rebuild the committed embedded SPA (`internal/web/dist` is
  committed; Go builds are offline/no-Node).
- Playwright/Chromium on Windows for browser evidence against the installed
  panel via a test-only loopback relay.
- Portable PostgreSQL 16.2 server plus Ubuntu PostgreSQL 16 client tools for
  Mode B, backup/restore and PITR drills.

## Panel listener policy

The default Mode A panel binds `127.0.0.1:8080` (loopback HTTP) when no TLS
flags are configured. The guided installer wires Panel TLS on port 443 (with
an HTTP→HTTPS redirect on port 80) using `/etc/h2mp/panel-tls/` and
`/etc/h2mp/server-flags.env`; explicit `h2mp-server` argv flags take precedence
over that file, and environment variables fill only flags not set on the
command line. A non-loopback bind requires TLS (`--tls-cert`/`--tls-key`) or
an operator-managed same-host TLS reverse proxy; the server refuses plain HTTP
on a non-loopback address. When TLS is configured, `--http-redirect <addr>`
starts a distinct plain-HTTP listener that answers with a 308 redirect to
HTTPS and never accepts credentials. M13 TLS scan verified TLS 1.0/1.1
rejection, TLS 1.2/1.3 success, HSTS (`max-age=31536000`), CSP/security
headers, plaintext-to-TLS rejection and a full TCP scan showing only the
intended panel port on the isolated target; the redirect behavior is covered
by server tests and the installer acceptance.

## Certificate/ACME status

HTTP-01 issuance/renewal is implemented and verified against a local RFC 8555
mock CA. DNS-01 is implemented with the Cloudflare provider adapter and the
guided installer; the 2026-12-25 acceptance verified real Cloudflare zone
preflight, DNS-01 TXT publication, real Cloudflare A/AAAA upsert and Let's
Encrypt **staging** certificate issuance and TLS wiring on disposable Ubuntu
24.04 VMs (automatic renewal timing was not waited out end-to-end).
Let's Encrypt **production** issuance remains **NOT VERIFIED** (acceptance used
`--staging`); validate production on a disposable hostname before relying on
it. The guided installer wires panel TLS automatically; manual/imported startup
certificates remain supported separately (`--http-redirect`). See
`known-limitations.md`.
