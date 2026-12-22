# Publication Evidence — H2MP GitHub Repository, Identity Migration and M11 Release

Date: 2026-12-22. All evidence in this directory was produced from the rewritten
H2MP repository and the final rebuilt release. No production server, DNS,
firewall, certificate or ACME CA was modified or contacted.

## Result summary

- **GitHub account verified:** `AhmadGolbooee` (user ID `33035832`); verified
  primary email `golbouei@gmail.com`; source token resolved only from the
  `golbouei_github_token` entry of `D:\.env` (never printed or committed;
  the other GitHub-looking entry authenticated HTTP 403 and was not used).
- **Repository:** <https://github.com/AhmadGolbooee/h2mp> — **Public** (created
  Private initially; the owner made it public on 2026-12-22, final visibility
  confirmed Public), default branch `master`, owner `AhmadGolbooee`.
- **Branches/tags:** `master` and annotated tag `v1.0.0-m11` (tag target
  rewritten source commit `88eaf677b912970e1abe0bd20bc9f1850ad5d64e`; no
  backup/temp refs pushed).
- **Identity migration:** all 73 pre-existing reachable commits rewritten from
  `Delta-Kronecker <your-email@example.com>` to author/committer
  `AhmadGolbooee <golbouei@gmail.com>`; trees, messages, timestamps and parent
  relationships verified identical; mapping in
  `research/git-history-rewrite-map.csv`; backup bundle outside the project at
  `C:\Users\X\h2mp-publication-backup-20261222\original-history.bundle`
  (`git bundle verify`: complete history, not pushed). New commits also use the
  repository-local verified identity; global Git identity unchanged.
- **Release:** `v1.0.0-m11` — <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m11>
  (prerelease=true, draft=false), built clean from rewritten commit
  `88eaf677b912970e1abe0bd20bc9f1850ad5d64e`, `dirty=false`, build date
  `2026-12-22T01:37:31Z`.
  - **Manifest SHA-256:** `26d24390b2802dadb173185093d9702d8a2a34905716a6e8802119c9d5d48f45`
  - **Tar.gz SHA-256:** `927decac21b8e6d946bf35d64350bd49d1005e41ace46b01d8b109130e3cf361`
  - **Pinned Core:** Hysteria 2 v2.14.1, commit
    `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256
    `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size
    `25313440`.
  - **Ed25519 test signing identity public key (raw hex):**
    `b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`
  - **Public-key fingerprint:**
    `SHA256:ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206`
    (raw 32-byte key); `public.key` file SHA-256
    `80f8ab8dc54a9857e35e8b2f7cad25dd2d5c06d591c8210e479068662083df51`.
  - **Release signing limitation:** existing M11 Ed25519 test identity, not a
    production HSM/offline ceremony key (G-D10/M13 open); annotated Git tag is
    not GPG-signed (no approved GPG key), while release manifest/signature
    assets are Ed25519 signed and verified.
- **Release assets (10, uploaded and digest-verified):** tar.gz, manifest.json,
  manifest.sig, public.key, SHA256SUMS, sbom.json, BUILD-INFO.txt,
  DEPENDENCY-INVENTORY.md, RELEASE-NOTES.md, release-assets.sha256. GitHub API
  asset digests match local SHA-256 values (`logs/github-release-verify.json`).
- **Release reproducibility:** two clean builds into separate output dirs
  matched byte-for-byte (`DIFFERENCES=0`, all artifacts + manifest + signature
  + tar.gz; `logs/release-reproducibility.log`).
- **Remote asset verification:** downloaded uploaded tar.gz from GitHub API,
  SHA-256 matched, extracted and independently verified with pinned key:
  `logs/remote-release-asset-verification.log` PASS.
- **Secret scan:** no actual `.env` token value, signing key seed, GitHub/AWS/JWT
  token or private key in working tree or reachable history
  (`logs/secret-scan-final.log`); `.env`/key/database/backup ignore checks pass.
- **Deployment wrappers test:** `logs/server-deployment-tests.log`
  (`SERVER DEPLOYMENT TESTS: PASS=23 FAIL=0`), including invalid signature,
  tampered/missing/wrong-version/wrong-platform/wrong-Core release rejection,
  platform/dependency/permission rejection, fresh/repeated/interrupted install,
  CLI login/change-password/doctor, backup/upgrade/explicit rollback, default
  uninstall retention/reinstall and purge cleanup.
- **Live public release download test:** `logs/public-release-download-test.log`
  PASS — wrapper downloaded the real public GitHub release asset without any
  credential, extracted and verified it (no host mutation).
- **Full M11 operational regression on final release:**
  `logs/m11-linux-tests.log` PASS; individual logs under `logs/m11-evidence/`
  include Linux tests, PostgreSQL 16.2 contracts, root netns firewall, real
  pinned Core hopping E2E, installed standalone E2E, Playwright 5/5, actual WSL
  reboot persistence with real Core echo.

## Evidence files

| Path | Purpose |
|---|---|
| `logs/release-build-a.log`, `logs/release-build-b.log` | Two clean reproducible builds of rewritten commit `88eaf67` |
| `logs/release-reproducibility.log` | All-file byte comparison; `DIFFERENCES=0`; manifest/tar hashes |
| `release/` | Small release evidence (manifest, manifest.sig, public.key, SHA256SUMS, sbom.json, BUILD-INFO.txt, DEPENDENCY-INVENTORY.md, RELEASE-NOTES.md) — no private keys/binaries |
| `release-assets.sha256` | Local SHA-256 checksums for release assets |
| `github-release-body.md` | Published GitHub Release description |
| `logs/github-repo-create.json`, `logs/github-repo-verify.json` | Repository creation/final visibility/default branch API evidence (`private:false`, `visibility:public` per owner) |
| `logs/github-refs-verify.json`, `logs/github-commits-verify.json` | Remote refs and commit author association (`AhmadGolbooee`) evidence |
| `logs/github-release-create.json`, `logs/github-release-verify.json`, `logs/github-release-assets-list.json`, `logs/github-release-assets-upload.json`, `logs/github-release-patch-response.json` | GitHub Release metadata/10 assets/digests/body update |
| `logs/git-push-master.log`, `logs/git-push-tag.log` | Push output (no tokens; authentication material was temporary askpass outside repo and removed) |
| `logs/remote-release-asset-verification.log` | Downloaded GitHub release tar extraction + pinned-key verification PASS |
| `logs/public-release-download-test.log` | Wrapper live public GitHub release download + verify-only PASS (no credential) |
| `logs/server-deployment-tests.log` | 23 deployment wrapper tests PASS=23 FAIL=0 |
| `logs/script-validation.log` | `bash -n`, Python compile, verifier on extracted bundle, ShellCheck unavailable note |
| `logs/secret-scan-prepublication.log`, `logs/secret-scan-final.log` | Secret scan outputs (values never printed) |
| `logs/gofmt.log`, `logs/go-vet.log`, `logs/go-test-windows.log`, `logs/go-test-race.log`, `logs/static-check.log`, `logs/ci-windows.log` | Go/static/CI evidence; race NOT VERIFIED (no GCC/CGO) |
| `logs/frontend-*.log` | Frontend typecheck/lint/Vitest 23 tests/build PASS |
| `logs/m11-linux-tests.log`, `logs/m11-evidence/` | Full M11 Linux operational regression, Playwright, reboot persistence logs |

## Reproduction / verification commands

- Git rewrite verification:
  `research/git-history-rewrite-map.csv`, `research/github-publication-report.md`.
- Release verification:
  `python3 scripts/lib/verify-release.py --bundle <extracted-bundle>
  --public-key-hex b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3
  --expected-version 1.0.0-m11`
- Deployment wrapper tests (disposable WSL2 root):
  `research/publication-evidence/run_server_deploy_tests.sh <final.tar.gz>
  <disposable-signing.key> <release-tool-linux>`.
- Full M11 operational harness:
  `implementation/scripts/m11-linux-tests.ps1 -BundleTar <final.tar.gz>
  -PublicKey <public.key> -SigningKey <disposable.key>`.
