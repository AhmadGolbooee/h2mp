# M10 API - Certificates, ACME HTTP-01, Firewall, Ports & Hopping

This addendum documents the additive M10 REST surface. The machine-readable
contract is the embedded OpenAPI 3.1 document (`/api/v1/openapi.json`, info
version `1.0.0-m10`). All routes use the existing session-cookie or scoped
bearer API-key authentication, CSRF protection on unsafe session requests,
tenant scoping (cross-tenant resource IDs return `404`), problem+JSON errors,
audit events, and optional `Idempotency-Key` on mutating routes marked below.
No M10 route accepts raw nftables, shell commands, arbitrary unit names, paths
or URLs.

Permission names reuse the existing RBAC catalogue:
`certificate:read`, `certificate:write`, `firewall:read`, `firewall:write`,
`instance:read`, `instance:config:write`, `instance:operate`,
`operations:read`. Built-in roles are unchanged; Viewer/Auditor can read,
Owner/Admin can write, and Operator can read plus allocate ports through its
existing `instance:config:write` permission.

## 1. Certificates

| Method | Path | Permission | Idempotent | Notes |
|---|---|---|---|---|
| GET | `/api/v1/certificates` | `certificate:read` | - | Filters `status`, `origin`, `instance_id`, `limit` (max 500). Metadata + public cert PEM only. |
| GET | `/api/v1/certificates/{id}` | `certificate:read` | - | Actual-material verification status. Never returns private key/ciphertext. |
| POST | `/api/v1/certificates/import` | `certificate:write` | yes | `{name, cert_pem, key_pem, instance_id?, auto_renew?}`. Validates chain/key match/SANs/validity. `key_pem` is write-only, encrypted at rest. |
| POST | `/api/v1/certificates/generate` | `certificate:write` | - | `{name, sans[], auto_renew?}`. Platform self-signed ECDSA P-256 via existing Core certificate primitives. |
| POST | `/api/v1/certificates/{id}/verify` | `certificate:read` | - | Re-verifies stored cert + encrypted key (returns `valid`, `key_match`, expiry/status); updates `last_verified_at` and status. |
| DELETE | `/api/v1/certificates/{id}` | `certificate:write` | yes | Removes unassigned inventory only; assigned certificates return `409`. |
| POST | `/api/v1/certificates/{id}/assignment/preview` | `certificate:read` | - | `{instance_id}` -> compatibility, SAN match, current/new fingerprint, `changes_certificate`, rollback hint. |
| POST | `/api/v1/certificates/{id}/assign` | `certificate:write` + `instance:config:write` + `instance:operate` | yes | `{instance_id, confirm:true}` -> `202` with operation task (`core.config.apply`). Creates a **certificate-only** configuration revision: rendered Core YAML, stats secret and existing auth stay unchanged; only the certificate/key change, enabling Core mtime hot reload without restart. |
| DELETE | `/api/v1/certificates/{id}/assignment` | `certificate:write` | yes | Safe detach; refuses unsafe removal when the certificate is the instance's active material (`409`). |
| GET | `/api/v1/acme-accounts` | `certificate:read` | - | Metadata only (`id`, `name`, `directory_url`, `contact_email`, `status`, timestamps). |
| POST | `/api/v1/acme-accounts` | `certificate:write` | yes | `{name, directory_url, contact_email}`. HTTPS required; loopback plain HTTP only when `H2MP_ACME_ALLOW_LOOPBACK=1` (tests). Account key is generated server-side, envelope-encrypted, never returned. |
| POST | `/api/v1/certificates/acme/issue` | `certificate:write` | yes | `{name, account_id, domains[], http01_listen?, auto_renew?}` -> `201` `{certificate, operation?}`. HTTP-01 only; rejects wildcards, IPs, non-FQDN, bad directory/listen values before network I/O. |
| POST | `/api/v1/certificates/{id}/renew` | `certificate:write` | yes | `{http01_listen?, apply?, confirm?}`. Renews ACME inventory in place; on any failure the old working certificate/key/fingerprint stays untouched and `renewal_status=failed`/`last_renew_error` are recorded (redacted). `apply:true` requires `confirm:true`. |

Certificate view fields include `origin` (`self_signed|imported|acme`), public
`cert_pem`, `sans`, `subject`, `issuer`, `serial`, `fingerprint_sha256`,
`not_before`, `not_after`, `status`, `verification_status`, `key_match`,
`auto_renew`, `renewal_status`, `renewal_attempts`, `renewal_next_at`,
`last_verified_at` and `deployed_generation`. Private key PEM/ciphertext is
never serialized in any response, log or audit metadata.

**ACME scope note (M13):** DNS-01 Cloudflare adapter is implemented with
encrypted credentials and mock-provider tests and is selected with
`challenge:"dns01"` + `dns_provider_id`; public staging/real zone verification
remains NOT VERIFIED. Historical M10 limitation record:
G-B16/OQ-19. No DNS provider SDK or inert provider endpoints exist. TLS-ALPN-01
is not implemented. Panel TLS runtime/ACME remains a documented M11 boundary;
the server keeps its startup `--tls-cert/--tls-key` flags.

## 2. Firewall (managed `inet h2mp` only)

| Method | Path | Permission | Idempotent | Notes |
|---|---|---|---|---|
| GET | `/api/v1/firewall` | `firewall:read` | - | Deterministic desired plan (`compiled_script`, `desired_sha256`, rule counts), redacted observed state, `actual_known`, `drift`, warnings, rules and operation hint. Never mutates host state. |
| GET | `/api/v1/firewall-rules` | `firewall:read` | - | Desired H2MP-owned rules (`limit`, max 500). |
| POST | `/api/v1/firewall-rules` | `firewall:write` | yes | Creates a typed rule. Only `accept`/`redirect`, `udp`/`tcp`, `family ipv4|ipv6`, valid port ranges and optional masked source CIDRs. No `drop`, raw expressions, other tables or global flush. |
| GET | `/api/v1/firewall-rules/{id}` | `firewall:read` | - | One desired rule. |
| PATCH | `/api/v1/firewall-rules/{id}` | `firewall:write` | yes | Updates a desired rule and clears `applied_hash` (drift until re-applied). |
| DELETE | `/api/v1/firewall-rules/{id}` | `firewall:write` | yes | Deletes a desired rule. Apply is required to change host state. |
| POST | `/api/v1/firewall/observe` | `firewall:read` | - | `202` enqueues `network.firewall.observe` through Agent/Helper. Result records table presence + SHA-256 of observed `inet h2mp` content. |
| POST | `/api/v1/firewall/apply` | `firewall:write` | yes | `{confirm:true}` (required) -> `202` enqueues `network.firewall.apply`. Helper snapshots current `inet h2mp`, applies atomically with `nft -f`, verifies table presence/content and rolls back on failure. Unrelated IPv4/IPv6 tables are untouched. |
| POST | `/api/v1/firewall/rollback` | `firewall:write` | yes | `{snapshot_id, confirm:true}` -> `202` restores an exact Helper-owned snapshot ID (16–64 lowercase hex). Result includes restored digest, stored in observation state. |

Drift semantics: when actual state is known, drift is true if observed table
presence differs from desired chains, observed digest is missing, or any
enabled desired rule's `applied_hash` differs from the last observed digest.
Before first apply/observation, pending desired rules also report drift; the
response includes a warning that actual state is unknown. A failed apply keeps
the previous observation and records `last_error`; hopping profile state becomes
`failed`. No automatic blind retries (`max_attempts=1`).

Lockout safeguards: managed rules cannot express `drop` or policy changes;
unmanaged tables/rules are never included in plan/apply/rollback; chain policies
are fixed to `accept`; explicit confirmation is mandatory for apply/rollback.

## 3. Ports

| Method | Path | Permission | Idempotent | Notes |
|---|---|---|---|---|
| GET | `/api/v1/ports` | `firewall:read` | - | Filters `instance_id`, `protocol`, `purpose`, `status`, `limit` (max 500). Adds `instance_name`, config/firewall/conflict context. |
| POST | `/api/v1/ports` | `firewall:write` or `instance:config:write` | yes | Allocates/reserves `{instance_id?, protocol, purpose, port_start/port_end}` or auto-allocates `{pool_start, pool_end, count}` (count <= 1024). Overlap returns `409`. |
| DELETE | `/api/v1/ports/{id}` | `firewall:write` or `instance:config:write` | yes | Releases an allocation. |
| POST | `/api/v1/ports/{id}/check` | `firewall:read` | yes | `202` enqueues `network.ports.check` (bounded to <= 64 ports per allocation). |
| GET | `/api/v1/ports/history` | `firewall:read` | - | Recent port check operation tasks (`limit`). Mutating port actions are also audited. |

A database row is **not** proof of availability: new allocations start with
`check_status=unknown`. Only a succeeded Helper bind probe reports
`available`/`unavailable`; a failed or unavailable Helper leaves
`check_status=unknown` (fail-closed, never optimistic). The check task obtains
`firewall:read`; allocation/release require write permission.

## 4. Hysteria 2 port hopping profiles

| Method | Path | Permission | Idempotent | Notes |
|---|---|---|---|---|
| GET | `/api/v1/hopping-profiles` | `firewall:read` | - | Filters `instance_id`, `include_deleted`, `limit`. |
| POST | `/api/v1/hopping-profiles` | `firewall:write` or `instance:config:write` | yes | `{name, instance_id, port_set, interval_mode, interval_seconds|min_interval_seconds/max_interval_seconds, enabled?}`. `port_set` is a comma-separated list of individual UDP ports and/or inclusive ranges (e.g. `443,8443,2053-2096`); duplicates/overlaps are normalized, bounds 1..65535, max 4096 unique ports. Legacy `port_start`/`port_end` input is still accepted and migrated to canonical `port_set`. Fixed interval >= 5 s, random `5 <= min <= max <= 86400`; one active profile per instance. |
| GET | `/api/v1/hopping-profiles/{id}` | `firewall:read` | - | Profile state (`pending|active|disabled|failed`), canonical `port_set` (plus derived compatibility `port_start`/`port_end`), applied time, last snapshot ID, last error. |
| PATCH | `/api/v1/hopping-profiles/{id}` | `firewall:write` or `instance:config:write` | yes | Updates and resets status to `pending` (re-apply required). |
| DELETE | `/api/v1/hopping-profiles/{id}` | `firewall:write` or `instance:config:write` | yes | Soft-deletes after detaching managed hopping rules and releasing its hopping allocations. |
| POST | `/api/v1/hopping-profiles/{id}/preview` | `firewall:read` | - | Non-mutating compatibility preview: base Core listen port, canonical `port_set`, `redirect_ports` (non-base intervals), interval, per-interval redirect action, allocation overlap warnings, URI interval limitation note. |
| POST | `/api/v1/hopping-profiles/{id}/apply` | `firewall:write` or `instance:config:write` | yes | `{confirm:true}` -> `202`. The base listen port may be included in the set and is served directly by Core; every other contiguous interval gets a managed UDP redirect rule, reserves/reuses UDP hopping allocation(s) (one per interval), and enqueues `network.firewall.apply`. Profile becomes `active` only when the apply task succeeds. |
| POST | `/api/v1/hopping-profiles/{id}/disable` | `firewall:write` or `instance:config:write` | yes | `{confirm:true}` -> `202`. Removes managed hopping rules, releases allocation, marks disabled, enqueues firewall apply. |
| POST | `/api/v1/hopping-profiles/{id}/rollback` | `firewall:write` | yes | `{confirm:true}` -> `202`. Restores the profile's last applied Helper snapshot; `409` if no applied snapshot exists. |

**Core/client semantics:** the pinned Core server keeps one base UDP listen
port and never receives root/CAP_NET_ADMIN; the Helper owns the redirect table.
Client configuration rendering (`internal/clientconfig`) follows official
pinned semantics:

- **URI**: `host:port1,port2,start-end` multi-port format; official pinned
  Hysteria 2 client v2.14.1 parses this (its forked URL parser accepts `-`/`,`).
  The URI still cannot encode a hop interval, and H2MP does not invent a
  non-standard query field.
- **Clash/Mihomo**: `ports: "port1,port2,start-end"`, `hop-interval: <seconds>`
  (or `"min-max"` for random mode).
- **sing-box**: `server_ports: ["port:port", "start:end"]` (sing-quic requires
  `:` in every entry; single ports are `N:N`), `hop_interval: "<n>s"` (range
  when random), no insecure flag.
- **Xray**: `finalmask.udp` `udphop` `remotePorts: "port1,port2,start-end"`
  (`PortList` accepts comma-separated ports/ranges), `interval: "N"` or
  `"min-max"`.
- **JSON**: canonical `port_set`/`port_range`, `port_ranges`, `hop_interval`
  metadata, plus explicit `brutal` hints when configured and Gecko/TLS fields.

## 5. Idempotency, audit and redaction

Idempotent M10 routes require the existing `Idempotency-Key` header for replay
protection and use tenant/principal/endpoint-scoped records. Audit actions:
`certificate.*`, `acme.account.created`, `firewall.rule.*`,
`firewall.apply.requested`, `firewall.rollback.requested`,
`port.allocated`, `port.released`, `hopping.profile.*`. Audit metadata covers
names, ranges, fingerprints and operation IDs only; private keys, account keys,
CSR/challenge tokens and passwords are never logged.

## 6. Unsupported / deferred controls

- No DNS-01 provider automation or fake provider endpoints (G-B16/OQ-19).
- No panel TLS runtime certificate/ACME management (M11 boundary).
- Remote/multi-server M10 execution is not implemented; standalone Mode A is
  the only supported target (M12 boundary).
- No CA revocation workflow; safe local inventory deletion/detachment only.
- No arbitrary nftables, shell, unit, path, URL or privileged command API.
