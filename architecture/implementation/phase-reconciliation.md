# Phase 5 — WP1: Review and Reconciliation of Previous Phases

- **Status:** COMPLETE (2026-12-19). Planning reconciliation only; no production code or architecture rewrite.
- **Scope:** cross-check actual Phase 1–4 documents under `architecture/`, `architecture/validation/`, `research/`, `analysis/`, `security-audit/`, `comparison/`, and executed PoC evidence under `validation-poc/`.
- **Authority:** Phase 3 is the approved architectural baseline; Phase 4 validation findings and recorded changes refine it. This document records inconsistencies and resolves how Phase 5 implementation planning treats them — it does **not** silently alter any ADR. Existing documents are preserved unchanged in Phase 5.
- **Phase 5 scope decision from the project owner:** H2MP is for **personal use only**. Public distribution, commercialization, trademark clearance and legal-opinion work are not current objectives and are **not implementation blockers**. Third-party dependency/licence information is still recorded for technical traceability.

## 1. Deliverable existence verification

Checked directly on disk (2026-12-19):

| Area | Verified state |
|---|---|
| `architecture/*.md` | 17 Phase 3 documents present and non-empty (`product-scope`, `feature-priorities`, `product-requirements`, `architecture-alternatives`, `recommended-architecture`, `system-components`, `deployment-modes`, `data-model`, `agent-protocol`, `api-specification`, `security-architecture`, `security-remediation-plan`, `technology-evaluation`, `technology-decisions`, `implementation-roadmap`, `acceptance-criteria`, `open-questions`) |
| `architecture/validation/*.md` | 10 Phase 4 documents present and non-empty: `core-validation`, `agent-poc`, `helper-poc`, `accounting-validation`, `offline-policy`, `database-validation`, `backup-recovery`, `security-review`, `adr-validation-matrix`, `implementation-readiness` |
| `research/` Phase 4 | `phase4-progress.md`, `phase4-consolidated-report.md` present; `progress.md` updated with Phase 4 log/outcome |
| `validation-poc/` | WP1–WP8 PoC scripts in `wp1_license`, `wp2_core`, `wp3_agent`, `wp4_helper`, `wp5_accounting`, `wp6_offline`, `wp7_database`, `wp8_backup`; 13 result/log files in `validation-poc/results/` (`wp1_binary_licenses.json`, WP2 JSON+log, WP3 JSON+log, WP4 JSON+log, WP5 JSON, WP6 JSON, WP7 SQLite JSON, WP7 PostgreSQL JSON+log, WP8 JSON) |
| Phase 1–3 outputs | `security-audit/initial-findings.md`, `security-audit/repos/`, `analysis/` reports, `comparison/feature-matrix.md`, `analysis/dependency-analysis.md` present; 18 cloned repos under `repositories/` (official core pin `9e099131c474a699d2c310bab676d0d717c497f0`, clean) |
| `implementation/` | Empty; no production code exists; Phase 5 does not create code |

No required Phase 1–4 deliverable is missing. PoC evidence files exist; their contents are treated as authoritative for Phase 4 claims (not merely the summary reports).

## 2. Phase 3 vs Phase 4 inconsistencies and how implementation treats them

| # | Inconsistency / stale assumption | Where it appears | Phase 4 evidence | Implementation reconciliation (milestone / gate) |
|---|---|---|---|---|
| R-01 | **`hysteria check` assumed for pre-apply config validation** | `agent-protocol.md` §6/§12, `deployment-modes.md` §1.4, `security-architecture.md` §10, `product-requirements.md` CORE-02/04, `implementation-roadmap.md` M3 were updated in Phase 4; **`recommended-architecture.md` §4.1 step 4 still says "runs the core binary's config check"**; `open-questions.md` OQ-06 partially resolved | WP2: pinned core `v2.14.1` has no `check` command; config invalid exits rc=1 at `hysteria server -c` startup before binding | Freeze the pre-apply validation mechanism before M5 config apply (**G-B01**): interim baseline = platform schema validation + staged startup health gate + automatic rollback; never start unvalidated candidate on live ports. Record final mechanism in M5 design note and fix stale doc reference then |
| R-02 | **`h2mp-authd` shown inside Agent process vs separate unit** | `recommended-architecture.md` §2 diagram/§4.2 and `system-components.md` §1/§8 place "local auth adapter" in Agent; `deployment-modes.md` §4 and ADR-008 define separate unprivileged unit per node; `implementation-roadmap.md` M2/M4 already says authd unit | WP6 validated offline decision engine separately; WP2 validated callback shape; WP9 notes core↔authd E2E unbuilt | Implementation treats **`h2mp-authd` as a separate unprivileged process/unit** (per ADR-008 and `deployment-modes.md` §4), sharing Go domain/cache packages with Agent; M4/M6 build it as a separate `cmd/h2mp-authd` binary. Update conceptual diagram in implementation docs rather than rewriting approved architecture now |
| R-03 | **Core `/kick` is one-shot stream termination, not a ban; per-session kick granularity unsupported/unverified** | `acceptance-criteria.md` AUTH-07 says "kick per session/user via core `/kick`"; `api-specification.md` has `POST /instances/{id}/sessions/{session_id}/kick`; architecture text says over-quota triggers `kick + disable` | WP2: `/kick` accepts auth IDs, drops active streams on next traffic log, is consumed from `KickMap`; `/online` stays until QUIC disconnect; new connection still succeeds; `/dump/streams` exists but active-stream/session-ID mapping not validated | **G-C10** before M7 integration: durable disable/revoke is enforced by auth denial; `/kick` is auxiliary active-stream termination. Define `session_id` semantics honestly (auth ID/all streams vs connection-level mapping from `/dump/streams`); if per-session granularity is impossible with core, M7 API exposes user/auth-ID kick and documents limitation; never treat kick as ban |
| R-04 | **Stats `/traffic` and `/online` are in-memory and reset on core restart; `clear=true` is destructive; auth callback fires per QUIC connection** | `data-model.md`/acceptance assume cumulative polling without clear (consistent); recommended-architecture flow does not state restart reset/per-connection detail | WP2: restart resets `/traffic` and `/online` to `{}`; clear empties map; auth callback once per QUIC connection; no user-id/version field, only `{addr, auth, tx}` | Already recorded in Phase 4 `security-architecture.md` §14; M7 implements reset detection conservatively and polls without `clear=true`; M6 authd resolves identity from `auth`, uses core-observed `addr`, rate-limits per connection+user (**G-C10, G-B01**). No core-counter billing |
| R-05 | **Stats secret compare is core's non-constant-time `!=`; architecture says "Agent compares constant-time"** | `security-architecture.md` §14, `security-remediation-plan.md` #1/T11 rows, acceptance criterion "constant-time compare" | WP2 source `extras/trafficlogger/http.go:103`: `s.Secret != "" && Header != s.Secret`; missing secret 401; empty secret disables check. Platform cannot change core binary | Reconcile: platform-side tokens use constant-time compare; core stats comparison remains **accepted residual risk** (`G-E02`) mitigated by loopback-only bind, non-empty high-entropy per-instance secret, no public exposure, no `/dump/streams` proxy. Acceptance test verifies loopback/secret absence, not core timing |
| R-06 | **Update check default** | Phase 3 architecture says core update check disabled by default; Phase 4 `security-architecture.md` says disabled by default | WP2 source: `root.go` default `disableUpdateCheck=false` → update check **enabled** unless flag/env set; WP2 help showed `(default true)` only because harness exported `HYSTERIA_DISABLE_UPDATE_CHECK=1` | Managed unit/config templates MUST pass `--disable-update-check` and set env `HYSTERIA_DISABLE_UPDATE_CHECK=1`; posture check/test asserts effective disable (**G-B02**); no reliance on upstream default |
| R-07 | **Client TLS `pinSHA256` vs "never emit insecure=1"** | `acceptance-criteria.md` CORE-03/15, `security-architecture.md` §7/§14, `security-remediation-plan.md` #2-9; architecture requires no `insecure=1` for managed profiles | WP2: pin-only test succeeded with `insecure: true` + correct pin and failed with wrong pin; pin is `VerifyPeerCertificate`, so pin-only without trusted CA requires `insecure: true`; trusted CA + `insecure: false` is preferred but pin+CA+insecure:false was not separately tested | **G-B03** before client renderer/self-signed cert work: default profiles use trusted CA (self-signed CA or pin? if pin-only, owner opt-in) with `insecure: false`; never silently emit `insecure=1`. If pin-only is chosen, record explicit security acceptance; test both CA and pin modes on official core |
| R-08 | **Replay/request-integrity contract differs between Phase 3 spec and WP3 PoC** | `agent-protocol.md` §2.3 uses `X-H2MP-Agent-Id`, `X-H2MP-Request-Id`, `X-H2MP-Timestamp`, optional detached signature, skew ±5 min; WP3 PoC used ECDSA P-256 signature over `METHOD\nPATH\nTIMESTAMP\nNONCE\nbody_sha256`, 60 s skew, nonce replay cache, `/v1/agent/*` path | WP3: signed requests + nonce replay + timestamp + tamper detection passed; path prefix was PoC-illustrative (`/v1/agent/*`) while canonical contract is `/agent/v1/*` | **G-B10** before freezing Agent protocol DTOs: adopt canonical `/agent/v1/*`; make request signature (timestamp + nonce/request ID + body hash) mandatory for agent calls or document equivalent; decide skew (5 min vs tighter); persist bounded nonce/request-ID replay store. This is an implementation clarification, not an ADR change. Record in M4/M12 protocol spec before coding |
| R-09 | **Cert rotation overlap vs immediate rejection** | `agent-protocol.md` §2.2 / `deployment-modes.md` §2.3 allow old-cert overlap ≤24 h and revocation cache ≤30 s; `technology-decisions.md` OQ-24 suggests 14-day certs/rotate 50%; WP3 PoC rejected old cert immediately on new and keep-alive connections and revoked in-flight poll in 0.465 s | WP3 matrix passed for per-request fingerprint check; overlap/cache not implemented | **G-B11** before M12 PKI: choose overlap policy (recommend immediate rejection default, optional overlap only if operationally required) and revocation check policy (per-request or ≤30 s cache); test both old/new cert and in-flight poll behavior per chosen policy |
| R-10 | **Audit append-only and hash chain optional vs mandatory ambiguity** | ADR-015/ADR-010 say audit hash-chained; `data-model.md` AuditEvent says hash chain optional per tenant; `security-architecture.md` §9 says "optionally hash-chained"; SQLite has no DB roles to deny UPDATE/DELETE | No Phase 4 execution of audit table; SQLite single-writer constraints (WP7) | **G-B05** before M2 audit implementation: make per-tenant hash chain mandatory in baseline for both engines; enforce append-only in PostgreSQL via privileges + triggers and in SQLite via triggers + app discipline + hash-chain verification job; document SQLite role limitation; add tamper-detection tests. Not an ADR change — resolves ambiguity in favor of ADR-015 |
| R-11 | **Offline cache credential material unresolved** | `security-architecture.md` §14 says cache may store keyed lookup hash or encrypted credential, "never raw passwords if possible"; `data-model.md` UserCredential has `secret_ciphertext` + `lookup_hash`; WP6 PoC abstracted credential verification | WP6 validated policy/quota/clock decisions, not credential hash algorithm or timing; WP2 callback sends plaintext `auth` to authd over loopback | **G-B06** before M6 authd: define offline verifier material (prefer Argon2id hash or keyed HMAC with carefully managed node pepper), cache file encryption/signature and key custody; test no raw password in snapshot, verification works offline, timing review |
| R-12 | **Loopback HTTPS private-CA trust for core auth callback unresolved** | ADR-008 and deployment-modes prefer loopback HTTPS with private CA; OQ-08 open; `security-architecture.md` allows HTTP loopback fallback only with explicit risk acceptance | WP2 confirmed core `auth.http` supports `https`/`insecure`; HTTP loopback callback tested; private CA with `insecure:false` not executed | **G-B07/G-C05** before M6 integration: validate private CA bundle trust with core on target Linux distros or record explicit accepted fallback; never set `insecure:true` on non-loopback/public links |
| R-13 | **Recommended-architecture "config check via helper/runner" and "Agent-hosted auth adapter"/`kick+disable` wording** | `recommended-architecture.md` §4.1 step 4, §2/§4.2; `system-components.md` §8 | Same as R-01/R-02/R-03 | Tracked in implementation docs (`component-strategy.md`, `gate-matrix.md`); no silent edit to Phase 3 docs; update when M5/M6 design is confirmed |
| R-14 | **M0 licensing prerequisite vs personal-use scope** | `implementation-roadmap.md` M0 lists "final licensing decision for original code" as prerequisite; Phase 4 implementation-readiness made legal decisions a release condition | Owner decision for Phase 5: personal use only; public distribution/trademark/legal clearance not objectives | Reconciled in Phase 5 milestone plan: **no legal/trademark pre-implementation blocker**. Record dependency/licence inventory/SBOM for traceability; no public distribution of official binary planned. If scope later changes to public distribution, re-open gates |
| R-15 | **Timeline/state of Phase 4 readme vs Phase 5 plan** | `architecture/validation/implementation-readiness.md` marked full implementation NOT STARTED and listed legal/trademark gates; Phase 5 is planning only | User explicitly defines personal-use scope and asks not to treat legal/trademark as blockers | Phase 5 readiness doc records Development Readiness READY (M0 only) and Release Readiness NOT READY; prior validation evidence preserved; Phase 5 gate matrix supersedes legal-release gates for personal use |

## 3. Phase 4 ADR changes and justifications

Phase 4 recorded statuses in `architecture/validation/adr-validation-matrix.md` (not silent):
- **Validated (7):** ADR-001 Go modular monolith; ADR-002 SQLite WAL + PostgreSQL; ADR-003 DB-backed operations engine; ADR-004 Agent mTLS HTTPS long-poll; ADR-007 typed root helper; ADR-012 envelope encryption; ADR-013 encrypted backup/restore.
- **Validated with modifications (1):** **ADR-009** official Hysteria 2 core only — modifications/clarifications: (a) no `hysteria check` command exists (startup validation only); (b) managed units must explicitly disable core update check (source default enabled); (c) official `app` binary bundles GPL-3.0 `sagernet/sing` + `sing-tun` via client TUN path and MPL-2.0 HashiCorp modules (core module has no GPL deps); for personal use this is recorded for traceability, not a distribution blocker; (d) `/kick` one-shot, not durable ban; (e) `/traffic`/`/online` in-memory reset on restart. Core choice itself retained.
- **Requires additional evidence / implementation gates (7):** ADR-005 Vue SPA; ADR-006 built-in auth/session/TOTP/API keys; ADR-008 separate `h2mp-authd`; ADR-010 observability; ADR-011 native systemd packaging; ADR-014 test/release engineering; ADR-015 audit/retention separation.
- **Rejected/Deferred:** none.
- **Architecture documents edited in Phase 4** (full table in `adr-validation-matrix.md` §4): `technology-decisions.md`, `agent-protocol.md`, `deployment-modes.md`, `security-architecture.md`, `product-requirements.md`, `implementation-roadmap.md`, `open-questions.md`. No ADR was silently rewritten.

## 4. Tested facts vs design decisions vs untested assumptions

### 4.1 Executed/tested facts (Phase 4 evidence, PoC scope only)

- Official core pin/build verified; no `check` command; startup validation errors; callback JSON `{addr,auth,tx}` with core-observed peer addr per QUIC connection; stats exact `Authorization` header, 401 when secret set/missing; `/traffic` cumulative in-memory and reset on restart; `clear=true` clears; `/online` in-memory; `/kick` one-shot consumed by next traffic log; `/dump/streams` endpoint exists; TLS wrong CA fails; `pinSHA256` enforced with `insecure:true`; cert files hot-reload per mtime; no SIGHUP; restart resets counters; `tls.clientCA` enforced; update-check source default enabled and `--disable-update-check`/env disable it; source endpoint `api.hy2.io` advisory only.
- Agent PoC (Python): one-time enrollment, mTLS separate CAs, no/rogue/wrong-CA rejection, identity CN, signed request replay/tamper/stale rejection, cross-agent isolation, long-poll timeout 1.054 s/wakeup 0.401 s, redelivery/dedupe/conflict, crash re-ack without re-execution, immediate old-cert rejection new+keep-alive, revocation 403 in 0.465 s.
- Helper PoC (Python, uid 1000): socket 0600/dir 0700, SO_PEERCRED policy mismatch rejection, typed RPC + dry-run argv plan, 25 negative validation cases, malformed/oversized frames, symlink target/dir rejection, no shell imports/calls, 8 concurrent pings, closed-set errors.
- Accounting PoC (SQLite 3.49.1 WAL/FULL): deltas 180/300, duplicate/conflict, reset 230/360, gap 250/380 no invented bytes, missing cursor 50/60, 8-thread duplicate 1 applied/7 duplicate, 8 concurrent writers, out-of-order WAL/replay 400/500, crash retention 77/88, backup consistency.
- Offline PoC (Python/Ed25519): snapshot tamper/key/instance/version rejection, TTL 900 s deadline fail-closed new-session/existing continues, clock skew/monotonic cap, quota reserve/actual/denial/exact/active reservation, conflict hold-local-max + reconcile, no snapshot deny, refresh v2.
- DB PoC: SQLite + portable PostgreSQL 16.2 subset schema migrations/checksums/newer rejection, constraints, atomic rollback, 20/20 task claims, lease reclaim, concurrent same-event dedupe, lock contention, SQLite online backup, PG REPEATABLE READ logical backup/restore (60 events, 170/170 sums), PG immediate-stop crash recovery.
- Backup PoC (Python/cryptography): AES-256-GCM archive 30,756 B + HMAC manifest 987 B, Argon2id KDF, no recovery key/plaintext canary in archive, clean/partial/failed-health rollback, tamper/truncation/rehash detection, path traversal reject, backup/master key rewrap; Windows `chmod` gave `0o666`.
- Licence scan: official binary 83 deps: MIT 42 + local MIT 2, Apache-2.0 12, BSD 21, ISC 1, MPL-2.0 3, GPL-3.0 2 (`sagernet/sing`, `sagernet/sing-tun`). H2MP name web-screen found company-name conflicts; no legal clearance claimed.

### 4.2 Architecture decisions (approved design, not runtime-tested as a product)

Alternative D hybrid modular monolith CP + Agent; Go codebase (`h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, `h2mp` CLI); SQLite WAL Mode A / PostgreSQL Mode B behind repositories; DB-backed operations engine, no broker/Redis; outbound mTLS HTTPS long-poll Agent + Unix socket in Mode A; Vue 3 + TypeScript + Vite embedded SPA; Argon2id + opaque sessions + TOTP + scoped hashed API keys; narrow typed root helper with SO_PEERCRED; separate `h2mp-authd`; official core only/no sing-box/multi-protocol; DB rollups/logs/audit; native systemd; envelope AES-256-GCM + Argon2id + keyed HMAC; encrypted backup/staged restore; signed release/CI; MCPR 38 features (P0 21 + P1 17).

### 4.3 Untested assumptions and Phase 4 gaps (must not be treated as validated)

| Assumption / gap | Why still untested | Where addressed in Phase 5 |
|---|---|---|
| Real root helper `systemctl` operations and nftables | WP4 ran uid 1000; WSL had no root/nft/iptables/systemd mutations | G-C01, G-C02, testing strategy VM matrix; M3/M10/M11 |
| Cross-UID `SO_PEERCRED` | PoC tested configured UID/GID mismatch only; no second OS user | G-C03; M3 |
| Root-owned files/dirs modes `0600/0640/0700` | Not exercised as root; Windows `chmod` gave `0o666` | G-C04; M3/M5/M11 |
| Core ↔ `h2mp-authd` loopback HTTPS with `insecure:false` | Only HTTP loopback callback tested; private CA trust on distro not executed | G-B07/G-C05; M6 |
| Go implementation of Agent protocol | WP3 was Python loopback single instance | G-C06; M4/M12 |
| Full database schema, all indices/RLS/partitioning/Go drivers | WP7 used representative subset and Python drivers | G-C08; M1/M2 |
| Linux backup/restore with POSIX modes and CP/node integration | WP8 Python on Windows; mode not enforced | G-C11/G-C04; M11/M12 |
| Installer, signed update pipeline, systemd hardening, distro matrix | Not implemented/tested; only Phase 4 design and partial PoC evidence | G-C13/G-D03; M3/M11/M13 |
| Per-session kick / online session mapping | `/dump/streams` active mapping and per-session semantics not tested | G-C10; M7 |
| Authd cache credential verifier, snapshot signing key custody | WP6 abstracted credential hashes/signature keys | G-B06; M6 |
| Audit append-only/hash-chain on SQLite/PostgreSQL | Not implemented/tested | G-B05/G-C09; M2 |
| Frontend CSP/CSRF/accessibility, CLI parity | No frontend/CLI code exists | ADR-005 gate; M9/M8/M13 |
| Observability/metrics retention/volume, notifications | No implementation | ADR-010/015 gates; M11/M13 |
| PostgreSQL production packaging/TLS/role, scale/performance | Portable PG 16.2 trust auth on loopback only | G-D02/G-D05; M12/M13 |
| Core ACL default, sniGuard default, command auth DoS, speedTest | Not executed or excluded by design | T11 table; M5/M10 config gates |
| Third-party npm/Vue dependency licences/SBOM | Not selected yet | G-D04; M9/M13 (traceability only, not legal blocker) |

## 5. Unresolved assumptions / open questions carried into implementation

From `open-questions.md` plus Phase 4 updates, unresolved or partially resolved items relevant now:
- **OQ-01 / OQ-31:** licence/trademark/optional external components — **de-scoped as personal-use traceability only**; no public distribution/trademark gate. Record dependency/licence inventory and SBOM for traceability.
- **OQ-02:** supported Linux/distro/systemd/arch matrix — affects M3/M11/M13; default Debian 12+/Ubuntu 22.04+/one RHEL-family 9, amd64+arm64 (must be confirmed before VM matrix).
- **OQ-02:** target distro/systemd/arch matrix — G-B17/G-D03 before M3/M11/M13.
- **OQ-06:** safe pre-apply validation mechanism — G-B01 before M5.
- **OQ-07:** offline TTL/quota/overrun risk acceptance — G-B09 before M6/M7.
- **OQ-08:** loopback HTTPS private-CA trust — G-B07/G-C05 before M6.
- **OQ-10:** multi-version core compatibility — only v2.14.1 tested; pin version, re-test upgrades; M5/M11/M13.
- **OQ-12:** subscription format set/client fixtures — G-B23 before M8.
- **OQ-13:** authd cardinality (one per node serving instances vs per-instance) — G-B08 before M6.
- **OQ-14:** master-key custody/escrow — G-B14 before M2 secret store/M11.
- **OQ-15:** backup recovery-key model/Argon2id params — G-B15 before M11.
- **OQ-16 / OQ-28:** metrics scale/performance targets — G-D05 before centralized release.
- **OQ-17:** CP HA — single active CP + backups/standby runbook baseline; accepted risk G-E10.
- **OQ-19:** ACME DNS provider set/credential placement — G-B16 before M10.
- **OQ-20:** minimal notification channel — G-B21 before M11.
- **OQ-21:** trusted proxy config default — G-B18 before M2 middleware.
- **OQ-22:** SSH posture warning only — optional, no product SSH.
- **OQ-23:** long-poll limits/fallback — G-B12 before M12.
- **OQ-24:** cert lifetime/rotation overlap/revocation cache — G-B11 before M12.
- **OQ-25:** agent key storage file 0600/TPM optional — G-B11 before M12.
- **OQ-26:** packaging format/signed bundle — G-B17 before M3/M11.
- **OQ-29:** update distribution/offline bundle — G-B22 before M11.
- **OQ-30:** retention defaults — G-B19 before M2/M11.

## 6. Reconciliation outcome

- Phase 1–4 evidence is intact and consistent at the architecture-decision level; no ADR rejected.
- Material inconsistencies are documentation staleness and unresolved implementation choices, not reasons to redesign the architecture. Each is mapped to a concrete gate in `gate-matrix.md` and a milestone in `milestone-plan.md`.
- **No Category A pre-implementation blocker exists under the personal-use scope.** Development can start with M0 (foundation only). All privileged, integration, release and security gates remain as designed and must not be skipped.
