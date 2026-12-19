# Phase 3 — Security Architecture

- Basis: all findings in `security-audit/initial-findings.md` (5 Critical, 31 High, 51 Medium, 42 Low, 22 Info across 13 ID-tracked repos + narrative findings for `#1`, `#2`, `#4`, `#5`), themes T1–T11, and positive practices (`security-audit/initial-findings.md` §5).
- This is a design control set. No control has been implemented or tested; verification requirements are in `security-remediation-plan.md` and `acceptance-criteria.md`.
- Threat model: Internet-exposed admin API/panel; untrusted client traffic; compromised or lost node disks; network attackers between CP and agents; malicious tenant user with a valid account (privilege escalation/horizontal movement); supply-chain attacker on downloads/updates; local unprivileged user on a node; stolen backups; operator error. Out of scope for baseline threat model: physical hardware attacks beyond disk encryption recommendations, browser compromise of an authenticated admin, CP kernel compromise, legal coercion.

## 1. Trust boundaries and data flow

```text
[Untrusted Internet]
   │ TLS 1.2+/QUIC            │ HTTPS API (session/API key)        │ Hysteria client traffic
   ▼                           ▼                                    ▼
┌───────────────┐      ┌──────────────────────┐            ┌──────────────────┐
│ Hysteria core │◀────▶│ h2mp-authd (loopback)│            │ CP public API/UI │
│ (hysteria u.) │      │ per-node, unpriv.    │            │ (h2mp user)      │
└──────┬────────┘      └──────────┬───────────┘            └────────┬─────────┘
       │ loopback stats (secret)   │ mTLS/Unix                    │ DB TLS/least privilege
       ▼                           ▼                              ▼
┌──────────────────────┐   ┌────────────────┐              ┌─────────────────┐
│ h2mp-agent (unpriv.) │──▶│ h2mp-helper    │              │ SQLite / Postgres│
│ cache/WAL/state      │   │ (root, typed)  │              └─────────────────┘
└──────────────────────┘   └───────┬────────┘
       ▲ outbound mTLS             │ fixed paths / systemd / inet h2mp nftables
       │                           ▼
┌──────┴──────────────────────────────────────────────┐
│ Control Plane Agent gateway (per-agent certificates)│
└─────────────────────────────────────────────────────┘
```

Trust boundaries: (B1) Internet↔CP public API; (B2) Internet↔core data plane; (B3) CP↔Agent network; (B4) Agent/authd↔helper Unix socket; (B5) helper↔core/systemd/nftables/files; (B6) CP↔DB; (B7) browser↔SPA (XSS/CSRF); (B8) CP↔external services (ACME, DNS, webhooks, notifications, object storage); (B9) tenant↔tenant within CP.

## 2. Control themes mapped from Phase 2

| Theme | Phase 2 evidence (examples) | Design controls |
|---|---|---|
| T1 unpinned download/execute as root | `BLZ-09`, `ANY-09/12`, `GEO-05`, `HIH-01/05`, `NDG-03`, `SOD-01`, `FLM-02/08`, `MSH-03`, `EVO-03/04`, `ZP-05`, `FL-12`, `#2 nodeSetup.js` | Signed release manifests verified by installer and Agent; SHA-256 per artifact; TLS verification mandatory; no `curl|bash`; no closed-source binaries; pinned base images/actions; SBOM |
| T2 root panel/service & host control | `BLZ-03`, `ANY-08`, `GEO-09`, `HIH-04`, `NDG-03`, `FL-12`, `ANY-05/06/07` | CP/agent/authd unprivileged; `h2mp-helper` typed RPC with peercred, allowlist, no shell; systemd sandboxing; no SSH; no arbitrary jobs |
| T3 credential/secret handling | `BLZ-05`, `#4 §4 item 2`, `#5 §4 item 5`, `FL-07`, `GEO-01/03/08`, `HIH-02/03`, `NDG-01`, `SOD-03`, `ABX-06`, `#2 §4 item 1/2` | Envelope encryption; Argon2id admin passwords; CSPRNG credentials; no deterministic derivation; write-only secret APIs; redaction; key files 0600; no secrets in argv/logs/tasks |
| T4 admin auth/session/authz | `BLZ-01/02/06`, `ANY-01/02`, `#4` defaults/SHA-224/JWT, `#5` no limits, `GEO-01/02`, `SUI-01/02`, `ZP-02/03/04/11`, `FL-01/02/08/13`, `MSH-01` | Argon2id; opaque revocable server-side sessions; rotation; cookie flags; CSRF+Origin; lockout/rate limit; TOTP replay counter; scoped hashed API keys; RBAC enforced in services; no query-string login; no default credentials |
| T5 callback/stats trust boundary | `#2 §4 item 8/9/4`, `#4 §4 item 7`, `#5 §4 item 4`, `GEO-01`, `HIH-03`, `ANY-02`, `FL-06`, `BLZ-06` | Loopback-only stats/authd; per-instance high-entropy secret; constant-time compare; HTTPS verified auth callback (no `insecure`); fail-closed cache; no `clear=true` billing; rate limit keyed on real network identity; no public stats API |
| T6 TLS/cert weaknesses | `NDG-04/05`, `SOD-02`, `FLM-01/03/06/12`, `EVO-01/05/07`, `BLZ-11`, `HIH-06`, `GEO-03`, `ZP-01`, `ANY-10`, `MSH-05` | SAN+pin self-signed; bounded validity; key 0600; no `insecure` defaults; ACME with proper schema; DNS credentials never in core config; verify on apply; strict SNI guard where compatible |
| T7 firewall/network hazards | `FLM-04`, `EVO-02`, `NDG-07`, `GEO-06`, `ZP-08`, `ANY-11`, `FLM-05/09/10` | Dedicated `inet h2mp` nftables table; atomic snapshot/plan/apply/rollback; tagged cleanup only; IPv6 parity; no resolver overwrite; verify result; no shell strings |
| T8 node orchestration trust | `#2 §4 item 3`, `ANY-03/04`, `FL-04/05`, `BLZ-04`, `SUI-02` | Per-agent mTLS identity; one-time enrollment; short-lived certs + rotation/revocation; no SSH/auto-install; signed assignments/desired state; replay protection; tenant/server binding; scoped agent tokens (no admin API) |
| T9 backup/restore/durability | `BLZ-08`, `FL-07/14`, `#2 §4 item 12`, `#4 §4 item 2`, `#17`, `#9` | AES-256-GCM encrypted archives; recovery key not stored with backup; manifest signature/checksums; staged transactional restore + pre-restore backup; reject traversal; no blind drop |
| T10 bolt-ons/unauditable components | `ANY-05/06`, `ZP-05`, `EVO-04`, `ABX-02/03/04`, `ANY-13`, unlicensed repos | Excluded from baseline; future plugin requires security/licence review; official core only; clean-room code (no copied GPL/unlicensed code) |
| T11 core control-surface cautions | `#1 extras/trafficlogger/http.go:74-135,103`; `extras/outbounds/acl.go:45-98`; `app/cmd/server.go` defaults | Bind stats/authd to loopback; random per-instance secrets; constant-time checks; explicit deny/reject ACL fallback guidance; `sniGuard: strict` where possible; disable core update check outbound by default |

## 3. RBAC and multi-tenant authorization

- **Permission catalogue** (static, e.g. `resource:action[:qualifier]`): installation/system settings, server read/write/delete, enrollment create, instance read/config:write/operate/delete, session read/kick, user read/write/delete, quota write, profile read/write, policy read/write, subscription read/write, usage read, certificate read/write, domain/dnsprovider write, firewall read/write, backup read/create/restore/delete, monitoring read, alert read/write, notification read/write, diagnostics read, job read/write, update read/apply, operations read/write, audit read, admin write, role write, apikey write, migration run.
- **Built-in roles** (tenant-scoped, copied to tenant on creation, customizable by Owner):
  - **Owner:** all permissions, sole role that can manage roles/admins/installation settings and transfer ownership; cannot delete last Owner.
  - **Admin:** all operational/resources except role/admin management and installation-level settings; can manage API keys? only own keys unless granted `apikey:admin`.
  - **Operator:** read everything operational; instance operate/config apply (if granted), user read/write, session kick, backup create/run, alerts ack; cannot read audit? give audit read optional; cannot manage admins/keys/roles/server credentials.
  - **Viewer:** read-only operational resources (no secrets), no audit? audit read separate; no mutations.
  - **Auditor:** read-only audit events + operations + configuration history; no operational writes; no secret reveal.
- **Checks:** enforced in application service layer with `Authorize(principal, action, resource)`; tenant scope always applied; `403` vs `404` semantics (`api-specification.md` §3.2). UI hiding is convenience only.
- **Tenant isolation:** see `data-model.md` §4; composite constraints, repository scoping, tenant-bound agents/tokens; optional Postgres RLS as defense-in-depth.
- **Last-owner protection / separation of duties:** cannot remove last Owner; API key scopes cannot exceed owner's current permissions; server decommission/restore require elevated permission and re-auth.

## 4. Administrator authentication, sessions, 2FA, API keys

### 4.1 Passwords and first-run
- Argon2id with per-password salt and versioned parameters (calibrated at deployment; defaults documented in code later; memory-hard). No unsalted SHA-256/SHA-224/MD5, no reversible storage, no plaintext compare. Verification uses constant-time comparison; rehash on parameter change.
- No default credentials. Installer/`h2mp init` generates a one-time bootstrap secret (high entropy) displayed only to TTY/local terminal, hashed in DB, expires after first login or 30 min. First login forces password change and offers/enforces TOTP setup per policy.
- Password policy: minimum length/breached-password block optional (no forced periodic rotation, which encourages weak choices); login errors generic; no user enumeration; timing-safe dummy hash for unknown users.
- Lockout/rate limiting: per account + trusted client IP, exponential backoff/lockout after threshold; protect against account-DoS by preferring progressive delays + IP throttling over indefinite lockout. Configurable.
- Password reset: admin-triggered one-time reset secret shown once/audited; self-service reset requires out-of-band/email configuration (not baseline P0); reset revokes all sessions.

### 4.2 Sessions
- Opaque 256-bit CSPRNG session token; store keyed hash (server pepper from master key) not plaintext. Cookie `__Host-` prefix where possible (`__Host-h2mp_session`), `HttpOnly; Secure; SameSite=Lax/Strict; Path=/`; no `Domain` attribute. Session ID/token rotated at login, password change, privilege change; old token invalidated.
- Idle timeout (default 30 min, configurable) + absolute timeout (default 12 h, configurable; shorter for admins); server-side revocation; list/revoke sessions; revoke all on password change/disable/demote. No JWT-only/stateless session for admins (`ZP-02`, `#4`, `#5` findings).
- CSRF: for cookie-authenticated state-changing requests require `X-CSRF-Token` matching a signed/double-submit value bound to session, plus `Origin`/`Referer` allowlist check; SameSite as defense-in-depth. Reject state-changing GET/HEAD/OPTIONS. Login/logout endpoints also protected against login CSRF.
- Security headers: strict CSP (`default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'`; no unsafe-inline unless nonces/hashes for SPA bundle), `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` on tokens, `Permissions-Policy`, HSTS after HTTPS validated, frame denial.
- Step-up re-authentication for sensitive actions (rotate owner/API key, restore backup, decommission server, reveal secret once, change TLS/security settings) — require recent password/TOTP (e.g., within 5 min).

### 4.3 TOTP 2FA (P1)
- Secret generated with CSPRNG (≥160-bit), encrypted at rest; provisioning URI/QR shown once; enable requires verifying a code; recovery codes random, hashed at rest, shown once, single-use.
- Verification only after successful password step (pending challenge session short-lived, rate-limited); TOTP codes validated with ±1 step window and monotonic replay counter per admin (`totp_last_counter`); failed attempts limited (e.g. 5) per challenge/account; all 2FA changes audited and notify admin.
- No Telegram 2FA, no `random.randint` codes, no unlimited attempts (`ANY-01`).

### 4.4 API keys
- Format `h2mp_<prefix>_<secret>` (prefix for lookup, secret ≥256-bit CSPRNG); store prefix + keyed HMAC-SHA-256 hash; plaintext shown once only. Verify constant-time. Never in query strings/logs; `Authorization: Bearer` only.
- Scopes are explicit permission subsets; effective permission = intersection(key.scopes, owner's current permissions, tenant scope); if owner disabled/demoted/removed, key loses those permissions or is revoked. Expiry optional/max policy; rotation creates new key and overlaps/revokes old; last-used metadata; revoke immediate.
- Rate limit per key; separate automation keys per integration; audit actor = api_key id + owner.

## 5. Agent identity and enrollment (see `agent-protocol.md` for full protocol)

- Per-agent key pair generated locally; private key 0600 (non-exportable OS keystore where available). One-time enrollment tokens: ≥256-bit, hashed at rest, single use, short TTL (default 15 min), tenant/server bound. Optional admin approval of pending CSR/fingerprint for high-security tenants.
- Short-lived client certificates (default 7–30 days; configurable) signed by platform CA; rotation via mTLS before expiry with overlap; revocation checked on every agent request (or cache TTL ≤30 s). CP TLS server certificate verified by Agent against pinned CA bundle; no `insecure`.
- Mode A uses Unix socket with peer credentials; no enrollment token or network TLS. Same operation schema/closed enum.
- Agent authorization is server-scoped only: cannot call `/api/v1`; only its assignments/desired state/usage endpoints; no ability to request other servers' data or arbitrary tasks.
- Assignments/desired state optionally signed by CP signing key (Ed25519) so Agent verifies integrity independent of TLS terminator; includes generation, issue/expiry, server/instance binding.
- No SSH client, no `AutoAddPolicy`/`WarningPolicy`, no plaintext SSH passwords, no remote auto-install from external repos (`ANY-03`, `FL-04`).

## 6. Secret storage and encryption

- **Master key (KEK):** 256-bit random, stored outside DB in `/var/lib/h2mp/master.key` (mode 0600, owned by `h2mp`) or systemd credential/env from a secret manager; never in repo/config/backups alongside data? — backups include wrapped DEKs but recovery requires passphrase/recovery key; master key backed up separately by operator.
- **Envelope encryption:** each secret value/record encrypted with AES-256-GCM using a random 256-bit DEK; DEK wrapped by KEK (`key_id`/version for rotation). Additional authenticated data includes table name + row ID + tenant ID + field name to prevent ciphertext swapping across rows/tenants.
- **What is encrypted at rest:** client proxy credentials, instance config documents containing secrets (or a separate encrypted secrets blob), DNS provider credentials, ACME account keys, TLS private key copies stored by platform, TOTP secrets, notification secrets, backup archive keys, API key hashes use HMAC not encryption. Audit/parameters store references, not secrets.
- **Hashing:** admin passwords Argon2id; API keys/subscription tokens/session tokens/enrollment tokens/CSRF secrets: keyed HMAC-SHA-256 with pepper derived from master key (high-entropy inputs need no slow KDF); recovery codes hashed (Argon2id or HMAC if high entropy).
- **Key rotation:** KEK versioning; re-wrap DEKs online; DEK rotation per record on update/rotate; old keys retained only until data re-encrypted; audit key rotation.
- **Memory/process hygiene:** secrets not passed in argv/env where avoidable (`ps`/`/proc` exposure; `BLZ-05`), not logged, zeroize buffers in critical paths where practical; API responses redact; no secrets in error messages; core config 0640 root:hysteria (key 0600).
- **Node key custody:** private keys for Hysteria instances are held only where needed (node) plus encrypted copies in backups if configured; API never returns private keys; agents receive new keys encrypted to Agent cert/public key or via mTLS.

## 7. TLS and certificate handling

- Panel TLS mandatory for non-loopback access; TLS 1.2 minimum (prefer 1.3), modern cipher suites, HSTS after validation; cert/key mode 0600; automated renewal alerts.
- Self-signed server certificates: ECDSA P-256, SAN list includes every configured DNS name/IP, bounded validity (default 90 days–1 year, not 100 years/36,500 days), SHA-256 pin exported in client config (`pinSHA256`) so clients never need `insecure=1`. Core's `sniGuard` set to `strict` where config/version supports; otherwise document `dns-san` limitation.
- Core ACME: platform certificate service handles ACME (HTTP-01 via controlled endpoint/Agent, DNS-01 via provider API) so DNS provider tokens never enter Hysteria config (`GEO-03`, `ZP-01`); validate challenge/account config; reject `sni_hostIP`-style typos with schema validation; ACME client artifacts verified/signed (no `curl | sh`, no `--insecure`).
- Client config generation: refuse `insecure=1`/`tls.insecure: true` for managed profiles; include PIN or trusted CA; never set core `auth.http.insecure: true`; callback authd uses loopback HTTPS with a cert trusted by local core (private CA installed to system trust or loopback cert with SAN; explicitly no insecure flag). If loopback trusted CA is not feasible, use loopback HTTP **only** with per-instance secret on loopback and OS-level isolation — but design preference is verified loopback HTTPS; decision gate in `open-questions.md`.
- Certificate revocation handling: revoke old cert, deploy new atomically; failed deploy keeps old cert; expiry alerts at 30/14/7 days.
- Core CA (`clientCA`) supported for mTLS; private keys 0600; pins computed; all key material validated before write.

## 8. Network isolation and secure firewall operations

- Default deny inbound on nodes except explicitly managed listeners (core UDP port(s)/hopping range, masquerade/panel ports as configured, ACME HTTP-01 temporary if used); Agent has no inbound port; loopback-only services bound to `127.0.0.1`/`::1` (not `0.0.0.0`): stats API, authd, local helper sockets. Core stats listen set to loopback.
- Firewall management via `h2mp-helper`: dedicated nftables table `inet h2mp`; compile typed model; atomic `nft -f` transaction; snapshot before apply; verify after; rollback on failure; uninstall removes only H2MP table/rules. Never flush `nat PREROUTING`, never delete unrelated rules by broad match (`FLM-04`, `EVO-02`, `NDG-07`). Do not overwrite `/etc/resolv.conf` or set immutable flag (`GEO-06`).
- Port allocations tracked in DB; overlapping ranges rejected; allowlists for protocol/ports (e.g., no arbitrary TCP redirect to internal services); source CIDR validation; IPv6 parity.
- Egress: Agents only connect to configured CP; CP egress for ACME/notifications/webhooks/S3 limited by SSRF policy; DNS rebinding protection; optional egress proxy support; no core update-check (`api.hy2.io`) by default.
- Docker (P2): no Docker socket mounted into CP/Agent; privileged host access only via helper; images non-root/read-only where possible.
- Panel admin access can be restricted by IP allowlist/VPN in settings, but TLS/auth remain mandatory.

## 9. Audit logging

- Every authentication event (success/failure/lockout/TOTP), authorization denial, secret reveal, admin/role/key change, config draft/apply/rollback, instance lifecycle, user/credential/quota change, certificate issuance/deploy, firewall apply, backup/restore, update, agent enroll/rotate/revoke, server decommission, settings change creates an `AuditEvent` with actor, tenant, action, resource, outcome, request ID, task ID, before/after hashes, redacted metadata.
- Append-only enforced at DB role level (application role has INSERT/SELECT, not UPDATE/DELETE; retention purge via dedicated elevated job/role) and optionally hash-chained per tenant (`prev_hash`/`event_hash`) for tamper evidence; hash chain verification job alerts on break.
- Agent keeps local audit buffer when CP offline; syncs idempotently; local privileged helper logs operations to journald/local audit.
- Audit log excludes secrets/tokens/passwords/private keys; access controlled by `audit:read` (Auditor role); retention ≥365 days (security events 2 years); export tamper-evident JSONL with manifest.
- Operational logs are structured JSON (no secrets) with request IDs; separate from audit; bounded retention.

## 10. CSRF, SSRF, XSS and input validation

- **CSRF:** cookie-authenticated mutations require CSRF token + Origin/Referer validation; no mutating GET; login CSRF considered. API key/Bearer requests not vulnerable to CSRF but still validate Content-Type/Origin where relevant.
- **SSRF:** webhook URLs, masquerade proxy URLs, ACME/HTTP checks, DNS provider "test", diagnostics targets, remote import URLs are validated: scheme allowlist (https), resolve DNS and reject private/loopback/link-local/multicast/metadata ranges (IPv4+IPv6), re-resolve at send/connect time to prevent rebinding, explicit operator allowlist override with warning; outbound egress policy; redirects disabled or revalidated per hop; no arbitrary URL fetch endpoint. `masquerade` proxy mode requires explicit allowlist.
- **XSS:** SPA escapes output by default; no `v-html`/`innerHTML` on untrusted data; CSP without unsafe-inline; log viewer/config editor render as text; user/profile/header values sanitized; subscription headers validated (no CRLF/header injection).
- **Injection:** parameterized SQL only (repository layer); no shell interpolation anywhere (helper RPC enum, argv arrays for fixed binaries such as `systemctl`, `nft -f`; pinned core has no `hysteria check` command — Phase 4 WP2); YAML/JSON serialization via libraries (no string-concatenated config); path arguments validated and confined to fixed directories with `O_NOFOLLOW`/openat2; logs escaped.
- **Parsing/limits:** request body size limits (e.g., 1 MB JSON; config size bounded), strict schema decoding (unknown fields rejected except explicit pass-through), timeouts, max collection sizes, YAML alias/anchor limits (or JSON-only for untrusted config input), zip/archive traversal protections, filename validation.
- **Output/headers:** no secret fields in serializers by construction; redaction tests with canary secrets; error responses generic.

## 11. Privilege separation (host)

- `h2mp-server`: unprivileged user, no capabilities, read-only filesystem except state dir; cannot signal core or run systemctl.
- `h2mp-agent`: unprivileged user in `h2mp-agent` group; owns agent state; talks to helper socket; reads limited local status through helper.
- `h2mp-authd`: unprivileged dedicated user; only loopback HTTPS listener + access to signed policy cache (read) and decision log; no host control.
- `h2mp-helper`: root, small typed RPC: fixed path writes, allowlisted unit lifecycle, `inet h2mp` nftables apply/snapshot, verified binary swap, bounded read-only diagnostics. `SO_PEERCRED` checks; no shell; input schema closed enum; rate limits/timeouts; socket mode restricted.
- Core (`hysteria` user): one unit per instance; `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `PrivateDevices=yes`, `ProtectKernelTunables/Modules/ControlGroups=yes`, `RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX` (plus what core needs), `CapabilityBoundingSet` minimal (`CAP_NET_BIND_SERVICE` only if binding <1024 directly; prefer nftables redirect or unprivileged ports), `ReadWritePaths` limited to instance state/log; configs root-owned 0640 group-readable only by core.
- Installer runs as root by human operator, verifies signatures, leaves services unprivileged; no world-readable secrets (`umask 077` for key dirs), no `chmod 777`, no `chmod a+x /root`; helper/cp/agent unit files root-owned 0644 and verified on start.
- Local break-glass CLI: requires OS root on host, restricted Unix socket, audited, not reachable over network, not a web endpoint.

## 12. Secure updates and supply chain

- Release artifacts/binaries/core builds are signed (Ed25519 or minisign; private key offline/HSM in release pipeline), with SHA-256 in signed manifest per os/arch/version/channel. Installers verify signature/checksum before install; Agent verifies independently before staged swap.
- Update flow: fetch manifest → verify signature + expiry/rollback protection (min version/anti-downgrade) → fetch artifact → verify hash → snapshot current binary/config/DB → apply → health check → rollback on failure. No `curl|bash`, no `--no-check-certificate`, no unpinned `latest` URLs, no closed-source binaries. Core `api.hy2.io` check disabled by default. Mirrors allowed only with same signed manifest.
- Build pipeline: pinned dependencies with lockfiles/checksums, reproducible builds where feasible, SBOM, dependency and container scanning, least-privilege CI tokens, protected release branch, signed tags/artifacts, provenance/attestation. Third-party Go modules pinned via `go.sum`; frontend deps lockfile + audit.
- Version compatibility: platform declares supported official core versions and licenses; config validation uses capability metadata; no automated adoption of unknown new core versions without checksum/signature.
- Licence hygiene: clean-room implementation; no copies from GPL-3.0 or unlicensed repos; dependency licences reviewed (avoid linking GPL/sing-box in baseline; MongoDB SSPL/Redis RSAL not required).

## 13. Backup, restore and recovery security

- Backups encrypted client-side before leaving the node/CP: AES-256-GCM with per-backup random DEK wrapped by a key derived from operator-held recovery key/passphrase using Argon2id (salt+params in manifest) or a key-encryption key from secret manager. Recovery key never stored with backup; shown once at setup; rotation/re-wrap supported.
- Manifest (schema/platform versions, files, hashes, created_at, scope) signed/HMACed; restore verifies manifest, signature/HMAC, hashes, and version compatibility before staging; archive extraction confined (no path traversal/symlink escapes); archive size limits.
- Restore is transactional with pre-restore backup; application-level validation after staging; health/smoke checks; rollback/restore previous snapshot on failure. No blind `mongorestore --drop`/`DROP SCHEMA CASCADE`/`psql` without transaction/safety (`BLZ-08`, `FL-14`).
- Backups may contain secrets (DB encrypted columns + node key copies). Access restricted (`backup:*`), download audited, storage encrypted at rest (S3 SSE/local disk perms), retention deletion verifies removal. Restore requires elevated permission + step-up auth; audit.
- Control Plane backup covers DB, secrets (already encrypted; recovery key required), config metadata; node backup covers instance config/certs/state per manifest; remote Agent uploads encrypted archive over mTLS (or to pre-signed storage URL); CP never sees plaintext backup content unless restore is executed by authorized operator.
- Recovery security: recovery key custody guidance (offline, split knowledge optional); break-glass local admin path; compromised-agent recovery = revoke cert + re-enroll with new token + rotate affected secrets; compromised tenant = disable tenant/sessions/keys, rotate secrets, audit export; no hard-coded recovery backdoors.

## 14. Authentication callback and accounting security (core boundary)

- Stats API: per-instance secret ≥128-bit CSPRNG stored encrypted and always non-empty (empty secret disables core auth check; source compare is not constant-time), core `trafficStats.listen` on loopback, Agent compares constant-time; `/dump/streams` and `/online` never proxied to public; `/kick` only from Agent; no shared secret across instances/servers. **Phase 4 WP2 update:** core `/traffic` and `/online` are in-memory and reset on core restart, `/traffic?clear=true` is destructive, and `/kick` is one-shot stream termination consumed on the next traffic log (not a durable ban); durable revocation must be enforced by auth denial, and Agent accounting must detect restart/reset conservatively.
- Auth callback: core → local authd over loopback HTTPS with verified cert and per-instance secret header; authd → CP over Unix socket/mTLS; credentials never logged; constant-time verification of proxy credentials/userpass; no 5 s sleep DoS (`BLZ-06`); fail-closed on unknown/expired/over-quota; rate limits based on real peer address from core's established connection metadata, not spoofable fields; body/request limits; timeouts/circuit breaker; auth decision cache signed, scoped, short TTL (default 15 min, configurable; 0 = no offline grace); local authd serves decisions independently of Agent event loop (separate unit `h2mp-authd`). **Phase 4 WP2 update:** the core callback JSON contains only `{addr, auth, tx}` (no user-id or credential-version field); `addr` is core-observed peer `h.conn.RemoteAddr()` and fires per QUIC connection, not per forwarded stream; authd must resolve identity from `auth` and use the observed peer address.
- ACL safety: platform default templates include explicit `reject` fallback for private/internal ranges or operator-selected policy (core ACL is allow/route-based and defaults to direct; `analysis/core-vs-panel-capabilities.md` §1). UI warns that unmatched traffic follows default outbound; advanced ACL editing validates expressions/geo data dependencies.
- Core `sniGuard`: expose and default to `strict` where compatible; explain `dns-san` limitation. `ignoreClientBandwidth` and `speedTest` are opt-in, audited, bounded (speed test timeout), never enabled by default.
- Offline cache security: policy snapshot signed by CP key, contains only required user fields (no plaintext credential beyond what authd needs? store credential verification material: keyed hash or encrypted credential; never raw passwords in cache if possible: use keyed lookup hash for constant-time verification offline), expires; tamper fails verification; cache file 0600.

## 15. Positive patterns adopted (not copied)

| Source | Pattern adopted in design |
|---|---|
| `#9` `service/loginguard.go`, TOTP replay counter, session fingerprint invalidation, SameOrigin CSRF | Login throttling, TOTP counter, session binding/revocation, CSRF checks |
| `#2` scoped hashed API keys (`ck_...`), TOTP pending session, HMAC webhooks, backup key fingerprint | API key format/scopes, 2FA challenge, signed webhooks, backup verification |
| `#17` Ed25519 signed OTA/mirrors + rollback protection, openat2 transactional apply, recovery-key backups | Signed updates, safe file ops in helper, transactional plan/apply, encrypted backup recovery |
| `#13` validators/rollback/permissions, `#11` tagged firewall + CI client validation + e2e | Config validation/rollback, perms, `inet h2mp` tagging, CI validation |
| `#7` TOFU host-key pinning | Replaced by proper agent certificates (stronger than TOFU) |
| `#5` 1 s polling → SQLite WAL | High-frequency cumulative polling + local WAL buffer |
| `#1` core `cert` with SAN/pin, sniGuard, clientCA | Cert generation and TLS hardening defaults |

## 16. Security verification strategy (to execute in later phases)

- **Unit/property tests:** crypto (envelope AAD binding, rotation), token/password verification, validation rules, RBAC matrix, SSRF URL classifier, config serialization/redaction.
- **Integration tests (containers/VMs):** install on supported distros, systemd hardening (systemd-analyze security), helper RPC peercred/allowlist, nftables diff preserves unrelated rules, loopback-only binds, TLS scan, ACME staging, restore/rollback, Agent offline/reconnect, replay/tamper tests.
- **E2E/browser tests:** login/session/CSRF/2FA/rate limit, UI permission behavior with API enforcement, CSP/XSS canary checks, secret non-disclosure.
- **Security scanning:** SAST, dependency/SBOM audit, secret scanning, container/image scan, fuzzing of API parsers/config validators/archive extractor, dynamic scan of staging deployment.
- **Manual review gates:** threat model update per milestone, crypto review, release signing key ceremony, pen-test before MCPR.
- None of these tests have been run in Phase 3; they are acceptance requirements.
