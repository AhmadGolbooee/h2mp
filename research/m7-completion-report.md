# M7 Completion Report — Accounting & Quota

- **Authorization:** M7 only (traffic accounting, cumulative counter deltas, durable Agent WAL, CP ingestion/dedupe/aggregation, quotas/reservations/enforcement, gaps/reconciliation, Auth Daemon offline quota integration, internal sessions/kick). M8–M13 were not implemented.
- **Date:** 2026-12-21
- **Base:** M6 at `49aebae`; M0–M6 history/ADRs preserved; untracked M2 fast-verification files preserved untouched.
- **Preflight/decisions:** `research/m7-preflight-report.md`; all ten decisions explicitly approved and recorded in §15.
- **Decision:** M7 complete within authorized scope; gates G-B06, G-B09, G-B24, G-C10, G-C14, G-E04 PASS with recorded evidence; G-C15/G-C16 remain PARTIAL; prior M0–M6 unrelated gates preserved; no M8+ gate closed.

## 1. Approved decisions and how they were implemented

1. **Quota consumption = `tx_bytes + rx_bytes`, shared per User across all Instances in the Tenant.** Events store immutable directional bytes; quota evaluation sums both directions over the current UTC quota window (`domain.QuotaWindow`, audited reset boundary). Quotas are user/profile subject-scoped at tenant level, not instance-scoped.
2. **Reservation = fixed 64 MiB configurable, 10-minute TTL, renewed every 5 minutes while activity is confirmed.** `app.Config` defaults `QuotaReservationBytes=64<<20`, `QuotaReservationTTL=10m`, `QuotaReservationRenew=5m` (validated bounds, test overrides supported). Live decisions reserve the fixed amount; sweep renews when fresh `/online` or newer accepted usage confirms activity. Authd config supports matching reservation bytes/TTL/renew.
3. **TTL leases; uncertain expired reservations remain Held until evidence-based reconciliation.** `quota_reservations` statuses `active|committed|released|held`; `held` counts against quota. Expiry with stale/missing online evidence -> `held` (`expired_uncertain`); fresh online-zero evidence with no open gap releases with evidence hash; held with online>0 returns to active. Authd offline leases behave identically and persist in `offline-accounting.json` (`0600`). Reservations are never deleted; commit/release/reconcile audited.
4. **All active User + Access Profile quotas pass atomically; precedence `disable > block_auth > notify_only`; `limit_bytes=0` allowed.** `domain.EvaluateQuotaSet` evaluates every enabled quota atomically with `used + reserved + requested_reservation <= limit` for blocking actions; zero quota denies blocking auth; notify-only never blocks. Migration 0006 relaxes `traffic_quotas` check to `limit_bytes >= 0` (SQLite table rebuild, PostgreSQL constraint replacement).
5. **Action semantics, audited reset/override, no release of uncertain reservations.** `disable` sets user status `quota_exceeded`, requires manual re-enable, not cleared by window reset, kicks active streams. `block_auth` rejects new auth only (no status change, no kick; existing connections continue). `notify_only` audits `quota.notify_only`, never blocks/kicks, usage continues. `POST /users/{id}/reset-usage` writes audited `usage_resets` marker; raw events immutable; active/held reservations untouched; disabled status stays. Quota create/update/disable/override audited with before/after limits.
6. **Offline decisions = signed baseline + durable Agent-local deltas + active reservations; local max wins; overrun/conflict recorded/reconciled; M6 TTL/skew/fail-closed preserved.** Signed snapshot format 1 adds optional per-user `gap_blocked`, `reserved_bytes`, `quotas[]` baseline/window fields. Authd fetches durable Agent-local state via peercred-protected Unix IPC, computes local usage/reservations, fails closed when quota state is unavailable/overflow, keeps local maximum across stale CP baselines, records conflicts/overruns, and reconciles on reconnect via `/internal/authd/v1/reconcile` (idempotent). TTL 900 s, future skew 60 s, monotonic rollback guard, existing sessions continue unchanged.
7. **Accounting gaps fail closed by attribution; evidence-based audited closure only.** Gaps (`open|reconciled`) are durable/queryable with optional user/instance attribution, interval, gap key, resolution/evidence SHA-256. `OpenGapsAffecting` blocks new auth for affected user/instance (null attribution broadens scope). API closure requires resolution + 64-hex evidence and appends audit; only open->reconciled transition; no delete/byte mutation/zeroing.
8. **Internal-only `/online` and `/kick` through Agent; never `/dump/streams`.** `core.StatsClient` adds loopback-only exact-auth `Online` and one-shot bounded `Kick`; no clear/dump methods. Agent polls `/online` with usage and uploads online evidence; sessions API lists auth-ID sessions from evidence; Agent tasks `core.sessions.list`/`core.sessions.kick` execute internally. Kick enabled for disabled/expired/deleted, manual, and over-quota **disable** only; block_auth/notify_only never kick. Model is user auth-ID kick = all active streams for user (M6 `id` = client user UUID), documented G-B24 limitation; durable denial is separate from one-shot kick; no `/dump/streams` route/client.
9. **`reset_anchor` RFC3339 UTC second precision; UTC windows; month-end clamping.** Strict parser rejects offsets/fractional seconds; formatting canonical `YYYY-MM-DDTHH:MM:SSZ`; quota window tests cover daily/weekly/monthly/year boundaries and month-end clamp (Jan 31 -> Feb 28 -> Mar 31).
10. **Forward-only migration 0006, dual-dialect, earlier migrations untouched, upgrade/backup tested.** `0006_accounting_quota` added to SQLite and PostgreSQL; 0001–0005 unchanged. SQLite/PostgreSQL M6->M7 upgrade tests preserve existing quotas and allow zero quota; SQLite backup/restore (`VACUUM INTO`) verifies schema v6/integrity/rows/repository query.

## 2. Implemented functionality

1. **Domain/accounting:** quota/window/anchor validation and evaluation, action precedence, reservation/gap/reset/checkpoint/online/offline types, canonical SHA-256 usage payload hash.
2. **Migration 0006 + repositories:** `quota_reservations`, `usage_resets`, `agent_usage_checkpoints`, `online_sessions`, `offline_overruns`, `offline_conflicts`; extended `accounting_gaps`; event `source`/`restart_id`; indexes/partial unique gap key; SQLite/PostgreSQL implementations and shared contract suite `M7AccountingQuotaContracts`.
3. **Agent accounting:** targets endpoint/client, sequential non-overlapping per-target stats poller (`/online` then `/traffic`, no query/clear), baseline/delta/reset handling, durable atomic WAL with sequence/event IDs/payload hashes/cursors/gaps/recent-acked ring, corrupt quarantine, bounded storage/backpressure, usage batch upload/ack/retry, target cache `0600`, pending heartbeat/status count.
4. **Secure Agent IPC:** optional Unix socket mode `0660`, peercred allowlist, aggregated local state API for authd (pending + recent acked since snapshot issue), overflow signaling, no stats secret.
5. **CP ingestion/aggregation:** authenticated Agent usage endpoint, strict validation/ownership (reject forged instance/tenant/server before mutation), per-event transactional dedupe/conflict/insert/hourly bucket/checkpoint/sequence-gap/quota update, unknown-user gap/reject, usage query/export (JSON/CSV, integer bytes, hour/day/month/total UTC buckets), gap query/resolve/reconcile.
6. **Quotas/reservations/actions:** quota GET/PUT replace, user usage view, audited reset, atomic multi-quota live decision + idempotent reservation, expiry/renewal/held/release/commit/reconcile, background + API sweep, user expiry sweep/kick, action semantics and audit.
7. **Authd offline accounting:** snapshot quota baselines/validation, signed-baseline + Agent IPC delta + local reservation evaluation, local max/conflict/overrun ledger, expiry->held, restart persistence, CP reconcile client/loop, decision audit reservation/quota fields.
8. **Sessions/kick:** `/online` evidence storage and list API, session/user kick APIs, Agent internal session tasks against real Core `/kick`, kick task target type `session` isolation, durable auth denial independent of kick, no `/dump/streams`.
9. **APIs/units/docs/tests:** additive APIs with existing auth/RBAC/tenant/CSRF/idempotency; Agent unit runtime directory; `docs/accounting-and-quota.md`, authd/persistence addenda; M7 Linux harness; real pinned-Core E2E.

## 3. Changed files and components

- **New:** `internal/domain/accounting_m7.go`; `internal/store/accounting.go`; `internal/store/{sqlite,postgres}/accounting.go`; `internal/store/storetest/contract_m7.go`; migrations `0006_accounting_quota.sql` (SQLite/PostgreSQL); `internal/agent/{accounting,accounting_wal,peercred_linux,peercred_other}.go` + WAL/manager tests; `internal/app/{accounting,accounting_ingest}.go`; `internal/api/{handlers_accounting.go,accounting_test.go}`; `internal/authd/{offline,agentclient,daemon_m7_linux_test,offline_test}.go`; `internal/core/stats_m7_test.go`; `internal/agentgw/accounting_test.go`; `internal/app/accounting_test.go`; `internal/helper/m7_integration_linux_test.go`; `scripts/m7-linux-tests.ps1`; `docs/accounting-and-quota.md`; `research/m7-preflight-report.md`, `research/m7-completion-report.md`, `research/m7-evidence/*`.
- **Modified:** `internal/domain/accounting.go`; `internal/store/{store.go,sqlite/repositories.go,postgres/repositories.go,storetest/contract.go,migrations/migrations_test.go,sqlite/sqlite_test.go,postgres/postgres_test.go}`; `internal/core/stats.go`; `internal/agent/{client,config,m5_core,runtime}.go`; `internal/agentgw/{handler,server}.go`; `internal/agentproto/protocol.go`; `internal/app/{authd,service}.go`; `internal/api/routes.go`; `internal/authd/{config,cpclient,daemon,keys,snapshot,types}.go`; `internal/server/{authd_internal,server}.go`; `internal/ops/registry.go`; `internal/helper/units/h2mp-agent.service`; `internal/testutil/repo_constraints_test.go`; `docs/{authd,persistence}.md`; `research/progress.md`.
- **Preserved:** M0–M6 prior commits/ADRs/architecture docs; migrations 0001–0005; untracked M2 fast-verification files.

## 4. Architecture and data flow

```text
Core (pinned v2.14.1, loopback /traffic + /online + one-shot /kick)
  <- Agent unprivileged process: poll /online then /traffic (exact auth, no clear)
       -> durable WAL (events/gaps/cursors/target baseline/online, atomic fsync+rename)
       -> /agent/v1/usage bounded batch (peercred/auth/timestamp/replay) -> CP
  <- Agent internal session tasks (core.sessions.list/kick) -> Core /kick (one-shot)
  <- Agent accounting IPC (Unix 0660 peercred) <- authd offline quota decisions (no secrets)
CP (h2mp-server unprivileged)
  -> transaction/event: dedupe/conflict + immutable event + hourly bucket + checkpoint
       + sequence gap + quota evaluation + disable status/kick task + audit
  -> quotas/reservations/reset/sweep/offline reconcile/gap resolve/usage/session APIs
  -> signed snapshots (additive quota baselines/reserved/gap_blocked) -> authd control socket
Authd (h2mp-authd unprivileged)
  -> live decision over CP Unix socket (quota reservation/deny)
  -> CP unavailable: signed snapshot + Agent IPC local deltas + local reservations
       + local-max/conflict/overrun ledger (0600) -> reconcile on reconnect
```

## 5. Core statistics collection behavior and no-clear proof

- Pinned Core `extras/trafficlogger/http.go` verified: `/traffic` cumulative in-memory `{id:{tx,rx}}`, resets on Core process restart; `clear=true` destructively clears map; `/online` in-memory counts; `/kick` JSON array sets one-shot `KickMap` consumed on next `LogTraffic`; `/dump/streams` exposes sensitive connection/stream metadata.
- `core.StatsClient.Traffic` always `GET /traffic` with exact `Authorization` and no query; `Online`/`Kick` loopback-only exact-auth with strict bounded decoding; no clear/dump methods/routes; Agent target endpoint returns stats secret over authenticated peercred socket only and never logs/audits it.
- Real pinned-Core M7 E2E verifies CP accepted event totals exactly match Core `/traffic` cumulative user bytes after official-client echo traffic; repeated direct `/traffic` reads never clear/regress; real Core unit restart resets counters to a lower value, Agent records `counter_reset=true`, CP totals add post-reset bytes without subtraction; no negative/invented bytes.
- Restart limitation: pinned Core exposes no run ID, so an equal-or-higher post-restart cumulative value is indistinguishable from no restart; documented in `docs/accounting-and-quota.md` and evidence README.

## 6. Agent WAL, delivery, crash and outage behavior

- `OpenAccountingWAL` creates `stateDir/accounting` `0700`/`wal.json` `0600`; load validates strict JSON; corrupt file is quarantined as `wal.json.corrupt.<timestamp>` and replaced with durable `wal_corrupt` gap (unknown interval preserved, local IPC reports overflow).
- `ApplyObservation` clones state, computes deltas/resets against durable cursors, appends events/gaps with stable IDs/sequence/payload hashes, updates cursors/target baselines/online in the same atomic write; only after persistence succeeds is in-memory state replaced. Capacity pressure writes `wal_overflow` gap and advances cursor without charging unknown bytes; if gap cannot be stored, backpressure returns with cursor unchanged.
- Initial baseline: `/online` seeds zero-baseline observations for connected users absent from `/traffic`; first successful target poll records target baseline; first-ever nonzero sample without prior baseline records `initial_nonzero_counter` gap (not charged); post-baseline first observed bytes are charged.
- Upload ack removes only acknowledged events/gaps after CP response and atomically persists; crash before ack replays safely (CP dedupe); crash after CP commit before ack returns duplicate. Recent-acked ring (bounded 512, 2 h) serves authd local deltas. CP outage: Agent keeps polling local Core and WAL retains pending events/gaps across restart; recovery upload clears after ack.
- Stats failure records `stats_unavailable` gap after 3 consecutive failures (once per episode); no auto-closure; CP resolution requires evidence/audit.

## 7. CP ingestion, aggregation, dedupe, conflicts and gaps

- Agent usage endpoint validates strict DTO, bounds (`<=64` events, `<=64` gaps, `<=32` online observations, `<=256` users/instance), Agent identity/server binding and every event instance ownership before any mutation (forged batch rejected 403/400). Payload hash is recomputed against canonical fields; structurally invalid/mismatched hash rejected.
- Event transaction: lock user row, classify existing `(agent_id,event_id)`/`(agent_id,sequence)` with payload hash (duplicate identical; conflict explicit), insert immutable event with source/restart metadata, increment hourly bucket, advance checkpoint max, detect sequence gaps (including late/out-of-order), evaluate quotas/actions, append audit. Conflicts/unknown users create durable gaps and per-event outcomes; never overwrite/charge conflicting forms.
- Out-of-order test: seq 1 then 4 records `sequence_gap`; late 2/3 apply once, totals include all four, gap evidence remains open; replay duplicate idempotent.
- Usage aggregation: UTC hourly buckets grouped into hour/day/month/total; user/server/instance/from/to filters; integer int64 with overflow rejection; JSON/CSV export no secrets.
- Gaps: idempotent `gap_key`, open-affecting query, evidence-only resolve (`resolution` + 64-hex evidence), audit, conflict on double resolve, no delete; unknown bytes never converted to zero.

## 8. Quota calculation, actions, resets and reservations (evidence summary)

- Domain tests: exact boundary (`used+reserved >= limit` exhausted), reservation fit boundary, zero quota blocking + zero notify-only nonblocking, notify-only over-limit allowed, held reserved counts, action precedence disable > block_auth > notify_only, UTC windows/month-end clamp, anchor strictness.
- App tests: PUT quotas daily block_auth + monthly disable atomically; live decisions reserve 200 idempotently; 750-byte accepted event -> block_auth denies new auth without status change/kick; switch action disable + next usage -> status `quota_exceeded` and `core.sessions.kick` task enqueued; reset audited/preserves raw totals/active reservations/status; advance 11 min + sweep -> held; fresh online-zero + resolve open gaps + sweep -> released; gap ingest blocks auth (`accounting_gap`), resolve with evidence unblocks; notify_only allows/audits/no kick; zero quota denies; offline reconcile imports held reservation/overrun/conflict idempotently.
- Store contract tests verify zero limit storage, unique active quota/period, optimistic version, reservation idempotency/sum/held/version conflict, gap idempotency/evidence resolve/no delete, checkpoint monotonic, offline overrun/conflict idempotency on both SQLite and PostgreSQL.

## 9. Authd offline quota, IPC and reconciliation evidence

- Snapshot validation accepts additive quota/reserved/gap fields and rejects invalid quotas/windows/anchors; M6 snapshot tests still pass.
- Authd offline ledger tests: unavailable IPC and gap-blocked user fail closed; reservation allowed/idempotent; reserved counts against second; local delta overrun denies and records overrun; confirmed Activity renews; no activity + expiry -> Held (counted); persistence/reopen; report/ack idempotency; local max wins stale CP baseline and records conflict; notify_only never blocks; zero blocking quota denies.
- Daemon Linux test `TestDaemonOfflineQuotaIPCReservationAndRestart`: real HTTPS listener/PKI/control socket, CP socket unavailable, fake Agent accounting Unix IPC; baseline 0 + local delta 450 + reserve 100 allowed at limit 600; second reservation denied; offline-accounting `0600` persisted; daemon restart from cached state/ledger still denies; missing Agent IPC fails closed for quota-limited different user.
- CP `ReconcileOfflineAccounting` validates tenant/instance/user/quota, imports reservations idempotently (`offline:<instance>:<key>`, held if expired/held), inserts overruns/conflicts idempotently, audits, triggers authd sync; tests cover duplicate report and held reservation source offline.

## 10. Sessions and kick (G-B24 model)

- `GET /instances/{id}/sessions` returns Agent-derived `/online` evidence (`session_id` = Core auth ID = client user UUID, online count, observed timestamp). Agent upload includes full per-instance online snapshot; absent users are updated to zero so stale evidence does not appear fresh. CP uses Agent observed_at (future >5 min rejected) for freshness, server time for update.
- `POST /users/{id}/kick` and `POST /instances/{id}/sessions/{session_id}/kick` enqueue `core.sessions.kick` Agent tasks targeting internal Core `/kick`; task target type `session` isolates from instance lifecycle active-target locks; duplicate active kick skipped. Agent fetches desired stats endpoint and calls one-shot Kick with bounded auth IDs. No `/dump/streams` route/client.
- Policy enforcement: disabled/expired/deleted status changes, expiry sweep, over-quota disable (both live decision and usage-induced transition) enqueue kick; block_auth/notify_only do not. Kick is not a ban: new auth is denied by user status/expiry/quota decision independently. Real Core E2E verifies disable -> kick task succeeded -> existing official tunnel echo fails -> direct callback returns `{ok:false}`.

## 11. Persistence, migration, upgrade and backup/restore evidence

- Migration 0006 dual dialect parity (SQLite/PostgreSQL same version/name), checksum/order preserved; migration parity test updated to 6 migrations; 0001–0005 files untouched.
- SQLite `TestSQLiteM7MigrationUpgradeAndBackupRestore`: seed v5 tenant/profile/user/quota (limit 123456), migrate to v6; quota preserved; insert zero-limit quota; verify all six new tables; rerun no-op; `VACUUM INTO` backup; reopen backup schema v6, quota count 2, `PRAGMA integrity_check=ok`, `quota_reservations` table and M7 repository query work.
- PostgreSQL `TestPostgresM7MigrationUpgradeFromM6`: seed v5 rows, migrate to v6, preserved quota 123456, zero quota insert, all new tables exist, rerun no-op, M7 repository query works. PostgreSQL contract suite includes M7; no production PITR claim (M12/M13).
- README/docs `docs/persistence.md` M7 addendum documents schema/indexes and recovery; `docs/accounting-and-quota.md` documents WAL/CP/authd crash recovery.

## 12. Security controls

- Core stats client loopback-only fixed dial, no proxy/redirect/DNS, exact Authorization, strict bounded JSON; no query/clear; no `/dump/streams`; internal `/online`/`/kick` only reached by Agent over authenticated sockets/tasks.
- Agent usage/targets endpoints require peercred, timestamp skew, request ID/replay protection (targets GET response containing write-only stats secret is not stored in idempotency/replay table), identity binding, strict bounds. Usage service re-validates Agent tenant/server and event instance ownership; forged batch rejected pre-mutation; unknown auth ID never auto-creates user.
- Tenant scoping in repositories/API/service; cross-tenant IDs return not-found/forbidden; RBAC/CSRF/idempotency middleware reused. No SQL/path injection: fixed parameterized SQL, validated IDs/names/anchors; no floating-point bytes; int64 overflow checks.
- Stats secret delivered over authenticated Agent socket only, cached `0600`, no logging/audit/status/export; authd snapshot has verifier material only (no raw credentials); offline ledger/state `0600`; Agent WAL/targets `0600`; unit hardening unchanged + Agent runtime directory.
- Secret canaries verified in M7 real-Core E2E (stats/callback/user secrets absent from logs), M6 audit canary, and export/log/audit tests; API auth/SEC headers/no-store preserved. Helper remains only root process; Core `hysteria`, Agent/authd unprivileged; no new root privilege.

## 13. Audit and redaction integration

- Audited actions include: `quota.created/updated/disabled/exhausted/notify_only/auth_denied/reservation.created/held/renewed/reconciled/offline_imported/offline.overrun/offline.conflict`, `accounting.gap.recorded/reconciled`, `accounting.usage.conflict`, `user.usage.reset`, `user.kick_requested`, `session.kick_requested`, `user.expired`, plus existing user/authd decision audit; authd decision events link optional `reservation_id`/`quota_action`.
- Audit appended transitively in same transaction for quota status/action/reset/gap/kick/runtime events; sanitized metadata; no credentials/stats/callback secrets. `VerifyChain` remains valid in M6/M7 E2E and audit tests; export endpoints emit no secrets.

## 14. Dependencies and license changes

- **No new H2MP Go module dependency**; `go.mod`/`go.sum` unchanged. Uses existing stdlib (`crypto/sha256`, `encoding/json`, `net/http`), existing `golang.org/x/sys/unix` extended to `internal/agent/` peercred (pinned existing version), existing SQLite/PostgreSQL drivers. Official pinned Core unchanged (same source commit/SHA/size). No fork/sing-box/alternative core/patches; no third-party accounting/billing service.

## 15. Tests executed and exact results

Logs in `research/m7-evidence/`:

| Check | Command / evidence | Result |
|---|---|---|
| Formatting | `gofmt -l .` (`gofmt.log`) | PASS (no files need formatting) |
| Vet | `go vet ./...` (`go-vet.log`) | PASS (`vet_exit=0`) |
| Full Windows suite | `go test -count=1 ./...` (`go-test-all-windows.log`) | PASS (`test_exit=0`) all packages incl. M7 domain/agent/WAL/agentgw/authd/app/API/core/store/constraints; PostgreSQL DB tests skip without DSN |
| CI gates | `scripts/ci.ps1` (`ci-windows.log`) | **CI: PASS** (`ci_exit=0`): gofmt/vet/full tests/fuzz/static/constraints/secret/provenance/build/M0 acceptance; race explicit NOT VERIFIED |
| Race detector | `CGO_ENABLED=1 go test -race -count=1 ./...` (`go-test-race.log`) | **NOT VERIFIED** — no GCC/CGO, `race_exit=1` |
| Core build | `scripts/build-core.ps1` via M7 script (`core-build.log`, `m7-linux-tests.log`) | PASS pinned `9e099131...c497f0` v2.14.1, SHA-256 `a6890bfd...53db2`, size 25313440 |
| M7 Linux suite | `scripts/m7-linux-tests.ps1` (`m7-linux-tests.log`) | **M7 LINUX TESTS: PASS** (`m7_script_rc=0`): portable authd 12/12; real root M7 E2E PASS 17.14 s; SQLite/PostgreSQL contracts incl. M7 PASS; PostgreSQL M6->M7 migration PASS |
| M6 regression | `scripts/m6-linux-tests.ps1` (`m6-regression-linux.log`) | **M6 LINUX TESTS: PASS** (authd 12/12 + real Core E2E 36.54 s) |
| M5 regression | `scripts/m5-linux-tests.ps1` (`m5-regression-linux.log`) | **M5 LINUX TESTS: PASS** (real Core E2E 36.67 s) |
| M4 regression | `scripts/m4-linux-tests.ps1` (`m4-regression-linux.log`) | **M4 LINUX TESTS: PASS** |
| M3/M2/PostgreSQL regression | `scripts/m3-linux-tests.ps1` (`m3-regression-linux.log`) | **M3 LINUX TESTS: PASS** incl. SQLite/PostgreSQL contracts/M7 migration |
| Systemd hardening | `research/m7-evidence/systemd-analyze.sh` | PASS agent 2.6 OK, authd 2.8 OK, helper 3.8 OK, instance 3.0 OK, server 4.6 OK |

M7 E2E detailed coverage in evidence README §real Core E2E: real pinned Core official client traffic -> Agent `/online`/`/traffic` -> WAL -> CP accepted totals equal Core counters; repeated reads no clear/regress; Core restart lower counter -> `counter_reset` event and additive totals; quota disable sweep -> `quota_exceeded` -> `core.sessions.kick` succeeded -> existing client tunnel fails -> new auth `{ok:false}`; stats/user/callback secret canary scans clean; Agent accounting IPC socket `0660`.

## 16. Tests not executed, skipped and reasons

- `go test -race ./...` **NOT VERIFIED** (no GCC/CGO on Windows/WSL).
- Windows PostgreSQL DB tests skip without `H2MP_TEST_POSTGRES_DSN`; real PostgreSQL 16.2 contract/upgrade tests executed in WSL (`m7-linux-tests.log`, `m3-regression-linux.log`).
- No single combined real-process harness for CP stop/restart + Agent WAL replay + authd offline reconcile + real Core simultaneously; components covered by split integration tests (M7 E2E real Core/kick/restart, M6 E2E CP stop/offline snapshot/existing tunnel, authd daemon offline IPC/restart test, Agent manager outage WAL/recovery test, CP reconcile idempotency test). This is recorded as an integration scope limitation, not claimed as one monolithic E2E.
- Per-session/connection mapping via `/dump/streams` not tested/used (explicitly rejected; auth-ID scope only). Equal-or-higher post-restart cumulative reset not detectable by pinned Core (no run ID). No multi-node/Mode B remote accounting (M12), no full backups/diagnostics/retention (M11/M13), no distro/arch VM matrix/signed release/long fuzz/posture scanner.

## 17. Gate-by-gate status

| Gate | Status | Evidence / remaining |
|---|---|---|
| G-B02 | **PASS (preserved)** | Existing Core config/unit invariants unchanged; M7 stats client adds internal Online/Kick only, no clear/dump; core tests + M7 E2E no-clear/secret checks |
| G-B06 | **PASS** | M6 verifier/snapshot/key custody evidence + M7 snapshot quota baseline/validation, offline quota/reservation/overrun tests, daemon IPC/restart, tamper/replay/canary evidence complete |
| G-B09 | **PASS** | Owner approved all ten decisions (preflight §15); TTL 900 s/skew 60 s/existing continue encoded; atomic quota/reservation/held/overrun/conflict reconciliation tests + real E2E |
| G-B24 | **PASS** | User/auth-ID kick model documented (all active streams for user; no per-session `/dump/streams`), online view from `/online` evidence, disable/expire/quota disable kick + durable denial tests; no dump exposure |
| G-C10 | **PASS** | Real pinned-Core E2E traffic accounting/restart/no-clear/quota disable/kick/one-shot vs durable denial/canaries; loopback/secret tests |
| G-C14 | **PASS** | Authd daemon offline quota + Agent IPC + restart, Agent WAL CP outage/recovery, snapshot TTL fail-closed (M6), CP reconcile/conflict/local-max tests, real Core restart; split-harness limitation documented |
| G-C15 | **PARTIAL** | M7 log/audit/API/export canaries; full backups/diagnostics/retention/CLI/UI canary coverage remains M8–M13 |
| G-C16 | **PARTIAL** | M7 API RBAC/auth/CSRF/tenant tests; full CLI/UI/step-up matrix remains M8/M9 |
| G-E04 | **PASS** | Owner risk acceptance recorded; bounded TTL/skew/existing-session continuity/offline overrun recording/conflict reconcile/gap fail-closed tests complete |
| G-C01/C04/C06/C07/C05 etc. | Preserved prior M5/M6 statuses | No unrelated gate closed; no M8+ gate closed |

## 18. Remaining risks and limitations

- Auth-ID kick scope terminates all active streams for a user; no per-session mapping. Kick is one-shot; durable denial relies on status/expiry/quota decision. Race between reconnect and kick is bounded by auth denial/poll bound.
- Core restart detection cannot see equal/higher cumulative reset without Core run identity; documented, no fabrication/subtraction.
- Offline authd disable cannot change CP status; local deny only until CP/kick; offline reservations held may reduce availability until evidence-based reconcile; CP reconcile/offline overrun/conflict records are idempotent but rely on authd reconnect loop.
- Quota/usage queries use hourly buckets and `from`/`to` filter on UTC bucket starts; sub-hour partial-window exactness is not claimed (window boundaries are UTC hour/day/month).
- Held reservations may accumulate under missing online evidence/gaps until resolved; this is intentional conservative fail-closed behavior requiring operator evidence.
- PostgreSQL production TLS/roles/PITR/multi-replica and remote Agent transport remain M12/M13; G-C15/G-C16 partial; race not verified.

## 19. Git commits

- `0593c81` — M7: add accounting/quota migration 0006, domain evaluation and dual-dialect repositories
- `88e0515` — M7: add Agent stats poller, durable accounting WAL, usage upload and internal sessions/kick
- `1cb612a` — M7: implement CP accounting/quota/reservations/gaps/sessions APIs and authd offline quota reconciliation
- `af2c666` — M7: add real pinned-Core E2E harness, Agent unit runtime dir and accounting/quota documentation
- `2729f3c` — M7: add preflight decisions, completion report, evidence and progress log (+ this hash-record follow-up commit)
- No prior history rewritten; untracked M2 fast-verification files preserved untouched.
- Prior history preserved (`49aebae` M6 + earlier); untracked M2 fast-verification files preserved untouched.

## 20. Scope confirmation and stop

- **No M8–M13 functionality implemented:** no subscriptions/portal renderers, complete CLI/API sweep, web frontend, ACME/DNS/firewall/panel TLS, full backup/restore/update engine, remote mTLS Agent transport, multi-server/tenant central profile, full notifications/jobs/retention, or release hardening beyond M7/migration 0006/tests/evidence described here.
- No ADR/architecture redesign; no modified Core/sing-box/alternative core; no new module dependency; migrations 0001–0005 untouched; no `/dump/streams` exposure; no `clear=true`.
- **M7 STOPPED at completion. M8–M13 remain unauthorized; wait for explicit user approval.**

## 21. Review/acceptance and evidence pointers

- Preflight + approved decisions: `research/m7-preflight-report.md`.
- Evidence index/logs: `research/m7-evidence/README.md`, `m7-linux-tests.log`, `ci-windows.log`, `go-test-all-windows.log`, `go-test-race.log`, `gofmt.log`, `go-vet.log`, M3–M6 regression logs, `systemd-analyze-security.log`, `core-build.log`.
- Documentation: `implementation/docs/accounting-and-quota.md`, `implementation/docs/authd.md` §9, `implementation/docs/persistence.md` §5; `research/progress.md` M7 section.
- Acceptance recommendation: accept M7 within authorized scope with documented limitations (auth-ID kick scope, restart reset detection limit, split combined offline E2E harness, race NOT VERIFIED); G-B06/B09/B24/C10/C14/E04 closed with evidence; G-C15/C16 remain PARTIAL; M8+ not started.
