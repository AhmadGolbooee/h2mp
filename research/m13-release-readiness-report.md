# M13 Release Readiness Report

## M13 status and release status

- **M13 status:** `M13 IMPLEMENTED — VERIFICATION INCOMPLETE`
  - Implementation, internal verification, remediation, docs/runbooks, browser E2E,
    both-mode E2E, four-distro amd64 matrix, Mode B PostgreSQL multi-node
    resilience, upgrade/DR, disk-full/storage/benchmarks, posture/TLS/port scan,
    fuzz/scans and SBOM/reproducible signed candidates are complete.
  - Incomplete items are external/owner-controlled: independent third-party
    pen-test (G-D06), arm64/physical/bare-metal or independent-hypervisor VM
    validation (G-D03 scope), production signing key ceremony (G-D10 final
    owner key), owner MCPR/documentation/accepted-risk sign-off (G-D12/G-D02).
- **Release readiness:** `RELEASE NOT READY`
  - The technical release candidate is built, reproducible and verified for the
    documented amd64 WSL2-compatible Linux envelope with documented limitations,
    but original release gates requiring independent pen-test, production
    signing ceremony/owner acceptance, and full platform/arm64 validation are
    not closed. No tag/release was published. If the owner formally accepts
    documented limitations and commissions/waives the external assessment
    under an explicit accepted-risk decision, this becomes a release decision;
    M13 does not self-approve it.

## Gate-by-gate reconciliation (G-D02–G-D12)

| Gate | Status | Evidence / remaining gap |
|---|---|---|
| G-D02 Centralized Mode B/MCPR | **PASS (technical) / owner acceptance pending** | Mode B real PG16.2 + Agent-only node + Core/client E2E, Agent crash/stop survival, second Agent isolation/revocation, resilience outage/reconnect/TTL/accounting, PG backup/restore/PITR, full both-mode acceptance/browser/E2E tests; MCPR owner sign-off record prepared, not signed. |
| G-D03 Distro/systemd/arch matrix | **NOT VERIFIED (scope-limited)** | PASS on amd64 WSL2 systemd Ubuntu 24.04/22.04, Debian 12, Rocky 9 with signed install/upgrade/downgrade/helper/nftables/Core E2E/reboot/purge. arm64, physical/bare-metal and independent external VMs NOT VERIFIED. |
| G-D04 SBOM/licence inventory | **PASS** | Bundle sbom.json/DEPENDENCY-INVENTORY/Core hash+licence traceability, dependency audit/govulncheck/npm audit, provenance/static tests. Personal-use scope recorded; no public redistribution. |
| G-D05 Performance/scale targets | **PASS (campaign-defined envelope)** | Concrete campaign targets defined in performance report from OQ-28 moderate envelope; SQLite/PG heartbeat/poll/usage/API/metrics/authd/login measured and met targets; storage sizing measured. Limitations: sequential single-client, 3.7 GiB WSL host, no saturation/soak/external-proxy load; owner acceptance pending. |
| G-D06 Full security regression + independent pen-test | **NOT VERIFIED** | Internal full suites/race/scans/fuzz/canary/E2E/posture matrix PASS and mapped for all original finding IDs; independent third-party pen-test NOT PERFORMED/NOT CLAIMED (external blocker). No new open Critical/High found internally; accepted risks G-E01–G-E12 require owner acknowledgement. |
| G-D07 Upgrade/downgrade/migration + backup/DR | **PASS** | M11.1 schema 9→M13 schema 11 upgrade with data/instance/Core preservation; v1→v2 all distros; downgrade/min-version/tampered/unsigned/wrong-key refused; rollback Go tests; SQLite verify/wrong-key/isolated/offline/clean-host DR with separate keys; PG encrypted backup/restore/PITR + production profile/crash; remote node backup/update tests. Schema-changing helper procedure documented. |
| G-D08 Monitoring/retention/storage/disk-full | **PASS (documented limitations)** | Metrics/alert/backup retention tests; backup removal-failure fix; real tmpfs disk-full safe failure/no crash/no partial backup/failed row/recovery/integrity; measured storage sizing docs; logs bounded/redacted/alerts. Limitation: audit/raw usage not auto-purged; SQLite/PG file size reuse/vacuum behavior documented. |
| G-D09 Secret custody/escrow/recovery DR runbook | **PASS (owner acknowledgement pending)** | Runbook exercised: clean-host restore with separate master key/recovery key, wrong/missing key fail-closed, key modes, rotation/rewrap tests, canary scan; `key-custody-and-dr.md`; owner residual key-loss risk acknowledgement in sign-off checklist. |
| G-D10 Release signing ceremony/offline bundle | **PASS (rehearsal/procedure) / production key ceremony NOT VERIFIED** | Reproducible clean-tree signed standalone/Agent candidates, manifest/signature/SHA256SUMS/SBOM/Core verification, tamper/unsigned/wrong-key rejection, offline install/upgrade/rollback/uninstall on matrix, ceremony procedure/inputs. Production key generation/custody/signing ceremony not executed (owner-controlled); no private key committed/logged. |
| G-D11 Fresh-install posture/port/TLS scan | **PASS** | Fresh-install listeners only loopback panel; modes 0700/0600/0640, doctor 34 checks, service users nologin, update check disabled arg+env, no default credentials/journal leak; isolated TLS scan rejects TLS1.0/1.1, supports 1.2/1.3 with HSTS/CSP/security headers, rejects plaintext-to-TLS, full TCP 1–65535 scan shows only intended panel port, non-loopback plain HTTP refused; static no-insecure/default-credential scan clean. |
| G-D12 Release docs/runbooks/known limitations sign-off | **NOT VERIFIED (owner sign-off pending)** | Docs/runbooks/known limitations/accepted-risk register/checklist prepared and updated (platform, upgrade, backup, release, security, key custody, storage, ceremony, known limitations); owner signature pending. |

## Blockers to `RELEASE READY`

1. Commission/complete independent third-party pen-test and remediate/accept
   findings (G-D06).
2. Resolve platform scope: test arm64 and physical/independent-VM targets as
   required, or owner explicitly accepts documented platform limitation
   (G-D03).
3. Execute owner offline production signing key ceremony on final clean commit,
   rebuild/verify artifacts and publish public key out-of-band (G-D10).
4. Owner signs MCPR acceptance, documentation sign-off checklist and residual
   risk register G-E01..G-E12 (G-D02/G-D12/G-D09 acknowledgement). Optionally
   accept documented retention/performance/chaos envelope limitations.

## Recommended owner actions

- Review `implementation/docs/known-limitations.md`, `release-ceremony.md`,
  `research/m13-security-assessment-remediation-report.md` and
  `research/m13-mcpr-acceptance-record.md`.
- Approve/commission external pen-test; decide arm64/bare-metal validation scope.
- Run production signing ceremony offline; distribute public key separately.
- Sign acceptance/sign-off checklist; then publish via normal owner process
  (this campaign did not push/tag/release).

## Post-audit remediation update (2026-12-23)

The audit-identified P0/P1 implementation gaps were subsequently implemented and
locally tested: minimal SSRF-hardened webhook channel (G-B21/PANEL-14 P1),
session-bound step-up re-auth for restore/update (PANEL-04/PANEL-11/G-C16),
`cert_renew` default job, ACME DNS-01 Cloudflare adapter with encrypted provider
credentials and mock tests (CORE-12/G-B16 provider surface), panel HTTP→HTTPS
redirect, chain-safe audit/usage retention with tombstones/day rollups
(G-B19/G-C09/G-C19/G-D08), and full-DB master-key rotation CLI with atomic key
swap (G-D09/G-C12/G-B14). Migration schema is now 12.

Executed verification: Windows full `go test -count=1 ./...` PASS, `go vet`
PASS, `gofmt` clean, targeted M13 tests PASS, frontend typecheck/lint/Vitest
23/23/build PASS, Playwright 5/5 PASS. Evidence:
`research/m13-evidence/remediation-post-audit/` and
`research/m13-remediation-implementation-report.md`.

Still NOT VERIFIED / BLOCKED / PENDING: Linux `-race` for the remediation diff
(no gcc/Go toolchain available in this run), PostgreSQL retention/rotation
integration drill, public ACME staging/real Cloudflare zone, independent
pen-test, arm64/bare-metal/independent VM matrix, real-host failed-update and
Core+masquerade/hopping posture/redirect scan, production signing ceremony and
owner sign-offs. Therefore the overall status remains
`M13 IMPLEMENTED — VERIFICATION INCOMPLETE` / `RELEASE NOT READY`; the
implementation gaps no longer block MCPR on their own, but external/owner gates
and environment-specific verification still do.
