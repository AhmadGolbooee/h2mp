# M10 Preflight Report — Certificates, Firewall & Hopping

Date: 2026-12-21. Status: **PROCEED with the explicit decisions/blockers recorded below.** M10 is authorized; M11–M13 are not. No implementation files were modified before this report.

## 1. Existing certificate implementation

- **M5 self-signed generation** (`internal/core/cert.go`): ECDSA P-256, SAN/normalization, 90-day default/bounded 365-day validity, serial, SHA-256 DER pin, cert/key pair validation, SAN/validity/ fingerprint checks. `CertificateMaterial` keeps `KeyPEM` write-only; `Public()`/`PublicCertificate` expose public metadata only.
- **M5 config documents** (`internal/core/document.go`): every `GenerateConfigDocument` creates a fresh self-signed certificate and a fresh stats secret, renders YAML with fixed cert/key paths, encrypts the complete document using the existing envelope cipher with AAD `h2mp:server_configuration:<tenant>:<instance>:<generation>`, and stores only ciphertext in `server_configurations.config_document`.
- **M5 helper/cert deployment** (`internal/helper/files_linux.go`, `core_linux.go`): typed `core.cert.write` only allows `fullchain.pem`/`client-ca.pem` (0640 root:hysteria) and `privkey.pem` (0600 hysteria:hysteria) under `/etc/h2mp/instances/<instance>/tls/` (0700 hysteria:hysteria); `core.config.write` writes `config.yaml` 0640; atomic temp+fsync+rename, `O_NOFOLLOW`, fixed modes/ownership, digest verification, symlink/traversal rejection.
- **M5 Agent/cert reload** (`internal/agent/m5_core.go`): certificate-only changes (same rendered config SHA-256, different cert fingerprint) write cert/key files and health-check without restart; other changes write config and restart. On failure the previous desired files are restored and health-checked; first-apply failure stops the unit. Existing pinned Core uses `LocalCertificateLoader` (`GetCertificate`) with mtime-based cache reload, so certificate-only hot reload is the approved path.
- **Inventory/import/ACME/renewal are absent:** the M1 `certificates`, `domains` and `dns_providers` tables exist only as schema skeletons; there is no repository, service, API route, frontend page, ACME worker, certificate import or assignment workflow. Existing config revisions always generate fresh self-signed material; there is no way to supply imported/ACME material into a revision or create a cert-only revision today.

## 2. Existing PKI and encryption infrastructure

- `internal/crypto` already provides the approved AES-256-GCM envelope cipher with per-record DEK/nonce and AAD binding, fail-closed decrypt/rewrap, master-key file custody (`0600`, parent `0700`, zero-is-zero/`String`/JSON redaction), keyed HMAC/token primitives, Argon2id password hashing and TOTP support.
- Certificate private keys must use this envelope (`key_ciphertext BLOB`) and never be stored plaintext. ACME account keys will use the same mechanism. Existing M5 config document already encrypts cert/key material inside `config_document`; DB `certificates` rows must not duplicate plaintext keys.
- Helper is the only root service; CP/Agent/authd remain unprivileged. Fixed cert/key/config paths and owners/modes are already enforced and tested by the M5 root helper tests. Windows `chmod` is not accepted as POSIX evidence; WSL2 root tests are required for modes/ownership/symlink evidence.

## 3. Existing Helper firewall operations

`internal/helper/firewall.go` + `firewall_linux.go` provide a closed typed model and `firewall.snapshot|plan|apply|rollback`:

- only `table inet h2mp` is represented; no other table name, global flush, include or resolver surface;
- chains bounded (16), rules per chain bounded (128), closed chain type/hook/priority/policy, protocol `tcp|udp`, single destination port, optional source/destination CIDR, actions `accept|drop|dnat`; DNAT only in nat/prerouting and only to loopback;
- apply takes an automatic snapshot, writes `nft -f -` atomically, verifies the table exists (or absent for empty desired state), and rolls back to the snapshot on failure;
- snapshots are stored under the helper state dir (`0700` dir, `0600` files), digest-verified; rollback restores only the H2MP table;
- no `firewall.observe`/status read operation and no port-availability check exist yet; `FirewallRule` has no port-range/redirect-to-local-port field; output does not return the post-apply observed hash.

Root test `TestRootNftablesSnapshotApplyRollbackPreservesUnrelated` seeds unrelated IPv4/IPv6 filter and NAT tables and verifies byte-for-byte preservation plus exact rollback; M3 root evidence passed in WSL. This is the approved foundation to extend, not replace.

## 4. Existing firewall ownership and state model

- Ownership boundary: only the H2MP-owned `inet h2mp` table may be written/deleted. `owner_tag` is constrained to `h2mp`; unrelated Docker/container/NAT/filter tables must never be modified.
- Existing DB `firewall_rules` skeleton (migration 0002) has `tenant_id`, `server_id`, `instance_id`, `rule_set_generation`, `family` (ipv4/ipv6), `protocol`, `port_start/end`, `action` (`accept|redirect`), `source_cidrs`, optional `redirect_to_port`, `owner_tag`, `enabled`, `applied_hash`, timestamps. There is **no repository/service/API/UI** using it. Desired vs actual state, drift and rule groups are not represented yet.
- M3 helper model differs slightly (`dnat` vs DB `redirect`; single port vs range); M10 must reconcile this with a typed compiler and migration-safe mapping, not by exposing raw nftables.

## 5. Existing instance and port configuration

- `hysteria_instances` and `server_configurations` are implemented (M5). Instances run non-root under `hysteria` with `CAP_NET_BIND_SERVICE`; config revisions are encrypted, validated, diffable, applied via typed operation, and health-checked.
- M5 `core.ValidateConfigInput` rejects port ranges/hopping in `listen`; the managed Core listen is a single UDP `host:port`. Port hopping is therefore not represented in instance config yet.
- `port_allocations` exists with protocol `udp|tcp`, start/end, purpose `core|hopping|masquerade|panel|adapter`, status `reserved|active|released`, range check and indexes. The only current repository (`PortAllocations()`) is intentionally restricted to **TCP adapter** allocations for authd (M6); it rejects other purposes and has no inventory/list/range-release/OS-conflict API. Port uniqueness/overlap is enforced only by service-layer queries and not by a DB exclusion constraint (SQLite/PostgreSQL parity limitation to address).
- No port-management service, API, UI or operation currently exists.

## 6. Official Core port-hopping behavior (pinned source)

Inspected `repositories/apernet-hysteria` at the pinned commit `9e099131c474a699d2c310bab676d0d717c497f0` (no source edits):

- **Client:** `app/cmd/client.go` accepts a `server` host with port list/range (`1234,5678`, `20000-50000`, combinations); `transport.udp.hopInterval` or `minHopInterval`/`maxHopInterval` (mutually exclusive; min ≥5s; default 30s) controls random switching. `extras/transport/udphop` implements random initial port and periodic hops. `mimic` is rejected with port hopping.
- **Client URI:** `clientConfig.URI()` emits `hysteria2://auth@host:port/` and only known query fields (obfs/sni/insecure/pin/ECH). It can carry a host:port-range because the host is free-form, but **cannot express hop interval**; `parseURI()` ignores unknown query fields and does not parse hop settings. Therefore any `mportHopInt`/`mport` query extension is non-standard and must not be claimed as official Core compatibility.
- **Server:** `serverConfig.Listen` accepts a single port or `host:start-end[,..]`; `resolveServerListenAddr` listens on the first port and calls `firewall.SetupUDPPortRedirect`, which executes `nft`/`iptables` to redirect the rest of the range. Official docs explicitly state this server built-in requires `nft`/`iptables` and may need root/`CAP_NET_ADMIN`.
- **M10 decision:** do **not** give the Core process root/CAP_NET_ADMIN or let it manage host firewall rules. Keep Core listening on one base port and implement the equivalent official manual DNAT/redirect using the restricted Helper-owned `inet h2mp` table. This preserves the approved privilege boundary while matching official client behavior. The client range and interval are rendered from H2MP metadata; Core never sees a range in these cases. Documented caveat: this is equivalent to the official "Manual setup" path, not the Core built-in port-range path.
- **Client formats:** official Core YAML can express `server: host:range` + `transport.udp.hop*`; official URI can express range but not interval; Mihomo/Clash Meta uses `ports: "start-end,..."` + `hop-interval` (seconds/range, default 30); sing-box Hysteria2 uses `server_ports: ["start:end"]` + `hop_interval` (duration, default 30s), current docs since 1.11 (`hop_interval_max` since 1.14). M8 renderer remains the shared path; M10 will extend it only for verified fields and fixtures, and will not claim URI interval support.

## 7. Approved ACME and certificate challenge requirements

- `architecture/product-requirements.md` CORE-12/PANEL-10 require ACME HTTP-01/TLS-ALPN-01/DNS-01 certificate lifecycle, staging tests, old cert preserved on failure, no insecure ACME downloads, no hard-coded email, DNS credentials encrypted and never in Core config/env/logs.
- `architecture/open-questions.md` OQ-19 and gate G-B16 leave the initial DNS provider set/credential placement unresolved; examples (Cloudflare/Route53) are proposed, not approved. No provider implementation or SDK exists in the repository.
- **Decision/blocker:** M10 implements **ACME HTTP-01 only** using the already-approved `golang.org/x/crypto` module's `acme` package (same v0.62.0, no new module). HTTP-01 challenge listener is explicit/bounded, supports staging/mock directory URLs, and never issues production certificates in tests. **DNS-01 provider automation is blocked**: it requires a new provider integration and a finalized credential-management design not approved by G-B16/OQ-19. No provider SDK will be added, no fake DNS provider controls will be exposed, and G-B16 will be reported PARTIAL/BLOCKED with this exact limitation. TLS-ALPN-01 is not selected in M10 because it shares the TCP/443/panel/Core TLS surface and no approved implementation path is recorded; it remains future work.
- Panel TLS: the current server supports only startup `--tls-cert/--tls-key`; there is no approved runtime panel-certificate storage/reload/ACME path. M10 will implement **instance certificate** management/assignment and ACME HTTP-01 for instance certificates. Panel TLS lifecycle/ACME remains a documented M11 boundary unless separately authorized; static panel TLS flags are unchanged and not weakened. This is an explicit scope limitation, not a fake implementation.

## 8. Existing API endpoints and missing endpoints

- Existing RBAC catalogue already contains `certificate:read/write`, `domain:write`, `dnsprovider:write`, `firewall:read/write`, `instance:config:write`, `instance:operate`; no new permission names are required except optional diagnostics read reuse.
- Existing instance/config APIs: `GET/POST /instances`, `GET /instances/{id}`, config validate/apply/revisions/rollback, desired-state Agent endpoint, operations history. These are reused for certificate/hopping application.
- Missing: certificate list/get/import/generate/verify/renew/assign/preview; ACME account/issue; firewall overview/rules/plan/apply/rollback/drift; port inventory/allocate/reserve/release/check; hopping profile CRUD/validate/preview/apply/disable/rollback; network diagnostics. No existing route accepts raw nftables or arbitrary paths.
- OpenAPI 3.1 is generated from the route table; new routes/schemas must be added with strict query/body allowlists and route parity tests.

## 9. Existing frontend pages and missing workflows

Existing M9 shell/nav: Dashboard, Users/Groups, Subscriptions/Plans, Instances/Instance detail, Monitoring, Analytics, Reconciliation, Operations, Jobs, Alerts/Rules, Backups, Security/Roles/API Keys/Audit, API explorer, Logs, Settings. Design system: in-repo Vue components, strict CSP, confirmations, saved views, toasts, accessible tables/modals/charts.

Missing pages/workflows: certificate overview/inventory/detail/import/generate/ACME/assignment/renewal/history; firewall dashboard/rules/rules-detail/group/preview/apply/rollback/drift/history; port inventory/allocation/availability/conflict/instance-change/history; hopping overview/profiles/range/interval/validate/apply/disable/rollback; safe network diagnostics distinguishing Passed/Failed/Unsupported/Not measured/Unknown. All must call real APIs, preserve permissions, responsive/accessibility/confirmation/notification/audit patterns; no inert controls or fake data.

## 10. Required backend services and repositories

- **Certificate service** (`internal/app/certificates.go`): inventory verification (parse actual cert/key), import validation, self-signed generation using existing core primitives, ACME issuance/renewal orchestration, assignment preview/apply/remove, expiry/renewal status, optional local revocation semantics only if genuinely supported, audit/redaction.
- **ACME service** (`internal/acme` or `internal/app/acme.go`): x/crypto/acme client, encrypted account key, HTTP-01 listener, staging/mock directory validation, bounded retries/backoff, old-cert preservation on failure. No DNS provider plugin in M10.
- **Firewall service** (`internal/app/firewall.go`): desired rule CRUD/validation/generation, typed plan compilation (delegated to helper), actual-state read/observation, drift, preview/impact, apply/rollback operations, H2MP ownership, lockout guards, audit.
- **Port service** (`internal/app/ports.go`): inventory, allocation/reservation/release, range conflict detection across H2MP records, OS-level availability check through a narrow helper op, instance/config/firewall impact preview, safe reuse, audit/concurrency.
- **Hopping service** (`internal/app/hopping.go`): profile CRUD/validation/history, range/interval validation against pinned Core semantics, allocation/firewall reconciliation, apply/disable/remove/rollback, subscription metadata, no Core built-in firewall.
- **Network diagnostics service** (`internal/app/network_diagnostics.go`): bounded checks with explicit Passed/Failed/Unsupported/Not measured/Unknown; no unavailable result converted to success.
- **Repositories:** certificate/domain/DNS skeleton repositories (only needed read/write slices), ACME account repository, generalized port allocation repository, firewall rule/generation repository, hopping profile repository, optional observed firewall/port state (or operation results). Existing instance/config/operation/audit repositories reused.
- **Helper:** extend typed operations with `firewall.observe` (read-only table hash/status), `network.ports.check` (bounded local bind availability; protocol/port list validated), and add port-range/redirect fields to the typed firewall model; extend `firewall.apply` result with post-apply observed hash. No raw nftables/arbitrary paths.
- **Agent:** add closed task types for firewall observe/apply/rollback and port check, execute only through helper, return non-secret bounded results; certificate/config apply continues through existing M5 `core.config.apply` path.
- **Operations integration:** use existing DB-backed `operation_tasks`/assignments/leases; firewall/hopping apply and port changes enqueue typed operations, return operation ID/status/result/error, and do not blind-retry destructive actions (max attempts/preconditions/rollback semantics).

## 11. Required database changes

Forward-only migration `0009_m10_network` after 0008 (do not modify 0001–0008):

- `acme_accounts`: tenant-scoped account metadata, directory URL, contact email, encrypted account key, status, last_used/created/updated; unique `(tenant_id, directory_url, contact)` where appropriate.
- `hopping_profiles`: tenant/instance/server, name, protocol (UDP), port_start/end, fixed interval or min/max interval, enabled/status/version/timestamps; uniqueness and range checks; stop/delete/history via audit/operations.
- `firewall_rules` add `rule_group`/description/priority (bounded, no raw expressions) where needed; keep existing family/protocol/range/action/owner constraints. Add indexes for tenant/server/instance/group.
- `certificates` add `last_verified_at`, `renewal_status`, `renewal_attempts`, `renewal_next_at` (bounded/nullable) and possibly `key_algorithm` derived/recorded; do not store plaintext keys. Existing `key_ciphertext`, `status`, `auto_renew`, `challenge`, `acme_account_ref`, `deployed_generation` reused.
- `port_allocations` may add `last_checked_at`/`conflict_status` or rely on computed diagnostics; existing purpose/status/range indexes reused. Do not add redundant tables if operation/audit history suffices.
- Add constraints/partial unique indexes that are portable: one active hopping range per instance, non-overlap enforced transactionally with PostgreSQL advisory locks and SQLite immediate transactions (DB exclusion constraints not portable); firewall ownership rows restricted to H2MP.
- Migration tests: fresh, M9→M10 upgrade, data preservation, rerun no-op, checksum/newer schema, SQLite backup/restore, PostgreSQL equivalent; both dialects parity/name/count.

## 12. Security and privilege requirements

- CP/Agent/authd remain non-root; only helper is root. No shell, arbitrary nftables, arbitrary unit/path/URL/command; helper typed RPC remains the only privileged surface.
- Private certificate keys and ACME account keys encrypted with the existing envelope; never returned/logged/audited/exported; helper writes fixed paths with fixed owners/modes; path traversal/symlink/TOCTOU rejection.
- Certificate import rejects malformed PEM/chains, key mismatch, invalid/expired/overlong validity, unsupported algorithms/weak keys, missing/incorrect SANs, duplicate/conflicting fingerprints; actual cert is parsed/verified, not trusted from metadata.
- ACME: HTTPS only (no insecure downloads), bounded HTTP client/timeouts/response size, staging/mock tests only; no DNS credentials in Core config/env/logs; no provider SDK; rate-limit/backoff and old-cert preservation on failure.
- Firewall: only `inet h2mp`; never global flush/unrelated tables; preview actual state when available; explicit confirmation for sensitive changes; management/listener lockout guards; apply atomically with snapshot/rollback and honest partial-failure reporting; no unrestricted bypass.
- Ports: DB record is not proof of availability; check OS binding where safely available through narrow helper; prevent overlaps/duplicate allocations; transaction/lease/concurrency tests; rollback on failure.
- Hopping: validate range/interval against pinned Core semantics and H2MP ownership; no firewall changes outside allocated ranges; disable/remove/rollback; no claim of interval in URI; no insecure client fields.
- RBAC/tenant/CSRF/IDOR/rate limits/audit/redaction regression per existing API middleware; cross-tenant 404; secrets canary scans.

## 13. SQLite/PostgreSQL compatibility

- Same version/name/statement split; checksums distinct per dialect; no dialect-specific app logic.
- Repositories use tenant scopes, parameterized SQL, transactions; SQLite `BEGIN IMMEDIATE`/busy timeout; PostgreSQL advisory locks for port/firewall/hopping allocation; no exclusion constraints that SQLite cannot enforce.
- Migration/contract tests on real SQLite and real PostgreSQL 16.2; M9→M10 upgrade, backup/restore, concurrency; existing M2–M9 contract suites preserved.
- M9 schema expectation numbers/tests must be updated to 9 only after migration is added; not before.

## 14. Standalone/Centralized support boundaries

- **Standalone (Mode A):** implement real local certificate/ACME/instance assignment, ports, firewall and hopping through local Agent/helper; tests use local Agent/helper/real pinned Core where possible.
- **Centralized (Mode B):** M12 remote Agent/mTLS/multi-server is not authorized. M10 must not implement remote enrollment, remote firewall/cert execution or distributed reconciliation. APIs/UI must report remote/unsupported actions as unavailable until M12; shared domain/API schema must be ready for later integration. No remote operation may be displayed as functional.
- Panel TLS runtime/ACME boundary documented in section 7; static TLS flags unchanged.

## 15. M10 gate mapping

- **G-B16 (ACME provider/credentials):** implementation decision: HTTP-01 first, no DNS provider plugin; DNS-01/Cloudflare/Route53 blocked pending OQ-19/G-B16 approval. Gate will be **PARTIAL/BLOCKED**, not falsely closed. ACME staging/mock issuance/renewal/failure tests required for HTTP-01.
- **G-C02 (nftables table-only snapshot/plan/apply/rollback/preservation):** close with new root tests in an **isolated network namespace** (`unshare -n`), seeding unrelated IPv4/IPv6 filter/NAT rules; apply/change/rollback/remove; assert unrelated state unchanged; helper rejects global flush/other tables. Existing M3 root tests are reused/expanded. No host production firewall mutation.
- **G-C04 (file/dir modes/ownership/posture):** close for certificate/ACME directories and helper writes with Linux root tests (0700/0600/0640, symlink/loose-mode rejection); Windows mode tests are not evidence. ACME account key/dir modes tested.
- **G-B02/G-B04/G-C17/G-C18 and prior gates:** preserve; new client hopping fixtures must retain no `insecure`/secret leakage and Core pin unchanged; SPA CSP/a11y tests remain.
- **G-B03/G-C17:** extend client renderer tests for hopping; no `insecure`; URI interval limitation documented; real-client parser fixtures only where validated.
- **G-B19/G-C19:** no new retention/disk-full claims; M10 operational history uses existing operations/audit; M11 remains responsible for full backup/retention/DR.
- M11–M13 gates are not closed/claimed.

## 16. Test and regression strategy

- Go unit/domain tests for cert validation/import/assignment, ACME account/challenge parsing, firewall compiler/model, port ranges/availability, hopping validation; fuzz typed parsers.
- API tests: authn/RBAC/CSRF/tenant/IDOR, validate/conflict/duplicate, secret/private-key canaries, certificate metadata-only, ACME mock/staging failure preserves old cert, firewall preview/apply/rollback operation state, port concurrency/availability, hopping lifecycle/IDOR, OpenAPI parity.
- DB: SQLite real temp DB + PostgreSQL 16.2; migration/upgrade/backup/restore; contract suite M10 + M2–M9 regressions; transaction/concurrency.
- Helper: non-root unit tests/fuzz; root Linux tests in **isolated network namespace** using `unshare -n` (disposable, no live host firewall), unrelated IPv4/IPv6 rules seeded; file modes/symlink; helper unavailable fail-closed; no shell/static scan.
- Agent: fake helper tests for network task execution, timeout/error mapping; real helper/Agent integration in Linux harness where feasible; operation idempotency/lease.
- Core/E2E: pinned Core build/version/hash unchanged; real Core client/server with helper-managed redirect in isolated netns for hopping and traffic transfer where feasible; if environment cannot provide a real client test, mark **NOT VERIFIED** with exact reason. Client fixture tests for URI/Clash/sing-box/JSON; no insecure.
- Frontend: Vue-TSC/lint/Vitest/Playwright real API flows for all four pages, permission-aware UI, accessibility, responsive; CSP/storage/console checks.
- M0–M9 regression: Windows full suite, `scripts/ci.ps1`, static checks/build, Linux full API/app/server/CLI/clientconfig, SQLite/PostgreSQL contracts, frontend checks, Playwright. Core binary/hash unchanged.

## 17. Dependencies and licensing implications

- ACME client: `golang.org/x/crypto/acme` from the **already pinned** `golang.org/x/crypto v0.62.0` (BSD-3-Clause, same module/license); no new module/version. Import will be restricted to a new `internal/acme/` (and possibly `internal/app/`/`internal/api/` for request types) via the constraint allowlist. `acme/autocert` is not planned.
- No DNS provider SDK, no third-party UI library, no new database driver, no Core fork/upgrade. Test-only ACME mock/staging uses Go stdlib.
- Existing `rsc.io/qr`, `gopkg.in/yaml.v3`, SQLite/PostgreSQL drivers unchanged; frontend packages unchanged unless a test-only need is approved (none planned). License/provenance docs updated with x/crypto acme scope and test-only mock clarification.
- Pinned Core `v2.14.1` commit/SHA/size unchanged.

## 18. Open questions and blockers

1. **DNS-01 provider integration/credentials (OQ-19/G-B16): BLOCKED.** No approved provider set or credential placement; M10 will not invent a provider or expose inert DNS controls. HTTP-01 only; G-B16 PARTIAL.
2. **Production ACME staging/public challenge:** no public domain/port-80 exposure in this environment; tests will use a local mock/staging-directory harness and clearly mark real Let's Encrypt staging/real provider issuance **NOT VERIFIED**. No production issuance during tests.
3. **TLS-ALPN-01:** not selected (TCP/443/panel/Core TLS interaction; no approved implementation path). Documented future work, not claimed.
4. **Panel TLS runtime/ACME:** current server only supports startup flags; no approved dynamic panel cert path. M10 instance cert management only; panel TLS lifecycle remains M11 unless separately authorized.
5. **Core built-in server port-range:** deliberately not used because it mutates host firewall as the Core process and would require root/CAP_NET_ADMIN. M10 uses base listen + Helper `inet h2mp` redirect (official manual path). This preserves privilege separation; documented as a design decision.
6. **OS-level port availability:** helper must be extended with a bounded bind-check operation; checking from CP directly is not approved. If helper is unavailable, availability is reported Unknown, never Available.
7. **Firewall actual-state read/preview:** no CP→helper sync query exists; M10 will add a read-only typed helper observe op executed through the Agent and persist/return observed hash/status. UI must clearly label stale/unknown actual state; no fabricated applied state.
8. **Panel/client TLS validation:** no real Clash/Mihomo/sing-box binaries are bundled; renderer fixtures/docs will be used, and real-client tests marked NOT VERIFIED unless a validated client is available. Official Core client config validation and pinned Core source checks are used.
9. **Port overlap exclusion:** SQLite lacks range exclusion constraints; enforce via transaction + application + PostgreSQL advisory lock and shared contract tests. Document the residual race/DB-level limitation.
10. **ACME revocation:** no approved CA revocation workflow; M10 does not claim CA revocation. Local certificate deletion/assignment removal is supported only where safe.
11. **M11–M13:** out of scope; no remote Agent/mTLS/multi-server, live DR/backup, installer/update, external notifications, or final hardening work will be added.

## Implementation decisions (recorded before code)

- Migration `0009_m10_network` will add `acme_accounts`, `hopping_profiles`, certificate renewal/verification columns and firewall rule metadata; do not modify 0001–0008.
- Certificate documents/revisions will be extended with a controlled way to supply imported/ACME material and preserve the previous stats secret/config YAML for certificate-only hot reload; no plaintext key storage.
- Firewall/port/hopping operations will use the existing typed operation engine and Agent/Helper; no new privileged architecture, shell, or raw nftables surface.
- HTTP-01 ACME only; staging/mock tests; DNS provider integration blocked as above.
- Standalone real local behavior first; Centralized remote execution/UI must show unsupported until M12.
- All test evidence will distinguish PASS/PARTIAL/NOT VERIFIED; Core pin and M0–M9 regression gates preserved.

**Conclusion: PROCEED with M10 implementation within these decisions and blockers; M11–M13 remain unauthorized.**