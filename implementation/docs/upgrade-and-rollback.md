# Upgrade and Rollback (M11)

## Verify before applying

`h2mp-helper upgrade` accepts only a signed bundle directory and an explicit
trusted public key. It validates:

- Ed25519 signature over canonical `manifest.json`, format version 1,
  channel `standalone`, target `linux/amd64`;
- every artifact path/hash/size/mode and rejection of undeclared/extra runtime
  files or symlinks;
- required binaries for the channel (standalone bundle: `h2mp`, `h2mp-server`,
  `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, `h2mp-wizard`; agent bundle:
  the same without `h2mp-server`), pinned Hysteria Core v2.14.1 identity
  (`9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256 `a6890…53db2`, size
  `25313440`), required unit templates and unit hardening tokens;
- semantic version ordering against `/var/lib/h2mp/install.json`:
  - **downgrade refused** (`refusing downgrade from <installed> to <bundle>`);
  - `min_version` newer than installed refused;
  - platform/version mismatch refused.
- The non-root CLI helper also exposes `h2mp update verify --bundle <dir>
  --public-key <pub>` and `h2mp update status` (API system info) for preflight
  checks without root.

## Apply

```bash
# Standalone / all-in-one (run the helper from the extracted NEW bundle):
sudo /path/to/h2mp-<new-version>-linux-amd64/bin/h2mp-helper upgrade \
  --bundle /path/to/h2mp-<new-version>-linux-amd64 \
  --public-key /path/to/trusted-release.pub \
  --json

# Control Plane only (installed with --panel-only):
sudo /path/to/h2mp-<new-version>-linux-amd64/bin/h2mp-helper upgrade --panel-only \
  --bundle /path/to/h2mp-<new-version>-linux-amd64 \
  --public-key /path/to/trusted-release.pub --json

# Remote Node (use the extracted agent bundle and its helper):
sudo /path/to/h2mp-agent-<new-version>-linux-amd64/bin/h2mp-helper upgrade --mode agent \
  --bundle /path/to/h2mp-agent-<new-version>-linux-amd64 \
  --public-key /path/to/trusted-release.pub --json
```

`h2mp-wizard install --upgrade --profile <same-profile> --bundle ... --public-key ...`
is the guided equivalent on a host that has wizard state. Optional
`--start=false` stages without starting services (testing/maintenance).

Order of operations:

1. Verify bundle, metadata and version compatibility.
2. Validate existing master key/configs (Agent/authd strict loaders) before
   touching services. Invalid existing config fails closed with no state change.
3. Create snapshot `/var/lib/h2mp/upgrade-snapshots/pre-<UTC>/` containing the
   current release binaries, Core, units and `install.json`.
4. Create a verified encrypted pre-upgrade SQLite backup under
   `/var/lib/h2mp/backups/pre-upgrade-<oldversion>-<UTC>.h2mpbak` using the
   master-derived automated key (verified immediately, owned `h2mp:h2mp 0600`).
   Result JSON returns `pre_upgrade_backup` and `upgraded_from`.
5. Stop discovered instance units (names validated from
   `/etc/h2mp/instances`) and fixed units in reverse dependency order.
6. Atomically install new binaries (temp file + fsync + rename), verify/install
   pinned Core (skipped for panel-only installs), validate/write units, run
   forward-only migrations (existing migrations are never modified), write new
   metadata.
7. Start services, wait for active units, health/`/healthz` and verify instance
   units restart. Data, secrets, master key, configs, certs and backups are
   preserved.

Same-version upgrade is supported (re-applies the verified release, creates a
pre-upgrade backup and preserves data); reinstall of the same release via
`install` is idempotent and also creates no new backup.

## Automatic rollback on failure

If binary/Core/unit installation, migration, metadata write, service start or
instance restart fails, the upgrade rollback path:

- stops services; restores the SQLite database from the verified pre-upgrade
  encrypted backup (preserving the previous DB file under a timestamped
  `pre-restore-*` name and removing WAL/SHM);
- restores previous binaries/Core/units/metadata from the snapshot;
- restarts previous fixed and instance services;
- returns an honest failure message including the pre-upgrade backup path if
  manual recovery is required.

Failure-path evidence includes a signed bundle with an unhardened unit (real
host rollback), injected migration failure and post-upgrade health failure
(`internal/install` tests), plus schema v8→v9 migration with preserved data.

## Explicit rollback (break-glass, not a routine downgrade)

Forward-only migrations mean an older binary must not run against a newer
schema. Explicit rollback restores the **pre-upgrade backup and snapshot**,
not a fake binary downgrade:

```bash
sudo /usr/local/lib/h2mp/h2mp-helper upgrade --rollback \
  --backup /var/lib/h2mp/backups/pre-upgrade-<oldver>-<UTC>.h2mpbak \
  --snapshot-dir /var/lib/h2mp/upgrade-snapshots/pre-<UTC> \
  --confirm --json
```

- Requires `--confirm`; stop/start order matches upgrade; restores snapshot
  binaries/units/metadata and decrypts the backup using the installed master
  key (automated key mode), verifying integrity/schema before replacing DB.
- Restores the previous database schema version; data written after the
  backup is lost by design.
- If master key custody/DB backup is missing, rollback fails closed; use the
  full clean-host recovery procedure in `backup-and-recovery.md`.

## Upgrade from pre-standalone/M10 layout

M11 upgrade metadata/schema handling was verified with a synthetic previous
state (metadata `1.0.0-m10`, SQLite schema 8, preserved sentinel data) applying
forward-only migration `0009` to schema 9, and on the installed host via
same-version signed-bundle upgrade with real pre-upgrade backup and real Core
echo before/after. A historical M10 binary was pre-installer and is not a
supported in-place source; follow the install/restore procedure for hosts that
were never installed by the M11 installer.

## Compatibility and limits

- Supported platform matrix is Ubuntu 22.04/24.04, Debian 12+ and RHEL-family
  9 on Linux amd64 with systemd 249–257 and nftables installed; unsupported
  platforms fail closed (see `platform-support.md`). Physical/bare-metal hosts,
  independent hypervisor VMs and arm64 remain NOT VERIFIED.
- Production signing key ceremony/custody remains G-D10/M13; the
  `1.0.0-m13.3` candidate uses a disposable Ed25519 key that is never committed.
- Public ACME/panel TLS limits in `platform-support.md` and
  `known-limitations.md` apply: real Cloudflare + Let's Encrypt staging were
  verified; Let's Encrypt production is NOT VERIFIED.
- Full-node/PostgreSQL disaster recovery remains M12/M13 and is not claimed.

## M13 upgrade verification and schema-changing procedure (2026-12-23)

- M13 exercised a real signed upgrade from the supported standalone release
  `1.0.0-m11.1` (schema 9) to the M13 candidate (schema 12) with the pinned
  Core, existing instance/certificate, client user/subscription and real
  Core/client echo preserved; pre-upgrade encrypted backup and snapshot were
  created; data and secrets were preserved; downgrade bundles were refused.
- **Important:** for an upgrade that crosses new migrations, run the helper
  from the extracted **new** signed bundle:
  `sudo <new-bundle>/bin/h2mp-helper upgrade --bundle <new-bundle>
  --public-key <trusted-release.pub> --json`. An older installed helper only
  embeds its own migrations; the new server auto-migrates on startup but the
  old helper can leave `install.json` schema metadata at the old value.
  Running the new bundle helper records the new schema (12 for the
  `1.0.0-m13.3` line) and installs the new helper for future upgrades. This is
  documented as a known limitation in `known-limitations.md`.
- Explicit rollback remains restore-based (`upgrade --rollback --backup ...
  --snapshot-dir ... --confirm`); migrations are forward-only. Failure-path
  rollback is covered by Go tests (injected migration/health failure) and
  rejected-upgrade host checks (no mutation/outage).
- Verified platforms for this upgrade procedure: Ubuntu 24.04, Ubuntu 22.04,
  Debian 12 and Rocky Linux 9 amd64 WSL2 systemd environments. See
  `research/m13-upgrade-dr-report.md` and
  `research/m13-evidence/final-verification/`.