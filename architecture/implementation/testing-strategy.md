# Phase 5 — WP6: Testing and Quality Strategy

- **Status:** COMPLETE (2026-12-19). Test requirements only; no new tests executed in Phase 5.
- **Principle:** a feature/component is complete only when its required tests have executed in the stated environment and evidence is archived. Interfaces, mocks, generated clients and Phase 4 Python PoCs do **not** substitute for Go/product tests, root Linux VM tests, or end-to-end evidence.
- **Test data:** synthetic only; throwaway keys/certs generated per test; no real credentials/private keys; loopback/ephemeral ports for unit/integration; Linux VM(s) for privileged/host tests; no production deployment.
- **Determinism:** injectable clock/IDs, isolated temp dirs/DBs, cleanup, fixed fixtures; flaky tests are defects and must be fixed/quarantined with issue.

## 1. Test layers and tooling

| Layer | Scope | Primary tools / environments | When required |
|---|---|---|---|
| Go unit/domain tests | pure domain validation, state machines, quota/reset math, crypto helpers, config renderer/redaction, error mapping | `go test`, table/property tests, fuzz (`go test -fuzz`), `-race` | Every package/milestone |
| Static/quality gates | formatting, vet, static analysis, dependency/secret scan, no-shell/static checks, provenance | `gofmt`, `go vet`, staticcheck/approved analyzer, secret scanner, `go list -m`/SBOM, grep/static rules; CI | Every commit/M0 onward |
| DB contract/integration | repository semantics, migrations, constraints, partial indexes, audit triggers, locks, dedupe, backup consistency | Go tests against real SQLite temp DB + PostgreSQL service/VM; dual-dialect contract suite | M1 onward every schema change |
| Agent protocol | enrollment, mTLS, replay/tamper, long-poll, dedupe/crash, rotation/revocation, isolation, proxy fallback | Go integration test harness with real TLS/CA/certs, loopback ephemeral; NAT/proxy simulation; VM for Agent-only installer | M4 local; M12 remote |
| Helper security | strict framing/schema, fuzz, SO_PEERCRED cross-UID, symlink/path/TOCTOU, unit allowlist, file modes, no shell, nftables, systemd | Go tests/fuzz; root Linux VM harness with multiple OS users; nftables seeded-rule fixtures | M3 and continuous |
| Root Linux VM tests | real systemd, root-owned files/dirs, helper socket, nftables IPv4/IPv6, core units, authd/core HTTPS, installer/update/uninstall, backup/restore, PostgreSQL production profile | VM(s) with systemd, root, nftables, two OS users; distro matrix; snapshot/reset per test | M3, M5–M7, M10–M13 |
| Auth/security integration | Argon2id/session/CSRF/TOTP/RBAC/API keys/rate limits/step-up, cross-tenant, authd/core callback | Go HTTP tests, real SQLite/PG, official core binary, browser/CLI clients | M2, M6, M9, M13 |
| Accounting/offline | cumulative deltas, reset/gap, WAL, dedupe/conflict, quota, clock skew, reconciliation, CP outage | Go unit/integration + real core restart + Agent/WAL fault injection + time injection | M7, M12 |
| Backup/restore | encryption, tamper/truncation, path traversal, key rewrap, partial/failed-health rollback, Linux modes, clean-host DR | Go tests with temp files/DB; Linux VM clean-host restore; canary secrets | M11, M12, M13 |
| REST API contract | routes, status/error families, authz matrix, idempotency, pagination, rate limits, OpenAPI diff, headers | Go HTTP tests, OpenAPI validator, contract tests | M2/M8 onward |
| CLI tests | command behavior, exit codes, JSON output, API parity, secret handling, confirmations | Go CLI tests / binary subprocess tests; local CP integration | M8/M11/M12 |
| Frontend tests | components, critical user flows, CSP/XSS/storage, accessibility, API authz | Vitest, Playwright (headless browsers), axe/a11y tooling, CSP scanner | M9 onward |
| E2E | install → instance → users/auth → accounting/quota → subscriptions → certs/firewall → backup/restore → update → recovery, both modes | VM harness + official core/client + browser/CLI; multi-node for Mode B | M11, M12, M13 |
| Failure injection/chaos | process kill/stop, CP outage, Agent crash, helper unavailable, DB lock/crash, disk full, clock jump, network partition, corrupt cache/archive, partial writes | Fault hooks/test scripts in VM/integration; `kill -9`, `pg_ctl -m immediate`, file/disk limits, iptables/nftables/network namespace | M11–M13 (and targeted earlier) |
| Concurrency/race | concurrent claims, duplicate events, session/TOTP/API key races, parallel writes, long-poll wakeups, quota/auth races | `go test -race`, concurrent worker harnesses, DB locks | Every milestone with concurrency |
| Security regression | all Critical/High findings + T11 + canary redaction + scans | `security-implementation-plan.md` matrix; SAST/dependency/secret scans; manual review; independent pen-test at M13 | Continuous + gates |
| Performance/scale | heartbeats, long-polls, usage ingest, auth latency, metrics storage, DB growth | benchmark/load harness on representative VM(s); defined targets (G-D05) | M13 (pre-release) |

## 2. Specific test strategies

### 2.1 Go unit and domain logic
- Test every validator (IDs, instance/unit names, paths, digests, byte/time ranges), state transition (OperationTask, credentials, backup/restore, sessions), quota period/reset boundary, config field round-trip/redaction, and error-code mapping.
- Fuzz decoders for config, Agent/helper/API JSON, archive manifest/path handling; seed corpus checked in.
- Race detector on all concurrent packages; `go vet`/static checks in CI.

### 2.2 Database integration and SQLite/PostgreSQL compatibility
- One repository contract suite runs against both adapters; no adapter-specific test-only behavior.
- Migration tests: fresh install, every upgrade path, checksum tamper, newer-schema refusal, failed migration rollback/recovery, pre-migration backup.
- Constraint tests: negative bytes, status enums, FK/composite tenant FK, partial unique (active config/task/credential/quota), unique dedupe `(agent_id,agent_sequence)` and `(agent_id,event_id)`, payload hash conflict.
- Concurrency/locks: 8-worker task claim 20/20; lease expiry reclaim; same-event concurrent dedupe; SQLite busy timeout/`database is locked` handling; PostgreSQL `SKIP LOCKED`/lock timeout/blocking writer; transaction rollback on error.
- Audit: UPDATE/DELETE rejected (PG privilege+trigger; SQLite trigger); per-tenant hash chain tamper detection; retention purge path audited.
- Backup/recovery: SQLite backup API during writes/integrity; PG REPEATABLE READ logical export/restore or production physical backup/PITR; immediate-stop crash recovery; restore into clean DB.
- Complete schema test in M1/M2 and each feature migration; RLS/partitioning only if adopted.

### 2.3 Agent protocol tests
- Reproduce full WP3 matrix in Go: enrollment valid/reuse/unknown/expired/bad CSR/token atomicity; mTLS no cert/rogue CA/wrong server CA/identity mismatch/query isolation; signed request valid/replay/stale/tamper/missing headers/cross-agent ack; long-poll timeout/wakeup/proxy fallback/concurrency cap; redelivery/duplicate/conflicting ack/duplicate execution suppression; crash after execute before ack re-ack without re-execution; aborted long-poll recovery; cert rotation old/new cert policy on new and keep-alive connections; revocation next request + in-flight poll wakeup; clock skew; multi-replica/revocation propagation if applicable.
- Remote Agent E2E from NATed VM/network namespace: outbound-only, no inbound port scan, heartbeat no secrets, desired-state signature/generation/stale rejection, offline/reconnect usage dedupe.

### 2.4 Authentication integration tests
- Password hash/verify parameters and constant-time comparison sanity; generic error responses; lockout/rate limit per account+IP; trusted proxy XFF spoof rejection.
- Sessions: cookie flags, rotation login/password change/privilege change, idle/absolute expiry, logout/revoke, revoke-all on password change/disable, DB persistence across CP restart; no JWT refresh.
- CSRF/Origin missing/wrong rejected for cookie mutations; mutating GET → 405; no credentials in query/URL.
- TOTP: secret encrypted, ±1 step, replay counter monotonic, single-use pending challenge, recovery codes hashed, lockout.
- API keys: format/keyed hash/prefix lookup/shown once/scopes subset/expiry/revoke/last-used; cannot exceed owner permissions at use time.
- RBAC/tenant matrix: every endpoint × role/scope × tenant; cross-tenant returns 404; agent endpoints reject session/API key; admin API rejects agent cert; step-up for restore/update/admin changes.
- Authd/core E2E: core callback over loopback HTTPS `insecure:false` (or accepted fallback), per-instance secret, exact `{addr,auth,tx}` handling, core-observed addr; disabled/expired/over-quota/unknown/wrong credential denied; rate limit; audit no secrets.

### 2.5 Helper security tests
- Strict framing: empty/oversized/partial/UTF-8/duplicate keys/deep nesting/top-level array/garbage; closed error codes; no traceback/path leak.
- Schema allowlist: unknown ops/extra/missing fields/bad IDs/injection/unit not allowlisted/cross-instance/digest mismatch/path traversal/absolute/wrong extension/NUL/backslash/oversized content.
- `SO_PEERCRED`: real agent UID/GID accepted; unrelated OS user rejected; configured mismatch; socket/dir permissions; peer log.
- File confinement: symlink target, symlinked parent, TOCTOU race, non-regular file, root-owned chain, atomic temp+rename, fsync, modes/owner verified, no outside file creation.
- No shell: static scan no shell imports/calls; fixed absolute binaries/argv; exec/shell ops unknown; `nft -f` argv only; systemctl argv only.
- Fuzz all RPC operations and frame decoder; rate/time limits; concurrency/race; helper restart/socket cleanup; fail closed.

### 2.6 Root-level Linux VM tests and Phase 4 gaps
- Dedicated VM harness boots clean snapshot per test; root runner; two OS users (agent UID and unrelated UID); systemd present; nftables present; network namespace optional; artifacts/evidence copied to host.
- **Real root systemd:** helper starts/stops/restarts/reloads allowlisted H2MP units; invalid unit rejected; failure/timeout handled; unit active/restart policy; systemd-analyze security review; CP/Agent stopped leaves core unit serving; reboot persistence.
- **nftables snapshot/apply/rollback:** seed unrelated rules including Docker-like NAT chains and port-forward rules (IPv4 + IPv6); apply H2MP rules; diff shows only `inet h2mp` changes; rollback restores exact prior table state; uninstall removes only H2MP table; helper rejects global chain flush; resolver file unchanged.
- **Cross-UID SO_PEERCRED:** Agent user allowed, unrelated user denied, peer log accurate.
- **Root-owned permissions:** verify dirs `0700`, keys `0600`, configs `0640`, correct owner; posture check detects loosened mode/symlink; Windows dev host not accepted as evidence.
- **Core↔authd:** official core connects over loopback HTTPS with local CA (`insecure:false`) or documented accepted fallback; wrong CA/secret fails; no public listener; core auth/accounting/kick works.
- **Installer/systemd hardening:** fresh/upgrade/uninstall/reboot on target distro matrix; signed artifact verification/tamper rejection; idempotent re-run; no unrelated host changes; no world-readable secrets; bootstrap secret TTY-only; port/TLS/posture scan.
- **Linux backup/restore:** modes/ownership preserved; clean-host restore with separate master/recovery keys; failed health check rollback; path traversal/symlink archive rejection.

### 2.7 Traffic accounting correctness
- Cumulative delta/reset/gap/missing-cursor tests matching WP5; duplicate/conflict/concurrent same event; 8-writer concurrency; out-of-order WAL/replay; crash process exit; WAL overflow/gap marker; core restart reset; never use `clear=true`; no invented/subtracted bytes.
- Quota integration: periods/reset anchors/timezones/actions; concurrent auth+usage; exact quota/reservation/overrun recorded; quota sweep; conflict reconciliation local-max + pending retry/dedupe; no double charge.
- Real core E2E: echo traffic → `/traffic` → Agent event → CP rollups totals match; restart core → reset marker + post-reset bytes counted; disable/expire/over-quota deny auth + kick active streams within poll bound; kick not ban; stats loopback/secret/port scan.

### 2.8 Offline behavior
- Snapshot signature/tamper/wrong key/instance/version replay/rollback; TTL 900 s deadline fail-closed new sessions; existing sessions continue; clock ahead/behind/monotonic cap/beyond skew; no snapshot deny; refresh; cache `0600`; no raw password.
- CP outage/reconnect: Agent keeps serving core, buffers WAL, snapshot expires fail-closed for new auth, reconnect reconciles events/dedupe/conflicts; Agent crash/restart; core crash/restart; disk-full WAL gap; rate-limit behavior.

### 2.9 Backup and restore tests
- Go WP8 matrix: archive/manifest creation, recovery key/plaintext canary absent, clean restore, partial restore isolation, failed health-check rollback, missing/wrong master key fail, archive byte flip/truncation/manifest field tamper/rehash without MAC rejected, path traversal/symlink/size rejected, backup-key/master-key rewrap.
- Linux integration: POSIX modes/ownership, CP SQLite backup + PostgreSQL consistent backup, node scope via Agent, remote upload, pre-restore backup, step-up+permission, audit; clean-host DR drill; retention expiry/secure deletion; canary scan.

### 2.10 REST API, CLI and frontend
- API: OpenAPI generated/checked; route success/error families; authz matrix; CSRF/Origin; idempotency same/different/concurrent; pagination/cursor tamper/expiry; validation errors/no stack traces; rate limit headers/trusted proxy; secret redaction; subscription headers/ETag/rate limit; no mutating GET.
- CLI: subprocess tests for exit codes/JSON/table; same service/API/audit/task records as UI/API; secret output only TTY/one-time; no secret in argv; confirmation/destructive flags; local vs remote context; config perms; `doctor` checks.
- Frontend: Vitest components; Playwright critical flows; CSP header/script policy; XSS canaries in config/logs/user data; no token localStorage/sessionStorage; cookie+CSRF; keyboard/a11y; UI cannot bypass API authz; embedded build asset hashes; browser compatibility per G-B20.

### 2.11 Failure injection, concurrency and security regression
- Failure injection: `kill -9`/stop CP/Agent/authd/helper/core separately; DB crash/immediate stop/lock timeout/disk full; helper unavailable; network partition/CP outage; clock jump; corrupt cache/WAL/backup archive; failed config apply/health check; failed update/rollback; failed restore/health check; migration failure; retention job interruption.
- Concurrency/race: `-race` on all concurrent code; parallel API requests/idempotency; concurrent task claims/leases; concurrent accounting/auth; long-poll enqueue/revoke races; session/TOTP/API key races; WebSocket? none; worker pools.
- Security regression: full `security-implementation-plan.md` matrix executed before Mode A gate (applicable subset) and MCPR; canary-secret scans across all artifacts; SAST/dependency/secret scans; static no-shell/no-insecure/default-credential checks; fuzz corpus; independent pen-test at M13.

## 3. Mandatory test evidence per milestone

| Milestone | Mandatory evidence (archived before acceptance) |
|---|---|
| M0 | CI local run log (format/vet/test/race/static/secret); placeholder build + version metadata; manifest verify valid/tamper/wrong-key tests; provenance check |
| M1 | Dual-dialect repository/migration contract test report; constraints/partial-index/audit-trigger/lock/concurrency report; schema/migration list |
| M2 | Auth/session/CSRF/TOTP/RBAC/API-key/rate-limit test report; audit hash-chain/tamper report; API conventions/OpenAPI contract report; secret canary scan |
| M3 | Root VM report: helper fuzz/schema, cross-UID peercred, symlink/path/modes, systemctl, nftables IPv4+IPv6 preservation/rollback, systemd-analyze, no-shell scan |
| M4 | Local Agent/operations tests: state machine, claim/lease, duplicate/conflict ack, crash re-ack, helper integration, race report |
| M5 | Core VM E2E: artifact verify, config apply/rollback, cert modes/SAN/pin, lifecycle, echo traffic, stats loopback, update-check disabled, CP/Agent stop survival, capability/config fixture tests |
| M6 | Core↔authd E2E (HTTPS `insecure:false` or accepted fallback), auth decision matrix, snapshot tamper/TTL/clock/quota policy, cache modes/no-raw-password, rate-limit report |
| M7 | Accounting/quota/session VM report: reset/gap/dedupe/concurrency/WAL/crash, quota boundaries, kick/disable behavior, stats port scan/canary |
| M8 | API contract/authz/idempotency/validation report; subscription format fixtures/real-client parse; CLI/API parity; OpenAPI diff; secret/argv checks |
| M9 | Playwright critical flows report; CSP/XSS/storage/a11y report; embedded build test; API authz bypass tests |
| M10 | ACME staging/mock issue/renew/fail report; DNS-token canary; panel TLS scan; firewall VM IPv4+IPv6 preservation/rollback; hopping/masquerade/SSRF tests |
| M11 | Audit/metrics/retention/disk-full report; backup/restore Linux DR + tamper/key/rotation report; update tamper/rollback report; installer VM matrix fresh/upgrade/uninstall/reboot; posture/port/TLS scan; Mode A full E2E; security regression subset; Mode A acceptance record |
| M12 | Go Agent protocol full matrix + NATed VM E2E; PostgreSQL production profile/concurrency/backup/PITR/crash report; multi-server/tenant isolation; remote ops/backup/update/decommission tests |
| M13 | Full security regression/pen-test report; distro/arch matrix; upgrade/downgrade/DR drill; performance/scale report; chaos/disk-full/clock report; SBOM/licence inventory; release ceremony/offline bundle; MCPR signed acceptance |

## 4. Phase 4 validation gap closure mapping

| Phase 4 gap | Required test design | Milestone | Gate | Evidence artifact |
|---|---|---|---|---|
| Real root systemd operations | Root VM helper starts/stops/restarts allowlisted units, failures/timeouts, systemd hardening | M3/M5 | G-C01 | VM systemd report |
| nftables snapshot/apply/rollback | Root VM seeded unrelated rules; apply/rollback/uninstall exact diff IPv4+IPv6; reject global flush | M3/M10 | G-C02 | VM nftables diff/rollback report |
| Preservation of unrelated firewall rules | Docker-like NAT chains, port-forward rules, resolver untouched | M3/M10 | G-C02 | VM diff + resolver checksum |
| Cross-UID SO_PEERCRED | Two OS users + Agent user; allow/deny/log; socket perms | M3 | G-C03 | VM peercred report |
| Root-owned file permissions/dir ownership | Stat owner/mode `0700/0600/0640`; loosen-mode posture detection; symlink reject | M3/M5/M11 | G-C04 | VM stat/posture report |
| Core-to-authd E2E authentication | Official core callback over loopback HTTPS verified; auth matrix; wrong CA/secret | M6/M7 | G-C05/G-C10 | VM auth E2E report |
| Production Go Agent protocol | Go reproduction of full WP3 matrix + remote NATed E2E + race/fuzz | M4/M12 | G-C06 | Go protocol integration report |
| Complete DB schema/migrations | Full schema dual-dialect contract tests, every migration path, constraints/indexes/audit | M1/M2+ | G-C08/G-C09 | DB contract/migration report |
| Linux backup/restore | Linux modes, clean-host restore, rollback, key custody/escrow, DB integration | M11/M12 | G-C11/G-C12 | DR/restore report |
| Installer and systemd hardening | Signed bundle VM fresh/upgrade/uninstall/reboot; tamper rejection; systemd-analyze; posture scan | M3/M11/M13 | G-C13/G-D03 | Installer VM matrix report |
| Per-session kick/online mapping | Core `/kick` one-shot + auth denial; session view mapping; no `/dump/streams` exposure | M7 | G-C10/G-B24 | VM session/kick report |
| Offline/online reconciliation | CP outage/reconnect, WAL, dedupe/conflict, TTL fail-closed, clock skew | M7/M12 | G-C14 | Offline E2E report |
| Audit append-only/hash chain | Both DBs triggers/roles, tamper detection, retention | M2/M11 | G-C09 | Audit tamper report |

## 5. CI pipeline and evidence retention

- **Stages:** format/lint/vet → unit/race → build static binaries (`CGO_ENABLED=0`, `-trimpath`, version ldflags) → manifest sign/verify test → DB contract tests (SQLite always; PostgreSQL service) → integration tests → frontend unit/Playwright → VM suite (scheduled/PR gated by labels) → security scans (SAST/dependency/secret/canary) → SBOM/provenance → artifact archive.
- **CI gates:** failing tests, race detector, vet, secret scan, dependency policy violation, unsigned/invalid manifest, missing migration checksum, OpenAPI diff, broken no-shell/no-insecure checks block merge/release.
- **Test environments:** local dev (unit/integration, SQLite; PostgreSQL optional), CI (Linux containers/services for non-root integration; VM runner for root tests), Linux VM matrix (distro snapshots), browser headless. No production secrets.
- **Fixtures:** config fixtures per core version; client parser fixtures (test-only dependencies, never production runtime); synthetic certificates/keys; seeded nftables rules; synthetic user/quota/time fixtures; archive traversal/tamper corpus.
- **Evidence retention:** test logs/JSON/JUnit, coverage summaries, fuzz corpus/crash files, VM transcripts/command outputs, screenshots/Playwright traces, scan reports, SBOM, benchmark reports stored with milestone evidence (repo docs/CI artifacts or workspace `research/` planning evidence; no secrets).
- **Defect policy:** flaky tests fixed/quarantined with issue; security test failures block gate; accepted risks only per `gate-matrix.md` E items with owner sign-off; no feature completion on mock/interface alone.
