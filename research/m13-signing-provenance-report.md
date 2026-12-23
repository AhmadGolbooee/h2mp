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
  `a9b4d17c5ed9d0ba0b818b094913c98ed26fb29d` (production code; final candidate rebuild from docs commit `937b7f1dbef1f37273fb0afdade11c47d27de1ae`, identical production Go code), build date
  `2026-12-23T00:00:00Z`, `dirty=false`.
- Reproducibility: two clean standalone builds into separate output roots had
  0 differences across all files; identical manifest and tar hashes
  (`reproducibility.log`, final candidate v1 manifest
  `19f6fa0c4812db5064fffae63099f72649426f75858eb40f6ee838cbcf8a4198`, tar
  `ec01f6f95b11968e4e6e47458bd70f3a4bc54f2f6d49839de17b909d901de378`; v2
  manifest `f325648bcd42706c38d587a607860c8386a572afab49a18989f2a25e8ea3447f`,
  tar `eb49db7d5f593f23d35fbf7a87c66940eb2ab431adde23427dfd796890ec53fd`).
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

- v1 standalone `1.0.0-m13`: final build source `937b7f1...` (production code same as a9b4d17), dirty=false, manifest
  `19f6fa0c4812db5064fffae63099f72649426f75858eb40f6ee838cbcf8a4198`, tar `ec01f6f95b11968e4e6e47458bd70f3a4bc54f2f6d49839de17b909d901de378`; disposable public key SHA-256
  `7a2f7b2a088da08b45f3d0e28c793cf4b7c687a8e3c60222247b7a9f19c8b03f`.
- v2 standalone `1.0.0-m13.1`: source `937b7f1...`, dirty=false, manifest
  `f325648bcd42706c38d587a607860c8386a572afab49a18989f2a25e8ea3447f`, tar `eb49db7d5f593f23d35fbf7a87c66940eb2ab431adde23427dfd796890ec53fd`.
- Agent-only v1/v2: `h2mp-agent-1.0.0-m13` manifest `65433839746c81c8ddd1dddfbe8b6c21813504de340639a2c185978fd75e26a1`/tar
  `19919d7c5da00f7995ae5f2b46989eb078994466b69d71c44606e9961a31ae71`; `1.0.0-m13.1` manifest `0e3242081e43535c952cd74c46e1dd41e008bb63b35ac18cccc884f8f57a205e`/tar `c9dd6b9c8582fc61c4c936fba4f0cda11ed6b6ff838a9a46c7f398948f0ef64d`
  (same source commit, disposable key).
- Small metadata copies are under `research/m13-evidence/final-verification/artifacts/`;
  binaries/tar/private keys are not committed.
