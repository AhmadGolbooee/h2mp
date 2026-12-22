# GitHub Secret Scan Report — H2MP

Date: 2026-12-22. Scope: current tracked working tree, unignored untracked
project files, all 73 reachable commits/blobs from `master`, tags/refs, release
evidence and documentation. Values of secrets/tokens were never printed or
written to this report.

## Method

- Parsed `D:\.env` line-by-line without executing it and without printing
  values; read the 3 secret-like entries
  (`SO0SIS_github_token`, `golbouei_github_token`, `codeberg_delta`) and the
  existing M11 Ed25519 signing seed file into memory only.
- Scanned every tracked file and unignored untracked project file, and every
  reachable blob object via `git rev-list --objects --all` / `git cat-file
  --batch` for:
  - exact byte occurrence of any `.env` secret value or the release signing
    key seed;
  - GitHub token patterns (`ghp_`, `github_pat_`, `gho_`, `ghs_`, `ghu_`);
  - PEM private-key blocks (`-----BEGIN ... PRIVATE KEY-----`);
  - AWS access key IDs and JWT-like strings.
- Checked all tracked/historical filenames for `.env`, private key/certificate,
  database, backup, `master.key` and signing-key patterns.
- Excluded ignored local directories not in Git (`repositories/` external
  clones, `implementation/dist/`, `web/node_modules/`, Playwright artifacts).

## Findings summary

| Class | Count | Classification |
|---|---|---|
| Exact `.env` secret values in working tree | 0 | No secret |
| Exact `.env` secret values in reachable history blobs | 0 | No secret |
| Release signing key seed in working tree/history | 0 | No secret |
| GitHub/AWS/JWT token-like values | 0 | No secret |
| `-----BEGIN ... PRIVATE KEY-----` pattern matches | 2 files (working tree + same historical blobs) | **Documented dummy/UI placeholder**, not a secret |
| Suspicious/key-like tracked filenames | 1 | **Public key** — `research/m11-evidence/release/public.key` |
| `.env` filenames in reachable history | 0 | Clean |
| Private key filenames in reachable history | 0 | Clean |

### Benign pattern-hit classification

1. `implementation/web/src/views/CertificatesView.vue` (line 203) contains the
   static input placeholder string `-----BEGIN PRIVATE KEY-----` for the
   write-only certificate-import textarea. No key material follows it.
2. `implementation/internal/web/dist/assets/CertificatesView-BiQJRx_5.js`
   contains the same compiled placeholder string from the committed embedded
   SPA build. No key material follows it.

Both blobs are identical to the current source and contain no actual key.
`research/m11-evidence/release/public.key` is the intended Ed25519 public
verification key (`b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3`),
not secret material.

### Test/dummy values noted

- Test evidence/logs contain documented dummy/test values generated during
  disposable M11 tests (e.g., test recovery-key labels, test Owner passphrase
  in evidence scripts, `test-recovery-key-123` unit fixtures, canary strings
  in tests). They are non-production test fixtures/logged evidence, not
  reusable real credentials; no live service credential or private key was
  found. The actual GitHub publication token and private signing key do not
  appear in any tree/history.
- `D:\.env` itself is outside the repository and is not tracked by any commit.

## `.gitignore` review

- `implementation/.gitignore` ignores build outputs, test binaries, coverage,
  OS/editor files, `web/node_modules/`, Playwright artifacts; built SPA under
  `internal/web/dist/` is intentionally committed for offline Go builds.
- **Repository root currently has no `.gitignore`.** Before publication a root
  `.gitignore` will be added to exclude `.env`, `.env.*` (with explicit
  allowlist for examples if added later), private key/certificate files
  (`*.key`, `*.pem`, `id_rsa`, `id_ed25519`, etc. with exception for
  `public.key`), `master.key`, local databases (`*.db`, `*.sqlite*`),
  encrypted backup archives (`*.h2mpbak`), recovery material, local backup/
  restore/upgrade snapshot dirs, and build outputs. This does not remove any
  legitimate tracked source file.

## Conclusion

**No actual secret or private key exists in reachable H2MP history or current
project files. Publication is safe from a secret-exposure standpoint**, with
the root `.gitignore` hardening added before push. No stop condition triggered.

## Post-rewrite pre-publication scan (2026-12-22)

Re-ran the same scan after Git identity rewrite and addition of README,
deployment wrappers, `.gitignore`, evidence and tests:

- Exact `.env` values in working tree: **0**; in all reachable history blobs: **0**.
- Release signing key seed in working tree/history: **0**; its public key only
  is tracked (`research/m11-evidence/release/public.key` and
  `research/publication-evidence/release/public.key`).
- Token patterns (GitHub/AWS/JWT): **0**.
- Private-key block pattern matches: the same two benign Certificates import UI
  placeholders plus the two documentation reports that quote the placeholder
  string while classifying it; no key material.
- `.env`/private-key filenames in reachable history: **0**.
- Root `.gitignore` now ignores `.env`, `.env.*` (except `.env.example`),
  private keys/certificates, databases, `.h2mpbak` backups, recovery/restore/
  snapshot artifacts, local tooling/build artifacts; `public.key` verification
  material remains allowed/tracked. Tested with `git check-ignore`.
- Full output: `research/publication-evidence/logs/secret-scan-prepublication.log`.
- **Conclusion: still no actual secret in project tree or reachable history;
  safe to publish.**

Final post-publication scan log:
`research/publication-evidence/logs/secret-scan-final.log` (working tree plus
all reachable history through final publication evidence; 0 actual secret
values/key seeds/tokens; only documented placeholder pattern hits and public
release keys).
