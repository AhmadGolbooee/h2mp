# M1 Execution Evidence

- **Date:** 2026-12-20
- **Environment:** Windows host, Go 1.27.3 windows/amd64, PowerShell 5.1; WSL2 Ubuntu 24.04 used to run Linux test binaries and portable PostgreSQL 16.2 (test-only, trust auth on loopback, `/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable/pg/bin`). No C compiler (`gcc`/`clang`) is installed on Windows or WSL; `go test -race` is therefore **NOT VERIFIED** locally (explicitly reported by the CI script).
- **Git baseline:** `0548e7b3058c1648e6b6a34de2296b3eb09cae3a` — `M0 baseline: foundation and engineering skeleton`.
- **M1 code commits:**
  - `153fffa` — `M1: add domain model and crypto foundation`
  - `f6416f8` — `M1: add migrations and SQLite/PostgreSQL persistence adapters`
  - `5c42522` — `M1: update docs, CI template and repository constraints`
- **Evidence files:**
  - `ci-local.log` — captured `implementation/scripts/ci.ps1` run on Windows (gofmt, vet, all local tests, fuzz, static/constraint/secret/provenance tests, M0 build/acceptance regression). Exit 0; race step reported NOT VERIFIED (no C compiler). PostgreSQL tests in this run skipped because `H2MP_TEST_POSTGRES_DSN` was not set.
  - `local-tests-verbose.log` — verbose `go test -count=1 -v ./internal/domain ./internal/crypto ./internal/store/migrations ./internal/store/sqlite ./internal/testutil` on Windows; POSIX-only SQLite/crypto mode tests are skipped on Windows and covered by Linux test binaries below.
  - `linux-vm-tests.log` — Linux amd64 test binaries compiled with `CGO_ENABLED=0` and executed in WSL:
    - `sqlite.test`: full SQLite contract suite, PRAGMA/permission checks (`0700` dir / `0600` DB), migration lifecycle, online backup/lock contention, POSIX file permission test — all PASS.
    - `crypto.test`: master-key save/load/generate, POSIX `0600`/`0700` and loose-permission rejection, envelope encryption/decryption/tamper cases, master-key rewrap, keyed hash — all PASS.
    - `postgres.test`: run against portable **PostgreSQL 16.2** in WSL (temporary cluster/schema per test, trust auth loopback): full contract suite, migration lifecycle, lock contention — all PASS.
- **Portable PostgreSQL version check:** `postgres (PostgreSQL) 16.2`.

## Summary of actual results

| Evidence | Result |
|---|---|
| `gofmt -l .` | empty, exit 0 — PASS |
| `go vet ./...` | exit 0 — PASS |
| `go test -count=1 ./...` (Windows) | all packages PASS; PostgreSQL package tests SKIP without DSN; POSIX mode tests SKIP on Windows |
| `go test -count=1 -v` (domain/crypto/migrations/sqlite/testutil, Windows) | all tests PASS except Windows-skipped POSIX mode test |
| Linux `sqlite.test` | PASS (contract suite, PRAGMA/permissions, migration lifecycle, backup/locking, POSIX permissions) |
| Linux `crypto.test` | PASS (master key modes, envelope/tamper/rewrap, keyed hash) |
| Linux `postgres.test` against PostgreSQL 16.2 | PASS (contract suite, migration lifecycle, lock contention) |
| `go test -race ./...` | **NOT VERIFIED** — no C compiler on this host/WSL; CI Linux template runs it with gcc |
| `scripts/static-check.ps1` | M0/M1 layout, dependency/import constraints, secret scan, provenance — PASS |
| M0 regression (`scripts/build.ps1`, `scripts/acceptance-m0.ps1`) | PASS |
| M1 contract tests | SQLite: all subtests PASS; PostgreSQL: all subtests PASS (Linux run); migration checksum/newer/failure; audit UPDATE/DELETE triggers; forged audit chain detection; usage dedupe/conflict/concurrency; task claims/leases/reclaims; tenant isolation; rollback |
| **Final M1 status** | **M1 implementation complete within scope; `-race` NOT VERIFIED; release readiness NOT claimed** |
