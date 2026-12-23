# M13 Security Assessment and Remediation Report

## 1. Boundary and result

- **Internal security regression, scans and hardening verification:** PASS for
  executed scope.
- **Independent third-party penetration test / certification:** **NOT
  PERFORMED / NOT VERIFIED.** No independent assessor was engaged; M13 prepared
  the full regression matrix, scan evidence, remediation log and scope for an
  owner-commissioned assessment. Nothing in this report is an independent
  certification.
- **Open Critical/High with accepted risk:** none newly discovered in executed
  internal testing; pre-existing accepted risks G-E01..G-E12 remain documented
  and require owner acknowledgement. Residual external blocker is G-D06
  independent assessment.

## 2. Executed security verification

| Area | Evidence | Result |
|---|---|---|
| Full Go unit/integration/security suites | `go-tests-windows.log`, `go-test-race-linux.log` (race, CGO=1) | PASS |
| Format/vet/static constraints/secret scan/provenance | `gofmt-final.log`, `go-vet-final.log`, `static-check.log` | PASS |
| Targeted security regression subset on Linux | `security-regression-subset.log` | PASS |
| Frontend typecheck/lint/Vitest/build | `frontend-*-final.log` | PASS |
| Browser security/a11y/storage/CSP/CSRF/cookies | `playwright-installed-panel.log` (5/5) | PASS |
| Fuzz targets (manifest/firewall/domain/helper/agentproto) | `fuzz-short.log` | PASS |
| Dependency vulnerability scan | `govulncheck.log` (`No vulnerabilities found`), `go mod verify`, `npm audit --omit=dev` 0 vulnerabilities | PASS |
| Secret canaries (Owner/bootstrap/client/subscription/recovery/master keys across journal/config/state/CLI outputs/backups/bundles) | `standalone-e2e.log`, `posture-tls-port-scan.log`, full tests | PASS |
| TLS/port/posture scan | `posture-tls-port-scan.log`: TLS 1.0/1.1 rejected, TLS 1.2/1.3 + HSTS/CSP/security headers, plaintext-to-TLS rejected, full 1–65535 TCP scan only intended panel port, non-loopback plain HTTP startup refused; full filesystem modes & doctor 34 checks; bootstrap secret absent from journal | PASS |
| Installer/update supply chain | clean reproducible signed builds, verify/tamper/unsigned/wrong-key/min-version/downgrade/non-root/unsupported-distro rejection (`standalone-e2e.log`, distro matrix) | PASS |
| Helper/systemd/nftables real root E2E | four-distro matrix + Agent lifecycle + full Go tests: peercred allow/deny, modes, hardened units/`systemd-analyze`, typed firewall plan/apply/rollback preserving unrelated IPv4/IPv6, hopping/ports | PASS |
| PostgreSQL production profile | `pg-profile-crash.log`: TLS/SCRAM, least-privilege runtime role, migration-role DDL, denied DDL/audit mutations, private loopback listener, crash recovery, no secret in argv/logs | PASS |
| Backup/DR crypto | `standalone-e2e.log`, `postgres-backup-restore-pitr.log`: AES-256-GCM/Argon2id, wrong-key/tamper rejection, isolated/clean-host restore, PG logical + PITR; no keys in archives/logs | PASS |
| Offline/multi-node isolation | `centralized-vm-e2e.log`, `resilience-final.log`: mTLS enrollment outbound-only, cross-server task isolation, revoked Agent no dispatch, accounting dedupe, authd TTL fail-closed/recovery | PASS |
| Full finding-ID matrix | `security-regression-matrix.md` preserving all original IDs | PASS internal / external pen-test NOT VERIFIED |

## 3. Remediation performed

- Fixed backup retention/delete false-success handling (`M13-01`) and verified
  clean disk-full failure/no partial archive/failed row (`M13-02` evidence,
  `disk-full.log`).
- Fixed E2E accounting warm-up/gap-resolution determinism (`M13-03`) so security
  verification does not fail due intentional first-sample gap blocking.
- Fixed benchmark/storage test import constraint violations (`M13-04`) and
  release notes selection (`M13-06`).
- Mitigated/documented schema-changing upgrade helper procedure (`M13-02` docs),
  retention/sizing limitations (`M13-07`), and external/owner items
  (`M13-08`..`M13-11`).
- No control was weakened/suppressed to pass tests; any scan false positives
  (e.g., source string checks rejecting `insecure: true`) were refined to check
  actual non-test code/templates while unit tests still enforce rejection.

## 4. Residual risks and owner actions

- Commission an independent penetration test of the built product and record
  findings/remediation in this matrix (G-D06). Until then G-D06 is NOT VERIFIED
  and release is not ready.
- Acknowledge accepted residual risks G-E01..G-E12 (scope, core stats/kick/
  offline TTL, master-key compromise/loss, SQLite single-writer, long-poll
  proxy behavior, pin-only TLS opt-in, callback granularity, single active CP,
  core update-check disable enforcement).
- Production signing key ceremony/custody and owner MCPR sign-off remain
  owner-controlled.
- arm64/physical-host security posture remains NOT VERIFIED.
