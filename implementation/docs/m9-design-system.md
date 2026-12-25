# M9 Design System and Layout Baseline (G B20)

## 1. Decision

M9 uses an **in repo accessible design system** rather than a third party Vue UI runtime. This closes G B20 with an explicit, reviewable decision compatible with the strict CSP required by G C18: all styles are authored in `web/src/styles/main.css` (plus component scoped CSS compiled to external CSS files), and all interactive primitives are local Vue components with no runtime style injection, no inline styles and no `v html`.

## 2. Visual language and tokens

`main.css` defines a compact professional admin console language:

  **Palette:** dark navy sidebar, light neutral canvas, white cards, blue primary accent, semantic success/warning/danger/info/neutral badge tones; text and surfaces meet WCAG AA contrast for normal text.
  **Typography:** system UI stack with a monospace stack for tokens, IDs, cron expressions and code blocks; compact 13–14px base with clear hierarchy (`h1` page title, `h2` card titles, muted metadata).
  **Spacing/layout:** 4px based spacing utilities, CSS grid (`grid 2`, `grid 3`, `grid 4`), responsive collapse breakpoints, card/table/toolbar patterns, page header with subtitle and actions.
  **States:** hover/focus visible outlines, selected rows, disabled controls, loading skeletons, empty states, warning/danger/success banners, toasts, progress bars and severity coloured alert items.
  **Motion:** minimal; reduced motion friendly transitions only for overlays/toasts.

## 3. Components (`web/src/components/ui`)

| Component | Purpose / accessibility notes |
|   |   |
| `AppIcon` | Inline SVG icon set by name; decorative by default, labelled when standalone. |
| `AppBadge` | Status → tone mapping from `format.ts` (`statusTone`), optional explicit tone/label; text is always present (not colour only). |
| `AppTable` | Accessible table with `scope="col"` headers, loading skeleton rows, empty state, optional selection column with per row `aria label`, named cell slots, responsive `.table wrap` scrolling. |
| `AppPagination` | Previous/next with disabled boundary states and an info label. |
| `AppModal` | Teleported `role="dialog" aria modal="true"` with title label, Escape close, focus first control on open, focus restore on close, Tab focus wrap, overlay click close. |
| `AppDrawer` | Teleported side panel for the notification center; `role="dialog"`, Escape close, close button. |
| `AppConfirm` | Promise based confirmation dialog from `ui.confirm`; supports danger styling, impact text, typed confirmation text and target resource. |
| `AppToasts` | Live status/error notifications (`role="status"`/`alert`), auto dismiss, manual close. |
| `AppEmpty`, `AppSkeleton` | Consistent empty states and loading placeholders. |
| `AppLineChart`, `AppBarChart`, `AppHeatmap` | Dependency free inline SVG/CSS grid visualisations with text labels, legends, `role="img"` + `aria label` and value formatting; no canvas/style injection. |
| `AppSavedViews` | Saved view select/apply/save/delete control; modal for naming/default flag; emits applied filter/column/sort/page size payload. |

## 4. Shell and navigation (`AppShell.vue`)

  **Sidebar sections:** Overview, Access, Infrastructure, Reliability, Security, Developer. Items are filtered by the principal's permissions. Collapsible with persisted non sensitive UI preference; mobile slide in with menu button.
  **Topbar:** permission aware global search (debounced `/search`, grouped results with status badges), command palette (`Ctrl/Cmd+K`; Escape closes), notification bell with unread badge and drawer, user menu with logout.
  **Breadcrumbs:** section + page title from route metadata.
  **Layout responsiveness:** desktop 240px sidebar + content; tablet/mobile collapses to drawer and single column grids. Tables scroll inside wrappers instead of breaking the viewport.

## 5. Interaction conventions

  Forms use labelled fields, inline validation/help text, disabled states while saving and explicit error banners. Server validation errors are surfaced verbatim with field paths where provided.
  Destructive actions (delete/revoke/rotate/disable/restore/bulk execute) require `AppConfirm`; restore additionally requires typing `RESTORE <id>`.
  Write-only secrets (new user credential, backup recovery key) use password inputs for entry and are shown once with copy guidance; subscription links are displayed persistently from encrypted server-side ciphertext and copied via explicit copy controls.
  Saved views, column chooser and filters are consistent across Users, Subscriptions and Alerts.
  i18n baseline is English via `vue i18n` (`src/i18n/index.ts`); RTL is not enabled (documented in future capabilities).

## 6. Verification

  ESLint (`eslint plugin vue` recommended + `vue/no v html: error`, zero warnings).
  Vue TSC strict typecheck.
  Vitest component tests (`tests/unit/components.test.ts`) cover badge mapping, table loading/empty/selection/slots, pagination bounds, line chart empty/series/ARIA, modal focus/Escape/close emission, skeleton rows.
  Playwright asserts no inline `[style]` elements, strict CSP header, keyboard palette/drawer/sidebar interactions, mobile navigation and Axe WCAG A/AA scans without serious/critical violations.
  No third party UI runtime is shipped; dependency provenance is recorded in `docs/provenance and dependencies.md`.

## 7. M10 addendum (network management pages)

M10 adds Certificates, Firewall, Ports and Port hopping views without changing
the design system decision or adding dependencies. They reuse `AppBadge`,
`AppModal`, `AppSkeleton`, `AppConfirm` and toasts, and add no new component
library:

  **Permission aware actions:** tables and toolbars use `auth.can(...)` to hide
  write controls (`certificate:write`, `firewall:write` or
  `instance:config:write`); read views remain available to Viewer/Auditor roles.
  Backend authorization remains authoritative.
  **Confirmation conventions:** apply/rollback/disable/release/delete/assign
  actions require `AppConfirm` (or an explicit preview then confirm dialog for
  certificate assignment) with impact text describing what changes on the host
  and whether apply is still required.
  **Honest state labels:** actual firewall state shows `actual_known=false`,
  drift warnings, observation source/time and `unknown` port check status until
  a live Agent/Helper operation succeeds. Failed operations are shown as
  failed/error, never as applied/available.
  **Secret handling:** write only PEM key input uses a password field and is
  cleared after submit; private keys, ACME account keys and tokens never appear
  in tables, toasts, dialogs or URLs.
  **Read only technical preview:** the compiled `inet h2mp` script is rendered
  as text; there is no raw nftables editor, shell/command field, fake DNS
  provider control or remote server toggle.
  **Responsive/a11y:** summary cards collapse to single column grids and tables
  scroll inside `.table wrap`; Playwright M10 E2E runs Axe WCAG A/AA checks on
  the hopping page after the certificate/firewall/ports flows and requires no
  serious/critical violations and no console/page errors.

See `docs/m10 frontend.md` for page by page behavior and limitations.
