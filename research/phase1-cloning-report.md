# Phase 1 — Cloning and Verification Report

- **Date:** 2026-12-19
- **Workspace:** `D:\Project\hy`
- **Task:** clone and verify the 19 approved repositories (full history), produce inventory and lineage records, stop before any source-code analysis.
- **Result:** **18 of 19 repositories cloned and verified; 1 failed (#14 `Ptechgithub/hysteria-install` — HTTP 404, no redirect).**

Related deliverables: `research/repository-inventory.md`, `research/repository-inventory.json`, `research/fork-and-lineage-report.md`, `research/progress.md`.

## 1. Constraints observed

| Rule | Status |
|---|---|
| Full history (no shallow clones) | Followed — `--no-single-branch`, no `--depth` |
| Preserve original contents and branches | Followed — no checkout, reset, clean, branch edit, or file edit performed on any clone |
| No execution of repository code, scripts, installers or binaries | Followed — only `git` plumbing/read commands were run |
| No dependency installation | Followed |
| No Docker / Docker Compose | Followed |
| No modification of cloned source files | Followed (see §6 for a pre-existing EOL display artifact in #5 that was left untouched) |
| Do not skip low-star projects | Followed — every listed URL was attempted regardless of popularity |
| Do not assume README claims are accurate | Followed — README statements are only recorded as attributed claims; nothing was validated as behaviour |
| Record all failures | Followed — see §5 |

The helper scripts used for cloning/metadata collection live **outside** the workspace in `C:\Users\X\AppData\Local\Temp\opencode\` (`phase1-clone.ps1`, `phase1-localmeta.ps1`, `phase1-overlap.ps1`, `phase1-inventory.ps1`, `phase1-details.ps1`). They only invoke `git` (clone + read-only queries) and GitHub REST `GET` requests. They were never placed in `repositories/` and are not part of the deliverable.

## 2. Environment

| Item | Value |
|---|---|
| OS / shell | Windows, Windows PowerShell 5.1 |
| Git | `git version 2.56.0.windows.2` |
| GitHub CLI (`gh`) | Not installed — GitHub metadata collected via unauthenticated REST API (`https://api.github.com`) with `User-Agent` header |
| Python (used only to concatenate report files) | 3.12.10 |
| Workspace state before Phase 1 | Empty (`D:\Project\hy` had 0 entries) |

## 3. Workspace layout created

```
D:\Project\hy\
├── repositories\     18 cloned repositories (full history, original contents)
├── research\         inventory, reports, raw evidence, progress notes
├── analysis\         (empty — reserved for Phase 2)
├── comparison\       (empty — reserved for Phase 3)
├── security-audit\   (empty — reserved for Phase 4)
├── architecture\     (empty — reserved for Phase 5)
├── implementation\   (empty — reserved for Phase 6+)
├── tests\            (empty — reserved for Phase 7)
└── documentation\    (empty — reserved for final deliverables)
```

All directories from the mission's workspace plan were created up front. Only `repositories/` and `research/` currently contain files, consistent with "Phase 1 only".

## 4. Procedure

### 4.1 Cloning

For each of the 19 approved URLs (in the order given), with clone directory named `<Owner>-<Repo>`:

```
git -c core.longpaths=true clone --no-single-branch <provided-url> repositories/<Owner>-<Repo>
```

- `GIT_TERMINAL_PROMPT=0` was set so a missing repo fails fast instead of hanging on credentials.
- `core.longpaths=true` avoids Windows path-length failures.
- A normal full clone fetches every branch as a remote-tracking ref (`refs/remotes/origin/*`) and all tags; the default branch is checked out. No working-tree files were edited afterwards.
- Console output of every clone is preserved in `research/clone-log.txt`.

### 4.2 Metadata collection

| Source | Fields used |
|---|---|
| GitHub REST `GET /repos/{owner}/{repo}` (18 successful, + 2 lookups for alias checks) | full_name, html_url, description, fork / parent / source, archived, default_branch, created_at, pushed_at, stars, forks, open issues, language, size_kb, licence SPDX + name, topics, homepage |
| Local `git` reads | `remote.origin.url`, `rev-parse HEAD`, `show -s --format=%cI/%s`, branches (`for-each-ref refs/heads refs/remotes refs/tags`), `rev-list --count`, root commits (`rev-list --max-parents=0`), first-commit date, tracked files (`ls-tree -r`), `git config`, `git status --porcelain`, `git fsck --connectivity-only` |
| Local git log | distinct author names, commits in last 12 / 6 months, first / last commit dates |
| Licence inspection | `LICENSE*`/`COPYING*`/`NOTICE*` files in HEAD, their first lines, plus grep of README/script headers for licence statements (only for repos lacking a licence file) |
| Blob overlap | `git ls-tree -r HEAD` blob SHA sets compared pairwise across all 18 repos (see lineage report) |

All dates in the inventory are **committer dates normalised to UTC**. `pushed_at` and `stars` are a point-in-time snapshot from 2026-12-19 and will drift.

### 4.3 Verification checks performed on every clone

1. Clone exit code 0 and directory present.
2. `git rev-parse HEAD` returns a full SHA; `git show -s` returns commit metadata.
3. `git fsck --no-progress --connectivity-only` exits 0 with no output.
4. `git status --porcelain` checked (0 entries expected).
5. `git ls-tree -r --name-only HEAD` checked for submodules (`160000` gitlinks) and `.gitattributes` checked for `filter=lfs`.
6. Remote branch refs and tags counted to confirm full-history clone.

## 5. Clone results

| Result | Count | Repositories |
|---|---|---|
| Cloned + verified | 18 | #1–#13, #15–#19 |
| **Failed** | **1** | **#14 `https://github.com/Ptechgithub/hysteria-install.git`** |

### 5.1 Failure detail — #14 `Ptechgithub/hysteria-install`

- `git clone` exit code **128**: `fatal: repository 'https://github.com/Ptechgithub/hysteria-install.git/' not found`.
- GitHub REST `GET /repos/Ptechgithub/hysteria-install` → **HTTP 404** (a renamed/transferred repo would normally resolve through the API redirect instead of 404).
- `GET /users/Ptechgithub/repos?per_page=100` → the account's public repository list contains **no** `hysteria-install` (or any similarly named Hysteria repository) as of 2026-12-19. The closest related public repo in that account is `Ptechgithub/sing-box` ("Sing-box one-click script [... Hysteria2 ...]"), which is **not** the listed repository and was therefore **not** cloned.
- A GitHub repository search for `hysteria-install` in the name did not surface any `Ptechgithub` repository (results are other owners; none substituted).
- No substitute was cloned because no replacement URL was approved. Item #14 is recorded in the inventory and JSON as `clone_status: failed`, `status: unavailable`.
- **Action requested:** provide a corrected URL for this project, or confirm it should be recorded as permanently unavailable.

## 6. Verification results

### 6.1 Per-clone verification table

| # | Clone dir | Head commit (full) | Commit date (UTC) | Subject | First commit | Authors | Commits 12m | Commits 6m | Tags | Remote branches | Tracked files | Disk (MB) | fsck | Dirty |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 6 | `0xd5f-ANY` | `ad799f543a964d7fec61399a1b67436f6298f3dd` | 2026-03-23T21:48:33Z | Simplify hysteria restore; expose wireguardData | 2026-01-22 | 1 | 100 | 0 | 39 | 6 | 179 | 3.0 | clean | 0 |
| 2 | `ClickDevTech-CELERITY-panel` | `ea391492123746f8329499fe660996a264b40887` | 2026-12-16T17:26:21Z | Merge pull request #157 from ClickDevTech/dependabot/npm_and_yarn/npm_and_yarn-b0c42706bb | 2025-11-26 | 12 | 564 | 153 | 49 | 10 | 355 | 15.2 | clean | 0 |
| 12 | `NedgNDG-hysteria2-install` | `301457c66a828f8e6016c28fc73b0b56ad335904` | 2026-05-28T16:11:32Z | Update upgrade instructions in README | 2026-04-14 | 1 | 8 | 0 | 0 | 1 | 3 | 0.1 | clean | 0 |
| 19 | `Odik3-Hysteria2` | `73df68ea25445f2cbe2002b6e817498679bf8ba8` | 2025-02-22T19:44:49Z | Release v1.2.0 🚀✨ | 2024-05-21 | 9 | 0 | 0 | 0 | 1 | 122 | 5.4 | clean | 0 |
| 8 | `R3G1ST-FreeLink` | `1b56c6b9378cdcdfdbefb1a05e2807cbd5b095b3` | 2026-07-05T22:35:40Z | docs: remove sensitive data from README | 2026-07-01 | 1 | 203 | 203 | 4 | 1 | 61 | 5.5 | clean | 0 |
| 3 | `ReturnFI-Blitz` | `281afcc35121d940557009654614b44fa624dba7` | 2026-07-08T20:12:57Z | Remove sponsorship and donation information | 2024-05-21 | 12 | 137 | 6 | 107 | 5 | 159 | 8.3 | clean | 0 |
| 5 | `SodiumCXI-hysteria2-dashboard` | `e375845fe27ad73149db2317714531230fb7a64d` | 2026-11-28T11:56:54Z | fix: detect SSH port from effective configuration | 2026-05-24 | 1 | 41 | 9 | 6 | 1 | 113 | 1.1 | clean | 10 |
| 13 | `SodiumCXI-hysteria2-installer` | `29b0b31143fe9b6bca4d52d19f3d92fcab1fa03d` | 2026-11-05T16:19:40Z | feat: harden server setup and add h2 update | 2026-02-26 | 2 | 34 | 1 | 0 | 1 | 5 | 0.1 | clean | 0 |
| 7 | `acidmiku-z_panel` | `443ae2008a58ad59774377e26de8c5e2f0f5b28c` | 2026-03-16T19:38:34Z | Merge pull request #1 from acidmiku/ide | 2026-02-21 | 1 | 13 | 0 | 0 | 2 | 126 | 1.1 | clean | 0 |
| 17 | `alariclin-A-Box` | `d8afb5b2c562067e902683fba82700018d45439e` | 2026-12-19T05:42:54Z | Bump actions/checkout from 6.1.0 to 7.0.1 (#322) | 2026-04-06 | 4 | 909 | 441 | 5 | 1 | 223 | 242.0 | clean | 0 |
| 1 | `apernet-hysteria` | `9e099131c474a699d2c310bab676d0d717c497f0` | 2026-12-15T21:57:24Z | chore: upgrade Go toolchain to 1.27.5 | 2020-04-09 | 56 | 181 | 102 | 158 | 15 | 349 | 26.8 | clean | 0 |
| 18 | `evozi-hysteria-install` | `e7540bb56fbb455dbe005db99da17b3ffb8e451d` | 2024-04-08T15:32:21Z | Update README.md | 2023-11-15 | 2 | 0 | 0 | 4 | 1 | 8 | 0.3 | clean | 0 |
| 15 | `flame1ce-hysteria2-install` | `110a498512730228fdd579eaf7f8c2a45c423112` | 2023-09-13T09:42:59Z | Update README.md | 2023-09-13 | 1 | 0 | 0 | 0 | 1 | 4 | 0.2 | clean | 0 |
| 10 | `georgetime1970-Hysteria2` | `04f8ab7e22b0365c428a63b66d87fae945792278` | 2026-09-03T09:37:35Z | - 解决部分服务器安装后失联的情况 | 2025-03-12 | 4 | 38 | 19 | 0 | 1 | 9 | 0.5 | clean | 0 |
| 4 | `jonssonyan-h-ui` | `05f51b47bf2c2a663f8de93f23c2badfb25fffa5` | 2026-11-06T16:17:41Z | fix: docker | 2024-04-20 | 7 | 57 | 22 | 26 | 1 | 234 | 3.3 | clean | 0 |
| 11 | `kaecho-Hi_Hysteria` | `649ae474ee26d462f21672e9644fcc3a696353de` | 2026-08-23T13:21:23Z | release: ver1.20 — follow GitHub redirects for hysteria latest version | 2026-05-10 | 4 | 63 | 54 | 2 | 2 | 84 | 6.9 | clean | 0 |
| 16 | `missuo-Hysteria2` | `f8c6ce9641a09c02884f5c67e2c4f9e7e91397ff` | 2024-08-28T22:10:05Z | Update README.md | 2023-10-13 | 1 | 0 | 0 | 0 | 1 | 3 | 0.1 | clean | 0 |
| 9 | `shenaba-2s-ui` | `f2fae225bbca348d9f4fa1cb35b9d13184747136` | 2026-12-14T15:02:20Z | chore: bump version to 2.1.3 | 2026-05-29 | 11 | 559 | 431 | 42 | 4 | 788 | 18.9 | clean | 0 |

### 6.2 Integrity (`git fsck`)

`git fsck --no-progress --connectivity-only` returned **exit code 0 and no issues for all 18 clones**. No dangling/missing objects, no broken refs.

### 6.3 Working tree status and the #5 line-ending artifact

17 of 18 working trees have 0 dirty entries. `SodiumCXI-hysteria2-dashboard` (#5) reports **10 modified files**, and the cause was investigated before reporting it:

- Repository `.gitattributes` contains:
  ```
  * text eol=lf
  *.cs text eol=crlf
  *.csproj text eol=crlf
  *.sln text eol=crlf
  ```
- The machine-level Git config `D:/App/Git/etc/gitconfig` sets `core.autocrlf=true`.
- The 10 files are `.gitignore`, `.config/dotnet-tools.json`, `Properties/launchSettings.json`, `Hysteria2Dashboard.Application.csproj`, three `Services/Interfaces/*.cs`, two `Domain/Interfaces/*.cs`, and `Hysteria2Dashboard.sln`.
- `git diff --ignore-cr-at-eol --stat` produces **empty output** — the only difference is CRLF vs LF line endings in the working copy. `git diff --numstat` shows equal add/delete counts for each file (e.g. 18/18, 46/46), confirming no content change.
- This is a checkout artifact of the Windows Git configuration, **not** a modification made during Phase 1. Nothing was reset, cleaned, or re-checked-out; the clone was left exactly as `git clone` produced it.

### 6.4 Branches, tags, submodules, LFS

- Every clone has all remote branches as `refs/remotes/origin/*` and all tags; only the default branch is checked out locally (no extra local branches were created).
- Remote branch counts range from 1 to 15 (after excluding the `origin/HEAD` alias); #1 has 15 remote branches, #9 has 4, #3 has 5.
- **0 submodules** (`160000` tree entries) and **0 Git LFS pointers** (`filter=lfs`) in any repository's HEAD.

## 7. Anomalies and notable observations

| # | Repository | Observation | Evidence |
|---|---|---|---|
| 14 | `Ptechgithub/hysteria-install` | **Clone failed — 404** | §5.1 |
| 1 | `apernet/hysteria` | Provided URL redirects; canonical repository is now **`HyNetworks/hysteria`** (organisation rename). Clone succeeded via the provided URL; `origin` keeps the provided URL. | GitHub API `full_name = HyNetworks/hysteria` |
| 10 | `georgetime1970/Hysteria2` | The alias URL `georgetime1970/h2` (from the task description) resolves to the same repository. Recorded once with the alias noted. | GitHub API `GET /repos/georgetime1970/h2` → `full_name = georgetime1970/Hysteria2` |
| 3 | `ReturnFI/Blitz` | **Archived** on GitHub (read-only). Default-branch HEAD is 2026-07-08, but `pushed_at` is 2026-11-24 because dependabot branches exist. | API `archived=true`; `refs/remotes/origin/dependabot/pip/*` dated 2026-11-24 |
| 9 | `shenaba/2s-ui` | Commit history was **re-initialised** on 2026-05-29: two root commits (`9d7b37c…`, `e57f0e8…`) were merged. README says it began as a fork of `s-ui` (frontend rewritten) but there is no git ancestry to upstream `s-ui`. | `git rev-list --max-parents=0 HEAD` → 2 roots |
| 19 | `Odik3/Hysteria2` | GitHub **fork** of `ReturnFI/Blitz`; all 904 commits are in Blitz's history (0 unique). See lineage report. | API `fork=true`, `parent/source = ReturnFI/Blitz`; set difference of `rev-list` |
| 6 | `0xd5f/ANY` | Not flagged as a GitHub fork and has its own squashed history (single author, first commit 2026-01-22), but README lists Blitz under "Forks & Derivatives" and **24 tracked files are byte-identical** to Blitz — a code-level derivative with no shared git ancestry. See lineage report. | Blob-hash overlap; README section; `git rev-list --max-parents=0` |
| 17 | `alariclin/A-Box` | Largest clone by far: GitHub size 239,429 KB, 242 MB on disk, 223 tracked files (Rust project with `data/`, `docs/`, `tests/`, `tools/`). | `github-api-raw.json`, `git-local-raw.json` |
| 5 | `SodiumCXI-hysteria2-dashboard` | Only repo with a non-empty `git status` (EOL artifact, §6.3). | §6.3 |
| 13 vs 5 | `SodiumCXI/hysteria2-installer` ↔ `hysteria2-dashboard` | Same author; share only the MIT `LICENSE` blob — no code overlap detected. | Blob overlap report |
| 7, 10, 15, 18 | `acidmiku/z_panel`, `georgetime1970/Hysteria2`, `flame1ce/hysteria2-install`, `evozi/hysteria-install` | **No repository licence file — flagged for review; code must not be copied or reused** (details in inventory §4). | `ls-tree` for LICENSE/COPYING; README/script header grep |

Other metadata notes:

- Star counts, language and `size_kb` are from the GitHub API on 2026-12-19. `language` is GitHub's dominant-language guess (for #19, a fork with no detected dominant language, it is `n/a`; its files are Python/Shell/HTML like Blitz).
- Commit dates in tables are UTC-normalised committer dates; the original commit timezones are preserved in `git-local-raw.json` (`head_commit_date`).
- #16 `missuo/Hysteria2` first commit date in the verification table is 2023-10-13 UTC (2023-10-12 local); #13's first commit is 2026-02-26 UTC (2026-02-27 local). Both are correct — UTC normalisation.

## 8. Constraint confirmation

| Check | Result |
|---|---|
| Repository scripts/binaries executed | **None** |
| Dependencies installed (pip/npm/go/apt/dotnet) | **None** |
| Docker or Docker Compose invoked | **None** |
| Files inside `repositories/*/` written or edited after clone | **None** (verified: all working trees clean except the pre-existing CRLF display artifact in #5, which was not touched) |
| Clones shallow (`--depth`) | **None** |
| Repositories skipped for low stars | **None** (low-star repos #5, #7, #8, #12, #17, #19 all cloned) |
| README claims treated as verified behaviour | **No** — only recorded as attributed claims for Phase 2 |

## 9. Reproducing the verification

From `D:\Project\hy` (read-only commands):

```powershell
# per-repo identity
Get-ChildItem repositories -Directory | ForEach-Object {
  [pscustomobject]@{
    Dir      = $_.Name
    Origin   = git -C $_.FullName config --get remote.origin.url
    Head     = git -C $_.FullName rev-parse HEAD
    Date     = git -C $_.FullName show -s --format=%cI HEAD
    Commits  = git -C $_.FullName rev-list --count HEAD
    Roots    = (git -C $_.FullName rev-list --max-parents=0 HEAD) -join ','
    Dirty    = @(git -C $_.FullName status --porcelain).Count
    Fsck     = (git -C $_.FullName fsck --no-progress --connectivity-only 2>&1 | Out-String).Trim()
  }
} | Format-Table -AutoSize

# EOL artifact check for #5
git -C repositories\SodiumCXI-hysteria2-dashboard diff --ignore-cr-at-eol --stat   # expected: empty

# failure reproduction for #14 (expects 404)
Invoke-RestMethod -Headers @{ 'User-Agent'='phase1' } -Uri https://api.github.com/repos/Ptechgithub/hysteria-install
```

## 10. Phase 1 artifacts

| File | Content |
|---|---|
| `research/repository-inventory.md` | Human-readable inventory: summary, master table, engine classification, licence flags, per-repo detail cards |
| `research/repository-inventory.json` | Same 19 records, machine-readable, full fields |
| `research/phase1-cloning-report.md` | This report |
| `research/fork-and-lineage-report.md` | Fork/lineage/duplicate/derivative analysis with numbers |
| `research/progress.md` | Persistent progress log; Phase 1 marked complete, Phase 2 not started |
| `research/clone-log.txt` | Raw output of the clone script |
| `research/github-api-raw.json` | Raw GitHub REST metadata snapshot (2026-12-19) |
| `research/git-local-raw.json` | Raw local git metadata per clone (original timezones) |
| `research/blob-overlap-raw.json` | Pairwise byte-identical blob overlap across clones |

Encoding note: `clone-log.txt` was captured by PowerShell as UTF-16LE and re-saved as UTF-8 with identical content. Three non-ASCII commit subjects (#10 Chinese text, #11 em dash, #19 emoji) were re-decoded from git as UTF-8 to correct Windows console mojibake in `git-local-raw.json` and the report tables; hashes, dates and counts were never altered.
