# Threat Model (M0 placeholder)

- This is a placeholder reference; the full H2MP threat model and control mapping live in the approved Phase 3/4 documents:
  - `architecture/security-architecture.md` (trust boundaries, T1–T11 controls, auth/session/RBAC, secrets, TLS, firewall, backup, updates, audit);
  - `architecture/security-remediation-plan.md` and `architecture/validation/security-review.md` (Critical/High findings mapping);
  - `architecture/implementation/security-implementation-plan.md` (implementation tasks/regression tests by finding ID).
- M0 itself contains no network service, no listener, no database, no host mutation, no privileged helper, no Agent/core/authd/frontend, and no production secrets. Its primary risks are build/release-integrity scaffolding and future boundary drift.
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
