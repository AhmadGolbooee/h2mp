# M13 / MCPR Completion To-Do List

- **Source plan:** `C:\Users\X\.opencode\plan\m13-completion-plan.md`
- **Repository baseline:** `05467d59aa5f2a10c1bd0d31b0e9db26d01015a5`
- **Current recorded status:** `M13 IMPLEMENTED — VERIFICATION INCOMPLETE` / `RELEASE NOT READY`
- **Task state legend:** `[ ]` not started, `[~]` in progress, `[x]` complete with evidence
- **Gate result labels:** `PASS`, `FAIL`, `NOT VERIFIED`, `BLOCKED`, `DEFERRED`

## Execution status update (2026-12-23)

Implemented and locally tested (see `research/m13-remediation-implementation-report.md` and `research/m13-evidence/remediation-post-audit/`):

- [x] WP1 minimal webhook notification channel (G-B21/PANEL-14 P1) with SSRF guards, encrypted secret, retries/test-send/history.
- [x] WP2 step-up re-auth (PANEL-04/PANEL-11/G-C16), migration 0012, API, CLI `auth step-up`, restore UI prompt.
- [x] WP3A `cert_renew` allowlisted/default-seeded job (CORE-12/PANEL-15).
- [x] WP3B DNS-01 Cloudflare provider adapter + encrypted `dns-providers` API + mock-provider tests (public staging still NOT VERIFIED).
- [x] WP3C panel HTTP→HTTPS redirect (`--http-redirect`) and startup TLS tests (panel ACME runtime not implemented).
- [x] WP4 chain-safe audit/security retention + quota-safe usage/rollup retention (SQLite tests; PG integration NOT VERIFIED).
- [x] WP5 `h2mp-server rotate-key` full-DB rewrap/atomic key swap/escrow CLI + SQLite drill (PG/host drill NOT VERIFIED).
- [x] Frontend typecheck/lint/Vitest 23/23/build and Playwright 5/5; Windows full Go suite, vet, gofmt PASS.

Later closure outcomes (2026-12-24): Linux full `-race`, PostgreSQL notification/step-up/retention/rotation/rollback, PostgreSQL backup/restore/PITR and profile/crash on schema 12, live M11.1→M13 + v1→v2 upgrade/rollback/restore/uninstall, and fresh-install posture/TLS/redirect/port scans are now PASS; see the final cross-milestone checklist above and `research/final-project-closure-report.md`. Remaining items are the unchecked external/owner/scope items listed there.

## Final cross-milestone closure checklist (2026-12-24)

Evidence: `research/final-closure-evidence/`; definitive report:
`research/final-project-closure-report.md`.

- [x] Full Go race suite on current code (`go test -race -count=1 -p 4 ./...`, WSL Linux amd64, Go 1.27.5/gcc) — PASS.
- [x] Windows full Go suite/vet/gofmt — PASS.
- [x] PostgreSQL 16.2 store suite + M13 notification/step-up/retention/master-key rotation/reverse-rollback/decryption integration — PASS.
- [x] PostgreSQL 16.2 encrypted backup/restore/PITR on schema 12 — PASS.
- [x] PostgreSQL 16.2 production profile (TLS/SCRAM/least privilege/runtime role) + immediate-stop crash recovery on schema 12 — PASS.
- [x] SQLite rotation/rollback/decryption + retention/chain/quota-preservation tests — PASS.
- [x] Live clean install, M11.1 schema 9 -> M13 schema 12 upgrade, API/Core E2E, backup/verify/restore/clean-host DR, purge uninstall — PASS.
- [x] Live 1.0.0-m13 -> 1.0.0-m13.1 upgrade, explicit rollback, post-rollback health/doctor, purge uninstall — PASS.
- [x] Fresh-install posture/doctor/custody + isolated TLS 1.2/1.3 + HSTS/CSP + HTTP→HTTPS 308 redirect + full TCP 1-65535 scan (panel + redirect only) + static scan — PASS.
- [x] Failed-update rollback fault-injection tests (migration failure, post-upgrade health failure) — PASS.
- [x] Frontend typecheck/lint/Vitest 23/23/build + Playwright 5/5 (including step-up restore UI) — PASS.
- [x] ACME HTTP-01/DNS-01 mock CA/provider issue/renew/cleanup/redaction — PASS.
- [ ] ACME public staging/production and real Cloudflare DNS-01 — `NOT VERIFIED` (no public domain/credentials; do not ask owner for secrets).
- [x] M11.1 full M11 WSL artifact harness on official `1.0.0-m11.1` - `PASS` (`run_m11_e2e.sh` part1 + Playwright 5/5 + reboot/post; evidence `research/final-closure-evidence/m11.1-full/`).
- [x] M12 live multi-node Agent/Control Plane E2E on current HEAD (WSL2 systemd + isolated netns/processes + PG16.2 + 2 Agents/authd) - `PASS` (evidence `research/final-closure-evidence/m12-live/`).
- [ ] M12 independent-VM-level multi-node E2E (separate hypervisor VMs) - `NOT VERIFIED`; exact blocker: no QEMU/VirtualBox/VMware/Hyper-V management environment available, only WSL2 shared-kernel distro. WSL2+netns PASS is not claimed as independent VM-level.
- [ ] External HTTP proxy load benchmark / saturation / long soak with owner-approved capacity targets — `NOT VERIFIED`/owner decision (G-D05/G-B12.).
- [ ] Independent third-party penetration test — `NOT VERIFIED` (G-D06).
- [ ] arm64 / physical bare-metal / independent-hypervisor VM matrix — `NOT VERIFIED` (G-D03; amd64 four-distro WSL2 historical + current Ubuntu 24.04 evidence).
- [ ] Production signing-key ceremony/final owner-signed artifacts — `NOT VERIFIED`/owner-controlled (G-D10); disposable rehearsal candidates verified.
- [ ] Owner MCPR, documentation, accepted-risk `G-E01..G-E12`, residual key-loss acknowledgement — `NOT VERIFIED`/pending signature (G-D02/G-D09/G-D12).
- [ ] Explicit owner decision for F-04 remote metrics and F-14 CLI parity/SDK — `DEFERRED` backlog unless scope expanded.
- [ ] Tag/push/release publication — not performed by boundary; owner-controlled after closure.

> Rules: no gate is `[x]` without evidence matching its original definition; no compile/mock substitute for required integration/E2E; no production/VPS access; no push/tag/release/history rewrite without owner authorization; do not suppress failures or weaken controls.

## Phase 0 — Owner Decisions and Scope Lock

- [ ] Create and obtain owner approval for the M13 owner decision record.
- [ ] **D-01:** Choose minimal external alert channel: SSRF-protected webhook or SMTP/email.
- [ ] **D-02:** Approve step-up re-auth method, protected-action catalogue, TTL, and invalidation rules.
- [ ] **D-03:** Choose ACME DNS-01 provider and credential model, or explicitly approve HTTP-01-only scope.
- [ ] **D-04:** Choose panel certificate policy: uploaded trusted cert or panel ACME runtime.
- [ ] **D-05:** Confirm retention defaults and any overrides.
- [ ] **D-06:** Approve full master-key rotation operating model and escrow rules.
- [ ] **D-07:** Confirm exact `G-D03` distro/arch matrix and available real environments.
- [ ] **D-08:** Approve concrete `G-D05` capacity targets and benchmark envelope.
- [ ] **D-09:** Decide whether `F-04` remote metrics and `F-14` CLI parity are in MCPR scope or backlog/waiver.
- [ ] **D-10:** Confirm independent pen-test ownership and production signing-key custody/ceremony ownership.
- [ ] Confirm no access to VPS `109.248.162.160`, production credentials, or production databases.

## Phase 1 — Implementation Work Packages

### WP1 — Minimal External Alert Delivery Channel

**Gates:** `G-B21`, `PANEL-14` P1 minimal, `OPS-04`, supporting `G-C19`

- [ ] Implement tenant-scoped notification-channel domain/service/repository/API using existing schema or compatible migration.
- [ ] Implement selected channel type with write-only envelope-encrypted secret/HMAC key and row/tenant AAD.
- [ ] Implement SSRF protection: HTTPS, reject URL credentials, reject private/loopback/link-local/metadata/multicast ranges, resolve all IPs, pin/revalidate at dial time, handle redirects, enforce timeout/body limits.
- [ ] Add durable delivery outbox/state with lease, retry/backoff, dedupe, dead-letter, disable/delete semantics, and redacted history.
- [ ] Add CRUD, enable/disable, test-send, and delivery-history APIs with RBAC/CSRF/Origin/tenant isolation/rate limits/audit.
- [ ] Add minimal alerts/settings UI for create/test/disable.
- [ ] Add CLI support only if `F-14` scope requires it; otherwise document gap.
- [ ] Update OpenAPI, API docs, security runbook, and known limitations.
- [ ] Add real local HTTP/SMTP sink integration tests.
- [ ] Add delivery/retry/dedupe/lease/restart/dead-letter/disable/delete/audit/cross-tenant tests.
- [ ] Add SSRF tests for private IP, loopback, link-local/metadata, DNS rebinding, redirect, bad scheme, URL credentials, timeout, and oversized response.
- [ ] Add secret-redaction canary across API, logs, audit, DB dumps/backups, and UI.
- [ ] Add API/OpenAPI contract tests and Playwright tests for minimal UI.
- [ ] Record evidence and update gate matrix for `G-B21` / `PANEL-14` P1 minimal.

### WP2 — Step-Up Re-Authentication for Sensitive Actions

**Gates:** `PANEL-04` P1, `PANEL-11` P1, `G-C16`

- [ ] Define protected-action catalogue in docs and code (minimum: restore/remote restore, update upload/plan/apply/abort/rollback, owner-designated destructive/security-sensitive actions).
- [ ] Persist session-bound step-up grants with issue/expiry timestamps; store no plaintext credentials.
- [ ] Implement `POST /api/v1/auth/step-up` with current-password verification, TOTP when enabled, rate limiting, and redacted audit.
- [ ] Enforce expiry, wrong-session rejection, and invalidation on logout/session rotation/revocation/password change/TOTP reset/account disable.
- [ ] Enforce step-up on every protected endpoint/service operation with explicit `step_up_required` error when absent/expired.
- [ ] Update CLI/UI flows for step-up without secrets in argv, URLs, logs, or browser storage; preserve CSRF/Origin.
- [ ] Add SQLite/PostgreSQL migrations and fresh/upgrade migration tests.
- [ ] Update restore/update tests to require step-up while retaining required confirmation semantics.
- [ ] Add tests for missing/valid/expired/replayed/cross-session/revoked/rate-limited/wrong-credential step-up and CSRF/Origin.
- [ ] Add audit/redaction/cross-tenant tests and API/CLI/UI/Playwright coverage.
- [ ] Update OpenAPI, docs, runbooks, and gate evidence for `PANEL-04`, `PANEL-11`, `G-C16`.

### WP3 — Certificate Lifecycle

#### WP3A — Durable `cert_renew` Job

**Gates:** `CORE-12` P1, `PANEL-15` P1

- [ ] Add `cert_renew` to allowlisted scheduled job kinds.
- [ ] Allow `cert_renew` creation in `CreateScheduledJob`.
- [ ] Add `cert_renew` executor case calling `RenewDueCertificates` with bounded window.
- [ ] Seed idempotent default cert-renew job with lease/next-run persistence and audit.
- [ ] Ensure failed renewal preserves old certificate, records redacted failure state/attempts, and raises intended alert.
- [ ] Keep `update_check` optional/outbound-disabled by default unless separately approved.
- [ ] Add job create/run/lease/restart/duplicate-run tests.
- [ ] Add successful/failed renewal, old-certificate preservation, alert/status, audit, and no-secret tests on SQLite and PostgreSQL.
- [ ] Update docs/OpenAPI and record evidence.

#### WP3B — ACME DNS-01 and Staging/Mock Verification

**Gates:** `CORE-12` P1, `G-B16`, `OQ-19`

- [ ] Record provider decision and least-privilege credential guidance.
- [ ] If DNS-01 is in scope, implement one provider adapter with encrypted credential store and AAD.
- [ ] Ensure DNS credentials never enter Core config, environment, logs, tasks, or backups in plaintext.
- [ ] Implement DNS-01 challenge create/cleanup, bounded propagation checks, rollback on failure, and renewal integration.
- [ ] If DNS-01 is waived, document HTTP-01-only scope in gate matrix, acceptance record, and known limitations.
- [ ] Add local mock ACME CA/provider tests for issue/renew/failure/rollback.
- [ ] Add old-certificate preservation, redacted error, cleanup, cross-tenant, wrong-key/AAD tests.
- [ ] Add DNS-token canary scans across config/env/unit/logs/tasks/backups.
- [ ] Run real ACME staging only with disposable public domain/credentials; otherwise record `NOT VERIFIED`/`BLOCKED` with owner decision.
- [ ] Update OpenAPI, UI/API docs, security runbook, and evidence.

#### WP3C — Panel TLS, Certificate Path, and HTTP→HTTPS Redirect

**Gates:** `PANEL-10` P0, supporting `G-D11`

- [ ] Verify and document chosen certificate path: uploaded trusted cert (if chosen) or panel ACME runtime.
- [ ] Implement HTTP listener/redirect to HTTPS when panel TLS is enabled; reject credentials/auth over HTTP.
- [ ] Ensure non-loopback plain HTTP without TLS remains refused.
- [ ] Verify certificate/key permissions, HSTS after validation, TLS 1.2+/1.3, security headers, no Basic auth, and loopback bootstrap behavior.
- [ ] If panel ACME is chosen, implement via existing certificate service; otherwise document limitation.
- [ ] Add HTTP→HTTPS redirect, plaintext-to-TLS rejection, non-loopback plain HTTP refusal, TLS version/cipher/header, Basic-auth rejection, and uploaded-cert install/rotate tests.
- [ ] Run fresh-install and upgrade tests; capture port/TLS scan evidence.
- [ ] Update docs and record `PANEL-10` evidence.

### WP4 — Real Retention and Disk-Full Behavior

**Gates:** `G-B19`, `G-C09`, `G-C19`, `G-D08`, `G-13`

- [ ] Confirm retention defaults/overrides in owner decision record.
- [ ] Design/implement chain-safe audit/security retention with checkpoint/anchor mechanism if needed.
- [ ] Keep append-only/tamper protections intact; direct UPDATE/DELETE remains blocked for runtime roles.
- [ ] Implement controlled audited pruning path with cutoff enforcement; PostgreSQL runtime role must not receive broad DELETE.
- [ ] Audit purge operations and ensure records newer than policy are never deleted.
- [ ] Design/implement usage retention preserving quota totals via required rollups/baselines/offsets before raw-event removal.
- [ ] Implement raw/hourly/daily/monthly policy boundaries and protect active quota-window data.
- [ ] Update retention job to report removal/update failures honestly and never mark data deleted on error.
- [ ] Add SQLite/PostgreSQL retention boundary, tenant isolation, chain-verify-after-prune, direct tamper/delete rejection, audited purge, and redaction tests.
- [ ] Add quota totals before/after purge, reset-boundary, out-of-order/dedupe, and backup/restore tests.
- [ ] Add real tmpfs disk-full test for retention job interruption/failure, no crash/corruption, health behavior, and recovery.
- [ ] Add real low-disk alert firing test during disk-full.
- [ ] Add representative storage-growth measurement and update sizing documentation.
- [ ] Verify logs/diagnostics remain bounded and redacted.
- [ ] Update `storage-and-retention.md`, `known-limitations.md`, `security-runbook.md`, and gate evidence.

### WP5 — Full Master-Key Rotation/Rewrap Drill

**Gates:** `G-D09`, `G-C12`, `G-B14`

- [ ] Inventory all envelope-encrypted fields/AADs and authd snapshot/cache/state dependencies.
- [ ] Implement offline/maintenance rotation operation: preflight encrypted backup/verify, key fingerprint, new key with `0600`, transactional rewrap with decrypt/integrity verification, atomic key swap, fail-closed rollback.
- [ ] Implement authd/state handling and old-key escrow until older backups expire.
- [ ] Add CLI/helper or documented maintenance entry point without logging keys/plaintext secrets.
- [ ] Run full rewrap integration on SQLite and PostgreSQL with certificate/ACME/Agent/backup secret types.
- [ ] Run real installed-host drill: backup/preflight/rotation/atomic swap/failure rollback.
- [ ] Test wrong/old key behavior, wrong AAD/row/tenant, and canary scans of repo/logs/backups/DB dumps.
- [ ] Verify separate master/recovery-key restore after rotation.
- [ ] Update `key-custody-and-dr.md`, `security-runbook.md`, DR evidence, and gate matrix.

### WP6 — Scope Resolution for F-04 and F-14

**Gates:** `F-04`, `F-14`, `G-C17`

- [ ] Obtain explicit owner decision on whether `F-04` remote metrics is in MCPR scope.
- [ ] Obtain explicit owner decision on whether `F-14` CLI parity is in MCPR scope.
- [ ] If `F-04` is in scope: implement read-only non-root Agent collector, authenticated/mTLS metric upload with dedupe/replay/backpressure bounds, CP ingest/storage/retention, multi-server query/dashboard, stale/offline detection, two-server/tenant/backpressure tests, UI/docs/OpenAPI.
- [ ] If `F-14` is in scope: implement CLI parity for selected resources (`cert`, `firewall`, `job`, `notify` as applicable) with RBAC/tenant/CSRF/audit/secret handling, parity tests, and removal of deferred placeholders.
- [ ] If either is out of scope: record explicit owner waiver/backlog entry in accepted-risk/scope register.

## Phase 2 — Verification Work Packages

### VP1 — Upgrade, Downgrade, Migration, Backup/Restore, DR

**Gate:** `G-D07`

- [ ] Run real upgrade from `1.0.0-m11` and `1.0.0-m11.1` (and required M13 candidates) to final schema.
- [ ] Verify data, instance, certificate, Core echo, schema version, and new-bundle helper behavior.
- [ ] Run downgrade refusal, min-version, tamper, unsigned, and wrong-key rejection tests.
- [ ] Run real failed-update rollback on an installed host for migration and/or health failure.
- [ ] Re-run SQLite clean-host restore with separate master/recovery keys after final schema changes.
- [ ] Re-run PostgreSQL encrypted backup/restore/PITR, production profile/TLS/SCRAM/least-privilege/crash tests, and remote-node restore.
- [ ] Verify backup/restore after retention and key-rotation changes, including old-backup key requirements.
- [ ] Update upgrade/rollback/DR runbooks and evidence.

### VP2 — Platform and Distro/Arch Matrix

**Gate:** `G-D03`

- [ ] Confirm exact matrix: Ubuntu 22.04/24.04, Debian 12+ (including 13 if required), one RHEL-family 9, amd64 + arm64 where applicable.
- [ ] Provision disposable real non-WSL environments for each confirmed target.
- [ ] On each target run signed install, helper/doctor, hardening, peercred, nftables IPv4/IPv6 preservation, real pinned Core/client E2E, accounting/quota, certificate hot reload, firewall/ports/hopping, upgrade/downgrade refusal, reboot persistence, purge/uninstall, and posture/TLS/port checks.
- [ ] For arm64: verify installer/artifact/Core pin compatibility and run full matrix on real arm64; do not use cross-compilation alone.
- [ ] Record exact `NOT VERIFIED`/`BLOCKED` environment limitations and owner waiver for unavailable platforms.
- [ ] Produce matrix report per distro/arch with real logs and update gate matrix.

### VP3 — Performance, Load, Proxy, and Soak

**Gates:** `G-D05`, `G-B12`, supporting `G-C19`

- [ ] Record owner-approved capacity targets and benchmark envelope before final runs.
- [ ] Benchmark SQLite and PostgreSQL heartbeat/poll/usage/API/metrics/authd/login and new paths.
- [ ] Run real external HTTP proxy long-poll timeout/short-poll fallback test and load benchmark.
- [ ] Run representative multi-node/multi-session load and soak with resource-leak checks.
- [ ] Fix bottlenecks or record explicit accepted limitations.
- [ ] Produce benchmark report against approved targets and update gate evidence.

### VP4 — Security Regression, Threat Model, and Independent Pen-Test

**Gate:** `G-D06`

- [ ] Update threat model and security regression matrix for new features.
- [ ] Run full Windows Go suite and Linux `go test -race -count=1`.
- [ ] Run `go vet`, `gofmt`, static/secret/provenance, all fuzz targets, `govulncheck`, `go mod verify`, and npm production audit.
- [ ] Run frontend typecheck/lint/Vitest/build, Playwright, canary scans, and real E2E/security suites.
- [ ] Add fuzz targets/corpus for new parsers/inputs where applicable.
- [ ] Commission independent assessor for final release candidate pen-test.
- [ ] Track and remediate findings; resolve Critical/High and Medium per policy; record only owner-approved accepted risks.
- [ ] If independent testing is not performed, record `NOT VERIFIED` and explicit owner waiver; do not claim certification.
- [ ] Produce signed security report and remediation evidence.

### VP5 — Fresh-Install Posture, Port, TLS, and Redirect Scan

**Gate:** `G-D11`, supporting `PANEL-10`

- [ ] Use fresh disposable installed host with real Core instance, masquerade, and hopping enabled.
- [ ] Scan public TCP/UDP ports and verify only intended panel/core/masquerade listeners are externally reachable.
- [ ] Verify stats/authd/agent/helper remain loopback-only.
- [ ] Verify TLS 1.0/1.1 rejection, TLS 1.2/1.3, HSTS/CSP/security headers, HTTP→HTTPS redirect, plaintext-to-TLS rejection, Basic-auth rejection, and non-loopback plain HTTP refusal.
- [ ] Check update-check disabled by default, no default credentials, file modes, no world-readable secrets, doctor checks, and canary scans.
- [ ] Run source static no-insecure scan and preserve full report.

### VP6 — Resilience, Chaos, Disk-Full, Clock, and Partition Tests

**Gates:** `G-D08`, M13 required tests, supporting `G-C19`

- [ ] Re-run real tmpfs disk-full tests for service, backup, retention, SQLite integrity, health, recovery, and low-disk alert firing.
- [ ] Test job interruption/restart/lease recovery and duplicate-run prevention during disk/DB failures.
- [ ] Test clock skew/time handling at OS level where feasible.
- [ ] Run network partition/outage/reconnect/TTL/accounting resilience scenarios.
- [ ] Run independent-hypervisor multi-VM chaos if required by confirmed matrix; otherwise record limitation.
- [ ] Run Agent crash/stop survival, CP outage, DB crash, and remote update/systemd activation scenarios in independent environments where required.
- [ ] Document exact chaos scope and limitations.

### VP7 — Final Regression and Evidence Refresh

- [ ] Re-run all applicable suites after last code/docs change.
- [ ] Rebuild final artifacts from final clean commit.
- [ ] Run two independent builds; compare hashes, manifest, and tar contents.
- [ ] Verify SBOM, dependency inventory, Core hash/version, signatures, and absence of secrets.
- [ ] Refresh `research/m13-evidence/final-verification/` and `research/m13-*.md` with exact labels and evidence links.
- [ ] Preserve historical evidence without modification.
- [ ] Clean up all disposable resources.
- [ ] Confirm clean working tree and unchanged tags.

## Phase 3 — Release Engineering, Documentation, and Sign-Off

### Production Signing Ceremony (`G-D10`)

- [ ] Freeze code/docs; commit final source; confirm clean tree.
- [ ] Owner generates and custodies production signing key offline; verify key never enters repo/logs/evidence.
- [ ] Run two clean reproducible builds with `implementation/scripts/release-build.ps1` or `.sh`; require zero artifact differences.
- [ ] Produce signed manifest, `SHA256SUMS`, SBOM, dependency inventory, pinned Core metadata, and release notes.
- [ ] Verify tamper/unsigned/wrong-key rejection and offline signed install/upgrade/rollback/uninstall with production public key.
- [ ] Record ceremony record with source commit, artifact hashes, public-key fingerprint, custody reference, operator/owner, date, and verification results.
- [ ] Publish trust root through separate owner-controlled channel.
- [ ] Label disposable-key artifacts as rehearsal only until ceremony is complete.

### Documentation and Known Limitations (`G-D12`)

- [ ] Update `implementation/docs/platform-support.md`.
- [ ] Update `implementation/docs/known-limitations.md` and remove only genuinely fixed limitations.
- [ ] Update `implementation/docs/security-runbook.md`.
- [ ] Update `implementation/docs/key-custody-and-dr.md`.
- [ ] Update `implementation/docs/storage-and-retention.md`.
- [ ] Update `implementation/docs/release-ceremony.md`.
- [ ] Update `implementation/docs/release-notes-m13.md`.
- [ ] Update `implementation/docs/upgrade-and-rollback.md`.
- [ ] Update `implementation/docs/backup-and-recovery.md`.
- [ ] Update `implementation/docs/release-artifacts.md`.
- [ ] Update `implementation/docs/standalone-installation.md`.
- [ ] Update API/OpenAPI and CLI docs for WP1–WP5.
- [ ] Update `architecture/implementation/gate-matrix.md` section 10 and relevant gate rows.
- [ ] Update threat model and security implementation plan for new features.
- [ ] Record all waivers/accepted risks in the owner-approved register.

### Owner Sign-Offs (`G-D02`, `G-D09`, `G-D12`)

- [ ] Complete and sign `research/m13-documentation-signoff-checklist.md`.
- [ ] Complete and sign `research/m13-mcpr-acceptance-record.md`.
- [ ] Sign accepted-risk register and residual key-loss risk acknowledgement.
- [ ] Sign any platform, pen-test, scope, or capacity waiver.
- [ ] Sign production ceremony record.
- [ ] If any signature is absent, keep the corresponding gate `NOT VERIFIED`/`BLOCKED`.

## Phase 4 — Final Report and Closure

- [ ] Update gate matrix with final real evidence and exact labels.
- [ ] Archive final evidence and artifact metadata.
- [ ] Verify disposable resources are removed.
- [ ] Verify no VPS/production access, no production secrets, no unauthorized push/tag/release.
- [ ] Report implementation summary and source commits.
- [ ] Report defects found/fixed/open with severity/status.
- [ ] Report platform/distro/arch matrix with real results.
- [ ] Report performance targets/measured results/limitations.
- [ ] Report security findings, remediation, independent pen-test status.
- [ ] Report backup/restore/DR/upgrade/rollback/chaos/disk-full results.
- [ ] Report release artifacts, hashes, signatures, SBOM, provenance, ceremony status.
- [ ] Report Git state: branch, HEAD, clean/dirty, ahead/behind, tags, push/release status.
- [ ] Confirm no VPS/production access, cleanup complete, and no unauthorized publication.
- [ ] Issue separate exact status lines for M13 and release readiness.

## Definition of Done Checklist

- [ ] `G-B21` / `PANEL-14` P1 minimal channel implemented/tested or explicitly waived.
- [ ] Step-up re-auth implemented/tested or explicitly waived.
- [ ] `cert_renew` active/default-seeded; ACME DNS-01 and panel TLS/redirect decisions implemented/verified or documented/waived.
- [ ] Audit/security/usage/rollup retention implemented/audited; low-disk and retention disk-full verified.
- [ ] Full master-key rotation/rewrap drill succeeds on real SQLite and PostgreSQL data.
- [ ] `F-04` and `F-14` scope resolved by implementation or explicit owner waiver.
- [ ] Confirmed distro/arch matrix passes on real environments or unavailable platforms have owner waiver.
- [ ] Independent pen-test performed/resolved or `G-D06` remains `NOT VERIFIED` with waiver.
- [ ] Proxy/load/soak/chaos/DR/upgrade evidence complete or explicitly accepted.
- [ ] Fresh-install posture/TLS/port/redirect scan passes with Core/masquerade/hopping enabled.
- [ ] Production signing ceremony complete; final artifacts reproducible/signed/verifiable.
- [ ] Docs/runbooks/known limitations/OpenAPI/SBOM/release notes current; owner sign-offs signed.
- [ ] Final full regression passes; evidence archived; resources cleaned; tree clean; tags unchanged.
