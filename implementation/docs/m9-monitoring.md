# M9 Monitoring and Metrics

## 1. Local collector (`internal/monitor`)

- Non-root, read-only host collector invoked through the control-plane service and bounded by a context.
- **Linux:** reads `/proc/stat` (CPU percent from deltas between samples; the first sample in a process has no delta and omits `cpu_percent`), `/proc/meminfo` (memory total/used/percent), `/proc/loadavg` (load1/5/15), `/proc/uptime` (uptime seconds), `statfs("/")` (disk total/used/percent) and `/proc/net/dev` (non-loopback RX/TX bytes and packets).
- **Other platforms:** `collectPlatform` reports the expected metric names in `Unsupported` instead of inventing values; only `collector_up` and `collector_duration_ms` are emitted.
- Every sample includes `collector_up=1`, `collector_duration_ms`, timestamp and duration. Metrics are stored in the existing `monitoring_metrics` table per tenant/local server and queried through allowlisted names; retention is bounded by `metrics_retention_days` settings and periodic cleanup.
- Remote Agent metrics and multi-server aggregation remain deferred (F-04 scope/backlog); the API accepts `server_id` but the collector is local-only. M13 adds a minimal SSRF-hardened webhook alert delivery channel; full notification catalogue and remote metrics are not implemented.

## 2. Service and API

- `POST /api/v1/monitoring/collect` (permission `monitoring:read`) runs one collection immediately and persists the sample.
- `GET /api/v1/monitoring/snapshot` returns latest sample, staleness (older than 5 minutes or absent), duration, supported metrics, unsupported list and instance running/failed totals.
- `GET /api/v1/metrics/names` lists known metric names.
- `GET /api/v1/metrics/query` returns bounded series for one or more allowlisted metrics with time/step/limit filters; invalid names/parameters are 422.
- The server runtime ticker periodically collects when monitoring is enabled, and the `health_check` scheduled-job kind triggers collection as part of bounded maintenance.
- Dashboard resource widgets and the Monitoring page consume the same stored snapshots.

## 3. UI (`MonitoringView.vue`)

- KPI cards: collection status Fresh/Stale, local server/agent identity, collector duration and number of unsupported metrics.
- Resource utilization bars (CPU/memory/disk/load) with warning/danger thresholds; values display "Unsupported" explicitly when the platform cannot provide them.
- Memory/disk used/total, network RX/TX bytes and packets, uptime, instance totals and diagnostics summary.
- Manual "Collect now" button and "Refresh"; errors are shown as accessible banners. The page does not fabricate missing values.

## 4. Verification

- `internal/monitor/monitor_test.go`: Windows reports unsupported metrics without fabricated values and rejects cancelled contexts; Linux (WSL) verifies real CPU/memory/disk/load/uptime metrics after a second sample delta.
- API test `TestM9MonitoringAlertsJobsBackupsSettingsTools` covers collect/snapshot/names/query on SQLite; Linux WSL suite repeats monitor/API tests; Playwright clicks "Collect now" on the Monitoring page and checks status/unsupported sections.
- Limitations: non-Linux host metrics are unsupported by design; Linux `/proc` parsing is tested on WSL2 Ubuntu 24.04; no remote/multi-server metrics in M9.