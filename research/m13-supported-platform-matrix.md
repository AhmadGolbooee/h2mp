# M13 Supported Platform Matrix Report

## Result summary

- **Passed matrix (amd64):** Ubuntu 24.04.5 LTS (systemd 255, nftables 1.0.9), Ubuntu 22.04.5 LTS (systemd 249, nftables 1.0.2), Debian GNU/Linux 12 bookworm (systemd 252, nftables 1.0.6), Rocky Linux 9.9 (systemd 252, nftables 1.0.9), all in real disposable WSL2 systemd userspaces with distinct root filesystems/users/units/nftables state.
- **Not verified:** arm64/aarch64, physical/bare-metal hosts, independent external hypervisor VMs, non-WSL kernels, other distro versions (installer fails closed for unsupported OS/version/arch).
- **Caveat:** WSL2 distro environments share the Microsoft WSL2 kernel; they validate distro/systemd/nftables/userspace behavior, not independent-kernel/bare-metal hardware.

## What was executed per distro

For each of the four environments, against the signed `1.0.0-m13` bundle and
`1.0.0-m13.1` upgrade bundle with the pinned official Hysteria 2 Core v2.14.1:

1. Environment capture and clean disposable baseline.
2. Independent signature/manifest/SHA256SUMS/Core-pin verification of both bundles.
3. Fresh signed install with root `--secret-fd`; install JSON version/schema 11/bootstrap/core checks; four fixed units active+enabled; healthz/readyz 200.
4. Custody/users/sockets/listeners checks: config/state/key/db/agent/authd modes & owners; nologin service users; Unix socket modes 0660; panel loopback-only; no wildcard listeners.
5. `h2mp-helper doctor` all 34 checks ok; `systemd-analyze verify` clean; `systemd-analyze security` exposure summaries recorded (authd 2.8, server 4.6, helper 3.8, agent 2.9).
6. Cross-UID peercred: unprivileged `nobody` denied helper/authd-control sockets; `h2mp-agent` allowed helper socket.
7. First-run CLI login/password change/health dependencies; instance config apply; profile/user/subscription creation.
8. Seeded unrelated IPv4+IPv6 nftables tables; full API/Core E2E: real pinned Core client echo, quota write/read, traffic accounting event, certificate generate/verify/assign hot reload (Core PID unchanged), managed firewall apply/observe/rollback, port check/release, hopping apply/disable, audit redaction; unrelated IPv4/IPv6 tables unchanged.
9. Upgrade `1.0.0-m13` → `1.0.0-m13.1`: pre-upgrade encrypted backup mode 600, data preserved, health/doctor ok, unit active, real Core echo; downgrade to `1.0.0-m13` refused with no outage.
10. WSL distro terminate/relaunch (Ubuntu 24.04 additionally real `wsl --shutdown`, boot_id changed, uptime ~9s): fixed + instance units active/enabled, health ok, doctor ok, real Core echo; purge uninstall removed only H2MP assets/users/table while re-seeded unrelated tables survived.

Evidence: `research/m13-evidence/final-verification/distro-{ubuntu2404,ubuntu2204,debian12,rocky9}-{part1,post}.log`.
Additional fresh-install posture/TLS/full TCP port scan on Ubuntu 24.04:
`posture-tls-port-scan.log` PASS.

## Installer support policy after M13

`validatePlatform` rejects non-Linux/amd64 (no arm64 artifact claimed),
unsupported `/etc/os-release`, missing running systemd, missing `/usr/sbin/nft`,
systemd major outside 249–257, insufficient free space (<256 MiB), and
unsupported bundle OS/arch/manifest; tests cover accepted/rejected
distributions and versions (`platform_m13_test.go`). Unsupported Ubuntu 20.04
and foreign-file installation are rejected with no mutation
(`standalone-e2e.log`).

## Limitations / follow-up

To claim arm64 or physical/independent-VM support, build/sign an arm64 bundle
with a pinned arm64 Core artifact and rerun the full matrix on actual arm64 and
physical/independent hypervisor hosts. Those are recorded as NOT VERIFIED in
`implementation/docs/platform-support.md`, `known-limitations.md` and the final
gate reconciliation.
