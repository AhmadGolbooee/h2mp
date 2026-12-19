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

## Current dependency inventory (M0)

| Component | Dependency | Version/source | License | Notes |
|---|---|---|---|---|
| `h2mp` Go module | Go standard library | Go 1.26+ (validated 1.27.3) | BSD-3-Clause (Go) | no third-party Go modules |
| Build/CI tooling | `gofmt`, `go vet`, `go test`, PowerShell/POSIX shell | local toolchain | n/a | no modules downloaded; no Node/npm in M0 |
| Official Hysteria core | none in M0 | — | MIT core; bundled deps recorded in Phase 4 WP1 | not linked/installed in M0 |
| Frontend | none in M0 | — | — | Vue toolchain deferred to M9 |

## Personal-use scope note

The project is for personal use only. Public distribution, commercialization, trademark clearance, and legal opinions are not current objectives or M0/M1 gates (G-E01). Dependency/license/SBOM information is maintained for technical traceability (G-D04) and should be revisited if the scope ever changes.
