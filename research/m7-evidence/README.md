# M7 Evidence Index — Accounting, Quota, Reservations, Sessions and Kick

- **Base:** M6 at `49aebae`; M0–M6 history/ADRs preserved.
- **Preflight + approved decisions:** `research/m7-preflight-report.md` (all ten decisions recorded in §15).
- **Completion report:** `research/m7-completion-report.md`.
- **Implementation commits:** `0593c81` (migration 0006/domain/repositories), `88e0515` (Agent poller/WAL/upload/sessions-kick), `1cb612a` (CP accounting/quota/reservations/gaps/APIs + authd offline quota reconcile), `af2c666` (real pinned-Core E2E harness/unit/docs), `2729f3c` (preflight decisions/completion report/evidence/progress) + hash-record follow-up.
- **Environment:** Windows Go `1.27.3` amd64 for portable tests/CI/build; WSL2 Ubuntu 24.04.5 root + systemd 255 for Linux/real pinned-Core tests; PostgreSQL 16.2 portable in WSL for dual-dialect contracts/upgrade; no GCC/CGO on Windows or WSL (race **NOT VERIFIED**).
- **Core provenance:** pinned official Hysteria `v2.14.1` commit `9e099131c474a699d2c310bab676d0d717c497f0`; reproducible build SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size `25313440` (`core-build.log`; full build output in `m7-linux-tests.log`). No Core modifications/fork/alternative core.

## Evidence files

| File | Command / source | Result |
|---|---|---|
| `gofmt.log` | `gofmt -l .` | PASS (no files need formatting) |
| `go-vet.log` | `go vet ./...` | PASS (`vet_exit=0`) |
| `go-test-all-windows.log` | `go test -count=1 ./...` | PASS (`test_exit=0`) all packages including M7 domain/agent/WAL/agentgw/authd/app/API/core/store/constraints tests; PostgreSQL DB tests skip without DSN (covered below) |
| `ci-windows.log` | `implementation/scripts/ci.ps1` | **CI: PASS** (`ci_exit=0`): gofmt/vet/full tests/fuzz seed/static/constraints/secret/provenance/build + M0 acceptance; race explicit NOT VERIFIED |
| `go-test-race.log` | `CGO_ENABLED=1 go test -race -count=1 ./...` | **NOT VERIFIED** — `cgo: C compiler "gcc" not found`, `race_exit=1` |
| `m7-linux-tests.log` | `implementation/scripts/m7-linux-tests.ps1` | **M7 LINUX TESTS: PASS** (`m7_script_rc=0`): reproducible pinned Core build; Linux portable authd suite 12/12 incl. offline quota IPC/reservation/restart + offline ledger tests; real root M7 E2E `TestM7OfficialCoreAccountingQuotaKickEndToEnd` PASS (17.14 s); SQLite/PostgreSQL contract suite incl. `M7AccountingQuotaContracts` PASS; PostgreSQL `TestPostgresM7MigrationUpgradeFromM6` PASS |
| `core-build.log` | excerpt of reproducible Core build from `m7-linux-tests.log` | PASS pinned commit/hash/size |
| `systemd-analyze-security.log` | `wsl bash research/m7-evidence/systemd-analyze.sh` | PASS agent **2.6 OK**, authd **2.8 OK**, helper **3.8 OK**, instance **3.0 OK**, server **4.6 OK** |
| `m6-regression-linux.log` | `implementation/scripts/m6-linux-tests.ps1` | **M6 LINUX TESTS: PASS** incl. authd portable 12/12 and real pinned-Core M6 E2E (36.54 s) |
| `m5-regression-linux.log` | `implementation/scripts/m5-linux-tests.ps1` | **M5 LINUX TESTS: PASS** incl. real pinned-Core M5 E2E (36.67 s) |
| `m4-regression-linux.log` | `implementation/scripts/m4-linux-tests.ps1` | **M4 LINUX TESTS: PASS** (real peercred/helper/agentgw/agent E2E) |
| `m3-regression-linux.log` | `implementation/scripts/m3-linux-tests.ps1` | **M3 LINUX TESTS: PASS** (root helper/systemd/nftables/peercred + SQLite/PostgreSQL 16.2 contracts incl. M7) |

## M7 real pinned-Core E2E (`TestM7OfficialCoreAccountingQuotaKickEndToEnd`)

Stack: actual pinned Core binary installed at `/usr/local/lib/h2mp/hysteria`, production `h2mp-instance@.service` transient systemd unit, real unprivileged `h2mp-agent` process (with real accounting IPC socket mode 0660 group `h2mp`), real unprivileged `h2mp-authd` process with `agent_accounting_socket`, root helper in-process, CP in-process with real SQLite DB/sockets/coordinator/Agent adapter. Coverage verified in `m7-linux-tests.log`:

- **Real Core traffic collection:** Agent fetches targets over authenticated peercred socket, polls loopback `/online` + `/traffic` (never `clear=true`), CP accepted event totals exactly match real Core cumulative counters for the user (`tx`/`rx`); repeated direct `/traffic` reads never clear/regress counters.
- **Durable WAL + restart reset:** Agent WAL stores target baseline/cursors/events; real Core unit restart resets cumulative counters to a lower value; Agent records a `counter_reset=true` event and CP totals add post-reset bytes without subtraction/invention; no negative bytes.
- **Quota disable + durable denial + kick:** after traffic, total quota limit set to current accepted usage with `action=disable`; sweep marks user `quota_exceeded`, enqueues `core.sessions.kick`; Agent executes internal `/kick` against real Core; existing official client tunnel is terminated; direct authd callback for the same user returns HTTP 200 `{ok:false}` (durable auth denial independent of one-shot kick); no `/dump/streams` route/client.
- **Secret canaries:** stats secret, callback secret and user credential absent from Agent/authd/helper/server logs; stats secret delivered only over authenticated Agent socket and cached `0600`.

## M7 authd portable/daemon Linux tests (`dist/authd.test` under WSL)

All PASS in `m7-linux-tests.log`:

- Existing M6 snapshot/TTL/skew/replay/tamper/rate-limit/PKI/listener/concurrency/CP-unavailable tests (9).
- `TestDaemonOfflineQuotaIPCReservationAndRestart`: real daemon listeners/control/PKI; CP unavailable; fake Agent accounting IPC provides durable local deltas; signed snapshot quotas + baseline; first offline auth allowed with persisted local reservation (`offline-accounting.json` `0600`); second denied at boundary; daemon restart reloads cached state/ledger and still denies; missing Agent IPC fails closed for a different quota-limited user.
- `TestOfflineAccountingQuotaReservationOverrunAndRenewal`: unavailable IPC/gap fail-closed; reservation exact/boundary/idempotency; local delta overrun recorded; activity-confirmed renewal; expiry without activity -> Held (still counted); persistence/reconcile report/ack idempotency.
- `TestOfflineAccountingLocalMaxConflictAndNotifyOnly`: local maximum wins stale CP baseline and records conflict; notify_only never blocks even over limit and records overrun; zero quota blocking denies.

## M7 portable test coverage (Go, Windows + Linux contracts)

- **Domain (`accounting_m7_test.go`):** UTC quota windows, RFC3339 UTC second anchor validation, month-end clamping, total zero window; atomic multi-quota evaluation, exact boundary, zero limit, reservation fit, held reserved counts, action precedence `disable > block_auth > notify_only`, notify_only non-blocking, payload hash determinism.
- **Agent (`accounting_wal_test.go`, `accounting_manager_test.go`):** cumulative deltas, zero deltas, Core reset counted post-reset, first-ever nonzero gap not charged, post-baseline first delta charged, overflow/backpressure cursor unchanged, corrupt WAL quarantine + explicit `wal_corrupt` gap + local overflow, upload batch/ack/replay/persistence, CP outage WAL retained across reopen and acked after recovery, real loopback stats HTTP poll/online/kick client tests, stats failure gap after 3 failures.
- **Agent gateway (`accounting_test.go`):** `/agent/v1/accounting/targets` authenticated GET, no query/replay-secret persistence, `/agent/v1/usage` strict decode/identity/scope delegation, provider-unavailable 503, wrong method/unknown body/identity rejection.
- **CP app (`accounting_test.go`):** quota replace/zero quota/actions, idempotent live reservation, atomic multi-quota denial, block_auth no kick, disable quota_exceeded + kick task, reset preserves raw totals/reservations/status and audits, reservation TTL -> held, fresh online-zero evidence releases held after gap resolution, gap fail-closed/evidence resolution/audit, out-of-order late sequence gap evidence retained, duplicate/conflict, notify_only no kick, offline reconcile idempotent held reservation/overrun/conflict.
- **API (`accounting_test.go`):** quota GET/PUT zero+normal, user usage, aggregated usage query/export CSV, audited reset, gaps list/resolve/double-conflict, sessions list, session/user kick, unauthenticated rejection + no-store headers.
- **Store contracts (`contract_m7.go`, SQLite + PostgreSQL 16.2):** zero quota storage/unique active/version/disable; source/restart event insert + window usage + bucket query; reset markers; reservation idempotency/sum/held/version conflict; gap idempotent key/open-affecting/evidence resolve/no delete; checkpoint monotonic; online evidence; offline overrun/conflict idempotency.
- **Migration/backup:** SQLite `TestSQLiteM7MigrationUpgradeAndBackupRestore` and PostgreSQL `TestPostgresM7MigrationUpgradeFromM6` (M6 v5 existing quota preserved, zero quota accepted, new tables/indexes, rerun no-op; SQLite `VACUUM INTO` backup/restore schema v6 integrity `ok`/rows/repository query).

## NOT VERIFIED / skipped / limitations

- `go test -race ./...` **NOT VERIFIED** (no GCC/CGO on Windows/WSL); no pass claimed.
- Windows PostgreSQL DB tests skip without `H2MP_TEST_POSTGRES_DSN`; PostgreSQL 16.2 coverage is in `m7-linux-tests.log` / `m3-regression-linux.log`.
- Core restart reset detection depends on cumulative counter decrease; equal-or-higher post-restart cumulative values are indistinguishable without a Core run ID (pinned Core has none); documented limitation, no invented bytes.
- Per-session kick granularity is user auth ID (all active connections) because M6 returns client user UUID as Core `id`; `/dump/streams` is never used/exposed (G-B24 documented limitation).
- Combined real-process CP stop/restart + Agent WAL replay + authd offline reconcile in one single harness was not executed; coverage is split across M7 E2E (real Core/kick/restart), M6 E2E (CP stop/offline snapshot/existing tunnel), M7 authd daemon test (CP unavailable + Agent IPC + restart), and Agent manager/CP reconcile tests.
- Not executed: full distro/arch VM matrix, production installer/config provisioning, signed upstream release/update, long fuzz campaigns, standalone host posture scanner, remote Mode B/mTLS/multi-server (M12), frontend/CLI/UI (M8–M9), ACME/firewall (M10), full backups/diagnostics/retention (M11/M13).
