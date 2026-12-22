# Service Lifecycle and Operations (M11)

## Units and service accounts

| Unit | Account | Role |
|---|---|---|
| `h2mp-authd.service` | `h2mp-authd` (`h2mp` group) | Local authentication/CA daemon, per-instance HTTP auth callback listeners, signed offline snapshot, reservation/accounting coordination |
| `h2mp-server.service` | `h2mp` (`h2mp` group) | Control-plane API + embedded SPA, SQLite, Agent/authd Unix sockets |
| `h2mp-helper.service` | `root` (bounded capabilities) | Typed privileged host operations: fixed systemd units, fixed `inet h2mp` nftables table, fixed path writes, Core verify/install, bounded port probe |
| `h2mp-agent.service` | `h2mp-agent` (`h2mp` supplement) | Local Agent: heartbeat/poll, Core/network tasks, durable journal/audit/usage WAL, local accounting IPC |
| `h2mp-instance@<name>.service` | `hysteria` | Managed Core instance; enabled when started by config apply, disabled/stopped explicitly |

All units use `Restart=on-failure`, bounded `TimeoutStartSec/TimeoutStopSec`,
and the hardening directives listed in `standalone-configuration.md`.

## Startup order and dependencies

1. Filesystem, network targets.
2. `h2mp-authd.service` starts (local CA/state, control socket).
3. `h2mp-server.service` starts after authd (`Wants=`, not `Requires=`) and
   creates `/run/h2mp` plus Agent/authd sockets, loads/migrates DB, publishes
   health; authd sync runs periodically and on demand.
4. `h2mp-helper.service` starts with its Unix socket and state/snapshot dirs;
   it performs no automatic nftables/Core mutation at startup.
5. `h2mp-agent.service` starts after server/helper, connects to their Unix
   sockets, heartbeats, registers the local server/agent identity and polls
   tasks.
6. Instance units are started/enabled by config apply tasks through
   Agent→Helper; Core uses authd HTTP callback and `/run/h2mp-authd/ca.pem`.

## Shutdown order

`systemctl stop h2mp-instance@<name>.service` first, then
`h2mp-agent`, `h2mp-helper`, `h2mp-server`, `h2mp-authd` (or `systemctl stop`
with dependency ordering). Server drains HTTP and closes sockets/SQLite;
helper/agent/authd remove their own sockets after same-inode checks; SQLite
WAL checkpoints/recover on next open; Core stops gracefully on SIGTERM.

## Common operations

```bash
# Status
systemctl status h2mp-authd h2mp-server h2mp-helper h2mp-agent
/usr/local/lib/h2mp/h2mp-helper doctor --json
h2mp --output json status
journalctl -u h2mp-server -u h2mp-agent -u h2mp-helper -u h2mp-authd -n 100 --no-pager

# Restart a single service (preserves data/sockets safely)
sudo systemctl restart h2mp-server.service
sudo systemctl restart h2mp-agent.service

# Instance lifecycle via API/CLI
h2mp instance start --id <id> --wait
h2mp instance restart --id <id> --wait
h2mp instance stop --id <id> --wait
systemctl status h2mp-instance@<name>.service
```

## Degraded/outage behavior (verified)

- **authd down:** authenticated health reports `status=degraded`,
  `dependencies.authd=unavailable`; starting authd returns health to `ok` once
  synchronised. Core existing processes remain; new auth fails closed unless a
  valid offline snapshot path applies.
- **Control plane (`h2mp-server`) down:** Core instance and authd continue.
  Authd's signed offline snapshot, with Agent-local accounting IPC for quota
  enforcement, authenticates new client connections while CP is stopped; a real
  pinned Core client echo succeeded during CP outage in M11 evidence. Health
  returns to `ok` when CP restarts and reconnects.
- **Agent/Helper down with CP up:** the Core instance unit/process must remain
  active with unchanged PID; starting Agent/Helper recovers health/tasks. Note
  that quota-checked authentication intentionally fails closed
  (`agent_accounting_unavailable`) when **both** CP and Agent local accounting
  are unavailable; existing connections are governed by authd's existing
  continue/deny policy.
- **Crash recovery:** killing `h2mp-server` with SIGKILL is recovered by
  systemd (`Restart=on-failure`); SQLite WAL recovery preserves sessions/data.
  Killing `h2mp-agent` restarts and heartbeats online; killing `h2mp-helper`
  cleans up stale socket and `doctor` passes. Restarting an instance unit and
  reconnecting with real Core succeeds.
- **Reboot persistence:** fixed units are enabled. Instance units are enabled
  when config apply starts them and disabled when explicitly stopped; WSL
  shutdown/relaunch evidence showed all fixed units, authd health, Agent online
  and the `e2e-node` Core instance active with a working real Core echo.

## Runtime directories and sockets

systemd `RuntimeDirectory=` creates `/run/h2mp`, `/run/h2mp-authd` and
`/run/h2mp-agent` with owned modes; helper/agent/server/authd create sockets
with mode `0660` after safe stale-socket/liveness checks. Never place plain
sockets in world-writable directories; do not manually delete sockets while the
owning service is running (stop the service first).

## Logs and diagnostics

- Structured JSON logs go to stderr/journal per unit with request IDs and
  component version; secrets/tokens/passwords/recovery keys are never logged.
- `h2mp-helper doctor` is the first local posture check; CLI `h2mp doctor`
  checks context/url/auth/health/server; API `/api/v1/system/health` reports
  dependency status.
- Log viewer/ring buffer and audit events are bounded/redacted (M9/M2).
- For support, collect journal excerpts and `doctor --json`; never paste
  `/var/lib/h2mp/master.key`, one-time credentials, recovery keys, subscription
  tokens, or decrypted config output.

## Planned maintenance

- Stop only affected services for short maintenance; never delete
  `/var/lib/h2mp` or `/etc/h2mp-authd` while diagnosing.
- Use `backup-and-recovery.md` for a verified encrypted backup before upgrades
  or host changes, and keep an offline master-key escrow.
- For host shutdown/power loss, systemd ordering stops fixed services cleanly;
  WAL and agent journal recover on next start.
