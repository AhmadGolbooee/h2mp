# M13 Implementation Report

## 1. Objective and scope

Implement M13 hardening/remediation and release validation for `1.0.0-m13`
across Mode A (Standalone) and Mode B (Centralized) without changing
M12-completed behavior, product scope or published history/tags. M13 is
hardening + verification + release engineering, not new P2/P3 features.

## 2. Implementation changes

| Area | Change | Files |
|---|---|---|
| Distribution matrix (G-D03) | Extended platform validation to accept Linux amd64 Ubuntu 22.04/24.04, Debian 12+, RHEL-family 9 (rhel/rocky/almalinux/centos major 9) and systemd major 249–257; unsupported distro/version/arch still fails closed before mutation. Added tests for accepted/rejected distros, os-release parsing and systemd versions. | `implementation/internal/install/options.go`, `internal/install/platform_m13_test.go` |
| Retention/backup safety (G-D08) | `DeleteBackup` and `cleanupExpiredBackups` now fail honestly when archive removal/path/update fails; expired backups are marked deleted/audited only after successful removal; errors are joined/returned. Added retention expiry and removal-failure regression tests. Isolated test backup/restore dirs in app test helper. | `implementation/internal/app/backup.go`, `internal/app/m13_retention_test.go`, `internal/app/app_test.go` |
| Performance/sizing verification | Added Linux/PG-compatible sequential benchmarks for Agent heartbeat/poll/usage upload and API dashboard/metrics/users/production Argon2id login, authd HMAC decision benchmark, and SQLite/PG storage growth + retention test. | `internal/agentremote/m13_bench_test.go`, `internal/api/m13_bench_test.go`, `internal/authd/m13_bench_test.go`, `internal/app/m13_storage_growth_test.go` |
| Release engineering/docs | Release build scripts prefer `docs/release-notes-m13.md` for bundle `RELEASE-NOTES.md` (fallback preserved). Added `release-notes-m13.md`, `known-limitations.md`, `security-runbook.md`, `key-custody-and-dr.md`, `storage-and-retention.md`, `release-ceremony.md`; updated platform/upgrade/backup/release/standalone docs. | `implementation/scripts/release-build.{ps1,sh}`, `implementation/docs/*` |
| M13 evidence tooling | Added reproducible harnesses under `research/m13-evidence/final-verification/scripts/` (standalone E2E, distro matrix, adapters for Mode B lifecycle/VM/resilience, posture/TLS/port scan, disk-full, storage, benchmarks, PG suite/profile/closure, security subset, govulncheck, browser setup/relay, artifact prep). | `research/m13-evidence/final-verification/scripts/` |

No production dependency, Core pin or schema migration was added/changed in
M13; schema remains 11. No unrelated P2/P3 feature was implemented.

## 3. Verification performed

See `research/m13-completion-report.md`, `research/m13-evidence/final-verification/README.md`
and the per-domain reports for exact results/evidence. Summary: full Windows Go
suite PASS; full Linux `-race` suite PASS; gofmt/vet/static/secret/provenance
PASS; frontend/Playwright PASS; four-distro signed install/upgrade/downgrade/E2E/
reboot/purge matrix PASS; M11.1→M13 upgrade + clean-host DR PASS; Mode B
PostgreSQL multi-node/outage/backup/PITR PASS; disk-full/storage/benchmarks
PASS; posture/TLS/port scan PASS; fuzz/govulncheck/npm audit PASS; canary scans
clean.

## 4. Defects remediated

See `research/m13-evidence/final-verification/defect-log.md` (M13-01..M13-11).
Fixed defects: backup retention false-delete risk (M13-01), test determinism
for accounting gap/authd sync (M13-03), static-constraint test imports (M13-04),
release notes selection (M13-06). Mitigated/documented: schema-changing upgrade
helper procedure (M13-02), retention sizing limitation (M13-07). External/owner
items remain open and are reported honestly (M13-08..M13-11).

## 5. Commits

- `a9b4d17c5ed9d0ba0b818b094913c98ed26fb29d` — feat(m13): harden distro matrix, retention cleanup and add M13 verification tests (production Go source commit; clean tree).
- `0979bb9` — test(m13): add Linux/PG benchmarks and storage sizing harness.
- `937b7f1dbef1f37273fb0afdade11c47d27de1ae` — docs(m13): add hardening reports, runbooks, evidence and gate reconciliation; final candidate artifacts rebuilt from this clean commit (production Go code same as a9b4d17, M13 release notes).
- Final evidence update commit recorded in git log; no push/tag/release/history rewrite was performed.
