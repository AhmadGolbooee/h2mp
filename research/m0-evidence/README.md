# M0 Execution Evidence

- Date: 2026-12-19
- Environment: Windows host, Go 1.27.3 windows/amd64, PowerShell 5.1, WSL2 available (used to execute the cross-compiled Linux amd64 binary). No C compiler (`gcc`/`clang`) is installed on Windows or in WSL; Go `-race` requires a C compiler in this environment and is therefore **NOT VERIFIED** locally.
- Full gate log: `ci-run.log` (captured from `implementation/scripts/ci.ps1`).
- Workspace is not a git repository, so `git diff` is unavailable; created/modified files are listed in `research/m0-completion-report.md`.

## Artifact hashes (from the recorded M0 run)

| Artifact | Size (bytes) | SHA-256 |
|---|---:|---|
| `implementation/dist/h2mp` (Linux amd64, static, `CGO_ENABLED=0`, `-trimpath`) | 3,924,763 | `d30d550a57788984386051c9553e55a3bb0b5bba750e878b60dbeeb908d260eb` |
| `implementation/dist/h2mp.exe` (Windows amd64 dev build) | 4,088,320 | `d1f0d3a3c4ff6210446f9376d3071445b7ccef6025b3cf96ad62376001860523` |
| `implementation/dist/manifest.json` (placeholder, ephemeral test key) | 212 | `3acc7a1939e74a02e7f4a6e3841dcb61fca67e640621a86a6aac30bab707f50e` |
| `implementation/dist/manifest.sig` | 64 | `5df73fa437a5f8e32236af79db88e99a7aa30378400346b1bd1dafd0a3d79830` |
| `implementation/dist/public.key` (ephemeral test public key, hex) | 64 | `d5d6e83d30875a75bcf95766934d4bb040f4a669b7960cad416d1ab8838ceffc` |

- Placeholder manifest content: `{"format_version":1,"artifact":"h2mp","sha256":"d30d550a57788984386051c9553e55a3bb0b5bba750e878b60dbeeb908d260eb","size":3924763,"version":"0.0.0-m0","commit":"ephemeral-test","created_at":"2026-12-19T18:55:25Z"}`
- `dist/` is a generated, gitignored build output. No production signing key exists; the manifest signature was created with an ephemeral Ed25519 key generated in the test process. `public.key` is an extra test-only verification artifact (not secret).

## Recorded command results (summary; see `ci-run.log` for full output)

| Command / gate | Result |
|---|---|
| `gofmt -l .` | empty output, exit 0 — PASS |
| `go vet ./...` | exit 0 — PASS |
| `go test -count=1 ./...` | all test packages ok (`cli`, `config`, `domain`, `logging`, `release`, `testutil`, `version`; `cmd/h2mp` and `store` no test files) — PASS |
| `CGO_ENABLED=1 go test -race ./...` | build failed: `cgo: C compiler "gcc" not found` — **NOT VERIFIED** (environment limitation) |
| `go test -run='^$' -fuzz=FuzzDecodeManifest -fuzztime=2s ./internal/release` | PASS (62,886 execs in recorded run) |
| `scripts/static-check.ps1` | `TestM0RequiredLayout`, `TestM0StaticConstraints`, `TestM0SecretScan`, `TestM0Provenance` all PASS |
| `scripts/build.ps1` | PASS: Windows + Linux builds, placeholder manifest generation and verification |
| `scripts/acceptance-m0.ps1 -NoBuild` | AC1–AC5, AC7, AC8 PASS; AC6 format/vet/unit/fuzz/static PASS, race NOT VERIFIED |
| Negative gate: tampered manifest | rejected with `invalid manifest signature` — PASS |
| Negative gate: deliberate failing test | `go test` exit non-zero with `intentional failure` — PASS |
| WSL execution: `/mnt/d/Project/hy/implementation/dist/h2mp version --json` | exit 0, valid JSON (`version=0.0.0-m0`, `os=linux`, `arch=amd64`) — PASS |
