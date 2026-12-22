# H2MP 1.0.0-m11.1 — Standalone (Mode A) Patch Release

This is an M11 patch release on top of `1.0.0-m11` (no new features, no schema
change; schema remains 9). It fixes a defect found while verifying the installed
standalone release on a real Ubuntu 24.04 VPS:

- **Agent helper idle-connection failure:** `h2mp-helper` enforces a 15-second
  idle request timeout and closes idle Unix-socket connections. The Agent kept a
  cached helper connection and reused it after closure, so the first write of a
  later config/certificate operation hit the half-closed socket and was reported
  as `core_config_write_failed` with rollback. The Agent now opens a fresh helper
  connection for each RPC; certificate hot reload and config apply work reliably
  after idle periods. Regression test: `TestHelperSessionUsesFreshConnectionPerCall`.

## Release identity

- **Version:** `1.0.0-m11.1`
- **Tag:** `v1.0.0-m11.1`
- **Source commit:** `f8c01fe07818fab9eb8750fe71c150df2e599373`
- **Build date:** `2026-12-22T02:45:38Z` (`dirty=false`)
- **Pinned Hysteria 2 Core:** v2.14.1, commit
  `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256
  `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`,
  size `25313440` (unmodified)
- **Manifest SHA-256:** `53ffbfd96d2c207532df114664c9d4f364be9bb5c8236aef33cf774af8d943a7`
- **Tar.gz SHA-256:** `b7ddf50a219648c6f79a6d1b0fe04dd29d7cc4fec3bb2d9870de4171a77f2638`

## Verification performed

- Two clean reproducible builds matched byte-for-byte (`DIFFERENCES=0`).
- Ed25519 manifest signature, all artifact hashes/modes/sizes, Core pin,
  SHA256SUMS, BUILD-INFO and SBOM verified with the pinned public key.
- Full Go test suite, `go vet`, `gofmt`, and static/secret/provenance checks pass.
- Upgraded a real Ubuntu 24.04 VPS (`109.248.162.160`, systemd 255, nftables
  1.0.9) from `1.0.0-m11` to `1.0.0-m11.1` using the approved signed-bundle
  `h2mp-helper upgrade` lifecycle, with encrypted pre-upgrade backup and doctor
  PASS (34 checks).
- Real installed-server API/Core E2E PASS: owner login, health/dependencies,
  pinned Core echo, quota/accounting, certificate hot reload (unchanged PID,
  stable config hash, updated certificate), managed firewall apply/observe/real
  nftables/rollback, port allocate/check/release, hopping apply/disable, audit
  redaction.
- Backup create/show/verify/preview/isolated restore (`live_cutover=false`),
  wrong-key rejection, restore history, restart persistence of all services,
  external Hysteria client over public UDP `109.248.162.160:24443`, Playwright
  login/dashboard/a11y check via SSH tunnel, and VPS journal/state secret scan
  all PASS.

Detailed VPS evidence is recorded in the repository under
`research/vps-installation-report.md` and `research/vps-evidence/`.

## Signing / verification

- **Public key (Ed25519 raw hex):**
  `b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`
- **Fingerprint:**
  `SHA256:ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206`
  (SHA-256 of the raw 32-byte public key); `public.key` file SHA-256
  `80f8ab8dc54a9857e35e8b2f7cad25dd2d5c06d591c8210e479068662083df51`.
- Same existing M11 Ed25519 **test** signing identity as `v1.0.0-m11`; production
  key ceremony/custody remains G-D10/M13. The private key is outside the
  repository and release assets. The annotated Git tag is not GPG-signed.

```bash
python3 scripts/lib/verify-release.py \
  --bundle /path/to/h2mp-1.0.0-m11.1-linux-amd64 \
  --public-key-hex b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3 \
  --expected-version 1.0.0-m11.1
```

## Installation / upgrade

The administration panel remains loopback-only (`127.0.0.1:8080`); use SSH
forwarding (`ssh -L 18080:127.0.0.1:8080 USER@SERVER`) and open
`http://localhost:18080`. Do not expose plaintext panel HTTP publicly.

```bash
sudo bash scripts/install-server.sh --verify-only
sudo bash scripts/install-server.sh --secret-output /root/h2mp-first-run-secret
# Existing 1.0.0-m11 install:
sudo bash scripts/upgrade-server.sh
```

The original `v1.0.0-m11` release remains published and unchanged. M12 and M13
are not implemented or authorized. Public ACME staging is not verified; panel
TLS runtime/ACME remains deferred; full-node/PostgreSQL disaster recovery is not
implemented; `go test -race` is not verified in this environment.
