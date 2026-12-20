# M6 Evidence Index — Auth Daemon & User Authentication

- **Base:** M5 at `9738545`.
- **Preflight:** `research/m6-preflight-report.md` (approved decisions 1-A, 2-A, 3-A, 4-A recorded).
- **Completion report:** `research/m6-completion-report.md`.
- **Implementation commits:** `d7ba5d7` (auth daemon/snapshots/PKI/callback), `5ed6049` (users/credentials/profiles/policies/persistence/API/Core config), `84c9278` (CP authd socket/coordinator/units/harness/docs/constraints/build), `637bd10` (real Core wrong-secret/wrong-SAN/expired-cert E2E), `24bb76c` (preflight/completion/evidence/progress).
- **Environment:** Windows Go `1.27.3` amd64 for portable tests/CI/build; WSL2 Ubuntu 24.04.5 root, systemd 255, nftables 1.0.9 for Linux tests; PostgreSQL 16.2 portable in WSL for dual-dialect regression. No production deployment claim.

## Core provenance logs

| File | Source | Result |
|---|---|---|
| `core-build-repro.log` | `implementation/scripts/build-core.ps1` run twice | PASS both builds identical SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size `25313440`, `identical=True` |
| `core-version.log` | pinned source `git rev-parse/status/tags/remote` + `dist/hysteria-linux-amd64 version` under WSL | Clean pinned commit `9e099131c474a699d2c310bab676d0d717c497f0`, tags `app/v2.14.1`, `core/v2.14.1`, `extras/v2.14.1`, origin `https://github.com/apernet/hysteria.git`; version `v2.14.1`, BuildType `release`, Toolchain `go1.27.3`, linux/amd64, pinned quic-go |
| `systemd-analyze-security.log` | `wsl -u root bash research/m6-evidence/systemd-analyze.sh` | agent **2.6 OK**, authd **2.8 OK**, helper **3.8 OK**, instance **3.0 OK**, server **4.6 OK** |
| `gcc-check.log` | `go version`; Windows `gcc`; WSL `gcc` | Go `1.27.3 windows/amd64`; no Windows/WSL GCC |

## Test logs

| File | Command / source | Result |
|---|---|---|
| `gofmt.log` | `gofmt -l .` | PASS (`gofmt_exit=0`) |
| `go-vet.log` | `go vet ./...` | PASS (`vet_exit=0`) |
| `go-test-all-windows.log` | `go test -count=1 ./...` | PASS (`test_exit=0`) all packages including new authd/API/app/core/store/constraints tests; Windows PostgreSQL DB tests skip without DSN (PostgreSQL coverage below) |
| `ci-windows.log` | `implementation/scripts/ci.ps1` | **CI: PASS** (`ci_exit=0`) — gofmt/vet/full tests/fuzz seed/static/constraints/secret/provenance/build M0–M5 + authd binaries/M0 acceptance; race explicit **NOT VERIFIED** |
| `go-test-race.log` | `CGO_ENABLED=1 go test -race -count=1 ./...` | **NOT VERIFIED** — `cgo: C compiler "gcc" not found`, `race_exit=1` |
| `m6-linux-tests.log` | `implementation/scripts/m6-linux-tests.ps1` | **M6 LINUX TESTS: PASS** (`m6_script_rc=0`): reproducible Core build PASS; Linux portable authd tests 9/9 PASS; WSL root real pinned-Core E2E PASS (36.29 s) |
| `m5-regression-linux.log` | `implementation/scripts/m5-linux-tests.ps1` | **M5 LINUX TESTS: PASS** (`m5_reg_rc=0`) |
| `m4-regression-linux.log` | `implementation/scripts/m4-linux-tests.ps1` | **M4 LINUX TESTS: PASS** (`m4_reg_rc=0`) |
| `m3-regression-linux.log` | `implementation/scripts/m3-linux-tests.ps1` | **M3 LINUX TESTS: PASS** (`m3_reg_rc=0`): M3 root helper/systemd/nftables/peercred PASS; M2 SQLite/crypto/PostgreSQL 16.2 regression PASS including `M6ClientUserPolicyAndPortContracts` on SQLite and PostgreSQL; `LINUX_TEST_RC=0` |

## M6 Linux portable authd tests (`dist/authd.test` under WSL)

All PASS in `m6-linux-tests.log`:

- `TestSnapshotDecisionMatrixAndOfflinePolicy`: valid userpass/Argon2id/proxy_password allow; wrong credential; unknown user; disabled; expired user; credential expiry; `quota_exceeded` status; deleted; no snapshot; wall deadline; monotonic cap/clock rollback.
- `TestSnapshotValidationTamperReplaySkewAndReplacement`: tampered payload, wrong signing key, wrong instance/tenant, same-version replay, version rollback, future beyond/within skew, already expired, TTL >900, refresh v2, invalid update preserving prior valid snapshot.
- `TestSnapshotTTLZeroAndMultiInstanceIsolation`: TTL 0 immediately expired/no offline grace; per-instance cache isolation.
- `TestRateLimiterPerInstanceAndBounds`: per-addr/per-user buckets, cross-instance isolation, reset, bounded key map.
- `TestCallbackSecretVerifier`: CSPRNG uniqueness and constant-time verifier/no raw secret stored.
- `TestConfigStrictValidation`: strict JSON unknown/duplicate rejection, mode/path/limit bounds, owner-only config mode on POSIX.
- `TestPKICAAndLeafLifecycle`: CA key/cert modes, runtime CA `0644`, no CA key in runtime dir, runtime CA recreation, IP SAN `127.0.0.1`, trust/untrusted CA, expired leaf rejection, leaf renewal after 61 days, private file modes.
- `TestDaemonListenerIsolationPortCollisionAndInvalidSnapshot`: two listeners/credentials/certs; cross-instance secret 401; duplicate port structural rejection; occupied-port bind failure isolated; invalid snapshot one instance leaves other healthy.
- `TestDaemonRateLimitConcurrencyAndCPUnavailable`: CP concurrency max 1 via semaphore (second request 503, CP saw 1 concurrent decision), rate-limit counter/fail-closed, CP unavailable snapshot fallback.

## Real pinned-Core E2E (`TestM6OfficialCoreAuthdEndToEnd` in `m6-linux-tests.log`)

Test stack: actual pinned Core binary installed at fixed `/usr/local/lib/h2mp/hysteria`, production `h2mp-instance@.service` transient systemd unit, unprivileged `h2mp-authd` process (actual binary, UID `h2mp-authd`, GID `h2mp`), unprivileged `h2mp-agent` process (actual binary), root helper in-process, CP server in-process with real SQLite DB, real `/run/h2mp` sockets, real authd control/internal sockets, real systemd Core units. Production CP unit is not spawned as a separate OS process in this test; stopping CP cancels/closes the real CP server/sockets/coordinator.

Coverage verified:

- **Basic Authorization via URL userinfo:** official Core client with `auth: "alice:<generated-secret>"` succeeds only after authd verifies `Authorization: Basic` derived from `https://<instance-id>:<secret>@127.0.0.1:<port>/auth`; payload echo succeeds; Core config has `insecure:false`.
- **Callback contract:** direct HTTPS tests: valid -> 200 `{ok:true,id:<user-uuid>}`; missing/wrong Basic secret/wrong instance username -> 401; wrong user credential -> 200 `{ok:false,id:""}`; GET -> 405; wrong route -> 404; wrong content-type -> 415; malformed/duplicate-key JSON -> 400; oversized >4096 -> 413; untrusted CA TLS handshake fails; non-loopback interface cannot reach listener.
- **TLS trust:** Core process env contains `SSL_CERT_FILE=/run/h2mp-authd/ca.pem`; valid CA/IP SAN succeeds; wrong Core callback secret fails; wrong certificate SAN fails; expired trusted certificate fails; wrong runtime CA fails; restoring correct config/CA succeeds; runtime CA `0644`, CA key private `0600` not in runtime dir; authd process UID asserted.
- **Multi-instance isolation:** two instances get distinct allocated loopback ports, secrets, per-instance TLS certificates and snapshots; instance1 Basic credentials rejected by instance2 listener (401); instance2 own credentials accepted; both official clients succeed with CP live.
- **Offline snapshot policy:** CP stopped; after 2.5 s instance2 (policy TTL 1) rejects new auth (direct callback 200 `ok:false` and official client fails) while instance1 (TTL 900) still authenticates from signed snapshot; both Core units remain active.
- **Agent independence:** stop real Agent process -> new official client auth/echo succeeds; restart Agent -> heartbeat running and auth succeeds.
- **Authd unavailability/independence:** stop authd -> already-established client tunnel echo continues, new official client auth fails; restart authd from persisted state with CP still stopped -> new official client auth succeeds.
- **Audit/security:** authd decision audit events reach CP hash chain (`auth.client.success` observed), chain verification PASS, canary scan of API/audit/server/agent/authd logs/status for callback secret/user secrets/human password has no hits; file modes/ownership for instance config/tls/authd PKI/state/unit env verified; no plaintext human password in DB (Argon2id PHC only).

## NOT VERIFIED / skipped

- `go test -race ./...` **NOT VERIFIED** (no GCC/CGO on Windows/WSL); no pass claimed.
- Windows PostgreSQL DB tests skip without `H2MP_TEST_POSTGRES_DSN`; PostgreSQL 16.2 regression is in `m3-regression-linux.log` including M6 contracts.
- M6 root E2E is opt-in (`H2MP_M6_ROOT_TESTS=1`) and ran explicitly; M5/M4/M3 root tests ran in their own harnesses.
- Not executed: full distro/arch VM matrix, production installer/config provisioning, signed upstream release/update, long fuzz campaigns, standalone host posture scanner (M11/M13); M7 accounting/quota/session/kick; M8 subscriptions/CLI; M9 frontend; M10 ACME/firewall/panel TLS; M12 remote CP/mTLS/multi-server.
- CP process in M6 E2E is in-process with real sockets/DB/coordinator rather than the installed `h2mp-server.service` OS process; production unit flags are updated and CI builds the binary.

## Scope

Only M6 official Core auth integration (independent authd, callback/TLS, signed offline snapshots, users/credentials/profiles/policies, CP/API/Agent/helper/unit integration, docs/tests/evidence) changed. No schema migration, no ADR/architecture change, no new H2MP Go module dependency, no M7+ functionality. Existing untracked M2 fast-verification files preserved untouched.
