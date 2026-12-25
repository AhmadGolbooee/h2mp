# Release Artifacts and Reproducible Builds (M11)

## Layout

A release bundle is a deterministic directory and matching tar.gz:

Two signed channels are produced:

```
# Standalone channel (Standalone / All-in-one / Control Plane profiles)
h2mp-<version>-linux-amd64/
  bin/{h2mp,h2mp-server,h2mp-agent,h2mp-helper,h2mp-authd,h2mp-wizard}  # static linux/amd64, 0755
  core/hysteria-linux-amd64                                  # pinned official Core v2.14.1, 0755
  units/{h2mp-helper,h2mp-server,h2mp-agent,h2mp-authd,h2mp-instance@}.service  # 0644
  manifest.json / manifest.sig / public.key / SHA256SUMS / sbom.json
  docs/{BUILD-INFO.txt,DEPENDENCY-INVENTORY.md,RELEASE-NOTES.md}   # 0644

# Agent channel (Remote Node profile)
h2mp-agent-<version>-linux-amd64/
  bin/{h2mp,h2mp-agent,h2mp-helper,h2mp-authd,h2mp-wizard}  # NO h2mp-server
  core/hysteria-linux-amd64
  units/{h2mp-helper,h2mp-agent,h2mp-authd,h2mp-instance@}.service  # NO h2mp-server.service
  manifest.json / manifest.sig / public.key / SHA256SUMS / sbom.json
  docs/{BUILD-INFO.txt,DEPENDENCY-INVENTORY.md,RELEASE-NOTES.md}
```

`h2mp-wizard` is required in both channels (`release.RequiredBundleBinaries`),
and its version string is stamped at build time with the release version via
`-X main.version=<version>`. The Agent bundle validator rejects
`bin/h2mp-server` and `units/h2mp-server.service`. Control Plane (`--panel-only`)
installs only the four panel/control binaries from the standalone bundle and
omits node-only artifacts at install time.

No private keys, dev server assets, source maps, `node_modules`, test
credentials or test-only binaries are included. `manifest.sig` is computed
over the canonical (sorted-key, sorted-artifact) manifest bytes using Ed25519;
the manifest freezes version, commit, build date (RFC3339), channel
(`standalone` or `agent`), OS/arch, `min_version`, Core version/commit/SHA-256/
size and every artifact path/hash/size/mode. M0's single-artifact `Manifest`
type is preserved separately.

## Build

Prerequisites: Go 1.27.3 toolchain, pinned Core binary built reproducibly from
commit `9e099131c474a699d2c310bab676d0d717c497f0` (SHA-256
`a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size
25313440; `scripts/build-core.ps1`/`.sh` builds it if missing), Node/npm only
if rebuilding the committed embedded SPA (`internal/web/dist`).

PowerShell (Windows build host):

```powershell
$env:H2MP_RELEASE_SIGNING_KEY_FILE = 'C:\path\to\release-signing.key' # 0600-equivalent restricted key; never commit
$env:H2MP_RELEASE_VERSION = '1.0.0-m13.5'
$env:H2MP_MIN_VERSION = '1.0.0-m10'
$env:H2MP_BUILD_DATE = '2026-12-22T00:00:00Z' # or SOURCE_DATE_EPOCH; defaults to git commit time
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\release-build.ps1
```

POSIX shell: `scripts/release-build.sh` with the same environment variables.
Build steps:

- fixed ldflags `-s -w -X h2mp.local/h2mp/internal/version.{Version,Commit,Date,Dirty}`
  with `-trimpath -buildvcs=false`, `CGO_ENABLED=0`, `GOOS=linux`,
  `GOARCH=amd64`, `GOTOOLCHAIN=local`;
- Core hash/size verification and pinned copy;
- unit templates copied from `internal/helper/units`;
- `docs/BUILD-INFO.txt` normalizes output paths so it is independent of the
  bundle output directory; `sbom.json` uses LF UTF-8 with no BOM;
- signing via `scripts/release-tool sign` and independent verification via
  `release-tool verify` against the public key next to the private key;
- deterministic tar.gz built by Go stdlib (`archive/tar` + gzip with fixed
  mtime from build date, sorted entries, fixed owner/modes).

`release-tool` (Go stdlib only; never installed at runtime) supports:

```bash
go run ./scripts/release-tool keygen --out-dir <dir>       # disposable/test/ephemeral keypair
go run ./scripts/release-tool sign --dir <bundle> --version <v> --commit <sha> \
  --build-date <RFC3339> --min-version <v> --key-file <key>
go run ./scripts/release-tool verify --dir <bundle> --public-key <pub> [--json]
go run ./scripts/release-tool archive --dir <bundle> --out <tar.gz> --mtime <unix>
```

The private signing key is a 32-byte Ed25519 seed hex file with mode `0600`
(`WriteSigningKeyFile`); the public key is 64 hex chars. Signing is
deterministic. Never commit or log the private key. For release evidence a
disposable test keypair outside the repository is used; production key
generation/custody/ceremony is G-D10/M13.

## Reproducibility

Build twice into separate clean output directories with identical
version/commit/build date and compare SHA-256 of every artifact, `manifest.json`,
`manifest.sig` and tar.gz. M11 evidence shows identical manifest and tar hashes
across two builds once `docs/BUILD-INFO.txt` path normalization was fixed.

Note: Go toolchain/module cache determinism requires the same Go version and
pinned module versions; the `Dirty` ldflag is fixed to `false` for release
builds (do not build releases from a dirty tree).

## Verification and trust

- `release-tool verify --dir <bundle> --public-key <trusted-pub>` checks
  canonical manifest/signature, artifact hashes/sizes/modes, no undeclared
  runtime files/symlinks and required layout/Core pin.
- `h2mp update verify --bundle <dir> --public-key <pub>` performs the same
  non-root verification through the CLI.
- `h2mp-helper install|upgrade --bundle <dir> --public-key <trusted-pub>`
  repeats verification and additionally validates platform, metadata/version,
  unit hardening content and pinned Core `version`/commit output before any
  host mutation.
- `sha256sum -c SHA256SUMS` can be run inside the extracted bundle as an
  independent digest check.
- The installer never trusts `<bundle>/public.key` implicitly; the operator
  supplies `--public-key`.

## Evidence artifacts under `research/m11-evidence/release/`

Small text/JSON evidence (manifest, signature, public key, SHA256SUMS, sbom,
release notes, build info, reproducibility hash comparison) is committed;
binaries, tar.gz and private keys are not committed. Full logs live under
`research/m11-evidence/logs/`.

## M13 release-candidate evidence and signing status (2026-12-23)

- M13 rebuilt clean-tree signed standalone and Agent-only candidates from
  source commit `a9b4d17c5ed9d0ba0b818b094913c98ed26fb29d` (`dirty=false`)
  with the reusable `release-build.ps1`/`release-build.sh` pipeline; the
  build prefers `docs/release-notes-m13.md` for the bundle's
  `docs/RELEASE-NOTES.md` (updated for `1.0.0-m13.3`). Two clean standalone
  builds produced identical manifests/artifacts/tar hashes (see
  `research/m13-evidence/final-verification/reproducibility.log`).
- M13 artifacts are signed with a disposable campaign Ed25519 key outside the
  repository. Production key generation/custody/ceremony remains
  owner-controlled and was not executed; follow `release-ceremony.md` and
  record the final source commit, hashes and public-key fingerprint before
  publishing. No tag/release was created or modified in M13.
- Artifact verification, SBOM/dependency inventory, Core pin/hash, no private
  key/dev assets, tamper/unsigned/wrong-key rejection and offline signed
  install/upgrade/rollback/uninstall were verified on the four-distro amd64
  matrix; see `research/m13-signing-provenance-report.md` and
  `research/m13-evidence/final-verification/artifacts/`.
- Small evidence copies (manifest/sig/public key/SHA256SUMS/sbom/build info/
  dependency inventory/release notes) are under
  `research/m13-evidence/final-verification/artifacts/`; binaries, tar.gz
  and private keys are not committed.

## 1.0.0-m13.5 release candidate (2026-12-25)

- Rebuilt from the clean release-preparation commit with the reproducible
  pipeline for both channels: standalone `h2mp-1.0.0-m13.5-linux-amd64` and
  agent `h2mp-agent-1.0.0-m13.5-linux-amd64`, each with matching `.tar.gz`.
  Built twice into clean directories; manifests, artifacts and tar hashes
  matched. Verified with `release-tool verify`, `sha256sum -c SHA256SUMS`,
  standalone `h2mp update verify`, and bundle content/separation checks.
- Fixes `h2mp-helper upgrade` health probing for wizard-TLS installations by
  reading `/etc/h2mp/server-flags.env` and probing the loopback HTTPS listener;
  preserves the m13.4 Salamander obfs support, wizard firewall-stage fix and
  web-first management baseline.
- Published as a campaign-signed GitHub pre-release (`v1.0.0-m13.5`) with
  standalone/agent tarballs, `install.sh`, `public.key`, `RELEASE-NOTES.md`,
  `DEPENDENCY-INVENTORY.md`, per-channel manifest/signature/SHA256SUMS/SBOM/
  BUILD-INFO and `release-assets.sha256`. Production signing ceremony remains
  owner-controlled.

## 1.0.0-m13.4 release candidate (2026-12-25)

- Rebuilt from the clean release-preparation commit with the reproducible
  pipeline for both channels: standalone `h2mp-1.0.0-m13.4-linux-amd64` and
  agent `h2mp-agent-1.0.0-m13.4-linux-amd64`, each with matching `.tar.gz`.
  Built twice into clean directories; manifests, artifacts and tar hashes
  matched. Verified with `release-tool verify`, `sha256sum -c SHA256SUMS`,
  standalone `h2mp update verify`, and bundle content/separation checks.
- Adds Hysteria 2 Salamander obfuscation (`obfs`) support across instance
  config, Core YAML rendering, subscription renderers (URI/Clash/sing-box/JSON)
  and the Web Panel config editor, plus the wizard firewall-stage base-URL fix
  (HTTPS rebase after TLS restart).
- Published as a campaign-signed GitHub pre-release (`v1.0.0-m13.4`) with
  standalone/agent tarballs, `install.sh`, `public.key`, `RELEASE-NOTES.md`,
  `DEPENDENCY-INVENTORY.md`, per-channel manifest/signature/SHA256SUMS/SBOM/
  BUILD-INFO and `release-assets.sha256`. Production signing ceremony remains
  owner-controlled.

## 1.0.0-m13.3 release candidate (2026-12-25)

- Rebuilt from the clean release-preparation commit with the same reproducible
  pipeline for both channels: standalone `h2mp-1.0.0-m13.3-linux-amd64` and
  agent `h2mp-agent-1.0.0-m13.3-linux-amd64`, each with matching `.tar.gz`.
  Build twice into clean directories for reproducibility comparison; bundle
  contents, manifests, signatures, SHA256SUMS, SBOM and release notes are
  verified with `release-tool verify` and `h2mp update verify`.
- Both bundles include `bin/h2mp-wizard`; the standalone bundle contains all
  six runtime/installer binaries and the agent bundle omits
  `bin/h2mp-server` + `units/h2mp-server.service` by design.
- Local candidate only: signed with the disposable campaign Ed25519 key;
  production ceremony/trust-root distribution remains owner-controlled and no
  upload/tag/release was performed.
## 1.0.0-m13.6 release candidate (2026-12-26)

- **Version:** `1.0.0-m13.6` (schema 13, migration `0013_native_subscription_formats`)
- **Channels:** standalone `h2mp-1.0.0-m13.6-linux-amd64` and agent
  `h2mp-agent-1.0.0-m13.6-linux-amd64`, each with matching `.tar.gz`.
- **Contents:** complete native subscription formats (`xray`, `singbox-full`,
  `mihomo`) with curated variants and self-signed pin handling; Salamander/Gecko
  obfs, congestion/BBR profile and Brutal bandwidth parity; Web Panel Updates,
  Notification channels and remote Node backups pages; master-key rotation
  completeness fix.
- **Signing:** campaign Ed25519 key outside the repository; public key and
  manifest signature included in the release assets as in prior candidates.
- **Published as:** campaign-signed GitHub pre-release `v1.0.0-m13.6`.
## 1.0.0-m13.7 release candidate (2026-12-26)

- **Version:** `1.0.0-m13.7` (schema 13)
- **Fix:** migration/upgrade synchronizes persisted installation schema/version metadata; `/api/v1/system/info` reports live schema. Supersedes 1.0.0-m13.6 which shipped with the same functional feature set.
- **Channels:** standalone `h2mp-1.0.0-m13.7-linux-amd64` and agent `h2mp-agent-1.0.0-m13.7-linux-amd64`.