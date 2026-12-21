# M10 Frontend - Certificates, Firewall, Ports & Port Hopping

The M10 pages extend the M9 Vue 3/TypeScript SPA and reuse the in-repo design
system. They call only real APIs, are permission-aware, use existing
confirm/toast/loading/empty-state patterns, and never render fake availability,
provider, TLS or remote-execution controls. The production build is embedded
under `internal/web/dist` and served by the Go server with the M9 strict CSP.

## 1. Routes and navigation

| Route | View | Navigation | Read gate |
|---|---|---|---|
| `/certificates` | `CertificatesView.vue` | Security → Certificates | `certificate:read` |
| `/firewall` | `FirewallView.vue` | Security → Firewall | `firewall:read` |
| `/ports` | `PortsView.vue` | Security → Ports | `firewall:read` |
| `/hopping` | `HoppingView.vue` | Security → Port hopping | `firewall:read` |

Navigation entries are filtered by the same `auth.can(...)` checks used inside
the views. Write buttons are hidden without the corresponding permission
(`certificate:write`, `firewall:write`, or `instance:config:write` for port/
hopping allocation); the backend still enforces authorization.

## 2. Certificates page

- Inventory table: name, origin, subject/SANs, issuer, validity, fingerprint,
  status/verification, auto-renew/renewal state, assignment. Expiring/expired/
  invalid rows are highlighted with text badges (not colour only).
- Actions: import (PEM cert + write-only key input), generate self-signed
  (SAN list), ACME account create, ACME issue (staging URL default; HTTP-01
  listen), verify, renew (ACME rows), assign (preview then confirm), unassign,
  delete unassigned inventory.
- Import key fields are password inputs, cleared on close, and never shown in
  success messages, tables, toasts or URLs. Import/generate/issue dialogs show
  API field errors inline; renew/assign wait for the operation task and report
  succeeded/failed honestly.
- ACME account/issue UI documents HTTP-01 only; no DNS provider controls are
  rendered. Real public issuance is not attempted by tests or local preview.
- Assignment preview shows compatibility, current/new fingerprint and
  certificate-only hot-reload impact before confirmation.

## 3. Firewall page

- Summary cards: desired SHA-256, chains/rules, actual-known/observed digest,
  drift state, warnings and last observation source/time.
- Compiled desired script is shown read-only as text (never executed from the
  browser). Rules table shows group, description, priority, family, protocol,
  port range, action, source CIDRs, instance, applied state.
- Rule editor exposes only the typed managed model: accept/redirect, udp/tcp,
  IPv4/IPv6, port range, optional source CIDRs and redirect target. There is no
  free-form nftables/drop/global-flush input.
- Actions: create/edit/delete desired rule, observe actual state, apply with
  explicit confirmation, rollback a validated snapshot ID with confirmation.
  Operation waits surface succeeded/failed; a failed apply is never displayed as
  applied.
- Copy explains drift and that unrelated firewall tables are never modified.

## 4. Ports page

- Filters by status; table shows instance, protocol, range, purpose,
  allocation/check status, last checked, config/firewall context and conflict
  status. New allocations show `unknown` until an actual check succeeds.
- Allocate dialog: explicit range or pool range/count (auto), protocol,
  purpose, optional instance. Conflict errors are shown inline.
- Release requires confirmation. Check availability enqueues the bounded
  Helper probe and waits for the operation, then refreshes the row; Helper
  failure stays `unknown` rather than optimistic.
- Recent check history is read from `/ports/history`.

## 5. Port hopping page

- Profile table: name, instance, UDP range, interval mode/values, enabled/
  status, last applied time, last snapshot ID and last error.
- Create/edit validates fixed vs random fields in the UI and surfaces server
  validation (range <= 4096, interval >= 5 s, one active profile per instance).
- Preview dialog shows base Core listen port, range, interval, allocation
  warnings, the typed redirect action, and explicitly notes that official URI
  cannot encode a hop interval (Clash/sing-box/JSON do).
- Apply/disable/rollback use explicit confirmation and wait for the operation;
  status is refreshed from the API (pending → active/failed/disabled). Client
  subscription ranges are included only after a successful apply.
- No patched-Core/port-range server toggle, no fake interval in URI, no remote
  server selector: standalone local Agent/Helper only.

## 6. Accessibility, responsiveness and test coverage

- Reuses `AppBadge`, `AppModal`, `AppSkeleton`, `AppConfirm` and toast patterns;
  dialogs have labels, Escape/close/focus restore, and required confirmation for
  sensitive mutations.
- Tables scroll inside wrappers; summary cards collapse to one column on mobile.
- Backend field errors are rendered with paths; loading/empty/error states are
  explicit.
- Playwright M10 flow (`web/tests/e2e/m10-network.spec.ts`) exercises real API
  certificate generation/verify, firewall rule create/delete + compiled plan,
  port allocate/check/release, hopping create/preview, CSP/console hygiene and
  Axe WCAG A/AA without serious/critical violations.
- Typecheck/lint/unit/build commands are the M9 commands in `web/README.md`;
  M10 adds no frontend dependency.

## 7. Limitations shown to the user

- ACME HTTP-01 only; DNS-01 is unavailable (no inert provider UI).
- Panel TLS runtime/ACME is not exposed.
- M12 remote/multi-server execution is not displayed as functional.
- Actual firewall/port state is unknown until a live Agent/Helper operation
  succeeds; the UI labels stale/unknown state instead of inventing it.