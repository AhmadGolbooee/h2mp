# H2MP 1.0.0-m11.1 Release Notes — Standalone (Mode A)

> Historical release notes for the published `1.0.0-m11.1` release. The
> current local release candidate is `1.0.0-m13.2`; see
> `release-notes-m13.md` and the root `README.md`.

## Patch release 1.0.0-m11.1

This is an M11 patch release on top of `1.0.0-m11` with no new features and no
schema change (schema remains 9). It fixes a real installed-server defect found
during VPS verification:

- **Agent helper connection idle timeout:** `h2mp-helper` enforces a 15-second
  request timeout and closes idle Unix-socket connections. The Agent kept a
  cached helper connection and reused it after it had been closed, so the first
  write of a later config/certificate operation failed against the half-closed
  socket and was misreported as `core_config_write_failed` with rollback. The
  Agent now opens a fresh helper connection for each RPC, so certificate hot
  reload and configuration apply work reliably after idle periods.
- Added a regression test (`TestHelperSessionUsesFreshConnectionPerCall`) and
  re-ran the full Go test suite, reproducible release builds, signature/hash/Core
  verification, upgrade from `1.0.0-m11`, and the installed-server API/Core E2E
  on the VPS.

The release is signed with the same existing M11 Ed25519 test signing identity
(public key and fingerprint unchanged). Production key ceremony/custody remains
G-D10/M13. The original `v1.0.0-m11` release remains published and unchanged.

# Original M11 release notes

> Exact build commit, build date, Core identity and artifact hashes are in
> `docs/BUILD-INFO.txt` and `manifest.json` of the signed bundle. Core remains
> the pinned official Hysteria 2 v2.14.1 (`9e099131c474a699d2c310bab676d0d717c497f0`,
> SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`,
> size `25313440`) and is not patched, replaced or upgraded in M11.

## GitHub publication / rebuilt release note

This release was rebuilt from the rewritten Git history published under
`AhmadGolbooee/h2mp` (all project commit author/committer identities migrated to
`AhmadGolbooee <golbouei@gmail.com>`; see `research/git-history-rewrite-map.csv`).
The exact rewritten source commit is recorded in `manifest.json` and
`docs/BUILD-INFO.txt`. The release is signed with the existing M11 Ed25519 test
signing identity (public key raw hex
`b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`, fingerprint
`SHA256:ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206`);
the private key is outside the repository and release assets. Production key
ceremony/custody remains G-D10/M13 and is not claimed.

The repository adds standalone server deployment wrappers (`scripts/install-server.sh`,
`scripts/upgrade-server.sh`, `scripts/doctor-server.sh`, `scripts/backup-server.sh`,
shared `scripts/lib/`) that reuse the approved `h2mp-helper` lifecycle and verify
the pinned Ed25519 signature, artifact hashes/modes, Core pin and version before
execution. The default administration panel remains loopback-only
`http://127.0.0.1:8080`; use SSH forwarding (`ssh -L 18080:127.0.0.1:8080
USER@SERVER`). Public panel TLS/ACME runtime remains deferred and is not
implemented by these scripts. M11 executable platform verification remains
Ubuntu 24.04 amd64 under WSL2 only; bare-metal VPS is not claimed as verified.

## Highlights

- **Signed standalone release bundle** (`manifest.json` format 1, detached
  Ed25519 `manifest.sig`, `SHA256SUMS`, `sbom.json`, `docs/BUILD-INFO.txt`,
  `public.key`) for `linux/amd64` containing the five H2MP binaries, pinned
  Core, hardened systemd units and docs. Deterministic/reproducible build
  scripts `scripts/release-build.ps1`/`.sh` and stdlib `scripts/release-tool`.
- **First-run installer** `h2mp-helper install --bundle ... --public-key ...
  [--secret-fd N] [--json]`: verifies signature/hashes/Core/units/platform,
  creates fixed service users and custody modes, generates the single master
  key only if absent, installs binaries/units, initializes/migrates SQLite
  schema `0001`–`0009`, bootstraps the first Owner atomically, starts and
  verifies services. Non-interactive first-run requires a secret channel;
  repeated installs resume idempotently without resetting data or secrets.
- **Single master-key system** `/var/lib/h2mp/master.key` (`h2mp:h2mp 0600`,
  32 bytes); never printed, overwritten, committed, placed in logs/argv or
  backup archives. Agent local state uses its own
  `/var/lib/h2mp-agent` (`h2mp-agent:h2mp-agent 0700`) for privilege/ownership
  separation (deviation recorded from preflight layout note).
- **Systemd lifecycle**: hardened fixed units for authd/server/helper/agent and
  instance template; ordered startup/shutdown, honest degraded health when
  authd/Agent are unavailable, real pinned Core process independent of
  Control Plane/Agent/Helper outages, boot enablement for started instances,
  crash/WAL recovery.
- **Upgrade/rollback**: `h2mp-helper upgrade --bundle ... --public-key ...`
  verifies anti-downgrade/`min_version`, snapshots binaries/units/metadata,
  creates a verified encrypted master-derived pre-upgrade backup, applies
  forward-only migrations, atomic swaps, health/instance checks, and rolls
  back binaries/DB/units/services on failure. Explicit
  `upgrade --rollback --backup ... --snapshot-dir ... --confirm` restores the
  pre-upgrade state (recovery, not a fake downgrade). Historical migrations
  `0001`–`0009` are untouched.
- **Backup/restore operations**: CLI `h2mp backup list|show|create|verify|
  preview|restore|delete|restore-history` with recovery key via env/FD/stdin/TTY
  (never argv), isolated restore workspace (`live_cutover=false`), redacted
  output; local break-glass `h2mp restore --backup ... --db ... --master-key
  ...` refuses active services, verifies archive/SQLite, preserves the old DB
  as `.pre-restore-*`, writes atomically `0600`. Documented and verified
  clean-host recovery procedure requires the separately escrowed master key,
  Agent identity re-bootstrap and instance/authd re-materialization.
- **Uninstall**: `h2mp-helper uninstall [--purge-config --purge-data
  --remove-users --confirm-purge]` removes application/units/binaries/runtime
  and only the H2MP-owned `inet h2mp` table; default preserves config/data/
  master key/certs/backups/users; destructive flags require explicit
  confirmation; reinstall after default uninstall reuses preserved state.
- **Posture doctor**: `h2mp-helper doctor [--json]` checks users, metadata,
  pinned Core, five binaries, custody modes/owners, master key format, strict
  configs, unit hardening, listener policy, socket type/mode, unit activity
  and service accounts; detects loose DB/key/socket modes, tampered Core and
  unhardened units without printing secrets.
- **Dependency/API health**: authenticated `/api/v1/system/health` now reports
  `dependencies.database/authd/local_agent`; degraded when authd is
  unavailable or Agent is offline/stale. No new API routes/OpenAPI version
  bump in M11 (OpenAPI remains `1.0.0-m10` compatible); CLI adds only the
  release/backup/update commands while `cert`/`firewall`/`job`/`notify`
  remain explicit deferred placeholders.

## Security and verification highlights

- Full M11 Linux WSL2 root evidence: fail-closed negative install/upgrade
  cases (non-root, unsupported distro, wrong key, unsigned/tampered bundle,
  conflicting/symlink paths, downgrade, `min_version`, missing/unhardened
  units, invalid config), fresh/idempotent/interrupted install, all custody
  modes, secrets canary scans (journal/config/state/CLI outputs/backups/
  bundles), socket peer permission checks, systemd-analyze verify/security,
  real pinned Core E2E over installed services (clients, accounting/quota,
  cert hot reload with unchanged PID, managed firewall apply/observe/real
  nftables/rollback, port check, hopping apply/disable), lifecycle outages and
  SIGKILL/WAL recovery, backup/restore/clean-host drill, same-version upgrade
  with real Core echo, purge/default uninstall retention and reinstall,
  Playwright 5/5 against the installed panel (M9+M10 pages, CSP/a11y),
  actual WSL shutdown/relaunch reboot persistence with real Core echo.
- Reproducible build: two clean output-directory builds with identical
  `manifest.json` and tar.gz SHA-256.
- Windows full Go suite/CI, static/secret provenance checks, frontend
  typecheck/lint/Vitest/build and Linux/PostgreSQL M0–M10 regression +
  isolated-netns firewall/Core hopping evidence are recorded under
  `research/m11-evidence/`.

## Supported platform and limitations

- **Supported:** Ubuntu 24.04 LTS amd64 (WSL2 tested, systemd 255, nftables
  1.0.9) only; installer fails closed on other distros/arch. Debian/RHEL/arm64/
  bare-metal are **NOT VERIFIED** (G-D03/M13).
- **Production signing key ceremony** is NOT DONE (G-D10/M13); this rebuilt
  release uses the existing M11 disposable/test Ed25519 signing identity
  documented above (public key/fingerprint published; private key never
  committed or included in release assets).
- **ACME/TLS:** HTTP-01 implemented/mock-CA verified; public staging/production
  issuance **NOT VERIFIED**; DNS-01 **BLOCKED** (G-B16/OQ-19); panel TLS
  runtime/ACME deferred. Default panel listener is loopback
  `127.0.0.1:8080`; non-loopback requires TLS or documented same-host TLS
  reverse proxy.
- **Disaster recovery:** local SQLite offline restore + documented clean-host
  re-materialization only; **full-node/PostgreSQL DR not claimed** (M12/M13).
- **Notifications:** external outbound channel (G-B21/F-02) not in M11 scope;
  in-app alerts remain. M9 CLI parity F-14 remains deferred except M11
  backup/restore/update commands; no generated SDK.
- **`go test -race`** NOT VERIFIED (no GCC/CGO). Broader G-D03..D12 hardening/
  matrix/performance/scale/disk-fill/production ceremony remain M13/unverified.
  M12/M13 features are not implemented or authorized; product-wide MCPR
  readiness is not claimed.
