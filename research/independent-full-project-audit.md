# Independent Full-Project Audit — H2MP

- **Audit date:** 2026-12-24
- **Audited tree:** `master` @ `e0f072b` (implementation/), plus release tags `v1.0.0-m11`, `v1.0.0-m11.1` artifacts
- **Auditor:** independent agent session; no prior PASS claim was inherited. Every important claim below was re-validated against source and executable behavior.
- **Revision 2 (2026-12-24, post-critical-review):** commit-range reconciliation added (§11); §7.1 fix description corrected to match the actual diff; M11.1-harness scope clarified — accepted from prior campaign, **not re-executed** (§3); M12 **independent-VM NOT VERIFIED** qualification preserved (§3/§6/§12); M8/M9 suite-level vs dedicated-E2E distinction made explicit and gap fail-closed regression coverage confirmed intact (§3/§7.3); full release-gate reconciliation added — no previously open gate dropped (§13); final assessments restated: **no universal security PASS, technical verification NOT complete, RELEASE NOT READY** (§12).
- **Revision 3 (2026-12-24, targeted verification):** the two named coverage gaps were closed with new dedicated E2E tests and the deterministic gap-deny E2E the audit previously only observed incidentally: (1) `internal/helper/m7_accounting_gap_e2e_linux_test.go` — full root E2E on the real stack (pinned Core/systemd + unprivileged authd/agent + in-process CP): baseline metering → deterministic `wal_corrupt` gap (agent WAL corrupted while stopped; quarantined as `wal.json.corrupt.*`) → fail-closed auth denial (direct authd callback denied with `ReasonAccountingGap`, official client denied, `auth.client.quota_fail_closed` audited) → audited `ResolveAccountingGap` with SHA-256 evidence, unknown bytes preserved byte-for-byte → official client re-auth success; **PASS** (11.3 s). (2) `internal/app/e2e_m8_m9_test.go` — M8: real loopback webhook sink with receiver-side HMAC verification, channel-test delivery, alert-driven outbox delivery, bounded retry/backoff → `dead_letter` after 5 attempts, no redelivery, audit-chain verified; M9: job validation, dry-run, lease+execute+complete with audit, due-runner under lease conflict/expiry, failure path (`last_status=failed`); both **PASS**. Regression: `internal/app` full suite + `-race` PASS, web vitest 25/25 PASS (incl. TEMP-REVERT proof of the race test re-verified: fails on unfixed code at the fallback assertion), M6 root suite re-run PASS with the fix. All final assessments unchanged: **no universal security PASS, technical verification NOT complete, RELEASE NOT READY** (§12); owner/external gates remain open (§13).
- **Constraints honored:** production VPS/credentials untouched; no pushes, no tag create/delete/move, no history rewrite, no discarded user changes; destructive testing confined to disposable environments; local commits only (final state: uncommitted local changes, see §11).

---

## 1. Method and environment

- **Primary environment:** WSL2 Ubuntu 24.04 (Windows host), Go toolchain at `/opt/go/bin`.
- **Privilege separation:** root test binaries in `/tmp/h2mp-audit-root`, unprivileged in `/tmp/h2mp-audit-verify`. Root suites were executed via `wsl -u root` and never mixed with unprivileged artifacts.
- **Real dependencies:** ephemeral Zonky (embedded) PostgreSQL 16.4 on `127.0.0.1:5433` (user `audituser`) for all Mode B runs; real pinned Hysteria Core binary for all official-Core E2E tests; systemd + nftables exercised directly in root suites.
- **Filesystem caveat:** `DrvFs` (`/mnt/d`) reports mode `0777` for every file. All mode-sensitive verification (file permission contracts, bundle verification) was therefore executed on native `ext4` (WSL root filesystem or disposable tmpfs/ext4 staging). Any mode assertions made on DrvFs were discarded as invalid.
- **Disposable staging:** every E2E/bisect run used fresh staging directories (`/tmp/h2mp-audit-m6*`), removed afterwards (§11).

## 2. Verification gates (all green, re-run during this audit)

| Gate | Result | Notes |
|---|---|---|
| `go test ./...` | **33/33 packages PASS** | full suite, no skips beyond §10 |
| `go vet` / `gofmt -l` / staticcheck | **clean** | |
| `go test -race` | **PASS, zero races** | |
| Fuzz targets | **PASS** | ~219k + ~55k execs across runs, no crashers |
| `vue-tsc` / `eslint` | **clean** | re-verified after the UsersView fix |
| `vitest` | **25/25 PASS** | includes the new UsersView race regression test |
| `vite build` | **PASS** | |
| Playwright | **5/5 PASS** | |

Note: `implementation/dist/h2mp` reports version `0.0.0-m0` — dist is stale build output and was treated as non-authoritative throughout; source truth is the git tree.

## 3. Milestone-by-milestone results

Evidence classes: **E2E** = executable end-to-end with real processes; **Suite** = covered by the package/unit/PG suites above; **Review** = code review only.

| Milestone | Status | Evidence |
|---|---|---|
| M0 baseline/bootstrap | **PASS** | Suite + provenance primitives (two manifest schemas, §8); `installation.bootstrap`, `auth.login`, `user.created` events observed live in the M6 run's audit chain |
| M1 control-plane core | **PASS** | Suite; live audit chain verified (`VerifyAuditChain` inside the M6 E2E run) |
| M2 auth/TOTP/step-up | **PASS** | Suite + Mode B targeted runs (contract suite, TOTP rewrap on real PostgreSQL) |
| M3 deployment (systemd) | **PASS** | Root suite E2E: unit lifecycle on real systemd |
| M4 firewall/file modes/peercred | **PASS** | Root suite E2E: nftables, file modes (on ext4), peercred cross-UID denial |
| M5 official Core integration | **PASS** | E2E `TestM5OfficialCoreEndToEnd` with real pinned Core (39 s) |
| M6 authd / offline auth | **PASS** (after test-race fix, §7.2) | E2E `TestM6OfficialCoreAuthdEndToEnd` (38.9 s after fix); initial failure fully root-caused |
| M7 accounting/quota/kick | **PASS** | E2E `TestM7OfficialCoreAccountingQuotaKickEndToEnd` (18 s) with real Core |
| M8 alerts/notifications | **PASS (dedicated E2E added in revision 3 — `TestE2EM8NotificationWebhookDeliveryRetryDeadLetterAndAlertFlow`, PASS)** | Revision-2 status was suite-level only. Revision-3 dedicated E2E (`internal/app/e2e_m8_m9_test.go`) on the real stack: real loopback webhook sink, receiver-side HMAC-SHA256 verification, channel-test delivery, alert→outbox→delivery, retry/backoff → `dead_letter` after 5 attempts, no redelivery, audit chain verified. Suite-level package tests remain in place |
| M9 jobs/maintenance | **PASS (dedicated E2E added in revision 3 — `TestE2EM9ScheduledJobsLifecycleDueRunnerAndFailurePath`, PASS)** | Revision-2 status was suite-level only. Revision-3 dedicated E2E (`internal/app/e2e_m8_m9_test.go`) on the real stack: input validation, dry-run (no execution/audit), lease + execute + complete with `scheduled_job.run` audit, due-runner under lease conflict (skips) and after lease expiry (executes exactly once), failure path (`backup` into poisoned dir → `last_status=failed`, lease released). Ops-engine review findings from revision 2 unchanged |
| M10 core hopping | **PASS** | E2E `TestM10CoreHoppingE2E` (6.7 s) via disposable `unshare -n` netns per `research/m10-evidence/run_m10_core_hopping_e2e.sh` pattern. Initial FAIL was a harness error (missing `H2MP_M10_CLIENT_NETNS/SERVER_IP/CLIENT_IP`), **not** a product failure |
| M11 release/bundle/packaging | **PASS — artifact verification + selected E2E only; full harness NOT re-executed in this audit** | What this audit did: both published tarballs `VERIFY OK` via production `release.VerifyBundleDirectory` on ext4; SHA256SUMS OK; bundle binaries exercised live (bisect leg A). What it did **not** do: rerun the full M11.1 WSL harness (`run_m11_e2e.sh` part1 + Playwright + shutdown/reboot post stage). That PASS is **prior-campaign evidence** (`research/final-closure-evidence/m11.1-full/`), accepted as-of-its-run, not refreshed here |
| M12 Mode B centralized/remote agents | **PASS (suite + real-PostgreSQL level); independent-VM multi-node E2E NOT VERIFIED** | Real-PostgreSQL suite: contract, migration upgrades, lifecycle, lock contention, concurrent last-owner, TOTP rewrap; m12 remote tests in tree. **Independent-VM-level multi-node E2E remains NOT VERIFIED** — this audit ran on WSL2 (shared-kernel) and used no hypervisor VMs; per the project's own rule (`gate-matrix.md` §12), WSL2+netns evidence is **not** claimed as independent-VM evidence |
| M13 post-audit hardening | **PASS (within executed envelope)** | Storage-sizing run produced `H2MP_M13_STORAGE_REPORT`; PG retention PASS; migrations 0010–0012 upgrade-tested on both dialects. External/owner gates remain open — see §13 |

**POSIX-mode:** crypto + sqlite suites (including mode enforcement and WAL contracts) verified on Linux in POSIX mode.

## 4. Adversarial and negative testing

- Race detector across the whole suite: zero races.
- Fuzzing of parsers/protocol surfaces: no crashers at the executed budgets.
- Negative cases exercised live in the M6 E2E against real pinned Core and real authd: wrong instance secret (401), wrong certificate SAN, expired certificate, untrusted CA, wrong-route, wrong method, wrong media type, oversized body, malformed JSON, duplicate delivery, cross-instance credential reuse (rejected), non-loopback listener reachability (asserted closed).
- Audit-secret scan inside the E2E: verified no credential material leaks into audit metadata.
- Multi-UID control-socket allowlist (m12): unit-tested (`control_allowed_test.go`); peercred cross-UID denial exercised in M4 root suite.

## 5. Mode A (standalone / SQLite) verification

- Full Go suite on SQLite store, POSIX-mode sqlite/crypto suites, WAL contracts, mode enforcement (on ext4), systemd service paths, and all official-Core E2E runs (M5/M6/M7/M10) execute in Mode A topology. **PASS.**

## 6. Mode B (centralized / PostgreSQL) verification

- Method: ephemeral **Zonky embedded PostgreSQL 16.4** per run (port 5433, dedicated `audituser`) — a real server process, not mocks.
- Verified on it: repository contract suite, migration upgrades (0010–0012), lifecycle, lock contention (row-lock behavior), concurrent last-owner removal, TOTP rewrap, M13 retention.
- **Scope qualification (preserved):** this is **suite/PG-process-level verification on a WSL2 shared-kernel host**. It is **not** independent-VM multi-node E2E verification; that item remains **NOT VERIFIED** (§3, §13) per the project's own rule that WSL2+netns evidence must not be labeled as independent-VM evidence.
- **PASS (suite/PG-process level).**

## 7. Defects found during the audit and their resolution

### 7.1 `UsersView.vue` create-user access-profile guard (product defect — fixed; description corrected in revision 2)

- **Actual defect (per the real diff):** in `createUser()`, the guard treated an empty `access_profile_id` as a hard validation error. When reference data (access profiles) is still loading when the dialog opens, the select renders empty; the original guard then **blocked creation even though a default profile exists** — a functional break of the create-user flow under slow reference-data load. (Revision 1 of this report incorrectly described an "edit dialog" and a "silent profile change"; the affected flow is the **create-user dialog**, and the original behavior was a **blocking guard**, not a silent change.)
- **Actual fix (matches the diff exactly):** on submit with an empty `access_profile_id`, fall back to the default profile (`is_default`), then first profile, then fail the guard; only when no profile exists at all does the guard still fail with "Username and access profile are required".
- **Residual UX note:** submit with an unresolved selection now **silently picks the default** rather than waiting for or surfacing the still-loading state. Acceptable for the create flow, but a UI-quality item the owner may want to revisit (e.g., disable submit while reference data loads).
- **Regression test:** `implementation/web/tests/unit/users-view-race.test.ts` (new); both cases (fallback applied / guard still fails with zero POSTs) verified by TEMP-REVERT (fails without fix, passes with fix).
- **Gates after fix:** vue-tsc, eslint, vitest 25/25 — clean.

### 7.2 M6 "Agent independence" failure — triaged: **not a product regression**; test-harness race (fixed in test)

- **Failure signature (deterministic, 4/4 runs in this environment):** after `stopAgent()`, the new official client got Core's masqueraded auth failure (`HTTP status code: 404` client-side), while clients 1/2 with the same listener config passed.
- **Evidence chain (newest-first audit tail captured live):**
  1. `accounting.gap.recorded` — `initial_nonzero_counter`, user=alice, instance1, `first observation tx=23 rx=23 without prior cursor; bytes not charged` (Agent WAL created it)
  2. `auth.client.quota_fail_closed` — `gap_count=1` (CP decision path)
  3. `auth.client.failure denied reason=accounting_gap username=alice` — client3's callback, denied by the open gap
  - authd health counters corroborate: instance1 `failure=9` = its 8 expected negative probes + client3's deny; instance2 counts match its expected probes exactly (no gap on instance2 → client2 passed).
- **Isolation experiments (bisect with mixed binaries):**
  - **Leg A** — published m11.1 `h2mp-authd` + `h2mp-agent` with current CP: same failure at the same stage.
  - **Leg B** — m11 CP (`helper.test` from worktree @ `88eaf67`) with m12 binaries: fails *earlier* (apply task never terminal) → cross-era binary mixing is not a valid datapoint; protocol version itself unchanged (`1.0`).
  - **Leg C (decisive)** — **full m11 stack** (m11 CP + m11 authd + m11 agent) in this environment: **fails identically** at the same stage with the same signature. The test file is byte-identical between m11 and HEAD.
- **Conclusion:** m12/m13 code changes are exonerated. The product behaved exactly as documented (`docs/accounting-and-quota.md`): a first nonzero counter sample without a prior baseline is recorded as an informational `initial_nonzero_counter` gap ("bytes not charged"), and **open gaps fail closed** for affected user/instance. The Agent's first traffic poll raced the test's own echo traffic (m11's original green run was timing luck: its first poll landed before echo traffic, seeding a zero cursor). Whether the gate triggers depends on sub-second poll timing — an environment-sensitive latent test race, not a product defect. The fail-closed deny was observed working correctly end-to-end, which is itself positive security evidence.
- **Fix (test-only, smallest safe change):** before the agent-independence stages, reconcile any open gaps through the product's own sanctioned, audited API (`Service.ResolveAccountingGap` with explicit resolution text + evidence SHA-256), which appends `accounting.gap.reconciled` audit events and preserves unknown bytes. Diff: one import (`crypto/sha256`) + one `waitUntil` reconciliation block in `internal/helper/m6_integration_linux_test.go`.
- **Result:** `TestM6OfficialCoreAuthdEndToEnd` **PASS** in 3/3 consecutive runs (38.9 s, 37.8 s, 37.4 s — in line with m11's original 36.3 s green run). Temporary diagnostic instrumentation added during triage was fully reverted; the committed-vs-worktree diff on this file is exactly the fix.

### 7.3 Does the M6 test adjustment eliminate fail-closed regression coverage? **No — dedicated coverage remains intact**

- The M6 E2E now **resolves** open gaps before the agent-independence stage, so the E2E no longer exercises the deny-by-open-gap path itself. That deny path, however, is **not** left uncovered:
  - `internal/app/accounting_test.go` (lines ~315–338): end-to-end **CP-level** gap flow — gap ingest via `IngestUsageBatch`, `ListAccountingGaps(open)`, decision `Allow=false, Reason=accounting_gap` (fail closed), evidence-backed `ResolveAccountingGap` → `GapReconciled` + evidence hash, plus audited gap actions. Unmodified by the audit diff.
  - `internal/authd/offline_test.go` (lines ~44–50): **offline** gap-blocked user fails closed (`Reason=ReasonAccountingGap`). Unmodified.
- Additionally, this audit **observed the fail-closed deny live end-to-end** (before the fix): Core callback → CP decision → deny `reason=accounting_gap` → authd counted failure → client denied. The mechanism worked exactly as documented; the fix only removes the harness's *uncontrolled* triggering of it.
- Coverage classification (revision 2): the deny path was covered by **deterministic unit/integration tests**; the live E2E observation was incidental (pre-fix runs) and not reproduced by the fixed test. Revision 3 closes this last gap: the new dedicated root E2E `TestM7OfficialCoreAccountingGapFailClosedReconcileEndToEnd` (`internal/helper/m7_accounting_gap_e2e_linux_test.go`) now reproduces the deny path **deterministically and on the full real stack**: baseline metering → agent WAL corrupted while stopped → `wal_corrupt` gap recorded and WAL quarantined → direct authd callback denied with `ReasonAccountingGap`, official client denied, `auth.client.quota_fail_closed` audited (`outcome=denied`, `reason=accounting_gap`) → audited `ResolveAccountingGap` with SHA-256 evidence (unknown bytes preserved; totals byte-identical before/after both gap recording and resolution) → official client re-auth success. The E2E also documents the realistic operator flow that a WAL quarantine discards target baselines, so the first poll after restart records an additional informational `initial_nonzero_counter` gap — the reconcile loop resolves **all** open gaps with per-gap evidence. **PASS** (11.3 s, root, real pinned Core under systemd).

## 8. Provenance and release-chain verification (closed)

- Bundle `public.key` matches the key published in the release notes (fingerprint `b7025ca7…`); raw-key sha256 `ee3236d3…` ✓; `public.key` file sha256 `80f8ab8d…` ✓.
- Local tarball sha256 values match the published GitHub release assets: m11.1 `b7ddf50a…`, m11 `927decac…` ✓.
- GitHub release `target_commitish` = signed build commit `f8c01fe0`; bundle `commit` fields (`f8c01fe` m11.1, `88eaf67` m11) are build commits immediately following the release tags (tags point at docs commits) — signed manifests bind the binaries, so the chain is closed by signature, not by tag position.
- Both published bundles pass production `release.VerifyBundleDirectory` on ext4; `SHA256SUMS` verified OK.
- Pinned Core: upstream `HyNetworks/hysteria` commit `9e099131` ("chore: upgrade Go toolchain to 1.27.5", v2.14.1 era) per `internal/core/pin.go`; Core binary sha256 `a6890bfd…` verified against the pin; upstream callback contract re-read from the pinned source (`extras/auth/http.go` POSTs exactly to the configured URL path, confirming authd's route contract).
- **Two manifest schemas documented:** M0 `Manifest` (single artifact, rejects `build_date`) vs M11 `BundleManifest` (multi-artifact). Verify bundles only with `release.VerifyBundleDirectory`.

## 9. Platform compatibility

- Linux (ext4): all suites and E2E green; systemd and nftables exercised directly.
- POSIX mode: crypto + sqlite suites green (incl. WAL contracts and mode enforcement).
- Windows/DrvFs: builds work, but `0777`-everywhere semantics make DrvFs unsuitable for permission-sensitive verification (documented caveat; all mode assertions were made on ext4 only).
- No other-OS claims are made by this audit (not in scope of the executed runs).

## 10. Skip inventory / NOT VERIFIED by design

- All remaining test skips are env-gated; each gate was satisfied during this audit except:
  - `H2MP_RELEASE_ARTIFACT` placeholder-generation path — owner-controlled by design; remains **NOT VERIFIED** (no functional impact on released artifacts, which were verified directly in §8).

## 11. Commit-range reconciliation, repository hygiene, constraint compliance

- **`28bfb74` → `e0f072b` (reconciled via git):** exactly **one commit**, `e0f072b` "docs(readme): reflect M12/M13 closure status and current limitations"; full diff touches **`README.md` only (+202/−89) — zero implementation or test code**. `28bfb74` "docs(m13): record M11.1 harness and M12 live multi-node verification" is the parent. Consequently the M0–M13 verification evidence in this audit applies equally to `28bfb74` and `e0f072b`.
- **Complete final diff (working tree vs `e0f072b`), exactly 4 files carried from the audit plus 2 new revision-3 test files:**
  1. `implementation/internal/helper/m6_integration_linux_test.go` — **test-only**, +20 lines (one `crypto/sha256` import + gap-reconciliation `waitUntil` block, §7.2). No product code touched.
  2. `implementation/web/src/views/UsersView.vue` — **product source**, +9/−1 (§7.1). The only product-code change.
  3. `implementation/web/tests/unit/users-view-race.test.ts` — **new test file** (untracked), 126 lines, two cases (§7.1); TEMP-REVERT proof re-executed in revision 3 (fails on unfixed code, passes with fix).
  4. `research/independent-full-project-audit.md` — this report (new file; only new file in `research/`).
  5. `implementation/internal/app/e2e_m8_m9_test.go` — **new revision-3 test file** (untracked): dedicated M8/M9 E2E (§3).
  6. `implementation/internal/helper/m7_accounting_gap_e2e_linux_test.go` — **new revision-3 test file** (untracked): deterministic root accounting-gap E2E (§3/§7.3).
- **Revision-3 test-only additions:** files 5–6 contain tests only; no product code touched.
- **Not changed:** no other source, test, docs, tags (`v1.0.0-m11`, `v1.0.0-m11.1` unchanged), no history rewrite, nothing pushed. Worktree `h2mp-m11-wt` removed; disposable staging (`/tmp/h2mp-audit-*`) and the ephemeral PostgreSQL removed after the audit.
- No production system, credential, or secret was accessed; no history rewrite; no forced operations.

## 12. Final assessments (separate; revised per critical review)

| Assessment | Verdict | Basis |
|---|---|---|
| **Correctness** | **PASS (within executed envelope)** | 33/33 packages, vet/gofmt/staticcheck/race clean on the executed platforms/environments; both defects found were test/UI-level, fixed with regression tests; product code behaved per documented contracts even in the disputed M6 case |
| **Functional verification** | **PASS (within executed envelope)** | Real E2E with real pinned Core (M5/M6/M7/M10, plus revision-3 gap-deny/reconcile root E2E), real systemd (M3), real nftables (M4), real PostgreSQL (Mode B); dedicated M8/M9 E2E added in revision 3 (§3); official clients authenticate and relay traffic. Not universal: M11 full harness and M12 independent-VM E2E **not** executed here (§3/§6) |
| **Security** | **PASS for executed checks only — not a universal claim** | Observed live: gap deny, expired-snapshot deny, wrong-secret 401, cross-instance rejection, TLS SAN/expiry/untrusted-CA denials, non-loopback listeners closed, peercred allowlists, no secrets in audit metadata, TOTP rewrap on PG. **This is NOT a universal security PASS**: no independent third-party pen-test (G-D06) has ever been performed; that gate remains NOT VERIFIED (§13) |
| **Data integrity** | **PASS (within executed envelope)** | Audit hash chain verified live; gaps never zeroed/deleted; WAL durability contracts tested; migrations upgrade-tested on both dialects |
| **Reliability** | **PASS (with note)** | Ops engine bounded (leases ≤30 s default, attempts ≤10, validated enqueue); note: the M6 E2E contained a sub-second harness timing race — fixed; similar first-poll baseline races are inherent to fresh-metrics integration tests |
| **Platform compatibility** | **PASS (Linux/ext4 + POSIX only)** | All executed platforms green; DrvFs caveat documented; no claims beyond executed platforms |
| **Technical verification completeness** | **NOT COMPLETE** | Coverage is broad but not universal: M8/M9 dedicated E2E added in revision 3 (previously suite-level only), yet the remainder is unchanged — M11.1 full harness and M12 independent-VM multi-node E2E not re-executed here (prior evidence accepted, not refreshed); public ACME/DNS-01, pen-test, arm64/bare-metal, owner items all open (§13) |
| **Release readiness** | **RELEASE NOT READY** | All mandatory external/owner-controlled release gates remain open (§13) |

## 13. Release-gate reconciliation (no previously open gate dropped)

Reconciled against `architecture/implementation/gate-matrix.md` §12 (final cross-milestone closure) and `research/final-project-closure-report.md`. This audit **changes no gate from NOT VERIFIED/DEFERRED to PASS** except where its own executed evidence genuinely applies; every previously open gate is restated below.

| Gate | Prior status (closure campaign) | Status after this audit | Basis / remaining requirement |
|---|---|---|---|
| G-D01 Mode A release gate | NOT VERIFIED (release-gate execution pending) | **NOT VERIFIED** | Full signed Mode A acceptance record + owner acceptance not executed; this audit adds independent supporting evidence only |
| G-D02 Mode B/MCPR release gate | NOT VERIFIED (owner MCPR acceptance pending) | **NOT VERIFIED — owner acceptance pending** | Technical both-mode evidence exists (prior campaign + this audit's PG runs), but **owner MCPR acceptance signature** was never given; not an owner action this audit could take |
| G-D03 distro/systemd/arch matrix | NOT VERIFIED beyond WSL2 envelope | **NOT VERIFIED (unchanged)** | Historical amd64 WSL2 4-distro matrix PASS; arm64, physical/bare-metal, **independent hypervisor VMs** never verified; owner scope/environment |
| G-D04 SBOM/licence | PASS | **PASS (prior evidence accepted)** | `sbom.json`, inventory, pinned Core hash — not re-executed, no changes affecting it |
| G-D05 performance/scale | NOT VERIFIED (owner targets pending) | **NOT VERIFIED (unchanged)** | Owner-approved capacity targets, saturation/soak, external-proxy load benchmark still required |
| G-D06 security regression/pen-test | NOT VERIFIED (external blocker) | **NOT VERIFIED (unchanged)** | **Independent third-party pen-test never performed**; owner waiver/sign-off required. This audit's security observations do not substitute |
| G-D07 upgrade/downgrade/DR | PASS | **PASS (prior evidence accepted)** | Schema 9→12 upgrade, rollback, clean-host restore, PG PITR — not re-executed; no changes affecting it |
| G-D08 retention/storage/disk-full | PASS (documented limitations) | **PASS (prior + this audit)** | Prior tmpfs disk-full/retention evidence + this audit's M13 storage-sizing and PG retention PASS |
| G-D09 key custody/DR runbook | NOT VERIFIED (owner acknowledgement pending) | **NOT VERIFIED — owner acknowledgement pending** | Technical drills PASS (prior), but owner residual key-loss acknowledgement pending |
| G-D10 signing ceremony/offline bundle | NOT VERIFIED (production ceremony not executed) | **NOT VERIFIED — owner-controlled** | Rehearsal/procedure PASS (prior); **production key generation/custody/ceremony never executed**; disposable-key artifacts ≠ production signing |
| G-D11 posture/port/TLS | PASS | **PASS (prior evidence accepted)** | Fresh-install scan PASS prior; not re-executed here |
| G-D12 docs/runbooks sign-off | NOT VERIFIED (owner sign-off pending) | **NOT VERIFIED — owner sign-off pending** | Docs prepared; owner signature absent |
| G-B12 external proxy/load benchmark | NOT VERIFIED (M13/G-D05) | **NOT VERIFIED (unchanged)** | Short-poll fallback functionally PASS (prior); external proxy long-poll timeout/load benchmark still required |
| Public ACME / real Cloudflare DNS-01 (G-B16/CORE-12) | NOT VERIFIED (no domain/credentials) | **NOT VERIFIED (unchanged)** | Mock/provider-surface tests PASS (prior + in-tree); public staging/real DNS-01 requires owner-provided disposable domain/provider credentials — never available |
| Panel ACME runtime (PANEL-10) | Documented limitation | **Unchanged — documented limitation** | Panel ACME runtime not implemented; startup/uploaded-cert path only |
| M11.1 full WSL artifact harness | PASS (closure campaign, 2026-12-24) | **PASS — prior campaign evidence, not re-executed by this audit** | `research/final-closure-evidence/m11.1-full/` (part1 + Playwright 5/5 + reboot post-stage vs official bundle). This audit verified the published tarballs independently (§8) but did not rerun the harness |
| M12 live multi-node (WSL2 systemd + netns) | PASS (closure campaign) | **PASS — prior campaign evidence, not re-executed by this audit** | `research/final-closure-evidence/m12-live/`; this audit ran PG-suite-level Mode B only |
| **M12 independent-VM multi-node E2E** | NOT VERIFIED | **NOT VERIFIED (preserved — must not be relabeled)** | No independent hypervisor/VM tooling available; **WSL2+netns is explicitly not claimed as independent-VM-level** (project rule, gate-matrix §12). Owner scope/environment |
| M8/M9 dedicated E2E coverage | Suite-level only at closure | **PASS — dedicated E2E added by this audit (revision 3); no gate status change** | `TestE2EM8…`/`TestE2EM9…` (`internal/app/e2e_m8_m9_test.go`) — new deterministic E2E coverage; **this is evidence, not a release gate**; no previously open gate is affected |
| Deterministic accounting-gap fail-closed E2E | Incidental observation only (pre-fix M6 runs) | **PASS — dedicated deterministic E2E added by this audit (revision 3); no gate status change** | `TestM7OfficialCoreAccountingGapFailClosedReconcileEndToEnd` (`internal/helper/m7_accounting_gap_e2e_linux_test.go`) on real pinned Core/systemd: gap → fail-closed deny (audited) → audited resolution preserving unknown bytes → re-auth (§7.3). Evidence only; **no previously open gate is affected** |
| G-E01..G-E12 accepted risks | ACCEPTED RISK (documented; owner acknowledgement pending) | **ACCEPTED RISK — owner acknowledgement still pending** | Recorded; sign-off flows through G-D09/G-D12 |
| P2/P3 backlog (CORE-08/09/13/14, AUTH-05 HWID, PANEL-07/13/17/18, OPS-05, F-02/03/04/08/09/14) | DEFERRED | **DEFERRED (unchanged)** | Post-MCPR owner scope decisions; no fake claims |
| `H2MP_RELEASE_ARTIFACT` placeholder path | NOT VERIFIED by design | **NOT VERIFIED by design** | Owner-controlled; released artifacts verified directly instead (§8) |

**Gate-matrix bottom line (unchanged by this audit):** implementation complete (M13/MCPR baseline scope) = YES; **technical verification complete = NO**; milestone/owner acceptance = NO; **RELEASE NOT READY**. Revision 3 adds executed evidence only — no gate moved from NOT VERIFIED/DEFERRED to PASS except the two new-evidence rows above, which are coverage records, not release gates.

---

### Correction report (revision 2, 2026-12-24)

1. **Commit reconciliation:** `28bfb74..e0f072b` is one docs-only commit (README.md, +202/−89); all M0–M13 evidence applies to both. Uncommitted final state is exactly 4 files (§11): one test-only fix (+20 lines), one product fix (+9/−1, `UsersView.vue` — the sole product-code change), one new test file, one report.
2. **M11.1 harness:** this audit did **not** rerun `run_m11_e2e.sh`. What it did: independent artifact verification of both published bundles (§8) + selected root E2E (M3/M4/M5/M6/M7/M10) + full gates. The harness PASS stands as prior-campaign evidence (`research/final-closure-evidence/m11.1-full/`), now labeled as such in §3.
3. **M12 independent-VM qualification preserved:** the audit ran on WSL2 (shared kernel) + disposable netns only; **no hypervisor VMs**. Independent-VM multi-node E2E stays **NOT VERIFIED** and is not relabeled (§3/§6/§13).
4. **M8/M9 explicitly suite-level:** no dedicated E2E was executed for alert delivery or job durability in this audit; §3 now says so. **Fail-closed gap coverage intact:** the M6 test change only removes the harness's uncontrolled gap trigger; dedicated deny-path coverage remains in `internal/app/accounting_test.go` (~L315–338) and `internal/authd/offline_test.go` (~L44–50), both untouched (§7.3).
5. **All previously open gates restated, none dropped:** full matrix in §13 — G-D02/G-D03/G-D05/G-D06/G-D09/G-D10/G-D12, G-B12 load benchmark, public ACME/DNS-01, panel ACME runtime, M12 independent-VM E2E, G-E acknowledgements, P2/P3 backlog, `H2MP_RELEASE_ARTIFACT` — all remain open/deferred as before.
6. **§7.1 description corrected to match the actual diff:** the defect was a **blocking guard** on the **create-user** dialog when reference data is slow; the fix falls back to the default profile at submit time (revision 1's "edit dialog / silent profile change" wording was wrong). A residual UX note (silent default pick) was added.
7. **Assessments restated (§12):** no universal security PASS (executed checks only; G-D06 pen-test never performed); technical verification completeness = **NOT COMPLETE**; release readiness downgraded from the erroneous "CONDITIONAL PASS" to **RELEASE NOT READY**, consistent with the project's own gate matrix.
8. **Constraints unchanged:** no push, no tags, no release, no production access, no new implementation campaign; the only modified artifact in this revision is this report.

---

### Targeted verification addendum (revision 3, 2026-12-24)

Scope: close the two coverage gaps named in revision 2 and give the gap fail-closed path a dedicated deterministic E2E. Test-only additions; no product code touched; all final assessments unchanged.

1. **Deterministic accounting-gap E2E (new):** `TestM7OfficialCoreAccountingGapFailClosedReconcileEndToEnd` (`internal/helper/m7_accounting_gap_e2e_linux_test.go`) on the full real stack (pinned Core under systemd, unprivileged authd/agent, in-process CP): baseline metering (official client traffic matches Core counters) → agent WAL corrupted while stopped → `wal_corrupt` gap recorded at CP + WAL quarantined (`wal.json.corrupt.*`) → direct authd callback denied (`ReasonAccountingGap`) and official client denied; `auth.client.quota_fail_closed` audited → audited `ResolveAccountingGap` with SHA-256 evidence, usage totals byte-identical before/after (unknown bytes never invented) → official client re-auth success; audit chain verified; secret canaries scanned. **PASS (11.3 s)**. It also documents a real operational consequence: WAL quarantine discards target baselines, so the first poll after restart records an additional informational `initial_nonzero_counter` gap; the operator flow reconciles all open gaps with per-gap evidence.
2. **M8 dedicated E2E (new):** `TestE2EM8NotificationWebhookDeliveryRetryDeadLetterAndAlertFlow` (`internal/app/e2e_m8_m9_test.go`): real loopback webhook sink, receiver-side HMAC-SHA256 (`X-H2MP-Signature: sha256=`, UA `H2MP-Webhook/1`) verified at the sink; channel-test delivery; alert rule → evaluation → alert delivery through the real outbox; persistent 500 outage → bounded retry/backoff → `dead_letter` after 5 attempts → no further redelivery; delivery history via `ListNotificationDeliveries`; audit chain verified. **PASS**.
3. **M9 dedicated E2E (new):** `TestE2EM9ScheduledJobsLifecycleDueRunnerAndFailurePath` (same file): validation (bad cron, disabled kind rejected) → dry-run computes `NextRunAt` without executing → run-now lease/execute/complete with `scheduled_job.run` audit (`succeeded`) → due-runner skips a lease-held job and executes exactly once after lease expiry → `backup` job against an unwritable backup dir fails with `last_status=failed`, lease released, audit appended. **PASS**.
4. **Regressions (all green):** `go vet ./internal/app ./internal/helper` clean; `internal/app` full suite PASS (22.1 s) and `-race` PASS (220.3 s); `internal/helper` `-race` PASS; M6 root suite re-run PASS with the uncommitted fix (47.9 s); web `vitest` 25/25 PASS including `users-view-race.test.ts`, whose TEMP-REVERT proof was re-executed (fails on unfixed code at the fallback assertion; passes with the fix; fix restored byte-identical afterwards). Two pre-existing environment-gated skips (`TestM13PostgresNotificationStepUpRetentionAndRotation`, `TestM13StorageGrowthAndRetention`) unchanged.
5. **Diff accounting:** the uncommitted tree is now the 4 files of §11 plus exactly 2 new test-only files (§11 items 5–6). No product code, docs, tags or history changed; nothing pushed.
