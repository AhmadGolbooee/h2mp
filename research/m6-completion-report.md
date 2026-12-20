# M6 Completion Report — Auth Daemon & User Authentication

- **Authorization:** M6 only (independent `h2mp-authd`, official Hysteria Core callback integration, client users/credentials/access profiles/authentication policies, signed offline snapshots, Core auth config/TLS trust, audit). M7+ was not implemented.
- **Date:** 2026-12-21
- **Base:** M5 at `9738545`; M0–M5 history/ADRs preserved; untracked M2 fast-verification files remain untouched.
- **Implementation commits:**
  - `d7ba5d7` — M6: add independent auth daemon, signed snapshots, TLS PKI and callback server
  - `5ed6049` — M6: add client users, credentials, policies, persistence, API and Core callback config
  - `84c9278` — M6: wire CP authd socket, coordinator, units, harness, docs and constraints
  - `637bd10` — M6: verify Core wrong-secret, wrong-SAN and expired-certificate rejection
  - `research/m6-evidence/` + completion/preflight/progress commit follows (hash recorded in hash-record follow-up commit)
- **Decision:** M6 complete within authorized scope. No ADR change, no database schema migration, no new H2MP Go module dependency; API additions are additive and documented in `docs/authd.md`.

## 1. Four approved decisions and how they were implemented

1. **Decision 1 — Approved option 1-A (URL userinfo / Basic Authorization header).**
   - CP generates a CSPRNG 32-byte URL-safe secret per instance (independent across instances), reserves a loopback adapter port (`20000–29999` in existing `port_allocations`), renders `auth.http.url` as `https://<instance-id>:<secret>@127.0.0.1:<port>/auth`, and stores the config document encrypted with the existing M2 envelope cipher.
   - M5 URL validation was minimally extended to accept/validate userinfo (`/auth` exact route, HTTPS only, loopback IP only, explicit port, strong 32–256 char secret, no query/fragment) while preserving all M5 validation. API clients cannot supply callback userinfo; CP injects it; API redaction strips userinfo and exposes only sanitized URL + `http_credentials_configured`.
   - Core HTTP client conversion of URL userinfo to `Authorization: Basic` was verified with the **actual pinned Core binary** through the real authd listener (`TestM6OfficialCoreAuthdEndToEnd`): valid `alice:<secret>` client echo succeeds; wrong user secret, wrong instance userinfo and wrong callback secret are rejected; direct callback tests verify missing/wrong Basic -> 401 and wrong user credential -> 200 `{ok:false}`. Authd never emits redirects/Location headers; Core default redirect behavior therefore cannot redirect callback credentials.
   - No URL userinfo/Basic value/secret appears in API responses, logs, audit metadata, authd state/snapshot, status or test canary scans.
2. **Decision 2 — Approved option 2-A (instance-scoped TLS trust).**
   - Authd owns a local ECDSA P-256 CA and per-instance ECDSA P-256 certificates with IP SAN `127.0.0.1` (and DNS SAN `localhost`), 90-day leaf validity, renewal within 30 days of expiry, CA private key `0600` only in authd private state, public CA only at `/run/h2mp-authd/ca.pem` (`0644`).
   - `h2mp-instance@.service` sets `Environment=SSL_CERT_FILE=/run/h2mp-authd/ca.pem`; no OS trust-store mutation, no root trust-store workflow, no `insecure:true`; `auth.http.insecure: false` is rendered and validated.
   - Actual pinned Core E2E verifies valid CA/IP SAN authentication succeeds, wrong CA fails, wrong certificate SAN fails, expired certificate fails, and valid auth resumes after restoring correct CA/config. Portable PKI tests additionally verify IP SAN, untrusted CA, expired validity, file modes, leaf renewal and runtime CA recreation after removal.
3. **Decision 3 — Approved option 3-A (offline policy).**
   - Snapshot TTL default/cap 900 s, max future skew 60 s, missing/expired snapshot fails closed for new auth, existing authenticated sessions continue, fail-closed at wall or monotonic deadline, version/identity/signature checks, monotonic receipt cap against wall rollback, atomic safe replacement, per-instance isolation, `0600` cache/state.
   - Deterministic fake-clock tests cover valid/missing/expired/TTL-zero/future-within-skew/future-beyond-skew/wall-rollback/monotonic-cap/tamper/wrong-key/wrong-instance/wrong-tenant/same-version/replay/rollback/refresh/safe-replacement/restart persistence. E2E confirms CP stop allows instance1 (TTL 900) auth from snapshot while instance2 (TTL 1) rejects new auth after expiry; existing tunnel continues after authd stop.
   - M6 only inspects administrative status including `quota_exceeded`; it does **not** implement usage accounting, quota calculation/reservation/enforcement, quota sweeps, `/kick`, billing or subscriptions. G-B06/G-B09 quota-dependent criteria are explicitly left PARTIAL for M7.
4. **Decision 4 — Approved option 4-A (per-instance listeners).**
   - One `h2mp-authd` process/unit per node (`User=h2mp-authd`, `Group=h2mp`, no root/capabilities), serving one separate loopback HTTPS listener per HTTP-auth instance with independent port, secret verifier, TLS certificate, signed snapshot cache, rate-limit buckets, concurrency semaphore, counters and health/readiness.
   - Ports allocated/validated via existing `port_allocations` (tcp/adapter); duplicate ports state rejected; bind failure/invalid snapshot/rate-limit/concurrency for one instance leaves other listeners operational and healthy. E2E creates two instances and verifies distinct ports/secrets/certs, cross-instance secret rejection, and per-instance/offline isolation.

## 2. Implemented functionality

1. **Independent `h2mp-authd`:** separate binary `cmd/h2mp-authd` + hardened unit; strict owner-only config (`0600`), state/runtime dirs, control Unix socket with peercred allowlist, per-instance HTTPS listeners, bounded request size/timeouts/concurrency, per-instance rate limiting, structured secret-safe logging, health/readiness/statistics, graceful shutdown, cached-state restart. No Agent/helper embedding; no master key; no DB access.
2. **Pinned Core callback:** exact `POST /auth` JSON `{addr, auth, tx}` -> HTTP 200 `{ok, id}`; strict JSON duplicate-key/unknown-field/type/required validation; exact Basic Authorization instance-id/secret constant-time verifier; malformed/oversized/wrong method/route/content-type rejections; no redirects; fail closed. Core-observed `addr` validated IP:port and used for rate limiting.
3. **Signed snapshots/offline decisions:** Ed25519 key derived from existing M2 master key via domain-separated label; snapshot v1 schema with instance/tenant/version/issued_at/TTL/policy/verifier pepper/users; Argon2id PHC verifier for human passwords and keyed HMAC verifier for generated high-entropy credentials; cache validation/TTL/skew/monotonic/rollback/tamper/replacement; per-instance cache.
4. **Users/credentials/profiles/policies:** additive API `GET/POST /api/v1/users`, `GET/PATCH/DELETE /users/{id}`, `POST /users/{id}/enable|disable`, `POST /users/{id}/credentials/rotate`, `/api/v1/access-profiles*`, `/api/v1/auth-policies*`; RBAC/tenant scope/CSRF/idempotency/OpenAPI; one-time CSPRNG credentials shown once, encrypted recoverable ciphertext + keyed HMAC lookup; optional human password uses Argon2id PHC only; rotation revokes prior credential/increments version; soft delete revokes credentials; no secrets/hashes in API reads.
5. **Live CP decision + identity mapping:** protected CP Unix socket (`/run/h2mp/authd.sock`, peercred authd UID) `POST /internal/authd/v1/decision`; CP service resolves `userpass`/`proxy_password`, checks credential/version/status/expiry + user status/expiry, returns stable client user UUID as Core `id`; authd falls back to signed snapshot only on CP transport/timeout/503 and fails closed on malformed/internal errors.
6. **CP coordination:** CP server `authdControlSocket` coordinator periodically pushes signed `AuthdState` to authd control socket (`PUT /v1/state`), verifies per-instance readiness, and `core.config.apply` for HTTP auth calls `EnsureInstance` before enqueue (503/failure closes apply if authd/listener not ready). Source state changes trigger immediate sync.
7. **Core config/TLS integration:** per-instance URL userinfo + adapter port allocation/reuse; `insecure:false`; `SSL_CERT_FILE` in instance unit; Core config redaction; M5 apply/rollback and cert-only reload preserved; M5 API compatibility preserved.
8. **Audit:** authd queues bounded decision events (`audit-queue.jsonl`, `0600`) and flushes batches to CP internal `POST /internal/authd/v1/audit`; CP appends to existing tenant hash chain via transaction with closed action names (`auth.client.success/failure/rate_limited/malformed/unauthorized/error`) and metadata (event id, instance/user id, username, closed reason, source/client addr, credential kind/version) without credentials. User/credential/profile/policy mutations audited in same transaction with documented actions.

## 3. Changed files and components

- **New:** `cmd/h2mp-authd/main.go`; `internal/authd/{types,keys,snapshot,ratelimit,config,pki,daemon,cpclient,auditqueue,strictjson,peercred_linux,peercred_other}.go`; tests `internal/authd/{authd_test,daemon_linux_test}.go`; `internal/domain/authd.go`; `internal/store/{sqlite,postgres}/authd.go`; `internal/store/storetest/contract_m6.go`; `internal/app/{authd,instances_m6}.go`; `internal/api/{handlers_users.go,users_test.go}`; `internal/core/{callback.go,callback_test.go}`; `internal/server/{authd_internal.go,peercred_linux.go,peercred_other.go}`; `internal/helper/{m6_integration_linux_test.go,units/h2mp-authd.service}`; `scripts/m6-linux-tests.ps1`; `docs/authd.md`; `research/m6-evidence/` and completion report.
- **Modified:** `internal/app/{service.go,instances.go}`; `internal/api/routes.go`; `internal/core/config.go`; `internal/store/{store.go,sqlite/repositories.go,postgres/repositories.go,storetest/contract.go}`; `internal/server/{server.go,cli.go}`; `internal/helper/{install.go,helper_test.go,root_linux_test.go,units/h2mp-instance@.service,units/h2mp-server.service}`; `internal/testutil/repo_constraints_test.go`; `scripts/{build.ps1,build.sh}`; `docs/{development.md,provenance-and-dependencies.md}`; `research/{m6-preflight-report.md,progress.md}`.
- **Preserved untouched:** M0–M5 prior commits, ADRs/architecture docs, Phase 1–5 research/PoCs, untracked M2 fast-verification files.

## 4. Auth Daemon lifecycle and architecture

```text
Core (hysteria, unprivileged)
  -> POST https://127.0.0.1:<authd_port>/auth
     URL userinfo -> Authorization: Basic <instance-id:secret>
     TLS verified by authd local CA via instance unit SSL_CERT_FILE=/run/h2mp-authd/ca.pem
       -> h2mp-authd (separate unprivileged unit/process)
            per-instance listener/cache/limiter/semaphore/health/TLS cert snapshot
            -> live CP decision over /run/h2mp/authd.sock (peercred authd UID)
            -> on CP transport/timeout/503: signed snapshot offline decision (TTL 900s, skew 60s, monotonic cap)
            -> bounded local audit queue -> CP internal audit socket -> M2 hash chain
CP (h2mp-server, unprivileged)
  -> user/profile/policy/config encrypted revisions + port allocations
  -> BuildAuthdState signed snapshots -> authd control socket /run/h2mp-authd/control.sock (peercred CP UID)
  -> sync loop + EnsureInstance readiness before core.config.apply
Agent (h2mp-agent, unprivileged)
  -> existing ops/desired-state/helper flow only; no callback embedding; no authd dependency
```

- Authd startup: strict config load, private state dirs/PKI CA ensure/publication, persisted cache load, control socket start, cached listener restore, audit loop. Shutdown gracefully closes listeners/control/queue flush. Restart from cached state works with CP down (E2E proven).
- Independence: Agent stop/restart does not affect authd or already-running Core; CP stop leaves authd serving from fresh signed snapshot until TTL then fail-closed for new auth; authd stop denies new auth but existing authenticated Core QUIC tunnel continues (E2E `echoOnce` through already-established client after authd stop); Core remains active. Helper remains only root process; Core runs as `hysteria`; authd/Agent UIDs asserted (`h2mp-authd`, `h2mp-agent`).

## 5. Exact Core callback contract

Verified from pinned source (`extras/auth/http.go`, `core/server/server.go`, `app/cmd/server.go`): `POST` to `auth.http.url` with `Content-Type: application/json`, body `{"addr": string, "auth": string, "tx": uint64}`. `addr` is `h.conn.RemoteAddr().String()` (Core-observed QUIC peer); `auth` is client auth string; `tx` is client-declared Rx. Response must be HTTP 200 JSON `{"ok": bool, "id": string}`; any non-200/TLS/transport/JSON error or `ok:false` yields Core denial/masquerade. Core timeout is 10 s, no retries; callback is invoked once per QUIC connection (`authMutex`/`authenticated`), not per stream/session. `id` is stored as Core `authID` for traffic/online mapping; M6 returns the stable client user UUID. Valid callback denial returns HTTP 200 `{ok:false,id:""}`; malformed/unauthorized requests get 4xx; authd internal bound is 2 s.

## 6. Proof of Basic Authorization behavior using the actual Core

- The actual pinned Core binary (SHA-256 `a6890bfd...53db2`, v2.14.1) was run under real systemd as `hysteria` with generated config containing `auth.type: "http"`, `insecure: false`, and URL `https://<instance-id>:<secret>@127.0.0.1:<port>/auth`.
- Official Core client configured with `auth: "alice:<user-secret>"` connected through Core to a real echo server (`TestM6OfficialCoreAuthdEndToEnd`): payload echo succeeded only after authd verified the exact `Authorization: Basic` header derived from URL userinfo; authd audit chain recorded `auth.client.success` with user UUID = Core `id`.
- Actual Core negative cases passed: wrong callback secret in Core config -> client auth/echo failed; wrong certificate SAN (trusted test cert with SAN `192.0.2.99`) -> failed; expired trusted certificate -> failed; wrong runtime CA -> failed; after restoring correct config/CA, real client auth/echo succeeded.
- Direct HTTPS callback tests against real authd listener: missing Basic -> 401; wrong Basic secret -> 401; wrong instance username -> 401; wrong user credential -> 200 `{ok:false,id:""}`; valid -> 200 `{ok:true,id:"<user-uuid>"}`; malformed/duplicate-key JSON -> 400; oversized >4096 -> 413; wrong method -> 405; wrong route -> 404; wrong content-type -> 415; untrusted CA TLS handshake fails; non-loopback interface cannot connect.

## 7. TLS CA trust and certificate validation evidence

- Authd local CA `ca.key` `0600` in private state, runtime only `ca.pem` `0644`; per-instance leaf ECDSA P-256 `127.0.0.1` IP SAN (`0600` cert/key files); `h2mp-instance@.service` `Environment=SSL_CERT_FILE=/run/h2mp-authd/ca.pem`; Core process `/proc/<pid>/environ` assertion PASS.
- Actual Core E2E: valid CA/SAN auth PASS; wrong CA FAIL (client rejected); wrong SAN FAIL; expired cert FAIL; restore PASS; runtime CA removed/recreated test in PKI unit (`EnsureRuntimeCA`) PASS; wrong/expired/untrusted CA/tls verify unit tests PASS; leaf renewal after 61 days PASS.
- No system trust-store install, no root trust-store workflow, no HTTP fallback, no `insecure:true`.

## 8. Offline snapshot policy and clock-rollback evidence

- Unit tests (`internal/authd/authd_test.go`, WSL):
  - Valid snapshot allow; invalid credential; unknown user; disabled; expired user; credential expiry at T+10m; `quota_exceeded` administrative status deny; deleted deny; Argon2id and keyed-HMAC userpass; single-string proxy_password; user UUID mapping.
  - Missing snapshot deny; TTL 900 wall deadline `>=` deny; wall-clock rollback blocked by monotonic cap; 30 s behind bounded by monotonic cap; future +30 s within skew accepted with shorter validity; future +61 s rejected; already expired rejected; TTL >900 rejected; TTL 0 loaded as immediately expired (no offline grace); same-version replay/replay/rollback rejected; tampered payload/wrong signing key/wrong instance/wrong tenant rejected; invalid replacement leaves prior valid snapshot; refresh v2 accepted; multi-instance caches isolated.
  - Cache/state files persisted `0600`; no raw password in snapshot; snapshot signature/public key/key derivation tests.
- E2E (`m6-linux-tests.log`): CP stopped -> instance1 TTL 900 new client auth succeeds from snapshot; instance2 TTL 1 after 2.5 s denies new auth (Core active); direct callback to expired instance returns 200 `ok:false`; authd restart with CP still down reloads cached snapshot and new auth succeeds.

## 9. Multi-instance isolation evidence

- E2E creates two HTTP-auth instances (`m6auth1`, `m6auth2`): distinct allocated loopback ports, distinct callback secrets, distinct per-instance TLS certificates (`pki/instances/<id>.crt` differ), distinct signed snapshots/policies. Instance1 Basic credentials sent to instance2 listener -> 401; instance2 own Basic -> 200 `ok:true`; both official clients succeed while CP live.
- Daemon Linux tests: two listeners independent; cross-instance secret -> 401; duplicate state ports rejected; occupied port for instance C reports bind failure while instance A stays ready/working; invalid snapshot for instance B leaves A ready and B fail-closed; rate limiter per-instance isolation; concurrency saturation returns 503 without reaching CP and does not affect other instances; CP-unavailable fallback per instance.

## 10. Agent-independence evidence

- Actual authd process and actual `h2mp-agent` process run as separate UIDs; CP in-process server, helper root, real systemd Core. E2E:
  - Stop Agent process -> new official Core client authentication/echo succeeds; restart Agent -> heartbeat status running and auth succeeds.
  - Stop CP (server cancellation/close) -> authd continues live? CP internal socket gone; new client auth for instance1 succeeds from signed snapshot; after wait expired instance2 denies; authd restart from cache with CP still down succeeds.
  - Stop authd -> already-established client8 tunnel echo continues; a new official client fails authentication (fail closed); authd restart reloads cached state and new client succeeds.
- Authd does not embed Agent/helper; no Agent dependency in `internal/authd` imports; helper remains root; Core remains `hysteria`; no orphan/privilege escalation.

## 11. User authentication and identity mapping

- `userpass` auth string parses `username:password` (lowercased normalized username); `proxy_password` single string resolved via keyed proxy lookup hash. User lookup is tenant/instance-bound by listener/snapshot; CP live decision uses same tenant scope. Stable `id` returned to Core is client user UUID string; collisions impossible; disabled/expired/credential-revoked/expired-credential/unknown/`quota_exceeded` status denied. M6 does not assume callback is once-per-session; existing authenticated sessions are not terminated by authd/CP/Agent stops.
- Credentials: generated CSPRNG 32-byte URL-safe secret shown once; encrypted recoverable ciphertext with per-record AAD; keyed HMAC-SHA-256 lookup/verifier using M2 master-key-derived pepper; optional human `userpass` password uses M2 Argon2id PHC (only PHC stored; no ciphertext/plaintext); rotation increments version and revokes old active credential immediately; deleted user revokes active credentials. API never returns hashes/ciphertexts/secrets after creation/rotation.
- Brute-force: per-instance fixed-window limiter keyed on Core-observed `addr` and username, bounded key map fail-closed when full, plus per-instance concurrency semaphore; default 60 attempts/60 s; tests verify rate limit and concurrency.

## 12. Persistence and secret-management changes

- **No schema migration:** reused existing `users`, `user_credentials`, `access_profiles`, `authentication_policies`, `port_allocations`, `audit_events` tables. Added repository contracts/implementations for users/credentials/profiles/policies/port allocations and `Instances().ListAll` on SQLite and PostgreSQL; shared contract `M6ClientUserPolicyAndPortContracts` PASS on SQLite and PostgreSQL 16.2 (WSL m3 regression).
- Secrets use existing M2 master key/envelope cipher/Argon2id/HMAC primitives; snapshot signing key and credential pepper are domain-separated derivations from the M2 master key (no second master key). Callback secret encrypted inside existing `server_configurations.config_document` with existing AAD; authd stores only SHA-256 verifier, not raw callback secret. Snapshot contains Argon2id PHC or HMAC verifier material, never raw passwords. Local CA key/state/cache `0600`; runtime CA public `0644`; no world-readable secrets.

## 13. Security controls

- Fail closed on invalid/missing/expired/malformed snapshot, invalid credentials, malformed/oversized/unsupported callback requests, TLS verification errors, CP malformed/internal errors, concurrency saturation, listener unavailable. No internal error converts to auth success.
- Loopback-only listeners (`127.0.0.1:<port>`), HTTPS only, `insecure:false`; non-loopback interface connection-refused test PASS. Strict Basic auth, method/route/content-type/body bounds, duplicate-key strict JSON, 2 s timeout, per-instance semaphore/rate limit, no redirects from authd.
- No raw callback auth/Basic/secret logged/stored in audit/status/API; callback URL userinfo redacted in API metadata; status/health exposes counts/readiness only; authd config owner-only `0600`; helper remains only root; Core/Agent/authd unprivileged; systemd-analyze authd 2.8 OK, agent 2.6 OK, helper 3.8 OK, instance 3.0 OK, server 4.6 OK.
- Snapshot tamper/wrong-key/wrong-instance/wrong-tenant/version replay/rollback rejected; monotonic receipt cap prevents wall-clock rollback extension; safe replacement leaves prior valid snapshot; per-instance isolation prevents cross-instance secret/cert/snapshot/rate-limit reuse.
- No default credentials; user credentials CSPRNG; `command` auth rejected; `insecure:true`/non-loopback callback rejected; M5 update-check disable preserved.

## 14. Audit integration

- Authd decision events (`success`, `failure`, `denied` outcomes; reasons `ok`, `bad_credential`, `unknown_user`, `user_disabled`, `user_expired`, `user_deleted`, `user_quota_exceeded`, `credential_expired`, `credential_revoked`, `rate_limited`, `malformed_request`, `unauthorized_instance`, `unsupported_method`, `wrong_route`, `unsupported_media_type`, `payload_too_large`, `internal_error`) are queued locally bounded (`2048`, `0600`, crash-surviving JSONL), flushed in batches to CP, and appended to the existing M2 tenant hash chain with actor `system`/`authd`, resource `hysteria_instance`, metadata event id/user id/username/reason/client address/credential kind+version/authd timestamp (no auth string/secret).
- User/credential/profile/policy mutations append audit atomically in the same transaction (`user.created/updated/enabled/disabled/deleted`, `user.credential.rotated`, `access_profile.created/updated/deleted`, `auth_policy.created/updated/deleted`) with sanitized metadata.
- E2E verified `auth.client.success` present, audit chain verification PASS, and canary scans of audit metadata/API/logs/status for callback secret/user secrets/human password absent.

## 15. Dependency and license changes

- **No new Go module dependency**; `go.mod`/`go.sum` unchanged. M6 uses Go standard library crypto/TLS/HTTP/signing and existing `golang.org/x/crypto/argon2` via `internal/crypto`; `golang.org/x/sys/unix` (already pinned v0.51.0) extended to authd/server peercred. Core remains the unchanged official pinned binary (MIT upstream plus recorded upstream notices); no fork/sing-box/alternative core. `docs/provenance-and-dependencies.md` updated.

## 16. Tests executed and exact results

All logs in `research/m6-evidence/`:

| Check | Command / evidence | Result |
|---|---|---|
| Formatting | `gofmt -l .` (`gofmt.log`) | PASS (`gofmt_exit=0`) |
| Vet | `go vet ./...` (`go-vet.log`) | PASS (`vet_exit=0`) |
| Full Windows portable suite | `go test -count=1 ./...` (`go-test-all-windows.log`) | PASS (`test_exit=0`, all packages including M6 authd/API/app/core/store/constraints) |
| CI gates | `scripts/ci.ps1` (`ci-windows.log`) | **CI: PASS** (`ci_exit=0`): gofmt/vet/tests/fuzz seed/static/constraints/secret/provenance/build M0–M5 + authd binaries/M0 acceptance; race explicit **NOT VERIFIED** |
| Race detector | `CGO_ENABLED=1 go test -race -count=1 ./...` (`go-test-race.log`, `gcc-check.log`) | **NOT VERIFIED** — `cgo: C compiler "gcc" not found`, `race_exit=1`; no Windows/WSL GCC |
| Core reproducibility | `scripts/build-core.ps1` twice (`core-build-repro.log`) | PASS both builds identical SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size 25313440 |
| Core version identity | `dist/hysteria-linux-amd64 version` + pinned git metadata (`core-version.log`) | PASS v2.14.1, pin, release, go1.27.3, linux/amd64, quic-go pinned |
| M6 Linux portable + root E2E | `scripts/m6-linux-tests.ps1` (`m6-linux-tests.log`) | **M6 LINUX TESTS: PASS** (`m6_script_rc=0`): authd suite 9/9 PASS incl. snapshot/TTL/clock/tamper/replay/rate/limit/PKI/daemon listener isolation/concurrency/CP fallback; actual pinned Core + authd + Agent + helper + systemd E2E PASS (36.29 s) |
| M5 regression | `scripts/m5-linux-tests.ps1` (`m5-regression-linux.log`) | **M5 LINUX TESTS: PASS** (`m5_reg_rc=0`) incl. real pinned Core E2E |
| M4 regression | `scripts/m4-linux-tests.ps1` (`m4-regression-linux.log`) | **M4 LINUX TESTS: PASS** (`m4_reg_rc=0`) |
| M3/M2/PostgreSQL regression | `scripts/m3-linux-tests.ps1` (`m3-regression-linux.log`) | **M3 LINUX TESTS: PASS** (`m3_reg_rc=0`): M3 root helper/systemd/nftables/peercred PASS; SQLite/PostgreSQL 16.2 contracts incl. `M6ClientUserPolicyAndPortContracts` PASS |
| Unit hardening | `research/m6-evidence/systemd-analyze.sh` (`systemd-analyze-security.log`) | PASS: agent 2.6 OK, authd 2.8 OK, helper 3.8 OK, instance 3.0 OK, server 4.6 OK |

E2E (`TestM6OfficialCoreAuthdEndToEnd`) coverage details: real pinned Core binary offline build/install, production instance unit with `SSL_CERT_FILE`/update-check disabled, authd and Agent as separate unprivileged processes, CP in-process real sockets/DB, helper root, actual systemd units; valid official client echo through authd; wrong Core callback secret/SAN/expired cert/wrong CA failures; restore success; direct HTTPS callback contract matrix; loopback-only; two-instance port/secret/cert/snapshot isolation and cross-instance rejection; offline TTL 900 vs 1 expiry with CP stopped; existing tunnel continuity after authd stop; new auth fail-closed when authd down; authd restart from cache with CP down; Agent stop/restart independence; UIDs/process env/CA modes; audit chain and secret canary scans.

## 17. Tests not executed and reasons

- `go test -race ./...` **NOT VERIFIED** — GCC/CGO unavailable on Windows host and WSL; requires CI runner with C compiler.
- Windows PostgreSQL DB tests skip without `H2MP_TEST_POSTGRES_DSN`; PostgreSQL 16.2 contract/migration suite ran in WSL (`m3-regression-linux.log`) including M6 contracts.
- Production distro/arch VM matrix (Debian/RHEL/ARM), production installer/user creation/config provisioning, signed upstream release artifact/update workflow, long fuzz campaigns, full host posture scanner: M11/M13 (out of M6 scope/environment); helper install creates authd user/unit but authd config provisioning remains operator/M11 installer step.
- M6 excluded/M7+ not executed: traffic accounting/usage aggregation/quota calculation/reservation/enforcement/sweeps, session/kick/online, subscriptions/client profiles/CLI/UI, frontend, ACME/firewall/panel TLS, remote M12 CP decision channel/enrollment/mTLS/multi-server; M7+ tests not run/claimed.
- Opt-in root tests skipped in ordinary suites are reported: M5/M6 root tests require explicit env and ran in harness; `TestM4GWChild` is a test-only subprocess marker.
- Actual Core E2E tests cover wrong CA, wrong SAN, expired cert, wrong callback secret, wrong user credential, valid auth; no separate production distro CA-store test (not used by design).

## 18. Gate-by-gate status

| Gate | Status | Evidence / remaining criteria |
|---|---|---|
| G-B06 Offline authd verifier/signed snapshot/key custody | **PARTIAL** | Design frozen and implemented: Argon2id PHC + keyed HMAC verifier, Ed25519 signed snapshot v1 with M2 master-key-derived key, format/version/identity/TTL/skew, cache/state `0600`, tamper/wrong-key/wrong-instance/wrong-tenant/replay/rollback/no-raw-password/timing/matrix tests PASS. **Quota calculation/reservation/overrun tests remain M7**; `quota_exceeded` status deny is covered only as administrative status. |
| G-B07 Loopback HTTPS private-CA trust strategy | **PASS** | Decision 2-A implemented; process-scoped `SSL_CERT_FILE=/run/h2mp-authd/ca.pem`; actual pinned Core E2E valid/wrong-CA/wrong-SAN/expired/restore PASS; no OS trust-store mutation/fallback; `insecure:false`. Distro/arch matrix remains M11. |
| G-B08 Authd cardinality | **PASS** | Decision 4-A: one `h2mp-authd` unit/node serving per-instance loopback listeners; packaging/unit tests/systemd-analyze PASS; per-instance isolation/port collision/bind failure/invalid snapshot/rate-limit/restart independence PASS. |
| G-B09 Offline policy risk acceptance/defaults | **PARTIAL** | Owner approved TTL 900/max skew 60/fail-closed/new auth denied/existing continues/no-snapshot deny; defaults encoded/tested including clock rollback/monotonic/TTL boundaries. **Quota reservation/exact/overrun/conflict-reconciliation criteria remain M7.** |
| G-C05 Core↔authd loopback HTTPS `insecure:false` | **PASS** | Real pinned Core + systemd + authd HTTPS E2E PASS: verified local CA/valid SAN, wrong CA/secret/SAN/expired fail, TLS errors bounded, no `insecure:true`, loopback-only; WSL2 Ubuntu 24.04 environment; full distro matrix M11. |
| G-C15 Secret redaction/canary across all outputs | **PARTIAL** (improved) | M6 canaries absent from API/logs/audit/state/status/snapshot/E2E; full product-wide backups/exports/diagnostics/CLI/UI canary matrix remains M8/M11/later. |
| G-C16 Auth/session/CSRF/RBAC/API-key/rate-limit integration | **PARTIAL** (improved) | M6 user/profile/policy API reuses RBAC/tenant/CSRF/idempotency with tests; CLI/UI/step-up/full endpoint×role×tenant matrix remains M8/M9. |
| G-C01/C04/C06/C07, G-B10–B13, prior M2–M5 | preserved | M6 adds authd unit hardening 2.8 OK and authd/CA/state modes in E2E but full distro/installer/standalone posture scanner (M11), remote M12 protocol matrix, full fuzz/race remain PARTIAL/unverified; M5 G-B01–B04 PASS preserved; persistence freeze no migration preserved. |
| G-C10/C14, M7/M8+ gates | **not started / not claimed** | No traffic accounting, quota enforcement, kick/session mapping, subscriptions, frontend, ACME/firewall, remote multi-server, MCP implemented. |

## 19. Remaining risks and limitations

- M6 does not enforce quota/usage (explicit authorization); M7 must own `/traffic` polling/WAL/dedupe/quota/session/kick and close G-B06/G-B09 quota criteria.
- Authd single-node Mode A only; remote CP/mTLS live decision channel and multi-server snapshot fan-out remain M12. Local rate limiter is in-memory/single-process; distributed limits remain M12.
- Authd config file provisioning and service enablement are operator/M11 installer steps; helper install creates unit/user but not `/etc/h2mp-authd/authd.json`.
- Adapter port allocations are reserved in `port_allocations`; release on instance decommission/delete is not automated because M6 has no decommission API; operator/M7+ should reconcile stale allocations.
- Device/online/IP limit fields exist in auth policies but are not enforced in M6 (session/quota scope M7); per-user policy override not implemented (effective tenant/instance HTTP policy used).
- Master-key rotation changes snapshot public key; CP state refresh resets authd snapshot cache (fail closed during refresh), existing cached state needs refresh; production rotation procedure remains ops runbook/M11.
- Self-signed core instance certs only; managed config does not include ACME/obfs/masquerade/port-hopping (M10); no Core source changes/sing-box.
- Race detector NOT VERIFIED locally; full distro/arch/systemd/nftables matrix, production PostgreSQL profile, signed release/update, long fuzz, posture scanner remain M11/M12/M13.
- Core callback URL secret is necessarily present in the `0640 root:hysteria` Core config file (same trust boundary as stats/auth secrets) and encrypted at rest in CP; any host process with hysteria/root file access can read it; loopback HTTPS+Basic protects on-wire/other-user access.

## 20. Git commits

- `d7ba5d7` auth daemon, snapshots, PKI, callback server/tests
- `5ed6049` users/credentials/profiles/policies persistence/services/API/Core callback config
- `84c9278` CP authd socket/coordinator, units, harness, docs, constraints, build scripts
- `637bd10` real-Core E2E wrong secret/SAN/expired cert coverage
- `research/m6-preflight-report.md`, completion report, evidence, progress commit follows; hash-record follow-up commit updates this line. Prior M0–M5 commits not rewritten; untracked M2 files preserved.

## 21. Explicit confirmation no M7+ functionality

No M7 or later functionality was implemented: no traffic accounting/usage aggregation, quota calculation/reservation/enforcement/sweeps, billing, user traffic limits, automatic kick, `/online`/`/kick`/`/dump/streams` integration, subscriptions/client profile rendering, CLI/UI/frontend, ACME/DNS/panel TLS, firewall/port-hopping expansion, centralized multi-server/remote Agent enrollment/mTLS orchestration, production update/installer automation, or MCP. M6 only authenticates users and records administrative status (including `quota_exceeded` as status) without quota enforcement.

**M6 complete. Stop here and await explicit M7 authorization.**
