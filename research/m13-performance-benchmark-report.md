# M13 Performance, Capacity and Storage Benchmark Report

## 1. Environment and method

- Host: WSL2 Ubuntu 24.04, Linux 6.18.58.1-microsoft-standard-WSL2 x86_64,
  Intel Core i5-8250U (reported 8 logical CPUs), 3.7 GiB WSL VM, Go 1.27.5.
- Real code paths: httptest TLS gateway with real mTLS Agent enrollment/request
  signing for Agent heartbeat/short-poll/usage upload; real API handler/service
  with SQLite or real PostgreSQL 16.2 for dashboard/metrics/users/login;
  authd snapshot HMAC decision benchmark; production Argon2id params for admin
  login (64 MiB, t=2, p=1).
- 100 iterations per benchmark (authd 100,000 iterations), count=1, sequential
  single-client loops; these are characterization measurements, not saturation
  or multi-host soak results.
- Evidence: `benchmark-sqlite.log`, `benchmark-postgres.log`,
  `benchmark-authd.log`, `benchmark-environment.txt`,
  `storage-growth-{sqlite,postgres}.json`.

## 2. Campaign-defined targets and results

No numeric targets existed in the repository (OQ-28 only gave qualitative
guidance: moderate fleet of tens–hundreds of nodes, single-host users in
thousands). The following benchmark envelope was defined for this M13 campaign
from that baseline and the actual personal-use deployment profile (100 remote
nodes, ~1,000 registered users, agent heartbeat 15 s, long-poll 25 s with
short-poll fallback, 5 s accounting poll); owner acceptance is part of final
sign-off. It is explicitly a campaign-defined target, not a pre-existing owner
threshold.

| Operation | Campaign target | SQLite measured (100x) | PostgreSQL 16.2 measured (100x) | Verdict vs target |
|---|---|---|---|---|
| Agent heartbeat | ≥ 20/s | 102.2/s (9.78 ms) | 137.0/s (7.30 ms) | PASS |
| Agent short-poll (wait=0) | ≥ 100/s worst-case short poll | 108.2/s (9.24 ms) | 131.4/s (7.61 ms) | PASS |
| Usage event upload (single-event) | ≥ 50 events/s | 85.6/s (11.68 ms) | 89.1/s (11.22 ms) | PASS |
| Authd HMAC credential decision | ≥ 1,000/s | 408,595/s (2.45 µs) | n/a (DB-independent) | PASS |
| Admin login (production Argon2id) | mean ≤ 500 ms | 162.3 ms (6.16/s) | 128.4 ms (7.79/s) | PASS |
| Dashboard API | ≥ 20 req/s | 111.0/s (9.01 ms) | 113.3/s (8.83 ms) | PASS |
| Metrics query (1000 seeded rows) | ≥ 50 queries/s | 77.4/s (12.92 ms) | 84.4/s (11.85 ms) | PASS |
| Users list (100 users, limit 50) | ≥ 20 req/s | 51.6/s (19.36 ms) | 29.1/s (34.32 ms) | PASS |

Earlier same-code run (first benchmark execution) showed SQLite 104–174/s
heartbeat/API and PG 137 heartbeat/148 poll/68.6 usage events/s; run-to-run
variance on the shared WSL2 host is visible, so document measured ranges rather
than guarantee a fixed rate. The final numbers above are from the final source
state (`0979bb9` test commit; production code same as `a9b4d17`).

## 3. Capacity interpretation

- At 100 nodes with 15 s heartbeats: ~6.7 heartbeats/s; measured ~15–20× headroom.
- At 100 nodes long-polling (25 s hold + wakeups): low background poll rate;
  even worst-case 1 s short polling (~100/s) fits both SQLite (~108/s) and PG
  (~131/s), though SQLite has little headroom with concurrent writes.
- Usage event load: 50 events/s supports e.g. ~250 active user-instance pairs
  producing changed traffic every 5 s poll; batches amortize HTTP/mTLS overhead
  and reduce per-event cost. Agent buffers/dedupes; overflow records a
  `wal_overflow` gap without inventing bytes.
- Admin login Argon2id intentionally consumes CPU per attempt (~128–162 ms on
  this host); login rate limits/lockout mitigate brute force; normal admin
  traffic is low. Authd decisions are fast (~2.45 µs each, >400k/s single core).
- Remote/centralized metrics aggregation and external TSDB export are not
  implemented; storage growth above applies to the implemented local
  monitoring/audit/usage tables.

## 4. Storage sizing and retention results

Measured on SQLite and PostgreSQL 16.2 (`storage-growth-{sqlite,postgres}.json`):
metrics ~625 B/row (SQLite) / ~647 B/row (PG); audit ~683 / ~573 B/row; raw usage
~1008 / ~1835 B/row. 1399 old metric rows were removed by retention in both
engines; file/database-size readout did not shrink immediately (SQLite reuses
pages; PG requires vacuum), while row count decreased as expected. Detailed
sizing formulas and disk-full behavior are in
`implementation/docs/storage-and-retention.md`; audit/raw usage auto-purge is
not implemented (documented limitation).

## 5. Limitations

- Sequential single-client benchmarks on a 3.7 GiB shared WSL2 VM; no
  concurrent saturation, latency percentile, long-duration soak, external
  reverse-proxy throughput, or multi-node load test was run. G-B12 proxy
  fallback functional test passed; external proxy load benchmark remains
  future/limitation.
- PostgreSQL results include schema setup per benchmark and loopback TCP; real
  WAN/latency/TLS DB deployments will differ.
- Targets are campaign-defined for this report and require owner acceptance;
  the valid envelope is the documented personal-use moderate fleet above.
