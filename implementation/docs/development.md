# Development Guide (M1)

## Prerequisites

- Go 1.26 or newer (validated locally with Go 1.27.3).
- Git (workspace initialized at M1 with M0 baseline commit).
- M1 uses two approved third-party Go modules (`modernc.org/sqlite` v1.64.0 and `github.com/jackc/pgx/v5` v5.13.0) plus transitive dependencies pinned in `go.mod`/`go.sum`; see `docs/provenance-and-dependencies.md`.
- Windows: PowerShell 5.1+ for `.ps1` scripts.
- POSIX shell + `gofmt`/`go` for `.sh` scripts / Makefile.
- PostgreSQL integration tests require a running server and `H2MP_TEST_POSTGRES_DSN`; without it, PostgreSQL tests skip with a clear message. Local M1 validation used portable PostgreSQL 16.2 in WSL (test-only, not shipped).
- A C compiler is required only for Go's `-race` detector; if unavailable locally, `ci` reports **NOT VERIFIED** for the race step (CI Linux runners normally provide one).

## Layout (M0 + M1)

```text
cmd/h2mp/              placeholder CLI entrypoint
internal/cli/          command dispatch/usage
internal/version/      build metadata
internal/config/       precedence/redaction skeleton + JSON file loader
internal/logging/      slog JSON logger + redaction
internal/release/      Ed25519 manifest sign/verify scaffolding
internal/domain/       pure domain model: UUIDv7 IDs, validators, entities, state machines, quota windows, audit hashing
internal/crypto/       master-key custody, AES-256-GCM envelope encryption/rewrap, keyed HMAC
internal/store/        repository contracts, errors, migration runner contracts
  migrations/          embedded SQLite/PostgreSQL SQL migrations + parity/checksum tests
  sqlite/              SQLite WAL adapter (modernc.org/sqlite)
  postgres/            PostgreSQL adapter (pgx/v5 stdlib) + roles.sql template
  storetest/           shared dual-dialect contract suite
internal/testutil/     test helpers + repo constraint/secret/provenance tests
migrations/            policy placeholder README (embedded SQL lives under internal/store/migrations)
web/                   placeholder README only (no frontend)
deploy/                placeholder README only (no units/installer)
docs/                  architecture, development, persistence, provenance, threat model
scripts/               PowerShell + POSIX shell commands
ci/                    CI template and branch protection notes
```

## Commands

Windows (PowerShell):

```powershell
./scripts/ci.ps1                 # full M0 gates + build + acceptance
./scripts/build.ps1              # build dist/h2mp (Linux amd64) + dist/h2mp.exe + placeholder manifest
./scripts/static-check.ps1       # repository constraints/secret/provenance checks
./scripts/manifest-verify.ps1    # release package tests (+ generated artifacts if -ManifestDir)
./scripts/acceptance-m0.ps1      # M0 acceptance checks (builds unless -NoBuild)
```

POSIX (Linux/macOS/WSL with Go installed) and Makefile:

```sh
./scripts/ci.sh
make ci
make fmt vet test fuzz static build manifest-verify acceptance
```

Direct Go commands:

```sh
gofmt -l .
go vet ./...
go test -count=1 ./...
go test -race ./...                 # requires C compiler
go test -run='^$' -fuzz=FuzzDecodeManifest -fuzztime=2s ./internal/release
go test ./internal/store/sqlite ./internal/domain ./internal/crypto ./internal/store/migrations -count=1 -v
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags "-X h2mp.local/h2mp/internal/version.Version=0.0.0-m0 \
            -X h2mp.local/h2mp/internal/version.Commit=unknown \
            -X h2mp.local/h2mp/internal/version.Date=2026-12-19T00:00:00Z \
            -X h2mp.local/h2mp/internal/version.Dirty=false" \
  -o dist/h2mp ./cmd/h2mp
```

## PostgreSQL integration tests (M1)

```powershell
# With any reachable PostgreSQL database (URL form recommended):
$env:H2MP_TEST_POSTGRES_DSN = "postgres://user@127.0.0.1:5432/postgres?sslmode=disable"
go test ./internal/store/postgres -count=1 -v
```

The PostgreSQL test suite creates/drops isolated temporary schemas per test. In this Windows environment (no local PostgreSQL service and no C compiler), M1 validation compiled Linux test binaries and ran them in WSL against portable PostgreSQL 16.2 with trust auth on loopback; this is test-only infrastructure, not a production deployment. Without `H2MP_TEST_POSTGRES_DSN`, PostgreSQL tests skip and report that explicitly.

SQLite mode/permission tests run on Windows with mode enforcement skipped; the Linux SQLite/crypto test binaries verify `0700` directories and `0600` files on POSIX. See `docs/persistence.md` for schema/migration/security decisions.

## M9 frontend / browser tests (embedded SPA)

M9 adds a Node/Vue toolchain under `implementation/web` and embeds the production build from `implementation/internal/web/dist`. Node/npm are build/test-only; Go builds/tests remain CGO-free and do not require Node.

```powershell
Set-Location implementation/web
npm ci
npm run typecheck
npm run lint
npm test
npm run build          # writes ../internal/web/dist (committed for offline Go builds)
npm run test:e2e       # starts go run ./scripts/e2e-server (real SQLite server) on 127.0.0.1:18080
```

- The Playwright web server is a test-only fixture (`scripts/e2e-server`) using the real server/API/SQLite; it seeds a tenant/profile/instance and logs in as `owner` / `e2e-owner-passphrase-123` for preview. It is not a production entrypoint.
- Linux/PostgreSQL/WSL regression harness: `implementation/scripts/m9-linux-tests.ps1` (cross-compiles Linux test binaries, runs SQLite full contracts, API/app/server/CLI/clientconfig tests, M9 backup/cron/monitor/logging/embedded-SPA tests and real PostgreSQL 16.2 contracts via `research/m2-evidence/run_m2_linux_tests.sh`).
- Evidence commands/logs are archived under `research/m9-evidence/`; the M9 completion report records exact results and skipped/not-verified items.
- Race detector remains **NOT VERIFIED** on this Windows/WSL environment without GCC/CGO; no pass is claimed.

`scripts/build.ps1`/`build.sh` inject the version/commit/date/dirty values and also generate a placeholder `dist/manifest.json`, `dist/manifest.sig`, `dist/public.key` using an **ephemeral test key** through the Go release test (`TestPlaceholderArtifactsForBuiltBinary`). No production signing key is created or stored in M0.

## CLI behavior (M0)

- `h2mp version` — text build info.
- `h2mp version --json` — deterministic JSON with `version`, `commit`, `date`, `dirty`, `go_version`, `os`, `arch`.
- `h2mp --help` / `h2mp help` — usage listing `version` and `help`.
- Unknown command/option — stable error to stderr, exit code 2, no stack trace.
- No network/listeners/file writes.

## M2 additions (identity, API, audit, server)

- Additional approved module: `golang.org/x/crypto` v0.62.0 (BSD-3-Clause) used only under `internal/crypto/` for Argon2id (`golang.org/x/crypto/argon2`).
- New packages/layout:
  - `internal/crypto/` — M2 `password.go` (Argon2id PHC), `token.go` (CSPRNG tokens/API keys, keyed hash, derived pepper/cursor keys), `totp.go` (RFC 6238, ±1 skew, monotonic counter).
  - `internal/app/` — bootstrap, login/lockout/session/password/TOTP services, RBAC + API-key services, audit sanitization/query/cursor pagination, idempotency, envelope secret integration.
  - `internal/api/` — `/api/v1` route registry, strict JSON/problem+json, security headers, request IDs, trusted-proxy IP resolution, CSRF/Origin, rate limit, idempotency, OpenAPI 3.1 skeleton.
  - `internal/server/` — HTTP server wiring, master-key fail-closed startup, loopback default/TLS enforcement, graceful shutdown, local bootstrap/keygen CLI helpers.
  - `cmd/h2mp-server/` — `h2mp-server` entrypoint (`serve` default, `bootstrap`, `keygen`, `version`).
  - `internal/config/retention.go` — G-B19 retention defaults exposed by `/api/v1/system/info`.
  - `docs/identity-api.md` — M2 auth/RBAC/audit/API/server contract and limitations.
- Local workflow:

```powershell
# Generate a local master key (owner-only; refuses overwrite), bootstrap locally, then run server
go run ./cmd/h2mp-server keygen --path "$env:TEMP\h2mp-m2\master.key"
go run ./cmd/h2mp-server bootstrap --db "$env:TEMP\h2mp-m2\h2mp.db" --master-key "$env:TEMP\h2mp-m2\master.key"
go run ./cmd/h2mp-server serve --db "$env:TEMP\h2mp-m2\h2mp.db" --master-key "$env:TEMP\h2mp-m2\master.key" --listen 127.0.0.1:8080
```

- Non-loopback listeners require `--tls-cert` and `--tls-key`; trusted proxies are disabled unless `--trusted-proxy` CIDRs are supplied.
- M2 tests: `go test -count=1 ./internal/crypto ./internal/app ./internal/api ./internal/server ./internal/store/sqlite ./internal/testutil`; PostgreSQL contract tests include the M2 suite and v4→v5 audit backfill when `H2MP_TEST_POSTGRES_DSN` is set.
- Constraint tests now allow `net/http`/`net`/`net/netip` only in `internal/api/` and `internal/server/`, `os/signal`/`syscall` only in `internal/server/`/`cmd/h2mp-server/`, `net/url` only in URL-parsing packages (crypto TOTP URI, API, server, store DSN handling), and `golang.org/x/crypto/argon2` only in `internal/crypto/`. `os/exec`, shell invocation, and cgo remain forbidden.
- `scripts/build.ps1` and `scripts/build.sh` also build `h2mp-server` next to `h2mp`.

## M3 additions (privileged helper & system operations)

- New packages/layout:
  - `cmd/h2mp-helper/` — root helper CLI (`serve`, `install`, `version`).
  - `internal/helper/` — strict framed RPC, peercred, fixed file writes, systemd lifecycle, nftables foundation, bounded diagnostics, embedded hardened unit templates, install slice.
  - `internal/helper/units/*.service` — embedded hardened helper/server/instance templates.
  - `docs/helper-protocol.md` — closed RPC operation/error schemas, privilege boundary and limitations.
- `golang.org/x/sys/unix` is now a direct dependency (already pinned at v0.51.0) used only under `internal/helper/` for `SO_PEERCRED`, dir-fd/openat/`O_NOFOLLOW`, fsync/rename and owner/mode verification. No new module was introduced.
- Helper tests are split: portable protocol/firewall/install tests run on Windows; Linux root integration tests require `H2MP_M3_ROOT_TESTS=1` and euid 0 and are run from WSL root after cross-compilation. They are never reported PASS on Windows.
- Linux M3 test harness:

```powershell
# Requires WSL2 Ubuntu root with systemd running and nftables installed (test environment).
./scripts/m3-linux-tests.ps1
```

The script cross-compiles the Linux helper/M2 test binaries, runs root peercred/file/systemd/nftables integration tests, then reruns the M2 Linux regression suite. `scripts/m3-linux-tests.ps1` is test-only; production helper/server paths are fixed by the embedded systemd units and `h2mp-helper install`.

- Build scripts now also build `h2mp-helper` for Windows/Linux. Root integration tests create temporary units/tables/users and clean up; they do not install production units or users.

## M4 additions (local Agent & operations engine)

- New packages/layout:
  - `cmd/h2mp-agent/` — unprivileged local Agent CLI (`serve` default, `version`).
  - `internal/agentproto/` — frozen canonical `/agent/v1/*` DTOs, strict JSON decoder, request/body hashing and closed problem/error-class codes.
  - `internal/ops/` — closed M4 task registry, durable operations engine (leases, target locks, idempotency, retry classification, assignment/result/ack dedupe, audit) and tests.
  - `internal/agent/` — strict config loader, local identity/journal/audit buffer/desired-state cache, typed M3 helper client integration, Unix-socket protocol client and Agent loop.
  - `internal/agentgw/` — Mode A local CP Agent adapter over `/run/h2mp/agent.sock` with Linux `SO_PEERCRED`, request integrity headers, replay protection via `idempotency_keys`, bounded payloads and per-agent poll concurrency.
  - `internal/helper/units/h2mp-agent.service` — unprivileged AF_UNIX-only Agent unit; helper/server/instance units updated for the `/run/h2mp` runtime directory and adapter socket flags.
  - `docs/agent-operations.md` — protocol/operations/Agent/config/security/deployment contract and limitations.
- Store contracts gained minimal M4 repository methods without schema migration: task lookup by idempotency key/list, assignment get-by-task-attempt/update/list, and local Mode A server/agent ensure/get/heartbeat (SQLite + PostgreSQL contract suite).
- API adds `GET /api/v1/operations`, `GET /api/v1/operations/{id}`, `POST /api/v1/operations/{id}/cancel`, `POST /api/v1/operations/{id}/retry` (`operations:read/write`); no generic task/command enqueue endpoint is exposed.
- `h2mp-server serve` gains optional local Agent socket flags (`--agent-socket`, `--agent-socket-mode`, `--agent-allowed-user|--agent-allowed-uid`, optional `--agent-allowed-gid`, `--agent-tenant-slug`, `--agent-server-name`, `--agent-max-polls`); the socket is disabled by default.
- Constraint scope updates: `net` allowed additionally in `internal/agentgw/` and `internal/agent/`; `net/http` additionally in those two packages; `os/signal`/`syscall` additionally in `cmd/h2mp-agent/`; `golang.org/x/sys/unix` additionally in `internal/agentgw/` (Linux `SO_PEERCRED`). `os/exec` remains restricted to `internal/helper/`.
- Build scripts now also build `h2mp-agent` for Windows/Linux. Linux M4 verification harness:

```powershell
# Requires WSL2 Ubuntu root with systemd/nftables for the helper integration tests.
./scripts/m4-linux-tests.ps1
```

It cross-compiles Linux `agent.test`, `agentgw.test` and `helper.test`, runs Agent/adapter tests on Linux, then root integration tests covering real `SO_PEERCRED` cross-UID allow/deny and full Agent→CP adapter→helper typed dispatch with canary log/audit/status checks. `scripts/m3-linux-tests.ps1` remains the M2/M3 regression harness (including PostgreSQL contract extensions).

## M5 additions (official Hysteria Core integration)

- New packages/layout:
  - `internal/core/` — pinned official Core metadata/verifier, strictly typed M5 config model/renderer/invariants, AES-material self-signed ECDSA cert slice, encrypted document helpers, and loopback-only read-only `GET /traffic` stats client.
  - `internal/app/instances.go` — encrypted config revision service, core version catalog seed, desired-state provider, apply/lifecycle action enqueue and terminal-result state hook.
  - `internal/api/handlers_instances.go` — additive `/api/v1/meta/core-*` and `/api/v1/instances*` endpoints (redacted config/cert metadata, apply/lifecycle `202` operations).
  - `internal/helper/m5_integration_linux_test.go` — WSL root helper file-mode/binary-verify tests and full official Core E2E.
  - `scripts/build-core.ps1` / `build-core.sh`, `scripts/m5-linux-tests.ps1` — reproducible pinned Core build and Linux M5 harness.
  - `docs/core-integration.md` — M5 Core pin/provenance/config/lifecycle/security and limitations.
- Helper additions: `core.config.write`, `core.cert.write`, `core.binary.verify`, `--core-user`/`--core-group` ownership flags, `h2mp-helper install-core --binary`, `MainPID` in service status, `systemctl reset-failed` before start/restart for rollback recovery. Existing M3 `config.write`/`cert.write` behavior is unchanged without core flags.
- Unit/install: `h2mp-instance@.service` runs as `hysteria` with fixed Core binary/config paths, `--disable-update-check` + `HYSTERIA_DISABLE_UPDATE_CHECK=1`, no CP/Agent/helper dependency; install creates `hysteria` user; helper unit passes core ownership flags.
- Agent/Protocol additions: `GET /agent/v1/desired-state/{instance_id}?generation=N` (peercred/auth-bound, not persisted in replay store), `internal/agent/m5_core.go` typed execution for `core.config.apply` and `core.instance.start/stop/restart/status` with staged helper writes, loopback stats health gate, previous-desired-state rollback and cert-only hot-reload path.
- Store additions (no migration): `CoreVersions`, `Instances`, `Configurations` repositories on SQLite and PostgreSQL with shared M5 contract tests.
- Repro build/verification commands:

```powershell
./scripts/build-core.ps1
./scripts/build-core.sh   # POSIX equivalent (source repo + dist args optional)
./scripts/m5-linux-tests.ps1
```

`build-core.ps1` verifies the pinned commit/worktree, exports via `git archive`, builds with Go 1.27.3 reproducible flags and checks the pinned SHA-256/size. `m5-linux-tests.ps1` cross-compiles Linux core/agent/agentgw/helper tests, runs portable tests, then WSL root helper/E2E tests against the actual pinned Core binary (systemd unit, official client echo, loopback stats auth, startup rollback, first-apply failure cleanup, lifecycle/crash recovery, Core survival with CP/Agent/helper stopped, permissions/UD/update-check and secret canaries).

## M6 additions (auth daemon, users and official Core authentication)

- New packages/layout:
  - `cmd/h2mp-authd/` — independent unprivileged auth daemon CLI (`serve`, `version`).
  - `internal/authd/` — strict config, Ed25519 signed snapshot builder/verifier/cache, offline decision engine, per-instance rate limiter, local CA/per-instance TLS PKI, per-instance HTTPS callback listeners, control socket, CP decision/audit clients, bounded audit queue and tests.
  - `internal/domain/authd.go` — client user, credential, access profile and authentication policy entities.
  - `internal/store/sqlite/authd.go`, `internal/store/postgres/authd.go`, `internal/store/storetest/contract_m6.go` — existing-table repositories for users/credentials/profiles/policies/port allocations and dual-dialect contract coverage; no migration.
  - `internal/app/authd.go`, `internal/app/instances_m6.go` — user/credential/profile/policy services, live CP decision, signed authd state builder, audit ingest, callback URL generation and port allocation integration.
  - `internal/api/handlers_users.go` — additive `/api/v1/users*`, `/api/v1/access-profiles*`, `/api/v1/auth-policies*` endpoints.
  - `internal/server/authd_internal.go` — protected CP internal Unix socket for authd live decisions/audit ingest and coordinator pushing signed state/readiness.
  - `internal/helper/units/h2mp-authd.service`, updated `h2mp-instance@.service` (`SSL_CERT_FILE=/run/h2mp-authd/ca.pem`), `h2mp-server.service` (authd socket flags).
  - `internal/helper/m6_integration_linux_test.go`, `scripts/m6-linux-tests.ps1`, `docs/authd.md`.
- M6 constraints: `net`/`net/http`/`net/url` additionally allowed under `internal/authd/`; `golang.org/x/sys/unix` additionally under `internal/authd/` and `internal/server/`; `os/signal`/`syscall` additionally in `cmd/h2mp-authd/`. No new Go module dependency.
- M6 Core callback integration: HTTP auth config derives per-instance URL userinfo (`https://<instance-id>:<secret>@127.0.0.1:<port>/auth`), reserved adapter port, `insecure:false`; Core trusts authd local CA only via process-scoped `SSL_CERT_FILE` in the instance unit. Existing M5 config redaction strips userinfo and reports `http_credentials_configured`.
- Linux M6 harness:

```powershell
# Requires WSL2 Ubuntu root with systemd and the pinned Core binary build.
./scripts/m6-linux-tests.ps1
```

The harness cross-compiles Linux authd/helper/server/agent binaries/tests, runs portable M6 unit tests and contract suites, then WSL root E2E against the actual pinned Core binary with real authd and Agent processes: Basic Authorization via URL userinfo, TLS CA/SAN verification and wrong CA rejection, direct callback security matrix, multi-instance listener isolation, offline snapshot TTL/expiry, Agent/CP/authd independence, existing-session continuity, audit/canary scans and UID/mode checks.

## CI gates

`scripts/ci.ps1` / `scripts/ci.sh` run: `gofmt -l`, `go vet`, `go test -count=1`, `go test -race` (or explicit NOT VERIFIED when no C compiler), short fuzz seed run, static constraint/secret/provenance tests, build (Linux + native Windows where applicable), placeholder manifest generation/verification, M0 acceptance including negative checks (tampered manifest and deliberate failing test must fail). See `ci/README.md`.
