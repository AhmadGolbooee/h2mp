# Phase 5 — WP8: First Implementation Milestone Specification (M0)

- **Status:** COMPLETE (2026-12-19). Specification only; **do not create these files or write production code until explicit user approval.**
- **Milestone:** M0 — Foundation and engineering skeleton (`milestone-plan.md`). This is the **first recommended implementation milestone**.
- **Purpose:** create a sound, minimal, testable Go project foundation and release-manifest verification scaffolding, with no product features, no database, no network services, no host mutation.
- **Development readiness:** READY to begin M0 after explicit approval; **no Category A pre-implementation blocker**. This is permission to begin controlled development, not permission to deploy or release.

## 1. Exact components to create

| Component | M0 deliverable | Explicitly NOT in M0 |
|---|---|---|
| Go module/workspace | `implementation/go.mod` (`module h2mp.local/h2mp`, `go 1.26.0`; no third-party requires), `.gitignore`, `.editorconfig` | DB drivers, HTTP frameworks, Vue/Node, crypto libs |
| CLI placeholder | `cmd/h2mp/main.go` + `internal/cli` minimal command dispatch for `version` and `--help`; no product commands | server/agent/helper/authd binaries, API calls, config file with secrets |
| Version package | `internal/version` build metadata (`version`, `commit`, `date`, `dirty`, `go_version`, `os`, `arch`) injected via `-ldflags`; JSON/text output | release signing keys, update engine |
| Config foundation | `internal/config` minimal precedence/flags-file skeleton + redaction contract; no full product config schema | product server/agent/core config, secrets, DB path |
| Logging foundation | `internal/logging` wrapping `log/slog` JSON; level; component/service fields; `Redactor` interface with tests; no sensitive values | log shipping/Loki, full audit log (M2) |
| Release manifest scaffolding | `internal/release` minimal canonical JSON manifest type + Ed25519 sign/verify using stdlib `crypto/ed25519`; tests use ephemeral keys only | production signing ceremony, update/install integration, real artifact signing |
| Domain/store skeleton | `internal/domain` placeholder types (`ID`, `Version`, `ProblemCode`) and `internal/store` interface-only `doc.go`/minimal contracts; `pkg` not created; no schema | validators/state machines (M1), repositories/DB drivers (M1) |
| Test utilities | `internal/testutil` temp-dir/fixture/keypair/clock helpers; shared assertion helpers; no mocking framework dependency | full fixtures/client parsers (M8) |
| Project scripts | `scripts/` portable commands (PowerShell + POSIX shell or Makefile) for fmt/vet/test/race/build/manifest-verify/ci | packaging/installer scripts (M3), systemd units |
| Documentation skeleton | `docs/architecture-baseline.md` pointing to approved docs; `docs/development.md` for build/test commands; `docs/provenance-and-dependencies.md` recording no Phase 2 code copied and dependency policy; `docs/threat-model.md` placeholder referencing Phase 3/4 and M0 scope | full threat model refresh (M13), runbooks (M11/M13) |
| CI template | `ci/` or `.github/workflows/` template running M0 gates; provider-neutral command script; branch-protection instructions | external hosting account/keys; signed production artifacts |

## 2. Initial directory structure

```text
implementation/
├── go.mod
├── go.sum                         # empty/absent in M0 (stdlib only)
├── .gitignore
├── .editorconfig
├── Makefile                       # optional thin wrapper over scripts
├── cmd/
│   └── h2mp/
│       └── main.go               # placeholder CLI: version, help
├── internal/
│   ├── cli/                      # minimal dispatch + output formatting
│   ├── version/                  # build metadata
│   ├── config/                   # minimal config/redaction contract
│   ├── logging/                  # slog JSON + redactor
│   ├── release/                  # manifest sign/verify scaffolding
│   ├── domain/                   # placeholder domain primitives
│   ├── store/                    # interface placeholders (no drivers)
│   ├── testutil/                 # test helpers
│   └── ...                       # later: app, protocol, api, ops, jobs, crypto, audit, web...
├── migrations/                   # empty in M0 (README only)
├── web/                          # placeholder README only (no frontend in M0)
├── deploy/                       # placeholder README only (no units/installer)
├── docs/
├── scripts/
└── ci/
```

- Directories planned for later (`cmd/{h2mp-server,h2mp-agent,h2mp-helper,h2mp-authd}`, `internal/{app,protocol,api,agentgw,ops,jobs,crypto,audit,web,authd,helper}`, `tests/`) may be documented as future layout but **not populated with code** in M0 except optional empty README markers.
- Target product root is `implementation/` (currently empty). Do not create files in `validation-poc/` or modify `repositories/`, `analysis/`, `architecture/validation/` evidence.

## 3. Go module boundaries

- **One module:** `h2mp.local/h2mp` (synthetic/local; no external fetch expected; change only before external publication, which is not an objective).
- **Dependency direction:** `cmd/*` → `internal/cli`/`internal/config`/`internal/logging`/`internal/version`; `internal/release` stdlib-only; `internal/domain` no I/O; `internal/store` may import `internal/domain` only (interfaces, no driver imports in M0).
- **Forbidden in M0:** importing host-execution/OS-signal/network-server packages in CP packages; importing `os/exec` anywhere; shell commands in product code; any third-party module; cgo (`CGO_ENABLED=0` build).
- **Future rule (documented now):** all CP services in one module/one server binary; no microservices; helper/authd/agent share only `internal/domain`/protocol/version packages; Go package layout per `component-strategy.md`.

## 4. Initial interfaces (contracts to place in M0)

These are minimal contracts only; implementation bodies for product features belong to later milestones.

```go
// internal/version
type Info struct {
    Version, Commit, Date, Dirty string
    GoVersion, OS, Arch string
}

// internal/config
type Redactor interface { Redact(s string) string }
type Loader interface { Load(ctx context.Context, path string) (map[string]string, error) }

// internal/logging
type Logger interface {
    Info(msg string, args ...any)
    Error(msg string, args ...any)
    With(args ...any) Logger
}

// internal/domain (placeholders; real model in M1)
type ID string
type Version uint64
type ProblemCode string

// internal/release
type Manifest struct {
    FormatVersion int      `json:"format_version"`
    Artifact      string   `json:"artifact"`
    SHA256        string   `json:"sha256"`
    Size          int64    `json:"size"`
    Version       string   `json:"version"`
    Commit        string   `json:"commit"`
    CreatedAt     string   `json:"created_at"`
}
func Canonical(m Manifest) ([]byte, error)
func Sign(priv ed25519.PrivateKey, m Manifest) ([]byte, error)
func Verify(pub ed25519.PublicKey, m Manifest, sig []byte) error
```

- **Interface rules:** context/time/ID injection for testability; no secrets in config/log structs; release manifest canonicalization must be deterministic and versioned (M0 format v1 placeholder; full release schema refined at M11/G-B22 without breaking v1 semantics).
- **No product interfaces yet** for auth/store/HTTP/host ops; they are defined in M1/M2/M3.

## 5. Initial database schema scope and migrations

- **M0 database schema scope: none.** No DB driver, no connection, no DDL, no product tables.
- **Required migrations in M0: none.** `migrations/README.md` documents naming/version/checksum/forward-only-with-backup policy and states that the first real migration (`0001...`) begins in M1 once G-B13 persistence design is frozen.
- **Rationale:** avoids premature schema/driver choice and keeps M0 dependency-free; migration runner/interfaces designed and tested in M1 (SQLite/PostgreSQL contract tests, checksum/newer-schema rejection, failed-migration recovery).

## 6. Configuration strategy

- Precedence (documented and unit-tested with a synthetic loader): explicit CLI flags > environment variables > config file > built-in defaults. For M0, only `--config` path and logging level/format/output toggles are relevant; no product config file is required.
- Config file format later: YAML/JSON via approved library; strict unknown-field rejection for product config; secrets never embedded in default/example files; `0600`/`0640` permissions enforced in later milestones.
- M0 placeholder config keys: none that affect behavior beyond logging/version; service name/version constants.
- Environment naming convention documented for later (`H2MP_*`); no secrets in env examples; CLI flags for secrets discouraged (backup key via TTY/env/fd later).

## 7. Logging strategy

- Use Go `log/slog` JSON handler to stdout/stderr (systemd/journald captures later); fields include `time`, `level`, `msg`, `service` (`h2mp` in M0), `version`; future request/trace/tenant/actor IDs added as structured fields without leaking secrets.
- Redaction: `Redactor` interface + default implementation for obvious secret-like strings is tested; product code must never pass secrets/tokens/keys/passwords to logs; audit events are separate DB records (M2), not logs.
- M0 CLI `version --json` output is deterministic JSON to stdout; errors to stderr with non-zero exit; no stack traces in normal CLI errors.

## 8. Test structure

- Unit tests colocated `*_test.go`; table-driven for version/config/redaction/manifest; fuzz target for manifest JSON decode (seed corpus); race detector on tests.
- `internal/testutil`: temp dir helper, deterministic clock, ephemeral Ed25519 keypair generation (test-only), golden JSON helper, build-info setter.
- `tests/acceptance/m0` (or `scripts/acceptance-m0.*`) runs the M0 acceptance checks against a built binary.
- Test naming/coverage expectations: new packages require tests; no minimum global coverage gate in M0 (reviewed qualitatively), but critical manifest verify paths must have positive+negative tests.
- CI test commands: `gofmt -l`, `go vet ./...`, `go test ./...`, `go test -race ./...`, `go test -run=^$ -fuzz=...`? Fuzz short seed run in CI; static no-forbidden-import check; secret/pattern scan; build; manifest verify acceptance; provenance check.

## 9. Build and CI requirements

- **Build command contract:** `CGO_ENABLED=0 go build -trimpath -ldflags "-X ...version.Version=... -X ...version.Commit=... -X ...version.Date=... -X ...version.Dirty=..." -o dist/h2mp ./cmd/h2mp`.
- **Artifacts (expected executables in M0):** one placeholder binary `dist/h2mp` (Windows/Linux build supported; CI Linux primary), plus placeholder release manifest `dist/manifest.json` and detached signature `dist/manifest.sig` produced only in CI/test with an **ephemeral test key**; production signing keys are never created/stored in M0.
- **Expected executable behavior:** `h2mp version` prints version text; `h2mp version --json` prints JSON with version/commit/date/go_version/os/arch; `h2mp --help` lists only placeholder commands; unknown command exits 2 with usage error; no network/listeners/file writes.
- **CI gates (provider-neutral script + template):** format check; vet; unit tests; race tests; short fuzz seed run; forbidden-import/static check (no `os/exec`, no `CGO`, no third-party require); secret pattern scan; manifest sign/verify positive/negative tests; build with `-trimpath`; provenance check (no Phase 2 source copied); deliberate failing test blocks pipeline. CI must run without network dependencies for Go modules (stdlib only).
- **Branch/PR hygiene:** commit/PR templates referencing threat model/ADR/gates; no secrets in repo; dependency additions require documented approval and pinning (none in M0).

## 10. Acceptance tests (M0 exit)

All must pass in a clean checkout and evidence archived:

1. **Build:** `go build` static Linux (and Windows dev build if supported) succeeds with version ldflags; `file`/`go version -m` confirms static/trimpath where applicable; `dist/h2mp` exists.
2. **Version output:** `dist/h2mp version --json` returns valid JSON containing injected version/commit/date, Go version, OS, arch; non-empty fields; no secrets.
3. **CLI behavior:** `--help` exits 0 and lists `version`; unknown command returns non-zero with stable error message on stderr; no network/file side effects.
4. **Config/redaction tests:** precedence tests (flag > env > file > default) and redaction tests pass; no secret is logged by the logging package tests.
5. **Manifest verification:** canonical JSON deterministic; sign/verify with ephemeral Ed25519 key succeeds; tampered manifest, wrong key, missing/invalid signature, malformed JSON, and unsupported `format_version` fail closed.
6. **Quality gates:** `gofmt` clean; `go vet ./...` clean; `go test ./...` and `go test -race ./...` pass; short fuzz seed run passes; forbidden-import/static scan clean; secret scan clean.
7. **Provenance:** repository contains no copied Phase 2 code; no third-party dependency in `go.mod`; docs record dependency policy and architecture baseline links.
8. **CI:** pipeline script runs all gates locally/CI; intentionally broken test/manifest causes failure; evidence log captured.

## 11. Explicit exclusions (not in M0)

- No database drivers, schema, migrations, repositories, or SQL.
- No API server, HTTP listener, authentication, sessions, RBAC, TOTP, API keys, audit DB, jobs, operations engine.
- No helper, Agent, authd, core binary handling, systemd units, installer, update engine, backup, firewall, certificates.
- No Vue/Vite/TypeScript/frontend assets or Node toolchain.
- No production signing keys, SBOM tooling requiring external network installs, release hosting, containers, deployment.
- No change to existing Phase 1–4 files, research repos, PoCs, or architecture validation evidence; no public-distribution/trademark/legal-clearance work.

## 12. Completion / exit conditions

- All §10 acceptance tests pass and M0 evidence (build/test/scan logs, sample manifest verify output) is archived.
- `internal/` package boundaries and docs are reviewed; no forbidden dependencies/imports; repository layout matches §2.
- Owner/reviewer accepts M0 completion; only then start M1 (domain + persistence) and close G-B05/G-B13 before schema work.
