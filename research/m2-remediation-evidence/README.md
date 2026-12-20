# M2 Remediation Evidence — F-1 / F-2

- **Authorization:** F-1 and F-2 only; M3 not authorized.
- **Base:** M2 at `209d52b`; preflight `research/m2-remediation-preflight.md`; report `research/m2-remediation-report.md`.
- **Fast-verification evidence preserved unchanged:** `research/m2-fast-verification-report.md`, `research/m2-fast-verification-evidence/`.

## Logs

| File | Command / source | Result |
|---|---|---|
| `f1-original-probe-after-fix.log` | Re-run of the fast-verification F-1 runtime probe (temporary gitignored harness under `implementation/dist/idem_probe`, removed after run) against remediated code | **PASS:** role1 delete 204; role2 delete with same key 204 **without** `Idempotent-Replayed`; both GETs 404. Original false replay is fixed. |
| `f2-escalation-probe-after-fix.log` | Equivalent F-2 service-layer escalation probe (temporary gitignored `implementation/dist/f2_probe`, removed) | **PASS:** `role:write` holder gets `forbidden` for `admin:write` create/update/authorize; authorized `role:write` delegation `ok`; `admin:write` delegator gets `forbidden` assigning Owner and `ok` within authority. |
| `regression-tests.log` | `go test -count=1 -v ./internal/api -run TestIdempotency`; `go test -count=1 -v ./internal/app -run 'TestDelegation|TestConcurrentLastOwner'`; `go test -count=1 -v ./internal/api -run TestAPIDelegation`; SQLite `M2IdentityAndAuditContracts` | **PASS** (all listed regression tests) |
| `go-test-all.log` | `go test -count=1 ./...` (Windows) | **PASS** for all packages. Windows PostgreSQL package DB tests skip without `H2MP_TEST_POSTGRES_DSN`; Linux/PostgreSQL run below is authoritative. |
| `gofmt-vet.log` | `gofmt -l .`; `go vet ./...` | **PASS** (clean/exit 0) |
| `ci-windows.log` | `./scripts/ci.ps1` in `implementation/` | **CI: PASS** (gofmt, vet, full tests, fuzz seed, static/secret/provenance, build `h2mp` + `h2mp-server`, placeholder manifest, M0 acceptance). The race step is explicitly `NOT VERIFIED` (no GCC). |
| `linux-sqlite-crypto-postgres.log` | Linux test binaries (`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c`) + portable PostgreSQL 16.2 in WSL | **PASS**, `LINUX_TEST_RC=0`, no skips: SQLite POSIX/contracts/backfill, crypto POSIX/Argon2id/TOTP, PostgreSQL `M2IdentityAndAuditContracts` (including new pending/complete/release and role-lock tests), `TestPostgresConcurrentLastOwnerRemovalKeepsAnOwner`, migration lifecycle, lock contention, TOTP envelope/rewrap. |
| `go-test-race.log` | `go test -race -count=1 ./...` | **NOT VERIFIED** — `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1`; no GCC. |
| `gcc-check.log` | WSL `command -v gcc`; Windows `where.exe gcc` | No GCC on host/WSL; no installation attempted. |

## New regression coverage

### F-1 — `internal/api/idempotency_regression_test.go`

- Original failure: delete role1 then role2 with one key; both deleted; second not replayed.
- Same operation same key replays (204 + `Idempotent-Replayed: true`).
- Different method, query, concrete resource ID, principal, tenant, and `If-Match` are distinct/conflict as appropriate.
- Concurrent identical requests execute once (single handler and two independent handler instances sharing the DB).
- Concurrent same-key different resources both execute.
- Failed validation releases the pending reservation; same key can retry successfully.
- Store contract (`contract_m2.go`) verifies pending insert, wrong-hash completion rejection, single completion, pending-only release, cross-tenant isolation.

### F-2 — `internal/app/delegation_test.go`, `internal/api/delegation_regression_test.go`, `internal/store/postgres/postgres_app_test.go`

- `role:write` → `admin:write` escalation via create/update/self-modification is rejected (`403 forbidden`).
- Higher-authority custom roles cannot be modified/deleted by lower-authority role managers.
- `admin:write` delegation cannot assign Owner/Admin/Viewer roles (or default Viewer) beyond authority; within-authority assignment works.
- Indirect role-composition escalation with unheld permissions rejected.
- Owner retains full delegation; built-in role behavior preserved.
- Concurrent last-owner removal: exactly one success/one rejection on SQLite and PostgreSQL, ≥1 active Owner remains.
- `LockTenantRoles` contract callable on both dialects.

## Existing M2 evidence reused

The prior `research/m2-evidence/ci-windows.log` and `linux-sqlite-crypto-postgres.log` were reviewed as baseline. The remediation evidence above supersedes the affected API/RBAC tests with final post-fix runs.

## Scope

Only F-1/F-2 fixes, their tests, related docs, and remediation/preflight/evidence files changed. No schema/migration, ADR/architecture, dependency, or M3 change. Existing fast-verification untracked files were left untouched.