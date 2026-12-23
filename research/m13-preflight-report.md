# M13 Preflight Report

- **Date:** 2026-12-23
- **Milestone:** M13 — Hardening, release validation and MCPR (Mode A + Mode B)
- **Baseline verified:** branch `master`, HEAD `a5ea6b4ef0533707c7a2e1d66cc52f09106257de`, clean working tree, tags `v1.0.0-m11` and `v1.0.0-m11.1` unchanged; M12 final verification campaign completed and recorded.
- **Authority/sources inspected:** `architecture/implementation/milestone-plan.md` (M13 scope/tests/exit conditions), `architecture/implementation/gate-matrix.md` (G-D02–G-D12 and G-E01–G-E12), `architecture/acceptance-criteria.md`, `architecture/product-requirements.md`, `architecture/security-architecture.md`, `architecture/security-remediation-plan.md`, `architecture/implementation/security-implementation-plan.md`, `architecture/implementation/testing-strategy.md`, `architecture/deployment-modes.md`, `architecture/open-questions.md`, `architecture/technology-decisions.md`, `implementation/docs/*` (platform, update/rollback, backup, release, threat model, standalone setup, operations), and M11/M12 evidence harnesses/reports.

## Baseline environment

- Windows host with WSL2 Ubuntu 24.04.5 LTS (systemd 255, nftables 1.0.9, Go 1.27.5, gcc 13.3), Windows Go 1.27.3, Node/npm, Python 3.12, portable PostgreSQL 16.2 server + Ubuntu 16.16 client tools. Disposable WSL2 rootfs distros were imported for the M13 platform matrix (Ubuntu 22.04, Debian 12, Rocky Linux 9).
- No production VPS (`109.248.162.160`), production DB/credentials, remote push, tag/release publication or history rewrite is permitted.

## Original M13 requirements and gate baseline

- **Scope:** execute full test matrix and security remediation tests; independent security review/pen-test as feasible; scale/load/soak benchmarks against defined targets (G-D05); distro VM matrix (G-D03); upgrade/downgrade/DR drills (G-D07); disk-full/retention tests (G-D08); key custody/DR runbook (G-D09); release signing ceremony/offline bundle (G-D10); fresh-install posture/port/TLS scans (G-D11); docs/runbooks/known limitations (G-D12); SBOM/licence inventory (G-D04); final accessibility/browser tests; accepted risks with owner sign-off.
- **Required tests:** acceptance criteria A1–A4 P0/P1 across both modes; full security implementation matrix; chaos/offline/clock/disk-full; upgrade/downgrade/migration; clean-host restore; multi-node VM E2E; browser security; TLS/port scans; fuzz corpus; dependency/SBOM audit.
- **Exit gates:** G-D02–G-D12 closed; MCPR sign-off; final report. Previously all G-D02–G-D12 were `NOT VERIFIED` after M12; release readiness was NO.
- **G-D05 target requirement:** the original docs required concrete capacity targets to be defined before M13 benchmarking (OQ-28 qualitative default: moderate fleet of tens–hundreds of nodes, single-host users in thousands). No numeric targets existed in the repository; M13 defines a documented moderate single-host benchmark envelope in `research/m13-performance-benchmark-report.md` for this campaign (owner acceptance remains part of sign-off).

## Planned work packages

- **A. Implementation/remediation:** platform matrix support, retention cleanup safety, any defects found by tests/benchmarks/DR/disk-full.
- **B. Platform/installation matrix:** real signed install/upgrade/downgrade-refusal/helper/systemd/nftables/Core/E2E/reboot/purge across supported amd64 distros; arm64/bare-metal explicitly not verifiable in available environment.
- **C. Performance/capacity/proxy:** SQLite and PostgreSQL benchmark harnesses, storage growth, acceptable envelope and limitations.
- **D. Security assessment:** full regression/race/scans/fuzz/secret canary, security matrix mapping, independent pen-test boundary; dependency vulnerability scan.
- **E. Upgrade/backup/restore/DR:** M11.1→M13 schema upgrade, v1→v2 upgrade, downgrade refusal, rollback tests, PG backup/restore/PITR, clean-host restore with separate keys.
- **F. Disk/retention/resilience:** retention tests, storage sizing, real tmpfs disk-full behavior, backup failure handling.
- **G. Multi-VM/chaos:** WSL2/isolated netns Mode B lifecycle/VM E2E, Agent-only lifecycle, multi-node outage/reconnect/TTL/accounting/revocation, Agent crash/stop.
- **H. Release engineering/signing:** clean-tree reproducible signed candidates, artifact/SBOM/Core verification, tamper/unsigned rejection, ceremony procedure/rehearsal and owner inputs.
- **I. Posture/docs/sign-off:** fresh-install posture/TLS/full TCP scan, docs/runbooks/known limitations, gate matrix reconciliation and owner sign-off checklist.

## Preflight blockers/limits identified

- Independent external pen-test cannot be performed by the implementing agent; must be reported NOT VERIFIED unless actually commissioned.
- arm64 and physical/independent-hypervisor VM validation not available in this environment; WSL2 distro rootfs environments are real systemd userspaces but share the WSL kernel and are not bare-metal/independent VMs.
- Production signing key custody/ceremony is owner-controlled; only disposable-key rehearsal and ceremony inputs/procedure can be prepared.
- Owner MCPR acceptance and G-E01..G-E12 sign-off remain owner-controlled.
- Environment lacks Docker/nspawn but supports WSL2 import and disposable netns/tmpfs/PG clusters, enabling real isolated verification.
