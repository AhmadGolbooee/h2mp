# Accounting, Quota, Reservations and Sessions (M7)

- **Status:** M7 implementation documentation (2026-12-21). Mode A local deployment; PostgreSQL adapter parity is tested but remote/multi-node accounting reconciliation remains M12.
- **Approved policy decisions:** recorded in `research/m7-preflight-report.md` §15 and binding on this implementation.
- **Core:** pinned official Hysteria `v2.14.1` commit `9e099131c474a699d2c310bab676d0d717c497f0`; no Core patches/fork/alternative core.

## 1. Concepts kept separate

| Concept | Storage / representation |
|---|---|
| Observed traffic | Core loopback `/traffic` cumulative `tx`/`rx`; Agent computes immutable deltas in `traffic_usage_events` after WAL durability |
| Accepted accounting events | `traffic_usage_events` rows accepted by CP dedupe/conflict rules (unique `(agent_id, agent_sequence)` and `(agent_id, event_id)`; canonical payload hash) |
| Aggregated usage | `traffic_usage_buckets` hourly rollup maintained in the same transaction as event insert; queries aggregate integer bytes by UTC hour/day/month/total and direction |
| Reserved quota | `quota_reservations` (`active`/`held` counted; `committed`/`released` not counted). Fixed configurable amount (default **64 MiB**), TTL **10 min**, renewed every **5 min** while activity is confirmed |
| Committed quota consumption | Sum of accepted `traffic_usage_events.tx_bytes + rx_bytes` inside each quota's current UTC window, adjusted only by audited `usage_resets` markers |
| Uncertain / missing usage | `accounting_gaps` rows (never converted to zero, never deleted); unresolved gaps fail closed for affected user/instance/tenant |

Quota consumption metric is **`tx_bytes + rx_bytes`**, shared by a User across all Instances in the Tenant.

## 2. Agent collection and durable WAL

- **Targets:** Agent fetches `GET /agent/v1/accounting/targets` over the peercred-protected Agent socket. Response contains active instances' loopback stats listen/secret (write-only; never logged) and poll interval. Targets are cached in `stateDir/accounting-targets.json` (`0600`) so polling continues through CP outages.
- **Polling:** single non-overlapping loop polls due targets sequentially (`/online` first, then `/traffic`). `/traffic` is always `GET` with exact `Authorization` and no query (`clear=true` is never used). `/online` seeds a zero baseline for connected auth IDs that have not yet produced a `/traffic` entry; first-ever nonzero sample with no prior target baseline is recorded as `initial_nonzero_counter` gap and not charged. `StatsClient` exposes no clear/online-public/dump/kick-public surface; Agent uses `Online`/`Kick` only internally.
- **Deltas/resets:** increasing counters produce non-negative delta events; a decrease marks `counter_reset=true` and counts post-reset observed bytes (never subtracts); overflow produces an explicit gap. No negative/invented bytes.
- **WAL:** `stateDir/accounting/wal.json` (`0600`) stores next sequence, pending events, pending gaps, recent-acked ring, durable per-instance/user cursors, latest online evidence and target baselines. Every observation is persisted atomically (temp + fsync + rename) before in-memory cursors advance. Corrupt WAL is quarantined (`wal.json.corrupt.<timestamp>`) and replaced with an explicit `wal_corrupt` gap; it never silently resets baselines.
- **Capacity/backpressure:** bounded events (default 10000), gaps (512), bytes (16 MiB). On event capacity pressure Agent writes a `wal_overflow` gap and advances cursor without inventing bytes; if even the gap cannot be stored, backpressure leaves cursors unchanged so the next poll recomputes the larger delta.
- **Upload:** bounded `POST /agent/v1/usage` batches (<=64 events/gaps, <=64 KiB). CP returns per-event outcomes and accepted gap IDs. Agent removes WAL records only after durable acknowledgement; CP commit followed by Agent crash replays safely as duplicate.
- **Local IPC for authd:** optional Unix socket (`accounting_socket`) mode `0660`, peercred-restricted (configured UID/GID or Agent EUID), `GET /v1/accounting/local-state?instance_id=...&since=...` returns aggregated pending events plus recent-acked events since the snapshot issue time. No stats secret is exposed; overflow reports fail closed.
- **Core restart limit:** pinned Core counters are in-memory only with no run-ID. A restart is observable only when cumulative counters decrease; if post-restart cumulative bytes are numerically >= pre-restart cumulative bytes, the pinned Core does not expose the reset. This is a documented G-C10/G-B09 limitation; Agent never invents resets.

## 3. CP ingestion, aggregation and gaps

- `POST /agent/v1/usage` is peercred/identity/timestamp/replay protected and bound to the Agent's tenant/server; all event instances must belong to that tenant and Agent server (forged events rejected before mutation). Strict DTO decode, bounds, non-negative bytes, int64 sum overflow check, SHA-256 payload hash verification.
- Each event is applied in a transaction: lock user row (PostgreSQL `FOR UPDATE`; SQLite `BEGIN IMMEDIATE`), classify duplicate/conflict by `(agent_id,event_id)` / `(agent_id,sequence)` + payload hash, insert immutable event, update hourly bucket, advance checkpoint monotonically, detect sequence gaps, and evaluate quotas. Duplicate identical = idempotent; conflict = explicit conflict + gap + audit, never overwrite/charge.
- Unknown auth IDs never create users; CP records an instance-attributed `unknown_user` gap and returns `rejected` so Agent stops retrying.
- Aggregation uses hourly buckets with integer bytes; `GET /api/v1/usage` supports `user_id`, `server_id`, `instance_id`, `from`, `to`, `granularity=hour|day|month|total`; `GET /api/v1/usage/export?format=json|csv` exports no secrets.
- Gaps have kind, detail, optional user/instance attribution, start/end, status `open|reconciled`, evidence SHA-256 and resolver. `OpenGapsAffecting(user, instance)` matches user-null/instance-null broad attribution. Only `POST /api/v1/accounting/gaps/{id}/resolve` with explicit resolution + evidence hash closes a gap, appends audit `accounting.gap.reconciled`, and preserves unknown bytes.

## 4. Quotas, actions, resets

- Schema: `traffic_quotas` (`subject_type=user|access_profile`, `period=daily|weekly|monthly|total`, `limit_bytes >= 0`, `reset_anchor` RFC3339 UTC second precision, `action=disable|block_auth|notify_only`, unique active per subject/period). Migration `0006` allows `limit_bytes = 0` (denies any new auth for blocking actions).
- All enabled quotas for the user and their access profile are evaluated atomically with `used + reserved + requested_reservation <= limit` for blocking quotas. Notify-only never blocks. Action precedence: `disable > block_auth > notify_only`.
- `disable`: user status becomes `quota_exceeded`; requires manual enable; window reset does not auto-enable; active streams kicked via Agent. `block_auth`: rejects new auth only; no status change/kick; existing streams continue. `notify_only`: audits `quota.notify_only`, never blocks or kicks, usage continues.
- `PUT /api/v1/users/{id}/quota` atomically replaces enabled user quotas (audited create/update/disable). `GET /api/v1/users/{id}/usage` reports raw accepted totals, per-quota used/reserved/remaining/window, resets, online. `POST /api/v1/users/{id}/reset-usage` writes an audited `usage_resets` marker (`reset_at + 1ns` effective boundary); raw events remain immutable; active/held reservations are never released; disabled status remains.
- Quota windows use UTC and `domain.QuotaWindow` with month-end clamping; `reset_anchor` is parsed/validated as RFC3339 UTC seconds.

## 5. Reservations and reconciliation

- Live CP decision (`POST /internal/authd/v1/decision`) checks credentials/status/expiry, open gaps (fail closed `accounting_gap`), then atomic quota evaluation and creates an idempotent (`decision:<decision_id>`) active reservation for quota-limited users with the configured fixed amount (default 64 MiB) and TTL (10 min). Denial due `disable` updates status + enqueues kick in the same transaction.
- Sweep (server background every 30 s default + `POST /api/v1/accounting/sweep`): renews active leases every 5 min when online evidence or a newer accepted usage event confirms activity; an expired active lease with fresh online-zero evidence is released with evidence hash; with missing/stale evidence it becomes **held** (counted). Held leases are released only by fresh zero-online evidence with no open gap affecting the user/instance, or converted back to active if online > 0. Reservations are never deleted.
- Offline authd ledger (`authd state_dir/offline-accounting.json`, `0600`): reservations (`active`/`held`), overruns (max bytes per quota/window), conflicts (stale CP baseline) and local-max usage per quota/window. Expiry alone moves local leases to held. Reconcile loop sends pending records to `POST /internal/authd/v1/reconcile`; CP imports idempotently (`offline:<instance>:<key>`), records held/active reservations, `offline_overruns`, `offline_conflicts` and audits; authd removes acked records.

## 6. Offline authd quota decisions

- Signed snapshot format remains format 1 with additive optional user fields: `gap_blocked`, `reserved_bytes`, `quotas[]` (`id`, subject_type, period, limit_bytes, reset_anchor, action, baseline_used_bytes, window_start/end). M6 snapshots without these fields remain valid.
- On CP unavailable authd verifies credential/status/expiry/TTL/skew as M6, then for users with quotas requires Agent IPC local deltas (`agent_accounting_unavailable` fail-closed if unavailable; `accounting_gap` if overflow/gap). It computes each quota window at decision time: baseline applies only if snapshot window equals current window; local deltas are summed inside the current window; snapshot reserved + local active/held reservations count; local maximum per quota/window wins stale CP baselines and records conflicts; overruns are recorded; blocking quotas enforce exact reservation fit; allowed decisions persist an idempotent local reservation before returning allow.
- M6 TTL 900 s, max future skew 60 s, fail-closed new auth, existing sessions continue, monotonic rollback guard and snapshot signature/version checks are unchanged. Offline `disable` cannot mutate CP status; it denies new auth locally; existing streams continue until CP/kick evidence. No `/dump/streams`.

## 7. Sessions and kick (G-B24 model)

- Agent internal `/online` evidence is uploaded with usage batches (`online[]` with observed_at) and stored in `online_sessions`; `GET /api/v1/instances/{id}/sessions` lists session ID = Core auth ID (client user UUID) with online count. No `/dump/streams` route/client exists; no public Core stats exposure.
- Internal-only `/kick` is executed by Agent task `core.sessions.kick` with a bounded list of auth IDs. Because M6 returns the client user UUID as Core `id`, **kick scope is the user auth ID = all active streams for that user** (documented G-B24 limitation; per-connection mapping via `/dump/streams` not used). Core `/kick` is one-shot and consumed on the next traffic log; it is not a ban.
- Kick policy: disabled/expired/deleted users, manual user/instance kick, and over-quota **disable** only. `block_auth`/`notify_only` never kick. Durable denial is independent: user status/expiry/quota decision at authd/CP denies new auth even after the one-shot kick is consumed.
- Expiry sweep transitions active expired users to `expired` and enqueues kick; `SetUserEnabled(false)`, delete, status patch to disabled/expired/quota_exceeded also enqueue kick tasks inside the mutation transaction (best-effort no-op if no local Agent/active instance). Task target type `session` isolates kick from instance lifecycle active-target uniqueness; duplicate active kick is skipped.

## 8. Configuration

- **CP `app.Config`:** `AccountingPollInterval` (5 s), `QuotaReservationBytes` (64 MiB), `QuotaReservationTTL` (10 min), `QuotaReservationRenew` (5 min), `AccountingSweepInterval` (30 s), `AccountingOnlineFresh` (30 s). Zero values default for backward compatibility; invalid bounds rejected.
- **Agent JSON (additive optional):** `accounting_socket` (e.g. `/run/h2mp-agent/accounting.sock`; empty disables IPC), `accounting_allowed_uid`, `accounting_allowed_gid` (peer allowlist; default Agent EUID). Unit adds `RuntimeDirectory=h2mp-agent` mode 0755 and write access; recommended socket group is `h2mp` (0660) so authd can connect. Agent WAL limits are options (defaults 10000 events, 16 MiB, 512 gaps).
- **Authd JSON (additive optional):** `agent_accounting_socket`, `reservation_bytes`, `reservation_ttl_seconds`, `reservation_renew_seconds`; zero values use approved defaults.
- **Core:** no config change; loopback stats listen/secret/update-check invariants unchanged.

## 9. Migration 0006 and recovery

- Forward-only `0006_accounting_quota` (both dialects): rebuilds/relaxes `traffic_quotas` check to `limit_bytes >= 0` (SQLite table rebuild preserves rows/indexes), adds `traffic_usage_events.source/restart_id` + window indexes, extends `accounting_gaps` with interval/status/gap_key/resolution/evidence fields + partial unique gap key, creates `quota_reservations`, `usage_resets`, `agent_usage_checkpoints`, `online_sessions`, `offline_overruns`, `offline_conflicts` + indexes. Migrations 0001–0005 are byte-for-byte unchanged; checksums/ordering preserved.
- Upgrade tests: SQLite and PostgreSQL seed M6 (v5) rows including an existing quota, migrate to v6, verify preservation and zero quota acceptance, rerun no-op, and exercise M7 repository queries. SQLite also verifies `VACUUM INTO` backup/restore with schema v6, integrity `ok`, preserved quota rows and M7 tables.
- Crash recovery: Agent WAL temp+fsync+rename and corrupt quarantine; CP event+bucket+checkpoint+quota+audit single transaction; reservation/user locks; authd offline ledger atomic write; startup cached snapshot + ledger reload. Core restart handled as above.

## 10. APIs (additive, existing auth/RBAC/tenant/CSRF/idempotency)

- `GET/PUT /api/v1/users/{id}/quota` (`quota:write`)
- `GET /api/v1/users/{id}/usage` (`user:read`)
- `POST /api/v1/users/{id}/reset-usage` (`quota:write`, audited)
- `POST /api/v1/users/{id}/kick` (`session:kick`)
- `GET /api/v1/instances/{id}/sessions` (`session:read`)
- `POST /api/v1/instances/{id}/sessions/{session_id}/kick` (`session:kick`)
- `GET /api/v1/usage`, `GET /api/v1/usage/export` (`usage:read`)
- `GET /api/v1/accounting/gaps` (`usage:read`)
- `POST /api/v1/accounting/gaps/{id}/resolve` (`quota:write`, evidence required)
- `POST /api/v1/accounting/sweep` (`quota:write`)

## 11. Known limitations

- Per-session/connection kick granularity is not available without `/dump/streams`; kick is per user auth ID (all streams) and one-shot.
- Core restart detection relies on counter decrease; equal-or-higher post-restart cumulative values are indistinguishable without a Core run identity.
- Quota shared across tenant instances; no per-instance quota in M7 schema.
- `disable` maps to `quota_exceeded` status (manual enable required); offline disable cannot mutate CP and only denies local new auth until CP/kick.
- No remote Mode B accounting transport/mTLS in M7 (M12); no notifications beyond audit (`notify_only` audits; alerting engine M11); no `/usage/export` async large-range job (bounded sync).
- Race detector NOT VERIFIED on this host (no GCC/CGO); Windows PostgreSQL tests skip without DSN and were run on PostgreSQL 16.2 in WSL.
