# M13 Signing, Provenance and Release Engineering Report

## 1. Release build pipeline

- Build scripts: `implementation/scripts/release-build.ps1` and `.sh`; static
  `CGO_ENABLED=0 GOOS=linux GOARCH=amd64` binaries with `-trimpath
  -buildvcs=false`, fixed version ldflags, pinned Core verification/copy,
  hardened unit templates, `manifest.json`, detached Ed25519 `manifest.sig`,
  `public.key`, `SHA256SUMS`, `sbom.json`, `docs/BUILD-INFO.txt`,
  `docs/DEPENDENCY-INVENTORY.md`, `docs/RELEASE-NOTES.md`, deterministic tar.gz.
- M13 fixed stale release notes selection: scripts prefer
  `docs/release-notes-m13.md` (fallback M11/generated). M13 candidate builds:
  standalone `1.0.0-m13`, standalone `1.0.0-m13.1`, Agent-only `1.0.0-m13`,
  Agent-only `1.0.0-m13.1`, all from source commit
  `a9b4d17c5ed9d0ba0b818b094913c98ed26fb29d`, build date
  `2026-12-23T00:00:00Z`, `dirty=false`.
- Reproducibility: two clean standalone builds into separate output roots had
  0 differences across all files; identical manifest and tar hashes
  (`reproducibility.log`, campaign candidate v1 manifest
  `cd8ae874ba5cd7d6f541f36a0fafc3d1c5e19c8414af2f8a9aacdfb2cbb01a15`, tar
  `ba6aea039107782205b616ae12860bf6e22e6baab91203ce6e77685f43218fbe`; v2
  manifest `0c0d34ef480bd9b49d86153f9ae2b35e668a74c0d5987cac0ea038af6a0a890f`,
  tar `f977d41696a198e0227e918bcdde75b1a740c35f1b3fd48528e8007eb920a910`).
- After the docs/test commits, the final candidate was rebuilt from the final
  committed tree with the same procedure; final hashes/public-key fingerprint are
  recorded in `artifact-audit.log`, `reproducibility.log` and the owner ceremony
  record inputs under `research/m13-evidence/final-verification/artifacts/`
  (updated on final rebuild).

## 2. Artifact security and provenance checks

- `release-tool verify` against the trusted public key: PASS for v1/v2; Core
  SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`,
  size `25313440`, v2.14.1/commit `9e099131...`; 15 artifacts in standalone
  bundle, 13 in Agent-only (no `h2mp-server` binary/unit).
- `SHA256SUMS` verified inside bundle; tampered binary, unsigned manifest,
  wrong public key, downgrade/min-version/newer-platform/bad-unit builds
  rejected before host mutation (`standalone-e2e.log`, distro matrix logs).
- SBOM (`h2mp-sbom-v1`) lists Go module graph (stdlib-only product code plus
  approved third-party modules pinned in `go.mod`) and pinned Core identity/
  licence/hash; `docs/DEPENDENCY-INVENTORY.md` records dependency/licence
  traceability and provenance; `static-check.log` verifies no Phase-2 code
  copying / no excluded features.
- `govulncheck ./...` -> `No vulnerabilities found`; `go mod verify` clean;
  `npm audit --omit=dev` -> 0 vulnerabilities (`govulncheck.log`,
  `dependency-audit.log`).
- No private signing key, dev server assets, source maps, node_modules, test
  credentials or secrets in bundle/evidence; public key only copied. Private
  key stays outside repository/evidence under disposable campaign temp storage.
- Offline signed bundle install/upgrade/rollback/uninstall tested on four
  distro matrix; M11.1→M13 upgrade uses new bundle helper and verifies
  signature/Core/units/platform before mutation.

## 3. Production signing ceremony status

- **Production ceremony: NOT EXECUTED (owner-controlled).** M13 performed a
  complete rehearsal with a disposable Ed25519 campaign key outside the
  repository and documented the production procedure/inputs in
  `implementation/docs/release-ceremony.md`.
- Owner must: generate/custody production private key offline (never commit/
  log), rebuild from final clean commit twice and compare hashes, sign/verify
  target channel artifacts, publish public key out-of-band, record source
  commit/artifact hashes/public-key fingerprint, and approve release/publishing
  outside this campaign. No tag/release was created or modified; tags
  `v1.0.0-m11`, `v1.0.0-m11.1` remain unchanged.

## 4. M13 candidate artifact metadata (disposable campaign key)

- v1 standalone `1.0.0-m13`: source `a9b4d17...`, dirty=false, manifest
  `cd8ae874...`, tar `ba6aea03...`; disposable public key SHA-256
  `7a2f7b2a088da08b45f3d0e28c793cf4b7c687a8e3c60222247b7a9f19c8b03f`.
- v2 standalone `1.0.0-m13.1`: source `a9b4d17...`, dirty=false, manifest
  `0c0d34ef...`, tar `f977d416...`.
- Agent-only v1/v2: `h2mp-agent-1.0.0-m13` manifest `93d81bd8...`/tar
  `1ffb2edf...`; `1.0.0-m13.1` manifest `769558af...`/tar `ad5e6f52...`
  (same source commit, disposable key).
- Small metadata copies are under `research/m13-evidence/final-verification/artifacts/`;
  binaries/tar/private keys are not committed.
