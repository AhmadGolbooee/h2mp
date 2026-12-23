# H2MP 1.0.0-m13 Release Notes — Hardening, Release Validation and MCPR

## Scope

This M13 release candidate follows the completed M12 centralized/Mode B
baseline and preserves both Standalone (Mode A) and Centralized (Mode B)
profiles of the same binaries. M13 is a hardening, verification, remediation,
documentation and release-engineering milestone; it adds no P2/P3 product
features and keeps the pinned official Hysteria 2 Core v2.14.1 unchanged.

## M13 changes

- **Distribution matrix expansion (amd64):** the Standalone/Agent installer now
  accepts Ubuntu 22.04/24.04 LTS, Debian 12+ and RHEL-family 9
  (RHEL/Rocky/Alma/CentOS 9) on Linux amd64 with systemd >= 249; unsupported
  OS/version/architecture still fails closed. Verified with signed install,
  upgrade, downgrade refusal, helper/doctor, systemd hardening, nftables
  preservation, real pinned Core/client E2E, purge uninstall and WSL
  reboot-persistence on Ubuntu 24.04, Ubuntu 22.04, Debian 12 and Rocky 9.
- **Retention safety:** backup deletion/expiry now fails honestly when archive
  removal or metadata update fails instead of marking a backup deleted while
  its archive remains; regression tests cover expired-backup cleanup and
  removal-failure behavior.
- **Reliability/operability:** documented M13 verification for disk-full
  behavior, storage sizing, PostgreSQL backup/restore/PITR, clean-host DR,
  multi-node outage/reconnect, signing/provenance and security regression.
- **Documentation/runbooks:** added/updated platform support matrix, upgrade
  and rollback guidance (including schema-changing upgrades), key custody/DR,
  security response, storage/retention, known limitations and offline signing
  ceremony procedures.

## Compatibility and upgrade notes

- Database migrations remain forward-only through schema version 11
  (`0001`–`0011`). Standalone SQLite upgrades from `1.0.0-m11.1` (schema 9)
  to `1.0.0-m13` (schema 11) were exercised end-to-end with data, instance,
  certificate and Core echo preservation.
- **Schema-changing upgrade procedure:** run the helper from the extracted new
  signed bundle (`<bundle>/bin/h2mp-helper upgrade --bundle <bundle>
  --public-key <trusted-release.pub>`), not an older installed helper that
  predates the new migrations. The new helper embeds the new migrations and
  records the resulting schema version in `/var/lib/h2mp/install.json`.
- Release signing in this candidate uses a disposable campaign Ed25519 key
  outside the repository. Production key custody/ceremony remains an
  owner-controlled step (see `release-ceremony.md`); no production key was
  generated, committed or used.

## Supported platform and verification envelope

- **Verified:** Linux amd64 under WSL2 with systemd 255 (Ubuntu 24.04.5),
  systemd 249 (Ubuntu 22.04.5), systemd 252 (Debian 12), and systemd 252
  (Rocky Linux 9.9); nftables 1.0.2/1.0.6/1.0.9; pinned Core v2.14.1;
  PostgreSQL 16.2 isolated clusters for Mode B and backup/PITR drills.
- **NOT VERIFIED / not claimed:** arm64, physical/bare-metal hosts, non-WSL
  kernels, independent external hypervisor VMs, public ACME staging/production
  issuance, DNS-01 provider automation, independent third-party penetration
  testing. See `known-limitations.md` and `platform-support.md`.
- **Scale/performance envelope:** benchmarked on an 8-vCPU WSL2 host for the
  documented moderate personal-use envelope (see
  `research/m13-performance-benchmark-report.md`); results are sequential
  single-client characterizations, not saturation or multi-host guarantees.
- **Retention limitation:** metrics/alert/backup retention is implemented and
  tested; audit events and raw usage events are intentionally retained
  append-only/charge-history data and are not automatically purged. Sizing and
  operational guidance are in `storage-and-retention.md`.

## M12 baseline preserved

Centralized Mode B (Agent-only signed deployment, mTLS enrollment/rotation/
revocation, PostgreSQL production profile, remote node backup/restore/update
waves, PostgreSQL logical backup/restore and PITR) remains as verified in M12
and is re-exercised in M13 evidence. Published tags `v1.0.0-m11` and
`v1.0.0-m11.1` were not modified.
