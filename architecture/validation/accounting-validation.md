# Phase 4 — Traffic Accounting Validation (WP5)

- **Status:** COMPLETE (2026-12-19). Isolated accounting/dedupe/WAL PoC executed with SQLite 3.49.1.
- **PoC source:** `validation-poc/wp5_accounting/accounting_poc.py` (Python `sqlite3`; production will use Go `database/sql`/SQLite and PostgreSQL adapters).
- **Evidence:** `validation-poc/results/wp5_accounting_results.json`.
- **Scope:** cumulative counter deltas, duplicate/conflict detection, reset detection, sequence gaps, missing cursor baseline, concurrency, Agent WAL delayed/out-of-order/replay delivery, crash durability, backup consistency.

## 1. PoC schema subset

- `agent_cursors` — per `(agent_id, user_id)` last cumulative `tx/rx` and sequence.
- `traffic_usage_events` — `event_id`, `agent_id`, `agent_sequence`, `user_id`, `tx_bytes`, `rx_bytes`, `counter_reset`, window timestamps, `received_at`, `payload_hash`; constraints `UNIQUE(agent_id, agent_sequence)` and `UNIQUE(agent_id, event_id)`.
- `traffic_usage_buckets` — rollup counters keyed by tenant/user/instance/bucket/granularity (subset).
- `accounting_gaps` — gap markers with kind/detail.
- SQLite pragmas: `journal_mode=wal`, `synchronous=FULL`, `busy_timeout=15000`.

## 2. Results

| Test | Observed | Verdict |
|---|---|---|
| Cumulative deltas | Samples `(100,200) → (180,260) → (180,300)` produced deltas `100/200`, `80/60`, `0/40`; event totals `180/300` = bucket totals `180/300`; 3 events | **Passed** |
| Duplicate same event | Duplicate submission returned `duplicate`, totals unchanged `180/300` | **Passed** |
| Conflicting `event_id` payload | Rejected `conflict` ("same event_id with different payload"); totals unchanged | **Passed** |
| Reused `agent_sequence` with different event | Rejected `conflict` ("same agent_sequence already used by another event_id"); totals unchanged | **Passed** |
| Counter reset | Cumulative dropped from `180/300` to `30/40`: recorded reset markers, counted post-reset bytes `30/40` (delta), did not subtract old cumulative; next sample `(50,60)` added `20/20`; totals `230/360` | **Passed** |
| Missing-data gap | Sequence jumped `(5,7)` with a sample: recorded `sequence_gap` gap marker; counted only observed deltas (`+20/20`, totals `250/380`); no bytes invented for missing sequence | **Passed** |
| Missing cursor with non-zero first sample | First sample `tx=500,rx=700` with no cursor: recorded `initial_nonzero_counter` gap, charged **0/0**; next sample `+50/60` applied; totals `50/60` | **Passed** |
| Concurrent duplicate same event | 8 threads submit same `event_id`: 1 `applied`, 7 `duplicate`; totals `123/456`, event count 1 | **Passed** |
| Concurrent writers, 8 users | 8 threads × 10 events per user: no errors; each user totals `100/200`, 10 events | **Passed** |
| Agent WAL delayed/out-of-order | Pending events seq 1–5 shipped order `[2,1,4,5,3]`: seq 2,1,5,3 applied with immutable capture-time deltas; seq 4 arriving before 3 produced CP `sequence_gap` marker; late seq 3 applied and totals reached expected `400/500`; replay of all five returned `duplicate` ×5; conflicting replay `conflict`; CP gap marker retained as audit evidence | **Passed** |
| Crash durability / backup | Child process `os._exit(0)` after commit: row `crash-evt-1` (77/88) present after unclean exit; `PRAGMA integrity_check` = `ok`; backup copy totals `77/88` | **Passed** |

## 3. Conclusions and architecture implications

1. **Cumulative deltas + immutable per-event deltas are sufficient for correct aggregation.** Deltas are computed once at capture time from cumulative core counters and stored as non-negative event values; delayed/out-of-order delivery cannot corrupt totals.
2. **Dedupe must be enforced by database constraints inside the same transaction as bucket updates.** `UNIQUE(agent_id, agent_sequence)` and `UNIQUE(agent_id, event_id)` plus `payload_hash` prevent both double charge and silent mutation of an already-accepted event. Conflict handling must be surfaced (audit/alert) rather than treated as duplicate.
3. **Reset and gap semantics must never invent or subtract bytes.** A decreased cumulative counter is a reset: count the post-reset observed value (and mark `counter_reset`); a missing sequence creates a gap marker and charges only observed deltas. A first-ever nonzero cumulative sample without a cursor is not charged (baseline unknown) and is marked as a gap. This matches the Phase 3 rule and WP2 observed restart resets.
4. **Out-of-order delivery leaves gap markers even after late events arrive.** The gap marker is audit evidence of missing observation at the time; late events still apply once. Operators can distinguish resolved gaps from truly missing data.
5. **SQLite WAL with `synchronous=FULL` and busy timeout survived concurrent writers and an unclean child exit.** A backup taken from the DB after crash was consistent. Production Go code must use the same pragmas and transaction boundaries, and PostgreSQL must implement equivalent uniqueness/transaction semantics (validated separately in WP7).
6. **Agent WAL ordering matters less than durability and dedupe.** The PoC replayed all events after reconnect safely; production Agent must persist before send, retry until CP acks, never clear local WAL before durable ack, bound WAL size, and emit gap markers on overflow/drop.

## 4. Limitations

- Python/SQLite PoC only; no Go implementation, no real core `/traffic` polling loop integration (WP2 validated core stats semantics separately), no real network/Agent shipping.
- No PostgreSQL test in this PoC; WP7 validated the same uniqueness/transaction patterns in PostgreSQL 16.2.
- No multi-tenant scoping, retention jobs, rollup granularity (hour/day/month), quota counter updates, or device/session tables in the subset schema.
- Concurrency scale is small (8 threads); no contention/latency benchmark or long-running WAL growth test.
- Crash simulation was process exit after commit; not a power loss/kill during transaction or disk-full test.
- Backup tested via a copy operation in the PoC; encrypted backup semantics are validated in WP8 and DB backup API consistency in WP7.

## 5. Implementation gates

- Go repository/transaction implementation on SQLite and PostgreSQL with identical dedupe/conflict/reset/gap tests, including constraint error mapping.
- Real Agent poller: loopback stats poll without `clear=true`, monotonic baseline, restart detection, WAL durability, retry/ack, gap markers on overflow.
- Quota/rollup updates in the same transaction as event insert; test concurrent quota enforcement with auth decisions (WP6).
- Retention/partitioning tests and operational monitoring for gaps/conflicts.
