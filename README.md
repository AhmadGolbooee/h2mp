# H2MP — Hysteria 2 Management Platform

**Latest published release:** `1.0.0-m11.1` (Standalone / Mode A; tags `v1.0.0-m11` and
`v1.0.0-m11.1`). Repository: <https://github.com/AhmadGolbooee/h2mp> (**Public**, published by
the owner on 2026-12-22). Detailed standalone deployment guide:
[`docs/deployment/standalone-server.md`](docs/deployment/standalone-server.md).

**Development state on `master` (not yet released):** M12 (Centralized / Mode B: remote
Agents, per-Agent mTLS enrollment, PostgreSQL control-plane profile, multi-server
operations) is complete, and M13 (hardening, release validation and MCPR acceptance) is
implemented with verification still incomplete. The next candidate is **`1.0.0-m13`
(schema 12)**, signed only with disposable test keys so far. It is **`RELEASE NOT READY`**
until the owner-controlled and external gates listed in section 8 are closed.
Current status report: [`research/final-project-closure-report.md`](research/final-project-closure-report.md).

| Milestone | Status |
|---|---|
| M11 / M11.1 (Standalone, Mode A) | Published as `v1.0.0-m11.1` |
| M12 (Centralized, Mode B) | `M12 COMPLETE` |
| M13 (Hardening / MCPR) | `M13 IMPLEMENTED — VERIFICATION INCOMPLETE` |
| Release readiness | `RELEASE NOT READY` |

## 1. Overview

H2MP is a clean-room Go + Vue management platform for Linux servers — either a
single standalone host (Mode A) or a centralized control plane managing remote
Agent hosts (Mode B, on `master`) — running the pinned official
[Hysteria 2](https://github.com/apernet/hysteria)
Core (`v2.14.1`, commit `9e099131c474a699d2c310bab676d0d717c497f0`,
SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`,
size `25313440`). It provides:

- A hardened control plane (`h2mp-server`, non-root) with REST API, OpenAPI 3.1
  document, and embedded Vue 3 SPA administration panel.
- A local Agent (`h2mp-agent`, non-root) with a locked-down root Helper
  (`h2mp-helper`) for typed, fixed-path host operations.
- An authentication daemon (`h2mp-authd`, non-root) with local CA, signed
  offline auth snapshot, quota/reservation accounting, and Core auth callbacks.
- Managed Core instances (`h2mp-instance@<name>.service`, non-root `hysteria`)
  with config apply/rollback, certificate inventory and hot reload, ACME
  HTTP-01 and DNS-01 (Cloudflare adapter; both verified against mock CA/provider
  only), a scheduled certificate-renewal job, typed `inet h2mp` firewall
  rules/plan/observe/apply/rollback, port inventory/bind probes, and Hysteria 2
  port hopping.
- Centralized mode (Mode B) on `master`: remote Agents that connect outbound
  only over mTLS, a signed Agent-only installer, PostgreSQL 16.2 control-plane
  profile with least-privilege roles/TLS, remote node backup/restore/updates,
  and multi-server management.
- On `master`, additionally: an external webhook alert channel, step-up
  re-authentication for sensitive actions, controlled retention for audit and
  usage data, a master-key rotation command, and an HTTP→HTTPS redirect
  listener for the panel. See section 6.
- Client users, access profiles, subscriptions (URI/Clash/sing-box/JSON, local
  QR), accounting/quota, alerts, monitoring, scheduled jobs, audit trail,
  encrypted SQLite backups, isolated restore, offline restore-to-DB, upgrade,
  rollback, uninstall and posture doctor.
- Release engineering: deterministic/reproducible signed release bundle with
  pinned Core, hardened systemd units, SBOM/build info, Ed25519 manifest
  signature, and standalone server deployment wrappers.

### Deployment modes

- **Mode A — Standalone (published):** control plane, Agent, authd, Core
  instances and service data stay on one host (SQLite). Internal communication
  uses peer-credential-checked Unix sockets and loopback listeners.
- **Mode B — Centralized (on `master`, not yet released):** one control plane
  with PostgreSQL manages many servers. Each server runs an Agent that opens an
  outbound mTLS connection to the control plane; Agents have no inbound port.
  See [`docs/deployment/centralized-server.md`](docs/deployment/centralized-server.md).

### Architecture summary

Mode A (single host, published):

```
Admin browser/CLI ──(SSH tunnel / loopback HTTP)──> h2mp-server (non-root)
                                                   │  SQLite WAL, API, SPA
                    h2mp-agent (non-root) ─────────┤ Unix sockets
                    h2mp-authd (non-root) ─────────┤ Unix sockets / loopback HTTPS callback
                    h2mp-helper (root, fixed ops) ─┘
                                 │ fixed systemctl/nftables/path allowlist
                    h2mp-instance@<name>.service ──> pinned Hysteria 2 Core
```

Mode B adds remote servers behind the same control plane: one `h2mp-server`
with PostgreSQL, and each server's `h2mp-agent` opening an outbound mTLS
long-poll connection to it (Agents have no inbound port).

Only `h2mp-helper` runs as root with narrowly bounded capabilities; the panel,
database, Helper/Agent/Auth Daemon sockets are never exposed publicly.

## 2. Requirements

### Supported/tested platform (evidence-based)

| Platform | Status |
|---|---|
| Ubuntu 24.04 / 22.04, Debian 12, Rocky Linux 9 — amd64, systemd 249–257, under **WSL2** | **Tested** with the M13 candidate (signed install, upgrade, rollback, real Core/client E2E, reboot persistence, purge) |
| Ubuntu 24.04 amd64 real VPS | **Tested once** with published `1.0.0-m11.1` (`109.248.162.160`, see `research/vps-installation-report.md`) |
| Ubuntu 24.04 amd64 bare-metal/cloud VM, arm64, other distributions | **Not verified** (the installer fails closed on unsupported OS/arch) |

The published `scripts/install-server.sh` / `scripts/upgrade-server.sh` wrappers
still target only Ubuntu 24.04 amd64 and release `1.0.0-m11.1`. The wider
matrix above applies to the signed bundle's own `h2mp-helper install|upgrade`
on `master`. The Go installer additionally enforces at least **256 MiB** free
on the state filesystem. CPU/RAM sizing and sustained disk capacity have not
been benchmarked beyond a single-host envelope; choose resources appropriate
to your workload.

### Network requirements

- **Management panel:** defaults to loopback **`127.0.0.1:8080`** only. Access it
  through an SSH tunnel or an operator-approved same-host TLS design. On `master`
  the panel can be bound to a non-loopback address only with startup TLS
  (`--tls-cert` / `--tls-key`); an optional separate HTTP listener
  (`--http-redirect <addr>`) answers with a permanent redirect to HTTPS. Panel
  ACME automation is not implemented — use an uploaded/startup trusted
  certificate. Do not expose the panel publicly over plain HTTP.
- **Hysteria 2 Core instances:** UDP listen ports are configured per instance
  (for example a base UDP port and optional port-hopping range) and are separate
  from the administration listener. Open only the UDP port(s) you intentionally
  configure for Core traffic; H2MP firewall operations manage only the
  H2MP-owned `inet h2mp` table and never flush unrelated firewall rules.
- **Outbound HTTPS:** needed to download the GitHub Release (unless using a
  pre-downloaded `--archive`) and for operator-configured external CA/ACME
  services. Public ACME staging/production issuance is not verified. Agents in
  Mode B need outbound HTTPS to the control plane's mTLS endpoint only; no
  inbound port is opened on the server.
- Internal Helper, Agent, Auth Daemon and accounting sockets are Unix domain
  sockets/loopback only; never bind them publicly. In Mode B the control
  plane's Agent gateway (mTLS, for example `--agent-listen`) is the only
  server-facing endpoint; Agents make outbound connections to it and open no
  inbound port.

### GitHub Release download access

The repository and release are **Public** (the owner made the repository
public on 2026-12-22), so downloading the signed release from GitHub needs **no
credential**. If you deploy from a private fork/mirror or the visibility is
later changed back to private, use a least-privilege read-only fine-grained
GitHub token instead:

1. GitHub → Settings → Developer settings → Personal access tokens →
   Fine-grained tokens.
2. Repository access: only `AhmadGolbooee/h2mp`.
3. Repository permissions: **Contents: Read** (Metadata: Read is automatic).
   Do not grant write permissions.
4. Set a short expiry and revoke it when no longer needed.

Never use the developer/publication write token from `D:\.env` on a server.
The install/upgrade scripts accept the read-only token through hidden interactive
input or `H2MP_GITHUB_READ_TOKEN` in the process environment, write it to a
temporary mode-0600 curl config file only for the download, never put it in a
URL/argv/Git config/project file and remove the temporary material immediately.
The downloaded release is independently verified by Ed25519 signature and
SHA-256 hashes using the pinned public key embedded in the script.

## 3. Installation

### Prepare the server

On a fresh Ubuntu 24.04 amd64 server with systemd 255 and nftables 1.0.9:

```bash
# Confirm platform prerequisites (optional but recommended)
grep -E '^(ID|VERSION_ID)=' /etc/os-release
uname -m
systemctl --version | head -n1
/usr/sbin/nft --version
```

### Obtain the deployment wrapper

Clone the public repository with Git, or download `scripts/install-server.sh`
(and `scripts/lib/`) from the repository and copy it to the server. If you use a
private mirror, use your authenticated Git credential helper / GitHub CLI or a
signed-in browser session; never embed tokens in Git URLs.

```bash
gh auth login   # or use SSH/credential-helper authenticated access
git clone https://github.com/AhmadGolbooee/h2mp.git
cd h2mp
```

### Verify and install

```bash
# Optional: download, extract and verify only; does not modify the host
sudo bash scripts/install-server.sh --verify-only

# Full fresh install (public release download needs no token; if a private
# fork/mirror requires one, the script prompts with hidden input)
sudo bash scripts/install-server.sh --secret-output /root/h2mp-first-run-secret
```

- When prompted for the read-only release token, input is hidden. For
  non-interactive operation, provide it through the process environment
  without shell history leakage:

  ```bash
  read -rsp 'Read-only GitHub release token: ' H2MP_GITHUB_READ_TOKEN; echo
  export H2MP_GITHUB_READ_TOKEN
  sudo --preserve-env=H2MP_GITHUB_READ_TOKEN bash scripts/install-server.sh
  unset H2MP_GITHUB_READ_TOKEN
  ```

- To install from an already downloaded signed archive (for example after
  manual verified download):

  ```bash
  sudo bash scripts/install-server.sh --archive /path/to/h2mp-1.0.0-m11.1-linux-amd64.tar.gz
  ```

The script detects OS/architecture/systemd/nftables/dependencies/disk space,
downloads the approved `v1.0.0-m11.1` release asset (or uses `--archive`), verifies
the Ed25519 manifest signature with the pinned public key, verifies every
artifact hash/size/mode, Core pin, version and embedded SPA/build metadata, then
runs the approved signed-bundle `h2mp-helper install` lifecycle. It never uses
`curl ... | bash`, never reimplements installation internals, never installs a
default password and never prints the one-time Owner credential to logs or
terminal output.

### First-run initialization and verification

The installer bootstraps the Owner account and writes the one-time credential
to `/root/h2mp-first-run-secret` (mode `0600`) unless `--secret-output` was
given. It never prints the secret. Log in and change the password immediately:

```bash
# Run CLI as your ordinary admin user (not root). Use the SSH tunnel or local host.
# Read the one-time secret from root's file through stdin; it is not put in argv.
sudo cat /root/h2mp-first-run-secret | h2mp auth login \
  --url http://127.0.0.1:8080 --username owner --password-stdin

read -rsp 'Current one-time password: ' CURRENT_PW; echo
read -rsp 'New strong Owner password: ' NEW_PW; echo
printf '%s\n%s\n' "$CURRENT_PW" "$NEW_PW" | h2mp auth change-password \
  --current-stdin --new-stdin
unset CURRENT_PW NEW_PW

sudo rm -f /root/h2mp-first-run-secret
```

Verify service health and posture:

```bash
sudo bash scripts/doctor-server.sh
sudo /usr/local/lib/h2mp/h2mp-helper doctor --json
h2mp --output json status
systemctl is-active h2mp-authd h2mp-server h2mp-helper h2mp-agent
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
```

`h2mp-helper doctor` must report all checks ok; authenticated health reports
`dependencies.database=ok`, `authd=ok`, `local_agent=online` after the Agent
heartbeat.

## 4. Accessing the Panel

The default administration listener is **`127.0.0.1:8080`** on the server
(confirm the actual configured listener before assuming a port):

```bash
sudo systemctl cat h2mp-server.service | grep -- '--listen'
```

From your administrator computer, create an SSH port-forward and browse to the
forwarded local address:

```bash
# local port 18080 -> server loopback panel 127.0.0.1:8080
ssh -L 18080:127.0.0.1:8080 <admin-user>@<server-address>
```

Then open `http://localhost:18080` in your browser. If your server's panel
listener was changed through an approved configuration, substitute the actual
listener port in the `-L` destination.

For a direct non-loopback TLS listener on `master`, supply a trusted
certificate and optionally an HTTP redirect listener:

```bash
h2mp-server serve --listen 0.0.0.0:8443 \
  --tls-cert /etc/h2mp/panel/fullchain.pem --tls-key /etc/h2mp/panel/key.pem \
  --http-redirect 0.0.0.0:80
```

`--http-redirect` requires TLS and must use a different address; it only
answers `308` redirects to HTTPS and never accepts credentials over HTTP.
Panel ACME automation is not implemented — use an uploaded/startup trusted
certificate. Public ACME staging is NOT VERIFIED.

Hysteria UDP service ports are documented/configured separately per instance
and must never be confused with the administration listener. The database,
Helper, Agent, Auth Daemon sockets and accounting IPC are internal only.

## 5. CLI Quick Reference

All non-deferred commands are implemented in `h2mp`; secrets are accepted via
environment, file descriptor, stdin or hidden TTY prompt, never as literal
arguments.

```bash
h2mp version [--json]
h2mp help
h2mp --help

# Authentication / context
h2mp auth login --url https://panel.example --username owner --password-env VAR
h2mp auth logout
h2mp auth me
h2mp auth change-password --current-env OLD_VAR --new-env NEW_VAR
h2mp auth step-up --password-env CUR_VAR [--code-env OTP_VAR]   # sensitive restore/update re-auth

# Status and diagnostics
h2mp status
h2mp doctor
h2mp server list
h2mp server show --id <server-id>
h2mp server health --id <server-id>
h2mp server agent --id <server-id>

# Client users, profiles, subscriptions
h2mp user list
h2mp user create --username alice --display-name Alice --profile-id <profile-id> --secret-fd 3 3>/secure/alice.secret
h2mp user show --id <user-id>
h2mp user update --id <user-id> --version <n> --display-name "Alice B"
h2mp user enable --id <user-id>
h2mp user disable --id <user-id>
h2mp user kick --id <user-id>
h2mp user delete --id <user-id> --yes
h2mp profile list
h2mp profile create --name "Default" --template-file profile.json --formats uri,clash,singbox,json --instance-ids <instance-id> --default
h2mp subscription list
h2mp subscription create --user-id <user-id> --secret-fd 3 3>/secure/sub.token
h2mp subscription rotate --id <subscription-id> --secret-fd 3 3>/secure/sub.token
h2mp subscription render --id <subscription-id> --format uri|clash|singbox|json [--qr png|svg]
h2mp subscription delete --id <subscription-id> --yes

# Core instances and configuration
h2mp instance list
h2mp instance create --name edge --config-file instance.yaml
h2mp instance show --id <instance-id>
h2mp instance start --id <instance-id> --wait
h2mp instance stop --id <instance-id> --wait
h2mp instance restart --id <instance-id> --wait
h2mp instance status --id <instance-id>
h2mp config show --instance <instance-id>
h2mp config validate --instance <instance-id> --file instance.yaml --against active
h2mp config diff --instance <instance-id> --file instance.yaml --against active
h2mp config apply --instance <instance-id> --generation <n> --yes --wait
h2mp config rollback --instance <instance-id> --generation <n> --yes --wait
h2mp instance delete --id <instance-id> --yes

# Operations, audit, API keys
h2mp operation list [--status ... --type ... --target-id ...]
h2mp operation show --id <operation-id>
h2mp operation cancel --id <operation-id> --yes
h2mp audit list [--action ... --outcome ... --from ... --to ...]
h2mp apikey list
h2mp apikey create --name automation --scopes server:read --secret-fd 3 3>/secure/api.key

# Backup / restore / release operations
h2mp backup list|show|create|verify|preview|restore|delete|restore-history
h2mp restore --backup /path/file.h2mpbak --db /var/lib/h2mp/h2mp.db --master-key /var/lib/h2mp/master.key
h2mp update verify --bundle /path/to/bundle --public-key /path/to/public.key
h2mp update status
h2mp update apply   # reports that privileged upgrades use h2mp-helper upgrade
```

Deferred CLI placeholders that intentionally do not fake functionality:
`cert`, `firewall`, `job`, `notify`, `server add`. They are managed through
the API/UI or planned future work. Operations that change sensitive state
(backup restore, remote restore, update bundle/plan actions) require a recent
`h2mp auth step-up` grant. Full command details:
[`implementation/docs/cli.md`](implementation/docs/cli.md).

## 6. Operations

```bash
# Service status, start, stop, restart
sudo systemctl status h2mp-authd h2mp-server h2mp-helper h2mp-agent
sudo systemctl start h2mp-authd h2mp-server h2mp-helper h2mp-agent
sudo systemctl stop h2mp-agent h2mp-helper h2mp-server h2mp-authd
sudo systemctl restart h2mp-server

# Logs (structured JSON, secret-redacted)
journalctl -u h2mp-server -u h2mp-agent -u h2mp-helper -u h2mp-authd -n 100 --no-pager

# Health / posture
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
h2mp --output json status
sudo bash scripts/doctor-server.sh
sudo /usr/local/lib/h2mp/h2mp-helper doctor --json

# Encrypted manual backup (ordinary authenticated CLI user; key never in argv)
h2mp auth step-up --password-env CUR_VAR    # required before restore, not before create
h2mp --output json backup create --recovery-key-env H2MP_RECOVERY_KEY
h2mp --output json backup verify --id <backup-id> --recovery-key-env H2MP_RECOVERY_KEY
h2mp --output json backup preview --id <backup-id> --recovery-key-env H2MP_RECOVERY_KEY
h2mp --output json backup restore --id <backup-id> \
  --recovery-key-env H2MP_RECOVERY_KEY --confirm "RESTORE <backup-id>"
# Or hidden-prompt wrapper:
bash scripts/backup-server.sh --verify

# Offline restore-to-DB (break-glass; services must be stopped)
sudo systemctl stop h2mp-instance@<name>.service 2>/dev/null || true
sudo systemctl stop h2mp-agent h2mp-helper h2mp-server h2mp-authd
sudo h2mp --yes --output json restore \
  --backup /var/lib/h2mp/backups/<id>.h2mpbak \
  --db /var/lib/h2mp/h2mp.db --master-key /var/lib/h2mp/master.key \
  --recovery-key-env H2MP_RECOVERY_KEY

# Upgrade (verifies signature/assets/Core; creates encrypted pre-upgrade backup)
sudo bash scripts/upgrade-server.sh
# Or with a pre-downloaded signed archive:
sudo bash scripts/upgrade-server.sh --archive /path/to/h2mp-1.0.0-m11.1-linux-amd64.tar.gz

# Explicit break-glass rollback (uses pre-upgrade backup + snapshot; requires confirm)
sudo bash scripts/upgrade-server.sh --rollback \
  --backup /var/lib/h2mp/backups/pre-upgrade-<oldver>-<UTC>.h2mpbak \
  --snapshot-dir /var/lib/h2mp/upgrade-snapshots/pre-<UTC> --confirm

# Uninstall (approved h2mp-helper lifecycle; default preserves config/data/keys/certs/backups)
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --json
# Explicit purge only after backing up master key/archives:
sudo /usr/local/lib/h2mp/h2mp-helper uninstall \
  --purge-config --purge-data --remove-users --confirm-purge --json
```

### Centralized mode (Mode B) and M13 additions on `master`

These are implemented on `master` (schema 12) and are not part of the published
`1.0.0-m11.1` release.

- **PostgreSQL control plane:** `h2mp-server serve --db-driver postgres
  --postgres-dsn-file <0600-file>`, least-privilege runtime/migration roles in
  `implementation/internal/store/postgres/roles.sql`, TLS/SCRAM profile and
  logical backup/PITR via `scripts/pg-backup.sh`.
- **Remote Agents:** signed Agent-only bundle (`H2MP_RELEASE_CHANNEL=agent`),
  one-time enrollment token, outbound mTLS long-poll with rotation/revocation,
  no inbound Agent port. See [`docs/deployment/centralized-server.md`](docs/deployment/centralized-server.md)
  and [`implementation/docs/centralized-agent.md`](implementation/docs/centralized-agent.md).
- **External alert channel:** `POST /api/v1/notification-channels` (webhook,
  encrypted write-only HMAC secret, SSRF/DNS-rebinding/redirect guards,
  retry/backoff/dead-letter, test-send, delivery history). Email and the full
  notification catalogue remain backlog.
- **Step-up re-authentication:** `POST /api/v1/auth/step-up` (current password,
  plus TOTP when enabled; default 5-minute session-bound grant) is required for
  restore/update routes; the CLI command is `h2mp auth step-up`.
- **Retention:** the scheduled retention job now prunes audit/security events
  (with chain-verification tombstones), raw usage and usage rollups (preserving
  quota totals via day rollups), metrics, alerts and expired backups.
- **Master-key rotation:** `h2mp-server rotate-key --db /var/lib/h2mp/h2mp.db
  --master-key /var/lib/h2mp/master.key --new-master-key <offline-new.key>
  [--dry-run]` (or `--db-driver postgres --postgres-dsn-file <0600-file>`)
  re-wraps all envelope-encrypted DB values, swaps the key file atomically and
  keeps `<old-path>.previous` escrow. Keys are passed as file paths, never as
  key material in argv. See
  [`implementation/docs/key-custody-and-dr.md`](implementation/docs/key-custody-and-dr.md).
- **Certificates:** scheduled `cert_renew` job, ACME HTTP-01 and DNS-01
  (Cloudflare adapter, encrypted credentials via `/api/v1/dns-providers`);
  both ACME flows are mock-CA/provider verified only.

Detailed runbooks: [`implementation/docs/service-lifecycle.md`](implementation/docs/service-lifecycle.md),
[`upgrade-and-rollback.md`](implementation/docs/upgrade-and-rollback.md),
[`backup-and-recovery.md`](implementation/docs/backup-and-recovery.md).

## 7. Troubleshooting

- **Signature/verification errors** (`VERIFY_FAILED`, `invalid manifest
  signature`, hash/mode/size/Core mismatch): use the approved release asset for `v1.0.0-m11.1`; do not trust
  `public.key` from the bundle implicitly.
  Verify with `sudo bash scripts/install-server.sh --verify-only --archive ...`.
- **Unsupported platform/architecture/distribution/systemd/nftables**:
  installers fail closed with the detected values. The M13 bundle helper on
  `master` accepts Ubuntu 22.04/24.04, Debian 12+ and RHEL-family 9 on amd64
  with systemd 249–257 (verified on four distros under WSL2). The published
  `scripts/install-server.sh` wrapper is still restricted to Ubuntu 24.04.
- **Release download 401/403/404**: the release must be non-draft with tag
  `v1.0.0-m11.1`; for a private fork/mirror the read-only token is missing,
  expired, or lacks `Contents: Read` for the target repository. Never substitute
  a write token. Public downloads need no token.
- **Service startup failure**: `sudo systemctl status <unit>` and
  `journalctl -u <unit> -n 100 --no-pager`; run `h2mp-helper doctor --json`.
- **Database migration failure**: stop services; inspect journal; do not edit
  the migration ledger or schema manually. Restore the verified pre-upgrade or
  manual encrypted backup, preserving the original master key.
- **Socket/permission errors**: `doctor` checks `0660` Unix sockets and fixed
  ownership/modes; do not chmod `/run/h2mp*` or `/var/lib/h2mp*` manually.
  Service users `h2mp`, `h2mp-agent`, `h2mp-authd`, `hysteria` must stay
  non-root.
- **Port conflict** (`127.0.0.1:8080` unavailable): stop the conflicting process
  or use an approved TLS design; do not expose the panel without TLS.
- **Core failure**: check `systemctl status h2mp-instance@<name>`, generated
  `/etc/h2mp/instances/<name>/config.yaml`, pinned Core integrity in `doctor`,
  and re-apply configuration if needed.
- **Certificate problems**: verify certificate/key match and SAN compatibility
  through the API/UI; ACME HTTP-01 and DNS-01 (Cloudflare adapter) are verified
  against mock CA/provider only. Public ACME staging and a real DNS provider
  zone are NOT VERIFIED; panel ACME automation is not implemented. Use an
  uploaded/startup trusted certificate (plus optional `--http-redirect`).
- **Firewall problems**: H2MP manages only `inet h2mp` via typed Helper
  operations; inspect the API firewall plan/observe/apply/rollback, never run
  raw nftables flushes or modify unrelated tables.
- **Hopping problems**: ensure one active profile per instance, base port
  excluded, interval/range valid, and Core/firewall apply succeeded; official
  Core hopping E2E evidence is under WSL2 namespaces.
- **Backup/restore errors**: `wrong key or tampered archive` means the recovery
  key is wrong or the archive was altered; services must be stopped for offline
  restore; original master key must be in place to decrypt stored secrets.
  Full-node SQLite DR requires separate master-key custody and instance/authd
  re-materialization. PostgreSQL 16.2 logical backup/restore/PITR is supported
  via `scripts/pg-backup.sh` with external PostgreSQL client tools.

More: [`implementation/docs/troubleshooting.md`](implementation/docs/troubleshooting.md).

## 8. Known Limitations

- **Platform matrix:** executable verification covers Ubuntu 24.04/22.04,
  Debian 12 and Rocky Linux 9 on **amd64 under WSL2** (systemd 249–252/255).
  Physical/bare-metal hosts, independent-hypervisor VMs, arm64/aarch64 and
  other distributions remain **NOT VERIFIED**; the installer rejects
  unsupported OS/arch. Published `1.0.0-m11.1` was also verified once on a real
  Ubuntu 24.04 amd64 VPS (`109.248.162.160`, see
  `research/vps-installation-report.md`).
- **Release readiness:** the M13 candidate is signed only with disposable test
  keys. The **production signing-key ceremony is not executed**, and **no
  independent third-party penetration test has been performed** (G-D06, G-D10).
  Owner MCPR, documentation and accepted-risk sign-offs are pending
  (G-D02, G-D09, G-D12). Status: `M13 IMPLEMENTED — VERIFICATION INCOMPLETE`,
  `RELEASE NOT READY`.
- **ACME/TLS:** HTTP-01 and DNS-01 (Cloudflare adapter) are implemented and
  verified against a mock CA/provider only. **Public ACME staging/production
  issuance and a real DNS provider zone are NOT VERIFIED.** Panel TLS uses an
  uploaded/startup certificate plus optional `--http-redirect`; panel ACME
  automation is not implemented. Default panel is loopback HTTP
  `127.0.0.1:8080`.
- **Performance/scale:** benchmarks cover a sequential single-client envelope
  on one host; owner-approved capacity targets, external proxy load, saturation
  and long soak are **NOT VERIFIED** (G-D05). Mode B uses one active control
  plane; no active-active HA.
- **Independent VM-level Mode B E2E:** current-HEAD multi-node Agent/control-plane
  evaluation ran on WSL2 systemd with isolated network namespaces/processes and
  PostgreSQL 16.2, not on separate hypervisor VMs. **Independent-VM-level
  verification is NOT VERIFIED** (no QEMU/VirtualBox/VMware/Hyper-V management
  environment available).
- **M11.1 / history:** the full M11.1 artifact harness was re-run against the
  official `1.0.0-m11.1` bundle; historical pre-M11 artifacts were not
  re-tested. The wider M13 distro matrix applies to the signed bundle helper on
  `master`, not to the published `scripts/install-server.sh` wrapper (still
  pinned to Ubuntu 24.04 / `1.0.0-m11.1`).
- **External notifications:** the minimal SSRF-hardened webhook channel exists
  on `master`; email, Telegram and the full notification catalogue remain
  backlog.
- **CLI parity/SDK:** generated SDKs and CLI parity for `cert`, `firewall`,
  `job`, `notify` (F-14) are deferred. Remote Agent metrics / multi-server
  metric aggregation (F-04) is deferred.
- **Disaster recovery:** SQLite clean-host restore and PostgreSQL 16.2
  encrypted logical backup/restore/PITR are documented and verified on
  disposable clusters; external PostgreSQL client tools are an operator
  prerequisite. Manual backups require the original recovery key, and stored DB
  secrets require the original master key or rotation escrow.

## 9. Release Signature and Verification Material

- **Release:** `v1.0.0-m11.1`, an M11 patch release on top of the
  identity-migrated `v1.0.0-m11` source history; exact source commit is recorded
  in `manifest.json` and `docs/BUILD-INFO.txt`. This is the only published
  release; the `1.0.0-m13` candidate on `master` uses disposable test signing
  keys until the owner-controlled production ceremony is performed.
- **Public signing key (Ed25519 raw hex):**
  `b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`
- **Public-key fingerprint:**
  `SHA256:ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206`
  (SHA-256 of the 32-byte raw public key);
  `public.key` file SHA-256
  `80f8ab8dc54a9857e35e8b2f7cad25dd2d5c06d591c8210e479068662083df51`.
- Verify a bundle independently:

  ```bash
  python3 scripts/lib/verify-release.py \
    --bundle /path/to/h2mp-1.0.0-m11.1-linux-amd64 \
    --public-key-hex b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3 \
    --expected-version 1.0.0-m11.1
  ```

  The same verification runs inside `scripts/install-server.sh` /
  `scripts/upgrade-server.sh` before executing the bundle; the Go
  `h2mp-helper install|upgrade` and `h2mp update verify` repeat full
  verification before any host mutation.

- Documentation index:
  - [`docs/deployment/standalone-server.md`](docs/deployment/standalone-server.md)
  - [`docs/deployment/centralized-server.md`](docs/deployment/centralized-server.md)
  - [`implementation/docs/m13-hardening-implementation.md`](implementation/docs/m13-hardening-implementation.md)
  - [`implementation/docs/centralized-agent.md`](implementation/docs/centralized-agent.md)
  - [`implementation/docs/known-limitations.md`](implementation/docs/known-limitations.md)
  - [`implementation/docs/security-runbook.md`](implementation/docs/security-runbook.md)
  - [`implementation/docs/key-custody-and-dr.md`](implementation/docs/key-custody-and-dr.md)
  - [`implementation/docs/storage-and-retention.md`](implementation/docs/storage-and-retention.md)
  - [`implementation/docs/release-notes-m13.md`](implementation/docs/release-notes-m13.md)
  - [`implementation/docs/release-ceremony.md`](implementation/docs/release-ceremony.md)
  - [`research/final-project-closure-report.md`](research/final-project-closure-report.md)
  - [`implementation/docs/platform-support.md`](implementation/docs/platform-support.md)
  - [`implementation/docs/standalone-installation.md`](implementation/docs/standalone-installation.md)
  - [`implementation/docs/first-run-setup.md`](implementation/docs/first-run-setup.md)
  - [`implementation/docs/standalone-configuration.md`](implementation/docs/standalone-configuration.md)
  - [`implementation/docs/service-lifecycle.md`](implementation/docs/service-lifecycle.md)
  - [`implementation/docs/upgrade-and-rollback.md`](implementation/docs/upgrade-and-rollback.md)
  - [`implementation/docs/backup-and-recovery.md`](implementation/docs/backup-and-recovery.md)
  - [`implementation/docs/release-artifacts.md`](implementation/docs/release-artifacts.md)
  - [`implementation/docs/troubleshooting.md`](implementation/docs/troubleshooting.md)
  - [`implementation/docs/release-notes-m11.md`](implementation/docs/release-notes-m11.md)
  - [`implementation/docs/provenance-and-dependencies.md`](implementation/docs/provenance-and-dependencies.md)
  - `research/github-publication-preflight.md`, `research/github-secret-scan-report.md`,
    `research/github-publication-report.md`, `research/server-deployment-test-report.md`,
    `research/publication-evidence/README.md`.
