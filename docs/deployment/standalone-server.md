# H2MP Standalone Server Deployment Guide (historical M11.1 wrapper)

> **Historical documentation for published release `1.0.0-m11.1` only.**
> The current local release candidate is **`1.0.0-m13.2`** (Linux amd64,
> schema 12). Do **not** use the legacy `scripts/install-server.sh` /
> `upgrade-server.sh` wrappers (pinned to `1.0.0-m11.1`) for the current
> candidate. Use the bundle's `h2mp-wizard` / `h2mp-helper` commands documented
> in the root [`README.md`](../../README.md) and
> [`implementation/docs/standalone-installation.md`](../../implementation/docs/standalone-installation.md).
> In particular, the current candidate supports Ubuntu 22.04/24.04, Debian 12+
> and RHEL-family 9 on amd64, requires `nftables` installed before install,
> includes `h2mp-wizard` in the signed bundles, supports four installation
> profiles, and can automatically issue the panel certificate via Cloudflare
> DNS-01 (Let's Encrypt staging verified; production NOT VERIFIED).

Release: **1.0.0-m11.1 (Mode A standalone)** — GitHub repository
`AhmadGolbooee/h2mp` (Public; owner made the repository public on 2026-12-22), release tag `v1.0.0-m11.1`.
This patch release fixes the Agent helper connection handling after the
helper's 15-second idle socket timeout (the next RPC now opens a fresh
connection instead of writing to a closed socket).

This historical guide records the M11.1 signed standalone release deployment
using the legacy wrapper scripts.

## 1. Platform and behavior matrix

| Target | Status | Installer behavior |
|---|---|---|
| Ubuntu 24.04 LTS amd64, WSL2, systemd 255, nftables 1.0.9 | **Tested/supported** (M11 executable evidence) | Allowed |
| Ubuntu 24.04 amd64 bare-metal/VPS with systemd 255 + nftables 1.0.9 | **Tested on one real VPS** (`109.248.162.160`, release `1.0.0-m11.1`; see `research/vps-installation-report.md`) | Checks pass; broader bare-metal matrix not claimed |
| Debian/RHEL/Ubuntu other releases, arm64/x86 differences, other systemd/nftables/service managers | **Unsupported** | Rejected fail-closed before mutation |

The scripts also require host utilities `curl`, `python3`, `openssl` (OpenSSL 3
Ed25519), `tar`, `sha256sum`, `systemctl`, shadow `useradd/userdel/groupdel`,
`df`, `stat`, `find`, `seq`, and standard coreutils. The Go installer enforces
at least 256 MiB free on the state filesystem; CPU/RAM/disk sizing beyond that
depends on workload and backups and was not benchmarked.

## 2. Security model

- Non-root services: `h2mp-server`, `h2mp-agent`, `h2mp-authd`, and `hysteria`
  Core instances. `h2mp-helper` is the only root service and accepts only typed
  fixed-path operations (no shell/raw commands/arbitrary units).
- Single master key: `/var/lib/h2mp/master.key` (`h2mp:h2mp 0600`, 32 bytes),
  never overwritten, printed, committed or included in backups.
- First-run Owner credential is delivered only to a root-only `0600` file via
  helper `--secret-fd`; there are no default passwords and nothing secret is
  printed by scripts/logs.
- Panel listener is loopback HTTP `127.0.0.1:8080`; access via SSH forwarding.
  Public panel HTTP is forbidden. Panel TLS runtime/ACME is deferred; public
  ACME staging is NOT VERIFIED; DNS-01 is BLOCKED.
- H2MP firewall operations manage only the H2MP-owned `inet h2mp` table and
  never flush or alter unrelated tables. Hysteria UDP data ports are separate
  from the administration listener.
- Deployment scripts verify the release's Ed25519 signature with a pinned
  public key and verify every artifact hash/size/mode, Core identity, version,
  SHA256SUMS, BUILD-INFO and SBOM **before** extracting/executing the bundle's
  `h2mp-helper`. The Go helper repeats full verification before mutating host
  files or services.

## 3. GitHub release access

The repository and release are **Public** (owner-published on 2026-12-22), so
the normal release download needs **no credential**. If you use a private
fork/mirror or visibility later becomes private, create a least-privilege
read-only fine-grained GitHub token on your administrator account:

1. GitHub → Settings → Developer settings → Personal access tokens →
   Fine-grained tokens.
2. Repository access: only `AhmadGolbooee/h2mp`.
3. Permissions: **Contents: Read** (Metadata: Read automatic). No write scopes.
4. Short expiration; revoke when done.

Do not reuse the publication/developer write token from `D:\.env` on a server.
For a private mirror, the scripts accept the read-only token via hidden prompt
(default) or the process environment variable `H2MP_GITHUB_READ_TOKEN`:

```bash
read -rsp 'Read-only GitHub release token: ' H2MP_GITHUB_READ_TOKEN; echo
export H2MP_GITHUB_READ_TOKEN
sudo --preserve-env=H2MP_GITHUB_READ_TOKEN bash scripts/install-server.sh
unset H2MP_GITHUB_READ_TOKEN
```

The script writes the token only into a transient mode-0600 curl config file
inside its root-only temp directory, never into argv/URLs/git config/logs, and
removes it immediately after downloading. The signed manifest is verified
independently of GitHub transport security. An offline path is available with
`--archive /path/to/h2mp-1.0.0-m11.1-linux-amd64.tar.gz` (still verified).

Clone the public repository or download the `scripts/` files; for a private
mirror use GitHub CLI/SSH or the signed-in repository page; do not put tokens
into clone URLs.

## 4. Quick installation

On Ubuntu 24.04 amd64 with systemd 255/nftables 1.0.9, as root:

```bash
cd h2mp
# 1. Optional verification-only run (no host mutation; non-root allowed)
sudo bash scripts/install-server.sh --verify-only
# 2. Fresh install (public release: no token prompt; private mirror prompts hidden)
sudo bash scripts/install-server.sh --secret-output /root/h2mp-first-run-secret
# 3. Verify
sudo bash scripts/doctor-server.sh
```

What the installer does:

1. Checks OS/version, architecture, running systemd 255, nftables 1.0.9,
   required tools, root privileges (except `--verify-only`), and free disk space.
2. Downloads only the approved `h2mp-1.0.0-m11.1-linux-amd64.tar.gz` release asset
   (or uses `--archive`) into a root-owned `0700` temp directory.
3. Validates tar entries (no traversal/links/devices/unexpected top-level path),
   extracts, and verifies Ed25519 signature over `manifest.json` with the pinned
   public key; verifies all artifact hashes/sizes/modes and exact file set,
   SHA256SUMS, Core v2.14.1 pin, version `1.0.0-m11.1`, platform `linux/amd64`,
   `dirty=false` BUILD-INFO and matching SBOM.
4. Calls the approved bundle `bin/h2mp-helper install --bundle ... --public-key
   ... --secret-fd 3 --json` (no duplicated install logic; first-run secret
   delivered to a `0600` temporary file then installed to
   `--secret-output` without printing it).
5. Validates the JSON result (version/schema 9/Core hash/services), checks
   `/healthz` and `/readyz`, checks all four fixed units are active, verifies
   the server unit uses loopback `--listen 127.0.0.1:8080`, checks required Unix
   sockets are mode `0660`, and runs `h2mp-helper doctor --json`.
6. Leaves the host installed and reports next steps, including the SSH tunnel
   command. Repeated runs on an initialised host preserve data/master key/
   credentials (no secret reset); output files are not overwritten silently.

### First-run login

The one-time Owner credential is in `/root/h2mp-first-run-secret` (or the
`--secret-output` path), root-only `0600`, never printed. As an ordinary admin
user on the server (or via SSH-forwarded API):

```bash
sudo cat /root/h2mp-first-run-secret | h2mp auth login \
  --url http://127.0.0.1:8080 --username owner --password-stdin
read -rsp 'Current one-time password: ' CURRENT_PW; echo
read -rsp 'New strong Owner password: ' NEW_PW; echo
printf '%s\n%s\n' "$CURRENT_PW" "$NEW_PW" | h2mp auth change-password \
  --current-stdin --new-stdin
unset CURRENT_PW NEW_PW
sudo rm -f /root/h2mp-first-run-secret
```

Delete the one-time secret file after changing the password. Use `--output
json status`/`doctor` and `scripts/doctor-server.sh` to verify.

## 5. Accessing the administration panel securely

Default panel listener: `127.0.0.1:8080` (verify `/etc/systemd/system/h2mp-server.service`
if changed through an approved design). From your workstation:

```bash
ssh -L 18080:127.0.0.1:8080 <admin-user>@<server>
# browse http://localhost:18080
```

Do not expose the panel directly on a public interface. Public panel TLS/ACME
runtime is deferred; an operator-managed same-host TLS reverse proxy or
approved TLS flags/drop-in may be used separately, but this task does not add
or claim an unapproved public reverse-proxy architecture. Hysteria UDP data
ports (configured per instance) are independent of the panel listener.

## 6. Upgrades and rollback

```bash
# Normal upgrade using verified release 1.0.0-m11.1 (or --archive local tar.gz)
sudo bash scripts/upgrade-server.sh

# Explicit break-glass rollback to a pre-upgrade encrypted backup + snapshot
sudo bash scripts/upgrade-server.sh --rollback \
  --backup /var/lib/h2mp/backups/pre-upgrade-<oldver>-<UTC>.h2mpbak \
  --snapshot-dir /var/lib/h2mp/upgrade-snapshots/pre-<UTC> --confirm
```

The upgrade wrapper verifies the signed bundle first, then reuses
`h2mp-helper upgrade` (pre-upgrade encrypted master-derived backup,
binary/unit/metadata snapshot, safe stop order, forward-only migrations, atomic
swap, health/instance verification, automatic rollback on failure). It reports
the backup path and new snapshot directory when created. Explicit rollback is
recovery, not a fake downgrade; it requires `--confirm`, the installed master
key and the exact pre-upgrade paths. Migrations are forward-only; historical
`0001`–`0009` are never modified.

## 7. Backups and restore

- Manual encrypted backup with hidden recovery-key prompt, file descriptor or
  env variable via the existing CLI:

  ```bash
  # hidden prompt; key is never in argv or logs
  bash scripts/backup-server.sh --verify
  # or existing M11 CLI:
  h2mp --output json backup create --recovery-key-env H2MP_RECOVERY_KEY
  h2mp --output json backup verify --id <id> --recovery-key-env H2MP_RECOVERY_KEY
  ```

- Keep the recovery key and `/var/lib/h2mp/master.key` custody separate from
  the encrypted `.h2mpbak` archive. `preview`/`verify`/isolated `restore` never
  overwrite the live DB.
- Offline restore-to-DB requires stopping fixed services (and instance units)
  and using the approved `h2mp --yes restore --backup ... --db ... --master-key
  ...`; see `implementation/docs/backup-and-recovery.md`. On a clean host,
  restore also requires reinstalling the signed release, restoring the escrowed
  original master key, re-bootstrapping Agent identity from the restored DB, and
  re-applying instance configuration to re-materialize `/etc/h2mp/instances` and
  authd CA/listeners. Full-node/PostgreSQL DR is not implemented/claimed.

## 8. Doctor and troubleshooting

```bash
sudo bash scripts/doctor-server.sh
sudo bash scripts/doctor-server.sh --json
sudo /usr/local/lib/h2mp/h2mp-helper doctor
h2mp doctor
```

`doctor-server.sh` runs the approved helper posture doctor, checks fixed units
active and loopback `/healthz`/`/readyz`, and exits non-zero on failures without
printing secrets. Common issues and fixes are in
`implementation/docs/troubleshooting.md` and README section 7 (signature/auth
errors, unsupported platform, private-mirror download permissions, unit failures,
migrations, sockets/permissions, port conflict, Core/certificate/firewall/
hopping/backup issues).

## 9. Uninstall

Use the approved `h2mp-helper uninstall` lifecycle directly (no redundant
wrapper). Default removes application/units/binaries/runtime and only the H2MP
`inet h2mp` table; preserves config/data/master key/certs/backups/users. Any
destructive purge flag requires `--confirm-purge`; back up the master key and
archives first.

```bash
sudo /usr/local/lib/h2mp/h2mp-helper uninstall --json
# explicit destructive purge only after verified backups:
sudo /usr/local/lib/h2mp/h2mp-helper uninstall \
  --purge-config --purge-data --remove-users --confirm-purge --json
```

## 10. Release verification and signing identity

- Release tag: `v1.0.0-m11.1`; M11 patch built on the rewritten publication
  history (exact commit in `manifest.json`/`docs/BUILD-INFO.txt`).
- Trusted Ed25519 public key (raw hex):
  `b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`.
- Fingerprint: `SHA256:ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206`
  (SHA-256 of raw 32-byte public key); `public.key` file SHA-256
  `80f8ab8dc54a9857e35e8b2f7cad25dd2d5c06d591c8210e479068662083df51`.
- Manual verification without installing:

  ```bash
  python3 scripts/lib/verify-release.py \
    --bundle /path/to/h2mp-1.0.0-m11.1-linux-amd64 \
    --public-key-hex b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3 \
    --expected-version 1.0.0-m11.1
  # or via Go tooling/CLI after extraction:
  h2mp update verify --bundle /path/to/bundle --public-key /path/to/trusted.pub
  ```

- This is the existing M11 Ed25519 test signing identity, not a production
  HSM/offline ceremony key (G-D10/M13 remains open). The private key stays
  outside the repository/release assets; only the public key, manifest,
  signature, checksums, SBOM, build info and release notes are published.

## 11. Limitations and verification status

- Platform evidence covers **Ubuntu 24.04 amd64 under WSL2** and one real
  Ubuntu 24.04 amd64 VPS (`109.248.162.160`, release `1.0.0-m11.1`, see
  `research/vps-installation-report.md`); broader bare-metal hardware remains
  not independently verified.
- `go test -race ./...` **NOT VERIFIED** (no GCC/CGO in project environment).
- Public ACME staging/production issuance **NOT VERIFIED**; DNS-01 **BLOCKED**
  (G-B16/OQ-19); panel TLS runtime/ACME **DEFERRED**.
- Full-node/PostgreSQL disaster recovery **NOT IMPLEMENTED/CLAIMED**; local
  SQLite restore + clean-host re-materialization only.
- M12 remote management and M13 final hardening **NOT IMPLEMENTED/UNAUTHORIZED**.
- See `research/server-deployment-test-report.md` and
  `research/publication-evidence/README.md` for disposable-environment test
  results, logs and checksums. No production server was contacted or modified.
