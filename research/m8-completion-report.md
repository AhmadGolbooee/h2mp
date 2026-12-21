# M8 Completion Report — API, CLI & Subscriptions

- **Authorization:** M8 only (standalone API completion, `h2mp` CLI, subscriptions/client config renderer/QR, OpenAPI 3.1, pagination/filter/sort, config lifecycle/decommission, local server/system health, tests/docs/evidence). M9-M13 were **not** implemented.
- **Date:** 2026-12-21
- **Base:** M7 at `0f39c55`; M0-M7 history/ADRs preserved; untracked M2 fast-verification files preserved untouched.
- **Preflight/decisions:** `research/m8-preflight-report.md` (PROCEED; implementation defaults §9 recorded; no ADR change or architecture conflict).
- **Decision:** M8 complete within authorized scope. Exit gates G-B03 and G-B23 PASS; G-C17 API/CLI/renderer portion PASS with UI portion explicitly deferred to M9 (gate remains PARTIAL until UI parity); G-C15/G-C16 revisited only for M8 evidence and remain PARTIAL; all prior unrelated gate states preserved; no M9-M13 gate closed.

## 1. Approved scope, preflight and implementation decisions

- Preflight reviewed M8 plan, gate matrix, API/data-model/security/architecture docs, M0-M7 reports/code and pinned Core `v2.14.1` client URI source. No implementation code/migration changed before the preflight report; no architectural conflict found.
- Applied implementation defaults from `research/m8-preflight-report.md` §9:
  1. One active subscription per user (existing `uq_subscriptions_active_user`); create while active -> 409; revoked rows retained. Token `h2mp_sub_<8-hex-prefix>_<43-char base64url 32-byte CSPRNG secret>` stored only as prefix + keyed HMAC hash; shown once on create/rotate; never logged/audited/listed.
  2. Format allowlist exactly `uri|clash|singbox|json`; default formats = profile `subscription_formats` if valid/non-empty else `["uri","clash","singbox"]`; public format must be enabled; default `/sub/v1/{token}` prefers `uri` then first enabled.
  3. Optional independent subscription `expires_at`; omitted means no independent expiry (user expiry still enforced); no auto-renewal; PATCH/rotate accept `If-Match` version; rotate preserves expiry unless optional body supplied.
  4. Public base URL stays relative `url_path`; request `Host` is used only for wildcard listen-host fallback, never authorization.
  5. Signed cursor pagination via existing `app.CursorCodec`; default limit 50, max 200; stable `created_at DESC, id DESC` (ascending via `sort=created_at|created_at_asc`); allowlisted filters/sort; unknown query params rejected.
  6. CLI is a thin HTTP client; `0600` context file with references only; optional `0600` session file; loopback HTTP or HTTPS-only; `auth login/logout/me/change-password`; `init` local-only with TTY/`--secret-fd` one-time password delivery.
  7. `DELETE /instances/{id}` safely decommissions only stopped/failed instances synchronously (409 for running/provisioning/degraded); no instance metadata PATCH (no mutable metadata in domain); full removal deferred M11/M12.
  8. Profile-instance links exposed as ordered `instance_ids` (priority by index) via existing `profile_instances` table; no implicit all-instance fallback.
  9. QR uses pinned pure-Go `rsc.io/qr v0.2.0` (BSD-3-Clause) locally for PNG/SVG; no external service; dependency/provenance/constraints updated.
- No M9+ functionality added: no web UI, ACME/certs, firewall, backup, update/jobs/notify, remote mTLS Agent or multi-server. CLI deferred commands are explicit placeholders exiting 2.

## 2. Implemented functionality

1. **Subscription domain/persistence:** `domain.Subscription` validation, status/format allowlist, format JSON normalization, `ProfileInstance` validation; forward-only migration 0007 (`subscriptions.updated_at`, `version`); SQLite/PostgreSQL `SubscriptionRepository` (create/get/get-by-token-hash/get-active-by-user/list/versioned update/atomic rotate/increment-fetch) and `ProfileInstanceRepository` (ordered list/transactional replace); keyset `Query` methods for users/instances/operations.
2. **Subscription service:** token generation/hashing, create/list/get/PATCH/rotate/revoke/render, one-time secret results, audit events (`subscription.created/updated/rotated/revoked` with prefix only), eligibility using existing M7 quota evaluator and gap query read-only, profile-instance resolution, credential selection/decryption (generated recoverable credentials only), shared renderer invocation, ETag computation, generic public failure mapping.
3. **Public delivery:** `/sub/v1/{token}`, `/sub/v1/{token}/{format}`, `/sub/v1/{token}/qr` with per-token-hash+IP rate limiting, generic 404 for all ineligible/invalid cases, redacted problem `instance`, log path redaction, `ETag`/304, `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, fixed content types/filename, no token in audit/errors/logs.
4. **Shared client config renderer + QR:** `internal/clientconfig` renders official `hysteria2://` URI, Clash/Mihomo YAML, sing-box JSON and normalized JSON; allowlisted template parsing; default trusted CA/`insecure:false`; never emits `insecure:1`/`skip-cert-verify:true`; local PNG/SVG QR from the same package; checked-in fixtures.
5. **Access profile links/template validation:** `instance_ids` accepted/returned on profile create/update/get/list; `client_template` validated against allowlist at service layer (M6 `{"alpn":["h3"]}` compatible).
6. **API completion:** config validate `against` redacted diff, `/config/revisions` alias, `/config/rollback` (new revision + apply operation, idempotent, audited), safe `DELETE /instances/{id}`, read-only local `/servers*`, authenticated `/system/health`; M8 pagination/filter/sort for subscriptions/users/instances/operations; OpenAPI 3.1 generated from routes with M8 schemas/params/security (`1.0.0-m8`).
7. **CLI:** replaced M0 placeholder with thin client command tree: `version/help/init/status/doctor/auth/server/instance/config/user/subscription/operation/audit/apikey/profile`; named contexts, session login/CSRF, API key env/file, TTY/env/fd/stdin secrets, `--secret-fd` one-time output redaction, `--output table|json`, `--yes`, `--wait`, stable exit codes; deferred placeholders.
8. **Docs/evidence/scripts:** API/CLI/subscription/operations docs, persistence/provenance addenda, `scripts/m8-linux-tests.ps1`, evidence logs/README, completion report, progress update.

## 3. Changed files and components

- **New:**
  - Store/migration: `internal/store/migrations/{sqlite,postgres}/0007_subscription_version.sql`, `internal/store/subscription.go`, `internal/store/pagination.go`, `internal/store/{sqlite,postgres}/{subscription,pagination}.go`, `internal/store/storetest/contract_m8.go`.
  - Domain: `internal/domain/subscription.go`.
  - Renderer: `internal/clientconfig/{render.go,render_test.go,fixtures_test.go}`, `internal/clientconfig/testdata/m8/{uri.txt,clash.yaml,singbox.json,json.json}`.
  - App: `internal/app/{subscriptions.go,instances_m8.go,servers_m8.go,pagination_m8.go}`.
  - API: `internal/api/{handlers_subscriptions.go,handlers_servers.go,handlers_pagination.go,subscriptions_test.go,m8_completion_test.go}`.
  - CLI: `internal/cli/{client.go,context.go,output.go,commands_core.go,commands_resources.go,m8_cli_test.go}` (plus rewritten `cli.go`).
  - Scripts/docs: `implementation/scripts/m8-linux-tests.ps1`, `implementation/docs/{api-m8.md,cli.md,subscriptions-and-client-config.md,operations-m8.md}`.
  - Research: `research/m8-preflight-report.md`, `research/m8-completion-report.md`, `research/m8-evidence/README.md` + logs.
- **Modified:** `internal/store/store.go`, `internal/store/migrations/migrations_test.go`, `internal/store/{sqlite,postgres}/*_test.go`, `internal/store/storetest/contract.go`; `internal/app/authd.go`; `internal/api/{handler.go,handlers_users.go,handlers_instances.go,handlers_operations.go,problem.go,routes.go}`; `internal/cli/{cli.go,cli_test.go}`; `internal/testutil/repo_constraints_test.go`; `implementation/go.mod`, `implementation/go.sum`; `internal/authd/daemon_linux_test.go` (test-only wall-clock fixture shift, no production code); `docs/{persistence.md,provenance-and-dependencies.md}`; `research/progress.md`.
- **Preserved:** M0-M7 commits/ADRs/architecture; migrations 0001-0006; pinned Core binary/source; untracked `research/m2-fast-verification-*`.

## 4. Architecture and data flow

```text
h2mp CLI (thin HTTP client, 0600 context/session, no secrets in argv)
  -> HTTPS (or loopback HTTP) /api/v1 with Bearer API key or session cookie+CSRF
       -> existing auth/RBAC/tenant/idempotency/audit middleware
       -> app.Service (same services as direct API clients)
            -> store repositories (SQLite/PostgreSQL)
            -> clientconfig.Render (shared renderer) + QR (local, CLI or public endpoint)

Admin API /subscriptions -> token CSPRNG + keyed HMAC; prefix/hash stored; one-time token returned
Public GET /sub/v1/{token}[/{format}|/qr]
  -> rate limit token-hash + client IP
  -> lookup by token hash (constant-time compare)
  -> one transaction: status/expiry -> user active/expiry -> profile/links -> instances/config
       -> open gaps fail closed -> M7 quota evaluation (read-only, no reservations)
       -> recoverable active credential decrypt -> renderer -> ETag/headers -> fetch metadata
  -> any failure => generic 404 with /sub/v1/[redacted]; raw token never logged/audited
```

No new background workers, services, sockets or Core/Agent/authd protocol changes were introduced. The only schema change is migration 0007.

## 5. API completion, OpenAPI and pagination details

- New admin routes: `GET/POST /api/v1/subscriptions`, `GET/PATCH/DELETE /api/v1/subscriptions/{id}`, `POST /api/v1/subscriptions/{id}/rotate`, `GET /api/v1/subscriptions/{id}/render`; public `/sub/v1/{token}`, `/sub/v1/{token}/{format}`, `/sub/v1/{token}/qr`; `DELETE /api/v1/instances/{id}`, `GET /api/v1/instances/{id}/config/revisions`, `POST /api/v1/instances/{id}/config/rollback`; `GET /api/v1/servers`, `/servers/{id}`, `/servers/{id}/health`, `/servers/{id}/agent`; `GET /api/v1/system/health`.
- Additive fields: `AccessProfile.instance_ids`; validate response `base_generation`/`diff` when `against` supplied.
- Permissions reuse existing catalogue (`subscription:read/write`, `instance:*`, `server:read`, `user:read`, `operations:read`); service-layer `Authorize` plus tenant scope from principal; cross-tenant IDs 404.
- Pagination: subscriptions full cursor/filter/sort; users/instances/operations upgraded from limit-only to signed cursor + allowlisted filters/sort while keeping limit compatibility; unknown query params 422 `invalid_query`, invalid cursor 422 `invalid_cursor`, invalid values 422 `validation_failed`.
- OpenAPI 3.1: route-driven generation with exact parity test; version `1.0.0-m8`; path params for all placeholders (including `token`/`format`); query params for new/key list/render/QR/validate/usage/audit routes; request body `$ref` for M8 schemas; public routes `security: []`; M8 subscription/request schemas exclude token hash/secret material.

## 6. Subscription lifecycle, token handling and eligibility evidence

- Token: 32 random bytes via `crypto/rand`, base64url (43 chars) + 8-hex prefix; parsed with `SplitN(_, 2)` so secrets containing `_`/`-` remain valid (caught by rotation test); stored as `token_prefix` + `token_hash` (`hashToken` keyed HMAC); constant-time comparison on public lookup.
- Lifecycle tested end-to-end: create 201 one-time token; duplicate active 409; GET/list omit token/hash; PATCH requires If-Match (412 stale) and restricts formats/updates expiry; public format not enabled -> 404; rotate 201 new token, old token 404, new token 200, expiry preserved; revoke 204 idempotent, token 404, recreate allowed; audit has lifecycle actions without raw tokens.
- Eligibility tested: disabled user -> 404; re-enable -> 200; zero blocking quota (`disable`) -> 404; `notify_only` zero quota -> 200; open accounting gap affecting user+instance -> 404; API gap resolution -> 200; subscription expiry via clock advance -> 404; human credential recoverability limitation documented; public errors always generic 404 with redacted instance; log redaction canary test ensures token never appears in structured request logs.

## 7. Client config formats, TLS policy, QR and fixtures

- URI: official `hysteria2://` userinfo/host/port/path `/` + query `sni`/`pinSHA256` semantics matching pinned Core `clientConfig.URI()`/`parseURI()`; userpass uses `username:password`, proxy_password uses secret as userinfo username; no `insecure` query param emitted.
- Clash/Mihomo: `proxies:` list with `type: hysteria2`, name/server/port/password/sni/alpn and `skip-cert-verify: false`; YAML strings JSON-quoted; newline/control names rejected.
- sing-box: JSON outbounds with `type: hysteria2`, tag/server/server_port/password, TLS `enabled:true`, `server_name`, `insecure:false`, `alpn`.
- JSON: normalized doc `version/subscription_id/username/profile/servers[]` including URI and TLS metadata.
- Template allowlist (`name`, `server`, `sni`, `alpn`, `pin_sha256`): unknown/secret/insecure/skip keys, invalid host/pin/control chars rejected; M6 `{"alpn":["h3"]}` accepted; pin adds `pinSHA256` (no pin-only insecure mode).
- Fixtures in `internal/clientconfig/testdata/m8/` pinned by test; YAML/JSON parser assertions; forbidden insecure patterns asserted absent in all formats; tests cover missing instances/credential/unknown format/injection rejection.
- QR: local `rsc.io/qr` PNG/SVG; tests verify PNG signature/dimensions, module-by-module matrix equality against reference encoder, white quiet zone, SVG structure/no script, payload bounds; public and CLI QR paths use the same renderer package.

## 8. CLI implementation summary

- Thin client over `/api/v1`; context file `0600` (refs only), session file `0600`; Bearer token env/`H2MP_API_KEY`/token file; loopback HTTP or HTTPS-only with optional CA bundle; TLS verification always on; no `--insecure`.
- Commands implemented: `version`, `help`, `init` (local bootstrap, TTY/`--secret-fd`), `status`, `doctor`, `auth login/logout/me/change-password`, `server list/show/health/agent`, `instance list/create/show/delete/start/stop/restart/status`, `config show/validate/diff/rollback/apply`, `user list/show/create/update/enable/disable/delete/rotate-credential/kick`, `subscription list/show/create/update/delete/rotate/render` (with local `--qr`), `operation list/show/cancel/retry`, `audit list`, `apikey list/show/create/rotate/revoke`, `profile list/show/create/update/delete`.
- Global `--context/--output table|json/--config/--yes/--wait/--help`; stable exit codes 0/1/2/3/4/5/6 mapped from problem codes; destructive confirmations; `--wait` operation polling; `--secret-fd` writes one-time secrets to fd and recursively redacts secret occurrences (including `url_path`) from stdout.
- CLI integration test against a real local API handler covers login/change-password/re-login/session, status/doctor/me, instance YAML create/list/filter, config validate/diff/rollback confirmation, profile create/template validation, user secret-fd create/show/update, subscription create/render URI+Clash/QR/list/rotate/delete, API key secret-fd/revoke, audit/operation list, logout session removal and exit 3, table/JSON output, context secret scan, POSIX `0600` checks on Linux.
- Deferred commands (`cert`, `firewall`, `backup`, `update`, `job`, `notify`, `server add`) exit 2 with explicit deferred message.

## 9. Persistence, migration, upgrade and backup/restore evidence

- Migration `0007_subscription_version` added in both dialects; 0001-0006 untouched (migration checksum/name/count tests updated to 7).
- SQLite M7->M8 test seeds v6 schema with active subscription, upgrades to v7, verifies `updated_at=created_at`, `version=1`, preserved prefix/formats/fetch count, versioned update, rerun no-op, `VACUUM INTO` backup/restore schema v7, integrity `ok`, preserved versioned row; passed on Windows and Linux.
- PostgreSQL 16.2 `TestPostgresM8MigrationUpgradeFromM7` verifies equivalent upgrade/update/rerun; passed in WSL PostgreSQL suite.
- Shared contract suite `M8SubscriptionAndPaginationContracts` passed on SQLite (Windows/Linux) and PostgreSQL 16.2 (Linux).

## 10. Security controls and redaction

- Public token never in audit metadata (only prefix/ID), never in error detail/problem instance (`/sub/v1/[redacted]`), never in structured request logs (path redaction + canary test), never in response headers or CLI context/session files (tests scan context file and logs).
- One-time secrets (subscription token, generated user credential, API key, init one-time password) delivered once; CLI `--secret-fd` redacts from stdout; API never stores plaintext tokens/keys.
- Public responses fail closed with generic 404 for invalid/revoked/expired/disabled/over-quota/gap/format-not-enabled/no-credential/no-linked-instance states; rate limit token-hash+IP; CSRF/Origin/RBAC/tenant/cross-tenant 404 and If-Match concurrency verified by API tests; public route auth `security: []`.
- Renderer guarantees no insecure TLS flags; templates allowlisted; YAML/JSON values escaped; fixed content types and filenames; QR generated locally with no user-controlled SVG/script content.
- CLI rejects secrets in argv, never shell-executes, rejects non-loopback HTTP, keeps TLS verification on, enforces `0600` context/session files on POSIX, and prints only redacted problem details.
- `go test ./internal/testutil` secret/provenance/constraint scans pass; `scripts/ci.ps1` static checks pass.

## 11. Tests executed and exact results

| Check | Command / log | Result |
|---|---|---|
| gofmt | `gofmt -l .` (`gofmt.log`) | PASS (no files listed, exit 0) |
| go vet | `go vet ./...` (`go-vet.log`) | PASS (`vet_exit=0`) |
| Full Windows suite | `go test -count=1 ./...` (`go-test-all-windows.log`) | PASS (`test_rc=0`) all packages incl. M0-M7 + M8 tests |
| Windows CI | `implementation/scripts/ci.ps1` (`ci-windows.log`) | **CI: PASS** (`ci_rc=0`) incl. static/secret/provenance/build/M0 acceptance |
| Race attempt | `CGO_ENABLED=1 go test -race -count=1 ./...` (`go-test-race.log`) | **NOT VERIFIED** — `cgo: C compiler "gcc" not found` |
| M8 Linux integration | `implementation/scripts/m8-linux-tests.ps1` (`m8-linux-tests.log`) | **M8 LINUX TESTS: PASS** (`m8_script_rc=0`): Linux `h2mp` smoke; CLI tests (POSIX 0600); clientconfig/QR/fixtures; API M8 + OpenAPI; SQLite contracts + M7/M8 migration/backup; PostgreSQL 16.2 contracts + M8 upgrade (`LINUX_TEST_RC=0`) |
| M7 Linux regression | `implementation/scripts/m7-linux-tests.ps1` (`m7-regression-linux.log`) | **M7 LINUX TESTS: PASS** (`m7_regression_rc=0`): reproducible pinned Core build; M7 authd 12/12; real pinned-Core root E2E PASS (18.05 s); PostgreSQL contracts incl. M8 + M7 upgrade |
| M0-M7 Windows regression | included in full Windows suite | PASS |
| Secret/provenance/constraints | `TestM0StaticConstraints`, `TestM0SecretScan`, `TestM0Provenance` (CI/static) | PASS |

M7 regression note: `internal/authd/daemon_linux_test.go` had two real-wall-clock daemon tests using fixture users whose fixed expiry (2026-12-21 14:00 UTC) expired during M8 execution; a test-only helper shifts fixture expiry relative to `now`. No production authd code changed. The re-run M7 harness passed fully.

## 12. Tests not executed, skipped and reasons

- `go test -race ./...` **NOT VERIFIED** (no GCC/CGO on Windows or WSL); no pass claimed.
- QR camera/independent decoder decode not executed; structural matrix/SVG checks against reference encoder used.
- Real Clash/Mihomo, sing-box or mobile client binaries not executed; fixture YAML/JSON parser validation and schema assertions used. Official Core client binary tunnel handshake with M8 fixture not executed; URI semantics checked against pinned Core source.
- UI/Playwright parity (M9) not executed/implemented; OpenAPI-generated client generation not executed beyond route/spec parity.
- Separate subprocess argv/process-list scan not implemented; in-process argv rejection and secret canaries cover CLI behavior.
- Windows PostgreSQL DB tests skip without DSN; Linux WSL PostgreSQL 16.2 covers them.
- Long fuzz/scale/chaos/VM matrix/installer/backup/update/ACME/firewall/remote mTLS remain M9-M13 or later M11/M12/M13 scope.

## 13. Gate-by-gate status

- **G-B03 PASS (M8 client TLS policy):** default trusted CA/`insecure:false`; renderer tests assert no `insecure:1`/`skip-cert-verify:true` in URI/Clash/sing-box/JSON; template allowlist rejects insecure keys; pin is additional CA-verified pin (pin-only insecure not offered and documented); M6/M7 prior CA/pin evidence preserved.
- **G-B23 PASS (subscription format scope/real-client fixtures):** OQ-12 default scope implemented (`uri` + Clash/Mihomo + sing-box + admin JSON); checked-in fixtures parsed in tests; no insecure default; support matrix/best-effort/limitations documented in `docs/subscriptions-and-client-config.md`. Limitation: third-party client binaries not executed (fixtures/parser tests used), documented for evidence transparency.
- **G-C17 PARTIAL (API/CLI/renderer portion complete; UI deferred M9):** shared renderer used by admin render, public delivery and CLI QR; OpenAPI route parity; CLI calls same API services/audit; real fixture parser tests; ETag/no-store/no-referrer/rate limits; disabled/expired/rotated/revoked token tests; header-injection/template tests. UI parity and UI-side evidence remain M9; gate not closed.
- **G-C15 PARTIAL (M8 revisit only):** subscription token log/error/audit/context redaction canary tests added; full backup/export/diagnostics/retention canary coverage remains M11.
- **G-C16 PARTIAL (M8 revisit only):** M8 API RBAC/CSRF/cross-tenant/rate-limit/idempotency/If-Match tests and CLI auth/session/CSRF integration tests added; full UI/step-up coverage remains M9/M11.
- Prior gates (M0-M7: G-B01/B02/B04/B05-B09/B24, G-C01/C04/C05/C06/C10/C14, G-E04 etc.) preserved unchanged; no M9-M13 gate closed.

## 14. Dependencies and license changes

- Added `rsc.io/qr v0.2.0` (BSD-3-Clause) for local QR PNG/SVG; resolved from local module cache (`GOPROXY=off`); import restricted to `internal/clientconfig/`.
- Added `gopkg.in/yaml.v3 v3.0.1` (MIT/Apache-2.0 dual) for CLI config file parsing and Clash fixture parsing in tests; import restricted to `internal/cli/` and `internal/clientconfig/`.
- `internal/testutil/repo_constraints_test.go` allowlists extended for these modules, `internal/cli/` HTTP/URL imports, `internal/clientconfig/` net/url imports, and `internal/app/` host validation. `go.mod` lists both as direct requires; `go.sum` updated from cache.
- No Core/Agent/authd/helper dependency changes; Core pin/source/hash unchanged. Provenance documented in `docs/provenance-and-dependencies.md`.

## 15. Git commits and evidence pointers

- Base: M7 HEAD `0f39c55`.
- M8 implementation commits (this branch):
  - `d30a3d4` — subscription migration 0007, domain/store repositories and contracts.
  - `75cc8ec` — shared client config renderer (URI/Clash/sing-box/JSON), QR and fixtures.
  - `3c815d4` — subscription services/public delivery, config lifecycle, servers/health, pagination and OpenAPI.
  - `451cd4a` — `h2mp` CLI thin client, contexts/auth, commands, secret-fd delivery and tests.
  - Final commit containing this report, docs, `scripts/m8-linux-tests.ps1`, authd wall-clock test fix, evidence logs/README, preflight report and progress update (hash recorded in follow-up hash-record commit).
- Evidence: `research/m8-evidence/README.md` and logs `gofmt.log`, `go-vet.log`, `go-test-all-windows.log`, `ci-windows.log`, `go-test-race.log`, `m8-linux-tests.log`, `m7-regression-linux.log`.
- Docs: `implementation/docs/api-m8.md`, `cli.md`, `subscriptions-and-client-config.md`, `operations-m8.md`, `persistence.md` §6, `provenance-and-dependencies.md` M8 section.

## 16. Scope confirmation, stop and review

- M8 implementation covers only authorized M8 scope. No M9-M13 functionality was started: no web UI, ACME/certs/firewall, backup/restore engine, signed updates/jobs/notifications, remote mTLS Agent/multi-server. No M9-M13 gates were closed.
- Pinned official Core `v2.14.1` (`9e099131c474a699d2c310bab676d0d717c497f0`) remains unchanged; migrations 0001-0006 unchanged; M0-M7 history/ADRs preserved; untracked M2 fast-verification files untouched.
- **STOP:** M8 is complete within authorized scope. M9-M13 require explicit user approval before any work begins.
