# GitHub Publication Preflight — H2MP

Date: 2026-12-22 (Asia/Tehran). Repository: `D:\Project\hy`.
Status: **PROCEED** — GitHub identity/email verified, target repository is
available, history can be safely backed up, existing M11 test signing identity
is available outside the repository, and no actual secret was found in
reachable history. No history rewrite or publication has occurred at the time
this report was written.

## 1. Repository root and current state

- **Actual repository root:** `D:\Project\hy` (`git rev-parse --show-toplevel`
  → `D:/Project/hy`).
- **Application root:** `implementation/`; research/evidence under `research/`;
  architecture/analysis/validation material at repository root.
- **Current branch:** `master` (single local branch; no other local/remote
  branches).
- **HEAD:** `660c6255e406ad8d3250a71e24d7380fd057e788` (`M11: record final
  evidence commit hash`), 2026-12-22.
- **Commit count (all reachable refs):** 73 commits; single linear history
  from M0 baseline `0548e7b` through M11 final `660c625`.
- **Tags:** none.
- **Remotes:** none (`git remote -v` empty).
- **Reachable refs:** `refs/heads/master` only.
- **Unique existing commit identity:** `Delta-Kronecker
  <your-email@example.com>` for both author and committer; all 73 commits are
  unsigned (`%G? = N`). No commit signature or annotated tag needs
  preservation.
- **Submodules:** none (`.gitmodules` absent). Nested clones under
  `repositories/` are excluded by `.git/info/exclude` and **not tracked**;
  they will not be published.
- **Signing configuration:** repository-local config has no `user.name`,
  `user.email`, signing key or `commit.gpgsign`; global Git identity is
  `Delta-Kronecker <your-email@example.com>` with no global signing key. Per
  task requirements the repository-local identity will be set to
  `AhmadGolbooee <golbouei@gmail.com>` and global Git config will not be
  changed.

## 2. Working-tree state

- Tracked working tree is clean (no modified/staged files).
- Untracked, unignored files:
  - `research/m2-fast-verification-report.md` (24,228 bytes)
  - `research/m2-fast-verification-evidence/{README.md,gcc-check.log,go-test-race.log,gofmt-vet.log,idempotency-scope-probe.log,targeted-go-tests.log}` (5,094 bytes total)
- Classification: these are approved M2 project research/verification evidence
  preserved untouched during M0–M11, not unrelated modifications. They will
  not be discarded: they are copied to the external publication backup while
  history is rewritten, then restored and committed to the published history
  with the new verified identity.
- New reports created by this task (`research/github-publication-preflight.md`,
  `research/github-secret-scan-report.md`) are likewise preserved externally
  during the identity rewrite and restored/committed afterward so the rewrite
  itself runs on a clean working tree.
- Ignored local content (`repositories/` = external cloned research
  repositories, ~1.1 GB; `implementation/dist/`, `web/node_modules/`,
  `web/test-results/`) is not tracked and is excluded from publication.
- No local changes will be discarded.

## 3. Existing release and artifacts

- **Approved version:** `1.0.0-m11` (release tag convention to be created:
  `v1.0.0-m11`; no existing tags/releases).
- **Existing release artifacts:** `implementation/dist/release/h2mp-1.0.0-m11-linux-amd64/`
  and `.tar.gz`, built from commit
  `d00ba3a74aa190aa8135e97e7cb152c59e1f0539` (before history rewrite) with
  manifest SHA-256
  `cd1350836138d976db38f2b007d32541e52211538f1fd247a4dc5b1d1768382d`
  and tar.gz SHA-256
  `c4f22f9d74a08084e9b8d2ad1ad746a959807315f205905bba19a4de8b64faaf`.
- **Old artifact handling:** these old artifacts reference the pre-rewrite
  commit and will **not** be uploaded to GitHub as the rewritten release. After
  history rewrite and all publication changes, the M11 release will be rebuilt
  from the new clean HEAD/rewritten commit using the existing
  `scripts/release-build.ps1` tooling and verified twice before publication.
- **Existing release evidence:** `research/m11-evidence/release/` contains small
  manifest/signature/public-key/SHA256SUMS/SBOM/BUILD-INFO/docs evidence;
  private key/binaries are not tracked.
- **M0–M11 documentation/evidence:** present under `implementation/docs/`,
  `research/m0-*`…`research/m11-*`, `architecture/`, `analysis/`, `comparison/`,
  `security-audit/`, `validation-poc/`, `tests/`.

## 4. Release signing identity availability

- **Existing M11 Ed25519 test signing key:** located outside the repository at
  `%TEMP%\h2mp-m11-testkey\release-signing.key` (65-byte hex seed file;
  content never printed/committed).
- Matching public key: `research/m11-evidence/release/public.key` (65-byte
  file, hex `b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`).
- **Public-key fingerprint:** `SHA256:ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206`
  (SHA-256 of the 32-byte raw Ed25519 public key);
  `public.key` file SHA-256
  `80f8ab8dc54a9857e35e8b2f7cad25dd2d5c06d591c8210e479068662083df51`.
- Private key matches the public key and the M11 evidence key; it remains
  outside the repository/release assets. **Limitation:** this is the existing
  M11 disposable/test signing identity used for M11 verification, not a
  production HSM/offline ceremony key (G-D10/M13 remains open). The rebuilt
  release will accurately state this signing identity and publish only the
  public key/signature/manifest; no new signing identity will be generated
  silently.

## 5. Existing installation/upgrade infrastructure

- `implementation/scripts/release-build.ps1` / `release-build.sh` and
  `scripts/release-tool` produce/verify/sign deterministic bundles.
- `h2mp-helper install|upgrade|uninstall|doctor`, `h2mp backup|restore|update`
  and standalone docs exist (`implementation/docs/standalone-installation.md`,
  `first-run-setup.md`, `standalone-configuration.md`, `service-lifecycle.md`,
  `upgrade-and-rollback.md`, `backup-and-recovery.md`, `troubleshooting.md`,
  `platform-support.md`, `release-artifacts.md`, `release-notes-m11.md`).
- Missing publication deliverables to add after rewrite: root `README.md`,
  root `.gitignore`/`.gitattributes`, `docs/deployment/standalone-server.md`,
  `scripts/install-server.sh`, `scripts/upgrade-server.sh`,
  `scripts/doctor-server.sh`, `scripts/backup-server.sh` (reusing existing
  signed-bundle `h2mp-helper` lifecycle, no duplicate installer logic).

## 6. GitHub authentication verification

- Token source: `D:\.env` parsed safely per line; no token printed or placed in
  command-line arguments/git config/remote URLs/project files.
- `.env` key names found: `SO0SIS_github_token`, `golbouei_github_token`,
  `codeberg_delta` (values not displayed). The two GitHub-looking values are
  distinct; identity was resolved by authenticating each candidate via the
  GitHub API without revealing values:
  - `golbouei_github_token` → HTTP 200, **login `AhmadGolbooee`**, user ID
    `33035832`. Selected for this task.
  - `SO0SIS_github_token` → HTTP 403; not used.
- Token scopes observed (`x-oauth-scopes`): includes `repo`, `user`,
  `admin:org`, `workflow`, `write:packages`, `delete_repo`, etc. Sufficient for
  repository creation, push, and GitHub Release/asset publication; no
  permission broadening will be performed.
- **Verified email:** `golbouei@gmail.com` present in `/user/emails` with
  `verified=true`, `primary=true`, visibility private.
- **Target repository availability:**
  - `AhmadGolbooee/h2mp` → HTTP 404 (does not exist; available).
  - `AhmadGolbooee/h2mp-standalone` → HTTP 404 (alternative also available).
  - Plan: create `AhmadGolbooee/h2mp` as **Private**, default branch `master`,
    description referencing H2MP Standalone (Mode A) release M11. No
    unrelated remote content exists; no force-push over unrelated content.

## 7. Secret-scan status

- Full current tree + all reachable git blobs scanned for actual `.env` token
  values (including the selected GitHub token), the M11 test signing key seed,
  private-key PEM blocks, GitHub token patterns, AWS keys and JWT-like values;
  filenames and historical `.env`/key filenames checked.
- Result: **0 actual secret hits**. Pattern hits are benign placeholder text
  (`-----BEGIN PRIVATE KEY-----` placeholder in the Certificates import UI and
  embedded build), classified as documented dummy/UI text. Only tracked
  `*.key` file is the intended public release key
  `research/m11-evidence/release/public.key`; it is a public key.
- Detailed report: `research/github-secret-scan-report.md`.
- Root `.gitignore`/`.gitattributes` will be added before publication to
  exclude `.env`, private keys, databases, backups, recovery material and
  build outputs at repository root (existing `implementation/.gitignore`
  covers build outputs and frontend test artifacts).

## 8. Publication plan

1. Preserve preflight/secret reports and untracked M2 evidence externally;
   confirm clean tracked/untracked working tree (ignored local clones/dist/
   node_modules excluded).
2. Create a complete `git bundle` of `master` (all refs/objects) outside the
   project, verify with `git bundle verify`/`list-heads`; record original refs
   and HEAD.
3. Rewrite every reachable commit identity to name/email
   `AhmadGolbooee <golbouei@gmail.com>` for author and committer using
   `git filter-repo` (preserving messages, timestamps, trees, ordering and
   parent relationships). Record original→rewritten mapping and verify all
   commits. Set repository-local `user.name`/`user.email`; never change global
   Git identity.
4. Restore preserved reports/M2 evidence; write `research/git-history-rewrite-map.csv`
   and publication/secret reports. Add root `README.md`, `.gitignore`,
   `.gitattributes`, `docs/deployment/standalone-server.md`, standalone server
   wrapper scripts (reusing `h2mp-helper` lifecycle) and updated release
   notes/provenance; commit with verified local identity.
5. Add/execute tests for server scripts/release verification in disposable
   WSL2 Ubuntu 24.04 amd64 environment (no production server contact), record
   logs/evidence.
6. Rebuild M11 release from clean rewritten HEAD using existing release tooling
   and existing Ed25519 identity; run two independent clean builds and compare
   all hashes/manifests/SBOM/build info/Core/signature. Tag `v1.0.0-m11`.
7. Create Private `AhmadGolbooee/h2mp` repository via API using process-env
   token, push `master` and `v1.0.0-m11` (no backup/temp refs), create GitHub
   Release with verified assets, verify remote refs/identity/files.
8. Produce `research/github-publication-report.md`,
   `research/server-deployment-test-report.md`, `research/publication-evidence/README.md`
   and final report. Clear process credentials; never commit `.env`, private
   key, master key, recovery key or production credentials.

## 9. Risks and blockers

- **Resolved:** GitHub identity/email verified; repository name available;
  existing test signing key located and matching public key; no actual secret
  found in history; no existing remote/tags/releases to conflict with.
- **Limitations to state honestly:** M11 platform verification remains Ubuntu
  24.04 amd64 under WSL2 only (not bare-metal VPS verified); `go test -race`
  NOT VERIFIED (no GCC/CGO); public ACME staging NOT VERIFIED; DNS-01 BLOCKED;
  panel TLS runtime/ACME deferred; full-node DR not claimed; M12/M13 not
  authorized/implemented; existing release key is the M11 test identity, not a
  production key ceremony. Repo is created Private; GitHub commit-email
  association may take time to index (email is verified primary on the
  account).
- **No stop condition currently triggered.** Proceed with backup and identity
  rewrite only after this preflight and external preservation.
