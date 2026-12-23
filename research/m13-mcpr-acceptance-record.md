# MCPR Acceptance Record (Personal Use) — Prepared, Not Owner-Signed

- **Status:** `PREPARED — OWNER SIGNATURE PENDING`. This record does not claim
  owner acceptance or independent certification.
- **Release candidate:** `1.0.0-m13` (M13 hardening/release validation/MCPR).
- **Scope:** Personal-use deployment only (G-E01); Mode A Standalone and Mode B
  Centralized profiles of the same artifacts.
- **Baseline:** M12 completed (`M12 COMPLETE`) and preserved; tags
  `v1.0.0-m11`, `v1.0.0-m11.1` unchanged.

## Technical evidence accepted for review

- Both-mode functional/E2E/browser verification: `research/m13-completion-report.md`,
  `research/m13-evidence/final-verification/standalone-e2e.log`,
  `centralized-vm-e2e.log`, `resilience-final.log`, `playwright-installed-panel.log`.
- Platform matrix: amd64 WSL2 Ubuntu 24.04/22.04, Debian 12, Rocky 9 PASS;
  arm64/bare-metal NOT VERIFIED (`research/m13-supported-platform-matrix.md`).
- Security: internal full regression/race/scans/fuzz/canary/pen-prep matrix
  PASS (`research/m13-security-assessment-remediation-report.md`,
  `security-regression-matrix.md`); **independent pen-test NOT PERFORMED**
  (G-D06 blocker).
- Performance/storage/disk-full: campaign targets met within documented
  single-host envelope; limitations documented (`m13-performance-benchmark-report.md`,
  `storage-and-retention.md`, `disk-full.log`).
- Upgrade/DR/PG/PITR: PASS (`research/m13-upgrade-dr-report.md`).
- Multi-node/chaos/reboot: PASS within documented isolated-environment scope
  (`research/m13-multi-vm-chaos-report.md`).
- Signing/provenance: clean reproducible signed candidates + offline
  verification/rejection tests + ceremony procedure; production signing key
  ceremony NOT EXECUTED (`m13-signing-provenance-report.md`).
- Docs/runbooks/known limitations/sign-off checklist:
  `research/m13-documentation-signoff-checklist.md`.

## Remaining conditions

1. Independent third-party pen-test completed/remediated or owner explicitly
   accepts limitation (G-D06).
2. Platform scope decision for arm64/bare-metal/independent VM (G-D03).
3. Owner production signing key ceremony/custody and final signed artifacts
   (G-D10).
4. Owner signs this record, documentation checklist and G-E01..G-E12 risks.

## Owner decision

- [ ] MCPR accepted for personal use under documented limitations
- [ ] Not accepted (conditions): __________________________________________
- Owner: ____________________  Signature: ____________________  Date: ________
