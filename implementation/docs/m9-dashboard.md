# M9 Dashboard, Preferences, Saved Views, Search and Notifications

## 1. Dashboard (`DashboardView.vue`)

- **Real data only:** every widget is backed by `GET /api/v1/dashboard?range=...` aggregates from existing tables (users, subscriptions, instances, traffic buckets, monitoring metrics, alerts, operations, audit, accounting gaps, quotas, local server/agent). No placeholder numbers are generated in the UI.
- **Widget catalog:** KPI users, subscriptions, instances, traffic summary; traffic line chart (download/upload); system resources (latest real CPU/memory/disk/load with explicit "Unsupported" labels where the host lacks metrics); active alerts; instance health; recent operations; recent audit; accounting gaps; quota status; server health.
- **Time ranges:** today, yesterday, last 7 days, last 30 days, current month, previous month and custom `from`/`to`; the API computes the range and comparison values deterministically. Invalid ranges return 422 and are shown as an error banner.
- **Customization:** widget visibility/order and refresh interval are persisted per administrator via `GET/PUT /api/v1/preferences/dashboard`; a configuration modal edits draft order/visibility and saves. Defaults are used when no preference exists.
- **Refresh/backoff:** default refresh interval is bounded 5–600 seconds; manual refresh aborts any in-flight request (`AbortController`). On failures the view shows stale/error state, increments a failure counter and backs off instead of hammering the API; polling stops when the component unmounts. A "last updated" indicator is shown.
- **Permission awareness:** widgets/actions are rendered only for data the principal may read; the backend independently enforces permissions and tenant scope.

## 2. Saved views (`AppSavedViews.vue`)

- Resource-scoped views (`users`, `subscriptions`, `alerts`) are per administrator and tenant.
- A view stores `filters`, `sort`, visible `columns`, `page_size` and optional `is_default`; apply restores them into the page state.
- Create/update/delete go through validated APIs; maximum 100 views per administrator; default view uniqueness enforced server-side. Invalid columns are filtered against the page's known column set before applying.

## 3. Global search and command palette

- **Search:** debounced (220ms) `GET /search?q=...`, minimum 2 characters, bounded results. The backend searches only resource types the principal can read and within the principal's tenant. Results show type, title, subtitle and status badge; clicking navigates via `resource_at` (e.g. `/users/{id}`, `/subscriptions/{id}`). Stale requests are aborted.
- **Command palette:** `Ctrl/Cmd+K` or topbar button opens an accessible dialog with permission-filtered commands (create user/subscription, open pages, health, API explorer, logs, audit, etc.), type-to-filter, Escape/overlay close. Commands are navigation shortcuts only; no arbitrary actions or URLs.

## 4. Notification center

- `notifications` Pinia store polls `GET /alerts?limit=20&include_dismissed=false` and `/alerts/unread-count` on a bounded interval while the shell is mounted; it stops on logout/unmount.
- The bell shows unread count; the drawer lists active alerts with severity/status badges, summary, relative start time and inline Mark read / Acknowledge / Dismiss actions, plus a link to `/alerts`. Errors are shown in the drawer without breaking the shell.
- Full alert lifecycle and evaluation live in `AlertsView`/`AlertRulesView` (see `docs/m9-alerts.md`). External channels are not implemented.

## 5. Tests

- Go API tests exercise dashboard aggregation, invalid ranges, preferences validation/update, saved-view CRUD/tenant scope, search validation and permission/tenant isolation.
- Playwright covers login → dashboard load, Axe scan, keyboard palette open/filter/Escape, notification drawer refresh/Escape, sidebar collapse/expand, global search navigation to a newly created user, and preference/settings interactions through the UI. Unit tests cover formatting and components used by the dashboard/charts.