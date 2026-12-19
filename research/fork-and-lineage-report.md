# Phase 1 — Fork and Lineage Report

- **Date:** 2026-12-19
- **Inputs:** 18 clones in `repositories/` (19th, #14, unavailable), GitHub API fork metadata, local git history, and byte-identical blob-hash overlap between all repository pairs.
- **Raw data:** `research/github-api-raw.json`, `research/git-local-raw.json`, `research/blob-overlap-raw.json`

## 1. Method

| Check | How | What it can prove |
|---|---|---|
| Declared fork status | GitHub API `fork`, `parent.full_name`, `source.full_name` | A fork relationship registered with GitHub (and whether it was itself forked from a fork) |
| Shared git ancestry | Compare root commits (`git rev-list --max-parents=0 HEAD`) across all repos | Whether two repos share history |
| Commit containment | Build commit-SHA sets (`git rev-list HEAD`) per repo; set intersection / difference; `git merge-base --is-ancestor` where a shared root exists | How many commits are shared, and whether one repo is strictly ahead/behind the other |
| Identical content | Compare `HEAD^{tree}` hashes | Byte-identical repository snapshots at HEAD |
| Near-identical / derivative content | Compare blob SHA sets of all tracked files (`git ls-tree -r HEAD`) pairwise; count identical blobs; inspect which paths match | Copied files / code-level derivation even when git history was rewritten |
| Declared lineage (README) | README text scanned for "fork of", "based on", "began as a fork", "Forks & Derivatives", attribution lines | Author-declared relationships, recorded as claims and cross-checked against git evidence |

Limits: blob overlap only finds byte-identical files at HEAD. Modified copies will not show up (they are a Phase 2/3 concern). Git ancestry cannot see through history rewrites. README claims are not proof.

## 2. Headline results

| Finding | Repositories | Verdict |
|---|---|---|
| GitHub fork with full shared ancestry | #19 `Odik3/Hysteria2` → #3 `ReturnFI/Blitz` | **Fork, 0 unique commits — stale snapshot; no independent functionality** |
| Code-level derivative without shared git ancestry | #6 `0xd5f/ANY` ← #3 `ReturnFI/Blitz` | **Derivative of Blitz (24 byte-identical files, declared in README); history re-initialised** |
| Declared fork with re-initialised history | #9 `shenaba/2s-ui` (declares "began as a fork of s-ui") | **No git ancestry to upstream `s-ui` in the clone; lineage is README-only** |
| Duplicate repositories (identical trees) | none | — |
| Other shared root commits | none | — |
| Other blob overlap beyond 1 file | none (all other overlaps are the GPL-3.0 `LICENSE` text or 0-byte placeholder files) | — |

## 3. #19 Odik3/Hysteria2 — fork of ReturnFI/Blitz

**GitHub metadata:** `fork: true`, `parent: ReturnFI/Blitz`, `source: ReturnFI/Blitz`. Created/pushed last 2025-02-24; default branch `main`; 1 star; 0 tags; 0 archived.

**Git evidence:**

| Measure | Odik3/Hysteria2 | ReturnFI/Blitz |
|---|---|---|
| Root commit | `7cae404edd357682e402b8c0db7b1fbf24885f2e` | `7cae404edd357682e402b8c0db7b1fbf24885f2e` (identical) |
| Commits reachable from HEAD | 904 | 2,008 |
| Commits shared with the other repo | **904 / 904 (100 %)** | 904 of 2,008 |
| Unique commits | **0** | 1,104 commits after the fork's HEAD |
| HEAD commit | `73df68ea25445f2cbe2002b6e817498679bf8ba8` | `281afcc35121d940557009654614b44fa624dba7` |
| HEAD date | 2025-02-22 19:44:49 UTC (`Release v1.2.0 🚀✨`) | 2026-07-08 20:12:57 UTC (`Remove sponsorship and donation information`) |
| Local / remote branches | `main` only | `main` + 4 remote branches (`nodb`, 3 dependabot) |

- `git merge-base --is-ancestor 73df68ea… HEAD` in the Blitz clone exits **0** → the fork's HEAD is a direct ancestor of Blitz's current HEAD; the fork is strictly behind by 1,104 commits.
- `git cat-file -t 73df68ea…` in the Blitz clone → `commit`.
- The fork has no branches, tags, or commits that are not already in Blitz. Its working tree at HEAD is exactly Blitz at v1.2.0 (2025-02-22).

**Conclusion:** Odik3/Hysteria2 is an **unmodified, stale snapshot** of ReturnFI/Blitz from February 2025. It contains **no meaningful independent changes** and must **not** be counted as independent functionality in the feature matrix. It remains cloned for lineage evidence only. Licence: GPL-3.0 (inherited from Blitz).

## 4. #6 0xd5f/ANY — Blitz-derived codebase, rewritten history

**GitHub metadata:** `fork: false`, no parent/source; created 2026-01-22; last default-branch commit 2026-03-24; 100 commits; 1 author (Alex); 39 tags; 9 stars; GPL-3.0.

**Git evidence:**

| Measure | 0xd5f/ANY | ReturnFI/Blitz |
|---|---|---|
| Root commit | `ba36dca2127294d27eb6e458b46d92f07cee84ec` — 2026-01-22, "Initial project commit with core scripts and configs" | `7cae404…` — 2024-05-21, "Initial commit" |
| Shared root commit | none | — |
| Tracked files (blobs) at HEAD | 178 | 159 |
| Byte-identical blobs shared | **24** (13.5 % of ANY's files) | **24** (15.1 % of Blitz's files) |
| Identical blobs with Odik3 fork | 13 | — |

**Shared files include distinctive, non-trivial paths** (not just licence boilerplate):

- `core/scripts/auth/user_auth.go`
- `core/scripts/hysteria2/limit.sh`
- `core/scripts/nodes/init_paths.py`
- `core/scripts/normalsub/singbox.json`
- `core/scripts/services_status.sh`
- `core/scripts/telegrambot/utils/settings.py`, `core/scripts/telegrambot/utils/weburl.py`
- `core/scripts/webpanel/assets/js/base.js`
- `core/scripts/webpanel/routers/user/user.py`, `core/scripts/webpanel/routers/api/v1/schema/config/singbox.py`
- `core/scripts/webpanel/session/session.py`, `core/scripts/webpanel/middleware/__init__.py`, `core/scripts/webpanel/openapi/__init__.py`, `core/scripts/webpanel/exception_handler/__init__.py` (several empty package files)
- `LICENSE` (GPL-3.0)

**Declared lineage:** `0xd5f/ANY` README has a section **"🔗 Forks & Derivatives"** that lists **Blitz → ReturnFI/Blitz**. So the author acknowledges the relationship even though the history is squashed into a single initial commit by one author.

**Conclusion:** `0xd5f/ANY` is a **code-level derivative of Blitz** whose git history was re-initialised (no shared ancestry, no GitHub fork flag). It cannot be counted as independent functionality either; for feature counting it belongs to the Blitz lineage. Licence is GPL-3.0, consistent with the parent. All code reuse decisions must treat Blitz, Odik3/Hysteria2 and 0xd5f/ANY as one GPL-3.0 lineage.

## 5. #9 shenaba/2s-ui — declared fork of s-ui, history re-initialised

- README: *"2S-UI began as a fork of s-ui. The frontend is rewritten in full, with a range of features added on top…"* (also in the Persian README).
- Git: `git rev-list --max-parents=0 HEAD` returns **two root commits**:
  - `e57f0e8f1ca1b69fc9185b23788a63999ed18fde` — 2026-05-29 10:57:56 UTC — "chore: initialize s2-ui frontend"
  - `9d7b37c301de11b649abc325a55c35dca251ac15` — 2026-05-29 11:01:46 UTC — "chore: initialize s2-ui"
  - Both merged into one history; first commit overall is 2026-05-29, while the project version at HEAD is 2.1.3.
- GitHub API: `fork: false`, no parent/source.
- The upstream `s-ui` repository is **not** in the approved set, so no blob comparison with it was performed. Within our set, 2s-ui shares only the GPL-3.0 `LICENSE` blob with other GPL repos.
- **Conclusion:** declared s-ui heritage, but the clone contains no git ancestry that proves it. Treat 2s-ui as its own GPL-3.0 codebase (sing-box panel) for now; whether/how much code is derived from `s-ui` can only be assessed in Phase 2 and would require adding upstream `s-ui` to the research set (not cloned; not approved). It carries a README disclaimer against production use.

## 6. All other pairs — overlap is boilerplate only

Pairwise blob comparison across all 18 clones found 24 pairs with ≥1 shared blob. Excluding the Blitz lineage pairs (§3, §4), every remaining pair shares exactly **one** file, and that file is one of:

| Shared file | Pairs | Interpretation |
|---|---|---|
| `LICENSE` (GPL-3.0 text, byte-identical) | 15 pairs among #3, #4, #6, #9, #11, #17, #19 | Same licence text — not code sharing |
| `LICENSE` (MIT text) | #5 ↔ #13 (`SodiumCXI` dashboard ↔ installer) | Same author/licence text; no code overlap |
| `backend/app/__init__.py` (0 bytes, blob `e69de29…`) | #7 ↔ #19 | Empty Python package marker |
| `tests/fixtures/samples/missing/.gitkeep` (0 bytes) | #7 ↔ #17 | Empty placeholder file |

No repository pair has an identical HEAD tree; no pair other than Odik3↔Blitz shares a root commit.

## 7. Engine lineage boundaries (for Phase 2/3)

Independent of git lineage, the repositories target different protocol engines and must not be merged conceptually:

| Group | Repos | Engine relationship |
|---|---|---|
| Official core | #1 HyNetworks/hysteria | Authority for Hysteria 2 protocol/server behaviour |
| Hysteria 2 via official binary | #2, #3, #4, #5, #6, #10, #11, #12, #13, #15, #16, #18, #19 | Manage the official `hysteria` server binary. #2 also manages Xray VLESS; #11 also integrates `mimic` and generates mihomo/sing-box client configs; #6/#19 are the Blitz lineage |
| Hysteria 2 via sing-box | #7 z_panel, #9 2s-ui | Server side is sing-box; Hysteria 2 is one inbound. Feature parity with official-core features (e.g. port hopping semantics, Salamander, ACL) cannot be assumed |
| Mixed multi-protocol | #8 FreeLink (official Hysteria 2 + Xray + WireGuard + Shadowsocks), #17 A-Box (Xray, sing-box, official Hysteria 2 as separate options) | Features may apply to only one engine inside the same repo — must be verified per feature in Phase 2 |
| Unavailable | #14 | — |

## 8. Lineage conclusions for later phases

1. **Feature-counting unit:** treat {#3 ReturnFI/Blitz, #19 Odik3/Hysteria2, #6 0xd5f/ANY} as **one** codebase family (GPL-3.0) for feature matrix purposes; count features once, noting only the delta (ANY has newer/independent commits on its own squashed history, which Phase 2 may analyse as an evolution of Blitz rather than as a separate project).
2. **#19 adds no functionality** (0 unique commits) — it can be dropped from per-repo feature analysis except as a version snapshot.
3. **#9 2s-ui** is a declared s-ui fork with rewritten history; analyse on its own merits, GPL-3.0.
4. **#14** cannot be assessed until the user supplies a valid URL or confirms exclusion.
5. **No code has been copied or reused** at this stage; the GPL-3.0 and unlicensed flags from the inventory remain in force for Phase 6.
