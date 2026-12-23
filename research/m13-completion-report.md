# M13 Completion Report

- **Date:** 2026-12-23
- **Milestone:** M13 — Hardening, release validation and MCPR (Mode A + Mode B)
- **M13 status:** `M13 IMPLEMENTED — VERIFICATION INCOMPLETE`
- **Release status:** `RELEASE NOT READY` (technical candidate verified for the
  documented amd64 envelope; external/owner blockers remain: independent
  pen-test G-D06, arm64/bare-metal G-D03 scope, production signing key ceremony
  G-D10, owner MCPR/docs/accepted-risk sign-off G-D02/G-D12/G-D09).
- **Source commits:** production implementation `a9b4d17c5ed9d0ba0b818b094913c98ed26fb29d`
  (clean, dirty=false); test-only `0979bb9`; docs commit
  `937b7f1dbef1f37273fb0afdade11c47d27de1ae`; final evidence commit recorded in
  `git log`. Final candidate artifacts were rebuilt from clean docs commit
  `937b7f1` (production Go code identical to a9b4d17, M13 release notes) and
  re-verified across standalone/matrix/Mode B/browser harnesses; exact hashes
  are in `artifact-audit.log` and `reproducibility.log`.
- **No production VPS `109.248.162.160`, production DB/credentials, remote push,
  tag/release publication or history rewrite was performed.** Tags
  `v1.0.0-m11` and `v1.0.0-m11.1` unchanged.

## 1. Requirements-to-evidence summary

| Requirement / WP | Result | Evidence |
|---|---|---|
| M13 implementation/remediation | PASS (fixed M13-01,03,04,06; mitigated/documented M13-02; limits documented) | `research/m13-implementation-report.md`, `evidence/defect-log.md` |
| Both-mode E2E + MCPR technical verification | PASS technical; owner MCPR signature pending | `standalone-e2e.log`, `centralized-vm-e2e.log`, `resilience-final.log`, `playwright-installed-panel.log`, `m13-mcpr-acceptance-record.md` |
| Platform/installation matrix (G-D03) | PASS amd64 four distros WSL2; arm64/bare-metal NOT VERIFIED | `distro-*-{part1,post}.log`, `research/m13-supported-platform-matrix.md` |
| Performance/capacity/storage (G-D05/G-D08) | PASS campaign envelope; retention limitation documented | `benchmark-*.log`, `storage-growth-*.json`, `disk-full.log`, `research/m13-performance-benchmark-report.md` |
| Security regression (G-D06) | Internal regression/scans/fuzz PASS; independent pen-test NOT PERFORMED/NOT VERIFIED | `go-test-race-linux.log`, `go-tests-windows.log`, `static-check.log`, `fuzz-short.log`, `govulncheck.log`, `security-regression-matrix.md`, `research/m13-security-assessment-remediation-report.md` |
| Upgrade/downgrade/DR (G-D07) | PASS | `standalone-e2e.log`, `postgres-backup-restore-pitr.log`, `pg-profile-crash.log`, `agent-systemd-lifecycle.log`, `research/m13-upgrade-dr-report.md` |
| Key custody/recovery (G-D09) | PASS drill/tests/runbook; owner acknowledgement pending | `standalone-e2e.log`, `key-custody-and-dr.md`, `research/m13-documentation-signoff-checklist.md` |
| Signing/offline bundle (G-D10) | Reproducible/verifiable/rejection/offline install PASS; production key ceremony NOT EXECUTED | `reproducibility.log`, `artifact-audit.log`, `artifacts/`, `release-ceremony.md`, `research/m13-signing-provenance-report.md` |
| Posture/TLS/port scan (G-D11) | PASS | `posture-tls-port-scan.log`, `posture-static-scan.log` |
| Docs/runbooks/limitations/sign-off (G-D12) | Docs complete; owner sign-off NOT YET SIGNED | `research/m13-documentation-signoff-checklist.md`, `implementation/docs/*`, `architecture/implementation/gate-matrix.md` |
| SBOM/licence/dependency (G-D04) | PASS | `artifacts/*/sbom.json`, `DEPENDENCY-INVENTORY.md`, `dependency-audit.log`, `govulncheck.log` |
| Multi-node/chaos/reboot | PASS documented isolated scope | `centralized-vm-e2e.log`, `resilience-final.log`, `agent-systemd-lifecycle.log`, `distro-*-post.log`, `research/m13-multi-vm-chaos-report.md` |

## 2. Final gate matrix

See `architecture/implementation/gate-matrix.md` section 10 and
`research/m13-release-readiness-report.md`. Statuses: G-D02 PASS (technical,
owner acceptance pending); G-D03 NOT VERIFIED (amd64 WSL2 PASS, arm64/bare-metal
not verified); G-D04 PASS; G-D05 PASS (campaign envelope); G-D06 NOT VERIFIED
(internal regression PASS, independent pen-test not performed); G-D07 PASS;
G-D08 PASS (documented limitations); G-D09 PASS (owner acknowledgement pending);
G-D10 PASS procedure/rehearsal (production key ceremony not executed); G-D11
PASS; G-D12 NOT VERIFIED (owner sign-off pending).

## 3. Defects and limitations

See evidence `defect-log.md` (M13-01..M13-11) and
`implementation/docs/known-limitations.md`. Fixed: backup retention deletion
error honesty, E2E accounting warm-up determinism, static-scope test imports,
M13 release notes selection. Never suppressed vulnerabilities or weakened
controls; scan false-positive source-text checks were refined to actual code/
templates while unit tests retain negative enforcement.

## 4. Final cleanup and confirmations

- Temporary disposable WSL distro rootfs (Ubuntu 22.04, Debian 12, Rocky 9),
  netns/veth, temporary PostgreSQL clusters, tmpfs mounts, test installs,
  relays/processes and temporary test files are cleaned/unregistered after
  verification; no H2MP services remain on host WSL.
- Evidence directory: `research/m13-evidence/final-verification/` (index in
  `README.md`); no secrets/private keys/passwords/enrollment tokens stored.
- Published artifacts/tags unchanged; no commit pushed; no release published;
  VPS untouched.
- **Owner-controlled next actions:** independent pen-test or explicit risk
  acceptance; platform scope decision for arm64/bare-metal; production signing
  key ceremony/final artifact signing; sign MCPR acceptance, docs checklist and
  G-E01..G-E12 accepted-risk register; then release via normal owner process.

## 5. Post-audit remediation update (2026-12-23)

The M13 audit found seven implementation areas not covered by the earlier report:
external alert channel, step-up re-auth, `cert_renew`, DNS-01 provider surface,
panel HTTP→HTTPS redirect, real audit/usage retention, and full master-key
rotation tooling. These were implemented in the working tree after baseline
`05467d5`; see `research/m13-remediation-implementation-report.md` and
`research/m13-evidence/remediation-post-audit/` for exact tests and limitations.
Full Windows Go suite, vet/gofmt, frontend checks and Playwright 5/5 pass on the
new code.

Remaining non-implementation gaps: Linux race coverage for the remediation diff,
PostgreSQL integration drill for retention/rotation, public ACME staging/real
Cloudflare DNS-01, independent pen-test, arm64/bare-metal/independent VM matrix,
real-host failed-update and Core+masquerade/hopping posture/redirect scan,
production signing ceremony and owner sign-offs. Status therefore remains
`M13 IMPLEMENTED — VERIFICATION INCOMPLETE` / `RELEASE NOT READY`.
