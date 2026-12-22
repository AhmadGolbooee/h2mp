# M2 Fast Verification Evidence

Verification-only review of M2 at repository state `209d52b`. Report: `research/m2-fast-verification-report.md`.

## Files

| File | Source / command | Result |
|---|---|---|
| `targeted-go-tests.log` | `go test -count=1 ./internal/crypto ./internal/app ./internal/api ./internal/server ./internal/config ./internal/testutil ./internal/store/sqlite ./internal/store/migrations ./internal/store/postgres` in `implementation/` | PASS for all listed packages; note PostgreSQL package tests skip DB tests on Windows without `H2MP_TEST_POSTGRES_DSN` (existing Linux/PostgreSQL log reviewed instead). |
| `gofmt-vet.log` | `gofmt -l .` and `go vet ./...` | Both PASS (exit 0, no output). |
| `go-test-race.log` | `go test -race -count=1 ./...` | NOT VERIFIED — `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1` (exit 2). |
| `gcc-check.log` | `wsl bash -lc 'command -v gcc || echo NO_GCC_IN_WSL'`; Windows `where.exe gcc` had no match | No GCC available; no installation attempted. |
| `idempotency-scope-probe.log` | Temporary gitignored Go probe (`implementation/dist/idem_probe/main.go`, removed after run) using `httptest` TLS server + real SQLite store/service/API handler | **Confirmed F-1 (High):** `DELETE role1` with key `probe-shared-key` → 204; `DELETE role2` with same key → 204 `Idempotent-Replayed: true`; `GET role1` → 404; `GET role2` → 200 (deletion skipped). |

## Existing M2 evidence relied upon (not re-executed in this fast pass)

- `research/m2-evidence/ci-windows.log`: `CI: PASS` including gofmt, vet, unit tests, fuzz seed, static/secret/provenance, build `h2mp` + `h2mp-server`, placeholder manifest, M0 regression/acceptance; race explicitly `NOT VERIFIED`.
- `research/m2-evidence/linux-sqlite-crypto-postgres.log`: Linux `LINUX_TEST_RC=0`, no skips; SQLite/crypto POSIX-mode tests, PostgreSQL 16.2 shared contracts including `M2IdentityAndAuditContracts`, migration lifecycle, audit backfill, envelope/rewrap app test.
- `research/m2-completion-report.md` and `research/m2-evidence/README.md`: prior M2 completion claims and gate mapping (re-evaluated independently against source/tests in this review).

## Probe reproduction summary

The probe bootstrapped a temp SQLite installation, logged in via the real `/api/v1` TLS handler, changed the forced password, created two custom roles, then issued two `DELETE /api/v1/roles/{id}` requests with the same `Idempotency-Key: probe-shared-key` and CSRF/Origin headers. Because `serveIdempotent` keys on the route template (`/api/v1/roles/{id}`) and hashes only the body (empty for DELETE), the second request replayed the first `204`; the second role remained readable (`200`). Harness directory was deleted after execution; working tree contains no production changes.

## Scope

Only new files under `research/m2-fast-verification-evidence/` and `research/m2-fast-verification-report.md` were added. No production code, architecture/ADR, migrations, dependencies, or M3 functionality changed.
