# M9 Traffic Analytics, Forecast, Anomalies and Reconciliation

## 1. Data sources and truthfulness

- All analytics are computed from real accepted M7 accounting data (`traffic_usage_events`/hourly buckets/rollups) and existing quota/gap/conflict/checkpoint tables. Missing data is shown as empty/insufficient rather than zero-filled as if real.
- Bucket granularity is `hour` or `day`; filters support `from`, `to`, `user_id`, `instance_id` and `server_id` (local server in M9). Ranges are bounded and validated.
- Rate metrics (`current_upload/download_bytes_per_second`) use the latest 60-second accepted traffic window; peak/average rates derive from bucket duration.

## 2. Traffic analytics (`GET /api/v1/analytics/traffic`, `AnalyticsView.vue`)

- Totals: upload/download/total bytes, upload/download/total; peak, average and current rates.
- Series: upload/download bytes per bucket for the selected range/granularity.
- Rankings: top users and top instances with share/bytes; server comparison list.
- Heatmap: day/hour traffic intensity from buckets.
- Forecast: deterministic `linear_recent_average` projection — total accepted bytes in the window divided by observed days × 30. Response always includes `method`, `assumptions`, `observed_days`, `average_bytes_per_day`, `projected_monthly_bytes` and `is_estimate:true`; UI labels it as an estimate only.
- Anomalies: explainable buckets where bucket bytes exceed `anomaly_ratio` × recent baseline and `min_bytes`; each entry includes baseline, ratio, bucket time/bytes and contributing user/instance where available. Defaults/thresholds are bounded (`anomaly_ratio` 1.5–100, `min_bytes` ≥ 1); no opaque ML score or automatic action.
- Export: CSV/JSON of usage via the existing M7 export endpoint; export respects filters/permissions and never includes secrets.

## 3. Quota forecast and reconciliation

- `GET /api/v1/analytics/quota-forecast?user_id` (also shown on User detail → Quota & forecast): per-quota limit/used/reserved/remaining, 7-day average/day, estimated exhaustion timestamp, exhausted flag and action. Insufficient recent data yields `is_estimate:false` and no fabricated exhaustion date; assumptions are documented in the response/UI.
- `GET /api/v1/accounting/reconciliation` + `ReconciliationView.vue`: open accounting gaps, offline conflicts and agent checkpoints with status/evidence; gap resolution remains the existing audited M7 endpoint requiring resolution text and evidence SHA-256. Missing bytes are never displayed as zero and there is no arbitrary usage-edit API.

## 4. Verification

- API test `TestM9SubscriptionPlansAnalyticsForecastAndTrafficAnalytics` ingests a real accepted usage event, verifies traffic totals/forecast/heatmap, quota forecast (`is_estimate:true`), invalid anomaly ratio 422, reconciliation open gap count, audited resolution and zero-open-gap result after resolution.
- Playwright loads Analytics (range switch, estimate labels) and Reconciliation pages and asserts no console errors/serious axe violations.
- Linux WSL suite re-runs API/app/store tests; SQLite/PostgreSQL contracts cover underlying repositories.
- Limitations: no ML/predictive model, no billing/cost calculation, no cross-server federation (M12); forecast accuracy is not guaranteed and is labelled an estimate.