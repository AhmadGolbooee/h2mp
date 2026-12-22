# H2MP 1.0.0-m11 — Standalone (Mode A)

This release publishes the completed M0–M11 H2MP implementation after the
authorized Git identity migration. All existing project commits were rewritten
to author/committer **AhmadGolbooee <golbouei@gmail.com>**; trees, messages,
timestamps and parent relationships were preserved. Mapping:
`research/git-history-rewrite-map.csv`.

- **Release version:** `1.0.0-m11`
- **Release source commit:** `88eaf677b912970e1abe0bd20bc9f1850ad5d64e`
- **Build date:** `2026-12-22T01:37:31Z` (clean tree, `dirty=false`)
- **Pinned Hysteria 2 Core:** v2.14.1, commit
  `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256
  `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`,
  size `25313440` (unmodified)
- **Manifest SHA-256:** `26d24390b2802dadb173185093d9702d8a2a34905716a6e8802119c9d5d48f45`
- **Tar.gz SHA-256:** `927decac21b8e6d946bf35d64350bd49d1005e41ace46b01d8b109130e3cf361`

## Supported platform / verification limits

M11 executable verification was limited to **Ubuntu 24.04 LTS amd64 under
WSL2** with systemd 255 and nftables 1.0.9. Matching bare-metal/VPS hosts are
compatible by installer checks but are **not independently verified**; do not
claim bare-metal VPS verification merely because WSL2 tests passed.
Debian/RHEL/other Ubuntu releases/arm64 are unsupported and rejected by the
installers. `go test -race ./...` is **NOT VERIFIED** (no GCC/CGO). Public ACME
staging/production issuance is **NOT VERIFIED**; DNS-01 is **BLOCKED**
(G-B16/OQ-19); panel TLS runtime/ACME is **DEFERRED**. Full-node/PostgreSQL
disaster recovery is **not implemented/claimed**. M12 remote management and
M13 final hardening are **not implemented or authorized**. No product-wide
final readiness/MCPR claim is made.

## Installation

The administration panel is loopback-only by default (`127.0.0.1:8080`); use
SSH forwarding, for example `ssh -L 18080:127.0.0.1:8080 USER@SERVER`, then
`http://localhost:18080`. Do not expose plaintext panel HTTP publicly.

From the repository wrapper (verified signed-bundle lifecycle):

```bash
# Optional verification-only run
sudo bash scripts/install-server.sh --verify-only

# Fresh install; hidden prompt for a least-privilege read-only GitHub token
# (Contents: Read) unless using --archive with a pre-downloaded signed tar.gz.
sudo bash scripts/install-server.sh --secret-output /root/h2mp-first-run-secret
```

The wrapper verifies the pinned Ed25519 signature, every artifact hash/size/
mode, Core pin, version, SHA256SUMS, BUILD-INFO and SBOM before executing the
approved `h2mp-helper install` flow. It never prints the one-time Owner secret;
the secret is written root-only `0600`. See `README.md` and
`docs/deployment/standalone-server.md` for first-run login, SSH tunnel, CLI and
operations instructions. Upgrade with `sudo bash scripts/upgrade-server.sh`;
backup with `bash scripts/backup-server.sh --verify`; posture with
`sudo bash scripts/doctor-server.sh`.

## Release signing / verification

- Trusted Ed25519 public key (raw hex):
  `b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`
- Public-key fingerprint:
  `SHA256:ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206`
  (SHA-256 of the 32-byte raw key); `public.key` file SHA-256
  `80f8ab8dc54a9857e35e8b2f7cad25dd2d5c06d591c8210e479068662083df51`.
- Verify the manifest independently (after extracting the signed bundle):

  ```bash
  python3 scripts/lib/verify-release.py \
    --bundle /path/to/h2mp-1.0.0-m11-linux-amd64 \
    --public-key-hex b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3 \
    --expected-version 1.0.0-m11
  ```

- **Signing identity limitation:** this is the existing M11 Ed25519 **test**
  signing identity used for M11 verification, not a production HSM/offline
  ceremony key (G-D10/M13 remains open). The Ed25519 signature covers
  `manifest.json`; the annotated Git tag itself is not GPG-signed because no
  approved GPG signing key exists. Do not treat the tag as a GPG attestation.
  The private signing key is never included in the repository or release
  assets.

## Assets

- `h2mp-1.0.0-m11-linux-amd64.tar.gz` — signed standalone bundle (five
  binaries, pinned Core, hardened units, embedded SPA, docs/manifest/SBOM)
- `manifest.json`, `manifest.sig`, `public.key`, `SHA256SUMS`, `sbom.json`
- `BUILD-INFO.txt`, `DEPENDENCY-INVENTORY.md`, `RELEASE-NOTES.md`
- `release-assets.sha256` — SHA-256 checksums for the release assets

No private signing key, master key, recovery key, production credential,
`.env`, private certificate or database/backup archive is published.

## Security / operations notes

- Non-root services (`h2mp-server`, `h2mp-agent`, `h2mp-authd`, `hysteria`);
  only `h2mp-helper` is root with a narrow fixed-path/typed allowlist.
- Default panel is loopback HTTP only; SSH tunnel or approved same-host TLS
  design required for remote administration. No default production password.
- H2MP firewall management touches only the H2MP-owned `inet h2mp` table; use
  typed API/Helper operations, never raw nftables flushes.
- Keep `/var/lib/h2mp/master.key`, backup recovery keys, client credentials and
  subscription tokens out of shell history/logs/tickets; the CLI accepts
  secrets via env/FD/stdin/TTY only.
- Evidence and test reports: `research/publication-evidence/README.md`,
  `research/server-deployment-test-report.md`,
  `research/github-publication-report.md`.