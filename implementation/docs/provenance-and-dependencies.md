# Provenance and Dependency Policy (M0)

## Provenance

- M0 is original clean-room Go code plus documentation; **no code was copied from Phase 2 repositories** (GPL-3.0, unlicensed or otherwise), no reference scripts were executed, and no third-party source snippets were incorporated.
- Existing Phase 1–5 research documents, validation PoCs (`validation-poc/`), and research repositories (`repositories/`) are not modified by M0.
- M0 uses only the Go standard library. No `go.sum`/third-party requirements exist.
- `internal/testutil/repo_constraints_test.go` enforces M0 static constraints (stdlib/internal imports only, no `os/exec`/shell/network server imports, no third-party module requirements, forbidden legacy identifiers, secret pattern scan, required layout).

## Dependency policy

- **M0:** Go standard library only; no cgo in built binaries (`CGO_ENABLED=0`); no `os/exec`, no shell invocation, no network listeners, no database drivers.
- **Future milestones:** introducing any third-party module requires explicit review/approval, pinning in `go.mod`/`go.sum`, license/security/provenance recording, and must not copy GPL-3.0/unlicensed Phase 2 code or link sing-box. No Redis/message broker or extra infrastructure without demonstrated requirement and ADR.
- **Official Hysteria core:** not bundled or invoked in M0. The pinned official core artifact is handled starting in M3/M5 with signature/hash verification. Phase 4 WP1 recorded the official `app` binary's third-party dependency inventory (83 modules including GPL-3.0 `sagernet/sing`/`sing-tun` via the client TUN path and MPL-2.0 HashiCorp modules); this is recorded for technical traceability only under the project's personal-use scope (G-E01), not a public-distribution or trademark gate.
- **Secrets:** no real credentials, private keys, or production secrets are present in M0. Manifest tests generate ephemeral Ed25519 keys in memory/temporary output only for test verification.

## Current dependency inventory (M1)

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| `h2mp` Go module | Go standard library | Go 1.26+ (validated 1.27.3) | BSD-3-Clause (Go) | baseline |
| SQLite adapter | `modernc.org/sqlite` v1.64.0 | module cache/go.sum | BSD-3-Clause | pure-Go SQLite driver (`CGO_ENABLED=0` static builds; no C compiler required) — allowed only under `internal/store/sqlite/` |
| PostgreSQL adapter | `github.com/jackc/pgx/v5` v5.13.0 (`pgx/v5/stdlib`) | module cache/go.sum | MIT | maintained PostgreSQL `database/sql` driver supporting transactions, advisory locks, `SKIP LOCKED`; allowed only under `internal/store/postgres/` |
| Indirect dependencies | `github.com/dustin/go-humanize`, `github.com/google/uuid`, `github.com/jackc/pgpassfile`, `github.com/jackc/pgservicefile`, `github.com/jackc/puddle/v2`, `github.com/mattn/go-isatty`, `github.com/ncruces/go-strftime`, `github.com/remyoudompheng/bigfft`, `golang.org/x/sync`, `golang.org/x/sys`, `golang.org/x/text`, `modernc.org/libc`, `modernc.org/mathutil`, `modernc.org/memory` | pinned via `go.mod`/`go.sum` | permissive (BSD/MIT/Apache-2.0-style) | transitive requirements of the two approved drivers; exact list enforced by `TestM0StaticConstraints` allowlist |
| Build/CI tooling | `gofmt`, `go vet`, `go test`, PowerShell/POSIX shell, PostgreSQL 16.2 portable (test only) | local toolchain / temp | n/a | not shipped; no Node/npm in M1 |
| Official Hysteria core | none in M1 | — | MIT core; bundled deps recorded in Phase 4 WP1 | not linked/installed in M1 |
| Frontend | none in M1 | - | - | Vue toolchain deferred to M9 |

## M2 dependency inventory

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| Admin password hashing | `golang.org/x/crypto` (`argon2`) | v0.62.0, pinned in `go.mod`/`go.sum` | BSD-3-Clause | Memory-hard Argon2id required for admin passwords; stdlib has no Argon2 implementation. Import allowed only under `internal/crypto/`; no other x/crypto subpackages are imported. Original M2 code; no Phase 2 code copied. |
| Indirect dependencies | same transitive set as M1 | pinned via `go.mod`/`go.sum` | permissive (BSD/MIT/Apache-2.0-style) | `golang.org/x/sys` (v0.51.0), `golang.org/x/sync` (v0.25.0), `golang.org/x/text` (v0.45.0) remain indirect requirements; exact list enforced by `TestM0StaticConstraints` allowlist. |
| HTTP/server/API | Go standard library (`net/http`, `net`, `net/netip`, `net/url`, `mime`, `os/signal`, `syscall`, `crypto/*`) | Go 1.26+ (validated 1.27.3) | BSD-3-Clause (Go) | No web framework/router dependency; stdlib HTTP server + custom small router. Imports scoped by constraint tests to `internal/api/`, `internal/server/`, `cmd/h2mp-server/` (and `net/url` for URI/DSN parsing). `os/exec`, shell invocation, and cgo remain forbidden. |
| Frontend / Redis / broker | none in M2/M3 | - | - | No Redis, message broker, or frontend dependency introduced. |

## M3 dependency/usage update

| Component | Dependency | Version/source | License | Justification / scope |
|---|---|---|---|---|
| Linux helper primitives | `golang.org/x/sys/unix` | v0.51.0 (already pinned; now direct) | BSD-3-Clause | `SO_PEERCRED`, dir-fd/openat/`O_NOFOLLOW`, `fsync`/`renameat`, owner/mode verification. Import allowed only under `internal/helper/` for Linux; no new module version. |
| Helper/system operations | Go standard library (`net`, `os/exec`, `syscall`, `crypto/*`) | Go 1.26+ (validated 1.27.3) | BSD-3-Clause (Go) | Fixed absolute `exec.Command` for `/usr/bin/systemctl` and `/usr/sbin/nft` only; no shell, no arbitrary paths/units/commands. `os/exec` is constrained to `internal/helper/`; `sh -c`/shell patterns remain forbidden. |
| Root test environment | WSL2 Ubuntu 24.04, systemd 255, nftables 1.0.9 | test-only | distro packages | Used only for M3 root integration evidence; not shipped/bundled, no repo dependency. |

M0 was stdlib-only; M1 added only the two persistence drivers and their transitive requirements. `internal/testutil/repo_constraints_test.go` enforces the module allowlist and restricts third-party imports to the corresponding adapter packages.

## Personal-use scope note

The project is for personal use only. Public distribution, commercialization, trademark clearance, and legal opinions are not current objectives or M0/M1 gates (G-E01). Dependency/license/SBOM information is maintained for technical traceability (G-D04) and should be revisited if the scope ever changes.
