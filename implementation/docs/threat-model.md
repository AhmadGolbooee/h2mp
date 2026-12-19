# Threat Model (M0 placeholder)

- This is a placeholder reference; the full H2MP threat model and control mapping live in the approved Phase 3/4 documents:
  - `architecture/security-architecture.md` (trust boundaries, T1–T11 controls, auth/session/RBAC, secrets, TLS, firewall, backup, updates, audit);
  - `architecture/security-remediation-plan.md` and `architecture/validation/security-review.md` (Critical/High findings mapping);
  - `architecture/implementation/security-implementation-plan.md` (implementation tasks/regression tests by finding ID).
- M0 itself contained no network service, no listener, no database, no host mutation, no privileged helper, no Agent/core/authd/frontend, and no production secrets. Its primary risks were build/release-integrity scaffolding and future boundary drift.
- **M1 additions:** pure domain model + SQLite/PostgreSQL persistence adapters + master-key/envelope crypto foundation. M1 still contains no network service/API, no auth/session service, no host mutation, no helper/Agent/authd/core/frontend, and no production secrets/deployment. M1 controls:
  - all SQL is parameterized in repository/adapters (no string-built user SQL); migrations are embedded/checksummed, reject newer schemas, and run transactionally;
  - SQLite files/dirs are created `0600`/`0700` on POSIX and reject symlinks/non-regular files; WAL/FULL/foreign_keys/busy_timeout/immediate tx configured;
  - PostgreSQL uses a least-privilege role template (`internal/store/postgres/roles.sql`) and append-only triggers; production packaging/TLS remains later;
  - audit events are append-only (triggers; PG role revokes UPDATE/DELETE) and per-tenant hash-chained; verification detects forged rows;
  - envelope encryption uses AES-256-GCM with per-record random DEK/nonces and AAD binding; master key file is `0600` in `0700` dir on POSIX, redacted in formatting/JSON, wrong/tampered/truncated blobs fail closed; master-key rewrap preserves payload ciphertext;
  - tenant-scoped repository signatures filter `tenant_id`; cross-tenant lookups return not-found;
  - repository constraint tests enforce approved module/import boundaries and no shell/exec/network server imports.
- M0 controls:
  - stdlib-only module with no `os/exec`, no shell invocation, no network/HTTP/signal imports, no cgo binary (`CGO_ENABLED=0`, `-trimpath`);
  - repository constraint tests enforce forbidden imports, required layout, no third-party module requirements, forbidden legacy identifiers, secret pattern scan;
  - placeholder manifest signing/verification uses ephemeral test keys only; tampered manifest/wrong key/unsupported format/malformed JSON fail closed;
  - logger redacts obvious secret-like assignments and sensitive attribute keys; no secrets are logged in tests;
  - no production signing keys, credentials, or deployment.

## Assumptions and out-of-scope

- Go toolchain and local build environment are trusted for M0 development.
- Release signing key ceremony, SBOM pipeline, vulnerability scanning, and full threat-model refresh are later gates (M11/M13; G-D04/G-D10).
- M0 does not claim product security validation; Phase 4 PoCs remain PoC-scope evidence only.
