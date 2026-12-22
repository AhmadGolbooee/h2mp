# VPS Deployment Preflight Report — H2MP Standalone (M11)

Date: 2026-12-22. Result: **STOPPED BEFORE ANY SERVER MUTATION — platform
mismatch. User selected "Stop; use Ubuntu 24.04 instead".**

## Target and connection

- IPv4: `46.8.231.245`, SSH port 22 (TCP reachable from admin host).
- IPv6: `2a13:7c00:4:15:f816:3eff:feea:a75f` (present on server interface; direct
  IPv6 TCP from the admin host failed, so IPv4 was used first as required).
- SSH user: `root`; password authentication; password was supplied only to a
  memory-only local password bridge for the SSH askpass helper and was never
  written to files, scripts, argv, Git, logs, reports or output. Temporary
  bridge/askpass/SSH config files were deleted after preflight.
- SSH banner: `SSH-2.0-OpenSSH_10.2p1 Ubuntu-2ubuntu3.8`.
- Host keys recorded and pinned for the session (no blind
  `StrictHostKeyChecking=no`):
  - ED25519: `SHA256:TveR6VPhJB5bPIC5sFWGHK2qjdXW0XtPyiwjQMW6MbE`
  - ECDSA: `SHA256:ChcA+uU6VEuScxM2k84oNlILTUCyIlvrqMt5UqSItfU`
  - RSA: `SHA256:r2fFdCZ/tYjnGbzj4F+ekJ76FLmKn9KC++pxhyXr6X8`
- Commands executed on the VPS were read-only inspection commands only.

## Observed server identity and state

- Hostname: `nex6580612085-6200037`; KVM/OpenStack Nova VM.
- OS: **Ubuntu 26.04.1 LTS (resolute)**.
- Kernel/arch: `Linux 7.0.0-43-generic x86_64`; 1 vCPU.
- RAM: 956 MB total (~741 MB available); swap 0.
- Disk: `/dev/vda1` ext4 10 GB total, ~6.4 GB available (29% used).
- systemd: **259** (`259.9-0ubuntu0.1`), state `running`.
- nftables: **1.1.6** (`nftables v1.1.6 (Commodore Bullmoose #7)`).
- OpenSSL 3.5.5; Python 3.14.4; curl/tar/sha256sum/systemctl/useradd etc.
  present.
- Network: `eth0` IPv4 `46.8.231.245/24` and IPv6
  `2a13:7c00:4:15:f816:3eff:feea:a75f/64`; outbound HTTPS to `github.com` and
  `api.github.com` returns HTTP 200.
- Existing firewall: **`table inet egress_guard`** (existing unrelated table;
  must be preserved untouched). No `inet h2mp` table present.
- Existing services include ssh, fail2ban, chrony, systemd-networkd/resolved,
  tuned, unattended-upgrades, qemu-guest-agent; no H2MP units.
- Existing H2MP state: **none** — `/etc/h2mp`, `/etc/h2mp-authd`,
  `/var/lib/h2mp*`, `/usr/local/lib/h2mp`, `/usr/local/bin/h2mp`, `/run/h2mp`,
  H2MP systemd units and `h2mp`/`h2mp-agent`/`h2mp-authd`/`hysteria` users are
  all absent.
- No listeners on 80/443/8080/18080/24443/20000/29001; only SSH/loopback DNS/
  NTP listeners present.

## Stop condition

- Approved M11 supported/verified matrix: **Ubuntu 24.04 LTS amd64 with
  systemd 255 and nftables 1.0.9 (WSL2-tested)**.
- This VPS is **Ubuntu 26.04.1 LTS / systemd 259 / nftables 1.1.6**, outside
  the validated matrix. The signed M11 installer and deployment wrappers fail
  closed on this platform; accepting it would require platform-validation code
  changes, a new signed test release, and explicit scope authorization.
- Per the mission stop conditions ("if a platform/scope decision is needed,
  stop and ask"), the platform decision was presented to the user. The user
  chose: **"Stop; use Ubuntu 24.04 instead."**
- **No packages were installed, no users/directories/services/units/firewall
  rules were created or changed, no files were written on the VPS, and no
  existing service was restarted or stopped.** The existing `inet egress_guard`
  table and all unrelated server state remain untouched.
- No secret/credential was written to project files/logs/Git; temporary local
  authentication helper material was removed.

## Evidence files

- `research/vps-preflight.log` — first read-only inventory (identity, disk,
  network, tools, firewall, existing state).
- `research/vps-preflight-state.log` — H2MP absence/users/listeners/nft tables/
  running services/OS packages/network check.

## Next step

Pause deployment and wait for an **Ubuntu 24.04 LTS amd64** host (systemd 255,
nftables 1.0.9) or explicit authorization for a controlled compatibility
extension. No M12/M13 work started.
