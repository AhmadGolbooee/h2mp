# M13 Security Regression Matrix (Original Finding IDs Preserved)

This matrix maps every original Critical/High finding, T11 core caution and
cross-cutting security task in `architecture/implementation/security-implementation-plan.md`
to executed M13 evidence. No original ID is dropped. Status labels describe
executed evidence, not Phase 4 PoC status.

**Important boundary:** the independent third-party penetration test required
by G-D06 was **NOT PERFORMED**. Internal regression/scans/E2E below are real
and executed, but they are not an independent security certification.

| ID / area | Executed evidence (M13) | Result |
|---|---|---|
| FL-01 Admin auth only real login/no Mini App fallback | Full Go suites/race (`internal/app` auth tests, `internal/api` unauth route tests), static route inventory (`internal/testutil`), Playwright installed-panel login/CSP tests (`go-test-race-linux.log`, `go-tests-windows.log`, `playwright-installed-panel.log`) | PASS |
| FL-02 Credentials POST only/opaque cookie/no URL tokens | Full auth/session/CSRF tests, `security-regression-subset.log`, Playwright cookie/storage scan | PASS |
| FL-03 No shared LE/private key distribution; per-record cert keys | Cert/ACME/API tests in full suite/race, `m13_api_e2e` cert generate/verify/assign/reload (response has no private key), Go tests for write-only/encrypted cert keys | PASS |
| FLM-01 / EVO-01 / NDG-01 / FLM-03 Key/cert/config modes, dedicated dirs, no chmod 777/root | Four-distro installed matrix custody checks (`/etc/h2mp*`, `/var/lib/h2mp*`, keys 0600, configs 0600/0640, sockets 0660), `h2mp-helper doctor` 34 checks, posture mode scan, static scan no `chmod 777`/root mutation (`distro-*-part1.log`, `posture-tls-port-scan.log`, `static-check.log`) | PASS |
| FLM-04 / EVO-02 Dedicated inet h2mp nftables, no global flush, unrelated IPv4+IPv6 preserved | Four-distro matrix seeded unrelated IPv4/IPv6 nftables tables before real firewall apply/observe/rollback/hopping and verified unchanged + purge preserved unrelated tables; helper/firewall Go tests in full suite/race | PASS |
| BLZ-01 Argon2id password hashing/lockout/rate limit | Full `internal/app`/`internal/api` auth tests, benchmark production Argon2id login (`benchmark-*.log`), real admin login/change in installed E2E | PASS |
| BLZ-02 Opaque rotated DB sessions/cookies/CSRF/Origin | Full session/CSRF/auth tests + race, Playwright secure-cookie/CSRF/CSP/storage tests | PASS |
| BLZ-03 Only helper root, unprivileged CP/Agent/authd, hard units | Distro matrix process/user/mode checks, `systemd-analyze verify` + security summary on all distros, `h2mp-helper doctor`, Agent lifecycle service-user checks | PASS |
| BLZ-04 Per-agent mTLS/scoped hashed API keys/no shared token | Full Agent/API key tests, `centralized-vm-e2e.log`, `agent-systemd-lifecycle.log`, `security-regression-subset.log` | PASS |
| ANY-01 TOTP CSPRNG/encryption/replay/challenge/recovery codes | Full TOTP/rewrap tests (`internal/app`, `internal/crypto`) in Windows/race suites | PASS |
| ANY-02 Authd/CP keyed verifier, rate limit, dead artifact check, loopback HTTPS callback | Full authd/offline/core tests, `m13_api_e2e` real pinned Core over loopback HTTPS authd (insecure false in materialized config), matrix real Core E2E, static single auth implementation scan | PASS |
| ANY-03 / FL-04 No SSH orchestration/paramiko/password tables; Agent-only one-time enrollment | Static/dependency/provenance checks (`static-check.log`, `dependency-audit.log`), Agent enrollment/reuse/expiry tests, `agent-systemd-lifecycle.log`, `centralized-vm-e2e.log` outbound-only NATed enrollment | PASS |
| ANY-04 / FL-05 Per-agent cert binding, signed/replay-protected requests, scoped state, no plaintext heartbeat; A cannot act for B | Full Agent protocol tests/race, `resilience-final.log`, `centralized-vm-e2e.log` server-scoped task isolation + revocation, cross-tenant API tests in full suite | PASS |
| ANY-05 / ANY-06 / ANY-08 / EVO-04 Exclusions: no 3proxy/WireGuard/eval/shell/reseller/bot/unverified binaries | Static constraints/import/secret/provenance tests, source/release inventory scan, SBOM/dependency inventory in `artifact-audit.log`/`artifacts/` | PASS |
| ANY-07 / ZP-01 / GEO-03 Certificate/ACME key path confinement, private keys write-only/encrypted, DNS credentials never in core config/env/logs | Full cert/ACME/helper confinement tests/race, ACME mock tests, canary checks across E2E outputs/logs/backups (`standalone-e2e.log`, `security-regression-subset.log`); public ACME/DNS-01 issuance remains NOT VERIFIED/BLOCKED per platform limits | PASS (local/mock scope); public ACME/DNS NOT VERIFIED |
| FM-01/FL-02/EVO-03/HIH-01/MSH-01 Signed installer/artifacts, offline verification, no remote script/TLS bypass, no default creds | Clean-tree signed reproducible builds (`reproducibility.log`, `artifact-audit.log`), tamper/unsigned/wrong-key/min-version/downgrade/non-root/unsupported-distro rejection (`standalone-e2e.log`, all distro matrix logs), posture/static scan | PASS |
| EVO-04/EVO-03 Provenance/no Phase 2 copied code/pinned official Core | `TestM0Provenance`/`TestM0SecretScan`/`TestM0StaticConstraints` (`static-check.log`), Core hash/size/version checks in every install/artifact audit, SBOM inventory | PASS |
| GEO-01 / #2-1 / #4-3 Per-role CSPRNG unique secrets/no default/reuse | Full crypto/config/subscription tests/race, fresh-install bootstrap secret entropy/no journal leak (`posture-tls-port-scan.log`), real E2E credential/stat secret distinctness tests | PASS |
| GEO-02 Panel TLS mandatory/non-loopback Plain HTTP refused/HSTS/security headers | `posture-tls-port-scan.log`: TLS 1.0/1.1 rejected, TLS 1.2/1.3 + HSTS/CSP headers, plaintext-to-TLS rejected, full TCP scan only panel port, non-loopback plain HTTP startup refused | PASS |
| FL-06 / NDG-02 / #4-6 / #4-7 Auth decision status/expiry/quota/version/offline fail-closed; durable revocation/kick; subscription checks | Full authd/core/accounting/subscription tests/race, `m13_api_e2e` real Core quota/accounting/auth, `resilience-final.log` authd TTL fail-closed/recovery/revoked Agent, `centralized-vm-e2e.log` revoke; external public ACME not claimed | PASS |
| FL-07 / #4-2 DB/secrets encrypted, no default DB password/plaintext backup/export | Crypto/envelope/backup tests/race, PostgreSQL TLS/SCRAM/least-privilege profile (`pg-profile-crash.log`), backup wrong-key/tamper/restore (`standalone-e2e.log`, `postgres-backup-restore-pitr.log`), canary scans | PASS |
| #2-2 AES-GCM envelope random DEK/nonce/AAD fail-closed | Full crypto/envelope/rotation/rewrap tests in Windows/race suites | PASS |
| #2-4 / #2-8 / #2-9 / #5-4 / #5-1 Loopback/authd stats isolation, no public debug, per-instance secret, helper boundary | Distro matrix listeners loopback-only, `posture-tls-port-scan.log` isolated full TCP scan/no public management/stats, m13_api_e2e real Core auth/accounting, full helper/Agent tests/race, static scan | PASS |
| #4-1 No default accounts/credentials | Fresh install random one-time Owner secret (only secret-fd), posture journal/secret checks, static default-password scan, Playwright login with changed password | PASS |
| T11-stats / T11-dump Stats loopback+non-empty secret; never expose /dump/streams | Full core/stats/Agent tests/race, materialized config checks in E2E/matrix, API route/static scans, real Core accounting, loopback listener scans | PASS |
| T11-acl / T11-sniGuard / T11-command / T11-update / T11-speed | Full config validation tests/race, E2E configs assert `sniGuard: strict`, unit checks assert `--disable-update-check`+env in all distro matrices/posture; speedTest/ignoreClientBandwidth off-by-default/P2 gating tests; no command auth mode accepted | PASS (P2 speed opt-in feature deferred/backlog as documented) |
| Cross-cutting S-01..S-13 | Covered by the mapped full suites, race, static/secret/provenance, four-distro real root E2E, Playwright, Postgres profile/backup/resilience, canary scans above | PASS for internal regression; independent pen-test NOT VERIFIED |

## Gaps / explicit limitations

- Independent third-party penetration test: **NOT VERIFIED / NOT PERFORMED**.
- Public ACME staging/production issuance and DNS-01 providers: **NOT VERIFIED /
  BLOCKED** (documented, not silently bypassed).
- arm64 and bare-metal/independent-hypervisor VM security scan: **NOT VERIFIED**.
- No claim is made that internal automated evidence constitutes an independent
  assessment or certification.
