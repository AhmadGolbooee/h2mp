# M10 Network Backend - Certificates, ACME, Firewall, Ports & Hopping

Status: M10 standalone (Mode A) implementation. This document describes the
backend services, storage, privilege boundaries, operation flow and explicit
limitations. API details are in `docs/api-m10.md`; the Helper wire contract is
in `docs/helper-protocol.md`; persistence details are in `docs/persistence.md`.

## 1. Components and files

| Area | Files |
|---|---|
| Domain types/validation | `internal/domain/network_m10.go` |
| Persistence interfaces | `internal/store/network.go`, additions in `internal/store/store.go` |
| Migration 0009 | `internal/store/migrations/{sqlite,postgres}/0009_m10_network.sql` |
| Repositories | `internal/store/{sqlite,postgres}/network.go` |
| Shared firewall model/compiler | `internal/network/firewall.go` |
| Core certificate validation/config options | `internal/core/{cert.go,document.go}` |
| ACME HTTP-01 client | `internal/acme/client.go` |
| Backend services | `internal/app/{certificates.go,acme.go,firewall.go,ports.go,hopping.go}` |
| Operation integration | `internal/ops/registry.go`, `internal/agent/{m10_network.go,runtime.go,m5_core.go}`, `internal/app/instances.go` |
| Helper privileged operations | `internal/helper/{protocol.go,server.go,firewall.go,firewall_linux.go,network.go}` |
| API/OpenAPI | `internal/api/{handlers_m10.go,routes.go}` |
| Client rendering | `internal/clientconfig/render.go` |

## 2. Certificate inventory, import, generation and assignment

- **Validation** uses `core.ValidateCertificateBundle`: PEM structure and
  limits, certificate chain parsing/verification, leaf validity window against
  the injected clock, SAN coverage, supported key type/size, cert/key public-key
  match, optional fingerprint pin, and metadata extraction (subject, issuer,
  serial, SANs, fingerprint, key algorithm).
- **Storage:** `certificates` rows hold public PEM and envelope-encrypted key
  material (`key_ciphertext`) bound with AAD
  `h2mp:certificate:key:v1:<tenant>:<certificate>`. Private keys are never
  stored in plaintext, returned by APIs, logged or copied to audit metadata.
  ACME account keys use `h2mp:acme:account:key:v1:<tenant>:<account>`.
- **Origin:** `self_signed` (platform generation), `imported`, `acme`.
  Imported `auto_renew` is stored but only ACME certificates are eligible for
  automated renewal; renewal of a non-ACME row returns `409`.
- **Verification:** `VerifyCertificate` decrypts the stored key, re-validates
  the bundle and updates `last_verified_at`/status (`valid`, `expiring` within
  30 days, `expired`). Certificate views expose verification status and key
  match without key material.
- **Self-signed generation:** reuses `core.GenerateSelfSigned` (ECDSA P-256,
  SAN normalization, bounded validity).
- **Assignment preview:** checks tenant ownership of certificate/instance,
  validates SAN compatibility against the instance's rendered config, reports
  current/new fingerprint, whether material changes, and renders a preview of
  the certificate-only configuration transition.
- **Assignment execution:** `AssignCertificate` requires `certificate:write`,
  `instance:config:write` and `instance:operate`; builds a new configuration
  revision using `core.GenerateConfigDocumentWithOptions` that preserves the
  existing auth password/users and traffic stats secret and re-renders YAML with
  only the certificate/key changed. The config document hash remains the same
  when rendered YAML is unchanged, while certificate fingerprint changes; the
  existing Agent `core.config.apply` path therefore performs its M5
  certificate-only write + health check + hot reload (mtime-based Core
  certificate loader) and rolls back previous files on failure.
- **Safe deletion/detach:** deleting an assigned certificate is rejected; an
  association whose fingerprint is the active instance material cannot be
  detached until another certificate is assigned. No CA revocation is claimed.

## 3. ACME HTTP-01

- Uses the existing pinned module `golang.org/x/crypto/acme` (`v0.62.0`); no
  new dependency, no `acme/autocert`, no DNS provider plugin.
- Directory URL validation requires HTTPS, permits loopback HTTP only with the
  test-only `H2MP_ACME_ALLOW_LOOPBACK=1` flag; the HTTP client has a bounded
  timeout and rejects unsafe redirect schemes.
- Challenge listener is explicit and validated (`ValidateHTTP01Listen`:
  wildcard/loopback host and valid port; default `:80`). It serves only
  `/.well-known/acme-challenge/<token>` with `no-store`; challenge tokens and
  account keys are never logged.
- Orders are limited to 1–32 non-wildcard DNS names validated by
  `domain.ValidateDomainName`; wildcard/IP/invalid names fail before network
  calls. Account registration uses the stored contact email; account key is
  decrypted only in memory for the bounded issuance call.
- Issued material is re-validated by `core.ValidateCertificateBundle` before
  persistence; failure leaves inventory unchanged. Renewal failure records
  `renewal_status=failed`, increments attempts, stores a redacted error and
  **preserves the prior working certificate/key/fingerprint**.
- `RenewCertificate` supports optional apply (creates certificate-only revision
  through the assignment path). `RenewDueCertificates` is the scheduled job
  entry point using the system actor with only the required permissions.
- **M13 update:** DNS-01 Cloudflare adapter + encrypted `dns-providers` API is
  implemented and mock-tested; public staging/real provider validation remains
  NOT VERIFIED. Historical M10 note: **Blocked/partial:** DNS-01 automation (G-B16/OQ-19) is not implemented; no
  provider credentials/SDK/inert UI. Real public CA staging/production issuance
  is not exercised by tests (local RFC 8555 mock CA only); public issuance is
  **NOT VERIFIED**. Panel TLS runtime/ACME is an explicit M11 boundary.

## 4. Firewall desired state, compilation and drift

- Desired rules are validated by `domain.ValidateFirewallRule`: bounded group,
  description, priority; `ipv4|ipv6`; `udp|tcp`; valid port range; action
  restricted to `accept|redirect` (no `drop` to avoid lockout); optional masked
  source CIDRs (<= 16); redirect target port only for `redirect`; owner tag
  forced to `h2mp`; no raw nftables field exists.
- `internal/network` owns the typed model and deterministic compiler shared by
  control plane and Helper. It can only emit `table inet h2mp { ... }` with
  sorted base chains, bounded priorities and typed rules (source/destination
  prefixes, port/range, `accept|drop|dnat|redirect`; redirect only in
  `nat/prerouting`, DNAT only to loopback). The service compiler maps managed
  rows into input filter accepts and prerouting NAT redirects; no drop rules,
  includes or global flush are representable.
- `PlanFirewall` compiles desired rules to a script + `desired_sha256` (hash of
  compiled script), loads the observed state row, and computes drift without
  host access. Observed-state rows are written only by successful Helper
  observe/apply/rollback task results (`onTerminalNetworkTask`).
- **Operation flow:** apply enqueues `network.firewall.apply` with the compiled
  typed rules (max attempts 1) targeting the local server; Agent calls Helper
  `firewall.apply`. Helper snapshots only `inet h2mp`, applies via a single
  `nft -f -` batch (delete table if present + compiled script), verifies the
  resulting table state (present/absent), captures the post-apply digest and
  restores the snapshot on any failure. Unrelated IPv4/IPv6 tables are never
  referenced. Rollback restores an exact digest-verified snapshot stored under
  the Helper state dir (`0700` dirs, `0600` files, random 128-bit ID) and
  returns the restored observed digest.
- **State persistence:** on success the app stores `actual_sha256`,
  `desired_sha256`, table presence and source `apply`/`observe`/`rollback`;
  marks enabled rules applied with the observed digest; hopping profile apply
  records `active`, applied time and last snapshot ID. On failure it keeps the
  previous observation, records the error code and marks the hopping profile
  `failed`. There are no silent retries of destructive changes.
- **Lockout safeguards:** no drop/policy changes in managed model; explicit
  confirmation required; only `inet h2mp`; rollback on Helper apply failure;
  warnings when actual state has not been observed yet.

## 5. Port inventory and concurrency

- `port_allocations` from migration 0002 is reused with added
  `last_checked_at`/`check_status`; `protocol` may be `udp`/`tcp` and purpose
  `core|hopping|masquerade|panel|adapter`.
- Reservation/auto-allocation run in a database transaction. SQLite uses
  `BEGIN IMMEDIATE` serialized writes; PostgreSQL takes a transaction-scoped
  advisory lock keyed by `(protocol, server_id)`. Requests reject overlaps with
  active allocations (`409 conflict`) and enforce valid ranges (count <= 1024).
- Availability is verified only through `network.ports.check`: a bounded
  1–64 port bind probe executed by the Helper as root (`net.Listen` per
  port/protocol). The Agent validates request/result shape; the app updates
  `check_status=available|unavailable` only from a succeeded task result. A
  failed task/Helper outage leaves `unknown`, never optimistically available.
  New allocations always start `unknown`.
- List views augment rows with instance name, config tracking, firewall rule
  presence/pending and conflict status; mutating port actions are audited.

## 6. Hopping profiles and firewall orchestration

- `HoppingProfile` validation enforces arbitrary UDP Port Sets: comma-separated
  individual ports/ranges normalized (sorted, duplicates/overlaps removed,
  adjacent intervals merged), max 4096 unique ports, fixed interval 5–86400 s,
  random min/max with `5 <= min <= max <= 86400` and no mixed fixed/random
  fields; one active profile per instance (partial unique index); name unique
  per instance. Migration 0016 adds `port_set` and backfills existing ranges.
- `PreviewHoppingProfile` reads the instance's rendered config to determine
  the single Core base listen port, reports canonical `port_set`,
  `redirect_ports` (base port subtracted), interval, per-interval redirect
  plan, checks existing allocations/overlaps, and documents that the URI still
  cannot encode a hop interval.
- `ApplyHoppingProfile` allows the base listen port in the set (Core serves it
  directly and it is never redirected), reserves/reuses UDP hopping
  allocation(s) per contiguous non-base interval (conflict if a different
  active hopping allocation exists), replaces managed hopping redirect rules
  (`rule_group=hopping`, description `hopping:<profile-id>:<interval>`, one
  rule per contiguous interval -> base port) and enqueues the typed
  `network.firewall.apply` operation. Redirect rules exclude loopback
  (`iifname != "lo"`) so local services such as systemd-resolved on port 53
  are never hijacked. Profile status transitions to `active` only after the
  operation succeeds.
- The Helper persists the last successfully applied desired `inet h2mp` script
  (`firewall/desired.json`, root-only, digest/shape validated) and restores it
  on startup when the runtime nftables table is absent (for example after a
  host reboot), without touching unrelated tables or overriding a present
  table on normal service restart.
- `DisableHoppingProfile` removes managed hopping rules, releases the hopping
  allocations, marks the profile disabled and applies the remaining firewall
  desired rules. `DeleteHoppingProfile` performs the same detach and soft
  deletes. `RollbackHoppingProfile` restores the profile's last applied Helper
  snapshot.
- Client config rendering was extended in `internal/clientconfig` for URI,
  Clash/Mihomo, sing-box, Xray native and JSON port sets as documented in
  `docs/api-m10.md`. No `insecure` fields are emitted; port-set/interval
  validation is shared.

## 7. Privilege separation and security controls

- Control plane, Agent, authd remain unprivileged. Only the restricted Helper
  runs as root and exposes closed typed RPC operations over the existing
  peercred-verified Unix socket. New Helper operations:
  `firewall.observe`, `network.ports.check`; existing `firewall.*` gained
  port-range/redirect typed fields, `after_sha256`/`present` on apply and
  `sha256` on rollback.
- No shell, arbitrary nftables, arbitrary paths/URLs/units or generic command
  execution is added. Helper validates all typed parameters and caps frame,
  chain/rule/port counts and timeouts.
- Task parameter limit for typed operations was raised to 16384 bytes to carry
  bounded compiled firewall rule sets; strict decoding and closed schemas are
  retained. New task types are registered in the ops registry/capabilities.
- Tenant isolation is enforced by repository tenant scopes and service checks;
  cross-tenant access returns `404`. M10 API tests cover RBAC denied writes,
  owner/reader read paths and cross-tenant IDOR for certificates, firewall
  rules, ports and hopping profiles.
- Secrets: certificate and ACME account keys are envelope-encrypted with AAD;
  audit entries record fingerprints/ranges/operation IDs only. ACME errors are
  redacted before storage/logging. Certificate only `key_pem` input is
  write-only and never echoed.
- Standalone only: remote servers/multi-server execution and enrollment are not
  implemented; all M10 operations target the local Agent/Helper. M12 boundaries
  are not simulated.

## 8. Limitations

- DNS-01 provider public/staging validation remains NOT VERIFIED (G-B16/OQ-19);
  mock-provider integration is covered by tests.
- Real public ACME (Let's Encrypt staging/production) issuance not verified in
  this environment; local RFC 8555 mock CA tests cover HTTP-01 issuance,
  renewal, redaction and failure preservation.
- Panel TLS runtime/ACME deferred (startup flags only).
- `go test -race` not verified (no GCC/CGO in the validation environment).
- The official Core client validates owner-side range/interval; the server
  built-in Core port-range firewall path is deliberately not used because it
  requires root/CAP_NET_ADMIN. H2MP uses one base listen port + Helper redirect,
  equivalent to the official manual setup. Real pinned Core client/server
  hopping through the Helper redirect is exercised in an isolated two-namespace
  WSL2 test (`research/m10-evidence/run_m10_core_hopping_e2e.sh`).
