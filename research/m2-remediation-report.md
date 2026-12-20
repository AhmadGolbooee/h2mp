# M2 Security Remediation Report — F-1 / F-2

- **Authorization:** Fix only F-1 (High) and F-2 (Medium) from `research/m2-fast-verification-report.md`; M3 not authorized.
- **Status:** **COMPLETE within authorized F-1/F-2 scope. M3 NOT STARTED.**
- **Repository base:** `209d52b` (M2 complete); preflight `research/m2-remediation-preflight.md`.
- **Fast-verification evidence (preserved unchanged):** `research/m2-fast-verification-report.md`, `research/m2-fast-verification-evidence/`.
- **Remediation evidence:** `research/m2-remediation-evidence/` (see README and logs).

## 1. Root causes

### F-1 — Idempotency scope collision (High)

`internal/api/handler.go:serveIdempotent` built the idempotency identity from:
- `endpointScope = method + " " + route template`; the template (e.g. `/api/v1/roles/{id}`) omitted concrete resource IDs, and
- `requestHash = sha256(body)`, omitting path/query and conditional headers such as `If-Match`.

Distinct resources therefore shared one idempotency row, and two concurrent requests could both execute before the second insert conflicted (side effects already applied). Failed requests had no reservation to release.

### F-2 — Unconstrained delegation (Medium)

- `CreateRole`/`UpdateRole` verified only that permissions were known/unique; a custom role holder with `role:write` could add `admin:write` to its own role, and `Authorize` reloads DB permissions immediately, making the escalation effective.
- `CreateAdmin`/`UpdateAdmin` verified role IDs belong to the tenant but not that the role's permissions were within the caller's delegation authority; an `admin:write` holder could assign roles exceeding its own permissions (including Owner).
- Last-owner checks counted active Owners without tenant-scoped serialization on PostgreSQL, allowing concurrent removal races.

## 2. Exact files changed

### F-1 (commit `f74fc83`)
| File | Change |
|---|---|
| `implementation/internal/api/idempotency.go` | New canonical operation/fingerprint structs, JSON+SHA-256 scope/fingerprint, sorted query canonicalization, keyed in-process mutex, new `serveIdempotent` reservation/complete/release flow |
| `implementation/internal/api/handler.go` | Handler gains keyed idempotency mutex; old template/body-only idempotency path removed |
| `implementation/internal/app/idempotency.go` | Added `ClaimIdempotency`, `CompleteIdempotency`, `ReleaseIdempotency`; removed unsafe insert-completed helper |
| `implementation/internal/store/store.go` | `IdempotencyRepository.Complete`/`DeletePending`; `RoleRepository.LockTenantRoles` |
| `implementation/internal/store/sqlite/repositories.go` | Pending completion (`response_status IS NULL` + hash match), pending-only delete, SQLite no-op tenant role lock |
| `implementation/internal/store/postgres/repositories.go` | Same idempotency methods; `pg_advisory_xact_lock` tenant role lock |
| `implementation/internal/store/storetest/contract_m2.go` | Pending/reservation lifecycle, hash-bound completion, pending-only release, tenant isolation, role-lock contract tests |
| `implementation/internal/api/idempotency_regression_test.go` | Full F-1 regression/concurrency/failure tests |

### F-2 (commit `be0f97c`)
| File | Change |
|---|---|
| `implementation/internal/app/roles.go` | Delegation-subset helpers; caller effective-permission checks for create/update/delete, including target's current permissions |
| `implementation/internal/app/admins.go` | Role-assignment permission-subset checks for create/update (including default Viewer) |
| `implementation/internal/app/rbac.go` | `ensureOwnerRetained` acquires tenant role lock before count/update |
| `implementation/internal/app/delegation_test.go` | Escalation, self-modification, indirect composition, authorized delegation, built-in behavior, concurrent last-owner tests |
| `implementation/internal/api/delegation_regression_test.go` | HTTP 403 mapping for role/admin escalation; authorized delegation |
| `implementation/internal/store/postgres/postgres_app_test.go` | PostgreSQL concurrent last-owner removal test |
| `implementation/docs/identity-api.md` | Documented canonical idempotency scope/fingerprint/reservation protocol and delegation/last-owner locking |

No schema/migration, ADR, architecture, dependency, or M3 change. Both dialects use existing `idempotency_keys` and role tables.

## 3. Technical description of fixes

### 3.1 F-1

- **Canonical operation scope:** JSON struct `{v:2, tenant_id, principal_id, method, route_template, concrete_path, canonical_query}` → SHA-256 → `"v2:"+hex`, stored as `endpoint_scope`. Query pairs are sorted by key and value; concrete path is `URL.EscapedPath()`, so resource IDs are bound.
- **Request fingerprint:** JSON struct `{v:2, body_sha256, if_match, if_none_match}` → SHA-256 → `"v2:"+hex`, stored as `request_hash`. Same operation/body/conditional headers replays; changed body or `If-Match`/`If-None-Match` returns `409 idempotency_conflict`.
- **Concurrency:** per-canonical-scope+key in-process ref-counted mutex serializes identical requests while allowing different resources/queries to run concurrently; DB pending reservation (`response_status NULL`) elects one executor across processes; a unique-conflict loser polls/replays (bounded 2s, then `409` rather than duplicate execution).
- **Completion semantics:** 2xx captures status/body and calls `Complete` (matches request hash and `response_status IS NULL`); non-2xx/panic calls `DeletePending` (only pending rows); `Complete` failure releases pending and returns `500`, never a misleading success replay record. One-time/sensitive routes (`CacheResponse:false`) still bypass all persistence/replay.
- **Compatibility:** same key/same operation returns stored response with `Idempotent-Replayed: true`; mismatched request on same canonical scope returns `409`; different concrete resource/query/method/tenant/principal is a distinct namespace. Existing old-format rows (pre-v2 scope) are not matched and expire naturally; no data migration required.

### 3.2 F-2

- **Delegation authority = caller's current effective permissions** (`EffectivePermissions`, already intersecting API-key scopes).
  - Role create: every requested permission must be held by the caller.
  - Role update: target role's current permissions must be within caller authority; any new permission list must also be within authority (blocks self-escalation and altering higher-authority roles).
  - Role delete: target role's current permissions must be within authority, plus existing built-in/binding checks.
  - Admin create/update role assignment: every assigned role's permissions (including the default Viewer fallback) must be within authority; checked before creating/updating the admin and before last-owner logic.
  - Violations return `403 forbidden`; Owner (all permissions) retains full delegation; built-in Owner/Admin/Operator/Viewer/Auditor behavior is otherwise preserved.
- **Last-owner locking:** `LockTenantRoles` is a no-op on SQLite (write transactions already `BEGIN IMMEDIATE`/serialized) and `pg_advisory_xact_lock("roles:"+tenant)` on PostgreSQL; called at the start of `ensureOwnerRetained` so disable/delete/demotion last-owner checks serialize.

## 4. Regression test results

All executed tests PASS. Commands and logs in `research/m2-remediation-evidence/`:

| Test | Result |
|---|---|
| `TestIdempotencyScopeBindingRegression` | PASS — original collision, replay, method/query/resource/principal/tenant/If-Match differences, concurrent identical/different resources, failure retry |
| `TestIdempotencyConcurrentAcrossHandlerInstancesExecutesOnce` | PASS — two independent API handlers sharing the DB; 4 concurrent identical requests → one execution, one non-replay response, same role ID/count 1 |
| `TestDelegationBoundariesPreventPermissionAndRoleEscalation` | PASS — `role:write`→`admin:write`, unheld grants, self-modification, higher-role alteration/deletion, admin role escalation, indirect composition, authorized delegation |
| `TestAPIDelegationBoundariesEnforceRoleAndAdminEscalationChecks` | PASS — HTTP 403 for role/admin escalation, authorized delegation works |
| `TestConcurrentLastOwnerRemovalKeepsAnOwner` (SQLite app) | PASS — exactly one success/one rejection, ≥1 active Owner remains |
| `TestPostgresConcurrentLastOwnerRemovalKeepsAnOwner` | PASS on portable PostgreSQL 16.2 in WSL |
| Store contract `M2IdentityAndAuditContracts` | PASS SQLite and PostgreSQL — pending claim, hash-bound completion, single completion, pending-only release, tenant isolation, `LockTenantRoles` |
| Full `go test -count=1 ./...` | PASS (Windows; PostgreSQL Windows package tests skip without DSN and are covered by WSL log) |
| `gofmt -l .`, `go vet ./...`, static/secret/provenance/CI (`scripts/ci.ps1`) | PASS (`CI: PASS`; build `h2mp` + `h2mp-server`, M0 regressions; race step NOT VERIFIED) |
| Linux SQLite/crypto/PostgreSQL 16.2 | PASS, `LINUX_TEST_RC=0`, no skips (`linux-sqlite-crypto-postgres.log`) |

## 5. Original probe results after remediation

### F-1 original runtime probe (re-run; `f1-original-probe-after-fix.log`)

```
DELETE role1 status: 204
DELETE role2 same key status: 204 Idempotent-Replayed:
GET role1 after delete status: 404
GET role2 after same-key delete status: 404
```

Both resources are deleted; the second delete is **not** a replayed response. This is the required remediation of the original failure.

### F-2 equivalent escalation probe (`f2-escalation-probe-after-fix.log`)

```
role:write holder CreateRole with admin:write: forbidden
role:write holder self UpdateRole add admin:write: forbidden
role:write holder Authorize(admin:write): forbidden
role:write holder CreateRole with role:write: ok
admin:write delegator CreateAdmin with Owner role: forbidden
admin:write delegator CreateAdmin within authority: ok
```

## 6. Concurrency results

- Same-key identical requests: one execution (one non-replay, all waiters receive the same response) in single-handler and two-handler-instance tests.
- Same key, different resources: both operations execute; both resources deleted; no cross-resource replay.
- Failure then retry same key: invalid request returns `422`, reservation is released, valid retry executes and returns `201` (not conflict/replay).
- Concurrent last-owner removal: SQLite and PostgreSQL each show exactly one successful removal and one rejected removal; at least one active Owner remains.
- DB reservation contract verified on both SQLite/PostgreSQL (pending insert, wrong-hash completion rejection, single completion, pending-only release).

## 7. Gate status changes and evidence

No new gate was closed. Statuses preserved except evidence-strengthened partials:

| Gate | Status | Change / remaining |
|---|---|---|
| **G-B19** | **PARTIAL** (unchanged) | Retention defaults remain documented/exposed; purge jobs/deletion boundaries/metrics defaults remain M11. No change from remediation. |
| **G-C16** | **PARTIAL** (unchanged) | F-1/F-2 findings are fixed and re-tested (idempotency scope/reservation, delegation boundaries, last-owner locking). Remaining gate requirements: step-up re-auth, CLI/UI endpoint×role×tenant matrix (M8/M9), full browser/E2E suite, and `go test -race` on a GCC/CGO runner. |
| G-C15 | PARTIAL (unchanged) | One-time/sensitive idempotency responses remain excluded; no later task/backup/export/diagnostic surfaces exist yet. |
| G-B05 / G-B14 / G-C08 / G-C09 | PARTIAL (unchanged from M2) | No schema/migration/audit/custody change; prior partial reasons (verification job, PG role runtime, installer/escrow, feature-table breadth, retention purge) remain. |
| G-B13 / G-B18 / G-C12 | PASS (unchanged) | Idempotency/delegation changes do not affect persistence design, proxy defaults, or envelope crypto. |

F-1/F-2 fixes materially improve G-C16 evidence but do not complete it.

## 8. Remaining limitations

- **Race detector NOT VERIFIED:** no GCC/CGO on Windows host or WSL; `go test -race -count=1 ./...` fails with `-race requires cgo`; logs captured. Must run on Linux CI with GCC.
- **Crash recovery of pending idempotency:** a process crash after claiming but before completing leaves a pending row; retries get `409` in-progress until the pending record expires (24h TTL) because no cleanup/reaper job exists in M2. No successful replay record is left; this is a retry-availability limitation.
- **Post-commit persistence failure edge:** if `CompleteIdempotency` fails after a handler side effect, the API returns `500` and releases the pending row so retries can proceed; a retry could re-execute the operation. No misleading successful replay record is stored, but this rare DB-failure edge remains a duplicate-side-effect risk.
- **Cross-process concurrency:** pending-row reservation is DB-backed; the concurrency regression simulates separate handler instances in one process (separate keyed mutexes) and verifies PostgreSQL reservation primitives. A true multi-process/multi-replica load test remains for centralized deployment (M12).
- **PostgreSQL last-owner lock** is implemented/tested with advisory locks, but production non-owner least-privilege runtime role/packaging validation remains deferred.
- Prior M2 limitations unchanged: step-up re-auth, `__Host-` prefix, retention purge jobs/metrics defaults, shared multi-replica rate limiting, backup/export/diagnostic secret canaries, CLI/UI matrices.

## 9. Git commits

- `f74fc83` — M2 remediation: bind idempotency scope and add reservation lifecycle
- `be0f97c` — M2 remediation: enforce delegation boundaries and last-owner locking
- `346b79a` — M2 remediation: add report, preflight and evidence (`research/m2-remediation-preflight.md`, `research/m2-remediation-report.md`, `research/m2-remediation-evidence/*`, `research/progress.md`).

M0/M1/M2 prior commits were preserved; no history rewritten or deleted. Existing untracked fast-verification files were left unchanged.

## 10. Scope confirmation

- **Only F-1 and F-2 were implemented/fixed.**
- No M3 functionality, no architecture/ADR change, no database schema/migration change, no new dependencies, no production secrets, no shell execution from user input.
- Verification and remediation stopped here; awaiting explicit user approval. **M3 IS NOT AUTHORIZED.**