# M2 Remediation Preflight — F-1 / F-2

- **Date:** 2026-12-20
- **Authorization:** Fix only F-1 (High) and F-2 (Medium) from `research/m2-fast-verification-report.md`; M3 is not authorized.
- **Repository state:** `209d52b` (M2 complete). Existing untracked verification files: `research/m2-fast-verification-report.md`, `research/m2-fast-verification-evidence/`; preserved.
- **Inputs reviewed:** fast-verification report/evidence/probe log; `internal/api/{handler,routes}.go`; `internal/app/{idempotency,roles,admins,rbac}.go`; `internal/store/store.go`; SQLite/PostgreSQL repository/migration/test code; existing API/app/store tests.

## F-1 — Idempotency scope collision

### Root cause (confirmed)

`Handler.serveIdempotent` currently computes:
- `endpointScope = rt.Method + " " + rt.Path` — `rt.Path` is the route template (e.g. `/api/v1/roles/{id}`), not the concrete request path, so distinct resource IDs share the same idempotency record namespace.
- `requestHash = sha256(body)` — path parameters, query, and conditional headers (notably `If-Match`) are not bound to the request fingerprint.
- Concurrent requests both miss lookup and execute the handler before saving; the unique insert only rejects the second save after its side effect already ran. A pending/failed request is not reserved/released.

### Proposed minimal fix (no schema/migration change)

1. **Canonical structured scope and fingerprint** in a new `internal/api/idempotency.go`:
   - `operationScope` struct: version, tenant ID, principal ID, method, route template, canonical concrete path (`URL.EscapedPath()`), canonical sorted query pairs. Marshal with `encoding/json` and SHA-256 → `endpoint_scope` (`"v2:" + hex`).
   - `requestFingerprint` struct: version, SHA-256 of body, trimmed `If-Match`, trimmed `If-None-Match`. Marshal + SHA-256 → `request_hash` (`"v2:" + hex`).
   - This gives unambiguous, collision-resistant binding without string concatenation and makes different resources/queries/methods/tenants/principals distinct idempotency namespaces; same path/query with changed body or `If-Match` yields the existing `409 idempotency_conflict` mismatch behavior.
2. **Per-key in-process serialization** via a small ref-counted keyed mutex on `Handler`, keyed by canonical scope hash + idempotency key, so concurrent identical requests serialize: first executes and persists; second waits and replays. Different resources have different scope hashes and execute concurrently.
3. **DB reservation protocol** (existing `idempotency_keys` row; no schema change):
   - Add `Complete(ctx, scope, principalID, endpointScope, key, requestHash, status, body)` and `DeletePending(ctx, scope, principalID, endpointScope, key)` to `store.IdempotencyRepository` and both SQLite/PostgreSQL adapters.
   - `ClaimIdempotency` inserts a pending record (response_status NULL) under the unique key before executing; a unique-conflict means another process owns/owned it → lookup/replay or bounded wait/conflict.
   - On 2xx, `CompleteIdempotency` updates the pending row (matching request hash, response_status IS NULL); failure releases pending and returns a problem instead of a misleading success record.
   - On non-2xx or panic, `ReleaseIdempotency` deletes only the pending row so retries execute; completed responses are never deleted.
   - Expired pending reservations are released and reclaimed; expired completed records keep existing `409` behavior.
4. **Compatibility:** one-time/sensitive routes (`CacheResponse: false`) continue to bypass persistence/replay; same key + same operation replays the stored response with `Idempotent-Replayed: true`; mismatched request fingerprint remains `409 idempotency_conflict`. Old-format records are not matched by the new `v2:` scope (they expire naturally); no data migration is needed.

### Planned regression tests

- Reproduce original probe (role1 delete then role2 delete with same key → both deleted, second not unrelated replay).
- Same operation repeated → replay; different method/path/query/tenant/principal; different `If-Match` → conflict; concurrent identical (one execution, all same result); concurrent shared key different resources (both execute); failure then retry with same key executes successfully; one-time response exclusion preserved.
- Store contract tests for pending claim/complete/release on SQLite and PostgreSQL.

## F-2 — Unconstrained delegation

### Root cause (confirmed)

- `CreateRole`/`UpdateRole` validate only that requested permissions are known/unique (`validatePermissionList`); they never compare against the caller's effective permissions.
- `UpdateRole` allows a custom role holder with `role:write` to modify their own role (or any custom role) and add permissions they do not hold (e.g. `admin:write`); `Authorize` reloads DB permissions immediately, so escalation is effective on the next request.
- `CreateAdmin`/`UpdateAdmin` validate role IDs belong to the tenant but do not check that the role's permissions are within the caller's delegation authority; an `admin:write` holder can assign Owner/Admin roles exceeding their own permissions.
- Last-owner protection (`ensureOwnerRetained`) counts active Owners inside a transaction but has no tenant-scoped serialization lock in PostgreSQL, allowing concurrent last-owner removal race.

### Proposed minimal fix (no schema/migration change)

1. **Delegation authority = caller's current effective permissions** (`EffectivePermissions`, which already intersects API-key scopes and reloads admin permissions):
   - Add shared helpers in `internal/app/roles.go`: permission-subset check and role-permission delegation check returning `403 forbidden` when the caller attempts to grant/delegate a permission they do not hold.
   - `CreateRole`: requested permissions must be a subset of caller's effective permissions.
   - `UpdateRole`: target custom role's current permissions must be a subset of caller's effective permissions, and any new permission list must also be a subset (prevents self-modification and stripping/altering roles beyond authority).
   - `DeleteRole`: target custom role's current permissions must be a subset of caller's effective permissions (plus existing built-in/binding checks).
   - `CreateAdmin`: every assigned role (including the default Viewer fallback) must have permissions subset of caller's effective permissions.
   - `UpdateAdmin` with `RoleIDs`: every requested role must have permissions subset of caller's effective permissions (checked before replacement/last-owner logic); role change session revocation unchanged.
   - Owner (all permissions) retains full ability to create/update/delete custom roles and assign built-in roles; built-in roles remain immutable/undeletable; Admin/Operator/Viewer/Auditor built-in behavior is unchanged (they lack `role:write`/`admin:write`).
2. **Last-owner concurrency:** add `LockTenantRoles(ctx, scope)` to `RoleRepository`; SQLite is a no-op because write transactions use `BEGIN IMMEDIATE` (serialized), PostgreSQL acquires `pg_advisory_xact_lock` keyed by `roles:<tenant>` inside the transaction. Call it at the start of `ensureOwnerRetained` so disable/delete/role-demotion last-owner checks serialize across transactions. Keep existing last-owner and session-revocation rules.

### Planned regression tests

- Custom role with only `role:write` cannot create/update roles with `admin:write`/unheld permissions, cannot add permissions to its own role, cannot alter/delete higher-permission custom roles; can still create roles within its authority.
- Custom role with `admin:write` cannot assign Owner/Admin/Viewer roles containing permissions it lacks; cannot create default Viewer admin if Viewer exceeds authority; can assign roles within its authority; Owner still can assign all roles/create any role.
- Built-in role behavior and existing RBAC/API tests remain passing; API-level test for escalation attempt returns `403`.
- Concurrent last-owner removal (two Owners concurrently disabling/demoting each other) leaves at least one active Owner and exactly one operation succeeds; store contract test for `LockTenantRoles` on SQLite/PostgreSQL.

## Scope confirmation before implementation

- No architecture/ADR change, no schema/migration change, no new dependency, no M3 work.
- Files expected to change: `internal/api/{handler.go,idempotency.go(new),api tests}`, `internal/app/{idempotency.go,roles.go,admins.go,app tests}`, `internal/store/store.go`, `internal/store/sqlite/repositories.go`, `internal/store/postgres/repositories.go`, `internal/store/storetest/contract_m2.go`; new remediation report/evidence files.
