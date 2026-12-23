# M13 Release Documentation and Accepted-Risk Sign-off Checklist

- **Status:** Prepared for owner sign-off — **NOT YET SIGNED**.
- **Release candidate:** `1.0.0-m13` (M13 hardening/release validation/MCPR).
- **Owner:** ____________________  **Date:** ____________

## A. Documentation reviewed

| Document | Purpose | Reviewed |
|---|---|---|
| `implementation/docs/standalone-installation.md` | Signed bundle trust/install/uninstall, M13 platform addendum | [ ] |
| `implementation/docs/first-run-setup.md` | First-run login, password change, panel access, instance/user/subscription setup | [ ] |
| `implementation/docs/standalone-configuration.md` | Files, modes, master key, panel/TLS policy, sockets, unit hardening | [ ] |
| `implementation/docs/upgrade-and-rollback.md` | Upgrade verification, snapshots/pre-upgrade backup, rollback, M13 schema-changing helper procedure | [ ] |
| `implementation/docs/backup-and-recovery.md` | SQLite backup/restore/DR, PG backup/PITR, remote node backup, M13 addendum | [ ] |
| `implementation/docs/key-custody-and-dr.md` | Master/recovery key custody, escrow, rotation/rewrap, break-glass/clean-host DR | [ ] |
| `implementation/docs/security-runbook.md` | Fresh-install checklist, routine/incident response, rotation, host/network hardening, verification commands | [ ] |
| `implementation/docs/storage-and-retention.md` | Storage sizing, retention behavior/limitations, disk-full behavior | [ ] |
| `implementation/docs/platform-support.md` | Evidence-based supported matrix and unsupported/fail-closed behavior | [ ] |
| `implementation/docs/known-limitations.md` | Known limitations, residual risks, scope/platform/security/DR/scale boundaries | [ ] |
| `implementation/docs/release-ceremony.md` | Offline signing key custody, ceremony, reproducibility, offline verification | [ ] |
| `implementation/docs/release-artifacts.md` / `release-notes-m13.md` | Bundle layout/build/provenance and M13 release notes | [ ] |
| `implementation/docs/threat-model.md` / helper/agent/authd/API docs | Security/architecture/operational detail | [ ] |
| `research/m13-release-readiness-report.md` / `m13-mcpr-acceptance-record.md` | Gate reconciliation, release status, MCPR acceptance record | [ ] |
| `research/m13-security-assessment-remediation-report.md` + evidence `security-regression-matrix.md` | Internal regression/scan evidence and external pen-test boundary | [ ] |

## B. Accepted risks register (G-E01..G-E12)

Owner acknowledges the residual risks recorded in
`architecture/implementation/gate-matrix.md` and `known-limitations.md`:

| ID | Risk summary | Acknowledged |
|---|---|---|
| G-E01 | Personal-use scope; no public distribution/legal/trademark review; Core GPL/MPL deps recorded for traceability only | [ ] |
| G-E02 | Core stats loopback plain HTTP with high-entropy secret and non-constant-time compare; dump streams never exposed | [ ] |
| G-E03 | Core `/kick` one-shot; counters/online reset on Core restart; durable auth revocation via authd denial | [ ] |
| G-E04 | Offline authd snapshot TTL 900 s; existing sessions continue, new sessions fail closed; bounded quota overrun/revocation lag | [ ] |
| G-E05 | Master-key compromise decrypts encrypted DB secrets by design | [ ] |
| G-E06 | SQLite single-writer, single-host only | [ ] |
| G-E07 | Long-poll (~25 s) overhead/proxy timeouts; at-least-once dedupe; documented benchmarked envelope | [ ] |
| G-E08 | Pin-only client TLS requires explicit opt-in `insecure:true` in pinned Core; default trusted CA `insecure:false` | [ ] |
| G-E09 | Core auth callback per QUIC connection; connection-granularity limits; core-observed addr | [ ] |
| G-E10 | Single active CP; no active-active HA; backup/PITR/restore runbook | [ ] |
| G-E11 | Loss of master key/backup recovery key makes data unrecoverable; separate escrow/custody required | [ ] |
| G-E12 | Core update check always disabled by unit arg+env; signed-manifest updates only | [ ] |

## C. Runbook dry-runs / evidence reviewed

- [ ] Fresh install under `--secret-fd`, first login/password change, panel/TLS policy
- [ ] Signed backup/update ceremony / offline bundle verification / tamper rejection
- [ ] Clean-host restore with separate master-key/recovery-key custody
- [ ] PostgreSQL backup/restore/PITR and production-profile run commands
- [ ] Security incident/credential rotation/break-glass/doctor/posture checks
- [ ] Storage/retention/disk-full operational guidance

## D. Open owner-controlled items before release

- [ ] Independent third-party penetration test commissioned/completed (G-D06)
      **or** explicit documented owner acceptance of this limitation
- [ ] Platform scope decision: arm64 and bare-metal/independent-VM validation
      (G-D03) **or** explicit documented acceptance of amd64 WSL2-verified scope
- [ ] Production release signing key generation/offline custody/ceremony and
      final artifact rebuild/verification (G-D10)
- [ ] MCPR acceptance record signed (G-D02)
- [ ] Accepted-risk register above signed (G-D09/G-D12)

## E. Sign-off

- Owner name: ______________________________
- Owner signature: _________________________  Date: __________
- Decision: `[ ] MCPR ACCEPTED (personal use)`  `[ ] REJECTED / CHANGES REQUIRED`
- Notes/conditions: ________________________________________________________
