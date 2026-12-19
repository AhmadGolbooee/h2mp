# Phase 4 — Implementation Readiness Decision (WP10 + WP1)

- **Decision (2026-12-19): READY WITH CONDITIONS.**
- **Full implementation is NOT STARTED.** Phase 4 ends here; no production code, deployment, migration, or dependency installation for the product has begun. Implementation may start only after explicit user approval.
- **Scope of this decision:** architecture readiness to begin controlled implementation (starting with M1/M2/M3 prerequisites), not release approval and not legal clearance.
- **Baseline:** accepted Phase 3 architecture (`architecture/*.md`) as amended by the evidence-backed Phase 4 change log in `adr-validation-matrix.md` §4.
- **Evidence:** 10 validation documents under `architecture/validation/`, executed PoC results under `validation-poc/results/` (WP1–WP8), `research/phase4-progress.md`, `research/phase4-consolidated-report.md`.
- **Guide:** `architecture/implementation-roadmap.md`, `architecture/acceptance-criteria.md`, `architecture/security-remediation-plan.md`.

## 1. Why READY WITH CONDITIONS (not READY, not NOT READY)

**Ready to start implementation because:**
- All highest-risk architecture choices were exercised in isolated PoCs without contradiction: official core behavior (WP2), Agent mTLS/long-poll/dedupe/revocation (WP3), helper typed RPC/path confinement/no-shell boundary (WP4), accounting dedupe/reset/gap/WAL (WP5), offline fail-closed/quota/reconciliation (WP6), SQLite + PostgreSQL invariants/concurrency/backup recovery (WP7), encrypted backup/restore/rotation (WP8).
- No ADR was rejected or deferred; official core pin is exact and reproducible (`9e099131c474a699d2c310bab676d0d717c497f0`, tags `app/v2.14.1` etc.); no core behavior contradicted the hybrid modular monolith + Agent architecture.
- The Critical/High Phase 2 findings have concrete mitigations; the executed PoCs validated several controls and exposed no new Critical issue.

**Conditions remain because:**
- No production component exists yet; many controls are design-only or partially validated (admin auth/RBAC/CSRF/TOTP/API keys, installer/supply chain, observability/audit, frontend, real root helper/systemd/nftables, full schema, production DB packaging).
- Some environment limits prevented full validation (no root/systemd/nft in WSL; portable PostgreSQL only; Windows does not enforce POSIX modes; Linux-only single-host loopback).
- Legal/identity decisions are open (original licence, name/trademark, GPL/MPL obligations for distributing the official binary).
- A few concrete conditions must be designed/tested before the related milestone is accepted (below). None requires reopening the overall architecture before implementation starts.

**Therefore:** implementation may begin under the conditions below; each milestone gate must be satisfied before acceptance. This is **not** a release or production-readiness approval.

## 2. WP1 — Licensing, identity and third-party obligations

**No legal clearance is claimed.** This section is an evidence-based engineering risk summary; legal counsel must make final decisions.

### 2.1 Original H2MP code licence and contribution model

- No licence file has been added to the workspace; `implementation/` is unused.
- **Recommendation (pending decision, OQ-01):** release original H2MP code under **Apache-2.0** (OSI-approved, explicit patent grant, trademark clause, compatible with MIT-licensed concepts and clean-room implementation; no GPL code copied). MIT is an acceptable simpler alternative if the owner prefers. Do not use a copyleft licence for original code unless the project intentionally chooses that path.
- Contribution model recommendation: DCO 1.1 sign-off (`Signed-off-by`) with a short CONTRIBUTING policy; CLA only if legally required. No third-party GPL/unlicensed code may be copied into the codebase (Phase 2 constraints remain: `#14` unavailable; `#7/#10/#15/#18` unlicensed reference-only; GPL-3.0 repos `#3/#6/#19`, `#4`, `#9`, `#11`, `#17` no code reuse; no sing-box linkage).
- Validation PoCs are original Python scripts (stdlib + `cryptography` for Ed25519/AESGCM/Argon2id in WP6/WP8; PoC-only, not shipped product code).

### 2.2 H2MP name / trademark screening

- Web search only (2026-12-19) — **not** a trademark register search and not clearance:
  - **H2MP LTD**, UK private limited company, Companies House number **13429717**, incorporated 2021-05-31, active, registered in Dunstable/Bedfordshire; trades as "How to make partner"/"Progress to partner".
  - **H2MP (Bozel)**, French entity, SIREN **990205569**.
  - Academic/technical uses of "H2MP" (hydrogenase maturation proteases; hybrid message propagation).
- **Risk:** potential company-name/trademark conflict in at least the UK and France; unregistered/common-law or registered marks were not searched. "Hysteria" is the official upstream project name; avoid implying endorsement or official status.
- **Recommended action:** treat **H2MP as a working name only**. Before any public release or distribution, perform a formal trademark search in target jurisdictions and either clear the name or rename; include a trademark/brand policy in the repository. Record the final name decision in OQ-01.

### 2.3 Official core licence and third-party dependency obligations

- **Official core repository licence:** `LICENSE.md` at root and in `app/`, `core/`, `extras/` is MIT-style ("Copyright 2023 Toby"; identical SHA-256 `323a90a2...f2d61a5`). Preserve copyright/licence notice when redistributing official source/binary.
- **Executed scan (`validation-poc/wp1_license/scan_binary_licenses.py`, results `validation-poc/results/wp1_binary_licenses.json`):** official Linux amd64 binary built from pinned source embeds **83 Go modules**:
  - MIT: 42 (plus 2 local `apernet/hysteria` replace modules `core`/`extras` covered by repo `LICENSE.md`)
  - Apache-2.0: 12
  - BSD: 21
  - ISC: 1 (`zeebo/blake3`)
  - MPL-2.0: 3 (`github.com/hashicorp/go-cleanhttp v0.5.2`, `go-retryablehttp v0.7.7`, `golang-lru/v2 v2.0.7`)
  - GPL-3.0: **2** (`github.com/sagernet/sing v0.8.12-0.20260717023913-84ab32b56cb8`, `sagernet/sing-tun v0.9.6`)
  - No AGPL/LGPL/SSPL found.
- **MPL-2.0 obligations:** file-level copyleft on the MPL-covered files; distributing binaries requires notices/licence texts and making source of MPL files available (including any modifications made to those files). Do not modify vendored MPL files without tracking obligations.
- **GPL-3.0 concern:** `app/go.mod` imports `sagernet/sing`/`sing-tun` through the client TUN subsystem (`app/internal/tun`, imported from `app/cmd/client.go`), so the combined official `app` binary contains GPL-3.0 code even though the MIT `LICENSE.md` is at repo root. `core/go.mod` does **not** require the sagernet modules; `extras/go.mod` requires MPL-2.0 `golang-lru/v2` and permissive modules. Distributing a binary built from `app` with GPL components raises GPL-3.0 source/notice/licence obligations for the combined work; this is an unresolved legal question.
- **Recommended actions before any binary distribution:**
  1. Obtain legal review of the official binary distribution model (ship official signed binary with full corresponding source/notice compliance vs. build/use a server-only artifact from official source that avoids the client TUN/GPL path — any custom build requires legal approval and must remain official-source-only per ADR-009).
  2. Include third-party notices and licence texts; generate an SBOM (CycloneDX/SPDX) in the release pipeline; keep `go.sum`/lockfiles and npm lockfile for future frontend deps.
  3. Do not add GPL/AGPL/SSPL dependencies to H2MP original code; review future npm/Vue and OS package licences.
  4. Re-run licence scan for every release artifact.

### 2.4 Unresolved legal questions

1. Original code licence (Apache-2.0 recommendation vs MIT/other), contribution policy, copyright holder.
2. H2MP name/trademark clearance or rename; target jurisdictions.
3. GPL-3.0/MPL-2.0 obligations and distribution strategy for the official `app` binary (and any server-only official-source build), plus notice/source-offer process.
4. Whether describing compatibility with "Hysteria 2" requires brand/usage permission or disclaimers.
5. Privacy/data-protection obligations for stored user metadata/IP hashes/audit exports (per jurisdiction; not assessed in Phase 4).

## 3. Readiness conditions (must be satisfied at the stated gates)

### 3.1 Before public release / distribution (WP1)

- [ ] Choose and add original-code licence + contribution policy (OQ-01).
- [ ] Formal trademark search or rename; publish brand disclaimer (not affiliated/endorsed by upstream Hysteria).
- [ ] Legal decision on official binary GPL/MPL obligations; notices + SBOM pipeline; no GPL code copied into original H2MP code.
- [ ] No legal claim of clearance without counsel evidence.

### 3.2 Before M3 core-instance acceptance (WP2 findings)

- [ ] Select and document safe pre-apply config validation mechanism (OQ-06: no `hysteria check` command exists; interim: platform schema + staged startup health gate + rollback). Test invalid candidate rejection without disturbing live instance.
- [ ] Generated unit/config always pass `--disable-update-check` and/or `HYSTERIA_DISABLE_UPDATE_CHECK=1` (source default is enabled).
- [ ] Core config always binds stats to loopback, sets non-empty high-entropy per-instance stats secret, never uses `/traffic?clear=true` for billing, never exposes `/dump/streams`/`/online` publicly.
- [ ] Decide/managed client TLS policy: trusted CA default; pin-only profiles require explicit risk acceptance because pin with `insecure: true` was the tested working mode; validate `insecure: false` + CA + pin if supported.
- [ ] Verify private-CA loopback HTTPS trust for `h2mp-authd` with core `auth.http.insecure: false` on target distros (OQ-08); HTTP loopback fallback only if explicitly accepted with per-instance secret + OS isolation.
- [ ] Verify official artifact signature/hash and version metadata (plain source build reports `Version: Unknown`; production must use verified release artifact/ldflags) and test cert hot-reload vs restart behavior in integration.

### 3.3 Before M2 helper/systemd/nftables acceptance (WP4 + WP7 limits)

- [ ] Privileged root VM tests: real `systemctl` reload/restart of allowlisted units, failure/timeout handling.
- [ ] nftables `inet h2mp` plan/apply/rollback/snapshot, dedicated-table-only rules, unrelated NAT/PREROUTING preservation (IPv4+IPv6) — currently **not validated (gap)**.
- [ ] File/dir ownership and modes (`0700` dirs, `0600` keys, `0640` configs) enforced by root helper/installer and verified by posture check; reject loosened modes; resolve Windows `chmod` limitation by Linux-only validation.
- [ ] Cross-OS-user `SO_PEERCRED` test; root-owned socket/dir; systemd sandbox/least-privilege review (`systemd-analyze security`).
- [ ] Go helper with fuzz tests, rate/time limits, `openat2`/dir-fd confinement, atomic writes.

### 3.4 Before auth/agent/API milestone acceptance (WP3/WP6/WP9)

- [ ] Implement and test all admin authentication/session controls: Argon2id verification, opaque DB sessions, cookie flags, CSRF/Origin, TOTP + replay counter, rate limits/lockout, scoped hashed API keys, role/RBAC checks, step-up auth, export/subscription secret redaction.
- [ ] Go Agent/CP implementation of WP3 matrix; decide revocation cache TTL (≤30 s or per request) and rotation overlap policy (OQ-24; PoC tested immediate old-cert rejection); durable nonce/request-ID replay store; multi-replica revocation wakeup; proxy/long-poll limits (OQ-23).
- [ ] End-to-end core → loopback HTTPS authd → policy cache/CP integration: disabled/expired/over-quota/unknown/bad credential denied; durable revocation via auth denial (not `/kick` alone); `/kick` used only for active streams within poll bound.
- [ ] Snapshot signing/key custody and multi-instance fan-out; product risk acceptance for offline TTL/skew/quota reservations/overrun (OQ-07).
- [ ] Ensure no Phase 2 Critical/High pattern enters implementation; run `security-review.md` gates as milestone tests.

### 3.5 Before backup/DB/deployment acceptance (WP7/WP8)

- [ ] Go SQLite/PostgreSQL adapters with identical repository contract tests, full schema migrations/checksums/newer-schema refusal, lease locks/`busy_timeout`, single migration lease.
- [ ] Production PostgreSQL packaging/least-privilege role/password/TLS; SQLite dir/file permissions `0700`/`0600`; backup/PITR procedure.
- [ ] Go backup/restore implementation with approved Argon2id parameters (OQ-15), HMAC manifest verification before apply, transactional staged restore, pre-restore backup, post-restore health check/rollback, archive path/symlink/size fuzz tests.
- [ ] Separate master-key escrow and recovery-key custody documented and DR-tested; key rotation/re-wrap tested; Linux key file `0600`/dir `0700`.
- [ ] Distro/systemd matrix (OQ-02), signed installer/update manifest, offline verified bundle, idempotent install/uninstall leaving no unrelated host changes.

### 3.6 Before frontend/observability/release gates (ADR-005/010/011/014/015)

- [ ] Frontend build/CSP/session-CSRF/accessibility/dependency tests (ADR-005).
- [ ] Metrics rollups/retention, audit append-only/hash chain/redaction canary tests, log retention/storage sizing (ADR-010/015).
- [ ] CI test pyramid, dual-dialect migrations, VM e2e, SAST/dependency/secret scanning, signed release manifests/artifacts, SBOM, reproducible builds, offline bundle (ADR-014).

## 4. Evidence and deliverable index

| WP | Deliverable / evidence | Status |
|---|---|---|
| WP1 | §2 above; `validation-poc/wp1_license/scan_binary_licenses.py`; `validation-poc/results/wp1_binary_licenses.json` | Complete with open legal decisions |
| WP2 | `architecture/validation/core-validation.md`; `validation-poc/wp2_core/run_wp2.py`; `results/wp2_core_results.json`, `wp2_run.log` | Complete (PoC scope) |
| WP3 | `architecture/validation/agent-poc.md`; `validation-poc/wp3_agent/agent_poc.py`; `results/wp3_agent_results.json`, `wp3_run.log` | Complete (PoC scope) |
| WP4 | `architecture/validation/helper-poc.md`; `validation-poc/wp4_helper/helper_poc.py`; `results/wp4_helper_results.json`, `wp4_run.log` | Complete with root/VM limitations |
| WP5 | `architecture/validation/accounting-validation.md`; `validation-poc/wp5_accounting/accounting_poc.py`; `results/wp5_accounting_results.json` | Complete (PoC scope) |
| WP6 | `architecture/validation/offline-policy.md`; `validation-poc/wp6_offline/offline_poc.py`; `results/wp6_offline_results.json` | Complete (PoC scope) |
| WP7 | `architecture/validation/database-validation.md`; `validation-poc/wp7_database/sqlite_poc.py`, `postgres_poc.py`; `results/wp7_sqlite_results.json`, `wp7_postgres_results.json`, `wp7_postgres_run.log` | Complete (subset schema; portable PG 16.2) |
| WP8 | `architecture/validation/backup-recovery.md`; `validation-poc/wp8_backup/backup_poc.py`; `results/wp8_backup_results.json` | Complete with Windows mode limitation |
| WP9 | `architecture/validation/security-review.md` | Complete (Phase 4 re-review, not third-party pentest) |
| WP10 | `architecture/validation/adr-validation-matrix.md`; this document; `research/phase4-progress.md`, `research/phase4-consolidated-report.md`; `research/progress.md` updated | Complete |

## 5. Boundary compliance and next step

- `implementation/` remains unused; no production code, database, service deployment, real credentials, or private keys were created.
- Original research repositories (including `repositories/apernet-hysteria`) were not modified; official source was exported read-only to OS temp for the WP2 build.
- PoC code lives separately under `validation-poc/`; temporary runtime artifacts are under OS temp and not deliverables.
- **STOP.** Full implementation is **NOT STARTED** and awaits explicit user approval. On approval, begin with the conditions in §3 and the roadmap prerequisites (M1/M2), not by skipping the gates.
