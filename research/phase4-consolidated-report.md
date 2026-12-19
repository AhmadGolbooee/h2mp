# Phase 4 — Architecture Validation & Technical Risk Reduction: Consolidated Report

- Project: Hysteria 2 Management Platform (working name **H2MP**)
- Phase: **Phase 4 — Architecture Validation & Technical Risk Reduction**
- Status: **COMPLETE (2026-12-19)**. **Readiness decision: READY WITH CONDITIONS. Full implementation is NOT STARTED and awaits explicit user approval.**
- Baseline: accepted Phase 3 architecture (`architecture/*.md`, ADR-001..015), Phase 2 security findings and remediation plan.
- Method: isolated PoCs and controlled tests against the pinned official Hysteria 2 core and representative components, plus source inspection, licence scan, security re-review, ADR reassessment and architecture change log. No production code, no production deployment, no real credentials/private keys, no research-repo modifications.

## 1. Headline decision

**READY WITH CONDITIONS** — the architecture is validated sufficiently to begin controlled implementation, subject to explicit milestone and release conditions in `architecture/validation/implementation-readiness.md` §3. No ADR was rejected or deferred. The decision is an implementation-start gate, not release approval and not legal clearance. **Full implementation has NOT started; Phase 4 stops here awaiting explicit user approval.**

## 2. Work package results

| WP | Result | Key executed evidence | Limitations carried forward |
|---|---|---|---|
| WP1 Licensing & identity | Official core MIT (`Copyright 2023 Toby`); 83-module binary licence scan: MIT 42, MIT local 2, Apache-2.0 12, BSD 21, ISC 1, MPL-2.0 3, GPL-3.0 2 (`sagernet/sing`, `sagernet/sing-tun` via client TUN path); web name screen found H2MP LTD (UK #13429717, active) and H2MP Bozel (FR SIREN 990205569); Apache-2.0 recommended for original code; no legal clearance claimed | `results/wp1_binary_licenses.json`; `LICENSE.md` hash; web screening | Legal decisions open (original licence, name/trademark, GPL/MPL distribution of official binary) |
| WP2 Official core | Pinned commit `9e099131c474a699d2c310bab676d0d717c497f0` / tags `v2.14.1`; official binary built (SHA-256 `67209c6f...6fc8b`); **no `hysteria check` command** (startup-only config validation, 6 negative configs rc=1); echo traffic `18/18`; callback JSON exactly `{addr,auth,tx}` with core-observed peer `addr` per QUIC connection; stats exact `Authorization` header, 401 missing secret; `/traffic` cumulative in-memory, `clear=true` destructive, restart resets; `/online` in-memory; `/kick` one-shot consumed on next traffic log; TLS wrong CA fails, pin enforced with `insecure:true`, cert files hot-reload via mtime/no SIGHUP, restart required for other config; mTLS `clientCA` enforced; source update-check default enabled (must pass `--disable-update-check`/env) | `results/wp2_core_results.json`, `wp2_run.log` | Loopback Linux amd64 only; no ACME/firewall/systemd; private-CA loopback HTTPS for authd not yet tested; pin-only requires `insecure:true` caveat; built binary reports `Version: Unknown` without release ldflags |
| WP3 Agent PoC | 14/14 assertions true: one-time token enrollment (valid/reuse/unknown/expired/bad CSR), mTLS separate CAs, no-cert/rogue-CA/wrong-server-CA rejection, cert-CN identity, signed requests (replay 409, stale timestamp, tamper, missing headers), cross-agent isolation, long-poll 1.054 s timeout / 0.401 s wakeup, redelivery/dedupe/conflict/duplicate ack, crash after execute-before-ack re-acked without re-execution, aborted long-poll recovery, immediate old-cert rejection on new and keep-alive connections, in-flight revocation 403 in 0.465 s | `results/wp3_agent_results.json`, `wp3_run.log` | Python PoC not Go; loopback single instance; no multi-replica/proxy/LB; rotation overlap vs immediate policy open; cache TTL open |
| WP4 Helper PoC | Unprivileged uid 1000: socket `0600`/parent `0700`/removed; `SO_PEERCRED` policy accept and mismatch rejection; typed RPC + dry-run allowlisted argv plan; 25 negative validation cases rejected; malformed/oversized frames rejected and server survived partial frame; allowlisted writes + symlink target/dir rejection; AST no shell imports/calls; 8 concurrent pings; closed-set safe errors | `results/wp4_helper_results.json`, `wp4_run.log` | **Root `systemctl`/nftables/ownership and cross-UID peercred not executed**; no real firewall test (gap) |
| WP5 Accounting | SQLite 3.49.1 WAL/FULL: cumulative deltas 180/300; duplicate/conflict rejected with no double charge; reset counted post-reset bytes 230/360; missing gap marker no invented bytes 250/380; missing cursor non-zero not charged then 50/60; 8-thread duplicate 1 applied/7 duplicate; 8 concurrent writers clean; WAL out-of-order `[2,1,4,5,3]` + replay totals 400/500; crash `os._exit(0)` row retained, integrity ok, backup 77/88 | `results/wp5_accounting_results.json` | Python/SQLite subset; no Go poller; no real core polling loop; small concurrency scale |
| WP6 Offline policy | Signed snapshot rejects tampered/wrong key/wrong instance/version replay/rollback; valid/bad password/disabled/expired/unknown decisions; TTL 900 s fail-closed at deadline for new sessions, existing continue; clock ahead/behind/monotonic cap and beyond-skew rejection; quota reserve 600/actual 650/400 denied/350 exact/active reservation denial; CP stale conflicts held at local max and reconciled on catch-up; no snapshot deny; refresh v2 allowed | `results/wp6_offline_results.json` | In-memory Python decision engine; no authd loopback HTTPS/core integration; simulated clock; single node; product risk acceptance of offline trade-offs still open (OQ-07) |
| WP7 Database | SQLite 3.49.1 and portable PostgreSQL 16.2: versioned checksummed migrations + newer-schema rejection (PG also checksum tamper rejection), atomic rollback, CHECK/UNIQUE/FK constraints, partial unique active task, 8-worker 20-task claim 20/20 unique (PG `FOR UPDATE SKIP LOCKED`), lease reclaim, concurrent same-event dedupe, lock contention behavior, SQLite online backup integrity ok/0 mismatches, PG REPEATABLE READ logical backup/restore 60 events 170/170 sums 0 mismatches, PG immediate-stop crash recovery preserved marker | `results/wp7_sqlite_results.json`, `wp7_postgres_results.json`, `wp7_postgres_run.log` | Representative subset schema; Python drivers; portable PG with trust auth (not production package/TLS/role); no RLS/partitioning/large-volume benchmark |
| WP8 Backup/recovery | Per-backup DEK AES-256-GCM archive 30,756 B + HMAC manifest 987 B, Argon2id KDF, recovery key/plaintext canary absent; clean restore; missing/wrong master key fails; partial restore isolated; failed health check rollback; archive/manifest/truncation/rehash tamper detection; path traversal rejected; backup-key and master-key rewrap preserve ciphertext | `results/wp8_backup_results.json` | Python PoC; Windows `chmod` gave `0o666` (Linux must enforce `0600`/`0700`); no CP/node integration, S3 upload, split recovery key, KMS/HSM, or DB partial restore |
| WP9 Security review | All 5 Critical, 31 ID High, 13 narrative High and T11 core cautions mapped to mitigation + executed evidence + status. Fully PoC-validated: ANY-07, FL-06, #2-2 (plus specific behaviors in other findings). Largest gaps: admin/API controls unbuilt, root helper/firewall modes unvalidated (FLM-04, EVO-02), installer/supply chain unbuilt, core↔authd E2E unbuilt | `architecture/validation/security-review.md` | Not a third-party penetration test; no production system exists |
| WP10 Final readiness | ADR matrix: 7 Validated (001, 002, 003, 004, 007, 012, 013), 1 Validated with modifications (009), 0 Rejected, 0 Deferred, 7 Require additional evidence (005, 006, 008, 010, 011, 014, 015); 10 architecture doc edits recorded; readiness decision **READY WITH CONDITIONS** | `architecture/validation/adr-validation-matrix.md`, `implementation-readiness.md` | Conditions are implementation/release gates |

## 3. Key validation findings driving architecture changes

1. **No `hysteria check` in pinned core** — config validates only at startup; architecture/roadmap/product docs updated to platform schema + staged startup health gate + rollback; safe pre-apply mechanism remains OQ-06.
2. **`/kick` is one-shot stream termination consumed on the next traffic log**, not a ban; `/online` may still show online until disconnect; durable revocation must be auth denial. Architecture/security docs updated.
3. **`/traffic` and `/online` are in-memory and reset on core restart; `clear=true` is destructive; stats auth uses exact static `Authorization` header, empty secret disables checks, comparison is not constant-time.** Agent must poll without clear, detect resets (WP5), enforce loopback and non-empty secret. Docs updated.
4. **Auth callback has only `{addr,auth,tx}`; `addr` is core-observed peer address; callback is per QUIC connection.** OQ-09 resolved; docs updated.
5. **TLS cert/key files hot-reload per handshake via mtime; no SIGHUP; all other config changes require restart.** Docs updated.
6. **Update check source default is enabled** (WP2 help showed true only because harness exported `HYSTERIA_DISABLE_UPDATE_CHECK=1`); managed units must explicitly disable. Docs updated.
7. **`pinSHA256` requires `insecure: true` for pin-only profiles** (pin is `VerifyPeerCertificate` while normal verification is skipped); managed profiles should prefer trusted CA + `insecure: false`; pin-only needs explicit risk acceptance.
8. **Offline policy semantics validated** (TTL 900 s fail-closed for new sessions, existing continue, quota reservation + overrun recorded, conflict hold-local-max with retry/dedupe); product risk acceptance still required.
9. **Licence/identity risk:** official binary includes GPL-3.0 `sagernet/sing`/`sing-tun` (client TUN path) and MPL-2.0 HashiCorp modules; `core` module clean; H2MP has company-name conflicts in web screening; original-code licence recommendation Apache-2.0 pending decision; formal legal/trademark review required before release.
10. **Privilege boundary validated at logic level, not privileged runtime:** helper typed RPC, peercred policy, no shell, path/symlink confinement and safe errors passed unprivileged; root systemctl/nftables/ownership/cross-UID and unrelated NAT preservation remain mandatory VM gates (firewall findings FLM-04/EVO-02 explicitly **Not validated (gap)**).

## 4. Architecture changes recorded

Every edit is listed with file/location/evidence in `architecture/validation/adr-validation-matrix.md` §4:
- `technology-decisions.md`: Phase 4 status pointer; ADR-009 validation note (no `check`, update-check default, GPL/MPL dependency legal review).
- `agent-protocol.md`: §6 apply sequence steps 2/5 and §12 diagram (startup validation, update-check disable, restart/reload, cert hot-reload).
- `deployment-modes.md`: §1.4 step 4 (no `hysteria check`).
- `security-architecture.md`: §10 injection example; §14 stats/authd semantics (one-shot kick, in-memory reset, destructive clear, non-empty secret, exact callback fields).
- `product-requirements.md`: CORE-02 Backend and CORE-04 Acceptance (staged startup validation).
- `implementation-roadmap.md`: M3 scope and tests (pre-apply validation mechanism).
- `open-questions.md`: OQ-01, OQ-06, OQ-07, OQ-08, OQ-09, OQ-10, OQ-15, OQ-24 updated with Phase 4 evidence/status; unresolved items remain open.

No Phase 3 ADR was silently changed; no research repository was modified.

## 5. Conditions summary (see `implementation-readiness.md` §3 for full checklist)

- **Release/legal:** original-code licence decision; formal trademark search or rename; legal review of GPL-3.0/MPL-2.0 obligations for official binary distribution; notices + SBOM.
- **Core/M3:** select safe pre-apply validation mechanism; always disable update check; loopback stats + non-empty secret; private-CA loopback HTTPS trust for authd (`insecure: false`); TLS pin policy; verified release artifact/version metadata.
- **Helper/M2:** privileged VM tests for systemctl, `inet h2mp` nftables plan/apply/rollback/unrelated-rule preservation IPv4+IPv6, root-owned `0600/0640/0700` modes, cross-UID peercred, systemd sandbox.
- **Security/agent/auth:** implement and test admin auth/session/CSRF/TOTP/RBAC/API keys/rate limits/export/subscription; Go Agent/CP protocol with revocation cache TTL and rotation overlap decision, durable nonce store, multi-replica wakeup; core↔authd E2E; offline policy risk acceptance (OQ-07).
- **DB/backup/deploy:** Go adapters/full schema/migration lease; production PostgreSQL packaging/role/TLS; Go backup/restore with Linux modes, master-key escrow + recovery-key custody, DR drill; distro/systemd matrix; signed installer/offline bundle.
- **Frontend/observability/release:** ADR-005/010/011/014/015 evidence gates (CSP/CSRF frontend, audit/metrics retention/redaction, CI/VM/SAST/signed releases/SBOM).

## 6. Boundary compliance

- `implementation/` remains unused; no production code, database, deployment, real credentials or private keys created.
- PoC code is isolated under `validation-poc/`; runtime temp artifacts are under OS temp and not deliverables.
- Original research repositories (including `repositories/apernet-hysteria`) untouched; official source exported read-only to temp for WP2 build.
- No code copied from GPL-3.0/unlicensed Phase 2 repositories; clean-room PoCs only.

## 7. Deliverables

Required validation documents (all present under `architecture/validation/`):
`core-validation.md`, `agent-poc.md`, `helper-poc.md`, `accounting-validation.md`, `offline-policy.md`, `database-validation.md`, `backup-recovery.md`, `security-review.md`, `adr-validation-matrix.md`, `implementation-readiness.md`.

Trackers/reports:
`research/phase4-progress.md`, `research/phase4-consolidated-report.md`, `research/progress.md` (updated).

## 8. Gate statement

**Phase 4 is COMPLETE (2026-12-19). Readiness decision: READY WITH CONDITIONS. Full implementation is NOT STARTED. Stop and await explicit user approval before beginning implementation.**
