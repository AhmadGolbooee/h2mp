# M9 Alert Rules, Evaluator and In-App Notification Center

## 1. Rule model (`alert_rules`)

Deterministic, explainable rules per tenant:

- `category`: `resource | traffic | quota | expiry | health | accounting | operations | security`.
- `metric`/target, `comparator` (`gt|gte|lt|lte|eq|neq`), numeric `threshold`, `window_seconds` (1–604800), `evaluation_interval_seconds` (5–86400), `cooldown_seconds` (0–604800), `severity` (`info|warning|critical`), `enabled`, JSON `params`.
- No shell, URL, command or user-code execution. Rules never auto-punish users (no automatic disable/kick/quota mutation).
- CRUD is versioned (`If-Match` for PATCH) and audited; delete is idempotent.

### Evaluator metrics

- **resource:** latest local monitoring metrics (`cpu_percent`, `memory_percent`, `disk_percent`, `load1`) averaged over the window; unsupported metrics skip safely.
- **traffic:** accepted traffic bytes in the window (`traffic_bytes`).
- **quota:** `quota_percent` (used+reserved percent) or any exhausted blocking quota.
- **expiry:** days until user/subscription expiry (`user_expiry`, `subscription_expiry`).
- **health:** local agent online (`local_agent`), failed/degraded instances (`instance_failed`).
- **accounting:** open accounting gaps count (`open_gaps`).
- **operations:** failed operations in window (`failed_operations`).
- **security:** failed authentication audit events in window (`failed_auth`).

## 2. Lifecycle and dedupe

- Evaluation runs on `POST /api/v1/alerts/evaluate`, the runtime ticker (when due), and scheduled job kind `alert_eval`.
- Open alerts are deduplicated by tenant + rule/fingerprint; cooldown suppresses re-firing during the configured period. Firing creates a durable alert row with severity, summary, details/fingerprint, starts_at and last_evaluated_at.
- Lifecycle actions: mark read (per current administrator, `alert_user_states`), dismiss (in-app), acknowledge (audited), silence until a future time (audited), resolve with optional resolution (audited). Alert history is retained.
- Unread count for the notification bell is bounded and tenant/administrator scoped.

## 3. UI

- **Alerts (`AlertsView.vue`):** filters (status/severity/category/include dismissed), unread/page counts, saved views, severity-coloured items, evidence JSON expansion, Mark read, Acknowledge (confirm dialog), Dismiss, Silence (until modal), Resolve (confirm dialog with typed target when required). "Evaluate now" triggers deterministic evaluation.
- **Alert rules (`AlertRulesView.vue`):** list with category/condition/window/interval/cooldown/severity/enabled, create/edit modal with category hints and validated numeric ranges, enable/disable, delete confirmation.
- **Notification center (`AppShell.vue`):** polling bell/drawer with unread count, refresh, Mark read, Acknowledge, Dismiss and link to the alert center.
- **Dashboard:** active alerts widget and security dashboard alert counts.

## 4. Defaults and external channels

- Server tenant automation initialization seeds safe default rules (e.g., resource/health checks) idempotently.
- M9 baseline: in-app alerts only; external channels were deferred. M13 now adds a minimal SSRF-hardened webhook delivery channel with encrypted signing secret, durable retries/test-send/delivery history (`/api/v1/notification-channels`). Email, Telegram/SMS, full catalogue/templates/routing remain post-MCPR backlog (F-02); no mock delivery claims.

## 5. Verification

- API tests cover rule creation, evaluation (deterministic open-gaps rule), listing, unread count, read/ack/silence/resolve and rule deletion, plus secret/tenant isolation.
- Playwright creates an alert rule via UI, evaluates, checks the alert item, marks read and acknowledges via confirm dialog, and checks the notification bell/drawer.
- Store contract tests cover alert rules, alerts, user states and tenant scope on SQLite and PostgreSQL 16.2.
- Limitations: evaluation is single-process scheduled/triggered (no distributed alert workers until multi-node work); external delivery is limited to the M13 webhook channel.