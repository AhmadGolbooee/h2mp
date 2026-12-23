# M13 Multi-Node and Chaos Verification Report

## 1. Executed scenarios and results

All scenarios use disposable local environments (WSL2 Ubuntu 24.04, isolated
Linux network namespaces/veth, disposable PostgreSQL 16.2 clusters, temporary
systemd units/sockets). No production VPS/database was used.

| Scenario | What was executed | Evidence | Result |
|---|---|---|---|
| Agent-only live systemd lifecycle | Fresh signed Agent-only install, outbound mTLS enrollment, no Control Plane assets, modes/users/peercred, outbound-only listeners, `systemd-analyze verify`, restart identity preservation, v1→v1.1 upgrade with snapshot/new heartbeat, rollback to v1, default uninstall preserve/reinstall same identity, purge cleanup | `agent-systemd-lifecycle.log` + `agent-systemd-lifecycle-summary.json` | PASS |
| Centralized Mode B VM-style E2E | Isolated veth/netns CP + disposable PostgreSQL 16.2; Agent-only systemd node on host; NATed-like outbound-only enrollment; remote config apply via helper/core; real pinned Hysteria 2 Core + real client echo; Agent SIGKILL and controlled stop with Core/authd PIDs unchanged, existing/new client traffic continued, systemd Agent auto-restart; listener/port scan from CP namespace; second independent Agent process receives only server-scoped tasks exactly once; revoked Agent B queued task not executed | `centralized-vm-e2e.log` + `centralized-vm-e2e-summary.json` | PASS |
| Multi-node outage/reconnect/TTL/accounting/revocation | Real PostgreSQL CP + two independent real Agent processes + real authd; initial snapshot/accounting; CP outage: independent Agents survive, pending tasks queue, authd snapshot expires fail-closed; reconnect: both pending tasks execute exactly once with correct server binding, accounting WAL reconciles exactly once (no double charge), authd snapshot recovers/fresh; revoked Agent credentials rejected and queued task not dispatched | `resilience-final.log` + `resilience-summary.json` | PASS |
| PostgreSQL crash/outage | Real CP with runtime least-privilege role; immediate-stop DB crash while uncommitted transaction open; CP remains alive and fails closed (HTTP 401/no fabricated success); DB restart recovers committed task/accounting rows exactly once, uncommitted rolled back, duplicate rejected, CP reconnects | `pg-profile-crash.log` | PASS |
| Disk-full/retention resilience | Real tmpfs full: mutation fails cleanly, server alive/health OK; backup on tiny backup filesystem fails cleanly/records failed row/no partial archives; free space recover write/backup verify; SQLite integrity ok after restart | `disk-full.log` | PASS |
| Multi-distro reboot persistence | WSL distro terminate/relaunch for Ubuntu 22.04, Debian 12, Rocky 9; real `wsl --shutdown` with boot_id/uptime change for Ubuntu 24.04; fixed+instance units active/enabled, health/doctor ok, real Core echo; purge uninstall leaves unrelated tables | `distro-*-{part1,post}.log` | PASS |
| Browser E2E against installed panel | 5/5 Playwright tests (M9/M10 real APIs, CSP/cookies/token storage, keyboard/mobile/Axe, users/groups/notes/search/subscriptions, monitoring/alerts/backups/settings/tools) | `playwright-installed-panel.log` | PASS |

## 2. Chaos/failure-injection coverage boundary

- **Executed:** CP process stop/restart and disconnect/reconnect, Agent SIGKILL
  and controlled stop, PostgreSQL immediate stop/crash recovery, disk full
  (DB and backup filesystem), TLS/API cert hot reload, service/unit restart and
  WSL reboot persistence, revoked Agent rejection, duplicate task/accounting
  dedupe, authd snapshot TTL expiry/recovery, isolated network namespace
  partition-like outage, helper/authd outage survival (real Core continues).
- **Not executed / NOT VERIFIED:** multiple independent hypervisor/cloud VMs in
  separate kernels/hosts (matrix uses WSL2 distro userspaces sharing the kernel
  plus isolated network namespaces/processes), long-duration soak/soak-memory
  leak testing, WAN packet loss/latency/MTU/QUIC migration chaos, external
  cloud/proxy load balancer timeout benchmarking, clock jump at OS level outside
  Go-injected clock/TTL tests, disk bit-rot/filesystem corruption beyond DB
  integrity checks, simultaneous multi-node failure storm, active-passive CP
  failover (no active-active HA by scope).
- No claims are made for those unexecuted scenarios; they are listed as
  documented limitations in `known-limitations.md` and release-readiness report.

## 3. Multi-VM wording caution

The Mode B and resilience scenarios are **multi-process/multi-node isolated
environments inside one disposable WSL2 VM plus network namespaces**, not
separate virtual machines on independent hypervisors. They are real processes,
real PostgreSQL, real mTLS, real systemd/node environment, real Core/client;
this report does not label them as independent multi-VM hypervisor evidence.
