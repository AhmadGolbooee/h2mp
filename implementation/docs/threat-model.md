# Threat Model

## M10 network controls addendum

- **Certificate/ACME key custody:** certificate private keys and ACME account
  keys are envelope-encrypted with record AAD binding tenant/row; private key
  input is write-only and never returned, logged or audited. ACME HTTP-01 uses
  HTTPS directory validation (test-only loopback HTTP flag), bounded timeouts
  and redacted errors; old working material is preserved on renewal failure.
- **Privilege separation:** control plane, Agent and authd remain unprivileged;
  only the peercred-verified Helper can touch `inet h2mp`, snapshots or port
  probes. No raw nftables, shell, arbitrary path/unit/URL or generic command
  surface is exposed. Managed firewall rules exclude `drop` to prevent lockout;
  apply/rollback require explicit confirmation and snapshot/rollback on failure.
- **Tenant isolation and RBAC:** M10 repositories filter `tenant_id`; API tests
  cover cross-tenant 404s and Viewer/owner permission boundaries. Port check is
  a local bounded bind probe (no remote scan). Port allocation rows are not
  treated as proof of availability; failed probes keep `unknown`.
- **M13 update:** DNS-01 Cloudflare adapter with encrypted credentials and
  mock-provider tests is implemented; public staging/real-zone issuance remains
  NOT VERIFIED. Minimal webhook notifications use SSRF/DNS-rebinding/redirect
  controls and encrypted HMAC secrets; sensitive restore/update routes require
  session-bound step-up. Panel TLS uses operator/startup certificate plus
  optional HTTP→HTTPS redirect; panel ACME runtime is still not implemented.
  Independent pen-test and arm64/bare-metal validation remain NOT VERIFIED.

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

- **M2 additions:** admin identity/API skeleton (no Agent/core/authd/frontend/host mutation added). M2 controls:
  - Argon2id password hashing with PHC params/rehash, CSPRNG bootstrap/one-time credentials (forced change + expiry), generic login errors, dummy verification, account lockout + per-IP rate limits;
  - opaque DB-backed sessions stored as keyed hashes, idle+absolute expiry, rotation on login/password change, revocation on logout/disable/reset/password change; secure cookie flags; CSRF double-submit + server-side session hash + Origin/Referer checks; login CSRF Origin rejection;
  - TOTP secrets encrypted via envelope with record AAD, monotonic replay counter, single-use challenges with attempt limits, hashed single-use recovery codes; master-key fail-closed server startup and rewrap verified;
  - RBAC enforced in service layer with deny-by-default catalogue, current-state reload, tenant-scoped lookups returning 404, last-owner protection, built-in role immutability; API-key scopes subset-limited and intersected with owner permissions, hashed at rest, expiry/revocation/rotation, one-time plaintext display;
  - strict JSON/body limits, problem+json without internal details, security headers, request IDs, trusted proxies disabled by default (G-B18), idempotency including one-time-secret exclusion, signed principal/tenant-bound cursors, `If-Match` optimistic concurrency;
  - audit chain sequencing with append-only triggers/backfill, transactional mutation+audit, metadata redaction/sanitization, no-secret test canaries across audit/logs/errors/responses;
  - master key/secret path logging excluded; logs include only method/path/status/request ID/remote IP/duration.
  - Residual/deferred M2 risks: step-up re-auth, `__Host-` cookie prefix, shared multi-replica rate limiting/idempotency coordination, retention purge jobs, production TLS termination/proxy hardening, PostgreSQL non-owner runtime role test; no M3+ surface exists yet.

- **M3 additions:** privileged helper/system-operation foundation (no Agent/core/authd/frontend yet). Controls:
  - only `h2mp-helper` is root; server/systemd units keep server unprivileged; Unix socket root-owned `0750` dir, restricted `0600/0660`, `SO_PEERCRED` UID/GID checks and cross-UID tests;
  - strict newline-framed JSON with closed op/error enums, UTF-8/duplicate-key/depth/size limits, typed params, request timeout/concurrency/request caps, safe errors/no payloads in logs;
  - fixed allowlisted file roots/names, digest-verified atomic writes with dir-fd/`O_NOFOLLOW`/`O_EXCL`, fsync/renameat, fixed `0640`/`0600`, owner/mode verification, symlink/traversal rejection;
  - systemd only derived `h2mp-instance@<safe-instance>.service`, fixed absolute `systemctl`, timeout, post-action ActiveState verification, no arbitrary units/verbs;
  - nftables typed `inet h2mp`-only model, atomic `nft -f`, snapshot/plan/apply/rollback, no global flush/resolver changes, unrelated IPv4/IPv6 table preservation tests;
  - hardened embedded units and install slice (`0700` state/config, `0750` runtime, `0644` units, optional fixed users), `systemd-analyze security` evidence;
  - no shell/arbitrary executable/path/unit/URL; helper logs operation/outcome/peer identity only, never request content.
  - Residual/deferred M3 risks: full Debian/RHEL/ARM distro matrix, full installer/update pipeline, M10 firewall feature integration, M4 Agent/core integration; WSL root evidence is not a production VM/distro matrix.

## Assumptions and out-of-scope

- Go toolchain and local build environment are trusted for M0 development.
- Release signing key ceremony, SBOM pipeline, vulnerability scanning, and full threat-model refresh are later gates (M11/M13; G-D04/G-D10).
- M0 does not claim product security validation; Phase 4 PoCs remain PoC-scope evidence only.
