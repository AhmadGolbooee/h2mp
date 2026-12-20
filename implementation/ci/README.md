# CI Template and Branch Protection (M0)

- `m0-ci.yml.example` is a provider-adaptable template (GitHub Actions syntax as an example). Adapt to the chosen CI provider; no hosting account, runner, or production signing key is created in M0/M1. It includes a PostgreSQL 16 service and `H2MP_TEST_POSTGRES_DSN` so M1 dual-dialect tests run in CI; the password in the template is a synthetic CI-only test value, not a production credential.
- Provider-neutral commands: `scripts/ci.sh` (Linux/macOS/WSL with Go) and `scripts/ci.ps1` (Windows PowerShell). Both run the M0 gates and acceptance checks; the Linux CI job should have a C compiler so `go test -race ./...` runs.
- Required PR/CI gates before merge:
  1. `gofmt -l .` empty;
  2. `go vet ./...`;
  3. `go test -count=1 ./...`;
  4. `go test -race ./...` (Linux runner with `gcc`; fails pipeline);
  5. short fuzz seed run `go test -run='^$' -fuzz=FuzzDecodeManifest -fuzztime=2s ./internal/release`;
  6. static/constraint/secret/provenance tests (`scripts/static-check.sh` or `go test ./internal/testutil -run TestM0...`);
  7. build `dist/h2mp` Linux amd64 with `CGO_ENABLED=0 -trimpath` and version ldflags;
  8. placeholder manifest sign/verify (ephemeral test key only) and tamper negative check;
  9. deliberate failing-test gate check (must fail the pipeline).
- Branch protection (configure on the chosen Git host when repository hosting is set up): require status checks for the CI job, require pull request review before merge to main, disallow force-push to protected branch, require linear history if practical, disallow secrets in PR checks.
- Secrets/signing: no production signing keys or secrets in CI templates; placeholder manifest tests use ephemeral keys generated at runtime. Production release signing ceremony is a later gate (M11/M13, G-D10).
- Failures block merge/release; do not bypass by marking tests skipped without an explicit recorded NOT VERIFIED reason and owner review.
- **M3 update:** standard CI commands remain unchanged for portable packages. M3 root helper tests (`internal/helper` root integration) require a Linux runner with root, systemd, and nftables; they are opt-in (`H2MP_M3_ROOT_TESTS=1`) and are not run on the Windows development host. Use `implementation/scripts/m3-linux-tests.ps1` with WSL root/systemd/nftables for local M3 evidence; a root Linux CI job should run the same root test binary. Do not report Windows-only results as Linux root validation.
- **M2 update:** CI commands remain unchanged (`gofmt`, `go vet`, `go test -count=1 ./...`, `go test -race ./...`, static/constraint/secret/provenance tests). The PostgreSQL 16 service backing `H2MP_TEST_POSTGRES_DSN` now exercises the M2 shared contract suite (recovery codes, challenges, role replacement/bindings, API-key listing/mark-used, audit `chain_seq`/filters/keyset pagination, and v4→v5 audit backfill). Run `go test -race ./...` on a runner with a C compiler; local M2 validation reports race as NOT VERIFIED where no C compiler exists.
