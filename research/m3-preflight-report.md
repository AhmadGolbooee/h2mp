# M3 Preflight Report — Helper & System Operations

- **Authorization:** M3 only (helper/system-operation foundation). M4+ not authorized.
- **Date:** 2026-12-20
- **Repository:** current branch at `b88d175` (M2 + remediation); existing untracked fast-verification files preserved.
- **Inputs reviewed:** approved architecture/planning docs (`recommended-architecture.md`, `system-components.md`, `security-architecture.md`, `security-remediation-plan.md`, `technology-decisions.md`, implementation milestone/component/dependency/gate/security/testing plans), M0/M1/M2 reports, M2 remediation report, WP4 helper PoC + results/log, current source/tests/docs/Git history.
- **Decision:** proceed; no ADR/architecture change is required. Some RPC operation schemas were only PoC-level; M3 will freeze a strict, closed schema in code/docs as an implementation detail, not an ADR change. Scope below matches the approved milestone plan.

## 1. Exact M3 scope

From `architecture/implementation/milestone-plan.md` **M3 — Privileged helper, systemd integration and host operations**:

- Go `h2mp-helper` typed root RPC service over a protected Unix socket.
- Strict framed JSON protocol (`id/op/params`, closed operation enum/error codes, size/depth/duplicate-key/UTF-8 validation).
- Linux peer authentication using `SO_PEERCRED`; root-owned socket directory/socket permissions; reject unauthorized UID/GID.
- Allowlisted atomic file writes confined to fixed paths with fixed owner/modes, symlink/traversal/TOCTOU resistance (dir-fd/openat/`O_NOFOLLOW`, temp+fsync+rename).
- Allowlisted systemd unit lifecycle for H2MP-owned instance units, using fixed absolute argv and timeouts, with actual state verification.
- nftables engine foundation for the dedicated `inet h2mp` table: typed rules, snapshot/plan/apply/rollback, atomic `nft -f`, preservation of unrelated IPv4/IPv6 tables and rules, rejection of global flush/resolver changes.
- Bounded read-only diagnostics.
- Security/rate/time/concurrency limits, closed error responses, no secrets in errors/logs.
- systemd unit templates/hardening, socket/parent directories, installer user/dir slice (M3 slice only; full installer/update pipeline remains M11).
- Linux root/VM test harness and evidence.

**Explicitly out of M3:** Agent runtime, task/operations engine, core integration, authd, users/subscriptions/accounting, backup/restore workflows, full installer/updater, frontend, MCP, centralized deployment, full M10 firewall feature surface.

## 2. Required components/interfaces

| Component | M3 responsibility |
|---|---|
| `cmd/h2mp-helper` | root service entrypoint: `serve`, protocol/handshake, graceful shutdown, socket lifecycle/stale handling; local `install`/`version`/`doctor` style helper slice |
| `internal/helper` | typed protocol, strict decoder, peercred, socket server/client, rate/time/concurrency limits, safe errors, audit/logging |
| file operations | `config.write`/`cert.write` fixed relative allowlist, digest check, fixed modes/owner/group, atomic durable write, symlink/traversal rejection |
| systemd operations | `service.start/stop/restart/reload/status` for derived `h2mp-instance@<instance>.service`; fixed `/usr/bin/systemctl` argv; timeout; verify actual state |
| nftables foundation | typed chain/rule model; `firewall.snapshot/plan/apply/rollback` for `inet h2mp` only; snapshot storage; atomic apply; rollback; unrelated-rule preservation |
| diagnostics | `diagnostics.read` fixed topics only, bounded output (no secrets/free-form file reads) |
| systemd/install slice | unit files/hardening for helper/server/instance template; fixed service users/dirs; socket dir |
| test harness | Go unit/fuzz/negative tests + root Linux integration script against WSL/systemd/nftables |
| docs | helper protocol, privilege model, operations, install slice, limitations, evidence |

## 3. Existing PoC functionality to convert

WP4 PoC (`validation-poc/wp4_helper/helper_poc.py`) validated:
- Unix socket bind/mode, parent dir mode, stale-socket removal.
- `SO_PEERCRED` records and allow/deny by configured UID/GID (unprivileged PoC only).
- Newline-framed strict JSON, duplicate-key/depth/UTF-8/top-level/size rejection.
- Closed ops (`ping`, `status.get`, `service.reload`, `config.write`), exact top-level/params keys, instance/unit/path allowlists, digest checks.
- Atomic temp+fsync+rename, symlink file/dir rejection, traversal/NUL/backslash rejection.
- Safe closed error codes/no leak markers; concurrent pings.
- PoC limitations: ran unprivileged; no real `systemctl`/nftables; no second OS user; socket installation into root-owned fixed dir unvalidated; `service.reload` only returned argv plan.

M3 converts the boundary/schema/negative-test design into Go and adds the real root operations, real cross-UID test, real systemd and nftables tests, fixed ownership/modes, and unit installation slice. M3 will not copy PoC code; it is clean-room Go implementation.

## 4. Required Linux-specific capabilities

- `SO_PEERCRED` on `AF_UNIX` stream sockets; peer UID/GID validation.
- root-owned `0750` runtime/socket directory, restricted socket mode, symlink/stale-socket checks.
- `openat`/dir-fd/`O_NOFOLLOW`, `O_EXCL` temp creation, `fsync`, `renameat`; fixed POSIX modes/owner/group.
- real systemd `systemctl` (Ubuntu/WSL systemd 255 available as root) with fixed `/usr/bin/systemctl`, allowlisted unit names, bounded timeout, actual state query.
- nftables `inet h2mp` table via fixed `/usr/sbin/nft -f -`; typed rule compiler/snapshot/rollback; test root can seed unrelated IPv4/IPv6 tables.
- ability to run a second UID/GID client (for peercred allow/deny); use a dedicated temporary OS user/`setpriv` in the root test harness.
- cleanup of temporary units/socket/snapshots/nft table/users after tests.

## 5. Root privilege boundaries

- `h2mp-server` and future Agent/authd/core: unprivileged dedicated users; no direct root/systemd/nftables/filesystem host mutation.
- `h2mp-helper`: only root service; minimal closed RPC; no shell, no arbitrary executable/path/unit/URL/command; fixed absolute `/usr/bin/systemctl` and `/usr/sbin/nft`; fixed file roots and unit pattern.
- Unix socket: root-owned directory `0750`, socket mode `0660` (group restricted) or `0600` when no group configured; peercred UID ± optional GID must match configured values; unauthorized peers get a closed `permission_denied` response and no operation.
- File targets: fixed `/etc/h2mp` subtree; only allowed instance config/cert/key relative names; fixed `0640` config/cert and `0600` key; no arbitrary paths/symlinks.
- systemd: only `h2mp-instance@<safe-instance>.service`; no arbitrary unit names/verbs/arguments; verify ActiveState/SubState after mutation.
- nftables: only `inet h2mp`; no global flush/delete, no resolver changes, no arbitrary script from callers; snapshots only own table.
- Helper unavailable: mutations fail closed; no shell/root fallback; server remains unprivileged.

## 6. Relevant findings/gates

- **Primary M3 exit gates:** G-B17 (packaging/distro matrix; M3 slice/VM evidence), **G-C01** real systemd root ops/hardening, **G-C02** nftables dedicated-table preservation/rollback IPv4+IPv6, **G-C03** cross-UID `SO_PEERCRED` root socket/dir, **G-C04** root-owned modes/owner and posture enforcement, **G-C07** Go helper parity with WP4 fuzz/negative/allowlist/symlink/no-shell/concurrency.
- **Related:** G-B14 key/dir locations (helper install slice), G-B18/G-B19 unaffected, G-C15 secret redaction/canary on helper logs/errors, BLZ-03 (only helper root), FLM-01/EVO-01 (helper modes/symlink), FLM-04/EVO-02 (nftables preservation), S-05/S-06, OPS-02/OPS-03; G-C13/G-D03 full installer/distro matrix remains outside M3 and must not be closed.
- Gates will be reported exactly; no gate closed by compilation alone. Root WSL evidence is not a distro matrix (G-B17/G-D03 remain partial/not verified for Debian/RHEL/ARM).

## 7. Test environment availability

- Windows dev host (Go 1.27.3) for portable protocol/unit tests.
- WSL2 Ubuntu 24.04.5 with root via `wsl -u root`; systemd 255 running; `nftables` v1.0.9 installed for M3 root verification (test-only environment; no repo dependency).
- Root WSL can create temporary systemd units/template, run fixed `systemctl`, create temporary users (for cross-UID peercred), and seed/clean nftables tables. No full VM/distro matrix; only Ubuntu/WSL Linux amd64 M3 evidence.
- Linux test binaries cross-compiled with `CGO_ENABLED=0`; root integration tests gated by env + euid 0 and run by a WSL root runner. Portable tests run on Windows; Linux-only tests are never reported PASS on Windows.

## 8. Unresolved architectural decisions

- **None requiring ADR change.** RPC operation schemas beyond the PoC are not fully enumerated in architecture; M3 will freeze a closed schema in `docs/helper-protocol.md`/code for the approved M3 operations, preserving the PoC semantics. nftables typed model is an M3 foundation for later M10; M3 will implement only the dedicated-table snapshot/plan/apply/rollback/preservation semantics, not the full application firewall feature set.
- `binary.swap`, install-time user creation, and full installer/unit matrix will be limited to the approved M3 installer slice; full installer/update pipeline remains M11. If a safe implementation would require expanding scope, it will be documented rather than implemented.
- WSL root/systemd/nftables is used as the Linux integration environment; distro/arch matrix (Debian/RHEL/ARM) remains G-B17/G-D03 future evidence.

## 9. Preflight conclusion

Proceed with M3 implementation within the above scope. No material architecture/ADR conflict, no need for M4, no shell execution, no schema/migration change. Stop and report if real root/systemd/nftables integration cannot be safely exercised or if a required operation would require arbitrary shell/path/unit access.