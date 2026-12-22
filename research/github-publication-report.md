# GitHub Publication Report — H2MP

Date: 2026-12-22. This task published the existing M0–M11 H2MP project to
GitHub, migrated Git identities, rebuilt and published the M11 release, and
prepared/tested standalone Linux server deployment wrappers. **M12 and M13 were
not started** (remain unauthorized).

## 1. Verified GitHub identity

- Authenticated account (GitHub API `GET /user`): **`AhmadGolbooee`**
  (user ID `33035832`).
- Credential source: selected `golbouei_github_token` from `D:\.env` after
  parsing line-by-line and checking candidates without printing values.
  `SO0SIS_github_token` returned HTTP 403 and was not used; `codeberg_delta`
  is not a GitHub token. Token never printed, never placed in argv/URL/git
  config/project files/logs; temporary curl config/askpass/token files were
  removed. Token scopes include `repo`, `user`, `workflow`, etc.; no permission
  broadening performed.
- **Verified email association:** `golbouei@gmail.com` returned by
  `/user/emails` with `verified=true`, `primary=true`, `visibility=private`.

## 2. Git history rewrite summary

- Original repository `D:\Project\hy`: 1 branch `master`, **73 commits**
  reachable from `master` (no tags, no remotes, no submodules, no signed
  commits; `repositories/` external clones ignored by `.git/info/exclude`).
- Original identity on all 73 commits: author/committer
  `Delta-Kronecker <your-email@example.com>`.
- Backup before rewrite (outside project, never pushed):
  `C:\Users\X\h2mp-publication-backup-20261222\original-history.bundle`
  (`git bundle verify`: okay, complete history; refs `HEAD` and
  `refs/heads/master` at `660c6255e406ad8d3250a71e24d7380fd057e788`; original
  refs/commit list saved alongside in `original-refs.txt`/`original-commits.tsv`).
- Rewrite method: `git filter-repo --force --commit-callback ...` setting
  author/committer name/email to `AhmadGolbooee <golbouei@gmail.com>` for every
  reachable commit, preserving trees, full commit messages, author/committer
  timestamps/timezones, ordering and parent relationships.
- **Counts:** original reachable commits **73**; rewritten commits **73**
  before new publication commits. Complete mapping:
  `research/git-history-rewrite-map.csv` (original SHA, rewritten SHA, original/
  rewritten author+committer metadata, timestamps, parent mapping, subject).
- **Verification:** script compared every old/new pair via full `git cat-file
  commit` trees, messages, timestamps, parent mapping and identity:
  `ROWS=73 ERRORS=0`. Every reachable commit now has author and committer
  `AhmadGolbooee <golbouei@gmail.com>`.
- No existing tags/signatures needed preservation; a new annotated tag
  `v1.0.0-m11` was created at rewritten source commit `88eaf67` (tag not
  GPG-signed; no approved GPG signing key exists; release manifest is Ed25519
  signed instead—no replacement signing identity invented).
- Repository-local config set to `user.name=AhmadGolbooee`,
  `user.email=golbouei@gmail.com`; global Git identity untouched
  (`Delta-Kronecker <your-email@example.com>`).
- Historical reports retain pre-rewrite commit identifiers as historical
  provenance; addenda in `research/m11-completion-report.md`,
  `research/progress.md`, `research/m11-evidence/README.md` and
  `implementation/docs/release-notes-m11.md`/`provenance-and-dependencies.md`
  document the rewrite and point to the new active release evidence.
- Existing untracked approved M2 fast-verification evidence was preserved
  externally during rewrite, restored and committed in the published history.

## 3. GitHub repository

- **URL:** <https://github.com/AhmadGolbooee/h2mp>
- **Owner:** `AhmadGolbooee`; **name:** `h2mp`.
- **Visibility:** **Public** — repository was created **Private** initially per
  default policy; the owner explicitly made the repository public on
  2026-12-22. Final API verification: `private=false`, `visibility=public`.
  Documentation/scripts were updated for public release downloads (no
  credential required; optional least-privilege read-only token fallback kept
  for private forks/mirrors). No secrets exist in repository/history.
- **Default branch:** `master`.
- **Branches pushed:** `master` only. **Tags pushed:** `v1.0.0-m11` only
  (annotated tag object `4db8cff37fc36ac698ef5e562f2c9cd26ddb09c3` → commit
  `88eaf677b912970e1abe0bd20bc9f1850ad5d64e`). No backup/temp/unrelated refs
  pushed.
- Remote refs verified via GitHub API: `refs/heads/master` (contains all
  publication/evidence commits; final branch HEAD includes this report commit)
  and `refs/tags/v1.0.0-m11`; remote HEAD matches local `master`.
- GitHub commit association verified where indexed: API commits show
  `author.login=AhmadGolbooee` and commit author/committer
  `AhmadGolbooee <golbouei@gmail.com>` (e.g., `011d9b8`, `88eaf67`, `b6a52a4`,
  `6413987`, `630bcf9`, `f0c41cc`, ...).
- README visible at repository root; `.gitignore`/`.gitattributes` present;
  no unnecessary Actions workflows or third-party CI dependencies added.
- Secret review: token not committed, `.env` not tracked in any history blob,
  private signing key not committed, no production secrets/private
  certificates/database/recovery archives in tree/history.

## 4. Rebuilt M11 release

- **Version:** `1.0.0-m11`; **tag:** `v1.0.0-m11`; **source commit:**
  `88eaf677b912970e1abe0bd20bc9f1850ad5d64e` (clean rewritten tree,
  `dirty=false`); build date `2026-12-22T01:37:31Z`.
- **URL:** <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m11>
  (GitHub release ID `492130411`; `draft=false`, `prerelease=true` because M11
  is a standalone candidate and M13 hardening is not complete; `make_latest`
  not forced).
- **Release signing identity:** existing M11 Ed25519 test signing identity
  (not a new identity; not production ceremony G-D10/M13). Private key remains
  outside repository/release assets:
  `%TEMP%\h2mp-m11-testkey\release-signing.key` (matching `public.key` verified).
  Public key raw hex:
  `b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`.
  **Fingerprint:** `SHA256:ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206`
  (raw 32-byte public key); `public.key` file SHA-256
  `80f8ab8dc54a9857e35e8b2f7cad25dd2d5c06d591c8210e479068662083df51`.
- **Manifest signature verification:** PASS locally (OpenSSL 3 Ed25519 with
  pinned key) and after downloading uploaded release tar.gz and extracting
  (`logs/remote-release-asset-verification.log`).
- **Reproducibility comparison:** two independent clean builds into separate
  output directories matched for every file, manifest, signature and tar.gz:
  `DIFFERENCES=0`.
  - **Manifest SHA-256:** `26d24390b2802dadb173185093d9702d8a2a34905716a6e8802119c9d5d48f45`
  - **Tar.gz SHA-256:** `927decac21b8e6d946bf35d64350bd49d1005e41ace46b01d8b109130e3cf361`
  - Core hash/size pinned unchanged; BUILD-INFO `dirty=false`; SBOM/version/
    commit match manifest; embedded frontend is inside verified binaries.
- **Release assets (10, uploaded, state=uploaded, GitHub digests match local):**

| Asset | SHA-256 |
|---|---|
| `h2mp-1.0.0-m11-linux-amd64.tar.gz` | `927decac21b8e6d946bf35d64350bd49d1005e41ace46b01d8b109130e3cf361` |
| `manifest.json` | `26d24390b2802dadb173185093d9702d8a2a34905716a6e8802119c9d5d48f45` |
| `manifest.sig` | `60ec98d0436ff89492911da0fd1dad330df749f01e53d3bfdc3f2f7e82cc92f0` |
| `public.key` | `80f8ab8dc54a9857e35e8b2f7cad25dd2d5c06d591c8210e479068662083df51` |
| `SHA256SUMS` | `96aab71eeb2da91758ac57ce698e303a8c0b2e8680a516636643362470129c01` |
| `sbom.json` | `ac749f47cfea50bfe16a993e819e435a595c53f1186704521ace96ded785ca3b` |
| `BUILD-INFO.txt` | `f9e9579f4e5c05057df50a7839dfd6943e8177342268e109231b0aed778d89f5` |
| `DEPENDENCY-INVENTORY.md` | `d02a82657b45365fc7759ed68d30f27251b161ae01dbc3e273be6180ca96b2a1` |
| `RELEASE-NOTES.md` | `24d7fd542cd4c0268ad737af9ff7a4989c93a9c408ddc75586e8bfbce9eefcb2` |
| `release-assets.sha256` | `ac86d02c02e98ed4f816ff5e18ecbcc518288a0a896cb53611fbc3942e0cd3b5` |

No private signing key, master key, recovery key, `.env`, production credential,
private certificate, database or backup archive is published. Old pre-rewrite
release artifact was not uploaded.

## 5. Deployment script inventory and tests

- `scripts/install-server.sh` — platform/dependency/disk/root checks, downloads
  approved release asset (public needs no token; optional hidden/env read-only
  token for private mirrors), tar safety validation, pinned Ed25519 + artifact/
  Core/version/SHA256SUMS/BUILD-INFO/SBOM verification before executing bundle,
  calls approved `h2mp-helper install` lifecycle, verifies health/units/sockets/
  loopback panel/doctor, delivers one-time secret root-only `0600` (never prints).
- `scripts/upgrade-server.sh` — verified upgrade + encrypted pre-upgrade
  backup/snapshot/automatic rollback; explicit `--rollback` requires backup,
  snapshot and `--confirm`.
- `scripts/doctor-server.sh` — helper doctor + unit/loopback health wrapper.
- `scripts/backup-server.sh` — encrypted manual backup via existing CLI/API
  with recovery key via env/fd/hidden prompt only.
- `scripts/lib/common.sh`, `scripts/lib/verify-release.py` — shared safe
  download/platform/dependency/verification glue (OpenSSL 3 Ed25519).
- `README.md` — project overview, evidence-based platform requirements,
  installation/first-run, SSH tunnel panel access (`ssh -L 18080:127.0.0.1:8080
  USER@SERVER`), CLI/operations/troubleshooting/known limitations/signature
  material/private-token guidance for private forks.
- `docs/deployment/standalone-server.md` — detailed consistent runbook.
- `.gitignore` / `.gitattributes` — publication secret/build hygiene and line
  endings.

**Test results:** see `research/server-deployment-test-report.md` and
`research/publication-evidence/README.md`. Key results: deployment wrapper suite
**PASS=23 FAIL=0**; live public GitHub Release download + verify-only **PASS**
without credential; full M11 Linux operational regression **M11 LINUX TESTS:
PASS** (Linux/PostgreSQL/firewall/Core hopping/installed E2E/Playwright 5/5/
actual WSL reboot persistence + real Core echo); Go/static/CI/frontend PASS;
`go test -race` **NOT VERIFIED** (no gcc/CGO); ShellCheck unavailable in WSL.

## 6. Security findings

- Secret scan (working tree + all reachable history + all new commits, values
  never printed): 0 actual `.env` token values, 0 signing key seeds, 0 GitHub/
  AWS/JWT token patterns, 0 private-key material. Pattern matches are the
  documented `-----BEGIN PRIVATE KEY-----` placeholder in the Certificates
  import UI and reports quoting it; tracked `.key` files are only the intended
  public verification keys.
- `.env`/private keys/databases/`.h2mpbak`/recovery material excluded by root
  `.gitignore`; `git check-ignore` verified. No `.env` ever tracked.
- GitHub token never placed in argv/URL/git config/logs/repo; temporary
  auth/askpass files removed. Publication token not used on WSL/server;
  install/upgrade scripts never require a write token.
- No production server contacted; all install/deployment tests ran in
  disposable WSL2 root environment and reset afterward.
- Observed/recorded limitations: repository created Private then owner made it
  Public (final visibility Public confirmed); tag is annotated but not
  GPG-signed; existing M11 test signing key used (not production ceremony);
  public release download tested live, private-token fallback branch not live
  tested while public.

## 7. Tests not executed / remaining limitations

- `go test -race ./...`: **NOT VERIFIED** (gcc/CGO unavailable; `runtime/cgo`
  build failure).
- ShellCheck: **NOT VERIFIED** (component not installed in WSL); `bash -n` +
  runtime/negative tests passed.
- Bare-metal/VPS deployment, real production server, production DNS/firewall/
  certificate changes: **NOT EXECUTED** (no server host/authorization); M11
  executable platform evidence remains Ubuntu 24.04 amd64 WSL2 only.
- Public ACME staging/production issuance: **NOT VERIFIED**; DNS-01:
  **BLOCKED** (G-B16/OQ-19); panel TLS runtime/ACME **DEFERRED** (loopback
  panel + SSH tunnel only; no public plaintext panel).
- Full-node/PostgreSQL DR: **NOT IMPLEMENTED/CLAIMED**; local SQLite restore +
  clean-host re-materialization only.
- Production release signing key ceremony/custody: **NOT DONE** (G-D10/M13);
  existing M11 test Ed25519 key used and documented.
- M12 remote Agent/mTLS/multi-server and M13 final hardening/conformance/
  performance/pen-test/disk-fill gates: **NOT IMPLEMENTED / NOT AUTHORIZED**.

## 8. Git commits created during this task

On top of rewritten M11 history (all author/committer
`AhmadGolbooee <golbouei@gmail.com>`):

- `6413987e48eba0516abb4e20cd6d57320c17484f` — preserve pre-rewrite evidence /
  M2 files and record identity migration (preflight, secret scan, rewrite map)
- `b6a52a409e0454e2b2f1970fd0b32e02cedfea2d` — README, deployment scripts,
  docs, `.gitignore`/`.gitattributes`, release notes/provenance
- `88eaf677b912970e1abe0bd20bc9f1850ad5d64e` — deploy script fixes (source
  commit/tag target for rebuilt `v1.0.0-m11` release)
- `011d9b86520e2b13a93052fe839b48d1a5557c4c` — post-rewrite release evidence,
  deployment test report, logs, documentation addenda
- `f3ffabd8ac88901d19047601d84697b9e893e3c1` — final publication report/evidence,
  public-download wrapper support, README/deployment visibility updates and
  final verification logs (remote `master` verified at this commit with GitHub
  author login `AhmadGolbooee`; repository Public; 10 release assets verified)
- Final hash-record follow-up commit records this publication state on `master`;
  tag `v1.0.0-m11` remains fixed at source commit `88eaf677b912970e1abe0bd20bc9f1850ad5d64e`.

**Scope confirmation:** GitHub publication, identity migration, M11 release
rebuild/publication, deployment scripts/docs, disposable testing, reports and
evidence are complete. **M12 and M13 were not started.** No production server
deployment was performed; await further explicit instructions for any real
server deployment or additional milestone.
