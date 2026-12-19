# Phase 3 — Acceptance Criteria and Traceability

- Purpose: define what "done" means for every feature and for each release gate, so later implementation and testing can be judged objectively.
- Status: **planned criteria only.** No criterion has been executed or verified in Phase 3. Test IDs in `security-remediation-plan.md` are referenced where relevant.
- Priority and MCPR membership come from `feature-priorities.md`; milestones from `implementation-roadmap.md`. A criterion applies to both Mode A and Mode B unless marked otherwise.

## 1. Global (cross-cutting) acceptance criteria

These apply at every milestone, not only at release.

| ID | Criterion | Verification (to build/run later) |
|---|---|---|
| G-01 | All state-changing operations are authorized in the service layer by permission + tenant scope; cross-tenant access returns 404 | Endpoint × role × tenant authz matrix tests |
| G-02 | No default credentials, no plaintext secrets at rest/in logs/audit/tasks/backups/exports, no secrets in API GET responses | Canary-secret scan across logs/audit/dumps/exports/responses; static secret scan; review |
| G-03 | No component runs as root except `h2mp-helper`; helper accepts only typed allowlisted RPC from the agent UID/GID; no shell invocation anywhere | UID/process checks on VM; helper fuzz/negative tests; static scan for `sh -c`/shell exec |
| G-04 | Admin browser session uses `HttpOnly; Secure; SameSite` cookie + CSRF + Origin check; no token in URL/localStorage; state-changing GET rejected | Browser/integration tests; static scan of frontend storage/URL usage |
| G-05 | All downloads/updates/core artifacts are signature- and hash-verified before install/swap; no `curl|bash`, `--no-check-certificate`, or unpinned URLs | Installer/agent tamper tests; pipeline provenance check; static scan |
| G-06 | Destructive firewall/database/filesystem operations are snapshot→plan→apply→verify→rollback and touch only H2MP-owned resources | VM tests with pre-existing unrelated rules/files/data; helper rejection tests |
| G-07 | Every privileged/administrative mutation emits an append-only audit event with actor/tenant/action/resource/outcome/request ID | Audit query tests; DB permission check; hash-chain tamper test |
| G-08 | Data plane (Hysteria instances) continues serving when CP, Agent, or panel is stopped/crashed; existing sessions survive CP outage until local policy says otherwise | VM kill/stop tests (stop CP, agent, helper separately; verify tunnel traffic) |
| G-09 | Maneuvers/capabilities not supported by the installed core version are rejected at validation with actionable errors, not silently emitted | Version/capability gate fixtures (older/newer core) |
| G-10 | Every API mutation accepts `Idempotency-Key`; retries do not duplicate resources, charges, or applies; task results are idempotent | Idempotency/retry tests incl. concurrent duplicate requests |
| G-11 | Migrations are versioned, checksummed, tested fresh/upgrade/failure on SQLite and PostgreSQL; pre-migration backup/rollback path exists | Dual-dialect migration tests; failed-migration recovery test |
| G-12 | No code copied from GPL-3.0 or unlicensed Phase 2 repositories; dependency/licence/SBOM review passes; only official Hysteria core in data plane | Provenance/licence scan; dependency review gate |
| G-13 | Logs, metrics, and diagnostics redact secrets and are bounded by retention jobs; disk-full/retention behavior degrades safely | Canary scan; disk-fill test; retention job tests |
| G-14 | All time handling is UTC RFC 3339; clock skew surfaced; certificate/ACME logic relies on NTP | Time-travel/skew tests; response timestamp checks |
| G-15 | CLI performs through the same services/API as UI and records the same audit/task entries; stable exit codes for problem codes | CLI contract tests comparing records/effects with UI/API |
| G-16 | OpenAPI 3.1 document is generated/checked in CI and matches implemented routes; unknown-field and error-format compliance | Contract tests; schema diff gate |

## 2. Security baseline criteria (release-blocking)

Mapped to `security-remediation-plan.md`; each row's verification must pass before MCPR sign-off (and the subset needed for Mode A before the Mode A gate).

| Area | Acceptance criterion | Required test evidence |
|---|---|---|
| Admin auth | Argon2id hashes; constant-time verify; lockout/rate limit; generic errors; no default/legacy credentials accepted | BLZ-01, BLZ-02, ANY-01, GEO-01, MSH-01, #4-1, #4-2 tests |
| Sessions | Revocable DB sessions; rotation at login/password change; idle/absolute expiry; revoke-all on disable/password change; no JWT refresh tokens | BLZ-02, ZP-02, #4-3 tests |
| 2FA | TOTP ±1 step with monotonic replay counter, encrypted secret, single-use pending challenge, rate limited, recovery codes hashed | ANY-01, #9-pattern tests |
| API keys | `h2mp_<prefix>_<secret>` format, keyed hash stored, shown once, scopes ⊆ owner permissions, revocable, no query usage | BLZ-04, #2 scoped-key tests |
| MFA exclusion | No Telegram/Mini App admin login, no query-string credentials, no fallback auth branches | FL-01, FL-02 tests |
| Secrets at rest | Envelope AES-256-GCM + AAD; no deterministic derivation; no weak CryptoJS/MD5 KDF fallback; no hashes/secrets in exports | FL-07, #2-1/2, #4-2, GEO-01, ZP-01, GEO-03, NDG-01, NDG-02 tests |
| TLS/certs | Panel TLS mandatory; self-signed certs have SAN + SHA-256 pin, bounded lifetime, keys 0600; `insecure` forbidden for managed instances; ACME DNS tokens never in core config | FLM-01, EVO-01, FLM-03, FLM-06, FLM-12, EVO-05, EVO-07, NDG-04/05, SOD-02, ZP-01, GEO-02, GEO-03, #2-8/9, #4-7, #1-T11 tests |
| Agent trust | mTLS per-agent identity; one-time enrollment; rotation/revocation; replay/timestamp checks; cross-server isolation; no SSH; no plaintext credentials in heartbeat/desired state | BLZ-04, ANY-03, ANY-04, FL-04, FL-05, FL-06, FL-03, #2-3, #2-4, #5-1 tests |
| Callback/stats | Loopback-only binds; per-instance random secret; constant-time compare; verified callback TLS; rate limit keyed on real peer/user; fail-closed cache; no `clear=true` billing | ANY-02, FL-06, BLZ-06, #2-4/8/9, #4-7, #5-4 tests |
| Firewall | Dedicated `inet h2mp` table only; unrelated NAT/Docker rules preserved IPv4/IPv6; atomic rollback; no resolver overwrite; no shell strings | FLM-04, EVO-02, NDG-07, GEO-06, ZP-08, ANY-11, #4-7 tests |
| Backups | Encrypted with operator recovery key; cannot decrypt without key; tamper/signature verified; transactional restore with pre-restore backup; no plaintext DB dump | BLZ-08, FL-07, FL-14, #2-12, #4-2 tests |
| Supply chain | Signed manifest/artifacts verified; tampered/unsigned artifacts rejected; no closed-source or unpinned downloads; SBOM/dependency scan | HIH-01, FLM-02, FLM-08, MSH-03, EVO-03/04, BLZ-09, ANY-09/12, ZP-05, SOD-01, NDG-03, GEO-05 tests |
| Exclusions | No reseller/payment/Telegram bot; no WireGuard/3proxy/slowudp; no multi-protocol plugins in baseline; no arbitrary job/command runner | ANY-05/06/07/08, EVO-04, T10 inventory tests |
| Audit | Append-only DB permissions, hash-chain verification job, ≥365 d retention, no secrets in audit | Audit tests in G-07; retention tests |

## 3. Feature-level acceptance criteria (all 50)

Legend: Prio from `feature-priorities.md`; Milestones from `implementation-roadmap.md`.

### 3.1 CORE

| ID | Prio | Milestone | Acceptance criteria (what must be true) | Verification |
|---|---|---|---|---|
| CORE-01 | P0 | M3 | Official core binary verified and installed; one hardened unit per instance under `hysteria` user; QUIC listener serves tunnel traffic; core survives CP/agent stop; version recorded | VM: install, start, connect official client, stop CP/agent → traffic continues |
| CORE-02 | P0 | M3 | Typed config model covers all managed options; serializer validates unknown keys per policy; secrets write-only/encrypted; config round-trips to valid core config for supported versions; apply never writes invalid config | Config fixtures per core version; invalid/unknown input tests; canary redaction |
| CORE-03 | P0 | M5 | Generated client configs parse in real Hysteria clients and Clash/Mihomo/sing-box fixtures; no `insecure=1`; server/ports/obfs/hopping/cert match profile | CI fixtures with real parsers (test-only); E2E client connect |
| CORE-04 | P1 | M7 | QUIC tuning fields (`initStreamReceiveWindow`, `maxStreamReceiveWindow`, idle timeout, keepalive, etc.) validated, range-checked, applied and exposed in client template where relevant | Validation/range tests; apply/diff tests; generated config assertions |
| CORE-05 | P1 | M7 | Congestion control (Brutal/custom up/down, BBR, Reno) selectable; bandwidth values validated; `ignoreClientBandwidth` off by default, explicit opt-in recorded | Config tests; off-by-default assertions; audit for opt-in |
| CORE-06 | P1 | M7 | Salamander and Gecko (when core supports) obfs selectable; password generated CSPRNG or operator-set (strength checked), write-only, rotatable with operation and profile refresh | Secret generation/rotation tests; version capability gate; client template assertions |
| CORE-07 | P1 | M7 | Port hopping server range + firewall redirect generated through helper engine (`inet h2mp` table), client hopping configs validated; no global flush; range overlap rejected | VM nftables diff tests (v4/v6); overlap tests; client parser validation |
| CORE-08 | P2 | M12 | Realm config validated against core schema; third-party realm addresses allowlisted/SSRF-checked; client fields generated; failure modes documented | Schema tests; SSRF classifier tests; E2E with test realm (if available) |
| CORE-09 | P3 | M12 | Optional Mimic only with externally verified binary manifest + explicit operator opt-in, licence/security review; baseline has zero Mimic dependency | Release inventory check; opt-in audit; supply-chain review |
| CORE-10 | P1 | M7 | Masquerade modes (string/file/proxy as supported) configurable; file path confined/helper-managed; proxy mode passes SSRF allowlist; status/headers validated against CRLF injection; safe default | Validation tests; SSRF tests; header injection tests; diff/apply VM test |
| CORE-11 | P0 | M3/M7 | `sniGuard` exposed with `strict` default where supported; self-signed certs always SAN + pin; `insecure` rejected for managed instances; mTLS/clientCA optional supported; TLS errors actionable | Config validation tests; cert tests; TLS scan; `insecure=true` rejection test |
| CORE-12 | P1 | M7 | ACME HTTP-01/DNS-01 issue/renew via platform cert service; DNS credentials encrypted and never in core config; renewal job/alerting; failed renewal keeps old cert; challenge validation tested against staging | ACME staging tests (mock/provider); canary DNS token scan; failure tests |
| CORE-13 | P3 | M12 | ECH key generation/config only for supported core versions; keys 0600; client ECH config rendered only when profile enabled; capability gate | Version gate tests; key mode tests; config fixture |
| CORE-14 | P2 | M12 | Speed test disabled by default; when enabled requires explicit permission, has timeout/size bounds and audit; client-side test uses core mechanisms | Config default tests; timeout/bounds test; permission test |
| CORE-15 | P0 | M5 | Share URI and QR generated from same profile renderer as subscriptions; contains no `insecure`; QR decodes to identical URI; CLI/UI/subscription outputs match | Renderer snapshot tests; QR decode test; parity test |
| CORE-16 | P0 | M3 | Self-signed cert generation uses ECDSA (or core-supported) with all configured SANs, bounded validity, key 0600, cert 0640, pin computed and shown; rejected invalid names | Cert inspection tests; permission tests; invalid SAN tests |
| CORE-17 | P1 | M8 | Update check optional (outbound disabled by default); update apply is signed-manifest verified, staged, health-checked, auto-rollback on failure, anti-downgrade; core binaries only from trusted manifest | Tamper/signature tests; rollback test; outbound network test; downgrade test |

### 3.2 AUTH

| ID | Prio | Milestone | Acceptance criteria | Verification |
|---|---|---|---|---|
| AUTH-01 | P0 | M4 | HTTP callback mode is default for managed instances; static `password`/`userpass` available with explicit "limited: no per-user control" warning; `command` rejected by schema/API/UI | Schema tests reject command; warning present in UI/API; config fixtures |
| AUTH-02 | P0 | M4 | Core callback reaches local authd; decisions check user status, expiry, quota, credential version, policy; correct/wrong password constant-time; unknown/disabled/over-quota denied; cache signed, TTL-limited, fail-closed after expiry; audit decisions (no secrets) | Auth matrix tests (including FL-06 legacy-branch cases); timing/constant-time tests; cache expiry/tamper tests; audit scan |
| AUTH-03 | P0 | M4 | Client users CRUD; unique username per tenant; status lifecycle; credentials generated CSPRNG and shown once/rotatable; soft delete + retention; cannot create admin from user; audit; pagination/filtering | API/service tests; uniqueness/race tests; secret display-once test; audit tests |
| AUTH-04 | P0 | M4 | Expiry enforced at auth; quota (daily/weekly/monthly/total) evaluated against deduped usage with reset anchor; actions disable/block_auth/notify; over-quota users denied and optionally kicked; resets audited; timezone/anniversary boundaries correct | Boundary/time-travel tests; concurrent auth+usage tests; quota action tests; kick-within-poll test |
| AUTH-05 | P2 | M4 partial / M12 | P1 subset: online/IP concurrency limits enforced at auth/kick using real peer identity, spoofed body `addr` does not bypass. P2: HWID binding documented as privacy-sensitive, off by default, hashed identifiers only | Concurrency tests; spoofed-addr tests; HWID privacy/security review |
| AUTH-06 | P0 | M4 | Usage from cumulative `/traffic` polling without `clear=true` (default 5 s, min 1 s configurable); resets detected; deltas buffered in Agent WAL with unique event/sequence IDs; CP transactional dedupe and rollups; offline buffer bounded with gap markers; no double charge after retries/reconnect; loopback stats only with per-instance secret | Counter reset/restart tests; duplicate event/batch tests; offline buffer fill/gap tests; loopback/external port scan; canary secrets |
| AUTH-07 | P0 | M4 | Online session listing; kick per session/user via core `/kick`; disabled/deleted/over-quota user kicked within configured poll bound; kick idempotent/audited; no `/dump/streams` exposure; stats secret never sent to clients | VM kick E2E; timing bound test; idempotency test; port/scan test |

### 3.3 PANEL

| ID | Prio | Milestone | Acceptance criteria | Verification |
|---|---|---|---|---|
| PANEL-01 | P1 | M9 | Multiple servers manageable in Mode B; add-server wizard produces one-time enrollment token; nodes enroll outbound-only; multi-instance per server with unique ports/units; decommission revokes credentials | E2E enrollment from NATed VM; port conflict tests; decommission tests; tenant isolation tests |
| PANEL-02 | P1 | M9 | Agent authenticates via mTLS per-agent cert; heartbeat/poll/result/usage per `agent-protocol.md`; signed/typed assignments; replay/timestamp rejection; offline buffering and reconciliation; no inbound agent port; agent crash does not stop core | Protocol integration + negative/security tests; offline/reconnect tests; kill tests; port scan |
| PANEL-03 | P0 | M1/M6 | Secure admin login (Argon2id, lockout/rate limit), opaque DB session cookie with CSRF/Origin, logout/revoke, idle/absolute timeout, `__Host-` cookie where feasible, TOTP optional; no default credentials; bootstrap secret one-time TTY only | Auth/session/CSRF/rate-limit tests; cookie flag scan; fresh-install test |
| PANEL-04 | P1 (P0 subset RBAC) | M1/M6/M9 | P0: at least Owner/Operator/Viewer-level separation enforced in service layer. P1: full permission catalogue, custom roles, TOTP 2FA with replay protection, scoped hashed API keys (shown once, rotate/revoke, expiry), step-up re-auth for sensitive actions, last-owner protection | RBAC matrix; role tests; API key lifecycle tests; TOTP tests; step-up tests; cross-tenant 404 |
| PANEL-05 | P0 | M6 | Embedded SPA covers all P0 workflows without manual file edits: dashboard, instances/config editor with validation/diff, users, subscriptions/QR, certs, backups, operations, audit, settings; accessible forms; loading/empty/error states; no tokens in localStorage; CSP compliant; no XSS via config/logs | Playwright E2E flows; accessibility checks; CSP/XSS canary; storage scan |
| PANEL-06 | P0 | M5 | Subscription tokens CSPRNG ≥256-bit, hashed at rest, distinct from proxy credentials, rotatable; formats URI/Clash/Mihomo/sing-box valid; disabled/expired users receive no config; headers safe (`no-store`, `no-referrer`, ETag/304, CRLF sanitized); rate limited; revoke invalidates immediately | Format fixture tests; disabled/expired/rotation tests; header injection tests; rate-limit tests; parser CI |
| PANEL-07 | P2 | M12 | Portal token scoped to one user, separate from `/api/v1` and `/sub`; self-service usage/status/subscription rotate; no admin data; rate limited; disabled user loses access | Portal authz tests; token separation tests; rate-limit tests |
| PANEL-08 | P3 | — (excluded) | Baseline release contains no plugin runtime/multi-protocol feature flags; any future plugin requires separate licence/security/architecture approval and cannot inherit root helper access | Release inventory/static scan; architecture review gate |
| PANEL-09 | P0 | M1 | Versioned checksummed migrations for SQLite and PostgreSQL; fresh install and every upgrade path tested; failed migration leaves recoverable state; repositories enforce tenant scoping; soft-delete + retention jobs | Dual-dialect migration tests; failure/restore tests; tenant scoping tests |
| PANEL-10 | P0 | M7 | Admin panel HTTPS-only on non-loopback (TLS 1.2+, HSTS after validation); HTTP redirects to HTTPS; no Basic auth; ACME or uploaded trusted cert; loopback bootstrap only explicit and local; HSTS/TLS scan clean | TLS scan; HTTP redirect test; Basic-auth rejection test; fresh-install default bind test |
| PANEL-11 | P1 | M8/M10 | Encrypted backup (AES-256-GCM, recovery key not stored with archive) with signed manifest; verify without key via checksum; restore requires recovery key + permission + step-up; staged plan/pre-restore backup/transactional apply/rollback on failure; retention deletion verified; remote backup over agent channel | Tamper/wrong-key tests; restore clean-host drill; pre-restore backup check; traversal/zip-bomb tests; canary secret scan |
| PANEL-12 | P1 | M8/M10 | Signed update manifest/artifact verification; anti-downgrade; staged apply + health check + auto-rollback; DB migration backup; Mode B waves with canary/health gates and abort; UI shows versions and rollback result | Tamper tests; failed-health rollback test; wave halt test; migration rollback test |
| PANEL-13 | P3 | M12 | Optional Telegram notifications only (not auth): bot token encrypted, SSRF/allowlist, opt-in, rate-limit/backoff; no admin login/2FA via Telegram; baseline has no bot service | Secret scan; no-auth-path test; delivery mock tests; release inventory |
| PANEL-14 | P2 (P1 minimal channel) | M8 minimal / M12 full | P1: at least in-app alerts + one delivery channel with SSRF-protected webhook or email; P2: channel catalogue/templates/routing/retries/silencing; secrets encrypted; test-send redacted; signed webhooks optional HMAC | Delivery/retry tests; SSRF tests (private IP/DNS rebinding/redirects); secret redaction |
| PANEL-15 | P1 | M8 | Built-in durable jobs (expiry sweep, quota sweep, cert renew, backup, health check, retention, alert eval) seeded and idempotent; generic job create/run restricted to validated kinds; leases/next_run persist across restart; job runs audited; no arbitrary code execution | Restart/lease tests; duplicate-run prevention; cron validation; audit tests; static check no arbitrary command job |
| PANEL-16 | P1 (REST/OpenAPI) | M6/M8 | REST `/api/v1` + OpenAPI 3.1 complete for P0/P1 features with contract tests; API keys/scopes/rate limits; P3 sub-capabilities (MCP, declarative apply, GitOps) gated and reviewed before addition | OpenAPI contract tests; authz tests; feature flag/inventory check for P3 items |
| PANEL-17 | P2 | M12 | English baseline; i18n framework from start; additional locales/RTL only after MCPR; no hard-coded strings in SPA; translated error titles while stable error codes remain canonical; validation of locale files | i18n string extraction check; locale load test; RTL smoke test (when added) |
| PANEL-18 | P3 | M12 | Optional import from legacy panels only via read-only, validated mapping; never imports weak hashes/plaintext credentials/default secrets; forces credential reset; dry-run report; no source-code copying | Import dry-run tests on sanitized fixtures; secret-reset verification; licence/provenance review |

### 3.4 OPS

| ID | Prio | Milestone | Acceptance criteria | Verification |
|---|---|---|---|---|
| OPS-01 | P0 | M2 | Installer verifies signed manifest/checksums; creates service users/dirs with correct modes (0700/0600/0640); installs hardened units; idempotent re-run; uninstall removes only H2MP assets; no remote script execution; no `chmod 777`/`/root` chmod; bootstrap one-time admin secret TTY-only; Mode B agent installer accepts one-time token + pinned CA | VM fresh/upgrade/uninstall across supported distros; tampered artifact tests; mode/ownership stat checks; repeated install test; secret output check |
| OPS-02 | P0 | M2/M3 | systemd units for server/agent/authd/helper/core; restart policies; core `Wants=` not hard-requiring CP; hardening directives applied; agent/cp crash does not stop core or authd; logs via journald; helper manages allowlisted units only | Kill/stop/crash tests; reboot persistence; systemd-analyze security review; helper unit-name negative tests |
| OPS-03 | P1 | M7 | Firewall intents compiled to `inet h2mp` nftables; snapshot/plan/apply/verify/rollback; unrelated rules preserved IPv4/IPv6; port allocations tracked/validated; resolver untouched; uninstall removes only H2MP table | VM nftables diff tests with Docker-like chains; helper global-flush rejection; port overlap tests; resolver test |
| OPS-04 | P1 | M8 | Metrics sampled/aggregated with retention/downsampling; alert rules with dedupe/silence/ack; redacted diagnostic bundle; structured logs; audit separate from logs; dashboard/query API; optional external metrics endpoint | Alert evaluation/dedupe tests; retention job tests; canary redaction scan of logs/audit/diagnostics; diagnostics bounded test |
| OPS-05 | P2 | M12 | Optional CP/lab container images non-root/read-only where possible, no Docker socket mounted into CP/agent, healthchecks; never required for baseline or host agents; docs mark experimental status | Image scan; container run smoke; socket-absence check; docs review |
| OPS-06 | P0 | M0 + continuous | CI runs lint/unit/race/fuzz/SAST/dependency/secret scans; migrations dual-dialect; API contract, VM integration, frontend e2e; signed reproducible builds + SBOM; release keys offline/HSM and ceremony documented; failures block merge/release | CI pipeline inspection; deliberately failing tests blocked; SBOM/signature verification; key ceremony tabletop |
| OPS-07 | P0 | M2 & continuous | Security posture check reports weak config (insecure flags, loose file modes, non-loopback stats/authd, missing TLS, default creds, firewall drift); remediation guidance; no `chmod 777`; dedicated 0700 dirs; system user shells disabled; least privilege verified | Posture check unit/integration tests; deliberately misconfigured VM detected; static scan for forbidden permissions |
| OPS-08 | P1 | M5 | Share/config generators in installer/CLI use the same validated renderer as subscriptions; outputs match exactly for same profile; include pin/valid CA, never `insecure`; validated in CI against real clients | Snapshot/parity tests; client parser CI; no-insecure assertion |

## 4. Release gates

| Gate | Required features | Required tests/evidence | Exit condition |
|---|---|---|---|
| Foundation (M0–M1) | — | CI skeleton, signed manifest placeholder, migrations dual-dialect, auth/session/RBAC/audit/API convention tests | CI gates active; threat model/ADRs approved; no Phase 2 code copied |
| Mode A / P0 production gate (M8) | All P0 (21) + P1 pieces needed for standalone operation per roadmap | All §2 criteria applicable to standalone; full Mode A E2E (install → instance → users/accounting → subscriptions → backups → update → restore); VM tests; security scans; browser tests | All P0 criteria pass; no open Critical/High design gaps in standalone scope |
| **MCPR gate (M11)** | All P0 + P1 = 38 features; all excluded items absent | All §1, §2, §3 criteria for P0/P1 features across Mode A and Mode B; full `security-remediation-plan.md` verification matrix; chaos/offline/skew/disk-full; upgrade matrix; pen-test with no unaccepted Critical/High; licence/SBOM audit; signed release ceremony | Signed acceptance record; open questions either resolved or explicitly accepted with owner and risk note |
| Post-MCPR feature gate | Per-feature P2/P3 approval | Feature PRD acceptance criteria + security/licence/privacy review (SSRF, privacy for HWID/portal, supply chain for Mimic/plugins) | Per-feature sign-off; no regression to MCPR gates |

## 5. Traceability summary

- Feature → priority/MCPR: `feature-priorities.md` §3.
- Feature → milestone: `implementation-roadmap.md` coverage table (all 50 IDs mapped; P2/P3 in M12/excluded).
- Finding → control → test: `security-remediation-plan.md` §§1–5.
- Control → security architecture: `security-architecture.md` §§2–14.
- API/conventions → tests: `api-specification.md` §10; Agent tests: `agent-protocol.md` §13.
- All criteria above are **unverified requirements** as of Phase 3 completion.
